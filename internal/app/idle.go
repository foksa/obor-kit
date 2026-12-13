package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/osnotify"
	"strings"
	"time"
)

// Idle: serve says when the pipeline empties, and the lead answers. Two rules (rules.go)
// carry it, keyed by the newest record that ended work the pipeline waited on (idleNow's end: a merge, a drop, a
// finished brief, a verify's end, the last after-merge step, a review request's end): once nothing has been in flight
// for idleSettle, the lead's line ("[obor] idle: nothing in flight (last: T-xx merged <sha7>) — dispatch next, or obor
// idle \"<why nothing>\""); idlePingAfter after that line, the ping (the line again) and the owner's
// notification. Each goes once per key, neither once the lead acknowledged the key: obor idle "<why>" records fact
// idle.ack{key, why}. Work in the settle window (a verify the merge loop requests seconds after the last merge, a review
// request made just then) restarts it; a new end is a new key, with its own line (a long verify's or
// brief's end after the merge is one, so an acknowledgement of the merge before it does not cover it).
//
// The owner-wait: obor idle --owner "<why>" records idle.ack{owner} (it acknowledges the key in force, idle or not)
// and the owner gets one notification once the wait has lasted the settings' wait_delay (ownerNoteRule). While it is in force a new key gets the idle.owner rule's line, which
// needs no acknowledgement ("…; waiting on owner: <why> — dispatch what does not need them"), and neither the idle
// line nor the ping. It ends at the owner's typed prompt (the lead's prompt hook: idle.ack{typed}, which acknowledges
// the key in force), a plain obor idle "<why>", or ownerWaitMax after it began. The lead's own dispatch, brief or
// review request keeps it in force. A wait begun while idle holds that key: no line goes for it, and its fold drops an
// earlier acknowledgement of that key (an acknowledgement during the wait ends it and stays). The wait is its own
// lifetime, keyed by its record's seq: once it expires its reminder (the ping with the wait's age, and the owner told
// the project is idle) goes once for that wait, whatever acknowledgement, line or ping its key had before it (idlePing),
// and the key is open again to every reader (obor idle, status, the idle rules) until a new acknowledgement. A key a
// wait does not hold, still open when the wait ends, gets the idle line and the ping as any other.

// idlePingAfter is how long after its line an unacknowledged idle state waits before the ping.
const idlePingAfter = 30 * time.Minute

// idleSettle is how long the pipeline must stay empty before the idle line goes out.
const idleSettle = time.Minute

// ownerWaitMax is how long an owner-wait stays in force when nothing else ends it.
const ownerWaitMax = 12 * time.Hour

// The idle rules' names: their lines' Of kinds.
const (
	ruleIdle      = "idle"
	ruleIdleOwner = "idle.owner"
	ruleIdlePing  = "idle.ping"
)

// idleAck is fact idle.ack's data (obor idle "<why>"): the end record's seq whose emptying it answers (0: none, the
// pipeline was busy), the why, who said it, and the call with its reply. Owner: obor idle --owner, an owner-wait
// begins and Why is what the lead waits on. Typed: the lead's prompt hook reported the owner's typed prompt, which
// ended the owner-wait in force (Why says so).
type idleAck struct {
	Key   int64  `json:"key,omitempty"`
	Why   string `json:"why,omitempty"`
	By    string `json:"by,omitempty"`
	Owner bool   `json:"owner,omitempty"`
	Typed bool   `json:"typed,omitempty"`
	Call  string `json:"call,omitempty"`
	Reply string `json:"reply,omitempty"`
}

// ownerWait is an owner-wait as folded: its idle.ack's seq (0: none) and time, the idle key it began on (0: the
// pipeline was busy), what the lead waits on and who said it.
type ownerWait struct {
	seq int64
	at  time.Time
	key int64
	why string
	by  string
}

// idleEnd is one record that ended work the pipeline waited on: its seq (the idle key) and its time (the age's
// start).
type idleEnd struct {
	seq int64
	at  time.Time
}

