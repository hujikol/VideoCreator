import React, { useCallback, useEffect, useState } from 'react';
import { Disc3, Sparkles } from 'lucide-react';
import { SegmentedControl } from '../ui';
import { CreateAlbumMode } from './CreateAlbumMode';
import { CreateCoverMode } from './CreateCoverMode';
import type {
  OperationStatus,
  PresetOption,
  ProjectState,
  SavedABCScore,
  SynthStatus,
} from '../../types';

export type CreateMode = 'album' | 'cover';

export const CreateWorkspace = React.memo(function CreateWorkspace({
  initialMode = 'album',
  initialContinueSlug = '',
  ops,
  presets,
  projects,
  agyModel,
  synth,
  analysisRevision = 0,
  onNotify,
  onRefreshAll,
  onOpenInDAW,
  onOpenYouTube,
}: {
  initialMode?: CreateMode;
  initialContinueSlug?: string;
  ops: Record<string, OperationStatus>;
  presets: PresetOption[];
  projects: ProjectState[];
  agyModel: string;
  synth?: SynthStatus | null;
  analysisRevision?: number;
  onNotify: (msg: string, isErr?: boolean) => void;
  onRefreshAll: () => Promise<void>;
  onOpenInDAW: (slug: string) => void;
  onOpenYouTube: (slug: string) => void;
}) {
  const [mode, setMode] = useState<CreateMode>(initialMode);
  const [scoreHandoff, setScoreHandoff] = useState<{
    nonce: number;
    score: Partial<SavedABCScore> & { abc: string };
    albumName?: string;
    syncTarget?: { slug: string; filename: string } | null;
  } | null>(null);

  useEffect(() => {
    setMode(initialMode);
  }, [initialMode]);

  const handleOpenInCoverWorkbench = useCallback(
    (
      score: Partial<SavedABCScore> & { abc: string },
      albumName?: string,
      syncTarget?: { slug: string; filename: string } | null,
    ) => {
      setScoreHandoff({ nonce: Date.now(), score, albumName, syncTarget });
      setMode('cover');
      window.scrollTo({ top: 0 });
    },
    [],
  );

  const handleClearHandoff = useCallback(() => setScoreHandoff(null), []);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="m-0 text-lg font-bold tracking-tight">Create &amp; Synth</h2>
          <p className="m-0 text-xs text-ink-muted">
            Compose, transcribe, adjust stems &amp; mastering, then save straight into YouTube Draft.
          </p>
        </div>
        <SegmentedControl<CreateMode>
          ariaLabel="Music creation mode"
          value={mode}
          onChange={setMode}
          layoutId="create-mode-switch"
          options={[
            { id: 'album', label: 'New Album (1–100 Tracks)', icon: <Disc3 size={13} /> },
            { id: 'cover', label: 'Cover / Single Track Workbench', icon: <Sparkles size={13} /> },
          ]}
        />
      </div>

      {mode === 'album' ? (
        <CreateAlbumMode
          initialContinueSlug={initialContinueSlug}
          ops={ops}
          presets={presets}
          projects={projects}
          agyModel={agyModel}
          synth={synth}
          analysisRevision={analysisRevision}
          onNotify={onNotify}
          onRefreshAll={onRefreshAll}
          onOpenInDAW={onOpenInDAW}
          onOpenYouTube={onOpenYouTube}
          onOpenInCoverWorkbench={handleOpenInCoverWorkbench}
        />
      ) : (
        <CreateCoverMode
          ops={ops}
          presets={presets}
          projects={projects}
          synth={synth}
          handoff={scoreHandoff}
          onClearHandoff={handleClearHandoff}
          onNotify={onNotify}
          onRefreshAll={onRefreshAll}
          onOpenInDAW={onOpenInDAW}
          onOpenYouTube={onOpenYouTube}
        />
      )}
    </div>
  );
});
