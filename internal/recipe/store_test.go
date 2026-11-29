package recipe

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := store.Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return NewStore(s)
}

func testReview() Review {
	return Review{
		Verdict: VerdictRecommend, Confidence: 0.8,
		Citations: []string{"https://python.org/downloads/release/python-3127/"},
	}
}

func TestRecipeLifecycle(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec, err := s.Propose(ctx, validManifest(), map[string]any{"sources": 1}, testReview())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != StatusProposed || rec.EvidenceHash == "" || rec.ReviewHash == "" {
		t.Fatalf("proposal = %+v", rec)
	}
	if err := rec.Manifest.ValidateProposal(); err != nil {
		t.Fatal(err)
	}

	build := Consent{
		Stage: StageBuild, Decision: DecisionApproved, Scope: ScopeGlobal,
		EvidenceHash: rec.EvidenceHash, ReviewHash: rec.ReviewHash, Note: "reviewed",
	}
	if _, err := s.ApproveBuild(ctx, rec.ID, rec.Version, build); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.Get(ctx, rec.ID, rec.Version)
	if rec.Status != StatusBuildApproved {
		t.Fatalf("status = %s", rec.Status)
	}

	if _, err := s.RecordBuild(ctx, rec.ID, rec.Version, `{"sbom":true}`, testDigest); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.Get(ctx, rec.ID, rec.Version)
	if rec.Status != StatusBuilt || rec.Digest != testDigest {
		t.Fatalf("built = %+v", rec)
	}

	use := build
	use.Stage = StageUse
	if _, err := s.ApproveUse(ctx, rec.ID, rec.Version, use); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.Get(ctx, rec.ID, rec.Version)
	if rec.Status != StatusApproved {
		t.Fatalf("status = %s", rec.Status)
	}

	if _, err := s.Pin(ctx, "p1", rec.ID, rec.Version); err != nil {
		t.Fatal(err)
	}
	pin, ok, err := s.Pinned(ctx, "p1")
	if err != nil || !ok {
		t.Fatalf("pin = %+v ok=%v err=%v", pin, ok, err)
	}
	if pin.Reference() != rec.Manifest.Image+"@"+testDigest {
		t.Fatalf("reference = %q", pin.Reference())
	}
	if err := s.Unpin(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Pinned(ctx, "p1"); ok {
		t.Fatal("pin should be gone")
	}

	cs, err := s.Consents(ctx, rec.ID, rec.Version)
	if err != nil || len(cs) != 2 {
		t.Fatalf("consents = %+v err=%v", cs, err)
	}
	evs, err := s.Events(ctx, rec.ID, rec.Version)
	if err != nil || len(evs) < 4 {
		t.Fatalf("events = %+v err=%v", evs, err)
	}
	if _, err := s.Revoke(ctx, rec.ID, rec.Version, "test"); err != nil {
		t.Fatal(err)
	}
	rec, _ = s.Get(ctx, rec.ID, rec.Version)
	if rec.Status != StatusRevoked {
		t.Fatalf("status after revoke = %s", rec.Status)
	}
}

func TestApproveBuildRejectsWrongEvidenceHash(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec, err := s.Propose(ctx, validManifest(), map[string]any{"sources": 1}, testReview())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ApproveBuild(ctx, rec.ID, rec.Version, Consent{
		Stage: StageBuild, Decision: DecisionApproved, Scope: ScopeGlobal,
		EvidenceHash: "wrong", ReviewHash: rec.ReviewHash,
	})
	if err == nil {
		t.Fatal("wrong evidence hash must fail")
	}
}

func TestUseRequiresBuildAndManifest(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec, err := s.Propose(ctx, validManifest(), map[string]any{"sources": 1}, testReview())
	if err != nil {
		t.Fatal(err)
	}
	use := Consent{
		Stage: StageUse, Decision: DecisionApproved, Scope: ScopeGlobal,
		EvidenceHash: rec.EvidenceHash, ReviewHash: rec.ReviewHash,
	}
	if _, err := s.ApproveUse(ctx, rec.ID, rec.Version, use); err == nil {
		t.Fatal("use without a build must fail")
	}
}

func TestRejectClosesAVersion(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec, err := s.Propose(ctx, validManifest(), map[string]any{"sources": 1}, testReview())
	if err != nil {
		t.Fatal(err)
	}
	rec, err = s.Reject(ctx, rec.ID, rec.Version, Consent{
		Stage: StageBuild, Decision: DecisionRejected, Scope: ScopeGlobal, Note: "no",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != StatusRejected {
		t.Fatalf("status = %s", rec.Status)
	}
}

func TestProposeRejectsUnofficialSource(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	m := validManifest()
	m.Sources[0].URL = "https://evil.example.com/python"
	_, err := s.Propose(ctx, m, nil, testReview())
	if err == nil {
		t.Fatal("unofficial source must be rejected")
	}
}
