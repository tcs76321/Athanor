// Package firstuse owns the shared project-create on-ramp: create the project,
// apply the execution override, run one bounded repository pre-index when the
// project has a repository, create the first job, and enqueue it. The HTTP API
// and the local UI both call this so the two surfaces cannot drift.
package firstuse

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/contract"
	"github.com/tcs76321/athanor/internal/coverage"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
)

// ErrFrozen reports a create that would start work while the kill switch is
// engaged. Callers map it to their own status (API 409, UI 400).
var ErrFrozen = errors.New("daemon is frozen: no new work is accepted")

// Enqueuer starts a job (the engine).
type Enqueuer interface{ Enqueue(jobID string) }

// Indexer runs one bounded repository index pass and returns its counters.
type Indexer interface {
	IndexOnceSummary(ctx context.Context, projectID, path string) (Summary, error)
}

// Freezer reports the kill-switch state.
type Freezer interface{ Frozen() bool }

// Summary is the pre-index counters the API/UI report.
type Summary struct {
	Discovered int `json:"discovered"`
	Indexed    int `json:"indexed"`
	Skipped    int `json:"skipped"`
	Chunks     int `json:"chunks"`
	Summarized int `json:"summarized"`
}

// Deps is the service's dependency set.
type Deps struct {
	Projects *project.Repo
	Jobs     *job.Repository
	Engine   Enqueuer
	Indexer  Indexer
	Events   *store.Store
	Freezer  Freezer
	// Coverage is the recurring-cycle ledger (ADR-0141). nil disables the
	// no-repeat check injection; a cycle still runs.
	Coverage *coverage.Repo
	// Contracts creates the draft Task Contract for a guided repo-backed
	// project. nil keeps the pre-contract behavior (tests and scripts).
	Contracts ContractStore
}

// ContractStore is the subset of the Task Contract store project creation uses.
type ContractStore interface {
	Create(ctx context.Context, c contract.Contract) (contract.Contract, error)
}

// Input is one project create. Start false creates metadata only: the guided
// intake owns the first task graph. Criteria are used only by the direct
// start path; the guided path has no project-level criteria.
type Input struct {
	Name string
	// Capability is an optional internal override for a test or benchmark
	// that must pin the first task's capability. Product callers leave it
	// empty so CreateInferred derives capabilities from the goal and
	// repository (ADR-0093).
	Capability     string
	Goal           string
	RepositoryPath string
	// Boundaries and Sources are the optional project context.
	Boundaries string
	Sources    []string
	// OnRamp is direct or explore. Empty asks the repository to infer it.
	OnRamp string
	// Criteria is the first task's criteria on the direct start path only.
	Criteria  []string
	Execution *project.Execution
	// Priority is the operator's project priority (critical|high|medium|low).
	// Empty means medium.
	Priority string
	Start    bool
}

// StartTaskJob creates a queued job and marks a pending/ready task running in
// one transaction, then enqueues it. Every non-scheduler job start uses this
// handoff so a completed job can never leave its task pending for the boot
// reconciler to run again. A retry of a terminal task keeps the task's status;
// the new job is a new attempt, not a new lifecycle.
func StartTaskJob(ctx context.Context, st *store.Store, projects *project.Repo, jobs *job.Repository, engine Enqueuer, freezer Freezer, taskID, projectID string) (string, error) {
	if freezer != nil && freezer.Frozen() {
		return "", ErrFrozen
	}
	if st == nil || projects == nil || jobs == nil {
		return "", errors.New("firstuse: start job requires the store, project repo, and job repo")
	}
	if err := contractGate(ctx, st, taskID, projectID); err != nil {
		return "", err
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("beginning job start: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	jobID, err := jobs.CreateTx(ctx, tx, taskID, projectID)
	if err != nil {
		return "", err
	}
	if _, err := projects.MarkTaskRunningTx(ctx, tx, taskID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("committing job start: %w", err)
	}
	if engine != nil {
		engine.Enqueue(jobID)
	}
	return jobID, nil
}

// ContractApprovalError reports a task whose contract still needs human
// approvals. The caller should show the pending scopes; the job is not
// created and nothing is enqueued.
type ContractApprovalError struct {
	ContractID string
	Pending    []string
}

func (e *ContractApprovalError) Error() string {
	return "task contract " + e.ContractID + " needs approval: " + strings.Join(e.Pending, ", ")
}

// contractGate refuses a task whose latest contract is not fully approved.
// A task or project without a contract keeps the existing behavior; the gate
// is opt-in by creating a contract, so it never blocks legacy projects.
func contractGate(ctx context.Context, st *store.Store, taskID, projectID string) error {
	contracts := contract.NewStore(st)
	c, err := contracts.LatestForTask(ctx, taskID)
	if errors.Is(err, contract.ErrNotFound) {
		c, err = contracts.LatestForProject(ctx, projectID)
	}
	if errors.Is(err, contract.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("loading task contract: %w", err)
	}
	if pending := c.PendingScopes(); len(pending) > 0 {
		return &ContractApprovalError{ContractID: c.ID, Pending: pending}
	}
	return nil
}

// Result is the created project/task plus the optional pre-index outcome.
type Result struct {
	Project      project.Project
	Task         project.Task
	JobID        string
	Index        *Summary
	IndexWarning string
	// ContractID is the draft contract created for a guided repo-backed
	// project. ContractWarning reports a draft that could not be created.
	ContractID      string
	ContractWarning string
}

// normalizeRepositoryPath expands a leading ~, requires an existing absolute
// directory, and returns a clean path. The Core Pod can only read paths its
// container mounts; a typo must fail at create time rather than produce a
// project whose indexing and tests silently cannot run.
func normalizeRepositoryPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolving home directory for repository path: %w", err)
		}
		if raw == "~" {
			raw = home
		} else {
			raw = filepath.Join(home, strings.TrimPrefix(raw, "~/"))
		}
	}
	if !filepath.IsAbs(raw) {
		return "", fmt.Errorf("repository path must be absolute (got %q)", raw)
	}
	clean := filepath.Clean(raw)
	info, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("repository path %q is not accessible: %w", clean, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("repository path %q is not a directory", clean)
	}
	return clean, nil
}

