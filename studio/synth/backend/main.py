from __future__ import annotations

import logging
import platform
from pathlib import Path
from typing import Any, Dict, List

from fastapi import FastAPI, HTTPException
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import FileResponse, JSONResponse, Response

from .abc_processor import ABCValidationError
from .audio_dsp import analyze_audio_dsp, decode_audio_to_wav
from .audio_transcriber import transcribe_audio_file
from .config import (
    MASTERING_PRESETS,
    MAX_RENDER_WORKERS,
    SAMPLE_RATE,
    SAMPLES_DIR,
    SYNTH_PUBLIC_BASE_URL,
    TRANSCRIBE_CACHE_DIR,
    resolve_binary,
)
from .job_manager import JobManager, JobNotFoundError
from .model_manager import get_transcription_capabilities
from .models import (
    BinaryStatus,
    DSPAnalyzeRequest,
    HealthResponse,
    JobCreateRequest,
    JobState,
    MidiJobCreateRequest,
    RemixRequest,
    SoundEntry,
    SynthesizeRequest,
    TrackPatchRequest,
    TranscribeAudioRequest,
)
from .sound_library import SoundLibrary
from .stem_renderer import StemRenderError

log = logging.getLogger("synth.api")

app = FastAPI(title="Local ABC Ambient Synthesizer Studio", version="2.0.0")
app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_methods=["*"],
    allow_headers=["*"],
)

sound_lib = SoundLibrary()
job_mgr = JobManager(sound_lib)


@app.get("/api/health", response_model=HealthResponse)
def get_health() -> HealthResponse:
    abc2midi_path = resolve_binary("abc2midi", "ABC2MIDI_BIN")
    sfizz_path = resolve_binary("sfizz_render", "SFIZZ_RENDER_BIN")
    fluidsynth_path = resolve_binary("fluidsynth", "FLUIDSYNTH_BIN")
    counts = sound_lib.counts()
    return HealthResponse(
        ok=bool(abc2midi_path and (sfizz_path or fluidsynth_path)),
        os=platform.system(),
        sample_rate=SAMPLE_RATE,
        max_render_workers=MAX_RENDER_WORKERS,
        binaries=BinaryStatus(
            abc2midi=bool(abc2midi_path),
            sfizz_render=bool(sfizz_path),
            fluidsynth=bool(fluidsynth_path),
            abc2midi_path=abc2midi_path,
            sfizz_render_path=sfizz_path,
            fluidsynth_path=fluidsynth_path,
        ),
        sfz_count=counts["sfz_count"],
        soundfont_count=counts["soundfont_count"],
        total_sounds=counts["total_sounds"],
        presets=MASTERING_PRESETS,
        transcription=get_transcription_capabilities(),
    )


@app.get("/api/sounds")
def list_sounds() -> Dict[str, Any]:
    sounds: List[SoundEntry] = sound_lib.list_all()
    return {
        "counts": sound_lib.counts(),
        "sounds": [s.model_dump() for s in sounds],
    }


@app.post("/api/sounds/rescan")
def rescan_sounds() -> Dict[str, Any]:
    counts = sound_lib.rescan()
    sounds: List[SoundEntry] = sound_lib.list_all()
    return {
        "ok": True,
        "counts": counts,
        "sounds": [s.model_dump() for s in sounds],
    }


@app.get("/api/samples")
def list_samples() -> Dict[str, Any]:
    items = []
    if SAMPLES_DIR.exists():
        for p in sorted(SAMPLES_DIR.glob("*.abc")):
            items.append(
                {
                    "id": p.stem,
                    "filename": p.name,
                    "name": p.stem.replace("_", " ").title(),
                    "abc": p.read_text(encoding="utf-8"),
                }
            )
    return {"samples": items}


@app.post("/api/dsp/analyze")
def dsp_analyze_audio(req: DSPAnalyzeRequest) -> Dict[str, Any]:
    """Fast pure-DSP BPM, meter, key, chord progression & section analysis for any audio/video file."""
    src = Path(req.audio_path)
    if not src.is_file():
        raise HTTPException(status_code=404, detail=f"Audio file not found: {src}")
    try:
        if req.start_sec > 0 or req.duration_sec > 0 or src.suffix.lower() != ".wav":
            tmp_wav = TRANSCRIBE_CACHE_DIR / "_dsp_tmp.wav"
            decode_audio_to_wav(src, tmp_wav, start_sec=req.start_sec, duration_sec=req.duration_sec, target_sr=22050)
            target = tmp_wav
        else:
            target = src
        return {"ok": True, **analyze_audio_dsp(target)}
    except Exception as exc:
        raise HTTPException(status_code=500, detail=f"DSP analysis failed: {exc}") from exc


@app.post("/api/transcribe")
def transcribe_audio(req: TranscribeAudioRequest) -> Dict[str, Any]:
    """Run ONNX-first hybrid ML + DSP audio-to-MIDI & ABC 2.1 transcription with multi-stage disk cache."""
    src = Path(req.audio_path)
    if not src.is_file():
        raise HTTPException(status_code=404, detail=f"Audio file not found: {src}")
    try:
        res = transcribe_audio_file(
            src,
            mode=req.mode,
            start_sec=req.start_sec,
            duration_sec=req.duration_sec,
            title=req.title or "",
            force_recompute=req.force_recompute,
        )
        return {"ok": True, **res}
    except Exception as exc:
        raise HTTPException(status_code=500, detail=f"Audio transcription failed: {exc}") from exc


