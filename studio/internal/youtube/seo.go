package youtube

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

const (
	MaxYouTubeTitleRunes       = 100
	MaxYouTubeTagsChars        = 500
	MaxYouTubeDescriptionRunes = 5000
	maxYouTubeDescriptionRunes = MaxYouTubeDescriptionRunes
	TargetTitleOptionCount     = 5
)

var (
	urlRe                 = regexp.MustCompile(`https?://[^\s)\]>]+`)
	handleInURLRe         = regexp.MustCompile(`/(@[A-Za-z0-9._-]+)`)
	emptyParensRe         = regexp.MustCompile(`\(\s*\)`)
	multiSpaceRe          = regexp.MustCompile(`[ \t]{2,}`)
	genericPhotoRe        = regexp.MustCompile(`(?i)\b(Unsplash Photographer|Pexels Photographer)\s+on\s+(Unsplash|Pexels)\s*\((@[A-Za-z0-9._-]+)\)`)
	emailRe               = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	mdBoldDoubleStarRe    = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	mdBoldUnderscoreRe    = regexp.MustCompile(`__([^_\n]+)__`)
	mdHeadingPrefixRe     = regexp.MustCompile(`^#{1,6}\s+`)
	tagDumpPrefixRe       = regexp.MustCompile(`(?i)^(keywords?|tags?|seo\s+tags?|search\s+terms?)\s*:`)
	onlyHashtagsLineRe    = regexp.MustCompile(`^\s*(#[A-Za-z0-9_]+\s*)+$`)
	doubleQuotedExampleRe = regexp.MustCompile(`"([^"\n]{8,95})"`)
	singleQuotedExampleRe = regexp.MustCompile(`'([^'\n]{8,95})'`)
)

// SEOOptions supplies optional style, SEO skill prompt preset, thumbnail preset, real album mood, brand name, anti-loop avoid history, active selected title, thumbnail text/visual context, and single-track context.
type SEOOptions struct {
	Style                *model.ChannelStyleProfile
	SEOPreset            *model.SEOSkillPreset
	ThumbnailPreset      *model.ThumbnailPreset
	Mood                 *model.AlbumMoodProfile
	ChannelBrand         string
	IsSingleTrack        bool
	AvoidTitles          []string
	AvoidThumbnailTexts  []string
	SelectedTitle        string
	ThumbnailHeadline    string
	ThumbnailSubtitle    string
	ThumbnailVisualStyle string
	VariationSeed        int
}

func normalizeTitleKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func collectAvoidTitles(existing *model.SeoPackage, catalog *ChannelCatalog, extra []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			return
		}
		key := normalizeTitleKey(clean)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, clean)
	}
	for _, t := range extra {
		add(t)
	}
	if existing != nil {
		add(existing.SelectedTitle)
		for _, t := range existing.TitleOptions {
			add(t)
		}
	}
	if catalog != nil {
		limit := len(catalog.Videos)
		if limit > 15 {
			limit = 15
		}
		for i := 0; i < limit; i++ {
			add(catalog.Videos[i].Title)
		}
	}
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

func titleTokenOverlap(a, b string) float64 {
	wa := strings.Fields(normalizeTitleKey(a))
	wb := strings.Fields(normalizeTitleKey(b))
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	setA := make(map[string]bool, len(wa))
	for _, w := range wa {
		setA[w] = true
	}
	union := make(map[string]bool, len(wa)+len(wb))
	for w := range setA {
		union[w] = true
	}
	inter := 0
	seenB := make(map[string]bool, len(wb))
	for _, w := range wb {
		if seenB[w] {
			continue
		}
		seenB[w] = true
		union[w] = true
		if setA[w] {
			inter++
		}
	}
	if len(union) == 0 {
		return 0
	}
	return float64(inter) / float64(len(union))
}

func filterAndRankFreshTitles(candidates []string, avoid []string) []string {
	avoidSet := make(map[string]bool, len(avoid))
	for _, a := range avoid {
		if k := normalizeTitleKey(a); k != "" {
			avoidSet[k] = true
		}
	}

	seenCand := map[string]bool{}
	var fresh []string
	var nearRepeat []string
	var repeated []string
	for _, raw := range candidates {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		key := normalizeTitleKey(clean)
		if key == "" || seenCand[key] {
			continue
		}
		seenCand[key] = true
		if avoidSet[key] {
			repeated = append(repeated, clean)
			continue
		}
		isNear := false
		for _, av := range avoid {
			if titleTokenOverlap(clean, av) >= 0.70 {
				isNear = true
				break
			}
		}
		if isNear {
			nearRepeat = append(nearRepeat, clean)
		} else {
			fresh = append(fresh, clean)
		}
	}
	if len(fresh) > 0 {
		return fresh
	}
	if len(nearRepeat) > 0 {
		return nearRepeat
	}
	return repeated
}

func titleVariationLens(seed int) string {
	lenses := []string{
		"sensory setting & atmospheric place imagery",
		"intimate second-person emotional headspace & relief",
		"concrete listener activity & deep-work flow scenario",
		"tactile instrument craft & analog sonic texture",
		"late-hour time-of-day vignette & quiet storytelling",
		"curiosity-sparking poetic twist & minimalist editorial hook",
	}
	if seed < 0 {
		seed = -seed
	}
	return lenses[seed%len(lenses)]
}

func firstTwoWordsKey(s string) string {
	fields := strings.Fields(normalizeTitleKey(s))
	if len(fields) == 0 {
		return ""
	}
	if len(fields) == 1 {
		return fields[0]
	}
	return fields[0] + " " + fields[1]
}

func maxTokenOverlap(cand string, list []string) float64 {
	best := 0.0
	for _, item := range list {
		if ov := titleTokenOverlap(cand, item); ov > best {
			best = ov
		}
	}
	return best
}

func extractPresetExampleTitles(preset *model.SEOSkillPreset, style *model.ChannelStyleProfile) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		clean := strings.TrimSpace(raw)
		if clean == "" || strings.ContainsAny(clean, "[]<>") {
			return
		}
		key := normalizeTitleKey(clean)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, clean)
	}
	if style != nil {
		limit := len(style.TopVideos)
		if limit > 8 {
			limit = 8
		}
		for i := 0; i < limit; i++ {
			add(style.TopVideos[i].Title)
		}
	}
	if preset != nil {
		for _, src := range []string{preset.TitleFormulas, preset.Prompt} {
			for _, m := range doubleQuotedExampleRe.FindAllStringSubmatch(src, -1) {
				if len(m) >= 2 {
					add(m[1])
				}
			}
			for _, m := range singleQuotedExampleRe.FindAllStringSubmatch(src, -1) {
				if len(m) >= 2 {
					add(m[1])
				}
			}
		}
	}
	return out
}

