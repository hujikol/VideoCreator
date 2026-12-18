package imagery

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"videocreator/studio/internal/config"
)

func TestCoverCropJPEGAndChannelBrandOverlay(t *testing.T) {
	cfg, _ := config.Load("e:\\VideoCreator")
	tmp := t.TempDir()

	// Create a synthetic 2000x1000 source artwork PNG.
	artPath := filepath.Join(tmp, "art.png")
	src := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 2000; x++ {
			src.Set(x, y, color.RGBA{R: 25, G: 35, B: 75, A: 255})
		}
	}
	f, err := os.Create(artPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, src)
	_ = f.Close()

	croppedPath := filepath.Join(tmp, "cover.jpg")
	if err := CoverCropJPEG(artPath, 1920, 1080, croppedPath); err != nil {
		t.Fatalf("CoverCropJPEG failed: %v", err)
	}
	cf, err := os.Open(croppedPath)
	if err != nil {
		t.Fatal(err)
	}
	defer cf.Close()
	img, _, err := image.DecodeConfig(cf)
	if err != nil || img.Width != 1920 || img.Height != 1080 {
		t.Fatalf("expected 1920x1080 JPEG, got %+v err=%v", img, err)
	}

	brandPath := filepath.Join(tmp, "channel_brand.png")
	if err := RenderChannelBrandOverlay("Midnight Vinyl Lounge", cfg.FontBold, brandPath); err != nil {
		t.Fatalf("RenderChannelBrandOverlay failed: %v", err)
	}
	bf, _ := os.Open(brandPath)
	defer bf.Close()
	bcfg, _, err := image.DecodeConfig(bf)
	if err != nil || bcfg.Width != 1920 || bcfg.Height != 1080 {
		t.Fatalf("expected 1920x1080 PNG, got %+v err=%v", bcfg, err)
	}
}

func TestUpsertChannelThumbnailPresetAndResolveRefs(t *testing.T) {
	tmp := t.TempDir()
	refSrc := filepath.Join(tmp, "top_1.jpg")
	if err := os.WriteFile(refSrc, []byte("fake-jpeg-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	preset, err := UpsertChannelThumbnailPreset(tmp, "JAZZNE Studio", "https://youtube.com/@jazzne", "Editorial vinyl typography", []string{refSrc})
	if err != nil {
		t.Fatalf("UpsertChannelThumbnailPreset failed: %v", err)
	}
	if preset.ID != "ch_jazzne_studio" || len(preset.ReferenceImages) != 1 {
		t.Fatalf("unexpected channel preset: %+v", preset)
	}

	resolved := ResolvePresetReferencePaths(tmp, preset.ReferenceImages)
	if len(resolved) != 1 {
		t.Fatalf("expected 1 resolved reference path, got %+v", resolved)
	}
	if _, err := os.Stat(resolved[0]); err != nil {
		t.Fatalf("resolved reference file missing on disk: %v", err)
	}
}
