package phases

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/tcs76321/athanor/internal/engine/jobstate"
	"github.com/tcs76321/athanor/internal/engine/repair"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/notebook"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/reposearch"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// observationInstructions asks the model for one optional file read at a time.
// The engine executes the read; the model never gets a general tool loop or a
// write/exec surface (ADR-0113, ADR-0154).
const observationInstructions = `Before repairing the candidate, you may inspect the repository.
Choose one operation per reply:
{"search":"literal text"} to find paths and matching lines, or
{"read_file":"relative/path"} to read one file, or
{"read_file":null} when you have enough context.
A search is contained, read-only, and returns path:line matches. Prefer a
search when you do not know which file contains the failure. Do not request
absolute paths or directories. Stop with null when you have enough context.`

// observationInstructionsFor adds the bounded-loop state to the prompt. The
// single-read case keeps the original wording byte-for-byte.
func observationInstructionsFor(step, max int, read []string) string {
	if max <= 1 {
		return observationInstructions
	}
	var b strings.Builder
	b.WriteString(observationInstructions)
	fmt.Fprintf(&b, "\nThis is observation %d of at most %d. ", step, max)
	if len(read) > 0 {
		fmt.Fprintf(&b, "Already read: %s. Choose a different file. ", strings.Join(read, ", "))
	}
	b.WriteString("Reply with {\"read_file\":null} when you have enough context.")
	return b.String()
}

// observeForRepair asks for one or more repository files, reads each through
// the envelope, and records them in the notebook so the repair prompt sees
// them. It is best-effort: a malformed request, a disallowed path, a read
// failure, or a budget exhaustion is audited and never a job failure.
//
// The loop is bounded by execution.policy.observation_steps (default 1). Each
// read is a durable job step; a resumed job reuses a completed read instead of
// asking the pod again.
func (d *Deps) observeForRepair(ctx context.Context, j job.Job, p project.Project,
	t project.Task, role string) {

	if d.runner() == nil {
		return
	}
	max := 1
	if d.Cfg != nil {
		max = d.Cfg.Execution.ObservationStepsValue()
	}
	if max <= 0 {
		return
	}
	read := make([]string, 0, max)
	seen := make(map[string]bool, max)
	searches := make(map[string]bool, max)
	for step := 1; step <= max; step++ {
		resp, err := d.call(ctx, j, p, t, llm.PhaseRefining, role,
			observationInstructionsFor(step, max, read), nil)
		if err != nil {
			d.audit(ctx, j.ID, map[string]any{"event": "observation_request_failed", "step": step, "error": err.Error()})
			return
		}
		request, requested, perr := repair.ParseObservationRequest(resp.Content)
		if perr != nil {
			d.audit(ctx, j.ID, map[string]any{"event": "observation_request_unparsed", "step": step})
			return
		}
		if !requested {
			if step > 1 {
				d.audit(ctx, j.ID, map[string]any{"event": "observation_complete", "steps": step - 1})
			}
			return
		}
		if request.Search != nil {
			query := strings.TrimSpace(*request.Search)
			if query == "" || searches[query] {
				d.audit(ctx, j.ID, map[string]any{"event": "observation_redundant", "search": query, "step": step})
				return
			}
			searches[query] = true
			d.observeSearch(ctx, j, p, query, step, max)
			continue
		}
		if request.ReadFile == nil {
			d.audit(ctx, j.ID, map[string]any{"event": "observation_request_unparsed", "step": step})
			return
		}
		path := strings.TrimSpace(*request.ReadFile)
		if path == "" || seen[path] {
			d.audit(ctx, j.ID, map[string]any{"event": "observation_redundant", "path": path, "step": step})
			return
		}
		seen[path] = true
		read = append(read, path)

		stepKey := jobstate.StepKey("observation", path)
		stepRow, stepErr := d.State.BeginStep(ctx, j.ID, "refining", "read_file", stepKey, path)
		if stepErr == nil && stepRow.State == jobstate.StepDone {
			var cached struct {
				Path    string `json:"path"`
				Content string `json:"content"`
				Bytes   int    `json:"bytes"`
			}
			if json.Unmarshal(stepRow.Result, &cached) == nil && cached.Path != "" {
				d.note(ctx, j.ID, p.ID, notebook.KindObservation, "observing",
					fmt.Sprintf("read %s (%d bytes):\n%s", cached.Path, cached.Bytes, cached.Content))
				d.audit(ctx, j.ID, map[string]any{
					"event": "observation_read_reused", "path": cached.Path,
					"bytes": cached.Bytes, "step": step,
				})
				continue
			}
		}

		res, rerr := d.runner().ReadFile(ctx, j.ID, toolenvelope.ReadFileRequest{
			Tool: toolenvelope.ToolReadFile, Path: path, MaxBytes: 8 << 10,
		})
		if rerr != nil {
			d.audit(ctx, j.ID, map[string]any{
				"event": "observation_read_failed", "path": path, "step": step, "error": rerr.Error(),
			})
			if stepErr == nil {
				_ = d.State.FailStep(ctx, j.ID, stepKey, rerr.Error())
			}
			return
		}
		content := res.Content
		if runes := []rune(content); len(runes) > 4000 {
			content = string(runes[:4000]) + "…"
		}
		d.note(ctx, j.ID, p.ID, notebook.KindObservation, "observing",
			fmt.Sprintf("read %s (%d bytes):\n%s", res.Path, res.Bytes, content))
		if stepErr == nil {
			if err := d.State.FinishStep(ctx, j.ID, stepKey, map[string]any{
				"path": res.Path, "content": content, "bytes": res.Bytes, "truncated": res.Truncated,
			}); err != nil {
				d.audit(ctx, j.ID, map[string]any{"event": "observation_step_finish_failed", "path": path, "error": err.Error()})
			}
		}
		d.audit(ctx, j.ID, map[string]any{
			"event": "observation_read", "path": res.Path, "bytes": res.Bytes,
			"truncated": res.Truncated, "step": step, "max_steps": max,
		})
		slog.Debug("engine: observation read", "job", j.ID, "path", res.Path, "step", step)
	}
	d.audit(ctx, j.ID, map[string]any{"event": "observation_budget_exhausted", "steps": max})
}

