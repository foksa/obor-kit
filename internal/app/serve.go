// serve.go: New, Serve and the run loop, shutdown and the load of the served project.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"obor/internal/app/port"
	"obor/internal/osnotify"
	"path/filepath"
	"sync"
	"time"
)

// New is an app over panes and lanes.
func New(opt Options, panes port.Panes, lanes port.Lanes) *App {
	if opt.Idle <= 0 {
		opt.Idle = 10 * time.Minute
	}
	if opt.Gone <= 0 {
		opt.Gone = time.Minute
	}
	if opt.Tick <= 0 {
		opt.Tick = 30 * time.Second
	}
	if opt.Follow <= 0 {
		opt.Follow = 30 * time.Second
	}
	if opt.Retry <= 0 {
		opt.Retry = 2 * time.Second
	}
	if opt.RetryMax < opt.Retry {
		opt.RetryMax = max(5*time.Second, opt.Retry)
	}
	if opt.StepRetry <= 0 {
		opt.StepRetry = 5 * time.Second
	}
	if opt.StepRetryMax < opt.StepRetry {
		opt.StepRetryMax = max(time.Minute, opt.StepRetry)
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if opt.Refresh == nil {
		opt.Refresh = func(error) bool { return false }
	}
	if opt.Notify == nil {
		if n, ok := panes.(port.Notifier); ok {
			opt.Notify = func(ctx context.Context, note osnotify.Note) (string, error) {
				return "", n.Notify(ctx, note)
			}
		}
	}
	a := &App{opt: opt, panes: panes, lanes: lanes, activity: activityOf(opt.Activity),
		obs:   map[string]*seen{},
		looks: map[string]dialogLook{},
		notes: notifyState{blocked: map[string]blockedNote{}, toasts: map[[2]string]bool{}},
		kick:  make(chan struct{}, 1), rescan: make(chan struct{}, 1),
		scanned: make(chan struct{}, 1), dialogs: make(chan struct{}, 1), loaded: make(chan struct{})}
	a.life, a.stop = context.WithCancel(context.Background())
	a.since = opt.Now()
	return a
}

func (a *App) logf(format string, args ...any) {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	fmt.Fprintf(a.opt.Out, "%s %s\n", a.opt.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
}

// Serve runs until ctx ends: it loads the project at Options.Root (replaying its log), subscribes to the terminal, works
// from the stream's snapshot, and subscribes again whenever the stream ends; the watchdogs look every Tick, and each
// look wakes the merge loop (its own goroutine: a gate takes minutes). The terminal down (at the start, or its socket gone
// under the stream) never ends it: one line when the terminal goes away, subscribes again with a backoff (Retry
// doubling up to RetryMax), one line when it is back, then it works from the fresh snapshot; the socket requests
// and the merge loop's goroutine go on meanwhile, the ticks too (awaitTerminal: the nightly, the owner's note). It
// returns once the merge loop has stopped and the socket requests in progress, canceled, have ended (their process
// groups cleaned up). The binary watch (follow.go) has its own timer, the terminal connected or not. A stream whose
// snapshot shows panes of the project that lost their program since serve last saw them (with a
// terminal that cannot tell which: the first stream after a lost connection, port.NotRunning, or serve's first when the
// terminal restarted since serve last connected to it) starts the restore of those panes (restore.go).
func (a *App) Serve(ctx context.Context) error {
	defer a.shutdown()
	tick := time.NewTicker(a.opt.Tick)
	defer tick.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.refresher(ctx)
	}()
	if a.opt.Loop != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.mergeLoop(ctx)
		}()
		if a.opt.Binary != nil {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a.followTicks(ctx)
			}()
		}
	}
	wait, down := a.opt.Retry, false
	lost := false   // the terminal connection was lost since the last stream: evidence where panes name no run (restore.go)
	first := true   // no stream yet in serve's life: what serve recorded is the comparison (restore.go)
	swept := false  // the serve-start claim sweep has run (claims.go; retried until the project loads)
	var ended error // the last stream's end, not logged yet (nil: none, or a refresh)
	for ctx.Err() == nil {
		a.loadProject()
		st, err := a.panes.Subscribe(ctx)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			lost = lost || port.NotRunning(err)
			if !down {
				down = true
				if ended != nil {
					a.logf("terminal: gone (stream ended: %v; subscribe: %v); waiting for it, retrying up to every %s",
						ended, err, a.opt.RetryMax)
				} else {
					a.logf("terminal: gone (%v); waiting for it, retrying up to every %s", err, a.opt.RetryMax)
				}
			} else if why := port.StartFailure(err); why != "" && why != a.outage.unstarted {
				a.logf("terminal: obor could not start it: %s", why)
			}
			ended = nil
			a.terminalMissing(err)
			a.awaitTerminal(ctx, wait, tick.C)
			wait = min(2*wait, a.opt.RetryMax)
			continue
		}
		switch {
		case down:
			a.logf("terminal: back")
		case ended != nil:
			a.logf("terminal stream ended: %v; subscribed again", ended)
		}
		wait, down, ended = a.opt.Retry, false, nil
		a.terminalFound(first)
		call := a.restoreWhy(st.Snapshot, first, lost)
		a.connect(ctx, st.Snapshot, call.why != "")
		a.connectRestore(ctx, &wg, st.Snapshot, call)
		a.adoptHidden(ctx, &wg)
		if !swept { // serve's start: the claim backstop, once, against this snapshot's live panes (claims.go)
			swept = a.releaseOrphanClaims(ctx, st.Snapshot)
		}
		first, lost = false, false
		a.run(ctx, &wg, st, tick.C)
		st.Close()
		err = st.Err()
		refresh := a.opt.Refresh(err)
		a.mu.Lock()
		a.disconnected()
		a.mu.Unlock()
		switch {
		case ctx.Err() != nil || refresh:
		case port.Answered(err): // the terminal ended it with an answer (events_lost): it is there, say so now
			a.logf("terminal stream ended: %v; subscribing again", err)
		case err == nil:
			ended = errors.New("closed")
		default: // the socket went: the next subscribe says whether the terminal is gone (one line either way)
			ended, lost = err, port.NotRunning(err)
		}
	}
	return nil
}

