package imagery

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"videocreator/studio/internal/model"
)

var presetMu sync.Mutex

func defaultThumbnailPresets() []model.ThumbnailPreset {
	now := time.Now().UTC()
	return []model.ThumbnailPreset{
		{
			ID:    "jazzne_magazine_poster",
			Label: "JAZZNE Magazine Poster",
			Prompt: `[CANVAS & PHOTO TREATMENT]
- Focal Subject: Preserve centerpiece clean; route large headline typography around it like a vinyl cover
- Lighting & Shading: Subtle 35mm film grain + soft outer vignette; avoid heavy dark rectangle bars
- Color Palette: Warm cream (#F7F3EA) primary ink, muted champagne (#D8CFC0) labels, amber highlights

[TEXT LAYERS]
1. TOP HEADER
   - Text: "{{BRAND}} PLAYLIST"
   - Position: Top-center safe margin (y:40px), centered
   - Font: Inter, 13px, medium, uppercase, +0.35em
   - Color: #D8CFC0, 80%
   - Effects: Subtle shadow 0 1px 4px rgba(0,0,0,0.45)

2. MAIN HEADLINE
   - Text: "{{HEADLINE}}"
   - Position: Center-upper or split left/right cleanly around the focal subject
   - Font: Cormorant Garamond, 96px, regular, title case
   - Color: #F7F3EA, 100%
   - Effects: Soft diffuse shadow 0 4px 16px rgba(0,0,0,0.5)

3. SUBTITLE
   - Text: "{{SUBTITLE}}"
   - Position: Directly beneath Main Headline or opposite calm corner
   - Font: Inter, 18px, regular, +0.12em
   - Color: #F7F3EA, 85%
   - Effects: Subtle shadow 0 2px 6px rgba(0,0,0,0.5)

4. TRACKLIST FOOTER
   - Text: "{{TRACKLIST}}"
   - Position: Bottom safe strip (y:668px), delicate 2-line centered layout
   - Font: Inter, 12px, regular, uppercase, +0.08em
   - Color: #D8CFC0, 72%
   - Effects: Subtle shadow 0 1px 4px rgba(0,0,0,0.6)

[RULES]
- Avoid overlapping key subject details or faces.
- No duration badges or runtime pills ("1 HOUR", "60 MIN") unless explicitly added to [TEXT LAYERS].`,
			UpdatedAt: now,
		},
		{
			ID:    "adaptive_editorial_art",
			Label: "Adaptive Editorial Art",
			Prompt: `[CANVAS & PHOTO TREATMENT]
- Focal Subject: Identify main subject and position all typography cleanly inside the quietest open negative space
- Lighting & Shading: Soft radial contrast scrim behind text zone only; keep full artwork crisp
- Color Palette: Primary #F7F3EA cream ink with subtle accent hex sampled from photo highlights

[TEXT LAYERS]
1. MAIN HEADLINE
   - Text: "{{HEADLINE}}"
   - Position: Quietest upper or side negative space (avoid covering focal subject)
   - Font: Cormorant Garamond, 96px, regular, clean editorial scale
   - Color: #F7F3EA, 100%
   - Effects: Soft diffuse drop shadow 0 4px 16px rgba(0,0,0,0.55)

2. SUBTITLE
   - Text: "{{SUBTITLE}}"
   - Position: Immediately below Main Headline (16px gap)
   - Font: Inter, 20px, light, +0.14em
   - Color: #F7F3EA, 85%
   - Effects: Subtle shadow 0 2px 6px rgba(0,0,0,0.5)

3. BRAND LABEL
   - Text: "{{BRAND}}"
   - Position: Opposite calm corner from Main Headline
   - Font: Inter, 12px, regular, uppercase, +0.28em
   - Color: #F7F3EA, 70%
   - Effects: Subtle shadow 0 1px 4px rgba(0,0,0,0.5)

[RULES]
- Zero heavy black bottom gradient boxes.
- No duration badges or runtime pills ("1 HOUR", "60 MIN") unless explicitly added to [TEXT LAYERS].`,
			UpdatedAt: now,
		},
		{
			ID:          "midnight_rush_35mm_jazz",
			Label:       "35mm Midnight Rush Cinema",
			AllowPeople: true,
			Prompt: `[CANVAS & PHOTO TREATMENT]
- Focal Subject: Preserve the 35mm night-film Wong Kar-wai / Good Time cinema still (motion-blur neon light trails, wet asphalt, restless midnight city energy) unobstructed across 90%+ of the 1280x720 frame
- Lighting & Shading: Authentic 35mm analog film grain, neon halation bloom, soft dark edge vignette, and whisper-soft bottom linear scrim behind subtitle text (zero heavy black bars)
- Color Palette: Soft cinema-subtitle white (#F5F2EB) primary ink, muted warm stone (#E6DDD0) secondary ink, neon crimson/emerald/amber city highlights

[TEXT LAYERS]
1. TOP BRAND LABEL
   - Text: "SILVER SPOON MUSIC"
   - Position: Top-center safe margin (y:28px), centered at the top edge
   - Font: Courier Prime, 12px, regular, uppercase, +0.12em
   - Color: #F5F2EB, 60%
   - Effects: Subtle shadow 0 1px 4px rgba(0,0,0,0.55)

2. MAIN HEADLINE
   - Text: "{{HEADLINE}}"
   - Position: Bottom-center safe zone (y:636px), centered (35mm arthouse cinema-subtitle placement)
   - Font: Inter, 36px, regular, lowercase, +0.04em
   - Color: #F5F2EB, 100%
   - Effects: Crisp drop shadow 0 2px 8px rgba(5,4,10,0.85) over whisper-soft bottom linear scrim

3. SUBTITLE
   - Text: "{{SUBTITLE}}"
   - Position: Directly beneath Main Headline (y:678px), centered (set Text: NONE for pure single-line confession stills)
   - Font: Courier Prime, 12px, regular, lowercase, +0.08em
   - Color: #E6DDD0, 72%
   - Effects: Subtle shadow 0 1px 5px rgba(5,4,10,0.8)

[RULES]
- Main thumbnail text must be a 3-to-5-word all-lowercase first-person confession or urgent command ending in a period (e.g., "i need the rush.", "look at me.", "don't slow down.") that creates call-and-response tension without repeating the video title verbatim.
- Keep a discreet uppercase "SILVER SPOON MUSIC" micro-label in Courier Prime monospace (12px, 0.12em tracking, 60% opacity) centered at the top edge.
- Keep 35mm neon motion-blur cinema photography dominating the canvas with zero borders, boxes, or clickbait banners.
- No duration badges or runtime pills ("1 HOUR", "60 MIN") unless explicitly added to [TEXT LAYERS].`,
			UpdatedAt: now,
		},
	}
}