func selectDistinctTitleOptions(candidates, avoid, exampleRefs, fallback []string, target int) []string {
	if target <= 0 {
		target = TargetTitleOptionCount
	}
	avoidSet := make(map[string]bool, len(avoid))
	for _, a := range avoid {
		if k := normalizeTitleKey(a); k != "" {
			avoidSet[k] = true
		}
	}

	seenCand := map[string]bool{}
	var freshOriginal []string
	var freshExampleEcho []string
	var nearRepeat []string
	var repeated []string

	for _, raw := range candidates {
		clean := ClampYouTubeTitle(raw)
		if clean == "" {
			continue
		}
		key := normalizeTitleKey(clean)
		if key == "" || seenCand[key] {
			continue
		}
		seenCand[key] = true
		if avoidSet[key] {
			repeated = append(repeated, clean)
			continue
		}
		if maxTokenOverlap(clean, avoid) >= 0.70 {
			nearRepeat = append(nearRepeat, clean)
			continue
		}
		if maxTokenOverlap(clean, exampleRefs) >= 0.60 {
			freshExampleEcho = append(freshExampleEcho, clean)
			continue
		}
		freshOriginal = append(freshOriginal, clean)
	}

	chosen := make([]string, 0, target)
	chosenKeys := map[string]bool{}
	usedFirst2 := map[string]bool{}

	tryAdd := func(cand string, strictDiversity bool) bool {
		if len(chosen) >= target {
			return false
		}
		clean := ClampYouTubeTitle(cand)
		key := normalizeTitleKey(clean)
		if clean == "" || key == "" || chosenKeys[key] {
			return false
		}
		f2 := firstTwoWordsKey(clean)
		if strictDiversity {
			if f2 != "" && usedFirst2[f2] {
				return false
			}
			if maxTokenOverlap(clean, chosen) >= 0.60 {
				return false
			}
		}
		chosen = append(chosen, clean)
		chosenKeys[key] = true
		if f2 != "" {
			usedFirst2[f2] = true
		}
		return true
	}

	addTier := func(items []string, strictFirst bool) {
		if strictFirst {
			for _, c := range items {
				tryAdd(c, true)
			}
		}
		for _, c := range items {
			tryAdd(c, false)
		}
	}

	// Pass 1 & 2: fresh original candidates (diverse first, then remaining).
	addTier(freshOriginal, true)
	// Pass 3: fresh candidates that echoed preset examples.
	if len(chosen) < target {
		addTier(freshExampleEcho, true)
	}
	// Pass 4: fresh fallback titles not colliding with avoid.
	if len(chosen) < target {
		var freshFallback []string
		for _, fb := range fallback {
			clean := ClampYouTubeTitle(fb)
			key := normalizeTitleKey(clean)
			if clean == "" || key == "" || chosenKeys[key] || avoidSet[key] {
				continue
			}
			if maxTokenOverlap(clean, avoid) < 0.70 {
				freshFallback = append(freshFallback, clean)
			}
		}
		addTier(freshFallback, true)
	}
	// Pass 5: near-repeat candidates.
	if len(chosen) < target {
		addTier(nearRepeat, false)
	}
	// Pass 6: any remaining fallback titles.
	if len(chosen) < target {
		addTier(fallback, false)
	}
	// Pass 7: repeated candidates as last resort.
	if len(chosen) < target {
		addTier(repeated, false)
	}
	return chosen
}

func presetPrefersLowercase(preset *model.SEOSkillPreset) (lowercase bool, trailingPeriod bool) {
	if preset == nil {
		return false, false
	}
	low := strings.ToLower(preset.Prompt + "\n" + preset.TitleFormulas)
	lowercase = strings.Contains(low, "all-lowercase") ||
		strings.Contains(low, "strictly lowercase") ||
		strings.Contains(low, "100% lowercase") ||
		strings.Contains(low, "lowercase titles")
	trailingPeriod = strings.Contains(low, "ending with a period") ||
		strings.Contains(low, "trailing period") ||
		strings.Contains(low, "ending in a single period")
	return lowercase, trailingPeriod
}

func sanitizeVoiceSample(excerpt, channelName string) string {
	s := StripURLs(excerpt)
	if s == "" {
		return ""
	}
	s = emailRe.ReplaceAllString(s, "")
	chLow := strings.ToLower(strings.TrimSpace(channelName))
	var kept []string
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimSpace(multiSpaceRe.ReplaceAllString(rawLine, " "))
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		if chLow != "" && strings.Contains(low, chLow) {
			continue
		}
		if strings.Contains(low, "spotify") ||
			strings.Contains(low, "apple music") ||
			strings.Contains(low, "http") ||
			strings.Contains(low, "ig:") ||
			strings.Contains(low, "mail:") ||
			strings.Contains(low, "subscribe") ||
			strings.Contains(low, "help me reach") ||
			strings.Contains(low, "not ai") ||
			strings.Contains(low, "no ai") ||
			strings.Contains(low, "tracklist:") ||
			strings.Contains(low, "copyright") {
			continue
		}
		kept = append(kept, line)
	}
	return clampRunes(strings.Join(kept, "\n"), 360)
}

func extractReferenceVoiceSamples(style *model.ChannelStyleProfile, maxSamples int) []string {
	if style == nil || maxSamples <= 0 {
		return nil
	}
	var samples []string
	seen := map[string]bool{}
	for _, v := range style.TopVideos {
		cleaned := sanitizeVoiceSample(v.DescriptionExcerpt, style.ChannelName)
		if cleaned == "" {
			continue
		}
		key := normalizeTitleKey(cleaned)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		samples = append(samples, cleaned)
		if len(samples) >= maxSamples {
			break
		}
	}
	return samples
}

func isCommaTagDumpLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.ContainsAny(trimmed, ".!?") {
		return false
	}
	parts := strings.Split(trimmed, ",")
	if len(parts) < 6 {
		return false
	}
	totalWords := 0
	nonEmpty := 0
	for _, p := range parts {
		words := strings.Fields(strings.TrimSpace(p))
		if len(words) > 0 {
			totalWords += len(words)
			nonEmpty++
		}
	}
	if nonEmpty < 6 {
		return false
	}
	return float64(totalWords)/float64(nonEmpty) <= 4.0
}

// SanitizeHumanDescriptionHook removes URLs, markdown decoration, curly quotes, and trailing keyword/hashtag dumps
// while preserving natural human prose and quote attributions.
func SanitizeHumanDescriptionHook(s string) string {
	s = StripURLs(s)
	if s == "" {
		return ""
	}
	s = strings.NewReplacer("“", `"`, "”", `"`, "‘", `'`, "’", `'`).Replace(s)
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			if len(cleaned) > 0 && cleaned[len(cleaned)-1] != "" {
				cleaned = append(cleaned, "")
			}
			continue
		}
		line = mdBoldDoubleStarRe.ReplaceAllString(line, "$1")
		line = mdBoldUnderscoreRe.ReplaceAllString(line, "$1")
		line = mdHeadingPrefixRe.ReplaceAllString(line, "")
		line = strings.TrimSpace(multiSpaceRe.ReplaceAllString(line, " "))
		if line == "" {
			continue
		}
		if tagDumpPrefixRe.MatchString(line) || onlyHashtagsLineRe.MatchString(line) {
			continue
		}
		cleaned = append(cleaned, line)
	}
	for len(cleaned) > 0 {
		last := cleaned[len(cleaned)-1]
		if last == "" || isCommaTagDumpLine(last) {
			cleaned = cleaned[:len(cleaned)-1]
			continue
		}
		break
	}
	out := strings.Join(cleaned, "\n")
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(out)
}

// GenerateSEO produces YouTube SEO metadata via agy.exe + niche keywords + optional learned channel style + verified channel links.
func GenerateSEO(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	agyClient *agy.Client,
	albumName string,
	tracks []model.Track,
	chapters []model.Chapter,
	masterDurSec float64,
	photoAttribution string,
	nicheKeywords []string,
	catalog *ChannelCatalog,
	style ...*model.ChannelStyleProfile,
) (*model.SeoPackage, error) {
	var opts SEOOptions
	if len(style) > 0 {
		opts.Style = style[0]
	}
	return GenerateSEOWithOptions(ctx, cfg, bus, agyClient, albumName, tracks, chapters, masterDurSec, photoAttribution, nicheKeywords, catalog, opts)
}

