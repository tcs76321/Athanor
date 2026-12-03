package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSearchProjectSkipsSymlinks proves chat search has the same containment
// as /read: a repository symlink must not expose a host/container file.
func TestSearchProjectSkipsSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("outside-secret needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "inside.txt"), []byte("inside needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "leak.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	svc := &Service{}
	got, hits, err := svc.searchProject(root, "needle", 10)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want only the in-repo file: %q", hits, got)
	}
	if strings.Contains(got, "outside-secret") {
		t.Fatalf("search followed a symlink outside the repository: %q", got)
	}
	if !strings.Contains(got, "inside.txt") {
		t.Fatalf("search missed the in-repo file: %q", got)
	}
}
