package queue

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
		if got := Rank(p); got != want {
			t.Errorf("Rank(%q) = %d, want %d", p, got, want)
		}
	}
}

func TestPriorityQueueAdmitsTheBestWaiter(t *testing.T) {
	q := New()
	now := time.Now()
	q.Add("low", "p1", 3, now)
	q.Add("high", "p1", 1, now)
	q.Add("medium", "p1", 2, now)

	if q.Allows("low", 1, now, Aging) {
		t.Fatal("low-priority job was admitted ahead of high and medium")
	}
	if !q.Allows("high", 1, now, Aging) {
		t.Fatal("high-priority job was not admitted")
	}
	q.Remove("high")
	if !q.Allows("medium", 1, now, Aging) {
		t.Fatal("medium was not admitted after high left")
	}
	if q.Allows("low", 1, now, Aging) {
		t.Fatal("low was admitted ahead of medium")
	}
	q.Remove("medium")
	if !q.Allows("low", 1, now, Aging) {
		t.Fatal("low was not admitted when it was the only waiter")
	}
}

func TestPriorityQueueSharesSlotsAcrossProjects(t *testing.T) {
	q := New()
	now := time.Now()
	// Project A has three high-priority waiters; project B has one low.
	q.Add("a1", "project-a", 1, now)
	q.Add("a2", "project-a", 1, now.Add(time.Millisecond))
	q.Add("a3", "project-a", 1, now.Add(2*time.Millisecond))
	q.Add("b1", "project-b", 3, now.Add(3*time.Millisecond))

	// With four slots and two projects each gets a fair share of two, so
	// project A can advance two waiters and B is not starved by the third.
	if !q.Allows("a1", 4, now, Aging) || !q.Allows("a2", 4, now, Aging) {
		t.Fatal("project A's first two waiters should be admitted")
	}
	if q.Allows("a3", 4, now, Aging) {
		t.Fatal("project A's third waiter exceeded its fair share")
	}
	if !q.Allows("b1", 4, now, Aging) {
		t.Fatal("project B was starved by project A")
	}
}

func TestPriorityAgingNeverPromotesToCritical(t *testing.T) {
	q := New()
	now := time.Now()
	q.Add("low", "p1", Rank(project.PriorityLow), now)
	// Two full aging intervals promote low -> medium -> high.
	if q.Allows("low", 1, now.Add(2*Aging), Aging) != true {
		t.Fatal("sole waiter should be admitted")
	}
	w := q.waiters["low"]
	if got := agedRank(w, now.Add(3*Aging), Aging); got != Rank(project.PriorityHigh) {
		t.Fatalf("aged rank = %d, want high; low may never become critical", got)
	}
	if got := agedRank(w, now.Add(100*Aging), Aging); got != Rank(project.PriorityHigh) {
		t.Fatalf("aged rank = %d after a long wait, want high", got)
	}
}

func TestPriorityQueueUnknownJobIsAllowed(t *testing.T) {
	q := New()
	if !q.Allows("not-waiting", 1, time.Now(), Aging) {
		t.Fatal("a job outside the queue was blocked")
	}
	var nilQueue *Queue
	if !nilQueue.Allows("x", 1, time.Now(), Aging) {
		t.Fatal("nil queue blocked a job")
	}
}
