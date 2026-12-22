package kind_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/internal/config"
	"obor/internal/roles"
	"obor/kinds/codex/kind"
)

// codex is the kind as obor's plugin package runs it (agents.Kind from the protocol's replies), answered in process
// by Handle: the same requests and replies as the binary's, without the exec.
func codex(t *testing.T) agents.Kind { return codexHandler(t, kind.Handle) }

// codexCatalog is codex with out as `codex debug models`'s answer (the bundled attempt too): no codex runs.
func codexCatalog(t *testing.T, out string) agents.Kind {
	t.Helper()
	return codexHandler(t, kind.HandleModels(func(bool) ([]byte, error) { return []byte(out), nil }))
}

// codexHandler is the kind as obor's plugin package runs it, answered in process by h.
func codexHandler(t *testing.T, h func(call string, req []byte) ([]byte, error)) agents.Kind {
	t.Helper()
	const cmd = "obor-kind-codex"
	plugin.Local[cmd] = h
	t.Cleanup(func() { delete(plugin.Local, cmd) })
	k := agents.Plugins.Kind(kind.Name, cmd, t.TempDir())
	if k.Name() != kind.Name || k.Caps().Status != agents.StatusTranscript {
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

// lane is a start dir holding .codex/config.toml with content ("": the dir holds nothing).
func lane(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if content != "" {
		write(t, filepath.Join(dir, kind.ConfigFile), content)
	}
	return dir
}

// fixed is what every start begins with: the kind's fixed flag and the shell's terminal sessions off.
var fixed = []string{"--no-daemon", "-c", "features.unified_exec_tty=false"}

// Codex's start argv (resume first, the fixed flag, the type's args, obor's five -c options with a kit, the prompt
// last unless resumed; its hooks are TestStartHooks'), its self-update screen, /quit, the headless forms, the per-start registration, rollout
// transcripts under $CODEX_HOME or ~/.codex, typed delivery, -m for a model. The startup update check is the args':
// the kind adds none.
func TestKind(t *testing.T) {
	k := codex(t)
	mcp := []string{"-c", `mcp_servers.obor.command="/kit/bin/obor"`, "-c", `mcp_servers.obor.args=["mcp"]`,
		"-c", `mcp_servers.obor.env_vars=["OBOR_ROLE","OBOR_LANE","OBOR_PANE","OBOR_STATE_HOME"]`,
		"-c", `mcp_servers.obor.env={OBOR_NO_SELF_HOST="1"}`, "-c", `mcp_servers.obor.default_tools_approval_mode="approve"`}
	for _, c := range []struct {
		name string
		in   agents.Start
		want []string
	}{
		{"fresh, prompt", agents.Start{Kit: "/kit", Args: []string{"-m", "luna"}, Prompt: "go"},
			slices.Concat(fixed, []string{"-m", "luna"}, mcp, []string{"go"})},
		{"resume first, no prompt", agents.Start{Kit: "/kit", Args: []string{"-m", "luna"}, Resume: "s1", Prompt: "go"},
			slices.Concat([]string{"resume", "s1"}, fixed, []string{"-m", "luna"}, mcp)},
		{"no kit: no registration; settings and a name ignored", agents.Start{Args: []string{"-m", "luna"},
			Settings: map[string]any{"a": 1}, Name: "pj worker"}, slices.Concat(fixed, []string{"-m", "luna"})},
		{"a type arg sets the update check: as given", agents.Start{Kit: "/kit",
			Args: []string{"-c", "check_for_update_on_startup=true"}},
			slices.Concat(fixed, []string{"-c", "check_for_update_on_startup=true"}, mcp)},
	} {
		if got, _ := splitHooks(start(t, k, c.in)); !slices.Equal(got, c.want) {
			t.Errorf("%s: start =\n %q\nwant\n %q", c.name, got, c.want)
		}
	}
	for _, w := range start(t, k, agents.Start{Kit: "/kit"}) {
		if strings.Contains(w, "check_for_update_on_startup") || w == "-s" || w == "-a" {
			t.Errorf("a start with no args carries %q: the policy flags are the config's", w)
		}
	}
	if kind.EnvVarsTOML() != `["OBOR_ROLE","OBOR_LANE","OBOR_PANE","OBOR_STATE_HOME"]` {
		t.Errorf("EnvVarsTOML = %s", kind.EnvVarsTOML())
	}
	for screen, want := range map[string]string{"Updated Codex to 0.9, restart codex": "updated itself and exited",
		"› Ready": "", "Do you trust this folder?": ""} {
		if got := k.NotReady(screen); got != want {
			t.Errorf("NotReady(%q) = %q, want %q", screen, got, want)
		}
	}
	if s := k.Stop(); s.Quit != "/quit" || s.SecondEnter || s.AfterEscape != nil || !slices.Equal(s.ClearInput, []string{"ctrl+u"}) || s.Dialog != nil {
		t.Errorf("Stop = %+v", s)
	}
	h := k.Headless()
	if h.PrintFlag || !slices.Equal(h.Subcommands, []string{"exec", "e"}) || !slices.Equal(h.Anywhere, []string{"exec"}) ||
		!slices.Contains(h.ValueOpts, "-c") || !slices.Contains(h.ValueOpts, "--ask-for-approval") {
		t.Errorf("Headless = %+v", h)
	}
	in, err := agents.InstallOf(k, "/kit", "", nil)
	how, reg, static := in.MCP.Lane([]string{"-a", "never"}, nil)
	if err != nil || in.MCP.Where != agents.PerStart || in.MCP.Path != "" || in.Hooks.Where != "" || !reg || static ||
		how != `launch args -c mcp_servers.obor.command=/kit/bin/obor, env_vars=`+kind.EnvVarsTOML()+`, env OBOR_NO_SELF_HOST=1` {
		t.Errorf("Install = %+v, %v; Lane = %q, %v, %v", in.MCP, err, how, reg, static)
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		env  func(string) string
		want string
	}{
		{env(map[string]string{"HOME": "/h"}), "/h/.codex/sessions/*/*/*/rollout-*-s1.jsonl"},
		{env(map[string]string{"HOME": "/h", "CODEX_HOME": "/cx"}), "/cx/sessions/*/*/*/rollout-*-s1.jsonl"},
		{env(map[string]string{"CODEX_HOME": "/cx"}), "/cx/sessions/*/*/*/rollout-*-s1.jsonl"},
		{env(nil), ""},
	} {
		if got := k.Transcript(c.env, "s1"); got != c.want {
			t.Errorf("Transcript = %q, want %q", got, c.want)
		}
	}
	if d, ok := k.Deliver("hi", []byte(`{"socket":"/s"}`)); !ok || !d.Typed || d.Socket != "" {
		t.Errorf("Deliver = %+v, %v; want typed", d, ok)
	}
	if rec := k.InboxRecord(func(string) string { return "x" }); rec != nil {
		t.Errorf("InboxRecord = %s, want none", rec)
	}
	if c := k.Caps(); c != (agents.Caps{Hooks: agents.HooksStart, HookAnswers: true, AfterInterrupt: agents.AfterInterruptEmpty,
		WhileWorking: agents.WhileWorkingSteers, Resume: true,
		Transcript: true, Status: agents.StatusTranscript, Sessions: true, DialogCall: true,
		Dialog: agents.Dialogs{Permission: agents.DialogFacts{Digits: true}, Question: agents.DialogFacts{Digits: true, Text: true}}}) {
		t.Errorf("Caps = %+v", c)
	}
	if got := agents.ProjectConfigOf(k); got != ".codex/config.toml" {
		t.Errorf("ProjectConfigOf = %q", got)
	}
	if k.Vars() != nil || k.Efforts() != nil {
		t.Errorf("Vars = %q, Efforts = %q; want none: the CLI states the efforts", k.Vars(), k.Efforts())
	}
	e := k.(agents.ModelEditor)
	if got := e.WithModel(nil, "luna"); !slices.Equal(got, []string{"-m", "luna"}) {
		t.Errorf("WithModel(none) = %q, want -m luna", got)
	}
	if got := e.WithModel([]string{"-a", "never", "--model=gpt-6"}, "gpt-7"); !slices.Equal(got, []string{"-a", "never", "--model=gpt-7"}) {
		t.Errorf("WithModel(--model=) = %q, want it in place", got)
	}
}

// Rollout lines in the shape of a real one (2026-10-15): a turn's start, its token count, a clean end, and an end on
// the usage limit.
const (
	started  = `{"timestamp":"2026-10-15T11:25:22.258Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","started_at":1792063522}}` + "\n"
	tokens   = `{"timestamp":"2026-10-15T12:23:07.800Z","type":"event_msg","payload":{"type":"token_count","info":null}}` + "\n"
	item     = `{"timestamp":"2026-10-15T12:23:07.810Z","type":"response_item","payload":{"type":"message","turn_id":"t1"}}` + "\n"
	limitMsg = "You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at 6:30 PM."
	limited  = `{"timestamp":"2026-10-15T12:23:07.845Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":null,"error":{"message":"` + limitMsg + `","codex_error_info":"usage_limit_exceeded"}}}` + "\n"
	clean    = `{"timestamp":"2026-10-15T17:26:46.135Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"Implemented T-997."}}` + "\n"
	started2 = `{"timestamp":"2026-10-15T17:24:09.150Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}` + "\n"
)

// limitedAt630 is the 6:30 PM limited's message names: its next one after the line's time, on this machine's clock.
var limitedAt630 = func() time.Time {
	at := time.Date(2026, 10, 15, 12, 23, 7, 0, time.UTC).In(time.Local)
	t := time.Date(at.Year(), at.Month(), at.Day(), 18, 30, 0, 0, time.Local)
	if t.Before(at) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}()

// sameTurn: a and b are the same turn, their resets the same instant.
func sameTurn(a, b agents.Turn) bool {
	return a.ID == b.ID && a.Error == b.Error && a.Details == b.Details && a.Ended == b.Ended && a.Reset.Equal(b.Reset)
}

// The rollout of a reviewer whose brief's turn ended 2 s after its start on the usage limit (2026-12-09, trimmed,
// its ids kept): its last turn is that turn, ended on usage_limit_exceeded, its reset the date the message names
// ("try again at Dec 10th, 2026 9:00 AM", this machine's clock): no window is full.
func TestLastTurnDatedLimit(t *testing.T) {
	tail, err := os.ReadFile(filepath.Join("testdata", "limit-dated-rollout.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := codex(t).LastTurn(tail)
	if !ok || got.ID != "01a25b31-9105-78a3-b79a-9501aefaaac1" || !got.Ended {
		t.Fatalf("precondition: LastTurn = %+v, %v; want the brief's turn ended", got, ok)
	}
	if got.Error != "usage_limit_exceeded" || !strings.Contains(got.Details, "try again at Dec 10th, 2026 9:00 AM") {
		t.Errorf("Error, Details = %q, %q; want usage_limit_exceeded and its message", got.Error, got.Details)
	}
	if want := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local); !got.Reset.Equal(want) {
		t.Errorf("Reset = %v, want the message's date %v", got.Reset, want)
	}
}

// LastTurn reads the rollout's last turn event from its tail: a task_complete with an error is a hit (the
// error as codex_error_info gives it, the message its details); a clean one, a later turn start after the error, or
// the error's line cut short (no newline yet) is none; a tail with no turn event says nothing. Each says its phase:
// task_complete and turn_aborted are the turn's end (Ended), task_started its start.
func TestLastTurn(t *testing.T) {
	k := codex(t)
	for _, c := range []struct {
		name string
		tail string
		want agents.Turn
		ok   bool
	}{
		{"usage limit: hit", "cut first line\"}}\n" + started + item + limited + tokens,
			agents.Turn{ID: "t1", Error: "usage_limit_exceeded", Details: limitMsg, Ended: true, Reset: limitedAt630},
			true},
		{"clean end: no hit", started + item + clean, agents.Turn{ID: "t1", Ended: true}, true},
		{"a later turn start after the error: no hit", started + limited + started2 + item, agents.Turn{ID: "t2"}, true},
		{"the error's line cut short: no hit", started + item + limited[:len(limited)-20], agents.Turn{ID: "t1"}, true},
		{"an error info with data: its key",
			started + `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","error":{"message":"m","codex_error_info":{"http_connection_failed":{"http_status_code":502}}}}}` + "\n",
			agents.Turn{ID: "t1", Error: "http_connection_failed", Details: "m", Ended: true}, true},
		{"an interrupted turn: ended, no hit", started + `{"type":"event_msg","payload":{"type":"turn_aborted","turn_id":"t1"}}` + "\n",
			agents.Turn{ID: "t1", Ended: true}, true},
		{"no turn event in the tail", item + tokens, agents.Turn{}, false},
		{"no whole line", limited[:40], agents.Turn{}, false},
	} {
		got, ok := k.LastTurn([]byte(c.tail))
		if !sameTurn(got, c.want) || ok != c.ok {
			t.Errorf("%s: LastTurn = %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// tokenLimits is a token_count line of the shape seen 2026-10-28 with the rate limits' windows (null: none).
func tokenLimits(primary, secondary string) string {
	return `{"timestamp":"2026-10-28T15:10:55.441Z","type":"event_msg","payload":{"type":"token_count","info":null,` +
		`"rate_limits":{"limit_id":"codex","primary":` + primary + `,"secondary":` + secondary + `,"credits":null}}}` + "\n"
}

// a turn ended on the usage limit has its reset from its last token count with a window at 100% (that
// window's resets_at; both full: the later; a later count of another limit with no windows passed over), else from
// the message's clock time, else none; a full window of an earlier turn is not this turn's.
func TestLastTurnReset(t *testing.T) {
	k := codex(t)
	full := `{"used_percent":100.0,"window_minutes":300,"resets_at":1793206840}`
	part := `{"used_percent":21.0,"window_minutes":10080,"resets_at":1793775605}`
	fullWeek := `{"used_percent":100.0,"window_minutes":10080,"resets_at":1793775605}`
	noClock := `{"timestamp":"2026-10-15T12:23:07.845Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","error":{"message":"You've hit your usage limit.","codex_error_info":"usage_limit_exceeded"}}}` + "\n"
	for _, c := range []struct {
		name string
		tail string
		want time.Time
	}{
		{"the full window's resets_at", started + tokenLimits(full, part) + tokenLimits("null", "null") + limited,
			time.Unix(1793206840, 0)},
		{"both full: the later", started + tokenLimits(full, fullWeek) + limited, time.Unix(1793775605, 0)},
		{"no window full: the message's time", started + tokenLimits(part, part) + limited, limitedAt630},
		{"the message only", started + item + limited, limitedAt630},
		{"none", started + item + noClock, time.Time{}},
		{"an earlier turn's full window: not this turn's", tokenLimits(full, part) + started + noClock, time.Time{}},
	} {
		got, ok := k.LastTurn([]byte(c.tail))
		if !ok || got.Error != "usage_limit_exceeded" {
			t.Fatalf("%s: precondition: LastTurn = %+v, %v; want the limit's turn", c.name, got, ok)
		}
		if !got.Reset.Equal(c.want) {
			t.Errorf("%s: Reset = %v, want %v", c.name, got.Reset, c.want)
		}
	}
}

// Context is Codex's read of a rollout tail: its last token_count event's input tokens, that line's time (its
// fraction kept) and the cache TTL a Codex event names ("30m"). A line without token_count, a Claude assistant line
// and a time that does not parse read none.
func TestContext(t *testing.T) {
	k := codex(t)
	at := time.Date(2026, 10, 13, 10, 2, 0, 500_000_000, time.UTC)
	for _, c := range []struct {
		name, tail string
		tokens     int
		ok         bool
	}{
		{"the last token_count event",
			`{"type":"event_msg","timestamp":"2026-10-13T10:01:00Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":12}}}}` + "\n" +
				`{"type":"event_msg","timestamp":"2026-10-13T10:02:00.5Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":42}}}}` + "\n",
			42, true},
		{"a token_count without a usage", `{"type":"event_msg","timestamp":"2026-10-13T10:02:00.5Z","payload":{"type":"token_count","info":null}}` + "\n", 0, false},
		{"a Claude assistant line", `{"type":"assistant","timestamp":"2026-10-13T10:00:00Z","message":{"usage":{"input_tokens":6}}}` + "\n", 0, false},
		{"a bad time", `{"type":"event_msg","timestamp":"bad","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1}}}}` + "\n", 0, false},
	} {
		got, ok := k.Context([]byte(c.tail))
		want := agents.Context{Tokens: c.tokens}
		if c.ok {
			want = agents.Context{Tokens: c.tokens, At: at, TTL: "30m"}
		}
		if ok != c.ok || got.Tokens != want.Tokens || got.TTL != want.TTL || !got.At.Equal(want.At) {
			t.Errorf("%s: Context = %+v, %v; want %+v, %v", c.name, got, ok, want, c.ok)
		}
	}
}

// usage_limit_exceeded is a limit, its message's clock time its reset; another error is no limit.
func TestReset(t *testing.T) {
	k := codex(t)
	at := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	if r, ok := k.Reset("usage_limit_exceeded", limitMsg, at); !ok || !r.Equal(time.Date(2026, 10, 30, 18, 30, 0, 0, time.UTC)) {
		t.Errorf("usage limit: %v, %v; want 18:30 that day, limited", r, ok)
	}
	if r, ok := k.Reset("http_connection_failed", "try again at 6:30 PM", at); ok || !r.IsZero() {
		t.Errorf("a failed connection: %v, %v; want no limit", r, ok)
	}
}

// a rollout's first line, its session_meta, names the session: its id, cwd and start (the payload's
// timestamp, its fraction kept, else the line's); any other line names none. A rollout whose source is no plain string
// "cli" (a child's: the guardian's {"subagent":{"other":"guardian"}}, or a spawn_agent child's) or that names a
// parent_thread_id is a child's and names none.
func TestSessionMeta(t *testing.T) {
	k := codex(t)
	if !k.Caps().Sessions {
		t.Error("Caps.Sessions: launch reports a fresh start's rollout")
	}
	s, ok := k.Session([]byte(`{"timestamp":"2026-10-30T09:00:01.500Z","type":"session_meta","payload":{"id":"cx-1",` +
		`"source":"cli","timestamp":"2026-10-30T09:00:00.250Z","cwd":"/w/L-01","originator":"codex_cli_rs"}}` + "\n"))
	if !ok || s.ID != "cx-1" || s.Cwd != "/w/L-01" || !s.Started.Equal(time.Date(2026, 10, 30, 9, 0, 0, 250e6, time.UTC)) {
		t.Errorf("session_meta: %+v %v", s, ok)
	}
	s, ok = k.Session([]byte(`{"timestamp":"2026-10-30T09:00:01Z","type":"session_meta","payload":{"id":"cx-2",` +
		`"source":"cli","cwd":"/w"}}`))
	if !ok || !s.Started.Equal(time.Date(2026, 10, 30, 9, 0, 1, 0, time.UTC)) {
		t.Errorf("no payload timestamp: the line's: %+v %v", s, ok)
	}
	s, ok = k.Session([]byte(`{"type":"session_meta","payload":{"id":"cx-3","source":"cli","cwd":"/w"}}`))
	if !ok || s.ID != "cx-3" || !s.Started.IsZero() {
		t.Errorf("a parent's rollout without a timestamp: %+v %v", s, ok)
	}
	for _, line := range []string{`{"type":"event_msg","payload":{"type":"task_started"}}`, `not json`,
		`{"type":"session_meta","payload":{"cwd":"/w"}}`,
		`{"type":"session_meta","payload":{"id":"cx-4","source":{"subagent":{"other":"guardian"}},"thread_source":"guardian_review","parent_thread_id":"cx-parent","cwd":"/w"}}`,
		`{"type":"session_meta","payload":{"id":"cx-5","source":{"subagent":{"thread_spawn":{"parent_thread_id":"cx-parent","depth":1}}},"parent_thread_id":"cx-parent","cwd":"/w"}}`,
		`{"type":"session_meta","payload":{"id":"cx-6","source":"cli","parent_thread_id":"cx-parent","cwd":"/w"}}`,
	} {
		if got, ok := k.Session([]byte(line)); ok {
			t.Errorf("%s: a child's rollout names no session, got %+v", line, got)
		}
	}
}

// a start with an effort sets -c model_reasoning_effort=<effort> once, in place of the args' own (each spelling),
// the other args where they were; without one the args are as given.
func TestStartEffort(t *testing.T) {
	k := codex(t)
	for _, args := range [][]string{
		{"-m", "luna", "-c", "model_reasoning_effort=high", "-p", "prof"},
		{"-m", "luna", "--config", "model_reasoning_effort = high", "-p", "prof"},
		{"-m", "luna", "-c=model_reasoning_effort=high", "-p", "prof"},
		{"-m", "luna", "--config=model_reasoning_effort=high", "-p", "prof"},
		{"-m", "luna", "-cmodel_reasoning_effort=high", "-p", "prof"},
		{"-m", "luna", "-p", "prof"},
	} {
		got := start(t, k, agents.Start{Args: args, Effort: "xhigh"})
		want := slices.Concat(fixed, []string{"-m", "luna", "-p", "prof", "-c", "model_reasoning_effort=xhigh"})
		if !slices.Equal(got, want) {
			t.Errorf("start(%q, xhigh) = %q, want %q", args, got, want)
		}
	}
	args := []string{"-m", "luna", "-c", "model_reasoning_effort=high"}
	if got := start(t, k, agents.Start{Args: args}); !slices.Equal(got, slices.Concat(fixed, args)) {
		t.Errorf("no effort: args as given: %q", got)
	}
}

// the start dir's committed .codex/config.toml outranks the type's policy flags (Codex refuses a repeated flag, and a
// CLI flag outranks its config file): a top-level sandbox_mode drops the args' -s pair, a top-level approval_policy
// their -a pair, in each spelling; a key under a [table], a file that does not parse, or no file: the args as they
// are. The update check and prompt history are the args' alone: a project's check_for_update_on_startup or
// history.persistence drops nothing.
func TestStartProjectConfig(t *testing.T) {
	k := codex(t)
	seed := config.UpgradeKindArgs["codex"]
	if !slices.Contains(seed, "-s") || !slices.Contains(seed, "-a") {
		t.Fatalf("precondition: the seed carries -s and -a: %q", seed)
	}
	all := slices.Concat(fixed, seed)
	noSandbox := slices.Concat(fixed, []string{"-a", "never", "-c", "check_for_update_on_startup=false", "-c", "history.persistence=none"})
	noApproval := slices.Concat(fixed, []string{"-s", "workspace-write", "-c", "check_for_update_on_startup=false", "-c", "history.persistence=none"})
	neither := slices.Concat(fixed, []string{"-c", "check_for_update_on_startup=false", "-c", "history.persistence=none"})
	for _, c := range []struct {
		name, file string
		want       []string
	}{
		{"absent", "", all},
		{"sets neither key", "model = \"gpt-6\"\n", all},
		{"sets sandbox_mode: no -s", "# mine\nsandbox_mode = \"read-only\"\n", noSandbox},
		{"sets approval_policy: no -a", "approval_policy = \"on-request\"\n", noApproval},
		{"sets both", "sandbox_mode = 'danger-full-access'\n\"approval_policy\" = \"never\"\n", neither},
		{"sets check_for_update_on_startup: the args' -c stays", "check_for_update_on_startup = true\n", all},
		{"a multi-line value before the key", "notify = [\n  \"a]\",\n  [\"b\"],\n]\nsandbox_mode = \"read-only\" # c\n",
			noSandbox},
		{"a multi-line string before the key", "x = \"\"\"\nsandbox_mode = 1\n\"\"\"\napproval_policy = \"never\"\n", noApproval},
		{"the keys under a table: not top-level", "model = \"m\"\n[profiles.x]\nsandbox_mode = \"read-only\"\napproval_policy = \"never\"\n", all},
		{"does not parse: as absent", "sandbox_mode \"read-only\"\n", all},
		{"a part that does not parse: as absent", "sandbox_mode = \"read-only\"\n[t]\nwhat ever\n", all},
		{"an open value: as absent", "approval_policy = \"never\"\nx = [1,\n", all},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := start(t, k, agents.Start{Args: seed, Dir: lane(t, c.file)}); !slices.Equal(got, c.want) {
				t.Errorf("start =\n %q\nwant\n %q", got, c.want)
			}
		})
	}
	// No start dir: no file is read.
	if got := start(t, k, agents.Start{Args: seed}); !slices.Equal(got, all) {
		t.Errorf("no dir: %q", got)
	}
	// Each spelling of the pair goes, the rest of the args stay in their order.
	both := lane(t, "sandbox_mode = \"x\"\napproval_policy = \"never\"\n")
	for _, args := range [][]string{
		{"-m", "luna", "-s", "read-only", "-a", "never", "-p", "prof"},
		{"-m", "luna", "--sandbox", "read-only", "--ask-for-approval", "never", "-p", "prof"},
		{"-m", "luna", "--sandbox=read-only", "--ask-for-approval=never", "-p", "prof"},
		{"-m", "luna", "-sread-only", "-anever", "-p", "prof"},
	} {
		if got, w := start(t, k, agents.Start{Args: args, Dir: both}), slices.Concat(fixed, []string{"-m", "luna", "-p", "prof"}); !slices.Equal(got, w) {
			t.Errorf("args %q with both keys set: %q, want %q", args, got, w)
		}
	}
	// A project that sets neither: no flag is dropped, and the kind adds none of its own.
	if got := start(t, k, agents.Start{Args: []string{"-m", "luna"}, Dir: lane(t, "")}); !slices.Equal(got, slices.Concat(fixed, []string{"-m", "luna"})) {
		t.Errorf("no policy args: %q, want the fixed flag and the args alone", got)
	}
}

// A custom role's singleton policy flag replaces the type's (Codex refuses a repeated flag): the role's -s/--sandbox or
// -a/--ask-for-approval, in each spelling, drops the type's same flag and stays a single one, while the project file's
// top-level key still drops both; a resume carries the same. Every other arg stays in its place.
func TestStartRolePolicyFlags(t *testing.T) {
	k := codex(t)
	seed := config.UpgradeKindArgs["codex"]
	if !slices.Equal(seed[:4], []string{"-s", "workspace-write", "-a", "never"}) {
		t.Fatalf("precondition: the seed carries -s and -a first: %q", seed)
	}
	rest := []string{"-c", "check_for_update_on_startup=false", "-c", "history.persistence=none"}
	both := lane(t, "sandbox_mode = \"x\"\napproval_policy = \"never\"\n")
	for _, c := range []struct {
		name   string
		role   []string
		dir    string
		resume string
		want   []string
	}{
		{"-s replaces the type's", []string{"-s", "read-only"}, "",
			"", slices.Concat(fixed, []string{"-a", "never"}, rest, []string{"-s", "read-only"})},
		{"--sandbox replaces the type's", []string{"--sandbox=read-only"}, "",
			"", slices.Concat(fixed, []string{"-a", "never"}, rest, []string{"--sandbox=read-only"})},
		{"the attached short spelling", []string{"-sread-only"}, "",
			"", slices.Concat(fixed, []string{"-a", "never"}, rest, []string{"-sread-only"})},
		{"-a replaces the type's", []string{"-a", "on-request"}, "",
			"", slices.Concat(fixed, []string{"-s", "workspace-write"}, rest, []string{"-a", "on-request"})},
		{"--ask-for-approval replaces the type's", []string{"--ask-for-approval=on-request"}, "",
			"", slices.Concat(fixed, []string{"-s", "workspace-write"}, rest, []string{"--ask-for-approval=on-request"})},
		{"the role sets both", []string{"-s", "read-only", "-a", "on-request"}, "",
			"", slices.Concat(fixed, rest, []string{"-s", "read-only", "-a", "on-request"})},
		{"the project file drops both", []string{"-s", "read-only", "-a", "on-request"}, both,
			"", slices.Concat(fixed, rest)},
		{"a resume carries the same one", []string{"-s", "read-only"}, "",
			"cx-1", slices.Concat([]string{"resume", "cx-1"}, fixed, []string{"-a", "never"}, rest, []string{"-s", "read-only"})},
		{"a role flag no policy key touches stays in its place", []string{"-p", "prof"}, "",
			"", slices.Concat(fixed, seed, []string{"-p", "prof"})},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := start(t, k, agents.Start{Args: seed, RoleArgs: c.role, Dir: c.dir, Resume: c.resume})
			if !slices.Equal(got, c.want) {
				t.Errorf("start =\n %q\nwant\n %q", got, c.want)
			}
			if n := singleton(got, "-s", "--sandbox"); n > 1 {
				t.Errorf("start carries -s %d times: %q", n, got)
			}
			if n := singleton(got, "-a", "--ask-for-approval"); n > 1 {
				t.Errorf("start carries -a %d times: %q", n, got)
			}
		})
	}
}

// A custom role's -c model_reasoning_effort is replaced by a start's effort, as the type's is: one setting, the start's;
// without a start effort the role's own stays.
func TestStartRoleEffort(t *testing.T) {
	k := codex(t)
	role := []string{"-c", "model_reasoning_effort=low"}
	if got, w := start(t, k, agents.Start{RoleArgs: role}), slices.Concat(fixed, role); !slices.Equal(got, w) {
		t.Errorf("no start effort: %q, want the role's own %q", got, w)
	}
	if got, w := start(t, k, agents.Start{RoleArgs: role, Effort: "high"}), slices.Concat(fixed,
		[]string{"-c", "model_reasoning_effort=high"}); !slices.Equal(got, w) {
		t.Errorf("a start effort over the role's: %q, want %q", got, w)
	}
}

// singleton is how many times args set the policy flag of short/long (each spelling): the check that a start carries a
// singleton once.
func singleton(args []string, short, long string) int {
	n := 0
	for _, a := range args {
		if a == short || a == long || strings.HasPrefix(a, long+"=") ||
			strings.HasPrefix(a, short) && len(a) > len(short) && !strings.HasPrefix(a, "--") {
			n++
		}
	}
	return n
}

// Every start keeps Codex's shell from opening a terminal session (what the model types into one runs no hook), a lead's
// and one with no kit too, unless the project's file, the type's args or the role's set the key.
func TestStartNoTTY(t *testing.T) {
	k := codex(t)
	const off, on = "features.unified_exec_tty=false", "features.unified_exec_tty=true"
	set := []string{"-c", on}
	for _, c := range []struct {
		name      string
		in        agents.Start
		off, back int // how often each stands in the argv
	}{
		{"a plain start", agents.Start{}, 1, 0},
		{"with a kit, trimmed, resumed", agents.Start{Kit: "/kit", TrimUser: true, Resume: "s1"}, 1, 0},
		{"the project's file sets another feature", agents.Start{Dir: lane(t, "[features]\nweb_search = true\n")}, 1, 0},
		{"the project's file sets it", agents.Start{Dir: lane(t, "[features]\nunified_exec_tty = true\n")}, 0, 0},
		{"the type's args set it", agents.Start{Args: set}, 0, 1},
		{"the role's args set it", agents.Start{RoleArgs: set}, 0, 1},
	} {
		got := start(t, k, c.in)
		count := func(word string) (n int) {
			for _, w := range got {
				if w == word {
					n++
				}
			}
			return n
		}
		if count(off) != c.off || count(on) != c.back {
			t.Errorf("%s: %q, want %q %d times and %q %d times", c.name, got, off, c.off, on, c.back)
		}
	}
}

// a trimmed start (every agent but a lead) turns off the user's plugins, the app connectors and the bundled skills,
// after the write dirs; an untrimmed start carries none of the three. A key the project's
// .codex/config.toml sets is left to it, in each form TOML gives it (dotted, under its table, quoted, or an entry of a
// table assigned whole), and so is a key the type's args set; the other keys still go. A key of another table, a
// commented line, a bare table header or a file that does not parse skips nothing.
func TestStartTrimUser(t *testing.T) {
	k := codex(t)
	const plugins, apps, bundled = "features.plugins=false", "features.apps=false", "skills.bundled.enabled=false"
	want := func(keys ...string) []string {
		out := slices.Clone(fixed)
		for _, key := range keys {
			out = append(out, "-c", key)
		}
		return out
	}
	if got := start(t, k, agents.Start{Dir: lane(t, "")}); !slices.Equal(got, want()) {
		t.Fatalf("precondition: an untrimmed start carries no trim switch: %q", got)
	}
	for _, c := range []struct {
		name, file string
		want       []string
	}{
		{"no project file: all three", "", want(plugins, apps, bundled)},
		{"a file setting other keys: all three", "model = \"m\"\n[features]\nweb_search = true\n[skills]\n", want(plugins, apps, bundled)},
		{"a dotted key", "features.plugins = true\n", want(apps, bundled)},
		{"a dotted key, spaced and quoted", "\"features\" . 'apps' = true\n", want(plugins, bundled)},
		{"under its table", "model = \"m\"\n\n[features] # mine\nplugins = true\napps = true\n", want(bundled)},
		{"a table two deep", "[skills.bundled]\nenabled = true\n", want(plugins, apps)},
		{"a dotted key under a table", "[skills]\nbundled.enabled = true\n", want(plugins, apps)},
		{"a table assigned whole: its entries are set, its other keys are not", "features = { plugins = true }\n", want(apps, bundled)},
		{"a table assigned whole, under a table", "[skills]\nbundled = { enabled = true }\n", want(plugins, apps)},
		{"all three set", "features.plugins = false\nfeatures.apps = true\n[skills.bundled]\nenabled = true\n", want()},
		{"the key in another table", "[profiles.x.features]\nplugins = true\n[other]\nfeatures.apps = true\n", want(plugins, apps, bundled)},
		{"the table left for another", "[features]\n[mcp_servers.x]\nplugins = true\n", want(plugins, apps, bundled)},
		{"a commented key", "# features.plugins = true\n[features]\n# apps = true\n", want(plugins, apps, bundled)},
		{"a key after a multi-line value in its table", "[features]\nx = [\n  \"plugins = 1\",\n]\napps = true\n", want(plugins, bundled)},
		{"does not parse: as absent", "what ever\nfeatures.plugins = true\n", want(plugins, apps, bundled)},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := start(t, k, agents.Start{TrimUser: true, Dir: lane(t, c.file)}); !slices.Equal(got, c.want) {
				t.Errorf("start =\n %q\nwant\n %q", got, c.want)
			}
		})
	}
	// The write dirs come first, one --add-dir each; a resume is trimmed like a fresh start.
	got := start(t, k, agents.Start{TrimUser: true, WriteDirs: []string{"/reviews", "/research"}, Resume: "cx-1"})
	if w := slices.Concat([]string{"resume", "cx-1"}, fixed, []string{"--add-dir", "/reviews", "--add-dir", "/research"},
		want(plugins, apps, bundled)[len(fixed):]); !slices.Equal(got, w) {
		t.Errorf("a trimmed resume with two write dirs:\n %q\nwant\n %q", got, w)
	}
	// A key the type's args set stays as they set it.
	typed := []string{"-c", "features.apps=true"}
	if got, w := start(t, k, agents.Start{Args: typed, TrimUser: true}), slices.Concat(fixed, typed,
		[]string{"-c", plugins, "-c", bundled}); !slices.Equal(got, w) {
		t.Errorf("the args set features.apps:\n %q\nwant\n %q", got, w)
	}
	// A key a custom role's args set stays as they set it too: no trim switch for it follows them.
	role := []string{"-c", "features.plugins=true"}
	if got, w := start(t, k, agents.Start{RoleArgs: role, TrimUser: true}), slices.Concat(fixed, role,
		[]string{"-c", apps, "-c", bundled}); !slices.Equal(got, w) {
		t.Errorf("the role's args set features.plugins:\n %q\nwant\n %q", got, w)
	}
}

// home is a user home whose Codex dir (codexHome, else <home>/.codex) holds config (a config.toml; "": none) and the
// skills dirs named (each with a SKILL.md, but one named "empty"): the home's environment.
func home(t *testing.T, codexHome bool, config string, skills ...string) func(string) string {
	t.Helper()
	h := t.TempDir()
	env := map[string]string{"HOME": h}
	dir := filepath.Join(h, ".codex")
	if codexHome {
		dir = filepath.Join(t.TempDir(), "cx")
		env["CODEX_HOME"] = dir
	}
	if config != "" {
		write(t, filepath.Join(dir, "config.toml"), config)
	}
	for _, s := range skills {
		if s == "empty" {
			if err := os.MkdirAll(filepath.Join(dir, "skills", s), 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		write(t, filepath.Join(dir, "skills", s, "SKILL.md"), "---\nname: x\n---\n")
	}
	return func(k string) string { return env[k] }
}

// a trimmed start switches off each skill of the user's skills dir by name ($CODEX_HOME, default ~/.codex: skills/,
// its dot dirs and a dir without a SKILL.md left out) in one -c skills.config after the three feature keys; not passed
// when the project's config sets skills.config (as a key or as [[skills.config]] tables), the type's args or a custom
// role's args do, with no skill dir, or on an untrimmed start.
func TestStartTrimUserSkills(t *testing.T) {
	k := codex(t)
	trim := []string{"-c", "features.plugins=false", "-c", "features.apps=false", "-c", "skills.bundled.enabled=false"}
	want := func(args []string, skills ...string) []string {
		out := slices.Concat(fixed, args, trim)
		for _, s := range skills {
			out = append(out, "-c", s)
		}
		return out
	}
	const img = `skills.config=[{name="codex-img",enabled=false}]`
	for _, c := range []struct {
		name    string
		env     func(string) string
		project string
		args    []string
		role    []string
		want    []string
	}{
		{"the user's skills dir has codex-img, the project sets nothing", home(t, false, "", "codex-img", ".system"), "", nil, nil,
			want(nil, img)},
		{"a dir without a SKILL.md is no skill: no entry for it", home(t, false, "", "codex-img", "empty"), "", nil, nil, want(nil, img)},
		{"only a dir without a SKILL.md: no skills.config", home(t, false, "", "empty"), "", nil, nil, want(nil)},
		{"two skills, under $CODEX_HOME: one list, sorted", home(t, true, "", "b", "a"), "", nil, nil,
			want(nil, `skills.config=[{name="a",enabled=false},{name="b",enabled=false}]`)},
		{"the project's config sets skills.config: not passed", home(t, false, "", "codex-img"),
			"[skills]\nconfig = [{ name = \"x\", enabled = true }]\n", nil, nil, want(nil)},
		{"the project's config sets it as tables: not passed", home(t, false, "", "codex-img"),
			"[[skills.config]]\nname = \"x\"\nenabled = true\n", nil, nil, want(nil)},
		{"the type's args set it: theirs alone", home(t, false, "", "codex-img"), "", []string{"-c", "skills.config=[]"}, nil,
			want([]string{"-c", "skills.config=[]"})},
		{"the role's args set it: theirs alone", home(t, false, "", "codex-img"), "", nil, []string{"-c", "skills.config=[]"},
			want([]string{"-c", "skills.config=[]"})},
		{"no skills dir", home(t, false, ""), "", nil, nil, want(nil)},
		{"no home in the environment", noHome, "", nil, nil, want(nil)},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := agents.Start{Args: c.args, RoleArgs: c.role, TrimUser: true, Dir: lane(t, c.project), Env: c.env}
			if got := start(t, k, in); !slices.Equal(got, c.want) {
				t.Errorf("start =\n %q\nwant\n %q", got, c.want)
			}
		})
	}
	got := start(t, k, agents.Start{Env: home(t, false, "", "codex-img")})
	if w := slices.Clone(fixed); !slices.Equal(got, w) {
		t.Errorf("an untrimmed start = %q, want %q", got, w)
	}
}

// a lane's start (a worker, the owner's drive agent: StrictMCP) switches off each MCP server of the user's
// config.toml ($CODEX_HOME or ~/.codex) that the project does not declare, each by Codex's own key `enabled = false`,
// obor's own never; a lead's or a role agent's start switches off none. The project declares a server by name in its
// .codex/config.toml, a name with a space or a dot as the config stores it. A name that needs quotes is one inline
// table at mcp_servers, before the trim (a dotted key cannot carry a quoted part).
func TestStartLaneMCPServers(t *testing.T) {
	k := codex(t)
	trim := []string{"-c", "features.plugins=false", "-c", "features.apps=false", "-c", "skills.bundled.enabled=false"}
	opts := func(keys ...string) []string {
		var out []string
		for _, key := range keys {
			out = append(out, "-c", key)
		}
		return out
	}
	const user = "[mcp_servers.a]\ncommand = \"a\"\n[mcp_servers.b]\ncommand = \"b\"\n[mcp_servers.obor]\ncommand = \"x\"\n"
	if got, w := start(t, k, agents.Start{Dir: lane(t, ""), Env: home(t, false, user)}), slices.Clone(fixed); !slices.Equal(got, w) {
		t.Fatalf("precondition: an untrimmed start switches off no server:\n %q\nwant\n %q", got, w)
	}
	for _, c := range []struct {
		name          string
		codexHome     bool
		user, project string
		notLane       bool // a role agent's start: trimmed, not a lane's
		before        []string
	}{
		{"no project file: the user's a and b, obor never", false, user, "", false,
			opts("mcp_servers.a.enabled=false", "mcp_servers.b.enabled=false")},
		{"a server the project's config defines is left to it", false, user, "[mcp_servers.b]\ncommand = \"b\"\n", false,
			opts("mcp_servers.a.enabled=false")},
		{"$CODEX_HOME's config: the user's servers", true, user, "", false,
			opts("mcp_servers.a.enabled=false", "mcp_servers.b.enabled=false")},
		{"a name that needs quotes: one inline table before the trim",
			false, "[mcp_servers.\"a b\"]\ncommand = \"x\"\n[mcp_servers.c]\ncommand = \"c\"\n", "", false,
			opts(`mcp_servers={"a b"={enabled=false}}`, "mcp_servers.c.enabled=false")},
		{"a quoted name in the user's config and the project's: left to it, as the config stores it", false,
			"[mcp_servers.\"a b\"]\ncommand = \"u\"\n", "[mcp_servers.\"a b\"]\ncommand = \"p\"\n", false, nil},
		{"a dotted name in the user's config and the project's: left to it", false,
			"[mcp_servers.\"a.b\"]\ncommand = \"u\"\n", "[mcp_servers.\"a.b\"]\ncommand = \"p\"\n", false, nil},
		{"a dotted name is not the project's [mcp_servers.a.b]: switched off", false,
			"[mcp_servers.\"a.b\"]\ncommand = \"u\"\n", "[mcp_servers.a.b]\ncommand = \"p\"\n", false,
			opts(`mcp_servers={"a.b"={enabled=false}}`)},
		{"a role agent's start: the user's servers stay", false, user, "", true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := agents.Start{TrimUser: true, StrictMCP: !c.notLane, Dir: lane(t, c.project), Env: home(t, c.codexHome, c.user)}
			if got, w := start(t, k, in), slices.Concat(fixed, c.before, trim); !slices.Equal(got, w) {
				t.Errorf("start =\n %q\nwant\n %q", got, w)
			}
		})
	}
	// No server to switch off: no user config, one that does not parse, no home in the environment.
	for _, c := range []struct {
		name string
		env  func(string) string
	}{
		{"no user config", home(t, false, "")},
		{"a user config that does not parse", home(t, false, "what ever\n")},
		{"no home in the environment", noHome},
	} {
		in := agents.Start{TrimUser: true, StrictMCP: true, Dir: lane(t, ""), Env: c.env}
		if got, w := start(t, k, in), slices.Concat(fixed, trim); !slices.Equal(got, w) {
			t.Errorf("%s: start =\n %q\nwant\n %q", c.name, got, w)
		}
	}
}

