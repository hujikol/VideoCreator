package scheduler

import (
	"path/filepath"
	"testing"
	"time"

	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

func TestQueuePersistenceAndDueSelection(t *testing.T) {
	store := filepath.Join(t.TempDir(), "schedule_queue.json")
	qm := NewQueueManager(store, logbus.New(), nil)

	future := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339)

	_, err := qm.AddBatch([]model.QueueJob{
		{ID: "later", Type: "youtube_publish", ProjectSlug: "album-a", RunAt: future},
		{ID: "due", Type: "youtube_publish", ProjectSlug: "album-b", RunAt: past},
	})
	if err != nil {
		t.Fatalf("AddBatch: %v", err)
	}

	qm2 := NewQueueManager(store, logbus.New(), nil)
	jobs, paused := qm2.List()
	if paused || len(jobs) != 2 {
		t.Fatalf("expected 2 persisted unpaused jobs, got len=%d paused=%v", len(jobs), paused)
	}

	var ptrs []*model.QueueJob
	for i := range jobs {
		ptrs = append(ptrs, &jobs[i])
	}
	picked := PickNextDue(ptrs, time.Now())
	if picked == nil || picked.ID != "due" {
		t.Fatalf("expected PickNextDue='due', got %+v", picked)
	}

	if err := qm2.Cancel("later"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if err := qm2.Retry("later"); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if err := qm2.Remove("later"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
}
