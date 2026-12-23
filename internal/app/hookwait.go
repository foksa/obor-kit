// hookwait.go: the open waits on the owner that the agents' own hooks report (obor hook wait): one per agent, opened by
// a start, closed by an end, a turn event, its pane going or the terminal's own word that the pane moved on (endedBy).
// The log owns them: each change is a hook.wait or hook.wait.ended fact as it happens, whatever the pane's status, and
// the open ones are the facts' fold (folded.hookWaits), live and after a restart. An idle or done pane with an open one
// reads blocked, and its text words the wait's notes.
package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
)

// hookWait is one agent's open wait as its hook reported it, and the seq of its hook.wait fact (0: no wait).
type hookWait struct {
	event.HookWait
	seq int64
}

// closes: event e of session with the ask's id ("" none) closes w. An end that names an id closes the wait of that id
// alone; an end without one, and a turn event, close the wait of their own session.
func (w hookWait) closes(e, session, id string) bool {
	if e == wire.WaitEnd && id != "" {
		return w.ID == id
	}
	return session != "" && w.Session == session
}

// waitCall answers the socket's wait request (wire.WaitReq): a start opens the agent's wait, in place of an open one;
// an end or a turn event closes it when it is the one named (hookWait.closes). A change has serve read its panes' status
// again at once (dialogs). Refused: no agent or session named, an unknown event, a start of another type than a question
// or a permission or of an agent whose pane serve cannot tell, no served project at the request's root, a change the
// event log refused (the wait stays as it was).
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
		w, ok := p.folded.hookWaits[c.Agent]
		if !ok || !w.closes(c.Event, c.Session, c.ID) {
			return "WAIT " + c.Agent + " (none closed)", nil
		}
		if !a.endHookWait(p, w) {
			return "", fmt.Errorf("%s: the event log refused the end of %s's wait", wire.MethodWait, c.Agent)
		}
		a.dialogsChanged()
		return "WAIT " + c.Agent + " closed", nil
	}
	at := a.whereIs(p, c.Agent)
	if at.State != Identified {
		return "", fmt.Errorf("%s: %s", wire.MethodWait, notIdentified(c.Agent, at))
	}
	d := event.HookWait{Agent: c.Agent, Pane: at.Pane.ID, Session: c.Session, ID: c.ID, Dialog: c.Type,
		Text: waitText(c.Text), Background: c.Background && c.Type == agents.DialogQuestion}
	if !a.recordLocked(p, event.Record{Task: event.MsgTask, Step: event.StepHookWait, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("%s: the event log refused %s's wait", wire.MethodWait, c.Agent)
	}
	a.dialogsChanged()
	return "WAIT " + c.Agent + " open", nil
}

// endHookWait records the end of open wait w (under mu); its fold closes it. False: the log refused it, w stays open.
func (a *App) endHookWait(p *proj, w hookWait) bool {
	return a.recordLocked(p, event.Record{Task: event.MsgTask, Step: event.StepHookWaitEnded, Kind: event.KindFact},
		event.HookWait{Agent: w.Agent, Session: w.Session, ID: w.ID})
}

// foldHookWait folds a hook wait's fact into folded.hookWaits: a start is its agent's open wait, in place of an open
// one; an end closes the agent's (one agent has one open wait, and each end is recorded on it under mu).
func (p *proj) foldHookWait(r event.Record) {
	if r.Task != event.MsgTask || r.Kind != event.KindFact ||
		(r.Step != event.StepHookWait && r.Step != event.StepHookWaitEnded) {
		return
	}
	var d event.HookWait
	if json.Unmarshal(r.Data, &d) != nil || d.Agent == "" {
		return
	}
	if r.Step == event.StepHookWaitEnded {
		delete(p.folded.hookWaits, d.Agent)
		return
	}
	p.folded.hookWaits[d.Agent] = hookWait{HookWait: d, seq: r.Seq}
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

// WaitAt is whether the hook of the agent in pane reported an open wait (the port's guard asks it at each read of a
// pane, port.WithWaits).
func (a *App) WaitAt(pane string) bool {
	_, ok := a.hookWaitAt(pane)
	return ok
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
	for _, w := range p.folded.hookWaits {
		if w.Pane == pane {
			return w, true
		}
	}
	return hookWait{}, false
}

// waitsAtPane closes the hook wait at the pane observed as now when the terminal's own word ends it (endedBy; before:
// the pane's observation before this one, nil the first). A pane the wait had serve read blocked against that word is
// read again without it (dialogsChanged). Under mu.
func (a *App) waitsAtPane(before, now *seen) {
	if a.p == nil {
		return
	}
	for _, w := range a.p.folded.hookWaits {
		if w.Pane == now.pane.ID && w.endedBy(before, now) && a.endHookWait(a.p, w) && now.word != "" {
			a.dialogsChanged()
		}
	}
}

// endedBy: the pane of w, observed as before (nil: not yet) and then as now, has moved on from w: it runs no agent; or
// its terminal begins working (one that worked before w and works on says nothing of w), unless w is a background
// question, which the agent works on beside; or its terminal leaves its own blocked for idle or done and w is a
// permission with no id. A question stays then: its dialog can be up with the terminal reading idle (a text in its free
// row).
func (w hookWait) endedBy(before, now *seen) bool {
	if now.pane.Agent == "" {
		return true
	}
	was := before.terminal()
	switch now.terminal() {
	case "working":
		return was != "working" && !w.Background
	case "idle", "done":
		return was == "blocked" && w.Dialog == agents.DialogPermission && w.ID == ""
	}
	return false
}

// dropGoneWaits closes every hook wait whose pane is not among the panes known (under mu).
func (a *App) dropGoneWaits() {
	if a.p == nil {
		return
	}
	for _, w := range a.p.folded.hookWaits {
		if a.obs[w.Pane] == nil {
			a.endHookWait(a.p, w)
		}
	}
}

// waitNote is the note of a blocked pane's wait: the text of its open hook wait w (zero: none), else the pane's
// own note, else the first of its screen's lines.
func waitNote(w hookWait, pane port.Pane, lines string) string {
	return cmp.Or(w.Text, pane.Note, project.FirstLine(lines))
}
