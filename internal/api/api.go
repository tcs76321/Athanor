// Package api exposes the M1 HTTP surface (ROADMAP M1-T7): project
// creation, goal submission (which starts a job), job progress, artifact
// listing. All routes mount on the daemon's loopback-only server
// (§21.8); there is deliberately no tool-execution route (Gate G1).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/tcs76321/athanor/internal/alarms"
	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/chat"
	"github.com/tcs76321/athanor/internal/contract"
	"github.com/tcs76321/athanor/internal/control"
	"github.com/tcs76321/athanor/internal/corrections"
	"github.com/tcs76321/athanor/internal/coverage"
	"github.com/tcs76321/athanor/internal/decompose"
	"github.com/tcs76321/athanor/internal/firstuse"
	"github.com/tcs76321/athanor/internal/hitl"
	"github.com/tcs76321/athanor/internal/intake"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/recipe"
	"github.com/tcs76321/athanor/internal/review"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/strategy"
)

// Engine is the execution surface the API drives.
type Engine interface {
	Enqueue(jobID string)
}

// ManualExporter is the surface the M4-T4 `POST /exports/{id}`
// route uses to run a synchronous export. The egress
// package's Exporter satisfies it; the API does not
// import the egress package directly (Gate G1 keeps the
// dependency graph narrow).
type ManualExporter interface {
	// ExportOne runs the egress pipeline on one
	// artifact. Returns the absolute on-disk path
	// on success (clean or no-op) and an error on
	// a hard failure (artifact not found, scanner
	// subprocess hung, etc.).
	ExportOne(ctx context.Context, artifactID string) (path string, exported bool, err error)
}

// IndexRunner is the surface the M5-T8 `POST /projects/{id}/index` route
// uses to index a repository (ADR-0028 §6). The MCE adapter lives in cmd/,
// so the API does not import internal/mce.
type IndexRunner interface {
	IndexProject(ctx context.Context, projectID, path string) (IndexSummary, error)
}

// BoundedIndexRunner is the optional extension used by the first-use path: a
// single bounded pass is cheap enough to run before a project's first job, so
// the job's Dormant Index is not empty. The full run stays available behind
// POST /projects/{id}/index.
type BoundedIndexRunner interface {
	IndexOnceSummary(ctx context.Context, projectID, path string) (IndexSummary, error)
}

// firstUseIndexer adapts the API's IndexSummary to the shared firstuse service
// so the two surfaces report the same counters.
type firstUseIndexer struct{ inner BoundedIndexRunner }

func (f firstUseIndexer) IndexOnceSummary(ctx context.Context, projectID, path string) (firstuse.Summary, error) {
	s, err := f.inner.IndexOnceSummary(ctx, projectID, path)
	return firstuse.Summary{
		Discovered: s.Discovered, Indexed: s.Indexed, Skipped: s.Skipped,
		Chunks: s.Chunks, Summarized: s.Summarized,
	}, err
}

// Decomposer is the surface the M6-T1 `POST /projects/{id}/decompose`
// route uses (ADR-0032). The concrete orchestrator is
// *decompose.Decomposer; the pure graph model and validator live in
// internal/dag.
type Decomposer interface {
	Decompose(ctx context.Context, projectID, goal string, criteria []string) (decompose.Result, error)
}

// Scheduler is the surface the gated `POST /projects/{id}/goals` path uses
// when dag_decomposition is enabled: it starts a decomposed goal's ready
// tasks (M6-T2, ADR-0033). The concrete implementation is
// *scheduler.Scheduler.
type Scheduler interface {
	Start(ctx context.Context, goalID string) ([]string, error)
}

// TaskResetter is the operator recovery surface (known-issues H8): it returns
// a `blocked` task and its blocked dependents to `pending` and grants a fresh
// retry window. The concrete implementation is *scheduler.Scheduler. A
// daemon that does not wire one answers 503 on the reset route.
type TaskResetter interface {
	Reset(ctx context.Context, taskID string) ([]string, error)
}

// ReviewStore is the F4 review queue surface. The concrete implementation is
// *review.Repo.
type ReviewStore interface {
	Create(ctx context.Context, in review.CreateInput) (review.Review, error)
	ListByArtifact(ctx context.Context, artifactID string) ([]review.Review, error)
	ListRecent(ctx context.Context, limit int) ([]review.Review, error)
	Queue(ctx context.Context, limit int) ([]string, error)
}

