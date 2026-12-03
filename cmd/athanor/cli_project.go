package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/workspace"
)

type projectCreateResult struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	TaskID       string       `json:"task_id"`
	JobID        string       `json:"job_id"`
	Index        *indexResult `json:"index,omitempty"`
	IndexWarning string       `json:"index_warning,omitempty"`
}

func runProject(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return fmt.Errorf("usage: athanor project create -goal \"...\" [-new [-language python] [-repo PATH]] [-guided]")
	}
	fs := flag.NewFlagSet("project create", flag.ContinueOnError)
	name := fs.String("name", "", "project name (optional; derived from the goal)")
	newRepo := fs.Bool("new", false, "create and scaffold a new repository before the project")
	language := fs.String("language", "python", "new-repository language (python)")
	archetype := fs.String("archetype", "", "deprecated compatibility override; normally inferred (code|data|document|text|media)")
	goal := fs.String("goal", "", "project goal, 3-500 characters (required)")
	priority := fs.String("priority", "", "project priority: critical|high|medium|low (default medium)")
	repo := fs.String("repo", "", "repository root the indexer walks (optional)")
	boundaries := fs.String("boundaries", "", "hard limits and exclusions (optional, one per line)")
	sources := fs.String("sources", "", "sources the project may read (optional, separated by ';')")
	onRamp := fs.String("onramp", "", "direct or explore (optional; inferred when empty)")
	guided := fs.Bool("guided", false, "create metadata only and continue in guided intake")
	testCmd := fs.String("test-command", "", "advanced override; normally detected from the repository")
	buildCmd := fs.String("build-command", "", "override the build command (optional)")
	dataSchema := fs.String("data-schema", "", "JSON Schema a data candidate must validate against (optional)")
	checksJSON := fs.String("checks", "", "declared structural checks for text/document, as a JSON object (optional)")
	fixturePath := fs.String("fixture-path", "", "immutable starter tree shown to the model (optional)")
	fixtureRoot := fs.String("fixture-root", "", "containment root for -fixture-path (defaults to the repository)")
	var criteria criteriaFlag
	fs.Var(&criteria, "criteria", "acceptance criteria for the first task on the direct path, separated by ';'")
	addr := fs.String("addr", defaultAddr, "daemon address")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *goal == "" {
		return fmt.Errorf("-goal is required")
	}
	if *newRepo {
		if strings.TrimSpace(*repo) == "" {
			base := strings.TrimSpace(*name)
			if base == "" {
				base = *goal
			}
			repos := defaultReposDir()
			if repos == "" {
				return fmt.Errorf("-new could not resolve the repositories directory; pass -repo with an absolute path")
			}
			*repo = filepath.Join(repos, workspace.Slug(base))
		}
		if err := os.MkdirAll(filepath.Dir(*repo), 0o755); err != nil {
			return fmt.Errorf("creating the repositories directory: %w", err)
		}
		res, err := workspace.Create(context.Background(), gitClient{}, workspace.Options{
			Path: *repo, Name: *name, Goal: *goal,
			Language: *language, TestCommand: *testCmd,
		})
		if err != nil {
			return err
		}
		*repo = res.Path
		if *testCmd == "" {
			*testCmd = res.TestCommand
		}
		fmt.Printf("created %s repository at %s (baseline: %s)\n", res.Language, res.Path, res.TestCommand)
	}
	body := map[string]any{
		"name": *name, "goal": *goal,
		"repository_path": *repo, "boundaries": *boundaries,
		"sources": splitList(*sources), "onramp": *onRamp,
		"start": !*guided,
	}
	if !*guided {
		body["acceptance_criteria"] = criteria
	}
	if *priority != "" {
		body["priority"] = *priority
	}
	if *archetype != "" {
		body["archetype"] = *archetype
	}
	if *testCmd != "" || *buildCmd != "" || *dataSchema != "" || *checksJSON != "" ||
		*fixturePath != "" || *fixtureRoot != "" {
		ex := map[string]any{}
		if *testCmd != "" {
			ex["test_command"] = *testCmd
		}
		if *buildCmd != "" {
			ex["build_command"] = *buildCmd
		}
		if *fixturePath != "" {
			ex["fixture_path"] = *fixturePath
		}
		if *fixtureRoot != "" {
			ex["fixture_root"] = *fixtureRoot
		}
		if *dataSchema != "" {
			ex["data_schema"] = *dataSchema
		}
		if *checksJSON != "" {
			var c map[string]any
			if err := json.Unmarshal([]byte(*checksJSON), &c); err != nil {
				return fmt.Errorf("invalid -checks JSON: %w", err)
			}
			ex["checks"] = c
		}
		body["execution"] = ex
	}
	if *repo != "" {
		fmt.Println("indexing the repository (bounded first pass) before the first job...")
	}
	var out projectCreateResult
	if err := apiCall(http.MethodPost, *addr+"/projects", body, &out); err != nil {
		return err
	}
	if out.TaskID != "" {
		fmt.Printf("project %s created (task %s)\n", out.ID, out.TaskID)
	} else {
		fmt.Printf("project %s created\n", out.ID)
	}
	if out.Index != nil {
		fmt.Printf("repository pre-index: %d indexed, %d skipped, %d chunks, %d summaries (%d failed)\n",
			out.Index.Indexed, out.Index.Skipped, out.Index.Chunks, out.Index.Summarized, out.Index.Failed)
	}
	if out.IndexWarning != "" {
		fmt.Printf("warning: %s\n", out.IndexWarning)
	}
	if *guided {
		fmt.Printf("continue in the browser:\n  %s/ui/projects/%s/onboarding\n", *addr, out.ID)
		return nil
	}
	if out.JobID != "" {
		fmt.Printf("job %s started — watch it with:\n  athanor job watch -job %s\n", out.JobID, out.JobID)
		fmt.Printf("add another goal with:\n  athanor goal submit -project %s -goal \"...\"\n", out.ID)
		return nil
	}
	fmt.Printf("submit a goal with:\n  athanor goal submit -project %s -goal \"...\"\n", out.ID)
	return nil
}

