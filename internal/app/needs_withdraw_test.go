package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
	"obor/internal/settings"
)

// passNeedsNotes runs the needs rule and its dialog-note rule once at the harness's clock.
func passNeedsNotes(h *harness) {
	h.a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule}}, withAppCfg(h.a, &Loop{}))
}

// needsFacts is how many needs-you facts are in force now.
func needsFacts(h *harness) int {
	h.a.mu.Lock()
	defer h.a.mu.Unlock()
	return len(h.proj().needsYou())
}

// shownNeedKey is the key of the one note shown, failing the test unless exactly that note was shown.
func shownNeedKey(t *testing.T, h *harness, kind osnotify.Kind) string {
	t.Helper()
	if len(h.panes.fullNotes) != 1 {
		t.Fatalf("notes %+v, want one", h.panes.fullNotes)
	}
	n := h.panes.fullNotes[0]
	if n.Kind != kind || n.Group != "pj" {
		t.Fatalf("note %+v, want kind %q in pj", n, kind)
	}
	return n.Key
}

// TestNeedsNoteWithdrawnWhenDialogEnds: a watchdog needs-you at a dialog shows its delayed dialog note; once the
// fact ends, serve withdraws that note once with its key.
func TestNeedsNoteWithdrawnWhenDialogEnds(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	var withdrawn []string
	h.a.opt.Withdraw = func(_ context.Context, key string) error {
		withdrawn = append(withdrawn, key)
		return nil
	}
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindDialog); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	if len(withdrawn) != 0 {
		t.Fatalf("withdrawn %v while the fact is in force, want none", withdrawn)
	}
	addRecord(t, h, "T-1", event.StepResumed, event.KindFact, event.FactData{Machine: Machine})
	if n := needsFacts(h); n != 0 {
		t.Fatalf("precondition: %d needs-you facts in force after resumed, want none", n)
	}
	passNeedsNotes(h)
	if !slices.Equal(withdrawn, []string{key}) {
		t.Errorf("withdrawn %v, want [%s]", withdrawn, key)
	}
	passNeedsNotes(h)
	if !slices.Equal(withdrawn, []string{key}) {
		t.Errorf("withdrawn %v after a further pass, want exactly [%s]", withdrawn, key)
	}
}

// TestNeedsYouNoteOfMergeHoldWithdrawn: a merge-loop hold's needs_you note is shown and withdrawn with its key once
// the hold ends.
func TestNeedsYouNoteOfMergeHoldWithdrawn(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	var withdrawn []string
	h.a.opt.Withdraw = func(_ context.Context, key string) error {
		withdrawn = append(withdrawn, key)
		return nil
	}
	h.fact("T-1", event.StepSubmitted, event.Submit{Lane: "L-01"})
	h.fact("T-1", event.StepNeedsYou, event.FactData{Lane: "L-01", Machine: Machine, Reason: "held: which way",
		Merge: true, Cause: event.CauseHeld})
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindNeedsYou); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	addRecord(t, h, "T-1", event.StepUnblocked, event.KindFact, event.FactData{Reason: wire.ResumeReprompt,
		Cause: event.CauseHeld})
	if n := needsFacts(h); n != 0 {
		t.Fatalf("precondition: %d needs-you facts in force after the hold ended, want none", n)
	}
	passNeedsNotes(h)
	if !slices.Equal(withdrawn, []string{key}) {
		t.Errorf("withdrawn %v, want [%s]", withdrawn, key)
	}
}

// TestNeedsNoteNotWithdrawnWhenSuppressedOrFailed: a needs-you note suppressed by settings (its kind off, quiet
// hours) or whose delivery failed is not remembered, so ending its fact withdraws nothing.
func TestNeedsNoteNotWithdrawnWhenSuppressedOrFailed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		hold  bool // a merge-loop hold (needs_you) rather than a dialog needs-you
		setup func(h *harness)
	}{
		{name: "dialog kind off", setup: func(h *harness) {
			h.a.opt.Settings = func() (settings.Settings, []string, error) {
				return settings.Settings{Notifications: settings.Notifications{
					Kinds: map[osnotify.Kind]bool{osnotify.KindDialog: false}}}, nil, nil
			}
		}},
		{name: "dialog in quiet hours", setup: func(h *harness) {
			h.a.opt.Settings = func() (settings.Settings, []string, error) {
				return settings.Settings{Notifications: settings.Notifications{
					Quiet: &settings.Quiet{From: "11:00", To: "13:00"}}}, nil, nil
			}
		}},
		{name: "dialog delivery failed", setup: func(h *harness) {
			h.panes.notifyFn = func() error { return errors.New("notify boom") }
		}},
		{name: "needs_you kind off", hold: true, setup: func(h *harness) {
			h.a.opt.Settings = func() (settings.Settings, []string, error) {
				return settings.Settings{Notifications: settings.Notifications{
					Kinds: map[osnotify.Kind]bool{osnotify.KindNeedsYou: false}}}, nil, nil
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := ruleHarness(t)
			var withdrawn []string
			h.a.opt.Withdraw = func(_ context.Context, key string) error {
				withdrawn = append(withdrawn, key)
				return nil
			}
			c.setup(h)
			var end func()
			if c.hold {
				h.fact("T-1", event.StepSubmitted, event.Submit{Lane: "L-01"})
				h.fact("T-1", event.StepNeedsYou, event.FactData{Lane: "L-01", Machine: Machine,
					Reason: "held: which way", Merge: true, Cause: event.CauseHeld})
				end = func() {
					addRecord(t, h, "T-1", event.StepUnblocked, event.KindFact,
						event.FactData{Reason: wire.ResumeReprompt, Cause: event.CauseHeld})
				}
			} else {
				h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
				end = func() {
					addRecord(t, h, "T-1", event.StepResumed, event.KindFact, event.FactData{Machine: Machine})
				}
			}
			if n := needsFacts(h); n != 1 {
				t.Fatalf("precondition: %d needs-you facts in force, want one", n)
			}
			passNeedsNotes(h)
			if n := len(h.panes.fullNotes); n != 0 {
				t.Fatalf("precondition: %d notes shown, want none (suppressed or failed)", n)
			}
			end()
			if n := needsFacts(h); n != 0 {
				t.Fatalf("precondition: %d needs-you facts in force after the fact ended, want none", n)
			}
			passNeedsNotes(h)
			if len(withdrawn) != 0 {
				t.Errorf("withdrawn %v, want none for a suppressed or failed note", withdrawn)
			}
		})
	}
}

// TestNeedsNoteWithdrawnOnceWhenFactEnds: a shown note is not withdrawn while its fact stays in force across
// passes; when the fact ends it is withdrawn exactly once and forgotten.
func TestNeedsNoteWithdrawnOnceWhenFactEnds(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	var withdrawn []string
	h.a.opt.Withdraw = func(_ context.Context, key string) error {
		withdrawn = append(withdrawn, key)
		return nil
	}
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	for range 3 {
		passNeedsNotes(h)
	}
	if len(withdrawn) != 0 {
		t.Fatalf("withdrawn %v while the fact stayed in force, want none", withdrawn)
	}
	addRecord(t, h, "T-1", event.StepResumed, event.KindFact, event.FactData{Machine: Machine})
	passNeedsNotes(h)
	if !slices.Equal(withdrawn, []string{key}) {
		t.Fatalf("withdrawn %v after the fact ended, want [%s]", withdrawn, key)
	}
	for range 3 {
		passNeedsNotes(h)
	}
	if !slices.Equal(withdrawn, []string{key}) {
		t.Errorf("withdrawn %v after more passes, want [%s] exactly once", withdrawn, key)
	}
}
