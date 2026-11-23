package gate

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// persistenceMethods are write-shaped calls whose error must be logged or
// returned. A blank assignment (`_ =` or `_, _ =`) on one of these is a silent
// state-loss path. Cleanup (Close/Rollback/Remove) and response writes are
// deliberately absent: their errors are not actionable after the fact.
var persistenceMethods = map[string]bool{
	"AppendEvent":     true,
	"Exec":            true,
	"ExecContext":     true,
	"Put":             true,
	"PutSystemState":  true,
	"Transition":      true,
	"SetRecoveryFlag": true,
	"Commit":          true,
	"Create":          true,
	"Update":          true,
	"Delete":          true,
	"Insert":          true,
	"Upsert":          true,
	"Save":            true,
	"WriteFile":       true,
	"Reserve":         true,
	"Spend":           true,
	"Settle":          true,
	"Release":         true,
	"MarkInjected":    true,
}

// TestGatePersistenceErrorsAreChecked fails when production code discards the
// error from a state-changing call. This is the focused counterpart to
// errcheck: `check-blank` would also flag every legitimate Close and Rollback,
// so the repository keeps the broad linter quiet and enforces the writes here.
func TestGatePersistenceErrorsAreChecked(t *testing.T) {
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				t.Errorf("parsing %s: %v", path, perr)
				return nil
			}
			ast.Inspect(file, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok || len(as.Lhs) == 0 {
					return true
				}
				for _, lhs := range as.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok || id.Name != "_" {
						return true
					}
				}
				for _, rhs := range as.Rhs {
					call, ok := rhs.(*ast.CallExpr)
					if !ok {
						continue
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || !persistenceMethods[sel.Sel.Name] {
						continue
					}
					t.Errorf("%s: discards %s error — log it or return it (persistence gate)",
						fset.Position(call.Pos()), sel.Sel.Name)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
