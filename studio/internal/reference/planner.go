package reference

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"videocreator/studio/internal/agy"
	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
	"videocreator/studio/internal/synth"
)

const (
	maxAlbumTracks = 100
	planChunkSize  = 12
)

var (
	bracketTagRe = regexp.MustCompile(`\[[^\]]*\]`)
	multiSpaceRe = regexp.MustCompile(`\s+`)
	multiCommaRe = regexp.MustCompile(`\s*,\s*(?:,\s*)+`)
)

// Planner orchestrates local FFmpeg + Gemini audio reference listening (0 Colab credits)
// and multi-section Magenta RealTime 2 album planning via agy.exe.
type Planner struct {
	cfg         *config.Config
	bus         *logbus.Bus
	extractor   *Extractor
	agyClient   *agy.Client
	synthClient *synth.Client
	histMu      sync.Mutex
}

// NewPlanner creates a reference-to-album planner backed by local FFmpeg extraction and agy.exe.
func NewPlanner(cfg *config.Config, bus *logbus.Bus, agyClient *agy.Client) *Planner {
	return &Planner{
		cfg:       cfg,
		bus:       bus,
		extractor: NewExtractor(cfg, bus),
		agyClient: agyClient,
	}
}

// SetSynthClient attaches the local Python synth client for ground-truth DSP analysis & transcription.
func (p *Planner) SetSynthClient(c *synth.Client) {
	p.synthClient = c
}

// Extractor returns the underlying media extractor for cached audio extraction.
func (p *Planner) Extractor() *Extractor {
	return p.extractor
}

// PlanRequest defines inputs for expanding a reference analysis into an N-track instrumental MRT2 album.
type PlanRequest struct {
	Analysis            model.ReferenceAnalysis `json:"analysis"`
	AlbumName           string                  `json:"album_name"`
	TrackCount          int                     `json:"track_count"`
	ArrangementScale    string                  `json:"arrangement_scale,omitempty"` // intimate | band | orchestra
	Timesignature       string                  `json:"timesignature,omitempty"`
	DurationSec         float64                 `json:"duration_sec"`
	DurationMode        string                  `json:"duration_mode"` // exact | minimal
	MoodTweak           string                  `json:"mood_tweak"`
	GenreFusion         string                  `json:"genre_fusion"`
	CustomPrompt        string                  `json:"custom_prompt,omitempty"`
	StartTrackNumber    int                     `json:"start_track_number,omitempty"`
	ExistingTrackTitles []string                `json:"existing_track_titles,omitempty"`
	// Legacy fields tolerated for backward-compatible HTTP payloads.
	Instrumental  bool   `json:"instrumental,omitempty"`
	VocalLanguage string `json:"vocal_language,omitempty"`
	LyricsMode    string `json:"lyrics_mode,omitempty"`
}

// NormalizeDurationMode normalizes duration mode to "exact" or "minimal".
func NormalizeDurationMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "minimal") {
		return "minimal"
	}
	return "exact"
}

// NormalizeArrangementScale normalizes arrangement density to "intimate", "band", or "orchestra".
func NormalizeArrangementScale(scale string) string {
	switch strings.ToLower(strings.TrimSpace(scale)) {
	case "orchestra", "orchestral", "symphonic", "full_orchestra":
		return "orchestra"
	case "band", "ensemble":
		return "band"
	default:
		return "intimate"
	}
}

// StripBracketTags removes ACE-Step structural bracket tags (e.g. [Verse], [Chorus], [Instrumental])
// so MusicCoCa style embeddings receive pure acoustic descriptors.
func StripBracketTags(raw string) string {
	s := bracketTagRe.ReplaceAllString(raw, " ")
	s = strings.NewReplacer("\r", " ", "\n", ", ").Replace(s)
	s = multiSpaceRe.ReplaceAllString(s, " ")
	s = multiCommaRe.ReplaceAllString(s, ", ")
	return strings.Trim(s, " ,.")
}

func arrangementRules(scale string) (paletteHint, captionDiscipline, sectionArcRule string) {
	switch NormalizeArrangementScale(scale) {
	case "orchestra":
		return "full orchestral sections separated across 4 non-overlapping frequency registers (strings, brass, woodwinds, concert percussion/harp)",
			"MUSICCOCA ORCHESTRAL CUES (FULL ORCHESTRA): Write concrete acoustic descriptors naming cohesive orchestral sections (strings, French horns, woodwinds, timpani, harp), playing articulation, concert hall acoustics, tempo feel, and dynamics — NEVER bracket tags or vocals.",
			"EVOLVING ORCHESTRAL ARC (segments[]): Build 4–7 stateful MRT2 segments (15–30s each) progressing naturally: quiet solo/low strings opening -> woodwind & string main theme -> brass & percussion swell -> full orchestral concert hall climax -> gentle resolving taper."
	case "band":
		return "4–6 cohesive band instruments separated across 4 non-overlapping frequency registers",
			"MUSICCOCA BAND CUES (FULL BAND 4–6): Write concrete acoustic descriptors naming bass anchor, chordal rhythm instrument, spotlight lead, tight drums/percussion, room/amp texture, and tempo feel — NEVER bracket tags or vocals.",
			"EVOLVING BAND ARC (segments[]): Build 4–7 stateful MRT2 segments (15–30s each) progressing naturally: sparse intro motif -> steady pocket main theme -> fuller rhythmic lift -> reflective breakdown -> warm resolving outro."
	default:
		return "2–4 intimate instruments separated across non-overlapping frequency slots",
			"MUSICCOCA INTIMATE CUES (SOLO/DUO/TRIO 2–4): Write concrete acoustic descriptors naming 2–4 close-miked instruments (e.g. felt piano, cello, fingerpicked acoustic guitar, upright bass), playing touch, wooden studio/room acoustics, and expressive tempo feel — NEVER bracket tags or vocals.",
			"EVOLVING INTIMATE ARC (segments[]): Build 3–6 stateful MRT2 segments (15–30s each) progressing gently: delicate solo opening -> warm harmonic accompaniment -> subtle melodic lift -> quiet intimate taper."
	}
}

// NormalizeTimesignature clamps time signatures to supported meter values ("4","3","6","2").
func NormalizeTimesignature(ts, fallback string) string {
	clean := strings.TrimSpace(ts)
	if idx := strings.IndexByte(clean, '/'); idx > 0 {
		clean = strings.TrimSpace(clean[:idx])
	}
	switch clean {
	case "2", "3", "4", "6":
		return clean
	}
	if fallback != "" && fallback != ts {
		return NormalizeTimesignature(fallback, "4")
	}
	return "4"
}

// NormalizeBPMOutliers folds half-time or double-time BPM readings (e.g. 60 vs 120) toward the sample consensus.
func NormalizeBPMOutliers(samples []model.SampleAnalysis) []model.SampleAnalysis {
	if len(samples) < 2 {
		return samples
	}
	var bpms []int
	for _, s := range samples {
		if s.BPM > 0 {
			bpms = append(bpms, s.BPM)
		}
	}
	if len(bpms) < 2 {
		return samples
	}
	med := medianInt(bpms, 100)
	out := append([]model.SampleAnalysis(nil), samples...)
	for i := range out {
		b := out[i].BPM
		if b <= 0 {
			continue
		}
		if absInt(b*2-med) <= 10 && b*2 <= 200 {
			out[i].BPM = b * 2
		} else if b%2 == 0 && absInt(b/2-med) <= 10 && b/2 >= 50 {
			out[i].BPM = b / 2
		}
	}
	return out
}

// ReconcileSamples clusters coherent multi-sample slices so divergent BPM/style slices don't clash.
func ReconcileSamples(samples []model.SampleAnalysis) (combinedCaption string, medianBPM int, domKey, domTS, domLang, cohesionNote string) {
	if len(samples) == 0 {
		return "", 100, "A Minor", "4", "", ""
	}
	samples = NormalizeBPMOutliers(samples)

	selected := samples
	var allBPMs []int
	for _, s := range samples {
		if s.BPM > 0 {
			allBPMs = append(allBPMs, s.BPM)
		}
	}
	if len(allBPMs) > 1 {
		minB, maxB := allBPMs[0], allBPMs[0]
		for _, b := range allBPMs[1:] {
			if b < minB {
				minB = b
			}
			if b > maxB {
				maxB = b
			}
		}
		if maxB-minB > 20 {
			var bestCluster []model.SampleAnalysis
			for _, anchor := range samples {
				if anchor.BPM <= 0 {
					continue
				}
				var cluster []model.SampleAnalysis
				for _, cand := range samples {
					if cand.BPM <= 0 || absInt(cand.BPM-anchor.BPM) <= 15 {
						cluster = append(cluster, cand)
					}
				}
				if len(cluster) > len(bestCluster) {
					bestCluster = cluster
				}
			}
			if len(bestCluster) > 0 && len(bestCluster) < len(samples) {
				selected = bestCluster
				cohesionNote = fmt.Sprintf(
					"Filtered %d divergent BPM sample(s) (range %d–%d BPM) to keep sonic DNA cohesive.",
					len(samples)-len(bestCluster), minB, maxB,
				)
			}
		}
	}

	var captions []string
	var bpms []int
	keyCounts := map[string]int{}
	tsCounts := map[string]int{}
	langCounts := map[string]int{}

	for _, s := range selected {
		if c := StripBracketTags(s.Caption); c != "" {
			captions = append(captions, c)
		}
		if s.BPM > 0 {
			bpms = append(bpms, s.BPM)
		}
		if k := strings.TrimSpace(s.Keyscale); k != "" {
			keyCounts[k]++
		}
		if ts := strings.TrimSpace(s.Timesignature); ts != "" {
			tsCounts[ts]++
		}
		if lang := strings.ToLower(strings.TrimSpace(s.Language)); lang != "" && lang != "unknown" {
			langCounts[lang]++
		}
	}
	return strings.Join(captions, ", "),
		medianInt(bpms, 100),
		topKey(keyCounts, "A Minor"),
		NormalizeTimesignature(topKey(tsCounts, "4"), "4"),
		topKey(langCounts, ""),
		cohesionNote
}

// AnalyzeReference extracts audio slices locally and analyzes them with Gemini (0 Colab credits).
func (p *Planner) AnalyzeReference(ctx context.Context, req model.ReferenceRequest) (*model.ReferenceAnalysis, error) {
	return p.AnalyzeReferenceWithProgress(ctx, req, nil)
}

