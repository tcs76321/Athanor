package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	airlockpaths "github.com/tcs76321/athanor/internal/airlock/paths"
	"github.com/tcs76321/athanor/internal/internalapi"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// podExecer is the slice of jobpod.Manager the adapter needs. Narrowing
// the dependency keeps the adapter testable with a fake and documents that
// it only ever execs — starting and stopping the pod is the engine
// lifecycle seam's job (M2-T4b.5).
type podExecer interface {
	Exec(ctx context.Context, jobID string, spec jobpod.ExecSpec) (jobpod.ExecResult, error)
}

// podExecutorAdapter is the M2-T4b internalapi.PodExecutor production
// implementation (ADR-0024 §2/§4). It runs each tool command inside the
// job's live Job Pod via jobpod.Manager.Exec and translates the manager's
// typed errors into the internalapi status contract. It is the same
// inversion shape as the gateway/context_swap adapters: internalapi holds
// the interface, cmd/ holds the concrete dependency.
type podExecutorAdapter struct {
	pods podExecer
	// image is cfg.JobPod.Image. Empty means the daemon cannot start a
	// pod, so every call refuses with ErrExecNotConfigured (→ 503) rather
	// than surfacing a confusing "no pod" 404 (ADR-0024 §6).
	image string
}

var _ internalapi.PodExecutor = (*podExecutorAdapter)(nil)

// newPodExecutor returns the production PodExecutor over the Job Pod
// manager.
func newPodExecutor(pods podExecer, image string) *podExecutorAdapter {
	return &podExecutorAdapter{pods: pods, image: image}
}

// The Job Pod's root filesystem is read-only; /tmp is the writable tmpfs.
// /tmp/work is the test work tree: it starts as a copy of the staged
// repository snapshot (when one is mounted) and receives the candidate
// overlay. The snapshot itself is read-only at /workspace/repo (ADR-0082).
const (
	podScratch    = "/tmp"
	podWork       = podScratch + "/work"
	repoMount     = "/workspace/repo"
	repoReadyFlag = podScratch + "/.athanor-repo-ready"
	candidateFile = podWork + "/solution.py"
)

// prepWorkDir is the shell prefix that materializes the work tree once per
// pod. It copies the read-only repository snapshot into /tmp/work before the
// candidate is written; the flag keeps a later run_tests exec from
// overwriting the candidate with the pristine snapshot.
func prepWorkDir() string {
	return "mkdir -p " + podWork +
		"; if [ -d " + repoMount + " ] && [ ! -f " + repoReadyFlag + " ]; then " +
		"cp -a " + repoMount + "/. " + podWork + "/ && touch " + repoReadyFlag + "; fi"
}

// resetWorkDir is the per-candidate variant: discard every byte the previous
// candidate (or its tests) left behind, then materialize a pristine copy of
// the repository snapshot. Candidate N+1 must never see candidate N's files,
// a stale test artifact, or a modified fixture; reusing the work tree made
// multi-candidate evaluation order-dependent.
func resetWorkDir() string {
	// The readiness flag lives outside /tmp/work; remove it too, or prepWorkDir
	// skips the repository copy on the next candidate and the test tree has
	// only the candidate overlay (missing package __init__.py, tests, etc.).
	return "rm -rf " + podWork + " && rm -f " + repoReadyFlag + " && " + prepWorkDir()
}

// treeUnpacker is the fixed in-pod program that materializes a Files tree
// (ADR-0065). It reads the JSON manifest on stdin — content never touches
// argv (ADR-0024 §3) — and re-validates every path before writing. That
// re-validation is defense in depth behind toolenvelope.EncodeFiles: the pod
// is the last line of containment, so it refuses a traversal path even if the
// Core's check were bypassed. It contains no single quotes, so it is safe to
// wrap in single quotes for sh.
const treeUnpacker = `import sys,json,os
m=json.load(sys.stdin)
for f in m.get("files",[]):
    p=f["path"]
    if p=="" or p.startswith("/") or ".." in p.split("/") or "\x00" in p:
        sys.stderr.write("unsafe path: "+p+"\n"); sys.exit(2)
    d=os.path.dirname(p)
    if d: os.makedirs(d,exist_ok=True)
    open(p,"w").write(f["content"])
`

// RunCode materializes the candidate to a file in the pod's writable scratch
// and runs it. The source still travels on stdin (never argv or the host
// process table, ADR-0024 §3): `cat` receives it and writes the file, then the
// interpreter runs that file. Writing the file is what gives the subsequent
// RunTests call something on disk to test — previously `python -` left nothing
// behind and the real test command could only ever be a no-op. The handler
// validates Language against the closed set ("python"), so the interpreter and
// filename are fixed here.
func (a *podExecutorAdapter) RunCode(ctx context.Context, jobID string, req toolenvelope.ExecuteRequest) (toolenvelope.ExecuteResult, error) {
	// ADR-0065: a multi-file candidate is staged as a tree rather than a
	// single program. Staging is the materialization step; the task's test
	// command (RunTests) is what runs against the tree.
	if len(req.Files) > 0 {
		manifest, err := toolenvelope.EncodeFiles(req.Files)
		if err != nil {
			return toolenvelope.ExecuteResult{}, fmt.Errorf("encoding candidate file tree: %w", err)
		}
		return a.exec(ctx, jobID, jobpod.ExecSpec{
			Command: []string{"sh", "-c", resetWorkDir() + " && " + workDirEnv() + "cd " + podWork + " && python -c '" + treeUnpacker + "'"},
			Stdin:   manifest,
		})
	}
	return a.exec(ctx, jobID, jobpod.ExecSpec{
		Command: []string{"sh", "-c", resetWorkDir() + " && " + workDirEnv() + "cat > " + candidateFile + " && python " + candidateFile},
		Stdin:   []byte(req.Code),
	})
}

