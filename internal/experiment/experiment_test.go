package experiment

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "experiments.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRecordListAndSummarize(t *testing.T) {
	st := testStore(t)
	repo := NewRepo(st)
	ctx := context.Background()
	if _, err := repo.Record(ctx, Run{
		Kind: KindShadow, Arm: "single", Model: "m1", Tokens: 100, WallMS: 1000,
		Score: 0.8, Accepted: true, Result: "accepted_new",
		Details: map[string]any{"subject": "j1"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Record(ctx, Run{
		Kind: KindShadow, Arm: "full", Model: "m1", Tokens: 300, WallMS: 2000,
		Score: 0.5, Accepted: false, Result: "previous",
	}); err != nil {
		t.Fatal(err)
	}
	runs, err := repo.List(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].Kind != KindShadow {
		t.Fatalf("runs = %+v", runs)
	}
	var detailed *Run
	for i := range runs {
		if runs[i].Details["subject"] == "j1" {
			detailed = &runs[i]
			break
		}
	}
	if detailed == nil {
		t.Fatalf("details did not round-trip: %+v", runs)
	}
	arms := Summarize(runs)
	if len(arms) != 2 || arms[0].Arm != "full" || arms[1].Arm != "single" {
		t.Fatalf("arms = %+v", arms)
	}
	if arms[1].Runs != 1 || arms[1].Accepted != 1 || arms[1].Tokens != 100 {
		t.Fatalf("single = %+v", arms[1])
	}
	if !closeTo(arms[1].AcceptRate, 1) || !closeTo(arms[1].TokensPerAccepted, 100) {
		t.Fatalf("single ratios = %+v", arms[1])
	}
	if !closeTo(arms[1].ScorePer1MTokens, 0.8/100*1_000_000) {
		t.Fatalf("single score ratio = %+v", arms[1])
	}
	if arms[0].Accepted != 0 || arms[0].TokensPerAccepted != 0 {
		t.Fatalf("full = %+v", arms[0])
	}
}

func TestRecordValidation(t *testing.T) {
	repo := NewRepo(testStore(t))
	ctx := context.Background()
	if _, err := repo.Record(ctx, Run{Kind: "nope", Arm: "single"}); err == nil {
		t.Fatal("invalid kind accepted")
	}
	if _, err := repo.Record(ctx, Run{Kind: KindProbe}); err == nil {
		t.Fatal("empty arm accepted")
	}
	if _, err := repo.Record(ctx, Run{Kind: KindProbe, Arm: "single", Tokens: -1}); err == nil {
		t.Fatal("negative tokens accepted")
	}
}

func TestSummarizeEmptyIsQuiet(t *testing.T) {
	if got := Summarize(nil); len(got) != 0 {
		t.Fatalf("summary = %+v, want empty", got)
	}
}

func closeTo(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
