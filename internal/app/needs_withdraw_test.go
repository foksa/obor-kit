package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/osnotify"
	"obor/internal/settings"
)

// passNeedsNotes runs the needs rule and its dialog-note rule once at the harness's clock.
func passNeedsNotes(h *harness) {
	passNeedsNotesOn(h.a)
}

// passNeedsNotesOn runs the needs rule and its dialog-note rule once on a.
func passNeedsNotesOn(a *App) {
	a.rulePass(context.Background(), []rule{{name: ruleNeeds, when: needsRule}, {name: ruleNeedsNote, when: needsNoteRule}}, withAppCfg(a, &Loop{}))
}

// withdrawRecorder records the keys Options.Withdraw receives, safe across a withdrawal's goroutine.
type withdrawRecorder struct {
	mu   sync.Mutex
	keys []string
}

func (r *withdrawRecorder) withdraw(_ context.Context, key string) error {
	r.mu.Lock()
	r.keys = append(r.keys, key)
	r.mu.Unlock()
	return nil
}

func (r *withdrawRecorder) install(h *harness) { h.a.opt.Withdraw = r.withdraw }

func (r *withdrawRecorder) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.keys)
}

// wait waits for the recorded keys to be want exactly.
func (r *withdrawRecorder) wait(t *testing.T, want ...string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("withdrawn %v", want), func() bool { return slices.Equal(r.got(), want) })
	if got := r.got(); !slices.Equal(got, want) {
		t.Errorf("withdrawn %v, want %v", got, want)
	}
}

// restartedApp loads h's log in a fresh App at now, as a serve restart: h's log is closed first.
func restartedApp(t *testing.T, h *harness, now time.Time, withdraw func(context.Context, string) error,
	set ...func(*Options)) *App {
	t.Helper()
	return restartedAppAt(t, h, &testClock{t: now}, withdraw, set...)
}

// restartedAppAt is restartedApp with a clock the test can move after the restart.
func restartedAppAt(t *testing.T, h *harness, clock *testClock, withdraw func(context.Context, string) error,
	set ...func(*Options)) *App {
	t.Helper()
	h.a.closeLog()
	opt := Options{Root: h.root, Now: clock.now, Out: h.a.opt.Out, Withdraw: withdraw,
		Loop: func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }}
	for _, f := range set {
		f(&opt)
	}
	a := newTestApp(opt, h.panes, h.lanes)
	a.loadProject()
	t.Cleanup(a.closeLog)
	if a.p == nil || !a.p.merging {
		t.Fatalf("precondition: restarted project loaded merging %v", a.p != nil)
	}
	return a
}

// waitDelaySettings returns the settings loader with wait_delay in seconds.
func waitDelaySettings(secs int) func() (settings.Settings, []string, error) {
	return func() (settings.Settings, []string, error) {
		return settings.Settings{Notifications: settings.Notifications{WaitDelay: &secs}}, nil, nil
	}
}

// waitDelaySetting returns an Options setter for the settings' wait_delay in seconds.
func waitDelaySetting(secs int) func(*Options) {
	return func(o *Options) { o.Settings = waitDelaySettings(secs) }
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
	var rec withdrawRecorder
	rec.install(h)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindDialog); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	if got := rec.got(); len(got) != 0 {
		t.Fatalf("withdrawn %v while the fact is in force, want none", got)
	}
	addRecord(t, h, "T-1", event.StepResumed, event.KindFact, event.FactData{Machine: Machine})
	if n := needsFacts(h); n != 0 {
		t.Fatalf("precondition: %d needs-you facts in force after resumed, want none", n)
	}
	passNeedsNotes(h)
	rec.wait(t, key)
	passNeedsNotes(h)
	if got := rec.got(); !slices.Equal(got, []string{key}) {
		t.Errorf("withdrawn %v after a further pass, want exactly [%s]", got, key)
	}
}

