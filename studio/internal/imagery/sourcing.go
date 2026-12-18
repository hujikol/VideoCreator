package imagery

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"golang.org/x/sync/errgroup"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

var (
	nonSlugRe     = regexp.MustCompile(`[^a-z0-9]+`)
	pexelsIDRe    = regexp.MustCompile(`/photos/(\d+)/`)
	unsplashURL   = regexp.MustCompile(`^https?://images\.unsplash\.com/(photo-[A-Za-z0-9_-]+)`)
	handleInURLRe = regexp.MustCompile(`/(@[A-Za-z0-9._-]+)`)
	personHintRe  = regexp.MustCompile(`(?i)\b(person|people|man|men|woman|women|girl|girls|boy|boys|child|children|kid|kids|portrait|portraits|face|faces|headshot|singer|musician|musicians|trumpeter|pianist|guitarist|saxophonist|drummer|band|crowd|couple|lady|gentleman|dj|performer|model|selfie|human|humans|smiling|pedestrian|pedestrians|tourist|tourists|friends|silhouette)\b`)
)

// ExtractHandle extracts an @username handle from an Unsplash or Pexels profile URL.
func ExtractHandle(profileURL string) string {
	s := strings.TrimSpace(profileURL)
	if s == "" {
		return ""
	}
	if q := strings.IndexAny(s, "?#"); q >= 0 {
		s = s[:q]
	}
	s = strings.TrimRight(s, "/")
	m := handleInURLRe.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// FormatAttribution formats photographer attribution using @username without any URLs.
func FormatAttribution(author, profileURL, provider string) string {
	providerLabel := strings.TrimSpace(provider)
	if strings.EqualFold(providerLabel, "pexels") {
		providerLabel = "Pexels"
	} else if strings.EqualFold(providerLabel, "unsplash") {
		providerLabel = "Unsplash"
	} else if providerLabel == "" {
		providerLabel = "Stock"
	}

	a := strings.TrimSpace(author)
	handle := ExtractHandle(profileURL)
	if handle != "" {
		isGeneric := a == "" ||
			strings.EqualFold(a, "Unsplash Photographer") ||
			strings.EqualFold(a, "Pexels Photographer") ||
			strings.EqualFold(strings.TrimPrefix(a, "@"), strings.TrimPrefix(handle, "@"))
		if isGeneric {
			return fmt.Sprintf("Photo by %s on %s", handle, providerLabel)
		}
		return fmt.Sprintf("Photo by %s (%s) on %s", a, handle, providerLabel)
	}
	if a == "" {
		a = providerLabel + " Photographer"
	}
	return fmt.Sprintf("Photo by %s on %s", a, providerLabel)
}

// ContainsPersonHint checks whether stock photo alt/description text implies a person, crowd, or face.
func ContainsPersonHint(alt string) bool {
	return personHintRe.MatchString(alt)
}

// Sourcer searches Unsplash and Pexels via go-rod/rod (no API keys required) and ranks candidates via agy.exe vision.
type Sourcer struct {
	cfg       *config.Config
	bus       *logbus.Bus
	agyClient *agy.Client
}

// NewSourcer creates a go-rod/rod image sourcer.
func NewSourcer(cfg *config.Config, bus *logbus.Bus, agyClient *agy.Client) *Sourcer {
	return &Sourcer{cfg: cfg, bus: bus, agyClient: agyClient}
}

// UnsplashSlug formats a search query into an Unsplash URL slug (lowercase, hyphen-separated).
func UnsplashSlug(query string) string {
	s := strings.ToLower(strings.TrimSpace(query))
	s = nonSlugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// NormalizeUnsplashURL converts an Unsplash image src into a clean high-res JPEG URL,
// rejecting paid Unsplash+ (plus.unsplash.com) and profile avatar URLs.
func NormalizeUnsplashURL(raw string) (photoID string, cleanURL string, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "plus.unsplash.com") || strings.Contains(raw, "profile-") {
		return "", "", false
	}
	m := unsplashURL.FindStringSubmatch(raw)
	if len(m) < 2 {
		return "", "", false
	}
	photoID = m[1]
	base := "https://images.unsplash.com/" + photoID
	return photoID, base + "?fm=jpg&fit=max&w=2400&q=85", true
}

// NormalizePexelsURL extracts the Pexels photo ID and normalizes it to a 2400px JPEG URL.
func NormalizePexelsURL(raw string) (photoID string, cleanURL string, ok bool) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "images.pexels.com/photos/") {
		return "", "", false
	}
	m := pexelsIDRe.FindStringSubmatch(raw)
	if len(m) < 2 {
		return "", "", false
	}
	id := m[1]
	return id, fmt.Sprintf("https://images.pexels.com/photos/%s/pexels-photo-%s.jpeg?auto=compress&cs=tinysrgb&w=2400", id, id), true
}

// IsLandscapeCandidate validates minimum resolution and 16:9-friendly landscape aspect ratio.
func IsLandscapeCandidate(w, h int) bool {
	if w < 1200 || h < 675 {
		return false
	}
	ar := float64(w) / float64(h)
	return ar >= 1.35 && ar <= 2.2
}

// DetectBotChallenge checks whether a page shows a CAPTCHA, Cloudflare, or Turnstile gate.
func DetectBotChallenge(title, body string) bool {
	combined := strings.ToLower(title + "\n" + body)
	markers := []string{
		"just a moment",
		"attention required! | cloudflare",
		"verify you are human",
		"cf-turnstile",
		"g-recaptcha",
		"hcaptcha",
		"checking your browser before accessing",
	}
	for _, m := range markers {
		if strings.Contains(combined, m) {
			return true
		}
	}
	return false
}

// Artwork search modes control how stock imagery queries and rankings balance preset references vs album mood.
const (
	SearchModePresetRef = "preset_ref"
	SearchModeBlend     = "blend"
	SearchModeMood      = "mood"
)

// NormalizeSearchModeInput normalizes a user-supplied artwork search mode string.
func NormalizeSearchModeInput(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SearchModePresetRef:
		return SearchModePresetRef
	case SearchModeBlend:
		return SearchModeBlend
	case SearchModeMood:
		return SearchModeMood
	default:
		return ""
	}
}

// ResolveSearchMode resolves an effective search mode from user input and available preset context.
func ResolveSearchMode(raw string, hasRefs, hasPresetPrompt bool) string {
	switch NormalizeSearchModeInput(raw) {
	case SearchModeMood:
		return SearchModeMood
	case SearchModePresetRef:
		if hasRefs || hasPresetPrompt {
			return SearchModePresetRef
		}
		return SearchModeMood
	case SearchModeBlend:
		if hasRefs || hasPresetPrompt {
			return SearchModeBlend
		}
		return SearchModeMood
	default:
		if hasRefs {
			return SearchModePresetRef
		}
		if hasPresetPrompt {
			return SearchModeBlend
		}
		return SearchModeMood
	}
}

