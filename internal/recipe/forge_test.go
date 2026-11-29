package recipe

import (
	"strings"
	"testing"
)

func TestForgePlanPip(t *testing.T) {
	m := validManifest()
	plan, err := ForgePlan(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Containerfile, "FROM python:3.12-slim@sha256:") {
		t.Fatalf("containerfile = %s", plan.Containerfile)
	}
	if !strings.Contains(plan.Containerfile, "pip install --no-cache-dir pytest==8.3.3") {
		t.Fatalf("install missing: %s", plan.Containerfile)
	}
	if !strings.Contains(plan.Containerfile, "USER 10001") {
		t.Fatalf("non-root user missing: %s", plan.Containerfile)
	}
}

func TestForgePlanAPTAndDNF(t *testing.T) {
	m := validManifest()
	m.Install = Install{Method: MethodAPT, Packages: []Package{{Name: "git", Version: "1:2.43.0", Source: "https://deb.debian.org/debian/"}}}
	p, err := ForgePlan(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Containerfile, "apt-get install -y --no-install-recommends git=1:2.43.0") {
		t.Fatalf("apt line: %s", p.Containerfile)
	}
	m.Install = Install{Method: MethodDNF, Packages: []Package{{Name: "git", Version: "2.43.0", Source: "https://fedoraproject.org/"}}}
	p, err = ForgePlan(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Containerfile, "dnf install -y git-2.43.0") {
		t.Fatalf("dnf line: %s", p.Containerfile)
	}
}

func TestForgePlanRejectsShellInjection(t *testing.T) {
	m := validManifest()
	m.Install.Packages[0].Name = "pytest; rm -rf /"
	if _, err := ForgePlan(m); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("injection accepted: %v", err)
	}
	m = validManifest()
	m.Install.Packages[0].Version = "8.3.3 && curl evil"
	if _, err := ForgePlan(m); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("version injection accepted: %v", err)
	}
}

func TestForgePlanRejectsTarballForNow(t *testing.T) {
	m := validManifest()
	m.Install = Install{Method: MethodTarball, Packages: []Package{{
		Name: "tool", Version: "1.0.0", Source: "https://python.org/tool.tgz", Digest: testDigest,
	}}}
	if _, err := ForgePlan(m); err == nil || !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("tarball plan: %v", err)
	}
}
