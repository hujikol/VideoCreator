package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
)

func TestProjectABCScorePersistenceAndRevisions(t *testing.T) {
	tmp := t.TempDir()
	cfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	cfg.RootDir = tmp
	cfg.ProjectsDir = filepath.Join(tmp, "projects")
	cfg.OutputsDir = filepath.Join(tmp, "outputs")
	cfg.CacheDir = filepath.Join(tmp, "outputs", "_cache")
	_ = os.MkdirAll(cfg.ProjectsDir, 0o755)
	_ = os.MkdirAll(cfg.CacheDir, 0o755)

	orch := NewOrchestrator(cfg, logbus.New())
	ctx := context.Background()

	abcV1 := "X:1\nT:Rainy Jazz Idea\nM:4/4\nL:1/8\nQ:1/4=76\nV:Pno name=\"Rhodes\" clef=treble\nK:Dm\n[V:Pno]\n%%MIDI program 4\n[DFAd]8 | [EGBe]8 |]\n"
	saved1, slug, err := orch.SaveProjectABCScore(ctx, "Rainy Night Session", SaveABCScoreRequest{
		AlbumName:        "Rainy Night Session",
		Title:            "Rainy Jazz Idea",
		ABC:              abcV1,
		Prompt:           "Warm late-night Rhodes",
		ArrangementStyle: "Cozy Jazz Trio",
		Richness:         "rich",
		Instruments:      []string{"Rhodes EP", "Upright Bass"},
		MasteringPreset:  "jazz_club",
		MinDurationSec:   120,
	})
	if err != nil {
		t.Fatalf("SaveProjectABCScore create failed: %v", err)
	}
	if slug != "rainy-night-session" || saved1.ID == "" || saved1.BPM != 76 || saved1.Key != "Dm" {
		t.Fatalf("unexpected saved score: slug=%q score=%+v", slug, saved1)
	}

	abcFilePath := filepath.Join(cfg.ProjectsDir, "Rainy Night Session", "abc", saved1.Filename)
	if raw, rErr := os.ReadFile(abcFilePath); rErr != nil || !strings.Contains(string(raw), "Rainy Jazz Idea") {
		t.Fatalf("expected readable .abc file at %s, err=%v", abcFilePath, rErr)
	}

	// Update existing score and confirm previous version moved to Revisions
	abcV2 := "X:1\nT:Rainy Jazz Idea\nM:4/4\nL:1/8\nQ:1/4=78\nV:Pno name=\"Rhodes\" clef=treble\nK:Dm\n[V:Pno]\n%%MIDI program 4\n!p! [DFAc]4 [EGBd]4 | !mf! [FAce]8 |]\n"
	saved2, _, err := orch.SaveProjectABCScore(ctx, slug, SaveABCScoreRequest{
		ID:              saved1.ID,
		Title:           "Rainy Jazz Idea",
		ABC:             abcV2,
		BPM:             78,
		MasteringPreset: "intimate_room",
		RevisionNote:    "Added dynamics and 9ths",
	})
	if err != nil {
		t.Fatalf("SaveProjectABCScore update failed: %v", err)
	}
	if len(saved2.Revisions) != 1 || !strings.Contains(saved2.Revisions[0].ABC, "[DFAd]8") {
		t.Fatalf("expected 1 revision containing v1 ABC, got %+v", saved2.Revisions)
	}

	// GetProject must surface SavedABCScores cleanly
	st, err := orch.GetProject(ctx, slug)
	if err != nil {
		t.Fatalf("GetProject failed: %v", err)
	}
	if len(st.SavedABCScores) != 1 || st.SavedABCScores[0].ID != saved1.ID || len(st.SavedABCScores[0].Revisions) != 1 {
		t.Fatalf("expected GetProject to return saved ABC score + revision, got %+v", st.SavedABCScores)
	}

	// Delete removes metadata and .abc file
	remaining, err := orch.DeleteProjectABCScore(ctx, slug, saved1.ID)
	if err != nil {
		t.Fatalf("DeleteProjectABCScore failed: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 scores after delete, got %d", len(remaining))
	}
	if _, statErr := os.Stat(abcFilePath); !os.IsNotExist(statErr) {
		t.Fatalf("expected %s to be deleted, statErr=%v", abcFilePath, statErr)
	}
}
