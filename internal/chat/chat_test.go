package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/browser"
	"github.com/tcs76321/athanor/internal/hitl"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/recipe"
	"github.com/tcs76321/athanor/internal/store"
	"github.com/tcs76321/athanor/migrations"
)

func TestRouteMessage(t *testing.T) {
	tests := []struct {
		name       string
		scope      Scope
		hasProject bool
		msg        string
		want       Intent
	}{
		{"help", ScopeGlobal, false, "/help", IntentHelp},
		{"status", ScopeGlobal, false, "What's the status?", IntentStatus},
		{"jobs", ScopeProject, true, "/jobs", IntentJobs},
		{"read", ScopeProject, true, "/read internal/store/store.go", IntentReadFile},
		{"read global", ScopeGlobal, false, "/read internal/store/store.go", IntentHelp},
		{"search", ScopeProject, true, "/search BeginTx", IntentSearch},
		{"job", ScopeGlobal, false, "/job abc", IntentJob},
		{"artifact", ScopeProject, true, "/artifact art-1", IntentArtifact},
		{"unknown", ScopeProject, true, "/bogus", IntentHelp},
		{"fetch", ScopeGlobal, false, "/fetch https://example.com", IntentFetch},
		{"browse", ScopeGlobal, false, "/browse https://example.com", IntentBrowse},
		{"new project workshop", ScopeWorkshop, false, "/new Build a tiny CLI", IntentNewProject},
		{"new project global", ScopeGlobal, false, "/new Build a tiny CLI", IntentHelp},
		{"run project", ScopeProject, true, "/run Build a tiny CLI", IntentRun},
		{"run global", ScopeGlobal, false, "/run Build a tiny CLI", IntentHelp},
		{"natural read", ScopeProject, true, "read internal/chat/route.go", IntentReadFile},
		{"explain failure", ScopeProject, true, "Why did the build fail?", IntentExplainFailure},
		{"answer", ScopeProject, true, "What is this project trying to do?", IntentAnswer},
		{"unknown command", ScopeGlobal, false, "/wat", IntentHelp},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := RouteMessage(tc.scope, tc.hasProject, tc.msg)
			if got.Intent != tc.want {
				t.Fatalf("intent = %q, want %q (route %+v)", got.Intent, tc.want, got)
			}
		})
	}
}

func TestValidateScope(t *testing.T) {
	if err := ValidateScope(ScopeProject, ""); err == nil {
		t.Fatal("project scope without a project should fail")
	}
	if err := ValidateScope(ScopeGlobal, "p1"); err == nil {
		t.Fatal("global scope with a project should fail")
	}
	if err := ValidateScope(ScopeGlobal, ""); err != nil {
		t.Fatal(err)
	}
}

type fakeFetcher struct {
	calls int
	url   string
	err   error
}

func (f *fakeFetcher) Fetch(ctx context.Context, rawURL string) (Fetched, error) {
	f.calls++
	f.url = rawURL
	if f.err != nil {
		return Fetched{}, f.err
	}
	return Fetched{
		URL: rawURL, FinalURL: rawURL, Title: "Example",
		Markdown: "Example body about a small REST endpoint.",
		Status:   200, Mode: "readability",
	}, nil
}

type fakeGenerator struct {
	calls int
	reply string
	err   error
}

func (f *fakeGenerator) Generate(ctx context.Context, system, user string) (Generation, error) {
	f.calls++
	if f.err != nil {
		return Generation{}, f.err
	}
	return Generation{Content: f.reply, Model: "fake", PromptTokens: 10, CompletionTokens: 5}, nil
}

type fakeBrowser struct{ calls int }

func (f *fakeBrowser) Run(ctx context.Context, req browser.Request) (browser.Result, error) {
	f.calls++
	return browser.Result{URL: req.URL, Title: "JS Example", Markdown: "rendered page", Status: 200}, nil
}

type fakeReviews struct{ ids []string }

func (f *fakeReviews) Queue(ctx context.Context, limit int) ([]string, error) { return f.ids, nil }

type fakeRecipes struct {
	pin  recipe.Pin
	has  bool
	list []recipe.Record
}

