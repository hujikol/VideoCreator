export interface ToolHealth {
  ffmpeg: boolean;
  ffprobe: boolean;
  yt_dlp: boolean;
  agy: boolean;
  chrome: boolean;
  synth_ready: boolean;
  youtube_secrets: boolean;
  youtube_token: boolean;
  drive_token?: boolean;
  rod_profile: boolean;
  unsplash_key: boolean;
  pexels_key: boolean;
  font_bold: string;
}

export interface SynthBinaryStatus {
  abc2midi: boolean;
  sfizz_render: boolean;
  fluidsynth: boolean;
  abc2midi_path?: string;
  sfizz_render_path?: string;
  fluidsynth_path?: string;
}

export interface SynthTranscriptionCaps {
  onnxruntime: boolean;
  librosa: boolean;
  demucs_onnx: boolean;
  providers: string[];
  selected_providers: string[];
  basic_pitch_ready: boolean;
  demucs_ready: boolean;
  demucs_model: string;
  models_dir?: string;
}

export interface SynthHealth {
  ok: boolean;
  os: string;
  sample_rate: number;
  max_render_workers: number;
  binaries: SynthBinaryStatus;
  sfz_count: number;
  soundfont_count: number;
  total_sounds: number;
  presets?: Record<string, { label?: string; description?: string }>;
  transcription?: SynthTranscriptionCaps;
}

export interface SynthStatus {
  state: 'stopped' | 'starting' | 'running' | 'error' | string;
  managed: boolean;
  url: string;
  last_error?: string;
  health?: SynthHealth | null;
  updated_at: string;
}

export interface SynthSoundEntry {
  id: string;
  engine: 'sfizz' | 'fluidsynth' | string;
  name: string;
  category: string;
  path?: string;
  soundfont?: string;
  program?: number;
  is_drum: boolean;
}

export interface SynthSampleABC {
  id: string;
  filename: string;
  name: string;
  abc: string;
}

export interface SynthHumanizeConfig {
  enabled: boolean;
  chord_roll_ms: number;
  velocity_scale: number;
  cc11_swells: boolean;
  timing_jitter_ms: number;
  swing?: number;
  feel_offset_ms?: number;
  drift_ms?: number;
  accent_strength?: number;
  phrase_dynamics?: boolean;
  legato?: number;
  sustain_pedal?: boolean;
  ghost_notes?: boolean;
}

export interface SynthNoteEvent {
  pitch: number;
  start: number;
  end: number;
  velocity: number;
}

export interface SynthTrackState {
  track_id: number;
  name: string;
  color: string;
  original_program: number;
  is_drum: boolean;
  sound_id: string;
  transpose: number;
  gain_db: number;
  pan: number;
  muted: boolean;
  solo: boolean;
  silent_warning: boolean;
  humanize: SynthHumanizeConfig;
  notes: SynthNoteEvent[];
}

export interface SynthMasteringConfig {
  preset: string;
  reverb_wet?: number;
  room_size?: number;
  warmth_db?: number;
}

export interface SynthAccuracyMetrics {
  chroma_similarity: number;
  onset_correlation: number;
  overall_score: number;
}

export interface SynthTranscribeSection {
  bar: number;
  end_bar: number;
  start_sec: number;
  end_sec: number;
  label: string;
  energy: number;
  chords?: string[];
}

export interface SynthJobState {
  job_id: string;
  title: string;
  abc: string;
  seed: number;
  version: number;
  duration_sec: number;
  sample_rate: number;
  audio_url: string;
  source_mode?: 'abc' | 'midi' | string;
  source_audio_url?: string;
  midi_url?: string;
  accuracy?: SynthAccuracyMetrics;
  abc_repairs?: string[];
  mastering: SynthMasteringConfig;
  tracks: SynthTrackState[];
  created_at: string;
  updated_at: string;
}

