package agents_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// fakeCLI is a CLI binary for an EffortsCache: dir/bin/fakecli, a symlink to dir/real/fakecli holding content with
// mtime at, the bin dir alone on PATH; its resolved path returned.
func fakeCLI(t *testing.T, dir, content string, at time.Time) string {
	t.Helper()
	real := filepath.Join(dir, "real", "fakecli")
	link := filepath.Join(dir, "bin", "fakecli")
	for _, d := range []string{filepath.Dir(real), filepath.Dir(link)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(real, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(real, at, at); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); err != nil {
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Dir(link))
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// An efforts cache file older than a day is read again even though the binary's key matches: an update behind a
// launcher script keeps the path, size and mtime. The failed re-read keeps the last list.
func TestEffortsCacheExpiry(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	fakeCLI(t, dir, "#!/bin/sh\n", at)
	var reads int
	list, source := []string{"low"}, "fakecli 1.0 --help"
	var fail error
	read := func(string) ([]string, string, error) {
		reads++
		return list, source, fail
	}
	file := filepath.Join(dir, "state", "fakecli", "efforts")
	c := agents.EffortsCache{File: file, Program: "fakecli", Read: read}
	if got := c.List(); !slices.Equal(got.List, list) || reads != 1 {
		t.Fatalf("precondition: a first look = %+v, %d reads; want the list read once", got, reads)
	}
	if got := c.List(); !slices.Equal(got.List, list) || reads != 1 {
		t.Errorf("a fresh file = %+v, %d reads; want the kept list, no read", got, reads)
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	list, source = []string{"low", "high"}, "fakecli 1.1 --help"
	if got := c.List(); !slices.Equal(got.List, list) || got.Source != source || reads != 2 {
		t.Errorf("a file a day old = %+v, %d reads; want the CLI read again", got, reads)
	}

	// a failed re-read of an old file keeps the last list, with its warning
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	fail = errors.New("no --effort line")
	want := "could not read the efforts fakecli takes (no --effort line): the list cached from fakecli 1.1 --help"
	if got := c.List(); !slices.Equal(got.List, list) || got.Source != source || got.Warning != want || reads != 3 {
		t.Errorf("a failed re-read of an old file = %+v, %d reads; want the kept list and %q", got, reads, want)
	}
}

// (no read), another binary (its size and mtime) reads it again. A read that fails gives the last kept list with a
// warning naming why and the list's source; with none kept, no list and that warning; no binary on PATH fails as a
// read does. A per-process list (its memo) ignores a kept file and reads once per memo, the process's.
func TestEffortsCache(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	bin := fakeCLI(t, dir, "#!/bin/sh\n", at)
	var reads []string
	list, source, fail := []string{"low", "high"}, "fakecli 1.0 --help", error(nil)
	read := func(b string) ([]string, string, error) {
		reads = append(reads, b)
		return list, source, fail
	}
	file := filepath.Join(dir, "state", "fakecli", "efforts")
	c := agents.EffortsCache{File: file, Program: "fakecli", Read: read}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("precondition: no kept list")
	}

	got := c.List()
	if !slices.Equal(got.List, list) || got.Source != source || got.Warning != "" || !slices.Equal(reads, []string{bin}) {
		t.Fatalf("a first look = %+v, reads %q; want the list read from the resolved binary %s", got, reads, bin)
	}
	if got := c.List(); !slices.Equal(got.List, list) || got.Source != source || len(reads) != 1 {
		t.Errorf("the same binary again = %+v, %d reads; want the kept list, no second read", got, len(reads))
	}

	// another binary (a CLI update: other size, other mtime): read again
	fakeCLI(t, dir, "#!/bin/sh\n# 2.0\n", at.Add(time.Hour))
	list, source = []string{"low", "high", "max"}, "fakecli 2.0 --help"
	if got := c.List(); !slices.Equal(got.List, list) || got.Source != source || len(reads) != 2 {
		t.Errorf("after a binary change = %+v, %d reads; want the new binary's list, read again", got, len(reads))
	}
	// the same size, another mtime: read again
	fakeCLI(t, dir, "#!/bin/sh\n# 2.1\n", at.Add(2*time.Hour))
	if c.List(); len(reads) != 3 {
		t.Errorf("an mtime change alone: %d reads, want a third", len(reads))
	}

	// the read fails on a changed binary: the last kept list, with a warning naming why and its source
	fakeCLI(t, dir, "#!/bin/sh\n# 3.0\n", at.Add(3*time.Hour))
	fail = errors.New("no --effort line")
	want := "could not read the efforts fakecli takes (no --effort line): the list cached from fakecli 2.0 --help"
	if got := c.List(); !slices.Equal(got.List, []string{"low", "high", "max"}) || got.Source != "fakecli 2.0 --help" ||
		got.Warning != want {
		t.Errorf("a failed read = %+v; want the kept list and %q", got, want)
	}
	// no binary on PATH: the kept list, the lookup's error the why
	t.Setenv("PATH", t.TempDir())
	if got := c.List(); !slices.Equal(got.List, []string{"low", "high", "max"}) ||
		!strings.HasPrefix(got.Warning, "could not read the efforts fakecli takes (exec: \"fakecli\"") {
		t.Errorf("no binary on PATH = %+v; want the kept list and the lookup's error", got)
	}
	// nothing kept: no list, the warning naming why
	fakeCLI(t, dir, "#!/bin/sh\n# 3.0\n", at.Add(3*time.Hour))
	none := agents.EffortsCache{File: filepath.Join(dir, "other", "efforts"), Program: "fakecli", Read: read}
	if got := none.List(); got.List != nil || got.Warning != "could not read the efforts fakecli takes (no --effort line)" {
		t.Errorf("a failed read, nothing kept = %+v; want no list and the why", got)
	}

	// per process: a kept list of this very binary does not count; one read, then this process's list
	fail, list, source = nil, []string{"medium"}, "fakecli debug models"
	n := len(reads)
	p := agents.EffortsCache{File: file, Program: "fakecli", Process: &agents.EffortsMemo{}, Read: read}
	if got := p.List(); !slices.Equal(got.List, list) || len(reads) != n+1 {
		t.Errorf("per process, first look = %+v, %d reads; want a read despite the kept file", got, len(reads)-n)
	}
	list = []string{"changed"}
	if got := p.List(); !slices.Equal(got.List, []string{"medium"}) || len(reads) != n+1 {
		t.Errorf("per process, second look = %+v, %d reads; want this process's list, no read", got, len(reads)-n)
	}
	p.Process = &agents.EffortsMemo{} // another process: its own memo
	if got := p.List(); !slices.Equal(got.List, []string{"changed"}) || len(reads) != n+2 {
		t.Errorf("another process's memo = %+v, %d reads; want it read again", got, len(reads)-n)
	}
}
