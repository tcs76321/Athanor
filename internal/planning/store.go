package planning

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// Store persists planning sessions.
type Store struct{ db *store.Store }

func NewStore(s *store.Store) *Store { return &Store{db: s} }

// Begin starts a durable planning session for one project and direction. The
// project intent lives on the project; the session records the option so a
// stale plan cannot be shown after the operator chooses another direction.
func (s *Store) Begin(ctx context.Context, projectID, optionID string) (Session, error) {
	id := ids.New()
	if _, err := s.db.DB().ExecContext(ctx,
		`INSERT INTO plan_sessions (id, project_id, option_id, status, stage, heartbeat_at)
		 VALUES (?, ?, ?, 'generating', 'seed', strftime('%Y-%m-%dT%H:%M:%fZ','now'))`,
		id, projectID, optionID); err != nil {
		return Session{}, fmt.Errorf("creating plan session: %w", err)
	}
	sess, ok, err := s.getByID(ctx, id)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, fmt.Errorf("planning: session disappeared after begin")
	}
	return sess, nil
}

func (s *Store) Complete(ctx context.Context, sessionID string, candidates []Candidate) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, c := range candidates {
		tasks, _ := json.Marshal(c.Tasks)
		risks, _ := json.Marshal(c.Risks)
		assumptions, _ := json.Marshal(c.Assumptions)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO plan_candidates (id, session_id, sort_order, stance, status, title, summary, tasks_json, risks_json, assumptions_json)
			VALUES (?, ?, ?, ?, 'ready', ?, ?, ?, ?, ?)`,
			ids.New(), sessionID, i, c.Stance, c.Title, c.Summary, string(tasks), string(risks), string(assumptions)); err != nil {
			return fmt.Errorf("saving plan candidate: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE plan_sessions SET status = 'ready', error = '', stage = 'done',
		 expanded_count = ?, heartbeat_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`,
		len(candidates), sessionID); err != nil {
		return fmt.Errorf("marking plan ready: %w", err)
	}
	return tx.Commit()
}

