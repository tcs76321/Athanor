package capacity

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Lane names the admission classes. Solo is the reserved full-capability lane;
// pods is code work that needs a Job Pod; light is text/document/data work.
const (
	LaneSolo  = "solo"
	LanePods  = "pods"
	LaneLight = "light"
)

// ErrNoLane reports a machine plan with no usable lane for a class.
var ErrNoLane = errors.New("capacity: no lane available")

// Admission bounds concurrent jobs by lane. It is intentionally conservative
// about mixed occupancy: when pod and light work are both active, the total is
// capped at the smaller plan so one class's model/pod budget cannot be
// exceeded by the other.
type Admission struct {
	mu    sync.Mutex
	solo  int
	pods  int
	light int
	used  map[string]int
	// Plans are kept so the UI and model-affinity admission can see which
	// groups the slot counts came from.
	podsPlan  *Swarm
	lightPlan *Swarm
	// modelSlots bounds concurrent calls per resident model group;
	// modelUsed is the live count. A model not named by the plan gets one
	// conservative slot rather than being silently unlimited.
	modelSlots map[string]int
	modelUsed  map[string]int
}

// NewAdmission builds lanes from a machine report. The heterogeneous plan wins
// when it offers more slots than the homogeneous one; a tie keeps the
// homogeneous plan because it is the cheaper resident set.
func NewAdmission(rep Report) *Admission {
	a := &Admission{
		used:       map[string]int{},
		modelSlots: map[string]int{},
		modelUsed:  map[string]int{},
	}
	if rep.Solo != nil {
		a.solo = 1
		a.addModelSlots(rep.Solo.Model, 1)
	}
	a.podsPlan = betterSwarm(rep.SwarmPods, rep.SwarmHeteroPods)
	a.lightPlan = betterSwarm(rep.SwarmLight, rep.SwarmHeteroLight)
	if a.podsPlan != nil {
		a.pods = a.podsPlan.Slots
		a.addModelSlotsFromGroups(a.podsPlan.Groups)
	}
	if a.lightPlan != nil {
		a.light = a.lightPlan.Slots
		a.addModelSlotsFromGroups(a.lightPlan.Groups)
	}
	return a
}

func (a *Admission) addModelSlotsFromGroups(groups []Group) {
	for _, g := range groups {
		a.addModelSlots(g.Model, g.Slots)
	}
}

func (a *Admission) addModelSlots(model string, slots int) {
	if model == "" || slots < 1 {
		return
	}
	// A model can appear in the solo, pod, and light plans with different
	// slot counts. The largest group is the least surprising per-model
	// bound; mixed-lane admission already caps the aggregate.
	if slots > a.modelSlots[model] {
		a.modelSlots[model] = slots
	}
}

// Plans returns the admitted pod and light plans. Either may be nil.
func (a *Admission) Plans() (pods, light *Swarm) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.podsPlan, a.lightPlan
}

// Context returns the conservative (minimum) context of a lane's plan. It lets
// the engine decide whether a repo-demand job can use the shared pod lane
// instead of being forced into the solo reservation.
func (a *Admission) Context(lane string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch normalizeLane(lane) {
	case LanePods:
		if a.podsPlan != nil {
			return a.podsPlan.Context
		}
	case LaneLight:
		if a.lightPlan != nil {
			return a.lightPlan.Context
		}
	case LaneSolo:
		// Solo is the full window; the engine's context planner owns the
		// exact target, so report zero as "not a constraint".
		return 0
	}
	return 0
}

// MaxConcurrentJobs is the aggregate ceiling the engine can report. It is the
// largest lane, not the sum: the lanes share one machine budget.
func (a *Admission) MaxConcurrentJobs() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maxInt(maxInt(a.solo, a.pods), a.light)
}

// Acquire waits for a slot in the requested lane. The returned release must be
// called exactly once. A canceled context returns ctx.Err().
func (a *Admission) Acquire(ctx context.Context, lane string) (func(), error) {
	lane = normalizeLane(lane)
	a.mu.Lock()
	capLane := a.laneCapLocked(lane)
	a.mu.Unlock()
	if capLane < 1 {
		return nil, fmt.Errorf("%w: %s", ErrNoLane, lane)
	}
	for {
		a.mu.Lock()
		if a.canAdmitLocked(lane) {
			a.used[lane]++
			a.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() {
					a.mu.Lock()
					a.used[lane]--
					a.mu.Unlock()
				})
			}, nil
		}
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// AcquireModel reserves one concurrent call slot for a resident model group.
// It is the per-model half of admission: lane admission bounds jobs and pods,
// while this bounds concurrent sequences on each model. A model the plan did
// not name gets one conservative slot, so a selector cannot silently open an
// unbounded extra residency.
func (a *Admission) AcquireModel(ctx context.Context, model string) (func(), error) {
	if model == "" {
		return func() {}, nil
	}
	for {
		a.mu.Lock()
		capSlots := a.modelSlots[model]
		if capSlots < 1 {
			// Unknown model: keep it visible but bounded. A later plan can
			// raise the bound by naming the model.
			a.modelSlots[model] = 1
			capSlots = 1
		}
		if a.modelUsed[model] < capSlots {
			a.modelUsed[model]++
			a.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() {
					a.mu.Lock()
					if a.modelUsed[model] > 0 {
						a.modelUsed[model]--
					}
					a.mu.Unlock()
				})
			}, nil
		}
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func normalizeLane(lane string) string {
	switch lane {
	case LaneSolo, LanePods, LaneLight:
		return lane
	default:
		return LaneLight
	}
}

func (a *Admission) laneCapLocked(lane string) int {
	switch lane {
	case LaneSolo:
		return a.solo
	case LanePods:
		return a.pods
	default:
		return a.light
	}
}

func (a *Admission) canAdmitLocked(lane string) bool {
	laneCap := a.laneCapLocked(lane)
	if laneCap < 1 {
		return false
	}
	if a.used[lane] >= laneCap {
		return false
	}
	total := 0
	for _, n := range a.used {
		total += n
	}
	// Mixed pod/light occupancy uses the smaller plan. One class alone may
	// use its full lane (plus the solo reservation when it exists).
	capTotal := maxInt(a.solo, laneCap)
	if a.used[LanePods] > 0 && a.used[LaneLight] > 0 && a.pods > 0 && a.light > 0 {
		capTotal = minInt(a.pods, a.light)
	}
	return total < capTotal
}
