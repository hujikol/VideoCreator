from __future__ import annotations

from fractions import Fraction
import re
import subprocess
from pathlib import Path
from typing import Dict, List, Tuple

import mido

from .config import TRACK_COLORS, build_subprocess_env, resolve_binary
from .groove import parse_abc_voice_meta, parse_groove_directive
from .models import HumanizeConfig, NoteEvent, TrackState
from .sound_library import GM_PROGRAM_NAMES, SoundLibrary

_STANDARD_DRUM_MAP: List[Tuple[str, int]] = [
    ("C", 36),
    ("D", 38),
    ("E", 37),
    ("F", 42),
    ("A", 46),
    ("G", 51),
    ("B", 49),
    ("a", 44),
    ("e", 50),
    ("b", 45),
    ("c", 20),
    ("d", 21),
    ("f", 22),
    ("g", 23),
]
_DRUMMAP_LINE_RE = re.compile(r"^\s*%%MIDI\s+drummap\s+([^\s]+)\s+\d+", re.IGNORECASE)
_MIDI_CH10_RE = re.compile(r"^\s*%%MIDI\s+channel\s+10\b", re.IGNORECASE)


class ABCValidationError(Exception):
    def __init__(self, error: str, stdout: str = "", stderr: str = "") -> None:
        super().__init__(error)
        self.error = error
        self.stdout = stdout
        self.stderr = stderr


_FENCE_RE = re.compile(r"^```[a-zA-Z0-9_-]*\s*|\s*```$", re.MULTILINE)
_KEY_RE = re.compile(r"^K:\s*(.+)$", re.MULTILINE)
_X_RE = re.compile(r"^X:\s*\d+", re.MULTILINE)
_TITLE_RE = re.compile(r"^T:\s*(.+)$", re.MULTILINE)
_METER_RE = re.compile(r"^M:\s*(\d+)\s*/\s*(\d+)", re.MULTILINE)
_UNIT_RE = re.compile(r"^L:\s*(\d+)\s*/\s*(\d+)", re.MULTILINE)
_VOICE_DECL_RE = re.compile(r"^V:\s*([^\s]+)", re.MULTILINE)
_VOICE_BODY_RE = re.compile(r"\[V:\s*([^\]\s]+)\]")
_MIDI_PROG_RE = re.compile(r"^%%MIDI\s+program\s+(-?\d+)", re.MULTILINE)

# Key signature normalization map for common LLM prose variants
_KEY_NORMALIZE_RE = re.compile(
    r"^\s*([A-Ga-g])\s*(sharp|flat|#|b)?\s*(major|maj|minor|min|m|dorian|dor|mixolydian|mix|lydian|lyd|phrygian|phr|locrian|loc)?\b(.*)$",
    re.IGNORECASE,
)


def _normalize_key_value(raw_val: str) -> str:
    txt = (raw_val or "").strip()
    if not txt:
        return "C"
    # Preserve clef=... suffix if present
    clef_part = ""
    if "clef=" in txt:
        idx = txt.index("clef=")
        clef_part = " " + txt[idx:].strip()
        txt = txt[:idx].strip()

    m = _KEY_NORMALIZE_RE.match(txt)
    if not m:
        return (txt + clef_part).strip()
    letter = m.group(1).upper()
    acc_raw = (m.group(2) or "").lower()
    mode_raw = (m.group(3) or "").lower()
    acc = "#" if acc_raw in ("#", "sharp") else ("b" if acc_raw in ("b", "flat") else "")
    if mode_raw in ("m", "min", "minor"):
        mode = "m"
    elif mode_raw in ("", "maj", "major"):
        mode = ""
    else:
        mode = mode_raw[:3]
    return f"{letter}{acc}{mode}{clef_part}".strip()


def _parse_abc_duration(dur_str: str) -> Fraction:
    """Parse an ABC duration suffix (e.g. '', '2', '3/2', '/', '//', '/4') into Fraction of L:."""
    s = (dur_str or "").strip()
    if not s:
        return Fraction(1, 1)
    if s.isdigit():
        return Fraction(max(1, int(s)), 1)
    if "/" in s:
        if all(c == "/" for c in s):
            return Fraction(1, 2 ** len(s))
        parts = s.split("/", 1)
        num = int(parts[0]) if parts[0].isdigit() else 1
        den = int(parts[1]) if parts[1].isdigit() else 2
        if den <= 0:
            den = 2
        return Fraction(max(1, num), den)
    return Fraction(1, 1)


