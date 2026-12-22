package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/pipeline"
)

func TestHealthAndProjectsEndpoints(t *testing.T) {
	cfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	orch := pipeline.NewOrchestrator(cfg, logbus.New())
	handler := New(orch)

	// GET /api/health
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/health HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var health map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	tools, _ := health["tools"].(map[string]any)
	if tools["ffmpeg"] != true || tools["ffprobe"] != true || tools["yt_dlp"] != true || tools["agy"] != true {
		t.Fatalf("unexpected tools health: %+v", tools)
	}

	// GET /api/projects
	req2 := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("/api/projects HTTP %d: %s", rec2.Code, rec2.Body.String())
	}
	var projResp struct {
		Projects []struct {
			Name   string `json:"name"`
			Slug   string `json:"slug"`
			Tracks []any  `json:"tracks"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &projResp); err != nil {
		t.Fatalf("decode projects: %v", err)
	}
	foundBebop := false
	for _, p := range projResp.Projects {
		if p.Name == "Midnight Bebop" && len(p.Tracks) == 11 {
			foundBebop = true
		}
	}
	if !foundBebop {
		t.Fatalf("Midnight Bebop (11 tracks) not found in /api/projects: %+v", projResp.Projects)
	}

	// GET / (embedded static UI)
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || rec3.Body.Len() < 500 {
		t.Fatalf("unexpected / response: code=%d len=%d", rec3.Code, rec3.Body.Len())
	}
	if !strings.Contains(rec3.Body.String(), `<meta name="color-scheme" content="light dark"`) {
		t.Fatalf("embedded SPA HTML missing dark/bright color-scheme meta tag")
	}

	if gotModel, _ := health["agy_model"].(string); gotModel != "gemini-4-neon-medium" {
		t.Fatalf("expected agy_model=gemini-4-neon-medium, got %q", gotModel)
	}

	if _, ok := health["synth"]; !ok {
		t.Fatalf("expected synth status in /api/health")
	}

	// GET /api/presets
	req4 := httptest.NewRequest(http.MethodGet, "/api/presets", nil)
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("/api/presets HTTP %d: %s", rec4.Code, rec4.Body.String())
	}
	var presetsResp struct {
		Presets []struct {
			ID string `json:"id"`
		} `json:"presets"`
	}
	if err := json.Unmarshal(rec4.Body.Bytes(), &presetsResp); err != nil {
		t.Fatalf("decode presets: %v", err)
	}
	if len(presetsResp.Presets) != 5 || presetsResp.Presets[0].ID != "jazz_club" {
		t.Fatalf("expected 5 ABC Synth presets starting with jazz_club, got %+v", presetsResp.Presets)
	}

	// GET /api/reference/genres works locally in pure Go (0 Colab credits).
	reqGenres := httptest.NewRequest(http.MethodGet, "/api/reference/genres?q=jazz&dna_for=Cool%20Jazz", nil)
	recGenres := httptest.NewRecorder()
	handler.ServeHTTP(recGenres, reqGenres)
	if recGenres.Code != http.StatusOK || !strings.Contains(recGenres.Body.String(), "Cool Jazz") {
		t.Fatalf("pure-Go /api/reference/genres failed: code=%d body=%s", recGenres.Code, recGenres.Body.String())
	}

	// Isolated publish-only + dynamic-thumbnail guard test using temp dir (independent of live projects/).
	isoRoot := t.TempDir()
	isoProj := filepath.Join(isoRoot, "projects", "Fresh Draft")
	isoOut := filepath.Join(isoRoot, "outputs")
	_ = os.MkdirAll(isoProj, 0o755)
	_ = os.MkdirAll(isoOut, 0o755)
	_ = os.WriteFile(filepath.Join(isoProj, "01 - Opening.wav"), []byte("RIFF0000WAVE"), 0o644)
	isoCfg := &config.Config{
		RootDir:          isoRoot,
		ProjectsDir:      filepath.Join(isoRoot, "projects"),
		OutputsDir:       isoOut,
		CacheDir:         filepath.Join(isoOut, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	isoHandler := New(pipeline.NewOrchestrator(isoCfg, logbus.New()))

	req5 := httptest.NewRequest(http.MethodPost, "/api/projects/fresh-draft/publish-only", nil)
	rec5 := httptest.NewRecorder()
	isoHandler.ServeHTTP(rec5, req5)
	if rec5.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 when publishing without rendered video, got %d (%s)", rec5.Code, rec5.Body.String())
	}

	req6 := httptest.NewRequest(http.MethodPost, "/api/projects/fresh-draft/render", nil)
	rec6 := httptest.NewRecorder()
	isoHandler.ServeHTTP(rec6, req6)
	if rec6.Code != http.StatusBadRequest || !strings.Contains(strings.ToLower(rec6.Body.String()), "dynamic ai thumbnail") {
		t.Fatalf("expected HTTP 400 dynamic thumbnail guard on render, got %d (%s)", rec6.Code, rec6.Body.String())
	}

	// GET /api/seo-presets & GET /api/synth/status
	seoGet := httptest.NewRequest(http.MethodGet, "/api/seo-presets", nil)
	seoGetRec := httptest.NewRecorder()
	isoHandler.ServeHTTP(seoGetRec, seoGet)
	if seoGetRec.Code != http.StatusOK || !strings.Contains(seoGetRec.Body.String(), "high_ctr_ambient_focus") {
		t.Fatalf("GET /api/seo-presets failed: %d %s", seoGetRec.Code, seoGetRec.Body.String())
	}

	synthReq := httptest.NewRequest(http.MethodGet, "/api/synth/status", nil)
	synthRec := httptest.NewRecorder()
	isoHandler.ServeHTTP(synthRec, synthReq)
	if synthRec.Code != http.StatusOK || !strings.Contains(synthRec.Body.String(), `"synth"`) {
		t.Fatalf("GET /api/synth/status failed: %d %s", synthRec.Code, synthRec.Body.String())
	}
}

func TestResetAndCancelEndpoints(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Demo Mix")
	outDir := filepath.Join(outRoot, "demo-mix")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatalf("mkdir albumDir: %v", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir outDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), []byte("RIFF0000WAVE"), 0o644); err != nil {
		t.Fatalf("write track: %v", err)
	}
	masterPath := filepath.Join(outDir, "master_mix.wav")
	if err := os.WriteFile(masterPath, []byte("master"), 0o644); err != nil {
		t.Fatalf("write master: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "demo-mix_final.part.mp4"), []byte("part"), 0o644); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := model.SaveProjectState(&model.ProjectState{
		Name:            "Demo Mix",
		Slug:            "demo-mix",
		ProjectDir:      albumDir,
		OutputDir:       outDir,
		Status:          "error",
		LastError:       "previous crash",
		MasterAudioPath: masterPath,
	}); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := pipeline.NewOrchestrator(cfg, logbus.New())
	handler := New(orch)

	// Cancel when idle returns 200 ok=true, cancelled=false.
	cancelReq := httptest.NewRequest(http.MethodPost, "/api/projects/demo-mix/cancel", nil)
	cancelRec := httptest.NewRecorder()
	handler.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("/cancel HTTP %d: %s", cancelRec.Code, cancelRec.Body.String())
	}

	// Render reset returns draft_ready and clears error/partial state.
	resetRenderReq := httptest.NewRequest(http.MethodPost, "/api/projects/demo-mix/reset", bytes.NewBufferString(`{"scope":"render"}`))
	resetRenderRec := httptest.NewRecorder()
	handler.ServeHTTP(resetRenderRec, resetRenderReq)
	if resetRenderRec.Code != http.StatusOK {
		t.Fatalf("/reset(render) HTTP %d: %s", resetRenderRec.Code, resetRenderRec.Body.String())
	}
	var st1 model.ProjectState
	if err := json.Unmarshal(resetRenderRec.Body.Bytes(), &st1); err != nil {
		t.Fatalf("decode reset render: %v", err)
	}
	if st1.Status != "draft_ready" || st1.LastError != "" || st1.HasPartialVideo {
		t.Fatalf("unexpected state after /reset(render): %+v", st1)
	}

	// Full reset returns discovered and clears master audio while keeping tracks.
	resetAllReq := httptest.NewRequest(http.MethodPost, "/api/projects/demo-mix/reset", bytes.NewBufferString(`{"scope":"all"}`))
	resetAllRec := httptest.NewRecorder()
	handler.ServeHTTP(resetAllRec, resetAllReq)
	if resetAllRec.Code != http.StatusOK {
		t.Fatalf("/reset(all) HTTP %d: %s", resetAllRec.Code, resetAllRec.Body.String())
	}
	var st2 model.ProjectState
	if err := json.Unmarshal(resetAllRec.Body.Bytes(), &st2); err != nil {
		t.Fatalf("decode reset all: %v", err)
	}
	if st2.Status != "discovered" || st2.MasterAudioPath != "" || len(st2.Tracks) != 1 {
		t.Fatalf("unexpected state after /reset(all): %+v", st2)
	}
}

func TestReferenceHistoryEndpoints(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       filepath.Join(root, "outputs"),
		CacheDir:         filepath.Join(root, "outputs", "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	_ = os.MkdirAll(cfg.ProjectsDir, 0o755)
	_ = os.MkdirAll(cfg.CacheDir, 0o755)

	orch := pipeline.NewOrchestrator(cfg, logbus.New())
	entry, err := orch.RefPlan.SaveHistoryEntry(model.ReferenceRequest{
		SourceType: "youtube",
		YouTubeURL: "https://www.youtube.com/watch?v=test1",
	}, model.ReferenceAnalysis{
		SourceTitle:     "Saved Reference",
		MedianBPM:       90,
		DominantKey:     "C minor",
		CombinedCaption: "Warm vintage Rhodes and upright bass",
	})
	if err != nil {
		t.Fatalf("SaveHistoryEntry: %v", err)
	}

	handler := New(orch)

	// GET /api/reference/history
	getReq := httptest.NewRequest(http.MethodGet, "/api/reference/history", nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/reference/history HTTP %d: %s", getRec.Code, getRec.Body.String())
	}
	var listResp struct {
		History []model.ReferenceHistoryEntry `json:"history"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(listResp.History) != 1 || listResp.History[0].ID != entry.ID {
		t.Fatalf("unexpected history response: %+v", listResp.History)
	}

	// DELETE /api/reference/history/{id}
	delReq := httptest.NewRequest(http.MethodDelete, "/api/reference/history/"+entry.ID, nil)
	delRec := httptest.NewRecorder()
	handler.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/reference/history HTTP %d: %s", delRec.Code, delRec.Body.String())
	}
	var delResp struct {
		OK      bool                          `json:"ok"`
		History []model.ReferenceHistoryEntry `json:"history"`
	}
	if err := json.Unmarshal(delRec.Body.Bytes(), &delResp); err != nil {
		t.Fatalf("decode delete response: %v", err)
	}
	if !delResp.OK || len(delResp.History) != 0 {
		t.Fatalf("expected empty history after delete, got %+v", delResp)
	}
}

