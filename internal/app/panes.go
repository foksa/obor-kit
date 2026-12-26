// panes.go: connecting to herdr, observing panes and routing their events to the project.
package app

import (
	"context"
	"obor/internal/agents"
	"obor/internal/app/port"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// connect works from a fresh snapshot: every pane observed, the project's identity table reconciled, then the work
// its owned panes show noted for their briefs (the first snapshot after a replay too), then a check. One that shares no pane id with the panes known is a new herdr session (herdr
// restarted): nothing of the old one is evidence for it, so no pane of it "exited" and no lane "lost" its agent; the
// lanes find their panes again by group (the project's name) and cwd. Otherwise a known pane gone from it exited, and a pane
// whose status and agent are unchanged keeps its timer. restoring: a restore follows this snapshot (restoreWhy): it is
// pending from the lock that applies the snapshot on, so no pass sees the panes at their shells before (restore.go).
func (a *App) connect(ctx context.Context, snap port.Snapshot, restoring bool) {
	shown, words := a.atDialogs(ctx, snap.Panes) // read before the lock: a screen read per idle or done agent
	now := a.opt.Now()
	a.mu.Lock()
	if restoring {
		a.rst.pending = true
	}
	if len(a.obs) > 0 && !shares(a.obs, snap.Panes) {
		a.obs = map[string]*seen{}
		if a.p != nil {
			for _, w := range a.p.tasks {
				w.agent, w.lost = port.Pane{}, time.Time{} // the next check resets the task's timers
			}
		}
		a.logf("terminal: a new session (no pane id known): watching it afresh")
	}
	in := map[string]bool{}
	for i, p := range shown {
		in[p.ID] = true
		a.observe(p, words[i], now)
	}
	for id := range a.obs {
		if !in[id] {
			delete(a.obs, id)
		}
	}
	a.dropGoneWaits()
	if !a.goneAt.IsZero() {
		a.unread, a.goneAt = a.unread+now.Sub(a.goneAt), time.Time{}
	}
	a.connected = true
	a.connAt = now
	a.streams++
	// The terminal's version and its note: each goes to the log once when it changes. The note is wire.Status'
	// TerminalNote (obor setup show prints it); the version is what the version pass records (versions.go).
	if snap.Version != "" && snap.Version != a.termVer {
		a.logf("terminal: %s", snap.Version)
	}
	if snap.Note != "" && snap.Note != a.termNote {
		a.logf("terminal: %s", snap.Note)
	}
	a.termVer, a.termNote = snap.Version, snap.Note
	a.logf("terminal: connected; %d panes, %d in the project", len(snap.Panes), a.projectPanes())
	p := a.p
	if p != nil {
		a.reconcile(p)
	}
	for _, o := range a.obs {
		if p := a.projectOf(o.pane); p != nil {
			a.sawWork(p, o.pane)
		}
	}
	a.mu.Unlock()
	if p != nil { // a brief's work seen in the snapshot is in the log at once
		a.logWorked(p)
	}
	a.check(ctx, true)
}

// disconnected notes the terminal stream's end (under mu).
func (a *App) disconnected() { a.connected, a.goneAt = false, a.opt.Now() }

// shares: a pane of panes is known.
func shares(known map[string]*seen, panes []port.Pane) bool {
	for _, p := range panes {
		if known[p.ID] != nil {
			return true
		}
	}
	return false
}

// projectPanes is how many panes of the last snapshot are in the project.
func (a *App) projectPanes() int {
	n := 0
	for _, o := range a.obs {
		if a.projectOf(o.pane) != nil {
			n++
		}
	}
	return n
}

// observe stores pane as serve reads it now (word: the terminal's own status when atDialog corrected it; "": none); its
// timer restarts when its status or agent changed, and its hook wait closes when the terminal's word ends it
// (waitsAtPane).
func (a *App) observe(pane port.Pane, word string, now time.Time) {
	before, o := a.obs[pane.ID], &seen{pane: pane, since: now, word: word}
	if before != nil && before.pane.Agent == pane.Agent && before.pane.Status == pane.Status {
		o.since = before.since
	}
	a.obs[pane.ID] = o
	a.waitsAtPane(before, o)
}

// rereadPanes reads herdr's panes again, as a list: a pane's cwd changes with no event (a cd in its shell, obor setup
// pane moving it into a lane), so the snapshot the stream gave can keep it out of the lane. One call, the same
// source the snapshot is built from. The list answers one question only, which pane is in a lane's dir now: it is never
// applied to the snapshot, whose panes and fields stay the stream's. An error (herdr restarting, a timeout,
// the context ending) leaves the caller on what it knows, with nothing recorded.
func (a *App) rereadPanes(ctx context.Context) ([]port.Pane, error) {
	snap, err := a.panes.Snapshot(ctx)
	if err != nil {
		a.logf("terminal: panes: %v", err)
		return nil, err
	}
	return snap.Panes, nil
}

// event applies one herdr event; when the pane was or is in the project, it reconciles the project's identity table,
// notes the work the pane shows for its agent's brief and marks the lane table dirty (the panes' runs are run's step
// after it: observedRuns, restore.go): the decision for the project
// follows the refresher's scan (lanescan.go), never a git read on the stream's path.
func (a *App) event(ctx context.Context, ev port.Event) {
	ev, word := a.dialogEvent(ctx, ev) // before the lock: its screen read
	a.mu.Lock()
	var p *proj // the project, when the pane was or is in it
	add := func(pane port.Pane) {
		if q := a.projectOf(pane); q != nil {
			p = q
		}
	}
	old := a.obs[ev.Pane]
	if old != nil {
		add(old.pane)
	}
	switch ev.Kind {
	case port.EventCreated, port.EventStatus:
		pane := ev.New
		if pane.ID == "" {
			if old == nil {
				break
			}
			pane = old.pane
			pane.Status, pane.Agent = ev.Status, ev.Agent
		}
		if pane.Terminal == "" && old != nil {
			pane.Terminal = old.pane.Terminal
		}
		if pane.Run == "" && old != nil {
			pane.Run = old.pane.Run
		}
		a.observe(pane, word, a.opt.Now())
		add(pane)
	case port.EventClosed, port.EventExited:
		delete(a.obs, ev.Pane)
		a.dropGoneWaits()
	}
	if p == nil {
		a.mu.Unlock()
		return
	}
	a.reconcile(p)
	if o := a.obs[ev.Pane]; o != nil && a.projectOf(o.pane) == p {
		a.sawWork(p, o.pane)
	}
	a.markLanes(p)
	a.mu.Unlock()
	a.logWorked(p) // a brief's work this event showed is in the log at once
}

// dialogRecheck is how often serve reads again a pane it reads blocked against its terminal's word (recheckDialogs):
// the terminal sends no event when that dialog goes and its own word stays, nor when a subagent's permission dialog is
// drawn while it reads working.
const dialogRecheck = 2 * time.Second

// atDialog is pane as serve reads it (port.AtDialog, outside the lock): an agent of the served project its terminal
// reads idle or done is blocked, with word the terminal's own status, when it has an open hook wait (hookwait.go), else
// when its screen (its last port.AnswerScreen lines, Options.Screen) shows its kind's dialog; with a subagent's
// permission open the screen tells at any status, and each good read is that wait's (looked). Any other pane is the
// terminal's, word "" (no project loaded, a pane of another group, any other status, and with no open wait no Screen, a
// read that failed, no dialog).
func (a *App) atDialog(ctx context.Context, pane port.Pane) (port.Pane, string) {
	a.mu.Lock()
	p := a.p
	a.mu.Unlock()
	if p == nil || pane.Group == "" || pane.Group != p.name {
		return pane, ""
	}
	wait, _ := a.hookWaitAt(pane.ID)
	seen := func(kind, text string) bool { return agents.DialogShown(p.kinds(), kind, text) }
	read := false // the screen, with no error
	var screen func() (string, error)
	if a.opt.Screen != nil {
		screen = func() (string, error) {
			text, err := a.opt.Screen(ctx, pane.ID, port.AnswerScreen)
			read = err == nil
			return text, err
		}
	}
	shown := port.AtDialog(pane, wait.atDialog(), seen, screen)
	if wait.Subagent && read {
		a.looked(wait, shown.Status != pane.Status)
	}
	if shown.Status == pane.Status {
		return pane, ""
	}
	return shown, pane.Status
}

// atDialogs is atDialog of each of panes, a copy (the snapshot's own panes untouched), with each pane's word.
func (a *App) atDialogs(ctx context.Context, panes []port.Pane) ([]port.Pane, []string) {
	shown, words := make([]port.Pane, len(panes)), make([]string, len(panes))
	for i, pane := range panes {
		shown[i], words[i] = a.atDialog(ctx, pane)
	}
	return shown, words
}

// dialogEvent is ev with its pane's status as serve reads it (atDialog) and the terminal's word when that
// corrected it: a created or status event's pane, the whole one it carries or, without it, the known pane with the
// event's status and agent. Any other event, or a pane not known, is ev as it came, word "".
func (a *App) dialogEvent(ctx context.Context, ev port.Event) (port.Event, string) {
	if ev.Kind != port.EventCreated && ev.Kind != port.EventStatus {
		return ev, ""
	}
	pane := ev.New
	if pane.ID == "" {
		a.mu.Lock()
		old := a.obs[ev.Pane]
		if old != nil {
			pane = old.pane
		}
		a.mu.Unlock()
		if old == nil {
			return ev, ""
		}
		pane.Status, pane.Agent = ev.Status, ev.Agent
	}
	shown, word := a.atDialog(ctx, pane)
	if word == "" {
		return ev, ""
	}
	ev.Status = shown.Status
	if ev.New.ID != "" {
		ev.New.Status = shown.Status
	}
	return ev, word
}

// recheckDialogs reads again (atDialog) each pane serve reads blocked against its terminal's word (seen.word), each
// idle or done one with an open hook wait and each with a subagent's permission open: one that reads otherwise now goes
// through the event path (event, as if the terminal had sent its status), so its question, its needs-you and its row
// follow; any other is left as it is.
func (a *App) recheckDialogs(ctx context.Context) {
	a.mu.Lock()
	type check struct {
		pane    port.Pane // at the terminal's word
		blocked bool      // serve reads it blocked now
	}
	var held []check
	for _, o := range a.obs {
		pane := o.pane
		if o.word != "" {
			pane.Status = o.word
			held = append(held, check{pane, true})
		} else if a.p != nil {
			if w, ok := a.p.hookWaitAt(pane.ID); ok && (pane.Ready() || w.Subagent) {
				held = append(held, check{pane, false})
			}
		}
	}
	a.mu.Unlock()
	for _, c := range held {
		pane := c.pane
		if _, word := a.atDialog(ctx, pane); (word != "") == c.blocked {
			continue
		}
		a.event(ctx, port.Event{Kind: port.EventStatus, Pane: pane.ID, Status: pane.Status, Agent: pane.Agent})
	}
}

// projectOf is the served project whose group (the terminal's, by name: herdr's workspace label) holds pane (nil:
// none, the pane is ignored).
func (a *App) projectOf(pane port.Pane) *proj {
	if a.p != nil && pane.Group != "" && a.p.name == pane.Group {
		return a.p
	}
	return nil
}

// inDir: dir is lane dir l or below it.
func inDir(dir, l string) bool {
	dir = filepath.Clean(dir)
	return l != "" && (dir == l || strings.HasPrefix(dir, l+"/"))
}

// laneOf is the lane of p whose worktree holds dir, as last read.
func (p *proj) laneOf(dir string) (port.Lane, bool) {
	for _, l := range p.lanes {
		if inDir(dir, l.Dir) {
			return l, true
		}
	}
	return port.Lane{}, false
}

// agentOf is lane l's agent where it runs (under mu): l.Agent by whereIs, Identified only in l's worktree (identified
// elsewhere: Unavailable "outside the lane"), and how many of p's panes are in that worktree. A lane that names no
// agent: the agent whoIs finds in its worktree (two or more: Ambiguous, their panes). No pane is taken for being an
// agent's in the lane dir alone.
func (a *App) agentOf(p *proj, l port.Lane) (Where, int) {
	n := 0
	var names, ids []string
	for _, o := range a.obs {
		if !inDir(o.pane.Cwd, l.Dir) || a.projectOf(o.pane) != p {
			continue
		}
		n++
		if agent, ok := p.reg.WhoIs(o.pane); ok && !slices.Contains(names, agent) {
			names, ids = append(names, agent), append(ids, o.pane.ID)
		}
	}
	agent := l.Agent
	if agent == "" {
		switch len(names) {
		case 0:
			return a.whereIs(p, ""), n
		case 1:
			agent = names[0]
		default:
			sort.Strings(ids)
			return Where{State: Ambiguous, Panes: ids}, n
		}
	}
	w := a.whereIs(p, agent)
	if w.State == Identified && !inDir(w.Pane.Cwd, l.Dir) {
		return Where{State: Unavailable, Why: "outside the lane"}, n
	}
	return w, n
}
