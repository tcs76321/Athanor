package ui

import (
	"context"
	"log/slog"
)

// loadSystemState reads one UI-owned key from system_state. The bool is false
// when the key is absent; a real read error is logged so a corrupt database is
// not silently mistaken for "unset".
func (u *UI) loadSystemState(ctx context.Context, key string) (string, bool) {
	if u.deps.Store == nil {
		return "", false
	}
	raw, ok, err := u.deps.Store.GetSystemState(ctx, key)
	if err != nil {
		slog.Error("ui: reading system state", "key", key, "err", err)
	}
	return raw, ok
}

// saveSystemState upserts one UI-owned key. The caller decides whether a write
// failure is fatal (settings writes surface it; best-effort progress writes
// ignore it).
func (u *UI) saveSystemState(ctx context.Context, key, value string) error {
	if u.deps.Store == nil {
		return nil
	}
	return u.deps.Store.PutSystemState(ctx, key, value)
}
