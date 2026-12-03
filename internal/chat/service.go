package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tcs76321/athanor/internal/airlock/paths"
	"github.com/tcs76321/athanor/internal/artifact"
	"github.com/tcs76321/athanor/internal/browser"
	"github.com/tcs76321/athanor/internal/firstuse"
	"github.com/tcs76321/athanor/internal/hitl"
	"github.com/tcs76321/athanor/internal/job"
	"github.com/tcs76321/athanor/internal/project"
	"github.com/tcs76321/athanor/internal/recipe"
	"github.com/tcs76321/athanor/internal/store"
)

// Generation is one model reply plus its accounting.
type Generation struct {
	Content          string
	Model            string
	PromptTokens     int
	CompletionTokens int
}

// Generator is the single model-call seam. The production adapter wraps
// internal/llm; tests use a literal reply. The model receives prose context
// and returns prose; no tool schema exists anywhere in this interface.
type Generator interface {
	Generate(ctx context.Context, system, user string) (Generation, error)
}

// Fetched is one gateway-scoped web extraction. The chat service never opens a
// socket itself: the production adapter wraps the §21.5 Client + Reader.
type Fetched struct {
	URL       string
	FinalURL  string
	Title     string
	Markdown  string
	Status    int
	Truncated bool
	Mode      string
}

// Fetcher is the static web rung of the ladder. It must enforce the gateway
// policy; a fetcher that bypasses the gateway is a build error in the wiring,
// not a chat concern.
type Fetcher interface {
	Fetch(ctx context.Context, rawURL string) (Fetched, error)
}

// WebBrowser is the JS-rendered browser rung. The production service wraps the
// isolated Browser Pod runner; a nil value answers `/browse` honestly.
type WebBrowser interface {
	Run(ctx context.Context, req browser.Request) (browser.Result, error)
}

// Enqueuer starts a job (the engine). The chat layer never executes a job
// itself; it asks the daemon's engine to run the job it created.
type Enqueuer interface {
	Enqueue(jobID string)
}

// Freezer reports the §22 kill-switch state. A frozen daemon accepts no new
// chat-started work.
type Freezer interface {
	Frozen() bool
}

// ReviewQueue is the read-only review queue surface.
type ReviewQueue interface {
	Queue(ctx context.Context, limit int) ([]string, error)
}

// RecipeReader is the read-only recipe surface.
type RecipeReader interface {
	Pinned(ctx context.Context, projectID string) (recipe.Pin, bool, error)
	List(ctx context.Context, status recipe.Status, limit int) ([]recipe.Record, error)
	Get(ctx context.Context, id, version string) (recipe.Record, error)
}

// Approvals is the HITL queue. Chat can list pending requests and, by an
// explicit command, approve one; rejection stays in the Inbox UI.
type Approvals interface {
	Pending(ctx context.Context) ([]hitl.Request, error)
	Get(ctx context.Context, id string) (hitl.Request, error)
	Decide(ctx context.Context, id, action, note string, deferFor time.Duration) (hitl.Request, error)
}

// Deps wires the read model the engine uses to build a grounded reply.
type Deps struct {
	Repo      *Repo
	Store     *store.Store
	Projects  *project.Repo
	Jobs      *job.Repository
	Artifacts *artifact.Store
	Generator Generator
	Fetcher   Fetcher
	Browser   WebBrowser
	Engine    Enqueuer
	Freezer   Freezer
	Reviews   ReviewQueue
	Recipes   RecipeReader
	Approvals Approvals
}

// Service owns the engine-routed chat turn.
type Service struct {
	deps Deps

	maxHistory     int
	maxSources     int
	maxSourceBytes int
	maxReplyBytes  int
	maxFileBytes   int
	maxSearchHits  int
}

// SetFetcher wires the static web rung after the gateway is constructed. A
// daemon without one answers a project fetch with an honest "not configured"
// reply; it never opens a socket itself.
func (s *Service) SetFetcher(f Fetcher) {
	if s != nil {
		s.deps.Fetcher = f
	}
}

// SetBrowser wires the JS-rendered extraction rung after its runner exists.
func (s *Service) SetBrowser(b WebBrowser) {
	if s != nil {
		s.deps.Browser = b
	}
}

// SetReadSurfaces wires the optional review, recipe, and approval read
// surfaces after their services are constructed. nil keeps the corresponding
// command honest ("not available").
func (s *Service) SetReadSurfaces(reviews ReviewQueue, recipes RecipeReader, approvals Approvals) {
	if s == nil {
		return
	}
	s.deps.Reviews = reviews
	s.deps.Recipes = recipes
	s.deps.Approvals = approvals
}

