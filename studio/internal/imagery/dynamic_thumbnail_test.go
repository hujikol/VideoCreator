package imagery

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/model"
)

func TestPrepareDynamicHTMLAndChromeRender(t *testing.T) {
	raw := "```html\n<!doctype html><html><head><title>Test</title></head><body><img src=\"{{ARTWORK_DATA_URI}}\"><div>FIND YOUR FLOW</div></body></html>\n```"
	outHTML := PrepareDynamicHTML(raw, "data:image/jpeg;base64,ABC123")
	if strings.Contains(outHTML, "{{ARTWORK_DATA_URI}}") || !strings.Contains(outHTML, "data:image/jpeg;base64,ABC123") {
		t.Fatalf("expected placeholder replaced with data URI, got: %s", outHTML)
	}
	if !strings.Contains(outHTML, "width:1280px!important;height:720px!important") {
		t.Fatalf("expected enforced 1280x720 box rule")
	}

	cfg, _ := config.Load(`e:\VideoCreator`)
	if cfg.ChromeBin == "" {
		t.Skip("Chrome/Edge binary not found; skipping headless Chrome screenshot render test")
	}

	tmp := t.TempDir()
	outJPG := filepath.Join(tmp, "dyn_thumb.jpg")
	sampleHTML := PrepareDynamicHTML(`<!doctype html>
<html>
<head><meta charset="utf-8"></head>
<body style="background:#18181b;color:#f4f4f5;display:flex;align-items:center;justify-content:center;font-family:Georgia,serif;">
  <div style="text-align:center;">
    <div style="font-size:14px;letter-spacing:0.35em;text-transform:uppercase;opacity:0.75;">SILVER SPOON MUSIC</div>
    <h1 style="font-size:84px;font-weight:400;margin:16px 0;">QUIET THE SPIRAL</h1>
    <div style="font-size:16px;opacity:0.7;">Late Night Study Session</div>
  </div>
</body>
</html>`, "")

	if err := RenderHTMLToThumbnailJPEG(context.Background(), cfg.ChromeBin, cfg.SecretsDir, sampleHTML, outJPG); err != nil {
		t.Fatalf("RenderHTMLToThumbnailJPEG failed: %v", err)
	}
	st, err := os.Stat(outJPG)
	if err != nil || st.Size() == 0 || st.Size() >= 2*1024*1024 {
		t.Fatalf("unexpected thumbnail size: %d err=%v", st.Size(), err)
	}
	f, err := os.Open(outJPG)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	imgCfg, _, err := image.DecodeConfig(f)
	if err != nil || imgCfg.Width != 1280 || imgCfg.Height != 720 {
		t.Fatalf("expected 1280x720 JPEG, got %+v err=%v", imgCfg, err)
	}
}

func TestFormatStructuredThumbnailPrompt(t *testing.T) {
	formatted := FormatStructuredThumbnailPrompt(
		&DynamicPromptCanvas{
			FocalSubject:       "Center lamp on desk; upper-left sky is open negative space",
			LightingAndShading: "Soft top-left radial contrast scrim + subtle 35mm grain",
			ColorPalette:       "Primary #F7F3EA cream, Accent #D9A45B warm amber",
		},
		[]DynamicPromptTextLayer{
			{
				Role:     "main headline",
				Text:     "MIDNIGHT BEBOP",
				Position: "Top-left safe zone (x:72px, y:64px)",
				Style:    "Cormorant Garamond, 96px, regular, subtle drop shadow",
			},
			{
				Role:     "optional corner",
				Text:     "NONE",
				Position: "Bottom-right",
				Style:    "Inter 12px",
			},
			{
				Role: "",
				Text: "",
			},
		},
		nil,
	)

	for _, want := range []string{
		"[CANVAS & PHOTO TREATMENT]",
		"- Focal Subject: Center lamp on desk; upper-left sky is open negative space",
		"[TEXT LAYERS]",
		"1. MAIN HEADLINE",
		`   - Text: "MIDNIGHT BEBOP"`,
		"   - Position: Top-left safe zone (x:72px, y:64px)",
		"   - Style: Cormorant Garamond, 96px, regular, subtle drop shadow",
		"2. OPTIONAL CORNER",
		"   - Text: NONE",
		"[RULES]",
		`No duration badges or runtime pills ("1 HOUR", "60 MIN")`,
	} {
		if !strings.Contains(formatted, want) {
			t.Fatalf("expected formatted prompt to contain %q, got:\n%s", want, formatted)
		}
	}
	if strings.Contains(formatted, "3.") {
		t.Fatalf("expected empty layer to be omitted, got:\n%s", formatted)
	}
	if strings.Contains(formatted, `""MIDNIGHT`) {
		t.Fatalf("expected no double quoting in:\n%s", formatted)
	}
}

