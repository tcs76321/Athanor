package jobpod

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// supervisionInterval is the cadence of the per-pod `podman inspect`
// poll. Two seconds matches internal/job.Recover's active-job scan
// cadence and is short enough that a crashed pod is noticed promptly
// without flooding the host with inspect calls.
const supervisionInterval = 2 * time.Second

// podmanInspectFormat is the `podman inspect` template the supervisor
// uses to read the container's state. Two fields, space-separated.
const podmanInspectFormat = "{{.State.Status}} {{.State.ExitCode}}"

// manager is the production Manager impl. Concurrency-safe.
type manager struct {
	client    Client
	freezer   Freezer
	tokenBase string // base dir for per-job token dirs; <state-dir>/tokens
	// hostTokenBase is the machine-visible base for the same per-job dirs
	// (Core Pod only). Empty means the host binary: mount tokenBase directly.
	hostTokenBase string
	// sealed is set by Shutdown. Once true, Start refuses with ErrSealed so
	// a racing ensure cannot create a pod that outlives the process (M9 soak).
	sealed atomic.Bool
	mu     sync.RWMutex
	pods   map[string]*podEntry
}

type podEntry struct {
	pod      *Pod
	cancel   context.CancelFunc // stops the supervisor goroutine
	tokenDir string             // host dir bind-mounted to /run/athanor; "" if no token
	token    string             // the per-job secret; never logged
}

// New returns a Manager ready for use. The supervisor goroutines
// start lazily on the first Start call and stop when the pod's
// state transitions to a terminal state (M2-T5 expands the test).
//
// tokenBase is the host directory under which per-job token dirs are
// created (typically <state-dir>/tokens). The base is created with
// 0700 perms at construction. An empty string disables token-dir
// generation; tests that do not exercise tokens may pass "".
func New(client Client, freezer Freezer, tokenBase string) Manager {
	return NewWithHostTokenBase(client, freezer, tokenBase, "")
}

// NewWithHostTokenBase is New with a machine-visible token base. The Core Pod
// writes tokens under tokenBase (its container state dir) but the Podman
// machine must mount hostTokenBase/<job>, because the machine cannot see the
// container's filesystem. Empty hostTokenBase keeps the host-binary behavior.
func NewWithHostTokenBase(client Client, freezer Freezer, tokenBase, hostTokenBase string) Manager {
	if tokenBase != "" {
		// Best-effort: if MkdirAll fails here, the first Start
		// that needs a token dir will surface the error. We do
		// not return an error from New to keep the existing
		// call sites (which don't expect a constructor error)
		// unchanged.
		_ = os.MkdirAll(tokenBase, 0o700)
	}
	return &manager{
		client:        client,
		freezer:       freezer,
		tokenBase:     tokenBase,
		hostTokenBase: hostTokenBase,
		pods:          map[string]*podEntry{},
	}
}

// validate enforces the documented Spec shape. Tight on the ID
// (UUID v4) so a future caller cannot smuggle in a non-UUID that
// podman would silently accept.
var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func (m *manager) validateSpec(spec Spec) error {
	if !uuidV4Pattern.MatchString(spec.ID) {
		return fmt.Errorf("%w: ID must be a v4 UUID, got %q", ErrInvalidSpec, spec.ID)
	}
	if spec.Image == "" {
		return fmt.Errorf("%w: image is required", ErrInvalidSpec)
	}
	// known-issues L11: an image beginning with '-' would be parsed as a podman
	// option; whitespace would split it. Reject both (buildArgs also passes
	// `--` before the image as defense in depth).
	if strings.HasPrefix(spec.Image, "-") || strings.ContainsAny(spec.Image, " \t\r\n") {
		return fmt.Errorf("%w: image %q must not begin with '-' or contain whitespace", ErrInvalidSpec, spec.Image)
	}
	if len(spec.Command) == 0 {
		return fmt.Errorf("%w: command is required", ErrInvalidSpec)
	}
	// ADR-0082: a repository mount is a Core-staged snapshot, never a bare
	// host path. The caller owns creation; the manager only refuses a
	// non-absolute or traversal-shaped source. The Gate G2 argv arm pins the
	// read-only target and the absence of any other repository source.
	if spec.RepoDir != "" {
		if !filepath.IsAbs(spec.RepoDir) {
			return fmt.Errorf("%w: RepoDir must be absolute, got %q", ErrInvalidSpec, spec.RepoDir)
		}
		for _, part := range strings.Split(spec.RepoDir, string(filepath.Separator)) {
			if part == ".." {
				return fmt.Errorf("%w: RepoDir must not traverse, got %q", ErrInvalidSpec, spec.RepoDir)
			}
		}
	}
	if spec.RepoMountDir != "" {
		if !filepath.IsAbs(spec.RepoMountDir) {
			return fmt.Errorf("%w: RepoMountDir must be absolute, got %q", ErrInvalidSpec, spec.RepoMountDir)
		}
		for _, part := range strings.Split(spec.RepoMountDir, string(filepath.Separator)) {
			if part == ".." {
				return fmt.Errorf("%w: RepoMountDir must not traverse, got %q", ErrInvalidSpec, spec.RepoMountDir)
			}
		}
	}
	if spec.ProxySocket != "" {
		if err := validateMountPath("ProxySocket", spec.ProxySocket); err != nil {
			return err
		}
	}
	if spec.ProxyMountDir != "" {
		if err := validateMountPath("ProxyMountDir", spec.ProxyMountDir); err != nil {
			return err
		}
	}
	if spec.EnvDir != "" {
		if err := validateMountPath("EnvDir", spec.EnvDir); err != nil {
			return err
		}
	}
	if spec.EnvMountDir != "" {
		if err := validateMountPath("EnvMountDir", spec.EnvMountDir); err != nil {
			return err
		}
	}
	return nil
}

