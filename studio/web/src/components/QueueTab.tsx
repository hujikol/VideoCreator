import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Card } from '@astryxdesign/core/Card';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import {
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
import { layoutStyles } from '../styles/layout.stylex';
import {
  ChannelSchedulePanel,
  findScheduleConflicts,
  nextScheduleTimeRange,
  SCHEDULE_TIME_RANGE_OPTIONS,
} from './ChannelSchedulePanel';
import { Spinner } from './ProgressUI';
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
}: {
  projects: ProjectState[];
  channelBrand: string;
  onNotify: (msg: string, isErr?: boolean) => void;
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
      // ignore non-blocking initial schedule sync error
    } finally {
      setScheduleLoading(false);
    }
  }, []);

  const handleRefreshSchedule = useCallback(() => {
    void refreshChannelSchedule(true);
  }, [refreshChannelSchedule]);

  const firstPublishCandidateTimes = useMemo(
    () => (firstPublishAt ? [firstPublishAt] : []),
    [firstPublishAt],
  );
  const firstPublishConflicts = useMemo(
    () => (firstPublishAt ? findScheduleConflicts(firstPublishAt, channelSchedule) : []),
    [firstPublishAt, channelSchedule],
  );

  useEffect(() => {
    void loadQueue();
    void refreshChannelSchedule(false);
    const t = window.setInterval(() => void loadQueue(), 5000);
    return () => window.clearInterval(t);
  }, []);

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
        const savedThumbPreset =
          proj?.thumbnail_preset_id || savedPub?.thumbnail_preset_id || undefined;
        const savedSeoPreset = proj?.seo_preset_id || savedPub?.seo_preset_id || undefined;
        const savedStyleId = proj?.channel_style_id || savedPub?.channel_style_id || undefined;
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
            thumbnail_preset_id: savedThumbPreset,
            seo_preset_id: savedSeoPreset,
            channel_style_id: savedStyleId,
            save_to_drive: saveToDrive,
          },
        };
      });

      await api.addQueueBatch(batch);
      setSelectedSlugs([]);
      await loadQueue();
      onNotify(`Queued ${batch.length} album job(s) with ${staggerHours}h YouTube publish stagger.`);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setBusy(null);
    }
  };

  const statusVariant = (s: string) => {
    if (s === 'completed') return 'success';
    if (s === 'failed' || s === 'cancelled') return 'error';
    if (s === 'running') return 'info';
    return 'neutral';
  };

  return (
    <div {...stylex.props(layoutStyles.sectionStack)}>
      {/* Multi-Album Batch Scheduler */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <CalendarClock size={16} />
              <span>Multi-Album Batch Scheduler & YouTube Release Stagger</span>
            </div>
            <Badge
              variant={paused ? 'warning' : 'success'}
              label={paused ? 'Scheduler Paused' : 'Scheduler Active (15s poll)'}
            />
          </div>

          <ChannelSchedulePanel
            schedule={channelSchedule}
            loading={scheduleLoading}
            onRefresh={handleRefreshSchedule}
            candidateTimes={firstPublishCandidateTimes}
            compact
          />

          <div {...stylex.props(layoutStyles.grid3)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Start Queue Processing At</span>
              <input
                type="datetime-local"
                value={startRunAt}
                onChange={(e) => setStartRunAt(e.target.value)}
              />
            </label>
            <div {...stylex.props(layoutStyles.field)}>
              <div {...stylex.props(layoutStyles.rowBetween)}>
                <label htmlFor="queue-first-publish-utc" {...stylex.props(layoutStyles.fieldLabel)}>
                  First YouTube Publish At (UTC)
                </label>
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: '8px' }}>
                  <button
                    type="button"
                    onClick={async () => {
                      const res = await api.suggestScheduleUTC({
                        slug: selectedSlugs[0] || undefined,
                        count: 1,
                        time_range: scheduleTimeRange,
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
                    }}
                    style={{
                      border: 'none',
                      background: 'transparent',
                      color: 'var(--accent)',
                      cursor: 'pointer',
                      fontSize: '11.5px',
                      fontWeight: 600,
                      padding: 0,
                    }}
                  >
                    Suggest UTC Time
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const nextRange = nextScheduleTimeRange(scheduleTimeRange);
                      setScheduleTimeRange(nextRange);
                      const res = await api.suggestScheduleUTC({
                        slug: selectedSlugs[0] || undefined,
                        count: 1,
                        time_range: nextRange,
                      });
                      if (res.schedule) setChannelSchedule(res.schedule);
                      const list = res.suggestions || [];
                      setUtcSuggestions(list);
                      if (list[0]) {
                        setFirstPublishAt(toUTCDateTimeInput(list[0].publish_at));
                        onNotify(`Switched range: ${list[0].range_label || nextRange} (${list[0].utc_label})`);
                      }
                    }}
                    style={{
                      border: 'none',
                      background: 'transparent',
                      color: 'var(--text-muted)',
                      cursor: 'pointer',
                      fontSize: '11px',
                      fontWeight: 600,
                      padding: 0,
                    }}
                  >
                    Another Range
                  </button>
                </div>
              </div>
              <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', alignItems: 'center' }}>
                <select
                  aria-label="Queue Recommendation Time Range"
                  value={scheduleTimeRange}
                  onChange={async (e) => {
                    const nextRange = e.target.value as ScheduleTimeRange;
                    setScheduleTimeRange(nextRange);
                    const res = await api.suggestScheduleUTC({
                      slug: selectedSlugs[0] || undefined,
                      count: 1,
                      time_range: nextRange,
                      start_hour: customStartHour,
                      end_hour: customEndHour,
                    });
                    if (res.schedule) setChannelSchedule(res.schedule);
                    const list = res.suggestions || [];
                    setUtcSuggestions(list);
                    if (list[0]) {
                      setFirstPublishAt(toUTCDateTimeInput(list[0].publish_at));
                    }
                  }}
                  style={{ flex: '1 1 160px', fontSize: '12px' }}
                >
                  {SCHEDULE_TIME_RANGE_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
                {scheduleTimeRange === 'custom' && (
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: '4px', fontSize: '11px' }}>
                    <select
                      aria-label="Queue custom start UTC hour"
                      value={customStartHour}
                      onChange={(e) => setCustomStartHour(Number(e.target.value))}
                      style={{ width: '72px', fontSize: '11px' }}
                    >
                      {Array.from({ length: 24 }, (_, h) => (
                        <option key={h} value={h}>
                          {String(h).padStart(2, '0')}:00
                        </option>
                      ))}
                    </select>
                    <span>–</span>
                    <select
                      aria-label="Queue custom end UTC hour"
                      value={customEndHour}
                      onChange={(e) => setCustomEndHour(Number(e.target.value))}
                      style={{ width: '72px', fontSize: '11px' }}
                    >
                      {Array.from({ length: 24 }, (_, h) => (
                        <option key={h} value={h}>
                          {String(h).padStart(2, '0')}:00
                        </option>
                      ))}
                    </select>
                  </div>
                )}
              </div>
              <input
                id="queue-first-publish-utc"
                type="datetime-local"
                value={firstPublishAt}
                onChange={(e) => setFirstPublishAt(e.target.value)}
              />
              {firstPublishAt && (
                <span {...stylex.props(layoutStyles.smallText)}>
                  Local: {formatLocalFromUTC(firstPublishAt)}
                </span>
              )}
              {firstPublishConflicts.length > 0 && (
                <span style={{ fontSize: '11px', color: 'var(--danger, #ef4444)', fontWeight: 600 }}>
                  Conflict (&lt;3h):{' '}
                  {firstPublishConflicts.map((c) => `${c.title} (${c.utc_label})`).join(', ')}
                </span>
              )}
              {utcSuggestions.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '4px', marginTop: '4px' }}>
                  {utcSuggestions.map((s) => {
                    const val = toUTCDateTimeInput(s.publish_at);
                    const active = firstPublishAt === val;
                    return (
                      <button
                        key={s.publish_at}
                        type="button"
                        onClick={() => setFirstPublishAt(val)}
                        style={{
                          textAlign: 'left',
                          padding: '4px 7px',
                          borderRadius: '5px',
                          border: `1px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                          backgroundColor: active ? 'var(--accent-subtle)' : 'var(--surface-2)',
                          fontSize: '11px',
                          cursor: 'pointer',
                        }}
                      >
                        <strong>{s.utc_label}</strong>
                        {s.range_label ? ` · ${s.range_label}` : ''} · Local: {formatLocalFromUTC(s.publish_at)}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Stagger Hours Between Releases</span>
              <input
                type="number"
                min={0}
                max={720}
                value={staggerHours}
                onChange={(e) => setStaggerHours(Number(e.target.value))}
              />
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Target Video Length</span>
              <select
                value={targetMinutes}
                onChange={(e) => setTargetMinutes(Number(e.target.value))}
              >
                <option value={0}>Natural 1x Length</option>
                <option value={60}>60 Minutes</option>
                <option value={120}>120 Minutes</option>
              </select>
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Fallback Privacy (if unscheduled)</span>
              <select
                value={privacyStatus}
                onChange={(e) =>
                  setPrivacyStatus(e.target.value as 'private' | 'unlisted' | 'public')
                }
              >
                <option value="private">Private</option>
                <option value="unlisted">Unlisted</option>
                <option value="public">Public</option>
              </select>
            </label>
            <div style={{ display: 'flex', alignItems: 'flex-end' }}>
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
                  checked={saveToDrive}
                  onChange={(e) => setSaveToDrive(e.target.checked)}
                />
                <span>Backup to Google Drive</span>
              </label>
            </div>
          </div>

          {/* Project Checkboxes */}
          <div {...stylex.props(layoutStyles.mutedBox)}>
            <div {...stylex.props(layoutStyles.fieldLabel)} style={{ marginBottom: '6px' }}>
              Select Projects to Batch Schedule ({selectedSlugs.length} selected)
            </div>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              {projects
                .filter((p) => !p.parent_project_slug)
                .map((p) => (
                <label
                  key={p.slug}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '6px',
                    padding: '4px 9px',
                    borderRadius: '6px',
                    border: '1px solid var(--border)',
                    backgroundColor: 'var(--surface)',
                    fontSize: '12px',
                    cursor: 'pointer',
                  }}
                >
                  <input
                    type="checkbox"
                    checked={selectedSlugs.includes(p.slug)}
                    onChange={() => toggleProject(p.slug)}
                  />
                  <span>
                    {p.name} ({p.tracks?.length || 0} tracks)
                  </span>
                </label>
              ))}
              {projects.length === 0 && (
                <span {...stylex.props(layoutStyles.smallText)}>No local album projects found.</span>
              )}
            </div>
          </div>

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Button
                variant="secondary"
                size="sm"
                label={paused ? 'Resume Scheduler' : 'Pause Scheduler'}
                icon={paused ? <Play size={13} /> : <Pause size={13} />}
                onClick={async () => {
                  const res = await api.pauseQueue(!paused);
                  setPaused(res.paused);
                }}
              />
              <Button
                variant="secondary"
                size="sm"
                label="Refresh Queue"
                icon={<RefreshCw size={13} />}
                onClick={loadQueue}
              />
            </div>

            <Button
              variant="primary"
              label={`Schedule ${selectedSlugs.length} Selected Album(s)`}
              isLoading={busy === 'batch'}
              isDisabled={selectedSlugs.length === 0}
              onClick={handleBatchSchedule}
            />
          </div>
        </div>
      </Card>

      {/* Queue Jobs Table */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepTitleRow)}>
            <span>Scheduled Jobs ({jobs.length})</span>
          </div>

          <div {...stylex.props(layoutStyles.tableWrap)}>
            <table {...stylex.props(layoutStyles.table)}>
              <thead>
                <tr>
                  <th {...stylex.props(layoutStyles.th)}>Album / Project</th>
                  <th {...stylex.props(layoutStyles.th)}>Type</th>
                  <th {...stylex.props(layoutStyles.th)}>Status</th>
                  <th {...stylex.props(layoutStyles.th)}>Progress</th>
                  <th {...stylex.props(layoutStyles.th)}>Run At</th>
                  <th {...stylex.props(layoutStyles.th)}>Publish At</th>
                  <th {...stylex.props(layoutStyles.th)}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {jobs.map((job) => (
                  <tr key={job.id}>
                    <td {...stylex.props(layoutStyles.td)}>
                      <div style={{ fontWeight: 600 }}>
                        {job.album_name || job.project_slug || job.id}
                      </div>
                      {(job.last_error || job.message) && (
                        <div
                          style={{
                            fontSize: '11px',
                            color: job.last_error ? 'var(--err)' : 'var(--text-muted)',
                          }}
                        >
                          {job.last_error || job.message}
                        </div>
                      )}
                    </td>
                    <td {...stylex.props(layoutStyles.td)}>
                      <div>{job.type}</div>
                      {job.thumbnail_mode && (
                        <div style={{ marginTop: '3px' }}>
                          <Badge
                            variant={job.thumbnail_mode === 'shared' ? 'info' : 'neutral'}
                            label={job.thumbnail_mode === 'shared' ? 'Shared Thumb' : 'Individual Thumb'}
                          />
                        </div>
                      )}
                    </td>
                    <td {...stylex.props(layoutStyles.td)}>
                      <Badge
                        variant={statusVariant(job.status)}
                        icon={job.status === 'running' ? <Spinner label={job.id} /> : undefined}
                        label={job.status}
                      />
                    </td>
                    <td {...stylex.props(layoutStyles.td)} style={{ minWidth: '130px' }}>
                      <progress
                        className="step-progress"
                        value={job.progress || 0}
                        max={100}
                        aria-label={`Job ${job.id} progress`}
                      />
                    </td>
                    <td {...stylex.props(layoutStyles.td)}>
                      {job.run_at ? `${toUTCDateTimeInput(job.run_at).replace('T', ' ')} UTC` : 'Immediate'}
                    </td>
                    <td {...stylex.props(layoutStyles.td)}>
                      {job.publish_at ? (
                        <div>
                          <div>{toUTCDateTimeInput(job.publish_at).replace('T', ' ')} UTC</div>
                          <div style={{ fontSize: '11px', color: 'var(--text-muted)' }}>
                            {new Date(job.publish_at).toLocaleString()}
                          </div>
                        </div>
                      ) : (
                        'Draft'
                      )}
                    </td>
                    <td {...stylex.props(layoutStyles.td)}>
                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        {(job.status === 'queued' || job.status === 'failed') && (
                          <Button
                            variant="secondary"
                            size="sm"
                            label="Run Now"
                            icon={<Play size={12} />}
                            onClick={async () => {
                              await api.runQueueJob(job.id);
                              await loadQueue();
                            }}
                          />
                        )}
                        {(job.status === 'failed' || job.status === 'cancelled') && (
                          <Button
                            variant="secondary"
                            size="sm"
                            label="Retry"
                            icon={<RotateCcw size={12} />}
                            onClick={async () => {
                              await api.retryQueueJob(job.id);
                              await loadQueue();
                            }}
                          />
                        )}
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Remove"
                          icon={<Trash2 size={12} />}
                          onClick={async () => {
                            await api.removeQueueJob(job.id);
                            await loadQueue();
                          }}
                        />
                      </div>
                    </td>
                  </tr>
                ))}
                {jobs.length === 0 && (
                  <tr>
                    <td
                      colSpan={7}
                      {...stylex.props(layoutStyles.td)}
                      style={{ textAlign: 'center', color: 'var(--text-muted)' }}
                    >
                      Queue is empty. Schedule albums from Step D, Tab 3, or Multi-Album Batch above.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </div>
      </Card>
    </div>
  );
});
