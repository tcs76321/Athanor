package ui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tcs76321/athanor/internal/discovery"
	"github.com/tcs76321/athanor/internal/hitl"
	"github.com/tcs76321/athanor/internal/intake"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/planning"
	"github.com/tcs76321/athanor/internal/project"
	"golang.org/x/net/html"
)

type fakeDiscovery struct {
	mu       sync.Mutex
	sess     discovery.Session
	has      bool
	done     chan struct{}
	doneOnce sync.Once
}

func (f *fakeDiscovery) Generate(_ context.Context, projectID string, _ discovery.Request) (discovery.Session, error) {
	f.mu.Lock()
	f.has = true
	sess := f.sess
	f.mu.Unlock()
	if f.done != nil {
		f.doneOnce.Do(func() { close(f.done) })
	}
	return sess, nil
}

func (f *fakeDiscovery) Get(_ context.Context, _ string) (discovery.Session, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sess, f.has, nil
}

func (f *fakeDiscovery) Select(_ context.Context, _, optionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sess.SelectedID = optionID
	return nil
}

func (f *fakeDiscovery) Reset(_ context.Context, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.has = false
	return nil
}

type fakePlanning struct {
	mu   sync.Mutex
	sess planning.Session
	has  bool
}

func (f *fakePlanning) Generate(_ context.Context, _, _ string, _ planning.Request) (planning.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.has = true
	return f.sess, nil
}

func (f *fakePlanning) GenerateSingle(_ context.Context, _, _ string, _ planning.Request) (planning.Session, error) {
	return f.Generate(context.Background(), "", "", planning.Request{})
}

func (f *fakePlanning) Get(_ context.Context, _ string) (planning.Session, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sess, f.has, nil
}

func (f *fakePlanning) Select(_ context.Context, _ string, index int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sess.SelectedIndex = index
	return nil
}

func (f *fakePlanning) SelectByID(_ context.Context, _, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.sess.Candidates {
		if f.sess.Candidates[i].ID == id {
			f.sess.SelectedIndex = i
			return nil
		}
	}
	return nil
}

// setupIntake builds a UI wired to the guided-intake service with a project
// that has a selected direction and one ready plan.
func setupIntake(t *testing.T) *fixtures {
	t.Helper()
	fx := setup(t)
	p, err := fx.ui.deps.Projects.CreateGuided(context.Background(), project.Intent{
		Goal: "Write a daily news brief from approved sources.", OnRamp: project.OnRampExplore,
	})
	if err != nil {
		t.Fatal(err)
	}
	disc := &fakeDiscovery{has: true, sess: discovery.Session{
		ID: "s1", ProjectID: p.ID, Status: "ready", SelectedID: "o1",
		Options: []discovery.Option{{
			ID: "o1", Title: "Daily brief",
			Outcome: "One coherent daily update", Method: "Group by consequence",
			Check: "Five readers review it",
		}},
	}}
	plan := &fakePlanning{has: true, sess: planning.Session{
		ID: "ps1", ProjectID: p.ID, OptionID: "o1", Status: "ready", SelectedIndex: 0,
		Candidates: []planning.Candidate{{
			ID: "c1", Title: "Smallest slice", Summary: "A short daily brief.",
			Status: "ready",
			Tasks: []planning.Task{
				{Key: "baseline", Title: "Baseline", Description: "Read the sources.", Capability: "document", Criteria: []string{"baseline recorded"}},
				{Key: "write", Title: "Write", Description: "Write the brief.", Capability: "document", Criteria: []string{"brief exists"}, DependsOn: []string{"baseline"}},
			},
		}},
	}}
	svc := intake.New(intake.Deps{
		Projects: fx.ui.deps.Projects, Jobs: job.NewRepository(fx.ui.deps.Store),
		Discovery: disc, Planning: plan, Events: fx.ui.deps.Store,
	})
	fx.ui.deps.Intake = svc
	fx.project = p
	return fx
}

