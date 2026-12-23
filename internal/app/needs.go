// needs.go: the needs-you lines: the wait that raises one, and the rule that lines the lead about each in force.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/outbox"
	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/roles"
)

// msgWait is how long a line may wait for its delivery before it needs the owner.
const msgWait = 24 * time.Hour

// A needs-you line to the lead is posted again while the needs-you stays in force and unanswered: 30 min after
// the first line's delivery, then once more 2 h after the repeat's, and no more while it stays in force (obor status
// lists it). No repeat while a line of that needs-you waits undelivered. Constants, not config; the deadline is
// folded from the delivery's record.
const (
	needsAgain       = 30 * time.Minute
	needsAgainRepeat = 2 * time.Hour
	needsLines       = 3 // the first line, the repeat and the last
)

// msgNeedsYou keeps p's needs-you for lines waiting longer than msgWait: one for the oldest such line (a newer oldest
// replaces it), ended (resumed) once none waits.
func (a *App) msgNeedsYou(p *proj, now time.Time) {
	a.mu.Lock()
	reason := ""
	for _, q := range p.out.Queued() {
		if fails := q.StartFails(); q.Msg().Fresh && len(fails) >= freshStartTries { // serve starts it no more
			reason = fmt.Sprintf("fresh brief to %s from %s not started: %d starts failed (%s); serve starts nothing more "+
				"for it (release it with a new brief: obor brief %s --fresh \"<text>\")", q.Msg().To, q.Msg().From, len(fails),
				strings.Join(fails, "; "), q.Msg().To)
			break
		}
		if q.Msg().Fresh && q.Refused() != "" { // a fresh brief's stop or start failed: at once, naming the agent
			reason = fmt.Sprintf("fresh brief to %s from %s not started: %s (the next delivery tries again; obor brief %s "+
				"--fresh briefs it anew)", q.Msg().To, q.Msg().From, q.Refused(), q.Msg().To)
			break
		}
		if now.Sub(q.At()) >= msgWait {
			reason = fmt.Sprintf("line to %s from %s waiting over %s for its delivery: %s", q.Msg().To, q.Msg().From,
				describe.Age(msgWait), q.Msg().Line)
			if why := q.Why(); why != "" { // why the last pass held it (two panes claiming its agent among
				// them), or its last refusal
				reason += " (undelivered: " + why + ")"
			}
			break
		}
	}
	a.mu.Unlock()
	a.settleNeeds(p, event.MsgTask, reason)
}

// ruleNeeds is the needs-you line's rule in the rule pass (rules.go).
const ruleNeeds = outbox.RuleNeeds

// needsSpan: a needs-you line's did key is its needs-you's seq times needsSpan plus the line's number (0 the first,
// then repeat n), decimal so a log reads both (needs-you 412, repeat 3: 412000003).
const needsSpan = 1_000_000

// needsKey is the did key of line n of needs-you fact seq.
func needsKey(seq int64, n int) int64 { return seq*needsSpan + int64(n) }

// needsLined is how many lines of needs-you fact seq are recorded (under mu).
func (p *proj) needsLined(seq int64) int {
	n := 0
	for {
		if _, did := p.folded.did[event.Of{Kind: ruleNeeds, Seq: needsKey(seq, n)}]; !did {
			return n
		}
		n++
	}
}

