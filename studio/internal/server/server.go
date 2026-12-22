package server

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"videocreator/studio/internal/imagery"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/pipeline"
	"videocreator/studio/internal/reference"
	"videocreator/studio/internal/youtube"
)

//go:embed all:static
var staticFS embed.FS

// Server exposes the unified REST + SSE API and embedded dark-mode web UI.
type Server struct {
	orch       *pipeline.Orchestrator
	oauthState string
}

// New creates an HTTP handler for the studio web server.
func New(orch *pipeline.Orchestrator) http.Handler {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s := &Server{
		orch:       orch,
		oauthState: hex.EncodeToString(b),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/events", s.handleSSE)

	// Local ABC Ambient Synthesizer control, Sound Library, YouTube->ABC & Re-Arranger
	s.registerSynthRoutes(mux)

	// Studio DAW (local multi-track timeline, Web Audio + FFmpeg bounce)
	mux.HandleFunc("GET /api/daw/{slug}/session", s.handleGetDAWSession)
	mux.HandleFunc("PUT /api/daw/{slug}/session", s.handleSaveDAWSession)
	mux.HandleFunc("GET /api/daw/{slug}/peaks/{filename}", s.handleGetDAWPeaks)
	mux.HandleFunc("POST /api/daw/{slug}/upload-clip", s.handleUploadDAWClip)
	mux.HandleFunc("POST /api/daw/{slug}/bounce", s.handleBounceDAW)
	mux.HandleFunc("GET /daw-audio/{slug}/{filename}", s.handleDAWAudio)

	// General capabilities & live step telemetry
	mux.HandleFunc("GET /api/presets", s.handlePresets)
	mux.HandleFunc("GET /api/operations", s.handleOperations)

	// Tab 1: Reference -> Reverse Prompt -> Album Plan -> Batch Generate
	mux.HandleFunc("POST /api/reference/upload", s.handleReferenceUpload)
	mux.HandleFunc("POST /api/reference/analyze", s.handleReferenceAnalyze)
	mux.HandleFunc("GET /api/reference/latest", s.handleReferenceLatest)
	mux.HandleFunc("GET /api/reference/history", s.handleReferenceHistoryList)
	mux.HandleFunc("DELETE /api/reference/history/{id}", s.handleReferenceHistoryDelete)
	mux.HandleFunc("POST /api/reference/plan-album", s.handlePlanAlbum)
	mux.HandleFunc("POST /api/reference/generate-album", s.handleGenerateAlbum)
	mux.HandleFunc("GET /api/reference/genres", s.handleGenres)

	// Tab 3: Local YouTube Pipeline, Channel Learning & Regenerate
	mux.HandleFunc("GET /api/projects", s.handleListProjects)
	mux.HandleFunc("POST /api/projects", s.handleCreateProject)
	mux.HandleFunc("POST /api/projects/upload-track", s.handleUploadSingleTrack)
	mux.HandleFunc("GET /api/projects/{slug}", s.handleGetProject)
	mux.HandleFunc("POST /api/projects/{slug}/prepare", s.handlePrepare)
	mux.HandleFunc("POST /api/projects/{slug}/single-tracks", s.handleBatchSingleTracks)
	mux.HandleFunc("POST /api/projects/{slug}/detect-mood", s.handleDetectMood)
	mux.HandleFunc("POST /api/projects/{slug}/regenerate", s.handleRegenerate)
	mux.HandleFunc("POST /api/projects/{slug}/save-drive", s.handleSaveProjectToDrive)
	mux.HandleFunc("GET /api/projects/{slug}/candidate-files", s.handleListCandidateFiles)
	mux.HandleFunc("POST /api/projects/{slug}/select-image", s.handleSelectImage)
	mux.HandleFunc("POST /api/projects/{slug}/upload-image", s.handleUploadImage)
	mux.HandleFunc("POST /api/projects/{slug}/thumbnail-prompt", s.handleThumbnailPrompt)
	mux.HandleFunc("POST /api/projects/{slug}/thumbnail-preview", s.handleThumbnailPreview)

	// Creative Direction & SEO Skill Presets management (Tab 5)
	mux.HandleFunc("GET /api/thumbnail-presets", s.handleListThumbnailPresets)
	mux.HandleFunc("POST /api/thumbnail-presets", s.handleSaveThumbnailPreset)
	mux.HandleFunc("DELETE /api/thumbnail-presets/{id}", s.handleDeleteThumbnailPreset)
	mux.HandleFunc("POST /api/thumbnail-presets/{id}/images", s.handleUploadPresetImage)
	mux.HandleFunc("DELETE /api/thumbnail-presets/{id}/images", s.handleRemovePresetImage)
	mux.HandleFunc("GET /api/seo-presets", s.handleListSEOPresets)
	mux.HandleFunc("POST /api/seo-presets", s.handleSaveSEOPreset)
	mux.HandleFunc("DELETE /api/seo-presets/{id}", s.handleDeleteSEOPreset)

	mux.HandleFunc("POST /api/projects/{slug}/seo", s.handleUpdateSEO)
	mux.HandleFunc("POST /api/projects/{slug}/render", s.handleRenderVideo)
	mux.HandleFunc("POST /api/projects/{slug}/reset", s.handleResetProject)
	mux.HandleFunc("POST /api/projects/{slug}/cancel", s.handleCancelProject)
	mux.HandleFunc("POST /api/projects/{slug}/renumber-tracks", s.handleRenumberTracks)
	mux.HandleFunc("POST /api/projects/{slug}/reroll-track", s.handleRerollTrack)
	mux.HandleFunc("POST /api/projects/{slug}/retry-failed-tracks", s.handleRetryFailedTracks)
	mux.HandleFunc("POST /api/projects/{slug}/publish-only", s.handlePublishOnly)
	mux.HandleFunc("POST /api/projects/{slug}/publish", s.handlePublish)
	mux.HandleFunc("POST /api/projects/{slug}/retry", s.handleRetryProject)
	mux.HandleFunc("GET /projects-audio/{slug}/{filename}", s.handleProjectAudio)

	// Drive project picker
	mux.HandleFunc("GET /api/drive/projects", s.handleDriveProjects)
	mux.HandleFunc("POST /api/drive/import", s.handleDriveImport)

	// YouTube Channel Analyzer -> Auto-creates Thumbnail + SEO Presets
	mux.HandleFunc("GET /api/channels/profiles", s.handleChannelProfiles)
	mux.HandleFunc("POST /api/channels/learn", s.handleChannelLearn)

	// Scheduled Batch Queue & Multi-Album Scheduler
	mux.HandleFunc("GET /api/queue", s.handleQueueList)
	mux.HandleFunc("POST /api/queue", s.handleQueueAdd)
	mux.HandleFunc("POST /api/queue/batch", s.handleQueueAddBatch)
	mux.HandleFunc("POST /api/queue/{id}/run", s.handleQueueRun)
	mux.HandleFunc("POST /api/queue/{id}/retry", s.handleQueueRetry)
	mux.HandleFunc("DELETE /api/queue/{id}", s.handleQueueRemove)
	mux.HandleFunc("POST /api/queue/pause", s.handleQueuePause)

	// Auth & Studio browser connect
	mux.HandleFunc("GET /api/auth/youtube/start", s.handleYouTubeAuthStart)
	mux.HandleFunc("GET /api/auth/youtube/callback", s.handleYouTubeAuthCallback)
	mux.HandleFunc("GET /api/auth/drive/start", s.handleDriveAuthStart)
	mux.HandleFunc("GET /api/auth/drive/callback", s.handleDriveAuthCallback)
	mux.HandleFunc("GET /api/youtube/playlists", s.handlePlaylists)
	mux.HandleFunc("GET /api/youtube/schedule", s.handleYouTubeSchedule)
	mux.HandleFunc("GET /api/youtube/suggest-schedule", s.handleSuggestSchedule)
	mux.HandleFunc("POST /api/studio/connect", s.handleStudioConnect)

	// Serve outputs/ files safely (candidate previews, thumbnails)
	mux.Handle("GET /outputs/", http.StripPrefix("/outputs/", http.FileServer(http.Dir(orch.Cfg.OutputsDir))))

	// Serve embedded SPA
	sub, _ := fs.Sub(staticFS, "static")
	fileSrv := http.FileServer(http.FS(sub))
	mux.Handle("GET /", fileSrv)

	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	health := s.orch.Cfg.CheckHealth()
	synthSt := s.orch.Synth.RefreshStatus(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                     true,
		"tools":                  health,
		"synth":                  synthSt,
		"synth_health":           synthSt.Health,
		"channel_brand":          s.orch.Cfg.ChannelBrandName,
		"agy_model":              s.orch.Cfg.AgyModel,
		"drive_local_configured": s.orch.Cfg.DriveProjectsDir != "",
		"drive_connected":        s.orch.Drive != nil && s.orch.Drive.Connected(),
		"operations":             s.orch.Operations(),
	})
}

