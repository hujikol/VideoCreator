package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// QualityReport summarizes pure-Go acoustic DSP checks for a generated track.
type QualityReport struct {
	Score            int      `json:"score"`
	Passed           bool     `json:"passed"`
	Flags            []string `json:"flags,omitempty"`
	DurationSec      float64  `json:"duration_sec"`
	PeakDB           float64  `json:"peak_db"`
	RMSDB            float64  `json:"rms_db"`
	CrestDB          float64  `json:"crest_db"`
	ClipRatio        float64  `json:"clip_ratio"`
	HighFreqRatio    float64  `json:"high_freq_ratio"`
	HighBandFlatness float64  `json:"high_band_flatness"`
	SpectralFlatness float64  `json:"spectral_flatness"`
	LowMidMudRatio   float64  `json:"low_mid_mud_ratio"`
	Roughness        float64  `json:"roughness"`
	SilenceRatio     float64  `json:"silence_ratio"`
}

// AnalyzeAudioFile decodes a WAV directly in Go (falling back to ffmpeg for compressed formats)
// and computes acoustic quality & artifact metrics.
func AnalyzeAudioFile(ctx context.Context, ffmpegBin, path string, minDurSec float64) (QualityReport, error) {
	samples, sampleRate, err := readAudioMono(ctx, ffmpegBin, path)
	if err != nil {
		return QualityReport{}, err
	}
	return AnalyzeSamples(samples, sampleRate, minDurSec), nil
}