// needsRule lines p's lead about each needs-you fact in force, naming the commands that answer it (the lead is
// the one who acts), and toasts the owner as the first line's best-effort after (a repeat does not toast again; a
// needs-you at a dialog has its delayed note instead, needsNoteRule),
// and lines it again while it stays in force: 30 min after the first line's delivery, then 2 h after the repeat's
// (the delivery's result, folded; never while its last line waits undelivered), the repeats ending in
// " (again, <its age>)"; then no more while it stays in force. The needs-you of the project's
// own lines gets none (a lead line waiting would only queue another one), nor a closed task's watchdog fact (one
// older than its end's clear). Key: needsKey(the needs-you's seq, the line's number); the oldest needs-you due
// goes first, the next one in the next pass (the line's record wakes it).
func needsRule(_ context.Context, a *App, p *proj, _ *Loop, now time.Time) (int64, action, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p.out.Lead() == "" {
		return 0, action{}, false
	}
	fs := p.needsYou()
	sort.Slice(fs, func(i, j int) bool { return fs[i].Seq < fs[j].Seq })
	for _, r := range fs {
		if r.Task == event.MsgTask || p.closed(r.Task) && !r.Fact().Merge {
			continue
		}
		n := p.needsLined(r.Seq)
		if n >= needsLines {
			continue
		}
		if n > 0 {
			last := event.Of{Kind: ruleNeeds, Seq: needsKey(r.Seq, n-1)}
			if p.out.Waits(last) {
				continue
			}
			base, ok := p.out.Delivered(last)
			if !ok { // no delivery recorded: the needs-you fact's time
				base = event.RecordTime(r)
			}
			wait := needsAgain
			if n > 1 {
				wait = needsAgainRepeat
			}
			if now.Sub(base) < wait {
				continue
			}
		}
		act := action{line: p.needsLine(r, n, now)}
		// the owner's toast rides the key's first line (a repeat does not toast again), but for a needs-you at a
		// dialog, whose note is delayed (needsNoteRule)
		if n == 0 && !atDialogNeeds(r) && !p.workerAlarmStale(r, a.since) {
			note := needsNote(p, r)
			act.after = func(ctx context.Context) { a.needsToast(ctx, p, r.Seq, note) }
		}
		return needsKey(r.Seq, n), act, true
	}
	return 0, action{}, false
}

// ruleNeedsNote is the delayed owner note of a needs-you at a dialog: its key in the rule pass (rules.go).
const ruleNeedsNote = "needs.note"

// atDialogNeeds: r is a needs-you at a dialog, the watchdog's reason blocked, a trust task's or a worker's unreported
// stop (its question in chat): its owner note is delayed (needsNoteRule), not its first line's after.
func atDialogNeeds(r event.Record) bool {
	return r.Task == event.TrustTask || r.Fact().Reason == "blocked" || isUnreported(r)
}

// factWait: r's dialog wait is its fact's (a trust task's, a worker's unreported stop), never a pane observation's.
func factWait(r event.Record) bool {
	return r.Task == event.TrustTask || isUnreported(r)
}

// needsWait is the owner-note state of one needs-you fact (notes.needsNotes): when the wait of its delayed dialog
// note counts from began, the last pane observation tracked for the fact (seen.since, UnixNano, and whether it was
// blocked; 0 and false for a trust needs-you, whose wait is its fact), the dialog's occurrence the wait is (0 the
// first, needsOccurrence), whether that occurrence's note was consumed (its outcome recorded, needs.noted), and the
// key of the needs-you note shown for the fact ("" none).
type needsWait struct {
	began   time.Time
	obs     int64
	blocked bool
	occ     int
	done    bool
	shown   string
}

// dialogWait is one needs-you fact at a dialog in force with its wait now (dialogWaits): w is its tracked wait
// (notes.needsNotes) stepped by its pane's observation now (needsOccurrence), or a new one counted from the fact's time;
// observed is a watchdog fact's pane in the last observation of a connected terminal (none is no evidence: w is the
// tracked wait as it stands), blocked that observation's status blocked. A trust fact's wait is its fact's: its
// dialog is its pane's screen, which its readers read outside mu. An unreported stop's wait is its fact's too: its
// question is in its chat, which no observation shows (factWait).
type dialogWait struct {
	r        event.Record
	w        needsWait
	observed bool
	blocked  bool
}

// dialogWaits is p's needs-you facts at a dialog in force (atDialogNeeds), the oldest first, each with its wait now
// (under mu): the read of their waits the delayed note (needsNoteRule) and the quiet summary (quietItems) take. It
// writes nothing.
func (a *App) dialogWaits(p *proj) []dialogWait {
	fs := p.needsYou()
	sort.Slice(fs, func(i, j int) bool { return fs[i].Seq < fs[j].Seq })
	var out []dialogWait
	for _, r := range fs {
		if !atDialogNeeds(r) {
			continue
		}
		fact := event.RecordTime(r)
		w, seen := a.notes.needsNotes[r.Seq]
		if !seen || w.began.IsZero() { // none, or what the load read: its wait is still the fact's
			w.began = fact
			seen = false
		}
		d := dialogWait{r: r, w: w}
		if !factWait(r) {
			if o := a.obs[r.Fact().Pane]; a.connected && o != nil {
				d.observed, d.blocked = true, o.pane.Status == "blocked"
				d.w = needsOccurrence(w, seen, fact, o.since, d.blocked)
			}
		}
		out = append(out, d)
	}
	return out
}