func TestProjectAudioEndpointAndTraversalGuard(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Audition Album")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Dawn.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:     root,
		ProjectsDir: projRoot,
		OutputsDir:  outRoot,
		CacheDir:    filepath.Join(outRoot, "_cache"),
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	okReq := httptest.NewRequest(http.MethodGet, "/projects-audio/audition-album/01%20-%20Dawn.wav", nil)
	okRec := httptest.NewRecorder()
	handler.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK || !strings.HasPrefix(okRec.Body.String(), "RIFF") {
		t.Fatalf("expected 200 audio stream, got %d (%q)", okRec.Code, okRec.Body.String())
	}

	badReq := httptest.NewRequest(http.MethodGet, "/projects-audio/audition-album/..%2F..%2Fsecret.txt", nil)
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest && badRec.Code != http.StatusNotFound {
		t.Fatalf("expected traversal rejection, got %d", badRec.Code)
	}
}

func TestUploadSingleTrackAndVideoImageTargetEndpoints(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       filepath.Join(root, "outputs"),
		CacheDir:         filepath.Join(root, "outputs", "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	_ = os.MkdirAll(cfg.ProjectsDir, 0o755)
	_ = os.MkdirAll(cfg.OutputsDir, 0o755)

	orch := pipeline.NewOrchestrator(cfg, logbus.New())
	handler := New(orch)

	// 1. Multipart POST /api/projects/upload-track creates a 1-track project with natural length.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("project_name", "Rainy Cafe Single")
	fw, err := mw.CreateFormFile("file", "rainy_cafe.mp3")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("ID3\x03\x00\x00\x00\x00\x00\x00dummy-mp3-audio"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/projects/upload-track", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	handler.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload-track HTTP %d: %s", upRec.Code, upRec.Body.String())
	}
	var st model.ProjectState
	if err := json.Unmarshal(upRec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode upload-track: %v", err)
	}
	if st.Slug != "rainy-cafe-single" || len(st.Tracks) != 1 || st.PublishConfig.TargetMinutes != 0 || st.PublishConfig.CrossfadeSec != 0 {
		t.Fatalf("unexpected uploaded single-track state: slug=%q tracks=%d pub=%+v", st.Slug, len(st.Tracks), st.PublishConfig)
	}

	// 2. Seed candidates & approved thumbnail, then assign separate video image without touching thumbnail.
	st.Candidates = []model.ImageCandidate{
		{ID: "c1", LocalPath: filepath.Join(st.OutputDir, "c1.jpg")},
		{ID: "c2", LocalPath: filepath.Join(st.OutputDir, "c2.jpg")},
	}
	st.SelectedImageID = "c1"
	st.ThumbnailApproved = true
	if err := model.SaveProjectState(&st); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	selReq := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/"+st.Slug+"/select-image",
		bytes.NewBufferString(`{"candidate_id":"c2","target":"video"}`),
	)
	selRec := httptest.NewRecorder()
	handler.ServeHTTP(selRec, selReq)
	if selRec.Code != http.StatusOK {
		t.Fatalf("select-image(video) HTTP %d: %s", selRec.Code, selRec.Body.String())
	}
	var st2 model.ProjectState
	if err := json.Unmarshal(selRec.Body.Bytes(), &st2); err != nil {
		t.Fatalf("decode select-image: %v", err)
	}
	if st2.SelectedImageID != "c1" || !st2.ThumbnailApproved || st2.PublishConfig.VideoImageMode != "custom_image" || st2.PublishConfig.VideoImageID != "c2" {
		t.Fatalf("unexpected state after select-image(video): sel=%q approved=%v pub=%+v", st2.SelectedImageID, st2.ThumbnailApproved, st2.PublishConfig)
	}

	// 3. Switching to plain_same mode persists cleanly.
	modeReq := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/"+st.Slug+"/select-image",
		bytes.NewBufferString(`{"video_image_mode":"plain_same"}`),
	)
	modeRec := httptest.NewRecorder()
	handler.ServeHTTP(modeRec, modeReq)
	if modeRec.Code != http.StatusOK {
		t.Fatalf("select-image(plain_same) HTTP %d: %s", modeRec.Code, modeRec.Body.String())
	}
	var st3 model.ProjectState
	if err := json.Unmarshal(modeRec.Body.Bytes(), &st3); err != nil {
		t.Fatalf("decode mode response: %v", err)
	}
	if st3.PublishConfig.VideoImageMode != "plain_same" {
		t.Fatalf("expected plain_same, got %q", st3.PublishConfig.VideoImageMode)
	}
}