func presetsFilePath(cacheDir string) string {
	return filepath.Join(cacheDir, "thumbnail_presets.json")
}

func presetRefsDir(cacheDir string) string {
	return filepath.Join(cacheDir, "preset_refs")
}

// ListThumbnailPresets returns all saved Creative Direction Presets, seeding defaults on first run.
func ListThumbnailPresets(cacheDir string) ([]model.ThumbnailPreset, error) {
	presetMu.Lock()
	defer presetMu.Unlock()
	return readOrSeedPresetsLocked(cacheDir)
}

// GetThumbnailPreset loads a single Creative Direction Preset by ID, returning nil if absent.
func GetThumbnailPreset(cacheDir, id string) *model.ThumbnailPreset {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	list, err := ListThumbnailPresets(cacheDir)
	if err != nil {
		return nil
	}
	for i := range list {
		if list[i].ID == id {
			cp := list[i]
			return &cp
		}
	}
	return nil
}

// SaveThumbnailPreset creates or updates a Creative Direction Preset.
func SaveThumbnailPreset(cacheDir string, in model.ThumbnailPreset) ([]model.ThumbnailPreset, model.ThumbnailPreset, error) {
	presetMu.Lock()
	defer presetMu.Unlock()

	label := strings.TrimSpace(in.Label)
	if label == "" {
		return nil, model.ThumbnailPreset{}, fmt.Errorf("preset label is required")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, model.ThumbnailPreset{}, fmt.Errorf("preset prompt is required")
	}

	list, err := readOrSeedPresetsLocked(cacheDir)
	if err != nil {
		return nil, model.ThumbnailPreset{}, err
	}

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = fmt.Sprintf("%s_%d", strings.ReplaceAll(model.Slugify(label), "-", "_"), time.Now().UTC().Unix())
	}

	var saved model.ThumbnailPreset
	updated := false
	for i := range list {
		if list[i].ID == id {
			list[i].Label = label
			list[i].Prompt = prompt
			if strings.TrimSpace(in.ChannelURL) != "" {
				list[i].ChannelURL = strings.TrimSpace(in.ChannelURL)
			}
			list[i].AllowPeople = in.AllowPeople
			if in.ReferenceImages != nil {
				list[i].ReferenceImages = in.ReferenceImages
			}
			list[i].UpdatedAt = time.Now().UTC()
			saved = list[i]
			updated = true
			break
		}
	}
	if !updated {
		saved = model.ThumbnailPreset{
			ID:              id,
			Label:           label,
			ChannelURL:      strings.TrimSpace(in.ChannelURL),
			Prompt:          prompt,
			ReferenceImages: in.ReferenceImages,
			AllowPeople:     in.AllowPeople,
			UpdatedAt:       time.Now().UTC(),
		}
		list = append(list, saved)
	}
	if err := writePresetsLocked(cacheDir, list); err != nil {
		return nil, model.ThumbnailPreset{}, err
	}
	return list, saved, nil
}

