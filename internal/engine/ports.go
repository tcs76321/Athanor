package engine

import (
	"context"

	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/corrections"
	"github.com/tcs76321/athanor/internal/evaluation"
	"github.com/tcs76321/athanor/internal/interruptions"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/mce"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// Freezer is the kill-switch surface the engine consults (§22.1: frozen
// means no work proceeds).
type Freezer interface {
	Frozen() bool
}

// ConcurrencyCap is the surface the engine reads on every Enqueue to
// learn how many jobs may run in parallel (ROADMAP §24: the power
// profile throttles background work; ARCHITECTURE §24: autonomous vs
// interactive profiles). Satisfied by *power.PowerManager. The cap is
// read live, not cached at construction time, so a profile change
// takes effect on the next enqueue.
type ConcurrencyCap interface {
	MaxConcurrentJobs() int
}

// PauseGate is the §24 power surface the engine consults: when Paused() is
// true (on battery without an override, or system sleep) active jobs pause at
// the next phase boundary; a later ResumePaused re-drives them. Satisfied by
// *power.PowerManager. A nil gate never pauses.
type PauseGate interface {
	Paused() bool
}

// OperatorGate is the household-mode surface. A stopped Athanor accepts no new
// work and preempts active work; Full/Lite/Deep allow work.
type OperatorGate interface {
	Allowed() bool
}

// ModelRequest asks the composition layer for a model. It carries only the
// grounded facts the selector needs; the pool owns the measured evidence.
type ModelRequest struct {
	Phase       string
	Capability  string
	Stance      string
	MinContext  int
	AvoidFamily string
	Scope       string
	ProjectID   string
	JobID       string
	Explore     bool
}

// ModelChoice is one selected model and the reason it won.
type ModelChoice struct {
	Model         string
	Family        string
	ContextTarget int
	Temperature   float64
	Score         float64
	Reason        string
}

// ModelSelector is the composition seam (ADR-0104). A nil selector preserves
// the legacy persona registry behavior.
type ModelSelector interface {
	Choose(ctx context.Context, req ModelRequest) (ModelChoice, bool)
	ChooseMany(ctx context.Context, req ModelRequest, n int) []ModelChoice
	Persona(model string) (ModelChoice, bool)
	Observe(ctx context.Context, jobID string, success bool)
	PreferPanel() bool
}

// PoolModelPrefix marks a synthetic role that names a model directly rather
// than a legacy persona. The registry never sees it.
const PoolModelPrefix = "pool:"

// ToolRunner is the engine's window onto the internal API
// (ROADMAP M2-T4, ADR-0009). The production impl is
// internal/internalapi/runner.HTTPClient; tests pass a fake. The
// interface is the structural seam that lets M3-T2 drop in
// EvaluationRecord capture without changing call sites.
//
// A nil ToolRunner is a valid configuration: the engine
// short-circuits the code-archetype sub-steps without making any
// HTTP call, and the job completes via the M1 walking skeleton.
// This is what unit tests use to keep the M1 path runnable
// without a Job Pod manager.
type ToolRunner interface {
	// RunCode executes language+code inside the job's pod and
	// returns the result. The implementation is responsible
	// for auth (bearer token), timeout enforcement, and the
	// per-job envelope check (this method is only called for
	// tools the envelope allows).
	RunCode(ctx context.Context, jobID string, req toolenvelope.ExecuteRequest) (toolenvelope.ExecuteResult, error)
	// RunTests runs the test command in the job's pod. Same
	// contract as RunCode.
	RunTests(ctx context.Context, jobID string, req toolenvelope.ExecuteRequest) (toolenvelope.ExecuteResult, error)
	// RunLint runs the linter in the job's pod (F4-T3). An empty
	// Command asks the internal API for its closed-set default. Same
	// contract as RunCode.
	RunLint(ctx context.Context, jobID string, req toolenvelope.ExecuteRequest) (toolenvelope.ExecuteResult, error)
	// ReadFile reads one repository-relative file from the staged snapshot
	// (ADR-0113). It is observation-only: no write, no execute, no host FS.
	ReadFile(ctx context.Context, jobID string, req toolenvelope.ReadFileRequest) (toolenvelope.ReadFileResponse, error)
	// FetchURL fetches one task-declared source through the
	// §21.5 gateway (M4-T7, ADR-0019 §7). The route is
	// envelope-gated server-side; a 403 surfaces as
	// toolenvelope.ErrToolDisallowed and the research sub-step
	// soft-fails that source.
	FetchURL(ctx context.Context, jobID string, req toolenvelope.FetchURLRequest) (toolenvelope.FetchURLResponse, error)
	// SearchWeb runs one configured search-engine query and returns the
	// extracted result links (M4-T7, ADR-0019 §4). The research sub-step
	// uses it for source discovery; an unconfigured engine is a typed
	// soft-fail, not a job failure.
	SearchWeb(ctx context.Context, jobID string, req toolenvelope.SearchWebRequest) (toolenvelope.SearchWebResponse, error)
}

// GitCommitter is the §14 Git-as-undo seam: it records an accepted
// artifact's content to the project repository on an agent-created branch
// and returns the commit SHA. The production adapter
// (cmd/athanor/git_client.go) is the only os/exec git call site; Gate G1
// allowlists it. A nil seam is valid: the engine audits "no git" rather
// than committing.
type GitCommitter interface {
	Commit(ctx context.Context, repoPath, branch, relPath string, content []byte, message string) (string, error)
	// CommitTree writes a multi-file candidate into the repository at its
	// relative paths and commits once (ADR-0065 §5). Used for a code tree so
	// accepted source lands in the repo, not a managed blob.
	CommitTree(ctx context.Context, repoPath, branch string, files []toolenvelope.File, message string) (string, error)
}

// CorrectionSink is the §18 feedback seam (M6-T6): the engine reports a
// phase failure as a runtime_error CorrectionRecord. The production impl is
// *corrections.Repo; a nil sink is valid (unit tests, the M1 skeleton).
type CorrectionSink interface {
	Capture(ctx context.Context, in corrections.CaptureInput) (corrections.Record, error)
}

// CorrectionSource is the §18.3 retrieval seam (M6-T7): the active
// corrections relevant to a project, severity-ordered, plus the applied-count
// increment. Satisfied by *corrections.Repo; nil leaves tier 4 empty.
type CorrectionSource interface {
	Relevant(ctx context.Context, projectID string, limit int) ([]corrections.Record, error)
	MarkApplied(ctx context.Context, id string) error
}

// MemorySource is the §10.2 retrieval seam (M5-T7): project-scoped compacted
// memory and dormant chunk hits from the hybrid FTS5/vector retriever. The
// engine renders compacted memos into tier 5; chunk hits remain the Dormant
// Index / working-set producers. A nil source leaves tier 5 empty.
type MemorySource interface {
	RelevantMemory(ctx context.Context, projectID, query string, limit int) ([]mce.MemoryHit, error)
}

// TokenSink receives incremental model output for the live watch view
// (M6-T8c, §20.3). The production implementation is the UI hub; nil makes
// every call non-streaming (the pre-T8 path).
type TokenSink interface {
	Publish(jobID, text string)
}

// InterruptionStore is the §20.4 queue seam (M6-T8c): pending user notes are
// injected at the next safe point and marked injected. Satisfied by
// *interruptions.Repo; nil disables injection.
type InterruptionStore interface {
	Pending(ctx context.Context, jobID string) ([]interruptions.Note, error)
	MarkInjected(ctx context.Context, ids []string) error
}

// Deps is the construction-time wiring for an engine. Optional seams are
// nil-safe; the setters remain for seams that production wires after New
// (corrections, memory, insights, notebook, clarifier, model selector, budget
// ledger).
type Deps struct {
	Config          *config.Config
	Store           *store.Store
	Jobs            *job.Repository
	Projects        *project.Repo
	Artifacts       *artifact.Store
	Evaluation      *evaluation.Repo
	LLM             *llm.Client
	Registry        *llm.Registry
	Freezer         Freezer
	Cap             ConcurrencyCap
	Runner          ToolRunner
	Evictor         Evictor
	ContextProvider ContextProvider
	Pods            PodLifecycle
	// Network is the ADR-0139 egress access-request seam. nil only audits a
	// policy denial.
	Network NetworkRequester
}

// NetworkRequester files a HITL request for a URL base the gateway denied.
type NetworkRequester interface {
	RequestNetworkAccess(ctx context.Context, projectID, jobID, rawURL, reason string) error
}
