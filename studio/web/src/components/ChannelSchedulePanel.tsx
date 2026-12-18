import React, { useMemo, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Badge } from '@astryxdesign/core/Badge';
import { Button } from '@astryxdesign/core/Button';
import { AlertTriangle, Calendar, ChevronDown, ChevronRight, RefreshCw } from 'lucide-react';
import { formatLocalFromUTC, fromUTCDateTimeInput } from '../api';
import { layoutStyles } from '../styles/layout.stylex';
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
      style={{
        padding: compact ? '10px 12px' : '12px 14px',
        borderRadius: '8px',
        border: '1px solid var(--border)',
        backgroundColor: 'var(--surface-2)',
        display: 'flex',
        flexDirection: 'column',
        gap: '8px',
      }}
    >
      <div {...stylex.props(layoutStyles.rowBetween)}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
          <Calendar size={14} />
          <span style={{ fontWeight: 700, fontSize: '12.5px' }}>
            Current YouTube Channel Upload Schedule
          </span>
          <Badge
            variant={ytUpcomingCount > 0 ? 'info' : 'neutral'}
            label={`${ytUpcomingCount} scheduled on YouTube`}
          />
          <Badge
            variant={queueUpcomingCount > 0 ? 'warning' : 'neutral'}
            label={`${queueUpcomingCount} in local queue`}
          />
          {schedule?.synced_at && (
            <span {...stylex.props(layoutStyles.smallText)}>
              Synced {new Date(schedule.synced_at).toLocaleTimeString()}
            </span>
          )}
        </div>

        <Button
          variant="ghost"
          size="sm"
          label={loading ? 'Refreshing...' : 'Refresh Schedule'}
          icon={<RefreshCw size={12} />}
          isLoading={loading}
          onClick={onRefresh}
        />
      </div>

      {schedule?.youtube_warning && (
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: '8px',
            flexWrap: 'wrap',
            padding: '6px 9px',
            borderRadius: '6px',
            backgroundColor: 'rgba(245, 158, 11, 0.12)',
            border: '1px solid rgba(245, 158, 11, 0.35)',
            fontSize: '11.5px',
          }}
        >
          <span>
            YouTube channel sync note: {schedule.youtube_warning.slice(0, 140)}
          </span>
          {isAuthErr && (
            <a
              href="/api/auth/youtube/start"
              target="_blank"
              rel="noreferrer"
              style={{ fontWeight: 600 }}
            >
              Reconnect YouTube OAuth
            </a>
          )}
        </div>
      )}

      {conflictsBySlotId.list.length > 0 && (
        <div {...stylex.props(layoutStyles.errBox)}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '12px', fontWeight: 600 }}>
            <AlertTriangle size={14} />
            <span>
              Schedule collision (&lt; 3h gap) with{' '}
              {conflictsBySlotId.list.map((c) => `"${c.title}" (${c.utc_label})`).join(', ')}.
            </span>
          </div>
        </div>
      )}

      {upcoming.length === 0 ? (
        <div {...stylex.props(layoutStyles.smallText)}>
          No upcoming scheduled YouTube videos or queued releases detected. Pick any recommended slot below.
        </div>
      ) : (
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: '5px',
            maxHeight: compact ? '150px' : '195px',
            overflowY: 'auto',
          }}
        >
          {upcoming.map((slot) => {
            const clash = conflictsBySlotId.ids.has(slot.id);
            return (
              <div
                key={`${slot.source}-${slot.id}-${slot.publish_at}`}
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: '8px',
                  flexWrap: 'wrap',
                  padding: '6px 9px',
                  borderRadius: '6px',
                  backgroundColor: 'var(--surface)',
                  border: clash
                    ? '1.5px solid var(--danger, #ef4444)'
                    : '1px solid var(--border)',
                  fontSize: '12px',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0, flex: '1 1 220px' }}>
                  <Badge
                    variant={slot.source === 'youtube_scheduled' ? 'info' : 'warning'}
                    label={slot.source === 'youtube_scheduled' ? 'YouTube' : `Queue · ${slot.status}`}
                  />
                  {slot.url ? (
                    <a
                      href={slot.url}
                      target="_blank"
                      rel="noreferrer"
                      style={{
                        fontWeight: 600,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {slot.title}
                    </a>
                  ) : (
                    <span
                      style={{
                        fontWeight: 600,
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {slot.title}
                    </span>
                  )}
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
                  <strong style={{ fontSize: '11.5px' }}>{slot.utc_label}</strong>
                  <span {...stylex.props(layoutStyles.smallText)}>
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
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: '4px',
              border: 'none',
              background: 'transparent',
              color: 'var(--text-muted)',
              cursor: 'pointer',
              fontSize: '11.5px',
              fontWeight: 600,
              padding: 0,
            }}
          >
            {showRecent ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
            <span>Recent Channel Uploads ({recent.length})</span>
          </button>

          {showRecent && (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: '4px',
                marginTop: '6px',
                maxHeight: '140px',
                overflowY: 'auto',
              }}
            >
              {recent.map((slot) => (
                <div
                  key={`recent-${slot.id}`}
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: '8px',
                    padding: '4px 8px',
                    borderRadius: '5px',
                    backgroundColor: 'var(--surface)',
                    border: '1px solid var(--border)',
                    fontSize: '11.5px',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: '6px', minWidth: 0 }}>
                    <Badge variant="neutral" label={slot.status || 'published'} />
                    {slot.url ? (
                      <a href={slot.url} target="_blank" rel="noreferrer" style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {slot.title}
                      </a>
                    ) : (
                      <span>{slot.title}</span>
                    )}
                  </div>
                  <span {...stylex.props(layoutStyles.smallText)}>{slot.utc_label}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
});
