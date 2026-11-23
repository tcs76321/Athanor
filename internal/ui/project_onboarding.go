package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/discovery"
	"github.com/tcs76321/athanor/internal/gateway"
	"github.com/tcs76321/athanor/internal/hitl"
	"github.com/tcs76321/athanor/internal/intake"
	"github.com/tcs76321/athanor/internal/netgrant"
	"github.com/tcs76321/athanor/internal/planning"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/store"
)

// sourceStatus is the allowlist and syntax state of one source URL.
type sourceStatus struct {
	URL       string
	Host      string
	Local     bool
	Valid     bool
	Error     string
	Allowed   bool
	AllowedBy string
	ExpiresAt string
}

// sourceStatuses is the concrete helper the handlers use. Global allowlist
// entries and active project grants both count as allowed.
func (u *UI) sourceStatuses(ctx context.Context, projectID string, sources []string) []sourceStatus {
	var allow []string
	if u.deps.Config != nil {
		allow = u.deps.Config.Network.AllowList
	}
	var grants []netgrant.Grant
	if projectID != "" && u.deps.Store != nil {
		if list, err := netgrant.NewRepo(u.deps.Store).ActiveForProject(ctx, projectID, time.Now()); err == nil {
			grants = list
		}
	}
	return sourceStatusesWithPolicy(sources, allow, grants)
}

// sourceStatusesForConfig is retained for pages that have no project scope
// (for example a preview before creation). It checks the global allowlist.
func (u *UI) sourceStatusesForConfig(sources []string) []sourceStatus {
	var allow []string
	if u.deps.Config != nil {
		allow = u.deps.Config.Network.AllowList
	}
	return sourceStatusesWithPolicy(sources, allow, nil)
}

func sourceStatusesWithPolicy(sources, allow []string, grants []netgrant.Grant) []sourceStatus {
	out := make([]sourceStatus, 0, len(sources))
	now := time.Now()
	for _, raw := range sources {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		st := sourceStatus{URL: raw}
		src, err := project.ParseSource(raw)
		if err != nil {
			st.Error = err.Error()
			out = append(out, st)
			continue
		}
		st.Valid = true
		st.URL = src.URL
		st.Host = src.Host
		st.Local = src.Local
		if src.Local {
			st.Allowed = true
			st.AllowedBy = "local source file"
			out = append(out, st)
			continue
		}
		if hostAllowed(src.Host, allow) {
			st.Allowed = true
			st.AllowedBy = "global allowlist"
			out = append(out, st)
			continue
		}
		u, _ := url.Parse(src.URL)
		for _, g := range grants {
			var expiry time.Time
			if g.ExpiresAt != nil {
				expiry = *g.ExpiresAt
			}
			if (gateway.Grant{Scheme: g.Scheme, Host: g.Host, PathPrefix: g.PathPrefix, ExpiresAt: expiry}).Matches(u, now) {
				st.Allowed = true
				st.AllowedBy = "project grant"
				if g.ExpiresAt != nil {
					st.ExpiresAt = g.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
				}
				break
			}
		}
		out = append(out, st)
	}
	return out
}

// hostAllowed applies the gateway's suffix-match rule with an explicit dot
// boundary, so "wikipedia.org" does not allow "evilwikipedia.org".
func hostAllowed(host string, allow []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, entry := range allow {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if host == entry || strings.HasSuffix(host, "."+entry) {
			return true
		}
	}
	return false
}

func (u *UI) handleProjectOnboarding(w http.ResponseWriter, r *http.Request) {
	u.renderOnboarding(w, r, http.StatusOK, "")
}

