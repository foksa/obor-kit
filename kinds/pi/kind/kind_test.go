package kind_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/kinds/pi/kind"
)

// pi is the kind as obor's plugin package runs it (agents.Kind from the protocol's replies), answered in process by
// HandleReads: the same requests and replies as the binary's, without the exec, and stubList as pi's model list (a
// start reads it) and stubEfforts as its --help levels. stateDir: where a start's files would go.
func pi(t *testing.T, stateDir string) agents.Kind {
	t.Helper()
	return piWith(t, stateDir, func([]string, string) ([]byte, error) { return []byte(stubList), nil })
}

// piWith is pi with models as the kind's `pi --list-models` answer for its args and dir (a failed list run: an error).
func piWith(t *testing.T, stateDir string, models func(args []string, dir string) ([]byte, error)) agents.Kind {
	t.Helper()
	const cmd = "obor-kind-pi"
	plugin.Local[cmd] = kind.HandleReads(models, stubEfforts())
	t.Cleanup(func() { delete(plugin.Local, cmd) })
	k := agents.Plugins.Kind(kind.Name, cmd, stateDir)
	if k.Name() != kind.Name || k.Caps().Status != agents.StatusTerminal {
		t.Fatalf("precondition: the kind describes itself: %s %+v", k.Name(), k.Caps())
	}
	return k
}

// stubList is what the test's stub `pi --list-models` answers: pi's table (a provider, its model, then the row's
// columns), the ids the start rows name.
const stubList = "provider      model                    context  max-out  thinking  images\n" +
	"anthropic     claude-sonnet-5-5         1M       128K     yes       yes\n" +
	"anthropic     claude-haiku-4-5          200K     64K      yes       yes\n" +
	"p             m                        128K     64K      yes       yes\n"

// stubIds is stubList's ids as a start's refusal names them.
const stubIds = "anthropic/claude-sonnet-5-5, anthropic/claude-haiku-4-5, p/m"

// stubEfforts is the pi --help levels the in-process kind answers in tests.
func stubEfforts() func() agents.EffortList {
	return func() agents.EffortList {
		return agents.EffortList{List: []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}, Source: "pi --help"}
	}
}

// The manifest: obor's hooks through pi's extension, acting on their answers, a resume and a session obor names for a
// fresh start, the model as a required provider/id, the session's inbox (the extension's socket, recorded from
// InboxVar), the terminal's status, the session JSONL as the source of its chat rows, the input area's rule (Chrome),
// /quit with
// one Enter and Ctrl+U, every pi run from a tool headless but the forms that run no agent, -p/--print and --mode and
// the config-writing subcommands denied, the multi-letter short options read whole, the default session dir's JSONL
// under HOME, and obor's MCP server registered per start by the extension.
func TestManifest(t *testing.T) {
	k := pi(t, t.TempDir())
	if c := k.Caps(); c != (agents.Caps{Hooks: agents.HooksPlugin, AfterInterrupt: agents.AfterInterruptEmpty,
		WhileWorking: agents.WhileWorkingSteers, Inbox: true,
		HookAnswers: true, TypedPrompts: true, Resume: true, NamedSession: true, Transcript: true, Messages: true,
		Chrome: true, ModelArg: true, Status: agents.StatusTerminal}) {
		t.Errorf("Caps = %+v", c)
	}
	if got := k.Efforts(); got != nil {
		t.Errorf("Efforts = %q, want none in the manifest (pi --help states them)", got)
	}
	if s := k.Stop(); s.Quit != "/quit" || s.SecondEnter || !slices.Equal(s.ClearInput, []string{"ctrl+u"}) ||
		s.AfterEscape != nil || s.Dialog != nil {
		t.Errorf("Stop = %+v", s)
	}
	h := k.Headless()
	if !h.PrintFlag || !slices.Equal(h.Subcommands, []string{"install", "remove", "uninstall", "update", "config", "auth", "mcp"}) ||
		!slices.Contains(h.ValueOpts, "--mode") || !slices.Equal(h.Flags, []string{"--mode"}) || len(h.Anywhere) != 0 ||
		!slices.Equal(h.ShortOpts, []string{"-nt", "-nbt", "-xt", "-ne", "-ns", "-np", "-nc", "-na"}) ||
		!h.Always || !slices.Equal(h.Except, []string{"--help", "-h", "--version", "-v", "--list-models", "--export", "list"}) {
		t.Errorf("Headless = %+v", h)
	}
	env := func(m map[string]string) func(string) string { return func(v string) string { return m[v] } }
	if got := k.Transcript(env(map[string]string{"HOME": "/h"}), "01a2"); got != filepath.Join("/h", ".pi", "agent", "sessions", "*", "*_01a2.jsonl") {
		t.Errorf("Transcript = %q, want pi's session JSONL", got)
	}
	if got := k.Transcript(env(map[string]string{}), "s1"); got != "" {
		t.Errorf("Transcript with no HOME = %q, want none", got)
	}
	if !slices.Equal(k.Vars(), []string{kind.ResumeVar}) {
		t.Errorf("Vars = %q", k.Vars())
	}
	if got := agents.JobNoteOf(k); got != "You run in pi, not in a sandbox: obor's extension enforces the role text's denials." {
		t.Errorf("JobNote = %q, want the extension/denial sentence", got)
	}
	in, err := agents.InstallOf(k, "/kit", "", env(map[string]string{"HOME": "/h"}))
	if m := in.MCP; err != nil || m.Where != agents.PerStart || m.Path != "" || m.Entry != nil {
		t.Errorf("Install = %+v, %v: want per start, nothing user-global", in, err)
	}
	if how, reg, static := in.MCP.Lane([]string{"--model", "p/m"}, nil); !reg || static ||
		!strings.Contains(how, "/kit/pi/obor.js") || !strings.Contains(how, "/kit/bin/obor mcp") {
		t.Errorf("Lane = %q, %v, %v: want registered per start by the extension", how, reg, static)
	}
	if r := k.InboxRecord(env(map[string]string{"OBOR_PI_INBOX": "/h/.obor/pi/s1.sock"})); string(r) != `{"OBOR_PI_INBOX":"/h/.obor/pi/s1.sock"}` {
		t.Errorf("InboxRecord = %s, want the extension's socket", r)
	}
}

