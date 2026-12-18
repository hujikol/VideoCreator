package youtube

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	ytv3 "google.golang.org/api/youtube/v3"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

// Client wraps YouTube Data API v3 OAuth2 authentication, research, catalog sync, and upload.
type Client struct {
	cfg *config.Config
	bus *logbus.Bus
}

// ChannelCatalog holds the user's channel videos and playlists.
type ChannelCatalog struct {
	SyncedAt  time.Time             `json:"synced_at"`
	Videos    []model.ChannelVideo  `json:"videos"`
	Playlists []PlaylistSummary     `json:"playlists"`
}

// PlaylistSummary describes one YouTube playlist on the user's channel.
type PlaylistSummary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	PrivacyStatus string `json:"privacy_status,omitempty"`
	ItemCount     int64  `json:"item_count,omitempty"`
}

// NewClient creates a YouTube Data API v3 client.
func NewClient(cfg *config.Config, bus *logbus.Bus) *Client {
	return &Client{cfg: cfg, bus: bus}
}

func (c *Client) oauthConfig() (*oauth2.Config, error) {
	secretsPath := filepath.Join(c.cfg.SecretsDir, "client_secrets.json")
	b, err := os.ReadFile(secretsPath)
	if err != nil {
		return nil, fmt.Errorf("missing %s: %w", secretsPath, err)
	}
	oc, err := google.ConfigFromJSON(b, ytv3.YoutubeUploadScope, ytv3.YoutubeForceSslScope, ytv3.YoutubeReadonlyScope)
	if err != nil {
		return nil, fmt.Errorf("parse client_secrets.json: %w", err)
	}
	oc.RedirectURL = fmt.Sprintf("http://127.0.0.1:%s/api/auth/youtube/callback", c.cfg.Port)
	return oc, nil
}

// AuthURL returns the Google OAuth consent URL for YouTube Data API v3.
func (c *Client) AuthURL(state string) (string, error) {
	oc, err := c.oauthConfig()
	if err != nil {
		return "", err
	}
	return oc.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce), nil
}

// ExchangeCode swaps an OAuth callback code for a persistent youtube_token.json.
func (c *Client) ExchangeCode(ctx context.Context, code string) error {
	oc, err := c.oauthConfig()
	if err != nil {
		return err
	}
	tok, err := oc.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("oauth exchange: %w", err)
	}
	return c.saveToken(tok)
}

func (c *Client) tokenPath() string {
	return filepath.Join(c.cfg.SecretsDir, "youtube_token.json")
}

func (c *Client) saveToken(tok *oauth2.Token) error {
	if err := os.MkdirAll(c.cfg.SecretsDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.tokenPath(), b, 0o600)
}

func isInvalidGrantErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "invalid_grant") || strings.Contains(lower, "token has been expired or revoked")
}

func (c *Client) handleAuthError(err error) error {
	if !isInvalidGrantErr(err) {
		return err
	}
	_ = os.Remove(c.tokenPath())
	if c.bus != nil {
		c.bus.Warnf("youtube", "YouTube OAuth token expired or revoked; cleared stale youtube_token.json. Reconnect at /api/auth/youtube/start")
	}
	return fmt.Errorf("YouTube OAuth token expired or revoked — reconnect at /api/auth/youtube/start and retry Publish Only: %w", err)
}

func (c *Client) service(ctx context.Context) (*ytv3.Service, error) {
	oc, err := c.oauthConfig()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(c.tokenPath())
	if err != nil {
		return nil, fmt.Errorf("YouTube not authenticated yet (click Connect YouTube API): %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(b, &tok); err != nil {
		return nil, err
	}
	ts := oc.TokenSource(ctx, &tok)
	fresh, err := ts.Token()
	if err != nil {
		if isInvalidGrantErr(err) {
			return nil, c.handleAuthError(err)
		}
		return nil, fmt.Errorf("youtube oauth token refresh: %w", err)
	}
	if fresh.RefreshToken == "" && tok.RefreshToken != "" {
		fresh.RefreshToken = tok.RefreshToken
	}
	if fresh.AccessToken != tok.AccessToken || !fresh.Expiry.Equal(tok.Expiry) {
		_ = c.saveToken(fresh)
	}
	svc, err := ytv3.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, err
	}
	return svc, nil
}

