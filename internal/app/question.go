// question.go: the agent's own structured question, as its question hook posts it before the CLI draws the dialog:
// held per agent (never the event log; one state file keeps it across a restart), shown on the agent's status entry
// while its pane is blocked, and how it ended shown for wire.AskedFor after it clears.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
)

// heldQuestion is the question an agent's CLI shows or is about to show (keyed by agent in App.questions): the
// question as posted (its ID the CLI's call id), the pane the agent ran in when it came, whether that pane was seen
// blocked since (the hook fires before the dialog draws, so leaving blocked clears it only after a blocked sighting)
// and when serve took it (UnixNano). The exported fields are the state file's (project.QuestionsFile); the others live
// in this serve only:
//   - checked: the screen check ran for it while its pane was blocked (questionShownRule; a restarted serve checks
//     again);
//   - restored: the state file kept it unseen, and no screen read of its pane since serve's start showed one of its
//     questions: it is on no status entry, toast or needs-you, and the screen check keeps it or drops it;
//   - shown: a screen read showed one of its question steps while its pane is blocked this time (a proven match: the
//     row takes it on the dialog's last step on that alone, wire.AgentStatus.QuestionShown); cleared when the pane is
//     not blocked.
type heldQuestion struct {
	Q        wire.Question `json:"question"`
	Pane     string        `json:"pane"`
	Seen     bool          `json:"seen,omitempty"`
	Held     int64         `json:"held"`
	checked  bool
	restored bool
	shown    bool
}

// questionCall answers the socket's question request (wire.QuestionReq; an agent's question hook): the question is held
// for c.Agent, replacing any it held (that one ends: endQuestion), with the pane serve's identity table proves for the
// agent now; a pane already blocked counts as seen. Nothing is recorded in the event log: the question is live state
// like the pane observations, kept in the state file. Refused: no agent or no question, no served project, a session
// that is not the agent's current recorded one (a subagent's, a foreign session's), an agent no pane proves.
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
	a.saveQuestions(p)
	return "HELD " + c.Agent + " " + c.Question.ID, nil
}