// UpsertChannelThumbnailPreset copies downloaded channel thumbnails into outputs/_cache/preset_refs/
// and creates or updates a deterministic channel Creative Direction Preset.
func UpsertChannelThumbnailPreset(cacheDir, channelName, channelURL, prompt string, localThumbPaths []string) (model.ThumbnailPreset, error) {
	presetMu.Lock()
	defer presetMu.Unlock()

	name := strings.TrimSpace(channelName)
	if name == "" {
		name = "YouTube Channel"
	}
	slug := strings.ReplaceAll(model.Slugify(name), "-", "_")
	if slug == "" || slug == "project" {
		slug = fmt.Sprintf("channel_%d", time.Now().UTC().Unix())
	}
	id := "ch_" + slug

	dir := presetRefsDir(cacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return model.ThumbnailPreset{}, err
	}

	var refURLs []string
	for i, src := range localThumbPaths {
		if len(refURLs) >= 5 {
			break
		}
		src = strings.TrimSpace(src)
		if src == "" {
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil || len(data) == 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(src))
		if ext == "" {
			ext = ".jpg"
		}
		fname := fmt.Sprintf("%s_ref_%d%s", id, i+1, ext)
		if err := os.WriteFile(filepath.Join(dir, fname), data, 0o644); err != nil {
			continue
		}
		refURLs = append(refURLs, "/outputs/_cache/preset_refs/"+fname)
	}

	list, err := readOrSeedPresetsLocked(cacheDir)
	if err != nil {
		return model.ThumbnailPreset{}, err
	}

	cleanPrompt := strings.TrimSpace(prompt)
	if cleanPrompt == "" {
		cleanPrompt = fmt.Sprintf("Editorial YouTube music thumbnail art direction inspired by %s: clean readable typography in quiet negative space, rich atmospheric contrast, subtle film grain, zero clutter.", name)
	}

	now := time.Now().UTC()
	var saved model.ThumbnailPreset
	updated := false
	for i := range list {
		if list[i].ID == id {
			list[i].Label = name + " (Channel Style)"
			list[i].ChannelURL = strings.TrimSpace(channelURL)
			list[i].Prompt = cleanPrompt
			if len(refURLs) > 0 {
				list[i].ReferenceImages = refURLs
			}
			list[i].UpdatedAt = now
			saved = list[i]
			updated = true
			break
		}
	}
	if !updated {
		saved = model.ThumbnailPreset{
			ID:              id,
			Label:           name + " (Channel Style)",
			ChannelURL:      strings.TrimSpace(channelURL),
			Prompt:          cleanPrompt,
			ReferenceImages: refURLs,
			UpdatedAt:       now,
		}
		list = append(list, saved)
	}
	if err := writePresetsLocked(cacheDir, list); err != nil {
		return model.ThumbnailPreset{}, err
	}
	return saved, nil
}

