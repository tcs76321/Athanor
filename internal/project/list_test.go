package project

import (
	"context"
	"testing"
)

func TestListOrdersByPriorityAndReturnsFullRows(t *testing.T) {
	r, _ := openRepo(t)
	ctx := context.Background()
	low, _, err := r.Create(ctx, "low", CapabilityText, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	high, _, err := r.Create(ctx, "high", CapabilityText, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	medium, _, err := r.Create(ctx, "medium", CapabilityText, validGoal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetPriority(ctx, low.ID, PriorityLow); err != nil {
		t.Fatal(err)
	}
	if err := r.SetPriority(ctx, high.ID, PriorityHigh); err != nil {
		t.Fatal(err)
	}

	list, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("List returned %d projects, want 3", len(list))
	}
	want := []string{high.ID, medium.ID, low.ID}
	for i, id := range want {
		if list[i].ID != id {
			t.Fatalf("List[%d] = %s, want %s (priority order)", i, list[i].ID, id)
		}
		if list[i].Goal == "" {
			t.Fatalf("List[%d] lost the goal", i)
		}
	}
}

func TestCount(t *testing.T) {
	r, _ := openRepo(t)
	ctx := context.Background()
	if n, err := r.Count(ctx); err != nil || n != 0 {
		t.Fatalf("empty Count = %d, %v; want 0, nil", n, err)
	}
	if _, _, err := r.Create(ctx, "one", CapabilityText, validGoal, "", nil); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Count(ctx); err != nil || n != 1 {
		t.Fatalf("Count = %d, %v; want 1, nil", n, err)
	}
}
