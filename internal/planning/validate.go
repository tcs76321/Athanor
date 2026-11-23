package planning

import (
	"fmt"
	"strings"

	"github.com/tcs76321/athanor/internal/project"
)

// ValidateSeeds enforces the three-stance scaffold: exactly three distinct
// stances, each with a title, summary, and 3–6 task titles.
var allStances = []string{StanceSmallest, StanceDeepest, StanceLowestRisk}

// ValidateSeed normalizes and validates one seed scaffold.
func ValidateSeed(s Seed) (Seed, error) {
	s.Stance = strings.ToLower(strings.TrimSpace(s.Stance))
	switch s.Stance {
	case StanceSmallest, StanceDeepest, StanceLowestRisk:
	default:
		return Seed{}, fmt.Errorf("planning: unknown stance %q", s.Stance)
	}
	if strings.TrimSpace(s.Title) == "" || strings.TrimSpace(s.Summary) == "" {
		return Seed{}, fmt.Errorf("planning: seed %q needs a title and summary", s.Stance)
	}
	if len(s.TaskTitles) < 3 || len(s.TaskTitles) > 6 {
		return Seed{}, fmt.Errorf("planning: seed %q has %d task titles (want 3–6)", s.Stance, len(s.TaskTitles))
	}
	return s, nil
}

// ValidateSeeds enforces the three-stance scaffold: exactly three distinct
// stances, each with a title, summary, and 3–6 task titles.
func ValidateSeeds(seeds []Seed) ([]Seed, error) {
	if len(seeds) != 3 {
		return nil, fmt.Errorf("planning: need exactly 3 seeds, got %d", len(seeds))
	}
	seen := map[string]bool{}
	out := make([]Seed, 0, 3)
	for _, s := range seeds {
		s, err := ValidateSeed(s)
		if err != nil {
			return nil, err
		}
		if seen[s.Stance] {
			return nil, fmt.Errorf("planning: duplicate stance %q", s.Stance)
		}
		seen[s.Stance] = true
		out = append(out, s)
	}
	return out, nil
}

// seedSet keeps the first valid seed per stance. Invalid or duplicate entries
// are ignored so one malformed object cannot discard the usable seeds.
func seedSet(seeds []Seed) map[string]Seed {
	out := map[string]Seed{}
	for _, s := range seeds {
		v, err := ValidateSeed(s)
		if err != nil {
			continue
		}
		if _, ok := out[v.Stance]; !ok {
			out[v.Stance] = v
		}
	}
	return out
}

func orderedSeeds(set map[string]Seed) []Seed {
	out := make([]Seed, 0, len(allStances))
	for _, stance := range allStances {
		if s, ok := set[stance]; ok {
			out = append(out, s)
		}
	}
	return out
}

func missingStances(set map[string]Seed) []string {
	var out []string
	for _, stance := range allStances {
		if _, ok := set[stance]; !ok {
			out = append(out, stance)
		}
	}
	return out
}

