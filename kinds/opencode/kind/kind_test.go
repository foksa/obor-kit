package kind_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/internal/project"
	"obor/kinds/opencode/kind"
)

// opencode is the kind as obor's plugin package runs it (agents.Kind from the protocol's replies), answered in process
// by Handle: the same requests and replies as the binary's, without the exec. stateDir: where a start's files go.
func opencode(t *testing.T, stateDir string) agents.Kind {
	t.Helper()
	const cmd = "obor-kind-opencode"
	plugin.Local[cmd] = kind.Handle
	t.Cleanup(func() { delete(plugin.Local, cmd) })
	k := agents.Plugins.Kind(kind.Name, cmd, stateDir)
	if k.Name() != kind.Name || k.Caps().Hooks != agents.HooksPlugin {
		t.Fatalf("precondition: the kind describes itself: %s %+v", k.Name(), k.Caps())
	}
	return k
}

// OpenCode's start argv (--prompt, a resume with --session, no registration on the command line), /exit with the
// popup's second Enter and the clear keys, `opencode run`/`acp`/`serve`/`api`, registered per start (nothing
// user-global), the plugin's token file as its transcript, the plugin hook transport, which acts on the hooks'
// answers, and its inbox (TestDeliver).
func TestKind(t *testing.T) {
	k := opencode(t, t.TempDir())
	if got := agents.ProjectConfigOf(k); got != "opencode.json" {
		t.Errorf("ProjectConfigOf = %q, want the manifest's project_config, opencode.json", got)
	}
	if got := agents.JobNoteOf(k); got != "You run in OpenCode, not in a sandbox: obor's extension enforces the role text's denials." {
		t.Errorf("JobNote = %q, want the extension/denial sentence", got)
	}
	write := func(name string, _ []byte) (string, error) { return "/state/" + name, nil }
	for _, c := range []struct {
		name string
		in   agents.Start
		want []string
	}{
		{"fresh, prompt: the fixed flags first", agents.Start{Kit: "/kit", Args: []string{"--log-level", "DEBUG"}, Prompt: "go"},
			[]string{"--standalone", "--log-level", "DEBUG", "--prompt", "go"}},
		{"the config's --auto: after the fixed flag", agents.Start{Kit: "/kit", Args: []string{"--auto"}, Prompt: "go"},
			[]string{"--standalone", "--auto", "--prompt", "go"}},
		{"fresh, no prompt, no args", agents.Start{Kit: "/kit"}, []string{"--standalone"}},
		{"a resume: --session, then its prompt", agents.Start{Kit: "/kit", Resume: "ses_1", Prompt: "go"},
			[]string{"--standalone", "--session", "ses_1", "--prompt", "go"}},
		{"a resume with no prompt", agents.Start{Kit: "/kit", Resume: "ses_1"},
			[]string{"--standalone", "--session", "ses_1"}},
		{"the model is no flag of the TUI: dropped (the env carries it)", agents.Start{Args: []string{"-m", "p/x",
			"--model=p/y", "--log-level", "DEBUG"}, Effort: "high"}, []string{"--standalone", "--log-level", "DEBUG"}},
		{"a fixed flag the args repeat is not doubled", agents.Start{Args: []string{"--standalone", "--model", "p/x", "--auto",
			"--log-level", "DEBUG"}, Prompt: "go"}, []string{"--standalone", "--auto", "--log-level", "DEBUG", "--prompt", "go"}},
	} {
		c.in.WriteState = write
		if l, err := agents.StartOf(k, c.in); err != nil || !slices.Equal(l.Args, c.want) {
			t.Errorf("%s: start = %q, %v; want %q", c.name, l.Args, err, c.want)
		}
	}
	if k.NotReady("Updated codex") != "" {
		t.Error("NotReady sees Codex's screen")
	}
	if s := k.Stop(); s.Quit != "/exit" || !s.SecondEnter || !slices.Equal(s.ClearInput, []string{"esc", "ctrl+u"}) || s.AfterEscape != nil ||
		!slices.Equal(s.Interrupt, []string{"esc", "esc"}) ||
		s.Dialog != nil {
		t.Errorf("Stop = %+v", s)
	}
	if h := k.Headless(); h.PrintFlag || !slices.Equal(h.Subcommands, []string{"run", "acp", "serve", "api"}) || !slices.Equal(h.Anywhere, []string{"run"}) ||
		!slices.Contains(h.ValueOpts, "--prompt") || h.RequiredFlag != "--standalone" ||
		!strings.Contains(h.RequiredWhy, "background service") || !slices.Equal(h.Except, []string{"--version", "--help", "-v", "-h"}) {
		t.Errorf("Headless = %+v", h)
	}
	if rel, ok := k.(agents.ClaimReleaser); !ok {
		t.Error("the kind answers no claim release")
	} else if released, warning := rel.ReleaseClaims(func(string) string { return "" }, []string{"ses-1"}); len(released) != 0 ||
		!strings.Contains(warning, "no opencode db path") {
		t.Errorf("ReleaseClaims with no db path = %q, %q; want none released and the missing path said", released, warning)
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	// nothing user-global; an old global entry and link are the user's to remove by hand.
	in, err := agents.InstallOf(k, "/kit", "", env(map[string]string{"HOME": "/h"}))
	if m := in.MCP; err != nil || m.Where != agents.PerStart || m.Path != "" || m.Entry != nil {
		t.Errorf("Install = %+v, %v: want per start, nothing user-global", in, err)
	}
	if how, reg, static := in.MCP.Lane([]string{"-m", "x"}, nil); !reg || static || !strings.Contains(how, "OPENCODE_CONFIG") ||
		!strings.Contains(how, "/kit/bin/obor mcp") || !strings.Contains(how, "plugin /kit/opencode") {
		t.Errorf("Lane = %q, %v, %v: want registered per start by the generated config", how, reg, static)
	}
	if got := k.Transcript(env(map[string]string{"HOME": "/h"}), "s1"); got != filepath.Join("/h", ".obor", "opencode", "s1.jsonl") {
		t.Errorf("Transcript = %q, want the plugin's token file", got)
	}
	if got := k.Transcript(env(map[string]string{}), "s1"); got != "" {
		t.Errorf("Transcript with no HOME = %q, want none", got)
	}
	if got, ok := k.LastTurn([]byte(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","error":{"message":"m","codex_error_info":"usage_limit_exceeded"}}}` + "\n")); ok { // its turns are not read (Caps.Status terminal below)
		t.Errorf("LastTurn = %+v, true; want none read", got)
	}
	if got, ok := k.Session([]byte(`{"type":"session_meta","payload":{"id":"x"}}` + "\n")); ok {
		t.Errorf("Session = %+v, true; want none read", got)
	}
	// parse the plugin's StopFailure details; the app tests exercise worker and role routing.
	at := time.Unix(1793361600, 0)
	for _, c := range []struct {
		name, err, details string
		want               time.Time
		limited            bool
	}{
		{"rate_limit with plugin error_details", "rate_limit", "You exceeded your current quota; resets at 6pm (provider.rate-limit)|1793365200", time.Unix(1793365200, 0), true},
		{"rate_limit naming a clock time: its next occurrence", "rate_limit", "resets at 6pm", time.Date(2026, 10, 30, 18, 0, 0, 0, time.UTC), true},
		{"rate_limit naming no time: limited, unknown reset", "rate_limit", "slow down", time.Time{}, true},
		{"billing_error", "billing_error", "budget spent (provider.budget-limit)", time.Time{}, false},
	} {
		at := at
		if c.name == "rate_limit naming a clock time: its next occurrence" {
			at = time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)
		}
		got, limited := k.Reset(c.err, c.details, at)
		if !got.Equal(c.want) || limited != c.limited {
			t.Errorf("%s: Reset = %v, %v; want %v, %v", c.name, got, limited, c.want, c.limited)
		}
	}
	if c := k.Caps(); c != (agents.Caps{Hooks: agents.HooksPlugin, AfterInterrupt: agents.AfterInterruptEmpty,
		WhileWorking: agents.WhileWorkingSteers, Inbox: true,
		HookAnswers: true, TypedPrompts: true, Resume: true, Transcript: true, DialogCall: true, NoInputCall: true,
		ModelArg: true, VersionVar: "OPENCODE_VERSION", Status: agents.StatusTerminal,
		Dialog: agents.Dialogs{Question: agents.DialogFacts{Digits: true, Text: true, Keyed: true}}}) {
		t.Errorf("Caps = %+v", c)
	}
	if !slices.Equal(k.Vars(), []string{kind.ModelVar, kind.ConfigVar, kind.SkillsVar, kind.ResumeVar}) {
		t.Errorf("Vars = %q", k.Vars())
	}
}

// The session's inbox: the record is the plugin's socket (InboxVar, set in its session-start hook's env; Claude's
// variables are none of it), and deliver posts to that socket. The line's shape and the records naming no socket are
// agents.DeliverInbox's (internal/agents).
func TestDeliver(t *testing.T) {
	k := opencode(t, t.TempDir())
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if r := k.InboxRecord(env(map[string]string{"CLAUDE_CODE_MESSAGING_SOCKET": "/s"})); r != nil {
		t.Errorf("InboxRecord of Claude's variables = %s, want none", r)
	}
	rec := k.InboxRecord(env(map[string]string{kind.InboxVar: "/h/.obor/opencode/s1.sock"}))
	if string(rec) != `{"OBOR_OPENCODE_INBOX":"/h/.obor/opencode/s1.sock"}` {
		t.Fatalf("InboxRecord = %s, want the plugin's socket", rec)
	}
	d, ok := k.Deliver("[obor other] hi", rec)
	if !ok || d.Typed || d.Socket != "/h/.obor/opencode/s1.sock" {
		t.Errorf("Deliver = %+v, %v; want the record's socket", d, ok)
	}
}

// The context of a token file's tail is its last line's tokens, the sum the plugin writes (a step's input + cache read
// + cache write), at the line's time; no line with a count, or a last one whose time does not parse, reads none.
func TestContext(t *testing.T) {
	k := opencode(t, t.TempDir())
	at := time.Date(2026, 11, 22, 10, 0, 5, 0, time.UTC)
	c, ok := k.Context([]byte(`{"type":"context","tokens":8007,"at":"2026-11-22T10:00:00.000Z"}
{"type":"context","tokens":11007,"at":"2026-11-22T10:00:05Z"}
{"other":"no count"}
`))
	if !ok || c.Tokens != 11007 || !c.At.Equal(at) || c.TTL != "" {
		t.Errorf("Context = %+v, %v; want 11007 at %v", c, ok, at)
	}
	for _, tail := range []string{"", `{"tokens":7}` + "\n", `{"tokens":7,"at":"soon"}` + "\n"} {
		if c, ok := k.Context([]byte(tail)); ok {
			t.Errorf("Context(%q) = %+v, true; want none", tail, c)
		}
	}
	// A token file's tail read through the kind's manifest, as the handoff reminder reads a session's transcript.
	file := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(file, []byte(`{"type":"context","tokens":11007,"at":"2026-11-22T10:00:05Z"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, ok := project.ContextOf(agents.WithPlugins([]agents.Kind{k}), kind.Name, file); !ok || c.Tokens != 11007 || !c.At.Equal(at) {
		t.Errorf("ContextOf = %+v, %v; want 11007 at %v", c, ok, at)
	}
}

// the type's model and the effort reach obor's plugin as OBOR_OPENCODE_MODEL
// <provider>/<model>#<effort>, the model being the type's --model/-m only: obor never guesses OpenCode's model, so a
// type without one unsets the variable (OpenCode's own choice stands, even when the user's files name a model) and an
// effort on it is refused, by the start and by the args check before it (agents.ArgsChecker). Without a kit the
// model is the only variable with a value: no config, no file, and the skills switch unset.
func TestStartEnvModelReachesThePlugin(t *testing.T) {
	k := opencode(t, t.TempDir())
	// The user's files name models; none may be read (Read is a trap).
	read := func(p string) ([]byte, error) {
		t.Errorf("the start read %s: obor never reads OpenCode's config or state", p)
		return []byte(`{"model":"cfg/m","recent":[{"providerID":"go","modelID":"ds"}]}`), nil
	}
	env := func(k string) string { return map[string]string{"HOME": "/h"}[k] }
	start := func(args []string, effort string) (string, bool, error) {
		l, err := agents.StartOf(k, agents.Start{Args: args, Effort: effort, Read: read, Env: env,
			WriteState: func(name string, _ []byte) (string, error) {
				t.Errorf("a start without a kit wrote %s", name)
				return "", nil
			}})
		v, set := l.Env[kind.ModelVar]
		if off, unset := l.Env[kind.SkillsVar]; err == nil && (!set || len(l.Env) != 3 || !unset || off != "" || l.Env[kind.ResumeVar] != "") {
			t.Errorf("start(%q, %q) env = %v: want %s, and %s and %s unset, nothing else", args, effort, l.Env, kind.ModelVar, kind.SkillsVar, kind.ResumeVar)
		}
		return v, set, err
	}
	if kind.ModelVar != "OBOR_OPENCODE_MODEL" {
		t.Errorf("ModelVar = %q: opencode/obor.js reads OBOR_OPENCODE_MODEL", kind.ModelVar)
	}
	if v, _, err := start([]string{"--auto", "--model", "p/m"}, "high"); err != nil || v != "p/m#high" {
		t.Errorf("args' model with effort: %q, %v", v, err)
	}
	if v, _, err := start([]string{"-m=p/m#low"}, "max"); err != nil || v != "p/m#max" {
		t.Errorf("the effort replaces the model's own variant: %q, %v", v, err)
	}
	if v, _, err := start([]string{"--model=p/m#low"}, ""); err != nil || v != "p/m#low" {
		t.Errorf("the model's own variant, no effort: %q, %v", v, err)
	}
	if v, _, err := start([]string{"--model", "p/m"}, ""); err != nil || v != "p/m" {
		t.Errorf("args' model, no effort: %q, %v", v, err)
	}
	if v, set, err := start([]string{"--auto"}, ""); err != nil || !set || v != "" {
		t.Errorf("no model, no effort: %q (set %v), %v; want the variable unset", v, set, err)
	}
	_, _, err := start([]string{"--auto"}, "high")
	if err == nil || !strings.Contains(err.Error(), "needs a model id") {
		t.Errorf("effort without --model: %v; want a refusal naming the missing model id", err)
	}
	if cerr := agents.CheckEffortOf(k, "", []string{"--auto"}, "high"); cerr == nil || !strings.Contains(cerr.Error(), "needs a model id") {
		t.Errorf("the args check without --model: %v; want the same refusal", cerr)
	}
	if cerr := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "high"); cerr != nil {
		t.Errorf("the args check with --model: %v", cerr)
	}
	if cerr := agents.CheckEffortOf(k, "", []string{"--auto"}, ""); cerr != nil {
		t.Errorf("the args check, no effort: %v", cerr)
	}
	if err := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "turbo"); err != nil {
		t.Errorf("a variant outside any list: %v; want it taken (OpenCode states its variants only inside its server)", err)
	}
	if got, _ := agents.EffortsOf(k, "", nil); got != nil {
		t.Errorf("EffortsOf = %q, want none: OpenCode answers no list", got)
	}
	if got := k.Efforts(); got != nil {
		t.Errorf("Efforts = %q, want none in the manifest", got)
	}
}

// OpenCode states a model's variants only inside its running server, so a variant cannot be checked: its warning
// names that, and the seeded deepseek model with a mistyped `hgh` passes unchecked (the model's default runs), not a
// refusal.
func TestEffortsUncheckedWarns(t *testing.T) {
	k := opencode(t, t.TempDir())
	const model = "opencode-go/deepseek-v4.1-flash"
	lister, ok := k.(agents.EffortLister)
	if !ok {
		t.Fatalf("precondition: the kind answers efforts")
	}
	list, ok := lister.EffortList(model, []string{"--model", model})
	if !ok || len(list.List) != 0 || list.Warning != "OpenCode states variants only inside its server" {
		t.Fatalf("efforts = %+v, ok = %v; want the unchecked warning and no list", list, ok)
	}
	old := agents.Log
	agents.Log = io.Discard
	err := agents.CheckEffortOf(k, model, []string{"--model", model}, "hgh")
	agents.Log = old
	if err != nil {
		t.Errorf("an unchecked variant refused: %v, want it passed", err)
	}
}

// a resume's env names the session in ResumeVar (the plugin's server process has no --session in its argv); a fresh
// start has the variable there as "" (unset: the pane's shell may hold an earlier resume's), and the manifest's vars
// name it so every other kind's start unsets it too.
func TestStartEnvNamesTheResumedSession(t *testing.T) {
	k := opencode(t, t.TempDir())
	if kind.ResumeVar != "OBOR_OPENCODE_RESUME" {
		t.Errorf("ResumeVar = %q: opencode/obor.js reads OBOR_OPENCODE_RESUME", kind.ResumeVar)
	}
	if !slices.Contains(k.Vars(), kind.ResumeVar) {
		t.Errorf("Vars %q lack %s: another kind's start would not unset it", k.Vars(), kind.ResumeVar)
	}
	start := func(resume string) agents.Launch {
		l, err := agents.StartOf(k, agents.Start{Args: []string{"--model", "p/m"}, Resume: resume, Prompt: "go"})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if v := start("ses_1").Env[kind.ResumeVar]; v != "ses_1" {
		t.Errorf("a resume: %s = %q, want ses_1", kind.ResumeVar, v)
	}
	if v, set := start("").Env[kind.ResumeVar]; !set || v != "" {
		t.Errorf("a fresh start: %s = %q (in the env: %v), want it there and empty (unset)", kind.ResumeVar, v, set)
	}
}

// a lane's start (StrictMCP: a worker, the drive agent) carries no inline config from the pane's shell: its env names
// OPENCODE_CONFIG_CONTENT empty, which the start unsets. A role's start (trimmed, not strict) names it not at all, so
// the pane's own value stands, and it is no registry var: another kind's start and a lead's leave it alone too.
func TestStartEnvClearsTheUserInlineConfig(t *testing.T) {
	k := opencode(t, t.TempDir())
	if kind.ConfigContentVar != "OPENCODE_CONFIG_CONTENT" {
		t.Errorf("ConfigContentVar = %q: OpenCode reads OPENCODE_CONFIG_CONTENT", kind.ConfigContentVar)
	}
	if slices.Contains(k.Vars(), kind.ConfigContentVar) {
		t.Errorf("Vars %q name %s: every start would unset it", k.Vars(), kind.ConfigContentVar)
	}
	start := func(strict bool) agents.Launch {
		l, err := agents.StartOf(k, agents.Start{Args: []string{"--model", "p/m"}, Prompt: "go", TrimUser: true,
			StrictMCP: strict})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	lane, role := start(true), start(false)
	if v, set := lane.Env[kind.ConfigContentVar]; !set || v != "" {
		t.Errorf("a lane's start: %s = %q (in the env: %v), want it there and empty (unset)", kind.ConfigContentVar, v, lane.Env)
	}
	if v, set := role.Env[kind.ConfigContentVar]; set || v != "" {
		t.Errorf("a role's start: %s = %q in %v, want it absent (the pane's own value stands)", kind.ConfigContentVar, v, role.Env)
	}
}

// a trimmed start (every agent but a lead) sets OpenCode's own switch for the Claude skill dirs; an untrimmed one
// has it in its env as "", which the start unsets (the pane's shell may hold an earlier, trimmed start's), and the
// manifest's vars name it so every other kind's start unsets it too. The argv is the same either way.
func TestStartEnvTrimsTheUserSkills(t *testing.T) {
	k := opencode(t, t.TempDir())
	if kind.SkillsVar != "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS" {
		t.Errorf("SkillsVar = %q: OpenCode reads OPENCODE_DISABLE_CLAUDE_CODE_SKILLS", kind.SkillsVar)
	}
	if !slices.Contains(k.Vars(), kind.SkillsVar) {
		t.Errorf("Vars %q lack %s: another kind's start would not unset it", k.Vars(), kind.SkillsVar)
	}
	start := func(trim bool) agents.Launch {
		l, err := agents.StartOf(k, agents.Start{Args: []string{"--model", "p/m"}, Prompt: "go", TrimUser: trim})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	trimmed, whole := start(true), start(false)
	if v := trimmed.Env[kind.SkillsVar]; v != "1" {
		t.Errorf("a trimmed start: %s = %q in %v, want 1", kind.SkillsVar, v, trimmed.Env)
	}
	if v, set := whole.Env[kind.SkillsVar]; !set || v != "" {
		t.Errorf("an untrimmed start: %s = %q (in the env: %v), want it there and empty (unset)", kind.SkillsVar, v, set)
	}
	if !slices.Equal(trimmed.Args, whole.Args) || !slices.Equal(whole.Args, []string{"--standalone", "--prompt", "go"}) {
		t.Errorf("argv %q (trimmed) and %q: want the same, no switch on the command line", trimmed.Args, whole.Args)
	}
}

// a start from a kit writes one generated config into the state dir, named by OPENCODE_CONFIG (a path, so the
// env line stays short): mcp.servers.obor runs the launching kit's `bin/obor mcp`, pinned, and plugins names the kit's
// plugin package dir; the model variable still rides along. A failed write is the start's error.
func TestStartEnvNamesTheGeneratedConfig(t *testing.T) {
	state := t.TempDir()
	k := opencode(t, state)
	written := map[string][]byte{}
	write := func(name string, data []byte) (string, error) {
		written[name] = data
		return "/p/.obor/state/" + name, nil
	}
	l, err := agents.StartOf(k, agents.Start{Kit: "/kit", Args: []string{"--model", "p/m"}, Effort: "high", WriteState: write})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[kind.ConfigFile] == nil {
		t.Fatalf("written %v: want the one generated config", written)
	}
	vars := l.Env
	if kind.ConfigVar != "OPENCODE_CONFIG" || vars[kind.ConfigVar] != "/p/.obor/state/opencode.json" || vars[kind.ModelVar] != "p/m#high" || len(vars) != 4 {
		t.Errorf("start env = %v: want OPENCODE_CONFIG=<the file> and the model", vars)
	}
	if !bytes.Equal(written[kind.ConfigFile], kind.Config("/kit")) {
		t.Errorf("written %s, want Config(/kit)", written[kind.ConfigFile])
	}
	var got struct {
		MCP struct {
			Servers map[string]struct {
				Type        string
				Command     []string
				Environment map[string]string
			}
		}
		Plugins []string
	}
	if err := json.Unmarshal(written[kind.ConfigFile], &got); err != nil {
		t.Fatalf("%v: %s", err, written[kind.ConfigFile])
	}
	o := got.MCP.Servers["obor"]
	if len(got.MCP.Servers) != 1 || o.Type != "local" || !slices.Equal(o.Command, []string{"/kit/bin/obor", "mcp"}) ||
		len(o.Environment) != 1 || o.Environment[agents.Pin] != "1" {
		t.Errorf("mcp.servers = %+v: want obor, the launching kit's bin/obor mcp, pinned", got.MCP.Servers)
	}
	if !slices.Equal(got.Plugins, []string{"file:///kit/opencode"}) {
		t.Errorf("plugins = %q: want the kit's plugin package dir", got.Plugins)
	}
	if _, err := agents.StartOf(k, agents.Start{Kit: "/kit", WriteState: func(string, []byte) (string, error) { return "", errors.New("disk full") }}); err == nil ||
		!strings.Contains(err.Error(), "disk full") {
		t.Errorf("a failed write: %v; want the start's error", err)
	}
	// no writer: the kind's state dir
	if l, err := agents.StartOf(k, agents.Start{Kit: "/kit"}); err != nil || l.Env[kind.ConfigVar] != filepath.Join(state, kind.ConfigFile) {
		t.Errorf("no writer: env %v, %v; want the config in the state dir", l.Env, err)
	}
}

// A lead's start (untrimmed) and a role agent's (trimmed) name the one generated config, obor's own, and a lane's
// (trimmed and strict) its own file per start dir, which a project's starts never write with different bytes. Each
// start's env names the file it wrote, and two starts in one dir name the same file.
func TestStartNamesOneFilePerContent(t *testing.T) {
	k := opencode(t, t.TempDir())
	xdg := t.TempDir()
	userFile := filepath.Join(xdg, "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(userFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userFile, []byte(`{"mcp": {"servers": {"mine": {"type": "local", "command": ["m"]}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(v string) string { return map[string]string{"XDG_CONFIG_HOME": xdg}[v] }
	type written struct {
		name, path string
		bytes      []byte
	}
	startOf := func(in agents.Start) written {
		t.Helper()
		var got written
		write := func(name string, data []byte) (string, error) {
			got = written{name: name, path: "/p/.obor/state/" + name, bytes: data}
			return got.path, nil
		}
		in.Kit, in.Env, in.WriteState = "/kit", env, write
		l, err := agents.StartOf(k, in)
		if err != nil {
			t.Fatal(err)
		}
		if l.Env[kind.ConfigVar] != got.path {
			t.Errorf("an env of %q, want the file's path %q", l.Env[kind.ConfigVar], got.path)
		}
		return got
	}
	lane := agents.Start{TrimUser: true, StrictMCP: true, Dir: "/lane/L-01"}
	lead, role, worker, again := startOf(agents.Start{}), startOf(agents.Start{TrimUser: true}), startOf(lane), startOf(lane)
	if lead.name != kind.ConfigFile || role.name != kind.ConfigFile || worker.name != kind.LaneConfigFile("/lane/L-01") {
		t.Errorf("lead wrote %q, role agent %q, worker %q; want %q, %q and %q", lead.name, role.name, worker.name,
			kind.ConfigFile, kind.ConfigFile, kind.LaneConfigFile("/lane/L-01"))
	}
	if !bytes.Equal(lead.bytes, role.bytes) {
		t.Errorf("a role agent's config differs from a lead's:\n%s\n%s", role.bytes, lead.bytes)
	}
	if bytes.Equal(role.bytes, worker.bytes) {
		t.Fatal("precondition: a lane's start changes its config")
	}
	if role.path == worker.path {
		t.Errorf("a role agent and a worker name one path %q", worker.path)
	}
	if again.name != worker.name || again.path != worker.path {
		t.Errorf("two lane starts name %q and %q: want one file", worker.path, again.path)
	}
}

// Two start dirs whose project configs define different MCP servers write two generated configs, one per dir: each
// start's env names its own, and each file keeps the user's server its own dir does not define (disabled), as the
// dir's project file covers it. One shared name would hand a start the other dir's config.
func TestLaneConfigPerStartDir(t *testing.T) {
	state := t.TempDir()
	k := opencode(t, state)
	xdg := t.TempDir()
	userFile := filepath.Join(xdg, "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(userFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userFile, []byte(`{"mcp": {"servers": {"a": {"type": "local", "command": ["a"]},`+
		` "b": {"type": "local", "command": ["b"]}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(v string) string { return map[string]string{"XDG_CONFIG_HOME": xdg}[v] }
	// dirA's project defines a, dirB's b: the server each covers stays out of that dir's file, the other is disabled
	// there.
	dirA, dirB := t.TempDir(), t.TempDir()
	for dir, server := range map[string]string{dirA: "a", dirB: "b"} {
		conf := `{"mcp": {"servers": {"` + server + `": {"type": "local", "command": ["` + server + `"]}}}}`
		if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(conf), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	servers := func(dir string) map[string]map[string]any {
		t.Helper()
		l, err := agents.StartOf(k, agents.Start{Kit: "/kit", Dir: dir, Env: env, TrimUser: true, StrictMCP: true})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(state, kind.LaneConfigFile(dir))
		if l.Env[kind.ConfigVar] != path {
			t.Errorf("the start in %s names %q, want %q", dir, l.Env[kind.ConfigVar], path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			MCP struct {
				Servers map[string]map[string]any `json:"servers"`
			} `json:"mcp"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return got.MCP.Servers
	}
	if kind.LaneConfigFile(dirA) == kind.LaneConfigFile(dirB) {
		t.Fatalf("two start dirs name one config %q", kind.LaneConfigFile(dirA))
	}
	a, b := servers(dirA), servers(dirB)
	if a["b"] == nil || a["b"]["disabled"] != true || a["a"] != nil {
		t.Errorf("%s's config mcp.servers = %v, want the user's b disabled and a left to the project's file", dirA, a)
	}
	if b["a"] == nil || b["a"]["disabled"] != true || b["b"] != nil {
		t.Errorf("%s's config mcp.servers = %v, want the user's a disabled and b left to the project's file", dirB, b)
	}
}

// config validate notes a project file (any of the four OpenCode reads) defining mcp.servers.obor, JSONC
// comments and trailing commas read, and one that does not parse; none for a clean project. Through the protocol
// (project-warnings) the kind reads the files of the dir itself.
func TestProjectWarnings(t *testing.T) {
	pc, ok := opencode(t, t.TempDir()).(agents.ProjectChecker)
	if !ok {
		t.Fatal("opencode reads no project file")
	}
	const jsonc = "{\n // mine\n \"mcp\": {\"servers\": {\"obor\": {\"type\": \"local\", \"command\": [\"x // y\"],},}, /* z */ },\n}\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"none", nil, nil},
		{"clean", map[string]string{"opencode.json": `{"model":"m","mcp":{"servers":{"mine":{}}}}`}, nil},
		{"obor in opencode.json", map[string]string{"opencode.json": `{"mcp":{"servers":{"obor":{}}}}`},
			[]string{"opencode.json: mcp.servers.obor"}},
		{"obor in .opencode/opencode.jsonc, comments and trailing commas", map[string]string{".opencode/opencode.jsonc": jsonc},
			[]string{".opencode/opencode.jsonc: mcp.servers.obor"}},
		{"does not parse", map[string]string{"opencode.jsonc": `{"mcp": `}, []string{"opencode.jsonc: does not parse"}},
	} {
		dir := t.TempDir()
		for rel, text := range c.files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got := pc.ProjectWarnings(dir, nil)
		if len(got) != len(c.want) {
			t.Errorf("%s: warnings %q, want %q", c.name, got, c.want)
			continue
		}
		for i := range got {
			if !strings.HasPrefix(got[i], c.want[i]) {
				t.Errorf("%s: warning %q, want %q…", c.name, got[i], c.want[i])
			}
		}
	}
	// a file there that cannot be read is a file that does not parse
	read := func(string) ([]byte, error) { return nil, fs.ErrPermission }
	if got := kind.ProjectWarnings("/p", read); len(got) != 4 || !strings.Contains(got[0], "does not parse") {
		t.Errorf("unreadable files: %q", got)
	}
}

// servers of a generated config.
func serversOf(doc map[string]any) map[string]any {
	mcp, _ := doc["mcp"].(map[string]any)
	s, _ := mcp["servers"].(map[string]any)
	return s
}

// a lead's start (not trimmed) and a role agent's (trimmed) write obor's own config unchanged, whatever the user's
// config holds.
func TestStartConfigIsOborsOwn(t *testing.T) {
	k := opencode(t, t.TempDir())
	xdg := t.TempDir()
	file := filepath.Join(xdg, "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"default_agent": "plan", "mcp": {"servers": {"herd": {"type": "local"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(v string) string { return map[string]string{"XDG_CONFIG_HOME": xdg, "HOME": "/nowhere"}[v] }
	for name, in := range map[string]agents.Start{"a lead's": {}, "a role agent's": {TrimUser: true}} {
		var b []byte
		in.Kit, in.Env = "/kit", env
		in.WriteState = func(name string, data []byte) (string, error) { b = data; return "/state/" + name, nil }
		if _, err := agents.StartOf(k, in); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, kind.Config("/kit")) {
			t.Errorf("%s config:\n%s\nwant obor's own:\n%s", name, b, kind.Config("/kit"))
		}
	}
}

// A start that runs no subagents (no_subagents: a worker, the owner's drive agent, the integrator) denies
// OpenCode's subagent tool in its generated config (OPENCODE_CONFIG): one permissions entry, the subagent
// action denied for every resource, beside obor's own entries. A start that runs them writes no permission
// entry, so a project's or the user's own setting for the tool stands. A resumed start behaves the same.
func TestStartNoSubagents(t *testing.T) {
	k := opencode(t, t.TempDir())
	start := func(in agents.Start) (string, map[string]any) {
		t.Helper()
		var name string
		var b []byte
		in.Kit = "/kit"
		in.WriteState = func(n string, data []byte) (string, error) { name, b = n, data; return "/state/" + n, nil }
		if _, err := agents.StartOf(k, in); err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return name, doc
	}
	deny := []any{map[string]any{"action": "subagent", "resource": "*", "effect": "deny"}}
	// precondition: a start that runs subagents (a lead's, a role agent's, a resumed one) writes no entry.
	for _, in := range []agents.Start{{}, {TrimUser: true}, {Resume: "ses_1"}} {
		if name, doc := start(in); doc["permissions"] != nil || doc["permission"] != nil || doc["tools"] != nil {
			t.Errorf("start %+v wrote %s with a permission entry (%v); want none", in, name, doc["permissions"])
		}
	}
	for _, c := range []struct {
		name string
		in   agents.Start
		file string
	}{
		{"an integrator's start denies the subagent tool", agents.Start{TrimUser: true, NoSubagents: true}, kind.NoSubagentsConfigFile},
		{"a worker's (lane) start denies it", agents.Start{TrimUser: true, StrictMCP: true, NoSubagents: true, Dir: "/lane/L-01"}, kind.LaneConfigFile("/lane/L-01")},
		{"a resumed start denies it the same", agents.Start{Resume: "ses_1", NoSubagents: true}, kind.NoSubagentsConfigFile},
	} {
		name, doc := start(c.in)
		if !reflect.DeepEqual(doc["permissions"], deny) {
			t.Errorf("%s: permissions = %v, want %v", c.name, doc["permissions"], deny)
		}
		if got := doc["plugins"]; !reflect.DeepEqual(got, []any{"file:///kit/opencode"}) {
			t.Errorf("%s: plugins = %v, want obor's plugin beside the deny", c.name, got)
		}
		if name != c.file {
			t.Errorf("%s: wrote %s, want %s", c.name, name, c.file)
		}
	}
}

// A lane's agent (a worker, the owner's drive agent) keeps the user's own MCP servers out of its context: the
// generated config holds each server of the user's that the project's own opencode.json(c) in the start dir does not
// define as the user's whole definition with disabled true (OpenCode ignores a bare one), obor's own server and plugin
// stay, and a user server named obor is obor's. A lead's start and a role agent's (trimmed, no lane) leave the user's
// servers to load.
func TestLaneStartDisablesTheUsersServers(t *testing.T) {
	k := opencode(t, t.TempDir())
	xdg := t.TempDir()
	userFile := filepath.Join(xdg, "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(userFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userFile, []byte(`{"mcp": {"servers": {
		"a": {"type": "local", "command": ["/u/a", "mcp"], "environment": {"A": "1"}},
		"b": {"type": "remote", "url": "https://user.example/mcp"},
		"obor": {"type": "local", "command": ["/u/obor", "mcp"]}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// the project's own config defines b, in its .opencode/ JSONC file
	project := t.TempDir()
	projectFile := filepath.Join(project, ".opencode", "opencode.jsonc")
	if err := os.MkdirAll(filepath.Dir(projectFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectFile, []byte(`{ // ours
		"mcp": {"servers": {"b": {"type": "remote", "url": "https://ours.example/mcp"},},},
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	env := func(v string) string { return map[string]string{"XDG_CONFIG_HOME": xdg, "HOME": "/nowhere"}[v] }
	start := func(in agents.Start) (map[string]any, []byte) {
		t.Helper()
		var b []byte
		in.Kit, in.Env, in.Dir = "/kit", env, project
		in.WriteState = func(name string, data []byte) (string, error) { b = data; return "/state/" + name, nil }
		if _, err := agents.StartOf(k, in); err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatalf("the generated config: %v: %s", err, b)
		}
		return doc, b
	}
	doc, _ := start(agents.Start{TrimUser: true, StrictMCP: true})
	s := serversOf(doc)
	a, _ := s["a"].(map[string]any)
	if want := map[string]any{"type": "local", "command": []any{"/u/a", "mcp"},
		"environment": map[string]any{"A": "1"}, "disabled": true}; !reflect.DeepEqual(a, want) {
		t.Errorf("a worker's mcp.servers.a = %v, want the user's whole definition with disabled: true: %v", a, want)
	}
	o, _ := s["obor"].(map[string]any)
	_, defined := s["b"]
	if defined || len(s) != 2 || !reflect.DeepEqual(o["command"], []any{"/kit/bin/obor", "mcp"}) ||
		!reflect.DeepEqual(o["environment"], map[string]any{agents.Pin: "1"}) || o["disabled"] != nil {
		t.Errorf("a worker's mcp.servers = %v: want a disabled and obor's own server, b the project's", s)
	}
	if want := []any{"file:///kit/opencode"}; !reflect.DeepEqual(doc["plugins"], want) {
		t.Errorf("a worker's plugins = %v, want %v", doc["plugins"], want)
	}
	if _, b := start(agents.Start{}); !bytes.Equal(b, kind.Config("/kit")) {
		t.Errorf("a lead's config:\n%s\nwant obor's own:\n%s", b, kind.Config("/kit"))
	}
	if _, b := start(agents.Start{TrimUser: true}); !bytes.Equal(b, kind.Config("/kit")) {
		t.Errorf("a role agent's config:\n%s\nwant obor's own:\n%s", b, kind.Config("/kit"))
	}
}

// Handle refuses a request of another version, a call the kind does not answer and a request that is no JSON, naming
// why.
func TestHandleRefuses(t *testing.T) {
	for _, c := range []struct {
		call, req, why string
	}{
		{"describe", `{"version":2}`, "request version 2"},
		{"mcp-lane", `{"version":1}`, `no call "mcp-lane"`},
		{"start", `hello`, "malformed request"},
	} {
		if out, err := kind.Handle(c.call, []byte(c.req)); out != nil || err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("Handle(%q, %s) = %q, %v; want no reply and %q", c.call, c.req, out, err, c.why)
		}
	}
}