// SaveSeeds persists the three seed scaffolds. The candidates are not
// approvable until their expansion calls fill in full tasks.
func (s *Store) SaveSeeds(ctx context.Context, sessionID string, seeds []Seed) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_candidates WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("clearing plan candidates: %w", err)
	}
	for i, seed := range seeds {
		tasks := make([]Task, 0, len(seed.TaskTitles))
		for _, title := range seed.TaskTitles {
			tasks = append(tasks, Task{Title: title})
		}
		tasksJSON, _ := json.Marshal(tasks)
		risksJSON, _ := json.Marshal(seed.Risks)
		assumptionsJSON, _ := json.Marshal(seed.Assumptions)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO plan_candidates (id, session_id, sort_order, stance, status, title, summary, tasks_json, risks_json, assumptions_json)
			VALUES (?, ?, ?, ?, 'seed', ?, ?, ?, ?, ?)`,
			ids.New(), sessionID, i, seed.Stance, seed.Title, seed.Summary,
			string(tasksJSON), string(risksJSON), string(assumptionsJSON)); err != nil {
			return fmt.Errorf("saving plan seed: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE plan_sessions SET stage = 'expanding', expanded_count = 0,
		 heartbeat_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, sessionID); err != nil {
		return fmt.Errorf("marking seeds saved: %w", err)
	}
	return tx.Commit()
}

// Progress persists the live run stage, model, sizes, tail, and heartbeat.
func (s *Store) Progress(ctx context.Context, sessionID, stage, model string, promptBytes, responseBytes int, tail string, tokens int) {
	if _, err := s.db.DB().ExecContext(ctx, `
		UPDATE plan_sessions SET
			stage = CASE WHEN ? <> '' THEN ? ELSE stage END,
			model = CASE WHEN ? <> '' THEN ? ELSE model END,
			prompt_bytes = MAX(prompt_bytes, ?),
			response_bytes = MAX(response_bytes, ?),
			tail = CASE WHEN ? <> '' THEN ? ELSE tail END,
			total_tokens = total_tokens + ?,
			heartbeat_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE id = ?`,
		stage, stage, model, model, promptBytes, responseBytes, tail, tail, tokens, sessionID); err != nil {
		slog.Warn("planning: persisting progress", "session", sessionID, "err", err)
	}
}

// MarkExpanding marks one seed as being expanded.
func (s *Store) MarkExpanding(ctx context.Context, sessionID string, index int) {
	if _, err := s.db.DB().ExecContext(ctx,
		`UPDATE plan_candidates SET status = 'expanding', error = ''
		  WHERE session_id = ? AND sort_order = ?`, sessionID, index); err != nil {
		slog.Warn("planning: marking candidate expanding", "session", sessionID, "index", index, "err", err)
	}
}

// SaveExpanded replaces one seed row with its complete plan.
func (s *Store) SaveExpanded(ctx context.Context, sessionID string, index int, c Candidate) error {
	tasks, _ := json.Marshal(c.Tasks)
	risks, _ := json.Marshal(c.Risks)
	assumptions, _ := json.Marshal(c.Assumptions)
	if _, err := s.db.DB().ExecContext(ctx, `
		UPDATE plan_candidates SET stance = ?, status = 'ready', title = ?, summary = ?,
			tasks_json = ?, risks_json = ?, assumptions_json = ?, error = '',
			expanded_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE session_id = ? AND sort_order = ?`,
		c.Stance, c.Title, c.Summary, string(tasks), string(risks), string(assumptions), sessionID, index); err != nil {
		return fmt.Errorf("saving expanded plan: %w", err)
	}
	if _, err := s.db.DB().ExecContext(ctx, `
		UPDATE plan_sessions SET expanded_count =
			(SELECT COUNT(*) FROM plan_candidates WHERE session_id = ? AND status = 'ready'),
			heartbeat_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, sessionID, sessionID); err != nil {
		return fmt.Errorf("updating expanded plan count: %w", err)
	}
	return nil
}

// FailCandidate marks one expansion failed; the other plans remain usable.
func (s *Store) FailCandidate(ctx context.Context, sessionID string, index int, msg string) {
	if _, err := s.db.DB().ExecContext(ctx,
		`UPDATE plan_candidates SET status = 'failed', error = ?
		  WHERE session_id = ? AND sort_order = ?`, msg, sessionID, index); err != nil {
		slog.Warn("planning: marking candidate failed", "session", sessionID, "index", index, "err", err)
	}
}

// Finish marks the run done when at least one plan expanded; otherwise it
// fails the session. Failed individual plans remain visible for retry.
func (s *Store) Finish(ctx context.Context, sessionID string) error {
	var ready int
	if err := s.db.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM plan_candidates WHERE session_id = ? AND status = 'ready'`, sessionID).Scan(&ready); err != nil {
		return err
	}
	status, errMsg, stage := "ready", "", "done"
	if ready == 0 {
		status, errMsg, stage = "failed", "no plan expanded successfully; generate again", "failed"
	}
	_, err := s.db.DB().ExecContext(ctx,
		`UPDATE plan_sessions SET status = ?, error = ?, stage = ?, expanded_count = ?,
		 heartbeat_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`,
		status, errMsg, stage, ready, sessionID)
	return err
}

// InterruptStale marks generations whose process died as interrupted. It is
// called at boot; the page then offers an immediate retry instead of waiting
// for a long timeout.
func (s *Store) InterruptStale(ctx context.Context, olderThan time.Duration) error {
	cutoff := time.Now().Add(-olderThan).UTC().Format("2006-01-02T15:04:05.000Z")
	var ids []string
	rows, err := s.db.DB().QueryContext(ctx,
		`SELECT id FROM plan_sessions WHERE status = 'generating'
		  AND (heartbeat_at IS NULL OR heartbeat_at < ?)`, cutoff)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`UPDATE plan_sessions SET status = 'failed', stage = 'interrupted',
			 stop_reason = 'interrupted', error = 'plan generation was interrupted; generate again'
			 WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE plan_candidates SET status = 'failed', error = 'interrupted'
			 WHERE session_id = ? AND status IN ('seed','expanding')`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Fail(ctx context.Context, sessionID, msg string) {
	if _, err := s.db.DB().ExecContext(ctx,
		`UPDATE plan_sessions SET status = 'failed', error = ?, stop_reason = 'failed',
		 stage = 'failed', heartbeat_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, msg, sessionID); err != nil {
		slog.Error("planning: marking session failed", "session", sessionID, "err", err)
	}
}

