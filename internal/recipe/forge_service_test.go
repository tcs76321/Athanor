package recipe

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeBuilder struct {
	calls  int
	plan   Plan
	result BuildResult
	err    error
}

func (f *fakeBuilder) Build(ctx context.Context, plan Plan) (BuildResult, error) {
	f.calls++
	f.plan = plan
	if f.err != nil {
		return BuildResult{}, f.err
	}
	return f.result, nil
}

func approvedBuild(t *testing.T, s *Store) Record {
	t.Helper()
	ctx := context.Background()
	rec, err := s.Propose(ctx, validManifest(), map[string]any{"sources": 1}, testReview())
	if err != nil {
		t.Fatal(err)
	}
	rec, err = s.ApproveBuild(ctx, rec.ID, rec.Version, Consent{
		Stage: StageBuild, Decision: DecisionApproved, Scope: ScopeGlobal,
		EvidenceHash: rec.EvidenceHash, ReviewHash: rec.ReviewHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestForgeBuildRecordsResult(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec := approvedBuild(t, s)
	b := &fakeBuilder{result: BuildResult{SBOM: `{"sbom":true}`, Digest: testDigest, Logs: "ok"}}
	forge := NewForge(s, b)
	got, err := forge.Build(ctx, rec.ID, rec.Version)
	if err != nil {
		t.Fatal(err)
	}
	if b.calls != 1 || !strings.Contains(b.plan.Containerfile, "pip install") {
		t.Fatalf("builder calls=%d plan=%s", b.calls, b.plan.Containerfile)
	}
	if got.Status != StatusBuilt || got.Digest != testDigest {
		t.Fatalf("record = %+v", got)
	}
}

func TestForgeFailsClosedWithoutBuilder(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec := approvedBuild(t, s)
	if _, err := NewForge(s, nil).Build(ctx, rec.ID, rec.Version); err == nil {
		t.Fatal("forge without a builder must fail")
	}
	got, _ := s.Get(ctx, rec.ID, rec.Version)
	if got.Status != StatusBuildApproved {
		t.Fatalf("status = %s", got.Status)
	}
}

func TestForgeBuilderFailureLeavesState(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec := approvedBuild(t, s)
	b := &fakeBuilder{err: errors.New("build failed")}
	if _, err := NewForge(s, b).Build(ctx, rec.ID, rec.Version); err == nil {
		t.Fatal("builder failure must surface")
	}
	got, _ := s.Get(ctx, rec.ID, rec.Version)
	if got.Status != StatusBuildApproved {
		t.Fatalf("status = %s", got.Status)
	}
}

func TestForgeRequiresBuildApproval(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	rec, err := s.Propose(ctx, validManifest(), map[string]any{"sources": 1}, testReview())
	if err != nil {
		t.Fatal(err)
	}
	b := &fakeBuilder{result: BuildResult{SBOM: "{}", Digest: testDigest}}
	if _, err := NewForge(s, b).Build(ctx, rec.ID, rec.Version); err == nil {
		t.Fatal("forge ran without build consent")
	}
	if b.calls != 0 {
		t.Fatalf("builder ran %d times without consent", b.calls)
	}
}