// sweepQuestions applies the panes' observations to the held questions of p (under mu; after reconcile, so the table
// is current): a question whose pane is gone, or no longer proves its agent, ends; one
// whose pane is blocked is seen; one seen whose pane is no longer blocked ends (answered or dismissed) at the moment the
// pane left blocked; a restored one waits for the screen check instead. A pane not blocked clears the shown mark. Ends
// older than wire.AskedFor and send marks older than wire.AnsweredWithin are dropped. Not connected: nothing (no
// observation says anything).
func (a *App) sweepQuestions(p *proj) {
	if !a.connected {
		return
	}
	now := a.opt.Now()
	changed := false
	for agent, h := range a.questions {
		o := a.obs[h.Pane]
		gone := o == nil || a.projectOf(o.pane) != p
		if !gone {
			who, ok := p.reg.WhoIs(o.pane)
			gone = !ok || who != agent
		}
		if gone {
			a.endQuestion(agent, now)
			changed = true
			continue
		}
		if h.restored {
			continue
		}
		if o.pane.Status != "blocked" {
			h.shown = false
		}
		switch {
		case o.pane.Status == "blocked" && !h.Seen:
			h.Seen, changed = true, true
		case o.pane.Status != "blocked" && h.Seen:
			a.endQuestion(agent, o.since)
			changed = true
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
	if changed {
		a.saveQuestions(p)
	}
}

// endQuestion drops agent's held question (under mu; the caller saves the state file) and keeps how it ended for
// wire.AskedFor (App.asked): web when serve sent into its pane in the wire.AnsweredWithin before left (the moment the
// pane left blocked, or now for any other end), terminal otherwise. A restored one no screen proved is dropped alone:
// nothing says it was up.
func (a *App) endQuestion(agent string, left time.Time) {
	h := a.questions[agent]
	if h == nil {
		return
	}
	delete(a.questions, agent)
	if h.restored {
		return
	}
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
	if a.p != nil {
		a.saveQuestions(a.p)
	}
}

// questionOf is the question agent holds for its blocked pane (under mu): a copy for the status entry and whether a
// screen read showed one of its question steps while the pane is blocked this time (heldQuestion.shown); nil when it
// holds none, the pane is another, the pane is not blocked, or it is restored and not yet proven on the screen.
func (a *App) questionOf(agent string, o *seen) (*wire.Question, bool) {
	h := a.questions[agent]
	if h == nil || h.restored || o.pane.Status != "blocked" || h.Pane != o.pane.ID {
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

// heldText is the first question's text of the question held for pane (under mu; "" when none is held for it, or it
// is restored and not yet proven on the screen): the words the owner's toast and a lane worker's needs-you carry.
func (a *App) heldText(pane string) string {
	for _, h := range a.questions {
		if h.Pane == pane && !h.restored {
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

// saveQuestions writes the held questions to p's state file (under mu; mode 0600): none held removes it. A failed
// write is a log line: the record stays in memory, and only a restart loses it.
func (a *App) saveQuestions(p *proj) {
	f := project.QuestionsFile(p.root)
	if len(a.questions) == 0 {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			a.logf("questions: %v", err)
		}
		return
	}
	b, err := json.Marshal(a.questions)
	if err == nil {
		err = project.WritePrivate(f, append(b, '\n'))
	}
	if err != nil {
		a.logf("questions: %v (held in memory only)", err)
	}
}

// loadQuestions is the held questions root's state file keeps (serve's start): none when there is no file; a file
// that does not parse is a log line and none. One kept unseen is restored: the screen check's first read of its pane
// keeps it only when it shows one of its questions. The first sweep drops one whose pane is gone, proves another agent
// or left blocked; the row's screen check keeps one the dialog no longer shows off the page.
func (a *App) loadQuestions(root string) map[string]*heldQuestion {
	out := map[string]*heldQuestion{}
	b, err := os.ReadFile(project.QuestionsFile(root))
	if err != nil {
		if !os.IsNotExist(err) {
			a.logf("questions: %v", err)
		}
		return out
	}
	if err := json.Unmarshal(b, &out); err != nil {
		a.logf("questions: %s: %v (none kept)", project.QuestionsFile(root), err)
		return map[string]*heldQuestion{}
	}
	for agent, h := range out {
		if h == nil || h.Q.ID == "" || h.Pane == "" {
			delete(out, agent)
			continue
		}
		h.restored = !h.Seen
	}
	return out
}

// ruleQuestionShown is the screen check's key in the rule pass.
const ruleQuestionShown = "question-shown"

// questionShownRule picks one held question per pass for the screen check (checkQuestion): a restored one whose pane is
// in p (whatever its status), else one not checked whose pane is blocked.
func questionShownRule(_ context.Context, a *App, p *proj, _ *Loop, _ time.Time) (int64, action, bool) {
	a.mu.Lock()
	names := make([]string, 0, len(a.questions))
	for agent := range a.questions {
		names = append(names, agent)
	}
	sort.Strings(names)
	var agent, kind string
	var h heldQuestion
	for _, name := range names {
		held := a.questions[name]
		o := a.obs[held.Pane]
		if o == nil || a.projectOf(o.pane) != p || !(held.restored || !held.checked && o.pane.Status == "blocked") {
			continue
		}
		agent, kind, h = name, o.pane.Agent, *held
		break
	}
	a.mu.Unlock()
	if agent == "" {
		return 0, action{}, false
	}
	return h.Held, action{after: func(ctx context.Context) { a.checkQuestion(ctx, p, agent, kind, h) }}, true
}

// checkQuestion reads the screen of h's pane once (h is agent's held question as picked; not under mu): a restored h
// stays held only when the read shows one of its question steps (agents.QuestionShown, the last step aside), else it is
// dropped with a log line. A read of a question step while the pane is blocked marks it shown. The check of a blocked
// pane ends: a read that shows h by the row's rule (a question step; the last step when its review lines name h's
// texts, agents.ReviewNames, or h is shown) is no line, any other one line naming what the kind's reader read: the
// reason the page offers no form for a question serve holds. No toast, no line to the lead.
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
	if cur == nil || cur.Held != h.Held {
		a.mu.Unlock()
		return
	}
	if cur.restored && !step {
		a.endQuestion(agent, a.opt.Now())
		a.saveQuestions(p)
		a.mu.Unlock()
		if why == "" {
			why = kind + "'s reader reads the dialog's last step"
		}
		a.logf("question %s of %s: serve's state file kept it unseen, and pane %s's screen shows none of its questions: "+
			"dropped (%s)", h.Q.ID, agent, h.Pane, why)
		return
	}
	o := a.obs[cur.Pane]
	blocked := o != nil && o.pane.Status == "blocked"
	cur.restored = false
	cur.shown = cur.shown || step && blocked
	check := blocked && !cur.checked
	cur.checked = cur.checked || blocked
	shown := cur.shown
	a.mu.Unlock()
	if at == len(asked) && !shown && !agents.ReviewNames(seen, asked) {
		why = kind + "'s reader reads the dialog's last step, whose lines name none of its questions, and no read " +
			"showed one of its questions while the pane is blocked"
	}
	if check && why != "" && a.opt.Screen != nil {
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