func postFormNoRedirect(t *testing.T, url string, form url.Values) *http.Response {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.PostForm(url, form)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestNewProjectRequiresOnlyGoal(t *testing.T) {
	fx := setup(t)
	form := url.Values{"goal": {"Compile a daily news brief from approved sources."}}
	resp := postFormNoRedirect(t, fx.ts.URL+"/ui/projects", form)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 303: %s", resp.StatusCode, b)
	}
	loc := resp.Header.Get("Location")
	if !strings.Contains(loc, "/onboarding") {
		t.Fatalf("redirect = %q, want onboarding", loc)
	}
}

func TestOnboardingIntentRendersOneGoalField(t *testing.T) {
	fx := setup(t)
	p, err := fx.ui.deps.Projects.CreateGuided(context.Background(), project.Intent{
		Goal: "Write a short essay about local-first software.",
	})
	if err != nil {
		t.Fatal(err)
	}
	fx.ui.deps.Intake = intake.New(intake.Deps{
		Projects: fx.ui.deps.Projects, Jobs: job.NewRepository(fx.ui.deps.Store),
		Discovery: &fakeDiscovery{}, Planning: &fakePlanning{}, Events: fx.ui.deps.Store,
	})
	resp, err := http.Get(fx.ts.URL + "/ui/projects/" + p.ID + "/onboarding")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "Acceptance criteria") {
		t.Fatal("new intake still renders an acceptance-criteria field")
	}
	if !strings.Contains(string(body), "Goal") || !strings.Contains(string(body), "Limits") || !strings.Contains(string(body), "Sources Athanor may read") {
		t.Fatal("intake page is missing the goal/limits/sources surface")
	}
}

func TestOnboardingPlanStageRendersSelectedPlan(t *testing.T) {
	fx := setupIntake(t)
	resp, err := http.Get(fx.ts.URL + "/ui/projects/" + fx.project.ID + "/onboarding")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	for _, want := range []string{"Chosen plan", "Approve plan and start", "Smallest slice", "plan_title", "Athanor plan editor", "Ask Athanor to revise"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("plan page missing %q", want)
		}
	}
}

func TestApproveSelectedPlanCreatesGraph(t *testing.T) {
	fx := setupIntake(t)
	form := url.Values{"action": {"approve"}, "candidate": {"c1"}}
	resp := postFormNoRedirect(t, fx.ts.URL+"/ui/projects/"+fx.project.ID+"/onboarding", form)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 303: %s", resp.StatusCode, b)
	}
	p, err := fx.ui.deps.Projects.Get(context.Background(), fx.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.ApprovedPlanID != "c1" {
		t.Fatalf("approved plan = %q, want c1", p.ApprovedPlanID)
	}
	tasks, err := fx.ui.deps.Projects.TasksByProject(context.Background(), fx.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("tasks = %d, want the plan's 2 tasks", len(tasks))
	}
}

func setupOnboardingIntent(t *testing.T) (*fixtures, *fakeDiscovery) {
	t.Helper()
	fx := setup(t)
	p, err := fx.ui.deps.Projects.CreateGuided(context.Background(), project.Intent{
		Goal: "Write a daily news brief from approved sources.", OnRamp: project.OnRampExplore,
		Boundaries: "No external publishing without review.\nNo outbound messages.",
	})
	if err != nil {
		t.Fatal(err)
	}
	disc := &fakeDiscovery{done: make(chan struct{})}
	fx.ui.deps.Intake = intake.New(intake.Deps{
		Projects: fx.ui.deps.Projects, Jobs: job.NewRepository(fx.ui.deps.Store),
		Discovery: disc, Planning: &fakePlanning{}, Events: fx.ui.deps.Store,
	})
	fx.project = p
	return fx, disc
}