func validateMountPath(name, value string) error {
	if !filepath.IsAbs(value) {
		return fmt.Errorf("%w: %s must be absolute, got %q", ErrInvalidSpec, name, value)
	}
	for _, part := range strings.Split(value, string(filepath.Separator)) {
		if part == ".." {
			return fmt.Errorf("%w: %s must not traverse, got %q", ErrInvalidSpec, name, value)
		}
	}
	return nil
}

// Start brings up a new pod. Steps:
//  1. validate the spec (no client call yet)
//  2. check the freezer (§22.1)
//  3. check for duplicate ID
//  4. generate a token dir if the spec doesn't supply one (M2-T3)
//  5. build the argv
//  6. invoke the client (podman run --detach)
//  7. register the pod in the in-memory map (with tokenDir for
//     teardown)
//  8. start the supervisor goroutine
//
// On any failure between step 4 and step 7 the token dir is removed
// so it doesn't leak to disk.
func (m *manager) Start(ctx context.Context, spec Spec) (*Pod, error) {
	if m.sealed.Load() {
		// Shutdown has begun: refuse before validating or touching podman, so
		// a racing ensure cannot create a pod that outlives the process.
		return nil, ErrSealed
	}
	if err := m.validateSpec(spec); err != nil {
		return nil, err
	}
	if m.freezer != nil && m.freezer.Frozen() {
		return nil, ErrFrozen
	}

	m.mu.Lock()
	if _, exists := m.pods[spec.ID]; exists {
		m.mu.Unlock()
		return nil, ErrAlreadyExists
	}
	// Reserve the ID under the lock so a concurrent Start for the same pod
	// cannot also invoke `podman run` (the manager is not the only caller).
	// The placeholder is replaced by the real entry on success and removed
	// by release() on any failure below.
	m.pods[spec.ID] = &podEntry{pod: &Pod{ID: spec.ID, State: StatePending}}
	m.mu.Unlock()
	release := func() {
		m.mu.Lock()
		delete(m.pods, spec.ID)
		m.mu.Unlock()
	}

	// Step 4: token dir. If the spec supplies both Token and
	// TokenDir we trust the caller (engine passes a pre-issued
	// pair in the M2-T4 path). If only one is set we reject —
	// the two must travel together or not at all. If neither is
	// set and the manager has a tokenBase, we generate a fresh
	// dir + token.
	tokenDir := spec.TokenDir
	switch {
	case spec.Token == "" && spec.TokenDir == "":
		if m.tokenBase != "" {
			if spec.MountToken {
				dir, tok, err := NewTokenDir(m.tokenBase, spec.ID)
				if err != nil {
					release()
					return nil, fmt.Errorf("generating token dir: %w", err)
				}
				tokenDir = dir
				spec.Token = tok
				spec.TokenDir = dir
				if m.hostTokenBase != "" {
					spec.TokenMountDir = filepath.Join(m.hostTokenBase, spec.ID)
				}
			} else {
				// The Core needs the secret for its own internal-API calls;
				// the pod does not. Keep it in memory only.
				tok, err := NewToken()
				if err != nil {
					release()
					return nil, fmt.Errorf("generating job token: %w", err)
				}
				spec.Token = tok
			}
		}
	case spec.Token != "" && spec.TokenDir != "":
		// Caller-supplied: trust it. (M2-T4 will pass these
		// through from a separate TokenIssuer.)
	default:
		release()
		return nil, fmt.Errorf("%w: Token and TokenDir must both be set or both empty", ErrInvalidSpec)
	}
	if !spec.MountToken {
		// Do not remove a caller-owned directory that was never mounted.
		tokenDir = ""
		spec.TokenMountDir = ""
	}

	args := buildArgs(spec)
	if _, stderr, err := m.client.Run(ctx, args...); err != nil {
		// Pod didn't come up; remove any token dir we created.
		_ = RemoveTokenDir(tokenDir)
		release()
		// Surface podman's stderr: the raw exit code (often 125) is
		// useless for diagnosis without it.
		return nil, fmt.Errorf("podman run: %w: %s", err, strings.TrimSpace(string(stderr)))
	}

	// The supervisor owns the pod's lifetime, not the caller's phase context.
	// A caller cancels its context when one tool call finishes; tying the
	// supervisor to it left a live container unsupervised and made a dead pod
	// look alive forever. Stop/Shutdown cancel this context explicitly.
	sctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	pod := &Pod{ID: spec.ID, State: StatePending}
	entry := &podEntry{
		pod:      pod,
		cancel:   cancel,
		tokenDir: tokenDir,
		token:    spec.Token,
	}

	m.mu.Lock()
	m.pods[spec.ID] = entry
	m.mu.Unlock()

	go m.supervise(sctx, spec.ID, entry)
	// Return a snapshot, not the live entry.pod: the supervisor mutates the
	// stored Pod under the manager lock, so read State under that lock too.
	m.mu.RLock()
	state := pod.State
	m.mu.RUnlock()
	return &Pod{ID: pod.ID, State: state}, nil
}

