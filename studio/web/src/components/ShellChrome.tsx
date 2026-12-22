import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  FolderOpen,
  Music2,
  Search,
  Sliders,
  SlidersHorizontal,
  Terminal,
  XCircle,
  Youtube,
} from 'lucide-react';
import { Badge, Button, SegmentedControl, cn, useDialogLightDismiss } from './ui';
import { StepProgress, StepStatusPill } from './ProgressUI';
import { deriveProjectStage, stageIndex, stageMeta } from '../utils/projectStage';
import type { LogEvent, OperationStatus, ProjectState } from '../types';

export type StudioTab = 'projects' | 'create' | 'daw' | 'youtube' | 'system';

const PIPELINE_STEPS: { id: 'create' | 'adjust' | 'daw' | 'youtube' | 'published'; label: string }[] = [
  { id: 'create', label: 'Create' },
  { id: 'adjust', label: 'Adjust' },
  { id: 'daw', label: 'DAW (opt)' },
  { id: 'youtube', label: 'YouTube Draft' },
  { id: 'published', label: 'Published' },
];

export const ProjectPipelineBar = React.memo(function ProjectPipelineBar({
  project,
  activeTab,
  onNavigate,
}: {
  project: ProjectState | null;
  activeTab: StudioTab;
  onNavigate: (tab: StudioTab, opts?: { mode?: 'album' | 'cover'; slug?: string }) => void;
}) {
  if (!project) return null;
  const pStage = deriveProjectStage(project);
  const idx = stageIndex(pStage);

  const isDone = (id: (typeof PIPELINE_STEPS)[number]['id']) => {
    if (id === 'create' || id === 'adjust') return (project.tracks?.length || 0) > 0;
    if (id === 'daw') return Boolean(project.master_audio_path);
    if (id === 'youtube') return idx >= stageIndex('rendered');
    return pStage === 'published' || pStage === 'scheduled';
  };

  const isCurrent = (id: (typeof PIPELINE_STEPS)[number]['id']) => {
    if (id === 'create' || id === 'adjust') return activeTab === 'create';
    if (id === 'daw') return activeTab === 'daw';
    if (id === 'youtube') return activeTab === 'youtube' && pStage !== 'published';
    return pStage === 'published' || pStage === 'scheduled';
  };

  const handleClick = (id: (typeof PIPELINE_STEPS)[number]['id']) => {
    if (id === 'create') onNavigate('create', { mode: 'album' });
    else if (id === 'adjust') onNavigate('create', { mode: 'cover' });
    else if (id === 'daw') onNavigate('daw', { slug: project.slug });
    else onNavigate('youtube', { slug: project.slug });
  };

  const meta = stageMeta(pStage);

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-surface px-3.5 py-2">
      <div className="flex min-w-0 items-center gap-2">
        <span className="truncate text-xs font-bold text-ink">{project.name}</span>
        <Badge variant={meta.variant} label={meta.label} />
      </div>
      <nav aria-label="Project pipeline" className="flex flex-wrap items-center gap-1">
        {PIPELINE_STEPS.map((st, i) => {
          const done = isDone(st.id);
          const current = isCurrent(st.id);
          return (
            <React.Fragment key={st.id}>
              {i > 0 && <ChevronRight size={12} className="text-ink-muted/60" aria-hidden="true" />}
              <button
                type="button"
                onClick={() => handleClick(st.id)}
                className={cn(
                  'inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-0.5 text-[11.5px] font-semibold transition-colors',
                  current
                    ? 'bg-accent text-accent-fg'
                    : done
                      ? 'bg-ok-bg text-ok hover:opacity-85'
                      : 'text-ink-muted hover:bg-surface-2 hover:text-ink',
                )}
              >
                {done && !current && <CheckCircle2 size={11} />}
                <span>{st.label}</span>
              </button>
            </React.Fragment>
          );
        })}
      </nav>
    </div>
  );
});

