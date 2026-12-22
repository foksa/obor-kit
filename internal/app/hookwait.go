// hookwait.go: the open waits on the owner that the agents' own hooks report (obor hook wait): one record per agent in
// serve's memory, opened by a start, closed by an end, a turn event or its pane going. An idle or done pane with an
// open one reads blocked, a working one at a background question too (port.AtDialog), and the record's text words the
// wait's notes.
package app

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
)

// hookWait is one agent's open wait as its hook reported it: the pane the agent ran in then, the session that asks (a
// subagent's own, not its parent's), the ask's id ("": the kind gives none), its dialog type (agents.DialogQuestion or
// DialogPermission) and its text on one line ("": none given). background: a question the agent works on beside, which
// shows it blocked while its terminal reads working. seeded: read back from the log at load; the pane observed working
// closes such a one, since its end may have come while no serve ran (a background one's pane is observed blocked: it
// stays until its end or a turn event).
type hookWait struct {
	pane, session, id  string
	dialog, text       string
	background, seeded bool
}

// closes: event e of session with the ask's id ("" none) closes w. An end that names an id closes the wait of that id
// alone; an end without one, and a turn event, close the wait of their own session.
func (w hookWait) closes(e, session, id string) bool {
	if e == wire.WaitEnd && id != "" {
		return w.id == id
	}
	return session != "" && w.session == session
}

// waitCall answers the socket's wait request (wire.WaitReq): a start opens the agent's wait, in place of an open one;
// an end or a turn event closes it when it is the one named (hookWait.closes). A change has serve read its panes' status
// again at once (dialogs). Refused: no agent or session named, an unknown event, a start of another type than a question
// or a permission or of an agent whose pane serve cannot tell, no served project at the request's root.
func (a *App) waitCall(c wire.WaitReq) (string, error) {
	if c.Agent == "" || c.Session == "" {
		return "", errors.New(wire.MethodWait + ": the agent and the session are required")
	}
	switch c.Event {
	case wire.WaitStart:
		if c.Type != agents.DialogQuestion && c.Type != agents.DialogPermission {
			return "", fmt.Errorf("%s: type %q: a wait is a %s or a %s", wire.MethodWait, c.Type, agents.DialogQuestion,
				agents.DialogPermission)
		}
	case wire.WaitEnd, wire.WaitTurn:
	default:
		return "", fmt.Errorf("%s: unknown event %q", wire.MethodWait, c.Event)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.projAt(c.Root)
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodWait, c.Root)
	}
	if c.Event != wire.WaitStart {
		if w, ok := p.hookWaits[c.Agent]; !ok || !w.closes(c.Event, c.Session, c.ID) {
			return "WAIT " + c.Agent + " (none closed)", nil
		}
		delete(p.hookWaits, c.Agent)
		a.dialogsChanged()
		return "WAIT " + c.Agent + " closed", nil
	}
	at := a.whereIs(p, c.Agent)
	if at.State != Identified {
		return "", fmt.Errorf("%s: %s", wire.MethodWait, notIdentified(c.Agent, at))
	}
	p.hookWaits[c.Agent] = hookWait{pane: at.Pane.ID, session: c.Session, id: c.ID, dialog: c.Type, text: waitText(c.Text),
		background: c.Background && c.Type == agents.DialogQuestion}
	a.dialogsChanged()
	return "WAIT " + c.Agent + " open", nil
}

// waitText is a wait's text as its notes carry it: one line, at most questionChars runes of its beginning.
func waitText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > questionChars {
		s = strings.TrimSpace(string(r[:questionChars]))
	}
	return s
}

// dialogsChanged has Serve's goroutine read the panes' status again at once (recheckDialogs), ahead of the next tick.
func (a *App) dialogsChanged() {
	select {
	case a.dialogs <- struct{}{}:
	default:
	}
}

// WaitAt is the open wait the hook of the agent in pane reported (the port's guard asks it at each read of a pane,
// port.WithWaits).
func (a *App) WaitAt(pane string) port.HookWait {
	w, ok := a.hookWaitAt(pane)
	return port.HookWait{Open: ok, Background: w.background}
}

// hookWaitAt is the open hook wait of the agent in pane (takes mu).
func (a *App) hookWaitAt(pane string) (hookWait, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.p == nil {
		return hookWait{}, false
	}
	return a.p.hookWaitAt(pane)
}

// hookWaitAt is the open hook wait of the agent in pane (under App.mu).
func (p *proj) hookWaitAt(pane string) (hookWait, bool) {
	for _, w := range p.hookWaits {
		if w.pane == pane {
			return w, true
		}
	}
	return hookWait{}, false
}

// waitsAtPane closes the hook wait at pane when the pane, as observed now, ends it: it runs no agent, or it reads
// working and the wait was seeded (under mu).
func (a *App) waitsAtPane(pane port.Pane) {
	if a.p == nil {
		return
	}
	for agent, w := range a.p.hookWaits {
		if w.pane == pane.ID && (pane.Agent == "" || w.seeded && pane.Status == "working") {
			delete(a.p.hookWaits, agent)
		}
	}
}

// dropGoneWaits closes every hook wait whose pane is not among the panes known (under mu).
func (a *App) dropGoneWaits() {
	if a.p == nil {
		return
	}
	for agent, w := range a.p.hookWaits {
		if a.obs[w.pane] == nil {
			delete(a.p.hookWaits, agent)
		}
	}
}

// seedHookWaits opens, at load, the wait of each open agent.waiting fact a hook's record worded (event.WaitingByHook).
func (p *proj) seedHookWaits() {
	for agent, w := range p.folded.waits {
		if w.Source != event.WaitingByHook || w.Pane == "" || w.Session == "" {
			continue
		}
		p.hookWaits[agent] = hookWait{pane: w.Pane, session: w.Session, id: w.ID, dialog: w.Dialog, text: w.Note,
			background: w.Background, seeded: true}
	}
}

// waitNote is the note of a blocked pane's wait: the text of its hook's record w (zero: no open one), else the pane's
// own note, else the first of its screen's lines.
func waitNote(w hookWait, pane port.Pane, lines string) string {
	return cmp.Or(w.text, pane.Note, project.FirstLine(lines))
}
