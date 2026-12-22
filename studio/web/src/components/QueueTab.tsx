import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  CalendarClock,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  Trash2,
} from 'lucide-react';
import {
  api,
  formatLocalFromUTC,
  fromLocalDateTimeInput,
  fromUTCDateTimeInput,
  toLocalDateTimeInput,
  toUTCDateTimeInput,
} from '../api';
import {
  ChannelSchedulePanel,
  findScheduleConflicts,
  nextScheduleTimeRange,
  SCHEDULE_TIME_RANGE_OPTIONS,
} from './ChannelSchedulePanel';
import { Badge, Button, Card } from './ui';
import { Spinner } from './ProgressUI';
import { deriveProjectStage, type ProjectStage } from '../utils/projectStage';
import type {
  ChannelScheduleOverview,
  ProjectState,
  QueueJob,
  ScheduleTimeRange,
  UTCScheduleSuggestion,
} from '../types';

export const QueueTab = React.memo(function QueueTab({
  projects,
  channelBrand,
  onNotify,
  onOpenProject,
}: {
  projects: ProjectState[];
  channelBrand: string;
  onNotify: (msg: string, isErr?: boolean) => void;
  onOpenProject?: (slug: string) => void;
}) {
  const [jobs, setJobs] = useState<QueueJob[]>([]);
  const [paused, setPaused] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);

  // Batch schedule form
  const [selectedSlugs, setSelectedSlugs] = useState<string[]>([]);
  const [startRunAt, setStartRunAt] = useState(() =>
    toLocalDateTimeInput(new Date().toISOString()),
  );
  const [firstPublishAt, setFirstPublishAt] = useState('');
  const [staggerHours, setStaggerHours] = useState(24);
  const [targetMinutes, setTargetMinutes] = useState(60);
  const [privacyStatus, setPrivacyStatus] = useState<'private' | 'unlisted' | 'public'>('private');
  const [saveToDrive, setSaveToDrive] = useState(false);
  const [channelSchedule, setChannelSchedule] = useState<ChannelScheduleOverview | null>(null);
  const [scheduleLoading, setScheduleLoading] = useState(false);
  const [scheduleTimeRange, setScheduleTimeRange] = useState<ScheduleTimeRange>('auto');
  const [customStartHour, setCustomStartHour] = useState(8);
  const [customEndHour, setCustomEndHour] = useState(14);
  const [utcSuggestions, setUtcSuggestions] = useState<UTCScheduleSuggestion[]>([]);

  const lastJobsJSONRef = useRef('');

  const loadQueue = async () => {
    try {
      const res = await api.listQueue();
      const nextJobs = res.jobs || [];
      const nextJSON = JSON.stringify(nextJobs);
      if (nextJSON !== lastJobsJSONRef.current) {
        lastJobsJSONRef.current = nextJSON;
        setJobs(nextJobs);
      }
      const nextPaused = Boolean(res.paused);
      setPaused((prev) => (prev === nextPaused ? prev : nextPaused));
    } catch {
      // ignore initial transient
    }
  };

  const refreshChannelSchedule = useCallback(async (forceRefresh = false) => {
    setScheduleLoading(true);
    try {
      const overview = await api.getYouTubeSchedule(forceRefresh);
      setChannelSchedule(overview);
    } catch {
      // non-blocking
    } finally {
      setScheduleLoading(false);
    }
  }, []);

  const handleRefreshSchedule = useCallback(() => {
    void refreshChannelSchedule(true);
  }, [refreshChannelSchedule]);

  useEffect(() => {
    void loadQueue();
    void refreshChannelSchedule(false);
    const t = window.setInterval(() => void loadQueue(), 5000);
    return () => window.clearInterval(t);
  }, [refreshChannelSchedule]);

  const topProjects = useMemo(
    () => projects.filter((p) => !p.parent_project_slug),
    [projects],
  );

  // Stage Pipeline Board summary (Stacks News style)
  const stageCounts = useMemo(() => {
    const map: Record<ProjectStage, ProjectState[]> = {
      drafting: [],
      mastered: [],
      rendered: [],
      scheduled: [],
      published: [],
    };
    for (const p of topProjects) {
      map[deriveProjectStage(p)].push(p);
    }
    return map;
  }, [topProjects]);

  const firstPublishCandidateTimes = useMemo(
    () => (firstPublishAt ? [firstPublishAt] : []),
    [firstPublishAt],
  );
  const firstPublishConflicts = useMemo(
    () => (firstPublishAt ? findScheduleConflicts(firstPublishAt, channelSchedule) : []),
    [firstPublishAt, channelSchedule],
  );

  const toggleProject = (slug: string) => {
    setSelectedSlugs((prev) =>
      prev.includes(slug) ? prev.filter((s) => s !== slug) : [...prev, slug],
    );
  };

  const handleBatchSchedule = async () => {
    if (selectedSlugs.length === 0) {
      onNotify('Select one or more album projects to queue.', true);
      return;
    }
    setBusy('batch');
    try {
      const baseRun = fromLocalDateTimeInput(startRunAt) || new Date().toISOString();
      const basePub = fromUTCDateTimeInput(firstPublishAt);
      const staggerMs = Math.max(0, Number(staggerHours) || 0) * 3600 * 1000;

      const batch: Partial<QueueJob>[] = selectedSlugs.map((slug, idx) => {
        const proj = projects.find((p) => p.slug === slug);
        const isSingle = Boolean(proj && (proj.tracks?.length === 1 || proj.source_track_path));
        const runIso = new Date(Date.parse(baseRun) + idx * 15 * 60 * 1000).toISOString();
        const pubIso = basePub
          ? new Date(Date.parse(basePub) + idx * staggerMs).toISOString()
          : undefined;
        const savedPub = proj?.publish_config;
        return {
          type: 'youtube_publish',
          project_slug: slug,
          album_name: proj?.name || slug,
          run_at: runIso,
          publish_at: pubIso,
          publish_config: {
            ...(savedPub || {}),
            target_minutes: isSingle ? 0 : targetMinutes,
            crossfade_sec: isSingle ? 0 : savedPub?.crossfade_sec ?? 5,
            channel_brand_name: savedPub?.channel_brand_name || channelBrand || 'Silver Spoon Music',
            show_spectrum: Boolean(savedPub?.show_spectrum),
            mastering_polish: savedPub?.mastering_polish ?? true,
            privacy_status: pubIso ? 'private' : privacyStatus,
            schedule_at: pubIso,
            ai_disclosure: savedPub?.ai_disclosure ?? true,
            video_language: savedPub?.video_language || 'en',
            paid_promotion: Boolean(savedPub?.paid_promotion),
            comment_moderation: savedPub?.comment_moderation || 'standard',
            thumbnail_preset_id: proj?.thumbnail_preset_id || savedPub?.thumbnail_preset_id || undefined,
            seo_preset_id: proj?.seo_preset_id || savedPub?.seo_preset_id || undefined,
            channel_style_id: proj?.channel_style_id || savedPub?.channel_style_id || undefined,
            save_to_drive: saveToDrive,
          },
        };
      });

      await api.addQueueBatch(batch);
      setSelectedSlugs([]);
      await loadQueue();
      onNotify(`Queued ${batch.length} album job(s) with ${staggerHours}h publish stagger.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const suggestStart = async (rangeOverride?: ScheduleTimeRange) => {
    const r = rangeOverride || scheduleTimeRange;
    try {
      const res = await api.suggestScheduleUTC({
        slug: selectedSlugs[0] || undefined,
        count: 1,
        time_range: r,
        start_hour: customStartHour,
        end_hour: customEndHour,
      });
      if (res.schedule) setChannelSchedule(res.schedule);
      const list = res.suggestions || [];
      setUtcSuggestions(list);
      if (list[0]) {
        setFirstPublishAt(toUTCDateTimeInput(list[0].publish_at));
        onNotify(`Suggested UTC start: ${list[0].utc_label} (${list[0].reason})`);
      }
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    }
  };

  const statusVariant = (s: string) => {
    if (s === 'completed') return 'success';
    if (s === 'failed' || s === 'cancelled') return 'error';
    if (s === 'running') return 'info';
    return 'neutral';
  };

  const stageCols: { id: ProjectStage; label: string }[] = [
    { id: 'drafting', label: 'Drafting' },
    { id: 'mastered', label: 'Mastered' },
    { id: 'rendered', label: 'Rendered' },
    { id: 'scheduled', label: 'Scheduled' },
    { id: 'published', label: 'Published' },
  ];

  const sortedJobs = useMemo(
    () =>
      [...jobs].sort((a, b) =>
        (a.publish_at || a.run_at || '').localeCompare(b.publish_at || b.run_at || ''),
      ),
    [jobs],
  );

  return (
    <div className="flex flex-col gap-4">
      {/* Stage Pipeline Board (Stacks News style) */}
      <div className="grid grid-cols-2 gap-2 md:grid-cols-5">
        {stageCols.map((col) => {
          const list = stageCounts[col.id];
          return (
            <div
              key={col.id}
              className="flex flex-col gap-1.5 rounded-xl border border-border bg-surface p-3"
            >
              <div className="flex items-center justify-between text-xs font-bold">
                <span>{col.label}</span>
                <Badge variant={list.length > 0 ? 'info' : 'neutral'} label={String(list.length)} />
              </div>
              <div className="flex max-h-28 flex-col gap-1 overflow-y-auto">
                {list.length === 0 ? (
                  <span className="text-[11px] text-ink-muted">—</span>
                ) : (
                  list.slice(0, 6).map((p) => (
                    <button
                      key={p.slug}
                      type="button"
                      onClick={() => onOpenProject?.(p.slug)}
                      className="cursor-pointer truncate rounded border border-border bg-surface-2 px-2 py-1 text-left text-[11px] font-medium text-ink hover:bg-surface-3"
                    >
                      {p.name}
                    </button>
                  ))
                )}
              </div>
            </div>
          );
        })}
      </div>

      {/* Chronological Queue & Time Spine */}
      <Card className="p-4 flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <CalendarClock size={16} />
            <strong className="text-sm">Schedule Queue &amp; Time Spine</strong>
            <Badge
              variant={paused ? 'warning' : 'success'}
              label={paused ? 'Paused' : 'Active'}
            />
            <Badge variant="neutral" label={`${jobs.length} job(s)`} />
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Button
              variant="ghost"
              size="sm"
              label="Refresh"
              icon={<RefreshCw size={12} />}
              onClick={() => {
                void loadQueue();
                void refreshChannelSchedule(true);
              }}
            />
            <Button
              variant={paused ? 'primary' : 'secondary'}
              size="sm"
              label={paused ? 'Resume Queue' : 'Pause Queue'}
              icon={paused ? <Play size={12} /> : <Pause size={12} />}
              onClick={async () => {
                try {
                  const res = await api.pauseQueue(!paused);
                  setPaused(Boolean(res.paused));
                } catch (e) {
                  onNotify(e instanceof Error ? e.message : String(e), true);
                }
              }}
            />
          </div>
        </div>

        {sortedJobs.length === 0 ? (
          <div className="rounded-lg border border-dashed border-border-strong bg-surface-2 px-4 py-8 text-center text-xs text-ink-muted">
            Queue is empty. Use the Batch Scheduler below or queue releases directly from Create &amp; Synth / YouTube Draft.
          </div>
        ) : (
          <ol className="relative m-0 flex list-none flex-col gap-2 border-s-2 border-border ps-4">
            {sortedJobs.map((job) => {
              const displayTime = job.publish_at || job.run_at;
              return (
                <li
                  key={job.id}
                  className="relative flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-2/60 p-3 text-xs"
                >
                  <span
                    aria-hidden="true"
                    className={`absolute -start-[21px] top-4 h-2.5 w-2.5 rounded-full border-2 border-surface ${
                      job.status === 'completed'
                        ? 'bg-ok'
                        : job.status === 'failed'
                          ? 'bg-err'
                          : job.status === 'running'
                            ? 'bg-info'
                            : 'bg-border-strong'
                    }`}
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <strong className="truncate text-ink">
                        {job.album_name || job.project_slug || job.id}
                      </strong>
                      <Badge variant={statusVariant(job.status)} label={job.status} />
                      <Badge variant="neutral" label={job.type || 'youtube_publish'} />
                      {job.status === 'running' && <Spinner label="Running job" />}
                    </div>
                    <div className="mt-0.5 flex flex-wrap items-center gap-3 text-[11px] text-ink-muted">
                      {displayTime && (
                        <span>
                          Target: <strong className="text-ink">{displayTime.replace('T', ' ').slice(0, 16)} UTC</strong>{' '}
                          ({formatLocalFromUTC(displayTime)})
                        </span>
                      )}
                      {job.last_error && <span className="text-err font-semibold">{job.last_error}</span>}
                    </div>
                  </div>
                  <div className="flex items-center gap-1 shrink-0">
                    {job.status === 'failed' && (
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Retry"
                        icon={<RotateCcw size={11} />}
                        onClick={async () => {
                          await api.retryQueueJob(job.id);
                          await loadQueue();
                        }}
                      />
                    )}
                    {job.status !== 'running' && job.status !== 'completed' && (
                      <Button
                        variant="ghost"
                        size="sm"
                        label="Run Now"
                        icon={<Play size={11} />}
                        onClick={async () => {
                          await api.runQueueJob(job.id);
                          await loadQueue();
                        }}
                      />
                    )}
                    <button
                      type="button"
                      aria-label="Remove job"
                      onClick={async () => {
                        await api.removeQueueJob(job.id);
                        await loadQueue();
                      }}
                      className="cursor-pointer rounded p-1.5 text-ink-muted hover:text-err"
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>
                </li>
              );
            })}
          </ol>
        )}
      </Card>

      {/* Collapsible Multi-Album Batch Scheduler */}
      <details className="studio-disclosure">
        <summary>+ Add Multi-Album Batch Schedule &amp; YouTube Stagger</summary>
        <div className="flex flex-col gap-3">
          <ChannelSchedulePanel
            schedule={channelSchedule}
            loading={scheduleLoading}
            onRefresh={handleRefreshSchedule}
            candidateTimes={firstPublishCandidateTimes}
            compact
          />

          <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
            <label className="flex flex-col gap-1">
              <span className="text-[11.5px] font-semibold text-ink-muted">Start Processing At</span>
              <input
                type="datetime-local"
                value={startRunAt}
                onChange={(e) => setStartRunAt(e.target.value)}
              />
            </label>
            <div className="flex flex-col gap-1">
              <div className="flex items-center justify-between">
                <label htmlFor="queue-first-utc" className="text-[11.5px] font-semibold text-ink-muted">
                  First YT Publish (UTC)
                </label>
                <div className="inline-flex items-center gap-2 text-[11px]">
                  <button
                    type="button"
                    onClick={() => void suggestStart()}
                    className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-info hover:underline"
                  >
                    Suggest
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      const next = nextScheduleTimeRange(scheduleTimeRange);
                      setScheduleTimeRange(next);
                      void suggestStart(next);
                    }}
                    className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-ink-muted hover:text-ink"
                  >
                    Next Range
                  </button>
                </div>
              </div>
              <input
                id="queue-first-utc"
                type="datetime-local"
                value={firstPublishAt}
                onChange={(e) => setFirstPublishAt(e.target.value)}
              />
              {firstPublishConflicts.length > 0 && (
                <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-err">
                  <AlertTriangle size={11} /> Collision (&lt;3h) with {firstPublishConflicts[0].title}
                </span>
              )}
            </div>
            <label className="flex flex-col gap-1">
              <span className="text-[11.5px] font-semibold text-ink-muted">Time Range</span>
              <select
                value={scheduleTimeRange}
                onChange={(e) => setScheduleTimeRange(e.target.value as ScheduleTimeRange)}
              >
                {SCHEDULE_TIME_RANGE_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </label>
          </div>

          {scheduleTimeRange === 'custom' && (
            <div className="grid grid-cols-2 gap-2 max-w-xs">
              <input
                type="number"
                min={0}
                max={23}
                value={customStartHour}
                onChange={(e) => setCustomStartHour(Number(e.target.value))}
                placeholder="Start UTC hr"
              />
              <input
                type="number"
                min={0}
                max={23}
                value={customEndHour}
                onChange={(e) => setCustomEndHour(Number(e.target.value))}
                placeholder="End UTC hr"
              />
            </div>
          )}

          {utcSuggestions.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {utcSuggestions.map((s) => (
                <button
                  key={s.publish_at}
                  type="button"
                  onClick={() => setFirstPublishAt(toUTCDateTimeInput(s.publish_at))}
                  className="cursor-pointer rounded-full border border-border bg-surface px-2.5 py-1 text-[11px] hover:border-accent"
                >
                  {s.utc_label} · {s.reason}
                </button>
              ))}
            </div>
          )}

          <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
            <label className="flex flex-col gap-1">
              <span className="text-[11px] font-semibold text-ink-muted">Stagger (hours)</span>
              <input
                type="number"
                min={0}
                value={staggerHours}
                onChange={(e) => setStaggerHours(Number(e.target.value))}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-[11px] font-semibold text-ink-muted">Album Length (min)</span>
              <input
                type="number"
                min={5}
                value={targetMinutes}
                onChange={(e) => setTargetMinutes(Number(e.target.value))}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-[11px] font-semibold text-ink-muted">Privacy (if unscheduled)</span>
              <select
                value={privacyStatus}
                onChange={(e) => setPrivacyStatus(e.target.value as 'private' | 'unlisted' | 'public')}
              >
                <option value="private">Private</option>
                <option value="unlisted">Unlisted</option>
                <option value="public">Public</option>
              </select>
            </label>
            <label className="flex items-end gap-2 pb-2 text-xs">
              <input
                type="checkbox"
                checked={saveToDrive}
                onChange={(e) => setSaveToDrive(e.target.checked)}
              />
              <span>Sync to Drive</span>
            </label>
          </div>

          <div className="flex flex-wrap gap-1.5">
            {topProjects.map((p) => {
              const sel = selectedSlugs.includes(p.slug);
              return (
                <button
                  key={p.slug}
                  type="button"
                  onClick={() => toggleProject(p.slug)}
                  className={`cursor-pointer rounded-md border px-2.5 py-1 text-xs font-medium ${
                    sel
                      ? 'border-accent bg-accent text-accent-fg'
                      : 'border-border bg-surface text-ink hover:bg-surface-3'
                  }`}
                >
                  {sel ? '✓ ' : ''}
                  {p.name}
                </button>
              );
            })}
          </div>

          <div>
            <Button
              variant="primary"
              size="sm"
              label={`Queue ${selectedSlugs.length} Album(s)`}
              isLoading={busy === 'batch'}
              isDisabled={selectedSlugs.length === 0}
              onClick={() => void handleBatchSchedule()}
            />
          </div>
        </div>
      </details>
    </div>
  );
});
