package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/audio"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/drive"
	"videocreator/studio/internal/imagery"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/reference"
	"videocreator/studio/internal/rodstudio"
	"videocreator/studio/internal/scheduler"
	"videocreator/studio/internal/synth"
	"videocreator/studio/internal/video"
	"videocreator/studio/internal/youtube"
)

// PresetOption describes one calibrated Local ABC Synthesizer mastering preset.
type PresetOption struct {
	ID          string                   `json:"id"`
	Label       string                   `json:"label"`
	Description string                   `json:"description"`
	Settings    model.GenerationSettings `json:"settings"`
}

// GenerateAlbumRequest configures batch ABC composition and local SFZ/FluidSynth album rendering.
type GenerateAlbumRequest struct {
	Plan          model.AlbumPlan           `json:"plan"`
	ModelID       string                    `json:"model_id,omitempty"`
	AutoStopGPU   bool                      `json:"auto_stop_gpu,omitempty"`
	ContinueAlbum bool                      `json:"continue_album,omitempty"`
	Settings      *model.GenerationSettings `json:"settings,omitempty"`
}

// ScratchpadRenderRequest configures rendering raw ABC 2.1 in Tab 1 (with optional project save).
type ScratchpadRenderRequest struct {
	ABC            string   `json:"abc"`
	Title          string   `json:"title,omitempty"`
	Preset         string   `json:"preset,omitempty"`
	Seed           int      `json:"seed,omitempty"`
	ReverbWet      *float64 `json:"reverb_wet,omitempty"`
	RoomSize       *float64 `json:"room_size,omitempty"`
	WarmthDB       *float64 `json:"warmth_db,omitempty"`
	MinDurationSec float64  `json:"min_duration_sec,omitempty"`
	SaveToAlbum    string   `json:"save_to_album,omitempty"`
}

// YouTubeToABCRequest configures transcribing a YouTube video or local audio/video file into expressive MIDI + ABC 2.1.
type YouTubeToABCRequest struct {
	SourceType     string  `json:"source_type,omitempty"` // "youtube" | "file" (auto-detected)
	YouTubeURL     string  `json:"youtube_url,omitempty"`
	FilePath       string  `json:"file_path,omitempty"`
	Mode           string  `json:"mode,omitempty"` // "accurate" | "fast"
	Title          string  `json:"title,omitempty"`
	CustomPrompt   string  `json:"custom_prompt,omitempty"`
	StartSec       float64 `json:"start_sec,omitempty"`
	DurationSec    float64 `json:"duration_sec,omitempty"` // 0 = full song (up to 6 min)
	Preset         string  `json:"preset,omitempty"`
	Seed           int     `json:"seed,omitempty"`
	ForceRecompute bool    `json:"force_recompute,omitempty"`
	SaveToAlbum    string  `json:"save_to_album,omitempty"`
}

// RearrangeSongRequest configures altering mood/instruments/arrangement of an ABC song and rendering locally.
type RearrangeSongRequest struct {
	reference.RearrangeRequest
	Seed        int    `json:"seed,omitempty"`
	SaveToAlbum string `json:"save_to_album,omitempty"`
}

// GenerateABCSongRequest configures composing a brand-new multi-voice ABC 2.1 song from a custom prompt.
type GenerateABCSongRequest struct {
	reference.GenerateABCRequest
	Seed        int    `json:"seed,omitempty"`
	SaveToAlbum string `json:"save_to_album,omitempty"`
}

// RefineABCSongRequest configures iteratively refining/editing an existing ABC 2.1 score from a prompt.
type RefineABCSongRequest struct {
	reference.RefineABCRequest
	Render      *bool  `json:"render,omitempty"` // nil/true = render via local synth; false = ABC-only edit
	Seed        int    `json:"seed,omitempty"`
	SaveToAlbum string `json:"save_to_album,omitempty"`
	ScoreID     string `json:"score_id,omitempty"`
}

// SaveABCScoreRequest persists an ABC 2.1 score (with revision history) into a project folder.
type SaveABCScoreRequest struct {
	ID               string   `json:"id,omitempty"`
	AlbumName        string   `json:"album_name,omitempty"`
	Title            string   `json:"title,omitempty"`
	ABC              string   `json:"abc"`
	Prompt           string   `json:"prompt,omitempty"`
	ArrangementStyle string   `json:"arrangement_style,omitempty"`
	Richness         string   `json:"richness,omitempty"`
	Instruments      []string `json:"instruments,omitempty"`
	BPM              int      `json:"bpm,omitempty"`
	Key              string   `json:"key,omitempty"`
	Meter            string   `json:"meter,omitempty"`
	MasteringPreset  string   `json:"mastering_preset,omitempty"`
	MinDurationSec   float64  `json:"min_duration_sec,omitempty"`
	LinkedTrackFile  string   `json:"linked_track_file,omitempty"`
	SynthJobID       string   `json:"synth_job_id,omitempty"`
	RevisionNote     string   `json:"revision_note,omitempty"`
}

// YouTubeABCResponse bundles the Gemini ABC composition details alongside the rendered Synth Job.
type YouTubeABCResponse struct {
	OK          bool                             `json:"ok"`
	Composition *reference.ABCCompositionResult  `json:"composition"`
	Job         *synth.JobState                  `json:"job"`
	SavedSlug   string                           `json:"saved_slug,omitempty"`
	SavedFile   string                           `json:"saved_file,omitempty"`
}

// PrepareRequest configures local audio mastering, mood/preset-aware image sourcing, and SEO prep.
type PrepareRequest struct {
	TargetMinutes     int     `json:"target_minutes"`
	CrossfadeSec      float64 `json:"crossfade_sec"`
	ChannelBrandName  string  `json:"channel_brand_name"`
	ShowSpectrum      bool    `json:"show_spectrum"`
	MasteringPolish   *bool   `json:"mastering_polish,omitempty"`
	ChannelStyleID    string  `json:"channel_style_id"`
	SEOPresetID       string  `json:"seo_preset_id,omitempty"`
	ThumbnailPresetID string  `json:"thumbnail_preset_id,omitempty"`
	ThumbnailPrompt   string  `json:"thumbnail_prompt,omitempty"`
	ArtworkSearchMode string  `json:"artwork_search_mode,omitempty"`
	ReferenceImageURL string  `json:"reference_image_url,omitempty"`
	VideoImageMode    string  `json:"video_image_mode,omitempty"`
	VideoImageID      string  `json:"video_image_id,omitempty"`
}

// RegenerateRequest configures regenerating one specific Tab 3 section or artwork search mode.
type RegenerateRequest struct {
	Section           string   `json:"section"`
	ChannelStyleID    string   `json:"channel_style_id,omitempty"`
	SEOPresetID       string   `json:"seo_preset_id,omitempty"`
	ThumbnailPresetID string   `json:"thumbnail_preset_id,omitempty"`
	ArtworkSearchMode string   `json:"artwork_search_mode,omitempty"`
	ReferenceImageURL string   `json:"reference_image_url,omitempty"`
	AvoidTitles       []string `json:"avoid_titles,omitempty"`
	AvoidHeadlines    []string `json:"avoid_headlines,omitempty"`
	SelectedTitle     string   `json:"selected_title,omitempty"`
	ThumbnailHeadline string   `json:"thumbnail_headline,omitempty"`
	ThumbnailSubtitle string   `json:"thumbnail_subtitle,omitempty"`
	ThumbnailPrompt   string   `json:"thumbnail_prompt,omitempty"`
	VariationSeed     int      `json:"variation_seed,omitempty"`
}

// RerollTrackRequest configures single-track regeneration on Colab during Audition review.
type RerollTrackRequest struct {
	Filename string               `json:"filename"`
	Spec     model.AlbumTrackSpec `json:"spec"`
	Seed     *int                 `json:"seed,omitempty"`
	Takes    int                  `json:"takes,omitempty"`
}

// ThumbnailPreviewRequest configures Dynamic AI thumbnail prompt drafting & rendering.
type ThumbnailPreviewRequest struct {
	Headline          string `json:"headline"`
	Subtitle          string `json:"subtitle"`
	Prompt            string `json:"prompt,omitempty"`
	ChannelStyleID    string `json:"channel_style_id,omitempty"`
	SEOPresetID       string `json:"seo_preset_id,omitempty"`
	ThumbnailPresetID string `json:"thumbnail_preset_id,omitempty"`
	SelectedTitle     string `json:"selected_title,omitempty"`
}

