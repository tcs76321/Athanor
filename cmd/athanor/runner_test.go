package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/browser"
	"github.com/tcs76321/athanor/internal/jobpod"
	"github.com/tcs76321/athanor/internal/recipe"
)

type fakeRunnerPods struct {
	specs    []jobpod.Spec
	execs    []jobpod.ExecSpec
	stops    []string
	outputs  []jobpod.ExecResult
	startErr error
	execErr  error
	stopErr  error
}

func (f *fakeRunnerPods) Start(ctx context.Context, spec jobpod.Spec) (*jobpod.Pod, error) {
	f.specs = append(f.specs, spec)
	if f.startErr != nil {
		return nil, f.startErr
	}
	return &jobpod.Pod{ID: spec.ID, State: jobpod.StateRunning}, nil
}
func (f *fakeRunnerPods) Exec(ctx context.Context, id string, spec jobpod.ExecSpec) (jobpod.ExecResult, error) {
	f.execs = append(f.execs, spec)
	if f.execErr != nil {
		return jobpod.ExecResult{}, f.execErr
	}
	if len(f.outputs) == 0 {
		return jobpod.ExecResult{ExitCode: 0}, nil
	}
	out := f.outputs[0]
	f.outputs = f.outputs[1:]
	return out, nil
}
func (f *fakeRunnerPods) Stop(ctx context.Context, id string) error {
	f.stops = append(f.stops, id)
	return f.stopErr
}

func TestBrowserPodRunner(t *testing.T) {
	pods := &fakeRunnerPods{outputs: []jobpod.ExecResult{
		{ExitCode: 0},
		{ExitCode: 0},
		{ExitCode: 0, Stdout: `{"url":"https://example.com","title":"Example","markdown":"hello","status":200}`},
	}}
	r := NewBrowserPodRunner(pods, "athanor-browser:test", "/state/run/proxy.sock")
	session, err := r.Open(context.Background(), "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(pods.specs) != 1 || pods.specs[0].Image != "athanor-browser:test" ||
		pods.specs[0].ProxySocket != "/state/run/proxy.sock" ||
		!strings.Contains(strings.Join(pods.specs[0].Command, " "), "sleep") {
		t.Fatalf("start spec = %+v", pods.specs)
	}
	if err := r.Act(context.Background(), session.ID, browser.Action{Op: browser.OpClick, Selector: "a"}); err != nil {
		t.Fatal(err)
	}
	res, err := r.Extract(context.Background(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Markdown != "hello" || res.Title != "Example" {
		t.Fatalf("result = %+v", res)
	}
	if err := r.Close(context.Background(), session.ID); err != nil {
		t.Fatal(err)
	}
	if len(pods.stops) != 1 || pods.stops[0] != session.ID {
		t.Fatalf("stops = %+v", pods.stops)
	}
}

func TestBrowserPodRunnerStopsOnOpenFailure(t *testing.T) {
	pods := &fakeRunnerPods{outputs: []jobpod.ExecResult{{ExitCode: 1, Stderr: "no page"}}}
	r := NewBrowserPodRunner(pods, "img", "/sock")
	if _, err := r.Open(context.Background(), "https://example.com"); err == nil {
		t.Fatal("driver failure must fail open")
	}
	if len(pods.stops) != 1 {
		t.Fatalf("stops = %+v", pods.stops)
	}
}

func TestForgePodRunner(t *testing.T) {
	pods := &fakeRunnerPods{outputs: []jobpod.ExecResult{{
		ExitCode: 0, Stdout: `{"sbom":"{}","digest":"sha256:abc","logs":"ok"}`,
	}}}
	r := NewForgePodRunner(pods, "athanor-forge:test", "/state/run/proxy.sock")
	res, err := r.Build(context.Background(), recipe.BuildSpec{
		ContextDir: t.TempDir(), Containerfile: "/tmp/Containerfile", Image: "ghcr.io/x/y",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Digest != "sha256:abc" || res.SBOM != "{}" {
		t.Fatalf("result = %+v", res)
	}
	if len(pods.specs) != 1 || pods.specs[0].ProxySocket != "/state/run/proxy.sock" {
		t.Fatalf("start spec = %+v", pods.specs)
	}
	if len(pods.execs) != 1 || len(pods.execs[0].Stdin) == 0 ||
		!strings.Contains(string(pods.execs[0].Stdin), "/workspace/repo/Containerfile") {
		t.Fatalf("exec = %+v", pods.execs)
	}
	if len(pods.stops) != 1 {
		t.Fatalf("stops = %+v", pods.stops)
	}
}

func TestForgePodRunnerFailsClosed(t *testing.T) {
	if _, err := (&forgePodRunner{}).Build(context.Background(), recipe.BuildSpec{ContextDir: t.TempDir()}); err == nil {
		t.Fatal("nil runner must fail")
	}
	pods := &fakeRunnerPods{startErr: errors.New("no pod")}
	r := NewForgePodRunner(pods, "img", "/sock")
	if _, err := r.Build(context.Background(), recipe.BuildSpec{ContextDir: t.TempDir(), Image: "x"}); err == nil {
		t.Fatal("start failure must surface")
	}
}
