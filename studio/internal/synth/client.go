package synth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ValidationError is returned when the Python ABC Synth service rejects ABC syntax with HTTP 422.
type ValidationError struct {
	ErrorMsg string `json:"error"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

func (e *ValidationError) Error() string {
	var parts []string
	if strings.TrimSpace(e.ErrorMsg) != "" {
		parts = append(parts, strings.TrimSpace(e.ErrorMsg))
	}
	if strings.TrimSpace(e.Stderr) != "" {
		parts = append(parts, "stderr: "+strings.TrimSpace(e.Stderr))
	} else if strings.TrimSpace(e.Stdout) != "" {
		parts = append(parts, "stdout: "+strings.TrimSpace(e.Stdout))
	}
	if len(parts) == 0 {
		return "abc validation failed (HTTP 422)"
	}
	return strings.Join(parts, " | ")
}

// BinaryStatus reports detected local audio synthesis binaries.
type BinaryStatus struct {
	Abc2Midi        bool   `json:"abc2midi"`
	SfizzRender     bool   `json:"sfizz_render"`
	Fluidsynth      bool   `json:"fluidsynth"`
	Abc2MidiPath    string `json:"abc2midi_path,omitempty"`
	SfizzRenderPath string `json:"sfizz_render_path,omitempty"`
	FluidsynthPath  string `json:"fluidsynth_path,omitempty"`
}

// SynthHealth mirrors GET /api/health from the Python FastAPI ABC Synth service.
type SynthHealth struct {
	OK               bool           `json:"ok"`
	OS               string         `json:"os"`
	SampleRate       int            `json:"sample_rate"`
	MaxRenderWorkers int            `json:"max_render_workers"`
	Binaries         BinaryStatus   `json:"binaries"`
	SFZCount         int            `json:"sfz_count"`
	SoundFontCount   int            `json:"soundfont_count"`
	TotalSounds      int            `json:"total_sounds"`
	Presets          map[string]any `json:"presets,omitempty"`
	Transcription    map[string]any `json:"transcription,omitempty"`
}

// SoundEntry describes one SFZ or FluidSynth GM instrument in the catalog.
type SoundEntry struct {
	ID        string `json:"id"`
	Engine    string `json:"engine"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Path      string `json:"path,omitempty"`
	SoundFont string `json:"soundfont,omitempty"`
	Program   *int   `json:"program,omitempty"`
	IsDrum    bool   `json:"is_drum"`
}

// SoundsResponse wraps GET /api/sounds and POST /api/sounds/rescan.
type SoundsResponse struct {
	OK     bool           `json:"ok,omitempty"`
	Counts map[string]int `json:"counts"`
	Sounds []SoundEntry   `json:"sounds"`
}

// SampleABC represents one built-in demo ABC score from GET /api/samples.
type SampleABC struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Name     string `json:"name"`
	ABC      string `json:"abc"`
}

// HumanizeConfig mirrors per-track humanizer settings.
type HumanizeConfig struct {
	Enabled        bool    `json:"enabled"`
	ChordRollMS    float64 `json:"chord_roll_ms"`
	VelocityScale  float64 `json:"velocity_scale"`
	CC11Swells     bool    `json:"cc11_swells"`
	TimingJitterMS float64 `json:"timing_jitter_ms"`
	Swing          float64 `json:"swing,omitempty"`
	FeelOffsetMS   float64 `json:"feel_offset_ms,omitempty"`
	DriftMS        float64 `json:"drift_ms,omitempty"`
	AccentStrength float64 `json:"accent_strength,omitempty"`
	PhraseDynamics bool    `json:"phrase_dynamics,omitempty"`
	Legato         float64 `json:"legato,omitempty"`
	SustainPedal   bool    `json:"sustain_pedal,omitempty"`
	GhostNotes     bool    `json:"ghost_notes,omitempty"`
}

// NoteEvent represents one tempo-mapped note event in seconds.
type NoteEvent struct {
	Pitch    int     `json:"pitch"`
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Velocity int     `json:"velocity"`
}

