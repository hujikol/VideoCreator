#!/usr/bin/env python3
"""Generate SFZ instrument definitions for VSCO-2 CE WAV sample folders."""
from __future__ import annotations

import argparse
from collections import defaultdict
from dataclasses import dataclass
from pathlib import Path
import re
from typing import Dict, List, Optional, Tuple

import librosa
import numpy as np
import soundfile as sf

_NOTE_PART_RE = re.compile(r"^([A-Ga-g])([#b]?)(-?\d)$")
_NOTE_FALLBACK_RE = re.compile(r"(?<![A-Za-z])([A-Ga-g])([#b]?)(-?\d)(?=_|\.|$)")
_VEL_NUM_RE = re.compile(r"(?:^|_)v(\d+)(?:_|\.|$)", re.IGNORECASE)
_RR_RE = re.compile(r"(?:^|_)rr(\d+)(?:_|\.|$)", re.IGNORECASE)
_TRAILING_RR_RE = re.compile(r"_(\d+)$")

_SEMITONES = {
    "C": 0,
    "D": 2,
    "E": 4,
    "F": 5,
    "G": 7,
    "A": 9,
    "B": 11,
}

_DYN_RANK = {
    "pp": 1,
    "p": 2,
    "soft": 2,
    "mp": 3,
    "mf": 4,
    "med": 4,
    "f": 5,
    "loud": 5,
    "ff": 6,
}

_TARGET_FAMILIES: Dict[str, List[str]] = {
    "Strings": [
        "Cello Section",
        "Harp",
        "Solo Contrabass",
        "Solo Violin",
        "Viola Section",
        "Violin Section",
    ],
    "Woodwinds": [
        "Bassoon",
        "Clarinet",
        "Flute",
        "Oboe",
        "Piccolo",
    ],
    "Brass": [
        "F Horn",
        "Tenor Trombone",
        "Trumpet",
        "Tuba",
    ],
    "Percussion": [
        "Glock",
        "Marimba",
        "Timpani",
        "Xylo",
    ],
    "Keys": [
        "Upright Piano",
        "Organ",
    ],
}

_SHORT_ARTIC_KEYWORDS = ("pizz", "stac", "spic", "short", "glock", "marimba", "xylo")

_EXPECTED_LOWEST_MIDI: Dict[str, int] = {
    "Cello Section": 36,
    "Viola Section": 48,
    "Violin Section": 55,
    "Solo Violin": 55,
    "Solo Contrabass": 28,
    "Harp": 24,
    "Flute": 60,
    "Piccolo": 74,
    "Oboe": 58,
    "Clarinet": 50,
    "Bassoon": 34,
    "Trumpet": 52,
    "F Horn": 34,
    "Tenor Trombone": 34,
    "Tuba": 28,
    "Glock": 79,
    "Marimba": 45,
    "Xylo": 65,
}


@dataclass
class ArticPlan:
    family: str
    instrument: str
    artic: str
    sample_dir: Path
    parsed: List[SampleMeta]
    offset: int


@dataclass
class SampleMeta:
    path: Path
    filename: str
    parsed_midi: int
    vel_rank: int
    rr_rank: int


def _note_to_midi(letter: str, acc: str, octave: int) -> int:
    semi = _SEMITONES[letter.upper()]
    if acc == "#":
        semi += 1
    elif acc == "b":
        semi -= 1
    return (octave + 1) * 12 + semi


def parse_sample_filename(wav_path: Path) -> Optional[SampleMeta]:
    stem = wav_path.stem
    parts = stem.split("_")

    parsed_midi: Optional[int] = None
    for part in parts:
        m = _NOTE_PART_RE.match(part)
        if m:
            parsed_midi = _note_to_midi(m.group(1), m.group(2), int(m.group(3)))
            break

    if parsed_midi is None:
        fm = _NOTE_FALLBACK_RE.search(stem)
        if fm:
            parsed_midi = _note_to_midi(fm.group(1), fm.group(2), int(fm.group(3)))

    if parsed_midi is None:
        return None

    vel_rank = 1
    vm = _VEL_NUM_RE.search(stem)
    if vm:
        vel_rank = int(vm.group(1))
    else:
        for part in parts:
            low = part.lower()
            if low in _DYN_RANK:
                vel_rank = _DYN_RANK[low]
                break

    rr_rank = 1
    rrm = _RR_RE.search(stem)
    if rrm:
        rr_rank = int(rrm.group(1))
    else:
        tm = _TRAILING_RR_RE.search(stem)
        if tm:
            # Ensure trailing digits aren't a note's octave or velocity
            last_part = parts[-1]
            if last_part.isdigit():
                rr_rank = int(last_part)

    return SampleMeta(
        path=wav_path,
        filename=wav_path.name,
        parsed_midi=parsed_midi,
        vel_rank=vel_rank,
        rr_rank=rr_rank,
    )


