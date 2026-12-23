package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/osnotify"
	"obor/internal/settings"
)

// waitLinesOf is the lead lines that are a role agent's wait line, in the log at h's root.
func waitLinesOf(t *testing.T, h *harness) []string {
	t.Helper()
	var out []string
	for _, line := range leadLines(t, h) {
		if strings.Contains(line, " waits on the owner: ") {
			out = append(out, line)
		}
	}
	return out
}

// passBlocked runs the needs rules and the blocked rule once with the owner looking at every pane when looking.
func passBlocked(h *harness, looking bool) {
	loop := &Loop{}
	if looking {
		loop.Looking = func(context.Context, string) bool { return true }
	}
	h.a.rulePass(context.Background(), []rule{
		{name: ruleNeeds, when: needsRule},
		{name: ruleNeedsNote, when: needsNoteRule},
		{name: ruleBlocked, when: blockedRule},
	}, withAppCfg(h.a, loop))
}

// putBlocked blocks a role agent's pane, the lead's pane or the lane worker's pane in h for who ("role", "lead",
// "lane"); it is called before the first pass.
func putBlocked(t *testing.T, h *harness, who string) {
	t.Helper()
	switch who {
	case "role":
		addRecord(t, h, event.MsgTask, event.StepBriefed, event.KindFact, event.Message{To: "pj-rev"})
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev",
			Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
		h.connect()
		assertResolved(t, h, "w1:p4")
	case "lead":
		h.snap.Panes = append(h.snap.Panes, port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead",
			Agent: "claude", Status: "blocked", Note: "permission: approve Bash"})
		h.connect()
		assertResolved(t, h, "w1:p3")
	case "lane":
		h.status("w1:p1", func(p *port.Pane) { p.Status, p.Note = "blocked", "permission: approve Bash" })
		assertResolved(t, h, "w1:p1")
		lastFact(t, h.root, "T-1", event.StepNeedsYou) // its watchdog needs-you, the needs-note path
	default:
		t.Fatalf("unknown who %q", who)
	}
}

// TestBlockedDialogDelayAndLine is the table over who waits at a dialog (a role agent, the lead, a lane agent
// with an open task) and what holds the note (nothing, its kind off, the project muted, quiet hours, the owner
// looking at the pane): the note's delay is dialogFloor for a worker's or role agent's dialog and wait_delay for
// the lead's, and only a role agent's wait gets the lead line, independent of the settings and held by looking.
func TestBlockedDialogDelayAndLine(t *testing.T) {
	t.Parallel()
	waitSecs := 60
	holds := []struct {
		name     string
		settings func() settings.Settings
		looking  bool // at the due pass: the owner looks at the pane
		shown    bool // the note shows at the due pass
	}{
		{name: "nothing", settings: func() settings.Settings {
			return settings.Settings{Notifications: settings.Notifications{WaitDelay: &waitSecs}}
		}, shown: true},
		{name: "kind off", settings: func() settings.Settings {
			return settings.Settings{Notifications: settings.Notifications{
				WaitDelay: &waitSecs, Kinds: map[osnotify.Kind]bool{osnotify.KindDialog: false}}}
		}},
		{name: "muted", settings: func() settings.Settings {
			return settings.Settings{Notifications: settings.Notifications{WaitDelay: &waitSecs,
				Projects: map[string]settings.Project{"pj": {Mute: "on"}}}}
		}},
		{name: "quiet hours", settings: func() settings.Settings {
			return settings.Settings{Notifications: settings.Notifications{WaitDelay: &waitSecs,
				Quiet: &settings.Quiet{From: "11:00", To: "13:00"}}}
		}},
		{name: "owner looks", settings: func() settings.Settings {
			return settings.Settings{Notifications: settings.Notifications{WaitDelay: &waitSecs}}
		}, looking: true},
	}
	for _, who := range []string{"role", "lead", "lane"} {
		for _, hold := range holds {
			t.Run(who+"/"+hold.name, func(t *testing.T) {
				t.Parallel()
				h := ruleHarness(t)
				load := hold.settings
				h.a.opt.Settings = func() (settings.Settings, []string, error) { return load(), nil, nil }
				putBlocked(t, h, who)
				due := dialogFloor
				if who == "lead" {
					due = time.Duration(waitSecs) * time.Second
				}
				// Before its delay: no note and no wait line.
				h.clock.add(due - time.Second)
				passBlocked(h, hold.looking)
				if len(h.panes.fullNotes) != 0 {
					t.Fatalf("notes %v before the delay %s, want none", h.panes.notes, due)
				}
				if got := waitLinesOf(t, h); len(got) != 0 {
					t.Fatalf("wait lines %v before the delay, want none", got)
				}
				h.clock.add(time.Second)
				passBlocked(h, hold.looking)
				wantNotes := 0
				if hold.shown && !hold.looking {
					wantNotes = 1
				}
				if len(h.panes.fullNotes) != wantNotes {
					t.Fatalf("notes %v at the delay %s, want %d", h.panes.notes, due, wantNotes)
				}
				wantLines := 0
				if who == "role" && !hold.looking {
					wantLines = 1
				}
				lines := waitLinesOf(t, h)
				if len(lines) != wantLines {
					t.Fatalf("wait lines %v at the delay %s, want %d", lines, due, wantLines)
				}
				if wantLines == 1 {
					want := "[obor] pj-rev waits on the owner: permission: approve Bash → obor read pj-rev"
					if lines[0] != want {
						t.Errorf("wait line %q, want %q", lines[0], want)
					}
				}
				if !hold.looking {
					return
				}
				// Looking holds both note and line; once the owner looks away both go at that pass.
				h.clock.add(time.Second)
				passBlocked(h, false)
				if len(h.panes.fullNotes) != 1 {
					t.Errorf("notes %v after the owner looked away, want one", h.panes.notes)
				}
				lines = waitLinesOf(t, h)
				if who == "role" {
					if len(lines) != 1 {
						t.Errorf("wait lines %v after the owner looked away, want one", lines)
					}
				} else if len(lines) != 0 {
					t.Errorf("wait lines %v after the owner looked away, want none for %s", lines, who)
				}
			})
		}
	}
}