// renderOnboarding renders the intake page, optionally with an action error.
// Keeping the submitted intent in the project row means a failed Generate
// still leaves the operator's work intact.
func (u *UI) renderOnboarding(w http.ResponseWriter, r *http.Request, status int, actionError string) {
	if u.deps.Intake == nil {
		u.fail(w, fmt.Errorf("guided intake is not configured"))
		return
	}
	st, err := u.deps.Intake.State(r.Context(), r.PathValue("id"))
	if err != nil {
		u.fail(w, err)
		return
	}
	selected := selectedOption(st)
	planPreview := ""
	if selected != nil {
		previewProject := st.Project
		allowed := make([]string, 0, len(previewProject.Sources))
		for _, s := range u.sourceStatuses(r.Context(), st.Project.ID, previewProject.Sources) {
			if s.Allowed {
				allowed = append(allowed, s.URL)
			}
		}
		previewProject.Sources = allowed
		planPreview, _ = intake.BuildDeterministicPlan(previewProject, *selected)
	}
	var selectedPlan *planning.Candidate
	if st.HasPlan {
		if st.Plan.SelectedIndex >= 0 && st.Plan.SelectedIndex < len(st.Plan.Candidates) {
			selectedPlan = &st.Plan.Candidates[st.Plan.SelectedIndex]
		} else if len(st.Plan.Candidates) == 1 && st.Plan.Candidates[0].Status == "ready" {
			selectedPlan = &st.Plan.Candidates[0]
		}
	}
	var planRevisions []planning.Revision
	var planMessages []planning.EditMessage
	if selectedPlan != nil {
		planRevisions, _ = u.deps.Intake.PlanRevisions(r.Context(), selectedPlan.ID)
		planMessages, _ = u.deps.Intake.PlanMessages(r.Context(), selectedPlan.ID)
	}
	planTasks := []planning.Task{}
	if selectedPlan != nil {
		planTasks = append(planTasks, selectedPlan.Tasks...)
	}
	planTasks = append(planTasks, planning.Task{Capability: "text"})
	modelIssue, modelSetupURL, modelReady := u.intakeModelStatus(r.Context())
	sourceStatuses := u.sourceStatuses(r.Context(), st.Project.ID, st.Project.Sources)
	data := map[string]any{
		"Project": st.Project, "State": st, "Stage": string(st.Stage),
		"Selected": selected, "PlanPreview": planPreview,
		"Sources":       sourceStatuses,
		"SourcesEditor": sourceEditorView{ProjectID: st.Project.ID, Sources: sourceStatuses},
		"SelectedPlan":  selectedPlan,
		"PlanTasks":     planTasks,
		"PlanRevisions": planRevisions,
		"PlanMessages":  planMessages,
		"Capabilities":  []string{"code", "data", "document", "text", "media"},
		"Requested":     r.URL.Query().Get("requested") != "",
		"ModelIssue":    modelIssue, "ModelSetupURL": modelSetupURL, "ModelReady": modelReady,
		"ActionError": actionError, "LimitsEditor": limitsEditor(st.Project.Boundaries),
	}
	if status == http.StatusOK {
		u.render(w, "Onboarding "+st.Project.Name, projectOnboardingBody, data)
		return
	}
	u.renderStatus(w, status, "Onboarding "+st.Project.Name, projectOnboardingBody, data)
}

// intakeModelStatus tells the intake page whether direction generation and
// refinement have a usable model. It reuses the cached catalog snapshot.
func (u *UI) intakeModelStatus(ctx context.Context) (issue, setupURL string, ready bool) {
	ready = true
	if u.deps.Config == nil {
		return "", "", true
	}
	models, err := u.modelCatalog(ctx)
	if err != nil {
		return "Cannot reach Ollama. Check the inference service before generating directions.", "/ui/models", false
	}
	installed := map[string]bool{}
	for _, m := range models {
		if isChatSetupModel(m) {
			installed[baseModelName(m.Name)] = true
		}
	}
	if u.deps.Pool != nil {
		for _, p := range u.deps.Pool.Profiles() {
			if installed[baseModelName(p.Name)] {
				ready = true
			}
		}
	}
	missing := map[string]bool{}
	for _, role := range []string{"wide", "tall", "main", "security", "alternative"} {
		pc, ok := u.deps.Config.Personas.Role(role)
		if !ok || strings.TrimSpace(pc.Model) == "" {
			continue
		}
		if installed[baseModelName(pc.Model)] {
			ready = true
		} else {
			missing[pc.Model] = true
		}
	}
	if ready {
		return "", "", true
	}
	setupURL = "/ui/models"
	if !u.loadOnboarding(ctx).Completed {
		setupURL = "/ui/welcome?step=models"
	}
	if len(missing) > 0 {
		names := make([]string, 0, len(missing))
		for name := range missing {
			names = append(names, name)
		}
		sort.Strings(names)
		issue = "Configured models are not installed (" + strings.Join(names, ", ") + "). Finish the Models step first."
		return issue, setupURL, false
	}
	return "No configured chat model is installed. Finish the Models step first.", setupURL, false
}

func selectedOption(st intake.State) *discovery.Option {
	if !st.HasDirections || st.Directions.SelectedID == "" {
		return nil
	}
	for i := range st.Directions.Options {
		if st.Directions.Options[i].ID == st.Directions.SelectedID {
			return &st.Directions.Options[i]
		}
	}
	return nil
}

