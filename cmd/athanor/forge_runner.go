package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/recipe"
)

// forgePodRunner is the isolated forge adapter (ADR-0159). It mounts the
// private build context read-only, starts a --network=none forge pod, execs the
// fixed `forge-builder`, and stops the pod. The builder is responsible for the
// package proxy, SBOM/CVE/signing, and image store.
type forgePodRunner struct {
	pods        runnerPods
	image       string
	proxySocket string
	driver      string
}

// NewForgePodRunner returns a runner. An empty image/driver is invalid at use
// time; there is no host-build fallback.
func NewForgePodRunner(pods runnerPods, image, proxySocket string) *forgePodRunner {
	return &forgePodRunner{pods: pods, image: image, proxySocket: proxySocket,
		driver: "/usr/local/bin/forge-builder"}
}

type forgeDriverRequest struct {
	Containerfile string `json:"containerfile"`
	Image         string `json:"image"`
	Network       string `json:"network"`
}

type forgeDriverResult struct {
	SBOM   string `json:"sbom"`
	Digest string `json:"digest"`
	Logs   string `json:"logs"`
}

func (r *forgePodRunner) Build(ctx context.Context, spec recipe.BuildSpec) (recipe.BuildResult, error) {
	if r == nil || r.pods == nil || r.image == "" {
		return recipe.BuildResult{}, errors.New("forge pod runner is not configured")
	}
	if strings.TrimSpace(spec.ContextDir) == "" {
		return recipe.BuildResult{}, errors.New("forge build has no context directory")
	}
	id := ids.New()
	if _, err := r.pods.Start(ctx, jobpod.Spec{
		ID: id, Image: r.image, Command: []string{"sleep", "infinity"},
		RepoDir: spec.ContextDir, ProxySocket: r.proxySocket,
	}); err != nil {
		return recipe.BuildResult{}, fmt.Errorf("starting forge pod: %w", err)
	}
	defer func() { _ = r.pods.Stop(context.WithoutCancel(ctx), id) }()

	raw, err := json.Marshal(forgeDriverRequest{
		Containerfile: "/workspace/repo/Containerfile",
		Image:         spec.Image,
		Network:       "none",
	})
	if err != nil {
		return recipe.BuildResult{}, err
	}
	res, err := r.pods.Exec(ctx, id, jobpod.ExecSpec{
		Command: []string{r.driver}, Stdin: raw,
	})
	if err != nil {
		return recipe.BuildResult{}, fmt.Errorf("forge builder: %w", err)
	}
	if res.ExitCode != 0 {
		return recipe.BuildResult{}, fmt.Errorf("forge builder exited %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	var wire forgeDriverResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(res.Stdout)), &wire); err != nil {
		return recipe.BuildResult{}, fmt.Errorf("forge builder result: %w", err)
	}
	return recipe.BuildResult{SBOM: wire.SBOM, Digest: wire.Digest, Logs: wire.Logs}, nil
}
