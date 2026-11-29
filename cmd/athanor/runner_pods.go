package main

import (
	"context"

	"github.com/tcs76321/athanor/internal/jobpod"
)

// runnerPods is the slice of the Job Pod manager the browser and forge
// runners need. The Core starts a dedicated pod, execs a fixed driver, and
// stops it; the pod keeps --network=none and receives only the proxy socket.
type runnerPods interface {
	Start(ctx context.Context, spec jobpod.Spec) (*jobpod.Pod, error)
	Exec(ctx context.Context, jobID string, spec jobpod.ExecSpec) (jobpod.ExecResult, error)
	Stop(ctx context.Context, id string) error
}
