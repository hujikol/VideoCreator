package youtube

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/model"
)

func TestEnforceGuardsAndDescription(t *testing.T) {
	longTitle := strings.Repeat("Midnight Jazz Vibes ", 10)
	var manyTags []string
	for i := 0; i < 40; i++ {
		manyTags = append(manyTags, strings.Repeat("jazztag", 3))
	}

	pkg := &model.SeoPackage{
		TitleOptions:    []string{longTitle},
		HookParagraph:   strings.Repeat("Warm nocturnal grooves. ", 10),
		Tags:            manyTags,
		Hashtags:        []string{"Jazz", "#LateNight", "#Study Mix", "#ExtraFourth"},
		RelatedVideoIDs: []string{"real123", "hallucinated999"},
	}

	catalog := map[string]model.ChannelVideo{
		"real123": {ID: "real123", Title: "Velvet Hour Mix", URL: "https://www.youtube.com/watch?v=real123"},
	}
	chapters := []model.Chapter{
		{Index: 1, Title: "Alto Sax Session", Timestamp: "00:00"},
		{Index: 2, Title: "Guitar Session", Timestamp: "03:00"},
		{Index: 3, Title: "Pure Acoustic Finale", Timestamp: "06:00"},
	}

	EnforceGuards(pkg, chapters, "Photo by Jane on Unsplash", catalog)

	if utf8.RuneCountInString(pkg.SelectedTitle) > 100 {
		t.Fatalf("title exceeded 100 chars: %d", utf8.RuneCountInString(pkg.SelectedTitle))
	}
	if utf8.RuneCountInString(pkg.Description) > 5000 {
		t.Fatalf("description exceeded 5000 chars")
	}
	if len(pkg.Hashtags) != 3 {
		t.Fatalf("expected max 3 hashtags, got %v", pkg.Hashtags)
	}
	if pkg.Hashtags[0] != "#Jazz" || pkg.Hashtags[2] != "#StudyMix" {
		t.Fatalf("unexpected normalized hashtags: %v", pkg.Hashtags)
	}
	if len(pkg.RelatedVideoIDs) != 1 || pkg.RelatedVideoIDs[0] != "real123" {
		t.Fatalf("expected hallucinated video ID stripped, got %v", pkg.RelatedVideoIDs)
	}
	if strings.Contains(pkg.Description, "hallucinated999") {
		t.Fatalf("hallucinated video leaked into description")
	}
	if !strings.Contains(pkg.Description, "00:00 Alto Sax Session") {
		t.Fatalf("chapters missing from description")
	}
	joinedTags := strings.Join(pkg.Tags, ",")
	if utf8.RuneCountInString(joinedTags) > 500 {
		t.Fatalf("tags exceeded 500 chars: %d", utf8.RuneCountInString(joinedTags))
	}
}

func TestBuildDescriptionStrict5000LimitPreservesHashtags(t *testing.T) {
	var manyChapters []model.Chapter
	for i := 1; i <= 250; i++ {
		manyChapters = append(manyChapters, model.Chapter{
			Index:     i,
			Timestamp: "01:23:45",
			Title:     "Extended Nocturnal Saxophone Improvisation Movement Number",
		})
	}
	desc := BuildDescription(
		"Warm nocturnal jazz session.",
		nil,
		manyChapters,
		"Photo by Jane on Pexels",
		[]string{"#JazzMix", "#LateNight", "#StudyMusic"},
	)
	if utf8.RuneCountInString(desc) > 5000 {
		t.Fatalf("description exceeded 5000 runes: %d", utf8.RuneCountInString(desc))
	}
	if !strings.Contains(desc, "#JazzMix #LateNight #StudyMusic") {
		t.Fatalf("hashtags were truncated out of description: %s", desc[len(desc)-120:])
	}
	if !strings.Contains(desc, "Photo by Jane on Pexels") {
		t.Fatalf("attribution missing after clamping")
	}
}