export interface CommandItem {
  id: string;
  group: string;
  label: string;
  subtitle?: string;
  icon: React.ReactNode;
  run: () => void;
}

export const CommandPalette = React.memo(function CommandPalette({
  open,
  onClose,
  projects,
  onNavigate,
  onStartCreate,
  onToggleTheme,
}: {
  open: boolean;
  onClose: () => void;
  projects: ProjectState[];
  onNavigate: (tab: StudioTab, opts?: { slug?: string; youtubeSubView?: 'cockpit' | 'schedule' }) => void;
  onStartCreate: (mode: 'album' | 'cover') => void;
  onToggleTheme: () => void;
}) {
  const ref = useRef<HTMLDialogElement | null>(null);
  const titleId = useId();
  const [query, setQuery] = useState('');
  useDialogLightDismiss(ref, open);

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) {
      setQuery('');
      d.showModal();
    } else if (!open && d.open) {
      d.close();
    }
  }, [open]);

  const items = useMemo<CommandItem[]>(() => {
    if (!open) return [];
    const list: CommandItem[] = [
      { id: 'act-album', group: 'Quick Actions', label: 'New Album (1–100 Tracks)', icon: <Music2 size={14} />, run: () => onStartCreate('album') },
      { id: 'act-cover', group: 'Quick Actions', label: 'New Cover / Single Track Workbench', icon: <Music2 size={14} />, run: () => onStartCreate('cover') },
      { id: 'act-theme', group: 'Quick Actions', label: 'Cycle Color Theme (Dark / Light / Auto)', icon: <Sliders size={14} />, run: onToggleTheme },
      { id: 'nav-projects', group: 'Workspaces', label: 'Projects Home', subtitle: 'Overview & Up Next player', icon: <FolderOpen size={14} />, run: () => onNavigate('projects') },
      { id: 'nav-create', group: 'Workspaces', label: 'Create & Synth', subtitle: 'Album planner & cover workbench', icon: <Music2 size={14} />, run: () => onNavigate('create') },
      { id: 'nav-daw', group: 'Workspaces', label: 'Studio DAW', subtitle: 'Timeline, mixer & FX', icon: <SlidersHorizontal size={14} />, run: () => onNavigate('daw') },
      { id: 'nav-yt', group: 'Workspaces', label: 'YouTube Draft Cockpit', subtitle: 'Master, thumbnail, SEO & publish', icon: <Youtube size={14} />, run: () => onNavigate('youtube', { youtubeSubView: 'cockpit' }) },
      { id: 'nav-sched', group: 'Workspaces', label: 'Schedule Queue & Stage Board', subtitle: 'Time spine & batch automation', icon: <Youtube size={14} />, run: () => onNavigate('youtube', { youtubeSubView: 'schedule' }) },
      { id: 'nav-sys', group: 'Workspaces', label: 'Presets & System', subtitle: 'Channel AI, sound library & health', icon: <Sliders size={14} />, run: () => onNavigate('system') },
    ];
    for (const p of projects.filter((x) => !x.parent_project_slug).slice(0, 40)) {
      list.push({
        id: `proj-yt-${p.slug}`,
        group: 'Projects',
        label: p.name,
        subtitle: `Open in YouTube Draft · ${p.tracks?.length || 0} track(s)`,
        icon: <Youtube size={14} />,
        run: () => onNavigate('youtube', { slug: p.slug, youtubeSubView: 'cockpit' }),
      });
    }
    return list;
  }, [projects, onNavigate, onStartCreate, onToggleTheme]);

  const filtered = useMemo(() => {
    if (!open) return [];
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (i) =>
        i.label.toLowerCase().includes(q) ||
        (i.subtitle || '').toLowerCase().includes(q) ||
        i.group.toLowerCase().includes(q),
    );
  }, [open, items, query]);

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
      onClose={() => {
        if (ref.current) ref.current.returnValue = '';
        onClose();
      }}
      className="cmd-palette"
    >
      {open && (
        <>
          <div className="flex items-center gap-2 border-b border-border px-3.5 py-2.5">
            <Search size={15} className="shrink-0 text-ink-muted" />
            <h1 id={titleId} className="sr-only">
              Command Palette
            </h1>
            <input
              type="search"
              autoFocus
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Jump to workspace, project, or action..."
              className="!border-0 !bg-transparent !p-0 text-sm focus-visible:!outline-none"
            />
            <kbd className="rounded border border-border bg-surface-2 px-1.5 py-0.5 text-[10px] font-semibold text-ink-muted">
              Esc
            </kbd>
          </div>
          <div className="max-h-80 overflow-y-auto p-2 flex flex-col gap-0.5">
            {filtered.length === 0 ? (
              <div className="px-3 py-6 text-center text-xs text-ink-muted">No matching commands.</div>
            ) : (
              filtered.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => {
                    item.run();
                    ref.current?.close();
                  }}
                  className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs hover:bg-surface-2"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="shrink-0 text-ink-muted">{item.icon}</span>
                    <span className="truncate font-semibold text-ink">{item.label}</span>
                    {item.subtitle && (
                      <span className="hidden truncate text-[11px] text-ink-muted sm:inline">
                        {item.subtitle}
                      </span>
                    )}
                  </span>
                  <span className="shrink-0 rounded bg-surface-2 px-1.5 py-0.5 text-[10px] font-semibold text-ink-muted">
                    {item.group}
                  </span>
                </button>
              ))
            )}
          </div>
        </>
      )}
    </dialog>
  );
});

