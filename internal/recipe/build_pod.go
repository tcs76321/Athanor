package recipe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BuildSpec is one isolated forge build request. The runner owns the actual
// pod, package proxy, sbom/cve/signing, and image store; this package only
// supplies a validated context and the generated Containerfile.
type BuildSpec struct {
	ContextDir    string
	Containerfile string
	Image         string
	// Network is the only network mode the forge may use. The default is
	// "none"; a runner that needs a package proxy must expose it on a local
	// socket and keep this string "none".
	Network  string
	MemoryMB int
	CPUs     float64
}

// PodRunner runs one BuildSpec in an isolated forge pod.
type PodRunner interface {
	Build(ctx context.Context, spec BuildSpec) (BuildResult, error)
}

// PodBuilder is the fail-closed Builder implementation. It writes the
// generated Containerfile into a private work directory and delegates to a
// runner. A nil runner fails every build; the production runner is wired only
// after the package-proxy design lands (ADR-0159).
type PodBuilder struct {
	Runner   PodRunner
	WorkRoot string
	// Image is the output repository tag, usually the recipe's image.
	Image        string
	BuilderImage string
	MemoryMB     int
	CPUs         float64
}

// Build implements Builder.
func (b *PodBuilder) Build(ctx context.Context, plan Plan) (BuildResult, error) {
	if b == nil || b.Runner == nil {
		return BuildResult{}, errors.New("forge pod runner is not configured")
	}
	if strings.TrimSpace(plan.Containerfile) == "" {
		return BuildResult{}, errors.New("forge plan has no Containerfile")
	}
	image := strings.TrimSpace(b.Image)
	if image == "" {
		image = strings.TrimSpace(plan.Manifest.Image)
	}
	if image == "" {
		return BuildResult{}, errors.New("forge plan has no output image repository")
	}
	root := b.WorkRoot
	if root == "" {
		root = os.TempDir()
	}
	dir, err := os.MkdirTemp(root, "athanor-forge-")
	if err != nil {
		return BuildResult{}, fmt.Errorf("creating forge context: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	containerfile := filepath.Join(dir, "Containerfile")
	if err := os.WriteFile(containerfile, []byte(plan.Containerfile), 0o600); err != nil {
		return BuildResult{}, fmt.Errorf("writing forge Containerfile: %w", err)
	}
	result, err := b.Runner.Build(ctx, BuildSpec{
		ContextDir:    dir,
		Containerfile: containerfile,
		Image:         image,
		Network:       "none",
		MemoryMB:      b.MemoryMB,
		CPUs:          b.CPUs,
	})
	if err != nil {
		return BuildResult{}, err
	}
	if strings.TrimSpace(result.SBOM) == "" || strings.TrimSpace(result.Digest) == "" {
		return BuildResult{}, errors.New("forge runner returned an incomplete result (SBOM and digest are required)")
	}
	return result, nil
}
