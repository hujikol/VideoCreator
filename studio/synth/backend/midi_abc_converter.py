from __future__ import annotations

import math
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple

import mido


@dataclass
class RawNote:
    pitch: int
    start: float
    end: float
    velocity: int = 80


@dataclass
class VoiceTrack:
    voice_id: str
    name: str
    role: str  # "melody" | "harmony" | "bass" | "drums"
    program: int
    is_drum: bool
    clef: str  # "treble" | "bass" | "perc"
    notes: List[RawNote] = field(default_factory=list)
    sound_id: Optional[str] = None


# Key signature definitions: (key_name -> (accidentals_by_letter_dict, prefer_flats))
# Accidentals dict maps uppercase letter ('A'..'G') -> -1 (flat) or +1 (sharp)
_SHARP_ORDER = ["F", "C", "G", "D", "A", "E", "B"]
_FLAT_ORDER = ["B", "E", "A", "D", "G", "C", "F"]

_KEY_ACC_COUNT: Dict[str, int] = {
    # Major keys
    "C": 0, "G": 1, "D": 2, "A": 3, "E": 4, "B": 5, "F#": 6, "C#": 7,
    "F": -1, "Bb": -2, "Eb": -3, "Ab": -4, "Db": -5, "Gb": -6,
    # Minor keys
    "Am": 0, "Em": 1, "Bm": 2, "F#m": 3, "C#m": 4, "G#m": 5, "D#m": 6,
    "Dm": -1, "Gm": -2, "Cm": -3, "Fm": -4, "Bbm": -5, "Ebm": -6,
}

# Base MIDI pitch class for natural letters C..B
_LETTER_PC = {"C": 0, "D": 2, "E": 4, "F": 5, "G": 7, "A": 9, "B": 11}

# Pitch-class -> (letter, chromatic_alteration) for sharp vs flat preference
_PC_SPELL_SHARP = [
    ("C", 0), ("C", 1), ("D", 0), ("D", 1), ("E", 0), ("F", 0),
    ("F", 1), ("G", 0), ("G", 1), ("A", 0), ("A", 1), ("B", 0),
]
_PC_SPELL_FLAT = [
    ("C", 0), ("D", -1), ("D", 0), ("E", -1), ("E", 0), ("F", 0),
    ("G", -1), ("G", 0), ("A", -1), ("A", 0), ("B", -1), ("B", 0),
]


def _key_signature_info(key_name: str) -> Tuple[Dict[str, int], bool]:
    clean = (key_name or "C").strip()
    count = _KEY_ACC_COUNT.get(clean, 0)
    sig: Dict[str, int] = {ch: 0 for ch in "ABCDEFG"}
    if count > 0:
        for ch in _SHARP_ORDER[:count]:
            sig[ch] = 1
        return sig, False
    if count < 0:
        for ch in _FLAT_ORDER[:-count]:
            sig[ch] = -1
        return sig, True
    # C major / A minor
    return sig, clean.endswith("m")


