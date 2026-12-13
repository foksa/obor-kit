// blocked.go: the blocked agent's rules over the pane observation: every agent pane obor resolves whose terminal
// status is blocked gets the owner one toast per wait (docs/research/owner-notifications.md), and one fact
// agent.waiting per wait (and agent.waiting.ended at its end) for the feed's consumers.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"obor/internal/agents"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/osnotify"
	"obor/internal/project"
)

// ruleBlocked is the blocked agent's rule: its key in the rule pass.
const ruleBlocked = "blocked"

// blockedWait is one agent pane of the project observed blocked now: the agent's name (p.reg.WhoIs), its pane (as
// its readers take it, evidencePane: sessionPane's, since its observation's) and the moment the observation of its
// blocked status began (seen.since, UnixNano).
type blockedWait struct {
	agent string
	pane  evidencePane
	since int64
}

// blockedWaits is p's agent panes observed blocked now, each resolved to its agent (under mu), by agent then pane id:
// the one read of the blocked observation the toast (blockedRule), the waiting facts (ownerWaitingRule) and the quiet
// summary (quietItems) take. The terminal's connection and the toast's skips (blockedSkipped) are the callers'.
func (a *App) blockedWaits(p *proj) []blockedWait {
	var waits []blockedWait
	for _, o := range a.obs {
		pane := o.pane
		if pane.Agent == "" || pane.Status != "blocked" || a.projectOf(pane) != p {
			continue
		}
		agent, ok := p.reg.WhoIs(pane)
		if !ok {
			continue
		}
		ep, kind := p.sessionPane(pane)
		waits = append(waits, blockedWait{agent: agent, pane: evidencePane{pane: ep, kind: kind, since: o.since},
			since: o.since.UnixNano()})
	}
	sort.Slice(waits, func(i, j int) bool {
		if waits[i].agent != waits[j].agent {
			return waits[i].agent < waits[j].agent
		}
		return waits[i].pane.pane.ID < waits[j].pane.pane.ID
	})
	return waits
}

// blockedRule toasts the owner for the first agent an observation finds blocked that has not been toasted for this
// wait: keyed by the agent and the moment its status became blocked (notes.blocked), so a pass after the first sends
// nothing while the status stays blocked, and a status that leaves blocked and comes back is a new wait with its own
// toast. An agent whose lane holds an open task is skipped: the watchdog's needs-you{blocked} has its own delayed
// note (needsNoteRule), and so is a pane with a trust needs-you in force, which has one too.
// The toast's body is worded from the dialog the pane waits at (blockedRead, the watchdog's read): at a question
// describe.AtQuestion, at any other the pane's note, else the first line its screen shows.
// A wait counts once it has lasted the settings' wait_delay (waitDue from its observation's since; not the rule's
// settle, which would count from the first agent's key and make a second agent wait again after the first one's toast):
// younger waits are dropped before the first agent is picked, each noting its due time for the wake timer.
// The rule has no line, so another agent due waits a pass: each is its own key, and its due time wakes the loop at
// once. The wait's moment and the toast's record are the process's live state (notes.blocked, like the observation in
// App.obs): a replay that keeps the observation keeps the wait, so an agent still blocked is no second toast. A
// terminal that is not connected is no evidence: no toast and no due time.
func blockedRule(ctx context.Context, a *App, p *proj, _ *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	if !a.connected {
		a.mu.Unlock()
		return 0, action{}, false
	}
	var waits []blockedWait
	for _, w := range a.blockedWaits(p) {
		if p.blockedSkipped(w) || a.notes.blocked[w.agent] == w.since { // skipped, or this wait's toast went
			continue
		}
		waits = append(waits, w)
	}
	a.mu.Unlock()
	if len(waits) == 0 {
		return 0, action{}, false
	}
	delay := a.waitDelay()
	var due []blockedWait
	for _, w := range waits {
		at, st := waitDue(time.Unix(0, w.since), delay, false, a.since, now)
		if st != noteGoes || len(due) > 0 { // a younger wait, or one due after this pass's
			a.noteDue(at)
		}
		if st == noteGoes {
			due = append(due, w)
		}
	}
	if len(due) == 0 {
		return 0, action{}, false
	}
	w := due[0]
	dialog, lines := a.blockedRead(ctx, p.kind(w.pane.kind), w.pane.pane, w.since)
	body := describe.AtQuestion
	if dialog != agents.DialogQuestion {
		body = cmp.Or(w.pane.pane.Note, project.FirstLine(lines))
	}
	note := osnotify.Note{
		Key:    fmt.Sprintf("%s/blocked/%s/%d", p.name, w.agent, w.since),
		Group:  p.name,
		Kind:   osnotify.KindDialog,
		Title:  "obor: " + p.name + ": " + w.agent + " waits on you",
		Body:   body,
		Target: osnotify.Target{Kind: osnotify.TargetAgent, Project: p.name, ID: w.agent},
	}
	return w.since, action{after: func(ctx context.Context) {
		a.toast(ctx, p, note)
		a.mu.Lock()
		a.notes.blocked[w.agent] = w.since
		a.mu.Unlock()
	}}, true
}

// blockedSkipped: the toast skips blocked wait w (under mu), and so does the quiet summary's list of agents at a
// dialog: a trust needs-you is in force for its pane (that needs-you has its own note), or its agent is the worker of
// a lane that holds an open task (openLaneTask: the watchdog's needs-you{blocked} is the owner's toast).
func (p *proj) blockedSkipped(w blockedWait) bool {
	return p.trustShown(w.pane.pane.ID) || p.openLaneTask(w.agent, w.pane.pane) != ""
}