def _read_mono_segment(wav_path: Path, max_sec: float = 1.0) -> Tuple[np.ndarray, int]:
    info = sf.info(str(wav_path))
    frames = max(1, int(round(max_sec * info.samplerate)))
    data, sr = sf.read(str(wav_path), frames=frames, dtype="float32", always_2d=True)
    mono = np.mean(data, axis=1).astype(np.float32)
    return mono, int(sr)


def _estimate_octave_offset(samples: List[SampleMeta], instrument_name: str) -> int:
    if "timpani" in instrument_name.lower():
        return 0
    ordered = sorted(samples, key=lambda s: (s.parsed_midi, s.vel_rank, s.rr_rank))
    mid_sample = ordered[len(ordered) // 2]
    try:
        y, sr = _read_mono_segment(mid_sample.path, max_sec=1.0)
        if sr != 22050 and y.size > 0:
            y = librosa.resample(y, orig_sr=sr, target_sr=22050)
            sr = 22050
        if y.size < 2048 or float(np.max(np.abs(y))) < 1e-4:
            return 0
        f0, voiced_flag, _ = librosa.pyin(y, fmin=30.0, fmax=2000.0, sr=sr)
        if f0 is None or voiced_flag is None:
            return 0
        valid = f0[voiced_flag & np.isfinite(f0)]
        if valid.size == 0:
            return 0
        est_hz = float(np.median(valid))
        if est_hz <= 0:
            return 0
        midi_est = float(librosa.hz_to_midi(est_hz))
        oct_diff = int(round((midi_est - mid_sample.parsed_midi) / 12.0))
        oct_diff = max(-2, min(2, oct_diff))
        return oct_diff * 12
    except Exception:
        return 0


def _layer_rms(layer_samples: List[SampleMeta]) -> float:
    vals: List[float] = []
    for s in layer_samples[:4]:
        try:
            y, _ = _read_mono_segment(s.path, max_sec=0.5)
            if y.size > 0:
                vals.append(float(np.sqrt(np.mean(y * y))))
        except Exception:
            pass
    return float(np.mean(vals)) if vals else 0.0


def parse_artic_folder(
    family: str,
    instrument: str,
    artic: str,
    sample_dir: Path,
) -> Optional[ArticPlan]:
    wavs = sorted(sample_dir.glob("*.wav"))
    if not wavs:
        return None

    parsed: List[SampleMeta] = []
    for w in wavs:
        meta = parse_sample_filename(w)
        if meta is not None:
            parsed.append(meta)

    if not parsed:
        print(f"  [SKIP] {family}/{instrument}/{artic}: 0 parseable note filenames ({len(wavs)} wavs)")
        return None

    offset = _estimate_octave_offset(parsed, instrument)
    return ArticPlan(
        family=family,
        instrument=instrument,
        artic=artic,
        sample_dir=sample_dir,
        parsed=parsed,
        offset=offset,
    )


def apply_octave_consensus(instrument: str, plans: List[ArticPlan]) -> None:
    if not plans:
        return
    shifted_mins = sorted(min(s.parsed_midi for s in p.parsed) + p.offset for p in plans)
    median_min = shifted_mins[len(shifted_mins) // 2]

    for p in plans:
        raw_min = min(s.parsed_midi for s in p.parsed)
        cur_min = raw_min + p.offset
        if abs(cur_min - median_min) >= 10:
            shift = 12 * int(round((median_min - cur_min) / 12.0))
            if shift != 0:
                old_off = p.offset
                p.offset += shift
                print(f"  [FIX] {instrument}/{p.artic} offset {old_off:+d} -> {p.offset:+d} (min {cur_min} -> {raw_min + p.offset}, median {median_min})")

    expected = _EXPECTED_LOWEST_MIDI.get(instrument)
    if expected is not None:
        new_mins = sorted(min(s.parsed_midi for s in p.parsed) + p.offset for p in plans)
        new_median = new_mins[len(new_mins) // 2]
        if abs(new_median - expected) > 10:
            shift = 12 * int(round((expected - new_median) / 12.0))
            if shift != 0:
                print(f"  [WARN] {instrument} median lowest MIDI {new_median} far from expected {expected}; shifting all by {shift:+d}")
                for p in plans:
                    p.offset += shift


def write_sfz_plan(
    vsco_root: Path,
    programs_dir: Path,
    plan: ArticPlan,
) -> Path:
    parsed = plan.parsed
    offset = plan.offset
    instrument = plan.instrument
    artic = plan.artic
    sample_dir = plan.sample_dir

    # Group by velocity rank and ensure louder samples map to higher velocities
    by_vel: Dict[int, List[SampleMeta]] = defaultdict(list)
    for s in parsed:
        by_vel[s.vel_rank].append(s)

    vel_keys = sorted(by_vel.keys())
    if len(vel_keys) > 1:
        rms_low = _layer_rms(by_vel[vel_keys[0]])
        rms_high = _layer_rms(by_vel[vel_keys[-1]])
        if rms_low > rms_high * 1.05:
            vel_keys.reverse()

    num_layers = len(vel_keys)
    vel_ranges: Dict[int, Tuple[int, int]] = {}
    for idx, vk in enumerate(vel_keys):
        lo = 1 if idx == 0 else ((idx * 127) // num_layers) + 1
        hi = 127 if idx == num_layers - 1 else (((idx + 1) * 127) // num_layers)
        vel_ranges[vk] = (lo, max(lo, hi))

    # Apply octave offset and collect sorted unique roots
    shifted_roots = sorted({max(0, min(127, s.parsed_midi + offset)) for s in parsed})
    key_ranges: Dict[int, Tuple[int, int]] = {}
    for i, root in enumerate(shifted_roots):
        if len(shifted_roots) == 1:
            lokey, hikey = 0, 127
        else:
            lokey = 0 if i == 0 else ((shifted_roots[i - 1] + root) // 2) + 1
            hikey = 127 if i == len(shifted_roots) - 1 else (root + shifted_roots[i + 1]) // 2
            lokey = min(lokey, root)
            hikey = max(hikey, root)
        key_ranges[root] = (lokey, hikey)

    # Group by (shifted_root, vel_rank) -> sorted by rr_rank
    cells: Dict[Tuple[int, int], List[SampleMeta]] = defaultdict(list)
    for s in parsed:
        root = max(0, min(127, s.parsed_midi + offset))
        cells[(root, s.vel_rank)].append(s)

    rel_sample_dir = sample_dir.relative_to(vsco_root).as_posix().rstrip("/") + "/"
    low_art = f"{instrument} {artic}".lower()
    release = 0.2 if any(kw in low_art for kw in _SHORT_ARTIC_KEYWORDS) else 0.45

    lines = [
        "<control>",
        f"default_path=../{rel_sample_dir}",
        "",
        "<global>",
        f"ampeg_release={release}",
        "",
    ]

    for root in shifted_roots:
        lokey, hikey = key_ranges[root]
        present_vks = [vk for vk in vel_keys if (root, vk) in cells]
        n_present = len(present_vks)
        for idx, vk in enumerate(present_vks):
            group = cells[(root, vk)]
            group.sort(key=lambda s: (s.rr_rank, s.filename))
            lovel = 1 if idx == 0 else ((idx * 127) // n_present) + 1
            hivel = 127 if idx == n_present - 1 else (((idx + 1) * 127) // n_present)
            hivel = max(lovel, hivel)
            seq_len = len(group)
            for rr_idx, s in enumerate(group, start=1):
                rr_part = f" seq_length={seq_len} seq_position={rr_idx}" if seq_len > 1 else ""
                lines.append(
                    f"<region> lokey={lokey} hikey={hikey} pitch_keycenter={root} "
                    f"lovel={lovel} hivel={hivel}{rr_part} sample={s.filename}"
                )

    programs_dir.mkdir(parents=True, exist_ok=True)
    out_sfz = programs_dir / f"{instrument} - {artic}.sfz"
    out_sfz.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(
        f"  [OK] {out_sfz.name}: {len(parsed)} samples, {len(shifted_roots)} keys "
        f"({shifted_roots[0]}..{shifted_roots[-1]}), {num_layers} vel layer(s), octave_offset={offset:+d}"
    )
    return out_sfz


def generate_all(vsco_root: Path) -> List[Path]:
    programs_dir = vsco_root / "Programs"
    generated: List[Path] = []
    for family, instruments in _TARGET_FAMILIES.items():
        fam_dir = vsco_root / family
        if not fam_dir.is_dir():
            print(f"[WARN] Missing family folder: {fam_dir}")
            continue
        for inst in instruments:
            inst_dir = fam_dir / inst
            if not inst_dir.is_dir():
                print(f"[WARN] Missing instrument folder: {inst_dir}")
                continue
            direct_wavs = list(inst_dir.glob("*.wav"))
            plans: List[ArticPlan] = []
            if direct_wavs:
                plan = parse_artic_folder(family, inst, "main", inst_dir)
                if plan:
                    plans.append(plan)
            for sub in sorted(inst_dir.iterdir()):
                if not sub.is_dir():
                    continue
                if sub.name.lower() in (".git", "temp"):
                    continue
                plan = parse_artic_folder(family, inst, sub.name, sub)
                if plan:
                    plans.append(plan)

            apply_octave_consensus(inst, plans)
            for plan in plans:
                generated.append(write_sfz_plan(vsco_root, programs_dir, plan))
    return generated


def main() -> int:
    default_root = Path(__file__).resolve().parents[1] / "sounds" / "sfz" / "vsco2-ce"
    parser = argparse.ArgumentParser(description="Generate SFZ files for VSCO-2 CE sample folders.")
    parser.add_argument("--root", type=Path, default=default_root, help="Path to vsco2-ce root directory")
    args = parser.parse_args()

    vsco_root = args.root.resolve()
    if not vsco_root.is_dir():
        print(f"ERROR: vsco2-ce directory not found: {vsco_root}")
        return 1

    print(f"Scanning VSCO-2 CE samples under {vsco_root} ...")
    generated = generate_all(vsco_root)
    print(f"Generated {len(generated)} SFZ file(s) in {vsco_root / 'Programs'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
