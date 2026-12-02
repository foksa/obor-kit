package guard

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/roles"
	"obor/internal/testkit"
)

// promptFx: lane L-01 (task/T-05, its worker pj-l-01: derived) whose row names task T-05 (armed = false: no row).
func promptFx(t *testing.T, armed bool) (f hfx, o1 string) {
	t.Helper()
	f = newHfx(t)
	o1 = f.PlainLane("L-01", "task/T-05")
	f.Config()
	if armed {
		f.State("L-01", `{"lane":"L-01","task":"T-05"}`)
	}
	return f, o1
}

// prompt runs the wrong-tab guard on prompt typed in cwd; extra: more event fields (a JSON object text); env adds
// VAR=value. Returns the additionalContext ("" when no output) and checks the output's shape.
func (f hfx) prompt(t *testing.T, cwd, prompt, extra string, env ...string) string {
	t.Helper()
	return f.promptLines(t, cwd, prompt, extra, nil, env...)
}

// promptLines is prompt with lines as the hook's ask for the lead's lines.
func (f hfx) promptLines(t *testing.T, cwd, prompt, extra string, lines LeadLines, env ...string) string {
	t.Helper()
	return f.promptHook(t, cwd, prompt, extra, lines, nil, env...)
}

// promptTyped is prompt with typed as the hook's report of the owner's typed prompt.
func (f hfx) promptTyped(t *testing.T, cwd, prompt, extra string, typed OwnerTyped, env ...string) string {
	t.Helper()
	return f.promptHook(t, cwd, prompt, extra, nil, typed, env...)
}

// promptHook is the UserPromptSubmit hook's run on prompt typed in cwd with the hook's calls.
func (f hfx) promptHook(t *testing.T, cwd, prompt, extra string, lines LeadLines, typed OwnerTyped, env ...string) string {
	t.Helper()
	ev := map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": cwd, "prompt": prompt}
	if extra != "" {
		json.Unmarshal([]byte(extra), &ev)
		ev["cwd"], ev["prompt"] = cwd, prompt
	}
	b, _ := json.Marshal(ev)
	var out bytes.Buffer
	UserPromptSubmit(b, f.Env(env...), &out, lines, typed)
	if out.Len() == 0 {
		return ""
	}
	var v struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal(out.Bytes(), &v); err != nil || v.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	return v.HookSpecificOutput.AdditionalContext
}

const guardLine = "I am worker pj-l-01 on T-05. Did you mean to type here?"

// guarded: each prompt gets the wrong-tab context; quiet: none does.
func (f hfx) guarded(t *testing.T, cwd, extra string, prompts ...string) {
	t.Helper()
	for _, p := range prompts {
		if c := f.prompt(t, cwd, p, extra); !strings.Contains(c, guardLine) {
			t.Errorf("prompt %q (%s): no guard, context %q", p, extra, c)
		}
	}
}

func (f hfx) quiet(t *testing.T, cwd, extra string, prompts ...string) {
	t.Helper()
	for _, p := range prompts {
		if c := f.prompt(t, cwd, p, extra); c != "" {
			t.Errorf("prompt %q (%s): guarded, want nothing", p, extra)
		}
	}
}

// promptRow is one guard row: prompts that arrive the same way (dir "sub": a subdirectory of the lane) and get the
// same verdict; needles: what a guarded context also says.
type promptRow struct {
	name    string
	guard   bool
	dir     string
	needles []string
	prompts []string
}

