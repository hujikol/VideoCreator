import React from 'react';
import { Badge } from './ui';
import type { OperationStatus } from '../types';

function formatPct(p: number): string {
  if (p > 0 && p < 100 && !Number.isInteger(p)) {
    return `${p.toFixed(1)}%`;
  }
  return `${Math.round(p)}%`;
}

function splitErrorSummary(raw?: string): { summary: string; details?: string } {
  const txt = (raw || '').trim();
  if (!txt) return { summary: 'Step failed' };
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

export const StepStatusPill = React.memo(function StepStatusPill({
  status,
}: {
  status?: OperationStatus;
}) {
  const state = status?.state || 'idle';
  if (state === 'running') {
    return (
      <Badge
        variant="info"
        icon={<Spinner label={status?.message || 'Running'} />}
        label={
          status && status.progress > 0 ? `${formatPct(status.progress)} Running` : 'Running'
        }
      />
    );
  }
  if (state === 'done') return <Badge variant="success" label="Done" />;
  if (state === 'error') return <Badge variant="error" label="Error" />;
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
    <div className="flex flex-col gap-1.5 rounded-lg border border-border bg-surface-2 px-3 py-2">
      <div className="flex items-center justify-between gap-2 text-xs">
        <div
          role="status"
          aria-live="polite"
          className={`flex items-center gap-2 font-medium min-w-0 ${
            state === 'error'
              ? 'text-err'
              : state === 'done'
                ? 'text-ok'
                : 'text-ink'
          }`}
        >
          {isRunning && <Spinner label={status?.message || 'In progress'} />}
          <span className="truncate">
            {state === 'error'
              ? errInfo?.summary || 'Step failed'
              : status?.message || idleText || ''}
          </span>
        </div>
        {isRunning && (
          <span className="shrink-0 tabular-nums text-ink-muted">
            {hasDeterminate ? formatPct(status!.progress) : 'Working...'}
          </span>
        )}
        {state === 'done' && (
          <span className="shrink-0 font-semibold text-ok">100%</span>
        )}
      </div>

      {errInfo?.details && (
        <details className="text-[11.5px] text-ink-muted">
          <summary className="cursor-pointer font-semibold">Show full error details</summary>
          <pre
            role="region"
            aria-label="Error details"
            tabIndex={0}
            className="mt-1.5 max-h-44 overflow-auto whitespace-pre-wrap break-words rounded border border-border bg-bg p-2 text-[11px] text-ink"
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
