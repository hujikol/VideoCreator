package reference

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
)

// SampleWindow defines a single time slice to extract from a local file or YouTube video.
type SampleWindow struct {
	Label       string  `json:"label"`
	StartSec    float64 `json:"start_sec"`
	DurationSec float64 `json:"duration_sec"`
}

// MediaChapter describes a detected track/chapter boundary inside a long-format video or mix.
type MediaChapter struct {
	Title    string  `json:"title"`
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
}

// ExtractedSample describes an extracted local 48kHz stereo WAV slice ready for /api/understand.
type ExtractedSample struct {
	Window    SampleWindow `json:"window"`
	AudioPath string       `json:"audio_path"`
}

// ExtractionResult contains metadata and extracted sample WAV paths from a reference input.
type ExtractionResult struct {
	SourceTitle      string            `json:"source_title"`
	TotalDuration    float64           `json:"total_duration"`
	SegmentationNote string            `json:"segmentation_note,omitempty"`
	Samples          []ExtractedSample `json:"samples"`
}

// Extractor extracts clean, trimmed 48kHz WAV reference slices from local video/audio or 1-3hr YouTube URLs.
type Extractor struct {
	cfg *config.Config
	bus *logbus.Bus
}

// NewExtractor creates a reference media extractor.
func NewExtractor(cfg *config.Config, bus *logbus.Bus) *Extractor {
	return &Extractor{cfg: cfg, bus: bus}
}

var (
	descTimestampRe = regexp.MustCompile(`(?m)^\s*(?:\[|\()?(\d{1,2}:)?(\d{1,2}):(\d{2})(?:\]|\))?\s*(?:[-–—|•:]\s*)?(.*)$`)
	silenceEndRe    = regexp.MustCompile(`silence_end:\s*([0-9.]+)`)
	silenceStartRe  = regexp.MustCompile(`silence_start:\s*([0-9.]+)`)
)

// ParseDescriptionTimestamps extracts track boundaries from YouTube descriptions (e.g. "00:00 Intro", "1:04:12 Velvet").
func ParseDescriptionTimestamps(desc string, totalSec float64) []MediaChapter {
	matches := descTimestampRe.FindAllStringSubmatch(desc, -1)
	if len(matches) < 2 {
		return nil
	}
	type rawMark struct {
		sec   float64
		title string
	}
	seen := map[int]bool{}
	var marks []rawMark
	for _, m := range matches {
		h := 0
		if m[1] != "" {
			h, _ = strconv.Atoi(strings.TrimSuffix(m[1], ":"))
		}
		min, _ := strconv.Atoi(m[2])
		sec, _ := strconv.Atoi(m[3])
		if min >= 60 || sec >= 60 {
			continue
		}
		total := h*3600 + min*60 + sec
		if totalSec > 0 && float64(total) >= totalSec-5 {
			continue
		}
		if seen[total] {
			continue
		}
		seen[total] = true
		title := strings.TrimSpace(m[4])
		if len(title) > 64 {
			title = strings.TrimSpace(title[:64])
		}
		marks = append(marks, rawMark{sec: float64(total), title: title})
	}
	if len(marks) < 2 {
		return nil
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].sec < marks[j].sec })

	chapters := make([]MediaChapter, 0, len(marks))
	for i, mk := range marks {
		end := totalSec
		if i+1 < len(marks) {
			end = marks[i+1].sec
		} else if end <= mk.sec {
			end = mk.sec + 180
		}
		if end-mk.sec < 15 {
			continue
		}
		title := mk.title
		if title == "" {
			title = fmt.Sprintf("Track %d", i+1)
		}
		chapters = append(chapters, MediaChapter{Title: title, StartSec: mk.sec, EndSec: end})
	}
	return chapters
}

