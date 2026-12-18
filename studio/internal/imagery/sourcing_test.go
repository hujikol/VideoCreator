package imagery

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

func TestUnsplashAndPexelsNormalization(t *testing.T) {
	if got := UnsplashSlug("Moody Jazz Lounge!"); got != "moody-jazz-lounge" {
		t.Fatalf("unexpected slug: %q", got)
	}

	// Free photo URL
	id, clean, ok := NormalizeUnsplashURL("https://images.unsplash.com/photo-1511671782779-c97d3d27a1d4?w=400&q=60")
	if !ok || id != "photo-1511671782779-c97d3d27a1d4" || clean != "https://images.unsplash.com/photo-1511671782779-c97d3d27a1d4?fm=jpg&fit=max&w=2400&q=85" {
		t.Fatalf("unexpected unsplash normalization: ok=%v id=%q clean=%q", ok, id, clean)
	}

	// Paid Unsplash+ and avatar rejection
	if _, _, ok := NormalizeUnsplashURL("https://plus.unsplash.com/premium_photo-123"); ok {
		t.Fatalf("expected plus.unsplash.com to be rejected")
	}
	if _, _, ok := NormalizeUnsplashURL("https://images.unsplash.com/profile-12345"); ok {
		t.Fatalf("expected profile avatar to be rejected")
	}

	// Pexels photo normalization
	pid, pclean, pok := NormalizePexelsURL("https://images.pexels.com/photos/164821/pexels-photo-164821.jpeg?auto=compress&cs=tinysrgb&w=600")
	if !pok || pid != "164821" || pclean != "https://images.pexels.com/photos/164821/pexels-photo-164821.jpeg?auto=compress&cs=tinysrgb&w=2400" {
		t.Fatalf("unexpected pexels normalization: ok=%v id=%q clean=%q", pok, pid, pclean)
	}
}

func TestLandscapeAndBotDetection(t *testing.T) {
	if !IsLandscapeCandidate(1920, 1080) || !IsLandscapeCandidate(2400, 1600) {
		t.Fatalf("expected valid landscape resolutions to pass")
	}
	if IsLandscapeCandidate(1080, 1920) {
		t.Fatalf("expected portrait image to fail")
	}
	if IsLandscapeCandidate(600, 400) {
		t.Fatalf("expected low-res thumbnail to fail")
	}

	if !DetectBotChallenge("Just a moment...", "Checking your browser") {
		t.Fatalf("expected Cloudflare challenge to be detected")
	}
	if DetectBotChallenge("Jazz Photos | Unsplash", "Free high resolution images") {
		t.Fatalf("unexpected false positive bot detection")
	}
}

func TestContainsPersonHint(t *testing.T) {
	rejected := []string{
		"Woman drinking coffee in a cafe",
		"Close up portrait of a jazz trumpeter",
		"Man walking down a rainy street",
		"Audience crowd at night concert",
		"Smiling musician holding guitar",
	}
	for _, alt := range rejected {
		if !ContainsPersonHint(alt) {
			t.Fatalf("expected ContainsPersonHint(%q) = true", alt)
		}
	}

	accepted := []string{
		"Empty cozy cafe wooden table with matcha latte",
		"Misty pine forest outside modern concrete window",
		"Rainy Tokyo neon street reflection at midnight",
		"Vintage vinyl turntable on oak cabinet",
	}
	for _, alt := range accepted {
		if ContainsPersonHint(alt) {
			t.Fatalf("expected ContainsPersonHint(%q) = false", alt)
		}
	}
}