// AnalyzeReferenceWithProgress extracts audio slices locally via FFmpeg/yt-dlp, compresses compact
// listening previews, and calls agy.exe (Gemini) locally to produce MusicCoCa-ready descriptors and MoodProfile.
func (p *Planner) AnalyzeReferenceWithProgress(
	ctx context.Context,
	req model.ReferenceRequest,
	onProgress func(pct float64, msg string),
) (*model.ReferenceAnalysis, error) {
	report := func(pct float64, msg string) {
		if onProgress != nil {
			onProgress(pct, msg)
		}
	}
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable for local reference audio analysis")
	}

	workDir := filepath.Join(p.cfg.OutputsDir, "_tmp", "reference_slices")
	autoSeg := req.AutoSegment == nil || *req.AutoSegment
	sampleSec := req.SampleSec
	if sampleSec <= 0 {
		sampleSec = 30
	}
	if sampleSec > 45 {
		sampleSec = 45
	}

	var ext *ExtractionResult
	var err error
	switch strings.ToLower(strings.TrimSpace(req.SourceType)) {
	case "youtube":
		if strings.TrimSpace(req.YouTubeURL) == "" {
			return nil, fmt.Errorf("youtube_url is required")
		}
		ext, err = p.extractor.ExtractYouTubeWithProgress(ctx, req.YouTubeURL, workDir, autoSeg, req.MultiSample, req.StartSec, sampleSec, req.SampleCount, report)
	case "file", "":
		if strings.TrimSpace(req.FilePath) == "" {
			return nil, fmt.Errorf("file_path is required")
		}
		report(22, "Extracting audio slices locally via FFmpeg...")
		ext, err = p.extractor.ExtractLocalWithMode(ctx, req.FilePath, workDir, autoSeg, req.MultiSample, req.StartSec, sampleSec, req.SampleCount)
	default:
		return nil, fmt.Errorf("unsupported source_type %q", req.SourceType)
	}
	if err != nil {
		return nil, err
	}
	if len(ext.Samples) == 0 {
		return nil, fmt.Errorf("no audio slices extracted from reference")
	}

	clipDir := filepath.Join(workDir, "_listen")
	_ = os.RemoveAll(clipDir)
	_ = os.MkdirAll(clipDir, 0o755)
	defer func() { _ = os.RemoveAll(clipDir) }()

	var clipDesc []string
	var dspHints []string
	dspBySlice := make([]*synth.DSPAnalyzeResponse, len(ext.Samples))

	for i, s := range ext.Samples {
		clipPath := s.AudioPath
		// Best-effort fast DSP ground-truth BPM/Key/Meter/Chords from local Python engine
		if p.synthClient != nil {
			if dsp, dErr := p.synthClient.DSPAnalyze(ctx, synth.DSPAnalyzeRequest{
				AudioPath: s.AudioPath,
			}); dErr == nil && dsp != nil && dsp.DetectedBPM > 0 {
				dspBySlice[i] = dsp
				hint := fmt.Sprintf("Slice %d DSP ground-truth: BPM=%d (exact %.1f), Key=%s (conf %.2f), Meter=%s",
					i+1, dsp.DetectedBPM, dsp.BPM, dsp.DetectedKey, dsp.KeyConfidence, dsp.Meter)
				if dsp.ChordSummary != "" {
					hint += fmt.Sprintf(", Chords=%s", dsp.ChordSummary)
				}
				dspHints = append(dspHints, hint)
			}
		}

		if p.cfg.FFmpegBin != "" {
			mp3Path := filepath.Join(clipDir, fmt.Sprintf("slice_%d.mp3", i+1))
			cmd := exec.CommandContext(ctx, p.cfg.FFmpegBin,
				"-y", "-hide_banner", "-loglevel", "error",
				"-t", "25",
				"-i", s.AudioPath,
				"-ac", "2", "-ar", "44100", "-b:a", "96k",
				mp3Path,
			)
			if cmd.Run() == nil {
				if st, stErr := os.Stat(mp3Path); stErr == nil && st.Size() > 1024 {
					clipPath = mp3Path
				}
			}
		}
		clipDesc = append(clipDesc, fmt.Sprintf("- %s (window=%s, start=%.1fs, dur=%.1fs)", clipPath, s.Window.Label, s.Window.StartSec, s.Window.DurationSec))
	}

	addDirs := []string{clipDir}
	if clipDir != workDir {
		addDirs = append(addDirs, workDir)
	}

	dspBlock := ""
	if len(dspHints) > 0 {
		dspBlock = "\n\nGROUND-TRUTH LOCAL DSP MEASUREMENTS (prefer these measured BPM/Key/Meter/Chords unless clearly half/double-time):\n- " + strings.Join(dspHints, "\n- ")
	}

	report(68, fmt.Sprintf("Listening to %d reference slice(s) locally via Gemini (0 Colab credits)...", len(ext.Samples)))
	p.bus.Progress("reference", "understand", 68, fmt.Sprintf("Listening to %d local audio slice(s) via %s (0 Colab credits)...", len(ext.Samples), p.agyClient.Model))

	prompt := fmt.Sprintf(`You are an expert instrumental music producer & acoustic analyst preparing style prompts for Google Magenta RealTime 2 (MusicCoCa).
LISTEN CAREFULLY to these extracted reference audio slices from %q:
%s%s

Return JSON strictly matching reference_audio_analysis.schema.json:
1. For each slice in samples[], report window_label, estimated bpm (integer), keyscale (e.g. "C minor"), timesignature ("4", "3", "6", or "2"), and a concise acoustic caption describing instruments, playing articulation, room/mic acoustics, tempo feel, and mix texture (NO vocal/lyric tags, NO [brackets]).
2. Compute consensus median_bpm, dominant_key, and timesignature across slices.
3. Write formatted_prompt (120-280 chars): a crisp, concrete MusicCoCa instrumental style prompt combining the instruments, playing style, room acoustics, rhythm/tempo feel, and dynamics. Zero vocals, zero narrative prose, zero [bracket] tags.
4. Populate mood_profile accurately (main_mood, genre_core, instrumentation, mix_texture, energy_level, tempo_bpm, key_family, time_of_day, visual_vibe, color_palette, forbidden_drifts).`,
		ext.SourceTitle,
		strings.Join(clipDesc, "\n"),
		dspBlock,
	)

	var parsed struct {
		FormattedPrompt string                 `json:"formatted_prompt"`
		MedianBPM       int                    `json:"median_bpm"`
		DominantKey     string                 `json:"dominant_key"`
		Timesignature   string                 `json:"timesignature"`
		Samples         []model.SampleAnalysis `json:"samples"`
		MoodProfile     model.AlbumMoodProfile `json:"mood_profile"`
	}
	if err := p.agyClient.RunJSON(ctx, prompt, "reference_audio_analysis.schema.json", addDirs, &parsed); err != nil {
		return nil, fmt.Errorf("local gemini audio analysis: %w", err)
	}

	samples := make([]model.SampleAnalysis, 0, len(ext.Samples))
	for i, s := range ext.Samples {
		sa := model.SampleAnalysis{
			WindowLabel:   s.Window.Label,
			StartSec:      s.Window.StartSec,
			DurationSec:   s.Window.DurationSec,
			AudioPath:     s.AudioPath,
			BPM:           parsed.MedianBPM,
			Keyscale:      parsed.DominantKey,
			Timesignature: parsed.Timesignature,
		}
		if i < len(parsed.Samples) {
			ps := parsed.Samples[i]
			if strings.TrimSpace(ps.WindowLabel) != "" {
				sa.WindowLabel = strings.TrimSpace(ps.WindowLabel)
			}
			sa.Caption = StripBracketTags(ps.Caption)
			if ps.BPM > 0 {
				sa.BPM = ps.BPM
			}
			if strings.TrimSpace(ps.Keyscale) != "" {
				sa.Keyscale = strings.TrimSpace(ps.Keyscale)
			}
			if strings.TrimSpace(ps.Timesignature) != "" {
				sa.Timesignature = NormalizeTimesignature(ps.Timesignature, "4")
			}
		}
		// Anchor with local DSP ground-truth BPM/Key/Meter when measured with good confidence
		if dsp := dspBySlice[i]; dsp != nil {
			if dsp.DetectedBPM >= 55 && dsp.DetectedBPM <= 185 {
				sa.BPM = dsp.DetectedBPM
			}
			if dsp.KeyConfidence >= 0.62 && strings.TrimSpace(dsp.DetectedKey) != "" {
				sa.Keyscale = formatHumanKeyName(dsp.DetectedKey)
			}
			if strings.TrimSpace(dsp.Meter) != "" {
				sa.Timesignature = NormalizeTimesignature(dsp.Meter, sa.Timesignature)
			}
		}
		samples = append(samples, sa)
	}

	samples = NormalizeBPMOutliers(samples)
	combinedCap, medBPM, domKey, domTS, _, cohesionNote := ReconcileSamples(samples)
	if fp := StripBracketTags(parsed.FormattedPrompt); fp != "" {
		combinedCap = TruncatePrompt(fp, 360)
	}
	if parsed.MedianBPM > 0 && len(samples) == 1 {
		medBPM = parsed.MedianBPM
	}
	if strings.TrimSpace(parsed.DominantKey) != "" && domKey == "A Minor" {
		domKey = strings.TrimSpace(parsed.DominantKey)
	}
	if strings.TrimSpace(parsed.Timesignature) != "" {
		domTS = NormalizeTimesignature(parsed.Timesignature, domTS)
	}

	prof := parsed.MoodProfile
	if prof.TempoBPM <= 0 {
		prof.TempoBPM = medBPM
	}
	if strings.TrimSpace(prof.KeyFamily) == "" {
		prof.KeyFamily = domKey
	}
	prof.Source = "audio_listen"

	out := &model.ReferenceAnalysis{
		SourceTitle:      ext.SourceTitle,
		TotalDuration:    ext.TotalDuration,
		Samples:          samples,
		CombinedCaption:  combinedCap,
		MedianBPM:        medBPM,
		DominantKey:      domKey,
		Timesignature:    domTS,
		CohesionNote:     cohesionNote,
		SegmentationNote: ext.SegmentationNote,
		MoodProfile:      &prof,
	}
	if _, hErr := p.SaveHistoryEntry(req, *out); hErr != nil {
		p.bus.Warnf("reference", "Could not save reference history: %v", hErr)
	}
	report(100, fmt.Sprintf("Analyzed %d slice(s) locally: ~%d BPM, %s", len(samples), out.MedianBPM, out.DominantKey))
	p.bus.Progress("reference", "understand", 100, fmt.Sprintf("Locally analyzed %d slice(s): ~%d BPM, %s (0 Colab credits)", len(samples), out.MedianBPM, out.DominantKey))
	return out, nil
}

func formatSonicBibleBlock(bible *model.AlbumMoodProfile, baseCaption string, medBPM int, domKey, scale string) string {
	if bible == nil && strings.TrimSpace(baseCaption) == "" {
		return ""
	}
	paletteHint, _, _ := arrangementRules(scale)
	var sb strings.Builder
	sb.WriteString("\nLOCKED ALBUM SONIC BIBLE (OBEY STRICTLY ON EVERY TRACK — ZERO MOOD DRIFT):\n")
	if bible != nil {
		if bible.MainMood != "" {
			fmt.Fprintf(&sb, "- Main Mood & Theme: %s\n", bible.MainMood)
		}
		if bible.GenreCore != "" {
			fmt.Fprintf(&sb, "- Core Genre Identity: %s\n", bible.GenreCore)
		}
		if len(bible.Instrumentation) > 0 {
			fmt.Fprintf(&sb, "- Core Instrumentation Palette (%s): %s\n", paletteHint, strings.Join(bible.Instrumentation, ", "))
		}
		if bible.MixTexture != "" {
			fmt.Fprintf(&sb, "- Mix & Production Texture: %s\n", bible.MixTexture)
		}
		if bible.EnergyLevel != "" {
			fmt.Fprintf(&sb, "- Energy & Listening Arc: %s\n", bible.EnergyLevel)
		}
		if bible.ForbiddenDrifts != "" {
			fmt.Fprintf(&sb, "- Forbidden Mood/Genre Drifts: %s\n", bible.ForbiddenDrifts)
		}
	}
	if strings.TrimSpace(baseCaption) != "" {
		fmt.Fprintf(&sb, "- Anchored Base Caption: %s\n", strings.TrimSpace(baseCaption))
	}
	fmt.Fprintf(&sb, "- Tight Tempo Band: %d BPM (+/- 6 BPM max)\n- Compatible Key Family around: %s\n", medBPM, domKey)
	return sb.String()
}