// Exec runs one command inside a live pod (ADR-0024 §2).
//
// The pod is looked up first: an unknown job is ErrNotFound, and a pod
// that is neither pending nor running is ErrNotRunning. The argv is
// built by buildExecArgs (Gate G2's exec-argv arm guards it). A non-zero
// command exit is a normal result, not an error — the error return is
// reserved for a podman-level failure (missing binary, canceled
// context), so the engine can tell "the code failed" from "the pod
// broke".
func (m *manager) Exec(ctx context.Context, jobID string, spec ExecSpec) (ExecResult, error) {
	if len(spec.Command) == 0 {
		return ExecResult{}, fmt.Errorf("%w: command is required", ErrInvalidSpec)
	}
	m.mu.RLock()
	entry, ok := m.pods[jobID]
	state := State("")
	if ok {
		// Read the state while the lock is held: the supervisor updates it
		// under m.mu in setState. Reading entry.pod.State after RUnlock raced
		// the supervisor.
		state = entry.pod.State
	}
	m.mu.RUnlock()
	if !ok {
		return ExecResult{}, ErrNotFound
	}
	if state != StatePending && state != StateRunning {
		return ExecResult{}, fmt.Errorf("%w: pod %s is %s", ErrNotRunning, jobID, state)
	}

	for _, pair := range spec.Env {
		if strings.ContainsAny(pair, "\x00\r\n") || !strings.Contains(pair, "=") {
			return ExecResult{}, fmt.Errorf("%w: invalid exec env %q", ErrInvalidSpec, pair)
		}
	}
	args := buildExecArgs(podName(jobID), len(spec.Stdin) > 0, spec.Env, spec.Command)
	start := time.Now()
	stdout, stderr, err := m.client.RunStdin(ctx, spec.Stdin, args...)
	res := ExecResult{
		Stdout:     string(stdout),
		Stderr:     string(stderr),
		DurationMS: time.Since(start).Milliseconds(),
	}
	if err != nil {
		var ec exitCoder
		if errors.As(err, &ec) {
			// The command ran and returned non-zero. Normal result.
			res.ExitCode = ec.ExitCode()
			return res, nil
		}
		return ExecResult{}, fmt.Errorf("podman exec: %w", err)
	}
	return res, nil
}

// exitCoder is satisfied by *exec.ExitError. It is declared structurally
// so internal/jobpod never imports os/exec (Gate G1 rule 1): execClient
// in cmd/athanor wraps the real *exec.ExitError with %w, so errors.As
// reaches it without an import.
type exitCoder interface{ ExitCode() int }

