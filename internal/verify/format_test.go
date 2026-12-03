package verify

import (
	"testing"

	"github.com/tcs76321/athanor/internal/project"
)

func TestDataFormatVerifierRequiresJSON(t *testing.T) {
	r := Default()
	for name, tc := range map[string]struct {
		content string
		pass    bool
	}{
		"object":       {`{"a":1}`, true},
		"array":        {`[{"id":1}]`, true},
		"fenced":       {"```json\n{\"a\":1}\n```", true},
		"wrapper":      {"Here is the result:\n{\"a\":1}", true},
		"prose only":   {"I'll start by checking whether I have any tools available for this task.", false},
		"empty":        {"   ", false},
		"invalid json": {"{not json}", false},
	} {
		res := r.Run(Input{Capability: project.CapabilityData, Content: tc.content})
		if !res.HardDecisive() {
			t.Fatalf("%s: data format gate did not apply: %+v", name, res)
		}
		if res.HardPassed != tc.pass {
			t.Errorf("%s: HardPassed = %v, want %v (reasons=%v)", name, res.HardPassed, tc.pass, res.Reasons)
		}
	}
}

func TestDataFormatPassIsNotAcceptanceDecisive(t *testing.T) {
	res := Default().Run(Input{Capability: project.CapabilityData, Content: `{}`})
	if !res.HardDecisive() || !res.HardPassed {
		t.Fatalf("format pass expected: %+v", res)
	}
	if res.AcceptDecisive() {
		t.Fatalf("valid JSON alone must not accept a data deliverable: %+v", res)
	}
}

func TestDataFormatVerifierWithSchema(t *testing.T) {
	schema := `{"type":"object","required":["a"]}`
	res := Default().Run(Input{
		Capability: project.CapabilityData,
		Content:    `{"a":1}`,
		DataSchema: schema,
	})
	if !res.HardDecisive() || !res.HardPassed {
		t.Fatalf("valid data: %+v", res)
	}
	res = Default().Run(Input{
		Capability: project.CapabilityData,
		Content:    `{"b":1}`,
		DataSchema: schema,
	})
	if !res.HardDecisive() || res.HardPassed {
		t.Fatalf("schema violation passed: %+v", res)
	}
}

func TestNarrationVerifierRejectsOnlyMetaOutput(t *testing.T) {
	r := Default()
	bad := []string{
		"I'll start by checking whether I have any tools available for this task.",
		"I have no tools in this phase.",
		"I cannot execute code or run commands.",
		"Let me know if you want me to continue.",
	}
	for _, content := range bad {
		res := r.Run(Input{Capability: project.CapabilityText, Content: content})
		if !res.HardDecisive() || res.HardPassed {
			t.Errorf("narration %q: %+v, want a hard fail", content, res)
		}
	}
	good := "A short note about the weather. It rained all afternoon and the garden filled with water."
	res := r.Run(Input{Capability: project.CapabilityText, Content: good})
	for _, v := range res.Verifiers {
		if v == "narration" {
			t.Fatalf("narration verifier applied to a normal note: %+v", res)
		}
	}
	// A long document may legitimately mention tools; it must not be treated
	// as narration-only.
	long := "I cannot execute code in this environment, but this document explains the architecture. " +
		"It covers the storage layer, the scheduler, the engine phases, and the recovery model in detail. " +
		"The rest of the document is substantive prose with headings, evidence, and a conclusion about the design. " +
		"The storage layer uses a single writer and a read pool. The scheduler orders ready leaves by priority and ages waiting work. " +
		"The engine persists every transition and recovers from the last committed phase after a crash. " +
		"The recovery model is exercised by a kill -9 test at each phase boundary. " +
		"Each section names its source and links to the relevant decision record. " +
		"The conclusion lists the open questions and the evidence still missing."
	res = r.Run(Input{Capability: project.CapabilityDocument, Content: long})
	for _, v := range res.Verifiers {
		if v == "narration" {
			t.Fatalf("narration verifier applied to a long document: %+v", res)
		}
	}
}
