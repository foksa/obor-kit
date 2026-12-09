package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The teardown helper's per-kind argv and the claude purge path guard (sessions.go): the commands are the
// CLIs' own delete verbs, and purge runs only under the probe's temp root.

func TestSessionDeleteArgv(t *testing.T) {
	for _, c := range []struct {
		kind, id string
		want     []string
	}{
		{"codex", "019c2f00-0000-7000-8000-000000000001", []string{"codex", "delete", "019c2f00-0000-7000-8000-000000000001", "--force"}},
		{"opencode", "ses_123", []string{"opencode", "--standalone", "session", "delete", "ses_123"}},
		{"agy", "conv-1", []string{"agy", "conversations", "clean", "conv-1", "--yes"}},
		{"claude", "s1", nil}, // purged by cwd, not by id
		{"pi", "s1", nil},     // its session file is removed
		{"", "s1", nil},
	} {
		if got := sessionDeleteArgv(c.kind, c.id); !slices.Equal(got, c.want) {
			t.Errorf("sessionDeleteArgv(%q, %q) = %q, want %q", c.kind, c.id, got, c.want)
		}
	}
}

func TestClaudePurgeArgvAndGuard(t *testing.T) {
	const root = "/tmp/obc-claude-1234567890"
	if got, want := claudePurgeArgv(root+"/proj-wt/L-01"), []string{"claude", "purge", root + "/proj-wt/L-01", "-y"}; !slices.Equal(got, want) {
		t.Errorf("claudePurgeArgv = %q, want %q", got, want)
	}
	for _, path := range []string{
		root + "/proj",
		root + "/proj-wt/L-01",
		root + "/w/claude-1",
		root + "/answer/w/claude-2",
	} {
		argv, err := claudePurge(root, path)
		if err != nil {
			t.Errorf("claudePurge(%q) refused: %v", path, err)
		} else if want := []string{"claude", "purge", path, "-y"}; !slices.Equal(argv, want) {
			t.Errorf("claudePurge(%q) = %q, want %q", path, argv, want)
		}
	}
	for _, path := range []string{
		root,                                   // the root itself is not under it
		"/tmp",                                 // its parent
		"/tmp/obc-claude-1234567890-evil/proj", // a sibling sharing the prefix
		"/Users/u/Work/obor-kit",               // a real project's main checkout
		"/Users/u/Work/obor-kit-wt/L-03",       // a real worktree (purge would drop the main entry)
		root + "/../escape",                    // cleaned outside
		root + "/proj/../../escape",            // cleaned outside
		"proj-wt/L-01",                         // relative
		"",                                     // empty
	} {
		argv, err := claudePurge(root, path)
		if err == nil {
			t.Errorf("claudePurge(%q) = %q, want a refusal", path, argv)
		}
		if argv != nil {
			t.Errorf("claudePurge(%q) argv = %q on refusal, want nil", path, argv)
		}
	}
	if !underRoot(root, root+"/proj") || underRoot(root, root) || underRoot(root, root+"-evil/x") {
		t.Error("underRoot misjudges the root, its child, or a prefixed sibling")
	}
}

