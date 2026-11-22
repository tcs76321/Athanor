package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// CodeCapabilityTools is the default per-task tool set for a `code`
// project (M9-T4). The daemon-wide default stays `[]` (no tools), so
// network/context tools remain explicit operator decisions; a code task
// nevertheless needs the three execution tools or its real test command
// can never run. A task-level override still wins in EnvelopeFor.
func CodeCapabilityTools() []string {
	return []string{
		string(toolenvelope.ToolExecuteCode),
		string(toolenvelope.ToolRunTests),
		string(toolenvelope.ToolLint),
		// ADR-0113: a code task may ask to read one repository-relative
		// file before repairing. It cannot write or execute through it.
		string(toolenvelope.ToolReadFile),
	}
}

// defaultToolsJSON returns the task's allowed_tools_json default for an
// archetype. Empty is "[]" so the daemon-wide default applies.
func defaultToolsJSON(capability string) (string, error) {
	if capability != CapabilityCode {
		return "[]", nil
	}
	b, err := json.Marshal(CodeCapabilityTools())
	if err != nil {
		return "", fmt.Errorf("marshalling code tool defaults: %w", err)
	}
	return string(b), nil
}

// Create makes a project with its first goal and task, atomically.
// repositoryPath is the §6.1 repository root the M5-T8 indexer walks
// (ADR-0028); empty means no repository is configured.
func (r *Repo) Create(ctx context.Context, name, capability, goal, repositoryPath string, criteria []string) (Project, Task, error) {
	if !ValidCapability(capability) {
		return Project{}, Task{}, fmt.Errorf("invalid capability %q (text|code|document|data|media)", capability)
	}
	caps := NormalizeCapabilities([]string{capability})
	p, task, err := r.create(ctx, name, caps, PrimaryCapability(caps), goal, repositoryPath, criteria, PriorityMedium)
	if err != nil || capability != CapabilityCode {
		return p, task, err
	}
	// Compatibility shim for pre-0093 callers/tests that expect the old
	// pytest default. The product path is CreateInferred, which detects the
	// repository command instead of inventing one.
	if p.Execution.TestCommand == "" {
		ex := Execution{TestCommand: DefaultCodeTestCommand}
		if serr := r.SetExecution(ctx, p.ID, ex); serr != nil {
			return Project{}, Task{}, serr
		}
		p.Execution = ex
	}
	return p, task, nil
}

// CreateInferred is the product create path (ADR-0093): the project has no
// operator-chosen capability, and both the project capability set and the
// first task's primary capability are inferred from the goal and repository.
func (r *Repo) CreateInferred(ctx context.Context, name, goal, repositoryPath string, criteria []string) (Project, Task, error) {
	return r.CreateInferredWithPriority(ctx, name, goal, repositoryPath, criteria, PriorityMedium)
}

// CreateInferredWithPriority is the product project-create path: capabilities
// are inferred and the operator's priority is set in the same transaction,
// including the exclusive critical demotion.
func (r *Repo) CreateInferredWithPriority(ctx context.Context, name, goal, repositoryPath string, criteria []string, priority string) (Project, Task, error) {
	caps := InferCapabilities(goal, repositoryPath)
	capability := InferTaskCapability(goal, caps, repositoryPath)
	return r.create(ctx, name, caps, capability, goal, repositoryPath, criteria, priority)
}

// Intent is one project's operator-authored intent and optional context. It
// is the only input to guided project creation. Priority is deliberately not
// part of it: a new project defaults to medium and priority is edited later.
type Intent struct {
	Name           string
	Goal           string
	RepositoryPath string
	Boundaries     string
	Sources        []string
	// OnRamp is direct or explore. Empty asks the repository to infer it.
	OnRamp string
	// Priority is optional; empty means medium.
	Priority string
}

