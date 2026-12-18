package video

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/imagery"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

// SlideSegment defines one image shown over a specific track/chapter duration.
type SlideSegment struct {
	ImagePath   string
	DurationSec float64
}

// RenderProgress reports live FFmpeg encoding percentage, speed, and ETA.
type RenderProgress struct {
	Encoder    string
	Percent    float64
	EncodedSec float64
	TotalSec   float64
	Frame      int64
	FPS        float64
	Speed      string
	ETASec     float64
	Finalizing bool
}

// RenderOptions controls static-artwork 1080p video rendering (zero motion/zoom).
type RenderOptions struct {
	ArtworkPath      string
	Slides           []SlideSegment
	AudioPath        string
	TotalDurationSec float64
	OutDir           string
	OutputPath       string
	ChannelBrandName string
	ShowSpectrum     bool
	OnProgress       func(RenderProgress)
}

// PartialVideoPath returns the temporary partial MP4 path used during encoding so incomplete renders never masquerade as final output.
func PartialVideoPath(outputPath string) string {
	ext := filepath.Ext(outputPath)
	if ext == "" {
		return outputPath + ".part.mp4"
	}
	base := strings.TrimSuffix(outputPath, ext)
	return base + ".part" + ext
}

// FormatRenderProgressMessage formats a concise human-readable status string with percentage, timestamps, speed, and ETA.
func FormatRenderProgressMessage(p RenderProgress) string {
	if p.Finalizing {
		return "Finalizing 1080p MP4 (faststart moov pass) — 99%"
	}
	encLabel := p.Encoder
	if encLabel == "" {
		encLabel = "h264"
	}
	var sb strings.Builder
	if p.TotalSec > 0 {
		fmt.Fprintf(&sb, "Encoding 1080p MP4 (%s): %.1f%% · %s / %s", encLabel, p.Percent, formatClock(p.EncodedSec), formatClock(p.TotalSec))
	} else {
		fmt.Fprintf(&sb, "Encoding 1080p MP4 (%s): %s", encLabel, formatClock(p.EncodedSec))
	}
	if p.Speed != "" && !strings.EqualFold(p.Speed, "N/A") {
		sb.WriteString(" · ")
		sb.WriteString(p.Speed)
	}
	if p.ETASec >= 0 {
		sb.WriteString(" · ETA ")
		sb.WriteString(formatClock(p.ETASec))
	}
	return sb.String()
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

func parseFFmpegClock(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") || strings.HasPrefix(s, "-") {
		return 0, false
	}
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err1 := strconv.ParseFloat(parts[0], 64)
	m, err2 := strconv.ParseFloat(parts[1], 64)
	sec, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil || h < 0 || m < 0 || sec < 0 {
		return 0, false
	}
	return h*3600 + m*60 + sec, true
}

// BuildSlideSegments maps ordered artwork images across chapter/track transitions so every music change swaps images cleanly.
func BuildSlideSegments(imagePaths []string, chapters []model.Chapter, totalDurationSec float64) []SlideSegment {
	var clean []string
	for _, p := range imagePaths {
		if strings.TrimSpace(p) != "" {
			clean = append(clean, strings.TrimSpace(p))
		}
	}
	if len(clean) == 0 {
		return nil
	}
	if len(chapters) <= 1 || totalDurationSec <= 0 {
		d := totalDurationSec
		if d <= 0 {
			d = 10
		}
		return []SlideSegment{{ImagePath: clean[0], DurationSec: d}}
	}

	out := make([]SlideSegment, 0, len(chapters))
	for i, ch := range chapters {
		end := totalDurationSec
		if i+1 < len(chapters) {
			end = chapters[i+1].StartSec
		}
		dur := end - ch.StartSec
		if dur < 1.0 {
			dur = 1.0
		}
		out = append(out, SlideSegment{
			ImagePath:   clean[i%len(clean)],
			DurationSec: dur,
		})
	}
	return out
}

// WriteConcatSlidesFile writes an FFmpeg concat demuxer script for multi-image track transitions.
func WriteConcatSlidesFile(slides []SlideSegment, outPath string) error {
	if len(slides) == 0 {
		return fmt.Errorf("no slide segments provided")
	}
	var sb strings.Builder
	for _, sl := range slides {
		esc := strings.ReplaceAll(filepath.ToSlash(sl.ImagePath), "'", "'\\''")
		fmt.Fprintf(&sb, "file '%s'\n", esc)
		fmt.Fprintf(&sb, "duration %.3f\n", sl.DurationSec)
	}
	// Repeat the final image per FFmpeg concat demuxer spec so the last frame holds until EOF.
	lastEsc := strings.ReplaceAll(filepath.ToSlash(slides[len(slides)-1].ImagePath), "'", "'\\''")
	fmt.Fprintf(&sb, "file '%s'\n", lastEsc)
	return os.WriteFile(outPath, []byte(sb.String()), 0o644)
}

