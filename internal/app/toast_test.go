package app

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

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
		kind osnotify.Kind
		note int // which shown note is this rule's (the owner-wait's own note precedes its reminder's)
	}{
		{name: "a needs-you of a task, blocked at a dialog", run: func(t *testing.T, h *harness) string {
			h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" }) // the watchdog's needs-you{blocked}
			pass(h, []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule}})
			seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
			return fmt.Sprintf("pj/needs/T-1/%d", seq)
		},
			want: osnotify.Target{Kind: osnotify.TargetTask, Project: "pj", ID: "T-1"}, kind: osnotify.KindDialog},
		{name: "a needs-you of the nightly pseudo-task", run: needs(event.NightlyTask, "nightly check failed"),
			want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}, kind: osnotify.KindNeedsYou},
		{name: "a needs-you of the loop pseudo-task", run: needs(event.LoopTask, "loop: config.json: boom"),
			want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}, kind: osnotify.KindNeedsYou},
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
		}, want: osnotify.Target{Kind: osnotify.TargetAgent, Project: "pj", ID: "pj-lead"}, kind: osnotify.KindDialog},
		{name: "a stopped role agent's alarm", run: func(t *testing.T, h *harness) string {
			stoppedBrief(h.proj(), "pj-rev", 1, 9, h.now)
			h.now = h.now.Add(30 * time.Minute)
			pass(h, []rule{{name: ruleStopAlarm, when: stopAlarmRule}})
			return "pj/stopalarm/pj-rev/9"
		}, want: osnotify.Target{Kind: osnotify.TargetAgent, Project: "pj", ID: "pj-rev"}, kind: osnotify.KindNeedsYou},
		{name: "the idle ping", run: func(t *testing.T, h *harness) string {
			leadPaneRunning(t, h)
			merged(t, h)
			passAfter(0)(h, rules)
			passAfter(idleSettle)(h, rules)
			passAfter(idlePingAfter)(h, rules)
			end, _ := lastFact(t, h.root, "T-1", event.StepMerged)
			return fmt.Sprintf("pj/idle/%d", end)
		}, want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}, kind: osnotify.KindIdle},
		{name: "the owner-wait's reminder", run: func(t *testing.T, h *harness) string {
			leadPaneRunning(t, h)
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
			passAfter(0)(h, rules) // the pass the wait's kick runs: its own note
			passAfter(12*time.Hour)(h, rules)
			waits := ownerWaitSeqs(t, h.root)
			if len(waits) != 1 {
				t.Fatalf("precondition: owner-waits %v, want one", waits)
			}
			return fmt.Sprintf("pj/idle-owner-wait/%d", waits[0])
		}, want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}, kind: osnotify.KindIdle, note: 1},
		{name: "the owner-wait", run: func(t *testing.T, h *harness) string {
			if got, err := h.a.idleCall(wire.IdleReq{Envelope: env(h, "o1"), Owner: true, Why: "the API key"}); err != nil ||
				got != "WAITING ON OWNER: the API key" {
				t.Fatalf("obor idle --owner: %q, %v", got, err)
			}
			pass(h, []rule{{name: ruleOwnerNote, when: ownerNoteRule}})
			waits := ownerWaitSeqs(t, h.root)
			if len(waits) != 1 {
				t.Fatalf("precondition: owner-waits %v, want one", waits)
			}
			return fmt.Sprintf("pj/owner-wait/%d", waits[0])
		}, want: osnotify.Target{Kind: osnotify.TargetProject, Project: "pj"}, kind: osnotify.KindLeadAsks},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			key := c.run(t, h)
			if len(h.panes.fullNotes) <= c.note {
				t.Fatalf("notes %+v, want note %d shown", h.panes.fullNotes, c.note)
			}
			n := h.panes.fullNotes[c.note]
			if n.Target != c.want || n.Key != key || n.Group != "pj" || n.Kind != c.kind || n.Title == "" || n.Body == "" {
				t.Errorf("note %+v, want target %+v, kind %q, key %q, group pj, with its title and body", n, c.want, c.kind, key)
			}
			if len(h.panes.notes) == 0 {
				t.Error("no shown note recorded as title and body")
			}
		})
	}
}

