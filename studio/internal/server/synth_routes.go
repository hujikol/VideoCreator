package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"videocreator/studio/internal/pipeline"
	"videocreator/studio/internal/synth"
)

func (s *Server) registerSynthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/synth/status", s.handleSynthStatus)
	mux.HandleFunc("POST /api/synth/start", s.handleSynthStart)
	mux.HandleFunc("POST /api/synth/stop", s.handleSynthStop)
	mux.HandleFunc("GET /api/synth/sounds", s.handleSynthSounds)
	mux.HandleFunc("POST /api/synth/sounds/rescan", s.handleSynthRescan)
	mux.HandleFunc("GET /api/synth/samples", s.handleSynthSamples)
	mux.HandleFunc("POST /api/synth/jobs", s.handleSynthCreateJob)
	mux.HandleFunc("GET /api/synth/jobs", s.handleSynthListJobs)
	mux.HandleFunc("GET /api/synth/jobs/{job_id}", s.handleSynthGetJob)
	mux.HandleFunc("POST /api/synth/from-youtube", s.handleSynthFromYouTube)
	mux.HandleFunc("POST /api/synth/transcribe", s.handleSynthFromYouTube)
	mux.HandleFunc("POST /api/synth/rearrange", s.handleSynthRearrange)
	mux.HandleFunc("POST /api/synth/generate-abc", s.handleSynthGenerateABC)
	mux.HandleFunc("POST /api/synth/refine-abc", s.handleSynthRefineABC)
	mux.HandleFunc("POST /api/synth/abc-scores", s.handleSaveABCScore)
	mux.HandleFunc("GET /api/projects/{slug}/abc-scores", s.handleListProjectABCScores)
	mux.HandleFunc("POST /api/projects/{slug}/abc-scores", s.handleSaveProjectABCScore)
	mux.HandleFunc("DELETE /api/projects/{slug}/abc-scores/{id}", s.handleDeleteProjectABCScore)
	mux.HandleFunc("PATCH /api/synth/jobs/{job_id}/tracks/{track_id}", s.handleSynthPatchTrack)
	mux.HandleFunc("POST /api/synth/jobs/{job_id}/remix", s.handleSynthRemix)
	mux.HandleFunc("GET /api/synth/jobs/{job_id}/audio", s.handleSynthProxyAudio)
	mux.HandleFunc("GET /api/synth/jobs/{job_id}/source-audio", s.handleSynthProxySourceAudio)
	mux.HandleFunc("GET /api/synth/jobs/{job_id}/midi", s.handleSynthProxyMIDI)
	mux.HandleFunc("GET /api/synth/jobs/{job_id}/stems/{track_id}/audio", s.handleSynthProxyStemAudio)
	mux.HandleFunc("GET /api/synth/jobs/{job_id}/export.zip", s.handleSynthProxyExportZip)
	mux.HandleFunc("POST /api/synth/jobs/{job_id}/save-to-project", s.handleSynthSaveToProject)
	mux.HandleFunc("POST /api/projects/{slug}/update-track-abc", s.handleUpdateTrackABC)
}

func (s *Server) handleSynthStatus(w http.ResponseWriter, r *http.Request) {
	st := s.orch.Synth.Status()
	if r.URL.Query().Get("refresh") == "1" || st.Health == nil {
		st = s.orch.Synth.RefreshStatus(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"synth":        st,
		"synth_health": st.Health,
	})
}

func (s *Server) handleSynthStart(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.EnsureRunning(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	st := s.orch.Synth.RefreshStatus(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"synth":        st,
		"synth_health": st.Health,
	})
}

func (s *Server) handleSynthStop(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.Stop(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "synth": s.orch.Synth.Status()})
}

