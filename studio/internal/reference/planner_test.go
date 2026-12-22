package reference

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/synth"
)

func TestMain(m *testing.M) {
	if stubPath := os.Getenv("TEST_FAKE_AGY_JSON"); stubPath != "" {
		b, err := os.ReadFile(stubPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		_, _ = os.Stdout.Write(b)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestEnforceTrackDurationModes(t *testing.T) {
	if got := EnforceTrackDuration(215, 180, "exact"); got != 180 {
		t.Fatalf("exact mode expected 180, got %v", got)
	}
	if got := EnforceTrackDuration(140, 180, "minimal"); got != 180 {
		t.Fatalf("minimal mode should clamp shorter track up to 180, got %v", got)
	}
	if got := EnforceTrackDuration(220, 180, "minimal"); got != 220 {
		t.Fatalf("minimal mode should keep longer track 220, got %v", got)
	}
	if got := EnforceTrackDuration(700, 180, "minimal"); got != 600 {
		t.Fatalf("minimal mode should clamp above 600 down to 600, got %v", got)
	}
}

func TestPlanAlbumChunkedOver16TracksWithSegments(t *testing.T) {
	tmp := t.TempDir()
	var stub model.AlbumPlan
	stub.AlbumTitle = "Midnight Horizon"
	stub.GenreSummary = "Chill Instrumental Jazz"
	stub.CleanedBaseCaption = "Warm upright bass, muted trumpet, soft Rhodes chords"
	for i := 0; i < 12; i++ {
		dur := 160.0
		if i%2 == 1 {
			dur = 210.0
		}
		stub.Tracks = append(stub.Tracks, model.AlbumTrackSpec{
			Title:         fmt.Sprintf("Velvet Drift %d", i+1),
			Caption:       "[Instrumental] Mellow Rhodes and upright bass with soft brush drums",
			BPM:           84,
			Keyscale:      "C minor",
			Timesignature: "3",
			DurationSec:   dur,
			MoodNote:      "steady",
			Segments: []model.TrackSegment{
				{Label: "Intro", Style: "solo felt Rhodes piano, quiet studio room", DurationSec: 30},
				{Label: "Main Theme", Style: "Rhodes piano and upright bass, brushed drums", DurationSec: 60},
				{Label: "Outro", Style: "soft resolving piano chords, warm studio air", DurationSec: 30},
			},
		})
	}

	jsonPath := filepath.Join(tmp, "stub_plan.json")
	raw, _ := json.Marshal(stub)
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	cmdPath := filepath.Join(tmp, "fake_agy.cmd")
	if err := os.WriteFile(cmdPath, []byte(fmt.Sprintf("@echo off\r\ntype \"%s\"\r\n", jsonPath)), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, _ := config.Load(`e:\VideoCreator`)
	p := NewPlanner(cfg, logbus.New(), agy.New(cmdPath, "gemini-4-neon-medium"))
	plan, err := p.PlanAlbum(context.Background(), PlanRequest{
		Analysis: model.ReferenceAnalysis{
			SourceTitle:     "Velvet Demo",
			MedianBPM:       84,
			DominantKey:     "C minor",
			Timesignature:   "4",
			CombinedCaption: "Warm jazzhop instrumental",
		},
		AlbumName:    "Midnight Horizon",
		TrackCount:   18,
		DurationSec:  180,
		DurationMode: "minimal",
	})
	if err != nil {
		t.Fatalf("PlanAlbum failed: %v", err)
	}
	if len(plan.Tracks) != 18 {
		t.Fatalf("expected 18 chunked tracks, got %d", len(plan.Tracks))
	}
	if plan.DurationMode != "minimal" {
		t.Fatalf("expected minimal duration mode, got %q", plan.DurationMode)
	}
	if plan.Tracks[0].DurationSec != 180 {
		t.Fatalf("expected short track clamped to minimal floor 180s, got %v", plan.Tracks[0].DurationSec)
	}
	if plan.Tracks[1].DurationSec != 210 {
		t.Fatalf("expected longer track preserved at 210s in minimal mode, got %v", plan.Tracks[1].DurationSec)
	}
	if !strings.HasSuffix(plan.Tracks[12].Title, " II") {
		t.Fatalf("expected deduplicated second-chunk title suffix ' II', got %q", plan.Tracks[12].Title)
	}
	if strings.Contains(plan.Tracks[0].Caption, "[Instrumental]") {
		t.Fatalf("expected bracket tags stripped from MusicCoCa caption, got %q", plan.Tracks[0].Caption)
	}
	// Segment durations must sum cleanly to track duration_sec
	sum := 0.0
	for _, seg := range plan.Tracks[0].Segments {
		sum += seg.DurationSec
	}
	if math.Abs(sum-plan.Tracks[0].DurationSec) > 0.2 {
		t.Fatalf("expected segments to sum to %.1f, got %.1f (%+v)", plan.Tracks[0].DurationSec, sum, plan.Tracks[0].Segments)
	}
}

func TestLocalReferenceAnalysisZeroColabCredits(t *testing.T) {
	tmp := t.TempDir()
	wavPath := filepath.Join(tmp, "ref_demo.wav")
	if err := os.WriteFile(wavPath, synthTestWAV(48000, 4), 0o644); err != nil {
		t.Fatal(err)
	}

	stubOut := map[string]any{
		"formatted_prompt": "[Instrumental] intimate felt piano and warm cello, wooden studio room, slow expressive dynamics",
		"median_bpm":       76,
		"dominant_key":     "D minor",
		"timesignature":    "4",
		"samples": []map[string]any{
			{
				"window_label":  "00:00",
				"caption":       "intimate felt piano and warm cello, wooden studio acoustics",
				"bpm":           76,
				"keyscale":      "D minor",
				"timesignature": "4",
			},
		},
		"mood_profile": map[string]any{
			"main_mood":        "quiet nocturnal reflection",
			"genre_core":       "Neo-Classical Felt Piano",
			"instrumentation":  []string{"felt piano", "cello"},
			"mix_texture":      "warm close-miked wooden studio",
			"energy_level":     "very calm",
			"time_of_day":      "late night",
			"visual_vibe":      "rain on studio window, amber desk lamp",
			"color_palette":    "warm amber, deep charcoal, muted slate",
			"forbidden_drifts": "bright synth pop, heavy drums",
		},
	}
	jsonPath := filepath.Join(tmp, "ref_analysis.json")
	raw, _ := json.Marshal(stubOut)
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	cmdPath := filepath.Join(tmp, "fake_agy.cmd")
	if err := os.WriteFile(cmdPath, []byte(fmt.Sprintf("@echo off\r\ntype \"%s\"\r\n", jsonPath)), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	cfg.RootDir = tmp
	cfg.OutputsDir = filepath.Join(tmp, "outputs")
	cfg.CacheDir = filepath.Join(tmp, "outputs", "_cache")
	cfg.AgyBin = cmdPath
	_ = os.MkdirAll(cfg.CacheDir, 0o755)
	p := NewPlanner(cfg, logbus.New(), agy.New(cmdPath, "gemini-4-neon-medium"))

	autoSeg := false
	res, err := p.AnalyzeReference(context.Background(), model.ReferenceRequest{
		SourceType:  "file",
		FilePath:    wavPath,
		AutoSegment: &autoSeg,
	})
	if err != nil {
		t.Fatalf("AnalyzeReference failed: %v", err)
	}
	if res.MedianBPM != 76 || res.DominantKey != "D minor" || strings.Contains(res.CombinedCaption, "[Instrumental]") {
		t.Fatalf("unexpected local reference analysis result: %+v", res)
	}
	if res.MoodProfile == nil || res.MoodProfile.Source != "audio_listen" {
		t.Fatalf("expected audio_listen MoodProfile, got %+v", res.MoodProfile)
	}
}

func TestReconcileSamplesAndStripBracketTags(t *testing.T) {
	capStr, bpm, key, ts, _, note := ReconcileSamples([]model.SampleAnalysis{
		{Caption: "Slow orchestral piano", BPM: 70, Keyscale: "Eb major", Timesignature: "3/4"},
		{Caption: "[Intro] Atmospheric ambient pads", BPM: 120, Keyscale: "A minor", Timesignature: "4"},
		{Caption: "Warm ambient synth pulse", BPM: 122, Keyscale: "A minor", Timesignature: "4"},
	})
	if bpm != 122 && bpm != 120 {
		t.Fatalf("expected coherent 120-122 BPM cluster, got %d", bpm)
	}
	if key != "A minor" || ts != "4" || note == "" {
		t.Fatalf("unexpected reconciliation: key=%q ts=%q note=%q", key, ts, note)
	}
	if strings.Contains(capStr, "Slow orchestral piano") || strings.Contains(capStr, "[Intro]") {
		t.Fatalf("expected outlier filtered and bracket tags stripped, got %q", capStr)
	}

	cleaned := StripBracketTags("[Instrumental]\n[Intro - soft piano], warm felt piano, [Bridge] cello swell")
	if strings.Contains(cleaned, "[") || !strings.Contains(cleaned, "warm felt piano") {
		t.Fatalf("unexpected StripBracketTags result: %q", cleaned)
	}
}

func TestReferenceHistoryPersistenceAndDelete(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{CacheDir: tmp}
	p1 := NewPlanner(cfg, logbus.New(), nil)

	entry1, err := p1.SaveHistoryEntry(model.ReferenceRequest{
		SourceType:  "youtube",
		YouTubeURL:  "https://www.youtube.com/watch?v=abc123",
		MultiSample: true,
		SampleCount: 3,
		SampleSec:   30,
		Temperature: 0.3,
	}, model.ReferenceAnalysis{
		SourceTitle:     "Midnight Jazz Demo",
		TotalDuration:   360,
		MedianBPM:       88,
		DominantKey:     "D minor",
		CombinedCaption: "Warm brushed drums, upright bass, alto sax",
	})
	if err != nil {
		t.Fatalf("SaveHistoryEntry 1: %v", err)
	}
	entry2, err := p1.SaveHistoryEntry(model.ReferenceRequest{
		SourceType: "file",
		FilePath:   `E:\audio\ambient.wav`,
	}, model.ReferenceAnalysis{
		SourceTitle:     "Ambient Rain",
		TotalDuration:   240,
		MedianBPM:       72,
		DominantKey:     "A minor",
		CombinedCaption: "Soft Rhodes and rain texture",
	})
	if err != nil {
		t.Fatalf("SaveHistoryEntry 2: %v", err)
	}

	p2 := NewPlanner(cfg, logbus.New(), nil)
	list, err := p2.ListHistory()
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 history items after restart, got %d", len(list))
	}
	if list[0].ID != entry2.ID || list[1].ID != entry1.ID {
		t.Fatalf("expected newest-first order, got %+v", list)
	}

	afterDel, err := p2.DeleteHistoryEntry(entry2.ID)
	if err != nil {
		t.Fatalf("DeleteHistoryEntry: %v", err)
	}
	if len(afterDel) != 1 || afterDel[0].ID != entry1.ID {
		t.Fatalf("unexpected history after delete: %+v", afterDel)
	}
}

func TestNormalizeBPMOutliersAndPureGoGenres(t *testing.T) {
	norm1 := NormalizeBPMOutliers([]model.SampleAnalysis{
		{BPM: 120},
		{BPM: 122},
		{BPM: 61},
	})
	if norm1[2].BPM != 122 {
		t.Fatalf("expected half-time 61 folded to 122, got %d", norm1[2].BPM)
	}

	norm2 := NormalizeBPMOutliers([]model.SampleAnalysis{
		{BPM: 84},
		{BPM: 86},
		{BPM: 168},
	})
	if norm2[2].BPM != 84 {
		t.Fatalf("expected double-time 168 folded to 84, got %d", norm2[2].BPM)
	}

	res := QueryGenres("", "jazz", "Cool Jazz", "Bossa Nova", true)
	if res.TotalUnique == 0 || len(res.Genres) == 0 || len(res.Categories) == 0 || res.DNA == nil {
		t.Fatalf("expected pure-Go genres for 'jazz', got %+v", res)
	}
	prompt, meta := BuildGenrePrompt("Bossa Nova", "Cool Jazz", true)
	if !strings.Contains(strings.ToLower(prompt), "bossa nova") || meta["bpm"] == nil {
		t.Fatalf("expected genre prompt and metadata, got %q %+v", prompt, meta)
	}

	if NormalizeArrangementScale("symphonic") != "orchestra" || NormalizeArrangementScale("band") != "band" || NormalizeArrangementScale("") != "intimate" {
		t.Fatalf("unexpected NormalizeArrangementScale results")
	}
	orchBible := formatSonicBibleBlock(&model.AlbumMoodProfile{
		MainMood:        "Epic Cinematic",
		GenreCore:       "Orchestral Film Score",
		Instrumentation: []string{"orchestral strings", "warm brass", "woodwinds", "timpani"},
	}, "Concert hall orchestra", 88, "D Minor", "orchestra")
	if !strings.Contains(orchBible, "orchestral sections") || strings.Contains(orchBible, "max 3–4") {
		t.Fatalf("expected orchestral Sonic Bible palette without 3-4 cap, got %q", orchBible)
	}
}

func synthTestWAV(sr, sec int) []byte {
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
		s := int16(0.3 * math.Sin(2*math.Pi*220*float64(i)/float64(sr)) * 32767)
		off := 44 + i*4
		binary.LittleEndian.PutUint16(buf[off:], uint16(s))
		binary.LittleEndian.PutUint16(buf[off+2:], uint16(s))
	}
	return buf
}

func TestApplySectionLabelsAndSummarizeABC(t *testing.T) {
	abc := `X:1
T:Raw Name
M:4/4
L:1/16
Q:1/4=96
V:Melody name="Lead" clef=treble
K:Dm

[V:Melody]
%%MIDI program 66
% --- Intro (Bar 1) ---
"Dm7"D4 F4 A4 c4 | d4 c4 A4 F4 |
% --- Section A (Bar 9) ---
"Gm7"G4 B4 d4 f4 | e4 d4 c4 A4 |]
`
	labeled := ApplySectionLabelsToABC(abc, "Velvet Midnight", []struct {
		Bar   int    `json:"bar"`
		Label string `json:"label"`
	}{
		{Bar: 1, Label: "Opening Theme"},
		{Bar: 9, Label: "Main Chorus"},
	})
	if !strings.Contains(labeled, "T:Velvet Midnight") {
		t.Fatalf("expected updated title in ABC, got:\n%s", labeled)
	}
	if !strings.Contains(labeled, "% --- Opening Theme (Bar 1) ---") || !strings.Contains(labeled, "% --- Main Chorus (Bar 9) ---") {
		t.Fatalf("expected updated section labels without altering notes, got:\n%s", labeled)
	}
	if !strings.Contains(labeled, `"Dm7"D4 F4 A4 c4`) {
		t.Fatalf("notes should remain completely untouched")
	}

	// Test compact summarization of long full-song ABC
	longABC := "X:1\nT:Long Song\nM:4/4\nL:1/16\nK:C\n[V:Lead]\n%%MIDI program 0\n" + strings.Repeat("C4 D4 E4 F4 | G4 A4 B4 c4 |\n", 40)
	summary := summarizeABCForRearrange(longABC, 600)
	if len(summary) > 650 || !strings.Contains(summary, "remaining bars summarized") {
		t.Fatalf("expected compact summary <= 650 chars, got len=%d:\n%s", len(summary), summary)
	}
}

func TestEnrichTranscriptionWithGeminiPostPass(t *testing.T) {
	tmp := t.TempDir()
	stub := map[string]any{
		"title":            "Rainy Rhodes Ballad",
		"mood_summary":     "Warm late-night minor jazz ballad with gentle upright bass.",
		"mastering_preset": "jazz_club",
		"voice_assignments": []map[string]any{
			{"track_id": 0, "name": "Rhodes Lead", "sound_id": "sfz:jRhodes3d/jRhodes3d-st.sfz", "gain_db": 0.5, "pan": 0.0},
			{"track_id": 1, "name": "Upright Bass", "sound_id": "sfz:sneakybass/sneakybass.sfz", "gain_db": -1.0, "pan": 0.0},
		},
		"section_labels": []map[string]any{
			{"bar": 1, "label": "Intro"},
			{"bar": 9, "label": "Verse 1"},
		},
		"notes": "Keep Rhodes warm and bass centered.",
	}
	jsonPath := filepath.Join(tmp, "enrich.json")
	raw, _ := json.Marshal(stub)
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_FAKE_AGY_JSON", jsonPath)

	p := NewPlanner(&config.Config{}, logbus.New(), agy.New(selfExe, "gemini-4-neon-medium"))
	res, err := p.EnrichTranscriptionWithGemini(context.Background(), &synth.TranscribeAudioResponse{
		Title:        "demo_song",
		DurationSec:  120,
		DetectedBPM:  82,
		ExactBPM:     82.0,
		DetectedKey:  "Dm",
		Meter:        "4/4",
		ChordSummary: "Dm7 - Gm7 - A7",
		ABC:          "X:1\nT:demo\nM:4/4\nL:1/16\nK:Dm\n[V:Melody]\nD4 F4 A4 c4 |]\n",
		Voices: []synth.TranscribeVoiceSummary{
			{TrackID: 0, VoiceID: "Melody", Name: "Lead", Role: "melody", NoteCount: 120, MinPitch: 55, MaxPitch: 80},
			{TrackID: 1, VoiceID: "Bass", Name: "Bass", Role: "bass", NoteCount: 90, MinPitch: 36, MaxPitch: 55},
		},
	}, []synth.SoundEntry{
		{ID: "sfz:jRhodes3d/jRhodes3d-st.sfz", Engine: "sfizz", Name: "jRhodes3d"},
		{ID: "sfz:sneakybass/sneakybass.sfz", Engine: "sfizz", Name: "sneakybass"},
	}, "demo_song", "Use warm Rhodes and intimate bass")
	if err != nil {
		t.Fatalf("EnrichTranscriptionWithGemini failed: %v", err)
	}
	if res.Title != "Rainy Rhodes Ballad" || res.MasteringPreset != "jazz_club" || len(res.VoiceAssignments) != 2 {
		t.Fatalf("unexpected enrichment result: %+v", res)
	}
}

func TestGenerateABCFromPrompt(t *testing.T) {
	tmp := t.TempDir()
	stub := map[string]any{
		"title":            "Winter Fireplace Waltz",
		"abc":              "X:1\nT:Winter Fireplace Waltz\nM:3/4\nL:1/8\nQ:1/4=84\nV:Piano name=\"Grand Piano\" clef=treble\nK:Dm\n[V:Piano]\n%%MIDI program 0\nD2 F2 A2 | E2 G2 B2 | F2 A2 d2 | A6 |]\n",
		"mastering_preset": "intimate_room",
		"detected_bpm":     84,
		"detected_key":     "Dm",
		"mood_summary":     "Cozy 3/4 acoustic piano waltz with gentle winter warmth.",
		"instruments":      []string{"Grand Piano"},
		"notes":            "Keep sustain soft and pedal clean.",
	}
	jsonPath := filepath.Join(tmp, "gen.json")
	raw, _ := json.Marshal(stub)
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_FAKE_AGY_JSON", jsonPath)

	p := NewPlanner(&config.Config{}, logbus.New(), agy.New(selfExe, "gemini-4-neon-medium"))
	res, err := p.GenerateABCFromPrompt(context.Background(), GenerateABCRequest{
		Prompt:          "A cozy 3/4 winter fireplace waltz on solo grand piano",
		TargetKey:       "Dm",
		TargetBPM:       84,
		TimeSignature:   "3/4",
		MasteringPreset: "intimate_room",
		MinDurationSec:  120,
	}, "", "")
	if err != nil {
		t.Fatalf("GenerateABCFromPrompt failed: %v", err)
	}
	if res.Title != "Winter Fireplace Waltz" || res.DetectedBPM != 84 || !strings.Contains(res.ABC, "M:3/4") {
		t.Fatalf("unexpected GenerateABCFromPrompt result: %+v", res)
	}
}

func TestArrangementStyleBlueprintAndRefineABCWithPrompt(t *testing.T) {
	bp := arrangementStyleBlueprint("Cinematic Chamber Orchestra", "lush")
	if !strings.Contains(bp, "String Ensemble") || !strings.Contains(bp, "LUSH") {
		t.Fatalf("unexpected lush orchestral blueprint: %s", bp)
	}
	if got := arrangementStyleBlueprint("Custom", "intimate"); !strings.Contains(got, "INTIMATE") {
		t.Fatalf("unexpected intimate fallback blueprint: %s", got)
	}

	tmp := t.TempDir()
	stub := map[string]any{
		"title":            "Winter Fireplace Waltz (Enriched)",
		"abc":              "X:1\nT:Winter Fireplace Waltz (Enriched)\nM:3/4\nL:1/8\nQ:1/4=84\nV:Flute name=\"Flute\" clef=treble\nV:Piano name=\"Grand Piano\" clef=treble\nK:Dm\n[V:Flute]\n%%MIDI program 73\n!p! z6 | (f4 e2 | d6) | A6 |]\n[V:Piano]\n%%MIDI program 0\n!mp! D2 [FAc]4 | E2 [GBd]4 | F2 [Ace]4 | A6 |]\n",
		"mastering_preset": "cinematic_hall",
		"detected_bpm":     84,
		"detected_key":     "Dm",
		"mood_summary":     "Refined waltz with flute counter-melody and 9th piano voicings.",
		"instruments":      []string{"Flute", "Grand Piano"},
		"notes":            "Added flute counter-melody in upper register.",
	}
	jsonPath := filepath.Join(tmp, "refine.json")
	raw, _ := json.Marshal(stub)
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_FAKE_AGY_JSON", jsonPath)

	p := NewPlanner(&config.Config{}, logbus.New(), agy.New(selfExe, "gemini-4-neon-medium"))
	res, err := p.RefineABCWithPrompt(context.Background(), RefineABCRequest{
		CurrentABC:       "X:1\nT:Winter Fireplace Waltz\nM:3/4\nL:1/8\nQ:1/4=84\nV:Piano name=\"Grand Piano\" clef=treble\nK:Dm\n[V:Piano]\n%%MIDI program 0\nD2 F2 A2 | E2 G2 B2 | F2 A2 d2 | A6 |]\n",
		Instruction:      "Add a flute counter-melody voice and richer chord voicings.",
		ArrangementStyle: "Ghibli / Anime Orchestral Waltz",
		Richness:         "lush",
		MasteringPreset:  "cinematic_hall",
	}, "", "")
	if err != nil {
		t.Fatalf("RefineABCWithPrompt failed: %v", err)
	}
	if !strings.Contains(res.ABC, "[V:Flute]") || res.MasteringPreset != "cinematic_hall" {
		t.Fatalf("unexpected RefineABCWithPrompt result: %+v", res)
	}
}
