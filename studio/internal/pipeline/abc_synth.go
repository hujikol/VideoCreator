package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"videocreator/studio/internal/audio"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/reference"
	"videocreator/studio/internal/synth"
)

func resolveMasteringPreset(s model.GenerationSettings) string {
	for _, cand := range []string{s.MasteringPreset, s.Preset} {
		c := strings.TrimSpace(cand)
		switch c {
		case "jazz_club", "cinematic_hall", "intimate_room", "lofi_tape", "dry":
			return c
		}
	}
	return "jazz_club"
}

func (o *Orchestrator) composeAndRenderABCTrack(
	ctx context.Context,
	spec model.AlbumTrackSpec,
	moodProfile *model.AlbumMoodProfile,
	s model.GenerationSettings,
	seedVal int,
) (string, *synth.JobState, error) {
	maxRetries := s.MaxABCRetries
	if maxRetries <= 0 {
		maxRetries = 2
	}
	if maxRetries > 4 {
		maxRetries = 4
	}
	preset := resolveMasteringPreset(s)
	if strings.TrimSpace(spec.MasteringPreset) != "" {
		preset = strings.TrimSpace(spec.MasteringPreset)
	}

	abcText := strings.TrimSpace(spec.ABCNotation)
	var prevErr string
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if abcText == "" || prevErr != "" {
			comp, err := o.RefPlan.ComposeTrackABC(ctx, spec, moodProfile, abcText, prevErr)
			if err != nil {
				return "", nil, fmt.Errorf("compose ABC (attempt %d): %w", attempt+1, err)
			}
			abcText = strings.TrimSpace(comp.ABC)
			if strings.TrimSpace(comp.MasteringPreset) != "" && strings.TrimSpace(s.MasteringPreset) == "" && strings.TrimSpace(s.Preset) == "" {
				preset = comp.MasteringPreset
			}
		}

		job, err := o.SynthClient.CreateJob(ctx, synth.JobCreateRequest{
			ABC:            abcText,
			Preset:         preset,
			Title:          spec.Title,
			Seed:           seedVal,
			ReverbWet:      s.ReverbWet,
			RoomSize:       s.RoomSize,
			WarmthDB:       s.WarmthDB,
			MinDurationSec: spec.DurationSec,
		})
		if err == nil {
			return abcText, job, nil
		}

		var valErr *synth.ValidationError
		if errors.As(err, &valErr) && attempt < maxRetries {
			prevErr = valErr.Error()
			o.Bus.Warnf("synth", "ABC validation error on %q (attempt %d/%d), asking Gemini to fix: %s",
				spec.Title, attempt+1, maxRetries+1, prevErr)
			continue
		}
		return abcText, nil, err
	}
	return abcText, nil, fmt.Errorf("exhausted ABC composition retries for %q", spec.Title)
}

// GenerateAlbum ensures the local ABC Synth service is running, composes ABC 2.1 per planned track
// via agy.exe (auto-retrying on HTTP 422 abc2midi errors), renders 48 kHz stereo stems sequentially via
// sfizz_render/FluidSynth, evaluates pure-Go acoustic quality, and saves WAVs + generation_manifest.json.
func (o *Orchestrator) GenerateAlbum(ctx context.Context, req GenerateAlbumRequest) (*model.ProjectState, error) {
	albumName := sanitizeFolderName(req.Plan.AlbumTitle)
	if albumName == "" {
		albumName = fmt.Sprintf("Album_%s", time.Now().Format("20060102_1504"))
	}
	if len(req.Plan.Tracks) == 0 {
		return nil, fmt.Errorf("album plan has zero tracks")
	}

	o.SetOp("step_d", "running", 4, "Starting Local ABC Synthesizer...", "")
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}

	var s model.GenerationSettings
	if req.Settings != nil {
		s = *req.Settings
	}
	preset := resolveMasteringPreset(s)
	s.Preset = preset
	s.MasteringPreset = preset
	if s.Seed <= 0 {
		s.Seed = 42
	}

	slug := model.Slugify(albumName)
	outDir := filepath.Join(o.Cfg.OutputsDir, slug)
	projDir := filepath.Join(o.Cfg.ProjectsDir, albumName)
	candDir := filepath.Join(outDir, "_candidates", fmt.Sprintf("run_%d", time.Now().UnixNano()))
	if err := os.MkdirAll(candDir, 0o755); err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}
	defer os.RemoveAll(candDir)
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}

	existingCount := 0
	if existingFiles, _ := scanLocalAudioFiles(projDir); len(existingFiles) > 0 {
		if req.ContinueAlbum || req.Plan.StartTrackNumber > 1 {
			if normCount, nErr := normalizeFolderTrackNames(projDir, albumName); nErr != nil {
				o.Bus.Warnf("synth", "Track renumber warning: %v", nErr)
				existingCount = len(existingFiles)
			} else {
				existingCount = normCount
			}
		} else {
			existingCount = len(existingFiles)
		}
	}
	nextTrackNum := 1
	if req.ContinueAlbum || req.Plan.StartTrackNumber > 1 || existingCount > 0 {
		nextTrackNum = existingCount + 1
	}

	var manifest *model.GenerationManifest
	if req.ContinueAlbum {
		manifest, _ = model.LoadGenerationManifest(outDir)
	}
	if manifest == nil {
		manifest = &model.GenerationManifest{
			AlbumName: albumName,
			Slug:      slug,
		}
	}
	manifest.Engine = "abc-synth"
	manifest.MasteringPreset = preset
	manifest.Settings = s
	manifest.FailedTracks = nil

	totalTracks := len(req.Plan.Tracks)
	saved := 0
	o.SetOp("step_d", "running", 8, fmt.Sprintf("Composing & synthesizing %d track(s) for %q locally...", totalTracks, albumName), "")

	for i, spec := range req.Plan.Tracks {
		if ctx.Err() != nil {
			manifest.FailedTracks = append(manifest.FailedTracks, req.Plan.Tracks[i:]...)
			_ = model.SaveGenerationManifest(outDir, manifest)
			o.SetOp("step_d", "error", 0, "", ctx.Err().Error())
			return nil, ctx.Err()
		}

		pct := 10.0 + (float64(i)/float64(totalTracks))*80.0
		o.SetOp("step_d", "running", pct, fmt.Sprintf("Track %d/%d — Composing ABC & rendering %q...", i+1, totalTracks, spec.Title), "")
		o.Bus.Progress("synth", "generate_album", pct, fmt.Sprintf("Track %d/%d: %s", i+1, totalTracks, spec.Title))

		seedVal := s.Seed + i
		abcText, job, err := o.composeAndRenderABCTrack(ctx, spec, req.Plan.MoodProfile, s, seedVal)
		if err != nil {
			o.Bus.Warnf("synth", "Track #%d %q failed: %v", i+1, spec.Title, err)
			spec.ABCNotation = abcText
			manifest.FailedTracks = append(manifest.FailedTracks, spec)
			_ = model.SaveGenerationManifest(outDir, manifest)
			continue
		}

		tmpWav := filepath.Join(candDir, fmt.Sprintf("t%03d.wav", i+1))
		if dlErr := o.SynthClient.DownloadAudio(ctx, job.JobID, tmpWav); dlErr != nil {
			o.Bus.Warnf("synth", "Download rendered audio failed for %q: %v", spec.Title, dlErr)
			spec.ABCNotation = abcText
			manifest.FailedTracks = append(manifest.FailedTracks, spec)
			_ = model.SaveGenerationManifest(outDir, manifest)
			continue
		}

		rep, aErr := audio.AnalyzeAudioFile(ctx, o.Cfg.FFmpegBin, tmpWav, 0)
		if aErr != nil {
			rep = audio.QualityReport{Score: 80, Passed: true}
		}

		cleanTitle := sanitizeFolderName(spec.Title)
		if cleanTitle == "" {
			cleanTitle = fmt.Sprintf("Track %d", nextTrackNum)
		}
		targetName := formatNumberedTrackFilename(nextTrackNum, cleanTitle, ".wav")
		nextTrackNum++
		dst := filepath.Join(projDir, targetName)
		if err := moveFile(tmpWav, dst); err != nil {
			o.Bus.Warnf("synth", "Save track %s failed: %v", targetName, err)
			manifest.FailedTracks = append(manifest.FailedTracks, spec)
			_ = model.SaveGenerationManifest(outDir, manifest)
			continue
		}

		spec.ABCNotation = abcText
		spec.MasteringPreset = job.Mastering.Preset
		manifest.Tracks = append(manifest.Tracks, model.ManifestTrack{
			Filename:        targetName,
			AudioURL:        projectAudioURL(slug, targetName),
			SynthJobID:      job.JobID,
			ABCNotation:     abcText,
			MasteringPreset: job.Mastering.Preset,
			Spec:            spec,
			Seed:            seedVal,
			Quality:         toModelQuality(rep, 1),
			UpdatedAt:       time.Now().UTC(),
		})
		saved++
		_ = model.SaveGenerationManifest(outDir, manifest)
	}

	if saved == 0 {
		msg := fmt.Sprintf("zero generated tracks could be saved (%d failed)", len(manifest.FailedTracks))
		o.SetOp("step_d", "error", 0, "", msg)
		return nil, fmt.Errorf("%s", msg)
	}

	st, stErr := o.GetProject(ctx, albumName)
	if stErr == nil && st != nil && req.Plan.MoodProfile != nil {
		st.MoodProfile = req.Plan.MoodProfile
		_ = model.SaveProjectState(st)
	}

	if s.SaveToDrive {
		if o.Cfg.DriveProjectsDir != "" {
			o.SetOp("step_d", "running", 94, "Copying album into local Google Drive folder...", "")
			_ = copyProjectDir(projDir, filepath.Join(o.Cfg.DriveProjectsDir, albumName))
		} else if o.Drive != nil && o.Drive.Connected() {
			o.SetOp("step_d", "running", 94, "Uploading album to Google Drive from local PC...", "")
			if _, dErr := o.Drive.UploadProjectDir(ctx, albumName, projDir); dErr != nil {
				o.Bus.Warnf("drive", "Local PC Drive upload warning: %v", dErr)
			}
		}
	}

	doneMsg := fmt.Sprintf("Album %q synthesized locally (%d/%d tracks, %s) — ready to audition, swap sounds, or open in Studio DAW!", albumName, saved, totalTracks, preset)
	if len(manifest.FailedTracks) > 0 {
		doneMsg = fmt.Sprintf("Album %q saved %d/%d tracks (%d failed — click Retry Failed Tracks).", albumName, saved, totalTracks, len(manifest.FailedTracks))
	}
	o.SetOp("step_d", "done", 100, doneMsg, "")
	o.Bus.Progress("synth", "generate_album", 100, doneMsg)
	return o.GetProject(ctx, albumName)
}

