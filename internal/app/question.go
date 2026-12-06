// question.go: the agent's own structured question, as its question hook posts it before the CLI draws the dialog:
// held in serve's memory per agent (never the event log), shown on the agent's status entry while its pane is blocked.
package app

import (
	"errors"
	"fmt"

	"obor/internal/app/wire"
)

// heldQuestion is the question an agent's CLI shows or is about to show (keyed by agent in App.questions): the
// question as posted (its ID the CLI's call id), the pane the agent ran in when it came, and whether that pane was seen
// blocked since (the hook fires before the dialog draws, so leaving blocked clears it only after a blocked sighting).
type heldQuestion struct {
	q    wire.Question
	pane string
	seen bool
}

// questionCall answers the socket's question request (wire.QuestionReq; an agent's question hook): the question is held
// for c.Agent, replacing any it held, with the pane serve's identity table proves for the agent now; a pane already
// blocked counts as seen. Nothing is recorded in the event log: the question is live state like the pane observations,
// and one lost at a restart only means no question on the entry. Refused: no agent or no question, no served project,
// a session that is not the agent's current recorded one (a subagent's, a foreign session's), an agent no pane proves.
func (a *App) questionCall(c wire.QuestionReq) (string, error) {
	if c.Agent == "" || c.Question == nil || c.Question.ID == "" || len(c.Question.Questions) == 0 {
		return "", errors.New(wire.MethodQuestion + ": the agent and a question with its id are required")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.projAt(c.Root)
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodQuestion, c.Root)
	}
	if s, ok := p.session(c.Agent); ok && c.Session != "" && s.ID != c.Session {
		return "", fmt.Errorf("%s: session %s is not %s's current session %s: not held", wire.MethodQuestion, c.Session,
			c.Agent, s.ID)
	}
	w := a.whereIs(p, c.Agent)
	if w.State != Identified {
		return "", fmt.Errorf("%s: no pane proves %s: not held", wire.MethodQuestion, c.Agent)
	}
	a.questions[c.Agent] = &heldQuestion{q: *c.Question, pane: w.Pane.ID, seen: w.Pane.Status == "blocked"}
	return "HELD " + c.Agent + " " + c.Question.ID, nil
}

// sweepQuestions applies the panes' observations to the held questions of p (under mu; after reconcile, so the table
// is current): a question whose pane is gone, or no longer proves its agent, is cleared; one whose pane is blocked is
// seen; one seen whose pane is no longer blocked is cleared (answered or dismissed). Not connected: nothing (no
// observation says anything).
func (a *App) sweepQuestions(p *proj) {
	if !a.connected {
		return
	}
	for agent, h := range a.questions {
		o := a.obs[h.pane]
		if o == nil || a.projectOf(o.pane) != p {
			delete(a.questions, agent)
			continue
		}
		if who, ok := p.reg.WhoIs(o.pane); !ok || who != agent {
			delete(a.questions, agent)
			continue
		}
		switch {
		case o.pane.Status == "blocked":
			h.seen = true
		case h.seen:
			delete(a.questions, agent)
		}
	}
}

// clearQuestion drops agent's held question (under mu): its turn began or ended, or its session started.
func (a *App) clearQuestion(agent string) { delete(a.questions, agent) }

// questionOf is the question agent holds for its blocked pane (under mu): a copy for the status entry, nil when it
// holds none, the pane is another, or the pane is not blocked.
func (a *App) questionOf(agent string, o *seen) *wire.Question {
	h := a.questions[agent]
	if h == nil || o.pane.Status != "blocked" || h.pane != o.pane.ID {
		return nil
	}
	q := h.q
	return &q
}