// idle is idleNow's answer: the last merge or drop as the line names it ("T-xx merged <sha7>", "T-xx dropped: <why>",
// "no merge yet" before the first one), the newest end record's seq (the idle key) and time, and whether nothing is in
// flight — the pipeline is empty, no needs-you is in force, no review request is pending, no verify waits for its brief
// and no role agent holds one. why is the first condition that said no, as the
// refusal names it ("T-12 open (L-02)", "RV-4 verify pending"; "" while idle). A project that never merged or dropped is
// idle too: its end is 0 (no record ended work yet), so nothing keys it and no line goes out for it.
type idle struct {
	last string
	end  int64
	at   time.Time
	ok   bool
	why  string
}

// foldIdle folds r: the acknowledgement of an idle state, which begins an owner-wait (Owner) or ends the one in
// force (any other). A wait begun on a key supersedes an earlier acknowledgement of it, so the readers (idleOpen,
// idleText, status) see the key open again once the wait expires, as its reminder does.
func (p *proj) foldIdle(r event.Record) {
	if r.Task != event.IdleTask || r.Kind != event.KindFact || r.Step != event.StepIdleAck {
		return
	}
	var d idleAck
	_ = json.Unmarshal(r.Data, &d)
	if d.Call != "" {
		method := wire.MethodIdle
		if d.Typed {
			method = wire.MethodOwnerTyped
		}
		p.folded.calls[verdictStep(method, d.Call)] = d.Reply
	}
	p.folded.ownerWait = ownerWait{}
	if d.Owner {
		p.folded.ownerWait = ownerWait{seq: r.Seq, at: event.RecordTime(r), key: d.Key, why: d.Why, by: d.By}
		if d.Key != 0 && p.folded.idleAck.Key == d.Key {
			// the wait holds the key from here: an acknowledgement before it no longer answers it, so once the wait
			// expires its key is open to every reader, as its reminder says (an ack during the wait ends it, below)
			p.folded.idleAck = idleAck{}
		}
	} else if d.Key != 0 {
		p.folded.idleAck = d
	}
}

// ownerWaitAt is the owner-wait in force at now (under mu): the last one begun, not ended by a later record, and
// begun less than ownerWaitMax before now.
func (p *proj) ownerWaitAt(now time.Time) (ownerWait, bool) {
	w := p.folded.ownerWait
	return w, w.seq != 0 && now.Sub(w.at) < ownerWaitMax
}

// holds: w began on key and still names it (key 0: the pipeline was busy when it began).
func (w ownerWait) holds(key int64) bool { return w.seq != 0 && w.key != 0 && w.key == key }

