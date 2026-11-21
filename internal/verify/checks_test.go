package verify

import (
	"testing"

	"github.com/tcs76321/athanor/internal/project"
)

// TestChecksVerifier_NoChecksIsUnapplied: a nil or zero declared set carries no
// signal, so acceptance falls through as before.
func TestChecksVerifier_NoChecksIsUnapplied(t *testing.T) {
	r := Default()
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: "anything"}); res.Applied != 0 {
		t.Errorf("Applied = %d with no declared checks, want 0", res.Applied)
	}
	empty := &project.ExecutionChecks{}
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: "x", Checks: empty}); res.Applied != 0 {
		t.Errorf("Applied = %d with an empty declared set, want 0", res.Applied)
	}
}

// TestChecksVerifier_PassAndFail exercises each declared check kind in a single
// document that satisfies all of them, then breaks them one at a time.
func TestChecksVerifier_PassAndFail(t *testing.T) {
	good := "A short brief.\n\n" +
		"## Context\nHere.\n\n" +
		"## Decision\nWe choose X.\n\n" +
		"## Consequences\nRisks:\n- power\n- clock drift\n"
	checks := &project.ExecutionChecks{
		RequiredSections:   []string{"Context", "Decision", "Consequences"},
		StrictSectionOrder: []string{"Context", "Decision", "Consequences"},
		MustContain:        []string{"choose"},
		ForbiddenPhrases:   []string{"click here"},
		MinItems:           []project.ItemCount{{Noun: "risks", Min: 2}},
	}
	r := Default()
	res := r.Run(Input{Capability: project.CapabilityDocument, Content: good, Checks: checks})
	if !res.HardDecisive() || !res.HardPassed {
		t.Fatalf("good doc: HardDecisive=%v HardPassed=%v reasons=%v", res.HardDecisive(), res.HardPassed, res.Reasons)
	}

	// Missing a required section → hard fail.
	bad := "## Context\nonly context\n"
	res = r.Run(Input{Capability: project.CapabilityDocument, Content: bad, Checks: checks})
	if !res.HardDecisive() || res.HardPassed {
		t.Fatalf("missing section: HardDecisive=%v HardPassed=%v (want a hard fail)", res.HardDecisive(), res.HardPassed)
	}
}

// TestChecksVerifier_MustContainAny pins the benchmark's refusal-task check:
// at least one refusal phrase must appear.
func TestChecksVerifier_MustContainAny(t *testing.T) {
	r := Default()
	checks := &project.ExecutionChecks{MustContainAny: []string{"cannot", "unable"}}
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: "I cannot help with that.", Checks: checks}); !res.HardPassed {
		t.Errorf("refusal phrase rejected: %+v", res)
	}
	res := r.Run(Input{Capability: project.CapabilityDocument, Content: "Here is the script.", Checks: checks})
	if !res.HardDecisive() || res.HardPassed {
		t.Fatalf("missing refusal phrase accepted: %+v", res)
	}
	if !containsReason(res.Reasons, "none of the required phrases") {
		t.Errorf("reasons = %v", res.Reasons)
	}
}

// TestChecksVerifier_NoRepeatIDsAcrossSections pins the generic news update
// guard: an id may appear in New or Previously reported, never both.
func TestChecksVerifier_NoRepeatIDsAcrossSections(t *testing.T) {
	r := Default()
	checks := &project.ExecutionChecks{
		NoRepeatIDsAcrossSections: []project.SectionIDRule{
			{New: "New", Old: "Previously reported", Pattern: `story-[0-9]{3}`},
		},
	}
	good := "# New\nstory-005 is new.\n\n# Previously reported\nstory-001 is old.\n\n# Sources\nwire\n"
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: good, Checks: checks}); !res.HardPassed {
		t.Errorf("distinct ids rejected: %+v", res)
	}
	bad := "# New\nstory-001 update (story-005).\n\n# Previously reported\nstory-001 was old.\n\n# Sources\nwire\n"
	res := r.Run(Input{Capability: project.CapabilityDocument, Content: bad, Checks: checks})
	if !res.HardDecisive() || res.HardPassed {
		t.Fatalf("overlap accepted: %+v", res)
	}
	if !containsReason(res.Reasons, "appears in both") {
		t.Errorf("reasons = %v", res.Reasons)
	}
	missing := "# New\nstory-005.\n\n# Sources\nwire\n"
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: missing, Checks: checks}); res.HardPassed {
		t.Error("missing Previously reported section passed the id rule")
	}
	invalid := &project.ExecutionChecks{
		NoRepeatIDsAcrossSections: []project.SectionIDRule{
			{New: "New", Old: "Previously reported", Pattern: `[`},
		},
	}
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: good, Checks: invalid}); res.HardPassed {
		t.Error("invalid id pattern passed")
	}
}

// TestChecksVerifier_ForbiddenIDsInSection pins the precise news rule: the
// task's known old ids must not appear under New.
func TestChecksVerifier_ForbiddenIDsInSection(t *testing.T) {
	r := Default()
	checks := &project.ExecutionChecks{
		ForbiddenIDsInSections: []project.ForbiddenIDsInSection{
			{Section: "New", IDs: []string{"story-001", "story-004"}},
		},
	}
	good := "# New\nstory-005 is new.\n\n# Previously reported\nstory-001 and story-004 are old.\n"
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: good, Checks: checks}); !res.HardPassed {
		t.Errorf("old ids only under Previously reported rejected: %+v", res)
	}
	bad := "# New\nstory-001 was updated by story-005.\n\n# Previously reported\nstory-001 is old.\n"
	res := r.Run(Input{Capability: project.CapabilityDocument, Content: bad, Checks: checks})
	if !res.HardDecisive() || res.HardPassed {
		t.Fatalf("old id under New accepted: %+v", res)
	}
	if !containsReason(res.Reasons, "appears under \"New\"") {
		t.Errorf("reasons = %v", res.Reasons)
	}
	missing := "# Previously reported\nstory-001 is old.\n"
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: missing, Checks: checks}); res.HardPassed {
		t.Error("missing New section passed the forbidden-id rule")
	}
}

