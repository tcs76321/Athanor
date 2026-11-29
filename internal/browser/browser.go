// Package browser defines the minimal web-extraction session contract
// (ADR-0158).
//
// It is deliberately not a browser product. A Runner opens one page in an
// isolated Browser Pod, performs a closed set of actions, and returns
// extracted markdown (and optionally a screenshot). The package enforces the
// URL policy, action allowlist, action/time/byte bounds, and always closes the
// session. The production Runner is a later pod adapter; a nil Runner fails
// closed.
package browser

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Op is a closed browser action.
type Op string

const (
	OpNavigate   Op = "navigate"
	OpWait       Op = "wait"
	OpClick      Op = "click"
	OpType       Op = "type"
	OpScroll     Op = "scroll"
	OpScreenshot Op = "screenshot"
)

// Action is one bounded instruction. It is never arbitrary JavaScript.
type Action struct {
	Op        Op     `json:"op"`
	URL       string `json:"url,omitempty"`
	Selector  string `json:"selector,omitempty"`
	Text      string `json:"text,omitempty"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

// Session is one open page.
type Session struct {
	ID       string
	URL      string
	OpenedAt time.Time
}

// Result is one extraction.
type Result struct {
	URL        string
	Title      string
	Markdown   string
	Screenshot []byte
	Status     int
	Truncated  bool
}

// Runner is the isolated Browser Pod adapter. The production implementation
// will exec a fixed driver inside a `--network=none` pod whose only egress is
// a Unix-socket proxy to the gateway.
type Runner interface {
	Open(ctx context.Context, target string) (Session, error)
	Act(ctx context.Context, sessionID string, action Action) error
	Extract(ctx context.Context, sessionID string) (Result, error)
	Close(ctx context.Context, sessionID string) error
}

// Policy is the browser session envelope.
type Policy struct {
	AllowedHostSuffixes []string
	MaxActions          int
	MaxBytes            int
	MaxScreenshotBytes  int
	MaxSeconds          int
}

// DefaultPolicy is conservative: only explicit official hosts, ten actions,
// a 2 MiB page, a 4 MiB screenshot, and two minutes.
func DefaultPolicy() Policy {
	return Policy{MaxActions: 10, MaxBytes: 2 << 20, MaxScreenshotBytes: 4 << 20, MaxSeconds: 120}
}

// CheckURL rejects a non-HTTPS URL or a host outside the allowlist. A suffix
// matches only on a label boundary, so `evil.example.org` does not match
// `example.org`.
func (p Policy) CheckURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("browser URL %q must use https", raw)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return errors.New("browser URL has no host")
	}
	for _, suffix := range p.AllowedHostSuffixes {
		s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), "."))
		if s != "" && (host == s || strings.HasSuffix(host, "."+s)) {
			return nil
		}
	}
	return fmt.Errorf("browser host %q is not on the allowlist", host)
}

// ValidateAction checks one action against the closed protocol.
func (p Policy) ValidateAction(a Action) error {
	switch a.Op {
	case OpNavigate:
		return p.CheckURL(a.URL)
	case OpWait:
		if a.TimeoutMS < 0 || a.TimeoutMS > 30000 {
			return errors.New("wait timeout must be between 0 and 30000 ms")
		}
		return nil
	case OpClick:
		if strings.TrimSpace(a.Selector) == "" {
			return errors.New("click needs a selector")
		}
		return validateSelector(a.Selector)
	case OpType:
		if strings.TrimSpace(a.Selector) == "" {
			return errors.New("type needs a selector")
		}
		if len(a.Text) > 1024 {
			return errors.New("type text exceeds 1024 bytes")
		}
		return validateSelector(a.Selector)
	case OpScroll, OpScreenshot:
		return nil
	default:
		return fmt.Errorf("browser op %q is not in the closed protocol", a.Op)
	}
}

func validateSelector(sel string) error {
	if len(sel) > 512 {
		return errors.New("selector exceeds 512 bytes")
	}
	if strings.ContainsAny(sel, "\x00\r\n") {
		return errors.New("selector contains control characters")
	}
	return nil
}

// Service runs one bounded extraction session.
type Service struct {
	Runner Runner
	Policy Policy
	Now    func() time.Time
}

// New returns a service. A nil Runner is valid and fails every Run.
func New(runner Runner, policy Policy) *Service {
	if policy.MaxActions <= 0 {
		policy.MaxActions = DefaultPolicy().MaxActions
	}
	if policy.MaxBytes <= 0 {
		policy.MaxBytes = DefaultPolicy().MaxBytes
	}
	if policy.MaxScreenshotBytes <= 0 {
		policy.MaxScreenshotBytes = DefaultPolicy().MaxScreenshotBytes
	}
	if policy.MaxSeconds <= 0 {
		policy.MaxSeconds = DefaultPolicy().MaxSeconds
	}
	return &Service{Runner: runner, Policy: policy, Now: time.Now}
}

// Request is one extraction.
type Request struct {
	URL     string
	Actions []Action
}

// Run opens the page, applies the bounded actions, extracts, and closes.
// The extracted markdown is capped; a larger page is reported as truncated,
// never silently sliced into a plausible-looking half answer.
func (s *Service) Run(ctx context.Context, req Request) (Result, error) {
	if s == nil || s.Runner == nil {
		return Result{}, errors.New("browser runner is not configured")
	}
	if err := s.Policy.CheckURL(req.URL); err != nil {
		return Result{}, err
	}
	if len(req.Actions) > s.Policy.MaxActions {
		return Result{}, fmt.Errorf("browser action count %d exceeds the cap %d", len(req.Actions), s.Policy.MaxActions)
	}
	for i, a := range req.Actions {
		if err := s.Policy.ValidateAction(a); err != nil {
			return Result{}, fmt.Errorf("browser action %d: %w", i, err)
		}
	}
	timeout := time.Duration(s.Policy.MaxSeconds) * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	session, err := s.Runner.Open(ctx, req.URL)
	if err != nil {
		return Result{}, fmt.Errorf("browser open: %w", err)
	}
	defer func() { _ = s.Runner.Close(context.WithoutCancel(ctx), session.ID) }()

	for _, a := range req.Actions {
		if err := s.Runner.Act(ctx, session.ID, a); err != nil {
			return Result{}, fmt.Errorf("browser action %s: %w", a.Op, err)
		}
	}
	result, err := s.Runner.Extract(ctx, session.ID)
	if err != nil {
		return Result{}, fmt.Errorf("browser extract: %w", err)
	}
	if len(result.Markdown) > s.Policy.MaxBytes {
		result.Markdown = result.Markdown[:s.Policy.MaxBytes]
		result.Truncated = true
	}
	if len(result.Screenshot) > s.Policy.MaxScreenshotBytes {
		return Result{}, errors.New("browser screenshot exceeds the cap")
	}
	return result, nil
}