// needsNoteRule is the owner's note of a needs-you at a dialog (atDialogNeeds), delayed: it goes once the wait has
// lasted the settings' wait_delay and still holds, not with the first line. Condition, per such fact in force (the
// oldest first): its first line is recorded (the needs rule's key), and its pane is observed at the dialog now: the
// watchdog's fact its pane blocked in the last observation of a connected terminal (a fact can outlive its dialog: a
// pane that went ready keeps it in force until it works), a trust fact its pane's screen at the trust dialog, read once
// it is due (after the trust rule, which ends an answered one; a screen that cannot be read defers it); a worker's
// unreported stop is at its question while the fact is in force (no observation needed). The wait counts
// from the fact's time, and from the observation's since when the pane left the dialog and came back (a new wait with
// its own delay). The pane observation is tracked while the fact is in force, also while the pane is not blocked and
// before the first line is recorded: a blocked observation after a tracked non-blocked one is a live occurrence
// counted from its since (the fact's next occurrence); a blocked occurrence first seen blocked counts from the
// fact's time. Each occurrence's note is consumed once, whether it shows, is suppressed or fails: its outcome is
// recorded, fact needs.noted{needs: the fact's seq, occurrence, outcome} (no line), and the load reads it back
// (rememberNeedsNotes): an occurrence with an outcome is not noted again, one without is pending and judged by this
// rule after a restart as before it. Its live memory is notes.needsNotes, pruned once the fact is no longer in force
// (withdrawEndedNeeds); a key kept in it is withdrawn by the prune, and a watchdog fact's once its pane is observed out of the dialog
// (notifyState.needsNotes says when a key is remembered). A lane agent's wait (floored) is due at dialogFloor
// instead. A due wait whose agent's pane the owner looks at is held (lookHold): no
// note while they look, every agent alike, asked again at the next pass, and the note goes at the first pass they do
// not. A wait not due yet notes its due time for the wake timer; one due beside this pass's note wakes the loop at
// once. Key: the fact's seq.
func needsNoteRule(ctx context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	a.withdrawEndedNeeds(p)
	a.mu.Lock()
	if a.notes.needsNotes == nil {
		a.notes.needsNotes = map[int64]needsWait{}
	}
	var cands []dialogWait
	var withdrawn []string
	for _, d := range a.dialogWaits(p) {
		_, lined := p.folded.did[event.Of{Kind: ruleNeeds, Seq: needsKey(d.r.Seq, 0)}]
		own := factWait(d.r)
		switch {
		case own && !lined: // tracked from its first line
			continue
		case !own && !d.observed:
			continue // no evidence of its pane
		}
		// A watchdog fact's observation is tracked while the fact is in force, also while its pane is not
		// blocked and before its first line: a later blocked observation is a new occurrence (needsOccurrence).
		// Its pane out of the dialog withdraws the note shown (the fact stays in force until the agent works).
		if !own && !d.blocked && d.w.shown != "" {
			withdrawn = append(withdrawn, d.w.shown)
			d.w.shown = ""
		}
		a.notes.needsNotes[d.r.Seq] = d.w
		if !own && !d.blocked {
			continue // not at its dialog now
		}
		if lined && !d.w.done {
			cands = append(cands, d)
		}
	}
	a.mu.Unlock()
	sort.Strings(withdrawn)
	for _, key := range withdrawn {
		a.withdraw(key)
	}
	if len(cands) == 0 {
		return 0, action{}, false
	}
	delay := a.waitDelay()
	looked := map[string]bool{} // by pane: the owner looks at it, asked at most once this pass
	var cfg *config.Config
	if fx != nil {
		cfg = fx.Cfg
	}
	var pick *dialogWait
	for i, c := range cands {
		due, st := waitDue(c.w.began, delay, false, a.since, now)
		if st == noteWaits && floored(cfg, c.r, delay) {
			due = c.w.began.Add(dialogFloor)
			if !now.Before(due) {
				st = noteGoes
			}
		}
		if st == noteWaits || pick != nil {
			a.noteDue(due)
			continue
		}
		if d := c.r.Fact(); a.lookHold(ctx, fx, d.Agent, d.Pane, looked, now) {
			continue
		}
		if c.r.Task == event.TrustTask && !a.trustObserved(ctx, c.r) {
			continue // unknown: deferred; answered: the trust rule ends the fact
		}
		pick = &cands[i]
	}
	if pick == nil {
		return 0, action{}, false
	}
	seq, occ, note := pick.r.Seq, pick.w.occ, needsNote(p, pick.r)
	return seq, action{after: func(ctx context.Context) {
		outcome := a.needsToast(ctx, p, seq, note)
		a.needsNoted(seq)
		a.record(p, event.Record{Task: event.MsgTask, Step: event.StepNeedsNoted, Kind: event.KindFact},
			event.NeedsNoted{Needs: seq, Occurrence: occ, Outcome: outcome})
	}}, true
}

