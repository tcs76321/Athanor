package phases

import (
	"context"
	"strconv"

	"github.com/tcs76321/athanor/internal/engine/jobstate"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// recordToolResult preserves the command evidence behind a pod pass/fail. The
// pod is deleted at terminal state; this row is the post-mortem. It is
// best-effort: a write failure is audited and never changes the candidate's
// verdict.
func (d *Deps) recordToolResult(ctx context.Context, j job.Job, p project.Project,
	t project.Task, phase, tool, command string, candidateIndex int,
	res toolenvelope.ExecuteResult, runErr error) {

	if d.State == nil {
		return
	}
	exit := res.ExitCode
	stderr := res.Stderr
	if runErr != nil {
		exit = -1
		if stderr == "" {
			stderr = runErr.Error()
		} else {
			stderr += "\n" + runErr.Error()
		}
	}
	stepKey := jobstate.StepKey("tool", phase, tool, strconv.Itoa(candidateIndex), command)
	err := d.State.RecordToolResult(ctx, jobstate.ToolResult{
		JobID: j.ID, ProjectID: p.ID, TaskID: t.ID,
		Phase: phase, Tool: tool, StepKey: stepKey,
		CandidateIndex: candidateIndex, Command: command,
		ExitCode: exit, Stdout: res.Stdout, Stderr: stderr,
		DurationMS: res.DurationMS,
	})
	if err != nil {
		d.audit(ctx, j.ID, map[string]any{
			"event": "tool_result_record_failed", "tool": tool, "error": err.Error(),
		})
	}
}
