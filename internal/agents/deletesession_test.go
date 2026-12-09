package agents_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
)

// a delete runs only with a session id: empty (a CLI's clean with no id cleans every session), a flag or a path is
// refused.
func TestCheckSessionID(t *testing.T) {
	for _, c := range []struct {
		id string
		ok bool
	}{
		{"0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", true},
		{"ses_4f3a2b1c0d9e8f7a", true},
		{"", false},
		{"--yes", false},
		{"-x", false},
		{"../x", false},
		{"a/b", false},
		{"a..b", false},
		{"a b", false},
	} {
		if err := agents.CheckSessionID(c.id); (err == nil) != c.ok {
			t.Errorf("CheckSessionID(%q) = %v, want ok %v", c.id, err, c.ok)
		}
	}
}

// RemovePaths removes the files and dirs under base and says which; one already gone is no failure; a path outside
// base is never touched.
func TestRemovePaths(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	outside := filepath.Join(t.TempDir(), "keep.jsonl")
	file, dir := filepath.Join(base, "p", "s.jsonl"), filepath.Join(base, "p", "s")
	for _, f := range []string{file, filepath.Join(dir, "tool-results", "r.txt"), outside} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	said, err := agents.RemovePaths(base, "session s", []string{file, dir, filepath.Join(base, "gone"), outside})
	if err != nil || !strings.HasPrefix(said, "removed ") || !strings.Contains(said, "s.jsonl") {
		t.Errorf("RemovePaths = %q, %v; want removed naming s.jsonl", said, err)
	}
	for _, f := range []string{file, dir} {
		if _, err := os.Lstat(f); err == nil {
			t.Errorf("%s still there", f)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("a path outside base was removed: %v", err)
	}
	if said, err := agents.RemovePaths(base, "session s", []string{file}); err != nil || said != "nothing of session s left" {
		t.Errorf("again: %q, %v; want nothing of session s left", said, err)
	}
}

// DeleteByCLI runs the command with the env's values over the process's own: its success is said with the command; a
// failure whose output says the session is not there is a delete that succeeded; any other failure is the error,
// naming the command and the output's last line.
func TestDeleteByCLI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	prog := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ok := prog("ok", `echo "$X_HOME $*" >`+out+`; echo deleted`)
	said, err := agents.DeleteByCLI(map[string]string{"X_HOME": "/h", "EMPTY": ""}, ok, "delete", "s1")
	if err != nil || said != ok+" delete s1: deleted" {
		t.Errorf("success: %q, %v", said, err)
	}
	if b, _ := os.ReadFile(out); strings.TrimSpace(string(b)) != "/h delete s1" {
		t.Errorf("the command saw %q, want its env and argv", b)
	}
	gone := prog("gone", `echo "Error: session s1 not found" >&2; exit 1`)
	if said, err := agents.DeleteByCLI(nil, gone, "delete", "s1"); err != nil || !strings.Contains(said, "already gone") {
		t.Errorf("a session not there: %q, %v; want already gone, no error", said, err)
	}
	fail := prog("fail", `echo "database is locked" >&2; exit 2`)
	if _, err := agents.DeleteByCLI(nil, fail, "delete", "s1"); err == nil ||
		err.Error() != fail+" delete s1: exit 2: database is locked" {
		t.Errorf("a failure: %v, want the command, its exit and its last line", err)
	}
}