func (s *Server) handleSynthSounds(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.EnsureRunning(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	res, err := s.orch.SynthClient.ListSounds(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSynthRescan(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.EnsureRunning(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	res, err := s.orch.SynthClient.RescanSounds(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSynthSamples(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.EnsureRunning(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	samples, err := s.orch.SynthClient.ListSamples(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"samples": samples})
}

func rewriteSynthAudioURLs(job *synth.JobState) {
	if job == nil {
		return
	}
	if strings.HasPrefix(job.AudioURL, "/api/jobs/") {
		job.AudioURL = "/api/synth/jobs/" + strings.TrimPrefix(job.AudioURL, "/api/jobs/")
	}
	if strings.HasPrefix(job.SourceAudioURL, "/api/jobs/") {
		job.SourceAudioURL = "/api/synth/jobs/" + strings.TrimPrefix(job.SourceAudioURL, "/api/jobs/")
	}
	if strings.HasPrefix(job.MidiURL, "/api/jobs/") {
		job.MidiURL = "/api/synth/jobs/" + strings.TrimPrefix(job.MidiURL, "/api/jobs/")
	}
}

func writeSynthError(w http.ResponseWriter, err error) {
	var valErr *synth.ValidationError
	if errors.As(err, &valErr) {
		writeJSON(w, http.StatusUnprocessableEntity, valErr)
		return
	}
	writeErr(w, http.StatusInternalServerError, err)
}

func (s *Server) handleSynthCreateJob(w http.ResponseWriter, r *http.Request) {
	var req pipeline.ScratchpadRenderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	job, savedSlug, savedFile, err := s.orch.RenderScratchpadABC(r.Context(), req)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(job)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"job":        job,
		"saved_slug": savedSlug,
		"saved_file": savedFile,
	})
}

func (s *Server) handleSynthListJobs(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.EnsureRunning(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	limit := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	jobs, err := s.orch.SynthClient.ListJobs(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	for i := range jobs {
		rewriteSynthAudioURLs(&jobs[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleSynthGetJob(w http.ResponseWriter, r *http.Request) {
	if err := s.orch.Synth.EnsureRunning(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	job, err := s.orch.SynthClient.GetJob(r.Context(), r.PathValue("job_id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	rewriteSynthAudioURLs(job)
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleSynthFromYouTube(w http.ResponseWriter, r *http.Request) {
	var req pipeline.YouTubeToABCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Minute)
	defer cancel()
	res, err := s.orch.TranscribeAudioToABC(ctx, req)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(res.Job)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSynthRearrange(w http.ResponseWriter, r *http.Request) {
	var req pipeline.RearrangeSongRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Minute)
	defer cancel()
	res, err := s.orch.RearrangeSongABC(ctx, req)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(res.Job)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSynthGenerateABC(w http.ResponseWriter, r *http.Request) {
	var req pipeline.GenerateABCSongRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Minute)
	defer cancel()
	res, err := s.orch.GenerateSongABCFromPrompt(ctx, req)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(res.Job)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSynthRefineABC(w http.ResponseWriter, r *http.Request) {
	var req pipeline.RefineABCSongRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Minute)
	defer cancel()
	res, err := s.orch.RefineSongABCWithPrompt(ctx, req)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(res.Job)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSaveABCScore(w http.ResponseWriter, r *http.Request) {
	var req pipeline.SaveABCScoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	saved, slug, err := s.orch.SaveProjectABCScore(r.Context(), req.AlbumName, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	scores, _, _ := s.orch.ListProjectABCScores(r.Context(), slug)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"saved_slug": slug,
		"score":      saved,
		"scores":     scores,
	})
}

func (s *Server) handleListProjectABCScores(w http.ResponseWriter, r *http.Request) {
	scores, slug, err := s.orch.ListProjectABCScores(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"slug":   slug,
		"scores": scores,
	})
}

func (s *Server) handleSaveProjectABCScore(w http.ResponseWriter, r *http.Request) {
	var req pipeline.SaveABCScoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	saved, slug, err := s.orch.SaveProjectABCScore(r.Context(), r.PathValue("slug"), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	scores, _, _ := s.orch.ListProjectABCScores(r.Context(), slug)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"saved_slug": slug,
		"score":      saved,
		"scores":     scores,
	})
}

func (s *Server) handleDeleteProjectABCScore(w http.ResponseWriter, r *http.Request) {
	scores, err := s.orch.DeleteProjectABCScore(r.Context(), r.PathValue("slug"), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"scores": scores,
	})
}

func (s *Server) handleSynthPatchTrack(w http.ResponseWriter, r *http.Request) {
	trackID, err := strconv.Atoi(r.PathValue("track_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid track_id"))
		return
	}
	var patch synth.TrackPatchRequest
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	job, err := s.orch.PatchAlbumTrackSound(r.Context(), r.PathValue("job_id"), trackID, patch, q.Get("slug"), q.Get("filename"))
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(job)
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleSynthRemix(w http.ResponseWriter, r *http.Request) {
	var req synth.MasteringConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	q := r.URL.Query()
	job, err := s.orch.RemixAlbumTrack(r.Context(), r.PathValue("job_id"), req, q.Get("slug"), q.Get("filename"))
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(job)
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleSynthProxyAudio(w http.ResponseWriter, r *http.Request) {
	target := fmt.Sprintf("%s/api/jobs/%s/audio", s.orch.SynthClient.BaseURL, r.PathValue("job_id"))
	s.proxySynthStream(w, r, target)
}

func (s *Server) handleSynthProxySourceAudio(w http.ResponseWriter, r *http.Request) {
	target := fmt.Sprintf("%s/api/jobs/%s/source-audio", s.orch.SynthClient.BaseURL, r.PathValue("job_id"))
	s.proxySynthStream(w, r, target)
}

func (s *Server) handleSynthProxyMIDI(w http.ResponseWriter, r *http.Request) {
	target := fmt.Sprintf("%s/api/jobs/%s/midi", s.orch.SynthClient.BaseURL, r.PathValue("job_id"))
	s.proxySynthStream(w, r, target)
}

func (s *Server) handleSynthProxyStemAudio(w http.ResponseWriter, r *http.Request) {
	target := fmt.Sprintf("%s/api/jobs/%s/stems/%s/audio", s.orch.SynthClient.BaseURL, r.PathValue("job_id"), r.PathValue("track_id"))
	s.proxySynthStream(w, r, target)
}

func (s *Server) handleSynthProxyExportZip(w http.ResponseWriter, r *http.Request) {
	target := fmt.Sprintf("%s/api/jobs/%s/export.zip", s.orch.SynthClient.BaseURL, r.PathValue("job_id"))
	s.proxySynthStream(w, r, target)
}

func (s *Server) handleSynthSaveToProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AlbumName  string `json:"album_name"`
		TrackTitle string `json:"track_title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	slug, filename, err := s.orch.SaveExistingSynthJobToProject(r.Context(), r.PathValue("job_id"), body.AlbumName, body.TrackTitle)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"saved_slug": slug,
		"saved_file": filename,
	})
}

func (s *Server) proxySynthStream(w http.ResponseWriter, r *http.Request, targetURL string) {
	if r.URL.RawQuery != "" {
		targetURL += "?" + r.URL.RawQuery
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := s.orch.SynthClient.HTTP.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for _, hdr := range []string{"Content-Type", "Content-Length", "Accept-Ranges", "Content-Range", "Content-Disposition", "Cache-Control"} {
		if val := resp.Header.Get(hdr); val != "" {
			w.Header().Set(hdr, val)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (s *Server) handleUpdateTrackABC(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Filename        string `json:"filename"`
		ABCNotation     string `json:"abc_notation"`
		MasteringPreset string `json:"mastering_preset"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st, job, err := s.orch.UpdateTrackABCSynth(r.Context(), r.PathValue("slug"), body.Filename, body.ABCNotation, body.MasteringPreset)
	if err != nil {
		writeSynthError(w, err)
		return
	}
	rewriteSynthAudioURLs(job)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"project": st,
		"job":     job,
	})
}
