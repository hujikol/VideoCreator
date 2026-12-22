package reference

import (
	"fmt"
	"strings"
	"testing"

	"videocreator/studio/schemas"
)

func TestHarmonicPlanSchemaEmbedded(t *testing.T) {
	b, err := schemas.Read("harmonic_plan.schema.json")
	if err != nil {
		t.Fatalf("read harmonic_plan.schema.json: %v", err)
	}
	if !strings.Contains(string(b), `"tempo_shape"`) || !strings.Contains(string(b), `"voices"`) {
		t.Fatalf("unexpected harmonic_plan.schema.json content")
	}
}

func TestNormalizeHarmonicPlan(t *testing.T) {
	hp := &HarmonicPlan{
		BaseBPM: 0,
		Swing:   0.88,
		Sections: []HarmonicSection{
			{
				Label:      "Empty",
				Bars:       0,
				BPM:        80,
				TempoShape: "steady",
				Energy:     3,
			},
			{
				Label:      "Intro",
				Bars:       2, // mismatched vs 4 chords
				BPM:        10,
				TempoShape: "rubato",
				Energy:     99,
				Dynamic:    "pp",
				Texture:    "Rhodes shell + upright bass",
				Chords:     []string{"Dm9", "G13sus4", "Ebmaj7#11", "A7b9"},
			},
		},
	}

	normalizeHarmonicPlan(hp, 78)
	if hp.BaseBPM != 78 {
		t.Fatalf("expected BaseBPM 78, got %d", hp.BaseBPM)
	}
	if hp.Swing != 0.7 {
		t.Fatalf("expected Swing clamped to 0.7, got %v", hp.Swing)
	}
	if len(hp.Sections) != 1 {
		t.Fatalf("expected 1 kept section, got %d", len(hp.Sections))
	}
	sec := hp.Sections[0]
	if sec.Bars != 4 {
		t.Fatalf("expected Bars synced to 4 chords, got %d", sec.Bars)
	}
	if sec.BPM != 30 {
		t.Fatalf("expected BPM clamped to 30, got %d", sec.BPM)
	}
	if sec.Energy != 10 {
		t.Fatalf("expected Energy clamped to 10, got %d", sec.Energy)
	}
}

func TestPromptBlockAndSizeBudget(t *testing.T) {
	// Build a full 96-bar fake plan to verify PromptBlock format and total prompt size < 20000
	var sections []HarmonicSection
	labels := []string{"Intro", "Theme A", "Theme A'", "Bridge", "Climax", "Outro"}
	for _, lbl := range labels {
		chords := make([]string, 16)
		for i := range chords {
			chords[i] = "Dm9 G13"
		}
		sections = append(sections, HarmonicSection{
			Label:      lbl,
			Bars:       16,
			BPM:        84,
			TempoShape: "steady",
			Energy:     6,
			Dynamic:    "mf",
			Texture:    "Tenor Sax lead over Rhodes rootless voicings and walking bass",
			Chords:     chords,
		})
	}
	hp := &HarmonicPlan{
		Title:    "Midnight Walk",
		Key:      "Dm",
		Meter:    "4/4",
		BaseBPM:  84,
		Swing:    0.62,
		Motif:    "2-bar rising minor 9th motif",
		Sections: sections,
		Voices: []HarmonicVoice{
			{ID: "Lead", Name: "Tenor Sax", GMProgram: 66, Role: "lead", Register: "G3-D5"},
			{ID: "Keys", Name: "Rhodes", GMProgram: 4, Role: "comping", Register: "C3-E5"},
		},
	}

	block := hp.PromptBlock()
	if !strings.Contains(block, "HARMONIC & FORM CONTRACT") {
		t.Fatalf("missing contract header: %s", block)
	}
	if !strings.Contains(block, "[Intro] bars 1-16") || !strings.Contains(block, "[Outro] bars 81-96") {
		t.Fatalf("missing expected bar ranges in PromptBlock:\n%s", block)
	}

	combined := fmt.Sprintf("%s\n%s\n%s\n%s\n%s",
		block,
		arrangementStyleBlueprint("Ambient Jazz Quintet", "lush"),
		abcCompositionCraft,
		abcExampleScore,
		abcSyntaxRules,
	)
	if len(combined) >= 20000 {
		t.Fatalf("96-bar prompt exceeded 20000 chars: %d", len(combined))
	}
}

func TestEnsureGrooveDirective(t *testing.T) {
	raw := "X:1\nT:Test\nM:4/4\nL:1/8\nK:Dm\n[V:Lead]\nD4 |]\n"
	once := ensureGrooveDirective(raw, 0.62)
	if !strings.Contains(once, "K:Dm\n% groove: swing=0.62\n") {
		t.Fatalf("expected groove directive after K:Dm, got:\n%s", once)
	}
	twice := ensureGrooveDirective(once, 0.50)
	if twice != once {
		t.Fatalf("expected ensureGrooveDirective to be idempotent, got:\n%s", twice)
	}
}

func TestPromptConstantsAndRetryTruncate(t *testing.T) {
	if !strings.Contains(abcSyntaxRules, "drummap d 21") {
		t.Fatalf("abcSyntaxRules missing ghost snare drummap d 21")
	}
	if !strings.Contains(abcCompositionCraft, "ghost") {
		t.Fatalf("abcCompositionCraft missing ghost note guidance")
	}
	if strings.Contains(abcSyntaxRules, "!fermata!") {
		t.Fatalf("abcSyntaxRules should not mention !fermata!")
	}

	longABC := "X:1\nT:Long\nM:4/4\nL:1/8\nK:C\n[V:Lead]\n%%MIDI program 0\n" + strings.Repeat("C D E F G A B c |\n", 700)
	if len(longABC) <= 9000 {
		t.Fatalf("expected test ABC > 9000 chars")
	}
	compacted := retryABCForPrompt(longABC)
	if len(compacted) > 9050 {
		t.Fatalf("retryABCForPrompt did not truncate long ABC: len=%d", len(compacted))
	}
}