// CreateGuided creates a project from intent alone. It writes exactly one
// projects row: no goals row, no brief, and no placeholder task. The approved
// plan creates the execution graph later.
func (r *Repo) CreateGuided(ctx context.Context, in Intent) (Project, error) {
	if err := validateGoalText(in.Goal); err != nil {
		return Project{}, err
	}
	priority := strings.TrimSpace(in.Priority)
	if priority == "" {
		priority = PriorityMedium
	}
	if !ValidPriority(priority) {
		return Project{}, fmt.Errorf("invalid project priority %q (critical|high|medium|low)", priority)
	}
	onRamp := strings.TrimSpace(in.OnRamp)
	if onRamp != "" && !ValidOnRamp(onRamp) {
		return Project{}, fmt.Errorf("invalid on-ramp %q (direct|explore)", onRamp)
	}
	caps := NormalizeCapabilities(InferCapabilities(in.Goal, in.RepositoryPath))
	if onRamp == "" {
		onRamp = InferOnRamp(in.Goal, in.RepositoryPath, caps)
	}
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return Project{}, fmt.Errorf("marshalling capabilities: %w", err)
	}
	sourcesJSON, err := marshalSources(in.Sources)
	if err != nil {
		return Project{}, err
	}
	name, err := r.uniqueName(ctx, strings.TrimSpace(in.Name), in.Goal, "")
	if err != nil {
		return Project{}, err
	}
	projectID := ids.New()
	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Project{}, fmt.Errorf("beginning project create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if priority == PriorityCritical {
		if _, err := tx.ExecContext(ctx,
			`UPDATE projects SET priority = ? WHERE priority = ?`, PriorityHigh, PriorityCritical); err != nil {
			return Project{}, fmt.Errorf("demoting the previous critical project: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO projects (id, name, goal, repository_path, capabilities_json,
		                      priority, boundaries, sources_json, onramp)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		projectID, name, in.Goal, nullIfEmpty(in.RepositoryPath),
		string(capsJSON), priority, strings.TrimSpace(in.Boundaries), string(sourcesJSON), onRamp,
	); err != nil {
		return Project{}, fmt.Errorf("inserting project: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Project{}, fmt.Errorf("committing project create: %w", err)
	}
	return r.Get(ctx, projectID)
}

// UpdateIntent replaces a project's intent and optional context, recomputing
// the inferred capability set from the new goal and repository. It returns the
// updated project. Priority and execution are separate settings.
func (r *Repo) UpdateIntent(ctx context.Context, id string, in Intent) (Project, error) {
	current, err := r.Get(ctx, id)
	if err != nil {
		return Project{}, err
	}
	if err := validateGoalText(in.Goal); err != nil {
		return Project{}, err
	}
	onRamp := strings.TrimSpace(in.OnRamp)
	if onRamp == "" {
		onRamp = current.OnRamp
	}
	if onRamp == "" || !ValidOnRamp(onRamp) {
		onRamp = InferOnRamp(in.Goal, in.RepositoryPath,
			NormalizeCapabilities(InferCapabilities(in.Goal, in.RepositoryPath)))
	}
	name, err := r.uniqueName(ctx, strings.TrimSpace(in.Name), in.Goal, id)
	if err != nil {
		return Project{}, err
	}
	if strings.TrimSpace(in.Name) == "" {
		name = current.Name
	}
	caps := NormalizeCapabilities(InferCapabilities(in.Goal, in.RepositoryPath))
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return Project{}, fmt.Errorf("marshalling capabilities: %w", err)
	}
	sourcesJSON, err := marshalSources(in.Sources)
	if err != nil {
		return Project{}, err
	}
	res, err := r.store.DB().ExecContext(ctx, `
		UPDATE projects
		   SET name = ?, goal = ?, repository_path = ?, capabilities_json = ?,
		       boundaries = ?, sources_json = ?, onramp = ?
		 WHERE id = ?`,
		name, in.Goal, nullIfEmpty(in.RepositoryPath), string(capsJSON),
		strings.TrimSpace(in.Boundaries), string(sourcesJSON), onRamp, id)
	if err != nil {
		return Project{}, fmt.Errorf("updating project intent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Project{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return r.Get(ctx, id)
}

// SetOnRamp records an operator override of the inferred intake path.
func (r *Repo) SetOnRamp(ctx context.Context, id, onRamp string) error {
	if !ValidOnRamp(onRamp) || onRamp == "" {
		return fmt.Errorf("invalid on-ramp %q (direct|explore)", onRamp)
	}
	res, err := r.store.DB().ExecContext(ctx,
		`UPDATE projects SET onramp = ? WHERE id = ?`, onRamp, id)
	if err != nil {
		return fmt.Errorf("setting on-ramp: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return nil
}

// uniqueName resolves a project name. An empty name is derived from the goal;
// a collision gets a numeric suffix. excludeID is the project being updated
// (empty on create).
func (r *Repo) uniqueName(ctx context.Context, name, goal, excludeID string) (string, error) {
	base := strings.TrimSpace(name)
	if base == "" {
		base = DeriveName(goal)
	}
	if base == "" {
		base = "Project"
	}
	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s %d", base, i+1)
		}
		var n int
		err := r.store.DB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM projects WHERE name = ? AND id <> ?`, candidate, excludeID).Scan(&n)
		if err != nil {
			return "", fmt.Errorf("checking project name: %w", err)
		}
		if n == 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("could not derive a unique project name from %q", base)
}

func marshalSources(sources []string) (string, error) {
	out := make([]string, 0, len(sources))
	for _, s := range sources {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("marshalling sources: %w", err)
	}
	return string(raw), nil
}

// UpdateGoalAndCapabilities keeps the project's intent and inferred
// capabilities in step with a refined brief. It is one transaction so the
// project cannot be left with a new goal and a stale capability set.
func (r *Repo) UpdateGoalAndCapabilities(ctx context.Context, id, goal string, caps []string) error {
	if err := validateGoalText(goal); err != nil {
		return err
	}
	caps = NormalizeCapabilities(caps)
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return fmt.Errorf("marshalling capabilities: %w", err)
	}
	res, err := r.store.DB().ExecContext(ctx,
		`UPDATE projects SET goal = ?, capabilities_json = ? WHERE id = ?`,
		goal, string(capsJSON), id)
	if err != nil {
		return fmt.Errorf("updating project intent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return nil
}

// UpdateCapabilities adds or replaces the project's inferred capability set.
func (r *Repo) UpdateCapabilities(ctx context.Context, id string, caps []string) error {
	caps = NormalizeCapabilities(caps)
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return fmt.Errorf("marshalling capabilities: %w", err)
	}
	_, err = r.store.DB().ExecContext(ctx,
		`UPDATE projects SET capabilities_json = ? WHERE id = ?`, string(capsJSON), id)
	return err
}

// create is the shared insert path. primary is the first task's capability.
func (r *Repo) create(ctx context.Context, name string, caps []string, primary, goal, repositoryPath string, criteria []string, priority string) (Project, Task, error) {
	if err := validateGoalText(goal); err != nil {
		return Project{}, Task{}, err
	}
	priority = strings.TrimSpace(priority)
	if priority == "" {
		priority = PriorityMedium
	}
	if !ValidPriority(priority) {
		return Project{}, Task{}, fmt.Errorf("invalid project priority %q (critical|high|medium|low)", priority)
	}
	derivedName, err := r.uniqueName(ctx, strings.TrimSpace(name), goal, "")
	if err != nil {
		return Project{}, Task{}, err
	}
	name = derivedName
	caps = NormalizeCapabilities(caps)
	if !ValidCapability(primary) {
		primary = PrimaryCapability(caps)
	}
	projectID, goalID, taskID := ids.New(), ids.New(), ids.New()
	criteriaJSON, err := marshalCriteria(criteria)
	if err != nil {
		return Project{}, Task{}, err
	}
	toolsJSON, err := defaultToolsJSON(primary)
	if err != nil {
		return Project{}, Task{}, err
	}
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return Project{}, Task{}, fmt.Errorf("marshalling capabilities: %w", err)
	}

	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Project{}, Task{}, fmt.Errorf("beginning project create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if priority == PriorityCritical {
		if _, err := tx.ExecContext(ctx,
			`UPDATE projects SET priority = ? WHERE priority = ?`,
			PriorityHigh, PriorityCritical); err != nil {
			return Project{}, Task{}, fmt.Errorf("demoting the previous critical project: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO projects (id, name, goal, repository_path, capabilities_json, priority) VALUES (?, ?, ?, ?, ?, ?)`,
		projectID, name, goal, nullIfEmpty(repositoryPath), string(capsJSON), priority,
	); err != nil {
		return Project{}, Task{}, fmt.Errorf("inserting project: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO goals (id, project_id, text) VALUES (?, ?, ?)`,
		goalID, projectID, goal,
	); err != nil {
		return Project{}, Task{}, fmt.Errorf("inserting goal: %w", err)
	}
	// allowed_tools_json defaults to '[]' (migration 0005): the
	// task inherits the daemon-wide default from
	// config.job_pod.default_tools. M2-T4 commit 4 widens the
	// signature to accept a per-task override.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tasks (id, project_id, goal_id, title, acceptance_criteria_json, allowed_tools_json, capability) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		taskID, projectID, goalID, goal, criteriaJSON, toolsJSON, primary,
	); err != nil {
		return Project{}, Task{}, fmt.Errorf("inserting task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Project{}, Task{}, fmt.Errorf("committing project create: %w", err)
	}

	p, err := r.Get(ctx, projectID)
	if err != nil {
		return Project{}, Task{}, err
	}
	task, err := r.Task(ctx, taskID)
	if err != nil {
		return Project{}, Task{}, err
	}
	return p, task, nil
}

// SubmitGoal adds a new goal (and its M1 task) to an existing project.
func (r *Repo) SubmitGoal(ctx context.Context, projectID, goalText string, criteria []string) (Task, error) {
	if err := validateGoalText(goalText); err != nil {
		return Task{}, err
	}
	p, err := r.Get(ctx, projectID)
	if err != nil {
		return Task{}, err
	}
	goalID, taskID := ids.New(), ids.New()
	criteriaJSON, err := marshalCriteria(criteria)
	if err != nil {
		return Task{}, err
	}
	capability := InferTaskCapability(goalText, p.Capabilities, p.RepositoryPath)
	toolsJSON, err := defaultToolsJSON(capability)
	if err != nil {
		return Task{}, err
	}
	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Task{}, fmt.Errorf("beginning goal submit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO goals (id, project_id, text) VALUES (?, ?, ?)`,
		goalID, projectID, goalText,
	); err != nil {
		return Task{}, fmt.Errorf("inserting goal: %w", err)
	}
	// allowed_tools_json defaults to '[]' (migration 0005). See Create
	// above for the M2-T4 commit 4 widening rationale.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO tasks (id, project_id, goal_id, title, acceptance_criteria_json, allowed_tools_json, capability) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		taskID, projectID, goalID, goalText, criteriaJSON, toolsJSON, capability,
	); err != nil {
		return Task{}, fmt.Errorf("inserting task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Task{}, fmt.Errorf("committing goal submit: %w", err)
	}
	return r.Task(ctx, taskID)
}

// projectColumns is the canonical projection for a project row.
const projectColumns = `id, name, goal, status, priority, COALESCE(repository_path, ''),
		        execution_json, COALESCE(capabilities_json, '[]'), COALESCE(boundaries, ''),
		        COALESCE(sources_json, '[]'), COALESCE(onramp, ''), COALESCE(approved_plan_id, ''),
		        created_at`

// rowScanner is satisfied by *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanProject decodes one project row.
func scanProject(row rowScanner) (Project, error) {
	var p Project
	var execJSON, capsJSON, sourcesJSON, createdAt string
	if err := row.Scan(&p.ID, &p.Name, &p.Goal, &p.Status, &p.Priority, &p.RepositoryPath,
		&execJSON, &capsJSON, &p.Boundaries, &sourcesJSON, &p.OnRamp, &p.ApprovedPlanID, &createdAt); err != nil {
		return Project{}, err
	}
	if err := decodeExecution(p.ID, execJSON, &p.Execution); err != nil {
		return Project{}, err
	}
	p.Capabilities = decodeCapabilities(capsJSON)
	if strings.TrimSpace(sourcesJSON) != "" {
		if err := json.Unmarshal([]byte(sourcesJSON), &p.Sources); err != nil {
			return Project{}, fmt.Errorf("decoding project sources for %s: %w", p.ID, err)
		}
	}
	var perr error
	if p.CreatedAt, perr = time.Parse(time.RFC3339, createdAt); perr != nil {
		return Project{}, fmt.Errorf("parsing project timestamp %q: %w", createdAt, perr)
	}
	return p, nil
}

// Get loads one project by ID.
func (r *Repo) Get(ctx context.Context, id string) (Project, error) {
	p, err := scanProject(r.store.DB().QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return Project{}, fmt.Errorf("loading project: %w", err)
	}
	return p, nil
}

// List loads every project in dashboard order: priority first, then newest.
// It drains and closes the row set before returning, so a caller can issue
// per-project reads on the single-writer store without deadlocking.
func (r *Repo) List(ctx context.Context) ([]Project, error) {
	rows, err := r.store.ReadDB().QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects
		 ORDER BY CASE priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1
		                       WHEN 'medium' THEN 2 ELSE 3 END,
		          created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("reading project row: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	return out, nil
}

// Count returns the number of projects.
func (r *Repo) Count(ctx context.Context) (int, error) {
	var n int
	if err := r.store.ReadDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting projects: %w", err)
	}
	return n, nil
}

// decodeCapabilities reads the capability set. An empty or corrupt value is
// the safe document fallback; migration 0033 backfilled every old row.
func decodeCapabilities(raw string) []string {
	var caps []string
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &caps); err != nil {
			caps = nil
		}
	}
	return NormalizeCapabilities(caps)
}

// decodeExecution unmarshals projects.execution_json into ex. The column is
// NOT NULL DEFAULT '{}' (migration 0016), so an empty value is defensively
// ignored rather than treated as an error.
func decodeExecution(projectID, raw string, ex *Execution) error {
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), ex); err != nil {
		return fmt.Errorf("decoding execution config for project %s: %w", projectID, err)
	}
	return nil
}

