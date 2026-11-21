package engine

import (
	"context"
	"errors"

	"github.com/tcs76321/athanor/internal/project"
)

// LaneAdmission is the ADR-0125 lane surface. A nil admission preserves the
// aggregate in-flight cap.
type LaneAdmission interface {
	Acquire(ctx context.Context, lane string) (release func(), err error)
	MaxConcurrentJobs() int
}

// SetAdmission wires lane-aware admission. Call before serving work.
func (e *Engine) SetAdmission(a LaneAdmission) { e.admission = a }

// laneContext is the optional capacity surface that reports the conservative
// context of a lane. A lane admission that does not implement it keeps the
// legacy repo=solo classification.
type laneContext interface {
	Context(lane string) int
}

// modelAdmission is the optional per-model call bound (ADR-0144). A lane
// admission that does not implement it keeps the old call path.
type modelAdmission interface {
	AcquireModel(ctx context.Context, model string) (func(), error)
}

// laneFor classifies a job into the solo, pods, or light lane. Repo-backed code
// uses the pod lane when its plan can hold the coding floor; otherwise it falls
// back to the reserved solo lane. Other code is pods; everything else is light.
func (e *Engine) laneFor(ctx context.Context, jobID string) string {
	j, err := e.jobs.Get(ctx, jobID)
	if err != nil {
		return "light"
	}
	t, err := e.projects.Task(ctx, j.TaskID)
	if err != nil {
		return "light"
	}
	p, err := e.projects.Get(ctx, t.ProjectID)
	if err != nil {
		return "light"
	}
	if project.CapabilityFor(p, t) == project.CapabilityCode {
		if project.ContextDemand(p, t) == "repo" {
			need := 32768
			if e.cfg != nil && e.cfg.ContextEngine.CodingFloor > 0 {
				need = e.cfg.ContextEngine.CodingFloor
			}
			if lc, ok := e.admission.(laneContext); ok && lc.Context("pods") >= need {
				return "pods"
			}
			return "solo"
		}
		return "pods"
	}
	return "light"
}

// isAdmissionDenied distinguishes a policy refusal (fall back to legacy) from
// a canceled context (abandon the wait).
func isAdmissionDenied(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}
