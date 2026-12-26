// rules.go: the rule pass (docs/design.md "Change rules" 1, the rule tier). Serve recomputes each rule's
// condition from the current state on every merge-loop pass and acts: a line, one idempotent call, or a best-effort
// after the line. A rule is done when its action's effect shows in state; only a line records did{key} (its
// message fact's Of). A rule has no intent, crash class, replay case, claim or fold of its own; its written failure
// mode: after a crash an action may run twice, or one pass late.
package app

import (
	"context"
	"errors"
	"obor/internal/app/event"
	"strconv"
	"time"
)

// terminalNeed is whether a rule's condition needs a connected terminal. Every rule of rules declares it
// (TestRulesDeclareTheirNeed): a pass with no terminal runs only the rules that need none (rulePass).
type terminalNeed int

const (
	_ terminalNeed = iota // not declared: run as needsTerminal
	// needsTerminal: the condition reads the observation of a connected terminal (its panes, their agents or screens),
	// or state that only a connected pass brings up to date (the role agents' turns, the verify's round). With no
	// terminal that evidence is missing, which is not the same as a wait that ended or an agent that is gone.
	needsTerminal
	// needsNoTerminal: the condition is decided from the log, the store, the clock or the last full check.
	needsNoTerminal
)

// rule is a name, its need of a terminal and its condition: when, at now, is the record the rule is keyed by and its
// action (ok false: the condition does not hold). when runs not under mu: it takes the lock for what it reads. The
// action runs once the condition has held with the same key for settle (counted from the first pass that saw it, and again from an action
// that succeeded; a restart counts again), and never for a key whose line is recorded.
type rule struct {
	name   string
	needs  terminalNeed
	settle time.Duration
	when   func(ctx context.Context, a *App, p *proj, fx *Loop, now time.Time) (key int64, act action, ok bool)
}

// action is a rule's effect: call (nil: none), then the lead's line, recorded with Of{the rule's name, its key} ("":
// none), then after, a best-effort effect whose failure is logged and dropped (the owner's toast). A failed
// call records no line, so the next pass runs both again; after runs only once the line is recorded, so it never
// delays or fails it. of, when set, is the line's did key in place of Of{the rule's name, its key}: a rule whose
// lines are keyed by their subject (the done reminder's roleDone(agent)).
type action struct {
	call  func(ctx context.Context) error
	line  string
	of    event.Of
	after func(ctx context.Context)
}

// ruleLive is a rule's state in this process: the key its condition holds with and since when, and its failed
// actions in a row.
type ruleLive struct {
	key   int64
	since time.Time
	fails int
}

// ruleFails is how many failed actions in a row make a rule's needs-you.
const ruleFails = 3

// rules are serve's rules, in the order a pass runs them.
var rules = []rule{
	{name: ruleTrust, needs: needsTerminal, when: trustRule}, // before needs: an answered dialog's needs-you is not lined again
	{name: ruleNeeds, needs: needsNoTerminal, when: needsRule},
	{name: ruleNeedsNote, needs: needsTerminal, when: needsNoteRule}, // after needs: a dialog's delayed note waits for its first line
	{name: ruleStopAlarm, needs: needsTerminal, when: stopAlarmRule}, // an agent at work again ends its stop, and only a connected pass sees that
	{name: ruleBlocked, needs: needsTerminal, when: blockedRule},     // every other blocked agent: one toast per wait
	// every blocked agent: one waiting fact per wait, one ended at its end
	{name: ruleOwnerWaiting, needs: needsTerminal, when: ownerWaitingRule},
	{name: ruleWatch, needs: needsNoTerminal, when: watchRule},
	{name: ruleReviewOnMerge, needs: needsNoTerminal, when: reviewOnMergeRule}, // before idle: the request it records is work in flight
	{name: ruleVerify, needs: needsTerminal, when: verifyRule},                 // before idle: the brief it records is work in flight
	// the idle rules: idleNow counts the verify's round and the briefs' ends
	{name: ruleIdle, needs: needsTerminal, settle: idleSettle, when: idleRule},
	{name: ruleIdleOwner, needs: needsTerminal, settle: idleSettle, when: idleOwnerRule}, // the idle line's twin while an owner-wait is in force
	{name: ruleIdlePing, needs: needsTerminal, when: idlePingRule},                       // its line went after the idle line's settle
	{name: ruleOwnerNote, needs: needsNoTerminal, when: ownerNoteRule},                   // the owner-wait's delayed note
	// the quiet hours' morning summary, after the night's note rules: the period is the clock's; the summary itself
	// waits for the terminal (quietRule)
	{name: ruleQuiet, needs: needsNoTerminal, when: quietRule},
	{name: ruleIntegratorStop, needs: needsTerminal, when: integratorStopRule},
	{name: ruleReviewerStop, needs: needsTerminal, when: reviewerStopRule},
	{name: ruleSessionDelete, needs: needsTerminal, when: sessionDeleteRule}, // after the stops: a session whose agent they stopped goes
	{name: ruleRoleDone, needs: needsTerminal, when: roleDoneRule},           // a role agent done with no open work for roleDoneAfter
	{name: ruleWorkerStart, needs: needsTerminal, settle: workerStartSettle, when: workerStartRule},
	{name: ruleNightly, needs: needsNoTerminal, when: nightlyGreenRule}, // a GREEN full check's changed non-gating failure
	{name: ruleSleep, needs: needsTerminal, when: sleepRule},            // no agent for a day and no open work: the project's stop
}

