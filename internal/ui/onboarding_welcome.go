package ui

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/onboard"
)

func (u *UI) handleWelcome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st := u.loadOnboarding(ctx)
	if st.Completed {
		http.Redirect(w, r, "/ui", http.StatusSeeOther)
		return
	}
	step := r.URL.Query().Get("step")
	if validOnboardingStep(step) {
		st.Step = step
	}
	// The UI promises that a qualification run interrupted by a Core restart
	// picks up where it left off. Resuming only on the qualification step keeps
	// a fresh install from starting a run before the operator chooses a depth.
	if st.Step == "qualify" {
		u.maybeResumeQualification(ctx)
	}
	data := u.welcomeData(ctx, st)
	data["Bare"] = true
	data["Applied"] = r.URL.Query().Get("applied")
	u.render(w, "Welcome", welcomeBody, data)
}

func (u *UI) welcomeData(ctx context.Context, st onboardingState) map[string]any {
	models, modelsErr := []setupModel{}, ""
	roles := []setupRole{}
	if u.deps.Config != nil {
		var err error
		models, err = u.modelCatalog(ctx)
		if err != nil {
			modelsErr = err.Error()
		}
		models = applyMeasuredSizes(models, u.deps.ModelAudit)
		roles = u.personaRoles(models)
	}
	health := []healthCheck{}
	if st.Step == "environment" {
		if u.deps.Doctor != nil {
			health = doctorChecks(u.deps.Doctor(ctx))
		} else {
			health = u.healthChecks(ctx, roles, models, modelsErr)
		}
		health = softenDefaultModelWarning(health, roles)
	}
	u.onboardMu.Lock()
	pulls := make([]pullView, 0, len(u.pulls))
	for model, p := range u.pulls {
		pct := 0
		if p.Total > 0 {
			pct = int(p.Completed * 100 / p.Total)
		}
		pulls = append(pulls, pullView{
			Model: model, Status: p.Status, Percent: pct,
			Completed: p.Completed, Total: p.Total, Error: p.Error, Done: p.Done,
		})
	}
	u.onboardMu.Unlock()
	hw := Hardware{}
	if u.deps.Hardware != nil {
		hw = u.deps.Hardware(ctx)
	}
	measurements := []onboard.Measurement{}
	qual := u.loadQualState(ctx)
	if u.deps.Store != nil {
		measurements = qualMeasurementsFromState(qual)
	}
	fitModels := models
	if names := measuredModelNames(u.deps.ModelAudit); len(names) > 0 {
		// Once an audit exists, only measured models are safe candidates: an
		// unmeasured 30B blob can look like it fits by file size while its KV
		// cache overruns the host.
		fitModels = make([]setupModel, 0, len(models))
		for _, m := range models {
			if names[m.Name] {
				fitModels = append(fitModels, m)
			}
		}
	}
	resources := currentResources(hw, u.deps.Config)
	budget := budgetFor(roles, models, hw, resources)
	u.syncPool(ctx, models, budget, hw)
	assignments := u.autoAssignments(roles, fitModels, hw)
	roster := u.rosterView(int64(budget.FitLimitGiB * (1 << 30)))
	pool := u.welcomePool(models)
	suggestions := u.poolSuggestions(models, hw)
	if pool.QualifiedCount > 0 {
		measurements = qualMeasurementsFromState(qual)
	}
	healthBlocked := false
	for _, c := range health {
		if c.Status == "fail" {
			healthBlocked = true
			break
		}
	}
	rankedNames := make([]string, 0, len(pool.Ranked))
	for _, row := range pool.Ranked {
		rankedNames = append(rankedNames, row.Name)
	}
	poolModels := rankedNames
	if p := u.pool(); p != nil {
		if names := p.EligibleNames(); len(names) > 0 {
			poolModels = names
		}
	}
	tier := normalizeQualTier(qual.Tier)
	if qual.Running {
		tier = u.currentQualTier()
	}
	qualView := qualificationViewForPool(qual, poolModels, tier, len(measurements) > 0 || pool.QualifiedCount > 0)
	return map[string]any{
		"State": st, "Step": st.Step, "Steps": onboardingSteps,
		"StepIndex": onboardingIndex(st.Step), "StepNumber": onboardingIndex(st.Step) + 1,
		"StepCount": len(onboardingSteps), "Roles": roles, "Models": models,
		"ModelsErr": modelsErr, "Health": health, "HealthBlocked": healthBlocked, "Pulls": pulls,
		"Themes": themeNames, "Theme": u.Theme(), "ThemeLabel": themeLabel(u.Theme()),
		"PersonaGuides": personaGuides, "Assignments": assignments,
		"Suggestions": suggestions, "Resources": resources, "Hardware": hw,
		"Budget": budget, "ConfigPath": u.deps.ConfigPath,
		"HasMeasurements":    len(qual.Results) > 0 || pool.QualifiedCount > 0,
		"Qualification":      qualView,
		"Pool":               pool,
		"PoolRows":           pool.Rows,
		"PoolRanked":         pool.Ranked,
		"QualDetails":        qualDetailsFromState(qual, rankedNames),
		"Roster":             roster,
		"PoolCount":          pool.Count,
		"PoolReady":          pool.Ready,
		"PoolWarning":        pool.Warning,
		"PoolRecommendation": pool.Recommendation,
		"PoolMin":            pool.Min,
		"OllamaURL": func() string {
			if u.deps.Config == nil {
				return ""
			}
			return u.deps.Config.Inference.OllamaURL
		}(),
	}
}

