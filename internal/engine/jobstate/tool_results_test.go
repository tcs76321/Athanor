package jobstate

import (
	"context"
	"strings"
	"testing"
)

func TestRecordToolResultUpserts(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	const job = "job-1"
	key := StepKey("tool", "run_tests", "0", "pytest -q")

	tr := ToolResult{
		JobID: job, ProjectID: "p1", TaskID: "t1", Phase: "evaluating",
		Tool: "run_tests", StepKey: key, CandidateIndex: 0, Command: "pytest -q",
		ExitCode: 1, Stdout: "out", Stderr: "err", DurationMS: 42,
	}
	if err := s.RecordToolResult(ctx, tr); err != nil {
		t.Fatal(err)
	}
	tr.ExitCode = 0
	tr.Stdout = "fixed"
	tr.Stderr = ""
	if err := s.RecordToolResult(ctx, tr); err != nil {
		t.Fatal(err)
	}
	got, err := s.ToolResultsForJob(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1 upserted row", len(got))
	}
	if got[0].ExitCode != 0 || got[0].Stdout != "fixed" || got[0].Stderr != "" {
		t.Fatalf("result = %+v", got[0])
	}
	if got[0].Command != "pytest -q" || got[0].DurationMS != 42 {
		t.Fatalf("metadata = %+v", got[0])
	}
}

func TestRecordToolResultBoundsStreams(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	large := strings.Repeat("x", maxToolResultBytes+100)
	if err := s.RecordToolResult(ctx, ToolResult{
		JobID: "job-1", Tool: "execute_code", StepKey: "tool-large",
		Stdout: large, Stderr: large,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ToolResultsForJob(ctx, "job-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("rows = %d", len(got))
	}
	if len(got[0].Stdout) != maxToolResultBytes || !got[0].StdoutTruncated {
		t.Fatalf("stdout len=%d truncated=%v", len(got[0].Stdout), got[0].StdoutTruncated)
	}
	if len(got[0].Stderr) != maxToolResultBytes || !got[0].StderrTruncated {
		t.Fatalf("stderr len=%d truncated=%v", len(got[0].Stderr), got[0].StderrTruncated)
	}
}
