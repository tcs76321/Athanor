// Package recipe defines the typed capability-recipe contract (ADR-0157).
//
// A recipe is a standard OCI image plus a manifest. It is not a plugin: it
// carries no Athanor code and cannot grant tools, network, or credentials. The
// package is deliberately pure (no store, no model, no filesystem): the forge,
// the evidence pipeline, and the consent ledger build on these validators.
package recipe

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Method is the install method a recipe declares. The set is closed: a recipe
// cannot smuggle in a shell script or an arbitrary command. `tarball` is a
// signed release archive with a digest; it is not `curl | sh`.
type Method string

const (
	MethodAPT     Method = "apt"
	MethodDNF     Method = "dnf"
	MethodAPK     Method = "apk"
	MethodPIP     Method = "pip"
	MethodNPM     Method = "npm"
	MethodNuGet   Method = "nuget"
	MethodCargo   Method = "cargo"
	MethodTarball Method = "tarball"
)

// Valid reports whether m is a supported install method.
func (m Method) Valid() bool {
	switch m {
	case MethodAPT, MethodDNF, MethodAPK, MethodPIP, MethodNPM,
		MethodNuGet, MethodCargo, MethodTarball:
		return true
	default:
		return false
	}
}

// HostContext describes where the method runs. Brew is deliberately absent:
// it is a macOS host installer, not a pod installer (ADR-0157).
func (m Method) HostContext() string {
	switch m {
	case MethodAPT, MethodDNF, MethodAPK:
		return "pod"
	case MethodPIP, MethodNPM, MethodNuGet, MethodCargo:
		return "pod"
	case MethodTarball:
		return "pod"
	default:
		return ""
	}
}

// Source is one official artifact the recipe depends on.
type Source struct {
	URL       string `yaml:"url" json:"url"`
	SHA256    string `yaml:"sha256,omitempty" json:"sha256,omitempty"`
	Signature string `yaml:"signature,omitempty" json:"signature,omitempty"`
}

// Package is one pinned package. Source names the official registry/repository;
// Digest is required for a tarball and recommended for every other method.
type Package struct {
	Name    string `yaml:"name" json:"name"`
	Version string `yaml:"version" json:"version"`
	Source  string `yaml:"source" json:"source"`
	Digest  string `yaml:"digest,omitempty" json:"digest,omitempty"`
}

// Install is the deterministic install plan.
type Install struct {
	Method   Method    `yaml:"method" json:"method"`
	Packages []Package `yaml:"packages" json:"packages"`
}

