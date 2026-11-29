package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tcs76321/athanor/internal/browser"
	"github.com/tcs76321/athanor/internal/ids"
	"github.com/tcs76321/athanor/internal/jobpod"
)

// browserPodRunner is the isolated Browser Pod adapter (ADR-0158). It starts a
// dedicated --network=none pod, execs the fixed `browser-driver`, and stops the
// pod on Close. The driver is the only thing that touches Chromium; it returns
// extracted text, never a live browser to the Core.
type browserPodRunner struct {
	pods        runnerPods
	image       string
	proxySocket string
	driver      string
}

// NewBrowserPodRunner returns a runner. An empty image/driver is invalid at
// use time; the runner never falls back to a host browser.
func NewBrowserPodRunner(pods runnerPods, image, proxySocket string) *browserPodRunner {
	return &browserPodRunner{pods: pods, image: image, proxySocket: proxySocket,
		driver: "/usr/local/bin/browser-driver"}
}

type browserDriverRequest struct {
	Op     string          `json:"op"`
	URL    string          `json:"url,omitempty"`
	Action *browser.Action `json:"action,omitempty"`
}

type browserDriverResult struct {
	URL        string `json:"url"`
	Title      string `json:"title"`
	Markdown   string `json:"markdown"`
	Screenshot []byte `json:"screenshot,omitempty"`
	Status     int    `json:"status"`
	Truncated  bool   `json:"truncated"`
}

func (r *browserPodRunner) Open(ctx context.Context, target string) (browser.Session, error) {
	if r == nil || r.pods == nil || r.image == "" {
		return browser.Session{}, errors.New("browser pod runner is not configured")
	}
	id := ids.New()
	if _, err := r.pods.Start(ctx, jobpod.Spec{
		ID: id, Image: r.image, Command: []string{"sleep", "infinity"},
		ProxySocket: r.proxySocket,
	}); err != nil {
		return browser.Session{}, fmt.Errorf("starting browser pod: %w", err)
	}
	if _, err := r.exec(ctx, id, browserDriverRequest{Op: "open", URL: target}); err != nil {
		_ = r.pods.Stop(context.WithoutCancel(ctx), id)
		return browser.Session{}, err
	}
	return browser.Session{ID: id, URL: target}, nil
}

func (r *browserPodRunner) Act(ctx context.Context, sessionID string, a browser.Action) error {
	_, err := r.exec(ctx, sessionID, browserDriverRequest{Op: "act", Action: &a})
	return err
}

func (r *browserPodRunner) Extract(ctx context.Context, sessionID string) (browser.Result, error) {
	out, err := r.exec(ctx, sessionID, browserDriverRequest{Op: "extract"})
	if err != nil {
		return browser.Result{}, err
	}
	var wire browserDriverResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.Stdout)), &wire); err != nil {
		return browser.Result{}, fmt.Errorf("browser driver result: %w", err)
	}
	return browser.Result{
		URL: wire.URL, Title: wire.Title, Markdown: wire.Markdown,
		Screenshot: wire.Screenshot, Status: wire.Status, Truncated: wire.Truncated,
	}, nil
}

func (r *browserPodRunner) Close(ctx context.Context, sessionID string) error {
	if r == nil || r.pods == nil || sessionID == "" {
		return nil
	}
	return r.pods.Stop(ctx, sessionID)
}

func (r *browserPodRunner) exec(ctx context.Context, id string, req browserDriverRequest) (jobpod.ExecResult, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return jobpod.ExecResult{}, err
	}
	res, err := r.pods.Exec(ctx, id, jobpod.ExecSpec{
		Command: []string{r.driver}, Stdin: raw,
	})
	if err != nil {
		return res, fmt.Errorf("browser driver %s: %w", req.Op, err)
	}
	if res.ExitCode != 0 {
		return res, fmt.Errorf("browser driver %s exited %d: %s", req.Op, res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return res, nil
}
