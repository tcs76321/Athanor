package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrUnreachable reports that Ollama could not be reached at all (§ M1-T1
// acceptance: unreachable Ollama fails loudly, with a typed error callers
// can branch on to pause jobs rather than retry blindly).
var ErrUnreachable = errors.New("ollama unreachable")

// ErrDegenerateOutput reports a model that repeated the same phrase until the
// output became a loop. It is a model failure, distinct from a transport
// failure; the phase should fail and the task retry rather than stream the
// repetition to max_output_tokens.
var ErrDegenerateOutput = errors.New("llm: degenerate repeated output")

const (
	degenerateMinContent = 512
	degeneratePhraseLen  = 64
	degenerateRepeats    = 10
	degenerateWindow     = 8192
)

// degenerate reports whether content ends in the same prose repeated enough
// times to be a model loop. It is deliberately conservative: code comments,
// HTML, JSON, and ordinary repeated structure must not be mistaken for a
// refusal loop. A line is prose when it is at least 24 characters, has real
// sentence structure, and carries no code punctuation.
func degenerate(content string) bool {
	if len(content) < degenerateMinContent {
		return false
	}
	tail := content
	if len(tail) > degenerateWindow {
		tail = tail[len(tail)-degenerateWindow:]
	}
	// The clearest signal: the final non-empty line repeats.
	lines := strings.Split(tail, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if looksLikeProse(line) && strings.Count(tail, line) >= degenerateRepeats {
			return true
		}
		break
	}
	// A model can repeat without newlines. Check the final phrase in two
	// windows so a streamed phrase ending mid-token is still covered.
	for _, end := range []int{len(tail), len(tail) - degeneratePhraseLen} {
		if end < degeneratePhraseLen {
			continue
		}
		phrase := tail[end-degeneratePhraseLen : end]
		if looksLikeProse(phrase) && strings.Count(tail, phrase) >= degenerateRepeats {
			return true
		}
	}
	return false
}

func looksLikeProse(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 24 {
		return false
	}
	if strings.ContainsAny(s, "#{}<>;=[]()\\/|`\"") {
		return false
	}
	return strings.Count(s, " ") >= 3 && strings.ContainsAny(s, ".!?")
}

// defaultTimeout bounds one non-streaming chat call. Local models on slow
// machines can take minutes for long generations; the per-phase wall-time
// budgets (§8.2) provide the tighter bound, this is the outer guard.
const defaultTimeout = 10 * time.Minute

// Message is one chat turn.
type Message struct {
	Role    string `json:"role"` // "system" | "user" | "assistant"
	Content string `json:"content"`
	// Thinking is Ollama's hidden-reasoning trace on a response. It is empty
	// on requests and is never rendered into a prompt.
	Thinking string `json:"thinking,omitempty"`
}

// Request is one model call resolved for a persona.
type Request struct {
	Model       string
	Messages    []Message
	Temperature float64
	// ContextTarget is the num_ctx the model is loaded with (§12.3: set at
	// model load time, per persona).
	ContextTarget int
	// Seed pins Ollama's sampler seed when non-nil (M3-T7.1). A nil
	// pointer leaves the seed unset, so Ollama draws a fresh random seed
	// per request. Structured judgment calls at Temperature 0.0 may set
	// it for reproducibility and audit; the divergence phase must NOT
	// set it — a shared seed would collapse the N candidates into
	// near-duplicates and destroy the value of multiple candidates.
	Seed *int64
	// Format requests a constrained response format: either the string
	// "json" or a JSON-schema object (M3-T7.5b). It is set only for the
	// structured judgment phases (evaluating, comparing); nil leaves it
	// unset.
	Format any
	// MaxTokens caps the tokens generated in one call (Ollama's
	// num_predict); 0 leaves it unset. It is a runaway guard: the M3-T7
	// smoke saw an evaluating call generate for over ten minutes (hitting
	// the HTTP client timeout) because the verdict JSON had an unbounded
	// string field. Bounding generation turns a hang into a truncation the
	// parser rejects quickly.
	MaxTokens int
	// Think controls a thinking-capable model's reasoning phase (Ollama's
	// `think`). nil leaves it to the model. false disables reasoning so the
	// answer fits the token cap; a level ("low"|"medium"|"high") requests a
	// bounded amount where the model supports level-based thinking. The M3-T7
	// smoke found ornith-1.5:9b spent the entire num_predict budget on
	// thinking, leaving the visible content empty.
	Think *ThinkMode
	// KeepAlive is Ollama's `keep_alive` duration for this call (§12.5): how
	// long the model stays resident afterward. Empty omits the field
	// (Ollama's default). A cross-family judge swaps rather than
	// co-resides, so this bounds idle retention.
	KeepAlive string
}

// Response carries the model reply plus token accounting (§28.2).
type Response struct {
	Content          string
	PromptTokens     int // Ollama prompt_eval_count
	CompletionTokens int // Ollama eval_count (includes hidden reasoning)
	// Thinking is the hidden-reasoning trace when the model emitted one.
	Thinking string
	// ReasoningTokens is an estimate derived from Thinking (see
	// ReasoningTokens); Ollama does not report a separate count.
	ReasoningTokens int
}

// Client talks to one Ollama server over its native HTTP API.
type Client struct {
	baseURL string
	http    *http.Client
	// limiter, when non-nil, is a semaphore bounding concurrent chat calls
	// process-wide (ADR-0072 §2). It is nil (unlimited) until SetMaxConcurrent
	// is called.
	limiter chan struct{}
}

// NewClient returns a client for the Ollama server at baseURL (e.g.
// cfg.Inference.OllamaURL). A nil httpClient selects a sane default.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultTimeout}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpClient}
}

