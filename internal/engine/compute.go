package engine

import (
	"context"
	"log/slog"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/corrections"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/policy"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/verify"
)

// SetVerifiers wires the F4-T3 deterministic verifier registry. A nil
// registry uses verify.Default().
func (e *Engine) SetVerifiers(r *verify.Registry) { e.verifiers = r }

// verifierRegistry resolves the verifier set, defaulting to the in-tree one.
func (e *Engine) verifierRegistry() *verify.Registry {
	if e.verifiers == nil {
		return verify.Default()
	}
	return e.verifiers
}

// actualCrossFamily resolves the families the pool will actually use for the
// generator and judge phases. The legacy registry path is only a fallback:
// when a measured pool is wired, its model families are the ones that matter
// for the cross-family acceptance gate and its audit.
func (e *Engine) actualCrossFamily(ctx context.Context, j job.Job, p project.Project, t project.Task,
	generatorRole, judgeRole string) (gen, judge string, ok bool) {
	capability := project.CapabilityFor(p, t)
	gen = e.generatorFamily(j.ID)
	if gen == "" {
		if gp, gok := e.personaFor(ctx, llm.PhaseDiverging, generatorRole, capability, project.ContextDemand(p, t), p.ID, j.ID); gok {
			gen = gp.Family
		}
	}
	jp, jok := e.personaFor(ctx, llm.PhaseComparing, judgeRole, capability, project.ContextDemand(p, t), p.ID, j.ID)
	if !jok {
		return gen, "", false
	}
	judge = jp.Family
	if gen == "" || judge == "" {
		return gen, judge, false
	}
	return gen, judge, gen != judge
}

// planFor resolves a job's compute plan through the policy seam. It gathers
// the task features (archetype, criteria count, the planner's difficulty
// hint, recent outcome history) and the operator ceilings, then asks the
// policy. A nil policy uses policy.Default, which reproduces pre-F4 behavior.
func (e *Engine) planFor(ctx context.Context, j job.Job, p project.Project, t project.Task) policy.Plan {
	in := e.planInputs(ctx, j, p, t)
	plan := e.decidePlan(in)
	e.applyLearnedSelection(ctx, in, &plan)
	return plan
}

// planInputs assembles the pure policy input from persisted state.
func (e *Engine) planInputs(ctx context.Context, j job.Job, p project.Project, t project.Task) policy.Inputs {
	capability := project.CapabilityFor(p, t)
	in := policy.Inputs{
		Features: policy.Features{
			Archetype:     capability,
			CriteriaCount: len(t.Criteria),
			Difficulty:    e.state.Difficulty(ctx, j.ID),
			JobKey:        j.ID,
			Attempt:       e.taskAttemptIndex(ctx, t.ID, j.ID),
		},
		Limits: policy.Limits{
			CandidatesCeiling: 1,
			ReflectionCeiling: policy.DefaultReflectionLoops,
		},
	}
	if e.cfg != nil {
		in.Limits.CandidatesCeiling = e.cfg.Execution.DivergenceCandidates
		in.Limits.ReflectionCeiling = e.cfg.Execution.MaxReflectionLoopsValue()
		// §13.1: a hard task may raise candidates up to this ceiling (M9-T4).
		if h := e.cfg.Execution.MaxHardTaskVariations; h > 0 {
			in.Limits.HardCandidatesCeiling = h
		}
	}
	if e.history != nil {
		if samples, rate, err := e.history.RecentStats(ctx, capability, 20); err == nil {
			in.Features.RecentSamples = samples
			in.Features.RecentAcceptRate = rate
		}
		// M8-T10: per-operation counts feed the exploration floor.
		if oph, ok := e.history.(StrategyOperationHistory); ok {
			if m, err := oph.OperationSamples(ctx, capability, 20); err == nil {
				in.Features.OperationSamples = m
			}
		}
	}
	// F4-T7a: an active insight can bias the divergence persona. Proposed
	// insights are excluded by the lister, so they never reach here.
	if e.insights != nil {
		if lister, ok := e.insights.(StrategyInsightLister); ok {
			if pref := e.preferredDivergencePersona(ctx, lister, capability); pref != "" {
				in.Features.PreferredDivergencePersona = pref
			}
		}
	}
	return in
}

