package learning

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/experience"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "learning.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := store.Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	return s
}

func seedExperience(t *testing.T, s *store.Store, id, projectID string, accepted bool, tokens, wall int) {
	t.Helper()
	_, err := s.DB().Exec(`
		INSERT INTO task_experiences
		  (id, job_id, project_id, task_id, capability, language, outcome, accepted,
		   tests_ran, tests_passed, tokens, wall_ms)
		VALUES (?, ?, ?, 'task-1', 'code', 'python', 'completed', ?, 1, ?, ?, ?)`,
		id, "job-"+id, projectID, boolInt(accepted), boolInt(accepted), tokens, wall)
	if err != nil {
		t.Fatal(err)
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func TestMineProjectBuildsStableLessons(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	seedExperience(t, st, "e1", "p1", true, 1000, 10000)
	seedExperience(t, st, "e2", "p1", true, 3000, 20000)
	seedExperience(t, st, "e3", "p1", false, 2000, 30000)

	svc := NewService(experience.NewRepo(st), NewRepo(st))
	first, err := svc.MineProject(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("lessons = %+v", first)
	}
	l := first[0]
	if l.Samples != 3 || l.Subject != "capability:code/python" {
		t.Fatalf("lesson = %+v", l)
	}
	if !strings.Contains(l.Statement, "2/3 accepted") || !strings.Contains(l.Statement, "tokens") {
		t.Fatalf("statement = %q", l.Statement)
	}
	if l.Status != "proposed" {
		t.Fatalf("status = %q", l.Status)
	}

	second, err := svc.MineProject(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].ID != l.ID {
		t.Fatalf("re-mine created a duplicate: %+v", second)
	}
	list, err := svc.List(ctx, "p1", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
}

func TestMineProjectNeedsSamples(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	seedExperience(t, st, "e1", "p1", true, 100, 100)
	svc := NewService(experience.NewRepo(st), NewRepo(st))
	lessons, err := svc.MineProject(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(lessons) != 0 {
		t.Fatalf("one sample produced a lesson: %+v", lessons)
	}
}
