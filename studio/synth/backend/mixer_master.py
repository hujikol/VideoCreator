from __future__ import annotations

import math
from pathlib import Path
from typing import List

import numpy as np
import soundfile as sf
from pedalboard import (
    Compressor,
    Distortion,
    HighShelfFilter,
    HighpassFilter,
    Limiter,
    LowShelfFilter,
    LowpassFilter,
    Pedalboard,
    Reverb,
)

from .config import MASTERING_PRESETS, SAMPLE_RATE, TRAILING_PAD_SEC
from .models import MasteringConfig, TrackState


def _is_bass_or_drum(track: TrackState) -> bool:
    if track.is_drum:
        return True
    if track.original_program in (32, 33, 34, 35, 36, 37, 38, 39, 43):
        return True
    low = track.name.lower()
    return "bass" in low or "drum" in low or "cello" in low or "contrabass" in low


def _equal_power_gains(pan: float) -> tuple[float, float]:
    p = max(-1.0, min(1.0, float(pan)))
    angle = (p + 1.0) * (math.pi / 4.0)
    return math.cos(angle), math.sin(angle)


def _apply_stem_hpf(audio: np.ndarray, cutoff_hz: float = 110.0) -> np.ndarray:
    board = Pedalboard([HighpassFilter(cutoff_frequency_hz=cutoff_hz)])
    # Pedalboard expects (channels, samples) float32
    out = board(audio.T.astype(np.float32), SAMPLE_RATE)
    return out.T


def mix_and_master(
    stems_dir: Path,
    tracks: List[TrackState],
    mastering: MasteringConfig,
    out_wav_path: Path,
) -> float:
    """
    Mix cached stems strictly aligned at t = 0.000s (ZERO leading silence),
    apply stereo pan + 110Hz stem HPF, pad ONLY trailing reverb decay,
    run pedalboard mastering chain, and write 48 kHz stereo PCM_16 WAV.
    Returns final duration in seconds.
    """
    any_solo = any(t.solo for t in tracks)
    active_tracks = [
        t for t in tracks if (t.solo if any_solo else not t.muted)
    ]

    loaded_stems: List[tuple[TrackState, np.ndarray]] = []
    max_len = 0

    for t in active_tracks:
        stem_path = stems_dir / f"track_{t.track_id}.wav"
        if not stem_path.exists():
            continue
        data, sr = sf.read(str(stem_path), dtype="float32", always_2d=True)
        if data.shape[1] == 1:
            data = np.repeat(data, 2, axis=1)
        elif data.shape[1] > 2:
            data = data[:, :2]
        data = np.nan_to_num(data, nan=0.0, posinf=0.0, neginf=0.0).astype(np.float32)

        if not _is_bass_or_drum(t) and data.shape[0] > 64:
            data = _apply_stem_hpf(data, 110.0)

        gain_lin = 10.0 ** (max(-48.0, min(24.0, float(t.gain_db))) / 20.0)
        gl, gr = _equal_power_gains(t.pan)
        data[:, 0] *= gain_lin * gl
        data[:, 1] *= gain_lin * gr

        loaded_stems.append((t, data))
        if data.shape[0] > max_len:
            max_len = data.shape[0]

    # If all tracks are muted, produce minimal silence matching longest existing stem
    if max_len == 0:
        for t in tracks:
            stem_path = stems_dir / f"track_{t.track_id}.wav"
            if stem_path.exists():
                info = sf.info(str(stem_path))
                if info.frames > max_len:
                    max_len = info.frames
    if max_len == 0:
        max_len = SAMPLE_RATE * 2

    pad_frames = int(round(TRAILING_PAD_SEC * SAMPLE_RATE))
    total_frames = max_len + pad_frames
    mix_buf = np.zeros((total_frames, 2), dtype=np.float32)

    for _, data in loaded_stems:
        n = data.shape[0]
        mix_buf[:n, :] += data

    # Build mastering pedalboard chain
    preset_key = mastering.preset if mastering.preset in MASTERING_PRESETS else "jazz_club"
    p = MASTERING_PRESETS[preset_key]

    reverb_wet = float(mastering.reverb_wet) if mastering.reverb_wet is not None else float(p["reverb_wet"])
    room_size = float(mastering.room_size) if mastering.room_size is not None else float(p["room_size"])
    warmth_db = float(mastering.warmth_db) if mastering.warmth_db is not None else float(p["warmth_db"])

    reverb_wet = max(0.0, min(0.85, reverb_wet))
    room_size = max(0.05, min(1.0, room_size))
    warmth_db = max(-12.0, min(6.0, warmth_db))

    plugins = [HighpassFilter(cutoff_frequency_hz=float(p["hpf_hz"]))]
    if abs(float(p["low_shelf_db"])) > 0.05:
        plugins.append(LowShelfFilter(cutoff_frequency_hz=float(p["low_shelf_hz"]), gain_db=float(p["low_shelf_db"])))
    if abs(warmth_db) > 0.05:
        plugins.append(HighShelfFilter(cutoff_frequency_hz=float(p["high_shelf_hz"]), gain_db=warmth_db))
    if float(p["lowpass_hz"]) > 0.0:
        plugins.append(LowpassFilter(cutoff_frequency_hz=float(p["lowpass_hz"])))
    if float(p["drive_db"]) > 0.1:
        plugins.append(Distortion(drive_db=float(p["drive_db"])))
    if float(p["comp_ratio"]) > 1.05:
        plugins.append(
            Compressor(
                threshold_db=float(p["comp_threshold_db"]),
                ratio=float(p["comp_ratio"]),
                attack_ms=18.0,
                release_ms=160.0,
            )
        )
    if reverb_wet > 0.005:
        plugins.append(
            Reverb(
                room_size=room_size,
                damping=float(p["damping"]),
                wet_level=reverb_wet,
                dry_level=max(0.2, 1.0 - reverb_wet * 0.45),
                width=0.85,
            )
        )
    plugins.append(Limiter(threshold_db=-1.0, release_ms=100.0))

    board = Pedalboard(plugins)
    mastered = board(mix_buf.T, SAMPLE_RATE).T
    mastered = np.nan_to_num(mastered, nan=0.0, posinf=0.0, neginf=0.0).astype(np.float32)

    # Hard ceiling guarantee <= 0.90 (-0.915 dBFS) so verification never observes clipping
    peak = float(np.max(np.abs(mastered))) if mastered.size > 0 else 0.0
    if peak > 0.89:
        mastered *= 0.89 / peak

    out_wav_path.parent.mkdir(parents=True, exist_ok=True)
    tmp_path = out_wav_path.with_suffix(".tmp.wav")
    sf.write(str(tmp_path), mastered, SAMPLE_RATE, format="WAV", subtype="PCM_16")
    tmp_path.replace(out_wav_path)

    return round(total_frames / float(SAMPLE_RATE), 3)
