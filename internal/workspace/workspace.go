// Package workspace creates a greenfield repository with a deterministic
// baseline scaffold. It is pure filesystem work: the caller supplies a Git
// implementation, so this package never shells out and Gate G1 stays intact.
//
// A fresh workspace exists so a project has a real test command before its
// first job. Without that baseline, a code task has no deterministic verifier
// and can only fall back to the judge.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Git is the repository-initialization seam. The production adapter lives in
// cmd/athanor (the only place allowed to spawn git).
type Git interface {
	Init(ctx context.Context, dir string) error
	CommitAll(ctx context.Context, dir, message string) error
}

// Options describes one new workspace.
type Options struct {
	Path        string
	Name        string
	Goal        string
	Language    string
	TestCommand string
}

// Result is the created workspace.
type Result struct {
	Path        string
	Language    string
	TestCommand string
	Files       []string
}

// Validate checks the requested workspace without touching the filesystem.
func Validate(o Options) error {
	if strings.TrimSpace(o.Path) == "" {
		return errors.New("workspace: path is required")
	}
	if !filepath.IsAbs(o.Path) {
		return fmt.Errorf("workspace: path %q must be absolute", o.Path)
	}
	if strings.TrimSpace(o.Goal) == "" {
		return errors.New("workspace: goal is required")
	}
	switch strings.ToLower(strings.TrimSpace(o.Language)) {
	case "", "python":
	default:
		return fmt.Errorf("workspace: language %q is not supported yet (python only)", o.Language)
	}
	return nil
}

// Create builds a new repository at Options.Path. The path must not already
// exist; a failed create removes the partial directory.
func Create(ctx context.Context, git Git, o Options) (Result, error) {
	if err := Validate(o); err != nil {
		return Result{}, err
	}
	if git == nil {
		return Result{}, errors.New("workspace: git is required")
	}
	lang := strings.ToLower(strings.TrimSpace(o.Language))
	if lang == "" {
		lang = "python"
	}
	parent := filepath.Dir(o.Path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		if err != nil {
			return Result{}, fmt.Errorf("workspace: parent %q is not accessible: %w", parent, err)
		}
		return Result{}, fmt.Errorf("workspace: parent %q is not a directory", parent)
	}
	if _, err := os.Stat(o.Path); err == nil {
		return Result{}, fmt.Errorf("workspace: %q already exists", o.Path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("workspace: checking %q: %w", o.Path, err)
	}
	if err := os.Mkdir(o.Path, 0o755); err != nil {
		return Result{}, fmt.Errorf("workspace: creating %q: %w", o.Path, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(o.Path)
		}
	}()

	files, err := scaffold(o, lang)
	if err != nil {
		return Result{}, err
	}
	for _, f := range files {
		full := filepath.Join(o.Path, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return Result{}, fmt.Errorf("workspace: mkdir for %s: %w", f.path, err)
		}
		if err := os.WriteFile(full, []byte(f.content), 0o644); err != nil {
			return Result{}, fmt.Errorf("workspace: writing %s: %w", f.path, err)
		}
	}
	if err := git.Init(ctx, o.Path); err != nil {
		return Result{}, fmt.Errorf("workspace: git init: %w", err)
	}
	if err := git.CommitAll(ctx, o.Path, "chore: scaffold "+displayName(o)); err != nil {
		return Result{}, fmt.Errorf("workspace: initial commit: %w", err)
	}
	cleanup = false
	testCommand := strings.TrimSpace(o.TestCommand)
	if testCommand == "" {
		testCommand = "pytest -q"
	}
	paths := make([]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, f.path)
	}
	return Result{Path: o.Path, Language: lang, TestCommand: testCommand, Files: paths}, nil
}

type file struct {
	path    string
	content string
}

func scaffold(o Options, lang string) ([]file, error) {
	pkg, err := PackageName(firstNonEmpty(o.Name, o.Goal))
	if err != nil {
		return nil, err
	}
	name := displayName(o)
	readme := "# " + name + "\n\n" + strings.TrimSpace(o.Goal) + "\n"
	switch lang {
	case "python":
		return []file{
			{path: "README.md", content: readme},
			{path: ".gitignore", content: pythonGitignore},
			{path: "pyproject.toml", content: pythonProject(name, pkg)},
			{path: "src/" + pkg + "/__init__.py", content: pythonInit(pkg)},
			{path: "tests/test_smoke.py", content: pythonSmoke(pkg)},
		}, nil
	default:
		return nil, fmt.Errorf("workspace: language %q is not supported yet", lang)
	}
}

const pythonGitignore = `__pycache__/
*.py[cod]
.venv/
venv/
.pytest_cache/
.ruff_cache/
dist/
build/
*.egg-info/
`

func pythonProject(name, pkg string) string {
	return fmt.Sprintf(`[build-system]
requires = ["setuptools>=68"]
build-backend = "setuptools.build_meta"

[project]
name = %q
version = "0.1.0"
description = %q
requires-python = ">=3.10"
dependencies = []

[tool.setuptools.packages.find]
where = ["src"]

[tool.pytest.ini_options]
testpaths = ["tests"]
`, pkg, name)
}

func pythonInit(pkg string) string {
	return fmt.Sprintf(`"""%s package."""

__version__ = "0.1.0"
`, pkg)
}

func pythonSmoke(pkg string) string {
	return fmt.Sprintf(`from %s import __version__


def test_smoke() -> None:
    assert __version__ == "0.1.0"
`, pkg)
}

func displayName(o Options) string {
	if n := strings.TrimSpace(o.Name); n != "" {
		return n
	}
	goal := strings.TrimSpace(o.Goal)
	if i := strings.IndexAny(goal, ".\n"); i > 0 {
		goal = goal[:i]
	}
	if len(goal) > 60 {
		goal = goal[:60]
	}
	if goal == "" {
		return "Athanor project"
	}
	return goal
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// PackageName derives a valid Python package name from a human name or goal.
func PackageName(raw string) (string, error) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	slug := strings.Trim(nonAlnum.ReplaceAllString(lower, "_"), "_")
	if slug == "" {
		return "", errors.New("workspace: cannot derive a package name")
	}
	if slug[0] >= '0' && slug[0] <= '9' {
		slug = "p_" + slug
	}
	if len(slug) > 40 {
		slug = strings.Trim(slug[:40], "_")
	}
	return slug, nil
}

// Slug derives a repository directory name from a human name or goal.
func Slug(raw string) string {
	slug := strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-"), "-")
	if slug == "" {
		slug = "athanor-project"
	}
	if len(slug) > 48 {
		slug = strings.Trim(slug[:48], "-")
	}
	return slug
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