func TestDAWEndpoints(t *testing.T) {
	realCfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Studio DAW Test")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Felt Piano.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		FFmpegBin:        realCfg.FFmpegBin,
		FFprobeBin:       realCfg.FFprobeBin,
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	// GET /api/daw/{slug}/session
	getReq := httptest.NewRequest(http.MethodGet, "/api/daw/studio-daw-test/session", nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET DAW session HTTP %d: %s", getRec.Code, getRec.Body.String())
	}
	var bundle pipeline.DAWSessionBundle
	if err := json.Unmarshal(getRec.Body.Bytes(), &bundle); err != nil {
		t.Fatalf("decode DAW session: %v", err)
	}
	if bundle.Session == nil || len(bundle.Session.Tracks) != 2 || len(bundle.Session.Tracks[0].Clips) != 1 {
		t.Fatalf("unexpected default DAW session: %+v", bundle)
	}

	// PUT /api/daw/{slug}/session
	bundle.Session.BPM = 96
	rawSess, _ := json.Marshal(bundle.Session)
	putReq := httptest.NewRequest(http.MethodPut, "/api/daw/studio-daw-test/session", bytes.NewReader(rawSess))
	putRec := httptest.NewRecorder()
	handler.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK || !strings.Contains(putRec.Body.String(), `"bpm":96`) {
		t.Fatalf("PUT DAW session failed: %d %s", putRec.Code, putRec.Body.String())
	}

	// GET /daw-audio/{slug}/{filename} + traversal guard
	audReq := httptest.NewRequest(http.MethodGet, "/daw-audio/studio-daw-test/01%20-%20Felt%20Piano.wav", nil)
	audRec := httptest.NewRecorder()
	handler.ServeHTTP(audRec, audReq)
	if audRec.Code != http.StatusOK || !strings.HasPrefix(audRec.Body.String(), "RIFF") {
		t.Fatalf("GET /daw-audio failed: %d %q", audRec.Code, audRec.Body.String())
	}
}