// notify with no project name at its root (no readable config there): the settings key is the
// registry's name and nothing else, so the note is not shown — the project's configured name is
// no fallback — no error comes back, and the one log line names the root. A dialog kind on by
// the zero settings would show under any fallback name.
func TestNotifyWithoutProjectName(t *testing.T) {
	t.Parallel()
	root := t.TempDir() // no .obor/config.json
	if _, ok := project.NameAt(root); ok {
		t.Fatalf("precondition: %s has a registry name, want none", root)
	}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	var log bytes.Buffer
	calls := 0
	a := New(Options{
		Now: func() time.Time { return now },
		Out: &log,
		Settings: func() (settings.Settings, []string, error) {
			return settings.Settings{}, nil, nil
		},
		Notify: func(_ context.Context, n osnotify.Note) (string, error) {
			calls++
			return "test", nil
		},
	}, &fakePanes{}, &fakeLanes{})
	p := &proj{root: root, name: "proj", terminal: "test"}
	note := osnotify.Note{Kind: osnotify.KindDialog, Title: "obor: proj waits"}
	if err := a.notify(context.Background(), p, note); err != nil {
		t.Fatalf("notify: %v, want nil (a suppressed note is no error)", err)
	}
	if calls != 0 {
		t.Errorf("the notifier called %d times, want none", calls)
	}
	if want := "not shown: no project name at " + root; !strings.Contains(log.String(), want) {
		t.Errorf("log %q, want it to contain %q", log.String(), want)
	}
}

// notifyDue: a note that fell due before serve's start is stale and skipped; due at or after the start, and any
// due with no start known, is shown.
func TestNotifyDue(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 13, 12, 23, 17, 0, time.UTC)
	for _, c := range []struct {
		name  string
		due   time.Time
		start time.Time
		want  bool
	}{
		{name: "due before the start: skip", due: start.Add(-time.Hour), start: start},
		{name: "due after the start: show", due: start.Add(time.Hour), start: start, want: true},
		{name: "due at the start: show", due: start, start: start, want: true},
		{name: "zero start: show", due: start.Add(-time.Hour), want: true},
		{name: "zero due, known start: skip", start: start},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := notifyDue(c.due, c.start); got != c.want {
				t.Errorf("notifyDue(%v, %v) = %v, want %v", c.due, c.start, got, c.want)
			}
		})
	}
}

// waitDue: a delayed note's due time is its wait's start plus the delay; it waits before that time and goes at and
// after it; a replayed wait (its record's whole-second time from before serve's start) whose due time fell before the
// start is stale, one due at or after the start goes; a live wait is never stale, so a delay of 0 at serve's first
// second still goes though its whole-second time is before the start.
func TestWaitDue(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 13, 12, 23, 17, 400_000_000, time.UTC) // serve's start, sub-second
	sec := start.Truncate(time.Second)                                  // a record appended in that second
	const delay = time.Minute
	for _, c := range []struct {
		name     string
		began    time.Time
		delay    time.Duration
		replayed bool
		noStart  bool // no serve start known
		now      time.Time
		want     noteState
	}{
		{name: "delay 0, live, in serve's first second: goes", began: sec, now: start, want: noteGoes},
		{name: "delay 0, replayed, before the start: stale", began: sec, replayed: true, now: start, want: noteStale},
		{name: "live, before its due time: waits", began: start, delay: delay, now: start.Add(delay - time.Second),
			want: noteWaits},
		{name: "live, at its due time: goes", began: start, delay: delay, now: start.Add(delay), want: noteGoes},
		{name: "live, after its due time: goes", began: start, delay: delay, now: start.Add(time.Hour), want: noteGoes},
		{name: "replayed, due before the start: stale", began: sec.Add(-2 * delay), delay: delay, replayed: true,
			now: start, want: noteStale},
		{name: "replayed, due at the start: goes", began: start.Add(-delay), delay: delay, replayed: true, now: start,
			want: noteGoes},
		{name: "replayed, due after the start, not yet: waits", began: sec.Add(-delay / 2), delay: delay, replayed: true,
			now: start, want: noteWaits},
		{name: "replayed, due after the start, reached: goes", began: sec.Add(-delay / 2), delay: delay, replayed: true,
			now: start.Add(delay), want: noteGoes},
		{name: "replayed, no start known: goes", began: sec.Add(-time.Hour), delay: delay, replayed: true,
			noStart: true, now: start, want: noteGoes},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := start
			if c.noStart {
				s = time.Time{}
			}
			due, got := waitDue(c.began, c.delay, c.replayed, s, c.now)
			if got != c.want || !due.Equal(c.began.Add(c.delay)) {
				t.Errorf("waitDue = %v, %d; want %v, %d", due, got, c.began.Add(c.delay), c.want)
			}
		})
	}
}

