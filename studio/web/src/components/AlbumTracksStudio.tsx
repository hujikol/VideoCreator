import React, { useEffect, useRef, useState } from 'react';
import {
  Calendar,
  Clock,
  ExternalLink,
  Image as ImageIcon,
  ListMusic,
  RefreshCw,
  Save,
  Sparkles,
  Upload,
} from 'lucide-react';
import {
  api,
  buildStructuredArtPromptTemplate,
  formatLocalFromUTC,
  fromUTCDateTimeInput,
  toUTCDateTimeInput,
  YT_DESC_MAX,
  YT_TITLE_MAX,
} from '../api';
import {
  findScheduleConflicts,
  nextScheduleTimeRange,
  SCHEDULE_TIME_RANGE_OPTIONS,
} from './ChannelSchedulePanel';
import { Badge, Button } from './ui';
import type { ChannelScheduleOverview, ProjectState, ScheduleTimeRange, Track } from '../types';

export interface TrackDraftOverride {
  thumbnail_prompt?: string;
  title?: string;
  description?: string;
}

interface TrackLocalDraft {
  thumbPrompt: string;
  title: string;
  description: string;
  dirty: boolean;
}

function matchChildTrack(
  tr: Track,
  children: ProjectState[],
  overrides: Record<string, ProjectState>,
): ProjectState | null {
  if (overrides[tr.filename]) return overrides[tr.filename];
  const trBase = tr.filename.toLowerCase();
  const trPath = (tr.path || '').toLowerCase();
  const trTitle = (tr.clean_title || '').trim().toLowerCase();
  for (const c of children) {
    const src = (c.source_track_path || '').toLowerCase();
    if (trPath && src === trPath) return c;
    if (src && (src.endsWith('/' + trBase) || src.endsWith('\\' + trBase))) return c;
    if (c.tracks?.[0]?.filename?.toLowerCase() === trBase) return c;
    if (trTitle && c.name.trim().toLowerCase() === trTitle) return c;
  }
  return null;
}

