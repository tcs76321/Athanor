package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/tcs76321/athanor/internal/chat"
	"github.com/tcs76321/athanor/internal/gateway"
)

// chatFetcher is the static web rung for chat: the §21.5 gateway fetch plus
// Reader Mode extraction. It never opens a socket itself; the gateway owns
// policy, DNS pinning, rate limits, header sanitization, and the response cap.
type chatFetcher struct {
	client gateway.Client
	reader gateway.Reader
}

func (f *chatFetcher) Fetch(ctx context.Context, rawURL string) (chat.Fetched, error) {
	if f == nil || f.client == nil || f.reader == nil {
		return chat.Fetched{}, fmt.Errorf("web fetching is not configured")
	}
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil {
		return chat.Fetched{}, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return chat.Fetched{}, fmt.Errorf("only http and https URLs are fetchable")
	}
	if u.Host == "" {
		return chat.Fetched{}, fmt.Errorf("URL has no host")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return chat.Fetched{}, fmt.Errorf("building request: %w", err)
	}
	resp, err := f.client.Fetch(ctx, req)
	if err != nil {
		// Gateway policy denials are safe, actionable messages (allowlist,
		// private IP, rate limit); transport errors are already bounded.
		return chat.Fetched{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return chat.Fetched{}, fmt.Errorf("upstream returned %d", resp.StatusCode)
	}
	extracted, err := f.reader.Extract(ctx, resp)
	if err != nil {
		return chat.Fetched{}, err
	}
	return chat.Fetched{
		URL:       rawURL,
		FinalURL:  resp.URL,
		Title:     extracted.Title,
		Markdown:  extracted.Markdown,
		Status:    resp.StatusCode,
		Truncated: extracted.Truncated || resp.Truncated,
		Mode:      string(extracted.Mode),
	}, nil
}
