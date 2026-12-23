package app_test

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/settings"
)

// A worker at agy's file-access dialog (a read outside the workspace: the frame tests/conformance KIND=access captured,
// kinds/agy's dialog rule reads it as a permission) reads blocked in serve's watchdog even though herdr reports the
// pane idle: the app corrects the terminal's word by the screen (port.AtDialog), and the watchdog's needs-you{blocked}
// carries the dialog's type and its lines.
func TestWorkerAtAgyFileAccessDialogIsBlocked(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, started())
		r.waitFor("pj-l-01 idle", func() bool { return agentStatus(r, "pj-l-01") == "idle" })
		if n := len(blockedFacts(r)); n != 0 {
			t.Fatalf("precondition: %d needs-you blocked facts before the dialog: %q", n, r.steps())
		}
		r.setPane("w1:p1", func(p *port.Pane) { p.Agent = "agy" })
		r.setScreen("w1:p1", dialogSample(t, "agy-herdr-access-read.txt"))
		r.push()
		r.waitFor("the file-access dialog's needs-you", func() bool { return len(blockedFacts(r)) == 1 })
		f := blockedFacts(r)[0]
		if f.Fact().Dialog != agents.DialogPermission {
			t.Errorf("the needs-you's dialog %q, want %q", f.Fact().Dialog, agents.DialogPermission)
		}
		if q := f.Fact().Question; !strings.Contains(q, "Allow access to this file?") || !strings.Contains(q, "Reason: outside workspace") {
			t.Errorf("the needs-you's question:\n%s\nwant agy's file-access lines", q)
		}
		if got := agentStatus(r, "pj-l-01"); got != "blocked" {
			t.Errorf("pj-l-01's status %q, want blocked", got)
		}
	})
}

// A worker its terminal reads idle is blocked while a wait its hook reported is open, its needs-you worded by the hook's
// text, and idle again at the wait's end; a working one stays working with a wait open, and is blocked once idle. A
// background question's wait does the same: a working pane with one open stays working (a skipped question's, the
// codex-skip capture included), idle turns it blocked, and working again clears it while the wait stays open.
func TestHookWaitCorrectsTheStatus(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, started())
		status := func(want string) {
			t.Helper()
			r.waitFor("pj-l-01 "+want, func() bool { return agentStatus(r, "pj-l-01") == want })
		}
		background := false
		wait := func(ev, id string) {
			t.Helper()
			c := &wire.WaitReq{Background: background, Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-l-01", Role: "worker", CallID: wire.NewCallID()},
				Event: ev, Session: "s1", ID: id, Type: agents.DialogQuestion, Text: "Which colour?"}
			if _, err := r.ask(c); err != nil {
				t.Fatalf("%s %s: %v", ev, id, err)
			}
		}
		status("idle")
		wait(wire.WaitStart, "q1")
		status("blocked")
		r.waitFor("the needs-you", func() bool { return len(blockedFacts(r)) == 1 })
		if f := blockedFacts(r)[0].Fact(); f.Dialog != agents.DialogQuestion || f.Question != "Which colour?" {
			t.Errorf("the needs-you's dialog %q, question %q; want the hook's", f.Dialog, f.Question)
		}
		wait(wire.WaitEnd, "q1")
		status("idle")

		r.statusEvent("w1:p1", "working", "claude")
		status("working")
		wait(wire.WaitStart, "q2")
		r.kickPass() // the panes read again with the wait open
		if got := agentStatus(r, "pj-l-01"); got != "working" {
			t.Errorf("working with a wait open reads %q, want working", got)
		}
		r.statusEvent("w1:p1", "idle", "claude")
		status("blocked")
		wait(wire.WaitEnd, "q2")
		status("idle")

		r.statusEvent("w1:p1", "working", "claude")
		status("working")
		background = true
		wait(wire.WaitStart, "q3")
		r.kickPass() // the panes read again with the background wait open
		if got := agentStatus(r, "pj-l-01"); got != "working" {
			t.Errorf("a working pane with a background question open reads %q, want working", got)
		}
		wait(wire.WaitEnd, "q2") // an older ask's end
		r.kickPass()
		if got := agentStatus(r, "pj-l-01"); got != "working" {
			t.Errorf("a working pane after another ask's end reads %q, want working", got)
		}
		r.statusEvent("w1:p1", "idle", "claude")
		status("blocked")
		r.statusEvent("w1:p1", "working", "claude")
		status("working") // the skip capture: no stale blocked once the pane reads working
		wait(wire.WaitEnd, "q3")
		status("working")
	})
}

