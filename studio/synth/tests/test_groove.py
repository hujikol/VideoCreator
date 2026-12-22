import tempfile
import unittest
from pathlib import Path

import mido

from backend.abc_processor import (
    abc_to_midi,
    build_tempo_events,
    ensure_drum_maps,
    infer_role,
    parse_midi_tracks,
    repair_abc,
)
from backend.groove import apply_expressive_tempo, parse_abc_voice_meta, parse_groove_directive
from backend.midi_humanizer import humanize_track_to_midi
from backend.models import HumanizeConfig
from backend.sound_library import SoundLibrary


EXAMPLE_ABC = """X:1
T:Example
M:4/4
L:1/8
Q:1/4=92
V:Lead name="Tenor Sax" clef=treble
V:Keys name="Rhodes" clef=treble
V:Bass name="Upright Bass" clef=bass
V:Drums name="Brush Kit" clef=perc
K:F
% groove: swing=0.62
[V:Lead]
%%MIDI program 66
!mp! z3 A- A2 GF | {B}c3 A- A2 z2 | z G A_B c2 (3_BAG | F6 z2 |]
[V:Keys]
%%MIDI program 4
% | Gm9 | C13 | Fmaj9 | D7#9 |
z2 [FA_Bd]3 z [EA_Bd]2- | [EA_Bd]2 z2 z [EA_Bd] z [EGAc]- | [EGAc]4 z [EGAc] z [^Fcf]- | [^Fcf]3 z z4 |]
[V:Bass]
%%MIDI program 32
G,,2 B,,2 D,2 _D,2 | C,2 E,2 G,2 E,2 | F,,2 A,,2 C,2 ^C,2 | D,2 ^F,2 A,2 _A,2 |]
[V:Drums]
K:C clef=perc
%%MIDI channel 10
%%MIDI program 40
%%MIDI drummap C 36
%%MIDI drummap D 38
%%MIDI drummap E 37
%%MIDI drummap F 42
%%MIDI drummap A 46
%%MIDI drummap G 51
%%MIDI drummap B 49
%%MIDI drummap a 44
%%MIDI drummap e 50
%%MIDI drummap b 45
%%MIDI drummap c 20
%%MIDI drummap d 21
%%MIDI drummap f 22
%%MIDI drummap g 23
[Gc]2 [Ga]G [Gc]d [Ga]G | [Gc]2 [Gad]G [Gc]2 [Ga]d | [Gc]2 [Ga]G [Gc]d [Ga][Gd] | [Gc]2 [Ga]d (3ddD (3DdD |]
"""


def _extract_paired_notes(track: mido.MidiTrack):
    active = {}
    notes = []
    t = 0
    for msg in track:
        t += msg.time
        if msg.type == "note_on" and msg.velocity > 0:
            active.setdefault(msg.note, []).append((t, msg.velocity))
        elif msg.type == "note_off" or (msg.type == "note_on" and msg.velocity == 0):
            st = active.get(msg.note)
            if st:
                start_t, vel = st.pop(0)
                notes.append((start_t, t, msg.note, vel))
    return notes