// GenerateSEOWithOptions produces YouTube SEO metadata informed by an optional SEOSkillPreset,
// learned ChannelStyleProfile, and AlbumMoodProfile, enforcing all YouTube Studio guardrails.
func GenerateSEOWithOptions(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	agyClient *agy.Client,
	albumName string,
	tracks []model.Track,
	chapters []model.Chapter,
	masterDurSec float64,
	photoAttribution string,
	nicheKeywords []string,
	catalog *ChannelCatalog,
	opts SEOOptions,
) (*model.SeoPackage, error) {
	isSingle := opts.IsSingleTrack || (len(tracks) == 1 && masterDurSec > 0 && masterDurSec < 600)
	durLabel := formatDurationCue(masterDurSec)
	if isSingle {
		durLabel = formatSingleDuration(masterDurSec)
	}
	trackNames := collectTrackNames(tracks)
	catalogLines, catalogByID := formatCatalog(catalog)

	pkg := &model.SeoPackage{}
	if opts.Style != nil && opts.Style.ThumbnailLayout.Position != "" {
		pkg.ThumbnailLayout = &model.ThumbnailLayout{
			Position:   opts.Style.ThumbnailLayout.Position,
			AccentHex:  opts.Style.ThumbnailLayout.AccentHex,
			StyleNotes: opts.Style.ThumbnailLayout.StyleNotes,
		}
	}

	avoid := collectAvoidTitles(nil, catalog, opts.AvoidTitles)
	promptOpts := opts
	promptOpts.AvoidTitles = avoid
	exampleRefs := extractPresetExampleTitles(opts.SEOPreset, opts.Style)
	fallbackTitles := buildFallbackTitles(albumName, durLabel, opts.SEOPreset, opts.Mood, isSingle, opts.VariationSeed)

	if cfg.AgyBin != "" && agyClient != nil {
		prompt := buildSEOPrompt(albumName, masterDurSec, durLabel, trackNames, nicheKeywords, catalogLines, promptOpts, isSingle, "")
		raw, err := callAgySEO(ctx, agyClient, prompt)
		if err == nil && len(raw.TitleOptions) > 0 {
			selected := selectDistinctTitleOptions(raw.TitleOptions, avoid, exampleRefs, fallbackTitles, TargetTitleOptionCount)
			pkg.TitleOptions = selected
			pkg.SelectedTitle = selected[0]
			pkg.HookParagraph = raw.HookParagraph
			pkg.Tags = raw.Tags
			pkg.Hashtags = raw.Hashtags
			pkg.RelatedVideoIDs = raw.RelatedVideoIDs
			pkg.PinnedComment = raw.PinnedComment
			pkg.ThumbnailHeadline = raw.ThumbnailHeadline
			pkg.ThumbnailSubtitle = raw.ThumbnailSubtitle
		} else if err != nil {
			bus.Warnf("seo", "agy SEO generation fallback (%v)", err)
		}
	}

	if len(pkg.TitleOptions) == 0 {
		fillFallbackSEO(pkg, albumName, durLabel, opts.SEOPreset, opts.Mood, isSingle, opts.VariationSeed)
	}

	EnforceGuards(pkg, chapters, photoAttribution, catalogByID)
	return pkg, nil
}

// RegenerateSEOSection regenerates either one SEO field group ("titles", "description", "tags", "optimize_tags", "comment", "thumbnail")
// or the entire SEO package ("all").
func RegenerateSEOSection(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	agyClient *agy.Client,
	section string,
	albumName string,
	tracks []model.Track,
	chapters []model.Chapter,
	masterDurSec float64,
	photoAttribution string,
	nicheKeywords []string,
	catalog *ChannelCatalog,
	prof *model.ChannelStyleProfile,
	existing *model.SeoPackage,
) (*model.SeoPackage, error) {
	return RegenerateSEOSectionWithOptions(ctx, cfg, bus, agyClient, section, albumName, tracks, chapters, masterDurSec, photoAttribution, nicheKeywords, catalog, SEOOptions{Style: prof}, existing)
}

