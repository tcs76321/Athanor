// Package readmodel owns the UI's typed read path. The UI renders state; this
// package speaks SQL. Every method drains and closes its row set before
// returning, because the store has one writer connection (ADR-0027) and a
// caller may issue follow-up reads immediately.
//
// Domain-owned data (projects, artifacts, events, HITL, alarms) stays in its
// repository. This package is for composite views that join several tables or
// expose operator-facing inspection data.
package readmodel

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/tcs76321/athanor/internal/store"
)

// Model is the read-model facade over the store's read pool.
type Model struct {
	store *store.Store
}

// New builds a read model. A nil store keeps every method empty rather than
// panicking; UI tests construct partial dependencies.
func New(s *store.Store) *Model { return &Model{store: s} }

func (m *Model) db() *sql.DB {
	if m == nil || m.store == nil {
		return nil
	}
	return m.store.ReadDB()
}

// ErrNotFound is returned when one requested row does not exist.
var ErrNotFound = errors.New("readmodel: not found")

// queryRows is the internal typed scan helper. It drains and closes the rows
// and propagates the first scan or iteration error.
func queryRows[T any](ctx context.Context, db *sql.DB, query string, scan func(*sql.Rows) (T, error), args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning row: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating rows: %w", err)
	}
	return out, nil
}