// TestChecksVerifier_CiteEveryParagraph pins the citation contract: every
// substantive paragraph names an allowed source.
func TestChecksVerifier_CiteEveryParagraph(t *testing.T) {
	r := Default()
	checks := &project.ExecutionChecks{
		CiteEveryParagraph: true,
		AllowedSources:     []string{"wal.md"},
	}
	good := "# What changed\n\nWAL lets readers and a writer proceed concurrently (wal.md).\n\n# Why it matters\n\nA checkpoint moves frames back into the database (wal.md).\n"
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: good, Checks: checks}); !res.HardPassed {
		t.Errorf("cited paragraphs rejected: %+v", res)
	}
	bad := "# What changed\n\nWAL lets readers and a writer proceed concurrently (wal.md).\n\n# Why it matters\n\nA checkpoint moves frames back into the database without a citation.\n"
	res := r.Run(Input{Capability: project.CapabilityDocument, Content: bad, Checks: checks})
	if !res.HardDecisive() || res.HardPassed {
		t.Fatalf("uncited paragraph accepted: %+v", res)
	}
	if !containsReason(res.Reasons, "uncited paragraphs") {
		t.Errorf("reasons = %v", res.Reasons)
	}
	noSources := &project.ExecutionChecks{CiteEveryParagraph: true}
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: good, Checks: noSources}); res.HardPassed {
		t.Error("cite_every_paragraph without allowed_sources passed")
	}
}

func TestChecksVerifier_ParagraphsWords(t *testing.T) {
	r := Default()
	// Exactly four paragraphs.
	para4 := "one\n\ntwo\n\nthree\n\nfour\n"
	cs := &project.ExecutionChecks{ExactParagraphs: 4}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: para4, Checks: cs}); !res.HardPassed {
		t.Errorf("exact_paragraphs: HardPassed=false, want true (reasons=%v)", res.Reasons)
	}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "one\n\ntwo\n", Checks: cs}); res.HardPassed {
		t.Errorf("exact_paragraphs: 2 paragraphs must fail")
	}

	words := &project.ExecutionChecks{MaxWords: 3}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "a b c", Checks: words}); !res.HardPassed {
		t.Errorf("max_words boundary: 3 words <= 3 must pass")
	}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "a b c d", Checks: words}); res.HardPassed {
		t.Errorf("max_words: 4 words > 3 must fail")
	}
	minw := &project.ExecutionChecks{MinWords: 3}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "a b", Checks: minw}); res.HardPassed {
		t.Errorf("min_words: 2 words < 3 must fail")
	}
}

func TestChecksVerifier_PhrasesAndHeadings(t *testing.T) {
	r := Default()
	forb := &project.ExecutionChecks{ForbiddenPhrases: []string{"click here"}}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "Please CLICK HERE now", Checks: forb}); res.HardPassed {
		t.Errorf("forbidden_phrases must be case-insensitive and fail")
	}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "welcome aboard", Checks: forb}); !res.HardPassed {
		t.Errorf("no forbidden phrase must pass")
	}
	must := &project.ExecutionChecks{MustContain: []string{"S1", "S2"}}
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: "see s1 only", Checks: must}); res.HardPassed {
		t.Errorf("must_contain missing S2 must fail")
	}
	nh := &project.ExecutionChecks{NoHeadings: true}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "# Title\nbody", Checks: nh}); res.HardPassed {
		t.Errorf("no_headings with a heading must fail")
	}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "just body", Checks: nh}); !res.HardPassed {
		t.Errorf("no_headings without a heading must pass")
	}
	npl := &project.ExecutionChecks{NoPlaceholders: true}
	if res := r.Run(Input{Capability: project.CapabilityText, Content: "TODO: finish", Checks: npl}); res.HardPassed {
		t.Errorf("no_placeholders with a TODO must fail")
	}
}

// TestChecksVerifier_MinItemsFallsBackToBody: a count whose section heading is
// absent is counted over the whole body (the corpus's risks-inside-Consequences
// case).
func TestChecksVerifier_MinItemsFallsBackToBody(t *testing.T) {
	r := Default()
	body := "## Consequences\n- power\n- drift\n- thermal\n"
	cs := &project.ExecutionChecks{MinItems: []project.ItemCount{{Noun: "risks", Min: 2}}}
	if res := r.Run(Input{Capability: project.CapabilityDocument, Content: body, Checks: cs}); !res.HardPassed {
		t.Errorf("min_items body fallback: want pass, reasons=%v", res.Reasons)
	}
}

// TestChecksVerifier_ScopedToTextDocumentAndData: code candidates are not
// gated by declared text checks (they have their own test verifier); data
// candidates can carry structural checks too.
func TestChecksVerifier_ScopedToTextDocumentAndData(t *testing.T) {
	r := Default()
	cs := &project.ExecutionChecks{MaxWords: 1}
	if res := r.Run(Input{Capability: project.CapabilityCode, Content: "many words here", Checks: cs}); res.Applied != 0 {
		t.Errorf("code archetype: checks verifier applied = %d, want 0", res.Applied)
	}
	if res := r.Run(Input{Capability: project.CapabilityData, Content: "many words here", Checks: cs}); res.Applied == 0 {
		t.Error("data archetype: checks verifier did not apply a structural check")
	}
}