// Reset removes a project's planning sessions and candidates. It is used when
// the project intent changes: a plan generated for an older goal must never be
// shown as approvable.
func (s *Store) Reset(ctx context.Context, projectID string) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM plan_edit_messages
		 WHERE session_id IN (SELECT id FROM plan_sessions WHERE project_id = ?)`, projectID); err != nil {
		return fmt.Errorf("planning: deleting edit messages: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM plan_revisions
		 WHERE session_id IN (SELECT id FROM plan_sessions WHERE project_id = ?)`, projectID); err != nil {
		return fmt.Errorf("planning: deleting revisions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM plan_candidates
		 WHERE session_id IN (SELECT id FROM plan_sessions WHERE project_id = ?)`, projectID); err != nil {
		return fmt.Errorf("planning: deleting candidates: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_sessions WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("planning: deleting sessions: %w", err)
	}
	return tx.Commit()
}

func (s *Store) Get(ctx context.Context, projectID string) (Session, bool, error) {
	var id string
	err := s.db.DB().QueryRowContext(ctx, `
		SELECT id FROM plan_sessions WHERE project_id = ?
		ORDER BY created_at DESC, rowid DESC LIMIT 1`, projectID).Scan(&id)
	if err == sql.ErrNoRows {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}
	return s.getByID(ctx, id)
}

// getByID loads one session and its candidates by primary key, so Begin and
// Generate cannot accidentally return a different concurrent session.
func (s *Store) getByID(ctx context.Context, sessionID string) (Session, bool, error) {
	var sess Session
	var created, updated string
	var heartbeat sql.NullString
	err := s.db.DB().QueryRowContext(ctx, `
		SELECT id, project_id, option_id, status, error, stop_reason, stage, model,
		       prompt_bytes, response_bytes, tail, total_tokens, expanded_count,
		       heartbeat_at, selected_index, selected_revision_id, created_at, updated_at
		FROM plan_sessions WHERE id = ?`, sessionID).
		Scan(&sess.ID, &sess.ProjectID, &sess.OptionID, &sess.Status, &sess.Error,
			&sess.StopReason, &sess.Stage, &sess.Model, &sess.PromptBytes, &sess.ResponseBytes,
			&sess.Tail, &sess.TotalTokens, &sess.ExpandedCount, &heartbeat,
			&sess.SelectedIndex, &sess.SelectedRevisionID, &created, &updated)
	if err == sql.ErrNoRows {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}
	sess.CreatedAt, _ = time.Parse(time.RFC3339, created)
	sess.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	if heartbeat.Valid {
		sess.HeartbeatAt, _ = time.Parse(time.RFC3339, heartbeat.String)
	}
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, stance, status, error, title, summary, tasks_json, risks_json, assumptions_json
		FROM plan_candidates WHERE session_id = ? ORDER BY sort_order`, sess.ID)
	if err != nil {
		return Session{}, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c Candidate
		var tasks, risks, assumptions string
		if err := rows.Scan(&c.ID, &c.Stance, &c.Status, &c.Error, &c.Title, &c.Summary,
			&tasks, &risks, &assumptions); err != nil {
			return Session{}, false, err
		}
		if err := json.Unmarshal([]byte(tasks), &c.Tasks); err != nil {
			return Session{}, false, fmt.Errorf("planning: decoding tasks for %q: %w", c.Title, err)
		}
		if err := json.Unmarshal([]byte(risks), &c.Risks); err != nil {
			return Session{}, false, fmt.Errorf("planning: decoding risks for %q: %w", c.Title, err)
		}
		if err := json.Unmarshal([]byte(assumptions), &c.Assumptions); err != nil {
			return Session{}, false, fmt.Errorf("planning: decoding assumptions for %q: %w", c.Title, err)
		}
		sess.Candidates = append(sess.Candidates, c)
	}
	return sess, true, rows.Err()
}