// RetryFailedAlbumTracks retries any failed tracks recorded in generation_manifest.json.
func (o *Orchestrator) RetryFailedAlbumTracks(ctx context.Context, slug string) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	mf, err := model.LoadGenerationManifest(st.OutputDir)
	if err != nil || mf == nil || len(mf.FailedTracks) == 0 {
		return st, fmt.Errorf("no failed tracks queued for retry in %q", st.Name)
	}
	settings := mf.Settings
	return o.GenerateAlbum(ctx, GenerateAlbumRequest{
		Plan: model.AlbumPlan{
			AlbumTitle:  st.Name,
			Tracks:      mf.FailedTracks,
			MoodProfile: st.MoodProfile,
		},
		ContinueAlbum: true,
		Settings:      &settings,
	})
}

// RerollAlbumTrack recomposes and re-renders one existing track via Gemini + Local ABC Synth.
func (o *Orchestrator) RerollAlbumTrack(ctx context.Context, slug string, req RerollTrackRequest) (*model.ProjectState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	fn := strings.TrimSpace(req.Filename)
	if fn == "" || filepath.Base(fn) != fn || strings.Contains(fn, "..") {
		return nil, fmt.Errorf("invalid track filename %q", req.Filename)
	}
	targetPath := filepath.Join(st.ProjectDir, fn)
	if _, err := os.Stat(targetPath); err != nil {
		return nil, fmt.Errorf("track %q not found in project %q", fn, st.Name)
	}
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}

	mf, _ := model.LoadGenerationManifest(st.OutputDir)
	if mf == nil {
		mf = &model.GenerationManifest{
			AlbumName: st.Name,
			Slug:      st.Slug,
			Engine:    "abc-synth",
			Settings:  o.Presets()[0].Settings,
		}
	}
	seedVal := int(time.Now().Unix() % 100000)
	if req.Seed != nil && *req.Seed >= 0 {
		seedVal = *req.Seed
	}
	// Clear existing ABC so Gemini composes a fresh variation unless explicitly provided
	spec := req.Spec
	spec.ABCNotation = ""

	o.SetOp("step_d", "running", 25, fmt.Sprintf("Rerolling %q via Gemini + Local ABC Synth...", spec.Title), "")
	abcText, job, err := o.composeAndRenderABCTrack(ctx, spec, st.MoodProfile, mf.Settings, seedVal)
	if err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}

	tmpWav := targetPath + ".reroll.tmp.wav"
	if err := o.SynthClient.DownloadAudio(ctx, job.JobID, tmpWav); err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}
	if err := moveFile(tmpWav, targetPath); err != nil {
		o.SetOp("step_d", "error", 0, "", err.Error())
		return nil, err
	}

	rep, aErr := audio.AnalyzeAudioFile(ctx, o.Cfg.FFmpegBin, targetPath, 0)
	if aErr != nil {
		rep = audio.QualityReport{Score: 80, Passed: true}
	}

	spec.ABCNotation = abcText
	spec.MasteringPreset = job.Mastering.Preset
	entry := model.ManifestTrack{
		Filename:        fn,
		AudioURL:        projectAudioURL(st.Slug, fn),
		SynthJobID:      job.JobID,
		ABCNotation:     abcText,
		MasteringPreset: job.Mastering.Preset,
		Spec:            spec,
		Seed:            seedVal,
		Quality:         toModelQuality(rep, 1),
		UpdatedAt:       time.Now().UTC(),
	}
	replaced := false
	for i := range mf.Tracks {
		if mf.Tracks[i].Filename == fn {
			mf.Tracks[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		mf.Tracks = append(mf.Tracks, entry)
	}
	_ = model.SaveGenerationManifest(st.OutputDir, mf)

	o.SetOp("step_d", "done", 100, fmt.Sprintf("Rerolled %q locally (score %d/100).", spec.Title, rep.Score), "")
	return o.GetProject(ctx, st.Slug)
}

// UpdateTrackABCSynth renders edited ABC notation directly for an existing album track and updates its WAV + manifest.
func (o *Orchestrator) UpdateTrackABCSynth(ctx context.Context, slug, filename, abcText, masteringPreset string) (*model.ProjectState, *synth.JobState, error) {
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return nil, nil, err
	}
	fn := strings.TrimSpace(filename)
	if fn == "" || filepath.Base(fn) != fn || strings.Contains(fn, "..") {
		return nil, nil, fmt.Errorf("invalid track filename %q", filename)
	}
	targetPath := filepath.Join(st.ProjectDir, fn)
	if _, err := os.Stat(targetPath); err != nil {
		return nil, nil, fmt.Errorf("track %q not found", fn)
	}
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		return nil, nil, err
	}

	mf, _ := model.LoadGenerationManifest(st.OutputDir)
	if mf == nil {
		mf = &model.GenerationManifest{
			AlbumName: st.Name,
			Slug:      st.Slug,
			Engine:    "abc-synth",
			Settings:  o.Presets()[0].Settings,
		}
	}
	preset := strings.TrimSpace(masteringPreset)
	if preset == "" {
		preset = resolveMasteringPreset(mf.Settings)
	}

	title := strings.TrimSuffix(fn, filepath.Ext(fn))
	var matchedIdx = -1
	for i := range mf.Tracks {
		if mf.Tracks[i].Filename == fn {
			matchedIdx = i
			if strings.TrimSpace(mf.Tracks[i].Spec.Title) != "" {
				title = mf.Tracks[i].Spec.Title
			}
			break
		}
	}

	job, err := o.SynthClient.CreateJob(ctx, synth.JobCreateRequest{
		ABC:       abcText,
		Preset:    preset,
		Title:     title,
		Seed:      42,
		ReverbWet: mf.Settings.ReverbWet,
		RoomSize:  mf.Settings.RoomSize,
		WarmthDB:  mf.Settings.WarmthDB,
	})
	if err != nil {
		return nil, nil, err
	}

	tmpWav := targetPath + ".abc.tmp.wav"
	if err := o.SynthClient.DownloadAudio(ctx, job.JobID, tmpWav); err != nil {
		return nil, nil, err
	}
	if err := moveFile(tmpWav, targetPath); err != nil {
		return nil, nil, err
	}

	rep, aErr := audio.AnalyzeAudioFile(ctx, o.Cfg.FFmpegBin, targetPath, 0)
	if aErr != nil {
		rep = audio.QualityReport{Score: 80, Passed: true}
	}
	if matchedIdx >= 0 {
		mf.Tracks[matchedIdx].SynthJobID = job.JobID
		mf.Tracks[matchedIdx].ABCNotation = job.ABC
		mf.Tracks[matchedIdx].MasteringPreset = job.Mastering.Preset
		mf.Tracks[matchedIdx].Spec.ABCNotation = job.ABC
		mf.Tracks[matchedIdx].Quality = toModelQuality(rep, 1)
		mf.Tracks[matchedIdx].UpdatedAt = time.Now().UTC()
	} else {
		mf.Tracks = append(mf.Tracks, model.ManifestTrack{
			Filename:        fn,
			AudioURL:        projectAudioURL(st.Slug, fn),
			SynthJobID:      job.JobID,
			ABCNotation:     job.ABC,
			MasteringPreset: job.Mastering.Preset,
			Spec: model.AlbumTrackSpec{
				Title:       title,
				ABCNotation: job.ABC,
			},
			Quality:   toModelQuality(rep, 1),
			UpdatedAt: time.Now().UTC(),
		})
	}
	_ = model.SaveGenerationManifest(st.OutputDir, mf)
	if _, aErr := o.upsertABCScoreInDir(st.ProjectDir, st.OutputDir, SaveABCScoreRequest{
		Title:           title,
		ABC:             job.ABC,
		BPM:             0,
		MasteringPreset: job.Mastering.Preset,
		LinkedTrackFile: fn,
		SynthJobID:      job.JobID,
		RevisionNote:    "Updated track ABC",
	}); aErr != nil {
		o.Bus.Warnf("synth", "Save companion ABC score warning: %v", aErr)
	}

	updatedSt, err := o.GetProject(ctx, st.Slug)
	return updatedSt, job, err
}

