// workerstart.go: serve starts a lane's worker again while its task's work is outstanding and the worker runs no more
// (a rule on the rule pass, rules.go): obor stop --force stopped it and obor start started only serve, or it
// exited by itself.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/project"
	"slices"
	"strings"
	"time"
)

// ruleWorkerStart is the worker start rule's name: its key in the rule pass.
const ruleWorkerStart = "worker.start"

// workerStartSettle is how long a worker's pane stays at its shell before the rule starts it: a restart by hand (obor
// restart's stop leaves the shell for a moment) is no stopped worker. Under Options.Gone's default minute, so a worker
// that exited is back before the watchdog's agent-exited needs-you.
const workerStartSettle = 30 * time.Second

// workerStartRule is the worker start rule. Condition: a task (the first by id) working, or dispatched with its lane
// prepared and its worker started (a dispatch's own start is nextStart's), no block on it, with a worker job
// outstanding (its work or fix job, or the fix job a sendback is still to send), whose worker runs no agent (its only
// labelled pane is at its shell: labelledShell), no stop step or other claim pending for it (busy), and the project's
// pause not in force (any reason; a model's pause does not hold it). Action: the worker started in that pane as
// a restart without --fresh starts it — its recorded session resumed where its kind resumes, else a new one — with
// that job's wake (launch carries the Prompt: typed into a resumed session, a new one's first prompt); a fresh start
// held by a trust dialog is a start, then the trust needs-you, and a resumed one at the dialog is a failed start
// (launch's: its wake not typed), the rule's failure. Keyed by the task's dispatch fact; done when the pane runs an
// agent.
func workerStartRule(_ context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	if fx == nil || fx.Agents == nil {
		return 0, action{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !p.dispatching || p.paused(now) != nil {
		return 0, action{}, false
	}
	for _, task := range p.loopTasks() {
		mt := *p.folded.loop[task]
		job, open := mt.workerJob()
		if !open && mt.is(stWorking) && mt.work == "" { // a sendback's fix job, not sent to a worker at its shell
			job, open = event.Key{Task: task, Attempt: mt.attempt, Step: nth(event.StepFix, mt.fixes+1)}, true
		}
		if !open || mt.agent == "" || !(mt.is(stDispatched) && mt.foldStage().started() || mt.is(stWorking)) ||
			p.busy(task) != "" {
			continue
		}
		pane, ok := a.labelledShell(p, mt.agent)
		if !ok {
			continue
		}
		typ, _ := config.ParseModelRef(mt.disp.Type) // the dispatch's type, as its start's
		req := port.Launch{Agent: mt.agent, Pane: pane.ID, Prompt: wakeLine(JobID(job)), Effort: mt.disp.Effort, Type: typ}
		return mt.dispSeq, action{call: func(ctx context.Context) error {
			s, err := fx.Agents.Launch(ctx, req)
			trust, err := trustHeld(s, err)
			if err != nil {
				return fmt.Errorf("%s's worker %s not started in %s: %w", task, req.Agent, req.Pane, err)
			}
			a.logf("%s: %s's worker started again for %s: %s", p.name, task, JobID(job), s.Line)
			if trust != nil { // started: the worker takes its wake once the dialog is answered
				a.trustNeeds(p, req.Agent, trust)
			}
			return nil
		}}, true
	}
	return 0, action{}, false
}

// dispStage is where a dispatched task is: the step nextDispatch takes next, derived from the fold
// (mtask.dispatchStage), never recorded. In the order a dispatch passes them.
type dispStage uint8

const (
	dsHalting      dispStage = iota + 1 // a move's stop of the old worker, first (pickStop)
	dsPrepare                           // lane.prepare
	dsLaneRefused                       // lane.prepare refused: its needs-you
	dsStart                             // agent.start, no start tried yet
	dsStartRefused                      // agent.start refused: its needs-you
	dsStartAgain                        // agent.start again, under the work job a start tried before opened
	dsWork                              // the started session gets the work job's wake
	dsResend                            // the work job's prompt failed: sent again under its key
	dsWatch                             // the work job is out: watched until it is delivered
)

// dispatchStage is mt's stage (state dispatched; under mu): a move's halt first, then a refusal (lane.prepare's, no
// base yet; else agent.start's), lane.prepare, the start, the work job's wake, its resend while its intent has no
// result, else its watch. workOpen is whether the work job's intent has no result, asked only once one is recorded. A
// work job out with no start of the dispatch's own is started again (dsStartAgain).
func (mt *mtask) dispatchStage(workOpen func() bool) dispStage {
	switch {
	case mt.halting():
		return dsHalting
	case mt.refused != "" && mt.base == "":
		return dsLaneRefused
	case mt.refused != "":
		return dsStartRefused
	case mt.base == "":
		return dsPrepare
	case !mt.started && mt.work == "":
		return dsStart
	case !mt.started:
		return dsStartAgain
	case mt.work == "":
		return dsWork
	case workOpen():
		return dsResend
	}
	return dsWatch
}

// foldStage is mt's dispatch stage from the fold alone, for the readers outside the pick: no work job's intent is
// read (a resend reads as the watch).
func (mt *mtask) foldStage() dispStage {
	return mt.dispatchStage(func() bool { return false })
}

// laneReady: the dispatch's lane is prepared (lane.prepare's base in).
func (s dispStage) laneReady() bool { return s > dsLaneRefused }

// started (of a foldStage): the dispatch's own agent.start started its agent.
func (s dispStage) started() bool { return s >= dsWork }

// nextDispatch is a dispatched task's next step (under mu): its stage's (dispatchStage). Nothing without the
// dispatch adapters.
func (a *App) nextDispatch(p *proj, mt mtask, cfg *config.Config) step {
	if !p.dispatching {
		return nil
	}
	workOpen := func() bool { return p.log.Open(event.Key{Task: mt.task, Attempt: mt.attempt, Step: mt.work}) }
	switch mt.dispatchStage(workOpen) {
	case dsHalting:
		return a.pickStop(p, mt)
	case dsLaneRefused:
		return func(context.Context, *Loop) bool { return a.needsYou(p, &mt, causeLane, mt.refused) }
	case dsStartRefused:
		return func(context.Context, *Loop) bool { return a.needsYou(p, &mt, causeStart, mt.refused) }
	case dsPrepare:
		return func(ctx context.Context, fx *Loop) bool { return a.prepare(ctx, p, fx, mt) }
	case dsStart, dsStartAgain:
		return a.nextStart(p, mt, cfg)
	case dsWork:
		return func(ctx context.Context, fx *Loop) bool {
			return a.sendWork(ctx, p, fx, mt, nth(event.StepWork, mt.works+1))
		}
	case dsResend:
		return func(ctx context.Context, fx *Loop) bool { return a.sendWork(ctx, p, fx, mt, mt.work) }
	}
	return a.watchWork(p, mt)
}

// prepare runs lane.prepare (row 3): the lane on the task branch at the fact's target (a redo keeps the branch),
// lane_ready / lane_setup; its result is the lane's row (lanes.go). A refusal is final: needs-you{lane: why}.
func (a *App) prepare(ctx context.Context, p *proj, fx *Loop, mt mtask) bool {
	in := event.Intent{Key: event.Key{Task: mt.task, Attempt: mt.attempt, Step: nth(event.StepPrepare, mt.prepares+1)}, Class: event.ClassGit,
		Data: port.PrepareInput{Task: mt.task, Dispatch: mt.disp.Dispatch, At: mt.at}}
	if _, err := a.do(ctx, p, in, func(ctx context.Context) (any, error) {
		out, err := fx.Workflow.Prepare(ctx, in.Data.(port.PrepareInput))
		var refused port.Refused
		if errors.As(err, &refused) {
			return event.PrepareOut{Refused: refused.Line}, nil
		}
		if err != nil {
			return nil, err
		}
		return event.PrepareOut{Base: out.Base}, nil
	}); err != nil {
		return a.failed(ctx, p, mt, in.Step, err)
	}
	return true
}

// nextStart is agent.start's step (row 4, under mu): the snapshot's pane in the lane (an agent's, else one at its
// shell) and the agent in it are its intent's data. A pending start keeps its recorded pane while herdr still has it; a
// pane it names that is gone (its tab closed, a new labelled one made by obor setup pane) is chosen again, as a first
// start's is, and never the recorded id (one that runs an agent is cannot tell, startWorker). No pane in the
// lane: herdr's panes are read again at once, unless the terminal connection is younger than Gone: then the read waits
// until it is Gone old (the terminal may still be bringing its panes back). A pane the read finds is used next pass;
// still none: serve places a pane there (PlaceLane) in that same step and the next pass starts in it. A failed read is
// no answer: nothing is recorded and the next pass reads again.
func (a *App) nextStart(p *proj, mt mtask, cfg *config.Config) step {
	key := event.Key{Task: mt.task, Attempt: mt.attempt, Step: nth(event.StepStartWork, mt.starts+1)}
	d := event.Start{Lane: mt.lane, Agent: mt.agent}
	pending := false
	if r, ok := p.log.Intent(key); ok { // a pending start: its recorded snapshot
		_ = json.Unmarshal(r.Data, &d)
		pending = true
	}
	if !pending || a.obs[d.Pane] == nil {
		o := a.placement(p, cfg, mt.disp.Dir, mt.agent)
		if o == nil {
			return a.waitPane(p, mt, cfg)
		}
		d.Pane, d.Ran, d.Session = o.pane.ID, o.pane.Agent != "", p.liveSession(mt.agent, o.pane)
	}
	// The work job the start runs under: one open from an earlier start, else the next.
	work := event.Key{Task: mt.task, Attempt: mt.attempt, Step: nth(event.StepWork, mt.works+1)}
	if mt.work != "" && !p.log.Done(event.Key{Task: mt.task, Attempt: mt.attempt, Step: mt.work}) {
		work.Step = mt.work
	}
	return func(ctx context.Context, fx *Loop) bool { return a.startWorker(ctx, p, fx, mt, key, d, work) }
}

// waitPane is nextStart's no-pane step (under mu): while the terminal connection is younger than opt.Gone it takes no
// step (the terminal may still be bringing its panes back; the wait's clock is the connection's); once it is Gone old,
// herdr's panes are read again at once. The agent starts in a pane the read finds (the next pass: the wait ends only
// once the snapshot, with the read's cwd and label, places it there); a lane the read finds none in gets a pane placed
// (PlaceLane, obor setup pane <LANE>'s own placement) in that same step and the next pass starts in it. The read and
// the placement hold the lane's restart lock (a restore, obor setup pane or obor restart of the lane in flight finishes
// first; a busy lock is tried again next pass), so no second pane is placed for a lane. A failed placement is
// needs-you{no pane in lane} with its error. serve stopping while the read runs is no answer either: the pass is the
// last and nothing is recorded.
func (a *App) waitPane(p *proj, mt mtask, cfg *config.Config) step {
	now := a.opt.Now()
	if !a.connAt.IsZero() && now.Sub(a.connAt) < a.opt.Gone {
		return nil
	}
	return func(ctx context.Context, fx *Loop) bool {
		// A pane on its way is held under the lane's restart lock by the path that makes it (launch's restore,
		// obor setup pane, obor restart): the read and the placement take the same lock, and a pass that finds it
		// held tries again next time.
		lock := project.RestartLock(p.root, mt.lane, mt.agent)
		ok, err := lock.Try()
		if err != nil {
			a.logf("%s: %s: restart lock of lane %s: %v", p.name, mt.task, mt.lane, err)
			return false
		}
		if !ok {
			return false
		}
		defer func() { _ = lock.Unlock() }()
		// The snapshot's cwd can be stale (a cd in the pane gives no event): read herdr's panes again before
		// anything is placed. A failed or canceled read records nothing, so the next pass tries again.
		panes, err := a.rereadPanes(ctx)
		if err != nil {
			return false
		}
		// The list answers which pane is in the lane now, and nothing else: a pane the stream closed since the read
		// is not raised again, and every other field and pane stays the stream's. One the stream still
		// has: its cwd is what changed, and its label where the snapshot's holds it back (labelled for another
		// agent: a rename gives no event either); the next pass starts the agent in it.
		a.mu.Lock()
		o := a.paneIn(p, cfg, panes, mt.disp.Dir, mt.agent)
		usable := false
		if o != nil && a.obs[o.ID] != nil { // not closed by the stream since the read: that wins
			s := &a.obs[o.ID].pane
			s.Cwd = o.Cwd
			if otherAgent(cfg, s.Label, []string{mt.agent}) {
				s.Label = o.Label
			}
			usable = a.placement(p, cfg, mt.disp.Dir, mt.agent) != nil
		}
		a.mu.Unlock()
		if o == nil {
			if ctx.Err() != nil { // serve stopped after the read answered: the last pass of it, the owner told nothing
				return false
			}
			return a.placeLane(ctx, p, fx, mt)
		}
		return usable
	}
}

// waitsForPane is whether serve's start of a role agent waits for the terminal to bring its panes back (under mu):
// the terminal connection is younger than opt.Gone and the agent has no pane of p, with a placer to give it one. It is
// decided before a fact says the start began, is no counted failure and raises no needs-you.
func (a *App) waitsForPane(p *proj, fx *Loop, agent string) bool {
	if fx == nil || fx.PlaceAgent == nil {
		return false
	}
	return !a.connAt.IsZero() && a.opt.Now().Sub(a.connAt) < a.opt.Gone && !a.hasPane(p, agent)
}

// hasPane is whether agent has a pane of p now (under mu): identified or ambiguous by the registry, or a pane of p
// labelled with its name (at its shell or otherwise).
func (a *App) hasPane(p *proj, agent string) bool {
	if w := a.whereIs(p, agent); w.State == Identified || w.State == Ambiguous {
		return true
	}
	for _, o := range a.obs {
		if o.pane.Label == agent && a.projectOf(o.pane) == p {
			return true
		}
	}
	return false
}

// placeLane is waitPane's answer to a lane the read finds no pane in: a pane for its worker, placed as obor setup pane
// <LANE> places one (PlaceLane). The next pass starts the worker in it, as in a pane the read found. A failed placement
// is needs-you{no pane in lane} with its error and the command that places a pane by hand.
func (a *App) placeLane(ctx context.Context, p *proj, fx *Loop, mt mtask) bool {
	what := "no pane in lane " + mt.lane + " (" + mt.disp.Dir + ")"
	if fx.PlaceLane == nil {
		return a.needsYou(p, &mt, causeNoPane, what+": serve has no pane placement; obor setup pane "+mt.lane)
	}
	pane, err := fx.PlaceLane(ctx, mt.lane)
	if err != nil {
		return a.needsYou(p, &mt, causeNoPane, what+": "+err.Error()+"; obor setup pane "+mt.lane)
	}
	a.logf("%s: %s: pane %s placed in lane %s for its worker", p.name, mt.task, pane, mt.lane)
	return true
}

// placement is paneIn over the snapshot (under mu): the pane of p's group to start the lane at dir's agent in; nil:
// none. A place to launch into (Launch stops what runs there), never an identity: who runs in a pane is whoIs's.
func (a *App) placement(p *proj, cfg *config.Config, dir string, names ...string) *seen {
	panes := make([]port.Pane, 0, len(a.obs))
	for _, o := range a.obs {
		panes = append(panes, o.pane)
	}
	if pane := a.paneIn(p, cfg, panes, dir, names...); pane != nil {
		return a.obs[pane.ID]
	}
	return nil
}

// paneIn is the pane of panes (the snapshot's, or a fresh read's) to start the lane at dir's agent in, ranked: the one
// the table identifies as one of names (whoIs: the lane's agent, not a second session someone opened
// there) > the one labelled one of names (the label is the pane's identity, R-28 §2: `obor setup pane` labels a pane
// before any agent ran there) > the one running an agent > the one at its shell; ties by lowest id. A pane
// labelled for another agent of the project is never chosen (its label is that agent's, and the launch would refuse
// it); a label the config does not know (an old alias) names nobody and does not hold the pane back. nil: none
// (under mu). A place to launch into (Launch stops what runs there), never an identity: who runs in a pane is
// whoIs's.
func (a *App) paneIn(p *proj, cfg *config.Config, panes []port.Pane, dir string, names ...string) *port.Pane {
	var best *port.Pane
	bestRank := 0
	for i := range panes {
		if !inDir(panes[i].Cwd, dir) || a.projectOf(panes[i]) != p || otherAgent(cfg, panes[i].Label, names) {
			continue
		}
		r := 1
		agent, identified := p.reg.WhoIs(panes[i])
		switch {
		case identified && agent != "" && slices.Contains(names, agent):
			r = 4
		case slices.Contains(names, panes[i].Label):
			r = 3
		case panes[i].Agent != "":
			r = 2
		}
		if best == nil || r > bestRank || r == bestRank && panes[i].ID < best.ID {
			best, bestRank = &panes[i], r
		}
	}
	return best
}

// otherAgent is whether label names an agent of cfg's project other than names (under mu), by the one label rule
// (config.NamesOtherAgent, the one Locate reads too): a lane's or a role's name. A label the config
// does not know — an old alias, a person's note — names nobody.
func otherAgent(cfg *config.Config, label string, names []string) bool {
	return label != "" && cfg.NamesOtherAgent(label, names...)
}

// startWorker runs agent.start (S): a fresh session of the lane's agent in its pane (Agents.Launch, force as the
// dispatch said). A replay (the intent pending) first reads the snapshot (startSeen): started → the result, no second
// start; not started → it starts again (Restart stops what is there); cannot tell → refused: needs-you{start: cannot
// tell …}, never a second start. A replay whose intent names another pane than d has its recorded pane gone, and its
// start chose one again (nextStart): nothing of the intent's pane is left to compare with, so it starts as a first
// start does there when that pane is at its shell; one that runs an agent is cannot tell (moved): the intent
// stays the gone pane's (its key is pending), so a start there that ran and left no result cannot be told from any
// other agent, and a second start would stop a worker already at its job. A launch refusal (background
// tasks without force, the agent proven live in another pane) is final: needs-you{start: why}. A start held by a
// trust dialog (port.TrustDialog) is a start: its result, then the trust needs-you. It runs under
// work job's intent and carries its wake (startJob).
func (a *App) startWorker(ctx context.Context, p *proj, fx *Loop, mt mtask, key event.Key, d event.Start, work event.Key) bool {
	pending := p.log.Open(key)
	var rec event.Start
	if pending {
		if r, ok := p.log.Intent(key); ok {
			_ = json.Unmarshal(r.Data, &rec)
		}
	}
	replay := pending && rec.Pane == d.Pane
	moved := pending && rec.Pane != d.Pane // the recorded pane is gone: d.Pane was chosen again
	in := event.Intent{Key: key, Class: event.ClassStart, Data: d}
	var trust *trustHold
	defer func() { // after the start's facts: the trust needs-you of a start held by the dialog
		if trust != nil {
			a.trustNeeds(p, d.Agent, trust)
		}
	}()
	return a.startJob(ctx, p, mt, in, work, promptData{Agent: mt.agent}, func(ctx context.Context, first string) (any, error) {
		if moved {
			if runs := a.runsIn(d.Pane); runs != "" {
				return event.StartOut{Refused: "cannot tell whether the agent in " + d.Pane + " is the one started: the start " +
					"was recorded in " + rec.Pane + ", gone now, and " + d.Pane + " runs " + runs + ": look at the pane, " +
					"then obor resume " + mt.task}, nil
			}
		}
		if replay {
			switch a.startSeen(p, d) {
			case seenStarted: // the start that ran carried the same first prompt
				return event.StartOut{Line: "started (seen in the snapshot)", Agent: d.Agent, Pane: d.Pane}, nil
			case seenUnknown:
				return event.StartOut{Refused: "cannot tell whether the agent in " + d.Pane + " is the one started (no " +
					"session id recorded from the pane, and the terminal reports none): look at the pane, then obor resume " +
					mt.task}, nil
			}
		}
		typ, _ := config.ParseModelRef(mt.disp.Type) // the dispatch's type, not the lane's configured one
		s, err := fx.Agents.Launch(ctx, port.Launch{Agent: d.Agent, Pane: d.Pane, Fresh: true, Force: mt.disp.Force,
			Prompt: first, Effort: mt.disp.Effort, Type: typ})
		trust, err = trustHeld(s, err) // held: started, its first prompt taken once the dialog is answered
		switch {
		case err != nil && startRefused(err):
			return event.StartOut{Refused: err.Error()}, nil
		case err != nil:
			return nil, err
		}
		return event.StartOut{Line: s.Line, Agent: d.Agent, Pane: d.Pane, Terminal: s.Terminal, Kind: s.Kind, Session: s.Session}, nil
	})
}

// What the snapshot says of a pending agent.start (startSeen).
const (
	seenNotStarted = iota
	seenStarted
	seenUnknown
)

// startSeen is the case table of a pending agent.start (docs/state-model.md row 4): pane d.Pane (of p) runs no
// agent now → not started; it runs one and none ran at the intent → started; one ran then too: its session id
// differs from the recorded one → started, the same → not started, unknown on either side → cannot tell. A session
// is the pane's live one (liveSession: the agent's session recorded from the pane, else herdr's session id), at the
// intent and now, never whether its transcript file is found.
func (a *App) startSeen(p *proj, d event.Start) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	o := a.obs[d.Pane]
	if o == nil || o.pane.Agent == "" || a.projectOf(o.pane) != p {
		return seenNotStarted
	}
	live := p.liveSession(d.Agent, o.pane)
	switch {
	case !d.Ran:
		return seenStarted
	case d.Session == "" || live == "":
		return seenUnknown
	case !sameSession(live, d.Session):
		return seenStarted
	}
	return seenNotStarted
}

// runsIn is what runs in pane now, as the snapshot has it: "" for a pane at its shell (or gone), else its agent kind,
// its label and herdr's session id where known ("claude (label pj-l-01, session s1)").
func (a *App) runsIn(pane string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	o := a.obs[pane]
	if o == nil || o.pane.Agent == "" {
		return ""
	}
	var of []string
	if o.pane.Label != "" {
		of = append(of, "label "+o.pane.Label)
	}
	if o.pane.Session != "" {
		of = append(of, "session "+o.pane.Session)
	}
	if len(of) == 0 {
		return o.pane.Agent
	}
	return o.pane.Agent + " (" + strings.Join(of, ", ") + ")"
}

// startRefused: the launch refused for good (a needs-you, not a counted failure): the agent has background tasks (no
// force), or a port.Refused: the start's decision (the agent runs in another pane, or cannot be told) or the start
// check (a quarantined Codex install).
func startRefused(err error) bool {
	var refused port.Refused
	return errors.As(err, &refused) || strings.Contains(err.Error(), "has background tasks")
}