// TrackState describes one MIDI voice/stem inside a synth job.
type TrackState struct {
	TrackID         int            `json:"track_id"`
	Name            string         `json:"name"`
	Color           string         `json:"color"`
	OriginalProgram int            `json:"original_program"`
	IsDrum          bool           `json:"is_drum"`
	SoundID         string         `json:"sound_id"`
	Transpose       int            `json:"transpose"`
	GainDB          float64        `json:"gain_db"`
	Pan             float64        `json:"pan"`
	Muted           bool           `json:"muted"`
	Solo            bool           `json:"solo"`
	SilentWarning   bool           `json:"silent_warning"`
	Humanize        HumanizeConfig `json:"humanize"`
	Notes           []NoteEvent    `json:"notes"`
}

// MasteringConfig configures pedalboard mastering on the master bus.
type MasteringConfig struct {
	Preset    string   `json:"preset"`
	ReverbWet *float64 `json:"reverb_wet,omitempty"`
	RoomSize  *float64 `json:"room_size,omitempty"`
	WarmthDB  *float64 `json:"warmth_db,omitempty"`
}

// AccuracyMetrics reports objective alignment between source audio and synthesized transcription.
type AccuracyMetrics struct {
	ChromaSimilarity float64 `json:"chroma_similarity"`
	OnsetCorrelation float64 `json:"onset_correlation"`
	OverallScore     float64 `json:"overall_score"`
}

// JobState mirrors a persistent ABC/MIDI synth job returned by FastAPI.
type JobState struct {
	JobID          string           `json:"job_id"`
	Title          string           `json:"title"`
	ABC            string           `json:"abc"`
	Seed           int              `json:"seed"`
	Version        int64            `json:"version"`
	DurationSec    float64          `json:"duration_sec"`
	SampleRate     int              `json:"sample_rate"`
	AudioURL       string           `json:"audio_url"`
	SourceMode     string           `json:"source_mode,omitempty"`
	SourceAudioURL string           `json:"source_audio_url,omitempty"`
	MidiURL        string           `json:"midi_url,omitempty"`
	Accuracy       *AccuracyMetrics `json:"accuracy,omitempty"`
	ABCRepairs     []string         `json:"abc_repairs,omitempty"`
	Mastering      MasteringConfig  `json:"mastering"`
	Tracks         []TrackState     `json:"tracks"`
	CreatedAt      string           `json:"created_at"`
	UpdatedAt      string           `json:"updated_at"`
}

// JobCreateRequest configures POST /api/jobs.
type JobCreateRequest struct {
	ABC            string   `json:"abc"`
	Preset         string   `json:"preset,omitempty"`
	Title          string   `json:"title,omitempty"`
	Seed           int      `json:"seed,omitempty"`
	ReverbWet      *float64 `json:"reverb_wet,omitempty"`
	RoomSize       *float64 `json:"room_size,omitempty"`
	WarmthDB       *float64 `json:"warmth_db,omitempty"`
	MinDurationSec float64  `json:"min_duration_sec,omitempty"`
}

// VoiceOverride overrides per-track instrument sound, label, gain, pan, or transpose when creating a MIDI job.
type VoiceOverride struct {
	TrackID   int      `json:"track_id"`
	Name      string   `json:"name,omitempty"`
	SoundID   string   `json:"sound_id,omitempty"`
	GainDB    *float64 `json:"gain_db,omitempty"`
	Pan       *float64 `json:"pan,omitempty"`
	Transpose *int     `json:"transpose,omitempty"`
}

// MidiJobCreateRequest configures POST /api/jobs/from-midi.
type MidiJobCreateRequest struct {
	MidiPath       string          `json:"midi_path"`
	ABC            string          `json:"abc,omitempty"`
	SourceWavPath  string          `json:"source_wav_path,omitempty"`
	Title          string          `json:"title,omitempty"`
	Preset         string          `json:"preset,omitempty"`
	Seed           int             `json:"seed,omitempty"`
	ReverbWet      *float64        `json:"reverb_wet,omitempty"`
	RoomSize       *float64        `json:"room_size,omitempty"`
	WarmthDB       *float64        `json:"warmth_db,omitempty"`
	VoiceOverrides []VoiceOverride `json:"voice_overrides,omitempty"`
}

// TranscribeAudioRequest configures POST /api/transcribe.
type TranscribeAudioRequest struct {
	AudioPath      string  `json:"audio_path"`
	Mode           string  `json:"mode,omitempty"`
	StartSec       float64 `json:"start_sec,omitempty"`
	DurationSec    float64 `json:"duration_sec,omitempty"`
	Title          string  `json:"title,omitempty"`
	ForceRecompute bool    `json:"force_recompute,omitempty"`
}