// SearchOptions controls mood-aware and preset-reference artwork sourcing and vision ranking.
type SearchOptions struct {
	Style               *model.ChannelStyleProfile
	Mood                *model.AlbumMoodProfile
	ThumbnailPreset     *model.ThumbnailPreset
	ReferenceImagePaths []string
	SearchMode          string // "" (auto) | "preset_ref" | "blend" | "mood"
	AllowPeople         bool
	PreviousQueries     []string
	ExcludeIDs          []string
	ExcludeURLs         []string
}

// pickRepresentativeTracks selects up to 3 evenly spaced tracks (first, middle, last) that exist on disk.
func pickRepresentativeTracks(tracks []model.Track) []model.Track {
	var valid []model.Track
	for _, t := range tracks {
		if strings.TrimSpace(t.Path) != "" {
			if st, err := os.Stat(t.Path); err == nil && !st.IsDir() {
				valid = append(valid, t)
			}
		}
	}
	if len(valid) <= 3 {
		return valid
	}
	return []model.Track{
		valid[0],
		valid[len(valid)/2],
		valid[len(valid)-1],
	}
}

// InferAlbumMoodFromAudio samples up to 3 representative tracks via local FFmpeg (20s MP3 snippets)
// and prompts Gemini (agy.exe, 0 Colab credits) to listen and extract a truthful AlbumMoodProfile.
func (s *Sourcer) InferAlbumMoodFromAudio(ctx context.Context, albumName string, tracks []model.Track, outDir string) (*model.AlbumMoodProfile, error) {
	if s.cfg == nil || s.cfg.AgyBin == "" || s.agyClient == nil {
		return nil, fmt.Errorf("agy client unavailable for audio mood inference")
	}
	sampleDir := filepath.Join(outDir, "_mood_samples")
	_ = os.RemoveAll(sampleDir)
	defer func() { _ = os.RemoveAll(sampleDir) }()

	var clipFiles []string
	var addDirs []string
	if s.cfg.FFmpegBin != "" {
		chosen := pickRepresentativeTracks(tracks)
		if len(chosen) > 0 && os.MkdirAll(sampleDir, 0o755) == nil {
			for i, t := range chosen {
				startSec := 0.0
				if t.Duration > 45 {
					startSec = t.Duration * 0.25
					if startSec > 45 {
						startSec = 45
					}
				}
				dst := filepath.Join(sampleDir, fmt.Sprintf("sample_%d.mp3", i+1))
				cmd := exec.CommandContext(ctx, s.cfg.FFmpegBin,
					"-y", "-hide_banner", "-loglevel", "error",
					"-ss", fmt.Sprintf("%.1f", startSec),
					"-t", "20",
					"-i", t.Path,
					"-ac", "2", "-ar", "44100", "-b:a", "96k",
					dst,
				)
				if err := cmd.Run(); err == nil {
					if st, stErr := os.Stat(dst); stErr == nil && st.Size() > 1024 {
						clipFiles = append(clipFiles, fmt.Sprintf("%s (from track %q)", dst, t.CleanTitle))
					}
				}
			}
		}
	}

	var trackTitles []string
	for _, t := range tracks {
		trackTitles = append(trackTitles, t.CleanTitle)
	}

	audioBlock := "No audio clips could be extracted; infer thoughtfully from the album title and tracklist."
	if len(clipFiles) > 0 {
		addDirs = []string{sampleDir}
		audioBlock = fmt.Sprintf("LISTEN CAREFULLY to these real 20-second audio excerpts from the album:\n- %s", strings.Join(clipFiles, "\n- "))
		if s.bus != nil {
			s.bus.Infof("imagery", "Listening to %d local audio preview(s) via Gemini to capture real album mood (0 Colab credits)...", len(clipFiles))
		}
	}

	prompt := fmt.Sprintf(`Analyze the real musical mood and visual atmosphere of this music album so we can pick the highest-converting, emotionally truthful YouTube thumbnail photography.

Album Title: %q
Tracklist: %s
%s

Return JSON strictly matching album_mood.schema.json:
- main_mood: 2-5 words capturing the true emotional core (e.g. "melancholic rainy midnight nostalgia", "sunlit breezy morning focus", "smoky late-night lounge").
- genre_core: exact musical genre/subgenre heard in the audio (e.g. "Cool Jazz Quartet", "Warm Lo-Fi Rhodes & Vinyl", "Cinematic Neo-Classical Piano").
- instrumentation: 3-5 dominant instruments actually heard.
- mix_texture: sonic production character (e.g. "warm analog tape saturation, brushed drums, intimate room").
- energy_level: one of "very calm", "relaxed", "steady groove", "uplifting", "intense".
- tempo_bpm: estimated average BPM integer.
- key_family: estimated tonal mood/key feel (e.g. "minor keys / warm Dorian", "major mellow seventh chords").
- time_of_day: natural setting (e.g. "late night", "rainy afternoon", "golden hour sunset", "early morning").
- visual_vibe: concrete photographic scene & lighting aesthetic that matches this exact music (e.g. "dim amber lamp inside a quiet Tokyo vinyl cafe looking out at wet neon streets").
- color_palette: dominant 3-4 visual colors matching the sound (e.g. "deep indigo, warm amber tungsten, muted espresso brown").
- forbidden_drifts: visual or mood mismatches to avoid (e.g. "no harsh daylight neon party scenes or corporate office stock photos").`,
		albumName,
		strings.Join(trackTitles, ", "),
		audioBlock,
	)

	var out model.AlbumMoodProfile
	if err := s.agyClient.RunJSON(ctx, prompt, "album_mood.schema.json", addDirs, &out); err != nil {
		return nil, fmt.Errorf("infer album mood: %w", err)
	}
	if len(clipFiles) > 0 {
		out.Source = "audio_listen"
	} else {
		out.Source = "tracklist_inferred"
	}
	return &out, nil
}

// SearchAndRank queries Unsplash & Pexels using headless Chrome via go-rod/rod,
// downloads & verifies landscape candidates, and ranks the top 4 using agy.exe vision.
func (s *Sourcer) SearchAndRank(ctx context.Context, albumName string, tracks []model.Track, slug string, outDir string, style ...*model.ChannelStyleProfile) ([]string, []model.ImageCandidate, error) {
	var opts SearchOptions
	if len(style) > 0 {
		opts.Style = style[0]
	}
	return s.SearchAndRankWithOptions(ctx, albumName, tracks, slug, outDir, opts)
}

