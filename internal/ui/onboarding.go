package ui

// Machine onboarding is split by responsibility: this file owns the shared
// types, onboarding_state.go the durable wizard state, onboarding_resources.go
// the two memory budgets, onboarding_models.go the catalog and assignments,
// onboarding_health.go the checks, onboarding_welcome.go the handlers, and
// onboarding_pull.go the explicit model pulls.

import (
	"time"
)

// Machine onboarding (once per computer). The state lives in system_state so a
// Core restart resumes where the operator left off, and a completed or skipped
// wizard never nags again.
const onboardingKey = "ui:machine_onboarding"

type onboardingState struct {
	Step      string    `json:"step"`
	Completed bool      `json:"completed"`
	Skipped   bool      `json:"skipped"`
	Version   string    `json:"version,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

type onboardingStep struct {
	ID    string
	Label string
	Note  string
}

type personaGuide struct {
	Role    string
	Title   string
	Purpose string
}

var personaGuides = []personaGuide{
	{"wide", "Wide", "Ingestion, repository reading, and short summaries. It should be fast and cheap."},
	{"tall", "Tall", "Hard reasoning: planning, decomposition, and difficult design work. It should be the strongest model that fits."},
	{"main", "Main", "Normal execution and synthesis. The everyday worker."},
	{"security", "Security", "Evaluation, comparison, and compaction at temperature 0.0. It must not share a family with the generators."},
	{"alternative", "Alternative", "An orthogonal second opinion for candidate generation. A different family is preferred."},
}

type pullSuggestion struct {
	Model  string
	Reason string
}

type resourceView struct {
	TotalMemoryGiB    float64
	HostMemoryGiB     float64
	OutsideRuntimeGiB float64
	FreeDiskGiB       float64
	CPUs              int
	MemoryMB          int
	MemoryMaxMB       int
	CPUsAllocated     float64
	CPUsMax           float64
	TmpfsMB           int
	PidsLimit         int
	ReserveMB         int
	HostReserveMB     int
	// MinHostReserveMB is the hard floor Athanor will use: the Podman VM size
	// (or 2 GiB without a separate VM). A configured value below this is
	// clamped rather than accepted.
	MinHostReserveMB int
	// EffectiveHostReserveMB is what the budget actually uses: the configured
	// value, or the hard floor when the configured value is below it.
	EffectiveHostReserveMB int
	// ReserveBelowVM is true when a Podman VM exists and the configured host
	// reserve is below its hard floor. ReserveClamped also marks that Athanor
	// is enforcing the floor for the budget.
	ReserveBelowVM bool
	ReserveClamped bool
	// ReserveBelowRecommended is true when the configured value is allowed
	// but below the recommended VM + 1 GiB headroom.
	ReserveBelowRecommended bool
	// RecommendedReserveMB is the smallest sensible value: the VM size plus a
	// 1 GiB margin, rounded to a 256 MB step and capped below host RAM.
	RecommendedReserveMB int
}

type modelBudget struct {
	// Host inference budget: the configured persona models run on the host.
	HostGiB              float64
	RuntimeGiB           float64
	VmGiB                float64 // detected Podman VM allocation (inside the host reserve)
	ReserveGiB           float64 // effective OS/apps/Core/Podman reserve on the host
	ConfiguredReserveGiB float64 // the operator's stored value
	InferenceGiB         float64 // Host - Reserve
	FitLimitGiB          float64 // GPU budget when discrete, else InferenceGiB
	Model                string
	ModelGiB             float64
	ModelMeasured        bool
	ModelFitsHost        bool
	ModelFits            bool

	// Accelerator is the host GPU/NPU probe. A discrete GPU budgets VRAM; a
	// unified accelerator (Apple Silicon) uses the host budget above.
	AccelName     string
	AccelKind     string
	AccelBackend  string
	AccelUnified  bool
	AccelDevices  int
	VRAMGiB       float64
	GPUReserveGiB float64
	GPUBudgetGiB  float64
	GPUFits       bool
	SpillGiB      float64
	NPU           string

	// Runtime sandbox budget: Job Pods live inside the Podman runtime.
	PodGiB          float64
	RuntimeReserve  float64
	RuntimeMaxGiB   float64
	RuntimeFits     bool
	RuntimeHeadroom float64

	Overcommit              bool
	OverBy                  float64
	ReserveBelowVM          bool
	ReserveClamped          bool
	ReserveBelowRecommended bool
	RecommendedReserveMB    int
}
