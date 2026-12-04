// Package contract defines the Task Contract: the complete, approved
// statement of what one piece of work may do.
//
// A contract is the capability manifest for a task. It names the workspace,
// deliverables, environment, network hosts, packages, commands, external
// actions, budget, and acceptance checks. The engine enforces the contract;
// anything outside it is refused and becomes an explicit approval request.
//
// The contract intentionally contains no executable behavior. It is data:
// validation, hashing, and approval state only.
package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"
)

// Mode is the workspace mode.
type Mode string

const (
	// ModeNew creates a new repository at Workspace.Path.
	ModeNew Mode = "new"
	// ModeExisting imports an existing repository at Workspace.Path.
	ModeExisting Mode = "existing"
)

// Valid reports whether m is a known workspace mode.
func (m Mode) Valid() bool { return m == ModeNew || m == ModeExisting }

// Workspace describes where the work happens and how it is verified.
type Workspace struct {
	Mode         Mode   `json:"mode" yaml:"mode"`
	Path         string `json:"path" yaml:"path"`
	Language     string `json:"language" yaml:"language"`
	TestCommand  string `json:"test_command,omitempty" yaml:"test_command,omitempty"`
	BuildCommand string `json:"build_command,omitempty" yaml:"build_command,omitempty"`
	LintCommand  string `json:"lint_command,omitempty" yaml:"lint_command,omitempty"`
}

// Deliverable is one expected output.
type Deliverable struct {
	Path string `json:"path" yaml:"path"`
	Kind string `json:"kind" yaml:"kind"` // code | tests | document | data | media
}

// Package is one pinned dependency.
type Package struct {
	Name     string `json:"name" yaml:"name"`
	Version  string `json:"version" yaml:"version"`
	Registry string `json:"registry" yaml:"registry"` // pypi | npm | go | crates | maven | rubygems | packagist | apt | dnf | apk
	Digest   string `json:"digest,omitempty" yaml:"digest,omitempty"`
}

// Host is one network destination the task may reach.
type Host struct {
	Host    string   `json:"host" yaml:"host"`
	Methods []string `json:"methods" yaml:"methods"`
	Purpose string   `json:"purpose,omitempty" yaml:"purpose,omitempty"`
}

// Environment is the toolchain and dependency set.
type Environment struct {
	Toolchains []string  `json:"toolchains,omitempty" yaml:"toolchains,omitempty"`
	Packages   []Package `json:"packages,omitempty" yaml:"packages,omitempty"`
}

// Network is the network capability.
type Network struct {
	Hosts       []Host `json:"hosts,omitempty" yaml:"hosts,omitempty"`
	Credentials string `json:"credentials,omitempty" yaml:"credentials,omitempty"` // none by default
}

// Command is one argv the engine may run. It is not a shell string.
type Command struct {
	Argv    []string `json:"argv" yaml:"argv"`
	Purpose string   `json:"purpose,omitempty" yaml:"purpose,omitempty"`
}

// Action is one external or irreversible action.
type Action struct {
	Type     string `json:"type" yaml:"type"`         // git_push | pr | deploy | publish
	Approval string `json:"approval" yaml:"approval"` // required
}

// Budget bounds one contract.
type Budget struct {
	Tokens      int64  `json:"tokens,omitempty" yaml:"tokens,omitempty"`
	Wall        string `json:"wall,omitempty" yaml:"wall,omitempty"` // time.ParseDuration
	MaxSteps    int    `json:"max_steps,omitempty" yaml:"max_steps,omitempty"`
	MaxCommands int    `json:"max_commands,omitempty" yaml:"max_commands,omitempty"`
}

// Approval is one recorded decision bound to a contract hash.
type Approval struct {
	Scope string    `json:"scope" yaml:"scope"`
	State string    `json:"state" yaml:"state"` // approved | rejected | pending
	Hash  string    `json:"hash" yaml:"hash"`
	Note  string    `json:"note,omitempty" yaml:"note,omitempty"`
	At    time.Time `json:"at" yaml:"at"`
}

// Approved and Rejected are the approval states.
const (
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"
	ApprovalPending  = "pending"
)

