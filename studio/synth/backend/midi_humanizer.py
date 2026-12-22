from __future__ import annotations

from dataclasses import dataclass
import hashlib
import json
import random
from pathlib import Path
from typing import Dict, List, Tuple

import mido

from .abc_processor import build_tempo_events
from .config import TRAILING_PAD_SEC
from .groove import compute_grid_ticks, get_time_signature
from .models import HumanizeConfig, SoundEntry, TrackState

# Drum ghost-note remapping: invisible spare pitches -> real GM drum notes at low velocity.
_DRUM_GHOST_MAP: Dict[int, Tuple[int, int, int]] = {
    20: (36, 28, 44),  # c -> feathered kick
    21: (38, 16, 34),  # d -> ghost snare
    22: (42, 24, 40),  # f -> soft closed hat
    23: (51, 30, 46),  # g -> soft ride tap
}

_RIDE_AND_HAT_NOTES = {42, 44, 46, 51}


@dataclass
class _Note:
    orig_start: int
    orig_end: int
    start: int
    end: int
    pitch: int
    vel: int
    channel: int
    is_ghost: bool = False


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


def _cluster_notes(notes: List[_Note], stagger_tol_ticks: int) -> List[List[_Note]]:
    """Group notes with simultaneous or abc2midi-staggered onsets into chord/onset clusters."""
    if not notes:
        return []
    ordered = sorted(notes, key=lambda n: (n.orig_start, n.pitch))
    clusters: List[List[_Note]] = [[ordered[0]]]
    for n in ordered[1:]:
        if (n.orig_start - clusters[-1][-1].orig_start) <= stagger_tol_ticks:
            clusters[-1].append(n)
        else:
            clusters.append([n])
    return clusters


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
    tpb = max(1, int(source_mid.ticks_per_beat))
    rng = random.Random(int(seed) + int(track_state.track_id) * 1009)

    engine = sound_entry.engine if sound_entry else "fluidsynth"
    selected_program = int(sound_entry.program) if (sound_entry and sound_entry.program is not None) else int(track_state.original_program)
    selected_program = max(0, min(127, selected_program))
    is_drum = track_state.is_drum or (sound_entry.is_drum if sound_entry else False)

    target_channel = 9 if (engine == "fluidsynth" and is_drum) else 0
    transpose = 0 if is_drum else int(track_state.transpose)
    hum = track_state.humanize

    # 3. Grid parameters
    num, den = get_time_signature(source_mid)
    beat_ticks, bar_ticks = compute_grid_ticks(tpb, num, den)
    tempos = build_tempo_events(source_mid)
    base_tempo = tempos[0][1] if tempos else 500000
    ticks_per_sec = (tpb * 1_000_000.0) / max(1, base_tempo)
    min_dur_ticks = max(1, int(round(0.02 * ticks_per_sec)))

    # 1. Collect paired notes + passthrough events
    notes: List[_Note] = []
    passthrough: List[Tuple[int, mido.Message]] = []
    active: Dict[Tuple[int, int], List[Tuple[int, int]]] = {}

    cur_tick = 0
    for msg in raw_track:
        cur_tick += msg.time
        if msg.is_meta:
            if msg.type == "track_name":
                passthrough.append((cur_tick, msg.copy(time=0)))
            continue
        if msg.type == "program_change":
            continue  # Stripped for sfizz; re-injected cleanly at tick 0 for FluidSynth

        if msg.type == "note_on" and msg.velocity > 0:
            active.setdefault((msg.channel, msg.note), []).append((cur_tick, int(msg.velocity)))
        elif msg.type == "note_off" or (msg.type == "note_on" and msg.velocity == 0):
            stack = active.get((msg.channel, msg.note))
            if stack:
                st_tk, vel = stack.pop(0)
                end_tk = max(st_tk + min_dur_ticks, cur_tick)
                pitch = msg.note if is_drum else max(0, min(127, msg.note + transpose))
                notes.append(
                    _Note(
                        orig_start=st_tk,
                        orig_end=end_tk,
                        start=st_tk,
                        end=end_tk,
                        pitch=pitch,
                        vel=vel,
                        channel=target_channel,
                    )
                )
        else:
            cp = msg.copy(time=0)
            if hasattr(cp, "channel"):
                cp.channel = target_channel
            passthrough.append((cur_tick, cp))

    for (_, raw_pitch), stack in active.items():
        pitch = raw_pitch if is_drum else max(0, min(127, raw_pitch + transpose))
        for st_tk, vel in stack:
            end_tk = max(st_tk + min_dur_ticks, cur_tick)
            notes.append(
                _Note(
                    orig_start=st_tk,
                    orig_end=end_tk,
                    start=st_tk,
                    end=end_tk,
                    pitch=pitch,
                    vel=vel,
                    channel=target_channel,
                )
            )

    # 2. Drum ghost-note remapping (always active for drums, even if humanize disabled)
    if is_drum:
        for n in notes:
            if n.pitch in _DRUM_GHOST_MAP:
                target_pitch, lo, hi = _DRUM_GHOST_MAP[n.pitch]
                n.pitch = target_pitch
                vel = lo + (hi - lo) * (n.vel / 127.0) + rng.uniform(-2.0, 2.0)
                n.vel = max(1, min(127, int(round(vel))))
                n.is_ghost = True

    # 2b. Optional automatic soft snare ghost notes on quiet offbeat 16th subdivisions
    if hum.enabled and is_drum and hum.ghost_notes and notes:
        max_end = max(n.orig_end for n in notes)
        snare_ticks = [n.orig_start for n in notes if n.pitch == 38]
        ghost_offsets = (
            [beat_ticks - max(1, beat_ticks // 4), 3 * beat_ticks - max(1, beat_ticks // 4)]
            if num == 4
            else ([2 * beat_ticks - max(1, beat_ticks // 4)] if num == 3 else [])
        )
        added = 0
        max_ghosts = max(4, min(128, (max_end // max(1, bar_ticks)) * 2))
        gap_tol = max(1, beat_ticks // 3)
        for bar_start in range(0, max_end, bar_ticks):
            for off in ghost_offsets:
                if added >= max_ghosts:
                    break
                tk = bar_start + off
                if tk >= max_end:
                    continue
                if any(abs(tk - st) < gap_tol for st in snare_ticks):
                    continue
                vel = rng.randint(18, 30)
                notes.append(
                    _Note(
                        orig_start=tk,
                        orig_end=tk + min_dur_ticks,
                        start=tk,
                        end=tk + min_dur_ticks,
                        pitch=38,
                        vel=vel,
                        channel=target_channel,
                        is_ghost=True,
                    )
                )
                snare_ticks.append(tk)
                added += 1

    # 4. Swing (straight 8ths within quarter beats when den == 4 and not compound meter)
    is_compound = (den == 8 and num % 3 == 0)
    if hum.enabled and hum.swing > 0.505 and den == 4 and not is_compound:
        base_bpm = 60_000_000.0 / max(1, base_tempo)
        tempo_damp = max(0.0, min(1.0, (200.0 - base_bpm) / 60.0))
        eff_swing = 0.5 + (min(0.70, hum.swing) - 0.5) * tempo_damp

        def _warp_swing(t: int) -> int:
            b = (t // tpb) * tpb
            p = t - b
            h = tpb / 2.0
            if p <= h:
                p2 = p * 2.0 * eff_swing
            else:
                p2 = 2.0 * eff_swing * h + (p - h) * 2.0 * (1.0 - eff_swing)
            return b + int(round(p2))

        for n in notes:
            new_st = _warp_swing(n.start)
            new_en = _warp_swing(n.end)
            n.start = new_st
            n.end = max(new_st + min_dur_ticks, new_en)

        passthrough = [(_warp_swing(tk), msg) for tk, msg in passthrough]

    # 5. Timing feel (constant feel offset + smoothed random-walk drift + micro jitter)
    if hum.enabled and notes:
        feel_ticks = int(round((hum.feel_offset_ms / 1000.0) * ticks_per_sec))
        drift_amp = (max(0.0, hum.drift_ms) / 1000.0) * ticks_per_sec
        jitter_max = int(round((max(0.0, hum.timing_jitter_ms) / 1000.0) * ticks_per_sec))

        max_beat = max(0, max(n.orig_start for n in notes) // beat_ticks)
        beat_drifts: List[float] = []
        d = 0.0
        for _ in range(max_beat + 1):
            if drift_amp > 0.0:
                d = max(-1.5 * drift_amp, min(1.5 * drift_amp, 0.85 * d + rng.gauss(0.0, drift_amp * 0.5)))
            beat_drifts.append(d)

        for n in notes:
            beat_idx = max(0, min(max_beat, n.orig_start // beat_ticks))
            jitter = rng.randint(-jitter_max, jitter_max) if jitter_max > 0 else 0
            offset = feel_ticks + int(round(beat_drifts[beat_idx])) + jitter
            dur = max(min_dur_ticks, n.end - n.start)
            n.start = max(0, n.start + offset)
            n.end = n.start + dur

    # Build onset clusters (groups both 0-tick chords and abc2midi's 10-tick chord stagger)
    stagger_tol = max(15, tpb // 32)
    clusters = _cluster_notes(notes, stagger_tol)

    # 6. Chord roll (clusters of >= 3 notes on pitched instruments)
    if hum.enabled and hum.chord_roll_ms > 0.0 and not is_drum:
        for cl in clusters:
            if len(cl) < 3:
                continue
            base_start = min(n.start for n in cl)
            if rng.random() < 0.70:
                step_ms = rng.uniform(0.4, 1.0) * hum.chord_roll_ms
                step_ticks = max(1, int(round((step_ms / 1000.0) * ticks_per_sec)))
                for rank, n in enumerate(sorted(cl, key=lambda x: x.pitch)):
                    dur = max(min_dur_ticks, n.end - n.start)
                    n.start = base_start + rank * step_ticks
                    n.end = n.start + dur
            else:
                for n in cl:
                    dur = max(min_dur_ticks, n.end - n.start)
                    n.start = base_start
                    n.end = n.start + dur

    # 7. Velocity: metric accent + phrase contour + velocity_scale
    if hum.enabled and clusters:
        a = max(0.0, min(1.0, float(hum.accent_strength)))
        beat_tol = max(16, beat_ticks // 8)
        beats_per_bar = max(1, int(round(bar_ticks / float(beat_ticks))))

        # Phrase segmentation (gap >= 1 beat ends phrase)
        phrase_mult_by_cluster: List[float] = [1.0] * len(clusters)
        if hum.phrase_dynamics and not is_drum:
            phrases: List[List[int]] = [[0]]
            prev_end = max(n.orig_end for n in clusters[0])
            for c_idx in range(1, len(clusters)):
                cur_start = clusters[c_idx][0].orig_start
                if (cur_start - prev_end) >= beat_ticks:
                    phrases.append([c_idx])
                else:
                    phrases[-1].append(c_idx)
                prev_end = max(prev_end, max(n.orig_end for n in clusters[c_idx]))

            for ph in phrases:
                if len(ph) <= 1:
                    continue
                top_pitches = [max(n.pitch for n in clusters[ci]) for ci in ph]
                peak_pos = top_pitches.index(max(top_pitches))
                for pos_in_ph, ci in enumerate(ph):
                    if pos_in_ph <= peak_pos:
                        mult = 1.08 if peak_pos == 0 else (0.92 + (1.08 - 0.92) * (pos_in_ph / float(peak_pos)))
                    else:
                        rem = (len(ph) - 1) - peak_pos
                        mult = 0.88 if rem <= 0 else (1.08 + (0.88 - 1.08) * ((pos_in_ph - peak_pos) / float(rem)))
                    phrase_mult_by_cluster[ci] = mult

        half_beat = beat_ticks / 2.0
        for ci, cl in enumerate(clusters):
            pos_in_bar = cl[0].orig_start % bar_ticks
            nearest_beat = int(round(pos_in_bar / float(beat_ticks)))
            dist_to_beat = abs(pos_in_bar - nearest_beat * beat_ticks)
            beat_idx = nearest_beat % beats_per_bar

            pos_in_beat = pos_in_bar % beat_ticks
            is_off_eighth = abs(pos_in_beat - half_beat) <= beat_tol

            ph_mult = phrase_mult_by_cluster[ci]

            for n in cl:
                if n.is_ghost:
                    continue

                metric_mult = 1.0
                if a > 0.0:
                    if not is_drum:
                        if dist_to_beat <= beat_tol:
                            if beat_idx == 0:
                                metric_mult = 1.0 + 0.10 * a
                            elif num == 4 and beat_idx == 2:
                                metric_mult = 1.0 + 0.05 * a
                        elif is_off_eighth:
                            metric_mult = 1.0 - 0.08 * a
                        else:
                            metric_mult = 1.0 - 0.12 * a
                    else:
                        if dist_to_beat <= beat_tol:
                            if n.pitch in _RIDE_AND_HAT_NOTES:
                                if (num == 4 and beat_idx in (1, 3)) or (num == 3 and beat_idx == 1):
                                    metric_mult = 1.0 + 0.06 * a
                            elif n.pitch == 38 and (num == 4 and beat_idx in (1, 3)):
                                metric_mult = 1.0 + 0.08 * a
                            elif n.pitch == 36 and beat_idx == 0:
                                metric_mult = 1.0 + 0.10 * a
                        else:
                            if n.pitch in _RIDE_AND_HAT_NOTES:
                                metric_mult = 1.0 - 0.15 * a

                vel = n.vel * metric_mult * ph_mult * hum.velocity_scale + rng.uniform(-3.0, 3.0)
                n.vel = max(1, min(127, int(round(vel))))

    # 8. Legato / staccato shaping
    if hum.enabled and notes and not is_drum:
        if hum.legato < 0.999:
            for n in notes:
                scaled = int(round((n.end - n.start) * max(0.1, hum.legato)))
                n.end = max(n.start + min_dur_ticks, n.start + scaled)
        else:
            poly_clusters = sum(1 for cl in clusters if len(cl) >= 2)
            is_monophonic = (poly_clusters / float(max(1, len(clusters)))) < 0.15
            if is_monophonic and len(notes) > 1:
                notes_by_start = sorted(notes, key=lambda n: (n.start, n.pitch))
                gap_30ms = int(round(0.030 * ticks_per_sec))
                overlap_12ms = max(1, int(round(0.012 * ticks_per_sec)))
                for idx in range(len(notes_by_start) - 1):
                    cur_n = notes_by_start[idx]
                    nxt_n = notes_by_start[idx + 1]
                    if 0 <= (nxt_n.start - cur_n.end) <= gap_30ms and cur_n.pitch != nxt_n.pitch:
                        cur_n.end = max(cur_n.end, nxt_n.start + overlap_12ms)

    for n in notes:
        if n.end <= n.start:
            n.end = n.start + min_dur_ticks

    # 9. Sustain pedal (CC64) on chord changes (honored whenever sustain_pedal is True)
    pedal_events: List[Tuple[int, mido.Message]] = []
    if hum.sustain_pedal and not is_drum and notes:
        t_10ms = max(1, int(round(0.010 * ticks_per_sec)))
        t_40ms = max(t_10ms + 1, int(round(0.040 * ticks_per_sec)))
        max_hold_ticks = max(beat_ticks, min(bar_ticks, int(round(2.5 * ticks_per_sec))))
        min_gap_ticks = max(t_40ms * 2, beat_ticks // 2)
        last_end = max(n.end for n in notes)

        chord_clusters = [cl for cl in clusters if len(cl) >= 3]
        if len(chord_clusters) >= 4:
            raw_ticks = sorted(min(n.start for n in cl) for cl in chord_clusters)
        else:
            max_orig_end = max(n.orig_end for n in notes)
            first_start = min(n.start for n in notes)
            raw_ticks = [first_start] + [
                tk for tk in range(bar_ticks, max_orig_end, bar_ticks) if tk > first_start
            ]

        change_ticks: List[int] = []
        for tk in raw_ticks:
            if not change_ticks:
                change_ticks.append(tk)
                continue
            if (tk - change_ticks[-1]) < min_gap_ticks:
                continue
            while (tk - change_ticks[-1]) > max_hold_ticks:
                mid_tk = change_ticks[-1] + max_hold_ticks
                if (tk - mid_tk) < min_gap_ticks:
                    break
                change_ticks.append(mid_tk)
            change_ticks.append(tk)

        if change_ticks:
            while (last_end - change_ticks[-1]) > max_hold_ticks:
                next_tk = change_ticks[-1] + max_hold_ticks
                if next_tk >= (last_end - min_gap_ticks):
                    break
                change_ticks.append(next_tk)

        if change_ticks:
            if (
                engine == "sfizz"
                and sound_entry is not None
                and "salamander" in (sound_entry.id or "").lower()
            ):
                for cc in (20, 21, 22):
                    pedal_events.append(
                        (0, mido.Message("control_change", channel=target_channel, control=cc, value=0, time=0))
                    )
            pedal_events.append(
                (max(0, change_ticks[0]), mido.Message("control_change", channel=target_channel, control=64, value=127, time=0))
            )
            for ch_tk in change_ticks[1:]:
                pedal_events.append(
                    (max(0, ch_tk + t_10ms), mido.Message("control_change", channel=target_channel, control=64, value=0, time=0))
                )
                pedal_events.append(
                    (max(0, ch_tk + t_40ms), mido.Message("control_change", channel=target_channel, control=64, value=127, time=0))
                )
            pedal_events.append(
                (max(0, last_end + t_10ms), mido.Message("control_change", channel=target_channel, control=64, value=0, time=0))
            )

    # 10. CC11 expression swells on sustained notes (>= 1 beat long)
    cc11_events: List[Tuple[int, mido.Message]] = []
    if hum.enabled and hum.cc11_swells and not is_drum:
        for n in notes:
            if (n.end - n.start) >= beat_ticks:
                span = max(3, n.end - n.start)
                points = [
                    (n.start, 70),
                    (n.start + int(span * 0.25), 92),
                    (n.start + int(span * 0.55), 108),
                    (n.start + int(span * 0.85), 90),
                    (n.end, 82),
                ]
                for cc_tk, val in points:
                    cc11_events.append(
                        (max(0, cc_tk), mido.Message("control_change", channel=target_channel, control=11, value=val, time=0))
                    )

    # 11. Emit sorted MIDI events
    shifted_events: List[Tuple[int, int, mido.Message]] = []
    seq_order = 0

    for tk, msg in passthrough:
        shifted_events.append((max(0, tk), seq_order, msg))
        seq_order += 1

    for n in notes:
        shifted_events.append(
            (max(0, n.start), seq_order, mido.Message("note_on", channel=target_channel, note=n.pitch, velocity=n.vel, time=0))
        )
        seq_order += 1
        shifted_events.append(
            (max(0, n.end), seq_order, mido.Message("note_off", channel=target_channel, note=n.pitch, velocity=0, time=0))
        )
        seq_order += 1

    for tk, msg in pedal_events:
        shifted_events.append((tk, seq_order, msg))
        seq_order += 1

    for tk, msg in cc11_events:
        shifted_events.append((tk, seq_order, msg))
        seq_order += 1

    if engine == "fluidsynth":
        shifted_events.insert(
            0,
            (0, -1, mido.Message("program_change", channel=target_channel, program=selected_program, time=0)),
        )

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
    if notes:
        tail_ticks = max(1, int(round(TRAILING_PAD_SEC * ticks_per_sec)))
        inst_tr.append(mido.MetaMessage("marker", text="tail_end", time=tail_ticks))
    inst_tr.append(mido.MetaMessage("end_of_track", time=0))
    out_mid.tracks.append(inst_tr)

    out_mid_path.parent.mkdir(parents=True, exist_ok=True)
    out_mid.save(str(out_mid_path))

    return serialize_raw_track(raw_track)
