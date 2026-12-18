import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import * as stylex from '@stylexjs/stylex';
import { Card } from '@astryxdesign/core/Card';
import { Button } from '@astryxdesign/core/Button';
import { Badge } from '@astryxdesign/core/Badge';
import {
  AlertTriangle,
  ArrowLeft,
  Calendar,
  CheckCircle2,
  Clock,
  Film,
  FolderDown,
  FolderOpen,
  HardDrive,
  Headphones,
  Image as ImageIcon,
  ListMusic,
  Music,
  Plus,
  RefreshCw,
  Rocket,
  RotateCcw,
  Save,
  Search,
  Sliders,
  Sparkles,
  Tag,
  Upload,
  X,
  Youtube,
} from 'lucide-react';
import {
  api,
  countRunes,
  formatLocalFromUTC,
  fromUTCDateTimeInput,
  hasForbiddenYouTubeAngles,
  toUTCDateTimeInput,
  YT_DESC_MAX,
  YT_TAGS_MAX,
  YT_TITLE_MAX,
  youtubeTagsCharCount,
} from '../api';
import { layoutStyles } from '../styles/layout.stylex';
import { StepProgress, StepStatusPill } from './ProgressUI';
import { AlbumTracksStudio, type TrackDraftOverride } from './AlbumTracksStudio';
import { StructuredPromptEditor } from './StructuredPromptEditor';
import { syncStructuredPromptTexts } from '../utils/thumbnailPrompt';
import {
  ChannelSchedulePanel,
  findScheduleConflicts,
  nextScheduleTimeRange,
  SCHEDULE_TIME_RANGE_OPTIONS,
} from './ChannelSchedulePanel';
import type {
  ArtworkSearchMode,
  CandidateFolderItem,
  ChannelScheduleOverview,
  DriveProjectItem,
  OperationStatus,
  PlaylistCatalog,
  ProjectState,
  ScheduleTimeRange,
  SEOSkillPreset,
  ThumbnailPreset,
  ToolHealth,
  UTCScheduleSuggestion,
} from '../types';

function sameJSON(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return JSON.stringify(a) === JSON.stringify(b);
}

function didProjectImagesChange(prev: ProjectState | null, next: ProjectState): boolean {
  if (!prev) return true;
  if (prev.thumbnail_preview !== next.thumbnail_preview) return true;
  if (prev.selected_image_id !== next.selected_image_id) return true;
  const prevCands = prev.candidates || [];
  const nextCands = next.candidates || [];
  if (prevCands.length !== nextCands.length) return true;
  for (let i = 0; i < nextCands.length; i++) {
    if (
      prevCands[i]?.id !== nextCands[i]?.id ||
      prevCands[i]?.preview_url !== nextCands[i]?.preview_url
    ) {
      return true;
    }
  }
  return false;
}

function isFinishedTransition(
  prevState: string | undefined,
  prevUpdated: string | undefined,
  curState: string | undefined,
  curUpdated: string | undefined,
): boolean {
  if (curState !== 'done' && curState !== 'error') {
    return false;
  }
  if (prevState === 'running') {
    return true;
  }
  return Boolean(
    prevState !== undefined &&
      prevUpdated &&
      curUpdated &&
      curUpdated !== prevUpdated,
  );
}

