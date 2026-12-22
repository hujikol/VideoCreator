import React, { useMemo, useState } from 'react';
import { AlertTriangle, Calendar, ChevronDown, ChevronRight, RefreshCw } from 'lucide-react';
import { formatLocalFromUTC, fromUTCDateTimeInput } from '../api';
import { Badge, Button } from './ui';
import type { ChannelScheduleOverview, ScheduledSlot, ScheduleTimeRange } from '../types';

export const SCHEDULE_TIME_RANGE_OPTIONS: {
  value: ScheduleTimeRange;
  label: string;
}[] = [
  { value: 'auto', label: 'Auto (Mood Best + Alts)' },
  { value: 'morning_utc', label: 'Morning / APAC (06–12 UTC)' },
  { value: 'daytime_utc', label: 'Midday / Focus (12–17 UTC)' },
  { value: 'evening_utc', label: 'Evening Prime (17–22 UTC)' },
  { value: 'late_night_utc', label: 'Late Night / Chill (22–05 UTC)' },
  { value: 'custom', label: 'Custom UTC Hours' },
];

export const SCHEDULE_RANGE_CYCLE: ScheduleTimeRange[] = [
  'auto',
  'morning_utc',
  'daytime_utc',
  'evening_utc',
  'late_night_utc',
];

export function nextScheduleTimeRange(current: ScheduleTimeRange): ScheduleTimeRange {
  const idx = SCHEDULE_RANGE_CYCLE.indexOf(current);
  if (idx < 0) return 'morning_utc';
  return SCHEDULE_RANGE_CYCLE[(idx + 1) % SCHEDULE_RANGE_CYCLE.length];
}

function parseUTCDate(val?: string): number | null {
  const raw = (val || '').trim();
  if (!raw) return null;
  const iso = raw.includes('T') && !raw.endsWith('Z') ? fromUTCDateTimeInput(raw) : raw;
  if (!iso) return null;
  const ms = Date.parse(iso);
  return Number.isNaN(ms) ? null : ms;
}

export function findScheduleConflicts(
  candidateUTC: string,
  schedule: ChannelScheduleOverview | null,
  minGapHours = 3,
): ScheduledSlot[] {
  if (!schedule || !candidateUTC) return [];
  const candMs = parseUTCDate(candidateUTC);
  if (candMs === null) return [];
  const gapMs = Math.max(1, minGapHours) * 3600 * 1000;
  return (schedule.upcoming || []).filter((slot) => {
    const slotMs = parseUTCDate(slot.publish_at);
    if (slotMs === null) return false;
    return Math.abs(candMs - slotMs) < gapMs;
  });
}

