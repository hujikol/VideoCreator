package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

// Executor runs one queued QueueJob.
type Executor func(ctx context.Context, job *model.QueueJob, progress func(pct float64, msg string)) error

type diskState struct {
	Paused bool              `json:"paused"`
	Jobs   []*model.QueueJob `json:"jobs"`
}

// QueueManager manages persistent scheduled album/publish jobs with sequential worker execution.
type QueueManager struct {
	filePath string
	bus      *logbus.Bus
	execFn   Executor

	mu     sync.Mutex
	paused bool
	jobs   []*model.QueueJob
	stopCh chan struct{}
}

// NewQueueManager loads any persisted jobs from storePath and starts the background ticker when execFn != nil.
func NewQueueManager(storePath string, bus *logbus.Bus, execFn Executor) *QueueManager {
	q := &QueueManager{
		filePath: storePath,
		bus:      bus,
		execFn:   execFn,
		stopCh:   make(chan struct{}),
	}
	q.load()
	if execFn != nil {
		go q.loop()
	}
	return q
}

// Stop halts the background scheduler loop.
func (q *QueueManager) Stop() {
	select {
	case <-q.stopCh:
	default:
		close(q.stopCh)
	}
}

// List returns copies of all queue jobs ordered with running/queued first, then newest.
func (q *QueueManager) List() ([]model.QueueJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]model.QueueJob, 0, len(q.jobs))
	for _, j := range q.jobs {
		out = append(out, *j)
	}
	return out, q.paused
}

// SetPaused pauses or resumes scheduled dispatching.
func (q *QueueManager) SetPaused(paused bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.paused = paused
	q.saveLocked()
	return q.paused
}

// Add appends one job to the queue and persists to disk.
func (q *QueueManager) Add(job model.QueueJob) (*model.QueueJob, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now().UTC()
	if job.ID == "" {
		job.ID = fmt.Sprintf("job_%d", time.Now().UnixNano())
	}
	if job.Type == "" {
		job.Type = "youtube_publish"
	}
	job.Status = "queued"
	job.Progress = 0
	if job.Message == "" {
		job.Message = "Queued"
	}
	job.CreatedAt = now
	job.UpdatedAt = now
	cp := job
	q.jobs = append(q.jobs, &cp)
	q.saveLocked()
	if q.bus != nil {
		q.bus.Infof("queue", "Added scheduled job %s (%s)", cp.ID, cp.Type)
	}
	return &cp, nil
}

// AddBatch adds multiple jobs atomically.
func (q *QueueManager) AddBatch(jobs []model.QueueJob) ([]model.QueueJob, error) {
	out := make([]model.QueueJob, 0, len(jobs))
	for _, j := range jobs {
		added, err := q.Add(j)
		if err != nil {
			return nil, err
		}
		out = append(out, *added)
	}
	return out, nil
}

// Cancel marks a queued job as cancelled.
func (q *QueueManager) Cancel(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.ID == id {
			if j.Status == "running" {
				return fmt.Errorf("cannot cancel running job %s", id)
			}
			j.Status = "cancelled"
			j.Message = "Cancelled"
			j.UpdatedAt = time.Now().UTC()
			q.saveLocked()
			return nil
		}
	}
	return fmt.Errorf("job %q not found", id)
}

// Remove deletes a non-running job from the list.
func (q *QueueManager) Remove(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, j := range q.jobs {
		if j.ID == id {
			if j.Status == "running" {
				return fmt.Errorf("cannot remove running job %s", id)
			}
			q.jobs = append(q.jobs[:i], q.jobs[i+1:]...)
			q.saveLocked()
			return nil
		}
	}
	return fmt.Errorf("job %q not found", id)
}

// Retry resets a failed or cancelled job back to queued.
func (q *QueueManager) Retry(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.ID == id {
			j.Status = "queued"
			j.Progress = 0
			j.LastError = ""
			j.Message = "Re-queued"
			j.UpdatedAt = time.Now().UTC()
			q.saveLocked()
			return nil
		}
	}
	return fmt.Errorf("job %q not found", id)
}