// RegenerateSEOSectionWithOptions regenerates one SEO section (or optimizes Browse/Suggested discovery tags)
// using the selected SEO Skill Prompt Preset and AlbumMoodProfile.
func RegenerateSEOSectionWithOptions(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	agyClient *agy.Client,
	section string,
	albumName string,
	tracks []model.Track,
	chapters []model.Chapter,
	masterDurSec float64,
	photoAttribution string,
	nicheKeywords []string,
	catalog *ChannelCatalog,
	opts SEOOptions,
	existing *model.SeoPackage,
) (*model.SeoPackage, error) {
	sec := strings.ToLower(strings.TrimSpace(section))
	if sec == "" || sec == "all" {
		return GenerateSEOWithOptions(ctx, cfg, bus, agyClient, albumName, tracks, chapters, masterDurSec, photoAttribution, nicheKeywords, catalog, opts)
	}

	pkg := &model.SeoPackage{}
	if existing != nil {
		*pkg = *existing
	}
	if opts.Style != nil && opts.Style.ThumbnailLayout.Position != "" && pkg.ThumbnailLayout == nil {
		pkg.ThumbnailLayout = &model.ThumbnailLayout{
			Position:   opts.Style.ThumbnailLayout.Position,
			AccentHex:  opts.Style.ThumbnailLayout.AccentHex,
			StyleNotes: opts.Style.ThumbnailLayout.StyleNotes,
		}
	}

	isSingle := opts.IsSingleTrack || (len(tracks) == 1 && masterDurSec > 0 && masterDurSec < 600)
	durLabel := formatDurationCue(masterDurSec)
	if isSingle {
		durLabel = formatSingleDuration(masterDurSec)
	}
	trackNames := collectTrackNames(tracks)
	catalogLines, catalogByID := formatCatalog(catalog)

	if sec != "titles" && strings.TrimSpace(opts.SelectedTitle) != "" {
		pkg.SelectedTitle = ClampYouTubeTitle(opts.SelectedTitle)
	}

	avoid := collectAvoidTitles(existing, catalog, opts.AvoidTitles)
	promptOpts := opts
	promptOpts.AvoidTitles = avoid
	if strings.TrimSpace(promptOpts.SelectedTitle) == "" {
		promptOpts.SelectedTitle = pkg.SelectedTitle
	}
	if strings.TrimSpace(promptOpts.ThumbnailHeadline) == "" {
		promptOpts.ThumbnailHeadline = pkg.ThumbnailHeadline
	}
	if strings.TrimSpace(promptOpts.ThumbnailSubtitle) == "" {
		promptOpts.ThumbnailSubtitle = pkg.ThumbnailSubtitle
	}
	exampleRefs := extractPresetExampleTitles(opts.SEOPreset, opts.Style)
	fallbackTitles := buildFallbackTitles(albumName, durLabel, opts.SEOPreset, opts.Mood, isSingle, opts.VariationSeed)

	if cfg.AgyBin != "" && agyClient != nil {
		var focusHint string
		if sec == "optimize_tags" {
			focusHint = fmt.Sprintf(`TAG OPTIMIZER MODE (YouTube Homepage Browse & Suggested Video Discovery):
Current title: %q
Current tags: %s
Rebuild "tags" and "hashtags" specifically to maximize YouTube Homepage (Browse Features) and Up-Next Suggested Video recommendation matching:
1. Broad Browse Anchors (3-4 tags): high-traffic parent genres & playlist terms that connect to mainstream homepage music sessions.
2. Suggested Video Adjacency Bridges (5-7 tags): exact listener situations & moods (e.g. "music for late night work", "rainy cafe background music", "deep focus instrumental") that match popular neighboring sessions.
3. Sonic & Subgenre Precision Tags (4-6 tags): authentic instruments, musical feel, and subgenre descriptors matching the album's true sound.
Pack tightly toward 430-485 total quoted-comma characters (STRICT YouTube Studio limit <= 500 chars including quotes around multi-word tags and commas). Zero channel names, zero spam, zero '<' or '>'.`,
				pkg.SelectedTitle,
				strings.Join(pkg.Tags, ", "),
			)
		} else if sec == "titles" {
			lens := titleVariationLens(opts.VariationSeed + len(avoid))
			var titleRefs strings.Builder
			if promptOpts.Mood != nil {
				if promptOpts.Mood.MainMood != "" {
					fmt.Fprintf(&titleRefs, "\n- Detected Album Mood: %s (Energy: %s | Time of Day: %s)", promptOpts.Mood.MainMood, promptOpts.Mood.EnergyLevel, promptOpts.Mood.TimeOfDay)
				}
				if promptOpts.Mood.VisualVibe != "" {
					fmt.Fprintf(&titleRefs, "\n- Detected Visual Style / Vibe: %s", promptOpts.Mood.VisualVibe)
				}
				if promptOpts.Mood.ColorPalette != "" {
					fmt.Fprintf(&titleRefs, "\n- Detected Color Palette: %s", promptOpts.Mood.ColorPalette)
				}
			}
			if strings.TrimSpace(promptOpts.ThumbnailVisualStyle) != "" {
				fmt.Fprintf(&titleRefs, "\n- Thumbnail Visual Style & Canvas Palette: %s", clampRunes(promptOpts.ThumbnailVisualStyle, 500))
			}
			if strings.TrimSpace(promptOpts.ThumbnailHeadline) != "" {
				fmt.Fprintf(&titleRefs, "\n- Active Thumbnail Headline: %q (pair each title as a complementary call-and-response with this thumbnail headline—amplify its tension/atmosphere without repeating it verbatim)", promptOpts.ThumbnailHeadline)
			}
			if strings.TrimSpace(promptOpts.ThumbnailSubtitle) != "" {
				fmt.Fprintf(&titleRefs, "\n- Active Thumbnail Subtitle: %q", promptOpts.ThumbnailSubtitle)
			}
			focusHint = fmt.Sprintf(`SECTION FOCUS (titles · variation pass #%d):
Creative Emphasis Lens for this batch: %s.%s
Invent 7 completely NEW, highly creative title_options inspired by the active reference preset's voice, casing, punctuation, and taste, grounded in the detected album mood, visual style, color palette, and active thumbnail headline above (the best 5 distinct choices will be shown to the user). Each MUST use a different opening, framing, and creative angle — NEVER repeat any title from FORBIDDEN / ALREADY-SHOWN TITLES, NEVER repeat the thumbnail headline verbatim, and NEVER copy/do a 1-word swap on any quoted example from the preset.`, opts.VariationSeed+1, lens, titleRefs.String())
		} else if sec == "description" {
			prevHook := strings.TrimSpace(pkg.HookParagraph)
			if prevHook == "" {
				prevHook = strings.TrimSpace(pkg.Description)
			}
			focusHint = fmt.Sprintf(`SECTION FOCUS (description rewrite):
Active selected title: %q
Previous draft to replace (do NOT reuse its phrasing or structure): %q
Write a completely fresh, natural human-written hook_paragraph following the active preset's voice and Humanizer rules above: clear descriptive sentences, zero keyword stuffing, zero tag dumps, zero forced triads, zero staged openers, and zero AI brochure clichés.`,
				pkg.SelectedTitle,
				clampRunes(prevHook, 500),
			)
		} else if sec == "thumbnail_text" || sec == "thumbnail" {
			brand := strings.TrimSpace(opts.ChannelBrand)
			if brand == "" {
				brand = "Silver Spoon Music"
			}
			focusHint = fmt.Sprintf(`SECTION FOCUS (thumbnail_text · variation pass #%d):
Active Selected Video Title: %q
Previous Thumbnail Headline (do NOT repeat or lightly paraphrase): %q
Previous Thumbnail Subtitle (do NOT repeat): %q
Channel Brand (usually rendered separately as a discreet uppercase %q Courier Prime 12px 0.12em 60%% opacity micro-label at the top edge): %q
Generate a fresh, high-CTR call-and-response pair for:
- thumbnail_headline: the MAIN thumbnail text, strictly following the active SEO Skill Preset's thumbnail hook rules (word count, casing, trailing punctuation, psychological tension, never duplicating the video title verbatim) AND matching the active Thumbnail Creative Direction Preset's MAIN HEADLINE role.
- thumbnail_subtitle: the SECONDARY thumbnail text (subtitle), 2-5 crisp words max complementing thumbnail_headline without repeating it or the channel brand name (or "" if the active preset is strictly single-line/textless). Zero duration numbers or runtime pills.`,
				opts.VariationSeed+1,
				pkg.SelectedTitle,
				pkg.ThumbnailHeadline,
				pkg.ThumbnailSubtitle,
				strings.ToUpper(brand),
				brand,
			)
		} else {
			focusHint = fmt.Sprintf("SECTION FOCUS (%s): Provide fresh, noticeably stronger, higher-CTR alternatives for %s compared to current draft (current title=%q).", sec, sec, pkg.SelectedTitle)
		}

		prompt := buildSEOPrompt(albumName, masterDurSec, durLabel, trackNames, nicheKeywords, catalogLines, promptOpts, isSingle, focusHint)
		raw, err := callAgySEO(ctx, agyClient, prompt)
		if err != nil {
			return nil, fmt.Errorf("regenerate %s: %w", sec, err)
		}
		switch sec {
		case "titles":
			if len(raw.TitleOptions) > 0 {
				selected := selectDistinctTitleOptions(raw.TitleOptions, avoid, exampleRefs, fallbackTitles, TargetTitleOptionCount)
				pkg.TitleOptions = selected
				pkg.SelectedTitle = selected[0]
			}
		case "description":
			if strings.TrimSpace(raw.HookParagraph) != "" {
				pkg.HookParagraph = raw.HookParagraph
			}
			if len(raw.RelatedVideoIDs) > 0 {
				pkg.RelatedVideoIDs = raw.RelatedVideoIDs
			}
		case "tags", "optimize_tags":
			if len(raw.Tags) > 0 {
				pkg.Tags = raw.Tags
			}
			if len(raw.Hashtags) > 0 {
				pkg.Hashtags = raw.Hashtags
			}
		case "comment":
			if strings.TrimSpace(raw.PinnedComment) != "" {
				pkg.PinnedComment = raw.PinnedComment
			}
		case "thumbnail_text", "thumbnail":
			if strings.TrimSpace(raw.ThumbnailHeadline) != "" {
				pkg.ThumbnailHeadline = raw.ThumbnailHeadline
			}
			pkg.ThumbnailSubtitle = strings.TrimSpace(raw.ThumbnailSubtitle)
		default:
			return nil, fmt.Errorf("unsupported SEO section %q", section)
		}
	} else if sec == "thumbnail_text" {
		hl, sub := buildFallbackThumbnailText(albumName, opts.SEOPreset, opts.ThumbnailPreset, opts.Mood, opts.ChannelBrand, isSingle, opts.VariationSeed)
		pkg.ThumbnailHeadline = hl
		pkg.ThumbnailSubtitle = sub
	}

	EnforceGuards(pkg, chapters, photoAttribution, catalogByID)
	return pkg, nil
}

type rawSEOResponse struct {
	TitleOptions      []string `json:"title_options"`
	HookParagraph     string   `json:"hook_paragraph"`
	Tags              []string `json:"tags"`
	Hashtags          []string `json:"hashtags"`
	RelatedVideoIDs   []string `json:"related_video_ids"`
	PinnedComment     string   `json:"pinned_comment"`
	ThumbnailHeadline string   `json:"thumbnail_headline"`
	ThumbnailSubtitle string   `json:"thumbnail_subtitle"`
}

func callAgySEO(ctx context.Context, agyClient *agy.Client, prompt string) (*rawSEOResponse, error) {
	var raw rawSEOResponse
	if err := agyClient.RunJSON(ctx, prompt, "seo_metadata.schema.json", nil, &raw); err != nil {
		return nil, err
	}
	return &raw, nil
}

func collectTrackNames(tracks []model.Track) []string {
	out := make([]string, 0, len(tracks))
	for _, t := range tracks {
		out = append(out, t.CleanTitle)
	}
	return out
}

func formatCatalog(catalog *ChannelCatalog) (string, map[string]model.ChannelVideo) {
	var sb strings.Builder
	byID := map[string]model.ChannelVideo{}
	if catalog != nil {
		for _, v := range catalog.Videos {
			byID[v.ID] = v
			fmt.Fprintf(&sb, "- id=%q title=%q url=%q\n", v.ID, v.Title, v.URL)
		}
	}
	return sb.String(), byID
}