// supervise polls `podman inspect` until the container reports
// `exited` or `stopped`, then updates the in-memory Pod. Polling
// is the simplest correct primitive; events are M2-T5 territory.
// On a terminal-state observation the per-job token dir is removed
// — the container is gone and the secret should not outlive it.
func (m *manager) supervise(ctx context.Context, id string, entry *podEntry) {
	// defer the token-dir removal so it runs whether we exit via
	// terminal state, ctx cancellation, or a panic. Stop is a
	// separate path and removes the dir itself.
	defer func() {
		// Re-read entry.tokenDir under the lock: a concurrent
		// Stop may have already cleared it. Either way, removing
		// a missing dir is a no-op.
		m.mu.RLock()
		td := entry.tokenDir
		m.mu.RUnlock()
		_ = RemoveTokenDir(td)
	}()
	ticker := time.NewTicker(supervisionInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		stdout, stderr, err := m.client.Run(ctx, "inspect", "--format", podmanInspectFormat, podName(id))
		if err != nil {
			// Inspect may fail transiently (e.g. container is being
			// created). Treat as "still running" and try again.
			slog.Debug("jobpod: inspect failed, retrying", "pod", id, "stderr", string(stderr), "err", err)
			continue
		}
		status, exitCode := parseInspect(string(stdout))
		switch status {
		case "running":
			m.setState(id, StateRunning, nil)
		case "exited", "stopped":
			if exitCode == 0 {
				m.setState(id, StateStopped, nil)
			} else {
				m.setState(id, StateFailed, fmt.Errorf("podman exit code %d", exitCode))
			}
			// M2-T5: drop the entry from the in-memory map on
			// terminal state. The entry is no longer live; the
			// token-dir removal above covers secret cleanup. Get
			// and TokenFor both return ErrNotFound from here on,
			// which matches the Stop path and is what the engine
			// and HTTP surface already handle (TokenFor's
			// "no active pod" error is the documented behavior
			// for a job whose pod has terminated).
			m.forget(id)
			return
		default:
			// Unknown status (paused, dead, etc.). Log and keep
			// polling; the next tick will resolve.
			slog.Debug("jobpod: unexpected pod status", "pod", id, "status", status, "exit", exitCode)
		}
	}
}

// setState updates the in-memory Pod under the write lock.
func (m *manager) setState(id string, state State, exitErr error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.pods[id]
	if !ok {
		return
	}
	entry.pod.State = state
	entry.pod.ExitErr = exitErr
}

// forget removes the entry from the in-memory map. Called by the
// supervisor when it observes a terminal state (exited/stopped).
// Idempotent: removing an unknown id is a no-op. The token dir is
// removed by the supervisor's deferred block, not here, so the
// cleanup ordering is the same regardless of which path tore the
// pod down.
func (m *manager) forget(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pods, id)
}

// Stop force-removes a pod. Idempotent: stopping a stopped pod is
// a no-op. Returns ErrNotFound for an unknown ID. Stops do not
// consult the freezer — teardown must always be possible. On a
// successful (or failed-but-proceeding) Stop the per-job token dir
// is removed so secrets don't outlive the pod.
func (m *manager) Stop(ctx context.Context, id string) error {
	m.mu.RLock()
	entry, exists := m.pods[id]
	m.mu.RUnlock()
	if !exists {
		return ErrNotFound
	}
	if _, _, err := m.client.Run(ctx, "rm", "-f", podName(id)); err != nil {
		// A failed stop is not necessarily fatal: the pod may have
		// already exited. We remove it from the in-memory map
		// regardless so future Stop calls are no-ops.
		slog.Warn("jobpod: stop failed; removing from in-memory map", "pod", id, "err", err)
	}
	// Remove the token dir regardless of whether podman rm
	// succeeded. The container is gone from our map; the
	// directory's job is done.
	_ = RemoveTokenDir(entry.tokenDir)
	// Cancel the supervisor so it stops polling `podman inspect` for a
	// container we just removed (otherwise it spins forever on the error).
	if entry.cancel != nil {
		entry.cancel()
	}
	m.mu.Lock()
	delete(m.pods, id)
	m.mu.Unlock()
	return nil
}

// Get returns the in-memory view of a pod. No I/O.
func (m *manager) Get(id string) (*Pod, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.pods[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &Pod{ID: entry.pod.ID, State: entry.pod.State, ExitErr: entry.pod.ExitErr}, nil
}

// TokenFor returns the active token for a job ID, or
// ErrTokenNotFound if no active pod exists. The returned string is
// the secret itself; the internal API auth middleware is the only
// caller, and it must not log the value. Returns an empty string
// when the entry exists but has no token (e.g. a pod started with
// Token==""), which the middleware treats as an auth failure.
func (m *manager) TokenFor(jobID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.pods[jobID]
	if !ok {
		return "", ErrNotFound
	}
	return entry.token, nil
}

// parseInspect splits `podman inspect` output into (status, exitCode).
// The documented two-token format is "<status> <exitCode>"; we fall
// back to a whole-string status when there is no exit code.
func parseInspect(s string) (string, int) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", 0
	}
	if len(fields) == 1 {
		return fields[0], 0
	}
	exitCode := 0
	if _, err := fmt.Sscanf(fields[len(fields)-1], "%d", &exitCode); err != nil {
		return strings.Join(fields, " "), 0
	}
	return strings.Join(fields[:len(fields)-1], " "), exitCode
}