// Manifest is one recipe version. The proposal is structurally validated
// before it can be shown to a user; the approved form additionally requires a
// built SBOM and image digest.
type Manifest struct {
	ID         string `yaml:"id" json:"id"`
	Version    string `yaml:"version" json:"version"`
	Technology string `yaml:"technology" json:"technology"`
	Base       string `yaml:"base" json:"base"`
	// Image is the OCI repository the forge publishes (without a digest).
	// The approved pin is Image@Digest.
	Image        string              `yaml:"image,omitempty" json:"image,omitempty"`
	Sources      []Source            `yaml:"sources" json:"sources"`
	Install      Install             `yaml:"install" json:"install"`
	Commands     map[string][]string `yaml:"commands,omitempty" json:"commands,omitempty"`
	Checks       [][]string          `yaml:"checks,omitempty" json:"checks,omitempty"`
	Capabilities []string            `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
	SBOM         string              `yaml:"sbom,omitempty" json:"sbom,omitempty"`
	Digest       string              `yaml:"digest,omitempty" json:"digest,omitempty"`
}

var (
	idRe      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)
	versionRe = regexp.MustCompile(`^[0-9][0-9A-Za-z._+:-]*$`)
)

// ValidateProposal checks the structure before the evidence/review/consent
// stages. It does not require a built image.
func (m Manifest) ValidateProposal() error {
	var errs []error
	if !idRe.MatchString(m.ID) {
		errs = append(errs, fmt.Errorf("id %q must match %s", m.ID, idRe))
	}
	if !versionRe.MatchString(m.Version) || isFloating(m.Version) {
		errs = append(errs, fmt.Errorf("version %q must be a pinned release (not latest/*)", m.Version))
	}
	if strings.TrimSpace(m.Technology) == "" {
		errs = append(errs, errors.New("technology is required"))
	}
	if !strings.Contains(m.Base, "@sha256:") {
		errs = append(errs, fmt.Errorf("base %q must be pinned by digest (@sha256:...)", m.Base))
	}
	if m.Image != "" && strings.Contains(m.Image, "@") {
		errs = append(errs, errors.New("image must be a repository reference without a digest (the pin appends the digest)"))
	}
	if len(m.Sources) == 0 {
		errs = append(errs, errors.New("at least one official source is required"))
	}
	for i, s := range m.Sources {
		if err := validateSourceURL(s.URL); err != nil {
			errs = append(errs, fmt.Errorf("sources[%d]: %w", i, err))
		}
		if s.SHA256 == "" && s.Signature == "" {
			errs = append(errs, fmt.Errorf("sources[%d] needs a sha256 or signature", i))
		}
	}
	if !m.Install.Method.Valid() {
		errs = append(errs, fmt.Errorf("install.method %q is not one of the closed methods", m.Install.Method))
	}
	if len(m.Install.Packages) == 0 {
		errs = append(errs, errors.New("install.packages must not be empty"))
	}
	for i, p := range m.Install.Packages {
		if strings.TrimSpace(p.Name) == "" {
			errs = append(errs, fmt.Errorf("install.packages[%d].name is required", i))
		}
		if !versionRe.MatchString(p.Version) || isFloating(p.Version) {
			errs = append(errs, fmt.Errorf("install.packages[%d].version %q must be pinned", i, p.Version))
		}
		if err := validateSourceURL(p.Source); err != nil {
			errs = append(errs, fmt.Errorf("install.packages[%d].source: %w", i, err))
		}
		if m.Install.Method == MethodTarball && !strings.HasPrefix(p.Digest, "sha256:") {
			errs = append(errs, fmt.Errorf("install.packages[%d] is a tarball without a sha256 digest", i))
		}
	}
	if len(m.Commands) == 0 {
		errs = append(errs, errors.New("at least one command is required"))
	}
	for name, argv := range m.Commands {
		if strings.TrimSpace(name) == "" || len(argv) == 0 {
			errs = append(errs, fmt.Errorf("command %q must have a name and at least one argv element", name))
		}
	}
	for i, argv := range m.Checks {
		if len(argv) == 0 {
			errs = append(errs, fmt.Errorf("checks[%d] must have at least one argv element", i))
		}
	}
	return errors.Join(errs...)
}

// Reference returns the digest-pinned image reference, or empty when the
// forge has not produced either half.
func (m Manifest) Reference() string {
	if strings.TrimSpace(m.Image) == "" || !strings.HasPrefix(m.Digest, "sha256:") {
		return ""
	}
	return m.Image + "@" + m.Digest
}

// ValidateApproved requires the forge result. A recipe cannot be used before
// this passes and a user consent is recorded (ADR-0157).
func (m Manifest) ValidateApproved() error {
	var errs []error
	if err := m.ValidateProposal(); err != nil {
		errs = append(errs, err)
	}
	if strings.TrimSpace(m.SBOM) == "" {
		errs = append(errs, errors.New("an approved recipe needs a built SBOM"))
	}
	if strings.TrimSpace(m.Image) == "" {
		errs = append(errs, errors.New("an approved recipe needs an OCI image repository"))
	}
	if !strings.HasPrefix(m.Digest, "sha256:") {
		errs = append(errs, errors.New("an approved recipe needs a sha256 image digest"))
	}
	return errors.Join(errs...)
}

func validateSourceURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("source URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("source %q must use https", raw)
	}
	if u.Host == "" {
		return fmt.Errorf("source %q has no host", raw)
	}
	return nil
}

func isFloating(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "latest", "*", "head", "main", "master":
		return true
	default:
		return false
	}
}
