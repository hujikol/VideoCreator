import React, { useEffect, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Terminal,
  XCircle,
} from 'lucide-react';
import { layoutStyles } from '../styles/layout.stylex';
import type { LogEvent } from '../types';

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

export const LiveLogDrawer = React.memo(function LiveLogDrawer({
  subscribeLogs,
}: {
  subscribeLogs: (listener: (ev: LogEvent) => void) => () => void;
}) {
  const [logs, setLogs] = useState<LogEvent[]>([]);
  const [showLogs, setShowLogs] = useState(false);
  const [unreadErrors, setUnreadErrors] = useState(0);
  // Empty set = show all logs; non-empty = show only selected categories (success / warn / error)
  const [activeFilters, setActiveFilters] = useState<FilterKey[]>([]);

  const showLogsRef = useRef(showLogs);
  showLogsRef.current = showLogs;
  const logBoxRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    return subscribeLogs((parsed) => {
      if (parsed.level === 'error' && !showLogsRef.current) {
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
    if (showLogs) {
      setUnreadErrors((n) => (n === 0 ? n : 0));
    }
  }, [showLogs]);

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
    if (showLogs && logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
    }
  }, [filteredLogs, showLogs]);

  const toggleFilter = (key: FilterKey) => {
    setActiveFilters((prev) =>
      prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key],
    );
    if (!showLogs) setShowLogs(true);
  };

  const pillStyle = (active: boolean, tone?: FilterKey): React.CSSProperties => {
    const toneColor =
      tone === 'success'
        ? 'var(--ok)'
        : tone === 'warn'
          ? 'var(--warn)'
          : tone === 'error'
            ? 'var(--err)'
            : 'var(--text)';
    const toneBg =
      tone === 'success'
        ? 'var(--ok-bg)'
        : tone === 'warn'
          ? 'var(--warn-bg)'
          : tone === 'error'
            ? 'var(--err-bg)'
            : 'var(--accent-subtle)';
    return {
      display: 'inline-flex',
      alignItems: 'center',
      gap: '4px',
      fontSize: '11.5px',
      fontWeight: active ? 600 : 500,
      padding: '2px 8px',
      borderRadius: '999px',
      border: `1px solid ${active ? toneColor : 'var(--border)'}`,
      background: active ? toneBg : 'var(--surface)',
      color: active ? toneColor : 'var(--text-muted)',
      cursor: 'pointer',
      lineHeight: 1.4,
    };
  };

  return (
    <footer className="studio-log-drawer">
      <div {...stylex.props(layoutStyles.rowBetween)}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            flexWrap: 'wrap',
            gap: '8px',
            fontSize: '12.5px',
            fontWeight: 600,
          }}
        >
          <Terminal size={14} />
          <span>
            Live Studio Log (
            {activeFilters.length > 0
              ? `${filteredLogs.length}/${logs.length}`
              : logs.length}
            )
          </span>
          {!showLogs && unreadErrors > 0 && (
            <Badge variant="error" label={`${unreadErrors} error(s)`} />
          )}

          {/* Filter pills: All / Success / Warning / Error */}
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: '5px', flexWrap: 'wrap' }}>
            <button
              type="button"
              onClick={() => setActiveFilters([])}
              style={pillStyle(activeFilters.length === 0)}
              title="Show all log entries"
            >
              All ({counts.all})
            </button>
            <button
              type="button"
              onClick={() => toggleFilter('success')}
              style={pillStyle(activeFilters.includes('success'), 'success')}
              title="Toggle success logs"
            >
              <CheckCircle2 size={11} />
              <span>Success ({counts.success})</span>
            </button>
            <button
              type="button"
              onClick={() => toggleFilter('warn')}
              style={pillStyle(activeFilters.includes('warn'), 'warn')}
              title="Toggle warning logs"
            >
              <AlertTriangle size={11} />
              <span>Warning ({counts.warn})</span>
            </button>
            <button
              type="button"
              onClick={() => toggleFilter('error')}
              style={pillStyle(activeFilters.includes('error'), 'error')}
              title="Toggle error logs"
            >
              <XCircle size={11} />
              <span>Error ({counts.error})</span>
            </button>
          </div>
        </div>

        <div {...stylex.props(layoutStyles.rowWrap)}>
          {logs.length > 0 && (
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
            label={showLogs ? 'Hide Log' : 'Show Log'}
            icon={showLogs ? <ChevronDown size={13} /> : <ChevronUp size={13} />}
            onClick={() => setShowLogs((s) => !s)}
          />
        </div>
      </div>

      {showLogs && (
        <div ref={logBoxRef} className="studio-log-body">
          {filteredLogs.length === 0 ? (
            <div style={{ color: 'var(--text-muted)' }}>
              {logs.length === 0
                ? 'Waiting for studio events...'
                : `No ${activeFilters.join(' / ')} logs recorded yet.`}
            </div>
          ) : (
            filteredLogs.map((ev, idx) => {
              const cat = classifyLog(ev);
              const color =
                cat === 'error'
                  ? 'var(--err)'
                  : cat === 'warn'
                    ? 'var(--warn)'
                    : cat === 'success'
                      ? 'var(--ok)'
                      : 'var(--text)';
              const tag =
                cat === 'error'
                  ? 'ERR'
                  : cat === 'warn'
                    ? 'WARN'
                    : cat === 'success'
                      ? 'OK'
                      : 'INFO';
              return (
                <div key={idx} style={{ color }}>
                  <span style={{ color: 'var(--text-muted)' }}>
                    [
                    {ev.time
                      ? ev.time.length > 8
                        ? ev.time.slice(11, 19)
                        : ev.time
                      : '--:--:--'}
                    ]
                  </span>{' '}
                  <span style={{ fontWeight: 600 }}>[{tag}]</span>{' '}
                  <span style={{ color: 'var(--text-muted)' }}>
                    [{ev.source || 'studio'}]
                  </span>{' '}
                  {ev.message}
                </div>
              );
            })
          )}
        </div>
      )}
    </footer>
  );
});
