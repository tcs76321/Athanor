package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/budget"
	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/evaluation"
	"github.com/tcs76321/athanor/internal/llm"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/internal/strategy"
)

// --- events inspector ---

type eventView struct {
	ID        int64
	TS        time.Time
	Category  string
	Level     string
	ProjectID string
	JobID     string
	DataJSON  string
	Name      string
	Summary   string
}

func views(events []store.EventRecord) []eventView {
	out := make([]eventView, 0, len(events))
	for _, e := range events {
		out = append(out, eventView{
			ID: e.ID, TS: e.TS, Category: e.Category, Level: e.Level,
			ProjectID: e.ProjectID, JobID: e.JobID, DataJSON: e.DataJSON,
			Name: eventName(e.DataJSON), Summary: prettyEvent(e.DataJSON),
		})
	}
	return out
}

func eventName(raw string) string {
	var d struct {
		Event string `json:"event"`
	}
	if json.Unmarshal([]byte(raw), &d) == nil && d.Event != "" {
		return d.Event
	}
	return "event"
}

func (u *UI) handleEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.EventFilter{
		Category: q.Get("category"), JobID: q.Get("job"), ProjectID: q.Get("project"),
		Level: q.Get("level"), Query: q.Get("q"), Desc: true, Limit: 100,
	}
	if before, _ := strconv.ParseInt(q.Get("before"), 10, 64); before > 0 {
		f.BeforeID = before
	}
	events, err := u.deps.Store.QueryEvents(r.Context(), f)
	if err != nil {
		u.fail(w, err)
		return
	}
	nextURL := ""
	if len(events) == f.Limit {
		vals := r.URL.Query()
		vals.Set("before", strconv.FormatInt(events[len(events)-1].ID, 10))
		nextURL = "/ui/events?" + vals.Encode()
	}
	u.render(w, "Events", eventsBody, map[string]any{
		"Events": views(events), "NextURL": nextURL, "Filter": q,
		"Categories": u.eventCategories(r.Context()), "Tab": "events",
	})
}

func (u *UI) eventCategories(ctx context.Context) []string {
	// The event category set is closed and owned by config. Deriving it from
	// DISTINCT over an unbounded append-only table made every events page scan
	// the whole log for a list that cannot change.
	return append([]string(nil), config.Categories...)
}

// --- artifact index ---

func (u *UI) handleArtifactIndex(w http.ResponseWriter, r *http.Request) {
	arts, err := u.deps.Artifacts.ListRecent(r.Context(), 200)
	if err != nil {
		u.fail(w, err)
		return
	}
	filter := r.URL.Query().Get("filter")
	if filter == "" {
		filter = "deliverables"
	}
	filtered := make([]artifact.Artifact, 0, len(arts))
	for _, a := range arts {
		switch filter {
		case "deliverables":
			if a.Status == artifact.StatusAccepted || a.Status == artifact.StatusSuperseded {
				filtered = append(filtered, a)
			}
		case "candidates":
			if a.Status == artifact.StatusDraft || a.Status == artifact.StatusCandidate {
				filtered = append(filtered, a)
			}
		case "rejected":
			if a.Status == artifact.StatusRejected || a.Status == artifact.StatusQuarantine {
				filtered = append(filtered, a)
			}
		default:
			filtered = append(filtered, a)
		}
	}
	names := map[string]string{}
	for _, a := range filtered {
		u.addProjectName(r.Context(), names, a.ProjectID)
	}
	u.render(w, "Artifacts", artifactIndexBody, map[string]any{
		"Artifacts": filtered, "ProjectNames": names, "Tab": "artifacts", "Filter": filter,
	})
}

// --- job trace ---

type traceModelCall struct {
	Phase, Persona, Model, Think  string
	Prompt, Completion, Reasoning int
	Temperature                   float64
	MaxTokens, BudgetSec          int
	PromptMessages                []llm.Message
	Response, Thinking            string
}

type traceUnit struct {
	ID, Goal, Mode, Reason, Falsifier string
}

type traceCheck struct {
	TS, Name, Summary, DataJSON string
	Passed                      string
}

