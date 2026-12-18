package youtube

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	ytv3 "google.golang.org/api/youtube/v3"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/imagery"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

var (
	channelIDRe = regexp.MustCompile(`/channel/(UC[A-Za-z0-9_-]+)`)
	handleRe    = regexp.MustCompile(`/@([A-Za-z0-9._-]+)`)
	hashtagRe   = regexp.MustCompile(`#[A-Za-z0-9_]+`)
)

// LearnChannelResult returns the learned channel profile along with the auto-created/updated
// Thumbnail Creative Direction Preset and SEO & Discovery Skill Prompt Preset.
type LearnChannelResult struct {
	Profile         *model.ChannelStyleProfile `json:"profile"`
	ThumbnailPreset model.ThumbnailPreset      `json:"thumbnail_preset"`
	SEOPreset       model.SEOSkillPreset       `json:"seo_preset"`
}

// LearnChannelStyle analyzes the top highest-view videos and returns the ChannelStyleProfile.
func LearnChannelStyle(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	ytClient *Client,
	agyClient *agy.Client,
	channelURL string,
) (*model.ChannelStyleProfile, error) {
	res, err := LearnChannelAndPresets(ctx, cfg, bus, ytClient, agyClient, channelURL)
	if err != nil {
		return nil, err
	}
	return res.Profile, nil
}

