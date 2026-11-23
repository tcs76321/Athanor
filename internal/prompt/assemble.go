package prompt

import (
	"fmt"
	"strings"

	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/project"
)

// runtimePolicy returns the tier-3 (§11.1) phase instructions from §13.1.
// Every phase pins its purpose; judgment phases restate determinism.
func runtimePolicy(phase string, allowQuestions bool) (string, error) {
	switch phase {
	case llm.PhasePlanning:
		base := "PHASE: PLANNING (low temperature 0.2).\nRead the task, project context, and acceptance criteria. Identify missing\ninformation. Propose an implementation plan including tests and\ndocumentation updates."
		if allowQuestions {
			base += "\nIf a task fact only the operator can supply blocks a correct plan, end with a\nsingle line `QUESTION: <one sentence>` and do not invent the answer. Never ask\nabout the verifier, tools, harness, or how you will be scored."
		}
		return base, nil
	case llm.PhaseDiverging:
		return "PHASE: DIVERGENCE (high temperature).\nGenerate candidate solutions that genuinely differ in approach. Explore\northogonal options; avoid premature convergence on one strategy.", nil
	case llm.PhaseEvaluating:
		return "PHASE: EVALUATION (temperature 0.0 — maximally deterministic).\nCheck the work strictly against each acceptance criterion. Identify\nfailures precisely. Do not improvise criteria that were not stated.", nil
	case llm.PhaseRefining:
		return "PHASE: SELF-REFINE (targeted repair).\nRewrite the candidate to fix exactly the failures listed. Keep what already\nworks; change only what is necessary. Output the full corrected artifact,\ncomplete and self-contained.", nil
	case llm.PhaseReflecting:
		return "PHASE: REFLECTION.\nAnalyze why candidates failed. Identify missing constraints. Propose\nimprovements or hybrid approaches.", nil
	case llm.PhaseSynthesizing:
		return "PHASE: SYNTHESIS (low temperature 0.2).\nProduce the final artifact, complete and self-contained. No preamble,\nnarration, or meta-commentary before or after the artifact. If a\nsafety-critical limitation exists, append a single trailing line\nbeginning with LIMITATION: and no other text.", nil
	case llm.PhaseComparing:
		return "PHASE: COMPARISON (temperature 0.0 — maximally deterministic).\nCompare the candidate artifact against the previous best using the\nacceptance criteria and evaluation results. Output a structured verdict:\nwinner (new|previous|none), confidence (0.0-1.0), reasons, and missing\nrequirements.", nil
	default:
		return "", fmt.Errorf("prompt: no runtime policy defined for phase %q (§13.1)", phase)
	}
}

// sectionSpec is one rendered §11.2 section together with the §10.5 tier
// it belongs to (ADR-0023 §2). Rendering happens for every populated
// section; the ladder then decides which tiers survive.
type sectionSpec struct {
	name string
	tier Tier
	text string
}