export interface ABCCompositionResult {
  title: string;
  abc: string;
  mastering_preset: string;
  detected_bpm: number;
  detected_key: string;
  meter?: string;
  mood_summary: string;
  instruments: string[];
  notes: string;
  chord_summary?: string;
  sections?: SynthTranscribeSection[];
  mode_used?: string;
  cache_hit?: boolean;
  elapsed_sec?: number;
  accuracy?: SynthAccuracyMetrics;
}

export interface YouTubeABCResponse {
  ok: boolean;
  composition: ABCCompositionResult;
  job?: SynthJobState | null;
  saved_slug?: string;
  saved_file?: string;
}

export interface SavedABCRevision {
  timestamp: string;
  note?: string;
  abc: string;
  mastering_preset?: string;
}

export interface SavedABCScore {
  id: string;
  title: string;
  filename: string;
  abc: string;
  prompt?: string;
  arrangement_style?: string;
  richness?: 'intimate' | 'rich' | 'lush' | string;
  instruments?: string[];
  bpm?: number;
  key?: string;
  meter?: string;
  mastering_preset?: string;
  min_duration_sec?: number;
  linked_track_file?: string;
  synth_job_id?: string;
  revisions?: SavedABCRevision[];
  created_at: string;
  updated_at: string;
}

export interface OperationStatus {
  step: string;
  slug?: string;
  state: 'idle' | 'running' | 'done' | 'error' | string;
  progress: number;
  message: string;
  error?: string;
  updated_at?: string;
}

export interface HealthResponse {
  ok: boolean;
  tools: ToolHealth;
  synth: SynthStatus;
  synth_health: SynthHealth | null;
  channel_brand: string;
  agy_model: string;
  drive_local_configured: boolean;
  drive_connected?: boolean;
  operations: Record<string, OperationStatus>;
}

export interface LogEvent {
  time?: string;
  level?: string;
  source?: string;
  stage?: string;
  progress?: number;
  message?: string;
}

export interface AlbumMoodProfile {
  main_mood: string;
  genre_core: string;
  instrumentation?: string[];
  mix_texture?: string;
  energy_level?: string;
  tempo_bpm?: number;
  key_family?: string;
  time_of_day?: string;
  visual_vibe?: string;
  color_palette?: string;
  forbidden_drifts?: string;
  source?: string;
}

export interface TrackSegment {
  label?: string;
  style: string;
  duration_sec: number;
  cfg_musiccoca?: number;
  temperature?: number;
  top_k?: number;
}

export interface GenerationSettings {
  preset?: string;
  mastering_preset?: string;
  reverb_wet?: number;
  room_size?: number;
  warmth_db?: number;
  max_abc_retries?: number;
  model_id?: string;
  duration_mode?: 'exact' | 'minimal';
  cfg_musiccoca?: number;
  temperature?: number;
  top_k?: number;
  chunk_sec?: number;
  crossfade_ms?: number;
  audio_format?: 'wav' | 'flac' | 'mp3' | 'wav32' | string;
  seed: number;
  save_to_drive?: boolean;
  takes_per_track?: number;
  max_rerolls?: number;
  quality_gate?: boolean;
}

export interface TrackQuality {
  score: number;
  passed: boolean;
  flags?: string[];
  duration_sec: number;
  peak_db: number;
  rms_db: number;
  crest_db: number;
  high_freq_ratio: number;
  spectral_flatness: number;
  low_mid_mud_ratio?: number;
  roughness?: number;
  takes_evaluated: number;
}

export interface ManifestTrack {
  filename: string;
  audio_url?: string;
  synth_job_id?: string;
  abc_notation?: string;
  mastering_preset?: string;
  spec: AlbumTrackSpec;
  seed?: unknown;
  quality: TrackQuality;
  updated_at: string;
}

export interface GenerationManifest {
  album_name: string;
  slug: string;
  engine?: string;
  mastering_preset?: string;
  model_id?: string;
  settings: GenerationSettings;
  tracks: ManifestTrack[];
  failed_tracks?: AlbumTrackSpec[];
  updated_at: string;
}

export interface PresetOption {
  id: string;
  label: string;
  description: string;
  settings: GenerationSettings;
}