// workDirEnv exports the repository work tree path for task test commands.
// A corpus command may legitimately say `cd "$REPO"`; without this the shell
// expands an unset variable, which happens to no-op in some shells and fails
// in others. The value is the same tree RunTests already uses as its cwd.
func workDirEnv() string {
	// A prepared environment is mounted at /env. It may be absent, in which
	// case the path is simply ignored by Python.
	return "export REPO=" + podWork + "; export PYTHONPATH=/env:${PYTHONPATH:-}; "
}

// RunTests runs the task's configured test command through `sh -c` in the
// scratch dir so a command line like `pytest -q` (or `python -c "import
// solution; ..."`) sees the file RunCode wrote. `req.Command` is the
// task-defined command the Core resolved — not pod-supplied input — so a shell
// line is the intended shape; the Job Pod (no network, read-only rootfs,
// cap-drop all) is the containment boundary, and the Core has already
// validated the run_tests envelope (known-issues L6). The base image must
// provide a POSIX shell (ADR-0024 §6).
func (a *podExecutorAdapter) RunTests(ctx context.Context, jobID string, req toolenvelope.ExecuteRequest) (toolenvelope.ExecuteResult, error) {
	return a.exec(ctx, jobID, jobpod.ExecSpec{Command: []string{"sh", "-c", workDirEnv() + prepWorkDir() + " && cd " + podWork + " && " + req.Command}})
}

// Lint is RunTests with the linter command (the default `ruff check .` is
// resolved server-side before the call); the same containment note applies.
func (a *podExecutorAdapter) Lint(ctx context.Context, jobID string, req toolenvelope.ExecuteRequest) (toolenvelope.ExecuteResult, error) {
	return a.exec(ctx, jobID, jobpod.ExecSpec{Command: []string{"sh", "-c", workDirEnv() + prepWorkDir() + " && cd " + podWork + " && " + req.Command}})
}

// ReadFile reads one repository-relative file from the staged snapshot. The
// path is resolved lexically against /workspace/repo (no absolute paths, no
// traversal); cat runs as a direct argv, never through a shell. This is the
// observation half of ADR-0113: it cannot write, execute, or reach the host.
func (a *podExecutorAdapter) ReadFile(ctx context.Context, jobID string, req toolenvelope.ReadFileRequest) (toolenvelope.ReadFileResponse, error) {
	if a.image == "" {
		return toolenvelope.ReadFileResponse{}, fmt.Errorf("%w: job_pod.image is not set", internalapi.ErrExecNotConfigured)
	}
	clean, err := airlockpaths.Resolve(repoMount, req.Path)
	if err != nil {
		return toolenvelope.ReadFileResponse{}, fmt.Errorf("read_file: %w", err)
	}
	res, err := a.exec(ctx, jobID, jobpod.ExecSpec{Command: []string{"cat", "--", clean}})
	if err != nil {
		return toolenvelope.ReadFileResponse{}, err
	}
	if res.ExitCode != 0 {
		return toolenvelope.ReadFileResponse{}, fmt.Errorf("read_file: %s", strings.TrimSpace(res.Stderr))
	}
	limit := req.MaxBytes
	if limit <= 0 {
		limit = 8 << 10
	}
	content := res.Stdout
	truncated := false
	if len(content) > limit {
		content = content[:limit]
		// Do not emit a split UTF-8 rune at the boundary.
		for len(content) > 0 && !utf8.ValidString(content) {
			content = content[:len(content)-1]
		}
		truncated = true
	}
	return toolenvelope.ReadFileResponse{
		Path: clean, Content: content, Bytes: len(content), Truncated: truncated,
	}, nil
}

// exec is the shared body. It refuses early when no image is configured,
// then translates jobpod's typed errors into the internalapi contract so
// the handler can map them to statuses without importing internal/jobpod.
func (a *podExecutorAdapter) exec(ctx context.Context, jobID string, spec jobpod.ExecSpec) (toolenvelope.ExecuteResult, error) {
	if a.image == "" {
		return toolenvelope.ExecuteResult{}, fmt.Errorf("%w: job_pod.image is not set", internalapi.ErrExecNotConfigured)
	}
	res, err := a.pods.Exec(ctx, jobID, spec)
	if err != nil {
		switch {
		case errors.Is(err, jobpod.ErrNotFound):
			return toolenvelope.ExecuteResult{}, internalapi.ErrNoPod
		case errors.Is(err, jobpod.ErrNotRunning):
			return toolenvelope.ExecuteResult{}, internalapi.ErrPodNotRunning
		default:
			return toolenvelope.ExecuteResult{}, fmt.Errorf("pod exec: %w", err)
		}
	}
	return toolenvelope.ExecuteResult{
		ExitCode:   res.ExitCode,
		Stdout:     res.Stdout,
		Stderr:     res.Stderr,
		DurationMS: res.DurationMS,
	}, nil
}
