package youtube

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

var seoPresetMu sync.Mutex

func defaultSEOSkillPresets() []model.SEOSkillPreset {
	now := time.Now().UTC()
	return []model.SEOSkillPreset{
		{
			ID:               "high_ctr_ambient_focus",
			Label:            "High-CTR Ambient & Focus Mix",
			Prompt:           "Write crisp, human-sounding YouTube music titles and natural descriptions built for Browse/Homepage click-through: pair a clear atmosphere or concrete listening moment with honest musical character. Treat any title patterns as loose creative inspiration rather than rigid templates, and avoid keyword stuffing, tag dumps, or robotic ALL-CAPS spam.",
			TitleFormulas:    "Loose inspiration only (vary openings and framing): [Atmospheric Scene or Place] — [Genre] for [Activity] | [Duration Cue] OR [Specific Listening Moment]: [Instrument Texture & Mood] ([Duration Cue])",
			DescriptionRules: "Open with 2-3 clear, natural human sentences describing the room, mood, and instruments as if recommending the music to a friend. Skip keyword stuffing, tag dumps, and stacked activity lists, never include URLs, then let Chapters, Artwork credit (@handle), and 3 tight hashtags follow.",
			TagStrategy:      "Balance 3 layers within 500 chars: (1) broad homepage/browse music categories, (2) high-intent listening scenarios (study/work/sleep/cafe), and (3) specific instrument + subgenre mood clusters for Suggested Video sidebar adjacency.",
			SeedTags:         []string{"instrumental music", "focus music", "study playlist", "late night music", "background music for work", "relaxing instrumental", "ambient music mix"},
			Hashtags:         []string{"#InstrumentalMix", "#FocusMusic", "#LateNightVibes"},
			UpdatedAt:        now,
		},
		{
			ID:               "browse_recommended_discovery",
			Label:            "Browse & Recommended Discovery",
			Prompt:           "Optimize for YouTube Homepage (Browse Features) and Up-Next Suggested Video recommendations using natural, curiosity-sparking human phrasing (< 70 chars ideal, hard max 100), clear and unforced opening sentences in the description, and tightly clustered adjacent-viewer tags. Never stuff keywords or dump tags into the description.",
			TitleFormulas:    "Loose inspiration only (vary openings and voice): Music for [Specific Relatable Moment] — [Subgenre Mood] OR [Sensory Vignette] | [Warm Genre] for [Quiet Intention]",
			DescriptionRules: "Write 2-3 plainspoken, warm sentences that match the title's mood and sound naturally without mechanically repeating keywords or stacking lists of buzzwords. Keep it concise and human.",
			TagStrategy:      "Target adjacent recommendation graphs: pair 4 broad browse anchors with 6-8 exact listener-scenario phrases and 4-6 sonic texture tags (instruments, tempo feel, era).",
			SeedTags:         []string{"chill music playlist", "music to relax", "aesthetic playlist", "coffee shop ambience", "deep focus playlist", "calm background music"},
			Hashtags:         []string{"#ChillPlaylist", "#MusicForFocus", "#AmbientMix"},
			UpdatedAt:        now,
		},
		{
			ID:    "midnight_rush_35mm_jazz",
			Label: "35mm Midnight Rush Jazz (SEO & Discovery)",
			Prompt: "1. Anchor all packaging strictly to the opening 3 minutes of audio—audit the actual tempo, instrumentation, and momentum (e.g., flashy piano cascades, strutting basslines, punchy brass, wild sax) instead of defaulting to slow, melancholic clichés from later tracks.\n" +
				"2. Reframe emotional themes (like \"human neediness\" or longing) through a restless, hungry, obsessive, and adrenaline-fueled lens—chasing validation, craving a rush, or speeding across a neon city at midnight—matching 35mm night-film aesthetics (motion-blur light trails, Wong Kar-wai or Good Time cinema stills).\n" +
				"3. Write ultra-punchy, max 4-word all-lowercase titles ending with a period (`.`), completely stripping away genre labels, durations, pipes (`|`), or brackets so the title hits like an indie film frame or an intrusive midnight thought.\n" +
				"4. Engineer every title as a call-and-response pair with a 3-to-5-word all-lowercase thumbnail hook (ending in a period) written as a raw first-person confession or urgent command ('i need the rush.', 'look at me.', 'don't slow down.') that amplifies the visual tension without repeating the title.\n" +
				"5. Keep descriptions and metadata sleek, cinematic, and friction-free—zero clickbait ALL-CAPS, zero SEO walls of text—while locking onto a tight 18-20 tag cluster around high-energy night jazz, midnight drives, and cinematic mood playlists to train YouTube's Browse and Suggested graph.",
			TitleFormulas:    "All-lowercase, razor-sharp micro-titles (max 4 words, 18–30 chars for instant mobile legibility) ending with a simple period and zero separators, emojis, or genre jargon. Built around three high-tension cinematic Browse formulas: (1) Obsessive Craving / Validation Hooks ('addicted to the [noun].' / 'obsessed with [verb-ing].' / 'desperate for the [noun].'); (2) Midnight Momentum / Restlessness ('chasing a reckless [noun].' / 'too [adjective] to sleep.'); and (3) Visual-Emotional Juxtaposition ('[35mm night motif], [visceral feeling].' e.g., 'neon rush, hungry hearts.' / 'motion blur, restless desire.'). Always paired with a complementary 3-to-5-word all-lowercase thumbnail text confession or plea ('i need the rush.', 'look at me.', 'this is so addictive.', 'can't stop chasing you.', 'just one more night.') to create immediate psychological intrigue.",
			DescriptionRules: "Minimal, atmosphere-first 4-block structure that preserves the 35mm midnight-film immersion with zero SEO clutter: (1) One visceral, scene-setting sentence validating the opening energy and mood ('Fast jazz, punchy brass, and restless midnight momentum for neon drives, late-night sprints, and chasing the rush.'); (2) Clean tracklist/timestamps marking the opening peak and mood transitions; (3) Minimal streaming links and photography/visual credits; (4) Subtle copyright and channel sign-off line.",
			TagStrategy:      "Use a tightly repeated 3-tier cluster across uploads to bridge high-energy jazz fans with cinematic late-night mood listeners: (1) Broad Browse & Mood Anchors ('late night jazz', 'upbeat jazz', 'night drive music', 'midnight playlist') to tap high-volume Homepage pools; (2) Cinematic & Visual Bridges ('wong kar wai vibe', 'noir jazz', 'neon city music', 'city night jazz', 'cinematic jazz') to trigger Suggested Videos alongside 35mm aesthetic mixes and film-scored playlists; and (3) Visceral Energy & Instrument Long-Tails ('fast jazz', 'high energy jazz', 'energetic jazz', 'restless night music', 'saxophone jazz', 'piano jazz', 'bebop jazz') to retain viewers who click specifically for the adrenaline-fueled opening rush.",
			SeedTags:         []string{"late night jazz", "upbeat jazz", "night drive music", "midnight playlist", "fast jazz", "high energy jazz", "noir jazz", "neon city music", "city night jazz", "saxophone jazz", "piano jazz", "wong kar wai vibe", "late night playlist", "restless night music", "energetic jazz", "night drive jazz", "cinematic jazz", "jazz playlist", "midnight jazz", "bebop jazz"},
			Hashtags:         []string{"#LateNightJazz", "#NightDrive", "#CinematicVibes"},
			UpdatedAt:        now,
		},
	}
}

