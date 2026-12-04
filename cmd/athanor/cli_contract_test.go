package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeContractYAMLRejectsUnknownFields(t *testing.T) {
	_, err := decodeContractYAML([]byte("goal: test\npackages: []\n"))
	if err == nil {
		t.Fatal("decode accepted a top-level packages field; unknown keys must fail")
	}
	if !strings.Contains(err.Error(), "packages") {
		t.Fatalf("decode error = %v, want it to name the unknown packages field", err)
	}
}

// documentedContractYAML extracts the single YAML fence from docs/contract.md
// so the operator guide cannot drift from the parser.
func documentedContractYAML(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "contract.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	const open = "```yaml\n"
	start := strings.Index(text, open)
	if start < 0 {
		t.Fatal("docs/contract.md has no yaml fence")
	}
	start += len(open)
	end := strings.Index(text[start:], "\n```")
	if end < 0 {
		t.Fatal("docs/contract.md yaml fence is not terminated")
	}
	return []byte(text[start : start+end])
}

func TestDocumentedContractExampleParses(t *testing.T) {
	c, err := decodeContractYAML(documentedContractYAML(t))
	if err != nil {
		t.Fatalf("decode documented example: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("documented example is invalid: %v", err)
	}
	if len(c.Environment.Packages) != 1 || c.Environment.Packages[0].Name != "feedparser" {
		t.Fatalf("environment.packages = %+v, want one feedparser package", c.Environment.Packages)
	}
	const want = "package:feedparser@6.0.11"
	for _, scope := range c.RequiredScopes() {
		if scope == want {
			return
		}
	}
	t.Fatalf("required scopes = %v, want %q", c.RequiredScopes(), want)
}
