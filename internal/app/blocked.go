// blocked.go: the blocked agent's rule: every agent pane obor resolves whose terminal status is blocked gets the
// owner one toast per wait (docs/research/owner-notifications.md).
package app

import (
	"cmp"
	"context"
	"sort"
	"strings"
	"time"
)

// ruleBlocked is the blocked agent's rule: its key in the rule pass.
const ruleBlocked = "blocked"

// blockedWait is one agent blocked now: the agent's name, its pane, the terminal's note on it and the moment the
// observation of its blocked status began (seen.since, UnixNano).
type blockedWait struct {
	agent, pane, note string
	since             int64
}

// blockedRule toasts the owner for the first agent an observation finds blocked that has not been toasted for this
// wait: keyed by the agent and the moment its status became blocked (App.blocked), so a pass after the first sends
// nothing while the status stays blocked, and a status that leaves blocked and comes back is a new wait with its own
// toast. An agent whose lane holds an open task is skipped: the watchdog's needs-you{blocked} line toasts it already,
// and so is a pane with a trust needs-you in force: the needs rule toasts that one.
// The toast's body is the first text of the question serve holds for the pane (its hook posted it) once its screen
// proves it (proveHeld, then heldText), else the pane's note, else the first line of the question the screen shows
// (the watchdog's read).
// The rule has no line, so another blocked agent waits a pass: each is its own key, and the next tick or a pane event
// picks it up. The wait's moment and the toast's record are the process's live state (App.blocked, like the
// observation in App.obs): a replay that keeps the observation keeps the wait, so an agent still blocked is no second
// toast.
func blockedRule(ctx context.Context, a *App, p *proj, _ *Loop, _ time.Time) (int64, action, bool) {
	a.mu.Lock()
	var waits []blockedWait
	for _, o := range a.obs {
		pane := o.pane
		if pane.Agent == "" || pane.Status != "blocked" || a.projectOf(pane) != p {
			continue
		}
		agent, ok := p.reg.WhoIs(pane)
		if !ok || p.trustShown(pane.ID) || p.blockedSkipped(agent, pane.Cwd) {
			continue
		}
		since := o.since.UnixNano()
		if a.blocked[agent] == since { // this wait's toast went
			continue
		}
		waits = append(waits, blockedWait{agent: agent, pane: pane.ID, note: pane.Note, since: since})
	}
	sort.Slice(waits, func(i, j int) bool {
		if waits[i].agent != waits[j].agent {
			return waits[i].agent < waits[j].agent
		}
		return waits[i].pane < waits[j].pane
	})
	a.mu.Unlock()
	if len(waits) == 0 {
		return 0, action{}, false
	}
	w := waits[0]
	a.proveHeld(ctx, p, w.pane)
	a.mu.Lock()
	held := a.heldText(w.pane)
	a.mu.Unlock()
	body := cmp.Or(held, w.note)
	if body == "" {
		body = firstLine(a.question(ctx, w.pane))
	}
	title := "obor: " + p.name + ": " + w.agent + " waits on you"
	return w.since, action{after: func(ctx context.Context) {
		a.toast(ctx, p, title, body)
		a.mu.Lock()
		a.blocked[w.agent] = w.since
		a.mu.Unlock()
	}}, true
}

// blockedSkipped: agent in cwd is the worker of a lane that holds an open task (under mu): the watchdog watches the
// lane's agent, whose pane runs in the lane's dir, and its needs-you{blocked} is the owner's toast. A lane that names
// no agent is watched by the one agent its dir proves (the watchdogs' agentOf), so any of its panes is skipped.
func (p *proj) blockedSkipped(agent, cwd string) bool {
	for _, l := range p.lanes {
		if p.tasks[l.Task] == nil || !inDir(cwd, l.Dir) {
			continue
		}
		if l.Agent == "" || l.Agent == agent {
			return true
		}
	}
	return false
}

// firstLine is s's first line ("" for no text).
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
