package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"obor/internal/agents"
	"obor/kinds/codex/kind"
)

// waitCaptures is the P5 and P6 probes' captured hook events and Codex's own hooks/list of obor's start
// (docs/research/dialog-waits-by-hook.md).
var waitCaptures = filepath.Join("..", "..", "..", "tests", "conformance", "testdata", "waits")

// splitHooks is argv without its `-c hooks.…` options, and those options' values.
func splitHooks(argv []string) (rest, hooks []string) {
	for i := 0; i < len(argv); i++ {
		if argv[i] == "-c" && i+1 < len(argv) && strings.HasPrefix(argv[i+1], "hooks.") {
			i++
			hooks = append(hooks, argv[i])
			continue
		}
		rest = append(rest, argv[i])
	}
	return rest, hooks
}

// group is one hook group as a start's -c option gives it.
type group struct {
	Matcher string
	Hooks   []struct {
		Type, Command string
		Timeout       int
		OnFailure     string `toml:"onFailure"`
	}
}

// registered is what the hooks options register: the groups by event and the trusted hash by hook key.
func registered(t *testing.T, options []string) (groups map[string][]group, trusted map[string]string) {
	t.Helper()
	groups, trusted = map[string][]group{}, map[string]string{}
	for _, o := range options {
		if strings.HasPrefix(o, "hooks.state=") {
			var doc struct {
				Hooks struct {
					State map[string]struct {
						Hash string `toml:"trusted_hash"`
					}
				}
			}
			if _, err := toml.Decode(o, &doc); err != nil {
				t.Fatalf("%s: %v", o, err)
			}
			for k, v := range doc.Hooks.State {
				trusted[k] = v.Hash
			}
			continue
		}
		var doc struct{ Hooks map[string][]group }
		if _, err := toml.Decode(o, &doc); err != nil {
			t.Fatalf("%s: %v", o, err)
		}
		for event, g := range doc.Hooks {
			groups[event] = append(groups[event], g...)
		}
	}
	return groups, trusted
}

// Every group a start registers is trusted by the hash Codex itself computes for it: codex-hooks-list.json is
// codex-cli 0.177.1's hooks/list of the start's options from the kit /kit.
func TestHookHashesAreCodexs(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(waitCaptures, "codex-hooks-list.json"))
	if err != nil {
		t.Fatal(err)
	}
	var listed []struct {
		Key, EventName, Matcher, Command, CurrentHash string
		TimeoutSec                                    int
	}
	if err := json.Unmarshal(b, &listed); err != nil || len(listed) != 8 {
		t.Fatalf("precondition: %d listed hooks (%v), want 8", len(listed), err)
	}
	_, options := splitHooks(start(t, codex(t), agents.Start{Kit: "/kit"}))
	groups, trusted := registered(t, options)
	n := 0
	for _, g := range groups {
		n += len(g)
	}
	if n != len(listed) || len(trusted) != len(listed) {
		t.Fatalf("the start registers %d groups and trusts %d hooks, want %d each", n, len(trusted), len(listed))
	}
	seen := map[string]int{} // the listing gives an event's groups in their order
	for _, l := range listed {
		event := strings.ToUpper(l.EventName[:1]) + l.EventName[1:]
		i := seen[event]
		seen[event]++
		g := groups[event]
		if len(g) <= i || len(g[i].Hooks) != 1 {
			t.Errorf("%s: groups %+v, want its group %d with one hook", event, g, i)
			continue
		}
		g = g[i:]
		if h := g[0].Hooks[0]; g[0].Matcher != l.Matcher || h.Type != "command" || h.Command != l.Command || h.Timeout != l.TimeoutSec {
			t.Errorf("%s: registered %+v, want Codex's %+v", event, g[0], l)
		}
		if l.CurrentHash == "" || trusted[l.Key] != l.CurrentHash {
			t.Errorf("%s: trusted %s = %q, want Codex's %q", event, l.Key, trusted[l.Key], l.CurrentHash)
		}
	}
}

// The hashes of a handler that says what its failure means are codex-cli 0.177.1's own (app-server hooks/list,
// currentHash); one that says nothing hashes no such key.
func TestHookHashOnFailure(t *testing.T) {
	for fail, want := range map[string]string{
		"block":    "sha256:6c8c16ab27af7b45e587f0c5e9f4b5937fa3307508eadabc21b37a7da8754cd6",
		"continue": "sha256:ad099da688637689aa577106fab08afceb3f3e88309901bde02a3a8097b6b7e7",
	} {
		if got := kind.HookHash("PreToolUse", "*", "true", 5, fail); got != want {
			t.Errorf("onFailure %q: %s, want %s", fail, got, want)
		}
	}
}