// LearnChannelAndPresets analyzes the top 8 performing videos of a YouTube channel (downloading top 5 thumbnails)
// and automatically creates/updates both a Creative Direction Thumbnail Preset (with reference images)
// and an SEO & Discovery Skill Prompt Preset.
func LearnChannelAndPresets(
	ctx context.Context,
	cfg *config.Config,
	bus *logbus.Bus,
	ytClient *Client,
	agyClient *agy.Client,
	channelURL string,
) (*LearnChannelResult, error) {
	channelURL = strings.TrimSpace(channelURL)
	if channelURL == "" {
		return nil, fmt.Errorf("channel URL is required")
	}

	bus.Progress("channel", "learn", 10, "Fetching top-performing videos from "+channelURL+"...")

	chName, topVideos, err := fetchTopVideosViaAPI(ctx, ytClient, channelURL)
	if err != nil || len(topVideos) == 0 {
		if err != nil {
			bus.Warnf("channel", "YouTube API channel lookup fallback to yt-dlp: %v", err)
		}
		var yErr error
		chName, topVideos, yErr = fetchTopVideosViaYtDlp(ctx, cfg, channelURL)
		if yErr != nil || len(topVideos) == 0 {
			return nil, fmt.Errorf("fetch channel videos failed (api=%v, ytdlp=%v)", err, yErr)
		}
	}

	// Sort strictly by view_count descending and keep Top 8 for copy/tag analysis.
	sort.SliceStable(topVideos, func(i, j int) bool {
		return topVideos[i].ViewCount > topVideos[j].ViewCount
	})
	if len(topVideos) > 8 {
		topVideos = topVideos[:8]
	}

	slug := model.Slugify(chName)
	if slug == "project" || slug == "" {
		slug = model.Slugify(channelURL)
	}
	profDir := filepath.Join(cfg.CacheDir, "channel_profiles", slug)
	thumbsDir := filepath.Join(profDir, "thumbs")
	if err := os.MkdirAll(thumbsDir, 0o755); err != nil {
		return nil, err
	}

	// Download thumbnails for Top 5 videos so Gemini inspects crisp visual references without bloat.
	thumbLimit := 5
	if len(topVideos) < thumbLimit {
		thumbLimit = len(topVideos)
	}
	bus.Progress("channel", "learn", 40, fmt.Sprintf("Downloading top %d thumbnails & reference frame...", thumbLimit))
	var localThumbPaths []string
	for i := 0; i < thumbLimit; i++ {
		if topVideos[i].ThumbnailURL == "" && topVideos[i].ID != "" {
			topVideos[i].ThumbnailURL = fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", topVideos[i].ID)
		}
		if topVideos[i].ThumbnailURL != "" {
			dst := filepath.Join(thumbsDir, fmt.Sprintf("top_%d_%s.jpg", i+1, topVideos[i].ID))
			if err := downloadAsset(ctx, topVideos[i].ThumbnailURL, dst); err == nil {
				topVideos[i].LocalThumbPath = dst
				topVideos[i].PreviewThumbURL = fmt.Sprintf("/outputs/_cache/channel_profiles/%s/thumbs/%s", slug, filepath.Base(dst))
				localThumbPaths = append(localThumbPaths, dst)
			}
		}
	}

	// Best-effort single in-video still frame from the #1 top video for visual mood study.
	if len(topVideos) > 0 && topVideos[0].URL != "" && cfg.YtDlpBin != "" && cfg.FFmpegBin != "" {
		frameOut := filepath.Join(thumbsDir, "in_video_frame.jpg")
		extractMidVideoFrame(ctx, cfg, topVideos[0].URL, frameOut)
	}

	prof := &model.ChannelStyleProfile{
		ID:          slug,
		ChannelName: chName,
		ChannelURL:  channelURL,
		AnalyzedAt:  time.Now().UTC(),
		TopVideos:   topVideos,
		ThumbnailLayout: model.ThumbnailLayout{
			Position:  "bottom_left",
			AccentHex: "#F5C766",
		},
	}

	bus.Progress("channel", "learn", 70, fmt.Sprintf("Studying Top %d titles, tags, thumbnails & discovery signals via Gemini...", len(topVideos)))
	synth, err := synthesizeChannelStyle(ctx, cfg, agyClient, thumbsDir, prof)
	if err != nil {
		bus.Warnf("channel", "agy channel style synthesis fallback: %v", err)
		populateFallbackProfile(prof)
		synth = &channelSynthExtras{
			ThumbnailCreativePrompt: fmt.Sprintf(`[CANVAS & PHOTO TREATMENT]
- Focal Subject: Frame around the centerpiece scene inspired by %s without covering focal subjects
- Lighting & Shading: Balanced atmospheric contrast scrim behind text only + subtle 35mm film grain
- Color Palette: High-contrast warm ivory ink with subtle accent hex sampled from photo highlights

[TEXT LAYERS]
1. MAIN HEADLINE
   - Text: "{{HEADLINE}}"
   - Position: Quietest natural negative space (top-left or centered upper zone)
   - Font: Cormorant Garamond, 96px, regular, clean tracking
   - Color: #F7F3EA, 100%%
   - Effects: Soft ambient shadow 0 4px 14px rgba(0,0,0,0.55)

2. SUBTITLE
   - Text: "{{SUBTITLE}}"
   - Position: Directly beneath Main Headline
   - Font: Inter, 18px, light, +0.14em
   - Color: #F7F3EA, 85%%
   - Effects: Subtle shadow 0 2px 6px rgba(0,0,0,0.5)

[RULES]
- Zero heavy dark bottom bars and zero duration pills ("1 HOUR", "60 MIN") unless explicitly listed.`, prof.ChannelName),
			SEOSkillPrompt:          fmt.Sprintf("Write high-CTR YouTube titles, atmospheric descriptions, and Browse/Suggested discovery tags modeled on %s's best-performing uploads without referencing their channel name.", prof.ChannelName),
			TagStrategy:             "Combine broad homepage browse genres, specific listening activities (study/work/relax), and focused mood/instrument clusters within YouTube's 500-char tag limit.",
		}
	}

	profPath := filepath.Join(cfg.CacheDir, "channel_profiles", slug+".json")
	b, _ := json.MarshalIndent(prof, "", "  ")
	if err := os.WriteFile(profPath, b, 0o644); err != nil {
		return nil, err
	}

	// Auto-create / update Thumbnail Creative Direction Preset (with downloaded reference images copied to preset_refs/).
	thumbPreset, tpErr := imagery.UpsertChannelThumbnailPreset(cfg.CacheDir, prof.ChannelName, channelURL, synth.ThumbnailCreativePrompt, localThumbPaths)
	if tpErr != nil {
		bus.Warnf("channel", "save channel thumbnail preset warning: %v", tpErr)
	}

	// Collect top hashtags from analyzed videos as default seed hashtags.
	var seedHashtags []string
	seenH := map[string]bool{}
	for _, v := range topVideos {
		for _, h := range v.Hashtags {
			hl := strings.ToLower(strings.TrimSpace(h))
			if hl != "" && !seenH[hl] {
				seenH[hl] = true
				seedHashtags = append(seedHashtags, strings.TrimSpace(h))
				if len(seedHashtags) >= 3 {
					break
				}
			}
		}
		if len(seedHashtags) >= 3 {
			break
		}
	}

	// Auto-create / update SEO & Discovery Skill Prompt Preset.
	seoID := "ch_" + strings.ReplaceAll(slug, "-", "_")
	_, seoPreset, spErr := SaveSEOSkillPreset(cfg.CacheDir, model.SEOSkillPreset{
		ID:               seoID,
		Label:            prof.ChannelName + " (SEO & Discovery)",
		ChannelURL:       channelURL,
		Prompt:           synth.SEOSkillPrompt,
		TitleFormulas:    prof.TitlePatterns,
		DescriptionRules: prof.DescriptionStructure,
		TagStrategy:      synth.TagStrategy,
		SeedTags:         prof.CommonTags,
		Hashtags:         seedHashtags,
	})
	if spErr != nil {
		bus.Warnf("channel", "save channel SEO preset warning: %v", spErr)
	}

	bus.Progress("channel", "learn", 100, fmt.Sprintf("Created Thumbnail & SEO presets for %q (%d top videos analyzed)", prof.ChannelName, len(prof.TopVideos)))
	return &LearnChannelResult{
		Profile:         prof,
		ThumbnailPreset: thumbPreset,
		SEOPreset:       seoPreset,
	}, nil
}

