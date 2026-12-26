package app

import (
	"context"
	"encoding/json"
	"errors"
	"obor/internal/app/event"
	"strings"
	"time"

	"obor/internal/config"
)

// The nightly full check (docs/state-model.md row 45): nightly.at is its switch, the lead's
// (obor nightly on HH:MM | off, through config_set): set, the merge loop runs what obor nightly runs every night at or
// after that time, in its own worktree (not the scratch), while no gate or publish runs, the terminal connected or not
// (passOffline). Off stops new runs, not
// settling: every pass settles a result's missing needs-you and a hand GREEN, on or off. Nothing else decides whether
// it runs (the nightly runs more than the merge gate: check_milestone, the store backup, then
// nightly.also_run, each non-gating). The Loop is built each pass from the config as it is,
// so a switch counts from the next pass; a run in progress is not stopped by off. Its intent/result is the day's key
// nightly.<YYYY-MM-DD> (G): a restart runs a pending one again, a day with a result runs none. A RED one is the
// project's needs-you{full-check RED <sha7>} until a GREEN one ends it, or the lead's or the owner's obor resume
// nightly "<why>"; a run that ends neither GREEN nor RED is a counted failure (fact failed), tried again nightlyRetry
// after the last one, the tries-th the day's needs-you{nightly failed: …}. The last full check (checks' record: a
// hand obor nightly's too) settles a RED needs-you at the next pass: GREEN ends it, RED at another sha replaces it.

// nightlyRetry is how long after a failed nightly run its next try waits (a transient cause: a git lock, a worktree
// another process holds, the nightly lock).
const nightlyRetry = 10 * time.Minute

// redPrefix starts the reason of a RED nightly's needs-you.
const redPrefix = "full-check RED "

// Nightly is a project's nightly full check (nightly.at); a merge loop's project always has one. Off is At "":
// no new run, but the pass still settles one.
type Nightly struct {
	At  string                                        // "HH:MM", local time: it runs every night at or after it; "": off
	Run func(ctx context.Context) (NightlyOut, error) // obor nightly's run; an error: it ended neither GREEN nor RED
	// Last is the last full check (checks' full-check.json), a hand run's too (nil: not read).
	Last func() (FullCheck, error)
}

// FullCheck is the last full check as checks records it, a hand run's too: the sha it checked, its verdict (GREEN |
// RED, "" none), when it ended, its steps' outcomes and those of the full check before it (nil: none).
type FullCheck struct {
	SHA     string
	Verdict string
	At      time.Time
	Steps   []CheckStep
	Was     []CheckStep
}

// CheckStep is one step's outcome in a full check: its name, whether it gates the verdict, whether it passed, the
// fail count it reported (nil: none), its report, its part of the check's summary and the log of its full output ("":
// none).
type CheckStep struct {
	Name   string
	Gating bool
	OK     bool
	Fails  *int
	Report string
	Line   string
	Log    string
}

// NightlyOut is a nightly run's outcome: GREEN or RED on the sha it checked and its one line.
type NightlyOut struct {
	SHA     string `json:"sha"`
	Verdict string `json:"verdict"` // GREEN | RED
	Line    string `json:"line"`
}

// nightlyState is the nightly full check's fold: its last intent's step and whether it has a result, the counted
// failures per step and the time and reason of the last one, the last outcome while no needs-you or resumed fact has
// followed it, when its last needs-you ended, and whether a run is going.
type nightlyState struct {
	step      string
	done      bool
	fails     map[string]int
	failedAt  time.Time
	failedWhy string // the last failed fact's reason: "nightly.<date>: <err>" (obor status' pending line)
	unsettled *NightlyOut
	ended     time.Time // the last resumed fact's time: the needs-you then in force ended
	running   bool      // runNightly runs (under mu; only the merge loop's pass starts one)
}

// foldNightly folds r, a record of the nightly full check. Only nightly.<date> steps are its runs: an old log's
// notification step of its needs-you (notify.<seq>, the same task key) never moves the run cursor.
func (p *proj) foldNightly(r event.Record) {
	if r.Task != event.NightlyTask {
		return
	}
	n := &p.night
	run := strings.HasPrefix(r.Step, event.StepNightly+".")
	switch {
	case r.Kind == event.KindIntent && run:
		n.step, n.done = r.Step, false
	case r.Kind == event.KindResult && run && r.Step == n.step:
		n.done = true
		var out NightlyOut
		if json.Unmarshal(r.Data, &out) == nil && out.Verdict != "" {
			n.unsettled = &out
		}
	case r.Kind == event.KindFact && r.Step == event.StepFailed:
		if n.fails == nil {
			n.fails = map[string]int{}
		}
		n.fails[r.Fact().Step]++
		n.failedAt, n.failedWhy = event.RecordTime(r), r.Fact().Reason
	case r.Kind == event.KindFact && r.Step == event.StepNeedsYou:
		n.unsettled = nil
	case r.Kind == event.KindFact && r.Step == event.StepResumed:
		n.unsettled = nil
		n.ended = event.RecordTime(r)
	}
}