func buildSEOPrompt(
	albumName string,
	masterDurSec float64,
	durLabel string,
	trackNames []string,
	nicheKeywords []string,
	catalogLines string,
	opts SEOOptions,
	isSingle bool,
	extraNote string,
) string {
	var contextBlocks strings.Builder

	if isSingle {
		contextBlocks.WriteString("\nFormat Mode: Standalone 1-track music video release (NOT a full album or multi-track compilation). Do NOT write '1 Hour Mix', 'Full Album', 'Compilation', or 'Playlist' — frame titles, hook, and tags around a standalone original music track video.\n")
	}

	if opts.Mood != nil && (opts.Mood.MainMood != "" || opts.Mood.GenreCore != "" || opts.Mood.VisualVibe != "" || opts.Mood.ColorPalette != "") {
		fmt.Fprintf(&contextBlocks, `
Actual Album Audio Context (use selectively for authentic musical grounding; do NOT list every instrument or dump these terms into the description):
- Main Mood: %s
- Core Genre: %s
- Energy Level: %s | Time of Day: %s
- Core Instruments: %s
- Mix Texture: %s
- Visual Atmosphere: %s
- Color Palette: %s
`,
			opts.Mood.MainMood,
			opts.Mood.GenreCore,
			opts.Mood.EnergyLevel,
			opts.Mood.TimeOfDay,
			strings.Join(opts.Mood.Instrumentation, ", "),
			opts.Mood.MixTexture,
			opts.Mood.VisualVibe,
			opts.Mood.ColorPalette,
		)
	}

	brand := strings.TrimSpace(opts.ChannelBrand)
	if brand == "" {
		brand = "Silver Spoon Music"
	}
	fmt.Fprintf(&contextBlocks, "\nChannel Brand: %q (most thumbnails place a discreet uppercase %q micro-label in Courier Prime 12px at the top edge separately from thumbnail_subtitle).\n", brand, strings.ToUpper(brand))

	if strings.TrimSpace(opts.SelectedTitle) != "" {
		fmt.Fprintf(&contextBlocks, "\nActive Selected Video Title (align description naturally with this title): %q\n", opts.SelectedTitle)
	}

	hasVisualRefs := strings.TrimSpace(opts.ThumbnailHeadline) != "" ||
		strings.TrimSpace(opts.ThumbnailSubtitle) != "" ||
		strings.TrimSpace(opts.ThumbnailVisualStyle) != "" ||
		(opts.Mood != nil && (strings.TrimSpace(opts.Mood.VisualVibe) != "" || strings.TrimSpace(opts.Mood.ColorPalette) != ""))
	if hasVisualRefs {
		contextBlocks.WriteString("\nVisual Packaging & Thumbnail Reference (use as creative context when crafting titles so the title and thumbnail feel like one cohesive call-and-response piece):\n")
		if strings.TrimSpace(opts.ThumbnailHeadline) != "" {
			fmt.Fprintf(&contextBlocks, "- Active Thumbnail Headline: %q (complement this hook in call-and-response; do NOT repeat it verbatim as the video title)\n", opts.ThumbnailHeadline)
		}
		if strings.TrimSpace(opts.ThumbnailSubtitle) != "" {
			fmt.Fprintf(&contextBlocks, "- Active Thumbnail Subtitle: %q\n", opts.ThumbnailSubtitle)
		}
		if opts.Mood != nil && strings.TrimSpace(opts.Mood.VisualVibe) != "" {
			fmt.Fprintf(&contextBlocks, "- Visual Style / Atmosphere: %s\n", opts.Mood.VisualVibe)
		}
		if opts.Mood != nil && strings.TrimSpace(opts.Mood.ColorPalette) != "" {
			fmt.Fprintf(&contextBlocks, "- Visual Color Palette: %s\n", opts.Mood.ColorPalette)
		}
		if strings.TrimSpace(opts.ThumbnailVisualStyle) != "" {
			fmt.Fprintf(&contextBlocks, "- Thumbnail Visual Direction / Canvas Notes: %s\n", clampRunes(opts.ThumbnailVisualStyle, 500))
		}
	}

	if opts.ThumbnailPreset != nil {
		fmt.Fprintf(&contextBlocks, `
Active Thumbnail Creative Direction Preset (%q):
- Art Direction & Text Layout Spec (align thumbnail_headline and thumbnail_subtitle casing, scale, and tone with these layers): %s
`,
			opts.ThumbnailPreset.Label,
			opts.ThumbnailPreset.Prompt,
		)
	}

	if opts.SEOPreset != nil {
		fmt.Fprintf(&contextBlocks, `
Active SEO & Discovery Skill Prompt (%q):
- Core Skill Instructions: %s
- Title Conversion Patterns (creative inspiration, NOT rigid fill-in-the-blank templates): %s
- Preset Adaptation Rule: Follow this preset's voice, emotional subtext, casing, punctuation, and length style, but treat ALL quoted titles and formulas as style inspiration ONLY. NEVER copy example titles verbatim or make trivial 1-word/2-word swaps on them. Keep the preset's voice, casing, punctuation, and character budget while inventing original titles and natural prose for %q and its tracks.
- Description Craft Rules: %s
- Browse & Suggested Tag Strategy: %s
- Reference Seed Tags (adapt naturally for backend tags ONLY, never dump into the description, never copy channel names): %s
`,
			opts.SEOPreset.Label,
			opts.SEOPreset.Prompt,
			opts.SEOPreset.TitleFormulas,
			albumName,
			opts.SEOPreset.DescriptionRules,
			opts.SEOPreset.TagStrategy,
			strings.Join(limitSlice(opts.SEOPreset.SeedTags, 15), ", "),
		)
	}

	if opts.Style != nil {
		var benchTitles []string
		for i, v := range opts.Style.TopVideos {
			if i >= 6 {
				break
			}
			if t := strings.TrimSpace(v.Title); t != "" {
				benchTitles = append(benchTitles, fmt.Sprintf("%q", t))
			}
		}
		voiceSamples := extractReferenceVoiceSamples(opts.Style, 2)
		if opts.SEOPreset == nil {
			fmt.Fprintf(&contextBlocks, `
Learned Reference Channel Style (%q):
- Top Title Patterns: %s
- Description Structure: %s
- Common Performing Tags (for backend tags ONLY, never dump into description): %s
- Hashtag Style: %s
Mirror these proven patterns natively for %q without copying another channel's brand name.
`,
				opts.Style.ChannelName,
				opts.Style.TitlePatterns,
				opts.Style.DescriptionStructure,
				strings.Join(limitSlice(opts.Style.CommonTags, 15), ", "),
				opts.Style.HashtagStyle,
				albumName,
			)
		}
		if len(benchTitles) > 0 || len(voiceSamples) > 0 {
			contextBlocks.WriteString("\nReference Channel Creative & Voice Benchmarks:\n")
			if len(benchTitles) > 0 {
				fmt.Fprintf(&contextBlocks, "- Top Performing Titles (STYLE & TASTE BENCHMARK ONLY — absorb the emotional restraint, wit, casing, and rhythm; NEVER copy or do a 1-word swap): %s\n", strings.Join(benchTitles, " | "))
			}
			for idx, vs := range voiceSamples {
				fmt.Fprintf(&contextBlocks, "- Voice & Cadence Sample #%d (VOICE & CADENCE SAMPLE ONLY — match natural sentence length, casing, and tone; NEVER copy links, brand names, emails, or 'not AI' statements): %q\n", idx+1, vs)
			}
		}
	}

	if len(opts.AvoidTitles) > 0 {
		contextBlocks.WriteString("\nFORBIDDEN / ALREADY-SHOWN TITLES (do NOT repeat, recycle, or closely paraphrase any of these):\n")
		for _, t := range opts.AvoidTitles {
			fmt.Fprintf(&contextBlocks, "- %q\n", t)
		}
	}
	if len(opts.AvoidThumbnailTexts) > 0 {
		contextBlocks.WriteString("\nPREVIOUSLY SHOWN THUMBNAIL TEXTS (do NOT repeat or closely paraphrase these; invent fresh call-and-response copy):\n")
		for _, t := range opts.AvoidThumbnailTexts {
			fmt.Fprintf(&contextBlocks, "- %q\n", t)
		}
	}

	formatDesc := "an original music compilation video"
	if isSingle {
		formatDesc = "a standalone original 1-track music video"
	}

	return fmt.Sprintf(`Generate English YouTube metadata for %s.
Album/Track name: %q
Duration: %.0f seconds (%s)
Tracks: %s
Niche competing keywords/titles: %s
Existing videos on this channel (choose 0-3 most mood-matched video IDs from this exact list ONLY, or [] if empty):
%s
%s
%s
Strict YouTube Studio & Human Writing Rules:
- NEVER use '<' or '>' characters anywhere in titles, description, or tags (YouTube Studio rejects them).
- title_options: generate 7 genuinely creative, non-overlapping title_options (STRICT <= 95 chars each, or matching the active preset's tighter character target) in the active reference preset's voice, casing, punctuation, and taste. The best 5 distinct choices will be surfaced to the user.
  * No two titles may share the same first 2 words or recycle the same phrasing.
  * NEVER copy or do a 1-word/2-word swap on any quoted preset example or reference benchmark title.
  * Anchor titles to the detected album mood, visual style/atmosphere, color palette, and active thumbnail headline (if provided)—making the video title and thumbnail headline feel like one cohesive call-and-response pair without repeating the thumbnail headline verbatim.
  * Avoid generic AI title filler ("Unwind With", "Sonic Journey", "Soundscape", "Elevate Your").
  * Cover 7 genuinely different creative angles:
    1) Inner emotional state or quiet psychological recognition
    2) Specific human moment, room, or time-of-day vignette
    3) Unexpected poetic image or understated metaphor
    4) Tactile musical or room detail grounded in the real tracks & audio mood
    5) Relatable listener intention or cognitive shift
    6) Intimate conversational or minimalist one-liner
    7) Fresh creative wildcard twist in the preset's voice
- hook_paragraph: write naturally for a human reader, following the active preset's voice, tone, casing, and length naturally (without copying reference boilerplate).
  * Skip keyword stuffing, tag dumps, and stacked activity lists ("for studying, working, reading, or unwinding"). Use clear, descriptive sentences written for one real listener.
  * Follow the active preset naturally: match its register and pacing (short/minimalist presets stay concise and understated; quote+reflection presets write an original fitting quote with clean attribution followed by grounded reflection; editorial presets write calm essayistic prose; practical-cue presets open with a genuine listening tip).
  * Skip inapplicable reference boilerplate: zero URLs/links, zero emails or social handles, zero subscriber begs, zero competitor channel names, zero false "not AI" / "no AI" claims, and zero duplicate tracklists or trailing hashtag/keyword lines (Chapters, Artwork credit, and Hashtags are appended automatically).
  * Humanizer rules (remove all AI writing tells):
    - No staged openers ("Settle into", "Step into", "Sink into", "Welcome to a world of", "Immerse yourself", "Let's dive in", "In a world", "Whether you're").
    - No "not X, but Y" or negative parallelisms ("not just background music", "more than just a playlist", "without pulling your attention away", "rather than").
    - No forced triads / Rule of Three: do not group adjectives, instruments, or activities into mechanical threes; pick 1 or 2 concrete details naturally and vary sentence length.
    - No shallow -ing participial tack-ons (", blending...", ", capturing...", ", creating a space...", ", fostering...", ", elevating...").
    - No stock AI buzzwords or brochure sales language ("delve", "tapestry", "landscape", "testament", "crucial", "pivotal", "vibrant", "rich", "profound", "breathtaking", "stunning", "nestled", "seamless", "seamlessly", "elevate", "crafted", "meticulously", "showcase", "interplay", "intricate", "evocative", "immersive", "soundscape", "sonic journey", "velvety", "whisper-soft", "unhurried", "hush", "effortless", "lush", "captivating").
    - No dramatic one-line closers or fragment stacks ("Pure focus. Pure calm.", "Press play and let the night unfold.").
    - Avoid em dashes (—) or en dashes (–) unless the active preset explicitly uses them (such as quote attribution); prefer periods, commas, or parentheses.
    - Prefer plain verbs ("is", "are", "has", "plays", "sits") over inflated verbs ("serves as", "stands as", "boasts", "features", "offers").
    - Plain text only: no **bold**, no markdown headings, no emoji bullet walls (keep emojis off unless the active preset explicitly uses 1-2 minimal emojis), and use straight quotes (" and ').
    - Two-pass self-edit before output: draft in the preset's natural voice, audit against every rule above, and output only the clean human final text.
- tags: 12-18 strategic backend discovery tags mixing broad Browse anchors, Suggested-Video listener scenarios, and specific musical mood/instrument tags. Stay strictly <= 485 total quoted-comma characters (YouTube counts 2 extra quote chars for every tag containing a space plus commas between tags).
- hashtags: 0-3 concise hashtags without spaces matching the preset's casing/style (use [] if the preset explicitly omits hashtags; otherwise 3 tight hashtags like ["#MidnightJazz", "#LateNightFocus", "#InstrumentalMix"]).
- related_video_ids: 0-3 IDs strictly chosen from the existing channel videos list above.
- pinned_comment: 1-2 natural, warm sentences inviting listener thoughts without pushy hype.
- thumbnail_headline: generate the main thumbnail text strictly following the active SEO Skill Preset's thumbnail hook rules (word count, casing, trailing punctuation, emotional voice, and call-and-response pairing with selected/top title—NEVER repeat the video title verbatim when the preset specifies a complementary hook) AND matching the active Thumbnail Creative Direction Preset's MAIN HEADLINE layer (zero duration numbers or runtime pills).
- thumbnail_subtitle: generate the secondary thumbnail text / subtitle (2-5 words max, zero duration badges) strictly matching the active SEO Skill Preset and Thumbnail Creative Direction Preset. Complement thumbnail_headline without repeating it or duplicating the discreet top-edge channel brand micro-label (output "" if the active preset is strictly textless or single-line).`,
		formatDesc,
		albumName,
		masterDurSec,
		durLabel,
		strings.Join(trackNames, ", "),
		strings.Join(limitSlice(nicheKeywords, 15), ", "),
		catalogLines,
		contextBlocks.String(),
		extraNote,
	)
}

