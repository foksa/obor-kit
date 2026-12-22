package kind_test

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/kinds/claude/kind"
)

// stubHelp is what the test's stub `claude --help` answers: Claude's --effort line, its list on the wrapped line.
const stubHelp = "Usage: claude [options] [command] [prompt]\n" +
	"  --effort <level>                      Effort level for the current session\n" +
	"                                        (low, medium, high, xhigh, max)\n" +
	"  --fallback-model <model>              Enable fallback\n"

// claude is the kind as obor's plugin package runs it (agents.Kind from the protocol's replies), answered in process
// by Handle: the same requests and replies as the binary's, without the exec, and a stub `claude` on PATH whose
// --help answers stubHelp (the efforts call reads it), under a temp HOME its cache goes to.
func claude(t *testing.T) agents.Kind { return claudeWith(t, stubHelp) }

// claudeWith is claude with help as the stub `claude --help` answer.
func claudeWith(t *testing.T, help string) agents.Kind {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte("#!/bin/sh\ncat <<'EOF'\n"+help+"EOF\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	const cmd = "obor-kind-claude"
	plugin.Local[cmd] = kind.Handle
	t.Cleanup(func() { delete(plugin.Local, cmd) })
	k := agents.Plugins.Kind(kind.Name, cmd, t.TempDir())
	if k.Name() != kind.Name || k.Caps().Status != agents.StatusTerminal {
		t.Fatalf("precondition: the kind describes itself: %s %+v", k.Name(), k.Caps())
	}
	return k
}

// noHome is an environment that names no user dir: a start reads none of the user's files.
func noHome(string) string { return "" }

// start is k's argv for in (agents.StartOf, the start's one call); the test fails on an error. A start with no Env
// gets noHome.
func start(t *testing.T, k agents.Kind, in agents.Start) []string {
	t.Helper()
	if in.Env == nil {
		in.Env = noHome
	}
	l, err := agents.StartOf(k, in)
	if err != nil {
		t.Fatalf("start %+v: %v", in, err)
	}
	return l.Args
}

// write writes content to path, its dirs made.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree is a dir holding files (path relative to it → content).
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		write(t, filepath.Join(dir, rel), content)
	}
	return dir
}

