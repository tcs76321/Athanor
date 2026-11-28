// Package discovery turns a project goal into a portfolio of concrete
// directions. It is deliberately separate from the dialectical engine: the
// engine's divergence/evaluation phases select one winner, while discovery must
// preserve many distinct options for a human to choose from.
//
// The package owns the structured option model, the prompt contract, a
// deterministic validator/scorer, and the durable session store. The actual
// model call lives in an adapter (cmd/athanor) so internal/ stays free of
// provider details.
package discovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// Option is one direction in a discovery portfolio. It is a work contract:
// what will exist, how it works, and how that is checked. The four required
// fields are the comparison surface; scope, risks, and assumptions are
// optional detail.
type Option struct {
	ID      string `json:"id,omitempty"`
	Title   string `json:"title"`
	Outcome string `json:"outcome"`
	Method  string `json:"method"`
	Check   string `json:"check"`
	Scope   string `json:"scope,omitempty"`
	// Horizon is "initial" (a first-slice MVP direction) or "later" (a
	// medium-term bet worth queuing, not mixing into the first plan).
	Horizon string `json:"horizon,omitempty"`
	// FirstSlice is the smallest checkable artifact this direction can
	// produce in one plan.
	FirstSlice  string   `json:"first_slice,omitempty"`
	Risks       []string `json:"risks"`
	Assumptions []string `json:"assumptions"`
}

// Session is one durable discovery run for a project.
type Session struct {
	ID            string
	ProjectID     string
	Status        string
	Brief         string
	Error         string
	SelectedID    string
	SelectedIDs   []string
	SelectionMode string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Options       []Option
}

// Request is the generator's input.
type Request struct {
	Goal       string
	Boundaries string
	Sources    []string
	Count      int
	// Progress is an optional observer for a long discovery call. It is not
	// used by the pure prompt/parser/scorer; the UI and CLI can attach one to
	// make the single model call visible while it runs.
	Progress func(ProgressEvent)
	// Repair is set on a retry after a parse or validation failure. It carries
	// the bounded rejection reason so the model can correct the contract.
	Repair string
}

// ProgressEvent is one observable step in a discovery run.
type ProgressEvent struct {
	Stage   string
	Detail  string
	Model   string
	Bytes   int
	Options int
	// Tail is the most recent slice of the model response, when the generator
	// can stream it. It is display-only and already bounded by the caller.
	Tail string
}

// Report emits one progress event when an observer is attached.
func (r Request) Report(ev ProgressEvent) {
	if r.Progress != nil {
		r.Progress(ev)
	}
}

// Generator produces a JSON option array from a request.
type Generator interface {
	Generate(ctx context.Context, req Request) (string, error)
}