// withdrawEndedNeeds forgets the owner-note state (notes.needsNotes) of each needs-you no longer in force and withdraws
// the note shown for it. It reads the log's fold alone, so a pass with no terminal runs it too (passOffline).
func (a *App) withdrawEndedNeeds(p *proj) {
	a.mu.Lock()
	live := map[int64]bool{}
	for _, r := range p.needsYou() {
		live[r.Seq] = true
	}
	var ended []string
	for seq, w := range a.notes.needsNotes {
		if live[seq] {
			continue
		}
		if w.shown != "" {
			ended = append(ended, w.shown)
		}
		delete(a.notes.needsNotes, seq)
	}
	a.mu.Unlock()
	sort.Strings(ended)
	for _, key := range ended {
		a.withdraw(key)
	}
}

// dialogFloor is when a worker's or role agent's dialog note is due, counted from its wait's start: a floor, not 0,
// so a dialog that clears by itself shows no note.
const dialogFloor = 5 * time.Second

// lookWait bounds one "is the owner looking?" read (Loop.Looking): a read that takes longer counts as not looking.
const lookWait = 500 * time.Millisecond

// dialogFloored: agent's dialog note uses dialogFloor, not the settings' delay: a worker's (a lane agent's) or a role
// agent's dialog, not the lead's. cfg nil names none.
func dialogFloored(cfg *config.Config, agent string) bool {
	if cfg == nil || agent == "" {
		return false
	}
	info, ok := cfg.AgentLookup(agent, "")
	return ok && (info.Lane != "" || info.Role != "lead" && !roles.LaneBound(info.Role))
}

// dialogDelay is how long agent's dialog wait lasts before its note (and a role agent's lead line): the settings'
// delay, or dialogFloor for a worker's or role agent's dialog when shorter.
func dialogDelay(cfg *config.Config, agent string, delay time.Duration) time.Duration {
	if delay > dialogFloor && dialogFloored(cfg, agent) {
		return dialogFloor
	}
	return delay
}

// floored: needs-you fact r's dialog note is due at dialogFloor, not at the settings' delay: a worker's or role
// agent's dialog (the watchdog's reason blocked with its lane, or a trust dialog), with a delay longer than the floor.
// cfg nil names no agent by config.
func floored(cfg *config.Config, r event.Record, delay time.Duration) bool {
	if delay <= dialogFloor {
		return false
	}
	d := r.Fact()
	if r.Task != event.TrustTask {
		return d.Lane != "" || dialogFloored(cfg, d.Agent)
	}
	return dialogFloored(cfg, d.Agent)
}

// seenFreshFor is how long a seen report from obor web counts as the owner looking at its agent: the page reports
// every ~10 s, so one late report still counts and a missed one does not; past it the owner is not looking until the
// next report.
const seenFreshFor = 15 * time.Second

// seenFresh: obor web reported agent seen within seenFreshFor of now: the owner looks at its terminal view (seen alone
// is enough, from the Mac or the phone, unlocked or not). Under mu.
func (a *App) seenFresh(agent string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.seen[agent]
	return ok && !t.IsZero() && now.Sub(t) <= seenFreshFor
}

// seenExpiry is when agent's fresh seen report stops counting as the owner looking: the report's time plus
// seenFreshFor, still fresh at that instant (seenFresh, which includes the boundary); ok is false when there is no
// fresh report. Under mu.
func (a *App) seenExpiry(agent string, now time.Time) (expiry time.Time, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, found := a.seen[agent]
	if !found || t.IsZero() || now.Sub(t) > seenFreshFor {
		return time.Time{}, false
	}
	return t.Add(seenFreshFor), true
}

// lookHold: a dialog note of agent's pane due now is held back because the owner looks at that pane (looking, asked
// once per pane in seen): no note while they look, and no due time of its own, so the next pass asks again (the
// watchdog tick, or any other pass); a fresh seen report's expiry is noted as a due time (the boundary instant is
// still fresh, seenFresh: a second past it), so a pass re-reads seen and the terminal focus then. Not looking, or a
// read that fails, is no hold: the note goes.
func (a *App) lookHold(ctx context.Context, fx *Loop, agent, pane string, seen map[string]bool, now time.Time) bool {
	if !a.looking(ctx, fx, agent, pane, seen) {
		return false
	}
	if exp, ok := a.seenExpiry(agent, now); ok {
		if !exp.After(now) {
			exp = exp.Add(time.Second)
		}
		a.noteDue(exp)
	}
	return true
}

