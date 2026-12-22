import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Badge, Button, Card } from './ui';
import {
  Download,
  Pause,
  Play,
  Plus,
  Repeat,
  Save,
  Scissors,
  Sliders,
  Square,
  Trash2,
  Upload,
  Youtube,
} from 'lucide-react';
import { api } from '../api';
import { DAWAudioEngine } from '../daw/audioEngine';
import { WaveformCanvas } from '../daw/WaveformCanvas';
import type {
  DAWClip,
  DAWClipOption,
  DAWMasterFX,
  DAWProjectSession,
  DAWTrack,
  DAWTrackFX,
  ProjectState,
} from '../types';

const CLIP_COLORS = ['#5b8def', '#3fb984', '#c98a3b', '#a970ff', '#e06c75', '#4db6ac'];
const EMPTY_PEAKS: number[] = [];

function neutralTrackFX(): DAWTrackFX {
  return {
    high_pass_hz: 20,
    low_pass_hz: 20000,
    eq_low_db: 0,
    eq_mid_db: 0,
    eq_high_db: 0,
    comp_threshold_db: -12,
    comp_ratio: 1,
    reverb_mix: 0,
  };
}

function neutralMasterFX(): DAWMasterFX {
  return {
    ...neutralTrackFX(),
    comp_threshold_db: -8,
    volume_db: 0,
    normalize_lufs: true,
  };
}

function formatTimecode(sec: number): string {
  const s = Math.max(0, sec);
  const mins = Math.floor(s / 60);
  const rem = s - mins * 60;
  return `${String(mins).padStart(2, '0')}:${rem.toFixed(1).padStart(4, '0')}`;
}

