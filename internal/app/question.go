// question.go: the agent's own structured question, as its question hook posts it before the CLI draws the dialog:
// held per agent in this serve's memory only (never the event log, no state file: a restarted serve holds none, and the
// keys face answers a question still up), shown on the agent's status entry while its pane is blocked, and how it ended
// shown for wire.AskedFor after it clears.
package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// heldQuestion is the question an agent's CLI shows or is about to show (keyed by agent in App.questions): the
// question as posted (its ID the CLI's call id), the agent's pane (the one serve's identity table proves for the
// agent: sweepQuestions follows it to another pane id), the agent's kind when it came, whether the pane was seen
// blocked since (the hook fires before the dialog draws, so leaving blocked clears it only after a blocked sighting)
// and when serve took it (UnixNano). Its proof for the current blocked spell (proven) is the one gate on using it:
// every consumer (the status entry, questionOf; the toast and a worker's needs-you, heldText; a keys-face action,
// answerAction) takes it only while it is proven, and falls back to the pane's note and screen as with no record. The
// proof is:
//   - shown: a screen read showed one of its question steps (wire.AgentStatus.QuestionShown), or
//   - named: a screen read showed the dialog's last step naming its question texts (agents.ReviewNames).
//
// Both are cleared when the pane is not blocked, on every end of the terminal's stream and when the record follows
// the agent to another pane (unprove); the screen check reads again on each pass until one is made
// (questionShownRule). Also:
//   - logged: the screen check's one diagnostic line for it went to serve's log;
//   - round: how many resets of its proof there were (unprove): a screen check picked before one does not prove it
//     after it;
//   - answered, ended: serve's record of its answers (agents.AnswerRecord), each question's (nil: none), and the
//     step its last walk ended on (1-based; 0: none).
type heldQuestion struct {
	Q        wire.Question
	Pane     string
	Kind     string
	Seen     bool
	Held     int64
	shown    bool
	named    bool
	logged   bool
	round    int
	answered []*bool
	ended    int
}

// record is h's answer record for the status entry (nil: no entry set).
func (h *heldQuestion) record() []*bool {
	for _, b := range h.answered {
		if b != nil {
			return slices.Clone(h.answered)
		}
	}
	return nil
}

// proven: a screen read in this blocked spell showed one of its question steps or its review naming its texts.
func (h *heldQuestion) proven() bool { return h.shown || h.named }

// unprove resets the proof: nothing read before says what the pane shows now.
func (h *heldQuestion) unprove() {
	h.shown, h.named = false, false
	h.round++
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
	a.questions[c.Agent] = &heldQuestion{Q: *c.Question, Pane: w.Pane.ID, Kind: w.Pane.Agent,
		Seen: w.Pane.Status == "blocked", Held: now.UnixNano()}
	return "HELD " + c.Agent + " " + c.Question.ID, nil
}