export const YouTubeTab = React.memo(function YouTubeTab({
  projects,
  projectRevision,
  selectedSlug,
  onSelectSlug,
  ops,
  tools,
  driveConnected,
  channelBrand,
  thumbnailPresets,
  seoPresets,
  onOpenPresetsTab,
  onNotify,
  onReloadProjects,
}: {
  projects: ProjectState[];
  projectRevision: number;
  selectedSlug: string;
  onSelectSlug: (slug: string) => void;
  ops: Record<string, OperationStatus>;
  tools: ToolHealth | null;
  driveConnected: boolean;
  channelBrand: string;
  thumbnailPresets: ThumbnailPreset[];
  seoPresets: SEOSkillPreset[];
  onOpenPresetsTab?: () => void;
  onNotify: (msg: string, isErr?: boolean) => void;
  onReloadProjects: () => Promise<void>;
}) {
  const [project, setProject] = useState<ProjectState | null>(null);
  const [playlists, setPlaylists] = useState<PlaylistCatalog | null>(null);
  const [driveItems, setDriveItems] = useState<DriveProjectItem[]>([]);
  const [driveMounted, setDriveMounted] = useState(false);
  const [showDriveModal, setShowDriveModal] = useState(false);
  const candModalTitleId = useId();
  const candModalFilterId = useId();
  const candidateFolderDialogRef = useRef<HTMLDialogElement | null>(null);
  const [folderCandidates, setFolderCandidates] = useState<CandidateFolderItem[]>([]);
  const [folderPathLabel, setFolderPathLabel] = useState('');
  const [folderLoading, setFolderLoading] = useState(false);
  const [folderFilter, setFolderFilter] = useState('');
  const [showUploadTrack, setShowUploadTrack] = useState(false);
  const [singleTrackFile, setSingleTrackFile] = useState<File | null>(null);
  const [singleTrackName, setSingleTrackName] = useState('');
  const [singleTrackErr, setSingleTrackErr] = useState('');
  const [showAlbumTracksPanel, setShowAlbumTracksPanel] = useState(false);
  const [selectedTrackFiles, setSelectedTrackFiles] = useState<string[]>([]);
  const [trackScheduleUTC, setTrackScheduleUTC] = useState<Record<string, string>>({});
  const [singleThumbMode, setSingleThumbMode] = useState<'individual' | 'shared'>('individual');
  const [suggestIntervalHours, setSuggestIntervalHours] = useState(24);
  const [utcSuggestions, setUtcSuggestions] = useState<UTCScheduleSuggestion[]>([]);
  const [channelSchedule, setChannelSchedule] = useState<ChannelScheduleOverview | null>(null);
  const [scheduleLoading, setScheduleLoading] = useState(false);
  const [scheduleTimeRange, setScheduleTimeRange] = useState<ScheduleTimeRange>('auto');
  const [customStartHour, setCustomStartHour] = useState(8);
  const [customEndHour, setCustomEndHour] = useState(14);

  // Prep & Preset controls
  const [targetMinutes, setTargetMinutes] = useState(60);
  const [crossfadeSec, setCrossfadeSec] = useState(5);
  const [brandName, setBrandName] = useState(channelBrand || 'Silver Spoon Music');
  const [showSpectrum, setShowSpectrum] = useState(false);
  const [masteringPolish, setMasteringPolish] = useState(true);
  const [thumbnailPresetId, setThumbnailPresetId] = useState('');
  const [seoPresetId, setSeoPresetId] = useState('');
  const [artworkSearchMode, setArtworkSearchMode] = useState<ArtworkSearchMode>('preset_ref');
  const [focusedRefImageUrl, setFocusedRefImageUrl] = useState('');

  // Dynamic-Only Thumbnail & Separate In-Video Image fields (no duration badge)
  const [thumbHeadline, setThumbHeadline] = useState('');
  const [thumbSubtitle, setThumbSubtitle] = useState('');
  const [thumbPrompt, setThumbPrompt] = useState('');
  const [videoImageMode, setVideoImageMode] = useState<'thumbnail' | 'plain_same' | 'custom_image'>('thumbnail');
  const [videoImageId, setVideoImageId] = useState('');

  // SEO & Publish fields
  const [selectedTitle, setSelectedTitle] = useState('');
  const [description, setDescription] = useState('');
  const [tagsCSV, setTagsCSV] = useState('');
  const [hashtagsCSV, setHashtagsCSV] = useState('');
  const [pinnedComment, setPinnedComment] = useState('');
  const [privacyStatus, setPrivacyStatus] = useState<'private' | 'unlisted' | 'public'>('private');
  const [scheduleAtLocal, setScheduleAtLocal] = useState('');
  const [playlistId, setPlaylistId] = useState('');
  const [aiDisclosure, setAIDisclosure] = useState(true);
  const [videoLanguage, setVideoLanguage] = useState('en');
  const [paidPromotion, setPaidPromotion] = useState(false);
  const [commentModeration, setCommentModeration] = useState<'standard' | 'none' | 'strict' | 'hold_all'>('standard');
  const [saveToDrivePub, setSaveToDrivePub] = useState(false);
  const [changeImagePerTrack, setChangeImagePerTrack] = useState(false);
  const [videoImageIds, setVideoImageIds] = useState<string[]>([]);

  const [busy, setBusy] = useState<string | null>(null);
  const [thumbBust, setThumbBust] = useState(() => Date.now());

  const projectRef = useRef<ProjectState | null>(null);
  projectRef.current = project;
  const channelBrandRef = useRef(channelBrand);
  channelBrandRef.current = channelBrand;
  const thumbnailPresetsRef = useRef(thumbnailPresets);
  thumbnailPresetsRef.current = thumbnailPresets;
  const seoPresetsRef = useRef(seoPresets);
  seoPresetsRef.current = seoPresets;
  const thumbnailPresetIdRef = useRef(thumbnailPresetId);
  thumbnailPresetIdRef.current = thumbnailPresetId;
  const seoPresetIdRef = useRef(seoPresetId);
  seoPresetIdRef.current = seoPresetId;
  const userPickedThumbPresetRef = useRef(false);
  const userPickedSeoPresetRef = useRef(false);
  const syncedSearchModeSlugRef = useRef('');
  const seenTitlesRef = useRef<string[]>([]);
  const titleRegenCountRef = useRef(0);
  const seenThumbHeadlinesRef = useRef<string[]>([]);
  const thumbTextRegenCountRef = useRef(0);

  const recordSeenTitles = useCallback((titles?: string[], current?: string) => {
    const incoming = [...(titles || []), current || ''];
    const seen = new Set(seenTitlesRef.current.map((t) => t.trim().toLowerCase()));
    const next = [...seenTitlesRef.current];
    for (const raw of incoming) {
      const clean = (raw || '').trim();
      if (!clean) continue;
      const key = clean.toLowerCase();
      if (!seen.has(key)) {
        seen.add(key);
        next.push(clean);
      }
    }
    seenTitlesRef.current = next.slice(-25);
  }, []);

  const recordSeenThumbHeadline = useCallback((headline?: string) => {
    const clean = (headline || '').trim();
    if (!clean) return;
    const key = clean.toLowerCase();
    if (seenThumbHeadlinesRef.current.some((h) => h.trim().toLowerCase() === key)) {
      return;
    }
    seenThumbHeadlinesRef.current = [...seenThumbHeadlinesRef.current, clean].slice(-20);
  }, []);

  const syncProjectMeta = useCallback((st: ProjectState, forceBustImages = false) => {
    const imgChanged = forceBustImages || didProjectImagesChange(projectRef.current, st);
    if (!sameJSON(projectRef.current, st)) {
      setProject(st);
    }
    if (imgChanged) {
      setThumbBust(Date.now());
    }
    const savedThumb = st.thumbnail_preset_id || st.publish_config?.thumbnail_preset_id || '';
    if (!userPickedThumbPresetRef.current && savedThumb !== thumbnailPresetIdRef.current) {
      setThumbnailPresetId(savedThumb);
    }
    const savedSeo = st.seo_preset_id || st.publish_config?.seo_preset_id || '';
    if (!userPickedSeoPresetRef.current && savedSeo !== seoPresetIdRef.current) {
      setSeoPresetId(savedSeo);
    }
  }, []);

  const hydrateProject = useCallback((st: ProjectState) => {
    const tPresets = thumbnailPresetsRef.current;
    const brandFallback = channelBrandRef.current;

    userPickedThumbPresetRef.current = false;
    userPickedSeoPresetRef.current = false;
    seenTitlesRef.current = [];
    titleRegenCountRef.current = 0;
    seenThumbHeadlinesRef.current = [];
    thumbTextRegenCountRef.current = 0;

    setProject(st);
    setThumbBust(Date.now());
    setTargetMinutes(st.publish_config?.target_minutes ?? 60);
    setCrossfadeSec(st.publish_config?.crossfade_sec ?? 5);
    setBrandName(st.publish_config?.channel_brand_name || brandFallback || 'Silver Spoon Music');
    setShowSpectrum(Boolean(st.publish_config?.show_spectrum));
    setMasteringPolish(st.publish_config?.mastering_polish ?? true);
    const resolvedThumbPresetId =
      st.thumbnail_preset_id || st.publish_config?.thumbnail_preset_id || '';
    setThumbnailPresetId(resolvedThumbPresetId);
    setSeoPresetId(st.seo_preset_id || st.publish_config?.seo_preset_id || '');
    const resolvedThumbPreset = resolvedThumbPresetId
      ? tPresets.find((p) => p.id === resolvedThumbPresetId)
      : undefined;
    syncedSearchModeSlugRef.current = resolvedThumbPreset ? st.slug : '';
    const rawSearchMode = st.publish_config?.artwork_search_mode;
    const nextSearchMode: ArtworkSearchMode =
      rawSearchMode === 'preset_ref' || rawSearchMode === 'blend' || rawSearchMode === 'mood'
        ? rawSearchMode
        : resolvedThumbPreset?.reference_images?.length
          ? 'preset_ref'
          : resolvedThumbPreset?.prompt
            ? 'blend'
            : 'mood';
    setArtworkSearchMode(nextSearchMode);
    setFocusedRefImageUrl('');
    setPrivacyStatus(
      (st.publish_config?.privacy_status as 'private' | 'unlisted' | 'public') || 'private',
    );
    setScheduleAtLocal(toUTCDateTimeInput(st.publish_config?.schedule_at));
    setUtcSuggestions([]);
    if (!st.parent_project_slug) {
      setSelectedTrackFiles((st.tracks || []).map((t) => t.filename));
      setTrackScheduleUTC({});
      setShowAlbumTracksPanel(false);
    }
    setPlaylistId(st.publish_config?.playlist_id || '');
    setAIDisclosure(st.publish_config?.ai_disclosure ?? true);
    setSaveToDrivePub(Boolean(st.publish_config?.save_to_drive));
    setVideoLanguage(st.publish_config?.video_language || 'en');
    setPaidPromotion(Boolean(st.publish_config?.paid_promotion ?? false));
    const mod = st.publish_config?.comment_moderation;
    setCommentModeration(
      mod === 'none' || mod === 'strict' || mod === 'hold_all' ? mod : 'standard',
    );
    setChangeImagePerTrack(Boolean(st.publish_config?.change_image_per_track));
    setVideoImageIds(st.publish_config?.video_image_ids || []);
    const mode = st.publish_config?.video_image_mode;
    setVideoImageMode(
      mode === 'plain_same' || mode === 'custom_image' ? mode : 'thumbnail',
    );
    setVideoImageId(st.publish_config?.video_image_id || '');

    if (st.seo) {
      setSelectedTitle(st.seo.selected_title || '');
      setDescription(st.seo.description || '');
      setTagsCSV((st.seo.tags || []).join(', '));
      setHashtagsCSV((st.seo.hashtags || []).join(', '));
      setPinnedComment(st.seo.pinned_comment || '');
      setThumbHeadline(st.seo.thumbnail_headline || '');
      setThumbSubtitle(st.seo.thumbnail_subtitle || '');
      setThumbPrompt(st.seo.thumbnail_layout?.prompt || '');
      recordSeenTitles(st.seo.title_options, st.seo.selected_title);
    } else {
      setSelectedTitle('');
      setDescription('');
      setTagsCSV('');
      setHashtagsCSV('');
      setPinnedComment('');
      setThumbHeadline('');
      setThumbSubtitle('');
      setThumbPrompt('');
    }
  }, [recordSeenTitles]);

  const mergeDraftResults = useCallback(
    (st: ProjectState) => {
      syncProjectMeta(st, true);
      if (st.seo) {
        setSelectedTitle(st.seo.selected_title || '');
        setDescription(st.seo.description || '');
        setTagsCSV((st.seo.tags || []).join(', '));
        setHashtagsCSV((st.seo.hashtags || []).join(', '));
        setPinnedComment(st.seo.pinned_comment || '');
        setThumbHeadline(st.seo.thumbnail_headline || '');
        setThumbSubtitle(st.seo.thumbnail_subtitle || '');
        if (st.seo.thumbnail_layout?.prompt) {
          setThumbPrompt(st.seo.thumbnail_layout.prompt);
        }
        recordSeenTitles(st.seo.title_options, st.seo.selected_title);
      }
    },
    [syncProjectMeta, recordSeenTitles],
  );

  // When thumbnailPresets finishes loading asynchronously, derive default artworkSearchMode
  // from the project's actual saved preset (never substituting presets[0]).
  useEffect(() => {
    if (!project || !thumbnailPresetId || thumbnailPresets.length === 0) return;
    if (syncedSearchModeSlugRef.current === project.slug) return;
    const found = thumbnailPresets.find((p) => p.id === thumbnailPresetId);
    if (!found) return;
    syncedSearchModeSlugRef.current = project.slug;
    if (!project.publish_config?.artwork_search_mode) {
      setArtworkSearchMode(
        found.reference_images?.length ? 'preset_ref' : found.prompt ? 'blend' : 'mood',
      );
    }
  }, [project, thumbnailPresets, thumbnailPresetId]);

  const refreshChannelSchedule = useCallback(
    async (forceRefresh = false) => {
      setScheduleLoading(true);
      try {
        const overview = await api.getYouTubeSchedule(forceRefresh);
        setChannelSchedule(overview);
      } catch (e) {
        if (forceRefresh) {
          onNotify(e instanceof Error ? e.message : String(e), true);
        }
      } finally {
        setScheduleLoading(false);
      }
    },
    [onNotify],
  );

  useEffect(() => {
    void refreshChannelSchedule(false);
    void api.getPlaylists(false).then(setPlaylists).catch(() => {});
  }, [refreshChannelSchedule]);

  const loadFolderCandidates = useCallback(async (slug: string) => {
    if (!slug) {
      setFolderCandidates([]);
      setFolderPathLabel('');
      return;
    }
    setFolderLoading(true);
    try {
      const res = await api.listCandidateFiles(slug);
      setFolderCandidates(res.items || []);
      setFolderPathLabel(res.folder || '');
    } catch {
      // Keep existing list on transient error
    } finally {
      setFolderLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!project?.slug) {
      setFolderCandidates([]);
      setFolderPathLabel('');
      return;
    }
    let cancelled = false;
    api
      .listCandidateFiles(project.slug)
      .then((res) => {
        if (cancelled) return;
        setFolderCandidates(res.items || []);
        setFolderPathLabel(res.folder || '');
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [project?.slug, project?.candidates?.length, project?.selected_image_id, project?.publish_config?.video_image_id]);

  // Fallback light-dismiss for browsers without native <dialog closedby="any"> support
  useEffect(() => {
    const dialog = candidateFolderDialogRef.current;
    if (!dialog || 'closedBy' in HTMLDialogElement.prototype) return;
    let pressedOutside = false;
    const isOutside = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    const onDown = (e: PointerEvent) => {
      pressedOutside = isOutside(e);
    };
    const onUp = (e: PointerEvent) => {
      if (pressedOutside && isOutside(e)) {
        dialog.close();
      }
      pressedOutside = false;
    };
    dialog.addEventListener('pointerdown', onDown);
    dialog.addEventListener('pointerup', onUp);
    return () => {
      dialog.removeEventListener('pointerdown', onDown);
      dialog.removeEventListener('pointerup', onUp);
    };
  }, [project?.slug]);

  const openCandidateFolderModal = useCallback(() => {
    const cur = projectRef.current;
    if (!cur) return;
    setFolderFilter('');
    candidateFolderDialogRef.current?.showModal();
    void loadFolderCandidates(cur.slug);
  }, [loadFolderCandidates]);

  const closeCandidateFolderModal = useCallback(() => {
    candidateFolderDialogRef.current?.close();
  }, []);

  const filteredFolderCandidates = useMemo(() => {
    const q = folderFilter.trim().toLowerCase();
    if (!q) return folderCandidates;
    return folderCandidates.filter(
      (it) =>
        it.filename.toLowerCase().includes(q) ||
        it.provider.toLowerCase().includes(q) ||
        (it.photographer || '').toLowerCase().includes(q) ||
        (it.reason || '').toLowerCase().includes(q),
    );
  }, [folderCandidates, folderFilter]);

  const hydratedSlugRef = useRef<string>('');

  useEffect(() => {
    if (!selectedSlug) {
      hydratedSlugRef.current = '';
      setProject(null);
      return;
    }
    let cancelled = false;
    api
      .getProject(selectedSlug)
      .then((st) => {
        if (cancelled) return;
        if (hydratedSlugRef.current !== st.slug) {
          hydratedSlugRef.current = st.slug;
          hydrateProject(st);
        } else {
          syncProjectMeta(st, false);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [selectedSlug, projectRevision, hydrateProject, syncProjectMeta]);

  const prevOpsRef = useRef<{
    slug?: string;
    prepState?: string;
    prepUpdated?: string;
    renderState?: string;
    renderUpdated?: string;
    pubState?: string;
    batchState?: string;
    batchUpdated?: string;
  }>({});

  useEffect(() => {
    if (!selectedSlug) {
      prevOpsRef.current = {};
      return;
    }
    const scopeOp = (op?: OperationStatus) =>
      op && (!op.slug || op.slug === selectedSlug) ? op : undefined;

    const prepOp = scopeOp(ops.tab3_prepare);
    const renderOp = scopeOp(ops.tab3_render);
    const pubOp = scopeOp(ops.tab3_publish);
    const batchOp = scopeOp(ops.tab3_batch);

    const prepState = prepOp?.state;
    const prepUpdated = prepOp?.updated_at;
    const renderState = renderOp?.state;
    const renderUpdated = renderOp?.updated_at;
    const pubState = pubOp?.state;
    const batchState = batchOp?.state;
    const batchUpdated = batchOp?.updated_at;
    const prev = prevOpsRef.current;

    if (prev.slug !== selectedSlug) {
      prevOpsRef.current = {
        slug: selectedSlug,
        prepState,
        prepUpdated,
        renderState,
        renderUpdated,
        pubState,
        batchState,
        batchUpdated,
      };
      return;
    }

    const prepFinished = isFinishedTransition(prev.prepState, prev.prepUpdated, prepState, prepUpdated);
    const renderFinished = isFinishedTransition(
      prev.renderState,
      prev.renderUpdated,
      renderState,
      renderUpdated,
    );
    const pubFinished =
      (pubState === 'done' || pubState === 'error') && prev.pubState === 'running';
    const batchFinished = isFinishedTransition(
      prev.batchState,
      prev.batchUpdated,
      batchState,
      batchUpdated,
    );

    prevOpsRef.current = {
      slug: selectedSlug,
      prepState,
      prepUpdated,
      renderState,
      renderUpdated,
      pubState,
      batchState,
      batchUpdated,
    };

    if (batchFinished) {
      void onReloadProjects();
    }
    if (prepFinished || renderFinished || pubFinished) {
      let cancelled = false;
      api
        .getProject(selectedSlug)
        .then((st) => {
          if (cancelled) return;
          if (prepFinished && prepState === 'done') {
            mergeDraftResults(st);
          } else {
            syncProjectMeta(st, false);
          }
        })
        .catch(() => {});
      return () => {
        cancelled = true;
      };
    }
  }, [
    ops.tab3_prepare?.state,
    ops.tab3_prepare?.updated_at,
    ops.tab3_prepare?.slug,
    ops.tab3_render?.state,
    ops.tab3_render?.updated_at,
    ops.tab3_render?.slug,
    ops.tab3_publish?.state,
    ops.tab3_publish?.slug,
    ops.tab3_batch?.state,
    ops.tab3_batch?.updated_at,
    ops.tab3_batch?.slug,
    selectedSlug,
    mergeDraftResults,
    syncProjectMeta,
    onReloadProjects,
  ]);

  const applyRegeneratedSection = (
    st: ProjectState,
    section:
      | 'all'
      | 'titles'
      | 'description'
      | 'tags'
      | 'optimize_tags'
      | 'comment'
      | 'thumbnail_text',
  ) => {
    if (section === 'all') {
      mergeDraftResults(st);
      return;
    }
    syncProjectMeta(st);
    if (!st.seo) return;
    if (section === 'titles') {
      setSelectedTitle(st.seo.selected_title || '');
      recordSeenTitles(st.seo.title_options, st.seo.selected_title);
    } else if (section === 'description') {
      setDescription(st.seo.description || '');
    } else if (section === 'tags' || section === 'optimize_tags') {
      setTagsCSV((st.seo.tags || []).join(', '));
      setHashtagsCSV((st.seo.hashtags || []).join(', '));
    } else if (section === 'comment') {
      setPinnedComment(st.seo.pinned_comment || '');
    } else if (section === 'thumbnail_text') {
      const prevH = thumbHeadline;
      const prevS = thumbSubtitle;
      const nextH = st.seo.thumbnail_headline || '';
      const nextS = st.seo.thumbnail_subtitle || '';
      setThumbHeadline(nextH);
      setThumbSubtitle(nextS);
      recordSeenThumbHeadline(nextH);
      setThumbPrompt((cur) =>
        cur.trim() ? syncStructuredPromptTexts(cur, nextH, nextS, prevH, prevS) : cur,
      );
    }
  };

  const withBusy = useCallback(
    async (key: string, fn: () => Promise<void>) => {
      setBusy(key);
      try {
        await fn();
      } catch (e) {
        onNotify(e instanceof Error ? e.message : String(e), true);
      } finally {
        setBusy(null);
      }
    },
    [onNotify],
  );

  const buildPublishConfig = () => {
    const isoSched = fromUTCDateTimeInput(scheduleAtLocal);
    return {
      target_minutes: targetMinutes,
      crossfade_sec: crossfadeSec,
      channel_brand_name: brandName,
      show_spectrum: showSpectrum,
      mastering_polish: masteringPolish,
      privacy_status: isoSched ? 'private' : privacyStatus,
      schedule_at: isoSched || undefined,
      ai_disclosure: aiDisclosure,
      video_language: videoLanguage,
      paid_promotion: paidPromotion,
      comment_moderation: commentModeration,
      playlist_id: playlistId || undefined,
      seo_preset_id: seoPresetId,
      thumbnail_preset_id: thumbnailPresetId,
      artwork_search_mode: artworkSearchMode,
      save_to_drive: saveToDrivePub,
      change_image_per_track: changeImagePerTrack,
      video_image_ids: videoImageIds.length > 0 ? videoImageIds : undefined,
      video_image_mode: videoImageMode,
      video_image_id: videoImageMode === 'custom_image' ? videoImageId || undefined : undefined,
    };
  };

  const handleUploadSingleTrackSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!singleTrackFile) {
      setSingleTrackErr('Choose an audio file (.wav, .mp3, .flac, .m4a, .aac, or .ogg) first.');
      return;
    }
    setSingleTrackErr('');
    await withBusy('upload_track', async () => {
      const st = await api.uploadSingleTrack(singleTrackFile, singleTrackName);
      setSingleTrackFile(null);
      setSingleTrackName('');
      setShowUploadTrack(false);
      await onReloadProjects();
      hydratedSlugRef.current = st.slug;
      hydrateProject(st);
      onSelectSlug(st.slug);
      onNotify(`Created 1-track video project "${st.name}" (natural 1x length).`);
    });
  };

  const handleChangeVideoImageMode = (nextMode: 'thumbnail' | 'plain_same' | 'custom_image') => {
    setVideoImageMode(nextMode);
    if (!project) return;
    void withBusy(`vid_mode_${nextMode}`, async () => {
      const st = await api.selectProjectImage(project.slug, '', { videoImageMode: nextMode });
      syncProjectMeta(st);
    });
  };

  const topLevelProjects = useMemo(
    () => projects.filter((p) => !p.parent_project_slug),
    [projects],
  );
  const selectedInList = useMemo(
    () => projects.find((p) => p.slug === selectedSlug) || null,
    [projects, selectedSlug],
  );
  const activeAlbumSlug =
    project?.parent_project_slug ||
    selectedInList?.parent_project_slug ||
    project?.slug ||
    selectedSlug;
  const activeAlbumProject = useMemo(
    () =>
      topLevelProjects.find((p) => p.slug === activeAlbumSlug) ||
      (project && !project.parent_project_slug ? project : null),
    [topLevelProjects, activeAlbumSlug, project],
  );
  const childTrackProjects = useMemo(
    () => projects.filter((p) => p.parent_project_slug === activeAlbumSlug),
    [projects, activeAlbumSlug],
  );

  const findChildForAlbumTrack = (filename: string, path: string, cleanTitle: string) => {
    const fnLow = filename.toLowerCase();
    const pathLow = (path || '').toLowerCase();
    const titleLow = (cleanTitle || '').trim().toLowerCase();
    return (
      childTrackProjects.find((c) => {
        const src = (c.source_track_path || '').toLowerCase();
        if (pathLow && src === pathLow) return true;
        if (src && (src.endsWith('/' + fnLow) || src.endsWith('\\' + fnLow))) return true;
        if (c.tracks?.[0]?.filename?.toLowerCase() === fnLow) return true;
        return Boolean(titleLow && c.name.trim().toLowerCase() === titleLow);
      }) || null
    );
  };

  const activeSingleTrackValue = (() => {
    if (!project?.parent_project_slug || !activeAlbumProject) return '__album__';
    const matched = (activeAlbumProject.tracks || []).find((tr) => {
      const src = (project.source_track_path || '').toLowerCase();
      const fnLow = tr.filename.toLowerCase();
      return (
        (tr.path && src === tr.path.toLowerCase()) ||
        src.endsWith('/' + fnLow) ||
        src.endsWith('\\' + fnLow) ||
        project.tracks?.[0]?.filename?.toLowerCase() === fnLow ||
        project.name.trim().toLowerCase() === (tr.clean_title || '').trim().toLowerCase()
      );
    });
    return matched ? matched.filename : '__album__';
  })();

  const albumActionCtxRef = useRef({
    activeAlbumProject,
    project,
    selectedTrackFiles,
    trackScheduleUTC,
    singleThumbMode,
    seoPresetId,
    thumbnailPresetId,
    thumbPrompt,
    artworkSearchMode,
    videoImageMode,
    showSpectrum,
    masteringPolish,
    brandName,
    playlistId,
    privacyStatus,
    aiDisclosure,
    saveToDrivePub,
    scheduleTimeRange,
    customStartHour,
    customEndHour,
    suggestIntervalHours,
  });
  albumActionCtxRef.current = {
    activeAlbumProject,
    project,
    selectedTrackFiles,
    trackScheduleUTC,
    singleThumbMode,
    seoPresetId,
    thumbnailPresetId,
    thumbPrompt,
    artworkSearchMode,
    videoImageMode,
    showSpectrum,
    masteringPolish,
    brandName,
    playlistId,
    privacyStatus,
    aiDisclosure,
    saveToDrivePub,
    scheduleTimeRange,
    customStartHour,
    customEndHour,
    suggestIntervalHours,
  };

  const handleOpenAlbumTrack = useCallback(
    (slug: string) => {
      setShowAlbumTracksPanel(false);
      onSelectSlug(slug);
    },
    [onSelectSlug],
  );
  const handleCloseAlbumTracksPanel = useCallback(() => setShowAlbumTracksPanel(false), []);
  const handleRefreshChannelSchedule = useCallback(() => {
    void refreshChannelSchedule(true);
  }, [refreshChannelSchedule]);
  const scheduleCandidateTimes = useMemo(
    () => (scheduleAtLocal ? [scheduleAtLocal] : []),
    [scheduleAtLocal],
  );
  const scheduleConflicts = useMemo(
    () => (scheduleAtLocal ? findScheduleConflicts(scheduleAtLocal, channelSchedule) : []),
    [scheduleAtLocal, channelSchedule],
  );

  const handleSuggestAlbumTrackTimes = useCallback(
    (rangeOverride?: ScheduleTimeRange) => {
      const ctx = albumActionCtxRef.current;
      const albumTarget = ctx.activeAlbumProject || ctx.project;
      if (!albumTarget) return;
      const activeRange = rangeOverride || ctx.scheduleTimeRange;
      void withBusy('suggest_album_utc', async () => {
        const chosen = (albumTarget.tracks || []).filter((t) =>
          ctx.selectedTrackFiles.includes(t.filename),
        );
        if (chosen.length === 0) {
          onNotify('Select at least one track first.', true);
          return;
        }
        const res = await api.suggestScheduleUTC({
          slug: albumTarget.slug,
          count: chosen.length,
          interval_hours: ctx.suggestIntervalHours,
          time_range: activeRange,
          start_hour: ctx.customStartHour,
          end_hour: ctx.customEndHour,
        });
        if (res.schedule) {
          setChannelSchedule(res.schedule);
        }
        const next: Record<string, string> = { ...ctx.trackScheduleUTC };
        chosen.forEach((tr, idx) => {
          const s = res.suggestions?.[idx];
          if (s) next[tr.filename] = toUTCDateTimeInput(s.publish_at);
        });
        setTrackScheduleUTC(next);
        onNotify(
          `Suggested ${chosen.length} collision-free UTC slot(s) (${activeRange.replace('_', ' ')}, every ${ctx.suggestIntervalHours}h).`,
        );
      });
    },
    [withBusy, onNotify],
  );

  const handleBatchAlbumTracks = useCallback(
    (
      action: 'open' | 'prepare_only' | 'schedule_queue',
      perTrackOverrides?: Record<string, TrackDraftOverride>,
    ) => {
      const ctx = albumActionCtxRef.current;
      const albumTarget = ctx.activeAlbumProject || ctx.project;
      if (!albumTarget) return;
      void withBusy(`album_single_${action}`, async () => {
        const chosen = (albumTarget.tracks || []).filter((t) =>
          ctx.selectedTrackFiles.includes(t.filename),
        );
        if (chosen.length === 0) {
          onNotify('Select at least one track first.', true);
          return;
        }
        const payload = {
          action,
          tracks: chosen.map((t) => {
            const ov = perTrackOverrides?.[t.filename];
            return {
              filename: t.filename,
              publish_at:
                fromUTCDateTimeInput(ctx.trackScheduleUTC[t.filename] || '') || undefined,
              thumbnail_prompt: ov?.thumbnail_prompt,
              title: ov?.title,
              description: ov?.description,
            };
          }),
          thumbnail_mode: ctx.singleThumbMode,
          seo_preset_id: ctx.seoPresetId || '__default__',
          thumbnail_preset_id: ctx.thumbnailPresetId || '__default__',
          thumbnail_prompt: ctx.thumbPrompt || undefined,
          artwork_search_mode: ctx.artworkSearchMode,
          video_image_mode: ctx.videoImageMode,
          show_spectrum: ctx.showSpectrum,
          mastering_polish: ctx.masteringPolish,
          channel_brand_name: ctx.brandName,
          playlist_id: ctx.playlistId || undefined,
          privacy_status: ctx.privacyStatus,
          ai_disclosure: ctx.aiDisclosure,
          save_to_drive: ctx.saveToDrivePub,
        };
        const res = await api.batchSingleTracks(albumTarget.slug, payload);
        await onReloadProjects();
        if (action === 'open' && res.project) {
          hydratedSlugRef.current = res.project.slug;
          hydrateProject(res.project);
          onSelectSlug(res.project.slug);
          onNotify(
            `Opened 1-track project "${res.project.name}" (true 1x length${res.shared_thumb ? ', shared thumbnail copied' : ''}).`,
          );
        } else if (action === 'prepare_only') {
          onNotify(
            `Started preparing ${chosen.length} 1-track video draft(s) (${ctx.singleThumbMode === 'shared' ? 'shared thumbnail' : 'individual thumbnails'}).`,
          );
        } else if (action === 'schedule_queue') {
          onNotify(
            `Queued ${res.jobs?.length || chosen.length} 1-track release(s) (${ctx.singleThumbMode === 'shared' ? '1 shared thumbnail' : 'individual thumbnails'}) for UTC publishing.`,
          );
        }
      });
    },
    [withBusy, onNotify, onReloadProjects, hydrateProject, onSelectSlug],
  );

  const handleOpenDriveBrowser = () =>
    withBusy('drive_list', async () => {
      const res = await api.listDriveProjects();
      setDriveMounted(res.drive_mounted);
      setDriveItems(res.projects || []);
      setShowDriveModal(true);
    });

  const handleImportDrive = (item: DriveProjectItem) =>
    withBusy(`import_${item.name}`, async () => {
      const st = await api.importDriveProject({
        source: item.source,
        rel_path: item.folder_id || item.rel_path,
        target_name: item.name,
        files: item.files,
      });
      await onReloadProjects();
      onSelectSlug(st.slug);
      setShowDriveModal(false);
      onNotify(`Imported "${item.name}" from Drive (${st.tracks?.length || 0} tracks, 0 Colab credits).`);
    });

  // Live YouTube Studio guardrail metrics
  const titleRunes = countRunes(selectedTitle);
  const titleBadAngles = hasForbiddenYouTubeAngles(selectedTitle);
  const titleInvalid = titleRunes > YT_TITLE_MAX || titleBadAngles;

  const descRunes = countRunes(description);
  const descBadAngles = hasForbiddenYouTubeAngles(description);
  const descInvalid = descRunes > YT_DESC_MAX || descBadAngles;

  const tagsQuotaCount = youtubeTagsCharCount(tagsCSV);
  const tagsBadAngles = hasForbiddenYouTubeAngles(tagsCSV);
  const tagsInvalid = tagsQuotaCount > YT_TAGS_MAX || tagsBadAngles;

  const opForProject = (op?: OperationStatus) =>
    !op || !op.slug || op.slug === project?.slug ? op : undefined;
  const prepOp = opForProject(ops.tab3_prepare);
  const batchOp = opForProject(ops.tab3_batch);
  const moodOp = opForProject(ops.tab3_mood);
  const regenOp = opForProject(ops.tab3_regen);
  const thumbOp = opForProject(ops.tab3_thumb);
  const renderOp = opForProject(ops.tab3_render);
  const pubOp = opForProject(ops.tab3_publish);

  const isPrepRunning =
    busy === 'prepare' || prepOp?.state === 'running' || project?.active_step === 'tab3_prepare';
  const isRenderRunning =
    busy === 'render_only' ||
    renderOp?.state === 'running' ||
    project?.active_step === 'tab3_render';
  const isPubRunning =
    busy === 'publish_only' ||
    busy === 'publish' ||
    busy === 'retry' ||
    pubOp?.state === 'running' ||
    project?.active_step === 'tab3_publish';
  const isAnyRunning = isPrepRunning || isRenderRunning || isPubRunning;

  const thumbApproved = Boolean(
    project &&
      project.thumbnail_path &&
      (project.thumbnail_approved || project.seo?.thumbnail_layout?.mode === 'dynamic_ai'),
  );

  const selectedThumbCand =
    project?.candidates?.find((c) => c.id === project.selected_image_id) ||
    project?.candidates?.[0] ||
    null;
  const selectedVideoCand =
    (videoImageMode === 'custom_image'
      ? project?.candidates?.find((c) => c.id === videoImageId)
      : null) || selectedThumbCand;
  const inVideoPreviewUrl =
    videoImageMode === 'thumbnail'
      ? project?.thumbnail_preview
        ? `${project.thumbnail_preview}?v=${thumbBust}`
        : selectedThumbCand
          ? `${selectedThumbCand.preview_url}?v=${thumbBust}`
          : ''
      : selectedVideoCand
        ? `${selectedVideoCand.preview_url}?v=${thumbBust}`
        : '';
  const canRenderPlainVideo =
    (videoImageMode === 'plain_same' || videoImageMode === 'custom_image') &&
    Boolean(selectedVideoCand);

  const isSingleTrack = Boolean(project && project.tracks?.length === 1);
  const singleTrackDurSec = isSingleTrack ? project?.tracks?.[0]?.duration || project?.master_duration || 0 : 0;
  const singleTrackDurText =
    singleTrackDurSec > 0
      ? `${Math.floor(singleTrackDurSec / 60)}:${String(Math.round(singleTrackDurSec % 60)).padStart(2, '0')}`
      : '';

  const hasRetryableError = Boolean(
    project &&
      !isAnyRunning &&
      (project.status === 'error' ||
        Boolean(project.failed_stage) ||
        project.session_interrupted ||
        project.has_partial_video ||
        Boolean(project.last_error) ||
        renderOp?.state === 'error' ||
        pubOp?.state === 'error'),
  );

  const smartRetryLabel = !hasRetryableError
    ? 'Retry Failed Step'
    : project?.failed_stage === 'studio_enhance' && project.youtube_video_id
      ? 'Retry Studio Enhancements'
      : (project?.failed_stage === 'publish' || project?.interrupted_stage === 'publishing') &&
          project?.video_ready
        ? 'Retry Publish Only'
        : project?.last_action === 'render_and_publish'
          ? 'Retry Render & Publish'
          : 'Retry Render from 0%';

  const activeThumbPreset = useMemo(
    () =>
      thumbnailPresetId
        ? thumbnailPresets.find((p) => p.id === thumbnailPresetId) || null
        : null,
    [thumbnailPresets, thumbnailPresetId],
  );

  const handleDraftThumbPrompt = useCallback(() => {
    const cur = projectRef.current;
    if (!cur) return;
    void withBusy('thumb_prompt', async () => {
      const res = await api.thumbnailPrompt(cur.slug, {
        headline: thumbHeadline,
        subtitle: thumbSubtitle,
        prompt: thumbPrompt,
        seo_preset_id: seoPresetId || '__default__',
        thumbnail_preset_id: thumbnailPresetId || '__default__',
        selected_title: selectedTitle || undefined,
      });
      setThumbPrompt(res.prompt);
      if (!thumbHeadline.trim() && res.recommended_headline) {
        setThumbHeadline(res.recommended_headline);
      }
      if (!thumbSubtitle.trim() && res.recommended_subtitle) {
        setThumbSubtitle(res.recommended_subtitle);
      }
      onNotify('Drafted image-aware Dynamic layout prompt — edit blocks & generate.');
    });
  }, [
    thumbHeadline,
    thumbSubtitle,
    thumbPrompt,
    seoPresetId,
    thumbnailPresetId,
    selectedTitle,
    withBusy,
    onNotify,
  ]);

  const rawLastError = (
    project?.last_error ||
    renderOp?.error ||
    pubOp?.error ||
    prepOp?.error ||
    ''
  ).trim();

  const handleSaveSEO = async () => {
    if (!project) return;
    const nextSeo = {
      ...(project.seo || {
        title_options: [],
        selected_title: '',
        hook_paragraph: '',
        description: '',
        tags: [],
        hashtags: [],
        related_video_ids: [],
        pinned_comment: '',
        thumbnail_headline: '',
        thumbnail_subtitle: '',
      }),
      selected_title: selectedTitle,
      description,
      tags: tagsCSV
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      hashtags: hashtagsCSV
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      pinned_comment: pinnedComment,
      thumbnail_headline: thumbHeadline,
      thumbnail_subtitle: thumbSubtitle,
      thumbnail_layout: {
        mode: 'dynamic_ai',
        prompt: thumbPrompt,
        design_notes: project.seo?.thumbnail_layout?.design_notes,
      },
    };
    const st = await api.updateProjectSEO(project.slug, {
      seo: nextSeo,
      publish_config: buildPublishConfig(),
    });
    hydrateProject(st);
    onNotify('Saved SEO metadata (validated against YouTube Studio limits).');
  };

  return (
    <div {...stylex.props(layoutStyles.sectionStack)}>
      {/* STAGE 1: PROJECT, DRIVE SYNC & DRAFT PREPARATION */}
      <Card>
        <div {...stylex.props(layoutStyles.cardBody)}>
          <div {...stylex.props(layoutStyles.stepHeader)}>
            <div {...stylex.props(layoutStyles.stepTitleRow)}>
              <span {...stylex.props(layoutStyles.stepIndex)}>1</span>
              <Youtube size={16} />
              <span>Project, Presets &amp; Audio Mastering</span>
            </div>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              {project && (
                <Badge
                  variant={isSingleTrack ? 'info' : 'neutral'}
                  label={
                    isSingleTrack
                      ? `1-Track Video${singleTrackDurText ? ` · ${singleTrackDurText}` : ''}`
                      : `${project.tracks?.length || 0} tracks`
                  }
                />
              )}
              {prepOp && prepOp.state !== 'idle' && <StepStatusPill status={prepOp} />}
              {regenOp && regenOp.state !== 'idle' && <StepStatusPill status={regenOp} />}
              {batchOp && batchOp.state !== 'idle' && <StepStatusPill status={batchOp} />}
            </div>
          </div>

          <StepProgress status={prepOp} />
          <StepProgress status={regenOp} />
          <StepProgress status={batchOp} />

          {/* Project & Track Selector + Drive Row */}
          <div {...stylex.props(layoutStyles.grid2)}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Album / Project (projects/ folders &amp; loose audio files)</span>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <select
                    value={activeAlbumSlug}
                    onChange={(e) => onSelectSlug(e.target.value)}
                    style={{ flex: 1 }}
                  >
                    <option value="">-- Choose Project --</option>
                    {topLevelProjects.map((p) => {
                      const kind = p.source_track_path
                        ? '1-track in projects/'
                        : p.tracks?.length === 1
                          ? '1 track'
                          : `${p.tracks?.length || 0} tracks`;
                      return (
                        <option key={p.slug} value={p.slug}>
                          {p.name} ({kind} · {p.status})
                        </option>
                      );
                    })}
                  </select>
                  {project?.parent_project_slug && (
                    <Button
                      variant="ghost"
                      size="sm"
                      label="Back to Album"
                      icon={<ArrowLeft size={13} />}
                      onClick={() => onSelectSlug(project.parent_project_slug || '')}
                    />
                  )}
                  <Button
                    variant="secondary"
                    size="sm"
                    label="Refresh"
                    icon={<RefreshCw size={13} />}
                    onClick={onReloadProjects}
                  />
                </div>
              </label>

              {activeAlbumProject && (activeAlbumProject.tracks?.length || 0) > 1 && (
                <label {...stylex.props(layoutStyles.field)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Individual Track (nested under outputs/{activeAlbumProject.slug}/tracks/)
                  </span>
                  <select
                    value={activeSingleTrackValue}
                    disabled={busy === 'open_track_select'}
                    onChange={(e) => {
                      const val = e.target.value;
                      if (val === '__album__') {
                        onSelectSlug(activeAlbumProject.slug);
                        return;
                      }
                      const tr = (activeAlbumProject.tracks || []).find((t) => t.filename === val);
                      if (!tr) return;
                      const existing = findChildForAlbumTrack(tr.filename, tr.path, tr.clean_title);
                      if (existing) {
                        onSelectSlug(existing.slug);
                        return;
                      }
                      void withBusy('open_track_select', async () => {
                        const res = await api.batchSingleTracks(activeAlbumProject.slug, {
                          action: 'open',
                          tracks: [{ filename: tr.filename }],
                          thumbnail_mode: singleThumbMode,
                          seo_preset_id: seoPresetId || '__default__',
                          thumbnail_preset_id: thumbnailPresetId || '__default__',
                          thumbnail_prompt: thumbPrompt || undefined,
                          artwork_search_mode: artworkSearchMode,
                          video_image_mode: videoImageMode,
                          show_spectrum: showSpectrum,
                          mastering_polish: masteringPolish,
                          channel_brand_name: brandName,
                          playlist_id: playlistId || undefined,
                          privacy_status: privacyStatus,
                          ai_disclosure: aiDisclosure,
                          save_to_drive: saveToDrivePub,
                        });
                        await onReloadProjects();
                        if (res.project) {
                          hydratedSlugRef.current = res.project.slug;
                          hydrateProject(res.project);
                          onSelectSlug(res.project.slug);
                        }
                      });
                    }}
                  >
                    <option value="__album__">
                      Full Album Mix (All {activeAlbumProject.tracks.length} tracks)
                    </option>
                    {(activeAlbumProject.tracks || []).map((tr) => {
                      const child = findChildForAlbumTrack(tr.filename, tr.path, tr.clean_title);
                      const durMin = Math.floor((tr.duration || 0) / 60);
                      const durSec = String(Math.round((tr.duration || 0) % 60)).padStart(2, '0');
                      const durStr = tr.duration > 0 ? `${durMin}:${durSec}` : '—';
                      return (
                        <option key={tr.filename} value={tr.filename}>
                          {tr.index}. {tr.clean_title} ({durStr}) · {child ? child.status : 'new'}
                        </option>
                      );
                    })}
                  </select>
                </label>
              )}
            </div>

            <div style={{ display: 'flex', alignItems: 'flex-end', gap: '8px', flexWrap: 'wrap' }}>
              <Button
                variant={showUploadTrack ? 'primary' : 'secondary'}
                size="sm"
                label="Upload Single Track"
                icon={<Music size={13} />}
                onClick={() => {
                  setShowUploadTrack((v) => !v);
                  setSingleTrackErr('');
                }}
              />
              {activeAlbumProject && (activeAlbumProject.tracks?.length || 0) > 1 && (
                <Button
                  variant={showAlbumTracksPanel ? 'primary' : 'secondary'}
                  size="sm"
                  label={`Individual Tracks (${activeAlbumProject.tracks.length}${
                    childTrackProjects.length > 0 ? ` · ${childTrackProjects.length} ready` : ''
                  })`}
                  icon={<ListMusic size={13} />}
                  onClick={() => setShowAlbumTracksPanel((v) => !v)}
                />
              )}
              <Button
                variant="secondary"
                size="sm"
                label="Import from Drive (0 CU)"
                icon={<FolderDown size={13} />}
                isLoading={busy === 'drive_list'}
                onClick={handleOpenDriveBrowser}
              />
              <Button
                variant="secondary"
                size="sm"
                label="Backup to Drive (0 CU)"
                icon={<HardDrive size={13} />}
                isLoading={busy === 'save_drive'}
                isDisabled={!project}
                onClick={() =>
                  project &&
                  withBusy('save_drive', async () => {
                    const res = await api.saveProjectToDrive(project.slug);
                    onNotify(`Saved "${project.name}" to Drive: ${res.location}`);
                  })
                }
              />
              {onOpenPresetsTab && (
                <Button
                  variant="ghost"
                  size="sm"
                  label="Analyze Channel / Presets"
                  icon={<Sliders size={13} />}
                  onClick={onOpenPresetsTab}
                />
              )}
            </div>
          </div>

          {showAlbumTracksPanel &&
            activeAlbumProject &&
            (activeAlbumProject.tracks?.length || 0) > 1 && (
              <AlbumTracksStudio
                album={activeAlbumProject}
                childTracks={childTrackProjects}
                selectedTrackFiles={selectedTrackFiles}
                onChangeSelectedTrackFiles={setSelectedTrackFiles}
                trackScheduleUTC={trackScheduleUTC}
                onChangeTrackScheduleUTC={setTrackScheduleUTC}
                singleThumbMode={singleThumbMode}
                onChangeSingleThumbMode={setSingleThumbMode}
                suggestIntervalHours={suggestIntervalHours}
                onChangeSuggestIntervalHours={setSuggestIntervalHours}
                thumbApproved={thumbApproved}
                defaultThumbPrompt={thumbPrompt}
                thumbnailPresetId={thumbnailPresetId}
                seoPresetId={seoPresetId}
                artworkSearchMode={artworkSearchMode}
                videoImageMode={videoImageMode}
                brandName={brandName}
                showSpectrum={showSpectrum}
                masteringPolish={masteringPolish}
                playlistId={playlistId}
                privacyStatus={privacyStatus}
                aiDisclosure={aiDisclosure}
                saveToDrivePub={saveToDrivePub}
                batchBusy={busy}
                batchRunning={batchOp?.state === 'running'}
                scheduleTimeRange={scheduleTimeRange}
                onChangeScheduleTimeRange={setScheduleTimeRange}
                channelSchedule={channelSchedule}
                onSuggestTimes={handleSuggestAlbumTrackTimes}
                onBatchAction={handleBatchAlbumTracks}
                onOpenTrack={handleOpenAlbumTrack}
                onClose={handleCloseAlbumTracksPanel}
                onReloadProjects={onReloadProjects}
                onNotify={onNotify}
              />
            )}

          {showUploadTrack && (
            <form
              onSubmit={handleUploadSingleTrackSubmit}
              noValidate
              {...stylex.props(layoutStyles.mutedBox)}
              style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}
            >
  <div {...stylex.props(layoutStyles.rowBetween)}>
                <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontWeight: 600 }}>
                  <Music size={14} />
                  <span>Upload Single Track (1-Track 16:9 YouTube Video)</span>
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  label="Close"
                  onClick={() => setShowUploadTrack(false)}
                />
              </div>
              <div {...stylex.props(layoutStyles.grid2)}>
                <div {...stylex.props(layoutStyles.field)}>
                  <label htmlFor="single-track-file" {...stylex.props(layoutStyles.fieldLabel)}>
                    Audio File <span aria-hidden="true">*</span>
                  </label>
                  <input
                    id="single-track-file"
                    type="file"
                    accept="audio/*,.wav,.mp3,.flac,.m4a,.aac,.ogg"
                    required
                    aria-invalid={Boolean(singleTrackErr)}
                    aria-describedby="single-track-file-help"
                    onChange={(e) => {
                      const f = e.target.files?.[0] || null;
                      setSingleTrackFile(f);
                      setSingleTrackErr('');
                      if (f && !singleTrackName.trim()) {
                        setSingleTrackName(f.name.replace(/\.[^.]+$/, ''));
                      }
                    }}
                  />
                  <span id="single-track-file-help" {...stylex.props(layoutStyles.smallText)}>
                    Supports WAV, MP3, FLAC, M4A, AAC, or OGG. Sets natural 1x length automatically (no 60-min loop).
                  </span>
                </div>
                <div {...stylex.props(layoutStyles.field)}>
                  <label htmlFor="single-track-name" {...stylex.props(layoutStyles.fieldLabel)}>
                    Track / Video Project Name
                  </label>
                  <input
                    id="single-track-name"
                    type="text"
                    value={singleTrackName}
                    onChange={(e) => setSingleTrackName(e.target.value)}
                    placeholder="Defaults to audio filename"
                    aria-describedby="single-track-name-help"
                  />
                  <span id="single-track-name-help" {...stylex.props(layoutStyles.smallText)}>
                    Creates a standalone 1-track project folder in projects/ ready for Prepare Draft.
                  </span>
                </div>
              </div>
              {singleTrackErr && (
                <div role="alert" {...stylex.props(layoutStyles.errBox)}>
                  {singleTrackErr}
                </div>
              )}
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <button
                  type="submit"
                  disabled={busy === 'upload_track'}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '6px',
                    padding: '7px 14px',
                    borderRadius: '6px',
                    border: 'none',
                    backgroundColor: 'var(--accent)',
                    color: '#fff',
                    fontWeight: 600,
                    fontSize: '12.5px',
                    cursor: busy === 'upload_track' ? 'wait' : 'pointer',
                    opacity: busy === 'upload_track' ? 0.7 : 1,
                  }}
                >
                  <Upload size={13} />
                  <span>{busy === 'upload_track' ? 'Uploading Track...' : 'Create 1-Track Video Project'}</span>
                </button>
              </div>
            </form>
          )}

          {showDriveModal && (
            <div {...stylex.props(layoutStyles.mutedBox)}>
  <div {...stylex.props(layoutStyles.rowBetween)}>
                <strong>
                  Google Drive Projects ({driveMounted || driveConnected ? 'Connected · 0 Colab Credits' : 'Not Connected'})
                </strong>
                <Button variant="ghost" size="sm" label="Close" onClick={() => setShowDriveModal(false)} />
              </div>
              {driveItems.length === 0 ? (
                <p {...stylex.props(layoutStyles.smallText)} style={{ marginTop: '6px' }}>
                  No saved audio folders found yet. Connect Google Drive once in the top bar (GPU &amp; Drive) or set DRIVE_PROJECTS_DIR.
                </p>
              ) : (
                <div {...stylex.props(layoutStyles.tableWrap)} style={{ marginTop: '8px' }}>
                  <table {...stylex.props(layoutStyles.table)}>
                    <thead>
                      <tr>
                        <th {...stylex.props(layoutStyles.th)}>Project</th>
                        <th {...stylex.props(layoutStyles.th)}>Source</th>
                        <th {...stylex.props(layoutStyles.th)}>Tracks</th>
                        <th {...stylex.props(layoutStyles.th)}>Size</th>
                        <th {...stylex.props(layoutStyles.th)} />
                      </tr>
                    </thead>
                    <tbody>
                      {driveItems.map((it) => (
                        <tr key={`${it.source}_${it.rel_path}`}>
                          <td {...stylex.props(layoutStyles.td)}>{it.name}</td>
                          <td {...stylex.props(layoutStyles.td)}>
                            <Badge variant="neutral" label={it.source} />
                          </td>
                          <td {...stylex.props(layoutStyles.td)}>{it.track_count}</td>
                          <td {...stylex.props(layoutStyles.td)}>{it.total_mb} MB</td>
                          <td {...stylex.props(layoutStyles.td)}>
                            <Button
                              variant="primary"
                              size="sm"
                              label="Import"
                              isLoading={busy === `import_${it.name}`}
                              onClick={() => handleImportDrive(it)}
                            />
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}

          {/* Active Creative Direction & SEO Skill Preset Pickers */}
          <div {...stylex.props(layoutStyles.grid2)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Thumbnail Creative Direction Preset</span>
              <select
                value={thumbnailPresetId}
                onChange={(e) => {
                  const id = e.target.value;
                  userPickedThumbPresetRef.current = true;
                  seenThumbHeadlinesRef.current = [];
                  thumbTextRegenCountRef.current = 0;
                  setThumbnailPresetId(id);
                  setFocusedRefImageUrl('');
                  if (!id) {
                    if (thumbnailPresets.some((p) => p.prompt === thumbPrompt)) {
                      setThumbPrompt('');
                    }
                    return;
                  }
                  const found = thumbnailPresets.find((p) => p.id === id);
                  if (found) setThumbPrompt(found.prompt);
                }}
              >
                <option value="">-- Default Adaptive Editorial --</option>
                {thumbnailPresetId &&
                  !thumbnailPresets.some((p) => p.id === thumbnailPresetId) && (
                    <option value={thumbnailPresetId}>Saved Preset ({thumbnailPresetId})</option>
                  )}
                {thumbnailPresets.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label} ({p.reference_images?.length || 0} ref imgs)
                  </option>
                ))}
              </select>
            </label>

            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>SEO &amp; Discovery Skill Prompt Preset</span>
              <select
                value={seoPresetId}
                onChange={(e) => {
                  userPickedSeoPresetRef.current = true;
                  seenTitlesRef.current = [];
                  titleRegenCountRef.current = 0;
                  seenThumbHeadlinesRef.current = [];
                  thumbTextRegenCountRef.current = 0;
                  setSeoPresetId(e.target.value);
                }}
              >
                <option value="">-- Default YouTube SEO --</option>
                {seoPresetId && !seoPresets.some((p) => p.id === seoPresetId) && (
                  <option value={seoPresetId}>Saved SEO Preset ({seoPresetId})</option>
                )}
                {seoPresets.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
              </select>
            </label>
          </div>

          {/* Audio Prep Options */}
          <div {...stylex.props(layoutStyles.grid3)}>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Target Video Length</span>
              <select
                value={targetMinutes}
                onChange={(e) => setTargetMinutes(Number(e.target.value))}
              >
                <option value={0}>Natural 1x Length (Single Track / Full Album)</option>
                <option value={60}>60 Minutes (Looped Seamlessly)</option>
                <option value={120}>120 Minutes (Looped Seamlessly)</option>
              </select>
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Crossfade Seconds</span>
              <input
                type="number"
                step={0.5}
                min={0}
                max={15}
                value={crossfadeSec}
                onChange={(e) => setCrossfadeSec(Number(e.target.value))}
              />
            </label>
            <label {...stylex.props(layoutStyles.field)}>
              <span {...stylex.props(layoutStyles.fieldLabel)}>Channel Brand</span>
              <input
                type="text"
                value={brandName}
                onChange={(e) => setBrandName(e.target.value)}
              />
            </label>
          </div>

          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                <input
                  type="checkbox"
                  checked={masteringPolish}
                  onChange={(e) => setMasteringPolish(e.target.checked)}
                />
                <span>Transparent mastering polish (28 Hz HPF + 14.5 kHz air-hiss shelf)</span>
              </label>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                <input
                  type="checkbox"
                  checked={showSpectrum}
                  onChange={(e) => setShowSpectrum(e.target.checked)}
                />
                <span>Subtle bottom spectrum visualizer</span>
              </label>
            </div>

            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Button
                variant="secondary"
                label="Regenerate Art & SEO"
                icon={<RefreshCw size={13} />}
                isLoading={busy === 'regen_all' || regenOp?.state === 'running'}
                isDisabled={!project}
                onClick={() =>
                  project &&
                  withBusy('regen_all', async () => {
                    recordSeenTitles(project.seo?.title_options, selectedTitle);
                    titleRegenCountRef.current += 1;
                    const st = await api.regenerateProject(project.slug, {
                      section: 'all',
                      seo_preset_id: seoPresetId || '__default__',
                      thumbnail_preset_id: thumbnailPresetId || '__default__',
                      artwork_search_mode: artworkSearchMode,
                      reference_image_url:
                        artworkSearchMode !== 'mood' && focusedRefImageUrl
                          ? focusedRefImageUrl
                          : undefined,
                      avoid_titles: [...seenTitlesRef.current],
                      variation_seed: titleRegenCountRef.current,
                    });
                    applyRegeneratedSection(st, 'all');
                    onNotify(
                      artworkSearchMode === 'mood'
                        ? 'Refreshed mood-matched artwork & SEO metadata.'
                        : 'Refreshed preset-matched artwork & SEO metadata.',
                    );
                    await onReloadProjects();
                  })
                }
              />
              <Button
                variant="primary"
                label="Prepare Draft (Master Audio + Mood Art + SEO)"
                isLoading={isPrepRunning}
                isDisabled={!project}
                onClick={() =>
                  project &&
                  withBusy('prepare', async () => {
                    await api.prepareProject(project.slug, {
                      target_minutes: targetMinutes,
                      crossfade_sec: crossfadeSec,
                      channel_brand_name: brandName,
                      show_spectrum: showSpectrum,
                      mastering_polish: masteringPolish,
                      seo_preset_id: seoPresetId || '__default__',
                      thumbnail_preset_id: thumbnailPresetId || '__default__',
                      thumbnail_prompt: thumbPrompt || undefined,
                      artwork_search_mode: artworkSearchMode,
                      reference_image_url:
                        artworkSearchMode !== 'mood' && focusedRefImageUrl
                          ? focusedRefImageUrl
                          : undefined,
                      video_image_mode: videoImageMode,
                      video_image_id: videoImageMode === 'custom_image' ? videoImageId || undefined : undefined,
                    });
                    onNotify(`Started Prepare Draft for "${project.name}".`);
                  })
                }
              />
            </div>
          </div>
        </div>
      </Card>

      {/* STAGE 2: MOOD-AWARE ARTWORK PICKER & DYNAMIC-ONLY THUMBNAIL COMPOSER */}
      {project && (
        <Card>
          <div {...stylex.props(layoutStyles.cardBody)}>
            <div {...stylex.props(layoutStyles.stepHeader)}>
              <div {...stylex.props(layoutStyles.stepTitleRow)}>
                <span {...stylex.props(layoutStyles.stepIndex)}>2</span>
                <Sparkles size={16} />
                <span>Mood-Aware Artwork Picker &amp; Dynamic AI Thumbnail Composer</span>
                <StepStatusPill status={thumbOp} />
              </div>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <Button
                  variant="secondary"
                  size="sm"
                  label="Re-detect Audio Mood"
                  icon={<Headphones size={12} />}
                  isLoading={busy === 'detect_mood' || moodOp?.state === 'running'}
                  onClick={() =>
                    withBusy('detect_mood', async () => {
                      const st = await api.detectProjectMood(project.slug, true);
                      syncProjectMeta(st);
                      onNotify(
                        `Detected real album mood: ${st.mood_profile?.main_mood || 'ready'} (0 Colab credits).`,
                      );
                    })
                  }
                />
                <Button
                  variant="secondary"
                  size="sm"
                  label="Fresh Art Search"
                  isLoading={busy === 'regen_images'}
                  onClick={() =>
                    withBusy('regen_images', async () => {
                      const st = await api.regenerateProject(project.slug, {
                        section: 'images',
                        thumbnail_preset_id: thumbnailPresetId || '__default__',
                        artwork_search_mode: artworkSearchMode,
                        reference_image_url:
                          artworkSearchMode !== 'mood' && focusedRefImageUrl
                            ? focusedRefImageUrl
                            : undefined,
                      });
                      syncProjectMeta(st);
                      onNotify(
                        artworkSearchMode === 'mood'
                          ? 'Refreshed mood-matched artwork candidates.'
                          : 'Refreshed preset-similar artwork candidates.',
                      );
                    })
                  }
                />
                <Button
                  variant="secondary"
                  size="sm"
                  label="Fetch More"
                  icon={<Plus size={12} />}
                  isLoading={busy === 'append_images'}
                  onClick={() =>
                    withBusy('append_images', async () => {
                      const st = await api.regenerateProject(project.slug, {
                        section: 'images_append',
                        thumbnail_preset_id: thumbnailPresetId || '__default__',
                        artwork_search_mode: artworkSearchMode,
                        reference_image_url:
                          artworkSearchMode !== 'mood' && focusedRefImageUrl
                            ? focusedRefImageUrl
                            : undefined,
                      });
                      syncProjectMeta(st);
                      onNotify(`Artwork pool expanded (${st.candidates?.length || 0} images).`);
                    })
                  }
                />
                <label
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '6px',
                    padding: '5px 10px',
                    borderRadius: '6px',
                    border: '1px solid var(--border)',
                    backgroundColor: 'var(--surface-2)',
                    cursor: 'pointer',
                    fontSize: '12px',
                    fontWeight: 600,
                  }}
                >
                  <Upload size={13} />
                  <span>Upload Thumbnail Art</span>
                  <input
                    type="file"
                    accept="image/*"
                    style={{ display: 'none' }}
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      e.target.value = '';
                      if (!f) return;
                      void withBusy('upload_img', async () => {
                        const st = await api.uploadProjectImage(project.slug, f, 'thumbnail');
                        syncProjectMeta(st);
                        onNotify('Uploaded & selected custom Thumbnail artwork.');
                      });
                    }}
                  />
                </label>
                <label
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '6px',
                    padding: '5px 10px',
                    borderRadius: '6px',
                    border: '1px solid var(--border)',
                    backgroundColor: 'var(--surface-2)',
                    cursor: 'pointer',
                    fontSize: '12px',
                    fontWeight: 600,
                  }}
                >
                  <ImageIcon size={13} />
                  <span>Upload Video BG</span>
                  <input
                    type="file"
                    accept="image/*"
                    style={{ display: 'none' }}
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      e.target.value = '';
                      if (!f) return;
                      void withBusy('upload_video_img', async () => {
                        const st = await api.uploadProjectImage(project.slug, f, 'video');
                        syncProjectMeta(st);
                        setVideoImageMode('custom_image');
                        setVideoImageId(st.publish_config?.video_image_id || '');
                        onNotify('Uploaded separate plain In-Video background (YouTube thumbnail unchanged).');
                      });
                    }}
                  />
                </label>
              </div>
            </div>

            <StepProgress status={moodOp} />
            <StepProgress status={thumbOp} />

            {/* Real Detected Musical Mood Profile Banner */}
            {project.mood_profile && (project.mood_profile.main_mood || project.mood_profile.genre_core) && (
              <div {...stylex.props(layoutStyles.infoBox)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <div {...stylex.props(layoutStyles.rowWrap)}>
                    <strong>Detected Album Mood:</strong>
                    <Badge variant="info" label={project.mood_profile.main_mood} />
                    {project.mood_profile.genre_core && (
                      <Badge variant="neutral" label={project.mood_profile.genre_core} />
                    )}
                    {project.mood_profile.time_of_day && (
                      <Badge variant="neutral" label={project.mood_profile.time_of_day} />
                    )}
                    {project.mood_profile.energy_level && (
                      <Badge variant="neutral" label={project.mood_profile.energy_level} />
                    )}
                  </div>
                  <Badge
                    variant="neutral"
                    label={
                      project.mood_profile.source === 'audio_listen'
                        ? 'Listened to audio (0 CU)'
                        : project.mood_profile.source === 'step_c_plan'
                          ? 'From Sonic Bible'
                          : 'Album Mood'
                    }
                  />
                </div>
                {(project.mood_profile.visual_vibe || project.mood_profile.color_palette) && (
                  <div {...stylex.props(layoutStyles.smallText)} style={{ marginTop: '5px' }}>
                    {project.mood_profile.visual_vibe && (
                      <span>
                        <strong>Visual Vibe:</strong> {project.mood_profile.visual_vibe}
                      </span>
                    )}
                    {project.mood_profile.color_palette && (
                      <span>
                        {' · '}
                        <strong>Palette:</strong> {project.mood_profile.color_palette}
                      </span>
                    )}
                  </div>
                )}
              </div>
            )}

            {/* Artwork Search Source: Preset Reference Visual Similarity vs Album Mood */}
            <div {...stylex.props(layoutStyles.mutedBox)} style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
              <fieldset style={{ border: 'none', padding: 0, margin: 0 }}>
                <div {...stylex.props(layoutStyles.rowBetween)} style={{ marginBottom: '8px' }}>
                  <legend style={{ padding: 0, fontWeight: 700, fontSize: '12.5px', color: 'var(--text)' }}>
                    Artwork Search Source (Preset References vs Detected Album Mood)
                  </legend>
                  <Badge
                    variant={artworkSearchMode === 'mood' ? 'neutral' : 'info'}
                    label={
                      artworkSearchMode === 'mood'
                        ? 'Album Mood Only'
                        : artworkSearchMode === 'blend'
                          ? 'Preset + Mood'
                          : focusedRefImageUrl
                            ? 'Preset Ref (1 focused)'
                            : `Preset Refs (all ${activeThumbPreset?.reference_images?.length || 0})`
                    }
                  />
                </div>
                <div {...stylex.props(layoutStyles.rowWrap)} style={{ gap: '14px' }}>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                    <input
                      type="radio"
                      id="art-mode-preset-ref"
                      name="artwork-search-mode"
                      value="preset_ref"
                      checked={artworkSearchMode === 'preset_ref'}
                      onChange={() => setArtworkSearchMode('preset_ref')}
                    />
                    <label htmlFor="art-mode-preset-ref" style={{ cursor: 'pointer' }}>
                      Match Preset Reference Style
                    </label>
                  </span>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                    <input
                      type="radio"
                      id="art-mode-blend"
                      name="artwork-search-mode"
                      value="blend"
                      checked={artworkSearchMode === 'blend'}
                      onChange={() => setArtworkSearchMode('blend')}
                    />
                    <label htmlFor="art-mode-blend" style={{ cursor: 'pointer' }}>
                      Blend Preset Refs + Album Mood
                    </label>
                  </span>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                    <input
                      type="radio"
                      id="art-mode-mood"
                      name="artwork-search-mode"
                      value="mood"
                      checked={artworkSearchMode === 'mood'}
                      onChange={() => setArtworkSearchMode('mood')}
                    />
                    <label htmlFor="art-mode-mood" style={{ cursor: 'pointer' }}>
                      Album Mood &amp; Visual Vibe Only
                    </label>
                  </span>
                </div>
              </fieldset>

              {artworkSearchMode !== 'mood' && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px', paddingTop: '6px', borderTop: '1px solid var(--border)' }}>
      <div {...stylex.props(layoutStyles.rowBetween)}>
                    <span {...stylex.props(layoutStyles.smallText)}>
                      Active Preset: <strong>{activeThumbPreset?.label || 'No preset selected'}</strong>
                      {activeThumbPreset?.reference_images && activeThumbPreset.reference_images.length > 0
                        ? ` · Click any reference to focus on it, or leave unselected to draw variety from all ${activeThumbPreset.reference_images.length} references`
                        : ''}
                    </span>
                    <div {...stylex.props(layoutStyles.rowWrap)}>
                      {focusedRefImageUrl && (
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Use All Refs"
                          onClick={() => setFocusedRefImageUrl('')}
                        />
                      )}
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Search Similar Art"
                        icon={<Search size={12} />}
                        isLoading={busy === 'regen_images'}
                        onClick={() =>
                          withBusy('regen_images', async () => {
                            const st = await api.regenerateProject(project.slug, {
                              section: 'images',
                              thumbnail_preset_id: thumbnailPresetId || '__default__',
                              artwork_search_mode: artworkSearchMode,
                              reference_image_url: focusedRefImageUrl || undefined,
                            });
                            syncProjectMeta(st);
                            onNotify('Searched fresh stock photos matching preset visual references.');
                          })
                        }
                      />
                    </div>
                  </div>

                  {activeThumbPreset?.reference_images && activeThumbPreset.reference_images.length > 0 ? (
                    <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                      {activeThumbPreset.reference_images.map((url, idx) => {
                        const focused = focusedRefImageUrl === url;
                        return (
                          <button
                            key={url}
                            type="button"
                            onClick={() => setFocusedRefImageUrl((prev) => (prev === url ? '' : url))}
                            title={focused ? 'Click to unfocus and use all preset references' : 'Click to focus search on this reference image'}
                            style={{
                              padding: '2px',
                              borderRadius: '6px',
                              border: `2px solid ${focused ? 'var(--accent)' : 'var(--border)'}`,
                              backgroundColor: focused ? 'var(--accent-subtle)' : 'var(--surface)',
                              cursor: 'pointer',
                              lineHeight: 0,
                            }}
                          >
                            <img
                              src={url}
                              alt={`${activeThumbPreset.label} reference ${idx + 1}`}
                              style={{
                                width: '76px',
                                aspectRatio: '16/9',
                                objectFit: 'cover',
                                borderRadius: '4px',
                                display: 'block',
                              }}
                            />
                          </button>
                        );
                      })}
                    </div>
                  ) : (
                    <span {...stylex.props(layoutStyles.smallText)}>
                      Using the preset&apos;s visual art direction prompt (upload reference images in Presets tab for direct visual similarity search).
                    </span>
                  )}
                </div>
              )}

              {project.image_queries && project.image_queries.length > 0 && (
                <div {...stylex.props(layoutStyles.rowWrap)} style={{ paddingTop: '6px', borderTop: '1px solid var(--border)' }}>
                  <span {...stylex.props(layoutStyles.smallText)}>Last search queries:</span>
                  {project.image_queries.map((q) => (
                    <Badge key={q} variant="neutral" label={q} />
                  ))}
                </div>
              )}
            </div>

            {/* Separate In-Video Background Image Selector + Slideshow Toggle */}
            <div {...stylex.props(layoutStyles.mutedBox)} style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
              <fieldset style={{ border: 'none', padding: 0, margin: 0 }}>
                <div {...stylex.props(layoutStyles.rowBetween)} style={{ marginBottom: '8px' }}>
                  <legend style={{ padding: 0, fontWeight: 700, fontSize: '12.5px', color: 'var(--text)' }}>
                    In-Video Background Image (Independent from YouTube Cover Thumbnail)
                  </legend>
                  <Badge
                    variant={videoImageMode === 'thumbnail' ? 'neutral' : 'info'}
                    label={
                      videoImageMode === 'plain_same'
                        ? 'Plain Base Photo · No Text'
                        : videoImageMode === 'custom_image'
                          ? 'Different Plain Photo'
                          : 'Matches Styled Thumbnail'
                    }
                  />
                </div>
                <div {...stylex.props(layoutStyles.rowWrap)} style={{ gap: '14px' }}>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                    <input
                      type="radio"
                      id="vid-img-mode-thumbnail"
                      name="video-image-mode"
                      value="thumbnail"
                      checked={videoImageMode === 'thumbnail'}
                      onChange={() => handleChangeVideoImageMode('thumbnail')}
                    />
                    <label htmlFor="vid-img-mode-thumbnail" style={{ cursor: 'pointer' }}>
                      Match Styled Thumbnail
                    </label>
                  </span>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                    <input
                      type="radio"
                      id="vid-img-mode-plain"
                      name="video-image-mode"
                      value="plain_same"
                      checked={videoImageMode === 'plain_same'}
                      onChange={() => handleChangeVideoImageMode('plain_same')}
                    />
                    <label htmlFor="vid-img-mode-plain" style={{ cursor: 'pointer' }}>
                      Plain Base Photo (No Text Overlay)
                    </label>
                  </span>
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                    <input
                      type="radio"
                      id="vid-img-mode-custom"
                      name="video-image-mode"
                      value="custom_image"
                      checked={videoImageMode === 'custom_image'}
                      onChange={() => handleChangeVideoImageMode('custom_image')}
                    />
                    <label htmlFor="vid-img-mode-custom" style={{ cursor: 'pointer' }}>
                      Different In-Video Image (Plain)
                    </label>
                  </span>
                </div>
              </fieldset>

              {((project.tracks?.length || 0) > 1 || changeImagePerTrack) && (
                <div
                  {...stylex.props(layoutStyles.rowBetween)}
                  style={{ paddingTop: '8px', borderTop: '1px solid var(--border)' }}
                >
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '7px', fontSize: '12.5px', fontWeight: 500 }}>
                    <input
                      id="change-image-per-track"
                      type="checkbox"
                      checked={changeImagePerTrack}
                      onChange={(e) => setChangeImagePerTrack(e.target.checked)}
                    />
                    <label htmlFor="change-image-per-track" style={{ cursor: 'pointer' }}>
                      Change picture on every track change (Multi-Image Video Slideshow)
                    </label>
                  </span>
                  <Badge
                    variant={changeImagePerTrack ? 'info' : 'neutral'}
                    label={
                      changeImagePerTrack
                        ? `${videoImageIds.length > 0 ? videoImageIds.length : project.candidates?.length || 0} rotating images`
                        : 'Single 1080p Background'
                    }
                  />
                </div>
              )}
            </div>

            {/* Candidate Artwork Grid (independent Thumbnail vs In-Video BG selection) */}
            {((project.candidates && project.candidates.length > 0) || folderCandidates.length > 0) && (
              <div {...stylex.props(layoutStyles.thumbGrid)}>
                {(project.candidates || []).map((cand) => {
                  const isThumbSelected = cand.id === project.selected_image_id;
                  const isVideoSelected =
                    videoImageMode === 'custom_image'
                      ? cand.id === videoImageId
                      : isThumbSelected;
                  const inRotation = videoImageIds.length === 0 || videoImageIds.includes(cand.id);
                  return (
                    <div
                      key={cand.id}
                      style={{
                        padding: '6px',
                        borderRadius: '7px',
                        backgroundColor: 'var(--surface-2)',
                        border: `2px solid ${
                          isThumbSelected
                            ? 'var(--accent)'
                            : isVideoSelected
                              ? 'var(--info, #3b82f6)'
                              : 'var(--border)'
                        }`,
                        display: 'flex',
                        flexDirection: 'column',
                        gap: '5px',
                      }}
                    >
                      <img
                        src={`${cand.preview_url}?v=${thumbBust}`}
                        alt={cand.reason || 'Artwork candidate'}
                        style={{
                          width: '100%',
                          aspectRatio: '16/9',
                          objectFit: 'cover',
                          borderRadius: '4px',
                          display: 'block',
                        }}
                      />
                      <div style={{ display: 'flex', gap: '4px', flexWrap: 'wrap', alignItems: 'center' }}>
                        {isThumbSelected && <Badge variant="info" label="Thumbnail" />}
                        {isVideoSelected && (
                          <Badge
                            variant="success"
                            label={videoImageMode === 'thumbnail' ? 'Video (Styled)' : 'Video BG (Plain)'}
                          />
                        )}
                      </div>
                      <div style={{ fontSize: '11.5px', fontWeight: isThumbSelected ? 700 : 500, color: 'var(--text)' }}>
                        {cand.provider} ({cand.score.toFixed(0)} CTR)
                      </div>
                      <div style={{ fontSize: '10.5px', color: 'var(--text-muted)' }}>
                        {cand.photographer || 'Local artwork'}
                      </div>
                      <div style={{ display: 'flex', gap: '4px', marginTop: '2px' }}>
                        <button
                          type="button"
                          onClick={() =>
                            withBusy(`sel_thumb_${cand.id}`, async () => {
                              const st = await api.selectProjectImage(project.slug, cand.id, {
                                target: 'thumbnail',
                              });
                              syncProjectMeta(st);
                              if (
                                st.seo?.thumbnail_headline &&
                                st.seo.thumbnail_headline !== project.seo?.thumbnail_headline
                              ) {
                                setThumbHeadline(st.seo.thumbnail_headline);
                              }
                              if (
                                st.seo?.thumbnail_subtitle &&
                                st.seo.thumbnail_subtitle !== project.seo?.thumbnail_subtitle
                              ) {
                                setThumbSubtitle(st.seo.thumbnail_subtitle);
                              }
                            })
                          }
                          style={{
                            flex: 1,
                            padding: '4px 6px',
                            borderRadius: '5px',
                            border: `1px solid ${isThumbSelected ? 'var(--accent)' : 'var(--border)'}`,
                            backgroundColor: isThumbSelected ? 'var(--accent-subtle)' : 'var(--surface)',
                            color: 'var(--text)',
                            fontSize: '11px',
                            fontWeight: 600,
                            cursor: 'pointer',
                          }}
                        >
                          {isThumbSelected ? 'Thumbnail ✓' : 'Set Thumbnail'}
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            withBusy(`sel_vid_${cand.id}`, async () => {
                              const st = await api.selectProjectImage(project.slug, cand.id, {
                                target: 'video',
                              });
                              syncProjectMeta(st);
                              setVideoImageMode('custom_image');
                              setVideoImageId(cand.id);
                              onNotify('Set separate plain In-Video image (YouTube thumbnail unchanged).');
                            })
                          }
                          style={{
                            flex: 1,
                            padding: '4px 6px',
                            borderRadius: '5px',
                            border: `1px solid ${
                              videoImageMode === 'custom_image' && cand.id === videoImageId
                                ? 'var(--accent)'
                                : 'var(--border)'
                            }`,
                            backgroundColor:
                              videoImageMode === 'custom_image' && cand.id === videoImageId
                                ? 'var(--accent-subtle)'
                                : 'var(--surface)',
                            color: 'var(--text)',
                            fontSize: '11px',
                            fontWeight: 600,
                            cursor: 'pointer',
                          }}
                        >
                          {videoImageMode === 'custom_image' && cand.id === videoImageId
                            ? 'Video BG ✓'
                            : 'Set Video BG'}
                        </button>
                      </div>

                      {changeImagePerTrack && (
                        <label
                          style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: '5px',
                            fontSize: '11px',
                            paddingTop: '4px',
                            borderTop: '1px solid var(--border)',
                            cursor: 'pointer',
                          }}
                        >
                          <input
                            type="checkbox"
                            checked={inRotation}
                            onChange={(e) => {
                              const allIds = (project.candidates || []).map((c) => c.id);
                              const base = videoImageIds.length === 0 ? allIds : videoImageIds;
                              const next = e.target.checked
                                ? Array.from(new Set([...base, cand.id]))
                                : base.filter((id) => id !== cand.id);
                              setVideoImageIds(next);
                            }}
                          />
                          <span>Include in slideshow</span>
                        </label>
                      )}
                    </div>
                  );
                })}

                <button
                  type="button"
                  className="studio-folder-picker-card"
                  onClick={openCandidateFolderModal}
                >
                  <FolderOpen size={24} style={{ color: 'var(--text-muted)' }} />
                  <div style={{ fontSize: '12.5px', fontWeight: 700 }}>Browse All Candidates</div>
                  <div style={{ fontSize: '11px', color: 'var(--text-muted)', lineHeight: 1.4 }}>
                    {folderCandidates.length > 0
                      ? `${folderCandidates.length} image${folderCandidates.length === 1 ? '' : 's'} in candidates/ folder`
                      : 'Open candidates/ folder modal'}
                  </div>
                  <Badge
                    variant="neutral"
                    label={
                      folderCandidates.length > 0
                        ? `View All (${folderCandidates.length})`
                        : 'Open Folder'
                    }
                  />
                </button>
              </div>
            )}

            {/* Dynamic-Only Thumbnail Composer (No static renderer, No duration badge) */}
            <div {...stylex.props(layoutStyles.grid2)}>
              <div {...stylex.props(layoutStyles.sectionStack)}>
                <div {...stylex.props(layoutStyles.rowBetween)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>
                    Thumbnail Text (Headline &amp; Secondary Subtitle)
                  </span>
                  <Button
                    variant="secondary"
                    size="sm"
                    label={busy === 'regen_thumb_text' ? 'Generating Text...' : 'Auto-Generate Text'}
                    icon={<Sparkles size={12} />}
                    isLoading={busy === 'regen_thumb_text'}
                    onClick={() =>
                      withBusy('regen_thumb_text', async () => {
                        recordSeenThumbHeadline(thumbHeadline);
                        thumbTextRegenCountRef.current += 1;
                        const st = await api.regenerateProject(project.slug, {
                          section: 'thumbnail_text',
                          seo_preset_id: seoPresetId || '__default__',
                          thumbnail_preset_id: thumbnailPresetId || '__default__',
                          selected_title: selectedTitle || undefined,
                          avoid_headlines: [...seenThumbHeadlinesRef.current],
                          variation_seed: thumbTextRegenCountRef.current,
                        });
                        applyRegeneratedSection(st, 'thumbnail_text');
                        onNotify(
                          'Auto-generated thumbnail headline & subtitle from active SEO + Thumbnail presets.',
                        );
                      })
                    }
                  />
                </div>
                <div {...stylex.props(layoutStyles.grid2)}>
                  <label {...stylex.props(layoutStyles.field)}>
                    <span {...stylex.props(layoutStyles.fieldLabel)}>Thumbnail Headline</span>
                    <input
                      type="text"
                      value={thumbHeadline}
                      onChange={(e) => setThumbHeadline(e.target.value)}
                      placeholder="2–5 punchy words"
                    />
                  </label>
                  <label {...stylex.props(layoutStyles.field)}>
                    <span {...stylex.props(layoutStyles.fieldLabel)}>Subtitle / Mood Cue</span>
                    <input
                      type="text"
                      value={thumbSubtitle}
                      onChange={(e) => setThumbSubtitle(e.target.value)}
                      placeholder="2–5 mood words (or blank for single-line)"
                    />
                  </label>
                </div>

                <div {...stylex.props(layoutStyles.mutedBox)}>
                  <div {...stylex.props(layoutStyles.sectionStack)}>
        <div {...stylex.props(layoutStyles.rowBetween)}>
                      <div {...stylex.props(layoutStyles.rowWrap)}>
                        <span {...stylex.props(layoutStyles.fieldLabel)}>
                          Creative Direction Presets (Dynamic AI)
                        </span>
                        <Badge
                          variant={activeThumbPreset ? 'info' : 'neutral'}
                          label={
                            activeThumbPreset
                              ? `Active: ${activeThumbPreset.label}`
                              : thumbnailPresetId
                                ? `Saved: ${thumbnailPresetId}`
                                : 'Active: Default Adaptive Editorial'
                          }
                        />
                      </div>
                      {onOpenPresetsTab && (
                        <Button variant="ghost" size="sm" label="Manage / Analyze Channel" onClick={onOpenPresetsTab} />
                      )}
                    </div>
                    <div {...stylex.props(layoutStyles.rowWrap)}>
                      <button
                        type="button"
                        aria-pressed={thumbnailPresetId === ''}
                        onClick={() => {
                          userPickedThumbPresetRef.current = true;
                          seenThumbHeadlinesRef.current = [];
                          thumbTextRegenCountRef.current = 0;
                          setThumbnailPresetId('');
                          setFocusedRefImageUrl('');
                          if (thumbnailPresets.some((p) => p.prompt === thumbPrompt)) {
                            setThumbPrompt('');
                          }
                        }}
                        style={{
                          padding: '5px 10px',
                          borderRadius: '6px',
                          border: `1.5px solid ${thumbnailPresetId === '' ? 'var(--accent)' : 'var(--border)'}`,
                          backgroundColor:
                            thumbnailPresetId === '' ? 'var(--accent-subtle)' : 'var(--surface)',
                          cursor: 'pointer',
                          fontSize: '12px',
                          fontWeight: thumbnailPresetId === '' ? 700 : 500,
                        }}
                      >
                        Default Adaptive Editorial
                      </button>
                      {thumbnailPresets.map((chip) => {
                        const active = thumbnailPresetId === chip.id;
                        return (
                          <button
                            key={chip.id}
                            type="button"
                            aria-pressed={active}
                            onClick={() => {
                              userPickedThumbPresetRef.current = true;
                              seenThumbHeadlinesRef.current = [];
                              thumbTextRegenCountRef.current = 0;
                              setThumbnailPresetId(chip.id);
                              setFocusedRefImageUrl('');
                              setThumbPrompt(chip.prompt);
                            }}
                            style={{
                              padding: '5px 10px',
                              borderRadius: '6px',
                              border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                              backgroundColor: active ? 'var(--accent-subtle)' : 'var(--surface)',
                              cursor: 'pointer',
                              fontSize: '12px',
                              fontWeight: active ? 700 : 500,
                            }}
                          >
                            {chip.label}
                          </button>
                        );
                      })}
                    </div>

                    {activeThumbPreset?.reference_images &&
                      activeThumbPreset.reference_images.length > 0 && (
                        <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
                          <span {...stylex.props(layoutStyles.smallText)}>
                            Style references passed to Gemini ({activeThumbPreset.reference_images.length}):
                          </span>
                          <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
                            {activeThumbPreset.reference_images.map((url) => (
                              <img
                                key={url}
                                src={url}
                                alt={`${activeThumbPreset.label} style reference`}
                                style={{
                                  width: '86px',
                                  aspectRatio: '16/9',
                                  objectFit: 'cover',
                                  borderRadius: '4px',
                                  border: '1px solid var(--border)',
                                }}
                              />
                            ))}
                          </div>
                        </div>
                      )}

                    <StructuredPromptEditor
                      value={thumbPrompt}
                      onChange={setThumbPrompt}
                      defaultHeadline={thumbHeadline || project.name}
                      defaultSubtitle={thumbSubtitle}
                      defaultBrand={brandName}
                      activePresetLabel={
                        activeThumbPreset?.label ||
                        (thumbnailPresetId ? thumbnailPresetId : 'Default Adaptive Editorial')
                      }
                      isDrafting={busy === 'thumb_prompt'}
                      onDraftStructured={handleDraftThumbPrompt}
                    />
                  </div>
                </div>

                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Button
                    variant="secondary"
                    label={busy === 'thumb_prompt' ? 'Drafting Prompt...' : 'Draft Editable Prompt'}
                    icon={<Sparkles size={13} />}
                    isLoading={busy === 'thumb_prompt'}
                    onClick={handleDraftThumbPrompt}
                  />
                  <Button
                    variant="primary"
                    label={
                      busy === 'thumb_preview' || thumbOp?.state === 'running'
                        ? 'Composing Dynamic Thumbnail...'
                        : 'Generate Dynamic AI Thumbnail'
                    }
                    icon={<Sparkles size={13} />}
                    isLoading={busy === 'thumb_preview' || thumbOp?.state === 'running'}
                    onClick={() =>
                      withBusy('thumb_preview', async () => {
                        const st = await api.thumbnailPreview(project.slug, {
                          headline: thumbHeadline,
                          subtitle: thumbSubtitle,
                          prompt: thumbPrompt,
                          seo_preset_id: seoPresetId || '__default__',
                          thumbnail_preset_id: thumbnailPresetId || '__default__',
                          selected_title: selectedTitle || undefined,
                        });
                        syncProjectMeta(st);
                        onNotify('Dynamic AI thumbnail rendered & approved for Render/Publish!');
                      })
                    }
                  />
                </div>
              </div>

              {/* Live Preview Column: YouTube Thumbnail + In-Video Background */}
              <div {...stylex.props(layoutStyles.sectionStack)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>YouTube Cover Thumbnail (1280×720 Dynamic AI)</span>
                  <Badge
                    variant={thumbApproved ? 'success' : 'warning'}
                    icon={thumbApproved ? <CheckCircle2 size={12} /> : <AlertTriangle size={12} />}
                    label={
                      thumbApproved
                        ? 'Approved for Publish'
                        : 'Generate Dynamic Thumbnail'
                    }
                  />
                </div>
                {project.thumbnail_preview ? (
                  <img
                    src={`${project.thumbnail_preview}?v=${thumbBust}`}
                    alt="Dynamic AI thumbnail preview"
                    style={{
                      width: '100%',
                      aspectRatio: '16/9',
                      objectFit: 'cover',
                      borderRadius: '8px',
                      border: '1px solid var(--border)',
                    }}
                  />
                ) : (
                  <div
                    style={{
                      width: '100%',
                      aspectRatio: '16/9',
                      borderRadius: '8px',
                      border: '1.5px dashed var(--border-strong)',
                      backgroundColor: 'var(--surface-2)',
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'center',
                      justifyContent: 'center',
                      gap: '6px',
                      padding: '16px',
                      textAlign: 'center',
                      color: 'var(--text-muted)',
                      fontSize: '12.5px',
                    }}
                  >
                    <Sparkles size={20} />
                    <span>
                      Select your base artwork above, pick a Creative Direction, and click{' '}
                      <strong>Generate Dynamic AI Thumbnail</strong>.
                    </span>
                  </div>
                )}

                {/* In-Video Background Preview */}
                <div style={{ display: 'flex', flexDirection: 'column', gap: '6px', marginTop: '4px' }}>
      <div {...stylex.props(layoutStyles.rowBetween)}>
                    <span {...stylex.props(layoutStyles.fieldLabel)}>In-Video Visual Preview (1920×1080 MP4)</span>
                    <Badge
                      variant={videoImageMode === 'thumbnail' ? 'neutral' : 'info'}
                      label={
                        videoImageMode === 'plain_same'
                          ? 'Plain Base Photo · No Text'
                          : videoImageMode === 'custom_image'
                            ? 'Separate Plain Photo · No Text'
                            : 'Matches Styled Thumbnail'
                      }
                    />
                  </div>
                  {inVideoPreviewUrl ? (
                    <img
                      src={inVideoPreviewUrl}
                      alt="In-video background preview"
                      style={{
                        width: '100%',
                        aspectRatio: '16/9',
                        objectFit: 'cover',
                        borderRadius: '8px',
                        border: '1px solid var(--border)',
                      }}
                    />
                  ) : (
                    <div
                      style={{
                        width: '100%',
                        aspectRatio: '16/9',
                        borderRadius: '8px',
                        border: '1.5px dashed var(--border-strong)',
                        backgroundColor: 'var(--surface-2)',
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        padding: '12px',
                        textAlign: 'center',
                        color: 'var(--text-muted)',
                        fontSize: '12px',
                      }}
                    >
                      Pick or upload an image above to preview the in-video visual.
                    </div>
                  )}
                </div>

                {project.seo?.thumbnail_layout?.design_notes && (
                  <div {...stylex.props(layoutStyles.mutedBox)} style={{ fontSize: '12px' }}>
                    <strong>AI Art Direction Notes:</strong>{' '}
                    {project.seo.thumbnail_layout.design_notes}
                  </div>
                )}
              </div>
            </div>
          </div>
        </Card>
      )}

      {/* STAGE 3: SEO COPYWRITING, YOUTUBE GUARDRAILS & BROWSE/RECOMMENDED TAG OPTIMIZER */}
      {project && (
        <Card>
          <div {...stylex.props(layoutStyles.cardBody)}>
            <div {...stylex.props(layoutStyles.stepHeader)}>
              <div {...stylex.props(layoutStyles.stepTitleRow)}>
                <span {...stylex.props(layoutStyles.stepIndex)}>3</span>
                <Tag size={16} />
                <span>YouTube Copywriting, Studio Guardrails &amp; Discovery Tag Optimizer</span>
              </div>
              <Button
                variant="secondary"
                size="sm"
                label="Save SEO"
                icon={<Save size={13} />}
                isLoading={busy === 'save_seo'}
                onClick={() => withBusy('save_seo', handleSaveSEO)}
              />
            </div>

            {/* Title with live 100-char YouTube guardrail */}
            <div {...stylex.props(layoutStyles.field)}>
  <div {...stylex.props(layoutStyles.rowBetween)}>
                <label htmlFor="yt-title-input" {...stylex.props(layoutStyles.fieldLabel)}>
                  Video Title (YouTube Studio max: 100 chars, no &lt; or &gt;)
                </label>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Badge
                    variant={titleInvalid ? 'error' : titleRunes > 88 ? 'warning' : 'success'}
                    label={
                      titleBadAngles
                        ? `${titleRunes} / ${YT_TITLE_MAX} · Remove < >`
                        : `${titleRunes} / ${YT_TITLE_MAX} chars`
                    }
                  />
                  <select
                    aria-label="YouTube Copywriting Preset"
                    value={seoPresetId}
                    onChange={(e) => {
                      userPickedSeoPresetRef.current = true;
                      seenTitlesRef.current = [];
                      titleRegenCountRef.current = 0;
                      seenThumbHeadlinesRef.current = [];
                      thumbTextRegenCountRef.current = 0;
                      setSeoPresetId(e.target.value);
                    }}
                    style={{ maxWidth: '230px', fontSize: '12px' }}
                  >
                    <option value="">-- Default YouTube SEO --</option>
                    {seoPresetId && !seoPresets.some((p) => p.id === seoPresetId) && (
                      <option value={seoPresetId}>Saved SEO Preset ({seoPresetId})</option>
                    )}
                    {seoPresets.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.label}
                      </option>
                    ))}
                  </select>
                  <Button
                    variant="ghost"
                    size="sm"
                    label="Regenerate Titles"
                    icon={<RefreshCw size={12} />}
                    isLoading={busy === 'regen_titles'}
                    onClick={() =>
                      withBusy('regen_titles', async () => {
                        recordSeenTitles(project.seo?.title_options, selectedTitle);
                        titleRegenCountRef.current += 1;
                        const st = await api.regenerateProject(project.slug, {
                          section: 'titles',
                          seo_preset_id: seoPresetId || '__default__',
                          thumbnail_preset_id: thumbnailPresetId || '__default__',
                          avoid_titles: [...seenTitlesRef.current],
                          thumbnail_headline: thumbHeadline || undefined,
                          thumbnail_subtitle: thumbSubtitle || undefined,
                          thumbnail_prompt: thumbPrompt || undefined,
                          variation_seed: titleRegenCountRef.current,
                        });
                        applyRegeneratedSection(st, 'titles');
                      })
                    }
                  />
                </div>
              </div>
              {project.seo?.title_options && project.seo.title_options.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '4px' }}>
                  <span {...stylex.props(layoutStyles.smallText)}>
                    {project.seo.title_options.length} creative title variations (click any to apply):
                  </span>
                  <div {...stylex.props(layoutStyles.rowWrap)}>
                    {project.seo.title_options.map((opt, idx) => {
                      const active = selectedTitle === opt;
                      return (
                        <button
                          key={`${idx}-${opt}`}
                          type="button"
                          onClick={() => setSelectedTitle(opt)}
                          style={{
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: '6px',
                            padding: '5px 9px',
                            borderRadius: '6px',
                            border: `1.5px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                            backgroundColor: active ? 'var(--accent-subtle)' : 'var(--surface-2)',
                            cursor: 'pointer',
                            fontSize: '12px',
                            textAlign: 'left',
                          }}
                        >
                          <span
                            style={{
                              fontSize: '10.5px',
                              fontWeight: 700,
                              color: active ? 'var(--accent)' : 'var(--text-muted)',
                            }}
                          >
                            {idx + 1}
                          </span>
                          <span>{opt}</span>
                          <span style={{ fontSize: '10.5px', color: 'var(--text-muted)' }}>
                            {countRunes(opt)}c
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}
              <input
                id="yt-title-input"
                type="text"
                maxLength={100}
                aria-invalid={titleInvalid}
                aria-describedby="yt-title-guard"
                value={selectedTitle}
                onChange={(e) => setSelectedTitle(e.target.value)}
              />
              <span id="yt-title-guard" {...stylex.props(layoutStyles.smallText)}>
                {titleBadAngles
                  ? 'YouTube Studio forbids < and > angle brackets in titles (backend strips automatically on save).'
                  : 'Ideal mobile/homepage CTR range: 52–78 characters.'}
              </span>
            </div>

            {/* Description with live 5000-char YouTube guardrail */}
            <div {...stylex.props(layoutStyles.field)}>
  <div {...stylex.props(layoutStyles.rowBetween)}>
                <label htmlFor="yt-desc-input" {...stylex.props(layoutStyles.fieldLabel)}>
                  Description (YouTube Studio max: 5,000 chars, no URLs or &lt; &gt;)
                </label>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Badge
                    variant={descInvalid ? 'error' : descRunes > 4750 ? 'warning' : 'neutral'}
                    label={
                      descBadAngles
                        ? `${descRunes} / ${YT_DESC_MAX} · Remove < >`
                        : `${descRunes} / ${YT_DESC_MAX} chars`
                    }
                  />
                  <Button
                    variant="ghost"
                    size="sm"
                    label="Regenerate Description"
                    isLoading={busy === 'regen_description'}
                    onClick={() =>
                      withBusy('regen_description', async () => {
                        const st = await api.regenerateProject(project.slug, {
                          section: 'description',
                          seo_preset_id: seoPresetId || '__default__',
                          selected_title: selectedTitle || undefined,
                        });
                        applyRegeneratedSection(st, 'description');
                      })
                    }
                  />
                </div>
              </div>
              <textarea
                id="yt-desc-input"
                rows={7}
                aria-invalid={descInvalid}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
            </div>

            {/* Tags (Exact 500-char Quoted Guardrail + Browse & Recommended Optimizer) + Comment */}
            <div {...stylex.props(layoutStyles.grid2)}>
              <div {...stylex.props(layoutStyles.field)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <label htmlFor="yt-tags-input" {...stylex.props(layoutStyles.fieldLabel)}>
                    Tags (YouTube 500-char quoted budget)
                  </label>
                  <Badge
                    variant={tagsInvalid ? 'error' : tagsQuotaCount > 460 ? 'warning' : 'success'}
                    label={
                      tagsBadAngles
                        ? `${tagsQuotaCount} / ${YT_TAGS_MAX} · Remove < >`
                        : `${tagsQuotaCount} / ${YT_TAGS_MAX} YT chars`
                    }
                  />
                </div>
                <textarea
                  id="yt-tags-input"
                  rows={3}
                  aria-invalid={tagsInvalid}
                  aria-describedby="yt-tags-guard"
                  value={tagsCSV}
                  onChange={(e) => setTagsCSV(e.target.value)}
                  placeholder="ambient jazz, focus music, late night study playlist..."
                />
                <span id="yt-tags-guard" {...stylex.props(layoutStyles.smallText)}>
                  Includes YouTube Studio&apos;s exact +2 quote overhead for multi-word tags + commas.
                </span>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <Button
                    variant="primary"
                    size="sm"
                    label={
                      busy === 'optimize_tags'
                        ? 'Optimizing...'
                        : 'Optimize Tags (Browse & Recommended)'
                    }
                    icon={<Sparkles size={12} />}
                    isLoading={busy === 'optimize_tags'}
                    onClick={() =>
                      withBusy('optimize_tags', async () => {
                        const st = await api.regenerateProject(project.slug, {
                          section: 'optimize_tags',
                          seo_preset_id: seoPresetId || '__default__',
                        });
                        applyRegeneratedSection(st, 'optimize_tags');
                        onNotify('Optimized tags for YouTube Homepage Browse & Suggested Video discovery!');
                      })
                    }
                  />
                  <Button
                    variant="ghost"
                    size="sm"
                    label="Regenerate Tags"
                    isLoading={busy === 'regen_tags'}
                    onClick={() =>
                      withBusy('regen_tags', async () => {
                        const st = await api.regenerateProject(project.slug, {
                          section: 'tags',
                          seo_preset_id: seoPresetId || '__default__',
                        });
                        applyRegeneratedSection(st, 'tags');
                      })
                    }
                  />
                </div>

                <label {...stylex.props(layoutStyles.field)} style={{ marginTop: '6px' }}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Hashtags (max 3)</span>
                  <input
                    type="text"
                    value={hashtagsCSV}
                    onChange={(e) => setHashtagsCSV(e.target.value)}
                    placeholder="#InstrumentalMix, #FocusMusic, #LateNightVibes"
                  />
                </label>
              </div>

              <div {...stylex.props(layoutStyles.field)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <span {...stylex.props(layoutStyles.fieldLabel)}>Pinned First Comment</span>
                  <Button
                    variant="ghost"
                    size="sm"
                    label="Regenerate Comment"
                    isLoading={busy === 'regen_comment'}
                    onClick={() =>
                      withBusy('regen_comment', async () => {
                        const st = await api.regenerateProject(project.slug, {
                          section: 'comment',
                          seo_preset_id: seoPresetId || '__default__',
                        });
                        applyRegeneratedSection(st, 'comment');
                      })
                    }
                  />
                </div>
                <textarea
                  rows={5}
                  value={pinnedComment}
                  onChange={(e) => setPinnedComment(e.target.value)}
                />
              </div>
            </div>
          </div>
        </Card>
      )}

      {/* STAGE 4: PUBLISH CONFIGURATION & FIXED 4-OPTION ACTION BAR */}
      {project && (
        <Card>
          <div {...stylex.props(layoutStyles.cardBody)}>
            <div {...stylex.props(layoutStyles.stepHeader)}>
              <div {...stylex.props(layoutStyles.stepTitleRow)}>
                <span {...stylex.props(layoutStyles.stepIndex)}>4</span>
                <Rocket size={16} />
                <span>Render &amp; Publish to YouTube</span>
              </div>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                {renderOp && renderOp.state !== 'idle' && <StepStatusPill status={renderOp} />}
                {pubOp && pubOp.state !== 'idle' && <StepStatusPill status={pubOp} />}
              </div>
            </div>

            <StepProgress status={renderOp} />
            <StepProgress status={pubOp} />

            {!thumbApproved && (
              <div {...stylex.props(layoutStyles.warnBox)}>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <AlertTriangle size={14} />
                  <span>
                    {canRenderPlainVideo ? (
                      <>
                        <strong>Plain In-Video Render Ready:</strong> You can run <strong>Render Only</strong> now with your plain image; generate &amp; approve a Dynamic AI thumbnail in Stage 2 before publishing to YouTube.
                      </>
                    ) : (
                      <>
                        <strong>Dynamic AI Thumbnail Required:</strong> Generate and approve a Dynamic AI thumbnail in Stage 2 before rendering or publishing (or switch In-Video Background to a plain image for Render Only).
                      </>
                    )}
                  </span>
                </div>
              </div>
            )}

            {hasRetryableError && (
              <div {...stylex.props(layoutStyles.errBox)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontWeight: 600 }}>
                    <AlertTriangle size={14} />
                    <span>
                      {project.failed_stage === 'studio_enhance'
                        ? 'Video uploaded, but YouTube Studio enhancements reported an error.'
                        : project.failed_stage === 'publish'
                          ? 'Upload failed (MP4 is already rendered and preserved).'
                          : 'Render failed or interrupted.'}
                      {rawLastError ? ` — ${rawLastError.slice(0, 160)}` : ''}
                    </span>
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '8px', flexShrink: 0 }}>
                    {/invalid_grant|expired or revoked|not authenticated|\/api\/auth\/youtube\/start/i.test(rawLastError) && (
                      <a
                        href="/api/auth/youtube/start"
                        target="_blank"
                        rel="noreferrer"
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          padding: '5px 10px',
                          borderRadius: '6px',
                          backgroundColor: 'var(--accent)',
                          color: '#fff',
                          fontSize: '12px',
                          fontWeight: 600,
                          textDecoration: 'none',
                        }}
                      >
                        Reconnect YouTube OAuth
                      </a>
                    )}
                    <Button
                      variant="ghost"
                      size="sm"
                      label="Reset Session to 0"
                      icon={<RotateCcw size={12} />}
                      isLoading={busy === 'reset_all'}
                      onClick={() =>
                        withBusy('reset_all', async () => {
                          const st = await api.resetProject(project.slug, 'all');
                          hydrateProject(st);
                          await onReloadProjects();
                          onNotify(`Reset "${project.name}" session to 0 (tracks preserved).`);
                        })
                      }
                    />
                  </div>
                </div>
              </div>
            )}

            {project.video_ready && (
              <div {...stylex.props(layoutStyles.okBox)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <span>
                    <strong>Rendered MP4 Ready:</strong>{' '}
                    {project.video_size_mb ? `${project.video_size_mb} MB` : 'Ready'} ·{' '}
                    <strong>Publish Only</strong> unlocked
                  </span>
                  {project.video_preview_url && (
                    <a href={project.video_preview_url} target="_blank" rel="noreferrer" style={{ fontWeight: 600 }}>
                      Preview MP4
                    </a>
                  )}
                </div>
              </div>
            )}

            <ChannelSchedulePanel
              schedule={channelSchedule}
              loading={scheduleLoading}
              onRefresh={handleRefreshChannelSchedule}
              candidateTimes={scheduleCandidateTimes}
            />

            <div {...stylex.props(layoutStyles.grid3)}>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Visibility</span>
                <select
                  value={scheduleAtLocal ? 'private' : privacyStatus}
                  disabled={Boolean(scheduleAtLocal)}
                  onChange={(e) =>
                    setPrivacyStatus(e.target.value as 'private' | 'unlisted' | 'public')
                  }
                >
                  <option value="private">Private (Default Draft)</option>
                  <option value="unlisted">Unlisted</option>
                  <option value="public">Public</option>
                </select>
              </label>

              <div {...stylex.props(layoutStyles.field)}>
    <div {...stylex.props(layoutStyles.rowBetween)}>
                  <label htmlFor="yt-schedule-utc" {...stylex.props(layoutStyles.fieldLabel)}>
                    Schedule Publish (UTC, publishAt)
                  </label>
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: '8px' }}>
                    <button
                      type="button"
                      disabled={busy === 'suggest_utc'}
                      onClick={() =>
                        withBusy('suggest_utc', async () => {
                          const res = await api.suggestScheduleUTC({
                            slug: project.slug,
                            count: 1,
                            time_range: scheduleTimeRange,
                            start_hour: customStartHour,
                            end_hour: customEndHour,
                          });
                          if (res.schedule) setChannelSchedule(res.schedule);
                          const list = res.suggestions || [];
                          setUtcSuggestions(list);
                          if (list[0]) {
                            setScheduleAtLocal(toUTCDateTimeInput(list[0].publish_at));
                            onNotify(`Suggested UTC release: ${list[0].utc_label} (${list[0].reason})`);
                          }
                        })
                      }
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: '4px',
                        border: 'none',
                        background: 'transparent',
                        color: 'var(--accent)',
                        cursor: 'pointer',
                        fontSize: '11.5px',
                        fontWeight: 600,
                        padding: 0,
                      }}
                    >
                      <Clock size={12} />
                      <span>{busy === 'suggest_utc' ? 'Suggesting...' : 'Suggest Time (UTC)'}</span>
                    </button>
                    <button
                      type="button"
                      disabled={busy === 'suggest_utc'}
                      onClick={() => {
                        const nextRange = nextScheduleTimeRange(scheduleTimeRange);
                        setScheduleTimeRange(nextRange);
                        void withBusy('suggest_utc', async () => {
                          const res = await api.suggestScheduleUTC({
                            slug: project.slug,
                            count: 1,
                            time_range: nextRange,
                          });
                          if (res.schedule) setChannelSchedule(res.schedule);
                          const list = res.suggestions || [];
                          setUtcSuggestions(list);
                          if (list[0]) {
                            setScheduleAtLocal(toUTCDateTimeInput(list[0].publish_at));
                            onNotify(
                              `Switched to ${list[0].range_label || nextRange}: ${list[0].utc_label}`,
                            );
                          }
                        });
                      }}
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: '3px',
                        border: 'none',
                        background: 'transparent',
                        color: 'var(--text-muted)',
                        cursor: 'pointer',
                        fontSize: '11px',
                        fontWeight: 600,
                        padding: 0,
                      }}
                    >
                      <RefreshCw size={11} />
                      <span>Another Range</span>
                    </button>
                  </div>
                </div>

                <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', alignItems: 'center' }}>
                  <select
                    aria-label="Recommendation Time Range"
                    value={scheduleTimeRange}
                    onChange={(e) => {
                      const nextRange = e.target.value as ScheduleTimeRange;
                      setScheduleTimeRange(nextRange);
                      void withBusy('suggest_utc', async () => {
                        const res = await api.suggestScheduleUTC({
                          slug: project.slug,
                          count: 1,
                          time_range: nextRange,
                          start_hour: customStartHour,
                          end_hour: customEndHour,
                        });
                        if (res.schedule) setChannelSchedule(res.schedule);
                        const list = res.suggestions || [];
                        setUtcSuggestions(list);
                        if (list[0]) {
                          setScheduleAtLocal(toUTCDateTimeInput(list[0].publish_at));
                        }
                      });
                    }}
                    style={{ flex: '1 1 160px', fontSize: '12px' }}
                  >
                    {SCHEDULE_TIME_RANGE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                  </select>
                  {scheduleTimeRange === 'custom' && (
                    <div style={{ display: 'inline-flex', alignItems: 'center', gap: '4px', fontSize: '11.5px' }}>
                      <select
                        aria-label="Custom range start UTC hour"
                        value={customStartHour}
                        onChange={(e) => setCustomStartHour(Number(e.target.value))}
                        style={{ width: '74px', fontSize: '11.5px' }}
                      >
                        {Array.from({ length: 24 }, (_, h) => (
                          <option key={h} value={h}>
                            {String(h).padStart(2, '0')}:00
                          </option>
                        ))}
                      </select>
                      <span>–</span>
                      <select
                        aria-label="Custom range end UTC hour"
                        value={customEndHour}
                        onChange={(e) => setCustomEndHour(Number(e.target.value))}
                        style={{ width: '74px', fontSize: '11.5px' }}
                      >
                        {Array.from({ length: 24 }, (_, h) => (
                          <option key={h} value={h}>
                            {String(h).padStart(2, '0')}:00
                          </option>
                        ))}
                      </select>
                    </div>
                  )}
                </div>

                <input
                  id="yt-schedule-utc"
                  type="datetime-local"
                  aria-describedby="yt-schedule-utc-help"
                  value={scheduleAtLocal}
                  onChange={(e) => setScheduleAtLocal(e.target.value)}
                />
                <span id="yt-schedule-utc-help" {...stylex.props(layoutStyles.smallText)}>
                  {scheduleAtLocal
                    ? `Local equivalent: ${formatLocalFromUTC(scheduleAtLocal)}`
                    : 'Enter UTC time (GMT+0) or click Suggest Time (UTC).'}
                </span>
                {scheduleConflicts.length > 0 && (
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      gap: '6px',
                      padding: '5px 8px',
                      borderRadius: '5px',
                      backgroundColor: 'rgba(239, 68, 68, 0.12)',
                      border: '1px solid rgba(239, 68, 68, 0.45)',
                      fontSize: '11px',
                      color: 'var(--text)',
                    }}
                  >
                    <span>
                      Within 3h of:{' '}
                      {scheduleConflicts
                        .map((c) => `${c.title} (${c.utc_label})`)
                        .join(', ')}
                    </span>
                    <button
                      type="button"
                      onClick={() =>
                        void withBusy('suggest_utc', async () => {
                          const res = await api.suggestScheduleUTC({
                            slug: project.slug,
                            count: 1,
                            time_range: scheduleTimeRange,
                            start_hour: customStartHour,
                            end_hour: customEndHour,
                          });
                          if (res.schedule) setChannelSchedule(res.schedule);
                          const list = res.suggestions || [];
                          setUtcSuggestions(list);
                          if (list[0]) {
                            setScheduleAtLocal(toUTCDateTimeInput(list[0].publish_at));
                          }
                        })
                      }
                      style={{
                        border: 'none',
                        background: 'transparent',
                        color: 'var(--accent)',
                        cursor: 'pointer',
                        fontWeight: 700,
                        fontSize: '11px',
                        flexShrink: 0,
                        padding: 0,
                      }}
                    >
                      Pick Free Slot
                    </button>
                  </div>
                )}
                {utcSuggestions.length > 0 && (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: '4px', marginTop: '4px' }}>
                    {utcSuggestions.map((s) => {
                      const val = toUTCDateTimeInput(s.publish_at);
                      const active = scheduleAtLocal === val;
                      return (
                        <button
                          key={s.publish_at}
                          type="button"
                          onClick={() => setScheduleAtLocal(val)}
                          style={{
                            textAlign: 'left',
                            padding: '5px 7px',
                            borderRadius: '5px',
                            border: `1px solid ${active ? 'var(--accent)' : 'var(--border)'}`,
                            backgroundColor: active ? 'var(--accent-subtle)' : 'var(--surface-2)',
                            fontSize: '11px',
                            cursor: 'pointer',
                            display: 'flex',
                            flexDirection: 'column',
                            gap: '2px',
                          }}
                        >
                          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '6px' }}>
                            <strong>{s.utc_label}</strong>
                            {s.range_label && (
                              <span style={{ color: 'var(--accent)', fontSize: '10px', fontWeight: 600 }}>
                                {s.range_label}
                              </span>
                            )}
                          </div>
                          <span style={{ color: 'var(--text-muted)' }}>
                            Local: {formatLocalFromUTC(s.publish_at)} · {s.reason}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>

              <div {...stylex.props(layoutStyles.field)}>
                <label htmlFor="yt-playlist-select" {...stylex.props(layoutStyles.fieldLabel)}>
                  Playlist
                </label>
                <div {...stylex.props(layoutStyles.rowWrap)}>
                  <select
                    id="yt-playlist-select"
                    value={playlistId}
                    onChange={(e) => setPlaylistId(e.target.value)}
                    style={{ flex: 1 }}
                  >
                    <option value="">-- Optional Playlist --</option>
                    {playlistId &&
                      !(playlists?.playlists || []).some((pl) => pl.id === playlistId) && (
                        <option value={playlistId}>Saved Playlist ({playlistId})</option>
                      )}
                    {(playlists?.playlists || []).map((pl) => {
                      const metaParts: string[] = [];
                      if (typeof pl.item_count === 'number') metaParts.push(`${pl.item_count} videos`);
                      if (pl.privacy_status) metaParts.push(pl.privacy_status);
                      const suffix = metaParts.length > 0 ? ` (${metaParts.join(', ')})` : '';
                      return (
                        <option key={pl.id} value={pl.id}>
                          {pl.title}
                          {suffix}
                        </option>
                      );
                    })}
                  </select>
                  <Button
                    variant="secondary"
                    size="sm"
                    label="Sync"
                    isLoading={busy === 'sync_playlists'}
                    onClick={() =>
                      withBusy('sync_playlists', async () => {
                        const cat = await api.getPlaylists(true);
                        setPlaylists(cat);
                        const count = cat.playlists?.length || 0;
                        if (count === 0) {
                          onNotify('Connected to YouTube, but 0 playlists exist on this channel yet.');
                        } else {
                          onNotify(`Synced ${count} YouTube playlist(s).`);
                        }
                      })
                    }
                  />
                </div>
                {playlists !== null && (playlists.playlists?.length || 0) === 0 && (
                  <span {...stylex.props(layoutStyles.smallText)}>
                    0 playlists found on this YouTube channel. Create one in YouTube Studio and click Sync.
                  </span>
                )}
              </div>
            </div>

            <div {...stylex.props(layoutStyles.grid3)}>
              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Video Language (Bahasa video)</span>
                <select
                  value={videoLanguage}
                  onChange={(e) => setVideoLanguage(e.target.value)}
                >
                  <option value="en">English / Inggris (Default)</option>
                  <option value="id">Indonesian / Indonesia</option>
                  <option value="none">Not set</option>
                </select>
              </label>

              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Paid Promotion (Promosi berbayar)</span>
                <select
                  value={paidPromotion ? 'yes' : 'no'}
                  onChange={(e) => setPaidPromotion(e.target.value === 'yes')}
                >
                  <option value="no">No — Tidak menyertakan promosi berbayar</option>
                  <option value="yes">Yes — Menyertakan promosi berbayar</option>
                </select>
              </label>

              <label {...stylex.props(layoutStyles.field)}>
                <span {...stylex.props(layoutStyles.fieldLabel)}>Comment Moderation (Moderasi Komentar)</span>
                <select
                  value={commentModeration}
                  onChange={(e) =>
                    setCommentModeration(
                      e.target.value as 'standard' | 'none' | 'strict' | 'hold_all',
                    )
                  }
                >
                  <option value="standard">Standard / Standar (Default)</option>
                  <option value="none">None / Tidak ada</option>
                  <option value="strict">Strict / Ketat</option>
                  <option value="hold_all">Hold all / Tahan semua</option>
                </select>
              </label>
            </div>

            <div {...stylex.props(layoutStyles.rowBetween)}>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                  <input
                    type="checkbox"
                    checked={aiDisclosure}
                    onChange={(e) => setAIDisclosure(e.target.checked)}
                  />
                  <span>AI Disclosure</span>
                </label>
                <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '12.5px' }}>
                  <input
                    type="checkbox"
                    checked={saveToDrivePub}
                    onChange={(e) => setSaveToDrivePub(e.target.checked)}
                  />
                  <span>Backup album to Drive</span>
                </label>
                {!tools?.youtube_token ? (
                  <a href="/api/auth/youtube/start" target="_blank" rel="noreferrer" style={{ fontSize: '12px' }}>
                    Connect YouTube OAuth
                  </a>
                ) : (
                  <span style={{ display: 'inline-flex', alignItems: 'center', gap: '6px' }}>
                    <Badge variant="success" label="YouTube OAuth OK" />
                    <a href="/api/auth/youtube/start" target="_blank" rel="noreferrer" style={{ fontSize: '12px' }}>
                      Reconnect
                    </a>
                  </span>
                )}
                <Button
                  variant="ghost"
                  size="sm"
                  label={tools?.rod_profile ? 'Studio Browser Ready' : 'Connect YouTube Studio'}
                  onClick={() =>
                    withBusy('studio_conn', async () => {
                      await api.connectStudio();
                      onNotify('Opened Chrome YouTube Studio login session.');
                    })
                  }
                />
              </div>

              <Button
                variant="ghost"
                size="sm"
                label="Add to Schedule Queue"
                icon={<Calendar size={13} />}
                isLoading={busy === 'add_queue'}
                onClick={() =>
                  withBusy('add_queue', async () => {
                    const cfg = buildPublishConfig();
                    await api.addQueueJob({
                      type: 'youtube_publish',
                      project_slug: project.slug,
                      album_name: project.name,
                      run_at: cfg.schedule_at || new Date().toISOString(),
                      publish_at: cfg.schedule_at,
                      publish_config: cfg,
                    });
                    onNotify(`Scheduled "${project.name}" in Multi-Album Queue.`);
                  })
                }
              />
            </div>

            {/* FIXED 4-OPTION YOUTUBE DRAFTING ACTION BAR */}
            <div className="yt-action-bar" role="group" aria-label="YouTube Render and Publish Actions">
              {/* Option 1: Render Only (or Cancel while rendering) */}
              {isRenderRunning ? (
                <Button
                  variant="destructive"
                  label={
                    renderOp && renderOp.progress > 0
                      ? `Cancel Render (${renderOp.progress.toFixed(0)}%)`
                      : 'Cancel Render'
                  }
                  icon={<X size={14} />}
                  isLoading={busy === 'cancel_render'}
                  onClick={() =>
                    withBusy('cancel_render', async () => {
                      await api.cancelProject(project.slug);
                      const st = await api.getProject(project.slug);
                      syncProjectMeta(st);
                      await onReloadProjects();
                      onNotify(`Cancelled active render for "${project.name}".`);
                    })
                  }
                />
              ) : (
                <Button
                  variant="secondary"
                  label="1. Render Only"
                  icon={<Film size={14} />}
                  isLoading={busy === 'render_only'}
                  isDisabled={!project.master_audio_path || (!thumbApproved && !canRenderPlainVideo) || isAnyRunning}
                  onClick={() =>
                    withBusy('render_only', async () => {
                      await api.renderProject(project.slug, buildPublishConfig());
                      onNotify(`Started 1080p MP4 render for "${project.name}".`);
                    })
                  }
                />
              )}

              {/* Option 2: Render & Publish */}
              <Button
                variant="primary"
                label={busy === 'publish' || pubOp?.state === 'running' ? 'Rendering & Publishing...' : '2. Render & Publish'}
                icon={<Rocket size={14} />}
                isLoading={busy === 'publish' || (pubOp?.state === 'running' && project.last_action === 'render_and_publish')}
                isDisabled={!project.master_audio_path || !thumbApproved || isAnyRunning}
                onClick={() =>
                  withBusy('publish', async () => {
                    await api.publishProject(project.slug, buildPublishConfig());
                    onNotify(`Started MP4 render & YouTube publish for "${project.name}".`);
                  })
                }
              />

              {/* Option 3: Publish Only (always visible, disabled until MP4 ready) */}
              <Button
                variant={project.video_ready ? 'primary' : 'secondary'}
                label={project.video_ready ? '3. Publish Only (MP4 Ready)' : '3. Publish Only (Render First)'}
                icon={<Upload size={14} />}
                isLoading={busy === 'publish_only'}
                isDisabled={!project.video_ready || !thumbApproved || isAnyRunning}
                onClick={() =>
                  withBusy('publish_only', async () => {
                    await api.publishProjectOnly(project.slug, buildPublishConfig());
                    onNotify(`Started standalone YouTube publish for "${project.name}".`);
                  })
                }
              />

              {/* Option 4: Smart Retry Failed Step (activates on error/interruption) */}
              <Button
                variant={hasRetryableError ? 'destructive' : 'secondary'}
                label={`4. ${smartRetryLabel}`}
                icon={<RotateCcw size={14} />}
                isLoading={busy === 'retry'}
                isDisabled={!hasRetryableError || isAnyRunning}
                onClick={() =>
                  withBusy('retry', async () => {
                    await api.retryProject(project.slug, buildPublishConfig());
                    onNotify(`Triggered smart recovery (${smartRetryLabel}) for "${project.name}".`);
                  })
                }
              />
            </div>

            {project.youtube_url && (
              <div {...stylex.props(layoutStyles.okBox)}>
                Published:{' '}
                <a href={project.youtube_url} target="_blank" rel="noreferrer">
                  {project.youtube_url}
                </a>
                {project.studio_report && (
                  <div style={{ marginTop: '4px' }}>
                    Studio: AI Disclosure ({project.studio_report.disclosure_status}) · End Screen (
                    {project.studio_report.end_screen_status}) · Pin (
                    {project.studio_report.pin_comment_status}) · Schedule (
                    {project.studio_report.schedule_status})
                    {project.studio_report.video_language_status
                      ? ` · Lang (${project.studio_report.video_language_status})`
                      : ''}
                    {project.studio_report.paid_promo_status
                      ? ` · Paid Promo (${project.studio_report.paid_promo_status})`
                      : ''}
                    {project.studio_report.comment_moderation_status
                      ? ` · Moderation (${project.studio_report.comment_moderation_status})`
                      : ''}
                  </div>
                )}
              </div>
            )}
          </div>
        </Card>
      )}

      {/* Native Modal Dialog: Browse All Candidate Images in Folder */}
      <dialog
        ref={candidateFolderDialogRef}
        className="studio-dialog studio-dialog-wide"
        aria-labelledby={candModalTitleId}
        {...({ closedby: 'any' } as Record<string, string>)}
      >
        <div {...stylex.props(layoutStyles.sectionStack)} style={{ gap: '12px' }}>
          <div {...stylex.props(layoutStyles.rowBetween)}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '2px' }}>
              <div {...stylex.props(layoutStyles.rowWrap)}>
                <h1 id={candModalTitleId} style={{ margin: 0, fontSize: '17px', fontWeight: 700 }}>
                  All Candidates in Folder
                </h1>
                <Badge variant="info" label={`${filteredFolderCandidates.length} / ${folderCandidates.length}`} />
              </div>
              {folderPathLabel && (
                <span {...stylex.props(layoutStyles.smallText)} style={{ fontFamily: 'ui-monospace, monospace', fontSize: '11px' }}>
                  {folderPathLabel}
                </span>
              )}
            </div>
            <div {...stylex.props(layoutStyles.rowWrap)}>
              <Button
                variant="ghost"
                size="sm"
                label={folderLoading ? 'Refreshing...' : 'Refresh'}
                icon={<RefreshCw size={12} />}
                isLoading={folderLoading}
                onClick={() => project && void loadFolderCandidates(project.slug)}
              />
              <Button
                variant="secondary"
                size="sm"
                label="Close"
                icon={<X size={13} />}
                onClick={closeCandidateFolderModal}
              />
            </div>
          </div>

          <div {...stylex.props(layoutStyles.field)}>
            <label htmlFor={candModalFilterId} className="sr-only">
              Filter candidate files
            </label>
            <input
              id={candModalFilterId}
              type="search"
              autoFocus
              value={folderFilter}
              onChange={(e) => setFolderFilter(e.target.value)}
              placeholder="Filter by filename, provider (unsplash / pexels / local), or photographer..."
            />
          </div>

          {filteredFolderCandidates.length === 0 ? (
            <div {...stylex.props(layoutStyles.mutedBox)} style={{ textAlign: 'center', padding: '24px' }}>
              <span {...stylex.props(layoutStyles.smallText)}>
                {folderLoading
                  ? 'Scanning candidates/ folder...'
                  : folderCandidates.length === 0
                    ? 'No image files found in this project’s candidates/ folder yet.'
                    : 'No candidate images match your filter.'}
              </span>
            </div>
          ) : (
            <div {...stylex.props(layoutStyles.thumbGrid)}>
              {filteredFolderCandidates.map((item) => {
                const isThumb =
                  item.is_thumbnail ||
                  (project?.selected_image_id ? project.selected_image_id === item.candidate_id : false);
                const isVideoBG =
                  item.is_video_bg ||
                  (videoImageMode === 'custom_image'
                    ? videoImageId === item.candidate_id
                    : isThumb);
                const sizeKB = Math.max(1, Math.round(item.size_bytes / 1024));
                return (
                  <div
                    key={item.filename}
                    style={{
                      padding: '7px',
                      borderRadius: '7px',
                      backgroundColor: 'var(--surface-2)',
                      border: `2px solid ${
                        isThumb
                          ? 'var(--accent)'
                          : isVideoBG
                            ? 'var(--info, #3b82f6)'
                            : 'var(--border)'
                      }`,
                      display: 'flex',
                      flexDirection: 'column',
                      gap: '5px',
                    }}
                  >
                    <img
                      loading="lazy"
                      src={`${item.preview_url}?v=${thumbBust}`}
                      alt={item.reason || item.filename}
                      style={{
                        width: '100%',
                        aspectRatio: '16/9',
                        objectFit: 'cover',
                        borderRadius: '4px',
                        display: 'block',
                      }}
                    />
                    <div style={{ display: 'flex', gap: '4px', flexWrap: 'wrap', alignItems: 'center' }}>
                      {isThumb && <Badge variant="info" label="Thumbnail" />}
                      {isVideoBG && <Badge variant="success" label="Video BG" />}
                      <Badge
                        variant="neutral"
                        label={item.in_pool ? 'In Picker' : 'In Folder'}
                      />
                    </div>
                    <div
                      title={item.filename}
                      style={{
                        fontSize: '11.5px',
                        fontWeight: 600,
                        color: 'var(--text)',
                        overflow: 'hidden',
                        textOverflow: 'ellipsis',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      {item.filename}
                    </div>
                    <div style={{ fontSize: '10.5px', color: 'var(--text-muted)' }}>
                      {item.provider}
                      {item.score ? ` · ${item.score.toFixed(0)} CTR` : ''}
                      {` · ${sizeKB} KB`}
                    </div>
                    {item.photographer && (
                      <div
                        style={{
                          fontSize: '10.5px',
                          color: 'var(--text-muted)',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {item.photographer}
                      </div>
                    )}
                    <div style={{ display: 'flex', gap: '4px', marginTop: 'auto', paddingTop: '2px' }}>
                      <button
                        type="button"
                        onClick={() => {
                          if (!project) return;
                          void withBusy(`sel_folder_thumb_${item.filename}`, async () => {
                            const st = await api.selectProjectImage(project.slug, item.candidate_id, {
                              target: 'thumbnail',
                              filename: item.filename,
                            });
                            syncProjectMeta(st);
                            if (
                              st.seo?.thumbnail_headline &&
                              st.seo.thumbnail_headline !== project.seo?.thumbnail_headline
                            ) {
                              setThumbHeadline(st.seo.thumbnail_headline);
                            }
                            if (
                              st.seo?.thumbnail_subtitle &&
                              st.seo.thumbnail_subtitle !== project.seo?.thumbnail_subtitle
                            ) {
                              setThumbSubtitle(st.seo.thumbnail_subtitle);
                            }
                            void loadFolderCandidates(project.slug);
                            closeCandidateFolderModal();
                            onNotify(`Selected "${item.filename}" as Thumbnail artwork.`);
                          });
                        }}
                        style={{
                          flex: 1,
                          padding: '4px 6px',
                          borderRadius: '5px',
                          border: `1px solid ${isThumb ? 'var(--accent)' : 'var(--border)'}`,
                          backgroundColor: isThumb ? 'var(--accent-subtle)' : 'var(--surface)',
                          color: 'var(--text)',
                          fontSize: '11px',
                          fontWeight: 600,
                          cursor: 'pointer',
                        }}
                      >
                        {isThumb ? 'Thumbnail ✓' : 'Set Thumbnail'}
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          if (!project) return;
                          void withBusy(`sel_folder_vid_${item.filename}`, async () => {
                            const st = await api.selectProjectImage(project.slug, item.candidate_id, {
                              target: 'video',
                              filename: item.filename,
                            });
                            syncProjectMeta(st);
                            setVideoImageMode('custom_image');
                            setVideoImageId(st.publish_config?.video_image_id || item.candidate_id);
                            void loadFolderCandidates(project.slug);
                            closeCandidateFolderModal();
                            onNotify(`Selected "${item.filename}" as In-Video background.`);
                          });
                        }}
                        style={{
                          flex: 1,
                          padding: '4px 6px',
                          borderRadius: '5px',
                          border: `1px solid ${isVideoBG && videoImageMode === 'custom_image' ? 'var(--accent)' : 'var(--border)'}`,
                          backgroundColor:
                            isVideoBG && videoImageMode === 'custom_image'
                              ? 'var(--accent-subtle)'
                              : 'var(--surface)',
                          color: 'var(--text)',
                          fontSize: '11px',
                          fontWeight: 600,
                          cursor: 'pointer',
                        }}
                      >
                        {isVideoBG && videoImageMode === 'custom_image' ? 'Video BG ✓' : 'Set Video BG'}
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </dialog>
    </div>
  );
});
