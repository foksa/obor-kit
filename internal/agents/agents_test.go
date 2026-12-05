package agents_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/testkit" // the kit's kinds, answering in process
)

// kinds are a project's kinds as its config holds them: the kit's plugin kinds (Claude, Codex, OpenCode, agy, pi).
var kinds = testkit.Kinds()

// The zero Kinds holds none; a Kinds is its kinds, one list (sorted), a later kind of a name in place of an earlier
// one; Default is one of the kit's, an unknown kind is no kind (Cursor's rows went).
func TestKinds(t *testing.T) {
	if got := (agents.Kinds{}).Names(); len(got) != 0 {
		t.Errorf("the zero Kinds = %q, want none", got)
	}
	if got := kinds.Names(); !slices.Equal(got, []string{"agy", "claude", "codex", "opencode", "pi"}) {
		t.Errorf("Names = %q", got)
	}
	oc, ok := kinds.Lookup("opencode")
	claude, _ := kinds.Lookup("claude")
	if !ok || claude == nil {
		t.Fatalf("precondition: the kit's opencode and claude: %v %v", oc, claude)
	}
	shadow := agents.WithPlugins([]agents.Kind{claude, namedKind{oc, "claude"}, oc})
	if k, _ := shadow.Lookup("claude"); k.Name() != "claude" || k == claude {
		t.Errorf("a later kind named claude: Lookup %v, want it in place of the first", k)
	}
	if k, ok := kinds.Lookup(agents.Default); !ok || k.Name() != agents.Default {
		t.Errorf("Default %s is no kit kind", agents.Default)
	}
	for _, name := range []string{"cursor", "gemini", ""} {
		if _, ok := kinds.Lookup(name); ok {
			t.Errorf("Lookup(%q) ok", name)
		}
	}
}

// namedKind is k under another name.
type namedKind struct {
	agents.Kind
	name string
}

func (k namedKind) Name() string { return k.name }

// A kind's programs default to its name; ByProgram finds a kind by an
// executable's base name and no kind by another word.
func TestByProgram(t *testing.T) {
	for _, name := range kinds.Names() {
		k, _ := kinds.Lookup(name)
		if got := agents.Programs(k); !slices.Equal(got, []string{name}) {
			t.Errorf("Programs(%s) = %q, want its name", name, got)
		}
		if b, ok := kinds.ByProgram(name); !ok || b.Name() != name {
			t.Errorf("ByProgram(%q) = %v, %v", name, b, ok)
		}
	}
	for _, w := range []string{"git", "/usr/bin/claude", ""} {
		if _, ok := kinds.ByProgram(w); ok {
			t.Errorf("ByProgram(%q) ok", w)
		}
	}
}

// ByApp finds a kind by the app name its agents report in an OSC 7501 status (P1 of docs/research/hc-probes.md:
// Claude Code says claude-code, Codex and OpenCode their kind's name, agy antigravity), and no kind by another name,
// Claude's version (its process title) or "".
func TestByApp(t *testing.T) {
	for app, want := range map[string]string{"claude-code": "claude", "codex": "codex", "opencode": "opencode",
		"antigravity": "agy", "claude": "", "2.1.329": "", "vim": "", "": ""} {
		if got := agents.ByApp(kinds, app); got != want {
			t.Errorf("ByApp(%q) = %q, want %q", app, got, want)
		}
	}
}

// Resumes names the kinds that honour a session id: Claude, Codex and OpenCode yes, an unknown kind no.
func TestResumes(t *testing.T) {
	for _, c := range []struct {
		kind string
		want bool
	}{{"claude", true}, {"codex", true}, {"opencode", true}, {"", false}, {"cursor", false}} {
		if got := kinds.Resumes(c.kind); got != c.want {
			t.Errorf("Resumes(%q) = %v, want %v", c.kind, got, c.want)
		}
	}
}

