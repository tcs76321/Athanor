package capacity

import (
	"context"
	"errors"
	"testing"
	"time"
)

func admissionReport() Report {
	return Report{
		Solo:       &Slot{Model: "solo", Context: 32768},
		SwarmPods:  &Swarm{Class: "pods", Slots: 3, Context: 8192},
		SwarmLight: &Swarm{Class: "light", Slots: 2, Context: 8192},
	}
}

func TestAdmissionLaneCap(t *testing.T) {
	a := NewAdmission(admissionReport())
	if got := a.MaxConcurrentJobs(); got != 3 {
		t.Errorf("MaxConcurrentJobs = %d, want 3", got)
	}
	ctx := context.Background()
	var releases []func()
	for i := 0; i < 3; i++ {
		rel, err := a.Acquire(ctx, LanePods)
		if err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
		releases = append(releases, rel)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := a.Acquire(short, LanePods); err == nil {
		t.Fatal("fourth pod acquired, want a wait")
	}
	for _, rel := range releases {
		rel()
	}
	if rel, err := a.Acquire(ctx, LanePods); err != nil {
		t.Fatalf("acquire after release: %v", err)
	} else {
		rel()
	}
}

func TestAdmissionMixedUsesSmallerPlan(t *testing.T) {
	a := NewAdmission(admissionReport())
	ctx := context.Background()
	relPod, err := a.Acquire(ctx, LanePods)
	if err != nil {
		t.Fatal(err)
	}
	relLight, err := a.Acquire(ctx, LaneLight)
	if err != nil {
		t.Fatal(err)
	}
	// pods(3) + light(2) mixed caps at min(3,2)=2; a third mixed job waits.
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := a.Acquire(short, LaneLight); err == nil {
		t.Fatal("third mixed job acquired, want a wait")
	}
	relPod()
	relLight()
}

func TestAdmissionSoloReserved(t *testing.T) {
	a := NewAdmission(admissionReport())
	rel, err := a.Acquire(context.Background(), LaneSolo)
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := a.Acquire(short, LaneSolo); err == nil {
		t.Fatal("second solo job acquired, want a wait")
	}
	rel()
}

func TestAdmissionNoLane(t *testing.T) {
	a := NewAdmission(Report{})
	_, err := a.Acquire(context.Background(), LaneLight)
	if !errors.Is(err, ErrNoLane) {
		t.Fatalf("err = %v, want ErrNoLane", err)
	}
}

func TestAdmissionBoundsConcurrentCallsPerModel(t *testing.T) {
	a := NewAdmission(Report{
		Solo: &Slot{Model: "solo", Context: 32768},
		SwarmLight: &Swarm{
			Class: "light", Slots: 3, Context: 8192,
			Groups: []Group{
				{Model: "small", Context: 8192, Slots: 2},
				{Model: "other", Context: 8192, Slots: 1},
			},
		},
	})
	ctx := context.Background()
	rel1, err := a.AcquireModel(ctx, "small")
	if err != nil {
		t.Fatal(err)
	}
	rel2, err := a.AcquireModel(ctx, "small")
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := a.AcquireModel(short, "small"); err == nil {
		t.Fatal("third call acquired, want a wait at the group bound")
	}
	rel1()
	rel3, err := a.AcquireModel(ctx, "small")
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	rel2()
	rel3()

	// An unnamed model is bounded to one, not left unlimited.
	relOther, err := a.AcquireModel(ctx, "unplanned")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AcquireModel(short, "unplanned"); err == nil {
		t.Fatal("second call to an unnamed model acquired, want one conservative slot")
	}
	relOther()
}

func TestAdmissionPrefersTheWiderHeterogeneousPlan(t *testing.T) {
	a := NewAdmission(Report{
		Solo:             &Slot{Model: "solo", Context: 32768},
		SwarmPods:        &Swarm{Class: "pods", Slots: 2, Context: 8192},
		SwarmHeteroPods:  &Swarm{Class: "pods", Slots: 4, Context: 8192},
		SwarmLight:       &Swarm{Class: "light", Slots: 3, Context: 8192},
		SwarmHeteroLight: &Swarm{Class: "light", Slots: 3, Context: 8192},
	})
	if got := a.MaxConcurrentJobs(); got != 4 {
		t.Fatalf("MaxConcurrentJobs = %d, want the wider hetero plan (4)", got)
	}
	pods, light := a.Plans()
	if pods == nil || pods.Slots != 4 {
		t.Fatalf("pods plan = %+v, want 4 slots", pods)
	}
	if light == nil || light.Slots != 3 {
		t.Fatalf("light plan = %+v, want the homogeneous tie (3 slots)", light)
	}
}
