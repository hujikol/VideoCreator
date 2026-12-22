import React, { useEffect, useMemo, useState } from 'react';
import {
  CheckCircle2,
  Cpu,
  RefreshCw,
  Search,
  Settings2,
  Sparkles,
  Volume2,
  XCircle,
} from 'lucide-react';
import { api } from '../api';
import { Badge, Button, Card, SegmentedControl } from './ui';
import { PresetsTab as ChannelPresetsEditor } from './PresetsEditor';
import type {
  OperationStatus,
  SEOSkillPreset,
  SynthHealth,
  SynthSoundEntry,
  SynthStatus,
  ThumbnailPreset,
  ToolHealth,
} from '../types';

type SystemTab = 'presets' | 'sounds' | 'health';

export const PresetsSystemWorkspace = React.memo(function PresetsSystemWorkspace({
  thumbnailPresets,
  seoPresets,
  ops,
  tools,
  synth,
  synthHealth,
  agyModel,
  onThumbnailPresetsChange,
  onSeoPresetsChange,
  onRefreshHealth,
  onNotify,
}: {
  thumbnailPresets: ThumbnailPreset[];
  seoPresets: SEOSkillPreset[];
  ops: Record<string, OperationStatus>;
  tools: ToolHealth | null;
  synth: SynthStatus | null;
  synthHealth: SynthHealth | null;
  agyModel: string;
  onThumbnailPresetsChange: (next: ThumbnailPreset[]) => void;
  onSeoPresetsChange: (next: SEOSkillPreset[]) => void;
  onRefreshHealth: () => Promise<void>;
  onNotify: (msg: string, isErr?: boolean) => void;
}) {
  const [tab, setTab] = useState<SystemTab>('presets');
  const [sounds, setSounds] = useState<SynthSoundEntry[]>([]);
  const [soundQuery, setSoundQuery] = useState('');
  const [engineFilter, setEngineFilter] = useState<'all' | 'sfizz' | 'fluidsynth'>('all');
  const [busy, setBusy] = useState<string | null>(null);

  const loadSounds = async () => {
    try {
      const r = await api.listSynthSounds();
      setSounds(r.sounds || []);
    } catch {
      // ignore if synth stopped
    }
  };

  useEffect(() => {
    if (tab === 'sounds' && sounds.length === 0) {
      void loadSounds();
    }
  }, [tab, sounds.length]);

  const filteredSounds = useMemo(() => {
    const q = soundQuery.trim().toLowerCase();
    return sounds.filter((s) => {
      if (engineFilter !== 'all' && s.engine !== engineFilter) return false;
      if (q && !s.name.toLowerCase().includes(q) && !s.category.toLowerCase().includes(q) && !s.id.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [sounds, soundQuery, engineFilter]);

  const toolRows = [
    { label: 'FFmpeg', ok: Boolean(tools?.ffmpeg), hint: 'Audio mastering & MP4 encoding' },
    { label: 'FFprobe', ok: Boolean(tools?.ffprobe), hint: 'Media inspection' },
    { label: 'yt-dlp', ok: Boolean(tools?.yt_dlp), hint: 'YouTube reference download' },
    { label: 'Antigravity CLI', ok: Boolean(tools?.agy), hint: `Model: ${agyModel}` },
    { label: 'Chrome / Edge', ok: Boolean(tools?.chrome), hint: 'Dynamic thumbnails & Studio automation' },
    { label: 'ABC Synth Ready', ok: Boolean(tools?.synth_ready), hint: synth?.url || '127.0.0.1:8765' },
    { label: 'YouTube OAuth', ok: Boolean(tools?.youtube_token), hint: 'API upload & scheduling', authUrl: '/api/auth/youtube/start' },
    { label: 'Google Drive OAuth', ok: Boolean(tools?.drive_token), hint: 'Optional backup & import', authUrl: '/api/auth/drive/start' },
    { label: 'Unsplash API Key', ok: Boolean(tools?.unsplash_key), hint: 'Optional (rod fallback active)' },
    { label: 'Pexels API Key', ok: Boolean(tools?.pexels_key), hint: 'Optional (rod fallback active)' },
  ];

  const health = synthHealth || synth?.health || null;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="m-0 text-lg font-bold tracking-tight">Presets &amp; System</h2>
          <p className="m-0 text-xs text-ink-muted">
            Channel AI learner, reusable Thumbnail/SEO presets, SFZ sound banks &amp; local tool health.
          </p>
        </div>
        <SegmentedControl<SystemTab>
          ariaLabel="Presets and system sections"
          value={tab}
          onChange={setTab}
          layoutId="system-subtab"
          options={[
            { id: 'presets', label: 'Channel AI & Presets', icon: <Sparkles size={13} /> },
            { id: 'sounds', label: 'Sound Library', icon: <Volume2 size={13} />, badge: sounds.length || undefined },
            { id: 'health', label: 'System & Health', icon: <Settings2 size={13} /> },
          ]}
        />
      </div>

      {tab === 'presets' && (
        <ChannelPresetsEditor
          thumbnailPresets={thumbnailPresets}
          seoPresets={seoPresets}
          ops={ops}
          onThumbnailPresetsChange={onThumbnailPresetsChange}
          onSeoPresetsChange={onSeoPresetsChange}
          onNotify={onNotify}
        />
      )}

      {tab === 'sounds' && (
        <Card className="p-4 flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <Volume2 size={16} />
              <strong className="text-sm">Local SFZ &amp; FluidSynth Sound Library</strong>
              <Badge variant="neutral" label={`${filteredSounds.length} shown`} />
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="secondary"
                size="sm"
                label="Rescan Sounds"
                icon={<RefreshCw size={12} />}
                isLoading={busy === 'rescan'}
                onClick={async () => {
                  setBusy('rescan');
                  try {
                    const r = await api.rescanSynthSounds();
                    setSounds(r.sounds || []);
                    await onRefreshHealth();
                    onNotify(`Rescanned ${r.sounds?.length || 0} sound(s).`);
                  } catch (e) {
                    onNotify(e instanceof Error ? e.message : String(e), true);
                  } finally {
                    setBusy(null);
                  }
                }}
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <div className="relative flex-1 min-w-[200px]">
              <Search size={13} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-ink-muted" />
              <input
                type="search"
                value={soundQuery}
                onChange={(e) => setSoundQuery(e.target.value)}
                placeholder="Search instruments or categories..."
                className="!pl-8"
              />
            </div>
            <SegmentedControl
              ariaLabel="Filter by synth engine"
              value={engineFilter}
              onChange={setEngineFilter}
              layoutId="sound-engine-filter"
              options={[
                { id: 'all', label: 'All' },
                { id: 'sfizz', label: 'Hero SFZ' },
                { id: 'fluidsynth', label: 'FluidSynth GM' },
              ]}
            />
          </div>

          {filteredSounds.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border-strong bg-surface-2 py-10 text-center text-xs text-ink-muted">
              No sounds loaded yet. Start the ABC Synth or click Rescan Sounds.
            </div>
          ) : (
            <div className="max-h-[460px] overflow-y-auto rounded-lg border border-border">
              <table className="w-full border-collapse text-xs">
                <thead className="sticky top-0 bg-surface-2">
                  <tr className="border-b border-border text-left text-[11px] font-semibold text-ink-muted">
                    <th className="px-3 py-2">Instrument</th>
                    <th className="px-3 py-2">Category</th>
                    <th className="px-3 py-2">Engine</th>
                    <th className="px-3 py-2">ID</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredSounds.slice(0, 250).map((s) => (
                    <tr key={s.id} className="border-b border-border last:border-b-0">
                      <td className="px-3 py-1.5 font-semibold text-ink">{s.name}</td>
                      <td className="px-3 py-1.5 text-ink-muted">{s.category}</td>
                      <td className="px-3 py-1.5">
                        <Badge
                          variant={s.engine === 'sfizz' ? 'info' : 'neutral'}
                          label={s.engine === 'sfizz' ? 'sfizz SFZ' : 'FluidSynth'}
                        />
                      </td>
                      <td className="px-3 py-1.5 font-mono text-[11px] text-ink-muted">{s.id}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      )}

      {tab === 'health' && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <Card className="p-4 flex flex-col gap-3">
            <div className="flex items-center justify-between">
              <strong className="text-sm">Local Tools &amp; Credentials</strong>
              <Button
                variant="ghost"
                size="sm"
                label="Refresh"
                icon={<RefreshCw size={12} />}
                onClick={() => void onRefreshHealth()}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              {toolRows.map((row) => (
                <div
                  key={row.label}
                  className="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-2/60 px-3 py-2 text-xs"
                >
                  <div className="min-w-0">
                    <div className="font-semibold text-ink">{row.label}</div>
                    <div className="text-[11px] text-ink-muted">{row.hint}</div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    {row.ok ? (
                      <Badge variant="success" icon={<CheckCircle2 size={11} />} label="OK" />
                    ) : row.authUrl ? (
                      <a
                        href={row.authUrl}
                        target="_blank"
                        rel="noreferrer"
                        className="rounded-full border border-warn/40 bg-warn-bg px-2 py-0.5 text-[11px] font-semibold text-warn no-underline"
                      >
                        Connect
                      </a>
                    ) : (
                      <Badge variant="warning" icon={<XCircle size={11} />} label="Missing" />
                    )}
                  </div>
                </div>
              ))}
            </div>
          </Card>

          <Card className="p-4 flex flex-col gap-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Cpu size={16} />
                <strong className="text-sm">Python ABC Synth Sidecar</strong>
              </div>
              <Badge
                variant={synth?.state === 'running' ? 'success' : 'neutral'}
                label={synth?.state || 'stopped'}
              />
            </div>
            <div className="grid grid-cols-2 gap-2 text-xs">
              <div className="rounded-lg border border-border bg-surface-2 p-2.5">
                <div className="text-[11px] text-ink-muted">SFZ Banks</div>
                <div className="text-lg font-bold tabular-nums">{health?.sfz_count ?? 0}</div>
              </div>
              <div className="rounded-lg border border-border bg-surface-2 p-2.5">
                <div className="text-[11px] text-ink-muted">SoundFonts</div>
                <div className="text-lg font-bold tabular-nums">{health?.soundfont_count ?? 0}</div>
              </div>
              <div className="rounded-lg border border-border bg-surface-2 p-2.5">
                <div className="text-[11px] text-ink-muted">Sample Rate</div>
                <div className="text-sm font-bold tabular-nums">{health?.sample_rate ?? 48000} Hz</div>
              </div>
              <div className="rounded-lg border border-border bg-surface-2 p-2.5">
                <div className="text-[11px] text-ink-muted">Render Workers</div>
                <div className="text-sm font-bold tabular-nums">{health?.max_render_workers ?? '—'}</div>
              </div>
            </div>
            {health?.binaries && (
              <div className="flex flex-wrap gap-1.5">
                <Badge variant={health.binaries.abc2midi ? 'success' : 'error'} label="abc2midi" />
                <Badge variant={health.binaries.sfizz_render ? 'success' : 'error'} label="sfizz_render" />
                <Badge variant={health.binaries.fluidsynth ? 'success' : 'error'} label="fluidsynth" />
                {health.transcription && (
                  <>
                    <Badge
                      variant={health.transcription.demucs_ready ? 'success' : 'warning'}
                      label="Demucs ONNX"
                    />
                    <Badge
                      variant={health.transcription.basic_pitch_ready ? 'success' : 'warning'}
                      label="Basic Pitch ONNX"
                    />
                  </>
                )}
              </div>
            )}
            <div className="flex gap-2">
              <Button
                variant="primary"
                size="sm"
                label="Start Synth"
                isLoading={busy === 'start'}
                onClick={async () => {
                  setBusy('start');
                  try {
                    await api.startSynth();
                    await onRefreshHealth();
                    onNotify('Started ABC Synthesizer sidecar.');
                  } catch (e) {
                    onNotify(e instanceof Error ? e.message : String(e), true);
                  } finally {
                    setBusy(null);
                  }
                }}
              />
              <Button
                variant="secondary"
                size="sm"
                label="Stop Synth"
                isLoading={busy === 'stop'}
                onClick={async () => {
                  setBusy('stop');
                  try {
                    await api.stopSynth();
                    await onRefreshHealth();
                  } catch (e) {
                    onNotify(e instanceof Error ? e.message : String(e), true);
                  } finally {
                    setBusy(null);
                  }
                }}
              />
            </div>
          </Card>
        </div>
      )}
    </div>
  );
});