// ProbeH264Encoder returns the fastest supported H.264 encoder, falling back safely to libx264.
func ProbeH264Encoder(ctx context.Context, ffmpegBin string) string {
	for _, enc := range []string{"h264_nvenc", "h264_qsv", "h264_amf"} {
		cmd := exec.CommandContext(
			ctx,
			ffmpegBin,
			"-y",
			"-f", "lavfi", "-i", "nullsrc=s=320x240:d=0.2",
			"-c:v", enc,
			"-f", "null", "-",
		)
		if cmd.Run() == nil {
			return enc
		}
	}
	return "libx264"
}

// BuildFilterGraph builds the FFmpeg filtergraph using a completely static 1920x1080 image (no zoom/motion),
// intro channel-name fade-in/out overlay (no "Now Playing" burn-in), and optional bottom spectrum bar.
func BuildFilterGraph(hasBrandOverlay bool, showSpectrum bool) string {
	return BuildFilterGraphForMode(hasBrandOverlay, showSpectrum, false)
}

// BuildFilterGraphForMode builds the FFmpeg filtergraph for single-image or multi-image track-change concat slides (still zero zoom/motion).
func BuildFilterGraphForMode(hasBrandOverlay bool, showSpectrum bool, isSlideshow bool) string {
	scaleExpr := "[0:v]scale=1920:1080:force_original_aspect_ratio=increase:flags=lanczos,crop=1920:1080,setsar=1[base]"
	if isSlideshow {
		scaleExpr = "[0:v]fps=24,scale=1920:1080:force_original_aspect_ratio=increase:flags=lanczos,crop=1920:1080,setsar=1[base]"
	}
	parts := []string{scaleExpr}
	curV := "[base]"

	if hasBrandOverlay {
		parts = append(parts, "[2:v]format=rgba,fade=t=in:st=0.5:d=1.5:alpha=1,fade=t=out:st=7.0:d=2.0:alpha=1[brand]")
		parts = append(parts, fmt.Sprintf("%s[brand]overlay=0:0:eof_action=pass[vbrand]", curV))
		curV = "[vbrand]"
	}

	if showSpectrum {
		parts = append(parts, "[1:a]showfreqs=s=1920x90:mode=bar:ascale=log:fscale=log:colors=white@0.40[spec]")
		parts = append(parts, fmt.Sprintf("%s[spec]overlay=0:H-95:shortest=1[vspec]", curV))
		curV = "[vspec]"
	}

	parts = append(parts, fmt.Sprintf("%sformat=yuv420p[vout]", curV))
	return strings.Join(parts, ";")
}

