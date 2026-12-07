// question.go: the agent's own structured question, as its question hook posts it before the CLI draws the dialog:
// held per agent in this serve's memory only (never the event log, no state file: a restarted serve holds none, and the
// keys face answers a question still up), shown on the agent's status entry while its pane is blocked, and how it ended
// shown for wire.AskedFor after it clears.
package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// heldQuestion is the question an agent's CLI shows or is about to show (keyed by agent in App.questions): the
// question as posted (its ID the CLI's call id), the pane the agent ran in when it came, whether that pane was seen
// blocked since (the hook fires before the dialog draws, so leaving blocked clears it only after a blocked sighting)
// and when serve took it (UnixNano). Also:
//   - shown: a screen read showed one of its question steps while its pane is blocked this time (a proven match: the
//     row takes it on the dialog's last step on that alone, wire.AgentStatus.QuestionShown); cleared when the pane is
//     not blocked and on a layout refresh (unproveQuestions). The screen check reads again on each pass until it is
//     made (questionShownRule);
//   - logged: the screen check's one diagnostic line for it went to serve's log;
//   - round: how many layout refreshes reset its proof (unproveQuestions): a screen check picked before one does not
//     mark it shown after it.
type heldQuestion struct {
	Q      wire.Question
	Pane   string
	Seen   bool
	Held   int64
	shown  bool
	logged bool
	round  int
}

// questionCall answers the socket's question request (wire.QuestionReq; an agent's question hook): the question is held
// for c.Agent, replacing any it held (that one ends: endQuestion), with the pane serve's identity table proves for the
// agent now; a pane already blocked counts as seen. Nothing is recorded in the event log or any file: the question is
// live state like the pane observations. Refused: no agent or no question, no served project, a session that is not the
// agent's current recorded one (a subagent's, a foreign session's), an agent no pane proves (serve not connected to its
// terminal included).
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
	now := a.opt.Now()
	if old := a.questions[c.Agent]; old != nil && old.Q.ID != c.Question.ID {
		a.endQuestion(c.Agent, now)
	}
	a.questions[c.Agent] = &heldQuestion{Q: *c.Question, Pane: w.Pane.ID, Seen: w.Pane.Status == "blocked",
		Held: now.UnixNano()}
	return "HELD " + c.Agent + " " + c.Question.ID, nil
}

// sweepQuestions applies the panes' observations to the held questions of p (under mu; after reconcile, so the table
// is current): a question whose pane is gone, or no longer proves its agent, ends; one
// whose pane is blocked is seen; one seen whose pane is no longer blocked ends (answered or dismissed) at the moment the
// pane left blocked. A pane not blocked clears the shown mark. Ends older than wire.AskedFor and send marks older than
// wire.AnsweredWithin are dropped. Not connected: nothing (no observation says anything; a lost stream dropped every
// record already, dropQuestions, and a refresh reset each one's proof, unproveQuestions).
func (a *App) sweepQuestions(p *proj) {
	if !a.connected {
		return
	}
	now := a.opt.Now()
	for agent, h := range a.questions {
		o := a.obs[h.Pane]
		gone := o == nil || a.projectOf(o.pane) != p
		if !gone {
			who, ok := p.reg.WhoIs(o.pane)
			gone = !ok || who != agent
		}
		if gone {
			a.endQuestion(agent, now)
			continue
		}
		if o.pane.Status != "blocked" {
			h.shown = false
		}
		switch {
		case o.pane.Status == "blocked" && !h.Seen:
			h.Seen = true
		case o.pane.Status != "blocked" && h.Seen:
			a.endQuestion(agent, o.since)
		}
	}
	for agent, end := range a.asked {
		if now.Sub(time.Unix(end.At, 0)) > wire.AskedFor {
			delete(a.asked, agent)
		}
	}
	for pane, at := range a.sent {
		if now.Sub(at) > wire.AnsweredWithin {
			delete(a.sent, pane)
		}
	}
}

