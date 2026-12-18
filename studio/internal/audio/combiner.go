package audio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

var leadingNumRe = regexp.MustCompile(`^\d+\s*[-_.]\s*`)

// IsAudioExt reports whether name has a supported local audio extension.
func IsAudioExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".wav", ".mp3", ".flac", ".m4a", ".aac", ".ogg":
		return true
	default:
		return false
	}
}

// ScanSingleTrack probes a single audio file and returns it as Track #1.
func ScanSingleTrack(ctx context.Context, cfg *config.Config, filePath, albumName string) (model.Track, error) {
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() {
		return model.Track{}, fmt.Errorf("audio file not found: %s", filePath)
	}
	name := filepath.Base(filePath)
	if !IsAudioExt(name) {
		return model.Track{}, fmt.Errorf("unsupported audio file %q", name)
	}
	var ffprobeBin string
	if cfg != nil {
		ffprobeBin = cfg.FFprobeBin
	}
	dur, sr, ch := probeAudio(ctx, ffprobeBin, filePath)
	return model.Track{
		Index:      1,
		Filename:   name,
		Path:       filePath,
		CleanTitle: CleanTrackTitle(name, albumName),
		Duration:   dur,
		SampleRate: sr,
		Channels:   ch,
	}, nil
}

// ScanTracks discovers and probes audio files inside projectDir.
func ScanTracks(ctx context.Context, cfg *config.Config, projectDir string) ([]model.Track, error) {
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return nil, fmt.Errorf("read project dir: %w", err)
	}
	albumName := filepath.Base(projectDir)
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if IsAudioExt(e.Name()) {
			files = append(files, e.Name())
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i]) < strings.ToLower(files[j])
	})

	tracks := make([]model.Track, 0, len(files))
	for i, name := range files {
		full := filepath.Join(projectDir, name)
		dur, sr, ch := probeAudio(ctx, cfg.FFprobeBin, full)
		tracks = append(tracks, model.Track{
			Index:      i + 1,
			Filename:   name,
			Path:       full,
			CleanTitle: CleanTrackTitle(name, albumName),
			Duration:   dur,
			SampleRate: sr,
			Channels:   ch,
		})
	}
	return tracks, nil
}

// CleanTrackTitle strips extension, album prefix ("Midnight Bebop_ "), and leading track numbers.
func CleanTrackTitle(filename, albumName string) string {
	base := strings.TrimSuffix(filename, filepath.Ext(filename))
	base = leadingNumRe.ReplaceAllString(base, "")
	if albumName != "" {
		for _, sep := range []string{"_ ", "_-", " - ", ":"} {
			prefix := albumName + sep
			if strings.HasPrefix(strings.ToLower(base), strings.ToLower(prefix)) {
				base = strings.TrimSpace(base[len(prefix):])
				break
			}
		}
		if strings.HasPrefix(strings.ToLower(base), strings.ToLower(albumName+"_")) {
			base = strings.TrimSpace(base[len(albumName)+1:])
		}
	}
	base = strings.TrimSpace(strings.TrimLeft(base, "-_ "))
	if base == "" {
		return strings.TrimSuffix(filename, filepath.Ext(filename))
	}
	return base
}

// CombineAndMaster normalizes tracks to -14 LUFS (with transparent mastering polish enabled),
// sequences (single or looped target duration), applies equal-power acrossfade, and computes chapters.
func CombineAndMaster(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	tracks []model.Track,
	outDir string,
	targetMinutes int,
	crossfadeSec float64,
) (string, float64, []model.Chapter, error) {
	return CombineAndMasterWithOptions(ctx, cfg, bus, tracks, outDir, targetMinutes, crossfadeSec, true)
}