func splitList(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ";") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

type goalSubmitResult struct {
	TaskID  string   `json:"task_id"`
	JobID   string   `json:"job_id"`
	GoalID  string   `json:"goal_id"`
	Persona string   `json:"persona"`
	TaskIDs []string `json:"task_ids"`
	JobIDs  []string `json:"job_ids"`
}

func runGoal(args []string) error {
	if len(args) > 0 && args[0] == "decompose" {
		return runGoalDecompose(args[1:])
	}
	if len(args) == 0 || args[0] != "submit" {
		return fmt.Errorf("usage: athanor goal submit|decompose -project ID -goal \"...\"")
	}
	fs := flag.NewFlagSet("goal submit", flag.ContinueOnError)
	projectID := fs.String("project", "", "project id (required)")
	goal := fs.String("goal", "", "goal text, 3-500 characters (required)")
	var criteria criteriaFlag
	fs.Var(&criteria, "criteria", "acceptance criteria, separated by ';'")
	addr := fs.String("addr", defaultAddr, "daemon address")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *projectID == "" || *goal == "" {
		return fmt.Errorf("-project and -goal are required")
	}
	var out goalSubmitResult
	if err := apiCall(http.MethodPost, *addr+"/projects/"+*projectID+"/goals", map[string]any{
		"goal": *goal, "acceptance_criteria": criteria,
	}, &out); err != nil {
		return err
	}
	if len(out.JobIDs) > 0 {
		fmt.Printf("goal %s decomposed into %d task(s) with the %s persona; scheduled %d job(s):\n",
			out.GoalID, len(out.TaskIDs), out.Persona, len(out.JobIDs))
		for _, id := range out.JobIDs {
			fmt.Printf("  %s\n", id)
		}
		return nil
	}
	fmt.Printf("goal submitted: job %s (task %s)\nWatch with:\n  athanor job watch -job %s\n", out.JobID, out.TaskID, out.JobID)
	return nil
}

type jobStatus struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	PausedFrom string `json:"paused_from"`
	ArtifactID string `json:"artifact_id"`
}

type jobEvent struct {
	ID       int64     `json:"id"`
	TS       time.Time `json:"ts"`
	Category string    `json:"category"`
	Data     string    `json:"data"`
}

type jobEventsResponse struct {
	Events []jobEvent `json:"events"`
}

// formatJobEvent renders one audit row as a compact line. The raw JSON stays
// available through the API; this is the human-readable watch surface.
func formatJobEvent(ev jobEvent) string {
	var d map[string]any
	if json.Unmarshal([]byte(ev.Data), &d) != nil {
		return fmt.Sprintf("%s %s", ev.TS.Format("15:04:05"), ev.Data)
	}
	name, _ := d["event"].(string)
	if name == "" {
		name = ev.Category
	}
	keys := []string{"phase", "to", "winner", "passed", "score", "reason", "error",
		"model", "prompt_tokens", "completion_tokens", "decision", "unit", "iter"}
	parts := make([]string, 0, 4)
	for _, k := range keys {
		v, ok := d[k]
		if !ok || v == nil || v == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		if len(parts) == 4 {
			break
		}
	}
	line := ev.TS.Format("15:04:05") + " " + name
	if len(parts) > 0 {
		line += " · " + strings.Join(parts, " · ")
	}
	return line
}

// runJob polls a job until it reaches a terminal state (or the watch
// timeout), printing each state transition and (by default) new audit events,
// then the final artifact.
func runJob(args []string) error {
	if len(args) == 0 || args[0] != "watch" {
		return fmt.Errorf("usage: athanor job watch -job ID")
	}
	fs := flag.NewFlagSet("job watch", flag.ContinueOnError)
	jobID := fs.String("job", "", "job id (required)")
	timeout := fs.Duration("timeout", 10*time.Minute, "give up after this long")
	addr := fs.String("addr", defaultAddr, "daemon address")
	showEvents := fs.Bool("events", true, "print new audit events as they arrive")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *jobID == "" {
		return fmt.Errorf("-job is required")
	}

	deadline := time.Now().Add(*timeout)
	lastState := ""
	var lastEventID int64
	for {
		var status jobStatus
		if err := apiCall(http.MethodGet, *addr+"/jobs/"+*jobID, nil, &status); err != nil {
			return err
		}
		if *showEvents {
			var evs jobEventsResponse
			path := fmt.Sprintf("%s/jobs/%s/events?after_id=%d", *addr, *jobID, lastEventID)
			if err := apiCall(http.MethodGet, path, nil, &evs); err == nil {
				for _, ev := range evs.Events {
					fmt.Println(formatJobEvent(ev))
					if ev.ID > lastEventID {
						lastEventID = ev.ID
					}
				}
			}
		}
		if status.State != lastState {
			fmt.Printf("%s\n", status.State)
			lastState = status.State
		}
		switch status.State {
		case "completed":
			if status.ArtifactID != "" {
				fmt.Printf("artifact: %s\n", status.ArtifactID)
			}
			return nil
		case "failed":
			fmt.Println("see the event log: GET /jobs/" + *jobID + "/events")
			return fmt.Errorf("job failed")
		case "cancelled":
			return nil
		case "paused":
			fmt.Printf("job paused (from %s) — see the daemon log for the reason\n", status.PausedFrom)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("watch timed out after %v (job is still %s)", timeout, status.State)
		}
		time.Sleep(500 * time.Millisecond)
	}
}