// idleNow is the pipeline's state now (under mu): idle with the last merge or drop's line, the newest end record's seq
// (the idle key) and time when nothing is in flight, no needs-you is in force, no review request or verify is pending
// and no role agent holds a brief. A task merged but still on its after-merge steps is in flight; a rejected
// one is no cause of idle (its needs-you ends it). The end is the newest of the records that ended what it waited on:
// a merge, a drop, the last after-merge step, a role agent's finished or stopped brief, a
// review request's end (every end: a failed --after end, a --rm or a firing). A project that never merged or dropped
// is idle as well, its last "no merge yet" and its end 0: the lead's rule and obor idle agree before the first end.
// Not idle: why names the first condition that said no.
func (p *proj) idleNow(cfg *config.Config) idle {
	var last string
	var merge idleEnd // the newest merge or drop: what the line names
	for _, task := range p.loopTasks() {
		mt := p.folded.loop[task]
		switch mt.state {
		case stMerged:
			if mt.after < len(afterSteps) && !mt.needs.held() {
				return idle{why: task + " after-merge steps pending"}
			}
			if e := (idleEnd{mt.mergedSeq, mt.endedAt}); e.seq > merge.seq {
				merge, last = e, idleMerged(mt)
			}
		case stDropped:
			if e := (idleEnd{mt.droppedSeq, mt.endedAt}); e.seq > merge.seq {
				merge, last = e, task+" dropped: "+oneLine(mt.dropped)
			}
		case stRejected:
			// ended without a merge: the owner's (its needs-you or its drop), never an idle cause
			return idle{why: task + " rejected"}
		default:
			return idle{why: openTaskText(mt)}
		}
	}
	// A review request is work until it ends (skills/lead/commands.md: a review request ends idle), and a pass
	// starting one is in flight from its claim to the reviewer's brief (its fire fact ends the request first).
	if why := p.reviewIdleText(); why != "" {
		return idle{why: why}
	}
	// A verify owed (the pass's verify read, verifyRead) is in flight until its brief: its tasks are not verified yet.
	if p.verifyDue {
		if id := p.folded.rv.Last().ID; id != "" {
			return idle{why: id + " verify pending"}
		}
		return idle{why: "verify pending"}
	}
	if last == "" {
		last = "no merge yet" // a fresh project is idle too: nothing merged or dropped, and nothing else is open
	}
	// A rule's needs-you (rules.go) is serve's failure, not work: it would end the idle state its rule acts on.
	for _, r := range p.needsYou() {
		if r.Task == event.RuleTask {
			continue
		}
		why := r.Task + " needs you"
		if lane := r.Fact().Lane; lane != "" {
			why += " (" + lane + ")"
		}
		return idle{why: why}
	}
	for _, agent := range p.briefAgentsNow(cfg) { // an open brief to a role agent is work in flight
		if p.out.Brief(agent) != nil {
			return idle{why: agent + " holds a brief"}
		}
	}
	end, _ := p.idleEnd(cfg)
	return idle{last: last, end: end.seq, at: end.at, ok: true}
}

// openTaskText is mt, a task in flight (not merged, dropped or rejected), as the idle refusal names it: its id with
// its lane.
func openTaskText(mt *mtask) string {
	if mt.lane == "" {
		return mt.task + " open"
	}
	return mt.task + " open (" + mt.lane + ")"
}

// reviewIdleText is the review request in flight as the idle refusal names it ("" when none): the review it starts, or
// the one a pass is starting now (under mu).
func (p *proj) reviewIdleText() string {
	if p.folded.review == nil && p.rv.what == "" {
		return ""
	}
	id := p.folded.rv.Next().ID
	if p.folded.review == nil { // the request fired: the review it started is open now
		if open := p.folded.rv.Last().Open(); open != "" {
			id = open
		}
	}
	return id + " review request pending"
}

// idleEnd is the newest record that ended what the pipeline waited on (under mu): idleNow's key once nothing is in
// flight, whether or not it is now; and the task whose record it is ("": a review request's or a brief's end, or
// none). The prune keeps that task whole: its pruned replay would move the key back to its merged fact.
func (p *proj) idleEnd(cfg *config.Config) (idleEnd, string) {
	var end idleEnd
	by := ""
	newer := func(e idleEnd, task string) {
		if e.seq > end.seq {
			end, by = e, task
		}
	}
	for task, mt := range p.folded.loop {
		switch mt.state {
		case stMerged:
			newer(idleEnd{mt.mergedSeq, mt.endedAt}, task)
			newer(idleEnd{mt.afterSeq, mt.afterAt}, task)
		case stDropped:
			newer(idleEnd{mt.droppedSeq, mt.endedAt}, task)
		}
	}
	newer(p.folded.reviewIdleEnd, "")
	for _, agent := range p.briefAgentsNow(cfg) {
		newer(p.folded.briefEnds[agent], "")
	}
	return end, by
}

// briefAgents is cfg's role agents a brief counts for, in Roles order: RoleAgents but the lead and the integrator,
// which serve hands jobs (a lane's worker takes dispatches, not briefs).
func briefAgents(cfg *config.Config) []string {
	var out []string
	for _, rc := range cfg.RoleAgents() {
		if rc.Agent != "" && rc.Role.Name != "lead" && rc.Role.Name != "integrator" {
			out = append(out, rc.Agent)
		}
	}
	return out
}