// RenderAtmosphericVideo encodes a static or per-track-changing 1080p MP4 (zero zoom/motion) with channel intro fade and mastered audio.
func RenderAtmosphericVideo(ctx context.Context, cfg *config.Config, bus *logbus.Bus, opts RenderOptions) (string, error) {
	if cfg.FFmpegBin == "" {
		return "", fmt.Errorf("ffmpeg not found")
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return "", err
	}

	totalSec := opts.TotalDurationSec
	if totalSec <= 0 && len(opts.Slides) > 0 {
		for _, sl := range opts.Slides {
			totalSec += sl.DurationSec
		}
	}
	if totalSec <= 0 && cfg.FFprobeBin != "" && opts.AudioPath != "" {
		totalSec = probeAudioDuration(ctx, cfg.FFprobeBin, opts.AudioPath)
	}

	enc := ProbeH264Encoder(ctx, cfg.FFmpegBin)

	concatFile := ""
	if len(opts.Slides) > 1 {
		slidesDir := filepath.Join(opts.OutDir, "slides")
		_ = os.MkdirAll(slidesDir, 0o755)
		normCache := map[string]string{}
		normSlides := make([]SlideSegment, 0, len(opts.Slides))
		uniqueIdx := 0
		for _, sl := range opts.Slides {
			normPath, ok := normCache[sl.ImagePath]
			if !ok {
				uniqueIdx++
				dst := filepath.Join(slidesDir, fmt.Sprintf("slide_%03d.jpg", uniqueIdx))
				if err := imagery.CoverCropJPEG(sl.ImagePath, 1920, 1080, dst); err != nil {
					return "", fmt.Errorf("normalize slide image %s: %w", sl.ImagePath, err)
				}
				normCache[sl.ImagePath] = dst
				normPath = dst
			}
			normSlides = append(normSlides, SlideSegment{ImagePath: normPath, DurationSec: sl.DurationSec})
		}
		concatFile = filepath.Join(opts.OutDir, "slides.txt")
		if err := WriteConcatSlidesFile(normSlides, concatFile); err != nil {
			return "", err
		}
		bus.Progress("video", "render", 1, fmt.Sprintf("Selected H.264 encoder: %s (1080p, %d artwork changes, no motion)", enc, len(normSlides)))
	} else {
		if len(opts.Slides) == 1 && opts.ArtworkPath == "" {
			opts.ArtworkPath = opts.Slides[0].ImagePath
		}
		bus.Progress("video", "render", 1, fmt.Sprintf("Selected H.264 encoder: %s (1080p static artwork, no motion)", enc))
	}

	brandPNG := ""
	if strings.TrimSpace(opts.ChannelBrandName) != "" {
		brandPNG = filepath.Join(opts.OutDir, "channel_brand.png")
		if err := imagery.RenderChannelBrandOverlay(opts.ChannelBrandName, cfg.FontBold, brandPNG); err != nil {
			return "", fmt.Errorf("render channel brand overlay: %w", err)
		}
	}

	partPath := PartialVideoPath(opts.OutputPath)
	_ = os.Remove(partPath)

	encodeMsg := "Encoding 1080p MP4..."
	if brandPNG != "" {
		encodeMsg = "Encoding 1080p MP4 with channel intro fade..."
	}
	bus.Progress("video", "render", 2, encodeMsg)
	fg := BuildFilterGraphForMode(brandPNG != "", opts.ShowSpectrum, concatFile != "")

	var lastBusEmit time.Time
	lastBusPct := -1.0
	report := func(rp RenderProgress) {
		if opts.OnProgress != nil {
			opts.OnProgress(rp)
			return
		}
		now := time.Now()
		if rp.Finalizing || lastBusPct < 0 || rp.Percent-lastBusPct >= 2.0 || now.Sub(lastBusEmit) >= 2*time.Second {
			lastBusEmit = now
			lastBusPct = rp.Percent
			bus.Progress("video", "encode_progress", rp.Percent, FormatRenderProgressMessage(rp))
		}
	}

	args := buildEncodeArgs(opts, concatFile, brandPNG, fg, enc, partPath)
	if err := runEncodeWithProgress(ctx, cfg.FFmpegBin, args, enc, totalSec, report); err != nil {
		_ = os.Remove(partPath)
		if enc != "libx264" && ctx.Err() == nil {
			bus.Warnf("video", "Hardware encoder %s failed (%v); retrying with libx264...", enc, err)
			report(RenderProgress{Encoder: "libx264", Percent: 1, TotalSec: totalSec, ETASec: -1})
			fbArgs := buildEncodeArgs(opts, concatFile, brandPNG, fg, "libx264", partPath)
			if fbErr := runEncodeWithProgress(ctx, cfg.FFmpegBin, fbArgs, "libx264", totalSec, report); fbErr != nil {
				_ = os.Remove(partPath)
				return "", fmt.Errorf("render fallback libx264: %w", fbErr)
			}
		} else {
			return "", fmt.Errorf("render final video: %w", err)
		}
	}

	_ = os.Remove(opts.OutputPath)
	if err := os.Rename(partPath, opts.OutputPath); err != nil {
		_ = os.Remove(partPath)
		return "", fmt.Errorf("finalize video file: %w", err)
	}

	bus.Progress("video", "render", 100, "Video render complete: "+filepath.Base(opts.OutputPath))
	return opts.OutputPath, nil
}

func buildEncodeArgs(opts RenderOptions, concatFile, brandPNG, fg, enc, targetPath string) []string {
	args := []string{"-y", "-progress", "pipe:1", "-nostats"}
	if concatFile != "" {
		args = append(args, "-f", "concat", "-safe", "0", "-i", concatFile)
	} else {
		args = append(args, "-loop", "1", "-framerate", "24", "-i", opts.ArtworkPath)
	}
	args = append(args, "-i", opts.AudioPath)
	if brandPNG != "" {
		args = append(args, "-loop", "1", "-framerate", "24", "-t", "9.5", "-i", brandPNG)
	}
	args = append(args,
		"-filter_complex", fg,
		"-map", "[vout]",
		"-map", "1:a",
		"-c:v", enc,
	)
	if enc == "libx264" {
		if concatFile != "" {
			args = append(args, "-preset", "veryfast", "-crf", "20")
		} else {
			args = append(args, "-preset", "veryfast", "-tune", "stillimage", "-crf", "20")
		}
	} else if enc == "h264_nvenc" {
		args = append(args, "-preset", "p4", "-cq", "21")
	}
	if opts.TotalDurationSec > 0 {
		args = append(args, "-t", fmt.Sprintf("%.2f", opts.TotalDurationSec))
	} else {
		args = append(args, "-shortest")
	}
	args = append(args,
		"-c:a", "aac", "-b:a", "320k", "-ar", "48000",
		"-movflags", "+faststart",
		targetPath,
	)
	return args
}

