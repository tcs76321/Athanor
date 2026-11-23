package planning

import (
	"encoding/json"
	"fmt"
	"strings"
)

// BuildPrompt is the closed plan-generation contract.
func BuildPrompt(req Request) string {
	switch req.Phase {
	case "single":
		return buildSinglePrompt(req)
	case "seed":
		return buildSeedPrompt(req)
	case "seed_one":
		return buildSeedOnePrompt(req)
	case "expand":
		return buildExpandPrompt(req)
	case "revise":
		return buildRevisePrompt(req)
	}
	var b strings.Builder
	b.WriteString("You are Athanor's planning agent. Produce exactly 3 distinct plans for the chosen direction below. A plan is a short, ordered first iteration, not a fixed-length schedule.\n\n")
	fmt.Fprintf(&b, "GOAL: %s\n\n", strings.TrimSpace(req.Goal))
	if req.Boundaries != "" {
		fmt.Fprintf(&b, "BOUNDARIES:\n%s\n\n", strings.TrimSpace(req.Boundaries))
	}
	fmt.Fprintf(&b, "CHOSEN DIRECTION: %s\n", req.OptionTitle)
	if req.Outcome != "" {
		fmt.Fprintf(&b, "OUTCOME: %s\n", req.Outcome)
	}
	if req.Method != "" {
		fmt.Fprintf(&b, "METHOD: %s\n", req.Method)
	}
	if req.Scope != "" {
		fmt.Fprintf(&b, "SCOPE: %s\n", req.Scope)
	}
	if req.Check != "" {
		fmt.Fprintf(&b, "CHECK: %s\n", req.Check)
	}
	if len(req.Sources) > 0 {
		b.WriteString("\nALLOWED SOURCES:\n")
		for _, s := range req.Sources {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	b.WriteString("\nReturn ONLY a JSON array of exactly 3 objects. Each object: {title, summary, tasks:[{title, description, capability, criteria:[...]}], risks:[...], assumptions:[...]}.\n")
	b.WriteString("RULES:\n")
	b.WriteString("- The plans must be genuinely different: one smallest verifiable slice, one deepest coverage, one lowest-risk sequence. Name the stance in the title or summary.\n")
	b.WriteString("- Tasks must be concrete and ordered; include 4–8 tasks per plan.\n")
	b.WriteString("- capability must be one of: code, data, document, text, media.\n")
	b.WriteString("- Every task must be small enough to finish in one job and have at least one acceptance criterion.\n")
	b.WriteString("- Do not estimate time, cost, human effort, or required skills; Athanor runs locally under its own budget.\n")
	b.WriteString("- Cite only the allowed sources; do not invent data or citations.\n")
	b.WriteString("- Output only the JSON array, no markdown or commentary.\n")
	if repair := strings.TrimSpace(req.Repair); repair != "" {
		if len(repair) > 500 {
			repair = repair[:500] + "…"
		}
		b.WriteString("\nREPAIR REQUIRED: the previous response was rejected: " + repair + "\n")
		b.WriteString("Return ONE JSON array of exactly three complete plan objects. Every object must include title, summary, tasks with title/description/capability/criteria, risks, and assumptions. Do not return two arrays, concatenated objects, or a partial object.\n")
	}
	return b.String()
}

// buildSinglePrompt is the direct on-ramp: one complete, reviewable plan in a
// single model call. The operator either approves it or asks for alternatives.
func buildSinglePrompt(req Request) string {
	var b strings.Builder
	b.WriteString("You are Athanor's planning agent. Produce exactly one concrete, ordered plan for the goal and direction below.\n\n")
	writePlanningContext(&b, req)
	b.WriteString("\nReturn ONLY one JSON object: {title, summary, tasks:[{key, title, description, capability, depends_on:[...], criteria:[...]}], risks:[...], assumptions:[...]}.\n")
	b.WriteString("RULES:\n")
	b.WriteString("- Include 3–6 tasks, ordered; each task is small enough to finish in one job.\n")
	b.WriteString("- capability must be one of: code, data, document, text, media.\n")
	b.WriteString("- Every task needs at least one observable acceptance criterion.\n")
	b.WriteString("- Use explicit task keys and depends_on edges. Do not create cycles.\n")
	b.WriteString("- The goal is precise; do not invent scope, audiences, or requirements that are not stated or clearly implied.\n")
	writePlanningRules(&b, req)
	return b.String()
}

// buildSeedPrompt is the first of four calls: three compact plan seeds, one
// per stance. The seeds are scaffolding; expansion calls produce the full
// plans.
func buildSeedPrompt(req Request) string {
	var b strings.Builder
	b.WriteString("You are Athanor's planning scout. Produce exactly three distinct plan seeds for the chosen direction below. A seed is a compact scaffold, not a complete plan.\n\n")
	writePlanningContext(&b, req)
	b.WriteString("\nReturn ONLY a JSON array of exactly 3 objects. Each object: {stance, title, summary, task_titles:[...], risks:[...], assumptions:[...]}.\n")
	b.WriteString("RULES:\n")
	b.WriteString("- stance must be exactly one of: smallest, deepest, lowest_risk. Use each once.\n")
	b.WriteString("- smallest is the smallest verifiable slice; deepest is the deepest useful coverage; lowest_risk is the sequence that retires the most uncertainty first.\n")
	b.WriteString("- Give each seed 3–6 concrete task titles. Do not write task descriptions or criteria here.\n")
	b.WriteString("- The seeds must be genuinely different; do not vary only the wording.\n")
	writePlanningRules(&b, req)
	return b.String()
}

// buildSeedOnePrompt asks for exactly one seed for a specific stance. It is
// the bounded repair path when the model returns fewer than three seeds in the
// combined seed call.
func buildSeedOnePrompt(req Request) string {
	var b strings.Builder
	b.WriteString("You are Athanor's planning scout. Produce exactly ONE plan seed for the stance below.\n\n")
	writePlanningContext(&b, req)
	fmt.Fprintf(&b, "\nSTANCE: %s\n", req.SeedStance)
	fmt.Fprintf(&b, "STANCE MEANING: %s\n", stanceMeaning(req.SeedStance))
	b.WriteString("\nReturn ONLY one JSON object: {stance, title, summary, task_titles:[...], risks:[...], assumptions:[...]}.\n")
	b.WriteString("RULES:\n")
	fmt.Fprintf(&b, "- stance must be exactly %q.\n", req.SeedStance)
	b.WriteString("- Give the seed 3–6 concrete task titles. Do not write task descriptions or criteria here.\n")
	writePlanningRules(&b, req)
	return b.String()
}

func stanceMeaning(stance string) string {
	switch stance {
	case StanceSmallest:
		return "the smallest verifiable slice; the shortest path to a checkable result"
	case StanceDeepest:
		return "the deepest useful coverage; the plan that retires the most important unknowns"
	case StanceLowestRisk:
		return "the lowest-risk sequence; retire uncertainty before committing to a larger build"
	default:
		return "a distinct, useful plan shape"
	}
}

// buildExpandPrompt is one expansion call: turn exactly one seed into one
// complete plan, preserving its stance and differentiating it from the other
// seeds. This is the single polish pass; a repair retry only fixes malformed
// output.
func buildExpandPrompt(req Request) string {
	var b strings.Builder
	b.WriteString("You are Athanor's planning agent. Expand exactly ONE seed into one complete, executable plan. This is the single expansion/polish pass for this plan; do not return other plans.\n\n")
	writePlanningContext(&b, req)
	if req.Seed != nil {
		fmt.Fprintf(&b, "\nSEED TO EXPAND:\n- stance: %s\n- title: %s\n- summary: %s\n- task titles: %s\n", req.Seed.Stance, req.Seed.Title, req.Seed.Summary, strings.Join(req.Seed.TaskTitles, " | "))
	}
	if len(req.OtherSeeds) > 0 {
		b.WriteString("\nOTHER SEEDS (do not merge into this plan; make this one clearly different):\n")
		for _, s := range req.OtherSeeds {
			fmt.Fprintf(&b, "- %s [%s]: %s\n", s.Title, s.Stance, s.Summary)
		}
	}
	b.WriteString("\nReturn ONLY one JSON object: {stance, title, summary, tasks:[{key, title, description, capability, depends_on:[...], criteria:[...]}], risks:[...], assumptions:[...]}.\n")
	b.WriteString("RULES:\n")
	b.WriteString("- Preserve the seed's stance exactly. Do not turn it into a different stance.\n")
	b.WriteString("- Include 4–8 tasks. Each task needs a unique key, a concrete description, a capability, and at least one acceptance criterion.\n")
	b.WriteString("- depends_on lists task keys; the graph must be acyclic. A task with no dependencies may start in parallel.\n")
	b.WriteString("- capability must be one of: code, data, document, text, media.\n")
	b.WriteString("- Do not estimate time, cost, human effort, or required skills; Athanor runs locally under its own budget.\n")
	b.WriteString("- Cite only the allowed sources; do not invent data or citations.\n")
	b.WriteString("- Output only the JSON object, with no markdown or commentary.\n")
	if repair := strings.TrimSpace(req.Repair); repair != "" {
		if len(repair) > 500 {
			repair = repair[:500] + "…"
		}
		b.WriteString("\nREPAIR REQUIRED: the previous response was rejected: " + repair + "\n")
		b.WriteString("Return ONE complete JSON object with stance, title, summary, 4–8 tasks (key/title/description/capability/depends_on/criteria), risks, and assumptions. Do not return an array of plans or a partial object.\n")
	}
	return b.String()
}

func buildRevisePrompt(req Request) string {
	var b strings.Builder
	b.WriteString("You are Athanor's plan editor. Revise exactly one existing plan according to the operator's instruction.\n\n")
	writePlanningContext(&b, req)
	b.WriteString("\nOPERATOR INSTRUCTION:\n")
	b.WriteString(strings.TrimSpace(req.Instruction))
	b.WriteString("\n\nCURRENT PLAN (JSON):\n")
	if req.Current != nil {
		raw, _ := json.Marshal(map[string]any{
			"title": req.Current.Title, "summary": req.Current.Summary,
			"tasks": req.Current.Tasks, "risks": req.Current.Risks,
			"assumptions": req.Current.Assumptions,
		})
		b.Write(raw)
	}
	b.WriteString("\n\nReturn ONLY one JSON object: {title, summary, tasks:[{key, title, description, capability, depends_on:[...], criteria:[...]}], risks:[...], assumptions:[...]}.\n")
	b.WriteString("RULES:\n")
	b.WriteString("- Preserve the plan's intent unless the instruction changes it. Keep task keys stable when possible; update depends_on consistently.\n")
	b.WriteString("- Keep 2–10 tasks. Every task needs a title, a concrete description, a valid capability, and at least one acceptance criterion.\n")
	b.WriteString("- capability must be one of: code, data, document, text, media.\n")
	b.WriteString("- The task graph must be acyclic. Do not invent facts, URLs, citations, or scope the operator did not request.\n")
	b.WriteString("- If the instruction is to trim to an MVP, keep the smallest verifiable slice and move the rest into assumptions or risks.\n")
	b.WriteString("- Do not estimate time, cost, human effort, or required skills.\n")
	b.WriteString("- Output only the JSON object, no markdown or commentary.\n")
	if repair := strings.TrimSpace(req.Repair); repair != "" {
		if len(repair) > 500 {
			repair = repair[:500] + "…"
		}
		b.WriteString("\nREPAIR REQUIRED: the previous revision was rejected: " + repair + "\nReturn one complete amended plan object.\n")
	}
	return b.String()
}

func writePlanningContext(b *strings.Builder, req Request) {
	fmt.Fprintf(b, "GOAL: %s\n", strings.TrimSpace(req.Goal))
	if req.Boundaries != "" {
		fmt.Fprintf(b, "BOUNDARIES:\n%s\n", strings.TrimSpace(req.Boundaries))
	}
	if len(req.Directions) > 0 {
		b.WriteString("SELECTED DIRECTIONS (the first is the lead; the rest are compose companions):\n")
		for i, d := range req.Directions {
			role := "compose"
			if i == 0 {
				role = "lead"
			}
			fmt.Fprintf(b, "- [%s] %s\n", role, d.Title)
			if d.Outcome != "" {
				fmt.Fprintf(b, "  outcome: %s\n", d.Outcome)
			}
			if d.Method != "" {
				fmt.Fprintf(b, "  method: %s\n", d.Method)
			}
			if d.FirstSlice != "" {
				fmt.Fprintf(b, "  first slice: %s\n", d.FirstSlice)
			}
			if d.Check != "" {
				fmt.Fprintf(b, "  check: %s\n", d.Check)
			}
			if d.Scope != "" {
				fmt.Fprintf(b, "  scope: %s\n", d.Scope)
			}
		}
		b.WriteString("The plan must cover the lead direction and every compose companion in one ordered first iteration. Do not silently drop a selected direction; keep the union bounded and order it so the first checkable slice comes first.\n")
	} else {
		fmt.Fprintf(b, "CHOSEN DIRECTION: %s\n", req.OptionTitle)
		if req.Outcome != "" {
			fmt.Fprintf(b, "OUTCOME: %s\n", req.Outcome)
		}
		if req.Method != "" {
			fmt.Fprintf(b, "METHOD: %s\n", req.Method)
		}
		if req.Scope != "" {
			fmt.Fprintf(b, "SCOPE: %s\n", req.Scope)
		}
		if req.Check != "" {
			fmt.Fprintf(b, "CHECK: %s\n", req.Check)
		}
	}
	if len(req.Sources) > 0 {
		b.WriteString("ALLOWED SOURCES:\n")
		for _, s := range req.Sources {
			fmt.Fprintf(b, "- %s\n", s)
		}
	}
}

func writePlanningRules(b *strings.Builder, req Request) {
	b.WriteString("- Do not estimate time, cost, human effort, or required skills; Athanor runs locally under its own budget.\n")
	b.WriteString("- Cite only the allowed sources; do not invent data or citations.\n")
	b.WriteString("- Output only the requested JSON, no markdown or commentary.\n")
	if repair := strings.TrimSpace(req.Repair); repair != "" {
		if len(repair) > 500 {
			repair = repair[:500] + "…"
		}
		b.WriteString("\nREPAIR REQUIRED: the previous response was rejected: " + repair + "\n")
		b.WriteString("Return exactly three complete seed objects, one per stance.\n")
	}
}
