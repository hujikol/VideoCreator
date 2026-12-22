import React, { useState } from 'react';
import { Cloud, Cpu, Play, RefreshCw, Square } from 'lucide-react';
import { api } from '../api';
import { Badge, Button } from './ui';
import { Spinner } from './ProgressUI';
import type { SynthHealth, SynthStatus } from '../types';

export const SynthStatusCard = React.memo(function SynthStatusCard({
  synth,
  synthHealth,
  driveConnected,
  onStatusUpdated,
  onError,
  onNotify,
}: {
  synth: SynthStatus | null;
  synthHealth: SynthHealth | null;
  driveConnected: boolean;
  onStatusUpdated: () => Promise<void>;
  onError: (msg: string) => void;
  onNotify?: (msg: string) => void;
}) {
  const [busyAction, setBusyAction] = useState<'start' | 'stop' | 'rescan' | null>(null);

  const state = synth?.state || 'stopped';
  const health = synthHealth || synth?.health || null;
  const isRunning = state === 'running' && Boolean(health);
  const isStarting = state === 'starting';

  const badgeVariant = isRunning
    ? health?.ok
      ? 'success'
      : 'warning'
    : state === 'error'
      ? 'error'
      : isStarting
        ? 'info'
        : 'neutral';

  const bins = health?.binaries;
  const summary = isRunning
    ? `Synth Ready · ${health?.sfz_count ?? 0} SFZ`
    : isStarting
      ? 'Starting Synth...'
      : state === 'error'
        ? 'Synth Error'
        : 'Synth Idle';

  const detailTitle = isRunning
    ? `ABC Synth running · sfizz ${bins?.sfizz_render ? 'OK' : 'missing'} · FluidSynth ${bins?.fluidsynth ? 'OK' : 'missing'} · ${health?.sfz_count ?? 0} SFZ`
    : summary;

  const runAction = async (kind: 'start' | 'stop' | 'rescan', fn: () => Promise<unknown>) => {
    setBusyAction(kind);
    try {
      await fn();
      await onStatusUpdated();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div className="flex items-center gap-1.5 min-w-0">
      <Badge
        variant={badgeVariant}
        title={detailTitle}
        icon={isStarting ? <Spinner label="Starting ABC Synth" /> : <Cpu size={12} />}
        label={summary}
      />

      {driveConnected ? (
        <Badge
          variant="success"
          icon={<Cloud size={11} />}
          label="Drive"
          className="hidden md:inline-flex"
        />
      ) : (
        <a
          href="/api/auth/drive/start"
          target="_blank"
          rel="noreferrer"
          title="Optional local Google Drive OAuth for project browsing & backups"
          className="hidden md:inline-flex items-center gap-1 rounded-full border border-border-strong bg-surface-2 px-2 py-0.5 text-[11px] font-semibold text-ink no-underline hover:bg-surface-3"
        >
          <Cloud size={11} />
          <span>Drive</span>
        </a>
      )}

      {isRunning ? (
        <>
          <Button
            variant="ghost"
            size="sm"
            label="Rescan"
            icon={<RefreshCw size={12} />}
            isLoading={busyAction === 'rescan'}
            className="hidden lg:inline-flex"
            onClick={() =>
              runAction('rescan', async () => {
                const res = await api.rescanSynthSounds();
                onNotify?.(
                  `Rescanned sound library: ${res.counts?.sfz_count ?? 0} SFZ, ${res.counts?.soundfont_count ?? 0} SoundFont(s).`,
                );
              })
            }
          />
          {synth?.managed && (
            <Button
              variant="ghost"
              size="sm"
              label="Stop"
              icon={<Square size={11} />}
              isLoading={busyAction === 'stop'}
              onClick={() => runAction('stop', () => api.stopSynth())}
            />
          )}
        </>
      ) : (
        <Button
          variant="secondary"
          size="sm"
          label={isStarting ? 'Starting...' : 'Start'}
          icon={<Play size={11} />}
          isLoading={busyAction === 'start' || isStarting}
          onClick={() =>
            runAction('start', async () => {
              await api.startSynth();
              onNotify?.('Local ABC Synthesizer is running.');
            })
          }
        />
      )}
    </div>
  );
});