// SearchAndRankWithOptions runs preset-reference and/or mood-aware Unsplash/Pexels sourcing and CTR-focused vision ranking.
func (s *Sourcer) SearchAndRankWithOptions(ctx context.Context, albumName string, tracks []model.Track, slug string, outDir string, opts SearchOptions) ([]string, []model.ImageCandidate, error) {
	candDir := filepath.Join(outDir, "candidates")
	if err := os.MkdirAll(candDir, 0o755); err != nil {
		return nil, nil, err
	}

	validRefs := filterValidReferencePaths(opts.ReferenceImagePaths, 5)
	hasPresetPrompt := opts.ThumbnailPreset != nil && strings.TrimSpace(opts.ThumbnailPreset.Prompt) != ""
	mode := ResolveSearchMode(opts.SearchMode, len(validRefs) > 0, hasPresetPrompt)

	queries := s.generateQueries(ctx, albumName, tracks, opts)
	if s.bus != nil {
		s.bus.Infof("imagery", "Searching Unsplash & Pexels via go-rod/rod (mode=%s, refs=%d) for queries: %v", mode, len(validRefs), queries)
	}

	browser, err := s.launchHeadlessBrowser()
	if err != nil {
		if s.bus != nil {
			s.bus.Warnf("imagery", "Could not launch Chrome/Edge for Rod stock search (%v); upload a local image in Tab 3.", err)
		}
		return queries, nil, nil
	}
	defer func() { _ = browser.Close() }()

	maxQ := 5
	if len(queries) < maxQ {
		maxQ = len(queries)
	}

	var buckets [][]model.ImageCandidate
	for _, q := range queries[:maxQ] {
		if res, err := s.searchUnsplashRod(ctx, browser, q, opts.AllowPeople); err != nil {
			if s.bus != nil {
				s.bus.Warnf("imagery", "Unsplash (Rod) %q: %v", q, err)
			}
		} else if len(res) > 0 {
			buckets = append(buckets, res)
		}

		if res, err := s.searchPexelsRod(ctx, browser, q, opts.AllowPeople); err != nil {
			if s.bus != nil {
				s.bus.Warnf("imagery", "Pexels (Rod) %q: %v", q, err)
			}
		} else if len(res) > 0 {
			buckets = append(buckets, res)
		}
	}

	exclIDs := make(map[string]bool, len(opts.ExcludeIDs))
	for _, id := range opts.ExcludeIDs {
		if id = strings.TrimSpace(id); id != "" {
			exclIDs[id] = true
		}
	}
	exclURLs := make(map[string]bool, len(opts.ExcludeURLs))
	for _, u := range opts.ExcludeURLs {
		if u = strings.TrimSpace(u); u != "" {
			exclURLs[u] = true
		}
	}

	maxPerBucket := 2
	if len(queries) <= 2 {
		maxPerBucket = 3
	}
	pool := selectDiversePool(buckets, exclIDs, exclURLs, 14, maxPerBucket)
	if len(pool) == 0 {
		if s.bus != nil {
			s.bus.Warnf("imagery", "No landscape stock candidates returned from Unsplash/Pexels (you can upload a custom local image in Tab 3).")
		}
		return queries, nil, nil
	}

	dlGroup, dctx := errgroup.WithContext(ctx)
	dlGroup.SetLimit(4)
	for i := range pool {
		idx := i
		dlGroup.Go(func() error {
			dst := filepath.Join(candDir, pool[idx].ID+".jpg")
			w, h, err := downloadAndVerifyImage(dctx, pool[idx].URL, refererFor(pool[idx].Provider), dst)
			if err != nil {
				if s.bus != nil {
					s.bus.Warnf("imagery", "Skip candidate %s: %v", pool[idx].ID, err)
				}
				return nil
			}
			pool[idx].Width = w
			pool[idx].Height = h
			pool[idx].LocalPath = dst
			outputsRoot := ""
			if s.cfg != nil {
				outputsRoot = s.cfg.OutputsDir
			}
			relPrefix := OutputURLPrefix(outputsRoot, outDir, slug)
			pool[idx].PreviewURL = fmt.Sprintf("/outputs/%s/candidates/%s.jpg", relPrefix, pool[idx].ID)
			return nil
		})
	}
	_ = dlGroup.Wait()

	downloaded := make([]model.ImageCandidate, 0, len(pool))
	for _, c := range pool {
		if c.LocalPath != "" {
			downloaded = append(downloaded, c)
		}
	}
	if len(downloaded) == 0 {
		return queries, nil, nil
	}

	ranked := s.rankWithAgy(ctx, albumName, tracks, candDir, downloaded, opts)
	if len(ranked) > 6 {
		ranked = ranked[:6]
	}
	return queries, ranked, nil
}

// selectDiversePool balances candidates evenly across query/provider buckets and filters previously seen IDs/URLs.
func selectDiversePool(buckets [][]model.ImageCandidate, excludeIDs, excludeURLs map[string]bool, maxTotal, maxPerBucket int) []model.ImageCandidate {
	if maxTotal <= 0 || len(buckets) == 0 {
		return nil
	}
	if maxPerBucket <= 0 {
		maxPerBucket = 2
	}

	pool := make([]model.ImageCandidate, 0, maxTotal)
	seenFresh := make(map[string]bool)
	var recycled []model.ImageCandidate
	seenRecycled := make(map[string]bool)
	takenPerBucket := make([]int, len(buckets))
	bucketCursors := make([]int, len(buckets))

	// Pass 1: take up to maxPerBucket fresh unseen items per bucket so early queries never starve later ones.
	for bi, b := range buckets {
		for bucketCursors[bi] < len(b) && takenPerBucket[bi] < maxPerBucket && len(pool) < maxTotal {
			c := b[bucketCursors[bi]]
			bucketCursors[bi]++
			key := candidateDedupeKey(c)
			if key == "" {
				continue
			}
			isExcluded := (excludeIDs != nil && excludeIDs[c.ID]) || (excludeURLs != nil && excludeURLs[c.URL])
			if isExcluded {
				if !seenRecycled[key] {
					seenRecycled[key] = true
					recycled = append(recycled, c)
				}
				continue
			}
			if seenFresh[key] {
				continue
			}
			seenFresh[key] = true
			pool = append(pool, c)
			takenPerBucket[bi]++
		}
	}

	// Pass 2: round-robin remaining fresh unseen items across buckets up to maxTotal.
	for len(pool) < maxTotal {
		progressed := false
		for bi, b := range buckets {
			if len(pool) >= maxTotal {
				break
			}
			for bucketCursors[bi] < len(b) {
				c := b[bucketCursors[bi]]
				bucketCursors[bi]++
				key := candidateDedupeKey(c)
				if key == "" {
					continue
				}
				isExcluded := (excludeIDs != nil && excludeIDs[c.ID]) || (excludeURLs != nil && excludeURLs[c.URL])
				if isExcluded {
					if !seenRecycled[key] {
						seenRecycled[key] = true
						recycled = append(recycled, c)
					}
					continue
				}
				if seenFresh[key] {
					continue
				}
				seenFresh[key] = true
				pool = append(pool, c)
				progressed = true
				break
			}
		}
		if !progressed {
			break
		}
	}

	if len(pool) == 0 && len(recycled) > 0 {
		if len(recycled) > maxTotal {
			return recycled[:maxTotal]
		}
		return recycled
	}
	return pool
}