@app.post("/api/jobs", response_model=JobState)
def create_job(req: JobCreateRequest) -> JobState | JSONResponse:
    try:
        return job_mgr.create_job(req)
    except ABCValidationError as exc:
        return JSONResponse(
            status_code=422,
            content={"error": exc.error, "stdout": exc.stdout, "stderr": exc.stderr},
        )
    except StemRenderError as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    except Exception as exc:
        log.exception("Unhandled error in create_job")
        raise HTTPException(status_code=500, detail=f"Job creation failed: {type(exc).__name__}: {exc}") from exc


@app.post("/api/jobs/from-midi", response_model=JobState)
def create_job_from_midi(req: MidiJobCreateRequest) -> JobState:
    try:
        return job_mgr.create_job_from_midi(req)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except StemRenderError as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    except Exception as exc:
        log.exception("Unhandled error in create_job_from_midi")
        raise HTTPException(status_code=500, detail=f"MIDI job render failed: {type(exc).__name__}: {exc}") from exc


@app.get("/api/jobs")
def list_jobs(limit: int = 30) -> Dict[str, Any]:
    return {"jobs": [j.model_dump() for j in job_mgr.list_jobs(limit=limit)]}


@app.get("/api/jobs/{job_id}", response_model=JobState)
def get_job(job_id: str) -> JobState:
    try:
        return job_mgr.get_job(job_id)
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.patch("/api/jobs/{job_id}/tracks/{track_id}", response_model=JobState)
def patch_track(job_id: str, track_id: int, patch: TrackPatchRequest) -> JobState:
    try:
        return job_mgr.patch_track(job_id, track_id, patch)
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except StemRenderError as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    except Exception as exc:
        log.exception("Unhandled error in patch_track")
        raise HTTPException(status_code=500, detail=f"Track patch failed: {type(exc).__name__}: {exc}") from exc


@app.post("/api/jobs/{job_id}/remix", response_model=JobState)
def remix_job(job_id: str, req: RemixRequest) -> JobState:
    try:
        return job_mgr.remix_job(job_id, req)
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        log.exception("Unhandled error in remix_job")
        raise HTTPException(status_code=500, detail=f"Remix failed: {type(exc).__name__}: {exc}") from exc


@app.get("/api/jobs/{job_id}/audio")
def get_job_audio(job_id: str) -> FileResponse:
    try:
        wav_path = job_mgr.get_master_wav_path(job_id)
        return FileResponse(path=str(wav_path), media_type="audio/wav", filename=f"{job_id}.wav")
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/jobs/{job_id}/source-audio")
def get_job_source_audio(job_id: str) -> FileResponse:
    try:
        wav_path = job_mgr.get_source_audio_path(job_id)
        return FileResponse(path=str(wav_path), media_type="audio/wav", filename=f"{job_id}_source.wav")
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/jobs/{job_id}/midi")
def get_job_midi(job_id: str) -> FileResponse:
    try:
        mid_path = job_mgr.get_midi_path(job_id)
        return FileResponse(path=str(mid_path), media_type="audio/midi", filename=f"{job_id}.mid")
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/jobs/{job_id}/stems/{track_id}/audio")
def get_stem_audio(job_id: str, track_id: int) -> FileResponse:
    try:
        wav_path = job_mgr.get_stem_wav_path(job_id, track_id)
        return FileResponse(path=str(wav_path), media_type="audio/wav", filename=f"{job_id}_track_{track_id}.wav")
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/jobs/{job_id}/export.zip")
def export_job_zip(job_id: str) -> FileResponse:
    try:
        zip_path = job_mgr.build_export_zip(job_id)
        return FileResponse(path=str(zip_path), media_type="application/zip", filename=f"{job_id}.zip")
    except JobNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.post("/synthesize")
def synthesize_wav(req: SynthesizeRequest) -> Response:
    """Drop-in agy connector compatibility endpoint returning raw 48 kHz stereo WAV bytes."""
    try:
        job = job_mgr.create_job(JobCreateRequest(abc=req.abc, preset=req.preset, title=req.title, seed=req.seed))
    except ABCValidationError as exc:
        return JSONResponse(
            status_code=422,
            content={"error": exc.error, "stdout": exc.stdout, "stderr": exc.stderr},
        )
    except StemRenderError as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    except Exception as exc:
        log.exception("Unhandled error in synthesize_wav")
        raise HTTPException(status_code=500, detail=f"Synthesis failed: {type(exc).__name__}: {exc}") from exc

    wav_path = job_mgr.get_master_wav_path(job.job_id)
    wav_bytes = wav_path.read_bytes()
    return Response(
        content=wav_bytes,
        media_type="audio/wav",
        headers={
            "X-Job-Id": job.job_id,
            "X-Studio-Url": f"{SYNTH_PUBLIC_BASE_URL}/?job={job.job_id}",
        },
    )
