package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

var onboardingSteps = []onboardingStep{
	{"welcome", "Welcome", "What Athanor is and what it will do"},
	{"resources", "Resources", "RAM, CPU, and Job Pod limits"},
	{"models", "Model pool", "Choose the models Athanor may use"},
	{"qualify", "Qualification", "Measure and rank the pool on this computer"},
	{"preferences", "Preferences", "Theme and notifications"},
	{"environment", "Environment", "Final doctor checks before you start"},
	{"ready", "Ready", "Create the first project"},
}

func (u *UI) loadOnboarding(ctx context.Context) onboardingState {
	st := onboardingState{Step: "welcome"}
	if u.deps.Store == nil {
		return st
	}
	raw, ok := u.loadSystemState(ctx, onboardingKey)
	if !ok {
		return st
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		slog.Error("ui: parsing onboarding state", "err", err)
		return onboardingState{Step: "welcome"}
	}
	if st.Step == "" {
		st.Step = "welcome"
	}
	if !validOnboardingStep(st.Step) {
		st.Step = "welcome"
	}
	return st
}

func (u *UI) saveOnboarding(ctx context.Context, st onboardingState) error {
	if u.deps.Store == nil {
		return nil
	}
	st.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := u.saveSystemState(ctx, onboardingKey, string(raw)); err != nil {
		return fmt.Errorf("saving onboarding: %w", err)
	}
	return nil
}

func validOnboardingStep(id string) bool {
	for _, s := range onboardingSteps {
		if s.ID == id {
			return true
		}
	}
	return false
}

func onboardingIndex(id string) int {
	for i, s := range onboardingSteps {
		if s.ID == id {
			return i
		}
	}
	return 0
}

// needsOnboarding reports whether a fresh install should be sent to the
// wizard: no completed/skipped marker and no projects yet.
func (u *UI) needsOnboarding(ctx context.Context) bool {
	st := u.loadOnboarding(ctx)
	if st.Completed || st.Skipped {
		return false
	}
	if u.deps.Store == nil {
		return false
	}
	n, err := u.read().ProjectCount(ctx)
	if err != nil {
		slog.Error("ui: counting projects for onboarding", "err", err)
		return false
	}
	return n == 0
}
