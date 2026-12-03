package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/tcs76321/athanor/internal/alarms"
	"github.com/tcs76321/athanor/internal/api"
	"github.com/tcs76321/athanor/internal/architect"
	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/assist"
	"github.com/tcs76321/athanor/internal/backup"
	"github.com/tcs76321/athanor/internal/browser"
	"github.com/tcs76321/athanor/internal/budget"
	"github.com/tcs76321/athanor/internal/chat"
	"github.com/tcs76321/athanor/internal/composition"
	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/contract"
	"github.com/tcs76321/athanor/internal/control"
	"github.com/tcs76321/athanor/internal/corrections"
	"github.com/tcs76321/athanor/internal/coverage"
	"github.com/tcs76321/athanor/internal/cycle"
	"github.com/tcs76321/athanor/internal/dag"
	"github.com/tcs76321/athanor/internal/daydream"
	"github.com/tcs76321/athanor/internal/discovery"
	"github.com/tcs76321/athanor/internal/doctor"
	"github.com/tcs76321/athanor/internal/engine"
	"github.com/tcs76321/athanor/internal/evaluation"
	"github.com/tcs76321/athanor/internal/experience"
	"github.com/tcs76321/athanor/internal/firstuse"
	"github.com/tcs76321/athanor/internal/gateway"
	"github.com/tcs76321/athanor/internal/hitl"
	"github.com/tcs76321/athanor/internal/intake"
	"github.com/tcs76321/athanor/internal/internalapi"
	"github.com/tcs76321/athanor/internal/internalapi/runner"
	"github.com/tcs76321/athanor/internal/interruptions"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/learning"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/logging"
	"github.com/tcs76321/athanor/internal/netgrant"
	"github.com/tcs76321/athanor/internal/notebook"
	"github.com/tcs76321/athanor/internal/operator"
	"github.com/tcs76321/athanor/internal/planning"
	"github.com/tcs76321/athanor/internal/policy"
	"github.com/tcs76321/athanor/internal/power"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/recipe"
	"github.com/tcs76321/athanor/internal/review"
	"github.com/tcs76321/athanor/internal/scheduler"
	"github.com/tcs76321/athanor/internal/server"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/strategy"
	"github.com/tcs76321/athanor/internal/trigger"
	"github.com/tcs76321/athanor/internal/ui"
	"github.com/tcs76321/athanor/migrations"
)

// daemonFlags holds the serve command's flag set.
type daemonFlags struct {
	configPath string
	addr       string
	stateDir   string
	container  bool
	version    bool
}

// serveFlags parses daemon flags; extra args after "serve" are included.
func serveFlags(args []string) *daemonFlags {
	f := &daemonFlags{}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&f.configPath, "config", "config.yaml", "path to config.yaml")
	fs.StringVar(&f.addr, "addr", "127.0.0.1:7420", "HTTP listen address (loopback only, §21.8)")
	fs.BoolVar(&f.container, "container", false, "Core Pod mode: allow a wildcard bind behind a loopback-only published port")
	fs.StringVar(&f.stateDir, "state-dir", "state", "state directory (database, logs, backups)")
	fs.BoolVar(&f.version, "version", false, "print version and exit")
	if len(args) > 0 && args[0] == "serve" {
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "athanor:", err)
		os.Exit(2)
	}
	return f
}

// runServe is the serve entry point.
func runServe(f *daemonFlags) {
	if f.version {
		fmt.Println("athanor", version)
		return
	}
	if err := run(f.configPath, f.addr, f.stateDir, f.container); err != nil {
		if errors.Is(err, errRestartRequested) {
			// Exit 75 is the supervisor's cue to relaunch with the new
			// configuration. A bare host process simply stops here; the Core
			// image's entrypoint loop is the supported path.
			fmt.Println("athanor: restarting after a configuration change")
			os.Exit(75)
		}
		fmt.Fprintln(os.Stderr, "athanor:", err)
		os.Exit(1)
	}
}

// errRestartRequested asks the Core supervisor to relaunch the daemon.
var errRestartRequested = errors.New("restart requested")

// reapIdlePods periodically stops the sandboxes of parked jobs. A paused or
// awaiting job can wait for hours; keeping a `sleep infinity` pod resident for
// that time is pure memory waste, and resuming re-stages the pod on demand.
// refreshResidency keeps the pool's advisory /api/ps snapshot current. A
// failed or unreachable Ollama leaves the previous snapshot in place; the next
// successful poll replaces it.
func refreshResidency(client *llm.Client, pool *composition.Pool) {
	const interval = 15 * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		names, err := client.Resident(ctx)
		cancel()
		if err == nil {
			pool.SetResident(names)
		}
		<-ticker.C
	}
}

func reapIdlePods(ctx context.Context, eng *engine.Engine) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			eng.ReapIdlePods(ctx)
		}
	}
}