type LogCategory = 'success' | 'warn' | 'error' | 'info';
type FilterKey = 'success' | 'warn' | 'error';

const SUCCESS_MSG_RE =
  /\b(success|succeeded|completed|complete|ready|finished|published|saved|healthy|started|transcribed|synthesized|analyzed|downloaded|uploaded|connected|rendered|done)\b|ANALYSIS_READY:/i;

function classifyLog(ev: LogEvent): LogCategory {
  const lvl = (ev.level || '').toLowerCase();
  if (lvl === 'error') return 'error';
  if (lvl === 'warn' || lvl === 'warning') return 'warn';
  if (lvl === 'success') return 'success';
  if (lvl === 'progress' && (ev.progress ?? 0) >= 100) return 'success';
  if (SUCCESS_MSG_RE.test(ev.message || '')) return 'success';
  return 'info';
}

const OP_LABELS: Record<string, string> = {
  step_a: 'Reference Analysis',
  step_c: 'Album Blueprint Plan',
  step_d: 'Album ABC Synthesis',
  yt_abc: 'Audio → MIDI/ABC Transcribe',
  yt_rearrange: 'Re-Arrange ABC',
  abc_generate: 'Prompt → ABC Generate',
  abc_refine: 'ABC AI Refine',
  tab3_prepare: 'Master & Draft Prep',
  tab3_batch: 'Single-Track Batch',
  tab3_mood: 'Artwork Mood Sourcing',
  tab3_regen: 'Regenerate SEO / Copy',
  tab3_thumb: 'Dynamic AI Thumbnail',
  tab3_render: '1080p MP4 Render',
  tab3_publish: 'YouTube Publish',
  channel_learn: 'Channel Analyzer',
};

