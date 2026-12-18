package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

const dawSessionFilename = "daw_session.json"

// DefaultDAWTrackFX returns neutral bypass-equivalent FX settings for a mixer channel.
func DefaultDAWTrackFX() model.DAWTrackFX {
	return model.DAWTrackFX{
		HighPassHz:      20,
		LowPassHz:       20000,
		EQLowDB:         0,
		EQMidDB:         0,
		EQHighDB:        0,
		CompThresholdDB: -12,
		CompRatio:       1,
		ReverbMix:       0,
	}
}

// DefaultDAWMasterFX returns neutral master bus settings.
func DefaultDAWMasterFX() model.DAWMasterFX {
	return model.DAWMasterFX{
		HighPassHz:      20,
		LowPassHz:       20000,
		EQLowDB:         0,
		EQMidDB:         0,
		EQHighDB:        0,
		CompThresholdDB: -8,
		CompRatio:       1,
		ReverbMix:       0,
		VolumeDB:        0,
		NormalizeLUFS:   true,
	}
}

// LoadDAWSession reads outputs/<slug>/daw_session.json if present.
func LoadDAWSession(outDir string) (*model.DAWProjectSession, error) {
	p := filepath.Join(outDir, dawSessionFilename)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var sess model.DAWProjectSession
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

// SaveDAWSession persists outputs/<slug>/daw_session.json atomically.
func SaveDAWSession(outDir string, sess *model.DAWProjectSession) error {
	if sess == nil {
		return fmt.Errorf("nil DAW session")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	sess.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(outDir, dawSessionFilename)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// BuildDefaultDAWSession seeds a timeline arrangement from a project's existing audio tracks.
func BuildDefaultDAWSession(st *model.ProjectState) *model.DAWProjectSession {
	clips := make([]model.DAWClip, 0, len(st.Tracks))
	cursor := 0.0
	crossfadeOverlap := 0.0
	if len(st.Tracks) > 1 {
		crossfadeOverlap = 2.0
	}

	colors := []string{"#5b8def", "#3fb984", "#c98a3b", "#a970ff", "#e06c75", "#4db6ac"}
	for i, tr := range st.Tracks {
		dur := tr.Duration
		if dur <= 0 {
			dur = 30
		}
		fadeIn := 0.0
		fadeOut := 0.0
		if i > 0 && crossfadeOverlap > 0 && dur > crossfadeOverlap*2 {
			fadeIn = crossfadeOverlap
		}
		if i < len(st.Tracks)-1 && crossfadeOverlap > 0 && dur > crossfadeOverlap*2 {
			fadeOut = crossfadeOverlap
		}
		clips = append(clips, model.DAWClip{
			ID:                fmt.Sprintf("clip_%d", i+1),
			TrackID:           "track_1",
			Title:             tr.CleanTitle,
			SourceFile:        tr.Filename,
			StartSec:          cursor,
			OffsetSec:         0,
			DurationSec:       dur,
			SourceDurationSec: dur,
			FadeInSec:         fadeIn,
			FadeOutSec:        fadeOut,
			GainDB:            0,
			Color:             colors[i%len(colors)],
		})
		step := dur - crossfadeOverlap
		if step < 1 {
			step = dur
		}
		cursor += step
	}

	bpm := 100
	if st.MoodProfile != nil && st.MoodProfile.TempoBPM > 0 {
		bpm = st.MoodProfile.TempoBPM
	}

	return &model.DAWProjectSession{
		ProjectSlug: st.Slug,
		ProjectName: st.Name,
		BPM:         bpm,
		SampleRate:  48000,
		Tracks: []model.DAWTrack{
			{
				ID:       "track_1",
				Name:     "Main Arrangement",
				VolumeDB: 0,
				Pan:      0,
				FX:       DefaultDAWTrackFX(),
				Clips:    clips,
			},
			{
				ID:       "track_2",
				Name:     "Layer / Counterline",
				VolumeDB: 0,
				Pan:      0,
				FX:       DefaultDAWTrackFX(),
				Clips:    []model.DAWClip{},
			},
		},
		MasterFX:  DefaultDAWMasterFX(),
		UpdatedAt: time.Now().UTC(),
	}
}

// ComputeWaveformPeaks decodes audioPath via FFmpeg to 8 kHz mono float32 and buckets into peak amplitudes [0..1].
func ComputeWaveformPeaks(ctx context.Context, ffmpegBin, ffprobeBin, audioPath string, buckets int) ([]float32, float64, error) {
	if ffmpegBin == "" {
		return nil, 0, fmt.Errorf("ffmpeg not found")
	}
	if buckets <= 0 {
		buckets = 360
	}
	if buckets > 2000 {
		buckets = 2000
	}

	dur, _, _ := probeAudio(ctx, ffprobeBin, audioPath)

	cmd := exec.CommandContext(
		ctx,
		ffmpegBin,
		"-hide_banner", "-loglevel", "error",
		"-i", audioPath,
		"-vn",
		"-ac", "1",
		"-ar", "8000",
		"-f", "f32le",
		"pipe:1",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, dur, fmt.Errorf("decode peaks: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	raw := stdout.Bytes()
	nSamples := len(raw) / 4
	if nSamples == 0 {
		return make([]float32, buckets), dur, nil
	}
	if dur <= 0 {
		dur = float64(nSamples) / 8000.0
	}

	peaks := make([]float32, buckets)
	for b := 0; b < buckets; b++ {
		s0 := (b * nSamples) / buckets
		s1 := ((b + 1) * nSamples) / buckets
		if s1 <= s0 {
			s1 = s0 + 1
		}
		if s1 > nSamples {
			s1 = nSamples
		}
		var maxAbs float32
		for i := s0; i < s1; i++ {
			bits := binary.LittleEndian.Uint32(raw[i*4 : i*4+4])
			v := float32(math.Abs(float64(math.Float32frombits(bits))))
			if !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) && v > maxAbs {
				maxAbs = v
			}
		}
		if maxAbs > 1.0 {
			maxAbs = 1.0
		}
		peaks[b] = maxAbs
	}
	return peaks, dur, nil
}

// BuildDAWFilterGraph builds the FFmpeg input file list and filter_complex script for mixing a DAW session.
func BuildDAWFilterGraph(sess *model.DAWProjectSession, resolvePath func(string) (string, error)) ([]string, string, float64, error) {
	if sess == nil {
		return nil, "", 0, fmt.Errorf("nil DAW session")
	}

	anySolo := false
	for _, tr := range sess.Tracks {
		if tr.Solo {
			anySolo = true
			break
		}
	}

	var inputPaths []string
	var sb strings.Builder
	var trackLabels []string
	totalDur := 0.0
	clipInputIdx := 0

	for tIdx, tr := range sess.Tracks {
		if tr.Mute || (anySolo && !tr.Solo) {
			continue
		}
		var clipLabels []string
		for cIdx, cl := range tr.Clips {
			if cl.Mute || cl.DurationSec <= 0.05 {
				continue
			}
			resolved, err := resolvePath(cl.SourceFile)
			if err != nil {
				return nil, "", 0, fmt.Errorf("clip %q (%s): %w", cl.Title, cl.SourceFile, err)
			}
			inIdx := clipInputIdx
			clipInputIdx++
			inputPaths = append(inputPaths, resolved)

			startSec := math.Max(0, cl.StartSec)
			offsetSec := math.Max(0, cl.OffsetSec)
			durSec := math.Max(0.05, cl.DurationSec)
			endSec := startSec + durSec
			if endSec > totalDur {
				totalDur = endSec
			}

			lbl := fmt.Sprintf("[c_%d_%d]", tIdx, cIdx)
			var chain []string
			chain = append(chain,
				fmt.Sprintf("aformat=sample_rates=48000:channel_layouts=stereo"),
				fmt.Sprintf("atrim=start=%.4f:duration=%.4f", offsetSec, durSec),
				"asetpts=PTS-STARTPTS",
			)
			if cl.FadeInSec > 0.01 {
				fi := math.Min(cl.FadeInSec, durSec*0.9)
				chain = append(chain, fmt.Sprintf("afade=t=in:st=0:d=%.4f:curve=qsin", fi))
			}
			if cl.FadeOutSec > 0.01 {
				fo := math.Min(cl.FadeOutSec, durSec*0.9)
				stOut := math.Max(0, durSec-fo)
				chain = append(chain, fmt.Sprintf("afade=t=out:st=%.4f:d=%.4f:curve=qsin", stOut, fo))
			}
			if math.Abs(cl.GainDB) > 0.05 {
				chain = append(chain, fmt.Sprintf("volume=%.2fdB", cl.GainDB))
			}
			delayMS := int(math.Round(startSec * 1000.0))
			if delayMS > 0 {
				chain = append(chain, fmt.Sprintf("adelay=%d|%d", delayMS, delayMS))
			}

			fmt.Fprintf(&sb, "[%d:a]%s%s;\n", inIdx, strings.Join(chain, ","), lbl)
			clipLabels = append(clipLabels, lbl)
		}

		if len(clipLabels) == 0 {
			continue
		}

		trMixLbl := fmt.Sprintf("[trmix_%d]", tIdx)
		if len(clipLabels) == 1 {
			fmt.Fprintf(&sb, "%sanull%s;\n", clipLabels[0], trMixLbl)
		} else {
			fmt.Fprintf(&sb, "%samix=inputs=%d:duration=longest:dropout_transition=0:normalize=0%s;\n",
				strings.Join(clipLabels, ""), len(clipLabels), trMixLbl)
		}

		trOutLbl := fmt.Sprintf("[tr_%d]", tIdx)
		appendFXAndPanChain(&sb, trMixLbl, trOutLbl, tr.FX, tr.VolumeDB, tr.Pan, fmt.Sprintf("t%d", tIdx))
		trackLabels = append(trackLabels, trOutLbl)
	}

	if len(trackLabels) == 0 || totalDur <= 0.05 {
		return nil, "", 0, fmt.Errorf("no audible unmuted clips to bounce")
	}

	masterInLbl := "[master_in]"
	if len(trackLabels) == 1 {
		fmt.Fprintf(&sb, "%sanull%s;\n", trackLabels[0], masterInLbl)
	} else {
		fmt.Fprintf(&sb, "%samix=inputs=%d:duration=longest:dropout_transition=0:normalize=0%s;\n",
			strings.Join(trackLabels, ""), len(trackLabels), masterInLbl)
	}

	masterFX := model.DAWTrackFX{
		HighPassHz:      sess.MasterFX.HighPassHz,
		LowPassHz:       sess.MasterFX.LowPassHz,
		EQLowDB:         sess.MasterFX.EQLowDB,
		EQMidDB:         sess.MasterFX.EQMidDB,
		EQHighDB:        sess.MasterFX.EQHighDB,
		CompThresholdDB: sess.MasterFX.CompThresholdDB,
		CompRatio:       sess.MasterFX.CompRatio,
		ReverbMix:       sess.MasterFX.ReverbMix,
	}
	appendFXAndPanChain(&sb, masterInLbl, "[master_fx]", masterFX, sess.MasterFX.VolumeDB, 0, "m")
	fmt.Fprintf(&sb, "[master_fx]alimiter=limit=0.891:attack=5:release=50[aout]\n")

	return inputPaths, sb.String(), totalDur, nil
}

func appendFXAndPanChain(sb *strings.Builder, inLbl, outLbl string, fx model.DAWTrackFX, volDB, pan float64, tag string) {
	var filters []string
	if fx.HighPassHz > 22 {
		hp := math.Min(12000, math.Max(20, fx.HighPassHz))
		filters = append(filters, fmt.Sprintf("highpass=f=%.1f", hp))
	}
	if fx.LowPassHz > 100 && fx.LowPassHz < 19500 {
		lp := math.Min(19500, math.Max(100, fx.LowPassHz))
		filters = append(filters, fmt.Sprintf("lowpass=f=%.1f", lp))
	}
	if math.Abs(fx.EQLowDB) > 0.1 {
		filters = append(filters, fmt.Sprintf("bass=g=%.2f:f=120", clampFloat(fx.EQLowDB, -18, 18)))
	}
	if math.Abs(fx.EQMidDB) > 0.1 {
		filters = append(filters, fmt.Sprintf("equalizer=f=1000:t=q:w=1.0:g=%.2f", clampFloat(fx.EQMidDB, -18, 18)))
	}
	if math.Abs(fx.EQHighDB) > 0.1 {
		filters = append(filters, fmt.Sprintf("treble=g=%.2f:f=6000", clampFloat(fx.EQHighDB, -18, 18)))
	}
	if fx.CompRatio > 1.05 {
		threshLin := math.Pow(10, clampFloat(fx.CompThresholdDB, -40, -1)/20.0)
		threshLin = clampFloat(threshLin, 0.001, 0.95)
		ratio := clampFloat(fx.CompRatio, 1.0, 20.0)
		filters = append(filters, fmt.Sprintf("acompressor=threshold=%.4f:ratio=%.2f:attack=10:release=120", threshLin, ratio))
	}

	preRevLbl := inLbl
	if len(filters) > 0 {
		preRevLbl = fmt.Sprintf("[%s_eqc]", tag)
		fmt.Fprintf(sb, "%s%s%s;\n", inLbl, strings.Join(filters, ","), preRevLbl)
	}

	postRevLbl := preRevLbl
	mix := clampFloat(fx.ReverbMix, 0, 1)
	if mix > 0.01 {
		postRevLbl = fmt.Sprintf("[%s_rev]", tag)
		dryW := 1.0 - mix*0.5
		wetW := mix
		fmt.Fprintf(sb,
			"%sasplit=2[%s_dry][%s_w0];[%s_w0]aecho=0.8:0.88:35|70|110:0.28|0.18|0.10,volume=%.3f[%s_wet];[%s_dry]volume=%.3f[%s_dryv];[%s_dryv][%s_wet]amix=inputs=2:duration=first:normalize=0%s;\n",
			preRevLbl, tag, tag, tag, wetW, tag, tag, dryW, tag, tag, tag, postRevLbl,
		)
	}

	var tail []string
	if math.Abs(volDB) > 0.05 {
		tail = append(tail, fmt.Sprintf("volume=%.2fdB", clampFloat(volDB, -60, 18)))
	}
	if math.Abs(pan) > 0.01 {
		p := clampFloat(pan, -1, 1)
		lGain := math.Min(1.0, 1.0-p)
		rGain := math.Min(1.0, 1.0+p)
		tail = append(tail, fmt.Sprintf("pan=stereo|c0=%.3f*c0|c1=%.3f*c1", lGain, rGain))
	}
	if len(tail) == 0 {
		fmt.Fprintf(sb, "%sanull%s;\n", postRevLbl, outLbl)
	} else {
		fmt.Fprintf(sb, "%s%s%s;\n", postRevLbl, strings.Join(tail, ","), outLbl)
	}
}

// BounceDAWSession mixes all audible clips/tracks/FX via FFmpeg and exports a 48 kHz stereo WAV to dstPath.
func BounceDAWSession(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	sess *model.DAWProjectSession,
	resolvePath func(string) (string, error),
	dstPath string,
	normalizeLUFS bool,
) (float64, error) {
	if cfg == nil || cfg.FFmpegBin == "" {
		return 0, fmt.Errorf("ffmpeg not found")
	}
	inputs, filterScript, _, err := BuildDAWFilterGraph(sess, resolvePath)
	if err != nil {
		return 0, err
	}

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return 0, err
	}

	workDir := filepath.Dir(dstPath)
	scriptPath := filepath.Join(workDir, ".daw_bounce_filter.txt")
	defer os.Remove(scriptPath)
	if err := os.WriteFile(scriptPath, []byte(filterScript), 0o644); err != nil {
		return 0, err
	}

	rawMix := dstPath
	if normalizeLUFS {
		rawMix = dstPath + ".raw.wav"
		defer os.Remove(rawMix)
	}

	if bus != nil {
		bus.Progress("daw", "bounce", 25, fmt.Sprintf("Mixing %d DAW clip(s) via FFmpeg...", len(inputs)))
	}

	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	for _, inPath := range inputs {
		args = append(args, "-i", inPath)
	}
	args = append(args,
		"-filter_complex_script", scriptPath,
		"-map", "[aout]",
		"-c:a", "pcm_s16le",
		"-ar", "48000",
		"-ac", "2",
		rawMix,
	)
	if err := runFFmpeg(ctx, cfg.FFmpegBin, args...); err != nil {
		return 0, fmt.Errorf("daw bounce mix: %w", err)
	}

	if normalizeLUFS {
		if bus != nil {
			bus.Progress("daw", "bounce", 70, "Applying two-pass -14 LUFS mastering polish...")
		}
		if err := normalizeTrackTwoPass(ctx, cfg.FFmpegBin, rawMix, dstPath, true); err != nil {
			return 0, fmt.Errorf("daw bounce loudnorm: %w", err)
		}
	}

	dur, _, _ := probeAudio(ctx, cfg.FFprobeBin, dstPath)
	if bus != nil {
		bus.Progress("daw", "bounce", 100, fmt.Sprintf("Bounced %.1fs WAV to %s", dur, filepath.Base(dstPath)))
	}
	return dur, nil
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}