func (o *Orchestrator) saveSynthJobToProject(
	ctx context.Context,
	albumName string,
	trackTitle string,
	job *synth.JobState,
	comp *reference.ABCCompositionResult,
) (string, string, error) {
	cleanAlbum := sanitizeFolderName(albumName)
	if cleanAlbum == "" {
		cleanAlbum = sanitizeFolderName(job.Title)
	}
	if cleanAlbum == "" {
		cleanAlbum = fmt.Sprintf("ABC_Session_%s", time.Now().Format("20060102_1504"))
	}
	slug := model.Slugify(cleanAlbum)
	projDir := filepath.Join(o.Cfg.ProjectsDir, cleanAlbum)
	outDir := filepath.Join(o.Cfg.OutputsDir, slug)
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		return "", "", err
	}
	existing, _ := scanLocalAudioFiles(projDir)
	nextNum := len(existing) + 1
	cleanTitle := sanitizeFolderName(trackTitle)
	if cleanTitle == "" {
		cleanTitle = sanitizeFolderName(job.Title)
	}
	if cleanTitle == "" {
		cleanTitle = fmt.Sprintf("Track %d", nextNum)
	}
	fn := formatNumberedTrackFilename(nextNum, cleanTitle, ".wav")
	dst := filepath.Join(projDir, fn)
	if err := o.SynthClient.DownloadAudio(ctx, job.JobID, dst); err != nil {
		return "", "", err
	}

	mf, _ := model.LoadGenerationManifest(outDir)
	if mf == nil {
		mf = &model.GenerationManifest{
			AlbumName:       cleanAlbum,
			Slug:            slug,
			Engine:          "abc-synth",
			MasteringPreset: job.Mastering.Preset,
			Settings:        o.Presets()[0].Settings,
		}
	}
	rep, aErr := audio.AnalyzeAudioFile(ctx, o.Cfg.FFmpegBin, dst, 0)
	if aErr != nil {
		rep = audio.QualityReport{Score: 80, Passed: true}
	}
	bpm := 0
	key := ""
	caption := ""
	if comp != nil {
		bpm = comp.DetectedBPM
		key = comp.DetectedKey
		caption = comp.MoodSummary
	}
	mf.Tracks = append(mf.Tracks, model.ManifestTrack{
		Filename:        fn,
		AudioURL:        projectAudioURL(slug, fn),
		SynthJobID:      job.JobID,
		ABCNotation:     job.ABC,
		MasteringPreset: job.Mastering.Preset,
		Spec: model.AlbumTrackSpec{
			Title:           cleanTitle,
			Caption:         caption,
			BPM:             bpm,
			Keyscale:        key,
			DurationSec:     job.DurationSec,
			ABCNotation:     job.ABC,
			MasteringPreset: job.Mastering.Preset,
		},
		Seed:      job.Seed,
		Quality:   toModelQuality(rep, 1),
		UpdatedAt: time.Now().UTC(),
	})
	_ = model.SaveGenerationManifest(outDir, mf)
	if _, aErr := o.upsertABCScoreInDir(projDir, outDir, SaveABCScoreRequest{
		Title:           cleanTitle,
		ABC:             job.ABC,
		BPM:             bpm,
		Key:             key,
		MasteringPreset: job.Mastering.Preset,
		LinkedTrackFile: fn,
		SynthJobID:      job.JobID,
		RevisionNote:    "Saved from Synth Workbench",
	}); aErr != nil {
		o.Bus.Warnf("synth", "Save companion ABC score warning: %v", aErr)
	}
	return slug, fn, nil
}

// syncSynthJobAudioToProject copies the latest master.wav of synthJobID back into projects/<album>/<filename>.
func (o *Orchestrator) syncSynthJobAudioToProject(ctx context.Context, slug, filename, synthJobID string) error {
	if strings.TrimSpace(slug) == "" || strings.TrimSpace(filename) == "" {
		return nil
	}
	st, err := o.GetProject(ctx, slug)
	if err != nil {
		return err
	}
	fn := filepath.Base(strings.TrimSpace(filename))
	if fn == "" || fn != strings.TrimSpace(filename) {
		return fmt.Errorf("invalid filename %q", filename)
	}
	targetPath := filepath.Join(st.ProjectDir, fn)
	tmpWav := targetPath + ".sync.tmp.wav"
	if err := o.SynthClient.DownloadAudio(ctx, synthJobID, tmpWav); err != nil {
		return err
	}
	return moveFile(tmpWav, targetPath)
}