// needsOccurrence: a first observation counts from the fact's time and is the tracked wait's occurrence (the one the
// load read back, consumed, or the first, pending), blocked or not; a tracked wait remembers a non-blocked observation
// and keeps its start; blocked after a non-blocked observation, or with another since (left and came back unseen), is
// the next occurrence from that since, its note not consumed, the shown key kept; blocked with the same since keeps
// the wait, consumed or not.
func TestNeedsOccurrence(t *testing.T) {
	t.Parallel()
	fact := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) // the fact's whole-second time
	first := fact.Add(2 * time.Second)                     // the first observation's since
	later := fact.Add(30 * time.Second)                    // a later observation's since
	const key = "pj/needs/T-1/7"
	tracked := func(blocked, done bool) needsWait {
		return needsWait{began: fact, obs: first.UnixNano(), blocked: blocked, done: done}
	}
	for _, c := range []struct {
		name    string
		w       needsWait
		seen    bool
		since   time.Time
		blocked bool
		want    needsWait
	}{
		{name: "first seen blocked: the fact's time, the first occurrence pending", since: first, blocked: true,
			want: needsWait{began: fact, obs: first.UnixNano(), blocked: true}},
		{name: "first seen blocked after the load read a noted occurrence: that occurrence, consumed",
			w: needsWait{occ: 2, done: true, shown: key}, since: first, blocked: true,
			want: needsWait{began: fact, obs: first.UnixNano(), blocked: true, occ: 2, done: true, shown: key}},
		{name: "first seen not blocked: tracked from the fact's time", since: first,
			want: needsWait{began: fact, obs: first.UnixNano()}},
		{name: "tracked blocked, same since: unchanged", w: tracked(true, false), seen: true, since: first,
			blocked: true, want: tracked(true, false)},
		{name: "tracked blocked and consumed, same since: still consumed", w: tracked(true, true), seen: true,
			since: first, blocked: true, want: tracked(true, true)},
		{name: "tracked, now not blocked: the observation remembered, the start kept", w: tracked(true, true),
			seen: true, since: later, want: needsWait{began: fact, obs: later.UnixNano(), done: true}},
		{name: "left and came back: the next occurrence from its since", w: tracked(false, true), seen: true,
			since: later, blocked: true, want: needsWait{began: later, obs: later.UnixNano(), blocked: true, occ: 1}},
		{name: "blocked with another since, unseen in between: the next occurrence", w: tracked(true, true), seen: true,
			since: later, blocked: true, want: needsWait{began: later, obs: later.UnixNano(), blocked: true, occ: 1}},
		{name: "a noted occurrence read at load, tracked not blocked, blocked again: the next, its shown key kept",
			w: needsWait{began: fact, obs: first.UnixNano(), occ: 3, done: true, shown: key}, seen: true, since: first,
			blocked: true, want: needsWait{began: first, obs: first.UnixNano(), blocked: true, occ: 4, shown: key}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := needsOccurrence(c.w, c.seen, fact, c.since, c.blocked)
			if !got.began.Equal(c.want.began) || got.obs != c.want.obs || got.blocked != c.want.blocked ||
				got.occ != c.want.occ || got.done != c.want.done || got.shown != c.want.shown {
				t.Errorf("needsOccurrence = %+v, want %+v", got, c.want)
			}
		})
	}
}