// createDraftContract derives a reviewable contract from a guided project. It
// is a draft: every scope starts pending, and StartTaskJob refuses work until
// the operator approves them.
func createDraftContract(ctx context.Context, store ContractStore, p project.Project, in Input) (contract.Contract, error) {
	language := project.DetectLanguage(p.RepositoryPath, p.TestCommand())
	if language == project.LanguageUnknown {
		language = "text"
	}
	testCommand := strings.TrimSpace(p.TestCommand())
	deliverables := make([]contract.Deliverable, 0, len(p.Capabilities))
	seen := map[string]bool{}
	for _, capability := range p.Capabilities {
		var kind, dir string
		switch capability {
		case project.CapabilityCode:
			kind, dir = "code", "src/"
		case project.CapabilityData:
			kind, dir = "data", "data/"
		case project.CapabilityMedia:
			kind, dir = "media", "media/"
		default:
			kind, dir = "document", "README.md"
		}
		if seen[kind+dir] {
			continue
		}
		seen[kind+dir] = true
		deliverables = append(deliverables, contract.Deliverable{Path: dir, Kind: kind})
	}
	if len(deliverables) == 0 {
		deliverables = []contract.Deliverable{{Path: "README.md", Kind: "document"}}
	}
	hasCode := false
	for _, d := range deliverables {
		if d.Kind == "code" {
			hasCode = true
		}
	}
	if hasCode && testCommand == "" {
		return contract.Contract{}, errors.New("code project has no detected test command; configure one before approving work")
	}
	var commands []contract.Command
	if testCommand != "" {
		commands = append(commands, contract.Command{Argv: strings.Fields(testCommand), Purpose: "verification"})
	}
	var hosts []contract.Host
	seenHosts := map[string]bool{}
	for _, raw := range in.Sources {
		u, uerr := url.Parse(strings.TrimSpace(raw))
		if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if seenHosts[host] {
			continue
		}
		seenHosts[host] = true
		hosts = append(hosts, contract.Host{Host: host, Methods: []string{"GET"}, Purpose: "source"})
	}
	acceptance := append([]string(nil), in.Criteria...)
	if len(acceptance) == 0 {
		if testCommand != "" {
			acceptance = []string{"the test command exits 0"}
		} else {
			acceptance = []string{"the deliverable meets the approved plan"}
		}
	}
	return store.Create(ctx, contract.Contract{
		ProjectID:    p.ID,
		Goal:         p.Goal,
		Workspace:    contract.Workspace{Mode: contract.ModeExisting, Path: p.RepositoryPath, Language: language, TestCommand: testCommand},
		Deliverables: deliverables,
		Network:      contract.Network{Hosts: hosts, Credentials: "none"},
		Commands:     commands,
		Acceptance:   acceptance,
	})
}

