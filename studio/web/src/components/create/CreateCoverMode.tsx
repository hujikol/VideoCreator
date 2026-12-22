import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  ClipboardCopy,
  ClipboardPaste,
  Download,
  FileAudio,
  FolderOpen,
  FolderPlus,
  History,
  Lock,
  Music2,
  RefreshCw,
  Save,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Upload,
  Volume2,
  Wand2,
  Youtube,
  Zap,
} from 'lucide-react';
import { api } from '../../api';
import { buildExternalAITemplate } from '../../utils/aiVoiceTemplate';
import { Badge, Button, Card, SegmentedControl, SideSheet } from '../ui';
import { Spinner, StepProgress, StepStatusPill } from '../ProgressUI';
import type {
  ABCCompositionResult,
  OperationStatus,
  PresetOption,
  ProjectState,
  SavedABCScore,
  SynthHumanizeConfig,
  SynthJobState,
  SynthSampleABC,
  SynthSoundEntry,
  SynthStatus,
  SynthTrackState,
} from '../../types';

const MOOD_CHIPS = [
  'Rainy Noir Jazz',
  'Cozy Café Rhodes',
  'Melancholic Minor Ambient',
  'Dreamy Late-Night Lounge',
  'Lo-Fi Tape Warmth',
];

const INSTRUMENT_CHIPS = [
  'Rhodes EP',
  'Grand Piano',
  'Upright Bass',
  'Jazz Guitar',
  'Tenor Sax',
  'Jazz Drums (Brush Kit)',
  'String Ensemble',
  'Flute',
  'Vibraphone',
];

const ARRANGEMENT_STYLES = [
  'Jazz Trio / Quintet',
  'Solo Piano Ballad',
  'Lo-Fi Chillhop Beat',
  'Ambient Chamber Strings',
  'Bossa Nova Acoustic',
  'Cinematic Atmospheric',
];

const RICHNESS_OPTIONS: { id: 'intimate' | 'rich' | 'lush'; label: string }[] = [
  { id: 'intimate', label: 'Intimate' },
  { id: 'rich', label: 'Rich' },
  { id: 'lush', label: 'Lush' },
];

const SLIDER_COMMIT_KEYS = new Set([
  'ArrowLeft',
  'ArrowRight',
  'ArrowUp',
  'ArrowDown',
  'Home',
  'End',
  'PageUp',
  'PageDown',
]);

function downloadABCFile(title: string, abc: string) {
  const safe =
    (title || 'score').toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_|_$/g, '') || 'score';
  const blob = new Blob([abc], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `${safe}.abc`;
  a.click();
  URL.revokeObjectURL(url);
}