// nightly settles the outcome of p's last nightly (its needs-you) on every pass, then starts the next run in its own
// goroutine once its time has come today (or its pending intent again). Off (At ""): the settling, no run.
func (a *App) nightly(ctx context.Context, p *proj, fx *Loop) {
	a.mu.Lock()
	st, busy := p.night, p.night.running || p.running.Task != ""
	cut := p.cutWaits(event.Key{Task: event.NightlyTask, Step: st.step})
	a.mu.Unlock()
	if st.running {
		return // the run settles its own outcome
	}
	if st.unsettled != nil { // a crash between the result and its needs-you
		a.nightlyVerdict(p, *st.unsettled)
	}
	n := fx.Nightly
	if n == nil { // a Loop without one (tests)
		return
	}
	a.handCheck(p, n)
	if busy {
		return
	}
	now := a.opt.Now()
	step := nightlyStep(st, n.At, now)
	if step == "" || step == st.step && (st.fails[step] > 0 && now.Sub(st.failedAt) < nightlyRetry || cut) {
		return // none owed; a failed try: the next one after nightlyRetry; a cut one: after its delay (uncounted)
	}
	if a.diskIsLow(p, fx) {
		return
	}
	a.mu.Lock()
	p.night.running = true
	a.mu.Unlock()
	a.effects.Add(1)
	go func() {
		defer a.effects.Done()
		a.runNightly(ctx, p, n, step)
		a.mu.Lock()
		p.night.running = false
		a.mu.Unlock()
		a.wake()
	}()
}

// nightlyStep is the step of the run st owes at now with nightly.at at ("": none): the pending intent's again (G),
// unless it failed tries times (that day's needs-you), else today's once its time has come, unless it has run or failed
// tries times.
func nightlyStep(st nightlyState, at string, now time.Time) string {
	if at == "" {
		return ""
	}
	if st.step != "" && !st.done && st.fails[st.step] < tries {
		return st.step
	}
	now = now.Local()
	h, m, ok := config.ParseClock(at)
	if !ok || now.Before(time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())) {
		return ""
	}
	if step := event.StepNightly + "." + now.Format("2006-01-02"); step != st.step {
		return step
	}
	return ""
}

// handCheck settles a nightly RED needs-you from the last full check, a hand run's too: serve's own nightly would
// settle it only at its next time, or never while it is off. GREEN ends it; RED at another sha replaces it with its
// own reason (RED at the same sha: nothing); with none in force, a RED check newer than the last one ended raises a
// fresh one, so an acknowledged RED stays ended until a later run is RED again.
func (a *App) handCheck(p *proj, n *Nightly) {
	if n.Last == nil {
		return
	}
	c, err := n.Last()
	if err != nil {
		a.logf("nightly of %s: %v", p.name, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	held := ""
	for _, f := range p.folded.active[event.NightlyTask] {
		if f.Step == event.StepNeedsYou {
			held = f.Fact().Reason
		}
	}
	red := strings.HasPrefix(held, redPrefix)
	switch {
	case c.Verdict == "GREEN":
		if red {
			a.settleNeedsLocked(p, event.NightlyTask, "")
		}
	case c.Verdict == "RED" && (red || held == "" && c.At.After(p.night.ended)):
		a.settleNeedsLocked(p, event.NightlyTask, redPrefix+sha7(c.SHA))
	}
}

// runNightly runs the nightly full check under step's intent, then records its needs-you or its failure.
func (a *App) runNightly(ctx context.Context, p *proj, n *Nightly, step string) {
	in := event.Intent{Key: event.Key{Task: event.NightlyTask, Attempt: 0, Step: step}, Class: event.ClassGit, Data: struct {
		At string `json:"at"`
	}{n.At}}
	raw, err := a.do(ctx, p, in, func(ctx context.Context) (any, error) {
		out, err := n.Run(ctx)
		if err == nil && out.Verdict != "GREEN" && out.Verdict != "RED" {
			err = errors.New("no GREEN or RED: " + out.Line)
		}
		return out, err
	})
	if err != nil {
		if cutByServe(ctx, err) { // the check was cut, not failed
			a.uncounted(ctx, p, in.Key, event.NightlyTask+" "+event.StepFailed+"{"+step+": "+err.Error()+"}")
			return
		}
		a.nightlyFailed(p, step, err)
		return
	}
	var out NightlyOut
	if json.Unmarshal(raw, &out) == nil {
		a.nightlyVerdict(p, out)
	}
}

// nightlyFailed counts err, the failure of step (fact failed); the tries-th is the needs-you{nightly failed: why}.
func (a *App) nightlyFailed(p *proj, step string, err error) {
	if !a.record(p, event.Record{Task: event.NightlyTask, Step: event.StepFailed, Kind: event.KindFact},
		event.FactData{Machine: Machine, Reason: step + ": " + err.Error(), Step: step}) {
		return
	}
	a.mu.Lock()
	tell := p.night.fails[step] >= tries
	a.mu.Unlock()
	if tell {
		a.nightlyNeedsYou(p, event.StepNightly+failedSuffix+": "+err.Error())
	}
}

// nightlyVerdict settles out: RED is the project's needs-you{full-check RED <sha7>} (once; another replaces it),
// GREEN ends the one in force.
func (a *App) nightlyVerdict(p *proj, out NightlyOut) {
	if out.Verdict == "RED" {
		a.nightlyNeedsYou(p, redPrefix+sha7(out.SHA))
		return
	}
	a.nightlySettled(p, "")
}

// sha7 is sha as a needs-you names the check: its first seven characters.
func sha7(sha string) string { return sha[:min(7, len(sha))] }

// nightlyNeedsYou records the nightly's needs-you reason, ending another in force; the same one in force: nothing.
func (a *App) nightlyNeedsYou(p *proj, reason string) {
	a.nightlySettled(p, reason)
}

// nightlySettled settles the nightly's needs-you (reason "" ends it) and, once the log took it, drops the result
// that waited for it (a record folds that away itself; a settle with nothing to record leaves it).
func (a *App) nightlySettled(p *proj, reason string) {
	if !a.settleNeeds(p, event.NightlyTask, reason) {
		return
	}
	a.mu.Lock()
	p.night.unsettled = nil
	a.mu.Unlock()
}