// taskAttemptIndex returns the 1-based position of jobID among its task's jobs
// in creation order — the attempt number (ADR-0074). It returns 0 when it
// cannot be determined, which the escalation treats as a first attempt (no
// escalation). The task's job set is stable for the life of a job (the
// scheduler creates the next job only after the current one is terminal), so
// the value is consistent across the phases that call planFor.
func (e *Engine) taskAttemptIndex(ctx context.Context, taskID, jobID string) int {
	if e.jobs == nil || taskID == "" {
		return 0
	}
	js, err := e.jobs.ByTask(ctx, taskID)
	if err != nil {
		return 0
	}
	for i, j := range js {
		if j.ID == jobID {
			return i + 1
		}
	}
	return 0
}

// decidePlan runs the configured policy and applies the operator-selected
// judge persona as a bound on the judgment phases. The default
// (execution.judge_persona: security) is a no-op.
func (e *Engine) decidePlan(in policy.Inputs) policy.Plan {
	var plan policy.Plan
	if e.policy == nil {
		plan = policy.Default{}.Decide(in)
	} else {
		plan = e.policy.Decide(in)
	}
	// ADR-0074 §3: a retry escalates compute up the fixed ladder, bounded by
	// the ceilings. The first attempt (Attempt <= 1) is never escalated, so a
	// first-pass benchmark is unaffected.
	plan = policy.Escalate(plan, in.Features.Attempt, in)
	if e.cfg != nil {
		// F4-T4 quorum: the operator's execution.policy.judge_count is
		// authoritative over any policy-supplied value and applies to the
		// COMPARISON phase's LLM judge, in either judge_mode (llm or
		// verifier). The evaluation phase makes a single advisory judge call
		// (verifier-first selection decides there), so count > 1 decorrelates
		// the accept/reject decision only (known-issues M8).
		plan.JudgeCount = e.cfg.Execution.JudgeCountValue()
		// The operator-selected judge mode is a bound on the plan (F4-T3).
		if e.cfg.Execution.JudgeModeSelection() == config.JudgeModeVerifier {
			plan.JudgeMode = policy.JudgeVerifier
		}
		if jp := e.cfg.Execution.JudgePersona; jp != "" {
			if plan.ModelRouting == nil {
				plan.ModelRouting = map[string]string{}
			}
			plan.ModelRouting[policy.PhaseEvaluating] = jp
			plan.ModelRouting[policy.PhaseComparing] = jp
		}
		// F4-T5 heterogeneous diversity: cycle candidates across the
		// generator and the `alternative` persona so a non-trivial task
		// draws from more than one source. A custom policy may set
		// DivergenceRoles explicitly; this is only the default.
		if e.cfg.Execution.HeterogeneousDiversityEnabled() && plan.Candidates >= 2 && len(plan.DivergenceRoles) == 0 {
			gen := plan.ModelRouting[policy.PhaseDiverging]
			if gen == "" {
				gen = llm.RoleMain
			}
			if gen == llm.RoleAlternative {
				plan.DivergenceRoles = []string{llm.RoleAlternative}
			} else {
				plan.DivergenceRoles = []string{gen, llm.RoleAlternative}
			}
		}
	}
	// M8-T9: the anti-rut reset (ADR-0064 §5). On a novel task class, drop
	// the learned persona bias so specialisation does not steer a genuinely
	// new problem; the plan stays on the shipped default path. Controlled
	// by execution.policy.novelty_reset (auto|reset|keep).
	// M8-T9 / M8-T29: the anti-rut reset and the exploration blend share one
	// novelty_reset mode. `keep` never drops learned bias; `reset` always
	// does; `auto` drops it when the class is novel (the reset) and, even on a
	// familiar class, occasionally (the exploration blend — deterministic per
	// job) so evidence keeps accruing. This is G8's "exploration randomness".
	switch e.noveltyMode() {
	case config.NoveltyResetKeep:
		// keep the learned bias; no reset, no exploration
	case config.NoveltyResetReset:
		plan.NoveltyReset = true
		return plan
	default: // auto
		if plan.Novelty >= policy.NoveltyThreshold {
			plan.NoveltyReset = true
			return plan
		}
		if policy.Explore(in.Features.JobKey, plan.Novelty) {
			plan.Exploration = true
			return plan
		}
	}
	// F4-T7a: an active insight's preferred persona leads divergence. Applied
	// after the heterogeneity default so the insight always wins position 0.
	if pref := in.Features.PreferredDivergencePersona; pref != "" {
		alt := llm.RoleAlternative
		if pref == alt {
			alt = llm.RoleMain
		}
		plan.DivergenceRoles = []string{pref, alt}
		plan.InsightBias = pref
	}
	return plan
}