// SetMaxConcurrent bounds concurrent chat calls to n. n < 1 leaves the client
// unlimited; the daemon passes limits.max_concurrent_llm_calls so that "one
// model call at a time" is enforced, not merely documented (ADR-0072 §2). It
// must be called before the client is used concurrently.
func (c *Client) SetMaxConcurrent(n int) {
	if n < 1 {
		c.limiter = nil
		return
	}
	c.limiter = make(chan struct{}, n)
}

// Resident returns the model names Ollama currently reports in /api/ps. It is
// advisory: a failure is not fatal, and an empty result simply means the pool
// has no residency preference.
func (c *Client) Resident(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/ps", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama /api/ps: %s", resp.Status)
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(body.Models))
	for _, m := range body.Models {
		if m.Name != "" {
			out = append(out, m.Name)
		}
	}
	return out, nil
}

// acquire takes a call slot, returning a release function. When no limiter is
// configured it is a no-op. A canceled context aborts the wait.
func (c *Client) acquire(ctx context.Context) (func(), error) {
	if c.limiter == nil {
		return func() {}, nil
	}
	select {
	case c.limiter <- struct{}{}:
		return func() { <-c.limiter }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// chatRequest/chatResponse mirror Ollama's /api/chat schema. Options
// carry the persona's load-time knobs (§12.3).
type chatRequest struct {
	Model     string     `json:"model"`
	Messages  []Message  `json:"messages"`
	Stream    bool       `json:"stream"`
	Format    any        `json:"format,omitempty"`
	Think     *ThinkMode `json:"think,omitempty"`
	KeepAlive string     `json:"keep_alive,omitempty"`
	Options   chatOpts   `json:"options"`
}

type chatOpts struct {
	Temperature float64 `json:"temperature"`
	NumCtx      int     `json:"num_ctx"`
	Seed        *int64  `json:"seed,omitempty"`
	NumPredict  int     `json:"num_predict,omitempty"`
}

type chatResponse struct {
	Message         Message `json:"message"`
	Done            bool    `json:"done"`
	PromptEvalCount int     `json:"prompt_eval_count"`
	EvalCount       int     `json:"eval_count"`
	Error           string  `json:"error,omitempty"`
}

// Chat performs one non-streaming chat completion. The context bounds the
// call; transport-level failures are wrapped in ErrUnreachable.
func (c *Client) Chat(ctx context.Context, req Request) (Response, error) {
	if req.Model == "" {
		return Response{}, fmt.Errorf("llm: request has no model")
	}
	body, err := json.Marshal(chatRequest{
		Model:     req.Model,
		Messages:  req.Messages,
		Stream:    false,
		Format:    req.Format,
		Think:     req.Think,
		KeepAlive: req.KeepAlive,
		Options:   chatOpts{Temperature: req.Temperature, NumCtx: req.ContextTarget, Seed: req.Seed, NumPredict: req.MaxTokens},
	})
	if err != nil {
		return Response{}, fmt.Errorf("llm: marshalling request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("llm: building request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	release, err := c.acquire(ctx)
	if err != nil {
		return Response{}, fmt.Errorf("llm: acquiring call slot: %w", err)
	}
	defer release()

	resp, err := c.http.Do(httpReq)
	if err != nil {
		// Distinguish caller cancellation (a deliberate stop) from genuine
		// unreachability; both are loud, only the latter is ErrUnreachable.
		if ctx.Err() != nil {
			return Response{}, fmt.Errorf("llm: chat call canceled: %w", ctx.Err())
		}
		return Response{}, fmt.Errorf("%w: %s: %v", ErrUnreachable, c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1 MiB guard
	if err != nil {
		return Response{}, fmt.Errorf("llm: reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("llm: ollama returned %s: %s", resp.Status, snippet(raw))
	}

	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return Response{}, fmt.Errorf("llm: decoding response: %w", err)
	}
	if cr.Error != "" {
		return Response{}, fmt.Errorf("llm: ollama returned error: %s", snippet([]byte(cr.Error)))
	}
	if !cr.Done {
		return Response{}, fmt.Errorf("llm: incomplete response (done=false) from %s", c.baseURL)
	}
	if degenerate(cr.Message.Content) {
		return Response{}, ErrDegenerateOutput
	}
	return Response{
		Content:          cr.Message.Content,
		PromptTokens:     cr.PromptEvalCount,
		CompletionTokens: cr.EvalCount,
		Thinking:         cr.Message.Thinking,
		ReasoningTokens:  ReasoningTokens(cr.Message.Thinking),
	}, nil
}

// Stream performs one streaming chat completion (Ollama's
// newline-delimited JSON), invoking onToken for each incremental content
// chunk. The returned Response aggregates the full content and the final
// chunk's token counts. A nil onToken is equivalent in result to Chat.
func (c *Client) Stream(ctx context.Context, req Request, onToken func(string)) (Response, error) {
	if req.Model == "" {
		return Response{}, fmt.Errorf("llm: request has no model")
	}
	body, err := json.Marshal(chatRequest{
		Model:     req.Model,
		Messages:  req.Messages,
		Stream:    true,
		Format:    req.Format,
		Think:     req.Think,
		KeepAlive: req.KeepAlive,
		Options:   chatOpts{Temperature: req.Temperature, NumCtx: req.ContextTarget, Seed: req.Seed, NumPredict: req.MaxTokens},
	})
	if err != nil {
		return Response{}, fmt.Errorf("llm: marshalling request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("llm: building request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	release, err := c.acquire(ctx)
	if err != nil {
		return Response{}, fmt.Errorf("llm: acquiring call slot: %w", err)
	}
	defer release()

	resp, err := c.http.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, fmt.Errorf("llm: chat call canceled: %w", ctx.Err())
		}
		return Response{}, fmt.Errorf("%w: %s: %v", ErrUnreachable, c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return Response{}, fmt.Errorf("llm: ollama returned %s: %s", resp.Status, snippet(raw))
	}

	var content strings.Builder
	var thinking strings.Builder
	var last chatResponse
	sawDone := false
	dec := json.NewDecoder(resp.Body)
	for {
		var cr chatResponse
		if err := dec.Decode(&cr); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Response{}, fmt.Errorf("llm: decoding stream: %w", err)
		}
		if cr.Error != "" {
			return Response{}, fmt.Errorf("llm: ollama stream error: %s", snippet([]byte(cr.Error)))
		}
		if cr.Message.Content != "" {
			content.WriteString(cr.Message.Content)
			if onToken != nil {
				onToken(cr.Message.Content)
			}
			if degenerate(content.String()) {
				return Response{}, ErrDegenerateOutput
			}
		}
		if cr.Message.Thinking != "" {
			thinking.WriteString(cr.Message.Thinking)
		}
		last = cr
		if cr.Done {
			sawDone = true
			break
		}
	}
	// A stream that ends without a done:true chunk is a truncated/aborted
	// response (server drop, model unload, connection close). Unlike Chat,
	// the streaming path previously returned success on io.EOF, silently
	// truncating the answer. Fail loudly so the caller never treats a
	// partial reply as complete.
	if !sawDone {
		return Response{}, fmt.Errorf("llm: incomplete stream (no done=true chunk) from %s", c.baseURL)
	}
	return Response{
		Content:          content.String(),
		PromptTokens:     last.PromptEvalCount,
		CompletionTokens: last.EvalCount,
		Thinking:         thinking.String(),
		ReasoningTokens:  ReasoningTokens(thinking.String()),
	}, nil
}

// snippet extracts a short failure payload for error messages.
func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// Ping checks that the Ollama server answers at all. Used at daemon boot
// to fail loudly before jobs queue up against a dead inference backend.
func (c *Client) Ping(ctx context.Context) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/version", nil)
	if err != nil {
		return fmt.Errorf("llm: building ping: %w", err)
	}
	resp, err := c.http.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("llm: ping canceled: %w", ctx.Err())
		}
		return fmt.Errorf("%w: %s: %v", ErrUnreachable, c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("llm: ollama ping returned %s", resp.Status)
	}
	return nil
}