// ResearchNicheKeywords fetches top competing music mix titles/tags (24h cached).
func (c *Client) ResearchNicheKeywords(ctx context.Context, query string) ([]string, error) {
	slug := model.Slugify(query)
	cachePath := filepath.Join(c.cfg.CacheDir, "niche_"+slug+".json")
	if b, err := os.ReadFile(cachePath); err == nil {
		var cached struct {
			CachedAt time.Time `json:"cached_at"`
			Keywords []string  `json:"keywords"`
		}
		if json.Unmarshal(b, &cached) == nil && time.Since(cached.CachedAt) < 24*time.Hour {
			return cached.Keywords, nil
		}
	}

	svc, err := c.service(ctx)
	if err != nil {
		return nil, err
	}

	sResp, err := svc.Search.List([]string{"snippet"}).Q(query).Type("video").Order("viewCount").MaxResults(12).Do()
	if err != nil {
		if isInvalidGrantErr(err) {
			return nil, c.handleAuthError(err)
		}
		return nil, fmt.Errorf("youtube search.list: %w", err)
	}
	var ids []string
	var keywords []string
	for _, it := range sResp.Items {
		if it.Id != nil && it.Id.VideoId != "" {
			ids = append(ids, it.Id.VideoId)
		}
		if it.Snippet != nil && it.Snippet.Title != "" {
			keywords = append(keywords, it.Snippet.Title)
		}
	}
	if len(ids) > 0 {
		vResp, err := svc.Videos.List([]string{"snippet"}).Id(strings.Join(ids, ",")).Do()
		if err == nil {
			for _, v := range vResp.Items {
				if v.Snippet != nil {
					for _, t := range v.Snippet.Tags {
						keywords = append(keywords, t)
					}
				}
			}
		}
	}

	payload, _ := json.MarshalIndent(map[string]any{
		"cached_at": time.Now().UTC(),
		"keywords":  keywords,
	}, "", "  ")
	_ = os.WriteFile(cachePath, payload, 0o644)
	return keywords, nil
}

// SyncChannelCatalog fetches the user's recent videos and playlists (6h cached).
func (c *Client) SyncChannelCatalog(ctx context.Context) (*ChannelCatalog, error) {
	return c.syncChannelCatalog(ctx, 6*time.Hour)
}

// SyncChannelPlaylists fetches the user's channel playlists (and recent videos), bypassing cache when forceRefresh is true.
func (c *Client) SyncChannelPlaylists(ctx context.Context, forceRefresh bool) (*ChannelCatalog, error) {
	if forceRefresh {
		return c.syncChannelCatalog(ctx, 0)
	}
	return c.syncChannelCatalog(ctx, 15*time.Minute)
}

// SyncChannelSchedule fetches the user's recent videos (including scheduled publishAt and privacyStatus) with a short 5m cache unless forceRefresh is set.
func (c *Client) SyncChannelSchedule(ctx context.Context, forceRefresh bool) (*ChannelCatalog, error) {
	if forceRefresh {
		return c.syncChannelCatalog(ctx, 0)
	}
	return c.syncChannelCatalog(ctx, 5*time.Minute)
}

// CachedChannelCatalog reads channel_catalog.json without making network calls.
func (c *Client) CachedChannelCatalog() *ChannelCatalog {
	if c == nil || c.cfg == nil || c.cfg.CacheDir == "" {
		return nil
	}
	cachePath := filepath.Join(c.cfg.CacheDir, "channel_catalog.json")
	b, err := os.ReadFile(cachePath)
	if err != nil {
		return nil
	}
	var cached ChannelCatalog
	if json.Unmarshal(b, &cached) != nil {
		return nil
	}
	return &cached
}

