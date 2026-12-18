package reference

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
)

func TestComputeSampleWindows(t *testing.T) {
	// Short track (<4m) -> 1 window from 0
	wShort := ComputeSampleWindows(180, true, 0, 60, 3)
	if len(wShort) != 1 || wShort[0].StartSec != 0 || wShort[0].DurationSec != 180 {
		t.Fatalf("unexpected short windows: %+v", wShort)
	}

	// 1-hour mix -> 3 representative windows (15%, 45%, 75%)
	w1h := ComputeSampleWindows(3600, true, 0, 60, 3)
	if len(w1h) != 3 {
		t.Fatalf("expected 3 windows for 1h, got %d", len(w1h))
	}
	if w1h[0].StartSec != 540 || w1h[1].StartSec != 1620 || w1h[2].StartSec != 2700 {
		t.Fatalf("unexpected 1h sample start times: %+v", w1h)
	}

	// 3-hour mix -> 3 windows (1620, 4860, 8100)
	w3h := ComputeSampleWindows(10800, true, 0, 60, 3)
	if len(w3h) != 3 || w3h[0].StartSec != 1620 || w3h[1].StartSec != 4860 || w3h[2].StartSec != 8100 {
		t.Fatalf("unexpected 3h sample windows: %+v", w3h)
	}

	// Manual start timestamp override -> 1 window
	wManual := ComputeSampleWindows(7200, true, 1234, 45, 3)
	if len(wManual) != 1 || wManual[0].StartSec != 1234 || wManual[0].DurationSec != 45 {
		t.Fatalf("unexpected manual override windows: %+v", wManual)
	}
}

func TestParseDescriptionTimestampsAndAutoSampleWindows(t *testing.T) {
	desc := `Tracklist:
00:00 Velvet Rain Intro
04:12 Midnight Rhodes
09:30 Coffeehouse Drift
1:02:15 Late Night Encore`
	chapters := ParseDescriptionTimestamps(desc, 4200)
	if len(chapters) != 4 {
		t.Fatalf("expected 4 parsed chapters, got %d (%+v)", len(chapters), chapters)
	}
	if chapters[0].Title != "Velvet Rain Intro" || chapters[3].StartSec != 3735 {
		t.Fatalf("unexpected chapter details: %+v", chapters)
	}

	// Single track (3m40s) -> 1 core window skipping intro.
	wSingle, noteSingle := AutoComputeSampleWindows(220, nil, 50)
	if len(wSingle) != 1 || wSingle[0].StartSec <= 0 || wSingle[0].DurationSec != 50 {
		t.Fatalf("unexpected single-track auto windows: %+v (%s)", wSingle, noteSingle)
	}

	// Long mix with chapters -> uses chapters (up to 4 slices)
	wChap, noteChap := AutoComputeSampleWindows(4200, chapters, 45)
	if len(wChap) < 3 || len(wChap) > 4 {
		t.Fatalf("expected 3-4 chapter-guided windows, got %d (%s)", len(wChap), noteChap)
	}
	if !strings.Contains(strings.ToLower(noteChap), "chapter") {
		t.Fatalf("expected chapter note, got %q", noteChap)
	}

	// Long mix without chapters (2.5h) -> scales up to 5 slices skipping intro/outro
	wLong, noteLong := AutoComputeSampleWindows(9000, nil, 50)
	if len(wLong) != 5 {
		t.Fatalf("expected 5 auto windows for 2.5h mix, got %d (%s)", len(wLong), noteLong)
	}
	if wLong[0].StartSec < 60 || wLong[len(wLong)-1].StartSec+50 >= 9000 {
		t.Fatalf("expected intro/outro skipped, got %+v", wLong)
	}
}

func TestExtractLocalFromMP4(t *testing.T) {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not in PATH")
	}

	tmp := t.TempDir()
	mp4Path := filepath.Join(tmp, "sample.mp4")
	cmd := exec.Command(
		ffmpegBin, "-y",
		"-f", "lavfi", "-i", "color=c=black:s=320x240:d=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-c:a", "aac", "-shortest", mp4Path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate test mp4 failed: %v\n%s", err, string(out))
	}

	cfg := &config.Config{
		FFmpegBin:  ffmpegBin,
		FFprobeBin: ffprobeBin,
		OutputsDir: tmp,
	}
	ext := NewExtractor(cfg, logbus.New())
	res, err := ext.ExtractLocal(context.Background(), mp4Path, filepath.Join(tmp, "out"), false, 0, 3, 1)
	if err != nil {
		t.Fatalf("ExtractLocal failed: %v", err)
	}
	if len(res.Samples) != 1 {
		t.Fatalf("expected 1 sample, got %d", len(res.Samples))
	}
	infoOut, err := exec.Command(ffprobeBin, "-v", "error", "-show_entries", "stream=codec_name,sample_rate,channels", "-of", "default=noprint_wrappers=1", res.Samples[0].AudioPath).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe extracted wav failed: %v", err)
	}
	txt := string(infoOut)
	if !strings.Contains(txt, "pcm_s16le") || !strings.Contains(txt, "48000") || !strings.Contains(txt, "channels=2") {
		t.Fatalf("unexpected extracted wav format:\n%s", txt)
	}
}