def _format_rest_fraction(rem: Fraction) -> str:
    """Format a positive rest Fraction in units of L: cleanly as ABC rests."""
    if rem <= 0:
        return ""
    # Simplify into integer + fractional rests
    tokens: List[str] = []
    whole = rem.numerator // rem.denominator
    frac = rem - whole
    if whole == 1:
        tokens.append("z")
    elif whole > 1:
        tokens.append(f"z{whole}")
    if frac > 0:
        if frac == Fraction(1, 2):
            tokens.append("z/")
        elif frac == Fraction(1, 4):
            tokens.append("z/4")
        elif frac == Fraction(3, 4):
            tokens.append("z3/4")
        else:
            tokens.append(f"z{frac.numerator}/{frac.denominator}")
    return "".join(tokens)


# Token scanner for one ABC measure (non-header music bar)
_BAR_TOKEN_RE = re.compile(
    r'"[^"]*"'                                     # chord symbol / annotation
    r'|\{[^}]*\}'                                  # grace notes
    r'|\[[A-Za-z]:[^\]]*\]'                        # inline field [K:...], [V:...], [M:...]
    r'|![^!]+!'                                    # decoration !fermata! !p!
    r'|\(\d+(?::\d+(?::\d+)?)?'                    # tuplet marker (3 or (3:2:3
    r'|\[(?:[\^=_]*[A-Ga-g][,\']*)+](?:\d*(?:/\d*)?)'  # chord [CEG]2
    r'|(?:[\^=_]*[A-Ga-g][,\']*|[zZxX])(?:\d*(?:/\d*)?)'  # single note or rest
    r'|[<>-]+'                                     # broken rhythm / tie
    r'|[()]'                                       # slur
)


def _measure_bar_duration(bar_text: str) -> Fraction:
    """Compute the exact rhythmic length of a single ABC bar in units of L:."""
    total = Fraction(0, 1)
    tuplet_rem = 0
    tuplet_ratio = Fraction(1, 1)

    for m in _BAR_TOKEN_RE.finditer(bar_text):
        tok = m.group(0)
        if tok.startswith(('"', "{", "!", "(", ")")) and not (tok.startswith("(") and len(tok) > 1 and tok[1].isdigit()):
            continue
        if tok.startswith("[") and len(tok) > 2 and tok[2] == ":":
            continue
        if tok in ("-", "<", ">", "<<", ">>"):
            continue

        # Tuplet marker e.g. (3 or (3:2:3
        if tok.startswith("(") and len(tok) > 1 and tok[1].isdigit():
            parts = tok[1:].split(":")
            p = max(2, int(parts[0]))
            q = int(parts[1]) if len(parts) > 1 and parts[1].isdigit() else (2 if p in (3, 6) else 3)
            r = int(parts[2]) if len(parts) > 2 and parts[2].isdigit() else p
            tuplet_rem = r
            tuplet_ratio = Fraction(q, p)
            continue

        # Chord [CEG]dur or single note/rest
        if tok.startswith("["):
            close = tok.rfind("]")
            dur_str = tok[close + 1:] if close >= 0 else ""
        else:
            dm = re.search(r"(\d+(?:/\d*)?|/+\d*)$", tok)
            dur_str = dm.group(1) if dm else ""

        dur = _parse_abc_duration(dur_str)
        if tuplet_rem > 0:
            dur *= tuplet_ratio
            tuplet_rem -= 1
        total += dur

    return total