// shutdown ends the daemon's lifetime: the socket takes no more requests, the effects of those in progress are
// canceled and waited for, and the project's database is closed.
func (a *App) shutdown() {
	a.mu.Lock()
	a.stopped = true
	a.mu.Unlock()
	a.stop()
	a.reqs.Wait()
	a.closeLog()
}

// closeLog closes the project's database.
func (a *App) closeLog() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.p != nil {
		_ = a.p.log.Close()
	}
}

// run handles one stream's events (each followed by the step on the panes' runs that may start a restore, wg's:
// observedRuns), the ticks, the refresher's scans (a decision on the table it read) and the dialog recheck
// (recheckDialogs, every dialogRecheck and at each hook wait opened or closed) until the stream or ctx ends.
// The stream's snapshot is applied before: an event is never older than the snapshot it follows.
func (a *App) run(ctx context.Context, wg *sync.WaitGroup, st *port.Stream, tick <-chan time.Time) {
	recheck := time.NewTicker(dialogRecheck)
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-st.C:
			if !ok {
				return
			}
			a.event(ctx, ev)
			a.observedRuns(ctx, wg)
		case <-tick:
			a.loadProject()
			a.check(ctx, true)
		case <-a.scanned:
			a.check(ctx, false)
		case <-recheck.C:
			a.recheckDialogs(ctx)
		case <-a.dialogs:
			a.recheckDialogs(ctx)
			a.wake() // the pane's status may stay: its agent.waiting fact follows the hook wait (ownerWaitingRule)
		}
	}
}

// loadProject loads the project at Options.Root once (its log replayed) and is a no-op after; a load that failed is
// tried again on the next call (each subscribe, each tick). It runs on Serve's goroutine, as check does.
func (a *App) loadProject() {
	a.mu.Lock()
	loaded := a.p != nil
	a.mu.Unlock()
	if loaded || a.opt.Root == "" {
		return
	}
	p, err := a.load(a.opt.Root)
	if err != nil {
		a.logf("project %s: %v", a.opt.Root, err)
		return
	}
	a.mu.Lock()
	a.p = p
	a.reconcile(p) // its identity table from the panes known now (none before the first snapshot)
	a.noteWoke(p)
	a.mu.Unlock()
	a.endServeNeeds(p)
	a.undoStopping(p) // after noteWoke: the panes of a project that was going to sleep are not restored
	a.loadOnce.Do(func() { close(a.loaded) })
}

// Loaded is closed once Serve has loaded the project (its log replayed, loadProject): obor serve binds its socket
// only then, so no request is ever admitted to wait for the replay.
func (a *App) Loaded() <-chan struct{} { return a.loaded }

// projAt is the served project when root is its root (nil: not loaded yet, or another project's root; under mu).
func (a *App) projAt(root string) *proj {
	if a.p == nil || a.p.root != filepath.Clean(root) {
		return nil
	}
	return a.p
}

// FlockFile is a project's serve lock: <root>/.obor/state/serve.flock. The serve holding it (obor serve takes it at
// its start) is the project's one: its log's one writer. It names that serve's pid.
func FlockFile(root string) string { return filepath.Join(root, ".obor", "state", "serve.flock") }

// adoptHidden asks the terminal, after a connect, to place the project's hidden terminals (Options.Adopt; herdr has
// none). It runs beside the stream: an error (the window still closed) is one line, and the next connect or Place tries
// again.
func (a *App) adoptHidden(ctx context.Context, wg *sync.WaitGroup) {
	if a.opt.Adopt == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		n, err := a.opt.Adopt(ctx)
		switch {
		case ctx.Err() != nil:
		case err != nil:
			a.logf("terminal: hidden terminals stay unplaced: %v", err)
		case n > 0:
			a.logf("terminal: placed %d hidden terminal(s)", n)
		}
	}()
}
