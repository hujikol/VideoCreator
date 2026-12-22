import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { MotionConfig } from 'motion/react';
import {
  Bell,
  BellOff,
  FolderOpen,
  Music2,
  Search,
  Settings2,
  SlidersHorizontal,
  Youtube,
} from 'lucide-react';
import { api } from './api';
import { isBellMuted, playBellChime, setBellMuted, unlockBellAudio } from './utils/sound';
import { Badge, Button, cn } from './components/ui';
import {
  ThemeToggle,
  readStoredColorScheme,
  type ColorSchemePref,
} from './components/ThemeToggle';
import { SynthStatusCard } from './components/SynthStatusCard';
import {
  CommandPalette,
  LiveRunsDrawer,
  ProjectPipelineBar,
  type StudioTab,
} from './components/ShellChrome';
import { ProjectsWorkspace } from './components/ProjectsWorkspace';
import { CreateWorkspace, type CreateMode } from './components/create/CreateWorkspace';
import { StudioDAWTab } from './components/StudioDAWTab';
import { YouTubeCockpit } from './components/youtube/YouTubeCockpit';
import { PresetsSystemWorkspace } from './components/PresetsSystemWorkspace';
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

const NAV_ITEMS: { id: StudioTab; label: string; caption: string; icon: React.ReactNode }[] = [
  { id: 'projects', label: 'Projects', caption: 'Overview · Up Next', icon: <FolderOpen size={16} /> },
  { id: 'create', label: 'Create & Synth', caption: 'Album · Cover · Mix', icon: <Music2 size={16} /> },
  { id: 'daw', label: 'Studio DAW', caption: 'Timeline · FX', icon: <SlidersHorizontal size={16} /> },
  { id: 'youtube', label: 'YouTube & Schedule', caption: 'Cockpit · Queue', icon: <Youtube size={16} /> },
  { id: 'system', label: 'Presets & System', caption: 'AI · Sounds · Health', icon: <Settings2 size={16} /> },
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
    if (prevOp && sameJSON(prevOp, inOp)) next[k] = prevOp;
    else {
      next[k] = inOp;
      changed = true;
    }
  }
  return changed ? next : prev;
}

