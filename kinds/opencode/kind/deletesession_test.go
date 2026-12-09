package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/kinds/opencode/kind"
)

// delete-session runs `opencode --standalone session delete <id>` (a fake opencode on PATH records its argv and env), the request's env over the
// process's own; its reply says the command. An empty id or one that reads as a flag is refused and runs nothing
// (the background service never starts).
func TestDeleteSessionArgv(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "argv")
	script := "#!/bin/sh\necho \"$HOME|$*\" >" + out + "\necho done\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	req := `{"version":1,"env":{"HOME":"/h"},"id":"ses_4f3a2b1c0d9e"}`
	b, err := kind.Handle("delete-session", []byte(req))
	if err != nil {
		t.Fatalf("delete-session: %v", err)
	}
	var r struct {
		Said string `json:"said"`
	}
	if err := json.Unmarshal(b, &r); err != nil || !strings.HasSuffix(r.Said, ": done") {
		t.Errorf("reply %s (%v), want the command's said line", b, err)
	}
	if got, _ := os.ReadFile(out); strings.TrimSpace(string(got)) != "/h|--standalone session delete ses_4f3a2b1c0d9e" {
		t.Errorf("the CLI ran as %q, want HOME /h and argv %q", got, "--standalone session delete ses_4f3a2b1c0d9e")
	}
	os.Remove(out)
	for _, id := range []string{"", "--yes"} {
		if _, err := kind.Handle("delete-session", []byte(`{"version":1,"env":{"HOME":"/h"},"id":"`+id+`"}`)); err == nil {
			t.Errorf("id %q: a delete ran", id)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused id ran the CLI")
	}
}

// The delete request's env snapshot (the manifest's env list, through the plugin kind) carries XDG_STATE_HOME and
// XDG_CACHE_HOME beside HOME: a probe scratch store sets its state and cache dirs beside its data dir, so its
// delete runs against that store, not the user's real state and cache dirs. The fake opencode records what it
// was run with; the process XDG values are empty, so only the snapshot can supply them.
func TestDeleteSessionEnvSnapshot(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "env")
	script := "#!/bin/sh\necho \"$XDG_STATE_HOME|$XDG_CACHE_HOME|$HOME\" >" + out + "\necho done\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	k := opencode(t, t.TempDir())
	deleter, ok := k.(agents.SessionDeleter)
	if !ok {
		t.Fatal("precondition: the kind deletes sessions")
	}
	env := func(v string) string { return "/snap/" + v }
	said, err := deleter.DeleteSession(env, agents.SessionRef{ID: "ses_1"})
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if !strings.HasSuffix(said, ": done") {
		t.Errorf("reply %q, want the fake CLI's done line", said)
	}
	if got, _ := os.ReadFile(out); strings.TrimSpace(string(got)) != "/snap/XDG_STATE_HOME|/snap/XDG_CACHE_HOME|/snap/HOME" {
		t.Errorf("the CLI ran with env %q, want the snapshot's XDG_STATE_HOME, XDG_CACHE_HOME and HOME", got)
	}
}
