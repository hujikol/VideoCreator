"""Groove parsing, voice metadata extraction, and expressive tempo mapping.

Phase 0 abc2midi 5.10 spike findings:
- S1: Drum letters follow the tune's K: signature (e.g. K:D turns C/F into C#/F#).
      Inserting `K:C clef=perc` right after `[V:Drums]` isolates the drum voice to natural
      pitches while leaving other voices in the tune key.
- S2: Lowercase drum letters (a,b,c,d,e,f,g) and low target pitches 20-23 emit exact
      MIDI notes 20-23 on channel 9 (with only a non-fatal range warning from abc2midi).
- S3: Inline `[Q:1/4=NN]` in the first voice emits `set_tempo` at the bar's exact tick in Track 0.
- S4: abc2midi writes the tune title `T:` as `track_name` on Tracks 0/1 and omits `V:` `name=`,
      but note-bearing tracks strictly preserve `V:` header declaration order.
- S5: `% groove: swing=...` after `K:` compiles cleanly with zero warnings.
"""
from __future__ import annotations

import random
import re
from pathlib import Path
from typing import Any, Dict, List, Tuple

import mido

_GROOVE_LINE_RE = re.compile(r"(?mi)^%\s*groove:\s*(.+)$")
_KV_RE = re.compile(r"([A-Za-z_]+)\s*=\s*([^\s,;]+)")
_VOICE_DECL_LINE_RE = re.compile(r"^\s*V:\s*([^\s]+)(.*)$")
_NAME_ATTR_RE = re.compile(r'(?:\bname|\bnm)\s*=\s*(?:"([^"]*)"|\'([^\']*)\'|([^\s]+))')
_CLEF_ATTR_RE = re.compile(r"\bclef\s*=\s*([^\s]+)")


def _clamp(val: float, lo: float, hi: float) -> float:
    return max(lo, min(hi, val))


def parse_groove_directive(abc_text: str) -> Dict[str, Any]:
    """Parse `% groove: swing=0.62 rubato=0.6 feel=normal` directives from ABC text."""
    result: Dict[str, Any] = {
        "swing": 0.5,
        "rubato": 0.6,
        "feel": "normal",
    }
    if not abc_text:
        return result

    for m in _GROOVE_LINE_RE.finditer(abc_text):
        body = m.group(1)
        for km in _KV_RE.finditer(body):
            key = km.group(1).strip().lower()
            raw_val = km.group(2).strip()
            if key == "swing":
                try:
                    result["swing"] = _clamp(float(raw_val), 0.5, 0.70)
                except ValueError:
                    pass
            elif key == "rubato":
                try:
                    result["rubato"] = _clamp(float(raw_val), 0.0, 1.0)
                except ValueError:
                    pass
            elif key == "feel":
                low = raw_val.lower()
                if low in ("tight", "normal", "loose"):
                    result["feel"] = low
    return result


def parse_abc_voice_meta(abc_text: str) -> List[Dict[str, str]]:
    """Collect ordered `V:` header declarations as [{'id', 'name', 'clef'}, ...]."""
    voices: List[Dict[str, str]] = []
    seen_ids: set[str] = set()
    if not abc_text:
        return voices

    for raw_ln in abc_text.replace("\r\n", "\n").split("\n"):
        stripped = raw_ln.strip()
        if not stripped:
            continue
        # Stop scanning declarations once body voices start
        if stripped.startswith("[V:"):
            break
        m = _VOICE_DECL_LINE_RE.match(stripped)
        if not m:
            continue
        vid = m.group(1).strip()
        rest = m.group(2) or ""
        if vid in seen_ids:
            continue
        seen_ids.add(vid)

        name = vid
        nm = _NAME_ATTR_RE.search(rest)
        if nm:
            candidate = (nm.group(1) or nm.group(2) or nm.group(3) or "").strip()
            if candidate:
                name = candidate

        clef = "treble"
        cm = _CLEF_ATTR_RE.search(rest)
        if cm:
            clef = cm.group(1).strip()

        voices.append({"id": vid, "name": name, "clef": clef})
    return voices


