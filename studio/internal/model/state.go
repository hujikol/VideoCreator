package model

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Track represents a discovered local audio file inside a project folder.
type Track struct {
	Index      int     `json:"index"`
	Filename   string  `json:"filename"`
	Path       string  `json:"path"`
	CleanTitle string  `json:"clean_title"`
	Duration   float64 `json:"duration"`
	SampleRate int     `json:"sample_rate"`
	Channels   int     `json:"channels"`
}

// Chapter represents one YouTube chapter timestamp entry.
type Chapter struct {
	Index     int     `json:"index"`
	Title     string  `json:"title"`
	StartSec  float64 `json:"start_sec"`
	Timestamp string  `json:"timestamp"`
}

// ReferenceRequest configures audio extraction and reverse-prompting from a video, audio file, or YouTube URL.
type ReferenceRequest struct {
	SourceType  string  `json:"source_type"` // "file" | "youtube"
	FilePath    string  `json:"file_path,omitempty"`
	YouTubeURL  string  `json:"youtube_url,omitempty"`
	AutoSegment *bool   `json:"auto_segment,omitempty"` // nil/true = automatic single-vs-long segmentation
	MultiSample bool    `json:"multi_sample"`
	SampleCount int     `json:"sample_count"`
	StartSec    float64 `json:"start_sec"`
	SampleSec   float64 `json:"sample_sec"`
	Temperature float64 `json:"temperature"`
}

// AlbumMoodProfile captures the real musical mood, sonic identity, and visual atmosphere of an album.
type AlbumMoodProfile struct {
	MainMood        string   `json:"main_mood"`
	GenreCore       string   `json:"genre_core"`
	Instrumentation []string `json:"instrumentation,omitempty"`
	MixTexture      string   `json:"mix_texture,omitempty"`
	EnergyLevel     string   `json:"energy_level,omitempty"`
	TempoBPM        int      `json:"tempo_bpm,omitempty"`
	KeyFamily       string   `json:"key_family,omitempty"`
	TimeOfDay       string   `json:"time_of_day,omitempty"`
	VisualVibe      string   `json:"visual_vibe,omitempty"`
	ColorPalette    string   `json:"color_palette,omitempty"`
	ForbiddenDrifts string   `json:"forbidden_drifts,omitempty"`
	Source          string   `json:"source,omitempty"` // "step_c_plan" | "audio_listen" | "reference_analysis"
}

// SampleAnalysis holds understand_music output for one extracted audio slice.
type SampleAnalysis struct {
	WindowLabel   string  `json:"window_label"`
	StartSec      float64 `json:"start_sec"`
	DurationSec   float64 `json:"duration_sec"`
	AudioPath     string  `json:"audio_path"`
	Caption       string  `json:"caption"`
	Lyrics        string  `json:"lyrics"`
	BPM           int     `json:"bpm"`
	Keyscale      string  `json:"keyscale"`
	Timesignature string  `json:"timesignature"`
	Language      string  `json:"language"`
}

// ReferenceAnalysis aggregates one or more sample analyses from a reference track or long mix.
type ReferenceAnalysis struct {
	SourceTitle      string            `json:"source_title"`
	TotalDuration    float64           `json:"total_duration"`
	Samples          []SampleAnalysis  `json:"samples"`
	CombinedCaption  string            `json:"combined_caption"`
	MedianBPM        int               `json:"median_bpm"`
	DominantKey      string            `json:"dominant_key"`
	Timesignature    string            `json:"timesignature"`
	DominantLanguage string            `json:"dominant_language,omitempty"`
	CohesionNote     string            `json:"cohesion_note,omitempty"`
	SegmentationNote string            `json:"segmentation_note,omitempty"`
	MoodProfile      *AlbumMoodProfile `json:"mood_profile,omitempty"`
	Lyrics           string            `json:"lyrics"`
}

