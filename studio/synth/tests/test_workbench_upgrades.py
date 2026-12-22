import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import mido

from backend import job_manager as jm_mod
from backend import stem_renderer as sr_mod
from backend.abc_processor import _default_humanize
from backend.midi_humanizer import humanize_track_to_midi
from backend.models import (
    HumanizeConfig,
    JobState,
    MasteringConfig,
    NoteEvent,
    RemixRequest,
    SoundEntry,
    TrackPatchRequest,
    TrackState,
)


class TestWorkbenchUpgrades(unittest.TestCase):
    def test_default_humanize_preserves_timing_with_sustain_pedal(self):
        piano_h = _default_humanize(program=0, is_drum=False, preserve_human_timing=True)
        self.assertTrue(piano_h.enabled)
        self.assertFalse(piano_h.sustain_pedal)
        self.assertEqual(piano_h.timing_jitter_ms, 0.0)
        self.assertEqual(piano_h.drift_ms, 0.0)
        self.assertEqual(piano_h.velocity_scale, 1.0)
        self.assertEqual(piano_h.swing, 0.5)

        comp_piano_h = _default_humanize(program=0, is_drum=False, preserve_human_timing=False)
        self.assertTrue(comp_piano_h.sustain_pedal)

        bass_h = _default_humanize(program=32, is_drum=False, preserve_human_timing=False)
        self.assertFalse(bass_h.sustain_pedal)

    def test_sustain_pedal_caps_max_hold_duration(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp_p = Path(tmp)
            tpb = 480
            tempo = 500000  # 120 BPM (2 beats/sec -> 960 ticks/sec)
            src = mido.MidiFile(type=1, ticks_per_beat=tpb)
            t0 = mido.MidiTrack()
            t0.append(mido.MetaMessage("time_signature", numerator=4, denominator=4, time=0))
            t0.append(mido.MetaMessage("set_tempo", tempo=tempo, time=0))
            t0.append(mido.MetaMessage("end_of_track", time=0))
            src.tracks.append(t0)

            events = []
            # 3-note chords at 0s, 1s, 2s, 3s
            for sec in (0, 1, 2, 3):
                st = sec * 960
                en = st + 480
                for pitch in (60, 64, 67):
                    events.append((st, 1, mido.Message("note_on", channel=0, note=pitch, velocity=80, time=0)))
                    events.append((en, 0, mido.Message("note_off", channel=0, note=pitch, velocity=0, time=0)))
            # Single-note passage from 4s through 18s (15s span without any chord cluster)
            for sec in range(4, 18):
                st = sec * 960
                en = st + 720
                events.append((st, 1, mido.Message("note_on", channel=0, note=60 + (sec % 5), velocity=75, time=0)))
                events.append((en, 0, mido.Message("note_off", channel=0, note=60 + (sec % 5), velocity=0, time=0)))
            events.sort(key=lambda x: (x[0], x[1]))

            raw = mido.MidiTrack()
            last = 0
            for tk, _, msg in events:
                raw.append(msg.copy(time=tk - last))
                last = tk
            raw.append(mido.MetaMessage("end_of_track", time=0))
            src.tracks.append(raw)

            src_path = tmp_p / "src.mid"
            out_path = tmp_p / "out.mid"
            src.save(str(src_path))

            ts = TrackState(
                track_id=0,
                name="Piano",
                color="#fff",
                original_program=0,
                is_drum=False,
                sound_id="piano",
                humanize=HumanizeConfig(enabled=True, sustain_pedal=True, timing_jitter_ms=0.0, drift_ms=0.0),
            )
            sal_entry = SoundEntry(
                id="sfz:SalamanderGrandPiano/Salamander Grand Piano V3.sfz",
                engine="sfizz",
                name="Salamander Grand Piano",
                category="piano",
                path="sounds/sfz/SalamanderGrandPiano/Salamander Grand Piano V3.sfz",
            )
            humanize_track_to_midi(src_path, raw, ts, sal_entry, 42, out_path)
            out_mid = mido.MidiFile(str(out_path))

            cc_at_zero = {
                (m.control, m.value)
                for m in out_mid.tracks[1]
                if m.type == "control_change" and m.time == 0
            }
            for cc in (20, 21, 22):
                self.assertIn((cc, 0), cc_at_zero)

            self.assertEqual(out_mid.tracks[1][-1].type, "end_of_track")
            self.assertEqual(out_mid.tracks[1][-2].type, "marker")
            self.assertEqual(out_mid.tracks[1][-2].text, "tail_end")
            self.assertGreater(out_mid.tracks[1][-2].time, 0)

            cur_sec = 0.0
            pedal_down_at = None
            holds = []
            for msg in out_mid.tracks[1]:
                cur_sec += mido.tick2second(msg.time, tpb, tempo)
                if msg.type == "control_change" and msg.control == 64:
                    if msg.value >= 64 and pedal_down_at is None:
                        pedal_down_at = cur_sec
                    elif msg.value < 64 and pedal_down_at is not None:
                        holds.append(cur_sec - pedal_down_at)
                        pedal_down_at = None
            self.assertGreaterEqual(len(holds), 4)
            self.assertLessEqual(max(holds), 2.6)

    def test_render_stem_timeout_raises_stem_render_error_and_cleans_partial_wav(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp_p = Path(tmp)
            stem_mid = tmp_p / "track_0.mid"
            stem_wav = tmp_p / "track_0.wav"
            fake_sfz = tmp_p / "piano.sfz"
            stem_mid.write_bytes(b"")
            stem_wav.write_bytes(b"partial")
            fake_sfz.write_text("", encoding="utf-8")

            se = SoundEntry(
                id="sfz:piano.sfz",
                engine="sfizz",
                name="Test Piano",
                category="piano",
                path=str(fake_sfz),
            )
            with (
                mock.patch.object(sr_mod, "resolve_binary", return_value="sfizz_render"),
                mock.patch.object(sr_mod, "BASE_DIR", tmp_p),
                mock.patch.object(
                    sr_mod.subprocess,
                    "run",
                    side_effect=subprocess.TimeoutExpired(cmd="sfizz_render", timeout=300),
                ) as mock_run,
            ):
                with self.assertRaises(sr_mod.StemRenderError) as ctx:
                    sr_mod.render_stem(stem_mid, stem_wav, se, "hash123")

            self.assertIn("--use-eot", mock_run.call_args[0][0])
            self.assertIn("timed out", str(ctx.exception).lower())
            self.assertFalse(stem_wav.exists())

    def test_drum_ghost_notes_injected_softly(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp_p = Path(tmp)
            src = mido.MidiFile(type=1, ticks_per_beat=480)
            t0 = mido.MidiTrack()
            t0.append(mido.MetaMessage("time_signature", numerator=4, denominator=4, time=0))
            t0.append(mido.MetaMessage("set_tempo", tempo=500000, time=0))
            t0.append(mido.MetaMessage("end_of_track", time=0))
            src.tracks.append(t0)

            raw = mido.MidiTrack()
            # Kick on beat 1 and beat 3 across 2 bars (no snares yet)
            for bar in range(2):
                base = bar * 1920
                raw.append(mido.Message("note_on", channel=9, note=36, velocity=96, time=0 if bar == 0 else 480))
                raw.append(mido.Message("note_off", channel=9, note=36, velocity=0, time=120))
                raw.append(mido.Message("note_on", channel=9, note=36, velocity=92, time=840))
                raw.append(mido.Message("note_off", channel=9, note=36, velocity=0, time=120))
                del base
            raw.append(mido.MetaMessage("end_of_track", time=360))
            src.tracks.append(raw)

            src_path = tmp_p / "src.mid"
            out_path = tmp_p / "out.mid"
            src.save(str(src_path))

            ts = TrackState(
                track_id=0,
                name="Drums",
                color="#fff",
                original_program=0,
                is_drum=True,
                sound_id="gm_drums",
                humanize=HumanizeConfig(enabled=True, ghost_notes=True, timing_jitter_ms=0.0, drift_ms=0.0),
            )
            humanize_track_to_midi(src_path, raw, ts, None, 42, out_path)
            out_mid = mido.MidiFile(str(out_path))
            ghosts = [
                m for m in out_mid.tracks[1] if m.type == "note_on" and m.velocity > 0 and m.note == 38
            ]
            self.assertGreaterEqual(len(ghosts), 1)
            for g in ghosts:
                self.assertLessEqual(g.velocity, 34)

    def test_list_jobs_sorts_newest_and_strips_notes(self):
        with tempfile.TemporaryDirectory() as tmp:
            jobs_dir = Path(tmp)
            for jid, upd in [("old_job", "2026-01-01T00:00:00+00:00"), ("new_job", "2026-12-01T00:00:00+00:00")]:
                jd = jobs_dir / jid
                jd.mkdir()
                st = JobState(
                    job_id=jid,
                    title=jid,
                    abc="X:1\nT:Test\nK:C\nC2",
                    audio_url=f"/api/jobs/{jid}/audio",
                    tracks=[
                        TrackState(
                            track_id=0,
                            name="Piano",
                            color="#fff",
                            sound_id="s1",
                            notes=[NoteEvent(pitch=60, start=0.0, end=0.5, velocity=80)],
                        )
                    ],
                    created_at=upd,
                    updated_at=upd,
                )
                (jd / "state.json").write_text(st.model_dump_json(), encoding="utf-8")

            mgr = jm_mod.JobManager(sound_lib=mock.Mock())
            with mock.patch.object(jm_mod, "JOBS_DIR", jobs_dir):
                listed = mgr.list_jobs(limit=10)
            self.assertEqual([j.job_id for j in listed], ["new_job", "old_job"])
            self.assertEqual(listed[0].tracks[0].notes, [])

    def test_noop_patch_track_and_remix_skip_mix_and_master(self):
        with tempfile.TemporaryDirectory() as tmp:
            jobs_dir = Path(tmp)
            jid = "noop_job"
            jd = jobs_dir / jid
            jd.mkdir()
            (jd / "stems").mkdir()
            (jd / "master.wav").write_bytes(b"wav")
            st = JobState(
                job_id=jid,
                title=jid,
                abc="X:1\nT:Test\nK:C\nC2",
                version=100,
                audio_url=f"/api/jobs/{jid}/audio?v=100",
                mastering=MasteringConfig(preset="jazz_club", reverb_wet=0.26, room_size=0.52, warmth_db=-3.0),
                tracks=[
                    TrackState(
                        track_id=0,
                        name="Piano",
                        color="#fff",
                        sound_id="s1",
                        gain_db=0.0,
                        pan=0.0,
                        muted=False,
                        solo=False,
                    )
                ],
                created_at="2026-12-01T00:00:00+00:00",
                updated_at="2026-12-01T00:00:00+00:00",
            )
            (jd / "state.json").write_text(st.model_dump_json(), encoding="utf-8")

            mgr = jm_mod.JobManager(sound_lib=mock.Mock())
            with (
                mock.patch.object(jm_mod, "JOBS_DIR", jobs_dir),
                mock.patch.object(jm_mod, "mix_and_master", return_value=10.0) as mock_mix,
            ):
                same_patch = mgr.patch_track(
                    jid,
                    0,
                    TrackPatchRequest(gain_db=0.0, pan=0.0, muted=False, solo=False),
                )
                self.assertEqual(same_patch.version, 100)
                mock_mix.assert_not_called()

                same_remix = mgr.remix_job(
                    jid,
                    RemixRequest(preset="jazz_club", reverb_wet=0.26, room_size=0.52, warmth_db=-3.0),
                )
                self.assertEqual(same_remix.version, 100)
                mock_mix.assert_not_called()

                changed_patch = mgr.patch_track(jid, 0, TrackPatchRequest(gain_db=1.5))
                self.assertNotEqual(changed_patch.version, 100)
                self.assertAlmostEqual(changed_patch.tracks[0].gain_db, 1.5)
                mock_mix.assert_called_once()


if __name__ == "__main__":
    unittest.main()
