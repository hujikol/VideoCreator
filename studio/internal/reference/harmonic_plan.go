package reference

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

const maxPromptChars = 30000

const installedInstrumentPalette = `Installed sampled instruments: 0 Grand/Felt Piano, 4 Rhodes, 26 Jazz Guitar (name "Muted Guitar" for staccato comping), 32 Upright Bass, 65/66 Alto/Tenor Sax, 40 Solo Violin, 41 Viola, 42 Cello, 43 Contrabass, 44 Tremolo Strings, 45 Pizzicato Strings, 46 Harp, 56 Trumpet, 57 Trombone, 58 Tuba, 60 French Horn, 68 Oboe, 70 Bassoon, 71 Clarinet, 72 Piccolo, 73 Flute, 9 Glockenspiel, 12 Marimba, 13 Xylophone.
   General-MIDI colour voices: 8 Celesta, 11 Vibraphone, 24 Nylon Guitar, 33 Electric Bass, 35 Fretless Bass, 47 Timpani, 48 String Ensemble, 52 Choir Aahs, 59 Muted Trumpet, 89 Warm Pad.`

// HarmonicSection describes one structural section inside a two-stage harmonic plan.
type HarmonicSection struct {
	Label      string   `json:"label"`
	Bars       int      `json:"bars"`
	BPM        int      `json:"bpm"`
	TempoShape string   `json:"tempo_shape"`
	Energy     int      `json:"energy"`
	Dynamic    string   `json:"dynamic"`
	Texture    string   `json:"texture"`
	Chords     []string `json:"chords"`
}

// HarmonicVoice describes one planned ensemble voice and its role/register.
type HarmonicVoice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	GMProgram int    `json:"gm_program"`
	Role      string `json:"role"`
	Register  string `json:"register"`
}

// HarmonicPlan captures the structural form, chord progression, tempi, and motif before ABC engraving.
type HarmonicPlan struct {
	Title    string            `json:"title"`
	Key      string            `json:"key"`
	Meter    string            `json:"meter"`
	BaseBPM  int               `json:"base_bpm"`
	Swing    float64           `json:"swing"`
	Motif    string            `json:"motif"`
	Notes    string            `json:"notes"`
	Sections []HarmonicSection `json:"sections"`
	Voices   []HarmonicVoice   `json:"voices"`
}

// HarmonicBrief carries track parameters into ComposeHarmonicPlan.
type HarmonicBrief struct {
	Title          string
	Prompt         string
	Caption        string
	StyleBlueprint string
	Key            string
	Meter          string
	Mood           string
	Instruments    string
	Segments       string
	BPM            int
	TargetBars     int
}

var (
	grooveCommentRe = regexp.MustCompile(`(?m)^%\s*groove:`)
	headerKeyLineRe = regexp.MustCompile(`(?m)^K:[^\r\n]*`)
)

// ComposeHarmonicPlan asks agy (Gemini) to design a bar-by-bar harmonic, tempo, and motif blueprint
// before generating ABC notation.
func (p *Planner) ComposeHarmonicPlan(ctx context.Context, brief HarmonicBrief) (*HarmonicPlan, error) {
	if p.agyClient == nil || strings.TrimSpace(p.agyClient.BinPath) == "" {
		return nil, fmt.Errorf("agy.exe unavailable for harmonic planning")
	}

	targetBars := brief.TargetBars
	if targetBars < 16 {
		targetBars = 32
	}
	bpm := brief.BPM
	if bpm <= 0 {
		bpm = 82
	}

	var briefLines []string
	if t := strings.TrimSpace(brief.Title); t != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Title: %q", t))
	}
	if pr := strings.TrimSpace(brief.Prompt); pr != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Prompt: %s", pr))
	}
	if capTxt := strings.TrimSpace(brief.Caption); capTxt != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Caption: %s", capTxt))
	}
	if k := strings.TrimSpace(brief.Key); k != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Key: %s", k))
	}
	if m := strings.TrimSpace(brief.Meter); m != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Meter: %s", m))
	}
	briefLines = append(briefLines, fmt.Sprintf("- Base BPM: %d", bpm))
	briefLines = append(briefLines, fmt.Sprintf("- Target Total Bars: ~%d", targetBars))
	if md := strings.TrimSpace(brief.Mood); md != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Mood: %s", md))
	}
	if inst := strings.TrimSpace(brief.Instruments); inst != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Preferred Instruments: %s", inst))
	}
	if sb := strings.TrimSpace(brief.StyleBlueprint); sb != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Style Blueprint: %s", sb))
	}
	if seg := strings.TrimSpace(brief.Segments); seg != "" {
		briefLines = append(briefLines, fmt.Sprintf("- Segments:\n%s", seg))
	}

	prompt := fmt.Sprintf(`You are a professional jazz/film composer and arranger. Before any notes are written, design the HARMONIC & FORM PLAN for this piece. Return JSON matching harmonic_plan.schema.json.

BRIEF:
%s

Requirements:
- 4-7 sections (e.g. Intro, A, A', B/Bridge, Climax, A'', Outro) whose bars sum to %d (+-4); phrase lengths of 4/8 bars with at most one 2- or 6-bar extension/tag.
- chords: exactly one string per bar; two chords in a bar separated by a space ("Gm9 C13"). Use specific symbols with extensions/alterations (maj9, m11, 13sus4, 7b9, 7#11, m(maj7), slash chords). Include secondary dominants, tritone substitutions, modal interchange (iv, bVI, bVII), a deceptive cadence, a pedal-point or line-cliche passage, and a key-centre shift or chromatic-mediant move in the Bridge. Repeated A sections must vary (reharmonize at least 2 bars and change the cadence). Faster harmonic rhythm before cadences, slower (pedal) in Intro/Outro.
- bpm per section around base %d: Intro -2..-6, Climax +2..+4, Outro -4..-8; tempo_shape per section.
- energy 1-10 and dynamic (pp..f) forming an arc with one clear peak; texture says which voices play, in which register and rhythmic role.
- voices: 3-6 voices from this installed palette (use descriptive names):
   %s
- motif: describe the 2-bar main motif (rhythm + contour), give it as an ABC fragment in L:1/8, and say how it develops per section.
- swing: 0.5 for straight feels, 0.58-0.66 for swing/lo-fi/shuffle.`,
		strings.Join(briefLines, "\n"),
		targetBars,
		bpm,
		installedInstrumentPalette,
	)

	if len(prompt) > maxPromptChars {
		return nil, fmt.Errorf("harmonic plan prompt too long: %d chars", len(prompt))
	}

	var hp HarmonicPlan
	if err := p.agyClient.RunJSON(ctx, prompt, "harmonic_plan.schema.json", nil, &hp); err != nil {
		return nil, err
	}
	normalizeHarmonicPlan(&hp, bpm)
	return &hp, nil
}