// BuildPrompt is the closed prompt contract. It demands a JSON array and a
// spread of domains and angles; it also states the honesty rules explicitly so
// a local model does not invent market data.
func BuildPrompt(req Request) string {
	count := req.Count
	if count < 4 {
		count = 6
	}
	var b strings.Builder
	b.WriteString("You are Athanor's discovery planner. Produce a portfolio of concrete, distinct directions for executing the goal below. A direction is an approach to the work itself: coverage, method, format, audience, or scope. Stay inside the goal's subject; vary the angle, not the field.\n\n")
	fmt.Fprintf(&b, "GOAL: %s\n", strings.TrimSpace(req.Goal))
	if strings.TrimSpace(req.Boundaries) != "" {
		fmt.Fprintf(&b, "\nBOUNDARIES (hard limits and exclusions):\n%s\n", strings.TrimSpace(req.Boundaries))
	}
	if len(req.Sources) > 0 {
		b.WriteString("\nALLOWED SOURCES (do not claim to have read anything else):\n")
		for _, s := range req.Sources {
			fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(s))
		}
	}
	fmt.Fprintf(&b, "\nReturn EXACTLY a JSON array of %d objects. Stay inside the goal's subject; vary the outcome, method, deliverable form, or check rather than jumping to unrelated fields. Cover at least 4 distinct angles. If you cannot produce %d, return at least 4 complete objects; never return a partial object.\n", count, count)
	b.WriteString("Each object must have these keys: title, outcome, method, check, horizon, first_slice, risks (array of strings), assumptions (array of strings), and optionally scope.\n")
	b.WriteString("Every required key must be non-empty; risks and assumptions may be empty arrays.\n")
	b.WriteString("FIELD MEANINGS:\n")
	b.WriteString("- horizon: exactly \"initial\" or \"later\". initial = a first-slice MVP that can be planned and checked now. later = a useful medium-term bet, not part of the first plan.\n")
	b.WriteString("- first_slice: for an initial direction, the smallest artifact that proves the direction works and how it is checked. For a later direction, the first milestone you would revisit.\n")
	b.WriteString("- outcome: what will exist when this direction succeeds, and the gap it closes; one or two sentences.\n")
	b.WriteString("- method: the distinctive approach or technique that produces the outcome.\n")
	b.WriteString("- check: the concrete test or review that proves the outcome is useful.\n")
	b.WriteString("- scope (optional): the part of the goal this covers, and what it excludes.\n")
	b.WriteString("- risks / assumptions: disclosed risks and explicit assumptions. Put an unsourced claim under assumptions, never in a fake citation.\n")
	if repair := strings.TrimSpace(req.Repair); repair != "" {
		if len(repair) > 500 {
			repair = repair[:500] + "…"
		}
		b.WriteString("\nREPAIR REQUIRED: the previous response was rejected: " + repair + "\n")
		b.WriteString("Return the complete JSON array again. Every object must include title, outcome, method, check, horizon, and first_slice. Return at least 4 complete directions.\n")
	}
	b.WriteString("RULES:\n")
	b.WriteString("- Be specific about the outcome, method, and check.\n")
	b.WriteString("- At least 4 directions must have horizon \"initial\". Do not turn the first project into a whole program: put medium-term ideas under \"later\".\n")
	b.WriteString("- Prefer directions whose deliverable can be checked by a concrete check, not a vague impression.\n")
	b.WriteString("- Do not add a commercial or fundraising framing unless the goal explicitly asks for one.\n")
	b.WriteString("- Do not estimate time, cost, human effort, or required skills; Athanor runs locally under its own budget.\n")
	b.WriteString("- Do NOT invent market sizes, financial figures, or citations.\n")
	b.WriteString("- Output only the JSON array, with no markdown fence or commentary.\n")
	return b.String()
}

// Parse extracts and decodes the option array from a model response. It
// tolerates surrounding prose and a fenced block; malformed JSON is a typed
// error so the caller can show a retry rather than a silent empty portfolio.
func Parse(raw string) ([]Option, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("discovery: empty response")
	}
	// The contract asks for an array. Try that first, including a fenced or
	// prose-wrapped array.
	if start := strings.Index(s, "["); start >= 0 {
		if end := strings.LastIndex(s, "]"); end > start {
			var out []Option
			if err := json.Unmarshal([]byte(s[start:end+1]), &out); err == nil && len(out) > 0 {
				return out, nil
			}
		}
		// A truncated array has no closing `]`; keep every complete object.
		if body := s[start:]; !strings.Contains(body, "]") {
			if last := strings.LastIndex(body, "}"); last >= 0 {
				var out []Option
				if err := json.Unmarshal([]byte(body[:last+1]+"]"), &out); err == nil && len(out) > 0 {
					return out, nil
				}
			}
		}
		if out := parseSequence(s[start:]); len(out) > 0 {
			return out, nil
		}
	}
	// Some models wrap the array in an object: {"options": [...]}.
	if start := strings.Index(s, "{"); start >= 0 {
		var wrapped struct {
			Options []Option `json:"options"`
		}
		if err := json.Unmarshal([]byte(s[start:]), &wrapped); err == nil && len(wrapped.Options) > 0 {
			return wrapped.Options, nil
		}
		// Some models emit a sequence of option objects without the outer
		// array. Accept that shape rather than failing a useful portfolio.
		if out := parseSequence(s[start:]); len(out) > 0 {
			return out, nil
		}
	}
	return nil, fmt.Errorf("discovery: response contains no JSON options")
}

// parseSequence decodes one or more complete JSON objects from a fragment. It
// is used for a truncated array and for a model that emits concatenated
// option objects without the enclosing brackets; Validate still enforces the
// portfolio's minimum size and spread.
func parseSequence(s string) []Option {
	dec := json.NewDecoder(strings.NewReader(s))
	var out []Option
	for {
		var o Option
		if err := dec.Decode(&o); err != nil {
			break
		}
		if strings.TrimSpace(o.Title) != "" {
			out = append(out, o)
		}
	}
	return out
}