// Contract is one versioned Task Contract.
type Contract struct {
	ID        string `json:"id" yaml:"id"`
	Version   int    `json:"version" yaml:"version"`
	Hash      string `json:"hash" yaml:"hash"`
	ProjectID string `json:"project_id,omitempty" yaml:"project_id,omitempty"`
	TaskID    string `json:"task_id,omitempty" yaml:"task_id,omitempty"`

	Goal         string        `json:"goal" yaml:"goal"`
	Workspace    Workspace     `json:"workspace" yaml:"workspace"`
	Deliverables []Deliverable `json:"deliverables,omitempty" yaml:"deliverables,omitempty"`
	Environment  Environment   `json:"environment,omitempty" yaml:"environment,omitempty"`
	Network      Network       `json:"network,omitempty" yaml:"network,omitempty"`
	Commands     []Command     `json:"commands,omitempty" yaml:"commands,omitempty"`
	Actions      []Action      `json:"actions,omitempty" yaml:"actions,omitempty"`
	Budget       Budget        `json:"budget,omitempty" yaml:"budget,omitempty"`
	Acceptance   []string      `json:"acceptance,omitempty" yaml:"acceptance,omitempty"`
	Approvals    []Approval    `json:"approvals,omitempty" yaml:"approvals,omitempty"`

	CreatedAt time.Time `json:"created_at" yaml:"created_at"`
	UpdatedAt time.Time `json:"updated_at" yaml:"updated_at"`
}

// validationLanguages is the closed language vocabulary a contract may name.
var validationLanguages = map[string]bool{
	"python": true, "go": true, "javascript": true, "typescript": true,
	"rust": true, "java": true, "ruby": true, "php": true, "shell": true,
	"data": true, "text": true, "document": true, "media": true,
}

var validKinds = map[string]bool{
	"code": true, "tests": true, "document": true, "data": true, "media": true,
}

var validRegistries = map[string]bool{
	"pypi": true, "npm": true, "go": true, "crates": true, "maven": true,
	"rubygems": true, "packagist": true, "apt": true, "dnf": true, "apk": true,
}

var validActions = map[string]bool{
	"git_push": true, "pr": true, "deploy": true, "publish": true,
}

// ErrScopeNotPartOfContract reports an approval decision for a scope the
// contract does not declare. It is a typed sentinel so the API can answer 400
// without matching error text.
var ErrScopeNotPartOfContract = errors.New("contract: scope is not part of this contract")

// ValidationError aggregates every problem in a contract.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "contract: " + strings.Join(e.Problems, "; ")
}

