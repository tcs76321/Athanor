package contract

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "contracts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := store.Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return NewStore(s)
}

func validContract() Contract {
	return Contract{
		Goal: "Build a small cited RSS brief",
		Workspace: Workspace{
			Mode: ModeNew, Path: "/home/me/athanor/repos/topic-radar",
			Language: "python", TestCommand: "pytest -q", LintCommand: "ruff check .",
		},
		Deliverables: []Deliverable{
			{Path: "src/topic_radar/", Kind: "code"},
			{Path: "tests/", Kind: "tests"},
			{Path: "README.md", Kind: "document"},
		},
		Environment: Environment{
			Toolchains: []string{"python3.12"},
			Packages:   []Package{{Name: "feedparser", Version: "6.0.11", Registry: "pypi"}},
		},
		Network: Network{Hosts: []Host{
			{Host: "hnrss.org", Methods: []string{"GET"}, Purpose: "feed"},
			{Host: "docs.python.org", Methods: []string{"GET"}, Purpose: "docs"},
		}},
		Commands:   []Command{{Argv: []string{"pytest", "-q"}}, {Argv: []string{"ruff", "check", "."}}},
		Actions:    []Action{{Type: "git_push", Approval: "required"}},
		Budget:     Budget{Tokens: 200000, Wall: "2h", MaxSteps: 40},
		Acceptance: []string{"pytest exits 0", "a recorded feed produces a cited brief"},
	}
}

func TestValidateRejectsUnsafeOrIncomplete(t *testing.T) {
	c := validContract()
	c.Goal = ""
	c.Workspace.Mode = "later"
	c.Workspace.Path = "relative"
	c.Workspace.TestCommand = ""
	c.Deliverables = append(c.Deliverables, Deliverable{Path: "../escape", Kind: "code"})
	c.Network.Hosts = append(c.Network.Hosts,
		Host{Host: "https://example.com/x", Methods: []string{"POST"}},
		Host{Host: "hnrss.org", Methods: []string{"GET"}})
	c.Environment.Packages[0].Registry = "random"
	c.Actions[0].Approval = "none"
	c.Acceptance = nil
	err := c.Validate()
	if err == nil {
		t.Fatal("want validation errors")
	}
	msg := err.Error()
	for _, want := range []string{"goal is required", "workspace.mode", "test_command", "escape", "bare hostname", "only GET", "duplicate host", "registry", "approval must be required", "acceptance"} {
		if !strings.Contains(msg, want) {
			t.Errorf("validation error %q missing %q", msg, want)
		}
	}
}

func TestHashIsStableAndContentBound(t *testing.T) {
	c := validContract()
	h1, err := c.ComputeHash()
	if err != nil {
		t.Fatal(err)
	}
	h2, err := c.ComputeHash()
	if err != nil || h1 != h2 {
		t.Fatalf("hash not stable: %q %q (%v)", h1, h2, err)
	}
	if !strings.HasPrefix(h1, "sha256:") {
		t.Fatalf("hash = %q", h1)
	}
	c.Goal = "Different goal"
	h3, _ := c.ComputeHash()
	if h3 == h1 {
		t.Fatal("hash did not change with content")
	}
}

func TestApprovalsBindToHash(t *testing.T) {
	c := validContract()
	hash, _ := c.ComputeHash()
	c.Hash = hash
	for _, scope := range c.RequiredScopes() {
		if err := c.Approve(scope, "ok", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.PendingScopes()) != 0 {
		t.Fatalf("pending = %v", c.PendingScopes())
	}
	// A content change invalidates every approval.
	c.Workspace.TestCommand = "python -m pytest"
	c.Hash, _ = c.ComputeHash()
	if !c.ApprovalRequired() || len(c.PendingScopes()) != len(c.RequiredScopes()) {
		t.Fatalf("changed contract should require all approvals again: %v", c.PendingScopes())
	}
	if err := c.Approve("not-a-scope", "", time.Now()); !errors.Is(err, ErrScopeNotPartOfContract) {
		t.Fatalf("unknown scope error = %v, want ErrScopeNotPartOfContract", err)
	}
}

func TestStoreLifecycleAndEvents(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	c := validContract()
	c.ProjectID = "p1"
	c.TaskID = "t1"
	got, err := s.Create(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.Hash == "" || got.Version != 1 {
		t.Fatalf("created = %+v", got)
	}
	remaining := got.PendingScopes()
	if len(remaining) != len(got.RequiredScopes()) {
		t.Fatalf("fresh contract has approvals: %v", remaining)
	}
	for _, scope := range remaining {
		if _, err := s.Approve(ctx, got.ID, scope, "reviewed"); err != nil {
			t.Fatalf("approve %s: %v", scope, err)
		}
	}
	loaded, err := s.Get(ctx, got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.PendingScopes()) != 0 {
		t.Fatalf("pending after approve = %v", loaded.PendingScopes())
	}
	latest, err := s.LatestForTask(ctx, "t1")
	if err != nil || latest.ID != got.ID {
		t.Fatalf("latest = %+v err=%v", latest, err)
	}
	list, err := s.List(ctx, "p1", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	evs, err := s.Events(ctx, got.ID)
	if err != nil || len(evs) < 2 {
		t.Fatalf("events = %+v err=%v", evs, err)
	}
	if _, err := s.Get(ctx, "ghost"); err != ErrNotFound {
		t.Fatalf("missing = %v want ErrNotFound", err)
	}
}

func TestStoreRejectsInvalidContract(t *testing.T) {
	s := testStore(t)
	c := validContract()
	c.Acceptance = nil
	if _, err := s.Create(context.Background(), c); err == nil {
		t.Fatal("invalid contract created")
	}
}