// Dedupe removes obvious duplicate titles, keeping the first occurrence.
func Dedupe(in []Option) []Option {
	seen := map[string]bool{}
	out := make([]Option, 0, len(in))
	for _, o := range in {
		key := strings.ToLower(strings.TrimSpace(o.Title))
		key = strings.Join(strings.Fields(key), " ")
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, o)
	}
	return out
}

// Sanitize keeps the complete directions and drops incomplete ones, recording
// a bounded reason for each drop. Scope is optional detail; title, outcome,
// method, and check are substantive and cannot be invented.
func Sanitize(opts []Option) ([]Option, []string) {
	out := make([]Option, 0, len(opts))
	var dropped []string
	for i := range opts {
		o := opts[i]
		o.Title = strings.TrimSpace(o.Title)
		o.Outcome = strings.TrimSpace(o.Outcome)
		o.Method = strings.TrimSpace(o.Method)
		o.Check = strings.TrimSpace(o.Check)
		o.Scope = strings.TrimSpace(o.Scope)
		o.Horizon = strings.ToLower(strings.TrimSpace(o.Horizon))
		if o.Horizon == "" {
			o.Horizon = "initial"
		}
		o.FirstSlice = strings.TrimSpace(o.FirstSlice)
		missing := []string{}
		for name, value := range map[string]string{
			"title":   o.Title,
			"outcome": o.Outcome,
			"method":  o.Method,
			"check":   o.Check,
		} {
			if value == "" {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			label := o.Title
			if label == "" {
				label = fmt.Sprintf("option %d", i+1)
			}
			dropped = append(dropped, label+": missing "+strings.Join(missing, ", "))
			continue
		}
		out = append(out, o)
	}
	return out, dropped
}

// Validate enforces the portfolio's non-negotiables. It is intentionally
// about structure and spread, not taste: the human chooses. It returns the
// bounded slice the caller must persist (a model may return more than 16).
func Validate(opts []Option) ([]Option, error) {
	if len(opts) < 4 {
		return nil, fmt.Errorf("discovery: need at least 4 usable directions, got %d", len(opts))
	}
	if len(opts) > 16 {
		opts = opts[:16]
	}
	methods := map[string]bool{}
	initial := 0
	for i, o := range opts {
		missing := []string{}
		for name, value := range map[string]string{
			"title":   o.Title,
			"outcome": o.Outcome,
			"method":  o.Method,
			"check":   o.Check,
		} {
			if strings.TrimSpace(value) == "" {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return nil, fmt.Errorf("discovery: option %d is missing %s", i+1, strings.Join(missing, ", "))
		}
		horizon := strings.ToLower(strings.TrimSpace(o.Horizon))
		if horizon == "" {
			horizon = "initial"
		}
		opts[i].Horizon = horizon
		if horizon != "initial" && horizon != "later" {
			return nil, fmt.Errorf("discovery: option %d has unknown horizon %q", i+1, o.Horizon)
		}
		if horizon == "initial" {
			initial++
		}
		methods[strings.ToLower(strings.TrimSpace(o.Method))] = true
	}
	if initial < 3 {
		return nil, fmt.Errorf("discovery: need at least 3 initial directions, got %d", initial)
	}
	if len(methods) < 3 {
		return nil, fmt.Errorf("discovery: portfolio covers only %d methods; need at least 3", len(methods))
	}
	return opts, nil
}

// Store persists discovery sessions and options.
type Store struct{ db *store.Store }

func NewStore(s *store.Store) *Store { return &Store{db: s} }

// Begin creates a durable, in-progress discovery session before the model
// call. A Core restart therefore shows "in progress" (or a stale failure)
// instead of silently returning to the brief.
func (s *Store) Begin(ctx context.Context, projectID, brief string) (Session, error) {
	sessionID := ids.New()
	if _, err := s.db.DB().ExecContext(ctx,
		`INSERT INTO discovery_sessions (id, project_id, status, brief) VALUES (?, ?, 'generating', ?)`,
		sessionID, projectID, brief); err != nil {
		return Session{}, fmt.Errorf("creating discovery session: %w", err)
	}
	sess, ok, err := s.Get(ctx, projectID)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, fmt.Errorf("discovery: session disappeared after begin")
	}
	return sess, nil
}

// Complete replaces a generating session with its scored options and marks it
// ready. It is transactional: a partial option set is never visible.
func (s *Store) Complete(ctx context.Context, sessionID string, opts []Option) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, o := range opts {
		id := ids.New()
		risks, _ := json.Marshal(o.Risks)
		assumptions, _ := json.Marshal(o.Assumptions)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO discovery_options (
				id, session_id, sort_order, title, outcome, method,
				verification, scope, risks_json, assumptions_json, horizon, first_slice)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, sessionID, i, o.Title, o.Outcome, o.Method,
			o.Check, o.Scope, string(risks), string(assumptions), o.Horizon, o.FirstSlice); err != nil {
			return fmt.Errorf("saving discovery option: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE discovery_sessions SET status = 'ready', error = '' WHERE id = ?`, sessionID); err != nil {
		return fmt.Errorf("marking discovery ready: %w", err)
	}
	return tx.Commit()
}

// Fail marks a generating session failed with a bounded, user-facing reason.
func (s *Store) Fail(ctx context.Context, sessionID, msg string) {
	if _, err := s.db.DB().ExecContext(ctx,
		`UPDATE discovery_sessions SET status = 'failed', error = ? WHERE id = ?`, msg, sessionID); err != nil {
		slog.Error("discovery: marking session failed", "session", sessionID, "err", err)
	}
}

// Save is the convenience path used by tests and callers that already hold a
// complete portfolio: begin, complete, return the newest session.
func (s *Store) Save(ctx context.Context, projectID, brief string, opts []Option) (Session, error) {
	sess, err := s.Begin(ctx, projectID, brief)
	if err != nil {
		return Session{}, err
	}
	if err := s.Complete(ctx, sess.ID, opts); err != nil {
		return Session{}, err
	}
	got, ok, err := s.Get(ctx, projectID)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, fmt.Errorf("discovery: session disappeared after save")
	}
	return got, nil
}

