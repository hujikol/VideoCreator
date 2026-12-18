package drive

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	drivev3 "google.golang.org/api/drive/v3"
	"google.golang.org/api/option"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
)

// ProjectFolder describes an album folder stored under MyDrive/ACE-Step-1.5/{projects,outputs}.
type ProjectFolder struct {
	Name       string   `json:"name"`
	RelPath    string   `json:"rel_path"`
	FolderID   string   `json:"folder_id,omitempty"`
	TrackCount int      `json:"track_count"`
	TotalMB    float64  `json:"total_mb"`
	Files      []string `json:"files"`
}

// Client handles one-time local Google Drive OAuth2 using secrets/client_secrets.json -> secrets/drive_token.json.
// Provides direct PC-to-Drive album sync (0 Colab credits) and short-lived access tokens for Colab checkpoint staging.
type Client struct {
	cfg *config.Config
	bus *logbus.Bus
}

// NewClient constructs a local Google Drive API v3 client.
func NewClient(cfg *config.Config, bus *logbus.Bus) *Client {
	return &Client{cfg: cfg, bus: bus}
}

func (c *Client) tokenPath() string {
	return filepath.Join(c.cfg.SecretsDir, "drive_token.json")
}

// Connected reports whether a persistent one-time Drive OAuth token exists locally.
func (c *Client) Connected() bool {
	st, err := os.Stat(c.tokenPath())
	return err == nil && !st.IsDir() && st.Size() > 0
}

func (c *Client) oauthConfig() (*oauth2.Config, error) {
	secretsPath := filepath.Join(c.cfg.SecretsDir, "client_secrets.json")
	b, err := os.ReadFile(secretsPath)
	if err != nil {
		return nil, fmt.Errorf("missing %s: %w", secretsPath, err)
	}
	oc, err := google.ConfigFromJSON(b, drivev3.DriveScope)
	if err != nil {
		return nil, fmt.Errorf("parse client_secrets.json: %w", err)
	}
	oc.RedirectURL = fmt.Sprintf("http://127.0.0.1:%s/api/auth/drive/callback", c.cfg.Port)
	return oc, nil
}

// AuthURL builds the one-time Google Drive OAuth2 consent URL (offline refresh token).
func (c *Client) AuthURL(state string) (string, error) {
	oc, err := c.oauthConfig()
	if err != nil {
		return "", err
	}
	return oc.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce), nil
}

// ExchangeCode swaps an OAuth callback code for a persistent secrets/drive_token.json.
func (c *Client) ExchangeCode(ctx context.Context, code string) error {
	oc, err := c.oauthConfig()
	if err != nil {
		return err
	}
	tok, err := oc.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("drive oauth exchange: %w", err)
	}
	return c.saveToken(tok)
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

