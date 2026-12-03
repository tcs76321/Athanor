package reposearch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchFindsPathsAndSkipsSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "app.py"), []byte("first\nneedle here\nlast\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("needle outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "leak.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	hits, err := Search(root, "needle", DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "src/app.py" || hits[0].Line != 2 {
		t.Fatalf("hits = %+v", hits)
	}
	if strings.Contains(hits[0].Text, "outside") {
		t.Fatal("search followed a symlink outside the repository")
	}
}

func TestSearchBoundsHits(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(filepath.Join(root, string(rune('a'+i))+".txt"), []byte("needle\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hits, err := Search(root, "needle", Options{MaxHits: 2, MaxFiles: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2", len(hits))
	}
}
