package contract

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/store"
)

// ErrNotFound reports a missing contract.
var ErrNotFound = errors.New("contract: not found")

// Event is one append-only contract audit entry.
type Event struct {
	ID         int64
	ContractID string
	Event      string
	DataJSON   string
	CreatedAt  time.Time
}

// Store persists contracts and their approval audit trail.
type Store struct{ db *store.Store }

// NewStore returns a contract store over s.
func NewStore(s *store.Store) *Store { return &Store{db: s} }

// Create validates and persists a new contract version. The content hash is
// recomputed from the canonical body; any caller-supplied hash is ignored.
func (s *Store) Create(ctx context.Context, c Contract) (Contract, error) {
	if s == nil || s.db == nil {
		return Contract{}, errors.New("contract: nil store")
	}
	if err := c.Validate(); err != nil {
		return Contract{}, err
	}
	if strings.TrimSpace(c.ID) == "" {
		c.ID = ids.New()
	}
	if c.Version <= 0 {
		c.Version = 1
	}
	hash, err := c.ComputeHash()
	if err != nil {
		return Contract{}, err
	}
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	c.Hash = hash

	raw, err := json.Marshal(c)
	if err != nil {
		return Contract{}, fmt.Errorf("contract: marshal: %w", err)
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Contract{}, fmt.Errorf("contract: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO task_contracts (id, project_id, task_id, version, hash, body_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ProjectID, c.TaskID, c.Version, c.Hash, string(raw),
		c.CreatedAt.UTC().Format(time.RFC3339Nano), c.UpdatedAt.UTC().Format(time.RFC3339Nano),
	); err != nil {
		return Contract{}, fmt.Errorf("contract: insert: %w", err)
	}
	if err := appendEventTx(ctx, tx, c.ID, "created", map[string]any{
		"hash": c.Hash, "version": c.Version, "project": c.ProjectID, "task": c.TaskID,
	}); err != nil {
		return Contract{}, err
	}
	if err := tx.Commit(); err != nil {
		return Contract{}, fmt.Errorf("contract: commit: %w", err)
	}
	return c, nil
}

// Get loads one contract.
func (s *Store) Get(ctx context.Context, id string) (Contract, error) {
	if s == nil || s.db == nil {
		return Contract{}, errors.New("contract: nil store")
	}
	var raw string
	err := s.db.ReadDB().QueryRowContext(ctx,
		`SELECT body_json FROM task_contracts WHERE id = ?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Contract{}, ErrNotFound
	}
	if err != nil {
		return Contract{}, fmt.Errorf("contract: get: %w", err)
	}
	var c Contract
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return Contract{}, fmt.Errorf("contract: decode %s: %w", id, err)
	}
	return c, nil
}

// LatestForTask returns the newest contract attached to a task.
func (s *Store) LatestForTask(ctx context.Context, taskID string) (Contract, error) {
	return s.latest(ctx, "task_id", taskID)
}

// LatestForProject returns the newest contract attached to a project.
func (s *Store) LatestForProject(ctx context.Context, projectID string) (Contract, error) {
	return s.latest(ctx, "project_id", projectID)
}

func (s *Store) latest(ctx context.Context, column, value string) (Contract, error) {
	if s == nil || s.db == nil {
		return Contract{}, errors.New("contract: nil store")
	}
	if strings.TrimSpace(value) == "" {
		return Contract{}, ErrNotFound
	}
	var raw string
	err := s.db.ReadDB().QueryRowContext(ctx,
		`SELECT body_json FROM task_contracts WHERE `+column+` = ? ORDER BY created_at DESC, version DESC LIMIT 1`,
		value).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Contract{}, ErrNotFound
	}
	if err != nil {
		return Contract{}, fmt.Errorf("contract: latest: %w", err)
	}
	var c Contract
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return Contract{}, fmt.Errorf("contract: decode: %w", err)
	}
	return c, nil
}

// List returns contracts for a project, newest first. An empty project lists
// all contracts. limit is capped at 500.
func (s *Store) List(ctx context.Context, projectID string, limit int) ([]Contract, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("contract: nil store")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	query := `SELECT body_json FROM task_contracts`
	args := []any{}
	if strings.TrimSpace(projectID) != "" {
		query += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	query += ` ORDER BY created_at DESC, version DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.ReadDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("contract: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Contract
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("contract: scan: %w", err)
		}
		var c Contract
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, fmt.Errorf("contract: decode: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("contract: rows: %w", err)
	}
	return out, nil
}

// Approve records one human approval. A rejected or pending state may be
// replaced; the caller supplies the human's note.
func (s *Store) Approve(ctx context.Context, id, scope, note string) (Contract, error) {
	return s.decide(ctx, id, scope, note, true)
}

// Reject records one human rejection.
func (s *Store) Reject(ctx context.Context, id, scope, note string) (Contract, error) {
	return s.decide(ctx, id, scope, note, false)
}

func (s *Store) decide(ctx context.Context, id, scope, note string, approve bool) (Contract, error) {
	if s == nil || s.db == nil {
		return Contract{}, errors.New("contract: nil store")
	}
	c, err := s.Get(ctx, id)
	if err != nil {
		return Contract{}, err
	}
	at := time.Now().UTC()
	if approve {
		err = c.Approve(scope, note, at)
	} else {
		err = c.Reject(scope, note, at)
	}
	if err != nil {
		return Contract{}, err
	}
	c.UpdatedAt = at
	raw, err := json.Marshal(c)
	if err != nil {
		return Contract{}, fmt.Errorf("contract: marshal: %w", err)
	}
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return Contract{}, fmt.Errorf("contract: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE task_contracts SET body_json = ?, updated_at = ? WHERE id = ?`,
		string(raw), at.Format(time.RFC3339Nano), id)
	if err != nil {
		return Contract{}, fmt.Errorf("contract: update: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Contract{}, ErrNotFound
	}
	event := "approved"
	if !approve {
		event = "rejected"
	}
	if err := appendEventTx(ctx, tx, id, event, map[string]any{
		"scope": scope, "note": note, "hash": c.Hash,
	}); err != nil {
		return Contract{}, err
	}
	if err := tx.Commit(); err != nil {
		return Contract{}, fmt.Errorf("contract: commit: %w", err)
	}
	return c, nil
}

// Events returns the audit trail for one contract.
func (s *Store) Events(ctx context.Context, id string) ([]Event, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("contract: nil store")
	}
	rows, err := s.db.ReadDB().QueryContext(ctx,
		`SELECT id, contract_id, event, data_json, created_at
		   FROM task_contract_events WHERE contract_id = ? ORDER BY id ASC`, id)
	if err != nil {
		return nil, fmt.Errorf("contract: events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var e Event
		var created string
		if err := rows.Scan(&e.ID, &e.ContractID, &e.Event, &e.DataJSON, &created); err != nil {
			return nil, fmt.Errorf("contract: event scan: %w", err)
		}
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("contract: event rows: %w", err)
	}
	return out, nil
}

func appendEventTx(ctx context.Context, tx *sql.Tx, id, event string, data map[string]any) error {
	raw := []byte("{}")
	if len(data) > 0 {
		var err error
		raw, err = json.Marshal(data)
		if err != nil {
			return fmt.Errorf("contract: event data: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO task_contract_events (contract_id, event, data_json) VALUES (?, ?, ?)`,
		id, event, string(raw)); err != nil {
		return fmt.Errorf("contract: append event: %w", err)
	}
	return nil
}
