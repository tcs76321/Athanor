// Package reposearch provides a bounded, contained text search over a
// repository. It is shared by chat and the engine's repair observation loop so
// both surfaces have identical symlink and path-containment behavior.
package reposearch

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tcs76321/athanor/internal/airlock/paths"
)

// Hit is one matching line.
type Hit struct {
	Path string
	Line int
	Text string
}

// Options bounds one search.
type Options struct {
	MaxHits      int
	MaxFiles     int
	MaxFileBytes int
	MaxScanBytes int
}

// DefaultOptions is conservative: 40 hits, 2000 files, 1 MiB per file, 16 MiB
// scanned.
func DefaultOptions() Options {
	return Options{MaxHits: 40, MaxFiles: 2000, MaxFileBytes: 1 << 20, MaxScanBytes: 16 << 20}
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".venv": true, "__pycache__": true,
}

// Search finds the first matching line per file under root. It never follows a
// symlink: a repository cannot point at a host/container file and have it
// quoted back into a prompt.
func Search(root, query string, opts Options) ([]Hit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("reposearch: empty query")
	}
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("reposearch: empty root")
	}
	if opts.MaxHits <= 0 {
		opts.MaxHits = DefaultOptions().MaxHits
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = DefaultOptions().MaxFiles
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = DefaultOptions().MaxFileBytes
	}
	if opts.MaxScanBytes <= 0 {
		opts.MaxScanBytes = DefaultOptions().MaxScanBytes
	}
	needle := strings.ToLower(query)
	var hits []Hit
	files, scanned := 0, 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if files >= opts.MaxFiles || len(hits) >= opts.MaxHits || scanned >= opts.MaxScanBytes {
			return filepath.SkipAll
		}
		files++
		info, err := d.Info()
		if err != nil || info.Size() > int64(opts.MaxFileBytes) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		f, err := paths.OpenNoFollow(root, filepath.ToSlash(rel))
		if err != nil {
			return nil
		}
		data, rerr := io.ReadAll(io.LimitReader(f, int64(opts.MaxFileBytes)+1))
		_ = f.Close()
		if rerr != nil || len(data) == 0 || len(data) > opts.MaxFileBytes {
			return nil
		}
		scanned += len(data)
		if bytes.IndexByte(data[:min(len(data), 512)], 0) >= 0 {
			return nil
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(strings.ToLower(line), needle) {
				hits = append(hits, Hit{
					Path: filepath.ToSlash(rel), Line: i + 1,
					Text: strings.TrimSpace(line),
				})
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return hits, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