// stubCLI installs an executable named name in dir that appends its argv (one line) to log.
func stubCLI(t *testing.T, dir, name, log string) {
	t.Helper()
	body := "#!/bin/sh\nprintf '%s\\n' \"" + name + " $*\" >> '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// fakeHome points HOME and the session-store env at empty temp dirs, so discovery finds no real store.
func fakeHome(t *testing.T) (root, home string) {
	t.Helper()
	root, home = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("CODEX_HOME", filepath.Join(home, "no-codex-home"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, "pi-agent"))
	for _, p := range []string{filepath.Join(root, "proj"), filepath.Join(root, "proj-wt", "L-01"),
		filepath.Join(root, "w", "claude-1"), filepath.Join(root, "w", "codex-1")} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, home
}

func TestDeleteProbeSessionsPurgesOnlyClaudeDirs(t *testing.T) {
	root, _ := fakeHome(t)
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "calls.log")
	stubCLI(t, bin, "claude", log)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	if warns := deleteProbeSessions(root); len(warns) != 0 {
		t.Fatalf("warnings = %+v, want none (the stub claude exits 0)", warns)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the stub claude was not run: %v", err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	rroot := resolvePath(root)
	want := []string{
		"claude purge " + filepath.Join(rroot, "proj") + " -y",
		"claude purge " + filepath.Join(rroot, "proj-wt", "L-01") + " -y",
		"claude purge " + filepath.Join(rroot, "w", "claude-1") + " -y",
	}
	if !slices.Equal(got, want) {
		t.Errorf("purge calls:\n got %q\nwant %q", got, want)
	}
}

// The local first-line reads (sessions.go stays untagged, so it cannot import the kinds): a codex
// rollout names a session only for source cli with no parent; a pi header names its cwd.
func TestFirstLineReads(t *testing.T) {
	meta := func(source, parent string) string {
		return fmt.Sprintf(`{"type":"session_meta","payload":{"id":"u1","cwd":"/tmp/x","source":%s,"parent_thread_id":%q}}`, source, parent)
	}
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{meta(`"cli"`, ""), true},
		{meta(`{"subagent":{"other":"guardian"}}`, ""), false},
		{meta(`"cli"`, "p1"), false},
		{`{"type":"event_msg"}`, false},
		{`not json`, false},
	} {
		id, cwd, ok := codexFirstLine(c.line)
		if ok != c.ok || ok && (id != "u1" || cwd != "/tmp/x") || !ok && id != "" {
			t.Errorf("codexFirstLine(%q) = %q, %q, %v; want ok %v", c.line, id, cwd, ok, c.ok)
		}
	}
	if cwd, ok := piFirstLine(`{"type":"session","id":"p1","cwd":"/tmp/y"}`); !ok || cwd != "/tmp/y" {
		t.Errorf("piFirstLine session = %q, %v; want /tmp/y, true", cwd, ok)
	}
	if _, ok := piFirstLine(`{"type":"message","id":"p1","cwd":"/tmp/y"}`); ok {
		t.Error("piFirstLine accepted a non-session line")
	}
}

func piHeader(cwd string) string {
	return fmt.Sprintf(`{"type":"session","version":3,"id":"x","timestamp":"2026-01-01T00:00:00.000Z","cwd":%q}`+"\n", cwd)
}

func TestDeleteProbeSessionsRemovesOnlyItsPiFiles(t *testing.T) {
	root, home := fakeHome(t)
	// No CLI on PATH: every command kind skips silently, pi's file removal is what remains.
	t.Setenv("PATH", t.TempDir())
	sessions := filepath.Join(root, "pi-sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	lane := filepath.Join(root, "proj-wt", "L-01")
	mine := filepath.Join(sessions, "2026-01-01T00-00-00_mine.jsonl")
	other := filepath.Join(sessions, "2026-01-01T00-00-00_other.jsonl")
	for path, cwd := range map[string]string{mine: lane, other: "/Users/u/somewhere-else"} {
		if err := os.WriteFile(path, []byte(piHeader(cwd)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// And in pi's default session dir, for the lane's cwd.
	defDir := filepath.Join(home, "pi-agent", "sessions", "--"+strings.ReplaceAll(resolvePath(lane), "/", "-")+"--")
	if err := os.MkdirAll(defDir, 0o755); err != nil {
		t.Fatal(err)
	}
	def := filepath.Join(defDir, "2026-01-01T00-00-00_def.jsonl")
	if err := os.WriteFile(def, []byte(piHeader(lane)), 0o644); err != nil {
		t.Fatal(err)
	}

	if warns := deleteProbeSessions(root); len(warns) != 0 {
		t.Fatalf("warnings = %+v, want none", warns)
	}
	for _, gone := range []string{mine, def} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s still there (%v), want removed", gone, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another cwd's pi file was removed: %v", err)
	}
}