// Get returns the project's newest session with its options.
func (s *Store) Get(ctx context.Context, projectID string) (Session, bool, error) {
	var sess Session
	var createdAt, updatedAt, selectedIDsJSON string
	err := s.db.DB().QueryRowContext(ctx, `
		SELECT id, project_id, status, brief, error, selected_option_id,
		       selected_option_ids_json, selection_mode, created_at, updated_at
		  FROM discovery_sessions WHERE project_id = ? ORDER BY created_at DESC LIMIT 1`,
		projectID).Scan(&sess.ID, &sess.ProjectID, &sess.Status, &sess.Brief,
		&sess.Error, &sess.SelectedID, &selectedIDsJSON, &sess.SelectionMode, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}
	if strings.TrimSpace(selectedIDsJSON) != "" {
		_ = json.Unmarshal([]byte(selectedIDsJSON), &sess.SelectedIDs)
	}
	sess.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	sess.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, title, outcome, method, verification, scope,
		       risks_json, assumptions_json, horizon, first_slice
		  FROM discovery_options WHERE session_id = ? ORDER BY sort_order`, sess.ID)
	if err != nil {
		return Session{}, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var o Option
		var risks, assumptions string
		if err := rows.Scan(&o.ID, &o.Title, &o.Outcome, &o.Method,
			&o.Check, &o.Scope, &risks, &assumptions, &o.Horizon, &o.FirstSlice); err != nil {
			return Session{}, false, err
		}
		_ = json.Unmarshal([]byte(risks), &o.Risks)
		_ = json.Unmarshal([]byte(assumptions), &o.Assumptions)
		sess.Options = append(sess.Options, o)
	}
	return sess, true, rows.Err()
}

// Select records the human's chosen option for the newest session.
func (s *Store) Select(ctx context.Context, projectID, optionID string) error {
	return s.SelectMany(ctx, projectID, []string{optionID}, "single")
}

// SelectMany records the lead direction and optional compose companions.
// selected_option_id keeps the first ID for older readers; the JSON list is
// the authoritative selection.
func (s *Store) SelectMany(ctx context.Context, projectID string, optionIDs []string, mode string) error {
	if len(optionIDs) == 0 {
		return fmt.Errorf("discovery: at least one direction is required")
	}
	// A form can repeat an option id. Deduplicate while preserving order so a
	// crafted request cannot record the same direction twice.
	seen := make(map[string]bool, len(optionIDs))
	unique := make([]string, 0, len(optionIDs))
	for _, id := range optionIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return fmt.Errorf("discovery: at least one direction is required")
	}
	optionIDs = unique
	if mode != "single" && mode != "compose" {
		mode = "single"
	}
	if len(optionIDs) == 1 {
		mode = "single"
	}
	if mode == "single" && len(optionIDs) > 1 {
		optionIDs = optionIDs[:1]
	}
	if len(optionIDs) > 3 {
		optionIDs = optionIDs[:3]
	}
	var sessionID string
	if err := s.db.DB().QueryRowContext(ctx,
		`SELECT id FROM discovery_sessions WHERE project_id = ? ORDER BY created_at DESC LIMIT 1`,
		projectID).Scan(&sessionID); err != nil {
		return fmt.Errorf("discovery: no session for project: %w", err)
	}
	for _, optionID := range optionIDs {
		var exists int
		if err := s.db.DB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM discovery_options WHERE id = ? AND session_id = ?`,
			optionID, sessionID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return fmt.Errorf("discovery: option %s is not in this session", optionID)
		}
	}
	idsJSON, _ := json.Marshal(optionIDs)
	_, err := s.db.DB().ExecContext(ctx,
		`UPDATE discovery_sessions SET selected_option_id = ?, selected_option_ids_json = ?, selection_mode = ? WHERE id = ?`,
		optionIDs[0], string(idsJSON), mode, sessionID)
	return err
}