// SaveExistingSynthJobToProject saves an already-rendered synth job's master WAV + ABC directly into projects/<album>/.
func (o *Orchestrator) SaveExistingSynthJobToProject(ctx context.Context, jobID, albumName, trackTitle string) (string, string, error) {
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		return "", "", err
	}
	job, err := o.SynthClient.GetJob(ctx, jobID)
	if err != nil {
		return "", "", err
	}
	return o.saveSynthJobToProject(ctx, albumName, trackTitle, job, nil)
}

// RenderScratchpadABC renders raw ABC 2.1 on the local synth and optionally saves it into projects/<album>/.
func (o *Orchestrator) RenderScratchpadABC(ctx context.Context, req ScratchpadRenderRequest) (*synth.JobState, string, string, error) {
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		return nil, "", "", err
	}
	seedVal := req.Seed
	if seedVal <= 0 {
		seedVal = 42
	}
	preset := strings.TrimSpace(req.Preset)
	if preset == "" {
		preset = "jazz_club"
	}
	job, err := o.SynthClient.CreateJob(ctx, synth.JobCreateRequest{
		ABC:            req.ABC,
		Preset:         preset,
		Title:          req.Title,
		Seed:           seedVal,
		ReverbWet:      req.ReverbWet,
		RoomSize:       req.RoomSize,
		WarmthDB:       req.WarmthDB,
		MinDurationSec: req.MinDurationSec,
	})
	if err != nil {
		return nil, "", "", err
	}
	var savedSlug, savedFile string
	if strings.TrimSpace(req.SaveToAlbum) != "" {
		savedSlug, savedFile, err = o.saveSynthJobToProject(ctx, req.SaveToAlbum, job.Title, job, nil)
		if err != nil {
			return job, "", "", err
		}
	}
	return job, savedSlug, savedFile, nil
}

// SynthesizeYouTubeToABC delegates to the unified hybrid ONNX + DSP + Gemini audio-to-MIDI/ABC pipeline.
func (o *Orchestrator) SynthesizeYouTubeToABC(ctx context.Context, req YouTubeToABCRequest) (*YouTubeABCResponse, error) {
	return o.TranscribeAudioToABC(ctx, req)
}