// ruleOwnerWaiting is the owner-wait facts' rule: its key in the rule pass.
const ruleOwnerWaiting = "owner.waiting"

// ownerWaitNow is one agent blocked now for the waiting fact: its blocked wait and the open task of its lane, if it
// is a lane's worker.
type ownerWaitNow struct {
	blockedWait
	task string
}

// waitSinceText is a wait's since (UnixNano) as a fact carries it.
func waitSinceText(nano int64) string { return time.Unix(0, nano).UTC().Format(time.RFC3339Nano) }

// waitSinceNano is a wait's since text as UnixNano (0 when unreadable).
func waitSinceNano(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.UnixNano()
}

// openLaneTask is the open task agent's lane holds (under mu): "" when agent is no lane's worker with one. The
// watchdog watches the lane's agent, whose pane runs in the lane's dir; a lane that names no agent is watched by the
// one agent its dir proves (the watchdogs' agentOf), so any of its panes is that lane's worker.
func (p *proj) openLaneTask(agent string, pane port.Pane) string {
	for _, l := range p.lanes {
		if p.tasks[l.Task] == nil || !inDir(pane.Cwd, l.Dir) {
			continue
		}
		if l.Agent == "" || l.Agent == agent {
			return l.Task
		}
	}
	return ""
}

// ownerWaitingRule is the owner-wait facts' rule: one agent.waiting fact when a blocked wait begins, keyed by the agent
// and the wait's since as the toast is (a pass while it stays blocked writes nothing), and one agent.waiting.ended when
// that wait's status leaves blocked or its pane goes. Every agent the observation resolves counts (lead, workers,
// role agents): the toast's worker and trust skips do not apply here. The open waits are the log's fold
// (foldOwnerWaiting), so after a restart a wait still blocked with no agent.waiting for its since gets one and an agent.waiting
// with no end whose agent is no longer blocked gets its ended on the first pass. An end goes before a start (one
// action a pass, oldest agent first: a wait replaced unseen since its end ends first). Task is the lane's open
// task when the agent is its worker. The fact's dialog and note are the toast body's read (blockedRead).
func ownerWaitingRule(ctx context.Context, a *App, p *proj, _ *Loop, _ time.Time) (int64, action, bool) {
	a.mu.Lock()
	var now []ownerWaitNow
	for _, w := range a.blockedWaits(p) {
		now = append(now, ownerWaitNow{blockedWait: w, task: p.openLaneTask(w.agent, w.pane.pane)})
	}
	open := make(map[string]event.Waiting, len(p.folded.waits))
	for agent, w := range p.folded.waits {
		open[agent] = w
	}
	a.mu.Unlock()
	blocked := map[string]ownerWaitNow{}
	var waits []ownerWaitNow
	for _, c := range now {
		if _, dup := blocked[c.agent]; dup {
			continue
		}
		blocked[c.agent] = c
		waits = append(waits, c)
	}
	type ending struct{ agent, since string }
	var ends []ending
	for agent, w := range open {
		if cur, ok := blocked[agent]; !ok || waitSinceText(cur.since) != w.Since {
			ends = append(ends, ending{agent, w.Since})
		}
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i].agent < ends[j].agent })
	if len(ends) > 0 {
		e := ends[0]
		d := event.Waiting{Agent: e.agent, Since: e.since}
		return waitSinceNano(e.since), action{call: func(context.Context) error {
			if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepAgentWaitingEnded, Kind: event.KindFact}, d) {
				return fmt.Errorf("the event log refused agent.waiting.ended for %s", e.agent)
			}
			return nil
		}}, true
	}
	for _, c := range waits {
		if w, ok := open[c.agent]; ok && w.Since == waitSinceText(c.since) {
			continue
		}
		dialog, lines := a.blockedRead(ctx, p.kind(c.pane.kind), c.pane.pane, c.since)
		d := event.Waiting{Agent: c.agent, Task: c.task, Pane: c.pane.pane.ID, Dialog: dialog,
			Since: waitSinceText(c.since), Note: cmp.Or(c.pane.pane.Note, project.FirstLine(lines))}
		return c.since, action{call: func(context.Context) error {
			if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepAgentWaiting, Kind: event.KindFact}, d) {
				return fmt.Errorf("the event log refused agent.waiting for %s", c.agent)
			}
			return nil
		}}, true
	}
	return 0, action{}, false
}

// foldOwnerWaiting folds one agent.waiting or agent.waiting.ended fact (its task MsgTask; a dispatch's waiting fact of a task
// is foldWaiting's): the agent's open wait, ended by its matching ended fact.
func (p *proj) foldOwnerWaiting(r event.Record) {
	if r.Task != event.MsgTask || r.Kind != event.KindFact ||
		(r.Step != event.StepAgentWaiting && r.Step != event.StepAgentWaitingEnded) {
		return
	}
	var d event.Waiting
	if json.Unmarshal(r.Data, &d) != nil || d.Agent == "" || d.Since == "" {
		return
	}
	if p.folded.waits == nil {
		p.folded.waits = map[string]event.Waiting{}
	}
	if r.Step == event.StepAgentWaiting {
		p.folded.waits[d.Agent] = d
		return
	}
	if cur, ok := p.folded.waits[d.Agent]; ok && cur.Since == d.Since {
		delete(p.folded.waits, d.Agent)
	}
}