// start: --approve, -e {kit}/pi/obor.js, then --model <provider/id> and --thinking <effort>, --name <name> when the
// start names one, --session-id <id> when the start names a session (obor's on a fresh start) or a resume (never
// --session, which exits on an id with no file and asks to fork one made elsewhere), and `--` <prompt>; the type's
// args' --model/-m, --thinking and --name are replaced by those (the start's name yields to the args'). A model id's
// `:level` is the effort when the start names none and the suffix is one of pi's levels; any other suffix is part of
// the id. A session flag in the args (--continue/-c, --resume/-r, --session, --session-id, --fork, --no-session, word
// or =) is refused, since the start owns them; --session-dir is not one and passes. The resumed id reaches the
// extension as OBOR_PI_RESUME (empty, unset, on a fresh start with or without a session id). A model without its
// provider, an effort without a model, and an effort pi does not take are refused.
func TestStart(t *testing.T) {
	k := pi(t, t.TempDir())
	write := func(name string, _ []byte) (string, error) { return "/state/" + name, nil }
	for _, c := range []struct {
		name string
		in   agents.Start
		want []string
	}{
		{"fresh, prompt: --approve, -e, model, then -- and the prompt",
			agents.Start{Kit: "/kit", Args: []string{"--model", "anthropic/claude-sonnet-5-5"}, Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "anthropic/claude-sonnet-5-5", "--", "go"}},
		{"a resume: --session-id before --, its prompt after",
			agents.Start{Kit: "/kit", Args: []string{"--model", "anthropic/claude-sonnet-5-5"}, Resume: "01a2", Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "anthropic/claude-sonnet-5-5", "--session-id", "01a2",
				"--", "go"}},
		{"a fresh start with obor's id: --session-id before --",
			agents.Start{Kit: "/kit", Args: []string{"--model", "anthropic/claude-sonnet-5-5"}, Session: "01a3", Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "anthropic/claude-sonnet-5-5", "--session-id", "01a3",
				"--", "go"}},
		{"the effort: --thinking", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m"}, Effort: "low",
			Prompt: "go"}, []string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--thinking", "low", "--", "go"}},
		{"a model id's level is the effort: the model without it, the level as --thinking",
			agents.Start{Kit: "/kit", Args: []string{"--model", "anthropic/x:high"}, Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "anthropic/x", "--thinking", "high", "--", "go"}},
		{"a suffix that is not a level is part of the id: `:0` stays, no --thinking",
			agents.Start{Kit: "/kit", Args: []string{"--model", "amazon-bedrock/anthropic.claude-v1:0"}, Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "amazon-bedrock/anthropic.claude-v1:0", "--", "go"}},
		{"a level after a suffix that is not one: the last suffix is the level, the earlier colon part of the model",
			agents.Start{Kit: "/kit", Args: []string{"--model", "amazon-bedrock/anthropic.claude-v1:0:high"}, Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "amazon-bedrock/anthropic.claude-v1:0",
				"--thinking", "high", "--", "go"}},
		{"a model id with a non-level suffix is verbatim", agents.Start{Kit: "/kit",
			Args: []string{"--model", "ollama/qwen3:8b"}, Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "ollama/qwen3:8b", "--", "go"}},
		{"the start's effort replaces the model id's level",
			agents.Start{Kit: "/kit", Args: []string{"--model", "p/m:high"}, Effort: "low"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--thinking", "low"}},
		{"the args' --thinking replaces the model id's level",
			agents.Start{Kit: "/kit", Args: []string{"--model", "p/m:high", "--thinking", "minimal"}},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--thinking", "minimal"}},
		{"the name: --name before the prompt", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m"},
			Name: "obor-kit pj-l-04", Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--name", "obor-kit pj-l-04", "--", "go"}},
		{"the args' --name is the start's", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m", "--name", "mine"},
			Name: "obor-kit ob-lead"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--name", "mine", "--model", "p/m"}},
		{"the args' --thinking is the effort when the start names none",
			agents.Start{Kit: "/kit", Args: []string{"--model=p/m", "--thinking=high"}},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--thinking", "high"}},
		{"the start's effort replaces the args'", agents.Start{Kit: "/kit", Args: []string{"-m", "p/m", "--thinking", "high"},
			Effort: "max"}, []string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--thinking", "max"}},
		{"a fixed flag the args repeat is not doubled",
			agents.Start{Kit: "/kit", Args: []string{"--approve", "--model", "p/m"}, Prompt: "go"},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m", "--", "go"}},
		{"no prompt: no --", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m"}},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--model", "p/m"}},
		{"no kit: no extension to load", agents.Start{Args: []string{"--model", "p/m"}, Prompt: "go"},
			[]string{"--approve", "--model", "p/m", "--", "go"}},
		{"--session-dir is not a session flag: it passes",
			agents.Start{Kit: "/kit", Args: []string{"--session-dir", "/tmp/s", "--model", "p/m"}},
			[]string{"--approve", "-e", "/kit/pi/obor.js", "--session-dir", "/tmp/s", "--model", "p/m"}},
	} {
		c.in.WriteState = write
		l, err := agents.StartOf(k, c.in)
		if err != nil || !slices.Equal(l.Args, c.want) {
			t.Errorf("%s: start = %q, %v; want %q", c.name, l.Args, err, c.want)
		}
	}
	for _, c := range []struct {
		name string
		in   agents.Start
		why  string
	}{
		{"a model without its provider", agents.Start{Kit: "/kit", Args: []string{"--model", "claude-sonnet-5-5"}},
			"names no provider"},
		{"an effort without a model", agents.Start{Kit: "/kit", Effort: "high"}, "needs a model id"},
		{"an effort pi does not take", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m"}, Effort: "turbo"},
			"is not one of the efforts pi --help lists"},
		{"a session flag, word form", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m", "-c"}},
			"arg -c selects pi's session"},
		{"a session flag, = form", agents.Start{Kit: "/kit", Args: []string{"--model", "p/m", "--session=01a2"}},
			"arg --session selects pi's session"},
	} {
		if _, err := agents.StartOf(k, c.in); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v; want %q", c.name, err, c.why)
		}
	}
	start := func(in agents.Start) agents.Launch {
		t.Helper()
		in.Kit, in.Args = "/kit", []string{"--model", "p/m"}
		l, err := agents.StartOf(k, in)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if v := start(agents.Start{Resume: "01a2"}).Env[kind.ResumeVar]; v != "01a2" {
		t.Errorf("a resume: %s = %q, want 01a2", kind.ResumeVar, v)
	}
	if v, set := start(agents.Start{}).Env[kind.ResumeVar]; !set || v != "" {
		t.Errorf("a fresh start: %s = %q (in the env: %v), want it there and empty (unset)", kind.ResumeVar, v, set)
	}
	if v, set := start(agents.Start{Session: "01a3"}).Env[kind.ResumeVar]; !set || v != "" {
		t.Errorf("a fresh start with obor's id: %s = %q (in the env: %v), want it there and empty (unset)",
			kind.ResumeVar, v, set)
	}
}

// The args check reads the manifest's efforts and the start's own model rule, as obor config validate and dispatch
// refuse a start before it runs.
func TestStartEffortCheck(t *testing.T) {
	k := pi(t, t.TempDir())
	if err := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "xhigh"); err != nil {
		t.Errorf("the args check with a model: %v", err)
	}
	if err := agents.CheckEffortOf(k, "", []string{}, "high"); err == nil || !strings.Contains(err.Error(), "needs a model id") {
		t.Errorf("the args check without a model: %v; want the start's refusal", err)
	}
	if err := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "turbo"); err == nil ||
		!strings.Contains(err.Error(), `effort "turbo" is not one of the efforts pi --help lists`) {
		t.Errorf("an effort not among pi's: %v; want a refusal", err)
	}
}

// stubHelp is what the test's stub `pi --help` answers: its --thinking line and levels.
const stubHelp = "Usage: pi [options]\n" +
	"  --thinking <level>             Set thinking level: off, minimal, low, medium, high, xhigh, max\n" +
	"  --extension, -e <path>         Load an extension file\n"

// piCLI is pi answered by the kind's own Handle (the real --help read) with a stub `pi` on PATH whose --help answers
// help on stdout, under a temp HOME its cache goes to.
func piCLI(t *testing.T, help string) agents.Kind {
	t.Helper()
	return piCLIHelp(t, help, false)
}

// piCLIHelp is piCLI with the stub's --help listing on stdout, or on stderr when helpStderr is set.
func piCLIHelp(t *testing.T, help string, helpStderr bool) agents.Kind {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\ncat <<'EOF'\n" + help + "EOF\n"
	if helpStderr {
		script = "#!/bin/sh\ncat >&2 <<'EOF'\n" + help + "EOF\n"
	}
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	const cmd = "obor-kind-pi"
	plugin.Local[cmd] = kind.Handle
	t.Cleanup(func() { delete(plugin.Local, cmd) })
	k := agents.Plugins.Kind(kind.Name, cmd, t.TempDir())
	if k.Name() != kind.Name || k.Caps().Status != agents.StatusTerminal {
		t.Fatalf("precondition: the kind describes itself: %s %+v", k.Name(), k.Caps())
	}
	return k
}

// The efforts come from `pi --help` (the stub's line, its stream unverified): the manifest names none, the call reads
// the line on either stream, a level in it passes and one outside it is refused naming the list and where it was read.
func TestEfforts(t *testing.T) {
	for _, c := range []struct {
		name       string
		helpStderr bool
	}{
		{"the help on stdout", false},
		{"the help on stderr", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := piCLIHelp(t, stubHelp, c.helpStderr)
			want := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
			if got, _ := agents.EffortsOf(k, "", nil); !slices.Equal(got, want) {
				t.Errorf("EffortsOf = %q, want the --help line's %q", got, want)
			}
			if err := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "xhigh"); err != nil {
				t.Errorf("a level the --help line lists: %v", err)
			}
			got := `effort "turbo" is not one of the efforts pi --help lists (off, minimal, low, medium, high, xhigh, max)`
			if err := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "turbo"); err == nil || err.Error() != got {
				t.Errorf("a level the --help line lacks: %v, want %q", err, got)
			}
		})
	}
}

// An unreadable `pi --help` (no --thinking line) is no list: its warning names why, and the effort goes to the CLI
// unchecked, never a refusal.
func TestEffortsUnreadable(t *testing.T) {
	k := piCLI(t, "Usage: pi [options]\n  --extension, -e <path>  Load an extension file\n")
	lister, ok := k.(agents.EffortLister)
	if !ok {
		t.Fatalf("precondition: the kind answers efforts")
	}
	list, ok := lister.EffortList("", []string{"--model", "p/m"})
	if !ok || len(list.List) != 0 ||
		!strings.Contains(list.Warning, "could not read the efforts pi takes (--help names no --thinking list)") {
		t.Fatalf("efforts = %+v, ok = %v; want a warning naming the unreadable --help and no list", list, ok)
	}
	old := agents.Log
	agents.Log = io.Discard
	err := agents.CheckEffortOf(k, "", []string{"--model", "p/m"}, "turbo")
	agents.Log = old
	if err != nil {
		t.Errorf("an unreadable --help refused turbo: %v, want it passed unchecked", err)
	}
}

// startReply is a start's protocol reply: its argv, its error and the lines it warns with.
type startReply struct {
	Args     []string `json:"args"`
	Error    string   `json:"error"`
	Warnings []string `json:"warnings"`
}

// startCall is one start as the protocol answers it over handle, with env and start's fields.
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

// stubPi puts a `pi` on PATH whose `--list-models` prints out (code 0) or fails with code and an error line on stderr,
// and reports whether it ran: a marker file it appends to on every run.
func stubPi(t *testing.T, out string, code int) (ran func() bool) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	body := "#!/bin/sh\nprintf x >> " + marker + "\n"
	if code == 0 {
		body += "cat <<'EOF'\n" + out + "EOF\n"
	} else {
		body += "echo 'pi: no model catalog' >&2\nexit " + fmt.Sprint(code) + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	return func() bool {
		b, err := os.ReadFile(marker)
		return err == nil && len(b) > 0
	}
}

// A start's check reads pi's model list run with the type's args and the selected model in the start's dir: pi binds an
// --api-key to the provider the model names and lists no model that key makes available without one, so a key's model
// is no warning, a model in no list is one warning and the start's argv stays as it is (pi is the authority), and no
// warning holds an arg value.
func TestStartModelCheck(t *testing.T) {
	const key = "sk-test-4f9c"
	const baseList = "provider  model  context  max-out  thinking  images\n" +
		"p         m      128K     64K      yes       yes\n"
	const keyList = baseList + "anthropic  claude-sonnet-5-5  1M  128K  yes  yes\n"
	// list is pi's rule: an --api-key binds to the provider the --model names, and a list without a --model adds no
	// provider its key makes available.
	list := func(args []string) []byte {
		i := slices.Index(args, "--model")
		if i+1 < len(args) && slices.Contains(args, key) && strings.HasPrefix(args[i+1], "anthropic/") {
			return []byte(keyList)
		}
		return []byte(baseList)
	}
	if out := list([]string{"--api-key", key}); strings.Contains(string(out), "anthropic") {
		t.Fatalf("precondition: the stub lists the key's provider without a --model, which pi does not: %q", out)
	}
	var gotArgs []string
	var gotDir string
	handle := kind.HandleReads(func(args []string, dir string) ([]byte, error) {
		gotArgs, gotDir = args, dir
		return list(args), nil
	}, stubEfforts())
	dir := t.TempDir()
	r := startCall(t, handle, map[string]string{}, map[string]any{
		"dir": dir, "args": []string{"--api-key", key, "--model", "anthropic/claude-sonnet-5-5"}, "prompt": "go"})
	wantArgs := []string{"--approve", "--api-key", key, "--model", "anthropic/claude-sonnet-5-5", "--", "go"}
	if r.Error != "" || len(r.Warnings) != 0 || !slices.Equal(r.Args, wantArgs) {
		t.Errorf("a model an --api-key arg lists: %+v; want the start with no warning", r)
	}
	if !slices.Equal(gotArgs, []string{"--api-key", key, "--model", "anthropic/claude-sonnet-5-5"}) || gotDir != dir {
		t.Errorf("the list ran with %q in %q; want the type's args and the start's model in the start's dir", gotArgs, gotDir)
	}
	const otherKey = "sk-test-8a1b"
	r = startCall(t, handle, map[string]string{}, map[string]any{
		"dir": dir, "args": []string{"--api-key", otherKey, "--model", "anthropic/claude-9-bogus"}, "prompt": "go"})
	want := "WARN model anthropic/claude-9-bogus is not in pi --list-models (the live list: p/m" +
		"; models.<name>.id names a provider/id the list shows)"
	if r.Error != "" || !slices.Equal(r.Warnings, []string{want}) {
		t.Errorf("an unlisted model: %+v; want one warning %q", r, want)
	}
	if !slices.Equal(r.Args, []string{"--approve", "--api-key", otherKey, "--model", "anthropic/claude-9-bogus", "--", "go"}) {
		t.Errorf("an unlisted model changed the start's argv: %q", r.Args)
	}
	for _, w := range r.Warnings {
		if strings.Contains(w, otherKey) {
			t.Errorf("a warning holds the --api-key value: %q", w)
		}
	}
}

// The list runs as the launch trusts the project: `pi --approve --list-models …`, so a provider a project extension
// registers is listed too and the launch's own model is no false warning.
func TestStartModelListTrustsProject(t *testing.T) {
	dir := t.TempDir()
	argvFile := filepath.Join(dir, "argv")
	body := "#!/bin/sh\nprintf '%s\\n' \"$*\" > " + argvFile + "\ncat <<'EOF'\n" + stubList + "EOF\n"
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	r := startCall(t, kind.Handle, map[string]string{"HOME": t.TempDir()}, map[string]any{
		"args": []string{"--model", "anthropic/claude-sonnet-5-5"}})
	b, err := os.ReadFile(argvFile)
	if err != nil {
		t.Fatalf("precondition: the start ran the stub pi: %v", err)
	}
	if got, want := strings.Fields(string(b)), []string{"--approve", "--list-models", "--model", "anthropic/claude-sonnet-5-5"}; !slices.Equal(got, want) {
		t.Errorf("the list ran as %q; want %q", got, want)
	}
	if r.Error != "" || len(r.Warnings) != 0 {
		t.Errorf("start = %+v; want no warning (the list holds the model)", r)
	}
}

// A check start (the effort check, obor setup mcp --model's) runs no list: a check reads no CLI live data that runs
// project code, and pi's list with --approve loads the project's extensions. A real launch reads the list.
func TestStartCheckRunsNoList(t *testing.T) {
	called := false
	handle := kind.HandleReads(func(args []string, dir string) ([]byte, error) {
		called = true
		return []byte(stubList), nil
	}, stubEfforts())
	r := startCall(t, handle, map[string]string{"HOME": t.TempDir()}, map[string]any{
		"args": []string{"--model", "not/listed"}, "effort": "low", "check": true})
	if r.Error != "" || !slices.Contains(r.Args, "--model") || len(r.Warnings) != 0 {
		t.Errorf("the effort check = %+v; want the start's argv and no warning", r)
	}
	dir := t.TempDir()
	r = startCall(t, handle, map[string]string{"HOME": t.TempDir()}, map[string]any{
		"args": []string{"--model", "not/listed"}, "dir": dir, "check": true})
	if r.Error != "" || !slices.Contains(r.Args, "--model") || len(r.Warnings) != 0 {
		t.Errorf("the mcp check = %+v; want the start's argv and no warning", r)
	}
	if called {
		t.Error("a check start ran the model list; want none")
	}
}

// The cached list is the start's key alone: a list another configuration's args, dir or model made is not read.
func TestStartModelCacheKeyed(t *testing.T) {
	const args = "--api-key"
	const model = "anthropic/claude-sonnet-5-5"
	home, dir, other := t.TempDir(), t.TempDir(), t.TempDir()
	mine := kind.ModelsCache(home, dir, []string{args, "this-key"}, model)
	theirFiles := []string{
		kind.ModelsCache(home, dir, []string{args, "other-key"}, model),
		kind.ModelsCache(home, other, []string{args, "this-key"}, model),
		kind.ModelsCache(home, dir, []string{args, "this-key"}, "p/m"),
	}
	for _, p := range theirFiles {
		if p == mine {
			t.Fatalf("precondition: two configurations share one cache path %q", p)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(stubList), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stubPi(t, "", 1) // the live list fails: only this start's cached list may stand in
	r := startCall(t, kind.Handle, map[string]string{"HOME": home}, map[string]any{
		"dir": dir, "args": []string{args, "this-key", "--model", model}})
	want := "WARN pi --list-models: exit 1: pi: no model catalog and no cached list in " + mine +
		": the start's model is unchecked"
	if r.Error != "" || !slices.Equal(r.Warnings, []string{want}) {
		t.Errorf("reply %+v, want the start with %q: another configuration's cache is not this start's", r, want)
	}
}

// A warning holds no argument's value: the list's own failure line may echo one (--api-key's key).
func TestStartModelWarningRedactsArgs(t *testing.T) {
	dir := t.TempDir()
	body := "#!/bin/sh\nprintf '%s\\n' \"$*\" >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, kind.Name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	const key = "sk-secret-7d3e"
	r := startCall(t, kind.Handle, map[string]string{"HOME": t.TempDir()}, map[string]any{
		"args": []string{"--api-key", key, "--model", "anthropic/claude-sonnet-5-5"}})
	if r.Error != "" || len(r.Warnings) != 1 {
		t.Fatalf("a failed list: %+v; want a warning and a start", r)
	}
	if w := r.Warnings[0]; strings.Contains(w, key) || !strings.Contains(w, "…") {
		t.Errorf("a warning of a failure that echoed the args: %q; want the value redacted", w)
	}
	if !slices.Contains(r.Args, key) {
		t.Errorf("the start's argv dropped the --api-key value: %q", r.Args)
	}
}

// cachePi is the model cache's path under home for a start with no dir, no args and model, written with text when that
// is not "".
func cachePi(t *testing.T, home, model, text string) string {
	t.Helper()
	p := kind.ModelsCache(home, "", nil, model)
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

// The list check falls back to its key's last good list: a failed run checks the cached list and warns, an empty answer
// is no list and keeps the cache, a failed run with no list starts unchecked with a WARN, a cached list still warns
// about an unlisted id, and a first start keeps a live answer as the cached list under the start's HOME.
func TestStartModelCache(t *testing.T) {
	cases := []struct {
		name     string
		live     string // code 0 with this output; code 1 when failure is set
		failure  bool
		cached   string
		model    string
		wantWarn []string // "{cache}" the cache's path
	}{
		{"a live list is cached", stubList, false, "", "anthropic/claude-sonnet-5-5", nil},
		{"a failed run checks the cached list and warns", "", true, stubList, "anthropic/claude-sonnet-5-5",
			[]string{"WARN pi --list-models: exit 1: pi: no model catalog: the start checks the cached list in {cache}"}},
		{"an empty answer is no list and keeps the cache", "", false, stubList, "anthropic/claude-sonnet-5-5",
			[]string{"WARN pi --list-models: no model listed: the start checks the cached list in {cache}"}},
		{"a failed run with no list starts unchecked", "", true, "", "anthropic/claude-sonnet-5-5",
			[]string{"WARN pi --list-models: exit 1: pi: no model catalog and no cached list in {cache}: the start's model is unchecked"}},
		{"a cached list still warns about an unlisted id", "", true, stubList, "anthropic/claude-9-bogus",
			[]string{"WARN pi --list-models: exit 1: pi: no model catalog: the start checks the cached list in {cache}",
				"WARN model anthropic/claude-9-bogus is not in pi --list-models (the cached list in {cache}: " + stubIds +
					"; models.<name>.id names a provider/id the list shows)"}},
	}
	for _, c := range cases {
		home := t.TempDir()
		p := cachePi(t, home, c.model, c.cached)
		code := 0
		if c.failure {
			code = 1
		}
		ran := stubPi(t, c.live, code)
		r := startCall(t, kind.Handle, map[string]string{"HOME": home}, map[string]any{"args": []string{"--model", c.model}})
		if !ran() {
			t.Fatalf("%s: precondition: the start ran the stub pi", c.name)
		}
		if r.Error != "" || !slices.Contains(r.Args, c.model) {
			t.Errorf("%s: reply %+v, want a start of %s", c.name, r, c.model)
		}
		var want []string
		for _, w := range c.wantWarn {
			want = append(want, strings.ReplaceAll(w, "{cache}", p))
		}
		if !slices.Equal(r.Warnings, want) {
			t.Errorf("%s: warnings %q, want %q", c.name, r.Warnings, want)
		}
		wrote := c.name == "a live list is cached"
		kept := c.cached
		if wrote {
			kept = stubList
		}
		b, err := os.ReadFile(p)
		missing := err != nil && os.IsNotExist(err) && kept == ""
		if !missing && (err != nil || string(b) != kept) {
			t.Errorf("%s: the cache at %s holds %q, %v; want %q", c.name, p, b, err, kept)
		}
	}
}

// The session header the transcript begins with names the session, its cwd and when it started.
func TestSession(t *testing.T) {
	k := pi(t, t.TempDir())
	at := time.Date(2026, 11, 28, 11, 0, 0, 0, time.UTC)
	first := `{"type":"session","version":3,"id":"01a2","timestamp":"2026-11-28T11:00:00.000Z","cwd":"/repo"}`
	if s, ok := k.Session([]byte(first)); !ok || s.ID != "01a2" || s.Cwd != "/repo" || !s.Started.Equal(at) {
		t.Errorf("Session = %+v, %v; want 01a2 in /repo at %v", s, ok, at)
	}
	for _, bad := range []string{"", `{}`, `{"type":"message","id":"x"}`, "not json"} {
		if s, ok := k.Session([]byte(bad)); ok {
			t.Errorf("Session(%q) = %+v, true; want none", bad, s)
		}
	}
}

// sessionTail is a session's lines: the header, a user message, two assistant messages (the second ends with a tool
// use) and a tool result; the last assistant message's usage is 10 + 200 + 30 tokens.
const sessionTail = `{"type":"session","version":3,"id":"01a2","timestamp":"2026-11-28T11:00:00.000Z","cwd":"/repo"}
{"type":"message","id":"u1","parentId":null,"timestamp":"2026-11-28T11:00:01.000Z","message":{"role":"user","content":"hi","timestamp":1795940401000}}
{"type":"message","id":"a1","parentId":"u1","timestamp":"2026-11-28T11:00:02.000Z","message":{"role":"assistant","content":[{"type":"text","text":"Hi!"}],"provider":"anthropic","model":"claude-sonnet-5-5","usage":{"input":4,"cacheRead":100,"cacheWrite":20,"output":8,"totalTokens":132},"stopReason":"stop","timestamp":1795940402000}}
{"type":"message","id":"a2","parentId":"a1","timestamp":"2026-11-28T11:00:03.000Z","message":{"role":"assistant","content":[],"provider":"anthropic","model":"claude-sonnet-5-5","usage":{"input":10,"cacheRead":200,"cacheWrite":30,"output":5,"totalTokens":245},"stopReason":"toolUse","timestamp":1795940403000}}
{"type":"message","id":"t1","parentId":"a2","timestamp":"2026-11-28T11:00:04.000Z","message":{"role":"toolResult","toolCallId":"call_1","toolName":"bash","content":[{"type":"text","text":"ok"}],"isError":false,"timestamp":1795940404000}}
`

// The last turn is the tail's last assistant message: its id, ended, no error for a normal stop, and its reset only
// for a limit's error text (Codex's "Try again in ~N min.", Anthropic's 429); a line still being written is not read.
func TestLastTurn(t *testing.T) {
	k := pi(t, t.TempDir())
	if got, ok := k.LastTurn([]byte(sessionTail)); !ok || got.ID != "a2" || !got.Ended || got.Error != "" || !got.Reset.IsZero() {
		t.Errorf("LastTurn = %+v, %v; want a2 ended, no error", got, ok)
	}
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	codex := `{"type":"message","id":"a3","timestamp":"2026-11-28T12:00:00Z","message":{"role":"assistant","usage":{"input":1},` +
		`"stopReason":"error","errorMessage":"You have hit your ChatGPT usage limit (plus plan). Try again in ~120 min."}}`
	got, ok := k.LastTurn([]byte(codex + "\n"))
	if !ok || got.ID != "a3" || !got.Ended || got.Error != "error" ||
		!strings.Contains(got.Details, "Try again in ~120 min") || !got.Reset.Equal(at.Add(120*time.Minute)) {
		t.Errorf("Codex limit = %+v, %v; want a3's error with its reset at %v", got, ok, at.Add(120*time.Minute))
	}
	anthropic := `{"type":"message","id":"a4","timestamp":"2026-11-28T12:00:00Z","message":{"role":"assistant",` +
		`"stopReason":"error","errorMessage":"429 {\"type\":\"error\",\"error\":{\"type\":\"rate_limit_error\",\"message\":\"This request would exceed your account's rate limit.\"}}"}}`
	if got, ok := k.LastTurn([]byte(anthropic + "\n")); !ok || got.Error != "error" || !got.Reset.IsZero() ||
		!strings.Contains(got.Details, "429") {
		t.Errorf("Anthropic 429 = %+v, %v; want the error without a named reset", got, ok)
	}
	partial := codex[:len(codex)-20]
	if got, ok := k.LastTurn([]byte(sessionTail + "\n" + partial)); !ok || got.ID != "a2" {
		t.Errorf("a partial last line changed the turn: %+v, %v; want a2", got, ok)
	}
	if got, ok := k.LastTurn([]byte("no newline")); ok {
		t.Errorf("LastTurn = %+v, true; want none", got)
	}
}

// The context size is the last assistant message's input + cacheRead + cacheWrite, at its line's time; a failed
// (error) or aborted turn's message and one whose usage is zero are skipped, and no assistant message with usage, or a
// line whose time does not parse, reads none.
func TestContext(t *testing.T) {
	k := pi(t, t.TempDir())
	at := time.Date(2026, 11, 28, 11, 0, 3, 0, time.UTC)
	c, ok := k.Context([]byte(sessionTail))
	if !ok || c.Tokens != 240 || !c.At.Equal(at) || c.TTL != "" {
		t.Errorf("Context = %+v, %v; want 240 at %v", c, ok, at)
	}
	after := func(line string) []byte { return []byte(sessionTail + line + "\n") }
	for _, row := range []struct {
		name, line string
	}{
		{"an errored turn", `{"type":"message","id":"a3","timestamp":"2026-11-28T11:00:05.000Z","message":{"role":"assistant","usage":{"input":5,"cacheRead":0,"cacheWrite":0},"stopReason":"error","errorMessage":"429"}}`},
		{"an aborted turn", `{"type":"message","id":"a3","timestamp":"2026-11-28T11:00:05.000Z","message":{"role":"assistant","usage":{"input":5,"cacheRead":0,"cacheWrite":0},"stopReason":"aborted"}}`},
		{"zero usage", `{"type":"message","id":"a3","timestamp":"2026-11-28T11:00:05.000Z","message":{"role":"assistant","usage":{"input":0,"cacheRead":0,"cacheWrite":0,"output":0,"totalTokens":0},"stopReason":"stop"}}`},
	} {
		if c, ok := k.Context(after(row.line)); !ok || c.Tokens != 240 || !c.At.Equal(at) {
			t.Errorf("%s: Context = %+v, %v; want the last usable message's 240 at %v", row.name, c, ok, at)
		}
	}
	for _, tail := range []string{"", `{"type":"message","message":{"role":"user","usage":{"input":7}}}` + "\n",
		`{"type":"message","timestamp":"soon","message":{"role":"assistant","usage":{"input":7}}}` + "\n"} {
		if c, ok := k.Context([]byte(tail)); ok {
			t.Errorf("Context(%q) = %+v, true; want none", tail, c)
		}
	}
}

// A turn's error is limited when its text names a usage or rate limit: its reset the extension wrote from the response
// headers ("[obor reset <RFC 3339>]"), else from "Try again in ~N min.", a clock time, or none; another error is no limit.
func TestReset(t *testing.T) {
	k := pi(t, t.TempDir())
	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, err, details string
		want               time.Time
		limited            bool
	}{
		{"Codex's minute count", "error", "You have hit your ChatGPT usage limit. Try again in ~45 min.", at.Add(45 * time.Minute), true},
		{"Anthropic's 429 without a time", "error", "429 rate_limit_error: please slow down", time.Time{}, true},
		{"a clock time", "error", "rate limit: try again at 6:30 PM", time.Date(2026, 11, 28, 18, 30, 0, 0, time.UTC), true},
		{"the response headers' reset", "rate_limit_error",
			`429 {"type":"error","error":{"type":"rate_limit_error"}} [obor reset 2026-11-29T15:30:06Z]`,
			time.Date(2026, 11, 29, 15, 30, 6, 0, time.UTC), true},
		{"a header later than the text's minutes gives the header's time", "error",
			"429 usage limit. Try again in ~120 min. [obor reset 2026-11-28T13:00:00Z]",
			time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC), true},
		{"a header sooner than the text's minutes gives the text's time", "error",
			"429 usage limit. Try again in ~120 min. [obor reset 2026-11-28T09:30:00Z]",
			at.Add(120 * time.Minute), true},
		{"a marker that does not parse falls to the text's time", "error", "429 usage limit [obor reset soon] Try again in ~10 min.",
			at.Add(10 * time.Minute), true},
		{"another error", "error", "connection refused", time.Time{}, false},
	} {
		got, limited := k.Reset(c.err, c.details, at)
		if !got.Equal(c.want) || limited != c.limited {
			t.Errorf("%s: Reset = %v, %v; want %v, %v", c.name, got, limited, c.want, c.limited)
		}
	}
}

// The session's inbox: the record is the extension's socket (InboxVar, set in its session-start hook's env; Claude's
// variables are none of it), and deliver posts to that socket. The line's shape and the records naming no socket are
// agents.DeliverInbox's (internal/agents).
func TestDeliver(t *testing.T) {
	k := pi(t, t.TempDir())
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if r := k.InboxRecord(env(map[string]string{"CLAUDE_CODE_MESSAGING_SOCKET": "/s"})); r != nil {
		t.Errorf("InboxRecord of Claude's variables = %s, want none", r)
	}
	rec := k.InboxRecord(env(map[string]string{kind.InboxVar: "/h/.obor/pi/s1.sock"}))
	if string(rec) != `{"OBOR_PI_INBOX":"/h/.obor/pi/s1.sock"}` {
		t.Fatalf("InboxRecord = %s, want the extension's socket", rec)
	}
	d, ok := k.Deliver("[obor other] hi", rec)
	if !ok || d.Typed || d.Socket != "/h/.obor/pi/s1.sock" {
		t.Errorf("Deliver = %+v, %v; want the record's socket", d, ok)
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