func TestDescriptionNoLinksAndAtUsername(t *testing.T) {
	related := []model.ChannelVideo{
		{ID: "abc", Title: "Velvet Hour Mix", URL: "https://www.youtube.com/watch?v=abc"},
	}
	chapters := []model.Chapter{
		{Index: 1, Title: "Opening", Timestamp: "0:00:00"},
	}
	desc := BuildDescription(
		"Warm jazz mix. Check https://example.com/promo for more.",
		related,
		chapters,
		"Photo by Unsplash Photographer on Unsplash (https://unsplash.com/@istin)",
		[]string{"#MidnightBebop", "#JazzMix"},
	)
	if strings.Contains(desc, "http://") || strings.Contains(desc, "https://") {
		t.Fatalf("description must not contain any URLs:\n%s", desc)
	}
	if !strings.Contains(desc, "Artwork: Photo by @istin on Unsplash") {
		t.Fatalf("expected @username artwork credit without URL:\n%s", desc)
	}
	if !strings.Contains(desc, "- Velvet Hour Mix") {
		t.Fatalf("expected related title without URL:\n%s", desc)
	}

	legacy := "Listen now (https://example.com)\n\nArtwork: Photo by Jane Doe on Pexels (https://www.pexels.com/@janedoe)\n\n#Jazz"
	sanitized := SanitizeDescriptionNoLinks(legacy)
	if strings.Contains(sanitized, "http://") || strings.Contains(sanitized, "https://") {
		t.Fatalf("SanitizeDescriptionNoLinks left URL behind:\n%s", sanitized)
	}
	if !strings.Contains(sanitized, "Artwork: Photo by Jane Doe on Pexels (@janedoe)") {
		t.Fatalf("expected @janedoe preserved in Artwork line:\n%s", sanitized)
	}
}

func TestYouTubeStudioGuardrailsAndSEOPresets(t *testing.T) {
	// Title guardrail: strips '<' and '>', collapses newlines, enforces <= 100 runes.
	title := ClampYouTubeTitle("  <Midnight> Jazz\nSession > " + strings.Repeat("A", 120))
	if strings.ContainsAny(title, "<>\n") {
		t.Fatalf("title leaked forbidden chars: %q", title)
	}
	if utf8.RuneCountInString(title) != 100 {
		t.Fatalf("expected clamped title length 100, got %d", utf8.RuneCountInString(title))
	}

	// Tags guardrail: YouTube Studio counts quotes (+2) around multi-word tags plus commas.
	// "jazz" (4) + "," (1) + "\"late night\"" (12) = 17
	gotCount := YouTubeTagsCharCount([]string{"jazz", "late night"})
	if gotCount != 17 {
		t.Fatalf("expected exact YouTube quoted-comma tag length 17, got %d", gotCount)
	}

	var bulky []string
	for i := 0; i < 40; i++ {
		bulky = append(bulky, "late night <jazz> mood tag "+strings.Repeat("x", i%5+1))
	}
	clamped := ClampYouTubeTags(bulky)
	if len(clamped) == 0 {
		t.Fatalf("expected non-empty clamped tags")
	}
	if n := YouTubeTagsCharCount(clamped); n > 500 {
		t.Fatalf("clamped tags exceeded YouTube 500-char quoted budget: %d", n)
	}
	for _, tag := range clamped {
		if strings.ContainsAny(tag, "<>,\"") {
			t.Fatalf("tag leaked forbidden characters: %q", tag)
		}
	}

	// SEO Skill Presets CRUD.
	tmp := t.TempDir()
	seeded, err := ListSEOSkillPresets(tmp)
	if err != nil || len(seeded) < 2 {
		t.Fatalf("expected seeded SEO presets, got len=%d err=%v", len(seeded), err)
	}
	_, saved, err := SaveSEOSkillPreset(tmp, model.SEOSkillPreset{
		ID:            "ch_test",
		Label:         "Test Channel SEO",
		Prompt:        "Write high-CTR jazz titles.",
		TitleFormulas: "Mood — Genre | Activity",
		SeedTags:      []string{"midnight jazz", "<bad> tag", "midnight jazz"},
		Hashtags:      []string{"Jazz", "#LateNight"},
	})
	if err != nil {
		t.Fatalf("SaveSEOSkillPreset failed: %v", err)
	}
	if len(saved.SeedTags) != 2 || saved.SeedTags[1] != "bad tag" {
		t.Fatalf("expected sanitized deduplicated seed tags, got %+v", saved.SeedTags)
	}
	got := GetSEOSkillPreset(tmp, "ch_test")
	if got == nil || got.Label != "Test Channel SEO" {
		t.Fatalf("GetSEOSkillPreset failed: %+v", got)
	}
	afterDel, err := DeleteSEOSkillPreset(tmp, "ch_test")
	if err != nil || len(afterDel) != len(seeded) {
		t.Fatalf("DeleteSEOSkillPreset failed: len=%d err=%v", len(afterDel), err)
	}
}

