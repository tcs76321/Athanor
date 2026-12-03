package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/engine"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/operator"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
)

// repoSnapshotter stages a project repository for a Job Pod (ADR-0082).
// The production implementation is gitClient.Snapshot in git_client.go.
type repoSnapshotter interface {
	Snapshot(ctx context.Context, repoPath, dest string) error
}

// snapshotIdentifier is the optional identity half of a snapshot. The
// production gitClient returns HEAD and tree hashes; a fake snapshotter may
// omit it and the adapter simply records no identity.
type snapshotIdentifier interface {
	SnapshotIdentity(ctx context.Context, repoPath string) (string, error)
}

// podLogger is the optional container-log half of the manager. It is
// type-asserted so a test fake without Logs still satisfies podManager.
type podLogger interface {
	Logs(ctx context.Context, jobID string, tail int) (string, error)
}

// projectGetter is the narrow project lookup the lifecycle adapter needs.
type projectGetter interface {
	Get(ctx context.Context, id string) (project.Project, error)
}

// jobTaskGetter is an optional extension: when the repository exposes it, the
// pod's limits are scaled to the task's primary capability instead of using the
// configured ceiling for every job.
type jobTaskGetter interface {
	JobTask(ctx context.Context, jobID string) (project.Task, string, error)
}

// podManager is the slice of jobpod.Manager the lifecycle adapter needs.
type podManager interface {
	Start(ctx context.Context, spec jobpod.Spec) (*jobpod.Pod, error)
	Stop(ctx context.Context, id string) error
	Get(id string) (*jobpod.Pod, error)
}

// podLifecycleAdapter is the M2-T4b.5 engine.PodLifecycle over
// jobpod.Manager (ADR-0024 §2). The pod is a long-lived idle container
// (`sleep infinity`) that tool calls are exec'd into: the engine starts
// it before the `code` archetype's pod sub-steps and stops it at
// terminal state. It is the mirror of podExecutorAdapter — one starts,
// the other execs; both ride the same manager.
type podLifecycleAdapter struct {
	pods           podManager
	cfg            *config.Config
	projects       projectGetter
	stateDir       string
	scratchHostDir string
	snap           repoSnapshotter
	// events records pod lifecycle/log/snapshot evidence. nil is valid.
	events *store.Store
	mu     sync.Mutex
	// started is the in-memory start time used for the stop duration. It is
	// best-effort; a daemon restart loses it and records duration 0.
	started map[string]time.Time
	// mode is optional; Lite halves the pod's CPU ceiling so user-started work
	// cannot saturate the machine.
	mode func() operator.Mode
	// recipeImages resolves a project's approved recipe pin to a
	// digest-pinned image reference. Empty falls back to cfg.JobPod.Image.
	recipeImages func(ctx context.Context, projectID string) (string, error)
}

// SetModeProvider wires the household mode into pod sizing.
func (a *podLifecycleAdapter) SetModeProvider(fn func() operator.Mode) { a.mode = fn }

// SetRecipeImages wires the ADR-0157 project recipe pin into pod image
// selection. A project with no pin keeps cfg.JobPod.Image.
func (a *podLifecycleAdapter) SetRecipeImages(fn func(ctx context.Context, projectID string) (string, error)) {
	a.recipeImages = fn
}

// SetEvents wires the podman-category evidence sink. nil keeps the adapter
// silent (tests and a host-only deployment).
func (a *podLifecycleAdapter) SetEvents(st *store.Store) { a.events = st }

var _ engine.PodLifecycle = (*podLifecycleAdapter)(nil)

func newPodLifecycle(pods podManager, cfg *config.Config, projects projectGetter, stateDir, scratchHostDir string, snap repoSnapshotter) *podLifecycleAdapter {
	return &podLifecycleAdapter{
		pods: pods, cfg: cfg, projects: projects, stateDir: stateDir,
		scratchHostDir: scratchHostDir, snap: snap, started: map[string]time.Time{},
	}
}