// New returns a chat service. A nil Repo or Store is a construction error on
// first use; tests may omit the model generator to exercise the engine-only
// replies.
func New(deps Deps) *Service {
	return &Service{
		deps:           deps,
		maxHistory:     8,
		maxSources:     12,
		maxSourceBytes: 48 << 10,
		maxReplyBytes:  32 << 10,
		maxFileBytes:   16 << 10,
		maxSearchHits:  8,
	}
}

// AskInput is one user turn.
type AskInput struct {
	Scope          Scope
	ProjectID      string
	ConversationID string
	Message        string
}

// AskResult is the persisted outcome of one turn.
type AskResult struct {
	Conversation Conversation
	UserMessage  Message
	Assistant    Message
	Sources      []Source
	Citations    []Citation
	Intent       Intent
	RouteNote    string
	EngineOnly   bool
}

// Ask runs one engine-routed turn. The order is deliberate: route first, build
// sources, then (and only then) ask the model for prose. A model failure never
// erases the user's message.
func (s *Service) Ask(ctx context.Context, in AskInput) (AskResult, error) {
	if s == nil || s.deps.Repo == nil || s.deps.Store == nil {
		return AskResult{}, errors.New("chat: service is not configured")
	}
	if err := ValidateScope(in.Scope, in.ProjectID); err != nil {
		return AskResult{}, err
	}
	msg := strings.TrimSpace(in.Message)
	if msg == "" {
		return AskResult{}, errors.New("chat: message is empty")
	}
	if len(msg) > 16<<10 {
		msg = truncateText(msg, 16<<10)
	}
	projectID := strings.TrimSpace(in.ProjectID)
	var p project.Project
	if in.Scope == ScopeProject {
		var err error
		p, err = s.deps.Projects.Get(ctx, projectID)
		if err != nil {
			return AskResult{}, err
		}
	}

	route := RouteMessage(in.Scope, in.Scope == ScopeProject, msg)
	conv, err := s.resolveConversation(ctx, in, msg)
	if err != nil {
		return AskResult{}, err
	}
	history, err := s.deps.Repo.Messages(ctx, conv.ID, s.maxHistory)
	if err != nil {
		return AskResult{}, err
	}
	user, err := s.deps.Repo.AppendMessage(ctx, Message{
		ConversationID: conv.ID,
		Role:           "user",
		Content:        msg,
		Intent:         route.Intent,
		RouteNote:      route.Note,
	})
	if err != nil {
		return AskResult{}, err
	}
	result := AskResult{Conversation: conv, UserMessage: user, Intent: route.Intent, RouteNote: route.Note}

	// Engine-only routes never call the model. They are the honest path for
	// help, unavailable actions, and a failed read/search: the engine knows
	// what it can and cannot do, and must not let the model improvise.
	if route.Intent == IntentHelp {
		text := route.Note
		if text == "" {
			text = HelpText(in.Scope)
		}
		return s.finishEngineOnly(ctx, result, text)
	}
	if route.Intent == IntentNotEnabled {
		return s.finishEngineOnly(ctx, result, route.Note)
	}
	if route.Intent == IntentNewProject {
		if in.Scope != ScopeWorkshop {
			return s.finishEngineOnly(ctx, result, "Creating a project is available in the Workshop surface.")
		}
		if s.deps.Projects == nil {
			return s.finishEngineOnly(ctx, result, "Project storage is not available on this daemon.")
		}
		created, _, err := s.deps.Projects.CreateInferred(ctx, "", route.Arg, "", nil)
		if err != nil {
			return s.finishEngineOnly(ctx, result, "I could not create that project: "+err.Error())
		}
		return s.finishEngineOnly(ctx, result, fmt.Sprintf(
			"Created project **%s** (`%s`). Open its Chat tab to plan the work, or use the project page to set a repository, limits, and sources.",
			created.Name, created.ID))
	}
	if route.Intent == IntentRun {
		if in.Scope != ScopeProject {
			return s.finishEngineOnly(ctx, result, "Starting a run needs a project conversation.")
		}
		if s.deps.Freezer != nil && s.deps.Freezer.Frozen() {
			return s.finishEngineOnly(ctx, result, "Athanor is frozen. Unfreeze it with a reason before starting new work.")
		}
		if s.deps.Store == nil || s.deps.Jobs == nil || s.deps.Engine == nil {
			return s.finishEngineOnly(ctx, result, "The engine is not available on this daemon.")
		}
		task, err := s.deps.Projects.SubmitGoal(ctx, p.ID, route.Arg, nil)
		if err != nil {
			return s.finishEngineOnly(ctx, result, "I could not create the goal: "+err.Error())
		}
		jobID, err := firstuse.StartTaskJob(ctx, s.deps.Store, s.deps.Projects, s.deps.Jobs,
			s.deps.Engine, s.deps.Freezer, task.ID, p.ID)
		if err != nil {
			return s.finishEngineOnly(ctx, result, "I could not start the job: "+err.Error())
		}
		return s.finishEngineOnly(ctx, result, fmt.Sprintf(
			"Started **%s** as job `%s`. [Open the run](/ui/jobs/%s) to watch phases, tokens, and the artifact.",
			strings.TrimSpace(route.Arg), jobID, jobID))
	}
	if route.Intent == IntentApprove {
		// Approvals are a project-scoped write. The global read-only surface
		// must not be able to approve a git push or a network grant, and a
		// project conversation must not decide another project's request.
		if in.Scope != ScopeProject || p.ID == "" {
			return s.finishEngineOnly(ctx, result,
				"Approvals are project-scoped. Open the project's Chat tab to review and decide its requests.")
		}
		if s.deps.Approvals == nil {
			return s.finishEngineOnly(ctx, result, "The approval queue is not available on this daemon.")
		}
		arg := strings.TrimSpace(route.Arg)
		if arg == "" {
			pending, err := s.deps.Approvals.Pending(ctx)
			if err != nil {
				return s.finishEngineOnly(ctx, result, "I could not read the approval queue: "+err.Error())
			}
			var b strings.Builder
			n := 0
			for _, req := range pending {
				if req.ProjectID != p.ID {
					continue
				}
				if n == 0 {
					b.WriteString("Pending approvals for this project:\n\n")
				}
				n++
				detail := ""
				if strings.TrimSpace(req.PayloadJSON) != "" && req.PayloadJSON != "{}" {
					detail = " — " + truncateText(req.PayloadJSON, 240)
				}
				fmt.Fprintf(&b, "- `%s` — %s (%s)%s\n", req.ID, req.Type, req.Severity, detail)
			}
			if n == 0 {
				return s.finishEngineOnly(ctx, result, "No approvals are pending for this project.")
			}
			b.WriteString("\nUse `/approve <id> [note]` for an explicit approval. Rejection stays in the Inbox.")
			return s.finishEngineOnly(ctx, result, b.String())
		}
		fields := strings.Fields(arg)
		id := fields[0]
		note := strings.Join(fields[1:], " ")
		req, err := s.deps.Approvals.Get(ctx, id)
		if err != nil {
			return s.finishEngineOnly(ctx, result, "I could not load that request: "+err.Error())
		}
		if req.ProjectID != p.ID {
			return s.finishEngineOnly(ctx, result, "That request belongs to another project; open that project's chat to decide it.")
		}
		if req.Status != hitl.StatusPending {
			return s.finishEngineOnly(ctx, result, fmt.Sprintf("That request is already %s.", req.Status))
		}
		req, err = s.deps.Approvals.Decide(ctx, id, "approve", note, 0)
		if err != nil {
			return s.finishEngineOnly(ctx, result, "I could not approve that request: "+err.Error())
		}
		return s.finishEngineOnly(ctx, result, fmt.Sprintf("Approved `%s` (%s, %s) for this project.", req.ID, req.Type, req.Severity))
	}

	sources, engineReply, err := s.buildSources(ctx, in.Scope, p, route)
	if err != nil {
		// A failed read/search is an engine answer, not a job failure.
		return s.finishEngineOnly(ctx, result, "I could not read that evidence: "+err.Error())
	}
	result.Sources = sources
	if engineReply != "" {
		return s.finishEngineOnly(ctx, result, engineReply)
	}
	if len(sources) == 0 {
		return s.finishEngineOnly(ctx, result, "I found no project records for that question. Try `/status`, `/jobs`, or `/artifact <id>`.")
	}
	if s.deps.Generator == nil {
		return s.finishEngineOnly(ctx, result, "No chat model is configured. The engine can still answer explicit commands such as `/status` or `/artifact <id>`.")
	}

	system, prompt := buildPrompt(in.Scope, p, route, sources, history, msg)
	gen, err := s.deps.Generator.Generate(ctx, system, prompt)
	if err != nil {
		return result, fmt.Errorf("chat model: %w", err)
	}
	content := strings.TrimSpace(gen.Content)
	if content == "" {
		return s.finishEngineOnly(ctx, result, "The chat model returned an empty reply. The evidence is available in the source list.")
	}
	content = truncateText(content, s.maxReplyBytes)
	citations := extractCitations(content, sources)
	assistant, err := s.deps.Repo.AppendMessage(ctx, Message{
		ConversationID:   conv.ID,
		Role:             "assistant",
		Content:          content,
		Intent:           route.Intent,
		RouteNote:        route.Note,
		Model:            gen.Model,
		PromptTokens:     gen.PromptTokens,
		CompletionTokens: gen.CompletionTokens,
	})
	if err != nil {
		return result, err
	}
	if err := s.deps.Repo.AddSources(ctx, assistant.ID, sources); err != nil {
		return result, err
	}
	if err := s.deps.Repo.AddCitations(ctx, assistant.ID, citations); err != nil {
		return result, err
	}
	result.Assistant = assistant
	result.Citations = citations
	return result, nil
}