func TestSingleTracksAndSuggestScheduleEndpoints(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Night Album")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track One.wav"), []byte("RIFF0000WAVEfmt "), 0o644)
	_ = os.WriteFile(filepath.Join(albumDir, "02 - Track Two.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	// 1. GET /api/youtube/suggest-schedule returns valid UTC timestamps.
	suggReq := httptest.NewRequest(http.MethodGet, "/api/youtube/suggest-schedule?slug=night-album&count=2&interval_hours=24", nil)
	suggRec := httptest.NewRecorder()
	handler.ServeHTTP(suggRec, suggReq)
	if suggRec.Code != http.StatusOK || !strings.Contains(suggRec.Body.String(), "UTC") {
		t.Fatalf("GET /api/youtube/suggest-schedule failed: %d %s", suggRec.Code, suggRec.Body.String())
	}
	var suggResp struct {
		Suggestions []pipeline.UTCScheduleSuggestion `json:"suggestions"`
	}
	if err := json.Unmarshal(suggRec.Body.Bytes(), &suggResp); err != nil || len(suggResp.Suggestions) != 2 {
		t.Fatalf("decode suggest-schedule: err=%v body=%s", err, suggRec.Body.String())
	}

	// 2. POST /api/projects/{slug}/single-tracks?action=schedule_queue queues 1-track natural jobs.
	payload := map[string]any{
		"action":         "schedule_queue",
		"thumbnail_mode": "shared",
		"tracks": []map[string]string{
			{"filename": "01 - Track One.wav", "publish_at": suggResp.Suggestions[0].PublishAt},
			{"filename": "02 - Track Two.wav", "publish_at": suggResp.Suggestions[1].PublishAt},
		},
	}
	raw, _ := json.Marshal(payload)
	batchReq := httptest.NewRequest(http.MethodPost, "/api/projects/night-album/single-tracks", bytes.NewReader(raw))
	batchRec := httptest.NewRecorder()
	handler.ServeHTTP(batchRec, batchReq)
	if batchRec.Code != http.StatusOK {
		t.Fatalf("POST /single-tracks HTTP %d: %s", batchRec.Code, batchRec.Body.String())
	}
	var batchResp pipeline.BatchSingleTracksResult
	if err := json.Unmarshal(batchRec.Body.Bytes(), &batchResp); err != nil {
		t.Fatalf("decode /single-tracks: %v", err)
	}
	if !batchResp.OK || len(batchResp.Jobs) != 2 || len(batchResp.Projects) != 2 {
		t.Fatalf("unexpected /single-tracks result: %+v", batchResp)
	}
	if batchResp.Projects[0].PublishConfig.TargetMinutes != 0 || batchResp.Projects[0].PublishConfig.CrossfadeSec != 0 {
		t.Fatalf("expected true 1x track length (target=0, crossfade=0), got %+v", batchResp.Projects[0].PublishConfig)
	}
}

func TestRegeneratePersistsArtworkSearchMode(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Preset Mode Test")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	reqBody := `{
		"section": "images",
		"thumbnail_preset_id": "ch_sileo",
		"artwork_search_mode": "preset_ref",
		"reference_image_url": "/outputs/_cache/preset_refs/ch_sileo_ref_1.jpg"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/projects/preset-mode-test/regenerate", bytes.NewBufferString(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /regenerate HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var st model.ProjectState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode /regenerate: %v", err)
	}
	if st.PublishConfig.ArtworkSearchMode != "preset_ref" || st.ThumbnailPresetID != "ch_sileo" {
		t.Fatalf("expected artwork_search_mode=preset_ref and thumbnail_preset_id=ch_sileo, got pub=%+v preset=%q", st.PublishConfig, st.ThumbnailPresetID)
	}
	if len(st.ImageQueries) == 0 {
		t.Fatalf("expected fallback image queries to be populated")
	}
}