// NormalizeTrackSegments cleans MusicCoCa style cues and scales segment durations so they sum cleanly to totalDur.
func NormalizeTrackSegments(segments []model.TrackSegment, fallbackStyle string, totalDur float64) []model.TrackSegment {
	if totalDur < 6 {
		totalDur = 6
	}
	fallback := StripBracketTags(fallbackStyle)
	if fallback == "" {
		fallback = "warm acoustic instrumental, clean wooden studio acoustics, steady expressive feel"
	}

	var cleaned []model.TrackSegment
	for _, seg := range segments {
		st := StripBracketTags(seg.Style)
		if st == "" {
			st = fallback
		}
		d := seg.DurationSec
		if d < 6 {
			d = 15
		}
		cleaned = append(cleaned, model.TrackSegment{
			Label:        strings.TrimSpace(seg.Label),
			Style:        TruncatePrompt(st, 280),
			DurationSec:  d,
			CFGMusicCoCa: seg.CFGMusicCoCa,
			Temperature:  seg.Temperature,
			TopK:         seg.TopK,
		})
	}

	if len(cleaned) == 0 {
		// Default 3-part arc when caller/LLM omitted segments.
		intro := math.Max(6, math.Round(totalDur*0.25))
		mid := math.Max(6, math.Round(totalDur*0.50))
		outro := math.Max(6, totalDur-intro-mid)
		if outro < 6 {
			return []model.TrackSegment{{Label: "Full Piece", Style: TruncatePrompt(fallback, 280), DurationSec: math.Round(totalDur)}}
		}
		return []model.TrackSegment{
			{Label: "Intro", Style: TruncatePrompt("sparse gentle opening, "+fallback, 280), DurationSec: intro},
			{Label: "Main Theme", Style: TruncatePrompt(fallback+", fuller harmonic presence", 280), DurationSec: mid},
			{Label: "Outro", Style: TruncatePrompt("soft resolving taper, "+fallback, 280), DurationSec: outro},
		}
	}

	sum := 0.0
	for _, s := range cleaned {
		sum += s.DurationSec
	}
	if sum <= 0 {
		sum = totalDur
	}
	scale := totalDur / sum
	running := 0.0
	for i := range cleaned {
		if i == len(cleaned)-1 {
			rem := math.Round((totalDur-running)*10) / 10
			if rem < 4 {
				rem = 4
			}
			cleaned[i].DurationSec = rem
		} else {
			d := math.Round(cleaned[i].DurationSec*scale*10) / 10
			if d < 6 {
				d = 6
			}
			cleaned[i].DurationSec = d
			running += d
		}
		if cleaned[i].Label == "" {
			cleaned[i].Label = fmt.Sprintf("Section %d", i+1)
		}
	}
	return cleaned
}

// PlanAlbum calls agy.exe to plan 1..100 mood-consistent instrumental Magenta RealTime 2 tracks
// with evolving multi-section SegmentSpecs (15-30s each) and a locked Sonic Bible.
func (p *Planner) PlanAlbum(ctx context.Context, req PlanRequest) (*model.AlbumPlan, error) {
	if req.TrackCount <= 0 {
		req.TrackCount = 6
	}
	if req.TrackCount > maxAlbumTracks {
		req.TrackCount = maxAlbumTracks
	}
	if req.DurationSec <= 0 {
		req.DurationSec = 180
	}
	if req.DurationSec < 10 {
		req.DurationSec = 10
	}
	if req.DurationSec > 600 {
		req.DurationSec = 600
	}
	durMode := NormalizeDurationMode(req.DurationMode)
	arrScale := NormalizeArrangementScale(req.ArrangementScale)
	paletteHint, captionDiscipline, sectionArcRule := arrangementRules(arrScale)
	baseTS := NormalizeTimesignature(req.Timesignature, req.Analysis.Timesignature)

	albumHint := strings.TrimSpace(req.AlbumName)
	if albumHint == "" {
		albumHint = req.Analysis.SourceTitle
	}
	if albumHint == "" {
		albumHint = "Inspired Sessions"
	}

	var sampleBlock strings.Builder
	if strings.TrimSpace(req.CustomPrompt) != "" {
		sampleBlock.WriteString("Primary edited sonic prompt:\n")
		sampleBlock.WriteString(StripBracketTags(req.CustomPrompt))
		sampleBlock.WriteString("\n")
	} else if strings.TrimSpace(req.Analysis.CombinedCaption) != "" {
		sampleBlock.WriteString("Primary sonic DNA prompt:\n")
		sampleBlock.WriteString(StripBracketTags(req.Analysis.CombinedCaption))
		sampleBlock.WriteString("\n")
	}
	if req.Analysis.CohesionNote != "" {
		fmt.Fprintf(&sampleBlock, "Note: %s\n", req.Analysis.CohesionNote)
	}
	for _, s := range req.Analysis.Samples {
		fmt.Fprintf(&sampleBlock, "- [%s | BPM=%d | Key=%s | TS=%s]: %s\n", s.WindowLabel, s.BPM, s.Keyscale, s.Timesignature, StripBracketTags(s.Caption))
	}

	durInstruction := fmt.Sprintf("8. Set duration_sec to EXACTLY %.0f on every track, and ensure each track's segments[].duration_sec values sum to %.0f.", req.DurationSec, req.DurationSec)
	if durMode == "minimal" {
		maxNatural := req.DurationSec + 45
		if maxNatural > 480 {
			maxNatural = 480
		}
		if maxNatural < req.DurationSec {
			maxNatural = req.DurationSec
		}
		durInstruction = fmt.Sprintf("8. Set duration_sec for each track between %.0f and %.0f seconds (minimal mode — never less than %.0f), and ensure each track's segments[].duration_sec values sum to that track's duration_sec.", req.DurationSec, maxNatural, req.DurationSec)
	}

	startNum := req.StartTrackNumber
	if startNum <= 1 {
		startNum = 1
	}

	var merged model.AlbumPlan
	if req.Analysis.MoodProfile != nil {
		cp := *req.Analysis.MoodProfile
		merged.MoodProfile = &cp
	}

	usedTitles := make([]string, 0, req.TrackCount+len(req.ExistingTrackTitles))
	seenTitles := map[string]bool{}
	for _, t := range req.ExistingTrackTitles {
		clean := strings.TrimSpace(t)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if !seenTitles[key] {
			seenTitles[key] = true
			usedTitles = append(usedTitles, clean)
		}
	}

	runBatch := func(batchCount int, startIdx, endIdx int, pct float64) error {
		avoidBlock := ""
		if len(usedTitles) > 0 {
			recent := usedTitles
			if len(recent) > 40 {
				recent = recent[len(recent)-40:]
			}
			avoidBlock = fmt.Sprintf("\n- Already-planned or existing album track titles (DO NOT repeat or closely paraphrase any of these): %s", strings.Join(recent, ", "))
		}
		bibleBlock := formatSonicBibleBlock(merged.MoodProfile, merged.CleanedBaseCaption, req.Analysis.MedianBPM, req.Analysis.DominantKey, arrScale)
		absStart := startNum + startIdx - 1
		absEnd := startNum + endIdx - 1
		absTotal := startNum + req.TrackCount - 1

		prompt := fmt.Sprintf(`You are an expert instrumental music producer & arranger authoring multi-section blueprints for a Local ABC 2.1 Ambient Jazz & Band Synthesizer (multi-voice SFZ + FluidSynth GM instrumental renderer).
Analyze these reference sonic descriptions:
Source title: %q
Reference BPM: %d
Dominant Key: %q
Time signature: %q/4
Reference samples:
%s%s

User customization:
- Target album name: %q
- Batch slice: planning album tracks #%d–#%d (out of %d total album tracks; return EXACTLY %d new tracks in tracks[])
- Target track duration (seconds): %.0f (%s mode)
- Arrangement scale: %q (%s)
- Mood / arrangement direction (interpret as the MAIN MOOD anchor): %q
- Genre fusion focus: %q
- %s%s

Strict Pure-Instrumental Arrangement Requirements:
1. All tracks are 100%% INSTRUMENTAL. NEVER include vocals, singing, choir, voice, lyrics, or [bracketed] structural tags anywhere in captions or segments.
2. Lock mood_profile (the album's Sonic Bible: main_mood, genre_core, %s, mix_texture, energy_level, tempo_bpm, key_family, time_of_day, visual_vibe, color_palette, forbidden_drifts) fusing the reference DNA with the user's mood/fusion direction.
3. Produce cleaned_base_caption (120–280 chars) capturing that ONE locked sonic identity and ensemble instrumentation.
4. Produce EXACTLY %d distinct tracks in tracks[] that belong to ONE cohesive album (same studio acoustics, ensemble palette, mix texture, and mood).
5. Each track title must be evocative and clean (2–5 words, no numbering prefixes, no filename extensions).
6. %s Each track caption MUST be 140–280 characters of concrete instrumentation + playing articulation + acoustic room feel + tempo feel + harmonic color.
7. Populate segments[] on EVERY track with 3–7 evolving sections (15–30 seconds each for long tracks) so the ABC composer builds a genuine musical arc (e.g. "Intro", "Main Theme", "Development", "Climax", "Outro") with concrete harmonic/instrumental cues and duration_sec.
%s`,
			req.Analysis.SourceTitle,
			req.Analysis.MedianBPM,
			req.Analysis.DominantKey,
			baseTS,
			sampleBlock.String(),
			bibleBlock,
			albumHint,
			absStart, absEnd, absTotal, batchCount,
			req.DurationSec, durMode,
			arrScale, paletteHint,
			req.MoodTweak,
			req.GenreFusion,
			sectionArcRule,
			avoidBlock,
			paletteHint,
			batchCount,
			captionDiscipline,
			durInstruction,
		)

		var batch model.AlbumPlan
		p.bus.Progress("reference", "plan_album", pct, fmt.Sprintf("Planning tracks %d-%d of %d via %s...", startIdx, endIdx, req.TrackCount, p.agyClient.Model))
		if err := p.agyClient.RunJSON(ctx, prompt, "album_plan.schema.json", nil, &batch); err != nil {
			return err
		}
		if merged.AlbumTitle == "" {
			merged.AlbumTitle = batch.AlbumTitle
		}
		if merged.GenreSummary == "" {
			merged.GenreSummary = batch.GenreSummary
		}
		if merged.CleanedBaseCaption == "" {
			merged.CleanedBaseCaption = batch.CleanedBaseCaption
		}
		if batch.MoodProfile != nil && strings.TrimSpace(batch.MoodProfile.MainMood) != "" && (merged.MoodProfile == nil || merged.MoodProfile.Source != "step_c_plan") {
			cp := *batch.MoodProfile
			if cp.TempoBPM <= 0 {
				cp.TempoBPM = req.Analysis.MedianBPM
			}
			if cp.KeyFamily == "" {
				cp.KeyFamily = req.Analysis.DominantKey
			}
			cp.Source = "step_c_plan"
			merged.MoodProfile = &cp
		}
		for _, tr := range batch.Tracks {
			key := strings.ToLower(strings.TrimSpace(tr.Title))
			if key != "" && seenTitles[key] {
				tr.Title = fmt.Sprintf("%s II", tr.Title)
			}
			if strings.TrimSpace(tr.Title) != "" {
				seenTitles[strings.ToLower(strings.TrimSpace(tr.Title))] = true
				usedTitles = append(usedTitles, tr.Title)
			}
			merged.Tracks = append(merged.Tracks, tr)
			if len(merged.Tracks) >= req.TrackCount {
				break
			}
		}
		return nil
	}

	remaining := req.TrackCount
	for len(merged.Tracks) < req.TrackCount {
		remaining = req.TrackCount - len(merged.Tracks)
		batchSize := remaining
		if batchSize > planChunkSize {
			batchSize = planChunkSize
		}
		startIdx := len(merged.Tracks) + 1
		endIdx := startIdx + batchSize - 1
		pct := float64(startIdx-1) / float64(maxInt(1, req.TrackCount)) * 90.0
		if pct < 8 {
			pct = 8
		}
		if err := runBatch(batchSize, startIdx, endIdx, pct); err != nil {
			return nil, err
		}
		if len(merged.Tracks) == startIdx-1 {
			break
		}
		if remaining <= planChunkSize && len(merged.Tracks) < req.TrackCount {
			deficit := req.TrackCount - len(merged.Tracks)
			if err := runBatch(deficit, len(merged.Tracks)+1, req.TrackCount, 92); err != nil {
				return nil, err
			}
			break
		}
	}

	if len(merged.Tracks) > req.TrackCount {
		merged.Tracks = merged.Tracks[:req.TrackCount]
	}

	if strings.TrimSpace(req.AlbumName) != "" {
		merged.AlbumTitle = strings.TrimSpace(req.AlbumName)
	} else if strings.TrimSpace(merged.AlbumTitle) == "" {
		merged.AlbumTitle = albumHint
	}
	merged.DurationMode = durMode
	merged.Timesignature = baseTS
	merged.ArrangementScale = arrScale
	merged.StartTrackNumber = startNum
	merged.CleanedBaseCaption = TruncatePrompt(StripBracketTags(merged.CleanedBaseCaption), 420)
	if merged.MoodProfile == nil {
		merged.MoodProfile = &model.AlbumMoodProfile{
			MainMood:   firstNonEmpty(req.MoodTweak, merged.GenreSummary, merged.AlbumTitle),
			GenreCore:  firstNonEmpty(req.GenreFusion, merged.GenreSummary, "Instrumental"),
			MixTexture: merged.CleanedBaseCaption,
			TempoBPM:   req.Analysis.MedianBPM,
			KeyFamily:  req.Analysis.DominantKey,
			Source:     "step_c_plan",
		}
	}
	for i := range merged.Tracks {
		merged.Tracks[i].Caption = TruncatePrompt(StripBracketTags(merged.Tracks[i].Caption), 420)
		merged.Tracks[i].DurationMode = durMode
		merged.Tracks[i].Timesignature = NormalizeTimesignature(merged.Tracks[i].Timesignature, baseTS)
		merged.Tracks[i].ArrangementScale = arrScale
		merged.Tracks[i].Instrumental = true
		merged.Tracks[i].DurationSec = EnforceTrackDuration(merged.Tracks[i].DurationSec, req.DurationSec, durMode)
		merged.Tracks[i].Segments = NormalizeTrackSegments(merged.Tracks[i].Segments, merged.Tracks[i].Caption, merged.Tracks[i].DurationSec)
	}
	p.bus.Progress("reference", "plan_album", 100, fmt.Sprintf("Planned album %q with %d ABC multi-section tracks (%s %.0fs)", merged.AlbumTitle, len(merged.Tracks), durMode, req.DurationSec))
	return &merged, nil
}