// Conversations returns recent threads for a surface.
func (s *Service) Conversations(ctx context.Context, scope Scope, projectID string, limit int) ([]Conversation, error) {
	if s == nil || s.deps.Repo == nil {
		return nil, errors.New("chat: service is not configured")
	}
	if scope != "" {
		if err := ValidateScope(scope, projectID); err != nil {
			return nil, err
		}
	}
	return s.deps.Repo.ListConversations(ctx, scope, projectID, limit)
}

// Conversation returns one thread and its messages.
func (s *Service) Conversation(ctx context.Context, id string) (Conversation, []Message, error) {
	if s == nil || s.deps.Repo == nil {
		return Conversation{}, nil, errors.New("chat: service is not configured")
	}
	conv, err := s.deps.Repo.GetConversation(ctx, id)
	if err != nil {
		return Conversation{}, nil, err
	}
	msgs, err := s.deps.Repo.Messages(ctx, id, 200)
	return conv, msgs, err
}

// Sources returns the engine evidence behind one assistant message.
func (s *Service) Sources(ctx context.Context, messageID string) ([]Source, error) {
	return s.deps.Repo.SourcesForMessage(ctx, messageID)
}

// Citations returns the validated citations behind one assistant message.
func (s *Service) Citations(ctx context.Context, messageID string) ([]Citation, error) {
	return s.deps.Repo.CitationsForMessage(ctx, messageID)
}

