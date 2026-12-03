// Package engine drives jobs through the full §8.2 state machine:
// queued → context_building → planning → diverging (N candidates,
// §13.1) → evaluating (security persona, temp 0.0, EvaluationRecord
// persistence) → reflecting (only on no-pass, budgeted retry loop)
// → synthesizing (consumes passing candidates) → comparing
// (§19.3 deterministic rule) → completed/failed.
//
// M3-T1 completed §8.2; the MCE (§10) landed in M5, so context is
// assembled through the §10.5 tier ladder rather than the naive prompt v1.
// Notes that remain true:
//   - The §12.6 floor rule still applies, so a context-shortage
//     pause-and-recommend still happens here.
//   - The ExplorationPath seam in `llm.ResolveTemperature` is wired
//     but the engine always passes `nil` (the path table and stage
//     resolution remain ROADMAP backlog).
//   - The code-archetype pod sub-steps (`runCodeInPod`, `runTestsInPod`)
//     run inside `phaseEvaluate` (M3-T2, ADR-0014), with
//     `running_tests` recorded as an event-row substate (not a column)
//     per §8.1's "tracked sub-state" note.
//   - Per-phase audits still flow into the append-only events log.
//   - The §19.3 comparison rule is enforced as a guard on the
//     security-persona verdict, not a free-form "LLM said new wins":
//     if no EvaluationRecord has `better_than_previous: true` and
//     `confidence > min_judge_confidence`, the verdict is downgraded
//     to `previous` (or `none` when no prior exists).
//
// Crash safety (§8.2): state is committed after every transition, so a
// killed run resumes from its last committed phase via Recover. The
// EvaluationRecord table is append-only; recovery resumes into
// `evaluating` and the engine re-emits records (or reads existing
// ones via `ListByJob`).
package engine

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/budget"
	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/engine/contextasm"
	"github.com/tcs76321/athanor/internal/engine/jobstate"
	"github.com/tcs76321/athanor/internal/engine/phases"
	"github.com/tcs76321/athanor/internal/engine/queue"
	"github.com/tcs76321/athanor/internal/evaluation"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/policy"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/verify"
)

// ErrPaused is re-exported from phases in compat.go.