export interface SampleAnalysis {
  window_label: string;
  start_sec: number;
  duration_sec: number;
  audio_path: string;
  caption: string;
  lyrics?: string;
  bpm: number;
  keyscale: string;
  timesignature: string;
  language?: string;
}

export interface ReferenceAnalysis {
  source_title: string;
  total_duration: number;
  samples: SampleAnalysis[];
  combined_caption: string;
  median_bpm: number;
  dominant_key: string;
  timesignature: string;
  dominant_language?: string;
  cohesion_note?: string;
  segmentation_note?: string;
  mood_profile?: AlbumMoodProfile;
  lyrics?: string;
}

export interface ReferenceHistoryEntry {
  id: string;
  created_at: string;
  source_type: 'file' | 'youtube' | string;
  source_input?: string;
  multi_sample: boolean;
  sample_count: number;
  sample_sec: number;
  temperature: number;
  analysis: ReferenceAnalysis;
}

export interface AlbumTrackSpec {
  title: string;
  caption: string;
  bpm: number;
  keyscale: string;
  timesignature?: string;
  duration_sec: number;
  duration_mode?: 'exact' | 'minimal';
  mood_note: string;
  arrangement_scale?: 'intimate' | 'band' | 'orchestra';
  segments?: TrackSegment[];
  abc_notation?: string;
  mastering_preset?: string;
}

export interface AlbumPlan {
  album_title: string;
  genre_summary: string;
  cleaned_base_caption: string;
  duration_mode?: 'exact' | 'minimal';
  timesignature?: string;
  arrangement_scale?: 'intimate' | 'band' | 'orchestra';
  start_track_number?: number;
  mood_profile?: AlbumMoodProfile;
  tracks: AlbumTrackSpec[];
}

export interface GenreListResponse {
  categories: string[];
  genres: string[];
  total_unique: number;
  dna?: Record<string, unknown>;
  sample_caption?: string;
  sample_meta?: Record<string, unknown>;
}

export interface Track {
  index: number;
  filename: string;
  path: string;
  clean_title: string;
  duration: number;
  sample_rate: number;
  channels: number;
}

export interface Chapter {
  index: number;
  title: string;
  start_sec: number;
  timestamp: string;
}

export interface ImageCandidate {
  id: string;
  provider: string;
  url: string;
  local_path: string;
  preview_url: string;
  width: number;
  height: number;
  photographer: string;
  photographer_url: string;
  attribution: string;
  score: number;
  reason: string;
  suggested_headline: string;
  suggested_subtitle: string;
}

export interface CandidateFolderItem {
  filename: string;
  candidate_id: string;
  provider: string;
  preview_url: string;
  photographer?: string;
  attribution?: string;
  reason?: string;
  score?: number;
  size_bytes: number;
  modified_at: string;
  in_pool: boolean;
  is_thumbnail: boolean;
  is_video_bg: boolean;
}

export interface CandidateFolderList {
  folder: string;
  count: number;
  items: CandidateFolderItem[];
}

export interface DynamicPromptCanvas {
  focal_subject: string;
  lighting_and_shading: string;
  color_palette: string;
}

export interface DynamicPromptTextLayer {
  role: string;
  text: string;
  position: string;
  font?: string;
  color?: string;
  effects?: string;
  style?: string;
}

export interface DynamicPromptSpec {
  canvas?: DynamicPromptCanvas;
  text_layers?: DynamicPromptTextLayer[];
  rules?: string[];
}

export interface ThumbnailLayout {
  position?: string;
  accent_hex?: string;
  style_notes?: string;
  mode?: string;
  prompt?: string;
  design_notes?: string;
}

export interface ThumbnailPreset {
  id: string;
  label: string;
  channel_url?: string;
  prompt: string;
  reference_images?: string[];
  allow_people?: boolean;
  updated_at?: string;
}

export interface SEOSkillPreset {
  id: string;
  label: string;
  channel_url?: string;
  prompt: string;
  title_formulas?: string;
  description_rules?: string;
  tag_strategy?: string;
  seed_tags?: string[];
  hashtags?: string[];
  updated_at?: string;
}