// ReferenceHistoryEntry persists a reverse-engineered video/audio analysis so it survives server restarts.
type ReferenceHistoryEntry struct {
	ID          string            `json:"id"`
	CreatedAt   time.Time         `json:"created_at"`
	SourceType  string            `json:"source_type"` // file | youtube
	SourceInput string            `json:"source_input,omitempty"`
	MultiSample bool              `json:"multi_sample"`
	SampleCount int               `json:"sample_count"`
	SampleSec   float64           `json:"sample_sec"`
	Temperature float64           `json:"temperature"`
	Analysis    ReferenceAnalysis `json:"analysis"`
}

// TrackSegment defines one evolving musical section passed to Magenta RealTime 2 generate_sections().
type TrackSegment struct {
	Label        string   `json:"label,omitempty"`
	Style        string   `json:"style"`
	DurationSec  float64  `json:"duration_sec"`
	CFGMusicCoCa *float64 `json:"cfg_musiccoca,omitempty"`
	Temperature  *float64 `json:"temperature,omitempty"`
	TopK         *int     `json:"top_k,omitempty"`
}

// AlbumTrackSpec defines one planned instrumental track to be synthesized locally from ABC 2.1 notation.
type AlbumTrackSpec struct {
	Title            string         `json:"title"`
	Caption          string         `json:"caption"`
	BPM              int            `json:"bpm"`
	Keyscale         string         `json:"keyscale"`
	Timesignature    string         `json:"timesignature,omitempty"`
	DurationSec      float64        `json:"duration_sec"`
	DurationMode     string         `json:"duration_mode,omitempty"` // exact | minimal
	MoodNote         string         `json:"mood_note"`
	ArrangementScale string         `json:"arrangement_scale,omitempty"` // intimate | band | orchestra
	Segments         []TrackSegment `json:"segments,omitempty"`
	ABCNotation      string         `json:"abc_notation,omitempty"`
	MasteringPreset  string         `json:"mastering_preset,omitempty"`
	// Legacy fields kept omitempty for backward compatibility with older saved manifests.
	Instrumental  bool   `json:"instrumental,omitempty"`
	VocalLanguage string `json:"vocal_language,omitempty"`
	LyricsMode    string `json:"lyrics_mode,omitempty"`
	Lyrics        string `json:"lyrics,omitempty"`
}

// AlbumPlan holds the agy.exe-generated N-track album blueprint.
type AlbumPlan struct {
	AlbumTitle         string            `json:"album_title"`
	GenreSummary       string            `json:"genre_summary"`
	CleanedBaseCaption string            `json:"cleaned_base_caption"`
	MoodProfile        *AlbumMoodProfile `json:"mood_profile,omitempty"`
	DurationMode       string            `json:"duration_mode,omitempty"` // exact | minimal
	Timesignature      string            `json:"timesignature,omitempty"`
	ArrangementScale   string            `json:"arrangement_scale,omitempty"` // intimate | band | orchestra
	StartTrackNumber   int               `json:"start_track_number,omitempty"`
	Tracks             []AlbumTrackSpec  `json:"tracks"`
	// Legacy fields kept omitempty for compatibility.
	VocalLanguage string `json:"vocal_language,omitempty"`
	LyricsMode    string `json:"lyrics_mode,omitempty"`
}

