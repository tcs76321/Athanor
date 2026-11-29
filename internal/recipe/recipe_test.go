package recipe

import (
	"strings"
	"testing"
	"time"
)

const testDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validManifest() Manifest {
	return Manifest{
		ID:         "python-base",
		Version:    "3.12.7",
		Technology: "python",
		Base:       "python:3.12-slim@" + testDigest,
		Image:      "ghcr.io/athanor/python-base",
		Sources: []Source{{
			URL: "https://python.org/downloads/release/python-3127/", SHA256: testDigest,
		}},
		Install: Install{
			Method: MethodPIP,
			Packages: []Package{{
				Name: "pytest", Version: "8.3.3",
				Source: "https://pypi.org/project/pytest/", Digest: testDigest,
			}},
		},
		Commands: map[string][]string{
			"test": {"pytest", "-q"},
			"run":  {"python", "-V"},
		},
		Capabilities: []string{"code", "data"},
	}
}

func TestValidateProposal(t *testing.T) {
	if err := validManifest().ValidateProposal(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestValidateProposalRejectsUnsafeShapes(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Manifest)
		want string
	}{
		{"floating version", func(m *Manifest) { m.Version = "latest" }, "pinned release"},
		{"unpinned base", func(m *Manifest) { m.Base = "python:3.12-slim" }, "pinned by digest"},
		{"http source", func(m *Manifest) { m.Sources[0].URL = "http://python.org/x" }, "https"},
		{"source unhashed", func(m *Manifest) { m.Sources[0].SHA256 = "" }, "sha256 or signature"},
		{"bad method", func(m *Manifest) { m.Install.Method = "script" }, "closed methods"},
		{"no packages", func(m *Manifest) { m.Install.Packages = nil }, "must not be empty"},
		{"latest package", func(m *Manifest) { m.Install.Packages[0].Version = "*" }, "must be pinned"},
		{"tarball no digest", func(m *Manifest) {
			m.Install.Method = MethodTarball
			m.Install.Packages[0].Digest = ""
		}, "without a sha256 digest"},
		{"no commands", func(m *Manifest) { m.Commands = nil }, "at least one command"},
		{"empty argv", func(m *Manifest) { m.Commands["test"] = nil }, "at least one argv"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := validManifest()
			tc.edit(&m)
			err := m.ValidateProposal()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateApprovedRequiresForgeResult(t *testing.T) {
	m := validManifest()
	if err := m.ValidateApproved(); err == nil || !strings.Contains(err.Error(), "SBOM") {
		t.Fatalf("approved without SBOM: %v", err)
	}
	m.SBOM = `{"packages":[]}`
	if err := m.ValidateApproved(); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("approved without image digest: %v", err)
	}
	m.Digest = testDigest
	if err := m.ValidateApproved(); err != nil {
		t.Fatalf("valid approved manifest rejected: %v", err)
	}
}

func TestSourcePolicy(t *testing.T) {
	p := DefaultSourcePolicy()
	for _, u := range []string{
		"https://python.org/downloads", "https://docs.python.org/3/",
		"https://pypi.org/project/x/", "https://registry.npmjs.org/x",
		"https://packages.microsoft.com/ubuntu/22.04/prod",
	} {
		if err := p.CheckURL(u); err != nil {
			t.Errorf("%s rejected: %v", u, err)
		}
	}
	for _, u := range []string{
		"http://python.org/x", "https://evilpython.org/x",
		"https://python.org.evil.example/x", "https://blog.example.com/x",
	} {
		if err := p.CheckURL(u); err == nil {
			t.Errorf("%s accepted by the official policy", u)
		}
	}
	any := SourcePolicy{AllowAnyHTTPS: true}
	if err := any.CheckURL("https://blog.example.com/x"); err != nil {
		t.Fatalf("AllowAnyHTTPS rejected: %v", err)
	}
}

func TestConsentOrdering(t *testing.T) {
	now := time.Now().UTC()
	build := Consent{
		RecipeID: "python-base", Version: "3.12.7", Stage: StageBuild,
		Decision: DecisionApproved, Scope: ScopeGlobal,
		EvidenceHash: "e", ReviewHash: "r", At: now,
	}
	use := build
	use.Stage = StageUse
	if err := ValidateConsent(build); err != nil {
		t.Fatal(err)
	}
	if err := AllowUse(build, use); err != nil {
		t.Fatal(err)
	}
	use.Stage = StageBuild
	if err := AllowUse(build, use); err == nil {
		t.Fatal("a build consent must not satisfy the use gate")
	}
	bad := build
	bad.Scope = ScopeProject
	if err := ValidateConsent(bad); err == nil {
		t.Fatal("project consent without a project id must fail")
	}
	bad = build
	bad.EvidenceHash = ""
	if err := ValidateConsent(bad); err == nil {
		t.Fatal("approval without evidence hash must fail")
	}
}

func TestReviewNeedsCitations(t *testing.T) {
	r := Review{
		RecipeID: "python-base", Version: "3.12.7",
		Verdict: VerdictReject, Confidence: 0.8,
		Concerns: []string{"unofficial source"}, EvidenceHash: "e",
	}
	if err := ValidateReview(r); err == nil || !strings.Contains(err.Error(), "cite") {
		t.Fatalf("uncited review: %v", err)
	}
	r.Citations = []string{"https://python.org/"}
	if err := ValidateReview(r); err != nil {
		t.Fatal(err)
	}
}
