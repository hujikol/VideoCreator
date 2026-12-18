import React from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import type { OperationStatus } from '../types';

function formatPct(p: number): string {
  if (p > 0 && p < 100 && !Number.isInteger(p)) {
    return `${p.toFixed(1)}%`;
  }
  return `${Math.round(p)}%`;
}

function splitErrorSummary(raw?: string): { summary: string; details?: string } {
  const txt = (raw || '').trim();
  if (!txt) {
    return { summary: 'Step failed' };
  }
  const lines = txt
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean);
  if (lines.length <= 1 && txt.length <= 200) {
    return { summary: txt };
  }
  const first = lines[0] || txt;
  const summary = first.length > 180 ? `${first.slice(0, 177)}...` : first;
  return { summary, details: txt };
}

export const Spinner = React.memo(function Spinner({ label = 'Working' }: { label?: string }) {
  return <progress aria-label={label} className="loading-spinner" />;
});

export const StepStatusPill = React.memo(function StepStatusPill({ status }: { status?: OperationStatus }) {
  const state = status?.state || 'idle';
  if (state === 'running') {
    return (
      <Badge
        variant="info"
        icon={<Spinner label={status?.message || 'Running'} />}
        label={
          status && status.progress > 0
            ? `${formatPct(status.progress)} Running`
            : 'Running'
        }
      />
    );
  }
  if (state === 'done') {
    return <Badge variant="success" label="Done" />;
  }
  if (state === 'error') {
    return <Badge variant="error" label="Error" />;
  }
  return <Badge variant="neutral" label="Ready" />;
});

export const StepProgress = React.memo(function StepProgress({
  status,
  idleText,
}: {
  status?: OperationStatus;
  idleText?: string;
}) {
  const state = status?.state || 'idle';
  if (state === 'idle' && !status?.message && !idleText) {
    return null;
  }

  const isRunning = state === 'running';
  const hasDeterminate =
    isRunning && typeof status?.progress === 'number' && status.progress > 0;
  const tone =
    state === 'done'
      ? 'ok'
      : state === 'error'
        ? 'err'
        : isRunning
          ? 'info'
          : undefined;
  const errInfo = state === 'error' ? splitErrorSummary(status?.error) : null;

  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: '6px',
        padding: '8px 10px',
        borderRadius: '6px',
        backgroundColor: 'var(--surface-2)',
        border: '1px solid var(--border)',
      }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: '8px',
          fontSize: '12px',
        }}
      >
        <div
          role="status"
          aria-live="polite"
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: '8px',
            color:
              state === 'error'
                ? 'var(--err)'
                : state === 'done'
                  ? 'var(--ok)'
                  : 'var(--text)',
            fontWeight: 500,
          }}
        >
          {isRunning && <Spinner label={status?.message || 'In progress'} />}
          <span>
            {state === 'error'
              ? errInfo?.summary || 'Step failed'
              : status?.message || idleText || ''}
          </span>
        </div>
        {isRunning && (
          <span style={{ color: 'var(--text-muted)', fontVariantNumeric: 'tabular-nums' }}>
            {hasDeterminate ? formatPct(status!.progress) : 'Working...'}
          </span>
        )}
        {state === 'done' && (
          <span style={{ color: 'var(--ok)', fontWeight: 600 }}>100%</span>
        )}
      </div>

      {errInfo?.details && (
        <details style={{ fontSize: '11.5px', color: 'var(--text-muted)' }}>
          <summary style={{ cursor: 'pointer', fontWeight: 600 }}>
            Show full error details
          </summary>
          <pre
            role="region"
            aria-label="Error details"
            tabIndex={0}
            style={{
              margin: '6px 0 0',
              padding: '8px',
              maxHeight: '180px',
              overflow: 'auto',
              borderRadius: '4px',
              backgroundColor: 'var(--bg)',
              border: '1px solid var(--border)',
              color: 'var(--text)',
              fontSize: '11px',
              whiteSpace: 'pre-wrap',
              wordBreak: 'break-word',
            }}
          >
            <code>{errInfo.details}</code>
          </pre>
        </details>
      )}

      {isRunning &&
        (hasDeterminate ? (
          <progress
            className="step-progress"
            data-tone={tone}
            value={Math.min(100, Math.max(0, status!.progress))}
            max={100}
            aria-label={status?.message || 'Step progress'}
          />
        ) : (
          <progress
            className="step-progress"
            data-tone={tone}
            aria-label={status?.message || 'Step progress'}
          />
        ))}

      {state === 'done' && (
        <progress
          className="step-progress"
          data-tone="ok"
          value={100}
          max={100}
          aria-label="Completed"
        />
      )}
    </div>
  );
});