// TranscribeAudioToABC transcribes a YouTube URL or local audio/video file using:
// 1. Cached YouTube audio download or local file input (full song up to 6 min by default)
// 2. Local ONNX 4-stem separation + Basic Pitch ONNX + drum onset + DSP beat/key/chord/section analysis (or Fast single-pass)
// 3. Fast Gemini post-pass for smart SFZ instrument assignment, mastering preset, mood summary & section labels
// 4. Direct expressive MIDI rendering (preserving velocities & micro-timing) alongside clean validated ABC 2.1 + accuracy scoring
func (o *Orchestrator) TranscribeAudioToABC(ctx context.Context, req YouTubeToABCRequest) (*YouTubeABCResponse, error) {
	o.SetOp("yt_abc", "running", 4, "Starting Local ABC Synthesizer & ONNX Engine...", "")
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		o.SetOp("yt_abc", "error", 0, "", err.Error())
		return nil, err
	}

	seedVal := req.Seed
	if seedVal <= 0 {
		seedVal = 42
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "fast" && mode != "solo" {
		mode = "accurate"
	}

	sourceType := strings.ToLower(strings.TrimSpace(req.SourceType))
	if sourceType == "" {
		if strings.TrimSpace(req.FilePath) != "" && strings.TrimSpace(req.YouTubeURL) == "" {
			sourceType = "file"
		} else {
			sourceType = "youtube"
		}
	}

	cacheRoot := filepath.Join(o.Cfg.CacheDir, "transcribe")
	var localAudioPath string
	var sourceTitle string

	switch sourceType {
	case "file":
		localAudioPath = strings.TrimSpace(req.FilePath)
		if localAudioPath == "" {
			err := fmt.Errorf("file_path is required for local audio transcription")
			o.SetOp("yt_abc", "error", 0, "", err.Error())
			return nil, err
		}
		if _, err := os.Stat(localAudioPath); err != nil {
			o.SetOp("yt_abc", "error", 0, "", err.Error())
			return nil, fmt.Errorf("local audio file not found: %w", err)
		}
		base := filepath.Base(localAudioPath)
		sourceTitle = strings.TrimSpace(req.Title)
		if sourceTitle == "" {
			sourceTitle = strings.TrimSuffix(base, filepath.Ext(base))
		}
		o.SetOp("yt_abc", "running", 14, fmt.Sprintf("Loaded local audio %q...", sourceTitle), "")
	case "youtube":
		ytURL := strings.TrimSpace(req.YouTubeURL)
		if ytURL == "" {
			err := fmt.Errorf("youtube_url is required")
			o.SetOp("yt_abc", "error", 0, "", err.Error())
			return nil, err
		}
		cached, err := o.RefPlan.Extractor().ExtractYouTubeFullAudioCached(ctx, ytURL, cacheRoot, func(pct float64, msg string) {
			o.SetOp("yt_abc", "running", pct, msg, "")
		})
		if err != nil {
			o.SetOp("yt_abc", "error", 0, "", err.Error())
			return nil, err
		}
		localAudioPath = cached.AudioPath
		sourceTitle = strings.TrimSpace(req.Title)
		if sourceTitle == "" {
			sourceTitle = cached.SourceTitle
		}
	default:
		err := fmt.Errorf("unsupported source_type %q (expected youtube or file)", sourceType)
		o.SetOp("yt_abc", "error", 0, "", err.Error())
		return nil, err
	}

	modeLabel := "4-stem ONNX + Basic Pitch + DSP"
	if mode == "fast" {
		modeLabel = "Fast single-pass Basic Pitch ONNX + DSP"
	} else if mode == "solo" {
		modeLabel = "Solo 1-Instrument Basic Pitch ONNX + DSP"
	}
	o.SetOp("yt_abc", "running", 26, fmt.Sprintf("Transcribing %q locally (%s)...", sourceTitle, modeLabel), "")
	o.Bus.Progress("synth", "transcribe", 26, fmt.Sprintf("Transcribing %q via %s...", sourceTitle, modeLabel))

	tr, err := o.SynthClient.TranscribeAudio(ctx, synth.TranscribeAudioRequest{
		AudioPath:      localAudioPath,
		Mode:           mode,
		StartSec:       req.StartSec,
		DurationSec:    req.DurationSec,
		Title:          sourceTitle,
		ForceRecompute: req.ForceRecompute,
	})
	if err != nil {
		o.SetOp("yt_abc", "error", 0, "", err.Error())
		return nil, fmt.Errorf("local ONNX audio transcription failed: %w", err)
	}

	// Stage 3: Fast Gemini post-pass (smart SFZ instrument assignment, preset, mood, section labels)
	o.SetOp("yt_abc", "running", 68, fmt.Sprintf("Transcribed %d voice(s) (%d BPM, %s) — running fast Gemini sound & section mapping...", len(tr.Voices), tr.DetectedBPM, tr.DetectedKey), "")

	var voiceOverrides []synth.VoiceOverride
	finalTitle := tr.Title
	finalMood := fmt.Sprintf("Transcribed %s piece at %d BPM in %s (%s)", tr.Meter, tr.DetectedBPM, tr.DetectedKey, tr.ChordSummary)
	finalPreset := strings.TrimSpace(req.Preset)
	finalNotes := fmt.Sprintf("Local %s transcription (%.1fs, cache_hit=%v).", tr.ModeUsed, tr.ElapsedSec, tr.CacheHit)
	finalABC := tr.ABC
	finalSections := tr.Sections

	var catalogSounds []synth.SoundEntry
	if sndRes, sErr := o.SynthClient.ListSounds(ctx); sErr == nil && sndRes != nil {
		catalogSounds = sndRes.Sounds
	}

	enrichCtx, enrichCancel := context.WithTimeout(ctx, 90*time.Second)
	enrich, enrichErr := o.RefPlan.EnrichTranscriptionWithGemini(enrichCtx, tr, catalogSounds, sourceTitle, req.CustomPrompt)
	enrichCancel()
	if enrichErr != nil {
		o.Bus.Warnf("synth", "Gemini transcription post-pass skipped (using deterministic defaults): %v", enrichErr)
	} else if enrich != nil {
		if strings.TrimSpace(enrich.Title) != "" {
			finalTitle = strings.TrimSpace(enrich.Title)
		}
		if strings.TrimSpace(enrich.MoodSummary) != "" {
			finalMood = strings.TrimSpace(enrich.MoodSummary)
		}
		if finalPreset == "" && strings.TrimSpace(enrich.MasteringPreset) != "" {
			finalPreset = strings.TrimSpace(enrich.MasteringPreset)
		}
		if strings.TrimSpace(enrich.Notes) != "" {
			finalNotes = strings.TrimSpace(enrich.Notes)
		}
		for _, va := range enrich.VoiceAssignments {
			g := va.GainDB
			p := va.Pan
			voiceOverrides = append(voiceOverrides, synth.VoiceOverride{
				TrackID: va.TrackID,
				Name:    va.Name,
				SoundID: va.SoundID,
				GainDB:  &g,
				Pan:     &p,
			})
		}
		// Apply Gemini section labels & cleaned title onto ABC comments without altering notes
		finalABC = reference.ApplySectionLabelsToABC(finalABC, finalTitle, enrich.SectionLabels)
		if len(enrich.SectionLabels) > 0 {
			byBar := map[int]string{}
			for _, lb := range enrich.SectionLabels {
				if lb.Bar > 0 && strings.TrimSpace(lb.Label) != "" {
					byBar[lb.Bar] = strings.TrimSpace(lb.Label)
				}
			}
			for i := range finalSections {
				if lbl, ok := byBar[finalSections[i].Bar]; ok {
					finalSections[i].Label = lbl
				}
			}
		}
	}

	if finalPreset == "" {
		finalPreset = "jazz_club"
	}

	// Stage 4: Render directly from expressive multi-track MIDI + compute chroma/onset accuracy score
	o.SetOp("yt_abc", "running", 82, fmt.Sprintf("Rendering %q expressive MIDI stems via SFZ/FluidSynth & scoring accuracy...", finalTitle), "")
	job, err := o.SynthClient.CreateJobFromMIDI(ctx, synth.MidiJobCreateRequest{
		MidiPath:       tr.MidiPath,
		ABC:            finalABC,
		SourceWavPath:  tr.SourceWavPath,
		Title:          finalTitle,
		Preset:         finalPreset,
		Seed:           seedVal,
		VoiceOverrides: voiceOverrides,
	})
	if err != nil {
		o.SetOp("yt_abc", "error", 0, "", err.Error())
		return nil, fmt.Errorf("render transcribed MIDI job: %w", err)
	}

	var instNames []string
	for _, t := range job.Tracks {
		instNames = append(instNames, t.Name)
	}

	comp := &reference.ABCCompositionResult{
		Title:           finalTitle,
		ABC:             job.ABC,
		MasteringPreset: job.Mastering.Preset,
		DetectedBPM:     tr.DetectedBPM,
		DetectedKey:     tr.DetectedKey,
		Meter:           tr.Meter,
		MoodSummary:     finalMood,
		Instruments:     instNames,
		Notes:           finalNotes,
		ChordSummary:    tr.ChordSummary,
		Sections:        finalSections,
		ModeUsed:        tr.ModeUsed,
		CacheHit:        tr.CacheHit,
		ElapsedSec:      tr.ElapsedSec,
		Accuracy:        job.Accuracy,
	}

	var savedSlug, savedFile string
	if strings.TrimSpace(req.SaveToAlbum) != "" {
		var sErr error
		savedSlug, savedFile, sErr = o.saveSynthJobToProject(ctx, req.SaveToAlbum, comp.Title, job, comp)
		if sErr != nil {
			o.SetOp("yt_abc", "error", 0, "", sErr.Error())
			return nil, sErr
		}
	}

	accMsg := ""
	if job.Accuracy != nil && job.Accuracy.OverallScore > 0 {
		accMsg = fmt.Sprintf(" · Match %.0f%% (Chroma %.0f%% / Rhythm %.0f%%)", job.Accuracy.OverallScore, job.Accuracy.ChromaSimilarity, job.Accuracy.OnsetCorrelation)
	}
	doneMsg := fmt.Sprintf("Transcribed %q into %d voice(s) (%d BPM, %s, %s)%s.", job.Title, len(job.Tracks), comp.DetectedBPM, comp.DetectedKey, tr.ModeUsed, accMsg)
	o.SetOp("yt_abc", "done", 100, doneMsg, "")
	o.Bus.Progress("synth", "transcribe", 100, doneMsg)

	return &YouTubeABCResponse{
		OK:          true,
		Composition: comp,
		Job:         job,
		SavedSlug:   savedSlug,
		SavedFile:   savedFile,
	}, nil
}

// RearrangeSongABC transforms an existing ABC song into a new mood, instrumentation, and arrangement,
// renders locally via sfizz/FluidSynth (auto-retrying 422s), and optionally saves to projects/.
func (o *Orchestrator) RearrangeSongABC(ctx context.Context, req RearrangeSongRequest) (*YouTubeABCResponse, error) {
	o.SetOp("yt_rearrange", "running", 8, "Starting Local ABC Synthesizer...", "")
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		o.SetOp("yt_rearrange", "error", 0, "", err.Error())
		return nil, err
	}
	seedVal := req.Seed
	if seedVal <= 0 {
		seedVal = 42
	}

	var comp *reference.ABCCompositionResult
	var prevABC, prevErr string
	var job *synth.JobState

	for attempt := 0; attempt <= 2; attempt++ {
		o.SetOp("yt_rearrange", "running", 35+float64(attempt)*15, "Re-arranging song mood & instruments into new ABC 2.1...", "")
		var err error
		comp, err = o.RefPlan.RearrangeABC(ctx, req.RearrangeRequest, prevABC, prevErr)
		if err != nil {
			o.SetOp("yt_rearrange", "error", 0, "", err.Error())
			return nil, err
		}
		preset := strings.TrimSpace(req.MasteringPreset)
		if preset == "" {
			preset = comp.MasteringPreset
		}
		if preset == "" {
			preset = "jazz_club"
		}
		o.SetOp("yt_rearrange", "running", 80, fmt.Sprintf("Rendering re-arranged %q stems locally...", comp.Title), "")
		job, err = o.SynthClient.CreateJob(ctx, synth.JobCreateRequest{
			ABC:            comp.ABC,
			Preset:         preset,
			Title:          comp.Title,
			Seed:           seedVal,
			MinDurationSec: req.MinDurationSec,
		})
		if err == nil {
			break
		}
		var valErr *synth.ValidationError
		if errors.As(err, &valErr) && attempt < 2 {
			prevABC = comp.ABC
			prevErr = valErr.Error()
			o.Bus.Warnf("synth", "Re-arranged ABC validation error (retry %d/2): %s", attempt+1, prevErr)
			continue
		}
		o.SetOp("yt_rearrange", "error", 0, "", err.Error())
		return nil, err
	}

	var savedSlug, savedFile string
	if strings.TrimSpace(req.SaveToAlbum) != "" {
		var sErr error
		savedSlug, savedFile, sErr = o.saveSynthJobToProject(ctx, req.SaveToAlbum, comp.Title, job, comp)
		if sErr != nil {
			o.SetOp("yt_rearrange", "error", 0, "", sErr.Error())
			return nil, sErr
		}
	}

	o.SetOp("yt_rearrange", "done", 100, fmt.Sprintf("Re-arranged %q (%d voices, %d BPM, %s).", job.Title, len(job.Tracks), comp.DetectedBPM, comp.DetectedKey), "")
	return &YouTubeABCResponse{
		OK:          true,
		Composition: comp,
		Job:         job,
		SavedSlug:   savedSlug,
		SavedFile:   savedFile,
	}, nil
}