// AnalyzeSamples scores mono float64 samples in [-1, 1] for residual noise, clutter, low-mid masking,
// critical-band spectral dissonance/roughness, clipping, dynamics, and cutoffs.
func AnalyzeSamples(samples []float64, sampleRate int, minDurSec float64) QualityReport {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	n := len(samples)
	if n == 0 {
		return QualityReport{Score: 0, Passed: false, Flags: []string{"silent_or_dead"}}
	}

	durSec := float64(n) / float64(sampleRate)
	var sumSq, peak float64
	clipped := 0
	for _, s := range samples {
		a := math.Abs(s)
		if a > peak {
			peak = a
		}
		if a >= 0.995 {
			clipped++
		}
		sumSq += s * s
	}
	rms := math.Sqrt(sumSq / float64(n))
	peakDB := linToDB(peak)
	rmsDB := linToDB(rms)
	crestDB := peakDB - rmsDB
	clipRatio := float64(clipped) / float64(n)

	const winSize = 2048 // 23.4 Hz bin width at 48 kHz for critical-band roughness resolution
	const maxFrames = 80
	var hfSum, hfFlatSum, flatSum, mudSum, mudFlatSum, roughSum float64
	activeFrames := 0
	totalFrames := 0
	silentFrames := 0

	if n >= winSize {
		step := (n - winSize) / maxFrames
		if step < winSize {
			step = winSize
		}
		hann := make([]float64, winSize)
		for i := range hann {
			hann[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(winSize-1)))
		}
		buf := make([]complex128, winSize)
		mags := make([]float64, winSize/2)
		binHz := float64(sampleRate) / float64(winSize)
		b160 := clampInt(int(math.Round(160.0/binHz)), 1, winSize/2-1)
		b200 := clampInt(int(math.Round(200.0/binHz)), b160, winSize/2-1)
		b500 := clampInt(int(math.Round(500.0/binHz)), b200+1, winSize/2-1)
		b1k := clampInt(int(math.Round(1000.0/binHz)), b500+1, winSize/2-1)
		b4k := clampInt(int(math.Round(4000.0/binHz)), b1k+1, winSize/2-1)
		b8k := clampInt(int(math.Round(8000.0/binHz)), b4k+1, winSize/2-1)
		b10k := clampInt(int(math.Round(10000.0/binHz)), b8k, winSize/2-1)
		b12k := clampInt(int(math.Round(12000.0/binHz)), b10k, winSize/2-1)
		b18k := clampInt(int(math.Round(18000.0/binHz)), b12k, winSize/2-1)

		for start := 0; start+winSize <= n; start += step {
			totalFrames++
			var frameSq float64
			for i := 0; i < winSize; i++ {
				v := samples[start+i]
				frameSq += v * v
				buf[i] = complex(v*hann[i], 0)
			}
			frameRMS := math.Sqrt(frameSq / float64(winSize))
			// -56 dBFS floor preserves soft orchestral solo intros/fades while still catching dead dropouts.
			if frameRMS < 0.0016 {
				silentFrames++
				continue
			}
			fftRadix2(buf)

			var totalPow, hfPow, lowMidPow, presPow float64
			var midLogSum, midPowSum float64
			var hiLogSum, hiPowSum float64
			var lmLogSum float64
			midBins, hiBins, lmBins := 0, 0, 0

			for k := 1; k < winSize/2; k++ {
				re, im := real(buf[k]), imag(buf[k])
				p := re*re + im*im + 1e-18
				mags[k] = math.Sqrt(p)
				totalPow += p
				if k >= b160 && k <= b500 {
					lowMidPow += p
					lmLogSum += math.Log(p)
					lmBins++
				}
				if k >= b1k && k <= b4k {
					presPow += p
				}
				if k >= b10k {
					hfPow += p
				}
				if k >= b200 && k <= b12k {
					midPowSum += p
					midLogSum += math.Log(p)
					midBins++
				}
				if k >= b8k && k <= b18k {
					hiPowSum += p
					hiLogSum += math.Log(p)
					hiBins++
				}
			}
			if totalPow <= 0 {
				continue
			}
			activeFrames++
			hfSum += hfPow / totalPow
			if lowMidPow+presPow > 0 {
				mudSum += lowMidPow / (lowMidPow + presPow)
			}
			if lmBins > 0 && lowMidPow > 0 {
				mudFlatSum += math.Exp(lmLogSum/float64(lmBins)) / (lowMidPow / float64(lmBins))
			}
			if midBins > 0 && midPowSum > 0 {
				flatSum += math.Exp(midLogSum/float64(midBins)) / (midPowSum / float64(midBins))
			}
			if hiBins > 0 && hiPowSum > 0 {
				hfFlatSum += math.Exp(hiLogSum/float64(hiBins)) / (hiPowSum / float64(hiBins))
			}

			// Critical-band roughness: detect distinct local spectral peaks beating 23–70 Hz apart
			// (d=1..3 bins at 2048-pt / 48 kHz) inside 200 Hz–4 kHz.
			var peaks []int
			var peakAmpSum float64
			for k := b200 + 1; k < b4k-1; k++ {
				if mags[k] > mags[k-1] && mags[k] >= mags[k+1] {
					peaks = append(peaks, k)
					peakAmpSum += mags[k]
				}
			}
			if len(peaks) >= 2 && peakAmpSum > 0 {
				var beatSum float64
				for i := 0; i < len(peaks)-1; i++ {
					k1 := peaks[i]
					for j := i + 1; j < len(peaks); j++ {
						df := float64(peaks[j]-k1) * binHz
						if df > 85 {
							break
						}
						// Plomp-Levelt critical-band clash zone (~18–75 Hz beating in midband).
						if df >= 18 && df <= 75 {
							beatSum += math.Min(mags[k1], mags[peaks[j]])
						}
					}
				}
				r := beatSum / peakAmpSum
				if r > 1 {
					r = 1
				}
				roughSum += r
			}
		}
	}

	silenceRatio := 0.0
	if totalFrames > 0 {
		silenceRatio = float64(silentFrames) / float64(totalFrames)
	}
	hfRatio, hfFlat, specFlat, lowMidMud, lowMidFlat, roughness := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
	if activeFrames > 0 {
		inv := 1.0 / float64(activeFrames)
		hfRatio = hfSum * inv
		hfFlat = hfFlatSum * inv
		specFlat = flatSum * inv
		lowMidMud = mudSum * inv
		lowMidFlat = mudFlatSum * inv
		roughness = roughSum * inv
	}

	score := 100.0
	hardFail := false
	var flags []string

	if rmsDB < -42 || silenceRatio > 0.50 {
		flags = append(flags, "silent_or_dead")
		score -= 65
		hardFail = true
	} else if silenceRatio > 0.35 {
		flags = append(flags, "excess_silence")
		score -= 12
	}

	if minDurSec > 0 && durSec < minDurSec*0.88 {
		flags = append(flags, "short_duration")
		score -= 35
		hardFail = true
	}

	if clipRatio > 0.01 {
		flags = append(flags, "clipping")
		score -= 35
		hardFail = true
	} else if clipRatio > 0.002 {
		flags = append(flags, "clipping")
		score -= 15
	}

	if (hfRatio > 0.22 && hfFlat > 0.45) || hfRatio > 0.35 {
		flags = append(flags, "high_freq_hiss")
		score -= 40
		hardFail = true
	} else if (hfRatio > 0.12 && hfFlat > 0.32) || hfRatio > 0.20 {
		flags = append(flags, "high_freq_hiss")
		score -= 18
	}

	if specFlat > 0.48 {
		flags = append(flags, "cluttered_mud")
		score -= 38
		hardFail = true
	} else if specFlat > 0.30 {
		flags = append(flags, "cluttered_mud")
		score -= 16
	}

	// Same-Hz low-mid masking: dense crowded 160-500 Hz energy burying 1-4 kHz melodic presence.
	if activeFrames > 0 && lowMidMud > 0.95 && lowMidFlat > 0.25 {
		flags = append(flags, "low_mid_mud")
		score -= 32
		hardFail = true
	} else if activeFrames > 0 && lowMidMud > 0.90 && lowMidFlat > 0.16 {
		flags = append(flags, "low_mid_mud")
		score -= 14
	}

	// Psychoacoustic dissonance / critical-band beating clash across active midband peaks.
	if activeFrames > 0 && roughness > 0.45 {
		flags = append(flags, "dissonant_roughness")
		score -= 35
		hardFail = true
	} else if activeFrames > 0 && roughness > 0.28 {
		flags = append(flags, "dissonant_roughness")
		score -= 15
	}

	if activeFrames > 0 && crestDB < 3.0 {
		flags = append(flags, "low_dynamics")
		score -= 30
		hardFail = true
	} else if activeFrames > 0 && crestDB < 4.5 {
		flags = append(flags, "low_dynamics")
		score -= 12
	}

	finalScore := clampInt(int(math.Round(score)), 0, 100)
	return QualityReport{
		Score:            finalScore,
		Passed:           !hardFail && finalScore >= 60,
		Flags:            flags,
		DurationSec:      round2(durSec),
		PeakDB:           round2(peakDB),
		RMSDB:            round2(rmsDB),
		CrestDB:          round2(crestDB),
		ClipRatio:        math.Round(clipRatio*10000) / 10000,
		HighFreqRatio:    round3(hfRatio),
		HighBandFlatness: round3(hfFlat),
		SpectralFlatness: round3(specFlat),
		LowMidMudRatio:   round3(lowMidMud),
		Roughness:        round3(roughness),
		SilenceRatio:     round3(silenceRatio),
	}
}