func rotateTitles(list []string, seed int) []string {
	if len(list) == 0 {
		return list
	}
	if seed < 0 {
		seed = -seed
	}
	shift := seed % len(list)
	if shift == 0 {
		return list
	}
	out := make([]string, 0, len(list))
	out = append(out, list[shift:]...)
	out = append(out, list[:shift]...)
	return out
}

func buildFallbackTitles(albumName, durLabel string, seoPreset *model.SEOSkillPreset, mood *model.AlbumMoodProfile, isSingle bool, variationSeed int) []string {
	lowercase, trailingPeriod := presetPrefersLowercase(seoPreset)
	suffix := ""
	if trailingPeriod {
		suffix = "."
	}
	genreHint := "instrumental"
	if mood != nil && strings.TrimSpace(mood.GenreCore) != "" {
		genreHint = strings.TrimSpace(mood.GenreCore)
	}
	if lowercase {
		nameLow := strings.ToLower(strings.TrimSpace(albumName))
		genreLow := strings.ToLower(genreHint)
		if isSingle {
			return rotateTitles([]string{
				fmt.Sprintf("%s%s", nameLow, suffix),
				fmt.Sprintf("quiet %s for late hours%s", genreLow, suffix),
				fmt.Sprintf("after midnight: %s%s", nameLow, suffix),
				fmt.Sprintf("music for a slow evening (%s)%s", nameLow, suffix),
				fmt.Sprintf("a room with %s playing softly%s", nameLow, suffix),
			}, variationSeed)
		}
		return rotateTitles([]string{
			fmt.Sprintf("%s for steady focus%s", strings.ToLower(genreHint), suffix),
			fmt.Sprintf("music for quiet hours (%s)%s", nameLow, suffix),
			fmt.Sprintf("%s, kept playing past midnight%s", nameLow, suffix),
			fmt.Sprintf("something calm while you finish your work%s", suffix),
			fmt.Sprintf("slow %s for an unhurried night%s", genreLow, suffix),
		}, variationSeed)
	}

	if isSingle {
		return rotateTitles([]string{
			fmt.Sprintf("%s | Original %s Recording", albumName, genreHint),
			fmt.Sprintf("After Hours: %s", albumName),
			fmt.Sprintf("Music for a Quiet Room (%s)", albumName),
			fmt.Sprintf("Late Night Study Notes — %s", albumName),
			fmt.Sprintf("When the House Goes Quiet: %s", albumName),
		}, variationSeed)
	}

	return rotateTitles([]string{
		fmt.Sprintf("%s — %s | Late Night Sessions", albumName, durLabel),
		fmt.Sprintf("Deep Work & Reading: %s (%s)", albumName, durLabel),
		fmt.Sprintf("After Midnight in the Studio | %s", albumName),
		fmt.Sprintf("Quiet Hours: %s (%s)", albumName, durLabel),
		fmt.Sprintf("Music for Focused Evenings — %s", albumName),
	}, variationSeed)
}

