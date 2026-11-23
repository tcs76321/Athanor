package intake

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/gateway"
	"github.com/tcs76321/athanor/internal/netgrant"
	"github.com/tcs76321/athanor/internal/project"
)

// SourceGrants is the project-scoped network-grant surface. It is optional:
// a nil implementation keeps the global allowlist as the only decision.
type SourceGrants interface {
	ActiveForProject(ctx context.Context, projectID string, now time.Time) ([]netgrant.Grant, error)
}

// FilterSources keeps only URLs whose host is on the gateway allowlist. The
// rule matches the gateway: an exact host or a dot-boundary suffix, so
// "wikipedia.org" does not allow "evilwikipedia.org". A nil allowlist is a
// test/no-policy signal and passes the input through; production always
// supplies the configured list, including the empty list (deny all).
func FilterSources(sources, allow []string) []string {
	if allow == nil {
		return sources
	}
	return filterSources(sources, func(u *url.URL) bool {
		host := strings.ToLower(u.Hostname())
		for _, entry := range allow {
			entry = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(entry, ".")))
			if entry == "" {
				continue
			}
			if host == entry || strings.HasSuffix(host, "."+entry) {
				return true
			}
		}
		return false
	})
}

// FilterSourcesForProject applies the global allowlist and active project
// grants. This is the path discovery, planning, and approval use; a source
// approved through the HITL access queue must reach the plan.
func FilterSourcesForProject(ctx context.Context, sources, allow []string, projectID string, grants SourceGrants) []string {
	if allow == nil && grants == nil {
		return sources
	}
	var active []netgrant.Grant
	if grants != nil && projectID != "" {
		if list, err := grants.ActiveForProject(ctx, projectID, time.Now()); err == nil {
			active = list
		}
	}
	return filterSources(sources, func(u *url.URL) bool {
		host := strings.ToLower(u.Hostname())
		for _, entry := range allow {
			entry = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(entry, ".")))
			if entry == "" {
				continue
			}
			if host == entry || strings.HasSuffix(host, "."+entry) {
				return true
			}
		}
		now := time.Now()
		for _, g := range active {
			var expiry time.Time
			if g.ExpiresAt != nil {
				expiry = *g.ExpiresAt
			}
			if (gateway.Grant{Scheme: g.Scheme, Host: g.Host, PathPrefix: g.PathPrefix, ExpiresAt: expiry}).Matches(u, now) {
				return true
			}
		}
		return false
	})
}

func filterSources(sources []string, allowed func(*url.URL) bool) []string {
	out := make([]string, 0, len(sources))
	for _, raw := range sources {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		src, err := project.ParseSource(raw)
		if err != nil {
			continue
		}
		if src.Local {
			out = append(out, src.URL)
			continue
		}
		parsed, err := url.Parse(src.URL)
		if err != nil || !allowed(parsed) {
			continue
		}
		out = append(out, raw)
	}
	return out
}
