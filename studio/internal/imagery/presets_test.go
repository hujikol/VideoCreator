package imagery

import (
	"strings"
	"testing"
)

func TestThumbnailPresetsCRUDAndReferenceImages(t *testing.T) {
	cacheDir := t.TempDir()

	// Initial seed excludes removed presets and includes JAZZNE, Adaptive Editorial Art, and 35mm Midnight Rush Cinema.
	list, err := ListThumbnailPresets(cacheDir)
	if err != nil {
		t.Fatalf("ListThumbnailPresets: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 default presets, got %d", len(list))
	}
	foundMidnight := false
	for _, p := range list {
		if p.Label == "@otiumsystem Calm Serif" || p.Label == "@Lo-fi_chill_mix Pure Scene" {
			t.Fatalf("unexpected removed preset %q in defaults", p.Label)
		}
		if p.ID == "midnight_rush_35mm_jazz" {
			foundMidnight = true
			if !strings.Contains(p.Prompt, "Courier Prime, 12px") || !strings.Contains(p.Prompt, "SILVER SPOON MUSIC") {
				t.Fatalf("expected midnight_rush_35mm_jazz to include Courier Prime 12px SILVER SPOON MUSIC micro-label, got:\n%s", p.Prompt)
			}
		}
	}
	if !foundMidnight {
		t.Fatalf("expected midnight_rush_35mm_jazz in default presets")
	}

	// Create custom preset & attach/remove reference image.
	list, created, err := SaveThumbnailPreset(cacheDir, list[0])
	if err != nil || created.ID == "" || len(list) != 3 {
		t.Fatalf("update default preset failed: err=%v len=%d", err, len(list))
	}

	list, withImg, err := AddPresetReferenceImage(cacheDir, created.ID, "sample.jpg", []byte("fakeimg"))
	if err != nil {
		t.Fatalf("AddPresetReferenceImage: %v", err)
	}
	if len(withImg.ReferenceImages) != 1 {
		t.Fatalf("expected 1 reference image, got %d", len(withImg.ReferenceImages))
	}

	list, afterRm, err := RemovePresetReferenceImage(cacheDir, created.ID, withImg.ReferenceImages[0])
	if err != nil {
		t.Fatalf("RemovePresetReferenceImage: %v", err)
	}
	if len(afterRm.ReferenceImages) != 0 {
		t.Fatalf("expected 0 reference images after remove, got %d", len(afterRm.ReferenceImages))
	}

	afterDel, err := DeleteThumbnailPreset(cacheDir, created.ID)
	if err != nil || len(afterDel) != 2 {
		t.Fatalf("DeleteThumbnailPreset failed: err=%v len=%d", err, len(afterDel))
	}
}