// Claude's start argv, fresh, resumed and strict: the settings after the args, obor's --mcp-config right before
// the strict flag (with a kit, unless a config names obor), `--` before a prompt a config flag could take, --resume
// with no prompt.
func TestStart(t *testing.T) {
	k := claude(t)
	ours := kind.MCPConfig("/kit")
	const obor = `{"mcpServers":{"obor":{"command":"/x/bin/obor"}}}`
	cfg := filepath.Join(tree(t, map[string]string{"obor.json": obor}), "obor.json")
	missing := filepath.Join(t.TempDir(), "obor.json")
	for _, c := range []struct {
		name string
		in   agents.Start
		want []string
	}{
		{"fresh, prompt", agents.Start{Kit: "/kit", Args: []string{"--model", "opus"}, Prompt: "go"},
			[]string{"--model", "opus", "go"}},
		{"fresh, settings, prompt", agents.Start{Kit: "/kit", Args: []string{"--model", "opus"},
			Settings: map[string]any{"autoMemoryEnabled": false, "x": "<&>"}, Prompt: "go"},
			[]string{"--model", "opus", "--settings", `{"autoMemoryEnabled":false,"x":"<&>"}`, "go"}},
		{"resume: --resume last, the prompt dropped", agents.Start{Kit: "/kit", Args: []string{"--model", "opus"},
			Settings: map[string]any{"a": 1}, Resume: "sid-1", Prompt: "go"},
			[]string{"--model", "opus", "--settings", `{"a":1}`, "--resume", "sid-1"}},
		// a fresh start runs as the session obor named, and a resume names no new one.
		{"fresh, the session obor named: --session-id before the prompt", agents.Start{Kit: "/kit",
			Args: []string{"--model", "opus"}, Session: "2f1c9a56-6e2b-4d7f-9a7e-3c0b8a1d5e42", Prompt: "go"},
			[]string{"--model", "opus", "--session-id", "2f1c9a56-6e2b-4d7f-9a7e-3c0b8a1d5e42", "go"}},
		{"resume: its id, never --session-id", agents.Start{Kit: "/kit", Args: []string{"--model", "opus"},
			Session: "2f1c9a56-6e2b-4d7f-9a7e-3c0b8a1d5e42", Resume: "sid-1"},
			[]string{"--model", "opus", "--resume", "sid-1"}},
		// a start names its session (Remote Control's list): a fresh start and a resume alike, unless the args
		// name it themselves.
		{"fresh, named: --name before the prompt", agents.Start{Kit: "/kit", Name: "obor-kit ob-lead",
			Args: []string{"--model", "opus"}, Prompt: "go"},
			[]string{"--model", "opus", "--name", "obor-kit ob-lead", "go"}},
		{"resume, named: --name after --resume", agents.Start{Kit: "/kit", Name: "obor-kit ob-lead",
			Args: []string{"--model", "opus"}, Resume: "sid-1"},
			[]string{"--model", "opus", "--resume", "sid-1", "--name", "obor-kit ob-lead"}},
		{"the args name --name: theirs kept, no second", agents.Start{Kit: "/kit", Name: "obor-kit ob-lead",
			Args: []string{"--name", "mine"}, Prompt: "go"},
			[]string{"--name", "mine", "go"}},
		{"the args name -n: theirs kept, no second", agents.Start{Kit: "/kit", Name: "obor-kit ob-lead",
			Args: []string{"-n", "mine"}, Prompt: "go"},
			[]string{"-n", "mine", "go"}},
		{"named strict: --name after the flag, the prompt after --", agents.Start{Kit: "/kit", Name: "obor-kit ob-lead",
			Args: []string{"--strict-mcp-config"}, Prompt: "go"},
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--name", "obor-kit ob-lead", "--", "go"}},
		{"strict: obor's config before the flag, -- before the prompt",
			agents.Start{Kit: "/kit", Args: []string{"--strict-mcp-config"}, Prompt: "go"},
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--", "go"}},
		{"strict, resumed: obor's config, no --", agents.Start{Kit: "/kit", Args: []string{"--strict-mcp-config"}, Resume: "s"},
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--resume", "s"}},
		{"strict, no kit: nothing added", agents.Start{Args: []string{"--strict-mcp-config"}, Prompt: "go"},
			[]string{"--strict-mcp-config", "go"}},
		{"strict, a file naming obor: nothing added",
			agents.Start{Kit: "/kit", Args: []string{"--strict-mcp-config", "--mcp-config", cfg}, Prompt: "go"},
			[]string{"--strict-mcp-config", "--mcp-config", cfg, "--", "go"}},
		{"strict, a file that is not there: obor's added",
			agents.Start{Kit: "/kit", Args: []string{"--strict-mcp-config", "--mcp-config", missing}},
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--mcp-config", missing}},
		{"no args, no prompt", agents.Start{Kit: "/kit"}, []string{}},
		{"a lane's start: the flag and obor's config, then the settings, -- before the prompt",
			agents.Start{Kit: "/kit", Args: []string{"--permission-mode", "auto", "--model", "opus"},
				Settings: map[string]any{"autoMemoryEnabled": false}, StrictMCP: true, Prompt: "go"},
			[]string{"--permission-mode", "auto", "--model", "opus", "--mcp-config", ours, "--strict-mcp-config",
				"--settings", `{"autoMemoryEnabled":false}`, "--", "go"}},
		{"a lane's start, the args name the flag: once", agents.Start{Kit: "/kit", Args: []string{"--strict-mcp-config"}, StrictMCP: true},
			[]string{"--mcp-config", ours, "--strict-mcp-config"}},
		{"a lane's start, the args name it with =: obor's config, the flag once",
			agents.Start{Kit: "/kit", Args: []string{"--strict-mcp-config=true"}, StrictMCP: true},
			[]string{"--mcp-config", ours, "--strict-mcp-config=true"}},
		{"a lane's start, an explicit obor entry in the args: the flag once, no second config", agents.Start{Kit: "/kit", StrictMCP: true,
			Args: []string{"--mcp-config", obor}},
			[]string{"--mcp-config", obor, "--strict-mcp-config"}},
		{"a lane's start, no kit: the flag alone", agents.Start{StrictMCP: true, Args: []string{"--model", "opus"}, Prompt: "go"},
			[]string{"--model", "opus", "--strict-mcp-config", "go"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			args := slices.Clone(c.in.Args)
			if got := start(t, k, c.in); !slices.Equal(got, c.want) {
				t.Errorf("start =\n %q\nwant\n %q", got, c.want)
			}
			if !slices.Equal(args, c.in.Args) {
				t.Errorf("start changed its args: %q", c.in.Args)
			}
		})
	}
	if !strings.Contains(ours, `"command":"/kit/bin/obor"`) || !strings.Contains(ours, `"OBOR_NO_SELF_HOST":"1"`) {
		t.Errorf("MCPConfig names the kit's bin/obor with the pin: %s", ours)
	}
}

// machine is a user's home and a project's lane for a start that trims the user's settings, with the state files the
// start wrote, by name.
type machine struct {
	home, lane string
	state      map[string]string
}

// newMachine is a machine whose home and lane hold files (path relative to each → content).
func newMachine(t *testing.T, home, lane map[string]string) *machine {
	t.Helper()
	return &machine{home: tree(t, home), lane: tree(t, lane)}
}

// stateFile is the path a worker's settings file is named by in its argv.
const stateFile = "/state/settings/pj-l-01.json"

// in is a worker's start (trimmed, obor's two settings) of agent pj-l-01 in the lane of the project /main, the user's
// home m.home (or env's own variables).
func (m *machine) in(env map[string]string) agents.Start {
	if env == nil {
		env = map[string]string{"HOME": m.home}
	}
	m.state = map[string]string{}
	return agents.Start{Args: []string{"--model", "opus"}, Agent: "pj-l-01", TrimUser: true,
		Dir: m.lane, Root: "/main", Env: func(k string) string { return env[k] },
		WriteState: func(name string, data []byte) (string, error) {
			m.state[name] = string(data)
			return "/state/" + name, nil
		}} // no settings: the kind sets a non-lead agent's own
}

// written is the state file name the start wrote, as one line of JSON with sorted keys.
func (m *machine) written(t *testing.T, name string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(m.state[name]), &v); err != nil {
		t.Fatalf("the state file %s %q (of %v): %v", name, m.state[name], m.state, err)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// start is the whole start (agents.StartOf) of a worker's start: its argv and the settings file it wrote, the one
// state file.
func (m *machine) start(t *testing.T, k agents.Kind, env map[string]string) (argv []string, file string) {
	t.Helper()
	l, err := agents.StartOf(k, m.in(env))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.state) != 1 {
		t.Fatalf("state files %v, want %s alone", m.state, kind.StateSettings("pj-l-01"))
	}
	return l.Args, m.written(t, kind.StateSettings("pj-l-01"))
}

// hooks is a settings file's hooks member: one SessionStart group with a command hook per command.
func hooks(commands ...string) string {
	list := make([]string, len(commands))
	for i, c := range commands {
		list[i] = `{"command":"` + c + `","type":"command"}`
	}
	return `"hooks":{"SessionStart":[{"hooks":[` + strings.Join(list, ",") + `]}]}`
}

// A start that trims the user's settings (every agent but a lead) loads the project's settings and one settings
// file obor writes, never the user's source: the file is the user's settings.json with the user's plugins off (the
// project's and obor's own left alone), without what the project's settings set, and the kind's own keys for a
// non-lead agent (Remote Control, push notifications and auto memory off; obor sends no settings).
func TestStartSettingsFile(t *testing.T) {
	k := claude(t)
	const obor = `"agentPushNotifEnabled":false,"autoMemoryEnabled":false,`
	const remote = `,"remoteControlAtStartup":false`
	const plain = `{"agentPushNotifEnabled":false,"autoMemoryEnabled":false` + remote + `}`
	const herdr, x = "~/.config/herdr/herdr-agent-state.sh", "/bin/x.sh"
	const line = `"statusLine":{"command":"line.sh","type":"command"}`
	const userSettings = ".claude/settings.json"
	user := `{"env":{"A":"1","B":"2"},` + line + `,` + hooks(herdr, x) + `,"enabledPlugins":{"a@m":true,"b@m":true}}`
	cfgDir := tree(t, map[string]string{"settings.json": `{"env":{"A":"1"}}`})
	for _, c := range []struct {
		name       string
		home, lane map[string]string
		env        map[string]string
		want       string // the settings file
	}{
		{"the project enables b: env, statusLine and both hooks kept, a off",
			map[string]string{userSettings: user}, map[string]string{kind.SettingsFile: `{"enabledPlugins":{"b@m":true}}`}, nil,
			`{` + obor + `"enabledPlugins":{"a@m":false},"env":{"A":"1","B":"2"},` + hooks(herdr, x) + remote + `,` + line + `}`},
		{"the project sets one env variable: not in the file, the other variable stays",
			map[string]string{userSettings: `{"env":{"A":"1","B":"2"}}`}, map[string]string{kind.SettingsFile: `{"env":{"A":"9"}}`}, nil,
			`{` + obor + `"env":{"B":"2"}` + remote + `}`},
		{"the project's local settings set a key of obor's: obor's is left to them",
			nil, map[string]string{kind.LocalSettingsFile: `{"autoMemoryEnabled":true,"model":"opus"}`}, nil,
			`{"agentPushNotifEnabled":false,"remoteControlAtStartup":false}`},
		{"the user's agentPushNotifEnabled true: a non-lead's is false",
			map[string]string{userSettings: `{"agentPushNotifEnabled":true}`}, nil, nil,
			plain},
		{"the project sets agentPushNotifEnabled: left to the project",
			map[string]string{userSettings: `{"agentPushNotifEnabled":true}`},
			map[string]string{kind.SettingsFile: `{"agentPushNotifEnabled":true}`}, nil,
			`{"autoMemoryEnabled":false,"remoteControlAtStartup":false}`},
		{"the project sets hooks and permission lists too: the user's lists stay (Claude adds them up), its scalar goes",
			map[string]string{userSettings: `{` + hooks(herdr) + `,"permissions":{"allow":["Bash(ls)"],"defaultMode":"auto"}}`},
			map[string]string{kind.SettingsFile: `{` + hooks("proj.sh") + `,"permissions":{"allow":["Bash(go)"],"defaultMode":"plan"}}`}, nil,
			`{` + obor + hooks(herdr) + `,"permissions":{"allow":["Bash(ls)"]}` + remote + `}`},
		{"a user settings file that does not parse: as none",
			map[string]string{userSettings: `{"enabledPlugins":`}, nil, nil, plain},
		{"no home in the environment: nothing of the user's is read",
			map[string]string{userSettings: `{"env":{"A":"1"}}`}, nil, map[string]string{},
			plain},
		{"the user's settings under $CLAUDE_CONFIG_DIR",
			map[string]string{userSettings: `{"env":{"B":"2"}}`}, nil,
			map[string]string{"HOME": "home", "CLAUDE_CONFIG_DIR": cfgDir}, `{` + obor + `"env":{"A":"1"}` + remote + `}`},
		{"obor's own plugin stays on, a plugin the user has off stays off",
			map[string]string{userSettings: `{"enabledPlugins":{"obor@obor-kit":true,"x@dev":true,"off@m":false}}`}, nil, nil,
			`{` + obor + `"enabledPlugins":{"obor@obor-kit":true,"off@m":false,"x@dev":false}` + remote + `}`},
		{"a number of the user's is written as it stands",
			map[string]string{userSettings: `{"big":12345678901234567890,"cleanupPeriodDays":30}`}, nil, nil,
			`{` + obor + `"big":12345678901234567890,"cleanupPeriodDays":30` + remote + `}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMachine(t, c.home, c.lane)
			argv, file := m.start(t, k, c.env)
			if want := []string{"--model", "opus", "--setting-sources", "project,local", "--settings", stateFile}; !slices.Equal(argv, want) {
				t.Errorf("argv %q, want %q", argv, want)
			}
			if c.name == "a number of the user's is written as it stands" { // not through a float64
				if !strings.Contains(m.state[kind.StateSettings("pj-l-01")], `"big": 12345678901234567890`) {
					t.Errorf("the file %s lacks the number as written", m.state[kind.StateSettings("pj-l-01")])
				}
				return
			}
			if file != c.want {
				t.Errorf("settings file\n %s\nwant\n %s", file, c.want)
			}
		})
	}

	// A lead's start is not trimmed: the user's settings load as they are, so the user's agentPushNotifEnabled true
	// is kept (no --setting-sources, no --settings, no state file).
	lm := newMachine(t, map[string]string{userSettings: `{"agentPushNotifEnabled":true}`}, nil)
	if b, err := os.ReadFile(filepath.Join(lm.home, userSettings)); err != nil || !strings.Contains(string(b), `"agentPushNotifEnabled":true`) {
		t.Fatalf("precondition: the user's settings %q: %v", b, err)
	}
	in := lm.in(nil)
	in.TrimUser = false
	in.Agent = "pj-lead"
	l, err := agents.StartOf(k, in)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := l.Args, []string{"--model", "opus"}; !slices.Equal(got, want) {
		t.Errorf("a lead's start = %q, want %q (no settings override)", got, want)
	}
	if len(lm.state) != 0 {
		t.Errorf("a lead's start wrote state files %v, want none", lm.state)
	}
}

// A start that runs no subagents (no_subagents: a worker, the owner's drive agent, the integrator) denies Claude's
// subagent tools in its settings file; a reviewer's file has none. The deny goes after every merge, so the project's
// deny list and the args' cannot leave a subagent tool on.
func TestStartNoSubagents(t *testing.T) {
	k := claude(t)
	for _, c := range []struct {
		name   string
		noSubs bool
		lane   map[string]string
		args   []string
		want   string // the settings file
	}{
		{"a worker's start denies the subagent tools", true, nil, nil,
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"permissions":{"deny":["Agent","Workflow"]},"remoteControlAtStartup":false}`},
		{"a reviewer's start keeps them", false, nil, nil,
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"remoteControlAtStartup":false}`},
		{"the project's own deny list is the project's, loaded beside the file", true,
			map[string]string{kind.SettingsFile: `{"permissions":{"deny":["Bash(rm)"]}}`}, nil,
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"permissions":{"deny":["Agent","Workflow"]},"remoteControlAtStartup":false}`},
		{"the args' deny list stays, the tools join it", true, nil,
			[]string{"--model", "opus", "--settings", `{"permissions":{"deny":["Bash(rm)"]}}`},
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"permissions":{"deny":["Bash(rm)","Agent","Workflow"]},"remoteControlAtStartup":false}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMachine(t, nil, c.lane)
			in := m.in(nil)
			in.NoSubagents = c.noSubs
			if c.args != nil {
				in.Args = c.args
			}
			if _, err := agents.StartOf(k, in); err != nil {
				t.Fatal(err)
			}
			if len(m.state) != 1 {
				t.Fatalf("state files %v, want the settings file alone", m.state)
			}
			if file := m.written(t, kind.StateSettings("pj-l-01")); file != c.want {
				t.Errorf("settings file\n %s\nwant\n %s", file, c.want)
			}
		})
	}
}

// A --settings in the type's or role's args is merged into the one settings the start carries, its keys winning per
// key over obor's file and the project's settings; the start names one --settings (Claude reads only the last flag).
func TestStartArgsSettings(t *testing.T) {
	k := claude(t)
	const obor = `"remoteControlAtStartup":false`
	file := filepath.Join(tree(t, map[string]string{"mine.json": `{"env":{"B":"2"},"autoMemoryEnabled":true}`}), "mine.json")
	for _, c := range []struct {
		name string
		lane map[string]string // the project's settings
		args []string          // in's args, after --model opus
		want string            // the settings file
	}{
		{"inline JSON: obor's file gains its keys, the args' key wins", nil,
			[]string{"--settings", `{"autoMemoryEnabled":true,"x":"1"}`},
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":true,` + obor + `,"x":"1"}`},
		{"a file value, with =: merged the same way", nil,
			[]string{"--settings=" + file},
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":true,"env":{"B":"2"},` + obor + `}`},
		{"a relative file value: read under the start dir, the agent's cwd", map[string]string{"role.json": `{"env":{"C":"3"}}`},
			[]string{"--settings", "role.json"},
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"env":{"C":"3"},` + obor + `}`},
		{"two flags: laid over each other, the last wins a key", nil,
			[]string{"--settings", `{"model":"a","x":1}`, "--settings", `{"model":"b"}`},
			`{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"model":"b",` + obor + `,"x":1}`},
		{"the project sets the key too: the args win", map[string]string{kind.SettingsFile: `{"model":"haiku","autoMemoryEnabled":true}`},
			[]string{"--settings", `{"model":"opus"}`},
			`{"agentPushNotifEnabled":false,"model":"opus",` + obor + `}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMachine(t, nil, c.lane)
			in := m.in(nil)
			in.Args = append([]string{"--model", "opus"}, c.args...)
			l, err := agents.StartOf(k, in)
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{"--model", "opus", "--setting-sources", "project,local", "--settings", stateFile}; !slices.Equal(l.Args, want) {
				t.Errorf("argv %q, want %q", l.Args, want)
			}
			if len(m.state) != 1 {
				t.Fatalf("state files %v, want the settings file alone", m.state)
			}
			if got := m.written(t, kind.StateSettings("pj-l-01")); got != c.want {
				t.Errorf("settings file\n %s\nwant\n %s", got, c.want)
			}
		})
	}

	// A lead's start (not trimmed) carries the args' settings and the request's merged into one flag, the args' key
	// winning.
	lead := agents.Start{Args: []string{"--model", "opus", "--settings", `{"autoMemoryEnabled":true,"model":"opus"}`},
		Settings: map[string]any{"autoMemoryEnabled": false, "x": 1}, Prompt: "go", Env: noHome}
	if got, want := start(t, k, lead), []string{"--model", "opus", "--settings",
		`{"autoMemoryEnabled":true,"model":"opus","x":1}`, "go"}; !slices.Equal(got, want) {
		t.Errorf("a lead's start =\n %q\nwant\n %q", got, want)
	}

	// A value that names no file, or no value at all, refuses the start: obor cannot merge what it cannot read.
	for _, args := range [][]string{{"--settings", "/no/such/settings.json"}, {"--settings"}, {"--settings", "{"}} {
		if _, err := agents.StartOf(k, agents.Start{Args: args, Env: noHome}); err == nil ||
			!strings.Contains(err.Error(), "the args' --settings") {
			t.Errorf("args %q: err %v, want the start refused, naming the args' --settings", args, err)
		}
	}
}

// A start is refused when the args' merged settings (a --settings file included) name disableAllHooks true: obor's
// guard rides on the hooks. A custom role's args reach the start as args, so they are refused the same way.
func TestStartRefusesDisableAllHooks(t *testing.T) {
	k := claude(t)
	file := filepath.Join(tree(t, map[string]string{"off.json": `{"disableAllHooks":true}`}), "off.json")
	in := agents.Start{Args: []string{"--model", "opus"}, RoleArgs: []string{"--settings", file}, Env: noHome}
	if _, err := agents.StartOf(k, in); err == nil || !strings.Contains(err.Error(), "disableAllHooks") {
		t.Errorf("start = %v, want it refused, naming disableAllHooks", err)
	}
}

// A lane's start (StrictMCP) is strict on the inline config of the project's approved .mcp.json servers and obor's:
// the user's own servers never reach it, and no state file of servers is written.
func TestStartMCPLane(t *testing.T) {
	k := claude(t)
	user := `{"mcpServers":{"blender":{"command":"b"},"x":{"command":"x"}},` +
		`"projects":{"/main":{"mcpServers":{"local":{"command":"l"}}}}}`
	m := newMachine(t, map[string]string{".claude.json": user},
		map[string]string{kind.MCPFile: `{"mcpServers":{"proj":{"command":"p"},"unapproved":{"command":"u"}}}`,
			kind.SettingsFile: `{"enabledMcpjsonServers":["proj"]}`})
	var ours map[string]map[string]any
	if err := json.Unmarshal([]byte(kind.MCPConfig("/kit")), &ours); err != nil {
		t.Fatal(err)
	}
	in := m.in(nil)
	in.Kit, in.Prompt, in.StrictMCP = "/kit", "go", true
	l, err := agents.StartOf(k, in)
	if err != nil {
		t.Fatal(err)
	}
	inline, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"obor": ours["mcpServers"]["obor"], "proj": map[string]any{"command": "p"}}})
	if want := []string{"--model", "opus", "--mcp-config", string(inline), "--strict-mcp-config", "--setting-sources",
		"project,local", "--settings", stateFile, "--", "go"}; !slices.Equal(l.Args, want) {
		t.Errorf("argv\n %q\nwant\n %q", l.Args, want)
	}
	if len(m.state) != 1 {
		t.Errorf("state files %v, want the settings file alone", m.state)
	}
}