// TestNeedsNoteWithdrawnWhenPaneLeavesDialog: a watchdog worker's shown dialog note is withdrawn once its pane is
// observed out of the dialog while the fact stays in force, and only once; the pane back at the dialog is a new
// occurrence whose note goes under its own outcome record and is withdrawn in turn.
func TestNeedsNoteWithdrawnWhenPaneLeavesDialog(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	var rec withdrawRecorder
	rec.install(h)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindDialog); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	h.clock.add(time.Minute)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
	if n := needsFacts(h); n != 1 {
		t.Fatalf("precondition: %d needs-you facts in force with the pane idle, want the one", n)
	}
	passNeedsNotes(h)
	rec.wait(t, key)
	for range 3 {
		passNeedsNotes(h)
	}
	if got := rec.got(); !slices.Equal(got, []string{key}) {
		t.Fatalf("withdrawn %v after more passes, want [%s] exactly once", got, key)
	}
	if n := needsFacts(h); n != 1 {
		t.Fatalf("precondition: %d needs-you facts in force after the withdrawal, want the one", n)
	}
	h.clock.add(time.Minute)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	if len(h.panes.fullNotes) != 2 || h.panes.fullNotes[1].Key != key {
		t.Fatalf("notes %+v, want a second for the new occurrence under %q", h.panes.fullNotes, key)
	}
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown},
		event.NeedsNoted{Needs: seq, Occurrence: 1, Outcome: event.NotedShown})
	h.clock.add(time.Minute)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "idle" })
	passNeedsNotes(h)
	rec.wait(t, key, key)
}

// TestNeedsNoteWithdrawnAfterRestart: a dialog note shown before a serve restart (its outcome recorded shown) is
// withdrawn once when the replayed fact still in force afterwards ends, and not again on later passes.
func TestNeedsNoteWithdrawnAfterRestart(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindDialog); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	wantNoted(t, h, event.NeedsNoted{Needs: seq, Outcome: event.NotedShown})
	var rec withdrawRecorder
	a := restartedApp(t, h, h.clock.now().Add(time.Minute), rec.withdraw)
	a.mu.Lock()
	n := len(a.p.needsYou())
	a.mu.Unlock()
	if n != 1 {
		t.Fatalf("precondition: %d needs-you facts in force after the replay, want one", n)
	}
	a.connect(context.Background(), port.Snapshot{Panes: slices.Clone(h.snap.Panes)}, false)
	passNeedsNotesOn(a)
	if got := rec.got(); len(got) != 0 {
		t.Fatalf("withdrawn %v while the fact is still in force after the replay, want none", got)
	}
	if !a.record(a.p, event.Record{Task: "T-1", Attempt: 1, Step: event.StepResumed, Kind: event.KindFact},
		event.FactData{Machine: Machine}) {
		t.Fatal("resumed fact refused")
	}
	passNeedsNotesOn(a)
	rec.wait(t, key)
	for range 3 {
		passNeedsNotesOn(a)
	}
	if got := rec.got(); !slices.Equal(got, []string{key}) {
		t.Errorf("withdrawn %v after more passes, want [%s] exactly once", got, key)
	}
}

// TestReviewRestartDelayChanged: a dialog note shown under a delay of 0 is still withdrawn when serve restarts a
// minute later under a wait_delay of 3600 and the fact then ends.
func TestReviewRestartDelayChanged(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindDialog); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	var rec withdrawRecorder
	a := restartedApp(t, h, h.clock.now().Add(time.Minute), rec.withdraw, waitDelaySetting(3600))
	a.mu.Lock()
	n := len(a.p.needsYou())
	a.mu.Unlock()
	if n != 1 {
		t.Fatalf("precondition: %d needs-you facts in force after the replay, want one", n)
	}
	a.connect(context.Background(), port.Snapshot{Panes: slices.Clone(h.snap.Panes)}, false)
	passNeedsNotesOn(a)
	if got := rec.got(); len(got) != 0 {
		t.Fatalf("withdrawn %v while the fact is still in force after the replay, want none", got)
	}
	if !a.record(a.p, event.Record{Task: "T-1", Attempt: 1, Step: event.StepResumed, Kind: event.KindFact},
		event.FactData{Machine: Machine}) {
		t.Fatal("resumed fact refused")
	}
	passNeedsNotesOn(a)
	rec.wait(t, key)
}