func TestFormatAttributionNoLinks(t *testing.T) {
	if got := ExtractHandle("https://unsplash.com/@istin?utm_source=unsplash"); got != "@istin" {
		t.Fatalf("expected @istin, got %q", got)
	}
	if got := FormatAttribution("Unsplash Photographer", "https://unsplash.com/@istin", "Unsplash"); got != "Photo by @istin on Unsplash" {
		t.Fatalf("unexpected generic attribution: %q", got)
	}
	if got := FormatAttribution("Jane Doe", "https://www.pexels.com/@janedoe/", "pexels"); got != "Photo by Jane Doe (@janedoe) on Pexels" {
		t.Fatalf("unexpected named attribution: %q", got)
	}
	if got := FormatAttribution("", "", "Unsplash"); got != "Photo by Unsplash Photographer on Unsplash" {
		t.Fatalf("unexpected fallback attribution: %q", got)
	}
}

func TestLiveRodStockSmoke(t *testing.T) {
	if os.Getenv("LIVE_ROD_SMOKE") != "1" {
		t.Skip("set LIVE_ROD_SMOKE=1 to run live Rod stock search smoke test")
	}
	cfg, err := config.Load(`e:\VideoCreator`)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSourcer(cfg, logbus.New(), nil)
	browser, err := s.launchHeadlessBrowser()
	if err != nil {
		t.Fatalf("launchHeadlessBrowser: %v", err)
	}
	defer func() { _ = browser.Close() }()

	uRes, uErr := s.searchUnsplashRod(context.Background(), browser, "moody jazz lounge", false)
	t.Logf("Unsplash Rod: count=%d err=%v", len(uRes), uErr)
	if len(uRes) > 0 {
		t.Logf("Unsplash sample: %+v", uRes[0])
	}
	pRes, pErr := s.searchPexelsRod(context.Background(), browser, "moody jazz lounge", false)
	t.Logf("Pexels Rod: count=%d err=%v", len(pRes), pErr)
	if len(pRes) > 0 {
		t.Logf("Pexels sample: %+v", pRes[0])
	}
	if len(uRes) == 0 && len(pRes) == 0 {
		t.Fatalf("both Unsplash and Pexels returned 0 results (uErr=%v, pErr=%v)", uErr, pErr)
	}
}

func TestInferAlbumMoodFromAudioLocalFFmpeg(t *testing.T) {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	tmp := t.TempDir()
	wavPath := filepath.Join(tmp, "01_test.wav")
	if out, err := exec.Command(ffmpegBin, "-y", "-f", "lavfi", "-i", "sine=frequency=220:duration=3", wavPath).CombinedOutput(); err != nil {
		t.Fatalf("generate wav failed: %v\n%s", err, string(out))
	}

	stubMood := model.AlbumMoodProfile{
		MainMood:        "warm rainy midnight nostalgia",
		GenreCore:       "Cool Jazz Rhodes",
		Instrumentation: []string{"Rhodes piano", "upright bass", "brushed drums"},
		MixTexture:      "analog tape warmth",
		EnergyLevel:     "relaxed",
		TempoBPM:        84,
		KeyFamily:       "C minor",
		TimeOfDay:       "late night",
		VisualVibe:      "dim amber vinyl lounge looking onto wet city street",
		ColorPalette:    "deep indigo, warm amber, espresso",
	}
	stubJSON := filepath.Join(tmp, "mood.json")
	raw, _ := json.Marshal(stubMood)
	_ = os.WriteFile(stubJSON, raw, 0o644)
	fakeAgy := filepath.Join(tmp, "fake_agy.cmd")
	_ = os.WriteFile(fakeAgy, []byte(fmt.Sprintf("@echo off\r\ntype \"%s\"\r\n", stubJSON)), 0o755)

	cfg := &config.Config{FFmpegBin: ffmpegBin, AgyBin: fakeAgy}
	s := NewSourcer(cfg, logbus.New(), agy.New(fakeAgy, "gemini-4-neon-medium"))
	mood, err := s.InferAlbumMoodFromAudio(context.Background(), "Midnight Tape", []model.Track{
		{Path: wavPath, CleanTitle: "Velvet Rain", Duration: 3},
	}, tmp)
	if err != nil {
		t.Fatalf("InferAlbumMoodFromAudio failed: %v", err)
	}
	if mood.Source != "audio_listen" || mood.MainMood != "warm rainy midnight nostalgia" {
		t.Fatalf("unexpected inferred mood: %+v", mood)
	}
}

