package app

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The core reads the agents' own activity through the AgentActivity port only: no file of package app imports the
// activity adapter (internal/activity). The adapter implements the port structurally, so the compiler would not stop
// the import; this test does (docs/module-map.md).
func TestCoreDoesNotImportActivity(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(".", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		scanned++
		for _, imp := range f.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); p == "obor/internal/activity" {
				t.Errorf("%s imports %s: the core reads activity through AgentActivity (activity.go)", name, p)
			}
		}
	}
	if scanned < 50 {
		t.Fatalf("scanned %d Go files: not the core", scanned)
	}
}
