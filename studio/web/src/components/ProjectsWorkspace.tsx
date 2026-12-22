import React, { useMemo, useState } from 'react';
import {
  CheckCircle2,
  Circle,
  ExternalLink,
  Music2,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Youtube,
} from 'lucide-react';
import { Badge, Button, Card, SegmentedControl, SideSheet, StatRow } from './ui';
import {
  deriveProjectStage,
  formatDurationCompact,
  projectStats,
  stageMeta,
  type ProjectStage,
} from '../utils/projectStage';
import type { ProjectState } from '../types';

type StageFilter = 'all' | ProjectStage;

export const ProjectsWorkspace = React.memo(function ProjectsWorkspace({
  projects,
  selectedSlug,
  onSelectSlug,
  onRefresh,
  onNewAlbum,
  onNewCover,
  onOpenDAW,
  onOpenYouTube,
  onContinueInCreate,
}: {
  projects: ProjectState[];
  selectedSlug: string;
  onSelectSlug: (slug: string) => void;
  onRefresh: () => Promise<void>;
  onNewAlbum: () => void;
  onNewCover: () => void;
  onOpenDAW: (slug: string) => void;
  onOpenYouTube: (slug: string) => void;
  onContinueInCreate: (slug: string) => void;
}) {
  const [filter, setFilter] = useState<StageFilter>('all');
  const [query, setQuery] = useState('');
  const [detailProject, setDetailProject] = useState<ProjectState | null>(null);
  const [refreshing, setRefreshing] = useState(false);

  const topProjects = useMemo(
    () =>
      projects
        .filter((p) => !p.parent_project_slug)
        .sort((a, b) => (b.updated_at || '').localeCompare(a.updated_at || '')),
    [projects],
  );

  const childCounts = useMemo(() => {
    const map: Record<string, number> = {};
    for (const p of projects) {
      if (p.parent_project_slug) {
        map[p.parent_project_slug] = (map[p.parent_project_slug] || 0) + 1;
      }
    }
    return map;
  }, [projects]);

  const stats = useMemo(() => projectStats(projects), [projects]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return topProjects.filter((p) => {
      if (filter !== 'all' && deriveProjectStage(p) !== filter) return false;
      if (q && !p.name.toLowerCase().includes(q) && !p.slug.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [topProjects, filter, query]);

  const upNextProject = useMemo(() => {
    const picked = topProjects.find((p) => p.slug === selectedSlug);
    if (picked) return picked;
    return topProjects.find((p) => deriveProjectStage(p) !== 'published') || topProjects[0] || null;
  }, [topProjects, selectedSlug]);

  const upNextAudioUrl = useMemo(() => {
    if (!upNextProject) return '';
    if (upNextProject.master_audio_path) {
      return `/media/${encodeURIComponent(upNextProject.slug)}/master`;
    }
    const first = upNextProject.tracks?.[0];
    if (first?.filename) {
      return `/media/${encodeURIComponent(upNextProject.slug)}/tracks/${encodeURIComponent(first.filename)}`;
    }
    return '';
  }, [upNextProject]);

  const upNextDuration = (p: ProjectState) =>
    p.master_duration > 0
      ? p.master_duration
      : (p.tracks || []).reduce((acc, t) => acc + (t.duration || 0), 0);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="m-0 text-lg font-bold tracking-tight">Projects &amp; Releases</h2>
          <p className="m-0 text-xs text-ink-muted">
            Pick an album or single to audition, mix in DAW, or finish in YouTube Draft.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            label="Refresh"
            icon={<RefreshCw size={13} />}
            isLoading={refreshing}
            onClick={() => {
              setRefreshing(true);
              void onRefresh().finally(() => setRefreshing(false));
            }}
          />
          <Button
            variant="secondary"
            size="sm"
            label="New Cover / Single"
            icon={<Sparkles size={13} />}
            onClick={onNewCover}
          />
          <Button
            variant="primary"
            size="sm"
            label="New Album"
            icon={<Plus size={13} />}
            onClick={onNewAlbum}
          />
        </div>
      </div>

      <StatRow
        items={[
          { label: 'Local Albums', value: stats.localAlbums, hint: 'Top-level project folders' },
          { label: 'Ready to Render', value: stats.readyToRender, hint: 'Mastered audio on disk' },
          { label: 'Scheduled', value: stats.scheduled, hint: 'Upcoming UTC publish' },
          { label: 'Published', value: stats.published, hint: 'Live on YouTube' },
        ]}
      />

      <div className="flex flex-wrap items-center justify-between gap-2">
        <SegmentedControl<StageFilter>
          ariaLabel="Filter projects by stage"
          value={filter}
          onChange={setFilter}
          layoutId="projects-stage-filter"
          options={[
            { id: 'all', label: 'All', badge: topProjects.length },
            { id: 'drafting', label: 'Drafting' },
            { id: 'mastered', label: 'Mastered' },
            { id: 'rendered', label: 'Rendered' },
            { id: 'scheduled', label: 'Scheduled' },
            { id: 'published', label: 'Published' },
          ]}
        />
        <div className="relative w-full sm:w-64">
          <Search
            size={13}
            className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-ink-muted"
          />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search projects..."
            className="!pl-8"
          />
        </div>
      </div>

      <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[minmax(0,1fr)_340px]">
        <Card className="overflow-hidden">
          {filtered.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
              <Music2 size={24} className="text-ink-muted" />
              <div className="text-sm font-semibold">
                {topProjects.length === 0 ? 'No projects yet' : 'No projects match this filter'}
              </div>
              <p className="m-0 max-w-sm text-xs text-ink-muted">
                Start a new multi-track album from a reference or prompt, or transcribe a YouTube song / local file into expressive MIDI &amp; ABC.
              </p>
              <div className="flex flex-wrap items-center gap-2">
                <Button variant="primary" size="sm" label="Create New Album" onClick={onNewAlbum} />
                <Button variant="secondary" size="sm" label="Cover / Single Workbench" onClick={onNewCover} />
              </div>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-xs">
                <thead>
                  <tr className="border-b border-border bg-surface-2 text-left text-[11px] font-semibold text-ink-muted">
                    <th className="px-3.5 py-2.5">Project</th>
                    <th className="px-3 py-2.5 whitespace-nowrap">Tracks / Length</th>
                    <th className="px-3 py-2.5 whitespace-nowrap">Stage</th>
                    <th className="px-3 py-2.5 whitespace-nowrap">Assets</th>
                    <th className="px-3.5 py-2.5 text-right whitespace-nowrap">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((p) => {
                    const st = deriveProjectStage(p);
                    const meta = stageMeta(st);
                    const isSel = p.slug === upNextProject?.slug;
                    const kids = childCounts[p.slug] || 0;
                    return (
                      <tr
                        key={p.slug}
                        onClick={() => {
                          onSelectSlug(p.slug);
                          setDetailProject(p);
                        }}
                        className={`cursor-pointer border-b border-border last:border-b-0 transition-colors hover:bg-surface-2/70 ${
                          isSel ? 'bg-surface-2/40' : ''
                        }`}
                      >
                        <td className="px-3.5 py-2.5">
                          <div className="flex items-center gap-2.5 min-w-0">
                            {p.thumbnail_preview ? (
                              <img
                                src={p.thumbnail_preview}
                                alt=""
                                className="h-8 w-14 shrink-0 rounded border border-border object-cover"
                              />
                            ) : (
                              <div className="flex h-8 w-14 shrink-0 items-center justify-center rounded border border-border bg-surface-2 text-ink-muted">
                                <Music2 size={13} />
                              </div>
                            )}
                            <div className="min-w-0">
                              <div className="truncate font-bold text-ink">{p.name}</div>
                              <div className="flex items-center gap-1.5 text-[11px] text-ink-muted">
                                <span className="truncate">{p.slug}</span>
                                {kids > 0 && <span>· {kids} single(s)</span>}
                              </div>
                            </div>
                          </div>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap tabular-nums">
                          <div className="font-semibold">{p.tracks?.length || 0} track(s)</div>
                          <div className="text-[11px] text-ink-muted">
                            {formatDurationCompact(upNextDuration(p))}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <Badge variant={meta.variant} label={meta.label} />
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <div className="flex items-center gap-1">
                            <Badge variant={p.thumbnail_approved ? 'success' : 'neutral'} label="Thumb" />
                            <Badge variant={p.video_ready ? 'info' : 'neutral'} label="MP4" />
                          </div>
                        </td>
                        <td
                          className="px-3.5 py-2.5 text-right whitespace-nowrap"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <div className="inline-flex items-center gap-1">
                            <Button
                              variant="ghost"
                              size="sm"
                              label="DAW"
                              onClick={() => onOpenDAW(p.slug)}
                            />
                            <Button
                              variant="secondary"
                              size="sm"
                              label="Draft"
                              icon={<Youtube size={12} />}
                              onClick={() => onOpenYouTube(p.slug)}
                            />
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Card>

        {/* Up Next Release Preview Card (Stacks Cast style) */}
        <Card className="p-4 flex flex-col gap-3 xl:sticky xl:top-16">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] font-bold uppercase tracking-wider text-ink-muted">
              Up Next
            </span>
            {upNextProject && (
              <Badge
                variant={stageMeta(deriveProjectStage(upNextProject)).variant}
                label={stageMeta(deriveProjectStage(upNextProject)).label}
              />
            )}
          </div>

          {!upNextProject ? (
            <div className="py-6 text-center text-xs text-ink-muted">
              Select or create a project to preview its audio and release readiness.
            </div>
          ) : (
            <>
              {upNextProject.thumbnail_preview ? (
                <img
                  src={upNextProject.thumbnail_preview}
                  alt={upNextProject.name}
                  className="aspect-video w-full rounded-lg border border-border object-cover"
                />
              ) : (
                <div className="flex aspect-video w-full flex-col items-center justify-center gap-1 rounded-lg border border-dashed border-border-strong bg-surface-2 text-xs text-ink-muted">
                  <Music2 size={20} />
                  <span>No cover thumbnail yet</span>
                </div>
              )}

              <div>
                <h3 className="m-0 text-sm font-bold leading-snug text-ink">
                  {upNextProject.seo?.selected_title || upNextProject.name}
                </h3>
                <p className="m-0 mt-0.5 text-xs text-ink-muted">
                  {upNextProject.tracks?.length || 0} track(s) ·{' '}
                  {formatDurationCompact(upNextDuration(upNextProject))}
                  {upNextProject.saved_abc_scores?.length
                    ? ` · ${upNextProject.saved_abc_scores.length} saved ABC`
                    : ''}
                </p>
              </div>

              {upNextAudioUrl && (
                <audio controls preload="none" src={upNextAudioUrl} className="w-full h-9" />
              )}

              <div className="flex flex-col gap-1.5 rounded-lg border border-border bg-surface-2 p-2.5 text-xs">
                {[
                  { ok: Boolean(upNextProject.master_audio_path), label: 'Mastered audio' },
                  { ok: Boolean(upNextProject.thumbnail_approved), label: 'Thumbnail approved' },
                  { ok: Boolean(upNextProject.seo?.selected_title), label: 'Title & SEO ready' },
                  { ok: Boolean(upNextProject.video_ready), label: '1080p MP4 rendered' },
                ].map((item) => (
                  <div key={item.label} className="flex items-center gap-2">
                    {item.ok ? (
                      <CheckCircle2 size={13} className="shrink-0 text-ok" />
                    ) : (
                      <Circle size={13} className="shrink-0 text-ink-muted" />
                    )}
                    <span className={item.ok ? 'text-ink font-medium' : 'text-ink-muted'}>
                      {item.label}
                    </span>
                  </div>
                ))}
              </div>

              <div className="flex flex-col gap-1.5">
                <Button
                  variant="primary"
                  label="Open in YouTube Draft"
                  icon={<Youtube size={14} />}
                  className="w-full"
                  onClick={() => onOpenYouTube(upNextProject.slug)}
                />
                <div className="grid grid-cols-2 gap-1.5">
                  <Button
                    variant="secondary"
                    size="sm"
                    label="Studio DAW"
                    icon={<SlidersHorizontal size={12} />}
                    onClick={() => onOpenDAW(upNextProject.slug)}
                  />
                  {upNextProject.youtube_url ? (
                    <a
                      href={upNextProject.youtube_url}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex h-7 items-center justify-center gap-1 rounded-md border border-border-strong bg-surface-2 px-2 text-xs font-semibold text-ink no-underline hover:bg-surface-3"
                    >
                      <ExternalLink size={12} />
                      <span>YouTube</span>
                    </a>
                  ) : (
                    <Button
                      variant="ghost"
                      size="sm"
                      label="Inspect"
                      onClick={() => setDetailProject(upNextProject)}
                    />
                  )}
                </div>
              </div>
            </>
          )}
        </Card>
      </div>

      {/* Project Detail Side Sheet (Stacks Campaigns style) */}
      <SideSheet
        open={Boolean(detailProject)}
        onClose={() => setDetailProject(null)}
        title={detailProject?.name || 'Project Details'}
        subtitle={detailProject ? `outputs/${detailProject.slug}` : undefined}
        footer={
          detailProject && (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Button
                variant="ghost"
                size="sm"
                label="Continue in Create"
                icon={<Music2 size={13} />}
                onClick={() => {
                  const slug = detailProject.slug;
                  setDetailProject(null);
                  onContinueInCreate(slug);
                }}
              />
              <div className="flex items-center gap-2">
                <Button
                  variant="secondary"
                  size="sm"
                  label="Open in DAW"
                  icon={<SlidersHorizontal size={13} />}
                  onClick={() => {
                    const slug = detailProject.slug;
                    setDetailProject(null);
                    onOpenDAW(slug);
                  }}
                />
                <Button
                  variant="primary"
                  size="sm"
                  label="YouTube Draft →"
                  icon={<Youtube size={13} />}
                  onClick={() => {
                    const slug = detailProject.slug;
                    setDetailProject(null);
                    onOpenYouTube(slug);
                  }}
                />
              </div>
            </div>
          )
        }
      >
        {detailProject && (
          <div className="flex flex-col gap-4">
            {detailProject.thumbnail_preview && (
              <img
                src={detailProject.thumbnail_preview}
                alt={detailProject.name}
                className="aspect-video w-full rounded-lg border border-border object-cover"
              />
            )}

            <div className="flex flex-wrap items-center gap-2">
              <Badge
                variant={stageMeta(deriveProjectStage(detailProject)).variant}
                label={stageMeta(deriveProjectStage(detailProject)).label}
              />
              <Badge variant="neutral" label={`${detailProject.tracks?.length || 0} tracks`} />
              <Badge
                variant="neutral"
                label={`${detailProject.saved_abc_scores?.length || 0} saved ABC`}
              />
              {detailProject.video_size_mb ? (
                <Badge variant="info" label={`${detailProject.video_size_mb.toFixed(1)} MB MP4`} />
              ) : null}
            </div>

            {detailProject.seo?.selected_title && (
              <div className="rounded-lg border border-border bg-surface-2 p-3">
                <div className="text-[11px] font-semibold text-ink-muted">YouTube Title</div>
                <div className="mt-0.5 text-sm font-bold">{detailProject.seo.selected_title}</div>
              </div>
            )}

            <div className="flex flex-col gap-1.5">
              <div className="text-xs font-bold text-ink">
                Tracklist ({detailProject.tracks?.length || 0})
              </div>
              {(detailProject.tracks || []).length === 0 ? (
                <div className="rounded-lg border border-border bg-surface-2 p-3 text-xs text-ink-muted">
                  No audio tracks yet.
                </div>
              ) : (
                <div className="flex flex-col gap-1.5">
                  {detailProject.tracks.map((tr) => (
                    <div
                      key={tr.filename}
                      className="flex flex-col gap-1.5 rounded-lg border border-border bg-surface-2 p-2.5 text-xs"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-semibold truncate">
                          {tr.index}. {tr.clean_title}
                        </span>
                        <span className="shrink-0 text-[11px] text-ink-muted tabular-nums">
                          {formatDurationCompact(tr.duration)}
                        </span>
                      </div>
                      <audio
                        controls
                        preload="none"
                        src={`/media/${encodeURIComponent(detailProject.slug)}/tracks/${encodeURIComponent(tr.filename)}`}
                        className="w-full h-8"
                      />
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </SideSheet>
    </div>
  );
});