export interface ChannelVideo {
  id: string;
  title: string;
  description: string;
  url: string;
  playlist_id?: string;
  privacy_status?: string;
  publish_at?: string;
  published_at?: string;
  thumbnail_url?: string;
}

export interface SeoPackage {
  title_options: string[];
  selected_title: string;
  hook_paragraph: string;
  description: string;
  tags: string[];
  hashtags: string[];
  related_video_ids: string[];
  related_videos?: ChannelVideo[];
  playlist_ids?: string[];
  pinned_comment: string;
  thumbnail_headline: string;
  thumbnail_subtitle: string;
  duration_badge?: string;
  thumbnail_layout?: ThumbnailLayout;
}

export type ArtworkSearchMode = 'preset_ref' | 'blend' | 'mood';

export interface PublishConfig {
  target_minutes: number;
  crossfade_sec: number;
  channel_brand_name: string;
  show_spectrum: boolean;
  mastering_polish?: boolean;
  privacy_status: 'private' | 'unlisted' | 'public' | string;
  schedule_at?: string;
  ai_disclosure: boolean;
  video_language?: string;
  paid_promotion?: boolean;
  comment_moderation?: 'standard' | 'none' | 'strict' | 'hold_all' | string;
  playlist_id?: string;
  channel_style_id?: string;
  seo_preset_id?: string;
  thumbnail_preset_id?: string;
  artwork_search_mode?: ArtworkSearchMode | string;
  save_to_drive?: boolean;
  change_image_per_track?: boolean;
  video_image_ids?: string[];
  video_image_mode?: 'thumbnail' | 'plain_same' | 'custom_image' | string;
  video_image_id?: string;
}

export interface StudioEnhancementReport {
  end_screen_status: string;
  info_cards_status: string;
  pin_comment_status: string;
  schedule_status: string;
  disclosure_status: string;
  video_language_status?: string;
  paid_promo_status?: string;
  comment_moderation_status?: string;
  debug_screenshots?: string[];
}

export interface ProjectState {
  name: string;
  slug: string;
  project_dir: string;
  output_dir: string;
  source_track_path?: string;
  parent_project_slug?: string;
  status: string;
  last_error?: string;
  updated_at: string;
  tracks: Track[];
  master_audio_path?: string;
  master_duration: number;
  chapters?: Chapter[];
  mood_profile?: AlbumMoodProfile;
  image_queries?: string[];
  candidates?: ImageCandidate[];
  selected_image_id?: string;
  thumbnail_path?: string;
  thumbnail_preview?: string;
  thumbnail_approved?: boolean;
  channel_brand_png?: string;
  video_path?: string;
  video_ready?: boolean;
  video_size_mb?: number;
  video_preview_url?: string;
  session_interrupted?: boolean;
  interrupted_stage?: string;
  failed_stage?: '' | 'render' | 'publish' | 'studio_enhance' | string;
  last_action?: '' | 'render' | 'publish_only' | 'render_and_publish' | string;
  has_partial_video?: boolean;
  active_step?: string;
  channel_style_id?: string;
  seo_preset_id?: string;
  thumbnail_preset_id?: string;
  seo?: SeoPackage;
  publish_config: PublishConfig;
  youtube_video_id?: string;
  youtube_url?: string;
  studio_report?: StudioEnhancementReport;
  manifest?: GenerationManifest;
  saved_abc_scores?: SavedABCScore[];
}

export interface TopChannelVideo {
  id: string;
  title: string;
  view_count: number;
  url: string;
  thumbnail_url: string;
  local_thumb_path?: string;
  preview_thumb_url?: string;
  description_excerpt?: string;
  tags?: string[];
  hashtags?: string[];
}

export interface ChannelStyleProfile {
  id: string;
  channel_name: string;
  channel_url: string;
  analyzed_at: string;
  top_videos: TopChannelVideo[];
  title_patterns: string;
  description_structure: string;
  common_tags: string[];
  hashtag_style: string;
  thumbnail_layout: ThumbnailLayout;
  in_video_image_style: string;
  recommended_image_queries: string[];
}

