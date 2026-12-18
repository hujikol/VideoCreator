from __future__ import annotations

import logging
import math
import shutil
import subprocess
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

import numpy as np
import soundfile as sf
from scipy.ndimage import gaussian_filter1d

from .config import MAX_TRANSCRIBE_DURATION_SEC, build_subprocess_env, resolve_binary

log = logging.getLogger("synth.audio_dsp")

# Pitch-class names for major/minor keys (preferring standard musical flats/sharps)
MAJOR_KEY_NAMES = ["C", "Db", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"]
MINOR_KEY_NAMES = ["Cm", "C#m", "Dm", "Ebm", "Em", "Fm", "F#m", "Gm", "G#m", "Am", "Bbm", "Bm"]

# Temperley / Krumhansl-Schmuckler key profiles
_KS_MAJOR = np.array([6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88], dtype=np.float32)
_KS_MINOR = np.array([6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17], dtype=np.float32)
_KS_MAJOR = (_KS_MAJOR - _KS_MAJOR.mean()) / (_KS_MAJOR.std() + 1e-8)
_KS_MINOR = (_KS_MINOR - _KS_MINOR.mean()) / (_KS_MINOR.std() + 1e-8)

# Chord templates (intervals from root, suffix, complexity penalty)
_CHORD_SPECS: List[Tuple[str, Tuple[int, ...], float]] = [
    ("", (0, 4, 7), 0.00),
    ("m", (0, 3, 7), 0.00),
    ("7", (0, 4, 7, 10), 0.04),
    ("maj7", (0, 4, 7, 11), 0.045),
    ("m7", (0, 3, 7, 10), 0.035),
    ("sus4", (0, 5, 7), 0.06),
    ("dim", (0, 3, 6), 0.08),
]

FLAT_ROOTS = ["C", "Db", "D", "Eb", "E", "F", "Gb", "G", "Ab", "A", "Bb", "B"]
SHARP_ROOTS = ["C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"]
FLAT_KEY_INDICES_MAJOR = {5, 10, 3, 8, 1}  # F, Bb, Eb, Ab, Db
FLAT_KEY_INDICES_MINOR = {2, 7, 0, 5, 10, 3}  # Dm, Gm, Cm, Fm, Bbm, Ebm


def _build_chord_templates(use_flats: bool) -> Tuple[List[str], np.ndarray, np.ndarray]:
    root_names = FLAT_ROOTS if use_flats else SHARP_ROOTS
    labels: List[str] = []
    mats: List[np.ndarray] = []
    penalties: List[float] = []
    for r in range(12):
        for suffix, intervals, pen in _CHORD_SPECS:
            vec = np.zeros(12, dtype=np.float32)
            for idx, iv in enumerate(intervals):
                vec[(r + iv) % 12] = 1.15 if idx == 0 else (0.95 if idx in (1, 2) else 0.72)
            vec /= (np.linalg.norm(vec) + 1e-8)
            labels.append(f"{root_names[r]}{suffix}")
            mats.append(vec)
            penalties.append(pen)
    return labels, np.stack(mats, axis=0), np.array(penalties, dtype=np.float32)


def _diatonic_pitch_classes(key_root: int, key_mode: str) -> set[int]:
    scale = (0, 2, 4, 5, 7, 9, 11) if key_mode == "major" else (0, 2, 3, 5, 7, 8, 10)
    return {(key_root + iv) % 12 for iv in scale}


def decode_audio_to_wav(
    input_path: Path,
    out_wav_path: Path,
    start_sec: float = 0.0,
    duration_sec: float = 0.0,
    target_sr: int = 44100,
) -> float:
    """
    Decode any local audio/video file (WAV/MP3/FLAC/M4A/MP4/OGG/WEBM) into clean 44.1 kHz stereo float/PCM WAV.
    If duration_sec <= 0, decodes full song up to MAX_TRANSCRIBE_DURATION_SEC (default 360s).
    Returns decoded duration in seconds.
    """
    input_path = Path(input_path)
    out_wav_path = Path(out_wav_path)
    out_wav_path.parent.mkdir(parents=True, exist_ok=True)

    max_dur = MAX_TRANSCRIBE_DURATION_SEC
    eff_dur = float(duration_sec) if duration_sec and duration_sec > 0 else max_dur
    eff_dur = max(2.0, min(eff_dur, max_dur))
    eff_start = max(0.0, float(start_sec or 0.0))

    ffmpeg_exe = resolve_binary("ffmpeg", "FFMPEG_BIN") or shutil.which("ffmpeg")
    if ffmpeg_exe:
        cmd = [ffmpeg_exe, "-y", "-hide_banner", "-loglevel", "error"]
        if eff_start > 0:
            cmd += ["-ss", f"{eff_start:.3f}"]
        cmd += [
            "-i", str(input_path),
            "-vn",
            "-t", f"{eff_dur:.3f}",
            "-acodec", "pcm_s16le",
            "-ar", str(target_sr),
            "-ac", "2",
            str(out_wav_path),
        ]
        proc = subprocess.run(
            cmd,
            env=build_subprocess_env(),
            capture_output=True,
            text=True,
            timeout=180,
        )
        if proc.returncode == 0 and out_wav_path.is_file() and out_wav_path.stat().st_size > 1024:
            info = sf.info(str(out_wav_path))
            return float(info.duration)

    # Pure-Python fallback via soundfile + librosa/soxr
    data, sr = sf.read(str(input_path), dtype="float32", always_2d=True)
    start_frame = int(round(eff_start * sr))
    end_frame = min(data.shape[0], start_frame + int(round(eff_dur * sr)))
    if start_frame >= data.shape[0]:
        start_frame = 0
    sliced = data[start_frame:end_frame]
    if sliced.shape[1] == 1:
        sliced = np.repeat(sliced, 2, axis=1)
    elif sliced.shape[1] > 2:
        sliced = sliced[:, :2]

    if sr != target_sr and sliced.shape[0] > 1:
        import librosa
        ch0 = librosa.resample(sliced[:, 0], orig_sr=sr, target_sr=target_sr)
        ch1 = librosa.resample(sliced[:, 1], orig_sr=sr, target_sr=target_sr)
        sliced = np.column_stack([ch0, ch1]).astype(np.float32)

    sf.write(str(out_wav_path), sliced, target_sr, format="WAV", subtype="PCM_16")
    return float(sliced.shape[0] / float(target_sr))


def load_mono_audio(wav_path: Path, target_sr: int = 22050) -> Tuple[np.ndarray, int]:
    """Load audio as float32 mono resampled to target_sr."""
    data, sr = sf.read(str(wav_path), dtype="float32", always_2d=True)
    mono = np.mean(data, axis=1).astype(np.float32)
    if sr != target_sr and mono.size > 1:
        import librosa
        mono = librosa.resample(mono, orig_sr=sr, target_sr=target_sr).astype(np.float32)
        sr = target_sr
    return mono, sr


def _estimate_meter(onset_env: np.ndarray, beat_frames: np.ndarray) -> Tuple[str, int]:
    """Estimate 4/4 vs 3/4 vs 6/8 using beat-level onset accent periodicity."""
    if beat_frames.size < 8:
        return "4/4", 4

    # Sample local onset energy around each beat
    n_env = onset_env.shape[0]
    beat_strengths = np.zeros(beat_frames.size, dtype=np.float32)
    for i, bf in enumerate(beat_frames):
        lo = max(0, int(bf) - 2)
        hi = min(n_env, int(bf) + 3)
        if hi > lo:
            beat_strengths[i] = float(np.max(onset_env[lo:hi]))

    beat_strengths -= float(np.mean(beat_strengths))
    norm = float(np.dot(beat_strengths, beat_strengths)) + 1e-8

    def _lag_score(lag: int) -> float:
        if beat_strengths.size <= lag + 2:
            return -1.0
        a = beat_strengths[:-lag]
        b = beat_strengths[lag:]
        return float(np.dot(a, b)) / norm

    s3 = _lag_score(3)
    s4 = _lag_score(4)
    s6 = _lag_score(6)

    # Strong bias toward 4/4 unless 3-beat / 6-beat periodicity clearly dominates
    if s3 > s4 + 0.14 and s3 > 0.12:
        if s6 > s3 + 0.05:
            return "6/8", 6
        return "3/4", 3
    return "4/4", 4


def _disambiguate_bpm(raw_bpm: float, onset_env: np.ndarray, sr: int, hop_length: int) -> float:
    """Keep BPM in musically natural range (62-172 BPM) avoiding obvious half/double-time errors."""
    bpm = float(raw_bpm)
    if not math.isfinite(bpm) or bpm <= 0:
        return 100.0
    while bpm < 60.0:
        bpm *= 2.0
    while bpm > 176.0:
        bpm /= 2.0

    # Check tempogram preference between bpm and half/double if borderline
    try:
        import librosa
        tg = librosa.feature.tempogram(onset_envelope=onset_env, sr=sr, hop_length=hop_length)
        mean_tg = np.mean(tg, axis=1)
        tempi = librosa.tempo_frequencies(tg.shape[0], sr=sr, hop_length=hop_length)

        def _score(cand: float) -> float:
            if cand < 58.0 or cand > 176.0:
                return -1.0
            idx = int(np.argmin(np.abs(tempi - cand)))
            lo = max(0, idx - 1)
            hi = min(mean_tg.size, idx + 2)
            # Mild prior toward 75-135 BPM
            prior = 1.0 - 0.12 * abs(math.log2(cand / 104.0))
            return float(np.max(mean_tg[lo:hi])) * prior

        candidates = [bpm, bpm * 0.5, bpm * 2.0]
        best = max(candidates, key=_score)
        if _score(best) > _score(bpm) * 1.18:
            bpm = best
    except Exception:
        pass

    return round(float(bpm), 1)


def _detect_key_from_chroma(chroma: np.ndarray) -> Tuple[str, int, str, float]:
    """Krumhansl-Schmuckler correlation on mean harmonic CQT chroma."""
    profile = np.mean(chroma, axis=1).astype(np.float32)
    if float(np.std(profile)) < 1e-6:
        return "C", 0, "major", 0.0
    p_norm = (profile - profile.mean()) / (profile.std() + 1e-8)

    best_score = -999.0
    second_score = -999.0
    best_root = 0
    best_mode = "major"

    for r in range(12):
        maj_rot = np.roll(_KS_MAJOR, r)
        min_rot = np.roll(_KS_MINOR, r)
        maj_s = float(np.dot(p_norm, maj_rot)) / 12.0
        min_s = float(np.dot(p_norm, min_rot)) / 12.0
        for mode, sc in (("major", maj_s), ("minor", min_s)):
            if sc > best_score:
                second_score = best_score
                best_score = sc
                best_root = r
                best_mode = mode
            elif sc > second_score:
                second_score = sc

    key_name = MAJOR_KEY_NAMES[best_root] if best_mode == "major" else MINOR_KEY_NAMES[best_root]
    conf = max(0.0, min(1.0, (best_score + 1.0) * 0.5))
    return key_name, best_root, best_mode, round(conf, 3)


def _extract_chords_by_bar(
    chroma: np.ndarray,
    sr: int,
    hop_length: int,
    beat_times: np.ndarray,
    beats_per_bar: int,
    key_root: int,
    key_mode: str,
) -> List[Dict[str, Any]]:
    """Viterbi-smoothed bar-level chord recognition synchronized to detected beats."""
    use_flats = (
        (key_mode == "major" and key_root in FLAT_KEY_INDICES_MAJOR)
        or (key_mode == "minor" and key_root in FLAT_KEY_INDICES_MINOR)
    )
    labels, templates, penalties = _build_chord_templates(use_flats)
    diatonic = _diatonic_pitch_classes(key_root, key_mode)

    # Mild diatonic prior bonus for chords whose root + triad tones belong to key
    n_chords = len(labels)
    diatonic_bonus = np.zeros(n_chords, dtype=np.float32)
    for idx in range(n_chords):
        r = idx // len(_CHORD_SPECS)
        spec_idx = idx % len(_CHORD_SPECS)
        intervals = _CHORD_SPECS[spec_idx][1]
        in_scale = sum(1 for iv in intervals if (r + iv) % 12 in diatonic)
        if in_scale == len(intervals):
            diatonic_bonus[idx] = 0.08
        elif r in diatonic:
            diatonic_bonus[idx] = 0.02

    # Build bar boundaries from beat_times
    fps = float(sr) / float(hop_length)
    n_frames = chroma.shape[1]
    dur_sec = n_frames / fps

    bar_step = 3 if beats_per_bar == 3 else (2 if beats_per_bar == 6 else 4)
    if beat_times.size >= bar_step:
        bar_starts = [float(beat_times[i]) for i in range(0, beat_times.size, bar_step)]
    else:
        bar_len = 2.0
        bar_starts = [i * bar_len for i in range(max(1, int(math.ceil(dur_sec / bar_len))))]

    if not bar_starts:
        return []

    # Compute normalized chroma vector per bar
    bar_chromas: List[np.ndarray] = []
    bar_spans: List[Tuple[float, float]] = []
    for i, st in enumerate(bar_starts):
        en = bar_starts[i + 1] if i + 1 < len(bar_starts) else dur_sec
        if en <= st + 0.1:
            continue
        f0 = max(0, min(n_frames - 1, int(round(st * fps))))
        f1 = max(f0 + 1, min(n_frames, int(round(en * fps))))
        vec = np.mean(chroma[:, f0:f1], axis=1).astype(np.float32)
        norm = float(np.linalg.norm(vec))
        if norm > 1e-6:
            vec /= norm
        bar_chromas.append(vec)
        bar_spans.append((st, en))

    n_bars = len(bar_chromas)
    if n_bars == 0:
        return []

    # Emission matrix [n_bars, n_chords]
    X = np.stack(bar_chromas, axis=0)
    emissions = X @ templates.T - penalties[None, :] + diatonic_bonus[None, :]

    # Viterbi decoding with stay bonus (smooth chord changes)
    stay_bonus = 0.11
    dp = np.zeros_like(emissions)
    back = np.zeros((n_bars, n_chords), dtype=np.int32)
    dp[0] = emissions[0]
    for t in range(1, n_bars):
        prev = dp[t - 1]
        best_prev_idx = int(np.argmax(prev))
        best_prev_val = float(prev[best_prev_idx])
        for c in range(n_chords):
            stay_val = float(prev[c]) + stay_bonus
            if stay_val >= best_prev_val:
                dp[t, c] = stay_val + emissions[t, c]
                back[t, c] = c
            else:
                dp[t, c] = best_prev_val + emissions[t, c]
                back[t, c] = best_prev_idx

    path = np.zeros(n_bars, dtype=np.int32)
    path[-1] = int(np.argmax(dp[-1]))
    for t in range(n_bars - 2, -1, -1):
        path[t] = back[t + 1, path[t + 1]]

    chords: List[Dict[str, Any]] = []
    for i, c_idx in enumerate(path):
        st, en = bar_spans[i]
        chords.append({
            "bar": i + 1,
            "start_sec": round(st, 3),
            "end_sec": round(en, 3),
            "chord": labels[int(c_idx)],
        })
    return chords


def _detect_sections(
    chroma: np.ndarray,
    rms: np.ndarray,
    chords: List[Dict[str, Any]],
    sr: int,
    hop_length: int,
) -> List[Dict[str, Any]]:
    """Detect phrase/section boundaries from bar-level chroma & energy novelty."""
    if not chords:
        return []

    fps = float(sr) / float(hop_length)
    n_bars = len(chords)
    if n_bars <= 8:
        chord_seq = [c["chord"] for c in chords[:8]]
        return [{
            "bar": 1,
            "end_bar": n_bars,
            "start_sec": chords[0]["start_sec"],
            "end_sec": chords[-1]["end_sec"],
            "label": "Main Theme",
            "energy": 0.7,
            "chords": chord_seq,
        }]

    # Build per-bar feature vector (12 chroma + 1 normalized RMS)
    feats: List[np.ndarray] = []
    energies: List[float] = []
    n_frames = chroma.shape[1]
    rms_max = float(np.max(rms)) + 1e-6
    for c in chords:
        f0 = max(0, min(n_frames - 1, int(round(c["start_sec"] * fps))))
        f1 = max(f0 + 1, min(n_frames, int(round(c["end_sec"] * fps))))
        ch = np.mean(chroma[:, f0:f1], axis=1)
        ch = ch / (np.linalg.norm(ch) + 1e-6)
        en = float(np.mean(rms[f0:f1])) / rms_max
        energies.append(en)
        feats.append(np.concatenate([ch, np.array([en * 1.5], dtype=np.float32)]))

    F = np.stack(feats, axis=0)
    # Compute 4-bar checkerboard novelty at every 4-bar / 8-bar phrase boundary
    win = 4
    novelty = np.zeros(n_bars, dtype=np.float32)
    for b in range(win, n_bars - win):
        left = np.mean(F[b - win:b], axis=0)
        right = np.mean(F[b:b + win], axis=0)
        dist = float(np.linalg.norm(right - left))
        # Prefer 8-bar / 4-bar musical phrase boundaries
        if b % 8 == 0:
            dist *= 1.25
        elif b % 4 == 0:
            dist *= 1.12
        novelty[b] = dist

    # Pick up to 7 well-spaced section boundaries (minimum 8 bars apart)
    boundaries = [0]
    min_gap = 8
    cand_indices = list(np.argsort(novelty)[::-1])
    thresh = float(np.mean(novelty) + 0.55 * np.std(novelty))
    for idx in cand_indices:
        b = int(idx)
        if novelty[b] < thresh:
            break
        if all(abs(b - prev) >= min_gap for prev in boundaries) and (n_bars - b) >= 4:
            boundaries.append(b)
        if len(boundaries) >= 7:
            break
    boundaries.sort()

    # Fallback regular 16-bar segmentation for very uniform tracks
    if len(boundaries) == 1 and n_bars >= 24:
        boundaries = list(range(0, n_bars, 16))
        if n_bars - boundaries[-1] < 6 and len(boundaries) > 1:
            boundaries.pop()

    default_labels = ["Intro", "Section A", "Section B", "Section C", "Bridge", "Section D", "Outro"]
    sections: List[Dict[str, Any]] = []
    for i, b0 in enumerate(boundaries):
        b1 = boundaries[i + 1] if i + 1 < len(boundaries) else n_bars
        avg_en = float(np.mean(energies[b0:b1])) if b1 > b0 else 0.5
        if i == 0 and avg_en < 0.45:
            lbl = "Intro"
        elif i == len(boundaries) - 1 and len(boundaries) > 2 and avg_en < 0.55:
            lbl = "Outro"
        else:
            lbl = default_labels[min(i, len(default_labels) - 1)]
        sec_chords = [chords[k]["chord"] for k in range(b0, min(b1, b0 + 8))]
        sections.append({
            "bar": b0 + 1,
            "end_bar": b1,
            "start_sec": chords[b0]["start_sec"],
            "end_sec": chords[b1 - 1]["end_sec"],
            "label": lbl,
            "energy": round(avg_en, 3),
            "chords": sec_chords,
        })
    return sections


def analyze_audio_dsp(wav_path: Path) -> Dict[str, Any]:
    """
    Run full pure-DSP musical analysis on a local audio file:
    BPM, beat grid, meter (4/4, 3/4, 6/8), key signature, chord progression, and section boundaries.
    """
    import librosa

    y, sr = load_mono_audio(Path(wav_path), target_sr=22050)
    duration_sec = float(y.size / float(sr)) if y.size > 0 else 0.0
    if duration_sec < 0.5:
        return {
            "duration_sec": round(duration_sec, 3),
            "bpm": 100.0,
            "detected_bpm": 100,
            "meter": "4/4",
            "beats_per_bar": 4,
            "detected_key": "C",
            "key_root": 0,
            "key_mode": "major",
            "key_confidence": 0.0,
            "beat_times": [0.0],
            "chords": [],
            "sections": [],
            "chord_summary": "",
        }

    hop_length = 512
    # Harmonic/percussive separation improves both beat tracking (percussive) and chroma/key (harmonic)
    y_harm, y_perc = librosa.effects.hpss(y, margin=1.5)

    onset_env = librosa.onset.onset_strength(y=y_perc + 0.35 * y_harm, sr=sr, hop_length=hop_length)
    raw_tempo, beat_frames = librosa.beat.beat_track(
        onset_envelope=onset_env,
        sr=sr,
        hop_length=hop_length,
        trim=False,
    )
    if isinstance(raw_tempo, np.ndarray):
        raw_bpm = float(raw_tempo.flat[0]) if raw_tempo.size > 0 else 100.0
    else:
        raw_bpm = float(raw_tempo)

    bpm = _disambiguate_bpm(raw_bpm, onset_env, sr, hop_length)
    # Re-track beats anchored to the disambiguated BPM if tempo shifted by ~2x or ~0.5x
    if abs(bpm - raw_bpm) > 12.0:
        _, beat_frames = librosa.beat.beat_track(
            onset_envelope=onset_env,
            sr=sr,
            hop_length=hop_length,
            start_bpm=bpm,
            trim=False,
        )

    beat_times = librosa.frames_to_time(beat_frames, sr=sr, hop_length=hop_length)
    # Ensure a steady beat grid even if beat_track returned sparse beats
    beat_sec = 60.0 / max(40.0, bpm)
    if beat_times.size < 4:
        beat_times = np.arange(0.0, duration_sec, beat_sec, dtype=np.float32)

    meter, beats_per_bar = _estimate_meter(onset_env, beat_frames)

    chroma = librosa.feature.chroma_cqt(
        y=y_harm,
        sr=sr,
        hop_length=hop_length,
        bins_per_octave=36,
    )
    detected_key, key_root, key_mode, key_conf = _detect_key_from_chroma(chroma)

    chords = _extract_chords_by_bar(
        chroma=chroma,
        sr=sr,
        hop_length=hop_length,
        beat_times=beat_times,
        beats_per_bar=beats_per_bar,
        key_root=key_root,
        key_mode=key_mode,
    )

    rms = librosa.feature.rms(y=y, frame_length=2048, hop_length=hop_length)[0]
    sections = _detect_sections(chroma, rms, chords, sr, hop_length)

    # Compact chord progression summary (deduped consecutive repeats, first 16 changes)
    prog: List[str] = []
    for c in chords:
        ch = c["chord"]
        if not prog or prog[-1] != ch:
            prog.append(ch)
        if len(prog) >= 16:
            break

    return {
        "duration_sec": round(duration_sec, 3),
        "bpm": bpm,
        "detected_bpm": int(round(bpm)),
        "meter": meter,
        "beats_per_bar": beats_per_bar,
        "detected_key": detected_key,
        "key_root": key_root,
        "key_mode": key_mode,
        "key_confidence": key_conf,
        "beat_times": [round(float(t), 4) for t in beat_times.tolist()],
        "chords": chords,
        "sections": sections,
        "chord_summary": " - ".join(prog),
    }


def compute_accuracy_metrics(source_wav_path: Path, synth_wav_path: Path) -> Dict[str, float]:
    """
    Compare source audio against synthesized transcription audio using:
    - Chroma Cosine Similarity (pitch/harmony alignment, 0-100)
    - Onset Envelope Correlation (rhythmic/transient alignment, 0-100)
    - Overall Composite Accuracy Score (0-100)
    """
    import librosa

    sr = 22050
    hop = 512
    y_src, _ = load_mono_audio(Path(source_wav_path), target_sr=sr)
    y_syn, _ = load_mono_audio(Path(synth_wav_path), target_sr=sr)

    n = min(y_src.size, y_syn.size)
    if n < sr // 2:
        return {
            "chroma_similarity": 0.0,
            "onset_correlation": 0.0,
            "overall_score": 0.0,
        }

    y_src = y_src[:n]
    y_syn = y_syn[:n]

    # 1. Harmonic CQT chroma cosine similarity (frame-aligned, smoothed ~140ms)
    c_src = librosa.feature.chroma_cqt(y=y_src, sr=sr, hop_length=hop)
    c_syn = librosa.feature.chroma_cqt(y=y_syn, sr=sr, hop_length=hop)
    m = min(c_src.shape[1], c_syn.shape[1])
    c_src = gaussian_filter1d(c_src[:, :m], sigma=2.0, axis=1)
    c_syn = gaussian_filter1d(c_syn[:, :m], sigma=2.0, axis=1)

    num = np.sum(c_src * c_syn, axis=0)
    den = (np.linalg.norm(c_src, axis=0) * np.linalg.norm(c_syn, axis=0)) + 1e-8
    frame_cos = np.clip(num / den, 0.0, 1.0)
    # Weight active frames higher than near-silent frames
    energy_w = np.linalg.norm(c_src, axis=0) + 1e-4
    chroma_sim = float(np.sum(frame_cos * energy_w) / np.sum(energy_w)) * 100.0

    # 2. Smoothed onset envelope correlation (tolerant to +/- 70ms micro-timing)
    o_src = librosa.onset.onset_strength(y=y_src, sr=sr, hop_length=hop)
    o_syn = librosa.onset.onset_strength(y=y_syn, sr=sr, hop_length=hop)
    mo = min(o_src.size, o_syn.size)
    o_src = gaussian_filter1d(o_src[:mo].astype(np.float32), sigma=2.5)
    o_syn = gaussian_filter1d(o_syn[:mo].astype(np.float32), sigma=2.5)

    # Check small lag offset (-4..+4 frames = +/- 90ms) for slight decoder latency differences
    best_corr = 0.0
    o_src_z = o_src - float(np.mean(o_src))
    o_syn_z = o_syn - float(np.mean(o_syn))
    for lag in range(-4, 5):
        if lag < 0:
            a, b = o_src_z[:lag], o_syn_z[-lag:]
        elif lag > 0:
            a, b = o_src_z[lag:], o_syn_z[:-lag]
        else:
            a, b = o_src_z, o_syn_z
        denom = float(np.linalg.norm(a) * np.linalg.norm(b)) + 1e-8
        corr = float(np.dot(a, b)) / denom
        if corr > best_corr:
            best_corr = corr

    onset_pct = max(0.0, min(100.0, best_corr * 100.0))
    chroma_pct = max(0.0, min(100.0, chroma_sim))
    overall = 0.65 * chroma_pct + 0.35 * onset_pct

    return {
        "chroma_similarity": round(chroma_pct, 1),
        "onset_correlation": round(onset_pct, 1),
        "overall_score": round(overall, 1),
    }