// GenerationSettings exposes Local ABC Synthesizer mastering parameters and quality gate settings.
type GenerationSettings struct {
	Preset          string   `json:"preset,omitempty"` // jazz_club | cinematic_hall | intimate_room | lofi_tape | dry
	MasteringPreset string   `json:"mastering_preset,omitempty"`
	ReverbWet       *float64 `json:"reverb_wet,omitempty"`
	RoomSize        *float64 `json:"room_size,omitempty"`
	WarmthDB        *float64 `json:"warmth_db,omitempty"`
	MaxABCRetries   int      `json:"max_abc_retries,omitempty"`
	DurationMode    string   `json:"duration_mode,omitempty"` // exact | minimal
	AudioFormat     string   `json:"audio_format,omitempty"`  // wav
	Seed            int      `json:"seed"`
	SaveToDrive     bool     `json:"save_to_drive,omitempty"`
	QualityGate     *bool    `json:"quality_gate,omitempty"`
	// Legacy omitempty fields for compatibility with previously saved manifests
	ModelID       string   `json:"model_id,omitempty"`
	CFGMusicCoCa  *float64 `json:"cfg_musiccoca,omitempty"`
	Temperature   *float64 `json:"temperature,omitempty"`
	TopK          *int     `json:"top_k,omitempty"`
	ChunkSec      *float64 `json:"chunk_sec,omitempty"`
	CrossfadeMS   *int     `json:"crossfade_ms,omitempty"`
	TakesPerTrack int      `json:"takes_per_track,omitempty"`
	MaxRerolls    int      `json:"max_rerolls,omitempty"`
}

// TrackQuality stores acoustic quality screening metrics for one generated track.
type TrackQuality struct {
	Score            int      `json:"score"`
	Passed           bool     `json:"passed"`
	Flags            []string `json:"flags,omitempty"`
	DurationSec      float64  `json:"duration_sec"`
	PeakDB           float64  `json:"peak_db"`
	RMSDB            float64  `json:"rms_db"`
	CrestDB          float64  `json:"crest_db"`
	HighFreqRatio    float64  `json:"high_freq_ratio"`
	SpectralFlatness float64  `json:"spectral_flatness"`
	LowMidMudRatio   float64  `json:"low_mid_mud_ratio,omitempty"`
	Roughness        float64  `json:"roughness,omitempty"`
	TakesEvaluated   int      `json:"takes_evaluated"`
}