func (s *Server) handlePresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"presets": s.orch.Presets()})
}

func (s *Server) handleOperations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"operations": s.orch.Operations()})
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	for _, ev := range s.orch.Bus.History() {
		b, _ := json.Marshal(ev)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	}
	flusher.Flush()

	id, ch := s.orch.Bus.Subscribe()
	defer s.orch.Bus.Unsubscribe(id)

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleGetDAWSession(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.orch.GetDAWSession(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleSaveDAWSession(w http.ResponseWriter, r *http.Request) {
	var sess model.DAWProjectSession
	if err := json.NewDecoder(r.Body).Decode(&sess); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	saved, err := s.orch.SaveDAWSession(r.Context(), r.PathValue("slug"), sess)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": saved})
}

func (s *Server) handleGetDAWPeaks(w http.ResponseWriter, r *http.Request) {
	peaks, dur, err := s.orch.GetDAWClipPeaks(r.Context(), r.PathValue("slug"), r.PathValue("filename"), 360)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "peaks": peaks, "duration": dur})
}

func (s *Server) handleUploadDAWClip(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	clipOpt, err := s.orch.UploadDAWClip(r.Context(), r.PathValue("slug"), hdr.Filename, data)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "clip": clipOpt})
}

func (s *Server) handleBounceDAW(w http.ResponseWriter, r *http.Request) {
	var req model.DAWBounceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	proj, outName, err := s.orch.BounceDAWToProject(r.Context(), r.PathValue("slug"), req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"filename": outName,
		"project":  proj,
	})
}

