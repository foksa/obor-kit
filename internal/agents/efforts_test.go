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

// runs is how many times the fake CLI that appends a line to ran has run.
func runs(t *testing.T, ran string) int {
	t.Helper()
	b, err := os.ReadFile(ran)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

// A kind's --help read: the values of the reader's own flag, stdout alone unless Stderr is set, cached under HOME so
// the next call runs no CLI; no HOME: no cache, a read every call.
func TestHelpEfforts(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	fakeCLI(t, dir, "#!/bin/sh\necho x >> "+ran+"\necho '  --effort <level>   reasoning effort (low, medium)' >&2\n",
		time.Now())
	home := filepath.Join(dir, "home")
	t.Setenv("HOME", home)
	h := agents.HelpEfforts{File: ".obor/fake/efforts", Program: "fakecli", Flag: "--effort"}
	if got := h.List(); got.List != nil || !strings.Contains(got.Warning, "--help names no --effort list") {
		t.Fatalf("a listing on stderr, read from stdout alone = %+v; want no list and the read's error", got)
	}
	h.Stderr = true
	got := h.List()
	if !slices.Equal(got.List, []string{"low", "medium"}) || got.Source != "fakecli --help" || got.Warning != "" {
		t.Fatalf("a listing on stderr = %+v; want its values, read from fakecli --help", got)
	}
	if n := runs(t, ran); n != 2 {
		t.Fatalf("the two calls ran the CLI %d times; want 2", n)
	}
	if _, err := os.Stat(filepath.Join(home, ".obor", "fake", "efforts")); err != nil {
		t.Errorf("the read left no cache under HOME: %v", err)
	}
	if got := h.List(); !slices.Equal(got.List, []string{"low", "medium"}) || runs(t, ran) != 2 {
		t.Errorf("the same binary again = %+v after %d runs; want the kept list, no read", got, runs(t, ran))
	}

	// another flag: the values of the option it names
	dir = t.TempDir()
	ran = filepath.Join(dir, "ran")
	fakeCLI(t, dir, "#!/bin/sh\necho x >> "+ran+"\necho '  --effort <level>   reasoning effort (low, medium)'\n"+
		"echo '  --thinking <level>   Set thinking level: off, minimal'\n", time.Now())
	t.Setenv("HOME", dir)
	if got := (agents.HelpEfforts{File: ".obor/fake/thinking", Program: "fakecli", Flag: "--thinking"}).List(); !slices.Equal(got.List, []string{"off", "minimal"}) {
		t.Errorf("a --thinking read = %+v; want the flag's values", got)
	}

	// no HOME: no cache, every call reads the CLI
	t.Setenv("HOME", "")
	before := runs(t, ran)
	h = agents.HelpEfforts{File: ".obor/fake/thinking", Program: "fakecli", Flag: "--thinking"}
	for i := 0; i < 2; i++ {
		if got := h.List(); !slices.Equal(got.List, []string{"off", "minimal"}) {
			t.Errorf("call %d with no HOME = %+v; want the flag's values", i+1, got)
		}
	}
	if n := runs(t, ran) - before; n != 2 {
		t.Errorf("two calls with no HOME ran the CLI %d times; want 2 (no cache)", n)
	}
}

// Dir runs the helper CLI there: a kind reads its --help outside the project that must not load into it.
func TestHelpEffortsDir(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	seen := filepath.Join(dir, "dir")
	fakeCLI(t, dir, "#!/bin/sh\necho x >> "+ran+"\npwd -P > "+seen+"\necho '  --effort <level>   reasoning effort (low, medium)'\n"+
		"echo '  --thinking <level>   Set thinking level: off, minimal'\n", time.Now())
	t.Setenv("HOME", t.TempDir())
	work := t.TempDir()
	got := agents.HelpEfforts{File: ".obor/fake/efforts", Program: "fakecli", Flag: "--effort", Dir: work}.List()
	if !slices.Equal(got.List, []string{"low", "medium"}) || got.Warning != "" {
		t.Fatalf("the read = %+v; want the flag's values", got)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != want {
		t.Errorf("the CLI ran in %q; want Dir %q", strings.TrimSpace(string(b)), want)
	}
}