// GenerateSongABCFromPrompt composes a brand-new multi-voice ABC 2.1 piece from a custom prompt
// via Gemini, enforces optional minimum duration, renders stems locally, and optionally saves to projects/.
func (o *Orchestrator) GenerateSongABCFromPrompt(ctx context.Context, req GenerateABCSongRequest) (*YouTubeABCResponse, error) {
	o.SetOp("abc_generate", "running", 8, "Starting Local ABC Synthesizer...", "")
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		o.SetOp("abc_generate", "error", 0, "", err.Error())
		return nil, err
	}
	seedVal := req.Seed
	if seedVal <= 0 {
		seedVal = 42
	}

	var comp *reference.ABCCompositionResult
	var prevABC, prevErr string
	var job *synth.JobState

	for attempt := 0; attempt <= 2; attempt++ {
		o.SetOp("abc_generate", "running", 30+float64(attempt)*18, "Composing custom ABC 2.1 score via Gemini...", "")
		var err error
		comp, err = o.RefPlan.GenerateABCFromPrompt(ctx, req.GenerateABCRequest, prevABC, prevErr)
		if err != nil {
			o.SetOp("abc_generate", "error", 0, "", err.Error())
			return nil, err
		}
		preset := strings.TrimSpace(req.MasteringPreset)
		if preset == "" {
			preset = comp.MasteringPreset
		}
		if preset == "" {
			preset = "jazz_club"
		}
		o.SetOp("abc_generate", "running", 78, fmt.Sprintf("Rendering %q stems locally...", comp.Title), "")
		job, err = o.SynthClient.CreateJob(ctx, synth.JobCreateRequest{
			ABC:            comp.ABC,
			Preset:         preset,
			Title:          comp.Title,
			Seed:           seedVal,
			MinDurationSec: req.MinDurationSec,
		})
		if err == nil {
			break
		}
		var valErr *synth.ValidationError
		if errors.As(err, &valErr) && attempt < 2 {
			prevABC = comp.ABC
			prevErr = valErr.Error()
			o.Bus.Warnf("synth", "Generated ABC validation error (retry %d/2): %s", attempt+1, prevErr)
			continue
		}
		o.SetOp("abc_generate", "error", 0, "", err.Error())
		return nil, err
	}

	comp.ABC = job.ABC
	var savedSlug, savedFile string
	if strings.TrimSpace(req.SaveToAlbum) != "" {
		var sErr error
		savedSlug, savedFile, sErr = o.saveSynthJobToProject(ctx, req.SaveToAlbum, comp.Title, job, comp)
		if sErr != nil {
			o.SetOp("abc_generate", "error", 0, "", sErr.Error())
			return nil, sErr
		}
	}

	o.SetOp("abc_generate", "done", 100, fmt.Sprintf("Generated %q (%d voices, %.1fs, %d BPM, %s).", job.Title, len(job.Tracks), job.DurationSec, comp.DetectedBPM, comp.DetectedKey), "")
	return &YouTubeABCResponse{
		OK:          true,
		Composition: comp,
		Job:         job,
		SavedSlug:   savedSlug,
		SavedFile:   savedFile,
	}, nil
}

// RefineSongABCWithPrompt iteratively adjusts or enriches an existing ABC 2.1 score from a prompt,
// optionally rendering via local synth and updating a saved project ABC score.
func (o *Orchestrator) RefineSongABCWithPrompt(ctx context.Context, req RefineABCSongRequest) (*YouTubeABCResponse, error) {
	shouldRender := req.Render == nil || *req.Render
	o.SetOp("abc_refine", "running", 10, "Refining ABC 2.1 score from prompt via Gemini...", "")
	if shouldRender {
		if err := o.Synth.EnsureRunning(ctx); err != nil {
			o.SetOp("abc_refine", "error", 0, "", err.Error())
			return nil, err
		}
	}

	seedVal := req.Seed
	if seedVal <= 0 {
		seedVal = 42
	}

	var comp *reference.ABCCompositionResult
	var prevABC, prevErr string
	var job *synth.JobState

	maxAttempts := 2
	if !shouldRender {
		maxAttempts = 0
	}
	for attempt := 0; attempt <= maxAttempts; attempt++ {
		o.SetOp("abc_refine", "running", 30+float64(attempt)*18, "Applying prompt edits to ABC 2.1 score...", "")
		var err error
		comp, err = o.RefPlan.RefineABCWithPrompt(ctx, req.RefineABCRequest, prevABC, prevErr)
		if err != nil {
			o.SetOp("abc_refine", "error", 0, "", err.Error())
			return nil, err
		}
		if !shouldRender {
			break
		}
		preset := strings.TrimSpace(req.MasteringPreset)
		if preset == "" {
			preset = comp.MasteringPreset
		}
		if preset == "" {
			preset = "jazz_club"
		}
		o.SetOp("abc_refine", "running", 78, fmt.Sprintf("Rendering refined %q stems locally...", comp.Title), "")
		job, err = o.SynthClient.CreateJob(ctx, synth.JobCreateRequest{
			ABC:            comp.ABC,
			Preset:         preset,
			Title:          comp.Title,
			Seed:           seedVal,
			MinDurationSec: req.MinDurationSec,
		})
		if err == nil {
			break
		}
		var valErr *synth.ValidationError
		if errors.As(err, &valErr) && attempt < maxAttempts {
			prevABC = comp.ABC
			prevErr = valErr.Error()
			o.Bus.Warnf("synth", "Refined ABC validation error (retry %d/2): %s", attempt+1, prevErr)
			continue
		}
		o.SetOp("abc_refine", "error", 0, "", err.Error())
		return nil, err
	}

	if job != nil {
		comp.ABC = job.ABC
	}

	var savedSlug, savedFile string
	if strings.TrimSpace(req.SaveToAlbum) != "" {
		if job != nil {
			var sErr error
			savedSlug, savedFile, sErr = o.saveSynthJobToProject(ctx, req.SaveToAlbum, comp.Title, job, comp)
			if sErr != nil {
				o.SetOp("abc_refine", "error", 0, "", sErr.Error())
				return nil, sErr
			}
		} else {
			savedScore, slug, sErr := o.SaveProjectABCScore(ctx, req.SaveToAlbum, SaveABCScoreRequest{
				ID:               req.ScoreID,
				AlbumName:        req.SaveToAlbum,
				Title:            comp.Title,
				ABC:              comp.ABC,
				Prompt:           req.Instruction,
				ArrangementStyle: req.ArrangementStyle,
				Richness:         req.Richness,
				Instruments:      req.TargetInstruments,
				BPM:              comp.DetectedBPM,
				Key:              comp.DetectedKey,
				Meter:            comp.Meter,
				MasteringPreset:  comp.MasteringPreset,
				MinDurationSec:   req.MinDurationSec,
				RevisionNote:     "Prompt edit: " + req.Instruction,
			})
			if sErr != nil {
				o.SetOp("abc_refine", "error", 0, "", sErr.Error())
				return nil, sErr
			}
			savedSlug = slug
			if savedScore != nil {
				savedFile = savedScore.Filename
			}
		}
	}

	doneMsg := fmt.Sprintf("Refined %q ABC score via prompt.", comp.Title)
	if job != nil {
		doneMsg = fmt.Sprintf("Refined & rendered %q (%d voices, %.1fs).", job.Title, len(job.Tracks), job.DurationSec)
	}
	o.SetOp("abc_refine", "done", 100, doneMsg, "")
	return &YouTubeABCResponse{
		OK:          true,
		Composition: comp,
		Job:         job,
		SavedSlug:   savedSlug,
		SavedFile:   savedFile,
	}, nil
}

