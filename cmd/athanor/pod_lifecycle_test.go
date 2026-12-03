package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/project"
)

type fakePodManager struct {
	specs  []jobpod.Spec
	stops  []string
	getPod *jobpod.Pod
	getErr error
}

func (f *fakePodManager) Start(_ context.Context, spec jobpod.Spec) (*jobpod.Pod, error) {
	f.specs = append(f.specs, spec)
	return &jobpod.Pod{ID: spec.ID, State: jobpod.StateRunning}, nil
}
func (f *fakePodManager) Stop(_ context.Context, id string) error {
	f.stops = append(f.stops, id)
	return nil
}
func (f *fakePodManager) Get(_ string) (*jobpod.Pod, error) {
	if f.getPod != nil {
		return f.getPod, nil
	}
	if f.getErr != nil {
		return nil, f.getErr
	}
	return nil, jobpod.ErrNotFound
}

type fakeProjectGetter struct {
	project project.Project
	err     error
}

func (f fakeProjectGetter) Get(_ context.Context, _ string) (project.Project, error) {
	return f.project, f.err
}

type fakeTaskGetter struct {
	fakeProjectGetter
	task project.Task
}

func (f fakeTaskGetter) JobTask(_ context.Context, _ string) (project.Task, string, error) {
	return f.task, "", nil
}

type fakeSnapshotter struct {
	calls []string
	dest  string
	err   error
}

func (f *fakeSnapshotter) Snapshot(_ context.Context, repoPath, dest string) error {
	f.calls = append(f.calls, repoPath)
	f.dest = dest
	if f.err != nil {
		return f.err
	}
	return os.MkdirAll(dest, 0o700)
}

func testLifecycleConfig() *config.Config {
	cfg, _ := config.Default()
	cfg.JobPod.Image = "athanor-jobpod:latest"
	return cfg
}

func TestPodLifecycleStagesRepoAndCleansUp(t *testing.T) {
	state := t.TempDir()
	pods := &fakePodManager{}
	snap := &fakeSnapshotter{}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{RepositoryPath: "/tmp/repo"}},
		state, "/host/scratch", snap)

	if err := adapter.Ensure(context.Background(), "job-1", "proj-1"); err != nil {
		t.Fatal(err)
	}
	if len(snap.calls) != 1 || snap.calls[0] != "/tmp/repo" {
		t.Fatalf("snapshot calls = %v, want one for /tmp/repo", snap.calls)
	}
	wantDest := filepath.Join(state, "scratch", "job-1", "repo")
	if snap.dest != wantDest {
		t.Errorf("snapshot dest = %q, want %q", snap.dest, wantDest)
	}
	if len(pods.specs) != 1 || pods.specs[0].RepoDir != wantDest {
		t.Fatalf("pod spec = %+v, want RepoDir %q", pods.specs, wantDest)
	}
	wantMount := filepath.Join("/host/scratch", "job-1", "repo")
	if pods.specs[0].RepoMountDir != wantMount {
		t.Errorf("repo mount = %q, want host-visible %q", pods.specs[0].RepoMountDir, wantMount)
	}
	if err := adapter.Stop(context.Background(), "job-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(wantDest)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("scratch dir still present after Stop: %v", err)
	}
}

func TestPodLifecycleRestagesDeadPod(t *testing.T) {
	pods := &fakePodManager{getPod: &jobpod.Pod{ID: "job-dead", State: jobpod.StateFailed}}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{}}, t.TempDir(), "", &fakeSnapshotter{})
	if err := adapter.Ensure(context.Background(), "job-dead", "proj-1"); err != nil {
		t.Fatal(err)
	}
	if len(pods.stops) != 1 || pods.stops[0] != "job-dead" {
		t.Fatalf("dead pod was not stopped: %v", pods.stops)
	}
	if len(pods.specs) != 1 || pods.specs[0].ID != "job-dead" {
		t.Fatalf("dead pod was not re-staged: %+v", pods.specs)
	}
}

func TestPodLifecycleUsesPinnedRecipeImage(t *testing.T) {
	pods := &fakePodManager{}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{}}, t.TempDir(), "", &fakeSnapshotter{})
	adapter.SetRecipeImages(func(context.Context, string) (string, error) {
		return "ghcr.io/athanor/python-base@sha256:abc", nil
	})
	if err := adapter.Ensure(context.Background(), "job-recipe", "proj-1"); err != nil {
		t.Fatal(err)
	}
	if len(pods.specs) != 1 || pods.specs[0].Image != "ghcr.io/athanor/python-base@sha256:abc" {
		t.Fatalf("pod image = %+v", pods.specs)
	}
}

