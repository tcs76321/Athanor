// Package planning turns a chosen discovery direction into a small set of
// AI-authored, reviewable plans. It is deliberately separate from the
// deterministic plan builder: the model proposes, the validator and scorer
// constrain, and the human selects before the DAG is created.
//
// The pure half lives in prompt.go, parse.go, and validate.go: no store, no
// clock, no model call. The impure half lives in store.go (durable sessions)
// and service.go (the bounded generation run). planning.go keeps the shared
// types and the package contract.
package planning

import (
	"context"
	"time"
)

// Direction is one selected discovery direction in a planning request.
type Direction struct {
	Title, Outcome, Method, Check, Scope, FirstSlice string
}

// Task is one plan task before it becomes a project.TaskSpec.
type Task struct {
	Key         string   `json:"key,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Capability  string   `json:"capability"`
	DependsOn   []string `json:"depends_on,omitempty"`
	Criteria    []string `json:"criteria"`
}

// Stances are the three distinct plan shapes. The seed call returns one of
// each; the expansion calls preserve the stance.
const (
	StanceSmallest   = "smallest"
	StanceDeepest    = "deepest"
	StanceLowestRisk = "lowest_risk"
)

// Seed is the compact result of the first planning call. It is a scaffold for
// one expansion call, not an approvable plan.
type Seed struct {
	Stance      string   `json:"stance"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	TaskTitles  []string `json:"task_titles"`
	Risks       []string `json:"risks,omitempty"`
	Assumptions []string `json:"assumptions,omitempty"`
}

// Candidate is one complete plan proposal. The three candidates differ by
// stance, not by a synthetic score or the model's self-reported confidence.
type Candidate struct {
	ID          string   `json:"id,omitempty"`
	Stance      string   `json:"stance,omitempty"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Tasks       []Task   `json:"tasks"`
	Risks       []string `json:"risks"`
	Assumptions []string `json:"assumptions"`
	// Status and Error are persisted run metadata, not model output.
	Status string `json:"-"`
	Error  string `json:"-"`
}

// Revision is one immutable plan snapshot produced by a manual edit or the
// plan editor conversation. Approval targets a revision, not a mutable row.
type Revision struct {
	ID               string
	SessionID        string
	CandidateID      string
	ParentRevisionID string
	Author           string
	Instruction      string
	Model            string
	Title            string
	Summary          string
	Tasks            []Task
	Risks            []string
	Assumptions      []string
	CreatedAt        time.Time
}

// EditMessage is one turn in the bounded plan-editor conversation.
type EditMessage struct {
	ID                 string
	SessionID          string
	CandidateID        string
	Role               string
	Content            string
	ProposedRevisionID string
	CreatedAt          time.Time
}

// Session is one durable planning run for a project.
type Session struct {
	ID                 string
	ProjectID          string
	OptionID           string
	Status             string
	Error              string
	StopReason         string
	Stage              string
	Model              string
	PromptBytes        int
	ResponseBytes      int
	Tail               string
	TotalTokens        int
	ExpandedCount      int
	HeartbeatAt        time.Time
	SelectedIndex      int
	SelectedRevisionID string
	Candidates         []Candidate
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ProgressEvent is one observable step in a planning run.
type ProgressEvent struct {
	Phase         string
	Stage         string
	Detail        string
	Model         string
	ContextTarget int
	PromptBytes   int
	ResponseBytes int
	Tail          string
	Candidates    int
	PlanIndex     int
	Tokens        int
}

// Report emits one progress event when an observer is attached.
func (r Request) Report(ev ProgressEvent) {
	if r.Progress != nil {
		r.Progress(ev)
	}
}

// Request is the generator input.
type Request struct {
	Goal        string
	Boundaries  string
	Sources     []string
	OptionTitle string
	Outcome     string
	Method      string
	Check       string
	Scope       string
	// Directions is the selected direction set. The first is the lead; the
	// rest are compose companions from the same initial horizon. An empty
	// slice keeps the legacy single-direction fields authoritative.
	Directions []Direction
	// Phase is "single" for one direct plan, "seed" for the three-plan
	// scaffold call, "expand" for one plan's expansion, or empty for the
	// legacy single-call contract.
	Phase string
	// Seed and OtherSeeds are set for an expansion call.
	Seed       *Seed
	OtherSeeds []Seed
	// SeedStance is set for a single-stance seed repair call.
	SeedStance string
	// Model and ContextTarget pin every call in a run to the model that served
	// the seed call, so the three plans are comparable.
	Model         string
	ContextTarget int
	// Current and Instruction are the plan-editor inputs. Phase "revise"
	// returns one complete revised candidate.
	Current     *Candidate
	Instruction string
	Progress    func(ProgressEvent)
	// Repair carries a bounded rejection reason on a retry after a parse or
	// validation failure.
	Repair string
}

// Generator produces the raw JSON plan array.
type Generator interface {
	Generate(ctx context.Context, req Request) (string, error)
}
