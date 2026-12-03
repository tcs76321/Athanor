package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/contract"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

type fakeSetupPods struct {
	spec  jobpod.Spec
	exec  jobpod.ExecSpec
	res   jobpod.ExecResult
	start int
	stops int
}

func (f *fakeSetupPods) Start(_ context.Context, spec jobpod.Spec) (*jobpod.Pod, error) {
	f.start++
	f.spec = spec
	return &jobpod.Pod{ID: spec.ID, State: jobpod.StateRunning}, nil
}
func (f *fakeSetupPods) Exec(_ context.Context, _ string, spec jobpod.ExecSpec) (jobpod.ExecResult, error) {
	f.exec = spec
	return f.res, nil
}
func (f *fakeSetupPods) Stop(_ context.Context, _ string) error {
	f.stops++
	return nil
}

func setupFixture(t *testing.T, approved bool) (*setupService, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := store.Migrate(st.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "requirements.txt"), []byte("requests==2.32.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projects := project.NewRepo(st)
	p, _, err := projects.Create(context.Background(), "env", project.CapabilityCode,
		"Build a small service with dependencies.", repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := config.Default()
	cfg.JobPod.Image = "athanor-jobpod:latest"
	state := t.TempDir()
	scratch := t.TempDir()
	contracts := contract.NewStore(st)
	c, err := contracts.Create(context.Background(), contract.Contract{
		ProjectID: p.ID, Goal: "Build a small service with dependencies.",
		Workspace: contract.Workspace{
			Mode: contract.ModeExisting, Path: repo,
			Language: "python", TestCommand: "pytest -q",
		},
		Deliverables: []contract.Deliverable{{Path: "src/", Kind: "code"}},
		Commands:     []contract.Command{{Argv: []string{"pytest", "-q"}}},
		Acceptance:   []string{"pytest exits 0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if approved {
		for _, scope := range c.RequiredScopes() {
			if _, err := contracts.Approve(context.Background(), c.ID, scope, "reviewed"); err != nil {
				t.Fatal(err)
			}
		}
	}
	return newSetupService(&fakeSetupPods{}, cfg, projects, contracts, state, scratch, "/host/package.sock"), p.ID
}

func TestSetupServiceInstallsThroughProxy(t *testing.T) {
	svc, projectID := setupFixture(t, true)
	fake := svc.pods.(*fakeSetupPods)
	spec, err := svc.Setup(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	if !spec.NeedsSetup() || fake.start != 1 || fake.stops != 1 {
		t.Fatalf("spec=%+v start=%d stops=%d", spec, fake.start, fake.stops)
	}
	if fake.spec.ProxyMountDir != "/host/package.sock" || fake.spec.EnvReadOnly {
		t.Fatalf("setup spec = %+v", fake.spec)
	}
	if _, err := os.Stat(fake.spec.EnvDir); err != nil {
		t.Fatalf("env dir missing: %v", err)
	}
	cmd := strings.Join(fake.exec.Command, " ")
	if !strings.Contains(cmd, "socat") || !strings.Contains(cmd, "pip install") {
		t.Fatalf("exec command = %q", cmd)
	}
	if len(fake.exec.Env) == 0 {
		t.Fatal("setup exec has no environment")
	}
}

func TestSetupServiceRefusesUnapprovedContract(t *testing.T) {
	svc, projectID := setupFixture(t, false)
	fake := svc.pods.(*fakeSetupPods)
	if _, err := svc.Setup(context.Background(), projectID); err == nil {
		t.Fatal("unapproved contract installed dependencies")
	}
	if fake.start != 0 {
		t.Fatalf("setup pod started without approval: %+v", fake.spec)
	}
}

func TestSetupServiceRemovesFailedEnvironment(t *testing.T) {
	svc, projectID := setupFixture(t, true)
	fake := svc.pods.(*fakeSetupPods)
	fake.res = jobpod.ExecResult{ExitCode: 1, Stderr: "no index"}
	if _, err := svc.Setup(context.Background(), projectID); err == nil {
		t.Fatal("failed setup reported success")
	}
	if _, err := os.Stat(fake.spec.EnvDir); !os.IsNotExist(err) {
		t.Fatalf("failed env survived: %v", err)
	}
}
