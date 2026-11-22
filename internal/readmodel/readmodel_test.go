package readmodel

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func openModel(t *testing.T) (*Model, *store.Store) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := store.Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return New(s), s
}

func TestNilModelIsEmpty(t *testing.T) {
	m := New(nil)
	if n, err := m.ProjectCount(context.Background()); err != nil || n != 0 {
		t.Fatalf("nil ProjectCount = %d, %v", n, err)
	}
	if hits, err := m.Search(context.Background(), "x", 10); err != nil || len(hits) != 0 {
		t.Fatalf("nil Search = %v, %v", hits, err)
	}
	if _, err := m.GetChunk(context.Background(), "missing"); err == nil {
		t.Fatal("nil GetChunk succeeded")
	}
}

func TestProjectCountAndSearch(t *testing.T) {
	m, s := openModel(t)
	ctx := context.Background()
	if n, err := m.ProjectCount(ctx); err != nil || n != 0 {
		t.Fatalf("empty count = %d, %v", n, err)
	}
	repo := project.NewRepo(s)
	p, _, err := repo.Create(ctx, "needle-project", project.CapabilityText,
		"Write a short essay about local-first software.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := m.ProjectCount(ctx); err != nil || n != 1 {
		t.Fatalf("count = %d, %v", n, err)
	}
	hits, err := m.Search(ctx, "needle", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range hits {
		if h.Kind == "Project" && h.ID == p.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("search hits = %+v, want project %s", hits, p.ID)
	}
	runs, err := m.ListRuns(ctx, "", "", 10)
	if err != nil || len(runs) != 0 {
		t.Fatalf("empty runs = %v, %v", runs, err)
	}
}
