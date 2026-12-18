import React, { useEffect, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Card } from '@astryxdesign/core/Card';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import {
  AlertTriangle,
  ChevronDown,
  ChevronUp,
  Clock,
  Disc,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-react';
import { api, fromLocalDateTimeInput } from '../api';
import { layoutStyles } from '../styles/layout.stylex';
import { ABCSynthWorkbench } from './ABCSynthWorkbench';
import { Spinner, StepProgress, StepStatusPill } from './ProgressUI';
import type {
  AlbumPlan,
  AlbumTrackSpec,
  GenerationSettings,
  GenreListResponse,
  OperationStatus,
  PresetOption,
  ProjectState,
  ReferenceAnalysis,
  ReferenceHistoryEntry,
  SavedABCScore,
  SynthJobState,
  SynthStatus,
  TrackSegment,
} from '../types';

export const InspireTab = React.memo(function InspireTab({
  ops,
  presets,
  projects,
  agyModel,
  synth,
  analysisRevision = 0,
  onNotify,
  onRefreshAll,
  onOpenInDAW,
}: {
  ops: Record<string, OperationStatus>;
  presets: PresetOption[];
  projects: ProjectState[];
  agyModel: string;
  synth?: SynthStatus | null;
  analysisRevision?: number;
  onNotify: (msg: string, isErr?: boolean) => void;
  onRefreshAll: () => Promise<void>;
  onOpenInDAW?: (slug: string) => void;
}) {
  // Step A state
  const [sourceType, setSourceType] = useState<'file' | 'youtube'>('file');
  const [filePath, setFilePath] = useState('');
  const [uploadedName, setUploadedName] = useState('');
  const [youtubeUrl, setYoutubeUrl] = useState('');
  const [autoSegment, setAutoSegment] = useState(true);
  const [multiSample, setMultiSample] = useState(true);
  const [sampleCount, setSampleCount] = useState(3);
  const [startSec, setStartSec] = useState(0);
  const [sampleSec, setSampleSec] = useState(50);
  const [temp, setTemp] = useState(0.3);
  const [uploading, setUploading] = useState(false);
  const [analyzing, setAnalyzing] = useState(false);
  const [analysis, setAnalysis] = useState<ReferenceAnalysis | null>(null);
  const [history, setHistory] = useState<ReferenceHistoryEntry[]>([]);
  const [activeHistoryId, setActiveHistoryId] = useState('');
  const [deletingHistoryId, setDeletingHistoryId] = useState('');

  // Step B state (Pure-Go local catalog — 0 Colab credits)
  const [genreCategory, setGenreCategory] = useState('');
  const [genreQuery, setGenreQuery] = useState('');
  const [selectedGenre, setSelectedGenre] = useState('');
  const [fuseGenre, setFuseGenre] = useState('');
  const [genresData, setGenresData] = useState<GenreListResponse | null>(null);
  const [loadingGenres, setLoadingGenres] = useState(false);

  // Step C state
  const [continueAlbumSlug, setContinueAlbumSlug] = useState('');
  const [renumbering, setRenumbering] = useState(false);
  const [albumName, setAlbumName] = useState('');
  const [trackCount, setTrackCount] = useState(8);
  const [arrangementScale, setArrangementScale] = useState<'intimate' | 'band' | 'orchestra'>('intimate');
  const [refTimeSig, setRefTimeSig] = useState('4');
  const [durationSec, setDurationSec] = useState(180);
  const [durationMode, setDurationMode] = useState<'exact' | 'minimal'>('exact');
  const [moodTweak, setMoodTweak] = useState('');
  const [genreFusion, setGenreFusion] = useState('');
  const [completePrompt, setCompletePrompt] = useState('');
  const [refBPM, setRefBPM] = useState(84);
  const [refKey, setRefKey] = useState('C minor');
  const [planning, setPlanning] = useState(false);
  const [plan, setPlan] = useState<AlbumPlan | null>(null);

  // Step D state (Local ABC Ambient Synthesizer)
  const [selectedPresetId, setSelectedPresetId] = useState('jazz_club');
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [generating, setGenerating] = useState(false);
  const [queuing, setQueuing] = useState(false);
  const [queueRunAt, setQueueRunAt] = useState('');
  const [queuePublishAt, setQueuePublishAt] = useState('');
  const [auditionSlug, setAuditionSlug] = useState('');
  const [auditionEdits, setAuditionEdits] = useState<
    Record<string, { spec: AlbumTrackSpec; seed: number }>
  >({});
  const [rerollingFile, setRerollingFile] = useState('');
  const [updatingABCFile, setUpdatingABCFile] = useState('');
  const [retryingFailed, setRetryingFailed] = useState(false);
  const [activeSynthJob, setActiveSynthJob] = useState<SynthJobState | null>(null);
  const [synthSyncTarget, setSynthSyncTarget] = useState<{ slug: string; filename: string } | null>(null);
  const [workbenchScoreRequest, setWorkbenchScoreRequest] = useState<{
    nonce: number;
    score: Partial<SavedABCScore> & { abc: string };
    albumName?: string;
  } | null>(null);
  const [settings, setSettings] = useState<GenerationSettings>({
    preset: 'jazz_club',
    mastering_preset: 'jazz_club',
    reverb_wet: 0.26,
    room_size: 0.52,
    warmth_db: -3.0,
    max_abc_retries: 2,
    duration_mode: 'exact',
    audio_format: 'wav',
    seed: 42,
    save_to_drive: false,
    quality_gate: true,
  });

  const loadHistory = async () => {
    try {
      const res = await api.listReferenceHistory();
      setHistory(res.history || []);
    } catch {
      // non-fatal
    }
  };

  useEffect(() => {
    void loadHistory();
    // Auto-load local pure-Go genre catalog immediately (0 Colab credits).
    api
      .getGenres({ instrumental: 'true' })
      .then((res) => setGenresData(res))
      .catch(() => {});
  }, []);

  const lastHydratedRevRef = useRef<number>(analysisRevision);
  const lastAppliedPresetKeyRef = useRef<string>('');

  // Hydrate latest analysis whenever async Analyze completes (ANALYSIS_READY SSE event).
  useEffect(() => {
    if (analysisRevision <= lastHydratedRevRef.current) return;
    lastHydratedRevRef.current = analysisRevision;
    api
      .getLatestAnalysis()
      .then((res) => {
        if (res.analysis) {
          applyAnalysisToPlanner(res.analysis, undefined, true);
          setActiveHistoryId('');
          void loadHistory();
        }
      })
      .catch(() => {})
      .finally(() => setAnalyzing(false));
  }, [analysisRevision]);

  useEffect(() => {
    if (ops.step_a?.state === 'error' || ops.step_a?.state === 'done') {
      setAnalyzing(false);
    }
  }, [ops.step_a?.state]);

  const applyAnalysisToPlanner = (
    a: ReferenceAnalysis,
    entry?: ReferenceHistoryEntry,
    preserveAlbumName = false,
  ) => {
    setAnalysis(a);
    const promptText =
      (a.combined_caption || '').trim() ||
      (a.samples || [])
        .map((s) => s.caption)
        .filter(Boolean)
        .join('\n\n');
    setCompletePrompt(promptText);
    setRefBPM(a.median_bpm || 84);
    setRefKey(a.dominant_key || 'C minor');
    if (a.timesignature) {
      const tsClean = a.timesignature.split('/')[0].trim();
      if (['2', '3', '4', '6'].includes(tsClean)) setRefTimeSig(tsClean);
    }
    const scaleSignal = [
      a.mood_profile?.genre_core || '',
      ...(a.mood_profile?.instrumentation || []),
      promptText,
    ].join(' ');
    if (
      /orchestr|symphon|philharmonic|chamber|cinematic strings|brass section|string section/i.test(
        scaleSignal,
      )
    ) {
      setArrangementScale('orchestra');
    } else if (
      /big band|rock band|jazz quartet|quintet|sextet|ensemble|full band/i.test(scaleSignal)
    ) {
      setArrangementScale('band');
    } else {
      setArrangementScale('intimate');
    }

    if (!preserveAlbumName || !albumName.trim()) {
      const baseTitle = (a.source_title || 'Inspired').trim();
      setAlbumName(baseTitle.endsWith('Mix') ? baseTitle : `${baseTitle} Mix`);
    }

    if (a.total_duration > 0 && a.total_duration <= 600) {
      const rounded = Math.max(60, Math.min(360, Math.round(a.total_duration / 10) * 10));
      setDurationSec(rounded);
    } else {
      setDurationSec(180);
    }

    if (entry) {
      setActiveHistoryId(entry.id);
      setSourceType(entry.source_type === 'youtube' ? 'youtube' : 'file');
      if (entry.source_type === 'youtube' && entry.source_input) {
        setYoutubeUrl(entry.source_input);
      } else if (entry.source_input) {
        setUploadedName(entry.source_input);
      }
      setMultiSample(entry.multi_sample);
      setSampleCount(entry.sample_count || 3);
      setSampleSec(entry.sample_sec || 30);
      setTemp(entry.temperature || 0.3);
      onNotify(
        `Loaded "${a.source_title}" from history — Album Blueprint Planner auto-filled.`,
      );
    }
  };

  const handleDeleteHistory = async (entry: ReferenceHistoryEntry) => {
    setDeletingHistoryId(entry.id);
    try {
      const res = await api.deleteReferenceHistory(entry.id);
      setHistory(res.history || []);
      if (activeHistoryId === entry.id) {
        setActiveHistoryId('');
      }
      onNotify(`Removed "${entry.analysis.source_title}" from history.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setDeletingHistoryId('');
    }
  };

  useEffect(() => {
    if (presets.length > 0 && selectedPresetId !== 'custom') {
      const key = `${selectedPresetId}:${presets.length}`;
      if (lastAppliedPresetKeyRef.current === key) return;
      const found = presets.find((p) => p.id === selectedPresetId);
      if (found) {
        lastAppliedPresetKeyRef.current = key;
        setSettings((prev) => ({
          ...found.settings,
          save_to_drive: prev.save_to_drive,
          duration_mode: durationMode,
        }));
      }
    }
  }, [presets, selectedPresetId, durationMode]);

  const applyPreset = (id: string) => {
    lastAppliedPresetKeyRef.current = `${id}:${presets.length}`;
    setSelectedPresetId(id);
    const found = presets.find((p) => p.id === id);
    if (found) {
      setSettings((prev) => ({
        ...found.settings,
        save_to_drive: prev.save_to_drive,
        duration_mode: durationMode,
      }));
    }
  };

  const patchSettings = <K extends keyof GenerationSettings>(
    key: K,
    val: GenerationSettings[K],
  ) => {
    setSelectedPresetId('custom');
    setSettings((prev) => ({ ...prev, preset: 'custom', [key]: val }));
  };

  const handleUpload = async (ev: React.ChangeEvent<HTMLInputElement>) => {
    const f = ev.target.files?.[0];
    if (!f) return;
    setUploading(true);
    try {
      const res = await api.uploadReference(f);
      setFilePath(res.file_path);
      setUploadedName(res.filename);
      onNotify(`Uploaded reference "${res.filename}"`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setUploading(false);
    }
  };

  const handleAnalyze = async () => {
    setAnalyzing(true);
    try {
      await api.analyzeReferenceAsync({
        source_type: sourceType,
        file_path: sourceType === 'file' ? filePath : undefined,
        youtube_url: sourceType === 'youtube' ? youtubeUrl : undefined,
        auto_segment: autoSegment,
        multi_sample: multiSample,
        sample_count: sampleCount,
        start_sec: startSec,
        sample_sec: sampleSec,
        temperature: temp,
      });
      onNotify('Local Gemini audio listening started (0 Colab credits)...');
      await onRefreshAll();
    } catch (e) {
      setAnalyzing(false);
      onNotify(e instanceof Error ? e.message : String(e), true);
    }
  };

  const loadGenres = async (dnaFor = '', fuseWith = '') => {
    setLoadingGenres(true);
    try {
      const res = await api.getGenres({
        cat: genreCategory,
        q: genreQuery,
        dna_for: dnaFor,
        fuse_with: fuseWith,
        instrumental: 'true',
      });
      setGenresData(res);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setLoadingGenres(false);
    }
  };

  const continuedProject = projects.find((p) => p.slug === continueAlbumSlug) || null;
  const nextTrackNumber = continuedProject
    ? (continuedProject.tracks?.length || 0) + 1
    : 1;

  const handleRenumberAlbum = async () => {
    if (!continuedProject) return;
    setRenumbering(true);
    try {
      const updated = await api.renumberProjectTracks(continuedProject.slug);
      await onRefreshAll();
      onNotify(
        `Renumbered ${updated.tracks?.length || 0} track(s) in "${updated.name}" sequentially (01..${String(updated.tracks?.length || 0).padStart(2, '0')}).`,
      );
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRenumbering(false);
    }
  };

  const handlePlan = async () => {
    const promptBody =
      completePrompt.trim() ||
      analysis?.combined_caption?.trim() ||
      moodTweak ||
      genreFusion ||
      'Warm cinematic instrumental chillhop, organic Rhodes keys, textured vinyl dust, deep sub bass';
    const effectiveAnalysis: ReferenceAnalysis = analysis
      ? {
          ...analysis,
          combined_caption: promptBody,
          median_bpm: refBPM || analysis.median_bpm || 84,
          dominant_key: refKey.trim() || analysis.dominant_key || 'C minor',
        }
      : {
          source_title: albumName || 'Custom Album',
          total_duration: durationSec,
          samples: [],
          combined_caption: promptBody,
          median_bpm: refBPM || 84,
          dominant_key: refKey.trim() || 'C minor',
          timesignature: '4',
        };
    setPlanning(true);
    try {
      const res = await api.planAlbum({
        analysis: effectiveAnalysis,
        album_name: albumName.trim() || `${effectiveAnalysis.source_title} Album`,
        track_count: Math.max(1, Math.min(100, Number(trackCount) || 8)),
        arrangement_scale: arrangementScale,
        timesignature: refTimeSig,
        duration_sec: Math.max(10, Math.min(600, Number(durationSec) || 180)),
        duration_mode: durationMode,
        mood_tweak: moodTweak,
        genre_fusion: genreFusion,
        custom_prompt: completePrompt.trim() || undefined,
        start_track_number: nextTrackNumber,
        existing_track_titles: continuedProject
          ? (continuedProject.tracks || []).map((t) => t.clean_title).filter(Boolean)
          : undefined,
      });
      setPlan(res);
      onNotify(`Planned ${res.tracks.length} track(s) for "${res.album_title}".`);
      await onRefreshAll();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setPlanning(false);
    }
  };

  const updateTrack = (idx: number, patch: Partial<AlbumTrackSpec>) => {
    if (!plan) return;
    const next = [...plan.tracks];
    next[idx] = { ...next[idx], ...patch };
    setPlan({ ...plan, tracks: next });
  };

  const updateTrackSegment = (
    trackIdx: number,
    segIdx: number,
    patch: Partial<TrackSegment>,
  ) => {
    if (!plan) return;
    const tr = plan.tracks[trackIdx];
    const segs = [...(tr.segments || [])];
    segs[segIdx] = { ...segs[segIdx], ...patch };
    updateTrack(trackIdx, { segments: segs });
  };

  const addTrackSegment = (trackIdx: number) => {
    if (!plan) return;
    const tr = plan.tracks[trackIdx];
    const existing = tr.segments || [];
    const nextSeg: TrackSegment = {
      label: `Section ${existing.length + 1}`,
      style: tr.caption || plan.cleaned_base_caption,
      duration_sec: 30,
    };
    updateTrack(trackIdx, { segments: [...existing, nextSeg] });
  };

  const removeTrackSegment = (trackIdx: number, segIdx: number) => {
    if (!plan) return;
    const tr = plan.tracks[trackIdx];
    const nextSegs = (tr.segments || []).filter((_, i) => i !== segIdx);
    updateTrack(trackIdx, { segments: nextSegs });
  };

  const handleGenerate = async () => {
    if (!plan || plan.tracks.length === 0) {
      onNotify('Plan an album in Step C before generating.', true);
      return;
    }
    const presetID = settings.mastering_preset || settings.preset || 'jazz_club';
    setGenerating(true);
    try {
      await api.generateAlbum({
        plan: {
          ...plan,
          start_track_number: plan.start_track_number || nextTrackNumber,
          duration_mode: durationMode,
        },
        model_id: presetID,
        auto_stop_gpu: false,
        continue_album: Boolean(continueAlbumSlug),
        settings: { ...settings, preset: presetID, mastering_preset: presetID, duration_mode: durationMode },
      });
      onNotify(`Started composing & synthesizing ${plan.tracks.length} ABC track(s) locally (${presetID}).`);
      await onRefreshAll();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setGenerating(false);
    }
  };

  const handleQueueAlbum = async () => {
    if (!plan || plan.tracks.length === 0) {
      onNotify('Plan an album in Step C before queueing.', true);
      return;
    }
    const presetID = settings.mastering_preset || settings.preset || 'jazz_club';
    setQueuing(true);
    try {
      await api.addQueueJob({
        type: 'album_generate_and_publish',
        album_name: plan.album_title,
        run_at: fromLocalDateTimeInput(queueRunAt) || new Date().toISOString(),
        publish_at: fromLocalDateTimeInput(queuePublishAt) || undefined,
        publish_config: {
          target_minutes: 60,
          crossfade_sec: 5,
          channel_brand_name: 'Silver Spoon Music',
          show_spectrum: false,
          privacy_status: queuePublishAt ? 'private' : 'private',
          schedule_at: fromLocalDateTimeInput(queuePublishAt) || undefined,
          ai_disclosure: true,
          save_to_drive: Boolean(settings.save_to_drive),
        },
        generate_req: {
          plan: { ...plan, duration_mode: durationMode },
          model_id: presetID,
          auto_stop_gpu: false,
          settings: { ...settings, preset: presetID, mastering_preset: presetID, duration_mode: durationMode },
        },
      });
      onNotify(`Queued "${plan.album_title}" in Multi-Album Scheduler.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setQueuing(false);
    }
  };

  const manifestProjects = useMemo(
    () =>
      projects
        .filter((p) => p.manifest && (p.manifest.tracks?.length || 0) > 0)
        .sort((a, b) =>
          (b.manifest?.updated_at || '').localeCompare(a.manifest?.updated_at || ''),
        ),
    [projects],
  );
  const auditionProject =
    manifestProjects.find((p) => p.slug === auditionSlug) || manifestProjects[0] || null;

  const handleRerollTrack = async (filename: string, fallbackSpec: AlbumTrackSpec) => {
    if (!auditionProject) return;
    const edited = auditionEdits[filename];
    const spec = edited?.spec || fallbackSpec;
    const seed = edited?.seed ?? -1;
    setRerollingFile(filename);
    try {
      await api.rerollTrack(auditionProject.slug, {
        filename,
        spec,
        seed,
        takes: 1,
      });
      await onRefreshAll();
      onNotify(`Recomposed & rendered "${spec.title}" locally.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRerollingFile('');
    }
  };

  const handleUpdateTrackABC = async (filename: string, spec: AlbumTrackSpec) => {
    if (!auditionProject || !spec.abc_notation?.trim()) {
      onNotify('ABC notation is empty for this track.', true);
      return;
    }
    setUpdatingABCFile(filename);
    try {
      const res = await api.updateProjectTrackABC(auditionProject.slug, {
        filename,
        abc_notation: spec.abc_notation,
        mastering_preset: spec.mastering_preset || settings.mastering_preset || 'jazz_club',
      });
      setActiveSynthJob(res.job);
      setSynthSyncTarget({ slug: auditionProject.slug, filename });
      await onRefreshAll();
      onNotify(`Re-rendered "${filename}" from edited ABC notation.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setUpdatingABCFile('');
    }
  };

  const handleInspectTrackInMixer = async (slug: string, filename: string, synthJobId?: string) => {
    if (!synthJobId) {
      onNotify('This track has no live ABC synth job ID (try "Re-render Edited ABC" first).', true);
      return;
    }
    try {
      const job = await api.getSynthJob(synthJobId);
      setActiveSynthJob(job);
      setSynthSyncTarget({ slug, filename });
      onNotify(`Loaded "${filename}" into the Sound Replacement Mixer.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleRetryFailedTracks = async () => {
    if (!auditionProject) return;
    setRetryingFailed(true);
    try {
      await api.retryFailedTracks(auditionProject.slug);
      onNotify(`Retrying failed tracks for "${auditionProject.name}"...`);
      await onRefreshAll();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRetryingFailed(false);
    }
  };

  const totalPlanMinutes = Math.round(
    ((plan?.tracks.reduce((sum, t) => sum + (t.duration_sec || 0), 0) ||
      trackCount * durationSec) /
      60) *
      10,
  ) / 10;

  return (
    <div {...stylex.props(layoutStyles.sectionStack)}>
      {/* STEP A */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <span {...stylex.props(layoutStyles.stepIndex)}>A</span>
              <span>Reference Audio Source &amp; Local Gemini Audio Listening</span>
              <Badge variant="info" label="0 Colab Credits" />
            </div>
            <StepStatusPill status={ops.step_a} />
          </div>

          <StepProgress status={ops.step_a} />

          <div {...stylex.props(layoutStyles.grid2)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Source Type</span>
              <select
                value={sourceType}
                onChange={(e) => setSourceType(e.target.value as 'file' | 'youtube')}
              >
                <option value="file">Upload Local Video / Audio File</option>
                <option value="youtube">YouTube Reference URL (Single Song or 1–3 hr Mix)</option>
              </select>
            </label>

            {sourceType === 'file' ? (
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>
                  File {uploadedName ? `(${uploadedName})` : ''}
                </span>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <input
                    type="file"
                    accept="audio/*,video/*"
                    onChange={handleUpload}
                    style={{ width: 'auto', flex: 1 }}
                  />
                  {uploading && <Spinner label="Uploading file" />}
                </div>
              </label>
            ) : (
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>YouTube Reference URL</span>
                <input
                  type="url"
                  value={youtubeUrl}
                  onChange={(e) => setYoutubeUrl(e.target.value)}
                  placeholder="https://www.youtube.com/watch?v=..."
                />
              </label>
            )}
          </div>

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <label
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '6px',
                  fontSize: '12.5px',
                  fontWeight: 500,
                }}
              >
                <input
                  type="checkbox"
                  checked={autoSegment}
                  onChange={(e) => setAutoSegment(e.target.checked)}
                />
                <span>
                  Auto-detect single track vs. long-format chapters &amp; slices (Recommended)
                </span>
              </label>
              <Badge variant="neutral" label="Local FFmpeg + Gemini Listening" />
            </div>

            <Button
              variant="primary"
              label={
                analyzing || ops.step_a?.state === 'running'
                  ? ops.step_a?.message || 'Listening & Analyzing Locally...'
                  : 'Analyze Reference Audio'
              }
              icon={<Upload size={14} />}
              isLoading={analyzing || ops.step_a?.state === 'running'}
              isDisabled={
                (sourceType === 'file' && !filePath) ||
                (sourceType === 'youtube' && !youtubeUrl.trim())
              }
              onClick={handleAnalyze}
            />
          </div>

          <details className="studio-disclosure">
            <summary>Advanced Slicing &amp; Temperature Override</summary>
            <div {...stylex.props(layoutStyles.grid3)}>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Slice Window (sec)</span>
                <input
                  type="number"
                  min={20}
                  max={90}
                  value={sampleSec}
                  onChange={(e) => setSampleSec(Number(e.target.value))}
                />
              </label>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Analysis Temp (0.0–1.0)</span>
                <input
                  type="number"
                  step={0.1}
                  min={0}
                  max={1}
                  value={temp}
                  onChange={(e) => setTemp(Number(e.target.value))}
                />
              </label>
              {!autoSegment && (
                <div {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Manual Slicing</span>
                  <div {...stylex.props(layoutStyles.rowWrap)}>
                    <label style={{ display: 'inline-flex', alignItems: 'center', gap: '5px', fontSize: '12px' }}>
                      <input
                        type="checkbox"
                        checked={multiSample}
                        onChange={(e) => setMultiSample(e.target.checked)}
                      />
                      <span>Multi</span>
                    </label>
                    {multiSample ? (
                      <input
                        type="number"
                        min={1}
                        max={5}
                        value={sampleCount}
                        onChange={(e) => setSampleCount(Number(e.target.value))}
                        style={{ width: '74px' }}
                        aria-label="Number of slices"
                      />
                    ) : (
                      <input
                        type="number"
                        min={0}
                        value={startSec}
                        onChange={(e) => setStartSec(Number(e.target.value))}
                        style={{ width: '88px' }}
                        placeholder="Start (s)"
                      />
                    )}
                  </div>
                </div>
              )}
            </div>
          </details>

          {analysis && (
            <div {...stylex.props(layoutStyles.mutedBox)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <strong>{analysis.source_title}</strong>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Badge variant="neutral" label={`${analysis.median_bpm} BPM`} />
                  <Badge variant="neutral" label={analysis.dominant_key || 'C minor'} />
                  <Badge
                    variant="neutral"
                    label={`${Math.round(analysis.total_duration)}s total`}
                  />
                  {analysis.mood_profile?.main_mood && (
                    <Badge variant="info" label={analysis.mood_profile.main_mood} />
                  )}
                </div>
              </div>
              <textarea
                rows={2}
                style={{ marginTop: '8px' }}
                value={analysis.combined_caption}
                onChange={(e) => {
                  setAnalysis({ ...analysis, combined_caption: e.target.value });
                  setCompletePrompt(e.target.value);
                }}
              />
              {analysis.segmentation_note && (
                <div {...stylex.props(layoutStyles.smallText)} style={{ marginTop: '6px' }}>
                  <strong>Segmentation:</strong> {analysis.segmentation_note}
                </div>
              )}
              {analysis.cohesion_note && (
                <div {...stylex.props(layoutStyles.smallText)} style={{ marginTop: '4px' }}>
                  <strong>Cohesion &amp; BPM reconciliation:</strong> {analysis.cohesion_note}
                </div>
              )}
            </div>
          )}

          {history.length > 0 && (
            <div {...stylex.props(layoutStyles.mutedBox)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontWeight: 600, fontSize: '12.5px' }}>
                  <Clock size={14} />
                  <span>Saved Analyzed Video / Audio History ({history.length})</span>
                </div>
                <span {...stylex.props(layoutStyles.smallText)}>
                  Persists across server restarts · Click Use Setup to auto-fill Step C
                </span>
              </div>
              <div
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: '6px',
                  marginTop: '8px',
                  maxHeight: '220px',
                  overflowY: 'auto',
                }}
              >
                {history.map((item) => {
                  const isActive = activeHistoryId === item.id;
                  return (
                    <div
                      key={item.id}
                      style={{
                        display: 'flex',
                        flexWrap: 'wrap',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: '8px',
                        padding: '7px 10px',
                        borderRadius: '6px',
                        backgroundColor: 'var(--surface)',
                        border: `1px solid ${isActive ? 'var(--accent)' : 'var(--border)'}`,
                      }}
                    >
                      <div style={{ display: 'flex', flexDirection: 'column', gap: '2px', minWidth: 0, flex: 1 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', flexWrap: 'wrap' }}>
                          <strong style={{ fontSize: '12.5px' }}>{item.analysis.source_title}</strong>
                          <Badge variant="neutral" label={item.source_type === 'youtube' ? 'YouTube' : 'File'} />
                          <Badge variant="neutral" label={`${item.analysis.median_bpm} BPM`} />
                          <Badge variant="neutral" label={item.analysis.dominant_key || 'C minor'} />
                        </div>
                        <div
                          style={{
                            fontSize: '11.5px',
                            color: 'var(--text-muted)',
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                          title={item.analysis.combined_caption}
                        >
                          {item.analysis.combined_caption || item.source_input}
                        </div>
                      </div>
                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        <Button
                          variant={isActive ? 'primary' : 'secondary'}
                          size="sm"
                          label={isActive ? 'Loaded' : 'Use Setup'}
                          onClick={() => applyAnalysisToPlanner(item.analysis, item)}
                        />
                        <button
                          type="button"
                          aria-label={`Delete ${item.analysis.source_title} from history`}
                          disabled={deletingHistoryId === item.id}
                          onClick={() => void handleDeleteHistory(item)}
                          style={{
                            border: '1px solid var(--border)',
                            borderRadius: '6px',
                            background: 'var(--surface-2)',
                            cursor: 'pointer',
                            padding: '5px 7px',
                            color: 'var(--text-muted)',
                            display: 'inline-flex',
                            alignItems: 'center',
                          }}
                        >
                          <Trash2 size={13} />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      </Card>

      {/* STEP B */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <span {...stylex.props(layoutStyles.stepIndex)}>B</span>
              <span>Genre DNA Explorer & Fusion Helper</span>
            </div>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              {loadingGenres && <Spinner label="Loading genres" />}
              <Badge
                variant="neutral"
                label={
                  genresData
                    ? `${genresData.total_unique} genres indexed`
                    : 'Optional Style Helper'
                }
              />
            </div>
          </div>

          <div {...stylex.props(layoutStyles.grid2)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Category Filter (Instant Local Go Catalog)</span>
              <select
                value={genreCategory}
                onChange={(e) => setGenreCategory(e.target.value)}
              >
                <option value="">All Categories</option>
                {(genresData?.categories || []).map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))}
              </select>
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Search Genres (0 Colab Credits)</span>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <input
                  type="text"
                  value={genreQuery}
                  onChange={(e) => setGenreQuery(e.target.value)}
                  placeholder="lofi, bossa nova, ambient, jazz..."
                  style={{ flex: 1 }}
                />
                <Button
                  variant="secondary"
                  size="sm"
                  label="Search"
                  icon={<Search size={13} />}
                  isLoading={loadingGenres}
                  onClick={() => loadGenres(selectedGenre, fuseGenre)}
                />
              </div>
            </label>
          </div>

          {genresData && genresData.genres.length > 0 && (
            <div {...stylex.props(layoutStyles.grid3)}>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Primary Genre</span>
                <select
                  value={selectedGenre}
                  onChange={(e) => setSelectedGenre(e.target.value)}
                >
                  <option value="">-- Choose Genre --</option>
                  {genresData.genres.slice(0, 200).map((g) => (
                    <option key={g} value={g}>
                      {g}
                    </option>
                  ))}
                </select>
              </label>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Fuse With (Optional)</span>
                <select
                  value={fuseGenre}
                  onChange={(e) => setFuseGenre(e.target.value)}
                >
                  <option value="">-- No Fusion --</option>
                  {genresData.genres.slice(0, 200).map((g) => (
                    <option key={g} value={g}>
                      {g}
                    </option>
                  ))}
                </select>
              </label>
              <div style={{ display: 'flex', alignItems: 'flex-end', gap: '8px' }}>
                <Button
                  variant="secondary"
                  size="sm"
                  label="Inspect DNA"
                  isLoading={loadingGenres}
                  isDisabled={!selectedGenre}
                  onClick={() => loadGenres(selectedGenre, fuseGenre)}
                />
                <Button
                  variant="primary"
                  size="sm"
                  label="Apply to Step C"
                  isDisabled={!selectedGenre}
                  onClick={() => {
                    const combined = fuseGenre
                      ? `${selectedGenre} fused with ${fuseGenre}`
                      : selectedGenre;
                    setGenreFusion(combined);
                    onNotify(`Applied genre focus "${combined}" to Step C.`);
                  }}
                />
              </div>
            </div>
          )}

          {genresData?.sample_caption && (
            <div {...stylex.props(layoutStyles.mutedBox)}>
              <div {...stylex.props(layoutStyles.fieldLabel)}>Sample Genre Prompt</div>
              <div style={{ fontSize: '12.5px', marginTop: '4px' }}>
                {genresData.sample_caption}
              </div>
            </div>
          )}
        </div>
      </Card>

      {/* STEP C */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <span {...stylex.props(layoutStyles.stepIndex)}>C</span>
              <span>Album Blueprint Planner (1–100 Tracks)</span>
              <Badge variant="neutral" label={agyModel || 'gemini-4-neon-medium'} />
            </div>
            <StepStatusPill status={ops.step_c} />
          </div>

          <StepProgress status={ops.step_c} />

          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.grid2)}>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>
                  Continue Existing Album (Optional — Appends &amp; Fixes Deleted Track Gaps)
                </span>
                <select
                  value={continueAlbumSlug}
                  onChange={(e) => {
                    const slug = e.target.value;
                    setContinueAlbumSlug(slug);
                    const found = projects.find((p) => p.slug === slug);
                    if (found) {
                      setAlbumName(found.name);
                    }
                  }}
                >
                  <option value="">-- New Album --</option>
                  {projects
                    .filter((p) => !p.parent_project_slug)
                    .map((p) => (
                      <option key={p.slug} value={p.slug}>
                        {p.name} ({p.tracks?.length || 0} tracks)
                      </option>
                    ))}
                </select>
              </label>

              <div style={{ display: 'flex', alignItems: 'flex-end', justifyContent: 'space-between', gap: '8px', flexWrap: 'wrap' }}>
                {continuedProject ? (
                  <>
                    <div {...stylex.props(layoutStyles.smallText)}>
                      <strong>{continuedProject.tracks?.length || 0}</strong> track(s) on disk · Next track:{' '}
                      <strong>#{nextTrackNumber}</strong>
                    </div>
                    <Button
                      variant="secondary"
                      size="sm"
                      label="Renumber Folder (Fix Gaps)"
                      icon={<RefreshCw size={12} />}
                      isLoading={renumbering}
                      onClick={handleRenumberAlbum}
                    />
                  </>
                ) : (
                  <span {...stylex.props(layoutStyles.smallText)}>
                    Pick an existing album to continue track numbering &amp; renumber after manual deletions.
                  </span>
                )}
              </div>
            </div>
          </div>

          <div {...stylex.props(layoutStyles.grid3)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Album Folder / Title</span>
              <input
                type="text"
                value={albumName}
                onChange={(e) => setAlbumName(e.target.value)}
                placeholder="Midnight Velvet Jazz Mix"
              />
            </label>

            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>
                Track Count (1–100; chunked cleanly above 12)
              </span>
              <input
                type="number"
                min={1}
                max={100}
                value={trackCount}
                onChange={(e) =>
                  setTrackCount(Math.max(1, Math.min(100, Number(e.target.value) || 1)))
                }
              />
            </label>

            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>
                Duration / Track (10–600s) & Mode
              </span>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <input
                  type="number"
                  min={10}
                  max={600}
                  value={durationSec}
                  onChange={(e) => setDurationSec(Number(e.target.value))}
                  style={{ width: '92px' }}
                />
                <select
                  value={durationMode}
                  onChange={(e) => {
                    const m = e.target.value as 'exact' | 'minimal';
                    setDurationMode(m);
                    setSettings((prev) => ({ ...prev, duration_mode: m }));
                  }}
                  style={{ flex: 1 }}
                >
                  <option value="exact">Exact Duration</option>
                  <option value="minimal">Minimal Duration (AI finishes phrasing)</option>
                </select>
              </div>
            </label>
          </div>

          {durationSec > 480 && (
            <div {...stylex.props(layoutStyles.errBox)}>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <AlertTriangle size={14} />
                <strong>
                  Max Track Duration Warning ({durationSec}s / 600s limit):
                </strong>
                <span>
                  Tracks over 8 minutes (480s) risk L4 GPU timeout or degraded musical coherence. Recommended: 120s–360s per track.
                </span>
              </div>
            </div>
          )}
          {durationSec > 360 && durationSec <= 480 && (
            <div {...stylex.props(layoutStyles.warnBox)}>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <Clock size={14} />
                <strong>Long Track Notice ({durationSec}s):</strong>
                <span>
                  Generation will take longer on L4; consider Minimal Duration mode or 180s–300s tracks for reliable multi-track throughput.
                </span>
              </div>
            </div>
          )}

          <div {...stylex.props(layoutStyles.grid2)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Mood / Arrangement Tweak</span>
              <input
                type="text"
                value={moodTweak}
                onChange={(e) => setMoodTweak(e.target.value)}
                placeholder="Warmer analog tape, late-night rain ambience, softer drums"
              />
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Genre Fusion Focus</span>
              <input
                type="text"
                value={genreFusion}
                onChange={(e) => setGenreFusion(e.target.value)}
                placeholder="Bossa nova + mellow lounge lofi"
              />
            </label>
          </div>

          <div {...stylex.props(layoutStyles.grid3)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Reference BPM</span>
              <input
                type="number"
                min={40}
                max={220}
                value={refBPM}
                onChange={(e) => setRefBPM(Number(e.target.value) || 84)}
              />
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Reference Key</span>
              <input
                type="text"
                value={refKey}
                onChange={(e) => setRefKey(e.target.value)}
                placeholder="C minor"
              />
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Time Signature</span>
              <select
                value={refTimeSig}
                onChange={(e) => setRefTimeSig(e.target.value)}
              >
                <option value="4">4/4 (Common)</option>
                <option value="3">3/4 (Waltz)</option>
                <option value="6">6/8 (Compound)</option>
                <option value="2">2/4 (March)</option>
              </select>
            </label>
          </div>

          <fieldset
            aria-describedby="arrangement-scale-help"
            style={{
              border: '1px solid var(--border)',
              borderRadius: '6px',
              padding: '8px 12px',
              margin: 0,
            }}
          >
            <legend {...stylex.props(layoutStyles.fieldLabel)} style={{ padding: '0 4px' }}>
              Arrangement Scale &amp; Frequency-Slot Separation
            </legend>
            <div
              {...stylex.props(layoutStyles.rowWrap)}
              style={{ marginTop: '4px', gap: '14px' }}
            >
              {(
                [
                  ['intimate', 'Intimate (2–4 instruments)'],
                  ['band', 'Band (4–6 instruments)'],
                  ['orchestra', 'Full Orchestra Sections'],
                ] as const
              ).map(([val, text]) => (
                <span
                  key={val}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '5px',
                    fontSize: '12.5px',
                  }}
                >
                  <input
                    id={`arrangement-scale-${val}`}
                    type="radio"
                    name="arrangement-scale"
                    value={val}
                    checked={arrangementScale === val}
                    onChange={() => setArrangementScale(val)}
                  />
                  <label htmlFor={`arrangement-scale-${val}`} style={{ cursor: 'pointer' }}>
                    {text}
                  </label>
                </span>
              ))}
            </div>
            <div
              id="arrangement-scale-help"
              {...stylex.props(layoutStyles.smallText)}
              style={{ marginTop: '5px' }}
            >
              Separates parts across 4 non-overlapping registers (Bass 40–160 Hz · Mid-Low 160–600 Hz · Single Lead 600 Hz–3 kHz · Air 3–10 kHz). Orchestra mode uses cohesive sections with staggered entrances and anti-mud/dissonance prompting.
            </div>
          </fieldset>

          <label {...stylex.props(layoutStyles.field)}>
            <span {...stylex.props(layoutStyles.fieldLabel)}>
              Complete Pure-Instrumental Sonic Prompt (Editable — Sent to Album Blueprint Planner)
            </span>
            <textarea
              rows={4}
              value={completePrompt}
              onChange={(e) => {
                setCompletePrompt(e.target.value);
                if (analysis) {
                  setAnalysis({ ...analysis, combined_caption: e.target.value });
                }
              }}
              placeholder="Reverse-engineered sonic DNA prompt will auto-fill here (or write your own complete pure-instrumental style, instrumentation, groove, and mix prompt)..."
            />
          </label>

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Badge variant="info" label="Pure Instrumental · Magenta RT2" />
              <Badge variant="neutral" label={`~${totalPlanMinutes} min total audio`} />
            </div>

            <Button
              variant="primary"
              label={
                planning || ops.step_c?.state === 'running'
                  ? `Planning ${trackCount} Tracks...`
                  : `Plan ${trackCount}-Track Album`
              }
              icon={<Sparkles size={14} />}
              isLoading={planning || ops.step_c?.state === 'running'}
              onClick={handlePlan}
            />
          </div>

          {plan && plan.tracks.length > 0 && (
            <div {...stylex.props(layoutStyles.sectionStack)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <div>
                  <strong>{plan.album_title}</strong>
                  <span {...stylex.props(layoutStyles.smallText)} style={{ marginLeft: '8px' }}>
                    {plan.genre_summary} · {plan.tracks.length} tracks
                    {plan.arrangement_scale
                      ? ` · ${
                          plan.arrangement_scale === 'orchestra'
                            ? 'Full Orchestra Sections'
                            : plan.arrangement_scale === 'band'
                              ? 'Band (4–6)'
                              : 'Intimate (2–4)'
                        }`
                      : ''}
                    {(plan.start_track_number || 1) > 1
                      ? ` · Continuing from Track #${plan.start_track_number}`
                      : ''}
                  </span>
                </div>
                <Button
                  variant="secondary"
                  size="sm"
                  label="Add Track Row"
                  icon={<Plus size={13} />}
                  onClick={() => {
                    const baseNum = plan.start_track_number && plan.start_track_number > 1 ? plan.start_track_number : 1;
                    setPlan({
                      ...plan,
                      tracks: [
                        ...plan.tracks,
                        {
                          title: `Track ${baseNum + plan.tracks.length}`,
                          caption: plan.cleaned_base_caption,
                          bpm: 85,
                          keyscale: 'C minor',
                          duration_sec: durationSec,
                          duration_mode: durationMode,
                          mood_note: 'steady groove',
                          arrangement_scale: plan.arrangement_scale || arrangementScale,
                          segments: [
                            {
                              label: 'Main Theme',
                              style: plan.cleaned_base_caption,
                              duration_sec: durationSec,
                            },
                          ],
                        },
                      ],
                    });
                  }}
                />
              </div>

              {plan.mood_profile && (plan.mood_profile.main_mood || plan.mood_profile.genre_core) && (
                <div {...stylex.props(layoutStyles.infoBox)}>
                  <div {...stylex.props(layoutStyles.rowWrap)}>
                    <strong>Sonic Bible Mood Lock:</strong>
                    <Badge variant="info" label={plan.mood_profile.main_mood} />
                    {plan.mood_profile.genre_core && (
                      <Badge variant="neutral" label={plan.mood_profile.genre_core} />
                    )}
                    {plan.mood_profile.time_of_day && (
                      <Badge variant="neutral" label={plan.mood_profile.time_of_day} />
                    )}
                    {plan.mood_profile.energy_level && (
                      <Badge variant="neutral" label={plan.mood_profile.energy_level} />
                    )}
                    {plan.arrangement_scale && (
                      <Badge
                        variant="info"
                        label={
                          plan.arrangement_scale === 'orchestra'
                            ? 'Full Orchestra Sections'
                            : plan.arrangement_scale === 'band'
                              ? 'Band (4–6)'
                              : 'Intimate (2–4)'
                        }
                      />
                    )}
                  </div>
                  {(plan.mood_profile.mix_texture || plan.mood_profile.forbidden_drifts) && (
                    <div {...stylex.props(layoutStyles.smallText)} style={{ marginTop: '5px' }}>
                      {plan.mood_profile.mix_texture && (
                        <span>
                          <strong>Texture:</strong> {plan.mood_profile.mix_texture}
                        </span>
                      )}
                      {plan.mood_profile.forbidden_drifts && (
                        <span>
                          {' · '}
                          <strong>Avoids:</strong> {plan.mood_profile.forbidden_drifts}
                        </span>
                      )}
                    </div>
                  )}
                </div>
              )}

              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>
                  Planned Base Caption (Editable Album Sonic Summary)
                </span>
                <textarea
                  rows={2}
                  value={plan.cleaned_base_caption}
                  onChange={(e) =>
                    setPlan({ ...plan, cleaned_base_caption: e.target.value })
                  }
                />
              </label>

              <div {...stylex.props(layoutStyles.tableWrap)}>
                <table {...stylex.props(layoutStyles.table)}>
                  <thead>
                    <tr>
                      <th {...stylex.props(layoutStyles.th)}>#</th>
                      <th {...stylex.props(layoutStyles.th)}>Title</th>
                      <th {...stylex.props(layoutStyles.th)}>BPM</th>
                      <th {...stylex.props(layoutStyles.th)}>Key</th>
                      <th {...stylex.props(layoutStyles.th)}>Sec</th>
                      <th {...stylex.props(layoutStyles.th)}>Mode</th>
                      <th {...stylex.props(layoutStyles.th)}>Caption &amp; MRT2 Sections</th>
                      <th {...stylex.props(layoutStyles.th)} />
                    </tr>
                  </thead>
                  <tbody>
                    {plan.tracks.map((tr, i) => {
                      const segs = tr.segments || [];
                      const segSum = segs.reduce((sum, s) => sum + (s.duration_sec || 0), 0);
                      return (
                      <tr key={i}>
                        <td {...stylex.props(layoutStyles.td)}>
                          {(plan.start_track_number && plan.start_track_number > 1
                            ? plan.start_track_number
                            : 1) + i}
                        </td>
                        <td {...stylex.props(layoutStyles.td)} style={{ minWidth: '170px' }}>
                          <input
                            type="text"
                            value={tr.title}
                            onChange={(e) => updateTrack(i, { title: e.target.value })}
                          />
                        </td>
                        <td {...stylex.props(layoutStyles.td)} style={{ width: '74px' }}>
                          <input
                            type="number"
                            value={tr.bpm}
                            onChange={(e) =>
                              updateTrack(i, { bpm: Number(e.target.value) || 85 })
                            }
                          />
                        </td>
                        <td {...stylex.props(layoutStyles.td)} style={{ width: '96px' }}>
                          <input
                            type="text"
                            value={tr.keyscale}
                            onChange={(e) => updateTrack(i, { keyscale: e.target.value })}
                          />
                        </td>
                        <td {...stylex.props(layoutStyles.td)} style={{ width: '78px' }}>
                          <input
                            type="number"
                            min={10}
                            max={600}
                            value={tr.duration_sec}
                            onChange={(e) =>
                              updateTrack(i, {
                                duration_sec: Number(e.target.value) || durationSec,
                              })
                            }
                          />
                        </td>
                        <td {...stylex.props(layoutStyles.td)} style={{ width: '104px' }}>
                          <select
                            value={tr.duration_mode || durationMode}
                            onChange={(e) =>
                              updateTrack(i, {
                                duration_mode: e.target.value as 'exact' | 'minimal',
                              })
                            }
                          >
                            <option value="exact">Exact</option>
                            <option value="minimal">Minimal</option>
                          </select>
                        </td>
                        <td {...stylex.props(layoutStyles.td)} style={{ minWidth: '280px' }}>
                          <input
                            type="text"
                            aria-label={`Caption for track ${i + 1}`}
                            value={tr.caption}
                            onChange={(e) => updateTrack(i, { caption: e.target.value })}
                          />
                          <details style={{ marginTop: '5px' }}>
                            <summary
                              style={{
                                fontSize: '11.5px',
                                color: 'var(--text-muted)',
                                cursor: 'pointer',
                              }}
                            >
                              MRT2 Multi-Section Arc ({segs.length} section{segs.length === 1 ? '' : 's'} · sum{' '}
                              {Math.round(segSum)}s / target {tr.duration_sec}s)
                            </summary>
                            <div
                              style={{
                                marginTop: '6px',
                                display: 'flex',
                                flexDirection: 'column',
                                gap: '6px',
                              }}
                            >
                              {segs.map((seg, sIdx) => (
                                <div
                                  key={sIdx}
                                  style={{
                                    display: 'flex',
                                    flexDirection: 'column',
                                    gap: '4px',
                                    padding: '6px',
                                    borderRadius: '4px',
                                    border: '1px solid var(--border)',
                                    backgroundColor: 'var(--surface)',
                                  }}
                                >
                                  <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
                                    <input
                                      type="text"
                                      aria-label={`Track ${i + 1} section ${sIdx + 1} label`}
                                      value={seg.label || ''}
                                      placeholder="Intro / Theme / Bridge / Outro"
                                      onChange={(e) =>
                                        updateTrackSegment(i, sIdx, { label: e.target.value })
                                      }
                                      style={{ flex: 1, fontSize: '11.5px' }}
                                    />
                                    <input
                                      type="number"
                                      min={5}
                                      max={600}
                                      aria-label={`Track ${i + 1} section ${sIdx + 1} seconds`}
                                      value={seg.duration_sec}
                                      onChange={(e) =>
                                        updateTrackSegment(i, sIdx, {
                                          duration_sec: Math.max(5, Number(e.target.value) || 20),
                                        })
                                      }
                                      style={{ width: '68px', fontSize: '11.5px' }}
                                    />
                                    <button
                                      type="button"
                                      aria-label={`Remove section ${sIdx + 1} from track ${i + 1}`}
                                      onClick={() => removeTrackSegment(i, sIdx)}
                                      style={{
                                        border: 'none',
                                        background: 'transparent',
                                        cursor: 'pointer',
                                        color: 'var(--text-muted)',
                                      }}
                                    >
                                      <Trash2 size={12} />
                                    </button>
                                  </div>
                                  <input
                                    type="text"
                                    aria-label={`Track ${i + 1} section ${sIdx + 1} style`}
                                    value={seg.style}
                                    placeholder="MusicCoCa pure instrumental style prompt..."
                                    onChange={(e) =>
                                      updateTrackSegment(i, sIdx, { style: e.target.value })
                                    }
                                    style={{ fontSize: '11.5px' }}
                                  />
                                </div>
                              ))}
                              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '8px' }}>
                                <Button
                                  variant="secondary"
                                  size="sm"
                                  label="Add Section"
                                  icon={<Plus size={12} />}
                                  onClick={() => addTrackSegment(i)}
                                />
                                {Math.abs(segSum - (tr.duration_sec || 0)) > 1 && segs.length > 0 && (
                                  <button
                                    type="button"
                                    onClick={() => updateTrack(i, { duration_sec: Math.round(segSum) })}
                                    style={{
                                      border: 'none',
                                      background: 'transparent',
                                      color: 'var(--accent)',
                                      fontSize: '11px',
                                      cursor: 'pointer',
                                      textDecoration: 'underline',
                                    }}
                                  >
                                    Set track to {Math.round(segSum)}s
                                  </button>
                                )}
                              </div>
                            </div>
                          </details>
                        </td>
                        <td {...stylex.props(layoutStyles.td)}>
                          <button
                            type="button"
                            aria-label={`Remove track ${i + 1}`}
                            onClick={() =>
                              setPlan({
                                ...plan,
                                tracks: plan.tracks.filter((_, idx) => idx !== i),
                              })
                            }
                            style={{
                              border: 'none',
                              background: 'transparent',
                              cursor: 'pointer',
                              color: 'var(--text-muted)',
                            }}
                          >
                            <Trash2 size={14} />
                          </button>
                        </td>
                      </tr>
                    );})}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      </Card>

      {/* STEP D */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <span {...stylex.props(layoutStyles.stepIndex)}>D</span>
              <span>Local ABC Mastering Preset &amp; Album Synthesis</span>
            </div>
            <StepStatusPill status={ops.step_d} />
          </div>

          <StepProgress status={ops.step_d} />

          <div {...stylex.props(layoutStyles.grid2)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>
                Ambient Mastering Preset (SFZ + FluidSynth)
              </span>
              <select
                value={selectedPresetId}
                onChange={(e) => applyPreset(e.target.value)}
              >
                {presets.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
                <option value="custom">Custom (Modified Mastering Settings)</option>
              </select>
            </label>

            <div {...stylex.props(layoutStyles.mutedBox)}>
              <div {...stylex.props(layoutStyles.fieldLabel)}>Active Mastering Summary</div>
              <div style={{ fontSize: '12px', marginTop: '3px' }}>
                {presets.find((p) => p.id === selectedPresetId)?.description ||
                  `Custom: ${settings.mastering_preset || 'jazz_club'} · Reverb ${Math.round((settings.reverb_wet ?? 0.26) * 100)}% · Room ${Math.round((settings.room_size ?? 0.52) * 100)}% · Warmth ${(settings.warmth_db ?? -3.0).toFixed(1)} dB`}
              </div>
            </div>
          </div>

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Button
                variant="secondary"
                size="sm"
                label={showAdvanced ? 'Hide Mastering & Seed Controls' : 'Show Mastering & Seed Controls'}
                icon={showAdvanced ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                onClick={() => setShowAdvanced((s) => !s)}
              />
              <Badge
                variant="neutral"
                label={`100% Local CPU · 48 kHz Stereo · ${synth?.state === 'running' ? 'Synth Ready' : 'Auto-Starts on Generate'}`}
              />
            </div>

            <div {...stylex.props(layoutStyles.rowWrap)}>
              <label
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '6px',
                  fontSize: '12.5px',
                }}
              >
                <input
                  type="checkbox"
                  checked={settings.quality_gate !== false}
                  onChange={(e) => {
                    setSelectedPresetId('custom');
                    setSettings((p) => ({
                      ...p,
                      preset: 'custom',
                      quality_gate: e.target.checked,
                    }));
                  }}
                />
                <span>Acoustic Quality Screening</span>
              </label>

              <label
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '6px',
                  fontSize: '12.5px',
                }}
              >
                <input
                  type="checkbox"
                  checked={Boolean(settings.save_to_drive)}
                  onChange={(e) =>
                    setSettings((p) => ({ ...p, save_to_drive: e.target.checked }))
                  }
                />
                <span>Save album to Drive</span>
              </label>
            </div>
          </div>

          {showAdvanced && (
            <div {...stylex.props(layoutStyles.mutedBox)}>
              <div {...stylex.props(layoutStyles.grid2)}>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Reverb Wet ({Math.round((settings.reverb_wet ?? 0.26) * 100)}%)
                  </span>
                  <input
                    type="range"
                    min={0}
                    max={0.75}
                    step={0.02}
                    value={settings.reverb_wet ?? 0.26}
                    onChange={(e) => patchSettings('reverb_wet', Number(e.target.value))}
                  />
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Room Size ({Math.round((settings.room_size ?? 0.52) * 100)}%)
                  </span>
                  <input
                    type="range"
                    min={0.1}
                    max={1.0}
                    step={0.05}
                    value={settings.room_size ?? 0.52}
                    onChange={(e) => patchSettings('room_size', Number(e.target.value))}
                  />
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Warmth Shelf ({(settings.warmth_db ?? -3.0).toFixed(1)} dB)
                  </span>
                  <input
                    type="range"
                    min={-8}
                    max={3}
                    step={0.5}
                    value={settings.warmth_db ?? -3.0}
                    onChange={(e) => patchSettings('warmth_db', Number(e.target.value))}
                  />
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Humanizer Seed</span>
                  <input
                    type="number"
                    value={settings.seed}
                    onChange={(e) => patchSettings('seed', Number(e.target.value) || 42)}
                  />
                </label>
              </div>
            </div>
          )}

          {/* Optional Queue Scheduling & Generate Action Strip */}
          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.sectionStack)}>
              <div {...stylex.props(layoutStyles.grid2)}>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Optional Queue Run At (Batch Scheduler)
                  </span>
                  <input
                    type="datetime-local"
                    value={queueRunAt}
                    onChange={(e) => setQueueRunAt(e.target.value)}
                  />
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Optional YouTube Publish At
                  </span>
                  <input
                    type="datetime-local"
                    value={queuePublishAt}
                    onChange={(e) => setQueuePublishAt(e.target.value)}
                  />
                </label>
              </div>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <span {...stylex.props(layoutStyles.smallText)}>
                  {plan && plan.tracks.length > 0
                    ? `${plan.tracks.length} planned track(s) ready · ${totalPlanMinutes} min total`
                    : 'Plan tracks in Step C first to enable album generation or queueing.'}
                </span>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Button
                    variant="secondary"
                    label="Queue Generate + Publish"
                    isLoading={queuing}
                    isDisabled={!plan || plan.tracks.length === 0}
                    onClick={handleQueueAlbum}
                  />
                  <Button
                    variant="primary"
                    label={
                      generating || ops.step_d?.state === 'running'
                        ? 'Composing & Rendering...'
                        : 'Generate Album Now'
                    }
                    icon={<Disc size={14} />}
                    isLoading={generating || ops.step_d?.state === 'running'}
                    isDisabled={!plan || plan.tracks.length === 0}
                    onClick={handleGenerate}
                  />
                </div>
              </div>
            </div>
          </div>
        </div>
      </Card>

      {/* YOUTUBE -> ABC SYNTHESIZER, MOOD/INSTRUMENT RE-ARRANGER, SCRATCHPAD & SOUND MIXER */}
      <ABCSynthWorkbench
        ops={ops}
        presets={presets}
        projects={projects}
        activeJob={activeSynthJob}
        syncTarget={synthSyncTarget}
        externalLoadScore={workbenchScoreRequest}
        onJobChange={setActiveSynthJob}
        onNotify={onNotify}
        onRefreshAll={onRefreshAll}
      />

      {/* STEP E: TRACK AUDITION, ABC EDITING & 1-CLICK REROLL */}
      {auditionProject && auditionProject.manifest && (
        <Card>
          <div {...stylex.props(layoutStyles.cardBody)}>
            <div {...stylex.props(layoutStyles.stepHeader)}>
              <div {...stylex.props(layoutStyles.stepTitleRow)}>
                <span {...stylex.props(layoutStyles.stepIndex)}>E</span>
                <span>Track Audition, ABC Editing &amp; 1-Click Reroll</span>
                <Badge
                  variant="neutral"
                  label={`${auditionProject.manifest.tracks.length} tracks · ${auditionProject.manifest.engine || 'abc-synth'}`}
                />
              </div>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                {manifestProjects.length > 1 && (
                  <select
                    aria-label="Select album to audition"
                    value={auditionProject.slug}
                    onChange={(e) => setAuditionSlug(e.target.value)}
                  >
                    {manifestProjects.map((p) => (
                      <option key={p.slug} value={p.slug}>
                        {p.name} ({p.manifest?.tracks.length || 0} tracks)
                      </option>
                    ))}
                  </select>
                )}
                {onOpenInDAW && (
                  <Button
                    variant="primary"
                    size="sm"
                    label="Edit in Studio DAW"
                    icon={<SlidersHorizontal size={13} />}
                    onClick={() => onOpenInDAW(auditionProject.slug)}
                  />
                )}
              </div>
            </div>

            {auditionProject.manifest.failed_tracks &&
              auditionProject.manifest.failed_tracks.length > 0 && (
                <div {...stylex.props(layoutStyles.warnBox)}>
                  <div {...stylex.props(layoutStyles.rowBetween)}>
                    <div>
                      <strong>
                        {auditionProject.manifest.failed_tracks.length} track(s) failed during generation
                      </strong>{' '}
                      (saved tracks are preserved on disk).
                    </div>
                    <Button
                      variant="primary"
                      size="sm"
                      label={
                        retryingFailed
                          ? 'Retrying Failed Tracks...'
                          : `Retry ${auditionProject.manifest.failed_tracks.length} Failed Track(s)`
                      }
                      icon={<RefreshCw size={12} />}
                      isLoading={retryingFailed}
                      onClick={handleRetryFailedTracks}
                    />
                  </div>
                </div>
              )}

            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {auditionProject.manifest.tracks.map((mt) => {
                const edit = auditionEdits[mt.filename] || {
                  spec: {
                    ...mt.spec,
                    abc_notation: mt.spec.abc_notation || mt.abc_notation || '',
                    mastering_preset: mt.spec.mastering_preset || mt.mastering_preset || 'jazz_club',
                  },
                  seed: -1,
                };
                const flags = mt.quality?.flags || [];
                const scoreText = mt.quality?.passed
                  ? `Score ${mt.quality.score} · Pass`
                  : `Score ${mt.quality?.score ?? 0} · ${flags.join(', ') || 'Needs Review'}`;
                const audioSrc = `${mt.audio_url || ''}?v=${encodeURIComponent(mt.updated_at || '')}`;

                return (
                  <div
                    key={mt.filename}
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: '6px',
                      padding: '10px',
                      borderRadius: '6px',
                      border: '1px solid var(--border)',
                      backgroundColor: 'var(--surface-2)',
                    }}
                  >
                    <div {...stylex.props(layoutStyles.rowBetween)}>
                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        <strong style={{ fontSize: '13px' }}>{mt.filename}</strong>
                        <Badge
                          variant={mt.quality?.passed ? 'success' : 'warning'}
                          label={scoreText}
                        />
                        {mt.mastering_preset && (
                          <Badge variant="neutral" label={mt.mastering_preset} />
                        )}
                      </div>
                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        {(mt.spec.abc_notation || mt.abc_notation) && (
                          <Button
                            variant="secondary"
                            size="sm"
                            label="Load into Workbench"
                            icon={<Sparkles size={12} />}
                            onClick={() => {
                              const rawABC = mt.spec.abc_notation || mt.abc_notation || '';
                              setWorkbenchScoreRequest({
                                nonce: Date.now(),
                                albumName: auditionProject.name,
                                score: {
                                  title: mt.spec.title || mt.filename,
                                  abc: rawABC,
                                  mastering_preset: mt.mastering_preset || mt.spec.mastering_preset || 'jazz_club',
                                  linked_track_file: mt.filename,
                                  synth_job_id: mt.synth_job_id,
                                  bpm: mt.spec.bpm,
                                  key: mt.spec.keyscale,
                                  min_duration_sec: mt.spec.duration_sec,
                                },
                              });
                              onNotify(`Loaded "${mt.filename}" ABC into Synth Workbench for prompt editing or re-arranging.`);
                            }}
                          />
                        )}
                        {mt.synth_job_id && (
                          <Button
                            variant="secondary"
                            size="sm"
                            label="Mix / Swap Sounds"
                            icon={<SlidersHorizontal size={12} />}
                            onClick={() =>
                              void handleInspectTrackInMixer(
                                auditionProject.slug,
                                mt.filename,
                                mt.synth_job_id,
                              )
                            }
                          />
                        )}
                        <Button
                          variant="secondary"
                          size="sm"
                          label={rerollingFile === mt.filename ? 'Rerolling...' : 'Reroll with Gemini'}
                          icon={<RefreshCw size={12} />}
                          isLoading={rerollingFile === mt.filename}
                          isDisabled={Boolean(rerollingFile || updatingABCFile)}
                          onClick={() => void handleRerollTrack(mt.filename, mt.spec)}
                        />
                      </div>
                    </div>

                    {mt.audio_url && (
                      <audio
                        controls
                        preload="none"
                        src={audioSrc}
                        style={{ width: '100%', height: '34px' }}
                      />
                    )}

                    <details>
                      <summary
                        style={{
                          fontSize: '12px',
                          color: 'var(--text-muted)',
                          cursor: 'pointer',
                        }}
                      >
                        Edit ABC 2.1 Notation, BPM / Key &amp; Re-render
                      </summary>
                      <div
                        {...stylex.props(layoutStyles.sectionStack)}
                        style={{ marginTop: '8px' }}
                      >
                        <div {...stylex.props(layoutStyles.grid3)}>
                          <label {...stylex.props(layoutStyles.field)}>
                            <span {...stylex.props(layoutStyles.fieldLabel)}>BPM</span>
                            <input
                              type="number"
                              value={edit.spec.bpm}
                              onChange={(e) =>
                                setAuditionEdits((prev) => ({
                                  ...prev,
                                  [mt.filename]: {
                                    ...edit,
                                    spec: { ...edit.spec, bpm: Number(e.target.value) || 85 },
                                  },
                                }))
                              }
                            />
                          </label>
                          <label {...stylex.props(layoutStyles.field)}>
                            <span {...stylex.props(layoutStyles.fieldLabel)}>Key</span>
                            <input
                              type="text"
                              value={edit.spec.keyscale}
                              onChange={(e) =>
                                setAuditionEdits((prev) => ({
                                  ...prev,
                                  [mt.filename]: {
                                    ...edit,
                                    spec: { ...edit.spec, keyscale: e.target.value },
                                  },
                                }))
                              }
                            />
                          </label>
                          <label {...stylex.props(layoutStyles.field)}>
                            <span {...stylex.props(layoutStyles.fieldLabel)}>Seed</span>
                            <input
                              type="number"
                              value={edit.seed}
                              onChange={(e) =>
                                setAuditionEdits((prev) => ({
                                  ...prev,
                                  [mt.filename]: {
                                    ...edit,
                                    seed: Number(e.target.value) || -1,
                                  },
                                }))
                              }
                            />
                          </label>
                        </div>
                        <label {...stylex.props(layoutStyles.field)}>
                          <span {...stylex.props(layoutStyles.fieldLabel)}>ABC 2.1 Notation</span>
                          <textarea
                            rows={7}
                            value={edit.spec.abc_notation || ''}
                            onChange={(e) =>
                              setAuditionEdits((prev) => ({
                                ...prev,
                                [mt.filename]: {
                                  ...edit,
                                  spec: { ...edit.spec, abc_notation: e.target.value },
                                },
                              }))
                            }
                            style={{ fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', fontSize: '12px' }}
                          />
                        </label>
                        <div {...stylex.props(layoutStyles.rowBetween)}>
                          <span {...stylex.props(layoutStyles.smallText)}>
                            Edit ABC directly and re-render locally in seconds without calling Gemini.
                          </span>
                          <Button
                            variant="primary"
                            size="sm"
                            label={updatingABCFile === mt.filename ? 'Re-rendering...' : 'Re-render Edited ABC'}
                            isLoading={updatingABCFile === mt.filename}
                            isDisabled={Boolean(updatingABCFile || rerollingFile)}
                            onClick={() => void handleUpdateTrackABC(mt.filename, edit.spec)}
                          />
                        </div>
                      </div>
                    </details>
                  </div>
                );
              })}
            </div>
          </div>
        </Card>
      )}
    </div>
  );
});
