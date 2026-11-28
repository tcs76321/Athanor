package recipe

import (
	"fmt"
	"net/url"
	"strings"
)

// SourcePolicy is the official-source allowlist for recipe evidence and
// packages. The default list is intentionally small; an operator can extend it
// only by an explicit configuration change (ADR-0157).
type SourcePolicy struct {
	// AllowedHostSuffixes matches the URL host itself and any subdomain
	// (".example.com" semantics, but written without a leading dot).
	AllowedHostSuffixes []string
	// AllowAnyHTTPS is a test/development escape hatch. It must never be the
	// production default.
	AllowAnyHTTPS bool
}

// DefaultSourcePolicy is the conservative official-source set for the first
// recipe wave. It names vendors and package registries, not blogs or mirrors.
func DefaultSourcePolicy() SourcePolicy {
	return SourcePolicy{AllowedHostSuffixes: []string{
		"debian.org", "ubuntu.com", "fedoraproject.org", "alpinelinux.org",
		"python.org", "pypi.org", "files.pythonhosted.org",
		"nodejs.org", "npmjs.com", "registry.npmjs.org",
		"nuget.org", "api.nuget.org", "microsoft.com", "dotnet.microsoft.com",
		"packages.microsoft.com",
		"crates.io", "static.crates.io",
		"godotengine.org",
	}}
}

// CheckURL rejects a non-HTTPS URL or a host outside the policy. It is a
// suffix match on a label boundary, so `evilpython.org` does not match
// `python.org`.
func (p SourcePolicy) CheckURL(raw string) error {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("source %q must use https", raw)
	}
	if p.AllowAnyHTTPS {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	for _, suffix := range p.AllowedHostSuffixes {
		s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), "."))
		if s == "" {
			continue
		}
		if host == s || strings.HasSuffix(host, "."+s) {
			return nil
		}
	}
	return fmt.Errorf("source host %q is not on the official allowlist", host)
}

// CheckManifest applies the policy to every source and package source.
func (p SourcePolicy) CheckManifest(m Manifest) error {
	for i, s := range m.Sources {
		if err := p.CheckURL(s.URL); err != nil {
			return fmt.Errorf("sources[%d]: %w", i, err)
		}
	}
	for i, pkg := range m.Install.Packages {
		if err := p.CheckURL(pkg.Source); err != nil {
			return fmt.Errorf("install.packages[%d]: %w", i, err)
		}
	}
	return nil
}
