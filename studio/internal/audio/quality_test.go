package audio

import (
	"context"
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAnalyzeSamplesDetectsCleanVsArtifacts(t *testing.T) {
	const sr = 48000
	const n = sr * 4 // 4 seconds

	// 1. Clean warm harmonic chord with natural dynamics -> should pass with high score.
	clean := make([]float64, n)
	for i := range clean {
		ts := float64(i) / sr
		env := 0.55 + 0.35*math.Sin(2*math.Pi*0.5*ts)
		clean[i] = env * (0.35*math.Sin(2*math.Pi*220*ts) +
			0.25*math.Sin(2*math.Pi*330*ts) +
			0.18*math.Sin(2*math.Pi*440*ts))
	}
	repClean := AnalyzeSamples(clean, sr, 3.5)
	if !repClean.Passed || repClean.Score < 85 {
		t.Fatalf("expected clean chord to pass with high score, got %+v", repClean)
	}

	// 2. White noise / harsh hiss -> should fail with high_freq_hiss and cluttered_mud.
	rng := rand.New(rand.NewSource(42))
	noisy := make([]float64, n)
	for i := range noisy {
		noisy[i] = (rng.Float64()*2 - 1) * 0.4
	}
	repNoisy := AnalyzeSamples(noisy, sr, 0)
	if repNoisy.Passed || !slices.Contains(repNoisy.Flags, "high_freq_hiss") || !slices.Contains(repNoisy.Flags, "cluttered_mud") {
		t.Fatalf("expected white noise to fail with hiss+clutter flags, got %+v", repNoisy)
	}
	if repNoisy.Score >= repClean.Score {
		t.Fatalf("expected noisy score (%d) < clean score (%d)", repNoisy.Score, repClean.Score)
	}

	// 3. Hard-clipped square-ish waveform -> should flag clipping and low_dynamics.
	clipped := make([]float64, n)
	for i := range clipped {
		ts := float64(i) / sr
		v := 4.0 * math.Sin(2*math.Pi*220*ts)
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		clipped[i] = v
	}
	repClip := AnalyzeSamples(clipped, sr, 0)
	if repClip.Passed || !slices.Contains(repClip.Flags, "clipping") {
		t.Fatalf("expected clipped signal to fail with clipping flag, got %+v", repClip)
	}

	// 4. Short duration cutoff -> should flag short_duration.
	repShort := AnalyzeSamples(clean, sr, 10.0)
	if repShort.Passed || !slices.Contains(repShort.Flags, "short_duration") {
		t.Fatalf("expected short track to fail with short_duration, got %+v", repShort)
	}

	// 5. Lush frequency-separated orchestral chord with soft intro -> should PASS with high score.
	orch := make([]float64, n)
	for i := range orch {
		ts := float64(i) / sr
		// Soft -50 dBFS intro for first 1.2s, then full register-separated orchestral chord
		// (82 Hz contrabass, 247 Hz cello/viola, 1318 Hz violin melody, 2637 Hz harp shimmer).
		env := 0.006
		if ts > 1.2 {
			env = 0.65
		}
		orch[i] = env * (0.28*math.Sin(2*math.Pi*82.41*ts) +
			0.22*math.Sin(2*math.Pi*246.94*ts) +
			0.26*math.Sin(2*math.Pi*1318.51*ts) +
			0.12*math.Sin(2*math.Pi*2637.02*ts))
	}
	repOrch := AnalyzeSamples(orch, sr, 3.5)
	if !repOrch.Passed || repOrch.Score < 85 {
		t.Fatalf("expected clean frequency-separated orchestra with soft intro to pass, got %+v", repOrch)
	}

	// 6. Clashing dissonant beating cluster (closely spaced ~35 Hz apart in midband) -> should flag dissonant_roughness.
	clash := make([]float64, n)
	for i := range clash {
		ts := float64(i) / sr
		clash[i] = 0.22*math.Sin(2*math.Pi*600*ts) +
			0.22*math.Sin(2*math.Pi*647*ts) +
			0.22*math.Sin(2*math.Pi*694*ts) +
			0.22*math.Sin(2*math.Pi*741*ts)
	}
	repClash := AnalyzeSamples(clash, sr, 0)
	if repClash.Passed || !slices.Contains(repClash.Flags, "dissonant_roughness") {
		t.Fatalf("expected dissonant midband cluster to flag dissonant_roughness, got %+v", repClash)
	}

	// 7. Heavy low-mid mud pileup (dense broadband 200-450 Hz noise drowning out presence) -> should flag low_mid_mud.
	mud := make([]float64, n)
	for i := range mud {
		ts := float64(i) / sr
		var v float64
		for f := 180.0; f <= 460.0; f += 19.0 {
			v += math.Sin(2*math.Pi*f*ts + f)
		}
		mud[i] = (v / 18.0) * 0.65
	}
	repMud := AnalyzeSamples(mud, sr, 0)
	if !slices.Contains(repMud.Flags, "low_mid_mud") {
		t.Fatalf("expected dense 180-460 Hz pileup to flag low_mid_mud, got %+v", repMud)
	}
}

func TestAnalyzeAudioFileWAVDirectDecode(t *testing.T) {
	const sr = 48000
	const n = sr * 2
	wavPath := filepath.Join(t.TempDir(), "chord.wav")
	writePCM16StereoWAV(t, wavPath, sr, n)

	// Pass empty ffmpegBin to verify pure-Go WAV decoding needs no external process.
	rep, err := AnalyzeAudioFile(context.Background(), "", wavPath, 1.5)
	if err != nil {
		t.Fatalf("AnalyzeAudioFile WAV direct decode failed: %v", err)
	}
	if !rep.Passed || rep.DurationSec < 1.9 || rep.DurationSec > 2.1 {
		t.Fatalf("unexpected direct WAV report: %+v", rep)
	}
}

func writePCM16StereoWAV(t *testing.T, path string, sr, frames int) {
	t.Helper()
	dataSize := frames * 4
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 2)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sr))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sr*4))
	binary.LittleEndian.PutUint16(buf[32:34], 4)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i := 0; i < frames; i++ {
		ts := float64(i) / float64(sr)
		v := 0.45*math.Sin(2*math.Pi*261.63*ts) + 0.25*math.Sin(2*math.Pi*392.0*ts)
		s := int16(v * 32767)
		off := 44 + i*4
		binary.LittleEndian.PutUint16(buf[off:], uint16(s))
		binary.LittleEndian.PutUint16(buf[off+2:], uint16(s))
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatalf("write wav: %v", err)
	}
}