// dropQuestions drops every held question and its proof (under mu): the terminal's stream is lost, and nothing seen
// while it is down says whether a question ended or another took its place (the hook's post of a newer one is refused
// while serve is not connected). No end is kept for them: nothing says how they ended. A question still up after the
// reconnect has no record, and the keys face answers it.
func (a *App) dropQuestions() {
	if len(a.questions) > 0 {
		a.logf("terminal: stream lost: %d held question(s) dropped (the keys face answers one still up)",
			len(a.questions))
	}
	clear(a.questions)
}

// unproveQuestions resets the proof of every held question (under mu): the terminal ended its stream as a refresh
// (port.Refreshed: a layout change the subscription cannot follow, herdr's workspace created or renamed, a pane moved),
// not a lost connection, so the records stay; the screen check proves each again from a question step on the next
// passes (questionShownRule), and until then a last step that names none of its texts carries no question on the row.
func (a *App) unproveQuestions() {
	for _, h := range a.questions {
		h.shown = false
		h.round++
	}
}

// endQuestion drops agent's held question (under mu) and keeps how it ended for wire.AskedFor (App.asked): web when
// serve sent into its pane in the wire.AnsweredWithin before left (the moment the pane left blocked, or now for any
// other end), terminal otherwise.
func (a *App) endQuestion(agent string, left time.Time) {
	h := a.questions[agent]
	if h == nil {
		return
	}
	delete(a.questions, agent)
	how := wire.EndedTerminal
	if at, ok := a.sent[h.Pane]; ok && !at.Before(left.Add(-wire.AnsweredWithin)) {
		how = wire.EndedWeb
	}
	a.asked[agent] = wire.QuestionEnd{ID: h.Q.ID, How: how, At: a.opt.Now().Unix()}
}

// clearQuestion ends agent's held question (under mu): its turn began or ended, or its session started.
func (a *App) clearQuestion(agent string) {
	if a.questions[agent] == nil {
		return
	}
	a.endQuestion(agent, a.opt.Now())
}

// questionOf is the question agent holds for its blocked pane (under mu): a copy for the status entry and whether a
// screen read showed one of its question steps while the pane is blocked this time (heldQuestion.shown); nil when it
// holds none, the pane is another or the pane is not blocked.
func (a *App) questionOf(agent string, o *seen) (*wire.Question, bool) {
	h := a.questions[agent]
	if h == nil || o.pane.Status != "blocked" || h.Pane != o.pane.ID {
		return nil, false
	}
	q := h.Q
	return &q, h.shown
}

// askedOf is how agent's last posted question ended, for the status entry (under mu): nil when none ended in the last
// wire.AskedFor.
func (a *App) askedOf(agent string, now time.Time) *wire.QuestionEnd {
	end, ok := a.asked[agent]
	if !ok || now.Sub(time.Unix(end.At, 0)) > wire.AskedFor {
		return nil
	}
	return &end
}

// heldText is the first question's text of the question held for pane (under mu; "" when none is held for it): the
// words the owner's toast and a lane worker's needs-you carry.
func (a *App) heldText(pane string) string {
	for _, h := range a.questions {
		if h.Pane == pane {
			return h.Q.FirstText()
		}
	}
	return ""
}

// markSent notes that serve is sending an answer into pane now (a walk's action, keys): a question that ends within
// wire.AnsweredWithin after it ended from the web. undo puts the mark back as it was, for a send that went nowhere.
func (a *App) markSent(pane string) (undo func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	before, had := a.sent[pane]
	a.sent[pane] = a.opt.Now()
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if had {
			a.sent[pane] = before
		} else {
			delete(a.sent, pane)
		}
	}
}

// ruleQuestionShown is the screen check's key in the rule pass.
const ruleQuestionShown = "question-shown"

// shownCheck is one held question the screen check reads for: its agent, its pane's kind and the record as picked.
type shownCheck struct {
	agent, kind string
	h           heldQuestion
}