def repair_abc(raw_abc: str) -> Tuple[str, List[str]]:
    """
    Deterministic ABC 2.1 linter and auto-repair for both transcribed and LLM-generated ABC:
    - strips markdown fences and stray prose
    - ensures required X:, M:, L:, K: headers and normalizes key signatures ("D minor" -> "Dm")
    - ensures every [V:id] used in the body has a V:id declaration before K:
    - clamps out-of-range %%MIDI program numbers and fixes invalid R rests
    - pads short bars with exact z rests so abc2midi compiles cleanly on first try
    """
    repairs: List[str] = []
    txt = (raw_abc or "").strip()
    if not txt:
        raise ABCValidationError("ABC notation is empty")

    txt = txt.replace("\r\n", "\n").replace("\r", "\n")
    txt = _FENCE_RE.sub("", txt).strip()

    # Drop any leading prose before X: or T: or M:
    lines = txt.split("\n")
    start_idx = 0
    for i, ln in enumerate(lines):
        if re.match(r"^\s*(?:X:|T:|M:|L:|Q:|K:|V:|%%MIDI)", ln):
            start_idx = i
            break
    if start_idx > 0:
        lines = lines[start_idx:]
        repairs.append("Stripped leading non-ABC text")
    txt = "\n".join(lines).strip()

    if not _X_RE.search(txt):
        txt = "X:1\n" + txt
        repairs.append("Added missing X:1 header")

    if not _KEY_RE.search(txt):
        # Insert default K:C after last header line
        hdr_lines = txt.split("\n")
        ins = 0
        for i, ln in enumerate(hdr_lines):
            if re.match(r"^\s*(?:[XTMLQVCPZ]:|%%)", ln):
                ins = i + 1
            elif ln.strip():
                break
        hdr_lines.insert(ins, "K:C")
        txt = "\n".join(hdr_lines)
        repairs.append("Added missing K:C header")

    # Normalize K: header values (e.g. "D minor" -> "Dm")
    def _fix_key(match: re.Match[str]) -> str:
        orig = match.group(1).strip()
        norm = _normalize_key_value(orig)
        if norm != orig:
            repairs.append(f"Normalized K:{orig} -> K:{norm}")
        return f"K:{norm}"

    txt = _KEY_RE.sub(_fix_key, txt, count=1)

    # Clamp %%MIDI program values to 0..127
    def _fix_prog(match: re.Match[str]) -> str:
        val = int(match.group(1))
        clamped = max(0, min(127, val))
        if clamped != val:
            repairs.append(f"Clamped %%MIDI program {val} -> {clamped}")
        return f"%%MIDI program {clamped}"

    txt = _MIDI_PROG_RE.sub(_fix_prog, txt)

    # Ensure every [V:id] in body is declared before K:
    declared_voices = set(_VOICE_DECL_RE.findall(txt))
    used_voices = []
    for vid in _VOICE_BODY_RE.findall(txt):
        if vid not in used_voices:
            used_voices.append(vid)
    missing_voices = [vid for vid in used_voices if vid not in declared_voices]
    if missing_voices:
        k_match = _KEY_RE.search(txt)
        if k_match:
            decls = "\n".join(
                f'V:{vid} name="{vid}" clef={"bass" if "bass" in vid.lower() else ("perc" if "drum" in vid.lower() else "treble")}'
                for vid in missing_voices
            )
            txt = txt[:k_match.start()] + decls + "\n" + txt[k_match.start():]
            repairs.append(f"Declared missing voice(s): {', '.join(missing_voices)}")

    txt, drums_repaired = ensure_drum_maps(txt)
    if drums_repaired:
        repairs.append("Added standard drum/ghost-note maps")

    # Parse meter & unit length for bar-duration verification
    meter_m = _METER_RE.search(txt)
    unit_m = _UNIT_RE.search(txt)
    expected_bar: Fraction | None = None
    if meter_m:
        m_frac = Fraction(int(meter_m.group(1)), max(1, int(meter_m.group(2))))
        l_frac = Fraction(int(unit_m.group(1)), max(1, int(unit_m.group(2)))) if unit_m else Fraction(1, 8)
        expected_bar = m_frac / l_frac

    # Walk body lines after K: and repair stray syntax & short bars
    out_lines: List[str] = []
    seen_k = False
    padded_bars = 0
    stripped_blanks = 0
    for ln in txt.split("\n"):
        stripped = ln.strip()
        if not seen_k:
            out_lines.append(ln)
            if re.match(r"^K:\s*", stripped):
                seen_k = True
            continue

        # Blank lines after K: terminate a tune in abc2midi and drop trailing [V:...] voices.
        if not stripped:
            stripped_blanks += 1
            continue

        # Skip comments, directives, and pure field lines
        if stripped.startswith(("%", "w:", "W:", "V:", "Q:", "M:", "L:", "K:", "P:")) or re.match(r"^\[V:[^\]]+\]\s*$", stripped):
            out_lines.append(ln)
            continue

        # Fix common invalid rest syntax R4 -> z4 inside music lines
        fixed_ln = re.sub(r"(?<![A-Za-z])R(\d*(?:/\d*)?)", r"z\1", ln)
        if fixed_ln != ln:
            repairs.append("Replaced invalid R rest with z")
            ln = fixed_ln

        # Strip inline trailing % comment before checking bars, preserve it after
        comment_suffix = ""
        if "%" in ln and not stripped.startswith("%"):
            c_idx = ln.index("%")
            comment_suffix = " " + ln[c_idx:].strip()
            ln = ln[:c_idx].rstrip()

        if expected_bar is not None and "|" in ln:
            # Split preserving barlines (|, ||, |], |:, :|, ::)
            parts = re.split(r"(\|\]|\|\||\|:|:\||::|\|)", ln)
            rebuilt: List[str] = []
            for p_idx, part in enumerate(parts):
                if p_idx % 2 == 1:
                    rebuilt.append(part)
                    continue
                seg = part.strip()
                if not seg:
                    rebuilt.append(part)
                    continue
                # Skip pickup (anacrusis) or partial ending segments if first/last tiny bar? Only pad clearly incomplete full bars
                bar_len = _measure_bar_duration(seg)
                if bar_len > 0 and bar_len < expected_bar:
                    diff = expected_bar - bar_len
                    # Pad bars that have at least half a beat of music and are missing <= 75% of bar
                    if diff <= expected_bar * Fraction(3, 4):
                        pad = _format_rest_fraction(diff)
                        if pad:
                            seg = f"{seg} {pad}"
                            padded_bars += 1
                rebuilt.append(f" {seg} " if p_idx > 0 else f"{seg} ")
            ln = "".join(rebuilt).strip()

        out_lines.append((ln + comment_suffix).rstrip())

    if stripped_blanks > 0:
        repairs.append(f"Stripped {stripped_blanks} blank line(s) after K: so all voices stay active")
    if padded_bars > 0:
        repairs.append(f"Auto-padded {padded_bars} short bar(s) to match meter")

    return "\n".join(out_lines).strip() + "\n", repairs