// ResetIn reads an epoch after '|', else a clock time ("resets 6pm", "resets at 6:30 PM", "try again at
// 11:01 PM.") as its next occurrence after at in at's location (12 am is midnight, 12 pm noon); else none.
func TestResetIn(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	at := time.Date(2026, 10, 30, 14, 0, 0, 0, loc)
	day := func(d, h, m int) time.Time { return time.Date(2026, 10, d, h, m, 0, 0, loc) }
	for _, c := range []struct {
		text string
		want time.Time
	}{
		{"usage limit reached|1793383200", time.Unix(1793383200, 0)},
		{"resets 6pm", day(30, 18, 0)},
		{"resets at 6:30 PM", day(30, 18, 30)},
		{"or try again at 11:01 PM.", day(30, 23, 1)},
		{"try again at 4:01 AM.", day(31, 4, 1)},
		{"resets 12am", day(31, 0, 0)},
		{"resets 12:15pm", day(31, 12, 15)},
		{"resets 2pm", day(30, 14, 0)},
		{"429 Too Many Requests", time.Time{}},
		{"resets 13pm", time.Time{}},
	} {
		if got := agents.ResetIn(c.text, at); !got.Equal(c.want) {
			t.Errorf("ResetIn(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestSkills(t *testing.T) {
	for _, c := range []struct {
		kind string
		want bool
	}{{"claude", true}, {"codex", false}, {"opencode", false}, {"", false}} {
		if got := kinds.Skills(c.kind); got != c.want {
			t.Errorf("Skills(%q) = %v, want %v", c.kind, got, c.want)
		}
	}
}

// noEffort is a kind that takes no effort (no kit kind is one).
type noEffort struct{ agents.Kind }

func (noEffort) Name() string      { return "plain" }
func (noEffort) Efforts() []string { return nil }

// an effort is checked per kind: each kind's own list, a value outside it refused naming the list, a kind with
// no effort and an unknown kind refused, "" always fine. Codex states the efforts per model, so a model's own entry
// decides.
func TestCheckEffort(t *testing.T) {
	for _, c := range []struct{ kind, model, effort, refusal string }{
		{"claude", "", "xhigh", ""}, {"claude", "", "max", ""},
		{"claude", "", "minimal", "not one of the efforts claude --help lists (low, medium, high, xhigh, max)"},
		{"codex", "gpt-6.1-terra", "max", ""}, {"codex", "gpt-6.1-terra", "ultra", ""},
		{"codex", "gpt-6-luna", "max", ""},
		{"codex", "gpt-6-luna", "ultra", "not one of the efforts codex debug models lists (low, medium, high, xhigh, max)"},
		{"opencode", "", "max", ""}, {"opencode", "", "turbo", ""}, {"cursor", "", "high", "has no bridge"}, {"cursor", "", "", ""}, {"claude", "", "", ""},
	} {
		err := kinds.CheckEffort(c.kind, c.model, nil, c.effort)
		if c.refusal == "" && err != nil || c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal)) {
			t.Errorf("CheckEffort(%s, %s, %q) = %v, want %q", c.kind, c.model, c.effort, err, c.refusal)
		}
	}
	if err := agents.CheckKindEffort(noEffort{}, "", nil, "high"); err == nil || !strings.Contains(err.Error(), "kind plain takes no effort") {
		t.Errorf("a kind with no effort: %v", err)
	}
}

// lister is a kind whose CLI states its efforts (agents.EffortLister): ok false answers none, so its manifest's
// efforts (low) stand.
type lister struct {
	agents.Kind
	l  agents.EffortList
	ok bool
}

func (lister) Name() string      { return "cli" }
func (lister) Efforts() []string { return []string{"low"} }
func (k lister) EffortList(string, []string) (agents.EffortList, bool) {
	return k.l, k.ok
}

// An effort of a kind whose CLI states its efforts is checked against that list, never the manifest's: outside it
// refused naming the list and its source; a cached list (a warning) still refuses and logs its WARN; no list read
// passes the effort with a WARN naming why; no list and no warning (the CLI states none) passes silently; a kind that
// answers no list keeps its manifest's efforts.
func TestCheckEffortListed(t *testing.T) {
	read := agents.EffortList{List: []string{"medium", "high"}, Source: "cli 1.2 --help"}
	cached := read
	cached.Warning = "could not read the efforts cli takes (exit 1): the list cached from cli 1.2 --help"
	unread := agents.EffortList{Warning: "could not read the efforts cli takes (no cli on PATH)"}
	for _, c := range []struct {
		name, effort   string
		k              lister
		refusal, warns string
	}{
		{"outside the list read: refused naming it and its source", "max", lister{l: read, ok: true},
			`effort "max" is not one of the efforts cli 1.2 --help lists (medium, high)`, ""},
		{"in the list read, not in the manifest's", "high", lister{l: read, ok: true}, "", ""},
		{"in the cached list: passes with its WARN", "high", lister{l: cached, ok: true}, "",
			"obor: WARN kind cli: " + cached.Warning + "\n"},
		{"outside the cached list: refused, with its WARN", "max", lister{l: cached, ok: true},
			`effort "max" is not one of the efforts cli 1.2 --help lists (medium, high)`, "obor: WARN kind cli: " + cached.Warning + "\n"},
		{"no list read: passes unchecked with a WARN naming why", "turbo", lister{l: unread, ok: true}, "",
			"obor: WARN kind cli: could not read the efforts cli takes (no cli on PATH): effort turbo goes to it unchecked\n"},
		{"the CLI states none: any passes, no WARN", "turbo", lister{ok: true}, "", ""},
		{"no list answered: the manifest's efforts", "high", lister{l: read}, `effort "high" is not one of cli's (low)`, ""},
	} {
		agents.ResetEffortWarnings()
		var log strings.Builder
		old := agents.Log
		agents.Log = &log
		err := agents.CheckKindEffort(c.k, "m", nil, c.effort)
		agents.Log = old
		if c.refusal == "" && err != nil || c.refusal != "" && (err == nil || err.Error() != c.refusal) {
			t.Errorf("%s: %v, want %q", c.name, err, c.refusal)
		}
		if log.String() != c.warns {
			t.Errorf("%s: logged %q, want %q", c.name, log.String(), c.warns)
		}
	}
	if got, _ := agents.EffortsOf(lister{l: read, ok: true}, "m", nil); !slices.Equal(got, read.List) {
		t.Errorf("EffortsOf a lister = %q, want the list read %q", got, read.List)
	}
	if got, _ := agents.EffortsOf(lister{}, "m", nil); !slices.Equal(got, []string{"low"}) {
		t.Errorf("EffortsOf a kind that answers no list = %q, want its manifest's (low)", got)
	}
	// EffortsOf: any effort passes where the check passes any (no list stated or read), never beside a list
	for _, c := range []struct {
		name string
		k    agents.Kind
		any  bool
	}{
		{"a list read", lister{l: read, ok: true}, false},
		{"a cached list", lister{l: cached, ok: true}, false},
		{"no list read", lister{l: unread, ok: true}, true},
		{"the CLI states none", lister{ok: true}, true},
		{"no list answered: the manifest's", lister{l: read}, false},
	} {
		if list, any := agents.EffortsOf(c.k, "m", nil); any != c.any || any && len(list) > 0 {
			t.Errorf("EffortsOf %s = %q, any %v; want any %v", c.name, list, any, c.any)
		}
	}
}

// An effort warning is logged once per (kind, warning) per process: a second check with the same warning is silent, a
// different warning still logs.
func TestEffortWarningOnce(t *testing.T) {
	agents.ResetEffortWarnings()
	cached := lister{
		l:  agents.EffortList{List: []string{"medium", "high"}, Source: "cli 1.2 --help"},
		ok: true,
	}
	cached.l.Warning = "could not read the efforts cli takes (exit 1): the list cached from cli 1.2 --help"
	var log strings.Builder
	old := agents.Log
	agents.Log = &log
	defer func() { agents.Log = old }()
	const warn = "obor: WARN kind cli: " + "could not read the efforts cli takes (exit 1): the list cached from cli 1.2 --help\n"

	agents.CheckKindEffort(cached, "m", nil, "high")
	agents.CheckKindEffort(cached, "m", nil, "medium")
	if log.String() != warn {
		t.Errorf("two checks with the same warning logged %q, want one WARN", log.String())
	}

	other := cached
	other.l.Warning = "could not read the efforts cli takes (exit 1): the list cached from cli 2.0 --help"
	agents.CheckKindEffort(other, "m", nil, "high")
	if got := log.String(); strings.Count(got, "obor: WARN kind cli:") != 2 {
		t.Errorf("a different warning logged %q, want the first and the new one", got)
	}
}

// ModelArgs puts a model in args as each kind takes it: in place of the args' own (their spelling kept,
// a later one dropped), appended when they have none, dropped for ""; every other arg stays where it is.
func TestModelArgs(t *testing.T) {
	for _, c := range []struct {
		kind, val  string
		args, want []string
	}{
		{"claude", "fable", []string{"--model", "opus", "--effort", "medium", "--permission-mode", "auto"},
			[]string{"--model", "fable", "--effort", "medium", "--permission-mode", "auto"}},
		{"claude", "fable", []string{"--permission-mode", "auto", "--model=opus"}, []string{"--permission-mode", "auto", "--model=fable"}},
		{"claude", "fable", []string{"--permission-mode", "auto"}, []string{"--permission-mode", "auto", "--model", "fable"}},
		{"claude", "", []string{"--model", "opus", "--permission-mode", "auto"}, []string{"--permission-mode", "auto"}},
		{"codex", "gpt-7", []string{"-m", "gpt-6", "-c", "model_reasoning_effort=high", "-s", "workspace-write"},
			[]string{"-m", "gpt-7", "-c", "model_reasoning_effort=high", "-s", "workspace-write"}},
		{"codex", "gpt-7", []string{"-s", "workspace-write", "--model=gpt-6"}, []string{"-s", "workspace-write", "--model=gpt-7"}},
		{"codex", "gpt-7", []string{"-a", "never"}, []string{"-a", "never", "-m", "gpt-7"}},
		{"opencode", "p/m", nil, []string{"--model", "p/m"}}, // a plugin kind with no model_flags: --model
	} {
		got, err := kinds.ModelArgs(c.kind, c.args, c.val)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s model %q of %q: %q, %v; want %q", c.kind, c.val, c.args, got, err, c.want)
		}
	}
	if _, err := kinds.ModelArgs("cursor", nil, "m"); err == nil {
		t.Error("a kind with no bridge names no model: want an error")
	}
}

