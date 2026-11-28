package jobpod

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// maxLogBytes bounds one container log tail captured before teardown.
const maxLogBytes = 64 << 10

// Logs returns a bounded tail of the container's own stdout/stderr. It is used
// only as post-mortem evidence before Stop; command output is already captured
// by Exec. A missing container is ErrNotFound.
func (m *manager) Logs(ctx context.Context, jobID string, tail int) (string, error) {
	if tail <= 0 {
		tail = 200
	}
	stdout, stderr, err := m.client.Run(ctx, "logs", "--tail", strconv.Itoa(tail), podName(jobID))
	if err != nil {
		return "", fmt.Errorf("jobpod: logs for %s: %w: %s", jobID, err, strings.TrimSpace(string(stderr)))
	}
	out := string(stdout)
	if len(out) > maxLogBytes {
		out = out[len(out)-maxLogBytes:]
	}
	return out, nil
}
