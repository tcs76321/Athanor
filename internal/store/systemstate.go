package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GetSystemState reads one operator/server-owned key. The bool is false when
// the key is absent. A real read error is returned so a corrupt database is
// not silently mistaken for "unset".
func (s *Store) GetSystemState(ctx context.Context, key string) (string, bool, error) {
	if s == nil {
		return "", false, nil
	}
	var raw string
	err := s.ReadDB().QueryRowContext(ctx,
		`SELECT value FROM system_state WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading system state %q: %w", key, err)
	}
	return raw, true, nil
}

// PutSystemState upserts one key. Callers decide whether a write failure is
// fatal; state that must survive a restart should surface it.
func (s *Store) PutSystemState(ctx context.Context, key, value string) error {
	if s == nil {
		return nil
	}
	_, err := s.DB().ExecContext(ctx,
		`INSERT INTO system_state (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("writing system state %q: %w", key, err)
	}
	return nil
}

// DeleteSystemState removes one key. A missing key is a no-op.
func (s *Store) DeleteSystemState(ctx context.Context, key string) error {
	if s == nil {
		return nil
	}
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM system_state WHERE key = ?`, key); err != nil {
		return fmt.Errorf("deleting system state %q: %w", key, err)
	}
	return nil
}

// Ping checks that the read pool can answer a trivial query.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil {
		return errors.New("store is not configured")
	}
	var one int
	if err := s.ReadDB().QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		return fmt.Errorf("pinging store: %w", err)
	}
	return nil
}
