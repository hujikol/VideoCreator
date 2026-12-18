from __future__ import annotations

import hashlib
import json
import random
from pathlib import Path
from typing import Dict, List, Tuple

import mido

from .abc_processor import build_tempo_events
from .models import HumanizeConfig, SoundEntry, TrackState


def compute_stem_cache_hash(
    raw_midi_bytes: bytes,
    sound_id: str,
    transpose: int,
    humanize: HumanizeConfig,
    seed: int,
) -> str:
    h = hashlib.sha256()
    h.update(raw_midi_bytes)
    payload = {
        "sound_id": sound_id,
        "transpose": transpose,
        "humanize": humanize.model_dump(),
        "seed": seed,
    }
    h.update(json.dumps(payload, sort_keys=True).encode("utf-8"))
    return h.hexdigest()


def serialize_raw_track(raw_track: mido.MidiTrack) -> bytes:
    return repr([(msg.type, msg.dict()) for msg in raw_track]).encode("utf-8")


def _extract_tempo_track(source_mid: mido.MidiFile) -> mido.MidiTrack:
    tempo_tr = mido.MidiTrack()
    tempos = build_tempo_events(source_mid)
    last_tick = 0
    for abs_tick, tempo in tempos:
        delta = max(0, abs_tick - last_tick)
        tempo_tr.append(mido.MetaMessage("set_tempo", tempo=tempo, time=delta))
        last_tick = abs_tick
    # Also preserve time_signature / key_signature from Track 0 at tick 0
    if source_mid.tracks:
        for msg in source_mid.tracks[0]:
            if msg.type in ("time_signature", "key_signature"):
                tempo_tr.insert(0, msg.copy(time=0))
    tempo_tr.append(mido.MetaMessage("end_of_track", time=0))
    return tempo_tr