export const CreateCoverMode = React.memo(function CreateCoverMode({
  ops,
  presets,
  projects,
  synth,
  handoff,
  onClearHandoff,
  onNotify,
  onRefreshAll,
  onOpenInDAW,
  onOpenYouTube,
}: {
  ops: Record<string, OperationStatus>;
  presets: PresetOption[];
  projects: ProjectState[];
  synth?: SynthStatus | null;
  handoff: {
    nonce: number;
    score: Partial<SavedABCScore> & { abc: string };
    albumName?: string;
    syncTarget?: { slug: string; filename: string } | null;
  } | null;
  onClearHandoff: () => void;
  onNotify: (msg: string, isErr?: boolean) => void;
  onRefreshAll: () => Promise<void>;
  onOpenInDAW: (slug: string) => void;
  onOpenYouTube: (slug: string) => void;
}) {
  // Step 1: Start Source (with Clip Start/Duration & Solo 1-Instrument mode)
  const [startFrom, setStartFrom] = useState<'youtube' | 'file' | 'prompt' | 'demo'>('youtube');
  const [transcribeMode, setTranscribeMode] = useState<'accurate' | 'fast' | 'solo'>('accurate');
  const [ytUrl, setYtUrl] = useState('');
  const [filePath, setFilePath] = useState('');
  const [uploadedName, setUploadedName] = useState('');
  const [promptInput, setPromptInput] = useState('');
  const [sessionTitle, setSessionTitle] = useState('Untitled Arrangement');
  const [masterPreset, setMasterPreset] = useState('jazz_club');
  const [clipStartSec, setClipStartSec] = useState(0);
  const [clipDurSec, setClipDurSec] = useState(0);
  const [forceRecompute, setForceRecompute] = useState(false);
  const [samples, setSamples] = useState<SynthSampleABC[]>([]);
  const [selectedSampleId, setSelectedSampleId] = useState('');
  const [sounds, setSounds] = useState<SynthSoundEntry[]>([]);

  // Step 2: Re-Arrange & Instruments (Direct Prompt | Guided Builder + Key/BPM/Meter + Min Duration + Melody Lock)
  const [rearrangeMode, setRearrangeMode] = useState<'direct' | 'guided'>('direct');
  const [directPrompt, setDirectPrompt] = useState('');
  const [preserveMelody, setPreserveMelody] = useState(true);
  const [moodAlteration, setMoodAlteration] = useState('');
  const [arrangementStyle, setArrangementStyle] = useState(ARRANGEMENT_STYLES[0]);
  const [richness, setRichness] = useState<'intimate' | 'rich' | 'lush'>('rich');
  const [selectedInstruments, setSelectedInstruments] = useState<string[]>([
    'Rhodes EP',
    'Upright Bass',
    'Jazz Drums (Brush Kit)',
  ]);
  const [customInstruments, setCustomInstruments] = useState('');
  const [customInstr, setCustomInstr] = useState('');
  const [targetKey, setTargetKey] = useState('');
  const [targetBPM, setTargetBPM] = useState('');
  const [timeSig, setTimeSig] = useState('');
  const [rearrangeMinDur, setRearrangeMinDur] = useState(0);

  // Version-synced state (Original vs Re-Arranged kept completely separate!)
  const [originalComp, setOriginalComp] = useState<ABCCompositionResult | null>(null);
  const [originalJob, setOriginalJob] = useState<SynthJobState | null>(null);
  const [originalAbc, setOriginalAbc] = useState('');
  const [rearrangedComp, setRearrangedComp] = useState<ABCCompositionResult | null>(null);
  const [rearrangedJob, setRearrangedJob] = useState<SynthJobState | null>(null);
  const [rearrangedAbc, setRearrangedAbc] = useState('');
  const [activeAB, setActiveAB] = useState<'source' | 'original' | 'rearranged'>('original');
  const [refinePrompt, setRefinePrompt] = useState('');

  // Optimistic slider drafts for smooth drag without stuttering mid-drag
  const [draftMix, setDraftMix] = useState<Record<number, { gain_db?: number; pan?: number }>>({});
  const [reverbWet, setReverbWet] = useState(0.26);
  const [roomSize, setRoomSize] = useState(0.52);
  const [warmthDB, setWarmthDB] = useState(-3.0);

  // Standalone Side Sheets: Past Draft Sessions & Saved ABC Library
  const [draftsOpen, setDraftsOpen] = useState(false);
  const [pastJobs, setPastJobs] = useState<SynthJobState[]>([]);
  const [loadingJobs, setLoadingJobs] = useState(false);
  const [resumingJobId, setResumingJobId] = useState('');

  const [libraryOpen, setLibraryOpen] = useState(false);
  const [scoreLibSlug, setScoreLibSlug] = useState('');
  const [projectScores, setProjectScores] = useState<SavedABCScore[]>([]);
  const [newFolderName, setNewFolderName] = useState('');
  const [creatingFolder, setCreatingFolder] = useState(false);
  const [loadingScores, setLoadingScores] = useState(false);

  // Save target
  const [saveAlbumName, setSaveAlbumName] = useState('');
  const [syncTarget, setSyncTarget] = useState<{ slug: string; filename: string } | null>(null);
  const [loadedScoreId, setLoadedScoreId] = useState('');

  // Busy flags
  const [uploading, setUploading] = useState(false);
  const [transcribing, setTranscribing] = useState(false);
  const [generatingPrompt, setGeneratingPrompt] = useState(false);
  const [rearranging, setRearranging] = useState(false);
  const [renderingABC, setRenderingABC] = useState(false);
  const [refining, setRefining] = useState(false);
  const [remixing, setRemixing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [trackBusyId, setTrackBusyId] = useState<number | null>(null);
  const [trackStatusLabel, setTrackStatusLabel] = useState('');

  const audioRef = useRef<HTMLAudioElement | null>(null);
  const resumeTimeRef = useRef<{ time: number; play: boolean } | null>(null);
  const masteringDirtyRef = useRef(false);

  const topProjects = useMemo(() => projects.filter((p) => !p.parent_project_slug), [projects]);
  const sfzSounds = useMemo(() => sounds.filter((s) => s.engine === 'sfizz'), [sounds]);
  const sf2Sounds = useMemo(() => sounds.filter((s) => s.engine !== 'sfizz'), [sounds]);
  const soundSelectOptions = useMemo(
    () => (
      <>
        {sfzSounds.length > 0 && (
          <optgroup label="★ Hero SFZ Instruments (sfizz)">
            {sfzSounds.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </optgroup>
        )}
        {sf2Sounds.length > 0 && (
          <optgroup label="● FluidSynth GM SoundFonts">
            {sf2Sounds.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </optgroup>
        )}
      </>
    ),
    [sfzSounds, sf2Sounds],
  );

  const isRearrangedTab = activeAB === 'rearranged' && Boolean(rearrangedJob || rearrangedAbc);
  const activeJob = isRearrangedTab ? rearrangedJob : originalJob || rearrangedJob;
  const activeComp = isRearrangedTab ? rearrangedComp : originalComp || rearrangedComp;
  const activeAbc = isRearrangedTab ? rearrangedAbc : originalAbc;
  const setActiveAbc = (val: string) => {
    if (isRearrangedTab) setRearrangedAbc(val);
    else setOriginalAbc(val);
  };
  const sourceAudioUrl = originalJob?.source_audio_url || '';

  const currentAudioUrl = useMemo(() => {
    if (activeAB === 'source' && sourceAudioUrl) return sourceAudioUrl;
    if (activeAB === 'rearranged' && rearrangedJob?.audio_url) return rearrangedJob.audio_url;
    return originalJob?.audio_url || rearrangedJob?.audio_url || '';
  }, [activeAB, sourceAudioUrl, originalJob?.audio_url, rearrangedJob?.audio_url]);

  // Sync mastering sliders to whichever version tab is active
  useEffect(() => {
    if (!activeJob?.mastering) return;
    masteringDirtyRef.current = false;
    setReverbWet(activeJob.mastering.reverb_wet ?? 0.26);
    setRoomSize(activeJob.mastering.room_size ?? 0.52);
    setWarmthDB(activeJob.mastering.warmth_db ?? -3.0);
    if (activeJob.mastering.preset) setMasterPreset(activeJob.mastering.preset);
  }, [activeJob?.job_id, activeAB]);

  useEffect(() => {
    api.listSynthSamples().then((r) => setSamples(r.samples || [])).catch(() => {});
    api.listSynthSounds().then((r) => setSounds(r.sounds || [])).catch(() => {});
  }, [synth?.state]);

  const loadScoresForSlug = useCallback(async (slug: string) => {
    if (!slug) {
      setProjectScores([]);
      return;
    }
    setLoadingScores(true);
    try {
      const r = await api.listProjectABCScores(slug);
      setProjectScores(r.scores || []);
    } catch {
      setProjectScores([]);
    } finally {
      setLoadingScores(false);
    }
  }, []);

  useEffect(() => {
    if (libraryOpen && !scoreLibSlug && topProjects[0]?.slug) {
      setScoreLibSlug(topProjects[0].slug);
    }
  }, [libraryOpen, scoreLibSlug, topProjects]);

  useEffect(() => {
    if (libraryOpen && scoreLibSlug) {
      void loadScoresForSlug(scoreLibSlug);
    }
  }, [libraryOpen, scoreLibSlug, loadScoresForSlug]);

  const loadPastDrafts = useCallback(async () => {
    setLoadingJobs(true);
    try {
      const res = await api.listSynthJobs(30);
      setPastJobs(res.jobs || []);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setLoadingJobs(false);
    }
  }, [onNotify]);

  useEffect(() => {
    if (draftsOpen) void loadPastDrafts();
  }, [draftsOpen, loadPastDrafts]);

  // Receive handoff from CreateAlbumMode
  useEffect(() => {
    if (!handoff) return;
    setOriginalAbc(handoff.score.abc);
    if (handoff.score.title) setSessionTitle(handoff.score.title);
    if (handoff.score.mastering_preset) setMasterPreset(handoff.score.mastering_preset);
    if (handoff.albumName) setSaveAlbumName(handoff.albumName);
    setSyncTarget(handoff.syncTarget || null);
    setStartFrom('demo');
    setActiveAB('original');
    onNotify(`Loaded "${handoff.score.title || 'track'}" into Cover / Single Workbench.`);
    onClearHandoff();
  }, [handoff, onClearHandoff, onNotify]);

  // Restore position & playing state on A/B or remix switch
  useEffect(() => {
    const el = audioRef.current;
    const pending = resumeTimeRef.current;
    if (!el || !pending) return;
    const apply = () => {
      try {
        el.currentTime = Math.min(pending.time, el.duration || pending.time);
      } catch {
        // ignore seek before metadata
      }
      if (pending.play) void el.play().catch(() => {});
      resumeTimeRef.current = null;
    };
    if (el.readyState >= 1) apply();
    else {
      el.addEventListener('loadedmetadata', apply, { once: true });
      return () => el.removeEventListener('loadedmetadata', apply);
    }
  }, [currentAudioUrl]);

  const switchAB = useCallback((next: 'source' | 'original' | 'rearranged') => {
    const el = audioRef.current;
    if (el) {
      resumeTimeRef.current = { time: el.currentTime || 0, play: !el.paused };
    }
    masteringDirtyRef.current = false;
    setDraftMix({});
    setActiveAB(next);
  }, []);

  const toggleInstrument = (inst: string) => {
    setSelectedInstruments((prev) =>
      prev.includes(inst) ? prev.filter((x) => x !== inst) : [...prev, inst],
    );
  };

  const allTargetInstruments = () => {
    const extra = customInstruments
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    return Array.from(new Set([...selectedInstruments, ...extra]));
  };

  const handleUpload = async (file: File) => {
    setUploading(true);
    try {
      const up = await api.uploadReference(file);
      setFilePath(up.file_path);
      setUploadedName(up.filename);
      if (sessionTitle === 'Untitled Arrangement') {
        setSessionTitle(up.filename.replace(/\.[^.]+$/, ''));
      }
      onNotify(`Uploaded "${up.filename}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setUploading(false);
    }
  };

  const handleTranscribe = async () => {
    if (startFrom === 'youtube' && !ytUrl.trim()) {
      onNotify('Paste a YouTube song URL first.', true);
      return;
    }
    if (startFrom === 'file' && !filePath) {
      onNotify('Upload a local audio or video file first.', true);
      return;
    }
    setTranscribing(true);
    setSyncTarget(null);
    try {
      const res = await api.transcribeAudioToABC({
        source_type: startFrom === 'file' ? 'file' : 'youtube',
        youtube_url: startFrom === 'youtube' ? ytUrl.trim() : undefined,
        file_path: startFrom === 'file' ? filePath : undefined,
        mode: transcribeMode,
        title: sessionTitle.trim() || undefined,
        custom_prompt: customInstr.trim() || undefined,
        start_sec: clipStartSec || undefined,
        duration_sec: clipDurSec || undefined,
        preset: masterPreset,
        force_recompute: forceRecompute || undefined,
      });
      setOriginalComp(res.composition);
      if (res.job) setOriginalJob(res.job);
      setOriginalAbc(res.composition.abc);
      setSessionTitle(res.composition.title || sessionTitle);
      setRearrangedJob(null);
      setRearrangedComp(null);
      setRearrangedAbc('');
      setActiveAB('original');
      onNotify(
        `Transcribed "${res.composition.title}" (${res.composition.detected_bpm} BPM, ${res.composition.detected_key}).`,
      );
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setTranscribing(false);
    }
  };

  const handleGeneratePrompt = async () => {
    if (!promptInput.trim()) {
      onNotify('Write a prompt describing the track first.', true);
      return;
    }
    setGeneratingPrompt(true);
    setSyncTarget(null);
    try {
      const res = await api.generateABCFromPrompt({
        prompt: promptInput.trim(),
        title: sessionTitle.trim() || undefined,
        arrangement_style: arrangementStyle,
        richness,
        target_instruments: allTargetInstruments(),
        target_key: targetKey.trim() || undefined,
        target_bpm: Number(targetBPM) || undefined,
        time_signature: timeSig.trim() || undefined,
        mastering_preset: masterPreset,
        min_duration_sec: rearrangeMinDur || undefined,
      });
      setOriginalComp(res.composition);
      if (res.job) setOriginalJob(res.job);
      setOriginalAbc(res.composition.abc);
      setSessionTitle(res.composition.title || sessionTitle);
      setActiveAB('original');
      onNotify(`Generated & rendered "${res.composition.title}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setGeneratingPrompt(false);
    }
  };

  const renderABCToTarget = async (abc: string, targetTab: 'original' | 'rearranged') => {
    if (!abc.trim()) {
      onNotify('Paste or load ABC 2.1 notation first.', true);
      return;
    }
    setRenderingABC(true);
    try {
      const res = await api.createSynthJob({
        abc,
        title: sessionTitle.trim() || 'Scratchpad Session',
        preset: masterPreset,
        reverb_wet: reverbWet,
        room_size: roomSize,
        warmth_db: warmthDB,
        min_duration_sec: rearrangeMinDur || undefined,
      });
      if (targetTab === 'rearranged') {
        setRearrangedJob(res.job);
        setRearrangedAbc(abc);
        setActiveAB('rearranged');
      } else {
        setOriginalJob(res.job);
        setOriginalAbc(abc);
        setActiveAB('original');
      }
      onNotify(`Rendered "${res.job.title}" (${res.job.duration_sec.toFixed(1)}s).`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRenderingABC(false);
    }
  };

  const handleRearrange = async () => {
    const sourceForRearrange = originalAbc.trim() || activeAbc.trim();
    if (!sourceForRearrange) {
      onNotify('Transcribe, generate, or load ABC notation first.', true);
      return;
    }
    if (rearrangeMode === 'direct' && !directPrompt.trim()) {
      onNotify('Enter a custom re-arrangement prompt first.', true);
      return;
    }
    setRearranging(true);
    try {
      const res = await api.rearrangeSongABC({
        source_abc: sourceForRearrange,
        title: sessionTitle.trim() || undefined,
        direct_prompt: rearrangeMode === 'direct' ? directPrompt.trim() : undefined,
        preserve_melody: preserveMelody,
        mood_alteration:
          rearrangeMode === 'guided'
            ? moodAlteration.trim() || 'Warm intimate ambient jazz'
            : undefined,
        target_instruments: rearrangeMode === 'guided' ? allTargetInstruments() : undefined,
        arrangement_style: rearrangeMode === 'guided' ? arrangementStyle : undefined,
        richness: rearrangeMode === 'guided' ? richness : undefined,
        custom_instructions:
          rearrangeMode === 'guided' ? customInstr.trim() || undefined : undefined,
        target_key: targetKey.trim() || undefined,
        target_bpm: Number(targetBPM) || undefined,
        time_signature: timeSig.trim() || undefined,
        mastering_preset: masterPreset,
        min_duration_sec: rearrangeMinDur || undefined,
      });
      // Never overwrite originalAbc/originalJob — keep both versions independently editable!
      setRearrangedComp(res.composition);
      if (res.job) setRearrangedJob(res.job);
      setRearrangedAbc(res.composition.abc);
      setActiveAB('rearranged');
      onNotify(`Re-arranged & rendered "${res.composition.title}". Original tab kept intact.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRearranging(false);
    }
  };

  const handleCopyExternalTemplate = async () => {
    const text = buildExternalAITemplate({
      sounds,
      comp: activeComp,
      job: activeJob,
      abc: activeAbc || originalAbc,
      preset: masterPreset,
    });
    try {
      await navigator.clipboard.writeText(text);
      onNotify('Copied External AI Voice & ABC 2.1 Template to clipboard.');
    } catch {
      onNotify('Clipboard unavailable — please allow clipboard permission.', true);
    }
  };

  const handlePasteAndRender = async () => {
    try {
      const clip = (await navigator.clipboard.readText()).trim();
      if (!clip) {
        onNotify('Clipboard is empty.', true);
        return;
      }
      const targetTab = isRearrangedTab ? 'rearranged' : 'original';
      setActiveAbc(clip);
      await renderABCToTarget(clip, targetTab);
    } catch {
      onNotify('Could not read clipboard — paste manually into the editor.', true);
    }
  };

  const handleRemix = async (
    presetId = masterPreset,
    rw = reverbWet,
    rs = roomSize,
    wb = warmthDB,
  ) => {
    if (!activeJob) return;
    const cur = activeJob.mastering;
    if (
      !masteringDirtyRef.current &&
      cur &&
      cur.preset === presetId &&
      Math.abs((cur.reverb_wet ?? 0.26) - rw) < 1e-4 &&
      Math.abs((cur.room_size ?? 0.52) - rs) < 1e-4 &&
      Math.abs((cur.warmth_db ?? -3.0) - wb) < 1e-4
    ) {
      return;
    }
    masteringDirtyRef.current = false;
    const el = audioRef.current;
    if (el) resumeTimeRef.current = { time: el.currentTime || 0, play: !el.paused };
    setRemixing(true);
    try {
      const updated = await api.remixSynthJob(
        activeJob.job_id,
        { preset: presetId, reverb_wet: rw, room_size: rs, warmth_db: wb },
        syncTarget || undefined,
      );
      if (isRearrangedTab) setRearrangedJob(updated);
      else setOriginalJob(updated);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRemixing(false);
    }
  };

  const handlePatchTrack = async (
    tr: SynthTrackState,
    patch: Parameters<typeof api.patchSynthTrack>[2],
    statusLabel = 'Updating mix...',
  ) => {
    if (!activeJob) return;
    const el = audioRef.current;
    if (el) resumeTimeRef.current = { time: el.currentTime || 0, play: !el.paused };
    setTrackBusyId(tr.track_id);
    setTrackStatusLabel(statusLabel);
    try {
      const updated = await api.patchSynthTrack(
        activeJob.job_id,
        tr.track_id,
        patch,
        syncTarget || undefined,
      );
      if (isRearrangedTab) setRearrangedJob(updated);
      else setOriginalJob(updated);
      setDraftMix((prev) => {
        const next = { ...prev };
        delete next[tr.track_id];
        return next;
      });
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setTrackBusyId(null);
      setTrackStatusLabel('');
    }
  };

  const handleResumeJob = async (jobId: string) => {
    setResumingJobId(jobId);
    try {
      const full = await api.getSynthJob(jobId);
      setOriginalJob(full);
      setOriginalAbc(full.abc || '');
      setOriginalComp(null);
      setRearrangedJob(null);
      setRearrangedAbc('');
      setRearrangedComp(null);
      setSessionTitle(full.title || 'Resumed Session');
      setMasterPreset(full.mastering?.preset || 'jazz_club');
      setActiveAB('original');
      setDraftsOpen(false);
      onNotify(`Resumed draft session "${full.title}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setResumingJobId('');
    }
  };

  const handleCreateProjectFolder = async () => {
    const clean = newFolderName.trim();
    if (!clean) {
      onNotify('Enter a new project folder name first.', true);
      return;
    }
    setCreatingFolder(true);
    try {
      const created = await api.createProjectFolder(clean);
      await onRefreshAll();
      setScoreLibSlug(created.slug);
      setSaveAlbumName(created.name);
      setNewFolderName('');
      setProjectScores([]);
      onNotify(`Created project folder "${created.name}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setCreatingFolder(false);
    }
  };

  const handleSaveScore = async (albumOverride?: string) => {
    const abcToSave = activeAbc.trim();
    if (!abcToSave) {
      onNotify('No ABC score to save yet.', true);
      return;
    }
    const targetAlbum =
      albumOverride ||
      topProjects.find((p) => p.slug === scoreLibSlug)?.name ||
      saveAlbumName.trim() ||
      sessionTitle.trim() ||
      'Untitled Single';
    setSaving(true);
    try {
      const res = await api.saveABCScore({
        id: loadedScoreId || undefined,
        album_name: targetAlbum,
        title: sessionTitle.trim() || 'Untitled Score',
        abc: abcToSave,
        arrangement_style: arrangementStyle,
        richness,
        instruments: allTargetInstruments(),
        mastering_preset: masterPreset,
        synth_job_id: activeJob?.job_id,
      });
      setLoadedScoreId(res.score.id);
      setScoreLibSlug(res.saved_slug);
      setProjectScores(res.scores || []);
      await onRefreshAll();
      onNotify(`Saved ABC score to "${targetAlbum}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setSaving(false);
    }
  };

  const handleSaveAndContinue = async (dest: 'youtube' | 'daw') => {
    if (!activeJob) {
      onNotify('Render audio first before saving to project.', true);
      return;
    }
    const targetAlbum = saveAlbumName.trim() || sessionTitle.trim() || 'Untitled Single';
    setSaving(true);
    try {
      const res = await api.saveSynthJobToProject(activeJob.job_id, {
        album_name: targetAlbum,
        track_title: sessionTitle.trim() || activeJob.title,
      });
      await onRefreshAll();
      onNotify(`Saved "${res.saved_file}" to "${targetAlbum}".`);
      if (dest === 'daw') onOpenInDAW(res.saved_slug);
      else onOpenYouTube(res.saved_slug);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setSaving(false);
    }
  };

  const patchHumanize = (tr: SynthTrackState, patch: Partial<SynthHumanizeConfig>) =>
    handlePatchTrack(
      tr,
      { humanize: { ...tr.humanize, ...patch } },
      `Re-rendering "${tr.name}" feel...`,
    );

  return (
    <div className="flex flex-col gap-3 pb-16">
      {/* Top Action Bar: Past Draft Sessions + Standalone Saved ABC Library */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            label="Past Draft Sessions"
            icon={<History size={13} />}
            onClick={() => setDraftsOpen(true)}
          />
          <Button
            variant="secondary"
            size="sm"
            label="Saved ABC Library"
            icon={<FolderOpen size={13} />}
            onClick={() => setLibraryOpen(true)}
          />
          {loadedScoreId && <Badge variant="success" label="Editing Saved Score" />}
        </div>
        <Button
          variant="ghost"
          size="sm"
          label="Copy AI Voice Template"
          icon={<ClipboardCopy size={13} />}
          onClick={() => void handleCopyExternalTemplate()}
        />
      </div>

      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[410px_minmax(0,1fr)]">
        {/* LEFT COLUMN: Compact 2-Step Form */}
        <div className="flex flex-col gap-3">
          {/* STEP 1: Start Source (with Clip Start/Duration & Solo 1-Instrument) */}
          <Card className="p-4 flex flex-col gap-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                1. Start Source
              </span>
              <StepStatusPill status={ops.yt_abc || ops.abc_generate} />
            </div>

            <div className="flex flex-wrap gap-1">
              {(
                [
                  { id: 'youtube', label: 'YouTube', icon: <Youtube size={11} /> },
                  { id: 'file', label: 'Audio File', icon: <FileAudio size={11} /> },
                  { id: 'prompt', label: 'Prompt', icon: <Sparkles size={11} /> },
                  { id: 'demo', label: 'Demo / ABC', icon: <Music2 size={11} /> },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  aria-pressed={startFrom === opt.id}
                  onClick={() => setStartFrom(opt.id)}
                  className={`inline-flex cursor-pointer items-center gap-1 rounded-md border px-2 py-1 text-[11.5px] font-semibold ${
                    startFrom === opt.id
                      ? 'border-accent bg-accent text-accent-fg'
                      : 'border-border bg-surface-2 text-ink-muted hover:text-ink'
                  }`}
                >
                  {opt.icon}
                  {opt.label}
                </button>
              ))}
            </div>

            {(startFrom === 'youtube' || startFrom === 'file') && (
              <>
                <div className="grid grid-cols-3 gap-1">
                  {(
                    [
                      { id: 'accurate', label: 'Accurate', sub: '4-Stem', icon: <Sparkles size={11} /> },
                      { id: 'fast', label: 'Fast', sub: '1-Pass', icon: <Zap size={11} /> },
                      { id: 'solo', label: 'Solo', sub: '1-Instr', icon: <Music2 size={11} /> },
                    ] as const
                  ).map((m) => (
                    <button
                      key={m.id}
                      type="button"
                      aria-pressed={transcribeMode === m.id}
                      onClick={() => setTranscribeMode(m.id)}
                      className={`flex cursor-pointer flex-col items-center rounded-md border px-1.5 py-1 text-[11px] font-semibold ${
                        transcribeMode === m.id
                          ? 'border-info bg-info-bg text-info'
                          : 'border-border bg-surface-2 text-ink-muted hover:text-ink'
                      }`}
                    >
                      <span className="inline-flex items-center gap-1">
                        {m.icon}
                        {m.label}
                      </span>
                      <span className="text-[10px] font-normal opacity-80">{m.sub}</span>
                    </button>
                  ))}
                </div>

                {startFrom === 'youtube' ? (
                  <input
                    type="url"
                    value={ytUrl}
                    onChange={(e) => setYtUrl(e.target.value)}
                    placeholder="https://www.youtube.com/watch?v=..."
                  />
                ) : (
                  <label className="flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed border-border-strong bg-surface-2 px-3 py-2.5 text-xs font-semibold hover:bg-surface-3">
                    {uploading ? <Spinner label="Uploading" /> : <Upload size={14} />}
                    <span className="truncate">{uploadedName || 'Drop or pick WAV, MP3, FLAC, M4A, MP4'}</span>
                    <input
                      type="file"
                      accept="audio/*,video/*"
                      className="sr-only"
                      onChange={(e) => {
                        const f = e.target.files?.[0];
                        e.target.value = '';
                        if (f) void handleUpload(f);
                      }}
                    />
                  </label>
                )}

                <div className="grid grid-cols-2 gap-2">
                  <label className="flex flex-col gap-1">
                    <span className="text-[11px] font-semibold text-ink-muted">Clip Start (s)</span>
                    <input
                      type="number"
                      min={0}
                      value={clipStartSec}
                      onChange={(e) => setClipStartSec(Math.max(0, Number(e.target.value) || 0))}
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-[11px] font-semibold text-ink-muted">Duration (0 = full)</span>
                    <input
                      type="number"
                      min={0}
                      value={clipDurSec}
                      onChange={(e) => setClipDurSec(Math.max(0, Number(e.target.value) || 0))}
                    />
                  </label>
                </div>

                <label className="inline-flex items-center gap-2 text-[11.5px] text-ink-muted">
                  <input
                    type="checkbox"
                    checked={forceRecompute}
                    onChange={(e) => setForceRecompute(e.target.checked)}
                  />
                  <span>Force recompute cache</span>
                </label>
              </>
            )}

            {startFrom === 'prompt' && (
              <textarea
                rows={3}
                value={promptInput}
                onChange={(e) => setPromptInput(e.target.value)}
                placeholder="Describe mood, tempo, groove, and instruments (e.g. cozy rainy Rhodes trio in D minor at 76 BPM)..."
              />
            )}

            {startFrom === 'demo' && (
              <select
                value={selectedSampleId}
                onChange={(e) => {
                  const id = e.target.value;
                  setSelectedSampleId(id);
                  const found = samples.find((s) => s.id === id);
                  if (found) {
                    setOriginalAbc(found.abc);
                    setSessionTitle(found.name);
                  }
                }}
              >
                <option value="">-- Select Built-In Demo ABC --</option>
                {samples.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            )}

            <div className="grid grid-cols-2 gap-2">
              <label className="flex flex-col gap-1">
                <span className="text-[11px] font-semibold text-ink-muted">Session Title</span>
                <input
                  type="text"
                  value={sessionTitle}
                  onChange={(e) => setSessionTitle(e.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-[11px] font-semibold text-ink-muted">Mastering Preset</span>
                <select value={masterPreset} onChange={(e) => setMasterPreset(e.target.value)}>
                  {presets.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.label}
                    </option>
                  ))}
                </select>
              </label>
            </div>

            {startFrom === 'youtube' || startFrom === 'file' ? (
              <Button
                variant="primary"
                label={transcribing ? 'Transcribing...' : 'Transcribe & Render'}
                icon={<Sparkles size={13} />}
                isLoading={transcribing}
                className="w-full"
                onClick={() => void handleTranscribe()}
              />
            ) : startFrom === 'prompt' ? (
              <Button
                variant="primary"
                label={generatingPrompt ? 'Generating ABC...' : 'Generate ABC & Render'}
                icon={<Wand2 size={13} />}
                isLoading={generatingPrompt}
                className="w-full"
                onClick={() => void handleGeneratePrompt()}
              />
            ) : (
              <Button
                variant="primary"
                label={renderingABC ? 'Rendering...' : 'Render ABC Audio'}
                icon={<Music2 size={13} />}
                isLoading={renderingABC}
                isDisabled={!originalAbc.trim()}
                className="w-full"
                onClick={() => void renderABCToTarget(originalAbc, 'original')}
              />
            )}
            <StepProgress status={ops.yt_abc || ops.abc_generate} />
          </Card>

          {/* STEP 2: Re-Arrange & Instruments (Direct Prompt | Guided + Key/BPM/Meter + Min Duration + Melody Lock) */}
          <Card className="p-4 flex flex-col gap-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                2. Re-Arrange &amp; Instruments
              </span>
              <StepStatusPill status={ops.yt_rearrange} />
            </div>

            <SegmentedControl
              ariaLabel="Re-arrangement input mode"
              value={rearrangeMode}
              onChange={setRearrangeMode}
              layoutId="rearrange-input-mode"
              options={[
                { id: 'direct', label: 'Direct Prompt' },
                { id: 'guided', label: 'Guided Builder' },
              ]}
            />

            {rearrangeMode === 'direct' ? (
              <label className="flex flex-col gap-1">
                <span className="text-[11px] font-semibold text-ink-muted">
                  Custom Re-Arrangement Prompt
                </span>
                <textarea
                  rows={4}
                  value={directPrompt}
                  onChange={(e) => setDirectPrompt(e.target.value)}
                  placeholder="Describe exactly how to re-arrange the loaded song (e.g. Keep the piano melody, add warm upright bass & soft brushed drums, re-harmonize with minor 9ths, slow nostalgic rainy mood)..."
                />
              </label>
            ) : (
              <>
                <label className="flex flex-col gap-1">
                  <span className="text-[11px] font-semibold text-ink-muted">New Mood / Atmosphere</span>
                  <input
                    type="text"
                    value={moodAlteration}
                    onChange={(e) => setMoodAlteration(e.target.value)}
                    placeholder="e.g. Rainy late-night café jazz..."
                  />
                  <div className="mt-0.5 flex flex-wrap gap-1">
                    {MOOD_CHIPS.map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => setMoodAlteration(m)}
                        className="cursor-pointer rounded-full border border-border bg-surface-2 px-2 py-0.5 text-[10.5px] text-ink-muted hover:text-ink"
                      >
                        {m}
                      </button>
                    ))}
                  </div>
                </label>

                <div className="grid grid-cols-[1fr_auto] items-end gap-2">
                  <label className="flex flex-col gap-1">
                    <span className="text-[11px] font-semibold text-ink-muted">Arrangement Style</span>
                    <select
                      value={arrangementStyle}
                      onChange={(e) => setArrangementStyle(e.target.value)}
                    >
                      {ARRANGEMENT_STYLES.map((st) => (
                        <option key={st} value={st}>
                          {st}
                        </option>
                      ))}
                    </select>
                  </label>
                  <div className="flex gap-1">
                    {RICHNESS_OPTIONS.map((opt) => (
                      <button
                        key={opt.id}
                        type="button"
                        onClick={() => setRichness(opt.id)}
                        className={`cursor-pointer rounded-md border px-2 py-1.5 text-[11px] font-semibold ${
                          richness === opt.id
                            ? 'border-accent bg-accent text-accent-fg'
                            : 'border-border bg-surface-2 text-ink-muted'
                        }`}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="flex flex-col gap-1.5">
                  <span className="text-[11px] font-semibold text-ink-muted">Target Instruments</span>
                  <div className="flex flex-wrap gap-1">
                    {INSTRUMENT_CHIPS.map((inst) => {
                      const active = selectedInstruments.includes(inst);
                      return (
                        <button
                          key={inst}
                          type="button"
                          onClick={() => toggleInstrument(inst)}
                          className={`cursor-pointer rounded-md border px-2 py-0.5 text-[11px] font-medium ${
                            active
                              ? 'border-accent bg-accent text-accent-fg'
                              : 'border-border bg-surface-2 text-ink hover:bg-surface-3'
                          }`}
                        >
                          {active ? '✓ ' : ''}
                          {inst}
                        </button>
                      );
                    })}
                  </div>
                  <input
                    type="text"
                    placeholder="Extra custom instruments (comma-separated)"
                    value={customInstruments}
                    onChange={(e) => setCustomInstruments(e.target.value)}
                  />
                  <input
                    type="text"
                    placeholder="Arrangement notes (e.g. walking bassline, bossa groove)"
                    value={customInstr}
                    onChange={(e) => setCustomInstr(e.target.value)}
                  />
                </div>
              </>
            )}

            {/* Shared Step 2 Overrides: Key / BPM / Meter + Min Duration + Strict Melody-Lock */}
            <div className="grid grid-cols-3 gap-2 border-t border-border pt-2.5">
              <label className="flex flex-col gap-1">
                <span className="text-[10.5px] font-semibold text-ink-muted">Key (opt)</span>
                <input
                  type="text"
                  placeholder="e.g. Dm"
                  value={targetKey}
                  onChange={(e) => setTargetKey(e.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-[10.5px] font-semibold text-ink-muted">BPM (opt)</span>
                <input
                  type="number"
                  placeholder="84"
                  value={targetBPM}
                  onChange={(e) => setTargetBPM(e.target.value)}
                />
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-[10.5px] font-semibold text-ink-muted">Meter (opt)</span>
                <input
                  type="text"
                  placeholder="4/4"
                  value={timeSig}
                  onChange={(e) => setTimeSig(e.target.value)}
                />
              </label>
            </div>

            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-semibold text-ink-muted">
                  Min Duration (s, 0 = natural)
                </span>
                <input
                  type="number"
                  min={0}
                  max={600}
                  value={rearrangeMinDur}
                  onChange={(e) =>
                    setRearrangeMinDur(Math.max(0, Math.min(600, Number(e.target.value) || 0)))
                  }
                  className="!w-16 !py-0.5 text-xs"
                />
              </div>
              <div className="flex flex-wrap gap-1">
                {[0, 60, 120, 180, 240].map((sec) => (
                  <button
                    key={sec}
                    type="button"
                    onClick={() => setRearrangeMinDur(sec)}
                    className={`cursor-pointer rounded-full border px-2 py-0.5 text-[10.5px] font-semibold ${
                      rearrangeMinDur === sec
                        ? 'border-accent bg-accent text-accent-fg'
                        : 'border-border bg-surface-2 text-ink-muted'
                    }`}
                  >
                    {sec === 0 ? 'Natural' : `${sec}s`}
                  </button>
                ))}
              </div>
            </div>

            <label className="inline-flex items-center gap-2 text-xs">
              <input
                type="checkbox"
                checked={preserveMelody}
                onChange={(e) => setPreserveMelody(e.target.checked)}
              />
              <Lock size={12} className="text-info shrink-0" />
              <span>Strict Melody-Lock (keep original melody &amp; harmony)</span>
            </label>

            <Button
              variant="secondary"
              label={rearranging ? 'Re-Arranging...' : 'Re-Arrange into New ABC & Render'}
              icon={<Wand2 size={13} />}
              isLoading={rearranging}
              isDisabled={!(originalAbc.trim() || activeAbc.trim())}
              className="w-full"
              onClick={() => void handleRearrange()}
            />
            <StepProgress status={ops.yt_rearrange} />
          </Card>
        </div>

        {/* RIGHT COLUMN: ONE UNIFIED VERSION-SYNCED STUDIO WINDOW */}
        <Card className="p-4 flex flex-col gap-3 min-w-0">
          {/* Header + Version Tab Switcher */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2 min-w-0">
              <strong className="text-sm truncate">{activeJob?.title || sessionTitle}</strong>
              {syncTarget && (
                <span className="inline-flex items-center gap-1">
                  <Badge variant="info" label={`Syncing: ${syncTarget.filename}`} />
                  <button
                    type="button"
                    onClick={() => setSyncTarget(null)}
                    className="cursor-pointer border-0 bg-transparent p-0 text-[11px] font-semibold text-ink-muted hover:text-err"
                  >
                    Unlink
                  </button>
                </span>
              )}
              {activeComp && (
                <>
                  <Badge variant="info" label={`${activeComp.detected_bpm} BPM`} />
                  <Badge variant="info" label={activeComp.detected_key} />
                  {activeComp.accuracy && (
                    <Badge
                      variant={activeComp.accuracy.overall_score >= 70 ? 'success' : 'warning'}
                      label={`Match ${activeComp.accuracy.overall_score.toFixed(0)}%`}
                    />
                  )}
                </>
              )}
              {(remixing || trackBusyId !== null) && (
                <Badge
                  variant="info"
                  icon={<Spinner label={trackStatusLabel || 'Remixing'} />}
                  label={trackStatusLabel || 'Remixing mix...'}
                />
              )}
            </div>
            {activeJob && (
              <div className="flex flex-wrap items-center gap-1">
                <Button
                  variant="ghost"
                  size="sm"
                  label="ABC"
                  icon={<Download size={11} />}
                  onClick={() => downloadABCFile(activeJob.title, activeAbc || activeJob.abc)}
                />
                <a
                  href={activeJob.audio_url}
                  download={`${activeJob.job_id}.wav`}
                  className="inline-flex h-7 items-center gap-1 rounded-md border border-border-strong bg-surface-2 px-2 text-xs font-semibold text-ink no-underline hover:bg-surface-3"
                >
                  <Download size={11} /> WAV
                </a>
                <a
                  href={`/api/synth/jobs/${encodeURIComponent(activeJob.job_id)}/export.zip`}
                  download={`${activeJob.job_id}.zip`}
                  className="inline-flex h-7 items-center gap-1 rounded-md border border-border-strong bg-surface-2 px-2 text-xs font-semibold text-ink no-underline hover:bg-surface-3"
                >
                  <Download size={11} /> ZIP
                </a>
              </div>
            )}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-2.5">
            <SegmentedControl
              ariaLabel="Version tab switcher"
              value={activeAB}
              onChange={switchAB}
              layoutId="cover-ab-switch"
              options={[
                ...(sourceAudioUrl ? [{ id: 'source' as const, label: '1. Source Audio' }] : []),
                {
                  id: 'original' as const,
                  label: originalJob?.source_mode === 'midi' ? '2. Transcribed MIDI' : '2. Original ABC',
                },
                ...(rearrangedJob || rearrangedAbc
                  ? [{ id: 'rearranged' as const, label: '3. Re-Arranged ABC' }]
                  : []),
              ]}
            />
            {activeJob && (
              <span className="text-[11.5px] text-ink-muted tabular-nums">
                {activeJob.tracks.length} voice(s) · {activeJob.duration_sec.toFixed(1)}s · 48 kHz
              </span>
            )}
          </div>

          {/* Persistent Audio Player (keeps playhead across tab switches & remix) */}
          {currentAudioUrl ? (
            <audio ref={audioRef} controls src={currentAudioUrl} className="h-10 w-full" />
          ) : (
            <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-border-strong bg-surface-2 px-6 py-10 text-center text-xs text-ink-muted">
              <Music2 size={24} />
              <div className="text-sm font-semibold text-ink">Ready to compose, transcribe, or resume</div>
              <span>
                Transcribe a song, generate from a prompt, paste ABC below, or open{' '}
                <strong>Past Draft Sessions</strong>.
              </span>
            </div>
          )}

          {/* Version-Synced Content (never hides ABC or mixer when switching tabs) */}
          {activeAB === 'source' ? (
            <div className="rounded-lg border border-border bg-surface-2 p-3 text-xs text-ink-muted">
              <div className="font-semibold text-ink mb-1">Original Source Audio Reference</div>
              <div>
                {originalComp?.chord_summary
                  ? `Chords: ${originalComp.chord_summary}`
                  : 'Switch to tab 2 (Transcribed MIDI / Original ABC) or tab 3 (Re-Arranged ABC) to mix voices, edit ABC 2.1, or refine with AI.'}
              </div>
            </div>
          ) : (
            <>
              {/* Accuracy Scorecard */}
              {activeComp?.accuracy && (
                <div className="grid grid-cols-3 gap-2 text-center text-xs">
                  <div className="rounded-lg border border-border bg-surface-2 py-1.5">
                    <div className="text-[10.5px] text-ink-muted">Audio Match</div>
                    <div className="font-bold tabular-nums">
                      {activeComp.accuracy.overall_score.toFixed(0)}%
                    </div>
                  </div>
                  <div className="rounded-lg border border-border bg-surface-2 py-1.5">
                    <div className="text-[10.5px] text-ink-muted">Pitch Chroma</div>
                    <div className="font-bold tabular-nums">
                      {activeComp.accuracy.chroma_similarity.toFixed(0)}%
                    </div>
                  </div>
                  <div className="rounded-lg border border-border bg-surface-2 py-1.5">
                    <div className="text-[10.5px] text-ink-muted">Rhythm Onset</div>
                    <div className="font-bold tabular-nums">
                      {activeComp.accuracy.onset_correlation.toFixed(0)}%
                    </div>
                  </div>
                </div>
              )}

              {/* Instant-Remix Mastering Strip */}
              {activeJob && (
                <div className="grid grid-cols-1 items-center gap-2 rounded-lg border border-border bg-surface-2 p-2.5 text-xs sm:grid-cols-4">
                  <select
                    aria-label="Instant remix preset"
                    value={masterPreset}
                    onChange={(e) => {
                      setMasterPreset(e.target.value);
                      void handleRemix(e.target.value, reverbWet, roomSize, warmthDB);
                    }}
                    className="!py-1"
                  >
                    {presets.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.label}
                      </option>
                    ))}
                  </select>
                  <label className="flex flex-col gap-0.5">
                    <span className="text-[10.5px] text-ink-muted">
                      Reverb {Math.round(reverbWet * 100)}%
                    </span>
                    <input
                      type="range"
                      min={0}
                      max={0.8}
                      step={0.02}
                      value={reverbWet}
                      onChange={(e) => {
                        masteringDirtyRef.current = true;
                        setReverbWet(Number(e.target.value));
                      }}
                      onPointerUp={() => {
                        if (masteringDirtyRef.current) void handleRemix();
                      }}
                      onKeyUp={(e) => {
                        if (SLIDER_COMMIT_KEYS.has(e.key) && masteringDirtyRef.current) void handleRemix();
                      }}
                    />
                  </label>
                  <label className="flex flex-col gap-0.5">
                    <span className="text-[10.5px] text-ink-muted">
                      Room {Math.round(roomSize * 100)}%
                    </span>
                    <input
                      type="range"
                      min={0.1}
                      max={0.95}
                      step={0.02}
                      value={roomSize}
                      onChange={(e) => {
                        masteringDirtyRef.current = true;
                        setRoomSize(Number(e.target.value));
                      }}
                      onPointerUp={() => {
                        if (masteringDirtyRef.current) void handleRemix();
                      }}
                      onKeyUp={(e) => {
                        if (SLIDER_COMMIT_KEYS.has(e.key) && masteringDirtyRef.current) void handleRemix();
                      }}
                    />
                  </label>
                  <label className="flex flex-col gap-0.5">
                    <span className="text-[10.5px] text-ink-muted">
                      Warmth {warmthDB.toFixed(1)}dB
                    </span>
                    <input
                      type="range"
                      min={-8}
                      max={4}
                      step={0.5}
                      value={warmthDB}
                      onChange={(e) => {
                        masteringDirtyRef.current = true;
                        setWarmthDB(Number(e.target.value));
                      }}
                      onPointerUp={() => {
                        if (masteringDirtyRef.current) void handleRemix();
                      }}
                      onKeyUp={(e) => {
                        if (SLIDER_COMMIT_KEYS.has(e.key) && masteringDirtyRef.current) void handleRemix();
                      }}
                    />
                  </label>
                </div>
              )}

              {/* Voice & Instrument Mixer (with optimistic Gain/Pan + Sustain/Ghost Humanizer!) */}
              {activeJob && activeJob.tracks.length > 0 && (
                <div className="flex flex-col gap-2">
                  <div className="text-[11.5px] font-bold uppercase tracking-wider text-ink-muted">
                    Voice &amp; Instrument Mixer ({activeJob.tracks.length})
                  </div>
                  {activeJob.tracks.map((tr) => {
                    const busy = trackBusyId === tr.track_id;
                    const shownGain = draftMix[tr.track_id]?.gain_db ?? tr.gain_db;
                    const shownPan = draftMix[tr.track_id]?.pan ?? tr.pan;
                    const hum = tr.humanize;
                    return (
                      <div
                        key={`${activeJob.job_id}-${tr.track_id}`}
                        className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2/60 p-2.5 text-xs"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                            <span
                              className="h-2.5 w-2.5 shrink-0 rounded-full"
                              style={{ backgroundColor: tr.color || 'var(--accent)' }}
                            />
                            <strong className="truncate">{tr.name}</strong>
                            <Badge variant="neutral" label={`${tr.notes?.length || 0} notes`} />
                            {!tr.is_drum && hum?.sustain_pedal && (
                              <Badge variant="info" label="CC64 Sustain" />
                            )}
                            {tr.is_drum && hum?.ghost_notes && (
                              <Badge variant="info" label="Ghost Notes" />
                            )}
                            {tr.silent_warning && (
                              <Badge
                                variant="warning"
                                icon={<AlertTriangle size={10} />}
                                label="Silent — try ±12"
                              />
                            )}
                          </div>
                          <div className="flex shrink-0 items-center gap-1">
                            <Button
                              variant={tr.muted ? 'danger' : 'ghost'}
                              size="sm"
                              label="M"
                              onClick={() =>
                                void handlePatchTrack(tr, { muted: !tr.muted }, 'Updating mute...')
                              }
                            />
                            <Button
                              variant={tr.solo ? 'primary' : 'ghost'}
                              size="sm"
                              label="S"
                              onClick={() =>
                                void handlePatchTrack(tr, { solo: !tr.solo }, 'Updating solo...')
                              }
                            />
                            <a
                              href={`/api/synth/jobs/${encodeURIComponent(activeJob.job_id)}/stems/${tr.track_id}/audio`}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex h-7 items-center gap-1 rounded-md border border-border px-2 text-[11px] font-semibold text-ink no-underline hover:bg-surface-3"
                            >
                              <Volume2 size={11} /> Stem
                            </a>
                          </div>
                        </div>

                        <div className="grid grid-cols-1 items-center gap-2 sm:grid-cols-[minmax(0,1fr)_auto_112px_112px]">
                          <select
                            aria-label={`${tr.name} instrument`}
                            value={tr.sound_id}
                            disabled={busy}
                            onChange={(e) =>
                              void handlePatchTrack(
                                tr,
                                { sound_id: e.target.value },
                                `Re-rendering ${tr.name} stem...`,
                              )
                            }
                            className="!py-1"
                          >
                            {soundSelectOptions}
                          </select>
                          <div className="flex items-center gap-1">
                            {[-12, 0, 12].map((st) => (
                              <button
                                key={st}
                                type="button"
                                disabled={busy}
                                onClick={() => {
                                  if (tr.transpose === st) return;
                                  void handlePatchTrack(
                                    tr,
                                    { transpose: st },
                                    `Transposing ${tr.name}...`,
                                  );
                                }}
                                className={`cursor-pointer rounded border px-1.5 py-1 text-[11px] font-semibold ${
                                  tr.transpose === st
                                    ? 'border-accent bg-accent text-accent-fg'
                                    : 'border-border bg-surface text-ink-muted'
                                }`}
                              >
                                {st > 0 ? `+${st}` : st}
                              </button>
                            ))}
                          </div>
                          <label className="flex flex-col gap-0.5">
                            <span className="text-[10px] text-ink-muted tabular-nums">
                              Gain {shownGain.toFixed(1)}dB
                            </span>
                            <input
                              type="range"
                              min={-24}
                              max={12}
                              step={0.5}
                              value={shownGain}
                              onChange={(e) => {
                                const val = Number(e.target.value);
                                setDraftMix((p) => ({
                                  ...p,
                                  [tr.track_id]: { ...p[tr.track_id], gain_db: val },
                                }));
                              }}
                              onPointerUp={() => {
                                if (Math.abs(shownGain - tr.gain_db) > 0.001) {
                                  void handlePatchTrack(tr, { gain_db: shownGain }, 'Remixing gain...');
                                }
                              }}
                              onKeyUp={(e) => {
                                if (SLIDER_COMMIT_KEYS.has(e.key) && Math.abs(shownGain - tr.gain_db) > 0.001) {
                                  void handlePatchTrack(tr, { gain_db: shownGain }, 'Remixing gain...');
                                }
                              }}
                            />
                          </label>
                          <label className="flex flex-col gap-0.5">
                            <span className="text-[10px] text-ink-muted tabular-nums">
                              Pan {shownPan.toFixed(2)}
                            </span>
                            <input
                              type="range"
                              min={-1}
                              max={1}
                              step={0.05}
                              value={shownPan}
                              onChange={(e) => {
                                const val = Number(e.target.value);
                                setDraftMix((p) => ({
                                  ...p,
                                  [tr.track_id]: { ...p[tr.track_id], pan: val },
                                }));
                              }}
                              onPointerUp={() => {
                                if (Math.abs(shownPan - tr.pan) > 0.001) {
                                  void handlePatchTrack(tr, { pan: shownPan }, 'Remixing pan...');
                                }
                              }}
                              onKeyUp={(e) => {
                                if (SLIDER_COMMIT_KEYS.has(e.key) && Math.abs(shownPan - tr.pan) > 0.001) {
                                  void handlePatchTrack(tr, { pan: shownPan }, 'Remixing pan...');
                                }
                              }}
                            />
                          </label>
                        </div>

                        {/* Per-Voice Feel & Sustain Controls */}
                        <details className="text-[11px] text-ink-muted">
                          <summary className="cursor-pointer font-semibold">
                            Feel &amp; Expressiveness ({tr.is_drum ? 'Ghost Notes / Swing' : 'Sustain Pedal / Humanize'})
                          </summary>
                          <div className="mt-2 flex flex-wrap items-center gap-3 rounded-md border border-border bg-surface p-2 text-xs text-ink">
                            <label className="inline-flex items-center gap-1.5">
                              <input
                                type="checkbox"
                                checked={Boolean(hum?.enabled)}
                                disabled={busy}
                                onChange={(e) => void patchHumanize(tr, { enabled: e.target.checked })}
                              />
                              <span>Humanize</span>
                            </label>
                            {!tr.is_drum ? (
                              <>
                                <label className="inline-flex items-center gap-1.5">
                                  <input
                                    type="checkbox"
                                    checked={Boolean(hum?.sustain_pedal)}
                                    disabled={busy}
                                    onChange={(e) =>
                                      void patchHumanize(tr, { sustain_pedal: e.target.checked })
                                    }
                                  />
                                  <span>Sustain Pedal (CC64)</span>
                                </label>
                                <label className="inline-flex items-center gap-1.5">
                                  <input
                                    type="checkbox"
                                    checked={Boolean(hum?.cc11_swells)}
                                    disabled={busy}
                                    onChange={(e) =>
                                      void patchHumanize(tr, { cc11_swells: e.target.checked })
                                    }
                                  />
                                  <span>CC11 Swells</span>
                                </label>
                              </>
                            ) : (
                              <label className="inline-flex items-center gap-1.5">
                                <input
                                  type="checkbox"
                                  checked={Boolean(hum?.ghost_notes)}
                                  disabled={busy}
                                  onChange={(e) =>
                                    void patchHumanize(tr, { ghost_notes: e.target.checked })
                                  }
                                />
                                <span>Auto Soft Ghost Notes</span>
                              </label>
                            )}
                            <label className="inline-flex items-center gap-1.5">
                              <span className="text-[11px] text-ink-muted">
                                Swing {Math.round((hum?.swing ?? 0.5) * 100)}%
                              </span>
                              <input
                                type="range"
                                min={0.5}
                                max={0.68}
                                step={0.01}
                                defaultValue={hum?.swing ?? 0.5}
                                className="w-20"
                                onPointerUp={(e) => {
                                  const nextSwing = Number(e.currentTarget.value);
                                  if (Math.abs(nextSwing - (hum?.swing ?? 0.5)) < 1e-4) return;
                                  void patchHumanize(tr, {
                                    enabled: true,
                                    swing: nextSwing,
                                  });
                                }}
                              />
                            </label>
                            {!tr.is_drum && (
                              <>
                                <label className="inline-flex items-center gap-1.5">
                                  <span className="text-[11px] text-ink-muted">
                                    Legato {Math.round((hum?.legato ?? 1.0) * 100)}%
                                  </span>
                                  <input
                                    type="range"
                                    min={0.6}
                                    max={1.0}
                                    step={0.02}
                                    defaultValue={hum?.legato ?? 1.0}
                                    className="w-20"
                                    onPointerUp={(e) => {
                                      const nextLegato = Number(e.currentTarget.value);
                                      if (Math.abs(nextLegato - (hum?.legato ?? 1.0)) < 1e-4) return;
                                      void patchHumanize(tr, {
                                        enabled: true,
                                        legato: nextLegato,
                                      });
                                    }}
                                  />
                                </label>
                                <label className="inline-flex items-center gap-1.5">
                                  <span className="text-[11px] text-ink-muted">
                                    Roll {Math.round(hum?.chord_roll_ms ?? 0)}ms
                                  </span>
                                  <input
                                    type="range"
                                    min={0}
                                    max={30}
                                    step={2}
                                    defaultValue={hum?.chord_roll_ms ?? 0}
                                    className="w-16"
                                    onPointerUp={(e) => {
                                      const nextRoll = Number(e.currentTarget.value);
                                      if (Math.abs(nextRoll - (hum?.chord_roll_ms ?? 0)) < 1e-4) return;
                                      void patchHumanize(tr, {
                                        enabled: true,
                                        chord_roll_ms: nextRoll,
                                      });
                                    }}
                                  />
                                </label>
                              </>
                            )}
                          </div>
                        </details>
                      </div>
                    );
                  })}
                </div>
              )}

              {/* Integrated Version-Synced ABC 2.1 Editor & AI Refine */}
              <div className="flex flex-col gap-2 border-t border-border pt-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="text-[11.5px] font-bold uppercase tracking-wider text-ink-muted">
                      ABC 2.1 Score Editor
                    </span>
                    <Badge
                      variant={isRearrangedTab ? 'info' : 'neutral'}
                      label={isRearrangedTab ? 'Editing Re-Arranged' : 'Editing Original'}
                    />
                  </div>
                  <div className="flex flex-wrap items-center gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      label="Paste & Render ABC"
                      icon={<ClipboardPaste size={11} />}
                      onClick={() => void handlePasteAndRender()}
                    />
                    <Button
                      variant="ghost"
                      size="sm"
                      label="Save to Library"
                      icon={<FolderOpen size={11} />}
                      isDisabled={!activeAbc.trim()}
                      onClick={() => setLibraryOpen(true)}
                    />
                  </div>
                </div>
                <textarea
                  rows={8}
                  value={activeAbc}
                  onChange={(e) => setActiveAbc(e.target.value)}
                  placeholder="X:1&#10;T:Midnight Trio&#10;M:4/4&#10;L:1/8&#10;Q:1/4=84&#10;K:Cm"
                  className="font-mono text-xs leading-relaxed"
                />
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="text"
                    placeholder="AI refine instruction for this tab (e.g. add warm Rhodes counter-melody)"
                    value={refinePrompt}
                    onChange={(e) => setRefinePrompt(e.target.value)}
                    className="flex-1 min-w-[200px]"
                  />
                  <Button
                    variant="secondary"
                    size="sm"
                    label="AI Refine"
                    icon={<RefreshCw size={12} />}
                    isLoading={refining}
                    isDisabled={!activeAbc.trim() || !refinePrompt.trim()}
                    onClick={async () => {
                      setRefining(true);
                      try {
                        const res = await api.refineABCWithPrompt({
                          current_abc: activeAbc,
                          instruction: refinePrompt.trim(),
                          title: sessionTitle,
                          arrangement_style: arrangementStyle,
                          richness,
                          mastering_preset: masterPreset,
                          preserve_melody: preserveMelody,
                          render: true,
                        });
                        if (isRearrangedTab) {
                          setRearrangedAbc(res.composition.abc);
                          if (res.job) setRearrangedJob(res.job);
                          setRearrangedComp(res.composition);
                        } else {
                          setOriginalAbc(res.composition.abc);
                          if (res.job) setOriginalJob(res.job);
                          setOriginalComp(res.composition);
                        }
                        onNotify('Refined & re-rendered active ABC tab.');
                      } catch (e) {
                        onNotify(e instanceof Error ? e.message : String(e), true);
                      } finally {
                        setRefining(false);
                      }
                    }}
                  />
                  <Button
                    variant="primary"
                    size="sm"
                    label="Render Edited ABC"
                    isLoading={renderingABC}
                    isDisabled={!activeAbc.trim()}
                    onClick={() =>
                      void renderABCToTarget(activeAbc, isRearrangedTab ? 'rearranged' : 'original')
                    }
                  />
                </div>
              </div>
            </>
          )}
        </Card>
      </div>

      {/* Sticky Bottom Save & Continue Bar */}
      <div className="sticky bottom-14 z-10 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border-strong bg-surface/95 px-4 py-2.5 shadow-lg backdrop-blur">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="shrink-0 text-xs text-ink-muted">Save to Project:</span>
          <input
            type="text"
            list="cover-save-projects"
            value={saveAlbumName}
            onChange={(e) => setSaveAlbumName(e.target.value)}
            placeholder={sessionTitle || 'New Single Folder'}
            className="!w-56 !py-1 text-xs"
          />
          <datalist id="cover-save-projects">
            {topProjects.map((p) => (
              <option key={p.slug} value={p.name} />
            ))}
          </datalist>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            variant="ghost"
            size="sm"
            label="Save ABC Score"
            icon={<Save size={12} />}
            isLoading={saving}
            isDisabled={!activeAbc.trim()}
            onClick={() => void handleSaveScore(saveAlbumName.trim() || undefined)}
          />
          <Button
            variant="secondary"
            size="sm"
            label="Open in Studio DAW"
            icon={<SlidersHorizontal size={12} />}
            isLoading={saving}
            isDisabled={!activeJob}
            onClick={() => void handleSaveAndContinue('daw')}
          />
          <Button
            variant="primary"
            size="sm"
            label="Save & Draft for YouTube"
            icon={<ArrowRight size={13} />}
            isLoading={saving}
            isDisabled={!activeJob}
            onClick={() => void handleSaveAndContinue('youtube')}
          />
        </div>
      </div>

      {/* SIDE SHEET 1: Past Draft Sessions */}
      <SideSheet
        open={draftsOpen}
        onClose={() => setDraftsOpen(false)}
        title="Past Draft Sessions"
        subtitle="Resume any recent Cover / Single synth render with its stems, mastering & ABC"
        wide
      >
        {draftsOpen && (
          <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <span className="text-xs text-ink-muted">{pastJobs.length} recent session(s)</span>
            <Button
              variant="ghost"
              size="sm"
              label="Refresh"
              icon={<RefreshCw size={12} />}
              isLoading={loadingJobs}
              onClick={() => void loadPastDrafts()}
            />
          </div>
          {loadingJobs ? (
            <div className="py-8 text-center text-xs text-ink-muted">Loading past draft sessions...</div>
          ) : pastJobs.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border-strong bg-surface-2 py-10 text-center text-xs text-ink-muted">
              No past synth sessions found yet. Transcribe or render a track first.
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {pastJobs.map((j) => (
                <div
                  key={j.job_id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-2 p-3 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <strong className="truncate text-ink">{j.title}</strong>
                      <Badge
                        variant={j.source_mode === 'midi' ? 'info' : 'neutral'}
                        label={j.source_mode === 'midi' ? 'MIDI' : 'ABC'}
                      />
                      {j.accuracy && (
                        <Badge
                          variant={j.accuracy.overall_score >= 70 ? 'success' : 'warning'}
                          label={`Match ${j.accuracy.overall_score.toFixed(0)}%`}
                        />
                      )}
                    </div>
                    <div className="mt-0.5 text-[11px] text-ink-muted tabular-nums">
                      {j.tracks?.length || 0} voice(s) · {j.duration_sec.toFixed(1)}s ·{' '}
                      {j.mastering?.preset || 'jazz_club'} ·{' '}
                      {new Date(j.updated_at).toLocaleString()}
                    </div>
                  </div>
                  <Button
                    variant="primary"
                    size="sm"
                    label="Resume"
                    isLoading={resumingJobId === j.job_id}
                    onClick={() => void handleResumeJob(j.job_id)}
                  />
                </div>
              ))}
            </div>
          )}
        </div>
        )}
      </SideSheet>

      {/* SIDE SHEET 2: Standalone Saved ABC Library (with Create New Project Folder) */}
      <SideSheet
        open={libraryOpen}
        onClose={() => setLibraryOpen(false)}
        title="Saved ABC Score Library"
        subtitle="Browse project folders, create new folders, inspect revisions & load scores"
        wide
      >
        {libraryOpen && (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-[1fr_auto]">
            <div className="flex items-center gap-2">
              <select
                aria-label="Project folder"
                value={scoreLibSlug}
                onChange={(e) => {
                  setScoreLibSlug(e.target.value);
                  const found = topProjects.find((p) => p.slug === e.target.value);
                  if (found) setSaveAlbumName(found.name);
                }}
                className="flex-1"
              >
                <option value="">-- Select Project Folder --</option>
                {topProjects.map((p) => (
                  <option key={p.slug} value={p.slug}>
                    {p.name} ({p.saved_abc_scores?.length || 0} ABC)
                  </option>
                ))}
              </select>
              <Button
                variant="ghost"
                size="sm"
                label="Refresh"
                icon={<RefreshCw size={12} />}
                isLoading={loadingScores}
                onClick={() => void loadScoresForSlug(scoreLibSlug)}
              />
            </div>
            <Button
              variant="primary"
              size="sm"
              label="Save Active ABC Here"
              icon={<Save size={12} />}
              isLoading={saving}
              isDisabled={!activeAbc.trim() || !scoreLibSlug}
              onClick={() => void handleSaveScore()}
            />
          </div>

          {/* Inline Create New Project Folder */}
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-2 p-2.5">
            <FolderPlus size={14} className="text-ink-muted shrink-0" />
            <input
              type="text"
              placeholder="New project folder name (e.g. Late Night Sketches)"
              value={newFolderName}
              onChange={(e) => setNewFolderName(e.target.value)}
              className="flex-1 min-w-[200px] !py-1"
            />
            <Button
              variant="secondary"
              size="sm"
              label="Create Folder"
              isLoading={creatingFolder}
              onClick={() => void handleCreateProjectFolder()}
            />
          </div>

          {!scoreLibSlug ? (
            <div className="rounded-lg border border-dashed border-border-strong bg-surface-2 py-8 text-center text-xs text-ink-muted">
              Select a project folder or create a new one above.
            </div>
          ) : projectScores.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border-strong bg-surface-2 py-8 text-center text-xs text-ink-muted">
              No saved ABC scores in this folder yet.
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {projectScores.map((sc) => (
                <div
                  key={sc.id}
                  className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2/70 p-3 text-xs"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                      <strong className="truncate text-ink">{sc.title}</strong>
                      {sc.bpm ? <Badge variant="neutral" label={`${sc.bpm} BPM`} /> : null}
                      {sc.key ? <Badge variant="neutral" label={sc.key} /> : null}
                      {sc.mastering_preset && <Badge variant="info" label={sc.mastering_preset} />}
                    </div>
                    <div className="flex items-center gap-1">
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Load into Active Tab"
                        onClick={() => {
                          setActiveAbc(sc.abc);
                          setSessionTitle(sc.title);
                          setLoadedScoreId(sc.id);
                          setSaveAlbumName(
                            topProjects.find((p) => p.slug === scoreLibSlug)?.name || '',
                          );
                          setLibraryOpen(false);
                          onNotify(`Loaded "${sc.title}" into active ABC tab.`);
                        }}
                      />
                      <button
                        type="button"
                        aria-label={`Delete ${sc.title}`}
                        onClick={async () => {
                          const res = await api.deleteProjectABCScore(scoreLibSlug, sc.id);
                          setProjectScores(res.scores || []);
                        }}
                        className="cursor-pointer rounded p-1.5 text-ink-muted hover:text-err"
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                  </div>
                  {sc.revisions && sc.revisions.length > 0 && (
                    <details className="text-[11px] text-ink-muted">
                      <summary className="cursor-pointer font-semibold">
                        Revisions ({sc.revisions.length})
                      </summary>
                      <div className="mt-1.5 flex flex-col gap-1">
                        {sc.revisions.map((rev, rIdx) => (
                          <div
                            key={rIdx}
                            className="flex items-center justify-between gap-2 rounded border border-border bg-surface px-2 py-1"
                          >
                            <span>
                              {rev.note || 'Snapshot'} · {new Date(rev.timestamp).toLocaleString()}
                            </span>
                            <Button
                              variant="ghost"
                              size="sm"
                              label="Load"
                              onClick={() => {
                                setActiveAbc(rev.abc);
                                setLibraryOpen(false);
                                onNotify(`Loaded revision from ${new Date(rev.timestamp).toLocaleString()}.`);
                              }}
                            />
                          </div>
                        ))}
                      </div>
                    </details>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
        )}
      </SideSheet>
    </div>
  );
});
