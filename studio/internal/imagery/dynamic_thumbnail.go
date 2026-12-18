package imagery

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

// DynamicThumbnailRequest configures AI art-directed thumbnail composition via Gemini Neon Medium + headless Chrome.
type DynamicThumbnailRequest struct {
	ImagePath           string
	AlbumName           string
	ChannelBrand        string
	Headline            string
	Subtitle            string
	SelectedTitle       string
	Tracks              []string
	Prompt              string
	PresetLabel         string
	PresetPrompt        string
	SEOPreset           *model.SEOSkillPreset
	ReferenceImagePaths []string
	MoodProfile         *model.AlbumMoodProfile
	StyleProfile        *model.ChannelStyleProfile
	OutPath             string
	HTMLOutPath         string
}

// ResolvePresetReferencePaths maps "/outputs/_cache/preset_refs/<name>" URLs to verified local disk paths.
func ResolvePresetReferencePaths(cacheDir string, refURLs []string) []string {
	if strings.TrimSpace(cacheDir) == "" || len(refURLs) == 0 {
		return nil
	}
	refsDir := presetRefsDir(cacheDir)
	var out []string
	seen := map[string]bool{}
	for _, u := range refURLs {
		base := filepath.Base(strings.TrimSpace(u))
		if base == "" || base == "." || base == string(filepath.Separator) {
			continue
		}
		p := filepath.Join(refsDir, base)
		if seen[p] {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func appendUniqueDir(dirs []string, dir string) []string {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "" || dir == "." {
		return dirs
	}
	for _, d := range dirs {
		if strings.EqualFold(filepath.Clean(d), dir) {
			return dirs
		}
	}
	return append(dirs, dir)
}

func formatDynamicMoodContext(m *model.AlbumMoodProfile) string {
	if m == nil || (m.MainMood == "" && m.GenreCore == "" && m.VisualVibe == "") {
		return ""
	}
	return fmt.Sprintf(`ALBUM MUSICAL MOOD (align typography feel, lighting, and color harmony with this sound):
- Main Mood: %s
- Genre Core: %s
- Energy: %s | Time of Day: %s
- Visual Atmosphere: %s | Color Palette: %s
`, m.MainMood, m.GenreCore, m.EnergyLevel, m.TimeOfDay, m.VisualVibe, m.ColorPalette)
}

func formatSEOPresetThumbnailContext(selectedTitle string, p *model.SEOSkillPreset) string {
	sel := strings.TrimSpace(selectedTitle)
	if p == nil && sel == "" {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("SEO & COPYWRITING CONTEXT (align main thumbnail text & secondary subtitle with the active SEO preset without repeating the video title verbatim):\n")
	if sel != "" {
		fmt.Fprintf(&sb, "- Active Video Title: %q\n", sel)
	}
	if p != nil {
		fmt.Fprintf(&sb, "- Active SEO Skill Preset: %q\n", p.Label)
		if strings.TrimSpace(p.Prompt) != "" {
			fmt.Fprintf(&sb, "- SEO Copywriting Prompt: %s\n", strings.TrimSpace(p.Prompt))
		}
		if strings.TrimSpace(p.TitleFormulas) != "" {
			fmt.Fprintf(&sb, "- Title & Thumbnail Hook Formulas: %s\n", strings.TrimSpace(p.TitleFormulas))
		}
	}
	return sb.String()
}

func defaultBrandMicroLabelRule(brand string) string {
	b := strings.TrimSpace(brand)
	if b == "" {
		b = "Silver Spoon Music"
	}
	upper := strings.ToUpper(b)
	return fmt.Sprintf(`DEFAULT CHANNEL BRAND MICRO-LABEL: Most of the time—unless the selected Thumbnail Creative Direction Preset explicitly demands a 100%% textless / zero-brand / zero-watermark frame or explicitly defines its own custom masthead/signature style—include a discreet uppercase "%s" micro-label in Courier Prime monospace (12px, 0.12em tracking, 60%% opacity) centered at the top edge (y:28px) with a subtle readability shadow (0 1px 4px rgba(0,0,0,0.55)).`, upper)
}

func buildAddDirsAndRefNote(imagePath string, refPaths []string) (addDirs []string, refNote string) {
	if imagePath != "" {
		addDirs = appendUniqueDir(addDirs, filepath.Dir(imagePath))
	}
	var validRefs []string
	for _, p := range refPaths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			addDirs = appendUniqueDir(addDirs, filepath.Dir(p))
			validRefs = append(validRefs, p)
		}
	}
	if len(validRefs) > 0 {
		refNote = fmt.Sprintf("STYLE REFERENCE THUMBNAILS (visually inspect these files to mirror typography hierarchy, framing, texture, and palette without copying another channel's brand name):\n- %s\n", strings.Join(validRefs, "\n- "))
	}
	return addDirs, refNote
}

type dynamicThumbnailOutput struct {
	DesignRationale     string `json:"design_rationale"`
	RecommendedHeadline string `json:"recommended_headline"`
	HTML                string `json:"html"`
}

// DynamicPromptCanvas describes the background photo framing, shading, and sampled palette.
type DynamicPromptCanvas struct {
	FocalSubject       string `json:"focal_subject"`
	LightingAndShading string `json:"lighting_and_shading"`
	ColorPalette       string `json:"color_palette"`
}

// DynamicPromptTextLayer describes a single editable text overlay element on the 1280x720 thumbnail.
type DynamicPromptTextLayer struct {
	Role     string `json:"role"`
	Text     string `json:"text"`
	Position string `json:"position"`
	Font     string `json:"font,omitempty"`
	Color    string `json:"color,omitempty"`
	Effects  string `json:"effects,omitempty"`
	Style    string `json:"style,omitempty"`
}

// DynamicPromptSpec holds the structured dynamic thumbnail layout sections returned by Prompt Drafting.
type DynamicPromptSpec struct {
	Canvas     *DynamicPromptCanvas     `json:"canvas,omitempty"`
	TextLayers []DynamicPromptTextLayer `json:"text_layers,omitempty"`
	Rules      []string                 `json:"rules,omitempty"`
}

type dynamicPromptOutput struct {
	RecommendedHeadline string                   `json:"recommended_headline"`
	RecommendedSubtitle string                   `json:"recommended_subtitle"`
	Canvas              *DynamicPromptCanvas     `json:"canvas,omitempty"`
	TextLayers          []DynamicPromptTextLayer `json:"text_layers,omitempty"`
	Rules               []string                 `json:"rules,omitempty"`
	Prompt              string                   `json:"prompt,omitempty"`
}

func cleanPromptField(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func formatLayerTextValue(raw string) string {
	s := cleanPromptField(raw)
	if s == "" || strings.EqualFold(s, "NONE") {
		return "NONE"
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s
	}
	return fmt.Sprintf("%q", s)
}

// FormatStructuredThumbnailPrompt renders canvas rules, numbered text layers (text, placement, style),
// and visual constraints into a clean, human-editable multi-section blueprint.
func FormatStructuredThumbnailPrompt(canvas *DynamicPromptCanvas, layers []DynamicPromptTextLayer, rules []string) string {
	var sb strings.Builder
	hasCanvas := canvas != nil && (cleanPromptField(canvas.FocalSubject) != "" ||
		cleanPromptField(canvas.LightingAndShading) != "" ||
		cleanPromptField(canvas.ColorPalette) != "")

	if hasCanvas {
		sb.WriteString("[CANVAS & PHOTO TREATMENT]\n")
		if v := cleanPromptField(canvas.FocalSubject); v != "" {
			fmt.Fprintf(&sb, "- Focal Subject: %s\n", v)
		}
		if v := cleanPromptField(canvas.LightingAndShading); v != "" {
			fmt.Fprintf(&sb, "- Lighting & Shading: %s\n", v)
		}
		if v := cleanPromptField(canvas.ColorPalette); v != "" {
			fmt.Fprintf(&sb, "- Color Palette: %s\n", v)
		}
	}

	var validLayers []DynamicPromptTextLayer
	for _, l := range layers {
		if cleanPromptField(l.Role) == "" && cleanPromptField(l.Text) == "" &&
			cleanPromptField(l.Position) == "" && cleanPromptField(l.Font) == "" &&
			cleanPromptField(l.Color) == "" && cleanPromptField(l.Effects) == "" &&
			cleanPromptField(l.Style) == "" {
			continue
		}
		validLayers = append(validLayers, l)
	}

	if len(validLayers) > 0 {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("[TEXT LAYERS]\n")
		for idx, l := range validLayers {
			role := strings.ToUpper(cleanPromptField(l.Role))
			if role == "" {
				role = fmt.Sprintf("LAYER %d", idx+1)
			}
			pos := cleanPromptField(l.Position)
			if pos == "" {
				pos = "Open negative space away from the focal subject"
			}
			fontVal := cleanPromptField(l.Font)
			colorVal := cleanPromptField(l.Color)
			effectsVal := cleanPromptField(l.Effects)
			sty := cleanPromptField(l.Style)
			useAtomic := fontVal != "" || colorVal != "" || effectsVal != ""

			fmt.Fprintf(&sb, "%d. %s\n", idx+1, role)
			fmt.Fprintf(&sb, "   - Text: %s\n", formatLayerTextValue(l.Text))
			fmt.Fprintf(&sb, "   - Position: %s\n", pos)
			if useAtomic {
				if fontVal == "" {
					fontVal = "Editorial serif, crisp display weight"
				}
				if colorVal == "" {
					colorVal = "#F7F3EA, 100%"
				}
				if effectsVal == "" {
					effectsVal = "None"
				}
				fmt.Fprintf(&sb, "   - Font: %s\n", fontVal)
				fmt.Fprintf(&sb, "   - Color: %s\n", colorVal)
				fmt.Fprintf(&sb, "   - Effects: %s\n", effectsVal)
			} else {
				if sty == "" {
					sty = "Editorial serif, crisp contrast ink matching photo highlights"
				}
				fmt.Fprintf(&sb, "   - Style: %s\n", sty)
			}
			if idx < len(validLayers)-1 {
				sb.WriteByte('\n')
			}
		}
	}

	if sb.Len() == 0 {
		return ""
	}

	var cleanRules []string
	for _, r := range rules {
		if v := cleanPromptField(r); v != "" {
			cleanRules = append(cleanRules, v)
		}
	}
	if len(cleanRules) == 0 {
		cleanRules = []string{
			`No duration badges or runtime pills ("1 HOUR", "60 MIN") unless explicitly listed in [TEXT LAYERS].`,
		}
	}
	sb.WriteString("\n[RULES]\n")
	for _, r := range cleanRules {
		fmt.Fprintf(&sb, "- %s\n", r)
	}
	return strings.TrimSpace(sb.String())
}

// GenerateDynamicThumbnailPrompt inspects the selected artwork image and metadata via Gemini Neon Medium
// and returns an editable layout & art-direction prompt so the user can adjust the layouting before rendering.
func GenerateDynamicThumbnailPrompt(
	ctx context.Context,
	bus *logbus.Bus,
	agyClient *agy.Client,
	req DynamicThumbnailRequest,
) (promptText string, recHeadline string, recSubtitle string, spec *DynamicPromptSpec, err error) {
	if agyClient == nil {
		return "", "", "", nil, fmt.Errorf("agy client is nil")
	}
	brand := strings.TrimSpace(req.ChannelBrand)
	if brand == "" {
		brand = "Silver Spoon Music"
	}
	hl := strings.TrimSpace(req.Headline)
	if hl == "" {
		hl = req.AlbumName
	}
	if hl == "" {
		hl = "Late Night Sessions"
	}

	presetPrompt := strings.TrimSpace(req.PresetPrompt)
	userDraft := strings.TrimSpace(req.Prompt)
	var directionSections strings.Builder
	if presetPrompt != "" {
		label := strings.TrimSpace(req.PresetLabel)
		if label == "" {
			label = "Selected Creative Preset"
		}
		fmt.Fprintf(&directionSections, "SELECTED CREATIVE PRESET (%s — AUTHORITATIVE style, color mood, typography scale, and framing):\n%s\n", label, presetPrompt)
		if userDraft != "" && userDraft != presetPrompt {
			fmt.Fprintf(&directionSections, "\nEXISTING USER DRAFT (preserve compatible headline/subtitle/custom text choices, discard conflicting direction from any previous preset, and restructure into crisp 1-line fields):\n%s\n", userDraft)
		}
	} else if userDraft != "" {
		fmt.Fprintf(&directionSections, "User draft / seed direction to adapt cleanly to the photo's composition and restructure into crisp 1-line fields:\n%s\n", userDraft)
	} else {
		directionSections.WriteString("No preset or seed direction provided; propose the strongest clean editorial composition for this exact photo.\n")
	}
	seedNote := strings.TrimSpace(directionSections.String())

	var styleContext strings.Builder
	if req.StyleProfile != nil {
		fmt.Fprintf(&styleContext, "Learned Reference Channel: %s\n", req.StyleProfile.ChannelName)
		if req.StyleProfile.ThumbnailLayout.Position != "" {
			fmt.Fprintf(&styleContext, "- Preferred Layout Position: %s\n", req.StyleProfile.ThumbnailLayout.Position)
		}
		if req.StyleProfile.ThumbnailLayout.AccentHex != "" {
			fmt.Fprintf(&styleContext, "- Preferred Accent Color: %s\n", req.StyleProfile.ThumbnailLayout.AccentHex)
		}
		if req.StyleProfile.ThumbnailLayout.StyleNotes != "" {
			fmt.Fprintf(&styleContext, "- Learned Thumbnail Composition Notes: %s\n", req.StyleProfile.ThumbnailLayout.StyleNotes)
		}
	}

	trackBlock := "None provided"
	if len(req.Tracks) > 0 {
		maxT := req.Tracks
		if len(maxT) > 8 {
			maxT = maxT[:8]
		}
		trackBlock = strings.Join(maxT, " / ")
	}

	addDirs, refNote := buildAddDirsAndRefNote(req.ImagePath, req.ReferenceImagePaths)
	imageInspectNote := "No local artwork image path provided; design a moody dark-grey editorial layout."
	if req.ImagePath != "" {
		imageInspectNote = fmt.Sprintf("Inspect the actual background photo at %q. Identify the exact focal subject coordinates/area, quiet negative space, lighting direction, and color palette.", req.ImagePath)
	}

	metaPrompt := fmt.Sprintf(`You are an acclaimed YouTube music channel Art Director.
Inspect the image and draft a concrete, **editable** 1280x720 thumbnail art-direction & layout prompt that the user can review and edit effortlessly in a structured UI.

IMAGE:
%s
%s
%s
%s
SEED DIRECTION:
%s

METADATA:
- Album: %q
- Channel Brand: %q
- Headline: %q
- Subtitle: %q
- Tracks: %s
%s
%s

Write a clear, structured layout spec by populating the JSON fields cleanly so EVERY field is a concise 1-line value (never a multi-sentence paragraph):
1. recommended_headline: crisp main thumbnail text tailored to the active SEO & Thumbnail presets, active video title, and artwork (e.g., 3-5 word lowercase hook ending with a period if prescribed by the SEO preset).
2. recommended_subtitle: crisp 2-5 word secondary text / mood subtitle aligned with the active SEO & Thumbnail presets (or "" if strictly single-line / textless).
3. canvas:
   - focal_subject: 1 concise line naming the main subject zone in 1280x720 and the quietest negative space.
   - lighting_and_shading: 1 concise line specifying subtle radial/edge scrims, film grain, or vignette (no heavy black bars).
   - color_palette: 1 concise line listing sampled primary ink, muted secondary ink, and accent hex colors.
4. text_layers: list EVERY text element to render (or include 1 MAIN HEADLINE layer with text "NONE" if the preset is textless). Unless the existing user draft explicitly hid (Text: NONE) or removed it, or the preset forbids branding / defines its own custom masthead, include a TOP BRAND LABEL layer ("SILVER SPOON MUSIC" or uppercased Channel Brand) with Position "Top-center safe margin (y:28px), centered at the top edge", Font "Courier Prime, 12px, regular, uppercase, +0.12em", Color "#F5F2EB, 60%%", Effects "Subtle shadow 0 1px 4px rgba(0,0,0,0.55)". For each layer provide concise 1-line values:
   - role: short uppercase layer name (e.g., TOP BRAND LABEL, MAIN HEADLINE, SUBTITLE, TRACKLIST FOOTER).
   - text: exact wording to display (or NONE to keep textless).
   - position: 1 concise line with 1280x720 zone & alignment (e.g., "Bottom-center (y:648px), centered").
   - font: 1 concise line with font family, px size, weight, casing, tracking (e.g., "Cormorant Garamond, 32px, regular, lowercase, +0.05em").
   - color: 1 concise line with exact hex color & opacity (e.g., "#F5F0E6, 100%%").
   - effects: 1 concise line with drop shadow, scrim, glow, or "None".
5. rules: 2-4 short 1-line constraints, including STRICT NO DURATION BADGE RULE (no "1 HOUR MIX", "60 MIN", or runtime pills unless explicitly requested in the seed direction).

Return JSON strictly matching thumbnail_prompt.schema.json with recommended_headline, recommended_subtitle, canvas, text_layers, and rules.`,
		imageInspectNote,
		refNote,
		formatDynamicMoodContext(req.MoodProfile),
		formatSEOPresetThumbnailContext(req.SelectedTitle, req.SEOPreset),
		seedNote,
		req.AlbumName,
		brand,
		hl,
		strings.TrimSpace(req.Subtitle),
		trackBlock,
		styleContext.String(),
		defaultBrandMicroLabelRule(brand),
	)

	if bus != nil {
		bus.Infof("imagery", "Drafting editable thumbnail layout prompt via %s...", agyClient.Model)
	}
	var out dynamicPromptOutput
	if err := agyClient.RunJSON(ctx, metaPrompt, "thumbnail_prompt.schema.json", addDirs, &out); err != nil {
		return "", "", "", nil, fmt.Errorf("draft thumbnail prompt: %w", err)
	}
	p := FormatStructuredThumbnailPrompt(out.Canvas, out.TextLayers, out.Rules)
	if p == "" {
		p = strings.TrimSpace(out.Prompt)
	}
	if p == "" {
		return "", "", "", nil, fmt.Errorf("model returned empty thumbnail prompt")
	}
	rec := strings.TrimSpace(out.RecommendedHeadline)
	if rec == "" {
		rec = hl
	}
	recSub := strings.TrimSpace(out.RecommendedSubtitle)
	if recSub == "" {
		recSub = strings.TrimSpace(req.Subtitle)
	}
	return p, rec, recSub, &DynamicPromptSpec{
		Canvas:     out.Canvas,
		TextLayers: out.TextLayers,
		Rules:      out.Rules,
	}, nil
}

// PrepareDynamicHTML normalizes LLM-generated HTML to a 1280x720 canvas with artwork embedded via data URI.
func PrepareDynamicHTML(rawHTML, dataURI string) string {
	s := strings.TrimSpace(rawHTML)
	s = strings.TrimPrefix(s, "```html")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)

	if dataURI != "" {
		s = strings.ReplaceAll(s, "{{ARTWORK_DATA_URI}}", dataURI)
		s = strings.ReplaceAll(s, "{{ARTWORK_URL}}", dataURI)
	}

	enforceCSS := `<style data-studio-canvas="true">html,body{margin:0!important;padding:0!important;width:1280px!important;height:720px!important;overflow:hidden!important;box-sizing:border-box!important;}*,*::before,*::after{box-sizing:border-box;}</style>`
	lower := strings.ToLower(s)
	if idx := strings.Index(lower, "</head>"); idx >= 0 {
		s = s[:idx] + enforceCSS + s[idx:]
	} else if idx := strings.Index(lower, "<body"); idx >= 0 {
		s = s[:idx] + "<head>" + enforceCSS + "</head>" + s[idx:]
	} else {
		s = "<!doctype html><html><head><meta charset=\"utf-8\">" + enforceCSS + "</head><body>" + s + "</body></html>"
	}
	return s
}

// GenerateDynamicThumbnail prompts Gemini 4 Neon Medium to design a bespoke 1280x720 HTML composition around
// the chosen artwork image, then renders it via headless Chrome into a YouTube-ready JPEG (< 2 MB).
func GenerateDynamicThumbnail(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	agyClient *agy.Client,
	req DynamicThumbnailRequest,
) (designNotes string, recHeadline string, err error) {
	if agyClient == nil {
		return "", "", fmt.Errorf("agy client is nil")
	}

	// Build 1280x720 cover-cropped JPEG data URI so Chrome renders the artwork cleanly offline/locally.
	srcImg, err := loadAndCover(req.ImagePath, 1280, 720)
	if err != nil {
		return "", "", fmt.Errorf("load artwork for dynamic thumbnail: %w", err)
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, srcImg, &jpeg.Options{Quality: 90}); err != nil {
		return "", "", fmt.Errorf("encode base artwork JPEG: %w", err)
	}
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBuf.Bytes())

	brand := strings.TrimSpace(req.ChannelBrand)
	if brand == "" {
		brand = "Silver Spoon Music"
	}
	hl := strings.TrimSpace(req.Headline)
	if hl == "" {
		hl = req.AlbumName
	}
	if hl == "" {
		hl = "Late Night Sessions"
	}

	direction := strings.TrimSpace(req.Prompt)
	presetDir := strings.TrimSpace(req.PresetPrompt)
	if direction == "" && presetDir != "" {
		direction = presetDir
	} else if direction != "" && presetDir != "" && direction != presetDir {
		label := strings.TrimSpace(req.PresetLabel)
		if label == "" {
			label = "Selected Preset"
		}
		direction = fmt.Sprintf("%s\n\nACTIVE PRESET STYLE CONTEXT (%s — use for ambient color/grain/mood unless explicitly overridden above):\n%s", direction, label, presetDir)
	}
	if direction == "" {
		direction = "Inspect the image composition carefully and create an authentic editorial YouTube music mix thumbnail—not a generic template. Place clean high-contrast typography where the image breathes (split left/right around a centered subject like an editorial vinyl magazine cover, centered whisper-quiet serif like @otiumsystem, or minimal color-graded photography). Avoid heavy black gradient boxes at the bottom edge or tacky neon glows."
	}

	var styleContext strings.Builder
	if req.StyleProfile != nil {
		fmt.Fprintf(&styleContext, "Learned Reference Channel: %s\n", req.StyleProfile.ChannelName)
		if req.StyleProfile.ThumbnailLayout.Position != "" {
			fmt.Fprintf(&styleContext, "- Preferred Layout Position: %s\n", req.StyleProfile.ThumbnailLayout.Position)
		}
		if req.StyleProfile.ThumbnailLayout.AccentHex != "" {
			fmt.Fprintf(&styleContext, "- Preferred Accent Color: %s\n", req.StyleProfile.ThumbnailLayout.AccentHex)
		}
		if req.StyleProfile.ThumbnailLayout.StyleNotes != "" {
			fmt.Fprintf(&styleContext, "- Learned Thumbnail Composition Notes: %s\n", req.StyleProfile.ThumbnailLayout.StyleNotes)
		}
		if req.StyleProfile.InVideoImageStyle != "" {
			fmt.Fprintf(&styleContext, "- Visual Aesthetic: %s\n", req.StyleProfile.InVideoImageStyle)
		}
	} else {
		styleContext.WriteString("No reference channel locked; derive typography scale, placement, contrast, and color harmony directly from the artwork image.\n")
	}

	trackBlock := "None provided"
	if len(req.Tracks) > 0 {
		maxT := req.Tracks
		if len(maxT) > 12 {
			maxT = maxT[:12]
		}
		trackBlock = strings.Join(maxT, " / ")
	}

	addDirs, refNote := buildAddDirsAndRefNote(req.ImagePath, req.ReferenceImagePaths)
	imageInspectNote := "No local artwork image path provided; design around a deep moody dark-grey abstract atmospheric composition using {{ARTWORK_DATA_URI}}."
	if req.ImagePath != "" {
		imageInspectNote = fmt.Sprintf("Inspect the actual selected background photo at %q so your typography placement avoids covering faces/focal subjects, matches the lighting palette, and achieves strong WCAG readability.", req.ImagePath)
	}

	prompt := fmt.Sprintf(`You are an acclaimed YouTube music channel Art Director & Editorial Graphic Designer.
Design a bespoke, non-generic **1280x720** YouTube thumbnail as a single self-contained HTML5 document optimized for high click-through rate (CTR) on YouTube Homepage and mobile feeds.

IMAGE INSPECTION:
%s
%s
%s
%s
CREATIVE BRIEF & USER DIRECTION:
%s

METADATA INPUTS:
- Album / Project Name: %q
- Channel Brand: %q
- Primary Headline: %q
- Optional Subtitle / Mood: %q
- Tracklist (optional micro-footer if suited to an editorial poster aesthetic): %s
- Learned Channel Style Context:
%s

STRICT TECHNICAL & VISUAL RULES:
1. Viewport is EXACTLY 1280px wide by 720px tall (position:relative; width:1280px; height:720px; overflow:hidden; margin:0; padding:0).
2. Embed the background artwork using the EXACT placeholder {{ARTWORK_DATA_URI}} (for example: <img src="{{ARTWORK_DATA_URI}}" style="position:absolute;inset:0;width:100%%;height:100%%;object-fit:cover;">). Never invent external image URLs.
3. You may optionally link 1-2 clean Google Fonts in <head> (e.g. Cormorant Garamond, Instrument Serif, Playfair Display, Inter, Space Grotesk, Courier Prime) WITH crisp local fallbacks ('Georgia', 'Times New Roman', 'Segoe UI', 'Courier New', monospace, sans-serif) so text always looks razor-sharp even offline.
4. Keep text crisp, minimal, and artful: 2-5 words headline max unless a subtle micro poster border/tracklist fits the direction. Ensure legible contrast against the artwork using subtle radial/localized shading or well-matched ink tones—no ugly generic semi-transparent black rectangles stamped across the bottom.
5. STRICT NO DURATION BADGE RULE: Do NOT render any duration badge, pill, runtime sticker, or corner label like "1 HOUR MIX", "60 MIN", "2H MIX", etc., unless the Creative Brief explicitly asks for one. YouTube already overlays its own timestamp in the bottom-right corner.
6. Do not embed huge base64 fonts or scripts; pure HTML + CSS (+ optional lightweight inline SVG grain/filter/icon mark).
7. STRUCTURED PROMPT FIDELITY: When CREATIVE BRIEF contains [CANVAS & PHOTO TREATMENT], [TEXT LAYERS], and [RULES], treat [TEXT LAYERS] as the exact layout blueprint: render ONLY the listed text layers (omit any layer deleted or set to Text: NONE), placing each layer at its specified Position with its exact Text, Font, Color, Effects (and/or legacy Style). Never inject an unrequested brand micro-label or watermark if it was removed or set to Text: NONE in [TEXT LAYERS].

Return JSON strictly matching thumbnail_design.schema.json with design_rationale, recommended_headline, and html.`,
		imageInspectNote,
		refNote,
		formatDynamicMoodContext(req.MoodProfile),
		formatSEOPresetThumbnailContext(req.SelectedTitle, req.SEOPreset),
		direction,
		req.AlbumName,
		brand,
		hl,
		strings.TrimSpace(req.Subtitle),
		trackBlock,
		styleContext.String(),
	)

	if bus != nil {
		bus.Infof("imagery", "Prompting %s for dynamic thumbnail composition...", agyClient.Model)
	}
	var out dynamicThumbnailOutput
	if err := agyClient.RunJSON(ctx, prompt, "thumbnail_design.schema.json", addDirs, &out); err != nil {
		return "", "", fmt.Errorf("neon medium thumbnail design: %w", err)
	}
	if strings.TrimSpace(out.HTML) == "" {
		return "", "", fmt.Errorf("neon medium returned empty thumbnail HTML")
	}

	finalHTML := PrepareDynamicHTML(out.HTML, dataURI)
	if strings.TrimSpace(req.HTMLOutPath) != "" {
		if mkErr := os.MkdirAll(filepath.Dir(req.HTMLOutPath), 0o755); mkErr == nil {
			_ = os.WriteFile(req.HTMLOutPath, []byte(finalHTML), 0o644)
		}
	}

	var secretsDir, chromeBin string
	if cfg != nil {
		secretsDir = cfg.SecretsDir
		chromeBin = cfg.ChromeBin
	}
	if err := RenderHTMLToThumbnailJPEG(ctx, chromeBin, secretsDir, finalHTML, req.OutPath); err != nil {
		return "", "", err
	}

	rec := strings.TrimSpace(out.RecommendedHeadline)
	if rec == "" {
		rec = hl
	}
	return strings.TrimSpace(out.DesignRationale), rec, nil
}

// RenderHTMLToThumbnailJPEG renders a 1280x720 HTML document via headless Chrome (go-rod) and encodes < 2 MB JPEG.
func RenderHTMLToThumbnailJPEG(ctx context.Context, chromeBin, secretsDir, html, outPath string) error {
	tmpDir, err := os.MkdirTemp("", "studio_dynthumb_*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	htmlFile := filepath.Join(tmpDir, "thumb.html")
	if err := os.WriteFile(htmlFile, []byte(html), 0o644); err != nil {
		return fmt.Errorf("write temp html: %w", err)
	}

	prof := filepath.Join(tmpDir, "rod_prof")
	if strings.TrimSpace(secretsDir) != "" {
		prof = filepath.Join(secretsDir, "rod_thumb_profile")
	}
	_ = os.MkdirAll(prof, 0o755)

	bin := chromeBin
	if bin == "" {
		if p, ok := launcher.LookPath(); ok {
			bin = p
		}
	}
	if bin == "" {
		return fmt.Errorf("Chrome/Edge executable not found for rendering dynamic HTML thumbnail")
	}

	l := launcher.New().
		Leakless(false).
		UserDataDir(prof).
		Delete("enable-automation").
		Set("disable-blink-features", "AutomationControlled").
		Headless(true).
		Bin(bin)

	controlURL, err := l.Launch()
	if err != nil {
		return fmt.Errorf("launch headless browser: %w", err)
	}
	browser := rod.New().ControlURL(controlURL)
	if err := browser.Connect(); err != nil {
		return fmt.Errorf("connect headless browser: %w", err)
	}
	defer func() { _ = browser.Close() }()

	fileURL := (&url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(htmlFile),
	}).String()
	// Windows drive letters need triple slash file:///E:/...
	if !strings.HasPrefix(fileURL, "file:///") {
		fileURL = "file:///" + strings.TrimPrefix(fileURL, "file://")
	}

	page, err := browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return fmt.Errorf("create browser page: %w", err)
	}
	defer func() { _ = page.Close() }()

	renderCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	page = page.Context(renderCtx)

	if err := page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             1280,
		Height:            720,
		DeviceScaleFactor: 1,
		Mobile:            false,
	}); err != nil {
		return fmt.Errorf("set 1280x720 viewport: %w", err)
	}

	if err := page.Navigate(fileURL); err != nil {
		return fmt.Errorf("navigate dynamic thumbnail HTML: %w", err)
	}
	if err := page.WaitLoad(); err != nil {
		return fmt.Errorf("wait page load: %w", err)
	}

	// Allow web fonts up to 3.5s without blocking if offline, plus 2 paint frames.
	_, _ = page.Eval(`() => Promise.race([
		document.fonts ? document.fonts.ready : Promise.resolve(),
		new Promise(r => setTimeout(r, 3500))
	]).then(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))))`)

	pngBytes, err := page.Screenshot(false, &proto.PageCaptureScreenshot{
		Format: proto.PageCaptureScreenshotFormatPng,
		Clip: &proto.PageViewport{
			X:      0,
			Y:      0,
			Width:  1280,
			Height: 720,
			Scale:  1,
		},
	})
	if err != nil {
		return fmt.Errorf("capture 1280x720 screenshot: %w", err)
	}

	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return fmt.Errorf("decode screenshot png: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	for _, q := range []int{92, 86, 78, 68} {
		var outBuf bytes.Buffer
		if err := jpeg.Encode(&outBuf, img, &jpeg.Options{Quality: q}); err != nil {
			return err
		}
		if outBuf.Len() <= 1950*1024 || q == 68 {
			return os.WriteFile(outPath, outBuf.Bytes(), 0o644)
		}
	}
	return nil
}