// ValidateExpanded validates one expanded plan and its task graph. It also
// normalizes missing task keys into stable keys so a model that omits a key
// can still produce a valid acyclic graph.
func ValidateExpanded(c Candidate, seed Seed) (Candidate, error) {
	if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Summary) == "" {
		return Candidate{}, fmt.Errorf("planning: expanded plan needs a title and summary")
	}
	c.Stance = strings.ToLower(strings.TrimSpace(c.Stance))
	if c.Stance == "" {
		c.Stance = seed.Stance
	}
	if c.Stance != seed.Stance {
		return Candidate{}, fmt.Errorf("planning: expanded plan changed stance from %q to %q", seed.Stance, c.Stance)
	}
	if len(c.Tasks) < 4 || len(c.Tasks) > 8 {
		return Candidate{}, fmt.Errorf("planning: expanded plan has %d tasks (want 4–8)", len(c.Tasks))
	}
	keys := map[string]bool{}
	for i := range c.Tasks {
		t := &c.Tasks[i]
		t.Key = strings.TrimSpace(t.Key)
		if t.Key == "" {
			t.Key = fmt.Sprintf("task-%d", i+1)
		}
		if keys[t.Key] {
			return Candidate{}, fmt.Errorf("planning: duplicate task key %q", t.Key)
		}
		keys[t.Key] = true
		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Description) == "" {
			return Candidate{}, fmt.Errorf("planning: task %q has an empty title or description", t.Key)
		}
		if !project.ValidCapability(t.Capability) {
			return Candidate{}, fmt.Errorf("planning: task %q has invalid capability %q", t.Key, t.Capability)
		}
		if len(t.Criteria) == 0 {
			return Candidate{}, fmt.Errorf("planning: task %q has no acceptance criterion", t.Key)
		}
	}
	for i := range c.Tasks {
		for _, dep := range c.Tasks[i].DependsOn {
			if !keys[dep] {
				return Candidate{}, fmt.Errorf("planning: task %q depends on unknown key %q", c.Tasks[i].Key, dep)
			}
			if dep == c.Tasks[i].Key {
				return Candidate{}, fmt.Errorf("planning: task %q depends on itself", dep)
			}
		}
	}
	if err := validateAcyclic(c.Tasks); err != nil {
		return Candidate{}, err
	}
	if c.Risks == nil {
		c.Risks = []string{}
	}
	if c.Assumptions == nil {
		c.Assumptions = []string{}
	}
	return c, nil
}

// ValidateRevision validates a manually edited or assistant-revised plan. It
// allows 2–10 tasks and does not require a stance, but keeps the executable
// contract: unique keys, valid capabilities, criteria, and an acyclic graph.
func ValidateRevision(c Candidate) (Candidate, error) {
	if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Summary) == "" {
		return Candidate{}, fmt.Errorf("planning: a revision needs a title and summary")
	}
	if len(c.Tasks) < 1 || len(c.Tasks) > 10 {
		return Candidate{}, fmt.Errorf("planning: a revision has %d tasks (want 1–10)", len(c.Tasks))
	}
	keys := map[string]bool{}
	for i := range c.Tasks {
		t := &c.Tasks[i]
		t.Key = strings.TrimSpace(t.Key)
		if t.Key == "" {
			t.Key = fmt.Sprintf("task-%d", i+1)
		}
		if keys[t.Key] {
			return Candidate{}, fmt.Errorf("planning: duplicate task key %q", t.Key)
		}
		keys[t.Key] = true
		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Description) == "" {
			return Candidate{}, fmt.Errorf("planning: task %q has an empty title or description", t.Key)
		}
		if !project.ValidCapability(t.Capability) {
			return Candidate{}, fmt.Errorf("planning: task %q has invalid capability %q", t.Key, t.Capability)
		}
		if len(t.Criteria) == 0 {
			return Candidate{}, fmt.Errorf("planning: task %q has no acceptance criterion", t.Key)
		}
	}
	for i := range c.Tasks {
		for _, dep := range c.Tasks[i].DependsOn {
			if !keys[dep] {
				return Candidate{}, fmt.Errorf("planning: task %q depends on unknown key %q", c.Tasks[i].Key, dep)
			}
			if dep == c.Tasks[i].Key {
				return Candidate{}, fmt.Errorf("planning: task %q depends on itself", dep)
			}
		}
	}
	if err := validateAcyclic(c.Tasks); err != nil {
		return Candidate{}, err
	}
	if c.Risks == nil {
		c.Risks = []string{}
	}
	if c.Assumptions == nil {
		c.Assumptions = []string{}
	}
	return c, nil
}