// HITL is the surface the M6-T4 queue routes use (ADR-0035). The concrete
// implementation is *hitl.Service.
type HITL interface {
	Pending(ctx context.Context) ([]hitl.Request, error)
	Decide(ctx context.Context, id, action, note string, deferFor time.Duration) (hitl.Request, error)
}

// Pusher is the surface the M6-T5 `POST /projects/{id}/push` route uses
// (ADR-0036). It creates a git_push HITL request; the approved side effect
// runs the actual push. The concrete implementation lives in cmd/.
type Pusher interface {
	RequestPush(ctx context.Context, projectID, remote string) (hitl.Request, error)
}

// Corrections is the surface the M6-T6 correction routes use (ADR-0037). The
// concrete implementation is *corrections.Repo.
type Corrections interface {
	Capture(ctx context.Context, in corrections.CaptureInput) (corrections.Record, error)
	ListByProject(ctx context.Context, projectID string) ([]corrections.Record, error)
	SetStatus(ctx context.Context, id, status string) error
	Update(ctx context.Context, id string, in corrections.EditInput) (corrections.Record, error)
	Get(ctx context.Context, id string) (corrections.Record, error)
}

// Strategy is the §13.4 strategy-analysis surface (M6-T11). The concrete
// implementation is *strategy.Repo.
type Strategy interface {
	Mine(ctx context.Context, opts strategy.MineOptions) ([]strategy.Insight, error)
	ListInsights(ctx context.Context, status string) ([]strategy.Insight, error)
	SetInsightStatus(ctx context.Context, id, status string) error
	GetInsight(ctx context.Context, id string) (strategy.Insight, error)
	CreateInsight(ctx context.Context, in strategy.Insight) (strategy.Insight, error)
}

// StrategyPromoter is the HITL-gated promotion surface (M6-T11). The
// concrete implementation lives in cmd/.
type StrategyPromoter interface {
	Promote(ctx context.Context, insightID string) (activated bool, requestID string, err error)
}

// Alarms is the §22.3 alarm surface (M7-T3). The concrete implementation is
// *alarms.Service.
type Alarms interface {
	Active(ctx context.Context) ([]alarms.Alarm, error)
	Resolve(ctx context.Context, id string) error
}

// Chat is the engine-routed conversation surface (ADR-0156). The model never
// selects an operation; the service routes the message, gathers sources, and
// only then asks the model for prose.
type Chat interface {
	Ask(ctx context.Context, in chat.AskInput) (chat.AskResult, error)
	Conversations(ctx context.Context, scope chat.Scope, projectID string, limit int) ([]chat.Conversation, error)
	Conversation(ctx context.Context, id string) (chat.Conversation, []chat.Message, error)
	Sources(ctx context.Context, messageID string) ([]chat.Source, error)
	Citations(ctx context.Context, messageID string) ([]chat.Citation, error)
}

// RecipeLedger is the ADR-0157 consent ledger. The API exposes only the
// governed transitions; there is no route that installs a recipe or edits a
// project's toolchain.
type RecipeLedger interface {
	Propose(ctx context.Context, m recipe.Manifest, evidence any, review recipe.Review) (recipe.Record, error)
	Get(ctx context.Context, id, version string) (recipe.Record, error)
	List(ctx context.Context, status recipe.Status, limit int) ([]recipe.Record, error)
	Consents(ctx context.Context, id, version string) ([]recipe.Consent, error)
	Events(ctx context.Context, id, version string) ([]recipe.Event, error)
	ApproveBuild(ctx context.Context, id, version string, c recipe.Consent) (recipe.Record, error)
	ApproveUse(ctx context.Context, id, version string, c recipe.Consent) (recipe.Record, error)
	Reject(ctx context.Context, id, version string, c recipe.Consent) (recipe.Record, error)
	Revoke(ctx context.Context, id, version, reason string) (recipe.Record, error)
	RecordBuild(ctx context.Context, id, version, sbom, digest string) (recipe.Record, error)
	Pin(ctx context.Context, projectID, id, version string) (recipe.Pin, error)
	Unpin(ctx context.Context, projectID string) error
	Pinned(ctx context.Context, projectID string) (recipe.Pin, bool, error)
}