// withOpt: argv holds the option -c opt.
func withOpt(argv []string, opt string) bool {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == "-c" && argv[i+1] == opt {
			return true
		}
	}
	return false
}

// a start with NoSubagents carries -c agents.enabled=false (the role that sets it is roles.NoSubagents); a start
// without it does not. A key the project's .codex/config.toml sets is left to it, and so is one the type's args set.
func TestStartNoSubagents(t *testing.T) {
	k := codex(t)
	const off = "agents.enabled=false"
	if got := start(t, k, agents.Start{}); withOpt(got, off) {
		t.Fatalf("precondition: no NoSubagents, no switch: %q", got)
	}
	if got := start(t, k, agents.Start{NoSubagents: true}); !withOpt(got, off) {
		t.Errorf("NoSubagents: no -c %s: %q", off, got)
	}
	if got := start(t, k, agents.Start{NoSubagents: true, Dir: lane(t, "[agents]\nenabled = true\n")}); withOpt(got, off) {
		t.Errorf("the project sets agents.enabled: %q", got)
	}
	if got := start(t, k, agents.Start{Args: []string{"-c", "agents.enabled=true"}, NoSubagents: true}); withOpt(got, off) {
		t.Errorf("the args set agents.enabled: %q", got)
	}
	if got := start(t, k, agents.Start{RoleArgs: []string{"-c", "agents.enabled=true"}, NoSubagents: true}); withOpt(got, off) {
		t.Errorf("the role's args set agents.enabled: %q", got)
	}
}