// CombineAndMasterWithOptions adds optional transparent mastering polish (28 Hz sub-rumble high-pass
// and subtle 14.5 kHz air-hiss shelf) before two-pass -14 LUFS loudness normalization.
func CombineAndMasterWithOptions(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	tracks []model.Track,
	outDir string,
	targetMinutes int,
	crossfadeSec float64,
	masteringPolish bool,
) (string, float64, []model.Chapter, error) {
	if len(tracks) == 0 {
		return "", 0, nil, fmt.Errorf("no tracks to combine")
	}
	if cfg.FFmpegBin == "" {
		return "", 0, nil, fmt.Errorf("ffmpeg not found")
	}
	if crossfadeSec < 0 {
		crossfadeSec = 0
	}
	if crossfadeSec > 10 {
		crossfadeSec = 10
	}

	normDir := filepath.Join(outDir, "norm")
	if err := os.MkdirAll(normDir, 0o755); err != nil {
		return "", 0, nil, err
	}

	normPaths := make([]string, len(tracks))
	normDurs := make([]float64, len(tracks))
	for i, tr := range tracks {
		pct := float64(i+1) / float64(len(tracks)) * 60.0
		bus.Progress("audio", "normalize", pct, fmt.Sprintf("Mastering track %d/%d (-14 LUFS): %s", i+1, len(tracks), tr.CleanTitle))
		dst := filepath.Join(normDir, fmt.Sprintf("norm_%03d.wav", i+1))
		if err := normalizeTrackTwoPass(ctx, cfg.FFmpegBin, tr.Path, dst, masteringPolish); err != nil {
			return "", 0, nil, fmt.Errorf("normalize %s: %w", tr.Filename, err)
		}
		d, _, _ := probeAudio(ctx, cfg.FFprobeBin, dst)
		if d <= 0 {
			d = tr.Duration
		}
		normPaths[i] = dst
		normDurs[i] = d
	}

	// Build playback sequence (play once OR seamlessly loop to targetMinutes).
	seqPaths := make([]string, 0, len(tracks))
	seqDurs := make([]float64, 0, len(tracks))
	seqTitles := make([]string, 0, len(tracks))

	targetSec := float64(targetMinutes) * 60.0
	if targetSec <= 0 {
		for i, tr := range tracks {
			seqPaths = append(seqPaths, normPaths[i])
			seqDurs = append(seqDurs, normDurs[i])
			seqTitles = append(seqTitles, tr.CleanTitle)
		}
	} else {
		var cum float64
		idx := 0
		for cum < targetSec && idx < 200 {
			ti := idx % len(tracks)
			seqPaths = append(seqPaths, normPaths[ti])
			seqDurs = append(seqDurs, normDurs[ti])
			seqTitles = append(seqTitles, tracks[ti].CleanTitle)
			if idx == 0 {
				cum += normDurs[ti]
			} else {
				cum += math.Max(1, normDurs[ti]-crossfadeSec)
			}
			idx++
		}
	}

	bus.Progress("audio", "crossfade", 75, fmt.Sprintf("Crossfading %d track segments (%.1fs equal-power)...", len(seqPaths), crossfadeSec))
	masterPath := filepath.Join(outDir, "master_mix.wav")

	if len(seqPaths) == 1 {
		if err := copyFile(seqPaths[0], masterPath); err != nil {
			return "", 0, nil, err
		}
	} else {
		scriptPath := filepath.Join(outDir, "crossfade_filter.txt")
		filterText := BuildCrossfadeFilter(seqDurs, crossfadeSec)
		if err := os.WriteFile(scriptPath, []byte(filterText), 0o644); err != nil {
			return "", 0, nil, err
		}

		args := []string{"-y"}
		for _, p := range seqPaths {
			args = append(args, "-i", p)
		}
		args = append(args,
			"-filter_complex_script", scriptPath,
			"-map", "[aout]",
			"-c:a", "pcm_s16le",
			"-ar", "48000",
			"-ac", "2",
			masterPath,
		)
		if err := runFFmpeg(ctx, cfg.FFmpegBin, args...); err != nil {
			return "", 0, nil, fmt.Errorf("crossfade combine: %w", err)
		}
	}

	totalDur, _, _ := probeAudio(ctx, cfg.FFprobeBin, masterPath)
	chapters := ComputeChapters(seqDurs, seqTitles, crossfadeSec, totalDur)
	bus.Progress("audio", "crossfade", 100, fmt.Sprintf("Mastered %.1f min mix with %d chapters", totalDur/60.0, len(chapters)))
	return masterPath, totalDur, chapters, nil
}

// BuildCrossfadeFilter constructs an FFmpeg acrossfade chain + final 3s fade-out.
func BuildCrossfadeFilter(durs []float64, fadeSec float64) string {
	n := len(durs)
	if n <= 1 {
		return "[0:a]anull[aout]"
	}
	var sb strings.Builder
	prevLabel := "[0:a]"
	for i := 1; i < n; i++ {
		outLabel := fmt.Sprintf("[xf%d]", i)
		if i == n-1 {
			outLabel = "[xf_end]"
		}
		d := fadeSec
		if durs[i] > 0 && d > durs[i]*0.4 {
			d = math.Max(0.2, durs[i]*0.3)
		}
		if d <= 0 {
			fmt.Fprintf(&sb, "%s[%d:a]concat=n=2:v=0:a=1%s;\n", prevLabel, i, outLabel)
		} else {
			fmt.Fprintf(&sb, "%s[%d:a]acrossfade=d=%.2f:c1=qsin:c2=qsin%s;\n", prevLabel, i, d, outLabel)
		}
		prevLabel = outLabel
	}

	var approxTotal float64
	for i, d := range durs {
		if i == 0 {
			approxTotal += d
		} else {
			approxTotal += math.Max(0.5, d-fadeSec)
		}
	}
	if approxTotal > 6 {
		fmt.Fprintf(&sb, "[xf_end]afade=t=out:st=%.2f:d=3.0[aout]\n", approxTotal-3.2)
	} else {
		sb.WriteString("[xf_end]anull[aout]\n")
	}
	return sb.String()
}