// looking is whether the owner looks at agent's pane now: agent seen fresh from obor web (seenFresh), or the terminal
// and Mac rule (fx's Looking, outside mu, bounded by lookWait), asked once per pane in seen. An empty agent or pane,
// no Looking and a read past the bound are not looking; seen alone is enough.
func (a *App) looking(ctx context.Context, fx *Loop, agent, pane string, seen map[string]bool) bool {
	if agent == "" || pane == "" {
		return false
	}
	if v, ok := seen[pane]; ok {
		return v
	}
	v := a.seenFresh(agent, a.opt.Now())
	if !v && fx != nil && fx.Looking != nil {
		ctx, cancel := context.WithTimeout(ctx, lookWait)
		defer cancel()
		res := make(chan bool, 1) // read here or dropped once the bound is over
		go func() { res <- fx.Looking(ctx, pane) }()
		select {
		case v = <-res:
			v = v && ctx.Err() == nil // an answer past the bound counts as none
		case <-ctx.Done():
		}
	}
	seen[pane] = v
	return v
}

// needsToast shows one needs-you note n of needs-you fact seq and returns its outcome (event.Noted*), remembering its
// key when it was shown: a note suppressed by settings, not shown or failed is not remembered, so it is never
// withdrawn. The key stays in notes.needsNotes until it is withdrawn: once the fact leaves force (withdrawEndedNeeds),
// or a watchdog fact's pane is observed out of its dialog (notifyState.needsNotes).
func (a *App) needsToast(ctx context.Context, p *proj, seq int64, n osnotify.Note) string {
	outcome, _ := a.notifyOutcome(ctx, p, n)
	if outcome != event.NotedShown {
		return outcome
	}
	a.mu.Lock()
	if a.notes.needsNotes == nil {
		a.notes.needsNotes = map[int64]needsWait{}
	}
	w := a.notes.needsNotes[seq]
	w.shown = n.Key
	a.notes.needsNotes[seq] = w
	a.mu.Unlock()
	return outcome
}

// rememberNeedsNotes seeds notes.needsNotes at load from the log, for each needs-you fact in force: a fact at a
// dialog (atDialogNeeds) takes its recorded note outcomes (folded.noted): the occurrence last noted, consumed, and
// the note's key once one was recorded shown; an ordinary needs-you whose first line is recorded takes its note's key
// (its toast rides that line). The key is needsNote's deterministic key; the prune withdraws it once the fact leaves
// force. Withdrawing an ordinary key never shown is harmless (Options.Withdraw).
func (a *App) rememberNeedsNotes(p *proj) {
	seeds := map[int64]needsWait{}
	for _, r := range p.needsYou() {
		if atDialogNeeds(r) {
			n, ok := p.folded.noted[r.Seq]
			if !ok {
				continue
			}
			w := needsWait{occ: n.occ, done: true}
			if n.shown {
				w.shown = needsNote(p, r).Key
			}
			seeds[r.Seq] = w
			continue
		}
		if _, lined := p.folded.did[event.Of{Kind: ruleNeeds, Seq: needsKey(r.Seq, 0)}]; lined {
			seeds[r.Seq] = needsWait{shown: needsNote(p, r).Key}
		}
	}
	if len(seeds) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.notes.needsNotes == nil {
		a.notes.needsNotes = map[int64]needsWait{}
	}
	for seq, w := range seeds {
		a.notes.needsNotes[seq] = w
	}
}

// notedNeeds is what the log holds of one needs-you fact's dialog notes (folded.noted, foldNeedsNoted): the
// occurrence last noted and whether any of its notes was shown.
type notedNeeds struct {
	occ   int
	shown bool
}

// foldNeedsNoted folds a dialog note's outcome (fact needs.noted) into folded.noted.
func (p *proj) foldNeedsNoted(r event.Record) {
	if r.Task != event.MsgTask || r.Kind != event.KindFact || r.Step != event.StepNeedsNoted {
		return
	}
	var d event.NeedsNoted
	if json.Unmarshal(r.Data, &d) != nil || d.Needs == 0 {
		return
	}
	n := p.folded.noted[d.Needs]
	n.occ, n.shown = d.Occurrence, n.shown || d.Outcome == event.NotedShown
	p.folded.noted[d.Needs] = n
}