// TranscribeChord describes one bar-aligned detected chord.
type TranscribeChord struct {
	Bar      int     `json:"bar"`
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Chord    string  `json:"chord"`
}

// TranscribeSection describes one detected musical section boundary.
type TranscribeSection struct {
	Bar      int      `json:"bar"`
	EndBar   int      `json:"end_bar"`
	StartSec float64  `json:"start_sec"`
	EndSec   float64  `json:"end_sec"`
	Label    string   `json:"label"`
	Energy   float64  `json:"energy"`
	Chords   []string `json:"chords,omitempty"`
}

// TranscribeVoiceSummary summarizes one transcribed MIDI voice for Gemini post-pass assignment.
type TranscribeVoiceSummary struct {
	TrackID     int    `json:"track_id"`
	VoiceID     string `json:"voice_id"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	Program     int    `json:"program"`
	IsDrum      bool   `json:"is_drum"`
	NoteCount   int    `json:"note_count"`
	MinPitch    int    `json:"min_pitch"`
	MaxPitch    int    `json:"max_pitch"`
	AvgVelocity int    `json:"avg_velocity"`
}

// TranscribeAudioResponse mirrors POST /api/transcribe.
type TranscribeAudioResponse struct {
	OK            bool                     `json:"ok"`
	CacheKey      string                   `json:"cache_key"`
	CacheHit      bool                     `json:"cache_hit"`
	ModeRequested string                   `json:"mode_requested"`
	ModeUsed      string                   `json:"mode_used"`
	ElapsedSec    float64                  `json:"elapsed_sec"`
	Title         string                   `json:"title"`
	SourceWavPath string                   `json:"source_wav_path"`
	MidiPath      string                   `json:"midi_path"`
	ABC           string                   `json:"abc"`
	DurationSec   float64                  `json:"duration_sec"`
	DetectedBPM   int                      `json:"detected_bpm"`
	ExactBPM      float64                  `json:"exact_bpm"`
	Meter         string                   `json:"meter"`
	DetectedKey   string                   `json:"detected_key"`
	KeyConfidence float64                  `json:"key_confidence"`
	Chords        []TranscribeChord        `json:"chords"`
	ChordSummary  string                   `json:"chord_summary"`
	Sections      []TranscribeSection      `json:"sections"`
	Voices        []TranscribeVoiceSummary `json:"voices"`
}

// DSPAnalyzeRequest configures POST /api/dsp/analyze.
type DSPAnalyzeRequest struct {
	AudioPath   string  `json:"audio_path"`
	StartSec    float64 `json:"start_sec,omitempty"`
	DurationSec float64 `json:"duration_sec,omitempty"`
}

// DSPAnalyzeResponse mirrors POST /api/dsp/analyze.
type DSPAnalyzeResponse struct {
	OK            bool                `json:"ok"`
	DurationSec   float64             `json:"duration_sec"`
	BPM           float64             `json:"bpm"`
	DetectedBPM   int                 `json:"detected_bpm"`
	Meter         string              `json:"meter"`
	BeatsPerBar   int                 `json:"beats_per_bar"`
	DetectedKey   string              `json:"detected_key"`
	KeyConfidence float64             `json:"key_confidence"`
	ChordSummary  string              `json:"chord_summary"`
	Chords        []TranscribeChord   `json:"chords,omitempty"`
	Sections      []TranscribeSection `json:"sections,omitempty"`
}

// TrackPatchRequest configures PATCH /api/jobs/{job_id}/tracks/{track_id}.
type TrackPatchRequest struct {
	SoundID   *string         `json:"sound_id,omitempty"`
	Transpose *int            `json:"transpose,omitempty"`
	Humanize  *HumanizeConfig `json:"humanize,omitempty"`
	GainDB    *float64        `json:"gain_db,omitempty"`
	Pan       *float64        `json:"pan,omitempty"`
	Muted     *bool           `json:"muted,omitempty"`
	Solo      *bool           `json:"solo,omitempty"`
}

// Client communicates with the local Python FastAPI ABC Synthesizer server.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient constructs an ABC Synth HTTP client targeting baseURL (default http://127.0.0.1:8765).
func NewClient(baseURL string) *Client {
	u := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if u == "" {
		u = "http://127.0.0.1:8765"
	}
	return &Client{
		BaseURL: u,
		HTTP:    &http.Client{Timeout: 18 * time.Minute},
	}
}

func (c *Client) Health(ctx context.Context) (*SynthHealth, error) {
	var out SynthHealth
	if err := c.doJSON(ctx, http.MethodGet, "/api/health", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListSounds(ctx context.Context) (*SoundsResponse, error) {
	var out SoundsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/sounds", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RescanSounds(ctx context.Context) (*SoundsResponse, error) {
	var out SoundsResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/sounds/rescan", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListSamples(ctx context.Context) ([]SampleABC, error) {
	var out struct {
		Samples []SampleABC `json:"samples"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/samples", nil, &out); err != nil {
		return nil, err
	}
	return out.Samples, nil
}