func (f *fakeRecipes) Pinned(ctx context.Context, projectID string) (recipe.Pin, bool, error) {
	return f.pin, f.has, nil
}
func (f *fakeRecipes) List(ctx context.Context, status recipe.Status, limit int) ([]recipe.Record, error) {
	return f.list, nil
}
func (f *fakeRecipes) Get(ctx context.Context, id, version string) (recipe.Record, error) {
	for _, r := range f.list {
		if r.ID == id && r.Version == version {
			return r, nil
		}
	}
	return recipe.Record{}, recipe.ErrNotFound
}

type fakeApprovals struct {
	pending []hitl.Request
	decided string
}

func (f *fakeApprovals) Pending(ctx context.Context) ([]hitl.Request, error) { return f.pending, nil }
func (f *fakeApprovals) Get(ctx context.Context, id string) (hitl.Request, error) {
	for _, r := range f.pending {
		if r.ID == id {
			return r, nil
		}
	}
	return hitl.Request{}, errors.New("request not found")
}
func (f *fakeApprovals) Decide(ctx context.Context, id, action, note string, deferFor time.Duration) (hitl.Request, error) {
	f.decided = id
	return hitl.Request{ID: id}, nil
}

type fakeEnqueuer struct{ ids []string }

func (f *fakeEnqueuer) Enqueue(id string) { f.ids = append(f.ids, id) }

type fakeFreezer struct{ frozen bool }

func (f fakeFreezer) Frozen() bool { return f.frozen }

type fixture struct {
	svc       *Service
	repo      *Repo
	projects  *project.Repo
	jobs      *job.Repository
	arts      *artifact.Store
	project   project.Project
	job       job.Job
	artifact  artifact.Artifact
	gen       *fakeGenerator
	fetch     *fakeFetcher
	engine    *fakeEnqueuer
	freezer   fakeFreezer
	reviews   *fakeReviews
	recipes   *fakeRecipes
	approvals *fakeApprovals
	browser   *fakeBrowser
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := store.Migrate(s.DB(), migrations.FS, ""); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	projects := project.NewRepo(s)
	repoRoot := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repoRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("# demo\n\nThe goal is to build a small REST endpoint.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, task, err := projects.CreateInferred(ctx, "demo", "Build a small REST endpoint with tests.", repoRoot, nil)
	if err != nil {
		t.Fatal(err)
	}
	jobs := job.NewRepository(s)
	j, err := jobs.Create(ctx, task.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	arts := artifact.NewStore(s, filepath.Join(dir, "artifacts"))
	a, err := arts.CreateDraft(ctx, p.ID, artifact.KindDocument, []byte("A draft report about the endpoint."))
	if err != nil {
		t.Fatal(err)
	}
	gen := &fakeGenerator{reply: "The project aims to build a small REST endpoint [S1]. The artifact says it is a draft [S2]."}
	fetch := &fakeFetcher{}
	engine := &fakeEnqueuer{}
	freezer := fakeFreezer{}
	reviews := &fakeReviews{ids: []string{a.ID}}
	recipes := &fakeRecipes{}
	approvals := &fakeApprovals{}
	browserSvc := &fakeBrowser{}
	repo := NewRepo(s)
	svc := New(Deps{Repo: repo, Store: s, Projects: projects, Jobs: jobs, Artifacts: arts,
		Generator: gen, Fetcher: fetch, Browser: browserSvc, Engine: engine, Freezer: freezer,
		Reviews: reviews, Recipes: recipes, Approvals: approvals})
	return &fixture{svc: svc, repo: repo, projects: projects, jobs: jobs, arts: arts,
		project: p, job: j, artifact: a, gen: gen, fetch: fetch, engine: engine, freezer: freezer,
		reviews: reviews, recipes: recipes, approvals: approvals, browser: browserSvc}
}

func TestAskProjectAnswerPersistsCitationAndSources(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID,
		Message: "What is this project trying to do?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Intent != IntentAnswer {
		t.Fatalf("intent = %q", res.Intent)
	}
	if res.EngineOnly {
		t.Fatal("expected a model answer")
	}
	if res.Conversation.Scope != ScopeProject || res.Conversation.ProjectID != f.project.ID {
		t.Fatalf("conversation = %+v", res.Conversation)
	}
	if len(res.Sources) == 0 {
		t.Fatal("expected sources")
	}
	if len(res.Citations) == 0 {
		t.Fatal("expected validated citations")
	}
	msgs, err := f.repo.Messages(context.Background(), res.Conversation.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("messages = %+v", msgs)
	}
	srcs, err := f.repo.SourcesForMessage(context.Background(), res.Assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs) == 0 {
		t.Fatal("expected persisted sources")
	}
	cites, err := f.repo.CitationsForMessage(context.Background(), res.Assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cites) == 0 {
		t.Fatal("expected persisted citations")
	}
}

func TestAskReadFileAndTraversalRejected(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/read README.md",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.EngineOnly {
		t.Fatalf("expected model answer, got engine-only: %s", res.Assistant.Content)
	}
	found := false
	for _, s := range res.Sources {
		if s.Kind == "file" && strings.Contains(s.Content, "small REST endpoint") {
			found = true
		}
	}
	if !found {
		t.Fatalf("file source missing: %+v", res.Sources)
	}

	res, err = f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/read ../etc/passwd",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly {
		t.Fatal("traversal must be an engine-only refusal")
	}
	if !strings.Contains(res.Assistant.Content, "could not read") {
		t.Fatalf("refusal = %q", res.Assistant.Content)
	}
	if f.gen.calls != 1 { // only the successful read reached the model
		t.Fatalf("generator calls = %d, want 1", f.gen.calls)
	}
}