func (u *UI) handleProjectOnboardingPost(w http.ResponseWriter, r *http.Request) {
	if u.deps.Intake == nil {
		u.fail(w, fmt.Errorf("guided intake is not configured"))
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, fmt.Errorf("invalid form: %w", err))
		return
	}
	ctx := r.Context()
	projectID := r.PathValue("id")
	action := r.FormValue("action")
	switch action {
	case "save_intent", "discover", "save_and_plan":
		p, err := u.deps.Intake.SaveIntent(ctx, projectID, intentFromForm(r))
		if err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
		switch action {
		case "discover":
			if err := u.deps.Intake.StartDirections(ctx, projectID); err != nil {
				u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
				return
			}
		case "save_and_plan":
			mode := ""
			if p.OnRamp == project.OnRampDirect {
				mode = "single"
			}
			if err := u.deps.Intake.StartPlans(ctx, projectID, mode); err != nil {
				u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
				return
			}
		}
	case "set_onramp":
		if err := u.deps.Intake.SetOnRamp(ctx, projectID, strings.TrimSpace(r.FormValue("onramp"))); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "select":
		if err := u.deps.Intake.SelectDirection(ctx, projectID, r.FormValue("option")); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "select_directions":
		opts := r.Form["option"]
		if len(opts) == 0 {
			u.renderOnboarding(w, r, http.StatusBadRequest, "choose at least one direction")
			return
		}
		if err := u.deps.Intake.SelectDirections(ctx, projectID, opts, r.FormValue("mode")); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "queue_direction":
		if err := u.deps.Intake.QueueDirection(ctx, projectID, r.FormValue("option")); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "generate_plans":
		if err := u.deps.Intake.StartPlans(ctx, projectID, strings.TrimSpace(r.FormValue("mode"))); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "select_plan":
		if err := u.deps.Intake.SelectPlan(ctx, projectID, r.FormValue("candidate")); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "approve":
		if _, err := u.deps.Intake.Approve(ctx, projectID, r.FormValue("candidate")); err != nil {
			if !errors.Is(err, intake.ErrAlreadyApproved) {
				u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
				return
			}
		}
	case "save_revision":
		c := planCandidateFromForm(r)
		if err := u.deps.Intake.SavePlanRevision(ctx, projectID, r.FormValue("candidate"), c); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "plan_chat":
		msg := strings.TrimSpace(r.FormValue("message"))
		if msg == "" {
			u.renderOnboarding(w, r, http.StatusBadRequest, "Write an instruction for the plan editor.")
			return
		}
		if _, err := u.deps.Intake.RevisePlan(ctx, projectID, r.FormValue("candidate"), msg); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "apply_revision":
		if err := u.deps.Intake.ApplyPlanRevision(ctx, projectID, r.FormValue("revision")); err != nil {
			u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
			return
		}
	case "cancel_discovery", "cancel_planning":
		u.deps.Intake.Cancel(projectID)
	case "request_access":
		// Compatibility alias for old forms and API clients. New pages use the
		// dedicated /access route so the main intake form stays valid HTML.
		u.handleProjectAccessRequest(w, r)
		return
	}
	http.Redirect(w, r, "/ui/projects/"+projectID+"/onboarding", http.StatusSeeOther)
}

// intentFromForm reads the shared project-intent fields. Repeated limits win
// over the legacy boundaries textarea; this keeps old forms and CLI clients
// working while the list editor submits one field per limit.
func intentFromForm(r *http.Request) project.Intent {
	return project.Intent{
		Name:           strings.TrimSpace(r.FormValue("name")),
		Goal:           strings.TrimSpace(r.FormValue("goal")),
		RepositoryPath: strings.TrimSpace(r.FormValue("repository_path")),
		Boundaries:     formBoundaries(r),
		Sources:        formSources(r),
		OnRamp:         strings.TrimSpace(r.FormValue("onramp")),
	}
}

// formBoundaries normalizes the limits editor and its legacy textarea.
func formBoundaries(r *http.Request) string {
	if vals, ok := r.Form["limits"]; ok {
		out := make([]string, 0, len(vals))
		seen := map[string]bool{}
		for _, v := range vals {
			v = strings.TrimSpace(v)
			if v == "" || seen[v] {
				continue
			}
			if len(v) > 500 {
				v = strings.TrimSpace(v[:500])
			}
			seen[v] = true
			out = append(out, v)
			if len(out) >= 20 {
				break
			}
		}
		if len(out) > 0 {
			return strings.Join(out, "\n")
		}
	}
	return strings.TrimSpace(r.FormValue("boundaries"))
}

// formSources normalizes the source URL list editor and its legacy textarea.
func formSources(r *http.Request) []string {
	if vals, ok := r.Form["sources"]; ok {
		out := make([]string, 0, len(vals))
		seen := map[string]bool{}
		for _, v := range vals {
			v = strings.TrimSpace(v)
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
			if len(out) >= 20 {
				break
			}
		}
		return out
	}
	return splitCriteria(r.FormValue("sources"))
}