func candidateDedupeKey(c model.ImageCandidate) string {
	if u := strings.TrimSpace(c.URL); u != "" {
		return u
	}
	return strings.TrimSpace(c.ID)
}

func (s *Sourcer) launchHeadlessBrowser() (*rod.Browser, error) {
	prof := filepath.Join(s.cfg.SecretsDir, "rod_stock_profile")
	_ = os.MkdirAll(prof, 0o755)

	l := launcher.New().
		Leakless(false).
		UserDataDir(prof).
		Delete("enable-automation").
		Set("disable-blink-features", "AutomationControlled").
		Headless(true)

	bin := s.cfg.ChromeBin
	if bin == "" {
		if p, ok := launcher.LookPath(); ok {
			bin = p
		}
	}
	if bin == "" {
		return nil, fmt.Errorf("Chrome/Edge executable not found")
	}
	l = l.Bin(bin)

	u, err := l.Launch()
	if err != nil {
		return nil, err
	}
	b := rod.New().ControlURL(u)
	if err := b.Connect(); err != nil {
		return nil, err
	}
	return b, nil
}

type rawRodItem struct {
	Src    string `json:"src"`
	Alt    string `json:"alt"`
	Author string `json:"author"`
	Href   string `json:"href"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (s *Sourcer) searchUnsplashRod(ctx context.Context, browser *rod.Browser, query string, allowPeople bool) ([]model.ImageCandidate, error) {
	slug := UnsplashSlug(query)
	if slug == "" {
		return nil, nil
	}
	target := fmt.Sprintf("https://unsplash.com/s/photos/%s?orientation=landscape", slug)

	tab, err := newTab(ctx, browser, target, `img[src*="images.unsplash.com/photo-"]`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tab.Close() }()

	if blocked, msg := checkPageChallenge(tab); blocked {
		return nil, fmt.Errorf("bot challenge detected (%s); stopped without bypassing", msg)
	}

	res, err := tab.Timeout(8 * time.Second).Eval(`() => {
		const out = [];
		const imgs = document.querySelectorAll('img[src*="images.unsplash.com/photo-"]');
		for (const img of imgs) {
			const src = img.currentSrc || img.src || "";
			if (!src || src.includes("plus.unsplash.com") || src.includes("profile-")) continue;
			const w = img.naturalWidth || img.width || 0;
			const h = img.naturalHeight || img.height || 0;
			if (w > 0 && h > 0 && w <= h) continue;
			let author = "", href = "";
			const fig = img.closest("figure");
			if (fig) {
				const a = fig.querySelector('a[href*="/@"]');
				if (a) { author = (a.textContent || "").trim(); href = a.href || ""; }
			}
			out.push({ src, alt: img.alt || "", author, href, width: w, height: h });
			if (out.length >= 20) break;
		}
		return out;
	}`)
	if err != nil {
		return nil, err
	}

	var items []rawRodItem
	if err := res.Value.Unmarshal(&items); err != nil {
		return nil, err
	}

	out := make([]model.ImageCandidate, 0, len(items))
	for _, it := range items {
		if !allowPeople && ContainsPersonHint(it.Alt) {
			continue
		}
		id, cleanURL, ok := NormalizeUnsplashURL(it.Src)
		if !ok {
			continue
		}
		author := strings.TrimSpace(it.Author)
		if author == "" {
			if h := ExtractHandle(it.Href); h != "" {
				author = h
			} else {
				author = "Unsplash Photographer"
			}
		}
		attr := FormatAttribution(it.Author, it.Href, "Unsplash")
		out = append(out, model.ImageCandidate{
			ID:              "unsplash_" + id,
			Provider:        "unsplash",
			URL:             cleanURL,
			Width:           it.Width,
			Height:          it.Height,
			Photographer:    author,
			PhotographerURL: it.Href,
			Attribution:     attr,
		})
	}
	return out, nil
}

func (s *Sourcer) searchPexelsRod(ctx context.Context, browser *rod.Browser, query string, allowPeople bool) ([]model.ImageCandidate, error) {
	target := fmt.Sprintf("https://www.pexels.com/search/%s/?orientation=landscape", url.PathEscape(strings.TrimSpace(query)))

	tab, err := newTab(ctx, browser, target, `img[src*="images.pexels.com/photos/"]`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tab.Close() }()

	if blocked, msg := checkPageChallenge(tab); blocked {
		return nil, fmt.Errorf("bot challenge detected (%s); stopped without bypassing", msg)
	}

	res, err := tab.Timeout(8 * time.Second).Eval(`() => {
		const out = [];
		const imgs = document.querySelectorAll('img[src*="images.pexels.com/photos/"]');
		for (const img of imgs) {
			const src = img.currentSrc || img.src || "";
			if (!src || !src.includes("images.pexels.com/photos/")) continue;
			const w = img.naturalWidth || img.width || 0;
			const h = img.naturalHeight || img.height || 0;
			if (w > 0 && h > 0 && w <= h) continue;
			let author = "", href = "";
			const art = img.closest("article");
			if (art) {
				const a = art.querySelector('a[href*="/@"]');
				if (a) { author = (a.textContent || "").trim(); href = a.href || ""; }
			}
			out.push({ src, alt: img.alt || "", author, href, width: w, height: h });
			if (out.length >= 20) break;
		}
		return out;
	}`)
	if err != nil {
		return nil, err
	}

	var items []rawRodItem
	if err := res.Value.Unmarshal(&items); err != nil {
		return nil, err
	}

	out := make([]model.ImageCandidate, 0, len(items))
	for _, it := range items {
		if !allowPeople && ContainsPersonHint(it.Alt) {
			continue
		}
		id, cleanURL, ok := NormalizePexelsURL(it.Src)
		if !ok {
			continue
		}
		author := strings.TrimSpace(it.Author)
		if author == "" {
			if h := ExtractHandle(it.Href); h != "" {
				author = h
			} else {
				author = "Pexels Photographer"
			}
		}
		attr := FormatAttribution(it.Author, it.Href, "Pexels")
		out = append(out, model.ImageCandidate{
			ID:              "pexels_" + id,
			Provider:        "pexels",
			URL:             cleanURL,
			Width:           it.Width,
			Height:          it.Height,
			Photographer:    author,
			PhotographerURL: it.Href,
			Attribution:     attr,
		})
	}
	return out, nil
}

func newTab(ctx context.Context, browser *rod.Browser, targetURL, waitSelector string) (*rod.Page, error) {
	page, err := browser.Context(ctx).Page(proto.TargetCreateTarget{URL: targetURL})
	if err != nil {
		return nil, err
	}
	_ = page.Timeout(12 * time.Second).WaitLoad()
	_, _ = page.Timeout(8 * time.Second).Element(waitSelector)
	return page, nil
}

func checkPageChallenge(page *rod.Page) (bool, string) {
	info, err := page.Info()
	title := ""
	if err == nil && info != nil {
		title = info.Title
	}
	body := ""
	if res, err := page.Timeout(3 * time.Second).Eval(`() => (document.body && document.body.innerText ? document.body.innerText.slice(0, 1200) : "")`); err == nil {
		body = res.Value.Str()
	}
	if DetectBotChallenge(title, body) {
		return true, title
	}
	return false, ""
}

// OutputURLPrefix returns the slash-separated path relative to outputsDir for outDir
// (e.g. "midnight-bebop/tracks/alto-sax-session"), falling back to nested tracks detection or fallbackSlug.
func OutputURLPrefix(outputsDir, outDir, fallbackSlug string) string {
	cleanOut := filepath.Clean(strings.TrimSpace(outDir))
	cleanRoot := filepath.Clean(strings.TrimSpace(outputsDir))
	if strings.TrimSpace(outputsDir) != "" && strings.TrimSpace(outDir) != "" {
		if rel, err := filepath.Rel(cleanRoot, cleanOut); err == nil && rel != "" && rel != "." && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	if strings.TrimSpace(outDir) != "" {
		parentDir := filepath.Dir(cleanOut)
		if filepath.Base(parentDir) == "tracks" {
			grandParent := filepath.Dir(parentDir)
			albumBase := filepath.Base(grandParent)
			trackBase := filepath.Base(cleanOut)
			if albumBase != "" && albumBase != "." && trackBase != "" && trackBase != "." {
				return filepath.ToSlash(filepath.Join(albumBase, "tracks", trackBase))
			}
		}
	}
	return strings.Trim(filepath.ToSlash(strings.TrimSpace(fallbackSlug)), "/")
}

// AddLocalImage copies a user-supplied image into outputs/<slug>/candidates/ as top candidate.
func AddLocalImage(srcPath, slug, outDir string) (*model.ImageCandidate, error) {
	return AddLocalImageInOutputs(srcPath, slug, outDir, "")
}

// AddLocalImageInOutputs copies a user-supplied image into outDir/candidates/ and builds a PreviewURL relative to outputsDir.
func AddLocalImageInOutputs(srcPath, slug, outDir, outputsDir string) (*model.ImageCandidate, error) {
	candDir := filepath.Join(outDir, "candidates")
	if err := os.MkdirAll(candDir, 0o755); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(srcPath))
	if ext == "" {
		ext = ".jpg"
	}
	id := fmt.Sprintf("local_%d", time.Now().Unix())
	dst := filepath.Join(candDir, id+ext)
	b, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		return nil, err
	}
	relPrefix := OutputURLPrefix(outputsDir, outDir, slug)
	return &model.ImageCandidate{
		ID:          id,
		Provider:    "local",
		LocalPath:   dst,
		PreviewURL:  fmt.Sprintf("/outputs/%s/candidates/%s%s", relPrefix, id, ext),
		Attribution: "Custom local artwork",
		Score:       100,
		Reason:      "User selected local image",
	}, nil
}

func formatMoodSearchBlock(m *model.AlbumMoodProfile) string {
	if m == nil || (m.MainMood == "" && m.GenreCore == "" && m.VisualVibe == "") {
		return ""
	}
	return fmt.Sprintf(`
REAL ALBUM MUSICAL MOOD (MUST drive photography scene, lighting, and color temperature):
- Main Mood: %s
- Core Genre: %s | Energy: %s | Time of Day: %s
- Instrumentation: %s
- Visual Atmosphere: %s
- Color Palette: %s
- Visual Mismatches to Avoid: %s`,
		m.MainMood,
		m.GenreCore,
		m.EnergyLevel,
		m.TimeOfDay,
		strings.Join(m.Instrumentation, ", "),
		m.VisualVibe,
		m.ColorPalette,
		m.ForbiddenDrifts,
	)
}

var (
	hexColorRe = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	cssUnitRe  = regexp.MustCompile(`\b\d+(?:\.\d+)?(?:px|em|rem|vw|vh|%)\b`)
	nonWordRe  = regexp.MustCompile(`[^a-zA-Z0-9\s-]+`)
)

func filterValidReferencePaths(paths []string, limit int) []string {
	if len(paths) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, raw := range paths {
		cleaned := filepath.Clean(strings.TrimSpace(raw))
		if cleaned == "" || cleaned == "." {
			continue
		}
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		if st, err := os.Stat(cleaned); err == nil && !st.IsDir() {
			seen[key] = true
			out = append(out, cleaned)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

func collectUniqueReferenceDirs(paths []string) []string {
	var dirs []string
	for _, p := range paths {
		dirs = appendUniqueDir(dirs, filepath.Dir(p))
	}
	return dirs
}

func extractVisualKeywordsFromPrompt(prompt string) []string {
	s := strings.TrimSpace(prompt)
	if s == "" {
		return nil
	}
	s = hexColorRe.ReplaceAllString(s, " ")
	s = cssUnitRe.ReplaceAllString(s, " ")
	s = nonWordRe.ReplaceAllString(s, " ")

	stop := map[string]bool{
		"serif": true, "sans": true, "sans-serif": true, "font": true, "fonts": true,
		"headline": true, "headlines": true, "typography": true, "text": true, "textless": true,
		"letter-spacing": true, "tracking": true, "margin": true, "padding": true,
		"badge": true, "badges": true, "rgba": true, "rgb": true, "html": true, "css": true,
		"tracklist": true, "watermark": true, "title": true, "case": true, "lowercase": true,
		"uppercase": true, "italic": true, "bold": true, "weight": true, "regular": true,
		"cormorant": true, "garamond": true, "playfair": true, "display": true, "inter": true,
		"helvetica": true, "neue": true, "georgia": true, "monospace": true, "typewriter": true,
		"subtitle": true, "subtitles": true, "overlay": true, "overlays": true, "scrim": true,
		"scrims": true, "vignette": true, "grain": true, "border": true, "borders": true,
		"pillarbox": true, "drop-shadow": true, "shadow": true, "shadows": true,
		"transform": true, "translate": true, "centered": true, "center": true, "dead-center": true,
		"bottom": true, "top": true, "left": true, "right": true, "margin-bottom": true,
		"opacity": true, "percentage": true, "percent": true, "thumbnail": true, "thumbnails": true,
		"16": true, "9": true, "1280x720": true, "35mm": true, "vhs": true, "youtube": true,
		"browse": true, "homepage": true, "mobile": true, "feeds": true, "channel": true,
		"signature": true, "zero": true, "avoid": true, "never": true, "strictly": true,
		"compose": true, "render": true, "style": true, "place": true, "apply": true,
		"keep": true, "around": true, "with": true, "from": true, "into": true, "that": true,
		"this": true, "your": true, "the": true, "and": true, "for": true, "over": true,
		"like": true, "such": true, "only": true, "single": true, "line": true, "words": true,
		"word": true, "small": true, "large": true, "tiny": true, "subtle": true, "soft": true,
		"clean": true, "pure": true, "high": true, "low": true, "full-bleed": true, "frame": true,
		"canvas": true, "layout": true, "graphic": true, "duration": true, "pill": true,
		"pills": true, "box": true, "boxes": true, "bar": true, "bars": true, "clickbait": true,
	}

	var kept []string
	seen := map[string]bool{}
	for _, tok := range strings.Fields(s) {
		low := strings.ToLower(strings.Trim(tok, "-"))
		if len(low) < 4 || stop[low] || seen[low] {
			continue
		}
		seen[low] = true
		kept = append(kept, low)
		if len(kept) >= 9 {
			break
		}
	}
	if len(kept) < 2 {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(kept) && len(out) < 3; i += 3 {
		end := i + 3
		if end > len(kept) {
			end = len(kept)
		}
		out = append(out, strings.Join(kept[i:end], " "))
	}
	return out
}

func fallbackQueries(albumName string, opts SearchOptions, mode string) []string {
	neutral := []string{
		"minimalist dramatic light architecture",
		"moody twilight misty landscape",
		"cinematic blue hour city horizon",
		"fine art textured shadow still life",
		"quiet atmospheric interior window light",
	}
	var out []string
	seen := map[string]bool{}
	add := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" {
			return
		}
		key := strings.ToLower(q)
		if !seen[key] {
			seen[key] = true
			out = append(out, q)
		}
	}

	if mode != SearchModeMood && opts.ThumbnailPreset != nil {
		for _, kw := range extractVisualKeywordsFromPrompt(opts.ThumbnailPreset.Prompt) {
			add(kw)
		}
		if lbl := strings.TrimSpace(strings.ReplaceAll(opts.ThumbnailPreset.Label, "(Channel Style)", "")); lbl != "" && mode == SearchModeBlend {
			add(lbl + " aesthetic photography")
		}
	} else if mode == SearchModeMood {
		if opts.Style != nil {
			for _, q := range opts.Style.RecommendedImageQueries {
				add(q)
			}
		}
		if opts.Mood != nil && strings.TrimSpace(opts.Mood.VisualVibe) != "" {
			vibeWords := strings.Fields(opts.Mood.VisualVibe)
			if len(vibeWords) > 5 {
				vibeWords = vibeWords[:5]
			}
			add(strings.Join(vibeWords, " "))
		}
		if strings.TrimSpace(albumName) != "" {
			add(strings.TrimSpace(albumName) + " aesthetic atmosphere")
		}
	}

	for _, q := range neutral {
		add(q)
	}
	if len(out) > 5 {
		return out[:5]
	}
	return out
}

func buildQueryPrompt(albumName string, tracks []model.Track, opts SearchOptions, mode string, validRefs []string) string {
	var titles []string
	for _, t := range tracks {
		if strings.TrimSpace(t.CleanTitle) != "" {
			titles = append(titles, t.CleanTitle)
		}
	}

	personRule := "STRICT SCENE RULE: EVERY query MUST depict environments, architecture, landscapes, objects, or atmospheric scenes WITHOUT ANY people, portraits, faces, crowds, or musicians."
	if opts.AllowPeople {
		personRule = "SCENE RULE: Atmospheric editorial compositions (people or quiet solitary silhouettes are allowed if they elevate the visual story and match the target aesthetic)."
	}

	prevRule := ""
	if len(opts.PreviousQueries) > 0 {
		prevRule = fmt.Sprintf("\nPREVIOUSLY USED QUERIES (do NOT repeat these or close synonyms; explore fresh scenes, subjects, and angles): %s", strings.Join(opts.PreviousQueries, "; "))
	}

	presetBlock := ""
	if opts.ThumbnailPreset != nil {
		label := strings.TrimSpace(opts.ThumbnailPreset.Label)
		promptTxt := strings.TrimSpace(opts.ThumbnailPreset.Prompt)
		if label != "" || promptTxt != "" {
			presetBlock = fmt.Sprintf("\nCHOSEN CREATIVE DIRECTION PRESET (%s):\n%s\n(Extract ONLY the photographic subject matter, setting, lighting, texture, and color palette—completely ignore font, typography, text placement, CSS, or badge instructions.)", label, promptTxt)
		}
	}

	refsBlock := ""
	if len(validRefs) > 0 {
		refsBlock = fmt.Sprintf("\nREFERENCE IMAGES TO MATCH VISUALLY (visually inspect these files using your file-reading/vision capability and extract their real-world photographic subject matter, lighting, color palette, framing, and texture; IGNORE any overlaid text/typography on the reference thumbnails):\n- %s", strings.Join(validRefs, "\n- "))
	}

	styleNote := ""
	if opts.Style != nil && opts.Style.InVideoImageStyle != "" {
		styleNote = fmt.Sprintf("\nReference channel visual aesthetic: %s", opts.Style.InVideoImageStyle)
	}

	antiClicheRule := `ANTI-CLICHÉ & VARIETY RULE:
- Do NOT default to jazz or music clichés (such as vinyl records, turntables, saxophones, jazz clubs, coffee shops, pianos, or musicians) unless the preset reference images themselves explicitly depict them.
- Make all 5 queries explore DISTINCT scenes, subjects, locations, lighting angles, and compositions within the target aesthetic so the user gets rich visual variety.`

	switch mode {
	case SearchModePresetRef:
		lightTone := ""
		if opts.Mood != nil && (opts.Mood.MainMood != "" || opts.Mood.EnergyLevel != "") {
			lightTone = fmt.Sprintf("\nOptional subtle emotional tone hint (do NOT let music genre override the preset reference visuals): mood=%q, energy=%q", opts.Mood.MainMood, opts.Mood.EnergyLevel)
		}
		return fmt.Sprintf(`Generate 5 distinct, evocative 16:9 landscape stock photo search queries that find photography visually similar to the chosen Thumbnail Creative Direction Preset's reference images and visual aesthetic (for project %q).%s%s%s

Each query must be 2-4 vivid descriptive words suitable for Unsplash and Pexels search.
%s
%s%s`, albumName, refsBlock, presetBlock, lightTone, antiClicheRule, personRule, prevRule)

	case SearchModeBlend:
		blendMood := ""
		if opts.Mood != nil {
			blendMood = fmt.Sprintf("\nSECONDARY EMOTIONAL MOOD CUES (~30%% weight; harmonize emotionally without overriding the reference visual world or injecting literal music-instrument clichés):\n- Main Mood: %s | Energy: %s | Time of Day: %s | Color Palette: %s",
				opts.Mood.MainMood, opts.Mood.EnergyLevel, opts.Mood.TimeOfDay, opts.Mood.ColorPalette)
		}
		return fmt.Sprintf(`Generate 5 distinct, evocative 16:9 landscape stock photo search queries for project %q (tracks: %s) that anchor ~70%% on the chosen Thumbnail Creative Direction Preset's reference visuals and ~30%% on the album's emotional atmosphere.%s%s%s%s

Each query must be 2-4 vivid descriptive words suitable for Unsplash and Pexels search.
%s
%s%s`, albumName, strings.Join(titles, ", "), refsBlock, presetBlock, blendMood, styleNote, antiClicheRule, personRule, prevRule)

	default: // SearchModeMood
		return fmt.Sprintf(`Generate 5 distinct, evocative, high-CTR 16:9 landscape stock photo search queries for a YouTube music compilation titled %q with tracks: %s.%s%s
Keep each query 2-4 vivid descriptive words (e.g. "misty mountain road dawn", "minimalist concrete hall light", "rainy twilight city reflection", "quiet coastal cliffs dusk", "warm botanical shadow wall") suitable for Unsplash and Pexels search.
Make all 5 queries explore distinct scenes, subjects, and camera perspectives—never repeat one visual cliché across all 5 queries.
%s%s`, albumName, strings.Join(titles, ", "), formatMoodSearchBlock(opts.Mood), styleNote, personRule, prevRule)
	}
}

func (s *Sourcer) generateQueries(ctx context.Context, albumName string, tracks []model.Track, opts SearchOptions) []string {
	validRefs := filterValidReferencePaths(opts.ReferenceImagePaths, 5)
	hasPresetPrompt := opts.ThumbnailPreset != nil && strings.TrimSpace(opts.ThumbnailPreset.Prompt) != ""
	mode := ResolveSearchMode(opts.SearchMode, len(validRefs) > 0, hasPresetPrompt)
	fallback := fallbackQueries(albumName, opts, mode)
	if s.cfg == nil || s.cfg.AgyBin == "" || s.agyClient == nil {
		return fallback
	}

	prompt := buildQueryPrompt(albumName, tracks, opts, mode, validRefs)
	var addDirs []string
	if mode != SearchModeMood && len(validRefs) > 0 {
		addDirs = collectUniqueReferenceDirs(validRefs)
	}

	var out struct {
		Queries []string `json:"queries"`
	}
	if err := s.agyClient.RunJSON(ctx, prompt, "image_queries.schema.json", addDirs, &out); err != nil || len(out.Queries) == 0 {
		return fallback
	}
	return out.Queries
}

func buildRankPrompt(albumName string, tracks []model.Track, candDir string, cands []model.ImageCandidate, opts SearchOptions, mode string, validRefs []string) string {
	var list strings.Builder
	for _, c := range cands {
		fmt.Fprintf(&list, "- candidate_id=%q file=%q (%dx%d, provider=%s)\n", c.ID, filepath.Base(c.LocalPath), c.Width, c.Height, c.Provider)
	}
	var titles []string
	for _, t := range tracks {
		if strings.TrimSpace(t.CleanTitle) != "" {
			titles = append(titles, t.CleanTitle)
		}
	}

	styleNote := ""
	if opts.Style != nil && opts.Style.InVideoImageStyle != "" {
		styleNote = fmt.Sprintf("\nReference channel top-performing visual style: %s (thumbnail layout: %s)", opts.Style.InVideoImageStyle, opts.Style.ThumbnailLayout.Position)
	}
	personRule := "STRICT NO-PERSON / NO-FACE RULE: Set has_person_or_face to true AND score to 0 if ANY person, human figure, silhouette, crowd, pedestrian, musician, or clear/partial human face is visible anywhere in the image."
	if opts.AllowPeople {
		personRule = "PEOPLE ALLOWED: Set has_person_or_face accurately for metadata, but do NOT penalize tasteful atmospheric human figures if they elevate emotional pull and leave negative space for title typography."
	}

	presetRefBlock := ""
	if mode != SearchModeMood && (len(validRefs) > 0 || opts.ThumbnailPreset != nil) {
		var pb strings.Builder
		if len(validRefs) > 0 {
			pb.WriteString("\nPRESET STYLE REFERENCE IMAGES (visually inspect these reference files ONLY to judge similarity of subject matter, lighting, color palette, texture, and composition):\n")
			for _, rp := range validRefs {
				fmt.Fprintf(&pb, "- %s\n", rp)
			}
			pb.WriteString("IMPORTANT: NEVER include reference image files in your rankings JSON—ONLY rank and output entries for the exact candidate_id items listed under Candidates below.\n")
		}
		if opts.ThumbnailPreset != nil {
			pb.WriteString(fmt.Sprintf("CHOSEN CREATIVE DIRECTION PRESET (%s): %s\n", opts.ThumbnailPreset.Label, opts.ThumbnailPreset.Prompt))
		}
		presetRefBlock = pb.String()
	}

	var rubric string
	var moodSection string
	switch mode {
	case SearchModePresetRef:
		rubric = `Score candidates 0-100 for similarity & variative fit to the chosen Thumbnail Creative Direction Preset:
1. Visual Similarity & Variative Fit to Preset Reference Images/Art Direction (45 pts): matches the photographic world, lighting, color grading, texture, and atmosphere of the preset references; strongly penalize off-style jazz/vinyl/cafe clichés unless the reference images actually depict them.
2. Scroll-Stopping Focal Clarity at Mobile Scale (20 pts): reads unmistakably at YouTube Homepage phone width with zero clutter.
3. Preset Layout & Composition Fit (20 pts): framing and clean negative space fit the preset's typography or full-bleed aesthetic naturally.
4. Zero Watermarks / Distracting Text / Compression Artifacts (15 pts).`
	case SearchModeBlend:
		if opts.Mood != nil {
			moodSection = fmt.Sprintf("\nALBUM EMOTIONAL HARMONY (secondary ~30%% cue):\n- Main Mood: %s | Energy: %s | Time of Day: %s | Color Palette: %s",
				opts.Mood.MainMood, opts.Mood.EnergyLevel, opts.Mood.TimeOfDay, opts.Mood.ColorPalette)
		}
		rubric = `Score candidates 0-100 balancing Preset Reference style (~70%) and Album Emotional Harmony (~30%):
1. Preset Reference Visual Alignment (30 pts): matches the reference images' visual world, lighting, texture, and aesthetic without generic clichés.
2. Emotional & Musical Mood Harmony (20 pts): harmonizes with the album's mood, time of day, and color temperature.
3. Scroll-Stopping Focal Clarity at Mobile Scale (20 pts).
4. Layout Breathing Room (15 pts): clean negative space for the preset's typography/composition.
5. Zero Watermarks / Distracting Text / Compression Artifacts (15 pts).`
	default:
		moodSection = formatMoodSearchBlock(opts.Mood)
		rubric = `Score candidates 0-100 on real viewer click-through potential (CTR):
1. Emotional & Musical Truthfulness (35 pts): matches the exact real mood, time of day, energy, and color temperature of the album's audio.
2. Scroll-Stopping Focal Clarity at Mobile Scale (25 pts): reads unmistakably even at tiny YouTube Homepage phone width, zero visual clutter or generic corporate feel.
3. Dynamic Typography Breathing Room (25 pts): clean negative space and balanced lighting contrast so editorial typography looks gallery-grade without ugly dark bars.
4. Zero Watermarks / Distracting Text / Compression Artifacts (15 pts).`
	}

	return fmt.Sprintf(`Inspect ONLY the candidate JPG images inside %s.
Rank them for a high-converting YouTube music compilation thumbnail & static video background for album %q (tracks: %s).%s%s%s
%s
%s
Also suggest a concise high-CTR thumbnail headline (2-4 words) and mood subtitle (3-5 words) for each candidate (NO duration text like "1 Hour Mix").
Candidates (rank ONLY these exact candidate_id values):
%s`, candDir, albumName, strings.Join(titles, ", "), presetRefBlock, moodSection, styleNote, personRule, rubric, list.String())
}

func (s *Sourcer) rankWithAgy(ctx context.Context, albumName string, tracks []model.Track, candDir string, cands []model.ImageCandidate, opts SearchOptions) []model.ImageCandidate {
	if s.cfg == nil || s.cfg.AgyBin == "" || s.agyClient == nil {
		return cands
	}
	validRefs := filterValidReferencePaths(opts.ReferenceImagePaths, 5)
	hasPresetPrompt := opts.ThumbnailPreset != nil && strings.TrimSpace(opts.ThumbnailPreset.Prompt) != ""
	mode := ResolveSearchMode(opts.SearchMode, len(validRefs) > 0, hasPresetPrompt)

	prompt := buildRankPrompt(albumName, tracks, candDir, cands, opts, mode, validRefs)
	addDirs := []string{candDir}
	if mode != SearchModeMood && len(validRefs) > 0 {
		for _, rd := range collectUniqueReferenceDirs(validRefs) {
			addDirs = appendUniqueDir(addDirs, rd)
		}
	}

	var out struct {
		Rankings []struct {
			CandidateID       string  `json:"candidate_id"`
			Score             float64 `json:"score"`
			HasPersonOrFace   bool    `json:"has_person_or_face"`
			Reason            string  `json:"reason"`
			SuggestedHeadline string  `json:"suggested_headline"`
			SuggestedSubtitle string  `json:"suggested_subtitle"`
		} `json:"rankings"`
	}
	if err := s.agyClient.RunJSON(ctx, prompt, "image_rank.schema.json", addDirs, &out); err != nil {
		if s.bus != nil {
			s.bus.Warnf("imagery", "agy vision ranking skipped (%v); using download order", err)
		}
		return cands
	}

	byID := map[string]int{}
	for i, c := range cands {
		byID[c.ID] = i
	}
	rejected := map[int]bool{}
	for _, r := range out.Rankings {
		if idx, ok := byID[r.CandidateID]; ok {
			if !opts.AllowPeople && r.HasPersonOrFace {
				rejected[idx] = true
				continue
			}
			cands[idx].Score = r.Score
			cands[idx].Reason = r.Reason
			cands[idx].SuggestedHeadline = r.SuggestedHeadline
			cands[idx].SuggestedSubtitle = r.SuggestedSubtitle
		}
	}
	if len(rejected) > 0 && s.bus != nil {
		s.bus.Infof("imagery", "Excluded %d artwork candidate(s) containing a person or face.", len(rejected))
	}
	filtered := make([]model.ImageCandidate, 0, len(cands))
	for i, c := range cands {
		if !rejected[i] {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) > 0 {
		cands = filtered
	}
	sort.SliceStable(cands, func(i, j int) bool {
		return cands[i].Score > cands[j].Score
	})
	return cands
}

func refererFor(provider string) string {
	if provider == "pexels" {
		return "https://www.pexels.com/"
	}
	return "https://unsplash.com/"
}

func downloadAndVerifyImage(ctx context.Context, imgURL, referer, dstPath string) (int, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Referer", referer)

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil {
		return 0, 0, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("invalid image format: %w", err)
	}
	if !IsLandscapeCandidate(cfg.Width, cfg.Height) {
		return 0, 0, fmt.Errorf("rejected non-landscape/low-res %dx%d", cfg.Width, cfg.Height)
	}
	if err := os.WriteFile(dstPath, data, 0o644); err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}