func buildFallbackThumbnailText(
	albumName string,
	seoPreset *model.SEOSkillPreset,
	thumbPreset *model.ThumbnailPreset,
	mood *model.AlbumMoodProfile,
	channelBrand string,
	isSingle bool,
	variationSeed int,
) (headline, subtitle string) {
	lowercase, trailingPeriod := presetPrefersLowercase(seoPreset)
	combined := ""
	if seoPreset != nil {
		combined += " " + strings.ToLower(seoPreset.Prompt+" "+seoPreset.TitleFormulas)
	}
	if thumbPreset != nil {
		combined += " " + strings.ToLower(thumbPreset.Label+" "+thumbPreset.Prompt)
	}
	if strings.Contains(combined, "confession") ||
		strings.Contains(combined, "urgent command") ||
		strings.Contains(combined, "35mm midnight rush") ||
		strings.Contains(combined, "i need the rush") {
		lowercase = true
		trailingPeriod = true
	}
	if variationSeed < 0 {
		variationSeed = -variationSeed
	}

	if lowercase {
		suffix := ""
		if trailingPeriod {
			suffix = "."
		}
		var headlines []string
		var subtitles []string
		if strings.Contains(combined, "rush") ||
			strings.Contains(combined, "neon") ||
			strings.Contains(combined, "addictive") ||
			strings.Contains(combined, "fast jazz") {
			headlines = []string{
				"i need the rush" + suffix,
				"don't slow down" + suffix,
				"look at me" + suffix,
				"can't stop chasing you" + suffix,
				"just one more night" + suffix,
			}
			subtitles = []string{
				"after midnight",
				"neon city rush",
				"no sleep tonight",
				"35mm night drive",
				"high-speed jazz",
			}
		} else {
			genreLow := "midnight session"
			if mood != nil && strings.TrimSpace(mood.GenreCore) != "" {
				genreLow = strings.ToLower(strings.TrimSpace(mood.GenreCore))
			}
			headlines = []string{
				"stay a little longer" + suffix,
				"just keep listening" + suffix,
				"quiet the noise" + suffix,
				"still awake at 2am" + suffix,
				"let the night run" + suffix,
			}
			subtitles = []string{
				genreLow,
				"late night session",
				"after hours mood",
				"quiet midnight tape",
				"analog night mix",
			}
		}
		return headlines[variationSeed%len(headlines)], subtitles[variationSeed%len(subtitles)]
	}

	hl := strings.ToUpper(strings.TrimSpace(albumName))
	if hl == "" {
		hl = "LATE NIGHT"
	}
	if isSingle {
		subs := []string{"Original Instrumental Single", "Late Night Recording", "After Hours Session", "Midnight Mood Tape"}
		return hl, subs[variationSeed%len(subs)]
	}
	subs := []string{"Late Night Instrumental Mix", "After Hours Session", "Midnight Analog Tape", "Evening Vinyl Cut"}
	return hl, subs[variationSeed%len(subs)]
}

func fillFallbackSEO(pkg *model.SeoPackage, albumName, durLabel string, seoPreset *model.SEOSkillPreset, mood *model.AlbumMoodProfile, isSingle bool, variationSeed int) {
	slugHash := "#" + strings.ReplaceAll(model.Slugify(albumName), "-", "")
	lowercase, _ := presetPrefersLowercase(seoPreset)
	pkg.TitleOptions = buildFallbackTitles(albumName, durLabel, seoPreset, mood, isSingle, variationSeed)
	pkg.SelectedTitle = pkg.TitleOptions[0]
	thumbHL, thumbSub := buildFallbackThumbnailText(albumName, seoPreset, nil, mood, "", isSingle, variationSeed)

	if isSingle {
		hook := fmt.Sprintf("%s is an original %s instrumental piece recorded for quiet listening.", albumName, durLabel)
		if lowercase {
			hook = strings.ToLower(hook)
		}
		pkg.HookParagraph = hook
		tags := []string{albumName, "original music", "instrumental track", "late night music", "chill instrumental", "background music"}
		if seoPreset != nil && len(seoPreset.SeedTags) > 0 {
			tags = append(tags, seoPreset.SeedTags...)
		}
		pkg.Tags = tags
		pkg.Hashtags = []string{slugHash, "#OriginalMusic", "#Instrumental"}
		if seoPreset != nil && len(seoPreset.Hashtags) > 0 {
			pkg.Hashtags = seoPreset.Hashtags
		}
		pkg.PinnedComment = fmt.Sprintf("Where were you listening when %s came on?", albumName)
		pkg.ThumbnailHeadline = thumbHL
		pkg.ThumbnailSubtitle = thumbSub
		return
	}

	hook := fmt.Sprintf("%s brings together %s of original instrumental music for steady focus and quiet evenings.", albumName, strings.ToLower(durLabel))
	if lowercase {
		hook = strings.ToLower(hook)
	}
	pkg.HookParagraph = hook
	tags := []string{albumName, "instrumental mix", "late night music", "study music", "focus playlist", "background music", "lounge music"}
	if seoPreset != nil && len(seoPreset.SeedTags) > 0 {
		tags = append(tags, seoPreset.SeedTags...)
	}
	pkg.Tags = tags
	pkg.Hashtags = []string{slugHash, "#InstrumentalMix", "#LateNightVibes"}
	if seoPreset != nil && len(seoPreset.Hashtags) > 0 {
		pkg.Hashtags = seoPreset.Hashtags
	}
	pkg.PinnedComment = fmt.Sprintf("Which track in %s stood out most to you? Drop the timestamp below.", albumName)
	pkg.ThumbnailHeadline = thumbHL
	pkg.ThumbnailSubtitle = thumbSub
}