export const AlbumTracksStudio = React.memo(function AlbumTracksStudio({
  album,
  childTracks,
  selectedTrackFiles,
  onChangeSelectedTrackFiles,
  trackScheduleUTC,
  onChangeTrackScheduleUTC,
  singleThumbMode,
  onChangeSingleThumbMode,
  suggestIntervalHours,
  onChangeSuggestIntervalHours,
  thumbApproved,
  defaultThumbPrompt,
  thumbnailPresetId,
  seoPresetId,
  artworkSearchMode,
  videoImageMode,
  brandName,
  showSpectrum,
  masteringPolish,
  playlistId,
  privacyStatus,
  aiDisclosure,
  saveToDrivePub,
  batchBusy,
  batchRunning,
  scheduleTimeRange = 'auto',
  onChangeScheduleTimeRange,
  channelSchedule = null,
  onSuggestTimes,
  onBatchAction,
  onOpenTrack,
  onClose,
  onReloadProjects,
  onNotify,
}: {
  album: ProjectState;
  childTracks: ProjectState[];
  selectedTrackFiles: string[];
  onChangeSelectedTrackFiles: (next: string[]) => void;
  trackScheduleUTC: Record<string, string>;
  onChangeTrackScheduleUTC: (next: Record<string, string>) => void;
  singleThumbMode: 'individual' | 'shared';
  onChangeSingleThumbMode: (next: 'individual' | 'shared') => void;
  suggestIntervalHours: number;
  onChangeSuggestIntervalHours: (next: number) => void;
  thumbApproved: boolean;
  defaultThumbPrompt: string;
  thumbnailPresetId: string;
  seoPresetId: string;
  artworkSearchMode: string;
  videoImageMode: string;
  brandName: string;
  showSpectrum: boolean;
  masteringPolish: boolean;
  playlistId: string;
  privacyStatus: string;
  aiDisclosure: boolean;
  saveToDrivePub: boolean;
  batchBusy: string | null;
  batchRunning: boolean;
  scheduleTimeRange?: ScheduleTimeRange;
  onChangeScheduleTimeRange?: (next: ScheduleTimeRange) => void;
  channelSchedule?: ChannelScheduleOverview | null;
  onSuggestTimes: (rangeOverride?: ScheduleTimeRange) => void;
  onBatchAction: (
    action: 'open' | 'prepare_only' | 'schedule_queue',
    perTrackOverrides: Record<string, TrackDraftOverride>,
  ) => void;
  onOpenTrack: (slug: string) => void;
  onClose: () => void;
  onReloadProjects: () => Promise<void>;
  onNotify: (msg: string, isErr?: boolean) => void;
}) {
  const [drafts, setDrafts] = useState<Record<string, TrackLocalDraft>>({});
  const [localChildOverrides, setLocalChildOverrides] = useState<Record<string, ProjectState>>({});
  const [trackBusy, setTrackBusy] = useState<Record<string, string>>({});
  const [imgBust, setImgBust] = useState<Record<string, number>>({});
  const trackTitleSeedRef = useRef<Record<string, number>>({});
  const trackSeenTitlesRef = useRef<Record<string, string[]>>({});

  useEffect(() => {
    setDrafts((prev) => {
      let changed = false;
      const next = { ...prev };
      for (const tr of album.tracks || []) {
        const child = matchChildTrack(tr, childTracks, localChildOverrides);
        const existing = prev[tr.filename];
        if (existing?.dirty) continue;
        const nextPrompt = child?.seo?.thumbnail_layout?.prompt || '';
        const nextTitle = child?.seo?.selected_title || '';
        const nextDesc = child?.seo?.description || '';
        if (
          !existing ||
          existing.thumbPrompt !== nextPrompt ||
          existing.title !== nextTitle ||
          existing.description !== nextDesc
        ) {
          next[tr.filename] = {
            thumbPrompt: nextPrompt,
            title: nextTitle,
            description: nextDesc,
            dirty: false,
          };
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [album.slug, album.tracks, childTracks, localChildOverrides]);

  useEffect(() => {
    setLocalChildOverrides((prev) => {
      const keys = Object.keys(prev);
      if (keys.length === 0) return prev;
      let changed = false;
      const next = { ...prev };
      for (const fn of keys) {
        const ov = prev[fn];
        const fromList = childTracks.find((c) => c.slug === ov.slug);
        if (fromList && fromList.updated_at >= ov.updated_at) {
          delete next[fn];
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [childTracks]);

  const setTrackDraftField = (
    filename: string,
    patch: Partial<Omit<TrackLocalDraft, 'dirty'>>,
  ) => {
    setDrafts((prev) => {
      const cur = prev[filename] || {
        thumbPrompt: '',
        title: '',
        description: '',
        dirty: false,
      };
      return { ...prev, [filename]: { ...cur, ...patch, dirty: true } };
    });
  };

  const withTrackBusy = async (filename: string, key: string, fn: () => Promise<void>) => {
    setTrackBusy((prev) => ({ ...prev, [filename]: key }));
    try {
      await fn();
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setTrackBusy((prev) => {
        const next = { ...prev };
        delete next[filename];
        return next;
      });
    }
  };

  const ensureChildTrack = async (tr: Track): Promise<ProjectState> => {
    const existing = matchChildTrack(tr, childTracks, localChildOverrides);
    if (existing) return existing;
    const draft = drafts[tr.filename];
    const res = await api.batchSingleTracks(album.slug, {
      action: 'ensure',
      tracks: [
        {
          filename: tr.filename,
          publish_at: fromUTCDateTimeInput(trackScheduleUTC[tr.filename] || '') || undefined,
          thumbnail_prompt: draft?.thumbPrompt.trim() || undefined,
          title: draft?.title.trim() || undefined,
          description: draft?.description.trim() || undefined,
        },
      ],
      thumbnail_mode: singleThumbMode,
      seo_preset_id: seoPresetId || undefined,
      thumbnail_preset_id: thumbnailPresetId || undefined,
      thumbnail_prompt: draft?.thumbPrompt.trim() || defaultThumbPrompt || undefined,
      artwork_search_mode: artworkSearchMode || undefined,
      video_image_mode: videoImageMode,
      show_spectrum: showSpectrum,
      mastering_polish: masteringPolish,
      channel_brand_name: brandName,
      playlist_id: playlistId || undefined,
      privacy_status: privacyStatus,
      ai_disclosure: aiDisclosure,
      save_to_drive: saveToDrivePub,
    });
    if (!res.project) {
      throw new Error(`Failed to initialize track "${tr.clean_title}"`);
    }
    setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: res.project! }));
    void onReloadProjects();
    return res.project;
  };

  const buildOverridesMap = (): Record<string, TrackDraftOverride> => {
    const out: Record<string, TrackDraftOverride> = {};
    for (const tr of album.tracks || []) {
      const d = drafts[tr.filename];
      if (!d) continue;
      const item: TrackDraftOverride = {};
      if (d.thumbPrompt.trim()) item.thumbnail_prompt = d.thumbPrompt.trim();
      if (d.title.trim()) item.title = d.title.trim();
      if (d.description.trim()) item.description = d.description.trim();
      if (item.thumbnail_prompt || item.title || item.description) out[tr.filename] = item;
    }
    return out;
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <ListMusic size={15} />
          <strong className="text-xs font-bold">
            Individual Tracks under &ldquo;{album.name}&rdquo; (1x Length)
          </strong>
          <Badge variant="neutral" label={`outputs/${album.slug}/tracks/`} />
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            variant="ghost"
            size="sm"
            label="Select All"
            onClick={() => onChangeSelectedTrackFiles((album.tracks || []).map((t) => t.filename))}
          />
          <Button
            variant="ghost"
            size="sm"
            label="Clear"
            onClick={() => onChangeSelectedTrackFiles([])}
          />
          <Button variant="ghost" size="sm" label="Close" onClick={onClose} />
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <fieldset className="rounded-lg border border-border bg-surface-2 p-3">
          <legend className="px-1 text-xs font-semibold text-ink">
            Thumbnail Strategy Across Selected Tracks
          </legend>
          <div className="flex flex-wrap items-center gap-4 text-xs">
            <label className="inline-flex cursor-pointer items-center gap-1.5">
              <input
                id="album-single-thumb-individual"
                type="radio"
                name="album-single-thumb-mode"
                value="individual"
                checked={singleThumbMode === 'individual'}
                onChange={() => onChangeSingleThumbMode('individual')}
              />
              <span>Individual Artwork &amp; Prompt per Track</span>
            </label>
            <label className="inline-flex cursor-pointer items-center gap-1.5">
              <input
                id="album-single-thumb-shared"
                type="radio"
                name="album-single-thumb-mode"
                value="shared"
                checked={singleThumbMode === 'shared'}
                onChange={() => onChangeSingleThumbMode('shared')}
              />
              <span>
                Share 1 Thumbnail ({thumbApproved ? 'reusing Album cover' : 'from Track #1'})
              </span>
            </label>
          </div>
        </fieldset>

        <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <Clock size={13} className="text-ink-muted" />
            <label htmlFor="album-single-stagger" className="text-xs font-semibold">
              UTC Stagger:
            </label>
            <select
              id="album-single-stagger"
              value={suggestIntervalHours}
              onChange={(e) => onChangeSuggestIntervalHours(Number(e.target.value))}
              className="!w-32"
            >
              <option value={12}>Every 12h</option>
              <option value={24}>Every 24h</option>
              <option value={48}>Every 48h</option>
              <option value={72}>Every 72h</option>
            </select>
            {onChangeScheduleTimeRange && (
              <select
                aria-label="Track Time Range"
                value={scheduleTimeRange}
                onChange={(e) => onChangeScheduleTimeRange(e.target.value as ScheduleTimeRange)}
                className="!w-44 text-xs"
              >
                {SCHEDULE_TIME_RANGE_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </select>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {onChangeScheduleTimeRange && (
              <Button
                variant="ghost"
                size="sm"
                label="Another Range"
                icon={<RefreshCw size={12} />}
                isDisabled={selectedTrackFiles.length === 0 || batchBusy === 'suggest_album_utc'}
                onClick={() => {
                  const nextRange = nextScheduleTimeRange(scheduleTimeRange);
                  onChangeScheduleTimeRange(nextRange);
                  onSuggestTimes(nextRange);
                }}
              />
            )}
            <Button
              variant="secondary"
              size="sm"
              label="Suggest Upload Times (UTC)"
              icon={<Clock size={12} />}
              isLoading={batchBusy === 'suggest_album_utc'}
              isDisabled={selectedTrackFiles.length === 0}
              onClick={() => onSuggestTimes()}
            />
          </div>
        </div>
      </div>

      <div className="flex flex-col gap-3">
        {(album.tracks || []).map((tr) => {
          const child = matchChildTrack(tr, childTracks, localChildOverrides);
          const draft = drafts[tr.filename] || {
            thumbPrompt: child?.seo?.thumbnail_layout?.prompt || '',
            title: child?.seo?.selected_title || '',
            description: child?.seo?.description || '',
            dirty: false,
          };
          const checked = selectedTrackFiles.includes(tr.filename);
          const utcVal =
            trackScheduleUTC[tr.filename] || toUTCDateTimeInput(child?.publish_config?.schedule_at) || '';
          const durMin = Math.floor((tr.duration || 0) / 60);
          const durSec = String(Math.round((tr.duration || 0) % 60)).padStart(2, '0');
          const checkId = `alb-tr-${tr.index}`;
          const busyKey = trackBusy[tr.filename];
          const bust = imgBust[tr.filename] || 0;

          const selectedCand =
            child?.candidates?.find((c) => c.id === child.selected_image_id) ||
            child?.candidates?.[0] ||
            null;
          const previewSrc = child?.thumbnail_preview
            ? `${child.thumbnail_preview}${bust ? `${child.thumbnail_preview.includes('?') ? '&' : '?'}b=${bust}` : ''}`
            : selectedCand?.preview_url
              ? `${selectedCand.preview_url}${bust ? `${selectedCand.preview_url.includes('?') ? '&' : '?'}b=${bust}` : ''}`
              : '';
          const childThumbPreset =
            child?.thumbnail_preset_id || child?.publish_config?.thumbnail_preset_id || thumbnailPresetId;
          const childSeoPreset =
            child?.seo_preset_id || child?.publish_config?.seo_preset_id || seoPresetId;
          const childSearchMode = child?.publish_config?.artwork_search_mode || artworkSearchMode;
          const rowConflicts = utcVal ? findScheduleConflicts(utcVal, channelSchedule) : [];

          return (
            <div
              key={tr.filename}
              className={`flex flex-col gap-2.5 rounded-lg bg-surface p-3 ${
                checked ? 'border-[1.5px] border-accent' : 'border border-border'
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    id={checkId}
                    type="checkbox"
                    checked={checked}
                    onChange={(e) =>
                      onChangeSelectedTrackFiles(
                        e.target.checked
                          ? Array.from(new Set([...selectedTrackFiles, tr.filename]))
                          : selectedTrackFiles.filter((f) => f !== tr.filename),
                      )
                    }
                  />
                  <label htmlFor={checkId} className="cursor-pointer text-[13px] font-bold">
                    {tr.index}. {tr.clean_title}
                  </label>
                  <span className="text-[11.5px] text-ink-muted tabular-nums">
                    {tr.duration > 0 ? `${durMin}:${durSec}` : '—'}
                  </span>
                  <Badge
                    variant={
                      child?.youtube_url ? 'success' : child?.thumbnail_approved ? 'info' : 'neutral'
                    }
                    label={child ? child.status : 'not prepared'}
                  />
                  {childThumbPreset && <Badge variant="neutral" label={`Preset: ${childThumbPreset}`} />}
                  {draft.dirty && <Badge variant="warning" label="Unsaved" />}
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  label="Open Full Editor"
                  icon={<ExternalLink size={12} />}
                  isLoading={busyKey === 'open'}
                  onClick={() =>
                    void withTrackBusy(tr.filename, 'open', async () => {
                      const ensured = await ensureChildTrack(tr);
                      onOpenTrack(ensured.slug);
                    })
                  }
                />
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-[260px_minmax(0,1fr)]">
                <div className="flex flex-col gap-2">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11.5px] font-semibold text-ink-muted">Track Visual</span>
                    <Badge
                      variant={child?.thumbnail_approved ? 'success' : 'neutral'}
                      label={
                        child?.thumbnail_preview
                          ? 'Dynamic Thumb'
                          : selectedCand
                            ? 'Base Art'
                            : 'None'
                      }
                    />
                  </div>
                  {previewSrc ? (
                    <img
                      src={previewSrc}
                      alt={`${tr.clean_title} artwork`}
                      className="block aspect-video w-full rounded-md border border-border object-cover"
                    />
                  ) : (
                    <div className="flex aspect-video w-full flex-col items-center justify-center gap-1 rounded-md border border-dashed border-border-strong bg-surface-2 p-2 text-center text-[11.5px] text-ink-muted">
                      <ImageIcon size={18} />
                      <span>Use Fresh Art, Upload, or Prepare</span>
                    </div>
                  )}

                  {child?.candidates && child.candidates.length > 1 && (
                    <div className="flex flex-wrap gap-1.5">
                      {child.candidates.map((cand) => {
                        const isSel = cand.id === child.selected_image_id;
                        return (
                          <button
                            key={cand.id}
                            type="button"
                            disabled={Boolean(busyKey)}
                            onClick={() =>
                              void withTrackBusy(tr.filename, 'sel_img', async () => {
                                const updated = await api.selectProjectImage(child.slug, cand.id, {
                                  target: 'thumbnail',
                                });
                                setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: updated }));
                                setImgBust((prev) => ({ ...prev, [tr.filename]: Date.now() }));
                              })
                            }
                            className={`cursor-pointer rounded p-0.5 leading-none bg-transparent ${
                              isSel ? 'border-2 border-accent' : 'border border-border'
                            }`}
                          >
                            <img
                              src={cand.preview_url}
                              alt={cand.reason || 'Candidate'}
                              className="block aspect-video w-14 rounded-sm object-cover"
                            />
                          </button>
                        );
                      })}
                    </div>
                  )}

                  <div className="flex flex-wrap items-center gap-1.5">
                    <Button
                      variant="secondary"
                      size="sm"
                      label="Fresh Art"
                      icon={<RefreshCw size={11} />}
                      isLoading={busyKey === 'art'}
                      isDisabled={Boolean(busyKey && busyKey !== 'art')}
                      onClick={() =>
                        void withTrackBusy(tr.filename, 'art', async () => {
                          const ensured = await ensureChildTrack(tr);
                          const updated = await api.regenerateProject(ensured.slug, {
                            section: 'images',
                            thumbnail_preset_id: childThumbPreset || '__default__',
                            artwork_search_mode: childSearchMode || undefined,
                          });
                          setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: updated }));
                          setImgBust((prev) => ({ ...prev, [tr.filename]: Date.now() }));
                          void onReloadProjects();
                          onNotify(`Refreshed artwork candidates for "${tr.clean_title}".`);
                        })
                      }
                    />
                    <label className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-border-strong bg-surface-2 px-2.5 text-xs font-semibold hover:bg-surface-3">
                      <Upload size={11} />
                      <span>{busyKey === 'upload' ? 'Uploading...' : 'Upload'}</span>
                      <input
                        type="file"
                        accept="image/*"
                        className="sr-only"
                        onChange={(e) => {
                          const f = e.target.files?.[0];
                          e.target.value = '';
                          if (!f) return;
                          void withTrackBusy(tr.filename, 'upload', async () => {
                            const ensured = await ensureChildTrack(tr);
                            const updated = await api.uploadProjectImage(ensured.slug, f, 'thumbnail');
                            setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: updated }));
                            setImgBust((prev) => ({ ...prev, [tr.filename]: Date.now() }));
                            void onReloadProjects();
                            onNotify(`Uploaded custom artwork for "${tr.clean_title}".`);
                          });
                        }}
                      />
                    </label>
                    <Button
                      variant="secondary"
                      size="sm"
                      label="Render Thumb"
                      icon={<Sparkles size={11} />}
                      isLoading={busyKey === 'thumb'}
                      isDisabled={Boolean(busyKey && busyKey !== 'thumb') || !selectedCand}
                      onClick={() =>
                        void withTrackBusy(tr.filename, 'thumb', async () => {
                          const ensured = await ensureChildTrack(tr);
                          const canInheritAlbumPrompt =
                            !childThumbPreset || childThumbPreset === thumbnailPresetId;
                          const updated = await api.thumbnailPreview(ensured.slug, {
                            headline:
                              ensured.seo?.thumbnail_headline ||
                              draft.title.trim() ||
                              tr.clean_title,
                            subtitle:
                              ensured.seo?.thumbnail_subtitle || 'Original Instrumental Single',
                            prompt:
                              draft.thumbPrompt.trim() ||
                              (canInheritAlbumPrompt ? defaultThumbPrompt || undefined : undefined),
                            thumbnail_preset_id: childThumbPreset || '__default__',
                          });
                          setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: updated }));
                          setImgBust((prev) => ({ ...prev, [tr.filename]: Date.now() }));
                          void onReloadProjects();
                          onNotify(`Rendered Dynamic AI thumbnail for "${tr.clean_title}".`);
                        })
                      }
                    />
                  </div>
                </div>

                <div className="flex flex-col gap-2">
                  <div className="flex flex-col gap-1">
                    <div className="flex items-center justify-between gap-2">
                      <label htmlFor={`tr-prompt-${tr.index}`} className="text-[11.5px] font-semibold text-ink-muted">
                        Thumbnail Art-Direction Prompt
                      </label>
                      <button
                        type="button"
                        onClick={() =>
                          setTrackDraftField(tr.filename, {
                            thumbPrompt: buildStructuredArtPromptTemplate({
                              headline: draft.title.trim() || tr.clean_title,
                              subtitle: 'Original Instrumental Single',
                              brand: brandName,
                            }),
                          })
                        }
                        className="cursor-pointer border-0 bg-transparent p-0 text-[11px] font-semibold text-info hover:underline"
                      >
                        Template
                      </button>
                    </div>
                    <textarea
                      id={`tr-prompt-${tr.index}`}
                      rows={3}
                      value={draft.thumbPrompt}
                      onChange={(e) => setTrackDraftField(tr.filename, { thumbPrompt: e.target.value })}
                      className="font-mono text-[11.5px] leading-snug"
                      placeholder={
                        defaultThumbPrompt
                          ? `Inherits preset prompt: ${defaultThumbPrompt.slice(0, 90)}...`
                          : 'Click Template or draft a structured layout prompt...'
                      }
                    />
                  </div>

                  <label className="flex flex-col gap-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11.5px] font-semibold text-ink-muted">YouTube Title</span>
                      <span className="text-[11px] text-ink-muted tabular-nums">
                        {draft.title.length} / {YT_TITLE_MAX}
                      </span>
                    </div>
                    <input
                      type="text"
                      maxLength={YT_TITLE_MAX}
                      value={draft.title}
                      onChange={(e) => setTrackDraftField(tr.filename, { title: e.target.value })}
                      placeholder={`${tr.clean_title} (auto-generated on Prepare)`}
                    />
                    {child?.seo?.title_options && child.seo.title_options.length > 0 && (
                      <div className="mt-1 flex flex-wrap gap-1">
                        {child.seo.title_options.map((opt, idx) => {
                          const active = draft.title === opt;
                          return (
                            <button
                              key={`${idx}-${opt}`}
                              type="button"
                              onClick={() => setTrackDraftField(tr.filename, { title: opt })}
                              className={`inline-flex cursor-pointer items-center gap-1 rounded border px-1.5 py-0.5 text-left text-[11px] ${
                                active
                                  ? 'border-accent bg-accent-subtle font-semibold'
                                  : 'border-border bg-surface-2 hover:bg-surface-3'
                              }`}
                            >
                              <span className="font-bold text-ink-muted">{idx + 1}</span>
                              <span>{opt}</span>
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </label>

                  <label className="flex flex-col gap-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11.5px] font-semibold text-ink-muted">YouTube Description</span>
                      <span className="text-[11px] text-ink-muted tabular-nums">
                        {draft.description.length} / {YT_DESC_MAX}
                      </span>
                    </div>
                    <textarea
                      rows={2}
                      value={draft.description}
                      onChange={(e) => setTrackDraftField(tr.filename, { description: e.target.value })}
                      placeholder="Track-specific YouTube description..."
                    />
                  </label>

                  <div className="flex flex-wrap items-end justify-between gap-2">
                    <label className="flex flex-1 min-w-[210px] flex-col gap-1">
                      <span className="text-[11.5px] font-semibold text-ink-muted">
                        Schedule Release (UTC)
                      </span>
                      <input
                        type="datetime-local"
                        aria-label={`UTC schedule for ${tr.clean_title}`}
                        value={utcVal}
                        onChange={(e) =>
                          onChangeTrackScheduleUTC({
                            ...trackScheduleUTC,
                            [tr.filename]: e.target.value,
                          })
                        }
                      />
                      {utcVal && (
                        <span className="text-[11px] text-ink-muted">
                          Local: {formatLocalFromUTC(utcVal)}
                        </span>
                      )}
                      {rowConflicts.length > 0 && (
                        <span className="text-[11px] font-semibold text-err">
                          Conflict (&lt;3h):{' '}
                          {rowConflicts.map((c) => `${c.title} (${c.utc_label})`).join(', ')}
                        </span>
                      )}
                    </label>

                    <div className="flex flex-wrap items-center gap-1.5">
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Prepare"
                        icon={<Sparkles size={11} />}
                        isLoading={busyKey === 'prep'}
                        isDisabled={Boolean(busyKey && busyKey !== 'prep')}
                        onClick={() =>
                          void withTrackBusy(tr.filename, 'prep', async () => {
                            const canInheritAlbumPrompt =
                              !childThumbPreset || childThumbPreset === thumbnailPresetId;
                            await api.batchSingleTracks(album.slug, {
                              action: 'prepare_only',
                              tracks: [
                                {
                                  filename: tr.filename,
                                  publish_at: fromUTCDateTimeInput(utcVal) || undefined,
                                  thumbnail_prompt: draft.thumbPrompt.trim() || undefined,
                                  title: draft.title.trim() || undefined,
                                  description: draft.description.trim() || undefined,
                                },
                              ],
                              thumbnail_mode: singleThumbMode,
                              seo_preset_id: childSeoPreset || '__default__',
                              thumbnail_preset_id: childThumbPreset || '__default__',
                              thumbnail_prompt:
                                draft.thumbPrompt.trim() ||
                                (canInheritAlbumPrompt ? defaultThumbPrompt || undefined : undefined),
                              artwork_search_mode: childSearchMode || undefined,
                              video_image_mode: videoImageMode,
                              show_spectrum: showSpectrum,
                              mastering_polish: masteringPolish,
                              channel_brand_name: brandName,
                              playlist_id: playlistId || undefined,
                              privacy_status: privacyStatus,
                              ai_disclosure: aiDisclosure,
                              save_to_drive: saveToDrivePub,
                            });
                            onNotify(`Started preparing draft for "${tr.clean_title}".`);
                          })
                        }
                      />
                      <Button
                        variant="ghost"
                        size="sm"
                        label="Regen SEO"
                        icon={<RefreshCw size={11} />}
                        isLoading={busyKey === 'seo'}
                        isDisabled={Boolean(busyKey && busyKey !== 'seo')}
                        onClick={() =>
                          void withTrackBusy(tr.filename, 'seo', async () => {
                            const ensured = await ensureChildTrack(tr);
                            const prevSeen = trackSeenTitlesRef.current[tr.filename] || [];
                            const seenMap = new Set(prevSeen.map((s) => s.trim().toLowerCase()));
                            const mergedSeen = [...prevSeen];
                            for (const t of [...(child?.seo?.title_options || []), draft.title]) {
                              const clean = (t || '').trim();
                              if (clean && !seenMap.has(clean.toLowerCase())) {
                                seenMap.add(clean.toLowerCase());
                                mergedSeen.push(clean);
                              }
                            }
                            trackSeenTitlesRef.current[tr.filename] = mergedSeen.slice(-25);
                            const nextSeed = (trackTitleSeedRef.current[tr.filename] || 0) + 1;
                            trackTitleSeedRef.current[tr.filename] = nextSeed;

                            const afterTitles = await api.regenerateProject(ensured.slug, {
                              section: 'titles',
                              seo_preset_id: childSeoPreset || '__default__',
                              thumbnail_preset_id: childThumbPreset || '__default__',
                              avoid_titles: trackSeenTitlesRef.current[tr.filename],
                              thumbnail_headline: ensured.seo?.thumbnail_headline || undefined,
                              thumbnail_subtitle: ensured.seo?.thumbnail_subtitle || undefined,
                              thumbnail_prompt: draft.thumbPrompt.trim() || undefined,
                              variation_seed: nextSeed,
                            });
                            const updated = await api.regenerateProject(ensured.slug, {
                              section: 'description',
                              seo_preset_id: childSeoPreset || '__default__',
                              selected_title: afterTitles.seo?.selected_title || undefined,
                            });
                            setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: updated }));
                            setDrafts((prev) => ({
                              ...prev,
                              [tr.filename]: {
                                thumbPrompt:
                                  prev[tr.filename]?.thumbPrompt ??
                                  updated.seo?.thumbnail_layout?.prompt ??
                                  '',
                                title: updated.seo?.selected_title || '',
                                description: updated.seo?.description || '',
                                dirty: false,
                              },
                            }));
                            void onReloadProjects();
                            onNotify(`Regenerated title & description for "${tr.clean_title}".`);
                          })
                        }
                      />
                      <Button
                        variant="primary"
                        size="sm"
                        label="Save"
                        icon={<Save size={11} />}
                        isLoading={busyKey === 'save'}
                        isDisabled={Boolean(busyKey && busyKey !== 'save')}
                        onClick={() =>
                          void withTrackBusy(tr.filename, 'save', async () => {
                            const ensured = await ensureChildTrack(tr);
                            const baseSeo = ensured.seo || {
                              title_options: [],
                              selected_title: '',
                              hook_paragraph: '',
                              description: '',
                              tags: [],
                              hashtags: [],
                              related_video_ids: [],
                              pinned_comment: '',
                              thumbnail_headline: tr.clean_title,
                              thumbnail_subtitle: 'Original Instrumental Single',
                            };
                            const isoSched = fromUTCDateTimeInput(utcVal);
                            const updated = await api.updateProjectSEO(ensured.slug, {
                              seo: {
                                ...baseSeo,
                                selected_title: draft.title.trim() || baseSeo.selected_title,
                                description: draft.description,
                                thumbnail_layout: {
                                  ...(baseSeo.thumbnail_layout || {}),
                                  mode: 'dynamic_ai',
                                  prompt: draft.thumbPrompt,
                                },
                              },
                              publish_config: {
                                ...ensured.publish_config,
                                target_minutes: 0,
                                crossfade_sec: 0,
                                channel_brand_name: brandName,
                                show_spectrum: showSpectrum,
                                mastering_polish: masteringPolish,
                                seo_preset_id: childSeoPreset || '',
                                thumbnail_preset_id: childThumbPreset || '',
                                artwork_search_mode: childSearchMode || undefined,
                                video_image_mode: videoImageMode,
                                playlist_id: playlistId || undefined,
                                ai_disclosure: aiDisclosure,
                                save_to_drive: saveToDrivePub,
                                schedule_at: isoSched || undefined,
                                privacy_status: isoSched
                                  ? 'private'
                                  : ensured.publish_config?.privacy_status || privacyStatus,
                              },
                            });
                            setLocalChildOverrides((prev) => ({ ...prev, [tr.filename]: updated }));
                            setDrafts((prev) => ({
                              ...prev,
                              [tr.filename]: {
                                thumbPrompt: updated.seo?.thumbnail_layout?.prompt || draft.thumbPrompt,
                                title: updated.seo?.selected_title || draft.title,
                                description: updated.seo?.description ?? draft.description,
                                dirty: false,
                              },
                            }));
                            void onReloadProjects();
                            onNotify(`Saved "${tr.clean_title}".`);
                          })
                        }
                      />
                    </div>
                  </div>
                </div>
              </div>
            </div>
          );
        })}
      </div>

      <div className="sticky bottom-0 flex flex-wrap items-center gap-2 border-t border-border bg-surface py-2.5">
        <Button
          variant="secondary"
          label={`Prepare ${selectedTrackFiles.length} Track Draft(s)`}
          icon={<Sparkles size={13} />}
          isLoading={batchBusy === 'album_single_prepare_only' || batchRunning}
          isDisabled={selectedTrackFiles.length === 0}
          onClick={() => onBatchAction('prepare_only', buildOverridesMap())}
        />
        <Button
          variant="primary"
          label={`Queue & Schedule ${selectedTrackFiles.length} Track(s) (UTC)`}
          icon={<Calendar size={13} />}
          isLoading={batchBusy === 'album_single_schedule_queue'}
          isDisabled={selectedTrackFiles.length === 0}
          onClick={() => onBatchAction('schedule_queue', buildOverridesMap())}
        />
      </div>
    </div>
  );
});
