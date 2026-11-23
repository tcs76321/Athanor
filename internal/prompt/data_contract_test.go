package prompt

import (
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/llm"
)

func TestDataContractIsPinnedAndDataOnly(t *testing.T) {
	data, err := Assemble(Input{
		Phase:   llm.PhaseDiverging,
		Project: Project{Name: "data", Capability: "data", Goal: "normalize"},
		Task:    Task{Title: "normalize"},
		Ceiling: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data.Text, "DATA OUTPUT CONTRACT") {
		t.Fatalf("data contract missing:\n%s", data.Text)
	}
	found := false
	for _, s := range data.Sections {
		if s.Name == SectionDataContract {
			found = true
			if s.Tokens <= 0 {
				t.Error("data contract has no token weight")
			}
		}
	}
	if !found {
		t.Fatal("data contract section not present")
	}
	if data.Eviction.Suppresses(TierTaskCriteria) {
		t.Error("data contract tier was evicted; tier 2 is pinned")
	}

	text, err := Assemble(Input{
		Phase:   llm.PhaseDiverging,
		Project: Project{Name: "text", Capability: "text", Goal: "write"},
		Task:    Task{Title: "write"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text.Text, "DATA OUTPUT CONTRACT") {
		t.Error("data contract rendered for a text task")
	}
}