// observeSearch runs one contained repository search for the repair loop. The
// Core reads the repository; the Job Pod stays network-none and receives no
// new tool. Symlinks are skipped by reposearch, matching /read and chat search.
func (d *Deps) observeSearch(ctx context.Context, j job.Job, p project.Project, query string, step, max int) {
	if strings.TrimSpace(p.RepositoryPath) == "" {
		d.audit(ctx, j.ID, map[string]any{
			"event": "observation_search_unavailable", "reason": "no repository path", "step": step,
		})
		return
	}
	hits, err := reposearch.Search(p.RepositoryPath, query, reposearch.DefaultOptions())
	if err != nil {
		d.audit(ctx, j.ID, map[string]any{
			"event": "observation_search_failed", "query": query, "step": step, "error": err.Error(),
		})
		return
	}
	var b strings.Builder
	for _, h := range hits {
		fmt.Fprintf(&b, "%s:%d: %s\n", h.Path, h.Line, h.Text)
	}
	text := b.String()
	if len(text) > 6<<10 {
		text = text[:6<<10] + "\n… (search output truncated)"
	}
	if text == "" {
		text = "no matches"
	}
	d.note(ctx, j.ID, p.ID, notebook.KindObservation, "observing",
		fmt.Sprintf("search %q (%d hits):\n%s", query, len(hits), text))
	d.audit(ctx, j.ID, map[string]any{
		"event": "observation_search", "query": query, "hits": len(hits),
		"step": step, "max_steps": max,
	})
}