// briefAgentsNow is the role agents a brief counts for by cfg, kept in p.briefAgents: a role renamed, added or removed
// while serve runs counts at the next call that has the config; a nil cfg (a config that does not load) keeps the last
// good set (under mu).
func (p *proj) briefAgentsNow(cfg *config.Config) []string {
	if cfg != nil {
		p.briefAgents = briefAgents(cfg)
	}
	return p.briefAgents
}

// idleOpen is the idle state the lead has not acknowledged (under mu): idleNow's answer, ok when nothing is in flight,
// the project has a lead and no acknowledgement names its key. A state with no end yet (key 0, a project that never
// merged) counts as acknowledged: no line goes out before the first end.
func (p *proj) idleOpen(cfg *config.Config) (idle, bool) {
	n := p.idleNow(cfg)
	return n, n.ok && p.out.Lead() != "" && p.folded.idleAck.Key != n.end
}

// idleRule is the idle line's rule: the line once per key while the state is open, no owner-wait is in force and the
// wait does not hold that key (obor idle --owner covered it).
func idleRule(_ context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	n, ok := p.idleOpen(cfgOf(fx))
	w, waiting := p.ownerWaitAt(now)
	a.mu.Unlock()
	return n.end, action{line: idleLine(n.last)}, ok && !waiting && !w.holds(n.end)
}

// idleOwnerRule is the owner-wait's rule: once per key while the state is open and an owner-wait is in force, the line
// that needs no acknowledgement. A wait begun while idle skips its own key: obor idle --owner already covered it.
func idleOwnerRule(_ context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	n, ok := p.idleOpen(cfgOf(fx))
	w, waiting := p.ownerWaitAt(now)
	a.mu.Unlock()
	return n.end, action{line: idleOwnerLine(n.last, w.why)}, ok && waiting && !w.holds(n.end)
}

// idlePingRule is the ping's rule (idlePing decides it): the owner's notification and the idle line again, with its
// age. The note goes only when the lead agent is identified and the ping fell due at or after serve's start
// (notifyDue, toast.go); otherwise the line alone goes, and its Of records the key done. A terminal that is not
// connected leaves the lead state unknown: the ping waits for a connected pass.
func idlePingRule(_ context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	n := p.idleNow(cfgOf(fx))
	lead := p.out.Lead()
	ok := n.ok && lead != ""
	leadRunning, leadUnknown := false, false
	if lead != "" {
		where := a.whereIs(p, lead)
		leadRunning = where.State == Identified
		leadUnknown = where.State == Unavailable && where.Why == notConnected
	}
	acked := p.folded.idleAck.Key == n.end
	w, waiting := p.ownerWaitAt(now)
	lined, did := p.folded.did[event.Of{Kind: ruleIdle, Seq: n.end}]
	a.mu.Unlock()
	if !did {
		lined = time.Time{}
	}
	key, since, dueAt, due := idlePing(ok, n.end, acked, lined, w, waiting, now)
	if !due || leadUnknown {
		return 0, action{}, false
	}
	keyText := fmt.Sprintf("%s/idle/%d", p.name, key)
	if w.holds(n.end) { // the owner-wait's reminder: its own key, apart from the idle key's ping
		keyText = fmt.Sprintf("%s/idle-owner-wait/%d", p.name, w.seq)
	}
	note := osnotify.Note{
		Key:    keyText,
		Group:  p.name,
		Kind:   osnotify.KindIdle,
		Title:  "obor: " + p.name + " is idle",
		Body:   strings.TrimPrefix(idleLine(n.last), "[obor] "),
		Target: osnotify.Target{Kind: osnotify.TargetProject, Project: p.name},
	}
	act := action{line: idleLine(n.last) + " (again, " + describe.Age(now.Sub(since)) + ")"}
	if leadRunning && notifyDue(dueAt, a.since) {
		act.call = func(ctx context.Context) error { return a.notify(ctx, p, note) }
	}
	return key, act, true
}