def get_time_signature(mid: mido.MidiFile) -> Tuple[int, int]:
    """Return (numerator, denominator) from the first time_signature meta message, defaulting to (4, 4)."""
    for tr in mid.tracks:
        for msg in tr:
            if msg.type == "time_signature":
                return max(1, int(msg.numerator)), max(1, int(msg.denominator))
    return 4, 4


def compute_grid_ticks(tpb: int, num: int, den: int) -> Tuple[int, int]:
    """Compute (beat_ticks, bar_ticks) respecting compound meters like 6/8, 9/8, 12/8."""
    beat_ticks = max(1, int(round(tpb * 4.0 / max(1, den))))
    if den == 8 and num % 3 == 0:
        beat_ticks *= 3
    bar_ticks = max(beat_ticks, int(round(tpb * 4.0 * num / max(1, den))))
    return beat_ticks, bar_ticks


def apply_expressive_tempo(mid_path: Path, seed: int, rubato: float) -> None:
    """
    Rewrite `source.mid` Track 0 tempo map in place to add human tempo shaping:
    - Ritardando before slower section changes, gentle push into faster ones
    - Subtle phrase breaths at 8-bar boundaries
    - Smoothed micro-drift for slower tempos (< 110 BPM)
    - Quadratic final ritardando over the last 2 bars
    """
    from .abc_processor import build_tempo_events

    rubato = _clamp(float(rubato), 0.0, 1.0)
    if rubato <= 0.0:
        return

    mid = mido.MidiFile(str(mid_path))
    tpb = max(1, int(mid.ticks_per_beat))
    tempos = build_tempo_events(mid)
    if not tempos:
        return

    num, den = get_time_signature(mid)
    beat_ticks, bar_ticks = compute_grid_ticks(tpb, num, den)

    end_tick = 0
    for tr in mid.tracks:
        t = 0
        for msg in tr:
            t += msg.time
        if t > end_tick:
            end_tick = t
    if end_tick <= beat_ticks:
        return

    num_beats = max(1, (end_tick + beat_ticks - 1) // beat_ticks)

    # 1. Sample step tempo map per beat
    beat_bpms: List[float] = []
    t_idx = 0
    for b in range(num_beats):
        tick = b * beat_ticks
        while t_idx + 1 < len(tempos) and tempos[t_idx + 1][0] <= tick:
            t_idx += 1
        tempo_us = max(1, tempos[t_idx][1])
        beat_bpms.append(60_000_000.0 / tempo_us)

    # 2. Smooth section tempo transitions
    for idx in range(1, len(tempos)):
        prev_tick, prev_us = tempos[idx - 1]
        cur_tick, cur_us = tempos[idx]
        if cur_tick <= prev_tick or cur_tick >= end_tick:
            continue
        bpm_old = 60_000_000.0 / max(1, prev_us)
        bpm_new = 60_000_000.0 / max(1, cur_us)
        change_beat = int(round(cur_tick / beat_ticks))

        if bpm_new < 0.98 * bpm_old:
            # Ritardando over 4 beats preceding change_beat
            ramp_len = 4
            for offset in range(ramp_len):
                b = change_beat - ramp_len + offset
                if 0 <= b < num_beats:
                    frac = (offset + 1) / float(ramp_len + 1)
                    target = bpm_old + (bpm_new - bpm_old) * frac
                    beat_bpms[b] = beat_bpms[b] + (target - beat_bpms[b]) * rubato
        elif bpm_new > 1.02 * bpm_old:
            # Gentle push over first 2 beats of new section
            ramp_len = 2
            for offset in range(ramp_len):
                b = change_beat + offset
                if 0 <= b < num_beats:
                    frac = (offset + 1) / float(ramp_len + 1)
                    target = bpm_old + (bpm_new - bpm_old) * frac
                    beat_bpms[b] = beat_bpms[b] + (target - beat_bpms[b]) * rubato

    # 3. Phrase breaths at 8-bar boundaries
    total_bars = max(1, (end_tick + bar_ticks - 1) // bar_ticks)
    for bar_idx in range(8, total_bars, 8):
        boundary_beat = int(round((bar_idx * bar_ticks) / beat_ticks))
        if 0 <= boundary_beat - 1 < num_beats:
            beat_bpms[boundary_beat - 1] *= (1.0 - 0.04 * rubato)
        if 0 <= boundary_beat < num_beats:
            beat_bpms[boundary_beat] *= (1.0 - 0.02 * rubato)

    # 4. Smoothed per-bar micro drift when base BPM < 110
    base_bpm = 60_000_000.0 / max(1, tempos[0][1])
    if base_bpm < 110.0:
        rng = random.Random(int(seed))
        drift = 0.0
        bar_drifts: List[float] = []
        for _ in range(total_bars + 1):
            drift = _clamp(0.8 * drift + rng.gauss(0.0, 0.006), -0.015, 0.015)
            bar_drifts.append(drift)
        for b in range(num_beats):
            bar_idx = min(total_bars, (b * beat_ticks) // bar_ticks)
            beat_bpms[b] *= (1.0 + bar_drifts[bar_idx] * rubato)

    # 5. Final ritardando over last 2 bars
    rit_start = max(0, end_tick - 2 * bar_ticks)
    rit_span = max(1, end_tick - rit_start)
    for b in range(num_beats):
        tick = b * beat_ticks
        if tick >= rit_start:
            u = _clamp((tick - rit_start) / float(rit_span), 0.0, 1.0)
            beat_bpms[b] *= (1.0 - 0.18 * rubato * (u * u))
        if b == num_beats - 1 or tick >= end_tick - beat_ticks:
            beat_bpms[b] *= (1.0 - 0.15 * rubato)

    # 6. Build deduplicated (abs_tick, tempo_us) list
    new_tempos: List[Tuple[int, int]] = []
    for b, bpm in enumerate(beat_bpms):
        clamped_bpm = _clamp(bpm, 25.0, 260.0)
        tempo_us = int(round(60_000_000.0 / clamped_bpm))
        tick = b * beat_ticks
        if new_tempos and new_tempos[-1][1] == tempo_us:
            continue
        new_tempos.append((tick, tempo_us))
    if not new_tempos:
        return

    # 7. Strip existing set_tempo from all tracks, preserving exact timing of all other events
    if not mid.tracks:
        mid.tracks.append(mido.MidiTrack())

    for tr_idx, tr in enumerate(mid.tracks):
        abs_events: List[Tuple[int, int, mido.Message]] = []
        abs_t = 0
        order = 0
        for msg in tr:
            abs_t += msg.time
            if msg.type in ("set_tempo", "end_of_track"):
                continue
            abs_events.append((abs_t, order, msg.copy(time=0)))
            order += 1

        if tr_idx == 0:
            for tk, tempo_us in new_tempos:
                abs_events.append((tk, -1, mido.MetaMessage("set_tempo", tempo=tempo_us, time=0)))

        def _sort_key(item: Tuple[int, int, mido.Message]) -> Tuple[int, int, int]:
            tk, ord_idx, m = item
            if m.type in ("time_signature", "key_signature", "track_name"):
                prio = 0
            elif m.type == "set_tempo":
                prio = 1
            else:
                prio = 2
            return (tk, prio, ord_idx)

        abs_events.sort(key=_sort_key)

        rebuilt = mido.MidiTrack()
        last_t = 0
        for tk, _, m in abs_events:
            delta = max(0, tk - last_t)
            rebuilt.append(m.copy(time=delta))
            last_t = tk
        rebuilt.append(mido.MetaMessage("end_of_track", time=0))
        mid.tracks[tr_idx] = rebuilt

    mid.save(str(mid_path))
