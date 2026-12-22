from __future__ import annotations

import concurrent.futures
import hashlib
import json
import logging
import math
import time
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Tuple

import numpy as np
import soundfile as sf
from scipy.signal import argrelmax

from .audio_dsp import analyze_audio_dsp, decode_audio_to_wav, load_mono_audio
from .config import (
    DEMUCS_CACHE_DIR,
    DEMUCS_MODEL,
    DEMUCS_PRECISION,
    ONNX_DEVICE,
    TRANSCRIBE_CACHE_DIR,
)
from .midi_abc_converter import (
    RawNote,
    VoiceTrack,
    denoise_notes,
    notes_to_abc,
    write_expressive_midi,
)
from .model_manager import (
    ensure_demucs_prewarmed,
    get_basic_pitch_session,
    is_demucs_available,
)

log = logging.getLogger("synth.audio_transcriber")

# Spotify Basic Pitch ICASSP 2022 ONNX constants
BP_SR = 22050
BP_HOP = 256
BP_WINDOW_SAMPLES = 43844
BP_FPS = BP_SR / float(BP_HOP)  # 86.1328125 frames/sec
BP_OVERLAP_FRAMES = 30
BP_OVERLAP_SAMPLES = BP_OVERLAP_FRAMES * BP_HOP  # 7680
BP_HOP_SAMPLES = BP_WINDOW_SAMPLES - BP_OVERLAP_SAMPLES  # 36164
BP_MIDI_OFFSET = 21  # A0


