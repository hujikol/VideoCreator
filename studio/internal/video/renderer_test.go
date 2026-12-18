package video

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

func TestBuildFilterGraph(t *testing.T) {
	fg := BuildFilterGraph(true, true)
	if !strings.Contains(fg, "fade=t=in:st=0.5:d=1.5:alpha=1") || !strings.Contains(fg, "fade=t=out:st=7.0:d=2.0:alpha=1") {
		t.Fatalf("missing channel fade-in/out in filtergraph: %s", fg)
	}
	if !strings.Contains(fg, "eof_action=pass") || !strings.Contains(fg, "showfreqs=") {
		t.Fatalf("missing pass overlay or showfreqs in filtergraph: %s", fg)
	}
	if strings.Contains(fg, "drawtext") || strings.Contains(fg, "subtitles=") {
		t.Fatalf("unexpected Now Playing burn-in in filtergraph: %s", fg)
	}
	if strings.Contains(fg, "zoompan") {
		t.Fatalf("unexpected zoompan motion in static filtergraph: %s", fg)
	}
}

func TestParseFFmpegClockAndFormatProgress(t *testing.T) {
	if got := PartialVideoPath(`E:\VideoCreator\outputs\midnight-bebop\midnight-bebop_final.mp4`); got != `E:\VideoCreator\outputs\midnight-bebop\midnight-bebop_final.part.mp4` {
		t.Fatalf("unexpected PartialVideoPath: %q", got)
	}

	sec, ok := parseFFmpegClock("01:02:03.500000")
	if !ok || sec < 3723.4 || sec > 3723.6 {
		t.Fatalf("unexpected parseFFmpegClock result: sec=%v ok=%v", sec, ok)
	}
	if _, ok := parseFFmpegClock("N/A"); ok {
		t.Fatalf("expected N/A to fail parseFFmpegClock")
	}

	msg := FormatRenderProgressMessage(RenderProgress{
		Encoder:    "h264_nvenc",
		Percent:    42.5,
		EncodedSec: 1530,
		TotalSec:   3600,
		Speed:      "3.0x",
		ETASec:     690,
	})
	if !strings.Contains(msg, "42.5%") || !strings.Contains(msg, "25:30 / 1:00:00") || !strings.Contains(msg, "3.0x") || !strings.Contains(msg, "ETA 11:30") {
		t.Fatalf("unexpected formatted progress message: %q", msg)
	}

	fin := FormatRenderProgressMessage(RenderProgress{Finalizing: true})
	if !strings.Contains(fin, "99%") {
		t.Fatalf("expected finalizing message to mention 99%%: %q", fin)
	}
}

func TestRenderAtmosphericVideoReal5Sec(t *testing.T) {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not in PATH")
	}

	tmp := t.TempDir()
	artPath := filepath.Join(tmp, "art.png")
	src := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 0; y < 720; y++ {
		for x := 0; x < 1280; x++ {
			src.Set(x, y, color.RGBA{R: 20, G: 30, B: 60, A: 255})
		}
	}
	f, _ := os.Create(artPath)
	_ = png.Encode(f, src)
	_ = f.Close()

	audioPath := filepath.Join(tmp, "tone.wav")
	if out, err := exec.Command(ffmpegBin, "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=5", audioPath).CombinedOutput(); err != nil {
		t.Fatalf("create tone failed: %v\n%s", err, string(out))
	}

	cfg, _ := config.Load("e:\\VideoCreator")
	cfg.FFmpegBin = ffmpegBin
	cfg.FFprobeBin = ffprobeBin

	outMP4 := filepath.Join(tmp, "final.mp4")
	var progressEvents []RenderProgress
	got, err := RenderAtmosphericVideo(context.Background(), cfg, logbus.New(), RenderOptions{
		ArtworkPath:      artPath,
		AudioPath:        audioPath,
		TotalDurationSec: 5,
		OutDir:           tmp,
		OutputPath:       outMP4,
		ChannelBrandName: "Midnight Vinyl Lounge",
		ShowSpectrum:     true,
		OnProgress: func(rp RenderProgress) {
			progressEvents = append(progressEvents, rp)
		},
	})
	if err != nil {
		t.Fatalf("RenderAtmosphericVideo failed: %v", err)
	}
	if len(progressEvents) == 0 {
		t.Fatalf("expected live OnProgress callbacks during FFmpeg render")
	}
	prevPct := -1.0
	for _, ev := range progressEvents {
		if ev.Percent < prevPct || ev.Percent > 100 {
			t.Fatalf("unexpected non-monotonic or out-of-range percent %v (prev %v)", ev.Percent, prevPct)
		}
		prevPct = ev.Percent
	}
	if _, statErr := os.Stat(PartialVideoPath(outMP4)); !os.IsNotExist(statErr) {
		t.Fatalf("expected partial video file to be cleaned up after completion")
	}
	infoOut, err := exec.Command(ffprobeBin, "-v", "error", "-show_entries", "stream=codec_name,width,height", "-of", "default=noprint_wrappers=1", got).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe video failed: %v", err)
	}
	txt := string(infoOut)
	if !strings.Contains(txt, "width=1920") || !strings.Contains(txt, "height=1080") || !strings.Contains(txt, "aac") {
		t.Fatalf("unexpected rendered video metadata:\n%s", txt)
	}
}

