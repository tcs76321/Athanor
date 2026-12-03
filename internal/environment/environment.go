// Package environment detects a project's dependency setup and produces the
// bounded setup-pod command. It is pure detection: no I/O beyond small known
// manifests, no execution.
package environment

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tcs76321/athanor/internal/project"
)

// ErrUnsupported reports a repository whose ecosystem is not wired yet.
var ErrUnsupported = errors.New("environment: unsupported ecosystem")

// Spec is the detected environment.
type Spec struct {
	Language    string
	Manager     string
	Files       []string
	Install     string // shell command; empty means no dependencies to install
	TestCommand string
}

// NeedsSetup reports whether there is anything to install.
func (s Spec) NeedsSetup() bool { return strings.TrimSpace(s.Install) != "" }

// Detect inspects a repository. Python is supported first; an unknown
// ecosystem is reported rather than guessed.
func Detect(repoPath string) (Spec, error) {
	if strings.TrimSpace(repoPath) == "" {
		return Spec{}, errors.New("environment: repository path is required")
	}
	info, err := os.Stat(repoPath)
	if err != nil {
		return Spec{}, fmt.Errorf("environment: repository %q: %w", repoPath, err)
	}
	if !info.IsDir() {
		return Spec{}, fmt.Errorf("environment: %q is not a directory", repoPath)
	}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(repoPath, name))
		return err == nil
	}
	switch {
	case has("requirements.txt"):
		return Spec{
			Language: "python", Manager: "pip", Files: []string{"requirements.txt"},
			Install:     pythonInstall("-r requirements.txt"),
			TestCommand: project.DetectTestCommand(repoPath),
		}, nil
	case has("pyproject.toml"):
		return Spec{
			Language: "python", Manager: "pip", Files: []string{"pyproject.toml"},
			Install:     pythonInstall("."),
			TestCommand: project.DetectTestCommand(repoPath),
		}, nil
	case has("setup.py"):
		return Spec{
			Language: "python", Manager: "pip", Files: []string{"setup.py"},
			Install:     pythonInstall("."),
			TestCommand: project.DetectTestCommand(repoPath),
		}, nil
	case has("package.json"):
		return Spec{}, fmt.Errorf("%w: Node/npm setup is not wired yet", ErrUnsupported)
	case has("go.mod"):
		return Spec{}, fmt.Errorf("%w: Go module setup is not wired yet", ErrUnsupported)
	case has("Cargo.toml"):
		return Spec{}, fmt.Errorf("%w: Rust/cargo setup is not wired yet", ErrUnsupported)
	case has("pom.xml") || has("build.gradle") || has("build.gradle.kts"):
		return Spec{}, fmt.Errorf("%w: JVM setup is not wired yet", ErrUnsupported)
	default:
		// A repository with no dependency manifest needs no setup; the base
		// image is the environment.
		return Spec{Language: "unknown", TestCommand: project.DetectTestCommand(repoPath)}, nil
	}
}

func pythonInstall(target string) string {
	return "python -m pip install --no-cache-dir --target /env " + target
}

// SetupCommand wraps the install in the package-proxy bridge. The pod has no
// network; socat exposes the mounted Unix socket on loopback and pip uses it
// as an HTTP proxy.
func (s Spec) SetupCommand() string {
	if !s.NeedsSetup() {
		return ""
	}
	return strings.Join([]string{
		"set -eu",
		"socat TCP-LISTEN:3128,fork,reuseaddr UNIX-CONNECT:/run/athanor-proxy >/dev/null 2>&1 &",
		"sleep 1",
		"export HTTP_PROXY=http://127.0.0.1:3128",
		"export HTTPS_PROXY=http://127.0.0.1:3128",
		"export NO_PROXY=127.0.0.1,localhost",
		s.Install,
	}, "\n")
}