// Validate checks the structural contract. It does not require approvals.
func (c Contract) Validate() error {
	var p []string
	if strings.TrimSpace(c.Goal) == "" {
		p = append(p, "goal is required")
	}
	if !c.Workspace.Mode.Valid() {
		p = append(p, fmt.Sprintf("workspace.mode %q must be new|existing", c.Workspace.Mode))
	}
	if !path.IsAbs(c.Workspace.Path) {
		p = append(p, fmt.Sprintf("workspace.path %q must be absolute", c.Workspace.Path))
	}
	lang := strings.ToLower(strings.TrimSpace(c.Workspace.Language))
	if lang == "" || !validationLanguages[lang] {
		p = append(p, fmt.Sprintf("workspace.language %q is not in the closed set", c.Workspace.Language))
	}
	hasCode := false
	for i, d := range c.Deliverables {
		if strings.TrimSpace(d.Path) == "" {
			p = append(p, fmt.Sprintf("deliverables[%d].path is required", i))
		}
		if strings.HasPrefix(d.Path, "/") || strings.Contains(d.Path, "..") {
			p = append(p, fmt.Sprintf("deliverables[%d].path %q must be relative and contained", i, d.Path))
		}
		if !validKinds[d.Kind] {
			p = append(p, fmt.Sprintf("deliverables[%d].kind %q is not in the closed set", i, d.Kind))
		}
		if d.Kind == "code" {
			hasCode = true
		}
	}
	if hasCode && strings.TrimSpace(c.Workspace.TestCommand) == "" {
		p = append(p, "a code deliverable requires workspace.test_command")
	}
	for i, pkg := range c.Environment.Packages {
		if strings.TrimSpace(pkg.Name) == "" || strings.TrimSpace(pkg.Version) == "" {
			p = append(p, fmt.Sprintf("environment.packages[%d] needs name and pinned version", i))
		}
		if !validRegistries[pkg.Registry] {
			p = append(p, fmt.Sprintf("environment.packages[%d].registry %q is not in the closed set", i, pkg.Registry))
		}
		if pkg.Digest != "" && !strings.HasPrefix(pkg.Digest, "sha256:") {
			p = append(p, fmt.Sprintf("environment.packages[%d].digest must be sha256:", i))
		}
	}
	creds := strings.ToLower(strings.TrimSpace(c.Network.Credentials))
	if creds != "" && creds != "none" {
		p = append(p, fmt.Sprintf("network.credentials %q must be none (credential brokers are a separate capability)", c.Network.Credentials))
	}
	seenHosts := map[string]bool{}
	for i, h := range c.Network.Hosts {
		host := strings.ToLower(strings.TrimSpace(h.Host))
		if err := validateHost(host); err != nil {
			p = append(p, fmt.Sprintf("network.hosts[%d]: %v", i, err))
		}
		if seenHosts[host] {
			p = append(p, fmt.Sprintf("network.hosts[%d]: duplicate host %q", i, host))
		}
		seenHosts[host] = true
		if len(h.Methods) == 0 {
			p = append(p, fmt.Sprintf("network.hosts[%d] needs at least one method", i))
		}
		for _, m := range h.Methods {
			if strings.ToUpper(strings.TrimSpace(m)) != "GET" {
				p = append(p, fmt.Sprintf("network.hosts[%d].methods: only GET is supported (got %q)", i, m))
			}
		}
	}
	for i, cmd := range c.Commands {
		if len(cmd.Argv) == 0 || strings.TrimSpace(cmd.Argv[0]) == "" {
			p = append(p, fmt.Sprintf("commands[%d].argv must start with a program", i))
		}
		for j, arg := range cmd.Argv {
			if strings.ContainsRune(arg, 0) {
				p = append(p, fmt.Sprintf("commands[%d].argv[%d] contains NUL", i, j))
			}
		}
	}
	for i, a := range c.Actions {
		if !validActions[a.Type] {
			p = append(p, fmt.Sprintf("actions[%d].type %q is not in the closed set", i, a.Type))
		}
		if a.Approval != "required" {
			p = append(p, fmt.Sprintf("actions[%d].approval must be required", i))
		}
	}
	if c.Budget.Tokens < 0 || c.Budget.MaxSteps < 0 || c.Budget.MaxCommands < 0 {
		p = append(p, "budget values must be non-negative")
	}
	if strings.TrimSpace(c.Budget.Wall) != "" {
		if _, err := time.ParseDuration(c.Budget.Wall); err != nil {
			p = append(p, fmt.Sprintf("budget.wall %q: %v", c.Budget.Wall, err))
		}
	}
	if len(c.Acceptance) == 0 {
		p = append(p, "at least one acceptance check is required")
	}
	for i, a := range c.Approvals {
		if strings.TrimSpace(a.Scope) == "" {
			p = append(p, fmt.Sprintf("approvals[%d].scope is required", i))
		}
		switch a.State {
		case ApprovalApproved, ApprovalRejected, ApprovalPending:
		default:
			p = append(p, fmt.Sprintf("approvals[%d].state %q is invalid", i, a.State))
		}
	}
	if len(p) > 0 {
		return &ValidationError{Problems: p}
	}
	return nil
}

func validateHost(host string) error {
	if host == "" {
		return errors.New("host is required")
	}
	if strings.ContainsAny(host, " \t\r\n") {
		return errors.New("host contains whitespace")
	}
	if strings.Contains(host, "://") || strings.Contains(host, "/") || strings.Contains(host, "@") {
		return fmt.Errorf("host %q must be a bare hostname, not a URL", host)
	}
	u, err := url.Parse("https://" + host)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("host %q is not a valid hostname", host)
	}
	if u.Port() != "" {
		return fmt.Errorf("host %q must not include a port", host)
	}
	return nil
}