export function App() {
  const [colorPref, setColorPref] = useState<ColorSchemePref>(() => readStoredColorScheme());
  const [activeTab, setActiveTab] = useState<StudioTab>('projects');
  const [createMode, setCreateMode] = useState<CreateMode>('album');
  const [continueSlug, setContinueSlug] = useState('');
  const [youtubeSubView, setYoutubeSubView] = useState<'cockpit' | 'schedule'>('cockpit');
  const [cmdOpen, setCmdOpen] = useState(false);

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
  const [selectedSlug, setSelectedSlug] = useState('');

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
  const notifyError = useCallback((m: string) => notify(m, true), [notify]);
  const notifyInfo = useCallback((m: string) => notify(m, false), [notify]);

  const refreshHealth = useCallback(async () => {
    try {
      const h = await api.getHealth();
      setTools((prev) => (sameJSON(prev, h.tools) ? prev : h.tools));
      setSynth((prev) => (sameJSON(prev, h.synth) ? prev : h.synth));
      setSynthHealth((prev) => (sameJSON(prev, h.synth_health) ? prev : h.synth_health));
      setDriveConnected(Boolean(h.drive_connected || h.drive_local_configured));
      if (h.channel_brand) setChannelBrand(h.channel_brand);
      if (h.agy_model) setAgyModel(h.agy_model);
      if (h.operations) setOps((prev) => mergeOperations(prev, h.operations));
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
      .then((res) => setPresets((prev) => (sameJSON(prev, res.presets || []) ? prev : res.presets || [])))
      .catch(() => {});
  }, [refreshAll, reloadPresets]);

  // Global Cmd+K / Ctrl+K palette shortcut
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((o) => !o);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    const unlock = () => unlockBellAudio();
    window.addEventListener('pointerdown', unlock, { once: true });
    window.addEventListener('keydown', unlock, { once: true });
    return () => {
      window.removeEventListener('pointerdown', unlock);
      window.removeEventListener('keydown', unlock);
    };
  }, []);

  // Live SSE event bus
  useEffect(() => {
    const es = new EventSource('/api/events');
    es.onmessage = (ev) => {
      if (!ev.data) return;
      try {
        const parsed = JSON.parse(ev.data) as LogEvent;
        for (const listener of logListenersRef.current) listener(parsed);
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
          notify(`Album "${slug}" saved locally — audition, edit in DAW, or draft for YouTube.`);
        } else if (msg.startsWith('DRAFT_READY:')) {
          const slug = msg.slice('DRAFT_READY:'.length).trim();
          void reloadProjects();
          notify(`Draft ready for "${slug}". Pick artwork & generate your Dynamic AI thumbnail.`);
        } else if (msg.startsWith('VIDEO_READY:')) {
          const slug = msg.slice('VIDEO_READY:'.length).trim();
          void reloadProjects();
          playBellChime();
          notify(`Rendered MP4 ready for "${slug}". Publish is now unlocked.`);
        } else if (msg.startsWith('PUBLISHED:')) {
          const slug = msg.slice('PUBLISHED:'.length).trim().split(':')[0];
          void reloadProjects();
          notify(`Published "${slug}" to YouTube.`);
        }
      } catch {
        // ignore ping/malformed
      }
    };
    return () => es.close();
  }, [notify, reloadProjects]);

  const navigate = useCallback(
    (tab: StudioTab, opts?: { slug?: string; mode?: CreateMode; youtubeSubView?: 'cockpit' | 'schedule' }) => {
      if (opts?.slug) setSelectedSlug(opts.slug);
      if (opts?.mode) setCreateMode(opts.mode);
      if (opts?.youtubeSubView) setYoutubeSubView(opts.youtubeSubView);
      setActiveTab(tab);
      window.scrollTo({ top: 0 });
    },
    [],
  );

  const handleStartCreate = useCallback((mode: CreateMode, slug = '') => {
    setCreateMode(mode);
    setContinueSlug(slug);
    setActiveTab('create');
    window.scrollTo({ top: 0 });
  }, []);
  const handleNewAlbum = useCallback(() => handleStartCreate('album'), [handleStartCreate]);
  const handleNewCover = useCallback(() => handleStartCreate('cover'), [handleStartCreate]);
  const handleOpenDAW = useCallback((slug: string) => navigate('daw', { slug }), [navigate]);
  const handleOpenYouTube = useCallback(
    (slug: string) => navigate('youtube', { slug, youtubeSubView: 'cockpit' }),
    [navigate],
  );
  const handleContinueInCreate = useCallback((slug: string) => handleStartCreate('album', slug), [handleStartCreate]);
  const handleOpenPresetsTab = useCallback(() => navigate('system'), [navigate]);
  const handleCloseCmd = useCallback(() => setCmdOpen(false), []);
  const handleStartCreateFromCmd = useCallback((m: CreateMode) => handleStartCreate(m), [handleStartCreate]);

  const handleCycleTheme = useCallback(() => {
    setColorPref((prev) => {
      const next: ColorSchemePref = prev === 'dark' ? 'light' : prev === 'light' ? 'light dark' : 'dark';
      try {
        localStorage.setItem('color-scheme', next);
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const activeProject = useMemo(
    () => projects.find((p) => p.slug === selectedSlug) || null,
    [projects, selectedSlug],
  );
  const topLevelAlbumCount = useMemo(
    () => projects.filter((p) => !p.parent_project_slug).length,
    [projects],
  );

  const createOps = useMemo(() => {
    const s: Record<string, OperationStatus> = {};
    if (ops.step_a) s.step_a = ops.step_a;
    if (ops.step_c) s.step_c = ops.step_c;
    if (ops.step_d) s.step_d = ops.step_d;
    if (ops.yt_abc) s.yt_abc = ops.yt_abc;
    if (ops.yt_rearrange) s.yt_rearrange = ops.yt_rearrange;
    if (ops.abc_generate) s.abc_generate = ops.abc_generate;
    if (ops.abc_refine) s.abc_refine = ops.abc_refine;
    return s;
  }, [ops.step_a, ops.step_c, ops.step_d, ops.yt_abc, ops.yt_rearrange, ops.abc_generate, ops.abc_refine]);

  const youtubeOps = useMemo(() => {
    const s: Record<string, OperationStatus> = {};
    if (ops.tab3_prepare) s.tab3_prepare = ops.tab3_prepare;
    if (ops.tab3_batch) s.tab3_batch = ops.tab3_batch;
    if (ops.tab3_mood) s.tab3_mood = ops.tab3_mood;
    if (ops.tab3_regen) s.tab3_regen = ops.tab3_regen;
    if (ops.tab3_thumb) s.tab3_thumb = ops.tab3_thumb;
    if (ops.tab3_render) s.tab3_render = ops.tab3_render;
    if (ops.tab3_publish) s.tab3_publish = ops.tab3_publish;
    return s;
  }, [ops.tab3_prepare, ops.tab3_batch, ops.tab3_mood, ops.tab3_regen, ops.tab3_thumb, ops.tab3_render, ops.tab3_publish]);

  const presetsOps = useMemo<Record<string, OperationStatus>>(() => {
    const s: Record<string, OperationStatus> = {};
    if (ops.channel_learn) s.channel_learn = ops.channel_learn;
    return s;
  }, [ops.channel_learn]);

  return (
    <MotionConfig reducedMotion="user">
      <div className="grid min-h-[100dvh] grid-cols-1 bg-bg lg:grid-cols-[224px_minmax(0,1fr)]">
        {/* Left Navigation Rail */}
        <aside className="flex flex-col gap-3 border-b border-border bg-surface p-3 lg:sticky lg:top-0 lg:h-[100dvh] lg:gap-4 lg:overflow-y-auto lg:border-b-0 lg:border-e">
          <div className="flex items-baseline justify-between border-b border-border px-2 pb-2.5 lg:flex-col lg:items-start lg:gap-0.5">
            <h1 className="m-0 text-[15px] font-bold tracking-tight text-ink">{channelBrand}</h1>
            <span className="truncate text-[11px] text-ink-muted">AI Music · YouTube Studio</span>
          </div>

          <nav aria-label="Primary">
            <ul className="m-0 flex list-none flex-row gap-1 overflow-x-auto p-0 lg:flex-col">
              {NAV_ITEMS.map((item) => {
                const active = activeTab === item.id;
                return (
                  <li key={item.id}>
                    <button
                      type="button"
                      aria-current={active ? 'page' : undefined}
                      onClick={() => navigate(item.id)}
                      className={cn(
                        'relative flex w-auto cursor-pointer items-center gap-2.5 rounded-lg border px-2.5 py-2 text-left text-[13px] transition-colors whitespace-nowrap lg:w-full',
                        active
                          ? 'border-border-strong bg-surface-2 font-bold text-ink'
                          : 'border-transparent bg-transparent font-medium text-ink-muted hover:bg-surface-2 hover:text-ink',
                      )}
                    >
                      {active && (
                        <span
                          aria-hidden="true"
                          className="absolute inset-x-2.5 bottom-0 h-[2.5px] rounded-full bg-accent lg:inset-x-auto lg:inset-y-1.5 lg:start-0 lg:h-auto lg:w-[3px]"
                        />
                      )}
                      <span aria-hidden="true" className="inline-flex shrink-0">
                        {item.icon}
                      </span>
                      <span className="flex min-w-0 flex-col">
                        <span>{item.label}</span>
                        <span className="hidden text-[10.5px] font-normal text-ink-muted lg:block">
                          {item.caption}
                        </span>
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </nav>

          <div className="mt-auto hidden flex-col gap-2 border-t border-border pt-3 text-[11px] text-ink-muted lg:flex">
            <div className="flex flex-wrap gap-1">
              <Badge variant="neutral" label={agyModel} />
              <Badge
                variant={tools?.ffmpeg ? 'success' : 'error'}
                label={tools?.ffmpeg ? 'FFmpeg OK' : 'FFmpeg Missing'}
              />
              {tools?.youtube_token ? (
                <Badge variant="success" label="YT OAuth" />
              ) : (
                <a href="/api/auth/youtube/start" target="_blank" rel="noreferrer" className="no-underline">
                  <Badge variant="warning" label="YT Pending" />
                </a>
              )}
            </div>
            <div>{topLevelAlbumCount} local album folder(s)</div>
          </div>
        </aside>

        {/* Main Column */}
        <div className="flex min-h-[100dvh] min-w-0 flex-col">
          {/* Slim Single-Row Top Bar (<= 48px) */}
          <header className="sticky top-0 z-25 flex h-12 items-center justify-between gap-2 border-b border-border bg-surface px-4">
            <div className="flex min-w-0 items-center gap-2">
              <button
                type="button"
                onClick={() => setCmdOpen(true)}
                className="inline-flex h-7 cursor-pointer items-center gap-2 rounded-lg border border-border bg-surface-2 px-2.5 text-xs text-ink-muted hover:border-border-strong hover:text-ink"
              >
                <Search size={12} />
                <span className="hidden sm:inline">Jump / Actions</span>
                <kbd className="rounded border border-border bg-surface px-1 py-0 text-[10px] font-semibold">
                  ⌘K
                </kbd>
              </button>
              <SynthStatusCard
                synth={synth}
                synthHealth={synthHealth}
                driveConnected={driveConnected}
                onStatusUpdated={refreshHealth}
                onError={notifyError}
                onNotify={notifyInfo}
              />
            </div>

            <div className="flex shrink-0 items-center gap-1.5">
              <Button
                variant="ghost"
                size="sm"
                label={bellMuted ? 'Muted' : 'Chime'}
                icon={bellMuted ? <BellOff size={12} /> : <Bell size={12} />}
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

          {/* Main Workspace Canvas */}
          <main className="mx-auto flex w-full max-w-[1360px] flex-1 flex-col gap-4 px-4 py-4 pb-12 lg:px-6">
            {notice && (
              <div
                role="status"
                aria-live="polite"
                className={cn(
                  'flex items-center justify-between gap-3 rounded-lg border px-3.5 py-2 text-xs font-medium',
                  notice.isErr
                    ? 'border-err/50 bg-err-bg text-err'
                    : 'border-ok/50 bg-ok-bg text-ok',
                )}
              >
                <span>{notice.msg}</span>
                <button
                  type="button"
                  onClick={() => setNotice(null)}
                  className="cursor-pointer border-0 bg-transparent text-xs font-bold text-inherit"
                >
                  Dismiss
                </button>
              </div>
            )}

            {activeTab !== 'projects' && activeTab !== 'system' && activeProject && (
              <ProjectPipelineBar
                project={activeProject}
                activeTab={activeTab}
                onNavigate={navigate}
              />
            )}

            {activeTab === 'projects' && (
              <ProjectsWorkspace
                projects={projects}
                selectedSlug={selectedSlug}
                onSelectSlug={setSelectedSlug}
                onRefresh={refreshAll}
                onNewAlbum={handleNewAlbum}
                onNewCover={handleNewCover}
                onOpenDAW={handleOpenDAW}
                onOpenYouTube={handleOpenYouTube}
                onContinueInCreate={handleContinueInCreate}
              />
            )}

            {activeTab === 'create' && (
              <CreateWorkspace
                initialMode={createMode}
                initialContinueSlug={continueSlug}
                ops={createOps}
                presets={presets}
                projects={projects}
                agyModel={agyModel}
                synth={synth}
                analysisRevision={analysisRevision}
                onNotify={notify}
                onRefreshAll={refreshAll}
                onOpenInDAW={handleOpenDAW}
                onOpenYouTube={handleOpenYouTube}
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
              <YouTubeCockpit
                projects={projects}
                projectRevision={projectRevision}
                selectedSlug={selectedSlug}
                onSelectSlug={setSelectedSlug}
                subView={youtubeSubView}
                onSubViewChange={setYoutubeSubView}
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

            {activeTab === 'system' && (
              <PresetsSystemWorkspace
                thumbnailPresets={thumbnailPresets}
                seoPresets={seoPresets}
                ops={presetsOps}
                tools={tools}
                synth={synth}
                synthHealth={synthHealth}
                agyModel={agyModel}
                onThumbnailPresetsChange={setThumbnailPresets}
                onSeoPresetsChange={setSeoPresets}
                onRefreshHealth={refreshHealth}
                onNotify={notify}
              />
            )}
          </main>

          <LiveRunsDrawer ops={ops} subscribeLogs={subscribeLogs} />
        </div>
      </div>

      <CommandPalette
        open={cmdOpen}
        onClose={handleCloseCmd}
        projects={projects}
        onNavigate={navigate}
        onStartCreate={handleStartCreateFromCmd}
        onToggleTheme={handleCycleTheme}
      />
    </MotionConfig>
  );
}

export default App;
