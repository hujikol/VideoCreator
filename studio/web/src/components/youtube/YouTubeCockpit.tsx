import React, { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowLeft,
  Calendar,
  CalendarClock,
  CheckCircle2,
  Circle,
  Copy,
  ExternalLink,
  Film,
  FolderDown,
  FolderOpen,
  HardDrive,
  Image as ImageIcon,
  ListMusic,
  RefreshCw,
  Rocket,
  RotateCcw,
  Save,
  Search,
  Sparkles,
  Tag,
  Upload,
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
} from '../../api';
import { Badge, Button, Card, SegmentedControl, SideSheet, useDialogLightDismiss } from '../ui';
import { StepProgress, StepStatusPill } from '../ProgressUI';
import { AlbumTracksStudio, type TrackDraftOverride } from '../AlbumTracksStudio';
import { StructuredPromptEditor } from '../StructuredPromptEditor';
import {
  ChannelSchedulePanel,
  findScheduleConflicts,
  nextScheduleTimeRange,
  SCHEDULE_TIME_RANGE_OPTIONS,
} from '../ChannelSchedulePanel';
import { QueueTab } from '../QueueTab';
import { syncStructuredPromptTexts } from '../../utils/thumbnailPrompt';
import { formatDurationCompact } from '../../utils/projectStage';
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
} from '../../types';

type LeftTab = 'master' | 'artwork' | 'seo' | 'schedule';
type ActiveSheet = 'none' | 'singles' | 'gallery' | 'prompt' | 'calendar';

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

function bustUrl(url: string | undefined, bust: number): string {
  if (!url) return '';
  if (!bust) return url;
  return `${url}${url.includes('?') ? '&' : '?'}v=${bust}`;
}