func TestFormatStructuredThumbnailPromptAtomicFields(t *testing.T) {
	formatted := FormatStructuredThumbnailPrompt(
		&DynamicPromptCanvas{
			FocalSubject:       "Dusk roadside station on left; clean dark foreground below",
			LightingAndShading: "35mm analog grain + radial vignette",
			ColorPalette:       "Ink #F5F0E6, Gold #E8B963",
		},
		[]DynamicPromptTextLayer{
			{
				Role:     "main headline",
				Text:     "tired?",
				Position: "Bottom-center (y:650px), centered",
				Font:     "Cormorant Garamond, 32px, regular, lowercase, +0.05em",
				Color:    "#F5F0E6, 100%",
				Effects:  "Drop shadow 0 2px 6px rgba(5,4,6,0.75)",
			},
			{
				Role:     "brand label",
				Text:     "NONE",
				Position: "Top-center (y:36px)",
				Font:     "Courier Prime, 11px, uppercase, +0.12em",
				Color:    "#D9B682, 50%",
			},
		},
		[]string{"Keep focal subject completely clear."},
	)

	for _, want := range []string{
		"1. MAIN HEADLINE",
		`   - Text: "tired?"`,
		"   - Position: Bottom-center (y:650px), centered",
		"   - Font: Cormorant Garamond, 32px, regular, lowercase, +0.05em",
		"   - Color: #F5F0E6, 100%",
		"   - Effects: Drop shadow 0 2px 6px rgba(5,4,6,0.75)",
		"2. BRAND LABEL",
		"   - Text: NONE",
		"   - Effects: None",
		"- Keep focal subject completely clear.",
	} {
		if !strings.Contains(formatted, want) {
			t.Fatalf("expected atomic formatted prompt to contain %q, got:\n%s", want, formatted)
		}
	}
}

func TestDefaultBrandMicroLabelAndSEOPresetContext(t *testing.T) {
	rule := defaultBrandMicroLabelRule("")
	for _, want := range []string{
		`"SILVER SPOON MUSIC"`,
		`Courier Prime monospace`,
		`12px`,
		`0.12em tracking`,
		`60% opacity`,
		`centered at the top edge`,
	} {
		if !strings.Contains(rule, want) {
			t.Fatalf("expected defaultBrandMicroLabelRule to contain %q, got:\n%s", want, rule)
		}
	}

	seoCtx := formatSEOPresetThumbnailContext("neon rush, hungry hearts.", &model.SEOSkillPreset{
		Label:         "35mm Midnight Rush Jazz (SEO & Discovery)",
		Prompt:        "Pair every title with a 3-to-5-word all-lowercase thumbnail hook.",
		TitleFormulas: "i need the rush.",
	})
	for _, want := range []string{
		`"neon rush, hungry hearts."`,
		`35mm Midnight Rush Jazz`,
		`3-to-5-word all-lowercase thumbnail hook`,
		`i need the rush.`,
	} {
		if !strings.Contains(seoCtx, want) {
			t.Fatalf("expected formatSEOPresetThumbnailContext to contain %q, got:\n%s", want, seoCtx)
		}
	}

	// Ensure GenerateDynamicThumbnail does not call defaultBrandMicroLabelRule so users can edit/remove it in the draft prompt.
	srcBytes, err := os.ReadFile("dynamic_thumbnail.go")
	if err != nil {
		t.Fatalf("read dynamic_thumbnail.go: %v", err)
	}
	src := string(srcBytes)
	renderStart := strings.Index(src, "func GenerateDynamicThumbnail(")
	if renderStart < 0 {
		t.Fatalf("could not locate GenerateDynamicThumbnail in dynamic_thumbnail.go")
	}
	renderBody := src[renderStart:]
	if strings.Contains(renderBody, "defaultBrandMicroLabelRule") {
		t.Fatalf("GenerateDynamicThumbnail must not hardcode defaultBrandMicroLabelRule in the render prompt")
	}
}