// TestReplayedOrdinaryNeedsYouWithdrawn: an ordinary needs-you whose first line was recorded before a serve restart
// is withdrawn with its key once the replayed fact still in force ends.
func TestReplayedOrdinaryNeedsYouWithdrawn(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.fact("T-1", event.StepSubmitted, event.Submit{Lane: "L-01"})
	h.fact("T-1", event.StepNeedsYou, event.FactData{Lane: "L-01", Machine: Machine, Reason: "held: which way",
		Merge: true, Cause: event.CauseHeld})
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	if got := shownNeedKey(t, h, osnotify.KindNeedsYou); got != key {
		t.Fatalf("shown note key %q, want %q", got, key)
	}
	var rec withdrawRecorder
	a := restartedApp(t, h, h.clock.now().Add(time.Minute), rec.withdraw)
	a.mu.Lock()
	n := len(a.p.needsYou())
	a.mu.Unlock()
	if n != 1 {
		t.Fatalf("precondition: %d needs-you facts in force after the replay, want one", n)
	}
	a.connect(context.Background(), port.Snapshot{Panes: slices.Clone(h.snap.Panes)}, false)
	if !a.record(a.p, event.Record{Task: "T-1", Attempt: 1, Step: event.StepUnblocked, Kind: event.KindFact},
		event.FactData{Reason: wire.ResumeReprompt, Cause: event.CauseHeld}) {
		t.Fatal("unblocked fact refused")
	}
	passNeedsNotesOn(a)
	rec.wait(t, key)
}

// TestWithdrawBlocksOffTheRulePass: a Withdraw that blocks until its context ends does not hold the rule pass; the
// pass returns, and the call sees a deadline.
func TestWithdrawBlocksOffTheRulePass(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	h.fact("T-1", event.StepSubmitted, event.Submit{Lane: "L-01"})
	h.fact("T-1", event.StepNeedsYou, event.FactData{Lane: "L-01", Machine: Machine, Reason: "held: which way",
		Merge: true, Cause: event.CauseHeld})
	passNeedsNotes(h)
	addRecord(t, h, "T-1", event.StepUnblocked, event.KindFact,
		event.FactData{Reason: wire.ResumeReprompt, Cause: event.CauseHeld})
	started := make(chan context.Context, 1)
	returned := make(chan struct{})
	h.a.opt.Withdraw = func(ctx context.Context, _ string) error {
		started <- ctx
		<-ctx.Done()
		close(returned)
		return ctx.Err()
	}
	passed := make(chan struct{})
	go func() {
		passNeedsNotes(h)
		close(passed)
	}()
	select {
	case <-passed:
	case <-time.After(time.Second):
		t.Fatal("the rule pass blocked on the withdraw")
	}
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(time.Second):
		t.Fatal("withdraw was not called")
	}
	if _, ok := ctx.Deadline(); !ok {
		t.Error("Withdraw's context has no deadline")
	}
	h.a.stop()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("the withdraw's context did not end with the serve")
	}
}

// TestNeedsYouNoteOfMergeHoldWithdrawn: a merge-loop hold's needs_you note is shown and withdrawn with its key once
// the hold ends.
func TestNeedsYouNoteOfMergeHoldWithdrawn(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	var rec withdrawRecorder
	rec.install(h)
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
	rec.wait(t, key)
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
			var rec withdrawRecorder
			rec.install(h)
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
			if got := rec.got(); len(got) != 0 {
				t.Errorf("withdrawn %v, want none for a suppressed or failed note", got)
			}
		})
	}
}

// TestNeedsNoteWithdrawnOnceWhenFactEnds: a shown note is not withdrawn while its fact stays in force across
// passes; when the fact ends it is withdrawn exactly once and forgotten.
func TestNeedsNoteWithdrawnOnceWhenFactEnds(t *testing.T) {
	t.Parallel()
	h := ruleHarness(t)
	var rec withdrawRecorder
	rec.install(h)
	h.status("w1:p1", func(p *port.Pane) { p.Status = "blocked" })
	passNeedsNotes(h)
	seq, _ := lastFact(t, h.root, "T-1", event.StepNeedsYou)
	key := fmt.Sprintf("pj/needs/T-1/%d", seq)
	for range 3 {
		passNeedsNotes(h)
	}
	if got := rec.got(); len(got) != 0 {
		t.Fatalf("withdrawn %v while the fact stayed in force, want none", got)
	}
	addRecord(t, h, "T-1", event.StepResumed, event.KindFact, event.FactData{Machine: Machine})
	passNeedsNotes(h)
	rec.wait(t, key)
	for range 3 {
		passNeedsNotes(h)
	}
	if got := rec.got(); !slices.Equal(got, []string{key}) {
		t.Errorf("withdrawn %v after more passes, want [%s] exactly once", got, key)
	}
}