// rulePass runs each of rs on the project once (the merge loop's goroutine, after the pass's lines, on the pass's
// adapters fx): a rule whose condition has held for its settle acts; a failed action counts, and ruleFails in a row put
// one needs-you naming the first such rule in force (task key rule), ended once no rule fails that often. A project
// that does not merge (no integrator) runs only the owner-wait facts' rule, the quiet hours' summary and the sleep
// rule: they read what the observation and the log already prove (a reconnect's snapshot included), while
// every merge-dependent rule stays gated. None of rs runnable is nothing (no settle, no needs-you).
// With no terminal (now, or on the pass that built fx: Loop.offline) only the rules that need none run, on adapters
// that read no pane. A rule left out keeps what it recorded and loses its live state, so its settle counts from a
// fresh snapshot again; and as it may be the one that fails, such a pass ends no needs-you of the rules.
func (a *App) rulePass(ctx context.Context, rs []rule, fx *Loop) {
	a.mu.Lock()
	p := a.p
	merging := p != nil && p.merging
	up := a.connected && (fx == nil || !fx.noTerminal)
	a.mu.Unlock()
	if p == nil {
		return
	}
	if !up {
		fx = fx.offline()
	}
	failing, now, ran, left := "", a.opt.Now(), false, false
	for _, r := range rs {
		if !merging && r.name != ruleOwnerWaiting && r.name != ruleQuiet && r.name != ruleSleep {
			continue
		}
		if !up && r.needs != needsNoTerminal {
			left = true
			a.mu.Lock()
			delete(p.rules, r.name)
			a.mu.Unlock()
			continue
		}
		ran = true
		key, act, ok := r.when(ctx, a, p, fx, now)
		a.mu.Lock()
		live, seen := p.rules[r.name]
		if !seen || live.key != key {
			live = ruleLive{key: key, since: now}
		}
		of := event.Of{Kind: r.name, Seq: key}
		if act.of.Kind != "" {
			of = act.of
		}
		_, did := p.folded.did[of]
		due := ok && !did && now.Sub(live.since) >= r.settle
		lead := p.out.Lead()
		a.mu.Unlock()
		fails := 0
		if due {
			if err := a.act(ctx, p, lead, of, act); err != nil {
				fails = live.fails + 1
				a.logf("%s rule %s (key %d): %v", p.name, r.name, key, err)
			} else {
				live.since = now // its settle again before the next: the snapshot may not show the effect yet
			}
		}
		live.fails = fails
		a.mu.Lock()
		if ok {
			p.rules[r.name] = live
		} else {
			delete(p.rules, r.name)
		}
		a.mu.Unlock()
		if fails >= ruleFails && failing == "" {
			failing = r.name
		}
	}
	if !ran || left && failing == "" {
		return
	}
	reason := ""
	if failing != "" {
		reason = "rule " + failing + " failed " + strconv.Itoa(ruleFails) + " passes in a row (serve's log names the errors)"
	}
	a.settleNeeds(p, event.RuleTask, reason)
}

// act runs a rule's action: its call, then its line to lead with the back-reference of, then its best-effort after.
// Only the call and the line can fail it.
func (a *App) act(ctx context.Context, p *proj, lead string, of event.Of, act action) error {
	if act.call != nil {
		if err := act.call(ctx); err != nil {
			return err
		}
	}
	if act.line != "" {
		if err := a.lineTo(p, lead, of, act.line); err != nil {
			return err
		}
	}
	if act.after != nil {
		act.after(ctx)
	}
	return nil
}

// lineLead is a rule's line to p's lead, recorded with the back-reference of (a rule's did key).
func (a *App) lineLead(p *proj, of event.Of, line string) error {
	a.mu.Lock()
	lead := p.out.Lead()
	a.mu.Unlock()
	return a.lineTo(p, lead, of, line)
}

// lineTo records line to lead with the back-reference of and wakes the loop, which delivers it.
func (a *App) lineTo(p *proj, lead string, of event.Of, line string) error {
	if lead == "" {
		return errors.New("no lead to line")
	}
	if !a.record(p, event.Record{Task: event.MsgTask, Step: event.StepMessage, Kind: event.KindFact},
		event.Message{To: lead, From: "obor", Line: line, Of: of}) {
		return errors.New("the event log refused the line")
	}
	a.wake() // the next pass delivers it
	return nil
}