// a lane's start whose args, the type's or a custom role's, set a key under mcp_servers (another server than the user's
// quoted one; -c or --config, with = or not, attached or not, dotted or the whole table; the type's args or
// agents.kinds.codex.args, which follow them) is refused, the error naming the key and the project's
// .codex/config.toml; a role agent's start takes them.
func TestStartLaneArgsMCPRefused(t *testing.T) {
	k := codex(t)
	env := home(t, false, "[mcp_servers.\"private.server\"]\ncommand = \"u\"\n")
	if _, err := agents.StartOf(k, agents.Start{TrimUser: true, StrictMCP: true, Dir: lane(t, ""), Env: env}); err != nil {
		t.Fatalf("precondition: a lane's start without such args is made: %v", err)
	}
	for _, c := range []struct {
		args []string
		key  string
	}{
		{[]string{"-a", "never", "-c", `mcp_servers.project.command="project"`}, "mcp_servers.project.command"},
		{[]string{"--config", `mcp_servers.project.args=["x"]`}, "mcp_servers.project.args"},
		{[]string{"-c=mcp_servers.project.command=\"p\""}, "mcp_servers.project.command"},
		{[]string{"-a", "never", "-cmcp_servers.project.command=\"p\""}, "mcp_servers.project.command"},
		{[]string{"-a", "never", "--config=mcp_servers={project={command=\"p\"}}"}, "mcp_servers"},
		{[]string{"-a", "never", "-m", "gpt-6", "-c", " mcp_servers.x.enabled = true"}, "mcp_servers.x.enabled"},
	} {
		_, err := agents.StartOf(k, agents.Start{Args: c.args, TrimUser: true, StrictMCP: true, Dir: lane(t, ""), Env: env})
		want := "kind codex: start: a lane's MCP servers come from the project's .codex/config.toml; move " + c.key + " there"
		if err == nil || err.Error() != want {
			t.Errorf("args %q: start error %v, want %q", c.args, err, want)
		}
		if _, err := agents.StartOf(k, agents.Start{Args: c.args, TrimUser: true, Dir: lane(t, ""), Env: env}); err != nil {
			t.Errorf("args %q: a role agent's start: %v, want made", c.args, err)
		}
	}
	// A custom role's args are checked the same way: a lane's start refuses them, a role agent's takes them.
	for _, c := range []struct {
		role []string
		key  string
	}{
		{[]string{"-c", `mcp_servers.role.command="r"`}, "mcp_servers.role.command"},
		{[]string{"-a", "never", "--config=mcp_servers={role={command=\"r\"}}"}, "mcp_servers"},
	} {
		_, err := agents.StartOf(k, agents.Start{RoleArgs: c.role, TrimUser: true, StrictMCP: true, Dir: lane(t, ""), Env: env})
		want := "kind codex: start: a lane's MCP servers come from the project's .codex/config.toml; move " + c.key + " there"
		if err == nil || err.Error() != want {
			t.Errorf("role args %q: start error %v, want %q", c.role, err, want)
		}
		if _, err := agents.StartOf(k, agents.Start{RoleArgs: c.role, TrimUser: true, Dir: lane(t, ""), Env: env}); err != nil {
			t.Errorf("role args %q: a role agent's start: %v, want made", c.role, err)
		}
	}
}

