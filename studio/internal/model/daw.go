package model

import "time"

// DAWClip represents one audio clip region placed on a Studio DAW timeline track.
type DAWClip struct {
	ID                string  `json:"id"`
	TrackID           string  `json:"track_id"`
	Title             string  `json:"title"`
	SourceFile        string  `json:"source_file"`
	AudioURL          string  `json:"audio_url,omitempty"`
	StartSec          float64 `json:"start_sec"`
	OffsetSec         float64 `json:"offset_sec"`
	DurationSec       float64 `json:"duration_sec"`
	SourceDurationSec float64 `json:"source_duration_sec"`
	FadeInSec         float64 `json:"fade_in_sec"`
	FadeOutSec        float64 `json:"fade_out_sec"`
	GainDB            float64 `json:"gain_db"`
	Mute              bool    `json:"mute,omitempty"`
	Color             string  `json:"color,omitempty"`
}

// DAWTrackFX configures per-track or master audio effects mirrored between Web Audio and FFmpeg bounce.
type DAWTrackFX struct {
	HighPassHz      float64 `json:"high_pass_hz"`
	LowPassHz       float64 `json:"low_pass_hz"`
	EQLowDB         float64 `json:"eq_low_db"`
	EQMidDB         float64 `json:"eq_mid_db"`
	EQHighDB        float64 `json:"eq_high_db"`
	CompThresholdDB float64 `json:"comp_threshold_db"`
	CompRatio       float64 `json:"comp_ratio"`
	ReverbMix       float64 `json:"reverb_mix"`
}

// DAWTrack holds one mixer channel + timeline lane of clips.
type DAWTrack struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	VolumeDB float64    `json:"volume_db"`
	Pan      float64    `json:"pan"` // -1.0 (left) .. +1.0 (right)
	Mute     bool       `json:"mute"`
	Solo     bool       `json:"solo"`
	FX       DAWTrackFX `json:"fx"`
	Clips    []DAWClip  `json:"clips"`
}

// DAWMasterFX configures the master bus FX chain and output normalization.
type DAWMasterFX struct {
	HighPassHz      float64 `json:"high_pass_hz"`
	LowPassHz       float64 `json:"low_pass_hz"`
	EQLowDB         float64 `json:"eq_low_db"`
	EQMidDB         float64 `json:"eq_mid_db"`
	EQHighDB        float64 `json:"eq_high_db"`
	CompThresholdDB float64 `json:"comp_threshold_db"`
	CompRatio       float64 `json:"comp_ratio"`
	ReverbMix       float64 `json:"reverb_mix"`
	VolumeDB        float64 `json:"volume_db"`
	NormalizeLUFS   bool    `json:"normalize_lufs"`
}

// DAWProjectSession persists the multi-track arrangement for a project in outputs/<slug>/daw_session.json.
type DAWProjectSession struct {
	ProjectSlug string      `json:"project_slug"`
	ProjectName string      `json:"project_name"`
	BPM         int         `json:"bpm"`
	SampleRate  int         `json:"sample_rate"`
	Tracks      []DAWTrack  `json:"tracks"`
	MasterFX    DAWMasterFX `json:"master_fx"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// DAWBounceRequest configures offline FFmpeg mixing & export directly into projects/<TargetProject>/.
type DAWBounceRequest struct {
	TargetProject string            `json:"target_project"`
	Filename      string            `json:"filename"`
	NormalizeLUFS bool              `json:"normalize_lufs"`
	Session       DAWProjectSession `json:"session"`
}
