from __future__ import annotations

import os
import platform
import shutil
from pathlib import Path
from typing import Dict, Optional

from dotenv import load_dotenv

BASE_DIR = Path(__file__).resolve().parent.parent
WORKSPACE_ROOT = BASE_DIR.parent.parent

# Load studio root .env first (without overriding explicit OS env), then local .env if present
if (WORKSPACE_ROOT / ".env").exists():
    load_dotenv(WORKSPACE_ROOT / ".env", override=False)
if (BASE_DIR / ".env").exists():
    load_dotenv(BASE_DIR / ".env", override=True)

BIN_DIR = BASE_DIR / "bin"
SOUNDS_DIR = BASE_DIR / "sounds"
SFZ_DIR = SOUNDS_DIR / "sfz"
SOUNDFONTS_DIR = SOUNDS_DIR / "soundfonts"
JOBS_DIR = BASE_DIR / "jobs"
SAMPLES_DIR = BASE_DIR / "samples"
MODELS_DIR = BASE_DIR / "models"
DEMUCS_CACHE_DIR = MODELS_DIR / "demucs"

# Content-addressed multi-stage transcription cache under workspace outputs/_cache/transcribe
_default_cache_dir = (WORKSPACE_ROOT / "outputs" / "_cache" / "transcribe") if (WORKSPACE_ROOT / "outputs").exists() else (BASE_DIR / "cache" / "transcribe")
TRANSCRIBE_CACHE_DIR = Path(os.getenv("TRANSCRIBE_CACHE_DIR", str(_default_cache_dir)))

for _d in (BIN_DIR, SOUNDS_DIR, SFZ_DIR, SOUNDFONTS_DIR, JOBS_DIR, SAMPLES_DIR, MODELS_DIR, DEMUCS_CACHE_DIR, TRANSCRIBE_CACHE_DIR):
    _d.mkdir(parents=True, exist_ok=True)

SAMPLE_RATE = 48000
TRAILING_PAD_SEC = 2.5
SILENT_PEAK_THRESHOLD = 1e-5
MAX_RENDER_WORKERS = max(1, int(os.getenv("MAX_RENDER_WORKERS", "1") or "1"))
MAX_TRANSCRIBE_DURATION_SEC = float(os.getenv("MAX_TRANSCRIBE_DURATION_SEC", "360") or "360")
ONNX_DEVICE = (os.getenv("ONNX_DEVICE", "auto") or "auto").strip().lower()
DEMUCS_MODEL = (os.getenv("DEMUCS_MODEL", "htdemucs") or "htdemucs").strip()
DEMUCS_PRECISION = (os.getenv("DEMUCS_PRECISION", "fp16weights") or "fp16weights").strip()
BASIC_PITCH_ONNX_FILENAME = "basic_pitch_nmp.onnx"
BASIC_PITCH_ONNX_URLS = [
    "https://raw.githubusercontent.com/spotify/basic-pitch/main/basic_pitch/saved_models/icassp_2022/nmp.onnx",
    "https://huggingface.co/AEmotionStudio/basic-pitch-onnx-models/resolve/main/nmp.onnx",
]
SYNTH_PORT = int(os.getenv("ABC_SYNTH_PORT", "8765") or "8765")
SYNTH_PUBLIC_BASE_URL = os.getenv("ABC_SYNTH_URL", f"http://127.0.0.1:{SYNTH_PORT}").rstrip("/")

TRACK_COLORS = [
    "#60a5fa",
    "#34d399",
    "#f59e0b",
    "#a78bfa",
    "#f472b6",
    "#2dd4bf",
    "#fb7185",
    "#fbbf24",
]