func TestSingleTrackSEOFallbackOmitsCompilationLanguage(t *testing.T) {
	pkg := &model.SeoPackage{}
	fillFallbackSEO(pkg, "Velvet Rain", formatSingleDuration(195), nil, nil, true, 0)
	EnforceGuards(pkg, nil, "Photo by Jane on Unsplash", nil)

	lowerTitle := strings.ToLower(pkg.SelectedTitle)
	if strings.Contains(lowerTitle, "mix") || strings.Contains(lowerTitle, "hour") || strings.Contains(lowerTitle, "compilation") {
		t.Fatalf("single-track title should not use album/mix phrasing: %q", pkg.SelectedTitle)
	}
	if strings.Contains(pkg.Description, "Chapters:") {
		t.Fatalf("single-track video with nil chapters should not emit Chapters block:\n%s", pkg.Description)
	}
	if !strings.Contains(pkg.Description, "3:15") {
		t.Fatalf("expected formatted 3:15 track duration in hook, got:\n%s", pkg.Description)
	}
}

func TestTitleVarietyPromptAndAntiLoopFilter(t *testing.T) {
	catalog := &ChannelCatalog{
		Videos: []model.ChannelVideo{
			{ID: "v1", Title: "music to enter flowstate."},
		},
	}
	existing := &model.SeoPackage{
		SelectedTitle: "Midnight Bebop | Jazz Mix",
		TitleOptions:  []string{"Midnight Bebop | Jazz Mix", "2 hour playlist to unlock deep focus."},
	}
	avoid := collectAvoidTitles(existing, catalog, []string{
		"Midnight Bebop | Jazz Mix",
		"music to chill and unwind.",
		"this late night background music found you for a reason.",
	})
	if len(avoid) != 5 {
		t.Fatalf("expected 5 deduplicated avoid titles, got %d: %+v", len(avoid), avoid)
	}

	filtered := filterAndRankFreshTitles([]string{
		"music to enter flowstate",
		"MIDNIGHT BEBOP — JAZZ MIX",
		"this background music found you late night for a reason.",
		"Rainy Window Bebop for Late-Night Focus",
		"Velvet Tenor & Upright Bass After Midnight",
		"rainy window bebop for late night focus",
	}, avoid)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 fresh unique titles after anti-loop + overlap filter, got %d: %+v", len(filtered), filtered)
	}
	if filtered[0] != "Rainy Window Bebop for Late-Night Focus" {
		t.Fatalf("unexpected top filtered title: %+v", filtered)
	}

	prompt := buildSEOPrompt(
		"Midnight Bebop",
		3600,
		"1 Hour",
		[]string{"Alto Sax Session", "Trumpet Session"},
		[]string{"bebop jazz", "late night jazz"},
		"",
		SEOOptions{
			SEOPreset: &model.SEOSkillPreset{
				Label:         "Stoic State",
				Prompt:        "Ultra-short lowercase titles.",
				TitleFormulas: `music to enter flowstate`,
			},
			AvoidTitles:   avoid,
			VariationSeed: 2,
		},
		false,
		"",
	)
	for _, want := range []string{
		"NEVER copy example titles verbatim",
		"1-word/2-word swaps",
		"same first 2 words",
		"generate 7 genuinely creative, non-overlapping title_options",
		"FORBIDDEN / ALREADY-SHOWN TITLES",
		"music to chill and unwind.",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected SEO prompt to contain %q", want)
		}
	}

	if titleVariationLens(0) == titleVariationLens(1) || titleVariationLens(1) == titleVariationLens(2) {
		t.Fatalf("expected distinct variation lenses for consecutive seeds")
	}

	pkg0 := &model.SeoPackage{}
	pkg1 := &model.SeoPackage{}
	fillFallbackSEO(pkg0, "Midnight Bebop", "1 Hour", nil, nil, false, 0)
	fillFallbackSEO(pkg1, "Midnight Bebop", "1 Hour", nil, nil, false, 1)
	if pkg0.SelectedTitle == pkg1.SelectedTitle {
		t.Fatalf("expected fillFallbackSEO to rotate first title across variation seeds: %q", pkg0.SelectedTitle)
	}
	if len(pkg0.TitleOptions) != 5 || len(pkg1.TitleOptions) != 5 {
		t.Fatalf("expected 5 fallback title options, got %d / %d", len(pkg0.TitleOptions), len(pkg1.TitleOptions))
	}
}