func findClass(n *html.Node, class string) *html.Node {
	if n.Type == html.ElementNode {
		for _, a := range n.Attr {
			if a.Key == "class" {
				for _, c := range strings.Fields(a.Val) {
					if c == class {
						return n
					}
				}
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := findClass(c, class); got != nil {
			return got
		}
	}
	return nil
}

func elementChildren(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

func findForm(n *html.Node, action string) *html.Node {
	if n.Type == html.ElementNode && n.Data == "form" {
		for _, a := range n.Attr {
			if a.Key == "action" && a.Val == action {
				return n
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := findForm(c, action); got != nil {
			return got
		}
	}
	return nil
}

func countNestedForms(n *html.Node) int {
	count := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "form" {
			count++
		}
		count += countNestedForms(c)
	}
	return count
}

func findButtonValue(n *html.Node, value string) *html.Node {
	if n.Type == html.ElementNode && n.Data == "button" {
		for _, a := range n.Attr {
			if a.Key == "value" && a.Val == value {
				return n
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := findButtonValue(c, value); got != nil {
			return got
		}
	}
	return nil
}

func TestOnboardingIntentHasOneFormAndTwoColumnLayout(t *testing.T) {
	fx, _ := setupOnboardingIntent(t)
	_, body := get(t, fx.ts.URL+"/ui/projects/"+fx.project.ID+"/onboarding")
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	grid := findClass(doc, "onboard-grid")
	if grid == nil {
		t.Fatal("intake layout is missing the onboard grid")
	}
	if n := len(elementChildren(grid)); n != 2 {
		t.Fatalf("onboard grid has %d direct children, want rail + main", n)
	}
	form := findForm(doc, "/ui/projects/"+fx.project.ID+"/onboarding")
	if form == nil {
		t.Fatal("intake form not found")
	}
	if n := countNestedForms(form); n != 0 {
		t.Fatalf("intake form contains %d nested forms; Generate directions cannot submit", n)
	}
	if findButtonValue(form, "discover") == nil {
		t.Fatal("Generate directions is not inside the intake form")
	}
}

func TestOnboardingRendersIndividualLimits(t *testing.T) {
	fx, _ := setupOnboardingIntent(t)
	_, body := get(t, fx.ts.URL+"/ui/projects/"+fx.project.ID+"/onboarding")
	for _, want := range []string{"data-list-editor", `name="limits"`, "Check &amp; add", "No external publishing"} {
		if !strings.Contains(body, want) {
			t.Errorf("limits editor missing %q", want)
		}
	}
	if strings.Contains(body, `name="boundaries"`) {
		t.Fatal("old boundaries textarea is still rendered")
	}
	if got := strings.Count(body, `name="limits"`); got < 3 {
		t.Fatalf("limits inputs = %d, want one per limit plus the draft", got)
	}
}

func TestFormBoundariesRepeatedAndLegacy(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{
		"limits": {"  No publishing  ", "", "No publishing", "No outbound messages"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := req.ParseForm(); err != nil {
		t.Fatal(err)
	}
	if got, want := formBoundaries(req), "No publishing\nNo outbound messages"; got != want {
		t.Fatalf("formBoundaries = %q, want %q", got, want)
	}

	legacy := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{
		"boundaries": {"one\ntwo"},
	}.Encode()))
	legacy.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := legacy.ParseForm(); err != nil {
		t.Fatal(err)
	}
	if got := formBoundaries(legacy); got != "one\ntwo" {
		t.Fatalf("legacy boundaries = %q", got)
	}
}

func TestOnboardingDiscoverStartsDirections(t *testing.T) {
	fx, disc := setupOnboardingIntent(t)
	form := url.Values{
		"action": {"discover"}, "onramp": {"explore"},
		"goal": {"Write a daily news brief from approved sources."},
	}
	resp := postFormNoRedirect(t, fx.ts.URL+"/ui/projects/"+fx.project.ID+"/onboarding", form)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 303: %s", resp.StatusCode, b)
	}
	select {
	case <-disc.done:
	case <-time.After(3 * time.Second):
		t.Fatal("discovery was not started")
	}
}

func TestAccessRequestSavesIntentAndFilesRequest(t *testing.T) {
	fx := setupIntake(t)
	form := url.Values{
		"goal":   {"Updated daily brief goal."},
		"source": {"https://example.com/feed"},
		"onramp": {"explore"},
	}
	resp := postFormNoRedirect(t, fx.ts.URL+"/ui/projects/"+fx.project.ID+"/access", form)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 303: %s", resp.StatusCode, b)
	}
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "requested=1") {
		t.Fatalf("redirect = %q, want requested notice", loc)
	}
	p, err := fx.ui.deps.Projects.Get(context.Background(), fx.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Goal != "Updated daily brief goal." {
		t.Fatalf("goal = %q, want the access request to save the edit", p.Goal)
	}
	pending, err := fx.repo.Pending(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, req := range pending {
		if req.Type == hitl.TypeNetworkAccess {
			found = true
		}
	}
	if !found {
		t.Fatalf("no network access request in %+v", pending)
	}
}

func TestSettingsIntentUpdatesProject(t *testing.T) {
	fx := setupIntake(t)
	form := url.Values{
		"goal":       {"Write a weekly brief instead of a daily one."},
		"boundaries": {"No external publishing."},
		"sources":    {"https://example.com/feed"},
	}
	resp := postFormNoRedirect(t, fx.ts.URL+"/ui/projects/"+fx.project.ID+"/intent", form)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 303: %s", resp.StatusCode, b)
	}
	p, err := fx.ui.deps.Projects.Get(context.Background(), fx.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Goal != "Write a weekly brief instead of a daily one." {
		t.Fatalf("goal = %q", p.Goal)
	}
	if p.Boundaries != "No external publishing." {
		t.Fatalf("boundaries = %q", p.Boundaries)
	}
	if len(p.Sources) != 1 {
		t.Fatalf("sources = %v", p.Sources)
	}
}

// TestOnboardingFailedPlanIsNotReviewable pins the all-plans switcher: a
// failed candidate stays visible with its error, but it is not offered as a
// selectable plan. Before this guard the button rendered and the handler
// refused the click with "candidate ... is failed, not ready".
func TestOnboardingFailedPlanIsNotReviewable(t *testing.T) {
	fx := setup(t)
	p, err := fx.ui.deps.Projects.CreateGuided(context.Background(), project.Intent{
		Goal: "Write a daily news brief from approved sources.", OnRamp: project.OnRampExplore,
	})
	if err != nil {
		t.Fatal(err)
	}
	disc := &fakeDiscovery{has: true, sess: discovery.Session{
		ID: "s1", ProjectID: p.ID, Status: "ready", SelectedID: "o1",
		Options: []discovery.Option{{
			ID: "o1", Title: "Daily brief", Outcome: "One coherent daily update",
			Method: "Group by consequence", Check: "Five readers review it",
		}},
	}}
	plan := &fakePlanning{has: true, sess: planning.Session{
		ID: "ps1", ProjectID: p.ID, OptionID: "o1", Status: "ready", SelectedIndex: 0,
		Candidates: []planning.Candidate{
			{
				ID: "c1", Title: "Ready slice", Summary: "A short daily brief.", Status: "ready",
				Tasks: []planning.Task{{Key: "write", Title: "Write", Capability: "document"}},
			},
			{
				ID: "c2", Title: "Failed slice", Summary: "A plan that did not expand.",
				Status: "failed", Error: "planning: response contains no complete plan objects",
			},
		},
	}}
	fx.ui.deps.Intake = intake.New(intake.Deps{
		Projects: fx.ui.deps.Projects, Jobs: job.NewRepository(fx.ui.deps.Store),
		Discovery: disc, Planning: plan, Events: fx.ui.deps.Store,
	})

	resp, err := http.Get(fx.ts.URL + "/ui/projects/" + p.ID + "/onboarding")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	if !strings.Contains(page, "Failed slice") || !strings.Contains(page, "planning: response contains no complete plan objects") {
		t.Fatalf("failed plan or its error is missing from the page")
	}
	if got := strings.Count(page, `value="select_plan"`); got != 1 {
		t.Fatalf("select_plan buttons = %d, want 1 (only the ready plan)", got)
	}
}