// TestRoleAgentWaitOneLeadLine: one line per wait: several passes of the same wait queue no second line; a new
// wait of the same agent gets its own line; a serve restart with the dialog still open queues none again.
func TestRoleAgentWaitOneLeadLine(t *testing.T) {
	t.Parallel()
	t.Run("the same wait over several passes", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.a.opt.Settings = waitDelaySettings(60)
		putBlocked(t, h, "role")
		h.clock.add(dialogFloor)
		passBlocked(h, false)
		if got := waitLinesOf(t, h); len(got) != 1 || len(h.panes.fullNotes) != 1 {
			t.Fatalf("after the wait's line: %q and notes %v, want one each", got, h.panes.notes)
		}
		for _, d := range []time.Duration{time.Second, 30 * time.Second, 60 * time.Second} {
			h.clock.add(d)
			passBlocked(h, false)
		}
		if got := waitLinesOf(t, h); len(got) != 1 {
			t.Errorf("wait lines %v after several passes of one wait, want one", got)
		}
		if len(h.panes.fullNotes) != 1 {
			t.Errorf("notes %v after several passes of one wait, want one", h.panes.notes)
		}
	})
	t.Run("a second wait of the same agent", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.a.opt.Settings = waitDelaySettings(60)
		putBlocked(t, h, "role")
		h.clock.add(dialogFloor)
		passBlocked(h, false)
		if got := waitLinesOf(t, h); len(got) != 1 {
			t.Fatalf("precondition: wait lines %v, want one for the first wait", got)
		}
		// The wait ends, then the same agent is blocked again.
		h.clock.add(time.Minute)
		h.status("w1:p4", func(p *port.Pane) { p.Status = "idle" })
		passBlocked(h, false)
		h.clock.add(time.Minute)
		h.status("w1:p4", func(p *port.Pane) { p.Status = "blocked" })
		assertResolved(t, h, "w1:p4")
		passBlocked(h, false)
		if got := waitLinesOf(t, h); len(got) != 1 {
			t.Fatalf("wait lines %v before the second wait's floor, want the first alone", got)
		}
		h.clock.add(dialogFloor)
		passBlocked(h, false)
		if got := waitLinesOf(t, h); len(got) != 2 {
			t.Errorf("wait lines %v, want one per wait", got)
		}
		if len(h.panes.fullNotes) != 2 {
			t.Errorf("notes %v, want one per wait", h.panes.notes)
		}
	})
	t.Run("a serve restart with the dialog open", func(t *testing.T) {
		t.Parallel()
		h := ruleHarness(t)
		h.a.opt.Settings = waitDelaySettings(60)
		putBlocked(t, h, "role")
		h.clock.add(dialogFloor)
		passBlocked(h, false)
		if got := waitLinesOf(t, h); len(got) != 1 || len(h.panes.fullNotes) != 1 {
			t.Fatalf("precondition: wait lines %q, notes %v, want one each", got, h.panes.notes)
		}
		a := restartedApp(t, h, h.clock.now().Add(time.Minute), nil, waitDelaySetting(60))
		h.a = a
		panes := append([]port.Pane(nil), h.snap.Panes...)
		a.connect(context.Background(), port.Snapshot{Panes: panes}, false)
		for _, d := range []time.Duration{0, time.Second, 30 * time.Second} {
			h.clock.add(d)
			passBlocked(h, false)
		}
		if got := waitLinesOf(t, h); len(got) != 1 {
			t.Errorf("wait lines %v after the restart with the dialog open, want the first alone", got)
		}
		if len(h.panes.fullNotes) != 1 {
			t.Errorf("notes %v after the restart, want the first alone", h.panes.notes)
		}
	})
}