// ABCCompositionResult holds structured output returned by agy.exe or hybrid ONNX+DSP transcription.
type ABCCompositionResult struct {
	Title           string                    `json:"title"`
	ABC             string                    `json:"abc"`
	MasteringPreset string                    `json:"mastering_preset"`
	DetectedBPM     int                       `json:"detected_bpm"`
	DetectedKey     string                    `json:"detected_key"`
	Meter           string                    `json:"meter,omitempty"`
	MoodSummary     string                    `json:"mood_summary"`
	Instruments     []string                  `json:"instruments"`
	Notes           string                    `json:"notes"`
	ChordSummary    string                    `json:"chord_summary,omitempty"`
	Sections        []synth.TranscribeSection `json:"sections,omitempty"`
	ModeUsed        string                    `json:"mode_used,omitempty"`
	CacheHit        bool                      `json:"cache_hit,omitempty"`
	ElapsedSec      float64                   `json:"elapsed_sec,omitempty"`
	Accuracy        *synth.AccuracyMetrics    `json:"accuracy,omitempty"`
}

// TranscriptionEnrichment holds the fast Gemini post-pass output (smart SFZ assignment, preset, mood & sections).
type TranscriptionEnrichment struct {
	Title            string `json:"title"`
	MoodSummary      string `json:"mood_summary"`
	MasteringPreset  string `json:"mastering_preset"`
	VoiceAssignments []struct {
		TrackID int     `json:"track_id"`
		Name    string  `json:"name"`
		SoundID string  `json:"sound_id"`
		GainDB  float64 `json:"gain_db"`
		Pan     float64 `json:"pan"`
	} `json:"voice_assignments"`
	SectionLabels []struct {
		Bar   int    `json:"bar"`
		Label string `json:"label"`
	} `json:"section_labels"`
	Notes string `json:"notes"`
}

// RearrangeRequest configures transforming an existing ABC song into a new mood, instrumentation, and arrangement.
type RearrangeRequest struct {
	SourceABC          string   `json:"source_abc"`
	Title              string   `json:"title,omitempty"`
	MoodAlteration     string   `json:"mood_alteration"`
	TargetInstruments  []string `json:"target_instruments,omitempty"`
	ArrangementStyle   string   `json:"arrangement_style,omitempty"`
	Richness           string   `json:"richness,omitempty"`
	TargetKey          string   `json:"target_key,omitempty"`
	TargetBPM          int      `json:"target_bpm,omitempty"`
	TimeSignature      string   `json:"time_signature,omitempty"`
	MasteringPreset    string   `json:"mastering_preset,omitempty"`
	CustomInstructions string   `json:"custom_instructions,omitempty"`
	DirectPrompt       string   `json:"direct_prompt,omitempty"`
	PreserveMelody     bool     `json:"preserve_melody,omitempty"`
	MinDurationSec     float64  `json:"min_duration_sec,omitempty"`
}

// GenerateABCRequest configures composing a brand-new multi-voice ABC 2.1 piece from a custom prompt.
type GenerateABCRequest struct {
	Prompt            string   `json:"prompt"`
	Title             string   `json:"title,omitempty"`
	ArrangementStyle  string   `json:"arrangement_style,omitempty"`
	Richness          string   `json:"richness,omitempty"`
	TargetInstruments []string `json:"target_instruments,omitempty"`
	TargetKey         string   `json:"target_key,omitempty"`
	TargetBPM         int      `json:"target_bpm,omitempty"`
	TimeSignature     string   `json:"time_signature,omitempty"`
	MasteringPreset   string   `json:"mastering_preset,omitempty"`
	MinDurationSec    float64  `json:"min_duration_sec,omitempty"`
	SkipHarmonicPlan  bool     `json:"skip_harmonic_plan,omitempty"`
}

// RefineABCRequest configures iteratively modifying or enriching an existing ABC 2.1 score from a user prompt.
type RefineABCRequest struct {
	CurrentABC        string   `json:"current_abc"`
	Instruction       string   `json:"instruction"`
	Title             string   `json:"title,omitempty"`
	ArrangementStyle  string   `json:"arrangement_style,omitempty"`
	Richness          string   `json:"richness,omitempty"`
	TargetInstruments []string `json:"target_instruments,omitempty"`
	TargetKey         string   `json:"target_key,omitempty"`
	TargetBPM         int      `json:"target_bpm,omitempty"`
	TimeSignature     string   `json:"time_signature,omitempty"`
	MasteringPreset   string   `json:"mastering_preset,omitempty"`
	MinDurationSec    float64  `json:"min_duration_sec,omitempty"`
	PreserveMelody    *bool    `json:"preserve_melody,omitempty"`
}

const abcSyntaxRules = `Strict ABC 2.1 & abc2midi Rules (MUST compile with zero errors):
1. Include valid headers in order:
   X:1
   T:<Title>
   M:<meter e.g. 4/4, 3/4, 12/8>
   L:1/8
   Q:<beat>=<bpm e.g. 1/4=72 or 3/8=58>
   V:<VoiceId> name="<Instrument Name>" clef=<treble|treble-8|bass>
   ... (declare ALL voices before K:)
   K:<Key e.g. Dm, C, F, Am, Bb, G>
2. CRITICAL: Do NOT put ANY blank lines anywhere after K:. Join [V:...] voice blocks directly on adjacent lines (single newlines only), because blank lines terminate a tune in abc2midi and drop trailing voices.
3. After K:, start each voice block with [V:<VoiceId>] followed on the next line by %%MIDI program <0..127>.
   NAME EVERY VOICE DESCRIPTIVELY in its V: header (e.g. name="Felt Piano", "Rhodes", "Brush Kit", "Muted Trumpet", "Nylon Guitar", "Cello Section", "Pizzicato Strings", "Upright Bass") — the renderer picks real sampled instruments from these name keywords.
   ` + installedInstrumentPalette + `
   Drums: declare V:Drums name="Brush Kit|Jazz Kit|Studio Kit|Lo-Fi Kit|Electronic Kit" clef=perc before K:, and inside [V:Drums] write exactly:
     K:C clef=perc
     %%MIDI channel 10
     %%MIDI program 40   (40 for brushes, otherwise 0)
     %%MIDI drummap C 36
     %%MIDI drummap D 38
     %%MIDI drummap E 37
     %%MIDI drummap F 42
     %%MIDI drummap A 46
     %%MIDI drummap G 51
     %%MIDI drummap B 49
     %%MIDI drummap a 44
     %%MIDI drummap e 50
     %%MIDI drummap b 45
     %%MIDI drummap c 20
     %%MIDI drummap d 21
     %%MIDI drummap f 22
     %%MIDI drummap g 23
   Letters: C kick, D snare/brush slap, E cross-stick, F closed hat, A open hat, G ride, B crash, a pedal hat, e high tom, b low tom; GHOST strokes (rendered very soft): c feathered kick, d ghost snare, f soft hat, g ride tap.
   Swing groove bar: [Gc]2 [Ga]G [Gc]d [Ga][Gd] |  Fill bar: [Gc]2 [Ga]d (3ddD (3DdD | then B crash on the next downbeat.
4. Dynamics, Expression & Register Separation (for rich multi-velocity SFZ playback):
   - Use ABC dynamic/crescendo markings across sections & phrase peaks: !pp!, !p!, !mp!, !mf!, !f!, !<(! ... !<)!, !>(! ... !>)!
   - Separate pitch registers cleanly: Bass in low octave (, / ,,), Comping/Chords in middle register (C..c), Lead Melody in upper-mid (G..g), Counter-Melody weaving in during melody rests (call-and-response).
   - Mark musical sections with ABC comments like % --- Intro (Bar 1) ---, % --- Main Theme A (Bar 5) ---, % --- Bridge / Development (Bar 13) ---, % --- Climax (Bar 21) ---, % --- Outro (Bar 29) ---.
5. Every bar in every voice MUST have exact rhythmic duration matching M: and L: (count eighth notes carefully; fill rests with zN or xN).
6. Use rich extended ABC chords like [FAce]4 or [D,A,FAce]6, valid ties with -, valid slurs with (...), and end the final bar of every voice cleanly with |].
   Tempo changes: inline [Q:1/4=NN] at section starts in the FIRST voice only.
7. Never put markdown fences, explanatory prose outside ABC, or undefined voice IDs.`

const abcCompositionCraft = `HUMAN COMPOSITION CRAFT (what separates a composed score from a generated one — follow all of it):
A. HARMONY & VOICE LEADING
- Follow the HARMONIC & FORM CONTRACT when given; otherwise plan a functional chord chart first (ii-V-I, secondary dominants, tritone subs, borrowed iv/bVI/bVII, deceptive cadences, one key-centre shift in the Bridge). Re-harmonize repeated A sections instead of copying them.
- Voice-lead every change: keep common tones, move other voices by step (max a 3rd). Never repeat the identical voicing in consecutive bars; never move all chord tones in parallel.
- Idiomatic layering per instrument: Piano/Rhodes = LH shell (root-7 or 3-7) + RH 3-4 note upper structure (9/11/13), rootless A/B voicings around middle C; Guitar = 3-4 note drop-2 voicings above the bass; Strings/Pads = sustained guide tones (3rds & 7ths) with suspensions resolving 4-3 / 9-8; no close-position chords below C, (muddy).
B. MELODY & PHRASING
- Build the melody from one 2-bar motif and develop it (sequence, inversion, rhythmic displacement, augmentation); one high-note climax per section.
- Vary phrase lengths (2, 3, 4, 6 bars); start phrases on pickups/off-beats as often as on beat 1; end phrases with held notes and real rests.
- Mix rhythmic values in every phrase: dotted rhythms, syncopations tied across beat and barline, triplets (3, grace notes {g}; avoid long runs of equal eighth notes.
- The counter-melody answers in the lead's rests (call-and-response) and never doubles the lead rhythm.
C. RHYTHM SECTION
- Bass: walking or 2-feel lines landing on root/3rd on beat 1, with chromatic or scale approach notes right before each chord change; vary the rhythm every 2-4 bars.
- Comping: rhythmic anticipated hits (on the "and" of 2 or 4, tied over the barline) with rests; change the comping pattern every section.
- Drums: time-keeper (ride G or hat F) + backbeat + feathered kick PLUS ghost notes (d, f, g, c) between main strokes. A 1-bar fill at the end of every 4- or 8-bar phrase; crash B on the next downbeat. No two adjacent 4-bar groove blocks may be identical.
D. FORM, TEMPO & DYNAMICS
- Each section gets its own texture (who plays, register, density): sparse Intro, theme, lifted Bridge, fullest Climax, thinned Outro.
- Tempo: inline [Q:1/4=NN] (or [Q:3/8=NN] in 6/8) at section starts in the FIRST voice only — slightly slower Intro, +2-4 BPM in the Climax, slower Outro. The renderer adds smooth ritardandos and phrase breathing automatically.
- Groove: directly after K: write the comment line % groove: swing=0.62 (0.58-0.66 for jazz/swing/lo-fi/neo-soul/shuffle; 0.50 for straight feels such as bossa, classical, cinematic, post-rock, waltz).
- Dynamics: mark every section (!pp! .. !f!) and shape phrase peaks with !<(! !<)! / !>(! !>)!.
- Never use quoted chord symbols ("Gm7") in the music; if you want to track harmony, use % comment lines.`

