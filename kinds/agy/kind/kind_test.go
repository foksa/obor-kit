package kind_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/internal/config"
	"obor/kinds/agy/kind"
)

// agy is the kind as obor's plugin package runs it (agents.Kind from the protocol's replies), answered in process by
// Handle: the same requests and replies as the binary's, without the exec, and a stub `agy` on PATH (stubAGY: a start
// reads its model list). stateDir: where a start's files go.
func agy(t *testing.T, stateDir string) agents.Kind {
	t.Helper()
	stubAGY(t, stubList, 0)
	t.Setenv("HOME", t.TempDir())
	const cmd = "obor-kind-agy"
	plugin.Local[cmd] = kind.Handle
	t.Cleanup(func() { delete(plugin.Local, cmd) })
	k := agents.Plugins.Kind(kind.Name, cmd, stateDir)
	if k.Name() != kind.Name || !k.Caps().Resume {
		t.Fatalf("precondition: the kind describes itself: %s %+v", k.Name(), k.Caps())
	}
	return k
}

// stubList is what the test's stub `agy models` answers: agy's own shape, one slug, a tab and its label per line.
const stubList = "gemini-4-neon-high\tGemini 4 Neon (High)\n" +
	"gemini-4-neon-medium\tGemini 4 Neon (Medium)\n" +
	"gemini-4-neon-low\tGemini 4 Neon (Low)\n" +
	"gemini-pro-orchestrator-neon\tOrchestrator (Neon)\n" +
	"gemini-3.8-flash-high\tGemini 3.8 Flash (High)\n" +
	"gemini-3.8-flash-medium\tGemini 3.8 Flash (Medium)\n" +
	"gemini-3.8-flash-low\tGemini 3.8 Flash (Low)\n"

// stubSlugs is stubList's slugs as a start's refusal names them: one line, in the list's order.
const stubSlugs = "gemini-4-neon-high, gemini-4-neon-medium, gemini-4-neon-low, gemini-pro-orchestrator-neon, " +
	"gemini-3.8-flash-high, gemini-3.8-flash-medium, gemini-3.8-flash-low"

// stubHelp is what the test's stub `agy --help` answers: agy's --effort line, its list in parentheses, separated by
// bars.
const stubHelp = "Usage: agy [options]\n" +
	"  --effort                        Reasoning effort for the current CLI session (low|medium|high|xhigh|max)\n" +
	"  -i                              Short alias for --prompt-interactive\n"

// stubAGY puts an `agy` on PATH whose `--help` prints stubHelp on stdout and whose `models` prints out (code 0) or
// fails with exit code and an error line on stderr; ran reports whether it ran with arg. Each run appends arg to a
// marker file.
func stubAGY(t *testing.T, out string, code int) (ran func(arg string) bool) {
	t.Helper()
	return stubAGYHelp(t, out, code, false)
}

// stubAGYHelp is stubAGY with its --help listing on stdout, or on stderr when helpStderr is set (agy 1.5.23 writes
// it there).
func stubAGYHelp(t *testing.T, out string, code int, helpStderr bool) (ran func(arg string) bool) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	help := "cat <<'EOF'\n" + stubHelp + "EOF\n"
	if helpStderr {
		help = "cat >&2 <<'EOF'\n" + stubHelp + "EOF\n"
	}
	body := "#!/bin/sh\nprintf '%s\\n' \"$1\" >> " + marker + "\n"
	body += "case \"$1\" in\n  --help) " + help + "    ;;\n  models)\n"
	if code == 0 {
		body += "cat <<'EOF'\n" + out + "EOF\n"
	} else {
		body += "echo 'Error: timed out waiting for available models' >&2\nexit " + fmt.Sprint(code) + "\n"
	}
	body += "    ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	return func(arg string) bool {
		b, err := os.ReadFile(marker)
		return err == nil && slices.Contains(strings.Split(strings.TrimSpace(string(b)), "\n"), arg)
	}
}

// stubEfforts is the efforts call's answer for tests that supply agy's lists instead of running it.
func stubEfforts() func() agents.EffortList {
	return func() agents.EffortList {
		return agents.EffortList{List: []string{"low", "medium", "high", "xhigh", "max"}, Source: "agy --help"}
	}
}

