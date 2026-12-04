package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestContextWriterCarriesContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cw := &requestContextWriter{ResponseWriter: httptest.NewRecorder(), ctx: ctx}

	if got := writerContext(cw); got != ctx {
		t.Fatalf("writerContext = %v, want the request context", got)
	}
}

func TestWriterContextFallsBack(t *testing.T) {
	if got := writerContext(httptest.NewRecorder()); got != context.Background() {
		t.Fatalf("writerContext(unwrapped) = %v, want context.Background()", got)
	}
}

func TestRequestContextWriterPreservesFlusher(t *testing.T) {
	var w http.ResponseWriter = &requestContextWriter{ResponseWriter: httptest.NewRecorder()}
	if _, ok := w.(http.Flusher); !ok {
		t.Fatal("requestContextWriter lost http.Flusher; SSE routes would break")
	}
}

func TestRequestContextWriterUnwraps(t *testing.T) {
	rec := httptest.NewRecorder()
	cw := &requestContextWriter{ResponseWriter: rec}
	if cw.Unwrap() != rec {
		t.Fatal("Unwrap did not return the underlying writer")
	}
}