const abcExampleScore = `REFERENCE EXCERPT (style of writing only — do not copy):
X:1
T:Example
M:4/4
L:1/8
Q:1/4=92
V:Lead name="Tenor Sax" clef=treble
V:Keys name="Rhodes" clef=treble
V:Bass name="Upright Bass" clef=bass
V:Drums name="Brush Kit" clef=perc
K:F
% groove: swing=0.62
[V:Lead]
%%MIDI program 66
!mp! z3 A- A2 GF | {B}c3 A- A2 z2 | z G A_B c2 (3_BAG | F6 z2 |]
[V:Keys]
%%MIDI program 4
% | Gm9 | C13 | Fmaj9 | D7#9 |
z2 [FA_Bd]3 z [EA_Bd]2- | [EA_Bd]2 z2 z [EA_Bd] z [EGAc]- | [EGAc]4 z [EGAc] z [^Fcf]- | [^Fcf]3 z z4 |]
[V:Bass]
%%MIDI program 32
G,,2 B,,2 D,2 _D,2 | C,2 E,2 G,2 E,2 | F,,2 A,,2 C,2 ^C,2 | D,2 ^F,2 A,2 _A,2 |]
[V:Drums]
K:C clef=perc
%%MIDI channel 10
%%MIDI program 40
%%MIDI drummap C 36
%%MIDI drummap D 38
%%MIDI drummap E 37
%%MIDI drummap F 42
%%MIDI drummap A 46
%%MIDI drummap G 51
%%MIDI drummap B 49
%%MIDI drummap a 44
%%MIDI drummap e 50
%%MIDI drummap b 45
%%MIDI drummap c 20
%%MIDI drummap d 21
%%MIDI drummap f 22
%%MIDI drummap g 23
[Gc]2 [Ga]G [Gc]d [Ga]G | [Gc]2 [Gad]G [Gc]2 [Ga]d | [Gc]2 [Ga]G [Gc]d [Ga][Gd] | [Gc]2 [Ga]d (3ddD (3DdD |]`

func normalizeRichness(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "intimate":
		return "intimate"
	case "lush", "symphonic", "dense":
		return "lush"
	default:
		return "rich"
	}
}

func arrangementStyleBlueprint(style, richness string) string {
	st := strings.TrimSpace(style)
	if st == "" {
		st = "Ambient Jazz Quintet"
	}
	r := normalizeRichness(richness)

	var densityGuide string
	switch r {
	case "intimate":
		densityGuide = "DENSITY = INTIMATE (2–4 voices): Leave generous acoustic breathing room; pair one expressive lead voice with warm sparse comping and an anchored bass/low voice, shifting gently from !pp! to !mf!."
	case "lush":
		densityGuide = "DENSITY = LUSH / SYMPHONIC (5–7 voices): Build a full multi-layered arrangement with Lead Melody, an active Obbligato Counter-Melody answering phrases, Split/Voiced Chordal Harmony (e.g. 9th/11th/13th rootless voicings or two-hand split), Sustained Pad/Strings swell on long tones, Anchored Moving Bass, and subtle Rhythm/Percussion (with %%MIDI drummap if percussive). Use secondary dominants/chromatic passing chords and clear dynamic contrast (!p! Intro -> !mp! Theme -> !mf! Bridge -> !f! Climax -> !pp! Outro)."
	default:
		densityGuide = "DENSITY = RICH ENSEMBLE (4–5 voices): Pair an expressive Lead voice with an answering Counter-Melody or fill instrument, colorful extended chordal comping (maj9, m9, 13th, sus4->3), a musical Bass line (walking or pedal-to-stepwise), and tasteful textural percussion or sustained pad. Shape a clear dynamic arc across sections (!p! -> !mp! -> !mf!/!f! -> !pp!)."
	}

	var styleGuide string
	switch strings.ToLower(st) {
	case "ambient jazz quintet":
		styleGuide = "STYLE BLUEPRINT (Ambient Jazz Quintet): Featured Lead (Tenor Sax prog 66 or Trumpet/Flute), sparkling Guitar arpeggio fills (prog 26) answering in the rests, Vibraphone bell voicings (prog 11), warm Rhodes rootless 9th/13th comping (prog 4), Upright Bass walking/half-time pocket (prog 32), plus optional gentle brush drums."
	case "cinematic chamber orchestra":
		styleGuide = "STYLE BLUEPRINT (Cinematic Chamber Orchestra): Expressive Flute (prog 73) or Violin (prog 40) singing theme, contrasting Violin/String Ensemble sustained swells (prog 48) with !<(! !<)! crescendos, contrapuntal Cello inner counter-melody (prog 42, clef=bass), and Acoustic Grand Piano arpeggiated harmonic bed (prog 0). Use suspension-resolution harmony and broad film-score dynamic arcs."
	case "cozy jazz trio":
		styleGuide = "STYLE BLUEPRINT (Cozy Jazz Trio): Warm Electric Piano / Rhodes (prog 4) or Grand Piano (prog 0) carrying both lyrical melody + rich shell/9th left-hand voicings, singing Upright Bass walking/two-feel (prog 32), and soft brushed Jazz Drums (clef=perc with %%MIDI drummap riding G with ghost snare d and feathered kick c)."
	case "midnight noir jazz quartet":
		styleGuide = "STYLE BLUEPRINT (Midnight Noir Jazz Quartet): Smoky Tenor Sax (prog 66) with wide phrase spaces and chromatic blues/minor-9th inflections, dark Electric Piano minor-major7/min9 voicings (prog 4), moody slow-walking Upright Bass (prog 32), and sparse rimshot/brush ride Jazz Drums."
	case "neo-soul / r&b keys & horns":
		styleGuide = "STYLE BLUEPRINT (Neo-Soul / R&B Keys & Horns): Syncopated 16th/8th Rhodes EP (prog 4) with lush maj9/m11/add13 planing chords, laid-back pocket Bass (prog 33 or 32) with chromatic approach pickups, clean Jazz Guitar chordal/double-stop licks (prog 26), and soulful Tenor Sax (prog 66) call-and-response hooks with tight drums."
	case "bossa nova lounge":
		styleGuide = "STYLE BLUEPRINT (Bossa Nova Lounge): Gentle syncopated clave-inspired Nylon/Jazz Guitar (prog 24 or 26) or Rhodes (prog 4) comping anticipated chord hits on the 'and' of 2 & 4, melodic Flute (prog 73) or Sax (prog 66) floating smoothly over the barline, root-fifth-approach Bass (prog 32), and light brush/shaker groove."
	case "ghibli / anime orchestral waltz":
		styleGuide = "STYLE BLUEPRINT (Ghibli / Anime Orchestral Waltz): Lilting 3/4 or 6/8 Nostalgic lyrical melody on Flute (prog 73) or Violin (prog 40), warm Piano (prog 0) oom-pah-pah broken arpeggios, Cello (prog 42) warm counterline on beat 2–3, and String Ensemble (prog 48) lush IVmaj7–iv6–I nostalgic harmonic swells."
	case "intimate solo piano (2-hand)":
		styleGuide = "STYLE BLUEPRINT (Intimate Solo Piano 2-Hand): Split into two coordinated Piano voices (both %%MIDI program 0): V:PianoRH (clef=treble) with lyrical upper-register melody + inner harmony notes, and V:PianoLH (clef=bass) with rolling 10th arpeggios, pedal tones, and warm open bass voicings. Craft delicate !pp! to !mf! rubato-like phrasing."
	case "lo-fi chillhop tape ensemble":
		styleGuide = "STYLE BLUEPRINT (Lo-Fi Chillhop Tape Ensemble): Dusty warm Rhodes EP (prog 4) playing nostalgic m9/maj7 voicings, sparse mellow Jazz Guitar top-line embellishments (prog 26), deep warm sub-register Bass (prog 32), and swung laid-back boom-bap/brush drum pocket."
	case "baroque / classical counterpoint":
		styleGuide = "STYLE BLUEPRINT (Baroque / Classical Counterpoint): Independent contrapuntal voices (Flute 73, Violin 40, Cello 42, Harpsichord/Piano 6 or 0) intertwining with melodic imitation, passing-tone sequences, circle-of-fifths modulations, and clean rhythmic complementarity rather than static block chords."
	case "post-rock / cinematic ambient":
		styleGuide = "STYLE BLUEPRINT (Post-Rock / Cinematic Ambient): Shimmering delayed clean Electric Guitar arpeggio ostinatos (prog 26/27), warm String Ensemble & Pad swells (prog 48/89), gradual crescendo architecture from fragile !pp! solo motif up to an emotional !f! wall-of-sound climax with driving drums/bass, then quiet fade."
	default:
		styleGuide = fmt.Sprintf("STYLE BLUEPRINT (%s): Assign distinct, complementary voice roles (Lead, Counter-Melody, Extended Harmony Comping, Bass Anchor, and optional Percussion) with call-and-response phrasing and expressive section contrast.", st)
	}

	return styleGuide + "\n" + densityGuide
}

func masteringPresetFromScale(scale string) string {
	switch NormalizeArrangementScale(scale) {
	case "orchestra":
		return "cinematic_hall"
	case "intimate":
		return "intimate_room"
	default:
		return "jazz_club"
	}
}

