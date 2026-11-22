package engine

import (
	"context"
	"strings"

	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/project"
)

// stanceForPhase maps a job phase to a composition stance.
func stanceForPhase(phase string) string {
	switch phase {
	case llm.PhasePlanning:
		return "plan"
	case llm.PhaseDiverging:
		return "generate"
	case llm.PhaseEvaluating, llm.PhaseComparing:
		return "verify"
	case llm.PhaseReflecting:
		return "critique"
	case llm.PhaseSynthesizing:
		return "synthesize"
	default:
		return "generate"
	}
}

func personaFromChoice(c ModelChoice) llm.Persona {
	return llm.Persona{
		Role:          "pool",
		Model:         c.Model,
		Family:        c.Family,
		ContextTarget: c.ContextTarget,
		Temperature:   c.Temperature,
	}
}

// personaFor resolves a phase's model. A synthetic `pool:<model>` role names
// a candidate directly; otherwise the composition selector chooses from the
// measured pool. The legacy registry is the fallback when no pool is wired.
func (e *Engine) personaFor(ctx context.Context, phase, role, capability, demand, projectID, jobID string) (llm.Persona, bool) {
	if e.selector != nil && strings.HasPrefix(role, PoolModelPrefix) {
		if c, ok := e.selector.Persona(strings.TrimPrefix(role, PoolModelPrefix)); ok {
			return personaFromChoice(c), true
		}
	}
	if e.selector != nil && capability != "" && e.cfg != nil {
		minContext := e.minContextFor(phase, capability, demand)
		req := ModelRequest{
			Phase:      phase,
			Capability: capability,
			Stance:     stanceForPhase(phase),
			MinContext: minContext,
			ProjectID:  projectID,
			JobID:      jobID,
		}
		if phase == llm.PhaseEvaluating || phase == llm.PhaseComparing {
			req.AvoidFamily = e.generatorFamily(jobID)
		}
		if phase == llm.PhaseDiverging && jobID != "" &&
			(capability == project.CapabilityText || capability == project.CapabilityDocument) &&
			exploreBucket(jobID, 8) == 0 {
			req.Explore = true
		}
		if projectID != "" {
			req.Scope = "project:" + projectID
		}
		if c, ok := e.selector.Choose(ctx, req); ok {
			if req.Explore {
				e.audit(ctx, jobID, map[string]any{
					"event": "cast_exploration", "phase": phase, "model": c.Model,
				})
			}
			if phase == llm.PhaseDiverging && jobID != "" {
				e.rememberGeneratorFamily(jobID, c.Family)
			}
			return personaFromChoice(c), true
		}
	}
	if e.registry == nil {
		return llm.Persona{}, false
	}
	return e.registry.Persona(role)
}

func (e *Engine) generatorFamily(jobID string) string {
	if jobID == "" {
		return ""
	}
	e.castMu.Lock()
	defer e.castMu.Unlock()
	return e.jobFamily[jobID]
}

func (e *Engine) rememberGeneratorFamily(jobID, family string) {
	if jobID == "" || family == "" {
		return
	}
	e.castMu.Lock()
	defer e.castMu.Unlock()
	// The first generator is the cast's representative. A heterogeneous
	// divergence panel may use several families, but the judge's avoid-family
	// signal and the audit need one stable primary rather than the last
	// candidate's family.
	if e.jobFamily[jobID] == "" {
		e.jobFamily[jobID] = family
	}
}

// exploreBucket is a stable, deterministic 1-in-n bucket for budgeted
// exploration. It never uses time or randomness, so a resumed job makes the
// same choice.
func exploreBucket(s string, n int) int {
	if n < 2 {
		return 0
	}
	sum := 0
	for _, r := range s {
		sum = (sum + int(r)) % n
	}
	return sum
}