// AutoComputeSampleWindows automatically determines single-track vs long-format separation.
// Uses chapters/timestamps when available; otherwise scales 3–5 slices by duration, skipping intros/outros.
func AutoComputeSampleWindows(totalSec float64, chapters []MediaChapter, sampleSec float64) ([]SampleWindow, string) {
	if sampleSec <= 0 {
		sampleSec = 50
	}
	if sampleSec < 20 {
		sampleSec = 20
	}
	if sampleSec > 90 {
		sampleSec = 90
	}
	if totalSec <= 0 {
		return []SampleWindow{{Label: "Core Clip", StartSec: 0, DurationSec: sampleSec}}, "Auto: unknown duration -> single clip."
	}

	// Single track (<= 5 min): sample the core body, skipping gentle intro/outro fades.
	if totalSec <= 300 {
		if totalSec <= sampleSec+10 {
			return []SampleWindow{{Label: "Full Track", StartSec: 0, DurationSec: totalSec}},
				fmt.Sprintf("Auto: short track (%.0fs) -> full body.", totalSec)
		}
		st := math.Floor(totalSec * 0.15)
		if st+sampleSec > totalSec {
			st = math.Max(0, (totalSec-sampleSec)/2)
		}
		dur := math.Min(sampleSec, totalSec-st)
		return []SampleWindow{{
			Label:       fmt.Sprintf("Core Body (@ %s)", formatClock(st)),
			StartSec:    st,
			DurationSec: dur,
		}}, fmt.Sprintf("Auto: single track (%.0fs) -> 1 core %.0fs slice skipping intro.", totalSec, dur)
	}

	// Long-format video: scale slice count by duration (3..5).
	targetCount := 3
	if totalSec > 3600 {
		targetCount = 5
	} else if totalSec > 1200 {
		targetCount = 4
	}

	// Prefer detected chapters or description timestamps when >= 2 valid tracks exist.
	var validCh []MediaChapter
	for _, ch := range chapters {
		if ch.EndSec-ch.StartSec >= 25 {
			validCh = append(validCh, ch)
		}
	}
	if len(validCh) >= 2 {
		pickCount := targetCount
		if len(validCh) < pickCount {
			pickCount = len(validCh)
		}
		// Pick evenly spaced chapters across the mix (avoiding first/last if plenty exist).
		startIdx, endIdx := 0, len(validCh)-1
		if len(validCh) >= pickCount+2 {
			startIdx = 1
			endIdx = len(validCh) - 2
		}
		windows := make([]SampleWindow, 0, pickCount)
		usedIdx := map[int]bool{}
		for i := 0; i < pickCount; i++ {
			idx := startIdx
			if pickCount > 1 {
				idx = startIdx + int(math.Round(float64(i)*float64(endIdx-startIdx)/float64(pickCount-1)))
			}
			if usedIdx[idx] {
				continue
			}
			usedIdx[idx] = true
			ch := validCh[idx]
			chDur := ch.EndSec - ch.StartSec
			// Start 25% into the chapter (at least 10s past crossfade) so we sample the groove, not transitions.
			offset := math.Max(10, math.Min(35, chDur*0.25))
			st := ch.StartSec + offset
			dur := math.Min(sampleSec, ch.EndSec-st-3)
			if dur < 20 {
				st = ch.StartSec
				dur = math.Min(sampleSec, chDur)
			}
			lbl := ch.Title
			if len(lbl) > 36 {
				lbl = strings.TrimSpace(lbl[:36])
			}
			windows = append(windows, SampleWindow{
				Label:       fmt.Sprintf("Ch %d: %s (@ %s)", idx+1, lbl, formatClock(st)),
				StartSec:    math.Floor(st),
				DurationSec: math.Floor(dur),
			})
		}
		if len(windows) > 0 {
			return windows, fmt.Sprintf("Auto: detected %d track chapters -> sampled %d distinct tracks (%.0fs each).", len(validCh), len(windows), sampleSec)
		}
	}

	// Fallback for long mixes without chapters: evenly spaced across 12%..86% skipping intros/outros.
	fractions := evenlySpacedFractions(targetCount)
	windows := make([]SampleWindow, 0, len(fractions))
	for i, frac := range fractions {
		st := math.Floor(totalSec * frac)
		if st+sampleSec > totalSec-10 {
			st = math.Max(0, totalSec-sampleSec-10)
		}
		dur := math.Min(sampleSec, totalSec-st)
		windows = append(windows, SampleWindow{
			Label:       fmt.Sprintf("Auto Slice %d (%d%% @ %s)", i+1, int(frac*100), formatClock(st)),
			StartSec:    st,
			DurationSec: dur,
		})
	}
	return windows, fmt.Sprintf("Auto: %.0fm long-format mix -> %d evenly spaced %.0fs slices (skipping intro/outro).", totalSec/60.0, len(windows), sampleSec)
}