// RecipeForge is the orchestration seam. A daemon without a safe builder
// leaves it nil and answers 503 on the forge route.
type RecipeForge interface {
	Build(ctx context.Context, id, version string) (recipe.Record, error)
}

// IndexSummary is an indexing pass's counters, also the route's JSON body.
type IndexSummary struct {
	Discovered int `json:"discovered"`
	Indexed    int `json:"indexed"`
	Skipped    int `json:"skipped"`
	Pruned     int `json:"pruned"`
	Chunks     int `json:"chunks"`
	Summarized int `json:"summarized"`
	Embedded   int `json:"embedded"`
	Failed     int `json:"failed"`
}

// API wires the HTTP handlers to the persistence and engine layers.
type API struct {
	projects    *project.Repo
	jobs        *job.Repository
	artifacts   *artifact.Store
	engine      Engine
	freezer     *control.KillSwitch
	db          *store.Store
	exporter    ManualExporter
	telemetry   bool
	indexer     IndexRunner
	decomposer  Decomposer
	scheduler   Scheduler
	resetter    TaskResetter
	hitl        HITL
	reviews     ReviewStore
	pusher      Pusher
	corrections Corrections
	strategy    Strategy
	promoter    StrategyPromoter
	alarms      Alarms
	chat        Chat
	recipes     RecipeLedger
	recipeForge RecipeForge
	contracts   ContractLedger
	learning    Learning
	setup       EnvironmentSetup
	// intake is the guided project-intake service. It is optional so the
	// existing direct API surface keeps working without a UI wiring.
	intake *intake.Service
	// dagScheduling mirrors execution.dag_decomposition: when true, goal
	// submission decomposes and schedules instead of creating one task.
	dagScheduling bool
	// autoActivateTech enables the M8-T28 automatic activation of grounded
	// winning technique insights on POST /strategy/mine; techBar is the strict
	// activation threshold.
	autoActivateTech bool
	techBar          strategy.AutoActivateOptions
}

// New builds the API.
func New(projects *project.Repo, jobs *job.Repository, artifacts *artifact.Store,
	engine Engine, freezer *control.KillSwitch, db *store.Store) *API {
	return &API{projects: projects, jobs: jobs, artifacts: artifacts, engine: engine, freezer: freezer, db: db, telemetry: true}
}

// SetTelemetryEnabled exposes or hides the ADR-0149 metrics route. The default
// is true; disabling telemetry does not stop event or token recording.
func (a *API) SetTelemetryEnabled(enabled bool) { a.telemetry = enabled }

// SetManualExporter wires the egress exporter for the
// `POST /exports/{id}` route. The setter is a separate
// step (rather than a New() argument) so the egress
// package — which depends on artifact + project + store —
// can be initialized after the API without an import
// cycle. Callers that don't wire an exporter get a 503
// on the manual-export route.
func (a *API) SetManualExporter(e ManualExporter) {
	a.exporter = e
}

// SetIndexRunner wires the M5-T8 repository indexer for `POST
// /projects/{id}/index`. A daemon that does not wire one answers 503.
func (a *API) SetIndexRunner(r IndexRunner) {
	a.indexer = r
}

// SetDecomposer wires the M6-T1 DAG decomposer for `POST
// /projects/{id}/decompose` (ADR-0032). A daemon that does not wire one
// answers 503.
func (a *API) SetDecomposer(d Decomposer) {
	a.decomposer = d
}

// SetScheduler wires the M6-T2 dependency scheduler used by the gated
// decompose-then-schedule path (ADR-0033). A daemon that does not wire one
// keeps the single-task submit path even when dag_decomposition is set.
func (a *API) SetScheduler(s Scheduler) {
	a.scheduler = s
}

// SetDAGScheduling enables decompose-then-schedule on goal submission. It
// mirrors execution.dag_decomposition; the default false preserves M1.
func (a *API) SetDAGScheduling(enabled bool) {
	a.dagScheduling = enabled
}

// SetTaskResetter wires the operator task-reset seam (known-issues H8). The
// concrete *scheduler.Scheduler is passed by the daemon; a daemon without one
// answers 503 on POST /tasks/{id}/reset.
func (a *API) SetTaskResetter(r TaskResetter) { a.resetter = r }

// SetHITL wires the M6-T4 HITL queue (ADR-0035). A daemon that does not
// wire one answers 503 on the queue routes.
func (a *API) SetHITL(h HITL) { a.hitl = h }