func (c *Client) syncChannelCatalog(ctx context.Context, maxAge time.Duration) (*ChannelCatalog, error) {
	cachePath := filepath.Join(c.cfg.CacheDir, "channel_catalog.json")
	if maxAge > 0 {
		if b, err := os.ReadFile(cachePath); err == nil {
			var cached ChannelCatalog
			if json.Unmarshal(b, &cached) == nil && time.Since(cached.SyncedAt) < maxAge && cached.Playlists != nil {
				hasScheduleMetadata := len(cached.Videos) == 0
				for _, v := range cached.Videos {
					if v.PrivacyStatus != "" || v.PublishedAt != "" || v.PublishAt != "" {
						hasScheduleMetadata = true
						break
					}
				}
				if hasScheduleMetadata {
					return &cached, nil
				}
			}
		}
	}

	svc, err := c.service(ctx)
	if err != nil {
		return nil, err
	}

	chResp, err := svc.Channels.List([]string{"contentDetails"}).Mine(true).Do()
	if err != nil {
		if isInvalidGrantErr(err) {
			return nil, c.handleAuthError(err)
		}
		return nil, fmt.Errorf("youtube channels.list: %w", err)
	}
	cat := &ChannelCatalog{
		SyncedAt:  time.Now().UTC(),
		Videos:    []model.ChannelVideo{},
		Playlists: []PlaylistSummary{},
	}

	channelID := ""
	if len(chResp.Items) > 0 {
		channelID = chResp.Items[0].Id
	}

	if len(chResp.Items) > 0 && chResp.Items[0].ContentDetails != nil && chResp.Items[0].ContentDetails.RelatedPlaylists != nil {
		uploadsID := chResp.Items[0].ContentDetails.RelatedPlaylists.Uploads
		if uploadsID != "" {
			piResp, err := svc.PlaylistItems.List([]string{"snippet"}).PlaylistId(uploadsID).MaxResults(50).Do()
			if err == nil {
				var videoIDs []string
				itemPubAt := map[string]string{}
				for _, item := range piResp.Items {
					if item.Snippet == nil || item.Snippet.ResourceId == nil {
						continue
					}
					vid := item.Snippet.ResourceId.VideoId
					if vid == "" {
						continue
					}
					videoIDs = append(videoIDs, vid)
					if item.Snippet.PublishedAt != "" {
						itemPubAt[vid] = item.Snippet.PublishedAt
					}
					thumb := ""
					if item.Snippet.Thumbnails != nil {
						if item.Snippet.Thumbnails.Medium != nil {
							thumb = item.Snippet.Thumbnails.Medium.Url
						} else if item.Snippet.Thumbnails.Default != nil {
							thumb = item.Snippet.Thumbnails.Default.Url
						}
					}
					cat.Videos = append(cat.Videos, model.ChannelVideo{
						ID:           vid,
						Title:        item.Snippet.Title,
						Description:  item.Snippet.Description,
						URL:          "https://www.youtube.com/watch?v=" + vid,
						PublishedAt:  normalizeRFC3339UTC(item.Snippet.PublishedAt),
						ThumbnailURL: thumb,
					})
				}

				if len(videoIDs) > 0 {
					vResp, vErr := svc.Videos.List([]string{"snippet", "status"}).Id(strings.Join(videoIDs, ",")).Do()
					if vErr == nil {
						byID := make(map[string]*ytv3.Video, len(vResp.Items))
						for _, v := range vResp.Items {
							byID[v.Id] = v
						}
						for i := range cat.Videos {
							v := byID[cat.Videos[i].ID]
							if v == nil {
								continue
							}
							if v.Status != nil {
								cat.Videos[i].PrivacyStatus = v.Status.PrivacyStatus
								if v.Status.PublishAt != "" {
									cat.Videos[i].PublishAt = normalizeRFC3339UTC(v.Status.PublishAt)
								}
							}
							if v.Snippet != nil {
								if v.Snippet.PublishedAt != "" {
									cat.Videos[i].PublishedAt = normalizeRFC3339UTC(v.Snippet.PublishedAt)
								} else if fallback := itemPubAt[cat.Videos[i].ID]; fallback != "" {
									cat.Videos[i].PublishedAt = normalizeRFC3339UTC(fallback)
								}
								if v.Snippet.Thumbnails != nil {
									if v.Snippet.Thumbnails.Medium != nil && v.Snippet.Thumbnails.Medium.Url != "" {
										cat.Videos[i].ThumbnailURL = v.Snippet.Thumbnails.Medium.Url
									} else if v.Snippet.Thumbnails.Default != nil && v.Snippet.Thumbnails.Default.Url != "" {
										cat.Videos[i].ThumbnailURL = v.Snippet.Thumbnails.Default.Url
									}
								}
							}
						}
					}
				}
			}
		}
	}

	pls, plErr := c.fetchChannelPlaylists(ctx, svc, channelID)
	if plErr != nil {
		if isInvalidGrantErr(plErr) {
			return nil, plErr
		}
		if c.bus != nil {
			c.bus.Warnf("youtube", "Playlist sync failed: %v", plErr)
		}
		if maxAge == 0 {
			return nil, plErr
		}
	} else {
		cat.Playlists = pls
		if c.bus != nil {
			c.bus.Infof("youtube", "Synced %d YouTube playlist(s) and %d channel video(s)", len(cat.Playlists), len(cat.Videos))
		}
	}

	b, _ := json.MarshalIndent(cat, "", "  ")
	_ = os.WriteFile(cachePath, b, 0o644)
	return cat, nil
}

