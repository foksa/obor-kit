package plugin_test

import (
	"bytes"
	"encoding/json"
	"errors"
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
)

// manifest is the stub kind's describe reply.
const manifest = `{"version":1,"name":"stub","status":"transcript","caps":{"hooks":"none","after_interrupt":"restores","while_working":"steers","resume":true,
"sessions":true,"hook_answers":true,"app":"stub-code","dialog":{"question":{"digits":true,"text":true}}},"efforts":["low","high"],"vars":["STUB_CONFIG"],"env":["HOME"],"stop":{"quit":"/quit","clear_input":["ctrl+u"],
"dialog":{"option":"Quit anyway","key":"(\\d)\\. Quit anyway"}},"headless":{"subcommands":["exec"],"print_flag":true,"short_opts":["-np"],"flags":["--prompt"],"always":true,"except":["--help","--version"]},
"transcript":"${HOME}/.stub/{sid}.jsonl","inbox_record":["STUB_INBOX"],"not_ready":{"call":true},
"mcp_lane":{"how":"STUB_CONFIG (the start's config)","registered":true}}`

// The stub plugin: one script for the package (macOS scans each new executable at its first run, ~100 ms), whose
// describe and other calls source the files describe and body of its dir, which each test writes. $REQ is where a
// body saves its request (`cat >"$REQ"`).
var stubDir, stubCmd string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "obor-plugin-test")
	if err != nil {
		panic(err)
	}
	stubDir, stubCmd = dir, filepath.Join(dir, "obor-kind-stub")
	script := "#!/bin/sh\nREQ=" + filepath.Join(dir, "req.json") + "\ncase \"$1\" in\n" +
		"describe) . " + filepath.Join(dir, "describe") + " ;;\n*) . " + filepath.Join(dir, "body") + " ;;\nesac\n"
	if err := os.WriteFile(stubCmd, []byte(script), 0o755); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// reply is a body answering s.
func reply(s string) string { return "cat >/dev/null; cat <<'EOF'\n" + s + "\nEOF\n" }

