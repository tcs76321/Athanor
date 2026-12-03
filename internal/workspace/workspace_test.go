package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeGit struct {
	initErr   error
	commitErr error
	initDir   string
	commitDir string
	message   string
}

func (f *fakeGit) Init(_ context.Context, dir string) error {
	f.initDir = dir
	return f.initErr
}

func (f *fakeGit) CommitAll(_ context.Context, dir, message string) error {
	f.commitDir = dir
	f.message = message
	return f.commitErr
}

func TestCreatePythonWorkspace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "topic-radar")
	git := &fakeGit{}
	res, err := Create(context.Background(), git, Options{
		Path: path, Name: "Topic Radar", Goal: "Build a cited RSS brief.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.TestCommand != "pytest -q" || res.Language != "python" {
		t.Fatalf("result = %+v", res)
	}
	if git.initDir != path || git.commitDir != path {
		t.Fatalf("git calls = init %q commit %q", git.initDir, git.commitDir)
	}
	if !strings.Contains(git.message, "scaffold") {
		t.Fatalf("commit message = %q", git.message)
	}
	for _, rel := range []string{"README.md", ".gitignore", "pyproject.toml",
		"src/topic_radar/__init__.py", "tests/test_smoke.py"} {
		if _, err := os.Stat(filepath.Join(path, filepath.FromSlash(rel))); err != nil {
			t.Errorf("missing %s: %v", rel, err)
		}
	}
	body, _ := os.ReadFile(filepath.Join(path, "tests/test_smoke.py"))
	if !strings.Contains(string(body), "from topic_radar import __version__") {
		t.Fatalf("smoke test = %s", body)
	}
}

func TestCreateRejectsExistingPathAndBadParent(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(context.Background(), &fakeGit{}, Options{
		Path: existing, Goal: "x",
	}); err == nil {
		t.Fatal("existing path accepted")
	}
	if _, err := Create(context.Background(), &fakeGit{}, Options{
		Path: filepath.Join(dir, "missing", "repo"), Goal: "x",
	}); err == nil {
		t.Fatal("missing parent accepted")
	}
	if _, err := Create(context.Background(), &fakeGit{}, Options{
		Path: "relative/repo", Goal: "x",
	}); err == nil {
		t.Fatal("relative path accepted")
	}
}

func TestCreateCleansUpOnGitFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "repo")
	_, err := Create(context.Background(), &fakeGit{initErr: errors.New("no git")}, Options{
		Path: path, Goal: "Build something.",
	})
	if err == nil {
		t.Fatal("want git failure")
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial workspace survived: %v", statErr)
	}
}

func TestPackageNameAndSlug(t *testing.T) {
	cases := map[string]string{
		"Topic Radar":           "topic_radar",
		"Build a 3D viewer":     "build_a_3d_viewer",
		"123 starts with digit": "p_123_starts_with_digit",
	}
	for in, want := range cases {
		got, err := PackageName(in)
		if err != nil || got != want {
			t.Errorf("PackageName(%q) = %q/%v, want %q", in, got, err, want)
		}
	}
	if got := Slug("Topic Radar!"); got != "topic-radar" {
		t.Errorf("Slug = %q", got)
	}
	if got := Slug(""); got != "athanor-project" {
		t.Errorf("empty Slug = %q", got)
	}
}
