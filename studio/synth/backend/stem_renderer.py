from __future__ import annotations

import subprocess
import threading
from pathlib import Path

import mido
import numpy as np
import soundfile as sf

from .config import (
    BASE_DIR,
    MAX_RENDER_WORKERS,
    SAMPLE_RATE,
    SILENT_PEAK_THRESHOLD,
    build_subprocess_env,
    resolve_binary,
)
from .models import SoundEntry

_RENDER_SEMAPHORE = threading.Semaphore(MAX_RENDER_WORKERS)


class StemRenderError(Exception):
    pass


def _midi_duration_sec(mid_path: Path) -> float:
    try:
        return float(mido.MidiFile(str(mid_path)).length)
    except Exception:
        return 0.0


def _ensure_stereo_48k_float32(wav_path: Path) -> float:
    data, sr = sf.read(str(wav_path), dtype="float32", always_2d=True)
    if data.shape[1] == 1:
        data = np.repeat(data, 2, axis=1)
    elif data.shape[1] > 2:
        data = data[:, :2]

    # Simple linear resample fallback if external tool output differs from 48 kHz
    if sr != SAMPLE_RATE and data.shape[0] > 1:
        new_len = max(1, int(round(data.shape[0] * (SAMPLE_RATE / float(sr)))))
        x_old = np.linspace(0.0, 1.0, num=data.shape[0], endpoint=False)
        x_new = np.linspace(0.0, 1.0, num=new_len, endpoint=False)
        resampled = np.column_stack([
            np.interp(x_new, x_old, data[:, 0]),
            np.interp(x_new, x_old, data[:, 1]),
        ]).astype(np.float32)
        data = resampled

    data = np.nan_to_num(data, nan=0.0, posinf=0.0, neginf=0.0).astype(np.float32)
    peak = float(np.max(np.abs(data))) if data.size > 0 else 0.0
    sf.write(str(wav_path), data, SAMPLE_RATE, format="WAV", subtype="FLOAT")
    return peak


def render_stem(
    stem_mid_path: Path,
    stem_wav_path: Path,
    sound_entry: SoundEntry | None,
    cache_hash: str,
) -> tuple[bool, bool]:
    """
    Render one isolated humanized MIDI stem to 48 kHz stereo float32 WAV.
    Returns (was_cached, silent_warning).
    """
    hash_path = stem_wav_path.with_suffix(".hash")
    if stem_wav_path.exists() and hash_path.exists():
        if hash_path.read_text(encoding="utf-8").strip() == cache_hash:
            try:
                info = sf.info(str(stem_wav_path))
                if info.frames > 0:
                    data, _ = sf.read(str(stem_wav_path), dtype="float32", always_2d=True)
                    peak = float(np.max(np.abs(data))) if data.size > 0 else 0.0
                    return True, (peak < SILENT_PEAK_THRESHOLD)
            except Exception:
                pass

    if sound_entry is None:
        raise StemRenderError("No valid SFZ or SoundFont available for rendering")

    stem_wav_path.parent.mkdir(parents=True, exist_ok=True)
    env = build_subprocess_env()
    midi_dur = _midi_duration_sec(stem_mid_path)

    with _RENDER_SEMAPHORE:
        if sound_entry.engine == "sfizz":
            sfizz_exe = resolve_binary("sfizz_render", "SFIZZ_RENDER_BIN")
            if not sfizz_exe:
                raise StemRenderError("sfizz_render binary not found in ./bin or PATH")
            if not sound_entry.path:
                raise StemRenderError(f"Missing SFZ path for sound {sound_entry.id}")
            sfz_abs = (BASE_DIR / sound_entry.path).resolve()
            if not sfz_abs.is_file():
                raise StemRenderError(f"SFZ file not found: {sfz_abs}")

            sfizz_timeout = min(900, max(300, int(midi_dur * 2.5) + 120))
            cmd = [
                sfizz_exe,
                "--sfz", str(sfz_abs),
                "--midi", str(stem_mid_path.resolve()),
                "--wav", str(stem_wav_path.resolve()),
                "--samplerate", str(SAMPLE_RATE),
                "--quality", "4",
                "--polyphony", "128",
                "--use-eot",
            ]
            # CRITICAL: run in SFZ parent dir so relative ../Samples/*.flac paths resolve on Windows
            try:
                proc = subprocess.run(
                    cmd,
                    cwd=str(sfz_abs.parent),
                    env=env,
                    capture_output=True,
                    text=True,
                    timeout=sfizz_timeout,
                )
            except subprocess.TimeoutExpired as exc:
                stem_wav_path.unlink(missing_ok=True)
                raise StemRenderError(
                    f"sfizz_render timed out after {sfizz_timeout}s rendering {sound_entry.name}"
                ) from exc
            if proc.returncode != 0 or not stem_wav_path.exists():
                stem_wav_path.unlink(missing_ok=True)
                raise StemRenderError(
                    f"sfizz_render failed (exit {proc.returncode}): {(proc.stderr or proc.stdout).strip()}"
                )
        else:
            fluidsynth_exe = resolve_binary("fluidsynth", "FLUIDSYNTH_BIN")
            if not fluidsynth_exe:
                raise StemRenderError("fluidsynth binary not found in ./bin or PATH")
            if not sound_entry.soundfont:
                raise StemRenderError(f"Missing SoundFont path for sound {sound_entry.id}")
            sf_abs = (BASE_DIR / sound_entry.soundfont).resolve()
            if not sf_abs.is_file():
                raise StemRenderError(f"SoundFont file not found: {sf_abs}")

            fluid_timeout = min(600, max(180, int(midi_dur * 1.5) + 90))
            cmd = [
                fluidsynth_exe,
                "-ni",
                "-R", "0",
                "-C", "0",
                "-g", "0.75",
                "-r", str(SAMPLE_RATE),
                "-T", "wav",
                "-F", str(stem_wav_path.resolve()),
                str(sf_abs),
                str(stem_mid_path.resolve()),
            ]
            try:
                proc = subprocess.run(
                    cmd,
                    cwd=str(stem_wav_path.parent),
                    env=env,
                    capture_output=True,
                    text=True,
                    timeout=fluid_timeout,
                )
            except subprocess.TimeoutExpired as exc:
                stem_wav_path.unlink(missing_ok=True)
                raise StemRenderError(
                    f"fluidsynth timed out after {fluid_timeout}s rendering {sound_entry.name}"
                ) from exc
            if proc.returncode != 0 or not stem_wav_path.exists():
                stem_wav_path.unlink(missing_ok=True)
                raise StemRenderError(
                    f"fluidsynth failed (exit {proc.returncode}): {(proc.stderr or proc.stdout).strip()}"
                )

    peak = _ensure_stereo_48k_float32(stem_wav_path)
    hash_path.write_text(cache_hash, encoding="utf-8")
    return False, (peak < SILENT_PEAK_THRESHOLD)