func evenlySpacedFractions(n int) []float64 {
	switch n {
	case 1:
		return []float64{0.30}
	case 2:
		return []float64{0.25, 0.65}
	case 3:
		return []float64{0.15, 0.48, 0.78}
	case 4:
		return []float64{0.12, 0.36, 0.60, 0.84}
	default:
		return []float64{0.10, 0.29, 0.48, 0.67, 0.85}
	}
}

// ComputeSampleWindows selects 1-5 representative time slices when manual segmentation settings are used.
func ComputeSampleWindows(totalSec float64, multiSample bool, startSec float64, sampleSec float64, sampleCount int) []SampleWindow {
	if sampleSec <= 0 {
		sampleSec = 60
	}
	if sampleSec > 180 {
		sampleSec = 180
	}
	if totalSec <= 0 {
		return []SampleWindow{{Label: "Clip 1", StartSec: math.Max(0, startSec), DurationSec: sampleSec}}
	}

	// Explicit manual start timestamp always extracts one targeted window.
	if startSec > 0 {
		st := math.Min(startSec, math.Max(0, totalSec-5))
		dur := math.Min(sampleSec, totalSec-st)
		if dur < 5 {
			dur = math.Min(sampleSec, totalSec)
		}
		return []SampleWindow{{
			Label:       fmt.Sprintf("Custom @ %s", formatClock(st)),
			StartSec:    st,
			DurationSec: dur,
		}}
	}

	// Short tracks (<=4 minutes): extract a single representative slice from start (up to 180s).
	if totalSec <= 240 || !multiSample {
		dur := math.Min(totalSec, math.Max(sampleSec, math.Min(totalSec, 180)))
		return []SampleWindow{{
			Label:       "Main Track",
			StartSec:    0,
			DurationSec: dur,
		}}
	}

	if sampleCount <= 0 {
		sampleCount = 3
	}
	if sampleCount > 5 {
		sampleCount = 5
	}

	fractions := []float64{0.15, 0.45, 0.75}
	switch sampleCount {
	case 1:
		fractions = []float64{0.25}
	case 2:
		fractions = []float64{0.25, 0.65}
	case 4:
		fractions = []float64{0.12, 0.36, 0.60, 0.84}
	case 5:
		fractions = []float64{0.10, 0.29, 0.48, 0.67, 0.85}
	}

	windows := make([]SampleWindow, 0, len(fractions))
	for i, frac := range fractions {
		st := math.Floor(totalSec * frac)
		if st+sampleSec > totalSec {
			st = math.Max(0, totalSec-sampleSec)
		}
		dur := math.Min(sampleSec, totalSec-st)
		windows = append(windows, SampleWindow{
			Label:       fmt.Sprintf("Sample %d (%d%% @ %s)", i+1, int(frac*100), formatClock(st)),
			StartSec:    st,
			DurationSec: dur,
		})
	}
	return windows
}

// ExtractLocal extracts clean 48kHz stereo PCM WAV slices from a local audio or video file.
func (e *Extractor) ExtractLocal(ctx context.Context, inputPath, outDir string, multiSample bool, startSec, sampleSec float64, sampleCount int) (*ExtractionResult, error) {
	return e.ExtractLocalWithMode(ctx, inputPath, outDir, false, multiSample, startSec, sampleSec, sampleCount)
}