// hookWait posts agent's hook event ev as its hook does: a start of a wait of type dialog with id ("" none) and text,
// or a turn event.
func (r *loopRig) hookWait(agent, ev, dialog, id, text string) {
	r.t.Helper()
	c := &wire.WaitReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: agent, CallID: wire.NewCallID()}, Event: ev,
		Session: "s1", ID: id, Type: dialog, Text: text}
	if _, err := r.ask(c); err != nil {
		r.t.Fatalf("%s's hook event %s: %v", agent, ev, err)
	}
}

// When the terminal's own word ends an open hook wait, step by step: each step is a hook event (permission,
// permission#id and question start a wait, turn is a turn event), a restart of serve whose first observation is the
// status it names, or a status event of the terminal; then whether the wait is open and what the pane reads. The
// "recorded" rows are the order of P6's captures (docs/research/dialog-waits-by-hook.md, tests/conformance/testdata/waits):
// the hook events obor registers and the terminal's status events.
func TestTerminalsWordEndsAHookWait(t *testing.T) {
	t.Parallel()
	const open, none = true, false
	type step struct {
		do    string
		open  bool
		reads string
	}
	for _, c := range []struct {
		name  string
		steps []step
	}{
		{"a permission, blocked then idle", []step{{"permission", open, "blocked"}, {"blocked", open, "blocked"},
			{"idle", none, "idle"}}},
		{"a permission, blocked then done", []step{{"permission", open, "blocked"}, {"blocked", open, "blocked"},
			{"done", none, "done"}}},
		{"a permission the terminal reads idle throughout", []step{{"permission", open, "blocked"},
			{"idle", open, "blocked"}}},
		{"a permission with an id, blocked then idle", []step{{"permission#p1", open, "blocked"},
			{"blocked", open, "blocked"}, {"idle", open, "blocked"}}},
		{"a question, blocked then idle", []step{{"question", open, "blocked"}, {"blocked", open, "blocked"},
			{"idle", open, "blocked"}}},
		{"a question, then working", []step{{"question", open, "blocked"}, {"working", none, "working"},
			{"idle", none, "idle"}}},
		{"a start while working, blocked, then working", []step{{"working", none, "working"}, {"permission", open, "working"},
			{"blocked", open, "blocked"}, {"working", none, "working"}}},
		{"working throughout", []step{{"working", none, "working"}, {"permission", open, "working"},
			{"working", open, "working"}, {"idle", open, "blocked"}}},
		{"a restart, first seen working", []step{{"permission", open, "blocked"}, {"restart working", none, "working"}}},
		{"a restart, first seen idle", []step{{"permission", open, "blocked"}, {"blocked", open, "blocked"},
			{"restart idle", open, "blocked"}}},
		{"a restart, first seen blocked, then idle", []step{{"permission", open, "blocked"},
			{"restart blocked", open, "blocked"}, {"idle", none, "idle"}}},
		{"recorded codex-sub-yes", []step{{"turn", none, "idle"}, {"working", none, "working"}, {"turn", none, "working"},
			{"idle", none, "idle"}, {"permission", open, "blocked"}, {"blocked", open, "blocked"}, {"idle", none, "idle"},
			{"turn", none, "idle"}, {"working", none, "working"}, {"turn", none, "working"}, {"idle", none, "idle"}}},
		{"recorded codex-sub-no", []step{{"turn", none, "idle"}, {"working", none, "working"}, {"turn", none, "working"},
			{"idle", none, "idle"}, {"permission", open, "blocked"}, {"blocked", open, "blocked"}, {"idle", none, "idle"},
			{"turn", none, "idle"}, {"working", none, "working"}, {"turn", none, "working"}, {"idle", none, "idle"}}},
		{"recorded claude-sub-yes", []step{{"turn", none, "idle"}, {"working", none, "working"}, {"turn", none, "working"},
			{"permission", open, "working"}, {"turn", none, "working"}, {"turn", none, "working"}, {"idle", none, "idle"},
			{"turn", none, "idle"}, {"working", none, "working"}, {"turn", none, "working"}, {"idle", none, "idle"}}},
		{"recorded claude-own-yes", []step{{"turn", none, "idle"}, {"working", none, "working"},
			{"permission", open, "working"}, {"blocked", open, "blocked"}, {"working", none, "working"},
			{"turn", none, "working"}, {"idle", none, "idle"}, {"turn", none, "idle"}, {"working", none, "working"},
			{"turn", none, "working"}, {"idle", none, "idle"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				const agent, pane = "pj-l-01", "w1:p1"
				r := newLoopRig(t, started())
				if got := agentStatus(r, agent); got != "idle" || r.app.WaitAt(pane) {
					t.Fatalf("precondition: the pane reads %q, a wait open: %v; want idle, none", got, r.app.WaitAt(pane))
				}
				for i, s := range c.steps {
					word, id, _ := strings.Cut(s.do, "#")
					first, restarted := strings.CutPrefix(word, "restart ")
					switch {
					case restarted:
						r.stop()
						r.setPane(pane, func(p *port.Pane) { p.Status = first })
						r.start()
					case word == "turn":
						r.hookWait(agent, wire.WaitTurn, "", "", "")
					case word == agents.DialogPermission || word == agents.DialogQuestion:
						r.hookWait(agent, wire.WaitStart, word, id, "Bash: touch a")
					default:
						r.statusEvent(pane, word, "claude")
					}
					synctest.Wait() // serve has handled the step and read the panes again
					if got, reads := r.app.WaitAt(pane), agentStatus(r, agent); got != s.open || reads != s.reads {
						t.Fatalf("step %d, %s: a wait open: %v, the pane reads %q; want %v, %q", i+1, s.do, got, reads, s.open, s.reads)
					}
				}
			})
		})
	}
}