// ComputeChapters computes YouTube-compliant timestamps (starting at 00:00).
func ComputeChapters(durs []float64, titles []string, crossfadeSec float64, totalDur float64) []model.Chapter {
	if len(durs) == 0 {
		return nil
	}
	if totalDur <= 0 {
		for i, d := range durs {
			if i == 0 {
				totalDur += d
			} else {
				totalDur += math.Max(0, d-crossfadeSec)
			}
		}
	}
	useHours := totalDur >= 3600

	chapters := make([]model.Chapter, 0, len(durs))
	var cursor float64
	for i := range durs {
		title := fmt.Sprintf("Track %d", i+1)
		if i < len(titles) && strings.TrimSpace(titles[i]) != "" {
			title = strings.TrimSpace(titles[i])
		}
		ts := FormatTimestamp(cursor, useHours)
		chapters = append(chapters, model.Chapter{
			Index:     i + 1,
			Title:     title,
			StartSec:  cursor,
			Timestamp: ts,
		})
		step := durs[i] - crossfadeSec
		if step < 10 {
			step = durs[i]
		}
		cursor += step
	}
	return chapters
}

// FormatTimestamp formats seconds as MM:SS or H:MM:SS.
func FormatTimestamp(sec float64, includeHours bool) string {
	if sec < 0 {
		sec = 0
	}
	total := int(math.Floor(sec + 0.5))
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if includeHours || h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

type loudnormStats struct {
	InputI       string `json:"input_i"`
	InputTP      string `json:"input_tp"`
	InputLRA     string `json:"input_lra"`
	InputThresh  string `json:"input_thresh"`
	TargetOffset string `json:"target_offset"`
}

const masteringPolishPrefix = "highpass=f=28:poles=2,treble=g=-1.5:f=14500:w=0.7,"

func normalizeTrackTwoPass(ctx context.Context, ffmpegBin, srcPath, dstPath string, polish bool) error {
	prefix := ""
	if polish {
		prefix = masteringPolishPrefix
	}
	// Pass 1: measure EBU R128 loudness (-map 0:a:0 ignores embedded mjpeg cover art).
	pass1 := exec.CommandContext(
		ctx,
		ffmpegBin, "-y",
		"-i", srcPath,
		"-vn", "-map", "0:a:0",
		"-af", prefix+"loudnorm=I=-14:TP=-1.0:LRA=11:print_format=json",
		"-f", "null", "-",
	)
	var stderr bytes.Buffer
	pass1.Stderr = &stderr
	err := pass1.Run()

	stats, ok := parseLoudnormJSON(stderr.String())
	if err == nil && ok {
		af := fmt.Sprintf(
			"%sloudnorm=I=-14:TP=-1.0:LRA=11:measured_I=%s:measured_TP=%s:measured_LRA=%s:measured_thresh=%s:offset=%s:linear=true",
			prefix, stats.InputI, stats.InputTP, stats.InputLRA, stats.InputThresh, stats.TargetOffset,
		)
		if runErr := runFFmpeg(ctx, ffmpegBin,
			"-y", "-i", srcPath, "-vn", "-map", "0:a:0",
			"-af", af, "-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2", dstPath,
		); runErr == nil {
			return nil
		}
	}

	// Fallback: single-pass loudnorm (handles edge cases like ultra-short tones).
	return runFFmpeg(ctx, ffmpegBin,
		"-y", "-i", srcPath, "-vn", "-map", "0:a:0",
		"-af", prefix+"loudnorm=I=-14:TP=-1.0:LRA=11",
		"-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2", dstPath,
	)
}

func parseLoudnormJSON(stderr string) (loudnormStats, bool) {
	var out loudnormStats
	start := strings.LastIndexByte(stderr, '{')
	end := strings.LastIndexByte(stderr, '}')
	if start < 0 || end <= start {
		return out, false
	}
	if err := json.Unmarshal([]byte(stderr[start:end+1]), &out); err != nil {
		return out, false
	}
	if out.InputI == "" || strings.EqualFold(out.InputI, "-inf") {
		return out, false
	}
	return out, true
}

func probeAudio(ctx context.Context, ffprobeBin, path string) (float64, int, int) {
	if ffprobeBin == "" {
		return 0, 48000, 2
	}
	cmd := exec.CommandContext(
		ctx,
		ffprobeBin,
		"-v", "error",
		"-select_streams", "a:0",
		"-show_entries", "format=duration:stream=sample_rate,channels",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0, 48000, 2
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return 0, 48000, 2
	}
	dur, _ := strconv.ParseFloat(parsed.Format.Duration, 64)
	sr := 48000
	ch := 2
	if len(parsed.Streams) > 0 {
		if parsed.Streams[0].SampleRate != "" {
			if v, err := strconv.Atoi(parsed.Streams[0].SampleRate); err == nil {
				sr = v
			}
		}
		if parsed.Streams[0].Channels > 0 {
			ch = parsed.Streams[0].Channels
		}
	}
	return dur, sr, ch
}

func runFFmpeg(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