// sweepQuestions applies the panes' observations to the held questions of p (under mu; after reconcile, so the table
// is current). Each record follows its agent: the pane serve's identity table proves for it now (whereIs; a moved
// pane under a new id after a reconnect's snapshot included), its proof reset when that is another pane (unprove: made
// again from that pane's screen). An agent no pane proves now (gone, two panes claiming it, another project's) or one
// whose pane runs another kind ends its record; one whose pane is blocked is seen; one seen whose pane is no longer
// blocked ends (answered or dismissed) at the moment the pane left blocked. A pane not blocked resets the proof. Ends
// older than wire.AskedFor and send marks older than wire.AnsweredWithin are dropped. Not connected: nothing (no
// observation says anything; the stream's end reset every record's proof, unproveQuestions).
func (a *App) sweepQuestions(p *proj) {
	if !a.connected {
		return
	}
	now := a.opt.Now()
	for agent, h := range a.questions {
		w := a.whereIs(p, agent)
		o := a.obs[w.Pane.ID]
		if w.State != Identified || o == nil || w.Pane.Agent != h.Kind {
			a.endQuestion(agent, now)
			continue
		}
		if o.pane.ID != h.Pane {
			h.Pane = o.pane.ID
			h.unprove()
		}
		if o.pane.Status != "blocked" && h.proven() {
			h.unprove()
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

// unproveQuestions resets the proof of every held question (under mu): the terminal's stream ended (any end: a
// refresh, a gap, a lost connection), and nothing seen before says what a pane shows after it (a question answered
// and another dialog up in between). The records stay, unused until proven (heldQuestion): the reconnect's sweep
// ends or follows each (sweepQuestions), and the screen check proves each again from its pane's screen on the next
// passes (questionShownRule).
func (a *App) unproveQuestions() {
	for _, h := range a.questions {
		h.unprove()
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

// questionOf is the question agent holds for its blocked pane (under mu): a copy for the status entry, whether a
// screen read showed one of its question steps while the pane is blocked this time (heldQuestion.shown) and serve's
// record of its answers (heldQuestion.record); nil when it holds none, the pane is another, the pane is not blocked or
// the record is not proven for this blocked spell.
func (a *App) questionOf(agent string, o *seen) (*wire.Question, bool, []*bool) {
	h := a.questions[agent]
	if h == nil || o.pane.Status != "blocked" || h.Pane != o.pane.ID || !h.proven() {
		return nil, false, nil
	}
	q := h.Q
	return &q, h.shown, h.record()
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

// heldText is the first question's text of the question held for pane (under mu; "" when none is held for it, or the
// one held is not proven for this blocked spell): the words the owner's toast and a lane worker's needs-you carry. A
// caller proves the record first (proveHeld), so a dialog up already gives its own words.
func (a *App) heldText(pane string) string {
	for _, h := range a.questions {
		if h.Pane == pane && h.proven() {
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

// shownDue is agent's held question as the screen check reads for it (under mu): ok only while its pane in p is
// blocked and its proof is not yet made (heldQuestion.proven).
func (a *App) shownDue(p *proj, agent string) (shownCheck, bool) {
	held := a.questions[agent]
	if held == nil || held.proven() {
		return shownCheck{}, false
	}
	o := a.obs[held.Pane]
	if o == nil || a.projectOf(o.pane) != p || o.pane.Status != "blocked" {
		return shownCheck{}, false
	}
	return shownCheck{agent: agent, kind: o.pane.Agent, h: *held}, true
}

// proveHeld runs the screen check now for the question held for pane in p when its proof is due (shownDue; not under
// mu): a toast or needs-you about to be built from it takes the record's words on a dialog already up, not only from
// the next pass.
func (a *App) proveHeld(ctx context.Context, p *proj, pane string) {
	a.mu.Lock()
	var c shownCheck
	ok := false
	for agent, h := range a.questions {
		if h.Pane == pane {
			c, ok = a.shownDue(p, agent)
			break
		}
	}
	a.mu.Unlock()
	if ok {
		a.checkQuestion(ctx, p, c.agent, c.kind, c.h)
	}
}

// questionShownRule picks, on each pass, every held question whose proof is due (shownDue) for the screen check
// (checkQuestion), in agent order: a read that does not prove it is "not yet", and the next pass reads again while the
// pane stays blocked.
func questionShownRule(_ context.Context, a *App, p *proj, _ *Loop, _ time.Time) (int64, action, bool) {
	a.mu.Lock()
	names := make([]string, 0, len(a.questions))
	for agent := range a.questions {
		names = append(names, agent)
	}
	sort.Strings(names)
	var due []shownCheck
	for _, name := range names {
		if c, ok := a.shownDue(p, name); ok {
			due = append(due, c)
		}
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
// question step (agents.QuestionShown, the last step aside) while the pane is blocked marks it shown; a read of the
// dialog's last step whose review lines name h's texts (agents.ReviewNames) marks it named. Any other read (a read
// error, no question dialog, a frame mid-draw, a last step naming none of them) is not yet a proof: the next pass reads
// again. A read that does not show h by the row's rule (a question step; the last step when its review lines name h's
// texts, or h is shown) is one line naming what the kind's reader read, once per record: the reason the page's row
// carries no question for a question serve holds. No toast, no line to the lead.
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
	named := at == len(asked) && agents.ReviewNames(seen, asked)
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
	cur.named = cur.named || named
	shown := cur.shown
	if at == len(asked) && !shown && !named {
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
