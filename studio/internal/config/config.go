package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Config holds runtime paths, API keys, Local ABC Synth settings, and discovered local tools.
type Config struct {
	RootDir          string `json:"root_dir"`
	StudioDir        string `json:"studio_dir"`
	ProjectsDir      string `json:"projects_dir"`
	OutputsDir       string `json:"outputs_dir"`
	SecretsDir       string `json:"secrets_dir"`
	CacheDir         string `json:"cache_dir"`
	SynthDir         string `json:"synth_dir"`
	Port             string `json:"port"`
	ChannelBrandName string `json:"channel_brand_name"`
	UnsplashKey      string `json:"-"`
	PexelsKey        string `json:"-"`
	SynthURL         string `json:"synth_url"`
	SynthPort        string `json:"synth_port"`
	SynthAutoStart   bool   `json:"synth_auto_start"`
	SynthPythonBin   string `json:"synth_python_bin"`
	MaxRenderWorkers int    `json:"max_render_workers"`
	AgyBin           string `json:"agy_bin"`
	AgyModel         string `json:"agy_model"`
	DriveProjectsDir string `json:"drive_projects_dir"`
	FFmpegBin        string `json:"ffmpeg_bin"`
	FFprobeBin       string `json:"ffprobe_bin"`
	YtDlpBin         string `json:"yt_dlp_bin"`
	ChromeBin        string `json:"chrome_bin"`
	FontBold         string `json:"font_bold"`
	FontRegular      string `json:"font_regular"`
}

// ToolHealth summarizes local tool and credential readiness.
type ToolHealth struct {
	FFmpeg         bool   `json:"ffmpeg"`
	FFprobe        bool   `json:"ffprobe"`
	YtDlp          bool   `json:"yt_dlp"`
	Agy            bool   `json:"agy"`
	Chrome         bool   `json:"chrome"`
	SynthReady     bool   `json:"synth_ready"`
	YouTubeSecrets bool   `json:"youtube_secrets"`
	YouTubeToken   bool   `json:"youtube_token"`
	DriveToken     bool   `json:"drive_token"`
	RodProfile     bool   `json:"rod_profile"`
	UnsplashKey    bool   `json:"unsplash_key"`
	PexelsKey      bool   `json:"pexels_key"`
	FontBold       string `json:"font_bold"`
}

// ResolveRoot finds the VideoCreator root directory from an explicit path or cwd.
func ResolveRoot(explicit string) string {
	if explicit != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs
		}
		return explicit
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	if filepath.Base(cwd) == "studio" {
		parent := filepath.Dir(cwd)
		if _, err := os.Stat(filepath.Join(parent, "projects")); err == nil {
			return parent
		}
	}
	if _, err := os.Stat(filepath.Join(cwd, "studio")); err == nil {
		return cwd
	}
	if _, err := os.Stat(filepath.Join(cwd, "cmd", "studio")); err == nil {
		return filepath.Dir(cwd)
	}
	return cwd
}