func (c *Client) CreateJob(ctx context.Context, req JobCreateRequest) (*JobState, error) {
	var out JobState
	if err := c.doJSON(ctx, http.MethodPost, "/api/jobs", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateJobFromMIDI(ctx context.Context, req MidiJobCreateRequest) (*JobState, error) {
	var out JobState
	if err := c.doJSON(ctx, http.MethodPost, "/api/jobs/from-midi", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) TranscribeAudio(ctx context.Context, req TranscribeAudioRequest) (*TranscribeAudioResponse, error) {
	var out TranscribeAudioResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/transcribe", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DSPAnalyze(ctx context.Context, req DSPAnalyzeRequest) (*DSPAnalyzeResponse, error) {
	var out DSPAnalyzeResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/dsp/analyze", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListJobs(ctx context.Context, limit int) ([]JobState, error) {
	if limit <= 0 {
		limit = 30
	}
	var out struct {
		Jobs []JobState `json:"jobs"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/jobs?limit=%d", limit), nil, &out); err != nil {
		return nil, err
	}
	return out.Jobs, nil
}

func (c *Client) GetJob(ctx context.Context, jobID string) (*JobState, error) {
	var out JobState
	if err := c.doJSON(ctx, http.MethodGet, "/api/jobs/"+jobID, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PatchTrack(ctx context.Context, jobID string, trackID int, patch TrackPatchRequest) (*JobState, error) {
	var out JobState
	path := fmt.Sprintf("/api/jobs/%s/tracks/%d", jobID, trackID)
	if err := c.doJSON(ctx, http.MethodPatch, path, patch, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RemixJob(ctx context.Context, jobID string, req MasteringConfig) (*JobState, error) {
	var out JobState
	path := fmt.Sprintf("/api/jobs/%s/remix", jobID)
	if err := c.doJSON(ctx, http.MethodPost, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadAudio fetches the mastered WAV for jobID and writes it atomically to dstPath.
func (c *Client) DownloadAudio(ctx context.Context, jobID, dstPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/jobs/%s/audio", c.BaseURL, jobID), nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("download audio HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmp := dstPath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(f, resp.Body)
	clErr := f.Close()
	if cpErr != nil {
		_ = os.Remove(tmp)
		return cpErr
	}
	if clErr != nil {
		_ = os.Remove(tmp)
		return clErr
	}
	return os.Rename(tmp, dstPath)
}

// Synthesize calls POST /synthesize and returns raw WAV bytes plus X-Job-Id header.
func (c *Client) Synthesize(ctx context.Context, req JobCreateRequest) ([]byte, string, error) {
	b, err := json.Marshal(req)
	if err != nil {
		return nil, "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/synthesize", bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		var ve ValidationError
		if json.Unmarshal(body, &ve) == nil && ve.ErrorMsg != "" {
			return nil, "", &ve
		}
		return nil, "", &ValidationError{ErrorMsg: strings.TrimSpace(string(body))}
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, resp.Header.Get("X-Job-Id"), nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		var ve ValidationError
		if json.Unmarshal(raw, &ve) == nil && ve.ErrorMsg != "" {
			return &ve
		}
		return &ValidationError{ErrorMsg: strings.TrimSpace(string(raw))}
	}
	if resp.StatusCode >= 400 {
		var errObj struct {
			Detail any    `json:"detail"`
			Error  string `json:"error"`
		}
		if json.Unmarshal(raw, &errObj) == nil {
			if errObj.Error != "" {
				return fmt.Errorf("HTTP %d: %s", resp.StatusCode, errObj.Error)
			}
			if errObj.Detail != nil {
				return fmt.Errorf("HTTP %d: %v", resp.StatusCode, errObj.Detail)
			}
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode %s %s: %w", method, path, err)
		}
	}
	return nil
}