// ComposeTrackABC asks agy (Gemini) to compose a multi-voice ABC 2.1 score for one planned AlbumTrackSpec.
// If prevABC and prevErr are non-empty, Gemini self-corrects the previous abc2midi syntax failure.
func (p *Planner) ComposeTrackABC(
	ctx context.Context,
	spec model.AlbumTrackSpec,
	moodProfile *model.AlbumMoodProfile,
	prevABC string,
	prevErr string,
) (*ABCCompositionResult, error) {
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable for ABC composition")
	}

	ts := NormalizeTimesignature(spec.Timesignature, "4")
	meter := ts + "/4"
	if ts == "6" {
		meter = "6/8"
	}
	bpm := spec.BPM
	if bpm <= 0 {
		bpm = 76
	}
	key := strings.TrimSpace(spec.Keyscale)
	if key == "" {
		key = "Dm"
	}
	preset := strings.TrimSpace(spec.MasteringPreset)
	if preset == "" {
		preset = masteringPresetFromScale(spec.ArrangementScale)
	}

	var segDesc strings.Builder
	for i, seg := range spec.Segments {
		fmt.Fprintf(&segDesc, "  %d. %s (%.0fs): %s\n", i+1, seg.Label, seg.DurationSec, seg.Style)
	}
	moodHint := spec.MoodNote
	if moodProfile != nil {
		moodHint = fmt.Sprintf("%s | genre=%s | instruments=%s | texture=%s",
			moodProfile.MainMood, moodProfile.GenreCore, strings.Join(moodProfile.Instrumentation, ", "), moodProfile.MixTexture)
	}

	retryBlock := ""
	if strings.TrimSpace(prevErr) != "" {
		retryBlock = fmt.Sprintf(`
PREVIOUS ABC FAILED abc2midi VALIDATION — FIX THIS ERROR CAREFULLY:
Error: %s
Previous ABC:
%s
`, prevErr, retryABCForPrompt(prevABC))
	}

	// Estimate bar count so the ABC piece has substantial musical form without exceeding token limits
	beatsPerBar := 4.0
	switch ts {
	case "3":
		beatsPerBar = 3.0
	case "2":
		beatsPerBar = 2.0
	case "6":
		beatsPerBar = 3.0
	}
	estBars := int(math.Round((spec.DurationSec * float64(bpm) / 60.0) / beatsPerBar))
	if estBars < 16 {
		estBars = 16
	}
	if estBars > 96 {
		estBars = 96
	}

	richness := "rich"
	switch NormalizeArrangementScale(spec.ArrangementScale) {
	case "orchestra":
		richness = "lush"
	case "intimate":
		richness = "intimate"
	}
	blueprint := arrangementStyleBlueprint(NormalizeArrangementScale(spec.ArrangementScale), richness)

	var plan *HarmonicPlan
	planSection := ""
	if strings.TrimSpace(prevErr) == "" {
		hp, planErr := p.ComposeHarmonicPlan(ctx, HarmonicBrief{
			Title:          spec.Title,
			Caption:        spec.Caption,
			StyleBlueprint: blueprint,
			Key:            key,
			Meter:          meter,
			Mood:           moodHint,
			Segments:       segDesc.String(),
			BPM:            bpm,
			TargetBars:     estBars,
		})
		if planErr != nil {
			if p.bus != nil {
				p.bus.Warnf("reference", "Harmonic plan skipped (non-fatal): %v", planErr)
			}
		} else if hp != nil {
			plan = hp
			planSection = "\n" + hp.PromptBlock() + "\nWrite exactly the sections and bars in the contract; begin each section with a % --- <Label> (Bar N) --- comment and an inline [Q:...] in the first voice.\n"
		}
	}

	prompt := fmt.Sprintf(`You are a master jazz/ambient composer and ABC 2.1 engraver.
Compose a complete, expressive, playable multi-voice instrumental ABC 2.1 score for this planned album track:
- Title: %q
- Caption & instrumentation: %q
- Target Tempo: %d BPM
- Key: %q
- Meter: %s
- Arrangement scale: %q (pick matching ensemble voices with %%MIDI program)
- Mood & texture: %q
- Target length: ~%d bars across the musical arc below (write contrasting Intro, Theme, Development/Bridge, Climax, and Outro sections; use repeat signs |: ... :| only when helpful):
%s
Recommended mastering_preset: %q
%s
COMPOSITION & ORCHESTRATION BLUEPRINT:
%s

%s

%s

%s%s
Return JSON matching abc_track.schema.json with a rich, musical, human-sounding multi-voice ABC 2.1 score.`,
		spec.Title,
		spec.Caption,
		bpm,
		key,
		meter,
		NormalizeArrangementScale(spec.ArrangementScale),
		moodHint,
		estBars,
		segDesc.String(),
		preset,
		planSection,
		blueprint,
		abcCompositionCraft,
		abcExampleScore,
		abcSyntaxRules,
		retryBlock,
	)

	if len(prompt) > maxPromptChars {
		return nil, fmt.Errorf("prompt too long: %d chars", len(prompt))
	}

	var out ABCCompositionResult
	if err := p.agyClient.RunJSON(ctx, prompt, "abc_track.schema.json", nil, &out); err != nil {
		return nil, err
	}
	if plan != nil {
		out.ABC = ensureGrooveDirective(out.ABC, plan.Swing)
	}
	if strings.TrimSpace(out.Title) == "" {
		out.Title = spec.Title
	}
	if strings.TrimSpace(out.MasteringPreset) == "" {
		out.MasteringPreset = preset
	}
	return &out, nil
}

// TranscribeYouTubeToABC downloads/slices a YouTube video's audio locally and uses Gemini audio listening
// to transcribe & synthesize the song into multi-voice ABC 2.1 notation matching its melody, chords, bass, tempo, and key.
func (p *Planner) TranscribeYouTubeToABC(
	ctx context.Context,
	youtubeURL string,
	startSec float64,
	durationSec float64,
	prevABC string,
	prevErr string,
	onProgress func(pct float64, msg string),
) (*ABCCompositionResult, string, error) {
	report := func(pct float64, msg string) {
		if onProgress != nil {
			onProgress(pct, msg)
		}
	}
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, "", fmt.Errorf("agy.exe unavailable for YouTube-to-ABC synthesis")
	}
	youtubeURL = strings.TrimSpace(youtubeURL)
	if youtubeURL == "" {
		return nil, "", fmt.Errorf("youtube_url is required")
	}
	if durationSec <= 0 {
		durationSec = 45
	}
	if durationSec > 90 {
		durationSec = 90
	}

	workDir := filepath.Join(p.cfg.OutputsDir, "_tmp", "yt_abc_slices")
	autoSeg := startSec <= 0
	ext, err := p.extractor.ExtractYouTubeWithProgress(ctx, youtubeURL, workDir, autoSeg, !autoSeg, startSec, durationSec, 2, report)
	if err != nil {
		return nil, "", err
	}
	if len(ext.Samples) == 0 {
		return nil, "", fmt.Errorf("no audio slices extracted from YouTube URL")
	}

	clipDir := filepath.Join(workDir, "_listen")
	_ = os.RemoveAll(clipDir)
	_ = os.MkdirAll(clipDir, 0o755)
	defer func() { _ = os.RemoveAll(clipDir) }()

	var clipDesc []string
	for i, s := range ext.Samples {
		clipPath := s.AudioPath
		if p.cfg.FFmpegBin != "" {
			mp3Path := filepath.Join(clipDir, fmt.Sprintf("yt_slice_%d.mp3", i+1))
			cmd := exec.CommandContext(ctx, p.cfg.FFmpegBin,
				"-y", "-hide_banner", "-loglevel", "error",
				"-t", "35",
				"-i", s.AudioPath,
				"-ac", "2", "-ar", "44100", "-b:a", "112k",
				mp3Path,
			)
			if cmd.Run() == nil {
				if st, stErr := os.Stat(mp3Path); stErr == nil && st.Size() > 1024 {
					clipPath = mp3Path
				}
			}
		}
		clipDesc = append(clipDesc, fmt.Sprintf("- %s (window=%s, start=%.1fs, dur=%.1fs)", clipPath, s.Window.Label, s.Window.StartSec, s.Window.DurationSec))
	}

	addDirs := []string{clipDir}
	if clipDir != workDir {
		addDirs = append(addDirs, workDir)
	}

	retryBlock := ""
	if strings.TrimSpace(prevErr) != "" {
		retryBlock = fmt.Sprintf(`
PREVIOUS ABC FAILED abc2midi VALIDATION — FIX THIS ERROR CAREFULLY:
Error: %s
Previous ABC:
%s
`, prevErr, prevABC)
	}

	report(68, fmt.Sprintf("Listening to YouTube audio and transcribing into multi-voice ABC 2.1 via %s...", p.agyClient.Model))

	prompt := fmt.Sprintf(`You are an expert music transcriber and ABC 2.1 arranger with absolute pitch.
LISTEN CAREFULLY to the extracted audio clip(s) from the YouTube video %q:
%s

Your task: Transcribe and synthesize the song's actual musical identity into clean, playable multi-voice ABC 2.1 notation:
1. Identify the true tempo (detected_bpm), key signature (detected_key), time signature, mood_summary, and instruments heard.
2. Transcribe the main melody (or vocal melody translated cleanly into a lead instrument voice), harmonic chord progression (piano/keys/guitar), bassline (bass clef), and optional subtle rhythm/percussion voice into 2–5 coordinated [V:...] voices spanning 16–32 bars of the core theme & progression.
3. Choose %%MIDI program numbers that best match the original song's instruments (or closest acoustic/electric instruments).
4. Choose the best mastering_preset from: jazz_club, cinematic_hall, intimate_room, lofi_tape, dry.

%s%s
Return JSON strictly matching abc_track.schema.json.`,
		ext.SourceTitle,
		strings.Join(clipDesc, "\n"),
		abcSyntaxRules,
		retryBlock,
	)

	var out ABCCompositionResult
	if err := p.agyClient.RunJSON(ctx, prompt, "abc_track.schema.json", addDirs, &out); err != nil {
		return nil, ext.SourceTitle, err
	}
	if strings.TrimSpace(out.Title) == "" {
		out.Title = ext.SourceTitle
	}
	if strings.TrimSpace(out.MasteringPreset) == "" {
		out.MasteringPreset = "jazz_club"
	}
	return &out, ext.SourceTitle, nil
}

// RearrangeABC takes an existing ABC 2.1 score and transforms its mood, instruments, and arrangement
// into a brand-new multi-voice ABC 2.1 score while preserving recognizable melodic/harmonic motifs.
func (p *Planner) RearrangeABC(
	ctx context.Context,
	req RearrangeRequest,
	prevABC string,
	prevErr string,
) (*ABCCompositionResult, error) {
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable for ABC re-arrangement")
	}
	if strings.TrimSpace(req.SourceABC) == "" {
		return nil, fmt.Errorf("source_abc is required")
	}

	instList := "Choose expressive instruments matching the new arrangement"
	if len(req.TargetInstruments) > 0 {
		instList = strings.Join(req.TargetInstruments, ", ")
	}
	arrStyle := firstNonEmpty(req.ArrangementStyle, "Ambient Jazz Quintet")
	mood := firstNonEmpty(req.MoodAlteration, "Warm late-night ambient jazz reharmonization")
	preset := firstNonEmpty(req.MasteringPreset, "jazz_club")

	overrides := ""
	if strings.TrimSpace(req.TargetKey) != "" {
		overrides += fmt.Sprintf("\n- Transpose / reharmonize into Target Key: %s", strings.TrimSpace(req.TargetKey))
	}
	if req.TargetBPM > 0 {
		overrides += fmt.Sprintf("\n- Set Target Tempo: %d BPM", req.TargetBPM)
	}
	if strings.TrimSpace(req.TimeSignature) != "" {
		overrides += fmt.Sprintf("\n- Re-meter into Time Signature: %s", strings.TrimSpace(req.TimeSignature))
	}
	if strings.TrimSpace(req.CustomInstructions) != "" {
		overrides += fmt.Sprintf("\n- Additional arranger instructions: %s", strings.TrimSpace(req.CustomInstructions))
	}

	retryBlock := ""
	if strings.TrimSpace(prevErr) != "" {
		retryBlock = fmt.Sprintf(`
PREVIOUS RE-ARRANGED ABC FAILED abc2midi VALIDATION — FIX THIS ERROR CAREFULLY:
Error: %s
Previous ABC:
%s
`, prevErr, retryABCForPrompt(prevABC))
	}

	sourceForPrompt := summarizeABCForRearrange(req.SourceABC, 5200)

	lengthGuideline := "- Keep the arrangement cohesive and rich (16–32 bars with musical sections & optional repeat signs |: ... :|)."
	if req.MinDurationSec > 0 {
		refBPM := req.TargetBPM
		if refBPM <= 0 {
			refBPM = 84
		}
		estBars := int(math.Round((req.MinDurationSec * float64(refBPM) / 60.0) / 4.0))
		if estBars < 16 {
			estBars = 16
		}
		if estBars > 96 {
			estBars = 96
		}
		lengthGuideline = fmt.Sprintf("- Target a full musical form (~%d bars across Intro, Main Theme, Development, and Outro) to support at least %.0f seconds of music (the local synth will also enforce the exact minimum duration cleanly).", estBars, req.MinDurationSec)
	}

	blueprint := arrangementStyleBlueprint(arrStyle, req.Richness)
	direct := strings.TrimSpace(req.DirectPrompt)
	melodyLockBlock := ""
	if req.PreserveMelody {
		melodyLockBlock = `
STRICT MELODY-LOCK RULES (CRITICAL — DO NOT HALLUCINATE A NEW SONG):
- Keep the source score's lead melody pitch sequence, bar count, phrase rhythm, and core chord progression faithfully intact.
- Only change backing accompaniment, chord voicing textures, groove, dynamics, and instrumentation.
- Do NOT invent unrelated melodies, new songs, or arbitrary chord substitutions unless explicitly requested.`
	}

	transformationBlock := fmt.Sprintf(`REQUESTED TRANSFORMATION:
- Target Title hint: %q
- New Mood / Atmosphere: %s
- New Arrangement Style: %s
- Orchestration Richness: %s
- Target Instruments (create dedicated [V:...] voices with matching %%MIDI program numbers for EACH): %s
- Mastering Preset: %s%s

ARRANGEMENT & ORCHESTRATION BLUEPRINT:
%s

Musical Re-Arrangement Guidelines:
- Re-voice chords (e.g. jazz 7th/9th/13th extensions, suspended ambient voicings, or lush chamber counterpoint) to genuinely reflect %q.
- Add an expressive counter-melody / call-and-response voice during lead rests, vary rhythmic accompaniment patterns across sections (Intro -> Main Theme -> Bridge/Lift -> Climax -> Outro), and sculpt phrase dynamics (!pp!, !p!, !mp!, !mf!, !f!, !<(! !<)!).`,
		firstNonEmpty(req.Title, "Re-Arranged Session"),
		mood,
		arrStyle,
		normalizeRichness(req.Richness),
		instList,
		preset,
		overrides,
		blueprint,
		mood,
	)

	if direct != "" {
		transformationBlock = fmt.Sprintf(`REQUESTED DIRECT RE-ARRANGEMENT PROMPT:
%s

TARGET PARAMETERS:
- Target Title hint: %q
- Mastering Preset: %s%s
- If specific instruments are requested in the prompt above, create dedicated [V:...] voices with matching %%MIDI program numbers for each.`,
			direct,
			firstNonEmpty(req.Title, "Re-Arranged Session"),
			preset,
			overrides,
		)
	}

	prompt := fmt.Sprintf(`You are an acclaimed jazz & ambient music arranger.
Re-arrange the following original ABC 2.1 song according to the instructions below.

ORIGINAL ABC SCORE (or section-structured melodic/harmonic summary for long full-length songs):
%s

%s%s
%s

%s

%s

%s%s
Return JSON strictly matching abc_track.schema.json.`,
		sourceForPrompt,
		transformationBlock,
		melodyLockBlock,
		lengthGuideline,
		abcCompositionCraft,
		abcExampleScore,
		abcSyntaxRules,
		retryBlock,
	)

	if len(prompt) > maxPromptChars {
		return nil, fmt.Errorf("prompt too long: %d chars", len(prompt))
	}

	var out ABCCompositionResult
	if err := p.agyClient.RunJSON(ctx, prompt, "abc_track.schema.json", nil, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.MasteringPreset) == "" {
		out.MasteringPreset = preset
	}
	return &out, nil
}