def midi_pitch_to_abc(
    midi_pitch: int,
    key_sig: Dict[str, int],
    prefer_flats: bool,
    bar_state: Dict[Tuple[str, int], int],
) -> str:
    """
    Convert a MIDI note (0..127, C4=60) to accurate ABC 2.1 note spelling,
    respecting the active key signature and bar-level accidental state.
    """
    p = max(24, min(108, int(midi_pitch)))
    pc = p % 12
    octave = (p // 12) - 1  # C4 = 60 -> octave 4

    # First check if a diatonic key-signature spelling matches this pitch class directly
    chosen_letter: Optional[str] = None
    chosen_alt: int = 0
    for letter, base_pc in _LETTER_PC.items():
        if (base_pc + key_sig[letter]) % 12 == pc:
            chosen_letter = letter
            chosen_alt = key_sig[letter]
            # Handle octave boundary for Cb / B#
            if letter == "C" and chosen_alt == -1:
                octave += 1
            elif letter == "B" and chosen_alt == 1:
                octave -= 1
            break

    if chosen_letter is None:
        table = _PC_SPELL_FLAT if prefer_flats else _PC_SPELL_SHARP
        chosen_letter, chosen_alt = table[pc]

    # Determine whether we must print an explicit accidental in this bar
    state_key = (chosen_letter, octave)
    current_alt = bar_state.get(state_key, key_sig[chosen_letter])
    acc_prefix = ""
    if chosen_alt != current_alt:
        if chosen_alt == 1:
            acc_prefix = "^"
        elif chosen_alt == -1:
            acc_prefix = "_"
        else:
            acc_prefix = "="
        bar_state[state_key] = chosen_alt

    # ABC octave formatting: C4 = "C", C5 = "c", C6 = "c'", C3 = "C,", C2 = "C,,"
    if octave >= 5:
        base = chosen_letter.lower()
        marks = "'" * (octave - 5)
    else:
        base = chosen_letter.upper()
        marks = "," * (4 - octave)
    return f"{acc_prefix}{base}{marks}"


def denoise_notes(
    notes: List[RawNote],
    *,
    role: str = "harmony",
    min_dur_sec: float = 0.055,
    min_velocity: int = 18,
    min_pitch: int = 28,
    max_pitch: int = 100,
    max_polyphony: int = 4,
) -> List[RawNote]:
    """
    Clean neural AMT artifacts:
    - drop tiny ghost notes and sub-threshold velocity bleed
    - remove weak harmonic overtones (+12st / +19st simultaneous bleed)
    - enforce monophonic legato on vocals/melody & bass + octave-jump smoothing on bass
    """
    if not notes:
        return []

    filtered: List[RawNote] = []
    for n in notes:
        dur = n.end - n.start
        if dur < min_dur_sec:
            continue
        if n.velocity < min_velocity:
            continue
        p = int(n.pitch)
        if not (min_pitch <= p <= max_pitch):
            continue
        filtered.append(RawNote(pitch=p, start=max(0.0, float(n.start)), end=float(n.end), velocity=max(1, min(127, int(n.velocity)))))

    if not filtered:
        return []

    filtered.sort(key=lambda x: (x.start, -x.velocity, x.pitch))

    # 1. Suppress harmonic overtone bleed (only for non-drum pitched voices)
    if role != "drums":
        keep = [True] * len(filtered)
        for i, ni in enumerate(filtered):
            if not keep[i]:
                continue
            for j in range(i + 1, len(filtered)):
                nj = filtered[j]
                if nj.start - ni.start > 0.055:
                    break
                if not keep[j]:
                    continue
                diff = nj.pitch - ni.pitch
                # Weak +12 (octave) or +19 (12th) starting at same instant as stronger fundamental
                if diff in (12, 19) and nj.velocity < ni.velocity * 0.78:
                    keep[j] = False
                elif diff in (-12, -19) and ni.velocity < nj.velocity * 0.72:
                    keep[i] = False
                    break
        filtered = [n for n, k in zip(filtered, keep) if k]

    # 2. Merge duplicate identical pitches overlapping or within 25ms gap
    merged: List[RawNote] = []
    last_by_pitch: Dict[int, RawNote] = {}
    for n in filtered:
        prev = last_by_pitch.get(n.pitch)
        if prev is not None and n.start <= prev.end + 0.025 and (n.start - prev.start) < 0.07:
            prev.end = max(prev.end, n.end)
            prev.velocity = max(prev.velocity, n.velocity)
        else:
            if prev is not None and n.start < prev.end:
                prev.end = max(prev.start + 0.03, n.start - 0.005)
            copy_n = RawNote(pitch=n.pitch, start=n.start, end=n.end, velocity=n.velocity)
            merged.append(copy_n)
            last_by_pitch[n.pitch] = copy_n
    filtered = merged

    # 3. Monophonic salience cleanup for melody/vocals and bass
    if role in ("melody", "bass"):
        mono: List[RawNote] = []
        # Group near-simultaneous onsets (within 40ms) and keep strongest/best-register note
        i = 0
        while i < len(filtered):
            cluster = [filtered[i]]
            j = i + 1
            while j < len(filtered) and filtered[j].start - filtered[i].start <= 0.04:
                cluster.append(filtered[j])
                j += 1
            if role == "bass":
                # Bass prefers lower strong fundamental
                best = max(cluster, key=lambda c: c.velocity * 1.15 - c.pitch * 0.9)
            else:
                # Melody prefers strong upper vocal/lead note
                best = max(cluster, key=lambda c: c.velocity * 1.2 + c.pitch * 0.45)

            if mono:
                prev = mono[-1]
                if best.start < prev.end:
                    # If the new note is much weaker and completely buried inside a strong sustained note, skip it
                    if best.end <= prev.end and best.velocity < prev.velocity * 0.65 and (best.end - best.start) < 0.16:
                        i = j
                        continue
                    prev.end = max(prev.start + 0.04, best.start - 0.005)
            mono.append(best)
            i = j

        # Bass octave-jump outlier smoothing
        if role == "bass" and len(mono) >= 3:
            for k in range(1, len(mono) - 1):
                cur = mono[k].pitch
                prev_p = mono[k - 1].pitch
                next_p = mono[k + 1].pitch
                if cur - prev_p >= 10 and cur - next_p >= 10 and cur - 12 >= min_pitch:
                    mono[k].pitch -= 12
                elif prev_p - cur >= 10 and next_p - cur >= 10 and cur + 12 <= max_pitch:
                    mono[k].pitch += 12
        filtered = mono

    # 4. Cap polyphony at simultaneous onsets for harmony voices
    elif role == "harmony" and max_polyphony > 0:
        capped: List[RawNote] = []
        i = 0
        while i < len(filtered):
            cluster = [filtered[i]]
            j = i + 1
            while j < len(filtered) and filtered[j].start - filtered[i].start <= 0.035:
                cluster.append(filtered[j])
                j += 1
            if len(cluster) > max_polyphony:
                cluster.sort(key=lambda c: (-c.velocity, c.pitch))
                cluster = cluster[:max_polyphony]
            capped.extend(cluster)
            i = j
        filtered = capped

    filtered.sort(key=lambda x: (x.start, x.pitch))
    return filtered


def write_expressive_midi(
    voices: List[VoiceTrack],
    out_mid_path: Path,
    *,
    bpm: float = 100.0,
    meter: str = "4/4",
    detected_key: str = "C",
    ticks_per_beat: int = 480,
) -> Path:
    """
    Write a clean multi-track Type-1 MIDI file preserving exact detected note timings,
    durations, velocities, and GM programs / Channel 10 percussion.
    """
    out_mid_path = Path(out_mid_path)
    out_mid_path.parent.mkdir(parents=True, exist_ok=True)

    mid = mido.MidiFile(type=1, ticks_per_beat=ticks_per_beat)
    tempo_us = int(round(60_000_000.0 / max(30.0, min(260.0, float(bpm or 100.0)))))
    ticks_per_sec = (ticks_per_beat * 1_000_000.0) / float(tempo_us)

    # Track 0: tempo, time signature, key signature
    meta_tr = mido.MidiTrack()
    meta_tr.append(mido.MetaMessage("set_tempo", tempo=tempo_us, time=0))
    num, den = 4, 4
    try:
        parts = meter.split("/")
        if len(parts) == 2:
            num = max(1, int(parts[0]))
            den = max(1, int(parts[1]))
    except Exception:
        pass
    meta_tr.append(mido.MetaMessage("time_signature", numerator=num, denominator=den, time=0))
    try:
        meta_tr.append(mido.MetaMessage("key_signature", key=detected_key or "C", time=0))
    except Exception:
        pass
    meta_tr.append(mido.MetaMessage("end_of_track", time=0))
    mid.tracks.append(meta_tr)

    next_melodic_ch = 0
    for v in voices:
        if not v.notes:
            continue
        tr = mido.MidiTrack()
        tr.append(mido.MetaMessage("track_name", name=v.name[:48], time=0))

        if v.is_drum:
            ch = 9
        else:
            if next_melodic_ch == 9:
                next_melodic_ch = 10
            ch = next_melodic_ch % 16
            next_melodic_ch += 1

        prog = max(0, min(127, int(v.program)))
        tr.append(mido.Message("program_change", channel=ch, program=prog, time=0))

        events: List[Tuple[int, int, mido.Message]] = []
        for n in v.notes:
            st_tk = max(0, int(round(n.start * ticks_per_sec)))
            en_tk = max(st_tk + max(1, int(round(0.025 * ticks_per_sec))), int(round(n.end * ticks_per_sec)))
            pitch = max(0, min(127, int(n.pitch)))
            vel = max(1, min(127, int(n.velocity)))
            events.append((st_tk, 1, mido.Message("note_on", channel=ch, note=pitch, velocity=vel, time=0)))
            events.append((en_tk, 0, mido.Message("note_off", channel=ch, note=pitch, velocity=0, time=0)))

        # Sort chronologically; note_off precedes note_on at identical tick
        events.sort(key=lambda item: (item[0], item[1], item[2].note))

        last_tk = 0
        for tk, _, msg in events:
            delta = max(0, tk - last_tk)
            tr.append(msg.copy(time=delta))
            last_tk = tk
        tr.append(mido.MetaMessage("end_of_track", time=0))
        mid.tracks.append(tr)

    mid.save(str(out_mid_path))
    return out_mid_path


def _meter_units_16th(meter: str) -> Tuple[int, int, str]:
    """
    Return (units_per_bar_in_16ths, beats_per_bar_quarter_equiv, abc_q_beat)
    for L:1/16.
    """
    m = (meter or "4/4").strip()
    if m == "3/4":
        return 12, 3, "1/4"
    if m == "6/8":
        return 12, 3, "1/4"
    if m == "2/4":
        return 8, 2, "1/4"
    if m == "12/8":
        return 24, 6, "1/4"
    return 16, 4, "1/4"


def _fmt_dur(units: int) -> str:
    return "" if units == 1 else str(units)


def _format_event_token(
    pitches: List[int],
    dur_units: int,
    key_sig: Dict[str, int],
    prefer_flats: bool,
    bar_state: Dict[Tuple[str, int], int],
    tie_out: bool = False,
) -> str:
    d = _fmt_dur(dur_units)
    if not pitches:
        return f"z{d}"
    uniq = sorted(set(pitches))[:4]
    if len(uniq) == 1:
        tok = f"{midi_pitch_to_abc(uniq[0], key_sig, prefer_flats, bar_state)}{d}"
    else:
        inner = "".join(midi_pitch_to_abc(p, key_sig, prefer_flats, bar_state) for p in uniq)
        tok = f"[{inner}]{d}"
    if tie_out:
        tok += "-"
    return tok


def _quantize_beat_events(
    beat_notes: List[Tuple[float, float, int]],
    beat_idx: int,
    key_sig: Dict[str, int],
    prefer_flats: bool,
    bar_state: Dict[Tuple[str, int], int],
    chord_symbol: str = "",
) -> Tuple[str, Optional[Tuple[List[int], float]]]:
    """
    Quantize notes starting in one quarter-note beat (4 x 1/16th units) using
    either triplet detection (3 eighth-note triplet slots = (3...) or 1/16th grid (4 slots).
    Returns (abc_tokens_for_exact_4_units, carry_over_notes_to_next_beat).
    """
    prefix = f'"{chord_symbol}"' if chord_symbol else ""
    if not beat_notes:
        return f"{prefix}z4", None

    # Evaluate 16th-grid vs triplet-grid fit on onset fractional positions within [0, 1)
    fracs = [max(0.0, min(0.999, st - beat_idx)) for st, _, _ in beat_notes]
    err16 = sum(min(abs(f - g) for g in (0.0, 0.25, 0.5, 0.75)) for f in fracs) / len(fracs)
    err3 = sum(min(abs(f - g) for g in (0.0, 1.0 / 3.0, 2.0 / 3.0)) for f in fracs) / len(fracs)
    has_inner_triplet = any(abs(f - 1.0 / 3.0) < 0.08 or abs(f - 2.0 / 3.0) < 0.08 for f in fracs)

    # Emit exact eighth-note triplet (3a2b2c2 (total = 4 x 1/16th units) when triplet clearly wins
    if len(beat_notes) >= 2 and has_inner_triplet and err3 < 0.075 and err3 < err16 * 0.62:
        slots: Dict[int, List[int]] = {0: [], 1: [], 2: []}
        for st, _, p in beat_notes:
            f = max(0.0, min(0.999, st - beat_idx))
            s_idx = min((0, 1, 2), key=lambda k: abs(f - k / 3.0))
            slots[s_idx].append(p)
        toks = []
        for k in (0, 1, 2):
            toks.append(_format_event_token(slots[k], 2, key_sig, prefer_flats, bar_state, tie_out=False))
        return f"{prefix}(3{''.join(toks)}", None

    # Standard 4-slot 1/16th quantization inside this beat
    slot_pitches: Dict[int, List[int]] = {}
    slot_max_end: Dict[int, float] = {}
    for st, en, p in beat_notes:
        f = max(0.0, min(0.999, st - beat_idx))
        s = int(round(f * 4.0))
        if s >= 4:
            s = 3
        slot_pitches.setdefault(s, []).append(p)
        slot_max_end[s] = max(slot_max_end.get(s, st + 0.25), en)

    occupied = sorted(slot_pitches.keys())
    tokens: List[str] = []
    cur = 0
    carry: Optional[Tuple[List[int], float]] = None

    for idx_i, s in enumerate(occupied):
        if s > cur:
            gap = s - cur
            tok = f"z{_fmt_dur(gap)}"
            if not tokens and prefix:
                tok = prefix + tok
                prefix = ""
            tokens.append(tok)
            cur = s

        next_s = occupied[idx_i + 1] if idx_i + 1 < len(occupied) else 4
        # Determine how many 16th units this event occupies within this beat
        end_in_beat = (slot_max_end[s] - beat_idx) * 4.0
        want_end = max(s + 1, int(round(end_in_beat)))
        actual_end = min(next_s, want_end)
        dur = max(1, actual_end - s)

        # Tie out into next beat if sustained beyond beat boundary
        tie_out = False
        if idx_i == len(occupied) - 1 and actual_end == 4 and slot_max_end[s] > (beat_idx + 1.18):
            tie_out = True
            carry = (sorted(set(slot_pitches[s]))[:4], slot_max_end[s])

        tok = _format_event_token(slot_pitches[s], dur, key_sig, prefer_flats, bar_state, tie_out=tie_out)
        if not tokens and prefix:
            tok = prefix + tok
            prefix = ""
        tokens.append(tok)
        cur = s + dur

    if cur < 4:
        tokens.append(f"z{_fmt_dur(4 - cur)}")

    return "".join(tokens), carry


def _render_voice_bars_abc(
    voice: VoiceTrack,
    *,
    bpm: float,
    meter: str,
    total_bars: int,
    key_sig: Dict[str, int],
    prefer_flats: bool,
    chords_by_bar: Dict[int, str],
    sections_by_bar: Dict[int, str],
    emit_chords: bool,
) -> str:
    """Quantize one voice onto exact beat grid (L:1/16 with triplet detection) into ABC 2.1 bars."""
    units_per_bar, beats_per_bar, _ = _meter_units_16th(meter)
    sec_per_beat = 60.0 / max(30.0, float(bpm or 100.0))

    # Convert notes to beat units and bucket by starting beat index
    notes_by_beat: Dict[int, List[Tuple[float, float, int]]] = {}
    for n in voice.notes:
        st_b = max(0.0, n.start / sec_per_beat)
        en_b = max(st_b + 0.15, n.end / sec_per_beat)
        b_idx = int(math.floor(st_b + 1e-6))
        if b_idx >= total_bars * beats_per_bar:
            continue
        notes_by_beat.setdefault(b_idx, []).append((st_b, en_b, n.pitch))

    lines: List[str] = []
    lines.append(f"[V:{voice.voice_id}]")
    if voice.is_drum:
        lines.append("%%MIDI channel 10")
        lines.append(f"%%MIDI program {max(0, min(127, int(voice.program)))}")
    else:
        lines.append(f"%%MIDI program {max(0, min(127, int(voice.program)))}")

    cur_line_bars: List[str] = []
    carry_note: Optional[Tuple[List[int], float]] = None
    last_emitted_chord = ""

    for bar_idx in range(total_bars):
        bar_num = bar_idx + 1
        if emit_chords and bar_num in sections_by_bar:
            if cur_line_bars:
                lines.append(" | ".join(cur_line_bars) + " |")
                cur_line_bars = []
            lines.append(f"% --- {sections_by_bar[bar_num]} (Bar {bar_num}) ---")

        bar_state: Dict[Tuple[str, int], int] = {}
        beat_tokens: List[str] = []

        bar_chord = ""
        if emit_chords:
            c = chords_by_bar.get(bar_num, "")
            if c and c != last_emitted_chord:
                bar_chord = c
                last_emitted_chord = c

        for b_off in range(beats_per_bar):
            global_beat = bar_idx * beats_per_bar + b_off
            b_notes = list(notes_by_beat.get(global_beat, []))
            chord_here = bar_chord if b_off == 0 else ""

            # If a note was tied into this beat and no new onset starts at beat start, continue it
            if carry_note is not None:
                c_pitches, c_end = carry_note
                carry_note = None
                has_downbeat = any((st - global_beat) < 0.18 for st, _, _ in b_notes)
                if not has_downbeat and c_end > global_beat + 0.12:
                    # Insert continuation at start of beat
                    for cp in c_pitches:
                        b_notes.insert(0, (float(global_beat), c_end, cp))

            tok_str, carry_note = _quantize_beat_events(
                beat_notes=b_notes,
                beat_idx=global_beat,
                key_sig=key_sig,
                prefer_flats=prefer_flats,
                bar_state=bar_state,
                chord_symbol=chord_here,
            )
            beat_tokens.append(tok_str)

        bar_str = " ".join(beat_tokens)
        cur_line_bars.append(bar_str)
        if len(cur_line_bars) >= 4:
            suffix = " |]" if bar_idx == total_bars - 1 else " |"
            lines.append(" | ".join(cur_line_bars) + suffix)
            cur_line_bars = []

    if cur_line_bars:
        lines.append(" | ".join(cur_line_bars) + " |]")

    return "\n".join(lines)


def notes_to_abc(
    voices: List[VoiceTrack],
    *,
    title: str = "Transcribed Session",
    bpm: float = 100.0,
    meter: str = "4/4",
    detected_key: str = "C",
    duration_sec: float = 0.0,
    chords: Optional[List[Dict[str, Any]]] = None,
    sections: Optional[List[Dict[str, Any]]] = None,
) -> str:
    """
    Deterministically engrave multi-voice transcribed notes into clean, readable,
    guaranteed-valid ABC 2.1 notation (L:1/16 with triplet detection, key-aware accidentals,
    inline chord symbols, and section markers).
    """
    active_voices = [v for v in voices if v.notes]
    if not active_voices:
        return (
            f"X:1\nT:{title}\nM:{meter}\nL:1/16\nQ:1/4={int(round(bpm))}\n"
            f"V:Lead name=\"Piano\" clef=treble\nK:{detected_key or 'C'}\n"
            f"[V:Lead]\n%%MIDI program 0\nz16 |]\n"
        )

    _, beats_per_bar, q_beat = _meter_units_16th(meter)
    sec_per_beat = 60.0 / max(30.0, float(bpm or 100.0))
    max_note_end = max((n.end for v in active_voices for n in v.notes), default=duration_sec or 8.0)
    total_sec = max(duration_sec, max_note_end)
    total_bars = max(1, int(math.ceil((total_sec / sec_per_beat) / float(beats_per_bar))))

    key_clean = (detected_key or "C").strip()
    if key_clean not in _KEY_ACC_COUNT:
        key_clean = "C"
    key_sig, prefer_flats = _key_signature_info(key_clean)

    chords_by_bar: Dict[int, str] = {}
    for ch in (chords or []):
        b = int(ch.get("bar", 0) or 0)
        sym = str(ch.get("chord", "")).strip()
        if b > 0 and sym:
            chords_by_bar[b] = sym

    sections_by_bar: Dict[int, str] = {}
    for sec in (sections or []):
        b = int(sec.get("bar", 0) or 0)
        lbl = str(sec.get("label", "")).strip()
        if b > 0 and lbl:
            sections_by_bar[b] = lbl

    safe_title = (title or "Transcribed Session").replace("\n", " ").replace("\r", " ").strip()
    headers = [
        "X:1",
        f"T:{safe_title}",
        f"M:{meter}",
        "L:1/16",
        f"Q:{q_beat}={int(round(bpm))}",
    ]
    for v in active_voices:
        safe_vname = v.name.replace('"', "'").strip() or v.voice_id
        headers.append(f'V:{v.voice_id} name="{safe_vname}" clef={v.clef}')
    headers.append(f"K:{key_clean}")

    # Emit chord symbols on first non-drum voice
    chord_voice_idx = next((i for i, v in enumerate(active_voices) if not v.is_drum), 0)
    body_blocks: List[str] = []
    for idx, v in enumerate(active_voices):
        block = _render_voice_bars_abc(
            v,
            bpm=bpm,
            meter=meter,
            total_bars=total_bars,
            key_sig=key_sig,
            prefer_flats=prefer_flats,
            chords_by_bar=chords_by_bar,
            sections_by_bar=sections_by_bar,
            emit_chords=(idx == chord_voice_idx),
        )
        body_blocks.append(block)

    return "\n".join(headers) + "\n" + "\n".join(body_blocks) + "\n"