func TestResolveSearchMode(t *testing.T) {
	if got := ResolveSearchMode("", true, true); got != SearchModePresetRef {
		t.Fatalf("auto with refs = %q, want %q", got, SearchModePresetRef)
	}
	if got := ResolveSearchMode("", false, true); got != SearchModeBlend {
		t.Fatalf("auto prompt-only = %q, want %q", got, SearchModeBlend)
	}
	if got := ResolveSearchMode("", false, false); got != SearchModeMood {
		t.Fatalf("auto no preset = %q, want %q", got, SearchModeMood)
	}
	if got := ResolveSearchMode("mood", true, true); got != SearchModeMood {
		t.Fatalf("explicit mood = %q, want %q", got, SearchModeMood)
	}
	if got := ResolveSearchMode("blend", true, true); got != SearchModeBlend {
		t.Fatalf("explicit blend = %q, want %q", got, SearchModeBlend)
	}
	if got := ResolveSearchMode("preset_ref", false, false); got != SearchModeMood {
		t.Fatalf("preset_ref with no preset = %q, want %q", got, SearchModeMood)
	}
	if got := ResolveSearchMode("preset_ref", false, true); got != SearchModePresetRef {
		t.Fatalf("preset_ref with prompt = %q, want %q", got, SearchModePresetRef)
	}
}

