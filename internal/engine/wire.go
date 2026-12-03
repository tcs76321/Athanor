package engine

import (
	"context"

	"github.com/tcs76321/athanor/internal/budget"
	"github.com/tcs76321/athanor/internal/coverage"
	"github.com/tcs76321/athanor/internal/engine/contextasm"
	"github.com/tcs76321/athanor/internal/notebook"
	"github.com/tcs76321/athanor/internal/policy"
)

// SetGitCommitter wires the §14 Git-as-undo seam (F3-T5). It is a setter
// rather than a New() parameter so existing New call sites are unchanged;
// production wires it in cmd/athanor/serve.go.
func (e *Engine) SetGitCommitter(g GitCommitter) { e.git = g }

// SetCorrectionSink wires the §18 feedback seam (M6-T6). It is a setter so
// existing New call sites are unchanged; production wires the corrections
// repo in cmd/athanor/serve.go. A nil sink is a no-op.
func (e *Engine) SetCorrectionSink(s CorrectionSink) { e.corrections = s }

// SetCorrectionSource wires the §18.3 injection seam (M6-T7). A nil source
// leaves the corrections tier empty.
func (e *Engine) SetCorrectionSource(s CorrectionSource) { e.correctionSource = s }

// SetMemorySource wires the §10.2 retrieval seam (M5-T7). A nil source leaves
// the episodic tier empty.
func (e *Engine) SetMemorySource(s MemorySource) { e.memorySource = s }

// SetTokenSink wires the live token stream (M6-T8c). A nil sink makes every
// model call non-streaming.
func (e *Engine) SetTokenSink(s TokenSink) { e.tokenSink = s }

// SetInterruptionStore wires the §20.4 queue (M6-T8c). A nil store disables
// interruption injection.
func (e *Engine) SetInterruptionStore(s InterruptionStore) { e.interruptions = s }

// SetStrategySink wires §13.3 strategy capture (M6-T10). A nil sink disables
// capture.
func (e *Engine) SetStrategySink(s StrategySink) { e.strategy = s }

// SetExperienceSink wires durable experience capture. A nil sink disables it.
func (e *Engine) SetExperienceSink(s ExperienceSink) { e.experience = s }

// SetStrategyInsightSource wires the §13.4 prompt channel (M6-T11). A nil
// source disables strategy notes.
func (e *Engine) SetStrategyInsightSource(s StrategyInsightSource) { e.insights = s }

// SetPolicy wires the F4-T1 compute/model-selection seam (ADR-0044). A nil
// policy uses policy.Default, so behavior is unchanged until one is set.
func (e *Engine) SetPolicy(p policy.Policy) { e.policy = p }

// SetBudgetLedger wires the ADR-0091 horizon ledger. A nil ledger, or disabled
// budget settings, leaves admission unchanged.
func (e *Engine) SetBudgetLedger(l *budget.Ledger) { e.horizon = l }

// StrategyHistory is the F4-T2 history seam: recent per-archetype outcome
// statistics so the policy can treat a familiar task class as easy. A nil
// seam leaves the familiarity signal absent.
type StrategyHistory interface {
	RecentStats(ctx context.Context, archetype string, limit int) (samples int, acceptRate float64, err error)
}

// StrategyOperationHistory is the M8-T10 optional seam: per-operation execution
// counts for a task class, feeding the exploration floor so an unproven
// operation stays eligible. It is type-asserted, so a source that implements
// only StrategyHistory keeps working.
type StrategyOperationHistory interface {
	OperationSamples(ctx context.Context, archetype string, limit int) (map[string]int, error)
}

// Notebook is the persistent per-job working-memory seam (ADR-0109). It is
// nil-safe: a nil notebook leaves the prompt unchanged.
type Notebook interface {
	Append(ctx context.Context, entry notebook.Entry) (notebook.Entry, error)
	Recent(ctx context.Context, jobID string, limit int) ([]notebook.Entry, error)
}

// SetStrategyHistory wires the F4-T2 outcome-history seam. A nil seam
// disables the familiarity signal (difficulty and criteria still apply).
func (e *Engine) SetStrategyHistory(h StrategyHistory) { e.history = h }

// SetNotebook wires the ADR-0109 working-memory store.
func (e *Engine) SetNotebook(n Notebook) { e.notebook = n }

// SetDependencies wires the ADR-0134 upstream-output read path.
func (e *Engine) SetDependencies(d contextasm.Dependencies) { e.dependencies = d }

// Clarifier parks a job on a model-initiated question (ADR-0112). A nil
// clarifier ignores the QUESTION marker.
type Clarifier interface {
	Ask(ctx context.Context, jobID, projectID, phase, question string) error
}

// SetClarifier wires the ADR-0112 clarification queue.
func (e *Engine) SetClarifier(c Clarifier) { e.clarifier = c }

// MemoryWriter records a completed job's deterministic summary for later
// retrieval (ADR-0114). A nil writer leaves memory writes disabled.
type MemoryWriter interface {
	RememberJobSummary(ctx context.Context, projectID, jobID, summary string) (bool, error)
}

// SetMemoryWriter wires the ADR-0114 job-summary writer.
func (e *Engine) SetMemoryWriter(w MemoryWriter) { e.memoryWriter = w }

// CoverageWriter is the recurring-cycle ledger seam (ADR-0141). *coverage.Repo
// satisfies it; nil disables the retain write.
type CoverageWriter interface {
	Record(ctx context.Context, projectID, namespace string, items []coverage.Item) error
}

// SetCoverageWriter wires the ADR-0141 coverage ledger.
func (e *Engine) SetCoverageWriter(w CoverageWriter) { e.coverage = w }

// SetNetworkRequester wires the ADR-0139 egress access-request seam. It is a
// setter because the HITL repository is constructed after the engine.
func (e *Engine) SetNetworkRequester(n NetworkRequester) {
	if e.phaseDeps != nil {
		e.phaseDeps.Network = n
	}
}

// SetPauseGate wires the §24 power pause signal (M7-T1). A nil gate means
// the engine never pauses for power.
func (e *Engine) SetPauseGate(g PauseGate) { e.pauseGate = g }

// SetOperatorGate wires the Deep/Full/Lite/Stopped household mode. A nil gate
// allows work (pre-operator behavior).
func (e *Engine) SetOperatorGate(g OperatorGate) { e.operatorGate = g }

// SetModelSelector wires the composition layer (ADR-0104). A nil selector
// keeps the legacy fixed-persona behavior.
func (e *Engine) SetModelSelector(s ModelSelector) { e.selector = s }
