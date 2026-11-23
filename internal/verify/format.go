package verify

import (
	"regexp"
	"strings"

	"github.com/tcs76321/athanor/internal/project"
)

// dataFormatVerifier is the deterministic format edge for every `data`
// candidate, with or without an operator-supplied JSON Schema. A data task
// means "produce structured data"; prose or a planning preamble is not a
// deliverable even when no schema exists. The schema verifier remains the
// stricter check when one is configured.
type dataFormatVerifier struct{}

func (dataFormatVerifier) Capabilities() []string { return []string{project.CapabilityData} }
func (dataFormatVerifier) Name() string           { return "data-format" }

func (dataFormatVerifier) Verify(in Input) Verdict {
	if strings.TrimSpace(in.Content) == "" {
		return Verdict{
			Verifier: "data-format", Applied: true, Hard: true, Pass: false, Score: 0,
			Reasons: []string{"data output is empty"},
		}
	}
	if _, ok := parseJSONValue(in.Content); !ok {
		return Verdict{
			Verifier: "data-format", Applied: true, Hard: true, Pass: false, Score: 0,
			Reasons: []string{"data output is not valid JSON; a data task must return one JSON value"},
		}
	}
	return Verdict{
		Verifier: "data-format", Applied: true, Hard: true, Pass: true, Score: 1,
		Reasons: []string{"data output is valid JSON"},
	}
}

// narrationVerifier rejects the narrow class of model output that is only a
// planning/tool preamble, not an artifact. It is intentionally conservative:
// it applies only to short text/document outputs that match a closed phrase
// list. A longer document that happens to contain one of these sentences is
// left to the normal judge/declared checks.
type narrationVerifier struct{}

func (narrationVerifier) Capabilities() []string {
	return []string{project.CapabilityText, project.CapabilityDocument}
}
func (narrationVerifier) Name() string { return "narration" }

var planningNarration = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\btools?\s+available\b`),
	regexp.MustCompile(`(?i)\bi\s+have\s+no\s+tools?\b`),
	regexp.MustCompile(`(?i)\bi(?:'|’)?ll\s+start\s+by\s+checking\b`),
	regexp.MustCompile(`(?i)\bi\s+will\s+start\s+by\s+checking\b`),
	regexp.MustCompile(`(?i)\bi\s+cannot\s+(?:execute|run|read|write|access)\b`),
	regexp.MustCompile(`(?i)\bi\s+can(?:'|’)?t\s+(?:execute|run|read|write|access)\b`),
	regexp.MustCompile(`(?i)\blet\s+me\s+know\s+if\s+you\s+want\b`),
}

func (narrationVerifier) Verify(in Input) Verdict {
	trimmed := strings.TrimSpace(in.Content)
	if trimmed == "" {
		return Verdict{
			Verifier: "narration", Applied: true, Hard: true, Pass: false, Score: 0,
			Reasons: []string{"output is empty"},
		}
	}
	if len(strings.Fields(trimmed)) > 80 {
		return Verdict{Verifier: "narration", Hard: true}
	}
	for _, re := range planningNarration {
		if re.MatchString(trimmed) {
			return Verdict{
				Verifier: "narration", Applied: true, Hard: true, Pass: false, Score: 0,
				Reasons: []string{"output is planning narration, not an artifact"},
			}
		}
	}
	return Verdict{Verifier: "narration", Hard: true}
}