func (s *Service) resolveConversation(ctx context.Context, in AskInput, firstMessage string) (Conversation, error) {
	if id := strings.TrimSpace(in.ConversationID); id != "" {
		conv, err := s.deps.Repo.GetConversation(ctx, id)
		if err != nil {
			return Conversation{}, err
		}
		if conv.Scope != in.Scope || conv.ProjectID != strings.TrimSpace(in.ProjectID) {
			return Conversation{}, fmt.Errorf("chat: conversation %s belongs to a different scope", id)
		}
		return conv, nil
	}
	title := truncateText(strings.TrimSpace(firstMessage), 80)
	if title == "" {
		title = "New conversation"
	}
	return s.deps.Repo.CreateConversation(ctx, in.Scope, strings.TrimSpace(in.ProjectID), title)
}

func (s *Service) finishEngineOnly(ctx context.Context, r AskResult, text string) (AskResult, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		text = "No answer is available for that route."
	}
	assistant, err := s.deps.Repo.AppendMessage(ctx, Message{
		ConversationID: r.Conversation.ID,
		Role:           "assistant",
		Content:        text,
		Intent:         r.Intent,
		RouteNote:      r.RouteNote,
	})
	if err != nil {
		return r, err
	}
	r.Assistant = assistant
	r.EngineOnly = true
	return r, nil
}