func (s *Server) handleDAWAudio(w http.ResponseWriter, r *http.Request) {
	st, err := s.orch.GetProject(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rawName := r.PathValue("filename")
	fn := filepath.Base(rawName)
	if fn == "" || fn == "." || fn == ".." || fn != rawName {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}
	full, err := s.orch.ResolveDAWAudioPath(st, fn)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	cleanFull := filepath.Clean(full)
	outPrefix := filepath.Clean(st.OutputDir) + string(filepath.Separator)
	projPrefix := filepath.Clean(st.ProjectDir) + string(filepath.Separator)
	if !strings.HasPrefix(cleanFull, outPrefix) && !strings.HasPrefix(cleanFull, projPrefix) {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, cleanFull)
}

func (s *Server) handleReferenceUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(512 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()

	dir := filepath.Join(s.orch.Cfg.OutputsDir, "_tmp", "uploads")
	_ = os.MkdirAll(dir, 0o755)
	dst := filepath.Join(dir, filepath.Base(hdr.Filename))
	out, err := os.Create(dst)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_, copyErr := io.Copy(out, f)
	_ = out.Close()
	if copyErr != nil {
		writeErr(w, http.StatusInternalServerError, copyErr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file_path": dst, "filename": hdr.Filename})
}

func (s *Server) handleReferenceAnalyze(w http.ResponseWriter, r *http.Request) {
	var req model.ReferenceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if r.URL.Query().Get("async") == "1" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
			defer cancel()
			res, err := s.orch.AnalyzeReferenceAuto(ctx, req)
			if err != nil {
				s.orch.Bus.Errorf("reference", "Analyze error: %v", err)
				return
			}
			s.orch.Bus.Infof("reference", "ANALYSIS_READY:%s", res.SourceTitle)
		}()
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "async": true})
		return
	}

	res, err := s.orch.AnalyzeReferenceAuto(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReferenceLatest(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "analysis": s.orch.LatestAnalysis()})
}

func (s *Server) handleReferenceHistoryList(w http.ResponseWriter, r *http.Request) {
	items, err := s.orch.RefPlan.ListHistory()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": items})
}

