// Package queue owns the engine's fair-dispatch ordering. It is deliberately
// pure local state (no database, no engine root import) so the ordering policy
// is testable in isolation and the layer gate can keep it that way.
package queue

import (
	"sync"
	"time"

	"github.com/tcs76321/athanor/internal/project"
)

// Aging is how long a waiting job keeps its base priority before it is
// promoted one tier (never to critical). It prevents low-priority work from
// starving while high-priority work is continuous.
const Aging = 30 * time.Minute

// Rank maps a project priority to the dispatch rank. Lower runs first.
func Rank(p string) int {
	switch p {
	case project.PriorityCritical:
		return 0
	case project.PriorityHigh:
		return 1
	case project.PriorityMedium:
		return 2
	case project.PriorityLow:
		return 3
	default:
		return 2
	}
}

type waiter struct {
	jobID   string
	project string
	rank    int
	seq     uint64
	at      time.Time
}

// Queue is the engine's fairness gate. Every job waiting for a slot registers
// here; only the best-ranked waiters may attempt the execution CAS.
type Queue struct {
	mu      sync.Mutex
	waiters map[string]*waiter
	seq     uint64
}

// New returns an empty queue.
func New() *Queue {
	return &Queue{waiters: map[string]*waiter{}}
}

// Add registers a waiter once. A duplicate job ID is ignored.
func (q *Queue) Add(jobID, projectID string, rank int, now time.Time) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.waiters[jobID]; ok {
		return
	}
	q.seq++
	q.waiters[jobID] = &waiter{jobID: jobID, project: projectID, rank: rank, seq: q.seq, at: now}
}

// Remove drops a waiter. A missing job ID is a no-op.
func (q *Queue) Remove(jobID string) {
	if q == nil {
		return
	}
	q.mu.Lock()
	delete(q.waiters, jobID)
	q.mu.Unlock()
}

// Allows reports whether jobID is among the best-ranked waiters for the
// available slots. A job not in the queue is allowed (the queue is an
// ordering aid, not an authorization gate). Aging moves a waiter one tier for
// every full Aging interval it has waited, but never to critical.
func (q *Queue) Allows(jobID string, slots int, now time.Time, aging time.Duration) bool {
	if q == nil || slots < 1 {
		return q == nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	self, ok := q.waiters[jobID]
	if !ok {
		return true
	}
	selfRank := agedRank(self, now, aging)
	better := 0
	projects := map[string]bool{}
	sameProjectBetter := 0
	for id, w := range q.waiters {
		if w.project != "" {
			projects[w.project] = true
		}
		if id == jobID {
			continue
		}
		r := agedRank(w, now, aging)
		if r < selfRank || (r == selfRank && w.seq < self.seq) {
			better++
			if self.project != "" && w.project == self.project {
				sameProjectBetter++
			}
		}
	}
	if better >= slots {
		return false
	}
	// Weighted fairness: with several projects waiting, no single project
	// may consume every slot. Its fair share is at least one; a solo project
	// still gets the whole machine. This is a waiter-side guard; active jobs
	// already have their slots.
	if len(projects) > 1 && self.project != "" {
		fair := slots / len(projects)
		if fair < 1 {
			fair = 1
		}
		if sameProjectBetter >= fair {
			return false
		}
	}
	return true
}

func agedRank(w *waiter, now time.Time, aging time.Duration) int {
	rank := w.rank
	if rank <= 1 || aging <= 0 {
		return rank
	}
	waited := now.Sub(w.at)
	for waited >= aging && rank > 1 {
		rank--
		waited -= aging
	}
	return rank
}