// idlePing decides the ping at now: the seq its line is keyed by (the rule's did key, so each goes once), when its
// age counts from and when it fell due. idle: nothing in flight and the project has a lead; end: the idle key (0: no
// end yet); acked: an acknowledgement names it; lined: when its idle line went (zero: none); w: the last owner-wait
// (seq 0: none, or one an acknowledgement ended), waiting: in force (begun less than ownerWaitMax ago).
//
//	| at now                                                   | ping                                          |
//	|----------------------------------------------------------|-----------------------------------------------|
//	| busy, no lead, or no end yet                             | none                                          |
//	| an owner-wait in force                                   | none                                          |
//	| an expired wait that began idle on this key (holds it)   | the wait's reminder: keyed by the wait's seq, |
//	|                                                          | aged from the wait, once per wait             |
//	| otherwise (no wait, or one begun busy or on another key):|                                               |
//	|   the key acknowledged                                   | none                                          |
//	|   its idle line idlePingAfter ago                        | the ping: keyed by the idle key, aged from    |
//	|                                                          | the line, once per key                        |
//	|   its line younger, or none                              | none                                          |
//
// The wait is its own lifetime: what its key had before it (an acknowledgement, a line, a ping) does not count against
// its reminder, and a second wait on the same key reminds again. An acknowledgement after it began (plain or typed)
// ends it, and the fold drops the wait; one from before it the fold dropped when the wait began on its key, so acked is
// never true beside a wait that holds the key. The ping's key and
// the reminder's never meet: a wait's seq is an idle.ack fact's, never an end record's.
func idlePing(idle bool, end int64, acked bool, lined time.Time, w ownerWait, waiting bool,
	now time.Time) (key int64, since, dueAt time.Time, due bool) {
	switch {
	case !idle || end == 0 || waiting:
		return 0, time.Time{}, time.Time{}, false
	case w.holds(end):
		return w.seq, w.at, w.at.Add(ownerWaitMax), true
	case acked || lined.IsZero() || now.Sub(lined) < idlePingAfter:
		return 0, time.Time{}, time.Time{}, false
	}
	return end, lined, lined.Add(idlePingAfter), true
}

// idleLine is the lead's line for the idle state that followed last.
func idleLine(last string) string {
	return `[obor] idle: nothing in flight (last: ` + last + `) — dispatch next, or obor idle "<why nothing>"`
}

// idleOwnerLine is the lead's line for the idle state that followed last while it waits on the owner for why.
func idleOwnerLine(last, why string) string {
	return `[obor] idle: nothing in flight (last: ` + last + `); waiting on owner: ` + why +
		` — dispatch what does not need them`
}

// idleMerged is mt's end as the idle line names it: "T-xx merged <sha7>", or a merge outside the app.
func idleMerged(mt *mtask) string {
	if mt.head == "" {
		return mt.task + " merged (outside obor serve)"
	}
	return mt.task + " merged " + mt.head[:min(7, len(mt.head))]
}

