import type {
  AlbumPlan,
  AlbumTrackSpec,
  CandidateFolderList,
  ChannelScheduleOverview,
  ChannelStyleProfile,
  DAWClipOption,
  DAWProjectSession,
  DAWSessionBundle,
  DriveProjectItem,
  DynamicPromptSpec,
  GenerationSettings,
  GenreListResponse,
  HealthResponse,
  LearnChannelResult,
  OperationStatus,
  PlaylistCatalog,
  PresetOption,
  ProjectState,
  PublishConfig,
  QueueJob,
  ReferenceAnalysis,
  ReferenceHistoryEntry,
  SavedABCScore,
  ScheduleTimeRange,
  ScheduledSlot,
  SEOSkillPreset,
  SingleTrackScheduleItem,
  SynthHealth,
  SynthHumanizeConfig,
  SynthJobState,
  SynthMasteringConfig,
  SynthSampleABC,
  SynthSoundEntry,
  SynthStatus,
  ThumbnailPreset,
  UTCScheduleSuggestion,
  YouTubeABCResponse,
} from './types';

async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  const text = await res.text();
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text) as Record<string, unknown>;
    } catch {
      throw new Error(`Invalid server response (${res.status}): ${text.slice(0, 140)}`);
    }
  }
  if (!res.ok) {
    const errMsg =
      typeof data.error === 'string' && data.error
        ? data.error
        : `Request failed (${res.status})`;
    throw new Error(errMsg);
  }
  return data as unknown as T;
}