func (c *Client) fetchChannelPlaylists(ctx context.Context, svc *ytv3.Service, channelID string) ([]PlaylistSummary, error) {
	out := []PlaylistSummary{}
	seen := map[string]bool{}

	appendItems := func(items []*ytv3.Playlist) {
		for _, pl := range items {
			if pl == nil || pl.Id == "" || seen[pl.Id] {
				continue
			}
			title := ""
			if pl.Snippet != nil {
				title = pl.Snippet.Title
			}
			if title == "" {
				continue
			}
			privacy := ""
			if pl.Status != nil {
				privacy = pl.Status.PrivacyStatus
			}
			var count int64
			if pl.ContentDetails != nil {
				count = pl.ContentDetails.ItemCount
			}
			seen[pl.Id] = true
			out = append(out, PlaylistSummary{
				ID:            pl.Id,
				Title:         title,
				PrivacyStatus: privacy,
				ItemCount:     count,
			})
		}
	}

	pageToken := ""
	for page := 0; page < 5; page++ {
		call := svc.Playlists.List([]string{"snippet", "status", "contentDetails"}).
			Mine(true).
			MaxResults(50).
			Context(ctx)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		plResp, err := call.Do()
		if err != nil {
			if isInvalidGrantErr(err) {
				return nil, c.handleAuthError(err)
			}
			return nil, fmt.Errorf("youtube playlists.list: %w", err)
		}
		appendItems(plResp.Items)
		if plResp.NextPageToken == "" {
			break
		}
		pageToken = plResp.NextPageToken
	}

	if len(out) == 0 && channelID != "" {
		pageToken = ""
		for page := 0; page < 5; page++ {
			call := svc.Playlists.List([]string{"snippet", "status", "contentDetails"}).
				ChannelId(channelID).
				MaxResults(50).
				Context(ctx)
			if pageToken != "" {
				call = call.PageToken(pageToken)
			}
			plResp, err := call.Do()
			if err != nil {
				break
			}
			appendItems(plResp.Items)
			if plResp.NextPageToken == "" {
				break
			}
			pageToken = plResp.NextPageToken
		}
	}

	return out, nil
}

func normalizeRFC3339UTC(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}

// ResolveVideoLanguage returns the normalized ISO language code for a YouTube upload (default "en" / Inggris).
func ResolveVideoLanguage(pub model.PublishConfig) string {
	lang := strings.ToLower(strings.TrimSpace(pub.VideoLanguage))
	if lang == "" {
		return "en"
	}
	if lang == "none" {
		return ""
	}
	return lang
}

// ResolvePaidPromotion returns whether the video includes paid promotion (default false: "Tidak, video saya tidak menyertakan promosi berbayar").
func ResolvePaidPromotion(pub model.PublishConfig) bool {
	if pub.PaidPromotion == nil {
		return false
	}
	return *pub.PaidPromotion
}

// ResolveCommentModeration returns normalized comment moderation level (default "standard" / Standar).
func ResolveCommentModeration(pub model.PublishConfig) string {
	switch strings.ToLower(strings.TrimSpace(pub.CommentModeration)) {
	case "none", "strict", "hold_all":
		return strings.ToLower(strings.TrimSpace(pub.CommentModeration))
	default:
		return "standard"
	}
}