// each entry point through the config (config.Model.LaunchOf: a worker, the owner's drive agent, a role agent): the
// lane's two refuse args under mcp_servers, the role agent's does not.
func TestStartEntryPoints(t *testing.T) {
	k := codex(t)
	dir := lane(t, "[profiles.\"my.p\"]\nmodel = \"p\"\n")
	mcpArgs := []string{"-a", "never", "-c", `mcp_servers.x.command="x"`}
	for _, role := range []string{"worker", roles.Driver, "reviewer"} {
		in := agents.Start{Dir: dir, Env: noHome}
		if _, err := (config.Model{Kind: "codex", Args: []string{"-a", "never"}}).LaunchOf(k, role, in); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		_, err := (config.Model{Kind: "codex", Args: mcpArgs}).LaunchOf(k, role, in)
		if lane := role != "reviewer"; (err != nil) != lane {
			t.Errorf("%s with args under mcp_servers: error %v, want refused %v", role, err, lane)
		}
	}
}

// config validate notes a config file that does not parse, naming the file and the parse error; none for a clean or
// absent one.
func TestProjectWarnings(t *testing.T) {
	k := codex(t)
	pc, ok := k.(agents.ProjectChecker)
	if !ok {
		t.Fatal("codex reads no project file")
	}
	for file, want := range map[string]int{"": 0, "model = \"m\"\n": 0, "sandbox_mode = \"x\"\n[t]\nwhat ever\n": 1, "what ever\n": 1} {
		if got := pc.ProjectWarnings(lane(t, file), nil); len(got) != want {
			t.Errorf("%q: warnings %q, want %d", file, got, want)
		}
	}
	got := pc.ProjectWarnings(lane(t, "what ever\n"), nil)
	if len(got) != 1 || !strings.HasPrefix(got[0], ".codex/config.toml: does not parse: toml: ") ||
		!strings.HasSuffix(got[0], ": obor's start flags apply as if it were absent") {
		t.Errorf("warnings %q, want the file and the parse error", got)
	}
}

