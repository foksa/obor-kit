// blocked.go: the blocked agent's rule: every agent pane obor resolves whose terminal status is blocked gets the
// owner one toast per wait (docs/research/owner-notifications.md).
package app

import (
	"cmp"
	"context"
	"sort"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/describe"
)

// ruleBlocked is the blocked agent's rule: its key in the rule pass.
const ruleBlocked = "blocked"

// blockedWait is one agent blocked now: the agent's name, its pane (as its readers take it, evidencePane) and the
// moment the observation of its blocked status began (seen.since, UnixNano).
type blockedWait struct {
	agent string
	pane  evidencePane
	since int64
}

// blockedRule toasts the owner for the first agent an observation finds blocked that has not been toasted for this
// wait: keyed by the agent and the moment its status became blocked (App.blocked), so a pass after the first sends
// nothing while the status stays blocked, and a status that leaves blocked and comes back is a new wait with its own
// toast. An agent whose lane holds an open task is skipped: the watchdog's needs-you{blocked} line toasts it already,
// and so is a pane with a trust needs-you in force: the needs rule toasts that one.
// The toast's body is worded from the dialog the pane waits at (blockedRead, the watchdog's read): at a question
// describe.AtQuestion, at any other the pane's note, else the first line its screen shows.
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
		ep, kind := p.sessionPane(pane)
		waits = append(waits, blockedWait{agent: agent, pane: evidencePane{pane: ep, kind: kind}, since: since})
	}
	sort.Slice(waits, func(i, j int) bool {
		if waits[i].agent != waits[j].agent {
			return waits[i].agent < waits[j].agent
		}
		return waits[i].pane.pane.ID < waits[j].pane.pane.ID
	})
	a.mu.Unlock()
	if len(waits) == 0 {
		return 0, action{}, false
	}
	w := waits[0]
	dialog, lines := a.blockedRead(ctx, p.kind(w.pane.kind), w.pane.pane)
	body := describe.AtQuestion
	if dialog != agents.DialogQuestion {
		body = cmp.Or(w.pane.pane.Note, firstLine(lines))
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