// the registry of the env vars obor sets for an agent is one list: the identity vars, the retired OBOR_AGENT and
// every kind's own (Kind.Vars), and a kind's start sets no value outside it (an empty name outside it is that start's
// own clear, no registry var).
func TestVarsRegistry(t *testing.T) {
	vars := kinds.Vars()
	for _, v := range []string{"OBOR_ROLE", "OBOR_LANE", "OBOR_AGENT", "OBOR_OPENCODE_MODEL", "OBOR_PI_RESUME", "OPENCODE_CONFIG", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"} {
		if !slices.Contains(vars, v) {
			t.Errorf("Vars %q lacks %s", vars, v)
		}
	}
	if !slices.IsSorted(vars) || len(slices.Compact(slices.Clone(vars))) != len(vars) {
		t.Errorf("Vars %q: want sorted, each once", vars)
	}
	write := func(name string, _ []byte) (string, error) { return "/state/" + name, nil }
	for _, name := range kinds.Names() {
		k, _ := kinds.Lookup(name)
		for _, v := range k.Vars() {
			if !slices.Contains(vars, v) {
				t.Errorf("%s's var %s is not in the registry", name, v)
			}
		}
		model := "p/m"
		if name == "agy" { // agy's start checks its model against its list (testkit.AgyModels in a test)
			model = "gemini-4-neon"
		}
		l, err := agents.StartOf(k, agents.Start{Kit: "/kit", Args: []string{"--model", model}, Effort: "high", WriteState: write})
		if err != nil {
			t.Fatalf("%s: start: %v", name, err)
		}
		env := l.Env
		if name == "opencode" && len(env) == 0 {
			t.Fatal("precondition: opencode's start sets vars")
		}
		for v := range env {
			if !slices.Contains(k.Vars(), v) {
				t.Errorf("%s's start sets %s, not one of its Vars %q", name, v, k.Vars())
			}
		}
	}
}