// ListChannelProfiles returns all saved learned channel style profiles.
func ListChannelProfiles(cfg *config.Config) []*model.ChannelStyleProfile {
	dir := filepath.Join(cfg.CacheDir, "channel_profiles")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []*model.ChannelStyleProfile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var p model.ChannelStyleProfile
		if json.Unmarshal(b, &p) == nil && p.ID != "" {
			out = append(out, &p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].AnalyzedAt.After(out[j].AnalyzedAt)
	})
	return out
}

// LoadChannelProfile loads one learned profile by ID, returning nil if absent.
func LoadChannelProfile(cfg *config.Config, id string) *model.ChannelStyleProfile {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	p := filepath.Join(cfg.CacheDir, "channel_profiles", filepath.Base(id)+".json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var out model.ChannelStyleProfile
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return &out
}

// ResolveChannelProfileForSEOPreset locates the saved ChannelStyleProfile associated with an SEO preset,
// matching either a "ch_<slug>" preset ID or the preset's ChannelURL.
func ResolveChannelProfileForSEOPreset(cfg *config.Config, preset *model.SEOSkillPreset) *model.ChannelStyleProfile {
	if cfg == nil || preset == nil {
		return nil
	}
	if strings.HasPrefix(preset.ID, "ch_") {
		slug := strings.ReplaceAll(strings.TrimPrefix(preset.ID, "ch_"), "_", "-")
		if prof := LoadChannelProfile(cfg, slug); prof != nil {
			return prof
		}
	}
	targetURL := strings.TrimRight(strings.TrimSpace(preset.ChannelURL), "/")
	if targetURL != "" {
		for _, prof := range ListChannelProfiles(cfg) {
			if strings.EqualFold(strings.TrimRight(strings.TrimSpace(prof.ChannelURL), "/"), targetURL) {
				return prof
			}
		}
	}
	return nil
}

func fetchTopVideosViaAPI(ctx context.Context, ytClient *Client, channelURL string) (string, []model.TopChannelVideo, error) {
	if ytClient == nil {
		return "", nil, fmt.Errorf("youtube client unavailable")
	}
	svc, err := ytClient.service(ctx)
	if err != nil {
		return "", nil, err
	}

	var ch *ytv3.Channel
	if m := channelIDRe.FindStringSubmatch(channelURL); len(m) == 2 {
		resp, err := svc.Channels.List([]string{"snippet", "contentDetails"}).Id(m[1]).Do()
		if err == nil && len(resp.Items) > 0 {
			ch = resp.Items[0]
		}
	} else if m := handleRe.FindStringSubmatch(channelURL); len(m) == 2 {
		resp, err := svc.Channels.List([]string{"snippet", "contentDetails"}).ForHandle("@" + m[1]).Do()
		if err == nil && len(resp.Items) > 0 {
			ch = resp.Items[0]
		}
	}
	if ch == nil {
		sResp, err := svc.Search.List([]string{"snippet"}).Q(channelURL).Type("channel").MaxResults(1).Do()
		if err != nil || len(sResp.Items) == 0 || sResp.Items[0].Id == nil {
			return "", nil, fmt.Errorf("could not resolve channel via YouTube API")
		}
		resp, err := svc.Channels.List([]string{"snippet", "contentDetails"}).Id(sResp.Items[0].Id.ChannelId).Do()
		if err != nil || len(resp.Items) == 0 {
			return "", nil, fmt.Errorf("channel details missing")
		}
		ch = resp.Items[0]
	}

	chName := "YouTube Channel"
	if ch.Snippet != nil && ch.Snippet.Title != "" {
		chName = ch.Snippet.Title
	}
	uploadsID := ""
	if ch.ContentDetails != nil && ch.ContentDetails.RelatedPlaylists != nil {
		uploadsID = ch.ContentDetails.RelatedPlaylists.Uploads
	}
	if uploadsID == "" {
		return chName, nil, fmt.Errorf("uploads playlist unavailable")
	}

	var vidIDs []string
	piResp, err := svc.PlaylistItems.List([]string{"contentDetails"}).PlaylistId(uploadsID).MaxResults(30).Do()
	if err != nil {
		return chName, nil, err
	}
	for _, it := range piResp.Items {
		if it.ContentDetails != nil && it.ContentDetails.VideoId != "" {
			vidIDs = append(vidIDs, it.ContentDetails.VideoId)
		}
	}
	if len(vidIDs) == 0 {
		return chName, nil, fmt.Errorf("no uploads found")
	}

	vResp, err := svc.Videos.List([]string{"snippet", "statistics"}).Id(strings.Join(vidIDs, ",")).Do()
	if err != nil {
		return chName, nil, err
	}
	var out []model.TopChannelVideo
	for _, v := range vResp.Items {
		if v.Snippet == nil {
			continue
		}
		var views uint64
		if v.Statistics != nil {
			views = v.Statistics.ViewCount
		}
		thumbURL := ""
		if v.Snippet.Thumbnails != nil {
			switch {
			case v.Snippet.Thumbnails.Maxres != nil:
				thumbURL = v.Snippet.Thumbnails.Maxres.Url
			case v.Snippet.Thumbnails.High != nil:
				thumbURL = v.Snippet.Thumbnails.High.Url
			case v.Snippet.Thumbnails.Medium != nil:
				thumbURL = v.Snippet.Thumbnails.Medium.Url
			}
		}
		descEx := clampRunes(v.Snippet.Description, 400)
		hashtags := hashtagRe.FindAllString(v.Snippet.Description, 10)
		out = append(out, model.TopChannelVideo{
			ID:                 v.Id,
			Title:              v.Snippet.Title,
			ViewCount:          views,
			URL:                "https://www.youtube.com/watch?v=" + v.Id,
			ThumbnailURL:       thumbURL,
			DescriptionExcerpt: descEx,
			Tags:               v.Snippet.Tags,
			Hashtags:           hashtags,
		})
	}
	return chName, out, nil
}

func fetchTopVideosViaYtDlp(ctx context.Context, cfg *config.Config, channelURL string) (string, []model.TopChannelVideo, error) {
	if cfg.YtDlpBin == "" {
		return "", nil, fmt.Errorf("yt-dlp not found")
	}
	target := strings.TrimRight(channelURL, "/")
	if !strings.HasSuffix(target, "/videos") && !strings.Contains(target, "playlist") {
		target += "/videos"
	}
	cmd := exec.CommandContext(ctx, cfg.YtDlpBin, "--flat-playlist", "--dump-single-json", "--playlist-end", "25", "--no-warnings", target)
	out, err := cmd.Output()
	if err != nil {
		return "", nil, err
	}
	var pl struct {
		Title   string `json:"title"`
		Channel string `json:"channel"`
		Entries []struct {
			ID         string  `json:"id"`
			Title      string  `json:"title"`
			ViewCount  uint64  `json:"view_count"`
			Duration   float64 `json:"duration"`
			Thumbnails []struct {
				URL string `json:"url"`
			} `json:"thumbnails"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(out, &pl); err != nil {
		return "", nil, err
	}
	chName := pl.Channel
	if chName == "" {
		chName = strings.TrimSuffix(pl.Title, " - Videos")
	}
	if chName == "" {
		chName = "Learned Channel"
	}

	// Sort entries by view count, take top 8, and fetch full metadata (description/tags) for those 8.
	sort.SliceStable(pl.Entries, func(i, j int) bool {
		return pl.Entries[i].ViewCount > pl.Entries[j].ViewCount
	})
	limit := 8
	if len(pl.Entries) < limit {
		limit = len(pl.Entries)
	}

	var videos []model.TopChannelVideo
	for _, e := range pl.Entries[:limit] {
		if e.ID == "" {
			continue
		}
		vURL := "https://www.youtube.com/watch?v=" + e.ID
		thumb := ""
		if len(e.Thumbnails) > 0 {
			thumb = e.Thumbnails[len(e.Thumbnails)-1].URL
		}
		tv := model.TopChannelVideo{
			ID:           e.ID,
			Title:        e.Title,
			ViewCount:    e.ViewCount,
			URL:          vURL,
			ThumbnailURL: thumb,
		}
		if detailOut, dErr := exec.CommandContext(ctx, cfg.YtDlpBin, "--dump-single-json", "--skip-download", "--no-warnings", vURL).Output(); dErr == nil {
			var det struct {
				Title       string   `json:"title"`
				Description string   `json:"description"`
				Tags        []string `json:"tags"`
				ViewCount   uint64   `json:"view_count"`
				Thumbnail   string   `json:"thumbnail"`
			}
			if json.Unmarshal(detailOut, &det) == nil {
				if det.Title != "" {
					tv.Title = det.Title
				}
				if det.ViewCount > 0 {
					tv.ViewCount = det.ViewCount
				}
				if det.Thumbnail != "" {
					tv.ThumbnailURL = det.Thumbnail
				}
				tv.DescriptionExcerpt = clampRunes(det.Description, 400)
				tv.Tags = det.Tags
				tv.Hashtags = hashtagRe.FindAllString(det.Description, 10)
			}
		}
		videos = append(videos, tv)
	}
	return chName, videos, nil
}

type channelSynthExtras struct {
	ThumbnailCreativePrompt string
	SEOSkillPrompt          string
	TagStrategy             string
}

func synthesizeChannelStyle(ctx context.Context, cfg *config.Config, agyClient *agy.Client, thumbsDir string, prof *model.ChannelStyleProfile) (*channelSynthExtras, error) {
	if cfg.AgyBin == "" || agyClient == nil {
		return nil, fmt.Errorf("agy unavailable")
	}
	var sb strings.Builder
	for i, v := range prof.TopVideos {
		thumbName := "none"
		if v.LocalThumbPath != "" {
			thumbName = filepath.Base(v.LocalThumbPath)
		}
		fmt.Fprintf(&sb, "%d. %q (views=%d, thumb=%s)\n   Description: %s\n   Tags: %s\n   Hashtags: %s\n",
			i+1, v.Title, v.ViewCount, thumbName,
			v.DescriptionExcerpt, strings.Join(limitSlice(v.Tags, 15), ", "), strings.Join(v.Hashtags, " "))
	}

	prompt := fmt.Sprintf(`Study the top %d highest-performing videos from YouTube channel %q AND carefully inspect the downloaded thumbnails/reference frame inside %s.

Top Performing Videos:
%s

Extract an actionable style & discovery playbook for our original music compilation channel (never copy another channel's brand name):
- channel_name: clean display name of the studied channel.
- title_patterns: capture the channel's creative voice, emotional subtext, casing, punctuation, and length range (treat example titles strictly as style inspiration, never fill-in-the-blank templates).
- description_structure: capture the channel's natural human tone, brevity/length, and paragraph rhythm while explicitly avoiding keyword stuffing, tag dumps, promotional link walls, emails, or "not AI" disclaimers.
- common_tags: top 15-20 reusable niche search & Browse/Suggested discovery tags (strictly no personal channel names, total <= 500 chars).
- hashtag_style: guidance on the 3 hashtags typically used.
- thumbnail_layout: examine the downloaded thumbnails carefully and pick closest layout position ("bottom_left", "center", "top_left", or "clean_minimal"), primary accent hex color (e.g. "#F5C766"), and typography/scrim/mood notes.
- thumbnail_creative_prompt: write a structured, readable blueprint matching this exact 3-section format so the user can easily see and edit what text goes where and in what style:
  [CANVAS & PHOTO TREATMENT]
  - Focal Subject: ...
  - Lighting & Shading: ...
  - Color Palette: ...
  [TEXT LAYERS]
  1. MAIN HEADLINE
     - Text: "{{HEADLINE}}"
     - Position: exact 1280x720 placement & alignment observed in the channel's top thumbnails
     - Font: exact font family, size in px, weight, casing, tracking
     - Color: exact hex color & opacity (e.g. #F5F0E6, 100%%)
     - Effects: concise shadow, glow, scrim, or None
  2. SUBTITLE / CORNER LABEL (add any secondary elements actually used)
     - Text: "..."
     - Position: ...
     - Font: ...
     - Color: ...
     - Effects: ...
  [RULES]
  - Do NOT mandate duration badges ("1 HOUR", "60 MIN") unless genuinely central to the look; avoid heavy black bars.
- seo_skill_prompt: write a reusable copywriting & YouTube discovery skill prompt (3-5 actionable rules) that teaches an LLM to write creative, non-repetitive title variations and clear, natural human-written descriptive sentences (zero AI clichés, keyword stuffing, or tag dumps) modeled on what made these top videos break out on the YouTube Homepage (Browse) and Suggested Videos sidebar.
- tag_strategy: explain the exact 3-tier tag clustering strategy (broad Browse anchors + adjacent Suggested Video bridges + specific mood/activity long-tails) that fits this niche.
- in_video_image_style: describe the dominant photography/visual aesthetic inside the videos/thumbnails (lighting, color grading, subject matter, framing) so we can source matching stock photography.
- recommended_image_queries: 3-6 concise 2-4 word landscape stock photo search queries matching that visual aesthetic.`,
		len(prof.TopVideos),
		prof.ChannelName,
		thumbsDir,
		sb.String(),
	)

	var out struct {
		ChannelName             string                `json:"channel_name"`
		TitlePatterns           string                `json:"title_patterns"`
		DescriptionStructure    string                `json:"description_structure"`
		CommonTags              []string              `json:"common_tags"`
		HashtagStyle            string                `json:"hashtag_style"`
		ThumbnailLayout         model.ThumbnailLayout `json:"thumbnail_layout"`
		ThumbnailCreativePrompt string                `json:"thumbnail_creative_prompt"`
		SEOSkillPrompt          string                `json:"seo_skill_prompt"`
		TagStrategy             string                `json:"tag_strategy"`
		InVideoImageStyle       string                `json:"in_video_image_style"`
		RecommendedImageQueries []string              `json:"recommended_image_queries"`
	}
	if err := agyClient.RunJSON(ctx, prompt, "channel_style.schema.json", []string{thumbsDir}, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.ChannelName) != "" {
		prof.ChannelName = strings.TrimSpace(out.ChannelName)
	}
	prof.TitlePatterns = out.TitlePatterns
	prof.DescriptionStructure = out.DescriptionStructure
	prof.CommonTags = ClampYouTubeTags(out.CommonTags)
	prof.HashtagStyle = out.HashtagStyle
	prof.ThumbnailLayout = out.ThumbnailLayout
	prof.InVideoImageStyle = out.InVideoImageStyle
	prof.RecommendedImageQueries = out.RecommendedImageQueries
	return &channelSynthExtras{
		ThumbnailCreativePrompt: strings.TrimSpace(out.ThumbnailCreativePrompt),
		SEOSkillPrompt:          strings.TrimSpace(out.SEOSkillPrompt),
		TagStrategy:             strings.TrimSpace(out.TagStrategy),
	}, nil
}

func populateFallbackProfile(prof *model.ChannelStyleProfile) {
	prof.TitlePatterns = "Evocative mood, human scene, or listening focus in the channel's natural casing and length (inspiration only, never rigid templates)"
	prof.DescriptionStructure = "Clear, human-written opening sentences without keyword stuffing or tag dumps -> tracklist chapters -> artwork credit + 3 niche hashtags"
	prof.HashtagStyle = "3 focused genre/mood hashtags"
	prof.InVideoImageStyle = "Moody warm-lit architectural or late-night scenic photography with dark negative space"
	prof.RecommendedImageQueries = []string{"moody night lounge", "warm lamp cafe night", "vintage vinyl studio"}
	seenTag := map[string]bool{}
	for _, v := range prof.TopVideos {
		for _, t := range v.Tags {
			tl := strings.ToLower(strings.TrimSpace(t))
			if tl != "" && !seenTag[tl] {
				seenTag[tl] = true
				prof.CommonTags = append(prof.CommonTags, strings.TrimSpace(t))
				if len(prof.CommonTags) >= 15 {
					return
				}
			}
		}
	}
}

func downloadAsset(ctx context.Context, rawURL, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

func extractMidVideoFrame(ctx context.Context, cfg *config.Config, videoURL, dstPath string) {
	tCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	out, err := exec.CommandContext(tCtx, cfg.YtDlpBin, "-g", "-f", "best[height<=720]", "--no-warnings", videoURL).Output()
	if err != nil {
		return
	}
	lines := strings.Fields(strings.TrimSpace(string(out)))
	if len(lines) == 0 {
		return
	}
	_ = exec.CommandContext(tCtx, cfg.FFmpegBin, "-y", "-ss", "00:02:00", "-i", lines[0], "-frames:v", "1", "-q:v", "2", dstPath).Run()
}