func readAudioMono(ctx context.Context, ffmpegBin, path string) ([]float64, int, error) {
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		if samples, sr, err := decodeWAVMono(path); err == nil {
			return samples, sr, nil
		}
	}
	if ffmpegBin == "" {
		return nil, 0, fmt.Errorf("cannot decode %s without ffmpeg", filepath.Base(path))
	}
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-v", "error", "-i", path, "-vn", "-map", "0:a:0",
		"-ac", "1", "-ar", "48000", "-f", "s16le", "-",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, 0, fmt.Errorf("ffmpeg decode %s: %w (%s)", filepath.Base(path), err, strings.TrimSpace(stderr.String()))
	}
	raw := stdout.Bytes()
	n := len(raw) / 2
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*2:]))) / 32768.0
	}
	return out, 48000, nil
}

func decodeWAVMono(path string) ([]float64, int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, fmt.Errorf("not a RIFF WAVE file")
	}

	var audioFmt, channels, bitsPerSample uint16
	var sampleRate uint32
	var data []byte

	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		pos += 8
		if size < 0 || pos+size > len(b) {
			break
		}
		chunk := b[pos : pos+size]
		switch id {
		case "fmt ":
			if len(chunk) < 16 {
				return nil, 0, fmt.Errorf("short fmt chunk")
			}
			audioFmt = binary.LittleEndian.Uint16(chunk[0:2])
			channels = binary.LittleEndian.Uint16(chunk[2:4])
			sampleRate = binary.LittleEndian.Uint32(chunk[4:8])
			bitsPerSample = binary.LittleEndian.Uint16(chunk[14:16])
			if audioFmt == 0xFFFE && len(chunk) >= 26 {
				audioFmt = binary.LittleEndian.Uint16(chunk[24:26])
			}
		case "data":
			data = chunk
		}
		pos += size
		if size%2 == 1 {
			pos++
		}
	}
	if len(data) == 0 || channels == 0 || sampleRate == 0 {
		return nil, 0, fmt.Errorf("incomplete WAV chunks")
	}

	bytesPerSample := int(bitsPerSample) / 8
	frameBytes := bytesPerSample * int(channels)
	if bytesPerSample == 0 || frameBytes == 0 {
		return nil, 0, fmt.Errorf("invalid WAV bit depth %d", bitsPerSample)
	}
	frames := len(data) / frameBytes
	out := make([]float64, frames)
	invCh := 1.0 / float64(channels)

	for i := 0; i < frames; i++ {
		base := i * frameBytes
		var acc float64
		for c := 0; c < int(channels); c++ {
			off := base + c*bytesPerSample
			switch {
			case audioFmt == 1 && bitsPerSample == 16:
				acc += float64(int16(binary.LittleEndian.Uint16(data[off:]))) / 32768.0
			case audioFmt == 1 && bitsPerSample == 24:
				v := int32(data[off]) | int32(data[off+1])<<8 | int32(data[off+2])<<16
				if v&0x800000 != 0 {
					v |= ^0xFFFFFF
				}
				acc += float64(v) / 8388608.0
			case audioFmt == 1 && bitsPerSample == 32:
				acc += float64(int32(binary.LittleEndian.Uint32(data[off:]))) / 2147483648.0
			case audioFmt == 3 && bitsPerSample == 32:
				acc += float64(math.Float32frombits(binary.LittleEndian.Uint32(data[off:])))
			default:
				return nil, 0, fmt.Errorf("unsupported WAV format=%d bits=%d", audioFmt, bitsPerSample)
			}
		}
		out[i] = acc * invCh
	}
	return out, int(sampleRate), nil
}

// fftRadix2 computes an in-place Cooley-Tukey FFT on a power-of-2 slice.
func fftRadix2(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		ang := -2.0 * math.Pi / float64(size)
		wStep := cmplx.Rect(1, ang)
		half := size >> 1
		for i := 0; i < n; i += size {
			w := complex(1, 0)
			for j := 0; j < half; j++ {
				u := a[i+j]
				v := a[i+j+half] * w
				a[i+j] = u + v
				a[i+j+half] = u - v
				w *= wStep
			}
		}
	}
}

func linToDB(v float64) float64 {
	if v <= 1e-9 {
		return -96.0
	}
	return 20.0 * math.Log10(v)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