func normalizeHarmonicPlan(hp *HarmonicPlan, baseBPM int) {
	if hp == nil {
		return
	}
	if baseBPM <= 0 {
		baseBPM = 82
	}
	if hp.BaseBPM <= 0 {
		hp.BaseBPM = baseBPM
	}
	if hp.BaseBPM < 30 {
		hp.BaseBPM = 30
	} else if hp.BaseBPM > 240 {
		hp.BaseBPM = 240
	}

	if hp.Swing < 0.5 {
		hp.Swing = 0.5
	} else if hp.Swing > 0.7 {
		hp.Swing = 0.7
	}

	kept := make([]HarmonicSection, 0, len(hp.Sections))
	for _, sec := range hp.Sections {
		if len(sec.Chords) > 0 && sec.Bars != len(sec.Chords) {
			sec.Bars = len(sec.Chords)
		}
		if sec.Bars <= 0 {
			continue
		}
		if sec.BPM <= 0 {
			sec.BPM = hp.BaseBPM
		}
		if sec.BPM < 30 {
			sec.BPM = 30
		} else if sec.BPM > 240 {
			sec.BPM = 240
		}
		if sec.Energy < 1 {
			sec.Energy = 1
		} else if sec.Energy > 10 {
			sec.Energy = 10
		}
		kept = append(kept, sec)
	}
	hp.Sections = kept
}

// PromptBlock renders the HarmonicPlan as a compact, binding contract block for ABC composition prompts.
func (hp *HarmonicPlan) PromptBlock() string {
	if hp == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("HARMONIC & FORM CONTRACT (binding — bar counts, chords and tempi must match):\n")
	fmt.Fprintf(&b, "Key %s | Meter %s | Swing %.2f | Motif: %s\n",
		strings.TrimSpace(hp.Key),
		strings.TrimSpace(hp.Meter),
		hp.Swing,
		strings.TrimSpace(hp.Motif),
	)

	if len(hp.Voices) > 0 {
		var vs []string
		for _, v := range hp.Voices {
			vs = append(vs, fmt.Sprintf("%s = %s (prog %d, %s, %s)",
				strings.TrimSpace(v.ID),
				strings.TrimSpace(v.Name),
				v.GMProgram,
				strings.TrimSpace(v.Role),
				strings.TrimSpace(v.Register),
			))
		}
		fmt.Fprintf(&b, "Voices: %s\n", strings.Join(vs, "; "))
	}

	barCursor := 1
	for _, sec := range hp.Sections {
		startBar := barCursor
		endBar := barCursor + sec.Bars - 1
		barCursor = endBar + 1
		shape := strings.TrimSpace(sec.TempoShape)
		if shape == "" {
			shape = "steady"
		}
		fmt.Fprintf(&b, "[%s] bars %d-%d | Q=%d %s | energy %d | %s | texture: %s\n",
			strings.TrimSpace(sec.Label),
			startBar,
			endBar,
			sec.BPM,
			shape,
			sec.Energy,
			strings.TrimSpace(sec.Dynamic),
			strings.TrimSpace(sec.Texture),
		)
		for i := 0; i < len(sec.Chords); i += 4 {
			end := i + 4
			if end > len(sec.Chords) {
				end = len(sec.Chords)
			}
			b.WriteString("  | ")
			b.WriteString(strings.Join(sec.Chords[i:end], " | "))
			b.WriteString(" |\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func ensureGrooveDirective(abc string, swing float64) string {
	if strings.TrimSpace(abc) == "" {
		return abc
	}
	if grooveCommentRe.MatchString(abc) {
		return abc
	}
	if swing < 0.5 {
		swing = 0.5
	} else if swing > 0.7 {
		swing = 0.7
	}
	loc := headerKeyLineRe.FindStringIndex(abc)
	if loc == nil {
		return abc
	}
	line := fmt.Sprintf("\n%% groove: swing=%.2f", swing)
	return abc[:loc[1]] + line + abc[loc[1]:]
}

func retryABCForPrompt(prev string) string {
	trimmed := strings.TrimSpace(prev)
	if len(trimmed) <= 9000 {
		return trimmed
	}
	return summarizeABCForRearrange(trimmed, 9000)
}
