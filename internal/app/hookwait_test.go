package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// hookCall sends serve the hook wait request c of pj-l-01, as its hook does, and has it recheck the panes as the run
// loop then does.
func hookCall(t *testing.T, h *harness, c wire.WaitReq) (string, error) {
	t.Helper()
	c.Root, c.Agent, c.Role = h.root, "pj-l-01", "worker"
	call, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	do, ok := h.a.handlers()[wire.MethodWait]
	if !ok {
		t.Fatalf("the socket has no %s method", wire.MethodWait)
	}
	reply, rerr := do(wire.MethodWait, call)
	h.a.recheckDialogs(context.Background())
	return reply, rerr
}

// observed is pane id's status as serve reads it.
func observed(h *harness, id string) string {
	h.a.mu.Lock()
	defer h.a.mu.Unlock()
	if o := h.a.obs[id]; o != nil {
		return o.pane.Status
	}
	return ""
}

// A wait's record, by what opens and closes it: open is the id of the wait open after the row's steps ("-": none open),
// and pj-l-01's pane reads blocked while one is open when its terminal reads idle or done, its terminal's own status
// otherwise (a skipped background question leaves its wait open, its terminal reading working: the codex-skip capture).
func TestHookWaitOpensAndCloses(t *testing.T) {
	t.Parallel()
	type steps = []func(*testing.T, *harness)
	call := func(ev, session, id string) func(*testing.T, *harness) {
		return func(t *testing.T, h *harness) {
			t.Helper()
			c := wire.WaitReq{Event: ev, Session: session, ID: id}
			if ev == wire.WaitStart {
				c.Type, c.Text = "question", "Which colour?"
			}
			if _, err := hookCall(t, h, c); err != nil {
				t.Fatalf("%s %s %q: %v", ev, session, id, err)
			}
		}
	}
	start := func(session, id string) func(*testing.T, *harness) { return call(wire.WaitStart, session, id) }
	background := func(session, id string) func(*testing.T, *harness) {
		return func(t *testing.T, h *harness) {
			t.Helper()
			if _, err := hookCall(t, h, wire.WaitReq{Event: wire.WaitStart, Session: session, ID: id, Type: "question",
				Text: "Which colour?", Background: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	end := func(session, id string) func(*testing.T, *harness) { return call(wire.WaitEnd, session, id) }
	turn := func(session string) func(*testing.T, *harness) { return call(wire.WaitTurn, session, "") }
	status := func(s string) func(*testing.T, *harness) {
		return func(_ *testing.T, h *harness) { h.status("w1:p1", func(p *port.Pane) { p.Status = s }) }
	}
	restart := func(t *testing.T, h *harness) { // serve's load and first snapshot again, with no rule pass before them
		reloadRig(t, h)
		h.a.mu.Lock()
		h.a.obs = map[string]*seen{} // no pane observed yet
		h.a.mu.Unlock()
		h.connect()
	}
	for _, c := range []struct {
		name  string
		steps steps
		open  string
	}{
		{"a start", steps{start("s1", "q1")}, "q1"},
		{"a start with no id", steps{start("s1", "")}, ""},
		{"a newer start replaces it", steps{start("s1", "q1"), start("s1", "q2")}, "q2"},
		{"the end of its id", steps{start("s1", "q1"), end("s1", "q1")}, "-"},
		{"the end of a replaced ask", steps{start("s1", "q1"), start("s1", "q2"), end("s1", "q1")}, "q2"},
		{"an end with no id, its session's", steps{start("s1", "q1"), end("s1", "")}, "-"},
		{"an end with no id, another session's", steps{start("s1", "q1"), end("s2", "")}, "q1"},
		{"pi: no id at the start or the end", steps{start("s1", ""), end("s1", "")}, "-"},
		{"an end before any start", steps{end("s1", "q1"), start("s1", "q2")}, "q2"},
		{"a turn event of its session", steps{start("s1", "q1"), turn("s1")}, "-"},
		{"a child session's, its parent's turn event", steps{start("child", "q1"), turn("s1")}, "q1"},
		{"a child session's, its own turn event", steps{start("child", "q1"), turn("s1"), turn("child")}, "-"},
		{"Codex: the prompt that carries its id", steps{background("s1", "call_1"), status("working"), status("idle"),
			end("s1", "call_1")}, "-"},
		{"Codex: a prompt that carries an older ask's id", steps{start("s1", "call_1"), start("s1", "call_2"),
			end("s1", "call_1")}, "call_2"},
		{"its pane closes", steps{start("s1", "q1"), func(_ *testing.T, h *harness) {
			h.remove("w1:p1", port.EventClosed)
		}}, "-"},
		{"its pane is gone from the next snapshot", steps{start("s1", "q1"), func(_ *testing.T, h *harness) {
			h.pane("w1:p1").ID = "w1:p9"
			h.connect()
		}}, "-"},
		{"its agent exits, the shell stays", steps{start("s1", "q1"), func(_ *testing.T, h *harness) {
			h.status("w1:p1", func(p *port.Pane) { p.Agent, p.Status = "", "" })
			h.status("w1:p1", func(p *port.Pane) { p.Agent, p.Status = "claude", "idle" })
		}}, "-"},
		{"a restart of serve", steps{start("s1", "q1"), restart}, "q1"},
		{"a restart, then the end of its id", steps{start("s1", "q1"), restart, end("s1", "q1")}, "-"},
		{"a restart, then a turn event of its session", steps{start("s1", "q1"), restart, turn("s1")}, "-"},
		{"a restart, then its working pane: a background question stays", steps{background("s1", "q1"), status("working"),
			restart, status("working")}, "q1"},
		{"a restart, then a background question's turn event", steps{background("s1", "q1"), status("working"), restart,
			turn("s1")}, "-"},
		{"the codex-skip capture: a skipped background question keeps working", steps{status("working"),
			background("s1", "call_64f1bae90a694f178796ca97bb3c7318"), status("blocked"), status("working")},
			"call_64f1bae90a694f178796ca97bb3c7318"},
		{"a restart after its end", steps{start("s1", "q1"), end("s1", "q1"), restart}, "-"},
		{"a restart after its pane closed", steps{start("s1", "q1"), func(_ *testing.T, h *harness) {
			pane := *h.pane("w1:p1")
			h.remove("w1:p1", port.EventClosed)
			h.snap.Panes = append(h.snap.Panes, pane)
		}, restart}, "-"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			assertResolved(t, h, "w1:p1")
			if got := observed(h, "w1:p1"); got != "idle" {
				t.Fatalf("precondition: the pane reads %q, want idle", got)
			}
			for _, s := range c.steps {
				s(t, h)
			}
			h.a.recheckDialogs(context.Background())
			h.a.mu.Lock()
			w, ok := h.proj().folded.hookWaits["pj-l-01"]
			h.a.mu.Unlock()
			if want := c.open != "-"; ok != want || ok && w.ID != c.open {
				t.Fatalf("open wait %+v, %v; want id %q", w, ok, c.open)
			}
			raw, present := "", false
			for i := range h.snap.Panes {
				if h.snap.Panes[i].ID == "w1:p1" {
					raw, present = h.snap.Panes[i].Status, true
				}
			}
			want := ""
			if present {
				want = raw
				if ok && (raw == "idle" || raw == "done") {
					want = "blocked"
				}
			}
			if got := observed(h, "w1:p1"); got != want {
				t.Errorf("the pane reads %q (terminal %q) with a wait open: %v; want %q", got, raw, ok, want)
			}
		})
	}
}

// serve refuses a wait request that names no session, an unknown event, a start of no known type and a start of an agent
// whose pane it cannot tell; none opens a wait.
func TestHookWaitRefusals(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	for _, c := range []struct {
		name string
		req  wire.WaitReq
		want string
	}{
		{"no session", wire.WaitReq{Event: wire.WaitStart, Type: "question"}, "the session are required"},
		{"unknown event", wire.WaitReq{Event: "begin", Session: "s1"}, `unknown event "begin"`},
		{"no type", wire.WaitReq{Event: wire.WaitStart, Session: "s1"}, "a question or a permission"},
	} {
		if _, err := hookCall(t, h, c.req); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want a refusal with %q", c.name, err, c.want)
		}
	}
	h.remove("w1:p1", port.EventClosed)
	if _, err := hookCall(t, h, wire.WaitReq{Event: wire.WaitStart, Session: "s1", Type: "question"}); err == nil {
		t.Error("a start of an agent with no pane: taken, want a refusal")
	}
	h.a.mu.Lock()
	defer h.a.mu.Unlock()
	if n := len(h.proj().folded.hookWaits); n != 0 {
		t.Errorf("%d waits open after refusals, want none", n)
	}
}

// The text of an open hook wait, on one line and with no screen line, is the note of the owner's toast and of the
// agent.waiting fact, which names its source, id and session.
func TestHookWaitWordsTheNotes(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.lanes.lanes[0].Task = "" // no open task: the toast is the blocked rule's, not the watchdog's needs-you
	h.tick(time.Second)
	h.panes.screen = "a screen line"
	if _, err := hookCall(t, h, wire.WaitReq{Event: wire.WaitStart, Session: "s1", ID: "q1", Type: "question",
		Text: "Which\n  colour?"}); err != nil {
		t.Fatal(err)
	}
	reads := len(h.panes.screens)
	h.a.rulePass(context.Background(), []rule{{name: ruleBlocked, when: blockedRule},
		{name: ruleOwnerWaiting, when: ownerWaitingRule}}, withAppCfg(h.a, &Loop{}))
	if len(h.panes.screens) != reads {
		t.Errorf("screen reads = %d, want %d: the hook wait's text answers with no read", len(h.panes.screens), reads)
	}
	if want := "obor: pj: pj-l-01 waits on you: Which colour?"; len(h.panes.notes) != 1 || h.panes.notes[0] != want {
		t.Errorf("toasts %q, want %q", h.panes.notes, want)
	}
	facts, _ := waitingFacts(t, h)
	if len(facts) != 1 {
		t.Fatalf("agent.waiting facts %+v, want one", facts)
	}
	if d := facts[0]; d.Note != "Which colour?" || d.Dialog != "question" || d.Source != event.WaitingByHook ||
		d.ID != "q1" || d.Session != "s1" {
		t.Errorf("agent.waiting %+v, want the hook's text, type, source, id and session", d)
	}
}

// waitingFacts is the log's agent.waiting facts and its agent.waiting.ended facts, in order.
func waitingFacts(t *testing.T, h *harness) (starts, ends []event.Waiting) {
	t.Helper()
	for _, r := range readLog(t, h.root) {
		if r.Step != event.StepAgentWaiting && r.Step != event.StepAgentWaitingEnded {
			continue
		}
		var d event.Waiting
		if err := json.Unmarshal(r.Data, &d); err != nil {
			t.Fatal(err)
		}
		if r.Step == event.StepAgentWaiting {
			starts = append(starts, d)
		} else {
			ends = append(ends, d)
		}
	}
	return starts, ends
}

// A hook wait opened, replaced or ended while its pane stays blocked to its terminal: the agent.waiting fact is recorded
// again as the hook's state is, under its own since and with no second toast; a reload restores that state and records
// nothing more, and the pane, idle to its terminal then, reads blocked exactly until the restored wait's end.
func TestHookWaitChangesWhileBlocked(t *testing.T) {
	t.Parallel()
	first := wire.WaitReq{Event: wire.WaitStart, Session: "s1", ID: "q1", Type: "question", Text: "First?"}
	for _, c := range []struct {
		name   string
		before *wire.WaitReq // the hook's state at the first agent.waiting (nil: the terminal's own dialog alone)
		change wire.WaitReq
		want   event.Waiting // the refreshed fact's hook fields and note
	}{
		{"replaced by another id", &first,
			wire.WaitReq{Event: wire.WaitStart, Session: "s1", ID: "q2", Type: "question", Text: "Second?"},
			event.Waiting{Source: event.WaitingByHook, Session: "s1", ID: "q2", Dialog: "question", Note: "Second?"}},
		{"replaced by another session's, no ids", &wire.WaitReq{Event: wire.WaitStart, Session: "s1", Type: "question", Text: "First?"},
			wire.WaitReq{Event: wire.WaitStart, Session: "child", Type: "question", Text: "Second?"},
			event.Waiting{Source: event.WaitingByHook, Session: "child", Dialog: "question", Note: "Second?"}},
		{"ended", &first, wire.WaitReq{Event: wire.WaitEnd, Session: "s1", ID: "q1"},
			event.Waiting{Dialog: "permission", Note: "permission: approve Bash"}},
		{"started after the terminal's own", nil, first,
			event.Waiting{Source: event.WaitingByHook, Session: "s1", ID: "q1", Dialog: "question", Note: "First?"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			h.lanes.lanes[0].Task = "" // no open task: the toast is the blocked rule's
			h.tick(time.Second)
			pass := func() {
				h.a.rulePass(context.Background(), []rule{{name: ruleBlocked, when: blockedRule},
					{name: ruleOwnerWaiting, when: ownerWaitingRule}}, withAppCfg(h.a, &Loop{}))
			}
			call := func(r wire.WaitReq) {
				t.Helper()
				if _, err := hookCall(t, h, r); err != nil {
					t.Fatal(err)
				}
			}
			h.status("w1:p1", func(p *port.Pane) { p.Status, p.Note = "blocked", "permission: approve Bash" })
			assertResolved(t, h, "w1:p1")
			if c.before != nil {
				call(*c.before)
			}
			pass()
			starts, ends := waitingFacts(t, h)
			if len(starts) != 1 || len(ends) != 0 || (starts[0].Source == event.WaitingByHook) != (c.before != nil) {
				t.Fatalf("precondition: starts %+v ends %+v, want one, the hook's: %v", starts, ends, c.before != nil)
			}
			since := starts[0].Since

			h.clock.add(time.Minute)
			call(c.change)
			pass()
			pass()
			starts, ends = waitingFacts(t, h)
			if len(starts) != 2 || len(ends) != 0 {
				t.Fatalf("starts %+v ends %+v, want the fact once more and no end", starts, ends)
			}
			got := starts[1]
			if (got.HookWait != 0) != (c.want.Source != "") {
				t.Errorf("hook_wait %d with source %q", got.HookWait, c.want.Source)
			}
			got.HookWait = 0
			want := c.want
			want.Agent, want.Pane, want.Since = "pj-l-01", "w1:p1", since
			if got != want {
				t.Errorf("agent.waiting %+v, want %+v", got, want)
			}

			reloadRig(t, h)
			h.connect()
			assertResolved(t, h, "w1:p1")
			pass()
			if starts, ends = waitingFacts(t, h); len(starts) != 2 || len(ends) != 0 {
				t.Errorf("after the reload: starts %+v ends %+v, want nothing new", starts, ends)
			}
			w, open := h.a.hookWaitAt("w1:p1")
			if open != (want.Source != "") || w.Session != want.Session || w.ID != want.ID {
				t.Fatalf("restored wait %+v, %v; want session %q, id %q", w, open, want.Session, want.ID)
			}
			h.status("w1:p1", func(p *port.Pane) { p.Status, p.Note = "idle", "" })
			if open {
				if got := observed(h, "w1:p1"); got != "blocked" {
					t.Fatalf("the pane reads %q with the restored wait open, want blocked", got)
				}
				call(wire.WaitReq{Event: wire.WaitEnd, Session: w.Session, ID: w.ID})
			}
			if got := observed(h, "w1:p1"); got != "idle" {
				t.Errorf("the pane reads %q with no wait open, want idle", got)
			}
			pass()
			if _, ends = waitingFacts(t, h); len(ends) != 1 || ends[0].Since != since {
				t.Errorf("ends %+v, want the one wait's, since %s", ends, since)
			}
			if len(h.panes.notes) != 1 {
				t.Errorf("toasts %q, want the wait's one", h.panes.notes)
			}
		})
	}
}

// A change the event log refuses is an error to its hook, and the open wait stays as it was.
func TestHookWaitLogRefuses(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	if _, err := hookCall(t, h, wire.WaitReq{Event: wire.WaitStart, Session: "s1", ID: "q1", Type: "question"}); err != nil {
		t.Fatal(err)
	}
	h.a.closeLog()
	for _, c := range []wire.WaitReq{{Event: wire.WaitStart, Session: "s1", ID: "q2", Type: "question"},
		{Event: wire.WaitEnd, Session: "s1", ID: "q1"}} {
		if _, err := hookCall(t, h, c); err == nil || !strings.Contains(err.Error(), "the event log refused") {
			t.Errorf("%s %s: %v, want the log's refusal", c.Event, c.ID, err)
		}
		if w, ok := h.a.hookWaitAt("w1:p1"); !ok || w.ID != "q1" {
			t.Errorf("after the refused %s: open wait %+v, %v; want q1", c.Event, w, ok)
		}
	}
}
