package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
)

// ownPanes is a terminal whose panes have their own notification (port.Notifier).
type ownPanes struct{ port.Panes }

func (ownPanes) Notify(context.Context, osnotify.Note) error { return nil }

// barePanes is a terminal whose panes have none: a toast goes through the OS notification.
type barePanes struct{ port.Panes }

// TestNotesCarryTargetAndKey is the one table of the rules' notes: each rule's note carries the page it is about
// and its key — built from the project and the rule's subject, with the wait's own discriminator (a fact's seq, a
// wait's start, an idle end), so distinct waits stay distinct and no rule's key meets another's. A needs-you of a
// project pseudo-task (nightly, loop) is about the project; the owner's wait and the idle ping are its project's.
func TestNotesCarryTargetAndKey(t *testing.T) {
	t.Parallel()
	pass := func(h *harness, rs []rule) {
		h.a.rulePass(context.Background(), rs, withAppCfg(h.a, &Loop{}))
	}
	passAfter := func(d time.Duration) func(h *harness, rs []rule) {
		return func(h *harness, rs []rule) {
			h.now = h.now.Add(d)
			pass(h, rs)
		}
	}
	env := func(h *harness, call string) wire.Envelope {
		return wire.Envelope{Root: h.root, Role: "lead", Agent: "pj-lead", CallID: call}
	}
	needs := func(task, reason string) func(t *testing.T, h *harness) string {
		return func(t *testing.T, h *harness) string {
			addRecord(t, h, task, event.StepNeedsYou, event.KindFact, event.FactData{Lane: "L-01", Reason: reason})
			pass(h, []rule{{name: ruleNeeds, when: needsRule}})
			seq, _ := lastFact(t, h.root, task, event.StepNeedsYou)
			return fmt.Sprintf("pj/needs/%s/%d", task, seq)
		}
	}
	merged := func(t *testing.T, h *harness) {
		addRecord(t, h, "T-1", event.StepSubmitted, event.KindFact, event.Submit{Lane: "L-01"})
		addRecord(t, h, "T-1", event.StepMerged, event.KindFact, event.MergedData{Outside: true})
	}
	for _, c := range []struct {
		name string
		run  func(t *testing.T, h *harness) string // drives the rule; returns the note's key, read from the facts it is built from
		want osnotify.Target
		note int // which shown note is this rule's (the owner-wait's own note precedes its reminder's)
	}{
		{name: "a needs-you of a task", run: needs("T-1", "blocked"),
			want: osnotify.Target{Kind: osnotify.TargetTask, Project: "pj", ID: "T-1"}},
		{name: "a needs-you of the nightly pseudo-task", run: needs(event.NightlyTask, "nightly check failed"),
			want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}},
		{name: "a needs-you of the loop pseudo-task", run: needs(event.LoopTask, "loop: config.json: boom"),
			want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}},
		{name: "a blocked agent", run: func(t *testing.T, h *harness) string {
			h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
				Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
			h.connect()
			assertResolved(t, h, "w1:p3")
			pass(h, []rule{{name: ruleBlocked, when: blockedRule}})
			h.a.mu.Lock()
			since := h.a.obs["w1:p3"].since.UnixNano()
			h.a.mu.Unlock()
			return fmt.Sprintf("pj/blocked/pj-lead/%d", since)
		}, want: osnotify.Target{Kind: osnotify.TargetAgent, Project: "pj", ID: "pj-lead"}},
		{name: "a stopped role agent's alarm", run: func(t *testing.T, h *harness) string {
			stoppedBrief(h.proj(), "pj-rev", 1, 9, h.now.Add(-time.Hour))
			h.now = h.now.Add(30 * time.Minute)
			pass(h, []rule{{name: ruleStopAlarm, when: stopAlarmRule}})
			return "pj/stopalarm/pj-rev/9"
		}, want: osnotify.Target{Kind: osnotify.TargetAgent, Project: "pj", ID: "pj-rev"}},
		{name: "the idle ping", run: func(t *testing.T, h *harness) string {
			merged(t, h)
			passAfter(0)(h, rules)
			passAfter(idleSettle)(h, rules)
			passAfter(idlePingAfter)(h, rules)
			end, _ := lastFact(t, h.root, "T-1", event.StepMerged)
			return fmt.Sprintf("pj/idle/%d", end)
		}, want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}},
		{name: "the owner-wait's reminder", run: func(t *testing.T, h *harness) string {
			merged(t, h)
			passAfter(0)(h, rules)
			passAfter(idleSettle)(h, rules)
			if got, err := h.a.idleCall(wire.IdleReq{Envelope: env(h, "a1"), Why: "nothing next"}); err != nil ||
				got != "ACKED idle: nothing next" {
				t.Fatalf("obor idle: %q, %v", got, err)
			}
			if got, err := h.a.idleCall(wire.IdleReq{Envelope: env(h, "o1"), Owner: true, Why: "the API key"}); err != nil ||
				got != "WAITING ON OWNER: the API key" {
				t.Fatalf("obor idle --owner: %q, %v", got, err)
			}
			passAfter(12*time.Hour)(h, rules)
			waits := ownerWaitSeqs(t, h.root)
			if len(waits) != 1 {
				t.Fatalf("precondition: owner-waits %v, want one", waits)
			}
			return fmt.Sprintf("pj/idle-owner-wait/%d", waits[0])
		}, want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}, note: 1},
		{name: "the owner-wait", run: func(t *testing.T, h *harness) string {
			at := h.now
			if got, err := h.a.idleCall(wire.IdleReq{Envelope: env(h, "o1"), Owner: true, Why: "the API key"}); err != nil ||
				got != "WAITING ON OWNER: the API key" {
				t.Fatalf("obor idle --owner: %q, %v", got, err)
			}
			return fmt.Sprintf("pj/owner-wait/%d", at.UnixNano())
		}, want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			key := c.run(t, h)
			if len(h.panes.fullNotes) <= c.note {
				t.Fatalf("notes %+v, want note %d shown", h.panes.fullNotes, c.note)
			}
			n := h.panes.fullNotes[c.note]
			if n.Target != c.want || n.Key != key || n.Group != "pj" || n.Title == "" || n.Body == "" {
				t.Errorf("note %+v, want target %+v, key %q, group pj, with its title and body", n, c.want, key)
			}
			if len(h.panes.notes) == 0 {
				t.Error("no shown note recorded as title and body")
			}
		})
	}
}

// TestNotifyVia pins the toast log's delivery: the terminal's own notification where its panes have one, else the OS
// notification osnotify shows, never the terminal's name for a delivery it did not make.
func TestNotifyVia(t *testing.T) {
	if got := notifyVia(ownPanes{}, "herdr"); got != "herdr" {
		t.Errorf("a terminal with its own notification is logged as through %q, want herdr", got)
	}
	if got := notifyVia(barePanes{}, "hc"); got != "the OS notification" {
		t.Errorf("a terminal without one is logged as through %q, want the OS notification", got)
	}
}