// Load reads .env and discovers tools and fonts for the studio.
func Load(rootDir string) (*Config, error) {
	root := ResolveRoot(rootDir)
	_ = godotenv.Load(filepath.Join(root, ".env"))

	synthDir := filepath.Join(root, "studio", "synth")
	synthPort := envOr("ABC_SYNTH_PORT", "8765")
	synthURL := envOr("ABC_SYNTH_URL", "http://127.0.0.1:"+synthPort)
	synthPy := findTool(
		os.Getenv("ABC_SYNTH_PYTHON"),
		"python",
		filepath.Join(synthDir, ".venv", "Scripts", "python.exe"),
		filepath.Join(synthDir, ".venv", "bin", "python"),
		"python3",
	)
	if explicitPy := strings.TrimSpace(os.Getenv("ABC_SYNTH_PYTHON")); explicitPy == "" {
		// Prefer project .venv Python when it exists over global PATH python.
		for _, venvCand := range []string{
			filepath.Join(synthDir, ".venv", "Scripts", "python.exe"),
			filepath.Join(synthDir, ".venv", "bin", "python"),
		} {
			if fileExists(venvCand) {
				synthPy = venvCand
				break
			}
		}
	}

	agyFallback := ""
	if homeDir, hErr := os.UserHomeDir(); hErr == nil && homeDir != "" {
		agyFallback = filepath.Join(homeDir, ".local", "bin", "agy.exe")
	}

	cfg := &Config{
		RootDir:          root,
		StudioDir:        filepath.Join(root, "studio"),
		ProjectsDir:      filepath.Join(root, "projects"),
		OutputsDir:       filepath.Join(root, "outputs"),
		SecretsDir:       filepath.Join(root, "secrets"),
		CacheDir:         filepath.Join(root, "outputs", "_cache"),
		SynthDir:         synthDir,
		Port:             envOr("STUDIO_PORT", "8787"),
		ChannelBrandName: envOr("CHANNEL_BRAND_NAME", "Midnight Vinyl Lounge"),
		UnsplashKey:      strings.TrimSpace(os.Getenv("UNSPLASH_ACCESS_KEY")),
		PexelsKey:        strings.TrimSpace(os.Getenv("PEXELS_API_KEY")),
		SynthURL:         synthURL,
		SynthPort:        synthPort,
		SynthAutoStart:   !strings.EqualFold(envOr("ABC_SYNTH_AUTO_START", "true"), "false"),
		SynthPythonBin:   synthPy,
		MaxRenderWorkers: envInt("MAX_RENDER_WORKERS", 2),
		AgyBin:           findTool(os.Getenv("AGY_BIN"), "agy", agyFallback),
		AgyModel:         envOr("AGY_MODEL", "gemini-4-neon-medium"),
		DriveProjectsDir: findOptionalDir(os.Getenv("DRIVE_PROJECTS_DIR"), `G:\My Drive\ACE-Step-1.5\projects`),
		FFmpegBin:        findTool(os.Getenv("FFMPEG_BIN"), "ffmpeg"),
		FFprobeBin:       findTool(os.Getenv("FFPROBE_BIN"), "ffprobe"),
		YtDlpBin:         findTool(os.Getenv("YTDLP_BIN"), "yt-dlp", filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Links", "yt-dlp.exe")),
		ChromeBin:        findBrowser(),
		FontBold:         findFont([]string{"segoeuib.ttf", "arialbd.ttf", "calibrib.ttf", "georgiab.ttf", "DejaVuSans-Bold.ttf"}),
		FontRegular:      findFont([]string{"segoeui.ttf", "arial.ttf", "calibri.ttf", "georgia.ttf", "DejaVuSans.ttf"}),
	}

	for _, dir := range []string{cfg.ProjectsDir, cfg.OutputsDir, cfg.SecretsDir, cfg.CacheDir} {
		_ = os.MkdirAll(dir, 0o755)
	}
	return cfg, nil
}

// CheckHealth inspects local binary and credential availability.
func (c *Config) CheckHealth() ToolHealth {
	return ToolHealth{
		FFmpeg:         c.FFmpegBin != "",
		FFprobe:        c.FFprobeBin != "",
		YtDlp:          c.YtDlpBin != "",
		Agy:            c.AgyBin != "",
		Chrome:         c.ChromeBin != "",
		SynthReady:     c.SynthPythonBin != "" && fileExists(filepath.Join(c.SynthDir, "backend", "main.py")),
		YouTubeSecrets: fileExists(filepath.Join(c.SecretsDir, "client_secrets.json")),
		YouTubeToken:   fileExists(filepath.Join(c.SecretsDir, "youtube_token.json")),
		DriveToken:     fileExists(filepath.Join(c.SecretsDir, "drive_token.json")),
		RodProfile:     dirExists(filepath.Join(c.SecretsDir, "rod_studio_profile")),
		UnsplashKey:    c.UnsplashKey != "",
		PexelsKey:      c.PexelsKey != "",
		FontBold:       c.FontBold,
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return fallback
}

func findTool(explicit, name string, fallbacks ...string) string {
	if explicit != "" && fileExists(explicit) {
		return explicit
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, fb := range fallbacks {
		if fb != "" && fileExists(fb) {
			return fb
		}
	}
	return ""
}

func findBrowser() string {
	candidates := []string{
		os.Getenv("CHROME_BIN"),
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		filepath.Join(os.Getenv("LOCALAPPDATA"), `Google\Chrome\Application\chrome.exe`),
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	for _, c := range candidates {
		if c != "" && fileExists(c) {
			return c
		}
	}
	for _, name := range []string{"chrome", "google-chrome", "msedge", "chromium"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func findFont(names []string) string {
	dirs := []string{
		`C:\Windows\Fonts`,
		`/usr/share/fonts/truetype/dejavu`,
		`/System/Library/Fonts`,
	}
	for _, n := range names {
		for _, d := range dirs {
			p := filepath.Join(d, n)
			if fileExists(p) {
				return p
			}
		}
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func findOptionalDir(explicit string, fallbacks ...string) string {
	if strings.TrimSpace(explicit) != "" && dirExists(strings.TrimSpace(explicit)) {
		return strings.TrimSpace(explicit)
	}
	for _, fb := range fallbacks {
		if fb != "" && dirExists(fb) {
			return fb
		}
	}
	return ""
}