func (a *podLifecycleAdapter) audit(ctx context.Context, jobID, event string, data map[string]any) {
	if a.events == nil {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	data["event"] = event
	if _, err := a.events.AppendEvent(ctx, store.Event{
		Category: "podman", JobID: jobID, Data: data,
	}); err != nil {
		slog.Warn("pod lifecycle: audit", "job", jobID, "event", event, "err", err)
	}
}

func (a *podLifecycleAdapter) markStarted(jobID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.started == nil {
		a.started = map[string]time.Time{}
	}
	a.started[jobID] = time.Now()
}

func (a *podLifecycleAdapter) takeStarted(jobID string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	start, ok := a.started[jobID]
	if ok {
		delete(a.started, jobID)
		return time.Since(start)
	}
	return 0
}

// Ensure starts the job's pod unless one already exists. If the project has a
// repository, it stages a read-only snapshot under <state>/scratch/<job>/repo
// and mounts it at /workspace/repo (ADR-0082). A snapshot failure is logged
// and the pod starts without the mount: the job can still run against a
// self-contained candidate, and the reason is visible in the log.
func (a *podLifecycleAdapter) Ensure(ctx context.Context, jobID, projectID string) error {
	if pod, err := a.pods.Get(jobID); err == nil {
		// A pending or running entry is live. A stopped/failed entry is a
		// dead container: remove it and re-stage below rather than handing a
		// stale in-memory state to the next exec.
		if pod.State == jobpod.StatePending || pod.State == jobpod.StateRunning {
			return nil
		}
		if serr := a.pods.Stop(ctx, jobID); serr != nil && !errors.Is(serr, jobpod.ErrNotFound) {
			return fmt.Errorf("removing dead pod %s: %w", jobID, serr)
		}
	} else if !errors.Is(err, jobpod.ErrNotFound) {
		return err
	}
	image := a.cfg.JobPod.Image
	if a.recipeImages != nil {
		pinned, rerr := a.recipeImages(ctx, projectID)
		if rerr != nil {
			return fmt.Errorf("resolving project recipe image: %w", rerr)
		}
		if pinned != "" {
			image = pinned
		}
	}
	if image == "" {
		return errors.New("job_pod.image is empty and the project has no pinned recipe; cannot start a Job Pod")
	}
	repoDir, repoMountDir, err := a.stageRepo(ctx, jobID, projectID)
	if err != nil {
		return err
	}
	limits := jobpod.Limits{
		PidsLimit: a.cfg.JobPod.PidsLimit,
		MemoryMB:  a.cfg.JobPod.MemoryMB,
		CPUs:      a.cfg.JobPod.CPUs,
		TmpfsMB:   a.cfg.JobPod.TmpfsMB,
	}
	if jt, ok := a.projects.(jobTaskGetter); ok {
		if task, _, err := jt.JobTask(ctx, jobID); err == nil {
			limits = jobpod.AdaptiveLimits(limits, task.Capability)
		} else {
			slog.Debug("pod lifecycle: task capability unavailable; using the ceiling", "job", jobID, "err", err)
		}
	}
	if a.mode != nil && a.mode() == operator.ModeLite {
		if limits.CPUs <= 0 {
			limits.CPUs = 0.5
		} else if limits.CPUs > 0.5 {
			limits.CPUs = limits.CPUs / 2
		}
	}
	envDir, envMountDir := a.environmentMount(projectID)
	_, err = a.pods.Start(ctx, jobpod.Spec{
		ID:             jobID,
		Image:          image,
		Command:        []string{"sleep", "infinity"},
		RepoDir:        repoDir,
		RepoMountDir:   repoMountDir,
		EnvDir:         envDir,
		EnvMountDir:    envMountDir,
		EnvReadOnly:    true,
		ResourceLimits: limits,
	})
	if err != nil && !errors.Is(err, jobpod.ErrAlreadyExists) {
		return err
	}
	a.markStarted(jobID)
	a.audit(ctx, jobID, "pod_started", map[string]any{
		"image": image, "repo": repoDir != "",
		"pids": limits.PidsLimit, "memory_mb": limits.MemoryMB,
		"cpus": limits.CPUs, "tmpfs_mb": limits.TmpfsMB,
	})
	return nil
}

// stageRepo creates the per-job snapshot. It returns the container-visible
// snapshot path and, in Core Pod mode, the host-visible bind source the Podman
// machine can see. A repository-backed job whose snapshot cannot be staged
// fails loudly: running its tests against a tree without the repository would
// be a false verification, not a degraded success.
// environmentMount returns the prepared environment directory and its
// machine-visible source. An unset/absent environment is not an error; the
// pod simply runs with the base image.
func (a *podLifecycleAdapter) environmentMount(projectID string) (string, string) {
	core := filepath.Join(a.stateDir, "scratch", "env", projectID)
	info, err := os.Stat(core)
	if err != nil || !info.IsDir() {
		return "", ""
	}
	host := core
	if a.scratchHostDir != "" {
		host = filepath.Join(a.scratchHostDir, "env", projectID)
	}
	return core, host
}

func (a *podLifecycleAdapter) stageRepo(ctx context.Context, jobID, projectID string) (string, string, error) {
	if a.projects == nil || a.stateDir == "" {
		return "", "", fmt.Errorf("%w: project lookup or state directory is unavailable", engine.ErrRepositorySnapshot)
	}
	p, err := a.projects.Get(ctx, projectID)
	if err != nil {
		return "", "", fmt.Errorf("%w: loading project %s: %v", engine.ErrRepositorySnapshot, projectID, err)
	}
	if p.RepositoryPath == "" {
		return "", "", nil
	}
	if a.snap == nil {
		return "", "", fmt.Errorf("%w: snapshotter is not configured", engine.ErrRepositorySnapshot)
	}
	dest := filepath.Join(a.stateDir, "scratch", jobID, "repo")
	if err := a.snap.Snapshot(ctx, p.RepositoryPath, dest); err != nil {
		_ = os.RemoveAll(dest)
		return "", "", fmt.Errorf("%w: staging repository snapshot for %s: %v", engine.ErrRepositorySnapshot, jobID, err)
	}
	if si, ok := a.snap.(snapshotIdentifier); ok {
		if identity, ierr := si.SnapshotIdentity(ctx, p.RepositoryPath); ierr == nil && identity != "" {
			a.audit(ctx, jobID, "pod_snapshot", map[string]any{
				"project": p.ID, "identity": identity,
			})
		} else if ierr != nil {
			slog.Warn("pod lifecycle: snapshot identity", "job", jobID, "err", ierr)
		}
	}
	mount := ""
	if a.scratchHostDir != "" {
		mount = filepath.Join(a.scratchHostDir, jobID, "repo")
	}
	return dest, mount, nil
}

// Stop tears the pod down and removes the job's snapshot. Idempotent: an
// unknown job is a no-op. The scratch removal is best-effort; a boot sweep is
// the backstop.
func (a *podLifecycleAdapter) Stop(ctx context.Context, jobID string) error {
	started := a.takeStarted(jobID)
	_, hasPod := a.pods.Get(jobID)
	live := hasPod == nil || started > 0
	if live {
		if ex, ok := a.pods.(podExecer); ok {
			res, xerr := ex.Exec(ctx, jobID, jobpod.ExecSpec{Command: []string{
				"sh", "-c", "cd " + podWork + " 2>/dev/null && find . -type f -printf '%P\\t%s\\n' | sort | head -500",
			}})
			if xerr == nil && res.ExitCode == 0 {
				manifest := res.Stdout
				if len(manifest) > 16<<10 {
					manifest = manifest[:16<<10]
				}
				a.audit(ctx, jobID, "pod_workspace_manifest", map[string]any{
					"bytes": len(manifest), "manifest": manifest,
				})
			}
		}
		if lg, ok := a.pods.(podLogger); ok {
			if tail, lerr := lg.Logs(ctx, jobID, 200); lerr == nil && tail != "" {
				if len(tail) > 16<<10 {
					tail = tail[len(tail)-16<<10:]
				}
				a.audit(ctx, jobID, "pod_log_tail", map[string]any{
					"bytes": len(tail), "tail": tail,
				})
			}
		}
	}
	err := a.pods.Stop(ctx, jobID)
	if err != nil && !errors.Is(err, jobpod.ErrNotFound) {
		return err
	}
	if live {
		a.audit(ctx, jobID, "pod_stopped", map[string]any{
			"duration_ms": started.Milliseconds(),
		})
	}
	if a.stateDir != "" {
		_ = os.RemoveAll(filepath.Join(a.stateDir, "scratch", jobID))
	}
	return nil
}

// ClearScratch removes every per-job snapshot under <state>/scratch. It runs
// once at daemon boot: a crash can leave snapshots behind, and a recovered job
// re-stages its snapshot before the next pod start (ADR-0082). The caller
// treats a failure as non-fatal; the jobs can still run without a repo.
//
// The scratch root itself may be a bind mount (the Core Pod mounts a
// host-visible directory there). Removing the mount point returns EBUSY, so
// the function clears its children and tolerates a root that cannot be
// unlinked; the per-job directories are what actually matter.
func ClearScratch(stateDir string) error {
	if stateDir == "" {
		return nil
	}
	root := filepath.Join(stateDir, "scratch")
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	// Best-effort root removal: absent for a normal directory, EBUSY for a
	// bind mount. The children are already gone either way.
	_ = os.Remove(root)
	return firstErr
}