// host is a Mac whose codex on the PATH links into a Homebrew version dir, whose files carry flags
// (com.apple.quarantine; none: not set).
func host(flags map[string]uint32) agents.InstallHost {
	const link, ver = "/opt/homebrew/bin/codex", "/opt/homebrew/Caskroom/codex/0.167.0"
	return agents.InstallHost{
		GOOS: "darwin",
		LookPath: func(name string) (string, error) {
			if name != "codex" {
				return "", fs.ErrNotExist
			}
			return link, nil
		},
		Resolve: func(p string) (string, error) {
			if p == link {
				return ver + "/bin/codex", nil
			}
			return p, nil
		},
		Quarantine: func(p string) (uint32, bool) { f, ok := flags[p]; return f, ok },
	}
}

// the package's files (codex, codex-code-mode-host, codex-exec-server, beside the resolved codex) whose
// com.apple.quarantine lacks the user-approved bit (0x0040) make one setup warning and one start refusal, each naming
// them, the code-mode host's timeout and the fix on the package's version dir; an approved file is left out, and with
// none left neither is said (the bridge's read of the install: plugin's TestInstallCheck).
func TestInstallCheck(t *testing.T) {
	k := codex(t)
	const ver = "/opt/homebrew/Caskroom/codex/0.167.0"
	const hostBin = ver + "/bin/codex-code-mode-host"
	fix := "xattr -dr com.apple.quarantine " + ver
	for _, tc := range []struct {
		name  string
		flags map[string]uint32
		want  string // "" none; else the files the lines name
	}{
		{"the host quarantined", map[string]uint32{hostBin: 0x0181}, hostBin},
		{"the host the user approved", map[string]uint32{hostBin: 0x01c1}, ""},
		{"a browser's flags", map[string]uint32{hostBin: 0x0083}, hostBin},
		{"all three, in the package's order", map[string]uint32{ver + "/bin/codex-exec-server": 0x0181, hostBin: 0x0181,
			ver + "/bin/codex": 0x0181}, ver + "/bin/codex, " + hostBin + ", " + ver + "/bin/codex-exec-server"},
		{"one approved among them", map[string]uint32{ver + "/bin/codex": 0x01c1, hostBin: 0x0181}, hostBin},
		{"nothing quarantined", nil, ""},
	} {
		h := host(tc.flags)
		warnings := k.(agents.InstallChecker).InstallWarnings(h)
		refusal := k.(agents.StartChecker).StartRefusal(h)
		if tc.want == "" {
			if len(warnings) != 0 || refusal != "" {
				t.Errorf("%s: want nothing, got %q, %q", tc.name, warnings, refusal)
			}
			continue
		}
		if w := tc.want + " carry com.apple.quarantine: macOS may never start them, and every tool call then times out " +
			"negotiating with the code-mode host; fix: " + fix; len(warnings) != 1 || warnings[0] != w {
			t.Errorf("%s: warnings %q, want %q", tc.name, warnings, w)
		}
		if w := "codex is quarantined: " + tc.want + " carry com.apple.quarantine and macOS may never start them, so " +
			"every tool call of the session would time out negotiating with the code-mode host; a Codex start is refused " +
			"until the owner clears the flag: " + fix + " (obor applies no fix)"; refusal != w {
			t.Errorf("%s: refusal %q, want %q", tc.name, refusal, w)
		}
	}
}

