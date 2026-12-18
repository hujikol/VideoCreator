package reference

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"videocreator/studio/internal/model"
)

const maxReferenceHistory = 100

func (p *Planner) historyPath() string {
	return filepath.Join(p.cfg.CacheDir, "reference_history.json")
}

// ListHistory loads all persisted reference analyses (newest first).
func (p *Planner) ListHistory() ([]model.ReferenceHistoryEntry, error) {
	p.histMu.Lock()
	defer p.histMu.Unlock()
	return p.readHistoryLocked()
}

// SaveHistoryEntry persists a newly analyzed reference track/video to disk.
func (p *Planner) SaveHistoryEntry(req model.ReferenceRequest, analysis model.ReferenceAnalysis) (model.ReferenceHistoryEntry, error) {
	p.histMu.Lock()
	defer p.histMu.Unlock()

	entries, _ := p.readHistoryLocked()
	srcInput := strings.TrimSpace(req.YouTubeURL)
	if srcInput == "" {
		srcInput = filepath.Base(strings.TrimSpace(req.FilePath))
	}
	srcType := strings.ToLower(strings.TrimSpace(req.SourceType))
	if srcType == "" {
		srcType = "file"
	}

	slug := model.Slugify(analysis.SourceTitle)
	entry := model.ReferenceHistoryEntry{
		ID:          fmt.Sprintf("%s_%d", slug, time.Now().UTC().UnixNano()),
		CreatedAt:   time.Now().UTC(),
		SourceType:  srcType,
		SourceInput: srcInput,
		MultiSample: req.MultiSample,
		SampleCount: req.SampleCount,
		SampleSec:   req.SampleSec,
		Temperature: req.Temperature,
		Analysis:    analysis,
	}

	out := make([]model.ReferenceHistoryEntry, 0, len(entries)+1)
	out = append(out, entry)
	out = append(out, entries...)
	if len(out) > maxReferenceHistory {
		out = out[:maxReferenceHistory]
	}
	if err := p.writeHistoryLocked(out); err != nil {
		return model.ReferenceHistoryEntry{}, err
	}
	return entry, nil
}

// DeleteHistoryEntry removes one saved reference analysis by ID and persists the updated list.
func (p *Planner) DeleteHistoryEntry(id string) ([]model.ReferenceHistoryEntry, error) {
	p.histMu.Lock()
	defer p.histMu.Unlock()

	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("history id is required")
	}
	entries, err := p.readHistoryLocked()
	if err != nil {
		return nil, err
	}
	out := make([]model.ReferenceHistoryEntry, 0, len(entries))
	found := false
	for _, e := range entries {
		if e.ID == id {
			found = true
			continue
		}
		out = append(out, e)
	}
	if !found {
		return nil, fmt.Errorf("history entry %q not found", id)
	}
	if err := p.writeHistoryLocked(out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Planner) readHistoryLocked() ([]model.ReferenceHistoryEntry, error) {
	b, err := os.ReadFile(p.historyPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []model.ReferenceHistoryEntry{}, nil
		}
		return nil, err
	}
	var entries []model.ReferenceHistoryEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, err
	}
	if entries == nil {
		entries = []model.ReferenceHistoryEntry{}
	}
	return entries, nil
}

func (p *Planner) writeHistoryLocked(entries []model.ReferenceHistoryEntry) error {
	target := p.historyPath()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