// buildSources is the engine half of grounding. It returns the numbered
// evidence list and, when the engine can answer better than the model (a read
// failure, an empty result), a direct reply.
func (s *Service) buildSources(ctx context.Context, scope Scope, p project.Project, route Route) ([]Source, string, error) {
	b := &sourceBuilder{max: s.maxSources, maxBytes: s.maxSourceBytes}
	switch route.Intent {
	case IntentReadFile:
		if p.RepositoryPath == "" {
			return nil, "This project has no repository path, so there is no file to read.", nil
		}
		content, err := s.readProjectFile(p.RepositoryPath, route.Arg, s.maxFileBytes)
		if err != nil {
			return nil, "I could not read " + route.Arg + ": " + err.Error(), nil
		}
		b.add("file", route.Arg, "File: "+route.Arg, content)
	case IntentSearch:
		if p.RepositoryPath == "" {
			return nil, "This project has no repository path, so there is nothing to search.", nil
		}
		content, hits, err := s.searchProject(p.RepositoryPath, route.Arg, s.maxSearchHits)
		if err != nil {
			return nil, "I could not search the repository: " + err.Error(), nil
		}
		if hits == 0 {
			return nil, "No repository file matched " + strconv.Quote(route.Arg) + ".", nil
		}
		b.add("search", route.Arg, "Repository search: "+route.Arg, content)
	case IntentFetch:
		if s.deps.Fetcher == nil {
			return nil, "Web fetching is not configured on this daemon.", nil
		}
		fetched, err := s.deps.Fetcher.Fetch(ctx, route.Arg)
		if err != nil {
			return nil, "I could not fetch that page: " + err.Error(), nil
		}
		title := strings.TrimSpace(fetched.Title)
		if title == "" {
			title = fetched.URL
		}
		label := "Web: " + title
		content := fetched.Markdown
		if fetched.Truncated {
			content += "\n\n… (truncated by the gateway response cap)"
		}
		b.add("web", fetched.FinalURL, label, content)
	case IntentBrowse:
		if s.deps.Browser == nil {
			return nil, "JS-rendered browsing is not configured on this daemon.", nil
		}
		res, err := s.deps.Browser.Run(ctx, browser.Request{URL: route.Arg})
		if err != nil {
			return nil, "I could not browse that page: " + err.Error(), nil
		}
		title := strings.TrimSpace(res.Title)
		if title == "" {
			title = res.URL
		}
		content := res.Markdown
		if res.Truncated {
			content += "\n\n… (truncated by the browser cap)"
		}
		b.add("web", res.URL, "Browser: "+title, content)
	case IntentPlan:
		if scope != ScopeProject {
			return nil, "A plan needs a project conversation.", nil
		}
		s.addProject(b, p)
		if s.deps.Projects != nil {
			tasks, err := s.deps.Projects.TasksByProject(ctx, p.ID)
			if err != nil {
				return nil, "I could not read the plan: " + err.Error(), nil
			}
			b.add("plan", p.ID, "Project tasks", renderTasks(tasks))
		}
	case IntentReview:
		if s.deps.Reviews == nil || s.deps.Artifacts == nil {
			return nil, "The review queue is not available on this daemon.", nil
		}
		ids, err := s.deps.Reviews.Queue(ctx, 10)
		if err != nil {
			return nil, "I could not read the review queue: " + err.Error(), nil
		}
		if len(ids) == 0 {
			return nil, "The review queue is empty.", nil
		}
		for _, id := range ids {
			art, err := s.deps.Artifacts.Get(ctx, id)
			if err != nil {
				continue
			}
			b.add("review", art.ID,
				fmt.Sprintf("Review: %s v%d (%s)", art.Kind, art.Version, art.ProjectID),
				fmt.Sprintf("artifact: %s\nkind: %s\nversion: %d\nproject: %s\ncreated: %s",
					art.ID, art.Kind, art.Version, art.ProjectID, art.CreatedAt.Format(time.RFC3339)))
		}
	case IntentRecipe:
		if s.deps.Recipes == nil {
			return nil, "The recipe ledger is not available on this daemon.", nil
		}
		arg := strings.TrimSpace(route.Arg)
		if scope == ScopeProject && (arg == "" || arg == "pinned") {
			pin, ok, err := s.deps.Recipes.Pinned(ctx, p.ID)
			if err != nil {
				return nil, "I could not read the project recipe: " + err.Error(), nil
			}
			if ok {
				b.add("recipe", pin.RecipeID+"@"+pin.Version,
					"Pinned recipe: "+pin.RecipeID+"@"+pin.Version,
					fmt.Sprintf("recipe: %s\nversion: %s\nimage: %s\ndigest: %s\npinned: %s",
						pin.RecipeID, pin.Version, pin.Image, pin.Digest, pin.PinnedAt.Format(time.RFC3339)))
				return b.sources, "", nil
			}
			return nil, "This project uses the base pod; no recipe is pinned.", nil
		}
		if strings.HasPrefix(arg, "show ") {
			fields := strings.Fields(arg)
			if len(fields) < 3 {
				return nil, "Usage: /recipe show <id> <version>", nil
			}
			rec, err := s.deps.Recipes.Get(ctx, fields[1], fields[2])
			if err != nil {
				return nil, "I could not find that recipe: " + err.Error(), nil
			}
			b.add("recipe", rec.ID+"@"+rec.Version,
				"Recipe: "+rec.ID+"@"+rec.Version,
				fmt.Sprintf("status: %s\ntechnology: %s\nbase: %s\nimage: %s\ndigest: %s",
					rec.Status, rec.Technology, rec.Manifest.Base, rec.Manifest.Image, rec.Digest))
			return b.sources, "", nil
		}
		list, err := s.deps.Recipes.List(ctx, recipe.StatusApproved, 10)
		if err != nil {
			return nil, "I could not read the recipe ledger: " + err.Error(), nil
		}
		if len(list) == 0 {
			return nil, "No approved recipes are recorded.", nil
		}
		for _, rec := range list {
			b.add("recipe", rec.ID+"@"+rec.Version,
				"Recipe: "+rec.ID+"@"+rec.Version,
				fmt.Sprintf("status: %s\ntechnology: %s\nimage: %s\ndigest: %s",
					rec.Status, rec.Technology, rec.Manifest.Image, rec.Digest))
		}
	case IntentStatus:
		if scope == ScopeProject {
			active, _ := s.deps.Jobs.Active(ctx)
			active = filterJobsByProject(active, p.ID)
			recent, _ := s.deps.Jobs.ByProject(ctx, p.ID, 8)
			s.addJobs(b, "active job", active)
			s.addJobs(b, "recent job", recent)
		} else {
			active, _ := s.deps.Jobs.Active(ctx)
			recent, _ := s.deps.Jobs.Terminal(ctx, 8)
			s.addJobs(b, "active job", active)
			s.addJobs(b, "recent job", recent)
		}
	case IntentJobs:
		if scope == ScopeProject {
			jobs, _ := s.deps.Jobs.ByProject(ctx, p.ID, 12)
			s.addJobs(b, "job", jobs)
		} else {
			jobs, _ := s.deps.Jobs.Terminal(ctx, 12)
			s.addJobs(b, "job", jobs)
		}
	case IntentJob:
		j, err := s.deps.Jobs.Get(ctx, route.Arg)
		if err != nil {
			return nil, "I could not find that job: " + err.Error(), nil
		}
		if scope == ScopeProject && j.ProjectID != p.ID {
			return nil, "That job does not belong to this project.", nil
		}
		s.addJob(b, "job", j)
		s.addEvents(ctx, b, j.ID)
	case IntentArtifact:
		art, err := s.deps.Artifacts.Get(ctx, route.Arg)
		if err != nil {
			return nil, "I could not find that artifact: " + err.Error(), nil
		}
		if scope == ScopeProject && art.ProjectID != p.ID {
			return nil, "That artifact does not belong to this project.", nil
		}
		data, err := s.deps.Artifacts.ReadContent(ctx, art.ID)
		if err != nil {
			return nil, "I could not read that artifact: " + err.Error(), nil
		}
		b.add("artifact", art.ID,
			fmt.Sprintf("Artifact %s (%s v%d, %s)", art.ID, art.Kind, art.Version, art.Status),
			truncateText(string(data), s.maxFileBytes))
	case IntentExplainFailure:
		failed := s.latestFailedJob(ctx, scope, p.ID)
		if failed == nil {
			return nil, "I found no failed job in the recent history. Use `/jobs` to inspect the ledger, or `/status` for active work.", nil
		}
		s.addJob(b, "failed job", *failed)
		s.addEvents(ctx, b, failed.ID)
	case IntentAnswer:
		s.addOverview(ctx, scope, p, b)
	default:
		s.addOverview(ctx, scope, p, b)
	}
	return b.sources, "", nil
}