func (c *Client) tokenSource(ctx context.Context) (oauth2.TokenSource, *oauth2.Token, error) {
	oc, err := c.oauthConfig()
	if err != nil {
		return nil, nil, err
	}
	b, err := os.ReadFile(c.tokenPath())
	if err != nil {
		return nil, nil, fmt.Errorf("Google Drive not connected yet (click Connect Drive Once): %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(b, &tok); err != nil {
		return nil, nil, err
	}
	return oc.TokenSource(ctx, &tok), &tok, nil
}

// FreshAccessToken returns a short-lived OAuth2 access token (never the refresh token) for Colab checkpoint staging.
func (c *Client) FreshAccessToken(ctx context.Context) (string, error) {
	ts, prev, err := c.tokenSource(ctx)
	if err != nil {
		return "", err
	}
	fresh, err := ts.Token()
	if err != nil {
		return "", fmt.Errorf("refresh Google Drive access token: %w", err)
	}
	if fresh.AccessToken != prev.AccessToken {
		_ = c.saveToken(fresh)
	}
	return fresh.AccessToken, nil
}

func (c *Client) service(ctx context.Context) (*drivev3.Service, error) {
	ts, prev, err := c.tokenSource(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := drivev3.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, err
	}
	if fresh, err := ts.Token(); err == nil && fresh.AccessToken != prev.AccessToken {
		_ = c.saveToken(fresh)
	}
	return svc, nil
}

// ListProjects lists saved audio project folders under MyDrive/ACE-Step-1.5/{projects,outputs} with 0 Colab credits.
func (c *Client) ListProjects(ctx context.Context) ([]ProjectFolder, error) {
	svc, err := c.service(ctx)
	if err != nil {
		return nil, err
	}
	rootID, err := findFolderByPath(ctx, svc, []string{"ACE-Step-1.5"}, false)
	if err != nil || rootID == "" {
		return nil, nil
	}

	var out []ProjectFolder
	seen := map[string]bool{}
	for _, sub := range []string{"projects", "outputs"} {
		subID, err := findChildFolder(ctx, svc, rootID, sub)
		if err != nil || subID == "" {
			continue
		}
		folders, err := listChildFolders(ctx, svc, subID)
		if err != nil {
			continue
		}
		for _, f := range folders {
			rel := sub + "/" + f.Name
			if seen[rel] {
				continue
			}
			audioFiles, totalBytes, err := listAudioFiles(ctx, svc, f.Id)
			if err != nil || len(audioFiles) == 0 {
				continue
			}
			seen[rel] = true
			names := make([]string, 0, len(audioFiles))
			for _, af := range audioFiles {
				names = append(names, af.Name)
			}
			out = append(out, ProjectFolder{
				Name:       f.Name,
				RelPath:    rel,
				FolderID:   f.Id,
				TrackCount: len(names),
				TotalMB:    math.Round(float64(totalBytes)/(1024*1024)*100) / 100,
				Files:      names,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// DownloadProject downloads all audio files from MyDrive/ACE-Step-1.5/<relPath> into dstDir.
func (c *Client) DownloadProject(ctx context.Context, relPath, dstDir string, wantFiles []string) (int, error) {
	svc, err := c.service(ctx)
	if err != nil {
		return 0, err
	}
	segs := []string{"ACE-Step-1.5"}
	for _, p := range strings.Split(strings.Trim(relPath, "/"), "/") {
		if t := strings.TrimSpace(p); t != "" && t != "." && t != ".." {
			segs = append(segs, t)
		}
	}
	folderID, err := findFolderByPath(ctx, svc, segs, false)
	if err != nil || folderID == "" {
		return 0, fmt.Errorf("Drive folder %q not found", relPath)
	}
	files, _, err := listAudioFiles(ctx, svc, folderID)
	if err != nil {
		return 0, err
	}
	filter := map[string]bool{}
	for _, wf := range wantFiles {
		filter[filepath.Base(wf)] = true
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return 0, err
	}
	downloaded := 0
	for i, f := range files {
		if len(filter) > 0 && !filter[f.Name] {
			continue
		}
		if c.bus != nil {
			pct := float64(i+1) / float64(max(1, len(files))) * 100.0
			c.bus.Progress("drive", "import", pct, fmt.Sprintf("Downloading %s (%d/%d) from Google Drive...", f.Name, i+1, len(files)))
		}
		resp, err := svc.Files.Get(f.Id).Context(ctx).Download()
		if err != nil {
			return downloaded, fmt.Errorf("download %s: %w", f.Name, err)
		}
		dst := filepath.Join(dstDir, filepath.Base(f.Name))
		out, cErr := os.Create(dst)
		if cErr != nil {
			_ = resp.Body.Close()
			return downloaded, cErr
		}
		_, cpErr := io.Copy(out, resp.Body)
		_ = resp.Body.Close()
		_ = out.Close()
		if cpErr != nil {
			return downloaded, cpErr
		}
		downloaded++
	}
	return downloaded, nil
}

// UploadProjectDir uploads all audio files from srcDir into MyDrive/ACE-Step-1.5/projects/<albumName>/.
func (c *Client) UploadProjectDir(ctx context.Context, albumName, srcDir string) (int, error) {
	svc, err := c.service(ctx)
	if err != nil {
		return 0, err
	}
	folderID, err := findFolderByPath(ctx, svc, []string{"ACE-Step-1.5", "projects", albumName}, true)
	if err != nil {
		return 0, err
	}
	existing, _, _ := listAudioFiles(ctx, svc, folderID)
	byName := map[string]string{}
	for _, ef := range existing {
		byName[ef.Name] = ef.Id
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return 0, err
	}
	var audioPaths []string
	for _, e := range entries {
		if !e.IsDir() && isAudioExt(e.Name()) {
			audioPaths = append(audioPaths, filepath.Join(srcDir, e.Name()))
		}
	}
	uploaded := 0
	for i, p := range audioPaths {
		name := filepath.Base(p)
		if c.bus != nil {
			pct := float64(i+1) / float64(max(1, len(audioPaths))) * 100.0
			c.bus.Progress("drive", "upload", pct, fmt.Sprintf("Uploading %s (%d/%d) to Google Drive...", name, i+1, len(audioPaths)))
		}
		f, err := os.Open(p)
		if err != nil {
			return uploaded, err
		}
		if id, exists := byName[name]; exists {
			_, err = svc.Files.Update(id, &drivev3.File{Name: name}).Media(f).Context(ctx).Do()
		} else {
			_, err = svc.Files.Create(&drivev3.File{Name: name, Parents: []string{folderID}}).Media(f).Context(ctx).Do()
		}
		_ = f.Close()
		if err != nil {
			return uploaded, fmt.Errorf("upload %s to Drive: %w", name, err)
		}
		uploaded++
	}
	return uploaded, nil
}

func findFolderByPath(ctx context.Context, svc *drivev3.Service, parts []string, createMissing bool) (string, error) {
	parent := "root"
	for _, name := range parts {
		id, err := findChildFolder(ctx, svc, parent, name)
		if err != nil {
			return "", err
		}
		if id == "" {
			if !createMissing {
				return "", nil
			}
			created, cErr := svc.Files.Create(&drivev3.File{
				Name:     name,
				MimeType: "application/vnd.google-apps.folder",
				Parents:  []string{parent},
			}).Fields("id").Context(ctx).Do()
			if cErr != nil {
				return "", cErr
			}
			id = created.Id
		}
		parent = id
	}
	return parent, nil
}

func findChildFolder(ctx context.Context, svc *drivev3.Service, parentID, name string) (string, error) {
	q := fmt.Sprintf("'%s' in parents and name = '%s' and mimeType = 'application/vnd.google-apps.folder' and trashed = false",
		escapeDriveQ(parentID), escapeDriveQ(name))
	res, err := svc.Files.List().Q(q).Fields("files(id, name)").PageSize(1).Context(ctx).Do()
	if err != nil {
		return "", err
	}
	if len(res.Files) == 0 {
		return "", nil
	}
	return res.Files[0].Id, nil
}

func listChildFolders(ctx context.Context, svc *drivev3.Service, parentID string) ([]*drivev3.File, error) {
	q := fmt.Sprintf("'%s' in parents and mimeType = 'application/vnd.google-apps.folder' and trashed = false", escapeDriveQ(parentID))
	res, err := svc.Files.List().Q(q).Fields("files(id, name)").PageSize(100).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	return res.Files, nil
}

func listAudioFiles(ctx context.Context, svc *drivev3.Service, parentID string) ([]*drivev3.File, int64, error) {
	q := fmt.Sprintf("'%s' in parents and mimeType != 'application/vnd.google-apps.folder' and trashed = false", escapeDriveQ(parentID))
	res, err := svc.Files.List().Q(q).Fields("files(id, name, size)").PageSize(200).Context(ctx).Do()
	if err != nil {
		return nil, 0, err
	}
	var out []*drivev3.File
	var total int64
	for _, f := range res.Files {
		if isAudioExt(f.Name) {
			out = append(out, f)
			total += f.Size
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, total, nil
}

func escapeDriveQ(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `'`, `\'`)
}

func isAudioExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".wav", ".mp3", ".flac", ".m4a", ".aac", ".ogg":
		return true
	}
	return false
}