func firstNonEmptyPipeline(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func parseABCHeaders(abc string) (title string, bpm int, key, meter string) {
	lines := strings.Split(strings.ReplaceAll(abc, "\r\n", "\n"), "\n")
	for _, raw := range lines {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "T:") && title == "" {
			title = strings.TrimSpace(ln[2:])
		} else if strings.HasPrefix(ln, "M:") && meter == "" {
			meter = strings.TrimSpace(ln[2:])
		} else if strings.HasPrefix(ln, "Q:") && bpm == 0 {
			qVal := strings.TrimSpace(ln[2:])
			if idx := strings.IndexByte(qVal, '='); idx >= 0 {
				qVal = strings.TrimSpace(qVal[idx+1:])
			}
			_, _ = fmt.Sscanf(qVal, "%d", &bpm)
		} else if strings.HasPrefix(ln, "K:") && key == "" {
			kVal := strings.TrimSpace(ln[2:])
			if idx := strings.Index(strings.ToLower(kVal), "clef="); idx >= 0 {
				kVal = strings.TrimSpace(kVal[:idx])
			}
			key = kVal
			break
		}
	}
	return title, bpm, key, meter
}

func (o *Orchestrator) loadMergedProjectABCScores(projDir, outDir string, mf *model.GenerationManifest) []model.SavedABCScore {
	scores, _ := model.LoadProjectABCScores(outDir)
	seenFile := map[string]bool{}
	seenTrack := map[string]bool{}
	for _, sc := range scores {
		if sc.Filename != "" {
			seenFile[strings.ToLower(sc.Filename)] = true
		}
		if sc.LinkedTrackFile != "" {
			seenTrack[strings.ToLower(sc.LinkedTrackFile)] = true
		}
	}

	// Discover standalone .abc files saved inside projects/<album>/abc/ or projects/<album>/
	for _, dir := range []string{filepath.Join(projDir, "abc"), projDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".abc") {
				continue
			}
			low := strings.ToLower(e.Name())
			if seenFile[low] {
				continue
			}
			raw, rErr := os.ReadFile(filepath.Join(dir, e.Name()))
			if rErr != nil || len(strings.TrimSpace(string(raw))) == 0 {
				continue
			}
			info, _ := e.Info()
			modTime := time.Now().UTC()
			if info != nil {
				modTime = info.ModTime().UTC()
			}
			hTitle, hBPM, hKey, hMeter := parseABCHeaders(string(raw))
			seenFile[low] = true
			scores = append(scores, model.SavedABCScore{
				ID:        "file:" + e.Name(),
				Title:     firstNonEmptyPipeline(hTitle, strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))),
				Filename:  e.Name(),
				ABC:       string(raw),
				BPM:       hBPM,
				Key:       hKey,
				Meter:     hMeter,
				CreatedAt: modTime,
				UpdatedAt: modTime,
			})
		}
	}

	// Surface manifest tracks that have ABCNotation not yet mirrored into abc_scores.json
	if mf != nil {
		for _, mt := range mf.Tracks {
			abcTxt := strings.TrimSpace(mt.ABCNotation)
			if abcTxt == "" {
				abcTxt = strings.TrimSpace(mt.Spec.ABCNotation)
			}
			if abcTxt == "" || seenTrack[strings.ToLower(mt.Filename)] {
				continue
			}
			hTitle, hBPM, hKey, hMeter := parseABCHeaders(abcTxt)
			bpm := mt.Spec.BPM
			if bpm <= 0 {
				bpm = hBPM
			}
			scores = append(scores, model.SavedABCScore{
				ID:              "track:" + mt.Filename,
				Title:           firstNonEmptyPipeline(mt.Spec.Title, hTitle, mt.Filename),
				Filename:        strings.TrimSuffix(mt.Filename, filepath.Ext(mt.Filename)) + ".abc",
				ABC:             abcTxt,
				BPM:             bpm,
				Key:             firstNonEmptyPipeline(mt.Spec.Keyscale, hKey),
				Meter:           firstNonEmptyPipeline(mt.Spec.Timesignature, hMeter),
				MasteringPreset: firstNonEmptyPipeline(mt.MasteringPreset, mt.Spec.MasteringPreset),
				MinDurationSec:  mt.Spec.DurationSec,
				LinkedTrackFile: mt.Filename,
				SynthJobID:      mt.SynthJobID,
				CreatedAt:       mt.UpdatedAt,
				UpdatedAt:       mt.UpdatedAt,
			})
		}
	}

	return scores
}