// SetExecution records the per-project §6.2 execution override (F3-T4,
// ADR-0031). The zero value clears the override (back to archetype
// defaults). A missing project is ErrNotFound.
// SetPriority updates a project's priority. Setting a project to critical
// demotes any other critical project to high in the same transaction, so the
// single-critical invariant is never transiently violated.
func (r *Repo) SetPriority(ctx context.Context, id, priority string) error {
	if !ValidPriority(priority) {
		return fmt.Errorf("invalid project priority %q (critical|high|medium|low)", priority)
	}
	tx, err := r.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning priority update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if priority == PriorityCritical {
		if _, err := tx.ExecContext(ctx,
			`UPDATE projects SET priority = ? WHERE priority = ? AND id <> ?`,
			PriorityHigh, PriorityCritical, id); err != nil {
			return fmt.Errorf("demoting previous critical project: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE projects SET priority = ? WHERE id = ?`, priority, id)
	if err != nil {
		return fmt.Errorf("setting project priority: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("setting project priority: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing priority update: %w", err)
	}
	return nil
}

func (r *Repo) SetExecution(ctx context.Context, id string, ex Execution) error {
	raw, err := json.Marshal(ex)
	if err != nil {
		return fmt.Errorf("marshalling execution config: %w", err)
	}
	res, err := r.store.DB().ExecContext(ctx,
		`UPDATE projects SET execution_json = ? WHERE id = ?`, string(raw), id)
	if err != nil {
		return fmt.Errorf("setting execution config: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("setting execution config: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return nil
}

// SetRepositoryPath records the repository root the M5-T8 indexer walks
// (ADR-0028 §1). An empty path clears it. A missing project is ErrNotFound.
func (r *Repo) SetRepositoryPath(ctx context.Context, id, path string) error {
	res, err := r.store.DB().ExecContext(ctx,
		`UPDATE projects SET repository_path = ? WHERE id = ?`, nullIfEmpty(path), id)
	if err != nil {
		return fmt.Errorf("setting repository path: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("setting repository path: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return nil
}

// WithRepository returns every project that has a repository_path, ordered by
// creation. limit ≤ 0 means no limit. It is the M5-T8 idle indexer's work
// list (ADR-0028 §6).
func (r *Repo) WithRepository(ctx context.Context, limit int) ([]Project, error) {
	q := `SELECT id, name, goal, status, priority, COALESCE(repository_path, ''), execution_json, COALESCE(capabilities_json, '[]'), created_at
	      FROM projects
	      WHERE repository_path IS NOT NULL AND repository_path <> ''
	      ORDER BY CASE priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END, created_at`
	var args []any
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := r.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listing projects with repositories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Project
	for rows.Next() {
		var p Project
		var execJSON, capsJSON, createdAt string
		if err := rows.Scan(&p.ID, &p.Name, &p.Goal, &p.Status, &p.Priority, &p.RepositoryPath, &execJSON, &capsJSON, &createdAt); err != nil {
			return nil, fmt.Errorf("scanning project: %w", err)
		}
		if err := decodeExecution(p.ID, execJSON, &p.Execution); err != nil {
			return nil, err
		}
		p.Capabilities = decodeCapabilities(capsJSON)
		var perr error
		if p.CreatedAt, perr = time.Parse(time.RFC3339, createdAt); perr != nil {
			return nil, fmt.Errorf("parsing project timestamp %q: %w", createdAt, perr)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating projects: %w", err)
	}
	return out, nil
}

// EnvelopeFor is the structural seam between the per-task tool
// override and the daemon-wide default (config.job_pod.default_tools).
// The merge rule is "task override wins if non-empty; otherwise the
// passed-in default applies". An empty override + an empty default
// is a valid configuration that yields an empty envelope.
//
// EnvelopeFor is the method that satisfies internalapi.ToolEnvLookup
// in M2-T4. The two-step lookup (job -> task) means the caller only
// needs the job ID; the repo resolves the task.
//
// Errors:
//   - ErrNotFound (wrapped) if either the job or the task is missing.
//   - toolenvelope.ErrUnknownTool (wrapped) if the task's
//     allowed_tools_json contains a closed-set violation. The CHECK
//     constraint on the column should prevent this at write time; the
//     parse error is the defense-in-depth for a hand-edited database.
func (r *Repo) EnvelopeFor(ctx context.Context, jobID string, defaultEnv toolenvelope.Envelope) (toolenvelope.Envelope, error) {
	var taskID string
	err := r.store.DB().QueryRowContext(ctx,
		`SELECT task_id FROM jobs WHERE id = ?`, jobID,
	).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return toolenvelope.Envelope{}, fmt.Errorf("%w: %s", ErrNotFound, jobID)
	}
	if err != nil {
		return toolenvelope.Envelope{}, fmt.Errorf("loading task for job %s: %w", jobID, err)
	}
	task, err := r.Task(ctx, taskID)
	if err != nil {
		return toolenvelope.Envelope{}, err
	}
	if len(task.AllowedTools) == 0 {
		return defaultEnv, nil
	}
	return toolenvelope.Parse(task.AllowedTools)
}

// taskColumns is the shared column list for task reads, so the schema and
// the Go field mapping cannot drift.
const taskColumns = `id, project_id, COALESCE(goal_id, ''), COALESCE(parent_task_id, ''),
	title, COALESCE(description, ''), COALESCE(capability, ''), status, task_type, depends_on_json,
	acceptance_criteria_json, budget_json, priority, allowed_tools_json, retry_baseline, COALESCE(cycle_id, ''), COALESCE(checks_json, '')`

// scanTask reads one row produced by taskColumns.
func scanTask(row interface{ Scan(...any) error }) (Task, error) {
	var t Task
	var depsJSON, criteriaJSON, budgetJSON, allowedToolsJSON, checksJSON string
	if err := row.Scan(&t.ID, &t.ProjectID, &t.GoalID, &t.ParentID, &t.Title, &t.Description,
		&t.Capability, &t.Status, &t.TaskType, &depsJSON, &criteriaJSON, &budgetJSON, &t.Priority, &allowedToolsJSON,
		&t.RetryBaseline, &t.CycleID, &checksJSON); err != nil {
		return Task{}, err
	}
	if depsJSON != "" && depsJSON != "[]" {
		if err := json.Unmarshal([]byte(depsJSON), &t.DependsOn); err != nil {
			return Task{}, fmt.Errorf("decoding depends_on for task %s: %w", t.ID, err)
		}
	}
	if err := json.Unmarshal([]byte(criteriaJSON), &t.Criteria); err != nil {
		return Task{}, fmt.Errorf("decoding criteria for task %s: %w", t.ID, err)
	}
	if budgetJSON != "" && budgetJSON != "{}" {
		if err := json.Unmarshal([]byte(budgetJSON), &t.Budget); err != nil {
			return Task{}, fmt.Errorf("decoding budget for task %s: %w", t.ID, err)
		}
	}
	// allowed_tools_json is a JSON array; an empty '[]' decodes to a
	// non-nil empty slice, which is the "use config default" signal
	// to the runtime. We normalize to nil so the field reads cleanly
	// as "no override".
	if allowedToolsJSON != "" && allowedToolsJSON != "[]" {
		if err := json.Unmarshal([]byte(allowedToolsJSON), &t.AllowedTools); err != nil {
			return Task{}, fmt.Errorf("decoding allowed_tools for task %s: %w", t.ID, err)
		}
	}
	if checksJSON != "" && checksJSON != "null" {
		var checks ExecutionChecks
		if err := json.Unmarshal([]byte(checksJSON), &checks); err != nil {
			return Task{}, fmt.Errorf("decoding checks for task %s: %w", t.ID, err)
		}
		t.Checks = &checks
	}
	return t, nil
}

// JobProject resolves the project that owns a job. It is used by the
// internal API to attach the caller's project for context_swap ownership
// checks (M3-T7 finding B). An unknown job is ErrNotFound.
func (r *Repo) JobProject(ctx context.Context, jobID string) (string, error) {
	var projectID string
	err := r.store.DB().QueryRowContext(ctx,
		`SELECT project_id FROM jobs WHERE id = ?`, jobID).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: %s", ErrNotFound, jobID)
	}
	if err != nil {
		return "", fmt.Errorf("loading project for job %s: %w", jobID, err)
	}
	return projectID, nil
}

// JobTask resolves a job to its owning task and the job's current
// state. It is the job-context lookup for GET /internal/v1/jobs/{id}
// (known-issues O2/F-3): the route previously loaded a *task* by a *job*
// id — always a 404 in production — and hardcoded the state to
// "running". An unknown job is ErrNotFound.
func (r *Repo) JobTask(ctx context.Context, jobID string) (Task, string, error) {
	var taskID, state string
	err := r.store.DB().QueryRowContext(ctx,
		`SELECT task_id, state FROM jobs WHERE id = ?`, jobID).Scan(&taskID, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, "", fmt.Errorf("%w: %s", ErrNotFound, jobID)
	}
	if err != nil {
		return Task{}, "", fmt.Errorf("loading task for job %s: %w", jobID, err)
	}
	t, err := r.Task(ctx, taskID)
	if err != nil {
		return Task{}, "", err
	}
	return t, state, nil
}

// Task loads one task by ID.
func (r *Repo) Task(ctx context.Context, id string) (Task, error) {
	row := r.store.DB().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, fmt.Errorf("%w (task): %s", ErrNotFound, id)
	}
	if err != nil {
		return Task{}, fmt.Errorf("loading task: %w", err)
	}
	return t, nil
}
