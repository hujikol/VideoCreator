from __future__ import annotations

import logging
import threading
import urllib.request
from pathlib import Path
from typing import Callable, Dict, List, Optional

from .config import (
    BASIC_PITCH_ONNX_FILENAME,
    BASIC_PITCH_ONNX_URLS,
    DEMUCS_CACHE_DIR,
    DEMUCS_MODEL,
    DEMUCS_PRECISION,
    MODELS_DIR,
    ONNX_DEVICE,
)

log = logging.getLogger("synth.model_manager")

_DL_LOCK = threading.Lock()
_BP_SESSION = None
_BP_SESSION_LOCK = threading.Lock()


def select_onnx_providers(device: str | None = None) -> List[str]:
    """Select best available ONNX Runtime execution providers cleanly."""
    mode = (device or ONNX_DEVICE or "auto").strip().lower()
    try:
        import onnxruntime as ort
        avail = ort.get_available_providers()
    except Exception:
        return ["CPUExecutionProvider"]

    if mode == "cpu":
        return ["CPUExecutionProvider"]

    selected: List[str] = []
    if mode in ("auto", "gpu", "cuda"):
        if "CUDAExecutionProvider" in avail:
            selected.append("CUDAExecutionProvider")
        elif "CoreMLExecutionProvider" in avail:
            selected.append("CoreMLExecutionProvider")
        elif mode == "gpu" and "DmlExecutionProvider" in avail:
            selected.append("DmlExecutionProvider")
    elif mode == "dml" and "DmlExecutionProvider" in avail:
        selected.append("DmlExecutionProvider")

    if "CPUExecutionProvider" in avail or not selected:
        selected.append("CPUExecutionProvider")
    return selected


def basic_pitch_model_path() -> Path:
    return MODELS_DIR / BASIC_PITCH_ONNX_FILENAME


def ensure_basic_pitch_model(
    on_progress: Optional[Callable[[str], None]] = None,
) -> Path:
    """Ensure Spotify Basic Pitch ICASSP 2022 ONNX model (~225 KB) is downloaded locally."""
    dest = basic_pitch_model_path()
    if dest.is_file() and dest.stat().st_size > 100_000:
        return dest

    with _DL_LOCK:
        if dest.is_file() and dest.stat().st_size > 100_000:
            return dest

        dest.parent.mkdir(parents=True, exist_ok=True)
        tmp = dest.with_suffix(".onnx.tmp")
        last_err: Optional[Exception] = None

        for url in BASIC_PITCH_ONNX_URLS:
            try:
                if on_progress:
                    on_progress("Downloading Basic Pitch ONNX model (~225 KB)...")
                log.info("Downloading Basic Pitch ONNX from %s", url)
                req = urllib.request.Request(
                    url,
                    headers={"User-Agent": "VideoCreator-ABCSynth/2.0"},
                )
                with urllib.request.urlopen(req, timeout=120) as resp:
                    with open(tmp, "wb") as f:
                        while True:
                            chunk = resp.read(262144)
                            if not chunk:
                                break
                            f.write(chunk)
                if tmp.stat().st_size > 100_000:
                    tmp.replace(dest)
                    log.info("Saved Basic Pitch ONNX (%d bytes) -> %s", dest.stat().st_size, dest)
                    return dest
                last_err = RuntimeError(f"Downloaded file too small ({tmp.stat().st_size} bytes)")
                tmp.unlink(missing_ok=True)
            except Exception as exc:
                last_err = exc
                log.warning("Basic Pitch download failed from %s: %s", url, exc)
                tmp.unlink(missing_ok=True)

        raise RuntimeError(f"Failed to download Basic Pitch ONNX model: {last_err}")


def get_basic_pitch_session(
    on_progress: Optional[Callable[[str], None]] = None,
):
    """Return a cached thread-safe onnxruntime.InferenceSession for Basic Pitch."""
    global _BP_SESSION
    with _BP_SESSION_LOCK:
        if _BP_SESSION is not None:
            return _BP_SESSION

        import onnxruntime as ort

        model_path = ensure_basic_pitch_model(on_progress=on_progress)
        providers = select_onnx_providers()
        sess_opts = ort.SessionOptions()
        sess_opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL

        try:
            _BP_SESSION = ort.InferenceSession(
                str(model_path),
                sess_options=sess_opts,
                providers=providers,
            )
        except Exception as exc:
            log.warning("Basic Pitch ONNX init failed with %s (%s), falling back to CPU", providers, exc)
            _BP_SESSION = ort.InferenceSession(
                str(model_path),
                sess_options=sess_opts,
                providers=["CPUExecutionProvider"],
            )
        return _BP_SESSION


def is_demucs_available() -> bool:
    try:
        import demucs_onnx  # noqa: F401
        return True
    except Exception:
        return False


def has_demucs_cached() -> bool:
    if not DEMUCS_CACHE_DIR.exists():
        return False
    return any(DEMUCS_CACHE_DIR.rglob("*.onnx"))


def ensure_demucs_prewarmed(on_progress: Optional[Callable[[str], None]] = None) -> bool:
    """Download/cache the configured demucs-onnx 4-stem model into studio/synth/models/demucs."""
    if not is_demucs_available():
        return False
    import demucs_onnx

    if on_progress and not has_demucs_cached():
        on_progress(f"Downloading {DEMUCS_MODEL} ONNX stem separator (~85 MB)...")

    providers = "cpu" if ONNX_DEVICE == "cpu" else "auto"
    demucs_onnx.prewarm(
        model=DEMUCS_MODEL,
        providers=providers,
        precision=DEMUCS_PRECISION,  # type: ignore[arg-type]
        cache_dir=str(DEMUCS_CACHE_DIR),
    )
    return True


def get_transcription_capabilities() -> Dict[str, object]:
    """Report ONNX Runtime / transcription readiness for /api/health."""
    ort_ok = False
    avail_providers: List[str] = []
    try:
        import onnxruntime as ort
        ort_ok = True
        avail_providers = list(ort.get_available_providers())
    except Exception:
        pass

    librosa_ok = False
    try:
        import librosa  # noqa: F401
        librosa_ok = True
    except Exception:
        pass

    bp_path = basic_pitch_model_path()
    return {
        "onnxruntime": ort_ok,
        "librosa": librosa_ok,
        "demucs_onnx": is_demucs_available(),
        "providers": avail_providers,
        "selected_providers": select_onnx_providers() if ort_ok else [],
        "basic_pitch_ready": bp_path.is_file() and bp_path.stat().st_size > 100_000,
        "demucs_ready": has_demucs_cached(),
        "demucs_model": DEMUCS_MODEL,
        "models_dir": str(MODELS_DIR),
    }
