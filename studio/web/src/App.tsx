import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Theme } from '@astryxdesign/core/theme';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import {
  Bell,
  BellOff,
  CalendarClock,
  Music2,
  Sliders,
  SlidersHorizontal,
  Youtube,
} from 'lucide-react';
import { api } from './api';
import { isBellMuted, playBellChime, setBellMuted, unlockBellAudio } from './utils/sound';
import { studioGreyTheme } from './styles/theme';
import { layoutStyles } from './styles/layout.stylex';
import {
  ThemeToggle,
  prefToAstryxMode,
  readStoredColorScheme,
  type ColorSchemePref,
} from './components/ThemeToggle';
import { SynthStatusCard } from './components/SynthStatusCard';
import { InspireTab } from './components/InspireTab';
import { StudioDAWTab } from './components/StudioDAWTab';
import { YouTubeTab } from './components/YouTubeTab';
import { QueueTab } from './components/QueueTab';
import { PresetsTab } from './components/PresetsTab';
import { LiveLogDrawer } from './components/LiveLogDrawer';
import type {
  LogEvent,
  OperationStatus,
  PresetOption,
  ProjectState,
  SEOSkillPreset,
  SynthHealth,
  SynthStatus,
  ThumbnailPreset,
  ToolHealth,
} from './types';

type StudioTab = 'inspire' | 'daw' | 'youtube' | 'queue' | 'presets';

const NAV_ITEMS: { id: StudioTab; label: string; caption: string; icon: React.ReactNode }[] = [
  { id: 'inspire', label: 'Create & Generate', caption: 'Listen · Plan · Audition', icon: <Music2 size={16} /> },
  { id: 'daw', label: 'Studio DAW', caption: 'Timeline · Mixer · FX', icon: <SlidersHorizontal size={16} /> },
  { id: 'youtube', label: 'YouTube Draft', caption: 'Mood Art · SEO · Publish', icon: <Youtube size={16} /> },
  { id: 'queue', label: 'Schedule Queue', caption: 'Batch Automation', icon: <CalendarClock size={16} /> },
  { id: 'presets', label: 'Presets & Channels', caption: 'Channel AI · Thumb · SEO', icon: <Sliders size={16} /> },
];

function sameJSON(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return JSON.stringify(a) === JSON.stringify(b);
}

function mergeOperations(
  prev: Record<string, OperationStatus>,
  incoming?: Record<string, OperationStatus>,
): Record<string, OperationStatus> {
  if (!incoming) return prev;
  const inKeys = Object.keys(incoming);
  let changed = inKeys.length !== Object.keys(prev).length;
  const next: Record<string, OperationStatus> = {};
  for (const k of inKeys) {
    const prevOp = prev[k];
    const inOp = incoming[k];
    if (prevOp && sameJSON(prevOp, inOp)) {
      next[k] = prevOp;
    } else {
      next[k] = inOp;
      changed = true;
    }
  }
  return changed ? next : prev;
}