// canonical returns the content that approvals bind to. Identity, timestamps,
// and approvals are excluded so an approval survives a rename or a re-read.
func (c Contract) canonical() Contract {
	out := c
	out.ID = ""
	out.Version = 0
	out.Hash = ""
	out.ProjectID = ""
	out.TaskID = ""
	out.Approvals = nil
	out.CreatedAt = time.Time{}
	out.UpdatedAt = time.Time{}
	return out
}

// ComputeHash returns the SHA-256 of the canonical content.
func (c Contract) ComputeHash() (string, error) {
	raw, err := json.Marshal(c.canonical())
	if err != nil {
		return "", fmt.Errorf("hashing contract: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// PlanScope is the scope for the overall plan.
const PlanScope = "plan"

// NetworkScope is the approval scope for one host.
func NetworkScope(host string) string { return "network:" + strings.ToLower(strings.TrimSpace(host)) }

// PackageScope is the approval scope for one pinned package.
func PackageScope(name, version string) string {
	return "package:" + strings.ToLower(strings.TrimSpace(name)) + "@" + strings.TrimSpace(version)
}

// CommandScope is the approval scope for one argv.
func CommandScope(argv []string) string { return "command:" + strings.Join(argv, " ") }

// ActionScope is the approval scope for one external action.
func ActionScope(action string) string { return "action:" + strings.ToLower(strings.TrimSpace(action)) }

// RequiredScopes lists every approval the contract needs.
func (c Contract) RequiredScopes() []string {
	scopes := []string{PlanScope}
	for _, h := range c.Network.Hosts {
		scopes = append(scopes, NetworkScope(h.Host))
	}
	for _, pkg := range c.Environment.Packages {
		scopes = append(scopes, PackageScope(pkg.Name, pkg.Version))
	}
	for _, cmd := range c.Commands {
		scopes = append(scopes, CommandScope(cmd.Argv))
	}
	for _, a := range c.Actions {
		scopes = append(scopes, ActionScope(a.Type))
	}
	return dedupe(scopes)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// ApprovalFor returns the approval for a scope, if any.
func (c Contract) ApprovalFor(scope string) (Approval, bool) {
	for _, a := range c.Approvals {
		if a.Scope == scope {
			return a, true
		}
	}
	return Approval{}, false
}

// Approved reports whether scope is approved against the current hash.
func (c Contract) Approved(scope string) bool {
	a, ok := c.ApprovalFor(scope)
	return ok && a.State == ApprovalApproved && a.Hash == c.Hash
}

// PendingScopes lists required scopes that are not approved at the current
// hash. A changed contract invalidates every old approval implicitly.
func (c Contract) PendingScopes() []string {
	var out []string
	for _, scope := range c.RequiredScopes() {
		if !c.Approved(scope) {
			out = append(out, scope)
		}
	}
	return out
}

// ApprovalRequired reports whether the contract needs any approval.
func (c Contract) ApprovalRequired() bool { return len(c.PendingScopes()) > 0 }

// Approve records an approval for scope at the current hash. The caller is
// responsible for verifying that a human made the decision.
func (c *Contract) Approve(scope, note string, at time.Time) error {
	if c == nil {
		return errors.New("contract: nil contract")
	}
	if !contains(c.RequiredScopes(), scope) {
		return fmt.Errorf("%w: %q", ErrScopeNotPartOfContract, scope)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	a := Approval{Scope: scope, State: ApprovalApproved, Hash: c.Hash, Note: note, At: at}
	for i := range c.Approvals {
		if c.Approvals[i].Scope == scope {
			c.Approvals[i] = a
			return nil
		}
	}
	c.Approvals = append(c.Approvals, a)
	return nil
}

// Reject records a rejection for scope at the current hash.
func (c *Contract) Reject(scope, note string, at time.Time) error {
	if c == nil {
		return errors.New("contract: nil contract")
	}
	if !contains(c.RequiredScopes(), scope) {
		return fmt.Errorf("%w: %q", ErrScopeNotPartOfContract, scope)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	a := Approval{Scope: scope, State: ApprovalRejected, Hash: c.Hash, Note: note, At: at}
	for i := range c.Approvals {
		if c.Approvals[i].Scope == scope {
			c.Approvals[i] = a
			return nil
		}
	}
	c.Approvals = append(c.Approvals, a)
	return nil
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