def sanitize_abc(raw_abc: str) -> str:
    repaired, _ = repair_abc(raw_abc)
    return repaired


def extract_abc_title(abc_text: str, fallback: str = "Ambient ABC Session") -> str:
    m = _TITLE_RE.search(abc_text or "")
    if m:
        t = m.group(1).strip()
        if t:
            return t
    return fallback


def abc_to_midi(abc_text: str, out_mid_path: Path) -> None:
    abc2midi_exe = resolve_binary("abc2midi", "ABC2MIDI_BIN")
    if not abc2midi_exe:
        raise ABCValidationError("abc2midi binary not found in ./bin or PATH")

    out_mid_path.parent.mkdir(parents=True, exist_ok=True)
    abc_file = out_mid_path.with_suffix(".abc")

    # Prevent abc2midi from synthesizing a phantom robotic oom-pah gchord accompaniment track
    # whenever chord labels like "Abmaj9" or "Dm7" appear in multi-voice scores (unless explicitly enabled).
    render_abc = abc_text
    if "%%MIDI gchord" not in render_abc and "%%MIDI gchordon" not in render_abc:
        k_match = _KEY_RE.search(render_abc)
        if k_match:
            render_abc = render_abc[:k_match.end()] + "\n%%MIDI gchordoff" + render_abc[k_match.end():]
        else:
            render_abc = "%%MIDI gchordoff\n" + render_abc
        # In multi-voice ABC, abc2midi also needs %%MIDI gchordoff inside each [V:...] voice block
        render_abc = re.sub(r"(?m)^(\[V:[^\]]+\]\s*)$", r"\1\n%%MIDI gchordoff", render_abc)

    abc_file.write_text(render_abc, encoding="utf-8")

    if out_mid_path.exists():
        out_mid_path.unlink()

    cmd = [abc2midi_exe, str(abc_file), "-o", str(out_mid_path)]
    proc = subprocess.run(
        cmd,
        cwd=str(out_mid_path.parent),
        env=build_subprocess_env(),
        capture_output=True,
        text=True,
        timeout=30,
    )

    combined_out = (proc.stdout or "") + "\n" + (proc.stderr or "")
    has_fatal = "Error in line" in combined_out or "Fatal error" in combined_out
    if proc.returncode != 0 or not out_mid_path.exists() or out_mid_path.stat().st_size < 16:
        raise ABCValidationError(
            f"abc2midi failed (exit {proc.returncode})",
            stdout=(proc.stdout or "").strip(),
            stderr=(proc.stderr or "").strip(),
        )
    if has_fatal and "warning" not in combined_out.lower():
        raise ABCValidationError(
            "abc2midi reported syntax errors",
            stdout=(proc.stdout or "").strip(),
            stderr=(proc.stderr or "").strip(),
        )


def _extract_voice_bars(music_lines: List[str]) -> List[str]:
    """Extract ordered non-empty bar strings from a voice's music lines (stripping final |] and comments)."""
    bars: List[str] = []
    for ln in music_lines:
        s = ln.strip()
        if not s or s.startswith("%"):
            continue
        if "%" in s:
            s = s[:s.index("%")].strip()
        if not s:
            continue
        cleaned = s.replace("|]", "|").replace("||", "|").replace("|:", "|").replace(":|", "|")
        for seg in cleaned.split("|"):
            b = seg.strip()
            if b:
                bars.append(b)
    return bars