// CandidateFolderItem describes one image file stored in outputs/<slug>/candidates/.
type CandidateFolderItem struct {
	Filename     string    `json:"filename"`
	CandidateID  string    `json:"candidate_id"`
	Provider     string    `json:"provider"`
	PreviewURL   string    `json:"preview_url"`
	Photographer string    `json:"photographer,omitempty"`
	Attribution  string    `json:"attribution,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	Score        float64   `json:"score,omitempty"`
	SizeBytes    int64     `json:"size_bytes"`
	ModifiedAt   time.Time `json:"modified_at"`
	InPool       bool      `json:"in_pool"`
	IsThumbnail  bool      `json:"is_thumbnail"`
	IsVideoBG    bool      `json:"is_video_bg"`
}

// CandidateFolderList returns all image files discovered inside a project's candidates/ directory.
type CandidateFolderList struct {
	Folder string                `json:"folder"`
	Count  int                   `json:"count"`
	Items  []CandidateFolderItem `json:"items"`
}

// DriveProjectItem merges PC Google Drive OAuth projects and optional local Drive-for-Desktop projects.
type DriveProjectItem struct {
	Name       string   `json:"name"`
	Source     string   `json:"source"` // google_drive | local_drive
	RelPath    string   `json:"rel_path"`
	FolderID   string   `json:"folder_id,omitempty"`
	TrackCount int      `json:"track_count"`
	TotalMB    float64  `json:"total_mb"`
	Files      []string `json:"files"`
}

type activeProjectTask struct {
	id     uint64
	step   string
	cancel context.CancelFunc
	done   chan struct{}
}

// Orchestrator coordinates local ABC synthesis, post-production, Drive sync, channel learning, and scheduled batch publishing.
type Orchestrator struct {
	Cfg         *config.Config
	Bus         *logbus.Bus
	Agy         *agy.Client
	Synth       *synth.Manager
	SynthClient *synth.Client
	Drive       *drive.Client
	RefPlan     *reference.Planner
	Sourcer     *imagery.Sourcer
	YT          *youtube.Client
	Rod         *rodstudio.Automator
	Queue       *scheduler.QueueManager

	mu             sync.Mutex
	activeOp       string
	ops            map[string]model.OperationStatus
	activeTasks    map[string]*activeProjectTask
	nextTaskID     uint64
	pollInterval   time.Duration
	latestAnalysis *model.ReferenceAnalysis
}

// NewOrchestrator constructs all subsystem clients cleanly (call StartScheduler in daemon mode).
func NewOrchestrator(cfg *config.Config, bus *logbus.Bus) *Orchestrator {
	agyClient := agy.New(cfg.AgyBin, cfg.AgyModel)
	synthClient := synth.NewClient(cfg.SynthURL)
	synthMgr := synth.NewManager(cfg, bus, synthClient)
	driveClient := drive.NewClient(cfg, bus)
	o := &Orchestrator{
		Cfg:         cfg,
		Bus:         bus,
		Agy:         agyClient,
		Synth:       synthMgr,
		SynthClient: synthClient,
		Drive:       driveClient,
		RefPlan:     reference.NewPlanner(cfg, bus, agyClient),
		Sourcer:     imagery.NewSourcer(cfg, bus, agyClient),
		YT:          youtube.NewClient(cfg, bus),
		Rod:         rodstudio.NewAutomator(cfg, bus),
		ops:         map[string]model.OperationStatus{},
		activeTasks: map[string]*activeProjectTask{},
	}
	o.RefPlan.SetSynthClient(synthClient)
	o.Queue = scheduler.NewQueueManager(filepath.Join(cfg.CacheDir, "schedule_queue.json"), bus, nil)
	return o
}

// StartScheduler enables background dispatching for scheduled multi-album & YouTube jobs.
func (o *Orchestrator) StartScheduler() {
	if o.Queue != nil {
		o.Queue.Stop()
	}
	o.Queue = scheduler.NewQueueManager(filepath.Join(o.Cfg.CacheDir, "schedule_queue.json"), o.Bus, o.runQueueJob)
}

// LatestAnalysis returns the most recent completed reference analysis (used by async Analyze).
func (o *Orchestrator) LatestAnalysis() *model.ReferenceAnalysis {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.latestAnalysis == nil {
		return nil
	}
	cp := *o.latestAnalysis
	return &cp
}

// AnalyzeReferenceAuto runs local FFmpeg slice extraction + Gemini audio listening (0 Colab credits)
// and caches the resulting MusicCoCa descriptors and MoodProfile.
func (o *Orchestrator) AnalyzeReferenceAuto(ctx context.Context, req model.ReferenceRequest) (*model.ReferenceAnalysis, error) {
	o.SetOp("step_a", "running", 8, "Preparing local DSP analyzer & extracting audio slices...", "")
	if o.Synth != nil {
		sCtx, sCancel := context.WithTimeout(ctx, 12*time.Second)
		_ = o.Synth.EnsureRunning(sCtx)
		sCancel()
	}
	res, err := o.RefPlan.AnalyzeReferenceWithProgress(ctx, req, func(pct float64, msg string) {
		o.SetOp("step_a", "running", pct, msg, "")
	})
	if err != nil {
		o.SetOp("step_a", "error", 0, "", err.Error())
		return nil, err
	}
	o.mu.Lock()
	cp := *res
	o.latestAnalysis = &cp
	o.mu.Unlock()
	o.SetOp("step_a", "done", 100, fmt.Sprintf("Analyzed %d slice(s) locally: ~%d BPM, %s (0 Colab credits)", len(res.Samples), res.MedianBPM, res.DominantKey), "")
	return res, nil
}

// SetOp updates live per-step operation status for UI progress bars & button feedback.
func (o *Orchestrator) SetOp(step, state string, progress float64, message, errMsg string) {
	o.SetOpScoped(step, "", state, progress, step, message, errMsg)
}

// SetOpScoped updates live per-step operation status scoped to an optional project slug.
func (o *Orchestrator) SetOpScoped(step, slug, state string, progress float64, stage, message, errMsg string) {
	if stage == "" {
		stage = step
	}
	o.mu.Lock()
	o.ops[step] = model.OperationStatus{
		Step:      step,
		Slug:      slug,
		State:     state,
		Progress:  progress,
		Message:   message,
		Error:     errMsg,
		UpdatedAt: time.Now().UTC(),
	}
	o.mu.Unlock()
	if errMsg != "" {
		o.Bus.Errorf("op:"+step, "%s", errMsg)
	} else if message != "" {
		o.Bus.Emit(logbus.Event{
			Level:    "progress",
			Source:   "op:" + step,
			Stage:    stage,
			Progress: progress,
			Message:  message,
		})
	}
}

// ResetOp clears a step's operation status back to idle when resetting a project session.
func (o *Orchestrator) ResetOp(step, slug string) {
	o.mu.Lock()
	cur, ok := o.ops[step]
	if ok && (cur.Slug == "" || slug == "" || cur.Slug == slug) {
		o.ops[step] = model.OperationStatus{
			Step:      step,
			Slug:      slug,
			State:     "idle",
			Progress:  0,
			UpdatedAt: time.Now().UTC(),
		}
	}
	o.mu.Unlock()
	o.Bus.Emit(logbus.Event{
		Level:    "progress",
		Source:   "op:" + step,
		Stage:    "reset",
		Progress: 0,
	})
}

// BeginProjectTask registers an exclusive cancellable task for a project slug.
func (o *Orchestrator) BeginProjectTask(parent context.Context, slug, step string) (context.Context, func(), error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.activeTasks == nil {
		o.activeTasks = map[string]*activeProjectTask{}
	}
	if existing, ok := o.activeTasks[slug]; ok {
		return nil, nil, fmt.Errorf("project %q already has %s running", slug, existing.step)
	}
	taskCtx, cancel := context.WithCancel(parent)
	o.nextTaskID++
	id := o.nextTaskID
	task := &activeProjectTask{
		id:     id,
		step:   step,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	o.activeTasks[slug] = task
	finish := func() {
		cancel()
		o.mu.Lock()
		if cur, ok := o.activeTasks[slug]; ok && cur.id == id {
			delete(o.activeTasks, slug)
		}
		o.mu.Unlock()
		close(task.done)
	}
	return taskCtx, finish, nil
}

// CancelProjectTask cancels an active project task (if any) and waits briefly for cleanup so file locks release.
func (o *Orchestrator) CancelProjectTask(slug string) bool {
	o.mu.Lock()
	task, ok := o.activeTasks[slug]
	o.mu.Unlock()
	if !ok {
		return false
	}
	task.cancel()
	select {
	case <-task.done:
	case <-time.After(3 * time.Second):
	}
	return true
}

// ActiveProjectStep returns the currently running step key for slug, or empty string if idle.
func (o *Orchestrator) ActiveProjectStep(slug string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if task, ok := o.activeTasks[slug]; ok {
		return task.step
	}
	return ""
}

// Operations returns a snapshot of all tracked UI step statuses.
func (o *Orchestrator) Operations() map[string]model.OperationStatus {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make(map[string]model.OperationStatus, len(o.ops))
	for k, v := range o.ops {
		out[k] = v
	}
	return out
}

// Presets returns calibrated Local ABC Synthesizer mastering presets.
func (o *Orchestrator) Presets() []PresetOption {
	makePreset := func(id string, revWet, roomSize, warmthDB float64, qGate bool) model.GenerationSettings {
		return model.GenerationSettings{
			Preset:          id,
			MasteringPreset: id,
			ReverbWet:       floatPtr(revWet),
			RoomSize:        floatPtr(roomSize),
			WarmthDB:        floatPtr(warmthDB),
			MaxABCRetries:   2,
			DurationMode:    "exact",
			AudioFormat:     "wav",
			Seed:            42,
			QualityGate:     boolPtr(qGate),
		}
	}

	return []PresetOption{
		{
			ID:          "jazz_club",
			Label:       "Jazz Club (Warm Room)",
			Description: "Warm intimate jazz club: 34 Hz HPF, low warmth, 5.8 kHz tape roll-off, glue compression, medium room reverb.",
			Settings:    makePreset("jazz_club", 0.26, 0.52, -3.0, true),
		},
		{
			ID:          "cinematic_hall",
			Label:       "Cinematic Hall (Lush Reverb)",
			Description: "Lush orchestral hall: wide ambient reverb tail, gentle air smoothing, balanced dynamics.",
			Settings:    makePreset("cinematic_hall", 0.35, 0.80, -1.8, true),
		},
		{
			ID:          "intimate_room",
			Label:       "Intimate Room (Acoustic Trio)",
			Description: "Close chamber / acoustic trio: tight warm room ambience and natural transients.",
			Settings:    makePreset("intimate_room", 0.18, 0.35, -2.8, true),
		},
		{
			ID:          "lofi_tape",
			Label:       "Lo-Fi Tape (Vintage Warmth)",
			Description: "Vintage cassette/tape saturation with 4.2 kHz dark low-pass and dusty room tone.",
			Settings:    makePreset("lofi_tape", 0.22, 0.45, -3.5, true),
		},
		{
			ID:          "dry",
			Label:       "Dry (Limiter Only)",
			Description: "Transparent dry master bus with -1.0 dBFS safety limiter only.",
			Settings:    makePreset("dry", 0.0, 0.20, 0.0, true),
		},
	}
}

func intPtr(v int) *int       { return &v }
func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool    { return &v }

// ListProjects scans projects/ (folders and direct single audio files) plus linked album-track projects in outputs/.
func (o *Orchestrator) ListProjects(ctx context.Context) ([]*model.ProjectState, error) {
	entries, err := os.ReadDir(o.Cfg.ProjectsDir)
	if err != nil {
		return nil, err
	}
	var out []*model.ProjectState
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			if e.Name() == "_unsorted" {
				trs, _ := audio.ScanTracks(ctx, o.Cfg, filepath.Join(o.Cfg.ProjectsDir, e.Name()))
				if len(trs) == 0 {
					continue
				}
			}
			st, gErr := o.GetProject(ctx, model.Slugify(e.Name()))
			if gErr == nil && !seen[st.Slug] {
				seen[st.Slug] = true
				out = append(out, st)
			}
			continue
		}
		if audio.IsAudioExt(e.Name()) {
			stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			slug := model.Slugify(stem)
			if seen[slug] {
				continue
			}
			st, gErr := o.GetProject(ctx, slug)
			if gErr == nil && !seen[st.Slug] {
				seen[st.Slug] = true
				out = append(out, st)
			}
		}
	}

	// Include linked single-track projects created from parent album folders (nested under outputs/<album>/tracks/ first, then legacy flat).
	if outEntries, oErr := os.ReadDir(o.Cfg.OutputsDir); oErr == nil {
		for _, oe := range outEntries {
			if !oe.IsDir() || strings.HasPrefix(oe.Name(), "_") {
				continue
			}
			tracksDir := filepath.Join(o.Cfg.OutputsDir, oe.Name(), "tracks")
			if trackEntries, tErr := os.ReadDir(tracksDir); tErr == nil {
				for _, te := range trackEntries {
					if !te.IsDir() || strings.HasPrefix(te.Name(), "_") {
						continue
					}
					loaded, lErr := model.LoadProjectState(filepath.Join(tracksDir, te.Name()))
					if lErr != nil || loaded.SourceTrackPath == "" || loaded.ParentProjectSlug == "" || seen[loaded.Slug] {
						continue
					}
					if info, sErr := os.Stat(loaded.SourceTrackPath); sErr != nil || info.IsDir() {
						continue
					}
					st, gErr := o.GetProject(ctx, loaded.Slug)
					if gErr == nil && !seen[st.Slug] {
						seen[st.Slug] = true
						out = append(out, st)
					}
				}
			}
		}
		for _, oe := range outEntries {
			if !oe.IsDir() || strings.HasPrefix(oe.Name(), "_") {
				continue
			}
			if seen[oe.Name()] {
				continue
			}
			loaded, lErr := model.LoadProjectState(filepath.Join(o.Cfg.OutputsDir, oe.Name()))
			if lErr != nil || loaded.SourceTrackPath == "" || loaded.ParentProjectSlug == "" || seen[loaded.Slug] {
				continue
			}
			if info, sErr := os.Stat(loaded.SourceTrackPath); sErr != nil || info.IsDir() {
				continue
			}
			st, gErr := o.GetProject(ctx, loaded.Slug)
			if gErr == nil && !seen[st.Slug] {
				seen[st.Slug] = true
				out = append(out, st)
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (o *Orchestrator) findLinkedSingleTrack(targetSlug string) (*model.ProjectState, string, bool) {
	if outEntries, err := os.ReadDir(o.Cfg.OutputsDir); err == nil {
		for _, oe := range outEntries {
			if !oe.IsDir() || strings.HasPrefix(oe.Name(), "_") {
				continue
			}
			tracksDir := filepath.Join(o.Cfg.OutputsDir, oe.Name(), "tracks")
			trackEntries, tErr := os.ReadDir(tracksDir)
			if tErr != nil {
				continue
			}
			for _, te := range trackEntries {
				if !te.IsDir() || strings.HasPrefix(te.Name(), "_") {
					continue
				}
				trackDir := filepath.Join(tracksDir, te.Name())
				loaded, lErr := model.LoadProjectState(trackDir)
				if lErr != nil || loaded.SourceTrackPath == "" || loaded.ParentProjectSlug == "" {
					continue
				}
				if loaded.Slug != targetSlug && model.Slugify(loaded.Slug) != targetSlug {
					continue
				}
				if info, sErr := os.Stat(loaded.SourceTrackPath); sErr == nil && !info.IsDir() {
					return loaded, trackDir, true
				}
			}
		}
	}
	legacyDir := filepath.Join(o.Cfg.OutputsDir, targetSlug)
	if loaded, lErr := model.LoadProjectState(legacyDir); lErr == nil && loaded.SourceTrackPath != "" {
		if info, sErr := os.Stat(loaded.SourceTrackPath); sErr == nil && !info.IsDir() {
			return loaded, legacyDir, true
		}
	}
	return nil, "", false
}

// GetProject loads or initializes a project matching a projects/ folder, a loose audio file in projects/,
// or a linked single-track project under outputs/<album>/tracks/ (or legacy flat outputs/).
func (o *Orchestrator) GetProject(ctx context.Context, slugOrName string) (*model.ProjectState, error) {
	targetSlug := model.Slugify(slugOrName)
	entries, err := os.ReadDir(o.Cfg.ProjectsDir)
	if err != nil {
		return nil, err
	}
	var projDir, projName, sourceTrackPath, parentSlug, customSlug, customOutDir string
	for _, e := range entries {
		if e.IsDir() && (model.Slugify(e.Name()) == targetSlug || strings.EqualFold(e.Name(), slugOrName)) {
			projName = e.Name()
			projDir = filepath.Join(o.Cfg.ProjectsDir, projName)
			break
		}
	}
	if projDir == "" {
		for _, e := range entries {
			if e.IsDir() || !audio.IsAudioExt(e.Name()) {
				continue
			}
			stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if model.Slugify(stem) == targetSlug || strings.EqualFold(stem, slugOrName) || strings.EqualFold(e.Name(), slugOrName) {
				projName = stem
				projDir = o.Cfg.ProjectsDir
				sourceTrackPath = filepath.Join(o.Cfg.ProjectsDir, e.Name())
				break
			}
		}
	}
	if projDir == "" {
		if loaded, foundOutDir, ok := o.findLinkedSingleTrack(targetSlug); ok {
			projName = loaded.Name
			projDir = loaded.ProjectDir
			if projDir == "" {
				projDir = filepath.Dir(loaded.SourceTrackPath)
			}
			sourceTrackPath = loaded.SourceTrackPath
			parentSlug = loaded.ParentProjectSlug
			customSlug = loaded.Slug
			customOutDir = foundOutDir
		}
	}
	if projDir == "" {
		return nil, fmt.Errorf("project %q not found in %s", slugOrName, o.Cfg.ProjectsDir)
	}

	slug := customSlug
	if slug == "" {
		slug = model.Slugify(projName)
	}
	outDir := customOutDir
	if outDir == "" {
		outDir = filepath.Join(o.Cfg.OutputsDir, slug)
	}
	isNew := false
	st, err := model.LoadProjectState(outDir)
	if err != nil {
		isNew = true
		st = &model.ProjectState{
			Name:              projName,
			Slug:              slug,
			ProjectDir:        projDir,
			OutputDir:         outDir,
			SourceTrackPath:   sourceTrackPath,
			ParentProjectSlug: parentSlug,
			Status:            "discovered",
			PublishConfig: model.PublishConfig{
				TargetMinutes:    60,
				CrossfadeSec:     5.0,
				ChannelBrandName: o.Cfg.ChannelBrandName,
				PrivacyStatus:    "private",
				AIDisclosure:     true,
			},
		}
	}
	st.Name = projName
	st.Slug = slug
	st.ProjectDir = projDir
	st.OutputDir = outDir
	if sourceTrackPath != "" {
		st.SourceTrackPath = sourceTrackPath
	}
	if parentSlug != "" {
		st.ParentProjectSlug = parentSlug
	}
	if st.PublishConfig.ChannelBrandName == "" {
		st.PublishConfig.ChannelBrandName = o.Cfg.ChannelBrandName
	}
	if st.PublishConfig.PrivacyStatus == "" {
		st.PublishConfig.PrivacyStatus = "private"
	}

	if st.SourceTrackPath != "" {
		cleanBase := projName
		if st.ParentProjectSlug != "" {
			cleanBase = filepath.Base(projDir)
		}
		if tr, tErr := audio.ScanSingleTrack(ctx, o.Cfg, st.SourceTrackPath, cleanBase); tErr == nil {
			st.Tracks = []model.Track{tr}
		}
	} else {
		tracks, tErr := audio.ScanTracks(ctx, o.Cfg, projDir)
		if tErr == nil {
			st.Tracks = tracks
		}
	}

	if st.SourceTrackPath != "" {
		if isNew {
			st.PublishConfig.TargetMinutes = 0
			st.PublishConfig.CrossfadeSec = 0
		}
	} else if isNew && len(st.Tracks) == 1 && st.Tracks[0].Duration < 600 {
		// Default single short audio track to 1-track video format (natural length, no crossfade loop).
		st.PublishConfig.TargetMinutes = 0
		st.PublishConfig.CrossfadeSec = 0
	} else if st.PublishConfig.CrossfadeSec < 0 || (isNew && st.PublishConfig.CrossfadeSec == 0 && len(st.Tracks) > 1) {
		st.PublishConfig.CrossfadeSec = 5.0
	}
	if mf, mErr := model.LoadGenerationManifest(outDir); mErr == nil && mf != nil {
		for i := range mf.Tracks {
			mf.Tracks[i].AudioURL = projectAudioURL(st.Slug, mf.Tracks[i].Filename)
		}
		st.Manifest = mf
	}
	st.SavedABCScores = o.loadMergedProjectABCScores(projDir, outDir, st.Manifest)
	normalizeProjectPresets(st)
	o.refreshProjectRuntimeStatus(st)
	_ = model.SaveProjectState(st)
	return st, nil
}

// SyncProjectPresetsFromPublishConfig keeps top-level preset fields synchronized with st.PublishConfig.
func SyncProjectPresetsFromPublishConfig(st *model.ProjectState) {
	if st == nil {
		return
	}
	st.ChannelStyleID = strings.TrimSpace(st.PublishConfig.ChannelStyleID)
	st.PublishConfig.ChannelStyleID = st.ChannelStyleID
	st.SEOPresetID = strings.TrimSpace(st.PublishConfig.SEOPresetID)
	st.PublishConfig.SEOPresetID = st.SEOPresetID
	st.ThumbnailPresetID = strings.TrimSpace(st.PublishConfig.ThumbnailPresetID)
	st.PublishConfig.ThumbnailPresetID = st.ThumbnailPresetID
}

func normalizeProjectPresets(st *model.ProjectState) {
	if st == nil {
		return
	}
	syncField := func(top *string, pub *string) {
		t := strings.TrimSpace(*top)
		p := strings.TrimSpace(*pub)
		if t == "" && p != "" {
			t = p
		} else if p == "" && t != "" {
			p = t
		}
		*top = t
		*pub = p
	}
	syncField(&st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
	syncField(&st.SEOPresetID, &st.PublishConfig.SEOPresetID)
	syncField(&st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
}

func applyPresetSelection(rawReq string, top *string, pub *string) string {
	val := strings.TrimSpace(rawReq)
	switch val {
	case "__default__":
		*top = ""
		*pub = ""
	case "":
		t := strings.TrimSpace(*top)
		p := strings.TrimSpace(*pub)
		if t == "" && p != "" {
			t = p
		}
		*top = t
		*pub = t
	default:
		*top = val
		*pub = val
	}
	return *top
}

func projectAudioURL(slug, filename string) string {
	return fmt.Sprintf("/projects-audio/%s/%s", url.PathEscape(slug), url.PathEscape(filepath.Base(filename)))
}

func (o *Orchestrator) outputURL(st *model.ProjectState, parts ...string) string {
	outputsRoot := ""
	if o != nil && o.Cfg != nil {
		outputsRoot = o.Cfg.OutputsDir
	}
	prefix := imagery.OutputURLPrefix(outputsRoot, st.OutputDir, st.Slug)
	cleanParts := make([]string, 0, len(parts)+2)
	cleanParts = append(cleanParts, "outputs", prefix)
	for _, p := range parts {
		p = strings.Trim(filepath.ToSlash(strings.TrimSpace(p)), "/")
		if p != "" {
			cleanParts = append(cleanParts, p)
		}
	}
	return "/" + strings.Join(cleanParts, "/")
}

func singleTrackOutputDir(outputsDir, parentSlug, title, filename string) string {
	trackSlug := model.Slugify(title)
	if trackSlug == "" || trackSlug == "project" {
		trackSlug = model.Slugify(strings.TrimSuffix(filename, filepath.Ext(filename)))
	}
	return filepath.Join(outputsDir, parentSlug, "tracks", trackSlug)
}

func (o *Orchestrator) refreshProjectRuntimeStatus(st *model.ProjectState) {
	if st == nil {
		return
	}
	o.refreshVideoStatus(st)

	finalCandidate := filepath.Join(st.OutputDir, st.Slug+"_final.mp4")
	partCandidate := video.PartialVideoPath(finalCandidate)
	hasPartial := false
	if _, err := os.Stat(partCandidate); err == nil {
		hasPartial = true
	} else if info, err := os.Stat(finalCandidate); err == nil && info.Size() == 0 {
		hasPartial = true
	}
	st.HasPartialVideo = hasPartial
	st.ActiveStep = o.ActiveProjectStep(st.Slug)

	if st.ActiveStep == "" && (st.Status == "preparing" || st.Status == "rendering" || st.Status == "publishing") {
		st.SessionInterrupted = true
		st.InterruptedStage = st.Status
	} else if st.ActiveStep == "" && st.HasPartialVideo {
		st.SessionInterrupted = true
		st.InterruptedStage = "rendering"
	} else {
		st.SessionInterrupted = false
		st.InterruptedStage = ""
	}
}

// ResetProjectSession cancels any running task for slug and resets either render artifacts ("render") or the entire output session ("all") back to 0.
func (o *Orchestrator) ResetProjectSession(ctx context.Context, slug, scope string) (*model.ProjectState, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "render"
	}
	if scope != "render" && scope != "all" {
		return nil, fmt.Errorf("invalid reset scope %q (expected render or all)", scope)
	}

	o.CancelProjectTask(slug)

	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}

	if scope == "render" {
		finalCandidate := filepath.Join(st.OutputDir, st.Slug+"_final.mp4")
		_ = os.Remove(finalCandidate)
		_ = os.Remove(video.PartialVideoPath(finalCandidate))
		if st.VideoPath != "" {
			cleanOut := filepath.Clean(st.OutputDir)
			cleanVid := filepath.Clean(st.VideoPath)
			if strings.HasPrefix(cleanVid, cleanOut+string(filepath.Separator)) {
				_ = os.Remove(cleanVid)
				_ = os.Remove(video.PartialVideoPath(cleanVid))
			}
		}
		_ = os.RemoveAll(filepath.Join(st.OutputDir, "slides"))
		_ = os.Remove(filepath.Join(st.OutputDir, "slides.txt"))
		_ = os.Remove(filepath.Join(st.OutputDir, "channel_brand.png"))

		st.VideoPath = ""
		st.VideoReady = false
		st.VideoSizeMB = 0
		st.VideoPreviewURL = ""
		st.ChannelBrandPNG = ""
		st.LastError = ""
		st.FailedStage = ""
		st.SessionInterrupted = false
		st.InterruptedStage = ""
		st.HasPartialVideo = false
		if st.MasterAudioPath != "" {
			st.Status = "draft_ready"
		} else {
			st.Status = "discovered"
		}
		if err := model.SaveProjectState(st); err != nil {
			return nil, err
		}
		o.ResetOp("tab3_render", st.Slug)
		o.ResetOp("tab3_publish", st.Slug)
		o.Bus.Infof("pipeline", "Reset render artifacts for %q — ready to start from 0%%.", st.Name)
		return o.GetProject(ctx, slug)
	}

	// scope == "all": reset the project's outputs directory while preserving source tracks (and child tracks/ on parent albums).
	preserveSrc := st.SourceTrackPath
	preserveParent := st.ParentProjectSlug
	preserveProjDir := st.ProjectDir
	preserveName := st.Name
	preserveSlug := st.Slug
	cleanOutputsRoot := filepath.Clean(o.Cfg.OutputsDir)
	cleanProjOut := filepath.Clean(st.OutputDir)
	if cleanProjOut != cleanOutputsRoot && strings.HasPrefix(cleanProjOut, cleanOutputsRoot+string(filepath.Separator)) {
		if preserveParent == "" {
			if entries, rErr := os.ReadDir(cleanProjOut); rErr == nil {
				for _, entry := range entries {
					if entry.Name() == "tracks" {
						continue
					}
					if err := os.RemoveAll(filepath.Join(cleanProjOut, entry.Name())); err != nil {
						return nil, fmt.Errorf("reset project outputs: %w", err)
					}
				}
			}
		} else {
			if err := os.RemoveAll(cleanProjOut); err != nil {
				return nil, fmt.Errorf("reset project outputs: %w", err)
			}
		}
	} else {
		return nil, fmt.Errorf("refusing to remove unexpected output dir %q", st.OutputDir)
	}

	if preserveSrc != "" && preserveParent != "" {
		_ = model.SaveProjectState(&model.ProjectState{
			Name:              preserveName,
			Slug:              preserveSlug,
			ProjectDir:        preserveProjDir,
			OutputDir:         cleanProjOut,
			SourceTrackPath:   preserveSrc,
			ParentProjectSlug: preserveParent,
			Status:            "discovered",
			PublishConfig: model.PublishConfig{
				TargetMinutes:    0,
				CrossfadeSec:     0,
				ChannelBrandName: o.Cfg.ChannelBrandName,
				PrivacyStatus:    "private",
				AIDisclosure:     true,
			},
		})
	}

	for _, step := range []string{"tab3_prepare", "tab3_regen", "tab3_thumb", "tab3_render", "tab3_publish"} {
		o.ResetOp(step, st.Slug)
	}
	o.Bus.Infof("pipeline", "Reset full session for %q to 0 (source tracks preserved).", st.Name)
	return o.GetProject(ctx, slug)
}

func (o *Orchestrator) refreshVideoStatus(st *model.ProjectState) {
	if st == nil {
		return
	}
	if st.VideoPath != "" {
		if info, err := os.Stat(st.VideoPath); err == nil && info.Size() > 0 {
			st.VideoReady = true
			st.VideoSizeMB = math.Round(float64(info.Size())/(1024*1024)*10) / 10
			st.VideoPreviewURL = o.outputURL(st, filepath.Base(st.VideoPath))
			return
		}
	}
	st.VideoReady = false
	st.VideoSizeMB = 0
	st.VideoPreviewURL = ""
}

type scoredCandidate struct {
	TrackIdx int
	Path     string
	Seed     any
	Report   audio.QualityReport
}

func isBetterCandidate(cand, best scoredCandidate) bool {
	if best.Path == "" {
		return true
	}
	if cand.Report.Passed != best.Report.Passed {
		return cand.Report.Passed
	}
	return cand.Report.Score > best.Report.Score
}

func toModelQuality(r audio.QualityReport, takes int) model.TrackQuality {
	return model.TrackQuality{
		Score:            r.Score,
		Passed:           r.Passed,
		Flags:            r.Flags,
		DurationSec:      r.DurationSec,
		PeakDB:           r.PeakDB,
		RMSDB:            r.RMSDB,
		CrestDB:          r.CrestDB,
		HighFreqRatio:    r.HighFreqRatio,
		SpectralFlatness: r.SpectralFlatness,
		LowMidMudRatio:   r.LowMidMudRatio,
		Roughness:        r.Roughness,
		TakesEvaluated:   takes,
	}
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(out, in)
	closeErr := out.Close()
	if cpErr != nil {
		_ = os.Remove(tmp)
		return cpErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(src)
	return nil
}

// DetectProjectMood ensures st.MoodProfile is populated by listening to up to 3 local audio excerpts
// via Gemini (0 Colab credits). When force is true, it re-listens even if a mood profile already exists.
func (o *Orchestrator) DetectProjectMood(ctx context.Context, slug string, force bool) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	if len(st.Tracks) == 0 {
		return st, fmt.Errorf("no audio tracks found in %s", st.ProjectDir)
	}
	if st.MoodProfile != nil && !force {
		return st, nil
	}
	o.SetOpScoped("tab3_mood", st.Slug, "running", 35, "tab3_mood", fmt.Sprintf("Listening to %q tracks to detect real album mood...", st.Name), "")
	mood, mErr := o.Sourcer.InferAlbumMoodFromAudio(ctx, st.Name, st.Tracks, st.OutputDir)
	if mErr != nil {
		o.SetOpScoped("tab3_mood", st.Slug, "error", 0, "error", "", mErr.Error())
		return st, mErr
	}
	st.MoodProfile = mood
	_ = model.SaveProjectState(st)
	o.SetOpScoped("tab3_mood", st.Slug, "done", 100, "done", fmt.Sprintf("Detected mood: %s (%s)", mood.MainMood, mood.GenreCore), "")
	return st, nil
}

// PrepareDraft runs local audio combining/mastering, real audio mood detection (if missing),
// mood-aware stock image search + vision CTR ranking, niche research + channel sync, and SEO generation.
// It stays fast by NOT auto-rendering a Dynamic AI thumbnail until the user picks/approves artwork.
func (o *Orchestrator) PrepareDraft(ctx context.Context, slug string, req PrepareRequest) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	if len(st.Tracks) == 0 {
		return nil, fmt.Errorf("no audio tracks found in %s", st.ProjectDir)
	}

	taskCtx, finish, tErr := o.BeginProjectTask(ctx, st.Slug, "tab3_prepare")
	if tErr != nil {
		return st, tErr
	}
	defer finish()

	o.SetOpScoped("tab3_prepare", st.Slug, "running", 5, "tab3_prepare", fmt.Sprintf("Preparing draft for %q...", st.Name), "")

	if req.CrossfadeSec >= 0 {
		st.PublishConfig.CrossfadeSec = req.CrossfadeSec
	}
	st.PublishConfig.TargetMinutes = req.TargetMinutes
	if strings.TrimSpace(req.ChannelBrandName) != "" {
		st.PublishConfig.ChannelBrandName = strings.TrimSpace(req.ChannelBrandName)
	}
	st.PublishConfig.ShowSpectrum = req.ShowSpectrum
	if req.MasteringPolish != nil {
		st.PublishConfig.MasteringPolish = req.MasteringPolish
	}
	masteringPolish := true
	if st.PublishConfig.MasteringPolish != nil {
		masteringPolish = *st.PublishConfig.MasteringPolish
	}
	applyPresetSelection(req.ChannelStyleID, &st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
	applyPresetSelection(req.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
	applyPresetSelection(req.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
	if normMode := imagery.NormalizeSearchModeInput(req.ArtworkSearchMode); normMode != "" {
		st.PublishConfig.ArtworkSearchMode = normMode
	}
	if strings.TrimSpace(req.VideoImageMode) != "" {
		st.PublishConfig.VideoImageMode = normalizeVideoImageMode(req.VideoImageMode)
	}
	if strings.TrimSpace(req.VideoImageID) != "" {
		st.PublishConfig.VideoImageID = strings.TrimSpace(req.VideoImageID)
	}
	st.Status = "preparing"
	st.LastError = ""
	st.FailedStage = ""
	st.SessionInterrupted = false
	st.InterruptedStage = ""
	_ = model.SaveProjectState(st)

	styleProf := youtube.LoadChannelProfile(o.Cfg, st.ChannelStyleID)
	seoPreset := youtube.GetSEOSkillPreset(o.Cfg.CacheDir, st.SEOPresetID)
	if styleProf == nil && seoPreset != nil {
		styleProf = youtube.ResolveChannelProfileForSEOPreset(o.Cfg, seoPreset)
	}
	thumbPreset := imagery.GetThumbnailPreset(o.Cfg.CacheDir, st.ThumbnailPresetID)

	// 1. Master & crossfade audio locally.
	o.SetOpScoped("tab3_prepare", st.Slug, "running", 20, "tab3_prepare", "Mastering & crossfading audio (-14 LUFS)...", "")
	masterPath, masterDur, chapters, err := audio.CombineAndMasterWithOptions(
		taskCtx, o.Cfg, o.Bus, st.Tracks, st.OutputDir,
		st.PublishConfig.TargetMinutes, st.PublishConfig.CrossfadeSec, masteringPolish,
	)
	if err != nil {
		st.Status = "error"
		st.LastError = err.Error()
		o.refreshProjectRuntimeStatus(st)
		_ = model.SaveProjectState(st)
		o.SetOpScoped("tab3_prepare", st.Slug, "error", 0, "error", "", err.Error())
		return st, err
	}
	st.MasterAudioPath = masterPath
	st.MasterDuration = masterDur
	st.Chapters = chapters

	// 2. Ensure real album MoodProfile (listen via local FFmpeg + Gemini if not already saved from Step C).
	if st.MoodProfile == nil {
		o.SetOpScoped("tab3_prepare", st.Slug, "running", 38, "tab3_prepare", "Listening to album audio previews to capture real musical mood...", "")
		if mood, mErr := o.Sourcer.InferAlbumMoodFromAudio(taskCtx, st.Name, st.Tracks, st.OutputDir); mErr == nil && mood != nil {
			st.MoodProfile = mood
		} else if mErr != nil {
			o.Bus.Warnf("imagery", "Audio mood inference skipped (%v)", mErr)
		}
	}

	// 3. Preset-reference & mood-aware Unsplash/Pexels search + CTR vision ranking.
	searchOpts := o.buildSearchOptions(st, styleProf, thumbPreset, st.PublishConfig.ArtworkSearchMode, req.ReferenceImageURL, false)
	o.SetOpScoped("tab3_prepare", st.Slug, "running", 55, "tab3_prepare", "Searching & ranking artwork via Rod + Vision...", "")
	queries, cands, _ := o.Sourcer.SearchAndRankWithOptions(taskCtx, st.Name, st.Tracks, st.Slug, st.OutputDir, searchOpts)
	st.ImageQueries = queries
	if len(cands) > 0 {
		st.Candidates = cands
		st.SelectedImageID = cands[0].ID
		st.ThumbnailApproved = false
	}

	// 4. Optional YouTube niche research & channel catalog sync.
	o.SetOpScoped("tab3_prepare", st.Slug, "running", 74, "tab3_prepare", "Syncing YouTube niche keywords & channel catalog...", "")
	nicheKW, catalog := o.lookupNicheAndCatalog(taskCtx, st.Name)

	// 5. Generate SEO metadata with active SEO Skill Preset + real MoodProfile + YouTube Studio guardrails.
	o.SetOpScoped("tab3_prepare", st.Slug, "running", 88, "tab3_prepare", "Generating CTR titles, description, discovery tags & pinned comment...", "")
	attr, selCand := selectedCandidate(st)
	isSingle := isSingleTrackProject(st)
	var existingThumbHL, existingThumbSub string
	if st.Seo != nil {
		existingThumbHL = strings.TrimSpace(st.Seo.ThumbnailHeadline)
		existingThumbSub = strings.TrimSpace(st.Seo.ThumbnailSubtitle)
	}
	seo, err := youtube.GenerateSEOWithOptions(
		taskCtx, o.Cfg, o.Bus, o.Agy,
		st.Name, st.Tracks, chaptersForSEO(st), st.MasterDuration, attr, nicheKW, catalog,
		youtube.SEOOptions{
			Style:                styleProf,
			SEOPreset:            seoPreset,
			ThumbnailPreset:      thumbPreset,
			Mood:                 st.MoodProfile,
			ChannelBrand:         st.PublishConfig.ChannelBrandName,
			IsSingleTrack:        isSingle,
			ThumbnailHeadline:    existingThumbHL,
			ThumbnailSubtitle:    existingThumbSub,
			ThumbnailVisualStyle: resolveThumbnailVisualContext(st, req.ThumbnailPrompt, selCand),
		},
	)
	if err != nil {
		st.Status = "error"
		st.LastError = err.Error()
		o.refreshProjectRuntimeStatus(st)
		_ = model.SaveProjectState(st)
		o.SetOpScoped("tab3_prepare", st.Slug, "error", 0, "error", "", err.Error())
		return st, err
	}
	if selCand != nil {
		if strings.TrimSpace(seo.ThumbnailHeadline) == "" && selCand.SuggestedHeadline != "" {
			seo.ThumbnailHeadline = selCand.SuggestedHeadline
		}
		if strings.TrimSpace(seo.ThumbnailSubtitle) == "" && selCand.SuggestedSubtitle != "" {
			seo.ThumbnailSubtitle = selCand.SuggestedSubtitle
		}
	}
	st.Seo = seo
	if st.Seo.ThumbnailLayout == nil {
		st.Seo.ThumbnailLayout = &model.ThumbnailLayout{}
	}
	st.Seo.ThumbnailLayout.Mode = "dynamic_ai"
	if strings.TrimSpace(req.ThumbnailPrompt) != "" {
		st.Seo.ThumbnailLayout.Prompt = strings.TrimSpace(req.ThumbnailPrompt)
	} else if strings.TrimSpace(req.ThumbnailPresetID) == "__default__" {
		st.Seo.ThumbnailLayout.Prompt = ""
	} else if thumbPreset != nil && strings.TrimSpace(st.Seo.ThumbnailLayout.Prompt) == "" {
		st.Seo.ThumbnailLayout.Prompt = thumbPreset.Prompt
	}

	st.Status = "draft_ready"
	st.LastError = ""
	o.refreshProjectRuntimeStatus(st)
	_ = model.SaveProjectState(st)
	o.SetOpScoped("tab3_prepare", st.Slug, "done", 100, "done", fmt.Sprintf("Draft ready for %q — pick artwork & generate your Dynamic AI thumbnail.", st.Name), "")
	return st, nil
}

func (o *Orchestrator) buildSearchOptions(
	st *model.ProjectState,
	styleProf *model.ChannelStyleProfile,
	thumbPreset *model.ThumbnailPreset,
	searchMode string,
	refImageURL string,
	excludeExisting bool,
) imagery.SearchOptions {
	var refPaths []string
	if thumbPreset != nil {
		refTarget := strings.TrimSpace(refImageURL)
		if refTarget != "" {
			allowed := len(thumbPreset.ReferenceImages) == 0
			if !allowed {
				targetBase := filepath.Base(refTarget)
				for _, u := range thumbPreset.ReferenceImages {
					if strings.EqualFold(filepath.Base(strings.TrimSpace(u)), targetBase) {
						allowed = true
						break
					}
				}
			}
			if allowed {
				refPaths = imagery.ResolvePresetReferencePaths(o.Cfg.CacheDir, []string{refTarget})
			}
		}
		if len(refPaths) == 0 {
			refPaths = imagery.ResolvePresetReferencePaths(o.Cfg.CacheDir, thumbPreset.ReferenceImages)
		}
	}

	mode := imagery.NormalizeSearchModeInput(searchMode)
	if mode == "" && st != nil {
		mode = imagery.NormalizeSearchModeInput(st.PublishConfig.ArtworkSearchMode)
	}

	opts := imagery.SearchOptions{
		Style:               styleProf,
		ThumbnailPreset:     thumbPreset,
		ReferenceImagePaths: refPaths,
		SearchMode:          mode,
		AllowPeople:         thumbPreset != nil && thumbPreset.AllowPeople,
	}
	if st != nil {
		opts.Mood = st.MoodProfile
		if excludeExisting {
			if len(st.ImageQueries) > 0 {
				opts.PreviousQueries = append([]string(nil), st.ImageQueries...)
			}
			for _, c := range st.Candidates {
				if c.ID != "" {
					opts.ExcludeIDs = append(opts.ExcludeIDs, c.ID)
				}
				if c.URL != "" {
					opts.ExcludeURLs = append(opts.ExcludeURLs, c.URL)
				}
			}
		}
	}
	return opts
}

// RegenerateSection regenerates one specific Tab 3 artifact/SEO section (including "optimize_tags") or everything ("all").
func (o *Orchestrator) RegenerateSection(ctx context.Context, slug, section, styleID string, extraIDs ...string) (*model.ProjectState, error) {
	req := RegenerateRequest{
		Section:        section,
		ChannelStyleID: styleID,
	}
	if len(extraIDs) > 0 {
		req.SEOPresetID = extraIDs[0]
	}
	if len(extraIDs) > 1 {
		req.ThumbnailPresetID = extraIDs[1]
	}
	return o.RegenerateSectionWithOptions(ctx, slug, req)
}

// RegenerateSectionWithOptions regenerates one Tab 3 section with explicit artwork search mode & preset reference options.
func (o *Orchestrator) RegenerateSectionWithOptions(ctx context.Context, slug string, req RegenerateRequest) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	applyPresetSelection(req.ChannelStyleID, &st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
	applyPresetSelection(req.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
	applyPresetSelection(req.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
	if normMode := imagery.NormalizeSearchModeInput(req.ArtworkSearchMode); normMode != "" {
		st.PublishConfig.ArtworkSearchMode = normMode
	}

	styleProf := youtube.LoadChannelProfile(o.Cfg, st.ChannelStyleID)
	seoPreset := youtube.GetSEOSkillPreset(o.Cfg.CacheDir, st.SEOPresetID)
	if styleProf == nil && seoPreset != nil {
		styleProf = youtube.ResolveChannelProfileForSEOPreset(o.Cfg, seoPreset)
	}
	thumbPreset := imagery.GetThumbnailPreset(o.Cfg.CacheDir, st.ThumbnailPresetID)

	sec := strings.ToLower(strings.TrimSpace(req.Section))
	if sec == "" {
		sec = "all"
	}
	o.SetOp("tab3_regen", "running", 20, fmt.Sprintf("Regenerating %s for %q...", sec, st.Name), "")

	if sec == "images_append" {
		searchOpts := o.buildSearchOptions(st, styleProf, thumbPreset, st.PublishConfig.ArtworkSearchMode, req.ReferenceImageURL, true)
		effectiveMode := imagery.ResolveSearchMode(searchOpts.SearchMode, len(searchOpts.ReferenceImagePaths) > 0, thumbPreset != nil && strings.TrimSpace(thumbPreset.Prompt) != "")
		if st.MoodProfile == nil && effectiveMode != imagery.SearchModePresetRef {
			if mood, mErr := o.Sourcer.InferAlbumMoodFromAudio(ctx, st.Name, st.Tracks, st.OutputDir); mErr == nil && mood != nil {
				st.MoodProfile = mood
				searchOpts.Mood = mood
			}
		}
		o.SetOp("tab3_regen", "running", 35, "Fetching additional artwork candidates...", "")
		queries, cands, _ := o.Sourcer.SearchAndRankWithOptions(ctx, st.Name, st.Tracks, st.Slug, st.OutputDir, searchOpts)
		st.ImageQueries = queries
		seen := map[string]bool{}
		for _, c := range st.Candidates {
			seen[c.ID] = true
		}
		added := 0
		for _, c := range cands {
			if !seen[c.ID] {
				st.Candidates = append(st.Candidates, c)
				seen[c.ID] = true
				added++
			}
		}
		if st.SelectedImageID == "" && len(st.Candidates) > 0 {
			st.SelectedImageID = st.Candidates[0].ID
		}
		_ = model.SaveProjectState(st)
		o.SetOp("tab3_regen", "done", 100, fmt.Sprintf("Added %d new image(s) (pool: %d).", added, len(st.Candidates)), "")
		return st, nil
	}

	if sec == "images" || sec == "all" {
		searchOpts := o.buildSearchOptions(st, styleProf, thumbPreset, st.PublishConfig.ArtworkSearchMode, req.ReferenceImageURL, true)
		effectiveMode := imagery.ResolveSearchMode(searchOpts.SearchMode, len(searchOpts.ReferenceImagePaths) > 0, thumbPreset != nil && strings.TrimSpace(thumbPreset.Prompt) != "")
		if st.MoodProfile == nil && (effectiveMode != imagery.SearchModePresetRef || sec == "all") {
			if mood, mErr := o.Sourcer.InferAlbumMoodFromAudio(ctx, st.Name, st.Tracks, st.OutputDir); mErr == nil && mood != nil {
				st.MoodProfile = mood
				searchOpts.Mood = mood
			}
		}
		o.SetOp("tab3_regen", "running", 35, "Searching fresh Unsplash/Pexels artwork...", "")
		queries, cands, _ := o.Sourcer.SearchAndRankWithOptions(ctx, st.Name, st.Tracks, st.Slug, st.OutputDir, searchOpts)
		st.ImageQueries = queries
		if len(cands) > 0 {
			st.Candidates = cands
			st.SelectedImageID = cands[0].ID
			st.ThumbnailApproved = false
		}
	}

	if sec == "all" || sec == "titles" || sec == "description" || sec == "tags" || sec == "optimize_tags" || sec == "comment" || sec == "thumbnail_text" || sec == "thumbnail" {
		if sec != "thumbnail" || st.Seo == nil {
			label := sec
			if sec == "optimize_tags" {
				label = "Browse & Recommended tags"
			} else if sec == "thumbnail_text" {
				label = "thumbnail headline & subtitle"
			}
			o.SetOp("tab3_regen", "running", 65, fmt.Sprintf("Generating %s via %s...", label, o.Cfg.AgyModel), "")
			nicheKW, catalog := o.lookupNicheAndCatalog(ctx, st.Name)
			attr, selCand := selectedCandidate(st)
			thumbHL := strings.TrimSpace(req.ThumbnailHeadline)
			if thumbHL == "" && st.Seo != nil {
				thumbHL = strings.TrimSpace(st.Seo.ThumbnailHeadline)
			}
			thumbSub := strings.TrimSpace(req.ThumbnailSubtitle)
			if thumbSub == "" && st.Seo != nil {
				thumbSub = strings.TrimSpace(st.Seo.ThumbnailSubtitle)
			}
			seo, rErr := youtube.RegenerateSEOSectionWithOptions(
				ctx, o.Cfg, o.Bus, o.Agy, sec,
				st.Name, st.Tracks, chaptersForSEO(st), st.MasterDuration, attr, nicheKW, catalog,
				youtube.SEOOptions{
					Style:                styleProf,
					SEOPreset:            seoPreset,
					ThumbnailPreset:      thumbPreset,
					Mood:                 st.MoodProfile,
					ChannelBrand:         st.PublishConfig.ChannelBrandName,
					IsSingleTrack:        isSingleTrackProject(st),
					AvoidTitles:          req.AvoidTitles,
					AvoidThumbnailTexts:  req.AvoidHeadlines,
					SelectedTitle:        req.SelectedTitle,
					ThumbnailHeadline:    thumbHL,
					ThumbnailSubtitle:    thumbSub,
					ThumbnailVisualStyle: resolveThumbnailVisualContext(st, req.ThumbnailPrompt, selCand),
					VariationSeed:        req.VariationSeed,
				},
				st.Seo,
			)
			if rErr != nil {
				o.SetOp("tab3_regen", "error", 0, "", rErr.Error())
				return st, rErr
			}
			if (sec == "images" || sec == "all") && selCand != nil {
				if strings.TrimSpace(seo.ThumbnailHeadline) == "" && selCand.SuggestedHeadline != "" {
					seo.ThumbnailHeadline = selCand.SuggestedHeadline
				}
				if strings.TrimSpace(seo.ThumbnailSubtitle) == "" && selCand.SuggestedSubtitle != "" {
					seo.ThumbnailSubtitle = selCand.SuggestedSubtitle
				}
			}
			st.Seo = seo
		}
		if sec == "thumbnail" {
			if err := o.renderDynamicThumb(ctx, st, styleProf, thumbPreset); err != nil {
				o.SetOp("tab3_regen", "error", 0, "", err.Error())
				return st, err
			}
		}
	}

	_ = model.SaveProjectState(st)
	o.SetOp("tab3_regen", "done", 100, fmt.Sprintf("Regenerated %s.", sec), "")
	return st, nil
}

func resolveThumbnailVisualContext(st *model.ProjectState, reqPrompt string, selCand *model.ImageCandidate) string {
	var parts []string
	promptSrc := strings.TrimSpace(reqPrompt)
	if promptSrc == "" && st != nil && st.Seo != nil && st.Seo.ThumbnailLayout != nil {
		promptSrc = strings.TrimSpace(st.Seo.ThumbnailLayout.Prompt)
	}
	if promptSrc != "" {
		if idx := strings.Index(strings.ToUpper(promptSrc), "[CANVAS & PHOTO TREATMENT]"); idx >= 0 {
			section := promptSrc[idx:]
			if nextIdx := strings.Index(section[1:], "\n["); nextIdx >= 0 {
				section = section[:nextIdx+1]
			}
			parts = append(parts, youtube.ClampRunes(strings.TrimSpace(section), 420))
		} else {
			parts = append(parts, youtube.ClampRunes(promptSrc, 420))
		}
	}
	if st != nil && st.Seo != nil && st.Seo.ThumbnailLayout != nil {
		if notes := strings.TrimSpace(st.Seo.ThumbnailLayout.DesignNotes); notes != "" {
			parts = append(parts, "Design Notes: "+youtube.ClampRunes(notes, 280))
		}
	}
	if selCand != nil {
		if reason := strings.TrimSpace(selCand.Reason); reason != "" {
			parts = append(parts, "Artwork Visual Fit: "+youtube.ClampRunes(reason, 180))
		}
	}
	return strings.Join(parts, " | ")
}

// LearnChannel analyzes a YouTube channel's top performing videos and auto-creates/updates
// both a Thumbnail Creative Direction Preset (with reference thumbnails) and an SEO & Discovery Skill Preset.
func (o *Orchestrator) LearnChannel(ctx context.Context, channelURL string) (*youtube.LearnChannelResult, error) {
	o.SetOp("channel_learn", "running", 15, "Analyzing top videos from "+channelURL+"...", "")
	res, err := youtube.LearnChannelAndPresets(ctx, o.Cfg, o.Bus, o.YT, o.Agy, channelURL)
	if err != nil {
		o.SetOp("channel_learn", "error", 0, "", err.Error())
		return nil, err
	}
	o.SetOp("channel_learn", "done", 100, fmt.Sprintf("Created Thumbnail & SEO presets for %q (%d top videos)", res.Profile.ChannelName, len(res.Profile.TopVideos)), "")
	return res, nil
}

// ListDriveProjects lists saved album folders via local PC Google Drive OAuth2 (0 Colab credits)
// and/or an optional local Google Drive for Desktop folder.
func (o *Orchestrator) ListDriveProjects(ctx context.Context) (bool, []DriveProjectItem, error) {
	var out []DriveProjectItem
	driveConnected := false

	if o.Drive != nil && o.Drive.Connected() {
		driveConnected = true
		if projs, err := o.Drive.ListProjects(ctx); err == nil {
			for _, p := range projs {
				out = append(out, DriveProjectItem{
					Name:       p.Name,
					Source:     "google_drive",
					RelPath:    p.Name,
					FolderID:   p.FolderID,
					TrackCount: p.TrackCount,
					TotalMB:    p.TotalMB,
					Files:      p.Files,
				})
			}
		} else {
			o.Bus.Warnf("drive", "Google Drive listing warning: %v", err)
		}
	}

	if o.Cfg.DriveProjectsDir != "" {
		driveConnected = true
		if entries, err := os.ReadDir(o.Cfg.DriveProjectsDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				full := filepath.Join(o.Cfg.DriveProjectsDir, e.Name())
				files, mb := scanLocalAudioFiles(full)
				if len(files) == 0 {
					continue
				}
				out = append(out, DriveProjectItem{
					Name:       e.Name(),
					Source:     "local_drive",
					RelPath:    e.Name(),
					TrackCount: len(files),
					TotalMB:    mb,
					Files:      files,
				})
			}
		}
	}
	return driveConnected, out, nil
}

// ImportDriveProject copies an album folder from local PC Google Drive API (0 Colab credits)
// or local Drive-for-Desktop into workspace projects/<name>/.
func (o *Orchestrator) ImportDriveProject(ctx context.Context, source, relPath, targetName string, files []string) (*model.ProjectState, error) {
	name := sanitizeFolderName(targetName)
	if name == "" {
		name = sanitizeFolderName(filepath.Base(relPath))
	}
	if name == "" {
		name = "Drive Import"
	}
	dstDir := filepath.Join(o.Cfg.ProjectsDir, name)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}

	if source == "local_drive" && o.Cfg.DriveProjectsDir != "" {
		srcDir := filepath.Join(o.Cfg.DriveProjectsDir, filepath.Base(relPath))
		if err := copyProjectDir(srcDir, dstDir); err != nil {
			return nil, err
		}
		o.Bus.Infof("drive", "Imported local Drive folder %q -> %s", name, dstDir)
		return o.GetProject(ctx, name)
	}

	if o.Drive == nil || !o.Drive.Connected() {
		return nil, fmt.Errorf("Google Drive is not connected; click 'Connect Google Drive (Once)' in Colab & Drive Settings")
	}
	projs, err := o.Drive.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	folderID := ""
	for _, p := range projs {
		if p.FolderID == relPath || strings.EqualFold(p.Name, relPath) || strings.EqualFold(p.Name, filepath.Base(relPath)) {
			folderID = p.FolderID
			break
		}
	}
	if folderID == "" {
		return nil, fmt.Errorf("Google Drive folder %q not found under ACE-Step-1.5/projects", relPath)
	}
	n, err := o.Drive.DownloadProject(ctx, folderID, dstDir, files)
	if err != nil {
		return nil, err
	}
	o.Bus.Infof("drive", "Imported %d file(s) from Google Drive -> %s (0 Colab credits)", n, dstDir)
	return o.GetProject(ctx, name)
}

// SaveProjectToDrive saves a project's audio tracks into Google Drive from the local PC (0 Colab credits).
func (o *Orchestrator) SaveProjectToDrive(ctx context.Context, slug string) (string, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return "", err
	}
	if len(st.Tracks) == 0 {
		return "", fmt.Errorf("project %q has no audio tracks to save", st.Name)
	}
	if o.Cfg.DriveProjectsDir != "" {
		dst := filepath.Join(o.Cfg.DriveProjectsDir, st.Name)
		if err := copyProjectDir(st.ProjectDir, dst); err != nil {
			return "", err
		}
		o.Bus.Infof("drive", "Saved project %q to local Google Drive folder %s", st.Name, dst)
		return "local_drive:" + dst, nil
	}
	if o.Drive == nil || !o.Drive.Connected() {
		return "", fmt.Errorf("Google Drive is not connected yet; click 'Connect Google Drive (Once)' in the top bar (0 Colab credits)")
	}
	n, err := o.Drive.UploadProjectDir(ctx, st.Name, st.ProjectDir)
	if err != nil {
		return "", err
	}
	o.Bus.Infof("drive", "Saved %d track(s) of %q to Google Drive (/ACE-Step-1.5/projects/%s) — 0 Colab credits used.", n, st.Name, st.Name)
	return "google_drive:ACE-Step-1.5/projects/" + st.Name, nil
}

// UploadSingleTrackProject saves one uploaded local audio track into projects/<name>/ and initializes
// it in 1-track video format (natural 1x length, zero crossfade, no album loop).
func (o *Orchestrator) UploadSingleTrackProject(ctx context.Context, origFilename string, data []byte, projectName string) (*model.ProjectState, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("uploaded audio file is empty")
	}
	base := filepath.Base(strings.TrimSpace(origFilename))
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".wav", ".mp3", ".flac", ".m4a", ".aac", ".ogg":
	default:
		return nil, fmt.Errorf("unsupported audio format %q (supported: .wav, .mp3, .flac, .m4a, .aac, .ogg)", ext)
	}

	rawStem := strings.TrimSuffix(base, filepath.Ext(base))
	name := sanitizeFolderName(projectName)
	if name == "" {
		name = sanitizeFolderName(rawStem)
	}
	if name == "" {
		name = "Single Track"
	}

	// Never overwrite an existing non-empty project folder; pick a clean unique suffix if needed.
	projDir := filepath.Join(o.Cfg.ProjectsDir, name)
	if existingFiles, _ := scanLocalAudioFiles(projDir); len(existingFiles) > 0 {
		baseName := name
		for i := 2; i < 1000; i++ {
			cand := fmt.Sprintf("%s %d", baseName, i)
			candDir := filepath.Join(o.Cfg.ProjectsDir, cand)
			if files, _ := scanLocalAudioFiles(candDir); len(files) == 0 {
				name = cand
				projDir = candDir
				break
			}
		}
	}
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		return nil, err
	}

	trackStem := sanitizeFolderName(rawStem)
	if trackStem == "" {
		trackStem = name
	}
	trackFilename := "01 - " + trackStem + ext
	if err := os.WriteFile(filepath.Join(projDir, trackFilename), data, 0o644); err != nil {
		return nil, fmt.Errorf("save track file: %w", err)
	}

	st, err := o.GetProject(ctx, name)
	if err != nil {
		return nil, err
	}
	st.PublishConfig.TargetMinutes = 0
	st.PublishConfig.CrossfadeSec = 0
	if err := model.SaveProjectState(st); err != nil {
		return nil, err
	}
	o.Bus.Infof("pipeline", "Uploaded single-track project %q (%s) -> %s", st.Name, trackFilename, projDir)
	return st, nil
}

// BatchSingleTracksRequest configures creating/preparing/scheduling 1-track videos from an album project.
type SingleTrackScheduleItem struct {
	Filename          string `json:"filename"`
	PublishAt         string `json:"publish_at,omitempty"` // RFC3339 UTC or YYYY-MM-DDTHH:MM UTC
	ThumbnailPrompt   string `json:"thumbnail_prompt,omitempty"`
	ThumbnailPresetID string `json:"thumbnail_preset_id,omitempty"`
	SEOPresetID       string `json:"seo_preset_id,omitempty"`
	Title             string `json:"title,omitempty"`
	Description       string `json:"description,omitempty"`
	Headline          string `json:"headline,omitempty"`
	Subtitle          string `json:"subtitle,omitempty"`
}

type BatchSingleTracksRequest struct {
	Action            string                    `json:"action"` // open | ensure | prepare_only | schedule_queue
	Tracks            []SingleTrackScheduleItem `json:"tracks"`
	ThumbnailMode     string                    `json:"thumbnail_mode,omitempty"` // individual | shared
	ChannelStyleID    string                    `json:"channel_style_id,omitempty"`
	SEOPresetID       string                    `json:"seo_preset_id,omitempty"`
	ThumbnailPresetID string                    `json:"thumbnail_preset_id,omitempty"`
	ThumbnailPrompt   string                    `json:"thumbnail_prompt,omitempty"`
	ArtworkSearchMode string                    `json:"artwork_search_mode,omitempty"`
	VideoImageMode    string                    `json:"video_image_mode,omitempty"`
	ShowSpectrum      bool                      `json:"show_spectrum"`
	MasteringPolish   *bool                     `json:"mastering_polish,omitempty"`
	ChannelBrandName  string                    `json:"channel_brand_name,omitempty"`
	PlaylistID        string                    `json:"playlist_id,omitempty"`
	PrivacyStatus     string                    `json:"privacy_status,omitempty"`
	AIDisclosure      *bool                     `json:"ai_disclosure,omitempty"`
	SaveToDrive       bool                      `json:"save_to_drive,omitempty"`
}

type BatchSingleTracksResult struct {
	OK          bool                  `json:"ok"`
	Started     bool                  `json:"started,omitempty"`
	Project     *model.ProjectState   `json:"project,omitempty"`
	Projects    []*model.ProjectState `json:"projects,omitempty"`
	Jobs        []model.QueueJob      `json:"jobs,omitempty"`
	SharedThumb bool                  `json:"shared_thumb,omitempty"`
}

type UTCScheduleSuggestion struct {
	PublishAt  string `json:"publish_at"`            // RFC3339 UTC
	UTCLabel   string `json:"utc_label"`             // e.g. 2026-12-05 21:00 UTC
	Reason     string `json:"reason"`
	TimeRange  string `json:"time_range,omitempty"`  // auto | morning_utc | daytime_utc | evening_utc | late_night_utc | custom
	RangeLabel string `json:"range_label,omitempty"` // human-readable time window
}

// ScheduledSlot describes an existing scheduled/recent YouTube upload or queued local release.
type ScheduledSlot struct {
	ID           string `json:"id"`
	Source       string `json:"source"` // youtube_scheduled | youtube_recent | local_queue
	Title        string `json:"title"`
	PublishAt    string `json:"publish_at"`
	UTCLabel     string `json:"utc_label"`
	Status       string `json:"status"`
	URL          string `json:"url,omitempty"`
	ProjectSlug  string `json:"project_slug,omitempty"`
	ThumbnailURL string `json:"thumbnail_url,omitempty"`
	IsUpcoming   bool   `json:"is_upcoming"`
}

// ChannelScheduleOverview aggregates live YouTube scheduled uploads, recent uploads, and queued jobs.
type ChannelScheduleOverview struct {
	SyncedAt        string          `json:"synced_at,omitempty"`
	YouTubeSynced   bool            `json:"youtube_synced"`
	YouTubeWarning  string          `json:"youtube_warning,omitempty"`
	Upcoming        []ScheduledSlot `json:"upcoming"`
	RecentPublished []ScheduledSlot `json:"recent_published"`
	OccupiedTimes   []string        `json:"occupied_times"`
}

// ScheduleSuggestOptions configures non-overlapping UTC schedule recommendations across time ranges.
type ScheduleSuggestOptions struct {
	Slug          string
	Count         int
	IntervalHours int
	StartAfterUTC string
	TimeRange     string // "" | "auto" | "morning_utc" | "daytime_utc" | "evening_utc" | "late_night_utc" | "custom"
	StartHour     int    // 0-23 (when TimeRange == "custom")
	EndHour       int    // 0-23 (when TimeRange == "custom")
	MinGapHours   int    // default 3
	ForceRefresh  bool
}

func normalizeUTCISO(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func normalizeThumbnailMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "shared") {
		return "shared"
	}
	return "individual"
}

func copyFileBytes(src, dst string) error {
	if src == "" {
		return fmt.Errorf("empty source path")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (o *Orchestrator) copySharedThumbnail(src, dst *model.ProjectState) error {
	if src == nil || dst == nil || !hasApprovedDynamicThumbnail(src) {
		return fmt.Errorf("shared source has no approved thumbnail")
	}
	if err := os.MkdirAll(dst.OutputDir, 0o755); err != nil {
		return err
	}
	thumbDst := filepath.Join(dst.OutputDir, "thumbnail_preview.jpg")
	if err := copyFileBytes(src.ThumbnailPath, thumbDst); err != nil {
		return err
	}
	dst.ThumbnailPath = thumbDst
	dst.ThumbnailPreview = fmt.Sprintf("%s?t=%d", o.outputURL(dst, "thumbnail_preview.jpg"), time.Now().Unix())
	dst.ThumbnailApproved = true

	// Copy selected (and custom video BG) base artwork candidates so plain-image modes work seamlessly too.
	copyCand := func(candID string) string {
		if candID == "" {
			return ""
		}
		for _, c := range src.Candidates {
			if c.ID != candID || c.LocalPath == "" {
				continue
			}
			ext := filepath.Ext(c.LocalPath)
			if ext == "" {
				ext = ".jpg"
			}
			dstCandPath := filepath.Join(dst.OutputDir, "candidates", "shared_"+c.ID+ext)
			if err := copyFileBytes(c.LocalPath, dstCandPath); err != nil {
				return ""
			}
			cp := c
			cp.LocalPath = dstCandPath
			cp.PreviewURL = o.outputURL(dst, "candidates", filepath.Base(dstCandPath))
			replaced := false
			for i := range dst.Candidates {
				if dst.Candidates[i].ID == cp.ID {
					dst.Candidates[i] = cp
					replaced = true
					break
				}
			}
			if !replaced {
				dst.Candidates = append([]model.ImageCandidate{cp}, dst.Candidates...)
			}
			return cp.ID
		}
		return ""
	}
	if id := copyCand(src.SelectedImageID); id != "" {
		dst.SelectedImageID = id
	}
	if src.PublishConfig.VideoImageID != "" {
		if vid := copyCand(src.PublishConfig.VideoImageID); vid != "" {
			dst.PublishConfig.VideoImageID = vid
		}
	}
	if src.Seo != nil && src.Seo.ThumbnailLayout != nil {
		if dst.Seo == nil {
			dst.Seo = &model.SeoPackage{}
		}
		layoutCopy := *src.Seo.ThumbnailLayout
		dst.Seo.ThumbnailLayout = &layoutCopy
	}
	return nil
}

func (o *Orchestrator) migrateLegacySingleTrack(legacyDir, nestedDir, slug string) string {
	if _, err := os.Stat(filepath.Join(nestedDir, "project_state.json")); err == nil {
		return nestedDir
	}
	if legacyDir == "" || filepath.Clean(legacyDir) == filepath.Clean(nestedDir) {
		return nestedDir
	}
	loaded, err := model.LoadProjectState(legacyDir)
	if err != nil || loaded.SourceTrackPath == "" || loaded.ParentProjectSlug == "" {
		return nestedDir
	}
	if mkErr := os.MkdirAll(filepath.Dir(nestedDir), 0o755); mkErr != nil {
		return legacyDir
	}
	if rnErr := os.Rename(legacyDir, nestedDir); rnErr != nil {
		return legacyDir
	}

	rewriteLocal := func(p string) string {
		cleanLegacy := filepath.Clean(legacyDir)
		cleanP := filepath.Clean(p)
		if p == "" {
			return ""
		}
		if cleanP == cleanLegacy {
			return nestedDir
		}
		if strings.HasPrefix(strings.ToLower(cleanP), strings.ToLower(cleanLegacy+string(filepath.Separator))) {
			rel := cleanP[len(cleanLegacy):]
			return filepath.Clean(nestedDir + rel)
		}
		return p
	}
	newPrefix := imagery.OutputURLPrefix(o.Cfg.OutputsDir, nestedDir, slug)
	oldURLPrefix := "/outputs/" + slug + "/"
	newURLPrefix := "/outputs/" + newPrefix + "/"
	rewriteURL := func(u string) string {
		if strings.HasPrefix(u, oldURLPrefix) {
			return newURLPrefix + u[len(oldURLPrefix):]
		}
		return u
	}

	loaded.OutputDir = nestedDir
	loaded.MasterAudioPath = rewriteLocal(loaded.MasterAudioPath)
	loaded.ThumbnailPath = rewriteLocal(loaded.ThumbnailPath)
	loaded.VideoPath = rewriteLocal(loaded.VideoPath)
	loaded.ChannelBrandPNG = rewriteLocal(loaded.ChannelBrandPNG)
	loaded.ThumbnailPreview = rewriteURL(loaded.ThumbnailPreview)
	loaded.VideoPreviewURL = rewriteURL(loaded.VideoPreviewURL)
	for i := range loaded.Candidates {
		loaded.Candidates[i].LocalPath = rewriteLocal(loaded.Candidates[i].LocalPath)
		loaded.Candidates[i].PreviewURL = rewriteURL(loaded.Candidates[i].PreviewURL)
	}
	_ = model.SaveProjectState(loaded)
	return nestedDir
}

// EnsureSingleTrackFromAlbum initializes or loads a standalone 1-track project nested under
// outputs/<parentSlug>/tracks/<trackSlug>/, keeping TargetMinutes=0 and CrossfadeSec=0 (true 1x length).
func (o *Orchestrator) EnsureSingleTrackFromAlbum(ctx context.Context, parentSlug, trackFilename string, copySharedThumb bool) (*model.ProjectState, error) {
	st, _, err := o.ensureSingleTrackFromAlbum(ctx, parentSlug, trackFilename, copySharedThumb)
	return st, err
}

func (o *Orchestrator) ensureSingleTrackFromAlbum(ctx context.Context, parentSlug, trackFilename string, copySharedThumb bool) (*model.ProjectState, bool, error) {
	parent, err := o.GetProject(ctx, parentSlug)
	if err != nil {
		return nil, false, err
	}
	var tr *model.Track
	for i := range parent.Tracks {
		if strings.EqualFold(parent.Tracks[i].Filename, trackFilename) || strings.EqualFold(parent.Tracks[i].CleanTitle, trackFilename) {
			tr = &parent.Tracks[i]
			break
		}
	}
	if tr == nil {
		return nil, false, fmt.Errorf("track %q not found in project %q", trackFilename, parent.Name)
	}

	title := strings.TrimSpace(tr.CleanTitle)
	if title == "" {
		title = strings.TrimSuffix(tr.Filename, filepath.Ext(tr.Filename))
	}
	slug := model.Slugify(parent.Slug + "--" + title)
	if slug == "" || slug == parent.Slug {
		slug = model.Slugify(parent.Slug + "--" + strings.TrimSuffix(tr.Filename, filepath.Ext(tr.Filename)))
	}
	nestedDir := singleTrackOutputDir(o.Cfg.OutputsDir, parent.Slug, title, tr.Filename)
	outDir := o.migrateLegacySingleTrack(filepath.Join(o.Cfg.OutputsDir, slug), nestedDir, slug)

	st, lErr := model.LoadProjectState(outDir)
	isNew := lErr != nil
	if isNew {
		st = &model.ProjectState{
			Name:              title,
			Slug:              slug,
			ProjectDir:        parent.ProjectDir,
			OutputDir:         outDir,
			SourceTrackPath:   tr.Path,
			ParentProjectSlug: parent.Slug,
			Status:            "discovered",
			ChannelStyleID:    parent.ChannelStyleID,
			SEOPresetID:       parent.SEOPresetID,
			ThumbnailPresetID: parent.ThumbnailPresetID,
			PublishConfig: model.PublishConfig{
				TargetMinutes:     0,
				CrossfadeSec:      0,
				ChannelBrandName:  parent.PublishConfig.ChannelBrandName,
				ShowSpectrum:      parent.PublishConfig.ShowSpectrum,
				MasteringPolish:   parent.PublishConfig.MasteringPolish,
				PrivacyStatus:     parent.PublishConfig.PrivacyStatus,
				AIDisclosure:      parent.PublishConfig.AIDisclosure,
				PlaylistID:        parent.PublishConfig.PlaylistID,
				ChannelStyleID:    parent.ChannelStyleID,
				SEOPresetID:       parent.SEOPresetID,
				ThumbnailPresetID: parent.ThumbnailPresetID,
				ArtworkSearchMode: parent.PublishConfig.ArtworkSearchMode,
				VideoImageMode:    parent.PublishConfig.VideoImageMode,
			},
		}
	}
	st.Name = title
	st.Slug = slug
	st.ProjectDir = parent.ProjectDir
	st.OutputDir = outDir
	st.SourceTrackPath = tr.Path
	st.ParentProjectSlug = parent.Slug
	st.PublishConfig.TargetMinutes = 0
	st.PublishConfig.CrossfadeSec = 0
	if st.PublishConfig.ChannelBrandName == "" {
		st.PublishConfig.ChannelBrandName = o.Cfg.ChannelBrandName
	}
	if st.PublishConfig.PrivacyStatus == "" {
		st.PublishConfig.PrivacyStatus = "private"
	}
	if st.MoodProfile == nil && parent.MoodProfile != nil {
		mp := *parent.MoodProfile
		st.MoodProfile = &mp
	}
	normalizeProjectPresets(st)

	scanned, sErr := audio.ScanSingleTrack(ctx, o.Cfg, tr.Path, parent.Name)
	if sErr != nil {
		return nil, isNew, sErr
	}
	st.Tracks = []model.Track{scanned}
	if copySharedThumb && !hasApprovedDynamicThumbnail(st) && hasApprovedDynamicThumbnail(parent) {
		_ = o.copySharedThumbnail(parent, st)
	}
	o.refreshProjectRuntimeStatus(st)
	if err := model.SaveProjectState(st); err != nil {
		return nil, isNew, err
	}
	return st, isNew, nil
}

// BatchSingleTracksFromAlbum creates linked 1-track projects from selected album tracks, optionally
// prepares individual SEO/thumbnails (or generates 1 shared thumbnail and reuses it), or schedules them at UTC times.
func (o *Orchestrator) BatchSingleTracksFromAlbum(ctx context.Context, parentSlug string, req BatchSingleTracksRequest) (*BatchSingleTracksResult, error) {
	if len(req.Tracks) == 0 {
		return nil, fmt.Errorf("select at least one track")
	}
	parent, err := o.GetProject(ctx, parentSlug)
	if err != nil {
		return nil, err
	}

	thumbMode := normalizeThumbnailMode(req.ThumbnailMode)
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "open"
	}

	applyConfig := func(st *model.ProjectState, item SingleTrackScheduleItem, isNew bool) {
		st.PublishConfig.TargetMinutes = 0
		st.PublishConfig.CrossfadeSec = 0

		// Existing tracks keep their own saved settings/presets unless explicitly overridden at track level.
		if isNew {
			st.PublishConfig.ShowSpectrum = req.ShowSpectrum
			if req.MasteringPolish != nil {
				st.PublishConfig.MasteringPolish = req.MasteringPolish
			}
			if strings.TrimSpace(req.ChannelBrandName) != "" {
				st.PublishConfig.ChannelBrandName = strings.TrimSpace(req.ChannelBrandName)
			}
			applyPresetSelection(req.ChannelStyleID, &st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
			applyPresetSelection(req.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
			applyPresetSelection(req.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
			if normMode := imagery.NormalizeSearchModeInput(req.ArtworkSearchMode); normMode != "" {
				st.PublishConfig.ArtworkSearchMode = normMode
			}
			if strings.TrimSpace(req.VideoImageMode) != "" {
				st.PublishConfig.VideoImageMode = normalizeVideoImageMode(req.VideoImageMode)
			}
			if strings.TrimSpace(req.PlaylistID) != "" {
				st.PublishConfig.PlaylistID = strings.TrimSpace(req.PlaylistID)
			}
			if req.AIDisclosure != nil {
				st.PublishConfig.AIDisclosure = *req.AIDisclosure
			}
			st.PublishConfig.SaveToDrive = req.SaveToDrive
		} else if action != "open" && action != "ensure" {
			if st.PublishConfig.MasteringPolish == nil && req.MasteringPolish != nil {
				st.PublishConfig.MasteringPolish = req.MasteringPolish
			}
			if strings.TrimSpace(st.PublishConfig.ChannelBrandName) == "" && strings.TrimSpace(req.ChannelBrandName) != "" {
				st.PublishConfig.ChannelBrandName = strings.TrimSpace(req.ChannelBrandName)
			}
			if st.ChannelStyleID == "" && st.PublishConfig.ChannelStyleID == "" {
				applyPresetSelection(req.ChannelStyleID, &st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
			}
			if st.SEOPresetID == "" && st.PublishConfig.SEOPresetID == "" {
				applyPresetSelection(req.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
			}
			if st.ThumbnailPresetID == "" && st.PublishConfig.ThumbnailPresetID == "" {
				applyPresetSelection(req.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
			}
			if st.PublishConfig.ArtworkSearchMode == "" {
				if normMode := imagery.NormalizeSearchModeInput(req.ArtworkSearchMode); normMode != "" {
					st.PublishConfig.ArtworkSearchMode = normMode
				}
			}
			if st.PublishConfig.VideoImageMode == "" && strings.TrimSpace(req.VideoImageMode) != "" {
				st.PublishConfig.VideoImageMode = normalizeVideoImageMode(req.VideoImageMode)
			}
			if st.PublishConfig.PlaylistID == "" && strings.TrimSpace(req.PlaylistID) != "" {
				st.PublishConfig.PlaylistID = strings.TrimSpace(req.PlaylistID)
			}
		}

		if strings.TrimSpace(item.SEOPresetID) != "" {
			applyPresetSelection(item.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
		}
		if strings.TrimSpace(item.ThumbnailPresetID) != "" {
			applyPresetSelection(item.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
		}
		normalizeProjectPresets(st)

		if utc := normalizeUTCISO(item.PublishAt); utc != "" {
			st.PublishConfig.ScheduleAt = utc
			st.PublishConfig.PrivacyStatus = "private"
		} else if isNew && strings.TrimSpace(req.PrivacyStatus) != "" {
			st.PublishConfig.PrivacyStatus = strings.TrimSpace(req.PrivacyStatus)
		}
	}

	applyTrackOverrides := func(st *model.ProjectState, item SingleTrackScheduleItem) {
		if st == nil {
			return
		}
		if strings.TrimSpace(item.ThumbnailPrompt) == "" &&
			strings.TrimSpace(item.Title) == "" &&
			strings.TrimSpace(item.Description) == "" &&
			strings.TrimSpace(item.Headline) == "" &&
			strings.TrimSpace(item.Subtitle) == "" {
			return
		}
		if st.Seo == nil {
			st.Seo = &model.SeoPackage{}
		}
		if strings.TrimSpace(item.Title) != "" {
			st.Seo.SelectedTitle = strings.TrimSpace(item.Title)
		}
		if strings.TrimSpace(item.Description) != "" {
			st.Seo.Description = strings.TrimSpace(item.Description)
		}
		if strings.TrimSpace(item.Headline) != "" {
			st.Seo.ThumbnailHeadline = strings.TrimSpace(item.Headline)
		}
		if strings.TrimSpace(item.Subtitle) != "" {
			st.Seo.ThumbnailSubtitle = strings.TrimSpace(item.Subtitle)
		}
		if strings.TrimSpace(item.ThumbnailPrompt) != "" {
			if st.Seo.ThumbnailLayout == nil {
				st.Seo.ThumbnailLayout = &model.ThumbnailLayout{}
			}
			st.Seo.ThumbnailLayout.Mode = "dynamic_ai"
			st.Seo.ThumbnailLayout.Prompt = strings.TrimSpace(item.ThumbnailPrompt)
		}
	}

	copyParentThumb := thumbMode == "shared" && hasApprovedDynamicThumbnail(parent)
	ensured := make([]*model.ProjectState, 0, len(req.Tracks))
	for _, item := range req.Tracks {
		st, isNew, eErr := o.ensureSingleTrackFromAlbum(ctx, parent.Slug, item.Filename, copyParentThumb)
		if eErr != nil {
			return nil, eErr
		}
		applyConfig(st, item, isNew)
		applyTrackOverrides(st, item)
		if err := model.SaveProjectState(st); err != nil {
			return nil, err
		}
		ensured = append(ensured, st)
	}

	if action == "open" || action == "ensure" {
		return &BatchSingleTracksResult{
			OK:          true,
			Project:     ensured[0],
			Projects:    ensured,
			SharedThumb: copyParentThumb,
		}, nil
	}

	sharedSlug := ""
	if thumbMode == "shared" {
		if hasApprovedDynamicThumbnail(parent) {
			sharedSlug = parent.Slug
		} else if len(ensured) > 0 {
			sharedSlug = ensured[0].Slug
		}
	}

	if action == "schedule_queue" {
		now := time.Now().UTC()
		jobs := make([]model.QueueJob, 0, len(ensured))
		for i, st := range ensured {
			pubISO := normalizeUTCISO(req.Tracks[i].PublishAt)
			pub := st.PublishConfig
			pub.TargetMinutes = 0
			pub.CrossfadeSec = 0
			if pubISO != "" {
				pub.ScheduleAt = pubISO
				pub.PrivacyStatus = "private"
			}
			runISO := now.Add(time.Duration(i) * 5 * time.Minute).Format(time.RFC3339)
			jobs = append(jobs, model.QueueJob{
				Type:                "youtube_publish",
				ProjectSlug:         st.Slug,
				AlbumName:           fmt.Sprintf("%s (1-Track: %s)", parent.Name, st.Name),
				RunAt:               runISO,
				PublishAt:           pubISO,
				PublishConfig:       pub,
				ThumbnailMode:       thumbMode,
				SharedThumbnailSlug: sharedSlug,
				Message:             "Queued 1-track video release",
			})
		}
		added, qErr := o.Queue.AddBatch(jobs)
		if qErr != nil {
			return nil, qErr
		}
		return &BatchSingleTracksResult{
			OK:          true,
			Project:     ensured[0],
			Projects:    ensured,
			Jobs:        added,
			SharedThumb: sharedSlug != "",
		}, nil
	}

	if action == "prepare_only" {
		o.SetOpScoped("tab3_batch", parent.Slug, "running", 5, "tab3_batch", fmt.Sprintf("Preparing %d single-track draft(s) from %q...", len(ensured), parent.Name), "")
		go func() {
			bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
			defer cancel()

			activeSharedSlug := sharedSlug
			if thumbMode == "shared" && !hasApprovedDynamicThumbnail(parent) {
				activeSharedSlug = ""
			}

			for i, st := range ensured {
				pct := float64(i) / float64(maxInt(1, len(ensured))) * 95.0
				o.SetOpScoped("tab3_batch", parent.Slug, "running", pct, "tab3_batch", fmt.Sprintf("Track %d/%d: preparing audio, SEO & thumbnail (%s)...", i+1, len(ensured), st.Name), "")

				item := req.Tracks[i]
				trackPrompt := strings.TrimSpace(item.ThumbnailPrompt)
				if trackPrompt == "" && st.Seo != nil && st.Seo.ThumbnailLayout != nil {
					trackPrompt = strings.TrimSpace(st.Seo.ThumbnailLayout.Prompt)
				}
				if trackPrompt == "" && (st.ThumbnailPresetID == "" || st.ThumbnailPresetID == parent.ThumbnailPresetID) {
					trackPrompt = req.ThumbnailPrompt
				}

				prepSt, pErr := o.PrepareDraft(bgCtx, st.Slug, PrepareRequest{
					TargetMinutes:     0,
					CrossfadeSec:      0,
					ChannelBrandName:  st.PublishConfig.ChannelBrandName,
					ShowSpectrum:      st.PublishConfig.ShowSpectrum,
					MasteringPolish:   st.PublishConfig.MasteringPolish,
					ChannelStyleID:    st.ChannelStyleID,
					SEOPresetID:       st.SEOPresetID,
					ThumbnailPresetID: st.ThumbnailPresetID,
					ThumbnailPrompt:   trackPrompt,
					ArtworkSearchMode: st.PublishConfig.ArtworkSearchMode,
					VideoImageMode:    st.PublishConfig.VideoImageMode,
					VideoImageID:      st.PublishConfig.VideoImageID,
				})
				if pErr != nil {
					o.SetOpScoped("tab3_batch", parent.Slug, "error", 0, "error", "", pErr.Error())
					return
				}
				if strings.TrimSpace(item.Title) != "" || strings.TrimSpace(item.Description) != "" || strings.TrimSpace(item.Headline) != "" || strings.TrimSpace(item.Subtitle) != "" {
					applyTrackOverrides(prepSt, item)
					_ = model.SaveProjectState(prepSt)
				}

				if thumbMode == "shared" && activeSharedSlug != "" {
					if srcSt, sErr := o.GetProject(bgCtx, activeSharedSlug); sErr == nil && hasApprovedDynamicThumbnail(srcSt) {
						if cErr := o.copySharedThumbnail(srcSt, prepSt); cErr == nil {
							_ = model.SaveProjectState(prepSt)
							continue
						}
					}
				}

				if !hasApprovedDynamicThumbnail(prepSt) {
					hl, sub := prepSt.Name, "Original Instrumental Single"
					if prepSt.Seo != nil {
						if prepSt.Seo.ThumbnailHeadline != "" {
							hl = prepSt.Seo.ThumbnailHeadline
						}
						if prepSt.Seo.ThumbnailSubtitle != "" {
							sub = prepSt.Seo.ThumbnailSubtitle
						}
					}
					if updated, tErr := o.RenderThumbnailPreview(bgCtx, prepSt.Slug, ThumbnailPreviewRequest{
						Headline:          hl,
						Subtitle:          sub,
						Prompt:            trackPrompt,
						ChannelStyleID:    prepSt.ChannelStyleID,
						ThumbnailPresetID: prepSt.ThumbnailPresetID,
					}); tErr == nil {
						prepSt = updated
						if thumbMode == "shared" && activeSharedSlug == "" {
							activeSharedSlug = prepSt.Slug
						}
					} else {
						o.Bus.Warnf("pipeline", "Batch single-track thumbnail warning (%s): %v", prepSt.Name, tErr)
					}
				}
			}
			o.SetOpScoped("tab3_batch", parent.Slug, "done", 100, "done", fmt.Sprintf("Prepared %d single-track draft(s) (%s thumbnails).", len(ensured), thumbMode), "")
		}()

		return &BatchSingleTracksResult{
			OK:          true,
			Started:     true,
			Project:     ensured[0],
			Projects:    ensured,
			SharedThumb: thumbMode == "shared",
		}, nil
	}

	return nil, fmt.Errorf("unsupported action %q", req.Action)
}

// GetChannelSchedule merges live/cached YouTube scheduled & recent uploads with queued local jobs.
func (o *Orchestrator) GetChannelSchedule(ctx context.Context, forceRefresh bool) *ChannelScheduleOverview {
	overview := &ChannelScheduleOverview{
		Upcoming:        []ScheduledSlot{},
		RecentPublished: []ScheduledSlot{},
		OccupiedTimes:   []string{},
	}
	now := time.Now().UTC()

	var cat *youtube.ChannelCatalog
	if o.YT != nil {
		synced, err := o.YT.SyncChannelSchedule(ctx, forceRefresh)
		if err == nil && synced != nil {
			cat = synced
			overview.YouTubeSynced = true
			overview.SyncedAt = synced.SyncedAt.UTC().Format(time.RFC3339)
		} else {
			if err != nil {
				overview.YouTubeWarning = err.Error()
			}
			if cached := o.YT.CachedChannelCatalog(); cached != nil {
				cat = cached
				if !cached.SyncedAt.IsZero() {
					overview.SyncedAt = cached.SyncedAt.UTC().Format(time.RFC3339)
				}
			}
		}
	}

	var occupiedTimes []time.Time
	var ytScheduledTimes []time.Time
	addOccupied := func(t time.Time) {
		occupiedTimes = append(occupiedTimes, t.UTC())
	}

	if cat != nil {
		for _, v := range cat.Videos {
			if v.PublishAt != "" {
				if t, err := time.Parse(time.RFC3339, normalizeUTCISO(v.PublishAt)); err == nil {
					tUTC := t.UTC()
					slot := ScheduledSlot{
						ID:           v.ID,
						Source:       "youtube_scheduled",
						Title:        v.Title,
						PublishAt:    tUTC.Format(time.RFC3339),
						UTCLabel:     tUTC.Format("2006-01-02 15:04 UTC"),
						Status:       "scheduled",
						URL:          v.URL,
						ThumbnailURL: v.ThumbnailURL,
						IsUpcoming:   tUTC.After(now.Add(-1 * time.Hour)),
					}
					if slot.IsUpcoming {
						overview.Upcoming = append(overview.Upcoming, slot)
						ytScheduledTimes = append(ytScheduledTimes, tUTC)
						addOccupied(tUTC)
					} else {
						if v.PrivacyStatus != "" {
							slot.Status = v.PrivacyStatus
						}
						overview.RecentPublished = append(overview.RecentPublished, slot)
					}
					continue
				}
			}
			if v.PublishedAt != "" {
				if t, err := time.Parse(time.RFC3339, normalizeUTCISO(v.PublishedAt)); err == nil {
					tUTC := t.UTC()
					status := v.PrivacyStatus
					if status == "" {
						status = "published"
					}
					overview.RecentPublished = append(overview.RecentPublished, ScheduledSlot{
						ID:           v.ID,
						Source:       "youtube_recent",
						Title:        v.Title,
						PublishAt:    tUTC.Format(time.RFC3339),
						UTCLabel:     tUTC.Format("2006-01-02 15:04 UTC"),
						Status:       status,
						URL:          v.URL,
						ThumbnailURL: v.ThumbnailURL,
						IsUpcoming:   false,
					})
					if tUTC.After(now.Add(-24 * time.Hour)) {
						addOccupied(tUTC)
					}
				}
			}
		}
	}

	if o.Queue != nil {
		jobs, _ := o.Queue.List()
		for _, j := range jobs {
			if j.Status == "cancelled" || j.Status == "failed" {
				continue
			}
			iso := normalizeUTCISO(j.PublishAt)
			if iso == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, iso)
			if err != nil {
				continue
			}
			tUTC := t.UTC()
			if j.Status == "completed" && tUTC.Before(now) {
				continue
			}
			addOccupied(tUTC)

			duplicateYT := false
			for _, yt := range ytScheduledTimes {
				diff := tUTC.Sub(yt)
				if diff < 0 {
					diff = -diff
				}
				if diff <= 2*time.Minute {
					duplicateYT = true
					break
				}
			}
			if duplicateYT {
				continue
			}

			title := strings.TrimSpace(j.AlbumName)
			if title == "" {
				title = j.ProjectSlug
			}
			overview.Upcoming = append(overview.Upcoming, ScheduledSlot{
				ID:          j.ID,
				Source:      "local_queue",
				Title:       title,
				PublishAt:   tUTC.Format(time.RFC3339),
				UTCLabel:    tUTC.Format("2006-01-02 15:04 UTC"),
				Status:      j.Status,
				ProjectSlug: j.ProjectSlug,
				IsUpcoming:  tUTC.After(now),
			})
		}
	}

	sort.Slice(overview.Upcoming, func(i, j int) bool {
		return overview.Upcoming[i].PublishAt < overview.Upcoming[j].PublishAt
	})
	sort.Slice(overview.RecentPublished, func(i, j int) bool {
		return overview.RecentPublished[i].PublishAt > overview.RecentPublished[j].PublishAt
	})
	if len(overview.RecentPublished) > 10 {
		overview.RecentPublished = overview.RecentPublished[:10]
	}

	sort.Slice(occupiedTimes, func(i, j int) bool {
		return occupiedTimes[i].Before(occupiedTimes[j])
	})
	var prevOcc string
	for _, t := range occupiedTimes {
		iso := t.UTC().Format(time.RFC3339)
		if iso != prevOcc {
			overview.OccupiedTimes = append(overview.OccupiedTimes, iso)
			prevOcc = iso
		}
	}

	return overview
}

type scheduleRangePreset struct {
	Key   string
	Label string
	Hours []int
}

func scheduleRangePresets() []scheduleRangePreset {
	return []scheduleRangePreset{
		{
			Key:   "morning_utc",
			Label: "Morning / APAC Peak (06:00–12:00 UTC)",
			Hours: []int{7, 9, 11, 6, 8, 10},
		},
		{
			Key:   "daytime_utc",
			Label: "Midday / Focus Workday (12:00–17:00 UTC)",
			Hours: []int{13, 14, 15, 16, 12},
		},
		{
			Key:   "evening_utc",
			Label: "Evening Prime (17:00–22:00 UTC)",
			Hours: []int{17, 18, 20, 21, 19},
		},
		{
			Key:   "late_night_utc",
			Label: "Late Night / Chill (22:00–05:00 UTC)",
			Hours: []int{22, 23, 0, 2, 4, 1, 3},
		},
	}
}

func buildCustomRangeHours(startHour, endHour int) []int {
	if startHour < 0 || startHour > 23 {
		startHour = 8
	}
	if endHour < 0 || endHour > 23 {
		endHour = 14
	}
	var hours []int
	h := startHour
	for i := 0; i < 24; i++ {
		hours = append(hours, h)
		if h == endHour {
			break
		}
		h = (h + 1) % 24
	}
	return hours
}

func rangePresetForKey(key string, startHour, endHour int) (scheduleRangePreset, bool) {
	norm := strings.ToLower(strings.TrimSpace(key))
	if norm == "custom" {
		if startHour < 0 || startHour > 23 {
			startHour = 8
		}
		if endHour < 0 || endHour > 23 {
			endHour = 14
		}
		return scheduleRangePreset{
			Key:   "custom",
			Label: fmt.Sprintf("Custom Window (%02d:00–%02d:00 UTC)", startHour, endHour),
			Hours: buildCustomRangeHours(startHour, endHour),
		}, true
	}
	for _, p := range scheduleRangePresets() {
		if p.Key == norm {
			return p, true
		}
	}
	return scheduleRangePreset{}, false
}

func rangeMetadataForHour(h int) (string, string) {
	switch {
	case h >= 6 && h <= 11:
		return "morning_utc", "Morning / APAC Peak (06:00–12:00 UTC)"
	case h >= 12 && h <= 16:
		return "daytime_utc", "Midday / Focus Workday (12:00–17:00 UTC)"
	case h >= 17 && h <= 21:
		return "evening_utc", "Evening Prime (17:00–22:00 UTC)"
	default:
		return "late_night_utc", "Late Night / Chill (22:00–05:00 UTC)"
	}
}

// SuggestUTCSchedule recommends non-overlapping UTC upload slots tailored to project mood/genre
// while avoiding existing scheduled YouTube uploads and local queue jobs.
func (o *Orchestrator) SuggestUTCSchedule(ctx context.Context, slug string, count int, intervalHours int, startAfterUTC string) ([]UTCScheduleSuggestion, error) {
	suggestions, _, err := o.SuggestUTCScheduleWithOptions(ctx, ScheduleSuggestOptions{
		Slug:          slug,
		Count:         count,
		IntervalHours: intervalHours,
		StartAfterUTC: startAfterUTC,
	})
	return suggestions, err
}

// SuggestUTCScheduleWithOptions recommends collision-free UTC upload slots within the requested time range
// and returns the live ChannelScheduleOverview used to avoid overlaps.
func (o *Orchestrator) SuggestUTCScheduleWithOptions(ctx context.Context, opts ScheduleSuggestOptions) ([]UTCScheduleSuggestion, *ChannelScheduleOverview, error) {
	moodHours := []int{14, 17, 21, 13}
	reasonsByHour := map[int]string{
		0:  "Global overnight calm & US West Coast late evening",
		1:  "Late-night Americas & ambient sleep listening",
		2:  "APAC morning commute + Americas late chill",
		3:  "Asia-Pacific morning study & ambient focus",
		4:  "Tokyo/Seoul workday + late Pacific chill",
		5:  "Asia midday + EU early risers",
		6:  "EU early morning + APAC afternoon chill",
		7:  "EU morning coffee + APAC evening unwind",
		8:  "EU workday start & Southeast Asia night listening",
		9:  "EU mid-morning focus + global instrumental browse",
		10: "EU late-morning deep work & US East pre-dawn",
		11: "US East early morning + EU lunch focus",
		12: "US East morning + EU afternoon focus",
		13: "US morning + EU afternoon workday start",
		14: "High global daytime focus & discovery traffic",
		15: "US East afternoon study & creative flow",
		16: "US midday + EU late-afternoon chill",
		17: "US midday + EU evening peak session start",
		18: "Early evening global unwind transition",
		19: "EU prime evening + US afternoon flow",
		20: "Global evening chill & dinner jazz window",
		21: "US evening + global chill listening peak",
		22: "US prime evening + EU late-night relaxation",
		23: "Late-night US East / nocturnal relaxation peak",
	}

	if opts.Slug != "" {
		if st, err := o.GetProject(ctx, opts.Slug); err == nil && st.MoodProfile != nil {
			moodTxt := strings.ToLower(st.MoodProfile.MainMood + " " + st.MoodProfile.TimeOfDay + " " + st.MoodProfile.GenreCore)
			switch {
			case strings.Contains(moodTxt, "night") || strings.Contains(moodTxt, "midnight") || strings.Contains(moodTxt, "sleep") || strings.Contains(moodTxt, "jazz") || strings.Contains(moodTxt, "lofi") || strings.Contains(moodTxt, "nocturnal"):
				moodHours = []int{21, 23, 18, 14}
			case strings.Contains(moodTxt, "focus") || strings.Contains(moodTxt, "study") || strings.Contains(moodTxt, "morning") || strings.Contains(moodTxt, "work") || strings.Contains(moodTxt, "classical") || strings.Contains(moodTxt, "ambient"):
				moodHours = []int{13, 15, 17, 21}
			}
		}
	}

	overview := o.GetChannelSchedule(ctx, opts.ForceRefresh)
	var occupied []time.Time
	for _, iso := range overview.OccupiedTimes {
		if t, err := time.Parse(time.RFC3339, iso); err == nil {
			occupied = append(occupied, t.UTC())
		}
	}

	minGapHours := opts.MinGapHours
	if minGapHours <= 0 {
		minGapHours = 3
	} else if minGapHours > 24 {
		minGapHours = 24
	}
	minGap := time.Duration(minGapHours) * time.Hour

	isFree := func(cand time.Time) bool {
		for _, occ := range occupied {
			d := cand.Sub(occ)
			if d < 0 {
				d = -d
			}
			if d < minGap {
				return false
			}
		}
		return true
	}

	minStart := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Hour)
	if parsed := normalizeUTCISO(opts.StartAfterUTC); parsed != "" {
		if t, err := time.Parse(time.RFC3339, parsed); err == nil && t.UTC().After(minStart) {
			minStart = t.UTC()
		}
	}

	makeReason := func(h int) string {
		if r, ok := reasonsByHour[h]; ok {
			return r
		}
		return fmt.Sprintf("Balanced global discovery window (%02d:00 UTC)", h)
	}

	selectedPreset, hasSpecificRange := rangePresetForKey(opts.TimeRange, opts.StartHour, opts.EndHour)
	hours := moodHours
	if hasSpecificRange && len(selectedPreset.Hours) > 0 {
		hours = selectedPreset.Hours
	}

	if opts.Count <= 1 {
		var out []UTCScheduleSuggestion
		var picked []time.Time
		alreadyPickedOrBlocked := func(cand time.Time) bool {
			if !isFree(cand) {
				return true
			}
			for _, p := range picked {
				d := cand.Sub(p)
				if d < 0 {
					d = -d
				}
				if d < minGap {
					return true
				}
			}
			return false
		}

		if hasSpecificRange {
			for day := 0; day < 14 && len(out) < 5; day++ {
				baseDay := minStart.AddDate(0, 0, day)
				y, m, d := baseDay.Date()
				for _, h := range hours {
					cand := time.Date(y, m, d, h, 0, 0, 0, time.UTC)
					if cand.Before(minStart) || alreadyPickedOrBlocked(cand) {
						continue
					}
					picked = append(picked, cand)
					out = append(out, UTCScheduleSuggestion{
						PublishAt:  cand.Format(time.RFC3339),
						UTCLabel:   cand.Format("2006-01-02 15:04 UTC"),
						Reason:     makeReason(h),
						TimeRange:  selectedPreset.Key,
						RangeLabel: selectedPreset.Label,
					})
					if len(out) >= 5 {
						break
					}
				}
			}
			return out, overview, nil
		}

		// Auto mode: up to 3 mood-best slots + 1 alternative slot from distinct time ranges (up to 6 total).
		for day := 0; day < 14 && len(out) < 3; day++ {
			baseDay := minStart.AddDate(0, 0, day)
			y, m, d := baseDay.Date()
			for _, h := range hours {
				cand := time.Date(y, m, d, h, 0, 0, 0, time.UTC)
				if cand.Before(minStart) || alreadyPickedOrBlocked(cand) {
					continue
				}
				rKey, rLabel := rangeMetadataForHour(h)
				picked = append(picked, cand)
				out = append(out, UTCScheduleSuggestion{
					PublishAt:  cand.Format(time.RFC3339),
					UTCLabel:   cand.Format("2006-01-02 15:04 UTC"),
					Reason:     "Mood Best · " + makeReason(h),
					TimeRange:  rKey,
					RangeLabel: rLabel,
				})
				if len(out) >= 3 {
					break
				}
			}
		}

		seenRanges := map[string]bool{}
		for _, s := range out {
			if s.TimeRange != "" {
				seenRanges[s.TimeRange] = true
			}
		}
		for _, preset := range scheduleRangePresets() {
			if len(out) >= 6 {
				break
			}
			if seenRanges[preset.Key] {
				continue
			}
			foundAlt := false
			for day := 0; day < 14 && !foundAlt; day++ {
				baseDay := minStart.AddDate(0, 0, day)
				y, m, d := baseDay.Date()
				for _, h := range preset.Hours {
					cand := time.Date(y, m, d, h, 0, 0, 0, time.UTC)
					if cand.Before(minStart) || alreadyPickedOrBlocked(cand) {
						continue
					}
					picked = append(picked, cand)
					out = append(out, UTCScheduleSuggestion{
						PublishAt:  cand.Format(time.RFC3339),
						UTCLabel:   cand.Format("2006-01-02 15:04 UTC"),
						Reason:     "Alt Range · " + makeReason(h),
						TimeRange:  preset.Key,
						RangeLabel: preset.Label,
					})
					seenRanges[preset.Key] = true
					foundAlt = true
					break
				}
			}
		}
		return out, overview, nil
	}

	intervalHours := opts.IntervalHours
	if intervalHours <= 0 {
		intervalHours = 24
	}

	findNextInHours := func(after time.Time, candidateHours []int) (time.Time, bool) {
		for day := 0; day < 14; day++ {
			baseDay := after.AddDate(0, 0, day)
			y, m, d := baseDay.Date()
			var valid []time.Time
			for _, h := range candidateHours {
				cand := time.Date(y, m, d, h, 0, 0, 0, time.UTC)
				if !cand.Before(after) && isFree(cand) {
					valid = append(valid, cand)
				}
			}
			if len(valid) > 0 {
				if hasSpecificRange {
					sort.Slice(valid, func(i, j int) bool { return valid[i].Before(valid[j]) })
				}
				return valid[0], true
			}
		}
		return time.Time{}, false
	}

	cursor, ok := findNextInHours(minStart, hours)
	if !ok {
		cursor = minStart
	}

	out := make([]UTCScheduleSuggestion, 0, opts.Count)
	for i := 0; i < opts.Count; i++ {
		cand := cursor
		if hasSpecificRange {
			if nextRangeCand, found := findNextInHours(cursor, hours); found {
				cand = nextRangeCand
			}
		}
		for !isFree(cand) {
			cand = cand.Add(minGap)
		}
		occupied = append(occupied, cand)
		rKey, rLabel := rangeMetadataForHour(cand.Hour())
		if hasSpecificRange {
			rKey, rLabel = selectedPreset.Key, selectedPreset.Label
		}
		out = append(out, UTCScheduleSuggestion{
			PublishAt:  cand.Format(time.RFC3339),
			UTCLabel:   cand.Format("2006-01-02 15:04 UTC"),
			Reason:     makeReason(cand.Hour()),
			TimeRange:  rKey,
			RangeLabel: rLabel,
		})
		cursor = cand.Add(time.Duration(intervalHours) * time.Hour)
	}
	return out, overview, nil
}

func isSupportedCandidateImageExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	default:
		return false
	}
}

func inferCandidateProvider(filename string) string {
	low := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasPrefix(low, "unsplash"):
		return "unsplash"
	case strings.HasPrefix(low, "pexels"):
		return "pexels"
	default:
		return "local"
	}
}

// ListCandidateFolderImages scans outputs/<slug>/candidates/ on disk and merges each image file
// with any existing ProjectState.Candidates metadata, sorted newest-first.
func (o *Orchestrator) ListCandidateFolderImages(ctx context.Context, slug string) (*CandidateFolderList, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	candDir := filepath.Join(st.OutputDir, "candidates")
	entries, err := os.ReadDir(candDir)
	if err != nil {
		if os.IsNotExist(err) {
			return &CandidateFolderList{
				Folder: candDir,
				Count:  0,
				Items:  []CandidateFolderItem{},
			}, nil
		}
		return nil, err
	}

	byBase := map[string]model.ImageCandidate{}
	byID := map[string]model.ImageCandidate{}
	for _, c := range st.Candidates {
		if base := strings.ToLower(filepath.Base(strings.TrimSpace(c.LocalPath))); base != "" && base != "." {
			byBase[base] = c
		}
		if id := strings.ToLower(strings.TrimSpace(c.ID)); id != "" {
			byID[id] = c
		}
	}

	activeThumbID := strings.ToLower(strings.TrimSpace(st.SelectedImageID))
	activeVideoID := activeThumbID
	if strings.EqualFold(st.PublishConfig.VideoImageMode, "custom_image") && strings.TrimSpace(st.PublishConfig.VideoImageID) != "" {
		activeVideoID = strings.ToLower(strings.TrimSpace(st.PublishConfig.VideoImageID))
	}

	items := make([]CandidateFolderItem, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := filepath.Ext(name)
		if !isSupportedCandidateImageExt(ext) {
			continue
		}
		info, iErr := e.Info()
		if iErr != nil {
			continue
		}

		baseID := strings.TrimSuffix(name, ext)
		item := CandidateFolderItem{
			Filename:    name,
			CandidateID: baseID,
			Provider:    inferCandidateProvider(name),
			PreviewURL:  o.outputURL(st, "candidates", name),
			SizeBytes:   info.Size(),
			ModifiedAt:  info.ModTime().UTC(),
		}

		if c, ok := byBase[strings.ToLower(name)]; ok {
			item.InPool = true
			if c.ID != "" {
				item.CandidateID = c.ID
			}
			if c.Provider != "" {
				item.Provider = c.Provider
			}
			if c.PreviewURL != "" {
				item.PreviewURL = c.PreviewURL
			}
			item.Photographer = c.Photographer
			item.Attribution = c.Attribution
			item.Reason = c.Reason
			item.Score = c.Score
		} else if c, ok := byID[strings.ToLower(baseID)]; ok {
			item.InPool = true
			if c.ID != "" {
				item.CandidateID = c.ID
			}
			if c.Provider != "" {
				item.Provider = c.Provider
			}
			if c.PreviewURL != "" {
				item.PreviewURL = c.PreviewURL
			}
			item.Photographer = c.Photographer
			item.Attribution = c.Attribution
			item.Reason = c.Reason
			item.Score = c.Score
		}

		cidLow := strings.ToLower(item.CandidateID)
		item.IsThumbnail = activeThumbID != "" && cidLow == activeThumbID
		item.IsVideoBG = activeVideoID != "" && cidLow == activeVideoID
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		if !items[i].ModifiedAt.Equal(items[j].ModifiedAt) {
			return items[i].ModifiedAt.After(items[j].ModifiedAt)
		}
		return items[i].Filename < items[j].Filename
	})

	return &CandidateFolderList{
		Folder: candDir,
		Count:  len(items),
		Items:  items,
	}, nil
}

// SelectCandidateFile selects an image file inside outputs/<slug>/candidates/,
// registering it into ProjectState.Candidates if it is not yet in the active pool.
func (o *Orchestrator) SelectCandidateFile(ctx context.Context, slug, filename string, target ...string) (*model.ProjectState, error) {
	raw := strings.TrimSpace(filename)
	clean := filepath.Base(raw)
	if raw == "" || clean == "" || clean == "." || clean == ".." || clean != raw || !isSupportedCandidateImageExt(filepath.Ext(clean)) {
		return nil, fmt.Errorf("invalid candidate filename %q", filename)
	}

	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	fullPath := filepath.Join(st.OutputDir, "candidates", clean)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("candidate file %q not found in candidates folder", clean)
	}

	baseID := strings.TrimSuffix(clean, filepath.Ext(clean))
	matchedID := ""
	idTaken := false
	for _, c := range st.Candidates {
		if strings.EqualFold(filepath.Base(strings.TrimSpace(c.LocalPath)), clean) {
			matchedID = c.ID
			break
		}
		if strings.EqualFold(strings.TrimSpace(c.ID), baseID) {
			idTaken = true
			if strings.TrimSpace(c.LocalPath) == "" {
				matchedID = c.ID
				break
			}
		}
	}

	if matchedID == "" {
		candID := baseID
		if idTaken {
			candID = fmt.Sprintf("folder_%s_%d", model.Slugify(baseID), time.Now().Unix())
		}
		provider := inferCandidateProvider(clean)
		attr := "Local artwork"
		switch provider {
		case "unsplash":
			attr = "Photo on Unsplash"
		case "pexels":
			attr = "Photo on Pexels"
		}
		newCand := model.ImageCandidate{
			ID:          candID,
			Provider:    provider,
			LocalPath:   fullPath,
			PreviewURL:  o.outputURL(st, "candidates", clean),
			Attribution: attr,
			Reason:      "Selected from candidates folder",
		}
		st.Candidates = append([]model.ImageCandidate{newCand}, st.Candidates...)
		if err := model.SaveProjectState(st); err != nil {
			return nil, err
		}
		matchedID = candID
	}

	return o.SelectImage(ctx, slug, matchedID, target...)
}

// SelectImage switches the active artwork candidate instantly without blocking.
// When target is "video", sets the separate plain in-video image without changing or invalidating the YouTube thumbnail.
func (o *Orchestrator) SelectImage(ctx context.Context, slug, candidateID string, target ...string) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	var found *model.ImageCandidate
	for i := range st.Candidates {
		if st.Candidates[i].ID == candidateID {
			found = &st.Candidates[i]
			break
		}
	}
	if found == nil {
		return nil, fmt.Errorf("candidate %q not found", candidateID)
	}
	if len(target) > 0 && strings.EqualFold(strings.TrimSpace(target[0]), "video") {
		st.PublishConfig.VideoImageID = candidateID
		st.PublishConfig.VideoImageMode = "custom_image"
		_ = model.SaveProjectState(st)
		return st, nil
	}

	st.SelectedImageID = candidateID
	st.ThumbnailApproved = false
	if st.Seo != nil {
		matchesCandidateHeadline := func(cur string) bool {
			cleanCur := strings.TrimSpace(cur)
			if cleanCur == "" || strings.EqualFold(cleanCur, strings.TrimSpace(st.Name)) {
				return true
			}
			for _, c := range st.Candidates {
				if c.SuggestedHeadline != "" && strings.EqualFold(cleanCur, strings.TrimSpace(c.SuggestedHeadline)) {
					return true
				}
			}
			return false
		}
		matchesCandidateSubtitle := func(cur string) bool {
			cleanCur := strings.TrimSpace(cur)
			if cleanCur == "" ||
				strings.EqualFold(cleanCur, "Late Night Mix") ||
				strings.EqualFold(cleanCur, "Original Instrumental Single") {
				return true
			}
			for _, c := range st.Candidates {
				if c.SuggestedSubtitle != "" && strings.EqualFold(cleanCur, strings.TrimSpace(c.SuggestedSubtitle)) {
					return true
				}
			}
			return false
		}
		if found.SuggestedHeadline != "" && matchesCandidateHeadline(st.Seo.ThumbnailHeadline) {
			st.Seo.ThumbnailHeadline = found.SuggestedHeadline
		}
		if found.SuggestedSubtitle != "" && matchesCandidateSubtitle(st.Seo.ThumbnailSubtitle) {
			st.Seo.ThumbnailSubtitle = found.SuggestedSubtitle
		}
		catMap := map[string]model.ChannelVideo{}
		for _, v := range st.Seo.RelatedVideos {
			catMap[v.ID] = v
		}
		youtube.EnforceGuards(st.Seo, chaptersForSEO(st), found.Attribution, catMap)
	}
	_ = model.SaveProjectState(st)
	return st, nil
}

// SetVideoImageMode updates how the in-video background artwork is chosen ("thumbnail", "plain_same", or "custom_image").
func (o *Orchestrator) SetVideoImageMode(ctx context.Context, slug, mode string) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	st.PublishConfig.VideoImageMode = normalizeVideoImageMode(mode)
	_ = model.SaveProjectState(st)
	return st, nil
}

func normalizeVideoImageMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "plain_same":
		return "plain_same"
	case "custom_image":
		return "custom_image"
	default:
		return "thumbnail"
	}
}

func isSingleTrackProject(st *model.ProjectState) bool {
	if st == nil || len(st.Tracks) != 1 {
		return false
	}
	if st.PublishConfig.TargetMinutes == 0 {
		return true
	}
	return st.MasterDuration > 0 && st.MasterDuration < 600
}

func chaptersForSEO(st *model.ProjectState) []model.Chapter {
	if isSingleTrackProject(st) && len(st.Chapters) <= 1 {
		return nil
	}
	return st.Chapters
}

// GenerateThumbnailPrompt drafts an editable Dynamic AI layout prompt for the selected image before rendering,
// passing the active Creative Direction Preset's reference images, SEO preset context, and real AlbumMoodProfile to Gemini.
func (o *Orchestrator) GenerateThumbnailPrompt(ctx context.Context, slug string, req ThumbnailPreviewRequest) (string, string, string, *imagery.DynamicPromptSpec, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return "", "", "", nil, err
	}
	artPath := ""
	for _, c := range st.Candidates {
		if c.ID == st.SelectedImageID {
			artPath = c.LocalPath
			break
		}
	}
	if artPath == "" && len(st.Candidates) > 0 {
		artPath = st.Candidates[0].LocalPath
		st.SelectedImageID = st.Candidates[0].ID
	}

	styleID := applyPresetSelection(req.ChannelStyleID, &st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
	styleProf := youtube.LoadChannelProfile(o.Cfg, styleID)

	seoPresetID := applyPresetSelection(req.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
	seoPreset := youtube.GetSEOSkillPreset(o.Cfg.CacheDir, seoPresetID)
	if styleProf == nil && seoPreset != nil {
		styleProf = youtube.ResolveChannelProfileForSEOPreset(o.Cfg, seoPreset)
	}

	presetID := applyPresetSelection(req.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
	thumbPreset := imagery.GetThumbnailPreset(o.Cfg.CacheDir, presetID)
	var refPaths []string
	var presetLabel, presetPrompt string
	if thumbPreset != nil {
		refPaths = imagery.ResolvePresetReferencePaths(o.Cfg.CacheDir, thumbPreset.ReferenceImages)
		presetLabel = thumbPreset.Label
		presetPrompt = thumbPreset.Prompt
	}

	var trackTitles []string
	for _, tr := range st.Tracks {
		if tr.CleanTitle != "" {
			trackTitles = append(trackTitles, tr.CleanTitle)
		}
	}

	hl := strings.TrimSpace(req.Headline)
	if hl == "" && st.Seo != nil {
		hl = st.Seo.ThumbnailHeadline
	}
	if hl == "" {
		hl = st.Name
	}
	sub := strings.TrimSpace(req.Subtitle)
	if sub == "" && st.Seo != nil {
		sub = st.Seo.ThumbnailSubtitle
	}
	selTitle := strings.TrimSpace(req.SelectedTitle)
	if selTitle == "" && st.Seo != nil {
		selTitle = st.Seo.SelectedTitle
	}
	userDraft := strings.TrimSpace(req.Prompt)
	if userDraft == "" && st.Seo != nil && st.Seo.ThumbnailLayout != nil {
		userDraft = strings.TrimSpace(st.Seo.ThumbnailLayout.Prompt)
	}

	o.SetOpScoped("tab3_thumb", st.Slug, "running", 35, "tab3_thumb", fmt.Sprintf("Drafting editable layout prompt via %s...", o.Cfg.AgyModel), "")
	promptText, recHeadline, recSubtitle, spec, err := imagery.GenerateDynamicThumbnailPrompt(ctx, o.Bus, o.Agy, imagery.DynamicThumbnailRequest{
		ImagePath:           artPath,
		AlbumName:           st.Name,
		ChannelBrand:        st.PublishConfig.ChannelBrandName,
		Headline:            hl,
		Subtitle:            sub,
		SelectedTitle:       selTitle,
		Tracks:              trackTitles,
		Prompt:              userDraft,
		PresetLabel:         presetLabel,
		PresetPrompt:        presetPrompt,
		SEOPreset:           seoPreset,
		ReferenceImagePaths: refPaths,
		MoodProfile:         st.MoodProfile,
		StyleProfile:        styleProf,
	})
	if err != nil {
		o.SetOpScoped("tab3_thumb", st.Slug, "error", 0, "error", "", err.Error())
		return "", "", "", nil, err
	}

	if st.Seo == nil {
		st.Seo = &model.SeoPackage{}
	}
	if st.Seo.ThumbnailLayout == nil {
		st.Seo.ThumbnailLayout = &model.ThumbnailLayout{}
	}
	st.Seo.ThumbnailLayout.Mode = "dynamic_ai"
	st.Seo.ThumbnailLayout.Prompt = promptText
	_ = model.SaveProjectState(st)
	o.SetOpScoped("tab3_thumb", st.Slug, "done", 100, "done", "Drafted editable thumbnail layout prompt.", "")
	return promptText, recHeadline, recSubtitle, spec, nil
}

// RenderThumbnailPreview renders a Dynamic AI 1280x720 thumbnail using Gemini + headless Chrome
// (with active preset reference images & album mood) and marks ThumbnailApproved=true.
func (o *Orchestrator) RenderThumbnailPreview(ctx context.Context, slug string, req ThumbnailPreviewRequest) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	if st.Seo == nil {
		st.Seo = &model.SeoPackage{}
	}
	if strings.TrimSpace(req.Headline) != "" {
		st.Seo.ThumbnailHeadline = req.Headline
	}
	if strings.TrimSpace(req.Subtitle) != "" {
		st.Seo.ThumbnailSubtitle = req.Subtitle
	}
	if strings.TrimSpace(req.SelectedTitle) != "" {
		st.Seo.SelectedTitle = strings.TrimSpace(req.SelectedTitle)
	}
	st.Seo.DurationBadge = ""
	if st.Seo.ThumbnailLayout == nil {
		st.Seo.ThumbnailLayout = &model.ThumbnailLayout{}
	}
	st.Seo.ThumbnailLayout.Mode = "dynamic_ai"
	if strings.TrimSpace(req.Prompt) != "" {
		st.Seo.ThumbnailLayout.Prompt = strings.TrimSpace(req.Prompt)
	}

	_ = applyPresetSelection(req.SEOPresetID, &st.SEOPresetID, &st.PublishConfig.SEOPresetID)
	presetID := applyPresetSelection(req.ThumbnailPresetID, &st.ThumbnailPresetID, &st.PublishConfig.ThumbnailPresetID)
	if strings.TrimSpace(req.ThumbnailPresetID) == "__default__" && strings.TrimSpace(req.Prompt) == "" {
		st.Seo.ThumbnailLayout.Prompt = ""
	}
	thumbPreset := imagery.GetThumbnailPreset(o.Cfg.CacheDir, presetID)

	styleID := applyPresetSelection(req.ChannelStyleID, &st.ChannelStyleID, &st.PublishConfig.ChannelStyleID)
	styleProf := youtube.LoadChannelProfile(o.Cfg, styleID)

	o.SetOpScoped("tab3_thumb", st.Slug, "running", 25, "tab3_thumb", fmt.Sprintf("Prompting %s to compose Dynamic AI thumbnail...", o.Cfg.AgyModel), "")
	if err := o.renderDynamicThumb(ctx, st, styleProf, thumbPreset); err != nil {
		o.SetOpScoped("tab3_thumb", st.Slug, "error", 0, "error", "", err.Error())
		return nil, err
	}
	_ = model.SaveProjectState(st)
	o.SetOpScoped("tab3_thumb", st.Slug, "done", 100, "done", "Dynamic AI thumbnail rendered & approved (1280x720).", "")
	return st, nil
}

func (o *Orchestrator) renderDynamicThumb(ctx context.Context, st *model.ProjectState, styleProf *model.ChannelStyleProfile, thumbPreset *model.ThumbnailPreset) error {
	artPath := ""
	for _, c := range st.Candidates {
		if c.ID == st.SelectedImageID {
			artPath = c.LocalPath
			break
		}
	}
	if artPath == "" && len(st.Candidates) > 0 {
		artPath = st.Candidates[0].LocalPath
		st.SelectedImageID = st.Candidates[0].ID
	}

	seoPreset := youtube.GetSEOSkillPreset(o.Cfg.CacheDir, st.SEOPresetID)
	hl, sub := st.Name, "Late Night Mix"
	selTitle := ""
	userPrompt := ""
	if st.Seo != nil {
		if st.Seo.ThumbnailHeadline != "" {
			hl = st.Seo.ThumbnailHeadline
		}
		if st.Seo.ThumbnailSubtitle != "" {
			sub = st.Seo.ThumbnailSubtitle
		}
		selTitle = st.Seo.SelectedTitle
		if st.Seo.ThumbnailLayout != nil {
			userPrompt = st.Seo.ThumbnailLayout.Prompt
		}
	}
	var refPaths []string
	var presetLabel, presetPrompt string
	if thumbPreset != nil {
		refPaths = imagery.ResolvePresetReferencePaths(o.Cfg.CacheDir, thumbPreset.ReferenceImages)
		presetLabel = thumbPreset.Label
		presetPrompt = thumbPreset.Prompt
	}

	var trackTitles []string
	for _, tr := range st.Tracks {
		if tr.CleanTitle != "" {
			trackTitles = append(trackTitles, tr.CleanTitle)
		}
	}

	outPath := filepath.Join(st.OutputDir, "thumbnail_preview.jpg")
	htmlPath := filepath.Join(st.OutputDir, "thumbnail_dynamic.html")
	notes, recHeadline, err := imagery.GenerateDynamicThumbnail(ctx, o.Cfg, o.Bus, o.Agy, imagery.DynamicThumbnailRequest{
		ImagePath:           artPath,
		AlbumName:           st.Name,
		ChannelBrand:        st.PublishConfig.ChannelBrandName,
		Headline:            hl,
		Subtitle:            sub,
		SelectedTitle:       selTitle,
		Tracks:              trackTitles,
		Prompt:              userPrompt,
		PresetLabel:         presetLabel,
		PresetPrompt:        presetPrompt,
		SEOPreset:           seoPreset,
		ReferenceImagePaths: refPaths,
		MoodProfile:         st.MoodProfile,
		StyleProfile:        styleProf,
		OutPath:             outPath,
		HTMLOutPath:         htmlPath,
	})
	if err != nil {
		return err
	}
	if st.Seo == nil {
		st.Seo = &model.SeoPackage{}
	}
	if st.Seo.ThumbnailLayout == nil {
		st.Seo.ThumbnailLayout = &model.ThumbnailLayout{}
	}
	st.Seo.ThumbnailLayout.Mode = "dynamic_ai"
	st.Seo.ThumbnailLayout.DesignNotes = notes
	if st.Seo.ThumbnailHeadline == "" && recHeadline != "" {
		st.Seo.ThumbnailHeadline = recHeadline
	}
	st.ThumbnailPath = outPath
	st.ThumbnailPreview = fmt.Sprintf("%s?t=%d", o.outputURL(st, "thumbnail_preview.jpg"), time.Now().Unix())
	st.ThumbnailApproved = true
	return nil
}

func hasApprovedDynamicThumbnail(st *model.ProjectState) bool {
	if st == nil || st.ThumbnailPath == "" {
		return false
	}
	info, err := os.Stat(st.ThumbnailPath)
	if err != nil || info.Size() == 0 {
		return false
	}
	if st.ThumbnailApproved {
		return true
	}
	// Treat existing legacy dynamic thumbnails already rendered to disk as approved.
	return st.Seo != nil && st.Seo.ThumbnailLayout != nil && strings.EqualFold(st.Seo.ThumbnailLayout.Mode, "dynamic_ai")
}

func (o *Orchestrator) resolveVideoSlides(st *model.ProjectState, pub model.PublishConfig) (string, []video.SlideSegment) {
	existsFile := func(p string) bool {
		if p == "" {
			return false
		}
		info, err := os.Stat(p)
		return err == nil && info.Size() > 0
	}
	findCandPath := func(id string) string {
		if id == "" {
			return ""
		}
		for _, c := range st.Candidates {
			if c.ID == id && existsFile(c.LocalPath) {
				return c.LocalPath
			}
		}
		return ""
	}
	firstCandPath := func() string {
		for _, c := range st.Candidates {
			if existsFile(c.LocalPath) {
				return c.LocalPath
			}
		}
		return ""
	}

	hasThumb := existsFile(st.ThumbnailPath)
	mode := normalizeVideoImageMode(pub.VideoImageMode)

	artPath := ""
	switch mode {
	case "custom_image":
		artPath = findCandPath(pub.VideoImageID)
		if artPath == "" {
			artPath = findCandPath(st.SelectedImageID)
		}
		if artPath == "" {
			artPath = firstCandPath()
		}
		if artPath == "" && hasThumb {
			artPath = st.ThumbnailPath
		}
	case "plain_same":
		artPath = findCandPath(st.SelectedImageID)
		if artPath == "" {
			artPath = firstCandPath()
		}
		if artPath == "" && hasThumb {
			artPath = st.ThumbnailPath
		}
	default: // "thumbnail"
		if hasThumb {
			artPath = st.ThumbnailPath
		}
		if artPath == "" {
			artPath = findCandPath(st.SelectedImageID)
		}
		if artPath == "" {
			artPath = firstCandPath()
		}
	}

	if !pub.ChangeImagePerTrack || len(st.Candidates) <= 1 {
		return artPath, nil
	}

	byID := map[string]model.ImageCandidate{}
	for _, c := range st.Candidates {
		byID[c.ID] = c
	}

	usePlainSlides := mode == "plain_same" || mode == "custom_image"
	var paths []string
	seen := map[string]bool{}
	addPath := func(p string) {
		if p == "" || seen[p] {
			return
		}
		if existsFile(p) {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	addCandidate := func(c model.ImageCandidate) {
		if !usePlainSlides && hasThumb && c.ID == st.SelectedImageID {
			addPath(st.ThumbnailPath)
			return
		}
		addPath(c.LocalPath)
	}

	if len(pub.VideoImageIDs) > 0 {
		for _, id := range pub.VideoImageIDs {
			if c, ok := byID[id]; ok {
				addCandidate(c)
			}
		}
	} else {
		if mode == "custom_image" {
			if c, ok := byID[pub.VideoImageID]; ok {
				addCandidate(c)
			}
		}
		if c, ok := byID[st.SelectedImageID]; ok {
			addCandidate(c)
		}
		for _, c := range st.Candidates {
			addCandidate(c)
		}
	}
	if len(paths) == 0 && artPath != "" {
		paths = []string{artPath}
	}
	slides := video.BuildSlideSegments(paths, st.Chapters, st.MasterDuration)
	return artPath, slides
}

// RenderVideoOnly renders the final 1080p MP4 (single static artwork or changing picture every music change) without uploading to YouTube.
func (o *Orchestrator) RenderVideoOnly(ctx context.Context, slug string, pub model.PublishConfig) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	taskCtx, finish, tErr := o.BeginProjectTask(ctx, st.Slug, "tab3_render")
	if tErr != nil {
		return st, tErr
	}
	defer finish()
	return o.renderVideoLocked(taskCtx, st.Slug, pub, "render")
}

func (o *Orchestrator) renderVideoLocked(ctx context.Context, slug string, pub model.PublishConfig, lastAction string) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	if st.MasterAudioPath == "" {
		return nil, fmt.Errorf("run Prepare Draft first before rendering video")
	}
	pub.VideoImageMode = normalizeVideoImageMode(pub.VideoImageMode)
	isPlainVideo := pub.VideoImageMode == "plain_same" || pub.VideoImageMode == "custom_image"
	if !hasApprovedDynamicThumbnail(st) && (lastAction != "render" || !isPlainVideo) {
		return nil, fmt.Errorf("generate and approve a Dynamic AI thumbnail first before rendering")
	}

	artPath, slides := o.resolveVideoSlides(st, pub)
	if artPath == "" && len(slides) == 0 {
		return nil, fmt.Errorf("no artwork image available for rendering; pick or upload an image first")
	}

	modeMsg := "static 1080p MP4"
	if pub.ChangeImagePerTrack {
		modeMsg = "multi-image 1080p MP4 (image changes per track)"
	} else if pub.VideoImageMode == "plain_same" {
		modeMsg = "plain-image 1080p MP4 (no text overlay)"
	} else if pub.VideoImageMode == "custom_image" {
		modeMsg = "separate plain-image 1080p MP4"
	}
	o.SetOpScoped("tab3_render", st.Slug, "running", 1, "init", fmt.Sprintf("Rendering %s for %q (0%%)...", modeMsg, st.Name), "")

	st.PublishConfig = pub
	SyncProjectPresetsFromPublishConfig(st)
	st.LastAction = lastAction
	st.Status = "rendering"
	st.LastError = ""
	st.FailedStage = ""
	st.SessionInterrupted = false
	st.InterruptedStage = ""
	_ = model.SaveProjectState(st)

	videoOut := filepath.Join(st.OutputDir, st.Slug+"_final.mp4")

	brandName := st.PublishConfig.ChannelBrandName
	if isPlainVideo || (artPath != "" && artPath == st.ThumbnailPath) {
		brandName = ""
	}

	var lastSSE time.Time
	lastSSEPct := -1.0
	_, err = video.RenderAtmosphericVideo(ctx, o.Cfg, o.Bus, video.RenderOptions{
		ArtworkPath:      artPath,
		Slides:           slides,
		AudioPath:        st.MasterAudioPath,
		TotalDurationSec: st.MasterDuration,
		OutDir:           st.OutputDir,
		OutputPath:       videoOut,
		ChannelBrandName: brandName,
		ShowSpectrum:     st.PublishConfig.ShowSpectrum,
		OnProgress: func(p video.RenderProgress) {
			pct := math.Min(99.0, math.Max(1.0, math.Round(p.Percent*10)/10))
			msg := video.FormatRenderProgressMessage(p)
			now := time.Now()
			o.mu.Lock()
			o.ops["tab3_render"] = model.OperationStatus{
				Step:      "tab3_render",
				Slug:      st.Slug,
				State:     "running",
				Progress:  pct,
				Message:   msg,
				UpdatedAt: now.UTC(),
			}
			o.mu.Unlock()
			if p.Finalizing || lastSSEPct < 0 || now.Sub(lastSSE) >= 1500*time.Millisecond || (math.Floor(pct) >= math.Floor(lastSSEPct)+1 && now.Sub(lastSSE) >= 700*time.Millisecond) {
				lastSSE = now
				lastSSEPct = pct
				o.Bus.Emit(logbus.Event{
					Level:    "progress",
					Source:   "op:tab3_render",
					Stage:    "encode_progress",
					Progress: pct,
					Message:  msg,
				})
			}
		},
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			if st.MasterAudioPath != "" {
				st.Status = "draft_ready"
			} else {
				st.Status = "discovered"
			}
			st.LastError = "Render cancelled"
			st.FailedStage = "render"
			o.refreshProjectRuntimeStatus(st)
			_ = model.SaveProjectState(st)
			o.SetOpScoped("tab3_render", st.Slug, "error", 0, "cancelled", "", "Render cancelled")
			return st, err
		}
		st.Status = "error"
		st.LastError = err.Error()
		st.FailedStage = "render"
		o.refreshProjectRuntimeStatus(st)
		_ = model.SaveProjectState(st)
		o.SetOpScoped("tab3_render", st.Slug, "error", 0, "error", "", err.Error())
		return st, err
	}
	st.VideoPath = videoOut
	o.refreshProjectRuntimeStatus(st)
	st.Status = "rendered"
	st.LastError = ""
	st.FailedStage = ""
	_ = model.SaveProjectState(st)
	o.SetOpScoped("tab3_render", st.Slug, "done", 100, "done", fmt.Sprintf("100%% — Video ready (%.1f MB) — Publish Only enabled.", st.VideoSizeMB), "")
	return st, nil
}

// PublishOnly uploads an already-rendered 1080p MP4 via YouTube Data API v3 and applies Studio enhancements.
func (o *Orchestrator) PublishOnly(ctx context.Context, slug string, pub model.PublishConfig) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	taskCtx, finish, tErr := o.BeginProjectTask(ctx, st.Slug, "tab3_publish")
	if tErr != nil {
		return st, tErr
	}
	defer finish()
	return o.publishOnlyLocked(taskCtx, st.Slug, pub, "publish_only")
}

func (o *Orchestrator) publishOnlyLocked(ctx context.Context, slug string, pub model.PublishConfig, lastAction string) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	if !st.VideoReady || st.VideoPath == "" {
		return nil, fmt.Errorf("rendered video not found; run Render Only first")
	}
	if st.Seo == nil {
		return nil, fmt.Errorf("SEO metadata is missing")
	}
	if !hasApprovedDynamicThumbnail(st) {
		return nil, fmt.Errorf("generate and approve a Dynamic AI thumbnail first before publishing")
	}

	// Always enforce YouTube Studio character guardrails right before uploading.
	catMap := map[string]model.ChannelVideo{}
	for _, v := range st.Seo.RelatedVideos {
		catMap[v.ID] = v
	}
	attr, _ := selectedCandidate(st)
	youtube.EnforceGuards(st.Seo, chaptersForSEO(st), attr, catMap)

	st.PublishConfig = pub
	SyncProjectPresetsFromPublishConfig(st)
	st.LastAction = lastAction
	st.Status = "publishing"
	st.LastError = ""
	st.FailedStage = ""
	st.SessionInterrupted = false
	st.InterruptedStage = ""
	_ = model.SaveProjectState(st)

	o.SetOpScoped("tab3_publish", st.Slug, "running", 40, "tab3_publish", "Uploading pre-rendered MP4 to YouTube Data API v3...", "")
	videoID, videoURL, apiDisclosed, err := o.YT.UploadVideo(ctx, st.VideoPath, st.ThumbnailPath, st.Seo, st.PublishConfig)
	if err != nil {
		st.Status = "error"
		st.LastError = err.Error()
		st.FailedStage = "publish"
		o.refreshProjectRuntimeStatus(st)
		_ = model.SaveProjectState(st)
		o.SetOpScoped("tab3_publish", st.Slug, "error", 0, "error", "", err.Error())
		return st, err
	}
	st.YouTubeVideoID = videoID
	st.YouTubeURL = videoURL
	_ = model.SaveProjectState(st)

	return o.applyStudioEnhancementsLocked(ctx, st, apiDisclosed)
}

func (o *Orchestrator) applyStudioEnhancementsLocked(ctx context.Context, st *model.ProjectState, apiDisclosed bool) (*model.ProjectState, error) {
	o.SetOpScoped("tab3_publish", st.Slug, "running", 88, "tab3_publish", "Applying End Screens, Info Cards & Studio settings...", "")
	debugDir := filepath.Join(st.OutputDir, "studio_debug")
	rodPub := st.PublishConfig
	if apiDisclosed {
		rodPub.AIDisclosure = false
	}
	st.StudioReport = o.Rod.ApplyStudioEnhancements(ctx, st.YouTubeVideoID, st.Seo, rodPub, st.MasterDuration, debugDir)
	if st.StudioReport != nil {
		if apiDisclosed {
			st.StudioReport.DisclosureStatus = "applied (YouTube API)"
		}
		if (st.StudioReport.VideoLanguageStatus == "" || st.StudioReport.VideoLanguageStatus == "skipped") &&
			youtube.ResolveVideoLanguage(st.PublishConfig) != "" {
			st.StudioReport.VideoLanguageStatus = "applied (YouTube API)"
		}
	}
	if studioErrs := studioReportErrors(st.StudioReport); len(studioErrs) > 0 {
		errSummary := strings.Join(studioErrs, "; ")
		st.Status = "published"
		st.LastError = "Studio automation warnings: " + errSummary
		st.FailedStage = "studio_enhance"
		o.refreshProjectRuntimeStatus(st)
		_ = model.SaveProjectState(st)
		o.SetOpScoped("tab3_publish", st.Slug, "done", 100, "done", fmt.Sprintf("Uploaded %s (Studio step had warnings — click Retry Failed Step to re-apply Studio enhancements).", st.YouTubeURL), "")
		return st, nil
	}
	st.Status = "published"
	st.LastError = ""
	st.FailedStage = ""
	o.refreshProjectRuntimeStatus(st)
	_ = model.SaveProjectState(st)
	o.SetOpScoped("tab3_publish", st.Slug, "done", 100, "done", "Published "+st.YouTubeURL, "")
	return st, nil
}

func studioReportErrors(r *model.StudioEnhancementReport) []string {
	if r == nil {
		return nil
	}
	checks := []struct{ label, status string }{
		{"End screen", r.EndScreenStatus},
		{"Info cards", r.InfoCardsStatus},
		{"Pinned comment", r.PinCommentStatus},
		{"Schedule", r.ScheduleStatus},
		{"AI disclosure", r.DisclosureStatus},
		{"Video language", r.VideoLanguageStatus},
		{"Paid promotion", r.PaidPromoStatus},
		{"Comment moderation", r.CommentModerationStatus},
	}
	var errs []string
	for _, c := range checks {
		low := strings.ToLower(c.status)
		if strings.Contains(low, "error") || strings.Contains(low, "fail") || strings.Contains(low, "timeout") {
			errs = append(errs, c.label+": "+c.status)
		}
	}
	return errs
}

// ApproveAndPublish renders the final 1080p MP4, uploads via YouTube API v3, and runs Studio automation.
func (o *Orchestrator) ApproveAndPublish(ctx context.Context, slug string, pub model.PublishConfig) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	taskCtx, finish, tErr := o.BeginProjectTask(ctx, st.Slug, "tab3_publish")
	if tErr != nil {
		return st, tErr
	}
	defer finish()

	st, err = o.renderVideoLocked(taskCtx, st.Slug, pub, "render_and_publish")
	if err != nil {
		o.SetOpScoped("tab3_publish", st.Slug, "error", 0, "error", "", err.Error())
		return st, err
	}
	return o.publishOnlyLocked(taskCtx, st.Slug, pub, "render_and_publish")
}

// RetryFailedStep executes the exact recovery action for the 4th YouTube drafting button:
// - failed Studio enhancement after upload -> retries Studio automation only (no duplicate upload)
// - failed/interrupted publish with ready MP4 -> retries Publish Only (no re-render)
// - failed/interrupted render -> cleans partial MP4 and re-renders (or Render & Publish if that was the last action).
func (o *Orchestrator) RetryFailedStep(ctx context.Context, slug string, pub model.PublishConfig) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}

	// 1. Studio automation failed after video was already uploaded -> retry Studio only (never double-upload!).
	if st.FailedStage == "studio_enhance" && st.YouTubeVideoID != "" {
		taskCtx, finish, tErr := o.BeginProjectTask(ctx, st.Slug, "tab3_publish")
		if tErr != nil {
			return st, tErr
		}
		defer finish()
		st.PublishConfig = pub
		SyncProjectPresetsFromPublishConfig(st)
		return o.applyStudioEnhancementsLocked(taskCtx, st, false)
	}

	// 2. Upload failed after MP4 already finished rendering -> retry Publish Only directly!
	if (st.FailedStage == "publish" || st.InterruptedStage == "publishing") && st.VideoReady {
		return o.PublishOnly(ctx, slug, pub)
	}

	// 3. Render failed/interrupted -> clean partial MP4 artifacts and re-run the intended action from 0%.
	wantPublish := st.LastAction == "render_and_publish"
	if _, rErr := o.ResetProjectSession(ctx, slug, "render"); rErr != nil {
		return nil, rErr
	}
	if wantPublish {
		return o.ApproveAndPublish(ctx, slug, pub)
	}
	return o.RenderVideoOnly(ctx, slug, pub)
}

func (o *Orchestrator) runQueueJob(ctx context.Context, job *model.QueueJob, progress func(pct float64, msg string)) error {
	pub := job.PublishConfig
	if strings.TrimSpace(job.PublishAt) != "" {
		pub.ScheduleAt = strings.TrimSpace(job.PublishAt)
	}
	if strings.TrimSpace(pub.ChannelBrandName) == "" {
		pub.ChannelBrandName = o.Cfg.ChannelBrandName
	}

	slug := job.ProjectSlug
	if job.Type == "album_generate_and_publish" {
		if len(job.GenerateRaw) == 0 {
			return fmt.Errorf("missing generate_req payload")
		}
		var genReq GenerateAlbumRequest
		if err := json.Unmarshal(job.GenerateRaw, &genReq); err != nil {
			return fmt.Errorf("decode generate_req: %w", err)
		}
		progress(15, "Composing & synthesizing album tracks locally...")
		st, err := o.GenerateAlbum(ctx, genReq)
		if err != nil {
			return err
		}
		slug = st.Slug
	}

	if slug == "" {
		return fmt.Errorf("project_slug is required")
	}

	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return err
	}
	// Preserve saved project presets/options when queue jobs omit them.
	if strings.TrimSpace(pub.ThumbnailPresetID) == "" {
		if st.ThumbnailPresetID != "" {
			pub.ThumbnailPresetID = st.ThumbnailPresetID
		} else {
			pub.ThumbnailPresetID = st.PublishConfig.ThumbnailPresetID
		}
	}
	if strings.TrimSpace(pub.SEOPresetID) == "" {
		if st.SEOPresetID != "" {
			pub.SEOPresetID = st.SEOPresetID
		} else {
			pub.SEOPresetID = st.PublishConfig.SEOPresetID
		}
	}
	if strings.TrimSpace(pub.ChannelStyleID) == "" {
		if st.ChannelStyleID != "" {
			pub.ChannelStyleID = st.ChannelStyleID
		} else {
			pub.ChannelStyleID = st.PublishConfig.ChannelStyleID
		}
	}
	if strings.TrimSpace(pub.ArtworkSearchMode) == "" {
		pub.ArtworkSearchMode = st.PublishConfig.ArtworkSearchMode
	}
	if strings.TrimSpace(pub.VideoImageMode) == "" {
		pub.VideoImageMode = st.PublishConfig.VideoImageMode
	}
	if strings.TrimSpace(pub.VideoImageID) == "" {
		pub.VideoImageID = st.PublishConfig.VideoImageID
	}
	if strings.TrimSpace(pub.PlaylistID) == "" {
		pub.PlaylistID = st.PublishConfig.PlaylistID
	}
	if st.SourceTrackPath != "" || isSingleTrackProject(st) {
		pub.TargetMinutes = 0
		pub.CrossfadeSec = 0
	}

	if st.MasterAudioPath == "" || st.Seo == nil {
		progress(45, fmt.Sprintf("Preparing audio, mood-matched artwork & SEO draft for %s...", st.Name))
		if !isSingleTrackProject(st) && len(st.Tracks) > 1 && pub.CrossfadeSec <= 0 {
			pub.CrossfadeSec = 5.0
		}
		if !isSingleTrackProject(st) && len(st.Tracks) > 1 && pub.TargetMinutes == 0 && st.PublishConfig.TargetMinutes > 0 {
			pub.TargetMinutes = st.PublishConfig.TargetMinutes
		}
		st, err = o.PrepareDraft(ctx, st.Slug, PrepareRequest{
			TargetMinutes:     pub.TargetMinutes,
			CrossfadeSec:      pub.CrossfadeSec,
			ChannelBrandName:  pub.ChannelBrandName,
			ShowSpectrum:      pub.ShowSpectrum,
			MasteringPolish:   pub.MasteringPolish,
			ChannelStyleID:    pub.ChannelStyleID,
			SEOPresetID:       pub.SEOPresetID,
			ThumbnailPresetID: pub.ThumbnailPresetID,
			VideoImageMode:    pub.VideoImageMode,
			VideoImageID:      pub.VideoImageID,
		})
		if err != nil {
			return err
		}
	}

	if !hasApprovedDynamicThumbnail(st) && strings.EqualFold(job.ThumbnailMode, "shared") && job.SharedThumbnailSlug != "" && job.SharedThumbnailSlug != st.Slug {
		if srcSt, sErr := o.GetProject(ctx, job.SharedThumbnailSlug); sErr == nil && hasApprovedDynamicThumbnail(srcSt) {
			if cErr := o.copySharedThumbnail(srcSt, st); cErr == nil {
				_ = model.SaveProjectState(st)
				progress(62, fmt.Sprintf("Reused shared Dynamic AI thumbnail from %s.", srcSt.Name))
			}
		}
	}

	// Scheduled Queue unattended runs auto-generate the Dynamic AI thumbnail using the project's saved preset (or adaptive editorial if none).
	if !hasApprovedDynamicThumbnail(st) {
		progress(60, fmt.Sprintf("Composing Dynamic AI thumbnail for %s...", st.Name))
		presetID := strings.TrimSpace(pub.ThumbnailPresetID)
		if presetID == "" {
			presetID = strings.TrimSpace(st.ThumbnailPresetID)
		}
		if presetID == "" {
			presetID = strings.TrimSpace(st.PublishConfig.ThumbnailPresetID)
		}
		hl, sub := st.Name, "Late Night Mix"
		if isSingleTrackProject(st) {
			sub = "Original Instrumental Single"
		}
		if st.Seo != nil {
			if st.Seo.ThumbnailHeadline != "" {
				hl = st.Seo.ThumbnailHeadline
			}
			if st.Seo.ThumbnailSubtitle != "" {
				sub = st.Seo.ThumbnailSubtitle
			}
		}
		st, err = o.RenderThumbnailPreview(ctx, st.Slug, ThumbnailPreviewRequest{
			Headline:          hl,
			Subtitle:          sub,
			ChannelStyleID:    pub.ChannelStyleID,
			ThumbnailPresetID: presetID,
		})
		if err != nil {
			return fmt.Errorf("auto-generate scheduled dynamic thumbnail: %w", err)
		}
	}

	progress(75, fmt.Sprintf("Rendering & uploading %s...", st.Name))
	out, err := o.ApproveAndPublish(ctx, st.Slug, pub)
	if err != nil {
		return err
	}
	progress(100, "Published "+out.YouTubeURL)
	return nil
}

func (o *Orchestrator) lookupNicheAndCatalog(ctx context.Context, albumName string) ([]string, *youtube.ChannelCatalog) {
	var nicheKW []string
	var catalog *youtube.ChannelCatalog
	if o.Cfg.CheckHealth().YouTubeToken {
		if kw, err := o.YT.ResearchNicheKeywords(ctx, albumName+" music mix"); err == nil {
			nicheKW = kw
		} else {
			o.Bus.Warnf("youtube", "Niche keyword lookup skipped: %v", err)
		}
		if cat, err := o.YT.SyncChannelCatalog(ctx); err == nil {
			catalog = cat
		} else {
			o.Bus.Warnf("youtube", "Channel catalog sync skipped: %v", err)
		}
	}
	return nicheKW, catalog
}

func selectedCandidate(st *model.ProjectState) (string, *model.ImageCandidate) {
	for i := range st.Candidates {
		if st.Candidates[i].ID == st.SelectedImageID {
			return st.Candidates[i].Attribution, &st.Candidates[i]
		}
	}
	return "", nil
}

func scanLocalAudioFiles(dir string) ([]string, float64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0
	}
	var files []string
	var totalBytes int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		switch ext {
		case ".wav", ".mp3", ".flac", ".m4a", ".aac", ".ogg":
			files = append(files, e.Name())
			if info, err := e.Info(); err == nil {
				totalBytes += info.Size()
			}
		}
	}
	return files, float64(totalBytes) / (1024 * 1024)
}

func copyProjectDir(srcDir, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		in, err := os.Open(filepath.Join(srcDir, e.Name()))
		if err != nil {
			return err
		}
		out, err := os.Create(filepath.Join(dstDir, e.Name()))
		if err != nil {
			_ = in.Close()
			return err
		}
		_, cpErr := io.Copy(out, in)
		_ = in.Close()
		_ = out.Close()
		if cpErr != nil {
			return cpErr
		}
	}
	return nil
}

func sanitizeFolderName(name string) string {
	name = strings.TrimSpace(name)
	for _, bad := range []string{"\\", "/", ":", "*", "?", "\"", "<", ">", "|"} {
		name = strings.ReplaceAll(name, bad, " ")
	}
	return strings.TrimSpace(strings.Join(strings.Fields(name), " "))
}

// NormalizeAlbumTrackFilenames closes numbering gaps in projects/<Album>/ after manual track deletions
// by renaming audio files sequentially (01 - Title.ext, 02 - Title.ext, ...).
func (o *Orchestrator) NormalizeAlbumTrackFilenames(ctx context.Context, slugOrName string) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slugOrName)
	if err != nil {
		return nil, err
	}
	count, err := normalizeFolderTrackNames(st.ProjectDir, st.Name)
	if err != nil {
		return nil, err
	}
	o.Bus.Infof("pipeline", "Renumbered %d track(s) in %q sequentially (01..%02d).", count, st.Name, count)
	return o.GetProject(ctx, st.Slug)
}

func formatNumberedTrackFilename(num int, cleanTitle, ext string) string {
	if num >= 100 {
		return fmt.Sprintf("%03d - %s%s", num, cleanTitle, ext)
	}
	return fmt.Sprintf("%02d - %s%s", num, cleanTitle, ext)
}

func parseLeadingTrackNum(name string) (int, bool) {
	i := 0
	for i < len(name) && name[i] >= '0' && name[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(name) {
		return 0, false
	}
	rest := strings.TrimSpace(name[i:])
	if rest == "" {
		return 0, false
	}
	if name[i] != ' ' && name[i] != '-' && name[i] != '_' && name[i] != '.' {
		return 0, false
	}
	n := 0
	for j := 0; j < i; j++ {
		n = n*10 + int(name[j]-'0')
	}
	return n, true
}

func normalizeFolderTrackNames(projDir, albumName string) (int, error) {
	files, _ := scanLocalAudioFiles(projDir)
	if len(files) == 0 {
		return 0, nil
	}
	sort.SliceStable(files, func(i, j int) bool {
		ni, oki := parseLeadingTrackNum(files[i])
		nj, okj := parseLeadingTrackNum(files[j])
		if oki && okj && ni != nj {
			return ni < nj
		}
		if oki != okj {
			return oki
		}
		return strings.ToLower(files[i]) < strings.ToLower(files[j])
	})

	type renameOp struct {
		oldPath string
		tmpPath string
		newPath string
	}
	var ops []renameOp
	for i, name := range files {
		ext := filepath.Ext(name)
		clean := sanitizeFolderName(audio.CleanTrackTitle(name, albumName))
		if clean == "" {
			clean = fmt.Sprintf("Track %d", i+1)
		}
		targetName := formatNumberedTrackFilename(i+1, clean, ext)
		if name == targetName {
			continue
		}
		oldPath := filepath.Join(projDir, name)
		tmpPath := filepath.Join(projDir, fmt.Sprintf(".__renum_%d_%d%s", time.Now().UnixNano(), i, ext))
		newPath := filepath.Join(projDir, targetName)
		ops = append(ops, renameOp{oldPath: oldPath, tmpPath: tmpPath, newPath: newPath})
	}
	for _, op := range ops {
		if err := os.Rename(op.oldPath, op.tmpPath); err != nil {
			return len(files), fmt.Errorf("stage rename %s: %w", filepath.Base(op.oldPath), err)
		}
	}
	for _, op := range ops {
		if err := os.Rename(op.tmpPath, op.newPath); err != nil {
			return len(files), fmt.Errorf("finalize rename %s: %w", filepath.Base(op.newPath), err)
		}
	}
	return len(files), nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func dawAudioURL(slug, filename string) string {
	return fmt.Sprintf("/daw-audio/%s/%s", url.PathEscape(slug), url.PathEscape(filepath.Base(filename)))
}

func (o *Orchestrator) dawClipsDir(outDir string) string {
	return filepath.Join(outDir, "daw_clips")
}

// ResolveDAWAudioPath finds a DAW clip file safely inside outputs/<slug>/daw_clips/ or projects/<Name>/.
func (o *Orchestrator) ResolveDAWAudioPath(st *model.ProjectState, filename string) (string, error) {
	fn := filepath.Base(strings.TrimSpace(filename))
	if fn == "" || fn == "." || fn == ".." || strings.Contains(filename, "/") || strings.Contains(filename, `\`) {
		return "", fmt.Errorf("invalid DAW clip filename %q", filename)
	}
	clipPath := filepath.Join(o.dawClipsDir(st.OutputDir), fn)
	if info, err := os.Stat(clipPath); err == nil && !info.IsDir() {
		return clipPath, nil
	}
	projPath := filepath.Join(st.ProjectDir, fn)
	if info, err := os.Stat(projPath); err == nil && !info.IsDir() {
		return projPath, nil
	}
	return "", fmt.Errorf("audio clip %q not found in project %q", fn, st.Name)
}

func (o *Orchestrator) hydrateDAWClipURLs(st *model.ProjectState, sess *model.DAWProjectSession) {
	if sess == nil {
		return
	}
	sess.ProjectSlug = st.Slug
	sess.ProjectName = st.Name
	for ti := range sess.Tracks {
		for ci := range sess.Tracks[ti].Clips {
			fn := filepath.Base(strings.TrimSpace(sess.Tracks[ti].Clips[ci].SourceFile))
			if fn != "" {
				sess.Tracks[ti].Clips[ci].SourceFile = fn
				sess.Tracks[ti].Clips[ci].AudioURL = dawAudioURL(st.Slug, fn)
			}
		}
	}
}

// DAWClipOption summarizes one available audio source file for the Studio DAW media bin.
type DAWClipOption struct {
	Filename string  `json:"filename"`
	Title    string  `json:"title"`
	AudioURL string  `json:"audio_url"`
	Source   string  `json:"source"` // project | daw_clip
	Duration float64 `json:"duration"`
}

// DAWSessionBundle returns the persisted (or auto-seeded) DAW session plus available clip files.
type DAWSessionBundle struct {
	Session        *model.DAWProjectSession `json:"session"`
	AvailableClips []DAWClipOption          `json:"available_clips"`
}

// GetDAWSession loads outputs/<slug>/daw_session.json (or seeds a default arrangement from project tracks).
func (o *Orchestrator) GetDAWSession(ctx context.Context, slug string) (*DAWSessionBundle, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	sess, err := audio.LoadDAWSession(st.OutputDir)
	if err != nil || sess == nil {
		sess = audio.BuildDefaultDAWSession(st)
	}
	o.hydrateDAWClipURLs(st, sess)

	var clips []DAWClipOption
	seen := map[string]bool{}
	for _, tr := range st.Tracks {
		seen[tr.Filename] = true
		clips = append(clips, DAWClipOption{
			Filename: tr.Filename,
			Title:    tr.CleanTitle,
			AudioURL: dawAudioURL(st.Slug, tr.Filename),
			Source:   "project",
			Duration: tr.Duration,
		})
	}
	dawDir := o.dawClipsDir(st.OutputDir)
	if extraTracks, _ := audio.ScanTracks(ctx, o.Cfg, dawDir); len(extraTracks) > 0 {
		for _, et := range extraTracks {
			if seen[et.Filename] {
				continue
			}
			clips = append(clips, DAWClipOption{
				Filename: et.Filename,
				Title:    et.CleanTitle,
				AudioURL: dawAudioURL(st.Slug, et.Filename),
				Source:   "daw_clip",
				Duration: et.Duration,
			})
		}
	}
	return &DAWSessionBundle{
		Session:        sess,
		AvailableClips: clips,
	}, nil
}

// SaveDAWSession validates and persists the DAW session arrangement to outputs/<slug>/daw_session.json.
func (o *Orchestrator) SaveDAWSession(ctx context.Context, slug string, sess model.DAWProjectSession) (*model.DAWProjectSession, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	o.hydrateDAWClipURLs(st, &sess)
	if err := audio.SaveDAWSession(st.OutputDir, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

// GetDAWClipPeaks computes downsampled waveform peaks for rendering inside Studio DAW.
func (o *Orchestrator) GetDAWClipPeaks(ctx context.Context, slug, filename string, buckets int) ([]float32, float64, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, 0, err
	}
	path, err := o.ResolveDAWAudioPath(st, filename)
	if err != nil {
		return nil, 0, err
	}
	return audio.ComputeWaveformPeaks(ctx, o.Cfg.FFmpegBin, o.Cfg.FFprobeBin, path, buckets)
}

// UploadDAWClip saves an uploaded audio file into outputs/<slug>/daw_clips/ and returns its DAWClipOption.
func (o *Orchestrator) UploadDAWClip(ctx context.Context, slug, origFilename string, data []byte) (*DAWClipOption, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("uploaded audio clip is empty")
	}
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(strings.TrimSpace(origFilename))
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".wav", ".mp3", ".flac", ".m4a", ".aac", ".ogg":
	default:
		return nil, fmt.Errorf("unsupported audio format %q", ext)
	}
	stem := sanitizeFolderName(strings.TrimSuffix(base, ext))
	if stem == "" {
		stem = fmt.Sprintf("Clip_%d", time.Now().Unix())
	}
	dawDir := o.dawClipsDir(st.OutputDir)
	if err := os.MkdirAll(dawDir, 0o755); err != nil {
		return nil, err
	}
	fn := stem + ext
	dst := filepath.Join(dawDir, fn)
	if _, err := os.Stat(dst); err == nil {
		fn = fmt.Sprintf("%s_%d%s", stem, time.Now().Unix()%10000, ext)
		dst = filepath.Join(dawDir, fn)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return nil, err
	}
	tracks, _ := audio.ScanTracks(ctx, o.Cfg, dawDir)
	dur := 0.0
	for _, tr := range tracks {
		if tr.Filename == fn {
			dur = tr.Duration
			break
		}
	}
	return &DAWClipOption{
		Filename: fn,
		Title:    stem,
		AudioURL: dawAudioURL(st.Slug, fn),
		Source:   "daw_clip",
		Duration: dur,
	}, nil
}

// BounceDAWToProject renders the DAW multi-track mix + FX offline via FFmpeg directly into projects/<targetProject>/.
func (o *Orchestrator) BounceDAWToProject(ctx context.Context, slug string, req model.DAWBounceRequest) (*model.ProjectState, string, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, "", err
	}
	sess := req.Session
	if len(sess.Tracks) == 0 {
		loaded, lErr := audio.LoadDAWSession(st.OutputDir)
		if lErr == nil && loaded != nil {
			sess = *loaded
		}
	}
	o.hydrateDAWClipURLs(st, &sess)
	_ = audio.SaveDAWSession(st.OutputDir, &sess)

	targetName := sanitizeFolderName(req.TargetProject)
	if targetName == "" {
		targetName = st.Name
	}
	targetDir := filepath.Join(o.Cfg.ProjectsDir, targetName)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, "", err
	}

	outStem := sanitizeFolderName(strings.TrimSuffix(strings.TrimSpace(req.Filename), filepath.Ext(strings.TrimSpace(req.Filename))))
	if outStem == "" {
		outStem = "01 - " + targetName + " Master"
	}
	outName := outStem + ".wav"
	dstPath := filepath.Join(targetDir, outName)

	o.SetOp("daw_bounce", "running", 15, fmt.Sprintf("Bouncing DAW session to %s/%s...", targetName, outName), "")
	dur, err := audio.BounceDAWSession(ctx, o.Cfg, o.Bus, &sess, func(fn string) (string, error) {
		return o.ResolveDAWAudioPath(st, fn)
	}, dstPath, req.NormalizeLUFS)
	if err != nil {
		o.SetOp("daw_bounce", "error", 0, "", err.Error())
		return nil, "", err
	}
	o.SetOp("daw_bounce", "done", 100, fmt.Sprintf("Exported %.1fs master to projects/%s/%s", dur, targetName, outName), "")

	updatedProj, pErr := o.GetProject(ctx, targetName)
	if pErr != nil {
		return st, outName, nil
	}
	return updatedProj, outName, nil
}