// oneLine is s with its lines joined by spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// idleCall answers the socket's idle request (the lead or the owner): with a text, it acknowledges the idle state in
// force (fact idle.ack{key, why}); a call id is required and a repeated one gets the stored reply. With no text it
// answers the state: IDLE …, or NOT IDLE: <why>, the first condition that keeps it busy. Nothing idle: the refusal,
// nothing recorded, unless an owner-wait is in force, which the acknowledgement ends (idle.ack with no key). Owner
// (obor idle --owner "<why>"): an owner-wait begins, idle or not (idle.ack{owner}, its key the state's when idle); the
// reply sends no note (ownerNoteRule's, delayed). A wait begun or ended kicks the merge loop, whose rule pass decides
// its note.
func (a *App) idleCall(c wire.IdleReq) (string, error) {
	if c.CallID == "" {
		return "", errors.New("idle: a call id is required")
	}
	p, reply, stored := a.callProj(wire.MethodIdle, c.Envelope)
	refused := leadOrOwner(wire.MethodIdle, "answers it", c.Envelope)
	switch {
	case p == nil:
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodIdle, c.Root)
	case stored:
		return reply, nil
	case !a.merges(p):
		return "", mergeOff(p)
	case refused != nil:
		return "", refused
	}
	why := oneLine(c.Why)
	cfg, _ := p.cfgNow() // the call's one read of the config; one that does not load keeps the role agents last known
	now := a.opt.Now()
	a.mu.Lock()
	n := p.idleNow(cfg)
	shown := p.idleText(n, now)
	w, waiting := p.ownerWaitAt(now)
	a.mu.Unlock()
	by := c.Agent
	if by == "" {
		by = "owner"
	}
	key := n.end
	if !n.ok {
		key = 0 // busy: no state to acknowledge
	}
	d := idleAck{Key: key, Why: why, By: by, Call: c.CallID, Reply: "ACKED idle: " + why}
	switch {
	case c.Owner && why == "":
		return "", errors.New("idle --owner: what the lead waits on is required")
	case c.Owner:
		d.Owner, d.Reply = true, "WAITING ON OWNER: "+why
	case why == "":
		return shown, nil
	case !n.ok && !waiting:
		return "NOT IDLE: " + n.why, nil
	case !n.ok:
		d.Reply = "NOT IDLE: " + n.why + "; the wait on owner (" + w.why + ") ended"
	}
	if !a.record(p, event.Record{Task: event.IdleTask, Step: event.StepIdleAck, Kind: event.KindFact}, d) {
		return "", fmt.Errorf("idle: the event log of %s refused it", p.name)
	}
	if d.Owner || waiting {
		a.wake() // a wait began or ended: the owner-wait note's rule decides on it (ownerNoteRule)
	}
	return d.Reply, nil
}

// ruleOwnerNote is the owner-wait's delayed note: its key in the rule pass.
const ruleOwnerNote = "owner.note"

// ownerNoteRule is the owner's note of an owner-wait (obor idle --owner "<why>"), delayed: it goes once the wait in
// force (ownerWaitAt) has lasted the settings' wait_delay, keyed by the wait's seq. What ends the wait before that
// cancels it: the owner's typed prompt, obor prompt to the lead, a plain acknowledgement, a new wait (its own delay
// and note) or its expiry. Its memory is notes.ownerNoted, the wait whose note was consumed (shown, suppressed or
// failed), replaced by the next: no fact and no line of its own. A replayed wait whose due time fell before serve's
// start is consumed unshown (waitDue); one not due yet notes its due time for the wake timer. Its delivery is bounded
// by noteWait.
func ownerNoteRule(_ context.Context, a *App, p *proj, _ *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	w, waiting := p.ownerWaitAt(now)
	done := a.notes.ownerNoted == w.seq
	replayed := w.seq <= p.replaySeq
	a.mu.Unlock()
	if !waiting || done {
		return 0, action{}, false
	}
	due, st := waitDue(w.at, a.waitDelay(), replayed, a.since, now)
	switch st {
	case noteStale:
		a.ownerNotedSet(w.seq)
		return 0, action{}, false
	case noteWaits:
		a.noteDue(due)
		return 0, action{}, false
	}
	note := osnotify.Note{
		Key:    fmt.Sprintf("%s/owner-wait/%d", p.name, w.seq),
		Group:  p.name,
		Kind:   osnotify.KindLeadAsks,
		Title:  "obor: " + p.name + " waits on you",
		Body:   w.why,
		Target: osnotify.Target{Kind: osnotify.TargetProject, Project: p.name},
	}
	return w.seq, action{after: func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, noteWait)
		defer cancel()
		a.toast(ctx, p, note)
		a.ownerNotedSet(w.seq)
	}}, true
}

// ownerNotedSet consumes the delayed note of the owner-wait seq.
func (a *App) ownerNotedSet(seq int64) {
	a.mu.Lock()
	a.notes.ownerNoted = seq
	a.mu.Unlock()
}