func TestSingleTracksEnsureNestedAndPerTrackMetadata(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Velvet Hours")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Rainy Window.wav"), []byte("RIFF0000WAVEfmt "), 0o644)
	_ = os.WriteFile(filepath.Join(albumDir, "02 - Blue Lamp.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	payload := map[string]any{
		"action": "ensure",
		"tracks": []map[string]string{
			{
				"filename":         "01 - Rainy Window.wav",
				"thumbnail_prompt": "Warm amber raindrop bokeh on glass",
				"title":            "Rainy Window (1-Track)",
				"description":      "Custom single track description",
			},
		},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/projects/velvet-hours/single-tracks", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /single-tracks(ensure) HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var resp pipeline.BatchSingleTracksResult
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode /single-tracks(ensure): %v", err)
	}
	expectedOut := filepath.Join(outRoot, "velvet-hours", "tracks", "rainy-window")
	if resp.Project == nil || filepath.Clean(resp.Project.OutputDir) != filepath.Clean(expectedOut) {
		t.Fatalf("expected nested OutputDir %q, got %+v", expectedOut, resp.Project)
	}
	if resp.Project.Seo == nil || resp.Project.Seo.Description != "Custom single track description" {
		t.Fatalf("expected custom per-track description saved, got %+v", resp.Project.Seo)
	}
}