func seoPresetsFilePath(cacheDir string) string {
	return filepath.Join(cacheDir, "seo_presets.json")
}

// ListSEOSkillPresets returns all saved SEO & Discovery Skill Prompt presets, seeding defaults on first run.
func ListSEOSkillPresets(cacheDir string) ([]model.SEOSkillPreset, error) {
	seoPresetMu.Lock()
	defer seoPresetMu.Unlock()
	return readOrSeedSEOPresetsLocked(cacheDir)
}

// GetSEOSkillPreset loads one SEO Skill Preset by ID, returning nil if absent.
func GetSEOSkillPreset(cacheDir, id string) *model.SEOSkillPreset {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	list, err := ListSEOSkillPresets(cacheDir)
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

// SaveSEOSkillPreset creates or updates an SEO & Discovery Skill Prompt preset.
func SaveSEOSkillPreset(cacheDir string, in model.SEOSkillPreset) ([]model.SEOSkillPreset, model.SEOSkillPreset, error) {
	seoPresetMu.Lock()
	defer seoPresetMu.Unlock()

	label := strings.TrimSpace(in.Label)
	if label == "" {
		return nil, model.SEOSkillPreset{}, fmt.Errorf("SEO preset label is required")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, model.SEOSkillPreset{}, fmt.Errorf("SEO preset prompt is required")
	}

	list, err := readOrSeedSEOPresetsLocked(cacheDir)
	if err != nil {
		return nil, model.SEOSkillPreset{}, err
	}

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = fmt.Sprintf("seo_%s_%d", strings.ReplaceAll(model.Slugify(label), "-", "_"), time.Now().UTC().Unix())
	}

	cleanTags := ClampYouTubeTags(in.SeedTags)
	cleanHashtags := normalizeHashtags(in.Hashtags)

	now := time.Now().UTC()
	var saved model.SEOSkillPreset
	updated := false
	for i := range list {
		if list[i].ID == id {
			list[i].Label = label
			if strings.TrimSpace(in.ChannelURL) != "" {
				list[i].ChannelURL = strings.TrimSpace(in.ChannelURL)
			}
			list[i].Prompt = prompt
			list[i].TitleFormulas = strings.TrimSpace(in.TitleFormulas)
			list[i].DescriptionRules = strings.TrimSpace(in.DescriptionRules)
			list[i].TagStrategy = strings.TrimSpace(in.TagStrategy)
			list[i].SeedTags = cleanTags
			list[i].Hashtags = cleanHashtags
			list[i].UpdatedAt = now
			saved = list[i]
			updated = true
			break
		}
	}
	if !updated {
		saved = model.SEOSkillPreset{
			ID:               id,
			Label:            label,
			ChannelURL:       strings.TrimSpace(in.ChannelURL),
			Prompt:           prompt,
			TitleFormulas:    strings.TrimSpace(in.TitleFormulas),
			DescriptionRules: strings.TrimSpace(in.DescriptionRules),
			TagStrategy:      strings.TrimSpace(in.TagStrategy),
			SeedTags:         cleanTags,
			Hashtags:         cleanHashtags,
			UpdatedAt:        now,
		}
		list = append(list, saved)
	}
	if err := writeSEOPresetsLocked(cacheDir, list); err != nil {
		return nil, model.SEOSkillPreset{}, err
	}
	return list, saved, nil
}