// The wrong-tab guard's rows: a person's prompt gets the question; obor's own,
// a slash command, an unwrapped pasted-content wrapper and a whole machine envelope are quiet.
func TestPromptGuardRows(t *testing.T) {
	t.Parallel()
	f, o1 := promptFx(t, true)
	if err := os.MkdirAll(o1+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []promptRow{
		{"a person's plain prompt", true, "", []string{"do not run any tool"},
			[]string{"please fix the login bug"}},
		{"an indented prompt in a subdirectory", true, "sub", nil, []string{"\n  hello"}},
		{"a bare word, a lowercase tag and clear a person's", true, "", nil, []string{"hello", "[herdsman] hi", "clear"}},
		{"an obor tag or a slash command is quiet", false, "", nil,
			[]string{"[obor pj-lead] You are a worker on this repo.", "  [obor pj-int] please rebase", "/clear", "/obor:worker"}},
		{"a pasted-content wrapper is unwrapped", false, "", nil,
			[]string{"[obor ob-lead] TEST ONLY",
				"\n\n<pasted_content id=\"e366\">\n[obor ob-lead] TEST ONLY\nline two\n</pasted_content id=\"e366\">\n\n",
				"<pasted_content id=\"e366\">[obor ob-lead] TEST ONLY</pasted_content id=\"e366\">",
				"\n\n<pasted_content id=\"e366\">\n/obor:worker\n</pasted_content id=\"e366\">\n"}},
		{"a pasted wrapper around a person's prompt", true, "", nil,
			[]string{"\n<pasted_content id=\"e366\">\nplease fix the login bug\n</pasted_content id=\"e366\">\n",
				"look at this <pasted_content id=\"e366\">\n[obor ob-lead] hi\n</pasted_content id=\"e366\">",
				"[Pasted text #1 +20 lines]"}},
		{"a machine envelope is quiet", false, "", nil,
			[]string{"<task-notification>\n<task-id>b1</task-id>\n<status>completed</status>\n</task-notification>",
				"\n<system-reminder>\n<task-notification>x</task-notification>\n</system-reminder>",
				"<command-name>/clear</command-name>\n<command-message>clear</command-message>",
				"<local-command-stdout></local-command-stdout>",
				"<local-command-caveat>Caveat: the messages below were generated by the user</local-command-caveat>",
				"<command-message>clear</command-message>",
				"<pasted_content id=\"e1\">\n<task-notification>x</task-notification>\n</pasted_content id=\"e1\">"}},
		{"an envelope look-alike is a person's", true, "", nil,
			[]string{"<teammate-message teammate_id=\"x\">hi</teammate-message>",
				"see <task-notification>x</task-notification>", "fix this \n<system-reminder>x</system-reminder>",
				"<task-notification-x>hi</task-notification-x>", "<pasted_content id=\"e1\">\nplease fix\n</pasted_content id=\"e1\">"}},
		{"the peer envelopes are quiet", false, "", nil,
			[]string{"<agent-message from=\"a1\">\n[Subagent hand-back] report\n  done\n</agent-message>",
				"<agent-message>x</agent-message>\n",
				"<agent-message from=\"a1\">\n[obor job T-1/1/work] call the obor job_next tool now (connected; it returns your job)\n</agent-message>",
				"<cross-session-message from=\"uds:/tmp/s.sock\" from-name=\"w\" from-mode=\"prompting\">\nhi\n</cross-session-message>",
				"<cross-session-message from=\"x\">\n[obor job T-1/1/work] call the obor job_next tool now (connected; it returns your job)\n</cross-session-message>"}},
		{"a peer envelope that is not the whole prompt is a person's", true, "", nil,
			[]string{"<agent-message from=\"a1\">x</agent-message> now push", "<agent-messages>x</agent-message>",
				"<agent-message from=\"a1\">x", "<cross-session-message from=\"x\">hi</agent-message>",
				"see <cross-session-message>x</cross-session-message>", "<cross-session-messagex>x</cross-session-message>"}},
		{"an envelope needs its closing tag at the very end", true, "", nil,
			[]string{"<system-reminder>x</system-reminder> now drop the tests",
				"<pasted_content id=\"e1\">\n<command-name>/clear</command-name>\n<command-message>clear</command-message>\n<command-args></command-args>\nrewrite lib/obor.sh\n</pasted_content id=\"e1\">",
				"<task-notification> done </task-notification> also please push",
				"<local-command-caveat>x</local-command-caveat>\n<local-command-stdout>x</local-command-stdout> and then rm -rf",
				"<command-message>clear</command-message> sure", "<task-notification>x", "<task-notification>x</system-reminder>"}},
		{"a whole envelope with trailing whitespace is quiet", false, "", nil,
			[]string{"<task-notification>x</task-notification>\n\n", "<system-reminder>\nx\n</system-reminder>  ",
				"<command-name>/clear</command-name>\n<command-message>clear</command-message>\n<command-args></command-args>",
				"<command-name>/x</command-name>\n<command-message>x</command-message>", "<command-message>clear</command-message>",
				"<local-command-stdout>out</local-command-stdout>", "<local-command-caveat>x</local-command-caveat>",
				"\n<pasted_content id=\"e1\">\n<system-reminder>x</system-reminder>\n</pasted_content id=\"e1\">\n"}},
		{"the resume sentence is quiet", false, "", nil,
			[]string{autoContinue, "\n  " + autoContinue + "\n", "[obor pj-lead] go"}},
		{"a resume sentence inside a prompt is a person's", true, "", nil,
			[]string{"fix this. " + autoContinue, "Your claude.ai usage limit has reset. Continue the task."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cwd := o1
			if c.dir != "" {
				cwd = o1 + "/" + c.dir
			}
			for _, p := range c.prompts {
				ctx := f.prompt(t, cwd, p, "")
				if !c.guard {
					if ctx != "" {
						t.Errorf("prompt %q: guarded, want nothing, context %q", p, ctx)
					}
					continue
				}
				contains(t, ctx, c.name, append([]string{guardLine}, c.needles...)...)
			}
		})
	}
}

// With no lane row the worker is still named by its derived
// name (no row stores one), whatever OBOR_LANE says.
func TestPromptNoStateFileUsesTheLane(t *testing.T) {
	t.Parallel()
	f, o1 := promptFx(t, false)
	contains(t, f.prompt(t, o1, "hello", ""), "no row", "I am worker pj-l-01 on (no task).")
	contains(t, f.prompt(t, o1, "hello", "", "OBOR_LANE=pj-x"), "OBOR_LANE", "I am worker pj-l-01 on (no task).")
}

// the UserPromptSubmit input Claude Code 2.1.312 gave a probe hook (testdata/prompt-*.json, paths redacted). It
// carries no origin field for any of them: a subagent's hand-back and another session's SendMessage come in their
// envelope; a raw post to the inbox socket (obor's) comes bare, so an untagged one cannot be told from typing.
func TestPromptCapturedPayloads(t *testing.T) {
	t.Parallel()
	f, o1 := promptFx(t, true)
	for _, c := range []struct {
		file   string
		guards bool
	}{
		{"prompt-typed.json", true},
		{"prompt-subagent-handback.json", false},
		{"prompt-inbox-obor.json", false},
		{"prompt-inbox-line.json", false},
		{"prompt-cross-session-message.json", false},
		{"prompt-inbox-untagged.json", true},
	} {
		b, err := os.ReadFile("testdata/" + c.file)
		var ev map[string]any
		if err != nil || json.Unmarshal(b, &ev) != nil || ev["hook_event_name"] != "UserPromptSubmit" {
			t.Fatalf("%s: %v", c.file, err)
		}
		ev["cwd"] = o1
		b, _ = json.Marshal(ev)
		var out bytes.Buffer
		UserPromptSubmit(b, f.Env(), &out, nil, nil)
		if got := strings.Contains(out.String(), guardLine); got != c.guards {
			t.Errorf("%s: guarded %v, want %v (output %q)", c.file, got, c.guards, out.String())
		}
		if !c.guards && out.Len() != 0 {
			t.Errorf("%s: output %q, want none", c.file, out.String())
		}
	}
}

// The lead's prompt hook reports the owner's typed prompt to serve (an owner-wait's end) by its kind: Claude, OpenCode
// and pi tell a typed prompt from obor's lines; agy (a line's turn carries the last typed prompt) and Codex (no hooks)
// never report. Of the captured payloads (testdata/prompt-*.json) the typed prompt and the untagged raw post (which
// cannot be told from typing) are reported; both of obor's lines (a job wake and serve's `[obor] ` idle line), a
// subagent's hand-back and another session's message never.
// An auto-continuation's origin is no person either.
func TestPromptLeadReportsTypedPromptPerKind(t *testing.T) {
	t.Parallel()
	payloads := map[string]bool{"prompt-typed.json": true, "prompt-inbox-untagged.json": true,
		"prompt-subagent-handback.json": false, "prompt-inbox-obor.json": false, "prompt-inbox-line.json": false,
		"prompt-cross-session-message.json": false}
	for _, c := range []struct {
		model, kind string
		reports     bool
	}{
		{"opus", "claude", true},
		{"deepseek", "opencode", true},
		{"pim", "pi", true},
		{"gem", "agy", false},
		{"terra", "codex", false},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			f, _ := promptFx(t, true)
			f.Config(testkit.AddModels(`{"gem":{"kind":"agy","id":"gemini-4-neon-high"},"pim":{"kind":"pi","id":"p/m"}}`),
				testkit.Set("agents.roles.lead", c.model))
			if got := leadKind(f.Cfg(), "pj-lead", ""); got != c.kind {
				t.Fatalf("precondition: the lead runs as %q, want %q", got, c.kind)
			}
			for file, typed := range payloads {
				b, err := os.ReadFile("testdata/" + file)
				var ev map[string]any
				if err != nil || json.Unmarshal(b, &ev) != nil {
					t.Fatalf("%s: %v", file, err)
				}
				for _, origin := range []any{nil, map[string]any{"kind": "auto-continuation"}} {
					ev["cwd"], ev["origin"] = f.Root, origin
					b, _ = json.Marshal(ev)
					var told []string
					report := func(root, agent string) (string, error) { told = append(told, root+" "+agent); return "", nil }
					var out bytes.Buffer
					UserPromptSubmit(b, f.Env("OBOR_ROLE=lead"), &out, nil, report)
					want := 0
					if c.reports && typed && origin == nil {
						want = 1
					}
					if len(told) != want || want == 1 && told[0] != f.Root+" pj-lead" {
						t.Errorf("%s (origin %v): told %q, want %d report(s) for pj-lead", file, origin, told, want)
					}
				}
			}
		})
	}
}