// TestRoleAgentShortWaitNoNoteNoLine: a role agent's wait that ends before the 5 s floor sends no note and no lead
// line.
func TestRoleAgentShortWaitNoNoteNoLine(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.a.opt.Settings = waitDelaySettings(60)
	putBlocked(t, h, "role")
	h.clock.add(dialogFloor - time.Second)
	passBlocked(h, false)
	if len(h.panes.fullNotes) != 0 || len(waitLinesOf(t, h)) != 0 {
		t.Fatalf("before 5 s: notes %v, wait lines %v, want none", h.panes.notes, waitLinesOf(t, h))
	}
	h.status("w1:p4", func(p *port.Pane) { p.Status = "idle" })
	passBlocked(h, false)
	h.clock.add(time.Minute)
	passBlocked(h, false)
	if len(h.panes.fullNotes) != 0 || len(waitLinesOf(t, h)) != 0 {
		t.Errorf("after the short wait ended: notes %v, wait lines %v, want none", h.panes.notes, waitLinesOf(t, h))
	}
	if got := blockedNotedRecords(t, h.root); len(got) != 0 {
		t.Errorf("blocked.noted %+v, want none for a wait that ended before its note", got)
	}
}

// TestQuietItemDialogDelayByAgent: the quiet summary's dialog items take the same delay as the note rules: a role
// agent's dialog (and a worker's) at dialogFloor, the lead's at wait_delay.
func TestQuietItemDialogDelayByAgent(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.snap.Panes = append(h.snap.Panes,
		port.Pane{ID: "w1:p3", Group: "pj", Cwd: h.root, Label: "pj-lead", Agent: "claude", Status: "blocked",
			Note: "permission: approve Bash"},
		port.Pane{ID: "w1:p4", Group: "pj", Cwd: h.root, Label: "pj-rev", Agent: "claude", Status: "blocked",
			Note: "permission: approve Bash"})
	h.connect()
	assertResolved(t, h, "w1:p3")
	assertResolved(t, h, "w1:p4")
	waitSecs := 60
	s := settings.Settings{Notifications: settings.Notifications{WaitDelay: &waitSecs}}
	cfg := loadCfg(t, h.root)
	h.a.mu.Lock()
	p := h.a.p
	h.a.mu.Unlock()
	got := map[string]time.Duration{}
	for _, it := range h.a.quietItems(context.Background(), p, s, cfg, h.clock.now()) {
		got[it.text] = it.delay
	}
	if d, ok := got["pj-rev at a dialog"]; !ok || d != dialogFloor {
		t.Errorf("role agent dialog item delay = %s (present %v), want %s", d, ok, dialogFloor)
	}
	if d, ok := got["pj-lead at a dialog"]; !ok || d != time.Duration(waitSecs)*time.Second {
		t.Errorf("lead dialog item delay = %s (present %v), want %ds", d, ok, waitSecs)
	}
}