func (s *Store) Select(ctx context.Context, projectID string, index int) error {
	sess, ok, err := s.Get(ctx, projectID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("planning: no session for project")
	}
	if sess.Status != "ready" {
		return fmt.Errorf("planning: session is %s, not ready", sess.Status)
	}
	if index < 0 || index >= len(sess.Candidates) {
		return fmt.Errorf("planning: candidate index %d out of range", index)
	}
	if sess.Candidates[index].Status != "ready" {
		return fmt.Errorf("planning: plan %d is %s, not ready", index, sess.Candidates[index].Status)
	}
	_, err = s.db.DB().ExecContext(ctx,
		`UPDATE plan_sessions SET selected_index = ? WHERE id = ?`, index, sess.ID)
	return err
}

// SelectByID records a candidate selected by stable ID rather than array
// position. The API uses this shape so a client cannot select a plan from a
// different session by index.
func (s *Store) SelectByID(ctx context.Context, projectID, candidateID string) error {
	sess, ok, err := s.Get(ctx, projectID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("planning: no session for project")
	}
	if sess.Status != "ready" {
		return fmt.Errorf("planning: session is %s, not ready", sess.Status)
	}
	index := -1
	for i := range sess.Candidates {
		if sess.Candidates[i].ID == candidateID {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("planning: candidate %s is not in this session", candidateID)
	}
	if sess.Candidates[index].Status != "ready" {
		return fmt.Errorf("planning: candidate %s is %s, not ready", candidateID, sess.Candidates[index].Status)
	}
	_, err = s.db.DB().ExecContext(ctx,
		`UPDATE plan_sessions SET selected_index = ? WHERE id = ?`, index, sess.ID)
	return err
}

// SaveRevision persists an immutable plan snapshot and applies it to the
// candidate's working copy. Approval still targets the revision id.
func (s *Store) SaveRevision(ctx context.Context, sessionID, candidateID, parentID, author, instruction, model string, c Candidate) (Revision, error) {
	id := ids.New()
	tasks, _ := json.Marshal(c.Tasks)
	risks, _ := json.Marshal(c.Risks)
	assumptions, _ := json.Marshal(c.Assumptions)
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Revision{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO plan_revisions
			(id, session_id, candidate_id, parent_revision_id, author, instruction, model,
			 title, summary, tasks_json, risks_json, assumptions_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, sessionID, candidateID, parentID, author, instruction, model,
		c.Title, c.Summary, string(tasks), string(risks), string(assumptions)); err != nil {
		return Revision{}, fmt.Errorf("planning: saving revision: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE plan_candidates SET title = ?, summary = ?, tasks_json = ?, risks_json = ?, assumptions_json = ?, status = 'ready', error = ''
		 WHERE id = ? AND session_id = ?`,
		c.Title, c.Summary, string(tasks), string(risks), string(assumptions), candidateID, sessionID)
	if err != nil {
		return Revision{}, fmt.Errorf("planning: applying revision: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Revision{}, fmt.Errorf("planning: candidate %s is not in session %s", candidateID, sessionID)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE plan_sessions SET selected_revision_id = ? WHERE id = ?`, id, sessionID); err != nil {
		return Revision{}, fmt.Errorf("planning: selecting revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Revision{}, err
	}
	return Revision{ID: id, SessionID: sessionID, CandidateID: candidateID,
		ParentRevisionID: parentID, Author: author, Instruction: instruction, Model: model,
		Title: c.Title, Summary: c.Summary, Tasks: c.Tasks, Risks: c.Risks,
		Assumptions: c.Assumptions, CreatedAt: time.Now()}, nil
}

// ListRevisions returns a candidate's revision history, newest first.
func (s *Store) ListRevisions(ctx context.Context, candidateID string) ([]Revision, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, session_id, candidate_id, parent_revision_id, author, instruction, model,
		       title, summary, tasks_json, risks_json, assumptions_json, created_at
		  FROM plan_revisions WHERE candidate_id = ? ORDER BY created_at DESC, id DESC`, candidateID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Revision
	for rows.Next() {
		var r Revision
		var tasks, risks, assumptions, created string
		if err := rows.Scan(&r.ID, &r.SessionID, &r.CandidateID, &r.ParentRevisionID,
			&r.Author, &r.Instruction, &r.Model, &r.Title, &r.Summary,
			&tasks, &risks, &assumptions, &created); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(tasks), &r.Tasks)
		_ = json.Unmarshal([]byte(risks), &r.Risks)
		_ = json.Unmarshal([]byte(assumptions), &r.Assumptions)
		r.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Revision loads one revision.
func (s *Store) Revision(ctx context.Context, id string) (Revision, error) {
	var r Revision
	var tasks, risks, assumptions, created string
	err := s.db.DB().QueryRowContext(ctx, `
		SELECT id, session_id, candidate_id, parent_revision_id, author, instruction, model,
		       title, summary, tasks_json, risks_json, assumptions_json, created_at
		  FROM plan_revisions WHERE id = ?`, id).
		Scan(&r.ID, &r.SessionID, &r.CandidateID, &r.ParentRevisionID,
			&r.Author, &r.Instruction, &r.Model, &r.Title, &r.Summary,
			&tasks, &risks, &assumptions, &created)
	if err != nil {
		return Revision{}, err
	}
	_ = json.Unmarshal([]byte(tasks), &r.Tasks)
	_ = json.Unmarshal([]byte(risks), &r.Risks)
	_ = json.Unmarshal([]byte(assumptions), &r.Assumptions)
	r.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return r, nil
}

// SetWorkingRevision applies a prior revision to the candidate without
// creating another history row.
func (s *Store) SetWorkingRevision(ctx context.Context, sessionID, candidateID string, r Revision) error {
	tasks, _ := json.Marshal(r.Tasks)
	risks, _ := json.Marshal(r.Risks)
	assumptions, _ := json.Marshal(r.Assumptions)
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE plan_candidates SET title = ?, summary = ?, tasks_json = ?, risks_json = ?, assumptions_json = ?, status = 'ready', error = ''
		 WHERE id = ? AND session_id = ?`,
		r.Title, r.Summary, string(tasks), string(risks), string(assumptions), candidateID, sessionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("planning: candidate %s is not in session %s", candidateID, sessionID)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE plan_sessions SET selected_revision_id = ? WHERE id = ?`, r.ID, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// AddMessage appends one plan-editor turn.
func (s *Store) AddMessage(ctx context.Context, sessionID, candidateID, role, content, proposed string) error {
	_, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO plan_edit_messages (id, session_id, candidate_id, role, content, proposed_revision_id)
		VALUES (?,?,?,?,?,?)`, ids.New(), sessionID, candidateID, role, content, proposed)
	return err
}

// Messages lists the plan-editor conversation oldest first.
func (s *Store) Messages(ctx context.Context, candidateID string) ([]EditMessage, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, session_id, candidate_id, role, content, proposed_revision_id, created_at
		  FROM plan_edit_messages WHERE candidate_id = ? ORDER BY created_at, id`, candidateID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []EditMessage
	for rows.Next() {
		var m EditMessage
		var created string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.CandidateID, &m.Role, &m.Content,
			&m.ProposedRevisionID, &created); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, m)
	}
	return out, rows.Err()
}
