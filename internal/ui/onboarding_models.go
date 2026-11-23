package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/tcs76321/athanor/internal/config"
	"github.com/tcs76321/athanor/internal/onboard"
	"github.com/tcs76321/athanor/internal/store"
)

// applyMeasuredSizes overlays the measured resident size from the model audit
// onto the catalog. Model-fit decisions must use weights + KV, not the blob on
// disk; without an audit the catalog size remains the fallback.
func applyMeasuredSizes(models []setupModel, raw string) []setupModel {
	if raw == "" || len(models) == 0 {
		return models
	}
	var a onboard.Audit
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return models
	}
	sizes := map[string]int64{}
	for _, r := range a.Roles {
		if r.LoadedBytes > sizes[r.Model] {
			sizes[r.Model] = r.LoadedBytes
		}
	}
	if len(sizes) == 0 {
		return models
	}
	out := append([]setupModel(nil), models...)
	for i := range out {
		if b := sizes[out[i].Name]; b > 0 {
			out[i].SizeBytes = b
			out[i].Measured = true
		}
	}
	return out
}

// measuredModelNames returns the models covered by the audit, if any. When an
// audit is present it is the safe candidate set for fit decisions.
func measuredModelNames(raw string) map[string]bool {
	if raw == "" {
		return nil
	}
	var a onboard.Audit
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, r := range a.Roles {
		if r.Model != "" {
			out[r.Model] = true
		}
	}
	return out
}

// autoAssignments converts the measured pool into the functional roster and
// maps it onto the configured persona roles. The same policy and evidence feed
// the roster UI, so the displayed cast and the applied cast cannot drift.
func (u *UI) autoAssignments(roles []setupRole, models []setupModel, hw Hardware) []onboard.Assignment {
	if len(models) == 0 {
		return nil
	}
	fitBytes := inferenceFitBytes(hw, hostReserveBytes(u.deps.Config, hw))
	roster := u.rosterView(fitBytes)
	picks := map[string]onboard.RosterPick{}
	for _, pick := range roster.Picks {
		picks[pick.Role] = pick
	}
	if len(roles) == 0 {
		for _, name := range []string{"wide", "tall", "main", "security", "alternative"} {
			roles = append(roles, setupRole{Role: name})
		}
	}
	if len(picks) == 0 {
		// No measurements yet: fall back to the conservative size policy so
		// first use still has a working cast.
		oroles := make([]onboard.Role, 0, len(roles))
		for _, r := range roles {
			oroles = append(oroles, onboard.Role{Role: r.Role, Model: r.Model, ContextTarget: r.ContextTarget})
		}
		omodels := make([]onboard.Model, 0, len(models))
		for _, m := range models {
			omodels = append(omodels, onboard.Model{
				Name: m.Name, SizeBytes: m.SizeBytes, Family: onboard.InferFamily(m.Family, m.Name),
			})
		}
		return onboard.AutoAssign(oroles, omodels, fitBytes, 0)
	}
	out := make([]onboard.Assignment, 0, len(roles))
	for _, r := range roles {
		pick, ok := picks[r.Role]
		if !ok {
			continue
		}
		out = append(out, onboard.Assignment{
			Role: r.Role, Model: pick.Model, Family: pick.Family,
			ContextTarget: r.ContextTarget, Reason: pick.Reason,
		})
	}
	return out
}

// personaRoles maps the configured personas to the installed model catalog.
func (u *UI) personaRoles(models []setupModel) []setupRole {
	roles := make([]setupRole, 0, 5)
	if u.deps.Config == nil {
		return roles
	}
	for _, name := range []string{"wide", "tall", "main", "security", "alternative"} {
		pc, ok := u.deps.Config.Personas.Role(name)
		if !ok {
			continue
		}
		roles = append(roles, setupRole{
			Role: name, Model: pc.Model, Family: pc.Family,
			ContextTarget: pc.ContextTarget,
			Installed:     modelInstalled(pc.Model, models),
		})
	}
	return roles
}
func (u *UI) applyPersonas(ctx context.Context) error {
	if u.deps.Config == nil {
		return fmt.Errorf("configuration is not available")
	}
	if u.deps.ConfigPath == "" {
		return fmt.Errorf("config path is not available; cannot apply the assignment")
	}
	models, err := u.modelCatalog(ctx)
	if err != nil {
		return fmt.Errorf("reading installed models: %w", err)
	}
	roles := u.personaRoles(models)
	hw := Hardware{}
	if u.deps.Hardware != nil {
		hw = u.deps.Hardware(ctx)
	}
	resources := currentResources(hw, u.deps.Config)
	budget := budgetFor(roles, models, hw, resources)
	u.syncPool(ctx, models, budget, hw)
	assignments := u.autoAssignments(roles, models, hw)
	if len(assignments) == 0 {
		return fmt.Errorf("no models are installed to assign")
	}
	updates := map[string]config.PersonaConfig{}
	for _, a := range assignments {
		pc, ok := u.deps.Config.Personas.Role(a.Role)
		if !ok {
			continue
		}
		pc.Model = a.Model
		if a.Family != "" {
			pc.Family = a.Family
		}
		updates[a.Role] = pc
	}
	if err := config.UpdatePersonas(u.deps.ConfigPath, updates); err != nil {
		return err
	}
	u.markRestartRequired(ctx, "persona assignment changed; run athanor models -audit before restarting")
	if u.deps.Store != nil {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		data := map[string]any{"event": "personas_applied"}
		for _, a := range assignments {
			data[a.Role] = a.Model
		}
		if _, err := u.deps.Store.AppendEvent(cctx, store.Event{Category: "inference", Data: data}); err != nil {
			slog.Error("ui: appending onboarding persona event", "err", err)
		}
	}
	return nil
}