func TestYouTubeScheduleAndTimeRangeEndpoints(t *testing.T) {
	root := t.TempDir()
	outRoot := filepath.Join(root, "outputs")
	cacheRoot := filepath.Join(outRoot, "_cache")
	_ = os.MkdirAll(cacheRoot, 0o755)
	_ = os.MkdirAll(filepath.Join(root, "secrets"), 0o755)

	futureSlot := time.Now().UTC().Add(36 * time.Hour).Truncate(time.Hour)
	catalogJSON, _ := json.Marshal(map[string]any{
		"synced_at": time.Now().UTC().Format(time.RFC3339),
		"videos": []model.ChannelVideo{
			{
				ID:            "sched_vid_1",
				Title:         "Upcoming Channel Mix",
				URL:           "https://www.youtube.com/watch?v=sched_vid_1",
				PrivacyStatus: "private",
				PublishAt:     futureSlot.Format(time.RFC3339),
			},
		},
	})
	_ = os.WriteFile(filepath.Join(cacheRoot, "channel_catalog.json"), catalogJSON, 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       outRoot,
		CacheDir:         cacheRoot,
		SecretsDir:       filepath.Join(root, "secrets"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	schedReq := httptest.NewRequest(http.MethodGet, "/api/youtube/schedule", nil)
	schedRec := httptest.NewRecorder()
	handler.ServeHTTP(schedRec, schedReq)
	if schedRec.Code != http.StatusOK {
		t.Fatalf("GET /api/youtube/schedule HTTP %d: %s", schedRec.Code, schedRec.Body.String())
	}
	var schedResp pipeline.ChannelScheduleOverview
	if err := json.Unmarshal(schedRec.Body.Bytes(), &schedResp); err != nil {
		t.Fatalf("decode /api/youtube/schedule: %v", err)
	}
	if len(schedResp.Upcoming) != 1 || schedResp.Upcoming[0].ID != "sched_vid_1" {
		t.Fatalf("expected 1 upcoming cached YouTube video, got %+v", schedResp.Upcoming)
	}

	suggReq := httptest.NewRequest(http.MethodGet, "/api/youtube/suggest-schedule?time_range=morning_utc&count=3&interval_hours=24", nil)
	suggRec := httptest.NewRecorder()
	handler.ServeHTTP(suggRec, suggReq)
	if suggRec.Code != http.StatusOK {
		t.Fatalf("GET /api/youtube/suggest-schedule HTTP %d: %s", suggRec.Code, suggRec.Body.String())
	}
	var suggResp struct {
		Suggestions []pipeline.UTCScheduleSuggestion `json:"suggestions"`
		Schedule    *pipeline.ChannelScheduleOverview `json:"schedule"`
	}
	if err := json.Unmarshal(suggRec.Body.Bytes(), &suggResp); err != nil {
		t.Fatalf("decode /api/youtube/suggest-schedule: %v", err)
	}
	if len(suggResp.Suggestions) != 3 || suggResp.Schedule == nil {
		t.Fatalf("expected 3 suggestions and schedule overview, got len=%d sched=%+v", len(suggResp.Suggestions), suggResp.Schedule)
	}
	for _, s := range suggResp.Suggestions {
		tm, _ := time.Parse(time.RFC3339, s.PublishAt)
		if tm.Hour() < 6 || tm.Hour() > 11 {
			t.Fatalf("expected morning_utc hour in 6..11, got %d (%s)", tm.Hour(), s.UTCLabel)
		}
	}
}

func TestYouTubePlaylistsEndpointCacheAndRefresh(t *testing.T) {
	root := t.TempDir()
	outRoot := filepath.Join(root, "outputs")
	cacheRoot := filepath.Join(outRoot, "_cache")
	_ = os.MkdirAll(cacheRoot, 0o755)
	_ = os.MkdirAll(filepath.Join(root, "secrets"), 0o755)

	validCacheJSON, _ := json.Marshal(map[string]any{
		"synced_at": time.Now().UTC().Format(time.RFC3339),
		"videos":    []any{},
		"playlists": []map[string]any{
			{
				"id":             "PL123",
				"title":          "Late Night Jazz",
				"privacy_status": "public",
				"item_count":     4,
			},
		},
	})
	cachePath := filepath.Join(cacheRoot, "channel_catalog.json")
	_ = os.WriteFile(cachePath, validCacheJSON, 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       outRoot,
		CacheDir:         cacheRoot,
		SecretsDir:       filepath.Join(root, "secrets"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	// 1. ?cached=1 returns cached playlists when non-nil and fresh.
	cachedReq := httptest.NewRequest(http.MethodGet, "/api/youtube/playlists?cached=1", nil)
	cachedRec := httptest.NewRecorder()
	handler.ServeHTTP(cachedRec, cachedReq)
	if cachedRec.Code != http.StatusOK {
		t.Fatalf("GET /api/youtube/playlists?cached=1 HTTP %d: %s", cachedRec.Code, cachedRec.Body.String())
	}
	var cachedResp struct {
		Playlists []struct {
			ID            string `json:"id"`
			Title         string `json:"title"`
			PrivacyStatus string `json:"privacy_status"`
			ItemCount     int64  `json:"item_count"`
		} `json:"playlists"`
	}
	if err := json.Unmarshal(cachedRec.Body.Bytes(), &cachedResp); err != nil {
		t.Fatalf("decode cached playlists: %v", err)
	}
	if len(cachedResp.Playlists) != 1 || cachedResp.Playlists[0].ID != "PL123" || cachedResp.Playlists[0].ItemCount != 4 {
		t.Fatalf("unexpected cached playlists: %+v", cachedResp.Playlists)
	}

	// 2. Default (or ?refresh=1) bypasses cache even when cache is fresh (errors in offline test env without credentials).
	refreshReq := httptest.NewRequest(http.MethodGet, "/api/youtube/playlists", nil)
	refreshRec := httptest.NewRecorder()
	handler.ServeHTTP(refreshRec, refreshReq)
	if refreshRec.Code == http.StatusOK {
		t.Fatalf("expected live refresh attempt without credentials to bypass cache and return error, got 200: %s", refreshRec.Body.String())
	}

	// 3. ?cached=1 with stale "playlists": null also bypasses cache instead of returning null.
	nullCacheJSON, _ := json.Marshal(map[string]any{
		"synced_at": time.Now().UTC().Format(time.RFC3339),
		"videos":    []any{},
		"playlists": nil,
	})
	_ = os.WriteFile(cachePath, nullCacheJSON, 0o644)
	nullReq := httptest.NewRequest(http.MethodGet, "/api/youtube/playlists?cached=1", nil)
	nullRec := httptest.NewRecorder()
	handler.ServeHTTP(nullRec, nullReq)
	if nullRec.Code == http.StatusOK {
		t.Fatalf("expected null-playlists cache to trigger live refresh instead of returning stale null: %s", nullRec.Body.String())
	}
}

func TestUpdateSEOSyncsTopLevelPresetIDs(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Preset Sync Album")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	setReq := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/preset-sync-album/seo",
		bytes.NewBufferString(`{
			"publish_config": {
				"target_minutes": 60,
				"crossfade_sec": 5,
				"channel_brand_name": "Silver Spoon Music",
				"privacy_status": "private",
				"thumbnail_preset_id": "ch_lee",
				"seo_preset_id": "ch_ksu4000"
			}
		}`),
	)
	setRec := httptest.NewRecorder()
	handler.ServeHTTP(setRec, setReq)
	if setRec.Code != http.StatusOK {
		t.Fatalf("POST /seo HTTP %d: %s", setRec.Code, setRec.Body.String())
	}
	var st model.ProjectState
	if err := json.Unmarshal(setRec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode /seo: %v", err)
	}
	if st.ThumbnailPresetID != "ch_lee" || st.PublishConfig.ThumbnailPresetID != "ch_lee" {
		t.Fatalf("expected ThumbnailPresetID=ch_lee on both top-level and publish_config, got top=%q pub=%q", st.ThumbnailPresetID, st.PublishConfig.ThumbnailPresetID)
	}
	if st.SEOPresetID != "ch_ksu4000" || st.PublishConfig.SEOPresetID != "ch_ksu4000" {
		t.Fatalf("expected SEOPresetID=ch_ksu4000 on both top-level and publish_config, got top=%q pub=%q", st.SEOPresetID, st.PublishConfig.SEOPresetID)
	}

	clearReq := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/preset-sync-album/seo",
		bytes.NewBufferString(`{
			"publish_config": {
				"target_minutes": 60,
				"crossfade_sec": 5,
				"channel_brand_name": "Silver Spoon Music",
				"privacy_status": "private",
				"thumbnail_preset_id": "",
				"seo_preset_id": ""
			}
		}`),
	)
	clearRec := httptest.NewRecorder()
	handler.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("POST /seo clear HTTP %d: %s", clearRec.Code, clearRec.Body.String())
	}
	var cleared model.ProjectState
	if err := json.Unmarshal(clearRec.Body.Bytes(), &cleared); err != nil {
		t.Fatalf("decode /seo clear: %v", err)
	}
	if cleared.ThumbnailPresetID != "" || cleared.PublishConfig.ThumbnailPresetID != "" ||
		cleared.SEOPresetID != "" || cleared.PublishConfig.SEOPresetID != "" {
		t.Fatalf("expected cleared presets on both top-level and publish_config, got top=(%q,%q) pub=(%q,%q)",
			cleared.ThumbnailPresetID, cleared.SEOPresetID,
			cleared.PublishConfig.ThumbnailPresetID, cleared.PublishConfig.SEOPresetID)
	}
}

func TestUpdateSEOPreservesEditedDescription(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Edited Desc Album")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := pipeline.NewOrchestrator(cfg, logbus.New())
	st, err := orch.GetProject(t.Context(), "edited-desc-album")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	st.Seo = &model.SeoPackage{
		SelectedTitle: "Original Title",
		HookParagraph: "Original AI hook.",
		Description:   "Original AI hook.",
	}
	if err := model.SaveProjectState(st); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	handler := New(orch)
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/edited-desc-album/seo",
		bytes.NewBufferString(`{
			"seo": {
				"title_options": ["Original Title"],
				"selected_title": "Original Title",
				"hook_paragraph": "Original AI hook.",
				"description": "Hand-written note for night owls. Visit https://spam.example.com for nothing.",
				"tags": ["ambient jazz"],
				"hashtags": ["#Jazz"],
				"related_video_ids": [],
				"pinned_comment": "Drop a note."
			}
		}`),
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /seo HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var updated model.ProjectState
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode /seo: %v", err)
	}
	if updated.Seo == nil || !strings.Contains(updated.Seo.Description, "Hand-written note for night owls.") {
		t.Fatalf("expected edited description preserved, got %+v", updated.Seo)
	}
	if strings.Contains(updated.Seo.Description, "https://") {
		t.Fatalf("expected URLs stripped from preserved description, got %q", updated.Seo.Description)
	}
}

