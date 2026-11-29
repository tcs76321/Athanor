// Package chat implements Athanor's engine-routed conversation surface
// (ADR-0156).
//
// The model never receives a tool schema, never emits tool calls, and never
// chooses an operation. A deterministic router maps each user message (or an
// explicit slash command) to a closed intent. The engine gathers the sources
// for that intent, writes them into a numbered list, and only then asks the
// model for prose. The model may cite those sources with [S1], [S2], …; it
// cannot fetch, read, run, plan, or install anything itself.
//
// This package is deliberately read-only in its first slice. Mutating intents
// (start a job, edit a project, propose a recipe) arrive behind the engine's
// confirmation/HITL gate in later milestones.
package chat

import (
	"errors"
	"fmt"
	"strings"
)

// Scope is the conversation's authority boundary.
type Scope string

const (
	// ScopeGlobal reads across every project. It cannot write.
	ScopeGlobal Scope = "global"
	// ScopeWorkshop is the limited-write global surface: it may create a
	// project or propose a recipe, but it never mutates an existing project.
	ScopeWorkshop Scope = "workshop"
	// ScopeProject is bound to exactly one project.
	ScopeProject Scope = "project"
)

// Valid reports whether s is a supported scope.
func (s Scope) Valid() bool {
	switch s {
	case ScopeGlobal, ScopeWorkshop, ScopeProject:
		return true
	default:
		return false
	}
}

// Intent is the engine's closed routing decision.
type Intent string

const (
	IntentAnswer         Intent = "answer"
	IntentStatus         Intent = "status"
	IntentJobs           Intent = "jobs"
	IntentJob            Intent = "job"
	IntentArtifact       Intent = "artifact"
	IntentExplainFailure Intent = "explain_failure"
	IntentReadFile       Intent = "read_file"
	IntentSearch         Intent = "search"
	IntentFetch          Intent = "fetch"
	IntentBrowse         Intent = "browse"
	IntentNewProject     Intent = "new_project"
	IntentRun            Intent = "run"
	IntentPlan           Intent = "plan"
	IntentReview         Intent = "review"
	IntentRecipe         Intent = "recipe"
	IntentApprove        Intent = "approve"
	IntentHelp           Intent = "help"
	// IntentNotEnabled is a recognized future action (plan, run, recipe,
	// review, approve) that the current build does not execute. The engine
	// answers honestly instead of pretending to act.
	IntentNotEnabled Intent = "not_enabled"
)

// Route is one deterministic routing decision.
type Route struct {
	Intent  Intent
	Command string
	Arg     string
	// Note is a short, user-visible explanation of why the route was chosen
	// or why an action is unavailable. It is never model-generated.
	Note string
	// NeedsProject is true when the intent only makes sense inside a project
	// conversation.
	NeedsProject bool
}

// ErrProjectRequired reports a project-only command in a global conversation.
var ErrProjectRequired = errors.New("chat: this command requires a project conversation")

// ErrUnknownScope reports an invalid scope.
var ErrUnknownScope = errors.New("chat: unknown conversation scope")

// ValidateScope checks a scope and its project binding.
func ValidateScope(scope Scope, projectID string) error {
	if !scope.Valid() {
		return fmt.Errorf("%w: %q", ErrUnknownScope, scope)
	}
	if scope == ScopeProject && strings.TrimSpace(projectID) == "" {
		return ErrProjectRequired
	}
	if scope != ScopeProject && strings.TrimSpace(projectID) != "" {
		return fmt.Errorf("chat: %s conversations are not bound to a project", scope)
	}
	return nil
}

// RouteMessage maps one message to a closed intent. It is pure and
// deterministic: the same scope, project binding, and message always produce
// the same route. No model call participates.
func RouteMessage(scope Scope, hasProject bool, message string) Route {
	text := strings.TrimSpace(message)
	if text == "" {
		return Route{Intent: IntentHelp, Note: "Type a question, or use /help for the command list."}
	}
	if strings.HasPrefix(text, "/") {
		return routeCommand(scope, hasProject, text)
	}
	return routeNatural(scope, hasProject, text)
}