export interface LearnChannelResult {
  profile: ChannelStyleProfile;
  thumbnail_preset: ThumbnailPreset;
  seo_preset: SEOSkillPreset;
}

export interface DriveProjectItem {
  name: string;
  source: 'google_drive' | 'local_drive' | string;
  rel_path: string;
  folder_id?: string;
  track_count: number;
  total_mb: number;
  files: string[];
}

export interface QueueJob {
  id: string;
  type: 'youtube_publish' | 'album_generate_and_publish' | string;
  project_slug?: string;
  album_name?: string;
  status: 'queued' | 'running' | 'completed' | 'failed' | 'cancelled' | string;
  run_at?: string;
  publish_at?: string;
  progress: number;
  message?: string;
  last_error?: string;
  publish_config: PublishConfig;
  generate_req?: Record<string, unknown>;
  thumbnail_mode?: 'individual' | 'shared' | string;
  shared_thumbnail_slug?: string;
  created_at: string;
  updated_at: string;
}

export type ScheduleTimeRange =
  | 'auto'
  | 'morning_utc'
  | 'daytime_utc'
  | 'evening_utc'
  | 'late_night_utc'
  | 'custom';

export interface UTCScheduleSuggestion {
  publish_at: string;
  utc_label: string;
  reason: string;
  time_range?: ScheduleTimeRange | string;
  range_label?: string;
}

export interface ScheduledSlot {
  id: string;
  source: 'youtube_scheduled' | 'youtube_recent' | 'local_queue' | string;
  title: string;
  publish_at: string;
  utc_label: string;
  status: string;
  url?: string;
  project_slug?: string;
  thumbnail_url?: string;
  is_upcoming: boolean;
}

export interface ChannelScheduleOverview {
  synced_at?: string;
  youtube_synced: boolean;
  youtube_warning?: string;
  upcoming: ScheduledSlot[];
  recent_published: ScheduledSlot[];
  occupied_times: string[];
}

export interface SingleTrackScheduleItem {
  filename: string;
  publish_at?: string;
  thumbnail_prompt?: string;
  title?: string;
  description?: string;
  headline?: string;
  subtitle?: string;
}

export interface PlaylistCatalog {
  playlists?: {
    id: string;
    title: string;
    privacy_status?: string;
    item_count?: number;
  }[];
  videos?: ChannelVideo[];
}

export interface DAWClip {
  id: string;
  track_id: string;
  title: string;
  source_file: string;
  audio_url?: string;
  start_sec: number;
  offset_sec: number;
  duration_sec: number;
  source_duration_sec: number;
  fade_in_sec: number;
  fade_out_sec: number;
  gain_db: number;
  mute?: boolean;
  color?: string;
}

export interface DAWTrackFX {
  high_pass_hz: number;
  low_pass_hz: number;
  eq_low_db: number;
  eq_mid_db: number;
  eq_high_db: number;
  comp_threshold_db: number;
  comp_ratio: number;
  reverb_mix: number;
}

export interface DAWTrack {
  id: string;
  name: string;
  volume_db: number;
  pan: number;
  mute: boolean;
  solo: boolean;
  fx: DAWTrackFX;
  clips: DAWClip[];
}

export interface DAWMasterFX extends DAWTrackFX {
  volume_db: number;
  normalize_lufs: boolean;
}

export interface DAWProjectSession {
  project_slug: string;
  project_name: string;
  bpm: number;
  sample_rate: number;
  tracks: DAWTrack[];
  master_fx: DAWMasterFX;
  updated_at?: string;
}

export interface DAWClipOption {
  filename: string;
  title: string;
  audio_url: string;
  source: 'project' | 'daw_clip' | string;
  duration: number;
}

export interface DAWSessionBundle {
  session: DAWProjectSession;
  available_clips: DAWClipOption[];
}

export interface DAWContinueResponse {
  clip: DAWClipOption;
  seed: number;
  conditioning: string;
  sample_rate: number;
  peaks: number[];
}