// BacklogItem is one direction queued for a later cycle.
type BacklogItem struct {
	ID, ProjectID, SourceOptionID string
	Title, Outcome, Method, Check string
	Scope, FirstSlice, Horizon    string
	Status                        string
	CreatedAt                     time.Time
}

// Queue copies an option into the project backlog for later planning.
func (s *Store) Queue(ctx context.Context, projectID, optionID string) (BacklogItem, error) {
	sess, ok, err := s.Get(ctx, projectID)
	if err != nil {
		return BacklogItem{}, err
	}
	if !ok {
		return BacklogItem{}, fmt.Errorf("discovery: no session for project")
	}
	var o Option
	found := false
	for _, candidate := range sess.Options {
		if candidate.ID == optionID {
			o, found = candidate, true
			break
		}
	}
	if !found {
		return BacklogItem{}, fmt.Errorf("discovery: option %s is not in this session", optionID)
	}
	id := ids.New()
	if _, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO project_backlog_items
			(id, project_id, source_option_id, title, outcome, method, check_text, scope, first_slice, horizon)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		id, projectID, optionID, o.Title, o.Outcome, o.Method, o.Check, o.Scope, o.FirstSlice, o.Horizon); err != nil {
		return BacklogItem{}, fmt.Errorf("discovery: queueing direction: %w", err)
	}
	return BacklogItem{ID: id, ProjectID: projectID, SourceOptionID: optionID,
		Title: o.Title, Outcome: o.Outcome, Method: o.Method, Check: o.Check,
		Scope: o.Scope, FirstSlice: o.FirstSlice, Horizon: o.Horizon, Status: "queued"}, nil
}

// Backlog lists queued directions for a project.
func (s *Store) Backlog(ctx context.Context, projectID string) ([]BacklogItem, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, project_id, source_option_id, title, outcome, method, check_text, scope, first_slice, horizon, status, created_at
		  FROM project_backlog_items WHERE project_id = ? ORDER BY created_at DESC, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []BacklogItem
	for rows.Next() {
		var b BacklogItem
		var created string
		if err := rows.Scan(&b.ID, &b.ProjectID, &b.SourceOptionID, &b.Title, &b.Outcome,
			&b.Method, &b.Check, &b.Scope, &b.FirstSlice, &b.Horizon, &b.Status, &created); err != nil {
			return nil, err
		}
		b.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, b)
	}
	return out, rows.Err()
}