func TestHumanizedDescriptionPromptAndSanitizer(t *testing.T) {
	preset := &model.SEOSkillPreset{
		ID:               "ch_sileo",
		Label:            "SILEO (SEO & Discovery)",
		Prompt:           "Strictly lowercase, 4-7 word titles ending in a single period ('.').",
		TitleFormulas:    `quiet jazz for overthinkers.`,
		DescriptionRules: "Calm 2-sentence editorial thesis + quiet positioning paragraph.",
		SeedTags:         []string{"deep focus music", "ambient jazz"},
	}
	style := &model.ChannelStyleProfile{
		ID:          "sileo",
		ChannelName: "SILEO",
		TopVideos: []model.TopChannelVideo{
			{
				ID:    "v1",
				Title: "quiet jazz for overthinkers.",
				DescriptionExcerpt: "Certain states of mind cannot be reached through effort alone.\n" +
					"Listen on Spotify https://open.spotify.com/test\n" +
					"Mail: contact@sileo.example\n" +
					"This is NOT AI, please support the artists.\n" +
					"SILEO is an experimental workspace for sound and light.",
			},
		},
	}

	prompt := buildSEOPrompt(
		"Blue Minor Turnaround",
		3349,
		"55 Min Mix",
		[]string{"Blue Minor Turnaround", "Velvet Muted Swing"},
		[]string{"ambient jazz", "deep focus"},
		"",
		SEOOptions{
			SEOPreset:     preset,
			Style:         style,
			SelectedTitle: "brass textures for a quiet room.",
		},
		false,
		"",
	)

	for _, want := range []string{
		"Skip keyword stuffing, tag dumps",
		"No forced triads / Rule of Three",
		`No "not X, but Y"`,
		`No staged openers ("Settle into"`,
		`zero false "not AI" / "no AI" claims`,
		`Active Selected Video Title (align description naturally with this title): "brass textures for a quiet room."`,
		"Reference Channel Creative & Voice Benchmarks:",
		"Voice & Cadence Sample #1",
		"Certain states of mind cannot be reached through effort alone.",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected humanized prompt to contain %q", want)
		}
	}
	for _, leak := range []string{
		"open.spotify.com",
		"contact@sileo.example",
		"This is NOT AI",
		"SILEO is an experimental workspace",
	} {
		if strings.Contains(prompt, leak) {
			t.Fatalf("voice sample leaked boilerplate %q into prompt", leak)
		}
	}

	dirtyHook := "## Late Night Notes\n\n" +
		"“To be everywhere is to be nowhere.” — Seneca\n\n" +
		"A **quiet** piano and upright bass recording for late-night reading.\n\n" +
		"Keywords: jazz music, study jazz, focus music\n" +
		"jazz music, study music, focus music, ambient jazz, chill music, night music, work music\n" +
		"#Jazz #Focus #LateNight"
	clean := SanitizeHumanDescriptionHook(dirtyHook)
	if strings.Contains(clean, "## ") || strings.Contains(clean, "**") || strings.Contains(clean, "“") {
		t.Fatalf("expected markdown headings/bold and curly quotes stripped, got:\n%s", clean)
	}
	if strings.Contains(clean, "Keywords:") || strings.Contains(clean, "night music, work music") || strings.Contains(clean, "#Jazz #Focus") {
		t.Fatalf("expected tag/hashtag dumps stripped, got:\n%s", clean)
	}
	if !strings.Contains(clean, `"To be everywhere is to be nowhere." — Seneca`) || !strings.Contains(clean, "A quiet piano and upright bass recording") {
		t.Fatalf("expected natural prose and quote attribution preserved, got:\n%s", clean)
	}
}