func buildUploadVideoPayload(
	title, desc, privacy, publishAt string,
	tags []string,
	pub model.PublishConfig,
) *ytv3.Video {
	lang := ResolveVideoLanguage(pub)
	snippet := &ytv3.VideoSnippet{
		Title:       title,
		Description: desc,
		Tags:        tags,
		CategoryId:  "10", // Music
	}
	if lang != "" {
		snippet.DefaultLanguage = lang
		snippet.DefaultAudioLanguage = lang
	}
	return &ytv3.Video{
		Snippet: snippet,
		Status: &ytv3.VideoStatus{
			PrivacyStatus:           privacy,
			PublishAt:               publishAt,
			SelfDeclaredMadeForKids: false,
			ContainsSyntheticMedia:  pub.AIDisclosure,
			ForceSendFields:         []string{"SelfDeclaredMadeForKids", "ContainsSyntheticMedia"},
		},
	}
}

// UploadVideo uploads videoPath with 8MB chunks, sets language, paid-promotion, AI disclosure & thumbnail, adds to playlist, and posts top comment.
func (c *Client) UploadVideo(
	ctx context.Context,
	videoPath string,
	thumbPath string,
	seo *model.SeoPackage,
	pub model.PublishConfig,
) (string, string, bool, error) {
	svc, err := c.service(ctx)
	if err != nil {
		return "", "", false, err
	}

	vf, err := os.Open(videoPath)
	if err != nil {
		return "", "", false, err
	}
	defer vf.Close()
	fi, err := vf.Stat()
	if err != nil {
		return "", "", false, err
	}
	totalBytes := fi.Size()

	privacy := strings.ToLower(strings.TrimSpace(pub.PrivacyStatus))
	if privacy != "private" && privacy != "unlisted" && privacy != "public" {
		privacy = "private"
	}

	publishAt := normalizePublishAt(pub.ScheduleAt)
	if publishAt != "" {
		// YouTube Data API v3 requires privacyStatus="private" when publishAt is set.
		privacy = "private"
	}

	title := clampRunes(seo.SelectedTitle, 100)
	if title == "" && len(seo.TitleOptions) > 0 {
		title = clampRunes(seo.TitleOptions[0], 100)
	}
	desc := clampRunes(SanitizeDescriptionNoLinks(seo.Description), maxYouTubeDescriptionRunes)

	vid := buildUploadVideoPayload(title, desc, privacy, publishAt, seo.Tags, pub)

	c.bus.Progress("youtube", "upload", 5, fmt.Sprintf("Uploading %s (%.1f MB) as %s...", filepath.Base(videoPath), float64(totalBytes)/(1024*1024), privacy))
	call := svc.Videos.Insert([]string{"snippet", "status"}, vid).
		Media(vf, googleapi.ChunkSize(8*1024*1024)).
		ProgressUpdater(func(current, total int64) {
			if total <= 0 {
				total = totalBytes
			}
			if total > 0 {
				pct := float64(current) / float64(total) * 90.0
				c.bus.Progress("youtube", "upload", pct, fmt.Sprintf("YouTube upload: %.1f%%", pct/0.9))
			}
		})

	inserted, err := call.Context(ctx).Do()
	if err != nil {
		if isInvalidGrantErr(err) {
			return "", "", false, c.handleAuthError(err)
		}
		return "", "", false, fmt.Errorf("youtube videos.insert: %w", err)
	}
	videoID := inserted.Id
	videoURL := "https://www.youtube.com/watch?v=" + videoID
	c.bus.Infof("youtube", "Uploaded video ID %s (%s)", videoID, videoURL)

	apiDisclosed := false
	if pub.AIDisclosure {
		if inserted.Status != nil && inserted.Status.ContainsSyntheticMedia {
			apiDisclosed = true
			c.bus.Infof("youtube", "Set AI disclosure (containsSyntheticMedia=true) via YouTube Data API v3 for %s", videoID)
		} else if uErr := c.SetSyntheticMediaDisclosure(ctx, videoID, privacy, publishAt, true); uErr != nil {
			c.bus.Warnf("youtube", "YouTube API containsSyntheticMedia update warning (will retry in Studio UI): %v", uErr)
		} else {
			apiDisclosed = true
			c.bus.Infof("youtube", "Set AI disclosure (containsSyntheticMedia=true) via YouTube Data API v3 update for %s", videoID)
		}
	}

	hasPaidPromo := ResolvePaidPromotion(pub)
	if pErr := c.SetPaidPromotionDisclosure(ctx, videoID, hasPaidPromo); pErr != nil {
		c.bus.Warnf("youtube", "YouTube API paidProductPlacementDetails update warning (will verify in Studio UI): %v", pErr)
	} else {
		c.bus.Infof("youtube", "Set paid promotion disclosure (hasPaidProductPlacement=%v) via YouTube Data API v3 for %s", hasPaidPromo, videoID)
	}

	if thumbPath != "" {
		if tf, err := os.Open(thumbPath); err == nil {
			_, tErr := svc.Thumbnails.Set(videoID).Media(tf).Context(ctx).Do()
			_ = tf.Close()
			if tErr != nil {
				c.bus.Warnf("youtube", "Thumbnails.Set warning (verify channel phone verification if rejected): %v", tErr)
			} else {
				c.bus.Infof("youtube", "Uploaded custom thumbnail for %s", videoID)
			}
		}
	}

	if pub.PlaylistID != "" {
		_, pErr := svc.PlaylistItems.Insert([]string{"snippet"}, &ytv3.PlaylistItem{
			Snippet: &ytv3.PlaylistItemSnippet{
				PlaylistId: pub.PlaylistID,
				ResourceId: &ytv3.ResourceId{
					Kind:    "youtube#video",
					VideoId: videoID,
				},
			},
		}).Context(ctx).Do()
		if pErr != nil {
			c.bus.Warnf("youtube", "PlaylistItems.Insert warning: %v", pErr)
		} else {
			c.bus.Infof("youtube", "Added %s to playlist %s", videoID, pub.PlaylistID)
		}
	}

	if strings.TrimSpace(seo.PinnedComment) != "" {
		_, cErr := svc.CommentThreads.Insert([]string{"snippet"}, &ytv3.CommentThread{
			Snippet: &ytv3.CommentThreadSnippet{
				VideoId: videoID,
				TopLevelComment: &ytv3.Comment{
					Snippet: &ytv3.CommentSnippet{
						TextOriginal: seo.PinnedComment,
					},
				},
			},
		}).Context(ctx).Do()
		if cErr != nil {
			c.bus.Warnf("youtube", "CommentThreads.Insert warning (comments may be disabled on Private drafts until published/enabled): %v", cErr)
		} else {
			c.bus.Infof("youtube", "Posted top comment on %s", videoID)
		}
	}

	_ = os.Remove(filepath.Join(c.cfg.CacheDir, "channel_catalog.json"))
	c.bus.Progress("youtube", "upload", 100, "YouTube API upload finished.")
	return videoID, videoURL, apiDisclosed, nil
}

