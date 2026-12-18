from __future__ import annotations

import threading
from pathlib import Path
from typing import Dict, List, Optional

from .config import BASE_DIR, SFZ_DIR, SOUNDFONTS_DIR
from .models import SoundEntry

GM_PROGRAM_NAMES: List[str] = [
    "Acoustic Grand Piano", "Bright Acoustic Piano", "Electric Grand Piano", "Honky-tonk Piano",
    "Electric Piano 1", "Electric Piano 2", "Harpsichord", "Clavinet",
    "Celesta", "Glockenspiel", "Music Box", "Vibraphone",
    "Marimba", "Xylophone", "Tubular Bells", "Dulcimer",
    "Drawbar Organ", "Percussive Organ", "Rock Organ", "Church Organ",
    "Reed Organ", "Accordion", "Harmonica", "Tango Accordion",
    "Acoustic Guitar (nylon)", "Acoustic Guitar (steel)", "Electric Guitar (jazz)", "Electric Guitar (clean)",
    "Electric Guitar (muted)", "Overdriven Guitar", "Distortion Guitar", "Guitar Harmonics",
    "Acoustic Bass", "Electric Bass (finger)", "Electric Bass (pick)", "Fretless Bass",
    "Slap Bass 1", "Slap Bass 2", "Synth Bass 1", "Synth Bass 2",
    "Violin", "Viola", "Cello", "Contrabass",
    "Tremolo Strings", "Pizzicato Strings", "Orchestral Harp", "Timpani",
    "String Ensemble 1", "String Ensemble 2", "Synth Strings 1", "Synth Strings 2",
    "Choir Aahs", "Voice Oohs", "Synth Choir", "Orchestra Hit",
    "Trumpet", "Trombone", "Tuba", "Muted Trumpet",
    "French Horn", "Brass Section", "Synth Brass 1", "Synth Brass 2",
    "Soprano Sax", "Alto Sax", "Tenor Sax", "Baritone Sax",
    "Oboe", "English Horn", "Bassoon", "Clarinet",
    "Piccolo", "Flute", "Recorder", "Pan Flute",
    "Blown Bottle", "Shakuhachi", "Whistle", "Ocarina",
    "Lead 1 (square)", "Lead 2 (sawtooth)", "Lead 3 (calliope)", "Lead 4 (chiff)",
    "Lead 5 (charang)", "Lead 6 (voice)", "Lead 7 (fifths)", "Lead 8 (bass + lead)",
    "Pad 1 (new age)", "Pad 2 (warm)", "Pad 3 (polysynth)", "Pad 4 (choir)",
    "Pad 5 (bowed)", "Pad 6 (metallic)", "Pad 7 (halo)", "Pad 8 (sweep)",
    "FX 1 (rain)", "FX 2 (soundtrack)", "FX 3 (crystal)", "FX 4 (atmosphere)",
    "FX 5 (brightness)", "FX 6 (goblins)", "FX 7 (echoes)", "FX 8 (sci-fi)",
    "Sitar", "Banjo", "Shamisen", "Koto",
    "Kalimba", "Bagpipe", "Fiddle", "Shanai",
    "Tinkle Bell", "Agogo", "Steel Drums", "Woodblock",
    "Taiko Drum", "Melodic Tom", "Synth Drum", "Reverse Cymbal",
    "Guitar Fret Noise", "Breath Noise", "Seashore", "Bird Tweet",
    "Telephone Ring", "Helicopter", "Applause", "Gunshot",
]

GM_DRUM_KITS: List[tuple[int, str]] = [
    (0, "Standard Kit"),
    (8, "Room Kit"),
    (16, "Power Kit"),
    (24, "Electronic Kit"),
    (32, "Jazz Kit"),
    (40, "Brush Kit"),
    (48, "Orchestra Kit"),
]