// noveltyMode resolves the novelty_reset selection ("auto" | "reset" |
// "keep"), defaulting to auto. It gates both the anti-rut reset (M8-T9) and
// the exploration blend (M8-T29).
func (e *Engine) noveltyMode() string {
	if e.cfg != nil {
		return e.cfg.Execution.NoveltyResetSelection()
	}
	return config.NoveltyResetAuto
}

// roleFor resolves the persona serving a phase through the plan's
// ModelRouting, falling back to the engine's historical role.
func (e *Engine) roleFor(plan policy.Plan, phase, fallback string) string {
	if r, ok := plan.ModelRouting[phase]; ok && r != "" {
		return r
	}
	return fallback
}

// auditComputePlan records the resolved plan (ADR-0044: the decision is
// audited so outcomes can be attributed to it). `stage` distinguishes the
// pre-planning profile resolution from the post-planning divergence
// resolution (which can see the difficulty hint).
func (e *Engine) auditComputePlan(ctx context.Context, jobID, stage string, plan policy.Plan) {
	e.audit(ctx, jobID, map[string]any{
		"event":                "compute_planned",
		"stage":                stage,
		"candidates":           plan.Candidates,
		"max_reflection_loops": plan.MaxReflectionLoops,
		"judge_mode":           string(plan.JudgeMode),
		"judge_count":          plan.JudgeCount,
		"model_routing":        plan.ModelRouting,
		"divergence_roles":     plan.DivergenceRoles,
		"operations":           plan.Operations, // M8-T8: the eligible set
	})
	// F4-T7a: record the feedback→policy bias once, at the divergence stage
	// (the profile-stage plan runs before insights are relevant to the run).
	if stage == "divergence" && plan.InsightBias != "" {
		e.audit(ctx, jobID, map[string]any{
			"event": "policy_biased_from_insight", "persona": plan.InsightBias,
		})
	}
	// M8-T9: record that the anti-rut reset dropped the learned bias.
	if stage == "divergence" && plan.NoveltyReset {
		e.audit(ctx, jobID, map[string]any{
			"event": "novelty_reset", "novelty": plan.Novelty,
		})
	}
	// M8-T29: record that the exploration blend dropped the learned bias.
	if stage == "divergence" && plan.Exploration {
		e.audit(ctx, jobID, map[string]any{
			"event": "exploration", "novelty": plan.Novelty,
		})
	}
}

// isJudgmentPhase reports whether a phase adjudicates outputs and so must not
// spend its token budget on hidden reasoning (F4-T8).
func isJudgmentPhase(phase string) bool {
	return phase == llm.PhaseEvaluating || phase == llm.PhaseComparing
}

// thinkFlag renders a *ThinkMode for the audit log: a level string, a boolean,
// or nil when unset.
func thinkFlag(t *llm.ThinkMode) any {
	if t == nil {
		return nil
	}
	if t.Level != "" {
		return t.Level
	}
	return t.Enabled
}

// resolveThink maps configuration and phase to the wire control. Judgment
// phases are always off (F4-T8); a configured level applies to generation
// only. An empty level keeps the boolean Think setting.
func resolveThink(in config.Inference, phase string) *llm.ThinkMode {
	if isJudgmentPhase(phase) {
		return llm.Off()
	}
	switch in.ThinkLevel {
	case "off":
		return llm.Off()
	case "low", "medium", "high":
		return llm.At(in.ThinkLevel)
	}
	if in.Think != nil && *in.Think {
		return llm.At("")
	}
	return llm.Off()
}

// recordFailureCorrection captures a phase failure as a runtime_error
// CorrectionRecord (§18.1). Best-effort: a capture failure is logged, never
// fatal — the job has already failed.
func (e *Engine) recordFailureCorrection(ctx context.Context, jobID, projectID string, phase job.State, cause error) {
	if e.corrections == nil {
		return
	}
	if _, err := e.corrections.Capture(ctx, corrections.CaptureInput{
		Source: corrections.SourceRuntimeError, JobID: jobID, ProjectID: projectID,
		Detail: cause.Error() + " (phase " + string(phase) + ")",
	}); err != nil {
		slog.Error("engine: recording failure correction", "job", jobID, "err", err)
	}
}