function jsonPost<T>(url: string, body: unknown): Promise<T> {
  return apiFetch<T>(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

export const api = {
  getHealth: () => apiFetch<HealthResponse>('/api/health'),
  getPresets: () => apiFetch<{ presets: PresetOption[] }>('/api/presets'),
  getOperations: () =>
    apiFetch<{ operations: Record<string, OperationStatus> }>('/api/operations'),

  getSynthStatus: () =>
    apiFetch<{ synth: SynthStatus; synth_health: SynthHealth | null }>('/api/synth/status'),
  startSynth: () =>
    jsonPost<{ ok: boolean; synth: SynthStatus; synth_health: SynthHealth | null }>('/api/synth/start', {}),
  stopSynth: () =>
    jsonPost<{ ok: boolean; synth: SynthStatus }>('/api/synth/stop', {}),
  listSynthSounds: () =>
    apiFetch<{ counts: Record<string, number>; sounds: SynthSoundEntry[] }>('/api/synth/sounds'),
  rescanSynthSounds: () =>
    jsonPost<{ ok: boolean; counts: Record<string, number>; sounds: SynthSoundEntry[] }>('/api/synth/sounds/rescan', {}),
  listSynthSamples: () =>
    apiFetch<{ samples: SynthSampleABC[] }>('/api/synth/samples'),
  createSynthJob: (body: {
    abc: string;
    title?: string;
    preset?: string;
    seed?: number;
    reverb_wet?: number;
    room_size?: number;
    warmth_db?: number;
    min_duration_sec?: number;
    save_to_album?: string;
  }) =>
    jsonPost<{ ok: boolean; job: SynthJobState; saved_slug?: string; saved_file?: string }>(
      '/api/synth/jobs',
      body,
    ),
  listSynthJobs: (limit = 30) =>
    apiFetch<{ jobs: SynthJobState[] }>(`/api/synth/jobs?limit=${limit}`),
  getSynthJob: (jobId: string) =>
    apiFetch<SynthJobState>(`/api/synth/jobs/${encodeURIComponent(jobId)}`),
  saveSynthJobToProject: (jobId: string, body: { album_name: string; track_title?: string }) =>
    jsonPost<{ ok: boolean; saved_slug: string; saved_file: string }>(
      `/api/synth/jobs/${encodeURIComponent(jobId)}/save-to-project`,
      body,
    ),
  synthesizeYouTubeToABC: (body: {
    source_type?: 'youtube' | 'file';
    youtube_url?: string;
    file_path?: string;
    mode?: 'accurate' | 'fast' | 'solo';
    title?: string;
    custom_prompt?: string;
    start_sec?: number;
    duration_sec?: number;
    preset?: string;
    seed?: number;
    force_recompute?: boolean;
    save_to_album?: string;
  }) => jsonPost<YouTubeABCResponse>('/api/synth/transcribe', body),
  transcribeAudioToABC: (body: {
    source_type?: 'youtube' | 'file';
    youtube_url?: string;
    file_path?: string;
    mode?: 'accurate' | 'fast' | 'solo';
    title?: string;
    custom_prompt?: string;
    start_sec?: number;
    duration_sec?: number;
    preset?: string;
    seed?: number;
    force_recompute?: boolean;
    save_to_album?: string;
  }) => jsonPost<YouTubeABCResponse>('/api/synth/transcribe', body),
  rearrangeSongABC: (body: {
    source_abc: string;
    title?: string;
    mood_alteration?: string;
    direct_prompt?: string;
    preserve_melody?: boolean;
    target_instruments?: string[];
    arrangement_style?: string;
    richness?: 'intimate' | 'rich' | 'lush';
    target_key?: string;
    target_bpm?: number;
    time_signature?: string;
    mastering_preset?: string;
    custom_instructions?: string;
    min_duration_sec?: number;
    seed?: number;
    save_to_album?: string;
  }) => jsonPost<YouTubeABCResponse>('/api/synth/rearrange', body),
  generateABCFromPrompt: (body: {
    prompt: string;
    title?: string;
    arrangement_style?: string;
    richness?: 'intimate' | 'rich' | 'lush';
    target_instruments?: string[];
    target_key?: string;
    target_bpm?: number;
    time_signature?: string;
    mastering_preset?: string;
    min_duration_sec?: number;
    seed?: number;
    save_to_album?: string;
  }) => jsonPost<YouTubeABCResponse>('/api/synth/generate-abc', body),
  refineABCWithPrompt: (body: {
    current_abc: string;
    instruction: string;
    title?: string;
    arrangement_style?: string;
    richness?: 'intimate' | 'rich' | 'lush';
    target_instruments?: string[];
    target_key?: string;
    target_bpm?: number;
    time_signature?: string;
    mastering_preset?: string;
    min_duration_sec?: number;
    preserve_melody?: boolean;
    render?: boolean;
    seed?: number;
    save_to_album?: string;
    score_id?: string;
  }) => jsonPost<YouTubeABCResponse>('/api/synth/refine-abc', body),
  listProjectABCScores: (slug: string) =>
    apiFetch<{ ok: boolean; slug: string; scores: SavedABCScore[] }>(
      `/api/projects/${encodeURIComponent(slug)}/abc-scores`,
    ),
  saveABCScore: (body: {
    id?: string;
    album_name: string;
    title?: string;
    abc: string;
    prompt?: string;
    arrangement_style?: string;
    richness?: string;
    instruments?: string[];
    bpm?: number;
    key?: string;
    meter?: string;
    mastering_preset?: string;
    min_duration_sec?: number;
    linked_track_file?: string;
    synth_job_id?: string;
    revision_note?: string;
  }) =>
    jsonPost<{ ok: boolean; saved_slug: string; score: SavedABCScore; scores: SavedABCScore[] }>(
      '/api/synth/abc-scores',
      body,
    ),
  deleteProjectABCScore: (slug: string, id: string) =>
    apiFetch<{ ok: boolean; scores: SavedABCScore[] }>(
      `/api/projects/${encodeURIComponent(slug)}/abc-scores/${encodeURIComponent(id)}`,
      { method: 'DELETE' },
    ),
  patchSynthTrack: (
    jobId: string,
    trackId: number,
    patch: {
      sound_id?: string;
      transpose?: number;
      humanize?: SynthHumanizeConfig;
      gain_db?: number;
      pan?: number;
      muted?: boolean;
      solo?: boolean;
    },
    sync?: { slug?: string; filename?: string },
  ) => {
    const qs =
      sync?.slug && sync?.filename
        ? `?slug=${encodeURIComponent(sync.slug)}&filename=${encodeURIComponent(sync.filename)}`
        : '';
    return apiFetch<SynthJobState>(
      `/api/synth/jobs/${encodeURIComponent(jobId)}/tracks/${trackId}${qs}`,
      {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(patch),
      },
    );
  },
  remixSynthJob: (
    jobId: string,
    mastering: SynthMasteringConfig,
    sync?: { slug?: string; filename?: string },
  ) => {
    const qs =
      sync?.slug && sync?.filename
        ? `?slug=${encodeURIComponent(sync.slug)}&filename=${encodeURIComponent(sync.filename)}`
        : '';
    return jsonPost<SynthJobState>(
      `/api/synth/jobs/${encodeURIComponent(jobId)}/remix${qs}`,
      mastering,
    );
  },
  updateProjectTrackABC: (
    slug: string,
    body: { filename: string; abc_notation: string; mastering_preset?: string },
  ) =>
    jsonPost<{ ok: boolean; project: ProjectState; job: SynthJobState }>(
      `/api/projects/${encodeURIComponent(slug)}/update-track-abc`,
      body,
    ),

  // Studio DAW
  getDAWSession: (slug: string) =>
    apiFetch<DAWSessionBundle>(`/api/daw/${encodeURIComponent(slug)}/session`),
  saveDAWSession: (slug: string, session: DAWProjectSession) =>
    apiFetch<{ ok: boolean; session: DAWProjectSession }>(
      `/api/daw/${encodeURIComponent(slug)}/session`,
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(session),
      },
    ),
  getDAWPeaks: (slug: string, filename: string) =>
    apiFetch<{ ok: boolean; peaks: number[]; duration: number }>(
      `/api/daw/${encodeURIComponent(slug)}/peaks/${encodeURIComponent(filename)}`,
    ),
  uploadDAWClip: async (slug: string, file: File) => {
    const form = new FormData();
    form.append('file', file);
    return apiFetch<{ ok: boolean; clip: DAWClipOption }>(
      `/api/daw/${encodeURIComponent(slug)}/upload-clip`,
      { method: 'POST', body: form },
    );
  },
  bounceDAW: (
    slug: string,
    body: {
      target_project: string;
      filename: string;
      normalize_lufs: boolean;
      session: DAWProjectSession;
    },
  ) =>
    jsonPost<{ ok: boolean; filename: string; project: ProjectState }>(
      `/api/daw/${encodeURIComponent(slug)}/bounce`,
      body,
    ),

  uploadReference: async (file: File) => {
    const form = new FormData();
    form.append('file', file);
    return apiFetch<{ ok: boolean; file_path: string; filename: string }>(
      '/api/reference/upload',
      { method: 'POST', body: form },
    );
  },
  analyzeReferenceAsync: (body: {
    source_type: string;
    file_path?: string;
    youtube_url?: string;
    auto_segment?: boolean;
    multi_sample: boolean;
    sample_count: number;
    start_sec: number;
    sample_sec: number;
    temperature: number;
  }) => jsonPost<{ ok: boolean; async: boolean }>('/api/reference/analyze?async=1', body),
  getLatestAnalysis: () =>
    apiFetch<{ ok: boolean; analysis: ReferenceAnalysis | null }>('/api/reference/latest'),
  listReferenceHistory: () =>
    apiFetch<{ history: ReferenceHistoryEntry[] }>('/api/reference/history'),
  deleteReferenceHistory: (id: string) =>
    apiFetch<{ ok: boolean; history: ReferenceHistoryEntry[] }>(
      `/api/reference/history/${encodeURIComponent(id)}`,
      { method: 'DELETE' },
    ),
  planAlbum: (body: {
    analysis: ReferenceAnalysis;
    album_name: string;
    track_count: number;
    arrangement_scale?: 'intimate' | 'band' | 'orchestra';
    timesignature?: string;
    duration_sec: number;
    duration_mode: 'exact' | 'minimal';
    mood_tweak: string;
    genre_fusion: string;
    custom_prompt?: string;
    start_track_number?: number;
    existing_track_titles?: string[];
  }) => jsonPost<AlbumPlan>('/api/reference/plan-album', body),
  generateAlbum: (body: {
    plan: AlbumPlan;
    model_id: string;
    auto_stop_gpu: boolean;
    continue_album?: boolean;
    settings: GenerationSettings;
  }) => jsonPost<{ ok: boolean }>('/api/reference/generate-album', body),
  renumberProjectTracks: (slug: string) =>
    jsonPost<ProjectState>(`/api/projects/${slug}/renumber-tracks`, {}),
  rerollTrack: (
    slug: string,
    body: { filename: string; spec: AlbumTrackSpec; seed?: number; takes?: number },
  ) => jsonPost<ProjectState>(`/api/projects/${slug}/reroll-track`, body),
  retryFailedTracks: (slug: string) =>
    jsonPost<{ ok: boolean; slug: string }>(`/api/projects/${slug}/retry-failed-tracks`, {}),
  getGenres: (params: Record<string, string>) => {
    const qs = new URLSearchParams(params).toString();
    return apiFetch<GenreListResponse>(`/api/reference/genres?${qs}`);
  },

  listProjects: () => apiFetch<{ projects: ProjectState[] }>('/api/projects'),
  createProjectFolder: (name: string) =>
    jsonPost<ProjectState>('/api/projects', { name }),
  uploadSingleTrack: async (file: File, projectName?: string) => {
    const form = new FormData();
    form.append('file', file);
    if (projectName?.trim()) form.append('project_name', projectName.trim());
    return apiFetch<ProjectState>('/api/projects/upload-track', {
      method: 'POST',
      body: form,
    });
  },
  getProject: (slug: string) => apiFetch<ProjectState>(`/api/projects/${slug}`),
  prepareProject: (
    slug: string,
    body: {
      target_minutes: number;
      crossfade_sec: number;
      channel_brand_name: string;
      show_spectrum: boolean;
      mastering_polish?: boolean;
      channel_style_id?: string;
      seo_preset_id?: string;
      thumbnail_preset_id?: string;
      thumbnail_prompt?: string;
      artwork_search_mode?: string;
      reference_image_url?: string;
      video_image_mode?: string;
      video_image_id?: string;
    },
  ) => jsonPost<{ ok: boolean; slug: string }>(`/api/projects/${slug}/prepare`, body),
  detectProjectMood: (slug: string, force = true) =>
    jsonPost<ProjectState>(`/api/projects/${slug}/detect-mood`, { force }),
  regenerateProject: (
    slug: string,
    body: {
      section: string;
      channel_style_id?: string;
      seo_preset_id?: string;
      thumbnail_preset_id?: string;
      artwork_search_mode?: string;
      reference_image_url?: string;
      avoid_titles?: string[];
      avoid_headlines?: string[];
      selected_title?: string;
      thumbnail_headline?: string;
      thumbnail_subtitle?: string;
      thumbnail_prompt?: string;
      variation_seed?: number;
    },
  ) => jsonPost<ProjectState>(`/api/projects/${slug}/regenerate`, body),
  saveProjectToDrive: (slug: string) =>
    jsonPost<{ ok: boolean; location: string }>(`/api/projects/${slug}/save-drive`, {}),
  listCandidateFiles: (slug: string) =>
    apiFetch<CandidateFolderList>(`/api/projects/${encodeURIComponent(slug)}/candidate-files`),
  selectProjectImage: (
    slug: string,
    candidateId: string,
    opts?: {
      target?: 'thumbnail' | 'video';
      videoImageMode?: 'thumbnail' | 'plain_same' | 'custom_image';
      filename?: string;
    },
  ) =>
    jsonPost<ProjectState>(`/api/projects/${slug}/select-image`, {
      candidate_id: candidateId,
      target: opts?.target,
      video_image_mode: opts?.videoImageMode,
      filename: opts?.filename,
    }),
  uploadProjectImage: async (slug: string, file: File, target?: 'thumbnail' | 'video') => {
    const form = new FormData();
    form.append('file', file);
    const qs = target ? `?target=${encodeURIComponent(target)}` : '';
    return apiFetch<ProjectState>(`/api/projects/${slug}/upload-image${qs}`, {
      method: 'POST',
      body: form,
    });
  },
  thumbnailPrompt: (
    slug: string,
    body: {
      headline: string;
      subtitle: string;
      prompt?: string;
      channel_style_id?: string;
      seo_preset_id?: string;
      thumbnail_preset_id?: string;
      selected_title?: string;
    },
  ) =>
    jsonPost<{
      ok: boolean;
      prompt: string;
      recommended_headline?: string;
      recommended_subtitle?: string;
      spec?: DynamicPromptSpec;
    }>(`/api/projects/${slug}/thumbnail-prompt`, body),
  thumbnailPreview: (
    slug: string,
    body: {
      headline: string;
      subtitle: string;
      prompt?: string;
      channel_style_id?: string;
      seo_preset_id?: string;
      thumbnail_preset_id?: string;
      selected_title?: string;
    },
  ) => jsonPost<ProjectState>(`/api/projects/${slug}/thumbnail-preview`, body),

  listThumbnailPresets: () =>
    apiFetch<{ presets: ThumbnailPreset[] }>('/api/thumbnail-presets'),
  saveThumbnailPreset: (preset: Partial<ThumbnailPreset>) =>
    jsonPost<{ ok: boolean; preset: ThumbnailPreset; presets: ThumbnailPreset[] }>(
      '/api/thumbnail-presets',
      preset,
    ),
  deleteThumbnailPreset: (id: string) =>
    apiFetch<{ ok: boolean; presets: ThumbnailPreset[] }>(
      `/api/thumbnail-presets/${encodeURIComponent(id)}`,
      { method: 'DELETE' },
    ),
  uploadPresetRefImage: async (id: string, file: File) => {
    const form = new FormData();
    form.append('file', file);
    return apiFetch<{ ok: boolean; preset: ThumbnailPreset; presets: ThumbnailPreset[] }>(
      `/api/thumbnail-presets/${encodeURIComponent(id)}/images`,
      { method: 'POST', body: form },
    );
  },
  removePresetRefImage: (id: string, url: string) =>
    apiFetch<{ ok: boolean; preset: ThumbnailPreset; presets: ThumbnailPreset[] }>(
      `/api/thumbnail-presets/${encodeURIComponent(id)}/images`,
      {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url }),
      },
    ),

  listSEOPresets: () => apiFetch<{ presets: SEOSkillPreset[] }>('/api/seo-presets'),
  saveSEOPreset: (preset: Partial<SEOSkillPreset>) =>
    jsonPost<{ ok: boolean; preset: SEOSkillPreset; presets: SEOSkillPreset[] }>(
      '/api/seo-presets',
      preset,
    ),
  deleteSEOPreset: (id: string) =>
    apiFetch<{ ok: boolean; presets: SEOSkillPreset[] }>(
      `/api/seo-presets/${encodeURIComponent(id)}`,
      { method: 'DELETE' },
    ),

  updateProjectSEO: (
    slug: string,
    body: { seo?: ProjectState['seo']; publish_config?: PublishConfig },
  ) => jsonPost<ProjectState>(`/api/projects/${slug}/seo`, body),
  renderProject: (slug: string, pub: PublishConfig & { start_from_zero?: boolean }) =>
    jsonPost<{ ok: boolean; slug: string }>(`/api/projects/${slug}/render`, pub),
  resetProject: (slug: string, scope: 'render' | 'all') =>
    jsonPost<ProjectState>(`/api/projects/${slug}/reset`, { scope }),
  cancelProject: (slug: string) =>
    jsonPost<{ ok: boolean; cancelled: boolean }>(`/api/projects/${slug}/cancel`, {}),
  publishProjectOnly: (slug: string, pub: PublishConfig) =>
    jsonPost<{ ok: boolean; slug: string }>(`/api/projects/${slug}/publish-only`, pub),
  publishProject: (slug: string, pub: PublishConfig) =>
    jsonPost<{ ok: boolean; slug: string }>(`/api/projects/${slug}/publish`, pub),
  retryProject: (slug: string, pub: PublishConfig) =>
    jsonPost<{ ok: boolean; slug: string }>(`/api/projects/${slug}/retry`, pub),

  listDriveProjects: () =>
    apiFetch<{ drive_mounted: boolean; projects: DriveProjectItem[] }>(
      '/api/drive/projects',
    ),
  importDriveProject: (body: {
    source: string;
    rel_path: string;
    target_name?: string;
    files: string[];
  }) => jsonPost<ProjectState>('/api/drive/import', body),

  listChannelProfiles: () =>
    apiFetch<{ profiles: ChannelStyleProfile[] }>('/api/channels/profiles'),
  learnChannelStyle: (channelUrl: string) =>
    jsonPost<LearnChannelResult>('/api/channels/learn', {
      channel_url: channelUrl,
    }),

  getPlaylists: (refresh = true) =>
    apiFetch<PlaylistCatalog>(
      refresh ? '/api/youtube/playlists?refresh=1' : '/api/youtube/playlists?cached=1',
    ),
  getYouTubeSchedule: (refresh = false) =>
    apiFetch<ChannelScheduleOverview>(
      refresh ? '/api/youtube/schedule?refresh=1' : '/api/youtube/schedule',
    ),
  batchSingleTracks: (
    slug: string,
    body: {
      action: 'open' | 'ensure' | 'prepare_only' | 'schedule_queue';
      tracks: SingleTrackScheduleItem[];
      thumbnail_mode?: 'individual' | 'shared';
      channel_style_id?: string;
      seo_preset_id?: string;
      thumbnail_preset_id?: string;
      thumbnail_prompt?: string;
      artwork_search_mode?: string;
      video_image_mode?: string;
      show_spectrum?: boolean;
      mastering_polish?: boolean;
      channel_brand_name?: string;
      playlist_id?: string;
      privacy_status?: string;
      ai_disclosure?: boolean;
      save_to_drive?: boolean;
    },
  ) =>
    jsonPost<{
      ok: boolean;
      started?: boolean;
      project?: ProjectState;
      projects?: ProjectState[];
      jobs?: QueueJob[];
      shared_thumb?: boolean;
    }>(`/api/projects/${slug}/single-tracks`, body),
  suggestScheduleUTC: (params?: {
    slug?: string;
    count?: number;
    interval_hours?: number;
    start_after?: string;
    time_range?: ScheduleTimeRange;
    start_hour?: number;
    end_hour?: number;
    min_gap_hours?: number;
    refresh?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params?.slug) qs.set('slug', params.slug);
    if (params?.count) qs.set('count', String(params.count));
    if (params?.interval_hours) qs.set('interval_hours', String(params.interval_hours));
    if (params?.start_after) qs.set('start_after', params.start_after);
    if (params?.time_range && params.time_range !== 'auto') qs.set('time_range', params.time_range);
    if (params?.time_range === 'custom') {
      if (params.start_hour !== undefined) qs.set('start_hour', String(params.start_hour));
      if (params.end_hour !== undefined) qs.set('end_hour', String(params.end_hour));
    }
    if (params?.min_gap_hours) qs.set('min_gap_hours', String(params.min_gap_hours));
    if (params?.refresh) qs.set('refresh', '1');
    const q = qs.toString();
    return apiFetch<{
      suggestions: UTCScheduleSuggestion[];
      schedule?: ChannelScheduleOverview;
    }>(`/api/youtube/suggest-schedule${q ? `?${q}` : ''}`);
  },
  connectStudio: () => jsonPost<{ ok: boolean }>('/api/studio/connect', {}),

  listQueue: () => apiFetch<{ paused: boolean; jobs: QueueJob[] }>('/api/queue'),
  addQueueJob: (job: Partial<QueueJob>) => jsonPost<QueueJob>('/api/queue', job),
  addQueueBatch: (jobs: Partial<QueueJob>[]) =>
    jsonPost<{ jobs: QueueJob[] }>('/api/queue/batch', { jobs }),
  runQueueJob: (id: string) => jsonPost<{ ok: boolean }>(`/api/queue/${id}/run`, {}),
  retryQueueJob: (id: string) => jsonPost<{ ok: boolean }>(`/api/queue/${id}/retry`, {}),
  removeQueueJob: (id: string) =>
    apiFetch<{ ok: boolean }>(`/api/queue/${id}`, { method: 'DELETE' }),
  pauseQueue: (paused: boolean) =>
    jsonPost<{ paused: boolean }>('/api/queue/pause', { paused }),
};