// writeRestartPage tells the browser the Core is restarting and when to come
// back. It is written before the process exits so a self-restart looks like a
// short pause, not a broken tab.
func (u *UI) writeRestartPage(w http.ResponseWriter, next string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="4;url=%s"><title>Restarting Athanor</title></head><body><h1>Restarting Athanor</h1><p>The configuration was saved. The Core is restarting itself; this page will reload when it is back.</p><p>If it does not return, check the Core logs.</p></body></html>`, next)
}

func (u *UI) handleWelcomePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		u.fail(w, err)
		return
	}
	ctx := r.Context()
	st := u.loadOnboarding(ctx)
	action := r.FormValue("action")
	step := r.FormValue("step")
	if validOnboardingStep(step) {
		st.Step = step
	}
	switch action {
	case "skip":
		st.Skipped = true
		st.Step = "ready"
	case "complete":
		st.Completed = true
		st.Skipped = false
		st.Version = u.deps.Version
	case "back":
		idx := onboardingIndex(st.Step)
		if idx > 0 {
			st.Step = onboardingSteps[idx-1].ID
		}
	case "next":
		// A red environment check is a real prerequisite failure. Do not let a
		// plain Continue carry the operator into work that cannot run; the UI
		// offers an explicit "Continue anyway" that sends ack=1.
		if st.Step == "environment" && r.FormValue("ack") != "1" {
			if blocked, _ := u.welcomeData(ctx, st)["HealthBlocked"].(bool); blocked {
				http.Redirect(w, r, "/ui/welcome?step=environment&blocked=1", http.StatusSeeOther)
				return
			}
		}
		idx := onboardingIndex(st.Step)
		if idx < len(onboardingSteps)-1 {
			st.Step = onboardingSteps[idx+1].ID
		} else {
			st.Completed = true
			st.Skipped = false
			st.Version = u.deps.Version
		}
	case "pull":
		model := strings.TrimSpace(r.FormValue("model"))
		if model != "" {
			u.startPull(model)
		}
	case "cancel_pull":
		model := strings.TrimSpace(r.FormValue("model"))
		u.onboardMu.Lock()
		if cancel := u.pullCancels[model]; cancel != nil {
			cancel()
		}
		if p := u.pulls[model]; p != nil && !p.Done {
			p.Status = "cancelling"
		}
		u.onboardMu.Unlock()
	case "pool_add":
		model := strings.TrimSpace(r.FormValue("model"))
		if model != "" {
			if err := u.includeModel(ctx, model); err != nil {
				u.fail(w, err)
				return
			}
		}
	case "pool_remove":
		model := strings.TrimSpace(r.FormValue("model"))
		if model != "" {
			if err := u.excludeModel(ctx, model); err != nil {
				u.fail(w, err)
				return
			}
		}
	case "run_qualify":
		if u.deps.Config == nil {
			u.fail(w, fmt.Errorf("configuration is not available to the UI"))
			return
		}
		st.Step = "qualify"
		if err := u.setQualificationTier(ctx, qualTierMinimal); err != nil {
			u.fail(w, err)
			return
		}
	case "run_qualify_more":
		if u.deps.Config == nil {
			u.fail(w, fmt.Errorf("configuration is not available to the UI"))
			return
		}
		st.Step = "qualify"
		if err := u.setQualificationTier(ctx, qualTierBalanced); err != nil {
			u.fail(w, err)
			return
		}
	case "run_qualify_full":
		if u.deps.Config == nil {
			u.fail(w, fmt.Errorf("configuration is not available to the UI"))
			return
		}
		st.Step = "qualify"
		if err := u.setQualificationTier(ctx, qualTierComplete); err != nil {
			u.fail(w, err)
			return
		}
	case "set_qual_tier":
		if u.deps.Config == nil {
			u.fail(w, fmt.Errorf("configuration is not available to the UI"))
			return
		}
		st.Step = "qualify"
		if err := u.setQualificationTier(ctx, r.FormValue("tier")); err != nil {
			u.fail(w, err)
			return
		}
	case "apply_personas":
		if err := u.applyPersonas(ctx); err != nil {
			u.fail(w, err)
			return
		}
		if err := u.saveOnboarding(ctx, st); err != nil {
			u.fail(w, err)
			return
		}
		back := "/ui/welcome?step=models&applied=personas"
		if u.deps.Restart != nil {
			// The running Core holds the old persona table. Applying the
			// assignment must take effect now, not after the operator finishes
			// the wizard and later notices a restart banner. A qualification
			// run interrupted by this restart resumes on the qualify step.
			u.writeRestartPage(w, back)
			go func() {
				time.Sleep(1500 * time.Millisecond)
				u.deps.Restart()
			}()
			return
		}
		u.markRestartRequired(ctx, "persona assignment changed")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	case "apply_resources":
		hw := Hardware{}
		if u.deps.Hardware != nil {
			hw = u.deps.Hardware(ctx)
		}
		res := currentResources(hw, u.deps.Config)
		reserveMB := parseFormInt(r, "host_reserve_mb", res.EffectiveHostReserveMB)
		if reserveMB < res.MinHostReserveMB {
			u.fail(w, fmt.Errorf("host reserve must be at least %d MB on this machine (the Podman VM needs that much host memory); %d MB is recommended",
				res.MinHostReserveMB, res.RecommendedReserveMB))
			return
		}
		limits := config.JobPodResources{
			MemoryMB:      parseFormInt(r, "memory_mb", res.MemoryMB),
			CPUs:          parseFormFloat(r, "cpus", res.CPUsAllocated),
			TmpfsMB:       parseFormInt(r, "tmpfs_mb", res.TmpfsMB),
			PidsLimit:     parseFormInt(r, "pids_limit", res.PidsLimit),
			HostReserveMB: reserveMB,
		}
		if err := config.UpdateJobPodResources(u.deps.ConfigPath, limits); err != nil {
			u.fail(w, err)
			return
		}
		if err := u.saveOnboarding(ctx, st); err != nil {
			u.fail(w, err)
			return
		}
		back := "/ui/welcome?step=resources&applied=resources"
		if st.Step != "" {
			back = "/ui/welcome?step=" + st.Step + "&applied=resources"
		}
		if u.deps.Restart != nil {
			// The supervisor restarts the Core in place; the browser waits on
			// this page and reloads when it comes back. Return to the step that
			// asked for the change (Resources or Models).
			u.writeRestartPage(w, back)
			go func() {
				time.Sleep(1500 * time.Millisecond)
				u.deps.Restart()
			}()
			return
		}
		u.markRestartRequired(ctx, "Job Pod resource limits changed")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if err := u.saveOnboarding(ctx, st); err != nil {
		u.fail(w, err)
		return
	}
	if st.Skipped {
		http.Redirect(w, r, "/ui", http.StatusSeeOther)
		return
	}
	if st.Completed {
		http.Redirect(w, r, "/ui/projects/new", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/ui/welcome?step="+st.Step, http.StatusSeeOther)
}