func TestBuildQueryPromptPresetRefAvoidsJazzMoodBias(t *testing.T) {
	tmp := t.TempDir()
	ref1 := filepath.Join(tmp, "sileo_1.jpg")
	ref2 := filepath.Join(tmp, "sileo_2.jpg")
	_ = os.WriteFile(ref1, []byte("ref1"), 0o644)
	_ = os.WriteFile(ref2, []byte("ref2"), 0o644)

	opts := SearchOptions{
		ThumbnailPreset: &model.ThumbnailPreset{
			ID:     "ch_sileo",
			Label:  "SILEO (Channel Style)",
			Prompt: "Compose a full-bleed 1280x720 wide architectural photograph in a desaturated monochrome-and-stone palette (raw concrete grey, gallery white, warm travertine).",
		},
		Mood: &model.AlbumMoodProfile{
			MainMood:   "smoky late night lounge",
			GenreCore:  "Cool Jazz Quartet",
			VisualVibe: "dim amber jazz club saxophone stage",
		},
		ReferenceImagePaths: []string{ref1, ref2},
		SearchMode:          SearchModePresetRef,
		PreviousQueries:     []string{"brutalist concrete gallery", "monochrome travertine hall"},
	}

	validRefs := filterValidReferencePaths(opts.ReferenceImagePaths, 5)
	mode := ResolveSearchMode(opts.SearchMode, len(validRefs) > 0, true)
	prompt := buildQueryPrompt("Midnight Album", []model.Track{{CleanTitle: "Track One"}}, opts, mode, validRefs)

	if !strings.Contains(prompt, ref1) || !strings.Contains(prompt, ref2) {
		t.Fatalf("expected prompt to include reference image paths, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "ANTI-CLICHÉ & VARIETY RULE") {
		t.Fatalf("expected anti-cliche variety rule in prompt")
	}
	if !strings.Contains(prompt, "brutalist concrete gallery") {
		t.Fatalf("expected PreviousQueries avoidance in prompt")
	}
	if strings.Contains(prompt, "dim amber jazz club saxophone stage") || strings.Contains(prompt, "Cool Jazz Quartet") {
		t.Fatalf("preset_ref prompt must not inject Mood.VisualVibe or Mood.GenreCore, got:\n%s", prompt)
	}
}

func TestBuildQueryPromptBlendAndMoodNoHardcodedJazz(t *testing.T) {
	tmp := t.TempDir()
	ref1 := filepath.Join(tmp, "ref_1.jpg")
	_ = os.WriteFile(ref1, []byte("ref1"), 0o644)

	preset := &model.ThumbnailPreset{
		ID:     "ch_lee",
		Label:  "Lee (Channel Style)",
		Prompt: "Atmospheric dusk twilight coastal landscape with soft violet-blue film grain.",
	}
	mood := &model.AlbumMoodProfile{
		MainMood:     "quiet nocturnal reflection",
		GenreCore:    "Ambient Piano",
		EnergyLevel:  "very calm",
		TimeOfDay:    "blue hour dusk",
		ColorPalette: "twilight indigo, soft amber",
		VisualVibe:   "misty coastal cliff overlooking dark ocean",
	}

	blendOpts := SearchOptions{
		ThumbnailPreset:     preset,
		Mood:                mood,
		ReferenceImagePaths: []string{ref1},
		SearchMode:          SearchModeBlend,
	}
	blendPrompt := buildQueryPrompt("Dusk Drift", nil, blendOpts, SearchModeBlend, []string{ref1})
	if !strings.Contains(blendPrompt, ref1) || !strings.Contains(blendPrompt, "quiet nocturnal reflection") {
		t.Fatalf("expected blend prompt to include both ref path and mood cues, got:\n%s", blendPrompt)
	}

	moodOpts := SearchOptions{Mood: mood, SearchMode: SearchModeMood}
	fb := fallbackQueries("Dusk Drift", moodOpts, SearchModeMood)
	for _, q := range fb {
		if strings.Contains(strings.ToLower(q), "vintage vinyl lounge") {
			t.Fatalf("unexpected hardcoded jazz fallback query: %q", q)
		}
	}
}

func TestBuildRankPromptAndAddDirsWithPresetRefs(t *testing.T) {
	tmp := t.TempDir()
	refDir := filepath.Join(tmp, "preset_refs")
	candDir := filepath.Join(tmp, "candidates")
	_ = os.MkdirAll(refDir, 0o755)
	_ = os.MkdirAll(candDir, 0o755)

	refPath := filepath.Join(refDir, "ref_1.jpg")
	candPath := filepath.Join(candDir, "unsplash_1.jpg")
	_ = os.WriteFile(refPath, []byte("ref"), 0o644)
	_ = os.WriteFile(candPath, []byte("cand"), 0o644)

	cands := []model.ImageCandidate{
		{ID: "unsplash_1", Provider: "unsplash", LocalPath: candPath, Width: 1920, Height: 1080},
	}
	opts := SearchOptions{
		ThumbnailPreset: &model.ThumbnailPreset{
			ID:     "ch_sileo",
			Label:  "SILEO",
			Prompt: "Minimalist stone architecture",
		},
		ReferenceImagePaths: []string{refPath},
		SearchMode:          SearchModePresetRef,
	}

	rankPrompt := buildRankPrompt("Monolith", nil, candDir, cands, opts, SearchModePresetRef, []string{refPath})
	if !strings.Contains(rankPrompt, refPath) || !strings.Contains(rankPrompt, "NEVER include reference image files in your rankings JSON") {
		t.Fatalf("rankPrompt missing reference path or anti-self-ranking safeguard:\n%s", rankPrompt)
	}

	// Build a tiny cross-platform Go fake agy binary that records CLI args and returns valid JSON depending on schema.
	fakeSrc := filepath.Join(tmp, "fake_agy.go")
	fakeBin := filepath.Join(tmp, "fake_agy.exe")
	argsLog := filepath.Join(tmp, "args.log")
	srcCode := fmt.Sprintf(`package main
import (
	"fmt"
	"os"
	"strings"
)
func main() {
	_ = os.WriteFile(%q, []byte(strings.Join(os.Args[1:], "\n")), 0644)
	joined := strings.Join(os.Args[1:], " ")
	if strings.Contains(joined, "--print=Inspect ONLY") {
		fmt.Println("{\"rankings\":[{\"candidate_id\":\"unsplash_1\",\"score\":92,\"has_person_or_face\":false,\"reason\":\"matches stone architecture\",\"suggested_headline\":\"QUIET STONE\",\"suggested_subtitle\":\"minimalist space\"}]}")
		return
	}
	fmt.Println("{\"queries\":[\"minimalist concrete hall\",\"travertine gallery light\",\"monochrome stone courtyard\",\"brutalist shadow wall\",\"quiet museum atrium\"]}")
}
`, argsLog)
	if err := os.WriteFile(fakeSrc, []byte(srcCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", fakeBin, fakeSrc).CombinedOutput(); err != nil {
		t.Fatalf("build fake_agy: %v\n%s", err, string(out))
	}

	cfg := &config.Config{AgyBin: fakeBin}
	s := NewSourcer(cfg, logbus.New(), agy.New(fakeBin, "gemini-4-neon-medium"))

	queries := s.generateQueries(context.Background(), "Monolith", nil, opts)
	if len(queries) != 5 || queries[0] != "minimalist concrete hall" {
		t.Fatalf("unexpected generated queries: %+v", queries)
	}
	qArgs, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(qArgs), "--add-dir\n"+refDir) {
		t.Fatalf("expected generateQueries to pass --add-dir for refDir %q, got:\n%s", refDir, string(qArgs))
	}

	ranked := s.rankWithAgy(context.Background(), "Monolith", nil, candDir, cands, opts)
	if len(ranked) != 1 || ranked[0].Score != 92 {
		t.Fatalf("unexpected ranked candidates: %+v", ranked)
	}
	rArgs, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(rArgs), "--add-dir\n"+candDir) || !strings.Contains(string(rArgs), "--add-dir\n"+refDir) {
		t.Fatalf("expected rankWithAgy to pass --add-dir for both candDir and refDir, got:\n%s", string(rArgs))
	}
}

