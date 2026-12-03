package launch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents/plugin"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/testkit"
)

// A file left in a kind's .obor/<kind>/ dir changes no start: the start's request names no override, and its argv and
// env are the kind's own. A plugin kind's start reads the manifest it starts with: an unchanged command starts on the
// cached manifest (one start call, no describe), the first start after the command changed describes it once, and a
// start after it describes nothing.
func TestLeftoverOverrideFileChangesNoStart(t *testing.T) {
	dir := t.TempDir()
	cmd, describe := filepath.Join(dir, "obor-kind-stub"), filepath.Join(dir, "describe")
	callLog, reqFile := filepath.Join(dir, "calls"), filepath.Join(dir, "request")
	script := "#!/bin/sh\nprintf '%s\\n' \"$1\" >>'" + callLog + "'\ncase \"$1\" in\n" +
		"describe) cat >/dev/null; cat '" + describe + "' ;;\n" +
		"start) cat >'" + reqFile + "'; echo '{\"version\":1,\"args\":[\"--go\"]}' ;;\n" +
		"*) echo \"no call $1\" >&2; exit 2 ;;\nesac\n"
	if err := os.WriteFile(cmd, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// the manifest names the file as an override, a field obor's kind protocol ignores: the leftover still reaches no
	// start.
	const manifest = `{"version":1,"name":"stub","status":"terminal","caps":{},"override_files":["stub_override.json"]}`
	if err := os.WriteFile(describe, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	x := setup(t, testkit.Set("agents.kinds", `{"stub":{"plugin":"`+cmd+`"}}`),
		testkit.AddModels(`{"st":{"kind":"stub","id":""}}`))
	if _, err := plugin.Cache("stub", cmd, filepath.Join(x.p.Root, ".obor", "state")); err != nil { // obor setup agents' cache
		t.Fatal(err)
	}
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cfg.PluginKinds(), "stub") {
		t.Fatal("precondition: the config has kind stub as a plugin kind")
	}
	x.p.Write(".obor/stub/stub_override.json", `{"theme": "dark"}`)

	// start is one build of a worker's start: its error, the start's argv, the calls the command got for it and the
	// start request's overrides (nil: no start call).
	start := func() (args []string, err error, calls string, overrides map[string]any) {
		t.Helper()
		os.Remove(callLog)
		os.Remove(reqFile)
		l := &launch.Launcher{Cfg: cfg, Env: x.p.Env(), Kit: "/kit"}
		b, err := l.Build(launch.Build{Agent: "w", Kind: "stub", Role: "worker", Args: []string{"--base"}})
		logged, _ := os.ReadFile(callLog)
		var req struct {
			Overrides map[string]any `json:"overrides"`
		}
		if raw, rerr := os.ReadFile(reqFile); rerr == nil {
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatalf("start request %q: %v", raw, err)
			}
		}
		return b.Args, err, strings.Join(strings.Fields(string(logged)), " "), req.Overrides
	}

	args, err, calls, over := start()
	if err != nil || calls != "start" || len(over) != 0 || strings.Join(args, " ") != "--go" {
		t.Fatalf("a project with a leftover override file: %v, args %q, calls %q, overrides %v; want one start call, "+
			"the kind's argv and no override", err, args, calls, over)
	}

	// the command changed: the first start describes it once, then starts; the file is no override of the manifest.
	mtime := time.Now().Add(time.Second)
	if err := os.Chtimes(cmd, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	args, err, calls, over = start()
	if err != nil || calls != "describe start" || len(over) != 0 || strings.Join(args, " ") != "--go" {
		t.Errorf("the first start after the command changed: %v, args %q, calls %q, overrides %v; want one describe, "+
			"then the start", err, args, calls, over)
	}
	if args, err, calls, over = start(); err != nil || calls != "start" || len(over) != 0 || strings.Join(args, " ") != "--go" {
		t.Errorf("the start after it: %v, args %q, calls %q, overrides %v; want one start call, no describe", err, args, calls, over)
	}
}

// Claude's start reads none of them either: a Claude worker's argv and its written settings file are the same
// with files left in .obor/claude/ as without, and no MCP state file is written.
func TestLeftoverOverrideFilesChangeNoClaudeStart(t *testing.T) {
	x := setup(t)
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	l := &launch.Launcher{Cfg: cfg, Env: x.p.Env(), Kit: "/kit"}
	build := func() (string, string) {
		t.Helper()
		b, err := l.Build(launch.Build{Agent: "pj-l-01", Kind: "claude", Role: "worker", Args: []string{"--model", "opus"}})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(project.StateDir(x.p.Root), "settings", "pj-l-01.json"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(b.Args, " "), string(raw)
	}
	mask := func(argv string) string { // a fresh start names a new session
		words := strings.Fields(argv)
		for i := 0; i+1 < len(words); i++ {
			if words[i] == "--session-id" {
				words[i+1] = "<sid>"
			}
		}
		return strings.Join(words, " ")
	}
	argv, settings := build()
	if argv == "" || settings == "" {
		t.Fatal("precondition: the worker's start and its settings file are made")
	}
	x.p.Write(".obor/claude/settings_override.json", `{"env":{"LEFTOVER":"1"}}`)
	x.p.Write(".obor/claude/claude_override.json", `{"mcpServers":{"gone":{"command":"x"}}}`)
	argv2, settings2 := build()
	if mask(argv2) != mask(argv) || settings2 != settings {
		t.Errorf("a leftover .obor/claude/ file changed the start: argv %q, settings %s; want %q, %s", argv2, settings2, argv, settings)
	}
	if _, err := os.Stat(filepath.Join(project.StateDir(x.p.Root), "mcp")); err == nil {
		t.Errorf("a leftover claude_override.json made an MCP state file")
	}
}