export const YT_TITLE_MAX = 100;
export const YT_TAGS_MAX = 500;
export const YT_DESC_MAX = 5000;

export function countRunes(str: string): number {
  return Array.from(str || '').length;
}

export function hasForbiddenYouTubeAngles(str: string): boolean {
  return /[<>]/.test(str || '');
}

/**
 * Exact YouTube Studio tag character budget calculation:
 * multi-word tags count +2 quotes internally, plus 1 comma between tags.
 */
export function youtubeTagsCharCount(input: string | string[]): number {
  const raw = Array.isArray(input) ? input : (input || '').split(',');
  let total = 0;
  let count = 0;
  for (const item of raw) {
    const clean = item.replace(/[<>"]/g, '').replace(/\s+/g, ' ').trim();
    if (!clean) continue;
    let cost = countRunes(clean);
    if (clean.includes(' ')) cost += 2;
    if (count > 0) total += 1;
    total += cost;
    count++;
  }
  return total;
}

export function toLocalDateTimeInput(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(
    d.getHours(),
  )}:${pad(d.getMinutes())}`;
}

export function fromLocalDateTimeInput(val: string): string {
  if (!val.trim()) return '';
  const d = new Date(val);
  if (Number.isNaN(d.getTime())) return '';
  return d.toISOString();
}

export function toUTCDateTimeInput(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(
    d.getUTCHours(),
  )}:${pad(d.getUTCMinutes())}`;
}

export function fromUTCDateTimeInput(val: string): string {
  const s = (val || '').trim();
  if (!s) return '';
  const normalized = s.endsWith('Z') ? s : s.length === 16 ? `${s}:00Z` : `${s}Z`;
  const d = new Date(normalized);
  if (Number.isNaN(d.getTime())) return '';
  return d.toISOString();
}

export function formatLocalFromUTC(utcValOrIso?: string): string {
  const iso = (utcValOrIso || '').trim();
  if (!iso) return '';
  const d = new Date(iso.endsWith('Z') ? iso : `${iso.length === 16 ? `${iso}:00` : iso}Z`);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString();
}

export { buildStructuredArtPromptTemplate } from './utils/thumbnailPrompt';
