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
        return self._find_sfz_where(folder_hint, must=[], prefer=name_hints)

    def _find_sfz_where(
        self,
        folder_hint: str,
        must: List[str],
        prefer: List[str] | None = None,
        exclude: List[str] | None = None,
    ) -> Optional[SoundEntry]:
        with self._lock:
            matches = [
                e for e in self._sfz_entries
                if folder_hint.lower() in e.id.lower()
                and all(m.lower() in e.id.lower() for m in must)
            ]
        if not matches:
            return None
        if exclude:
            filtered = [e for e in matches if not any(ex.lower() in e.id.lower() for ex in exclude)]
            if filtered:
                matches = filtered
        if prefer:
            for hint in prefer:
                for m in matches:
                    if hint.lower() in m.id.lower():
                        return m
        return matches[0]

    def _pick_vsco(self, instrument: str, name_low: str = "") -> Optional[SoundEntry]:
        must = [f"{instrument} -"]
        if "pizz" in name_low:
            prefer = ["pizzT", "Pizz", "pizz"]
            exclude = None
        elif "trem" in name_low:
            prefer = ["Trem", "trem"]
            exclude = None
        elif any(k in name_low for k in ("staccato", "stac", "spic")):
            prefer = ["spic", "Spic", "stac", "Stacc", "Stac"]
            exclude = None
        elif "mute" in name_low:
            prefer = ["mute", "harmonM", "straightM"]
            exclude = None
        else:
            prefer = [
                "susvib", "susVib", "SusVib", "Arco Vib", "susLong",
                "sus.sfz", "Sus.sfz", "Vib", "vib", "expvib", "susNV", "SusNV", "main",
            ]
            exclude = ["pizz", "trem", "stac", "spic", "mute", "harmon", "straight"]
        return self._find_sfz_where("vsco2-ce", must=must, prefer=prefer, exclude=exclude)

    def _sf2_prog(self, program: int) -> str:
        prog_clamped = max(0, min(127, int(program)))
        with self._lock:
            if self._soundfont_files:
                return f"sf2:{self._soundfont_files[0].name}:prog:{prog_clamped}"
            if self._sfz_entries:
                return self._sfz_entries[0].id
        return f"sf2:missing:prog:{prog_clamped}"

    def _sf2_drum(self, kit_prog: int) -> str:
        with self._lock:
            if self._soundfont_files:
                return f"sf2:{self._soundfont_files[0].name}:drum:{kit_prog}"
        return f"sf2:missing:drum:{kit_prog}"

    def resolve_sound(self, program: int, is_drum: bool, name: str = "", role: str = "") -> str:
        """Role- and voice-name-aware sound picker; name keywords win over GM program."""
        low = (name or "").lower()

        if is_drum:
            if "brush" in low or program == 40:
                return self._sf2_drum(40)
            if any(k in low for k in ("electronic", "808", "trap", "synth")) or program in (24, 25):
                return self._sf2_drum(24)
            if any(k in low for k in ("orchestra", "timpani")):
                return self._sf2_drum(48)
            if any(k in low for k in ("lofi", "lo-fi", "boom", "vintage")):
                sfz = self._find_sfz("virtuosity_drums", ["08-vintage-mic", "vintage"])
                if sfz:
                    return sfz.id
            sfz = self._find_sfz("virtuosity_drums", ["01-basic-kit", "basic-kit", "gm", "kit", "standard"])
            if sfz:
                return sfz.id
            return self._sf2_drum(40)

        # Keys
        if any(k in low for k in ("rhodes", "electric piano", "e.piano", "wurl")) or " ep" in low or low.strip() == "ep":
            sfz = self._find_sfz("jRhodes3d", ["st.sfz", "stereo", "jrhodes3d"])
            return sfz.id if sfz else self._sf2_prog(4)
        if "piano" in low:
            sfz = self._find_sfz("SalamanderGrandPiano", ["salamander", "16", "48"])
            return sfz.id if sfz else self._sf2_prog(0)

        # Guitars
        if any(k in low for k in ("nylon", "classical guitar", "bossa")):
            return self._sf2_prog(24)
        if any(k in low for k in ("muted guitar", "staccato guitar", "chop", "funk guitar")) or (
            "guitar" in low and any(k in low for k in ("muted", "staccato", "funk"))
        ):
            sfz = self._find_sfz("black-and-green-guitars", ["08-black_staccato", "staccato"])
            return sfz.id if sfz else self._sf2_prog(28)
        if any(k in low for k in ("jazz guitar", "hollow")):
            sfz = self._find_sfz("black-and-green-guitars", ["07-black_twang", "black_twang"])
            return sfz.id if sfz else self._sf2_prog(26)
        if any(k in low for k in ("clean guitar", "twang", "electric guitar")) or ("guitar" in low and "clean" in low):
            sfz = self._find_sfz("black-and-green-guitars", ["04-green_twang", "green_twang"])
            return sfz.id if sfz else self._sf2_prog(27)

        # Bass
        if any(k in low for k in ("arco bass", "contrabass")):
            sfz = self._pick_vsco("Solo Contrabass", low)
            return sfz.id if sfz else self._sf2_prog(43)
        if any(k in low for k in ("upright", "double bass", "acoustic bass", "pizz bass")) or (
            "bass" in low and "pizz" in low
        ):
            sfz = self._find_sfz("sneakybass", ["02-sneakybass_pluck", "pluck", "pizz"])
            return sfz.id if sfz else self._sf2_prog(32)
        if "fretless" in low:
            return self._sf2_prog(35)
        if any(k in low for k in ("electric bass", "finger bass", "fingered bass")) or ("bass" in low and "finger" in low):
            return self._sf2_prog(33)
        if "synth bass" in low:
            return self._sf2_prog(38)

        # Sax
        if "sax" in low:
            sfz = self._find_sfz("weresax", ["Sax.sfz", "tenor", "alto", "weresax"])
            return sfz.id if sfz else self._sf2_prog(program if 64 <= program <= 67 else 66)

        # Brass
        if any(k in low for k in ("muted trumpet", "harmon")):
            return self._sf2_prog(59)
        if "trumpet" in low:
            sfz = self._pick_vsco("Trumpet", low)
            return sfz.id if sfz else self._sf2_prog(56)
        if "trombone" in low:
            sfz = self._pick_vsco("Tenor Trombone", low)
            return sfz.id if sfz else self._sf2_prog(57)
        if "tuba" in low:
            sfz = self._pick_vsco("Tuba", low)
            return sfz.id if sfz else self._sf2_prog(58)
        if "horn" in low:
            sfz = self._pick_vsco("F Horn", low)
            return sfz.id if sfz else self._sf2_prog(60)

        # Strings (check specific articulations and sections before generic)
        if "trem" in low:
            if "cello" in low:
                sfz = self._pick_vsco("Cello Section", low)
            elif "viola" in low:
                sfz = self._pick_vsco("Viola Section", low)
            elif "solo violin" in low:
                sfz = self._pick_vsco("Solo Violin", low)
            else:
                sfz = self._pick_vsco("Violin Section", low)
            return sfz.id if sfz else self._sf2_prog(44)
        if "pizz" in low:
            if "cello" in low:
                sfz = self._pick_vsco("Cello Section", low)
            elif "viola" in low:
                sfz = self._pick_vsco("Viola Section", low)
            elif "solo violin" in low:
                sfz = self._pick_vsco("Solo Violin", low)
            else:
                sfz = self._pick_vsco("Violin Section", low)
            return sfz.id if sfz else self._sf2_prog(45)
        if "string ensemble" in low or (
            "strings" in low and not any(k in low for k in ("violin", "viola", "cello"))
        ):
            return self._sf2_prog(48)
        if "violins" in low or "violin section" in low:
            sfz = self._pick_vsco("Violin Section", low)
            return sfz.id if sfz else self._sf2_prog(48)
        if "violin" in low:
            sfz = self._pick_vsco("Solo Violin", low)
            return sfz.id if sfz else self._sf2_prog(40)
        if "viola" in low:
            sfz = self._pick_vsco("Viola Section", low)
            return sfz.id if sfz else self._sf2_prog(41)
        if "cello" in low:
            sfz = self._pick_vsco("Cello Section", low)
            return sfz.id if sfz else self._sf2_prog(42)
        if "harp" in low:
            sfz = self._pick_vsco("Harp", low)
            return sfz.id if sfz else self._sf2_prog(46)

        # Winds, Mallets, Color
        if "timpani" in low:
            return self._sf2_prog(47)
        if "flute" in low:
            sfz = self._pick_vsco("Flute", low)
            return sfz.id if sfz else self._sf2_prog(73)
        if "piccolo" in low:
            sfz = self._pick_vsco("Piccolo", low)
            return sfz.id if sfz else self._sf2_prog(72)
        if "clarinet" in low:
            sfz = self._pick_vsco("Clarinet", low)
            return sfz.id if sfz else self._sf2_prog(71)
        if "oboe" in low:
            sfz = self._pick_vsco("Oboe", low)
            return sfz.id if sfz else self._sf2_prog(68)
        if "bassoon" in low:
            sfz = self._pick_vsco("Bassoon", low)
            return sfz.id if sfz else self._sf2_prog(70)
        if "glock" in low:
            sfz = self._pick_vsco("Glock", low)
            return sfz.id if sfz else self._sf2_prog(9)
        if "marimba" in low:
            sfz = self._pick_vsco("Marimba", low)
            return sfz.id if sfz else self._sf2_prog(12)
        if "xylo" in low:
            sfz = self._pick_vsco("Xylo", low)
            return sfz.id if sfz else self._sf2_prog(13)
        if "vibes" in low or "vibraphone" in low:
            return self._sf2_prog(11)
        if "celesta" in low:
            return self._sf2_prog(8)
        if "pad" in low:
            return self._sf2_prog(89)
        if "choir" in low:
            return self._sf2_prog(52)

        return self.resolve_default_sound(program, is_drum)

    def resolve_default_sound(self, program: int, is_drum: bool) -> str:
        """Smart auto-mapper picking the best local SFZ hero instrument, falling back to FluidSynth."""
        if is_drum:
            if program == 40:
                return self._sf2_drum(40)
            sfz = self._find_sfz("virtuosity_drums", ["01-basic-kit", "basic-kit", "gm", "kit", "standard"])
            if sfz:
                return sfz.id
            return self._sf2_drum(40)

        if program in (0, 1, 2):
            sfz = self._find_sfz("SalamanderGrandPiano", ["salamander", "16", "48"])
            if sfz:
                return sfz.id
        elif program in (4, 5):
            sfz = self._find_sfz("jRhodes3d", ["st.sfz", "stereo", "jrhodes3d"])
            if sfz:
                return sfz.id
        elif program == 9:
            sfz = self._pick_vsco("Glock")
            if sfz:
                return sfz.id
        elif program == 12:
            sfz = self._pick_vsco("Marimba")
            if sfz:
                return sfz.id
        elif program == 13:
            sfz = self._pick_vsco("Xylo")
            if sfz:
                return sfz.id
        elif program in (26, 27):
            sfz = self._find_sfz("black-and-green-guitars", ["07-black_twang", "04-green_twang", "twang", "hollow", "clean", "jazz"])
            if sfz:
                return sfz.id
        elif program == 32:
            sfz = self._find_sfz("sneakybass", ["02-sneakybass_pluck", "pluck", "pizz", "upright", "arco"])
            if sfz:
                return sfz.id
        elif program == 40:
            sfz = self._pick_vsco("Solo Violin")
            if sfz:
                return sfz.id
        elif program == 41:
            sfz = self._pick_vsco("Viola Section")
            if sfz:
                return sfz.id
        elif program == 42:
            sfz = self._pick_vsco("Cello Section")
            if sfz:
                return sfz.id
        elif program == 43:
            sfz = self._pick_vsco("Solo Contrabass")
            if sfz:
                return sfz.id
        elif program == 44:
            sfz = self._pick_vsco("Violin Section", "trem")
            if sfz:
                return sfz.id
        elif program == 45:
            sfz = self._pick_vsco("Violin Section", "pizz")
            if sfz:
                return sfz.id
        elif program == 46:
            sfz = self._pick_vsco("Harp")
            if sfz:
                return sfz.id
        elif program == 56:
            sfz = self._pick_vsco("Trumpet")
            if sfz:
                return sfz.id
        elif program == 57:
            sfz = self._pick_vsco("Tenor Trombone")
            if sfz:
                return sfz.id
        elif program == 58:
            sfz = self._pick_vsco("Tuba")
            if sfz:
                return sfz.id
        elif program == 60:
            sfz = self._pick_vsco("F Horn")
            if sfz:
                return sfz.id
        elif program in (64, 65, 66, 67):
            sfz = self._find_sfz("weresax", ["Sax.sfz", "tenor", "alto", "weresax"])
            if sfz:
                return sfz.id
        elif program == 68:
            sfz = self._pick_vsco("Oboe")
            if sfz:
                return sfz.id
        elif program == 70:
            sfz = self._pick_vsco("Bassoon")
            if sfz:
                return sfz.id
        elif program == 71:
            sfz = self._pick_vsco("Clarinet")
            if sfz:
                return sfz.id
        elif program == 72:
            sfz = self._pick_vsco("Piccolo")
            if sfz:
                return sfz.id
        elif program == 73:
            sfz = self._pick_vsco("Flute")
            if sfz:
                return sfz.id

        return self._sf2_prog(program)
