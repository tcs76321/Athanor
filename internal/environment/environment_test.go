package environment

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectPythonRequirements(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "requirements.txt", "requests==2.32.3\n")
	write(t, dir, "pytest.ini", "[pytest]\n")
	spec, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Language != "python" || spec.Manager != "pip" {
		t.Fatalf("spec = %+v", spec)
	}
	if !strings.Contains(spec.Install, "--target /env") || !strings.Contains(spec.Install, "-r requirements.txt") {
		t.Fatalf("install = %q", spec.Install)
	}
	if spec.TestCommand != "pytest -q" {
		t.Fatalf("test command = %q", spec.TestCommand)
	}
	cmd := spec.SetupCommand()
	for _, want := range []string{"socat", "HTTP_PROXY=http://127.0.0.1:3128", "python -m pip install"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("setup command missing %q: %s", want, cmd)
		}
	}
}

func TestDetectPyproject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "pyproject.toml", "[project]\nname='x'\n")
	spec, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Install != "python -m pip install --no-cache-dir --target /env ." {
		t.Fatalf("install = %q", spec.Install)
	}
}

func TestDetectUnsupportedAndEmpty(t *testing.T) {
	node := t.TempDir()
	write(t, node, "package.json", "{}")
	if _, err := Detect(node); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("node = %v, want ErrUnsupported", err)
	}
	empty := t.TempDir()
	spec, err := Detect(empty)
	if err != nil {
		t.Fatal(err)
	}
	if spec.NeedsSetup() || spec.SetupCommand() != "" {
		t.Fatalf("empty repo needs setup: %+v", spec)
	}
}