// GenerateABCFromPrompt asks agy (Gemini) to compose a brand-new multi-voice ABC 2.1 score directly from a user prompt.
func (p *Planner) GenerateABCFromPrompt(
	ctx context.Context,
	req GenerateABCRequest,
	prevABC string,
	prevErr string,
) (*ABCCompositionResult, error) {
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable for ABC generation")
	}
	customPrompt := strings.TrimSpace(req.Prompt)
	if customPrompt == "" {
		return nil, fmt.Errorf("prompt is required")
	}

	preset := firstNonEmpty(req.MasteringPreset, "jazz_club")
	arrStyle := firstNonEmpty(req.ArrangementStyle, "Ambient Jazz Quintet")
	richness := normalizeRichness(req.Richness)
	blueprint := arrangementStyleBlueprint(arrStyle, richness)
	instList := "Choose expressive, complementary ensemble voices with matching %%MIDI program numbers"
	if len(req.TargetInstruments) > 0 {
		instList = strings.Join(req.TargetInstruments, ", ")
	}

	var constraints []string
	if strings.TrimSpace(req.Title) != "" {
		constraints = append(constraints, fmt.Sprintf("- Title: %q", strings.TrimSpace(req.Title)))
	}
	constraints = append(constraints, fmt.Sprintf("- Arrangement Style: %s (Richness: %s)", arrStyle, richness))
	if strings.TrimSpace(req.TargetKey) != "" {
		constraints = append(constraints, fmt.Sprintf("- Key: %s", strings.TrimSpace(req.TargetKey)))
	}
	bpm := req.TargetBPM
	if bpm > 0 {
		constraints = append(constraints, fmt.Sprintf("- Tempo: %d BPM", bpm))
	} else {
		bpm = 82
	}
	if strings.TrimSpace(req.TimeSignature) != "" {
		constraints = append(constraints, fmt.Sprintf("- Time Signature: %s", strings.TrimSpace(req.TimeSignature)))
	}

	estBars := 32
	if req.MinDurationSec > 0 {
		estBars = int(math.Round((req.MinDurationSec * float64(bpm) / 60.0) / 4.0))
		if estBars < 16 {
			estBars = 16
		}
		if estBars > 96 {
			estBars = 96
		}
		constraints = append(constraints, fmt.Sprintf("- Minimum Duration Target: %.0f seconds (~%d bars across Intro, Main Theme A, Bridge/B Section, Climax, and Outro)", req.MinDurationSec, estBars))
	} else {
		constraints = append(constraints, fmt.Sprintf("- Target Length: ~%d bars with contrasting Intro, Main Theme A, Bridge/B Section, Climax, and Outro", estBars))
	}
	constraints = append(constraints, fmt.Sprintf("- Preferred Instruments: %s", instList))
	constraints = append(constraints, fmt.Sprintf("- Recommended mastering_preset: %q", preset))

	retryBlock := ""
	if strings.TrimSpace(prevErr) != "" {
		retryBlock = fmt.Sprintf(`
PREVIOUS ABC FAILED abc2midi VALIDATION — FIX THIS ERROR CAREFULLY:
Error: %s
Previous ABC:
%s
`, prevErr, retryABCForPrompt(prevABC))
	}

	var plan *HarmonicPlan
	planSection := ""
	if strings.TrimSpace(prevErr) == "" && !req.SkipHarmonicPlan {
		hp, planErr := p.ComposeHarmonicPlan(ctx, HarmonicBrief{
			Title:          strings.TrimSpace(req.Title),
			Prompt:         customPrompt,
			StyleBlueprint: blueprint,
			Key:            strings.TrimSpace(req.TargetKey),
			Meter:          strings.TrimSpace(req.TimeSignature),
			Instruments:    instList,
			BPM:            bpm,
			TargetBars:     estBars,
		})
		if planErr != nil {
			if p.bus != nil {
				p.bus.Warnf("reference", "Harmonic plan skipped (non-fatal): %v", planErr)
			}
		} else if hp != nil {
			plan = hp
			planSection = "\n" + hp.PromptBlock() + "\nWrite exactly the sections and bars in the contract; begin each section with a % --- <Label> (Bar N) --- comment and an inline [Q:...] in the first voice.\n"
		}
	}

	prompt := fmt.Sprintf(`You are an acclaimed instrumental composer and ABC 2.1 engraver.
Compose a complete, expressive, playable multi-voice instrumental ABC 2.1 score guided strictly by the user's creative prompt and orchestration blueprint:

USER CUSTOM PROMPT:
%s

COMPOSITION PARAMETERS:
%s
%s
ORCHESTRATION & MUSICAL CRAFT BLUEPRINT:
%s
- Shape a true song arc with contrasting harmony/texture per section (sparse Intro -> lyrical Main Theme -> harmonically lifted Bridge -> dynamic Climax -> resolving Outro).
- Use call-and-response counterpoint, extended chords/voicings, and dynamic markings (!pp!, !p!, !mp!, !mf!, !f!, !<(! !<)!).

%s

%s

%s%s
Return JSON strictly matching abc_track.schema.json with a rich, musical, human-sounding multi-voice ABC 2.1 score.`,
		customPrompt,
		strings.Join(constraints, "\n"),
		planSection,
		blueprint,
		abcCompositionCraft,
		abcExampleScore,
		abcSyntaxRules,
		retryBlock,
	)

	if len(prompt) > maxPromptChars {
		return nil, fmt.Errorf("prompt too long: %d chars", len(prompt))
	}

	var out ABCCompositionResult
	if err := p.agyClient.RunJSON(ctx, prompt, "abc_track.schema.json", nil, &out); err != nil {
		return nil, err
	}
	if plan != nil {
		out.ABC = ensureGrooveDirective(out.ABC, plan.Swing)
	}
	if strings.TrimSpace(out.Title) == "" && strings.TrimSpace(req.Title) != "" {
		out.Title = strings.TrimSpace(req.Title)
	}
	if strings.TrimSpace(out.MasteringPreset) == "" {
		out.MasteringPreset = preset
	}
	return &out, nil
}

// RefineABCWithPrompt iteratively adjusts, enriches, or edits an existing ABC 2.1 score according to user instructions.
func (p *Planner) RefineABCWithPrompt(
	ctx context.Context,
	req RefineABCRequest,
	prevABC string,
	prevErr string,
) (*ABCCompositionResult, error) {
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable for ABC refinement")
	}
	currentABC := strings.TrimSpace(req.CurrentABC)
	if currentABC == "" {
		return nil, fmt.Errorf("current_abc is required")
	}
	instruction := strings.TrimSpace(req.Instruction)
	if instruction == "" {
		return nil, fmt.Errorf("instruction is required")
	}

	preserve := req.PreserveMelody == nil || *req.PreserveMelody
	preset := firstNonEmpty(req.MasteringPreset, "jazz_club")
	arrStyle := firstNonEmpty(req.ArrangementStyle, "Ambient Jazz Quintet")
	richness := normalizeRichness(req.Richness)
	blueprint := arrangementStyleBlueprint(arrStyle, richness)

	abcForPrompt := currentABC
	if len(abcForPrompt) > 11000 {
		abcForPrompt = summarizeABCForRearrange(currentABC, 10000)
	}

	var opts []string
	if strings.TrimSpace(req.Title) != "" {
		opts = append(opts, fmt.Sprintf("- Title Hint: %q", strings.TrimSpace(req.Title)))
	}
	if strings.TrimSpace(req.ArrangementStyle) != "" || strings.TrimSpace(req.Richness) != "" {
		opts = append(opts, fmt.Sprintf("- Target Style & Density: %s (%s)", arrStyle, richness))
	}
	if len(req.TargetInstruments) > 0 {
		opts = append(opts, fmt.Sprintf("- Target Instruments: %s", strings.Join(req.TargetInstruments, ", ")))
	}
	if strings.TrimSpace(req.TargetKey) != "" {
		opts = append(opts, fmt.Sprintf("- Transpose / Adjust Key to: %s", strings.TrimSpace(req.TargetKey)))
	}
	if req.TargetBPM > 0 {
		opts = append(opts, fmt.Sprintf("- Adjust Tempo to: %d BPM", req.TargetBPM))
	}
	if strings.TrimSpace(req.TimeSignature) != "" {
		opts = append(opts, fmt.Sprintf("- Adjust Meter to: %s", strings.TrimSpace(req.TimeSignature)))
	}
	if req.MinDurationSec > 0 {
		opts = append(opts, fmt.Sprintf("- Support at least %.0f seconds of music across cohesive sections.", req.MinDurationSec))
	}
	opts = append(opts, fmt.Sprintf("- Mastering Preset: %q", preset))

	preserveRule := "- MELODY & FORM RULE: Preserve the existing core melody, motif, and phrase structure unless the instruction asks to change them; apply the requested harmonic, voicing, counter-melody, instrumentation, dynamic, or structural adjustments cleanly."
	if !preserve {
		preserveRule = "- CREATIVE FREEDOM RULE: Feel free to recompose sections, motifs, or harmonic progressions to fulfill the user's instruction while keeping the piece cohesive and musical."
	}

	retryBlock := ""
	if strings.TrimSpace(prevErr) != "" {
		retryBlock = fmt.Sprintf(`
PREVIOUS REFINED ABC FAILED abc2midi VALIDATION — FIX THIS ERROR CAREFULLY:
Error: %s
Previous ABC:
%s
`, prevErr, retryABCForPrompt(prevABC))
	}

	exampleBlock := ""
	if len(abcForPrompt) <= 8000 {
		exampleBlock = "\n\n" + abcExampleScore
	}

	prompt := fmt.Sprintf(`You are an expert composer, orchestrator, and ABC 2.1 score editor.
Modify and refine the EXISTING ABC 2.1 score below strictly according to the user's prompt instruction.

USER ADJUSTMENT / ENRICHMENT PROMPT:
%s

PARAMETERS:
%s

ARRANGEMENT & VOICE LEADING GUIDANCE:
%s
%s

CURRENT ABC 2.1 SCORE TO EDIT:
%s

%s%s

%s%s
Return the COMPLETE updated multi-voice ABC 2.1 score in JSON strictly matching abc_track.schema.json (never return partial bars or ellipses).`,
		instruction,
		strings.Join(opts, "\n"),
		preserveRule,
		blueprint,
		abcForPrompt,
		abcCompositionCraft,
		exampleBlock,
		abcSyntaxRules,
		retryBlock,
	)

	if len(prompt) > maxPromptChars {
		return nil, fmt.Errorf("prompt too long: %d chars", len(prompt))
	}

	var out ABCCompositionResult
	if err := p.agyClient.RunJSON(ctx, prompt, "abc_track.schema.json", nil, &out); err != nil {
		return nil, err
	}
	if strings.TrimSpace(out.Title) == "" && strings.TrimSpace(req.Title) != "" {
		out.Title = strings.TrimSpace(req.Title)
	}
	if strings.TrimSpace(out.MasteringPreset) == "" {
		out.MasteringPreset = preset
	}
	return &out, nil
}