// A lead's start (not trimmed) on the same machine and project: the args alone, no --setting-sources, no --settings
// and no state file.
func TestStartLeadKeepsTheUserSettings(t *testing.T) {
	k := claude(t)
	m := newMachine(t, map[string]string{".claude/settings.json": `{"enabledPlugins":{"a@m":true},` + hooks("/bin/x.sh") + `}`,
		".claude.json": `{"mcpServers":{"blender":{"command":"b"}}}`}, nil)
	l, err := agents.StartOf(k, m.in(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.state) != 1 || !slices.Contains(l.Args, "--setting-sources") {
		t.Fatalf("precondition: a worker's start writes its settings file: %q, %v", l.Args, m.state)
	}
	lead := m.in(nil)
	lead.Agent, lead.TrimUser, lead.Settings, lead.Kit, lead.Prompt = "pj-lead", false, nil, "/kit", "go"
	if l, err = agents.StartOf(k, lead); err != nil {
		t.Fatal(err)
	}
	if want := []string{"--model", "opus", "go"}; !slices.Equal(l.Args, want) || len(m.state) != 0 {
		t.Errorf("a lead's start = %q with state files %v, want %q and none", l.Args, m.state, want)
	}
}

// The whole start of a lane's agent: the file's two flags after the effort and the strict flag with obor's
// --mcp-config, before the session and the prompt; --setting-sources as the type's args name it, when they do. A start that
// cannot write its file is refused with the file's name: no agent, or the write failing.
func TestStartTrimmedWhole(t *testing.T) {
	k := claude(t)
	in := agents.Start{Args: []string{"--model", "opus"}, Agent: "pj-l-01", TrimUser: true, Kit: "/kit",
		StrictMCP: true, Effort: "high", Prompt: "go", Session: "s-1", Env: noHome,
		WriteState: func(name string, _ []byte) (string, error) { return "/state/" + name, nil }}
	want := []string{"--model", "opus", "--effort", "high", "--mcp-config", kind.MCPConfig("/kit"), "--strict-mcp-config",
		"--setting-sources", "project,local", "--settings", stateFile, "--session-id", "s-1", "--", "go"}
	if got := start(t, k, in); !slices.Equal(got, want) {
		t.Errorf("start =\n %q\nwant\n %q", got, want)
	}

	own := in
	own.Args = []string{"--setting-sources=user,project,local"}
	own.Kit, own.StrictMCP, own.Effort, own.Session = "", false, "", ""
	if got, want := start(t, k, own), []string{"--setting-sources=user,project,local", "--settings", stateFile, "go"}; !slices.Equal(got, want) {
		t.Errorf("the args name --setting-sources: %q, want %q", got, want)
	}

	failing := in
	failing.WriteState = func(string, []byte) (string, error) { return "", errors.New("disk full") }
	if _, err := agents.StartOf(k, failing); err == nil || !strings.Contains(err.Error(), "settings/pj-l-01.json") ||
		!strings.Contains(err.Error(), "disk full") {
		t.Errorf("a failing write: err %v, want the start refused, naming settings/pj-l-01.json and the cause", err)
	}
	noAgent := in
	noAgent.Agent = ""
	if _, err := agents.StartOf(k, noAgent); err == nil || !strings.Contains(err.Error(), "names no agent") {
		t.Errorf("no agent: err %v, want the start refused", err)
	}
}

// Start with an effort sets --effort <effort> once, in place of the args' own (either spelling); without one the
// args are as given.
func TestStartEffort(t *testing.T) {
	k := claude(t)
	got := start(t, k, agents.Start{Args: []string{"--model", "opus", "--effort", "medium", "--permission-mode", "auto"}, Effort: "high"})
	if want := []string{"--model", "opus", "--permission-mode", "auto", "--effort", "high"}; !slices.Equal(got, want) {
		t.Errorf("start with effort = %q, want %q", got, want)
	}
	if got := start(t, k, agents.Start{Args: []string{"--effort=low", "--model", "opus"}, Effort: "max"}); !slices.Equal(got,
		[]string{"--model", "opus", "--effort", "max"}) {
		t.Errorf("--effort=low replaced: %q", got)
	}
	if got := start(t, k, agents.Start{Args: []string{"--model", "opus", "--effort", "medium"}}); !slices.Equal(got,
		[]string{"--model", "opus", "--effort", "medium"}) {
		t.Errorf("no effort: args as given: %q", got)
	}
}

// The efforts come from `claude --help`: the manifest names none, the call reads the stub's line, an effort in it
// passes and one outside it is refused naming the list and where it was read.
func TestEfforts(t *testing.T) {
	k := claude(t)
	if got := k.Efforts(); got != nil {
		t.Errorf("Efforts = %q, want none in the manifest (the CLI states them)", got)
	}
	want := []string{"low", "medium", "high", "xhigh", "max"}
	if got, _ := agents.EffortsOf(k, "", nil); !slices.Equal(got, want) {
		t.Errorf("EffortsOf = %q, want the --help line's %q", got, want)
	}
	if err := agents.CheckEffortOf(k, "", nil, "high"); err != nil {
		t.Errorf("an effort the --help line lists: %v", err)
	}
	got := `effort "minimal" is not one of the efforts claude --help lists (low, medium, high, xhigh, max)`
	if err := agents.CheckEffortOf(k, "", nil, "minimal"); err == nil || err.Error() != got {
		t.Errorf("an effort the --help line lacks: %v, want %q", err, got)
	}
}

// An unreadable `claude --help` (no --effort line) is no list: its warning names why, and the effort goes to the CLI
// unchecked, never a refusal.
func TestEffortsUnreadable(t *testing.T) {
	k := claudeWith(t, "Usage: claude [options] [command] [prompt]\n  --fallback-model <model>  Enable fallback\n")
	lister, ok := k.(agents.EffortLister)
	if !ok {
		t.Fatalf("precondition: the kind answers efforts")
	}
	list, ok := lister.EffortList("", nil)
	if !ok || len(list.List) != 0 ||
		!strings.Contains(list.Warning, "could not read the efforts claude takes (--help names no --effort list)") {
		t.Fatalf("efforts = %+v, ok = %v; want a warning naming the unreadable --help and no list", list, ok)
	}
	old := agents.Log
	agents.Log = io.Discard
	err := agents.CheckEffortOf(k, "", nil, "turbo")
	agents.Log = old
	if err != nil {
		t.Errorf("an unreadable --help refused turbo: %v, want it passed unchecked", err)
	}
	if got, _ := agents.EffortsOf(k, "", nil); got != nil {
		t.Errorf("EffortsOf with no readable list = %q, want none", got)
	}
}

// the start dir's committed .claude/settings.json outranks obor's policy flags for --settings: a settings key the
// file sets leaves --settings (no --settings when it sets both); a file that does not parse, or one setting none of
// the keys, starts as without it.
func TestStartProjectSettings(t *testing.T) {
	k := claude(t)
	ours := kind.MCPConfig("/kit")
	both := map[string]any{"agentPushNotifEnabled": false, "remoteControlAtStartup": false, "autoMemoryEnabled": false}
	const bothJSON = `{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"remoteControlAtStartup":false}`
	strict := []string{"--mcp-config", ours, "--strict-mcp-config", "--settings", bothJSON, "--", "go"}
	for _, c := range []struct {
		name, file string // file "": absent
		want       []string
	}{
		{"absent: strict, all three settings", "", strict},
		{"sets no key of obor's", `{"model":"opus","permissions":{"allow":["Bash(ls)"]}}`, strict},
		{"does not parse: as absent", `{"enabledMcpjsonServers":["x"],`, strict},
		{"sets autoMemoryEnabled: only the other two", `{"autoMemoryEnabled":true}`,
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--settings", `{"agentPushNotifEnabled":false,"remoteControlAtStartup":false}`, "--", "go"}},
		{"sets remoteControlAtStartup: only the other two", `{"remoteControlAtStartup":true}`,
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--settings", `{"agentPushNotifEnabled":false,"autoMemoryEnabled":false}`, "--", "go"}},
		{"sets agentPushNotifEnabled: only the other two", `{"agentPushNotifEnabled":true}`,
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--settings", `{"autoMemoryEnabled":false,"remoteControlAtStartup":false}`, "--", "go"}},
		{"sets all three: no --settings", `{"agentPushNotifEnabled":true,"remoteControlAtStartup":true,"autoMemoryEnabled":true}`,
			[]string{"--mcp-config", ours, "--strict-mcp-config", "--", "go"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{}
			if c.file != "" {
				files[kind.SettingsFile] = c.file
			}
			got := start(t, k, agents.Start{Kit: "/kit", Settings: both, StrictMCP: true, Prompt: "go", Dir: tree(t, files)})
			if !slices.Equal(got, c.want) {
				t.Errorf("start =\n %q\nwant\n %q", got, c.want)
			}
		})
	}
	// No start dir: no file is read, the flags as without one.
	if got := start(t, k, agents.Start{Kit: "/kit", Settings: both, StrictMCP: true, Prompt: "go"}); !slices.Equal(got, strict) {
		t.Errorf("no dir: %q", got)
	}
}

// A lane's strict start names the start dir's .mcp.json servers the project's settings approve, beside obor's: the
// ones enabledMcpjsonServers lists, all of them with enableAllProjectMcpServers true, except a name
// disabledMcpjsonServers rejects (which beats both approvals); an unapproved server stays out, and the user's own
// servers are never read. Without an approval or a .mcp.json the start is strict with obor's server alone, and a
// lead's start reads none of it.
func TestStartLaneProjectMCP(t *testing.T) {
	k := claude(t)
	const proj = `{"mcpServers":{"blender":{"command":"/opt/blender"},"other":{"command":"/bin/other"}}}`
	const wantDef = `"blender":{"command":"/opt/blender"}`
	settingsFile, mcpFile := kind.SettingsFile, kind.MCPFile
	// servers is argv's --mcp-config value as its server names, sorted.
	servers := func(t *testing.T, argv []string) []string {
		t.Helper()
		for i, a := range argv {
			if a != "--mcp-config" || i+1 >= len(argv) {
				continue
			}
			var doc struct {
				Servers map[string]json.RawMessage `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(argv[i+1]), &doc); err != nil {
				t.Fatalf("the --mcp-config value %q does not parse: %v", argv[i+1], err)
			}
			return slices.Sorted(maps.Keys(doc.Servers))
		}
		t.Fatalf("no --mcp-config in %q", argv)
		return nil
	}
	home := tree(t, map[string]string{".claude.json": `{"mcpServers":{"mine":{"command":"/bin/mine"}}}`})
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"approved by name", map[string]string{settingsFile: `{"enabledMcpjsonServers":["blender"]}`, mcpFile: proj},
			[]string{"blender", "obor"}},
		{"enableAllProjectMcpServers: every server of the file",
			map[string]string{settingsFile: `{"enableAllProjectMcpServers":true}`, mcpFile: proj},
			[]string{"blender", "obor", "other"}},
		{"an unapproved server stays out", map[string]string{settingsFile: `{"enabledMcpjsonServers":["other"]}`, mcpFile: proj},
			[]string{"obor", "other"}},
		{"a disabled server stays out with enableAllProjectMcpServers",
			map[string]string{settingsFile: `{"enableAllProjectMcpServers":true,"disabledMcpjsonServers":["blender"]}`, mcpFile: proj},
			[]string{"obor", "other"}},
		{"a disabled server stays out though enabledMcpjsonServers names it",
			map[string]string{settingsFile: `{"enabledMcpjsonServers":["blender"],"disabledMcpjsonServers":["blender"]}`, mcpFile: proj},
			[]string{"obor"}},
		{"disabled only: nothing joins",
			map[string]string{settingsFile: `{"disabledMcpjsonServers":["blender"]}`, mcpFile: proj}, []string{"obor"}},
		{"an empty enabledMcpjsonServers approves none",
			map[string]string{settingsFile: `{"enabledMcpjsonServers":[]}`, mcpFile: proj}, []string{"obor"}},
		{"no approval key", map[string]string{settingsFile: `{"model":"opus"}`, mcpFile: proj}, []string{"obor"}},
		{"no settings file", map[string]string{mcpFile: proj}, []string{"obor"}},
		{"a settings file that does not parse: as no approval",
			map[string]string{settingsFile: `{"enabledMcpjsonServers":["blender"],`, mcpFile: proj}, []string{"obor"}},
		{"no .mcp.json", map[string]string{settingsFile: `{"enableAllProjectMcpServers":true}`}, []string{"obor"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			argv := start(t, k, agents.Start{Kit: "/kit", Args: []string{"--model", "opus"}, StrictMCP: true, Prompt: "go",
				Dir: tree(t, c.files), Env: func(v string) string { return map[string]string{"HOME": home}[v] }})
			if !slices.Contains(argv, kind.StrictFlag) {
				t.Errorf("argv %q: a lane's start is strict", argv)
			}
			if got := servers(t, argv); !slices.Equal(got, c.want) {
				t.Errorf("servers %q, want %q (argv %q)", got, c.want, argv)
			}
		})
	}
	approved := tree(t, map[string]string{settingsFile: `{"enabledMcpjsonServers":["blender"]}`, mcpFile: proj})
	// the approved server's definition is the project's own, word for word.
	if argv := start(t, k, agents.Start{Kit: "/kit", StrictMCP: true, Dir: approved}); !strings.Contains(strings.Join(argv, " "), wantDef) {
		t.Errorf("the approved server's definition is not passed through: %q", argv)
	}
	// a lead's start reads none of the project's MCP files.
	all := tree(t, map[string]string{settingsFile: `{"enableAllProjectMcpServers":true}`, mcpFile: proj})
	if lead, want := start(t, k, agents.Start{Kit: "/kit", Args: []string{"--model", "opus"}, Prompt: "go", Dir: all}),
		[]string{"--model", "opus", "go"}; !slices.Equal(lead, want) {
		t.Errorf("a lead's start = %q, want %q", lead, want)
	}
}

// config validate's notes on the settings file: disableAllHooks true, a file that does not parse; none for a
// clean or absent one.
func TestProjectWarnings(t *testing.T) {
	pc, ok := claude(t).(agents.ProjectChecker)
	if !ok {
		t.Fatal("claude reads no project file")
	}
	for _, c := range []struct{ file, want string }{
		{"", ""},
		{`{"model":"opus","disableAllHooks":false}`, ""},
		{`{"disableAllHooks":true}`, ".claude/settings.json: disableAllHooks is true"},
		{`{"model":`, ".claude/settings.json: does not parse"},
	} {
		files := map[string]string{}
		if c.file != "" {
			files[kind.SettingsFile] = c.file
		}
		got := pc.ProjectWarnings(tree(t, files), nil)
		switch {
		case c.want == "" && len(got) != 0:
			t.Errorf("%s: warnings %q, want none", c.file, got)
		case c.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], c.want)):
			t.Errorf("%s: warnings %q, want one starting %q", c.file, got, c.want)
		}
	}
}

// the rest of the kind: no NotReady screen, /exit with Ctrl+C after Escape and its background-task dialog, the print
// flag, the plugin manifest's registration and a lane's (mcp-lane), transcripts under $CLAUDE_CONFIG_DIR or ~/.claude,
// the inbox record and its lines, the caps and the project files.
func TestKind(t *testing.T) {
	k := claude(t)
	if why := k.NotReady("Updating to 2.0, restart codex"); why != "" {
		t.Errorf("NotReady = %q, want none (Codex's screen)", why)
	}
	if s := k.Stop(); s.Quit != "/exit" || !slices.Equal(s.AfterEscape, []string{"ctrl+c"}) || !s.SecondEnter ||
		!slices.Equal(s.ClearInput, []string{"ctrl+u"}) || s.Program != "" || s.Dialog == nil || s.Dialog.Option != "Exit and stop tasks" {
		t.Errorf("Stop = %+v", s)
	}
	// the dialog's option and its key, as Claude Code numbers them ("2. Exit…" or "2) Exit…").
	for screen, key := range map[string]string{
		"  1. Move to background\n❯ 2. Exit and stop tasks\n  3. Stay": "2",
		"3) Exit and stop tasks": "3",
		"Exit and stop tasks":    "",
	} {
		got := ""
		if m := k.Stop().Dialog.Key.FindStringSubmatch(screen); m != nil {
			got = m[1]
		}
		if got != key {
			t.Errorf("Dialog.Key on %q = %q, want %q", screen, got, key)
		}
	}
	if h := k.Headless(); !h.PrintFlag || h.Subcommands != nil || h.Anywhere != nil || h.Programs != nil {
		t.Errorf("Headless = %+v", h)
	}
	in, err := agents.InstallOf(k, "/kit", "/main", nil)
	if m := in.MCP; err != nil || m.Where != agents.Manifest || m.Path != "/kit/.claude-plugin/plugin.json" ||
		!slices.Equal(m.Key, []string{"mcpServers", "obor"}) || m.Entry["command"] != "bash" || m.Unpinned["env"] != nil ||
		in.Hooks.Where != "" {
		t.Errorf("Install = %+v, %v", in, err)
	}
	ours := kind.MCPConfig("/kit")
	adds := "--strict-mcp-config hides the plugin manifest's server; obor adds --mcp-config " + ours
	for _, c := range []struct {
		args               []string
		kit                string
		how                string
		registered, static bool
	}{
		{[]string{"--model", "opus"}, "/kit", "", true, true},
		{[]string{"--strict-mcp-config"}, "/kit", adds, true, false},
		// the whole start's argv: obor's pair spliced in before the flag
		{[]string{"--model", "opus", "--mcp-config", ours, "--strict-mcp-config", "--settings", "/s.json"}, "/kit", adds, true, false},
		{[]string{"--strict-mcp-config", "--mcp-config", `{"mcpServers":{"obor":{}}}`}, "/kit", "the type's args name an obor server in --mcp-config", true, false},
		{[]string{"--strict-mcp-config"}, "", "--strict-mcp-config and no obor kit to point at", false, false},
	} {
		in, _ := agents.InstallOf(k, c.kit, "", nil)
		how, reg, static := in.MCP.Lane(c.args, nil)
		if how != c.how || reg != c.registered || static != c.static {
			t.Errorf("Lane(%q, kit %q) = %q, %v, %v; want %q, %v, %v", c.args, c.kit, how, reg, static, c.how, c.registered, c.static)
		}
	}

	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		env  func(string) string
		want string
	}{
		{env(map[string]string{"HOME": "/h"}), "/h/.claude/projects/*/s1.jsonl"},
		{env(map[string]string{"HOME": "/h", "CLAUDE_CONFIG_DIR": "/c/"}), "/c/projects/*/s1.jsonl"},
		{env(map[string]string{}), ""},
	} {
		if got := k.Transcript(c.env, "s1"); got != c.want {
			t.Errorf("Transcript = %q, want %q", got, c.want)
		}
	}

	d, ok := k.Deliver(`hi "there"`, []byte(`{"socket":"/s.sock","token":"t1","session":"x"}`))
	want := []string{`{"type":"auth","token":"t1"}`, `{"type":"user","message":{"role":"user","content":"hi \"there\""}}`}
	if !ok || d.Typed || d.Socket != "/s.sock" || !slices.Equal(d.Lines, want) {
		t.Errorf("Deliver = %+v, %v; want the socket and %q", d, ok, want)
	}
	if d, ok := k.Deliver("hi", []byte(`{"socket":"/s.sock"}`)); !ok || len(d.Lines) != 1 {
		t.Errorf("Deliver without a token = %+v, %v; want the user line alone", d, ok)
	}
	for _, rec := range []string{"", "{}", `{"token":"t"}`, "not json"} {
		if d, ok := k.Deliver("hi", []byte(rec)); ok || d.Refused != "" {
			t.Errorf("Deliver(record %q) = %+v, %v; want no socket, the line kept", rec, d, ok)
		}
	}
	// the record SessionStart writes is the one Deliver reads.
	rec := k.InboxRecord(env(map[string]string{"CLAUDE_CODE_MESSAGING_SOCKET": "/s.sock", "CLAUDE_CODE_MESSAGING_TOKEN": "t1"}))
	if d, ok := k.Deliver("hi", rec); string(rec) != `{"socket":"/s.sock","token":"t1"}` || !ok || d.Socket != "/s.sock" ||
		len(d.Lines) != 2 || d.Lines[0] != want[0] {
		t.Errorf("Deliver(InboxRecord %s) = %+v, %v; want the socket and the token's auth line", rec, d, ok)
	}
	if rec := k.InboxRecord(env(map[string]string{"CLAUDE_CODE_MESSAGING_SOCKET": "/s.sock"})); string(rec) != `{"socket":"/s.sock"}` {
		t.Errorf("InboxRecord without a token = %s", rec)
	}
	if rec := k.InboxRecord(env(map[string]string{"CLAUDE_CODE_MESSAGING_TOKEN": "t1"})); rec != nil {
		t.Errorf("InboxRecord without a socket = %s, want none (messaging off)", rec)
	}
	if got, ok := k.LastTurn([]byte(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1"}}` + "\n")); ok { // its turns are not read (Caps.Status terminal below)
		t.Errorf("LastTurn = %+v, true; want none read", got)
	}
	if got, ok := k.Session([]byte(`{"type":"session_meta","payload":{"id":"x","cwd":"/c"}}`)); ok {
		t.Errorf("Session = %+v, true; want none read (the SessionStart hook reports it)", got)
	}
	if c := k.Caps(); c != (agents.Caps{Hooks: agents.HooksNative, AfterInterrupt: agents.AfterInterruptRestores,
		WhileWorking: agents.WhileWorkingSteers,
		NamedSession: true, ProjectPlugin: true, Inbox: true, HookAnswers: true, TypedPrompts: true, Resume: true,
		Skills: true, Transcript: true, Status: agents.StatusTerminal, DialogCall: true,
		App: "claude-code", Dialog: agents.Dialogs{Permission: agents.DialogFacts{Digits: true},
			Question: agents.DialogFacts{Digits: true, Text: true, Keyed: true}}}) {
		t.Errorf("Caps = %+v", c)
	}
	if k.Vars() != nil || agents.ProjectConfigOf(k) != ".claude/settings.json" || agents.MCPProjectFileOf(k) != ".mcp.json" ||
		agents.JobNoteOf(k) != "" {
		t.Errorf("Vars %q, ProjectConfig %q, MCPProjectFile %q, JobNote %q", k.Vars(), agents.ProjectConfigOf(k),
			agents.MCPProjectFileOf(k), agents.JobNoteOf(k))
	}
	if got, _ := k.(agents.ModelEditor); got == nil || !slices.Equal(got.WithModel([]string{"--model=opus"}, "fable"),
		[]string{"--model=fable"}) {
		t.Error("WithModel: want --model in place")
	}
}

// Context is Claude's read of a transcript tail: the last main-chain assistant line with usage (input + cache read +
// cache creation), its time and the cache TTL it wrote ("1h", "5m"). A sidechain line, a line without usage, a Codex
// event and a time that does not parse read none.
func TestContext(t *testing.T) {
	k := claude(t)
	at := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, tail string
		tokens     int
		ttl        string
		ok         bool
	}{
		{"the last main-chain line, a sidechain ignored",
			`{"type":"assistant","timestamp":"2026-10-13T10:00:00Z","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3,"cache_creation":{"ephemeral_5m_input_tokens":3}}}}` + "\n" +
				`{"type":"assistant","isSidechain":true,"timestamp":"2026-10-13T10:01:00Z","message":{"usage":{"input_tokens":900}}}` + "\n" +
				"not json\n",
			6, "5m", true},
		{"the cache TTL of an hour",
			`{"type":"assistant","timestamp":"2026-10-13T10:00:00Z","message":{"usage":{"input_tokens":5,"cache_creation_input_tokens":2,"cache_creation":{"ephemeral_1h_input_tokens":2}}}}` + "\n",
			7, "1h", true},
		{"a line without usage", `{"type":"user","timestamp":"2026-10-13T10:00:00Z"}` + "\n", 0, "", false},
		{"a Codex event", `{"type":"event_msg","timestamp":"2026-10-13T10:02:00.5Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":42}}}}` + "\n", 0, "", false},
		{"a bad time", `{"type":"assistant","timestamp":"bad","message":{"usage":{"input_tokens":1}}}` + "\n", 0, "", false},
	} {
		got, ok := k.Context([]byte(c.tail))
		want := agents.Context{Tokens: c.tokens, TTL: c.ttl}
		if c.ok {
			want.At = at
		}
		if ok != c.ok || got.Tokens != c.tokens || got.TTL != c.ttl || !got.At.Equal(want.At) {
			t.Errorf("%s: Context = %+v, %v; want %+v, %v", c.name, got, ok, want, c.ok)
		}
	}
}

// StopFailure's rate_limit is a limit, its reset what its error_details name (an epoch after '|', a clock
// time's next one), none when they name no time; billing_error is no limit.
func TestReset(t *testing.T) {
	k := claude(t)
	at := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, err, details string
		want               time.Time
		limited            bool
	}{
		{"an epoch", "rate_limit", "Claude AI usage limit reached|1793383200", time.Unix(1793383200, 0), true},
		{"a clock time", "rate_limit", "You've hit your limit · resets 6pm", time.Date(2026, 10, 30, 18, 0, 0, 0, time.UTC), true},
		{"a clock time past today: tomorrow's", "rate_limit", "5-hour limit reached ∙ resets 1:30am",
			time.Date(2026, 10, 31, 1, 30, 0, 0, time.UTC), true},
		{"no time", "rate_limit", "429 Too Many Requests", time.Time{}, true},
		{"billing_error: no limit", "billing_error", "resets 6pm", time.Time{}, false},
	} {
		got, limited := k.Reset(c.err, c.details, at)
		if !got.Equal(c.want) || limited != c.limited {
			t.Errorf("%s: Reset = %v, %v; want %v, %v", c.name, got, limited, c.want, c.limited)
		}
	}
}

// Handle refuses a request of another version and a call the kind does not answer, naming why.
func TestHandleRefuses(t *testing.T) {
	for _, c := range []struct {
		call, req, why string
	}{
		{"describe", `{"version":2}`, "request version 2"},
		{"nope", `{"version":1}`, `no call "nope"`},
	} {
		if out, err := kind.Handle(c.call, []byte(c.req)); out != nil || err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("Handle(%q, %s) = %q, %v; want no reply and %q", c.call, c.req, out, err, c.why)
		}
	}
}