func TestCreativeFiveTitleOptionsAndAntiCloneSelection(t *testing.T) {
	preset := &model.SEOSkillPreset{
		ID:            "ch_lost_sounds",
		Label:         "Lost Sounds",
		Prompt:        "Write all-lowercase Browse titles ending with a period.",
		TitleFormulas: `Examples: "music for whatever this feeling is." and "[No AI] [Mood]"`,
	}
	style := &model.ChannelStyleProfile{
		TopVideos: []model.TopChannelVideo{
			{Title: "it's 3am, you should be asleep"},
			{Title: "wasted dreams."},
		},
	}
	refs := extractPresetExampleTitles(preset, style)
	for _, r := range refs {
		if strings.ContainsAny(r, "[]") {
			t.Fatalf("expected template placeholder excluded from example refs, got %q", r)
		}
	}
	if len(refs) < 3 {
		t.Fatalf("expected extracted example refs, got %+v", refs)
	}

	candidates := []string{
		"jazz for whatever this feeling is.",           // 1-word clone of preset example
		"brass playing in an empty hallway.",            // fresh 1
		"brass playing past the last train.",            // shares first 2 words ("brass playing")
		"three a.m. rain on the studio window.",         // fresh 2
		"warm tenor sax when the street goes quiet.",    // fresh 3
		"a late table by the bar, half past midnight.",  // fresh 4
		"notes kept for the hour before sleep.",         // fresh 5
	}
	avoid := []string{"already used midnight song."}
	fallback := buildFallbackTitles("Blue Minor Turnaround", "55 Min Mix", preset, nil, false, 0)

	chosen := selectDistinctTitleOptions(candidates, avoid, refs, fallback, TargetTitleOptionCount)
	if len(chosen) != 5 {
		t.Fatalf("expected 5 title options, got %d: %+v", len(chosen), chosen)
	}
	seenF2 := map[string]bool{}
	for _, title := range chosen {
		if title == "jazz for whatever this feeling is." {
			t.Fatalf("expected 1-word preset example clone to be demoted out of top 5, got %+v", chosen)
		}
		f2 := firstTwoWordsKey(title)
		if seenF2[f2] {
			t.Fatalf("duplicate first-2-words %q in selected titles: %+v", f2, chosen)
		}
		seenF2[f2] = true
	}

	// Topping up to 5 when LLM provides fewer fresh options.
	topped := selectDistinctTitleOptions([]string{"only one fresh title."}, avoid, refs, fallback, TargetTitleOptionCount)
	if len(topped) != 5 {
		t.Fatalf("expected top-up to 5 title options, got %d: %+v", len(topped), topped)
	}

	// Lowercase-period fallback adaptation + human prose check.
	pkg := &model.SeoPackage{}
	fillFallbackSEO(pkg, "Blue Minor Turnaround", "55 Min Mix", preset, nil, false, 0)
	if len(pkg.TitleOptions) != 5 {
		t.Fatalf("expected 5 fallback title options, got %d", len(pkg.TitleOptions))
	}
	for _, opt := range pkg.TitleOptions {
		if opt != strings.ToLower(opt) || !strings.HasSuffix(opt, ".") {
			t.Fatalf("expected lowercase trailing-period fallback title for preset, got %q", opt)
		}
	}
	if strings.Contains(pkg.HookParagraph, "Settle into") || strings.Contains(pkg.HookParagraph, "crafted for") {
		t.Fatalf("expected natural human fallback hook without AI clichés, got %q", pkg.HookParagraph)
	}
}