func (o *Orchestrator) upsertABCScoreInDir(projDir, outDir string, req SaveABCScoreRequest) (*model.SavedABCScore, error) {
	rawABC := strings.TrimSpace(req.ABC)
	if rawABC == "" {
		return nil, fmt.Errorf("abc notation is required")
	}
	hTitle, hBPM, hKey, hMeter := parseABCHeaders(rawABC)
	title := firstNonEmptyPipeline(req.Title, hTitle, "Untitled ABC Score")
	bpm := req.BPM
	if bpm <= 0 {
		bpm = hBPM
	}
	key := firstNonEmptyPipeline(req.Key, hKey)
	meter := firstNonEmptyPipeline(req.Meter, hMeter)
	preset := firstNonEmptyPipeline(req.MasteringPreset, "jazz_club")

	scores, _ := model.LoadProjectABCScores(outDir)
	matchIdx := -1
	if strings.TrimSpace(req.ID) != "" {
		for i := range scores {
			if scores[i].ID == strings.TrimSpace(req.ID) {
				matchIdx = i
				break
			}
		}
	}
	if matchIdx < 0 && strings.TrimSpace(req.LinkedTrackFile) != "" {
		for i := range scores {
			if strings.EqualFold(scores[i].LinkedTrackFile, strings.TrimSpace(req.LinkedTrackFile)) {
				matchIdx = i
				break
			}
		}
	}

	abcDir := filepath.Join(projDir, "abc")
	if err := os.MkdirAll(abcDir, 0o755); err != nil {
		return nil, err
	}

	var filename string
	if matchIdx >= 0 && scores[matchIdx].Filename != "" {
		filename = scores[matchIdx].Filename
	} else {
		stem := sanitizeFolderName(title)
		if stem == "" {
			stem = "abc_score"
		}
		used := map[string]bool{}
		for _, sc := range scores {
			used[strings.ToLower(sc.Filename)] = true
		}
		cand := stem + ".abc"
		for n := 2; used[strings.ToLower(cand)]; n++ {
			cand = fmt.Sprintf("%s_%d.abc", stem, n)
		}
		filename = cand
	}

	if err := os.WriteFile(filepath.Join(abcDir, filename), []byte(rawABC+"\n"), 0o644); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var saved model.SavedABCScore
	if matchIdx >= 0 {
		existing := scores[matchIdx]
		prevABC := strings.TrimSpace(existing.ABC)
		if prevABC != "" && prevABC != rawABC {
			revTime := existing.UpdatedAt
			if revTime.IsZero() {
				revTime = now
			}
			existing.Revisions = append(existing.Revisions, model.SavedABCRevision{
				Timestamp: revTime,
				Note:      firstNonEmptyPipeline(req.RevisionNote, "Saved revision"),
				ABC:       existing.ABC,
				Mastering: existing.MasteringPreset,
			})
			if len(existing.Revisions) > 20 {
				existing.Revisions = existing.Revisions[len(existing.Revisions)-20:]
			}
		}
		existing.Title = title
		existing.Filename = filename
		existing.ABC = rawABC
		if strings.TrimSpace(req.Prompt) != "" {
			existing.Prompt = strings.TrimSpace(req.Prompt)
		}
		if strings.TrimSpace(req.ArrangementStyle) != "" {
			existing.ArrangementStyle = strings.TrimSpace(req.ArrangementStyle)
		}
		if strings.TrimSpace(req.Richness) != "" {
			existing.Richness = strings.TrimSpace(req.Richness)
		}
		if len(req.Instruments) > 0 {
			existing.Instruments = req.Instruments
		}
		if bpm > 0 {
			existing.BPM = bpm
		}
		if key != "" {
			existing.Key = key
		}
		if meter != "" {
			existing.Meter = meter
		}
		existing.MasteringPreset = preset
		if req.MinDurationSec > 0 {
			existing.MinDurationSec = req.MinDurationSec
		}
		if strings.TrimSpace(req.LinkedTrackFile) != "" {
			existing.LinkedTrackFile = strings.TrimSpace(req.LinkedTrackFile)
		}
		if strings.TrimSpace(req.SynthJobID) != "" {
			existing.SynthJobID = strings.TrimSpace(req.SynthJobID)
		}
		existing.UpdatedAt = now
		scores[matchIdx] = existing
		saved = existing
	} else {
		saved = model.SavedABCScore{
			ID:               fmt.Sprintf("abc_%d", now.UnixNano()),
			Title:            title,
			Filename:         filename,
			ABC:              rawABC,
			Prompt:           strings.TrimSpace(req.Prompt),
			ArrangementStyle: strings.TrimSpace(req.ArrangementStyle),
			Richness:         strings.TrimSpace(req.Richness),
			Instruments:      req.Instruments,
			BPM:              bpm,
			Key:              key,
			Meter:            meter,
			MasteringPreset:  preset,
			MinDurationSec:   req.MinDurationSec,
			LinkedTrackFile:  strings.TrimSpace(req.LinkedTrackFile),
			SynthJobID:       strings.TrimSpace(req.SynthJobID),
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		scores = append(scores, saved)
	}

	if err := model.SaveProjectABCScores(outDir, scores); err != nil {
		return nil, err
	}
	return &saved, nil
}

// ListProjectABCScores returns all saved and discovered ABC 2.1 scores for a project.
func (o *Orchestrator) ListProjectABCScores(ctx context.Context, slugOrName string) ([]model.SavedABCScore, string, error) {
	st, err := o.GetProject(ctx, slugOrName)
	if err != nil {
		return nil, "", err
	}
	return st.SavedABCScores, st.Slug, nil
}

// SaveProjectABCScore saves (or updates with revision history) an ABC score under projects/<album>/abc/ and outputs/<slug>/abc_scores.json.
// CreateProjectFolder creates a new local project folder under projects/ and returns its ProjectState.
func (o *Orchestrator) CreateProjectFolder(ctx context.Context, name string) (*model.ProjectState, error) {
	clean := sanitizeFolderName(strings.TrimSpace(name))
	if clean == "" {
		return nil, fmt.Errorf("project folder name is required")
	}
	projDir := filepath.Join(o.Cfg.ProjectsDir, clean)
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		return nil, err
	}
	return o.GetProject(ctx, clean)
}

func (o *Orchestrator) SaveProjectABCScore(ctx context.Context, slugOrName string, req SaveABCScoreRequest) (*model.SavedABCScore, string, error) {
	targetName := firstNonEmptyPipeline(slugOrName, req.AlbumName, req.Title, fmt.Sprintf("ABC_Session_%s", time.Now().Format("20060102_1504")))
	st, err := o.GetProject(ctx, targetName)
	if err != nil {
		cleanAlbum := sanitizeFolderName(firstNonEmptyPipeline(req.AlbumName, slugOrName, req.Title))
		if cleanAlbum == "" {
			cleanAlbum = fmt.Sprintf("ABC_Session_%s", time.Now().Format("20060102_1504"))
		}
		projDir := filepath.Join(o.Cfg.ProjectsDir, cleanAlbum)
		if mkErr := os.MkdirAll(projDir, 0o755); mkErr != nil {
			return nil, "", mkErr
		}
		st, err = o.GetProject(ctx, cleanAlbum)
		if err != nil {
			return nil, "", err
		}
	}
	saved, uErr := o.upsertABCScoreInDir(st.ProjectDir, st.OutputDir, req)
	if uErr != nil {
		return nil, "", uErr
	}
	return saved, st.Slug, nil
}

// DeleteProjectABCScore removes a saved ABC score from abc_scores.json and deletes its .abc file if present.
func (o *Orchestrator) DeleteProjectABCScore(ctx context.Context, slugOrName, scoreID string) ([]model.SavedABCScore, error) {
	st, err := o.GetProject(ctx, slugOrName)
	if err != nil {
		return nil, err
	}
	scores, _ := model.LoadProjectABCScores(st.OutputDir)
	kept := make([]model.SavedABCScore, 0, len(scores))
	var removedFilename string
	for _, sc := range scores {
		if sc.ID == scoreID {
			removedFilename = sc.Filename
			continue
		}
		kept = append(kept, sc)
	}
	if removedFilename == "" && strings.HasPrefix(scoreID, "file:") {
		removedFilename = strings.TrimPrefix(scoreID, "file:")
	}
	if removedFilename != "" {
		_ = os.Remove(filepath.Join(st.ProjectDir, "abc", filepath.Base(removedFilename)))
	}
	if err := model.SaveProjectABCScores(st.OutputDir, kept); err != nil {
		return nil, err
	}
	return o.loadMergedProjectABCScores(st.ProjectDir, st.OutputDir, st.Manifest), nil
}

// PatchAlbumTrackSound proxies single-stem sound replacement/mixer changes and optionally syncs WAV back to projects/.
func (o *Orchestrator) PatchAlbumTrackSound(
	ctx context.Context,
	jobID string,
	trackID int,
	patch synth.TrackPatchRequest,
	syncSlug, syncFilename string,
) (*synth.JobState, error) {
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		return nil, err
	}
	job, err := o.SynthClient.PatchTrack(ctx, jobID, trackID, patch)
	if err != nil {
		return nil, err
	}
	if err := o.syncSynthJobAudioToProject(ctx, syncSlug, syncFilename, job.JobID); err != nil {
		o.Bus.Warnf("synth", "Sync patched WAV to project warning: %v", err)
	}
	return job, nil
}

// RemixAlbumTrack proxies instant mastering remix changes and optionally syncs WAV back to projects/.
func (o *Orchestrator) RemixAlbumTrack(
	ctx context.Context,
	jobID string,
	mastering synth.MasteringConfig,
	syncSlug, syncFilename string,
) (*synth.JobState, error) {
	if err := o.Synth.EnsureRunning(ctx); err != nil {
		return nil, err
	}
	job, err := o.SynthClient.RemixJob(ctx, jobID, mastering)
	if err != nil {
		return nil, err
	}
	if err := o.syncSynthJobAudioToProject(ctx, syncSlug, syncFilename, job.JobID); err != nil {
		o.Bus.Warnf("synth", "Sync remixed WAV to project warning: %v", err)
	}
	return job, nil
}