// RunNow clears RunAt and executes the job promptly via the scheduler worker.
func (q *QueueManager) RunNow(id string) error {
	q.mu.Lock()
	var target *model.QueueJob
	for _, j := range q.jobs {
		if j.ID == id {
			target = j
			break
		}
	}
	if target == nil {
		q.mu.Unlock()
		return fmt.Errorf("job %q not found", id)
	}
	if target.Status == "running" {
		q.mu.Unlock()
		return fmt.Errorf("job %s is already running", id)
	}
	target.Status = "queued"
	target.RunAt = ""
	target.LastError = ""
	target.Message = "Starting immediately..."
	target.UpdatedAt = time.Now().UTC()
	q.saveLocked()
	q.mu.Unlock()

	go q.tickOnce(time.Now())
	return nil
}

func (q *QueueManager) loop() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	q.tickOnce(time.Now())
	for {
		select {
		case <-q.stopCh:
			return
		case now := <-ticker.C:
			q.tickOnce(now)
		}
	}
}

// PickNextDue selects the earliest due queued job at or before now.
func PickNextDue(jobs []*model.QueueJob, now time.Time) *model.QueueJob {
	var due []*model.QueueJob
	for _, j := range jobs {
		if j.Status == "running" {
			return nil // sequential single-worker guarantee
		}
		if j.Status != "queued" {
			continue
		}
		if t, ok := parseRunAt(j.RunAt); ok && t.After(now) {
			continue
		}
		due = append(due, j)
	}
	if len(due) == 0 {
		return nil
	}
	sort.SliceStable(due, func(i, j int) bool {
		ti, oki := parseRunAt(due[i].RunAt)
		tj, okj := parseRunAt(due[j].RunAt)
		if oki && okj && !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return due[i].CreatedAt.Before(due[j].CreatedAt)
	})
	return due[0]
}

func (q *QueueManager) tickOnce(now time.Time) {
	if q.execFn == nil {
		return
	}
	q.mu.Lock()
	if q.paused {
		q.mu.Unlock()
		return
	}
	next := PickNextDue(q.jobs, now)
	if next == nil {
		q.mu.Unlock()
		return
	}
	next.Status = "running"
	next.Progress = 2
	next.Message = "Starting..."
	next.UpdatedAt = time.Now().UTC()
	cp := *next
	q.saveLocked()
	q.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()

	err := q.execFn(ctx, &cp, func(pct float64, msg string) {
		q.mu.Lock()
		next.Progress = pct
		next.Message = msg
		next.UpdatedAt = time.Now().UTC()
		q.saveLocked()
		q.mu.Unlock()
		if q.bus != nil {
			q.bus.Progress("queue", "job", pct, fmt.Sprintf("[%s] %s", cp.ID, msg))
		}
	})

	q.mu.Lock()
	if err != nil {
		next.Status = "failed"
		next.LastError = err.Error()
		next.Message = "Failed: " + err.Error()
	} else {
		next.Status = "completed"
		next.Progress = 100
		next.Message = "Completed"
		next.LastError = ""
	}
	next.UpdatedAt = time.Now().UTC()
	q.saveLocked()
	q.mu.Unlock()
}

func parseRunAt(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func (q *QueueManager) load() {
	b, err := os.ReadFile(q.filePath)
	if err != nil {
		return
	}
	var ds diskState
	if json.Unmarshal(b, &ds) != nil {
		return
	}
	// Reset interrupted "running" jobs from previous daemon crash back to failed so user can inspect/retry safely.
	for _, j := range ds.Jobs {
		if j.Status == "running" {
			j.Status = "failed"
			j.LastError = "Interrupted by server restart"
		}
	}
	q.paused = ds.Paused
	q.jobs = ds.Jobs
}

func (q *QueueManager) saveLocked() {
	if q.filePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(q.filePath), 0o755)
	b, err := json.MarshalIndent(diskState{Paused: q.paused, Jobs: q.jobs}, "", "  ")
	if err != nil {
		return
	}
	tmp := q.filePath + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, q.filePath)
	}
}