// planCandidateFromForm rebuilds the selected plan from the editor's repeated
// task fields. Blank task rows are ignored; validation is in planning.
func planCandidateFromForm(r *http.Request) planning.Candidate {
	c := planning.Candidate{
		Title:   strings.TrimSpace(r.FormValue("plan_title")),
		Summary: strings.TrimSpace(r.FormValue("plan_summary")),
	}
	titles := r.Form["task_title"]
	for i, title := range titles {
		title = strings.TrimSpace(title)
		if title == "" {
			continue
		}
		task := planning.Task{Title: title}
		if vals := r.Form["task_key"]; i < len(vals) {
			task.Key = strings.TrimSpace(vals[i])
		}
		if vals := r.Form["task_description"]; i < len(vals) {
			task.Description = strings.TrimSpace(vals[i])
		}
		if vals := r.Form["task_capability"]; i < len(vals) {
			task.Capability = strings.TrimSpace(vals[i])
		}
		if vals := r.Form["task_criteria"]; i < len(vals) {
			task.Criteria = splitCriteria(vals[i])
		}
		if vals := r.Form["task_depends"]; i < len(vals) {
			for _, dep := range strings.Split(vals[i], ",") {
				if dep = strings.TrimSpace(dep); dep != "" {
					task.DependsOn = append(task.DependsOn, dep)
				}
			}
		}
		c.Tasks = append(c.Tasks, task)
	}
	return c
}

// handleProjectAccessRequest files a network-access HITL request without
// invalidating the main intake form. It saves the submitted intent first so
// the operator's unsaved edits survive the redirect.
func (u *UI) handleProjectAccessRequest(w http.ResponseWriter, r *http.Request) {
	if u.deps.Intake == nil {
		u.fail(w, fmt.Errorf("guided intake is not configured"))
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, fmt.Errorf("invalid form: %w", err))
		return
	}
	projectID := r.PathValue("id")
	source := strings.TrimSpace(r.FormValue("source"))
	parsed, perr := project.ParseSource(source)
	if perr != nil || parsed.Local {
		u.renderOnboarding(w, r, http.StatusBadRequest, "A valid http or https source URL is required.")
		return
	}
	host := parsed.Host
	if host == "" {
		u.renderOnboarding(w, r, http.StatusBadRequest, "A valid source URL is required.")
		return
	}
	if u.deps.HITLRepo == nil {
		u.renderOnboarding(w, r, http.StatusBadRequest, "The approval queue is not configured.")
		return
	}
	if _, err := u.deps.Intake.SaveIntent(r.Context(), projectID, intentFromForm(r)); err != nil {
		u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
		return
	}
	scheme := "https"
	prefix := "/"
	if u, uerr := url.Parse(parsed.URL); uerr == nil {
		if u.Scheme == "http" || u.Scheme == "https" {
			scheme = u.Scheme
		}
		if u.Path != "" {
			prefix = u.Path
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"scheme": scheme, "host": host, "path_prefix": prefix,
		"url": source, "project": projectID, "ttl_hours": 30 * 24,
		"reason": "operator requested access from the project page",
	})
	expires := time.Now().Add(24 * time.Hour)
	if _, err := u.deps.HITLRepo.Create(r.Context(), hitl.Request{
		ProjectID: projectID, Type: hitl.TypeNetworkAccess,
		Severity: hitl.SeverityHigh, PayloadJSON: string(payload),
		ExpiresAt: &expires,
	}); err != nil {
		u.renderOnboarding(w, r, http.StatusBadRequest, err.Error())
		return
	}
	u.auditProject(projectID, "network_access_requested", map[string]any{"host": host, "url": source})
	http.Redirect(w, r, "/ui/projects/"+projectID+"/onboarding?requested=1", http.StatusSeeOther)
}

// handleProjectIntent updates the project's intent from the Settings tab.
func (u *UI) handleProjectIntent(w http.ResponseWriter, r *http.Request) {
	if u.deps.Intake == nil {
		u.fail(w, fmt.Errorf("guided intake is not configured"))
		return
	}
	if err := r.ParseForm(); err != nil {
		u.fail(w, fmt.Errorf("invalid form: %w", err))
		return
	}
	id := r.PathValue("id")
	in := intentFromForm(r)
	in.OnRamp = "" // settings does not edit the on-ramp
	_, err := u.deps.Intake.SaveIntent(r.Context(), id, in)
	if err != nil {
		u.fail(w, err)
		return
	}
	http.Redirect(w, r, "/ui/projects/"+id+"#settings", http.StatusSeeOther)
}

// auditProject appends a project-scoped event on a short detached context so a
// cancelled request cannot drop the audit row.
func (u *UI) auditProject(projectID, event string, data map[string]any) {
	if u.deps.Store == nil {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	data["event"] = event
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := u.deps.Store.AppendEvent(ctx, store.Event{
		Category: "projects", ProjectID: projectID, Data: data,
	}); err != nil {
		slog.Error("ui: auditing project event", "project", projectID, "event", event, "err", err)
	}
}