func TestResolveChannelProfileForSEOPreset(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, "outputs", "_cache")
	profDir := filepath.Join(cacheDir, "channel_profiles")
	if err := os.MkdirAll(profDir, 0o755); err != nil {
		t.Fatal(err)
	}
	prof := model.ChannelStyleProfile{
		ID:          "lost-sounds",
		ChannelName: "Lost Sounds",
		ChannelURL:  "https://www.youtube.com/@LSTSOUNDS",
	}
	b, _ := json.Marshal(prof)
	if err := os.WriteFile(filepath.Join(profDir, "lost-sounds.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{CacheDir: cacheDir}

	byID := ResolveChannelProfileForSEOPreset(cfg, &model.SEOSkillPreset{ID: "ch_lost_sounds"})
	if byID == nil || byID.ChannelName != "Lost Sounds" {
		t.Fatalf("expected profile resolved by ch_ ID, got %+v", byID)
	}

	byURL := ResolveChannelProfileForSEOPreset(cfg, &model.SEOSkillPreset{
		ID:         "custom_id",
		ChannelURL: "https://www.youtube.com/@LSTSOUNDS/",
	})
	if byURL == nil || byURL.ID != "lost-sounds" {
		t.Fatalf("expected profile resolved by ChannelURL, got %+v", byURL)
	}
}

func TestMidnightRushPresetAndThumbnailTextRegeneration(t *testing.T) {
	tmp := t.TempDir()
	presets, err := ListSEOSkillPresets(tmp)
	if err != nil {
		t.Fatalf("ListSEOSkillPresets: %v", err)
	}
	var rush *model.SEOSkillPreset
	for i := range presets {
		if presets[i].ID == "midnight_rush_35mm_jazz" {
			rush = &presets[i]
			break
		}
	}
	if rush == nil {
		t.Fatalf("expected midnight_rush_35mm_jazz in default SEO presets")
	}
	if len(rush.SeedTags) != 20 {
		t.Fatalf("expected 20 seed tags in midnight_rush_35mm_jazz, got %d", len(rush.SeedTags))
	}
	if n := YouTubeTagsCharCount(rush.SeedTags); n > MaxYouTubeTagsChars {
		t.Fatalf("expected midnight_rush_35mm_jazz seed tags <= 500 YT chars, got %d", n)
	}
	if len(rush.Hashtags) != 3 || rush.Hashtags[0] != "#LateNightJazz" || rush.Hashtags[2] != "#CinematicVibes" {
		t.Fatalf("unexpected midnight_rush_35mm_jazz hashtags: %+v", rush.Hashtags)
	}

	thumbPreset := &model.ThumbnailPreset{
		ID:     "midnight_rush_35mm_jazz",
		Label:  "35mm Midnight Rush Cinema",
		Prompt: "Keep Courier Prime 12px SILVER SPOON MUSIC centered at top edge.",
	}

	prompt := buildSEOPrompt(
		"Neon Midnight Rush",
		1800,
		"30 Min Mix",
		[]string{"Track One", "Track Two"},
		nil,
		"",
		SEOOptions{
			SEOPreset:           rush,
			ThumbnailPreset:     thumbPreset,
			ChannelBrand:        "Silver Spoon Music",
			SelectedTitle:       "addicted to the rush.",
			AvoidThumbnailTexts: []string{"i need the rush."},
		},
		false,
		"",
	)
	for _, want := range []string{
		`Active Thumbnail Creative Direction Preset ("35mm Midnight Rush Cinema")`,
		`SILVER SPOON MUSIC`,
		`PREVIOUSLY SHOWN THUMBNAIL TEXTS`,
		`"i need the rush."`,
		`call-and-response`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected SEO prompt to contain %q", want)
		}
	}

	pkg0, err := RegenerateSEOSectionWithOptions(
		nil,
		&config.Config{},
		nil,
		nil,
		"thumbnail_text",
		"Neon Midnight Rush",
		nil,
		nil,
		1800,
		"Photo by Jane on Unsplash",
		nil,
		nil,
		SEOOptions{
			SEOPreset:       rush,
			ThumbnailPreset: thumbPreset,
			ChannelBrand:    "Silver Spoon Music",
			VariationSeed:   0,
		},
		&model.SeoPackage{SelectedTitle: "addicted to the rush."},
	)
	if err != nil {
		t.Fatalf("RegenerateSEOSectionWithOptions(thumbnail_text, seed=0): %v", err)
	}
	pkg1, err := RegenerateSEOSectionWithOptions(
		nil,
		&config.Config{},
		nil,
		nil,
		"thumbnail_text",
		"Neon Midnight Rush",
		nil,
		nil,
		1800,
		"Photo by Jane on Unsplash",
		nil,
		nil,
		SEOOptions{
			SEOPreset:       rush,
			ThumbnailPreset: thumbPreset,
			ChannelBrand:    "Silver Spoon Music",
			VariationSeed:   1,
		},
		&model.SeoPackage{SelectedTitle: "addicted to the rush."},
	)
	if err != nil {
		t.Fatalf("RegenerateSEOSectionWithOptions(thumbnail_text, seed=1): %v", err)
	}
	if pkg0.ThumbnailHeadline == "" || pkg0.ThumbnailHeadline != strings.ToLower(pkg0.ThumbnailHeadline) || !strings.HasSuffix(pkg0.ThumbnailHeadline, ".") {
		t.Fatalf("expected lowercase period thumbnail headline, got %q", pkg0.ThumbnailHeadline)
	}
	if pkg0.ThumbnailSubtitle == "" {
		t.Fatalf("expected non-empty secondary thumbnail subtitle")
	}
	if pkg0.ThumbnailHeadline == pkg1.ThumbnailHeadline {
		t.Fatalf("expected variation seed to rotate thumbnail headline, both got %q", pkg0.ThumbnailHeadline)
	}
}

