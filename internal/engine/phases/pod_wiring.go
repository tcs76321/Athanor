package phases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/toolenvelope"
)

// M2-T4 sub-step methods for the code archetype. These run
// inside the existing `synthesizing` phase, after the LLM has
// produced the proposal and the engine has persisted the final
// artifact. They are gated on `code` archetype: text, document,
// data, and media skip them and the M1 walking skeleton takes
// over (compare → complete).
//
// runCodeInPod dispatches one candidate's code to the Job Pod's
// execute_code route. Steps:
//  1. The caller supplies the candidate content (F4-T3: verification must
//     test *this* candidate, not whichever proposal happens to be latest).
//  2. Call d.runner().RunCode with the candidate. A nil runner short-circuits to
//     a recorded-but-skipped sub-step.
//  3. Persist the result as a new code artifact (the audit log of "what the
//     pod did" — exit code, stdout, stderr, duration).
//  4. Append an EventLog entry `code_executed`.
//
// It reports whether the candidate was actually materialized in the pod. A
// tool-envelope refusal is a soft skip, not a test run: the caller must not run
// the test command against a work tree that does not contain this candidate.
func (d *Deps) runCodeInPod(ctx context.Context, j job.Job, p project.Project, t project.Task, code string) (bool, error) {
	capability := project.CapabilityFor(p, t)
	if d.runner() == nil {
		d.audit(ctx, j.ID, map[string]any{
			"event":     "code_executed",
			"skipped":   true,
			"reason":    "no ToolRunner wired (M1 dev mode)",
			"archetype": capability,
		})
		return false, nil
	}

	// ADR-0065: a code candidate may be a multi-file tree. A single
	// solution.py keeps the historical write-and-run shorthand; anything else
	// is staged as a tree for the test command to exercise. The language comes
	// from the planner/repository, not an assumed Python.
	language := d.languageFor(ctx, j, p, t)
	files, ferr := candidateFiles(code)
	if ferr != nil {
		return false, fmt.Errorf("parsing code candidate tree: %w", ferr)
	}
	// A candidate must never be able to weaken the tests that decide
	// acceptance. Filter harness paths before staging anything: a model may
	// emit its own tests, conftest, pytest configuration, manifests, or a
	// Makefile, but those files are not implementation and are ignored.
	implementation, harnessFiles := toolenvelope.SplitHarnessFiles(files)
	if len(harnessFiles) > 0 {
		for _, f := range harnessFiles {
			d.audit(ctx, j.ID, map[string]any{
				"event": "harness_path_ignored", "path": f.Path,
				"reason": "candidate tried to modify the verification harness",
			})
		}
		files = implementation
	}
	if len(files) == 0 {
		d.audit(ctx, j.ID, map[string]any{
			"event":  "candidate_harness_only",
			"reason": "candidate contained no implementation files",
		})
		return false, nil
	}
	// A single-file Python candidate is staged under the module name its test
	// command imports (d.g. `from exprlang import …` → exprlang.py). The
	// historical solution.py shorthand is only correct when the test itself
	// imports solution. This is a harness-naming fix, not a corpus edit: the
	// task still has to produce a correct module. Non-Python languages use
	// their conventional single-file name and are staged as a tree; the test
	// command is the executor.
	if len(files) == 1 && files[0].Path == "solution.py" {
		if language == project.LanguagePython {
			if name := declaredCandidatePath(p, candidateModuleName(p.TestCommand())); name != "" {
				files[0].Path = name
			}
		} else {
			files[0].Path = project.CandidateFileName(language)
		}
	}
	// ADR-0065: overlay the candidate on the task's fixture tree so the test
	// command runs against the merged project, not the candidate alone.
	if fx := p.Execution.FixturePath; fx != "" {
		root := fixtureRootFor(p)
		if root == "" {
			return false, fmt.Errorf("fixture %s has no approved root (set execution.fixture_root or repository_path)", fx)
		}
		base, berr := readFixtureTree(fx, root)
		if berr != nil {
			return false, fmt.Errorf("reading fixture: %w", berr)
		}
		files = overlayFiles(base, files)
	}
	var req toolenvelope.ExecuteRequest
	if len(files) == 1 && files[0].Path == "solution.py" && language == project.LanguagePython {
		req = toolenvelope.ExecuteRequest{Language: project.LanguagePython, Code: normalizeCode(files[0].Content)}
	} else {
		req = toolenvelope.ExecuteRequest{Language: language, Files: files}
	}
	start := time.Now()
	res, err := d.runner().RunCode(ctx, j.ID, req)
	if err != nil {
		if errors.Is(err, toolenvelope.ErrToolDisallowed) {
			d.audit(ctx, j.ID, map[string]any{
				"event":     "code_executed",
				"skipped":   true,
				"reason":    "execute_code not in job envelope",
				"archetype": capability,
			})
			return false, nil
		}
		d.audit(ctx, j.ID, map[string]any{
			"event":  "code_executed",
			"error":  err.Error(),
			"detail": "runner returned non-disallowed error",
		})
		return false, fmt.Errorf("executing code in pod: %w", err)
	}
	_ = start
	d.recordToolResult(ctx, j, p, t, string(llm.PhaseEvaluating), "execute_code", "", 0, res, nil)

	if _, err := d.Artifacts.CreateDraftFor(ctx, p.ID, t.ID, j.ID, artifact.KindCode, jsonMarshalExecuteResult(res)); err != nil {
		return false, fmt.Errorf("persisting code execution artifact: %w", err)
	}
	d.audit(ctx, j.ID, map[string]any{
		"event":       "code_executed",
		"exit_code":   res.ExitCode,
		"duration_ms": res.DurationMS,
		"stdout_len":  len(res.Stdout),
		"stderr_len":  len(res.Stderr),
		"archetype":   capability,
	})
	slog.Debug("engine: code executed in pod", "job", j.ID, "exit_code", res.ExitCode, "duration_ms", res.DurationMS)
	return true, nil
}