// Engine executes jobs.
type Engine struct {
	cfg       *config.Config
	db        *store.Store
	state     *jobstate.Store
	asm       *contextasm.Assembler
	phaseDeps *phases.Deps
	jobs      *job.Repository
	projects  *project.Repo
	artifacts *artifact.Store
	eval      *evaluation.Repo
	client    *llm.Client
	registry  *llm.Registry
	freezer   Freezer
	cap       ConcurrencyCap
	// pauseGate is the §24 power pause signal (M7-T1). nil never pauses.
	pauseGate PauseGate
	// operatorGate is the user-facing Deep/Full/Lite/Stopped gate. nil allows
	// work (pre-operator behavior).
	operatorGate OperatorGate
	// runner is the engine's window onto the Job Pod internal
	// API (M2-T4). nil means "no Job Pod manager"; the code
	// archetype's sub-steps short-circuit without HTTP calls.
	// Production wires *internalapi/runner.HTTPClient; tests
	// pass a fake.
	runner ToolRunner
	// evictor frees context pressure by flushing lowest-priority
	// §10.5 tiers to Dormant (M5-T4, ADR-0022 §5; filled by the M5-T5
	// ladder, ADR-0023 §6). nil is valid configuration — the ToolRunner
	// precedent: at `critical` the engine treats a nil seam (or one that
	// freed nothing) as a floor breach and pauses.
	evictor Evictor
	// ctxProvider is the engine's window onto the MCE working set
	// (M5-T5, ADR-0023 §7): the §10.1 active chunk and the Dormant
	// Index. nil means "no MCE" — tiers 3 and 6 stay empty and prompts
	// are the pre-T5 assembler exactly.
	ctxProvider ContextProvider
	// contextPlanner is the ADR-0124 per-job context seam. nil preserves the
	// legacy fixed-floor behavior.
	contextPlanner ContextPlanner
	floorPlanner   FloorPlanner
	admission      LaneAdmission
	// podLifecycle ensures/tears down the job's Job Pod (M2-T4b.5,
	// ADR-0024 §2). nil means "no lifecycle seam": the engine never starts
	// a pod, which is the pre-T4b behavior unit tests rely on.
	podLifecycle PodLifecycle
	// git is the §14 Git-as-undo seam (F3-T5, ADR-0030): it records an
	// accepted artifact to the project repository on an agent branch. nil
	// means "no git"; the engine audits the skip and continues.
	git GitCommitter
	// corrections is the §18 feedback seam (M6-T6, ADR-0037): a phase
	// failure is reported as a runtime_error CorrectionRecord. nil is valid.
	corrections CorrectionSink
	// correctionSource is the §18.3 injection seam (M6-T7, ADR-0038): active
	// corrections are ranked and rendered into §11.2 position 8. nil leaves
	// tier 4 empty (byte-identical to pre-M6-T7).
	correctionSource CorrectionSource
	// memorySource is the §10.2 retrieval seam (M5-T7): compacted project
	// memory is rendered into tier 5. nil leaves tier 5 empty.
	memorySource MemorySource
	// tokenSink receives incremental model output for the watch view
	// (M6-T8c). nil selects the non-streaming call path.
	tokenSink TokenSink
	// interruptions is the §20.4 queue seam (M6-T8c). nil disables injection.
	interruptions InterruptionStore
	// strategy is the §13.3 capture seam (M6-T10). nil disables capture.
	strategy StrategySink
	// experience is the durable learning-record seam. nil disables capture.
	experience ExperienceSink
	// insights is the §13.4 prompt channel (M6-T11). nil disables notes.
	insights StrategyInsightSource
	// policy is the F4-T1 compute/model-selection seam (ADR-0044). nil uses
	// policy.Default, which reproduces pre-F4 behavior exactly.
	policy policy.Policy
	// selector is the ADR-0104 composition seam. When a pool is present it
	// chooses the model and context for each phase, overriding the fixed
	// persona mapping; nil keeps the legacy behavior.
	selector ModelSelector
	// horizon is the ADR-0091 budget ledger. nil disables accounting, which
	// is the pre-ledger behavior.
	horizon *budget.Ledger
	// history is the F4-T2 outcome-history seam: recent per-archetype
	// outcome statistics feed the policy's familiarity signal. nil leaves
	// the signal absent (the criteria heuristic still applies).
	history StrategyHistory
	// notebook is the ADR-0109 persistent working-memory seam. nil keeps
	// the pre-notebook prompt and behavior.
	notebook Notebook
	// dependencies is the ADR-0134 downstream read path: a task's prompt
	// includes its completed upstream blocks' accepted output. nil keeps the
	// pre-cycle behavior.
	dependencies contextasm.Dependencies
	// clarifier is the ADR-0112 mid-job question seam. nil ignores the
	// QUESTION marker.
	clarifier Clarifier
	// memoryWriter is the ADR-0114 completed-job summary seam. nil disables
	// the write (the M1 walk still runs).
	memoryWriter MemoryWriter
	// coverage is the recurring-cycle ledger (ADR-0141). nil disables the
	// retain write; the cycle still completes.
	coverage CoverageWriter
	// verifiers is the F4-T3 deterministic verification registry. nil uses
	// verify.Default(), so the engine always has a verifier set.
	verifiers *verify.Registry
	// inFlight is the count of running job goroutines. The cap is
	// read from cap.MaxConcurrentJobs() on every Enqueue; the atomic
	// counter is the only source of truth for the running count.
	// We use a counter (not a channel) so the cap can change without
	// reallocating the semaphore mid-flight.
	inFlight int64
	// draining is set by StopPods at graceful shutdown. Once true, ensurePod
	// is a no-op so a phase still in flight cannot start a new pod that
	// outlives the process (M9 soak). It is never reset.
	draining atomic.Bool
	mu       sync.Mutex // guards running set to avoid double-running a job
	running  map[string]bool
	priority *queue.Queue
	// cancelMu guards per-job cancel funcs and the user-cancel set. A job is
	// cancellable only while its Run goroutine is alive.
	cancelMu  sync.Mutex
	cancels   map[string]context.CancelFunc
	cancelled map[string]bool
	pauseReq  map[string]bool
	// castMu guards the per-job generator family, used to prefer an
	// independent verifier family when the pool offers one.
	castMu    sync.Mutex
	jobFamily map[string]string
	// onTerminal is invoked when a job reaches a terminal state, so the
	// M6-T2 scheduler can advance the job's task graph (ADR-0033). A nil
	// seam is the M1 walking-skeleton default: nothing observes the
	// transition.
	onTerminal func(ctx context.Context, jobID string, state job.State)
}