func TestCandidateFolderListAndSelectFile(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Folder Picker Album")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), []byte("RIFF0000WAVEfmt "), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := pipeline.NewOrchestrator(cfg, logbus.New())
	st, err := orch.GetProject(t.Context(), "folder-picker-album")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}

	candDir := filepath.Join(st.OutputDir, "candidates")
	_ = os.MkdirAll(candDir, 0o755)
	activeFile := filepath.Join(candDir, "pexels_111.jpg")
	archivedFile := filepath.Join(candDir, "unsplash_photo-999.jpg")
	_ = os.WriteFile(activeFile, []byte("fakejpg-active"), 0o644)
	_ = os.WriteFile(archivedFile, []byte("fakejpg-archived"), 0o644)

	st.Candidates = []model.ImageCandidate{
		{
			ID:         "pexels_111",
			Provider:   "pexels",
			LocalPath:  activeFile,
			PreviewURL: "/outputs/folder-picker-album/candidates/pexels_111.jpg",
		},
	}
	st.SelectedImageID = "pexels_111"
	if err := model.SaveProjectState(st); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	handler := New(orch)

	// 1. Listing candidate folder returns both active and archived files.
	listReq := httptest.NewRequest(http.MethodGet, "/api/projects/folder-picker-album/candidate-files", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /candidate-files HTTP %d: %s", listRec.Code, listRec.Body.String())
	}
	var list pipeline.CandidateFolderList
	if err := json.Unmarshal(listRec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode /candidate-files: %v", err)
	}
	if list.Count != 2 || len(list.Items) != 2 {
		t.Fatalf("expected 2 candidate files, got count=%d len=%d", list.Count, len(list.Items))
	}
	seenArchived := false
	for _, item := range list.Items {
		if item.Filename == "unsplash_photo-999.jpg" {
			seenArchived = true
			if item.InPool {
				t.Fatalf("expected archived file to have in_pool=false")
			}
			if item.Provider != "unsplash" {
				t.Fatalf("expected inferred provider=unsplash, got %q", item.Provider)
			}
		}
	}
	if !seenArchived {
		t.Fatalf("expected archived file in /candidate-files response: %+v", list.Items)
	}

	// 2. Selecting archived file by filename registers it and switches SelectedImageID.
	selReq := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/folder-picker-album/select-image",
		bytes.NewBufferString(`{"filename":"unsplash_photo-999.jpg","target":"thumbnail"}`),
	)
	selRec := httptest.NewRecorder()
	handler.ServeHTTP(selRec, selReq)
	if selRec.Code != http.StatusOK {
		t.Fatalf("POST /select-image HTTP %d: %s", selRec.Code, selRec.Body.String())
	}
	var updated model.ProjectState
	if err := json.Unmarshal(selRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode /select-image: %v", err)
	}
	if updated.SelectedImageID != "unsplash_photo-999" {
		t.Fatalf("expected SelectedImageID=unsplash_photo-999, got %q", updated.SelectedImageID)
	}
	if len(updated.Candidates) != 2 {
		t.Fatalf("expected archived candidate added to pool (len=2), got %d", len(updated.Candidates))
	}

	// 3. Reject path traversal filenames.
	badReq := httptest.NewRequest(
		http.MethodPost,
		"/api/projects/folder-picker-album/select-image",
		bytes.NewBufferString(`{"filename":"../secret.jpg","target":"thumbnail"}`),
	)
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 for path traversal filename, got %d", badRec.Code)
	}
}

func TestCreateProjectFolderEndpoint(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	_ = os.MkdirAll(projRoot, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	handler := New(pipeline.NewOrchestrator(cfg, logbus.New()))

	// Empty name rejected
	bad := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(`{"name":"   "}`))
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty name, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// Valid folder created & visible in GET /api/projects
	req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(`{"name":"Late Night Sketches"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/projects HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var created model.ProjectState
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created project: %v", err)
	}
	if created.Slug == "" {
		t.Fatalf("expected non-empty slug in created project")
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/projects HTTP %d: %s", listRec.Code, listRec.Body.String())
	}
	if !bytes.Contains(listRec.Body.Bytes(), []byte(created.Slug)) {
		t.Fatalf("created project %q not found in /api/projects", created.Slug)
	}
}