func (s *Service) addOverview(ctx context.Context, scope Scope, p project.Project, b *sourceBuilder) {
	if scope == ScopeProject {
		s.addProject(b, p)
		if s.deps.Projects != nil {
			if tasks, err := s.deps.Projects.TasksByProject(ctx, p.ID); err == nil {
				b.add("plan", p.ID, "Project tasks", renderTasks(tasks))
			}
		}
		if s.deps.Artifacts != nil {
			if arts, err := s.deps.Artifacts.ListByProject(ctx, p.ID); err == nil {
				for _, a := range arts {
					if len(b.sources) >= b.max {
						break
					}
					b.add("artifact", a.ID,
						fmt.Sprintf("Artifact %s (%s v%d, %s)", a.ID, a.Kind, a.Version, a.Status),
						fmt.Sprintf("id: %s\nkind: %s\nversion: %d\nstatus: %s\ncreated: %s\ncontent_hash: %s",
							a.ID, a.Kind, a.Version, a.Status, a.CreatedAt.Format(time.RFC3339), a.ContentHash))
				}
			}
		}
		if s.deps.Jobs != nil {
			if jobs, err := s.deps.Jobs.ByProject(ctx, p.ID, 8); err == nil {
				s.addJobs(b, "recent job", jobs)
			}
		}
		return
	}
	if s.deps.Projects != nil {
		if projects, err := s.deps.Projects.List(ctx); err == nil {
			for _, x := range projects {
				if len(b.sources) >= b.max {
					break
				}
				b.add("project", x.ID, "Project: "+x.Name, renderProject(x))
			}
		}
	}
	if s.deps.Jobs != nil {
		if active, err := s.deps.Jobs.Active(ctx); err == nil {
			s.addJobs(b, "active job", active)
		}
		if recent, err := s.deps.Jobs.Terminal(ctx, 6); err == nil {
			s.addJobs(b, "recent job", recent)
		}
	}
	if s.deps.Artifacts != nil {
		if arts, err := s.deps.Artifacts.ListRecent(ctx, 6); err == nil {
			for _, a := range arts {
				if len(b.sources) >= b.max {
					break
				}
				b.add("artifact", a.ID,
					fmt.Sprintf("Artifact %s (%s v%d, %s)", a.ID, a.Kind, a.Version, a.Status),
					fmt.Sprintf("id: %s\nproject: %s\nkind: %s\nversion: %d\nstatus: %s\ncreated: %s",
						a.ID, a.ProjectID, a.Kind, a.Version, a.Status, a.CreatedAt.Format(time.RFC3339)))
			}
		}
	}
}

