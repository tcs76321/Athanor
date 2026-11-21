package llm

import (
	"fmt"

	"github.com/tcs76321/athanor/internal/config"
)

// Capability names (§6.2). The set is closed per the tasks table CHECK.
const (
	CapabilityText     = "text"
	CapabilityCode     = "code"
	CapabilityDocument = "document"
	CapabilityData     = "data"
	CapabilityMedia    = "media"
)

// FloorFor maps a project capability to its context floor (§12.6).
//
// M1 mapping (documented simplification): code → coding_floor, document →
// document_floor, and text/data/media → simple_floor. research_floor
// belongs to the research *workflow* (M4) rather than an capability and is
// consulted once that workflow exists. Data/media depth is deliberately
// deferred (ROADMAP backlog).
func FloorFor(capability string, ce config.ContextEngine) (int, bool) {
	switch capability {
	case CapabilityCode:
		return ce.CodingFloor, true
	case CapabilityDocument:
		return ce.DocumentFloor, true
	case CapabilityText, CapabilityData, CapabilityMedia:
		return ce.SimpleFloor, true
	default:
		return 0, false
	}
}

// floorApplies implements the §12.6 rule: floors bind to the personas
// whose phases consume full-fidelity content chunks (main, alternative,
// security, wide). tall is exempt during Planning and DAG Decomposition
// only — those phases work from task descriptions, acceptance criteria,
// and Dormant Index metadata, not raw code (ADR-0002).
func floorApplies(role, phase string) bool {
	if role == RoleTall && phase == PhasePlanning {
		return false
	}
	switch role {
	case RoleMain, RoleAlternative, RoleSecurity, RoleWide, RoleTall:
		return true
	default:
		// ADR-0104: a pool-selected model has no legacy role name; it still
		// consumes full-fidelity content, so the floor applies (fail closed).
		return true
	}
}

// Verdict is the outcome of a feasibility check (§12.3 / §12.6).
type Verdict struct {
	// Feasible is true when Available >= Required.
	Feasible bool
	// Required is max(persona_context_target, role_applicable_floor) —
	// context is never silently reduced below either bound.
	Required int
	// Available is what the caller can actually give this call. In M1 the
	// executor passes the persona's effective context; later milestones
	// derive it from hardware (§12.3 formula).
	Available int
	// Recommendation is the §12.3 escalation path, human-readable, for
	// logging to the EventLog and pausing the job. Empty when feasible.
	Recommendation string
}

// Check computes context feasibility for one (persona, phase) pair under
// a project capability. Pure function: pausing the job and logging the
// recommendation is the executor's job, so the escalation path stays
// testable without a running daemon.
//
// unknown capability → infeasible with an explicit recommendation (fail
// closed rather than pretend a floor of 0 is fine).
func Check(p Persona, phase, capability string, available int, ce config.ContextEngine) Verdict {
	v := Verdict{Available: available, Required: p.ContextTarget}
	if floor, ok := FloorFor(capability, ce); ok && floorApplies(p.Role, phase) {
		if floor > v.Required {
			v.Required = floor
		}
	} else if !ok {
		v.Recommendation = fmt.Sprintf(
			"unknown capability %q: no context floor defined (ARCHITECTURE §6.2)", capability)
		return v
	}
	if available >= v.Required {
		v.Feasible = true
		return v
	}
	v.Recommendation = fmt.Sprintf(
		"context floor violated for persona %q in phase %q: %d available < %d required "+
			"(persona target %d, capability floor applies: %t). Per §12.3: try another persona, "+
			"a smaller model with larger context, or reduce task scope explicitly; escalate to HITL "+
			"if quality may be compromised. Athanor never silently truncates context.",
		p.Role, phase, available, v.Required, p.ContextTarget, floorApplies(p.Role, phase))
	return v
}