// reportTyped is a fake OwnerTyped: serve's reply to owner_typed, and the reports it got ("<root> <agent>" each).
type reportTyped struct {
	reply string
	err   error
	told  []string
}

func (r *reportTyped) report(root, agent string) (string, error) {
	r.told = append(r.told, root+" "+agent)
	return r.reply, r.err
}

// A lead's prompt that ended the wait on owner gets one line saying so, after its lines: the whole sentence, pinned
// here, so the lead can tell what the hook cannot and put the wait back when the prompt was not the owner's. NO WAIT
// or a failed call: nothing.
func TestPromptLeadOwnerWaitEnded(t *testing.T) {
	t.Parallel()
	f, _ := promptFx(t, true)
	const why = "the owner decides the release date"
	want := "obor (lead): this prompt ended your wait on the owner (" + why + "): obor took it for the owner's typed " +
		"prompt. If the owner did not type it (a scheduled wake, a channel or page event, a start prompt, a tool's " +
		`notice), put the wait back: obor idle --owner '` + why + `'`
	ended := &reportTyped{reply: wire.OwnerTypedEnded + why}
	if c := f.promptTyped(t, f.Root, "yes, ship it", "", ended.report, "OBOR_ROLE=lead"); c != want {
		t.Errorf("ENDED: context %q, want %q", c, want)
	}
	if len(ended.told) != 1 || ended.told[0] != f.Root+" pj-lead" {
		t.Errorf("ENDED: told %q, want one report for pj-lead", ended.told)
	}
	none := &reportTyped{reply: "NO WAIT"}
	if c := f.promptTyped(t, f.Root, "yes, ship it", "", none.report, "OBOR_ROLE=lead"); c != "" || len(none.told) != 1 {
		t.Errorf("NO WAIT: context %q, told %d; want none, one report", c, len(none.told))
	}
	failed := &reportTyped{err: errors.New("obor serve is not running")}
	if c := f.promptTyped(t, f.Root, "yes, ship it", "", failed.report, "OBOR_ROLE=lead"); c != "" || len(failed.told) != 1 {
		t.Errorf("a failed call: context %q, told %d; want none, one report", c, len(failed.told))
	}
	// The reason is quoted for the shell that runs the suggested command: a reason the shell would read as several
	// words or run as a command substitution is still the command's single argument, the reason itself.
	const quoted = `the owner's "go / no-go" decision, not $(date)`
	line := ownerEndedLine(quoted)
	_, arg, ok := strings.Cut(line, "put the wait back: obor idle --owner ")
	if !ok {
		t.Fatalf("a quoted reason: %q has no restoration command", line)
	}
	out, err := exec.Command("/bin/sh", "-c", "set -- "+arg+`; printf '%s\n' "$@"`).Output()
	if err != nil {
		t.Fatalf("a quoted reason: /bin/sh cannot read %q as a command: %v", arg, err)
	}
	if got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"); len(got) != 1 || got[0] != quoted {
		t.Errorf("a quoted reason: the command's arguments are %q, want one, the reason", got)
	}
}