class SoundLibrary:
    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._sfz_entries: List[SoundEntry] = []
        self._sf2_entries: List[SoundEntry] = []
        self._by_id: Dict[str, SoundEntry] = {}
        self._soundfont_files: List[Path] = []
        self.rescan()

    def rescan(self) -> Dict[str, int]:
        sfz_list: List[SoundEntry] = []
        sf2_list: List[SoundEntry] = []
        by_id: Dict[str, SoundEntry] = {}

        if SFZ_DIR.exists():
            for sfz_path in sorted(SFZ_DIR.rglob("*.sfz")):
                # Skip hidden / git metadata / macOS resource forks
                rel = sfz_path.relative_to(SFZ_DIR)
                rel_posix = rel.as_posix()
                low_parts = [part.lower() for part in rel.parts]
                if any(part.startswith(".") for part in rel.parts):
                    continue
                # Skip internal #include SFZ sub-modules (not standalone playable instruments)
                if any(p in ("modules", "mappings", "includes", "maps") for p in low_parts[:-1]):
                    continue
                category = rel.parts[0] if len(rel.parts) > 1 else "sfz"
                sid = f"sfz:{rel_posix}"
                entry = SoundEntry(
                    id=sid,
                    engine="sfizz",
                    name=f"{category} — {sfz_path.stem}",
                    category=category,
                    path=sfz_path.relative_to(BASE_DIR).as_posix(),
                    is_drum=("drum" in rel_posix.lower() or "kit" in sfz_path.stem.lower()),
                )
                sfz_list.append(entry)
                by_id[sid] = entry

        sf_files: List[Path] = []
        if SOUNDFONTS_DIR.exists():
            for ext in ("*.sf2", "*.sf3"):
                sf_files.extend(SOUNDFONTS_DIR.glob(ext))
        # Sort so GeneralUser-GS comes first, then MuseScore_General, then alphabetical
        def _sf_priority(p: Path) -> tuple[int, str]:
            low = p.name.lower()
            if "generaluser" in low:
                return (0, low)
            if "musescore" in low:
                return (1, low)
            return (2, low)

        sf_files = sorted(sf_files, key=_sf_priority)

        for sf_path in sf_files:
            sf_rel = sf_path.relative_to(BASE_DIR).as_posix()
            sf_name = sf_path.name
            sf_stem = sf_path.stem
            for prog_idx, prog_name in enumerate(GM_PROGRAM_NAMES):
                sid = f"sf2:{sf_name}:prog:{prog_idx}"
                entry = SoundEntry(
                    id=sid,
                    engine="fluidsynth",
                    name=f"[FluidSynth] {prog_idx}: {prog_name} ({sf_stem})",
                    category=f"FluidSynth · {sf_stem}",
                    soundfont=sf_rel,
                    program=prog_idx,
                    is_drum=False,
                )
                sf2_list.append(entry)
                by_id[sid] = entry

            for drum_prog, drum_name in GM_DRUM_KITS:
                sid = f"sf2:{sf_name}:drum:{drum_prog}"
                entry = SoundEntry(
                    id=sid,
                    engine="fluidsynth",
                    name=f"[FluidSynth Drum] {drum_prog}: {drum_name} ({sf_stem})",
                    category=f"FluidSynth Drums · {sf_stem}",
                    soundfont=sf_rel,
                    program=drum_prog,
                    is_drum=True,
                )
                sf2_list.append(entry)
                by_id[sid] = entry

        with self._lock:
            self._sfz_entries = sfz_list
            self._sf2_entries = sf2_list
            self._by_id = by_id
            self._soundfont_files = sf_files

        return {
            "sfz_count": len(sfz_list),
            "soundfont_count": len(sf_files),
            "total_sounds": len(sfz_list) + len(sf2_list),
        }

    def list_all(self) -> List[SoundEntry]:
        with self._lock:
            return list(self._sfz_entries) + list(self._sf2_entries)

    def counts(self) -> Dict[str, int]:
        with self._lock:
            return {
                "sfz_count": len(self._sfz_entries),
                "soundfont_count": len(self._soundfont_files),
                "total_sounds": len(self._sfz_entries) + len(self._sf2_entries),
            }

    def get(self, sound_id: str) -> Optional[SoundEntry]:
        with self._lock:
            return self._by_id.get(sound_id)

    def _find_sfz(self, folder_hint: str, name_hints: List[str] | None = None) -> Optional[SoundEntry]:
        with self._lock:
            matches = [e for e in self._sfz_entries if folder_hint.lower() in e.id.lower()]
        if not matches:
            return None
        if name_hints:
            for hint in name_hints:
                for m in matches:
                    if hint.lower() in m.id.lower():
                        return m
        return matches[0]

    def resolve_default_sound(self, program: int, is_drum: bool) -> str:
        """Smart auto-mapper picking the best local SFZ hero instrument, falling back to FluidSynth."""
        if is_drum:
            sfz = self._find_sfz("virtuosity_drums", ["gm", "kit", "standard"])
            if sfz:
                return sfz.id
            with self._lock:
                if self._soundfont_files:
                    return f"sf2:{self._soundfont_files[0].name}:drum:40"
            return "sf2:missing:drum:40"

        if program in (0, 1, 2):
            sfz = self._find_sfz("SalamanderGrandPiano", ["salamander", "16", "48"])
            if sfz:
                return sfz.id
        elif program in (4, 5):
            sfz = self._find_sfz("jRhodes3d", ["st.sfz", "stereo", "jrhodes3d"])
            if sfz:
                return sfz.id
        elif program in (26, 27):
            sfz = self._find_sfz("black-and-green-guitars", ["07-black_twang", "04-green_twang", "twang", "hollow", "clean", "jazz"])
            if sfz:
                return sfz.id
        elif program in (32, 43):
            sfz = self._find_sfz("sneakybass", ["02-sneakybass_pluck", "pluck", "pizz", "upright", "arco"])
            if sfz:
                return sfz.id
        elif program in (64, 65, 66, 67):
            sfz = self._find_sfz("weresax", ["tenor", "alto", "weresax"])
            if sfz:
                return sfz.id
        elif program in (40, 41, 42, 48, 49, 73):
            sfz = self._find_sfz("vsco2-ce", [GM_PROGRAM_NAMES[program].split()[0]])
            if sfz:
                return sfz.id

        prog_clamped = max(0, min(127, int(program)))
        with self._lock:
            if self._soundfont_files:
                return f"sf2:{self._soundfont_files[0].name}:prog:{prog_clamped}"
            if self._sfz_entries:
                return self._sfz_entries[0].id
        return f"sf2:missing:prog:{prog_clamped}"