// renderSections renders every populated §11.2 section, in construction
// order. An empty section is omitted (the pre-T5 `add` contract), which
// is also how a tier becomes "absent" for the ladder: nothing to drop.
func renderSections(in Input) ([]sectionSpec, error) {
	policy, err := runtimePolicy(in.Phase, in.AllowQuestions)
	if err != nil {
		return nil, err
	}
	all := []sectionSpec{
		{SectionSystem, TierStaticSystem, staticSystem},
		{SectionSecurityAndTools, TierStaticSystem, securityAndToolsFor(in.Tools)},
		{SectionRuntimePolicy, TierStaticSystem, policy},
		{SectionProjectContext, TierTaskCriteria, projectContext(in.Project)},
		{SectionTaskContext, TierTaskCriteria, taskContext(in.Task)},
		{SectionAcceptanceCriteria, TierTaskCriteria, criteria(in.Criteria)},
		{SectionDeclaredChecks, TierTaskCriteria, declaredChecksSection(in.Checks)},
		{SectionDataContract, TierTaskCriteria, dataContractSection(in.Project.Capability)},
		{SectionDataSchema, TierTaskCriteria, dataSchemaSection(in.DataSchema)},
		{SectionNotebook, TierTaskCriteria, notebookSection(in.Notebook)},
		{SectionActiveChunk, TierWorkingSet, activeChunkOrEmpty(in.ActiveChunk)},
		{SectionRepositoryWorkingSet, TierWorkingSet, repositoryWorkingSetSection(in.ActiveChunk, in.WorkingSet)},
		{SectionCorrections, TierCorrections, correctionsSection(in.Corrections)},
		{SectionEpisodic, TierEpisodic, episodicSection(in.Episodic)},
		{SectionDormantIndex, TierDormantIndex, dormantIndexSection(in.DormantIndex)},
		{SectionUserPreferences, TierTaskCriteria, userPreferencesSection(in.UserPreferences)},
		{SectionCandidateArtifacts, TierWorkingSet, candidateArtifactsSection(in.Candidates)},
		{SectionEvaluationInstructions, TierInstructions, in.EvaluationInstructions},
		{SectionStrategyNotes, TierInstructions, strategyNotesSection(in.StrategyNotes)},
		{SectionInterruptionNotes, TierInstructions, interruptionNotesSection(in.InterruptionNotes)},
	}
	out := make([]sectionSpec, 0, len(all))
	for _, s := range all {
		if strings.TrimSpace(s.text) == "" {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

// Assemble builds the deterministic prompt. It is a pure function:
// identical inputs produce byte-identical output.
//
// M5-T5 (§10.5, ADR-0023): assembly is two-phase. Every populated section
// is rendered first, priced per tier, and handed to the eviction ladder
// with the caller's ceiling and the job's suppression set; then only the
// surviving tiers are emitted — always in §11.2 construction order, which
// the ladder never touches. With no ceiling (or nothing over it) the
// output is byte-identical to the pre-T5 assembler.
func Assemble(in Input) (Result, error) {
	if in.Project.Name == "" {
		return Result{}, fmt.Errorf("prompt: project name is required")
	}
	if in.Task.Title == "" {
		return Result{}, fmt.Errorf("prompt: task title is required")
	}
	specs, err := renderSections(in)
	if err != nil {
		return Result{}, err
	}

	weights := make(map[Tier]int, len(ladderOrder)+3)
	for _, s := range specs {
		weights[s.tier] += EstimateTokens(s.text)
	}
	report := applyLadder(weights, in.Ceiling, in.Suppressed)

	var sections []Section
	var b strings.Builder
	systemText := &strings.Builder{}
	userText := &strings.Builder{}
	for _, s := range specs {
		if report.Suppresses(s.tier) {
			continue
		}
		sec := Section{Name: s.name, Text: s.text, Tokens: EstimateTokens(s.text)}
		sections = append(sections, sec)
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(sec.Text)
		// §11.2 sections 1–3 form the system message; the rest the user
		// message. The split point is fixed, so output is deterministic.
		switch sec.Name {
		case SectionSystem, SectionSecurityAndTools, SectionRuntimePolicy:
			if systemText.Len() > 0 {
				systemText.WriteString("\n\n")
			}
			systemText.WriteString(sec.Text)
		default:
			if userText.Len() > 0 {
				userText.WriteString("\n\n")
			}
			userText.WriteString(sec.Text)
		}
	}

	// known-issues L5: count the "\n\n" section joins. Derive the total from
	// the two assembled messages rather than summing per-section estimates.
	total := EstimateTokens(systemText.String()) + EstimateTokens(userText.String())

	return Result{
		Text:        b.String(),
		Sections:    sections,
		TotalToken:  total,
		Eviction:    report,
		TierWeights: weights,
		Messages: []llm.Message{
			{Role: "system", Content: systemText.String()},
			{Role: "user", Content: userText.String()},
		},
	}, nil
}

func projectContext(p Project) string {
	var b strings.Builder
	b.WriteString("PROJECT\n")
	fmt.Fprintf(&b, "name: %s\n", p.Name)
	fmt.Fprintf(&b, "capability: %s\n", p.Capability)
	fmt.Fprintf(&b, "goal: %s", p.Goal)
	return b.String()
}

func taskContext(t Task) string {
	var b strings.Builder
	b.WriteString("TASK\n")
	fmt.Fprintf(&b, "title: %s\n", t.Title)
	if t.Description != "" {
		fmt.Fprintf(&b, "description: %s\n", t.Description)
	}
	if t.TestCommand != "" {
		b.WriteString("verification command (the artifact must pass this):\n")
		b.WriteString(t.TestCommand)
	}
	return strings.TrimRight(b.String(), "\n")
}

// criteria renders acceptance criteria as a numbered list. Input order is
// preserved verbatim — criteria are requirements, not suggestions.
func criteria(cs []string) string {
	if len(cs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("ACCEPTANCE CRITERIA (all must be met)\n")
	for i, c := range cs {
		fmt.Fprintf(&b, "%d. %s", i+1, c)
		if i < len(cs)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// declaredChecksSection renders the operator-declared, machine-checkable
// requirements. It sits beside the criteria in tier 2 so the exact limits a
// parser will enforce can never be evicted or left implicit.
func declaredChecksSection(checks []string) string {
	if len(checks) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("DECLARED CHECKS (hard requirements; a parser will verify them)\n")
	for _, check := range checks {
		if strings.TrimSpace(check) == "" {
			continue
		}
		b.WriteString("- ")
		b.WriteString(check)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// notebookSection renders the job's persistent working memory. It is pinned
// so a plan or an observed failure cannot be evicted by context pressure.
func notebookSection(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("WORKING NOTES (persistent; recorded by earlier phases; a later plan supersedes an earlier one when they conflict)\n")
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		b.WriteString("- ")
		b.WriteString(line)
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// dataContractSection is the unconditional output contract for a `data`
// task. It applies with or without an operator schema: the schema is a shape
// constraint, not the only reason a data artifact must be JSON. It lives in
// tier 2 beside the schema so the model always sees it.
func dataContractSection(capability string) string {
	if capability != project.CapabilityData {
		return ""
	}
	return "DATA OUTPUT CONTRACT (hard requirement)\n" +
		"Return exactly one JSON value: an object or an array. Do not return prose, " +
		"planning narration, tool commentary, markdown fences, or an explanation. " +
		"If a schema is present, the value must validate against it."
}

// dataSchemaSection renders the operator's JSON Schema as a hard requirement.
// It lives in tier 2 (pinned) deliberately: before P0 the schema was only a
// dormant chunk, the engine does not let the model call context_swap (ADR-0080),
// and every data candidate therefore failed with "output is not valid JSON" or
// emitted prose. The input data remains the working set; this is the contract
// against which it must be shaped.
func dataSchemaSection(schema string) string {
	schema = strings.TrimSpace(schema)
	if schema == "" {
		return ""
	}
	return "DATA SCHEMA (hard requirement; the output must validate against it)\n" +
		schema + "\n" +
		"Produce only data that validates: no prose and no fields the schema does not define."
}