// ManifestTrack persists generation provenance for one track so Studio can audition, swap sounds, and reroll it.
type ManifestTrack struct {
	Filename        string         `json:"filename"`
	AudioURL        string         `json:"audio_url,omitempty"`
	SynthJobID      string         `json:"synth_job_id,omitempty"`
	ABCNotation     string         `json:"abc_notation,omitempty"`
	MasteringPreset string         `json:"mastering_preset,omitempty"`
	Spec            AlbumTrackSpec `json:"spec"`
	Seed            any            `json:"seed,omitempty"`
	Quality         TrackQuality   `json:"quality"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

// GenerationManifest persists album generation settings and per-track prompts/ABC/scores in outputs/<slug>/generation_manifest.json.
type GenerationManifest struct {
	AlbumName       string             `json:"album_name"`
	Slug            string             `json:"slug"`
	Engine          string             `json:"engine,omitempty"` // "abc-synth"
	MasteringPreset string             `json:"mastering_preset,omitempty"`
	ModelID         string             `json:"model_id,omitempty"`
	DiTModel        string             `json:"dit_model,omitempty"`
	LMModel         string             `json:"lm_model,omitempty"`
	Settings        GenerationSettings `json:"settings"`
	Tracks          []ManifestTrack    `json:"tracks"`
	FailedTracks    []AlbumTrackSpec   `json:"failed_tracks,omitempty"`
	UpdatedAt       time.Time          `json:"updated_at"`
}

// ImageCandidate represents a scored Unsplash/Pexels or local image option.
type ImageCandidate struct {
	ID                string  `json:"id"`
	Provider          string  `json:"provider"` // unsplash | pexels | local
	URL               string  `json:"url"`
	LocalPath         string  `json:"local_path"`
	PreviewURL        string  `json:"preview_url"`
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	Photographer      string  `json:"photographer"`
	PhotographerURL   string  `json:"photographer_url"`
	Attribution       string  `json:"attribution"`
	Score             float64 `json:"score"`
	Reason            string  `json:"reason"`
	SuggestedHeadline string  `json:"suggested_headline"`
	SuggestedSubtitle string  `json:"suggested_subtitle"`
}

// ThumbnailLayout configures how thumbnail typography & accent elements are positioned.
type ThumbnailLayout struct {
	Position    string `json:"position,omitempty"` // bottom_left | center | top_left | clean_minimal
	AccentHex   string `json:"accent_hex,omitempty"`
	StyleNotes  string `json:"style_notes,omitempty"`
	Mode        string `json:"mode,omitempty"` // static | dynamic_ai
	Prompt      string `json:"prompt,omitempty"`
	DesignNotes string `json:"design_notes,omitempty"`
}

// ThumbnailPreset stores a reusable Creative Direction Preset with detailed prompt and reference images.
type ThumbnailPreset struct {
	ID              string    `json:"id"`
	Label           string    `json:"label"`
	ChannelURL      string    `json:"channel_url,omitempty"`
	Prompt          string    `json:"prompt"`
	ReferenceImages []string  `json:"reference_images,omitempty"`
	AllowPeople     bool      `json:"allow_people,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// SEOSkillPreset stores a reusable YouTube copywriting & recommendation-discovery skill prompt.
type SEOSkillPreset struct {
	ID               string    `json:"id"`
	Label            string    `json:"label"`
	ChannelURL       string    `json:"channel_url,omitempty"`
	Prompt           string    `json:"prompt"`
	TitleFormulas    string    `json:"title_formulas,omitempty"`
	DescriptionRules string    `json:"description_rules,omitempty"`
	TagStrategy      string    `json:"tag_strategy,omitempty"`
	SeedTags         []string  `json:"seed_tags,omitempty"`
	Hashtags         []string  `json:"hashtags,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// TopChannelVideo stores one of a studied YouTube channel's top 5 performing videos.
type TopChannelVideo struct {
	ID                 string   `json:"id"`
	Title              string   `json:"title"`
	ViewCount          uint64   `json:"view_count"`
	URL                string   `json:"url"`
	ThumbnailURL       string   `json:"thumbnail_url"`
	LocalThumbPath     string   `json:"local_thumb_path,omitempty"`
	PreviewThumbURL    string   `json:"preview_thumb_url,omitempty"`
	DescriptionExcerpt string   `json:"description_excerpt,omitempty"`
	Tags               []string `json:"tags,omitempty"`
	Hashtags           []string `json:"hashtags,omitempty"`
}

// ChannelStyleProfile holds learned top-5 patterns from a reference YouTube channel.
type ChannelStyleProfile struct {
	ID                      string            `json:"id"`
	ChannelName             string            `json:"channel_name"`
	ChannelURL              string            `json:"channel_url"`
	AnalyzedAt              time.Time         `json:"analyzed_at"`
	TopVideos               []TopChannelVideo `json:"top_videos"`
	TitlePatterns           string            `json:"title_patterns"`
	DescriptionStructure    string            `json:"description_structure"`
	CommonTags              []string          `json:"common_tags"`
	HashtagStyle            string            `json:"hashtag_style"`
	ThumbnailLayout         ThumbnailLayout   `json:"thumbnail_layout"`
	InVideoImageStyle       string            `json:"in_video_image_style"`
	RecommendedImageQueries []string          `json:"recommended_image_queries"`
}

// ChannelVideo summarizes an existing video or playlist on the user's channel for cross-linking and schedule inspection.
type ChannelVideo struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	URL           string `json:"url"`
	PlaylistID    string `json:"playlist_id,omitempty"`
	PrivacyStatus string `json:"privacy_status,omitempty"`
	PublishAt     string `json:"publish_at,omitempty"`
	PublishedAt   string `json:"published_at,omitempty"`
	ThumbnailURL  string `json:"thumbnail_url,omitempty"`
}

// SeoPackage stores generated and user-editable YouTube metadata.
type SeoPackage struct {
	TitleOptions      []string         `json:"title_options"`
	SelectedTitle     string           `json:"selected_title"`
	HookParagraph     string           `json:"hook_paragraph"`
	Description       string           `json:"description"`
	Tags              []string         `json:"tags"`
	Hashtags          []string         `json:"hashtags"`
	RelatedVideoIDs   []string         `json:"related_video_ids"`
	RelatedVideos     []ChannelVideo   `json:"related_videos,omitempty"`
	PlaylistIDs       []string         `json:"playlist_ids,omitempty"`
	PinnedComment     string           `json:"pinned_comment"`
	ThumbnailHeadline string           `json:"thumbnail_headline"`
	ThumbnailSubtitle string           `json:"thumbnail_subtitle"`
	DurationBadge     string           `json:"duration_badge"`
	ThumbnailLayout   *ThumbnailLayout `json:"thumbnail_layout,omitempty"`
}

// PublishConfig holds per-project rendering & upload options.
type PublishConfig struct {
	TargetMinutes       int      `json:"target_minutes"` // 0=natural, 60=1h, 120=2h
	CrossfadeSec        float64  `json:"crossfade_sec"`
	ChannelBrandName    string   `json:"channel_brand_name"`
	ShowSpectrum        bool     `json:"show_spectrum"`
	MasteringPolish     *bool    `json:"mastering_polish,omitempty"` // nil/true = gentle 28 Hz HPF + 14.5 kHz air-hiss shelf before -14 LUFS
	PrivacyStatus       string   `json:"privacy_status"`             // private | unlisted | public
	ScheduleAt          string   `json:"schedule_at,omitempty"`
	AIDisclosure        bool     `json:"ai_disclosure"`
	VideoLanguage       string   `json:"video_language,omitempty"`     // "en" (default: Inggris/English) | "id" | "none"
	PaidPromotion       *bool    `json:"paid_promotion,omitempty"`     // nil/false = "Tidak, video saya tidak menyertakan promosi berbayar"
	CommentModeration   string   `json:"comment_moderation,omitempty"` // ""|"standard" (Standar) | "none" | "strict" | "hold_all"
	PlaylistID          string   `json:"playlist_id,omitempty"`
	ChannelStyleID      string   `json:"channel_style_id,omitempty"`
	SEOPresetID         string   `json:"seo_preset_id,omitempty"`
	ThumbnailPresetID   string   `json:"thumbnail_preset_id,omitempty"`
	ArtworkSearchMode   string   `json:"artwork_search_mode,omitempty"` // ""|"preset_ref" | "blend" | "mood"
	SaveToDrive         bool     `json:"save_to_drive,omitempty"`
	ChangeImagePerTrack bool     `json:"change_image_per_track,omitempty"`
	VideoImageIDs       []string `json:"video_image_ids,omitempty"`
	VideoImageMode      string   `json:"video_image_mode,omitempty"` // ""|"thumbnail" | "plain_same" | "custom_image"
	VideoImageID        string   `json:"video_image_id,omitempty"`   // candidate ID used inside video when VideoImageMode == "custom_image"
}

// OperationStatus tracks per-step live execution progress shown in step cards.
type OperationStatus struct {
	Step      string    `json:"step"`
	Slug      string    `json:"slug,omitempty"`
	State     string    `json:"state"` // idle | running | done | error
	Progress  float64   `json:"progress"`
	Message   string    `json:"message"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// QueueJob defines one scheduled publishing or full album generation+publish job.
type QueueJob struct {
	ID            string          `json:"id"`
	Type          string          `json:"type"` // youtube_publish | album_generate_and_publish
	ProjectSlug   string          `json:"project_slug,omitempty"`
	AlbumName     string          `json:"album_name,omitempty"`
	Status        string          `json:"status"` // queued | running | completed | failed | cancelled
	RunAt         string          `json:"run_at,omitempty"`
	PublishAt     string          `json:"publish_at,omitempty"`
	Progress      float64         `json:"progress"`
	Message       string          `json:"message,omitempty"`
	LastError     string          `json:"last_error,omitempty"`
	PublishConfig       PublishConfig   `json:"publish_config"`
	GenerateRaw         json.RawMessage `json:"generate_req,omitempty"`
	ThumbnailMode       string          `json:"thumbnail_mode,omitempty"`        // ""|"individual" | "shared"
	SharedThumbnailSlug string          `json:"shared_thumbnail_slug,omitempty"` // source project slug when ThumbnailMode == "shared"
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

// StudioEnhancementReport tracks individual go-rod/rod Studio automation step outcomes.
type StudioEnhancementReport struct {
	EndScreenStatus         string   `json:"end_screen_status"`
	InfoCardsStatus         string   `json:"info_cards_status"`
	PinCommentStatus        string   `json:"pin_comment_status"`
	ScheduleStatus          string   `json:"schedule_status"`
	DisclosureStatus        string   `json:"disclosure_status"`
	VideoLanguageStatus     string   `json:"video_language_status,omitempty"`
	PaidPromoStatus         string   `json:"paid_promo_status,omitempty"`
	CommentModerationStatus string   `json:"comment_moderation_status,omitempty"`
	DebugScreenshots        []string `json:"debug_screenshots,omitempty"`
}

// ProjectState persists all pipeline state for one album project in outputs/<slug>/project_state.json.
type ProjectState struct {
	Name              string                   `json:"name"`
	Slug              string                   `json:"slug"`
	ProjectDir        string                   `json:"project_dir"`
	OutputDir         string                   `json:"output_dir"`
	SourceTrackPath   string                   `json:"source_track_path,omitempty"`
	ParentProjectSlug string                   `json:"parent_project_slug,omitempty"`
	Status            string                   `json:"status"`
	LastError        string                   `json:"last_error,omitempty"`
	UpdatedAt        time.Time                `json:"updated_at"`
	Tracks           []Track                  `json:"tracks"`
	MasterAudioPath  string                   `json:"master_audio_path,omitempty"`
	MasterDuration   float64                  `json:"master_duration"`
	Chapters         []Chapter                `json:"chapters,omitempty"`
	ImageQueries     []string                 `json:"image_queries,omitempty"`
	Candidates       []ImageCandidate         `json:"candidates,omitempty"`
	SelectedImageID  string                   `json:"selected_image_id,omitempty"`
	ThumbnailPath      string                   `json:"thumbnail_path,omitempty"`
	ThumbnailPreview   string                   `json:"thumbnail_preview,omitempty"`
	ThumbnailApproved  bool                     `json:"thumbnail_approved,omitempty"`
	ChannelBrandPNG    string                   `json:"channel_brand_png,omitempty"`
	VideoPath          string                   `json:"video_path,omitempty"`
	VideoReady         bool                     `json:"video_ready,omitempty"`
	VideoSizeMB        float64                  `json:"video_size_mb,omitempty"`
	VideoPreviewURL    string                   `json:"video_preview_url,omitempty"`
	SessionInterrupted bool                     `json:"session_interrupted,omitempty"`
	InterruptedStage   string                   `json:"interrupted_stage,omitempty"`
	FailedStage        string                   `json:"failed_stage,omitempty"` // render | publish | studio_enhance | render_and_publish
	LastAction         string                   `json:"last_action,omitempty"`  // render | publish_only | render_and_publish
	HasPartialVideo    bool                     `json:"has_partial_video,omitempty"`
	ActiveStep         string                   `json:"active_step,omitempty"`
	ChannelStyleID     string                   `json:"channel_style_id,omitempty"`
	SEOPresetID        string                   `json:"seo_preset_id,omitempty"`
	ThumbnailPresetID  string                   `json:"thumbnail_preset_id,omitempty"`
	MoodProfile        *AlbumMoodProfile        `json:"mood_profile,omitempty"`
	Seo                *SeoPackage              `json:"seo,omitempty"`
	PublishConfig    PublishConfig            `json:"publish_config"`
	YouTubeVideoID   string                   `json:"youtube_video_id,omitempty"`
	YouTubeURL       string                   `json:"youtube_url,omitempty"`
	StudioReport     *StudioEnhancementReport `json:"studio_report,omitempty"`
	Manifest         *GenerationManifest      `json:"manifest,omitempty"`
	SavedABCScores   []SavedABCScore          `json:"saved_abc_scores,omitempty"`
}

// SavedABCRevision stores one historical snapshot of a saved project ABC score.
type SavedABCRevision struct {
	Timestamp time.Time `json:"timestamp"`
	Note      string    `json:"note,omitempty"`
	ABC       string    `json:"abc"`
	Mastering string    `json:"mastering_preset,omitempty"`
}

// SavedABCScore stores a reusable, editable ABC 2.1 notation score associated with a project.
type SavedABCScore struct {
	ID               string             `json:"id"`
	Title            string             `json:"title"`
	Filename         string             `json:"filename"`
	ABC              string             `json:"abc"`
	Prompt           string             `json:"prompt,omitempty"`
	ArrangementStyle string             `json:"arrangement_style,omitempty"`
	Richness         string             `json:"richness,omitempty"`
	Instruments      []string           `json:"instruments,omitempty"`
	BPM              int                `json:"bpm,omitempty"`
	Key              string             `json:"key,omitempty"`
	Meter            string             `json:"meter,omitempty"`
	MasteringPreset  string             `json:"mastering_preset,omitempty"`
	MinDurationSec   float64            `json:"min_duration_sec,omitempty"`
	LinkedTrackFile  string             `json:"linked_track_file,omitempty"`
	SynthJobID       string             `json:"synth_job_id,omitempty"`
	Revisions        []SavedABCRevision `json:"revisions,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
}

var nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify converts a project name into a filesystem-safe lowercase slug.
func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = nonAlnumRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "project"
	}
	return s
}

// SaveProjectState writes ProjectState atomically to outputs/<slug>/project_state.json.
func SaveProjectState(st *ProjectState) error {
	if st == nil || st.OutputDir == "" {
		return fmt.Errorf("invalid project state")
	}
	if err := os.MkdirAll(st.OutputDir, 0o755); err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(st.OutputDir, "project_state.json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// LoadProjectState reads outputs/<slug>/project_state.json if present.
func LoadProjectState(outputDir string) (*ProjectState, error) {
	b, err := os.ReadFile(filepath.Join(outputDir, "project_state.json"))
	if err != nil {
		return nil, err
	}
	var st ProjectState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// SaveGenerationManifest writes generation provenance atomically to outputs/<slug>/generation_manifest.json.
func SaveGenerationManifest(outputDir string, m *GenerationManifest) error {
	if m == nil || outputDir == "" {
		return fmt.Errorf("invalid generation manifest")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	m.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(outputDir, "generation_manifest.json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// LoadGenerationManifest reads outputs/<slug>/generation_manifest.json if present.
func LoadGenerationManifest(outputDir string) (*GenerationManifest, error) {
	b, err := os.ReadFile(filepath.Join(outputDir, "generation_manifest.json"))
	if err != nil {
		return nil, err
	}
	var m GenerationManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SaveProjectABCScores writes saved ABC scores atomically to outputs/<slug>/abc_scores.json.
func SaveProjectABCScores(outputDir string, scores []SavedABCScore) error {
	if outputDir == "" {
		return fmt.Errorf("invalid output directory")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(scores, "", "  ")
	if err != nil {
		return err
	}
	target := filepath.Join(outputDir, "abc_scores.json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// LoadProjectABCScores reads outputs/<slug>/abc_scores.json if present.
func LoadProjectABCScores(outputDir string) ([]SavedABCScore, error) {
	b, err := os.ReadFile(filepath.Join(outputDir, "abc_scores.json"))
	if err != nil {
		return nil, err
	}
	var scores []SavedABCScore
	if err := json.Unmarshal(b, &scores); err != nil {
		return nil, err
	}
	return scores, nil
}