// questionShownRule picks, on each pass, every held question whose pane in p is blocked and whose proof is not yet made
// (heldQuestion.shown) for the screen check (checkQuestion), in agent order: a read that does not prove it is "not
// yet", and the next pass reads again while the pane stays blocked.
func questionShownRule(_ context.Context, a *App, p *proj, _ *Loop, _ time.Time) (int64, action, bool) {
	a.mu.Lock()
	names := make([]string, 0, len(a.questions))
	for agent := range a.questions {
		names = append(names, agent)
	}
	sort.Strings(names)
	var due []shownCheck
	for _, name := range names {
		held := a.questions[name]
		o := a.obs[held.Pane]
		if o == nil || a.projectOf(o.pane) != p || held.shown || o.pane.Status != "blocked" {
			continue
		}
		due = append(due, shownCheck{agent: name, kind: o.pane.Agent, h: *held})
	}
	a.mu.Unlock()
	if len(due) == 0 {
		return 0, action{}, false
	}
	return due[0].h.Held, action{after: func(ctx context.Context) {
		for _, c := range due {
			a.checkQuestion(ctx, p, c.agent, c.kind, c.h)
		}
	}}, true
}

// checkQuestion reads the screen of h's pane once (h is agent's held question as picked; not under mu). A read of a
// question step (agents.QuestionShown, the last step aside) while the pane is blocked marks it shown. Any other read (a
// read error, no question dialog, a frame mid-draw, the dialog's last step) is not yet a proof: the next pass reads
// again. A read that does not show h by the row's rule (a question step; the last step when its review lines name h's
// texts, agents.ReviewNames, or h is shown) is one line naming what the kind's reader read, once per record: the reason
// the page offers no form for a question serve holds. No toast, no line to the lead.
func (a *App) checkQuestion(ctx context.Context, p *proj, agent, kind string, h heldQuestion) {
	seen, why := a.questionRead(ctx, p, kind, h.Pane)
	asked := h.Q.Asked()
	at := -1
	if why == "" {
		at = agents.QuestionShown(seen, asked)
		if at < 0 {
			why = fmt.Sprintf("%s's reader reads a question %q with %d rows (step %d of %d), which is none of its %d",
				kind, seen.Title, len(seen.Rows), seen.Step, seen.Steps, len(asked))
		}
	}
	step := at >= 0 && at < len(asked)
	a.mu.Lock()
	cur := a.questions[agent]
	if cur == nil || cur.Held != h.Held || cur.round != h.round {
		a.mu.Unlock()
		return
	}
	o := a.obs[cur.Pane]
	if o == nil || o.pane.Status != "blocked" {
		a.mu.Unlock()
		return
	}
	cur.shown = cur.shown || step
	shown := cur.shown
	if at == len(asked) && !shown && !agents.ReviewNames(seen, asked) {
		why = kind + "'s reader reads the dialog's last step, whose lines name none of its questions, and no read " +
			"showed one of its questions while the pane is blocked"
	}
	log := why != "" && !shown && !cur.logged && a.opt.Screen != nil
	cur.logged = cur.logged || log
	a.mu.Unlock()
	if log {
		a.logf("question %s of %s: pane %s is blocked, but its screen shows none of it: %s", h.Q.ID, agent, h.Pane, why)
	}
}

// questionRead is the question dialog the kind's reader finds on pane's screen, its last port.AnswerScreen rows, or
// why none is read: no screen read (none, or an error), no kind serve knows, or no question dialog the reader knows.
func (a *App) questionRead(ctx context.Context, p *proj, kind, pane string) (agents.ScreenQuestion, string) {
	if a.opt.Screen == nil {
		return agents.ScreenQuestion{}, "serve reads no screens"
	}
	text, err := a.opt.Screen(ctx, pane, port.AnswerScreen)
	if err != nil {
		return agents.ScreenQuestion{}, "its screen could not be read: " + err.Error()
	}
	k := p.kind(kind)
	if k == nil {
		return agents.ScreenQuestion{}, fmt.Sprintf("serve knows no kind %s to read it", Dash(kind))
	}
	seen, ok := agents.QuestionOnScreen(k, text)
	if !ok {
		return agents.ScreenQuestion{}, fmt.Sprintf("%s's reader finds no question dialog in its last %d rows (a "+
			"dialog taller than that, a pane narrower than the reader knows, another dialog, or a drawing the reader "+
			"does not know)", kind, port.AnswerScreen)
	}
	return seen, ""
}