func (u *UI) handleTrace(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	j, err := u.deps.Jobs.Get(ctx, id)
	if err != nil {
		u.fail(w, err)
		return
	}
	p, _ := u.deps.Projects.Get(ctx, j.ProjectID)
	arts, _ := u.deps.Artifacts.ListByJob(ctx, id)
	var evals []evaluation.Record
	if u.deps.Eval != nil {
		evals, _ = u.deps.Eval.ListByJob(ctx, id)
	}
	var profile strategy.Profile
	var outcome strategy.Outcome
	hasOutcome := false
	if u.deps.Strategy != nil {
		profile, _ = u.deps.Strategy.GetProfileByJob(ctx, id)
		if o, err := u.deps.Strategy.GetOutcomeByJob(ctx, id); err == nil {
			outcome, hasOutcome = o, true
		}
	}
	var notes []string
	if u.deps.Interruptions != nil {
		if ns, err := u.deps.Interruptions.List(ctx, id); err == nil {
			for _, n := range ns {
				notes = append(notes, n.Status+": "+n.Text)
			}
		}
	}
	events, err := u.deps.Store.QueryEvents(ctx, store.EventFilter{JobID: id, Limit: 5000})
	if err != nil {
		u.fail(w, err)
		return
	}
	views := views(events)
	var calls []traceModelCall
	var contextEvents []eventView
	var checks []traceCheck
	var units []traceUnit
	totalTokens := 0
	for _, e := range views {
		switch e.Name {
		case "llm_call":
			c := parseModelCall(e)
			totalTokens += c.Prompt + c.Completion
			calls = append(calls, c)
		case "task_analysis":
			units = parseUnits(e.DataJSON)
		}
		switch e.Name {
		case "kv_cache_assembled", "kv_cache_pressure", "kv_cache_evicted",
			"context_floor_violation", "memory_injected", "memory_compacted",
			"chunks_stored", "active_chunk_swapped", "chunk_swapped",
			"dormant_index_sourced", "repo_preindex", "working_set_injected":
			contextEvents = append(contextEvents, e)
		case "verification", "tests_ran", "code_executed", "lint_run_failed",
			"hallucinated_path", "research_fetch", "reader_mode_applied",
			"reader_mode_rejected", "pod_log":
			checks = append(checks, traceCheck{
				TS: e.TS.Format("15:04:05"), Name: e.Name, Summary: e.Summary,
				DataJSON: e.DataJSON, Passed: parsePassed(e.DataJSON),
			})
		}
	}
	traceEvents := views
	if len(traceEvents) > 300 {
		traceEvents = traceEvents[len(traceEvents)-300:]
	}
	actions, err := u.read().ListActions(ctx, id)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Trace "+id, traceBody, map[string]any{
		"Job": j, "Project": p, "Artifacts": arts, "Evals": evals,
		"Profile": profile, "Outcome": outcome, "HasOutcome": hasOutcome,
		"Calls": calls, "Events": traceEvents, "ContextEvents": contextEvents,
		"Notes": notes, "Units": units, "Tab": "events",
		"EventCount": len(views), "TotalTokens": totalTokens,
		"Capture": u.deps.Config != nil && u.deps.Config.Logging.CaptureLLMPayloads,
		"Actions": actions, "Checks": checks,
	})
}

func parseModelCall(e eventView) traceModelCall {
	var d struct {
		Phase, Persona, Model         string
		Prompt, Completion, Reasoning int
		Temperature                   float64
		MaxTokens, BudgetSec          int
		Think                         any
		PromptMessages                []llm.Message `json:"prompt_messages"`
		Response, Thinking            string
	}
	_ = json.Unmarshal([]byte(e.DataJSON), &d)
	think := "off"
	switch v := d.Think.(type) {
	case string:
		think = v
	case bool:
		if v {
			think = "on"
		}
	}
	return traceModelCall{
		Phase: d.Phase, Persona: d.Persona, Model: d.Model, Think: think,
		Prompt: d.Prompt, Completion: d.Completion, Reasoning: d.Reasoning,
		Temperature: d.Temperature, MaxTokens: d.MaxTokens, BudgetSec: d.BudgetSec,
		PromptMessages: d.PromptMessages, Response: d.Response, Thinking: d.Thinking,
	}
}

func parseUnits(raw string) []traceUnit {
	var d struct {
		Units []traceUnit `json:"units_detail"`
	}
	_ = json.Unmarshal([]byte(raw), &d)
	return d.Units
}

// parsePassed renders a boolean `passed` field when the event carries one.
func parsePassed(raw string) string {
	var d struct {
		Passed *bool `json:"passed"`
	}
	if json.Unmarshal([]byte(raw), &d) != nil || d.Passed == nil {
		return ""
	}
	if *d.Passed {
		return "pass"
	}
	return "fail"
}

// --- memory inspector ---