func formatSingleDuration(sec float64) string {
	total := int(sec + 0.5)
	if total <= 0 {
		return "single"
	}
	m, s := total/60, total%60
	if m == 0 {
		return fmt.Sprintf("%d-second", s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// SanitizeYouTubeText removes YouTube-disallowed angle brackets ('<', '>') and control characters.
func SanitizeYouTubeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '<' || r == '>' {
			continue
		}
		if r < 0x20 && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// ClampYouTubeTitle enforces YouTube Studio title rules: single line, no '<' or '>', <= 100 runes.
func ClampYouTubeTitle(s string) string {
	clean := strings.ReplaceAll(SanitizeYouTubeText(s), "\r", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	clean = multiSpaceRe.ReplaceAllString(clean, " ")
	return clampRunes(clean, MaxYouTubeTitleRunes)
}

// SanitizeYouTubeTag normalizes one YouTube tag by removing disallowed '<', '>', quotes, commas, and newlines.
func SanitizeYouTubeTag(tag string) string {
	clean := SanitizeYouTubeText(tag)
	clean = strings.NewReplacer(",", " ", `"`, "", "\r", " ", "\n", " ", "\t", " ").Replace(clean)
	clean = multiSpaceRe.ReplaceAllString(clean, " ")
	return strings.TrimSpace(clean)
}

// YouTubeTagQuotaLen returns the exact character cost of one sanitized tag under YouTube Studio rules:
// multi-word tags are internally wrapped in quotes (+2 chars).
func YouTubeTagQuotaLen(tag string) int {
	t := SanitizeYouTubeTag(tag)
	if t == "" {
		return 0
	}
	n := utf8.RuneCountInString(t)
	if strings.ContainsRune(t, ' ') {
		n += 2
	}
	return n
}

// YouTubeTagsCharCount returns YouTube Studio's exact combined character count for a tag list:
// each tag length (+2 if it contains spaces) plus commas between tags.
func YouTubeTagsCharCount(tags []string) int {
	total := 0
	count := 0
	for _, raw := range tags {
		cost := YouTubeTagQuotaLen(raw)
		if cost == 0 {
			continue
		}
		if count > 0 {
			total++ // comma separator
		}
		total += cost
		count++
	}
	return total
}

// ClampYouTubeTags sanitizes, deduplicates, and clamps tags strictly to YouTube Studio's 500-char quoted-comma budget.
func ClampYouTubeTags(tags []string) []string {
	var kept []string
	total := 0
	seen := map[string]bool{}
	for _, raw := range tags {
		t := SanitizeYouTubeTag(raw)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > 100 {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		cost := YouTubeTagQuotaLen(t)
		if len(kept) > 0 {
			cost++ // comma
		}
		if total+cost > MaxYouTubeTagsChars {
			continue
		}
		seen[key] = true
		kept = append(kept, t)
		total += cost
	}
	return kept
}

func normalizeHashtags(in []string) []string {
	hashtags := make([]string, 0, 3)
	seen := map[string]bool{}
	for _, h := range in {
		h = SanitizeYouTubeText(h)
		h = strings.TrimSpace(strings.ReplaceAll(h, " ", ""))
		if h == "" {
			continue
		}
		if !strings.HasPrefix(h, "#") {
			h = "#" + h
		}
		low := strings.ToLower(h)
		if seen[low] {
			continue
		}
		seen[low] = true
		hashtags = append(hashtags, h)
		if len(hashtags) == 3 {
			break
		}
	}
	return hashtags
}

// EnforceGuards validates all YouTube Studio limits (Title <=100, Tags <=500 quoted-comma chars,
// Description <=5,000, no '<'/'>', no URLs, verified related video IDs).
func EnforceGuards(pkg *model.SeoPackage, chapters []model.Chapter, photoAttribution string, catalogByID map[string]model.ChannelVideo) {
	for i := range pkg.TitleOptions {
		pkg.TitleOptions[i] = ClampYouTubeTitle(pkg.TitleOptions[i])
	}
	if pkg.SelectedTitle == "" && len(pkg.TitleOptions) > 0 {
		pkg.SelectedTitle = pkg.TitleOptions[0]
	}
	pkg.SelectedTitle = ClampYouTubeTitle(pkg.SelectedTitle)
	pkg.HookParagraph = SanitizeYouTubeText(pkg.HookParagraph)
	pkg.PinnedComment = SanitizeYouTubeText(pkg.PinnedComment)
	pkg.ThumbnailHeadline = SanitizeYouTubeText(pkg.ThumbnailHeadline)
	pkg.ThumbnailSubtitle = SanitizeYouTubeText(pkg.ThumbnailSubtitle)
	pkg.DurationBadge = "" // Removed per user request (no duration badge in thumbnail generator)

	pkg.Hashtags = normalizeHashtags(pkg.Hashtags)

	// Keep only verified related video IDs present in channel catalog.
	var verifiedIDs []string
	var related []model.ChannelVideo
	seenID := map[string]bool{}
	for _, id := range pkg.RelatedVideoIDs {
		id = strings.TrimSpace(id)
		if id == "" || seenID[id] {
			continue
		}
		if v, ok := catalogByID[id]; ok {
			seenID[id] = true
			verifiedIDs = append(verifiedIDs, id)
			related = append(related, v)
		}
	}
	pkg.RelatedVideoIDs = verifiedIDs
	pkg.RelatedVideos = related

	// Strict YouTube Studio 500-char tag budget (counting quotes on multi-word tags + commas).
	pkg.Tags = ClampYouTubeTags(pkg.Tags)

	pkg.Description = BuildDescription(pkg.HookParagraph, related, chapters, photoAttribution, pkg.Hashtags)
}

// SanitizeAttributionNoLinks removes any URLs from artwork attribution and converts profile links into @username.
func SanitizeAttributionNoLinks(attr string) string {
	s := SanitizeYouTubeText(attr)
	if s == "" {
		return ""
	}
	s = urlRe.ReplaceAllStringFunc(s, func(u string) string {
		clean := strings.TrimRight(u, ".,;:")
		if q := strings.IndexAny(clean, "?#"); q >= 0 {
			clean = clean[:q]
		}
		clean = strings.TrimRight(clean, "/")
		if m := handleInURLRe.FindStringSubmatch(clean); len(m) >= 2 {
			return m[1]
		}
		return ""
	})
	s = emptyParensRe.ReplaceAllString(s, "")
	s = multiSpaceRe.ReplaceAllString(s, " ")
	s = genericPhotoRe.ReplaceAllString(s, "$3 on $2")
	return strings.TrimSpace(s)
}

// StripURLs removes any http:// or https:// URLs while keeping lines and @mentions intact.
func StripURLs(s string) string {
	lines := strings.Split(SanitizeYouTubeText(s), "\n")
	for i, line := range lines {
		cleaned := urlRe.ReplaceAllString(line, "")
		cleaned = emptyParensRe.ReplaceAllString(cleaned, "")
		cleaned = multiSpaceRe.ReplaceAllString(cleaned, " ")
		lines[i] = strings.TrimSpace(cleaned)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// SanitizeDescriptionNoLinks ensures an existing YouTube description contains no URLs or '<'/'>', converting Artwork profile URLs to @username.
func SanitizeDescriptionNoLinks(desc string) string {
	lines := strings.Split(SanitizeYouTubeText(desc), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) >= 8 && strings.EqualFold(trimmed[:8], "Artwork:") {
			rest := SanitizeAttributionNoLinks(trimmed[8:])
			if rest != "" {
				out = append(out, "Artwork: "+rest)
			}
			continue
		}
		cleaned := urlRe.ReplaceAllString(line, "")
		cleaned = emptyParensRe.ReplaceAllString(cleaned, "")
		cleaned = multiSpaceRe.ReplaceAllString(cleaned, " ")
		out = append(out, strings.TrimRight(cleaned, " \t"))
	}
	return ClampRunes(strings.TrimSpace(strings.Join(out, "\n")), MaxYouTubeDescriptionRunes)
}

// BuildDescription formats the full YouTube description guaranteed <= 5,000 characters,
// preserving the hook, artwork attribution (@username, no links), and trailing hashtags before trimming excess lines.
func BuildDescription(hook string, related []model.ChannelVideo, chapters []model.Chapter, photoAttribution string, hashtags []string) string {
	hookClean := clampRunes(SanitizeHumanDescriptionHook(hook), 1800)

	var tailParts []string
	if cleanAttr := SanitizeAttributionNoLinks(photoAttribution); cleanAttr != "" {
		tailParts = append(tailParts, "Artwork: "+clampRunes(cleanAttr, 250))
	}
	if len(hashtags) > 0 {
		tailParts = append(tailParts, strings.Join(hashtags, " "))
	}

	assemble := func(relBlock, chapBlock string) string {
		var parts []string
		if hookClean != "" {
			parts = append(parts, hookClean)
		}
		if relBlock != "" {
			parts = append(parts, relBlock)
		}
		if chapBlock != "" {
			parts = append(parts, chapBlock)
		}
		parts = append(parts, tailParts...)
		return strings.Join(parts, "\n\n")
	}

	relBlock := ""
	if len(related) > 0 {
		var sb strings.Builder
		sb.WriteString("Listen Next:")
		for _, v := range related {
			fmt.Fprintf(&sb, "\n- %s", SanitizeYouTubeText(v.Title))
		}
		relBlock = sb.String()
	}

	chapBlock := ""
	if len(chapters) > 0 {
		var sb strings.Builder
		sb.WriteString("Chapters:")
		for _, ch := range chapters {
			line := fmt.Sprintf("\n%s %s", ch.Timestamp, SanitizeYouTubeText(ch.Title))
			cand := sb.String() + line
			if utf8.RuneCountInString(assemble(relBlock, cand)) <= maxYouTubeDescriptionRunes {
				sb.WriteString(line)
			} else {
				break
			}
		}
		if sb.Len() > len("Chapters:") {
			chapBlock = sb.String()
		}
	}

	full := assemble(relBlock, chapBlock)
	if utf8.RuneCountInString(full) > maxYouTubeDescriptionRunes && relBlock != "" {
		full = assemble("", chapBlock)
	}
	if utf8.RuneCountInString(full) > maxYouTubeDescriptionRunes {
		full = assemble("", "")
	}
	return ClampRunes(full, maxYouTubeDescriptionRunes)
}

// ClampRunes truncates s cleanly to at most max runes.
func ClampRunes(s string, max int) string {
	return clampRunes(s, max)
}

func formatDurationCue(sec float64) string {
	if sec >= 5400 {
		return "2 Hour Mix"
	}
	if sec >= 3000 {
		return "1 Hour Mix"
	}
	mins := int(sec / 60)
	if mins < 1 {
		mins = 1
	}
	return fmt.Sprintf("%d Min Mix", mins)
}

func clampRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max]))
}

func limitSlice(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
