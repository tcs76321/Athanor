package readmodel

import (
	"context"
	"testing"

	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
)

func TestListReads(t *testing.T) {
	m, s := openModel(t)
	ctx := context.Background()
	db := s.DB()

	repo := project.NewRepo(s)
	p, task, err := repo.Create(ctx, "seed-project", project.CapabilityText,
		"Write a short essay about local-first software.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	j, err := job.NewRepository(s).Create(ctx, task.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE jobs SET state='failed', updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=?`, j.ID); err != nil {
		t.Fatal(err)
	}

	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, q)
		}
	}
	mustExec(`INSERT INTO alarms (id,category,level,message) VALUES ('a1','resource','warning','seed alarm')`)
	mustExec(`INSERT INTO actions (id,job_id,seq,tool,status) VALUES ('act1',?,1,'read_file','succeeded')`, j.ID)
	mustExec(`INSERT INTO hitl_requests (id,type,severity,status) VALUES ('h1','task_escalation','high','pending')`)
	mustExec(`INSERT INTO quarantined_files (sha256,relpath,reason,source_size,stored_path,ingested_at,pipeline)
	          VALUES ('s1','bad.bin','seed reason',1,'/tmp/bad','2026-01-01T00:00:00Z','ingress')`)
	if err := s.PutSystemState(ctx, "seed-key", "seed-value"); err != nil {
		t.Fatal(err)
	}
	mustExec(`INSERT INTO daydream_logs (id,action,started_at,finished_at) VALUES ('d1','memory_consolidation','2026-01-01T00:00:00Z','2026-01-01T00:00:01Z')`)
	mustExec(`INSERT INTO compacted_memory
	          (id,kind,profile_type,profile_state,input_hash,template_version,persona,temperature,
	           source_bytes,compacted_bytes,content)
	          VALUES ('c1','deterministic','log','episodic','i1','v1','security',0.0,10,5,'compacted seed')`)
	mustExec(`INSERT INTO context_chunks
	          (id,source_relpath,source_hash,lang,kind,byte_start,byte_end,line_start,line_end,content_hash,content)
	          VALUES ('ch1','a.go','sh1','go','header',0,1,1,1,'chh1','chunk seed')`)
	mustExec(`INSERT INTO dormant_index (chunk_id,summary,summary_status) VALUES ('ch1','dormant seed','ready')`)
	mustExec(`INSERT INTO memory_embeddings (owner_id,source_kind,model,dim,vector,content_hash)
	          VALUES ('o1','memo','m1',2,x'0000','eh1')`)
	mustExec(`INSERT INTO indexed_sources (project_id,relpath,lang,size,mtime_unix,source_hash)
	          VALUES (?, 'a.go','go',12,1,'ih1')`, p.ID)
	mustExec(`INSERT INTO context_active (scope_id,chunk_id) VALUES ('scope1','ch1')`)

	if n, err := m.ActiveAlarmCount(ctx); err != nil || n != 1 {
		t.Fatalf("ActiveAlarmCount = %d, %v", n, err)
	}
	if n, err := m.RecentFailureCount(ctx); err != nil || n != 1 {
		t.Fatalf("RecentFailureCount = %d, %v", n, err)
	}
	if n, err := m.ActiveJobCount(ctx); err != nil || n != 0 {
		t.Fatalf("ActiveJobCount = %d, %v", n, err)
	}
	if latest, err := m.LatestJob(ctx, p.ID); err != nil || !latest.Found || latest.ID != j.ID {
		t.Fatalf("LatestJob = %+v, %v", latest, err)
	}
	if n, err := m.ArtifactCount(ctx, p.ID); err != nil || n != 0 {
		t.Fatalf("ArtifactCount = %d, %v", n, err)
	}
	if n, err := m.TaskCount(ctx, p.ID); err != nil || n != 1 {
		t.Fatalf("TaskCount = %d, %v", n, err)
	}

	if got, err := m.ListAlarms(ctx, 10, true); err != nil || len(got) != 1 {
		t.Fatalf("ListAlarms active = %d, %v", len(got), err)
	}
	if got, err := m.ListAlarms(ctx, 10, false); err != nil || len(got) != 1 {
		t.Fatalf("ListAlarms all = %d, %v", len(got), err)
	}
	if got, err := m.ListFailedJobs(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListFailedJobs = %d, %v", len(got), err)
	}
	if got, err := m.ListRuns(ctx, "failed", p.ID, 10); err != nil || len(got) != 1 || got[0].ProjectName != "seed-project" {
		t.Fatalf("ListRuns = %+v, %v", got, err)
	}
	if got, err := m.ListActions(ctx, j.ID); err != nil || len(got) != 1 {
		t.Fatalf("ListActions = %d, %v", len(got), err)
	}
	if got, err := m.ListDecisions(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListDecisions = %d, %v", len(got), err)
	}
	if got, err := m.ListQuarantine(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListQuarantine = %d, %v", len(got), err)
	}
	if got, err := m.ListState(ctx, 10); err != nil || len(got) < 1 {
		t.Fatalf("ListState = %d, %v", len(got), err)
	}
	if got, err := m.ListDaydream(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListDaydream = %d, %v", len(got), err)
	}
	if got, err := m.ListCompacted(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListCompacted = %d, %v", len(got), err)
	}
	if got, err := m.GetCompacted(ctx, "c1"); err != nil || got.Content != "compacted seed" {
		t.Fatalf("GetCompacted = %+v, %v", got, err)
	}
	if got, err := m.ListChunks(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListChunks = %d, %v", len(got), err)
	}
	if got, err := m.GetChunk(ctx, "ch1"); err != nil || string(got.Content) != "chunk seed" {
		t.Fatalf("GetChunk = %+v, %v", got, err)
	}
	if got, err := m.ListDormant(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListDormant = %d, %v", len(got), err)
	}
	if got, err := m.ListEmbeddings(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListEmbeddings = %d, %v", len(got), err)
	}
	if got, err := m.ListSources(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListSources = %d, %v", len(got), err)
	}
	if got, err := m.ListActive(ctx, 10); err != nil || len(got) != 1 {
		t.Fatalf("ListActive = %d, %v", len(got), err)
	}
	if got, err := m.MemoryCounts(ctx); err != nil || got.Compacted != 1 || got.Chunks != 1 || got.Dormant != 1 || got.Embeddings != 1 {
		t.Fatalf("MemoryCounts = %+v, %v", got, err)
	}
	if got, err := m.RuntimeCounts(ctx); err != nil || got.Jobs != 1 || got.Quarantined != 1 {
		t.Fatalf("RuntimeCounts = %+v, %v", got, err)
	}
}