// catalogFixture is a `codex debug models` answer: terra takes no max (and no ultra), luna no ultra.
const catalogFixture = `{"models":[
 {"slug":"gpt-6.1-terra","supported_reasoning_levels":[
   {"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"}]},
 {"slug":"gpt-6.1-luna","supported_reasoning_levels":[
   {"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"}]}
]}`

// The efforts are the model's own catalog entry: an effort the model lists passes, one it lacks is refused (another
// model's list never stands in), and a model the catalog lacks (or a start that names none) warns and passes.
func TestEffortsPerModel(t *testing.T) {
	k := codexCatalog(t, catalogFixture)
	lister, ok := k.(agents.EffortLister)
	if !ok {
		t.Fatalf("precondition: the kind answers efforts")
	}
	for _, c := range []struct {
		name, model, effort string
		list                []string
		warning             string
		passes              bool
	}{
		{"a model's effort", "gpt-6.1-terra", "high", []string{"low", "medium", "high", "xhigh"}, "", true},
		{"a model without max refuses it", "gpt-6.1-terra", "max", []string{"low", "medium", "high", "xhigh"}, "", false},
		{"a model without ultra refuses it", "gpt-6.1-luna", "ultra",
			[]string{"low", "medium", "high", "xhigh", "max"}, "", false},
		{"a model takes its own max", "gpt-6.1-luna", "max",
			[]string{"low", "medium", "high", "xhigh", "max"}, "", true},
		{"a model the catalog lacks warns and passes", "gpt-0-bogus", "max", nil, `lists no model "gpt-0-bogus"`, true},
		{"a start that names no model warns and passes", "", "max", nil, "names no model", true},
	} {
		list, ok := lister.EffortList(c.model, nil)
		if !ok {
			t.Fatalf("%s: the kind answered no list", c.name)
		}
		if !slices.Equal(list.List, c.list) {
			t.Errorf("%s: list = %q, want %q", c.name, list.List, c.list)
		}
		if c.warning != "" && !strings.Contains(list.Warning, c.warning) {
			t.Errorf("%s: warning = %q, want it to name %q", c.name, list.Warning, c.warning)
		}
		if err := agents.CheckEffortOf(k, c.model, nil, c.effort); (err == nil) != c.passes {
			t.Errorf("%s: check = %v, want passes = %v", c.name, err, c.passes)
		}
	}
}