export const StudioDAWTab = React.memo(function StudioDAWTab({
  projects,
  selectedSlug,
  onSelectSlug,
  onReloadProjects,
  onOpenYouTube,
  onNotify,
}: {
  projects: ProjectState[];
  selectedSlug: string;
  onSelectSlug: (slug: string) => void;
  onReloadProjects: () => Promise<void>;
  onOpenYouTube: (slug: string) => void;
  onNotify: (msg: string, isErr?: boolean) => void;
}) {
  const activeSlug = selectedSlug || projects[0]?.slug || '';
  const engineRef = useRef<DAWAudioEngine | null>(null);
  if (!engineRef.current) {
    engineRef.current = new DAWAudioEngine();
  }

  const [session, setSession] = useState<DAWProjectSession | null>(null);
  const [availableClips, setAvailableClips] = useState<DAWClipOption[]>([]);
  const [peaksByFile, setPeaksByFile] = useState<Record<string, number[]>>({});
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [dirty, setDirty] = useState(false);

  // Transport & Timeline View
  const [playing, setPlaying] = useState(false);
  const [playheadSec, setPlayheadSec] = useState(0);
  const [meterL, setMeterL] = useState(0);
  const [meterR, setMeterR] = useState(0);
  const [pxPerSec, setPxPerSec] = useState(14);
  const [loopEnabled, setLoopEnabled] = useState(false);
  const [loopStart, setLoopStart] = useState(0);
  const [loopEnd, setLoopEnd] = useState(30);

  // Selection & Inspector
  const [selectedClipId, setSelectedClipId] = useState<string>('');
  const [fxTarget, setFxTarget] = useState<'master' | string>('master');
  const [showInspector, setShowInspector] = useState(true);

  // Native <dialog> Modals
  const bounceDialogRef = useRef<HTMLDialogElement | null>(null);

  const [bounceTargetProj, setBounceTargetProj] = useState('');
  const [bounceFilename, setBounceFilename] = useState('01 - Master Bounce.wav');
  const [bounceNormalize, setBounceNormalize] = useState(true);
  const [bouncing, setBouncing] = useState(false);
  const [lastExportedSlug, setLastExportedSlug] = useState('');

  const dragRef = useRef<{
    kind: 'move' | 'trim-left' | 'trim-right';
    clipId: string;
    trackId: string;
    startX: number;
    origStart: number;
    origOffset: number;
    origDur: number;
    sourceDur: number;
  } | null>(null);

  useEffect(() => {
    return () => {
      engineRef.current?.dispose();
    };
  }, []);

  const loadPeaksForFiles = useCallback(async (slug: string, filenames: string[]) => {
    const unique = Array.from(new Set(filenames.filter(Boolean)));
    await Promise.all(
      unique.map(async (fn) => {
        try {
          const res = await api.getDAWPeaks(slug, fn);
          setPeaksByFile((prev) => ({ ...prev, [fn]: res.peaks || [] }));
        } catch {
          // non-fatal
        }
      }),
    );
  }, []);

  const loadSession = useCallback(
    async (slug: string) => {
      if (!slug) {
        setSession(null);
        setAvailableClips([]);
        return;
      }
      engineRef.current?.stop();
      setPlaying(false);
      setPlayheadSec(0);
      setLoading(true);
      try {
        const bundle = await api.getDAWSession(slug);
        setSession(bundle.session);
        setAvailableClips(bundle.available_clips || []);
        setDirty(false);
        const firstClip = bundle.session.tracks[0]?.clips[0];
        setSelectedClipId(firstClip?.id || '');
        setBounceTargetProj(bundle.session.project_name);
        setBounceFilename(`01 - ${bundle.session.project_name} Mix.wav`);
        const allFiles = [
          ...(bundle.available_clips || []).map((c) => c.filename),
          ...bundle.session.tracks.flatMap((t) => t.clips.map((c) => c.source_file)),
        ];
        void loadPeaksForFiles(slug, allFiles);
      } catch (e) {
        onNotify(e instanceof Error ? e.message : String(e), true);
      } finally {
        setLoading(false);
      }
    },
    [loadPeaksForFiles, onNotify],
  );

  const loadedSlugRef = useRef<string>('');

  useEffect(() => {
    if (activeSlug && loadedSlugRef.current !== activeSlug) {
      loadedSlugRef.current = activeSlug;
      void loadSession(activeSlug);
    }
  }, [activeSlug, loadSession]);

  // Live mix updates to Web Audio graph
  useEffect(() => {
    if (session) {
      engineRef.current?.updateMixState(session);
    }
  }, [session]);

  const sessionRef = useRef(session);
  sessionRef.current = session;

  const mutateSession = useCallback((fn: (prev: DAWProjectSession) => DAWProjectSession) => {
    if (!sessionRef.current) return;
    setSession((prev) => (prev ? fn(prev) : prev));
    setDirty(true);
  }, []);

  const selectedClipInfo = useMemo(() => {
    if (!session || !selectedClipId) return null;
    for (const tr of session.tracks) {
      const cl = tr.clips.find((c) => c.id === selectedClipId);
      if (cl) return { track: tr, clip: cl };
    }
    return null;
  }, [session, selectedClipId]);

  const totalTimelineSec = useMemo(() => {
    if (!session) return 60;
    let maxEnd = 45;
    for (const tr of session.tracks) {
      for (const cl of tr.clips) {
        const end = cl.start_sec + cl.duration_sec;
        if (end + 15 > maxEnd) maxEnd = end + 15;
      }
    }
    return Math.ceil(maxEnd);
  }, [session]);

  const timelineWidthPx = Math.max(760, Math.round(totalTimelineSec * pxPerSec));

  // Global pointer drag handlers for clip move/trim
  useEffect(() => {
    const onMove = (ev: PointerEvent) => {
      const d = dragRef.current;
      if (!d) return;
      const dxSec = (ev.clientX - d.startX) / pxPerSec;
      mutateSession((prev) => ({
        ...prev,
        tracks: prev.tracks.map((tr) => {
          if (tr.id !== d.trackId) return tr;
          return {
            ...tr,
            clips: tr.clips.map((cl) => {
              if (cl.id !== d.clipId) return cl;
              if (d.kind === 'move') {
                return { ...cl, start_sec: Math.max(0, Number((d.origStart + dxSec).toFixed(2))) };
              }
              if (d.kind === 'trim-left') {
                const maxDelta = d.origDur - 0.5;
                const minDelta = -d.origOffset;
                const delta = Math.max(minDelta, Math.min(maxDelta, dxSec));
                const nextStart = Math.max(0, d.origStart + delta);
                const appliedDelta = nextStart - d.origStart;
                return {
                  ...cl,
                  start_sec: Number(nextStart.toFixed(2)),
                  offset_sec: Number(Math.max(0, d.origOffset + appliedDelta).toFixed(2)),
                  duration_sec: Number(Math.max(0.5, d.origDur - appliedDelta).toFixed(2)),
                };
              }
              // trim-right
              const maxDur = d.sourceDur > 0 ? d.sourceDur - d.origOffset : 9999;
              const nextDur = Math.max(0.5, Math.min(maxDur, d.origDur + dxSec));
              return { ...cl, duration_sec: Number(nextDur.toFixed(2)) };
            }),
          };
        }),
      }));
    };
    const onUp = () => {
      dragRef.current = null;
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    return () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };
  }, [mutateSession, pxPerSec]);

  const handlePlayToggle = async () => {
    if (!session || !engineRef.current) return;
    if (playing) {
      const pos = engineRef.current.pause();
      setPlaying(false);
      setPlayheadSec(pos);
      setMeterL(0);
      setMeterR(0);
      return;
    }
    try {
      setPlaying(true);
      await engineRef.current.play(session, playheadSec, {
        loop: loopEnabled,
        loopStart,
        loopEnd,
        onTick: (sec, mL, mR) => {
          setPlayheadSec(sec);
          setMeterL(mL);
          setMeterR(mR);
        },
        onEnded: () => {
          setPlaying(false);
          setMeterL(0);
          setMeterR(0);
        },
      });
    } catch (e) {
      setPlaying(false);
      onNotify(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleStop = () => {
    engineRef.current?.stop();
    setPlaying(false);
    setPlayheadSec(0);
    setMeterL(0);
    setMeterR(0);
  };

  const handleSave = async () => {
    if (!session || !activeSlug) return;
    setSaving(true);
    try {
      const res = await api.saveDAWSession(activeSlug, session);
      setSession(res.session);
      setDirty(false);
      onNotify(`Saved Studio DAW arrangement for "${session.project_name}".`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setSaving(false);
    }
  };

  const handleAddTrack = () => {
    mutateSession((prev) => ({
      ...prev,
      tracks: [
        ...prev.tracks,
        {
          id: `track_${Date.now()}`,
          name: `Track ${prev.tracks.length + 1}`,
          volume_db: 0,
          pan: 0,
          mute: false,
          solo: false,
          fx: neutralTrackFX(),
          clips: [],
        },
      ],
    }));
  };

  const handlePlaceClip = (opt: DAWClipOption, targetTrackId?: string) => {
    if (!session) return;
    const tr = session.tracks.find((t) => t.id === targetTrackId) || session.tracks[0];
    if (!tr) return;
    const endOfTrack = tr.clips.reduce((m, c) => Math.max(m, c.start_sec + c.duration_sec), 0);
    const id = `clip_${Date.now()}_${Math.floor(Math.random() * 1000)}`;
    const dur = opt.duration > 0 ? opt.duration : 30;
    const newClip: DAWClip = {
      id,
      track_id: tr.id,
      title: opt.title,
      source_file: opt.filename,
      audio_url: opt.audio_url,
      start_sec: Number(endOfTrack.toFixed(2)),
      offset_sec: 0,
      duration_sec: dur,
      source_duration_sec: dur,
      fade_in_sec: 0.25,
      fade_out_sec: 0.25,
      gain_db: 0,
      color: CLIP_COLORS[tr.clips.length % CLIP_COLORS.length],
    };
    mutateSession((prev) => ({
      ...prev,
      tracks: prev.tracks.map((t) => (t.id === tr.id ? { ...t, clips: [...t.clips, newClip] } : t)),
    }));
    setSelectedClipId(id);
    if (activeSlug && !peaksByFile[opt.filename]) {
      void loadPeaksForFiles(activeSlug, [opt.filename]);
    }
  };

  const handleUploadClip = async (ev: React.ChangeEvent<HTMLInputElement>) => {
    const f = ev.target.files?.[0];
    if (!f || !activeSlug) return;
    setUploading(true);
    try {
      const res = await api.uploadDAWClip(activeSlug, f);
      setAvailableClips((prev) => [...prev, res.clip]);
      handlePlaceClip(res.clip);
      onNotify(`Added "${res.clip.filename}" to DAW media bin and timeline.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setUploading(false);
    }
  };

  const handleSplitAtPlayhead = () => {
    if (!selectedClipInfo) {
      onNotify('Select a clip on the timeline to split at the playhead.', true);
      return;
    }
    const { track, clip } = selectedClipInfo;
    const relSplit = playheadSec - clip.start_sec;
    if (relSplit <= 0.25 || relSplit >= clip.duration_sec - 0.25) {
      onNotify('Move the red playhead inside the selected clip to split it.', true);
      return;
    }
    const leftClip: DAWClip = {
      ...clip,
      duration_sec: Number(relSplit.toFixed(2)),
      fade_out_sec: 0.05,
    };
    const rightId = `clip_${Date.now()}`;
    const rightClip: DAWClip = {
      ...clip,
      id: rightId,
      title: `${clip.title} (2)`,
      start_sec: Number(playheadSec.toFixed(2)),
      offset_sec: Number((clip.offset_sec + relSplit).toFixed(2)),
      duration_sec: Number((clip.duration_sec - relSplit).toFixed(2)),
      fade_in_sec: 0.05,
    };
    mutateSession((prev) => ({
      ...prev,
      tracks: prev.tracks.map((t) =>
        t.id === track.id
          ? { ...t, clips: t.clips.flatMap((c) => (c.id === clip.id ? [leftClip, rightClip] : [c])) }
          : t,
      ),
    }));
    setSelectedClipId(rightId);
  };

  const handleDeleteSelectedClip = () => {
    if (!selectedClipInfo) return;
    const { track, clip } = selectedClipInfo;
    mutateSession((prev) => ({
      ...prev,
      tracks: prev.tracks.map((t) =>
        t.id === track.id ? { ...t, clips: t.clips.filter((c) => c.id !== clip.id) } : t,
      ),
    }));
    setSelectedClipId('');
  };

  const handleBounce = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!session || !activeSlug) return;
    setBouncing(true);
    try {
      const res = await api.bounceDAW(activeSlug, {
        target_project: bounceTargetProj.trim() || session.project_name,
        filename: bounceFilename.trim() || '01 - Master Bounce.wav',
        normalize_lufs: bounceNormalize,
        session,
      });
      setDirty(false);
      setLastExportedSlug(res.project.slug);
      await onReloadProjects();
      onNotify(`Bounced "${res.filename}" into projects/${res.project.name}/ — ready for YouTube Draft!`);
      bounceDialogRef.current?.close();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBouncing(false);
    }
  };

  const activeFXTrack = session?.tracks.find((t) => t.id === fxTarget) || null;
  const activeFX: DAWTrackFX | null =
    fxTarget === 'master' ? session?.master_fx || null : activeFXTrack?.fx || null;

  const patchActiveFX = (patch: Partial<DAWTrackFX>) => {
    mutateSession((prev) => {
      if (fxTarget === 'master') {
        return { ...prev, master_fx: { ...prev.master_fx, ...patch } };
      }
      return {
        ...prev,
        tracks: prev.tracks.map((t) => (t.id === fxTarget ? { ...t, fx: { ...t.fx, ...patch } } : t)),
      };
    });
  };

  const updateTrack = (trackId: string, patch: Partial<DAWTrack>) => {
    mutateSession((prev) => ({
      ...prev,
      tracks: prev.tracks.map((t) => (t.id === trackId ? { ...t, ...patch } : t)),
    }));
  };

  const updateSelectedClip = (patch: Partial<DAWClip>) => {
    if (!selectedClipInfo) return;
    const { track, clip } = selectedClipInfo;
    mutateSession((prev) => ({
      ...prev,
      tracks: prev.tracks.map((t) =>
        t.id === track.id
          ? { ...t, clips: t.clips.map((c) => (c.id === clip.id ? { ...c, ...patch } : c)) }
          : t,
      ),
    }));
  };

  const rulerMarks = useMemo(() => {
    const step = pxPerSec >= 24 ? 5 : pxPerSec >= 10 ? 10 : 20;
    const out: number[] = [];
    for (let s = 0; s <= totalTimelineSec; s += step) {
      out.push(s);
    }
    return out;
  }, [pxPerSec, totalTimelineSec]);

  if (projects.length === 0) {
    return (
      <Card>
        <div className="flex flex-col gap-3.5 p-4">
          <div className="flex items-center gap-2 text-sm font-bold">
            <Sliders size={16} />
            <span>Studio DAW (Local Multi-Track Mixer &amp; Arranger)</span>
          </div>
          <p className="text-xs text-ink-muted">
            No local projects found yet. Generate an album in Create &amp; Generate or upload a track in YouTube Draft first, then open it here to arrange, process FX, extend with Magenta RT2, and bounce.
          </p>
        </div>
      </Card>
    );
  }

  return (
    <div className="daw-shell">
      {/* Top Project & Export Bar */}
      <Card>
        <div className="flex flex-col gap-3.5 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2" style={{ flex: 1, minInlineSize: 0 }}>
              <label style={{ display: 'flex', alignItems: 'center', gap: '8px', minInlineSize: '240px' }}>
                <span className="text-xs font-semibold text-ink-muted" style={{ whiteSpace: 'nowrap' }}>
                  DAW Project
                </span>
                <select
                  value={activeSlug}
                  onChange={(e) => onSelectSlug(e.target.value)}
                  disabled={loading}
                >
                  {projects
                    .filter((p) => !p.parent_project_slug)
                    .map((p) => (
                      <option key={p.slug} value={p.slug}>
                        {p.name} ({p.tracks.length} track{p.tracks.length === 1 ? '' : 's'})
                      </option>
                    ))}
                </select>
              </label>

              {dirty && <Badge variant="warning" label="Unsaved edits" />}
              <Badge variant="neutral" label="Local Web Audio + FFmpeg · 0 Colab credits" />
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="secondary"
                size="sm"
                label="Save Session"
                icon={<Save size={13} />}
                isLoading={saving}
                isDisabled={!session}
                onClick={handleSave}
              />
              <Button
                variant="primary"
                size="sm"
                label="Bounce & Export"
                icon={<Download size={13} />}
                isDisabled={!session}
                onClick={() => bounceDialogRef.current?.showModal()}
              />
              {(lastExportedSlug || activeSlug) && (
                <Button
                  variant="ghost"
                  size="sm"
                  label="YouTube Draft"
                  icon={<Youtube size={13} />}
                  onClick={() => onOpenYouTube(lastExportedSlug || activeSlug)}
                />
              )}
            </div>
          </div>
        </div>
      </Card>

      {/* Transport & Timeline Actions */}
      <div className="daw-transport">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant={playing ? 'secondary' : 'primary'}
            size="sm"
            label={playing ? 'Pause' : 'Play'}
            icon={playing ? <Pause size={14} /> : <Play size={14} />}
            isDisabled={!session}
            onClick={handlePlayToggle}
          />
          <Button
            variant="secondary"
            size="sm"
            label="Stop"
            icon={<Square size={13} />}
            isDisabled={!session}
            onClick={handleStop}
          />
          <div className="daw-timecode" aria-label="Playhead position">
            {formatTimecode(playheadSec)}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            aria-pressed={loopEnabled}
            onClick={() => setLoopEnabled((v) => !v)}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: '5px',
              padding: '5px 9px',
              borderRadius: '6px',
              border: `1px solid ${loopEnabled ? 'var(--info)' : 'var(--border)'}`,
              background: loopEnabled ? 'var(--info-bg)' : 'var(--surface-2)',
              color: 'var(--text)',
              fontSize: '12px',
              fontWeight: 600,
              cursor: 'pointer',
            }}
          >
            <Repeat size={13} />
            <span>Loop</span>
          </button>
          {loopEnabled && (
            <>
              <input
                type="number"
                aria-label="Loop start seconds"
                min={0}
                step={1}
                value={loopStart}
                onChange={(e) => setLoopStart(Math.max(0, Number(e.target.value) || 0))}
                style={{ width: '64px', padding: '4px 6px' }}
              />
              <span style={{ fontSize: '12px', color: 'var(--text-muted)' }}>–</span>
              <input
                type="number"
                aria-label="Loop end seconds"
                min={1}
                step={1}
                value={loopEnd}
                onChange={(e) => setLoopEnd(Math.max(1, Number(e.target.value) || 1))}
                style={{ width: '64px', padding: '4px 6px' }}
              />
            </>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            label="Split"
            icon={<Scissors size={13} />}
            isDisabled={!selectedClipInfo}
            onClick={handleSplitAtPlayhead}
          />
          <Button
            variant="ghost"
            size="sm"
            label="Delete Clip"
            icon={<Trash2 size={13} />}
            isDisabled={!selectedClipInfo}
            onClick={handleDeleteSelectedClip}
          />
          <Button
            variant={showInspector ? 'secondary' : 'ghost'}
            size="sm"
            label={showInspector ? 'Hide FX & Inspector' : 'Show FX & Inspector'}
            icon={<Sliders size={13} />}
            onClick={() => setShowInspector((v) => !v)}
          />
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: '10px', marginInlineStart: 'auto' }}>
          <label style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '12px' }}>
            <span>Zoom</span>
            <input
              type="range"
              min={4}
              max={48}
              value={pxPerSec}
              onChange={(e) => setPxPerSec(Number(e.target.value))}
              style={{ width: '84px' }}
            />
          </label>
          <div className="daw-meter" aria-label="Master stereo level meter">
            <div className="daw-meter-bar">
              <div className="daw-meter-fill" style={{ inlineSize: `${Math.round(meterL * 100)}%` }} />
            </div>
            <div className="daw-meter-bar">
              <div className="daw-meter-fill" style={{ inlineSize: `${Math.round(meterR * 100)}%` }} />
            </div>
          </div>
        </div>
      </div>

      {/* Multi-Track Workspace */}
      {session && (
        <div className="daw-workspace">
          {/* Left Mixer Headers */}
          <div className="daw-headers">
            <div className="daw-ruler-corner">
              <span>TRACKS ({session.tracks.length})</span>
              <button
                type="button"
                onClick={handleAddTrack}
                style={{
                  border: '1px solid var(--border)',
                  borderRadius: '4px',
                  background: 'var(--surface)',
                  color: 'var(--text)',
                  padding: '2px 6px',
                  fontSize: '11px',
                  fontWeight: 600,
                  cursor: 'pointer',
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: '3px',
                }}
              >
                <Plus size={11} />
                <span>Add</span>
              </button>
            </div>

            {session.tracks.map((tr) => (
              <div key={tr.id} className="daw-track-header">
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '4px' }}>
                  <input
                    type="text"
                    aria-label={`Track name for ${tr.name}`}
                    value={tr.name}
                    onChange={(e) => updateTrack(tr.id, { name: e.target.value })}
                    style={{
                      padding: '2px 6px',
                      fontSize: '12px',
                      fontWeight: 600,
                      minInlineSize: 0,
                      flex: 1,
                    }}
                  />
                  <button
                    type="button"
                    aria-pressed={tr.mute}
                    aria-label={`Mute ${tr.name}`}
                    onClick={() => updateTrack(tr.id, { mute: !tr.mute })}
                    style={{
                      border: '1px solid var(--border)',
                      borderRadius: '4px',
                      padding: '2px 6px',
                      fontSize: '11px',
                      fontWeight: 700,
                      cursor: 'pointer',
                      background: tr.mute ? 'var(--err-bg)' : 'var(--surface)',
                      color: tr.mute ? 'var(--err)' : 'var(--text)',
                    }}
                  >
                    M
                  </button>
                  <button
                    type="button"
                    aria-pressed={tr.solo}
                    aria-label={`Solo ${tr.name}`}
                    onClick={() => updateTrack(tr.id, { solo: !tr.solo })}
                    style={{
                      border: '1px solid var(--border)',
                      borderRadius: '4px',
                      padding: '2px 6px',
                      fontSize: '11px',
                      fontWeight: 700,
                      cursor: 'pointer',
                      background: tr.solo ? 'var(--warn-bg)' : 'var(--surface)',
                      color: tr.solo ? 'var(--warn)' : 'var(--text)',
                    }}
                  >
                    S
                  </button>
                  <button
                    type="button"
                    aria-pressed={fxTarget === tr.id}
                    aria-label={`Edit FX for ${tr.name}`}
                    onClick={() => setFxTarget(tr.id)}
                    style={{
                      border: '1px solid var(--border)',
                      borderRadius: '4px',
                      padding: '2px 6px',
                      fontSize: '11px',
                      fontWeight: 700,
                      cursor: 'pointer',
                      background: fxTarget === tr.id ? 'var(--info-bg)' : 'var(--surface)',
                      color: fxTarget === tr.id ? 'var(--info)' : 'var(--text)',
                    }}
                  >
                    FX
                  </button>
                </div>

                <div style={{ display: 'flex', flexDirection: 'column', gap: '3px', fontSize: '11px' }}>
                  <label style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                    <span style={{ width: '38px', color: 'var(--text-muted)' }}>
                      {tr.volume_db.toFixed(1)}dB
                    </span>
                    <input
                      type="range"
                      min={-36}
                      max={12}
                      step={0.5}
                      value={tr.volume_db}
                      onChange={(e) => updateTrack(tr.id, { volume_db: Number(e.target.value) })}
                      style={{ flex: 1 }}
                    />
                  </label>
                  <label style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                    <span style={{ width: '38px', color: 'var(--text-muted)' }}>
                      P {tr.pan === 0 ? 'C' : tr.pan < 0 ? `L${Math.round(-tr.pan * 100)}` : `R${Math.round(tr.pan * 100)}`}
                    </span>
                    <input
                      type="range"
                      min={-1}
                      max={1}
                      step={0.05}
                      value={tr.pan}
                      onChange={(e) => updateTrack(tr.id, { pan: Number(e.target.value) })}
                      style={{ flex: 1 }}
                    />
                  </label>
                </div>
              </div>
            ))}
          </div>

          {/* Right Scrollable Lanes */}
          <div className="daw-lanes-scroll">
            <div style={{ position: 'relative', inlineSize: `${timelineWidthPx}px` }}>
              {/* Clickable Time Ruler */}
              <div
                className="daw-ruler"
                onClick={(e) => {
                  const rect = e.currentTarget.getBoundingClientRect();
                  const sec = Math.max(0, (e.clientX - rect.left) / pxPerSec);
                  setPlayheadSec(sec);
                }}
              >
                {rulerMarks.map((s) => (
                  <div
                    key={s}
                    style={{
                      position: 'absolute',
                      insetInlineStart: `${s * pxPerSec}px`,
                      insetBlock: 0,
                      borderInlineStart: '1px solid var(--border-strong)',
                      paddingInlineStart: '4px',
                      fontSize: '10.5px',
                      color: 'var(--text-muted)',
                      display: 'flex',
                      alignItems: 'center',
                    }}
                  >
                    {formatTimecode(s)}
                  </div>
                ))}
              </div>

              {/* Track Lanes */}
              {session.tracks.map((tr) => (
                <div key={tr.id} className="daw-lane">
                  {tr.clips.map((cl) => {
                    const leftPx = cl.start_sec * pxPerSec;
                    const widthPx = Math.max(24, cl.duration_sec * pxPerSec);
                    const isSel = selectedClipId === cl.id;
                    return (
                      <div
                        key={cl.id}
                        className="daw-clip"
                        data-selected={isSel}
                        style={{
                          insetInlineStart: `${leftPx}px`,
                          inlineSize: `${widthPx}px`,
                          backgroundColor: cl.color || '#5b8def',
                          opacity: cl.mute ? 0.45 : 0.94,
                        }}
                        onPointerDown={(e) => {
                          e.stopPropagation();
                          setSelectedClipId(cl.id);
                          setFxTarget(tr.id);
                        }}
                      >
                        <div
                          className="daw-clip-trim"
                          style={{ insetInlineStart: 0 }}
                          title="Drag to trim clip start"
                          onPointerDown={(e) => {
                            e.stopPropagation();
                            setSelectedClipId(cl.id);
                            dragRef.current = {
                              kind: 'trim-left',
                              clipId: cl.id,
                              trackId: tr.id,
                              startX: e.clientX,
                              origStart: cl.start_sec,
                              origOffset: cl.offset_sec,
                              origDur: cl.duration_sec,
                              sourceDur: cl.source_duration_sec,
                            };
                          }}
                        />
                        <div
                          className="daw-clip-head"
                          onPointerDown={(e) => {
                            e.stopPropagation();
                            setSelectedClipId(cl.id);
                            dragRef.current = {
                              kind: 'move',
                              clipId: cl.id,
                              trackId: tr.id,
                              startX: e.clientX,
                              origStart: cl.start_sec,
                              origOffset: cl.offset_sec,
                              origDur: cl.duration_sec,
                              sourceDur: cl.source_duration_sec,
                            };
                          }}
                        >
                          <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>
                            {cl.title}
                          </span>
                          <span style={{ opacity: 0.8 }}>{cl.duration_sec.toFixed(1)}s</span>
                        </div>
                        <WaveformCanvas
                          peaks={peaksByFile[cl.source_file] ?? EMPTY_PEAKS}
                          widthPx={widthPx}
                          heightPx={64}
                          offsetSec={cl.offset_sec}
                          durationSec={cl.duration_sec}
                          sourceDurationSec={cl.source_duration_sec}
                          fadeInSec={cl.fade_in_sec}
                          fadeOutSec={cl.fade_out_sec}
                        />
                        <div
                          className="daw-clip-trim"
                          style={{ insetInlineEnd: 0 }}
                          title="Drag to trim clip end"
                          onPointerDown={(e) => {
                            e.stopPropagation();
                            setSelectedClipId(cl.id);
                            dragRef.current = {
                              kind: 'trim-right',
                              clipId: cl.id,
                              trackId: tr.id,
                              startX: e.clientX,
                              origStart: cl.start_sec,
                              origOffset: cl.offset_sec,
                              origDur: cl.duration_sec,
                              sourceDur: cl.source_duration_sec,
                            };
                          }}
                        />
                      </div>
                    );
                  })}
                </div>
              ))}

              {/* Playhead Line */}
              <div
                className="daw-playhead"
                style={{ insetInlineStart: `${playheadSec * pxPerSec}px` }}
              />
            </div>
          </div>
        </div>
      )}

      {/* Bottom Panels: Clip Inspector + FX Rack + Media Bin */}
      {showInspector && (
      <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
        {/* FX Rack (Track or Master) */}
        <Card>
          <div className="flex flex-col gap-3.5 p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-sm font-bold">
                <Sliders size={15} />
                <span>
                  FX Rack:{' '}
                  {fxTarget === 'master'
                    ? 'Master Bus'
                    : activeFXTrack?.name || 'Track'}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <select
                  aria-label="FX Rack Target"
                  value={fxTarget}
                  onChange={(e) => setFxTarget(e.target.value)}
                  style={{ width: 'auto' }}
                >
                  <option value="master">Master Bus</option>
                  {session?.tracks.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                </select>
                <Button
                  variant="ghost"
                  size="sm"
                  label="Reset"
                  onClick={() => patchActiveFX(neutralTrackFX())}
                />
              </div>
            </div>

            {activeFX && (
              <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    High-Pass ({Math.round(activeFX.high_pass_hz)} Hz)
                  </span>
                  <input
                    type="range"
                    min={20}
                    max={400}
                    step={5}
                    value={activeFX.high_pass_hz}
                    onChange={(e) => patchActiveFX({ high_pass_hz: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    Low-Pass ({Math.round(activeFX.low_pass_hz)} Hz)
                  </span>
                  <input
                    type="range"
                    min={1500}
                    max={20000}
                    step={250}
                    value={activeFX.low_pass_hz}
                    onChange={(e) => patchActiveFX({ low_pass_hz: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    EQ Low ({activeFX.eq_low_db.toFixed(1)} dB)
                  </span>
                  <input
                    type="range"
                    min={-12}
                    max={12}
                    step={0.5}
                    value={activeFX.eq_low_db}
                    onChange={(e) => patchActiveFX({ eq_low_db: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    EQ Mid ({activeFX.eq_mid_db.toFixed(1)} dB)
                  </span>
                  <input
                    type="range"
                    min={-12}
                    max={12}
                    step={0.5}
                    value={activeFX.eq_mid_db}
                    onChange={(e) => patchActiveFX({ eq_mid_db: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    EQ High ({activeFX.eq_high_db.toFixed(1)} dB)
                  </span>
                  <input
                    type="range"
                    min={-12}
                    max={12}
                    step={0.5}
                    value={activeFX.eq_high_db}
                    onChange={(e) => patchActiveFX({ eq_high_db: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    Room Reverb ({Math.round(activeFX.reverb_mix * 100)}%)
                  </span>
                  <input
                    type="range"
                    min={0}
                    max={0.8}
                    step={0.02}
                    value={activeFX.reverb_mix}
                    onChange={(e) => patchActiveFX({ reverb_mix: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    Compressor Thresh ({activeFX.comp_threshold_db.toFixed(0)} dB)
                  </span>
                  <input
                    type="range"
                    min={-36}
                    max={0}
                    step={1}
                    value={activeFX.comp_threshold_db}
                    onChange={(e) => patchActiveFX({ comp_threshold_db: Number(e.target.value) })}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-xs font-semibold text-ink-muted">
                    Compressor Ratio ({activeFX.comp_ratio.toFixed(1)}:1)
                  </span>
                  <input
                    type="range"
                    min={1}
                    max={12}
                    step={0.5}
                    value={activeFX.comp_ratio}
                    onChange={(e) => patchActiveFX({ comp_ratio: Number(e.target.value) })}
                  />
                </label>
              </div>
            )}
          </div>
        </Card>

        {/* Clip Inspector + Media Bin */}
        <Card>
          <div className="flex flex-col gap-3.5 p-4">
            {selectedClipInfo ? (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <strong>Clip: {selectedClipInfo.clip.title}</strong>
                  <Badge variant="neutral" label={selectedClipInfo.clip.source_file} />
                </div>
                <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Start (s)</span>
                    <input
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClipInfo.clip.start_sec}
                      onChange={(e) =>
                        updateSelectedClip({ start_sec: Math.max(0, Number(e.target.value) || 0) })
                      }
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Offset (s)</span>
                    <input
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClipInfo.clip.offset_sec}
                      onChange={(e) =>
                        updateSelectedClip({ offset_sec: Math.max(0, Number(e.target.value) || 0) })
                      }
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Duration (s)</span>
                    <input
                      type="number"
                      min={0.5}
                      step={0.1}
                      value={selectedClipInfo.clip.duration_sec}
                      onChange={(e) =>
                        updateSelectedClip({ duration_sec: Math.max(0.5, Number(e.target.value) || 0.5) })
                      }
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Fade In (s)</span>
                    <input
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClipInfo.clip.fade_in_sec}
                      onChange={(e) =>
                        updateSelectedClip({ fade_in_sec: Math.max(0, Number(e.target.value) || 0) })
                      }
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Fade Out (s)</span>
                    <input
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClipInfo.clip.fade_out_sec}
                      onChange={(e) =>
                        updateSelectedClip({ fade_out_sec: Math.max(0, Number(e.target.value) || 0) })
                      }
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-xs font-semibold text-ink-muted">Clip Gain (dB)</span>
                    <input
                      type="number"
                      min={-24}
                      max={12}
                      step={0.5}
                      value={selectedClipInfo.clip.gain_db}
                      onChange={(e) => updateSelectedClip({ gain_db: Number(e.target.value) || 0 })}
                    />
                  </label>
                </div>
              </>
            ) : (
              <div className="text-xs text-ink-muted">
                Click any clip on the timeline to adjust fades, trim, gain, or extend it with Magenta RT2.
              </div>
            )}

            <div className="rounded-lg border border-border bg-surface-2 p-3">
              <div className="flex flex-wrap items-center justify-between gap-2" style={{ marginBottom: '6px' }}>
                <strong style={{ fontSize: '12.5px' }}>Media Bin ({availableClips.length} clip(s))</strong>
                <label
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '5px',
                    padding: '4px 9px',
                    borderRadius: '6px',
                    border: '1px solid var(--border)',
                    background: 'var(--surface)',
                    cursor: 'pointer',
                    fontSize: '12px',
                    fontWeight: 600,
                  }}
                >
                  <Upload size={12} />
                  <span>{uploading ? 'Uploading...' : 'Add Audio Clip'}</span>
                  <input
                    type="file"
                    accept="audio/*"
                    onChange={handleUploadClip}
                    style={{ display: 'none' }}
                  />
                </label>
              </div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px', maxHeight: '110px', overflowY: 'auto' }}>
                {availableClips.map((c) => (
                  <Button
                    key={c.filename}
                    variant="secondary"
                    size="sm"
                    label={`+ ${c.title} (${c.duration.toFixed(0)}s)`}
                    onClick={() => handlePlaceClip(c)}
                  />
                ))}
              </div>
            </div>
          </div>
        </Card>
      </div>
      )}

      {/* Native Modal Dialog: Bounce & Export to projects/ */}
      <dialog ref={bounceDialogRef} className="studio-dialog" aria-labelledby="bounce-dialog-title">
        <h1 id="bounce-dialog-title" style={{ margin: '0 0 8px', fontSize: '17px' }}>
          Bounce Mix to Local Project
        </h1>
        <p className="text-xs text-ink-muted" style={{ margin: '0 0 14px' }}>
          Renders your multi-track timeline, fades, panning, and FX rack via local FFmpeg (48 kHz stereo WAV, 0 Colab credits) directly into <code>projects/</code> so you can publish in the YouTube Draft tab.
        </p>
        <form onSubmit={handleBounce} className="flex flex-col gap-3.5">
          <label className="flex flex-col gap-1" htmlFor="bounce-target-proj">
            <span className="text-xs font-semibold text-ink-muted">Target Project Folder</span>
            <input
              id="bounce-target-proj"
              type="text"
              required
              autoFocus
              value={bounceTargetProj}
              onChange={(e) => setBounceTargetProj(e.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1" htmlFor="bounce-filename">
            <span className="text-xs font-semibold text-ink-muted">Output WAV Filename</span>
            <input
              id="bounce-filename"
              type="text"
              required
              value={bounceFilename}
              onChange={(e) => setBounceFilename(e.target.value)}
            />
          </label>
          <label style={{ display: 'inline-flex', alignItems: 'center', gap: '8px', fontSize: '13px' }}>
            <input
              type="checkbox"
              checked={bounceNormalize}
              onChange={(e) => setBounceNormalize(e.target.checked)}
            />
            <span>Apply two-pass -14 LUFS YouTube mastering polish</span>
          </label>
          <div className="flex flex-wrap items-center justify-between gap-2" style={{ marginTop: '8px' }}>
            <Button
              variant="ghost"
              label="Cancel"
              onClick={() => bounceDialogRef.current?.close()}
            />
            <Button
              type="submit"
              variant="primary"
              label={bouncing ? 'Bouncing via FFmpeg...' : 'Render & Export WAV'}
              isLoading={bouncing}
            />
          </div>
        </form>
      </dialog>
    </div>
  );
});
