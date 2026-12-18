package plugins_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"obor/internal/plugins"
	"obor/internal/project"
)

func mapEnv(vars map[string]string) project.Env {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

// StartPath reads the PATH obor web recorded in state.json, and falls back to the terminal's when none is recorded.
func TestStartPath(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	env := mapEnv(map[string]string{"OBOR_STATE_HOME": home, "PATH": "/term/bin"})
	if path, recorded, err := plugins.StartPath(env); err != nil || path != "/term/bin" || recorded {
		t.Errorf("no state: StartPath = %q, %v, %v; want the terminal's PATH, not recorded", path, recorded, err)
	}
	if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Path: "/web/bin:/bin"}); err != nil {
		t.Fatal(err)
	}
	if path, recorded, err := plugins.StartPath(env); err != nil || path != "/web/bin:/bin" || !recorded {
		t.Errorf("recorded: StartPath = %q, %v, %v; want the recorded PATH", path, recorded, err)
	}
	path, _ := plugins.StatePath(env)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := plugins.StartPath(env); err == nil || !strings.Contains(err.Error(), "not a JSON object") {
		t.Errorf("a state file that does not load: StartPath error = %v, want not a JSON object", err)
	}
}

// StartRefusal checks run.command[0] and needs.programs on the PATH it is given and names the directories and the
// link to add; with no recorded PATH it uses the terminal's and says so.
func TestStartRefusal(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	bothDir, termDir, recDir := filepath.Join(base, "both"), filepath.Join(base, "term"), filepath.Join(base, "rec")
	root := filepath.Join(base, "plugin")
	for _, d := range []string{bothDir, termDir, recDir, root} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(bothDir, "both-tool"), filepath.Join(termDir, "term-tool"),
		filepath.Join(recDir, "rec-tool")} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sep := string(os.PathListSeparator)
	terminalPath := bothDir + sep + termDir
	recordedPath := bothDir + sep + recDir
	m := func(command string, needs ...string) plugins.Manifest {
		return plugins.Manifest{API: 1, Name: "demo", Version: "1.0.0", Description: "A test plugin",
			Run: plugins.Run{Command: []string{command}}, Needs: plugins.Needs{Programs: needs}}
	}
	for _, c := range []struct {
		name          string
		path          string
		recorded      bool
		manifest      plugins.Manifest
		want          string // "" means may start
		wantAlso      []string
		notWant       []string
		darwinOnlyRow bool
	}{
		{name: "both on the recorded PATH", path: recordedPath, recorded: true, manifest: m("both-tool")},
		{name: "on the terminal's PATH, none recorded", path: terminalPath, recorded: false, manifest: m("term-tool")},
		{name: "on the recorded PATH only", path: recordedPath, recorded: true, manifest: m("rec-tool")},
		{name: "not on the recorded PATH", path: recordedPath, recorded: true, manifest: m("term-tool"),
			want: "term-tool is not on obor web's PATH",
			wantAlso: []string{recDir, bothDir, "obor serve install keeps a job that differs only in PATH",
				"put a link to term-tool"},
			notWant: []string{termDir, "no PATH is recorded", "run obor serve install in a project"}},
		{name: "not on the macOS app PATH", path: "/usr/bin:/bin:/usr/sbin:/sbin", recorded: true,
			manifest: m("missing-tool"), darwinOnlyRow: true,
			want: "missing-tool is not on obor web's PATH",
			wantAlso: []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin",
				"run obor serve install in a project from a terminal whose PATH has missing-tool"},
			notWant: []string{"put a link", "obor serve install keeps"}},
		{name: "not on the terminal's PATH, none recorded", path: terminalPath, recorded: false, manifest: m("rec-tool"),
			want:     "rec-tool is not on this terminal's PATH (no PATH is recorded yet: obor web has not run)",
			wantAlso: []string{termDir, bothDir, "put a link to rec-tool"},
			notWant:  []string{recDir, "obor serve install keeps"}},
		{name: "not on either PATH", path: recordedPath, recorded: true, manifest: m("missing-tool"),
			want: "missing-tool is not on obor web's PATH", wantAlso: []string{recDir, "put a link to missing-tool"}},
		{name: "a needed program missing", path: recordedPath, recorded: true, manifest: m("both-tool", "missing-tool"),
			want: "missing-tool is not on obor web's PATH", wantAlso: []string{recDir}},
		{name: "a command path that is missing", path: recordedPath, recorded: true, manifest: m("./run.sh"),
			want: "its program", wantAlso: []string{"is not there or cannot be run"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if c.darwinOnlyRow && runtime.GOOS != "darwin" {
				t.Skip("macOS app PATH is darwin's")
			}
			got := plugins.StartRefusal(c.path, c.recorded, "demo", root, c.manifest)
			if c.want == "" {
				if got != "" {
					t.Errorf("StartRefusal = %q; want \"\"", got)
				}
				return
			}
			if !strings.Contains(got, c.want) {
				t.Errorf("StartRefusal = %q; want it to contain %q", got, c.want)
			}
			for _, also := range c.wantAlso {
				if !strings.Contains(got, also) {
					t.Errorf("StartRefusal = %q; want it to contain %q", got, also)
				}
			}
			for _, not := range c.notWant {
				if strings.Contains(got, not) {
					t.Errorf("StartRefusal = %q; want it not to contain %q", got, not)
				}
			}
		})
	}
}