// DeleteSEOSkillPreset deletes an SEO preset by ID.
func DeleteSEOSkillPreset(cacheDir, id string) ([]model.SEOSkillPreset, error) {
	seoPresetMu.Lock()
	defer seoPresetMu.Unlock()

	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("SEO preset id is required")
	}
	list, err := readOrSeedSEOPresetsLocked(cacheDir)
	if err != nil {
		return nil, err
	}
	out := make([]model.SEOSkillPreset, 0, len(list))
	found := false
	for _, p := range list {
		if p.ID == id {
			found = true
			continue
		}
		out = append(out, p)
	}
	if !found {
		return nil, fmt.Errorf("SEO preset %q not found", id)
	}
	if err := writeSEOPresetsLocked(cacheDir, out); err != nil {
		return nil, err
	}
	return out, nil
}

func readOrSeedSEOPresetsLocked(cacheDir string) ([]model.SEOSkillPreset, error) {
	target := seoPresetsFilePath(cacheDir)
	b, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			defaults := defaultSEOSkillPresets()
			_ = writeSEOPresetsLocked(cacheDir, defaults)
			return defaults, nil
		}
		return nil, err
	}
	var list []model.SEOSkillPreset
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	if list == nil {
		list = []model.SEOSkillPreset{}
	}
	return list, nil
}

func writeSEOPresetsLocked(cacheDir string, list []model.SEOSkillPreset) error {
	target := seoPresetsFilePath(cacheDir)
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
