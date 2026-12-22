from __future__ import annotations

import concurrent.futures
import logging
import shutil
import threading
import time
import uuid
import zipfile
from datetime import datetime, timezone
from pathlib import Path
from typing import Dict, List, Optional, Tuple

import mido

from .abc_processor import (
    ABCValidationError,
    abc_to_midi,
    build_tempo_events,
    ensure_abc_min_duration,
    extract_abc_title,
    extract_notes_from_midi,
    parse_midi_tracks,
    repair_abc,
)
from .audio_dsp import compute_accuracy_metrics
from .config import JOBS_DIR, MASTERING_PRESETS, MAX_RENDER_WORKERS, SAMPLE_RATE
from .groove import apply_expressive_tempo, parse_abc_voice_meta, parse_groove_directive
from .midi_humanizer import compute_stem_cache_hash, humanize_track_to_midi, serialize_raw_track
from .mixer_master import mix_and_master
from .models import (
    AccuracyMetrics,
    JobCreateRequest,
    JobState,
    MasteringConfig,
    MidiJobCreateRequest,
    RemixRequest,
    TrackPatchRequest,
    TrackState,
)
from .sound_library import SoundLibrary
from .stem_renderer import render_stem

log = logging.getLogger("synth.job_manager")


def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()


class JobNotFoundError(Exception):
    pass