// withdraw calls Options.Withdraw for key off the rule pass, fire and forget, bounded by noteWait: the key is
// already forgotten, and the call is one log line naming the key (withdrawn, or its error).
func (a *App) withdraw(key string) {
	if a.opt.Withdraw == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.life, noteWait)
		defer cancel()
		if err := a.opt.Withdraw(ctx, key); err != nil {
			a.logf("withdraw %q: %v", key, err)
			return
		}
		a.logf("notification (%s): withdrawn", key)
	}()
}

// needsNoted consumes the delayed note of needs-you fact seq.
func (a *App) needsNoted(seq int64) {
	a.mu.Lock()
	if w, ok := a.notes.needsNotes[seq]; ok {
		w.done = true
		a.notes.needsNotes[seq] = w
	}
	a.mu.Unlock()
}

// needsNote is the owner's note for needs-you fact r: its target is the task, or the project for a project fact
// (event.ProjectKey); its key is the project, this rule and the fact's subject and seq, so distinct needs-yous stay
// distinct and none meets another rule's key. Its kind is dialog for a needs-you at a dialog (the watchdog's
// reason blocked, a trust task's dialog), needs_you for every other needs-you.
func needsNote(p *proj, r event.Record) osnotify.Note {
	d := r.Fact()
	body := describe.NeedsText(d)
	target := osnotify.Target{Kind: osnotify.TargetTask, Project: p.name, ID: r.Task}
	if event.ProjectKey(r.Task) {
		target = osnotify.Target{Kind: osnotify.TargetProject, Project: p.name}
	} else {
		body = fmt.Sprintf("%s in %s: %s", r.Task, d.Lane, body)
	}
	kind := osnotify.KindNeedsYou
	if atDialogNeeds(r) {
		kind = osnotify.KindDialog
	}
	return osnotify.Note{
		Key:    fmt.Sprintf("%s/needs/%s/%d", p.name, r.Task, r.Seq),
		Group:  p.name,
		Kind:   kind,
		Title:  "obor: " + p.name + " needs you",
		Body:   body,
		Target: target,
	}
}

// needsYou is p's needs-you facts in force, the one source obor status, the needs rule and the view read: the
// watchdogs' and the project's (folded.active, the nightly's among them) and the merge loop's (a held block,
// mtask.needs).
func (p *proj) needsYou() []event.Record {
	var out []event.Record
	for _, fs := range p.folded.active {
		for _, r := range fs {
			if r.Step == event.StepNeedsYou {
				out = append(out, r)
			}
		}
	}
	for _, mt := range p.folded.loop {
		if mt.needs.held() {
			out = append(out, mt.needs.fact)
		}
	}
	return out
}

// needsLine is line n of needs-you fact r at now (under mu): "[obor] needs-you T-xx (<lane>): <reason> → <the
// commands that answer it, in its task's state now>", a blocked pane's question with where a person answers it
// (NeedsText), a repeat adding " (again, <its age>)".
func (p *proj) needsLine(r event.Record, n int, now time.Time) string {
	d := r.Fact()
	line := "[obor] needs-you " + r.Task
	if d.Lane != "" {
		line += " (" + d.Lane + ")"
	}
	line += ": " + describe.NeedsText(d)
	if ans := p.answerPath(r); ans != "" {
		line += " → " + ans
	}
	if n > 0 {
		line += " (again, " + describe.Age(now.Sub(event.RecordTime(r))) + ")"
	}
	return line
}

// oldLineOf is the did key of a needs-you's or a watch's line that carries no Of (its own field; under mu): needs,
// the needs-you's seq and the lines of it folded so far; watch, the watch's seq. It stays: logs keep lead lines
// recorded before lines carried Of, and the rules read their key at every replay.
func (p *proj) oldLineOf(data json.RawMessage) event.Of {
	var old struct {
		Needs int64 `json:"needs"`
		Watch int64 `json:"watch"`
	}
	_ = json.Unmarshal(data, &old)
	switch {
	case old.Needs != 0:
		return event.Of{Kind: ruleNeeds, Seq: needsKey(old.Needs, p.needsLined(old.Needs))}
	case old.Watch != 0:
		return event.Of{Kind: ruleWatch, Seq: old.Watch}
	}
	return event.Of{}
}