func (s *Service) addProject(b *sourceBuilder, p project.Project) {
	b.add("project", p.ID, "Project: "+p.Name, renderProject(p))
}

func (s *Service) addJobs(b *sourceBuilder, kind string, jobs []job.Job) {
	for _, j := range jobs {
		if len(b.sources) >= b.max {
			return
		}
		s.addJob(b, kind, j)
	}
}

func (s *Service) addJob(b *sourceBuilder, kind string, j job.Job) {
	label := "Job " + shortID(j.ID) + " (" + string(j.State) + ")"
	content := fmt.Sprintf("id: %s\nproject: %s\ntask: %s\nstate: %s\nattempt: %d\ncreated: %s\nupdated: %s",
		j.ID, j.ProjectID, j.TaskID, j.State, j.Attempt,
		j.CreatedAt.Format(time.RFC3339), j.UpdatedAt.Format(time.RFC3339))
	if j.StartedAt != nil {
		content += "\nstarted: " + j.StartedAt.Format(time.RFC3339)
	}
	if j.FinishedAt != nil {
		content += "\nfinished: " + j.FinishedAt.Format(time.RFC3339)
	}
	if j.RecoveryFlag != "" {
		content += "\nrecovery_flag: " + j.RecoveryFlag
	}
	b.add(kind, j.ID, label, content)
}

func (s *Service) addEvents(ctx context.Context, b *sourceBuilder, jobID string) {
	if s.deps.Store == nil {
		return
	}
	events, err := s.deps.Store.QueryEvents(ctx, store.EventFilter{JobID: jobID, Desc: true, Limit: 20})
	if err != nil || len(events) == 0 {
		return
	}
	var lines []string
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		lines = append(lines, fmt.Sprintf("%s %s %s", e.TS.Format(time.RFC3339), e.Level, e.DataJSON))
	}
	b.add("events", jobID, "Recent job events", truncateText(strings.Join(lines, "\n"), 8<<10))
}

func (s *Service) latestFailedJob(ctx context.Context, scope Scope, projectID string) *job.Job {
	var jobs []job.Job
	if scope == ScopeProject {
		jobs, _ = s.deps.Jobs.ByProject(ctx, projectID, 40)
	} else {
		jobs, _ = s.deps.Jobs.Terminal(ctx, 40)
	}
	for i := range jobs {
		if jobs[i].State == job.StateFailed {
			return &jobs[i]
		}
	}
	return nil
}

func filterJobsByProject(jobs []job.Job, projectID string) []job.Job {
	out := make([]job.Job, 0, len(jobs))
	for _, j := range jobs {
		if j.ProjectID == projectID {
			out = append(out, j)
		}
	}
	return out
}