func TestWorkshopNewProjectIsExplicitAndDurable(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeWorkshop, Message: "/new Build a tiny CLI that prints the date.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "Created project") {
		t.Fatalf("reply = %q", res.Assistant.Content)
	}
	projects, err := f.projects.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 2 {
		t.Fatalf("projects = %d, want 2", len(projects))
	}
}

func TestProjectRunStartsAJobAndEnqueuesIt(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID,
		Message: "/run Add a health endpoint with a test.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "Started") {
		t.Fatalf("reply = %q", res.Assistant.Content)
	}
	if len(f.engine.ids) != 1 {
		t.Fatalf("enqueued = %+v", f.engine.ids)
	}
	jobs, err := f.jobs.ByProject(context.Background(), f.project.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d, want the setup job plus the new run", len(jobs))
	}
}

func TestProjectRunRefusedWhenFrozen(t *testing.T) {
	f := setup(t)
	f.svc.deps.Freezer = fakeFreezer{frozen: true}
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/run Add a test.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "frozen") {
		t.Fatalf("reply = %q", res.Assistant.Content)
	}
	if len(f.engine.ids) != 0 {
		t.Fatalf("frozen run enqueued %+v", f.engine.ids)
	}
}

func TestGlobalNewProjectIsRefused(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeGlobal, Message: "/new Build a tiny CLI.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "Workshop") {
		t.Fatalf("reply = %q", res.Assistant.Content)
	}
}