// A start's hooks: a resumed one's are a fresh one's, before the prompt; without a kit there are none; an event the args
// register stays theirs, obor's others registered and trusted; a kit path is one shell word. The trust bypass is the
// args' alone.
func TestStartHooks(t *testing.T) {
	k := codex(t)
	argv := start(t, k, agents.Start{Kit: "/kit", Prompt: "go"})
	_, fresh := splitHooks(argv)
	if len(fresh) != 8 || argv[len(argv)-1] != "go" {
		t.Fatalf("a fresh start: %d hooks options, last word %q; want 8 before the prompt", len(fresh), argv[len(argv)-1])
	}
	if _, got := splitHooks(start(t, k, agents.Start{Kit: "/kit", Resume: "s1"})); !slices.Equal(got, fresh) {
		t.Errorf("a resumed start's hooks %q, want a fresh one's", got)
	}
	if _, got := splitHooks(start(t, k, agents.Start{Args: []string{"-m", "luna"}})); len(got) != 0 {
		t.Errorf("a start with no kit registers %q", got)
	}
	const own = `hooks.Stop=[{hooks=[{type="command",command="mine"}]}]`
	_, got := splitHooks(start(t, k, agents.Start{Kit: "/kit", Args: []string{"-c", own}}))
	groups, trusted := registered(t, got)
	if s := groups["Stop"]; len(s) != 1 || s[0].Hooks[0].Command != "mine" || len(groups) != 7 || len(trusted) != 7 ||
		trusted[kind.HookKey("Stop", 0)] != "" {
		t.Errorf("with a Stop hook of the args: groups %+v, trusted %v; want theirs, and obor's other seven", groups, trusted)
	}
	_, got = splitHooks(start(t, k, agents.Start{Kit: "/a b/it's"}))
	groups, _ = registered(t, got)
	if c := groups["Stop"][0].Hooks[0].Command; c != `OBOR_NO_SELF_HOST=1 bash '/a b/it'\''s/bin/obor' kind codex hook || true` {
		t.Errorf("the command of a kit path with a space and a quote: %s", c)
	}
	// The guard's group keeps its exit code and refuses the call when it fails; the wait group on the same tools does not.
	pre := groups["PreToolUse"]
	if len(pre) != 2 || len(pre[0].Hooks) != 1 || len(pre[1].Hooks) != 1 {
		t.Fatalf("PreToolUse groups %+v, want the waits' and the guard's", pre)
	}
	if h := pre[1].Hooks[0]; pre[1].Matcher != "*" || h.OnFailure != "block" || h.Timeout <= int(kind.GuardTimeout.Seconds()) ||
		h.Command != `OBOR_NO_SELF_HOST=1 bash '/a b/it'\''s/bin/obor' kind codex hook guard` {
		t.Errorf("the guard's group %+v, want every tool, onFailure block and a timeout above the guard's own", pre[1])
	}
	if h := pre[0].Hooks[0]; h.OnFailure != "" || !strings.HasSuffix(h.Command, "|| true") {
		t.Errorf("the waits' group %+v, want a failure to be no opinion", pre[0])
	}
	const bypass = "--dangerously-bypass-hook-trust"
	if slices.Contains(argv, bypass) {
		t.Errorf("a start bypasses the hook trust: %q", argv)
	}
	if got := start(t, k, agents.Start{Kit: "/kit", Args: []string{bypass}}); !slices.Contains(got, bypass) {
		t.Errorf("args with %s: %q, want it kept", bypass, got)
	}
}

