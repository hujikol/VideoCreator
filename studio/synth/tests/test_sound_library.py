import unittest

from backend.sound_library import SoundLibrary


class TestSoundLibraryResolver(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.lib = SoundLibrary()

    def test_role_and_name_resolution(self) -> None:
        # Brush Kit -> FluidSynth drum:40 even if program differs
        brush = self.lib.resolve_sound(0, True, name="Brush Kit", role="drums")
        self.assertTrue(brush.endswith(":drum:40"), brush)

        # Lo-Fi Kit -> virtuosity vintage mic
        lofi = self.lib.resolve_sound(0, True, name="Lo-Fi Kit", role="drums")
        self.assertIn("08-vintage-mic.sfz", lofi)

        # Default Jazz/Studio Kit -> virtuosity basic kit
        basic = self.lib.resolve_sound(0, True, name="Jazz Kit", role="drums")
        self.assertIn("01-basic-kit.sfz", basic)

        # Electronic kit -> drum:24
        elec = self.lib.resolve_sound(0, True, name="Electronic 808 Kit", role="drums")
        self.assertTrue(elec.endswith(":drum:24"), elec)

        # Felt Piano -> Salamander
        piano = self.lib.resolve_sound(0, False, name="Felt Piano", role="comping")
        self.assertIn("Salamander", piano)

        # Rhodes -> jRhodes3d
        rhodes = self.lib.resolve_sound(0, False, name="Warm Rhodes", role="comping")
        self.assertIn("jRhodes3d", rhodes)

        # Muted Guitar -> black_staccato (even if program=26)
        m_gtr = self.lib.resolve_sound(26, False, name="Muted Guitar", role="comping")
        self.assertIn("08-black_staccato", m_gtr)

        # Nylon Guitar -> GM 24 (even if program=26)
        nylon = self.lib.resolve_sound(26, False, name="Nylon Guitar", role="comping")
        self.assertTrue(nylon.endswith(":prog:24"), nylon)

        # Upright Bass -> sneakybass pluck
        ubass = self.lib.resolve_sound(32, False, name="Upright Bass", role="bass")
        self.assertIn("sneakybass_pluck", ubass)

        # Tenor Sax -> weresax Sax.sfz
        sax = self.lib.resolve_sound(66, False, name="Tenor Sax", role="lead")
        self.assertTrue(sax.endswith("weresax/Programs/Sax.sfz"), sax)

        # Muted Trumpet -> GM 59
        mtrp = self.lib.resolve_sound(56, False, name="Muted Trumpet", role="lead")
        self.assertTrue(mtrp.endswith(":prog:59"), mtrp)

        # Cello Section -> VSCO Cello Section susvib
        cello = self.lib.resolve_sound(42, False, name="Cello Section", role="counter")
        self.assertIn("Cello Section - susvib.sfz", cello)

        # Pizzicato Cello -> VSCO Cello Section pizzT
        pizz_cello = self.lib.resolve_sound(45, False, name="Pizzicato Cello", role="comping")
        self.assertIn("Cello Section - pizzT.sfz", pizz_cello)

        # String Ensemble -> GM 48
        str_ens = self.lib.resolve_sound(48, False, name="String Ensemble", role="pad")
        self.assertTrue(str_ens.endswith(":prog:48"), str_ens)

        # Flute -> VSCO Flute susvib
        flute = self.lib.resolve_sound(73, False, name="Flute", role="lead")
        self.assertIn("Flute - susvib.sfz", flute)

        # Timpani -> GM 47 (no VSCO SFZ)
        timp = self.lib.resolve_sound(47, False, name="Timpani", role="lead")
        self.assertTrue(timp.endswith(":prog:47"), timp)

    def test_vsco_missing_falls_back_to_gm(self) -> None:
        lib = SoundLibrary()
        # Strip all VSCO entries via monkeypatch
        lib._sfz_entries = [e for e in lib._sfz_entries if "vsco2-ce" not in e.id.lower()]
        lib._by_id = {e.id: e for e in lib._sfz_entries}

        cello = lib.resolve_sound(42, False, name="Cello Section")
        self.assertTrue(cello.endswith(":prog:42"), cello)

        flute = lib.resolve_sound(73, False, name="Flute")
        self.assertTrue(flute.endswith(":prog:73"), flute)

        pizz = lib.resolve_sound(45, False, name="Pizzicato Strings")
        self.assertTrue(pizz.endswith(":prog:45"), pizz)

        trumpet = lib.resolve_sound(56, False, name="Trumpet")
        self.assertTrue(trumpet.endswith(":prog:56"), trumpet)


if __name__ == "__main__":
    unittest.main()