// Create is the single project-create path. It is deliberately synchronous
// about the project/task/job writes (the caller needs the ids) and bounded
// about pre-index: a failed or timed-out pass is a warning, not a failed
// create. The first job is enqueued only after the pre-index attempt, so a
// repo-backed first job is not blind.
func Create(ctx context.Context, deps Deps, in Input) (Result, error) {
	if in.Start && deps.Freezer != nil && deps.Freezer.Frozen() {
		return Result{}, ErrFrozen
	}
	start := in.Start
	repo, err := normalizeRepositoryPath(in.RepositoryPath)
	if err != nil {
		return Result{}, err
	}
	in.RepositoryPath = repo
	var p project.Project
	var task project.Task
	if in.Capability == "" {
		if start {
			p, task, err = deps.Projects.CreateInferredWithPriority(ctx, in.Name, in.Goal, in.RepositoryPath, in.Criteria, in.Priority)
			if err == nil && (strings.TrimSpace(in.Boundaries) != "" || len(in.Sources) > 0 || strings.TrimSpace(in.OnRamp) != "") {
				p, err = deps.Projects.UpdateIntent(ctx, p.ID, project.Intent{
					Name: p.Name, Goal: p.Goal, RepositoryPath: p.RepositoryPath,
					Boundaries: in.Boundaries, Sources: in.Sources, OnRamp: in.OnRamp,
				})
			}
		} else {
			// Guided intake: the project exists before its first task. The
			// approved plan creates the validated DAG; there is no
			// placeholder and no brief row.
			p, err = deps.Projects.CreateGuided(ctx, project.Intent{
				Name: in.Name, Goal: in.Goal, RepositoryPath: in.RepositoryPath,
				Boundaries: in.Boundaries, Sources: in.Sources, OnRamp: in.OnRamp,
				Priority: in.Priority,
			})
		}
	} else {
		p, task, err = deps.Projects.Create(ctx, in.Name, in.Capability, in.Goal, in.RepositoryPath, in.Criteria)
		if err == nil && strings.TrimSpace(in.Priority) != "" {
			if perr := deps.Projects.SetPriority(ctx, p.ID, in.Priority); perr != nil {
				return Result{}, fmt.Errorf("setting project priority: %w", perr)
			}
			p.Priority = project.NormalizePriority(in.Priority)
		}
	}
	if err != nil {
		return Result{}, err
	}
	if in.Execution != nil {
		if err := deps.Projects.SetExecution(ctx, p.ID, *in.Execution); err != nil {
			return Result{}, fmt.Errorf("setting project execution: %w", err)
		}
		p.Execution = *in.Execution
	}

	res := Result{Project: p, Task: task}
	if !start && p.RepositoryPath != "" && deps.Contracts != nil {
		c, cerr := createDraftContract(ctx, deps.Contracts, p, in)
		if cerr != nil {
			res.ContractWarning = "draft task contract: " + cerr.Error()
			slog.Warn("firstuse: creating draft task contract", "project", p.ID, "err", cerr)
		} else {
			res.ContractID = c.ID
		}
	}
	if deps.Events != nil {
		if _, err := deps.Events.AppendEvent(ctx, store.Event{
			Category: "projects", ProjectID: p.ID,
			Data: map[string]any{
				"event": "project_created", "onramp": p.OnRamp,
				"capabilities": p.Capabilities, "repository": p.RepositoryPath,
				"started": start,
			},
		}); err != nil {
			slog.Warn("firstuse: auditing project create", "project", p.ID, "err", err)
		}
	}
	if start && p.RepositoryPath != "" && deps.Indexer != nil {
		ictx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		sum, ierr := deps.Indexer.IndexOnceSummary(ictx, p.ID, p.RepositoryPath)
		cancel()
		if ierr != nil {
			res.IndexWarning = "repository pre-index failed: " + ierr.Error()
			slog.Warn("firstuse: repository pre-index failed",
				"project", p.ID, "repo", p.RepositoryPath, "err", ierr)
		} else {
			res.Index = &sum
		}
	}

	if start {
		jobID, err := StartTaskJob(ctx, deps.Events, deps.Projects, deps.Jobs, deps.Engine, deps.Freezer, task.ID, task.ProjectID)
		if err != nil {
			return Result{}, fmt.Errorf("creating first job: %w", err)
		}
		res.JobID = jobID
	}
	if deps.Events != nil && (res.Index != nil || res.IndexWarning != "") {
		data := map[string]any{"event": "repo_preindex", "repo": p.RepositoryPath}
		if res.Index != nil {
			data["discovered"] = res.Index.Discovered
			data["indexed"] = res.Index.Indexed
			data["skipped"] = res.Index.Skipped
			data["chunks"] = res.Index.Chunks
			data["summarized"] = res.Index.Summarized
		}
		if res.IndexWarning != "" {
			data["warning"] = res.IndexWarning
		}
		if _, err := deps.Events.AppendEvent(ctx, store.Event{
			Category: "context", ProjectID: p.ID, JobID: res.JobID, Data: data,
		}); err != nil {
			slog.Warn("firstuse: auditing repository pre-index", "project", p.ID, "err", err)
		}
	}
	return res, nil
}