// Each hook event of the P5 and P6 captures as obor hook wait's input: the two question tools' starts and their own ends, a
// permission's start, an interrupt's end, the turn events, and no wait for every other event (the async tool's
// PostToolUse, a command's PreToolUse and PostToolUse, SessionStart and the model requests).
func TestWaitEventsFromCaptures(t *testing.T) {
	const colour = "Which colour do you prefer?"
	files, err := filepath.Glob(filepath.Join(waitCaptures, "codex-*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("precondition: %d captures (%v)", len(files), err)
	}
	seen := map[string]int{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		asked := "" // the last background question's id
		for _, line := range strings.Split(string(b), "\n") {
			var l struct{ Data json.RawMessage }
			var ev struct {
				Name    string `json:"hook_event_name"`
				Cwd     string `json:"cwd"`
				Session string `json:"session_id"`
				Tool    string `json:"tool_name"`
				ID      string `json:"tool_use_id"`
				Prompt  string `json:"prompt"`
				Input   struct {
					Command     string `json:"command"`
					Description string `json:"description"`
				} `json:"tool_input"`
			}
			if json.Unmarshal([]byte(line), &l) != nil || json.Unmarshal(l.Data, &ev) != nil || ev.Name == "" {
				continue // a status, frame or key sample
			}
			w := kind.WaitInput{Cwd: ev.Cwd, SessionID: ev.Session}
			async, name := ev.Tool == "request_user_input_async", ""
			switch reply := strings.Contains(ev.Prompt, "question_reply"); {
			case ev.Name == "PreToolUse" && (async || ev.Tool == "request_user_input"):
				name = "start " + ev.Tool
				w.Event, w.ID, w.Type, w.Text, w.Background = "start", ev.ID, "question", colour, async
				if async {
					asked = ev.ID
				}
			case ev.Name == "PermissionRequest":
				name = "permission"
				if ev.Input.Command == "" || ev.Input.Description == "" {
					t.Fatalf("precondition: %s: a permission with no command or description: %s", file, l.Data)
				}
				w.Event, w.Type, w.Text = "start", "permission", ev.Input.Command+" ("+ev.Input.Description+")"
			case ev.Name == "PostToolUse" && ev.Tool == "request_user_input":
				name = "end of a blocking question"
				w.Event, w.ID = "end", ev.ID
			case ev.Name == "UserPromptSubmit" && reply:
				name = "end of a background question"
				w.Event, w.ID = "end", asked
				if asked == "" {
					t.Fatalf("precondition: %s: an answer with no question before it", file)
				}
			case ev.Name == "Interrupt":
				name = "interrupt"
				w.Event = "end"
			case ev.Name == "UserPromptSubmit", ev.Name == "Stop":
				name = ev.Name
				w.Event = "turn"
			}
			got := kind.WaitEvents(l.Data)
			if name == "" {
				seen["none "+ev.Name+" "+ev.Tool]++
				if len(got) != 0 {
					t.Errorf("%s %s %s: %+v, want no wait", filepath.Base(file), ev.Name, ev.Tool, got)
				}
				continue
			}
			seen[name]++
			if !reflect.DeepEqual(got, []kind.WaitInput{w}) {
				t.Errorf("%s %s %s:\n got %+v\nwant %+v", filepath.Base(file), ev.Name, ev.Tool, got, w)
			}
		}
	}
	for _, name := range []string{"start request_user_input_async", "start request_user_input", "permission",
		"end of a blocking question", "end of a background question", "interrupt", "UserPromptSubmit", "Stop",
		"none PostToolUse request_user_input_async", "none PreToolUse Bash", "none PostToolUse Bash", "none SessionStart "} {
		if seen[name] == 0 {
			t.Errorf("precondition: no captured %s", name)
		}
	}
}

// What no capture holds: several questions join their texts, a permission with no command names its tool, a prompt that
// answers several background questions ends each once, a reply that does not parse is a turn event like any prompt, and
// an unreadable event is no wait.
func TestWaitEventsForms(t *testing.T) {
	base := kind.WaitInput{Cwd: "/p", SessionID: "s"}
	with := func(f func(w *kind.WaitInput)) kind.WaitInput { w := base; f(&w); return w }
	end := func(id string) kind.WaitInput { return with(func(w *kind.WaitInput) { w.Event, w.ID = "end", id }) }
	item := func(id string, n string) map[string]any {
		return map[string]any{"answer": "x", "questionItemId": `["request_user_input_async","` + id + `",` + n + `]`}
	}
	reply := func(items ...any) string {
		b, _ := json.Marshal(items)
		return "<send_user_message_question_reply>\n" + string(b) + "\n</send_user_message_question_reply>"
	}
	for _, c := range []struct {
		name   string
		fields map[string]any
		want   []kind.WaitInput
	}{
		{"several questions", map[string]any{"hook_event_name": "PreToolUse", "tool_name": "request_user_input", "tool_use_id": "c1",
			"tool_input": map[string]any{"questions": []any{map[string]any{"header": "C", "question": "Which colour?"},
				map[string]any{"header": "S", "question": "Which shape?"}}}},
			[]kind.WaitInput{with(func(w *kind.WaitInput) {
				w.Event, w.ID, w.Type, w.Text = "start", "c1", "question", "Which colour?; Which shape?"
			})}},
		{"a permission with no command", map[string]any{"hook_event_name": "PermissionRequest", "tool_name": "apply_patch"},
			[]kind.WaitInput{with(func(w *kind.WaitInput) { w.Event, w.Type, w.Text = "start", "permission", "apply_patch" })}},
		{"answers to two asks, one with two questions", map[string]any{"hook_event_name": "UserPromptSubmit",
			"prompt": reply(item("c1", "0"), item("c1", "1"), item("c2", "0"))}, []kind.WaitInput{end("c1"), end("c2")}},
		{"a reply that does not parse", map[string]any{"hook_event_name": "UserPromptSubmit",
			"prompt": "<send_user_message_question_reply>Green</send_user_message_question_reply>"},
			[]kind.WaitInput{with(func(w *kind.WaitInput) { w.Event = "turn" })}},
	} {
		c.fields["cwd"], c.fields["session_id"] = "/p", "s"
		b, _ := json.Marshal(c.fields)
		if got := kind.WaitEvents(b); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	if got := kind.WaitEvents([]byte("{")); got != nil {
		t.Errorf("an unreadable event: %+v, want none", got)
	}
}