MASTERING_PRESETS: Dict[str, dict] = {
    "jazz_club": {
        "label": "Jazz Club",
        "description": "Warm intimate jazz club: 34 Hz HPF, low warmth, 5.8 kHz tape roll-off, glue comp, medium room reverb.",
        "hpf_hz": 34.0,
        "low_shelf_hz": 115.0,
        "low_shelf_db": 2.0,
        "high_shelf_hz": 5800.0,
        "warmth_db": -3.0,
        "lowpass_hz": 0.0,
        "comp_threshold_db": -18.0,
        "comp_ratio": 2.2,
        "room_size": 0.52,
        "damping": 0.70,
        "reverb_wet": 0.26,
        "drive_db": 0.0,
    },
    "cinematic_hall": {
        "label": "Cinematic Hall",
        "description": "Lush orchestral hall: wide ambient reverb tail, gentle air smoothing, balanced dynamics.",
        "hpf_hz": 30.0,
        "low_shelf_hz": 100.0,
        "low_shelf_db": 1.0,
        "high_shelf_hz": 7000.0,
        "warmth_db": -1.8,
        "lowpass_hz": 0.0,
        "comp_threshold_db": -20.0,
        "comp_ratio": 1.8,
        "room_size": 0.80,
        "damping": 0.58,
        "reverb_wet": 0.35,
        "drive_db": 0.0,
    },
    "intimate_room": {
        "label": "Intimate Room",
        "description": "Close chamber / acoustic trio: tight warm room ambience and natural transients.",
        "hpf_hz": 35.0,
        "low_shelf_hz": 110.0,
        "low_shelf_db": 1.0,
        "high_shelf_hz": 5200.0,
        "warmth_db": -2.8,
        "lowpass_hz": 0.0,
        "comp_threshold_db": -22.0,
        "comp_ratio": 1.6,
        "room_size": 0.35,
        "damping": 0.78,
        "reverb_wet": 0.18,
        "drive_db": 0.0,
    },
    "lofi_tape": {
        "label": "Lo-Fi Tape",
        "description": "Vintage cassette/tape saturation with 4.2 kHz dark low-pass and dusty room tone.",
        "hpf_hz": 60.0,
        "low_shelf_hz": 120.0,
        "low_shelf_db": 1.5,
        "high_shelf_hz": 4500.0,
        "warmth_db": -3.5,
        "lowpass_hz": 4200.0,
        "comp_threshold_db": -16.0,
        "comp_ratio": 2.4,
        "room_size": 0.45,
        "damping": 0.80,
        "reverb_wet": 0.22,
        "drive_db": 3.5,
    },
    "dry": {
        "label": "Dry (Limiter Only)",
        "description": "Transparent dry master bus with -1.0 dBFS safety limiter only.",
        "hpf_hz": 20.0,
        "low_shelf_hz": 100.0,
        "low_shelf_db": 0.0,
        "high_shelf_hz": 8000.0,
        "warmth_db": 0.0,
        "lowpass_hz": 0.0,
        "comp_threshold_db": -10.0,
        "comp_ratio": 1.0,
        "room_size": 0.2,
        "damping": 0.7,
        "reverb_wet": 0.0,
        "drive_db": 0.0,
    },
}


def resolve_binary(name: str, env_var: Optional[str] = None) -> Optional[str]:
    """Resolve an external CLI binary: explicit env -> ./bin/ -> system PATH."""
    if env_var:
        override = (os.getenv(env_var) or "").strip()
        if override and Path(override).is_file():
            return str(Path(override).resolve())

    is_win = platform.system().lower().startswith("win")
    candidates = [BIN_DIR / f"{name}.exe", BIN_DIR / name] if is_win else [BIN_DIR / name, BIN_DIR / f"{name}.exe"]
    for cand in candidates:
        if cand.is_file():
            return str(cand.resolve())

    found = shutil.which(name)
    if found:
        return str(Path(found).resolve())
    return None


def build_subprocess_env() -> dict[str, str]:
    """Ensure ./bin is at the front of PATH so Windows finds FluidSynth/sfizz DLLs."""
    env = os.environ.copy()
    bin_str = str(BIN_DIR.resolve())
    cur_path = env.get("PATH", "")
    sep = ";" if platform.system().lower().startswith("win") else ":"
    parts = [p for p in cur_path.split(sep) if p]
    if bin_str not in parts:
        env["PATH"] = f"{bin_str}{sep}{cur_path}" if cur_path else bin_str
    return env