// SetSyntheticMediaDisclosure updates status.containsSyntheticMedia on an uploaded video via YouTube Data API v3.
func (c *Client) SetSyntheticMediaDisclosure(ctx context.Context, videoID, privacyStatus, publishAt string, containsSynthetic bool) error {
	svc, err := c.service(ctx)
	if err != nil {
		return err
	}
	status := &ytv3.VideoStatus{
		ContainsSyntheticMedia: containsSynthetic,
		ForceSendFields:        []string{"ContainsSyntheticMedia"},
	}
	if privacyStatus != "" {
		status.PrivacyStatus = privacyStatus
	}
	if publishAt != "" {
		status.PublishAt = publishAt
	}
	_, err = svc.Videos.Update([]string{"status"}, &ytv3.Video{
		Id:     videoID,
		Status: status,
	}).Context(ctx).Do()
	if isInvalidGrantErr(err) {
		return c.handleAuthError(err)
	}
	return err
}

// SetPaidPromotionDisclosure sets paidProductPlacementDetails.hasPaidProductPlacement via YouTube Data API v3.
func (c *Client) SetPaidPromotionDisclosure(ctx context.Context, videoID string, hasPaid bool) error {
	svc, err := c.service(ctx)
	if err != nil {
		return err
	}
	_, err = svc.Videos.Update([]string{"paidProductPlacementDetails"}, &ytv3.Video{
		Id: videoID,
		PaidProductPlacementDetails: &ytv3.VideoPaidProductPlacementDetails{
			HasPaidProductPlacement: hasPaid,
			ForceSendFields:         []string{"HasPaidProductPlacement"},
		},
	}).Context(ctx).Do()
	if isInvalidGrantErr(err) {
		return c.handleAuthError(err)
	}
	return err
}

func normalizePublishAt(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s
}
