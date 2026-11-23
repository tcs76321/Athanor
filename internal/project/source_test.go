package project

import "testing"

func TestParseSource(t *testing.T) {
	good := []struct{ raw, url, host string }{
		{"https://example.com/feed", "https://example.com/feed", "example.com"},
		{"HTTPS://Example.COM/Feed?x=1", "https://example.com/Feed?x=1", "example.com"},
		{"http://example.com:8080/a", "http://example.com:8080/a", "example.com"},
		{"note.md", "note.md", ""},
		{"wire/day1/a.md", "wire/day1/a.md", ""},
	}
	for _, tc := range good {
		got, err := ParseSource(tc.raw)
		if err != nil {
			t.Errorf("ParseSource(%q): %v", tc.raw, err)
			continue
		}
		if got.URL != tc.url || got.Host != tc.host {
			t.Errorf("ParseSource(%q) = %+v, want url=%q host=%q", tc.raw, got, tc.url, tc.host)
		}
	}
	bad := []string{
		"", "example.com/feed", "ftp://example.com/a", "javascript:alert(1)",
		"file:///etc/passwd", "https://user:pass@example.com/a",
		"https://", "https://example.com/a b", "https://exa\nmple.com",
	}
	for _, raw := range bad {
		if _, err := ParseSource(raw); err == nil {
			t.Errorf("ParseSource(%q) accepted an invalid URL", raw)
		}
	}
}

func TestNormalizeSourcesDedupesAndRejects(t *testing.T) {
	got, err := NormalizeSources([]string{
		" https://example.com/a ", "https://example.com/a", "http://other.test/b", "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "https://example.com/a" || got[1] != "http://other.test/b" {
		t.Fatalf("NormalizeSources = %v", got)
	}
	if _, err := NormalizeSources([]string{"not a url"}); err == nil {
		t.Fatal("invalid source accepted")
	}
}
