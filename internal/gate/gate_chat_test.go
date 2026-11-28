// Gate for the engine-routed chat surface (ADR-0156).
//
// The chat package may not reach for an execution surface. The model never
// selects an operation, so the package must not import the internal API, the
// tool envelope, the engine, os/exec, or an HTTP client. The only model seam
// is a plain text generator passed by cmd/.
package gate

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/llm"
)

// TestGateChatHasNoExecutionSurface walks internal/chat and fails on an import
// that would let the chat layer act directly.
func TestGateChatHasNoExecutionSurface(t *testing.T) {
	forbidden := map[string]string{
		"os/exec":  "process execution",
		"net/http": "direct network access",
		"github.com/tcs76321/athanor/internal/internalapi":  "internal tool API",
		"github.com/tcs76321/athanor/internal/toolenvelope": "tool envelope",
		"github.com/tcs76321/athanor/internal/engine":       "engine execution surface",
	}
	root := "../../internal/chat"
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if perr != nil {
			t.Errorf("parsing %s: %v", path, perr)
			return nil
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if why, bad := forbidden[p]; bad {
				t.Errorf("%s imports %s (%s) — chat is engine-routed and must not act (ADR-0156)", path, p, why)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestGateChatModelRequestHasNoTools proves the model request type has no
// tool/function field. The chat adapter can only send system+user prose.
func TestGateChatModelRequestHasNoTools(t *testing.T) {
	typ := reflect.TypeOf(llm.Request{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.ToLower(typ.Field(i).Name)
		tag := strings.ToLower(typ.Field(i).Tag.Get("json"))
		if strings.Contains(name, "tool") || strings.Contains(tag, "tool") ||
			strings.Contains(name, "function") || strings.Contains(tag, "function") {
			t.Fatalf("llm.Request.%s looks like a tool/function field (%q); chat must stay prose-only", typ.Field(i).Name, tag)
		}
	}
}