// The sub-step is intentionally a *sub-state* (logged in the
// EventLog, not the jobs.state column) so we do not have to
// modify the §8.1 state machine and its tests. M3-T2 (ADR-0014)
// lives in `phaseEvaluate.evaluateCandidate` — the §13.1
// Phase 3 sequence is now: per-candidate code-exec + test-run
// + LLM verdict, all in `evaluating`.
//
// candidateFiles turns a code candidate's raw output into a file tree
// (ADR-0065): `=== FILE: path ===` blocks become multiple files; a stored
// JSON manifest is decoded; anything else is a single solution.py. Pure.
func candidateFiles(content string) ([]toolenvelope.File, error) {
	return toolenvelope.CandidateFiles(content)
}

// declaredCandidatePath returns the explicit solution filename when the
// project declares one, falling back to the module name inferred from the test
// command. The declared path is repository-relative and may live in a
// subdirectory; absolute paths and traversal are refused rather than trusted.
func declaredCandidatePath(p project.Project, inferred string) string {
	declared := strings.TrimSpace(p.Execution.SolutionFile)
	if declared == "" {
		return inferred
	}
	clean := path.Clean(strings.ReplaceAll(declared, "\\", "/"))
	if clean == "." || clean == ".." || path.IsAbs(clean) || strings.HasPrefix(clean, "../") {
		return inferred
	}
	return clean
}

// candidateModuleName infers the file name a single-file code candidate should
// be staged under from the test command. `from exprlang import evaluate` means
// exprlang.py; `import solution` means solution.py. A dotted module path or a
// command with no import stays solution.py. The inference is deliberately
// conservative: a wrong name should fall back, not invent a package layout.
func candidateModuleName(testCommand string) string {
	// `from <module> import …` is the strongest signal; it appears in the
	// sqlite/interpreter/merge tasks whose tests import a named module.
	if i := strings.Index(testCommand, "from "); i >= 0 {
		rest := testCommand[i+len("from "):]
		if j := strings.Index(rest, " import"); j > 0 {
			mod := strings.TrimSpace(rest[:j])
			if isPlainModule(mod) {
				return mod + ".py"
			}
			// A dotted module needs a package layout the engine does not
			// invent; fall back to solution.py rather than misnaming it.
			return ""
		}
	}
	// A bare `import <module>` is the next signal. Multi-import lines
	// (`import sqlite3, tempfile`) are skipped because the first token is a
	// standard library and the candidate is usually imported explicitly later.
	if i := strings.Index(testCommand, "import "); i >= 0 {
		rest := testCommand[i+len("import "):]
		end := len(rest)
		for k, r := range rest {
			if r == ' ' || r == ',' || r == ';' || r == '\n' || r == '\'' || r == '"' {
				end = k
				break
			}
		}
		mod := strings.TrimSpace(rest[:end])
		if isPlainModule(mod) && !strings.ContainsAny(rest[end:], ",") {
			return mod + ".py"
		}
	}
	return ""
}

// isPlainModule reports whether s is a single Python identifier, not a dotted
// path or a standard-library-looking multi-import token.
func isPlainModule(s string) bool {
	if s == "" || strings.Contains(s, ".") {
		return false
	}
	for i, r := range s {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			continue
		}
		if i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// normalizeCode unwraps a single markdown code fence if the model wrapped the
// source in one. The Job Pod materializes the text as `/tmp/solution.py` and
// imports it, so a leading ```python fence is a syntax error. This is a
// belt-and-suspenders fix: the code-archetype prompt asks for raw source, but
// the first post-F4 micro run showed a 9B model ignoring the instruction.
func normalizeCode(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "```") {
		return s
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return s
	}
	lines = lines[1:] // drop the opening fence (and any language tag)
	end := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) == "```" {
			end = i
			break
		}
	}
	return strings.Join(lines[:end], "\n")
}

// jsonMarshalExecuteResult serializes an ExecuteResult to JSON
// bytes by hand. The struct is four primitive fields; pulling
// in encoding/json for this one callsite would inflate the
// import graph. The encoding is unambiguous JSON; if the
// ExecuteResult shape gains a field, this function must be
// updated.
func jsonMarshalExecuteResult(r toolenvelope.ExecuteResult) []byte {
	return fmt.Appendf(nil,
		`{"exit_code":%d,"stdout":%s,"stderr":%s,"duration_ms":%d}`,
		r.ExitCode, jsonString(r.Stdout), jsonString(r.Stderr), r.DurationMS)
}

// jsonString returns a JSON string literal (including the
// surrounding quotes) for s. The implementation escapes the
// characters that JSON requires: backslash, double quote, and
// the C0 control bytes. Other characters are passed through
// verbatim — ExecuteResult's strings are user-controlled (the
// LLM's output and the pod's stdout/stderr) so a malformed
// JSON would surface in the artifact's binary content, not
// corrupt the daemon.
func jsonString(s string) string {
	var b []byte
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\', '"':
			b = append(b, '\\', c)
		case '\n':
			b = append(b, '\\', 'n')
		case '\r':
			b = append(b, '\\', 'r')
		case '\t':
			b = append(b, '\\', 't')
		default:
			if c < 0x20 {
				// C0 control byte: emit \u00XX.
				const hex = "0123456789abcdef"
				b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xF])
			} else {
				b = append(b, c)
			}
		}
	}
	b = append(b, '"')
	return string(b)
}