func TestBuildSlideSegmentsAndMultiImageRender(t *testing.T) {
	chapters := []model.Chapter{
		{Index: 1, Title: "Track 1", StartSec: 0},
		{Index: 2, Title: "Track 2", StartSec: 2},
		{Index: 3, Title: "Track 3", StartSec: 4},
	}
	segs := BuildSlideSegments([]string{"a.jpg", "b.jpg"}, chapters, 6.0)
	if len(segs) != 3 {
		t.Fatalf("expected 3 segments, got %d", len(segs))
	}
	if segs[0].ImagePath != "a.jpg" || segs[1].ImagePath != "b.jpg" || segs[2].ImagePath != "a.jpg" {
		t.Fatalf("unexpected image rotation: %+v", segs)
	}
	if segs[0].DurationSec != 2 || segs[2].DurationSec != 2 {
		t.Fatalf("unexpected segment durations: %+v", segs)
	}

	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not in PATH")
	}

	tmp := t.TempDir()
	colors := []color.RGBA{
		{R: 30, G: 40, B: 70, A: 255},
		{R: 70, G: 35, B: 30, A: 255},
	}
	var imgPaths []string
	for idx, col := range colors {
		p := filepath.Join(tmp, string(rune('a'+idx))+".png")
		src := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		for y := 0; y < 720; y++ {
			for x := 0; x < 1280; x++ {
				src.Set(x, y, col)
			}
		}
		f, _ := os.Create(p)
		_ = png.Encode(f, src)
		_ = f.Close()
		imgPaths = append(imgPaths, p)
	}
	slides := BuildSlideSegments(imgPaths, chapters, 6.0)

	audioPath := filepath.Join(tmp, "tone6s.wav")
	if out, err := exec.Command(ffmpegBin, "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=6", audioPath).CombinedOutput(); err != nil {
		t.Fatalf("create tone failed: %v\n%s", err, string(out))
	}

	cfg, _ := config.Load("e:\\VideoCreator")
	cfg.FFmpegBin = ffmpegBin
	cfg.FFprobeBin = ffprobeBin

	outMP4 := filepath.Join(tmp, "slideshow.mp4")
	got, err := RenderAtmosphericVideo(context.Background(), cfg, logbus.New(), RenderOptions{
		Slides:           slides,
		AudioPath:        audioPath,
		TotalDurationSec: 6.0,
		OutDir:           tmp,
		OutputPath:       outMP4,
		ChannelBrandName: "Silver Spoon Music",
		ShowSpectrum:     false,
	})
	if err != nil {
		t.Fatalf("slideshow render failed: %v", err)
	}
	infoOut, err := exec.Command(ffprobeBin, "-v", "error", "-show_entries", "stream=codec_name,width,height", "-of", "default=noprint_wrappers=1", got).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe slideshow failed: %v", err)
	}
	txt := string(infoOut)
	if !strings.Contains(txt, "width=1920") || !strings.Contains(txt, "height=1080") || !strings.Contains(txt, "aac") {
		t.Fatalf("unexpected slideshow metadata:\n%s", txt)
	}
}