func runEncodeWithProgress(
	ctx context.Context,
	bin string,
	args []string,
	enc string,
	totalSec float64,
	onProgress func(RenderProgress),
) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrTail := newTailBuffer(32 * 1024)
	cmd.Stderr = stderrTail

	if err := cmd.Start(); err != nil {
		return err
	}

	startedAt := time.Now()
	var (
		curFrame      int64
		curFPS        float64
		curOutUS      int64 = -1
		curOutMSUS    int64 = -1
		curOutClock   string
		curSpeed      string
		emitted       bool
		lastEmit      time.Time
		lastEmitPct   = -1.0
	)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 8*1024), 64*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		switch key {
		case "frame":
			if v, pErr := strconv.ParseInt(val, 10, 64); pErr == nil && v >= 0 {
				curFrame = v
			}
		case "fps":
			if v, pErr := strconv.ParseFloat(val, 64); pErr == nil && v >= 0 {
				curFPS = v
			}
		case "out_time_us":
			if v, pErr := strconv.ParseInt(val, 10, 64); pErr == nil && v >= 0 {
				curOutUS = v
			}
		case "out_time_ms":
			if v, pErr := strconv.ParseInt(val, 10, 64); pErr == nil && v >= 0 {
				curOutMSUS = v
			}
		case "out_time":
			curOutClock = val
		case "speed":
			curSpeed = val
		case "progress":
			finalizing := strings.EqualFold(val, "end")
			encodedSec := 0.0
			if curOutUS >= 0 {
				encodedSec = float64(curOutUS) / 1_000_000.0
			} else if curOutMSUS >= 0 {
				// FFmpeg emits microseconds under out_time_ms as well as out_time_us.
				encodedSec = float64(curOutMSUS) / 1_000_000.0
			} else if clk, ok := parseFFmpegClock(curOutClock); ok {
				encodedSec = clk
			}

			pct := 0.0
			eta := -1.0
			if finalizing {
				pct = 99.0
				eta = 0
				if totalSec > 0 && encodedSec <= 0 {
					encodedSec = totalSec
				}
			} else if totalSec > 0 {
				pct = (encodedSec / totalSec) * 100.0
				if pct < 0 {
					pct = 0
				}
				if pct > 99.0 {
					pct = 99.0
				}
				remaining := totalSec - encodedSec
				if remaining < 0 {
					remaining = 0
				}
				if spd := parseSpeedMultiplier(curSpeed); spd > 0 {
					eta = remaining / spd
				} else if elapsed := time.Since(startedAt).Seconds(); encodedSec > 2 && elapsed > 1 {
					eta = remaining / (encodedSec / elapsed)
				}
			}

			now := time.Now()
			if onProgress != nil && (finalizing || !emitted || pct-lastEmitPct >= 1.0 || now.Sub(lastEmit) >= time.Second) {
				emitted = true
				lastEmit = now
				lastEmitPct = pct
				onProgress(RenderProgress{
					Encoder:    enc,
					Percent:    pct,
					EncodedSec: encodedSec,
					TotalSec:   totalSec,
					Frame:      curFrame,
					FPS:        curFPS,
					Speed:      curSpeed,
					ETASec:     eta,
					Finalizing: finalizing,
				})
			}

			curOutUS = -1
			curOutMSUS = -1
			curOutClock = ""
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if waitErr != nil {
		return fmt.Errorf("%w: %s", waitErr, strings.TrimSpace(stderrTail.String()))
	}
	if scanErr != nil && scanErr != io.EOF {
		return scanErr
	}
	return nil
}

func parseSpeedMultiplier(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(s), "x"))
	if s == "" || s == "n/a" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

func probeAudioDuration(ctx context.Context, ffprobeBin, audioPath string) float64 {
	cmd := exec.CommandContext(
		ctx,
		ffprobeBin,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		audioPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

type tailBuffer struct {
	max int
	buf bytes.Buffer
}

func newTailBuffer(maxBytes int) *tailBuffer {
	return &tailBuffer{max: maxBytes}
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if t.max <= 0 {
		return n, nil
	}
	if len(p) >= t.max {
		t.buf.Reset()
		t.buf.Write(p[len(p)-t.max:])
		return n, nil
	}
	if t.buf.Len()+len(p) > t.max {
		overflow := t.buf.Len() + len(p) - t.max
		existing := t.buf.Bytes()
		if overflow < len(existing) {
			kept := append([]byte(nil), existing[overflow:]...)
			t.buf.Reset()
			t.buf.Write(kept)
		} else {
			t.buf.Reset()
		}
	}
	t.buf.Write(p)
	return n, nil
}

func (t *tailBuffer) String() string {
	return t.buf.String()
}
