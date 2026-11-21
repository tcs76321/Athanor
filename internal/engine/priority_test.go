package engine

import (
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/project"
)

func TestPriorityRankFollowsProjectTiers(t *testing.T) {
	cases := map[string]int{
		project.PriorityCritical: 0,
		project.PriorityHigh:     1,
		project.PriorityMedium:   2,
		project.PriorityLow:      3,
		"":                       2,
		"unknown":                2,
	}
	for p, want := range cases {
		if got := priorityRank(p); got != want {
			t.Errorf("priorityRank(%q) = %d, want %d", p, got, want)
		}
	}
}

func TestPriorityQueueAdmitsTheBestWaiter(t *testing.T) {
	q := newPriorityQueue()
	now := time.Now()
	q.add("low", "p1", 3, now)
	q.add("high", "p1", 1, now)
	q.add("medium", "p1", 2, now)

	if q.allows("low", 1, now, PriorityAging) {
		t.Fatal("low-priority job was admitted ahead of high and medium")
	}
	if !q.allows("high", 1, now, PriorityAging) {
		t.Fatal("high-priority job was not admitted")
	}
	q.remove("high")
	if !q.allows("medium", 1, now, PriorityAging) {
		t.Fatal("medium was not admitted after high left")
	}
	if q.allows("low", 1, now, PriorityAging) {
		t.Fatal("low was admitted ahead of medium")
	}
	q.remove("medium")
	if !q.allows("low", 1, now, PriorityAging) {
		t.Fatal("low was not admitted when it was the only waiter")
	}
}

func TestPriorityQueueSharesSlotsAcrossProjects(t *testing.T) {
	q := newPriorityQueue()
	now := time.Now()
	// Project A has three high-priority waiters; project B has one low.
	q.add("a1", "project-a", 1, now)
	q.add("a2", "project-a", 1, now.Add(time.Millisecond))
	q.add("a3", "project-a", 1, now.Add(2*time.Millisecond))
	q.add("b1", "project-b", 3, now.Add(3*time.Millisecond))

	// With four slots and two projects each gets a fair share of two, so
	// project A can advance two waiters and B is not starved by the third.
	if !q.allows("a1", 4, now, PriorityAging) || !q.allows("a2", 4, now, PriorityAging) {
		t.Fatal("project A's first two waiters should be admitted")
	}
	if q.allows("a3", 4, now, PriorityAging) {
		t.Fatal("project A's third waiter exceeded its fair share")
	}
	if !q.allows("b1", 4, now, PriorityAging) {
		t.Fatal("project B was starved by project A")
	}
}

func TestPriorityAgingNeverPromotesToCritical(t *testing.T) {
	q := newPriorityQueue()
	now := time.Now()
	q.add("low", "p1", priorityRank(project.PriorityLow), now)
	// Two full aging intervals promote low -> medium -> high.
	if q.allows("low", 1, now.Add(2*PriorityAging), PriorityAging) != true {
		t.Fatal("sole waiter should be admitted")
	}
	w := q.waiters["low"]
	if got := agedRank(w, now.Add(3*PriorityAging), PriorityAging); got != priorityRank(project.PriorityHigh) {
		t.Fatalf("aged rank = %d, want high; low may never become critical", got)
	}
	if got := agedRank(w, now.Add(100*PriorityAging), PriorityAging); got != priorityRank(project.PriorityHigh) {
		t.Fatalf("aged rank = %d after a long wait, want high", got)
	}
}

func TestPriorityQueueUnknownJobIsAllowed(t *testing.T) {
	q := newPriorityQueue()
	if !q.allows("not-waiting", 1, time.Now(), PriorityAging) {
		t.Fatal("a job outside the queue was blocked")
	}
	var nilQueue *priorityQueue
	if !nilQueue.allows("x", 1, time.Now(), PriorityAging) {
		t.Fatal("nil queue blocked a job")
	}
}