// stub sets the stub's describe and body (sh source).
func stub(t *testing.T, describe, body string) {
	t.Helper()
	for name, src := range map[string]string{"describe": describe, "body": body} {
		if err := os.WriteFile(filepath.Join(stubDir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// kind is the stub kind answering manifest and running body, its manifest cached in a new state dir (returned).
func kind(t *testing.T, body string) (*plugin.Kind, string) {
	t.Helper()
	stub(t, reply(manifest), body)
	state := t.TempDir()
	k, err := plugin.Cache("stub", stubCmd, state)
	if err != nil {
		t.Fatalf("Cache: %v", err)
	}
	return k, state
}

// short makes every call's timeout d until the returned func restores them.
func short(d time.Duration) (restore func()) {
	old := plugin.Timeouts
	plugin.Timeouts = map[string]time.Duration{}
	for c := range old {
		plugin.Timeouts[c] = d
	}
	return func() { plugin.Timeouts = old }
}

// logged captures plugin.Log for the test.
func logged(t *testing.T) *bytes.Buffer {
	var b bytes.Buffer
	old := plugin.Log
	plugin.Log = &b
	t.Cleanup(func() { plugin.Log = old })
	return &b
}

// call is one protocol call as a Kind method runs it.
type call struct {
	name string
	good string                                                              // the good reply
	do   func(k *plugin.Kind, log *bytes.Buffer) (result string, err string) // the call's result and error text
}

// calls are the calls a Kind method runs (describe aside: Cache, TestManifestChecks).
var calls = []call{
	{"start", `{"version":1,"args":["--x","{file:c.json}"],"env":{"STUB_CONFIG":"{file:c.json}"},"files":[{"name":"c.json","bytes":"{}"}]}`,
		func(k *plugin.Kind, _ *bytes.Buffer) (string, string) {
			l, err := k.StartWhole(agents.Start{Args: []string{"--a"}})
			return strings.Join(l.Args, " ") + " " + l.Env["STUB_CONFIG"], errText(err)
		}},
	{"not-ready", `{"version":1,"why":"updating"}`, func(k *plugin.Kind, _ *bytes.Buffer) (string, string) {
		why := k.NotReady("screen")
		if strings.HasPrefix(why, "kind ") {
			return "", why
		}
		return why, ""
	}},
	{"install", `{"version":1,"mcp":{"where":"start"}}`,
		func(k *plugin.Kind, _ *bytes.Buffer) (string, string) {
			in, err := k.InstallErr("/kit", "", nil)
			if err != nil {
				return "", err.Error()
			}
			how, reg, static := in.MCP.Lane(nil, nil)
			return in.MCP.Where + " " + how + " " + boolText(reg, static), ""
		}},
	{"turn", `{"version":1,"ok":true,"turn":{"id":"t1","error":"limit","ended":true,"reset":"2026-11-08T18:00:00Z"}}`,
		func(k *plugin.Kind, log *bytes.Buffer) (string, string) {
			turn, ok := k.LastTurn([]byte("{}\n"))
			if !ok {
				return "", strings.TrimSpace(log.String())
			}
			return turn.ID + " " + turn.Error + " " + turn.Reset.UTC().Format(time.RFC3339), ""
		}},
	{"deliver", `{"version":1,"ok":true,"delivery":{"socket":"/s","lines":["a","b"]}}`,
		func(k *plugin.Kind, _ *bytes.Buffer) (string, string) {
			d, ok := k.Deliver("hi", []byte(`{"STUB_INBOX":"/s"}`))
			if !ok { // the failed call's error is the delivery's Refused
				return "", d.Refused
			}
			return d.Socket + " " + strings.Join(d.Lines, ","), ""
		}},
	{"chrome", `{"version":1,"ok":true,"chrome":{"from":1,"to":3,"draft":"hi"}}`,
		func(k *plugin.Kind, log *bytes.Buffer) (string, string) {
			c, ok := k.Chrome([]string{"a", "b", "c"})
			if !ok {
				return "", strings.TrimSpace(log.String())
			}
			return fmt.Sprintf("%d %d %s", c.From, c.To, c.Draft), ""
		}},
	{"dialog", `{"version":1,"ok":true,"dialog":"question","free":3,"typed":true}`,
		func(k *plugin.Kind, log *bytes.Buffer) (string, string) {
			d, ok := k.Dialog([]string{"a", "b"})
			if !ok {
				return "", strings.TrimSpace(log.String())
			}
			return fmt.Sprintf("%s %d %v", d.Type, d.Free, d.Typed), ""
		}},
}

// TestCalls: per call, a good reply's result, and a malformed reply, another version, an error field and a non-zero
// exit as an error naming the kind and the call (the error, or for a method with none: NotReady's reason, the Log
// line). TestTimeouts has the timeout row.
func TestCalls(t *testing.T) {
	want := map[string]string{
		"not-ready": "updating",
		"install":   "start STUB_CONFIG (the start's config) registered",
		"turn":      "t1 limit 2026-11-08T18:00:00Z",
		"deliver":   "/s a,b",
		"chrome":    "1 3 hi",
		"dialog":    "question 3 true",
	}
	for _, c := range calls {
		for _, r := range []struct{ name, body, err string }{
			{"good", reply(c.good), ""},
			{"malformed", "cat >/dev/null; echo 'not json'", "kind stub: " + c.name + ": malformed reply"},
			{"other version", `cat >/dev/null; echo '{"version":2}'`, "kind stub: " + c.name + ": reply version 2, obor speaks 1"},
			{"error field", `cat >/dev/null; echo '{"version":1,"error":"no auth"}'`, "kind stub: " + c.name + ": no auth"},
			{"non-zero exit", "cat >/dev/null; echo boom >&2; exit 3", "kind stub: " + c.name + ": exit 3: boom"},
		} {
			k, state := kind(t, r.body)
			got, err := c.do(k, logged(t))
			switch {
			case r.err != "" && !strings.Contains(err, r.err):
				t.Errorf("%s %s: error %q, want %q in it", c.name, r.name, err, r.err)
			case r.err != "":
			case err != "":
				t.Errorf("%s %s: error %q", c.name, r.name, err)
			case c.name == "start":
				conf := filepath.Join(state, "c.json")
				if got != "--x "+conf+" "+conf {
					t.Errorf("start good: args and env %q, want --x %s %s (one call: argv and env)", got, conf, conf)
				}
				if b, err := os.ReadFile(conf); err != nil || string(b) != "{}" {
					t.Errorf("start good: the reply's file: %q, %v", b, err)
				}
			case got != want[c.name]:
				t.Errorf("%s good: %q, want %q", c.name, got, want[c.name])
			}
		}
	}
}

// A deliver reply that is ok false hands its why to the caller as the delivery's Refused (the refusal the lead or serve
// marks the record with), not dropped: nothing was delivered, and the line goes through the hooks.
func TestDeliverHandsItsWhyToTheRefusal(t *testing.T) {
	const why = "STUB_INBOX is not localhost:<port> or 127.0.0.1:<port>"
	k, _ := kind(t, reply(`{"version":1,"ok":false,"why":"`+why+`"}`))
	d, ok := k.Deliver("hi", []byte(`{"STUB_INBOX":"evil.example:1"}`))
	if ok || d.Typed || d.Sent || d.Socket != "" || d.Refused != why {
		t.Errorf("Deliver = %+v, %v; want no delivery refused with %q", d, ok, why)
	}
}

// A start's warnings are notes on a start it made anyway, not a failure: each goes to Log as one line naming the kind
// and the call, and the start's argv is still the reply's.
func TestStartLogsItsWarnings(t *testing.T) {
	k, _ := kind(t, reply(`{"version":1,"args":["--x"],"warnings":["WARN no model list: the ref is unchecked"]}`))
	log := logged(t)
	l, err := k.StartWhole(agents.Start{Args: []string{"--a"}})
	if err != nil || !slices.Equal(l.Args, []string{"--x"}) {
		t.Errorf("StartWhole = %q, %v; want the reply's argv", l.Args, err)
	}
	if want := "obor: kind stub: start: WARN no model list: the ref is unchecked\n"; log.String() != want {
		t.Errorf("Log = %q, want %q", log.String(), want)
	}
}

// a kind cannot install to the user config, so install's reply may not name a user config entry or a plugin link
// under ~/; a kind that does is refused with an error naming the rule.
func TestInstallRefusesAUserConfigPath(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"a user config entry": {`{"version":1,"mcp":{"where":"config","path":"/u/.stub.json","key":["mcp","obor"],"entry":{"command":"obor"}}}`,
			"a kind registers per launch or through the project's files"},
		"a plugin link": {`{"version":1,"mcp":{"where":"start"},"plugin":{"from":"/kit/p.js","to":"/u/p.js"}}`,
			"a kind installs nothing under ~/"},
	} {
		k, _ := kind(t, reply(c.body))
		_, err := agents.InstallOf(k, "/kit", "", nil)
		if err == nil || !strings.Contains(err.Error(), "kind stub: install: ") ||
			!strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q in it", name, err, c.want)
		}
	}
}

// install's request carries the project's root; a where "project" reply names a file of the project, its path then
// under that root (no root: as named, relative); a path that leaves the project, or a reply with no key or entry, is
// refused naming the field. A reply's hooks are such a file too (none: no hooks file), and only such a file.
func TestInstallProjectFile(t *testing.T) {
	const good = `{"version":1,"mcp":{"where":"project","path":".stub/mcp.json","key":["servers","obor"],"entry":{"command":"obor"}},` +
		`"hooks":{"where":"project","path":".stub/hooks.json","key":["obor"],"entry":{"Stop":[]}}}`
	k, _ := kind(t, "cat >\"$REQ\"; cat <<'EOF'\n"+good+"\nEOF\n")
	in, err := agents.InstallOf(k, "/kit", "/p", nil)
	var req struct {
		Root string `json:"root"`
	}
	b, _ := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if json.Unmarshal(b, &req) != nil || req.Root != "/p" {
		t.Errorf("the install request %s: want root /p", b)
	}
	if m := in.MCP; err != nil || m.Where != agents.Project || m.Path != "/p/.stub/mcp.json" ||
		!slices.Equal(m.Key, []string{"servers", "obor"}) || m.Entry["command"] != "obor" {
		t.Errorf("Install = %+v, %v; want the project's file under its root", m, err)
	}
	if h := in.Hooks; h.Where != agents.Project || h.Path != "/p/.stub/hooks.json" || !slices.Equal(h.Key, []string{"obor"}) ||
		h.Entry["Stop"] == nil {
		t.Errorf("Install's hooks = %+v; want the project's hooks file under its root", h)
	}
	if in, err := agents.InstallOf(k, "/kit", "", nil); err != nil || in.MCP.Path != ".stub/mcp.json" {
		t.Errorf("no root: %+v, %v; want the path as named", in.MCP, err)
	}
	k2, _ := kind(t, reply(`{"version":1,"mcp":{"where":"start"}}`))
	if in, err := agents.InstallOf(k2, "/kit", "/p", nil); err != nil || in.Hooks.Where != "" {
		t.Errorf("a reply with no hooks: %+v, %v; want no hooks file", in.Hooks, err)
	}
	for name, c := range map[string]struct{ body, want string }{
		"an absolute path": {`{"version":1,"mcp":{"where":"project","path":"/u/.stub.json","key":["a"],"entry":{}}}`,
			`mcp.path "/u/.stub.json" is no file of the project`},
		"a path out of the project": {`{"version":1,"mcp":{"where":"project","path":"../x.json","key":["a"],"entry":{}}}`,
			`mcp.path "../x.json" is no file of the project`},
		"no entry": {`{"version":1,"mcp":{"where":"project","path":"x.json","key":["a"]}}`,
			`mcp.where "project" names no key or entry`},
		"an unknown where": {`{"version":1,"mcp":{"where":"elsewhere"}}`,
			`mcp.where "elsewhere" is none of manifest, start, project`},
		"hooks in a manifest": {`{"version":1,"mcp":{"where":"start"},"hooks":{"where":"manifest","path":"h.json"}}`,
			`hooks.where "manifest": a kind's hooks entry is a file of the project (project)`},
		"hooks out of the project": {`{"version":1,"mcp":{"where":"start"},"hooks":{"where":"project","path":"../h.json","key":["a"],"entry":{}}}`,
			`hooks.path "../h.json" is no file of the project`},
	} {
		k, _ := kind(t, reply(c.body))
		_, err := agents.InstallOf(k, "/kit", "/p", nil)
		if err == nil || !strings.Contains(err.Error(), "kind stub: install: "+c.want) {
			t.Errorf("%s: %v, want %q in it", name, err, c.want)
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func boolText(registered, static bool) string {
	s := ""
	if registered {
		s += "registered"
	}
	if static {
		s += " static"
	}
	return s
}

// Context is turn {what: context}: the request carries the kind's tail, the reply its tokens, time and TTL; a turn
// that answers ok false reads none.
func TestContext(t *testing.T) {
	k, _ := kind(t, `cat >"$REQ"; `+reply(`{"version":1,"ok":true,"context":{"tokens":7,"at":"2026-11-08T18:00:00Z","ttl":"1h"}}`))
	c, ok := k.Context([]byte("a\nb\n"))
	if !ok || c.Tokens != 7 || c.TTL != "1h" || !c.At.Equal(time.Date(2026, 11, 8, 18, 0, 0, 0, time.UTC)) {
		t.Fatalf("Context = %+v, %v; want 7 at 18:00 with 1h", c, ok)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call string `json:"call"`
		What string `json:"what"`
		Tail string `json:"tail"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "turn" || req.What != "context" || req.Tail != "a\nb\n" {
		t.Errorf("request %s (%v): want turn {what: context, tail \"a\\nb\\n\"}", b, err)
	}
	k, _ = kind(t, reply(`{"version":1,"ok":false}`))
	if _, ok := k.Context([]byte("{}\n")); ok {
		t.Error("ok false: a context read")
	}
}

// Messages is turn {what: messages}: the request carries the chunk, the reply's rows come back with every field and ok
// as known; ok false is not known. The manifest's messages is Caps.Messages (absent: false).
func TestMessages(t *testing.T) {
	k, _ := kind(t, `cat >"$REQ"; `+reply(`{"version":1,"ok":true,"messages":[`+
		`{"role":"tool","text":"ls","at":"2026-12-05T10:00:00.5Z","off":7,"id":"t1","name":"Bash"},`+
		`{"role":"result","text":"boom","at":"2026-12-05T10:00:01Z","off":42,"id":"t1","error":true}]}`))
	if k.Caps().Messages {
		t.Error("a manifest without messages: Caps.Messages true")
	}
	msgs, known := k.Messages([]byte("a\nb\n"))
	want := []agents.Message{
		{Role: "tool", Text: "ls", At: time.Date(2026, 12, 5, 10, 0, 0, 5e8, time.UTC), Off: 7, ID: "t1", Name: "Bash"},
		{Role: "result", Text: "boom", At: time.Date(2026, 12, 5, 10, 0, 1, 0, time.UTC), Off: 42, ID: "t1", Error: true},
	}
	if !known || len(msgs) != len(want) {
		t.Fatalf("Messages = %+v, %v; want %+v, known", msgs, known, want)
	}
	for i, m := range msgs {
		if w := want[i]; m.Role != w.Role || m.Text != w.Text || !m.At.Equal(w.At) || m.Off != w.Off || m.ID != w.ID ||
			m.Name != w.Name || m.Error != w.Error || m.Cut {
			t.Errorf("row %d = %+v, want %+v", i, m, w)
		}
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call  string `json:"call"`
		What  string `json:"what"`
		Chunk string `json:"chunk"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "turn" || req.What != "messages" || req.Chunk != "a\nb\n" {
		t.Errorf("request %s (%v): want turn {what: messages, chunk \"a\\nb\\n\"}", b, err)
	}
	k, _ = kind(t, reply(`{"version":1,"ok":false,"messages":[]}`))
	if msgs, known := k.Messages([]byte("{}\n")); known || len(msgs) != 0 {
		t.Errorf("ok false: Messages = %+v, %v; want none, not known", msgs, known)
	}
	stub(t, reply(`{"version":1,"name":"stub","status":"terminal","messages":true}`), "exit 1")
	if k, err := plugin.Cache("stub", stubCmd, t.TempDir()); err != nil || !k.Caps().Messages {
		t.Errorf("a manifest with messages: true: Caps.Messages false (%v)", err)
	}
}

// Chrome is the chrome call: the request carries the rows, the reply's area comes back with ok; ok false is no area.
// The manifest's chrome is Caps.Chrome (absent: false).
func TestChrome(t *testing.T) {
	k, _ := kind(t, `cat >"$REQ"; `+reply(`{"version":1,"ok":true,"chrome":{"from":2,"to":5,"draft":"run it\nthen stop"}}`))
	if k.Caps().Chrome {
		t.Error("a manifest without chrome: Caps.Chrome true")
	}
	c, ok := k.Chrome([]string{"a", "", "─", "❯ run it"})
	if want := (agents.Chrome{From: 2, To: 5, Draft: "run it\nthen stop"}); !ok || c != want {
		t.Errorf("Chrome = %+v, %v; want %+v, ok", c, ok, want)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call string   `json:"call"`
		Rows []string `json:"rows"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "chrome" ||
		!slices.Equal(req.Rows, []string{"a", "", "─", "❯ run it"}) {
		t.Errorf("request %s (%v): want chrome {rows: [a, \"\", ─, ❯ run it]}", b, err)
	}
	k, _ = kind(t, reply(`{"version":1,"ok":false,"chrome":{"from":1,"to":2}}`))
	if c, ok := k.Chrome([]string{"a", "b"}); ok || c != (agents.Chrome{}) {
		t.Errorf("ok false: Chrome = %+v, %v; want none", c, ok)
	}
	stub(t, reply(`{"version":1,"name":"stub","status":"terminal","chrome":true}`), "exit 1")
	if k, err := plugin.Cache("stub", stubCmd, t.TempDir()); err != nil || !k.Caps().Chrome {
		t.Errorf("a manifest with chrome: true: Caps.Chrome false (%v)", err)
	}
}

// Dialog is the dialog call: the request carries the rows, the reply's type comes back with ok; ok false is no type.
// The manifest's dialog_call is Caps.DialogCall (absent: false).
func TestDialog(t *testing.T) {
	k, _ := kind(t, `cat >"$REQ"; `+reply(`{"version":1,"ok":true,"dialog":"permission"}`))
	if k.Caps().DialogCall {
		t.Error("a manifest without dialog_call: Caps.DialogCall true")
	}
	if d, ok := k.Dialog([]string{"Do you want to proceed?", "Esc to cancel"}); !ok || d != (agents.ScreenDialog{Type: "permission"}) {
		t.Errorf("Dialog = %+v, %v; want permission, ok", d, ok)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call string   `json:"call"`
		Rows []string `json:"rows"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "dialog" ||
		!slices.Equal(req.Rows, []string{"Do you want to proceed?", "Esc to cancel"}) {
		t.Errorf("request %s (%v): want dialog {rows: [Do you want to proceed?, Esc to cancel]}", b, err)
	}
	k, _ = kind(t, reply(`{"version":1,"ok":false,"dialog":"question","free":3}`))
	if d, ok := k.Dialog([]string{"a"}); ok || d != (agents.ScreenDialog{}) {
		t.Errorf("ok false: Dialog = %+v, %v; want none", d, ok)
	}
	stub(t, reply(`{"version":1,"name":"stub","status":"terminal","dialog_call":true}`), "exit 1")
	if k, err := plugin.Cache("stub", stubCmd, t.TempDir()); err != nil || !k.Caps().DialogCall {
		t.Errorf("a manifest with dialog_call: true: Caps.DialogCall false (%v)", err)
	}
}

// Question is the question call: the request carries the rows, the reply's read comes back whole with ok; ok false is
// no read. The manifest's question_call is Caps.QuestionCall (absent: false), and its question facts (multi_text_bare,
// free_opens, multi_leave, last_step, next, back) are DialogFacts'; a multi_leave or a step key the rule does not know is none;
// the read's tabs, exits and rows' screen rows come back too.
func TestQuestion(t *testing.T) {
	k, _ := kind(t, `cat >"$REQ"; `+reply(`{"version":1,"ok":true,"question":{"step":1,"steps":2,"title":"Which?",`+
		`"multi":true,"rows":[{"digit":1,"label":"Red","ticked":true,"row":7},{"digit":2,"label":"Type something","row":8}],"free":2,`+
		`"typed":"x","open":true,"cursor":1,"at_submit":true,"answered":true,"review":true,`+
		`"tabs":[{"label":"Colour","answered":true},{"label":"Submit","review":true}],"exits":[{"digit":3,"label":"Chat about this","row":9}]}}`))
	if k.Caps().QuestionCall {
		t.Error("a manifest without question_call: Caps.QuestionCall true")
	}
	want := agents.ScreenQuestion{Step: 1, Steps: 2, Answered: true, Review: true, Title: "Which?", Multi: true,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Red", Ticked: true, Row: 7}, {Digit: 2, Label: "Type something", Row: 8}},
		Free: 2, Typed: "x", Open: true, Cursor: 1, AtSubmit: true,
		Tabs:  []agents.QuestionTab{{Label: "Colour", Answered: true}, {Label: "Submit", Review: true}},
		Exits: []agents.QuestionRow{{Digit: 3, Label: "Chat about this", Row: 9}}}
	if q, ok := k.Question([]string{"Which?", "❯ 1. Red"}); !ok || !reflect.DeepEqual(q, want) {
		t.Errorf("Question = %+v, %v; want %+v, ok", q, ok, want)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call string   `json:"call"`
		Rows []string `json:"rows"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "question" || !slices.Equal(req.Rows, []string{"Which?", "❯ 1. Red"}) {
		t.Errorf("request %s (%v): want question {rows: [Which?, ❯ 1. Red]}", b, err)
	}
	k, _ = kind(t, reply(`{"version":1,"ok":false,"question":{"title":"Which?","free":2}}`))
	if q, ok := k.Question([]string{"a"}); ok || !reflect.DeepEqual(q, agents.ScreenQuestion{}) {
		t.Errorf("ok false: Question = %+v, %v; want none", q, ok)
	}
	stub(t, reply(`{"version":1,"name":"stub","status":"terminal","question_call":true,`+
		`"caps":{"dialog":{"question":{"digits":true,"text":true,"multi_text_bare":true,"free_opens":true,`+
		`"multi_leave":"tab","last_step":true,"next":"tab","back":"left"}}}}`), "exit 1")
	k2, err := plugin.Cache("stub", stubCmd, t.TempDir())
	wantFacts := agents.DialogFacts{Digits: true, Text: true, MultiTextBare: true, FreeOpens: true,
		MultiLeave: agents.MultiLeaveTab, LastStep: true, Next: "tab", Back: "left"}
	if err != nil || !k2.Caps().QuestionCall || k2.Caps().Dialog.Question != wantFacts {
		t.Errorf("a manifest with question_call and the question facts: Caps %+v (%v), want them all", k2.Caps(), err)
	}
	stub(t, reply(`{"version":1,"name":"stub","status":"terminal","caps":{"dialog":{"question":{"multi_leave":"space","next":"enter","back":"up"}}}}`),
		"exit 1")
	k3, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if q := k3.Caps().Dialog.Question; err != nil || q.MultiLeave != "" || q.Next != "" || q.Back != "" {
		t.Errorf("multi_leave space, next enter, back up: %+v (%v), want none of them (no step key the rule knows)", q, err)
	}
}

// The context read is bounded by its own timeout, shorter than turn's (it runs inside a lead's hook and under serve's
// lock): a reply slower than it is no context, while a turn read of the same speed is answered.
func TestContextTimeout(t *testing.T) {
	if plugin.Timeouts["context"] <= 0 || plugin.Timeouts["context"] >= plugin.Timeouts["turn"] {
		t.Fatalf("precondition: context timeout %s, turn %s", plugin.Timeouts["context"], plugin.Timeouts["turn"])
	}
	k, _ := kind(t, `sleep 0.4; `+reply(`{"version":1,"ok":true,"context":{"tokens":7,"at":"2026-11-08T18:00:00Z"},"turn":{"id":"t1"}}`))
	old := plugin.Timeouts
	plugin.Timeouts = map[string]time.Duration{"turn": 5 * time.Second, "context": 100 * time.Millisecond}
	defer func() { plugin.Timeouts = old }()
	log := logged(t)
	start := time.Now()
	if c, ok := k.Context([]byte("{}\n")); ok {
		t.Errorf("Context = %+v past its timeout, want none", c)
	}
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Errorf("Context took %s (its timeout is 100ms)", took)
	}
	if want := "kind stub: turn: no reply within 100ms"; !strings.Contains(log.String(), want) {
		t.Errorf("log %q, want %q", log.String(), want)
	}
	if turn, ok := k.LastTurn([]byte("{}\n")); !ok || turn.ID != "t1" {
		t.Errorf("LastTurn = %+v, %v; want t1 within turn's timeout", turn, ok)
	}
}

// TestStartRequest: start's request carries the version, the call, every field of the complete start (check, trim_user,
// no_subagents, the session's name; a lead's start: false) and the manifest's env snapshot (closure 1 as data: the dir the plugin
// reads itself), in one call whose argv and env both have the file's path substituted; an env var with a value the
// manifest's vars do not name is an error, while one named empty is that start's own clear.
func TestStartRequest(t *testing.T) {
	k, state := kind(t, `cat >"$REQ"; echo '{"version":1,"args":["-c","{file:c.json}"],"env":{"STUB_CONFIG":"{file:c.json}"},"files":[{"name":"c.json","bytes":"x"}]}'`)
	env := func(v string) string { return map[string]string{"HOME": "/home/u", "OTHER": "o"}[v] }
	l, err := k.StartWhole(agents.Start{Kit: "/kit", Args: []string{"-m", "x"}, Prompt: "go", Effort: "high",
		Name: "proj agent", Agent: "pj-l-01", StrictMCP: true, Dir: "/lane", Env: env, Settings: map[string]any{"a": false}, Session: "s-1",
		WriteDirs: []string{"/reviews"}, TrimUser: true, NoSubagents: true, Check: true, Root: "/main"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(state, "c.json")
	if l.Env["STUB_CONFIG"] != want || strings.Join(l.Args, " ") != "-c "+want {
		t.Errorf("StartWhole = %+v, want -c %s and STUB_CONFIG=%s", l, want, want)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Version   int               `json:"version"`
		Call      string            `json:"call"`
		Kit       string            `json:"kit"`
		Args      []string          `json:"args"`
		Prompt    string            `json:"prompt"`
		Name      string            `json:"name"`
		Agent     string            `json:"agent"`
		Effort    string            `json:"effort"`
		StrictMCP bool              `json:"strict_mcp"`
		TrimUser  bool              `json:"trim_user"`
		NoSubs    bool              `json:"no_subagents"`
		Check     bool              `json:"check"`
		Dir       string            `json:"dir"`
		Root      string            `json:"root"`
		Session   string            `json:"session"`
		WriteDirs []string          `json:"write_dirs"`
		Env       map[string]string `json:"env"`
		Settings  map[string]any    `json:"settings"`
	}
	if err := json.Unmarshal(b, &req); err != nil {
		t.Fatalf("request %s: %v", b, err)
	}
	if req.Version != 1 || req.Call != "start" || req.Kit != "/kit" || strings.Join(req.Args, " ") != "-m x" ||
		req.Prompt != "go" || req.Name != "proj agent" || req.Agent != "pj-l-01" || req.Effort != "high" || !req.StrictMCP || !req.TrimUser || !req.NoSubs || !req.Check || req.Dir != "/lane" || req.Root != "/main" || req.Settings["a"] != false ||
		req.Session != "s-1" || strings.Join(req.WriteDirs, " ") != "/reviews" {
		t.Errorf("request %s", b)
	}
	if len(req.Env) != 1 || req.Env["HOME"] != "/home/u" {
		t.Errorf("request env %v, want HOME alone (the manifest's env)", req.Env)
	}
	// a lead's start: trim_user false
	if _, err := k.StartWhole(agents.Start{Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	if b, err = os.ReadFile(filepath.Join(stubDir, "req.json")); err != nil {
		t.Fatal(err)
	}
	var lead struct {
		Prompt   string `json:"prompt"`
		TrimUser bool   `json:"trim_user"`
		NoSubs   bool   `json:"no_subagents"`
	}
	if err := json.Unmarshal(b, &lead); err != nil || lead.Prompt != "go" || lead.TrimUser || lead.NoSubs {
		t.Errorf("a lead's start: request %s (%v), want trim_user and no_subagents false", b, err)
	}

	k, _ = kind(t, `cat >/dev/null; echo '{"version":1,"env":{"PATH":"/x"}}'`)
	if _, err := k.StartWhole(agents.Start{}); err == nil || !strings.Contains(err.Error(), "kind stub: start: env PATH is not among the manifest's vars") {
		t.Errorf("an env var outside vars with a value: %v", err)
	}
	// empty, outside vars: a var this start clears from the pane's shell (OpenCode's OPENCODE_CONFIG_CONTENT on a lane's)
	k, _ = kind(t, `cat >/dev/null; echo '{"version":1,"env":{"PATH":""}}'`)
	if l, err := k.StartWhole(agents.Start{}); err != nil || l.Env["PATH"] != "" || len(l.Env) != 1 {
		t.Errorf("an env var outside vars, empty: %+v, %v; want PATH empty (the start clears it)", l, err)
	}
	k, _ = kind(t, `cat >/dev/null; echo '{"version":1,"files":[{"name":"../x","bytes":""}]}'`)
	if _, err := k.StartWhole(agents.Start{}); err == nil || !strings.Contains(err.Error(), "is no name in the state dir") {
		t.Errorf("a file outside the state dir: %v", err)
	}
}

// TestStartRoleArgs: a kind whose manifest names role_args reads the role's args as their own field, apart from args;
// one whose manifest names none gets them appended to args, as a kind without the field takes them.
func TestStartRoleArgs(t *testing.T) {
	body := `cat >"$REQ"; echo '{"version":1,"args":[]}'`
	role := []string{"--role-flag", "x"}
	read := func(t *testing.T) (args, roleArgs []string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Args     []string `json:"args"`
			RoleArgs []string `json:"role_args"`
		}
		if err := json.Unmarshal(b, &req); err != nil {
			t.Fatalf("request %s: %v", b, err)
		}
		return req.Args, req.RoleArgs
	}
	// The stub's manifest names no role_args: the role's args are appended, as before.
	k, _ := kind(t, body)
	if _, err := k.StartWhole(agents.Start{Args: []string{"--type"}, RoleArgs: role}); err != nil {
		t.Fatal(err)
	}
	if args, roleArgs := read(t); strings.Join(args, " ") != "--type --role-flag x" || strings.Join(roleArgs, " ") != "--role-flag x" {
		t.Errorf("a kind without role_args: request args %q, role_args %q; want the role's args appended, still named in role_args", args, roleArgs)
	}
	// The manifest names role_args: they stay their own field.
	stub(t, reply(strings.Replace(manifest, `"efforts":`, `"role_args":true,"efforts":`, 1)), body)
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.StartWhole(agents.Start{Args: []string{"--type"}, RoleArgs: role}); err != nil {
		t.Fatal(err)
	}
	if args, roleArgs := read(t); strings.Join(args, " ") != "--type" || strings.Join(roleArgs, " ") != "--role-flag x" {
		t.Errorf("a kind with role_args: request args %q, role_args %q; want them apart", args, roleArgs)
	}
}

// TestManifestFromCache: New reads the manifest setup cached and runs nothing (the command now fails every call, and
// the manifest's answers stand); a changed command (its mtime) is described again by the next call that runs it.
func TestManifestFromCache(t *testing.T) {
	_, state := kind(t, reply(`{"version":1,"args":["one"]}`))
	b, err := os.ReadFile(plugin.CacheFile(state, "stub"))
	if err != nil {
		t.Fatalf("precondition: Cache wrote no manifest: %v", err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	fail := "echo ran >>" + ran + "; exit 1"
	stub(t, fail, fail)
	k := plugin.New("stub", stubCmd, state)
	caps := k.Caps()
	if caps.Status != agents.StatusTranscript || !caps.Resume || !caps.Sessions || !caps.Transcript || caps.Hooks != agents.HooksNone ||
		caps.AfterInterrupt != agents.AfterInterruptRestores || caps.WhileWorking != agents.WhileWorkingSteers ||
		caps.App != "stub-code" || !caps.HookAnswers || caps.Inbox ||
		caps.Dialog != (agents.Dialogs{Question: agents.DialogFacts{Digits: true, Text: true}}) {
		t.Errorf("Caps = %+v", caps)
	}
	if !agents.TurnsRead(k) {
		t.Error("status transcript: TurnsRead false")
	}
	if got := k.Transcript(func(v string) string { return "/home/u" }, "s1"); got != "/home/u/.stub/s1.jsonl" {
		t.Errorf("Transcript = %q", got)
	}
	if got := k.Transcript(func(string) string { return "" }, "s1"); got != "" {
		t.Errorf("Transcript with HOME empty = %q, want none", got)
	}
	if got := string(k.InboxRecord(func(v string) string { return map[string]string{"STUB_INBOX": "/s"}[v] })); got != `{"STUB_INBOX":"/s"}` {
		t.Errorf("InboxRecord = %q", got)
	}
	st := k.Stop()
	if st.Quit != "/quit" || st.Dialog == nil || st.Dialog.Key.FindStringSubmatch("2. Quit anyway")[1] != "2" {
		t.Errorf("Stop = %+v", st)
	}
	if h := k.Headless(); !h.PrintFlag || h.Subcommands[0] != "exec" || !slices.Equal(h.Flags, []string{"--prompt"}) ||
		!slices.Equal(h.ShortOpts, []string{"-np"}) || agents.Programs(k)[0] != "stub" ||
		!h.Always || !slices.Equal(h.Except, []string{"--help", "--version"}) {
		t.Errorf("Headless = %+v", h)
	}
	kinds := agents.WithPlugins([]agents.Kind{k})
	if err := kinds.CheckEffort("stub", "", nil, "max"); err == nil || kinds.CheckEffort("stub", "", nil, "high") != nil {
		t.Errorf("effort max: %v, want refused (efforts low, high), high taken", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the manifest's answers ran the command")
	}

	// a new command (another mtime): the next start describes it again, and fails as it does
	var c struct{ Mtime time.Time }
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stubCmd, time.Now(), c.Mtime.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.StartWhole(agents.Start{}); err == nil || !strings.Contains(err.Error(), "kind stub: describe: exit 1") {
		t.Errorf("start after the command changed: %v, want describe's failure", err)
	}
}

// TestNoCache: a kind with no cached manifest has no answers, and every call that runs it says to run setup agents.
func TestNoCache(t *testing.T) {
	stub(t, reply(manifest), reply(`{"version":1}`))
	k := plugin.New("stub", stubCmd, t.TempDir())
	if c := k.Caps(); c != (agents.Caps{}) {
		t.Errorf("Caps = %+v, want none", c)
	}
	_, err := k.StartWhole(agents.Start{})
	if err == nil || !strings.Contains(err.Error(), "kind stub: no manifest cached") || !strings.Contains(err.Error(), "obor setup agents") {
		t.Errorf("start without a cache: %v", err)
	}
	if _, err := agents.InstallOf(k, "/kit", "", nil); err == nil {
		t.Error("install without a cache: no error")
	}
	if err := k.Uncached(); err == nil || !strings.Contains(err.Error(), "no manifest cached") {
		t.Errorf("Uncached = %v, want the missing cache (the guard denies its program, T-1054)", err)
	}
}

// TestEnsure (obor serve's cache step): no cache → describe and cache it; a cache of the command as it is → no
// process runs; the command changed (another mtime) → described again; a describe that fails is the error, and wrote
// false. A kind New loads from what Ensure wrote has its manifest (Uncached nil).
func TestEnsure(t *testing.T) {
	count := filepath.Join(t.TempDir(), "describes")
	runs := func() int { b, _ := os.ReadFile(count); return strings.Count(string(b), "x") }
	stub(t, "echo x >>"+count+"; "+reply(manifest), reply(`{"version":1}`))
	state := t.TempDir()
	if _, err := os.Stat(plugin.CacheFile(state, "stub")); !os.IsNotExist(err) {
		t.Fatalf("precondition: no cache (%v)", err)
	}
	if wrote, err := plugin.Ensure("stub", stubCmd, state); !wrote || err != nil || runs() != 1 {
		t.Fatalf("no cache: wrote %v, %v, %d describes; want written by one describe", wrote, err, runs())
	}
	if err := plugin.New("stub", stubCmd, state).Uncached(); err != nil {
		t.Errorf("the kind of Ensure's cache: Uncached = %v, want nil", err)
	}
	if wrote, err := plugin.Ensure("stub", stubCmd, state); wrote || err != nil || runs() != 1 {
		t.Errorf("current cache: wrote %v, %v, %d describes; want nothing run", wrote, err, runs())
	}
	if err := os.Chtimes(stubCmd, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if wrote, err := plugin.Ensure("stub", stubCmd, state); !wrote || err != nil || runs() != 2 {
		t.Errorf("command changed: wrote %v, %v, %d describes; want described again", wrote, err, runs())
	}
	stub(t, "exit 1", reply(`{"version":1}`))
	if err := os.Chtimes(stubCmd, time.Now(), time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if wrote, err := plugin.Ensure("stub", stubCmd, state); wrote || err == nil || !strings.Contains(err.Error(), "kind stub: describe: exit 1") {
		t.Errorf("describe fails: wrote %v, %v; want its error", wrote, err)
	}
}

// A kind answered in process: the loader picks Local by the config's command, not the kind's name. The registered
// command is answered by its handler (manifest from its describe, nothing cached; Ensure, Cache and Check run no
// process and write nothing); another command for the same name runs (no handler call: a loaded kind with no cache
// is uncached). A handler that panics fails its call with an error naming the kind and the call; the process lives.
func TestLocalByCommand(t *testing.T) {
	const local = "obor-kind-stub-linked"
	var got []string
	plugin.Local[local] = func(call string, req []byte) ([]byte, error) {
		got = append(got, call)
		if call == "start" {
			panic("boom")
		}
		return []byte(manifest), nil
	}
	t.Cleanup(func() { delete(plugin.Local, local) })
	state := t.TempDir()
	if !plugin.InProcess(local) || plugin.InProcess(stubCmd) {
		t.Fatalf("precondition: InProcess(%s) %v, InProcess(%s) %v", local, plugin.InProcess(local), stubCmd,
			plugin.InProcess(stubCmd))
	}

	k := agents.Plugins.Kind("stub", local, state)
	if c := k.Caps(); !c.Resume || c.Status != agents.StatusTranscript || !slices.Equal(got, []string{"describe"}) {
		t.Errorf("in process: caps %+v, calls %q; want the handler's manifest from one describe", c, got)
	}
	if wrote, err := plugin.Ensure("stub", local, state); wrote || err != nil {
		t.Errorf("Ensure in process: wrote %v, %v; want nothing", wrote, err)
	}
	if _, err := plugin.Cache("stub", local, state); err != nil {
		t.Errorf("Cache in process: %v", err)
	}
	if _, err := agents.Plugins.Check("stub", local); err != nil {
		t.Errorf("Check in process: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "kinds")); !os.IsNotExist(err) {
		t.Errorf("in process: something cached (%v); want nothing", err)
	}

	_, err := k.(agents.Whole).StartWhole(agents.Start{})
	if err == nil || !strings.HasPrefix(err.Error(), "kind stub: start: panic: boom") {
		t.Errorf("a handler that panics: %v; want the call's error naming the kind", err)
	}

	got = nil
	stub(t, reply(manifest), reply(`{"version":1}`))
	other := agents.Plugins.Kind("stub", stubCmd, state)
	if err := other.(agents.Uncached).Uncached(); err == nil || len(got) != 0 {
		t.Errorf("another command: Uncached %v, handler calls %q; want the command's kind (no cache), no handler call",
			err, got)
	}
}

// TestManifestChecks: describe's reply is refused when it names another kind, version or status, or a bad pattern.
func TestManifestChecks(t *testing.T) {
	for _, c := range []struct{ reply, want string }{
		{`{"version":1,"name":"other","status":"terminal"}`, `manifest names kind "other", the config "stub"`},
		{`{"version":2,"name":"stub","status":"terminal"}`, "reply version 2"},
		{`{"version":1,"name":"stub","status":"busy"}`, `manifest status "busy"`},
		{`{"version":1,"name":"stub","status":"hooks","caps":{"hooks":"sometimes"}}`, `caps.hooks "sometimes"`},
		{`{"version":1,"name":"stub","status":"hooks","caps":{"after_interrupt":"sometimes"}}`,
			`caps.after_interrupt "sometimes"`},
		{`{"version":1,"name":"stub","status":"hooks","not_ready":{"pattern":"("}}`, "not_ready.pattern"},
		{`{"version":1,"name":"stub","status":"hooks","not_ready":{}}`, "one of them"},
	} {
		stub(t, reply(c.reply), "exit 1")
		_, err := plugin.Cache("stub", stubCmd, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "kind stub: describe: ") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.reply, err, c.want)
		}
		if _, err := agents.Plugins.Check("stub", stubCmd); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Check %s: %v, want %q", c.reply, err, c.want)
		}
	}
	stub(t, reply(manifest), "exit 1")
	if k, err := agents.Plugins.Check("stub", stubCmd); err != nil || k == nil {
		t.Errorf("Check of a good manifest: %v", err)
	} else if !slices.Equal(k.Efforts(), []string{"low", "high"}) {
		t.Errorf("Check's kind: efforts %q, want the manifest's (low, high)", k.Efforts())
	}
	// a manifest that names no fact leaves it unknown, not empty.
	stub(t, reply(`{"version":1,"name":"stub","status":"terminal"}`), "exit 1")
	k, err := agents.Plugins.Check("stub", stubCmd)
	if err != nil || k == nil {
		t.Fatalf("Check of a minimal manifest: %v", err)
	}
	if got := k.Caps().AfterInterrupt; got != agents.AfterInterruptUnknown {
		t.Errorf("a manifest without after_interrupt: %q, want %q", got, agents.AfterInterruptUnknown)
	}
	if got := k.Caps().WhileWorking; got != agents.WhileWorkingUnknown {
		t.Errorf("a manifest without while_working: %q, want %q", got, agents.WhileWorkingUnknown)
	}
	if _, err := agents.Plugins.Check("stub", "/no/such/obor-kind"); err == nil {
		t.Error("Check of a missing command: no error")
	}
}

// TestManifestWhileWorking: caps.while_working takes steers, queued or unknown, and refuses another value.
func TestManifestWhileWorking(t *testing.T) {
	for _, c := range []struct{ value, want, err string }{
		{"steers", "steers", ""},
		{"queued", "queued", ""},
		{"unknown", "unknown", ""},
		{"drops", "", `caps.while_working "drops" is none of steers, queued, unknown`},
	} {
		stub(t, reply(`{"version":1,"name":"stub","status":"terminal","caps":{"while_working":"`+c.value+`"}}`), "exit 1")
		k, err := agents.Plugins.Check("stub", stubCmd)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("while_working %q: %v, want %q", c.value, err, c.err)
			}
			continue
		}
		if err != nil || k == nil {
			t.Fatalf("Check with while_working %q: %v", c.value, err)
		}
		if got := k.Caps().WhileWorking; string(got) != c.want {
			t.Errorf("while_working %q: Caps %q, want %q", c.value, got, c.want)
		}
	}
}

// TestManifestAnswers: a not_ready pattern and typed delivery are answered from the manifest, no call.
func TestManifestAnswers(t *testing.T) {
	m := `{"version":1,"name":"stub","status":"terminal","typed":true,"not_ready":{"pattern":"Updating","why":"self-update"}}`
	stub(t, reply(m), "exit 1")
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := k.NotReady("Updating to 2.0"); got != "self-update" {
		t.Errorf("NotReady = %q", got)
	}
	if got := k.NotReady("> "); got != "" {
		t.Errorf("NotReady on a ready screen = %q", got)
	}
	if d, ok := k.Deliver("hi", nil); !ok || !d.Typed {
		t.Errorf("Deliver = %+v %v, want typed", d, ok)
	}
}

// TestInboxSocketAndProjectFile: inbox_socket's record names the socket and the token by the keys "socket" and "token"
// (no token: none; no socket: no record), and mcp_project_file is the kind's MCPProjectFile; both from the manifest,
// no call.
func TestInboxSocketAndProjectFile(t *testing.T) {
	m := `{"version":1,"name":"stub","status":"terminal","inbox_socket":{"socket":"STUB_SOCK","token":"STUB_TOKEN"},` +
		`"mcp_project_file":".stub/mcp.json"}`
	stub(t, reply(m), "exit 1")
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := func(m map[string]string) func(string) string { return func(v string) string { return m[v] } }
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"STUB_SOCK": "/s.sock", "STUB_TOKEN": "t1"}, `{"socket":"/s.sock","token":"t1"}`},
		{map[string]string{"STUB_SOCK": "/s.sock"}, `{"socket":"/s.sock"}`},
		{map[string]string{"STUB_TOKEN": "t1"}, ""},
	} {
		if got := k.InboxRecord(env(c.env)); string(got) != c.want {
			t.Errorf("InboxRecord(%v) = %s, want %s", c.env, got, c.want)
		}
	}
	if got := agents.MCPProjectFileOf(k); got != ".stub/mcp.json" {
		t.Errorf("MCPProjectFile = %q", got)
	}
	if k, _ := kind(t, "exit 1"); agents.MCPProjectFileOf(k) != "" {
		t.Errorf("no mcp_project_file: MCPProjectFile %q, want none", agents.MCPProjectFileOf(k))
	}
}

// TestMCPLaneCall: with mcp_lane.call, a lane's registration is the kind's mcp-lane reply to the kit and the start's
// args; a failed call (an error exit, no reply in time) is its error, nothing registered.
func TestMCPLaneCall(t *testing.T) {
	m := `{"version":1,"name":"stub","status":"terminal","mcp_lane":{"call":true}}`
	stub(t, reply(m), `if [ "$1" = install ]; then cat >/dev/null; echo '{"version":1,"mcp":{"where":"start"}}'; exit; fi
cat >"$REQ"; echo '{"version":1,"how":"the args name it","registered":true}'`)
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in, err := k.InstallErr("/kit", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if how, reg, static := in.MCP.Lane([]string{"--x", "y"}, nil); how != "the args name it" || !reg || static {
		t.Errorf("Lane = %q, %v, %v; want the reply's", how, reg, static)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call string   `json:"call"`
		Kit  string   `json:"kit"`
		Args []string `json:"args"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "mcp-lane" || req.Kit != "/kit" ||
		!slices.Equal(req.Args, []string{"--x", "y"}) {
		t.Errorf("request %s (%v), want mcp-lane with the kit and the args", b, err)
	}
	for body, want := range map[string]string{
		`[ "$1" = install ] && { cat >/dev/null; echo '{"version":1,"mcp":{"where":"start"}}'; exit; }; exit 3`:  "kind stub: mcp-lane: ",
		`[ "$1" = install ] && { cat >/dev/null; echo '{"version":1,"mcp":{"where":"start"}}'; exit; }; sleep 5`: "kind stub: mcp-lane: no reply within 100ms",
	} {
		stub(t, reply(m), body)
		restore := short(100 * time.Millisecond)
		in, err := k.InstallErr("/kit", "", nil)
		if err != nil {
			restore()
			t.Fatal(err)
		}
		how, reg, static := in.MCP.Lane(nil, nil)
		restore()
		if !strings.Contains(how, want) || reg || static {
			t.Errorf("a failed mcp-lane: %q, %v, %v; want %q, nothing registered", how, reg, static, want)
		}
	}
}

// TestEffortsCall: with efforts_call, an effort is checked against the kind's efforts reply to the model and its args,
// not the manifest's efforts (an effort outside the reply refused naming its source; one inside it taken), and the
// Setup page's list is the reply's; a failed call is no list, its error the WARN, and the effort passes. A manifest
// without efforts_call answers no list.
func TestEffortsCall(t *testing.T) {
	m := `{"version":1,"name":"stub","status":"terminal","efforts":["low"],"efforts_call":true,"mcp_lane":{"how":"x"}}`
	stub(t, reply(m), `cat >"$REQ"; echo '{"version":1,"efforts":["low","high"],"source":"stub 1.0 --help"}'`)
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	kinds := agents.WithPlugins([]agents.Kind{k})
	if err := kinds.CheckEffort("stub", "m-1", []string{"--model", "m-1"}, "high"); err != nil {
		t.Errorf("high, in the reply but not the manifest's efforts: %v, want taken", err)
	}
	b, err := os.ReadFile(filepath.Join(stubDir, "req.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Call  string   `json:"call"`
		Model string   `json:"model"`
		Args  []string `json:"args"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Call != "efforts" || req.Model != "m-1" ||
		!slices.Equal(req.Args, []string{"--model", "m-1"}) {
		t.Errorf("request %s (%v), want efforts with the model and its args", b, err)
	}
	want := `effort "max" is not one of the efforts stub 1.0 --help lists (low, high)`
	if err := kinds.CheckEffort("stub", "m-1", nil, "max"); err == nil || err.Error() != want {
		t.Errorf("max: %v, want %q", err, want)
	}
	if got, _ := agents.EffortsOf(k, "m-1", nil); !slices.Equal(got, []string{"low", "high"}) {
		t.Errorf("the Setup page's list = %q, want the reply's", got)
	}

	// a failed efforts call is no list: its warning names the error, and the effort passes
	stub(t, reply(m), "cat >/dev/null; exit 3")
	list, ok := k.EffortList("m-1", nil)
	if !ok || len(list.List) != 0 || !strings.Contains(list.Warning, "could not read the efforts stub takes (kind stub: efforts: exit 3") {
		t.Fatalf("a failed efforts call = %+v, ok = %v; want a warning naming the error and no list", list, ok)
	}
	old := agents.Log
	agents.Log = io.Discard
	err = kinds.CheckEffort("stub", "m-1", nil, "max")
	agents.Log = old
	if err != nil {
		t.Errorf("a failed efforts call: %v, want the effort passed unchecked", err)
	}

	if k, _ := kind(t, "exit 1"); func() bool { _, ok := k.EffortList("m", nil); return ok }() {
		t.Error("a manifest without efforts_call answered a list")
	}
}

// TestManifestDefaults: a transcript variable env has empty takes its env_defaults value (expanded from env; one
// empty there too: no transcript), and a model goes on the args with the manifest's model_flags (in place of either
// spelling; appended as the first), --model for a manifest that names none. Both are answered from the manifest, no
// call.
func TestManifestDefaults(t *testing.T) {
	m := `{"version":1,"name":"stub","status":"terminal","env":["HOME","STUB_HOME"],"env_defaults":{"STUB_HOME":"${HOME}/.stub"},` +
		`"transcript":"${STUB_HOME}/{sid}.jsonl","model_flags":["-m","--model"]}`
	stub(t, reply(m), "exit 1")
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := func(m map[string]string) func(string) string { return func(v string) string { return m[v] } }
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"HOME": "/h", "STUB_HOME": "/s"}, "/s/s1.jsonl"},
		{map[string]string{"HOME": "/h"}, "/h/.stub/s1.jsonl"},
		{map[string]string{"STUB_HOME": "/s"}, "/s/s1.jsonl"},
		{map[string]string{"STUB_HOME": "/s/"}, "/s/s1.jsonl"}, // the path as clean
		{nil, ""},
	} {
		if got := k.Transcript(env(c.env), "s1"); got != c.want {
			t.Errorf("Transcript(%v) = %q, want %q", c.env, got, c.want)
		}
	}
	for _, c := range []struct{ args, want []string }{
		{nil, []string{"-m", "x"}},
		{[]string{"--model=y", "-a"}, []string{"--model=x", "-a"}},
		{[]string{"-a", "-m", "y"}, []string{"-a", "-m", "x"}},
	} {
		if got := k.WithModel(c.args, "x"); !slices.Equal(got, c.want) {
			t.Errorf("WithModel(%q) = %q, want %q", c.args, got, c.want)
		}
	}
	k, _ = kind(t, "exit 1") // the package's manifest: no model_flags
	if got := k.WithModel(nil, "x"); !slices.Equal(got, []string{"--model", "x"}) {
		t.Errorf("WithModel with no model_flags = %q, want --model x", got)
	}
}

// TestInstallCheck: on macOS, the manifest's install_files beside the kind's program on the PATH, its symlink followed,
// that carry com.apple.quarantine go to install-check with their flags, in install_files' order; its warnings are the
// setup warnings and its refusal the start's. A failed call is the warning and the refusal. No call runs on another
// OS, with the program not on the PATH, with no file flagged (the symlink's own dir is not read), or with no
// install_files.
func TestInstallCheck(t *testing.T) {
	m := `{"version":1,"name":"stub","status":"terminal","headless":{"programs":["stubcli"]},"install_files":["stubcli","stub-helper"]}`
	stub(t, reply(m), `cat >"$REQ"; echo '{"version":1,"warnings":["w1"],"refusal":"r1"}'`)
	k, err := plugin.Cache("stub", stubCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const link, pkg = "/usr/local/bin/stubcli", "/pkg/1.0/bin"
	host := func(goos string, found bool, flags map[string]uint32) agents.InstallHost {
		return agents.InstallHost{GOOS: goos,
			LookPath: func(name string) (string, error) {
				if !found || name != "stubcli" {
					return "", os.ErrNotExist
				}
				return link, nil
			},
			Resolve:    func(p string) (string, error) { return strings.Replace(p, "/usr/local/bin", pkg, 1), nil },
			Quarantine: func(p string) (uint32, bool) { f, ok := flags[p]; return f, ok }}
	}
	req := filepath.Join(stubDir, "req.json")
	os.Remove(req)
	h := host("darwin", true, map[string]uint32{pkg + "/stub-helper": 0x0181, pkg + "/stubcli": 0x01c1})
	if w, r := k.InstallWarnings(h), k.StartRefusal(h); !slices.Equal(w, []string{"w1"}) || r != "r1" {
		t.Errorf("InstallWarnings = %q, StartRefusal = %q; want install-check's w1, r1", w, r)
	}
	b, err := os.ReadFile(req)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Call  string `json:"call"`
		Files []struct {
			Path  string `json:"path"`
			Flags uint32 `json:"flags"`
		} `json:"files"`
	}
	if err := json.Unmarshal(b, &got); err != nil || got.Call != "install-check" || len(got.Files) != 2 ||
		got.Files[0].Path != pkg+"/stubcli" || got.Files[0].Flags != 0x01c1 || got.Files[1].Path != pkg+"/stub-helper" ||
		got.Files[1].Flags != 0x0181 {
		t.Errorf("request %s (%v), want install-check with both files in install_files' order", b, err)
	}
	for name, h := range map[string]agents.InstallHost{
		"not a Mac":                         host("linux", true, map[string]uint32{pkg + "/stub-helper": 0x0181}),
		"not on the PATH":                   host("darwin", false, map[string]uint32{pkg + "/stub-helper": 0x0181}),
		"nothing flagged":                   host("darwin", true, nil),
		"the symlink's own dir is not read": host("darwin", true, map[string]uint32{"/usr/local/bin/stub-helper": 0x0181}),
	} {
		os.Remove(req)
		if w, r := k.InstallWarnings(h), k.StartRefusal(h); w != nil || r != "" {
			t.Errorf("%s: %q, %q; want nothing", name, w, r)
		}
		if _, err := os.Stat(req); err == nil {
			t.Errorf("%s: install-check ran", name)
		}
	}
	stub(t, reply(m), "cat >/dev/null; echo boom >&2; exit 3")
	h = host("darwin", true, map[string]uint32{pkg + "/stub-helper": 0x0181})
	const fail = "kind stub: install-check: exit 3: boom"
	if w, r := k.InstallWarnings(h), k.StartRefusal(h); !slices.Equal(w, []string{fail}) || r != fail {
		t.Errorf("a failed call: %q, %q; want %q as both", w, r, fail)
	}
	k, _ = kind(t, `cat >"$REQ"; echo '{"version":1,"warnings":["w1"],"refusal":"r1"}'`) // no install_files
	os.Remove(req)
	if w, r := k.InstallWarnings(h), k.StartRefusal(h); w != nil || r != "" {
		t.Errorf("no install_files: %q, %q; want nothing", w, r)
	}
}

// TestTimeouts: per call, a plugin that does not answer is an error naming the kind and the call once the call's
// timeout passes, not a hang (its process group killed).
func TestTimeouts(t *testing.T) {
	for _, c := range calls {
		k, _ := kind(t, "sleep 5")
		restore := short(100 * time.Millisecond)
		start := time.Now()
		_, err := c.do(k, logged(t))
		restore()
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%s: took %s (the timeout is 100ms)", c.name, took)
		}
		if want := "kind stub: " + c.name + ": no reply within 100ms"; !strings.Contains(err, want) {
			t.Errorf("%s: error %q, want %q in it", c.name, err, want)
		}
	}
}

// failingReader and failingWriter are a request read and a reply write that fail.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("boom") }

// Main is a kind binary: args[0] is the call, the request is on stdin, handle's reply and a newline go to stdout. A
// wrong number of arguments, an unreadable request, an unwritable reply or a call the kind refuses (another version, an
// unknown call, a malformed request) exits 2 naming obor-kind-<name> and the call, with nothing on stdout.
func TestKindBinary(t *testing.T) {
	handle := func(call string, req []byte) ([]byte, error) {
		if call != "describe" {
			return nil, fmt.Errorf("no call %q", call)
		}
		if string(req) != `{"version":1}` {
			return nil, fmt.Errorf("malformed request: %s", req)
		}
		return []byte(`{"version":1,"name":"stub"}`), nil
	}
	for _, c := range []struct {
		name   string
		args   []string
		stdin  io.Reader // nil: a describe request
		stdout io.Writer // nil: a buffer
		err    string    // stderr's text; "": success
		out    string
	}{
		{"a call answered", []string{"describe"}, nil, nil, "", `{"version":1,"name":"stub"}` + "\n"},
		{"no call", nil, nil, nil, "usage: obor-kind-stub <call>", ""},
		{"an unknown call", []string{"mcp-lane"}, nil, nil, `obor-kind-stub: mcp-lane: no call "mcp-lane"`, ""},
		{"a malformed request", []string{"describe"}, strings.NewReader("hello"), nil, "obor-kind-stub: describe: malformed request: hello", ""},
		{"an unreadable request", []string{"describe"}, failingReader{}, nil, "obor-kind-stub: describe: boom", ""},
		{"an unwritable reply", []string{"describe"}, nil, failingWriter{}, "obor-kind-stub: describe: boom", ""},
	} {
		var out strings.Builder
		stdin, stdout := c.stdin, io.Writer(&out)
		if stdin == nil {
			stdin = strings.NewReader(`{"version":1}`)
		}
		if c.stdout != nil {
			stdout = c.stdout
		}
		var errs strings.Builder
		code := plugin.Main("stub", handle, c.args, stdin, stdout, &errs)
		if c.err != "" {
			if code != 2 || out.Len() != 0 || !strings.Contains(errs.String(), c.err) {
				t.Errorf("%s: exit %d, stdout %q, stderr %q; want 2, nothing, %q", c.name, code, out.String(), errs.String(), c.err)
			}
			continue
		}
		if code != 0 || out.String() != c.out || errs.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want 0, %q, nothing", c.name, code, out.String(), errs.String(), c.out)
		}
	}
}