func TestPodLifecycleRecipeResolverFailureFailsEnsure(t *testing.T) {
	pods := &fakePodManager{}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{}}, t.TempDir(), "", &fakeSnapshotter{})
	adapter.SetRecipeImages(func(context.Context, string) (string, error) {
		return "", errors.New("ledger unavailable")
	})
	if err := adapter.Ensure(context.Background(), "job-recipe", "proj-1"); err == nil {
		t.Fatal("Ensure succeeded with an unreadable recipe pin")
	}
	if len(pods.specs) != 0 {
		t.Fatalf("a pod started despite the resolver failure: %+v", pods.specs)
	}
}

func TestPodLifecycleSnapshotFailureFailsEnsure(t *testing.T) {
	pods := &fakePodManager{}
	snap := &fakeSnapshotter{err: errors.New("archive failed")}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{RepositoryPath: "/tmp/repo"}}, t.TempDir(), "", snap)
	if err := adapter.Ensure(context.Background(), "job-fail", "proj-1"); err == nil {
		t.Fatal("Ensure succeeded without a repository snapshot")
	}
	if len(pods.specs) != 0 {
		t.Fatalf("a pod was started without the repository: %+v", pods.specs)
	}
}

func TestPodLifecycleNoRepoSkipsSnapshot(t *testing.T) {
	pods := &fakePodManager{}
	snap := &fakeSnapshotter{}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{}}, t.TempDir(), "", snap)

	if err := adapter.Ensure(context.Background(), "job-2", "proj-2"); err != nil {
		t.Fatal(err)
	}
	if len(snap.calls) != 0 {
		t.Errorf("snapshot calls = %v, want none for a project without a repository", snap.calls)
	}
	if len(pods.specs) != 1 || pods.specs[0].RepoDir != "" {
		t.Errorf("pod spec = %+v, want an empty RepoDir", pods.specs)
	}
}

func TestPodLifecycleAdaptsLimitsToTaskCapability(t *testing.T) {
	cfg := testLifecycleConfig()
	cfg.JobPod.MemoryMB = 8192
	cfg.JobPod.CPUs = 4
	cfg.JobPod.TmpfsMB = 4096
	cfg.JobPod.PidsLimit = 512
	pods := &fakePodManager{}
	adapter := newPodLifecycle(pods, cfg,
		fakeTaskGetter{
			fakeProjectGetter: fakeProjectGetter{project: project.Project{}},
			task:              project.Task{Capability: "document"},
		}, t.TempDir(), "", &fakeSnapshotter{})

	if err := adapter.Ensure(context.Background(), "job-4", "proj-4"); err != nil {
		t.Fatal(err)
	}
	if len(pods.specs) != 1 {
		t.Fatalf("pod specs = %d, want 1", len(pods.specs))
	}
	got := pods.specs[0].ResourceLimits
	want := jobpod.AdaptiveLimits(jobpod.Limits{
		MemoryMB: 8192, CPUs: 4, TmpfsMB: 4096, PidsLimit: 512,
	}, "document")
	if got != want {
		t.Errorf("pod limits = %+v, want adaptive document limits %+v", got, want)
	}
}

func TestPodLifecycleSnapshotFailureStillStartsPod(t *testing.T) {
	state := t.TempDir()
	pods := &fakePodManager{}
	snap := &fakeSnapshotter{err: errors.New("too big")}
	adapter := newPodLifecycle(pods, testLifecycleConfig(),
		fakeProjectGetter{project: project.Project{RepositoryPath: "/tmp/big"}},
		state, "", snap)

	if err := adapter.Ensure(context.Background(), "job-3", "proj-3"); err == nil {
		t.Fatal("Ensure succeeded without a repository snapshot")
	}
	if len(pods.specs) != 0 {
		t.Fatalf("pod spec = %+v, want no pod after a snapshot failure", pods.specs)
	}
	if _, err := os.Stat(filepath.Join(state, "scratch", "job-3")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("partial snapshot dir left behind: %v", err)
	}
}

func TestClearScratchRemovesOrphans(t *testing.T) {
	state := t.TempDir()
	orphan := filepath.Join(state, "scratch", "old-job", "repo", "file.py")
	if err := os.MkdirAll(filepath.Dir(orphan), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orphan, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ClearScratch(state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, "scratch", "old-job")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("orphan scratch job still present after ClearScratch: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(state, "scratch")); err == nil && len(entries) != 0 {
		t.Errorf("scratch root still has %d entries after ClearScratch", len(entries))
	}
	if err := ClearScratch(""); err != nil {
		t.Errorf("ClearScratch(empty) = %v, want nil", err)
	}
}