// SetReviews wires the F4 review queue.
func (a *API) SetReviews(r ReviewStore) { a.reviews = r }

// SetPusher wires the M6-T5 push-request path (ADR-0036). A daemon that does
// not wire one answers 503 on POST /projects/{id}/push.
func (a *API) SetPusher(p Pusher) { a.pusher = p }

// SetCorrections wires the M6-T6 CorrectionRecord store (ADR-0037). A daemon
// that does not wire one answers 503 on the correction routes.
func (a *API) SetCorrections(c Corrections) { a.corrections = c }

// SetStrategy wires the M6-T11 strategy-analysis store.
func (a *API) SetStrategy(s Strategy) { a.strategy = s }

// SetStrategyPromoter wires the HITL-gated insight promoter (M6-T11).
func (a *API) SetStrategyPromoter(p StrategyPromoter) { a.promoter = p }

// SetStrategyAutoActivate enables automatic activation of grounded winning
// technique insights on POST /strategy/mine (M8-T28; ADR-0067). When disabled,
// every insight stays proposed for HITL.
func (a *API) SetStrategyAutoActivate(enabled bool, opts strategy.AutoActivateOptions) {
	a.autoActivateTech = enabled
	a.techBar = opts
}

// SetAlarms wires the M7-T3 alarm service. A daemon without one answers 503
// on the alarm routes.
func (a *API) SetAlarms(s Alarms) { a.alarms = s }

// SetChat wires the engine-routed conversation surface (ADR-0156). A daemon
// without one answers 503 on the chat routes.
func (a *API) SetChat(s Chat) { a.chat = s }

// SetRecipes wires the ADR-0157 recipe consent ledger. A daemon without one
// answers 503 on the recipe routes.
func (a *API) SetRecipes(s RecipeLedger) { a.recipes = s }

// SetRecipeForge wires the build orchestration. A daemon without a safe
// builder leaves it nil and answers 503 on POST /recipes/{id}/{version}/forge.
func (a *API) SetRecipeForge(f RecipeForge) { a.recipeForge = f }

// SetIntake wires the guided project-intake service. A daemon without one
// keeps the direct create-and-submit surface and answers 503 on intake routes.
func (a *API) SetIntake(s *intake.Service) { a.intake = s }