// The hook reads the CLI's own word for a prompt's origin: a source other than user and any agent_id is no person's
// typed prompt (no owner_typed report); user or an absent source go on to personTyped.
func TestPromptTypedSourceAndAgentID(t *testing.T) {
	t.Parallel()
	f, _ := promptFx(t, true)
	for _, c := range []struct {
		name, extra string
		typed       bool
	}{
		{"source schedule_wakeup", `{"source":"schedule_wakeup"}`, false},
		{"source user", `{"source":"user"}`, true},
		{"source absent", ``, true},
		{"agent_id present", `{"agent_id":"agent-1"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &reportTyped{reply: "NO WAIT"}
			f.promptTyped(t, f.Root, "please look at this", c.extra, r.report, "OBOR_ROLE=lead")
			if got := len(r.told) == 1; got != c.typed {
				t.Errorf("reported typed %v, want %v (told %q)", got, c.typed, r.told)
			}
		})
	}
}

// bash user-prompt-submit case_auto_continuation_origin
func TestPromptAutoContinuationOriginQuiet(t *testing.T) {
	t.Parallel()
	f, o1 := promptFx(t, true)
	p := "please continue"
	f.guarded(t, o1, "", p)
	for _, origin := range []string{`{"origin":{"kind":"auto-continuation"}}`, `{"turnOrigin":"auto_continuation"}`,
		`{"turn_origin":"auto_continuation"}`, `{"promptSource":"system"}`, `{"prompt_source":"system"}`,
		`{"origin":"auto-continuation"}`} {
		f.quiet(t, o1, origin, p)
	}
	f.guarded(t, o1, `{"origin":{"kind":"user"},"promptSource":"user"}`, p)
	f.guarded(t, o1, `{"origin":{"kind":"auto-continuation-x"}}`, p)
}

// bash user-prompt-submit case_lead_role, case_no_config, case_fail_open
func TestPromptOnlyWorkersAndFailOpen(t *testing.T) {
	t.Parallel()
	f, o1 := promptFx(t, true)
	f.guarded(t, o1, "", "please fix the login bug")
	if f.prompt(t, f.Root, "please fix the login bug", "", "OBOR_ROLE=lead") != "" ||
		f.prompt(t, f.Root, "please fix the login bug", "") != "" {
		t.Error("lead (env) or the root checkout with no role: guarded")
	}
	for _, in := range []string{"not json", "", "[]", `{"prompt": 5}`} {
		var out bytes.Buffer
		UserPromptSubmit([]byte(in), f.Env(), &out, nil, nil)
		if out.Len() != 0 {
			t.Errorf("input %q: %q", in, out.String())
		}
	}
	os.Remove(f.Path(".obor/config.json"))
	f.quiet(t, o1, "", "hello")
}

func TestPersonTyped(t *testing.T) {
	t.Parallel()
	const idle = "[obor] idle: nothing in flight (last: [obor pj-int] merged T-05) — dispatch next, or obor idle \"<why nothing>\""
	// StartPrompt's skill-file forms carry the `[obor] ` tag: a fresh OpenCode or pi lead's start prompt is not the
	// owner's typing and ends no owner-wait.
	lead, _ := roles.Lookup("lead")
	// The first line decides: a post that starts with one of obor's lines is obor's, its later lines' tags aside.
	for _, c := range []struct {
		p    string
		want bool
	}{
		{"hi", true},
		{"[obor x] y", false},
		{idle, false},
		{"[obor] needs-you T-05 (L-01): stalled → obor resume T-05\nhi", false},
		{"[obor other] release v0.12 is out\n[obor] needs-you T-05 (L-01): stalled → obor resume T-05", false},
		{lead.StartPrompt(nil, "/kit"), false},
		{lead.HandoffPrompt(nil, "/kit"), false},
		{"/clear", false},
		{autoContinue, false},
		{"<system-reminder>x</system-reminder>", false},
		{"<system-reminder>x", true},
	} {
		if got := personTyped(c.p); got != c.want {
			t.Errorf("personTyped(%q) = %v, want %v", c.p, got, c.want)
		}
	}
}

// the handoff reminder text up to the session-specific numbers: the handoff restart of the agent named.
func leadWhenOf(agent string) string {
	return "Hand off at the next logical break, not in the middle of work: when the current task or discussion has " +
		"reached its conclusion (nothing half-done, no question to the person open), write the Handoff section at the " +
		"top of BACKLOG.md (state, in-flight tasks, open decisions, next steps), commit it, then run `obor restart " +
		agent + " --handoff` (scheduled: it waits until you are idle). If the person is talking with you, ask them first."
}

var leadWhen = leadWhenOf("pj-lead")

// handoffFx: a project with lane L-01 (agent pj-l-01, task) and a transcript at ctx tokens.
func handoffFx(t *testing.T, ctx int64) (f hfx, o1, tr string) {
	t.Helper()
	f, o1 = promptFx(t, true)
	tr = transcript(f, f.Base+"/projects/p/s1.jsonl", ctx)
	return f, o1, tr
}

// a lead above its limit gets the reminder on every prompt: a person's, obor's, a slash command, an
// auto-continuation, a machine envelope.
func TestPromptLeadHandoffReminderOnEveryPrompt(t *testing.T) {
	t.Parallel()
	f, _, tr := handoffFx(t, 600000)
	want := "obor (lead): context is 600k (> 500k). " + leadWhen
	for _, p := range []string{"what do you think about the plan?", "[obor heartbeat] tick", "[obor pj-int] merged T-05",
		"/obor:lead", "<task-notification>x</task-notification>", autoContinue} {
		if c := f.prompt(t, f.Root, p, session("s1", tr), "OBOR_ROLE=lead"); c != want {
			t.Errorf("prompt %q: context %q, want %q", p, c, want)
		}
	}
	if c := f.prompt(t, f.Root, "go on", session("s1", tr), "OBOR_ROLE=lead"); c != want {
		t.Errorf("the same session again: %q (a reminder every prompt, not once)", c)
	}
	if c := f.prompt(t, f.Root, "go on", `{"origin":{"kind":"auto-continuation"},"session_id":"s1","transcript_path":"`+tr+`"}`,
		"OBOR_ROLE=lead"); c != want {
		t.Errorf("auto-continuation origin: %q", c)
	}
	if c := f.prompt(t, f.Root, "go on", `{"transcript_path":"`+tr+`"}`, "OBOR_ROLE=lead"); c != want {
		t.Errorf("no session_id (the transcript's name): %q", c)
	}
}

// below the limit and limit 0 (off).
func TestPromptLeadHandoffLimits(t *testing.T) {
	t.Parallel()
	f, _, tr := handoffFx(t, 400000)
	ev := session("s1", tr)
	if c := f.prompt(t, f.Root, "hi", ev, "OBOR_ROLE=lead"); c != "" {
		t.Errorf("400k under the default 500k: %q", c)
	}
	f.Config(testkit.Set("agents.handoff_tokens", 300000))
	if c := f.prompt(t, f.Root, "hi", ev, "OBOR_ROLE=lead"); c != "obor (lead): context is 400k (> 300k). "+leadWhen {
		t.Errorf("roles.lead.handoff_tokens 300000: %q", c)
	}
	f.Config(testkit.Set("agents.handoff_tokens", 0))
	transcript(f, tr, 900000)
	if c := f.prompt(t, f.Root, "hi", ev, "OBOR_ROLE=lead"); c != "" {
		t.Errorf("handoff_tokens 0 → off, even at 900k: %q", c)
	}
}

// A lead's context size is its session's kind's read of its transcript (agents.Kind.Context), that kind alone: the
// kind the store records for the session, else the kind the lead runs as (its configured model's, claude here). A tail
// of a format only xkind reads sizes a session recorded as xkind; the same tail of a session recorded as codex, or of
// an unrecorded one, gets no reminder, though xkind would read it.
func TestPromptHandoffReminderFromTheSessionsKind(t *testing.T) {
	t.Parallel()
	f, _ := promptFx(t, true)
	f.Config(testkit.Set("agents.handoff_tokens", 1000))
	probe := `{"type":"ctx-probe","tokens":900000,"at":"2026-10-13T10:00:00Z"}`
	for _, name := range []string{"claude", "codex"} {
		k, ok := (agents.Kinds{}).Lookup(name)
		if !ok {
			t.Fatalf("precondition: kind %s", name)
		}
		if _, ok := k.Context([]byte(probe + "\n")); ok {
			t.Fatalf("precondition: %s reads the probe line", name)
		}
	}
	tr := f.Write(f.Base+"/projects/p/probe.jsonl", probe+"\n")
	f.SessionOf("pj-lead", "xkind", "s1", tr)
	f.SessionOf("pj-lead", "codex", "s2", tr)
	if c := f.prompt(t, f.Root, "hi", session("s1", tr), "OBOR_ROLE=lead"); c != "obor (lead): context is 900k (> 1k). "+leadWhen {
		t.Errorf("a session recorded as xkind: %q, want its reminder from xkind's read", c)
	}
	if c := f.prompt(t, f.Root, "hi", session("s2", tr), "OBOR_ROLE=lead"); c != "" {
		t.Errorf("a session recorded as codex: %q, want no reminder (codex reads no such line; xkind is not asked)", c)
	}
	if c := f.prompt(t, f.Root, "hi", session("s3", tr), "OBOR_ROLE=lead"); c != "" {
		t.Errorf("an unrecorded session of the lead (claude): %q, want no reminder", c)
	}
}

// only the lead gets the handoff reminder, and it names the lead's handoff restart (--handoff); a worker above any
// limit gets only the wrong-tab guard (a person's prompt) or nothing (obor's), and the integrator nothing: its own
// handoffs restart it with a plain --fresh.
func TestPromptHandoffOnlyForTheLead(t *testing.T) {
	t.Parallel()
	f, o1, tr := handoffFx(t, 900000)
	f.Config(testkit.Set("agents.handoff_tokens", 1000))
	ev := session("w1", tr)
	if c := f.prompt(t, o1, "please fix the login bug", ev); !strings.Contains(c, guardLine) || strings.Contains(c, "context is") {
		t.Errorf("worker, person's prompt: %q, want the guard only", c)
	}
	if c := f.prompt(t, o1, "[obor pj-lead] go", ev); c != "" {
		t.Errorf("worker, obor's prompt: %q", c)
	}
	if c := f.prompt(t, f.Root, "hi", ev, "OBOR_ROLE=integrator"); c != "" {
		t.Errorf("integrator at 900k (handoff_tokens 1000): %q, want no reminder", c)
	}
	if c := f.prompt(t, f.Root, "hi", ev, "OBOR_ROLE=lead"); !strings.Contains(c, "`obor restart pj-lead --handoff`") ||
		strings.Contains(c, "--fresh") {
		t.Errorf("the lead's reminder: %q, want the --handoff restart and no --fresh", c)
	}
}

// hugeTail appends a size-byte user line to the transcript tr (its usage line then lies far behind the tail).
func hugeTail(t *testing.T, tr string, size int) {
	t.Helper()
	file, err := os.OpenFile(tr, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(`{"type":"user","message":{"content":"` + strings.Repeat("x", size) + "\"}}\n"); err != nil {
		t.Fatal(err)
	}
}

// a 64 MiB transcript tail → the read stops at its budget, no usage found → no reminder (fail open),
// well inside the hook timeout.
func TestPromptLeadHugeTranscriptFailsOpenFast(t *testing.T) {
	t.Parallel()
	f, _, tr := handoffFx(t, 600000)
	if c := f.prompt(t, f.Root, "hi", session("s1", tr), "OBOR_ROLE=lead"); c == "" {
		t.Fatal("precondition: a small transcript at 600k gets the reminder")
	}
	hugeTail(t, tr, 64<<20)
	start := time.Now()
	c := f.prompt(t, f.Root, "hi", session("s1", tr), "OBOR_ROLE=lead")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a 64 MiB tail took %s", d)
	}
	if c != "" {
		t.Errorf("a 64 MiB tail: %q, want no reminder (the usage line is beyond the read budget)", c)
	}
}