func routeCommand(scope Scope, hasProject bool, text string) Route {
	fields := strings.Fields(text)
	cmd := strings.ToLower(fields[0])
	arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
	switch cmd {
	case "/help":
		return Route{Intent: IntentHelp}
	case "/read":
		if !hasProject {
			return Route{Intent: IntentHelp, Command: cmd, Note: "A file read needs a project conversation; open the project's Chat tab."}
		}
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /read <repository-relative-path>"}
		}
		return Route{Intent: IntentReadFile, Command: cmd, Arg: arg, NeedsProject: true}
	case "/search":
		if !hasProject {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Project search needs a project conversation."}
		}
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /search <text>"}
		}
		return Route{Intent: IntentSearch, Command: cmd, Arg: arg, NeedsProject: true}
	case "/status":
		return Route{Intent: IntentStatus, Command: cmd}
	case "/jobs":
		return Route{Intent: IntentJobs, Command: cmd}
	case "/job":
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /job <job-id>"}
		}
		return Route{Intent: IntentJob, Command: cmd, Arg: arg}
	case "/artifact":
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /artifact <artifact-id>"}
		}
		return Route{Intent: IntentArtifact, Command: cmd, Arg: arg}
	case "/fetch":
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /fetch <http-or-https-url>"}
		}
		return Route{Intent: IntentFetch, Command: cmd, Arg: arg}
	case "/browse":
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /browse <http-or-https-url>"}
		}
		return Route{Intent: IntentBrowse, Command: cmd, Arg: arg}
	case "/run":
		if !hasProject {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Starting a run needs a project conversation."}
		}
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /run <goal> (this starts a job immediately)"}
		}
		return Route{Intent: IntentRun, Command: cmd, Arg: arg, NeedsProject: true}
	case "/plan":
		if !hasProject {
			return Route{Intent: IntentHelp, Command: cmd, Note: "A plan needs a project conversation."}
		}
		return Route{Intent: IntentPlan, Command: cmd, Arg: arg, NeedsProject: true}
	case "/review":
		return Route{Intent: IntentReview, Command: cmd, Arg: arg}
	case "/recipe":
		return Route{Intent: IntentRecipe, Command: cmd, Arg: arg}
	case "/approve":
		return Route{Intent: IntentApprove, Command: cmd, Arg: arg}
	case "/new":
		if scope != ScopeWorkshop {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Creating a project is available in the Workshop surface (/ui/workshop)."}
		}
		if arg == "" {
			return Route{Intent: IntentHelp, Command: cmd, Note: "Usage: /new <goal>"}
		}
		return Route{Intent: IntentNewProject, Command: cmd, Arg: arg}
	default:
		return Route{Intent: IntentHelp, Command: cmd, Note: "Unknown command " + cmd + ". Use /help for the command list."}
	}
}

func routeNatural(scope Scope, hasProject bool, text string) Route {
	lower := strings.ToLower(text)
	// Failure explanation is the highest-value project question: route it
	// before the generic status question.
	if hasProject && (strings.Contains(lower, "why") || strings.Contains(lower, "explain")) &&
		(strings.Contains(lower, "fail") || strings.Contains(lower, "error") || strings.Contains(lower, "broke")) {
		return Route{Intent: IntentExplainFailure, NeedsProject: true}
	}
	if strings.Contains(lower, "status") || strings.Contains(lower, "what's running") ||
		strings.Contains(lower, "what is running") || strings.Contains(lower, "what is happening") {
		return Route{Intent: IntentStatus}
	}
	if hasProject && strings.HasPrefix(lower, "read ") {
		if path := strings.TrimSpace(text[len("read "):]); path != "" {
			return Route{Intent: IntentReadFile, Command: "read", Arg: path, NeedsProject: true}
		}
		return Route{Intent: IntentHelp, Note: "Usage: /read <repository-relative-path>"}
	}
	if hasProject && (strings.Contains(lower, "search") || strings.Contains(lower, "find in")) &&
		(strings.Contains(lower, "project") || strings.Contains(lower, "repo") || strings.Contains(lower, "file")) {
		return Route{Intent: IntentSearch, Note: "Use /search <text> to search the project repository."}
	}
	return Route{Intent: IntentAnswer}
}

// HelpText is the engine's command reference. It is static; the model never
// supplies it.
func HelpText(scope Scope) string {
	var b strings.Builder
	b.WriteString("I can answer from the project's records and run these read-only commands:\n\n")
	b.WriteString("- `/status` — active and recent jobs\n")
	b.WriteString("- `/jobs` — the recent job ledger\n")
	b.WriteString("- `/job <id>` — one job and its recent events\n")
	b.WriteString("- `/artifact <id>` — one artifact's content\n")
	b.WriteString("- `/fetch <url>` — one static page through the gateway/Reader\n")
	b.WriteString("- `/browse <url>` — one JS-rendered page through the isolated Browser Pod\n")
	b.WriteString("- `/review` — the review queue\n")
	b.WriteString("- `/recipe` — the pinned or approved recipe\n")
	b.WriteString("- `/approve` — list pending approvals; `/approve <id>` approves one\n")
	b.WriteString("- `/help` — this list\n")
	if scope == ScopeProject {
		b.WriteString("- `/read <path>` — one repository-relative file\n")
		b.WriteString("- `/search <text>` — search the repository (bounded)\n")
		b.WriteString("- `/run <goal>` — start a job immediately (explicit command)\n")
		b.WriteString("- `/plan` — the current task plan\n")
	}
	if scope == ScopeWorkshop {
		b.WriteString("- `/new <goal>` — create a project (explicit Workshop write)\n")
	}
	b.WriteString("\nI cannot act on my own: planning, running jobs, changing the project, recipes, and web fetching are engine actions that arrive behind explicit confirmation in later milestones.")
	return b.String()
}
