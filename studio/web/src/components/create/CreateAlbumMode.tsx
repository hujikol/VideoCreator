import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Clock,
  Disc3,
  Plus,
  RefreshCw,
  Search,
  Sliders,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Upload,
  Wand2,
} from 'lucide-react';
import { api, fromLocalDateTimeInput } from '../../api';
import { Badge, Button, Card, SegmentedControl, SideSheet } from '../ui';
import { Spinner, StepProgress, StepStatusPill } from '../ProgressUI';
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
  SynthStatus,
  TrackSegment,
} from '../../types';

const QUICK_GENRES = ['Lo-Fi Jazz', 'Ambient Piano', 'Bossa Nova', 'Cinematic Strings', 'Cozy Rhodes', 'Chillhop'];

export const CreateAlbumMode = React.memo(function CreateAlbumMode({
  initialContinueSlug = '',
  ops,
  presets,
  projects,
  agyModel,
  synth,
  analysisRevision = 0,
  onNotify,
  onRefreshAll,
  onOpenInDAW,
  onOpenYouTube,
  onOpenInCoverWorkbench,
}: {
  initialContinueSlug?: string;
  ops: Record<string, OperationStatus>;
  presets: PresetOption[];
  projects: ProjectState[];
  agyModel: string;
  synth?: SynthStatus | null;
  analysisRevision?: number;
  onNotify: (msg: string, isErr?: boolean) => void;
  onRefreshAll: () => Promise<void>;
  onOpenInDAW: (slug: string) => void;
  onOpenYouTube: (slug: string) => void;
  onOpenInCoverWorkbench: (
    score: Partial<SavedABCScore> & { abc: string },
    albumName?: string,
    syncTarget?: { slug: string; filename: string } | null,
  ) => void;
}) {
  // Group 1: Source & Inspiration
  const [sourceMode, setSourceMode] = useState<'scratch' | 'youtube' | 'file' | 'history'>('scratch');
  const [filePath, setFilePath] = useState('');
  const [uploadedName, setUploadedName] = useState('');
  const [youtubeUrl, setYoutubeUrl] = useState('');
  const [uploading, setUploading] = useState(false);
  const [analyzing, setAnalyzing] = useState(false);
  const [analysis, setAnalysis] = useState<ReferenceAnalysis | null>(null);
  const [history, setHistory] = useState<ReferenceHistoryEntry[]>([]);
  const [activeHistoryId, setActiveHistoryId] = useState('');
  const [deletingHistoryId, setDeletingHistoryId] = useState('');

  // Genre Explorer Side Sheet
  const [genreSheetOpen, setGenreSheetOpen] = useState(false);
  const [genreCategory, setGenreCategory] = useState('');
  const [genreQuery, setGenreQuery] = useState('');
  const [selectedGenre, setSelectedGenre] = useState('');
  const [fuseGenre, setFuseGenre] = useState('');
  const [genresData, setGenresData] = useState<GenreListResponse | null>(null);
  const [loadingGenres, setLoadingGenres] = useState(false);

  // Group 2: Direction & Scope
  const [albumName, setAlbumName] = useState('');
  const [trackCount, setTrackCount] = useState(8);
  const [durationSec, setDurationSec] = useState(180);
  const [durationMode, setDurationMode] = useState<'exact' | 'minimal'>('exact');
  const [arrangementScale, setArrangementScale] = useState<'intimate' | 'band' | 'orchestra'>('intimate');
  const [moodTweak, setMoodTweak] = useState('');
  const [genreFusion, setGenreFusion] = useState('');
  const [completePrompt, setCompletePrompt] = useState('');
  const [selectedPresetId, setSelectedPresetId] = useState('jazz_club');

  // Group 3: Advanced
  const [continueAlbumSlug, setContinueAlbumSlug] = useState(initialContinueSlug);
  const [renumbering, setRenumbering] = useState(false);
  const [autoSegment, setAutoSegment] = useState(true);
  const [multiSample, setMultiSample] = useState(true);
  const [sampleCount, setSampleCount] = useState(3);
  const [startSec, setStartSec] = useState(0);
  const [sampleSec, setSampleSec] = useState(50);
  const [temp, setTemp] = useState(0.3);
  const [refBPM, setRefBPM] = useState(84);
  const [refKey, setRefKey] = useState('C minor');
  const [refTimeSig, setRefTimeSig] = useState('4');
  const [queueRunAt, setQueueRunAt] = useState('');
  const [queuePublishAt, setQueuePublishAt] = useState('');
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

  // Right output panel
  const [rightTab, setRightTab] = useState<'blueprint' | 'audition'>('blueprint');
  const [planning, setPlanning] = useState(false);
  const [plan, setPlan] = useState<AlbumPlan | null>(null);
  const [generating, setGenerating] = useState(false);
  const [queuing, setQueuing] = useState(false);
  const [auditionSlug, setAuditionSlug] = useState('');
  const [auditionEdits, setAuditionEdits] = useState<Record<string, { spec: AlbumTrackSpec; seed: number }>>({});
  const [rerollingFile, setRerollingFile] = useState('');
  const [updatingABCFile, setUpdatingABCFile] = useState('');
  const [retryingFailed, setRetryingFailed] = useState(false);

  const topProjects = useMemo(() => projects.filter((p) => !p.parent_project_slug), [projects]);
  const continuedProject = useMemo(
    () => topProjects.find((p) => p.slug === continueAlbumSlug) || null,
    [topProjects, continueAlbumSlug],
  );
  const auditionProject = useMemo(
    () => topProjects.find((p) => p.slug === auditionSlug) || continuedProject || topProjects[0] || null,
    [topProjects, auditionSlug, continuedProject],
  );
  const nextTrackNumber = (continuedProject?.tracks?.length || 0) + 1;

  const appliedContinueSlugRef = useRef('');

  useEffect(() => {
    if (!initialContinueSlug) {
      appliedContinueSlugRef.current = '';
      return;
    }
    if (appliedContinueSlugRef.current === initialContinueSlug) return;
    setContinueAlbumSlug(initialContinueSlug);
    const found = projects.find((p) => p.slug === initialContinueSlug);
    if (found) {
      appliedContinueSlugRef.current = initialContinueSlug;
      setAlbumName(found.name);
      setAuditionSlug(found.slug);
    }
  }, [initialContinueSlug, projects]);

  const loadHistory = async () => {
    try {
      const res = await api.listReferenceHistory();
      setHistory(res.history || []);
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    void loadHistory();
    api
      .getLatestAnalysis()
      .then((res) => {
        if (res.analysis) {
          setAnalysis(res.analysis);
          if (res.analysis.median_bpm) setRefBPM(res.analysis.median_bpm);
          if (res.analysis.dominant_key) setRefKey(res.analysis.dominant_key);
          if (res.analysis.timesignature) setRefTimeSig(res.analysis.timesignature);
        }
      })
      .catch(() => {});
  }, [analysisRevision]);

  const fetchGenres = async (cat = genreCategory, q = genreQuery, sel = selectedGenre, fuse = fuseGenre) => {
    setLoadingGenres(true);
    try {
      const res = await api.getGenres({
        category: cat,
        q,
        genre: sel,
        fuse,
      });
      setGenresData(res);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setLoadingGenres(false);
    }
  };

  useEffect(() => {
    if (genreSheetOpen && !genresData) {
      void fetchGenres();
    }
  }, [genreSheetOpen]);

  const applyAnalysis = (a: ReferenceAnalysis, entry?: ReferenceHistoryEntry) => {
    setAnalysis(a);
    if (entry) setActiveHistoryId(entry.id);
    if (a.median_bpm) setRefBPM(a.median_bpm);
    if (a.dominant_key) setRefKey(a.dominant_key);
    if (a.timesignature) setRefTimeSig(a.timesignature);
    if (!albumName.trim() && a.source_title) setAlbumName(`${a.source_title} Inspired Mix`);
    if (!completePrompt.trim() && a.combined_caption) setCompletePrompt(a.combined_caption);
    onNotify(`Loaded reference "${a.source_title}" (${a.median_bpm} BPM, ${a.dominant_key}).`);
  };

  const handleUploadFile = async (file: File) => {
    setUploading(true);
    try {
      const res = await api.uploadReference(file);
      setFilePath(res.file_path);
      setUploadedName(res.filename);
      onNotify(`Uploaded "${res.filename}" for reference listening.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setUploading(false);
    }
  };

  const handleAnalyzeReference = async () => {
    if (sourceMode === 'file' && !filePath) {
      onNotify('Upload a local audio or video file first.', true);
      return;
    }
    if (sourceMode === 'youtube' && !youtubeUrl.trim()) {
      onNotify('Paste a YouTube reference URL first.', true);
      return;
    }
    setAnalyzing(true);
    try {
      await api.analyzeReferenceAsync({
        source_type: sourceMode === 'youtube' ? 'youtube' : 'file',
        file_path: sourceMode === 'file' ? filePath : undefined,
        youtube_url: sourceMode === 'youtube' ? youtubeUrl.trim() : undefined,
        auto_segment: autoSegment,
        multi_sample: multiSample,
        sample_count: sampleCount,
        start_sec: startSec,
        sample_sec: sampleSec,
        temperature: temp,
      });
      onNotify('Started reference audio listening in background.');
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setAnalyzing(false);
    }
  };

  const handlePlanAlbum = async () => {
    const baseAnalysis: ReferenceAnalysis = analysis || {
      source_title: albumName.trim() || 'Original Instrumental Album',
      total_duration: durationSec,
      samples: [],
      combined_caption:
        completePrompt.trim() ||
        moodTweak.trim() ||
        genreFusion.trim() ||
        'Warm instrumental jazz ambient lounge with Rhodes, upright bass, and soft brushed drums',
      median_bpm: refBPM || 84,
      dominant_key: refKey || 'C minor',
      timesignature: refTimeSig || '4',
    };
    setPlanning(true);
    try {
      const res = await api.planAlbum({
        analysis: baseAnalysis,
        album_name: albumName.trim() || baseAnalysis.source_title || 'Untitled Album',
        track_count: trackCount,
        arrangement_scale: arrangementScale,
        timesignature: refTimeSig,
        duration_sec: durationSec,
        duration_mode: durationMode,
        mood_tweak: moodTweak.trim(),
        genre_fusion: genreFusion.trim(),
        custom_prompt: completePrompt.trim() || undefined,
        start_track_number: continuedProject ? nextTrackNumber : 1,
        existing_track_titles: continuedProject?.tracks?.map((t) => t.clean_title) || [],
      });
      setPlan(res);
      setRightTab('blueprint');
      if (!albumName.trim() && res.album_title) setAlbumName(res.album_title);
      onNotify(`Planned ${res.tracks.length} track(s) for "${res.album_title}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setPlanning(false);
    }
  };

  const handleGenerateAlbum = async () => {
    if (!plan || plan.tracks.length === 0) {
      onNotify('Generate an album blueprint first.', true);
      return;
    }
    setGenerating(true);
    try {
      await api.generateAlbum({
        plan,
        model_id: 'abc-synth',
        auto_stop_gpu: false,
        continue_album: Boolean(continuedProject),
        settings: {
          ...settings,
          preset: selectedPresetId,
          mastering_preset: selectedPresetId,
          duration_mode: durationMode,
        },
      });
      setRightTab('audition');
      onNotify(`Started composing & synthesizing "${plan.album_title}" locally.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setGenerating(false);
    }
  };

  const handleQueueAlbum = async () => {
    if (!plan || plan.tracks.length === 0) {
      onNotify('Generate an album blueprint first.', true);
      return;
    }
    setQueuing(true);
    try {
      await api.addQueueJob({
        album_name: plan.album_title,
        generate_req: {
          plan,
          settings: {
            ...settings,
            preset: selectedPresetId,
            mastering_preset: selectedPresetId,
            duration_mode: durationMode,
          },
        },
        run_at: fromLocalDateTimeInput(queueRunAt) || undefined,
        publish_config: queuePublishAt
          ? {
              target_minutes: Math.max(10, Math.round((plan.tracks.length * durationSec) / 60)),
              crossfade_sec: 5,
              channel_brand_name: '',
              show_spectrum: false,
              ai_disclosure: true,
              privacy_status: 'private',
              schedule_at: fromLocalDateTimeInput(queuePublishAt) || undefined,
            }
          : undefined,
      });
      onNotify(`Queued "${plan.album_title}" for scheduled generation & publishing.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setQueuing(false);
    }
  };

  const updateTrack = (idx: number, patch: Partial<AlbumTrackSpec>) => {
    setPlan((prev) => {
      if (!prev) return prev;
      const tracks = [...prev.tracks];
      tracks[idx] = { ...tracks[idx], ...patch };
      return { ...prev, tracks };
    });
  };

  const updateSegment = (tIdx: number, sIdx: number, patch: Partial<TrackSegment>) => {
    setPlan((prev) => {
      if (!prev) return prev;
      const tracks = [...prev.tracks];
      const segs = [...(tracks[tIdx].segments || [])];
      segs[sIdx] = { ...segs[sIdx], ...patch };
      tracks[tIdx] = { ...tracks[tIdx], segments: segs };
      return { ...prev, tracks };
    });
  };

  const handleReroll = async (filename: string, idx: number) => {
    if (!auditionProject) return;
    const manifestTrack = auditionProject.manifest?.tracks?.[idx];
    const edit = auditionEdits[filename];
    const spec: AlbumTrackSpec = edit?.spec || manifestTrack?.spec || {
      title: filename.replace(/\.[^.]+$/, ''),
      caption: completePrompt || 'Warm instrumental jazz',
      bpm: refBPM || 84,
      keyscale: refKey || 'C minor',
      duration_sec: durationSec,
      mood_note: '',
    };
    const baseSeed = typeof manifestTrack?.seed === 'number' ? manifestTrack.seed : 42;
    const seed = edit?.seed ?? baseSeed + 7;
    setRerollingFile(filename);
    try {
      await api.rerollTrack(auditionProject.slug, { filename, spec, seed, takes: 1 });
      await onRefreshAll();
      onNotify(`Rerolled "${filename}" (seed ${seed}).`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRerollingFile('');
    }
  };

  const targetSlugForNext = auditionProject?.slug || continuedProject?.slug || '';

  return (
    <div className="flex flex-col gap-4 pb-16">
      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[410px_minmax(0,1fr)]">
        {/* LEFT COLUMN: Compact 3-Group Input Form */}
        <div className="flex flex-col gap-3">
          {/* Group 1: Source & Inspiration */}
          <Card className="p-4 flex flex-col gap-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                1. Source &amp; Inspiration
              </span>
              <StepStatusPill status={ops.step_a} />
            </div>

            <div className="flex flex-wrap gap-1">
              {(
                [
                  { id: 'scratch', label: 'From Scratch' },
                  { id: 'youtube', label: 'YouTube Ref' },
                  { id: 'file', label: 'Audio File' },
                  { id: 'history', label: `History (${history.length})` },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  aria-pressed={sourceMode === opt.id}
                  onClick={() => setSourceMode(opt.id)}
                  className={`cursor-pointer rounded-md border px-2 py-1 text-[11.5px] font-semibold ${
                    sourceMode === opt.id
                      ? 'border-accent bg-accent text-accent-fg'
                      : 'border-border bg-surface-2 text-ink-muted hover:text-ink'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>

            {sourceMode === 'youtube' && (
              <div className="flex flex-col gap-2">
                <input
                  type="url"
                  value={youtubeUrl}
                  onChange={(e) => setYoutubeUrl(e.target.value)}
                  placeholder="https://www.youtube.com/watch?v=..."
                />
                <Button
                  variant="secondary"
                  size="sm"
                  label={analyzing || ops.step_a?.state === 'running' ? 'Listening...' : 'Analyze Reference'}
                  icon={<Sparkles size={12} />}
                  isLoading={analyzing || ops.step_a?.state === 'running'}
                  onClick={() => void handleAnalyzeReference()}
                />
              </div>
            )}

            {sourceMode === 'file' && (
              <div className="flex flex-col gap-2">
                <label className="flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed border-border-strong bg-surface-2 px-3 py-2.5 text-xs font-semibold hover:bg-surface-3">
                  {uploading ? <Spinner label="Uploading" /> : <Upload size={14} />}
                  <span className="truncate">{uploadedName || 'Choose audio/video reference'}</span>
                  <input
                    type="file"
                    accept="audio/*,video/*"
                    className="sr-only"
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      e.target.value = '';
                      if (f) void handleUploadFile(f);
                    }}
                  />
                </label>
                <Button
                  variant="secondary"
                  size="sm"
                  label={analyzing || ops.step_a?.state === 'running' ? 'Listening...' : 'Analyze Reference'}
                  icon={<Sparkles size={12} />}
                  isLoading={analyzing || ops.step_a?.state === 'running'}
                  isDisabled={!filePath}
                  onClick={() => void handleAnalyzeReference()}
                />
              </div>
            )}

            {sourceMode === 'history' && (
              <div className="flex max-h-40 flex-col gap-1.5 overflow-y-auto">
                {history.length === 0 ? (
                  <span className="text-xs text-ink-muted">No saved analyses yet.</span>
                ) : (
                  history.map((item) => (
                    <div
                      key={item.id}
                      className={`flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-xs ${
                        activeHistoryId === item.id
                          ? 'border-accent bg-accent-subtle'
                          : 'border-border bg-surface-2'
                      }`}
                    >
                      <div className="min-w-0">
                        <div className="truncate font-semibold">{item.analysis.source_title}</div>
                        <div className="text-[10.5px] text-ink-muted">
                          {item.analysis.median_bpm} BPM · {item.analysis.dominant_key}
                        </div>
                      </div>
                      <div className="flex items-center gap-1 shrink-0">
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Use"
                          onClick={() => applyAnalysis(item.analysis, item)}
                        />
                        <button
                          type="button"
                          aria-label={`Delete ${item.analysis.source_title}`}
                          disabled={deletingHistoryId === item.id}
                          onClick={async () => {
                            setDeletingHistoryId(item.id);
                            try {
                              const res = await api.deleteReferenceHistory(item.id);
                              setHistory(res.history || []);
                            } finally {
                              setDeletingHistoryId('');
                            }
                          }}
                          className="cursor-pointer rounded p-1 text-ink-muted hover:text-err"
                        >
                          <Trash2 size={12} />
                        </button>
                      </div>
                    </div>
                  ))
                )}
              </div>
            )}

            <StepProgress status={ops.step_a} />

            {analysis && (
              <div className="flex flex-wrap items-center gap-1.5 rounded-lg border border-border bg-surface-2 px-2.5 py-2 text-[11px]">
                <span className="font-bold text-ink truncate max-w-[180px]">{analysis.source_title}</span>
                <Badge variant="info" label={`${analysis.median_bpm} BPM`} />
                <Badge variant="neutral" label={analysis.dominant_key || 'C minor'} />
                {analysis.mood_profile?.main_mood && (
                  <Badge variant="neutral" label={analysis.mood_profile.main_mood} />
                )}
              </div>
            )}

            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11.5px] font-semibold text-ink-muted">Genre DNA Quick-Pick</span>
                <button
                  type="button"
                  onClick={() => setGenreSheetOpen(true)}
                  className="cursor-pointer border-0 bg-transparent p-0 text-[11px] font-semibold text-info hover:underline"
                >
                  Explore Catalog
                </button>
              </div>
              <div className="flex flex-wrap gap-1">
                {QUICK_GENRES.map((g) => (
                  <button
                    key={g}
                    type="button"
                    onClick={() => setGenreFusion(g)}
                    className={`cursor-pointer rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                      genreFusion === g
                        ? 'border-accent bg-accent text-accent-fg'
                        : 'border-border bg-surface-2 text-ink hover:bg-surface-3'
                    }`}
                  >
                    {g}
                  </button>
                ))}
              </div>
            </div>

            <label className="flex flex-col gap-1">
              <span className="text-[11.5px] font-semibold text-ink-muted">Album Folder / Title</span>
              <input
                type="text"
                value={albumName}
                onChange={(e) => setAlbumName(e.target.value)}
                placeholder="Midnight Velvet Jazz Mix"
              />
            </label>
          </Card>

          {/* Group 2: Musical Direction & Scope */}
          <Card className="p-4 flex flex-col gap-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                2. Direction &amp; Scope
              </span>
              <Badge variant="neutral" label={agyModel} />
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <label className="flex flex-col gap-1">
                <span className="text-[11.5px] font-semibold text-ink-muted">Tracks (1–100)</span>
                <input
                  type="number"
                  min={1}
                  max={100}
                  value={trackCount}
                  onChange={(e) =>
                    setTrackCount(Math.max(1, Math.min(100, Number(e.target.value) || 1)))
                  }
                />
                <div className="flex gap-1">
                  {[1, 8, 12, 20].map((n) => (
                    <button
                      key={n}
                      type="button"
                      onClick={() => setTrackCount(n)}
                      className={`cursor-pointer rounded px-1.5 py-0.5 text-[10.5px] font-semibold border ${
                        trackCount === n
                          ? 'border-accent bg-accent text-accent-fg'
                          : 'border-border bg-surface-2 text-ink-muted'
                      }`}
                    >
                      {n}
                    </button>
                  ))}
                </div>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11.5px] font-semibold text-ink-muted">Sec / Track</span>
                <input
                  type="number"
                  min={10}
                  max={600}
                  value={durationSec}
                  onChange={(e) => setDurationSec(Number(e.target.value))}
                />
                <select
                  aria-label="Duration mode"
                  value={durationMode}
                  onChange={(e) => {
                    const m = e.target.value as 'exact' | 'minimal';
                    setDurationMode(m);
                    setSettings((prev) => ({ ...prev, duration_mode: m }));
                  }}
                  className="!py-1 text-[11.5px]"
                >
                  <option value="exact">Exact Duration</option>
                  <option value="minimal">Minimal (natural phrase)</option>
                </select>
              </label>
            </div>

            {durationSec > 360 && (
              <div
                className={`flex items-start gap-2 rounded-lg border px-2.5 py-2 text-[11.5px] ${
                  durationSec > 480
                    ? 'border-err/50 bg-err-bg text-err'
                    : 'border-warn/50 bg-warn-bg text-warn'
                }`}
              >
                {durationSec > 480 ? (
                  <AlertTriangle size={14} className="mt-0.5 shrink-0" />
                ) : (
                  <Clock size={14} className="mt-0.5 shrink-0" />
                )}
                <span>
                  {durationSec > 480
                    ? `Tracks over 480s risk timeouts or lower coherence (recommended: 120–360s).`
                    : `Long track (${durationSec}s) will take extra time to synthesize.`}
                </span>
              </div>
            )}

            <div className="grid grid-cols-2 gap-2.5">
              <label className="flex flex-col gap-1">
                <span className="text-[11.5px] font-semibold text-ink-muted">Ensemble Scale</span>
                <select
                  value={arrangementScale}
                  onChange={(e) =>
                    setArrangementScale(e.target.value as 'intimate' | 'band' | 'orchestra')
                  }
                >
                  <option value="intimate">Intimate (Trio/Solo)</option>
                  <option value="band">Band (Quartet/Quintet)</option>
                  <option value="orchestra">Orchestra / Lush</option>
                </select>
              </label>

              <label className="flex flex-col gap-1">
                <span className="text-[11.5px] font-semibold text-ink-muted">Mastering Preset</span>
                <select
                  value={selectedPresetId}
                  onChange={(e) => {
                    setSelectedPresetId(e.target.value);
                    setSettings((prev) => ({
                      ...prev,
                      preset: e.target.value,
                      mastering_preset: e.target.value,
                    }));
                  }}
                >
                  {presets.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.label}
                    </option>
                  ))}
                </select>
              </label>
            </div>

            <label className="flex flex-col gap-1">
              <span className="text-[11.5px] font-semibold text-ink-muted">Mood / Genre Fusion</span>
              <input
                type="text"
                value={moodTweak}
                onChange={(e) => setMoodTweak(e.target.value)}
                placeholder="e.g. rainy night noir, warm vinyl crackle..."
              />
            </label>

            <label className="flex flex-col gap-1">
              <span className="text-[11.5px] font-semibold text-ink-muted">Style Prompt</span>
              <textarea
                rows={2}
                value={completePrompt}
                onChange={(e) => setCompletePrompt(e.target.value)}
                placeholder="Optional full musical direction (auto-filled from reference)..."
              />
            </label>

            {/* Primary CTA Stack */}
            <div className="flex flex-col gap-1.5 pt-1">
              <Button
                variant={plan ? 'secondary' : 'primary'}
                label={planning || ops.step_c?.state === 'running' ? 'Planning Blueprint...' : '1. Generate Blueprint'}
                icon={<Wand2 size={14} />}
                isLoading={planning || ops.step_c?.state === 'running'}
                className="w-full"
                onClick={() => void handlePlanAlbum()}
              />
              <div className="grid grid-cols-[1fr_auto] gap-1.5">
                <Button
                  variant={plan ? 'primary' : 'secondary'}
                  label={
                    generating || ops.step_d?.state === 'running'
                      ? 'Synthesizing...'
                      : '2. Synthesize Album'
                  }
                  icon={<Disc3 size={14} />}
                  isLoading={generating || ops.step_d?.state === 'running'}
                  isDisabled={!plan}
                  onClick={() => void handleGenerateAlbum()}
                />
                <Button
                  variant="ghost"
                  label="Queue"
                  isLoading={queuing}
                  isDisabled={!plan}
                  title="Schedule batch generation in Queue"
                  onClick={() => void handleQueueAlbum()}
                />
              </div>
              <span className="text-center text-[11px] text-ink-muted">
                100% Local CPU · 48 kHz ·{' '}
                {synth?.state === 'running' ? 'Synth Ready' : 'Auto-Starts on Synthesize'}
              </span>
            </div>
          </Card>

          {/* Group 3: Advanced & Overrides (collapsed by default) */}
          <details className="studio-disclosure">
            <summary>3. Advanced, Continue Album &amp; Mastering</summary>
            <div className="flex flex-col gap-3 text-xs">
              <label className="flex flex-col gap-1">
                <span className="text-[11px] font-semibold text-ink-muted">
                  Continue Existing Album
                </span>
                <div className="flex gap-1.5">
                  <select
                    value={continueAlbumSlug}
                    onChange={(e) => {
                      const slug = e.target.value;
                      setContinueAlbumSlug(slug);
                      const found = topProjects.find((p) => p.slug === slug);
                      if (found) setAlbumName(found.name);
                    }}
                  >
                    <option value="">-- New Album --</option>
                    {topProjects.map((p) => (
                      <option key={p.slug} value={p.slug}>
                        {p.name} ({p.tracks?.length || 0} tracks)
                      </option>
                    ))}
                  </select>
                  {continuedProject && (
                    <Button
                      variant="secondary"
                      size="sm"
                      label="Renumber"
                      isLoading={renumbering}
                      onClick={async () => {
                        setRenumbering(true);
                        try {
                          await api.renumberProjectTracks(continuedProject.slug);
                          await onRefreshAll();
                          onNotify(`Renumbered tracks in "${continuedProject.name}".`);
                        } catch (e) {
                          onNotify(e instanceof Error ? e.message : String(e), true);
                        } finally {
                          setRenumbering(false);
                        }
                      }}
                    />
                  )}
                </div>
              </label>

              <div className="grid grid-cols-3 gap-2">
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">BPM</span>
                  <input
                    type="number"
                    value={refBPM}
                    onChange={(e) => setRefBPM(Number(e.target.value) || 84)}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Key</span>
                  <input type="text" value={refKey} onChange={(e) => setRefKey(e.target.value)} />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Meter</span>
                  <input
                    type="text"
                    value={refTimeSig}
                    onChange={(e) => setRefTimeSig(e.target.value)}
                  />
                </label>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Slice Sec</span>
                  <input
                    type="number"
                    value={sampleSec}
                    onChange={(e) => setSampleSec(Number(e.target.value) || 50)}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Analysis Temp</span>
                  <input
                    type="number"
                    step={0.1}
                    min={0}
                    max={1}
                    value={temp}
                    onChange={(e) => setTemp(Number(e.target.value))}
                  />
                </label>
              </div>

              <label className="flex flex-wrap items-center gap-2">
                <input
                  type="checkbox"
                  checked={autoSegment}
                  onChange={(e) => setAutoSegment(e.target.checked)}
                />
                <span>Auto-segment reference</span>
                <input
                  type="checkbox"
                  checked={multiSample}
                  onChange={(e) => setMultiSample(e.target.checked)}
                  className="ml-2"
                />
                <span>Multi-sample</span>
                {multiSample && (
                  <input
                    type="number"
                    min={1}
                    max={6}
                    value={sampleCount}
                    onChange={(e) => setSampleCount(Number(e.target.value) || 3)}
                    className="!w-14"
                    aria-label="Number of slices"
                  />
                )}
              </label>

              <div className="grid grid-cols-3 gap-2">
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] text-ink-muted">
                    Reverb {Math.round((settings.reverb_wet ?? 0.26) * 100)}%
                  </span>
                  <input
                    type="range"
                    min={0}
                    max={0.8}
                    step={0.02}
                    value={settings.reverb_wet ?? 0.26}
                    onChange={(e) =>
                      setSettings((p) => ({ ...p, reverb_wet: Number(e.target.value) }))
                    }
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] text-ink-muted">
                    Room {Math.round((settings.room_size ?? 0.52) * 100)}%
                  </span>
                  <input
                    type="range"
                    min={0.1}
                    max={0.95}
                    step={0.02}
                    value={settings.room_size ?? 0.52}
                    onChange={(e) =>
                      setSettings((p) => ({ ...p, room_size: Number(e.target.value) }))
                    }
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] text-ink-muted">
                    Warmth {(settings.warmth_db ?? -3).toFixed(1)}dB
                  </span>
                  <input
                    type="range"
                    min={-8}
                    max={4}
                    step={0.5}
                    value={settings.warmth_db ?? -3}
                    onChange={(e) =>
                      setSettings((p) => ({ ...p, warmth_db: Number(e.target.value) }))
                    }
                  />
                </label>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Humanizer Seed</span>
                  <input
                    type="number"
                    value={settings.seed ?? 42}
                    onChange={(e) => setSettings((p) => ({ ...p, seed: Number(e.target.value) || 42 }))}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Queue Start Sec</span>
                  <input
                    type="number"
                    min={0}
                    value={startSec}
                    onChange={(e) => setStartSec(Number(e.target.value) || 0)}
                  />
                </label>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">Queue Run At</span>
                  <input
                    type="datetime-local"
                    value={queueRunAt}
                    onChange={(e) => setQueueRunAt(e.target.value)}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">YT Publish At</span>
                  <input
                    type="datetime-local"
                    value={queuePublishAt}
                    onChange={(e) => setQueuePublishAt(e.target.value)}
                  />
                </label>
              </div>
            </div>
          </details>
        </div>

        {/* RIGHT COLUMN: Live Blueprint & Audition/Reroll */}
        <Card className="p-4 flex flex-col gap-3 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <SegmentedControl
              ariaLabel="Album output view"
              value={rightTab}
              onChange={setRightTab}
              layoutId="album-right-tab"
              options={[
                { id: 'blueprint', label: 'Blueprint', badge: plan?.tracks?.length || 0 },
                { id: 'audition', label: 'Audition & Reroll', badge: auditionProject?.tracks?.length || 0 },
              ]}
            />
            <StepStatusPill status={ops.step_d?.state === 'running' ? ops.step_d : ops.step_c} />
          </div>

          <StepProgress status={ops.step_c} />
          <StepProgress status={ops.step_d} />

          {rightTab === 'blueprint' ? (
            !plan ? (
              <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-border-strong bg-surface-2 px-6 py-14 text-center">
                <Disc3 size={24} className="text-ink-muted" />
                <div className="text-sm font-semibold">No blueprint yet</div>
                <p className="m-0 max-w-sm text-xs text-ink-muted">
                  Fill Source &amp; Direction on the left, then click <strong>1. Generate Blueprint</strong> to preview and tweak every track before synthesizing.
                </p>
              </div>
            ) : (
              <div className="flex flex-col gap-2">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-2 px-3 py-2 text-xs">
                  <div>
                    <strong className="text-ink">{plan.album_title}</strong>{' '}
                    <span className="text-ink-muted">· {plan.genre_summary}</span>
                  </div>
                  <Badge variant="info" label={`${plan.tracks.length} tracks`} />
                </div>

                {plan.tracks.map((tr, i) => (
                  <div
                    key={i}
                    className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2/60 p-2.5 text-xs"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="w-6 shrink-0 text-center font-bold text-ink-muted tabular-nums">
                        {(plan.start_track_number || 1) + i}
                      </span>
                      <input
                        type="text"
                        value={tr.title}
                        aria-label={`Track ${i + 1} title`}
                        onChange={(e) => updateTrack(i, { title: e.target.value })}
                        className="flex-1 min-w-[160px] !py-1 font-semibold"
                      />
                      <input
                        type="number"
                        value={tr.bpm}
                        aria-label={`Track ${i + 1} BPM`}
                        onChange={(e) => updateTrack(i, { bpm: Number(e.target.value) || 84 })}
                        className="!w-16 !py-1"
                      />
                      <input
                        type="text"
                        value={tr.keyscale}
                        aria-label={`Track ${i + 1} key`}
                        onChange={(e) => updateTrack(i, { keyscale: e.target.value })}
                        className="!w-24 !py-1"
                      />
                      <button
                        type="button"
                        aria-label={`Remove track ${i + 1}`}
                        onClick={() =>
                          setPlan((prev) =>
                            prev ? { ...prev, tracks: prev.tracks.filter((_, j) => j !== i) } : prev,
                          )
                        }
                        className="cursor-pointer rounded p-1 text-ink-muted hover:text-err"
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                    <details className="text-[11.5px] text-ink-muted">
                      <summary className="cursor-pointer font-medium">
                        Prompt &amp; Sections ({tr.segments?.length || 0}) · {tr.duration_sec}s
                      </summary>
                      <div className="mt-2 flex flex-col gap-2">
                        <textarea
                          rows={2}
                          value={tr.caption}
                          onChange={(e) => updateTrack(i, { caption: e.target.value })}
                        />
                        {(tr.segments || []).map((seg, sIdx) => (
                          <div key={sIdx} className="flex items-center gap-1.5">
                            <input
                              type="text"
                              value={seg.label || ''}
                              placeholder="Section"
                              onChange={(e) => updateSegment(i, sIdx, { label: e.target.value })}
                              className="!w-28 !py-1"
                            />
                            <input
                              type="text"
                              value={seg.style}
                              onChange={(e) => updateSegment(i, sIdx, { style: e.target.value })}
                              className="flex-1 !py-1"
                            />
                            <input
                              type="number"
                              value={seg.duration_sec}
                              onChange={(e) =>
                                updateSegment(i, sIdx, { duration_sec: Number(e.target.value) || 30 })
                              }
                              className="!w-16 !py-1"
                            />
                          </div>
                        ))}
                        <div>
                          <Button
                            variant="ghost"
                            size="sm"
                            label="Add Section"
                            icon={<Plus size={11} />}
                            onClick={() =>
                              updateTrack(i, {
                                segments: [
                                  ...(tr.segments || []),
                                  { label: 'Bridge', style: tr.caption.slice(0, 60), duration_sec: 30 },
                                ],
                              })
                            }
                          />
                        </div>
                      </div>
                    </details>
                  </div>
                ))}
              </div>
            )
          ) : (
            <div className="flex flex-col gap-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <select
                  aria-label="Select album to audition"
                  value={auditionProject?.slug || ''}
                  onChange={(e) => setAuditionSlug(e.target.value)}
                  className="!w-64"
                >
                  {topProjects.length === 0 && <option value="">No albums yet</option>}
                  {topProjects.map((p) => (
                    <option key={p.slug} value={p.slug}>
                      {p.name} ({p.tracks?.length || 0} tracks)
                    </option>
                  ))}
                </select>
                {auditionProject && (
                  <Button
                    variant="secondary"
                    size="sm"
                    label={retryingFailed ? 'Retrying...' : 'Retry Failed'}
                    icon={<RefreshCw size={12} />}
                    isLoading={retryingFailed}
                    onClick={async () => {
                      setRetryingFailed(true);
                      try {
                        await api.retryFailedTracks(auditionProject.slug);
                        onNotify(`Retrying failed tracks in "${auditionProject.name}".`);
                      } catch (e) {
                        onNotify(e instanceof Error ? e.message : String(e), true);
                      } finally {
                        setRetryingFailed(false);
                      }
                    }}
                  />
                )}
              </div>

              {!auditionProject || (auditionProject.tracks?.length || 0) === 0 ? (
                <div className="rounded-lg border border-dashed border-border-strong bg-surface-2 px-6 py-12 text-center text-xs text-ink-muted">
                  Synthesize an album to audition generated tracks, inspect quality scores, and reroll or edit ABC notation.
                </div>
              ) : (
                <div className="flex flex-col gap-2">
                  {auditionProject.tracks.map((tr, idx) => {
                    const mTrack = auditionProject.manifest?.tracks?.[idx];
                    const abc = mTrack?.spec?.abc_notation || '';
                    return (
                      <div
                        key={tr.filename}
                        className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2/60 p-3 text-xs"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-2 min-w-0">
                            <span className="font-bold text-ink truncate">
                              {tr.index}. {tr.clean_title}
                            </span>
                            {mTrack?.quality?.score !== undefined && (
                              <Badge
                                variant={mTrack.quality.score >= 70 ? 'success' : 'warning'}
                                label={`DSP ${Math.round(mTrack.quality.score)}`}
                              />
                            )}
                          </div>
                          <div className="flex items-center gap-1.5 shrink-0">
                            {abc && (
                              <Button
                                variant="ghost"
                                size="sm"
                                label="Mix Stems"
                                icon={<Sliders size={11} />}
                                onClick={() =>
                                  onOpenInCoverWorkbench(
                                    { title: tr.clean_title, abc, mastering_preset: selectedPresetId },
                                    auditionProject.name,
                                    { slug: auditionProject.slug, filename: tr.filename },
                                  )
                                }
                              />
                            )}
                            <Button
                              variant="secondary"
                              size="sm"
                              label="Reroll"
                              icon={<RefreshCw size={11} />}
                              isLoading={rerollingFile === tr.filename}
                              onClick={() => void handleReroll(tr.filename, idx)}
                            />
                          </div>
                        </div>
                        <audio
                          controls
                          preload="none"
                          src={`/media/${encodeURIComponent(auditionProject.slug)}/tracks/${encodeURIComponent(tr.filename)}`}
                          className="h-8 w-full"
                        />
                        {abc && (
                          <details className="text-[11px] text-ink-muted">
                            <summary className="cursor-pointer font-semibold">Edit Track ABC 2.1</summary>
                            <div className="mt-2 flex flex-col gap-1.5">
                              <textarea
                                rows={6}
                                defaultValue={abc}
                                id={`abc-edit-${idx}`}
                                className="font-mono text-[11px]"
                              />
                              <div>
                                <Button
                                  variant="secondary"
                                  size="sm"
                                  label="Re-render Track from ABC"
                                  isLoading={updatingABCFile === tr.filename}
                                  onClick={async () => {
                                    const el = document.getElementById(`abc-edit-${idx}`) as HTMLTextAreaElement | null;
                                    if (!el) return;
                                    setUpdatingABCFile(tr.filename);
                                    try {
                                      await api.updateProjectTrackABC(auditionProject.slug, {
                                        filename: tr.filename,
                                        abc_notation: el.value,
                                        mastering_preset: selectedPresetId,
                                      });
                                      await onRefreshAll();
                                      onNotify(`Updated ABC for "${tr.clean_title}".`);
                                    } catch (e) {
                                      onNotify(e instanceof Error ? e.message : String(e), true);
                                    } finally {
                                      setUpdatingABCFile('');
                                    }
                                  }}
                                />
                              </div>
                            </div>
                          </details>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}
        </Card>
      </div>

      {/* Sticky Bottom Save & Continue Bar */}
      <div className="sticky bottom-14 z-10 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border-strong bg-surface/95 px-4 py-2.5 shadow-lg backdrop-blur">
        <div className="flex items-center gap-2 text-xs min-w-0">
          <span className="text-ink-muted">Active Album:</span>
          <strong className="truncate text-ink">
            {auditionProject?.name || albumName || 'Unsaved Blueprint'}
          </strong>
          {auditionProject && (
            <Badge variant="neutral" label={`${auditionProject.tracks?.length || 0} track(s)`} />
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            label="Open in Studio DAW"
            icon={<SlidersHorizontal size={12} />}
            isDisabled={!targetSlugForNext}
            onClick={() => targetSlugForNext && onOpenInDAW(targetSlugForNext)}
          />
          <Button
            variant="primary"
            size="sm"
            label="Save & Draft for YouTube"
            icon={<ArrowRight size={13} />}
            isDisabled={!targetSlugForNext}
            onClick={() => targetSlugForNext && onOpenYouTube(targetSlugForNext)}
          />
        </div>
      </div>

      {/* Genre DNA Explorer Side Sheet */}
      <SideSheet
        open={genreSheetOpen}
        onClose={() => setGenreSheetOpen(false)}
        title="Genre DNA Explorer & Fusion Helper"
        subtitle="100% local catalog — click any genre to apply directly to Direction."
      >
        {genreSheetOpen && (
        <div className="flex flex-col gap-3">
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div className="relative">
              <Search size={13} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-ink-muted" />
              <input
                type="search"
                placeholder="Search genres..."
                value={genreQuery}
                onChange={(e) => {
                  setGenreQuery(e.target.value);
                  void fetchGenres(genreCategory, e.target.value, selectedGenre, fuseGenre);
                }}
                className="!pl-8"
              />
            </div>
            <select
              value={genreCategory}
              onChange={(e) => {
                setGenreCategory(e.target.value);
                void fetchGenres(e.target.value, genreQuery, selectedGenre, fuseGenre);
              }}
            >
              <option value="">All Categories</option>
              {(genresData?.categories || []).map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </select>
          </div>
          <div className="flex items-center justify-between text-xs text-ink-muted">
            <span>{genresData?.total_unique ?? 0} total genres</span>
            {loadingGenres && <Spinner label="Loading genres" />}
          </div>
          <div className="flex flex-wrap gap-1.5 max-h-64 overflow-y-auto rounded-lg border border-border bg-surface-2 p-2.5">
            {(genresData?.genres || []).map((g) => (
              <button
                key={g}
                type="button"
                onClick={() => {
                  setSelectedGenre(g);
                  void fetchGenres(genreCategory, genreQuery, g, fuseGenre);
                }}
                className={`cursor-pointer rounded-full border px-2.5 py-1 text-xs font-medium ${
                  selectedGenre === g
                    ? 'border-accent bg-accent text-accent-fg'
                    : 'border-border bg-surface hover:bg-surface-3'
                }`}
              >
                {g}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              placeholder="Optional fuse with (e.g. Ambient Rain)"
              value={fuseGenre}
              onChange={(e) => setFuseGenre(e.target.value)}
              className="flex-1"
            />
            <Button
              variant="primary"
              size="sm"
              label="Apply to Planner"
              isDisabled={!selectedGenre}
              onClick={() => {
                const combo = fuseGenre.trim() ? `${selectedGenre} × ${fuseGenre.trim()}` : selectedGenre;
                setGenreFusion(combo);
                if (genresData?.sample_caption) setCompletePrompt(genresData.sample_caption);
                setGenreSheetOpen(false);
                onNotify(`Applied genre "${combo}".`);
              }}
            />
          </div>
          {genresData?.sample_caption && (
            <div className="rounded-lg border border-border bg-surface-2 p-3 text-xs text-ink-muted">
              <div className="font-semibold text-ink mb-1">Sample Direction</div>
              {genresData.sample_caption}
            </div>
          )}
        </div>
        )}
      </SideSheet>
    </div>
  );
});