func TestSelectDiversePoolBalancesQueriesAndExcludesSeen(t *testing.T) {
	makeBucket := func(prefix string, count int) []model.ImageCandidate {
		out := make([]model.ImageCandidate, 0, count)
		for i := 1; i <= count; i++ {
			id := fmt.Sprintf("%s_%d", prefix, i)
			out = append(out, model.ImageCandidate{ID: id, URL: "https://example.com/" + id + ".jpg"})
		}
		return out
	}

	buckets := [][]model.ImageCandidate{
		makeBucket("q1_u", 10),
		makeBucket("q1_p", 10),
		makeBucket("q2_u", 4),
		makeBucket("q3_p", 4),
	}
	exclIDs := map[string]bool{"q1_u_1": true}
	exclURLs := map[string]bool{"https://example.com/q1_p_1.jpg": true}

	pool := selectDiversePool(buckets, exclIDs, exclURLs, 10, 2)
	if len(pool) != 10 {
		t.Fatalf("expected 10 pooled candidates, got %d", len(pool))
	}
	providersSeen := map[string]bool{}
	for _, c := range pool {
		if c.ID == "q1_u_1" || c.ID == "q1_p_1" {
			t.Fatalf("excluded candidate leaked into fresh pool: %s", c.ID)
		}
		prefix := strings.Split(c.ID, "_")[0]
		providersSeen[prefix] = true
	}
	if !providersSeen["q1"] || !providersSeen["q2"] || !providersSeen["q3"] {
		t.Fatalf("expected candidates balanced across q1, q2, q3; got %+v", providersSeen)
	}

	// Fallback to recycled items if every candidate was excluded.
	onlyExcluded := [][]model.ImageCandidate{
		{{ID: "q1_u_1", URL: "https://example.com/q1_u_1.jpg"}},
	}
	fallback := selectDiversePool(onlyExcluded, exclIDs, nil, 10, 2)
	if len(fallback) != 1 || fallback[0].ID != "q1_u_1" {
		t.Fatalf("expected graceful fallback to recycled candidate, got %+v", fallback)
	}
}
