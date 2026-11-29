package recipe

import (
	"fmt"

	"github.com/tcs76321/athanor/internal/gateway"
)

// DefaultPackageHosts is the official registry/build-source allowlist for the
// forge package proxy. It names vendor registries and OS archives, never a
// blog, mirror, or arbitrary CDN.
var DefaultPackageHosts = []string{
	"pypi.org", "files.pythonhosted.org", "python.org",
	"registry.npmjs.org", "nodejs.org", "npmjs.com",
	"nuget.org", "api.nuget.org", "microsoft.com", "dotnet.microsoft.com",
	"packages.microsoft.com",
	"crates.io", "static.crates.io",
	"deb.debian.org", "security.debian.org",
	"archive.ubuntu.com", "security.ubuntu.com",
	"dl.fedoraproject.org", "cdn.fedoraproject.org",
	"dl-cdn.alpinelinux.org", "alpinelinux.org",
	"godotengine.org",
}

// NewPackageProxyPolicy builds the deny-by-default policy the forge/browser
// proxy uses for package traffic. Extra hosts are appended only by an explicit
// operator choice; the default set itself is not user-editable here.
func NewPackageProxyPolicy(extra []string) (*gateway.Policy, error) {
	allow := append([]string(nil), DefaultPackageHosts...)
	allow = append(allow, extra...)
	p, err := gateway.NewPolicyWithOptions(gateway.PolicyOptions{
		DefaultPolicy: "deny",
		AllowList:     allow,
	})
	if err != nil {
		return nil, fmt.Errorf("building package proxy policy: %w", err)
	}
	return p, nil
}