class JobManager:
    def __init__(self, sound_lib: SoundLibrary) -> None:
        self.sound_lib = sound_lib
        self._locks: Dict[str, threading.Lock] = {}
        self._global_lock = threading.Lock()

    def _job_lock(self, job_id: str) -> threading.Lock:
        with self._global_lock:
            if job_id not in self._locks:
                self._locks[job_id] = threading.Lock()
            return self._locks[job_id]

    def _job_dir(self, job_id: str) -> Path:
        safe = "".join(ch for ch in job_id if ch.isalnum() or ch in ("-", "_"))
        if not safe or safe != job_id:
            raise JobNotFoundError(f"Invalid job_id: {job_id}")
        return JOBS_DIR / safe

    def _save_state(self, job_dir: Path, state: JobState) -> None:
        tmp = job_dir / "state.json.tmp"
        tmp.write_text(state.model_dump_json(indent=2), encoding="utf-8")
        tmp.replace(job_dir / "state.json")

    def get_job(self, job_id: str) -> JobState:
        job_dir = self._job_dir(job_id)
        state_path = job_dir / "state.json"
        if not state_path.exists():
            raise JobNotFoundError(f"Job not found: {job_id}")
        return JobState.model_validate_json(state_path.read_text(encoding="utf-8"))

    def list_jobs(self, limit: int = 30) -> List[JobState]:
        cap = max(1, min(100, int(limit)))
        items: List[JobState] = []
        if not JOBS_DIR.exists():
            return items
        for child in JOBS_DIR.iterdir():
            if not child.is_dir():
                continue
            state_path = child / "state.json"
            if not state_path.is_file():
                continue
            try:
                st = JobState.model_validate_json(state_path.read_text(encoding="utf-8"))
                # Strip per-note arrays so session list payloads stay small & fast
                for tr in st.tracks:
                    tr.notes = []
                items.append(st)
            except Exception as exc:
                log.debug("Skipping unreadable job state %s: %s", state_path, exc)
        items.sort(key=lambda j: j.updated_at or j.created_at or "", reverse=True)
        return items[:cap]

    def get_master_wav_path(self, job_id: str) -> Path:
        job_dir = self._job_dir(job_id)
        wav = job_dir / "master.wav"
        if not wav.exists():
            raise JobNotFoundError(f"Master audio not found for job {job_id}")
        return wav

    def get_source_audio_path(self, job_id: str) -> Path:
        job_dir = self._job_dir(job_id)
        wav = job_dir / "reference_source.wav"
        if not wav.exists():
            raise JobNotFoundError(f"Source audio not found for job {job_id}")
        return wav

    def get_midi_path(self, job_id: str) -> Path:
        job_dir = self._job_dir(job_id)
        for name in ("humanized.mid", "source.mid"):
            p = job_dir / name
            if p.exists():
                return p
        raise JobNotFoundError(f"MIDI not found for job {job_id}")

    def get_stem_wav_path(self, job_id: str, track_id: int) -> Path:
        job_dir = self._job_dir(job_id)
        wav = job_dir / "stems" / f"track_{track_id}.wav"
        if not wav.exists():
            raise JobNotFoundError(f"Stem {track_id} not found for job {job_id}")
        return wav

    def _build_combined_humanized_midi(self, job_dir: Path, tracks: List[TrackState]) -> None:
        source_mid = mido.MidiFile(str(job_dir / "source.mid"))
        combined = mido.MidiFile(type=1, ticks_per_beat=source_mid.ticks_per_beat)
        if source_mid.tracks:
            combined.tracks.append(source_mid.tracks[0].copy())
        for t in tracks:
            stem_mid_path = job_dir / "stems" / f"track_{t.track_id}.mid"
            if stem_mid_path.exists():
                sm = mido.MidiFile(str(stem_mid_path))
                if len(sm.tracks) > 1:
                    combined.tracks.append(sm.tracks[1].copy())
        combined.save(str(job_dir / "humanized.mid"))

    def _render_all_stems(
        self,
        source_mid_path: Path,
        stems_dir: Path,
        tracks: List[TrackState],
        raw_tracks: List[mido.MidiTrack],
        source_tempos: List[Tuple[int, int]],
        seed: int,
    ) -> None:
        """Render stems concurrently up to MAX_RENDER_WORKERS (respects VPS=1 / Desktop=2+)."""
        def _render_one(idx: int) -> None:
            track = tracks[idx]
            raw_tr = raw_tracks[idx]
            sound_entry = self.sound_lib.get(track.sound_id)
            stem_mid_path = stems_dir / f"track_{track.track_id}.mid"
            stem_wav_path = stems_dir / f"track_{track.track_id}.wav"

            raw_bytes = serialize_raw_track(raw_tr)
            cache_hash = compute_stem_cache_hash(raw_bytes, track.sound_id, track.transpose, track.humanize, seed)
            humanize_track_to_midi(source_mid_path, raw_tr, track, sound_entry, seed, stem_mid_path)

            _, silent_warn = render_stem(stem_mid_path, stem_wav_path, sound_entry, cache_hash)
            track.silent_warning = silent_warn
            track.notes = extract_notes_from_midi(stem_mid_path, tempo_override=source_tempos)

        workers = max(1, min(MAX_RENDER_WORKERS, len(tracks)))
        if workers <= 1 or len(tracks) <= 1:
            for idx in range(len(tracks)):
                _render_one(idx)
        else:
            with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
                futs = [pool.submit(_render_one, idx) for idx in range(len(tracks))]
                for fut in futs:
                    fut.result()

    def create_job(self, req: JobCreateRequest) -> JobState:
        clean_abc, repairs = repair_abc(req.abc)
        groove = parse_groove_directive(clean_abc)
        voice_meta = parse_abc_voice_meta(clean_abc)
        title = (req.title or "").strip() or extract_abc_title(clean_abc, "Ambient ABC Session")
        preset = req.preset if req.preset in MASTERING_PRESETS else "jazz_club"

        job_id = f"abc_{datetime.now(timezone.utc).strftime('%Y%m%d_%H%M%S')}_{uuid.uuid4().hex[:6]}"
        job_dir = self._job_dir(job_id)
        stems_dir = job_dir / "stems"
        stems_dir.mkdir(parents=True, exist_ok=True)

        source_abc_path = job_dir / "source.abc"
        source_abc_path.write_text(clean_abc, encoding="utf-8")

        source_mid_path = job_dir / "source.mid"
        if req.min_duration_sec and req.min_duration_sec > 0:
            clean_abc, _, extended = ensure_abc_min_duration(clean_abc, req.min_duration_sec, source_mid_path)
            if extended:
                repairs.append(f"Extended musical form synchronously to meet minimum duration (>= {req.min_duration_sec:.0f}s)")
                source_abc_path.write_text(clean_abc, encoding="utf-8")
        else:
            abc_to_midi(clean_abc, source_mid_path)

        if req.expressive_tempo:
            apply_expressive_tempo(source_mid_path, req.seed, float(groove["rubato"]))

        tracks, raw_tracks, _ = parse_midi_tracks(
            source_mid_path,
            self.sound_lib,
            preserve_human_timing=False,
            voice_meta=voice_meta,
            groove=groove,
        )
        if not tracks:
            raise ABCValidationError("ABC rendered to MIDI with zero note tracks")

        source_mid = mido.MidiFile(str(source_mid_path))
        source_tempos = build_tempo_events(source_mid)

        self._render_all_stems(source_mid_path, stems_dir, tracks, raw_tracks, source_tempos, req.seed)
        self._build_combined_humanized_midi(job_dir, tracks)

        mastering = MasteringConfig(
            preset=preset,
            reverb_wet=req.reverb_wet,
            room_size=req.room_size,
            warmth_db=req.warmth_db,
        )
        master_wav_path = job_dir / "master.wav"
        dur_sec = mix_and_master(stems_dir, tracks, mastering, master_wav_path)

        now = _now_iso()
        ver = int(time.time() * 1000)
        state = JobState(
            job_id=job_id,
            title=title,
            abc=clean_abc,
            seed=req.seed,
            version=ver,
            duration_sec=dur_sec,
            sample_rate=SAMPLE_RATE,
            audio_url=f"/api/jobs/{job_id}/audio?v={ver}",
            source_mode="abc",
            midi_url=f"/api/jobs/{job_id}/midi",
            abc_repairs=repairs,
            mastering=mastering,
            tracks=tracks,
            created_at=now,
            updated_at=now,
        )
        self._save_state(job_dir, state)
        return state

    def create_job_from_midi(self, req: MidiJobCreateRequest) -> JobState:
        """
        Dual-output job creation from expressive transcribed MIDI + synchronized quantized ABC 2.1:
        - renders stems directly from expressive MIDI (preserving velocities, micro-timing, drums)
        - applies optional Gemini post-pass voice overrides (SFZ sound_id, name, gain, pan)
        - stores source audio for 3-way A/B auditioning and computes chroma/onset accuracy metrics
        """
        src_mid = Path(req.midi_path)
        if not src_mid.is_file():
            raise ValueError(f"MIDI file not found: {src_mid}")

        preset = req.preset if req.preset in MASTERING_PRESETS else "jazz_club"
        clean_abc = ""
        repairs: List[str] = []
        if (req.abc or "").strip():
            try:
                clean_abc, repairs = repair_abc(req.abc)
            except ABCValidationError:
                clean_abc = req.abc.strip()

        title = (req.title or "").strip() or (extract_abc_title(clean_abc, "Transcribed Session") if clean_abc else "Transcribed Session")

        job_id = f"mid_{datetime.now(timezone.utc).strftime('%Y%m%d_%H%M%S')}_{uuid.uuid4().hex[:6]}"
        job_dir = self._job_dir(job_id)
        stems_dir = job_dir / "stems"
        stems_dir.mkdir(parents=True, exist_ok=True)

        source_mid_path = job_dir / "source.mid"
        shutil.copy2(src_mid, source_mid_path)

        if clean_abc:
            (job_dir / "source.abc").write_text(clean_abc, encoding="utf-8")

        ref_source_wav: Optional[Path] = None
        if req.source_wav_path and Path(req.source_wav_path).is_file():
            ref_source_wav = job_dir / "reference_source.wav"
            shutil.copy2(Path(req.source_wav_path), ref_source_wav)

        tracks, raw_tracks, _ = parse_midi_tracks(source_mid_path, self.sound_lib, preserve_human_timing=True)
        if not tracks:
            raise ValueError("Transcribed MIDI contains zero note tracks")

        # Apply optional Gemini voice overrides (SFZ sound mapping, label, mix gain/pan)
        override_by_id = {ov.track_id: ov for ov in (req.voice_overrides or [])}
        for tr in tracks:
            ov = override_by_id.get(tr.track_id)
            if not ov:
                continue
            if ov.name and ov.name.strip():
                tr.name = ov.name.strip()
            if ov.sound_id and self.sound_lib.get(ov.sound_id) is not None:
                tr.sound_id = ov.sound_id
            if ov.gain_db is not None:
                tr.gain_db = max(-24.0, min(12.0, float(ov.gain_db)))
            if ov.pan is not None:
                tr.pan = max(-1.0, min(1.0, float(ov.pan)))
            if ov.transpose is not None and not tr.is_drum:
                tr.transpose = max(-24, min(24, int(ov.transpose)))

        source_mid = mido.MidiFile(str(source_mid_path))
        source_tempos = build_tempo_events(source_mid)

        self._render_all_stems(source_mid_path, stems_dir, tracks, raw_tracks, source_tempos, req.seed)
        self._build_combined_humanized_midi(job_dir, tracks)

        mastering = MasteringConfig(
            preset=preset,
            reverb_wet=req.reverb_wet,
            room_size=req.room_size,
            warmth_db=req.warmth_db,
        )
        master_wav_path = job_dir / "master.wav"
        dur_sec = mix_and_master(stems_dir, tracks, mastering, master_wav_path)

        # Compute objective chroma & onset alignment accuracy vs source audio
        accuracy: Optional[AccuracyMetrics] = None
        if ref_source_wav is not None and ref_source_wav.is_file():
            try:
                metrics = compute_accuracy_metrics(ref_source_wav, master_wav_path)
                accuracy = AccuracyMetrics(**metrics)
            except Exception as exc:
                log.warning("Accuracy scoring failed for %s: %s", job_id, exc)

        now = _now_iso()
        ver = int(time.time() * 1000)
        state = JobState(
            job_id=job_id,
            title=title,
            abc=clean_abc,
            seed=req.seed,
            version=ver,
            duration_sec=dur_sec,
            sample_rate=SAMPLE_RATE,
            audio_url=f"/api/jobs/{job_id}/audio?v={ver}",
            source_mode="midi",
            source_audio_url=f"/api/jobs/{job_id}/source-audio" if ref_source_wav else None,
            midi_url=f"/api/jobs/{job_id}/midi",
            accuracy=accuracy,
            abc_repairs=repairs,
            mastering=mastering,
            tracks=tracks,
            created_at=now,
            updated_at=now,
        )
        self._save_state(job_dir, state)
        return state

    def patch_track(self, job_id: str, track_id: int, patch: TrackPatchRequest) -> JobState:
        lock = self._job_lock(job_id)
        with lock:
            state = self.get_job(job_id)
            job_dir = self._job_dir(job_id)
            stems_dir = job_dir / "stems"

            target_idx = next((i for i, t in enumerate(state.tracks) if t.track_id == track_id), None)
            if target_idx is None:
                raise JobNotFoundError(f"Track {track_id} not found in job {job_id}")

            track = state.tracks[target_idx]
            needs_stem_render = False
            needs_remix = False

            if patch.sound_id is not None and patch.sound_id != track.sound_id:
                if self.sound_lib.get(patch.sound_id) is None:
                    raise ValueError(f"Unknown sound_id: {patch.sound_id}")
                track.sound_id = patch.sound_id
                needs_stem_render = True
            if patch.transpose is not None and patch.transpose != track.transpose:
                track.transpose = max(-36, min(36, int(patch.transpose)))
                needs_stem_render = True
            if patch.humanize is not None:
                merged_hum = track.humanize.model_copy(
                    update=patch.humanize.model_dump(exclude_unset=True)
                )
                if merged_hum != track.humanize:
                    track.humanize = merged_hum
                    needs_stem_render = True

            if patch.gain_db is not None:
                next_gain = max(-36.0, min(18.0, float(patch.gain_db)))
                if abs(next_gain - float(track.gain_db)) > 1e-6:
                    track.gain_db = next_gain
                    needs_remix = True
            if patch.pan is not None:
                next_pan = max(-1.0, min(1.0, float(patch.pan)))
                if abs(next_pan - float(track.pan)) > 1e-6:
                    track.pan = next_pan
                    needs_remix = True
            if patch.muted is not None:
                next_muted = bool(patch.muted)
                if next_muted != bool(track.muted):
                    track.muted = next_muted
                    needs_remix = True
            if patch.solo is not None:
                next_solo = bool(patch.solo)
                if next_solo != bool(track.solo):
                    track.solo = next_solo
                    needs_remix = True

            master_wav_path = job_dir / "master.wav"
            if not needs_stem_render and not needs_remix and master_wav_path.exists():
                return state

            if needs_stem_render:
                source_mid_path = job_dir / "source.mid"
                source_mid = mido.MidiFile(str(source_mid_path))
                source_tempos = build_tempo_events(source_mid)
                preserve_timing = state.source_mode == "midi"
                _, raw_tracks, _ = parse_midi_tracks(source_mid_path, self.sound_lib, preserve_human_timing=preserve_timing)
                if target_idx >= len(raw_tracks):
                    raise JobNotFoundError(f"Source MIDI track {track_id} missing")

                raw_tr = raw_tracks[target_idx]
                sound_entry = self.sound_lib.get(track.sound_id)
                stem_mid_path = stems_dir / f"track_{track.track_id}.mid"
                stem_wav_path = stems_dir / f"track_{track.track_id}.wav"

                raw_bytes = serialize_raw_track(raw_tr)
                cache_hash = compute_stem_cache_hash(raw_bytes, track.sound_id, track.transpose, track.humanize, state.seed)
                humanize_track_to_midi(source_mid_path, raw_tr, track, sound_entry, state.seed, stem_mid_path)
                _, silent_warn = render_stem(stem_mid_path, stem_wav_path, sound_entry, cache_hash)
                track.silent_warning = silent_warn
                track.notes = extract_notes_from_midi(stem_mid_path, tempo_override=source_tempos)
                self._build_combined_humanized_midi(job_dir, state.tracks)

            dur_sec = mix_and_master(stems_dir, state.tracks, state.mastering, job_dir / "master.wav")
            ver = int(time.time() * 1000)
            state.duration_sec = dur_sec
            state.version = ver
            state.audio_url = f"/api/jobs/{job_id}/audio?v={ver}"
            state.updated_at = _now_iso()
            self._save_state(job_dir, state)
            return state

    def remix_job(self, job_id: str, req: RemixRequest) -> JobState:
        lock = self._job_lock(job_id)
        with lock:
            state = self.get_job(job_id)
            job_dir = self._job_dir(job_id)
            stems_dir = job_dir / "stems"

            preset = req.preset if req.preset in MASTERING_PRESETS else state.mastering.preset
            next_mastering = MasteringConfig(
                preset=preset,
                reverb_wet=req.reverb_wet,
                room_size=req.room_size,
                warmth_db=req.warmth_db,
            )
            master_wav_path = job_dir / "master.wav"
            if next_mastering == state.mastering and master_wav_path.exists():
                return state
            state.mastering = next_mastering
            dur_sec = mix_and_master(stems_dir, state.tracks, state.mastering, master_wav_path)
            ver = int(time.time() * 1000)
            state.duration_sec = dur_sec
            state.version = ver
            state.audio_url = f"/api/jobs/{job_id}/audio?v={ver}"
            state.updated_at = _now_iso()
            self._save_state(job_dir, state)
            return state

    def build_export_zip(self, job_id: str) -> Path:
        state = self.get_job(job_id)
        job_dir = self._job_dir(job_id)
        zip_path = job_dir / f"{job_id}_export.zip"
        with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            master_wav = job_dir / "master.wav"
            if master_wav.exists():
                zf.write(master_wav, arcname="master.wav")
            source_abc = job_dir / "source.abc"
            if source_abc.exists():
                zf.write(source_abc, arcname="score.abc")
            source_mid = job_dir / "source.mid"
            if source_mid.exists():
                zf.write(source_mid, arcname="source.mid")
            hum_mid = job_dir / "humanized.mid"
            if hum_mid.exists():
                zf.write(hum_mid, arcname="humanized.mid")
            for t in state.tracks:
                stem = job_dir / "stems" / f"track_{t.track_id}.wav"
                if stem.exists():
                    safe_name = "".join(c if c.isalnum() or c in " -_" else "_" for c in t.name).strip() or f"track_{t.track_id}"
                    zf.write(stem, arcname=f"stems/{t.track_id + 1:02d}_{safe_name}.wav")
        return zip_path
