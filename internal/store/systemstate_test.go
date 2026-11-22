package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tcs76321/athanor/migrations"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSystemStateRoundTrip(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if _, ok, err := s.GetSystemState(ctx, "missing"); err != nil || ok {
		t.Fatalf("missing key = ok %v, err %v; want false, nil", ok, err)
	}
	if err := s.PutSystemState(ctx, "k", "one"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := s.GetSystemState(ctx, "k"); err != nil || !ok || v != "one" {
		t.Fatalf("Get = %q, %v, %v; want one, true, nil", v, ok, err)
	}
	if err := s.PutSystemState(ctx, "k", "two"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := s.GetSystemState(ctx, "k"); v != "two" {
		t.Fatalf("upsert = %q, want two", v)
	}
	if err := s.DeleteSystemState(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetSystemState(ctx, "k"); err != nil || ok {
		t.Fatalf("deleted key = ok %v, err %v; want false, nil", ok, err)
	}
}

func TestPing(t *testing.T) {
	s := openTestStore(t)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	var nilStore *Store
	if err := nilStore.Ping(context.Background()); err == nil {
		t.Fatal("nil store Ping succeeded")
	}
}