export function App() {
  const [colorPref, setColorPref] = useState<ColorSchemePref>(() => readStoredColorScheme());
  const [activeTab, setActiveTab] = useState<StudioTab>('inspire');

  const [tools, setTools] = useState<ToolHealth | null>(null);
  const [synth, setSynth] = useState<SynthStatus | null>(null);
  const [synthHealth, setSynthHealth] = useState<SynthHealth | null>(null);
  const [driveConnected, setDriveConnected] = useState(false);
  const [channelBrand, setChannelBrand] = useState('Silver Spoon Music');
  const [agyModel, setAgyModel] = useState('gemini-4-neon-medium');
  const [presets, setPresets] = useState<PresetOption[]>([]);
  const [thumbnailPresets, setThumbnailPresets] = useState<ThumbnailPreset[]>([]);
  const [seoPresets, setSeoPresets] = useState<SEOSkillPreset[]>([]);
  const [ops, setOps] = useState<Record<string, OperationStatus>>({});
  const [projects, setProjects] = useState<ProjectState[]>([]);
  const [projectRevision, setProjectRevision] = useState(0);
  const [analysisRevision, setAnalysisRevision] = useState(0);
  const [selectedSlug, setSelectedSlug] = useState<string>('');

  const [notice, setNotice] = useState<{ msg: string; isErr: boolean } | null>(null);
  const [bellMuted, setBellMutedState] = useState<boolean>(() => isBellMuted());

  const logListenersRef = useRef<Set<(ev: LogEvent) => void>>(new Set());
  const subscribeLogs = useCallback((listener: (ev: LogEvent) => void) => {
    logListenersRef.current.add(listener);
    return () => {
      logListenersRef.current.delete(listener);
    };
  }, []);

  const opsRef = useRef(ops);
  opsRef.current = ops;
  const projectsRef = useRef(projects);
  projectsRef.current = projects;

  const notify = useCallback((msg: string, isErr = false) => {
    setNotice({ msg, isErr });
  }, []);

  const refreshHealth = useCallback(async () => {
    try {
      const h = await api.getHealth();
      setTools((prev) => (sameJSON(prev, h.tools) ? prev : h.tools));
      setSynth((prev) => (sameJSON(prev, h.synth) ? prev : h.synth));
      setSynthHealth((prev) => (sameJSON(prev, h.synth_health) ? prev : h.synth_health));
      setDriveConnected(Boolean(h.drive_connected || h.drive_local_configured));
      if (h.channel_brand) setChannelBrand(h.channel_brand);
      if (h.agy_model) setAgyModel(h.agy_model);
      if (h.operations) {
        setOps((prev) => mergeOperations(prev, h.operations));
      }
    } catch {
      // transient startup
    }
  }, []);

  const reloadProjects = useCallback(async () => {
    try {
      const res = await api.listProjects();
      const list = res.projects || [];
      if (!sameJSON(projectsRef.current, list)) {
        setProjects(list);
        setProjectRevision((r) => r + 1);
      }
      setSelectedSlug((prev) =>
        prev && list.some((p) => p.slug === prev)
          ? prev
          : list.find((p) => !p.parent_project_slug)?.slug || list[0]?.slug || '',
      );
    } catch {
      // ignore
    }
  }, []);

  const reloadPresets = useCallback(async () => {
    try {
      const [tp, sp] = await Promise.all([api.listThumbnailPresets(), api.listSEOPresets()]);
      const nextT = tp.presets || [];
      const nextS = sp.presets || [];
      setThumbnailPresets((prev) => (sameJSON(prev, nextT) ? prev : nextT));
      setSeoPresets((prev) => (sameJSON(prev, nextS) ? prev : nextS));
    } catch {
      // ignore
    }
  }, []);

  const refreshAll = useCallback(async () => {
    await Promise.all([refreshHealth(), reloadProjects()]);
  }, [refreshHealth, reloadProjects]);

  useEffect(() => {
    void refreshAll();
    void reloadPresets();
    api
      .getPresets()
      .then((res) => {
        const next = res.presets || [];
        setPresets((prev) => (sameJSON(prev, next) ? prev : next));
      })
      .catch(() => {});
  }, [refreshAll, reloadPresets]);

  // Note: operations and synth lifecycle updates stream live over SSE (/api/events);
  // no background /api/health polling interval is needed for local hosting.

  useEffect(() => {
    const unlock = () => unlockBellAudio();
    window.addEventListener('pointerdown', unlock, { once: true });
    window.addEventListener('keydown', unlock, { once: true });
    return () => {
      window.removeEventListener('pointerdown', unlock);
      window.removeEventListener('keydown', unlock);
    };
  }, []);

  useEffect(() => {
    const es = new EventSource('/api/events');
    es.onmessage = (ev) => {
      if (!ev.data) return;
      try {
        const parsed = JSON.parse(ev.data) as LogEvent;
        for (const listener of logListenersRef.current) {
          listener(parsed);
        }
        const src = parsed.source || '';
        const msg = parsed.message || '';

        if (src.startsWith('op:')) {
          const stepKey = src.slice(3);
          const nextState =
            parsed.stage === 'reset'
              ? 'idle'
              : parsed.level === 'error'
                ? 'error'
                : (parsed.progress || 0) >= 100
                  ? 'done'
                  : 'running';
          const stateTransitioned = opsRef.current[stepKey]?.state !== nextState;

          setOps((prev) => {
            const prevOp = prev[stepKey];
            const nextOp: OperationStatus =
              parsed.stage === 'reset'
                ? {
                    step: stepKey,
                    slug: prevOp?.slug,
                    state: 'idle',
                    progress: 0,
                    message: '',
                    error: '',
                    updated_at: prevOp?.updated_at,
                  }
                : {
                    step: stepKey,
                    slug: prevOp?.slug,
                    state: nextState,
                    progress: parsed.progress ?? prevOp?.progress ?? 0,
                    message: parsed.level === 'error' ? prevOp?.message || '' : msg,
                    error: parsed.level === 'error' ? msg : '',
                    updated_at: prevOp?.updated_at,
                  };
            if (
              prevOp &&
              prevOp.state === nextOp.state &&
              prevOp.progress === nextOp.progress &&
              prevOp.message === nextOp.message &&
              prevOp.error === nextOp.error
            ) {
              return prev;
            }
            return { ...prev, [stepKey]: nextOp };
          });

          if (stateTransitioned) {
            void api
              .getOperations()
              .then((res) => setOps((prev) => mergeOperations(prev, res.operations)))
              .catch(() => {});
          }
        }

        if (src === 'synth' && /Local ABC Synthesizer ready|Stopping managed|exited unexpectedly/i.test(msg)) {
          void api
            .getSynthStatus()
            .then((r) => {
              setSynth((prev) => (sameJSON(prev, r.synth) ? prev : r.synth));
              setSynthHealth((prev) => (sameJSON(prev, r.synth_health) ? prev : r.synth_health));
            })
            .catch(() => {});
        }

        if (msg.startsWith('ANALYSIS_READY:')) {
          setAnalysisRevision((n) => n + 1);
          playBellChime();
          notify(`Reference analysis ready: "${msg.slice('ANALYSIS_READY:'.length).trim()}".`);
        } else if (msg.startsWith('ALBUM_READY:')) {
          const slug = msg.slice('ALBUM_READY:'.length).trim();
          void reloadProjects();
          if (slug) setSelectedSlug(slug);
          playBellChime();
          notify(`Album "${slug}" saved locally — audition, edit in Studio DAW, or draft in YouTube tab.`);
        } else if (msg.startsWith('DRAFT_READY:')) {
          const slug = msg.slice('DRAFT_READY:'.length).trim();
          void reloadProjects();
          notify(`Draft ready for "${slug}". Pick artwork & generate your Dynamic AI thumbnail.`);
        } else if (msg.startsWith('VIDEO_READY:')) {
          const slug = msg.slice('VIDEO_READY:'.length).trim();
          void reloadProjects();
          playBellChime();
          notify(`Rendered MP4 ready for "${slug}". Publish Only is now unlocked.`);
        } else if (msg.startsWith('PUBLISHED:')) {
          const rest = msg.slice('PUBLISHED:'.length).trim();
          const slug = rest.split(':')[0] || rest;
          void reloadProjects();
          notify(`Published "${slug}" to YouTube.`);
        }
      } catch {
        // ignore ping/malformed
      }
    };
    return () => es.close();
  }, [notify, reloadProjects]);

  const handleSynthError = useCallback((msg: string) => notify(msg, true), [notify]);
  const handleSynthNotify = useCallback((msg: string) => notify(msg, false), [notify]);
  const handleOpenPresetsTab = useCallback(() => setActiveTab('presets'), []);
  const handleOpenInDAW = useCallback((slug: string) => {
    setSelectedSlug(slug);
    setActiveTab('daw');
    window.scrollTo({ top: 0 });
  }, []);
  const handleOpenYouTube = useCallback((slug: string) => {
    setSelectedSlug(slug);
    setActiveTab('youtube');
    window.scrollTo({ top: 0 });
  }, []);

  const inspireOps = useMemo(() => {
    const slice: Record<string, OperationStatus> = {};
    if (ops.step_a) slice.step_a = ops.step_a;
    if (ops.step_c) slice.step_c = ops.step_c;
    if (ops.step_d) slice.step_d = ops.step_d;
    if (ops.yt_abc) slice.yt_abc = ops.yt_abc;
    if (ops.yt_rearrange) slice.yt_rearrange = ops.yt_rearrange;
    if (ops.abc_generate) slice.abc_generate = ops.abc_generate;
    if (ops.abc_refine) slice.abc_refine = ops.abc_refine;
    return slice;
  }, [
    ops.step_a,
    ops.step_c,
    ops.step_d,
    ops.yt_abc,
    ops.yt_rearrange,
    ops.abc_generate,
    ops.abc_refine,
  ]);

  const youtubeOps = useMemo(() => {
    const slice: Record<string, OperationStatus> = {};
    if (ops.tab3_prepare) slice.tab3_prepare = ops.tab3_prepare;
    if (ops.tab3_batch) slice.tab3_batch = ops.tab3_batch;
    if (ops.tab3_mood) slice.tab3_mood = ops.tab3_mood;
    if (ops.tab3_regen) slice.tab3_regen = ops.tab3_regen;
    if (ops.tab3_thumb) slice.tab3_thumb = ops.tab3_thumb;
    if (ops.tab3_render) slice.tab3_render = ops.tab3_render;
    if (ops.tab3_publish) slice.tab3_publish = ops.tab3_publish;
    return slice;
  }, [
    ops.tab3_prepare,
    ops.tab3_batch,
    ops.tab3_mood,
    ops.tab3_regen,
    ops.tab3_thumb,
    ops.tab3_render,
    ops.tab3_publish,
  ]);

  const topLevelAlbumCount = useMemo(
    () => projects.filter((p) => !p.parent_project_slug).length,
    [projects],
  );

  const presetsOps = useMemo(() => {
    const slice: Record<string, OperationStatus> = {};
    if (ops.channel_learn) slice.channel_learn = ops.channel_learn;
    return slice;
  }, [ops.channel_learn]);

  return (
    <Theme theme={studioGreyTheme} mode={prefToAstryxMode(colorPref)}>
      <div className="studio-frame">
        <aside className="studio-rail">
          <div className="studio-brand">
            <h1 className="studio-brand-title">{channelBrand}</h1>
            <span className="studio-brand-sub">ABC Ambient Synth · YouTube Studio</span>
          </div>

          <nav aria-label="Primary">
            <ul className="studio-nav-list">
              {NAV_ITEMS.map((item) => (
                <li key={item.id}>
                  <button
                    type="button"
                    className="studio-nav-btn"
                    aria-current={activeTab === item.id ? 'page' : undefined}
                    onClick={() => {
                      setActiveTab(item.id);
                      window.scrollTo({ top: 0 });
                    }}
                  >
                    <span aria-hidden="true" style={{ display: 'inline-flex', flexShrink: 0 }}>
                      {item.icon}
                    </span>
                    <span style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
                      <span>{item.label}</span>
                      <span
                        style={{
                          fontSize: '11px',
                          fontWeight: 400,
                          color: 'var(--text-muted)',
                        }}
                      >
                        {item.caption}
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </nav>

          <div className="studio-nav-meta">
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '5px' }}>
              <Badge variant="neutral" label={agyModel} />
              <Badge
                variant={tools?.ffmpeg ? 'success' : 'error'}
                label={tools?.ffmpeg ? 'FFmpeg OK' : 'FFmpeg Missing'}
              />
              {tools?.youtube_token ? (
                <Badge variant="success" label="YT OAuth OK" />
              ) : (
                <a href="/api/auth/youtube/start" target="_blank" rel="noreferrer" style={{ textDecoration: 'none' }}>
                  <Badge variant="warning" label="YT OAuth Pending" />
                </a>
              )}
            </div>
            <div>{topLevelAlbumCount} local album folder(s)</div>
          </div>
        </aside>

        <div className="studio-main-col">
          <header className="studio-topbar">
            <SynthStatusCard
              synth={synth}
              synthHealth={synthHealth}
              driveConnected={driveConnected}
              onStatusUpdated={refreshHealth}
              onError={handleSynthError}
              onNotify={handleSynthNotify}
            />

            <div style={{ display: 'flex', alignItems: 'center', gap: '6px', flexShrink: 0 }}>
              <Button
                variant="ghost"
                size="sm"
                label={bellMuted ? 'Muted' : 'Chime'}
                icon={bellMuted ? <BellOff size={13} /> : <Bell size={13} />}
                onClick={() => {
                  const next = !bellMuted;
                  setBellMuted(next);
                  setBellMutedState(next);
                  if (!next) playBellChime(true);
                }}
              />
              <ThemeToggle value={colorPref} onChange={setColorPref} />
            </div>
          </header>

          <main className="studio-canvas">

            {notice && (
              <div
                role="status"
                aria-live="polite"
                {...(notice.isErr
                  ? stylex.props(layoutStyles.errBox)
                  : stylex.props(layoutStyles.okBox))}
              >
                <div {...stylex.props(layoutStyles.rowBetween)}>
                  <span>{notice.msg}</span>
                  <button
                    type="button"
                    onClick={() => setNotice(null)}
                    style={{
                      border: 'none',
                      background: 'transparent',
                      cursor: 'pointer',
                      fontSize: '12px',
                      fontWeight: 600,
                      color: 'inherit',
                    }}
                  >
                    Dismiss
                  </button>
                </div>
              </div>
            )}

            {activeTab === 'inspire' && (
              <InspireTab
                ops={inspireOps}
                presets={presets}
                projects={projects}
                agyModel={agyModel}
                synth={synth}
                analysisRevision={analysisRevision}
                onNotify={notify}
                onRefreshAll={refreshAll}
                onOpenInDAW={handleOpenInDAW}
              />
            )}

            {activeTab === 'daw' && (
              <StudioDAWTab
                projects={projects}
                selectedSlug={selectedSlug}
                onSelectSlug={setSelectedSlug}
                onReloadProjects={reloadProjects}
                onOpenYouTube={handleOpenYouTube}
                onNotify={notify}
              />
            )}

            {activeTab === 'youtube' && (
              <YouTubeTab
                projects={projects}
                projectRevision={projectRevision}
                selectedSlug={selectedSlug}
                onSelectSlug={setSelectedSlug}
                ops={youtubeOps}
                tools={tools}
                driveConnected={driveConnected}
                channelBrand={channelBrand}
                thumbnailPresets={thumbnailPresets}
                seoPresets={seoPresets}
                onOpenPresetsTab={handleOpenPresetsTab}
                onNotify={notify}
                onReloadProjects={reloadProjects}
              />
            )}

            {activeTab === 'queue' && (
              <QueueTab
                projects={projects}
                channelBrand={channelBrand}
                onNotify={notify}
              />
            )}

            {activeTab === 'presets' && (
              <PresetsTab
                thumbnailPresets={thumbnailPresets}
                seoPresets={seoPresets}
                ops={presetsOps}
                onThumbnailPresetsChange={setThumbnailPresets}
                onSeoPresetsChange={setSeoPresets}
                onNotify={notify}
              />
            )}
          </main>

          <LiveLogDrawer subscribeLogs={subscribeLogs} />
        </div>
      </div>
    </Theme>
  );
}

export default App;