func (s *Server) handleReferenceHistoryDelete(w http.ResponseWriter, r *http.Request) {
	items, err := s.orch.RefPlan.DeleteHistoryEntry(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "history": items})
}

func (s *Server) handlePlanAlbum(w http.ResponseWriter, r *http.Request) {
	var req reference.PlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.orch.SetOp("step_c", "running", 15, fmt.Sprintf("Planning %d track(s) with %s...", req.TrackCount, s.orch.Cfg.AgyModel), "")
	plan, err := s.orch.RefPlan.PlanAlbum(r.Context(), req)
	if err != nil {
		s.orch.SetOp("step_c", "error", 0, "", err.Error())
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.orch.SetOp("step_c", "done", 100, fmt.Sprintf("Planned %d tracks for %q.", len(plan.Tracks), plan.AlbumTitle), "")
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleGenerateAlbum(w http.ResponseWriter, r *http.Request) {
	var req pipeline.GenerateAlbumRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		st, err := s.orch.GenerateAlbum(ctx, req)
		if err != nil {
			s.orch.Bus.Errorf("synth", "Album generation error: %v", err)
			return
		}
		s.orch.Bus.Infof("synth", "ALBUM_READY:%s", st.Slug)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleGenres(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res := reference.QueryGenres(
		q.Get("cat"), q.Get("q"),
		q.Get("dna_for"), q.Get("fuse_with"), q.Get("instrumental") != "false",
	)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	projs, err := s.orch.ListProjects(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": projs})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	st, err := s.orch.CreateProjectFolder(r.Context(), body.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	st, err := s.orch.GetProject(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var req pipeline.PrepareRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		defer cancel()
		st, err := s.orch.PrepareDraft(ctx, slug, req)
		if err != nil {
			s.orch.Bus.Errorf("pipeline", "Prepare Draft error: %v", err)
			return
		}
		s.orch.Bus.Infof("pipeline", "DRAFT_READY:%s", st.Slug)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "slug": slug})
}

func (s *Server) handleDetectMood(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	st, err := s.orch.DetectProjectMood(r.Context(), r.PathValue("slug"), body.Force)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUploadSingleTrack(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 250<<20))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	st, err := s.orch.UploadSingleTrackProject(r.Context(), hdr.Filename, data, r.FormValue("project_name"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListCandidateFiles(w http.ResponseWriter, r *http.Request) {
	list, err := s.orch.ListCandidateFolderImages(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSelectImage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CandidateID    string `json:"candidate_id"`
		Filename       string `json:"filename"`
		Target         string `json:"target"`           // ""|"thumbnail" | "video"
		VideoImageMode string `json:"video_image_mode"` // optional: "thumbnail" | "plain_same" | "custom_image"
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(body.VideoImageMode) != "" && strings.TrimSpace(body.CandidateID) == "" && strings.TrimSpace(body.Filename) == "" {
		st, err := s.orch.SetVideoImageMode(r.Context(), r.PathValue("slug"), body.VideoImageMode)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
		return
	}
	var (
		st  *model.ProjectState
		err error
	)
	if strings.TrimSpace(body.Filename) != "" {
		st, err = s.orch.SelectCandidateFile(r.Context(), r.PathValue("slug"), body.Filename, body.Target)
	} else {
		st, err = s.orch.SelectImage(r.Context(), r.PathValue("slug"), body.CandidateID, body.Target)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUploadImage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	st, err := s.orch.GetProject(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		target = strings.TrimSpace(r.FormValue("target"))
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()

	tmp := filepath.Join(st.OutputDir, "_upload_"+filepath.Base(hdr.Filename))
	out, err := os.Create(tmp)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_, _ = io.Copy(out, f)
	_ = out.Close()
	defer os.Remove(tmp)

	cand, err := imagery.AddLocalImageInOutputs(tmp, st.Slug, st.OutputDir, s.orch.Cfg.OutputsDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	st.Candidates = append([]model.ImageCandidate{*cand}, st.Candidates...)
	_ = model.SaveProjectState(st)
	st, err = s.orch.SelectImage(r.Context(), st.Slug, cand.ID, target)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleThumbnailPrompt(w http.ResponseWriter, r *http.Request) {
	var body pipeline.ThumbnailPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	promptText, recHeadline, recSubtitle, spec, err := s.orch.GenerateThumbnailPrompt(r.Context(), r.PathValue("slug"), body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"prompt":               promptText,
		"recommended_headline": recHeadline,
		"recommended_subtitle": recSubtitle,
		"spec":                 spec,
	})
}

func (s *Server) handleListThumbnailPresets(w http.ResponseWriter, r *http.Request) {
	list, err := imagery.ListThumbnailPresets(s.orch.Cfg.CacheDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": list})
}

func (s *Server) handleSaveThumbnailPreset(w http.ResponseWriter, r *http.Request) {
	var body model.ThumbnailPreset
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	list, saved, err := imagery.SaveThumbnailPreset(s.orch.Cfg.CacheDir, body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preset": saved, "presets": list})
}

func (s *Server) handleDeleteThumbnailPreset(w http.ResponseWriter, r *http.Request) {
	list, err := imagery.DeleteThumbnailPreset(s.orch.Cfg.CacheDir, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "presets": list})
}

func (s *Server) handleUploadPresetImage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 25<<20))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	list, saved, err := imagery.AddPresetReferenceImage(s.orch.Cfg.CacheDir, r.PathValue("id"), hdr.Filename, data)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preset": saved, "presets": list})
}

func (s *Server) handleRemovePresetImage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	list, saved, err := imagery.RemovePresetReferenceImage(s.orch.Cfg.CacheDir, r.PathValue("id"), body.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preset": saved, "presets": list})
}

func (s *Server) handleListSEOPresets(w http.ResponseWriter, r *http.Request) {
	list, err := youtube.ListSEOSkillPresets(s.orch.Cfg.CacheDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": list})
}

func (s *Server) handleSaveSEOPreset(w http.ResponseWriter, r *http.Request) {
	var body model.SEOSkillPreset
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	list, saved, err := youtube.SaveSEOSkillPreset(s.orch.Cfg.CacheDir, body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preset": saved, "presets": list})
}

func (s *Server) handleDeleteSEOPreset(w http.ResponseWriter, r *http.Request) {
	list, err := youtube.DeleteSEOSkillPreset(s.orch.Cfg.CacheDir, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "presets": list})
}

func (s *Server) handleThumbnailPreview(w http.ResponseWriter, r *http.Request) {
	var body pipeline.ThumbnailPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st, err := s.orch.RenderThumbnailPreview(r.Context(), r.PathValue("slug"), body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleRegenerate(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var body pipeline.RegenerateRequest
	_ = json.NewDecoder(r.Body).Decode(&body)
	st, err := s.orch.RegenerateSectionWithOptions(r.Context(), slug, body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleSaveProjectToDrive(w http.ResponseWriter, r *http.Request) {
	location, err := s.orch.SaveProjectToDrive(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "location": location})
}

func (s *Server) handleDriveProjects(w http.ResponseWriter, r *http.Request) {
	mounted, items, err := s.orch.ListDriveProjects(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drive_mounted": mounted, "projects": items})
}

func (s *Server) handleDriveImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source     string   `json:"source"`
		RelPath    string   `json:"rel_path"`
		TargetName string   `json:"target_name"`
		Files      []string `json:"files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st, err := s.orch.ImportDriveProject(r.Context(), body.Source, body.RelPath, body.TargetName, body.Files)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleChannelProfiles(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"profiles": youtube.ListChannelProfiles(s.orch.Cfg)})
}

func (s *Server) handleChannelLearn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ChannelURL string `json:"channel_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.orch.LearnChannel(r.Context(), body.ChannelURL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleQueueList(w http.ResponseWriter, r *http.Request) {
	jobs, paused := s.orch.Queue.List()
	writeJSON(w, http.StatusOK, map[string]any{"paused": paused, "jobs": jobs})
}

func (s *Server) handleQueueAdd(w http.ResponseWriter, r *http.Request) {
	var job model.QueueJob
	if err := json.NewDecoder(r.Body).Decode(&job); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	added, err := s.orch.Queue.Add(job)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, added)
}

func (s *Server) handleQueueAddBatch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Jobs []model.QueueJob `json:"jobs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	added, err := s.orch.Queue.AddBatch(body.Jobs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"jobs": added})
}

func (s *Server) handleQueueRun(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Queue.RunNow(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleQueueRetry(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Queue.Retry(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleQueueRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.orch.Queue.Remove(id); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleQueuePause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	p := s.orch.Queue.SetPaused(body.Paused)
	writeJSON(w, http.StatusOK, map[string]any{"paused": p})
}

func (s *Server) handleUpdateSEO(w http.ResponseWriter, r *http.Request) {
	st, err := s.orch.GetProject(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	var body struct {
		Seo           *model.SeoPackage    `json:"seo"`
		PublishConfig *model.PublishConfig `json:"publish_config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Seo != nil {
		prevDesc := ""
		if st.Seo != nil {
			prevDesc = strings.TrimSpace(st.Seo.Description)
		}
		incomingDesc := strings.TrimSpace(body.Seo.Description)
		st.Seo = body.Seo
		catMap := map[string]model.ChannelVideo{}
		for _, v := range st.Seo.RelatedVideos {
			catMap[v.ID] = v
		}
		var attr string
		for _, c := range st.Candidates {
			if c.ID == st.SelectedImageID {
				attr = c.Attribution
				break
			}
		}
		if body.PublishConfig != nil {
			st.PublishConfig = *body.PublishConfig
			pipeline.SyncProjectPresetsFromPublishConfig(st)
		}
		chaps := st.Chapters
		if len(st.Tracks) == 1 && len(st.Chapters) <= 1 && (st.PublishConfig.TargetMinutes == 0 || (st.MasterDuration > 0 && st.MasterDuration < 600)) {
			chaps = nil
		}
		youtube.EnforceGuards(st.Seo, chaps, attr, catMap)
		if incomingDesc != "" && (incomingDesc != prevDesc || strings.TrimSpace(st.Seo.HookParagraph) == "") {
			st.Seo.Description = youtube.SanitizeDescriptionNoLinks(incomingDesc)
		}
	} else if body.PublishConfig != nil {
		st.PublishConfig = *body.PublishConfig
		pipeline.SyncProjectPresetsFromPublishConfig(st)
	}
	_ = model.SaveProjectState(st)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleRenderVideo(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	st, err := s.orch.GetProject(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	req := struct {
		model.PublishConfig
		StartFromZero bool `json:"start_from_zero,omitempty"`
	}{
		PublishConfig: st.PublishConfig,
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if req.StartFromZero {
		if _, rErr := s.orch.ResetProjectSession(r.Context(), slug, "render"); rErr != nil {
			writeErr(w, http.StatusInternalServerError, rErr)
			return
		}
	} else if active := s.orch.ActiveProjectStep(slug); active != "" {
		writeErr(w, http.StatusConflict, fmt.Errorf("project already has %s running; cancel or use Restart Render from 0%%", active))
		return
	}

	isPlainVideo := strings.EqualFold(req.VideoImageMode, "plain_same") || strings.EqualFold(req.VideoImageMode, "custom_image")
	if !st.ThumbnailApproved && st.ThumbnailPath == "" && (!isPlainVideo || len(st.Candidates) == 0) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("generate and approve a Dynamic AI thumbnail first before rendering"))
		return
	}

	pub := req.PublishConfig
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		out, err := s.orch.RenderVideoOnly(ctx, slug, pub)
		if err != nil {
			s.orch.Bus.Errorf("video", "Render failed: %v", err)
			return
		}
		s.orch.Bus.Infof("video", "VIDEO_READY:%s", out.Slug)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "slug": slug})
}

func (s *Server) handleResetProject(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var body struct {
		Scope string `json:"scope"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Scope) == "" {
		body.Scope = "render"
	}
	st, err := s.orch.ResetProjectSession(r.Context(), slug, body.Scope)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCancelProject(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	cancelled := s.orch.CancelProjectTask(slug)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": cancelled})
}

func (s *Server) handleRenumberTracks(w http.ResponseWriter, r *http.Request) {
	st, err := s.orch.NormalizeAlbumTrackFilenames(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleRerollTrack(w http.ResponseWriter, r *http.Request) {
	var req pipeline.RerollTrackRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st, err := s.orch.RerollAlbumTrack(r.Context(), r.PathValue("slug"), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleRetryFailedTracks(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		st, err := s.orch.RetryFailedAlbumTracks(ctx, slug)
		if err != nil {
			s.orch.Bus.Errorf("synth", "Retry failed tracks error: %v", err)
			return
		}
		s.orch.Bus.Infof("synth", "ALBUM_READY:%s", st.Slug)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "slug": slug})
}

func (s *Server) handleProjectAudio(w http.ResponseWriter, r *http.Request) {
	st, err := s.orch.GetProject(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	fn := filepath.Base(r.PathValue("filename"))
	if fn == "" || fn == "." || fn == ".." || fn != r.PathValue("filename") {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}
	full := filepath.Clean(filepath.Join(st.ProjectDir, fn))
	if st.SourceTrackPath != "" && strings.EqualFold(filepath.Base(st.SourceTrackPath), fn) {
		full = filepath.Clean(st.SourceTrackPath)
	}
	baseDir := filepath.Clean(st.ProjectDir) + string(filepath.Separator)
	rootDir := filepath.Clean(s.orch.Cfg.ProjectsDir) + string(filepath.Separator)
	if !strings.HasPrefix(full, baseDir) && !strings.HasPrefix(full, rootDir) {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, full)
}

func (s *Server) handlePublishOnly(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	st, err := s.orch.GetProject(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if !st.VideoReady || st.VideoPath == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("rendered video not found; run Render Video Only first"))
		return
	}
	pub := st.PublishConfig
	_ = json.NewDecoder(r.Body).Decode(&pub)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		out, err := s.orch.PublishOnly(ctx, slug, pub)
		if err != nil {
			s.orch.Bus.Errorf("youtube", "Publish failed: %v", err)
			return
		}
		s.orch.Bus.Infof("youtube", "PUBLISHED:%s:%s", out.Slug, out.YouTubeURL)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "slug": slug})
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	st, err := s.orch.GetProject(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if !st.ThumbnailApproved && st.ThumbnailPath == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("generate and approve a Dynamic AI thumbnail first before rendering or publishing"))
		return
	}
	pub := st.PublishConfig
	_ = json.NewDecoder(r.Body).Decode(&pub)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		out, err := s.orch.ApproveAndPublish(ctx, slug, pub)
		if err != nil {
			s.orch.Bus.Errorf("youtube", "Publish failed: %v", err)
			return
		}
		s.orch.Bus.Infof("youtube", "PUBLISHED:%s:%s", out.Slug, out.YouTubeURL)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "slug": slug})
}

func (s *Server) handleRetryProject(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	st, err := s.orch.GetProject(r.Context(), slug)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	pub := st.PublishConfig
	_ = json.NewDecoder(r.Body).Decode(&pub)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		out, err := s.orch.RetryFailedStep(ctx, slug, pub)
		if err != nil {
			s.orch.Bus.Errorf("pipeline", "Retry failed: %v", err)
			return
		}
		if out.YouTubeURL != "" {
			s.orch.Bus.Infof("youtube", "PUBLISHED:%s:%s", out.Slug, out.YouTubeURL)
		} else if out.VideoReady {
			s.orch.Bus.Infof("video", "VIDEO_READY:%s", out.Slug)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "slug": slug})
}

func (s *Server) handleDriveAuthStart(w http.ResponseWriter, r *http.Request) {
	u, err := s.orch.Drive.AuthURL(s.oauthState)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (s *Server) handleDriveAuthCallback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("state") != s.oauthState {
		http.Error(w, "invalid OAuth state", http.StatusBadRequest)
		return
	}
	code := r.URL.Query().Get("code")
	if err := s.orch.Drive.ExchangeCode(r.Context(), code); err != nil {
		http.Error(w, "Drive OAuth exchange failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.orch.Bus.Infof("drive", "Google Drive one-time OAuth connected successfully (0 Colab credits for browsing/backups + zero-prompt Colab staging)!")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, "<html><body style='background:#0f172a;color:#e2e8f0;font-family:system-ui;padding:40px'><h2>Google Drive Connected (One-Time Auth)!</h2><p>Your Drive refresh token is saved locally. You can close this tab and return to <a href='/' style='color:#818cf8'>VideoCreator Studio</a>.</p></body></html>")
}

func (s *Server) handleYouTubeAuthStart(w http.ResponseWriter, r *http.Request) {
	u, err := s.orch.YT.AuthURL(s.oauthState)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (s *Server) handleYouTubeAuthCallback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("state") != s.oauthState {
		http.Error(w, "invalid OAuth state", http.StatusBadRequest)
		return
	}
	code := r.URL.Query().Get("code")
	if err := s.orch.YT.ExchangeCode(r.Context(), code); err != nil {
		http.Error(w, "OAuth exchange failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.orch.Bus.Infof("youtube", "YouTube Data API OAuth connected successfully!")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, "<html><body style='background:#0f172a;color:#e2e8f0;font-family:system-ui;padding:40px'><h2>YouTube API Connected!</h2><p>You can close this tab and return to <a href='/' style='color:#818cf8'>VideoCreator Studio</a>.</p></body></html>")
}

func (s *Server) handlePlaylists(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cached := strings.TrimSpace(q.Get("cached"))
	refresh := strings.TrimSpace(q.Get("refresh"))
	forceRefresh := true
	if cached == "1" || strings.EqualFold(cached, "true") || refresh == "0" || strings.EqualFold(refresh, "false") {
		forceRefresh = false
	}
	cat, err := s.orch.YT.SyncChannelPlaylists(r.Context(), forceRefresh)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

func (s *Server) handleBatchSingleTracks(w http.ResponseWriter, r *http.Request) {
	var body pipeline.BatchSingleTracksRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.orch.BatchSingleTracksFromAlbum(r.Context(), r.PathValue("slug"), body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if res.Started {
		writeJSON(w, http.StatusAccepted, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleYouTubeSchedule(w http.ResponseWriter, r *http.Request) {
	refresh := strings.TrimSpace(r.URL.Query().Get("refresh"))
	forceRefresh := refresh == "1" || strings.EqualFold(refresh, "true")
	overview := s.orch.GetChannelSchedule(r.Context(), forceRefresh)
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) handleSuggestSchedule(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	slug := strings.TrimSpace(q.Get("slug"))
	count := 1
	if v, err := strconv.Atoi(strings.TrimSpace(q.Get("count"))); err == nil && v > 0 {
		count = v
	}
	intervalHours := 24
	if v, err := strconv.Atoi(strings.TrimSpace(q.Get("interval_hours"))); err == nil && v > 0 {
		intervalHours = v
	}
	startHour := 8
	if v, err := strconv.Atoi(strings.TrimSpace(q.Get("start_hour"))); err == nil && v >= 0 && v <= 23 {
		startHour = v
	}
	endHour := 14
	if v, err := strconv.Atoi(strings.TrimSpace(q.Get("end_hour"))); err == nil && v >= 0 && v <= 23 {
		endHour = v
	}
	minGapHours := 3
	if v, err := strconv.Atoi(strings.TrimSpace(q.Get("min_gap_hours"))); err == nil && v > 0 {
		minGapHours = v
	}
	refresh := strings.TrimSpace(q.Get("refresh"))
	forceRefresh := refresh == "1" || strings.EqualFold(refresh, "true")

	suggestions, overview, err := s.orch.SuggestUTCScheduleWithOptions(r.Context(), pipeline.ScheduleSuggestOptions{
		Slug:          slug,
		Count:         count,
		IntervalHours: intervalHours,
		StartAfterUTC: q.Get("start_after"),
		TimeRange:     strings.TrimSpace(q.Get("time_range")),
		StartHour:     startHour,
		EndHour:       endHour,
		MinGapHours:   minGapHours,
		ForceRefresh:  forceRefresh,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"suggestions": suggestions,
		"schedule":    overview,
	})
}

func (s *Server) handleStudioConnect(w http.ResponseWriter, r *http.Request) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		if err := s.orch.Rod.ConnectStudio(ctx); err != nil {
			s.orch.Bus.Errorf("rodstudio", "Connect Studio error: %v", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	msg := "unknown error"
	if err != nil {
		msg = err.Error()
	}
	if strings.Contains(msg, "not found") && code == http.StatusInternalServerError {
		code = http.StatusNotFound
	}
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}