def _compute_file_cache_key(audio_path: Path, start_sec: float, duration_sec: float) -> str:
    h = hashlib.sha256()
    p = Path(audio_path)
    st = p.stat()
    h.update(f"v2|{st.st_size}|{round(start_sec, 2)}|{round(duration_sec, 2)}|".encode("utf-8"))
    with open(p, "rb") as f:
        # Hash first 1 MB + last 256 KB + middle 256 KB for fast, collision-free audio fingerprinting
        head = f.read(1024 * 1024)
        h.update(head)
        if st.st_size > 1536 * 1024:
            f.seek(st.st_size // 2)
            h.update(f.read(256 * 1024))
            f.seek(max(0, st.st_size - 256 * 1024))
            h.update(f.read(256 * 1024))
    return h.hexdigest()[:20]


def _run_basic_pitch_inference(
    y_mono_22k: np.ndarray,
    on_progress: Optional[Callable[[str], None]] = None,
) -> Tuple[np.ndarray, np.ndarray]:
    """
    Run Spotify Basic Pitch ONNX (nmp.onnx) over 22050 Hz mono float32 audio.
    Returns (notes_probs [T, 88], onsets_probs [T, 88]).
    """
    sess = get_basic_pitch_session(on_progress=on_progress)
    input_name = sess.get_inputs()[0].name

    orig_len = y_mono_22k.shape[0]
    if orig_len < BP_HOP:
        return np.zeros((1, 88), dtype=np.float32), np.zeros((1, 88), dtype=np.float32)

    # Peak-normalize gentle audio so quiet stems still trigger Basic Pitch cleanly
    peak = float(np.max(np.abs(y_mono_22k)))
    if peak < 1e-4:
        return np.zeros((1, 88), dtype=np.float32), np.zeros((1, 88), dtype=np.float32)
    y = (y_mono_22k / max(peak, 0.15)).astype(np.float32)

    # Pad leading half-overlap and trailing remainder
    half_ov = BP_OVERLAP_SAMPLES // 2
    padded = np.concatenate([np.zeros(half_ov, dtype=np.float32), y])

    windows: List[np.ndarray] = []
    pos = 0
    while pos < padded.shape[0]:
        chunk = padded[pos:pos + BP_WINDOW_SAMPLES]
        if chunk.shape[0] < BP_WINDOW_SAMPLES:
            chunk = np.pad(chunk, (0, BP_WINDOW_SAMPLES - chunk.shape[0]), mode="constant")
        windows.append(chunk)
        if pos + BP_WINDOW_SAMPLES >= padded.shape[0]:
            break
        pos += BP_HOP_SAMPLES

    # Inspect outputs dynamically to identify note & onset heads
    out_meta = sess.get_outputs()
    note_out_idx = 0
    onset_out_idx = 1
    for i, om in enumerate(out_meta):
        lname = om.name.lower()
        shape = om.shape
        last_dim = shape[-1] if shape else None
        if "onset" in lname:
            onset_out_idx = i
        elif "note" in lname:
            note_out_idx = i
        elif last_dim == 88:
            if note_out_idx == onset_out_idx:
                onset_out_idx = i

    # Run batched ONNX inference (batch_size=8 balances speed & low RAM)
    batch_size = 8
    note_chunks: List[np.ndarray] = []
    onset_chunks: List[np.ndarray] = []

    for b0 in range(0, len(windows), batch_size):
        batch = np.stack(windows[b0:b0 + batch_size], axis=0)[:, :, None].astype(np.float32)
        outs = sess.run(None, {input_name: batch})
        note_chunks.append(np.asarray(outs[note_out_idx], dtype=np.float32))
        onset_chunks.append(np.asarray(outs[onset_out_idx], dtype=np.float32))

    all_notes = np.concatenate(note_chunks, axis=0)   # [W, F, 88]
    all_onsets = np.concatenate(onset_chunks, axis=0)  # [W, F, 88]

    # Unwrap overlapping windows by trimming half overlap from both ends of each window
    half_ov_frames = BP_OVERLAP_FRAMES // 2
    def _unwrap(arr: np.ndarray) -> np.ndarray:
        n_win, n_frames, n_bins = arr.shape
        trimmed = arr[:, half_ov_frames:n_frames - half_ov_frames, :]
        flat = trimmed.reshape(-1, n_bins)
        expected_frames = int(math.ceil(orig_len / float(BP_HOP)))
        return flat[:expected_frames]

    notes_mat = _unwrap(all_notes)
    onsets_mat = _unwrap(all_onsets)
    return notes_mat, onsets_mat


def _decode_basic_pitch_notes(
    notes_mat: np.ndarray,
    onsets_mat: np.ndarray,
    *,
    onset_threshold: float = 0.50,
    frame_threshold: float = 0.30,
    min_note_frames: int = 5,
    min_midi: int = 28,
    max_midi: int = 100,
    melodia_trick: bool = True,
) -> List[RawNote]:
    """
    Decode Basic Pitch (notes, onsets) posteriorgrams into RawNote events,
    closely following Spotify's ICASSP 2022 decoding algorithm.
    """
    n_frames, n_pitches = notes_mat.shape
    if n_frames < 2:
        return []

    # Enhance onsets using positive temporal gradient of note posteriors (catches legato/soft attacks)
    diffs = np.zeros_like(notes_mat)
    diffs[1:] = np.maximum(0.0, notes_mat[1:] - notes_mat[:-1])
    diff_max = float(np.max(diffs))
    if diff_max > 1e-6:
        diffs_norm = diffs / diff_max
    else:
        diffs_norm = diffs
    inferred_onsets = np.maximum(onsets_mat, 0.72 * diffs_norm * (notes_mat > frame_threshold))

    # Zero out disallowed pitch ranges
    min_bin = max(0, min_midi - BP_MIDI_OFFSET)
    max_bin = min(n_pitches - 1, max_midi - BP_MIDI_OFFSET)

    remaining_energy = notes_mat.copy()
    events: List[RawNote] = []

    # Step 1: Onset-seeded peak picking (backward time order like official basic-pitch)
    peak_times, peak_freqs = argrelmax(inferred_onsets, axis=0)
    energy_tol = 11  # ~128 ms brief dip tolerance

    # Process from latest onset to earliest so repeated notes split cleanly
    peak_pairs = [
        (int(t), int(f))
        for t, f in zip(peak_times, peak_freqs)
        if min_bin <= f <= max_bin and inferred_onsets[t, f] >= onset_threshold
    ]
    peak_pairs.sort(key=lambda x: x[0], reverse=True)

    for t_start, freq_idx in peak_pairs:
        if t_start >= n_frames - 1:
            continue
        i = t_start
        k = 0
        while i < n_frames - 1 and k < energy_tol:
            if remaining_energy[i, freq_idx] < frame_threshold:
                k += 1
            else:
                k = 0
            i += 1
        i -= k
        if i - t_start < min_note_frames:
            continue

        seg_energy = remaining_energy[t_start:i, freq_idx]
        amp = float(np.mean(seg_energy)) if seg_energy.size > 0 else float(notes_mat[t_start, freq_idx])
        peak_amp = float(np.max(seg_energy)) if seg_energy.size > 0 else amp
        # Clear consumed energy from this pitch & immediate adjacent semitone bleed
        remaining_energy[t_start:i, freq_idx] = 0.0
        if freq_idx > 0:
            remaining_energy[t_start:i, freq_idx - 1] *= 0.35
        if freq_idx + 1 < n_pitches:
            remaining_energy[t_start:i, freq_idx + 1] *= 0.35

        vel = int(round(max(24.0, min(124.0, 26.0 + 96.0 * (0.55 * peak_amp + 0.45 * amp)))))
        events.append(
            RawNote(
                pitch=freq_idx + BP_MIDI_OFFSET,
                start=t_start / BP_FPS,
                end=i / BP_FPS,
                velocity=vel,
            )
        )

    # Step 2: Melodia trick — catch sustained notes whose onset was smooth/soft
    if melodia_trick:
        energy_masked = remaining_energy.copy()
        if min_bin > 0:
            energy_masked[:, :min_bin] = 0.0
        if max_bin + 1 < n_pitches:
            energy_masked[:, max_bin + 1:] = 0.0

        max_iters = 2000
        for _ in range(max_iters):
            flat_idx = int(np.argmax(energy_masked))
            t_mid, freq_idx = divmod(flat_idx, n_pitches)
            peak_val = float(energy_masked[t_mid, freq_idx])
            if peak_val <= frame_threshold + 0.08:
                break

            # Walk forward
            i_end = t_mid
            k = 0
            while i_end < n_frames - 1 and k < energy_tol:
                if energy_masked[i_end, freq_idx] < frame_threshold:
                    k += 1
                else:
                    k = 0
                i_end += 1
            i_end -= k

            # Walk backward
            i_start = t_mid
            k = 0
            while i_start > 0 and k < energy_tol:
                if energy_masked[i_start, freq_idx] < frame_threshold:
                    k += 1
                else:
                    k = 0
                i_start -= 1
            i_start += k

            energy_masked[i_start:max(i_start + 1, i_end), freq_idx] = 0.0
            if i_end - i_start < max(min_note_frames, 7):
                continue

            amp = float(np.mean(notes_mat[i_start:i_end, freq_idx]))
            vel = int(round(max(24.0, min(115.0, 24.0 + 86.0 * amp))))
            events.append(
                RawNote(
                    pitch=freq_idx + BP_MIDI_OFFSET,
                    start=i_start / BP_FPS,
                    end=i_end / BP_FPS,
                    velocity=vel,
                )
            )

    events.sort(key=lambda x: (x.start, x.pitch))
    return events


def _transcribe_drums_audio(
    y_mono_22k: np.ndarray,
    sr: int = BP_SR,
    beat_times: Optional[List[float]] = None,
) -> List[RawNote]:
    """
    Multi-band spectral-flux drum onset transcriber:
    - Sub-bass (35-130 Hz) -> GM Kick (36)
    - Mid punch + body (180-2400 Hz) -> GM Snare/Clap (38)
    - High crisp (5500-11000 Hz) -> GM Closed Hi-Hat (42) / Open Hi-Hat (46) / Crash (49)
    """
    import librosa

    if y_mono_22k.size < sr // 4:
        return []
    rms_all = float(np.sqrt(np.mean(y_mono_22k ** 2)))
    if rms_all < 0.008:
        return []

    n_fft = 1024
    hop = 256
    S = np.abs(librosa.stft(y_mono_22k, n_fft=n_fft, hop_length=hop))
    freqs = librosa.fft_frequencies(sr=sr, n_fft=n_fft)
    fps = sr / float(hop)

    # Guard against false-positive drums on drumless acoustic/piano/Rhodes recordings:
    # Real drum kits have significant transient/cymbal energy in hi-hat/snare bands (> 2.5 kHz)
    # or strong broadband spectral flatness during hits.
    hf_mask = freqs >= 2800.0
    hf_energy = float(np.mean(S[hf_mask, :])) if np.any(hf_mask) else 0.0
    lf_energy = float(np.mean(S[(freqs >= 60.0) & (freqs <= 800.0), :])) + 1e-6
    hf_ratio = hf_energy / lf_energy
    if hf_ratio < 0.015:
        return []
    def _band_flux(f_lo: float, f_hi: float) -> np.ndarray:
        mask = (freqs >= f_lo) & (freqs <= f_hi)
        if not np.any(mask):
            return np.zeros(S.shape[1], dtype=np.float32)
        sub = np.log1p(10.0 * S[mask, :])
        diff = np.maximum(0.0, np.diff(sub, axis=1, prepend=sub[:, :1]))
        return np.mean(diff, axis=0).astype(np.float32)

    kick_env = _band_flux(35.0, 130.0)
    snare_env = _band_flux(180.0, 2400.0)
    hat_env = _band_flux(5500.0, 10800.0)

    def _pick_hits(env: np.ndarray, min_gap_sec: float, delta_mul: float, abs_floor: float) -> List[Tuple[float, float]]:
        if env.size < 4:
            return []
        med = float(np.median(env))
        std = float(np.std(env))
        peak_max = float(np.max(env))
        if peak_max < abs_floor or std < 1e-5:
            return []
        thresh = max(abs_floor, med + delta_mul * std)
        wait_frames = max(1, int(round(min_gap_sec * fps)))

        peaks = argrelmax(env, order=max(1, wait_frames // 2))[0]
        hits: List[Tuple[float, float]] = []
        last_f = -wait_frames
        for f in peaks:
            val = float(env[f])
            if val < thresh:
                continue
            if f - last_f < wait_frames:
                if hits and val > hits[-1][1] * peak_max:
                    hits[-1] = (f / fps, min(1.0, val / peak_max))
                    last_f = int(f)
                continue
            hits.append((f / fps, min(1.0, val / peak_max)))
            last_f = int(f)
        return hits

    kicks = _pick_hits(kick_env, min_gap_sec=0.14, delta_mul=1.55, abs_floor=0.18)
    snares = _pick_hits(snare_env, min_gap_sec=0.16, delta_mul=1.75, abs_floor=0.16)
    hats = _pick_hits(hat_env, min_gap_sec=0.085, delta_mul=1.40, abs_floor=0.12)

    beat_arr = np.array(beat_times or [], dtype=np.float32)
    notes: List[RawNote] = []

    for t, strength in kicks:
        vel = int(round(52 + 68 * strength))
        notes.append(RawNote(pitch=36, start=t, end=t + 0.14, velocity=min(122, vel)))

    for t, strength in snares:
        # Suppress snare bleed if a much stronger kick occurred within 25ms and high snare snap is weak
        near_kick = any(abs(t - kt) < 0.025 and ks > strength * 1.25 for kt, ks in kicks)
        if near_kick:
            continue
        vel = int(round(48 + 68 * strength))
        notes.append(RawNote(pitch=38, start=t, end=t + 0.13, velocity=min(120, vel)))

    for idx_h, (t, strength) in enumerate(hats):
        # Classify accent crashes on strong downbeats vs open/closed hi-hat
        pitch = 42  # Closed Hi-Hat
        if strength > 0.85 and beat_arr.size >= 4:
            # Check if aligned with a bar downbeat (every 4th beat)
            downbeats = beat_arr[::4]
            if float(np.min(np.abs(downbeats - t))) < 0.06:
                pitch = 49  # Crash Cymbal
        elif strength > 0.72:
            # Check gap to next hat hit: longer gap implies open hi-hat
            next_gap = (hats[idx_h + 1][0] - t) if idx_h + 1 < len(hats) else 0.5
            if next_gap > 0.28:
                pitch = 46  # Open Hi-Hat
        vel = int(round(36 + 58 * strength))
        notes.append(RawNote(pitch=pitch, start=t, end=t + 0.09, velocity=min(108, vel)))

    notes.sort(key=lambda x: (x.start, x.pitch))
    return notes


def _separate_4_stems(
    source_wav: Path,
    stems_dir: Path,
    on_progress: Optional[Callable[[float, str], None]] = None,
) -> Optional[Dict[str, Path]]:
    """
    Run 4-stem ONNX separation via demucs-onnx (htdemucs, fp16weights) with disk caching.
    Returns dict {vocals, bass, other, drums} -> Path or None if unavailable/failed.
    """
    stem_names = ("vocals", "bass", "other", "drums")
    cached = {name: stems_dir / f"{name}.wav" for name in stem_names}
    if all(p.is_file() and p.stat().st_size > 1024 for p in cached.values()):
        if on_progress:
            on_progress(35.0, "Reusing cached 4-stem ONNX separation...")
        return cached

    if not is_demucs_available():
        log.warning("demucs-onnx not installed; falling back to Fast single-pass transcription.")
        return None

    try:
        import demucs_onnx

        ensure_demucs_prewarmed(
            on_progress=(lambda msg: on_progress(22.0, msg)) if on_progress else None,
        )
        if on_progress:
            on_progress(28.0, f"Separating 4 stems (Vocals, Bass, Other, Drums) via {DEMUCS_MODEL} ONNX...")

        stems_dir.mkdir(parents=True, exist_ok=True)
        providers = "cpu" if ONNX_DEVICE == "cpu" else "auto"
        demucs_onnx.separate(
            str(source_wav),
            output_dir=str(stems_dir),
            model=DEMUCS_MODEL,
            providers=providers,
            precision=DEMUCS_PRECISION,  # type: ignore[arg-type]
            cache_dir=str(DEMUCS_CACHE_DIR),
            verbose=False,
            progress=False,
        )
        if all(p.is_file() and p.stat().st_size > 1024 for p in cached.values()):
            return cached
        log.warning("demucs-onnx finished without writing all 4 expected stems")
        return None
    except Exception as exc:
        log.warning("4-stem ONNX separation failed (%s); falling back to Fast mode.", exc)
        return None


def _stem_rms(wav_path: Path) -> float:
    try:
        data, _ = sf.read(str(wav_path), dtype="float32", always_2d=True)
        return float(np.sqrt(np.mean(data ** 2))) if data.size > 0 else 0.0
    except Exception:
        return 0.0


def _transcribe_single_stem(
    stem_name: str,
    stem_wav: Path,
    beat_times: List[float],
    on_progress: Optional[Callable[[str], None]] = None,
) -> Optional[VoiceTrack]:
    """Specialized transcription profile per separated stem."""
    rms = _stem_rms(stem_wav)
    if rms < 0.004:
        return None

    y_22k, _ = load_mono_audio(stem_wav, target_sr=BP_SR)

    if stem_name == "drums":
        drum_notes = _transcribe_drums_audio(y_22k, sr=BP_SR, beat_times=beat_times)
        if len(drum_notes) < 4:
            return None
        return VoiceTrack(
            voice_id="Drums",
            name="Drums",
            role="drums",
            program=0,
            is_drum=True,
            clef="perc",
            notes=drum_notes,
        )

    notes_mat, onsets_mat = _run_basic_pitch_inference(y_22k, on_progress=on_progress)

    if stem_name == "vocals":
        raw = _decode_basic_pitch_notes(
            notes_mat,
            onsets_mat,
            onset_threshold=0.52,
            frame_threshold=0.34,
            min_note_frames=6,
            min_midi=48,
            max_midi=94,
            melodia_trick=True,
        )
        cleaned = denoise_notes(
            raw,
            role="melody",
            min_dur_sec=0.07,
            min_velocity=26,
            min_pitch=48,
            max_pitch=94,
        )
        if len(cleaned) < 3:
            return None
        return VoiceTrack(
            voice_id="Melody",
            name="Lead Melody",
            role="melody",
            program=66,  # Tenor Sax / Lead default (Gemini post-pass refines to best SFZ)
            is_drum=False,
            clef="treble",
            notes=cleaned,
        )

    if stem_name == "bass":
        raw = _decode_basic_pitch_notes(
            notes_mat,
            onsets_mat,
            onset_threshold=0.45,
            frame_threshold=0.28,
            min_note_frames=6,
            min_midi=28,
            max_midi=62,
            melodia_trick=True,
        )
        cleaned = denoise_notes(
            raw,
            role="bass",
            min_dur_sec=0.08,
            min_velocity=22,
            min_pitch=28,
            max_pitch=62,
        )
        if len(cleaned) < 3:
            return None
        return VoiceTrack(
            voice_id="Bass",
            name="Bass",
            role="bass",
            program=32,  # Acoustic Upright Bass (Sneakybass SFZ)
            is_drum=False,
            clef="bass",
            notes=cleaned,
        )

    # "other" -> harmonic accompaniment (Piano / Rhodes / Guitar / Keys)
    raw = _decode_basic_pitch_notes(
        notes_mat,
        onsets_mat,
        onset_threshold=0.48,
        frame_threshold=0.30,
        min_note_frames=5,
        min_midi=36,
        max_midi=96,
        melodia_trick=True,
    )
    cleaned = denoise_notes(
        raw,
        role="harmony",
        min_dur_sec=0.06,
        min_velocity=22,
        min_pitch=36,
        max_pitch=96,
        max_polyphony=4,
    )
    if len(cleaned) < 3:
        return None
    return VoiceTrack(
        voice_id="Harmony",
        name="Piano & Chords",
        role="harmony",
        program=0,  # Salamander Grand Piano SFZ default
        is_drum=False,
        clef="treble",
        notes=cleaned,
    )


def _transcribe_solo_single_instrument(
    source_wav: Path,
    on_progress: Optional[Callable[[float, str], None]] = None,
) -> List[VoiceTrack]:
    """
    Solo 1-instrument mode: skips Demucs 4-stem separation and HPSS/pitch-register splitting,
    preserving the entire performance on one unified polyphonic track.
    """
    if on_progress:
        on_progress(35.0, "Running Solo 1-Instrument Basic Pitch ONNX (no stem split)...")

    y_22k, _ = load_mono_audio(source_wav, target_sr=BP_SR)
    notes_mat, onsets_mat = _run_basic_pitch_inference(
        y_22k,
        on_progress=(lambda msg: on_progress(50.0, msg)) if on_progress else None,
    )
    raw = _decode_basic_pitch_notes(
        notes_mat,
        onsets_mat,
        onset_threshold=0.45,
        frame_threshold=0.28,
        min_note_frames=4,
        min_midi=21,
        max_midi=108,
        melodia_trick=True,
    )
    cleaned = denoise_notes(
        raw,
        role="harmony",
        min_dur_sec=0.05,
        min_velocity=20,
        min_pitch=21,
        max_pitch=108,
        max_polyphony=8,
    )
    if not cleaned:
        return []
    return [
        VoiceTrack(
            voice_id="Solo",
            name="Solo Instrument",
            role="comping",
            program=0,
            is_drum=False,
            clef="treble",
            notes=cleaned,
        )
    ]


def _transcribe_fast_single_pass(
    source_wav: Path,
    beat_times: List[float],
    on_progress: Optional[Callable[[float, str], None]] = None,
) -> List[VoiceTrack]:
    """
    Fast mode (no 4-stem Demucs separation):
    - HPSS harmonic/percussive split
    - Single-pass Basic Pitch ONNX on harmonic signal -> split cleanly into Lead, Harmony, and Bass
    - Drum onset extraction on percussive signal
    """
    import librosa

    if on_progress:
        on_progress(35.0, "Running Fast single-pass Basic Pitch ONNX + HPSS...")

    y_22k, _ = load_mono_audio(source_wav, target_sr=BP_SR)
    y_harm, y_perc = librosa.effects.hpss(y_22k, margin=1.5)

    notes_mat, onsets_mat = _run_basic_pitch_inference(
        y_harm,
        on_progress=(lambda msg: on_progress(45.0, msg)) if on_progress else None,
    )
    raw = _decode_basic_pitch_notes(
        notes_mat,
        onsets_mat,
        onset_threshold=0.48,
        frame_threshold=0.30,
        min_note_frames=5,
        min_midi=28,
        max_midi=96,
        melodia_trick=True,
    )

    bass_raw = [n for n in raw if n.pitch <= 52]
    upper_raw = [n for n in raw if n.pitch > 52]

    # Split upper notes into skyline lead melody (highest note in each 120ms window when >= 2 notes) vs harmony
    upper_cleaned = denoise_notes(upper_raw, role="harmony", min_dur_sec=0.06, min_velocity=22, min_pitch=48, max_pitch=96, max_polyphony=4)
    bass_cleaned = denoise_notes(bass_raw, role="bass", min_dur_sec=0.08, min_velocity=22, min_pitch=28, max_pitch=54)

    # Extract skyline melody if upper track has strong polyphony
    melody_notes: List[RawNote] = []
    harmony_notes: List[RawNote] = []
    i = 0
    while i < len(upper_cleaned):
        cluster = [upper_cleaned[i]]
        j = i + 1
        while j < len(upper_cleaned) and upper_cleaned[j].start - upper_cleaned[i].start <= 0.05:
            cluster.append(upper_cleaned[j])
            j += 1
        if len(cluster) >= 2:
            top = max(cluster, key=lambda c: c.pitch)
            if top.pitch >= 62:
                melody_notes.append(top)
                harmony_notes.extend([c for c in cluster if c is not top])
            else:
                harmony_notes.extend(cluster)
        else:
            if cluster[0].pitch >= 67:
                melody_notes.append(cluster[0])
            else:
                harmony_notes.append(cluster[0])
        i = j

    voices: List[VoiceTrack] = []
    if len(melody_notes) >= 6:
        voices.append(VoiceTrack(
            voice_id="Melody",
            name="Lead Melody",
            role="melody",
            program=4,  # Rhodes / Lead
            is_drum=False,
            clef="treble",
            notes=denoise_notes(melody_notes, role="melody", min_dur_sec=0.065, min_velocity=24, min_pitch=55, max_pitch=96),
        ))
    if harmony_notes:
        voices.append(VoiceTrack(
            voice_id="Harmony",
            name="Piano & Chords",
            role="harmony",
            program=0,
            is_drum=False,
            clef="treble",
            notes=harmony_notes,
        ))
    elif upper_cleaned and not voices:
        voices.append(VoiceTrack(
            voice_id="Harmony",
            name="Piano & Melody",
            role="harmony",
            program=0,
            is_drum=False,
            clef="treble",
            notes=upper_cleaned,
        ))
    if len(bass_cleaned) >= 4:
        voices.append(VoiceTrack(
            voice_id="Bass",
            name="Bass",
            role="bass",
            program=32,
            is_drum=False,
            clef="bass",
            notes=bass_cleaned,
        ))

    # In Fast mode (HPSS), only run drum extraction when percussive component has genuine drum energy
    harm_rms = float(np.sqrt(np.mean(y_harm ** 2))) + 1e-6
    perc_rms = float(np.sqrt(np.mean(y_perc ** 2)))
    if (perc_rms / harm_rms) >= 0.24:
        drum_notes = _transcribe_drums_audio(y_perc, sr=BP_SR, beat_times=beat_times)
        if len(drum_notes) >= 8:
            voices.append(VoiceTrack(
                voice_id="Drums",
                name="Drums",
                role="drums",
                program=0,
                is_drum=True,
                clef="perc",
                notes=drum_notes,
            ))
    return voices


def _serialize_voices(voices: List[VoiceTrack]) -> List[Dict[str, Any]]:
    return [
        {
            "voice_id": v.voice_id,
            "name": v.name,
            "role": v.role,
            "program": v.program,
            "is_drum": v.is_drum,
            "clef": v.clef,
            "sound_id": v.sound_id,
            "notes": [
                {"pitch": n.pitch, "start": round(n.start, 4), "end": round(n.end, 4), "velocity": n.velocity}
                for n in v.notes
            ],
        }
        for v in voices
    ]


def _deserialize_voices(data: List[Dict[str, Any]]) -> List[VoiceTrack]:
    out: List[VoiceTrack] = []
    for item in data:
        notes = [
            RawNote(
                pitch=int(n["pitch"]),
                start=float(n["start"]),
                end=float(n["end"]),
                velocity=int(n.get("velocity", 80)),
            )
            for n in item.get("notes", [])
        ]
        out.append(
            VoiceTrack(
                voice_id=str(item["voice_id"]),
                name=str(item["name"]),
                role=str(item.get("role", "harmony")),
                program=int(item.get("program", 0)),
                is_drum=bool(item.get("is_drum", False)),
                clef=str(item.get("clef", "treble")),
                sound_id=item.get("sound_id"),
                notes=notes,
            )
        )
    return out


def _voice_summary(v: VoiceTrack, idx: int) -> Dict[str, Any]:
    pitches = [n.pitch for n in v.notes]
    avg_vel = int(round(sum(n.velocity for n in v.notes) / max(1, len(v.notes))))
    return {
        "track_id": idx,
        "voice_id": v.voice_id,
        "name": v.name,
        "role": v.role,
        "program": v.program,
        "is_drum": v.is_drum,
        "note_count": len(v.notes),
        "min_pitch": min(pitches) if pitches else 0,
        "max_pitch": max(pitches) if pitches else 0,
        "avg_velocity": avg_vel,
    }


def transcribe_audio_file(
    input_path: Path,
    *,
    mode: str = "accurate",  # "accurate" | "fast" | "solo"
    start_sec: float = 0.0,
    duration_sec: float = 0.0,
    title: str = "",
    force_recompute: bool = False,
    on_progress: Optional[Callable[[float, str], None]] = None,
) -> Dict[str, Any]:
    """
    Full content-cached audio-to-MIDI & ABC 2.1 transcription pipeline:
    1. Decode audio/video slice to 44.1 kHz stereo WAV (cached by content hash)
    2. DSP global musical analysis: BPM, beat grid, meter, key, chord progression, sections (cached)
    3. Accurate mode: 4-stem ONNX separation (htdemucs) + concurrent specialized per-stem transcription
       Fast mode: HPSS + single-pass Basic Pitch ONNX + pitch-register voice splitting
       Solo mode: Full-bandwidth single-pass Basic Pitch ONNX into 1 unified instrument track (no split)
    4. Write expressive multi-track MIDI (exact timing & velocities) + clean quantized ABC 2.1 (1/16 + triplets)
    """
    t0 = time.time()
    input_path = Path(input_path)
    if not input_path.is_file():
        raise FileNotFoundError(f"Audio file not found: {input_path}")

    raw_mode = (mode or "").strip().lower()
    norm_mode = raw_mode if raw_mode in ("fast", "solo") else "accurate"
    cache_key = _compute_file_cache_key(input_path, start_sec, duration_sec)
    cache_dir = TRANSCRIBE_CACHE_DIR / cache_key
    cache_dir.mkdir(parents=True, exist_ok=True)

    source_wav = cache_dir / "source.wav"
    if force_recompute or not (source_wav.is_file() and source_wav.stat().st_size > 1024):
        if on_progress:
            on_progress(10.0, "Decoding source audio...")
        dur_sec = decode_audio_to_wav(input_path, source_wav, start_sec=start_sec, duration_sec=duration_sec, target_sr=44100)
    else:
        dur_sec = float(sf.info(str(source_wav)).duration)
        if on_progress:
            on_progress(12.0, "Reusing cached source audio...")

    # Stage 2: DSP Analysis (BPM, key, meter, chords, sections)
    dsp_cache_path = cache_dir / "dsp.json"
    if not force_recompute and dsp_cache_path.is_file():
        dsp = json.loads(dsp_cache_path.read_text(encoding="utf-8"))
        if on_progress:
            on_progress(20.0, f"Reusing cached DSP analysis ({dsp.get('detected_bpm')} BPM, {dsp.get('detected_key')})...")
    else:
        if on_progress:
            on_progress(16.0, "Analyzing BPM, beat grid, key, chords & structure...")
        dsp = analyze_audio_dsp(source_wav)
        dsp_cache_path.write_text(json.dumps(dsp, indent=2), encoding="utf-8")

    # Stage 3: Transcription (cached per mode)
    tracks_cache_path = cache_dir / f"raw_tracks_{norm_mode}.json"
    used_mode = norm_mode
    cache_hit = False

    if not force_recompute and tracks_cache_path.is_file():
        cached_payload = json.loads(tracks_cache_path.read_text(encoding="utf-8"))
        voices = _deserialize_voices(cached_payload.get("voices", []))
        used_mode = cached_payload.get("used_mode", norm_mode)
        cache_hit = True
        if on_progress:
            on_progress(72.0, f"Reusing cached {used_mode} MIDI transcription ({len(voices)} voice(s))...")
    else:
        beat_times = dsp.get("beat_times", [])
        voices = []

        if norm_mode == "solo":
            voices = _transcribe_solo_single_instrument(source_wav, on_progress=on_progress)
        elif norm_mode == "accurate":
            stems_dir = cache_dir / "stems_4"
            stems_map = _separate_4_stems(source_wav, stems_dir, on_progress=on_progress)
            if stems_map is not None:
                if on_progress:
                    on_progress(45.0, "Transcribing separated stems (Vocals, Bass, Harmony, Drums) via Basic Pitch ONNX...")
                # Run per-stem transcription concurrently (bounded to 2 threads so memory stays lean)
                ordered_stems = ["vocals", "other", "bass", "drums"]
                results: Dict[str, Optional[VoiceTrack]] = {}
                with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                    futs = {
                        pool.submit(_transcribe_single_stem, sname, stems_map[sname], beat_times): sname
                        for sname in ordered_stems
                    }
                    for fut in concurrent.futures.as_completed(futs):
                        sname = futs[fut]
                        try:
                            results[sname] = fut.result()
                        except Exception as exc:
                            log.warning("Stem %s transcription failed: %s", sname, exc)
                            results[sname] = None
                for sname in ordered_stems:
                    vt = results.get(sname)
                    if vt is not None and vt.notes:
                        voices.append(vt)
            else:
                used_mode = "fast_fallback"

        if not voices and norm_mode != "solo":
            voices = _transcribe_fast_single_pass(source_wav, beat_times, on_progress=on_progress)

        tracks_cache_path.write_text(
            json.dumps({"used_mode": used_mode, "voices": _serialize_voices(voices)}, indent=2),
            encoding="utf-8",
        )

    # Stage 4: Write expressive MIDI & deterministic quantized ABC 2.1
    if on_progress:
        on_progress(78.0, "Quantizing beat grid (1/16 + triplets) and engraving ABC 2.1 + expressive MIDI...")

    clean_title = (title or "").strip() or input_path.stem.replace("_", " ").strip() or "Transcribed Track"
    bpm = float(dsp.get("bpm", 100.0))
    meter = str(dsp.get("meter", "4/4"))
    detected_key = str(dsp.get("detected_key", "C"))

    midi_path = cache_dir / f"transcribed_{norm_mode}.mid"
    write_expressive_midi(
        voices,
        midi_path,
        bpm=bpm,
        meter=meter,
        detected_key=detected_key,
    )

    abc_text = notes_to_abc(
        voices,
        title=clean_title,
        bpm=bpm,
        meter=meter,
        detected_key=detected_key,
        duration_sec=dur_sec,
        chords=dsp.get("chords", []),
        sections=dsp.get("sections", []),
    )

    abc_path = cache_dir / f"transcribed_{norm_mode}.abc"
    abc_path.write_text(abc_text, encoding="utf-8")

    elapsed = round(time.time() - t0, 2)
    return {
        "cache_key": cache_key,
        "cache_hit": cache_hit,
        "mode_requested": norm_mode,
        "mode_used": used_mode,
        "elapsed_sec": elapsed,
        "title": clean_title,
        "source_wav_path": str(source_wav),
        "midi_path": str(midi_path),
        "abc": abc_text,
        "duration_sec": round(dur_sec, 3),
        "detected_bpm": int(round(bpm)),
        "exact_bpm": bpm,
        "meter": meter,
        "detected_key": detected_key,
        "key_confidence": dsp.get("key_confidence", 0.0),
        "chords": dsp.get("chords", []),
        "chord_summary": dsp.get("chord_summary", ""),
        "sections": dsp.get("sections", []),
        "voices": [_voice_summary(v, idx) for idx, v in enumerate(voices)],
    }