func (u *UI) handleMemory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	read := u.read()
	compacted, err := read.ListCompacted(ctx, 50)
	if err != nil {
		u.fail(w, err)
		return
	}
	chunks, err := read.ListChunks(ctx, 50)
	if err != nil {
		u.fail(w, err)
		return
	}
	dormant, err := read.ListDormant(ctx, 50)
	if err != nil {
		u.fail(w, err)
		return
	}
	embeddings, err := read.ListEmbeddings(ctx, 25)
	if err != nil {
		u.fail(w, err)
		return
	}
	sources, err := read.ListSources(ctx, 25)
	if err != nil {
		u.fail(w, err)
		return
	}
	active, err := read.ListActive(ctx, 25)
	if err != nil {
		u.fail(w, err)
		return
	}
	counts, err := read.MemoryCounts(ctx)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Memory", memoryBody, map[string]any{
		"Compacted": compacted, "Chunks": chunks, "Dormant": dormant, "Counts": counts,
		"Embeddings": embeddings, "Sources": sources, "Active": active, "Tab": "memory",
	})
}

func (u *UI) handleCompacted(w http.ResponseWriter, r *http.Request) {
	c, err := u.read().GetCompacted(r.Context(), r.PathValue("id"))
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Compacted memory", memoryDetailBody, map[string]any{
		"Title": c.ID, "Kind": "compacted", "Content": c.Content,
		"Meta": map[string]any{
			"kind": c.Kind, "profile_type": c.ProfileType, "persona": c.Persona,
			"project_id": c.ProjectID, "job_id": c.JobID,
			"source_bytes": c.SourceBytes, "compacted_bytes": c.CompactedBytes,
			"created_at": c.CreatedAt,
		},
	})
}

func (u *UI) handleChunk(w http.ResponseWriter, r *http.Request) {
	c, err := u.read().GetChunk(r.Context(), r.PathValue("id"))
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Context chunk", memoryDetailBody, map[string]any{
		"Title": c.SourceRelpath, "Kind": "chunk", "Content": string(c.Content),
		"Meta": map[string]any{
			"source": c.SourceRelpath, "kind": c.Kind, "project_id": c.ProjectID,
			"line_start": c.LineStart, "line_end": c.LineEnd, "bytes": c.Bytes,
			"created_at": c.CreatedAt,
		},
	})
}

// --- daydream ---

func (u *UI) handleDaydream(w http.ResponseWriter, r *http.Request) {
	rows, err := u.read().ListDaydream(r.Context(), 50)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Daydream", daydreamBody, map[string]any{"Logs": rows, "Tab": "daydream"})
}

// --- runtime ---

type personaRow struct {
	Role, Model, Family string
	ContextTarget       int
}

func (u *UI) handleRuntime(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var personas []personaRow
	if u.deps.Config != nil {
		for _, name := range []string{"wide", "tall", "main", "security", "alternative"} {
			if pc, ok := u.deps.Config.Personas.Role(name); ok {
				personas = append(personas, personaRow{
					Role: name, Model: pc.Model, Family: pc.Family, ContextTarget: pc.ContextTarget,
				})
			}
		}
	}
	var bstatus budget.Status
	hasBudget := false
	if u.deps.Config != nil {
		s := u.deps.Config.BudgetSettings()
		if s.Enabled() {
			if win, err := budget.WindowFor(time.Now(), s); err == nil {
				if st, err := budget.New(u.deps.Store.ReadDB()).Status(ctx, win, s); err == nil {
					bstatus, hasBudget = st, true
				}
			}
		}
	}
	read := u.read()
	alarms, err := read.ListAlarms(ctx, 25, false)
	if err != nil {
		u.fail(w, err)
		return
	}
	decisions, err := read.ListDecisions(ctx, 25)
	if err != nil {
		u.fail(w, err)
		return
	}
	quarantine, err := read.ListQuarantine(ctx, 25)
	if err != nil {
		u.fail(w, err)
		return
	}
	counts, err := read.RuntimeCounts(ctx)
	if err != nil {
		u.fail(w, err)
		return
	}
	state, err := read.ListState(ctx, 100)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.render(w, "Runtime", runtimeBody, map[string]any{
		"Personas": personas, "Budget": bstatus, "HasBudget": hasBudget,
		"Alarms": alarms, "Decisions": decisions, "Counts": counts,
		"State": state, "Quarantine": quarantine, "Config": u.deps.Config,
		"ConfigPath": configPath(u.deps.Config), "Tab": "runtime",
		"Capacity": u.capacityView(),
	})
}

func configPath(c *config.Config) string {
	if c == nil {
		return ""
	}
	return c.SourcePath
}