// StartVars, the one builder of a start's env: the role, the lane, the pane and the kind's vars set (a non-empty
// value; a "" value of a var outside the registry is this start's own clear), every other registry var unset, whatever
// kind set it before; keep leaves one as the pane has it.
func TestStartVars(t *testing.T) {
	names := func(set []agents.EnvVar) string {
		var out []string
		for _, v := range set {
			out = append(out, v.Name+"="+v.Value)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		name, role, lane, pane string
		kind                   map[string]string
		keep                   []string
		set, unset             string
	}{
		{"a claude worker: its pane set, another kind's vars unset", "worker", "L-01", "w1:3", nil, nil,
			"OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:3", "OBOR_AGENT OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"an opencode role agent: its vars set, the lane unset", "reviewer", "", "w1:4",
			map[string]string{"OPENCODE_CONFIG": "/s/oc.json", "OBOR_OPENCODE_MODEL": "p/m#high"}, nil,
			"OBOR_ROLE=reviewer OBOR_PANE=w1:4 OBOR_OPENCODE_MODEL=p/m#high OPENCODE_CONFIG=/s/oc.json", "OBOR_AGENT OBOR_LANE OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"an opencode start without a model: the model unset", "reviewer", "", "w1:4",
			map[string]string{"OPENCODE_CONFIG": "/s/oc.json", "OBOR_OPENCODE_MODEL": ""}, nil,
			"OBOR_ROLE=reviewer OBOR_PANE=w1:4 OPENCODE_CONFIG=/s/oc.json", "OBOR_AGENT OBOR_LANE OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"a trimmed opencode worker: the skills switch set", "worker", "L-01", "w1:4",
			map[string]string{"OPENCODE_CONFIG": "/s/oc.json", "OBOR_OPENCODE_MODEL": "p/m", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS": "1"}, nil,
			"OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:4 OBOR_OPENCODE_MODEL=p/m OPENCODE_CONFIG=/s/oc.json OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1",
			"OBOR_AGENT OBOR_OPENCODE_RESUME OBOR_PI_RESUME"},
		{"an opencode lead: the skills switch empty in its env, so unset", "lead", "", "w1:4",
			map[string]string{"OPENCODE_CONFIG": "/s/oc.json", "OBOR_OPENCODE_MODEL": "p/m", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS": ""}, nil,
			"OBOR_ROLE=lead OBOR_PANE=w1:4 OBOR_OPENCODE_MODEL=p/m OPENCODE_CONFIG=/s/oc.json",
			"OBOR_AGENT OBOR_LANE OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"a lane's opencode start clears the shell's inline config alone", "worker", "L-01", "w1:4",
			map[string]string{"OPENCODE_CONFIG": "/s/oc.json", "OPENCODE_CONFIG_CONTENT": ""}, nil,
			"OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:4 OPENCODE_CONFIG=/s/oc.json",
			"OBOR_AGENT OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_CONFIG_CONTENT OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"a kept inline config stays as the pane has it", "worker", "L-01", "w1:4",
			map[string]string{"OPENCODE_CONFIG": "/s/oc.json", "OPENCODE_CONFIG_CONTENT": ""}, []string{"OPENCODE_CONFIG_CONTENT"},
			"OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:4 OPENCODE_CONFIG=/s/oc.json",
			"OBOR_AGENT OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"a pane being made: OBOR_PANE unset (not the maker's), a kind's OBOR_PANE ignored", "worker", "L-01", "",
			map[string]string{"OBOR_PANE": "w9:9"}, nil,
			"OBOR_ROLE=worker OBOR_LANE=L-01", "OBOR_AGENT OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PANE OBOR_PI_RESUME OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"no role: unset", "", "", "", nil, nil, "", "OBOR_AGENT OBOR_LANE OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PANE OBOR_PI_RESUME OBOR_ROLE OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
		{"no role, OBOR_ROLE kept", "", "", "", nil, []string{"OBOR_ROLE"}, "", "OBOR_AGENT OBOR_LANE OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PANE OBOR_PI_RESUME OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"},
	} {
		set, unset := kinds.StartVars(c.role, c.lane, c.pane, c.kind, c.keep...)
		if got := names(set); got != c.set {
			t.Errorf("%s: set %q, want %q", c.name, got, c.set)
		}
		if got := strings.Join(unset, " "); got != c.unset {
			t.Errorf("%s: unset %q, want %q", c.name, got, c.unset)
		}
	}
}

// MergePatch lays a patch over a target as RFC 7396 does: objects merged key by key, a null deleting the key, any
// other value (a list too) replacing it, in a new map that shares no object with either.
func TestMergePatch(t *testing.T) {
	a := map[string]any{"env": map[string]any{"A": "1", "B": "2"}, "model": "opus", "list": []any{"x"}, "gone": 1, "keep": true}
	b := map[string]any{"env": map[string]any{"B": "3", "C": "4", "A": nil}, "model": map[string]any{"id": "m", "none": nil},
		"list": []any{"y"}, "new": map[string]any{"k": true}, "gone": nil, "absent": nil}
	got := agents.MergePatch(a, b)
	want := map[string]any{"env": map[string]any{"B": "3", "C": "4"}, "model": map[string]any{"id": "m"},
		"list": []any{"y"}, "new": map[string]any{"k": true}, "keep": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MergePatch = %v, want %v", got, want)
	}
	got["env"].(map[string]any)["B"] = "changed"
	delete(got["new"].(map[string]any), "k")
	if a["env"].(map[string]any)["B"] != "2" || b["env"].(map[string]any)["B"] != "3" || b["new"].(map[string]any)["k"] != true {
		t.Errorf("a change of the merged map reached its inputs: a %v, b %v", a, b)
	}
	only := agents.MergePatch(a, nil)
	delete(only["env"].(map[string]any), "A")
	if a["env"].(map[string]any)["A"] != "1" {
		t.Errorf("MergePatch(a, nil) shares a's object: %v", a)
	}
}

// DialogOf names the dialog type of a blocked pane's note by its first word (hc's and Rex's notes); a note that names
// no type, and herdr's empty one, name none.
func TestDialogOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ note, want string }{
		{"permission: approve Bash: touch perm-1.txt", agents.DialogPermission},
		{"question: answer: Which colour do you prefer? (Red · Green · Blue)", agents.DialogQuestion},
		{"question: Input needs response", agents.DialogQuestion},
		{"permission", agents.DialogPermission},
		{"permission: trust this folder", agents.DialogPermission},
		{"Trust: this folder", agents.DialogTrust},
		{"", ""},
		{"error: quota", ""},
		{"questions about it", ""},
	} {
		if got := agents.DialogOf(c.note); got != c.want {
			t.Errorf("DialogOf(%q) = %q, want %q", c.note, got, c.want)
		}
	}
}

// The answer's text rule per kind × dialog type, the probe's table (docs/research/console-probes-dialogs.md): a text
// reaches a question's free-text choice on Claude, Codex (once opened) and OpenCode; never agy's (Enter picks the
// selected choice), never a permission or trust dialog of any kind, and pi has no dialogs. Digits answer every
// numbered permission and question dialog, never a trust dialog or OpenCode's one-row permission.
func TestDialogFactsPerKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind                              string
		permDigits, questDigits, questTxt bool
	}{
		{"claude", true, true, true},
		{"codex", true, true, true},
		{"opencode", false, true, true},
		{"agy", true, true, false},
		{"pi", false, false, false},
	} {
		k, ok := kinds.Lookup(c.kind)
		if !ok {
			t.Fatalf("precondition: no kind %s", c.kind)
		}
		d := k.Caps().Dialog
		text := func(note string) bool { return d.Of(agents.DialogOf(note)).Text }
		if got := text("question: answer: Which colour?"); got != c.questTxt {
			t.Errorf("%s question: text %v, want %v", c.kind, got, c.questTxt)
		}
		for _, note := range []string{"permission: approve Bash: ls", "permission: trust this folder", "trust", ""} {
			if text(note) {
				t.Errorf("%s at note %q takes a text, want none (Enter there approves, or no type is named)", c.kind, note)
			}
		}
		if d.Permission.Digits != c.permDigits || d.Question.Digits != c.questDigits || d.Trust.Digits {
			t.Errorf("%s digits: permission %v, question %v, trust %v; want %v, %v, false", c.kind, d.Permission.Digits,
				d.Question.Digits, d.Trust.Digits, c.permDigits, c.questDigits)
		}
	}
}
