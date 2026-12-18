import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Card } from '@astryxdesign/core/Card';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import {
  Activity,
  AlertTriangle,
  Download,
  FileAudio,
  FolderOpen,
  History,
  Music2,
  RefreshCw,
  RotateCcw,
  Save,
  Sliders,
  Sparkles,
  Trash2,
  Upload,
  Volume2,
  Wand2,
  Youtube,
  Zap,
} from 'lucide-react';
import { api } from '../api';
import { layoutStyles } from '../styles/layout.stylex';
import { Spinner, StepProgress, StepStatusPill } from './ProgressUI';
import type {
  ABCCompositionResult,
  OperationStatus,
  PresetOption,
  ProjectState,
  SavedABCScore,
  SynthJobState,
  SynthSampleABC,
  SynthSoundEntry,
  SynthTrackState,
} from '../types';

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
  'Chamber Strings',
  'Violin',
  'Cello',
  'Vibraphone',
  'Flute',
  'Muted Trumpet',
];

const ARRANGEMENT_STYLES = [
  'Ambient Jazz Quintet',
  'Cinematic Chamber Orchestra',
  'Cozy Jazz Trio',
  'Midnight Noir Jazz Quartet',
  'Neo-Soul / R&B Keys & Horns',
  'Bossa Nova Lounge',
  'Ghibli / Anime Orchestral Waltz',
  'Intimate Solo Piano (2-Hand)',
  'Lo-Fi Chillhop Tape Ensemble',
  'Baroque / Classical Counterpoint',
  'Post-Rock / Cinematic Ambient',
  'Custom',
];

type RichnessLevel = 'intimate' | 'rich' | 'lush';

const RICHNESS_OPTIONS: { id: RichnessLevel; label: string }[] = [
  { id: 'intimate', label: 'Intimate (2–4)' },
  { id: 'rich', label: 'Rich Ensemble (4–5)' },
  { id: 'lush', label: 'Lush / Symphonic (5–7)' },
];

const STYLE_PRESET_DEFAULTS: Record<
  string,
  { instruments: string[]; richness: RichnessLevel; preset?: string }
> = {
  'Ambient Jazz Quintet': {
    instruments: ['Tenor Sax', 'Jazz Guitar', 'Vibraphone', 'Rhodes EP', 'Upright Bass', 'Jazz Drums (Brush Kit)'],
    richness: 'rich',
    preset: 'jazz_club',
  },
  'Cinematic Chamber Orchestra': {
    instruments: ['Flute', 'Violin', 'Cello', 'Chamber Strings', 'Grand Piano'],
    richness: 'lush',
    preset: 'cinematic_hall',
  },
  'Cozy Jazz Trio': {
    instruments: ['Rhodes EP', 'Upright Bass', 'Jazz Drums (Brush Kit)'],
    richness: 'intimate',
    preset: 'intimate_room',
  },
  'Midnight Noir Jazz Quartet': {
    instruments: ['Tenor Sax', 'Rhodes EP', 'Upright Bass', 'Jazz Drums (Brush Kit)'],
    richness: 'rich',
    preset: 'jazz_club',
  },
  'Neo-Soul / R&B Keys & Horns': {
    instruments: ['Rhodes EP', 'Jazz Guitar', 'Upright Bass', 'Tenor Sax', 'Jazz Drums (Brush Kit)'],
    richness: 'rich',
    preset: 'jazz_club',
  },
  'Bossa Nova Lounge': {
    instruments: ['Flute', 'Jazz Guitar', 'Rhodes EP', 'Upright Bass', 'Jazz Drums (Brush Kit)'],
    richness: 'rich',
    preset: 'intimate_room',
  },
  'Ghibli / Anime Orchestral Waltz': {
    instruments: ['Flute', 'Violin', 'Cello', 'Chamber Strings', 'Grand Piano'],
    richness: 'lush',
    preset: 'cinematic_hall',
  },
  'Intimate Solo Piano (2-Hand)': {
    instruments: ['Grand Piano'],
    richness: 'intimate',
    preset: 'intimate_room',
  },
  'Lo-Fi Chillhop Tape Ensemble': {
    instruments: ['Rhodes EP', 'Jazz Guitar', 'Upright Bass', 'Jazz Drums (Brush Kit)'],
    richness: 'rich',
    preset: 'lofi_tape',
  },
  'Baroque / Classical Counterpoint': {
    instruments: ['Flute', 'Violin', 'Cello', 'Grand Piano'],
    richness: 'rich',
    preset: 'cinematic_hall',
  },
  'Post-Rock / Cinematic Ambient': {
    instruments: ['Jazz Guitar', 'Chamber Strings', 'Cello', 'Upright Bass', 'Jazz Drums (Brush Kit)'],
    richness: 'lush',
    preset: 'cinematic_hall',
  },
};

const REFINE_CHIPS: { label: string; instruction: string }[] = [
  {
    label: '+ Counter-Melody Voice',
    instruction:
      'Add a graceful obbligato counter-melody voice that weaves in during melody rests with call-and-response phrasing.',
  },
  {
    label: '+ Lush 9th/13th Chords',
    instruction:
      'Re-voice the chordal accompaniment with rich 9th, 11th, and 13th jazz extensions and smooth inner voice leading.',
  },
  {
    label: '+ Dynamic Swells (!p!→!f!)',
    instruction:
      'Add expressive dynamic markings (!pp!, !p!, !mp!, !mf!, !f!) and crescendo/diminuendo swells across phrase peaks.',
  },
  {
    label: '+ Sparse Intro & Climax Arc',
    instruction:
      'Sculpt a stronger musical arc: sparse intimate Intro, full Main Theme, lifted Bridge, emotional Climax, and gentle resolving Outro.',
  },
  {
    label: '+ Warm Strings Pad',
    instruction:
      'Layer a warm sustained Chamber Strings pad voice underneath long harmonic transitions.',
  },
  {
    label: '+ Syncopated Groove',
    instruction:
      'Add subtle rhythmic syncopation, ghost notes, and tighter bass-drum pocket groove.',
  },
];

