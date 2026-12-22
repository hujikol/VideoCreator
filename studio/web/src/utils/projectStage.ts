import type { ProjectState } from '../types';

export type ProjectStage = 'drafting' | 'mastered' | 'rendered' | 'scheduled' | 'published';

export const STAGE_ORDER: ProjectStage[] = [
  'drafting',
  'mastered',
  'rendered',
  'scheduled',
  'published',
];

export function deriveProjectStage(p: ProjectState, nowMs = Date.now()): ProjectStage {
  if (p.youtube_video_id) {
    const raw = (p.publish_config?.schedule_at || '').trim();
    if (raw) {
      const ms = Date.parse(raw);
      if (!Number.isNaN(ms) && ms > nowMs) return 'scheduled';
    }
    return 'published';
  }
  if (p.video_ready || p.video_path) return 'rendered';
  if (p.master_audio_path) return 'mastered';
  return 'drafting';
}

export function stageIndex(stage: ProjectStage): number {
  return STAGE_ORDER.indexOf(stage);
}

export function stageMeta(stage: ProjectStage): {
  label: string;
  variant: 'neutral' | 'info' | 'success' | 'warning' | 'error';
} {
  switch (stage) {
    case 'published':
      return { label: 'Published', variant: 'success' };
    case 'scheduled':
      return { label: 'Scheduled', variant: 'info' };
    case 'rendered':
      return { label: 'Rendered MP4', variant: 'info' };
    case 'mastered':
      return { label: 'Mastered', variant: 'warning' };
    default:
      return { label: 'Drafting', variant: 'neutral' };
  }
}

export function formatDurationCompact(sec?: number): string {
  const s = Math.max(0, Math.round(sec || 0));
  if (s === 0) return '—';
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const rem = s % 60;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}:${String(rem).padStart(2, '0')}`;
  return `${rem}s`;
}

export function projectStats(projects: ProjectState[], nowMs = Date.now()) {
  const top = projects.filter((p) => !p.parent_project_slug);
  let readyToRender = 0;
  let scheduled = 0;
  let published = 0;
  for (const p of top) {
    const st = deriveProjectStage(p, nowMs);
    if (st === 'mastered') readyToRender++;
    else if (st === 'scheduled') scheduled++;
    else if (st === 'published') published++;
  }
  return {
    localAlbums: top.length,
    readyToRender,
    scheduled,
    published,
  };
}