func validateAcyclic(tasks []Task) error {
	state := map[string]int{} // 0 unvisited, 1 visiting, 2 done
	byKey := map[string]Task{}
	for _, t := range tasks {
		byKey[t.Key] = t
	}
	var visit func(string) error
	visit = func(key string) error {
		switch state[key] {
		case 1:
			return fmt.Errorf("planning: task graph contains a cycle at %q", key)
		case 2:
			return nil
		}
		state[key] = 1
		for _, dep := range byKey[key].DependsOn {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[key] = 2
		return nil
	}
	for _, t := range tasks {
		if err := visit(t.Key); err != nil {
			return err
		}
	}
	return nil
}

// Validate enforces the plan's structural contract and capability set.
func Validate(candidates []Candidate) ([]Candidate, error) {
	if len(candidates) < 3 {
		return nil, fmt.Errorf("planning: need 3 candidates, got %d", len(candidates))
	}
	out := make([]Candidate, 0, 3)
	seenTitles := map[string]bool{}
	for _, c := range candidates {
		title := strings.TrimSpace(c.Title)
		if title == "" {
			return nil, fmt.Errorf("planning: a candidate has no title")
		}
		key := strings.ToLower(title)
		if seenTitles[key] {
			continue
		}
		seenTitles[key] = true
		if strings.TrimSpace(c.Summary) == "" {
			return nil, fmt.Errorf("planning: candidate %q has no summary", title)
		}
		if c.Risks == nil {
			c.Risks = []string{}
		}
		if c.Assumptions == nil {
			c.Assumptions = []string{}
		}
		if len(c.Tasks) < 2 || len(c.Tasks) > 10 {
			return nil, fmt.Errorf("planning: candidate %q has %d tasks (want 2–10)", title, len(c.Tasks))
		}
		taskTitles := map[string]bool{}
		for _, t := range c.Tasks {
			if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Description) == "" {
				return nil, fmt.Errorf("planning: candidate %q has an empty task", title)
			}
			if !project.ValidCapability(t.Capability) {
				return nil, fmt.Errorf("planning: candidate %q task %q has invalid capability %q", title, t.Title, t.Capability)
			}
			key := strings.ToLower(strings.TrimSpace(t.Title))
			if taskTitles[key] {
				return nil, fmt.Errorf("planning: candidate %q repeats task %q", title, t.Title)
			}
			taskTitles[key] = true
			if len(t.Criteria) == 0 {
				return nil, fmt.Errorf("planning: candidate %q task %q has no acceptance criterion", title, t.Title)
			}
		}
		out = append(out, c)
		if len(out) == 3 {
			break
		}
	}
	if len(out) < 3 {
		return nil, fmt.Errorf("planning: need 3 distinct titled candidates, got %d", len(out))
	}
	return out, nil
}

// ValidateSingle enforces the direct on-ramp contract: one complete plan with
// 3–6 tasks, each with a capability and at least one criterion.
func ValidateSingle(c Candidate) (Candidate, error) {
	if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Summary) == "" {
		return Candidate{}, fmt.Errorf("planning: direct plan needs a title and summary")
	}
	if len(c.Tasks) < 3 || len(c.Tasks) > 6 {
		return Candidate{}, fmt.Errorf("planning: direct plan has %d tasks (want 3–6)", len(c.Tasks))
	}
	if c.Risks == nil {
		c.Risks = []string{}
	}
	if c.Assumptions == nil {
		c.Assumptions = []string{}
	}
	keys := map[string]bool{}
	for i := range c.Tasks {
		t := &c.Tasks[i]
		t.Key = strings.TrimSpace(t.Key)
		if t.Key == "" {
			t.Key = fmt.Sprintf("task-%d", i+1)
		}
		if keys[t.Key] {
			return Candidate{}, fmt.Errorf("planning: duplicate task key %q", t.Key)
		}
		keys[t.Key] = true
		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Description) == "" {
			return Candidate{}, fmt.Errorf("planning: task %q has an empty title or description", t.Key)
		}
		if !project.ValidCapability(t.Capability) {
			return Candidate{}, fmt.Errorf("planning: task %q has invalid capability %q", t.Key, t.Capability)
		}
		if len(t.Criteria) == 0 {
			return Candidate{}, fmt.Errorf("planning: task %q has no acceptance criterion", t.Key)
		}
	}
	for i := range c.Tasks {
		for _, dep := range c.Tasks[i].DependsOn {
			if !keys[dep] {
				return Candidate{}, fmt.Errorf("planning: task %q depends on unknown key %q", c.Tasks[i].Key, dep)
			}
			if dep == c.Tasks[i].Key {
				return Candidate{}, fmt.Errorf("planning: task %q depends on itself", dep)
			}
		}
	}
	return c, nil
}
