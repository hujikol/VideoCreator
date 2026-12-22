from __future__ import annotations

from typing import Any, Dict, List, Optional
from pydantic import BaseModel, Field


class HumanizeConfig(BaseModel):
    enabled: bool = True
    chord_roll_ms: float = 16.0
    velocity_scale: float = 0.84
    cc11_swells: bool = False
    timing_jitter_ms: float = 3.0
    swing: float = 0.5            # 0.5 straight .. 0.70 hard swing (8th-note swing within quarter beats)
    feel_offset_ms: float = 0.0   # +late (laid back) / -early (pushing), constant per track
    drift_ms: float = 0.0         # amplitude of smoothed random-walk timing drift
    accent_strength: float = 0.0  # 0..1 metric accent depth
    phrase_dynamics: bool = False # velocity contour toward phrase peak
    legato: float = 1.0           # note-length multiplier (>=1.0 means connect monophonic notes)
    sustain_pedal: bool = False   # CC64 pedaling at chord changes (piano/EP)
    ghost_notes: bool = False     # automatic soft snare ghost notes on drum offbeats


class NoteEvent(BaseModel):
    pitch: int
    start: float
    end: float
    velocity: int


class AccuracyMetrics(BaseModel):
    chroma_similarity: float = 0.0
    onset_correlation: float = 0.0
    overall_score: float = 0.0


class TrackState(BaseModel):
    track_id: int
    name: str
    color: str
    original_program: int = 0
    is_drum: bool = False
    sound_id: str
    transpose: int = 0
    gain_db: float = 0.0
    pan: float = 0.0
    muted: bool = False
    solo: bool = False
    silent_warning: bool = False
    humanize: HumanizeConfig = Field(default_factory=HumanizeConfig)
    notes: List[NoteEvent] = Field(default_factory=list)


class MasteringConfig(BaseModel):
    preset: str = "jazz_club"
    reverb_wet: Optional[float] = None
    room_size: Optional[float] = None
    warmth_db: Optional[float] = None


class JobCreateRequest(BaseModel):
    abc: str
    preset: str = "jazz_club"
    title: Optional[str] = None
    seed: int = 42
    reverb_wet: Optional[float] = None
    room_size: Optional[float] = None
    warmth_db: Optional[float] = None
    min_duration_sec: float = 0.0
    expressive_tempo: bool = True


class VoiceOverride(BaseModel):
    track_id: int
    name: Optional[str] = None
    sound_id: Optional[str] = None
    gain_db: Optional[float] = None
    pan: Optional[float] = None
    transpose: Optional[int] = None


class MidiJobCreateRequest(BaseModel):
    midi_path: str
    abc: str = ""
    source_wav_path: Optional[str] = None
    title: Optional[str] = None
    preset: str = "jazz_club"
    seed: int = 42
    reverb_wet: Optional[float] = None
    room_size: Optional[float] = None
    warmth_db: Optional[float] = None
    voice_overrides: List[VoiceOverride] = Field(default_factory=list)


class TranscribeAudioRequest(BaseModel):
    audio_path: str
    mode: str = "accurate"
    start_sec: float = 0.0
    duration_sec: float = 0.0
    title: Optional[str] = None
    force_recompute: bool = False


class DSPAnalyzeRequest(BaseModel):
    audio_path: str
    start_sec: float = 0.0
    duration_sec: float = 0.0


class TrackPatchRequest(BaseModel):
    sound_id: Optional[str] = None
    transpose: Optional[int] = None
    humanize: Optional[HumanizeConfig] = None
    gain_db: Optional[float] = None
    pan: Optional[float] = None
    muted: Optional[bool] = None
    solo: Optional[bool] = None


class RemixRequest(BaseModel):
    preset: str = "jazz_club"
    reverb_wet: Optional[float] = None
    room_size: Optional[float] = None
    warmth_db: Optional[float] = None


class SynthesizeRequest(BaseModel):
    abc: str
    preset: str = "jazz_club"
    title: Optional[str] = None
    seed: int = 42


class SoundEntry(BaseModel):
    id: str
    engine: str  # "sfizz" | "fluidsynth"
    name: str
    category: str
    path: Optional[str] = None
    soundfont: Optional[str] = None
    program: Optional[int] = None
    is_drum: bool = False


class JobState(BaseModel):
    job_id: str
    title: str
    abc: str
    seed: int = 42
    version: int = 1
    duration_sec: float = 0.0
    sample_rate: int = 48000
    audio_url: str
    source_mode: str = "abc"  # "abc" | "midi"
    source_audio_url: Optional[str] = None
    midi_url: Optional[str] = None
    accuracy: Optional[AccuracyMetrics] = None
    abc_repairs: List[str] = Field(default_factory=list)
    mastering: MasteringConfig = Field(default_factory=MasteringConfig)
    tracks: List[TrackState] = Field(default_factory=list)
    created_at: str
    updated_at: str


class BinaryStatus(BaseModel):
    abc2midi: bool
    sfizz_render: bool
    fluidsynth: bool
    abc2midi_path: Optional[str] = None
    sfizz_render_path: Optional[str] = None
    fluidsynth_path: Optional[str] = None


class HealthResponse(BaseModel):
    ok: bool
    os: str
    sample_rate: int
    max_render_workers: int
    binaries: BinaryStatus
    sfz_count: int
    soundfont_count: int
    total_sounds: int
    presets: Dict[str, dict]
    transcription: Optional[Dict[str, Any]] = None