// A model the type's args name is the start's model when the entry names none.
func TestEffortsModelFromArgs(t *testing.T) {
	k := codexCatalog(t, catalogFixture)
	list, ok := k.(agents.EffortLister).EffortList("", []string{"-a", "never", "-m", "gpt-6.1-luna"})
	if !ok || !slices.Equal(list.List, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("list = %+v, ok = %v; want luna's efforts", list, ok)
	}
	if err := agents.CheckEffortOf(k, "", []string{"--model=gpt-6.1-luna"}, "ultra"); err == nil ||
		!strings.Contains(err.Error(), "not one of the efforts") {
		t.Errorf("check = %v, want the args' model to refuse ultra", err)
	}
}

// A fetch that fails or answers something else retries --bundled, and its source is the bundled command.
func TestEffortsBundledRetry(t *testing.T) {
	for _, c := range []struct {
		name  string
		first func() ([]byte, error)
	}{
		{"the fetched catalog fails", func() ([]byte, error) { return nil, errors.New("no network") }},
		{"the fetched catalog does not parse", func() ([]byte, error) { return []byte(`{"models":`), nil }},
		{"the fetched catalog lists no model", func() ([]byte, error) { return []byte(`{"models":[]}`), nil }},
	} {
		var calls []bool
		k := codexHandler(t, kind.HandleModels(func(bundled bool) ([]byte, error) {
			calls = append(calls, bundled)
			if !bundled {
				return c.first()
			}
			return []byte(catalogFixture), nil
		}))
		list, ok := k.(agents.EffortLister).EffortList("gpt-6.1-luna", nil)
		if !ok {
			t.Fatalf("%s: the kind answered no list", c.name)
		}
		if !slices.Equal(calls, []bool{false, true}) {
			t.Errorf("%s: calls = %v, want the fetched run then the bundled one", c.name, calls)
		}
		if !slices.Equal(list.List, []string{"low", "medium", "high", "xhigh", "max"}) ||
			list.Source != "codex debug models --bundled" {
			t.Errorf("%s: list = %+v, want the bundled catalog", c.name, list)
		}
	}
}

// No catalog read at all is a warning and no list: the effort goes unchecked, never refused.
func TestEffortsUnreadable(t *testing.T) {
	k := codexHandler(t, kind.HandleModels(func(bool) ([]byte, error) { return nil, errors.New("no codex") }))
	list, ok := k.(agents.EffortLister).EffortList("gpt-6.1-luna", nil)
	if !ok || len(list.List) != 0 || !strings.Contains(list.Warning, "could not read the efforts codex takes") {
		t.Fatalf("list = %+v, ok = %v; want a warning and no list", list, ok)
	}
	if err := agents.CheckEffortOf(k, "gpt-6.1-luna", nil, "max"); err != nil {
		t.Errorf("check = %v, want an unchecked effort to pass", err)
	}
}
