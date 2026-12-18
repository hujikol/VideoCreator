package audio

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

func TestCleanTrackTitleAndChapters(t *testing.T) {
	got := CleanTrackTitle("Midnight Bebop_ Alto Sax Session.wav", "Midnight Bebop")
	if got != "Alto Sax Session" {
		t.Fatalf("expected 'Alto Sax Session', got %q", got)
	}
	got2 := CleanTrackTitle("01 - Velvet Lounge.wav", "Midnight Bebop")
	if got2 != "Velvet Lounge" {
		t.Fatalf("expected 'Velvet Lounge', got %q", got2)
	}

	chs := ComputeChapters(
		[]float64{1800, 1800, 600},
		[]string{"Intro", "Middle", "Finale"},
		5,
		4190,
	)
	if len(chs) != 3 {
		t.Fatalf("expected 3 chapters, got %d", len(chs))
	}
	if chs[0].Timestamp != "0:00:00" {
		t.Fatalf("expected hour-padded start '0:00:00', got %q", chs[0].Timestamp)
	}
	if chs[1].Timestamp != "0:29:55" {
		t.Fatalf("expected '0:29:55', got %q", chs[1].Timestamp)
	}
}

func TestCombineAndMasterTwoTones(t *testing.T) {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not in PATH")
	}

	tmp := t.TempDir()
	projDir := filepath.Join(tmp, "Test Album")
	outDir := filepath.Join(tmp, "out")
	_ = exec.Command(ffmpegBin, "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=4", filepath.Join(projDir, "Test Album_ First Song.wav"))

	if err := osMkdirAndWriteTones(ffmpegBin, projDir); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{FFmpegBin: ffmpegBin, FFprobeBin: ffprobeBin}
	bus := logbus.New()
	tracks, err := ScanTracks(context.Background(), cfg, projDir)
	if err != nil {
		t.Fatalf("ScanTracks: %v", err)
	}
	if len(tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %d", len(tracks))
	}
	if tracks[0].CleanTitle != "First Song" {
		t.Fatalf("unexpected clean title: %q", tracks[0].CleanTitle)
	}

	master, dur, chapters, err := CombineAndMaster(context.Background(), cfg, bus, tracks, outDir, 0, 1.0)
	if err != nil {
		t.Fatalf("CombineAndMaster: %v", err)
	}
	if dur < 6.0 || dur > 8.5 {
		t.Fatalf("unexpected combined duration: %.2f", dur)
	}
	if len(chapters) != 2 || chapters[0].Timestamp != "00:00" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
	if master == "" {
		t.Fatalf("empty master path")
	}
	_ = model.Chapter{}
}

func osMkdirAndWriteTones(ffmpegBin, projDir string) error {
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", "New-Item -ItemType Directory -Force -Path '"+projDir+"' | Out-Null").CombinedOutput(); err != nil {
		return err
	} else {
		_ = out
	}
	for _, spec := range []struct {
		name string
		freq string
	}{
		{"Test Album_ First Song.wav", "440"},
		{"Test Album_ Second Song.wav", "523.25"},
	} {
		cmd := exec.Command(ffmpegBin, "-y", "-f", "lavfi", "-i", "sine=frequency="+spec.freq+":duration=4", filepath.Join(projDir, spec.name))
		if out, err := cmd.CombinedOutput(); err != nil {
			return &exec.Error{Name: string(out), Err: err}
		}
	}
	return nil
}