// New wires an engine. Concurrency is bounded by cap.MaxConcurrentJobs,
// read live on every Enqueue so the power profile can throttle the
// engine without a restart.
//
// runner is the engine's window onto the Job Pod internal API
// (M2-T4). A nil runner is valid: code-archetype sub-steps
// short-circuit without HTTP calls, and the M1 walking skeleton
// remains usable in unit tests without a pod manager. Production
// wires *internal/internalapi/runner.HTTPClient.
//
// eval is the EvaluationRecord repository (M3-T1). A nil eval is
// accepted for unit tests that pre-date the evaluation layer; the
// engine's evaluate/compare phases will return a clear error if
// reached, which is the right fail-loud behavior (no silent loss of
// audit data).
//
// evictor is the §10.4 context-eviction seam (M5-T4, ADR-0022 §5). A
// nil evictor is valid: `critical` pressure with nothing able to evict
// pauses the job rather than sending a prompt that Ollama would
// silently truncate. Production wires NewLadderEvictor() (M5-T5.6).
//
// ctxProvider is the engine's window onto the MCE working set (M5-T5,
// ADR-0023 §7). A nil provider is valid: tiers 3 and 6 are empty and the
// assembler behaves exactly as it did before M5-T5.
//
// podLifecycle ensures/tears down a job's Job Pod (M2-T4b.5, ADR-0024
// §2). A nil seam is valid: the engine never starts a pod — the pre-T4b
// behavior unit tests rely on. Production wires the cmd/athanor adapter
// over jobpod.Manager.

func New(d Deps) *Engine {
	cfg := d.Config
	cap := d.Cap
	if cap == nil {
		// No power source: fall back to a static cap derived from
		// cfg.Limits so the engine remains usable in tests and
		// minimal configs.
		cap = staticCap{max: cfg.Limits.MaxConcurrentJobs}
	}
	freezer := d.Freezer
	if freezer == nil {
		// No kill switch wired: never frozen. Production always wires
		// control.KillSwitch; the fallback keeps this seam uniformly
		// nil-safe like cap above, instead of panicking in Run.
		freezer = openFreezer{}
	}
	e := &Engine{
		cfg: cfg, db: d.Store, state: jobstate.New(d.Store),
		jobs: d.Jobs, projects: d.Projects, artifacts: d.Artifacts,
		eval: d.Evaluation, client: d.LLM, registry: d.Registry, freezer: freezer, cap: cap,
		runner:       d.Runner,
		evictor:      d.Evictor,
		ctxProvider:  d.ContextProvider,
		podLifecycle: d.Pods,
		running:      map[string]bool{},
		priority:     queue.New(),
		cancels:      map[string]context.CancelFunc{},
		cancelled:    map[string]bool{},
		pauseReq:     map[string]bool{},
		jobFamily:    map[string]string{},
	}
	e.asm = contextasm.New(ctxHost{e}, cfg, e.state)
	e.phaseDeps = &phases.Deps{
		Cfg: cfg, Runtime: phaseHost{e}, State: e.state,
		Jobs: d.Jobs, Projects: d.Projects, Artifacts: d.Artifacts, Eval: d.Evaluation,
		Network: d.Network,
	}
	return e
}