// DeleteThumbnailPreset removes a preset by ID.
func DeleteThumbnailPreset(cacheDir, id string) ([]model.ThumbnailPreset, error) {
	presetMu.Lock()
	defer presetMu.Unlock()

	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("preset id is required")
	}
	list, err := readOrSeedPresetsLocked(cacheDir)
	if err != nil {
		return nil, err
	}
	out := make([]model.ThumbnailPreset, 0, len(list))
	found := false
	for _, p := range list {
		if p.ID == id {
			found = true
			continue
		}
		out = append(out, p)
	}
	if !found {
		return nil, fmt.Errorf("preset %q not found", id)
	}
	if err := writePresetsLocked(cacheDir, out); err != nil {
		return nil, err
	}
	return out, nil
}

// AddPresetReferenceImage stores an uploaded reference image for a preset under outputs/_cache/preset_refs/.
func AddPresetReferenceImage(cacheDir, presetID, origFilename string, data []byte) ([]model.ThumbnailPreset, model.ThumbnailPreset, error) {
	presetMu.Lock()
	defer presetMu.Unlock()

	list, err := readOrSeedPresetsLocked(cacheDir)
	if err != nil {
		return nil, model.ThumbnailPreset{}, err
	}
	idx := -1
	for i := range list {
		if list[i].ID == presetID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, model.ThumbnailPreset{}, fmt.Errorf("preset %q not found", presetID)
	}

	dir := presetRefsDir(cacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, model.ThumbnailPreset{}, err
	}
	ext := strings.ToLower(filepath.Ext(origFilename))
	if ext == "" {
		ext = ".jpg"
	}
	safeName := fmt.Sprintf("%s_%d%s", model.Slugify(presetID), time.Now().UTC().UnixNano(), ext)
	dst := filepath.Join(dir, safeName)
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return nil, model.ThumbnailPreset{}, err
	}

	relURL := "/outputs/_cache/preset_refs/" + safeName
	list[idx].ReferenceImages = append(list[idx].ReferenceImages, relURL)
	list[idx].UpdatedAt = time.Now().UTC()
	if err := writePresetsLocked(cacheDir, list); err != nil {
		return nil, model.ThumbnailPreset{}, err
	}
	return list, list[idx], nil
}

// RemovePresetReferenceImage detaches a reference image URL from a preset and deletes its local file if inside preset_refs.
func RemovePresetReferenceImage(cacheDir, presetID, imgURL string) ([]model.ThumbnailPreset, model.ThumbnailPreset, error) {
	presetMu.Lock()
	defer presetMu.Unlock()

	list, err := readOrSeedPresetsLocked(cacheDir)
	if err != nil {
		return nil, model.ThumbnailPreset{}, err
	}
	idx := -1
	for i := range list {
		if list[i].ID == presetID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, model.ThumbnailPreset{}, fmt.Errorf("preset %q not found", presetID)
	}

	next := make([]string, 0, len(list[idx].ReferenceImages))
	for _, u := range list[idx].ReferenceImages {
		if u == imgURL {
			if strings.HasPrefix(u, "/outputs/_cache/preset_refs/") {
				fname := filepath.Base(u)
				_ = os.Remove(filepath.Join(presetRefsDir(cacheDir), fname))
			}
			continue
		}
		next = append(next, u)
	}
	list[idx].ReferenceImages = next
	list[idx].UpdatedAt = time.Now().UTC()
	if err := writePresetsLocked(cacheDir, list); err != nil {
		return nil, model.ThumbnailPreset{}, err
	}
	return list, list[idx], nil
}

func readOrSeedPresetsLocked(cacheDir string) ([]model.ThumbnailPreset, error) {
	target := presetsFilePath(cacheDir)
	b, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			defaults := defaultThumbnailPresets()
			_ = writePresetsLocked(cacheDir, defaults)
			return defaults, nil
		}
		return nil, err
	}
	var list []model.ThumbnailPreset
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	if list == nil {
		list = []model.ThumbnailPreset{}
	}
	return list, nil
}

func writePresetsLocked(cacheDir string, list []model.ThumbnailPreset) error {
	target := presetsFilePath(cacheDir)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}