// Reset also clears the backlog: a queued direction belongs to the goal that
// generated it.
func (s *Store) Reset(ctx context.Context, projectID string) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_backlog_items WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("deleting project backlog: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM discovery_options
		 WHERE session_id IN (SELECT id FROM discovery_sessions WHERE project_id = ?)`,
		projectID); err != nil {
		return fmt.Errorf("deleting discovery options: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM discovery_sessions WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("deleting discovery sessions: %w", err)
	}
	return tx.Commit()
}

// Service ties a generator to the store.
type Service struct {
	gen   Generator
	store *Store
}

func NewService(gen Generator, st *Store) *Service { return &Service{gen: gen, store: st} }

// Reset discards the project's discovery history (see Store.Reset).
func (s *Service) Reset(ctx context.Context, projectID string) error {
	return s.store.Reset(ctx, projectID)
}

// Generate runs one discovery pass. A generator error or an invalid portfolio
// is returned to the caller; nothing partial is persisted.
func (s *Service) Generate(ctx context.Context, projectID string, req Request) (Session, error) {
	if s.gen == nil {
		return Session{}, fmt.Errorf("discovery: no generator configured")
	}
	req.Report(ProgressEvent{Stage: "session", Detail: "creating durable discovery session"})
	sess, err := s.store.Begin(ctx, projectID, req.Boundaries)
	if err != nil {
		return Session{}, err
	}
	fail := func(err error) (Session, error) {
		req.Report(ProgressEvent{Stage: "failed", Detail: err.Error()})
		fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.store.Fail(fctx, sess.ID, err.Error())
		return Session{}, err
	}
	accept := func(raw string) ([]Option, []string, error) {
		opts, err := Parse(raw)
		if err != nil {
			return nil, nil, err
		}
		req.Report(ProgressEvent{Stage: "parse", Detail: "JSON parsed", Options: len(opts)})
		opts = Dedupe(opts)
		req.Report(ProgressEvent{Stage: "dedupe", Detail: "duplicate directions removed", Options: len(opts)})
		opts, dropped := Sanitize(opts)
		if len(dropped) > 0 {
			req.Report(ProgressEvent{
				Stage: "salvage", Detail: fmt.Sprintf("%d incomplete direction(s) dropped", len(dropped)),
				Options: len(opts),
			})
		}
		opts, err = Validate(opts)
		if err != nil {
			if len(dropped) > 0 {
				err = fmt.Errorf("%w (dropped: %s)", err, strings.Join(dropped, "; "))
			}
			return nil, dropped, err
		}
		req.Report(ProgressEvent{Stage: "validate", Detail: "portfolio meets the spread rules", Options: len(opts)})
		return opts, dropped, nil
	}

	req.Report(ProgressEvent{Stage: "model", Detail: "asking the model for a portfolio"})
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			// One bounded repair pass: a single missing field or a short
			// portfolio should not throw away the operator's brief.
			req.Repair = lastErr.Error()
			req.Report(ProgressEvent{Stage: "repair", Detail: "asking the model to repair the portfolio"})
		}
		raw, genErr := s.gen.Generate(ctx, req)
		if genErr != nil {
			return fail(genErr)
		}
		req.Report(ProgressEvent{Stage: "response", Detail: "model response received", Bytes: len(raw)})
		opts, _, acceptErr := accept(raw)
		if acceptErr == nil {
			if err := s.store.Complete(ctx, sess.ID, opts); err != nil {
				return fail(err)
			}
			req.Report(ProgressEvent{Stage: "save", Detail: "portfolio persisted", Options: len(opts)})
			got, ok, err := s.store.Get(ctx, projectID)
			if err != nil {
				return Session{}, err
			}
			if !ok {
				return Session{}, fmt.Errorf("discovery: session disappeared after completion")
			}
			return got, nil
		}
		lastErr = acceptErr
		req.Report(ProgressEvent{Stage: "rejected", Detail: acceptErr.Error()})
	}
	return fail(lastErr)
}

// Get and Select delegate to the store.
func (s *Service) Get(ctx context.Context, projectID string) (Session, bool, error) {
	return s.store.Get(ctx, projectID)
}

func (s *Service) Select(ctx context.Context, projectID, optionID string) error {
	return s.store.Select(ctx, projectID, optionID)
}

// SelectMany records a lead direction and optional compose companions.
func (s *Service) SelectMany(ctx context.Context, projectID string, optionIDs []string, mode string) error {
	return s.store.SelectMany(ctx, projectID, optionIDs, mode)
}

// Queue moves one direction to the project backlog.
func (s *Service) Queue(ctx context.Context, projectID, optionID string) (BacklogItem, error) {
	return s.store.Queue(ctx, projectID, optionID)
}

// Backlog lists queued directions.
func (s *Service) Backlog(ctx context.Context, projectID string) ([]BacklogItem, error) {
	return s.store.Backlog(ctx, projectID)
}
