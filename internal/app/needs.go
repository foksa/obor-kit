// needs.go: the needs-you lines: the wait that raises one, and the rule that lines the lead about each in force.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/outbox"
	"obor/internal/osnotify"
)

// msgWait is how long a line may wait for its delivery before it needs the owner.
const msgWait = 24 * time.Hour

// A needs-you line to the lead is posted again while the needs-you stays in force and unanswered: 30 min
// after the line's delivery, then every needsAgainEvery after each repeat's delivery (no repeat while a line
// of that needs-you waits undelivered). Constants, not config; the deadline is folded from the delivery's record.
const (
	needsAgain      = 30 * time.Minute
	needsAgainEvery = 60 * time.Minute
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
// and lines it again while it stays in force:
// 30 min after the first line's delivery, then 60 after each repeat's (the delivery's result, folded; never
// while its last line waits undelivered), the line ending in " (again, <its age>)". The needs-you of the project's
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
				wait = needsAgainEvery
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
			act.after = func(ctx context.Context) { a.toast(ctx, p, note) }
		}
		return needsKey(r.Seq, n), act, true
	}
	return 0, action{}, false
}

// ruleNeedsNote is the delayed owner note of a needs-you at a dialog: its key in the rule pass (rules.go).
const ruleNeedsNote = "needs.note"

// atDialogNeeds: r is a needs-you at a dialog, the watchdog's reason blocked or a trust task's: its owner note is
// delayed (needsNoteRule), not its first line's after.
func atDialogNeeds(r event.Record) bool {
	return r.Task == event.TrustTask || r.Fact().Reason == "blocked"
}

// needsWait is the delayed owner note of one needs-you at a dialog (App.needsNotes): when the wait it counts from
// began, whether that is the fact's replayed time (waitDue), the last pane observation tracked for the fact
// (seen.since, UnixNano, and whether it was blocked; 0 and false for a trust needs-you, whose wait is its fact)
// and whether the note was consumed.
type needsWait struct {
	began    time.Time
	replayed bool
	obs      int64
	blocked  bool
	done     bool
}

// needsNoteRule is the owner's note of a needs-you at a dialog (atDialogNeeds), delayed: it goes once the wait has
// lasted the settings' wait_delay and still holds, not with the first line. Condition, per such fact in force (the
// oldest first): its first line is recorded (the needs rule's key), and its pane is observed at the dialog now: the
// watchdog's fact its pane blocked in the last observation of a connected terminal (a fact can outlive its dialog: a
// pane that went ready keeps it in force until it works), a trust fact its pane's screen at the trust dialog, read once
// it is due (after the trust rule, which ends an answered one; a screen that cannot be read defers it). The wait counts
// from the fact's time, and from the observation's since when the pane left the dialog and came back (a new wait with
// its own delay). The pane observation is tracked while the fact is in force, also while the pane is not blocked and
// before the first line is recorded: a blocked observation after a tracked non-blocked one is a live occurrence
// counted from its since, whatever the fact's replay status; a blocked occurrence first seen blocked counts from the
// fact's time (its replay status decides stale, waitDue: an occurrence already in progress at startup keeps that
// handling). Its memory is App.needsNotes, consumed once whether the note shows, is suppressed or fails, pruned
// once the fact is no longer in force: no fact and no line of its own. A replayed fact whose due time fell before
// serve's start is consumed unshown (waitDue). A wait not due yet notes its due time for the wake timer; one due
// beside this pass's note wakes the loop at once. Key: the fact's seq.
func needsNoteRule(ctx context.Context, a *App, p *proj, _ *Loop, now time.Time) (int64, action, bool) {
	type cand struct {
		r event.Record
		w needsWait
	}
	a.mu.Lock()
	if a.needsNotes == nil {
		a.needsNotes = map[int64]needsWait{}
	}
	fs := p.needsYou()
	sort.Slice(fs, func(i, j int) bool { return fs[i].Seq < fs[j].Seq })
	live := map[int64]bool{}
	var cands []cand
	for _, r := range fs {
		if !atDialogNeeds(r) {
			continue
		}
		live[r.Seq] = true
		_, lined := p.folded.did[event.Of{Kind: ruleNeeds, Seq: needsKey(r.Seq, 0)}]
		w, seen := a.needsNotes[r.Seq]
		if r.Task != event.TrustTask {
			o := a.obs[r.Fact().Pane]
			if !a.connected || o == nil {
				continue // no evidence of its pane
			}
			since := o.since.UnixNano()
			if o.pane.Status != "blocked" {
				// Track the observation while the fact is in force (also before its first line): a later
				// blocked observation is a new occurrence counted from its own since.
				if !seen {
					w = needsWait{began: event.RecordTime(r), replayed: r.Seq <= p.replaySeq, obs: since}
				} else {
					w.obs, w.blocked = since, false
				}
				a.needsNotes[r.Seq] = w
				continue // not at its dialog now
			}
			switch {
			case !seen:
				w = needsWait{began: event.RecordTime(r), replayed: r.Seq <= p.replaySeq, obs: since, blocked: true}
			case !w.blocked || w.obs != since: // the pane left the dialog and came back: a new wait
				w = needsWait{began: o.since, obs: since, blocked: true}
			}
		} else {
			if !lined {
				continue
			}
			if !seen {
				w = needsWait{began: event.RecordTime(r), replayed: r.Seq <= p.replaySeq}
			}
		}
		a.needsNotes[r.Seq] = w
		if lined && !w.done {
			cands = append(cands, cand{r, w})
		}
	}
	for seq := range a.needsNotes {
		if !live[seq] {
			delete(a.needsNotes, seq)
		}
	}
	a.mu.Unlock()
	if len(cands) == 0 {
		return 0, action{}, false
	}
	delay := a.waitDelay()
	var pick *cand
	for i, c := range cands {
		due, st := waitDue(c.w.began, delay, c.w.replayed, a.since, now)
		switch {
		case st == noteStale:
			a.needsNoted(c.r.Seq)
			continue
		case st == noteWaits, pick != nil:
			a.noteDue(due)
			continue
		}
		if c.r.Task == event.TrustTask {
			if a.opt.Screen == nil {
				continue
			}
			screen, err := a.opt.Screen(ctx, c.r.Fact().Pane, trustScreen)
			if err != nil || !agents.TrustDialog(screen) {
				continue // unknown: deferred; answered: the trust rule ends the fact
			}
		}
		pick = &cands[i]
	}
	if pick == nil {
		return 0, action{}, false
	}
	seq, note := pick.r.Seq, needsNote(p, pick.r)
	return seq, action{after: func(ctx context.Context) {
		a.toast(ctx, p, note)
		a.needsNoted(seq)
	}}, true
}

// needsNoted consumes the delayed note of needs-you fact seq.
func (a *App) needsNoted(seq int64) {
	a.mu.Lock()
	if w, ok := a.needsNotes[seq]; ok {
		w.done = true
		a.needsNotes[seq] = w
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