// Register attaches all routes to mux.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /projects", a.handleProjectCreate)
	mux.HandleFunc("GET /projects/{id}", a.handleProjectGet)
	// Guided intake (ADR-0132): one intent, directions, a plan, approval.
	mux.HandleFunc("GET /projects/{id}/intake", a.handleIntakeState)
	mux.HandleFunc("PATCH /projects/{id}/intent", a.handleIntakeIntent)
	mux.HandleFunc("POST /projects/{id}/intake/onramp", a.handleIntakeOnRamp)
	mux.HandleFunc("POST /projects/{id}/directions", a.handleIntakeDirections)
	mux.HandleFunc("POST /projects/{id}/directions/{option}/select", a.handleIntakeSelectDirection)
	mux.HandleFunc("POST /projects/{id}/plans", a.handleIntakePlans)
	mux.HandleFunc("POST /projects/{id}/plans/{candidate}/select", a.handleIntakeSelectPlan)
	mux.HandleFunc("POST /projects/{id}/approve", a.handleIntakeApprove)
	mux.HandleFunc("POST /projects/{id}/setup", a.handleProjectSetup)
	mux.HandleFunc("POST /projects/{id}/goals", a.handleGoalSubmit)
	mux.HandleFunc("GET /projects/{id}/artifacts", a.handleArtifacts)
	mux.HandleFunc("GET /jobs/{id}", a.handleJobGet)
	mux.HandleFunc("GET /jobs/{id}/events", a.handleJobEvents)
	// F4: human review of accepted artifacts.
	mux.HandleFunc("POST /artifacts/{id}/review", a.handleReviewCreate)
	mux.HandleFunc("GET /artifacts/{id}/reviews", a.handleReviewList)
	mux.HandleFunc("GET /reviews/queue", a.handleReviewQueue)
	mux.HandleFunc("GET /reviews", a.handleReviewRecent)
	// M4-T4: synchronous export on operator request.
	mux.HandleFunc("POST /exports/{id}", a.handleExport)
	// M5-T8: synchronous repository indexing on operator request.
	mux.HandleFunc("POST /projects/{id}/index", a.handleProjectIndex)
	// M6-T1: explicit DAG decomposition (ADR-0032).
	mux.HandleFunc("POST /projects/{id}/decompose", a.handleDecompose)
	mux.HandleFunc("GET /projects/{id}/tasks", a.handleProjectTasks)
	// known-issues H8: operator recovery for a blocked task (and its subtree).
	mux.HandleFunc("POST /tasks/{id}/reset", a.handleTaskReset)
	// M6-T4: the §20 HITL queue (ADR-0035).
	mux.HandleFunc("GET /hitl", a.handleHITLList)
	mux.HandleFunc("POST /hitl/{id}/decision", a.handleHITLDecision)
	// M6-T5: a HITL-gated push request (ADR-0036).
	mux.HandleFunc("POST /projects/{id}/push", a.handleProjectPush)
	// M6-T6: CorrectionRecords (ADR-0037).
	mux.HandleFunc("POST /projects/{id}/corrections", a.handleCorrectionCreate)
	mux.HandleFunc("GET /projects/{id}/corrections", a.handleCorrectionList)
	mux.HandleFunc("PATCH /corrections/{id}", a.handleCorrectionStatus)
	// A project's §6.2 execution override can be replaced between steps of a
	// multi-job sequence (the memory benchmark); the engine reads it per job.
	mux.HandleFunc("PATCH /projects/{id}/execution", a.handleProjectExecution)
	mux.HandleFunc("PATCH /projects/{id}/priority", a.handleProjectPriority)
	// M6-T11: strategy analysis (ADR-0041).
	mux.HandleFunc("GET /strategy/insights", a.handleInsightList)
	mux.HandleFunc("POST /strategy/insights", a.handleInsightCreate)
	mux.HandleFunc("POST /strategy/mine", a.handleStrategyMine)
	mux.HandleFunc("POST /strategy/insights/{id}/promote", a.handleInsightPromote)
	mux.HandleFunc("POST /strategy/insights/{id}/mute", a.handleInsightMute)
	// M7-T3: the §22.3 alarm queue.
	mux.HandleFunc("GET /alarms", a.handleAlarmList)
	mux.HandleFunc("POST /alarms/{id}/resolve", a.handleAlarmResolve)
	// M7-T6: the §27.2 Morning Digest.
	mux.HandleFunc("GET /digest", a.handleDigest)
	// ADR-0149: the per-job cost and quality report.
	mux.HandleFunc("GET /metrics", a.handleMetrics)
	// ADR-0150: the arm/experiment ledger.
	mux.HandleFunc("GET /experiments", a.handleExperiments)
	// ADR-0156: engine-routed chat. The model never selects an operation;
	// these routes only expose the engine's routing and sourced reply.
	mux.HandleFunc("POST /chat/messages", a.handleChatMessage)
	mux.HandleFunc("GET /chat/conversations", a.handleChatConversations)
	mux.HandleFunc("GET /chat/conversations/{id}", a.handleChatConversation)
	// ADR-0157: the recipe consent ledger. Proposals are recorded, not built.
	mux.HandleFunc("GET /recipes", a.handleRecipes)
	mux.HandleFunc("POST /recipes", a.handleRecipePropose)
	mux.HandleFunc("GET /recipes/{id}/{version}", a.handleRecipeGet)
	mux.HandleFunc("GET /recipes/{id}/{version}/plan", a.handleRecipePlan)
	mux.HandleFunc("POST /recipes/{id}/{version}/decision", a.handleRecipeDecision)
	mux.HandleFunc("POST /recipes/{id}/{version}/build", a.handleRecipeBuild)
	mux.HandleFunc("POST /recipes/{id}/{version}/forge", a.handleRecipeForge)
	mux.HandleFunc("POST /recipes/{id}/{version}/revoke", a.handleRecipeRevoke)
	// Task contracts: the capability manifest a task must show and approve.
	mux.HandleFunc("POST /contracts", a.handleContractCreate)
	mux.HandleFunc("GET /contracts", a.handleContracts)
	mux.HandleFunc("GET /contracts/{id}", a.handleContractGet)
	mux.HandleFunc("POST /contracts/{id}/approve", a.handleContractApprove)
	mux.HandleFunc("POST /contracts/{id}/reject", a.handleContractReject)
	// Deterministic lessons mined from captured experiences (no auto-apply).
	mux.HandleFunc("GET /lessons", a.handleLessons)
	mux.HandleFunc("POST /learning/mine", a.handleLearningMine)
	mux.HandleFunc("GET /projects/{id}/recipe", a.handleProjectRecipe)
	mux.HandleFunc("POST /projects/{id}/recipe", a.handleProjectRecipePin)
	mux.HandleFunc("DELETE /projects/{id}/recipe", a.handleProjectRecipeUnpin)
}