func TestPlanReviewRecipeAndApproveSurfaces(t *testing.T) {
	f := setup(t)

	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/plan",
	})
	if err != nil {
		t.Fatal(err)
	}
	foundPlan := false
	for _, s := range res.Sources {
		if s.Kind == "plan" {
			foundPlan = true
		}
	}
	if !foundPlan {
		t.Fatalf("plan source missing: %+v", res.Sources)
	}

	res, err = f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/review"})
	if err != nil {
		t.Fatal(err)
	}
	foundReview := false
	for _, s := range res.Sources {
		if s.Kind == "review" {
			foundReview = true
		}
	}
	if !foundReview {
		t.Fatalf("review source missing: %+v", res.Sources)
	}

	res, err = f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/browse https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	foundBrowser := false
	for _, s := range res.Sources {
		if s.Kind == "web" && strings.Contains(s.Content, "rendered page") {
			foundBrowser = true
		}
	}
	if !foundBrowser || f.browser.calls != 1 {
		t.Fatalf("browser source missing: %+v calls=%d", res.Sources, f.browser.calls)
	}

	res, err = f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/recipe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "base pod") {
		t.Fatalf("recipe reply = %q", res.Assistant.Content)
	}

	f.recipes.list = []recipe.Record{{ID: "python-base", Version: "3.12.7",
		Technology: "python", Status: recipe.StatusApproved,
		Manifest: recipe.Manifest{Image: "ghcr.io/x/python"}, Digest: testDigestChat}}
	res, err = f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/recipe list"})
	if err != nil {
		t.Fatal(err)
	}
	foundRecipe := false
	for _, s := range res.Sources {
		if s.Kind == "recipe" {
			foundRecipe = true
		}
	}
	if !foundRecipe {
		t.Fatalf("recipe source missing: %+v", res.Sources)
	}

	f.approvals.pending = []hitl.Request{{ID: "h1", ProjectID: f.project.ID, Type: "git_push", Severity: "high", Status: hitl.StatusPending}}
	res, err = f.svc.Ask(context.Background(), AskInput{Scope: ScopeProject, ProjectID: f.project.ID, Message: "/approve"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "h1") {
		t.Fatalf("approval list = %q", res.Assistant.Content)
	}
	if _, err := f.svc.Ask(context.Background(), AskInput{Scope: ScopeProject, ProjectID: f.project.ID, Message: "/approve h1 looks good"}); err != nil {
		t.Fatal(err)
	}
	if f.approvals.decided != "h1" {
		t.Fatalf("decided = %q", f.approvals.decided)
	}

	// The global surface is read-only: it must not list or approve.
	res, err = f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/approve"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Assistant.Content, "h1") || !strings.Contains(res.Assistant.Content, "project-scoped") {
		t.Fatalf("global approval list = %q", res.Assistant.Content)
	}
	f.approvals.decided = ""
	if _, err := f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/approve h1"}); err != nil {
		t.Fatal(err)
	}
	if f.approvals.decided != "" {
		t.Fatalf("global chat approved %q", f.approvals.decided)
	}
}

const testDigestChat = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestAskFetchAddsWebSource(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeGlobal, Message: "/fetch https://example.com/docs",
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.fetch.calls != 1 || f.fetch.url != "https://example.com/docs" {
		t.Fatalf("fetch = %d %q", f.fetch.calls, f.fetch.url)
	}
	found := false
	for _, s := range res.Sources {
		if s.Kind == "web" && strings.Contains(s.Content, "Example body") {
			found = true
		}
	}
	if !found {
		t.Fatalf("web source missing: %+v", res.Sources)
	}
	if len(res.Citations) == 0 {
		t.Fatal("expected a citation")
	}
}

func TestAskFetchUnavailableIsHonest(t *testing.T) {
	f := setup(t)
	f.svc.deps.Fetcher = nil
	res, err := f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/fetch https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || !strings.Contains(res.Assistant.Content, "not configured") {
		t.Fatalf("reply = %q", res.Assistant.Content)
	}
}

func TestAskHelpNeverCallsModel(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{Scope: ScopeGlobal, Message: "/help"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly || f.gen.calls != 0 {
		t.Fatalf("help: engineOnly=%v calls=%d", res.EngineOnly, f.gen.calls)
	}
	if !strings.Contains(res.Assistant.Content, "/status") {
		t.Fatalf("help = %q", res.Assistant.Content)
	}
}

func TestUnknownCommandIsHonestAndModelFree(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/bogus",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.EngineOnly {
		t.Fatal("an unknown command must not call the model")
	}
	if !strings.Contains(res.Assistant.Content, "Unknown command") {
		t.Fatalf("reply = %q", res.Assistant.Content)
	}
}

func TestAskRejectsCrossScopeConversation(t *testing.T) {
	f := setup(t)
	res, err := f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeProject, ProjectID: f.project.ID, Message: "/status",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Ask(context.Background(), AskInput{
		Scope: ScopeGlobal, ConversationID: res.Conversation.ID, Message: "hello",
	})
	if err == nil {
		t.Fatal("expected a scope mismatch")
	}
}

func TestExtractCitations(t *testing.T) {
	srcs := []Source{{SourceID: "S1", Kind: "project", Ref: "p1", Label: "Project"}, {SourceID: "S2", Kind: "job", Ref: "j1", Label: "Job"}}
	got := extractCitations("a [S1] b [S2] [S1] [S9]", srcs)
	if len(got) != 2 || got[0].SourceID != "S1" || got[1].SourceID != "S2" {
		t.Fatalf("citations = %+v", got)
	}
}