// The manifest: obor's hooks through its transport, acting on their answers, a resume, no named session and no session read, the model as an id, the terminal's status
// and the app its agents report (antigravity), the efforts agy takes, /exit with one Enter and Ctrl+U, -p/--print,
// --prompt and `agy acp` headless, the
// conversation's transcript.jsonl under HOME, an inbox (TestDeliver), the config file a setting belongs in, and the
// not-ready pattern that fails a start on agy's wrong-model notice (each notice of probes P5) and on no ready screen.
func TestManifest(t *testing.T) {
	k := agy(t, t.TempDir())
	if c := k.Caps(); c != (agents.Caps{Hooks: agents.HooksPlugin, AfterInterrupt: agents.AfterInterruptUnknown,
		WhileWorking: agents.WhileWorkingUnknown, Inbox: true,
		HookAnswers: true, Resume: true, ModelArg: true, Transcript: true, Status: agents.StatusTerminal, DialogCall: true,
		App: "antigravity", Dialog: agents.Dialogs{Permission: agents.DialogFacts{Digits: true},
			Question: agents.DialogFacts{Digits: true, Keyed: true}}}) {
		t.Errorf("Caps = %+v", c)
	}
	if got := k.Efforts(); got != nil {
		t.Errorf("Efforts = %q, want none in the manifest (agy --help states them)", got)
	}
	if s := k.Stop(); s.Quit != "/exit" || s.SecondEnter || !slices.Equal(s.ClearInput, []string{"ctrl+u"}) || s.Dialog != nil {
		t.Errorf("Stop = %+v", s)
	}
	h := k.Headless()
	if !h.PrintFlag || !slices.Equal(h.Flags, []string{"--prompt"}) || !slices.Equal(h.Subcommands, []string{"acp"}) ||
		!slices.Contains(h.ValueOpts, "--conversation") || !slices.Contains(h.ValueOpts, "-i") ||
		!slices.Contains(h.ValueOpts, "--settings") || slices.Contains(h.ValueOpts, "--prompt") {
		t.Errorf("Headless = %+v", h)
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := k.Transcript(env(map[string]string{"HOME": "/h"}), "c1"); got != "/h/.gemini/antigravity-cli/brain/c1/.system_generated/logs/transcript.jsonl" {
		t.Errorf("Transcript = %q", got)
	}
	if got := agents.ProjectConfigOf(k); got != kind.ProjectConfig {
		t.Errorf("ProjectConfigOf = %q, want the manifest's project_config, %s", got, kind.ProjectConfig)
	}
	if got := agents.JobNoteOf(k); got != "You run in Antigravity, not in a sandbox: obor's extension enforces the role text's denials." {
		t.Errorf("JobNote = %q, want the extension/denial sentence", got)
	}
	if len(k.Vars()) != 0 {
		t.Errorf("Vars = %q, want none", k.Vars())
	}
	for _, screen := range []string{
		`--model gemini-4-neon-high conflicts with --effort=low. Using "Gemini 4 Neon (High)" instead.`,
		`gemini-3.8-flash has no "xhigh" effort (available: low, medium, high). Using "Gemini 4 Neon (High)" instead.`,
		"model gemini-9-bogus is not recognized as a known model or custom model in settings. Using \"Gemini 4 Neon\n(High)\"",
		"model gemini-9-bogus is not\nrecognized as a known model",
	} {
		if why := k.NotReady(screen); !strings.Contains(why, "runs another model than the start asked for") {
			t.Errorf("NotReady(%q) = %q, want the wrong-model reason", screen, why)
		}
	}
	if why := k.NotReady("Introducing Gemini 4 Neon … esc to dismiss\n> \n? for shortcuts\nauto · Gemini 3.8 Flash · medium"); why != "" {
		t.Errorf("NotReady on a ready start screen = %q", why)
	}
}

// home is a HOME whose saved agy settings are user (nil: no file).
func home(t *testing.T, user string) map[string]string {
	t.Helper()
	h := t.TempDir()
	if user != "" {
		p := filepath.Join(h, kind.UserSettingsFile)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(user), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return map[string]string{"HOME": h}
}

// started is one start through the plugin bridge: its argv with the settings file's path as {settings}, and the
// settings file it wrote.
func started(t *testing.T, k agents.Kind, in agents.Start) ([]string, map[string]any, error) {
	t.Helper()
	files := map[string][]byte{}
	in.WriteState = func(name string, b []byte) (string, error) { files[name] = b; return "/state/" + name, nil }
	l, err := agents.StartOf(k, in)
	if err != nil {
		return nil, nil, err
	}
	if len(files) != 1 || len(l.Env) != 0 {
		t.Fatalf("start wrote %d files, env %v; want the settings file and no env", len(files), l.Env)
	}
	var settings map[string]any
	for name, b := range files {
		if err := json.Unmarshal(b, &settings); err != nil {
			t.Fatalf("settings file %s: %v", name, err)
		}
		for i, a := range l.Args {
			if a == "/state/"+name {
				l.Args[i] = "{settings}"
			}
		}
	}
	return l.Args, settings, nil
}

// The efforts come from `agy --help` (the stub's line) on the stream agy prints it on (1.5.23 writes it on stderr): the
// manifest names none, the call reads the line, an effort in it passes and one outside it is refused naming the list
// and where it was read.
func TestEfforts(t *testing.T) {
	for _, c := range []struct {
		name       string
		helpStderr bool
	}{
		{"the help on stdout", false},
		{"the help on stderr", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := agy(t, t.TempDir())
			ran := stubAGYHelp(t, stubList, 0, c.helpStderr)
			want := []string{"low", "medium", "high", "xhigh", "max"}
			if got, _ := agents.EffortsOf(k, "", nil); !slices.Equal(got, want) {
				t.Errorf("EffortsOf = %q, want the --help line's %q", got, want)
			}
			if !ran("--help") {
				t.Error("precondition: the stub agy ran")
			}
			if err := agents.CheckEffortOf(k, "", []string{"--model", "gemini-4-neon-high"}, "xhigh"); err != nil {
				t.Errorf("an effort the --help line lists: %v", err)
			}
			got := `effort "turbo" is not one of the efforts agy --help lists (low, medium, high, xhigh, max)`
			if err := agents.CheckEffortOf(k, "", []string{"--model", "gemini-4-neon-high"}, "turbo"); err == nil || err.Error() != got {
				t.Errorf("an effort the --help line lacks: %v, want %q", err, got)
			}
		})
	}
}

// An unreadable `agy --help` (no --effort line) is no list: its warning names why, the effort goes to the CLI
// unchecked, and a start reads the model list alone (the slug is not split on an effort word it could not read).
func TestEffortsUnreadable(t *testing.T) {
	k := agy(t, t.TempDir())
	dir := t.TempDir()
	body := "#!/bin/sh\nif [ \"$1\" = models ]; then cat <<'EOF'\n" + stubList + "EOF\nelse echo 'Usage: agy'; fi\n"
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	lister, ok := k.(agents.EffortLister)
	if !ok {
		t.Fatalf("precondition: the kind answers efforts")
	}
	list, ok := lister.EffortList("", []string{"--model", "gemini-4-neon-high"})
	if !ok || len(list.List) != 0 ||
		!strings.Contains(list.Warning, "could not read the efforts agy takes (--help names no --effort list)") {
		t.Fatalf("efforts = %+v, ok = %v; want a warning naming the unreadable --help and no list", list, ok)
	}
	old := agents.Log
	agents.Log = io.Discard
	err := agents.CheckEffortOf(k, "", []string{"--model", "gemini-4-neon-high"}, "turbo")
	agents.Log = old
	if err != nil {
		t.Errorf("an unreadable --help refused turbo: %v, want it passed unchecked", err)
	}
}

// The start's argv per ref: the settings file first, the type's args, then the model (with an effort: the slug's base
// and --effort; without: the slug alone, or the args' own --effort with the base), a write dir as --add-dir, then -i
// with a first prompt or --conversation on a resume (its prompt typed later, not in the argv). An effort with no model
// is refused, by the start and by the args check.
func TestStartArgs(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	for _, c := range []struct {
		name string
		in   agents.Start
		want []string
	}{
		{"a ref's effort: the slug's base and --effort", agents.Start{Args: []string{"--model", "gemini-3.8-flash-low"},
			Effort: "high", Prompt: "go"},
			[]string{"--settings", "{settings}", "--model", "gemini-3.8-flash", "--effort", "high", "-i", "go"}},
		{"no effort: the slug alone", agents.Start{Args: []string{"--sandbox", "--model", "gemini-4-neon-high"}, Prompt: "go"},
			[]string{"--settings", "{settings}", "--sandbox", "--model", "gemini-4-neon-high", "-i", "go"}},
		{"a slug with no effort word is its own base", agents.Start{Args: []string{"--model=gemini-4-neon"}, Effort: "low"},
			[]string{"--settings", "{settings}", "--model", "gemini-4-neon", "--effort", "low"}},
		{"the args' own --effort, no ref effort", agents.Start{Args: []string{"--effort", "medium", "--model", "gemini-3.8-flash-low"}},
			[]string{"--settings", "{settings}", "--model", "gemini-3.8-flash", "--effort", "medium"}},
		{"a resume: --conversation, no -i", agents.Start{Args: []string{"--model", "gemini-4-neon-high"}, Resume: "c1", Prompt: "go"},
			[]string{"--settings", "{settings}", "--model", "gemini-4-neon-high", "--conversation", "c1"}},
		{"a write dir", agents.Start{WriteDirs: []string{"/main/docs/reviews"}},
			[]string{"--settings", "{settings}", "--add-dir", "/main/docs/reviews"}},
	} {
		c.in.Env = func(v string) string { return env[v] }
		if got, _, err := started(t, k, c.in); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: start = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if _, _, err := started(t, k, agents.Start{Effort: "high"}); err == nil || !strings.Contains(err.Error(), "needs a model id") {
		t.Errorf("effort without a model: %v, want a refusal naming the model id", err)
	}
	if err := agents.CheckEffortOf(k, "", []string{"--sandbox"}, "high"); err == nil || !strings.Contains(err.Error(), "needs a model id") {
		t.Errorf("the args check without a model: %v, want the same refusal", err)
	}
	if err := agents.CheckEffortOf(k, "", []string{"--model", "gemini-4-neon-high"}, "high"); err != nil {
		t.Errorf("the args check with a model: %v", err)
	}
}

// agents.kinds.agy.args' --settings reaches obor's one settings file, laid over obor's entries (the seeded agentMode
// auto), and never the argv: agy reads the last --settings alone (1.5.23), so a second one would drop obor's wiring.
// `"args": []` leaves the key out (agy's own mode), obor's entries intact.
func TestStartSettingsFromArgs(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	start := func(args []string) ([]string, map[string]any, error) {
		return started(t, k, agents.Start{Args: args, TrimUser: true, Dir: "/p/wt/L-01", Root: "/p", Kit: "/kit",
			Env: func(v string) string { return env[v] }})
	}
	args := append(append([]string(nil), config.UpgradeKindArgs["agy"]...), "--model", "gemini-4-neon-high")
	argv, settings, err := start(args)
	want := []string{"--settings", "{settings}", "--model", "gemini-4-neon-high"}
	if err != nil || !slices.Equal(argv, want) {
		t.Fatalf("a seeded start = %q, %v; want the file's one --settings, %q", argv, err, want)
	}
	if settings["agentMode"] != "auto" {
		t.Errorf("a seeded start's agentMode = %v, want auto (the args' --settings)", settings["agentMode"])
	}
	allow, _ := settings["permissions"].(map[string]any)["allow"].([]any)
	if !slices.Contains(allow, any(kind.MCPRule)) || !slices.Contains(allow, any(kind.CommandRule)) ||
		!slices.Contains(allow, any(kind.TemplatesRule("/kit"))) {
		t.Errorf("a seeded start's permissions = %v, want obor's rules beside the args'", allow)
	}
	_, plain, err := start([]string{"--model", "gemini-4-neon-high"})
	if err != nil {
		t.Fatal(err)
	}
	if mode, ok := plain["agentMode"]; ok {
		t.Errorf("a start with args [] has agentMode %v, want none (agy's own mode)", mode)
	}
	if _, ok := plain["permissions"]; !ok {
		t.Errorf("a start with args [] lost obor's permissions: %v", plain)
	}
	// the kind's args reach a lead's start too: a toolPermission in them is refused, a lane's being the code's
	if _, _, err := started(t, k, agents.Start{Args: []string{"--settings", `{"toolPermission":"always-proceed"}`},
		Dir: "/p", Root: "/p", Kit: "/kit", Env: func(v string) string { return env[v] }}); err == nil ||
		!strings.Contains(err.Error(), "toolPermission") {
		t.Errorf("a lead's seeded args with toolPermission: %v, want the refusal naming it", err)
	}
}

// a custom role's --settings (role_args) reaches the same one settings file, laid over the kind's by top-level key: the
// role's value wins, and a toolPermission there is the role's own (accepted), while obor's wiring entries still follow
// it (a lane start's always-proceed over even the role's).
func TestStartRoleSettings(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	kindArgs := append(append([]string(nil), config.UpgradeKindArgs["agy"]...), "--model", "gemini-4-neon-high")
	argv, settings, err := started(t, k, agents.Start{Args: kindArgs,
		RoleArgs: []string{"--settings", `{"agentMode":"plan","toolPermission":"request-review"}`, "--verbose"},
		TrimUser: true, Dir: "/p/wt/L-01", Root: "/p", Kit: "/kit", Env: func(v string) string { return env[v] }})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--settings", "{settings}", "--verbose", "--model", "gemini-4-neon-high"}
	if !slices.Equal(argv, want) {
		t.Errorf("a role's settings start = %q, want one settings file and the role's other args, %q", argv, want)
	}
	if settings["agentMode"] != "plan" {
		t.Errorf("agentMode = %v, want plan (the role's --settings wins the kind's auto)", settings["agentMode"])
	}
	if settings["toolPermission"] != "request-review" {
		t.Errorf("toolPermission = %v, want request-review (a role's own, accepted)", settings["toolPermission"])
	}
	allow, _ := settings["permissions"].(map[string]any)["allow"].([]any)
	if !slices.Contains(allow, any(kind.MCPRule)) || !slices.Contains(allow, any(kind.CommandRule)) {
		t.Errorf("permissions = %v, want obor's rules after the role's", allow)
	}
	_, lane, err := started(t, k, agents.Start{Args: kindArgs, StrictMCP: true,
		RoleArgs: []string{"--settings", `{"toolPermission":"request-review"}`}, TrimUser: true, Dir: "/p/wt/L-01",
		Root: "/p", Kit: "/kit", Env: func(v string) string { return env[v] }})
	if err != nil {
		t.Fatal(err)
	}
	if lane["toolPermission"] != "always-proceed" {
		t.Errorf("a lane start's toolPermission = %v, want always-proceed after the role's", lane["toolPermission"])
	}
}

// a custom role's --model and --effort are split and checked like the type's: the role's later word wins, obor's one
// --model/--effort carries it, and a role model the list lacks is refused before agy runs.
func TestStartRoleModel(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	kindArgs := append(append([]string(nil), config.UpgradeKindArgs["agy"]...), "--model", "gemini-4-neon-high")
	in := agents.Start{Args: kindArgs, RoleArgs: []string{"--model", "gemini-4-neon-low", "--effort", "low"},
		TrimUser: true, Dir: "/p/wt/L-01", Root: "/p", Kit: "/kit", Env: func(v string) string { return env[v] }}
	argv, _, err := started(t, k, in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--settings", "{settings}", "--model", "gemini-4-neon", "--effort", "low"}
	if !slices.Equal(argv, want) {
		t.Errorf("the role's model and effort: start = %q, want one --model/--effort, %q", argv, want)
	}
	in.RoleArgs = []string{"--model", "gemini-9-bogus"}
	if _, _, err := started(t, k, in); err == nil || !strings.Contains(err.Error(), "gemini-9-bogus") ||
		!strings.Contains(err.Error(), "agy models") {
		t.Errorf("the role's model outside agy models: %v, want the refusal naming it", err)
	}
}

// SettingsArgs is the args without their --settings flags, and the object they name: inline JSON or a file path
// (relative to the start dir, ~/ home's), the later flags laid over the earlier ones by top-level key. A value that is
// neither, or a file that does not hold an object, is the start's error naming the arg.
func TestSettingsArgs(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	for name, doc := range map[string]string{"s.json": `{"agentMode":"plan","permissions":{"allow":["command(ls)"]}}`,
		"h.json": `{"agentMode":"high"}`, "list.json": `[]`} {
		where := dir
		if name == "h.json" {
			where = home
		}
		if err := os.WriteFile(filepath.Join(where, name), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name    string
		args    []string
		rest    []string
		project map[string]any
	}{
		{"no flag", []string{"--sandbox"}, []string{"--sandbox"}, nil},
		{"inline", []string{"--settings", `{"agentMode":"auto"}`, "--sandbox"}, []string{"--sandbox"},
			map[string]any{"agentMode": "auto"}},
		{"= spelling", []string{`--settings={"agentMode":"auto"}`}, []string{},
			map[string]any{"agentMode": "auto"}},
		{"a file of the start dir", []string{"--settings", "s.json"}, []string{},
			map[string]any{"agentMode": "plan", "permissions": map[string]any{"allow": []any{"command(ls)"}}}},
		{"a file of home", []string{"--settings", "~/h.json"}, []string{}, map[string]any{"agentMode": "high"}},
		{"later flags win a key, both stay", []string{"--settings", `{"agentMode":"auto","colorScheme":"dark"}`,
			"--settings", `{"agentMode":"plan"}`}, []string{}, map[string]any{"agentMode": "plan", "colorScheme": "dark"}},
	} {
		rest, project, err := kind.SettingsArgs(c.args, dir, home, os.ReadFile)
		if err != nil || !slices.Equal(rest, c.rest) || !reflect.DeepEqual(project, c.project) {
			t.Errorf("%s: SettingsArgs = %q, %v, %v; want %q, %v", c.name, rest, project, err, c.rest, c.project)
		}
	}
	for name, args := range map[string][]string{
		"no value":             {"--settings"},
		"a broken object":      {"--settings", `{"agentMode":`},
		"a missing file":       {"--settings", "missing.json"},
		"a file not an object": {"--settings", "list.json"},
	} {
		if _, _, err := kind.SettingsArgs(args, dir, home, os.ReadFile); err == nil || !strings.Contains(err.Error(), "--settings") {
			t.Errorf("%s: SettingsArgs = %v, want an error naming --settings", name, err)
		}
	}
	// these args reach every agy agent, the lead too: toolPermission is refused, a lane's being the code's
	if _, _, err := kind.SettingsArgs([]string{"--settings", `{"toolPermission":"always-proceed"}`}, dir, home, os.ReadFile); err == nil ||
		!strings.Contains(err.Error(), "toolPermission") {
		t.Errorf("SettingsArgs with toolPermission = %v, want the refusal naming it", err)
	}
	// a check start reads no file: a path value stays in the args, an inline object still parses
	if rest, project, err := kind.SettingsArgs([]string{"--settings", "missing.json"}, dir, home, nil); err != nil ||
		!slices.Equal(rest, []string{"--settings", "missing.json"}) || project != nil {
		t.Errorf("a check start with a path: SettingsArgs = %q, %v, %v; want the flag kept, unread", rest, project, err)
	}
	if rest, project, err := kind.SettingsArgs([]string{`--settings={"agentMode":"auto"}`}, dir, home, nil); err != nil ||
		len(rest) != 0 || project["agentMode"] != "auto" {
		t.Errorf("a check start with an inline object: SettingsArgs = %q, %v, %v; want the object parsed", rest, project, err)
	}
}

// The start checks its model and effort against `agy models` (a stub on PATH; the list is agy's own, never a table in
// the kind): a listed slug, a listed model's effort, a base alias and a label start with the model args they name; an
// unknown model, an effort the model lacks, a model that takes no effort and a variant the list has not (a slug naming
// an effort beside no --effort) are the start's error, naming agy's list; a failing `agy models` is too, with its own
// failure. The effort check (obor config validate, a dispatch) runs no `agy`.
func TestStartModels(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	for _, c := range []struct {
		name string
		in   agents.Start
		want []string // nil: the start is refused with err
		err  string
	}{
		{"a listed slug", agents.Start{Args: []string{"--model", "gemini-4-neon-high"}},
			[]string{"--settings", "{settings}", "--model", "gemini-4-neon-high"}, ""},
		{"a listed model's effort", agents.Start{Args: []string{"--model", "gemini-3.8-flash"}, Effort: "high"},
			[]string{"--settings", "{settings}", "--model", "gemini-3.8-flash", "--effort", "high"}, ""},
		{"a slug's effort word and another effort of the model: the base and the effort",
			agents.Start{Args: []string{"--model", "gemini-4-neon-low"}, Effort: "high"},
			[]string{"--settings", "{settings}", "--model", "gemini-4-neon", "--effort", "high"}, ""},
		{"a label", agents.Start{Args: []string{"--model", "Gemini 3.8 Flash (Low)"}},
			[]string{"--settings", "{settings}", "--model", "Gemini 3.8 Flash (Low)"}, ""},
		{"a base with variants: agy's alias", agents.Start{Args: []string{"--model", "gemini-3.8-flash"}},
			[]string{"--settings", "{settings}", "--model", "gemini-3.8-flash"}, ""},
		{"a slug naming an effort the model lacks, with no --effort", agents.Start{Args: []string{"--model", "gemini-3.8-flash-xhigh"}},
			nil, "model gemini-3.8-flash-xhigh is not in agy models (the live list: " + stubSlugs +
				"; models.<name>.id names a slug the list shows)"},
		{"an unknown model", agents.Start{Args: []string{"--model", "gemini-9-bogus"}}, nil,
			"model gemini-9-bogus is not in agy models (the live list: " + stubSlugs + "; models.<name>.id names a slug the list shows)"},
		{"an effort the model lacks", agents.Start{Args: []string{"--model", "gemini-3.8-flash"}, Effort: "xhigh"}, nil,
			`gemini-3.8-flash has no "xhigh" effort (agy models: high, medium, low)`},
		{"a model that takes no effort", agents.Start{Args: []string{"--model", "gemini-pro-orchestrator-neon"}, Effort: "high"},
			nil, `gemini-pro-orchestrator-neon takes no "high" effort (agy models names it with no effort)`},
		{"an unknown model's effort", agents.Start{Args: []string{"--model", "gemini-9-bogus"}, Effort: "low"}, nil,
			"model gemini-9-bogus is not in agy models"},
	} {
		c.in.Env = func(v string) string { return env[v] }
		got, _, err := started(t, k, c.in)
		switch {
		case c.want == nil && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s: start = %v, %v; want the refusal %q", c.name, got, err, c.err)
		case c.want != nil && (err != nil || !slices.Equal(got, c.want)):
			t.Errorf("%s: start = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	failed := stubAGY(t, "", 1)
	fresh := home(t, "") // no cached list: the failure is the start's own
	if _, _, err := started(t, k, agents.Start{Args: []string{"--model", "gemini-4-neon-high"},
		Env: func(v string) string { return fresh[v] }}); err == nil ||
		!strings.Contains(err.Error(), "agy models: exit 1: Error: timed out waiting for available models") {
		t.Errorf("a failing agy models: %v, want the start's error naming its failure", err)
	}
	if !failed("models") {
		t.Error("precondition: the stub agy ran")
	}
	ran := stubAGY(t, "", 1)
	if err := agents.CheckEffortOf(k, "", []string{"--model", "gemini-4-neon-high"}, "high"); err != nil || !ran("--help") || ran("models") {
		t.Errorf("the effort check: %v, ran help %v, models %v; want no error and only the --help read", err,
			ran("--help"), ran("models"))
	}
}

// startReply is a start's protocol reply: its argv, its error and the lines it warns with.
type startReply struct {
	Args     []string `json:"args"`
	Error    string   `json:"error"`
	Warnings []string `json:"warnings"`
}

// startCall is one start as the binary answers it (Handle, or HandleReads for a check whose lists the test supplies),
// its reply.
func startCall(t *testing.T, handle func(call string, req []byte) ([]byte, error), env map[string]string, start map[string]any) startReply {
	t.Helper()
	in := map[string]any{"version": kind.Version, "env": env}
	for k, v := range start {
		in[k] = v
	}
	req, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := handle("start", req)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	var r startReply
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("start reply %s: %v", out, err)
	}
	return r
}

// modelsCacheFile is the model cache's path under h, written with text when that is not "".
func modelsCacheFile(t *testing.T, h, text string) string {
	t.Helper()
	p := filepath.Join(h, kind.ModelsFile)
	if text == "" {
		return p
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A resume runs the model check as a first start does (its argv carries --model): the fake agy's marker is set and
// the argv carries the model and --conversation; a resume of a model the list does not hold is refused, naming it. A
// first start keeps the check's answer as the cached list under the start's HOME.
func TestStartResumeChecksModel(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	ran := stubAGY(t, stubList, 0)
	start := func(model, resume string) ([]string, error) {
		t.Helper()
		argv, _, err := started(t, k, agents.Start{Args: []string{"--model", model}, Resume: resume,
			Env: func(v string) string { return env[v] }})
		return argv, err
	}
	if argv, err := start("gemini-4-neon-high", ""); err != nil || !ran("models") {
		t.Errorf("precondition: a first start's check ran the fake agy: argv %q, %v", argv, err)
	}
	p := modelsCacheFile(t, env["HOME"], "")
	if cached, err := os.ReadFile(p); err != nil || string(cached) != stubList {
		t.Errorf("the check's answer cached at %s: %q, %v; want the stub's list", p, cached, err)
	}
	ran = stubAGY(t, stubList, 0)
	argv, err := start("gemini-4-neon-high", "c1")
	if err != nil || !ran("models") {
		t.Errorf("a resume's check: ran agy models %v, err %v; want it run and the start built", ran("models"), err)
	}
	if want := []string{"--settings", "{settings}", "--model", "gemini-4-neon-high", "--conversation", "c1"}; !slices.Equal(argv, want) {
		t.Errorf("a resume's argv = %q, want %q", argv, want)
	}
	if argv, err := start("gemini-9-bogus", "c1"); err == nil || !strings.Contains(err.Error(), "model gemini-9-bogus is not in agy models") {
		t.Errorf("a resume of an unlisted model: argv %q, err %v; want refused naming it", argv, err)
	}
}

// The start's model check falls back to the cached list: a live list is checked, an empty or garbled live answer is no
// list and checks the last good list with a warning (it replaces no cache), a check that times out checks the last good
// list silently, a check that fails another way checks it and warns, a timeout or an empty or garbled answer with no
// list at all starts the ref unchecked with a WARN naming the cache, and a failure with no list is the start's error.
func TestStartModelCache(t *testing.T) {
	timeout := func() ([]byte, error) { return nil, kind.ErrModelsTimeout }
	failure := func() ([]byte, error) { return nil, fmt.Errorf("exit 1: no network") }
	empty := func() ([]byte, error) { return nil, nil }
	garbled := func() ([]byte, error) {
		return []byte("Fetching available models...\ngemini-4-neon-high (High)\n"), nil
	}
	for _, c := range []struct {
		name     string
		live     func() ([]byte, error)
		cached   string
		ref      string
		wantErr  string
		wantWarn string // "{cache}" is the cache's path
	}{
		{"a live list checks the ref", func() ([]byte, error) { return []byte(stubList), nil }, "", "gemini-4-neon-high", "", ""},
		{"an empty live answer checks the cached list and warns", empty, stubList, "gemini-4-neon-high", "",
			"WARN agy models: no model listed: the start checks the cached list in {cache}"},
		{"a garbled live answer checks the cached list and warns", garbled, stubList, "gemini-4-neon-high", "",
			"WARN agy models: no model listed: the start checks the cached list in {cache}"},
		{"a timeout checks the cached list", timeout, stubList, "gemini-3.8-flash-low", "", ""},
		{"a failure checks the cached list and warns", failure, stubList, "gemini-4-neon-high", "",
			"WARN agy models: exit 1: no network: the start checks the cached list in {cache}"},
		{"a cached list still refuses an unknown model", timeout, stubList, "gemini-9-bogus",
			"model gemini-9-bogus is not in agy models", ""},
		{"a timeout with no list starts unchecked with a WARN", timeout, "", "gemini-4-neon-high", "",
			"WARN agy models: no reply within 4s and no cached list in {cache}: the start's model is unchecked"},
		{"an empty live answer with no list starts unchecked with a WARN", empty, "", "gemini-4-neon-high", "",
			"WARN agy models: no model listed and no cached list in {cache}: the start's model is unchecked"},
		{"a garbled live answer with no list starts unchecked with a WARN", garbled, "", "gemini-4-neon-high", "",
			"WARN agy models: no model listed and no cached list in {cache}: the start's model is unchecked"},
		{"a failure with no list is the error", failure, "", "gemini-4-neon-high", "agy models: exit 1: no network", ""},
	} {
		env := home(t, "")
		p := modelsCacheFile(t, env["HOME"], c.cached)
		r := startCall(t, kind.HandleReads(c.live, stubEfforts()), env, map[string]any{"args": []string{"--model", c.ref}})
		switch {
		case c.wantErr != "":
			if !strings.Contains(r.Error, c.wantErr) {
				t.Errorf("%s: reply %+v, want the error %q", c.name, r, c.wantErr)
			}
		case r.Error != "":
			t.Errorf("%s: reply %+v, want a start", c.name, r)
		case len(r.Args) < 4 || r.Args[0] != "--settings" || !strings.HasPrefix(r.Args[1], "{file:") ||
			!slices.Equal(r.Args[2:], []string{"--model", c.ref}):
			t.Errorf("%s: args %q, want --settings <file> --model %s", c.name, r.Args, c.ref)
		}
		want := strings.ReplaceAll(c.wantWarn, "{cache}", p)
		switch {
		case want == "" && len(r.Warnings) != 0:
			t.Errorf("%s: warnings %q, want none", c.name, r.Warnings)
		case want != "" && (len(r.Warnings) != 1 || r.Warnings[0] != want):
			t.Errorf("%s: warnings %q, want %q", c.name, r.Warnings, want)
		}
		if c.cached != "" {
			if b, err := os.ReadFile(p); err != nil || string(b) != c.cached {
				t.Errorf("%s: the cache at %s holds %q, %v; want it unchanged", c.name, p, b, err)
			}
		}
	}
}

// A start's refusal of a model names the list the check read: the live list or the cached list's path, and the slugs it
// held on one line, so the next failed nightly shows what the lab's `agy models` answered.
func TestStartRefusalNamesTheList(t *testing.T) {
	cases := []struct {
		name   string
		live   func() ([]byte, error)
		cached string
		from   string // "{cache}" is the cache's path
	}{
		{"the live list", func() ([]byte, error) { return []byte(stubList), nil }, "", "the live list"},
		{"the cached list", func() ([]byte, error) { return nil, kind.ErrModelsTimeout }, stubList, "the cached list in {cache}"},
	}
	for _, c := range cases {
		env := home(t, "")
		p := modelsCacheFile(t, env["HOME"], c.cached)
		r := startCall(t, kind.HandleReads(c.live, stubEfforts()), env, map[string]any{"args": []string{"--model", "gemini-9-bogus"}})
		want := "model gemini-9-bogus is not in agy models (" + strings.ReplaceAll(c.from, "{cache}", p) + ": " +
			stubSlugs + "; models.<name>.id names a slug the list shows)"
		if r.Error != want {
			t.Errorf("%s: refusal %q, want %q", c.name, r.Error, want)
		}
		if strings.Contains(r.Error, "\n") {
			t.Errorf("%s: the refusal is not one line: %q", c.name, r.Error)
		}
	}
}

// An empty live `agy models` answer replaces no cache: with `agy models` still the live check (the cache's writer), a
// start takes the last good list and the cache still holds it.
func TestStartEmptyModelsKeepsCache(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, "")
	p := modelsCacheFile(t, env["HOME"], stubList)
	ran := stubAGY(t, "", 0)
	argv, _, err := started(t, k, agents.Start{Args: []string{"--model", "gemini-4-neon-high"},
		Env: func(v string) string { return env[v] }})
	if err != nil || !slices.Contains(argv, "gemini-4-neon-high") {
		t.Fatalf("start = %q, %v; want the cached list's model", argv, err)
	}
	if !ran("models") {
		t.Error("precondition: the start ran the empty `agy models`")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != stubList {
		t.Errorf("the cache at %s holds %q, %v; want the stub's list", p, b, err)
	}
}

// A lead's start (untrimmed) and another agent's (trimmed) write their settings to different files, per start dir:
// both take obor's MCP and command rules, and a trimmed start the read rule of the start's kit's templates; both keep
// the user's saved permissions. The start dir, a worktree, is trusted either way.
func TestStartSettingsLeadAndWorker(t *testing.T) {
	k := agy(t, t.TempDir())
	env := home(t, `{"colorScheme":"dark","permissions":{"allow":["command(git status)"],"deny":["command(rm)"]}}`)
	start := func(trim bool) map[string]any {
		_, s, err := started(t, k, agents.Start{TrimUser: trim, Dir: "/p/wt/L-01", Root: "/p",
			Kit: "/kit", Env: func(v string) string { return env[v] }})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	lane := []any{"/p/wt/L-01"}
	lead := start(false)
	if want := (map[string]any{"trustedWorkspaces": lane, "permissions": map[string]any{"allow": []any{"command(git status)", kind.MCPRule, kind.CommandRule},
		"deny": []any{"command(rm)"}}}); !reflect.DeepEqual(lead, want) {
		t.Errorf("a lead's settings = %v, want %v", lead, want)
	}
	wantWorker := map[string]any{"trustedWorkspaces": lane,
		"permissions": map[string]any{"allow": []any{"command(git status)", kind.MCPRule, kind.CommandRule, "read_file(/kit/templates)"},
			"deny": []any{"command(rm)"}}}
	if worker := start(true); !reflect.DeepEqual(worker, wantWorker) {
		t.Errorf("a worker's settings = %v, want %v", worker, wantWorker)
	}
	if kind.SettingsFile(true, "/p") == kind.SettingsFile(false, "/p") ||
		kind.SettingsFile(false, "/p/wt/L-01") == kind.SettingsFile(false, "/p/wt/L-02") ||
		kind.SettingsFile(false, "/p/wt/L-01") != kind.SettingsFile(false, "/p/wt/L-01") {
		t.Error("SettingsFile: want one name per kind of start and start dir")
	}
}

// Each key the settings file names is obor's entry: the user's saved permissions gain obor's rules, the user's other
// keys are left out (agy keeps its saved values). The project's object (agents.kinds.agy.args' --settings) is laid
// over them by top-level key, its permission list and trustedWorkspaces taking obor's rules and the start dir after,
// and a lane start's toolPermission stays the code's.
func TestSettingsMerge(t *testing.T) {
	user := map[string]any{"colorScheme": "dark", "model": "gemini-4-neon-high",
		"permissions": map[string]any{"allow": []any{"command(ls)"}, "ask": []any{"read_url(*)"}}}
	got := kind.Settings(user, nil, false, false, "", "", "", "")
	want := map[string]any{
		"permissions": map[string]any{"allow": []any{"command(ls)", kind.MCPRule, kind.CommandRule}, "ask": []any{"read_url(*)"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Settings = %v, want %v", got, want)
	}
	if gotLead := kind.Settings(user, nil, true, false, "", "", "", ""); !reflect.DeepEqual(gotLead, want) {
		t.Errorf("Settings (lead) = %v, want %v", gotLead, want)
	}
	if user["model"] != "gemini-4-neon-high" || len(user["permissions"].(map[string]any)["allow"].([]any)) != 1 {
		t.Errorf("Settings changed the user's settings: %v", user)
	}
	if got := kind.Settings(nil, nil, false, false, "", "", "", ""); !reflect.DeepEqual(got, map[string]any{
		"permissions": map[string]any{"allow": []any{kind.MCPRule, kind.CommandRule}}}) {
		t.Errorf("Settings with no user file = %v", got)
	}
	if got := kind.Settings(map[string]any{"permissions": map[string]any{"allow": []any{"command(ls)", kind.CommandRule}}}, nil, false, false, "", "", "", ""); !reflect.DeepEqual(got, map[string]any{
		"permissions": map[string]any{"allow": []any{"command(ls)", kind.CommandRule, kind.MCPRule}}}) {
		t.Errorf("Settings when the user already allows %s = %v", kind.CommandRule, got)
	}

	project := map[string]any{"agentMode": "plan", "toolPermission": "request-review",
		"permissions":       map[string]any{"allow": []any{"command(make)"}, "deny": []any{"command(rm)"}},
		"trustedWorkspaces": []any{"/main"}}
	got = kind.Settings(user, project, false, true, "/p/wt/L-01", "/p", "/kit", "")
	want = map[string]any{"agentMode": "plan", "toolPermission": "always-proceed",
		"permissions":       map[string]any{"allow": []any{"command(make)", kind.MCPRule, kind.CommandRule, "read_file(/kit/templates)"}, "deny": []any{"command(rm)"}},
		"trustedWorkspaces": []any{"/main", "/p/wt/L-01"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Settings with the args' object = %v, want %v", got, want)
	}
	if len(project["permissions"].(map[string]any)["allow"].([]any)) != 1 {
		t.Errorf("Settings changed the project's object: %v", project)
	}
}

// A lane start (a worker's or the drive agent's: StrictMCP) sets toolPermission "always-proceed", obor's hooks being
// its guard: agy's allow rules cover no compound command's every part, so its own dialog would ask for a lane's checks
// and read-only shell (docs/research/agy-probes.md P12). A lead's start and a role start (trimmed, not lane-bound) set
// no toolPermission.
func TestSettingsToolPermission(t *testing.T) {
	for name, c := range map[string]struct {
		user       map[string]any
		lead, lane bool
		want       any // nil: no toolPermission key from obor
	}{
		"a lane start": {user: map[string]any{"toolPermission": "request-review"}, lane: true, want: "always-proceed"},
		"a lead start": {lead: true},
		"a role start": {},
	} {
		got, ok := kind.Settings(c.user, nil, c.lead, c.lane, "", "", "", "")["toolPermission"]
		if c.want == nil {
			if ok {
				t.Errorf("%s: toolPermission = %v, want no key from obor", name, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("%s: toolPermission = %v (%v), want %v", name, got, ok, c.want)
		}
	}
	k := agy(t, t.TempDir())
	env := home(t, "")
	_, lane, err := started(t, k, agents.Start{TrimUser: true, StrictMCP: true, Dir: "/p/wt/L-01", Root: "/p",
		Env: func(v string) string { return env[v] }})
	if err != nil || lane["toolPermission"] != "always-proceed" {
		t.Errorf("a lane start's settings = %v, %v; want toolPermission always-proceed (the request's strict_mcp)", lane, err)
	}
}

// Trust: a start in a worktree obor made (its dir is not the root) trusts it whether or not the owner trusted the
// project's root, the saved list kept before it; a start in the root, or with no dir, writes no trustedWorkspaces, so
// the saved value applies and agy asks the owner for an untrusted main checkout.
func TestSettingsTrust(t *testing.T) {
	for name, c := range map[string]struct {
		user map[string]any
		want []any
	}{
		"root saved":                {map[string]any{"trustedWorkspaces": []any{"/home/me", "/p/"}}, []any{"/home/me", "/p/", "/p/wt/L-01"}},
		"root not saved":            {map[string]any{"trustedWorkspaces": []any{"/home/me"}}, []any{"/home/me", "/p/wt/L-01"}},
		"no saved list":             {nil, []any{"/p/wt/L-01"}},
		"the lane already in saved": {map[string]any{"trustedWorkspaces": []any{"/p/wt/L-01"}}, []any{"/p/wt/L-01"}},
	} {
		if got := kind.Settings(c.user, nil, false, false, "/p/wt/L-01/", "/p", "", ""); !reflect.DeepEqual(got["trustedWorkspaces"], c.want) {
			t.Errorf("%s: trustedWorkspaces = %v, want %v", name, got["trustedWorkspaces"], c.want)
		}
	}
	saved := map[string]any{"trustedWorkspaces": []any{"/home/me"}}
	for name, c := range map[string]struct {
		lead      bool
		dir, root string
	}{
		"a lead in the root":        {true, "/p", "/p"},
		"an agent in the root":      {false, "/p/", "/p"},
		"no start dir":              {false, "", "/p"},
		"no root (not obor's tree)": {false, "/p/wt/L-01", ""},
	} {
		if got, ok := kind.Settings(saved, nil, c.lead, false, c.dir, c.root, "", "")["trustedWorkspaces"]; ok {
			t.Errorf("%s: trustedWorkspaces = %v, want the key left to the saved value", name, got)
		}
	}
}

// A trimmed start may read the kit's templates dir with no prompt (TemplatesRule, after obor's rules); a lead's start,
// or one that names no kit, gets no read rule.
func TestSettingsTemplatesRule(t *testing.T) {
	if r := kind.TemplatesRule("/home/me/.obor/kit/"); r != "read_file(/home/me/.obor/kit/templates)" {
		t.Errorf("TemplatesRule = %q, want read_file of the kit's templates dir", r)
	}
	allow := func(lead bool, kit string) []any {
		return kind.Settings(nil, nil, lead, false, "/p/wt/L-01", "/p", kit, "")["permissions"].(map[string]any)["allow"].([]any)
	}
	if got, want := allow(false, "/k"), []any{kind.MCPRule, kind.CommandRule, "read_file(/k/templates)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a trimmed start's allow = %v, want %v", got, want)
	}
	for name, got := range map[string][]any{"a lead's start": allow(true, "/k"), "no kit": allow(false, "")} {
		if want := []any{kind.MCPRule, kind.CommandRule}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: allow = %v, want obor's rules alone", name, got)
		}
	}
}

// A start with the agent's probe dir allows creating, writing and reading files under it with no prompt
// (ProbeRules): the two rules name exactly that dir, a start with none gains neither, a lane's gains none (its
// always-proceed asks for no write), and a user's or the project's allow list keeps its entries without a repeat.
func TestSettingsProbeRules(t *testing.T) {
	probe := "/tmp/obor-probe/proj/pj-rev"
	if got, want := kind.ProbeRules(probe+"/"), []string{"read_file(" + probe + ")", "write_file(" + probe + ")"}; !slices.Equal(got, want) {
		t.Errorf("ProbeRules = %q, want %q", got, want)
	}
	allow := func(user, project map[string]any, lane bool, probe string) []any {
		return kind.Settings(user, project, false, lane, "/p/wt/L-01", "/p", "", probe)["permissions"].(map[string]any)["allow"].([]any)
	}
	role := allow(nil, nil, false, probe)
	if want := []any{kind.MCPRule, kind.CommandRule, "read_file(" + probe + ")", "write_file(" + probe + ")"}; !reflect.DeepEqual(role, want) {
		t.Errorf("a role start with a probe dir allows %v, want %v", role, want)
	}
	for name, got := range map[string][]any{
		"no probe dir": allow(nil, nil, false, ""),
		"a lane start": allow(nil, nil, true, probe),
	} {
		if want := []any{kind.MCPRule, kind.CommandRule}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: allow = %v, want obor's rules alone", name, got)
		}
	}
	user := map[string]any{"permissions": map[string]any{"allow": []any{"command(ls)", "read_file(" + probe + ")"}}}
	got := allow(user, nil, false, probe)
	if want := []any{"command(ls)", "read_file(" + probe + ")", kind.MCPRule, kind.CommandRule, "write_file(" + probe + ")"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a user's list with the read rule = %v, want its entries and obor's rules, no repeat", got)
	}
	project := map[string]any{"permissions": map[string]any{"allow": []any{"command(make)", "write_file(" + probe + ")"}}}
	got = allow(user, project, false, probe)
	if want := []any{"command(make)", "write_file(" + probe + ")", kind.MCPRule, kind.CommandRule, "read_file(" + probe + ")"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a project's list with the write rule = %v, want its entries and obor's rules, no repeat", got)
	}
}

// The context of a transcript.jsonl tail is its last PLANNER_RESPONSE's input_tokens + cache_read_tokens at its
// created_at (the fixture's lines as agy 1.5.14 writes them); a tail with none, or a line whose time does not parse,
// reads none.
func TestContext(t *testing.T) {
	k := agy(t, t.TempDir())
	fixture := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-22T12:09:36Z","content":"<USER_REQUEST>hi</USER_REQUEST>"}
{"step_index":11,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-22T12:09:47Z","model":"gemini-3.8-flash-low","input_tokens":2291,"cache_read_tokens":10233,"output_tokens":37,"tool_calls":[{"name":"call_mcp_tool","args":{}}]}
{"step_index":12,"source":"SYSTEM","type":"TOOL_RESULT","status":"DONE","created_at":"2026-11-22T12:09:48Z"}
{"step_index":13,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-22T12:09:49Z","model":"gemini-3.8-flash-low","input_tokens":2396,"cache_read_tokens":10492,"output_tokens":1,"content":"DONE"}
{"step_index":14,"source":"MODEL","type":"PLANNER_RESPONSE","status":"RUNNING","created_at":"2026-11-22T12:09:50Z"}
`
	c, ok := k.Context([]byte(fixture))
	if !ok || c.Tokens != 2396+10492 || !c.At.Equal(time.Date(2026, 11, 22, 12, 9, 49, 0, time.UTC)) || c.TTL != "" {
		t.Errorf("Context = %+v, %v; want 12888 tokens at 12:09:49", c, ok)
	}
	for name, tail := range map[string]string{
		"no planner line": `{"type":"USER_INPUT","created_at":"2026-11-22T12:09:36Z"}` + "\n",
		"a bad time":      `{"type":"PLANNER_RESPONSE","created_at":"yesterday","input_tokens":5}` + "\n",
		"claude's line":   `{"type":"assistant","timestamp":"2026-10-13T10:00:00.000Z","message":{"usage":{"input_tokens":5}}}` + "\n",
	} {
		if c, ok := k.Context([]byte(tail)); ok {
			t.Errorf("%s: Context = %+v, want none", name, c)
		}
	}
	if _, ok := k.LastTurn([]byte(fixture)); ok {
		t.Error("LastTurn read a turn: status terminal reads none")
	}
	if _, ok := k.Session([]byte(fixture)); ok {
		t.Error("Session read one: the transcript names none")
	}
}

// Install registers obor's server through the project's committed .agents/mcp_config.json (where project): the file
// under the request's root, the mcpServers.obor entry naming obor on PATH, nothing user-global; the lane's start is
// served by that file (static). Its hooks the same way: .agents/hooks.json, the named hook obor (HooksEntry).
func TestInstall(t *testing.T) {
	k := agy(t, t.TempDir())
	in, err := agents.InstallOf(k, "/kit", "/p", nil)
	m := in.MCP
	if err != nil || m.Where != agents.Project || m.Path != "/p/.agents/mcp_config.json" ||
		!slices.Equal(m.Key, []string{"mcpServers", "obor"}) ||
		!reflect.DeepEqual(m.Entry, map[string]any{"command": "obor", "args": []any{"mcp"}}) {
		t.Errorf("Install = %+v, %v", m, err)
	}
	if how, reg, static := m.Lane(nil, nil); !reg || !static || !strings.Contains(how, ".agents/mcp_config.json") {
		t.Errorf("Lane = %q, %v, %v; want served by the project file", how, reg, static)
	}
	b, _ := json.Marshal(kind.HooksEntry())
	if h := in.Hooks; h.Where != agents.Project || h.Path != "/p/.agents/hooks.json" || !slices.Equal(h.Key, []string{"obor"}) ||
		mustJSON(h.Entry) != string(b) {
		t.Errorf("Install's hooks = %+v, want obor's named hook in /p/.agents/hooks.json", h)
	}
}

// agy's hook transport is no call of its kind: `hook` is obor's own (`obor kind agy hook`, which runs it in process),
// so Handle answers it like any name it does not know.
func TestHandleHasNoHookCall(t *testing.T) {
	if out, err := kind.Handle("hook", []byte(`{"version":1}`)); out != nil || err == nil || !strings.Contains(err.Error(), `no call "hook"`) {
		t.Errorf("Handle(\"hook\") = %q, %v; want no reply and no call \"hook\"", out, err)
	}
}

// Reset: an error naming a usage or quota limit is limited, with the time the message names (none: unknown); any other
// is not, a non-quota limit ("context window limit exceeded") either.
func TestReset(t *testing.T) {
	k := agy(t, t.TempDir())
	at := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
	if got, limited := k.Reset("ERROR", "usage limit reached, resets at 6pm", at); !limited ||
		!got.Equal(time.Date(2026, 11, 22, 18, 0, 0, 0, time.UTC)) {
		t.Errorf("a limit with a time: %v, %v", got, limited)
	}
	if got, limited := k.Reset("RESOURCE_EXHAUSTED", "", at); !limited || !got.IsZero() {
		t.Errorf("a limit with no time: %v, %v", got, limited)
	}
	if _, limited := k.Reset("ERROR", "internal server error", at); limited {
		t.Error("a server error read as a limit")
	}
	for _, quota := range []string{"You have exhausted your quota on this model.", "individual quota reached",
		"Your AI credits balance is too low to continue.", "model gemini-3-flash is out of quota until 18:00"} {
		if _, limited := k.Reset("ERROR", quota, at); !limited {
			t.Errorf("agy's quota text %q not read as a limit", quota)
		}
	}
	for _, other := range []string{"context window limit exceeded", "output token limit reached", "exceeds complexity limits"} {
		if _, limited := k.Reset("ERROR", other, at); limited {
			t.Errorf("%q (not a usage limit) read as a limit", other)
		}
	}
}

// oldHooksEntry is obor's hooks entry as obor setup agents wrote it before T-1502: PreToolUse matching three tools, so
// run_workflow and tools obor does not know missed its transport.
const oldHooksEntry = `{"PreInvocation": [{"command": "obor kind agy hook", "timeout": 30, "type": "command"}], ` +
	`"PreToolUse": [{"hooks": [{"command": "obor kind agy hook", "timeout": 30, "type": "command"}], "matcher": "run_command"}, ` +
	`{"hooks": [{"command": "obor kind agy hook", "timeout": 30, "type": "command"}], "matcher": "write_file"}, ` +
	`{"hooks": [{"command": "obor kind agy hook", "timeout": 30, "type": "command"}], "matcher": "edit_file"}], ` +
	`"SessionStart": [{"command": "obor kind agy hook", "timeout": 30, "type": "command"}], ` +
	`"Stop": [{"command": "obor kind agy hook", "timeout": 30, "type": "command"}]}`

// A start in an obor project's main checkout (the start dir the root, or none named) reads the root's
// .agents/hooks.json: with obor's current entry it starts with no warning; with the pre-T-1502 three-matcher entry, an
// entry of another key alone or no file, an agent's (trimmed) start is refused naming the fix and a lead's starts with a
// WARN naming it. A root that is no obor project, and the effort check, read no hooks file.
func TestStartHooksFile(t *testing.T) {
	current, _ := json.Marshal(map[string]any{"obor": kind.HooksEntry()})
	beside, _ := json.Marshal(map[string]any{"mine": map[string]any{"Stop": []any{}}, "obor": kind.HooksEntry()})
	models := kind.HandleReads(func() ([]byte, error) { return []byte(stubList), nil }, stubEfforts())
	const fix = ": run obor setup agents in the project, then commit .agents/hooks.json"
	for _, c := range []struct {
		name, file string // file: the hooks file's text ("": none)
		project    bool   // root holds .obor/config.json
		why        string // "{path}" is root's hooks file; "": the start reads it as current
	}{
		{"the current entry", string(current), true, ""},
		{"the current entry beside another key", string(beside), true, ""},
		{"the three-matcher entry", `{"obor": ` + oldHooksEntry + `}`, true,
			"agy's hooks: {path}'s obor entry is not this kit's (an older obor's hooks: tools they do not match miss obor's guard)"},
		{"another key alone", `{"mine": {"Stop": []}}`, true, "agy's hooks: no obor entry in {path}"},
		{"no file", "", true, "agy's hooks: no {path}"},
		{"no file outside an obor project", "", false, ""},
	} {
		root := t.TempDir()
		path := filepath.Join(root, kind.HooksFile)
		if c.project {
			writeFile(t, filepath.Join(root, ".obor", "config.json"), "{}")
		}
		if c.file != "" {
			writeFile(t, path, c.file)
		}
		why := strings.ReplaceAll(c.why, "{path}", path)
		for _, start := range []struct {
			trim bool
			dir  string
		}{{true, root}, {false, root}, {true, ""}, {false, ""}} {
			trim := start.trim
			who := map[bool]string{true: "an agent", false: "a lead"}[trim] + " in " + map[bool]string{true: "the root", false: "no dir"}[start.dir != ""]
			r := startCall(t, models, home(t, ""), map[string]any{"args": []string{"--model", "gemini-4-neon-high"},
				"trim_user": trim, "dir": start.dir, "root": root, "prompt": "go"})
			switch {
			case why == "" && (r.Error != "" || len(r.Warnings) != 0 || len(r.Args) == 0):
				t.Errorf("%s, %s: reply %+v, want a start with no warning", c.name, who, r)
			case why != "" && trim && (r.Error != why+fix || len(r.Args) != 0):
				t.Errorf("%s, %s: reply %+v, want the error %q", c.name, who, r, why+fix)
			case why != "" && !trim && (r.Error != "" || len(r.Args) == 0 || !slices.Equal(r.Warnings, []string{"WARN " + why + fix})):
				t.Errorf("%s, %s: reply %+v, want a start with the warning %q", c.name, who, r, "WARN "+why+fix)
			}
		}
		if c.why != "" { // the effort check launches nothing: no hooks file read
			r := startCall(t, models, home(t, ""), map[string]any{"args": []string{"--model", "gemini-4-neon"},
				"effort": "high", "trim_user": true, "root": root, "check": true})
			if r.Error != "" || len(r.Warnings) != 0 {
				t.Errorf("%s, the effort check: reply %+v, want no error and no warning", c.name, r)
			}
		}
	}
}

// A start in a worktree of an obor project (a lane's, a role's) reads that worktree's .agents/hooks.json, the file agy
// runs (docs/research/agy-probes.md P1), not the main checkout's: a current root with a stale or missing workspace file
// refuses an agent's start, naming the workspace's file and its fix (a lane's branch task/<task>: a rebase or the task
// redispatched; a detached role worktree: a move to the integration head, then a restart; a missing file: none counts as
// stale, agy's fallback not verified), and warns a lead's with the same text; a current workspace starts with no warning
// even when the root's is stale; a stale root and workspace name the root's fix first.
func TestStartHooksFileWorkspace(t *testing.T) {
	current, _ := json.Marshal(map[string]any{"obor": kind.HooksEntry()})
	stale := `{"obor": ` + oldHooksEntry + `}`
	models := kind.HandleReads(func() ([]byte, error) { return []byte(stubList), nil }, stubEfforts())
	const setup = "run obor setup agents in the project, then commit .agents/hooks.json, then "
	for _, c := range []struct {
		name        string
		root, ws    string   // the hooks files' text ("": none)
		head        string   // the worktree's HEAD ("": no .git file)
		want        []string // what the refusal holds, "{path}" the workspace's hooks file, "{ws}" the worktree ("": a start)
		notVerified bool     // the refusal says agy's fallback is not verified (a missing file)
	}{
		{"current root, stale lane", string(current), stale, "ref: refs/heads/task/T-07",
			[]string{"agy's hooks: {path}'s obor entry is not this kit's", "not the main checkout's",
				"bring the lane's branch task/T-07 onto the integration branch's head: in {ws}, git rebase --autostash <merge.target_branch>",
				`obor drop T-07 "<why>" --discard, then obor dispatch T-07`}, false},
		{"current root, missing role worktree file", string(current), "", "3e2887a0865ebc86e62ed858ef347b863942ef12",
			[]string{"agy's hooks: no {path} (", "move the role worktree to the integration branch's head: git -C {ws} checkout --detach <merge.target_branch>",
				"obor brief <agent> --fresh", "then start the agent again: obor restart <agent> --fresh"}, true},
		{"current root, stale worktree of an unknown HEAD", string(current), stale, "",
			[]string{"agy's hooks: {path}'s obor entry is not this kit's", "a lane's, bring the lane's branch", "a role's, move the role worktree"}, false},
		{"stale root, stale lane", stale, `{"mine": {}}`, "ref: refs/heads/task/T-07",
			[]string{"agy's hooks: no obor entry in {path}", "): " + setup + "bring the lane's branch task/T-07"}, false},
		{"current root, current workspace", string(current), string(current), "ref: refs/heads/task/T-07", nil, false},
		{"stale root, current workspace", stale, string(current), "ref: refs/heads/task/T-07", nil, false},
	} {
		root, ws := t.TempDir(), t.TempDir()
		writeFile(t, filepath.Join(root, ".obor", "config.json"), "{}")
		writeFile(t, filepath.Join(root, kind.HooksFile), c.root)
		path := filepath.Join(ws, kind.HooksFile)
		if c.ws != "" {
			writeFile(t, path, c.ws)
		}
		if c.head != "" {
			gitdir := filepath.Join(root, ".git", "worktrees", filepath.Base(ws))
			writeFile(t, filepath.Join(ws, ".git"), "gitdir: "+gitdir+"\n")
			writeFile(t, filepath.Join(gitdir, "HEAD"), c.head+"\n")
		}
		var refusal string
		for _, trim := range []bool{true, false} {
			who := map[bool]string{true: "an agent", false: "a lead"}[trim]
			r := startCall(t, models, home(t, ""), map[string]any{"args": []string{"--model", "gemini-4-neon-high"},
				"trim_user": trim, "dir": ws, "root": root, "prompt": "go"})
			if c.want == nil {
				if r.Error != "" || len(r.Warnings) != 0 || len(r.Args) == 0 {
					t.Errorf("%s, %s: reply %+v, want a start with no warning", c.name, who, r)
				}
				continue
			}
			if trim {
				if r.Error == "" || len(r.Args) != 0 {
					t.Errorf("%s, %s: reply %+v, want a refusal", c.name, who, r)
					continue
				}
				refusal = r.Error
				for _, w := range c.want {
					w = strings.NewReplacer("{path}", path, "{ws}", ws).Replace(w)
					if !strings.Contains(r.Error, w) {
						t.Errorf("%s, %s: error %q lacks %q", c.name, who, r.Error, w)
					}
				}
				if got := strings.Contains(r.Error, "is not verified"); got != c.notVerified {
					t.Errorf("%s, %s: error %q says agy's fallback is not verified: %v, want %v", c.name, who, r.Error, got, c.notVerified)
				}
				if root := filepath.Join(root, kind.HooksFile); strings.Contains(r.Error, root) {
					t.Errorf("%s, %s: error %q names the root's file %s, not the workspace's", c.name, who, r.Error, root)
				}
				continue
			}
			if refusal == "" {
				t.Errorf("%s: precondition: the agent's start was refused", c.name)
				continue
			}
			if r.Error != "" || len(r.Args) == 0 || !slices.Equal(r.Warnings, []string{"WARN " + refusal}) {
				t.Errorf("%s, %s: reply %+v, want a start with the warning %q", c.name, who, r, "WARN "+refusal)
			}
		}
	}
}

// writeFile writes text at path, its directory made first.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