export const YouTubeCockpit = React.memo(function YouTubeCockpit({
  projects,
  projectRevision,
  selectedSlug,
  onSelectSlug,
  subView = 'cockpit',
  onSubViewChange,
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
  subView?: 'cockpit' | 'schedule';
  onSubViewChange: (next: 'cockpit' | 'schedule') => void;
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
  const [leftTab, setLeftTab] = useState<LeftTab>('master');
  const [activeSheet, setActiveSheet] = useState<ActiveSheet>('none');
  const [previewKind, setPreviewKind] = useState<'cover' | 'video'>('cover');

  const [project, setProject] = useState<ProjectState | null>(null);
  const [playlists, setPlaylists] = useState<PlaylistCatalog | null>(null);
  const [driveItems, setDriveItems] = useState<DriveProjectItem[]>([]);
  const [driveMounted, setDriveMounted] = useState(false);
  const [showDriveModal, setShowDriveModal] = useState(false);
  const driveDialogRef = useRef<HTMLDialogElement | null>(null);
  const uploadDialogRef = useRef<HTMLDialogElement | null>(null);
  const [showUploadTrack, setShowUploadTrack] = useState(false);
  const [singleTrackFile, setSingleTrackFile] = useState<File | null>(null);
  const [singleTrackName, setSingleTrackName] = useState('');
  const [singleTrackErr, setSingleTrackErr] = useState('');
  useDialogLightDismiss(driveDialogRef, showDriveModal);
  useDialogLightDismiss(uploadDialogRef, showUploadTrack);

  const [folderCandidates, setFolderCandidates] = useState<CandidateFolderItem[]>([]);
  const [folderPathLabel, setFolderPathLabel] = useState('');
  const [folderLoading, setFolderLoading] = useState(false);
  const [folderFilter, setFolderFilter] = useState('');

  // Single-track batch splitter state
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

  // Prep & preset fields
  const [targetMinutes, setTargetMinutes] = useState(60);
  const [crossfadeSec, setCrossfadeSec] = useState(5);
  const [brandName, setBrandName] = useState(channelBrand || 'Silver Spoon Music');
  const [showSpectrum, setShowSpectrum] = useState(false);
  const [masteringPolish, setMasteringPolish] = useState(true);
  const [thumbnailPresetId, setThumbnailPresetId] = useState('');
  const [seoPresetId, setSeoPresetId] = useState('');
  const [artworkSearchMode, setArtworkSearchMode] = useState<ArtworkSearchMode>('preset_ref');

  // Artwork & thumbnail fields
  const [thumbHeadline, setThumbHeadline] = useState('');
  const [thumbSubtitle, setThumbSubtitle] = useState('');
  const [thumbPrompt, setThumbPrompt] = useState('');
  const [videoImageMode, setVideoImageMode] = useState<'thumbnail' | 'plain_same' | 'custom_image'>('thumbnail');
  const [videoImageId, setVideoImageId] = useState('');
  const [changeImagePerTrack, setChangeImagePerTrack] = useState(false);
  const [videoImageIds, setVideoImageIds] = useState<string[]>([]);

  // SEO & publish fields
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

  const [busy, setBusy] = useState<string | null>(null);
  const [thumbBust, setThumbBust] = useState(() => Date.now());

  const projectRef = useRef<ProjectState | null>(null);
  projectRef.current = project;
  const hydratedSlugRef = useRef('');
  const channelBrandRef = useRef(channelBrand);
  channelBrandRef.current = channelBrand;
  const thumbnailPresetsRef = useRef(thumbnailPresets);
  thumbnailPresetsRef.current = thumbnailPresets;
  const thumbnailPresetIdRef = useRef(thumbnailPresetId);
  thumbnailPresetIdRef.current = thumbnailPresetId;
  const seoPresetIdRef = useRef(seoPresetId);
  seoPresetIdRef.current = seoPresetId;
  const userPickedThumbPresetRef = useRef(false);
  const userPickedSeoPresetRef = useRef(false);
  const seenTitlesRef = useRef<string[]>([]);
  const titleRegenCountRef = useRef(0);
  const seenThumbHeadlinesRef = useRef<string[]>([]);
  const thumbTextRegenCountRef = useRef(0);
  const uploadTitleId = useId();
  const driveTitleId = useId();

  const recordSeenTitles = useCallback((titles?: string[], current?: string) => {
    const seen = new Set(seenTitlesRef.current.map((t) => t.trim().toLowerCase()));
    const next = [...seenTitlesRef.current];
    for (const raw of [...(titles || []), current || '']) {
      const clean = (raw || '').trim();
      if (!clean) continue;
      const k = clean.toLowerCase();
      if (!seen.has(k)) {
        seen.add(k);
        next.push(clean);
      }
    }
    seenTitlesRef.current = next.slice(-25);
  }, []);

  const prevPrepareStateRef = useRef<string | undefined>(undefined);

  const applySeoToForm = useCallback(
    (seo: NonNullable<ProjectState['seo']>) => {
      setSelectedTitle(seo.selected_title || '');
      setDescription(seo.description || '');
      setTagsCSV((seo.tags || []).join(', '));
      setHashtagsCSV((seo.hashtags || []).join(', '));
      setPinnedComment(seo.pinned_comment || '');
      setThumbHeadline(seo.thumbnail_headline || '');
      setThumbSubtitle(seo.thumbnail_subtitle || '');
      if (seo.thumbnail_layout?.prompt !== undefined) {
        setThumbPrompt(seo.thumbnail_layout.prompt);
      }
      recordSeenTitles(seo.title_options, seo.selected_title);
    },
    [recordSeenTitles],
  );

  const syncProjectMeta = useCallback(
    (st: ProjectState, forceBustImages = false, forceApplySeo = false) => {
      const hadSeo = Boolean(projectRef.current?.seo);
      const imgChanged = forceBustImages || didProjectImagesChange(projectRef.current, st);
      if (!sameJSON(projectRef.current, st)) setProject(st);
      if (imgChanged) setThumbBust(Date.now());
      if (st.seo && (forceApplySeo || !hadSeo)) {
        applySeoToForm(st.seo);
      }
      const savedThumb = st.thumbnail_preset_id || st.publish_config?.thumbnail_preset_id || '';
      if (!userPickedThumbPresetRef.current && savedThumb !== thumbnailPresetIdRef.current) {
        setThumbnailPresetId(savedThumb);
      }
      const savedSeo = st.seo_preset_id || st.publish_config?.seo_preset_id || '';
      if (!userPickedSeoPresetRef.current && savedSeo !== seoPresetIdRef.current) {
        setSeoPresetId(savedSeo);
      }
    },
    [applySeoToForm],
  );

  // When async prepareProject finishes, force-sync newly drafted SEO & thumbnail copy into the form.
  useEffect(() => {
    const curState = ops.tab3_prepare?.state;
    const prevState = prevPrepareStateRef.current;
    prevPrepareStateRef.current = curState;
    if (prevState === 'running' && curState === 'done' && projectRef.current?.slug) {
      void api
        .getProject(projectRef.current.slug)
        .then((st) => syncProjectMeta(st, true, true))
        .catch(() => {});
    }
  }, [ops.tab3_prepare?.state, syncProjectMeta]);

  const hydrateProject = useCallback(
    (st: ProjectState) => {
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
      setBrandName(st.publish_config?.channel_brand_name || channelBrandRef.current || 'Silver Spoon Music');
      setShowSpectrum(Boolean(st.publish_config?.show_spectrum));
      setMasteringPolish(st.publish_config?.mastering_polish ?? true);
      const resolvedThumbId = st.thumbnail_preset_id || st.publish_config?.thumbnail_preset_id || '';
      setThumbnailPresetId(resolvedThumbId);
      setSeoPresetId(st.seo_preset_id || st.publish_config?.seo_preset_id || '');
      const preset = thumbnailPresetsRef.current.find((p) => p.id === resolvedThumbId);
      const rawSearch = st.publish_config?.artwork_search_mode;
      setArtworkSearchMode(
        rawSearch === 'preset_ref' || rawSearch === 'blend' || rawSearch === 'mood'
          ? rawSearch
          : preset?.reference_images?.length
            ? 'preset_ref'
            : preset?.prompt
              ? 'blend'
              : 'mood',
      );
      setPrivacyStatus((st.publish_config?.privacy_status as 'private' | 'unlisted' | 'public') || 'private');
      setScheduleAtLocal(toUTCDateTimeInput(st.publish_config?.schedule_at));
      setUtcSuggestions([]);
      if (!st.parent_project_slug) {
        setSelectedTrackFiles((st.tracks || []).map((t) => t.filename));
        setTrackScheduleUTC({});
      }
      setPlaylistId(st.publish_config?.playlist_id || '');
      setAIDisclosure(st.publish_config?.ai_disclosure ?? true);
      setSaveToDrivePub(Boolean(st.publish_config?.save_to_drive));
      setVideoLanguage(st.publish_config?.video_language || 'en');
      setPaidPromotion(Boolean(st.publish_config?.paid_promotion));
      const mod = st.publish_config?.comment_moderation;
      setCommentModeration(mod === 'none' || mod === 'strict' || mod === 'hold_all' ? mod : 'standard');
      setChangeImagePerTrack(Boolean(st.publish_config?.change_image_per_track));
      setVideoImageIds(st.publish_config?.video_image_ids || []);
      const vMode = st.publish_config?.video_image_mode;
      setVideoImageMode(vMode === 'plain_same' || vMode === 'custom_image' ? vMode : 'thumbnail');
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
    },
    [recordSeenTitles],
  );

  // Sync modals with <dialog>
  useEffect(() => {
    const d = uploadDialogRef.current;
    if (!d) return;
    if (showUploadTrack && !d.open) d.showModal();
    else if (!showUploadTrack && d.open) d.close();
  }, [showUploadTrack]);

  useEffect(() => {
    const d = driveDialogRef.current;
    if (!d) return;
    if (showDriveModal && !d.open) d.showModal();
    else if (!showDriveModal && d.open) d.close();
  }, [showDriveModal]);

  // Initial playlists & schedule
  useEffect(() => {
    void api.getPlaylists(false).then(setPlaylists).catch(() => {});
    void api.getYouTubeSchedule(false).then(setChannelSchedule).catch(() => {});
  }, []);

  // Load selected project
  useEffect(() => {
    if (!selectedSlug) {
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
          syncProjectMeta(st);
        }
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [selectedSlug, projectRevision, hydrateProject, syncProjectMeta]);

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

  const refreshChannelSchedule = useCallback(async (forceRefresh = true) => {
    setScheduleLoading(true);
    try {
      const overview = await api.getYouTubeSchedule(forceRefresh);
      setChannelSchedule(overview);
    } catch (e) {
      onNotify(e instanceof Error ? e.message : String(e), true);
    } finally {
      setScheduleLoading(false);
    }
  }, [onNotify]);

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

  const handleSaveSEO = async (opts?: { approveThumb?: boolean }) => {
    if (!project) return;
    await withBusy('save_seo', async () => {
      const baseSeo = project.seo || {
        title_options: [],
        selected_title: '',
        hook_paragraph: '',
        description: '',
        tags: [],
        hashtags: [],
        related_video_ids: [],
        pinned_comment: '',
        thumbnail_headline: thumbHeadline,
        thumbnail_subtitle: thumbSubtitle,
      };
      const tags = tagsCSV.split(',').map((s) => s.trim()).filter(Boolean);
      const hashtags = hashtagsCSV.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean).slice(0, 3);
      const st = await api.updateProjectSEO(project.slug, {
        seo: {
          ...baseSeo,
          selected_title: selectedTitle,
          description,
          tags,
          hashtags,
          pinned_comment: pinnedComment,
          thumbnail_headline: thumbHeadline,
          thumbnail_subtitle: thumbSubtitle,
          thumbnail_layout: {
            ...(baseSeo.thumbnail_layout || {}),
            mode: 'dynamic_ai',
            prompt: thumbPrompt,
          },
        },
        publish_config: buildPublishConfig(),
      });
      syncProjectMeta(st, Boolean(opts?.approveThumb));
      void onReloadProjects();
      onNotify('Saved draft SEO, thumbnail spec & publish settings.');
    });
  };

  const handleOpenGallery = async () => {
    setActiveSheet('gallery');
    if (!project) return;
    setFolderLoading(true);
    try {
      const res = await api.listCandidateFiles(project.slug);
      setFolderCandidates(res.items || []);
      setFolderPathLabel(res.folder || '');
    } catch {
      setFolderCandidates([]);
    } finally {
      setFolderLoading(false);
    }
  };

  const topLevelProjects = useMemo(() => projects.filter((p) => !p.parent_project_slug), [projects]);
  const selectedInList = useMemo(
    () => projects.find((p) => p.slug === selectedSlug) || null,
    [projects, selectedSlug],
  );
  const activeAlbumSlug =
    project?.parent_project_slug || selectedInList?.parent_project_slug || project?.slug || selectedSlug;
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

  // Guardrails & readiness checklist
  const titleChars = countRunes(selectedTitle);
  const descChars = countRunes(description);
  const tagsList = useMemo(
    () => tagsCSV.split(',').map((t) => t.trim()).filter(Boolean),
    [tagsCSV],
  );
  const tagsChars = youtubeTagsCharCount(tagsList);
  const titleHasAngles = hasForbiddenYouTubeAngles(selectedTitle);
  const descHasAngles = hasForbiddenYouTubeAngles(description);
  const seoOk =
    Boolean(selectedTitle.trim()) &&
    titleChars <= YT_TITLE_MAX &&
    !titleHasAngles &&
    descChars <= YT_DESC_MAX &&
    !descHasAngles &&
    tagsChars <= YT_TAGS_MAX;

  const audioReady = Boolean(project?.master_audio_path || (project?.tracks?.length || 0) > 0);
  const thumbApproved = Boolean(project?.thumbnail_approved || project?.thumbnail_preview);
  const mp4Ready = Boolean(project?.video_ready);
  const activeThumbPreset = thumbnailPresets.find((p) => p.id === thumbnailPresetId);
  const selectedCand =
    project?.candidates?.find((c) => c.id === project.selected_image_id) ||
    project?.candidates?.[0] ||
    null;
  const videoCand =
    videoImageMode === 'custom_image'
      ? project?.candidates?.find((c) => c.id === videoImageId) || selectedCand
      : selectedCand;

  const coverPreviewUrl = bustUrl(project?.thumbnail_preview || selectedCand?.preview_url, thumbBust);
  const videoPreviewUrl =
    videoImageMode === 'thumbnail'
      ? coverPreviewUrl
      : bustUrl(videoCand?.preview_url, thumbBust);

  const scheduleConflicts = useMemo(
    () => (scheduleAtLocal ? findScheduleConflicts(scheduleAtLocal, channelSchedule) : []),
    [scheduleAtLocal, channelSchedule],
  );

  const handleSuggestUTC = async (rangeOverride?: ScheduleTimeRange, count = 3) => {
    const r = rangeOverride || scheduleTimeRange;
    await withBusy('suggest_utc', async () => {
      const res = await api.suggestScheduleUTC({
        slug: project?.slug,
        count,
        time_range: r,
        start_hour: customStartHour,
        end_hour: customEndHour,
      });
      if (res.schedule) setChannelSchedule(res.schedule);
      const list = res.suggestions || [];
      setUtcSuggestions(list);
      if (list[0]) {
        setScheduleAtLocal(toUTCDateTimeInput(list[0].publish_at));
        onNotify(`Suggested UTC slot: ${list[0].utc_label}`);
      }
    });
  };

  const handleBatchSingleTracks = async (
    action: 'open' | 'prepare_only' | 'schedule_queue',
    perTrackOverrides: Record<string, TrackDraftOverride>,
  ) => {
    if (!activeAlbumProject || selectedTrackFiles.length === 0) return;
    await withBusy(`album_single_${action}`, async () => {
      const tracks = selectedTrackFiles.map((fn) => {
        const ov = perTrackOverrides[fn] || {};
        return {
          filename: fn,
          publish_at: fromUTCDateTimeInput(trackScheduleUTC[fn] || '') || undefined,
          thumbnail_prompt: ov.thumbnail_prompt,
          title: ov.title,
          description: ov.description,
        };
      });
      const res = await api.batchSingleTracks(activeAlbumProject.slug, {
        action,
        tracks,
        thumbnail_mode: singleThumbMode,
        seo_preset_id: seoPresetId || undefined,
        thumbnail_preset_id: thumbnailPresetId || undefined,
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
      if (action === 'schedule_queue') {
        onNotify(`Queued ${res.jobs?.length || tracks.length} single-track release(s).`);
      } else {
        onNotify(`Started preparing ${tracks.length} single-track draft(s).`);
      }
    });
  };

  const handleOpenQueueProject = useCallback(
    (slug: string) => {
      onSelectSlug(slug);
      onSubViewChange('cockpit');
    },
    [onSelectSlug, onSubViewChange],
  );
  const handleCloseSheet = useCallback(() => setActiveSheet('none'), []);
  const handleOpenTrackFromStudio = useCallback(
    (slug: string) => {
      setActiveSheet('none');
      onSelectSlug(slug);
    },
    [onSelectSlug],
  );
  const handleRefreshScheduleForce = useCallback(() => {
    void refreshChannelSchedule(true);
  }, [refreshChannelSchedule]);
  const scheduleCandidateTimes = useMemo(
    () => (scheduleAtLocal ? [scheduleAtLocal] : []),
    [scheduleAtLocal],
  );

  const suggestUTCRef = useRef(handleSuggestUTC);
  suggestUTCRef.current = handleSuggestUTC;
  const batchSingleTracksRef = useRef(handleBatchSingleTracks);
  batchSingleTracksRef.current = handleBatchSingleTracks;
  const selectedTrackFilesLenRef = useRef(selectedTrackFiles.length);
  selectedTrackFilesLenRef.current = selectedTrackFiles.length;

  const handleSuggestAlbumTimes = useCallback((rangeOverride?: ScheduleTimeRange) => {
    void suggestUTCRef.current(rangeOverride, Math.max(1, selectedTrackFilesLenRef.current));
  }, []);
  const handleBatchAction = useCallback(
    (action: 'open' | 'prepare_only' | 'schedule_queue', ov: Record<string, TrackDraftOverride>) => {
      void batchSingleTracksRef.current(action, ov);
    },
    [],
  );

  return (
    <div className="flex flex-col gap-4">
      {/* Workspace Header & Cockpit / Schedule Switcher */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="m-0 text-lg font-bold tracking-tight">YouTube &amp; Schedule</h2>
          <p className="m-0 text-xs text-ink-muted">
            Compact draft cockpit with live 16:9 preview, slide-over tools &amp; batch schedule queue.
          </p>
        </div>
        <SegmentedControl
          ariaLabel="YouTube workspace view"
          value={subView}
          onChange={onSubViewChange}
          layoutId="yt-subview-switch"
          options={[
            { id: 'cockpit', label: 'Draft Cockpit', icon: <Youtube size={13} /> },
            { id: 'schedule', label: 'Schedule Queue & Board', icon: <CalendarClock size={13} /> },
          ]}
        />
      </div>

      {subView === 'schedule' ? (
        <QueueTab
          projects={projects}
          channelBrand={channelBrand}
          onNotify={onNotify}
          onOpenProject={handleOpenQueueProject}
        />
      ) : (
        <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[minmax(0,1fr)_375px]">
          {/* LEFT COLUMN: 4 Compact Pill Tabs */}
          <div className="flex flex-col gap-3 min-w-0">
            {/* Compact Project Selector Bar */}
            <Card className="p-3 flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-1 flex-wrap items-center gap-2 min-w-0">
                {project?.parent_project_slug && (
                  <Button
                    variant="ghost"
                    size="sm"
                    label="Album"
                    icon={<ArrowLeft size={12} />}
                    onClick={() => onSelectSlug(project.parent_project_slug!)}
                  />
                )}
                <select
                  aria-label="Select project"
                  value={activeAlbumProject?.slug || selectedSlug}
                  onChange={(e) => onSelectSlug(e.target.value)}
                  className="!w-auto min-w-[200px] flex-1 max-w-sm font-semibold"
                >
                  {topLevelProjects.length === 0 && <option value="">No projects yet</option>}
                  {topLevelProjects.map((p) => (
                    <option key={p.slug} value={p.slug}>
                      {p.name} ({p.tracks?.length || 0} tracks)
                    </option>
                  ))}
                </select>
                {childTrackProjects.length > 0 && (
                  <select
                    aria-label="Switch to nested single track"
                    value={project?.parent_project_slug ? project.slug : ''}
                    onChange={(e) =>
                      onSelectSlug(e.target.value || activeAlbumProject?.slug || selectedSlug)
                    }
                    className="!w-auto max-w-[185px] text-xs"
                  >
                    <option value="">Full Album</option>
                    {childTrackProjects.map((c) => (
                      <option key={c.slug} value={c.slug}>
                        Single: {c.name}
                      </option>
                    ))}
                  </select>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {activeAlbumProject && (activeAlbumProject.tracks?.length || 0) > 1 && (
                  <Button
                    variant="secondary"
                    size="sm"
                    label="Split 1-Track"
                    icon={<ListMusic size={12} />}
                    onClick={() => setActiveSheet('singles')}
                  />
                )}
                <Button
                  variant="ghost"
                  size="sm"
                  label="+ Audio"
                  icon={<Upload size={12} />}
                  onClick={() => setShowUploadTrack(true)}
                />
                {driveConnected && (
                  <Button
                    variant="ghost"
                    size="sm"
                    label="Drive"
                    icon={<FolderDown size={12} />}
                    onClick={() => {
                      setShowDriveModal(true);
                      void api.listDriveProjects().then((r) => {
                        setDriveMounted(r.drive_mounted);
                        setDriveItems(r.projects || []);
                      });
                    }}
                  />
                )}
              </div>
            </Card>

            {/* 4 Compact Pill Tabs */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <SegmentedControl<LeftTab>
                ariaLabel="YouTube drafting sections"
                value={leftTab}
                onChange={setLeftTab}
                layoutId="yt-cockpit-tab"
                options={[
                  { id: 'master', label: '1. Master & Presets' },
                  { id: 'artwork', label: '2. Artwork & Thumb' },
                  { id: 'seo', label: '3. Title & SEO', badge: seoOk ? '✓' : '!' },
                  { id: 'schedule', label: '4. Schedule & Settings' },
                ]}
              />
              <Button
                variant="ghost"
                size="sm"
                label="Save Draft"
                icon={<Save size={12} />}
                isLoading={busy === 'save_seo'}
                isDisabled={!project}
                onClick={() => void handleSaveSEO()}
              />
            </div>

            {!project ? (
              <Card className="p-8 text-center text-xs text-ink-muted">
                Create or upload an album/audio file first to begin drafting for YouTube.
              </Card>
            ) : (
              <Card className="p-4 flex flex-col gap-3">
                {/* TAB 1: MASTER & PRESETS */}
                {leftTab === 'master' && (
                  <>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                        Audio Mastering &amp; Presets
                      </span>
                      <StepStatusPill status={ops.tab3_prepare} />
                    </div>
                    <StepProgress status={ops.tab3_prepare} />

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <label className="flex flex-col gap-1">
                        <div className="flex items-center justify-between">
                          <span className="text-[11.5px] font-semibold text-ink-muted">
                            Thumbnail Creative Preset
                          </span>
                          {onOpenPresetsTab && (
                            <button
                              type="button"
                              onClick={onOpenPresetsTab}
                              className="cursor-pointer border-0 bg-transparent p-0 text-[11px] font-semibold text-info hover:underline"
                            >
                              Manage
                            </button>
                          )}
                        </div>
                        <select
                          value={thumbnailPresetId}
                          onChange={(e) => {
                            userPickedThumbPresetRef.current = true;
                            setThumbnailPresetId(e.target.value);
                          }}
                        >
                          <option value="">Default (Auto Mood)</option>
                          {thumbnailPresets.map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.label}
                            </option>
                          ))}
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          SEO &amp; Discovery Skill Preset
                        </span>
                        <select
                          value={seoPresetId}
                          onChange={(e) => {
                            userPickedSeoPresetRef.current = true;
                            setSeoPresetId(e.target.value);
                          }}
                        >
                          <option value="">Default SEO Skill</option>
                          {seoPresets.map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.label}
                            </option>
                          ))}
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Target Video Length
                        </span>
                        <select
                          value={targetMinutes}
                          onChange={(e) => setTargetMinutes(Number(e.target.value))}
                        >
                          <option value={0}>Natural 1x Length</option>
                          <option value={30}>30 minutes</option>
                          <option value={60}>1 hour (60 min)</option>
                          <option value={120}>2 hours (120 min)</option>
                          <option value={180}>3 hours (180 min)</option>
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Crossfade (sec)
                        </span>
                        <input
                          type="number"
                          min={0}
                          max={20}
                          step={0.5}
                          value={crossfadeSec}
                          onChange={(e) => setCrossfadeSec(Number(e.target.value))}
                        />
                      </label>
                    </div>

                    <label className="flex flex-col gap-1">
                      <span className="text-[11.5px] font-semibold text-ink-muted">
                        Channel Brand Name
                      </span>
                      <input
                        type="text"
                        value={brandName}
                        onChange={(e) => setBrandName(e.target.value)}
                      />
                    </label>

                    <details className="studio-disclosure">
                      <summary>Audio &amp; Visual Render Options</summary>
                      <div className="flex flex-wrap gap-4 text-xs">
                        <label className="inline-flex items-center gap-2">
                          <input
                            type="checkbox"
                            checked={masteringPolish}
                            onChange={(e) => setMasteringPolish(e.target.checked)}
                          />
                          <span>FFmpeg mastering polish (LUFS loudness)</span>
                        </label>
                        <label className="inline-flex items-center gap-2">
                          <input
                            type="checkbox"
                            checked={showSpectrum}
                            onChange={(e) => setShowSpectrum(e.target.checked)}
                          />
                          <span>Subtle audio spectrum overlay</span>
                        </label>
                      </div>
                    </details>

                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <Button
                        variant="primary"
                        label="Master Audio & Generate Draft"
                        icon={<Sparkles size={13} />}
                        isLoading={busy === 'prepare' || ops.tab3_prepare?.state === 'running'}
                        onClick={() =>
                          void withBusy('prepare', async () => {
                            await api.prepareProject(project.slug, {
                              target_minutes: targetMinutes,
                              crossfade_sec: crossfadeSec,
                              channel_brand_name: brandName,
                              show_spectrum: showSpectrum,
                              mastering_polish: masteringPolish,
                              seo_preset_id: seoPresetId || undefined,
                              thumbnail_preset_id: thumbnailPresetId || undefined,
                              thumbnail_prompt: thumbPrompt || undefined,
                              artwork_search_mode: artworkSearchMode,
                              video_image_mode: videoImageMode,
                              video_image_id:
                                videoImageMode === 'custom_image' ? videoImageId || undefined : undefined,
                            });
                            onNotify(`Started mastering & draft prep for "${project.name}".`);
                          })
                        }
                      />
                      <Button
                        variant="secondary"
                        label="Detect Mood"
                        isLoading={busy === 'mood'}
                        onClick={() =>
                          void withBusy('mood', async () => {
                            const st = await api.detectProjectMood(project.slug, true);
                            syncProjectMeta(st);
                            onNotify(`Mood updated: ${st.mood_profile?.main_mood || 'detected'}.`);
                          })
                        }
                      />
                      <Button
                        variant="ghost"
                        size="sm"
                        label="Next: Artwork →"
                        onClick={() => setLeftTab('artwork')}
                      />
                    </div>
                  </>
                )}

                {/* TAB 2: ARTWORK & THUMBNAIL */}
                {leftTab === 'artwork' && (
                  <>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                        Artwork &amp; Dynamic AI Thumbnail
                      </span>
                      <StepStatusPill status={ops.tab3_thumb || ops.tab3_mood} />
                    </div>
                    <StepProgress status={ops.tab3_thumb} />

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Artwork Search Mode
                        </span>
                        <div className="flex flex-wrap gap-1">
                          {(
                            [
                              { id: 'preset_ref', label: 'Preset Ref' },
                              { id: 'blend', label: 'Blend' },
                              { id: 'mood', label: 'Mood' },
                            ] as const
                          ).map((m) => (
                            <button
                              key={m.id}
                              type="button"
                              aria-pressed={artworkSearchMode === m.id}
                              onClick={() => setArtworkSearchMode(m.id)}
                              className={`cursor-pointer rounded-md border px-2 py-1 text-[11.5px] font-semibold ${
                                artworkSearchMode === m.id
                                  ? 'border-accent bg-accent text-accent-fg'
                                  : 'border-border bg-surface-2 text-ink-muted hover:text-ink'
                              }`}
                            >
                              {m.label}
                            </button>
                          ))}
                        </div>
                      </div>

                      <div className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          In-Video Background
                        </span>
                        <div className="flex flex-wrap gap-1">
                          {(
                            [
                              { id: 'thumbnail', label: 'Styled Thumb' },
                              { id: 'plain_same', label: 'Plain Art' },
                              { id: 'custom_image', label: 'Custom BG' },
                            ] as const
                          ).map((m) => (
                            <button
                              key={m.id}
                              type="button"
                              aria-pressed={videoImageMode === m.id}
                              onClick={() => {
                                setVideoImageMode(m.id);
                                void withBusy('vid_mode', async () => {
                                  const st = await api.selectProjectImage(project.slug, '', {
                                    videoImageMode: m.id,
                                  });
                                  syncProjectMeta(st);
                                });
                              }}
                              className={`cursor-pointer rounded-md border px-2 py-1 text-[11.5px] font-semibold ${
                                videoImageMode === m.id
                                  ? 'border-accent bg-accent text-accent-fg'
                                  : 'border-border bg-surface-2 text-ink-muted hover:text-ink'
                              }`}
                            >
                              {m.label}
                            </button>
                          ))}
                        </div>
                      </div>
                    </div>

                    {/* Selected Artwork Compact Strip */}
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-2 p-2.5">
                      <div className="flex items-center gap-2.5 min-w-0">
                        {selectedCand?.preview_url ? (
                          <img
                            src={bustUrl(selectedCand.preview_url, thumbBust)}
                            alt="Selected artwork"
                            className="h-11 w-20 shrink-0 rounded border border-border object-cover"
                          />
                        ) : (
                          <div className="flex h-11 w-20 shrink-0 items-center justify-center rounded border border-dashed border-border-strong bg-surface text-ink-muted">
                            <ImageIcon size={16} />
                          </div>
                        )}
                        <div className="min-w-0 text-xs">
                          <div className="font-semibold truncate">
                            {project.candidates?.length || 0} candidate(s) available
                          </div>
                          <div className="text-[11px] text-ink-muted truncate">
                            {selectedCand?.reason || 'Fetch stock art or pick from gallery'}
                          </div>
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Button
                          variant="secondary"
                          size="sm"
                          label={`Gallery (${project.candidates?.length || 0})`}
                          icon={<FolderOpen size={12} />}
                          onClick={() => void handleOpenGallery()}
                        />
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Fetch New"
                          icon={<RefreshCw size={12} />}
                          isLoading={busy === 'regen_img'}
                          onClick={() =>
                            void withBusy('regen_img', async () => {
                              const st = await api.regenerateProject(project.slug, {
                                section: 'images',
                                thumbnail_preset_id: thumbnailPresetId || '__default__',
                                artwork_search_mode: artworkSearchMode,
                              });
                              syncProjectMeta(st, true);
                              onNotify('Fetched fresh artwork candidates.');
                            })
                          }
                        />
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Thumbnail Headline
                        </span>
                        <input
                          type="text"
                          value={thumbHeadline}
                          onChange={(e) => {
                            const v = e.target.value;
                            setThumbHeadline(v);
                            if (thumbPrompt) {
                              setThumbPrompt((prev) =>
                                syncStructuredPromptTexts(prev, v, thumbSubtitle),
                              );
                            }
                          }}
                          placeholder="MIDNIGHT JAZZ"
                        />
                      </label>
                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Subtitle / Mood Cue
                        </span>
                        <input
                          type="text"
                          value={thumbSubtitle}
                          onChange={(e) => {
                            const v = e.target.value;
                            setThumbSubtitle(v);
                            if (thumbPrompt) {
                              setThumbPrompt((prev) =>
                                syncStructuredPromptTexts(prev, thumbHeadline, v),
                              );
                            }
                          }}
                          placeholder="Warm Rhodes & Rain"
                        />
                      </label>
                    </div>

                    <label className="inline-flex items-center gap-2 text-xs">
                      <input
                        type="checkbox"
                        checked={changeImagePerTrack}
                        onChange={(e) => setChangeImagePerTrack(e.target.checked)}
                      />
                      <span>Change background image per track inside MP4 video</span>
                    </label>

                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <Button
                        variant="primary"
                        label="Generate Dynamic AI Thumbnail"
                        icon={<Sparkles size={13} />}
                        isLoading={busy === 'thumb' || ops.tab3_thumb?.state === 'running'}
                        onClick={() =>
                          void withBusy('thumb', async () => {
                            const st = await api.thumbnailPreview(project.slug, {
                              headline: thumbHeadline,
                              subtitle: thumbSubtitle,
                              prompt: thumbPrompt || undefined,
                              thumbnail_preset_id: thumbnailPresetId || '__default__',
                            });
                            syncProjectMeta(st, true);
                            void onReloadProjects();
                            onNotify('Rendered new Dynamic AI thumbnail.');
                          })
                        }
                      />
                      <Button
                        variant="secondary"
                        label="Edit Structured Prompt"
                        onClick={() => setActiveSheet('prompt')}
                      />
                      <Button
                        variant="ghost"
                        size="sm"
                        label="Next: SEO →"
                        onClick={() => setLeftTab('seo')}
                      />
                    </div>
                  </>
                )}

                {/* TAB 3: TITLE & SEO */}
                {leftTab === 'seo' && (
                  <>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                        Title, Description &amp; Discovery Tags
                      </span>
                      <div className="flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Regen Description"
                          icon={<RefreshCw size={12} />}
                          isLoading={busy === 'regen_desc'}
                          onClick={() =>
                            void withBusy('regen_desc', async () => {
                              const st = await api.regenerateProject(project.slug, {
                                section: 'description',
                                seo_preset_id: seoPresetId || '__default__',
                                selected_title: selectedTitle || undefined,
                              });
                              syncProjectMeta(st, false, true);
                              onNotify('Regenerated YouTube description.');
                            })
                          }
                        />
                        <Button
                          variant="ghost"
                          size="sm"
                          label="Regen SEO"
                          icon={<RefreshCw size={12} />}
                          isLoading={busy === 'regen_seo'}
                          onClick={() =>
                            void withBusy('regen_seo', async () => {
                              titleRegenCountRef.current += 1;
                              const st = await api.regenerateProject(project.slug, {
                                section: 'titles',
                                seo_preset_id: seoPresetId || '__default__',
                                thumbnail_preset_id: thumbnailPresetId || '__default__',
                                avoid_titles: seenTitlesRef.current,
                                thumbnail_headline: thumbHeadline || undefined,
                                thumbnail_subtitle: thumbSubtitle || undefined,
                                variation_seed: titleRegenCountRef.current,
                              });
                              syncProjectMeta(st);
                              if (st.seo) {
                                applySeoToForm(st.seo);
                              }
                              onNotify('Regenerated YouTube title options.');
                            })
                          }
                        />
                      </div>
                    </div>

                    <label className="flex flex-col gap-1">
                      <div className="flex items-center justify-between text-[11.5px]">
                        <span className="font-semibold text-ink-muted">Video Title</span>
                        <Badge
                          variant={titleChars > YT_TITLE_MAX || titleHasAngles ? 'error' : 'neutral'}
                          label={`${titleChars}/${YT_TITLE_MAX}`}
                        />
                      </div>
                      <input
                        type="text"
                        aria-invalid={titleChars > YT_TITLE_MAX || titleHasAngles}
                        value={selectedTitle}
                        onChange={(e) => setSelectedTitle(e.target.value)}
                      />
                      {titleHasAngles && (
                        <span className="text-[11px] font-semibold text-err">
                          YouTube forbids &lt; or &gt; in titles.
                        </span>
                      )}
                      {project.seo?.title_options && project.seo.title_options.length > 0 && (
                        <div className="mt-1 flex flex-wrap gap-1">
                          {project.seo.title_options.map((opt, idx) => (
                            <button
                              key={`${idx}-${opt}`}
                              type="button"
                              onClick={() => setSelectedTitle(opt)}
                              className={`cursor-pointer rounded border px-2 py-0.5 text-left text-[11px] ${
                                selectedTitle === opt
                                  ? 'border-accent bg-accent-subtle font-semibold'
                                  : 'border-border bg-surface-2 hover:bg-surface-3'
                              }`}
                            >
                              {idx + 1}. {opt}
                            </button>
                          ))}
                        </div>
                      )}
                    </label>

                    <label className="flex flex-col gap-1">
                      <div className="flex items-center justify-between text-[11.5px]">
                        <span className="font-semibold text-ink-muted">Description &amp; Chapters</span>
                        <Badge
                          variant={descChars > YT_DESC_MAX || descHasAngles ? 'error' : 'neutral'}
                          label={`${descChars}/${YT_DESC_MAX}`}
                        />
                      </div>
                      <textarea
                        rows={7}
                        aria-invalid={descChars > YT_DESC_MAX || descHasAngles}
                        value={description}
                        onChange={(e) => setDescription(e.target.value)}
                      />
                      {descHasAngles && (
                        <span className="text-[11px] font-semibold text-err">
                          YouTube forbids &lt; or &gt; in descriptions.
                        </span>
                      )}
                    </label>

                    <label className="flex flex-col gap-1">
                      <div className="flex items-center justify-between text-[11.5px]">
                        <span className="font-semibold text-ink-muted inline-flex items-center gap-1">
                          <Tag size={11} /> Tags (500-char quoted budget)
                        </span>
                        <Badge
                          variant={tagsChars > YT_TAGS_MAX ? 'error' : 'neutral'}
                          label={`${tagsChars}/${YT_TAGS_MAX}`}
                        />
                      </div>
                      <textarea
                        rows={2}
                        aria-invalid={tagsChars > YT_TAGS_MAX}
                        value={tagsCSV}
                        onChange={(e) => setTagsCSV(e.target.value)}
                        placeholder="jazz ambience, late night rhodes, study music..."
                      />
                    </label>

                    <label className="flex flex-col gap-1">
                      <span className="text-[11.5px] font-semibold text-ink-muted">
                        Hashtags (max 3)
                      </span>
                      <input
                        type="text"
                        value={hashtagsCSV}
                        onChange={(e) => setHashtagsCSV(e.target.value)}
                        placeholder="#jazz #ambient #studymusic"
                      />
                    </label>

                    <details className="studio-disclosure">
                      <summary>Pinned First Comment</summary>
                      <div className="flex flex-col gap-1.5">
                        <textarea
                          rows={2}
                          value={pinnedComment}
                          onChange={(e) => setPinnedComment(e.target.value)}
                        />
                        <div>
                          <Button
                            variant="ghost"
                            size="sm"
                            label="Copy Comment"
                            icon={<Copy size={11} />}
                            onClick={() => {
                              void navigator.clipboard?.writeText(pinnedComment);
                              onNotify('Copied pinned comment.');
                            }}
                          />
                        </div>
                      </div>
                    </details>

                    <div className="flex items-center gap-2 pt-1">
                      <Button
                        variant="primary"
                        label="Save SEO"
                        icon={<Save size={13} />}
                        isLoading={busy === 'save_seo'}
                        onClick={() => void handleSaveSEO()}
                      />
                      <Button
                        variant="ghost"
                        size="sm"
                        label="Next: Schedule →"
                        onClick={() => setLeftTab('schedule')}
                      />
                    </div>
                  </>
                )}

                {/* TAB 4: SCHEDULE & SETTINGS */}
                {leftTab === 'schedule' && (
                  <>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-bold uppercase tracking-wider text-ink-muted">
                        Schedule &amp; YouTube Studio Defaults
                      </span>
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Channel Calendar"
                        icon={<Calendar size={12} />}
                        onClick={() => setActiveSheet('calendar')}
                      />
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Visibility
                        </span>
                        <select
                          value={scheduleAtLocal ? 'private' : privacyStatus}
                          disabled={Boolean(scheduleAtLocal)}
                          onChange={(e) =>
                            setPrivacyStatus(e.target.value as 'private' | 'unlisted' | 'public')
                          }
                        >
                          <option value="private">Private</option>
                          <option value="unlisted">Unlisted</option>
                          <option value="public">Public</option>
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <div className="flex items-center justify-between">
                          <span className="text-[11.5px] font-semibold text-ink-muted">
                            Schedule Publish (UTC)
                          </span>
                          <button
                            type="button"
                            onClick={() => void handleSuggestUTC()}
                            className="cursor-pointer border-0 bg-transparent p-0 text-[11px] font-semibold text-info hover:underline"
                          >
                            Suggest Slot
                          </button>
                        </div>
                        <input
                          type="datetime-local"
                          value={scheduleAtLocal}
                          onChange={(e) => setScheduleAtLocal(e.target.value)}
                        />
                        {scheduleAtLocal && (
                          <span className="text-[11px] text-ink-muted">
                            Local: {formatLocalFromUTC(scheduleAtLocal)}
                          </span>
                        )}
                      </label>
                    </div>

                    {scheduleConflicts.length > 0 && (
                      <div className="flex items-center gap-1.5 rounded-lg border border-err/50 bg-err-bg px-3 py-2 text-xs font-semibold text-err">
                        <AlertTriangle size={14} className="shrink-0" />
                        <span>
                          Collision (&lt;3h gap) with{' '}
                          {scheduleConflicts.map((c) => `"${c.title}" (${c.utc_label})`).join(', ')}.
                        </span>
                      </div>
                    )}

                    {utcSuggestions.length > 0 && (
                      <div className="flex flex-wrap gap-1.5">
                        {utcSuggestions.map((s) => (
                          <button
                            key={s.publish_at}
                            type="button"
                            onClick={() => setScheduleAtLocal(toUTCDateTimeInput(s.publish_at))}
                            className="cursor-pointer rounded-full border border-border bg-surface-2 px-2.5 py-1 text-[11px] hover:border-accent"
                          >
                            {s.utc_label} · {s.reason}
                          </button>
                        ))}
                      </div>
                    )}

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <label className="flex flex-col gap-1">
                        <div className="flex items-center justify-between">
                          <span className="text-[11.5px] font-semibold text-ink-muted">Playlist</span>
                          <button
                            type="button"
                            onClick={async () => {
                              const cat = await api.getPlaylists(true);
                              setPlaylists(cat);
                            }}
                            className="cursor-pointer border-0 bg-transparent p-0 text-[11px] font-semibold text-info hover:underline"
                          >
                            Refresh
                          </button>
                        </div>
                        <select value={playlistId} onChange={(e) => setPlaylistId(e.target.value)}>
                          <option value="">None</option>
                          {(playlists?.playlists || []).map((pl) => (
                            <option key={pl.id} value={pl.id}>
                              {pl.title}
                            </option>
                          ))}
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Video Language
                        </span>
                        <select
                          value={videoLanguage}
                          onChange={(e) => setVideoLanguage(e.target.value)}
                        >
                          <option value="en">English (en)</option>
                          <option value="id">Indonesian (id)</option>
                          <option value="ja">Japanese (ja)</option>
                          <option value="ko">Korean (ko)</option>
                          <option value="es">Spanish (es)</option>
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Paid Promotion
                        </span>
                        <select
                          value={paidPromotion ? 'yes' : 'no'}
                          onChange={(e) => setPaidPromotion(e.target.value === 'yes')}
                        >
                          <option value="no">No</option>
                          <option value="yes">Yes</option>
                        </select>
                      </label>

                      <label className="flex flex-col gap-1">
                        <span className="text-[11.5px] font-semibold text-ink-muted">
                          Comment Moderation
                        </span>
                        <select
                          value={commentModeration}
                          onChange={(e) =>
                            setCommentModeration(
                              e.target.value as 'standard' | 'none' | 'strict' | 'hold_all',
                            )
                          }
                        >
                          <option value="standard">Standard</option>
                          <option value="strict">Strict</option>
                          <option value="hold_all">Hold All</option>
                          <option value="none">None</option>
                        </select>
                      </label>
                    </div>

                    <div className="flex flex-wrap gap-4 text-xs pt-1">
                      <label className="inline-flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={aiDisclosure}
                          onChange={(e) => setAIDisclosure(e.target.checked)}
                        />
                        <span>Altered / synthetic AI disclosure</span>
                      </label>
                      <label className="inline-flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={saveToDrivePub}
                          onChange={(e) => setSaveToDrivePub(e.target.checked)}
                        />
                        <span>Backup to Google Drive on publish</span>
                      </label>
                    </div>

                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <Button
                        variant="primary"
                        size="sm"
                        label="Save Settings"
                        icon={<Save size={12} />}
                        isLoading={busy === 'save_seo'}
                        onClick={() => void handleSaveSEO()}
                      />
                      <Button
                        variant="secondary"
                        size="sm"
                        label="Sync to Drive"
                        icon={<HardDrive size={12} />}
                        isLoading={busy === 'drive_sync'}
                        onClick={() =>
                          void withBusy('drive_sync', async () => {
                            const res = await api.saveProjectToDrive(project.slug);
                            onNotify(`Synced to Drive: ${res.location}`);
                          })
                        }
                      />
                      <Button
                        variant="ghost"
                        size="sm"
                        label="Reset Draft"
                        icon={<RotateCcw size={12} />}
                        onClick={() =>
                          void withBusy('reset', async () => {
                            const st = await api.resetProject(project.slug, 'all');
                            syncProjectMeta(st, true);
                            onNotify('Reset project draft state.');
                          })
                        }
                      />
                    </div>
                  </>
                )}
              </Card>
            )}
          </div>

          {/* RIGHT COLUMN (Sticky): Live YouTube Preview & Readiness Approval Card */}
          <Card className="p-4 flex flex-col gap-3 xl:sticky xl:top-16">
            <div className="flex items-center justify-between gap-2">
              <SegmentedControl
                ariaLabel="Preview mode"
                value={previewKind}
                onChange={setPreviewKind}
                layoutId="yt-preview-kind"
                options={[
                  { id: 'cover', label: 'Cover 16:9' },
                  { id: 'video', label: 'In-Video', icon: <Film size={11} /> },
                ]}
              />
              <Badge
                variant={thumbApproved ? 'success' : 'warning'}
                label={thumbApproved ? 'Ready' : 'No Thumb'}
              />
            </div>

            {/* 16:9 Live Preview */}
            <div className="relative aspect-video w-full overflow-hidden rounded-lg border border-border bg-surface-2">
              {(previewKind === 'cover' ? coverPreviewUrl : videoPreviewUrl) ? (
                <img
                  src={previewKind === 'cover' ? coverPreviewUrl : videoPreviewUrl}
                  alt="YouTube preview"
                  className="h-full w-full object-cover"
                />
              ) : (
                <div className="flex h-full w-full flex-col items-center justify-center gap-1 text-xs text-ink-muted">
                  <ImageIcon size={22} />
                  <span>Generate a thumbnail to preview</span>
                </div>
              )}
              {project && (
                <span className="absolute bottom-2 right-2 rounded bg-black/80 px-1.5 py-0.5 font-mono text-[10.5px] font-bold text-white">
                  {formatDurationCompact(
                    project.master_duration || (targetMinutes > 0 ? targetMinutes * 60 : 0),
                  )}
                </span>
              )}
            </div>

            {/* Feed Card Mockup */}
            <div className="flex flex-col gap-0.5">
              <div className="line-clamp-2 text-sm font-bold leading-snug text-ink">
                {selectedTitle || project?.name || 'Untitled Video'}
              </div>
              <div className="text-[11.5px] text-ink-muted">
                {brandName} · {project?.chapters?.length || 0} chapters
              </div>
            </div>

            {/* Readiness Gate Checklist (Stacks Agents style) */}
            <div className="flex flex-col gap-1 rounded-lg border border-border bg-surface-2 p-2.5 text-xs">
              {(
                [
                  { ok: audioReady, label: 'Mastered audio ready', tab: 'master' as LeftTab },
                  { ok: thumbApproved, label: 'Thumbnail generated', tab: 'artwork' as LeftTab },
                  { ok: seoOk, label: 'Title, Desc & Tags pass guardrails', tab: 'seo' as LeftTab },
                  { ok: mp4Ready, label: '1080p MP4 rendered', tab: 'schedule' as LeftTab },
                ] as const
              ).map((item) => (
                <button
                  key={item.label}
                  type="button"
                  onClick={() => setLeftTab(item.tab)}
                  className="flex cursor-pointer items-center gap-2 rounded px-1 py-0.5 text-left hover:bg-surface-3 border-0 bg-transparent"
                >
                  {item.ok ? (
                    <CheckCircle2 size={13} className="shrink-0 text-ok" />
                  ) : (
                    <Circle size={13} className="shrink-0 text-warn" />
                  )}
                  <span className={item.ok ? 'font-medium text-ink' : 'text-ink-muted'}>
                    {item.label}
                  </span>
                </button>
              ))}
            </div>

            <StepProgress status={ops.tab3_render} />
            <StepProgress status={ops.tab3_publish} />

            {/* Sticky Action Stack */}
            <div className="flex flex-col gap-1.5">
              <Button
                variant={mp4Ready ? 'secondary' : 'primary'}
                label={
                  ops.tab3_render?.state === 'running'
                    ? 'Rendering 1080p MP4...'
                    : mp4Ready
                      ? 'Re-Render 1080p MP4'
                      : 'Render 1080p MP4'
                }
                icon={<Film size={14} />}
                isLoading={busy === 'render' || ops.tab3_render?.state === 'running'}
                isDisabled={!project || !audioReady}
                className="w-full"
                onClick={() =>
                  project &&
                  void withBusy('render', async () => {
                    await api.renderProject(project.slug, buildPublishConfig());
                    onNotify(`Started 1080p MP4 render for "${project.name}".`);
                  })
                }
              />

              <Button
                variant={mp4Ready ? 'primary' : 'secondary'}
                label={scheduleAtLocal ? 'Schedule Publish to YouTube' : 'Publish to YouTube'}
                icon={<Rocket size={14} />}
                isLoading={busy === 'publish' || ops.tab3_publish?.state === 'running'}
                isDisabled={!project || !mp4Ready || !seoOk}
                className="w-full"
                onClick={() =>
                  project &&
                  void withBusy('publish', async () => {
                    await api.publishProjectOnly(project.slug, buildPublishConfig());
                    onNotify(`Started publishing "${project.name}" to YouTube.`);
                  })
                }
              />

              <div className="flex flex-wrap items-center justify-between gap-1.5 pt-1 text-[11.5px]">
                {project?.youtube_url ? (
                  <a
                    href={project.youtube_url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 font-semibold"
                  >
                    <ExternalLink size={11} /> Watch on YouTube
                  </a>
                ) : (
                  <button
                    type="button"
                    disabled={!tools?.youtube_token}
                    onClick={() => void api.connectStudio().then(() => onNotify('Opened YouTube Studio.'))}
                    className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-ink-muted hover:text-ink disabled:opacity-40"
                  >
                    Open YouTube Studio
                  </button>
                )}
                <button
                  type="button"
                  onClick={() =>
                    project &&
                    void withBusy('cancel', async () => {
                      await api.cancelProject(project.slug);
                      onNotify('Cancelled active operation.');
                    })
                  }
                  className="cursor-pointer border-0 bg-transparent p-0 text-ink-muted hover:text-err"
                >
                  Cancel Op
                </button>
              </div>
            </div>
          </Card>
        </div>
      )}

      {/* SIDE SHEET A: Split Album into 1-Track Videos */}
      <SideSheet
        open={activeSheet === 'singles'}
        onClose={handleCloseSheet}
        title="Split Album into 1-Track Videos"
        subtitle={activeAlbumProject ? `Album: ${activeAlbumProject.name}` : undefined}
        wide
      >
        {activeAlbumProject && (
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
            batchRunning={ops.tab3_batch?.state === 'running'}
            scheduleTimeRange={scheduleTimeRange}
            onChangeScheduleTimeRange={setScheduleTimeRange}
            channelSchedule={channelSchedule}
            onSuggestTimes={handleSuggestAlbumTimes}
            onBatchAction={handleBatchAction}
            onOpenTrack={handleOpenTrackFromStudio}
            onClose={handleCloseSheet}
            onReloadProjects={onReloadProjects}
            onNotify={onNotify}
          />
        )}
      </SideSheet>

      {/* SIDE SHEET B: Stock & Local Artwork Gallery */}
      <SideSheet
        open={activeSheet === 'gallery'}
        onClose={handleCloseSheet}
        title="Artwork Gallery & Local Picker"
        subtitle={folderPathLabel || (project ? `outputs/${project.slug}/candidates` : undefined)}
        wide
      >
        {activeSheet === 'gallery' && project && (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <label className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-border-strong bg-surface-2 px-3 text-xs font-semibold hover:bg-surface-3">
                <Upload size={13} />
                <span>Upload Cover Art</span>
                <input
                  type="file"
                  accept="image/*"
                  className="sr-only"
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    e.target.value = '';
                    if (!f) return;
                    void withBusy('up_thumb_img', async () => {
                      const st = await api.uploadProjectImage(project.slug, f, 'thumbnail');
                      syncProjectMeta(st, true);
                      onNotify('Uploaded cover artwork.');
                    });
                  }}
                />
              </label>
              <label className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-border-strong bg-surface-2 px-3 text-xs font-semibold hover:bg-surface-3">
                <Upload size={13} />
                <span>Upload Video BG</span>
                <input
                  type="file"
                  accept="image/*"
                  className="sr-only"
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    e.target.value = '';
                    if (!f) return;
                    void withBusy('up_vid_img', async () => {
                      const st = await api.uploadProjectImage(project.slug, f, 'video');
                      syncProjectMeta(st, true);
                      setVideoImageMode('custom_image');
                      onNotify('Uploaded custom video background.');
                    });
                  }}
                />
              </label>
              <div className="relative flex-1 min-w-[180px]">
                <Search size={13} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-ink-muted" />
                <input
                  type="search"
                  placeholder="Filter candidates..."
                  value={folderFilter}
                  onChange={(e) => setFolderFilter(e.target.value)}
                  className="!pl-8 !py-1.5"
                />
              </div>
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
              {(project.candidates || [])
                .filter((c) => {
                  const q = folderFilter.trim().toLowerCase();
                  return !q || (c.reason || '').toLowerCase().includes(q) || c.id.toLowerCase().includes(q);
                })
                .map((cand) => {
                  const isCover = cand.id === project.selected_image_id;
                  const isBG = videoImageMode === 'custom_image' && cand.id === videoImageId;
                  const inTrackCycle = videoImageIds.includes(cand.id);
                  return (
                    <div
                      key={cand.id}
                      className={`flex flex-col gap-1.5 rounded-lg bg-surface-2 p-1.5 ${
                        isCover ? 'border-2 border-accent' : 'border border-border'
                      }`}
                    >
                      <img
                        src={cand.preview_url}
                        alt={cand.reason || 'Artwork candidate'}
                        className="aspect-video w-full rounded object-cover"
                      />
                      <div className="flex flex-wrap gap-1">
                        <Button
                          variant={isCover ? 'primary' : 'secondary'}
                          size="sm"
                          label={isCover ? 'Cover ✓' : 'Cover'}
                          className="flex-1"
                          onClick={() =>
                            void withBusy('sel_cover', async () => {
                              const st = await api.selectProjectImage(project.slug, cand.id, {
                                target: 'thumbnail',
                              });
                              syncProjectMeta(st, true);
                            })
                          }
                        />
                        <Button
                          variant={isBG ? 'primary' : 'ghost'}
                          size="sm"
                          label={isBG ? 'BG ✓' : 'BG'}
                          onClick={() => {
                            setVideoImageMode('custom_image');
                            setVideoImageId(cand.id);
                            void withBusy('sel_bg', async () => {
                              const st = await api.selectProjectImage(project.slug, cand.id, {
                                target: 'video',
                                videoImageMode: 'custom_image',
                              });
                              syncProjectMeta(st, true);
                            });
                          }}
                        />
                      </div>
                      {changeImagePerTrack && (
                        <button
                          type="button"
                          onClick={() =>
                            setVideoImageIds((prev) =>
                              prev.includes(cand.id)
                                ? prev.filter((id) => id !== cand.id)
                                : [...prev, cand.id],
                            )
                          }
                          className={`cursor-pointer rounded border px-1.5 py-0.5 text-[10.5px] font-semibold ${
                            inTrackCycle
                              ? 'border-info bg-info-bg text-info'
                              : 'border-border bg-surface text-ink-muted'
                          }`}
                        >
                          {inTrackCycle ? 'In Track Cycle ✓' : '+ Track Cycle'}
                        </button>
                      )}
                    </div>
                  );
                })}
            </div>

            {folderLoading ? (
              <div className="text-xs text-ink-muted">Scanning local candidate folder...</div>
            ) : (
              folderCandidates.length > 0 && (
                <details className="studio-disclosure">
                  <summary>All Local Folder Files ({folderCandidates.length})</summary>
                  <div className="grid grid-cols-3 gap-2 sm:grid-cols-5">
                    {folderCandidates
                      .filter((f) => !folderFilter.trim() || f.filename.toLowerCase().includes(folderFilter.toLowerCase()))
                      .map((item) => (
                        <button
                          key={item.filename}
                          type="button"
                          onClick={() =>
                            void withBusy('sel_folder_item', async () => {
                              if (item.candidate_id) {
                                const st = await api.selectProjectImage(project.slug, item.candidate_id, {
                                  target: 'thumbnail',
                                });
                                syncProjectMeta(st, true);
                              }
                            })
                          }
                          className="cursor-pointer rounded border border-border bg-surface p-1 text-left text-[10px] hover:border-accent"
                        >
                          <img
                            src={item.preview_url}
                            alt={item.filename}
                            className="aspect-video w-full rounded object-cover"
                          />
                          <div className="mt-1 truncate">{item.filename}</div>
                        </button>
                      ))}
                  </div>
                </details>
              )
            )}
          </div>
        )}
      </SideSheet>

      {/* SIDE SHEET C: Structured Thumbnail Prompt Editor */}
      <SideSheet
        open={activeSheet === 'prompt'}
        onClose={handleCloseSheet}
        title="Structured Thumbnail Prompt Editor"
        subtitle={activeThumbPreset ? `Preset: ${activeThumbPreset.label}` : 'Dynamic AI layout spec'}
      >
        {project && (
          <StructuredPromptEditor
            value={thumbPrompt}
            onChange={setThumbPrompt}
            defaultHeadline={thumbHeadline}
            defaultSubtitle={thumbSubtitle}
            defaultBrand={brandName}
            activePresetLabel={activeThumbPreset?.label}
            isDrafting={busy === 'draft_prompt'}
            onDraftStructured={() =>
              void withBusy('draft_prompt', async () => {
                const res = await api.thumbnailPrompt(project.slug, {
                  headline: thumbHeadline,
                  subtitle: thumbSubtitle,
                  thumbnail_preset_id: thumbnailPresetId || '__default__',
                });
                if (res.prompt) setThumbPrompt(res.prompt);
                onNotify('Drafted structured AI thumbnail prompt.');
              })
            }
          />
        )}
      </SideSheet>

      {/* SIDE SHEET D: Channel Schedule & Conflict Calendar */}
      <SideSheet
        open={activeSheet === 'calendar'}
        onClose={handleCloseSheet}
        title="Channel Schedule & Conflict Calendar"
        subtitle="Check live YouTube scheduled uploads & pick open UTC slots"
      >
        {activeSheet === 'calendar' && (
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <select
              value={scheduleTimeRange}
              onChange={(e) => setScheduleTimeRange(e.target.value as ScheduleTimeRange)}
              className="flex-1"
            >
              {SCHEDULE_TIME_RANGE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
            <Button
              variant="secondary"
              size="sm"
              label="Next Range"
              onClick={() => {
                const next = nextScheduleTimeRange(scheduleTimeRange);
                setScheduleTimeRange(next);
                void handleSuggestUTC(next);
              }}
            />
            <Button
              variant="primary"
              size="sm"
              label="Suggest UTC Slots"
              isLoading={busy === 'suggest_utc'}
              onClick={() => void handleSuggestUTC()}
            />
          </div>

          {scheduleTimeRange === 'custom' && (
            <div className="grid grid-cols-2 gap-2">
              <input
                type="number"
                min={0}
                max={23}
                value={customStartHour}
                onChange={(e) => setCustomStartHour(Number(e.target.value))}
                placeholder="Start UTC hr"
              />
              <input
                type="number"
                min={0}
                max={23}
                value={customEndHour}
                onChange={(e) => setCustomEndHour(Number(e.target.value))}
                placeholder="End UTC hr"
              />
            </div>
          )}

          {utcSuggestions.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {utcSuggestions.map((s) => (
                <button
                  key={s.publish_at}
                  type="button"
                  onClick={() => {
                    setScheduleAtLocal(toUTCDateTimeInput(s.publish_at));
                    setActiveSheet('none');
                    onNotify(`Selected slot ${s.utc_label}`);
                  }}
                  className="cursor-pointer rounded-full border border-border bg-surface-2 px-2.5 py-1 text-xs hover:border-accent"
                >
                  {s.utc_label} · {s.reason}
                </button>
              ))}
            </div>
          )}

          <ChannelSchedulePanel
            schedule={channelSchedule}
            loading={scheduleLoading}
            onRefresh={handleRefreshScheduleForce}
            candidateTimes={scheduleCandidateTimes}
          />
        </div>
        )}
      </SideSheet>

      {/* Native Upload Single Track Dialog */}
      <dialog
        ref={uploadDialogRef}
        aria-labelledby={uploadTitleId}
        {...({ closedby: 'any' } as Record<string, string>)}
        onClose={() => {
          if (uploadDialogRef.current) uploadDialogRef.current.returnValue = '';
          setShowUploadTrack(false);
        }}
        className="studio-dialog w-[min(92vw,440px)]"
      >
        <h1 id={uploadTitleId} className="m-0 text-base font-bold">
          Upload Single Audio Track
        </h1>
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (!singleTrackFile) {
              setSingleTrackErr('Choose an audio file first.');
              return;
            }
            setSingleTrackErr('');
            void withBusy('upload_track', async () => {
              const st = await api.uploadSingleTrack(singleTrackFile, singleTrackName);
              setSingleTrackFile(null);
              setSingleTrackName('');
              setShowUploadTrack(false);
              await onReloadProjects();
              hydratedSlugRef.current = st.slug;
              hydrateProject(st);
              onSelectSlug(st.slug);
              onNotify(`Created 1-track project "${st.name}".`);
            });
          }}
        >
          <label className="flex flex-col gap-1 text-xs">
            <span className="font-semibold text-ink-muted">Audio File *</span>
            <input
              type="file"
              accept="audio/*"
              onChange={(e) => {
                const f = e.target.files?.[0] || null;
                setSingleTrackFile(f);
                if (f && !singleTrackName) setSingleTrackName(f.name.replace(/\.[^.]+$/, ''));
              }}
            />
          </label>
          <label className="flex flex-col gap-1 text-xs">
            <span className="font-semibold text-ink-muted">Project Name</span>
            <input
              type="text"
              value={singleTrackName}
              onChange={(e) => setSingleTrackName(e.target.value)}
              placeholder="Late Night Rhodes Single"
            />
          </label>
          {singleTrackErr && <span className="text-xs font-semibold text-err">{singleTrackErr}</span>}
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" label="Cancel" onClick={() => setShowUploadTrack(false)} />
            <Button
              variant="primary"
              size="sm"
              type="submit"
              label="Create Project"
              isLoading={busy === 'upload_track'}
            />
          </div>
        </form>
      </dialog>

      {/* Native Drive Import Dialog */}
      <dialog
        ref={driveDialogRef}
        aria-labelledby={driveTitleId}
        {...({ closedby: 'any' } as Record<string, string>)}
        onClose={() => {
          if (driveDialogRef.current) driveDialogRef.current.returnValue = '';
          setShowDriveModal(false);
        }}
        className="studio-dialog w-[min(92vw,520px)]"
      >
        <div className="flex items-center justify-between gap-2">
          <h1 id={driveTitleId} className="m-0 text-base font-bold">
            Import Project from Google Drive
          </h1>
          <Badge variant={driveMounted ? 'success' : 'neutral'} label={driveMounted ? 'Local Drive' : 'OAuth API'} />
        </div>
        <div className="flex max-h-72 flex-col gap-1.5 overflow-y-auto">
          {driveItems.length === 0 ? (
            <div className="py-6 text-center text-xs text-ink-muted">No Drive projects found.</div>
          ) : (
            driveItems.map((item) => (
              <div
                key={item.rel_path}
                className="flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-2 px-3 py-2 text-xs"
              >
                <div className="min-w-0">
                  <div className="truncate font-semibold">{item.name}</div>
                  <div className="truncate text-[11px] text-ink-muted">{item.rel_path}</div>
                </div>
                <Button
                  variant="secondary"
                  size="sm"
                  label="Import"
                  isLoading={busy === `imp_${item.rel_path}`}
                  onClick={() =>
                    void withBusy(`imp_${item.rel_path}`, async () => {
                      const st = await api.importDriveProject({
                        source: item.source,
                        rel_path: item.rel_path,
                        target_name: item.name,
                        files: item.files || [],
                      });
                      setShowDriveModal(false);
                      await onReloadProjects();
                      onSelectSlug(st.slug);
                      onNotify(`Imported "${st.name}" from Drive.`);
                    })
                  }
                />
              </div>
            ))
          )}
        </div>
        <div className="flex justify-end">
          <Button variant="ghost" size="sm" label="Close" onClick={() => setShowDriveModal(false)} />
        </div>
      </dialog>
    </div>
  );
});