def ensure_abc_min_duration(
    abc_text: str,
    min_duration_sec: float,
    work_mid_path: Path,
) -> Tuple[str, float, bool]:
    """
    Deterministically guarantee that a multi-voice ABC 2.1 score renders to at least min_duration_sec
    by synchronously repeating the main musical body (preserving Intro and resolving Outro cadence)
    across all voices so every voice stays locked bar-for-bar.
    Returns (final_abc, rendered_duration_sec, was_extended).
    """
    abc_to_midi(abc_text, work_mid_path)
    mid = mido.MidiFile(str(work_mid_path))
    cur_dur = float(mid.length)
    target_sec = max(0.0, min(600.0, float(min_duration_sec or 0.0)))
    if target_sec <= 0.0 or cur_dur >= target_sec - 1.5 or cur_dur < 1.0:
        return abc_text, cur_dur, False

    k_match = _KEY_RE.search(abc_text)
    if not k_match:
        return abc_text, cur_dur, False

    header = abc_text[:k_match.end()].rstrip()
    body = abc_text[k_match.end():].strip()

    voice_splits = list(re.finditer(r"(?m)^\[V:[^\]]+\]\s*$", body))
    preamble = body[:voice_splits[0].start()].strip() if voice_splits else ""
    parsed_voices: List[Tuple[List[str], List[str]]] = []

    if voice_splits:
        for idx, m in enumerate(voice_splits):
            st = m.start()
            en = voice_splits[idx + 1].start() if idx + 1 < len(voice_splits) else len(body)
            chunk_lines = body[st:en].strip().split("\n")
            dir_lines: List[str] = []
            music_lines: List[str] = []
            for ln in chunk_lines:
                st_ln = ln.strip()
                if st_ln.startswith(("[V:", "%%MIDI", "V:", "Q:", "M:", "L:", "K:")):
                    dir_lines.append(ln)
                else:
                    music_lines.append(ln)
            bars = _extract_voice_bars(music_lines)
            if bars:
                parsed_voices.append((dir_lines, bars))
    else:
        lines = body.split("\n")
        dir_lines = [ln for ln in lines if ln.strip().startswith(("%%MIDI", "V:", "Q:", "M:", "L:", "K:"))]
        music_lines = [ln for ln in lines if ln not in dir_lines]
        bars = _extract_voice_bars(music_lines)
        if bars:
            parsed_voices.append((dir_lines, bars))

    if not parsed_voices:
        return abc_text, cur_dur, False

    min_bars = min(len(bars) for _, bars in parsed_voices)
    if min_bars < 2:
        return abc_text, cur_dur, False

    sec_per_bar = cur_dur / float(min_bars)
    need_bars = int(round(target_sec / max(0.25, sec_per_bar) + 0.5))
    if need_bars <= min_bars:
        return abc_text, cur_dur, False

    if min_bars >= 12:
        intro_n = 4
        outro_n = 2
    elif min_bars >= 6:
        intro_n = 0
        outro_n = 1
    else:
        intro_n = 0
        outro_n = 0

    body_len = max(1, min_bars - intro_n - outro_n)
    extra_needed = need_bars - min_bars
    extra_repeats = max(1, (extra_needed + body_len - 1) // body_len)
    extra_repeats = min(extra_repeats, 12)

    rebuilt_blocks: List[str] = []
    for dir_lines, bars in parsed_voices:
        intro = bars[:intro_n] if intro_n > 0 else []
        outro = bars[-outro_n:] if outro_n > 0 else []
        main_body = bars[intro_n:len(bars) - outro_n] if outro_n > 0 else bars[intro_n:]
        if not main_body:
            main_body = bars

        clean_body = list(main_body)
        if clean_body:
            clean_body[-1] = clean_body[-1].rstrip("-").strip()

        full_bars: List[str] = []
        full_bars.extend(intro)
        for rep in range(1 + extra_repeats):
            full_bars.extend(clean_body if rep < extra_repeats else main_body)
        full_bars.extend(outro)

        out_lines = list(dir_lines)
        for i in range(0, len(full_bars), 4):
            chunk = full_bars[i:i + 4]
            is_last = (i + 4) >= len(full_bars)
            suffix = " |]" if is_last else " |"
            out_lines.append(" | ".join(chunk) + suffix)
        rebuilt_blocks.append("\n".join(out_lines))

    if preamble:
        extended_abc = header + "\n" + preamble + "\n" + "\n".join(rebuilt_blocks) + "\n"
    else:
        extended_abc = header + "\n" + "\n".join(rebuilt_blocks) + "\n"

    try:
        abc_to_midi(extended_abc, work_mid_path)
        new_mid = mido.MidiFile(str(work_mid_path))
        return extended_abc, float(new_mid.length), True
    except Exception:
        abc_to_midi(abc_text, work_mid_path)
        return abc_text, cur_dur, False


def ensure_drum_maps(txt: str) -> Tuple[str, bool]:
    """Ensure every channel-10 drum voice block has K:C clef=perc and the standard + ghost drummap."""
    voice_splits = list(re.finditer(r"(?m)^\[V:[^\]]+\]\s*$", txt))
    if not voice_splits:
        return txt, False

    changed = False
    out_parts: List[str] = [txt[:voice_splits[0].start()]]
    for idx, m in enumerate(voice_splits):
        st = m.start()
        en = voice_splits[idx + 1].start() if idx + 1 < len(voice_splits) else len(txt)
        block = txt[st:en]
        lines = block.split("\n")
        has_ch10 = any(_MIDI_CH10_RE.match(ln) for ln in lines)
        if not has_ch10:
            out_parts.append(block)
            continue

        has_k_perc = any(re.match(r"^\s*K:\s*.*clef\s*=\s*perc", ln, re.IGNORECASE) for ln in lines[1:6])
        if not has_k_perc:
            lines.insert(1, "K:C clef=perc")
            changed = True

        mapped_letters: set[str] = set()
        ch10_idx = -1
        for i, ln in enumerate(lines):
            if _MIDI_CH10_RE.match(ln) and ch10_idx < 0:
                ch10_idx = i
            dm = _DRUMMAP_LINE_RE.match(ln)
            if dm:
                mapped_letters.add(dm.group(1))

        missing_lines = [
            f"%%MIDI drummap {letter} {note}"
            for letter, note in _STANDARD_DRUM_MAP
            if letter not in mapped_letters
        ]
        if missing_lines and ch10_idx >= 0:
            lines = lines[:ch10_idx + 1] + missing_lines + lines[ch10_idx + 1:]
            changed = True

        out_parts.append("\n".join(lines))

    return "".join(out_parts), changed


def _guess_pan(idx: int, total: int, is_drum: bool, program: int, name: str) -> float:
    low = name.lower()
    if is_drum or program in (32, 33, 34, 35, 43) or "bass" in low:
        return 0.0
    if "lead" in low or "melody" in low or "vocal" in low:
        return 0.0
    if total <= 1:
        return 0.0
    spread = [-0.28, 0.28, -0.45, 0.45, -0.18, 0.18, -0.35, 0.35]
    return spread[idx % len(spread)]


def infer_role(name: str, program: int, is_drum: bool, notes: List[NoteEvent]) -> str:
    """Infer a voice's musical role ('drums'|'bass'|'pad'|'counter'|'comping'|'lead')."""
    if is_drum:
        return "drums"
    low = (name or "").lower()
    if (32 <= program <= 39) or program == 43 or "bass" in low:
        return "bass"
    if (48 <= program <= 55) or (88 <= program <= 95) or "pad" in low:
        return "pad"
    if any(kw in low for kw in ("counter", "obbligato", "fill")):
        return "counter"

    if not notes:
        return "comping" if program in (0, 1, 2, 3, 4, 5, 6, 7, 11, 24, 25, 26, 27) else "lead"

    sorted_notes = sorted(notes, key=lambda n: n.start)
    clusters = 0
    last_start = -1.0
    for n in sorted_notes:
        if last_start < 0.0 or (n.start - last_start) > 0.045:
            clusters += 1
            last_start = n.start
    polyphony = len(sorted_notes) / max(1, clusters)
    if polyphony >= 2.0:
        return "comping"
    return "lead"


def _default_humanize(
    program: int,
    is_drum: bool,
    preserve_human_timing: bool = False,
    name: str = "",
    role: str = "",
    groove: dict | None = None,
) -> HumanizeConfig:
    if preserve_human_timing:
        return HumanizeConfig(
            enabled=True,
            chord_roll_ms=0.0,
            velocity_scale=1.0,
            cc11_swells=False,
            timing_jitter_ms=0.0,
            swing=0.5,
            feel_offset_ms=0.0,
            drift_ms=0.0,
            accent_strength=0.0,
            phrase_dynamics=False,
            legato=1.0,
            sustain_pedal=False,
            ghost_notes=False,
        )

    g = groove or {}
    swing = float(g.get("swing", 0.5))
    feel = str(g.get("feel", "normal")).lower()
    feel_mult = 0.5 if feel == "tight" else (1.5 if feel == "loose" else 1.0)

    low_name = (name or "").lower()
    is_soft = any(kw in low_name for kw in ("felt", "soft", "intimate"))
    eff_role = role or (
        "drums" if is_drum
        else ("pad" if (48 <= program <= 55 or 88 <= program <= 95)
              else ("comping" if program in (0, 1, 2, 3, 4, 5, 6, 7, 11, 24, 25, 26, 27) else "lead"))
    )

    if eff_role == "drums" or is_drum:
        return HumanizeConfig(
            enabled=True,
            chord_roll_ms=0.0,
            velocity_scale=0.72 if is_soft else 0.82,
            cc11_swells=False,
            timing_jitter_ms=2.0,
            swing=swing,
            feel_offset_ms=0.0,
            drift_ms=3.0 * feel_mult,
            accent_strength=0.6,
            phrase_dynamics=False,
            legato=1.0,
            sustain_pedal=False,
        )

    vel_scale = 0.72 if is_soft else 0.84

    if eff_role == "bass":
        return HumanizeConfig(
            enabled=True,
            chord_roll_ms=0.0,
            velocity_scale=vel_scale,
            cc11_swells=False,
            timing_jitter_ms=3.0,
            swing=swing,
            feel_offset_ms=-6.0,
            drift_ms=4.0 * feel_mult,
            accent_strength=0.4,
            phrase_dynamics=False,
            legato=0.92,
            sustain_pedal=False,
        )

    if eff_role == "pad":
        return HumanizeConfig(
            enabled=True,
            chord_roll_ms=0.0,
            velocity_scale=vel_scale,
            cc11_swells=True,
            timing_jitter_ms=3.0,
            swing=swing,
            feel_offset_ms=18.0,
            drift_ms=5.0 * feel_mult,
            accent_strength=0.15,
            phrase_dynamics=False,
            legato=1.0,
            sustain_pedal=False,
        )

    if eff_role == "comping" or (eff_role not in ("lead", "counter") and program in (0, 1, 2, 3, 4, 5, 6, 7, 11, 24, 25, 26, 27)):
        return HumanizeConfig(
            enabled=True,
            chord_roll_ms=14.0,
            velocity_scale=vel_scale,
            cc11_swells=False,
            timing_jitter_ms=3.0,
            swing=swing,
            feel_offset_ms=6.0,
            drift_ms=6.0 * feel_mult,
            accent_strength=0.4,
            phrase_dynamics=True,
            legato=0.9,
            sustain_pedal=(0 <= program <= 5),
        )

    is_sustained = (40 <= program <= 79)
    return HumanizeConfig(
        enabled=True,
        chord_roll_ms=0.0,
        velocity_scale=vel_scale,
        cc11_swells=is_sustained,
        timing_jitter_ms=3.0,
        swing=swing,
        feel_offset_ms=12.0,
        drift_ms=8.0 * feel_mult,
        accent_strength=0.35,
        phrase_dynamics=True,
        legato=1.0,
        sustain_pedal=False,
    )


def build_tempo_events(mid: mido.MidiFile) -> List[Tuple[int, int]]:
    """Collect sorted (abs_tick, tempo_us_per_beat) from Track 0 (and any tempo track)."""
    tempos: List[Tuple[int, int]] = [(0, 500000)]
    for tr in mid.tracks:
        abs_t = 0
        for msg in tr:
            abs_t += msg.time
            if msg.type == "set_tempo":
                tempos.append((abs_t, msg.tempo))
    tempos.sort(key=lambda x: x[0])
    # Deduplicate same-tick tempos keeping latest
    merged: List[Tuple[int, int]] = []
    for t_tick, tempo in tempos:
        if merged and merged[-1][0] == t_tick:
            merged[-1] = (t_tick, tempo)
        else:
            merged.append((t_tick, tempo))
    return merged


def tick_to_seconds_fn(ticks_per_beat: int, tempo_events: List[Tuple[int, int]]):
    """Build an exact piecewise-linear tick -> seconds converter across all tempo changes."""
    segments: List[Tuple[int, float, int]] = []  # (start_tick, start_sec, tempo)
    cur_tick = 0
    cur_sec = 0.0
    cur_tempo = tempo_events[0][1] if tempo_events else 500000
    segments.append((0, 0.0, cur_tempo))

    for t_tick, next_tempo in tempo_events:
        if t_tick > cur_tick:
            cur_sec += mido.tick2second(t_tick - cur_tick, ticks_per_beat, cur_tempo)
            cur_tick = t_tick
        cur_tempo = next_tempo
        if segments[-1][0] == cur_tick:
            segments[-1] = (cur_tick, cur_sec, cur_tempo)
        else:
            segments.append((cur_tick, cur_sec, cur_tempo))

    def convert(target_tick: int) -> float:
        chosen = segments[0]
        for seg in segments:
            if seg[0] <= target_tick:
                chosen = seg
            else:
                break
        return chosen[1] + mido.tick2second(target_tick - chosen[0], ticks_per_beat, chosen[2])

    return convert


def extract_notes_from_midi(mid_path: Path, tempo_override: List[Tuple[int, int]] | None = None) -> List[NoteEvent]:
    """Extract exact note events (start, end, pitch, velocity) in seconds using the full MIDI tempo map."""
    mid = mido.MidiFile(str(mid_path))
    tempos = tempo_override or build_tempo_events(mid)
    to_sec = tick_to_seconds_fn(mid.ticks_per_beat, tempos)

    active: Dict[Tuple[int, int], List[Tuple[float, int]]] = {}
    notes: List[NoteEvent] = []

    for tr in mid.tracks:
        abs_t = 0
        for msg in tr:
            abs_t += msg.time
            if msg.type == "note_on" and msg.velocity > 0:
                sec = to_sec(abs_t)
                active.setdefault((msg.channel, msg.note), []).append((sec, msg.velocity))
            elif msg.type == "note_off" or (msg.type == "note_on" and msg.velocity == 0):
                key = (msg.channel, msg.note)
                stack = active.get(key)
                if stack:
                    start_sec, vel = stack.pop(0)
                    end_sec = max(start_sec + 0.02, to_sec(abs_t))
                    notes.append(NoteEvent(pitch=msg.note, start=round(start_sec, 4), end=round(end_sec, 4), velocity=vel))

    max_sec = max((n.end for n in notes), default=0.5)
    for (_, pitch), stack in active.items():
        for start_sec, vel in stack:
            notes.append(NoteEvent(pitch=pitch, start=round(start_sec, 4), end=round(max(start_sec + 0.25, max_sec), 4), velocity=vel))

    notes.sort(key=lambda n: (n.start, n.pitch))
    return notes


def parse_midi_tracks(
    mid_path: Path,
    sound_lib: SoundLibrary,
    preserve_human_timing: bool = False,
    voice_meta: List[dict] | None = None,
    groove: dict | None = None,
) -> Tuple[List[TrackState], List[mido.MidiTrack], int]:
    """Parse raw MIDI (from abc2midi or direct audio transcription) into TrackState metadata and raw note-bearing MIDI tracks."""
    mid = mido.MidiFile(str(mid_path))
    tempos = build_tempo_events(mid)
    to_sec = tick_to_seconds_fn(mid.ticks_per_beat, tempos)

    raw_tracks: List[mido.MidiTrack] = []
    parsed_meta: List[dict] = []

    for idx, tr in enumerate(mid.tracks):
        has_notes = any(m.type == "note_on" and m.velocity > 0 for m in tr)
        if not has_notes:
            continue

        track_name = ""
        program = 0
        channels_seen: set[int] = set()
        for msg in tr:
            if msg.type == "track_name" and msg.name.strip():
                track_name = msg.name.strip()
            elif msg.type == "program_change":
                program = msg.program
                channels_seen.add(msg.channel)
            elif msg.type in ("note_on", "note_off"):
                channels_seen.add(msg.channel)

        is_drum = 9 in channels_seen
        if not track_name:
            if is_drum:
                track_name = "Drums"
            elif 0 <= program < len(GM_PROGRAM_NAMES):
                track_name = GM_PROGRAM_NAMES[program]
            else:
                track_name = f"Track {len(raw_tracks) + 1}"

        active: Dict[Tuple[int, int], List[Tuple[float, int]]] = {}
        notes: List[NoteEvent] = []
        abs_t = 0
        for msg in tr:
            abs_t += msg.time
            if msg.type == "note_on" and msg.velocity > 0:
                active.setdefault((msg.channel, msg.note), []).append((to_sec(abs_t), msg.velocity))
            elif msg.type == "note_off" or (msg.type == "note_on" and msg.velocity == 0):
                stack = active.get((msg.channel, msg.note))
                if stack:
                    st, vel = stack.pop(0)
                    notes.append(NoteEvent(pitch=msg.note, start=round(st, 4), end=round(max(st + 0.02, to_sec(abs_t)), 4), velocity=vel))

        notes.sort(key=lambda n: (n.start, n.pitch))
        raw_tracks.append(tr)
        parsed_meta.append(
            {
                "name": track_name,
                "program": program,
                "is_drum": is_drum,
                "notes": notes,
            }
        )

    total = len(parsed_meta)
    use_voice_meta = voice_meta is not None and len(voice_meta) == total
    states: List[TrackState] = []
    for t_id, meta in enumerate(parsed_meta):
        prog = meta["program"]
        is_drum = meta["is_drum"]
        name = voice_meta[t_id]["name"] if use_voice_meta else meta["name"]
        role = infer_role(name, prog, is_drum, meta["notes"])
        if hasattr(sound_lib, "resolve_sound"):
            sound_id = sound_lib.resolve_sound(prog, is_drum, name, role)
        else:
            sound_id = sound_lib.resolve_default_sound(prog, is_drum)
        states.append(
            TrackState(
                track_id=t_id,
                name=name,
                color=TRACK_COLORS[t_id % len(TRACK_COLORS)],
                original_program=prog,
                is_drum=is_drum,
                sound_id=sound_id,
                transpose=0,
                gain_db=0.0,
                pan=_guess_pan(t_id, total, is_drum, prog, name),
                muted=False,
                solo=False,
                humanize=_default_humanize(
                    prog,
                    is_drum,
                    preserve_human_timing=preserve_human_timing,
                    name=name,
                    role=role,
                    groove=groove,
                ),
                notes=meta["notes"],
            )
        )

    return states, raw_tracks, mid.ticks_per_beat