// roleDialog has pj-rev's hook report a permission with no id for text and its terminal read blocked, then moves the
// clock past the dialog's floor.
func roleDialog(r *loopRig, text string) {
	r.t.Helper()
	r.hookWait("pj-rev", wire.WaitStart, agents.DialogPermission, "", text)
	r.statusEvent("w1:p6", "blocked", "claude")
	synctest.Wait()
	if got := agentStatus(r, "pj-rev"); got != "blocked" || !r.app.WaitAt("w1:p6") {
		r.t.Fatalf("precondition: at %q pj-rev reads %q, a wait open: %v; want blocked, open", text, got, r.app.WaitAt("w1:p6"))
	}
	r.advance(5 * time.Second)
}

// A role agent's permission approved in its terminal, blocked then idle with no turn event after it: the pane reads
// idle and an owner prompt, refused while the dialog was up, is typed.
func TestApprovedPermissionFreesTheRoleAgent(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		roleDialog(r, "Bash: touch a")
		if reply, err := r.ownerPrompt("o1", "pj-rev", "go on"); err == nil {
			t.Fatalf("precondition: a prompt at the dialog: %q, want a refusal", reply)
		}
		r.statusEvent("w1:p6", "idle", "claude")
		synctest.Wait()
		if got := agentStatus(r, "pj-rev"); got != "idle" {
			t.Errorf("pj-rev reads %q after the approval, want idle", got)
		}
		if reply, err := r.ownerPrompt("o2", "pj-rev", "go on"); err != nil || len(r.typedInto("w1:p6")) != 1 {
			t.Errorf("a prompt after the approval: %q, %v, typed %+v; want it typed once", reply, err, r.typedInto("w1:p6"))
		}
	})
}

// A role agent's second permission, ten minutes after the first was approved with no turn event, is a wait of its own:
// its own note to the owner and its own line to the lead, each with its text.
func TestSecondPermissionGetsItsOwnNoteAndLine(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, func(r *loopRig) {
			secs := 60
			r.settings = func() (settings.Settings, []string, error) {
				return settings.Settings{Notifications: settings.Notifications{WaitDelay: &secs}}, nil, nil
			}
		})
		told := func(want ...string) {
			t.Helper()
			var notes, lines []string
			for _, n := range r.notifications() {
				if n.Title == "obor: proj: pj-rev waits on you" {
					notes = append(notes, n.Body)
				}
			}
			for _, l := range r.inbox.posted() {
				if _, rest, ok := strings.Cut(l, "pj-rev waits on the owner: "); ok {
					text, _, _ := strings.Cut(rest, " → ")
					lines = append(lines, text)
				}
			}
			if !slices.Equal(notes, want) || !slices.Equal(lines, want) {
				t.Fatalf("notes %q, lead lines %q; want %q each", notes, lines, want)
			}
		}
		told()
		roleDialog(r, "Bash: touch a")
		told("Bash: touch a")
		r.statusEvent("w1:p6", "idle", "claude")
		synctest.Wait()
		r.advance(10 * time.Minute)
		roleDialog(r, "Bash: touch b")
		told("Bash: touch a", "Bash: touch b")
	})
}

// blockedFacts is r's needs-you{blocked} facts for T-1.
func blockedFacts(r *loopRig) []event.Record {
	var out []event.Record
	for _, f := range r.app.Status().Project.Facts {
		if f.Task == "T-1" && f.Step == event.StepNeedsYou && f.Fact().Reason == "blocked" {
			out = append(out, f)
		}
	}
	return out
}

// agentStatus is agent's status in r's status.
func agentStatus(r *loopRig, agent string) string {
	for _, a := range r.app.Status().Project.Agents {
		if a.Name == agent {
			return a.Status
		}
	}
	return ""
}