function downloadABCFile(title: string, abc: string) {
  const safe = (title || 'score').replace(/[\\/:*?"<>|]+/g, '_').trim() || 'score';
  const blob = new Blob([abc.trim() + '\n'], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `${safe}.abc`;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export const ABCSynthWorkbench = React.memo(function ABCSynthWorkbench({
  ops,
  presets,
  projects = [],
  activeJob,
  syncTarget,
  externalLoadScore = null,
  onJobChange,
  onNotify,
  onRefreshAll,
}: {
  ops: Record<string, OperationStatus>;
  presets: PresetOption[];
  projects?: ProjectState[];
  activeJob: SynthJobState | null;
  syncTarget?: { slug: string; filename: string } | null;
  externalLoadScore?: {
    nonce: number;
    score: Partial<SavedABCScore> & { abc: string };
    albumName?: string;
  } | null;
  onJobChange: (job: SynthJobState | null) => void;
  onNotify: (msg: string, isErr?: boolean) => void;
  onRefreshAll: () => Promise<void>;
}) {
  const [sounds, setSounds] = useState<SynthSoundEntry[]>([]);
  const [samples, setSamples] = useState<SynthSampleABC[]>([]);
  const [selectedSampleId, setSelectedSampleId] = useState('');

  // Scratchpad ABC & AI Prompt Generator state
  const [abcTitle, setAbcTitle] = useState('Midnight Rain in D Minor');
  const [abcText, setAbcText] = useState('');
  const [abcPreset, setAbcPreset] = useState('jazz_club');
  const [abcError, setAbcError] = useState('');
  const [renderingABC, setRenderingABC] = useState(false);
  const [scratchMinDur, setScratchMinDur] = useState(0);
  const [genPrompt, setGenPrompt] = useState('');
  const [genMinDur, setGenMinDur] = useState(120);
  const [genKey, setGenKey] = useState('');
  const [genBPM, setGenBPM] = useState('');
  const [genMeter, setGenMeter] = useState('');
  const [generatingABC, setGeneratingABC] = useState(false);
  const [savingToProject, setSavingToProject] = useState(false);
  const [savingABCOnly, setSavingABCOnly] = useState(false);
  const [saveAlbumName, setSaveAlbumName] = useState('');

  // Iterative prompt-based ABC refinement + Undo stack + Saved Project ABC library
  const [refineInstruction, setRefineInstruction] = useState('');
  const [refinePreserve, setRefinePreserve] = useState(true);
  const [refineRender, setRefineRender] = useState(true);
  const [refiningABC, setRefiningABC] = useState(false);
  const [abcUndoStack, setAbcUndoStack] = useState<
    Array<{ title: string; abc: string; preset: string }>
  >([]);
  const [selectedProjectSlug, setSelectedProjectSlug] = useState('');
  const [projectScores, setProjectScores] = useState<SavedABCScore[]>([]);
  const [loadingScores, setLoadingScores] = useState(false);
  const [loadedScoreId, setLoadedScoreId] = useState('');
  const [deletingScoreId, setDeletingScoreId] = useState('');

  // Audio / YouTube -> MIDI & ABC state
  const [sourceType, setSourceType] = useState<'youtube' | 'file'>('youtube');
  const [ytUrl, setYtUrl] = useState('');
  const [localFilePath, setLocalFilePath] = useState('');
  const [localFileName, setLocalFileName] = useState('');
  const [uploadingLocal, setUploadingLocal] = useState(false);
  const [transcribeMode, setTranscribeMode] = useState<'accurate' | 'fast'>('accurate');
  const [transcribePrompt, setTranscribePrompt] = useState('');
  const [ytStartSec, setYtStartSec] = useState(0);
  const [ytDurationSec, setYtDurationSec] = useState(0); // 0 = Full song (up to 6 min)
  const [ytPreset, setYtPreset] = useState('');
  const [synthesizingYT, setSynthesizingYT] = useState(false);

  // 3-Way A/B state: Source Audio vs Transcribed MIDI/ABC vs Re-Arranged ABC
  const [originalVer, setOriginalVer] = useState<{
    job: SynthJobState;
    comp?: ABCCompositionResult;
  } | null>(null);
  const [rearrangedVer, setRearrangedVer] = useState<{
    job: SynthJobState;
    comp?: ABCCompositionResult;
  } | null>(null);
  const [activeAB, setActiveAB] = useState<'source' | 'original' | 'rearranged'>('original');

  // Re-Arranger controls
  const [moodAlt, setMoodAlt] = useState('Rainy Noir Jazz');
  const [selectedInstruments, setSelectedInstruments] = useState<string[]>([
    'Rhodes EP',
    'Upright Bass',
    'Tenor Sax',
    'Jazz Drums (Brush Kit)',
  ]);
  const [customInstruments, setCustomInstruments] = useState('');
  const [arrangementStyle, setArrangementStyle] = useState('Ambient Jazz Quintet');
  const [richness, setRichness] = useState<RichnessLevel>('rich');
  const [rearrangeSource, setRearrangeSource] = useState<'original' | 'scratchpad'>('original');
  const [targetKey, setTargetKey] = useState('');
  const [targetBPM, setTargetBPM] = useState<string>('');
  const [timeSig, setTimeSig] = useState('');
  const [customInstr, setCustomInstr] = useState('');
  const [rearrangeMinDur, setRearrangeMinDur] = useState(0);
  const [rearranging, setRearranging] = useState(false);

  // Mixer / Mastering live controls
  const [patchingTrackId, setPatchingTrackId] = useState<number | null>(null);
  const [remixing, setRemixing] = useState(false);
  const [reverbWet, setReverbWet] = useState<number>(0.26);
  const [roomSize, setRoomSize] = useState<number>(0.52);
  const [warmthDB, setWarmthDB] = useState<number>(-3.0);
  const [auditionStemUrl, setAuditionStemUrl] = useState<string>('');

  // Playback-position-preserving hot-swap ref
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const pendingSeekRef = useRef<{ time: number; resume: boolean } | null>(null);

  const loadCatalogs = useCallback(async () => {
    try {
      const [sndRes, smpRes] = await Promise.all([
        api.listSynthSounds().catch(() => null),
        api.listSynthSamples().catch(() => null),
      ]);
      if (sndRes?.sounds) setSounds(sndRes.sounds);
      if (smpRes?.samples) {
        setSamples(smpRes.samples);
        if (!abcText && smpRes.samples.length > 0) {
          setSelectedSampleId(smpRes.samples[0].id);
          setAbcTitle(smpRes.samples[0].name);
          setAbcText(smpRes.samples[0].abc);
        }
      }
    } catch {
      // ignore if synth is still starting
    }
  }, [abcText]);

  useEffect(() => {
    void loadCatalogs();
  }, [loadCatalogs]);

  useEffect(() => {
    if (activeJob) {
      setAbcTitle(activeJob.title);
      setAbcText(activeJob.abc);
      setAbcPreset(activeJob.mastering?.preset || 'jazz_club');
      if (typeof activeJob.mastering?.reverb_wet === 'number') {
        setReverbWet(activeJob.mastering.reverb_wet);
      }
      if (typeof activeJob.mastering?.room_size === 'number') {
        setRoomSize(activeJob.mastering.room_size);
      }
      if (typeof activeJob.mastering?.warmth_db === 'number') {
        setWarmthDB(activeJob.mastering.warmth_db);
      }
    }
  }, [activeJob?.job_id]);

  const sfzSounds = useMemo(() => sounds.filter((s) => s.engine === 'sfizz'), [sounds]);
  const sf2Sounds = useMemo(() => sounds.filter((s) => s.engine === 'fluidsynth'), [sounds]);

  const topProjects = useMemo(
    () => (projects || []).filter((p) => !p.parent_project_slug),
    [projects],
  );

  useEffect(() => {
    if (selectedProjectSlug && topProjects.some((p) => p.slug === selectedProjectSlug)) {
      return;
    }
    if (topProjects.length > 0) {
      const preferred =
        topProjects.find((p) => (p.saved_abc_scores?.length || 0) > 0) || topProjects[0];
      setSelectedProjectSlug(preferred.slug);
    }
  }, [topProjects, selectedProjectSlug]);

  const fetchProjectScores = useCallback(async (slug: string) => {
    if (!slug) {
      setProjectScores([]);
      return;
    }
    setLoadingScores(true);
    try {
      const res = await api.listProjectABCScores(slug);
      setProjectScores(res.scores || []);
    } catch {
      const local = topProjects.find((p) => p.slug === slug)?.saved_abc_scores || [];
      setProjectScores(local);
    } finally {
      setLoadingScores(false);
    }
  }, [topProjects]);

  useEffect(() => {
    if (!selectedProjectSlug) return;
    const matched = topProjects.find((p) => p.slug === selectedProjectSlug);
    if (matched?.saved_abc_scores) {
      setProjectScores(matched.saved_abc_scores);
    } else {
      void fetchProjectScores(selectedProjectSlug);
    }
  }, [selectedProjectSlug, topProjects, fetchProjectScores]);

  const pushABCSnapshot = useCallback(() => {
    if (!abcText.trim()) return;
    setAbcUndoStack((prev) => [
      ...prev.slice(-14),
      { title: abcTitle, abc: abcText, preset: abcPreset },
    ]);
  }, [abcText, abcTitle, abcPreset]);

  const handleUndoABCEdit = () => {
    if (abcUndoStack.length === 0) return;
    const last = abcUndoStack[abcUndoStack.length - 1];
    setAbcUndoStack((prev) => prev.slice(0, -1));
    setAbcTitle(last.title);
    setAbcText(last.abc);
    setAbcPreset(last.preset);
    onNotify(`Restored previous ABC edit ("${last.title}").`);
  };

  useEffect(() => {
    if (!externalLoadScore) return;
    const sc = externalLoadScore.score;
    pushABCSnapshot();
    setAbcTitle(sc.title || 'Loaded Track Score');
    setAbcText(sc.abc || '');
    if (sc.mastering_preset) setAbcPreset(sc.mastering_preset);
    if (sc.arrangement_style) setArrangementStyle(sc.arrangement_style);
    if (sc.richness === 'intimate' || sc.richness === 'rich' || sc.richness === 'lush') {
      setRichness(sc.richness);
    }
    if (sc.min_duration_sec && sc.min_duration_sec > 0) {
      setScratchMinDur(Math.round(sc.min_duration_sec));
    }
    if (sc.id) setLoadedScoreId(sc.id);
    if (externalLoadScore.albumName) {
      setSaveAlbumName(externalLoadScore.albumName);
      const match = topProjects.find(
        (p) => p.name.toLowerCase() === externalLoadScore.albumName?.toLowerCase(),
      );
      if (match) setSelectedProjectSlug(match.slug);
    }
    setAbcError('');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [externalLoadScore?.nonce]);

  const updateActiveJobPreservingPlayback = useCallback(
    (nextJob: SynthJobState) => {
      const el = audioRef.current;
      if (el && (el.currentTime > 0 || !el.paused)) {
        pendingSeekRef.current = {
          time: el.currentTime || 0,
          resume: !el.paused,
        };
      }
      onJobChange(nextJob);
    },
    [onJobChange],
  );

  const handleAudioLoadedMetadata = () => {
    const el = audioRef.current;
    const pending = pendingSeekRef.current;
    if (!el || !pending) return;
    pendingSeekRef.current = null;
    if (Number.isFinite(el.duration) && el.duration > 0) {
      el.currentTime = Math.min(pending.time, el.duration);
    }
    if (pending.resume) {
      void el.play().catch(() => {});
    }
  };

  const handleLoadSample = (id: string) => {
    setSelectedSampleId(id);
    const found = samples.find((s) => s.id === id);
    if (found) {
      pushABCSnapshot();
      setAbcTitle(found.name);
      setAbcText(found.abc);
      setLoadedScoreId('');
      setAbcError('');
    }
  };

  const applyStyleDefaults = (styleName: string) => {
    setArrangementStyle(styleName);
    const def = STYLE_PRESET_DEFAULTS[styleName];
    if (def) {
      setSelectedInstruments(def.instruments);
      setRichness(def.richness);
      if (def.preset) setAbcPreset(def.preset);
      onNotify(`Applied ${styleName} ensemble & ${def.richness} richness preset.`);
    }
  };

  const handleLoadSavedScore = (sc: SavedABCScore, revIdx?: number) => {
    pushABCSnapshot();
    const rev = typeof revIdx === 'number' && sc.revisions?.[revIdx] ? sc.revisions[revIdx] : null;
    setAbcTitle(sc.title || 'Saved ABC Score');
    setAbcText(rev ? rev.abc : sc.abc);
    const presetVal = rev?.mastering_preset || sc.mastering_preset;
    if (presetVal) setAbcPreset(presetVal);
    if (sc.arrangement_style) setArrangementStyle(sc.arrangement_style);
    if (sc.richness === 'intimate' || sc.richness === 'rich' || sc.richness === 'lush') {
      setRichness(sc.richness);
    }
    if (sc.instruments && sc.instruments.length > 0) {
      setSelectedInstruments(sc.instruments);
    }
    if (sc.min_duration_sec && sc.min_duration_sec > 0) {
      setScratchMinDur(Math.round(sc.min_duration_sec));
    }
    if (sc.prompt) setGenPrompt(sc.prompt);
    const projName = topProjects.find((p) => p.slug === selectedProjectSlug)?.name;
    if (projName) setSaveAlbumName(projName);
    setLoadedScoreId(sc.id.startsWith('file:') || sc.id.startsWith('track:') ? '' : sc.id);
    setAbcError('');
    onNotify(
      rev
        ? `Loaded revision #${revIdx! + 1} of "${sc.title}" into Scratchpad.`
        : `Loaded saved ABC "${sc.title}" into Scratchpad — edit, refine by prompt, or re-render.`,
    );
  };

  const handleSaveABCScore = async (asNewCopy = false) => {
    if (!abcText.trim()) {
      onNotify('Enter or generate ABC 2.1 notation first.', true);
      return;
    }
    const selectedProj = topProjects.find((p) => p.slug === selectedProjectSlug);
    const targetAlbum = (
      saveAlbumName ||
      selectedProj?.name ||
      abcTitle ||
      'ABC Sessions'
    ).trim();
    const extraInst = customInstruments
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    setSavingABCOnly(true);
    try {
      const res = await api.saveABCScore({
        id: !asNewCopy && loadedScoreId ? loadedScoreId : undefined,
        album_name: targetAlbum,
        title: abcTitle.trim() || undefined,
        abc: abcText,
        prompt: refineInstruction.trim() || genPrompt.trim() || undefined,
        arrangement_style: arrangementStyle,
        richness,
        instruments: [...selectedInstruments, ...extraInst],
        mastering_preset: abcPreset,
        min_duration_sec: scratchMinDur > 0 ? scratchMinDur : undefined,
        revision_note: refineInstruction.trim()
          ? `Prompt: ${refineInstruction.trim().slice(0, 80)}`
          : 'Saved from ABC Scratchpad',
      });
      setLoadedScoreId(res.score.id);
      setProjectScores(res.scores || []);
      setSelectedProjectSlug(res.saved_slug);
      setSaveAlbumName(targetAlbum);
      await onRefreshAll();
      onNotify(
        `Saved ABC "${res.score.filename}" to projects/${res.saved_slug}/abc/ (${(res.score.revisions?.length || 0) + 1} version(s)).`,
      );
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setSavingABCOnly(false);
    }
  };

  const handleDeleteSavedScore = async (scoreId: string, title: string) => {
    if (!selectedProjectSlug) return;
    setDeletingScoreId(scoreId);
    try {
      const res = await api.deleteProjectABCScore(selectedProjectSlug, scoreId);
      setProjectScores(res.scores || []);
      if (loadedScoreId === scoreId) setLoadedScoreId('');
      await onRefreshAll();
      onNotify(`Removed saved ABC "${title}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setDeletingScoreId('');
    }
  };

  const handleSaveActiveJobToProject = async () => {
    if (!activeJob) return;
    const targetAlbum = (saveAlbumName || activeJob.title || 'ABC Sessions').trim();
    setSavingToProject(true);
    try {
      const res = await api.saveSynthJobToProject(activeJob.job_id, {
        album_name: targetAlbum,
        track_title: activeJob.title,
      });
      onNotify(`Saved "${res.saved_file}" into projects/${res.saved_slug}/`);
      await onRefreshAll();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setSavingToProject(false);
    }
  };

  const handleRenderScratchpad = async (saveToAlbum = '') => {
    if (!abcText.trim()) {
      onNotify('Paste ABC 2.1 notation or load a demo sample first.', true);
      return;
    }
    setRenderingABC(true);
    setAbcError('');
    try {
      if (sounds.length === 0) void loadCatalogs();
      const res = await api.createSynthJob({
        abc: abcText,
        title: abcTitle.trim() || undefined,
        preset: abcPreset,
        min_duration_sec: scratchMinDur > 0 ? scratchMinDur : undefined,
        save_to_album: saveToAlbum.trim() || undefined,
      });
      onJobChange(res.job);
      if (res.saved_slug && res.saved_file) {
        onNotify(`Rendered & saved "${res.saved_file}" into projects/${res.saved_slug}/`);
        await onRefreshAll();
      } else {
        onNotify(`Rendered "${res.job.title}" (${res.job.tracks.length} voice(s), ${res.job.duration_sec.toFixed(1)}s).`);
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setAbcError(msg);
      onNotify(msg, true);
    } finally {
      setRenderingABC(false);
    }
  };

  const handleGenerateFromPrompt = async () => {
    if (!genPrompt.trim()) {
      onNotify('Enter a custom prompt describing the song to generate.', true);
      return;
    }
    const extraInst = customInstruments
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const targetInsts = [...selectedInstruments, ...extraInst];

    setGeneratingABC(true);
    setAbcError('');
    try {
      if (sounds.length === 0) void loadCatalogs();
      const res = await api.generateABCFromPrompt({
        prompt: genPrompt.trim(),
        title: abcTitle.trim() || undefined,
        arrangement_style: arrangementStyle,
        richness,
        target_instruments: targetInsts.length > 0 ? targetInsts : undefined,
        target_key: genKey.trim() || undefined,
        target_bpm: Number(genBPM) > 0 ? Number(genBPM) : undefined,
        time_signature: genMeter.trim() || undefined,
        mastering_preset: abcPreset,
        min_duration_sec: genMinDur > 0 ? genMinDur : undefined,
      });
      pushABCSnapshot();
      if (res.job) onJobChange(res.job);
      setAbcTitle(res.job?.title || res.composition.title);
      setAbcText(res.job?.abc || res.composition.abc);
      setSaveAlbumName(res.job?.title || res.composition.title);
      setLoadedScoreId('');
      onNotify(
        `Generated "${res.job?.title || res.composition.title}" (${res.job?.tracks.length || res.composition.instruments?.length || 0} voice(s), ${(res.job?.duration_sec || 0).toFixed(1)}s).`,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setAbcError(msg);
      onNotify(msg, true);
    } finally {
      setGeneratingABC(false);
    }
  };

  const handleRefineABC = async () => {
    if (!abcText.trim()) {
      onNotify('Load, transcribe, or paste ABC 2.1 notation first before refining it.', true);
      return;
    }
    if (!refineInstruction.trim()) {
      onNotify('Enter an adjustment prompt (or click one of the enrichment chips).', true);
      return;
    }
    const extraInst = customInstruments
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const targetInsts = [...selectedInstruments, ...extraInst];

    setRefiningABC(true);
    setAbcError('');
    try {
      if (sounds.length === 0) void loadCatalogs();
      const res = await api.refineABCWithPrompt({
        current_abc: abcText,
        instruction: refineInstruction.trim(),
        title: abcTitle.trim() || undefined,
        arrangement_style: arrangementStyle,
        richness,
        target_instruments: targetInsts.length > 0 ? targetInsts : undefined,
        mastering_preset: abcPreset,
        min_duration_sec: scratchMinDur > 0 ? scratchMinDur : undefined,
        preserve_melody: refinePreserve,
        render: refineRender,
      });
      pushABCSnapshot();
      const nextTitle = res.job?.title || res.composition.title || abcTitle;
      const nextABC = res.job?.abc || res.composition.abc || abcText;
      setAbcTitle(nextTitle);
      setAbcText(nextABC);
      if (res.job) {
        onJobChange(res.job);
      }
      onNotify(
        res.job
          ? `Refined & rendered "${nextTitle}" (${res.job.tracks.length} voice(s), ${res.job.duration_sec.toFixed(1)}s).`
          : `Updated ABC score "${nextTitle}" — review in editor or click Render ABC.`,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setAbcError(msg);
      onNotify(msg, true);
    } finally {
      setRefiningABC(false);
    }
  };

  const handleLocalAudioUpload = async (file: File | null) => {
    if (!file) return;
    setUploadingLocal(true);
    try {
      const up = await api.uploadReference(file);
      setLocalFilePath(up.file_path);
      setLocalFileName(up.filename);
      setSourceType('file');
      onNotify(`Uploaded "${up.filename}" — ready to transcribe.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setUploadingLocal(false);
    }
  };

  const handleSynthesizeAudio = async () => {
    if (sourceType === 'youtube' && !ytUrl.trim()) {
      onNotify('Enter a YouTube video URL first.', true);
      return;
    }
    if (sourceType === 'file' && !localFilePath.trim()) {
      onNotify('Upload an audio/video file or enter a local file path first.', true);
      return;
    }
    setSynthesizingYT(true);
    setAbcError('');
    try {
      if (sounds.length === 0) void loadCatalogs();
      const res = await api.transcribeAudioToABC({
        source_type: sourceType,
        youtube_url: sourceType === 'youtube' ? ytUrl.trim() : undefined,
        file_path: sourceType === 'file' ? localFilePath.trim() : undefined,
        mode: transcribeMode,
        custom_prompt: transcribePrompt.trim() || undefined,
        start_sec: ytStartSec > 0 ? ytStartSec : undefined,
        duration_sec: ytDurationSec > 0 ? ytDurationSec : undefined,
        preset: ytPreset || undefined,
      });
      if (res.job) {
        setOriginalVer({ job: res.job, comp: res.composition });
        setRearrangedVer(null);
        setActiveAB('original');
        onJobChange(res.job);
        setAbcTitle(res.job.title);
        setAbcText(res.job.abc);
        setSaveAlbumName(res.job.title);
        const matchTxt = res.job.accuracy?.overall_score
          ? ` · Match ${res.job.accuracy.overall_score.toFixed(0)}%`
          : '';
        onNotify(
          `Transcribed "${res.job.title}" into ${res.job.tracks.length} voice(s) (${res.composition.detected_bpm} BPM, ${res.composition.detected_key}${matchTxt}).`,
        );
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setAbcError(msg);
      onNotify(msg, true);
    } finally {
      setSynthesizingYT(false);
    }
  };

  const toggleInstrument = (inst: string) => {
    setSelectedInstruments((prev) =>
      prev.includes(inst) ? prev.filter((x) => x !== inst) : [...prev, inst],
    );
  };

  const handleRearrange = async () => {
    const sourceABC = (
      (rearrangeSource === 'scratchpad'
        ? abcText || originalVer?.job.abc || activeJob?.abc
        : originalVer?.job.abc || activeJob?.abc || abcText) || ''
    ).trim();
    if (!sourceABC) {
      onNotify('Synthesize a YouTube song or enter ABC notation first.', true);
      return;
    }
    const extraInst = customInstruments
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const targetInsts = [...selectedInstruments, ...extraInst];

    setRearranging(true);
    setAbcError('');
    try {
      if (sounds.length === 0) void loadCatalogs();
      const baseTitle =
        (rearrangeSource === 'scratchpad' ? abcTitle : '') ||
        originalVer?.job.title ||
        activeJob?.title ||
        abcTitle ||
        'Re-Arranged Song';
      const res = await api.rearrangeSongABC({
        source_abc: sourceABC,
        title: `${baseTitle} (${moodAlt || arrangementStyle})`,
        mood_alteration: moodAlt.trim() || 'Warm ambient jazz',
        target_instruments: targetInsts,
        arrangement_style: arrangementStyle,
        richness,
        target_key: targetKey.trim() || undefined,
        target_bpm: Number(targetBPM) > 0 ? Number(targetBPM) : undefined,
        time_signature: timeSig.trim() || undefined,
        mastering_preset: abcPreset,
        custom_instructions: customInstr.trim() || undefined,
        min_duration_sec: rearrangeMinDur > 0 ? rearrangeMinDur : undefined,
      });
      if (res.job) {
        pushABCSnapshot();
        setRearrangedVer({ job: res.job, comp: res.composition });
        setActiveAB('rearranged');
        onJobChange(res.job);
        setAbcTitle(res.job.title);
        setAbcText(res.job.abc);
        onNotify(`Re-arranged into "${res.job.title}" (${res.job.tracks.length} voice(s)).`);
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setAbcError(msg);
      onNotify(msg, true);
    } finally {
      setRearranging(false);
    }
  };

  const switchAB = (which: 'source' | 'original' | 'rearranged') => {
    const el = audioRef.current;
    if (el && (el.currentTime > 0 || !el.paused)) {
      pendingSeekRef.current = {
        time: el.currentTime || 0,
        resume: !el.paused,
      };
    }
    setActiveAB(which);
    if (which === 'source') {
      if (originalVer) {
        onJobChange(originalVer.job);
      }
      return;
    }
    const picked = which === 'original' ? originalVer : rearrangedVer;
    if (picked) {
      onJobChange(picked.job);
      setAbcTitle(picked.job.title);
      setAbcText(picked.job.abc);
    }
  };

  const handlePatchTrack = async (
    track: SynthTrackState,
    patch: Parameters<typeof api.patchSynthTrack>[2],
  ) => {
    if (!activeJob) return;
    setPatchingTrackId(track.track_id);
    try {
      const updated = await api.patchSynthTrack(
        activeJob.job_id,
        track.track_id,
        patch,
        syncTarget || undefined,
      );
      updateActiveJobPreservingPlayback(updated);
      if (syncTarget?.slug) await onRefreshAll();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setPatchingTrackId(null);
    }
  };

  const handleRemix = async (presetOverride?: string, overrides?: { wet?: number; room?: number; warmth?: number }) => {
    if (!activeJob) return;
    const p = presetOverride ?? activeJob.mastering?.preset ?? abcPreset;
    setRemixing(true);
    try {
      const updated = await api.remixSynthJob(
        activeJob.job_id,
        {
          preset: p,
          reverb_wet: overrides?.wet ?? reverbWet,
          room_size: overrides?.room ?? roomSize,
          warmth_db: overrides?.warmth ?? warmthDB,
        },
        syncTarget || undefined,
      );
      updateActiveJobPreservingPlayback(updated);
      if (syncTarget?.slug) await onRefreshAll();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setRemixing(false);
    }
  };

  const activeComp =
    activeAB === 'rearranged' ? rearrangedVer?.comp : originalVer?.comp;
  const sourceAudioUrl = originalVer?.job.source_audio_url || activeJob?.source_audio_url || '';
  const activePlayerSrc =
    activeAB === 'source' && sourceAudioUrl ? sourceAudioUrl : activeJob?.audio_url || '';
  const activeAccuracy = activeJob?.accuracy || originalVer?.job.accuracy;

  return (
    <div {...stylex.props(layoutStyles.sectionStack)}>
      {/* AUDIO / YOUTUBE -> MIDI & ABC TRANSCRIBER + MOOD/INSTRUMENT RE-ARRANGER */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              {sourceType === 'youtube' ? <Youtube size={16} /> : <FileAudio size={16} />}
              <span>Audio / YouTube → Expressive MIDI &amp; ABC 2.1 Transcriber</span>
              <Badge variant="info" label="ONNX 4-Stem + Basic Pitch + DSP" />
            </div>
            <StepStatusPill status={ops.yt_abc || ops.yt_rearrange} />
          </div>

          <StepProgress status={synthesizingYT || ops.yt_abc?.state === 'running' ? ops.yt_abc : ops.yt_rearrange} />

          {/* Source Type & Transcription Quality Mode Toggle */}
          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Button
                variant={sourceType === 'youtube' ? 'primary' : 'secondary'}
                size="sm"
                label="YouTube URL"
                icon={<Youtube size={13} />}
                onClick={() => setSourceType('youtube')}
              />
              <Button
                variant={sourceType === 'file' ? 'primary' : 'secondary'}
                size="sm"
                label="Local Audio / Video"
                icon={<FileAudio size={13} />}
                onClick={() => setSourceType('file')}
              />
            </div>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Button
                variant={transcribeMode === 'accurate' ? 'primary' : 'secondary'}
                size="sm"
                label="Accurate (4-Stem ONNX)"
                icon={<Sparkles size={13} />}
                onClick={() => setTranscribeMode('accurate')}
              />
              <Button
                variant={transcribeMode === 'fast' ? 'primary' : 'secondary'}
                size="sm"
                label="Fast (Single-Pass)"
                icon={<Zap size={13} />}
                onClick={() => setTranscribeMode('fast')}
              />
            </div>
          </div>

          <div {...stylex.props(layoutStyles.grid3)}>
            {sourceType === 'youtube' ? (
              <label {...stylex.props(layoutStyles.field)} style={{ gridColumn: 'span 2' }}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>YouTube Song URL (Cached Locally)</span>
                <input
                  type="url"
                  value={ytUrl}
                  onChange={(e) => setYtUrl(e.target.value)}
                  placeholder="https://www.youtube.com/watch?v=..."
                />
              </label>
            ) : (
              <div {...stylex.props(layoutStyles.field)} style={{ gridColumn: 'span 2' }}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>
                  Local Audio / Video File (WAV, MP3, FLAC, M4A, MP4)
                </span>
                <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
                  <input
                    type="text"
                    value={localFilePath}
                    onChange={(e) => setLocalFilePath(e.target.value)}
                    placeholder="Upload a file or paste absolute local path..."
                    style={{ flex: 1 }}
                  />
                  <label
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: '5px',
                      padding: '6px 10px',
                      borderRadius: '6px',
                      border: '1px solid var(--border-strong)',
                      background: 'var(--surface-2)',
                      fontSize: '12px',
                      cursor: 'pointer',
                      whiteSpace: 'nowrap',
                    }}
                  >
                    <Upload size={13} />
                    <span>{uploadingLocal ? 'Uploading...' : localFileName ? 'Replace File' : 'Upload File'}</span>
                    <input
                      type="file"
                      accept="audio/*,video/*,.wav,.mp3,.flac,.m4a,.mp4,.ogg,.webm"
                      style={{ display: 'none' }}
                      onChange={(e) => void handleLocalAudioUpload(e.target.files?.[0] || null)}
                    />
                  </label>
                </div>
              </div>
            )}
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Mastering Preset</span>
              <select value={ytPreset} onChange={(e) => setYtPreset(e.target.value)}>
                <option value="">Auto (Gemini Post-Pass)</option>
                {presets.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
              </select>
            </label>
          </div>

          <label {...stylex.props(layoutStyles.field)}>
            <span {...stylex.props(layoutStyles.fieldLabel)}>
              Custom Prompt / Direction (optional — guides Gemini instrument, mood &amp; preset mapping)
            </span>
            <input
              type="text"
              value={transcribePrompt}
              onChange={(e) => setTranscribePrompt(e.target.value)}
              placeholder="e.g. Cozy felt piano & upright bass, warm intimate jazz club atmosphere"
            />
          </label>

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
                <span>Start (s):</span>
                <input
                  type="number"
                  min={0}
                  value={ytStartSec}
                  onChange={(e) => setYtStartSec(Math.max(0, Number(e.target.value) || 0))}
                  style={{ width: '70px' }}
                />
              </label>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
                <span>Max Duration (s, 0 = Full Song):</span>
                <input
                  type="number"
                  min={0}
                  max={360}
                  value={ytDurationSec}
                  onChange={(e) => setYtDurationSec(Math.max(0, Math.min(360, Number(e.target.value) || 0)))}
                  style={{ width: '74px' }}
                />
              </label>
            </div>
            <Button
              variant="primary"
              label={
                synthesizingYT
                  ? 'Transcribing Audio → MIDI & ABC...'
                  : transcribeMode === 'accurate'
                    ? 'Transcribe (4-Stem ONNX) → MIDI & ABC'
                    : 'Fast Transcribe → MIDI & ABC'
              }
              icon={<Sparkles size={14} />}
              isLoading={synthesizingYT}
              onClick={handleSynthesizeAudio}
            />
          </div>

          {/* Detected Musical Analysis + Accuracy Metrics Banner */}
          {activeComp && (
            <div
              {...stylex.props(layoutStyles.mutedBox)}
              style={{ display: 'flex', flexDirection: 'column', gap: '6px' }}
            >
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <Badge variant="info" label={`${activeComp.detected_bpm} BPM`} />
                <Badge variant="info" label={`Key: ${activeComp.detected_key}`} />
                {activeComp.meter && <Badge variant="neutral" label={`Meter ${activeComp.meter}`} />}
                {activeComp.mode_used && (
                  <Badge
                    variant="neutral"
                    label={`Engine: ${activeComp.mode_used}${activeComp.cache_hit ? ' (cached)' : ''}${activeComp.elapsed_sec ? ` · ${activeComp.elapsed_sec.toFixed(1)}s` : ''}`}
                  />
                )}
                {activeAccuracy && activeAccuracy.overall_score > 0 && (
                  <>
                    <Badge
                      variant={activeAccuracy.overall_score >= 70 ? 'success' : 'warning'}
                      icon={<Activity size={11} />}
                      label={`Match ${activeAccuracy.overall_score.toFixed(0)}%`}
                    />
                    <Badge
                      variant="neutral"
                      label={`Pitch Chroma ${activeAccuracy.chroma_similarity.toFixed(0)}% · Rhythm Onset ${activeAccuracy.onset_correlation.toFixed(0)}%`}
                    />
                  </>
                )}
              </div>
              {activeComp.chord_summary && (
                <div style={{ fontSize: '12px', color: 'var(--text-muted)' }}>
                  <strong>Chords:</strong> {activeComp.chord_summary}
                </div>
              )}
              {activeComp.sections && activeComp.sections.length > 0 && (
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px' }}>
                  {activeComp.sections.map((sec, idx) => (
                    <span
                      key={`${sec.bar}-${idx}`}
                      style={{
                        fontSize: '11px',
                        padding: '2px 7px',
                        borderRadius: '4px',
                        border: '1px solid var(--border)',
                        background: 'var(--surface)',
                      }}
                    >
                      {sec.label} (b.{sec.bar}–{sec.end_bar})
                    </span>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* Mood / Instrument / Arrangement Transformer */}
          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.sectionStack)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <strong style={{ fontSize: '13px' }}>
                    Alter Mood, Instruments &amp; New Arrangement
                  </strong>
                  <div style={{ display: 'inline-flex', gap: '4px' }}>
                    <button
                      type="button"
                      onClick={() => setRearrangeSource('original')}
                      style={{
                        fontSize: '11px',
                        padding: '2px 8px',
                        borderRadius: '999px',
                        border: '1px solid var(--border)',
                        background: rearrangeSource === 'original' ? 'var(--accent)' : 'var(--surface)',
                        color: rearrangeSource === 'original' ? 'var(--accent-fg)' : 'var(--text)',
                        cursor: 'pointer',
                      }}
                    >
                      From Transcribed
                    </button>
                    <button
                      type="button"
                      onClick={() => setRearrangeSource('scratchpad')}
                      style={{
                        fontSize: '11px',
                        padding: '2px 8px',
                        borderRadius: '999px',
                        border: '1px solid var(--border)',
                        background: rearrangeSource === 'scratchpad' ? 'var(--accent)' : 'var(--surface)',
                        color: rearrangeSource === 'scratchpad' ? 'var(--accent-fg)' : 'var(--text)',
                        cursor: 'pointer',
                      }}
                    >
                      From Scratchpad
                    </button>
                  </div>
                </div>
                {(sourceAudioUrl || (originalVer && rearrangedVer)) && (
                  <div {...stylex.props(layoutStyles.rowWrap)}>
                    {sourceAudioUrl && (
                      <Button
                        variant={activeAB === 'source' ? 'primary' : 'secondary'}
                        size="sm"
                        label="1. Source Audio"
                        onClick={() => switchAB('source')}
                      />
                    )}
                    {originalVer && (
                      <Button
                        variant={activeAB === 'original' ? 'primary' : 'secondary'}
                        size="sm"
                        label={originalVer.job.source_mode === 'midi' ? '2. Transcribed MIDI' : '2. Original ABC'}
                        onClick={() => switchAB('original')}
                      />
                    )}
                    {rearrangedVer && (
                      <Button
                        variant={activeAB === 'rearranged' ? 'primary' : 'secondary'}
                        size="sm"
                        label="3. Re-Arranged ABC"
                        onClick={() => switchAB('rearranged')}
                      />
                    )}
                  </div>
                )}
              </div>

              <div {...stylex.props(layoutStyles.grid2)}>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>New Mood / Atmosphere</span>
                  <input
                    type="text"
                    value={moodAlt}
                    onChange={(e) => setMoodAlt(e.target.value)}
                    placeholder="e.g. Rainy Noir Jazz, Cozy Café Rhodes, Dreamy Ambient..."
                  />
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px', marginTop: '4px' }}>
                    {MOOD_CHIPS.map((m) => (
                      <button
                        key={m}
                        type="button"
                        onClick={() => setMoodAlt(m)}
                        style={{
                          fontSize: '11px',
                          padding: '2px 7px',
                          borderRadius: '999px',
                          border: '1px solid var(--border)',
                          background: moodAlt === m ? 'var(--accent)' : 'var(--surface)',
                          color: moodAlt === m ? 'var(--accent-fg)' : 'var(--text)',
                          cursor: 'pointer',
                        }}
                      >
                        {m}
                      </button>
                    ))}
                  </div>
                </label>

                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Arrangement Style &amp; Density</span>
                  <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
                    <select
                      value={arrangementStyle}
                      onChange={(e) => setArrangementStyle(e.target.value)}
                      style={{ flex: 1 }}
                    >
                      {ARRANGEMENT_STYLES.map((st) => (
                        <option key={st} value={st}>
                          {st}
                        </option>
                      ))}
                    </select>
                    {STYLE_PRESET_DEFAULTS[arrangementStyle] && (
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Use Style Instruments"
                        onClick={() => applyStyleDefaults(arrangementStyle)}
                      />
                    )}
                  </div>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px', marginTop: '6px', alignItems: 'center' }}>
                    <span style={{ fontSize: '11px', color: 'var(--text-muted)', marginRight: '2px' }}>Richness:</span>
                    {RICHNESS_OPTIONS.map((opt) => (
                      <button
                        key={opt.id}
                        type="button"
                        onClick={() => setRichness(opt.id)}
                        style={{
                          fontSize: '11px',
                          padding: '2px 8px',
                          borderRadius: '999px',
                          border: '1px solid var(--border)',
                          background: richness === opt.id ? 'var(--accent)' : 'var(--surface)',
                          color: richness === opt.id ? 'var(--accent-fg)' : 'var(--text)',
                          cursor: 'pointer',
                        }}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                  <div {...stylex.props(layoutStyles.grid3)} style={{ marginTop: '6px' }}>
                    <input
                      type="text"
                      placeholder="Key (opt)"
                      value={targetKey}
                      onChange={(e) => setTargetKey(e.target.value)}
                    />
                    <input
                      type="number"
                      placeholder="BPM (opt)"
                      value={targetBPM}
                      onChange={(e) => setTargetBPM(e.target.value)}
                    />
                    <input
                      type="text"
                      placeholder="Meter (e.g. 3/4)"
                      value={timeSig}
                      onChange={(e) => setTimeSig(e.target.value)}
                    />
                  </div>
                </label>
              </div>

              <div {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Target Instruments (Multi-Select + Custom)</span>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: '5px' }}>
                  {INSTRUMENT_CHIPS.map((inst) => {
                    const active = selectedInstruments.includes(inst);
                    return (
                      <button
                        key={inst}
                        type="button"
                        onClick={() => toggleInstrument(inst)}
                        style={{
                          fontSize: '11.5px',
                          padding: '4px 9px',
                          borderRadius: '6px',
                          border: '1px solid var(--border-strong)',
                          background: active ? 'var(--accent)' : 'var(--surface)',
                          color: active ? 'var(--accent-fg)' : 'var(--text)',
                          cursor: 'pointer',
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        {active ? '✓ ' : ''}
                        {inst}
                      </button>
                    );
                  })}
                </div>
                <div {...stylex.props(layoutStyles.grid2)} style={{ marginTop: '6px' }}>
                  <input
                    type="text"
                    placeholder="Extra custom instruments (comma-separated, e.g. Harp, Muted Trumpet)"
                    value={customInstruments}
                    onChange={(e) => setCustomInstruments(e.target.value)}
                  />
                  <input
                    type="text"
                    placeholder="Custom Prompt / Arrangement Instructions (e.g. walking bassline, bossa groove)"
                    value={customInstr}
                    onChange={(e) => setCustomInstr(e.target.value)}
                  />
                </div>
                <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: '8px', marginTop: '6px' }}>
                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
                    <span>Min Song Duration (s, 0 = natural):</span>
                    <input
                      type="number"
                      min={0}
                      max={600}
                      value={rearrangeMinDur}
                      onChange={(e) => setRearrangeMinDur(Math.max(0, Math.min(600, Number(e.target.value) || 0)))}
                      style={{ width: '74px' }}
                    />
                  </label>
                  {[0, 60, 120, 180, 240].map((sec) => (
                    <button
                      key={sec}
                      type="button"
                      onClick={() => setRearrangeMinDur(sec)}
                      style={{
                        fontSize: '11px',
                        padding: '2px 8px',
                        borderRadius: '999px',
                        border: '1px solid var(--border)',
                        background: rearrangeMinDur === sec ? 'var(--accent)' : 'var(--surface)',
                        color: rearrangeMinDur === sec ? 'var(--accent-fg)' : 'var(--text)',
                        cursor: 'pointer',
                      }}
                    >
                      {sec === 0 ? 'Natural' : `${sec}s`}
                    </button>
                  ))}
                </div>
              </div>

              <div {...stylex.props(layoutStyles.rowBetween)}>
                <span {...stylex.props(layoutStyles.smallText)}>
                  {activeComp
                    ? `Detected: ${activeComp.detected_bpm} BPM · ${activeComp.detected_key} · ${activeComp.mood_summary}`
                    : 'Synthesize a YouTube URL above or paste ABC below, then re-arrange.'}
                </span>
                <Button
                  variant="primary"
                  label={rearranging ? 'Re-Arranging into New ABC...' : 'Re-Arrange into New ABC & Render'}
                  icon={<Wand2 size={14} />}
                  isLoading={rearranging}
                  onClick={handleRearrange}
                />
              </div>
            </div>
          </div>
        </div>
      </Card>

      {/* QUICK ABC SCRATCHPAD & DEMO LOADER */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <Music2 size={16} />
              <span>ABC 2.1 Scratchpad &amp; Demo Loader</span>
            </div>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              {abcText.trim() && (
                <Button
                  variant="secondary"
                  size="sm"
                  label="Download .abc"
                  icon={<Download size={12} />}
                  onClick={() => downloadABCFile(abcTitle, abcText)}
                />
              )}
              {samples.length > 0 && (
                <select
                  aria-label="Load Demo ABC"
                  value={selectedSampleId}
                  onChange={(e) => handleLoadSample(e.target.value)}
                >
                  {samples.map((s) => (
                    <option key={s.id} value={s.id}>
                      Demo: {s.name}
                    </option>
                  ))}
                </select>
              )}
            </div>
          </div>

          <div {...stylex.props(layoutStyles.grid3)}>
            <label {...stylex.props(layoutStyles.field)} style={{ gridColumn: 'span 2' }}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Session Title</span>
              <input
                type="text"
                value={abcTitle}
                onChange={(e) => setAbcTitle(e.target.value)}
              />
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Mastering Preset</span>
              <select value={abcPreset} onChange={(e) => setAbcPreset(e.target.value)}>
                {presets.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
              </select>
            </label>
          </div>

          {/* SAVED PROJECT ABC NOTATION LIBRARY */}
          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.sectionStack)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <FolderOpen size={14} />
                  <strong style={{ fontSize: '13px' }}>Saved Project ABC Scores</strong>
                  <Badge
                    variant="neutral"
                    label={`${projectScores.length} saved`}
                  />
                  {loadedScoreId && <Badge variant="success" label="Editing Saved Score" />}
                </div>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <select
                    aria-label="Select project for saved ABC scores"
                    value={selectedProjectSlug}
                    onChange={(e) => setSelectedProjectSlug(e.target.value)}
                    style={{ minWidth: '185px' }}
                  >
                    {topProjects.length === 0 && <option value="">No project folders yet</option>}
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
                    isDisabled={!selectedProjectSlug}
                    onClick={() => void fetchProjectScores(selectedProjectSlug)}
                  />
                </div>
              </div>

              {projectScores.length === 0 ? (
                <div {...stylex.props(layoutStyles.smallText)}>
                  No ABC scores saved in this project yet. Save your ABC notation below to reload, recreate, or adjust it later.
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '6px', maxHeight: '210px', overflowY: 'auto' }}>
                  {projectScores.map((sc) => {
                    const isLoaded = loadedScoreId === sc.id;
                    const revs = sc.revisions || [];
                    return (
                      <div
                        key={sc.id}
                        style={{
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'space-between',
                          gap: '8px',
                          flexWrap: 'wrap',
                          padding: '6px 8px',
                          borderRadius: '6px',
                          border: `1px solid ${isLoaded ? 'var(--accent)' : 'var(--border)'}`,
                          background: 'var(--surface)',
                        }}
                      >
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', flexWrap: 'wrap', minWidth: 0 }}>
                          <strong style={{ fontSize: '12.5px' }}>{sc.title || sc.filename}</strong>
                          {sc.bpm ? <Badge variant="neutral" label={`${sc.bpm} BPM`} /> : null}
                          {sc.key ? <Badge variant="neutral" label={sc.key} /> : null}
                          {sc.arrangement_style ? (
                            <Badge variant="info" label={`${sc.arrangement_style}${sc.richness ? ` · ${sc.richness}` : ''}`} />
                          ) : null}
                          {revs.length > 0 && (
                            <Badge variant="neutral" icon={<History size={10} />} label={`${revs.length + 1} vers`} />
                          )}
                        </div>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '4px', flexWrap: 'wrap' }}>
                          {revs.length > 0 && (
                            <select
                              aria-label={`Load revision for ${sc.title}`}
                              value=""
                              onChange={(e) => {
                                const idx = Number(e.target.value);
                                if (!Number.isNaN(idx)) handleLoadSavedScore(sc, idx);
                              }}
                              style={{ fontSize: '11px', maxWidth: '130px' }}
                            >
                              <option value="">Revisions ({revs.length})</option>
                              {revs.map((rv, rIdx) => (
                                <option key={rIdx} value={rIdx}>
                                  v{rIdx + 1}: {rv.note || new Date(rv.timestamp).toLocaleTimeString()}
                                </option>
                              ))}
                            </select>
                          )}
                          <Button
                            variant={isLoaded ? 'primary' : 'secondary'}
                            size="sm"
                            label={isLoaded ? 'Reload' : 'Load'}
                            onClick={() => handleLoadSavedScore(sc)}
                          />
                          <Button
                            variant="ghost"
                            size="sm"
                            label=".abc"
                            icon={<Download size={11} />}
                            onClick={() => downloadABCFile(sc.title || sc.filename, sc.abc)}
                          />
                          <Button
                            variant="ghost"
                            size="sm"
                            label=""
                            icon={<Trash2 size={12} />}
                            isLoading={deletingScoreId === sc.id}
                            onClick={() => void handleDeleteSavedScore(sc.id, sc.title)}
                          />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>

          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.sectionStack)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <strong style={{ fontSize: '13px' }}>
                  AI Generate ABC 2.1 from Custom Prompt
                </strong>
                <StepStatusPill status={ops.abc_generate} />
              </div>
              <StepProgress status={generatingABC ? ops.abc_generate : undefined} />
              <div {...stylex.props(layoutStyles.grid2)}>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Style Blueprint</span>
                  <div style={{ display: 'flex', gap: '6px', alignItems: 'center' }}>
                    <select
                      value={arrangementStyle}
                      onChange={(e) => setArrangementStyle(e.target.value)}
                      style={{ flex: 1 }}
                    >
                      {ARRANGEMENT_STYLES.map((st) => (
                        <option key={st} value={st}>
                          {st}
                        </option>
                      ))}
                    </select>
                    {STYLE_PRESET_DEFAULTS[arrangementStyle] && (
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Apply Ensemble"
                        onClick={() => applyStyleDefaults(arrangementStyle)}
                      />
                    )}
                  </div>
                </label>
                <div {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Orchestration Richness</span>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '5px', alignItems: 'center', marginTop: '4px' }}>
                    {RICHNESS_OPTIONS.map((opt) => (
                      <button
                        key={opt.id}
                        type="button"
                        onClick={() => setRichness(opt.id)}
                        style={{
                          fontSize: '11.5px',
                          padding: '4px 10px',
                          borderRadius: '999px',
                          border: '1px solid var(--border)',
                          background: richness === opt.id ? 'var(--accent)' : 'var(--surface)',
                          color: richness === opt.id ? 'var(--accent-fg)' : 'var(--text)',
                          cursor: 'pointer',
                        }}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                </div>
              </div>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Custom Prompt</span>
                <textarea
                  rows={2}
                  value={genPrompt}
                  onChange={(e) => setGenPrompt(e.target.value)}
                  placeholder="Describe the song to compose (e.g. Snowy late-night jazz ballad in D minor with warm Rhodes, upright bass, and soft brushed drums, gentle climax in the middle)..."
                />
              </label>
              <div {...stylex.props(layoutStyles.grid3)}>
                <input
                  type="text"
                  placeholder="Key (opt, e.g. Dm)"
                  value={genKey}
                  onChange={(e) => setGenKey(e.target.value)}
                />
                <input
                  type="number"
                  placeholder="BPM (opt, e.g. 76)"
                  value={genBPM}
                  onChange={(e) => setGenBPM(e.target.value)}
                />
                <input
                  type="text"
                  placeholder="Meter (opt, e.g. 3/4)"
                  value={genMeter}
                  onChange={(e) => setGenMeter(e.target.value)}
                />
              </div>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: '6px' }}>
                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
                    <span>Min Duration (s):</span>
                    <input
                      type="number"
                      min={0}
                      max={600}
                      value={genMinDur}
                      onChange={(e) => setGenMinDur(Math.max(0, Math.min(600, Number(e.target.value) || 0)))}
                      style={{ width: '72px' }}
                    />
                  </label>
                  {[0, 60, 120, 180, 240].map((sec) => (
                    <button
                      key={sec}
                      type="button"
                      onClick={() => setGenMinDur(sec)}
                      style={{
                        fontSize: '11px',
                        padding: '2px 8px',
                        borderRadius: '999px',
                        border: '1px solid var(--border)',
                        background: genMinDur === sec ? 'var(--accent)' : 'var(--surface)',
                        color: genMinDur === sec ? 'var(--accent-fg)' : 'var(--text)',
                        cursor: 'pointer',
                      }}
                    >
                      {sec === 0 ? 'Natural' : `${sec}s`}
                    </button>
                  ))}
                </div>
                <Button
                  variant="primary"
                  size="sm"
                  label={generatingABC ? 'Generating ABC...' : 'Generate ABC from Prompt & Render'}
                  icon={<Sparkles size={13} />}
                  isLoading={generatingABC}
                  onClick={() => void handleGenerateFromPrompt()}
                />
              </div>
            </div>
          </div>

          {/* ITERATIVE PROMPT REFINEMENT FOR CURRENT ABC */}
          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.sectionStack)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <strong style={{ fontSize: '13px' }}>
                  Adjust / Refine Current ABC with Prompt
                </strong>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  {abcUndoStack.length > 0 && (
                    <Button
                      variant="ghost"
                      size="sm"
                      label={`Undo Edit (${abcUndoStack.length})`}
                      icon={<RotateCcw size={12} />}
                      onClick={handleUndoABCEdit}
                    />
                  )}
                  <StepStatusPill status={ops.abc_refine} />
                </div>
              </div>
              <StepProgress status={refiningABC ? ops.abc_refine : undefined} />
              <textarea
                rows={2}
                value={refineInstruction}
                onChange={(e) => setRefineInstruction(e.target.value)}
                placeholder="Tell Gemini how to improve or adjust the current ABC (e.g. 'Add a flute counter-melody during rests, richer 9th chords, crescendo to bar 17 climax, and brushed drums')..."
              />
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '5px' }}>
                {REFINE_CHIPS.map((chip) => (
                  <button
                    key={chip.label}
                    type="button"
                    onClick={() => setRefineInstruction(chip.instruction)}
                    style={{
                      fontSize: '11px',
                      padding: '3px 8px',
                      borderRadius: '999px',
                      border: '1px solid var(--border)',
                      background: refineInstruction === chip.instruction ? 'var(--accent)' : 'var(--surface)',
                      color: refineInstruction === chip.instruction ? 'var(--accent-fg)' : 'var(--text)',
                      cursor: 'pointer',
                    }}
                  >
                    {chip.label}
                  </button>
                ))}
              </div>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
                    <input
                      type="checkbox"
                      checked={refinePreserve}
                      onChange={(e) => setRefinePreserve(e.target.checked)}
                    />
                    <span>Preserve core melody &amp; structure</span>
                  </label>
                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
                    <input
                      type="checkbox"
                      checked={refineRender}
                      onChange={(e) => setRefineRender(e.target.checked)}
                    />
                    <span>Render audio immediately</span>
                  </label>
                </div>
                <Button
                  variant="primary"
                  size="sm"
                  label={refiningABC ? 'Adjusting ABC...' : 'Adjust ABC with Prompt'}
                  icon={<Wand2 size={13} />}
                  isLoading={refiningABC}
                  onClick={() => void handleRefineABC()}
                />
              </div>
            </div>
          </div>

          <label {...stylex.props(layoutStyles.field)}>
            <span {...stylex.props(layoutStyles.fieldLabel)}>ABC 2.1 Score</span>
            <textarea
              rows={9}
              value={abcText}
              onChange={(e) => setAbcText(e.target.value)}
              style={{ fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', fontSize: '12px' }}
              placeholder="Paste ABC 2.1 notation here..."
            />
          </label>

          {abcError && (
            <div {...stylex.props(layoutStyles.errBox)}>
              <strong>abc2midi / ABC Validation Error:</strong> {abcError}
            </div>
          )}

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <input
                type="text"
                placeholder="Project name to save (optional)"
                value={saveAlbumName}
                onChange={(e) => setSaveAlbumName(e.target.value)}
                style={{ width: '210px' }}
              />
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: '5px', fontSize: '12px' }}>
                <span>Min Dur (s):</span>
                <input
                  type="number"
                  min={0}
                  max={600}
                  value={scratchMinDur}
                  onChange={(e) => setScratchMinDur(Math.max(0, Math.min(600, Number(e.target.value) || 0)))}
                  style={{ width: '66px' }}
                />
              </label>
              <Button
                variant="secondary"
                size="sm"
                label={savingABCOnly ? 'Saving...' : loadedScoreId ? 'Update Saved ABC' : 'Save ABC Only'}
                icon={<Save size={13} />}
                isLoading={savingABCOnly}
                onClick={() => void handleSaveABCScore(false)}
              />
              {loadedScoreId && (
                <Button
                  variant="ghost"
                  size="sm"
                  label="Save New Copy"
                  isLoading={savingABCOnly}
                  onClick={() => void handleSaveABCScore(true)}
                />
              )}
              <Button
                variant="secondary"
                size="sm"
                label="Render & Save to Project"
                icon={<Save size={13} />}
                isLoading={renderingABC}
                onClick={() => handleRenderScratchpad(saveAlbumName || abcTitle || 'ABC Sessions')}
              />
            </div>
            <Button
              variant="primary"
              label={renderingABC ? 'Rendering Stems...' : 'Render ABC'}
              icon={<Music2 size={14} />}
              isLoading={renderingABC}
              onClick={() => handleRenderScratchpad('')}
            />
          </div>
        </div>
      </Card>

      {/* ACTIVE SYNTH JOB: PLAYER, LIVE MASTERING & PER-TRACK SOUND REPLACEMENT MIXER */}
      {activeJob && (
        <Card>
          <div {...stylex.props(layoutStyles.cardBody)}>
            <div {...stylex.props(layoutStyles.stepHeader)}>
              <div {...stylex.props(layoutStyles.stepTitleRow)}>
                <Sliders size={16} />
                <span>Sound Replacement Mixer &amp; Mastering — {activeJob.title}</span>
                <Badge
                  variant="neutral"
                  label={`${activeJob.tracks.length} voice(s) · ${activeJob.duration_sec.toFixed(1)}s · 48 kHz${activeJob.source_mode === 'midi' ? ' · Direct MIDI' : ''}`}
                />
                {activeJob.accuracy && activeJob.accuracy.overall_score > 0 && (
                  <Badge
                    variant={activeJob.accuracy.overall_score >= 70 ? 'success' : 'warning'}
                    icon={<Activity size={11} />}
                    label={`Match ${activeJob.accuracy.overall_score.toFixed(0)}%`}
                  />
                )}
              </div>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <input
                  type="text"
                  placeholder="Project folder name..."
                  value={saveAlbumName}
                  onChange={(e) => setSaveAlbumName(e.target.value)}
                  style={{ width: '175px' }}
                />
                <Button
                  variant="primary"
                  size="sm"
                  label={savingToProject ? 'Saving...' : 'Save to Project'}
                  icon={<Save size={12} />}
                  isLoading={savingToProject}
                  onClick={() => void handleSaveActiveJobToProject()}
                />
                {activeJob.abc && (
                  <Button
                    variant="secondary"
                    size="sm"
                    label="ABC"
                    icon={<Download size={12} />}
                    onClick={() => downloadABCFile(activeJob.title, activeJob.abc)}
                  />
                )}
                <a
                  href={`/api/synth/jobs/${encodeURIComponent(activeJob.job_id)}/audio`}
                  download={`${activeJob.job_id}.wav`}
                  style={{ textDecoration: 'none' }}
                >
                  <Button variant="secondary" size="sm" label="Master WAV" icon={<Download size={12} />} />
                </a>
                {activeJob.midi_url && (
                  <a
                    href={activeJob.midi_url}
                    download={`${activeJob.job_id}.mid`}
                    style={{ textDecoration: 'none' }}
                  >
                    <Button variant="secondary" size="sm" label="MIDI" icon={<Download size={12} />} />
                  </a>
                )}
                <a
                  href={`/api/synth/jobs/${encodeURIComponent(activeJob.job_id)}/export.zip`}
                  download={`${activeJob.job_id}.zip`}
                  style={{ textDecoration: 'none' }}
                >
                  <Button variant="secondary" size="sm" label="Stems ZIP" icon={<Download size={12} />} />
                </a>
              </div>
            </div>

            {sourceAudioUrl && (
              <div {...stylex.props(layoutStyles.rowBetween)} style={{ padding: '4px 8px', background: 'var(--surface-2)', borderRadius: '6px' }}>
                <span style={{ fontSize: '12px' }}>
                  <strong>3-Way A/B Audition (position-synced):</strong>{' '}
                  {activeAB === 'source' ? 'Playing Original Source Audio' : activeAB === 'rearranged' ? 'Playing Re-Arranged ABC Synth' : 'Playing Transcribed MIDI Synth'}
                </span>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Button
                    variant={activeAB === 'source' ? 'primary' : 'secondary'}
                    size="sm"
                    label="Source"
                    onClick={() => switchAB('source')}
                  />
                  <Button
                    variant={activeAB === 'original' ? 'primary' : 'secondary'}
                    size="sm"
                    label="Transcribed"
                    onClick={() => switchAB('original')}
                  />
                  {rearrangedVer && (
                    <Button
                      variant={activeAB === 'rearranged' ? 'primary' : 'secondary'}
                      size="sm"
                      label="Re-Arranged"
                      onClick={() => switchAB('rearranged')}
                    />
                  )}
                </div>
              </div>
            )}

            <audio
              ref={audioRef}
              controls
              src={activePlayerSrc}
              onLoadedMetadata={handleAudioLoadedMetadata}
              style={{ width: '100%', height: '38px' }}
            />

            {auditionStemUrl && (
              <div {...stylex.props(layoutStyles.rowBetween)} style={{ padding: '6px 8px', background: 'var(--surface-2)', borderRadius: '6px' }}>
                <span style={{ fontSize: '12px' }}>Solo Stem Preview:</span>
                <audio controls autoPlay src={auditionStemUrl} style={{ height: '30px', flex: 1 }} />
              </div>
            )}

            {/* Instant Mastering Rack (0 stem renders, ~300 ms) */}
            <div {...stylex.props(layoutStyles.mutedBox)}>
              <div {...stylex.props(layoutStyles.rowBetween)} style={{ marginBottom: '8px' }}>
                <strong style={{ fontSize: '12.5px' }}>
                  Instant Mastering Rack (0 stem renders · ~300 ms)
                </strong>
                {remixing && <Spinner label="Remixing master" />}
              </div>
              <div {...stylex.props(layoutStyles.grid2)}>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Preset</span>
                  <select
                    value={activeJob.mastering?.preset || abcPreset}
                    onChange={(e) => void handleRemix(e.target.value)}
                  >
                    {presets.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.label}
                      </option>
                    ))}
                  </select>
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Reverb Wet ({Math.round(reverbWet * 100)}%)
                  </span>
                  <input
                    type="range"
                    min={0}
                    max={0.75}
                    step={0.02}
                    value={reverbWet}
                    onChange={(e) => setReverbWet(Number(e.target.value))}
                    onMouseUp={() => void handleRemix()}
                    onTouchEnd={() => void handleRemix()}
                  />
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Room Size ({Math.round(roomSize * 100)}%)
                  </span>
                  <input
                    type="range"
                    min={0.1}
                    max={1.0}
                    step={0.05}
                    value={roomSize}
                    onChange={(e) => setRoomSize(Number(e.target.value))}
                    onMouseUp={() => void handleRemix()}
                    onTouchEnd={() => void handleRemix()}
                  />
                </label>
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Warmth Shelf ({warmthDB.toFixed(1)} dB)
                  </span>
                  <input
                    type="range"
                    min={-8}
                    max={3}
                    step={0.5}
                    value={warmthDB}
                    onChange={(e) => setWarmthDB(Number(e.target.value))}
                    onMouseUp={() => void handleRemix()}
                    onTouchEnd={() => void handleRemix()}
                  />
                </label>
              </div>
            </div>

            {/* Per-Track Sound Replacement Strips */}
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              {activeJob.tracks.map((tr) => {
                const isBusy = patchingTrackId === tr.track_id;
                return (
                  <div
                    key={tr.track_id}
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: '8px',
                      padding: '10px',
                      borderRadius: '6px',
                      border: '1px solid var(--border)',
                      backgroundColor: 'var(--surface-2)',
                    }}
                  >
                    <div {...stylex.props(layoutStyles.rowBetween)}>
                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        <span
                          style={{
                            width: '10px',
                            height: '10px',
                            borderRadius: '50%',
                            backgroundColor: tr.color,
                            display: 'inline-block',
                          }}
                        />
                        <strong style={{ fontSize: '13px' }}>{tr.name}</strong>
                        <Badge variant="neutral" label={`${tr.notes?.length || 0} notes`} />
                        {tr.silent_warning && (
                          <Badge
                            variant="warning"
                            icon={<AlertTriangle size={11} />}
                            label="Silent stem — try +12 / -12 octave transpose"
                          />
                        )}
                        {isBusy && <Spinner label={`Re-rendering ${tr.name}`} />}
                      </div>

                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        <Button
                          variant={tr.muted ? 'destructive' : 'secondary'}
                          size="sm"
                          label="M"
                          onClick={() => void handlePatchTrack(tr, { muted: !tr.muted })}
                        />
                        <Button
                          variant={tr.solo ? 'primary' : 'secondary'}
                          size="sm"
                          label="S"
                          onClick={() => void handlePatchTrack(tr, { solo: !tr.solo })}
                        />
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Stem"
                          icon={<Volume2 size={12} />}
                          onClick={() =>
                            setAuditionStemUrl(
                              `/api/synth/jobs/${encodeURIComponent(activeJob.job_id)}/stems/${tr.track_id}/audio?v=${activeJob.version}`,
                            )
                          }
                        />
                      </div>
                    </div>

                    <div {...stylex.props(layoutStyles.grid2)}>
                      <label {...stylex.props(layoutStyles.field)} style={{ gridColumn: 'span 2' }}>
                        <span {...stylex.props(layoutStyles.fieldLabel)}>Instrument Sound</span>
                        <select
                          value={tr.sound_id}
                          disabled={isBusy}
                          onChange={(e) => void handlePatchTrack(tr, { sound_id: e.target.value })}
                        >
                          {!sounds.some((s) => s.id === tr.sound_id) && (
                            <option value={tr.sound_id}>{tr.sound_id}</option>
                          )}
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
                            <optgroup label="● FluidSynth SoundFonts (GM 0–127 + Drums)">
                              {sf2Sounds.map((s) => (
                                <option key={s.id} value={s.id}>
                                  {s.name}
                                </option>
                              ))}
                            </optgroup>
                          )}
                        </select>
                      </label>

                      <div {...stylex.props(layoutStyles.field)}>
                        <span {...stylex.props(layoutStyles.fieldLabel)}>
                          Transpose ({tr.transpose >= 0 ? `+${tr.transpose}` : tr.transpose} st)
                        </span>
                        <div style={{ display: 'flex', gap: '4px' }}>
                          <Button
                            variant="secondary"
                            size="sm"
                            label="-12"
                            isDisabled={isBusy}
                            onClick={() => void handlePatchTrack(tr, { transpose: tr.transpose - 12 })}
                          />
                          <Button
                            variant="secondary"
                            size="sm"
                            label="0"
                            isDisabled={isBusy}
                            onClick={() => void handlePatchTrack(tr, { transpose: 0 })}
                          />
                          <Button
                            variant="secondary"
                            size="sm"
                            label="+12"
                            isDisabled={isBusy}
                            onClick={() => void handlePatchTrack(tr, { transpose: tr.transpose + 12 })}
                          />
                        </div>
                      </div>

                      <div {...stylex.props(layoutStyles.field)}>
                        <span {...stylex.props(layoutStyles.fieldLabel)}>
                          Gain {tr.gain_db.toFixed(1)} dB · Pan {tr.pan.toFixed(2)}
                        </span>
                        <div style={{ display: 'flex', gap: '6px' }}>
                          <input
                            type="range"
                            min={-24}
                            max={12}
                            step={0.5}
                            aria-label={`${tr.name} gain`}
                            defaultValue={tr.gain_db}
                            onMouseUp={(e) =>
                              void handlePatchTrack(tr, {
                                gain_db: Number((e.target as HTMLInputElement).value),
                              })
                            }
                          />
                          <input
                            type="range"
                            min={-1}
                            max={1}
                            step={0.05}
                            aria-label={`${tr.name} pan`}
                            defaultValue={tr.pan}
                            onMouseUp={(e) =>
                              void handlePatchTrack(tr, {
                                pan: Number((e.target as HTMLInputElement).value),
                              })
                            }
                          />
                        </div>
                      </div>
                    </div>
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