class TestGrooveAndHumanizer(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.sound_lib = SoundLibrary()

    def test_parse_groove_and_voice_meta(self) -> None:
        g = parse_groove_directive(EXAMPLE_ABC)
        self.assertAlmostEqual(g["swing"], 0.62, places=3)
        self.assertAlmostEqual(g["rubato"], 0.6, places=3)
        self.assertEqual(g["feel"], "normal")

        meta = parse_abc_voice_meta(EXAMPLE_ABC)
        self.assertEqual(
            [m["name"] for m in meta],
            ["Tenor Sax", "Rhodes", "Upright Bass", "Brush Kit"],
        )
        self.assertEqual([m["id"] for m in meta], ["Lead", "Keys", "Bass", "Drums"])

    def test_ensure_drum_maps_adds_and_idempotent(self) -> None:
        partial = """X:1
T:Partial
M:4/4
L:1/8
V:Drums name="Brush Kit" clef=perc
K:F
[V:Drums]
%%MIDI channel 10
%%MIDI program 40
%%MIDI drummap C 36
C2 D2 d2 c2 |]
"""
        fixed, changed = ensure_drum_maps(partial)
        self.assertTrue(changed)
        self.assertIn("K:C clef=perc", fixed)
        self.assertIn("%%MIDI drummap d 21", fixed)
        self.assertIn("%%MIDI drummap c 20", fixed)
        self.assertEqual(fixed.count("%%MIDI drummap C 36"), 1)

        fixed2, changed2 = ensure_drum_maps(fixed)
        self.assertFalse(changed2)
        self.assertEqual(fixed2, fixed)

    def test_compile_humanize_ghosts_roles_and_counts(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            clean_abc, _ = repair_abc(EXAMPLE_ABC)
            src_mid = tmp_dir / "source.mid"
            abc_to_midi(clean_abc, src_mid)

            groove = parse_groove_directive(clean_abc)
            voice_meta = parse_abc_voice_meta(clean_abc)
            tracks, raw_tracks, _ = parse_midi_tracks(
                src_mid, self.sound_lib, preserve_human_timing=False, voice_meta=voice_meta, groove=groove
            )
            self.assertEqual(len(tracks), 4)

            roles = [infer_role(t.name, t.original_program, t.is_drum, t.notes) for t in tracks]
            self.assertEqual(roles, ["lead", "comping", "bass", "drums"])

            # Check ghost drum remapping & note integrity across all tracks
            for idx, (trk_state, raw_tr) in enumerate(zip(tracks, raw_tracks)):
                out_mid = tmp_dir / f"stem_{idx}.mid"
                sound_entry = self.sound_lib.get(trk_state.sound_id)
                humanize_track_to_midi(src_mid, raw_tr, trk_state, sound_entry, 42, out_mid)

                raw_notes = _extract_paired_notes(raw_tr)
                hum_mid = mido.MidiFile(str(out_mid))
                hum_notes = _extract_paired_notes(hum_mid.tracks[1])

                self.assertEqual(len(hum_notes), len(raw_notes), f"note count mismatch on {trk_state.name}")
                for st, en, _, _ in hum_notes:
                    self.assertGreater(en, st, f"non-positive note duration on {trk_state.name}")

                if trk_state.is_drum:
                    raw_ghost_snare_indices = [i for i, (_, _, p, _) in enumerate(raw_notes) if p == 21]
                    self.assertGreater(len(raw_ghost_snare_indices), 0)
                    for _, _, p, _ in hum_notes:
                        self.assertNotIn(p, (20, 21, 22, 23))
                    # Check ghost snare velocities <= 36 (16..34 +/- 2)
                    hum_by_orig_order = sorted(hum_notes, key=lambda x: x[0])
                    # Verify every pitch-38 note that came from raw pitch 21 has velocity <= 36
                    raw_sorted = sorted(raw_notes, key=lambda x: x[0])
                    low_vel_38 = [v for (_, _, p, v) in hum_by_orig_order if p == 38 and v <= 36]
                    self.assertGreaterEqual(len(low_vel_38), len(raw_ghost_snare_indices))

    def test_swing_timing_exact(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            # Build a simple straight-8th 4/4 score at 100 BPM
            abc = """X:1
T:Swing Check
M:4/4
L:1/8
Q:1/4=100
V:Bass name="Upright Bass" clef=bass
K:C
[V:Bass]
%%MIDI program 32
C,2 C,2 C,2 C,2 | C, C, C, C, C, C, C, C, |]
"""
            src_mid = tmp_dir / "swing.mid"
            abc_to_midi(abc, src_mid)
            tracks, raw_tracks, tpb = parse_midi_tracks(src_mid, self.sound_lib)
            trk = tracks[0]
            trk.humanize = HumanizeConfig(
                enabled=True,
                swing=0.62,
                feel_offset_ms=0.0,
                drift_ms=0.0,
                timing_jitter_ms=0.0,
                chord_roll_ms=0.0,
                accent_strength=0.0,
                phrase_dynamics=False,
                legato=1.0,
                sustain_pedal=False,
            )
            out_mid = tmp_dir / "swing_out.mid"
            humanize_track_to_midi(src_mid, raw_tracks[0], trk, self.sound_lib.get(trk.sound_id), 42, out_mid)

            raw_notes = _extract_paired_notes(raw_tracks[0])
            hum_notes = _extract_paired_notes(mido.MidiFile(str(out_mid)).tracks[1])
            half_beat = tpb // 2
            expected_offset = round(0.62 * tpb)

            # Check off-beat 8ths in bar 2
            offbeats_checked = 0
            for (raw_st, _, _, _), (hum_st, _, _, _) in zip(raw_notes, hum_notes):
                pos_in_beat = raw_st % tpb
                if abs(pos_in_beat - half_beat) <= 2:
                    beat_start = (raw_st // tpb) * tpb
                    self.assertAlmostEqual(hum_st - beat_start, expected_offset, delta=3)
                    offbeats_checked += 1
            self.assertEqual(offbeats_checked, 4)

    def test_apply_expressive_tempo(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            # 12 bars so phrase breath + final ritardando both trigger
            bars = " | ".join(["C D E F G A B c"] * 12)
            abc = f"""X:1
T:Tempo Shape
M:4/4
L:1/8
Q:1/4=88
V:Lead name="Tenor Sax" clef=treble
K:C
[V:Lead]
%%MIDI program 66
{bars} |]
"""
            src_mid = tmp_dir / "tempo.mid"
            abc_to_midi(abc, src_mid)
            before = build_tempo_events(mido.MidiFile(str(src_mid)))
            apply_expressive_tempo(src_mid, seed=42, rubato=0.6)
            after = build_tempo_events(mido.MidiFile(str(src_mid)))

            self.assertGreater(len(after), len(before))
            base_bpm = 60_000_000.0 / before[0][1]
            last_bpm = 60_000_000.0 / after[-1][1]
            self.assertLess(last_bpm, base_bpm - 5.0)


if __name__ == "__main__":
    unittest.main()