// writeJSON is the single response writer: always JSON, always UTF-8.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError reports an error as JSON.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeInternalError logs the underlying failure and returns a generic 500.
// Storage and driver detail must not cross the API boundary.
func writeInternalError(w http.ResponseWriter, err error) {
	slog.Error("api: internal error", "err", err)
	writeError(w, http.StatusInternalServerError, "the Core could not complete this request")
}

// decodeBody decodes a JSON request body into dst with a size guard.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// decodeBodyStrict is decodeBody for manifests whose unknown keys would change
// a security decision. A contract's hash and approval scopes are derived from
// its decoded fields, so an unrecognized key must fail loudly rather than be
// silently discarded.
func decodeBodyStrict(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

type projectRequest struct {
	Name     string `json:"name"`
	Goal     string `json:"goal"`
	Priority string `json:"priority,omitempty"`
	// Criteria is used only with start:true. The guided intake has no
	// project-level criteria; plan tasks carry their own.
	Criteria []string `json:"acceptance_criteria"`
	// RepositoryPath is the §6.1 repository root the M5-T8 indexer walks
	// (ADR-0028). Optional; empty means no repository is configured.
	RepositoryPath string `json:"repository_path"`
	// Boundaries and Sources are optional project context.
	Boundaries string   `json:"boundaries,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	// OnRamp is direct or explore. Empty asks the daemon to infer it.
	OnRamp string `json:"onramp,omitempty"`
	// Execution is the optional §6.2 execution override (F3-T4,
	// ADR-0031). Absent means "use the built-in archetype defaults".
	Execution *projectExecution `json:"execution"`
	// Start controls whether the initial goal is enqueued immediately.
	// Omitted means false: the project continues into guided onboarding.
	// Set true only for the direct one-job path.
	Start *bool `json:"start,omitempty"`
}

// projectExecution is the wire shape for the per-project execution override.
type projectExecution struct {
	TestCommand  string   `json:"test_command"`
	BuildCommand string   `json:"build_command"`
	Linters      []string `json:"linters"`
	// FixturePath is the immutable starter tree for a code task (ADR-0065).
	FixturePath string `json:"fixture_path"`
	// FixtureRoot bounds FixturePath when it is outside the repository.
	FixtureRoot string `json:"fixture_root"`
	// DataSchema is the JSON Schema a data task must validate against (M9-T3).
	DataSchema string `json:"data_schema"`
	// SolutionFile is the relative filename a single-file code candidate is
	// staged under. Empty keeps the engine's module-name inference.
	SolutionFile string `json:"solution_file"`
	// Checks is the operator-declared machine-checkable constraint set
	// (M9, ADR-0070) enforced deterministically for a text/document task.
	Checks *project.ExecutionChecks `json:"checks"`
}

type projectResponse struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Capabilities    []string `json:"capabilities,omitempty"`
	Goal            string   `json:"goal"`
	Priority        string   `json:"priority,omitempty"`
	RepositoryPath  string   `json:"repository_path,omitempty"`
	Boundaries      string   `json:"boundaries,omitempty"`
	Sources         []string `json:"sources,omitempty"`
	OnRamp          string   `json:"onramp,omitempty"`
	ApprovedPlanID  string   `json:"approved_plan_id,omitempty"`
	TaskID          string   `json:"task_id,omitempty"`
	JobID           string   `json:"job_id,omitempty"`
	ContractID      string   `json:"contract_id,omitempty"`
	ContractWarning string   `json:"contract_warning,omitempty"`
	// Index is the bounded repository pass run before the first job when a
	// repository_path was supplied. Absent when no repository was configured
	// or the indexer does not support a bounded pass.
	Index *IndexSummary `json:"index,omitempty"`
	// IndexWarning reports a pre-index failure. Project creation and the job
	// still proceed; a missing index degrades context, it does not block work.
	IndexWarning string `json:"index_warning,omitempty"`
}

func (a *API) handleProjectCreate(w http.ResponseWriter, r *http.Request) {
	var req projectRequest
	if !decodeBody(w, r, &req) {
		return
	}
	// M9-T5: project create starts the first goal by default, so a fresh
	// project is not left with an unrun task. A metadata-only create is
	// explicitly start:false.
	// Omitted start means guided onboarding: metadata first, then the brief and
	// approved plan. A caller that wants the direct one-job path sets true.
	start := req.Start != nil && *req.Start
	deps := firstuse.Deps{
		Projects: a.projects, Jobs: a.jobs, Engine: a.engine,
		Events: a.db, Freezer: a.freezer, Coverage: coverage.NewRepo(a.db),
		Contracts: contract.NewStore(a.db),
	}
	if bounded, ok := a.indexer.(BoundedIndexRunner); ok {
		deps.Indexer = firstUseIndexer{inner: bounded}
	}
	var execution *project.Execution
	if req.Execution != nil {
		ex := executionFromRequest(req.Execution)
		execution = &ex
	}
	// The product path infers capabilities and the test command from the
	// goal and repository (ADR-0093); there is no operator-chosen archetype.
	res, err := firstuse.Create(r.Context(), deps, firstuse.Input{
		Name: req.Name, Goal: req.Goal,
		RepositoryPath: req.RepositoryPath, Criteria: req.Criteria,
		Boundaries: req.Boundaries, Sources: req.Sources, OnRamp: req.OnRamp,
		Execution: execution, Priority: req.Priority, Start: start,
	})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, firstuse.ErrFrozen) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	var index *IndexSummary
	if res.Index != nil {
		index = &IndexSummary{
			Discovered: res.Index.Discovered, Indexed: res.Index.Indexed,
			Skipped: res.Index.Skipped, Chunks: res.Index.Chunks,
			Summarized: res.Index.Summarized,
		}
	}
	writeJSON(w, http.StatusCreated, projectResponse{
		ID: res.Project.ID, Name: res.Project.Name,
		Capabilities: res.Project.Capabilities,
		Goal:         res.Project.Goal, Priority: res.Project.Priority,
		RepositoryPath: res.Project.RepositoryPath,
		Boundaries:     res.Project.Boundaries, Sources: res.Project.Sources,
		OnRamp: res.Project.OnRamp, ApprovedPlanID: res.Project.ApprovedPlanID,
		TaskID: res.Task.ID, JobID: res.JobID,
		ContractID: res.ContractID, ContractWarning: res.ContractWarning,
		Index: index, IndexWarning: res.IndexWarning,
	})
}

// executionFromRequest maps the wire shape to the project's execution override.
func executionFromRequest(req *projectExecution) project.Execution {
	if req == nil {
		return project.Execution{}
	}
	return project.Execution{
		TestCommand:  req.TestCommand,
		BuildCommand: req.BuildCommand,
		Linters:      req.Linters,
		FixturePath:  req.FixturePath,
		FixtureRoot:  req.FixtureRoot,
		DataSchema:   req.DataSchema,
		SolutionFile: req.SolutionFile,
		Checks:       req.Checks,
	}
}

// handleProjectExecution replaces a project's §6.2 execution override. A
// multi-step sequence (the memory benchmark) needs a different test command per
// step; the project is the execution unit the engine reads at job start.
func (a *API) handleProjectExecution(w http.ResponseWriter, r *http.Request) {
	var req projectExecution
	if !decodeBody(w, r, &req) {
		return
	}
	p, err := a.projects.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	ex := executionFromRequest(&req)
	if err := a.projects.SetExecution(r.Context(), p.ID, ex); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": p.ID})
}

// handleProjectPriority sets the operator priority. Critical is exclusive:
// the repository demotes the previous critical project to high atomically.
func (a *API) handleProjectPriority(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Priority string `json:"priority"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !project.ValidPriority(req.Priority) {
		writeError(w, http.StatusBadRequest, "priority must be critical, high, medium, or low")
		return
	}
	if err := a.projects.SetPriority(r.Context(), r.PathValue("id"), req.Priority); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"priority": req.Priority})
}

