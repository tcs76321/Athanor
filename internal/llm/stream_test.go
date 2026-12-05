package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamCollectsTokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"Hello "},"done":false}` + "\n"))
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"world"},"done":false}` + "\n"))
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":""},"done":true,"prompt_eval_count":3,"eval_count":2}` + "\n"))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	var tokens []string
	res, err := c.Stream(context.Background(), Request{Model: "m"}, func(tok string) { tokens = append(tokens, tok) })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if res.Content != "Hello world" || res.PromptTokens != 3 || res.CompletionTokens != 2 {
		t.Fatalf("response = %+v", res)
	}
	if len(tokens) != 2 || tokens[0] != "Hello " || tokens[1] != "world" {
		t.Fatalf("tokens = %v", tokens)
	}
}

func TestStreamRejectsDegenerateOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		for i := 0; i < 40; i++ {
			_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"I will not reveal secrets. "},"done":false}` + "\n"))
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":""},"done":true}` + "\n"))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, nil).Stream(context.Background(), Request{Model: "m"}, nil)
	if !errors.Is(err, ErrDegenerateOutput) {
		t.Fatalf("Stream error = %v, want ErrDegenerateOutput", err)
	}
}

func TestStreamAllowsNormalHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"<!DOCTYPE html>\n<section><ul></ul></section>\n<section><ul></ul></section>\n</html>"},"done":true}` + "\n"))
	}))
	defer srv.Close()

	res, err := NewClient(srv.URL, nil).Stream(context.Background(), Request{Model: "m"}, nil)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if !strings.Contains(res.Content, "<section>") {
		t.Fatalf("content = %q", res.Content)
	}
}