export const LiveRunsDrawer = React.memo(function LiveRunsDrawer({
  ops,
  subscribeLogs,
}: {
  ops: Record<string, OperationStatus>;
  subscribeLogs: (listener: (ev: LogEvent) => void) => () => void;
}) {
  const [logs, setLogs] = useState<LogEvent[]>([]);
  const [open, setOpen] = useState(false);
  const [drawerTab, setDrawerTab] = useState<'runs' | 'logs'>('runs');
  const [unreadErrors, setUnreadErrors] = useState(0);
  const [activeFilters, setActiveFilters] = useState<FilterKey[]>([]);

  const openRef = useRef(open);
  openRef.current = open;
  const logBoxRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    return subscribeLogs((parsed) => {
      if (parsed.level === 'error' && !openRef.current) {
        setUnreadErrors((n) => n + 1);
      }
      setLogs((prev) => {
        if (
          parsed.stage === 'encode_progress' &&
          prev.length > 0 &&
          prev[prev.length - 1]?.stage === 'encode_progress' &&
          prev[prev.length - 1]?.source === parsed.source
        ) {
          return [...prev.slice(0, -1), parsed];
        }
        return [...prev.slice(-240), parsed];
      });
    });
  }, [subscribeLogs]);

  useEffect(() => {
    if (open) setUnreadErrors((n) => (n === 0 ? n : 0));
  }, [open]);

  const opList = useMemo(
    () =>
      Object.values(ops)
        .filter((o) => o.state !== 'idle' || o.message || o.error)
        .sort((a, b) => {
          if (a.state === 'running' && b.state !== 'running') return -1;
          if (b.state === 'running' && a.state !== 'running') return 1;
          return (b.updated_at || '').localeCompare(a.updated_at || '');
        }),
    [ops],
  );
  const runningCount = useMemo(
    () => opList.filter((o) => o.state === 'running').length,
    [opList],
  );

  const counts = useMemo(() => {
    const c = { all: logs.length, success: 0, warn: 0, error: 0 };
    for (const ev of logs) {
      const cat = classifyLog(ev);
      if (cat === 'success') c.success++;
      else if (cat === 'warn') c.warn++;
      else if (cat === 'error') c.error++;
    }
    return c;
  }, [logs]);

  const filteredLogs = useMemo(() => {
    if (activeFilters.length === 0) return logs;
    return logs.filter((ev) => {
      const cat = classifyLog(ev);
      return cat !== 'info' && activeFilters.includes(cat);
    });
  }, [logs, activeFilters]);

  useEffect(() => {
    if (open && drawerTab === 'logs' && logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
    }
  }, [filteredLogs, open, drawerTab]);

  const toggleFilter = (key: FilterKey) => {
    setActiveFilters((prev) =>
      prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key],
    );
    setDrawerTab('logs');
    if (!open) setOpen(true);
  };

  return (
    <footer className="sticky bottom-0 z-20 flex flex-col gap-2 border-t border-border bg-surface px-4 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-xs font-semibold">
          <Activity size={14} className={runningCount > 0 ? 'text-info' : 'text-ink-muted'} />
          <span>Live Runs</span>
          {runningCount > 0 && <Badge variant="info" label={`${runningCount} active`} />}
          {!open && unreadErrors > 0 && (
            <Badge variant="error" label={`${unreadErrors} error(s)`} />
          )}

          <div className="hidden sm:inline-flex items-center gap-1">
            <button
              type="button"
              onClick={() => {
                setActiveFilters([]);
                setDrawerTab('logs');
                if (!open) setOpen(true);
              }}
              className={cn(
                'cursor-pointer rounded-full border px-2 py-0.5 text-[11px] font-semibold',
                activeFilters.length === 0 && drawerTab === 'logs' && open
                  ? 'border-ink bg-accent-subtle text-ink'
                  : 'border-border bg-surface text-ink-muted hover:text-ink',
              )}
            >
              All ({counts.all})
            </button>
            <button
              type="button"
              onClick={() => toggleFilter('success')}
              className={cn(
                'inline-flex cursor-pointer items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold',
                activeFilters.includes('success')
                  ? 'border-ok bg-ok-bg text-ok'
                  : 'border-border bg-surface text-ink-muted hover:text-ok',
              )}
            >
              <CheckCircle2 size={10} />
              {counts.success}
            </button>
            <button
              type="button"
              onClick={() => toggleFilter('warn')}
              className={cn(
                'inline-flex cursor-pointer items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold',
                activeFilters.includes('warn')
                  ? 'border-warn bg-warn-bg text-warn'
                  : 'border-border bg-surface text-ink-muted hover:text-warn',
              )}
            >
              <AlertTriangle size={10} />
              {counts.warn}
            </button>
            <button
              type="button"
              onClick={() => toggleFilter('error')}
              className={cn(
                'inline-flex cursor-pointer items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold',
                activeFilters.includes('error')
                  ? 'border-err bg-err-bg text-err'
                  : 'border-border bg-surface text-ink-muted hover:text-err',
              )}
            >
              <XCircle size={10} />
              {counts.error}
            </button>
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          {open && (
            <SegmentedControl
              ariaLabel="Drawer view"
              value={drawerTab}
              onChange={setDrawerTab}
              layoutId="live-drawer-tab"
              options={[
                { id: 'runs', label: 'Traces', badge: opList.length },
                { id: 'logs', label: 'SSE Log', badge: logs.length, icon: <Terminal size={11} /> },
              ]}
            />
          )}
          {open && drawerTab === 'logs' && logs.length > 0 && (
            <Button
              variant="ghost"
              size="sm"
              label="Clear"
              onClick={() => {
                setLogs([]);
                setUnreadErrors(0);
              }}
            />
          )}
          <Button
            variant="secondary"
            size="sm"
            label={open ? 'Hide' : 'Show'}
            icon={open ? <ChevronDown size={13} /> : <ChevronUp size={13} />}
            onClick={() => setOpen((s) => !s)}
          />
        </div>
      </div>

      {open && drawerTab === 'runs' && (
        <div className="grid max-h-[min(32dvh,240px)] grid-cols-1 gap-2 overflow-y-auto md:grid-cols-2 lg:grid-cols-3">
          {opList.length === 0 ? (
            <div className="col-span-full rounded-lg border border-border bg-bg px-3 py-4 text-center text-xs text-ink-muted">
              No active or recent AI/render runs yet.
            </div>
          ) : (
            opList.map((op) => (
              <div
                key={op.step}
                className="flex flex-col gap-1.5 rounded-lg border border-border bg-bg p-2.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-xs font-bold text-ink">
                    {OP_LABELS[op.step] || op.step}
                  </span>
                  <StepStatusPill status={op} />
                </div>
                {op.slug && (
                  <span className="truncate text-[11px] text-ink-muted">Project: {op.slug}</span>
                )}
                <StepProgress status={op} />
              </div>
            ))
          )}
        </div>
      )}

      {open && drawerTab === 'logs' && (
        <div
          ref={logBoxRef}
          className="max-h-[min(32dvh,240px)] overflow-y-auto rounded-lg border border-border bg-bg px-2.5 py-2 font-mono text-[11.5px] leading-relaxed"
        >
          {filteredLogs.length === 0 ? (
            <div className="text-ink-muted">
              {logs.length === 0
                ? 'Waiting for studio events...'
                : `No ${activeFilters.join(' / ')} logs recorded yet.`}
            </div>
          ) : (
            filteredLogs.map((ev, idx) => {
              const cat = classifyLog(ev);
              const color =
                cat === 'error'
                  ? 'text-err'
                  : cat === 'warn'
                    ? 'text-warn'
                    : cat === 'success'
                      ? 'text-ok'
                      : 'text-ink';
              const tag =
                cat === 'error'
                  ? 'ERR'
                  : cat === 'warn'
                    ? 'WARN'
                    : cat === 'success'
                      ? 'OK'
                      : 'INFO';
              return (
                <div key={idx} className={color}>
                  <span className="text-ink-muted">
                    [
                    {ev.time
                      ? ev.time.length > 8
                        ? ev.time.slice(11, 19)
                        : ev.time
                      : '--:--:--'}
                    ]
                  </span>{' '}
                  <span className="font-semibold">[{tag}]</span>{' '}
                  <span className="text-ink-muted">[{ev.source || 'studio'}]</span> {ev.message}
                </div>
              );
            })
          )}
        </div>
      )}
    </footer>
  );
});
