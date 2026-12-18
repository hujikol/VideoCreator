import React, { useState } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import { Cloud, Cpu, Play, RefreshCw, Square } from 'lucide-react';
import { api } from '../api';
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
    ? `ABC Synth · ${bins?.sfizz_render ? 'sfizz ✓' : 'sfizz ✗'} · ${bins?.fluidsynth ? 'FluidSynth ✓' : 'FluidSynth ✗'} · ${health?.sfz_count ?? 0} SFZ`
    : isStarting
      ? 'Starting Local ABC Synth...'
      : state === 'error'
        ? 'ABC Synth Error'
        : 'ABC Synth Idle';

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
    <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
      <Badge
        variant={badgeVariant}
        icon={isStarting ? <Spinner label="Starting ABC Synth" /> : <Cpu size={12} />}
        label={summary}
      />

      {driveConnected ? (
        <Badge variant="success" icon={<Cloud size={12} />} label="Drive Connected" />
      ) : (
        <a
          href="/api/auth/drive/start"
          target="_blank"
          rel="noreferrer"
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: '5px',
            padding: '4px 9px',
            borderRadius: '6px',
            border: '1px solid var(--border-strong)',
            backgroundColor: 'var(--surface-2)',
            color: 'var(--text)',
            textDecoration: 'none',
            fontSize: '12px',
            fontWeight: 600,
          }}
          title="Optional local Google Drive OAuth for project browsing & backups"
        >
          <Cloud size={12} />
          <span>Connect Drive</span>
        </a>
      )}

      {isRunning ? (
        <>
          <Button
            variant="secondary"
            size="sm"
            label="Rescan Sounds"
            icon={<RefreshCw size={12} />}
            isLoading={busyAction === 'rescan'}
            onClick={() =>
              runAction('rescan', async () => {
                const res = await api.rescanSynthSounds();
                onNotify?.(
                  `Rescanned local sound library: ${res.counts?.sfz_count ?? 0} SFZ, ${res.counts?.soundfont_count ?? 0} SoundFont(s).`,
                );
              })
            }
          />
          {synth?.managed && (
            <Button
              variant="ghost"
              size="sm"
              label="Stop Synth"
              icon={<Square size={12} />}
              isLoading={busyAction === 'stop'}
              onClick={() => runAction('stop', () => api.stopSynth())}
            />
          )}
        </>
      ) : (
        <Button
          variant="secondary"
          size="sm"
          label={isStarting ? 'Starting...' : 'Start Synth'}
          icon={<Play size={12} />}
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