// run boots the daemon and blocks until an OS signal or server failure.
func run(configPath, addr, stateDir string, container bool) error {
	configPath = resolveConfigPath(configPath)
	// The Job Pod spec requires absolute mount sources (RepoDir, token dir).
	// `state` is the documented default and is relative, so resolve it once
	// here rather than letting a later `state/scratch/.../repo` reach Podman
	// and fail with "RepoDir must be absolute". This is a no-op for the Core
	// Pod, whose state path is already absolute.
	absState, err := filepath.Abs(stateDir)
	if err != nil {
		return fmt.Errorf("resolving state dir %q: %w", stateDir, err)
	}
	stateDir = absState

	cfg, err := loadConfig(configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	for _, w := range cfg.Warnings() {
		fmt.Fprintln(os.Stderr, "athanor: warning:", w)
	}

	logMgr, err := logging.New(logging.Options{
		Dir:        filepath.Join(stateDir, "logs"),
		Level:      cfg.Logging.Level,
		Categories: cfg.Logging.Categories,
	})
	if err != nil {
		return fmt.Errorf("initialising logging: %w", err)
	}
	defer func() { _ = logMgr.Close() }()

	st, err := store.Open(filepath.Join(stateDir, "athanor.db"))
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer func() { _ = st.Close() }()

	// ADR-0026 §1: the MCE retrieval index (migration 0013) is an FTS5
	// virtual table. FTS5 is a build-tag feature of mattn/go-sqlite3, so a
	// tag-less binary would fail mid-migration with "no such module: fts5".
	// Probe before migrating and fail with a named, actionable error.
	if err := store.CheckFTS5(context.Background(), st.DB()); err != nil {
		return err
	}

	if err := store.Migrate(st.DB(), migrations.FS, filepath.Join(stateDir, "backups")); err != nil {
		return fmt.Errorf("migrating database: %w", err)
	}
	// ADR-0104: the measured model pool is machine-local state. It starts
	// empty on a fresh install; the first-use flow fills it from the installed
	// catalog and qualification.
	modelPool := composition.New(st)
	if err := modelPool.Load(context.Background()); err != nil {
		return fmt.Errorf("loading model pool: %w", err)
	}
	// A restart consumed any saved config; the new process reads it at boot.
	// The UI sets this key when it writes config and cannot hot-reload.
	if _, err := st.DB().Exec(`DELETE FROM system_state WHERE key = 'ui:restart_required'`); err != nil {
		slog.Warn("serve: clearing restart marker", "err", err)
	}
	// ADR-0082: a crash can leave per-job repository snapshots behind. They
	// are disposable; a recovered job re-stages one before its next pod start.
	if err := ClearScratch(stateDir); err != nil {
		fmt.Fprintf(os.Stderr, "athanor: clearing job scratch: %v\n", err)
	}

	// Kill switch (M1-T6, §22): loads persisted frozen state so a restart
	// inherits freeze status, never resets it.
	killSwitch, err := control.NewKillSwitch(st)
	if err != nil {
		return fmt.Errorf("loading kill switch state: %w", err)
	}
	// M7-T3 (§22.3): the alarm service. Critical alarms drive the kill switch.
	alarmSvc := alarms.NewService(st, killSwitch)

	// Wire the walking skeleton (M1): personas → LLM client → engine.
	registry, err := llm.NewRegistry(cfg.Personas)
	if err != nil {
		return fmt.Errorf("building persona registry: %w", err)
	}
	// M7-T1 (§24): the PowerManager is the live source of the engine's
	// concurrency cap and daydreaming gate. The Supervisor below drives it
	// from the real OS observer; the OS watcher holds an idle-sleep
	// assertion while autonomous work runs.
	osPowerWatcher := newOSWatcher()
	powerMgr := power.NewPowerManager(osPowerWatcher)
	// ADR-0144: concurrency is capacity-derived. A zero config value means
	// "use the measured plan"; a positive value is an explicit ceiling. With
	// no measured plan the host runs one job, which is the honest fallback.
	laneAdm := loadLaneAdmission(configPath)
	planJobs := 0
	if laneAdm != nil {
		planJobs = laneAdm.MaxConcurrentJobs()
	}
	jobs := cfg.Limits.MaxConcurrentJobs
	if jobs < 1 {
		jobs = planJobs
	}
	if jobs < 1 {
		jobs = 1
	}
	llmCalls := cfg.Limits.MaxConcurrentLLMCalls
	if llmCalls < 1 {
		llmCalls = jobs
	}
	slog.Info("capacity: concurrency resolved", "jobs", jobs, "llm_calls", llmCalls, "plan_slots", planJobs)
	// Household mode (Deep/Full/Lite/Stopped). Lite and Stopped are the only
	// modes that throttle; Full/Deep use the capacity ceiling.
	opCtrl, err := operator.New(st, jobs,
		operator.FilePresence(os.Getenv("ATHANOR_PRESENCE_FILE")))
	if err != nil {
		return fmt.Errorf("loading operator mode: %w", err)
	}
	// M2-T2: Job Pod manager. Owns the lifecycle of every Podman
	// Job Pod. Sweep runs at boot to clean up after a crash or
	// kill -9. M2-T4b wired the engine↔pod lifecycle (ADR-0024): the
	// engine's pod-lifecycle seam starts a per-job pod and stops it at
	// terminal state, and the internal API execs into it; the runner's
	// TokenFor resolves the per-job token from this manager.
	podMgr := jobpod.NewWithHostTokenBase(NewExecClient(), killSwitch, filepath.Join(stateDir, "tokens"), cfg.JobPod.TokenHostDir)
	if res, err := podMgr.Sweep(context.Background()); err != nil {
		// Sweep is opportunistic: a missing podman or a not-yet-
		// started machine is logged, not fatal.
		fmt.Fprintf(os.Stderr, "athanor: jobpod sweep failed: %v\n", err)
	} else if res.Removed > 0 {
		fmt.Printf("athanor: swept %d orphan pod(s) at startup\n", res.Removed)
	}
	// Resolve the listen address once, before any component that needs it.
	// The host binary is loopback-only; the Core Pod may bind the container
	// wildcard because the published port is loopback-only on the host. The
	// internal API client always uses loopback: a wildcard Host header
	// (0.0.0.0:7420) is not in the allowlist and is not a destination.
	var listenAddr string
	if container {
		listenAddr, err = server.ContainerAddr(addr)
	} else {
		listenAddr, err = server.LocalhostAddr(addr)
	}
	if err != nil {
		return err
	}
	internalAddr, err := server.LocalhostAddr(addr)
	if err != nil {
		return err
	}
	// Construct the artifact store and project repo
	// once; both the engine and the egress pipeline
	// (M4-T4) need them. Sharing the same instances
	// ensures the egress loop sees engine writes
	// (the artifact store is the source of truth).
	artifactStore := artifact.NewStore(st, filepath.Join(stateDir, "artifacts"))
	projectRepo := project.NewRepo(st)
	recipeStore := recipe.NewStore(st)
	podLife := newPodLifecycle(podMgr, cfg, projectRepo, stateDir, cfg.JobPod.ScratchHostDir, gitClient{})
	podLife.SetEvents(st)
	podLife.SetModeProvider(func() operator.Mode { return opCtrl.Status().Mode })
	// ADR-0157: an approved, pinned recipe overrides the configured base image
	// for that project. No pin means the configured base image.
	podLife.SetRecipeImages(func(ctx context.Context, projectID string) (string, error) {
		return recipeStore.PinnedImage(ctx, projectID)
	})
	// One LLM client shared by the engine and the MCE summarizer, so both
	// talk to the same Ollama endpoint through the same connection pool.
	llmClient := llm.NewClient(cfg.Inference.OllamaURL, nil)
	// Bound concurrent model calls to the resolved capacity ceiling so the
	// documented limit is enforced, not merely declared.
	llmClient.SetMaxConcurrent(llmCalls)
	// Residency is advisory: selection prefers an already-loaded model on a
	// near-tie, which avoids a cold load and KV churn (ADR-0144).
	go refreshResidency(llmClient, modelPool)
	// M5-T2.7: MCE dormant chunk store + wide-persona summarizer. Built
	// before the engine (M5-T5.6) because the engine's §10.5 assembling
	// reads the MCE working set through the ContextProvider adapter.
	// A database without migration 0009 fails here rather than at first
	// ingest.
	mceRT, err := startMCE(st, registry, llmClient, cfg.ContextEngine, cfg.Inference.MaxOutputTokens)
	if err != nil {
		return fmt.Errorf("starting mce: %w", err)
	}
	slog.Info("mce runtime ready",
		"lossless_swapping", mceRT.LosslessSwapping,
		"summarizer_persona", mceRT.SummarizerPersona,
		"chunk_store", mceRT.Store != nil,
		"summarizer", mceRT.Summarizer != nil,
		"compaction_store", mceRT.CompactStore != nil,
		"compactor", mceRT.Compactor != nil)
	// The job tool envelope is the config default unless the task overrides
	// it. It is resolved before the engine so the Core fetch path can enforce
	// the same envelope as the internal API.
	defaultEnv, err := cfg.JobPodEnvelope()
	if err != nil {
		return fmt.Errorf("resolving job_pod.default_tools: %w", err)
	}
	coreFetchRunner := &coreFetch{envelopes: projectRepo, defaultEnv: defaultEnv}
	eng := engine.New(engine.Deps{
		Config:     cfg,
		Store:      st,
		Jobs:       job.NewRepository(st),
		Projects:   projectRepo,
		Artifacts:  artifactStore,
		Evaluation: evaluation.NewRepo(st),
		LLM:        llmClient,
		Registry:   registry,
		Freezer:    killSwitch,
		Cap: operator.Ceiling{Controller: opCtrl,
			Base: power.Ceiling{Jobs: jobs}},
		// M2-T4: the engine's window onto the internal API. It
		// authenticates each call with the per-job bearer token retrieved
		// from the Job Pod manager, so the engine is just another client
		// of the loopback internal API (ADR-0009 D5).
		//
		// fetch_url is Core-executed (ADR-0019 §5): it goes to the gateway
		// directly, because a text-only cycle has no Job Pod to hold a token.
		Runner: hybridRunner{
			pod:  runner.New("http://"+internalAddr, podMgr),
			core: coreFetchRunner,
		},
		// M5-T5.6: the §10.4 eviction seam is the real §10.5 ladder
		// (ADR-0023 §6): one step down the tier order per pressure call.
		Evictor: engine.NewLadderEvictor(),
		// M5-T5.6 / F5: the MCE working set behind the same
		// lossless-swapping gate as ingestion and context_swap (ADR-0059).
		ContextProvider: newContextProvider(mceRT.Store, mceRT.LosslessSwapping, cfg.ContextEngine),
		// M2-T4b.5: the ADR-0024 §2 Job Pod lifecycle seam.
		Pods: podLife,
	})
	if planner := newContextPlanner(cfg); planner != nil {
		eng.SetContextPlanner(planner)
		if fp, ok := planner.(engine.FloorPlanner); ok {
			eng.SetFloorPlanner(fp)
		}
	}
	if laneAdm != nil {
		eng.SetAdmission(laneAdm)
		slog.Info("capacity: lane admission enabled", "slots", laneAdm.MaxConcurrentJobs())
	}
	// M7-T1 (§24): the engine consults the power gate before each phase, so
	// a battery/sleep pause parks active jobs and ResumePaused re-drives them.
	eng.SetPauseGate(powerMgr)
	// ADR-0104: phase model selection comes from the measured pool when it is
	// populated; the legacy registry remains the fallback.
	modelSelector := &composition.Selector{Pool: modelPool}
	eng.SetModelSelector(modelSelector)
	assistFallback, _ := registry.Persona(llm.RoleTall)
	if assistFallback.Model == "" {
		assistFallback, _ = registry.Persona(llm.RoleMain)
	}
	budgetLedger := budget.New(st.DB())
	assistSvc := assist.New(&assistGenerator{client: llmClient, selector: modelSelector, fallback: assistFallback,
		budget: interactiveBudget{ledger: budgetLedger, settings: cfg.BudgetSettings()}})
	// ADR-0156: engine-routed chat. The generator is a plain text generator;
	// the chat service owns routing, evidence, citations, and persistence.
	chatFallback, _ := registry.Persona(llm.RoleMain)
	if chatFallback.Model == "" {
		chatFallback, _ = registry.Persona(llm.RoleTall)
	}
	chatSvc := chat.New(chat.Deps{
		Repo: chat.NewRepo(st), Store: st, Projects: projectRepo,
		Jobs: job.NewRepository(st), Artifacts: artifactStore,
		Generator: &chatGenerator{client: llmClient, selector: modelSelector, fallback: chatFallback,
			budget: interactiveBudget{ledger: budgetLedger, settings: cfg.BudgetSettings()}},
		Engine: eng, Freezer: killSwitch,
	})
	architectFallback, _ := registry.Persona(llm.RoleMain)
	if architectFallback.Model == "" {
		architectFallback, _ = registry.Persona(llm.RoleTall)
	}
	architectSvc := architect.New(&architectGenerator{client: llmClient, selector: modelSelector, fallback: architectFallback,
		budget: interactiveBudget{ledger: budgetLedger, settings: cfg.BudgetSettings()}})
	// Household mode gate: Stopped preempts phases and refuses new work.
	eng.SetOperatorGate(opCtrl)
	opCtrl.SetHooks(operator.Hooks{
		OnStopped: func(ctx context.Context) {
			eng.PauseAll(ctx)
			unloadConfiguredModels(ctx, cfg)
		},
		OnResumed: func(ctx context.Context) { eng.ResumeAll(ctx) },
	})
	// F3-T5 (§14, ADR-0030): Git-as-undo. When an artifact is accepted
	// and the project has a repository_path that is a clean git worktree,
	// record it on an agent branch. Best-effort; never pushes. M6-T5
	// (ADR-0036) reuses the same adapter for the HITL-gated push.
	gitAdapter := gitClient{}
	eng.SetGitCommitter(gitAdapter)
	// M6-T2 (ADR-0033): the dependency scheduler. It starts the ready
	// leaves of a decomposed goal and advances the graph as jobs finish;
	// the engine notifies it through the terminal seam below.
	sched := scheduler.New(projectRepo, job.NewRepository(st), eng, st)
	sched.SetMaxTaskRetries(cfg.Execution.MaxTaskRetriesValue())
	// ADR-0134: a finished goal marks its project cycle terminal.
	cycleRepo := cycle.NewRepo(st)
	sched.SetCycleTracker(cycleRepo)
	triggerRepo := trigger.NewRepo(st)
	eng.SetOnJobTerminal(sched.OnJobTerminal)
	// M6-T4 (ADR-0035): the HITL queue. The scheduler's Escalator seam
	// turns an exhausted task into a request; the service waits resumes,
	// fails on rejection, and denies on expiry.
	hitlRepo := hitl.NewRepo(st)
	hitlSvc := hitl.NewService(hitlRepo, job.NewRepository(st), eng, cfg.HITL.DefaultTTL.D())
	hitlSvc.SetTerminalObserver(eng.FinalizeTerminal)
	chatSvc.SetReadSurfaces(review.NewRepo(st), recipeStore, hitlSvc)
	eng.SetClarifier(hitlClarifier{svc: hitlSvc})
	hitlSvc.SetPreApprover(hitl.TypeClarification, clarificationAnswer{nb: notebook.New(st)}.Approve)
	sched.SetEscalator(hitlEscalator{repo: hitlRepo, ttl: cfg.HITL.DefaultTTL.D()})
	// M6-T5 (ADR-0036): approval of a git_push request runs the push.
	hitlSvc.SetApprover(hitl.TypeGitPush,
		gitPushApprover{git: gitAdapter, projects: projectRepo, events: st}.Approve)
	// ADR-0139: approval of a network-access request creates a project-scoped,
	// time-bounded egress grant. Rejection or expiry changes nothing.
	netgrantRepo := netgrant.NewRepo(st)
	hitlSvc.SetApprover(hitl.TypeNetworkAccess,
		networkGrantApprover{grants: netgrantRepo, ttl: 30 * 24 * time.Hour}.Approve)
	// A denied research fetch files one request per host; approval creates the
	// grant the next run uses.
	eng.SetNetworkRequester(networkRequester{repo: hitlRepo})
	// M6-T6 (ADR-0037): CorrectionRecords. The engine reports phase failures
	// through the sink; the API serves the §18.4 rejection form and lists.
	correctionsRepo := corrections.NewRepo(st)
	eng.SetCorrectionSink(correctionsRepo)
	eng.SetCorrectionSource(correctionsRepo)
	// P1: compacted project memory reaches tier 5 through the MCE retriever.
	eng.SetMemorySource(newMCEMemorySource(mceRT.Retriever))
	// ADR-0114: a completed job leaves a deterministic summary the retriever
	// can find for later jobs in the same project.
	eng.SetMemoryWriter(mceRT.CompactStore)
	// ADR-0141: the recurring-cycle ledger. A completed retain block records
	// what the cycle covered so the next compile can suppress repeats.
	coverageRepo := coverage.NewRepo(st)
	eng.SetCoverageWriter(coverageRepo)
	// M6-T8c (ADR-0039): the §20.4 interruption queue.
	interruptionsRepo := interruptions.NewRepo(st)
	eng.SetInterruptionStore(interruptionsRepo)
	// M6-T10 (§13.3): strategy capture. Profiles at start, outcomes at end.
	strategyRepo := strategy.NewRepo(st)
	eng.SetStrategySink(strategyRepo)
	eng.SetStrategyInsightSource(strategyRepo)
	// Learning substrate: one structured experience per terminal job.
	eng.SetExperienceSink(experience.NewRepo(st))
	// F4 (ADR-0044): the compute/model-selection policy. "adaptive" lowers
	// compute on easy or familiar tasks within the configured ceilings;
	// "default" reproduces pre-F4 behavior. The strategy repo also supplies
	// the F4-T2 outcome-history signal.
	switch cfg.Execution.ComputePolicySelection() {
	case config.ComputePolicyAdaptive:
		eng.SetPolicy(policy.Adaptive{})
	default:
		eng.SetPolicy(policy.Default{})
	}
	eng.SetStrategyHistory(strategyRepo)
	// ADR-0109: persistent per-job working memory reaches every phase.
	eng.SetNotebook(notebook.New(st))
	// ADR-0134: a downstream block's prompt carries its upstream blocks'
	// accepted output, so a compiled cycle composes instead of running tasks
	// in parallel isolation.
	eng.SetDependencies(dependencyOutputs{projects: projectRepo, artifacts: artifactStore})
	// ADR-0091: horizon budget. The ledger is inert while
	// budget.tokens_per_window and wall_time_per_window are both 0.
	eng.SetBudgetLedger(budgetLedger)
	// M6-T11 (§13.4): promoting a strategy insight is HITL-gated.
	hitlSvc.SetApprover(hitl.TypeStrategyInsight, insightActivator{repo: strategyRepo}.Approve)
	srv := server.New(version)
	srv.SetControl(killSwitch)
	srv.SetStatusProvider(func(ctx context.Context) (any, error) {
		counts := map[string]int{}
		rows, err := st.DB().QueryContext(ctx, `SELECT state, COUNT(*) FROM jobs GROUP BY state`)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var state string
			var n int
			if err := rows.Scan(&state, &n); err != nil {
				return nil, err
			}
			counts[state] = n
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		activeAlarms, _ := alarmSvc.Active(ctx)
		return map[string]any{
			"frozen": killSwitch.Frozen(),
			"jobs":   counts,
			"alarms": len(activeAlarms),
		}, nil
	})
	// ADR-0011: apply the configured external-API Host-header allowlist.
	// The config defaults fill the §D1 loopback set, so this is a no-op
	// unless the operator overrides network.external_api_host_allowlist —
	// but without this wiring the field was dead and the daemon was pinned
	// to the built-in list (so a non-default -addr was unreachable). A bad
	// entry is fatal rather than silently falling back to the default.
	if err := srv.SetHostAllowlist(cfg.Network.ExternalAPIHostAllowlist); err != nil {
		return fmt.Errorf("configuring external API host allowlist: %w", err)
	}
	externalAPI := api.New(projectRepo, job.NewRepository(st),
		artifactStore,
		eng, killSwitch, st)
	// M5-T8: the repository indexer behind POST /projects/{id}/index
	// (ADR-0028 §6). It shares the MCE runtime's chunk store and summarizer.
	indexer := newMCEIndexer(mceRT, st, llmClient, cfg.ContextEngine)
	externalAPI.SetIndexRunner(indexer)
	// M6-T1: the explicit DAG decomposer behind POST /projects/{id}/decompose
	// (ADR-0032). It shares the LLM client and persona registry with the
	// engine; it produces and validates a task graph but does not enqueue
	// jobs (the M6-T2 scheduler will).
	externalAPI.SetDecomposer(newDecomposer(cfg, llmClient, registry, projectRepo, st))
	// M6-T2: the scheduler, plus the execution.dag_decomposition gate that
	// switches goal submission to decompose-then-schedule (ADR-0033 §5).
	externalAPI.SetScheduler(sched)
	externalAPI.SetDAGScheduling(cfg.Execution.DAGDecomposition)
	// known-issues H8: the operator reset seam behind POST /tasks/{id}/reset.
	externalAPI.SetTaskResetter(sched)
	externalAPI.SetHITL(hitlSvc)
	externalAPI.SetReviews(review.NewRepo(st))
	// ADR-0149: telemetry.enabled controls the read-only metrics surface.
	externalAPI.SetTelemetryEnabled(cfg.Telemetry.TelemetryEnabled())
	externalAPI.SetPusher(gitPusher{projects: projectRepo, hitl: hitlRepo, artifacts: artifactStore})
	externalAPI.SetCorrections(correctionsRepo)
	externalAPI.SetStrategy(strategyRepo)
	// M8-T28 (ADR-0067): the advisory technique loop. A grounded winning
	// technique auto-activates on mine/in daydream; persona/candidate insights
	// keep the HITL gate.
	techDelta := cfg.StrategyAnalysis.TechniqueMinAcceptDelta
	if techDelta <= 0 {
		techDelta = 0.20
	}
	externalAPI.SetStrategyAutoActivate(
		config.Val(cfg.StrategyAnalysis.AutoActivateTechniques, true),
		strategy.AutoActivateOptions{
			MinCohortSize:      cfg.StrategyAnalysis.MinCohortSize,
			MinAcceptRateDelta: techDelta,
			MaxActiveInsights:  cfg.StrategyAnalysis.MaxActiveInsights,
		})
	externalAPI.SetStrategyPromoter(insightPromoter{
		strategy: strategyRepo, hitl: hitlRepo, autoPromote: cfg.StrategyAnalysis.AutoPromote,
	})
	// M7-T3 (§22.3): the alarm queue (GET /alarms).
	externalAPI.SetAlarms(alarmSvc)
	// ADR-0156: the read-only engine-routed chat surface.
	externalAPI.SetChat(chatSvc)
	// ADR-0157: the recipe consent ledger. Proposals, build results, and
	// build/use consents are recorded; installation is a later forge step.
	externalAPI.SetRecipes(recipeStore)
	// M6-T8 (ADR-0039): the local web UI. Its hub is the engine's token sink.
	runtimeLabel := "Core Pod"
	if !(&osProbes{}).InContainer() {
		runtimeLabel = "host (development)"
	}
	restartCh := make(chan struct{}, 1)
	// M9-T3: the planning store marks any run whose process died as
	// interrupted at boot, so the plan step can retry immediately instead of
	// waiting for a long timeout.
	planningStore := planning.NewStore(st)
	if err := planningStore.InterruptStale(context.Background(), 0); err != nil {
		slog.Error("planning: marking stale runs interrupted", "err", err)
	}
	discoverySvc := discovery.NewService(
		&discoveryGenerator{client: llmClient, cfg: cfg, pool: modelPool,
			budget: interactiveBudget{ledger: budgetLedger, settings: cfg.BudgetSettings()}},
		discovery.NewStore(st),
	)
	planningSvc := planning.NewService(
		&planningGenerator{client: llmClient, cfg: cfg, pool: modelPool,
			budget: interactiveBudget{ledger: budgetLedger, settings: cfg.BudgetSettings()}},
		planningStore,
	)
	intakeSvc := intake.New(intake.Deps{
		Projects: projectRepo, Jobs: job.NewRepository(st),
		Discovery: discoverySvc, Planning: planningSvc,
		Scheduler: sched, Enqueuer: eng, Events: st, Freezer: killSwitch,
		SourceAllowList: append([]string{}, cfg.Network.AllowList...),
		SourceGrants:    netgrantRepo,
		DAGLimits: dag.Limits{
			MaxTasks:     cfg.Execution.DAGMaxTasks,
			MaxDepth:     cfg.Execution.DAGMaxDepth,
			MaxTotalJobs: cfg.Execution.DAGMaxTotalJobs,
		},
	})
	externalAPI.SetIntake(intakeSvc)
	webUI := ui.New(ui.Deps{
		Store: st, Projects: projectRepo, Jobs: job.NewRepository(st),
		Artifacts: artifactStore, Corrections: correctionsRepo, HITL: hitlSvc,
		HITLRepo:      hitlRepo,
		Reviews:       review.NewRepo(st),
		Eval:          evaluation.NewRepo(st),
		Contracts:     contract.NewStore(st),
		Config:        cfg,
		Runtime:       runtimeLabel,
		Version:       version,
		Interruptions: interruptionsRepo, Strategy: strategyRepo,
		Freezer: killSwitch, Control: killSwitch, Operator: opCtrl, Pool: modelPool, Engine: eng, Indexer: indexer,
		Assist:       assistSvc,
		Intake:       intakeSvc,
		Cycles:       cycleRepo,
		Triggers:     triggerRepo,
		Starter:      sched,
		Architect:    architectSvc,
		ModelAudit:   os.Getenv("ATHANOR_MODEL_AUDIT"),
		TaskResetter: sched,
		Alarms:       alarmSvc,
		Pusher:       gitPusher{projects: projectRepo, hitl: hitlRepo, artifacts: artifactStore},
		Chat:         chatSvc,
		Recipes:      recipeStore,
		ConfigPath:   configPath,
		Restart: func() {
			select {
			case restartCh <- struct{}{}:
			default:
			}
		},
		Doctor: func(ctx context.Context) doctor.Report {
			dcfg := cfg
			if !(&osProbes{}).InContainer() {
				dcfg = hostDoctorConfig(cfg)
			}
			return doctor.Run(ctx, dcfg, doctor.Options{StateDir: stateDir}, newOSProbes())
		},
		Hardware: func(ctx context.Context) ui.Hardware {
			p := newOSProbes()
			mem, _ := p.TotalMemoryBytes(ctx)
			hostMem := mem
			if raw := os.Getenv("ATHANOR_HOST_MEMORY_BYTES"); raw != "" {
				if n, err := strconv.ParseUint(raw, 10, 64); err == nil && n > 0 {
					hostMem = n
				}
			}
			disk, _ := p.FreeDiskBytes(ctx, stateDir)
			var accelerator *doctor.GPUInfo
			if raw := os.Getenv("ATHANOR_ACCELERATOR"); raw != "" {
				var gpu doctor.GPUInfo
				if err := json.Unmarshal([]byte(raw), &gpu); err == nil {
					accelerator = &gpu
				}
			}
			return ui.Hardware{
				TotalMemoryBytes: mem, HostMemoryBytes: hostMem,
				FreeDiskBytes: disk, CPUs: runtime.NumCPU(),
				Accelerator: accelerator,
			}
		},
		DefaultTTL: cfg.HITL.DefaultTTL.D(),
	})
	intakeSvc.SetWaitForIndex(webUI.EnsureIndexed)
	eng.SetTokenSink(webUI.Hub())
	webUI.Register(srv.Mux())
	externalAPI.Register(srv.Mux())
	// M2-T3 + M2-T4: internal API for Job Pods. Same loopback HTTP
	// server, different path prefix (/internal/v1/), every route
	// wrapped in authMiddleware. Token store is the jobpod.Manager's
	// in-memory map of podID → token, adapted to the
	// internalapi.TokenStore shape (ErrNotFound → ErrTokenNotFound).
	// The tool envelope lookup is the project repo, which loads
	// the per-task override and falls back to the config default; it was
	// resolved before engine.New so the Core fetch path can use it too.
	// Structural proof is Gate G2 (internal/gate/gate_g2_test.go).
	// M4-T7 (ADR-0019 §2): the gateway-backed tools dispatch through
	// the adapter over GatewayParts — the §21.5 Client + Reader
	// constructed below. Failures to construct the gateway are
	// fatal: a daemon that boots without a gateway is, by
	// construction, a daemon that cannot reach the internet safely.
	// The Reader half of the bundle is constructed (and its
	// injection heuristic validated) here so a reader-mode
	// misconfiguration fails at boot, not at first fetch.
	// M4-T2/T3: the airlock scanner config is read once and shared by the
	// gateway Reader (which scans extracted web content, known-issues M3)
	// and the ingress watcher below.
	airlockCfg := ingressConfig{
		AirlockEnabled:       config.Val(cfg.Airlock.Enabled, true),
		MaxIngressBytes:      cfg.Airlock.MaxIngressBytes,
		MaxUncompressedRatio: cfg.Airlock.MaxUncompressedRatio,
		MaxZipEntries:        cfg.Airlock.MaxZipEntries,
		YaraRuleSet:          cfg.Airlock.YaraRuleSet,
	}
	gw, err := startGateway(stateDir, st, cfg.Network,
		newReaderScanners(stateDir, airlockCfg, slog.Default()), slog.Default())
	if err != nil {
		return fmt.Errorf("starting gateway: %w", err)
	}
	// ADR-0156: the static web rung for chat is the same gateway client and
	// Reader Mode pipeline the jobs use. Chat never opens its own socket.
	chatSvc.SetFetcher(&chatFetcher{client: gw.Client, reader: gw.Reader})

	// ADR-0160: the pod proxies. The browser/forge pods keep --network=none
	// and receive only these Unix sockets. The network proxy shares the
	// gateway policy; the package proxy uses the official registry allowlist.
	proxyCtx, stopProxy := context.WithCancel(context.Background())
	defer stopProxy()
	netProxy, err := gateway.NewProxy(gateway.ProxyOptions{
		Policy: gw.Policy, Resolver: &gateway.NetworkResolver{},
		Events: st, Logger: slog.Default(),
	})
	if err != nil {
		return fmt.Errorf("starting network pod proxy: %w", err)
	}
	networkSocket, networkHostSocket, err := startPodProxy(proxyCtx, stateDir, cfg.JobPod.ScratchHostDir, "network", netProxy)
	if err != nil {
		return err
	}
	pkgPolicy, err := recipe.NewPackageProxyPolicy(nil)
	if err != nil {
		return fmt.Errorf("building package proxy policy: %w", err)
	}
	pkgProxy, err := gateway.NewProxy(gateway.ProxyOptions{
		Policy: pkgPolicy, Resolver: &gateway.NetworkResolver{},
		Events: st, Logger: slog.Default(), MaxBytes: 512 << 20,
	})
	if err != nil {
		return fmt.Errorf("starting package pod proxy: %w", err)
	}
	packageSocket, packageHostSocket, err := startPodProxy(proxyCtx, stateDir, cfg.JobPod.ScratchHostDir, "package", pkgProxy)
	if err != nil {
		return err
	}
	slog.Info("pod proxies ready", "network", networkSocket, "package", packageSocket)
	contractStore := contract.NewStore(st)
	externalAPI.SetContracts(contractStore)
	externalAPI.SetLearning(learning.NewService(experience.NewRepo(st), learning.NewRepo(st)))
	setupSvc := newSetupService(podMgr, cfg, projectRepo, contractStore, stateDir,
		cfg.JobPod.ScratchHostDir, packageHostSocket)
	externalAPI.SetEnvironmentSetup(setupSvc)
	webUI.SetEnvironmentSetup(setupSvc)
	// A forge runner is live only when an operator supplies a builder image.
	// The image owns the package proxy client, SBOM/CVE/signing, and image
	// store; the Core only mounts the context and the package socket.
	if forgeImage := os.Getenv("ATHANOR_FORGE_IMAGE"); forgeImage != "" {
		forgeRoot := filepath.Join(stateDir, "scratch", "forge")
		if err := os.MkdirAll(forgeRoot, 0o700); err != nil {
			return fmt.Errorf("creating forge work root: %w", err)
		}
		forgeRunner := NewForgePodRunner(podMgr, forgeImage, packageHostSocket)
		externalAPI.SetRecipeForge(recipe.NewForge(recipeStore, &recipe.PodBuilder{
			Runner: forgeRunner, WorkRoot: forgeRoot, MemoryMB: 2048, CPUs: 2,
		}))
	}
	// The browser runner is constructed only with an image; a future chat
	// `/browse` command consumes it. Log it so an operator can see the wiring
	// state without a hidden feature.
	if browserImage := os.Getenv("ATHANOR_BROWSER_IMAGE"); browserImage != "" {
		browserPolicy := browser.DefaultPolicy()
		// The browser rung uses the operator's global network allowlist. A
		// project-scoped grant is a later proxy feature; without an allowlist
		// entry the policy denies the URL.
		browserPolicy.AllowedHostSuffixes = append([]string(nil), cfg.Network.AllowList...)
		chatSvc.SetBrowser(browser.New(NewBrowserPodRunner(podMgr, browserImage, networkHostSocket), browserPolicy))
		slog.Info("browser pod runner configured", "image", browserImage)
	}
	if cfg.JobPod.Image == "" {
		fmt.Fprintln(os.Stderr, "athanor: warning: job_pod.image is empty — Job Pod tool execution "+
			"(execute_code / run_tests / lint) will refuse until an image is configured "+
			"(see config.example.yaml; ADR-0024 §6)")
	}
	// One gateway adapter serves both the internal API (pod callers) and the
	// engine's Core fetch path.
	gatewayToolAdapter := newGatewayToolAdapter(gw, cfg.Network.SearchEngineURLTemplate,
		cfg.Network.MaxResponseBytes, cfg.Limits.MaxConcurrentFetches,
		job.NewRepository(st), netgrantRepo)
	coreFetchRunner.gateway = gatewayToolAdapter
	internalapi.New(tokenStoreAdapter{podMgr}, project.NewRepo(st), st,
		project.NewRepo(st), defaultEnv,
		gatewayToolAdapter,
		// M5-T3.3: the context_swap adapter over the MCE chunk store built
		// above. A daemon with lossless swapping disabled still constructs
		// it; every swap then returns ErrSwapDisabled (501).
		newContextSwapAdapter(mceRT.Store, mceRT.LosslessSwapping),
		// M2-T4b.4: the PodExecutor over the Job Pod manager. An empty
		// job_pod.image makes every pod-executed route answer 503 (the
		// boot warning above says so); the engine lifecycle seam (T4b.5)
		// is what actually starts the pod this adapter execs into.
		newPodExecutor(podMgr, cfg.JobPod.Image),
		// M5-T7.7: the query_memory adapter over the MCE retriever. It is
		// full-text only unless context_engine.memory_embedding_model is
		// set (ADR-0026 §3), so the route is live without embeddings.
		newMemoryQuerier(st, llmClient, cfg.ContextEngine),
	).Register(srv.Mux())

	// M4-T2: ingress pipeline. Watches <state>/workspace/inbox,
	// routes new files through airlock/paths + airlock/scanner,
	// disposes to .processed/ or quarantine/. The watcher is
	// bound to the daemon's lifetime; deferred Close drains
	// the pending queue before the process exits. The same
	// scanner registry is reused for the egress pipeline
	// below (M4-T4) — one registry, two pipelines.
	ingWatcher, scannerReg, err := startIngress(context.Background(), stateDir, st, killSwitch,
		airlockCfg,
		slog.Default(),
	)
	if err != nil {
		return fmt.Errorf("starting ingress: %w", err)
	}
	if ingWatcher != nil {
		defer func() { _ = ingWatcher.Close() }()
	}

	// M4-T4: egress pipeline. Subscribes to the event log
	// for accepted artifacts and exports them to
	// <state>/workspace/exports/. The engine is unchanged:
	// the exporter is an observer, not a driver (ADR-0015
	// §"Egress is a subscriber, not an engine hook"). The
	// poll goroutine stops on ctx cancel (daemon shutdown).
	exporter, err := startEgress(
		context.Background(), stateDir, st,
		artifactStore, projectRepo, scannerReg, slog.Default(),
	)
	if err != nil {
		return fmt.Errorf("starting egress: %w", err)
	}
	// Wire the exporter into the external API so the
	// `athanor export` CLI (and any future operator UI)
	// can drive synchronous exports. The interface
	// keeps the API package free of the egress import
	// (Gate G1 keeps the dependency graph narrow).
	externalAPI.SetManualExporter(exporter)
	webUI.SetExporter(exporter)

	// M4-T5: §21.5 Internet Gated Reader. The gateway
	// is the *only* door between the Core and the
	// public internet (ADR-0017 §1). It is
	// constructed at daemon boot and held ready for
	// the M4-T7 tool envelope; no callers exist
	// yet, but the construction is the structural
	// proof that the config + Resolver + audit-log
	// wiring is sound. Failures to construct the
	// gateway are fatal: a daemon that boots
	// without a gateway is, by construction, a
	// daemon that cannot reach the internet safely
	// (and the operator's first `network` event
	// would be the absence of a `fetched` row).
	// M4-T7: the gateway bundle is constructed above (before the
	// internal API registration) and threaded into the tool adapter
	// (ADR-0019 §2); a future contributor who refactors serve.go and
	// drops the gateway construction trips a CI boot test (added in
	// T5.3).

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", listenAddr, err)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()

	// Dogfood the EventLog: record startup in the append-only audit trail.
	if _, err := st.AppendEvent(context.Background(), store.Event{
		Category: "jobs",
		Data:     map[string]any{"event": "startup", "version": version},
	}); err != nil {
		return fmt.Errorf("recording startup event: %w", err)
	}

	// §23.6: resume any job that was mid-flight when the daemon died.
	// M2-T4b (ADR-0024) closed the former gap here: the engine↔pod
	// lifecycle seam starts a pod for `code`-archetype jobs and the
	// internal API dispatches execute_code / run_tests / lint into it
	// (503 until job_pod.image is set). A recovered job resumes with the
	// same dispatch.
	//
	// M6-T4 (ADR-0035): the HITL expiry sweep runs alongside recovery so an
	// unanswered request is denied on schedule.
	hitlCtx, cancelHITL := context.WithCancel(context.Background())
	defer cancelHITL()
	// M6-T4 (ADR-0035): reconcile any request that was decided but whose job
	// transition a crash interrupted, then run the expiry sweep.
	if err := hitlSvc.Reconcile(context.Background()); err != nil {
		slog.Error("hitl: boot reconcile", "err", err)
	}
	startHITLExpiry(hitlCtx, hitlSvc, cfg.HITL.ExpiryInterval.D(), slog.Default())

	eng.Recover(context.Background())

	// M6-T10 (§13.3): backfill a profile + outcome for terminal jobs that
	// predate capture. Idempotent and bounded to jobs missing a profile.
	if n, err := strategyRepo.Backfill(context.Background()); err != nil {
		slog.Error("strategy: backfill", "err", err)
	} else if n > 0 {
		slog.Info("strategy: backfilled legacy jobs", "count", n)
	}
	// M8-T28b: mine technique wins and auto-activate the grounded ones at boot,
	// so the advisory loop is live from the first job. A continuous soak is
	// never idle, so the daydream Strategy Mining action may not run; this is
	// the reliable path. Non-fatal on error.
	if config.Val(cfg.StrategyAnalysis.Enabled, true) && config.Val(cfg.StrategyAnalysis.AutoActivateTechniques, true) {
		ctx := context.Background()
		if _, err := strategyRepo.Mine(ctx, strategy.MineOptions{
			MinCohortSize:      cfg.StrategyAnalysis.MinCohortSize,
			MinAcceptRateDelta: cfg.StrategyAnalysis.MinAcceptRateDelta,
		}); err != nil {
			slog.Error("strategy: boot mine", "err", err)
		} else if ids, err := strategyRepo.ActivateWinningTechniques(ctx, strategy.AutoActivateOptions{
			MinCohortSize:      cfg.StrategyAnalysis.MinCohortSize,
			MinAcceptRateDelta: techDelta,
			MaxActiveInsights:  cfg.StrategyAnalysis.MaxActiveInsights,
		}); err != nil {
			slog.Error("strategy: boot activate", "err", err)
		} else if len(ids) > 0 {
			slog.Info("strategy: activated winning techniques at boot", "count", len(ids))
		}
	}

	// M6-T2 (ADR-0033 §4): reconcile decomposed graphs after a restart.
	// Recover restarts in-flight jobs; this pass applies any terminal job
	// outcomes recorded before the crash and schedules newly-ready leaves.
	if goals, err := projectRepo.ReconcilableGoalIDs(context.Background()); err != nil {
		slog.Error("scheduler: listing goals to reconcile", "err", err)
	} else {
		for _, goalID := range goals {
			if err := sched.Reconcile(context.Background(), goalID); err != nil {
				slog.Error("scheduler: reconcile", "goal", goalID, "err", err)
			}
		}
	}

	// M7-T1 (§24): the power/idle Supervisor. One immediate observation then
	// a poll every 30s. It applies the pure policy to powerMgr (profile +
	// pause) and, when the gate reopens, re-drives power-paused jobs.
	powerSup := power.NewSupervisor(power.SupervisorDeps{
		Manager:  powerMgr,
		Observer: newPowerObserver(),
		Config:   powerConfigFrom(cfg),
		Interval: 30 * time.Second,
		Watcher:  osPowerWatcher,
		Hooks: power.Hooks{
			OnPause: func(reason string) {
				slog.Info("power: deep work paused", "reason", reason)
			},
			OnResume: func() {
				slog.Info("power: deep work resumed — re-driving paused jobs")
				eng.ResumePaused(context.Background())
			},
			Audit: func(event string, data map[string]any) {
				data["event"] = event
				if _, err := st.AppendEvent(context.Background(), store.Event{Category: "power", Data: data}); err != nil {
					slog.Error("power: audit", "err", err)
				}
			},
		},
		Log: slog.Default(),
	})
	powerSup.Start(context.Background())
	defer powerSup.Close()

	// M7-T3 (§22.3): the alarm monitor. One immediate evaluation then a poll
	// every minute; a critical alarm freezes through the same kill switch.
	alarmTh := alarms.DefaultThresholds()
	alarmMon := alarms.NewMonitor(alarmSvc, alarms.NewStoreLoader(st, alarmTh), alarmTh, time.Minute, slog.Default())
	alarmMon.Start(context.Background())
	defer alarmMon.Close()

	// M7-T4 (§23.4): scheduled backups + retention. Auto + a valid cron
	// schedule are required; a malformed spec fails boot loudly.
	if config.Val(cfg.Backup.Auto, true) && cfg.Backup.Schedule != "" {
		bkSched, err := backup.NewScheduler(backup.SchedulerDeps{
			DB: st.DB(), Dir: filepath.Join(stateDir, "backups"), Version: st.Version,
			Schedule: cfg.Backup.Schedule, Keep: cfg.Backup.MaxLocalBackups,
			Events: st, Log: slog.Default(),
		})
		if err != nil {
			return fmt.Errorf("backup scheduler: %w", err)
		}
		bkSched.Start(context.Background())
		defer bkSched.Close()
	}

	// ADR-0127: daily event archival and auxiliary pruning. Disabled by
	// config; archives are kept forever unless retention.archive_keep_days or
	// archive_max_bytes says otherwise.
	if rs := startRetention(context.Background(), st, cfg, stateDir); rs != nil {
		defer rs.Close()
	}

	// M5-T6: the minimal daydream memory-consolidation loop (ADR-0025 §6). It
	// is off by default (the interactive power profile disallows daydreaming)
	// and every pass is gated by config, power, the kill switch, and idle
	// state. Stopped on daemon shutdown.
	daydream := startDaydream(context.Background(), daydreamDeps{
		cfg:         cfg,
		jobs:        job.NewRepository(st),
		events:      st,
		artifacts:   artifactStore,
		compactions: mceRT.CompactStore,
		compactor:   mceRT.Compactor,
		power:       powerMgr,
		freezer:     killSwitch,
		mode:        opCtrl,
		projects:    projectRepo,
		indexer:     indexer,
		logs:        daydream.NewRepo(st),
		corrections: correctionsRepo,
		strategy:    strategyRepo,
		generator:   mainPersonaGenerator(registry, llmClient),
		log:         slog.Default(),
	})
	defer daydream.Close()

	reaperCtx, stopReaper := context.WithCancel(context.Background())
	defer stopReaper()
	go reapIdlePods(reaperCtx, eng)

	// ADR-0134: scheduled cycles. One tick per 30s; a slot is claimed before
	// its cycle starts, so a restart cannot launch the same slot twice.
	triggerCtx, stopTriggers := context.WithCancel(context.Background())
	defer stopTriggers()
	go trigger.NewRunner(triggerRepo, templateLauncher{
		projects: projectRepo, cycles: cycleRepo,
		deps:    firstuse.Deps{Projects: projectRepo, Events: st, Freezer: killSwitch, Coverage: coverageRepo},
		starter: sched,
	}).Run(triggerCtx)

	fmt.Printf("athanor %s listening on http://%s\n", version, listenAddr)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	restart := false
	select {
	case sig := <-stop:
		fmt.Printf("received %s — shutting down\n", sig)
	case <-restartCh:
		restart = true
		fmt.Println("configuration applied — restarting Core")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	}

	if _, err := st.AppendEvent(context.Background(), store.Event{
		Category: "jobs",
		Data:     map[string]any{"event": "shutdown"},
	}); err != nil {
		fmt.Fprintf(os.Stderr, "athanor: recording shutdown event: %v\n", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// F5 (ADR-0060): tear down active Job Pods now rather than leaving them
	// for the next boot's M2-T5 sweep. In-flight phases are not drained;
	// state is committed per transition and Recover resumes them.
	eng.StopPods(ctx)
	// M9 soak hardening: seal the Job Pod manager and force-remove every
	// athanor container. StopPods stops the pods of the active jobs it can
	// list; this closes the race where a phase still in flight starts a new
	// pod after that enumeration. Best-effort: a podman failure is logged,
	// and the next boot's M2-T5 sweep remains the backstop.
	if res, err := podMgr.Shutdown(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "athanor: job pod shutdown: %v\n", err)
	} else if res.Removed > 0 {
		fmt.Printf("athanor: removed %d Job Pod(s) at shutdown\n", res.Removed)
	}
	// Stop SSE handlers before Shutdown: Shutdown waits for active handlers
	// and does not cancel their request contexts, so a watch/dashboard tab
	// would otherwise hold the shutdown open until the deadline.
	webUI.Close()
	if err := httpSrv.Shutdown(ctx); err != nil {
		return fmt.Errorf("shutting down http server: %w", err)
	}
	if restart {
		return errRestartRequested
	}
	return nil
}
