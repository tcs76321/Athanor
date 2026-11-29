package recipe

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type fakePodRunner struct {
	spec    BuildSpec
	content string
	calls   int
	err     error
	result  BuildResult
}

func (f *fakePodRunner) Build(ctx context.Context, spec BuildSpec) (BuildResult, error) {
	f.calls++
	f.spec = spec
	raw, _ := os.ReadFile(spec.Containerfile)
	f.content = string(raw)
	if f.err != nil {
		return BuildResult{}, f.err
	}
	if f.result.SBOM == "" && f.result.Digest == "" {
		return BuildResult{SBOM: `{"sbom":true}`, Digest: testDigest}, nil
	}
	return f.result, nil
}

func TestPodBuilderWritesContextAndDelegates(t *testing.T) {
	root := t.TempDir()
	runner := &fakePodRunner{}
	plan, err := ForgePlan(validManifest())
	if err != nil {
		t.Fatal(err)
	}
	b := &PodBuilder{Runner: runner, WorkRoot: root, MemoryMB: 2048, CPUs: 2}
	res, err := b.Build(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls != 1 || !strings.Contains(runner.content, "pip install") {
		t.Fatalf("runner calls=%d content=%s", runner.calls, runner.content)
	}
	if runner.spec.Network != "none" || runner.spec.MemoryMB != 2048 || runner.spec.CPUs != 2 {
		t.Fatalf("spec = %+v", runner.spec)
	}
	if !strings.HasPrefix(runner.spec.Image, "ghcr.io/athanor/python-base") {
		t.Fatalf("image = %q", runner.spec.Image)
	}
	if res.Digest != testDigest {
		t.Fatalf("result = %+v", res)
	}
	if _, err := os.Stat(runner.spec.ContextDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("forge context not removed: %v", err)
	}
}

func TestPodBuilderFailsClosed(t *testing.T) {
	plan, err := ForgePlan(validManifest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (&PodBuilder{}).Build(context.Background(), plan); err == nil {
		t.Fatal("nil runner must fail")
	}
	b := &PodBuilder{Runner: &fakePodRunner{err: errors.New("boom")}}
	if _, err := b.Build(context.Background(), plan); err == nil {
		t.Fatal("runner failure must surface")
	}
}

func TestPodBuilderRejectsIncompleteResult(t *testing.T) {
	plan, err := ForgePlan(validManifest())
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakePodRunner{result: BuildResult{SBOM: "{}"}}
	if _, err := (&PodBuilder{Runner: runner}).Build(context.Background(), plan); err == nil {
		t.Fatal("incomplete build result accepted")
	}
}
