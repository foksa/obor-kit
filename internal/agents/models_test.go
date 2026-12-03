package agents_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
)

// cacheValid is the test cache's parser: a line naming a model.
func cacheValid(b []byte) bool { return strings.Contains(string(b), "model/") }

// A cache reads only a file its parser calls a list: no path, no file, or a file naming no model is none. Keep writes a
// whole list (through a temp file, so no partial one is left behind), makes its directory, and replaces an older list.
func TestModelCache(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state", "models")
	c := agents.ModelCache{Path: p, Valid: cacheValid}
	if b, ok := c.Cached(); ok || b != nil {
		t.Fatalf("precondition: a cache with no file: %q, %v; want none", b, ok)
	}
	c.Keep([]byte("model/a\n"))
	b, ok := c.Cached()
	if !ok || string(b) != "model/a\n" {
		t.Fatalf("the kept list = %q, %v; want the bytes written", b, ok)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("the cache file: %v, %v; want 0644", fi, err)
	}
	left, err := os.ReadDir(filepath.Dir(p))
	if err != nil || len(left) != 1 {
		t.Errorf("after a keep the dir holds %v, %v; want the cache alone (no temp file)", left, err)
	}

	c.Keep([]byte("model/b\n"))
	if b, _ := c.Cached(); string(b) != "model/b\n" {
		t.Errorf("a second keep = %q; want it to replace the older list", b)
	}
	if err := os.WriteFile(p, []byte("a notice, no model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, ok := c.Cached(); ok || b != nil {
		t.Errorf("a file naming no model: %q, %v; want none", b, ok)
	}

	if b, ok := (agents.ModelCache{}).Cached(); ok || b != nil {
		t.Errorf("a cache with no path: %q, %v; want none", b, ok)
	}
	(agents.ModelCache{}).Keep([]byte("model/c\n"))
}