export const ChannelSchedulePanel = React.memo(function ChannelSchedulePanel({
  schedule,
  loading = false,
  onRefresh,
  candidateTimes = [],
  compact = false,
}: {
  schedule: ChannelScheduleOverview | null;
  loading?: boolean;
  onRefresh: () => void;
  candidateTimes?: string[];
  compact?: boolean;
}) {
  const [showRecent, setShowRecent] = useState(false);

  const upcoming = schedule?.upcoming || [];
  const recent = schedule?.recent_published || [];

  const ytUpcomingCount = useMemo(
    () => upcoming.filter((s) => s.source === 'youtube_scheduled').length,
    [upcoming],
  );
  const queueUpcomingCount = useMemo(
    () => upcoming.filter((s) => s.source === 'local_queue').length,
    [upcoming],
  );

  const conflictsBySlotId = useMemo(() => {
    const map = new Set<string>();
    const list: ScheduledSlot[] = [];
    for (const ct of candidateTimes) {
      for (const hit of findScheduleConflicts(ct, schedule)) {
        if (!map.has(hit.id)) {
          map.add(hit.id);
          list.push(hit);
        }
      }
    }
    return { ids: map, list };
  }, [candidateTimes, schedule]);

  const isAuthErr =
    Boolean(schedule?.youtube_warning) &&
    /invalid_grant|expired or revoked|not authenticated|\/api\/auth\/youtube\/start/i.test(
      schedule?.youtube_warning || '',
    );

  return (
    <div
      className={`flex flex-col gap-2.5 rounded-lg border border-border bg-surface-2 ${
        compact ? 'p-2.5' : 'p-3.5'
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Calendar size={14} />
          <span className="text-xs font-bold text-ink">YouTube Channel Upload Schedule</span>
          <Badge
            variant={ytUpcomingCount > 0 ? 'info' : 'neutral'}
            label={`${ytUpcomingCount} on YouTube`}
          />
          <Badge
            variant={queueUpcomingCount > 0 ? 'warning' : 'neutral'}
            label={`${queueUpcomingCount} queued`}
          />
          {schedule?.synced_at && (
            <span className="text-[11px] text-ink-muted">
              Synced {new Date(schedule.synced_at).toLocaleTimeString()}
            </span>
          )}
        </div>

        <Button
          variant="ghost"
          size="sm"
          label={loading ? 'Refreshing...' : 'Refresh'}
          icon={<RefreshCw size={12} />}
          isLoading={loading}
          onClick={onRefresh}
        />
      </div>

      {schedule?.youtube_warning && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-warn/40 bg-warn-bg px-2.5 py-1.5 text-[11.5px]">
          <span>YouTube sync note: {schedule.youtube_warning.slice(0, 140)}</span>
          {isAuthErr && (
            <a href="/api/auth/youtube/start" target="_blank" rel="noreferrer" className="font-semibold">
              Reconnect YouTube OAuth
            </a>
          )}
        </div>
      )}

      {conflictsBySlotId.list.length > 0 && (
        <div className="flex items-center gap-1.5 rounded-md border border-err/50 bg-err-bg px-2.5 py-2 text-xs font-semibold text-err">
          <AlertTriangle size={14} className="shrink-0" />
          <span>
            Schedule collision (&lt; 3h gap) with{' '}
            {conflictsBySlotId.list.map((c) => `"${c.title}" (${c.utc_label})`).join(', ')}.
          </span>
        </div>
      )}

      {upcoming.length === 0 ? (
        <div className="text-xs text-ink-muted">
          No upcoming scheduled YouTube videos or queued releases detected. Pick any recommended slot.
        </div>
      ) : (
        <div className={`flex flex-col gap-1.5 overflow-y-auto ${compact ? 'max-h-40' : 'max-h-64'}`}>
          {upcoming.map((slot) => {
            const clash = conflictsBySlotId.ids.has(slot.id);
            return (
              <div
                key={`${slot.source}-${slot.id}-${slot.publish_at}`}
                className={`flex flex-wrap items-center justify-between gap-2 rounded-md bg-surface px-2.5 py-1.5 text-xs ${
                  clash ? 'border-[1.5px] border-err' : 'border border-border'
                }`}
              >
                <div className="flex min-w-0 flex-1 items-center gap-1.5">
                  <Badge
                    variant={slot.source === 'youtube_scheduled' ? 'info' : 'warning'}
                    label={slot.source === 'youtube_scheduled' ? 'YouTube' : `Queue · ${slot.status}`}
                  />
                  {slot.url ? (
                    <a
                      href={slot.url}
                      target="_blank"
                      rel="noreferrer"
                      className="truncate font-semibold"
                    >
                      {slot.title}
                    </a>
                  ) : (
                    <span className="truncate font-semibold">{slot.title}</span>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  <strong className="text-[11.5px] tabular-nums">{slot.utc_label}</strong>
                  <span className="text-[11px] text-ink-muted">
                    ({formatLocalFromUTC(slot.publish_at)})
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {recent.length > 0 && (
        <div>
          <button
            type="button"
            onClick={() => setShowRecent((v) => !v)}
            className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[11.5px] font-semibold text-ink-muted hover:text-ink"
          >
            {showRecent ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            <span>Recent Channel Uploads ({recent.length})</span>
          </button>

          {showRecent && (
            <div className="mt-1.5 flex max-h-40 flex-col gap-1 overflow-y-auto">
              {recent.map((slot) => (
                <div
                  key={`recent-${slot.id}`}
                  className="flex items-center justify-between gap-2 rounded border border-border bg-surface px-2 py-1 text-[11.5px]"
                >
                  <div className="flex min-w-0 items-center gap-1.5">
                    <Badge variant="neutral" label={slot.status || 'published'} />
                    {slot.url ? (
                      <a href={slot.url} target="_blank" rel="noreferrer" className="truncate">
                        {slot.title}
                      </a>
                    ) : (
                      <span className="truncate">{slot.title}</span>
                    )}
                  </div>
                  <span className="shrink-0 text-[11px] text-ink-muted">{slot.utc_label}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
});
