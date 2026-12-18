package pipeline

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/synth"
	"videocreator/studio/internal/video"
)

func TestInterruptedSessionDetectionAndReset(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	cacheRoot := filepath.Join(outRoot, "_cache")

	albumDir := filepath.Join(projRoot, "Test Mix")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatalf("mkdir albumDir: %v", err)
	}
	trackPath := filepath.Join(albumDir, "01 - Opening Groove.wav")
	if err := os.WriteFile(trackPath, []byte("RIFF0000WAVE"), 0o644); err != nil {
		t.Fatalf("write dummy track: %v", err)
	}

	outDir := filepath.Join(outRoot, "test-mix")
	if err := os.MkdirAll(filepath.Join(outDir, "slides"), 0o755); err != nil {
		t.Fatalf("mkdir outDir: %v", err)
	}
	masterPath := filepath.Join(outDir, "master_mix.wav")
	if err := os.WriteFile(masterPath, []byte("master"), 0o644); err != nil {
		t.Fatalf("write master: %v", err)
	}
	finalVideo := filepath.Join(outDir, "test-mix_final.mp4")
	partVideo := video.PartialVideoPath(finalVideo)
	if err := os.WriteFile(partVideo, []byte("partial"), 0o644); err != nil {
		t.Fatalf("write partVideo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "slides.txt"), []byte("file 'x.jpg'\n"), 0o644); err != nil {
		t.Fatalf("write slides.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "channel_brand.png"), []byte("png"), 0o644); err != nil {
		t.Fatalf("write channel_brand.png: %v", err)
	}

	seedState := &model.ProjectState{
		Name:            "Test Mix",
		Slug:            "test-mix",
		ProjectDir:      albumDir,
		OutputDir:       outDir,
		Status:          "rendering",
		MasterAudioPath: masterPath,
		MasterDuration:  120,
		Seo:             &model.SeoPackage{SelectedTitle: "Test Mix"},
	}
	if err := model.SaveProjectState(seedState); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         cacheRoot,
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	st, err := orch.GetProject(context.Background(), "test-mix")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if !st.SessionInterrupted || st.InterruptedStage != "rendering" || !st.HasPartialVideo {
		t.Fatalf("expected interrupted rendering state with partial video, got interrupted=%v stage=%q partial=%v",
			st.SessionInterrupted, st.InterruptedStage, st.HasPartialVideo)
	}

	// Render-only reset clears render artifacts & interruption state while keeping master audio and SEO.
	afterRenderReset, err := orch.ResetProjectSession(context.Background(), "test-mix", "render")
	if err != nil {
		t.Fatalf("ResetProjectSession(render): %v", err)
	}
	if afterRenderReset.Status != "draft_ready" || afterRenderReset.SessionInterrupted || afterRenderReset.HasPartialVideo {
		t.Fatalf("unexpected state after render reset: %+v", afterRenderReset)
	}
	if afterRenderReset.MasterAudioPath == "" || afterRenderReset.Seo == nil {
		t.Fatalf("expected master audio and SEO to be preserved after render reset")
	}
	if _, err := os.Stat(partVideo); !os.IsNotExist(err) {
		t.Fatalf("expected partial video to be deleted after render reset")
	}

	// Simulate an error state and run full session reset ("all").
	afterRenderReset.Status = "error"
	afterRenderReset.LastError = "boom"
	if err := model.SaveProjectState(afterRenderReset); err != nil {
		t.Fatalf("SaveProjectState error seed: %v", err)
	}

	afterAllReset, err := orch.ResetProjectSession(context.Background(), "test-mix", "all")
	if err != nil {
		t.Fatalf("ResetProjectSession(all): %v", err)
	}
	if afterAllReset.Status != "discovered" || afterAllReset.LastError != "" || afterAllReset.MasterAudioPath != "" || afterAllReset.Seo != nil {
		t.Fatalf("expected clean discovered state after full reset, got %+v", afterAllReset)
	}
	if len(afterAllReset.Tracks) != 1 {
		t.Fatalf("expected source track in projects/ to be preserved after full reset, got %d", len(afterAllReset.Tracks))
	}
}

func TestResolveVideoSlidesUsesThumbnail(t *testing.T) {
	tmp := t.TempDir()
	cand1 := filepath.Join(tmp, "cand1.jpg")
	cand2 := filepath.Join(tmp, "cand2.jpg")
	thumb := filepath.Join(tmp, "thumbnail_preview.jpg")
	for _, p := range []string{cand1, cand2, thumb} {
		if err := os.WriteFile(p, []byte("imgdata"), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	orch := &Orchestrator{}
	st := &model.ProjectState{
		SelectedImageID: "c1",
		ThumbnailPath:   thumb,
		MasterDuration:  20,
		Chapters: []model.Chapter{
			{Index: 1, Title: "Track 1", StartSec: 0},
			{Index: 2, Title: "Track 2", StartSec: 10},
		},
		Candidates: []model.ImageCandidate{
			{ID: "c1", LocalPath: cand1},
			{ID: "c2", LocalPath: cand2},
		},
	}

	// 1. Static video reuses the rendered thumbnail image.
	art, slides := orch.resolveVideoSlides(st, model.PublishConfig{ChangeImagePerTrack: false})
	if art != thumb || slides != nil {
		t.Fatalf("expected thumbnail path %q with nil slides, got art=%q slides=%+v", thumb, art, slides)
	}

	// 2. Multi-image slideshow uses the thumbnail for the primary selected candidate and raw paths for others.
	art2, slides2 := orch.resolveVideoSlides(st, model.PublishConfig{ChangeImagePerTrack: true})
	if art2 != thumb {
		t.Fatalf("expected primary art %q, got %q", thumb, art2)
	}
	if len(slides2) != 2 || slides2[0].ImagePath != thumb || slides2[1].ImagePath != cand2 {
		t.Fatalf("expected slides [thumb, cand2], got %+v", slides2)
	}

	// 2b. Plain base photo mode uses raw cand1 (no styled thumbnail text) both static and in slideshow.
	artPlain, slidesPlain := orch.resolveVideoSlides(st, model.PublishConfig{VideoImageMode: "plain_same", ChangeImagePerTrack: false})
	if artPlain != cand1 || slidesPlain != nil {
		t.Fatalf("plain_same static expected cand1 %q, got art=%q slides=%+v", cand1, artPlain, slidesPlain)
	}
	_, slidesPlainMulti := orch.resolveVideoSlides(st, model.PublishConfig{VideoImageMode: "plain_same", ChangeImagePerTrack: true})
	if len(slidesPlainMulti) != 2 || slidesPlainMulti[0].ImagePath != cand1 || slidesPlainMulti[1].ImagePath != cand2 {
		t.Fatalf("plain_same slideshow expected [cand1, cand2], got %+v", slidesPlainMulti)
	}

	// 2c. Different in-video image mode picks cand2 independently from the thumbnail.
	artCustom, slidesCustom := orch.resolveVideoSlides(st, model.PublishConfig{
		VideoImageMode:      "custom_image",
		VideoImageID:        "c2",
		ChangeImagePerTrack: false,
	})
	if artCustom != cand2 || slidesCustom != nil {
		t.Fatalf("custom_image static expected cand2 %q, got art=%q slides=%+v", cand2, artCustom, slidesCustom)
	}
	_, slidesCustomMulti := orch.resolveVideoSlides(st, model.PublishConfig{
		VideoImageMode:      "custom_image",
		VideoImageID:        "c2",
		ChangeImagePerTrack: true,
	})
	if len(slidesCustomMulti) != 2 || slidesCustomMulti[0].ImagePath != cand2 || slidesCustomMulti[1].ImagePath != cand1 {
		t.Fatalf("custom_image slideshow expected [cand2, cand1], got %+v", slidesCustomMulti)
	}

	// 3. Falls back to selected candidate when thumbnail is missing on disk.
	_ = os.Remove(thumb)
	art3, slides3 := orch.resolveVideoSlides(st, model.PublishConfig{ChangeImagePerTrack: false})
	if art3 != cand1 || slides3 != nil {
		t.Fatalf("expected fallback to cand1 %q, got art=%q slides=%+v", cand1, art3, slides3)
	}
}

func TestUploadSingleTrackAndSeparateVideoImageSelection(t *testing.T) {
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

	orch := NewOrchestrator(cfg, logbus.New())
	wav := synthWAVBytes(48000, 1, false)

	// Upload single track -> defaults to 1-track natural length (TargetMinutes=0, CrossfadeSec=0).
	st, err := orch.UploadSingleTrackProject(context.Background(), "Midnight Rain.wav", wav, "Midnight Rain")
	if err != nil {
		t.Fatalf("UploadSingleTrackProject: %v", err)
	}
	if len(st.Tracks) != 1 || st.PublishConfig.TargetMinutes != 0 || st.PublishConfig.CrossfadeSec != 0 {
		t.Fatalf("expected 1-track natural config (target=0, crossfade=0), got tracks=%d pub=%+v", len(st.Tracks), st.PublishConfig)
	}

	// Second upload with same name creates unique folder without overwriting the first.
	stDup, err := orch.UploadSingleTrackProject(context.Background(), "Midnight Rain.wav", wav, "Midnight Rain")
	if err != nil {
		t.Fatalf("second UploadSingleTrackProject: %v", err)
	}
	if stDup.Slug == st.Slug {
		t.Fatalf("expected unique slug for duplicate upload name, got same %q", stDup.Slug)
	}

	// Seed two candidates + approved thumbnail, then select a different in-video image without invalidating the thumbnail.
	st.Candidates = []model.ImageCandidate{
		{ID: "c1", LocalPath: filepath.Join(st.OutputDir, "c1.jpg")},
		{ID: "c2", LocalPath: filepath.Join(st.OutputDir, "c2.jpg")},
	}
	st.SelectedImageID = "c1"
	st.ThumbnailApproved = true
	if err := model.SaveProjectState(st); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	stVid, err := orch.SelectImage(context.Background(), st.Slug, "c2", "video")
	if err != nil {
		t.Fatalf("SelectImage(video): %v", err)
	}
	if stVid.SelectedImageID != "c1" || !stVid.ThumbnailApproved {
		t.Fatalf("selecting video BG should not alter thumbnail selection/approval: sel=%q approved=%v", stVid.SelectedImageID, stVid.ThumbnailApproved)
	}
	if stVid.PublishConfig.VideoImageMode != "custom_image" || stVid.PublishConfig.VideoImageID != "c2" {
		t.Fatalf("expected custom_image c2, got %+v", stVid.PublishConfig)
	}

	stPlain, err := orch.SetVideoImageMode(context.Background(), st.Slug, "plain_same")
	if err != nil {
		t.Fatalf("SetVideoImageMode: %v", err)
	}
	if stPlain.PublishConfig.VideoImageMode != "plain_same" {
		t.Fatalf("expected plain_same persisted, got %q", stPlain.PublishConfig.VideoImageMode)
	}
}

func TestNormalizeAlbumTrackFilenamesClosesGaps(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Carnival Mix")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatalf("mkdir albumDir: %v", err)
	}
	// Simulate track 02 and 03 manually deleted, leaving 01, 04, 05.
	for _, fn := range []string{
		"01 - Opening Fanfare.wav",
		"04 - Midnight Parade.wav",
		"05 - Dawn Finale.wav",
	} {
		if err := os.WriteFile(filepath.Join(albumDir, fn), []byte("RIFF0000WAVE"), 0o644); err != nil {
			t.Fatalf("write %s: %v", fn, err)
		}
	}

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	st, err := orch.NormalizeAlbumTrackFilenames(context.Background(), "carnival-mix")
	if err != nil {
		t.Fatalf("NormalizeAlbumTrackFilenames: %v", err)
	}
	if len(st.Tracks) != 3 {
		t.Fatalf("expected 3 tracks, got %d", len(st.Tracks))
	}
	want := []string{
		"01 - Opening Fanfare.wav",
		"02 - Midnight Parade.wav",
		"03 - Dawn Finale.wav",
	}
	for i, w := range want {
		if st.Tracks[i].Filename != w {
			t.Fatalf("track %d filename = %q, want %q", i, st.Tracks[i].Filename, w)
		}
	}
}

func TestABCSynthPresetsAndGenerateAlbum(t *testing.T) {
	cleanWAV := synthWAVBytes(48000, 2, false)
	var jobCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/health":
			_ = json.NewEncoder(w).Encode(synth.SynthHealth{
				OK: true, OS: "Windows", SampleRate: 48000, SFZCount: 14, SoundFontCount: 1,
				Binaries: synth.BinaryStatus{Abc2Midi: true, SfizzRender: true, Fluidsynth: true},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/jobs":
			var req synth.JobCreateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			n := jobCalls.Add(1)
			_ = json.NewEncoder(w).Encode(synth.JobState{
				JobID:       "abc_job_" + string(rune('0'+n)),
				Title:       req.Title,
				ABC:         req.ABC,
				Seed:        req.Seed,
				DurationSec: 2.0,
				SampleRate:  48000,
				AudioURL:    "/api/jobs/abc_job_" + string(rune('0'+n)) + "/audio?v=1",
				Mastering:   synth.MasteringConfig{Preset: req.Preset},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/audio"):
			_, _ = w.Write(cleanWAV)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	cfg := &config.Config{
		RootDir:     root,
		ProjectsDir: filepath.Join(root, "projects"),
		OutputsDir:  filepath.Join(root, "outputs"),
		CacheDir:    filepath.Join(root, "outputs", "_cache"),
		SynthURL:    srv.URL,
	}
	_ = os.MkdirAll(cfg.ProjectsDir, 0o755)
	_ = os.MkdirAll(cfg.OutputsDir, 0o755)

	orch := NewOrchestrator(cfg, logbus.New())
	presets := orch.Presets()
	if len(presets) != 5 || presets[0].ID != "jazz_club" {
		t.Fatalf("expected 5 ABC Synth presets starting with jazz_club, got %+v", presets)
	}

	settings := presets[0].Settings
	st, err := orch.GenerateAlbum(context.Background(), GenerateAlbumRequest{
		Plan: model.AlbumPlan{
			AlbumTitle: "Midnight ABC",
			MoodProfile: &model.AlbumMoodProfile{
				MainMood:  "deep nocturnal focus",
				GenreCore: "Ambient Jazz",
				Source:    "step_c_plan",
			},
			Tracks: []model.AlbumTrackSpec{{
				Title:       "Rain On Glass",
				Caption:     "Warm Rhodes EP and upright bass",
				DurationSec: 2,
				ABCNotation: "X:1\nT:Rain On Glass\nM:4/4\nL:1/8\nK:Dm\nD4 F4|\n",
			}},
		},
		Settings: &settings,
	})
	if err != nil {
		t.Fatalf("GenerateAlbum: %v", err)
	}
	if st.Manifest == nil || len(st.Manifest.Tracks) != 1 || st.Manifest.Engine != "abc-synth" {
		t.Fatalf("expected saved abc-synth manifest with 1 track, got %+v", st.Manifest)
	}
	if st.Manifest.Tracks[0].SynthJobID != "abc_job_1" {
		t.Fatalf("unexpected SynthJobID: %q", st.Manifest.Tracks[0].SynthJobID)
	}
	if st.MoodProfile == nil || st.MoodProfile.MainMood != "deep nocturnal focus" {
		t.Fatalf("expected MoodProfile persisted on project state, got %+v", st.MoodProfile)
	}
}

func TestDAWBounceToProject(t *testing.T) {
	realCfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if realCfg.FFmpegBin == "" {
		t.Skip("ffmpeg not installed")
	}

	root := t.TempDir()
	cfg := &config.Config{
		RootDir:     root,
		ProjectsDir: filepath.Join(root, "projects"),
		OutputsDir:  filepath.Join(root, "outputs"),
		CacheDir:    filepath.Join(root, "outputs", "_cache"),
		FFmpegBin:   realCfg.FFmpegBin,
		FFprobeBin:  realCfg.FFprobeBin,
	}
	albumDir := filepath.Join(cfg.ProjectsDir, "DAW Mix")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(cfg.OutputsDir, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Opening.wav"), synthWAVBytes(48000, 2, false), 0o644)

	orch := NewOrchestrator(cfg, logbus.New())
	bundle, err := orch.GetDAWSession(context.Background(), "daw-mix")
	if err != nil || len(bundle.Session.Tracks) < 1 || len(bundle.Session.Tracks[0].Clips) != 1 {
		t.Fatalf("GetDAWSession failed: %v %+v", err, bundle)
	}

	exportedProj, outName, err := orch.BounceDAWToProject(context.Background(), "daw-mix", model.DAWBounceRequest{
		TargetProject: "DAW Mastered",
		Filename:      "01 - Full Arrangement.wav",
		NormalizeLUFS: false,
		Session:       *bundle.Session,
	})
	if err != nil {
		t.Fatalf("BounceDAWToProject failed: %v", err)
	}
	if outName != "01 - Full Arrangement.wav" || exportedProj.Slug != "daw-mastered" || len(exportedProj.Tracks) != 1 {
		t.Fatalf("unexpected bounced project state: outName=%q proj=%+v", outName, exportedProj)
	}
}

func TestDirectProjectsScanAlbumSingleSplitSharedThumbAndUTCSuggester(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       filepath.Join(root, "outputs"),
		CacheDir:         filepath.Join(root, "outputs", "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	albumDir := filepath.Join(cfg.ProjectsDir, "Midnight Mix")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(cfg.OutputsDir, 0o755)

	wav := synthWAVBytes(48000, 1, false)
	// 1. Loose file placed directly inside projects/ AND a multi-track album folder.
	_ = os.WriteFile(filepath.Join(cfg.ProjectsDir, "Celesta Drift.wav"), wav, 0o644)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Opening Song.wav"), wav, 0o644)
	_ = os.WriteFile(filepath.Join(albumDir, "02 - Closing Song.wav"), wav, 0o644)

	orch := NewOrchestrator(cfg, logbus.New())

	list, err := orch.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	var looseProj, albumProj *model.ProjectState
	for _, p := range list {
		if p.Slug == "celesta-drift" {
			looseProj = p
		}
		if p.Slug == "midnight-mix" {
			albumProj = p
		}
	}
	if looseProj == nil || looseProj.SourceTrackPath == "" || looseProj.PublishConfig.TargetMinutes != 0 || looseProj.PublishConfig.CrossfadeSec != 0 {
		t.Fatalf("expected direct projects/ loose file auto-detected as 1-track natural project, got %+v", looseProj)
	}
	if albumProj == nil || len(albumProj.Tracks) != 2 {
		t.Fatalf("expected midnight-mix with 2 tracks, got %+v", albumProj)
	}

	// Seed an approved thumbnail + candidate on parent album to test shared thumbnail copy & UTC scheduling.
	parentThumb := filepath.Join(albumProj.OutputDir, "thumbnail_preview.jpg")
	parentCand := filepath.Join(albumProj.OutputDir, "c1.jpg")
	_ = os.WriteFile(parentThumb, []byte("thumb-jpg"), 0o644)
	_ = os.WriteFile(parentCand, []byte("cand-jpg"), 0o644)
	albumProj.ThumbnailPath = parentThumb
	albumProj.ThumbnailApproved = true
	albumProj.SelectedImageID = "c1"
	albumProj.Candidates = []model.ImageCandidate{{ID: "c1", LocalPath: parentCand}}
	albumProj.MoodProfile = &model.AlbumMoodProfile{MainMood: "midnight focus jazz"}
	_ = model.SaveProjectState(albumProj)

	// 2. Suggest 2 UTC slots 24h apart and queue both individual tracks with shared thumbnail.
	sugg, err := orch.SuggestUTCSchedule(context.Background(), albumProj.Slug, 2, 24, "")
	if err != nil || len(sugg) != 2 {
		t.Fatalf("SuggestUTCSchedule(2): len=%d err=%v", len(sugg), err)
	}
	t0, err := time.Parse(time.RFC3339, sugg[0].PublishAt)
	t1, _ := time.Parse(time.RFC3339, sugg[1].PublishAt)
	if err != nil || t1.Sub(t0) < 23*time.Hour {
		t.Fatalf("expected ~24h staggered UTC slots, got %+v", sugg)
	}

	res, err := orch.BatchSingleTracksFromAlbum(context.Background(), albumProj.Slug, BatchSingleTracksRequest{
		Action:        "schedule_queue",
		ThumbnailMode: "shared",
		Tracks: []SingleTrackScheduleItem{
			{Filename: "01 - Opening Song.wav", PublishAt: sugg[0].PublishAt},
			{Filename: "02 - Closing Song.wav", PublishAt: sugg[1].PublishAt},
		},
	})
	if err != nil || !res.OK || len(res.Projects) != 2 || len(res.Jobs) != 2 {
		t.Fatalf("BatchSingleTracksFromAlbum(schedule_queue): %+v err=%v", res, err)
	}
	for i, child := range res.Projects {
		if child.ParentProjectSlug != albumProj.Slug || child.PublishConfig.TargetMinutes != 0 || child.PublishConfig.CrossfadeSec != 0 || !child.ThumbnailApproved {
			t.Fatalf("child %d unexpected state: parent=%q target=%d cf=%v thumb=%v",
				i, child.ParentProjectSlug, child.PublishConfig.TargetMinutes, child.PublishConfig.CrossfadeSec, child.ThumbnailApproved)
		}
		if res.Jobs[i].PublishAt != sugg[i].PublishAt || res.Jobs[i].ThumbnailMode != "shared" {
			t.Fatalf("job %d unexpected UTC schedule or mode: %+v", i, res.Jobs[i])
		}
	}

	// 3. Resetting linked single-track project "all" preserves linkage so GetProject still resolves it.
	afterReset, err := orch.ResetProjectSession(context.Background(), res.Projects[0].Slug, "all")
	if err != nil || afterReset.ParentProjectSlug != albumProj.Slug || afterReset.SourceTrackPath == "" || afterReset.PublishConfig.TargetMinutes != 0 {
		t.Fatalf("ResetProjectSession(all) lost linked single-track metadata: %+v err=%v", afterReset, err)
	}
}

func TestBuildSearchOptionsPresetRefsAndExclusions(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "outputs", "_cache")
	refsDir := filepath.Join(cacheDir, "preset_refs")
	if err := os.MkdirAll(refsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ref1 := filepath.Join(refsDir, "preset_a_1.jpg")
	ref2 := filepath.Join(refsDir, "preset_a_2.jpg")
	_ = os.WriteFile(ref1, []byte("r1"), 0o644)
	_ = os.WriteFile(ref2, []byte("r2"), 0o644)

	cfg := &config.Config{RootDir: root, CacheDir: cacheDir}
	orch := NewOrchestrator(cfg, logbus.New())

	preset := &model.ThumbnailPreset{
		ID:          "preset_a",
		Label:       "Preset A",
		Prompt:      "Minimalist stone photography",
		AllowPeople: true,
		ReferenceImages: []string{
			"/outputs/_cache/preset_refs/preset_a_1.jpg",
			"/outputs/_cache/preset_refs/preset_a_2.jpg",
		},
	}
	st := &model.ProjectState{
		ImageQueries: []string{"old query 1"},
		Candidates: []model.ImageCandidate{
			{ID: "c1", URL: "https://example.com/c1.jpg"},
		},
		PublishConfig: model.PublishConfig{ArtworkSearchMode: "blend"},
	}

	// 1. Default resolves all reference paths and carries exclusions when excludeExisting=true.
	optsAll := orch.buildSearchOptions(st, nil, preset, "", "", true)
	if len(optsAll.ReferenceImagePaths) != 2 || optsAll.SearchMode != "blend" || !optsAll.AllowPeople {
		t.Fatalf("unexpected optsAll: %+v", optsAll)
	}
	if len(optsAll.ExcludeIDs) != 1 || optsAll.ExcludeIDs[0] != "c1" || len(optsAll.PreviousQueries) != 1 {
		t.Fatalf("expected exclusions and previous queries, got %+v", optsAll)
	}

	// 2. Focused ReferenceImageURL narrows to 1 reference path.
	optsOne := orch.buildSearchOptions(st, nil, preset, "preset_ref", "/outputs/_cache/preset_refs/preset_a_2.jpg", false)
	if len(optsOne.ReferenceImagePaths) != 1 || filepath.Base(optsOne.ReferenceImagePaths[0]) != "preset_a_2.jpg" || optsOne.SearchMode != "preset_ref" {
		t.Fatalf("unexpected optsOne: %+v", optsOne)
	}
	if len(optsOne.ExcludeIDs) != 0 {
		t.Fatalf("expected no exclusions when excludeExisting=false, got %+v", optsOne.ExcludeIDs)
	}

	// 3. Stale/unknown ReferenceImageURL falls back safely to all refs of the active preset.
	optsStale := orch.buildSearchOptions(st, nil, preset, "", "/outputs/_cache/preset_refs/other_preset.jpg", false)
	if len(optsStale.ReferenceImagePaths) != 2 {
		t.Fatalf("expected fallback to all 2 preset refs on stale URL, got %+v", optsStale.ReferenceImagePaths)
	}
}

func TestNestedSingleTrackOutputsMigrationAndParentReset(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Midnight Bebop")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wav := synthWAVBytes(48000, 1, false)
	tr1Path := filepath.Join(albumDir, "01 - Alto Sax Session.wav")
	tr2Path := filepath.Join(albumDir, "02 - Trumpet Session.wav")
	_ = os.WriteFile(tr1Path, wav, 0o644)
	_ = os.WriteFile(tr2Path, wav, 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	// Seed approved parent thumbnail to verify nested outputURL generation on shared copy.
	parent, err := orch.GetProject(context.Background(), "midnight-bebop")
	if err != nil {
		t.Fatalf("GetProject parent: %v", err)
	}
	parentThumb := filepath.Join(parent.OutputDir, "thumbnail_preview.jpg")
	parentCand := filepath.Join(parent.OutputDir, "candidates", "c1.jpg")
	_ = os.MkdirAll(filepath.Dir(parentCand), 0o755)
	_ = os.WriteFile(parentThumb, []byte("thumb"), 0o644)
	_ = os.WriteFile(parentCand, []byte("cand"), 0o644)
	parent.ThumbnailPath = parentThumb
	parent.ThumbnailApproved = true
	parent.SelectedImageID = "c1"
	parent.Candidates = []model.ImageCandidate{{ID: "c1", LocalPath: parentCand}}
	_ = model.SaveProjectState(parent)

	// 1. Ensure track 1 -> created nested under outputs/midnight-bebop/tracks/alto-sax-session/.
	child1, err := orch.EnsureSingleTrackFromAlbum(context.Background(), "midnight-bebop", "01 - Alto Sax Session.wav", true)
	if err != nil {
		t.Fatalf("EnsureSingleTrackFromAlbum(1): %v", err)
	}
	expectedDir1 := filepath.Join(outRoot, "midnight-bebop", "tracks", "alto-sax-session")
	if filepath.Clean(child1.OutputDir) != filepath.Clean(expectedDir1) {
		t.Fatalf("expected nested OutputDir %q, got %q", expectedDir1, child1.OutputDir)
	}
	if !strings.HasPrefix(child1.ThumbnailPreview, "/outputs/midnight-bebop/tracks/alto-sax-session/thumbnail_preview.jpg") {
		t.Fatalf("expected nested ThumbnailPreview URL, got %q", child1.ThumbnailPreview)
	}
	if len(child1.Candidates) != 1 || !strings.HasPrefix(child1.Candidates[0].PreviewURL, "/outputs/midnight-bebop/tracks/alto-sax-session/candidates/") {
		t.Fatalf("expected nested candidate PreviewURL, got %+v", child1.Candidates)
	}

	// Verify ListProjects and GetProject resolve the nested child cleanly without moving OutputDir back to flat.
	list, err := orch.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	foundChild1 := false
	for _, p := range list {
		if p.Slug == child1.Slug {
			foundChild1 = true
			if filepath.Clean(p.OutputDir) != filepath.Clean(expectedDir1) {
				t.Fatalf("ListProjects reverted OutputDir to %q", p.OutputDir)
			}
		}
	}
	if !foundChild1 {
		t.Fatalf("expected nested child %q in ListProjects", child1.Slug)
	}

	// 2. Seed a legacy flat track folder for track 2 and verify automatic migration into nested folder.
	legacySlug := "midnight-bebop-trumpet-session"
	legacyDir := filepath.Join(outRoot, legacySlug)
	legacyCand := filepath.Join(legacyDir, "candidates", "old.jpg")
	legacyThumb := filepath.Join(legacyDir, "thumbnail_preview.jpg")
	_ = os.MkdirAll(filepath.Dir(legacyCand), 0o755)
	_ = os.WriteFile(legacyCand, []byte("old-cand"), 0o644)
	_ = os.WriteFile(legacyThumb, []byte("old-thumb"), 0o644)
	_ = model.SaveProjectState(&model.ProjectState{
		Name:              "Trumpet Session",
		Slug:              legacySlug,
		ProjectDir:        albumDir,
		OutputDir:         legacyDir,
		SourceTrackPath:   tr2Path,
		ParentProjectSlug: "midnight-bebop",
		ThumbnailPath:     legacyThumb,
		ThumbnailPreview:  "/outputs/" + legacySlug + "/thumbnail_preview.jpg?t=1",
		ThumbnailApproved: true,
		SelectedImageID:   "old",
		Candidates: []model.ImageCandidate{
			{ID: "old", LocalPath: legacyCand, PreviewURL: "/outputs/" + legacySlug + "/candidates/old.jpg"},
		},
	})

	child2, err := orch.EnsureSingleTrackFromAlbum(context.Background(), "midnight-bebop", "02 - Trumpet Session.wav", false)
	if err != nil {
		t.Fatalf("EnsureSingleTrackFromAlbum(2) migration: %v", err)
	}
	expectedDir2 := filepath.Join(outRoot, "midnight-bebop", "tracks", "trumpet-session")
	if filepath.Clean(child2.OutputDir) != filepath.Clean(expectedDir2) {
		t.Fatalf("expected migrated OutputDir %q, got %q", expectedDir2, child2.OutputDir)
	}
	if _, err := os.Stat(legacyDir); !os.IsNotExist(err) {
		t.Fatalf("expected legacy flat dir %q to be moved", legacyDir)
	}
	if !strings.HasPrefix(child2.ThumbnailPreview, "/outputs/midnight-bebop/tracks/trumpet-session/thumbnail_preview.jpg") {
		t.Fatalf("expected migrated ThumbnailPreview URL, got %q", child2.ThumbnailPreview)
	}
	if filepath.Clean(child2.Candidates[0].LocalPath) != filepath.Clean(filepath.Join(expectedDir2, "candidates", "old.jpg")) {
		t.Fatalf("expected migrated candidate LocalPath, got %q", child2.Candidates[0].LocalPath)
	}

	// 3. BatchSingleTracksFromAlbum action="ensure" saves per-track prompt, title, and description.
	batchRes, err := orch.BatchSingleTracksFromAlbum(context.Background(), "midnight-bebop", BatchSingleTracksRequest{
		Action: "ensure",
		Tracks: []SingleTrackScheduleItem{
			{
				Filename:        "01 - Alto Sax Session.wav",
				ThumbnailPrompt: "Neon blue Tokyo subway jazz reflection",
				Title:           "Alto Sax Session — Late Night Solo",
				Description:     "Individual track description for Alto Sax Session.",
			},
		},
	})
	if err != nil || batchRes.Project == nil || batchRes.Project.Seo == nil {
		t.Fatalf("BatchSingleTracksFromAlbum(ensure): %+v err=%v", batchRes, err)
	}
	if batchRes.Project.Seo.SelectedTitle != "Alto Sax Session — Late Night Solo" ||
		batchRes.Project.Seo.Description != "Individual track description for Alto Sax Session." ||
		batchRes.Project.Seo.ThumbnailLayout == nil ||
		batchRes.Project.Seo.ThumbnailLayout.Prompt != "Neon blue Tokyo subway jazz reflection" {
		t.Fatalf("unexpected per-track overrides persisted: %+v", batchRes.Project.Seo)
	}

	// 4. Resetting parent album "all" preserves nested outputs/<album>/tracks/ directory.
	if _, err := orch.ResetProjectSession(context.Background(), "midnight-bebop", "all"); err != nil {
		t.Fatalf("ResetProjectSession(parent, all): %v", err)
	}
	if _, err := os.Stat(filepath.Join(expectedDir1, "project_state.json")); err != nil {
		t.Fatalf("parent album reset wiped nested track 1: %v", err)
	}
	if _, err := os.Stat(filepath.Join(expectedDir2, "project_state.json")); err != nil {
		t.Fatalf("parent album reset wiped nested track 2: %v", err)
	}
}

func TestChannelScheduleAndTimeRangeRecommendations(t *testing.T) {
	root := t.TempDir()
	outRoot := filepath.Join(root, "outputs")
	cacheRoot := filepath.Join(outRoot, "_cache")
	secretsRoot := filepath.Join(root, "secrets")
	_ = os.MkdirAll(cacheRoot, 0o755)
	_ = os.MkdirAll(secretsRoot, 0o755)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       outRoot,
		CacheDir:         cacheRoot,
		SecretsDir:       secretsRoot,
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	now := time.Now().UTC()
	ytSlot := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.UTC).Add(24 * time.Hour)
	queueSlot := time.Date(now.Year(), now.Month(), now.Day(), 14, 0, 0, 0, time.UTC).Add(48 * time.Hour)
	pastPub := now.Add(-48 * time.Hour)

	catalogPayload, _ := json.Marshal(map[string]any{
		"synced_at": now.Format(time.RFC3339),
		"videos": []model.ChannelVideo{
			{
				ID:            "yt_sched_1",
				Title:         "Scheduled Morning Jazz",
				URL:           "https://www.youtube.com/watch?v=yt_sched_1",
				PrivacyStatus: "private",
				PublishAt:     ytSlot.Format(time.RFC3339),
			},
			{
				ID:            "yt_recent_1",
				Title:         "Recent Midnight Lounge",
				URL:           "https://www.youtube.com/watch?v=yt_recent_1",
				PrivacyStatus: "public",
				PublishedAt:   pastPub.Format(time.RFC3339),
			},
		},
	})
	if err := os.WriteFile(filepath.Join(cacheRoot, "channel_catalog.json"), catalogPayload, 0o644); err != nil {
		t.Fatalf("seed channel_catalog.json: %v", err)
	}

	if _, err := orch.Queue.Add(model.QueueJob{
		Type:        "youtube_publish",
		ProjectSlug: "focus-piano",
		AlbumName:   "Focus Piano Session",
		Status:      "queued",
		PublishAt:   queueSlot.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("seed queue job: %v", err)
	}

	overview := orch.GetChannelSchedule(context.Background(), false)
	if len(overview.Upcoming) != 2 {
		t.Fatalf("expected 2 upcoming slots (1 YouTube + 1 queue), got %d: %+v", len(overview.Upcoming), overview.Upcoming)
	}
	if overview.Upcoming[0].Source != "youtube_scheduled" || overview.Upcoming[1].Source != "local_queue" {
		t.Fatalf("expected ascending upcoming order [youtube_scheduled, local_queue], got %+v", overview.Upcoming)
	}
	if len(overview.RecentPublished) != 1 || overview.RecentPublished[0].ID != "yt_recent_1" {
		t.Fatalf("expected 1 recent published video, got %+v", overview.RecentPublished)
	}

	// Morning range must skip within 3h of ytSlot (09:00 UTC next day) and stay inside 06..11 UTC.
	morning, _, err := orch.SuggestUTCScheduleWithOptions(context.Background(), ScheduleSuggestOptions{
		Count:     1,
		TimeRange: "morning_utc",
		StartAfterUTC: ytSlot.Add(-2 * time.Hour).Format(time.RFC3339),
	})
	if err != nil || len(morning) == 0 {
		t.Fatalf("morning_utc suggest: err=%v len=%d", err, len(morning))
	}
	for _, s := range morning {
		tm, parseErr := time.Parse(time.RFC3339, s.PublishAt)
		if parseErr != nil {
			t.Fatalf("bad timestamp %q: %v", s.PublishAt, parseErr)
		}
		if tm.Hour() < 6 || tm.Hour() > 11 {
			t.Fatalf("expected morning_utc hour 6..11, got %d (%s)", tm.Hour(), s.UTCLabel)
		}
		if diff := tm.Sub(ytSlot); diff > -3*time.Hour && diff < 3*time.Hour {
			t.Fatalf("suggestion %s collided within 3h of YouTube scheduled slot %s", s.UTCLabel, ytSlot.Format(time.RFC3339))
		}
	}

	// Late night range must stay in {22,23,0,1,2,3,4}.
	lateNight, _, err := orch.SuggestUTCScheduleWithOptions(context.Background(), ScheduleSuggestOptions{
		Count:     1,
		TimeRange: "late_night_utc",
	})
	if err != nil || len(lateNight) == 0 {
		t.Fatalf("late_night_utc suggest: err=%v len=%d", err, len(lateNight))
	}
	for _, s := range lateNight {
		tm, _ := time.Parse(time.RFC3339, s.PublishAt)
		h := tm.Hour()
		if h != 22 && h != 23 && h > 4 {
			t.Fatalf("expected late_night_utc hour in 22..04, got %d", h)
		}
	}

	// Custom wrap-around range 22:00..02:00 UTC.
	custom, _, err := orch.SuggestUTCScheduleWithOptions(context.Background(), ScheduleSuggestOptions{
		Count:     1,
		TimeRange: "custom",
		StartHour: 22,
		EndHour:   2,
	})
	if err != nil || len(custom) == 0 {
		t.Fatalf("custom suggest: err=%v len=%d", err, len(custom))
	}
	for _, s := range custom {
		tm, _ := time.Parse(time.RFC3339, s.PublishAt)
		h := tm.Hour()
		if h != 22 && h != 23 && h != 0 && h != 1 && h != 2 {
			t.Fatalf("expected custom wrap hour in {22,23,0,1,2}, got %d", h)
		}
	}

	// Auto mode with count=1 returns multiple distinct time ranges (primary + alternative ranges).
	autoSugg, _, err := orch.SuggestUTCScheduleWithOptions(context.Background(), ScheduleSuggestOptions{
		Count:     1,
		TimeRange: "auto",
	})
	if err != nil || len(autoSugg) < 4 {
		t.Fatalf("auto suggest expected >=4 recommendations across ranges, got len=%d err=%v", len(autoSugg), err)
	}
	distinctRanges := map[string]bool{}
	for _, s := range autoSugg {
		if s.TimeRange != "" {
			distinctRanges[s.TimeRange] = true
		}
	}
	if len(distinctRanges) < 2 {
		t.Fatalf("expected auto mode to include alternative time ranges, got %+v", autoSugg)
	}

	// Multi-track daytime range avoids queueSlot (14:00 UTC +48h).
	batchDay, _, err := orch.SuggestUTCScheduleWithOptions(context.Background(), ScheduleSuggestOptions{
		Count:         3,
		IntervalHours: 24,
		TimeRange:     "daytime_utc",
		StartAfterUTC: queueSlot.Add(-25 * time.Hour).Format(time.RFC3339),
	})
	if err != nil || len(batchDay) != 3 {
		t.Fatalf("daytime batch suggest: len=%d err=%v", len(batchDay), err)
	}
	for _, s := range batchDay {
		tm, _ := time.Parse(time.RFC3339, s.PublishAt)
		if diff := tm.Sub(queueSlot); diff > -3*time.Hour && diff < 3*time.Hour {
			t.Fatalf("batch suggestion %s collided with queue slot %s", s.UTCLabel, queueSlot.Format(time.RFC3339))
		}
	}
}

func synthWAVBytes(sr, sec int, whiteNoise bool) []byte {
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
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < frames; i++ {
		var v float64
		if whiteNoise {
			v = (rng.Float64()*2 - 1) * 0.45
		} else {
			ts := float64(i) / float64(sr)
			v = 0.4*math.Sin(2*math.Pi*220*ts) + 0.25*math.Sin(2*math.Pi*330*ts)
		}
		s := int16(v * 32767)
		off := 44 + i*4
		binary.LittleEndian.PutUint16(buf[off:], uint16(s))
		binary.LittleEndian.PutUint16(buf[off+2:], uint16(s))
	}
	return buf
}

func TestBatchSingleTracksPreservesExistingTrackPresets(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Midnight Bebop")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)

	wav := synthWAVBytes(44100, 1, false)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Alto Sax Session.wav"), wav, 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	// Seed existing child track with its own saved presets.
	child, err := orch.EnsureSingleTrackFromAlbum(context.Background(), "midnight-bebop", "01 - Alto Sax Session.wav", false)
	if err != nil {
		t.Fatalf("EnsureSingleTrackFromAlbum: %v", err)
	}
	child.ThumbnailPresetID = "ch_lee"
	child.PublishConfig.ThumbnailPresetID = "ch_lee"
	child.SEOPresetID = "ch_ksu4000"
	child.PublishConfig.SEOPresetID = "ch_ksu4000"
	child.PublishConfig.ArtworkSearchMode = "preset_ref"
	if err := model.SaveProjectState(child); err != nil {
		t.Fatalf("SaveProjectState(child): %v", err)
	}

	// Opening existing child track with different album-level presets must NOT overwrite child presets.
	res, err := orch.BatchSingleTracksFromAlbum(context.Background(), "midnight-bebop", BatchSingleTracksRequest{
		Action:            "open",
		Tracks:            []SingleTrackScheduleItem{{Filename: "01 - Alto Sax Session.wav"}},
		ThumbnailPresetID: "ch_stoic_state",
		SEOPresetID:       "high_ctr_ambient_focus",
		ArtworkSearchMode: "mood",
	})
	if err != nil || res.Project == nil {
		t.Fatalf("BatchSingleTracksFromAlbum(open): %+v err=%v", res, err)
	}
	if res.Project.ThumbnailPresetID != "ch_lee" || res.Project.PublishConfig.ThumbnailPresetID != "ch_lee" {
		t.Fatalf("expected existing child ThumbnailPresetID=ch_lee preserved, got top=%q pub=%q",
			res.Project.ThumbnailPresetID, res.Project.PublishConfig.ThumbnailPresetID)
	}
	if res.Project.SEOPresetID != "ch_ksu4000" || res.Project.PublishConfig.SEOPresetID != "ch_ksu4000" {
		t.Fatalf("expected existing child SEOPresetID=ch_ksu4000 preserved, got top=%q pub=%q",
			res.Project.SEOPresetID, res.Project.PublishConfig.SEOPresetID)
	}
	if res.Project.PublishConfig.ArtworkSearchMode != "preset_ref" {
		t.Fatalf("expected existing child ArtworkSearchMode=preset_ref preserved, got %q", res.Project.PublishConfig.ArtworkSearchMode)
	}
}

func TestDefaultSentinelClearsSavedPresets(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Preset Clear Test")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), synthWAVBytes(44100, 1, false), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	st, err := orch.RegenerateSectionWithOptions(context.Background(), "preset-clear-test", RegenerateRequest{
		Section:           "images",
		ThumbnailPresetID: "ch_lee",
	})
	if err != nil || st.ThumbnailPresetID != "ch_lee" {
		t.Fatalf("setup RegenerateSectionWithOptions: st=%+v err=%v", st, err)
	}

	cleared, err := orch.RegenerateSectionWithOptions(context.Background(), "preset-clear-test", RegenerateRequest{
		Section:           "images",
		ThumbnailPresetID: "__default__",
	})
	if err != nil {
		t.Fatalf("clear RegenerateSectionWithOptions: %v", err)
	}
	if cleared.ThumbnailPresetID != "" || cleared.PublishConfig.ThumbnailPresetID != "" {
		t.Fatalf("expected __default__ sentinel to clear ThumbnailPresetID, got top=%q pub=%q",
			cleared.ThumbnailPresetID, cleared.PublishConfig.ThumbnailPresetID)
	}
}

func TestSelectImagePreservesCustomHeadline(t *testing.T) {
	root := t.TempDir()
	projRoot := filepath.Join(root, "projects")
	outRoot := filepath.Join(root, "outputs")
	albumDir := filepath.Join(projRoot, "Custom Headline Test")
	_ = os.MkdirAll(albumDir, 0o755)
	_ = os.MkdirAll(outRoot, 0o755)
	_ = os.WriteFile(filepath.Join(albumDir, "01 - Track.wav"), synthWAVBytes(44100, 1, false), 0o644)

	cfg := &config.Config{
		RootDir:          root,
		ProjectsDir:      projRoot,
		OutputsDir:       outRoot,
		CacheDir:         filepath.Join(outRoot, "_cache"),
		ChannelBrandName: "Silver Spoon Music",
	}
	orch := NewOrchestrator(cfg, logbus.New())

	st, err := orch.GetProject(context.Background(), "custom-headline-test")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	st.Candidates = []model.ImageCandidate{
		{ID: "c1", SuggestedHeadline: "Auto Headline One", SuggestedSubtitle: "Auto Sub One"},
		{ID: "c2", SuggestedHeadline: "Auto Headline Two", SuggestedSubtitle: "Auto Sub Two"},
	}
	st.SelectedImageID = "c1"
	st.Seo = &model.SeoPackage{
		ThumbnailHeadline: "tired?",
		ThumbnailSubtitle: "Custom Quiet Mix",
	}
	if err := model.SaveProjectState(st); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}

	updated, err := orch.SelectImage(context.Background(), st.Slug, "c2", "thumbnail")
	if err != nil {
		t.Fatalf("SelectImage: %v", err)
	}
	if updated.Seo.ThumbnailHeadline != "tired?" {
		t.Fatalf("expected custom headline preserved, got %q", updated.Seo.ThumbnailHeadline)
	}
	if updated.Seo.ThumbnailSubtitle != "Custom Quiet Mix" {
		t.Fatalf("expected custom subtitle preserved, got %q", updated.Seo.ThumbnailSubtitle)
	}

	// Selecting a candidate when headline still matches another candidate's suggestion updates it.
	updated.Seo.ThumbnailHeadline = "Auto Headline One"
	_ = model.SaveProjectState(updated)
	updated2, err := orch.SelectImage(context.Background(), st.Slug, "c2", "thumbnail")
	if err != nil {
		t.Fatalf("SelectImage(2): %v", err)
	}
	if updated2.Seo.ThumbnailHeadline != "Auto Headline Two" {
		t.Fatalf("expected auto-suggested headline to update, got %q", updated2.Seo.ThumbnailHeadline)
	}
}
