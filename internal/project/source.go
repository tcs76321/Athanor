package project

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode"
)

// Source is one normalized source entry the project may read. It is either an
// http(s) URL or a safe relative file under the project's source root.
type Source struct {
	Raw   string
	URL   string
	Host  string
	Local bool
}

// ParseSource validates and normalizes one operator-entered source. HTTP(S)
// URLs must have a real host and no embedded credentials. A value without a
// scheme is treated as a relative local file (the source layer's declared
// file path) and must not escape its root.
func ParseSource(raw string) (Source, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Source{}, fmt.Errorf("source is empty")
	}
	if len(raw) > 2048 {
		return Source{}, fmt.Errorf("source is longer than 2048 characters")
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return Source{}, fmt.Errorf("source contains whitespace or control characters")
		}
	}
	if !strings.Contains(raw, "://") {
		if i := strings.Index(raw, ":"); i > 0 && !strings.Contains(raw[:i], "/") {
			scheme := strings.ToLower(raw[:i])
			if scheme != "http" && scheme != "https" {
				return Source{}, fmt.Errorf("source URL must use http or https")
			}
		}
		return parseLocalSource(raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Source{}, fmt.Errorf("invalid source URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return Source{}, fmt.Errorf("source URL must use http or https")
	}
	if u.User != nil {
		return Source{}, fmt.Errorf("source URL must not embed credentials")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return Source{}, fmt.Errorf("source URL has no host")
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	return Source{Raw: raw, URL: u.String(), Host: host}, nil
}

func parseLocalSource(raw string) (Source, error) {
	if strings.ContainsAny(raw, "\x00") {
		return Source{}, fmt.Errorf("source path contains a NULL byte")
	}
	clean := path.Clean(strings.ReplaceAll(raw, "\\", "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return Source{}, fmt.Errorf("source path must be a relative file under the source root")
	}
	first := strings.SplitN(clean, "/", 2)[0]
	if strings.Contains(clean, "/") && strings.Contains(first, ".") && !strings.HasPrefix(first, ".") {
		return Source{}, fmt.Errorf("source URL must use http or https")
	}
	return Source{Raw: raw, URL: clean, Local: true}, nil
}

// NormalizeSources validates, normalizes, and de-duplicates a source list.
// It is used by project create/update so the UI, API, and CLI share one rule.
func NormalizeSources(sources []string) ([]string, error) {
	out := make([]string, 0, len(sources))
	seen := map[string]bool{}
	for _, raw := range sources {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		s, err := ParseSource(raw)
		if err != nil {
			return nil, fmt.Errorf("source %q: %w", strings.TrimSpace(raw), err)
		}
		key := strings.ToLower(s.URL)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s.URL)
	}
	return out, nil
}
