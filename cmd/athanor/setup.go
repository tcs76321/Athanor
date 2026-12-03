package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/environment"
	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/project"
)

// setupService prepares a project's dependency environment once, through the
// policy-enforcing package proxy. The environment is a host-visible directory
// mounted read-only into later Job Pods.
type setupPods interface {
	Start(ctx context.Context, spec jobpod.Spec) (*jobpod.Pod, error)
	Exec(ctx context.Context, id string, spec jobpod.ExecSpec) (jobpod.ExecResult, error)
	Stop(ctx context.Context, id string) error
}

type setupService struct {
	pods          setupPods
	cfg           *config.Config
	projects      *project.Repo
	stateDir      string
	scratchHost   string
	proxyHostPath string
}

func newSetupService(pods setupPods, cfg *config.Config, projects *project.Repo, stateDir, scratchHost, proxyHostPath string) *setupService {
	return &setupService{pods: pods, cfg: cfg, projects: projects, stateDir: stateDir, scratchHost: scratchHost, proxyHostPath: proxyHostPath}
}

// Setup installs the detected dependencies into <state>/scratch/env/<project>.
// It returns the detected spec; the caller can then start jobs.
func (s *setupService) Setup(ctx context.Context, projectID string) (environment.Spec, error) {
	if s == nil || s.pods == nil || s.cfg == nil || s.projects == nil {
		return environment.Spec{}, errors.New("environment setup is not configured")
	}
	p, err := s.projects.Get(ctx, projectID)
	if err != nil {
		return environment.Spec{}, err
	}
	spec, err := environment.Detect(p.RepositoryPath)
	if err != nil {
		return environment.Spec{}, err
	}
	if !spec.NeedsSetup() {
		return spec, nil
	}
	if s.proxyHostPath == "" {
		return environment.Spec{}, errors.New("package proxy is not configured; cannot install dependencies")
	}
	if strings.TrimSpace(s.cfg.JobPod.Image) == "" {
		return environment.Spec{}, errors.New("job_pod.image is not configured")
	}
	envCore := filepath.Join(s.stateDir, "scratch", "env", projectID)
	if err := os.MkdirAll(envCore, 0o777); err != nil {
		return environment.Spec{}, fmt.Errorf("creating environment directory: %w", err)
	}
	// The setup process runs as the image's non-root user (UID 10001). The
	// directory is host-visible and later mounted read-only into Job Pods.
	_ = os.Chmod(envCore, 0o777)
	envHost := envCore
	if s.scratchHost != "" {
		envHost = filepath.Join(s.scratchHost, "env", projectID)
	}
	id := ids.New()
	limits := jobpod.Limits{
		PidsLimit: s.cfg.JobPod.PidsLimit,
		MemoryMB:  s.cfg.JobPod.MemoryMB,
		CPUs:      s.cfg.JobPod.CPUs,
		TmpfsMB:   s.cfg.JobPod.TmpfsMB,
	}
	if limits.MemoryMB < 2048 {
		limits.MemoryMB = 2048
	}
	if _, err := s.pods.Start(ctx, jobpod.Spec{
		ID: id, Image: s.cfg.JobPod.Image,
		Command:        []string{"sleep", "infinity"},
		ProxySocket:    s.proxyHostPath,
		ProxyMountDir:  s.proxyHostPath,
		EnvDir:         envCore,
		EnvMountDir:    envHost,
		EnvReadOnly:    false,
		ResourceLimits: limits,
	}); err != nil {
		return environment.Spec{}, fmt.Errorf("starting setup pod: %w", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = s.pods.Stop(stopCtx, id)
	}()

	res, err := s.pods.Exec(ctx, id, jobpod.ExecSpec{
		Command: []string{"sh", "-c", spec.SetupCommand()},
		Env:     []string{"HOME=/tmp", "PIP_DISABLE_PIP_VERSION_CHECK=1"},
	})
	if err != nil {
		_ = os.RemoveAll(envCore)
		return environment.Spec{}, fmt.Errorf("running setup: %w", err)
	}
	if res.ExitCode != 0 {
		_ = os.RemoveAll(envCore)
		return environment.Spec{}, fmt.Errorf("setup failed (exit %d): %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return spec, nil
}