// ExtractLocalWithMode extracts clean 48kHz WAV slices using either automatic long-format separation or manual parameters.
func (e *Extractor) ExtractLocalWithMode(ctx context.Context, inputPath, outDir string, autoSegment, multiSample bool, startSec, sampleSec float64, sampleCount int) (*ExtractionResult, error) {
	if e.cfg.FFmpegBin == "" || e.cfg.FFprobeBin == "" {
		return nil, fmt.Errorf("ffmpeg and ffprobe are required")
	}
	if _, err := os.Stat(inputPath); err != nil {
		return nil, fmt.Errorf("reference file not found: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}

	totalDur, err := e.probeDuration(ctx, inputPath)
	if err != nil {
		return nil, fmt.Errorf("probe reference media: %w", err)
	}

	var windows []SampleWindow
	var segNote string
	if autoSegment && startSec <= 0 {
		windows, segNote = AutoComputeSampleWindows(totalDur, nil, sampleSec)
		// Shift any local slice that starts inside dead silence so ACE-Step hears real music.
		for i := range windows {
			windows[i].StartSec = e.nudgePastSilence(ctx, inputPath, windows[i].StartSec, windows[i].DurationSec, totalDur)
		}
	} else {
		windows = ComputeSampleWindows(totalDur, multiSample, startSec, sampleSec, sampleCount)
	}
	e.bus.Infof("reference", "Local media %.1fs -> extracting %d sample slice(s) via ffmpeg (%s)", totalDur, len(windows), segNote)

	samples := make([]ExtractedSample, 0, len(windows))
	for i, w := range windows {
		outWav := filepath.Join(outDir, fmt.Sprintf("ref_sample_%02d.wav", i+1))
		args := []string{
			"-y",
			"-ss", fmt.Sprintf("%.2f", w.StartSec),
			"-t", fmt.Sprintf("%.2f", w.DurationSec),
			"-i", inputPath,
			"-vn",
			"-map", "0:a:0",
			"-acodec", "pcm_s16le",
			"-ar", "48000",
			"-ac", "2",
			outWav,
		}
		if err := runTool(ctx, e.cfg.FFmpegBin, args...); err != nil {
			return nil, fmt.Errorf("ffmpeg extract slice %d: %w", i+1, err)
		}
		samples = append(samples, ExtractedSample{Window: w, AudioPath: outWav})
	}

	title := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	return &ExtractionResult{
		SourceTitle:      title,
		TotalDuration:    totalDur,
		SegmentationNote: segNote,
		Samples:          samples,
	}, nil
}

// nudgePastSilence inspects the opening 18s of a candidate local slice via FFmpeg silencedetect
// and nudges StartSec past silence so we never feed dead air to ACE-Step.
func (e *Extractor) nudgePastSilence(ctx context.Context, inputPath string, startSec, durSec, totalDur float64) float64 {
	if e.cfg.FFmpegBin == "" || totalDur < 30 {
		return startSec
	}
	probeLen := math.Min(25, durSec)
	cmd := exec.CommandContext(ctx, e.cfg.FFmpegBin,
		"-ss", fmt.Sprintf("%.2f", startSec),
		"-t", fmt.Sprintf("%.2f", probeLen),
		"-i", inputPath,
		"-af", "silencedetect=n=-38dB:d=2",
		"-f", "null", "-",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()
	txt := stderr.String()
	stMatch := silenceStartRe.FindStringSubmatch(txt)
	endMatch := silenceEndRe.FindStringSubmatch(txt)
	if len(stMatch) >= 2 && len(endMatch) >= 2 {
		sStart, _ := strconv.ParseFloat(stMatch[1], 64)
		sEnd, _ := strconv.ParseFloat(endMatch[1], 64)
		if sStart <= 2.0 && sEnd > 1.0 && startSec+sEnd+15 < totalDur {
			return math.Floor(startSec + sEnd + 1)
		}
	}
	return startSec
}

// ExtractYouTube fetches metadata with yt-dlp and downloads only small audio-only slices (supports 1-3hr mixes).
func (e *Extractor) ExtractYouTube(ctx context.Context, ytURL, outDir string, multiSample bool, startSec, sampleSec float64, sampleCount int) (*ExtractionResult, error) {
	return e.ExtractYouTubeWithMode(ctx, ytURL, outDir, false, multiSample, startSec, sampleSec, sampleCount)
}

// ExtractYouTubeWithMode fetches yt-dlp metadata (including chapters & description timestamps) and extracts slices.
func (e *Extractor) ExtractYouTubeWithMode(ctx context.Context, ytURL, outDir string, autoSegment, multiSample bool, startSec, sampleSec float64, sampleCount int) (*ExtractionResult, error) {
	return e.ExtractYouTubeWithProgress(ctx, ytURL, outDir, autoSegment, multiSample, startSec, sampleSec, sampleCount, nil)
}

// ExtractYouTubeWithProgress fetches yt-dlp metadata and extracts tiny audio slices with per-slice timeouts,
// automatic native full-audio fallback if section HTTP range-seeking stalls, and live progress updates.
func (e *Extractor) ExtractYouTubeWithProgress(
	ctx context.Context,
	ytURL, outDir string,
	autoSegment, multiSample bool,
	startSec, sampleSec float64,
	sampleCount int,
	onProgress func(pct float64, msg string),
) (*ExtractionResult, error) {
	if e.cfg.YtDlpBin == "" {
		return nil, fmt.Errorf("yt-dlp not found; install yt-dlp or use a local video/audio file")
	}
	if e.cfg.FFmpegBin == "" {
		return nil, fmt.Errorf("ffmpeg is required")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	cleanupGlob(outDir, "yt_raw_*", "yt_full_*")

	report := func(pct float64, msg string) {
		if onProgress != nil {
			onProgress(pct, msg)
		}
	}

	report(12, "Probing YouTube metadata & chapters...")
	e.bus.Infof("reference", "Probing YouTube metadata & chapters via yt-dlp (no full download)...")
	metaCtx, metaCancel := context.WithTimeout(ctx, 45*time.Second)
	metaRaw, err := runToolOutput(metaCtx, e.cfg.YtDlpBin, "--dump-single-json", "--no-playlist", "--no-warnings", "--socket-timeout", "15", ytURL)
	metaCancel()
	if err != nil {
		return nil, fmt.Errorf("yt-dlp metadata probe failed: %w", err)
	}
	var meta struct {
		Title       string  `json:"title"`
		Duration    float64 `json:"duration"`
		Description string  `json:"description"`
		Chapters    []struct {
			Title     string  `json:"title"`
			StartTime float64 `json:"start_time"`
			EndTime   float64 `json:"end_time"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return nil, fmt.Errorf("parse yt-dlp metadata: %w", err)
	}

	var chapters []MediaChapter
	for _, ch := range meta.Chapters {
		chapters = append(chapters, MediaChapter{
			Title:    strings.TrimSpace(ch.Title),
			StartSec: ch.StartTime,
			EndSec:   ch.EndTime,
		})
	}
	if len(chapters) < 2 && meta.Description != "" {
		chapters = ParseDescriptionTimestamps(meta.Description, meta.Duration)
	}

	var windows []SampleWindow
	var segNote string
	if autoSegment && startSec <= 0 {
		windows, segNote = AutoComputeSampleWindows(meta.Duration, chapters, sampleSec)
	} else {
		windows = ComputeSampleWindows(meta.Duration, multiSample, startSec, sampleSec, sampleCount)
	}
	e.bus.Infof("reference", "YouTube '%s' (%.0fs) -> downloading %d tiny audio section(s) %s", meta.Title, meta.Duration, len(windows), segNote)

	samples := make([]ExtractedSample, 0, len(windows))
	totalWin := len(windows)
	if totalWin == 0 {
		totalWin = 1
	}
	for i, w := range windows {
		section := fmt.Sprintf("*%s-%s", formatYtSection(w.StartSec), formatYtSection(w.StartSec+w.DurationSec))
		pct := 20.0 + (float64(i)/float64(totalWin))*32.0
		msg := fmt.Sprintf("Downloading slice %d/%d (%s)...", i+1, len(windows), w.Label)
		report(pct, msg)
		e.bus.Infof("reference", "Downloading slice %d/%d (%s)...", i+1, len(windows), section)

		rawBase := filepath.Join(outDir, fmt.Sprintf("yt_raw_%02d.%%(ext)s", i+1))
		dlArgs := []string{
			"--no-playlist",
			"--no-warnings",
			"--socket-timeout", "15",
			"--retries", "2",
			"-f", "bestaudio/best",
			"--extract-audio",
			"--audio-format", "wav",
			"--download-sections", section,
			"--downloader-args", "ffmpeg_i:-rw_timeout 15000000",
			"--ffmpeg-location", filepath.Dir(e.cfg.FFmpegBin),
			"-o", rawBase,
			ytURL,
		}
		dlCtx, dlCancel := context.WithTimeout(ctx, 45*time.Second)
		err := runTool(dlCtx, e.cfg.YtDlpBin, dlArgs...)
		dlCancel()
		if err != nil {
			if ctx.Err() != nil {
				cleanupGlob(outDir, "yt_raw_*")
				return nil, fmt.Errorf("yt-dlp slice %d (%s): %w", i+1, section, err)
			}
			cleanupGlob(outDir, "yt_raw_*")
			e.bus.Warnf("reference", "Section seek stalled/failed on slice %d/%d (%v); switching to fast native audio download + local slicing...", i+1, len(windows), err)
			report(28, "Section seek stalled — downloading audio stream via yt-dlp native downloader...")
			fbSamples, fbErr := e.downloadFullAudioAndSliceLocally(ctx, ytURL, outDir, windows, report)
			if fbErr != nil {
				return nil, fbErr
			}
			samples = fbSamples
			break
		}

		rawWav := filepath.Join(outDir, fmt.Sprintf("yt_raw_%02d.wav", i+1))
		if _, err := os.Stat(rawWav); err != nil {
			matches, _ := filepath.Glob(filepath.Join(outDir, fmt.Sprintf("yt_raw_%02d.*", i+1)))
			if len(matches) == 0 {
				return nil, fmt.Errorf("yt-dlp slice %d produced no audio file", i+1)
			}
			rawWav = matches[0]
		}

		report(pct+2.0, fmt.Sprintf("Normalizing slice %d/%d to 48kHz WAV...", i+1, len(windows)))
		normWav := filepath.Join(outDir, fmt.Sprintf("ref_sample_%02d.wav", i+1))
		ffArgs := []string{
			"-y",
			"-i", rawWav,
			"-vn",
			"-t", fmt.Sprintf("%.2f", w.DurationSec),
			"-acodec", "pcm_s16le",
			"-ar", "48000",
			"-ac", "2",
			normWav,
		}
		ffCtx, ffCancel := context.WithTimeout(ctx, 30*time.Second)
		err = runTool(ffCtx, e.cfg.FFmpegBin, ffArgs...)
		ffCancel()
		if err != nil {
			return nil, fmt.Errorf("ffmpeg normalize yt slice %d: %w", i+1, err)
		}
		if rawWav != normWav {
			_ = os.Remove(rawWav)
		}
		samples = append(samples, ExtractedSample{Window: w, AudioPath: normWav})
	}

	return &ExtractionResult{
		SourceTitle:      meta.Title,
		TotalDuration:    meta.Duration,
		SegmentationNote: segNote,
		Samples:          samples,
	}, nil
}

func (e *Extractor) downloadFullAudioAndSliceLocally(
	ctx context.Context,
	ytURL, outDir string,
	windows []SampleWindow,
	report func(pct float64, msg string),
) ([]ExtractedSample, error) {
	defer cleanupGlob(outDir, "yt_full_*")

	fullTmpl := filepath.Join(outDir, "yt_full.%(ext)s")
	dlCtx, dlCancel := context.WithTimeout(ctx, 4*time.Minute)
	err := runTool(
		dlCtx,
		e.cfg.YtDlpBin,
		"--no-playlist",
		"--no-warnings",
		"--socket-timeout", "15",
		"--retries", "3",
		"--concurrent-fragments", "4",
		"-f", "bestaudio[ext=m4a]/bestaudio/best",
		"-o", fullTmpl,
		ytURL,
	)
	dlCancel()
	if err != nil {
		return nil, fmt.Errorf("yt-dlp native audio fallback failed: %w", err)
	}

	matches, _ := filepath.Glob(filepath.Join(outDir, "yt_full.*"))
	var fullPath string
	for _, m := range matches {
		if !strings.HasSuffix(m, ".part") && !strings.HasSuffix(m, ".ytdl") {
			fullPath = m
			break
		}
	}
	if fullPath == "" {
		return nil, fmt.Errorf("yt-dlp native audio fallback produced no audio file")
	}

	samples := make([]ExtractedSample, 0, len(windows))
	totalWin := len(windows)
	if totalWin == 0 {
		totalWin = 1
	}
	for i, w := range windows {
		report(40.0+(float64(i)/float64(totalWin))*12.0, fmt.Sprintf("Slicing local audio %d/%d (%s)...", i+1, len(windows), w.Label))
		normWav := filepath.Join(outDir, fmt.Sprintf("ref_sample_%02d.wav", i+1))
		ffCtx, ffCancel := context.WithTimeout(ctx, 30*time.Second)
		ffErr := runTool(
			ffCtx,
			e.cfg.FFmpegBin,
			"-y",
			"-ss", fmt.Sprintf("%.2f", w.StartSec),
			"-i", fullPath,
			"-vn",
			"-t", fmt.Sprintf("%.2f", w.DurationSec),
			"-acodec", "pcm_s16le",
			"-ar", "48000",
			"-ac", "2",
			normWav,
		)
		ffCancel()
		if ffErr != nil {
			return nil, fmt.Errorf("ffmpeg slice local fallback %d: %w", i+1, ffErr)
		}
		samples = append(samples, ExtractedSample{Window: w, AudioPath: normWav})
	}
	return samples, nil
}

// CachedYouTubeAudio holds a locally cached YouTube audio download + metadata so retries and re-transcriptions never re-download.
type CachedYouTubeAudio struct {
	AudioPath   string  `json:"audio_path"`
	SourceTitle string  `json:"source_title"`
	DurationSec float64 `json:"duration_sec"`
	CacheHit    bool    `json:"cache_hit"`
}

// ExtractYouTubeFullAudioCached downloads a YouTube URL's bestaudio stream once into cacheRoot/yt_<sha16>/
// and reuses it on subsequent runs, retries, or slice adjustments.
func (e *Extractor) ExtractYouTubeFullAudioCached(
	ctx context.Context,
	ytURL, cacheRoot string,
	onProgress func(pct float64, msg string),
) (*CachedYouTubeAudio, error) {
	if e.cfg.YtDlpBin == "" {
		return nil, fmt.Errorf("yt-dlp not found; install yt-dlp or use a local audio/video file")
	}
	ytURL = strings.TrimSpace(ytURL)
	if ytURL == "" {
		return nil, fmt.Errorf("youtube_url is required")
	}
	report := func(pct float64, msg string) {
		if onProgress != nil {
			onProgress(pct, msg)
		}
	}

	sum := sha256.Sum256([]byte(ytURL))
	key := "yt_" + hex.EncodeToString(sum[:8])
	dir := filepath.Join(cacheRoot, key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	metaPath := filepath.Join(dir, "meta.json")

	// Check cache first
	if rawMeta, err := os.ReadFile(metaPath); err == nil {
		var cached CachedYouTubeAudio
		if json.Unmarshal(rawMeta, &cached) == nil && cached.AudioPath != "" {
			if st, stErr := os.Stat(cached.AudioPath); stErr == nil && st.Size() > 4096 {
				cached.CacheHit = true
				report(18, fmt.Sprintf("Reusing cached YouTube audio for %q...", cached.SourceTitle))
				e.bus.Infof("reference", "Cache hit for YouTube audio %q (%s)", cached.SourceTitle, cached.AudioPath)
				return &cached, nil
			}
		}
	}

	report(8, "Probing YouTube metadata via yt-dlp...")
	metaCtx, metaCancel := context.WithTimeout(ctx, 45*time.Second)
	metaRaw, err := runToolOutput(metaCtx, e.cfg.YtDlpBin, "--dump-single-json", "--no-playlist", "--no-warnings", "--socket-timeout", "15", ytURL)
	metaCancel()
	if err != nil {
		return nil, fmt.Errorf("yt-dlp metadata probe failed: %w", err)
	}
	var meta struct {
		Title    string  `json:"title"`
		Duration float64 `json:"duration"`
	}
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return nil, fmt.Errorf("parse yt-dlp metadata: %w", err)
	}

	cleanupGlob(dir, "audio.*")
	outTmpl := filepath.Join(dir, "audio.%(ext)s")
	report(14, fmt.Sprintf("Downloading audio stream for %q via yt-dlp...", meta.Title))
	e.bus.Infof("reference", "Downloading YouTube audio %q (%.0fs) into cache...", meta.Title, meta.Duration)

	dlCtx, dlCancel := context.WithTimeout(ctx, 4*time.Minute)
	dlErr := runTool(
		dlCtx,
		e.cfg.YtDlpBin,
		"--no-playlist",
		"--no-warnings",
		"--socket-timeout", "15",
		"--retries", "3",
		"--concurrent-fragments", "4",
		"-f", "bestaudio[ext=m4a]/bestaudio/best",
		"-o", outTmpl,
		ytURL,
	)
	dlCancel()
	if dlErr != nil {
		return nil, fmt.Errorf("yt-dlp audio download failed: %w", dlErr)
	}

	matches, _ := filepath.Glob(filepath.Join(dir, "audio.*"))
	var audioPath string
	for _, m := range matches {
		if !strings.HasSuffix(m, ".part") && !strings.HasSuffix(m, ".ytdl") {
			audioPath = m
			break
		}
	}
	if audioPath == "" {
		return nil, fmt.Errorf("yt-dlp produced no audio file")
	}

	res := &CachedYouTubeAudio{
		AudioPath:   audioPath,
		SourceTitle: strings.TrimSpace(meta.Title),
		DurationSec: meta.Duration,
		CacheHit:    false,
	}
	if b, mErr := json.MarshalIndent(res, "", "  "); mErr == nil {
		_ = os.WriteFile(metaPath, b, 0o644)
	}
	report(20, fmt.Sprintf("Downloaded & cached %q (%.0fs).", res.SourceTitle, res.DurationSec))
	return res, nil
}

func cleanupGlob(dir string, patterns ...string) {
	for _, pat := range patterns {
		matches, _ := filepath.Glob(filepath.Join(dir, pat))
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
}

func (e *Extractor) probeDuration(ctx context.Context, path string) (float64, error) {
	out, err := runToolOutput(
		ctx,
		e.cfg.FFprobeBin,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, fmt.Errorf("parse duration %q: %w", strings.TrimSpace(string(out)), err)
	}
	return v, nil
}

func runTool(ctx context.Context, bin string, args ...string) error {
	_, err := runToolOutput(ctx, bin, args...)
	return err
}

func runToolOutput(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 3 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if runtime.GOOS == "windows" {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		}
		return cmd.Process.Kill()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s %v: %w (stderr: %s)", filepath.Base(bin), args, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func formatClock(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(math.Round(sec))
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func formatYtSection(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	total := int(math.Round(sec))
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}