func TestTitlePromptIncludesMoodVisualStylePaletteAndThumbnailHeadline(t *testing.T) {
	prompt := buildSEOPrompt(
		"Neon Overdrive",
		2400,
		"40 Min Mix",
		[]string{"Midnight Dash", "Velvet Siren"},
		nil,
		"",
		SEOOptions{
			Mood: &model.AlbumMoodProfile{
				MainMood:     "Restless, hungry, adrenaline-fueled",
				GenreCore:    "High-energy bebop & brass jazz",
				EnergyLevel:  "High",
				TimeOfDay:    "Midnight",
				VisualVibe:   "35mm motion-blur neon street still, Wong Kar-wai rain",
				ColorPalette: "Crimson #E02A5C, midnight cobalt #143B6E, warm amber #E8B963",
			},
			ThumbnailPreset: &model.ThumbnailPreset{
				ID:     "midnight_rush_35mm_jazz",
				Label:  "35mm Midnight Rush Cinema",
				Prompt: "Authentic 35mm grain and neon halation.",
			},
			ThumbnailHeadline:    "i need the rush.",
			ThumbnailSubtitle:    "neon city drive",
			ThumbnailVisualStyle: "Focal Subject: Rain-streaked taxi lights; Color Palette: #F5F2EB, #E02A5C",
		},
		false,
		"",
	)

	for _, want := range []string{
		"Restless, hungry, adrenaline-fueled",
		"35mm motion-blur neon street still, Wong Kar-wai rain",
		"Crimson #E02A5C, midnight cobalt #143B6E, warm amber #E8B963",
		`Active Thumbnail Headline: "i need the rush."`,
		`Active Thumbnail Subtitle: "neon city drive"`,
		"Focal Subject: Rain-streaked taxi lights; Color Palette: #F5F2EB, #E02A5C",
		"do NOT repeat it verbatim as the video title",
		"Anchor titles to the detected album mood, visual style/atmosphere, color palette, and active thumbnail headline",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected SEO prompt to contain %q, got:\n%s", want, prompt)
		}
	}
}
