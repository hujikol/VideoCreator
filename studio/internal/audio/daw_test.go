package audio

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

func TestDAWSessionPersistenceAndPeaks(t *testing.T) {
	cfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.FFmpegBin == "" {
		t.Skip("ffmpeg not installed")
	}

	tmp := t.TempDir()
	wavPath := filepath.Join(tmp, "clip1.wav")
	writeDAWTestWAV(t, wavPath, 48000, 3)

	peaks, dur, err := ComputeWaveformPeaks(context.Background(), cfg.FFmpegBin, cfg.FFprobeBin, wavPath, 120)
	if err != nil {
		t.Fatalf("ComputeWaveformPeaks: %v", err)
	}
	if len(peaks) != 120 || dur < 2.5 {
		t.Fatalf("unexpected peaks/dur: len=%d dur=%.2f", len(peaks), dur)
	}
	hasEnergy := false
	for _, p := range peaks {
		if p > 0.1 {
			hasEnergy = true
			break
		}
	}
	if !hasEnergy {
		t.Fatalf("expected non-zero waveform peaks")
	}

	st := &model.ProjectState{
		Name: "DAW Test",
		Slug: "daw-test",
		Tracks: []model.Track{
			{Index: 1, Filename: "01 - First.wav", CleanTitle: "First", Duration: 3.0},
			{Index: 2, Filename: "02 - Second.wav", CleanTitle: "Second", Duration: 3.0},
		},
	}
	sess := BuildDefaultDAWSession(st)
	if err := SaveDAWSession(tmp, sess); err != nil {
		t.Fatalf("SaveDAWSession: %v", err)
	}
	loaded, err := LoadDAWSession(tmp)
	if err != nil {
		t.Fatalf("LoadDAWSession: %v", err)
	}
	if len(loaded.Tracks) != 2 || len(loaded.Tracks[0].Clips) != 2 {
		t.Fatalf("unexpected loaded session: %+v", loaded)
	}
}

func TestBuildDAWFilterGraphAndFFmpegBounce(t *testing.T) {
	cfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.FFmpegBin == "" {
		t.Skip("ffmpeg not installed")
	}

	tmp := t.TempDir()
	clipA := filepath.Join(tmp, "a.wav")
	clipB := filepath.Join(tmp, "b.wav")
	writeDAWTestWAV(t, clipA, 48000, 2)
	writeDAWTestWAV(t, clipB, 48000, 2)

	sess := &model.DAWProjectSession{
		ProjectSlug: "bounce-demo",
		ProjectName: "Bounce Demo",
		BPM:         90,
		SampleRate:  48000,
		Tracks: []model.DAWTrack{
			{
				ID:       "t1",
				Name:     "Lead",
				VolumeDB: -1.5,
				Pan:      -0.25,
				FX: model.DAWTrackFX{
					HighPassHz:      80,
					LowPassHz:       14000,
					EQLowDB:         2.0,
					EQMidDB:         -1.0,
					EQHighDB:        1.5,
					CompThresholdDB: -16,
					CompRatio:       2.5,
					ReverbMix:       0.25,
				},
				Clips: []model.DAWClip{
					{
						ID:          "c1",
						TrackID:     "t1",
						Title:       "Clip A",
						SourceFile:  "a.wav",
						StartSec:    0,
						OffsetSec:   0,
						DurationSec: 2.0,
						FadeInSec:   0.2,
						FadeOutSec:  0.3,
					},
					{
						ID:          "c2",
						TrackID:     "t1",
						Title:       "Clip B",
						SourceFile:  "b.wav",
						StartSec:    1.5,
						OffsetSec:   0,
						DurationSec: 2.0,
						FadeInSec:   0.3,
						FadeOutSec:  0.2,
					},
				},
			},
			{
				ID:     "t2",
				Name:   "Muted Track",
				Mute:   true,
				FX:     DefaultDAWTrackFX(),
				Clips:  []model.DAWClip{{ID: "c3", TrackID: "t2", SourceFile: "b.wav", DurationSec: 1.0}},
			},
		},
		MasterFX: DefaultDAWMasterFX(),
	}

	resolve := func(name string) (string, error) {
		return filepath.Join(tmp, name), nil
	}

	inputs, graph, totalDur, err := BuildDAWFilterGraph(sess, resolve)
	if err != nil {
		t.Fatalf("BuildDAWFilterGraph: %v", err)
	}
	if len(inputs) != 2 || totalDur < 3.4 || !strings.Contains(graph, "acompressor=") || !strings.Contains(graph, "aecho=") {
		t.Fatalf("unexpected filter graph (inputs=%d, dur=%.2f):\n%s", len(inputs), totalDur, graph)
	}

	outWav := filepath.Join(tmp, "bounced.wav")
	dur, err := BounceDAWSession(context.Background(), cfg, logbus.New(), sess, resolve, outWav, false)
	if err != nil {
		t.Fatalf("BounceDAWSession: %v", err)
	}
	info, statErr := os.Stat(outWav)
	if statErr != nil || info.Size() < 100000 || dur < 3.0 {
		t.Fatalf("unexpected bounced output: stat=%v dur=%.2f", info, dur)
	}
}

func writeDAWTestWAV(t *testing.T, path string, sr, sec int) {
	t.Helper()
	frames := sr * sec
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
		v := 0.35*math.Sin(2*math.Pi*220*ts) + 0.2*math.Sin(2*math.Pi*330*ts)
		s := int16(v * 32767)
		off := 44 + i*4
		binary.LittleEndian.PutUint16(buf[off:], uint16(s))
		binary.LittleEndian.PutUint16(buf[off+2:], uint16(s))
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