// EnrichTranscriptionWithGemini runs a fast, text-only Gemini post-pass on local ML+DSP transcription metadata
// to pick optimal local SFZ/GM instruments, mastering preset, mood summary, title, and section labels
// WITHOUT altering or rewriting any transcribed notes.
func (p *Planner) EnrichTranscriptionWithGemini(
	ctx context.Context,
	tr *synth.TranscribeAudioResponse,
	sounds []synth.SoundEntry,
	titleHint string,
	customPrompt string,
) (*TranscriptionEnrichment, error) {
	if tr == nil {
		return nil, fmt.Errorf("transcription response is nil")
	}
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable")
	}

	// Curate a compact list of local SFZ + key GM FluidSynth sound IDs so Gemini selects exact valid IDs
	var soundLines []string
	sfzCount := 0
	for _, s := range sounds {
		if s.Engine == "sfizz" && sfzCount < 40 {
			soundLines = append(soundLines, fmt.Sprintf("- %s | %s (drum=%v)", s.ID, s.Name, s.IsDrum))
			sfzCount++
		}
	}
	// Add key FluidSynth GM programs for instruments not covered by SFZ (vibes, strings, flute, synth pad, nylon guitar, drums)
	preferredGM := map[int]bool{0: true, 4: true, 11: true, 24: true, 25: true, 26: true, 32: true, 33: true, 40: true, 42: true, 48: true, 56: true, 66: true, 73: true, 88: true, 89: true}
	gmCount := 0
	for _, s := range sounds {
		if s.Engine == "fluidsynth" && gmCount < 24 {
			if s.IsDrum || (s.Program != nil && preferredGM[*s.Program]) {
				soundLines = append(soundLines, fmt.Sprintf("- %s | %s (drum=%v)", s.ID, s.Name, s.IsDrum))
				gmCount++
			}
		}
	}

	var voiceLines []string
	for _, v := range tr.Voices {
		voiceLines = append(voiceLines, fmt.Sprintf(
			"- track_id=%d voice_id=%s name=%q role=%s drum=%v notes=%d pitch_range=%d..%d avg_vel=%d",
			v.TrackID, v.VoiceID, v.Name, v.Role, v.IsDrum, v.NoteCount, v.MinPitch, v.MaxPitch, v.AvgVelocity,
		))
	}

	var secLines []string
	for _, sec := range tr.Sections {
		secLines = append(secLines, fmt.Sprintf("- bar %d..%d (%.1fs..%.1fs) energy=%.2f chords=%s",
			sec.Bar, sec.EndBar, sec.StartSec, sec.EndSec, sec.Energy, strings.Join(sec.Chords, " ")))
	}

	abcPreview := summarizeABCForRearrange(tr.ABC, 1800)
	baseTitle := firstNonEmpty(titleHint, tr.Title, "Transcribed Session")
	customLine := ""
	if cp := strings.TrimSpace(customPrompt); cp != "" {
		customLine = fmt.Sprintf("\n- User Custom Direction / Prompt (honor this when choosing instruments, preset, title & mood): %s", cp)
	}

	prompt := fmt.Sprintf(`You are an expert studio mixing engineer & music director.
We just transcribed an audio recording locally using ONNX neural audio-to-MIDI + DSP analysis.
DO NOT rewrite or modify any musical notes. Your ONLY job is fast semantic labeling & optimal SFZ/GM sound assignment.

TRACK METADATA:
- Source Title Hint: %q
- Duration: %.1f sec
- Measured Tempo: %d BPM (exact %.1f)
- Measured Key: %s (confidence %.2f)
- Measured Meter: %s
- Chord Progression Summary: %s%s

TRANSCRIBED MIDI VOICES:
%s

DETECTED STRUCTURAL SECTIONS:
%s

ABC PREVIEW:
%s

AVAILABLE LOCAL SOUNDS (pick ONLY exact sound_id strings from this list):
%s

Return JSON strictly matching transcription_enrich.schema.json:
1. title: clean human-friendly song title.
2. mood_summary: crisp 1-sentence description of genre, mood, and harmonic feel.
3. mastering_preset: best fit from jazz_club, cinematic_hall, intimate_room, lofi_tape, dry.
4. voice_assignments: ONE entry per transcribed track_id assigning a musical display name, the best matching exact sound_id from AVAILABLE LOCAL SOUNDS (prefer Hero SFZ instruments when suitable; drum tracks MUST use a drum=true sound_id), balanced mix gain_db (-6 to +3), and stereo pan (-0.5 to +0.5; keep bass/drums/lead centered at 0.0).
5. section_labels: musical section names (e.g. "Intro", "Verse 1", "Chorus", "Bridge", "Outro") matching each detected section bar number.
6. notes: 1-2 short sentences of production insight.`,
		baseTitle,
		tr.DurationSec,
		tr.DetectedBPM, tr.ExactBPM,
		tr.DetectedKey, tr.KeyConfidence,
		tr.Meter,
		tr.ChordSummary,
		customLine,
		strings.Join(voiceLines, "\n"),
		strings.Join(secLines, "\n"),
		abcPreview,
		strings.Join(soundLines, "\n"),
	)

	var out TranscriptionEnrichment
	if err := p.agyClient.RunJSON(ctx, prompt, "transcription_enrich.schema.json", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ApplySectionLabelsToABC updates `% --- <Label> (Bar N) ---` comments and T: title inside deterministic ABC
// without altering a single musical note.
func ApplySectionLabelsToABC(abcText, newTitle string, labels []struct {
	Bar   int    `json:"bar"`
	Label string `json:"label"`
}) string {
	txt := abcText
	if t := strings.TrimSpace(newTitle); t != "" {
		lines := strings.Split(txt, "\n")
		for i, ln := range lines {
			if strings.HasPrefix(ln, "T:") {
				lines[i] = "T:" + strings.NewReplacer("\r", " ", "\n", " ").Replace(t)
				break
			}
		}
		txt = strings.Join(lines, "\n")
	}
	if len(labels) == 0 {
		return txt
	}
	byBar := map[int]string{}
	for _, lb := range labels {
		if lb.Bar > 0 && strings.TrimSpace(lb.Label) != "" {
			byBar[lb.Bar] = strings.TrimSpace(lb.Label)
		}
	}
	if len(byBar) == 0 {
		return txt
	}
	secRe := regexp.MustCompile(`^%\s*---\s*.*?\(Bar\s+(\d+)\)\s*---\s*$`)
	lines := strings.Split(txt, "\n")
	for i, ln := range lines {
		if m := secRe.FindStringSubmatch(strings.TrimSpace(ln)); len(m) == 2 {
			var b int
			_, _ = fmt.Sscanf(m[1], "%d", &b)
			if newLbl, ok := byBar[b]; ok {
				lines[i] = fmt.Sprintf("%% --- %s (Bar %d) ---", newLbl, b)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// summarizeABCForRearrange keeps short ABC scores intact and compacts long full-song ABC scores
// into headers + voice declarations + first ~12 bars per voice + section markers so Gemini stays within token bounds.
func summarizeABCForRearrange(abc string, maxChars int) string {
	trimmed := strings.TrimSpace(abc)
	if len(trimmed) <= maxChars {
		return trimmed
	}
	var out []string
	lines := strings.Split(trimmed, "\n")
	inHeader := true
	voiceMusicLines := 0
	for _, ln := range lines {
		s := strings.TrimSpace(ln)
		if inHeader {
			out = append(out, ln)
			if strings.HasPrefix(s, "K:") {
				inHeader = false
			}
			continue
		}
		if strings.HasPrefix(s, "[V:") || strings.HasPrefix(s, "%%MIDI") {
			out = append(out, ln)
			voiceMusicLines = 0
			continue
		}
		if strings.HasPrefix(s, "% ---") {
			out = append(out, ln)
			continue
		}
		if s == "" {
			out = append(out, ln)
			continue
		}
		// Keep up to 4 music lines (~16 bars) per voice for full-song motif preservation
		if voiceMusicLines < 4 {
			out = append(out, ln)
			voiceMusicLines++
		} else if voiceMusicLines == 4 {
			out = append(out, "% ... (remaining bars summarized; preserve motif & progression)")
			voiceMusicLines++
		}
	}
	res := strings.Join(out, "\n")
	if len(res) > maxChars {
		return res[:maxChars] + "\n% (truncated for length)"
	}
	return res
}

func formatHumanKeyName(abcKey string) string {
	k := strings.TrimSpace(abcKey)
	if k == "" {
		return "C Major"
	}
	if strings.HasSuffix(k, "m") && !strings.HasSuffix(strings.ToLower(k), "dim") {
		return strings.TrimSuffix(k, "m") + " Minor"
	}
	return k + " Major"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// EnforceTrackDuration clamps a planned track's duration according to exact vs minimal mode.
func EnforceTrackDuration(planned, target float64, mode string) float64 {
	if target <= 0 {
		target = 180
	}
	if target < 10 {
		target = 10
	}
	if target > 600 {
		target = 600
	}
	if NormalizeDurationMode(mode) == "exact" {
		return target
	}
	if planned < target {
		return target
	}
	if planned > 600 {
		return 600
	}
	return planned
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TruncatePrompt clamps a style prompt to maxChars cleanly at comma/sentence boundaries.
func TruncatePrompt(s string, maxChars int) string {
	s = strings.TrimSpace(s)
	if maxChars <= 0 || len(s) <= maxChars {
		return s
	}
	cut := s[:maxChars]
	if idx := strings.LastIndexAny(cut, ".,"); idx > maxChars/2 {
		return strings.TrimSpace(cut[:idx])
	}
	return strings.TrimSpace(cut)
}

func medianInt(vals []int, fallback int) int {
	if len(vals) == 0 {
		return fallback
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	return cp[len(cp)/2]
}

func topKey(counts map[string]int, fallback string) string {
	best := fallback
	bestN := 0
	for k, n := range counts {
		if n > bestN {
			best = k
			bestN = n
		}
	}
	return best
}