func (s *Service) readProjectFile(root, rel string, max int) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("empty path")
	}
	f, err := paths.OpenNoFollow(root, rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return "", err
	}
	if len(data) > max {
		return string(data[:max]) + "\n… (truncated)", nil
	}
	return string(data), nil
}

func (s *Service) searchProject(root, query string, maxHits int) (string, int, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", 0, errors.New("empty search")
	}
	needle := strings.ToLower(query)
	var hits []string
	files := 0
	totalBytes := 0
	const (
		maxFiles     = 2000
		maxFileBytes = 1 << 20
		maxScanBytes = 16 << 20
	)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "vendor" || name == ".venv" || name == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		}
		// WalkDir does not follow directory symlinks, but a file symlink is
		// still a dirent. Skip it: search must have the same containment as
		// /read. Otherwise a repository can point at /etc/passwd and have it
		// quoted back in chat.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if files >= maxFiles || len(hits) >= maxHits || totalBytes >= maxScanBytes {
			return filepath.SkipAll
		}
		files++
		info, err := d.Info()
		if err != nil || info.Size() > maxFileBytes {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		f, err := paths.OpenNoFollow(root, filepath.ToSlash(rel))
		if err != nil {
			return nil
		}
		data, rerr := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
		_ = f.Close()
		if rerr != nil || len(data) == 0 || len(data) > maxFileBytes {
			return nil
		}
		totalBytes += len(data)
		if bytes.IndexByte(data[:min(len(data), 512)], 0) >= 0 {
			return nil
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if strings.Contains(strings.ToLower(line), needle) {
				hits = append(hits, fmt.Sprintf("%s:%d: %s", rel, i+1, truncateText(strings.TrimSpace(line), 240)))
				break
			}
		}
		return nil
	})
	if len(hits) == 0 {
		return "", 0, nil
	}
	return truncateText(strings.Join(hits, "\n"), 8<<10), len(hits), nil
}

func renderProject(p project.Project) string {
	return fmt.Sprintf("id: %s\nname: %s\ngoal: %s\nstatus: %s\npriority: %s\ncapabilities: %s\nrepository: %s\nboundaries: %s\nsources: %s",
		p.ID, p.Name, p.Goal, p.Status, p.Priority, strings.Join(p.Capabilities, ", "),
		p.RepositoryPath, p.Boundaries, strings.Join(p.Sources, ", "))
}

func renderTasks(tasks []project.Task) string {
	var b strings.Builder
	for i, t := range tasks {
		if i >= 20 {
			b.WriteString("… (more tasks omitted)\n")
			break
		}
		fmt.Fprintf(&b, "- %s [%s] %s\n", t.Title, t.Status, t.ID)
		if len(t.Criteria) > 0 {
			fmt.Fprintf(&b, "  criteria: %s\n", strings.Join(t.Criteria, "; "))
		}
	}
	if b.Len() == 0 {
		return "No tasks have been created for this project yet."
	}
	return b.String()
}

func shortID(id string) string {
	if len(id) > 10 {
		return id[:10]
	}
	return id
}

func truncateText(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	// Never split a UTF-8 rune; a chat title or a source excerpt containing
	// CJK/emoji must remain valid text.
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "…"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type sourceBuilder struct {
	sources  []Source
	max      int
	maxBytes int
	used     int
}

func (b *sourceBuilder) add(kind, ref, label, content string) {
	if len(b.sources) >= b.max {
		return
	}
	remaining := b.maxBytes - b.used
	if remaining <= 0 {
		return
	}
	content = truncateText(content, remaining)
	b.used += len(content)
	b.sources = append(b.sources, Source{
		SourceID: "S" + strconv.Itoa(len(b.sources)+1),
		Kind:     kind,
		Ref:      ref,
		Label:    label,
		Content:  content,
	})
}

// citationRe matches the model-facing [S12] form. It deliberately does not
// accept arbitrary bracketed text: only engine-assigned source labels exist.
var citationRe = regexp.MustCompile(`\[S([0-9]+)\]`)

func extractCitations(text string, sources []Source) []Citation {
	byID := make(map[string]Source, len(sources))
	for _, s := range sources {
		byID[s.SourceID] = s
	}
	seen := map[string]bool{}
	var out []Citation
	for _, m := range citationRe.FindAllStringSubmatch(text, -1) {
		id := "S" + m[1]
		s, ok := byID[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Citation{SourceID: s.SourceID, Kind: s.Kind, Ref: s.Ref, Label: s.Label})
	}
	return out
}