def humanize_track_to_midi(
    source_mid_path: Path,
    raw_track: mido.MidiTrack,
    track_state: TrackState,
    sound_entry: SoundEntry | None,
    seed: int,
    out_mid_path: Path,
) -> bytes:
    """
    Create an isolated MIDI Type 1 file (Track 0 tempo + Track 1 humanized single-instrument events)
    and return the canonical byte representation of the raw track for caching.
    """
    source_mid = mido.MidiFile(str(source_mid_path))
    tpb = source_mid.ticks_per_beat
    rng = random.Random(int(seed) + int(track_state.track_id) * 1009)

    engine = sound_entry.engine if sound_entry else "fluidsynth"
    selected_program = int(sound_entry.program) if (sound_entry and sound_entry.program is not None) else int(track_state.original_program)
    selected_program = max(0, min(127, selected_program))
    is_drum = track_state.is_drum or (sound_entry.is_drum if sound_entry else False)

    target_channel = 0
    if engine == "fluidsynth" and is_drum:
        target_channel = 9

    transpose = 0 if is_drum else int(track_state.transpose)
    hum = track_state.humanize

    # Convert track messages to absolute ticks
    tempos = build_tempo_events(source_mid)
    base_tempo = tempos[0][1] if tempos else 500000
    ticks_per_sec = (tpb * 1_000_000.0) / max(1, base_tempo)

    abs_events: List[Tuple[int, mido.Message]] = []
    cur_tick = 0
    for msg in raw_track:
        cur_tick += msg.time
        if msg.is_meta:
            if msg.type in ("track_name",):
                abs_events.append((cur_tick, msg.copy(time=0)))
            continue
        if msg.type == "program_change":
            continue  # Stripped for sfizz; re-injected cleanly at tick 0 for FluidSynth
        abs_events.append((cur_tick, msg.copy(time=0)))

    # Group note_on events by tick for chord rolling and pair note_on/note_off for CC11 swells
    note_ons_by_tick: Dict[int, List[int]] = {}
    for idx, (tk, msg) in enumerate(abs_events):
        if msg.type == "note_on" and msg.velocity > 0:
            note_ons_by_tick.setdefault(tk, []).append(idx)

    # Compute per-event tick shifts & velocity adjustments
    shifted_events: List[Tuple[int, int, mido.Message]] = []
    seq_order = 0

    # Track note_on ticks so sustained notes can receive CC11 swells
    active_on_ticks: Dict[int, List[int]] = {}
    sustained_spans: List[Tuple[int, int]] = []

    roll_ticks_step = int(round((hum.chord_roll_ms / 1000.0) * ticks_per_sec)) if (hum.enabled and hum.chord_roll_ms > 0 and not is_drum) else 0
    jitter_max_ticks = int(round((hum.timing_jitter_ms / 1000.0) * ticks_per_sec)) if (hum.enabled and hum.timing_jitter_ms > 0) else 0

    # Precompute chord roll order per tick (lowest pitch first)
    roll_offset_for_idx: Dict[int, int] = {}
    if roll_ticks_step > 0:
        for tk, indices in note_ons_by_tick.items():
            if len(indices) > 1:
                ordered = sorted(indices, key=lambda i: abs_events[i][1].note)
                for rank, ev_idx in enumerate(ordered):
                    roll_offset_for_idx[ev_idx] = rank * roll_ticks_step

    for idx, (tk, msg) in enumerate(abs_events):
        new_msg = msg.copy(time=0)
        if hasattr(new_msg, "channel"):
            new_msg.channel = target_channel

        new_tick = tk
        if new_msg.type in ("note_on", "note_off"):
            pitched = new_msg.note + transpose
            new_msg.note = max(0, min(127, pitched))

        if new_msg.type == "note_on" and new_msg.velocity > 0:
            if hum.enabled:
                jitter = rng.randint(-jitter_max_ticks, jitter_max_ticks) if jitter_max_ticks > 0 else 0
                roll = roll_offset_for_idx.get(idx, 0)
                new_tick = max(0, tk + jitter + roll)
                vel = int(round(new_msg.velocity * hum.velocity_scale + rng.uniform(-4.0, 4.0)))
                new_msg.velocity = max(12, min(127, vel))
            active_on_ticks.setdefault(new_msg.note, []).append(new_tick)
        elif new_msg.type == "note_off" or (new_msg.type == "note_on" and new_msg.velocity == 0):
            stack = active_on_ticks.get(new_msg.note)
            if stack:
                start_tk = stack.pop(0)
                if new_tick <= start_tk:
                    new_tick = start_tk + max(1, int(0.02 * ticks_per_sec))
                dur_sec = (new_tick - start_tk) / max(1.0, ticks_per_sec)
                if hum.enabled and hum.cc11_swells and not is_drum and dur_sec >= 0.6:
                    sustained_spans.append((start_tk, new_tick))

        shifted_events.append((new_tick, seq_order, new_msg))
        seq_order += 1

    # Inject smooth CC11 expression swells on sustained notes (70 -> 108 -> 82)
    if hum.enabled and hum.cc11_swells and not is_drum and sustained_spans:
        for start_tk, end_tk in sustained_spans:
            span = max(3, end_tk - start_tk)
            points = [
                (start_tk, 70),
                (start_tk + int(span * 0.25), 92),
                (start_tk + int(span * 0.55), 108),
                (start_tk + int(span * 0.85), 90),
                (end_tk, 82),
            ]
            for cc_tick, val in points:
                shifted_events.append(
                    (
                        max(0, cc_tick),
                        seq_order,
                        mido.Message("control_change", channel=target_channel, control=11, value=val, time=0),
                    )
                )
                seq_order += 1

    # Inject program_change at tick 0 ONLY for FluidSynth (never for sfizz_render)
    if engine == "fluidsynth":
        shifted_events.insert(
            0,
            (0, -1, mido.Message("program_change", channel=target_channel, program=selected_program, time=0)),
        )

    # Sort chronologically; ensure note_off precedes note_on at identical tick for same note
    def _sort_key(item: Tuple[int, int, mido.Message]) -> Tuple[int, int, int]:
        tk, order, m = item
        prio = 1
        if m.type == "program_change":
            prio = 0
        elif m.type == "note_off" or (m.type == "note_on" and m.velocity == 0):
            prio = 1
        elif m.type == "control_change":
            prio = 2
        elif m.type == "note_on":
            prio = 3
        return (tk, prio, order)

    shifted_events.sort(key=_sort_key)

    out_mid = mido.MidiFile(type=1, ticks_per_beat=tpb)
    out_mid.tracks.append(_extract_tempo_track(source_mid))

    inst_tr = mido.MidiTrack()
    last_tk = 0
    for tk, _, m in shifted_events:
        delta = max(0, tk - last_tk)
        inst_tr.append(m.copy(time=delta))
        last_tk = tk
    inst_tr.append(mido.MetaMessage("end_of_track", time=0))
    out_mid.tracks.append(inst_tr)

    out_mid_path.parent.mkdir(parents=True, exist_ok=True)
    out_mid.save(str(out_mid_path))

    return serialize_raw_track(raw_track)
