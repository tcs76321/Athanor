// Package gate also enforces the UI's read-model boundary: the UI renders
// state, it does not open the database. A handler that needs a new query adds
// a typed method to the owning repository or internal/readmodel.
package gate

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestGateUINoDirectDatabaseAccess fails when a production UI file imports
// database/sql or calls Store.DB(). reads belong in readmodel or a domain
// repository; writes belong outside internal/ui entirely.
func TestGateUINoDirectDatabaseAccess(t *testing.T) {
	root := "../../internal/ui"
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			t.Errorf("parsing %s: %v", path, perr)
			return nil
		}
		for _, imp := range file.Imports {
			quoted, uerr := strconv.Unquote(imp.Path.Value)
			if uerr == nil && quoted == "database/sql" {
				t.Errorf("%s imports database/sql — the UI must use readmodel or a domain repository", relPath(path))
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "DB" {
				return true
			}
			t.Errorf("%s calls .DB() — the UI must use readmodel or a domain repository", relPath(path))
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
