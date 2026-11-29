package recipe

import (
	"context"
	"errors"
	"fmt"
)

// BuildResult is the output a forge builder must return. Both fields are
// required before a version can move to built.
type BuildResult struct {
	SBOM   string
	Digest string
	Logs   string
}

// Builder runs one validated Containerfile plan in an isolated forge. The
// production implementation is deliberately absent until the package-proxy
// design lands; a nil Builder makes Forge fail closed.
type Builder interface {
	Build(ctx context.Context, plan Plan) (BuildResult, error)
}

// Forge is the orchestration between a build-approved ledger record and a
// Builder. It never installs or pins anything; it records the build result on
// the recipe version.
type Forge struct {
	store   *Store
	builder Builder
}

// NewForge returns a forge over the ledger and builder. A nil builder is valid
// and fails every Build with a clear "not configured" error.
func NewForge(store *Store, builder Builder) *Forge {
	return &Forge{store: store, builder: builder}
}

// Build runs the approved recipe's plan and records the SBOM + digest.
func (f *Forge) Build(ctx context.Context, id, version string) (Record, error) {
	if f == nil || f.store == nil {
		return Record{}, errors.New("recipe forge is not configured")
	}
	rec, err := f.store.Get(ctx, id, version)
	if err != nil {
		return Record{}, err
	}
	if rec.Status != StatusBuildApproved {
		return Record{}, fmt.Errorf("recipe %s@%s is %s, not build_approved", id, version, rec.Status)
	}
	if _, err := f.store.consentFor(ctx, id, version, StageBuild, DecisionApproved); err != nil {
		return Record{}, err
	}
	if f.builder == nil {
		return Record{}, errors.New("forge builder is not configured; the recipe cannot be built on this daemon")
	}
	plan, err := ForgePlan(rec.Manifest)
	if err != nil {
		return Record{}, err
	}
	result, err := f.builder.Build(ctx, plan)
	if err != nil {
		return Record{}, fmt.Errorf("forge build: %w", err)
	}
	if result.SBOM == "" || result.Digest == "" {
		return Record{}, errors.New("forge builder returned an incomplete result (SBOM and digest are required)")
	}
	return f.store.RecordBuild(ctx, id, version, result.SBOM, result.Digest)
}