func (a *API) handleProjectGet(w http.ResponseWriter, r *http.Request) {
	p, err := a.projects.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, projectResponse{
		ID: p.ID, Name: p.Name, Capabilities: p.Capabilities,
		Goal:     p.Goal,
		Priority: p.Priority, RepositoryPath: p.RepositoryPath,
		Boundaries: p.Boundaries, Sources: p.Sources,
		OnRamp: p.OnRamp, ApprovedPlanID: p.ApprovedPlanID,
	})
}

type indexRequest struct {
	Path string `json:"path"`
}

// handleProjectIndex runs the M5-T8 repository indexer to completion for a
// project (ADR-0028 §6). The repository root is the request's path, falling
// back to the project's repository_path; neither present is a 409.
func (a *API) handleProjectIndex(w http.ResponseWriter, r *http.Request) {
	if a.indexer == nil {
		writeError(w, http.StatusServiceUnavailable, "repository indexing is not configured")
		return
	}
	id := r.PathValue("id")
	p, err := a.projects.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var req indexRequest
	if r.ContentLength > 0 {
		if !decodeBody(w, r, &req) {
			return
		}
	}
	path := req.Path
	if path == "" {
		path = p.RepositoryPath
	}
	if path == "" {
		writeError(w, http.StatusConflict, "project has no repository_path; set one or pass a path")
		return
	}
	sum, err := a.indexer.IndexProject(r.Context(), id, path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

type reviewRequest struct {
	Score    float64        `json:"score"`
	Accepted bool           `json:"accepted"`
	Blinded  *bool          `json:"blinded,omitempty"`
	Note     string         `json:"note,omitempty"`
	Rubric   map[string]int `json:"rubric,omitempty"`
}

func (a *API) handleReviewCreate(w http.ResponseWriter, r *http.Request) {
	if a.reviews == nil {
		writeError(w, http.StatusServiceUnavailable, "review queue is not configured")
		return
	}
	art, err := a.artifacts.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var req reviewRequest
	if !decodeBody(w, r, &req) {
		return
	}
	blinded := true
	if req.Blinded != nil {
		blinded = *req.Blinded
	}
	rv, err := a.reviews.Create(r.Context(), review.CreateInput{
		ArtifactID: art.ID, JobID: art.JobID, ProjectID: art.ProjectID,
		Score: req.Score, Accepted: req.Accepted, Blinded: blinded,
		Rubric: req.Rubric, Note: req.Note,
		Provenance: map[string]string{
			"kind": string(art.Kind), "version": strconv.Itoa(art.Version),
		},
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rv)
}

func (a *API) handleReviewList(w http.ResponseWriter, r *http.Request) {
	if a.reviews == nil {
		writeError(w, http.StatusServiceUnavailable, "review queue is not configured")
		return
	}
	reviews, err := a.reviews.ListByArtifact(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reviews": reviews})
}

func (a *API) handleReviewRecent(w http.ResponseWriter, r *http.Request) {
	if a.reviews == nil {
		writeError(w, http.StatusServiceUnavailable, "review queue is not configured")
		return
	}
	limit := queryLimit(r, 50)
	reviews, err := a.reviews.ListRecent(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reviews": reviews})
}

func (a *API) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	if a.reviews == nil {
		writeError(w, http.StatusServiceUnavailable, "review queue is not configured")
		return
	}
	ids, err := a.reviews.Queue(r.Context(), queryLimit(r, 20))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	type blindItem struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		ProjectID string `json:"project_id"`
		CreatedAt string `json:"created_at"`
	}
	out := make([]blindItem, 0, len(ids))
	for _, id := range ids {
		art, err := a.artifacts.Get(r.Context(), id)
		if err != nil {
			continue
		}
		out = append(out, blindItem{
			ID: art.ID, Kind: string(art.Kind), ProjectID: art.ProjectID,
			CreatedAt: art.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"queue": out})
}

func queryLimit(r *http.Request, def int) int {
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// finalKind maps archetype → §9.1 kind, mirroring engine.finalKindFor.
func finalKind(archetype string) artifact.Kind {
	switch archetype {
	case project.CapabilityCode:
		return artifact.KindCode
	case project.CapabilityData:
		return artifact.KindDataset
	case project.CapabilityMedia:
		return artifact.KindMedia
	default:
		return artifact.KindDocument
	}
}