// ownerTypedCall answers the lead's prompt hook (wire.OwnerTypedReq): the owner typed the lead's prompt. An owner-wait
// in force ends (fact idle.ack{typed}, which acknowledges the idle state in force, if any): ENDED wait on owner:
// <why>. None in force: NO WAIT, nothing recorded. Only the project's lead is heard; a call id is required and a
// repeated one gets the stored reply.
func (a *App) ownerTypedCall(c wire.OwnerTypedReq) (string, error) {
	if c.CallID == "" {
		return "", errors.New(wire.MethodOwnerTyped + ": a call id is required")
	}
	p, reply, stored := a.callProj(wire.MethodOwnerTyped, c.Envelope)
	switch {
	case p == nil:
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodOwnerTyped, c.Root)
	case stored:
		return reply, nil
	case !a.merges(p):
		return "", mergeOff(p)
	}
	a.mu.Lock()
	lead := p.out.Lead()
	a.mu.Unlock()
	if c.Role != "lead" || c.Agent == "" || c.Agent != lead {
		return "", fmt.Errorf("%s: the lead's prompt hook reports the owner's prompt, not %s (role %s)",
			wire.MethodOwnerTyped, Dash(c.Agent), Dash(c.Role))
	}
	cfg, _ := p.cfgNow()
	why, ended, err := a.endOwnerWait(p, cfg, c.CallID)
	switch {
	case err != nil:
		return "", fmt.Errorf("%s: %v", wire.MethodOwnerTyped, err)
	case !ended:
		return "NO WAIT", nil
	}
	return wire.OwnerTypedEnded + why, nil
}

// endOwnerWait ends the owner-wait in force in p, the owner's prompt to the lead being in: fact idle.ack{typed}, which
// acknowledges the idle state in force under cfg, if any. Its why, false when none is in force (nothing recorded). call is the
// owner_typed call it answers, stored with its reply ("": the owner's prompt serve typed itself, ownerPromptCall).
func (a *App) endOwnerWait(p *proj, cfg *config.Config, call string) (string, bool, error) {
	now := a.opt.Now()
	a.mu.Lock()
	n := p.idleNow(cfg)
	w, waiting := p.ownerWaitAt(now)
	a.mu.Unlock()
	if !waiting {
		return "", false, nil
	}
	d := idleAck{Why: "the owner's prompt ended the wait on owner: " + w.why, By: "owner", Typed: true,
		Call: call, Reply: wire.OwnerTypedEnded + w.why}
	if n.ok {
		d.Key = n.end
	}
	if !a.record(p, event.Record{Task: event.IdleTask, Step: event.StepIdleAck, Kind: event.KindFact}, d) {
		return "", false, fmt.Errorf("the event log of %s refused it", p.name)
	}
	a.wake() // the wait ended: its pending note is cancelled at the next pass
	return w.why, true, nil
}

// idleText is the idle state n as obor idle shows it at now (under mu): NOT IDLE and why, the owner-wait in force,
// the acknowledgement's why, the state and when it began, or before the first end the state with what it followed.
func (p *proj) idleText(n idle, now time.Time) string {
	w, waiting := p.ownerWaitAt(now)
	switch {
	case !n.ok && waiting:
		return "NOT IDLE: " + n.why + "; waiting on owner: " + w.why
	case !n.ok:
		return "NOT IDLE: " + n.why
	case waiting:
		return "IDLE: " + ownerWaitText(w)
	case n.end == 0: // no record ended work yet: no key to acknowledge, no age
		return "IDLE (last: " + n.last + ")"
	case p.folded.idleAck.Key == n.end:
		return "IDLE: " + p.folded.idleAck.Why
	}
	return "IDLE, not acknowledged since " + n.at.Local().Format("Jan 2 15:04") + " (last: " + n.last + ")"
}

// ownerWaitText is the owner-wait w as obor idle and obor status show it: what the lead waits on and since when.
func ownerWaitText(w ownerWait) string {
	return "waiting on owner: " + w.why + " (since " + w.at.Local().Format("Jan 2 15:04") + ")"
}
