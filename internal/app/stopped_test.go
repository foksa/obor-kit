package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/outbox"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	agykind "obor/kinds/agy/kind"
)

// A worker's stop, and its next turn clearing it, are recorded against the lane's current task — the
// one the loop has awaiting its task_done there — never an old watch: the lane's old task ended and T-1 was dispatched
// before the watchdog's next look, its watch of the old task still on the lane. No watch yet still works; a
// watch of the current task is the one used. Of two tasks awaiting task_done on the lane, the newest dispatch is the
// current one, though its name sorts later.
func TestStoppedCurrentTaskNotAnOldWatch(t *testing.T) {
	t.Parallel()
	old := func() *watch { return &watch{lane: port.Lane{Name: "L-01", Agent: "pj-l-01", Task: "T-0"}} }
	cur := func() *watch { return &watch{lane: port.Lane{Name: "L-01", Agent: "pj-l-01", Task: "T-1"}} }
	for _, c := range []struct {
		name  string
		then  string               // a second task dispatched to L-01 after T-1 ("" none)
		want  string               // the lane's current task
		watch func(p *proj) *watch // the watches on L-01 before each call; the one to keep (nil: a new one)
	}{
		{"old watch, new task", "", "T-1",
			func(p *proj) *watch { p.tasks["T-0"] = old(); delete(p.tasks, "T-1"); return nil }},
		{"no watch yet", "", "T-1",
			func(p *proj) *watch { delete(p.tasks, "T-0"); delete(p.tasks, "T-1"); return nil }},
		{"watch of the current task", "", "T-1", func(p *proj) *watch { w := cur(); p.tasks["T-1"] = w; return w }},
		{"two awaiting, newest dispatch wins", "T-2", "T-2",
			func(p *proj) *watch { p.tasks["T-1"] = cur(); delete(p.tasks, "T-2"); return nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.write(filepath.Join(h.root, ".obor", "config.json"), `{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"agents":{"roles":{"integrator":""}}}`)
			f := newSched(h)
			h.a.opt.Loop = func(root string) (*Loop, error) {
				return withCfg(root, &Loop{Workflow: WorkflowOf(f), Agents: f, Prompter: f}), nil
			}
			if err := os.MkdirAll(h.lanes.lanes[0].Dir, 0o755); err != nil {
				t.Fatal(err)
			}
			h.lanes.lanes[0].Task = "" // the last check saw the lane free (its old task over); T-1 dispatched after
			h.connect()
			h.lanes.lanes[0].Task = c.want
			tasks := []string{"T-1"}
			if c.then != "" {
				tasks = append(tasks, c.then)
			}
			for _, task := range tasks {
				addRecord(t, h, task, event.StepDispatched, event.KindFact, event.Dispatch{Lane: "L-01", Dir: h.lane("L-01"),
					Agent: "pj-l-01", Branch: "task/" + task, Target: "b"})
				addRecord(t, h, task, event.StepPrepare, event.KindResult, event.PrepareOut{Base: "b"})
			}
			p := h.a.p
			for _, task := range tasks {
				if mt := p.folded.loop[task]; mt == nil || !mt.awaitsTaskDone() || mt.lane != "L-01" {
					t.Fatalf("precondition: %s %+v; want waiting on its worker in L-01", task, mt)
				}
			}
			if c.then != "" && !(p.folded.loop[c.then].dispSeq > p.folded.loop["T-1"].dispSeq && "T-1" < c.then) {
				t.Fatalf("precondition: %s not the newer dispatch sorting after T-1", c.then)
			}
			stale := "T-0" // the watch on L-01 not of the current task
			if c.then != "" {
				stale = "T-1"
			}

			// the stop is recorded against the current task
			h.a.mu.Lock()
			keep := c.watch(p)
			h.a.mu.Unlock()
			staleWatch := keep == nil && c.name != "no watch yet" // the case leaves a stale watch on L-01
			if p.tasks[c.want] != keep || (p.tasks[stale] != nil) != staleWatch {
				t.Fatalf("precondition: watches %+v; want the case's", p.tasks)
			}
			reply, err := h.a.stoppedCall(wire.StoppedReq{Envelope: wire.Envelope{Root: h.root, Agent: "pj-l-01",
				Role: "worker", CallID: "s1"}, Lane: "L-01", Error: "rate_limit", Details: "429 Too Many Requests"})
			if err != nil || reply != "STOPPED pj-l-01 (needs-you "+c.want+")" {
				t.Fatalf("stopped: %q, %v; want %s's needs-you", reply, err, c.want)
			}
			if !p.stops(c.want) || p.stops(stale) {
				t.Fatalf("stop in force: %s %v, %s %v; want %s's only", c.want, p.stops(c.want), stale, p.stops(stale),
					c.want)
			}
			w := p.tasks[c.want]
			if w == nil || w.lane.Name != "L-01" || w.lane.Task != c.want || (keep != nil && w != keep) {
				t.Errorf("%s's watch %+v; want L-01's (the current one kept: %v)", c.want, w, keep != nil)
			}
			if p.tasks[stale] != nil {
				t.Errorf("the stale watch of %s still in force after the stop", stale)
			}

			// the next turn clears the stop, the same watches on the lane again
			h.a.mu.Lock()
			keep = c.watch(p)
			h.a.mu.Unlock()
			reply, err = h.a.turnCall(wire.TurnReq{Envelope: wire.Envelope{Root: h.root, Agent: "pj-l-01",
				Role: "worker"}, Lane: "L-01"})
			if err != nil || reply != "TURN pj-l-01 (the stop of "+c.want+" ended)" {
				t.Fatalf("turn: %q, %v; want %s's stop ended", reply, err, c.want)
			}
			if p.stops(c.want) {
				t.Errorf("%s's stop still in force after the next turn", c.want)
			}
			if keep != nil && p.tasks[c.want] != keep {
				t.Errorf("the turn replaced %s's watch; want the current one used", c.want)
			}
			if p.tasks[stale] != nil {
				t.Errorf("the stale watch of %s still in force after the turn", stale)
			}
		})
	}
}

// A turn's start and its end are different evidence, decided by one table (turnDecide). The
// rows below run the socket-free core (lineApp: pj-rev, a briefed reviewer, over the fake herdr) with the real log and
// folds; each ends with a replay that must give no second line and the same state.

// TestTurnDecide is the table itself, row by row (stopped.go), with no interrupt in force (its rows: the
// TestInterruptTurn tests, interruptwait_test.go).
func TestTurnDecide(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		in   turnCase
		want turnAct
	}{
		{"stop, start: resume", turnCase{stopped: true, ended: false}, turnResume},
		{"stop, start, work seen: still resume (a lingering status)", turnCase{stopped: true, worked: true}, turnResume},
		{"stop, end: finish", turnCase{stopped: true, ended: true}, turnFinish},
		{"stop, end on an error: stop", turnCase{stopped: true, ended: true, failed: true}, turnStop},
		{"held, start: resume (the brief follows the turn)", turnCase{held: true, worked: true}, turnResume},
		{"held, followed, start: resume", turnCase{held: true, followed: true}, turnResume},
		{"held, end: none (the stop's hold fact decides)", turnCase{held: true, worked: true, ended: true}, turnNone},
		{"held, followed, end: finish", turnCase{held: true, followed: true, ended: true}, turnFinish},
		{"held, end on an error after work: stop", turnCase{held: true, worked: true, ended: true, failed: true},
			turnStop},
		{"followed, start: none", turnCase{followed: true}, turnNone},
		{"followed, end: finish", turnCase{followed: true, ended: true}, turnFinish},
		{"followed, end on an error: stop", turnCase{followed: true, ended: true, failed: true}, turnStop},
		{"neither, start: none", turnCase{worked: true}, turnNone},
		{"neither, end: none (seen work arms the finish)", turnCase{worked: true, ended: true}, turnNone},
		{"neither, end on an error after work: stop", turnCase{worked: true, ended: true, failed: true}, turnStop},
		{"neither, end on an error, no work: none", turnCase{ended: true, failed: true}, turnNone},
		{"neither, end on an error, no work, the brief's own: stop", turnCase{own: true, ended: true, failed: true},
			turnStop},
		{"neither, end, no work, the brief's own: none", turnCase{own: true, ended: true}, turnNone},
		{"neither, start, the brief's own: none", turnCase{own: true}, turnNone},
		{"the turn before the line, end on an error after work: none", turnCase{prior: true, worked: true, ended: true,
			failed: true}, turnNone},
		{"the turn before the line, interrupted, a completed turn: none", turnCase{prior: true, interrupted: true,
			turn: turnOther, ended: true, failed: true}, turnNone},
	} {
		if got := turnDecide(c.in); got != c.want {
			t.Errorf("%s: turnDecide(%+v) = %d, want %d", c.name, c.in, got, c.want)
		}
	}
}

// turnRig is the line core with pj-rev (kind) briefed, its work seen, then stopped on a usage limit resetting at
// now+1h: a Codex reviewer's by its rollout's turn "old" (roleTurns), a Claude one's by its StopFailure hook.
type turnRig struct {
	t    *testing.T
	a    *App
	p    *proj
	now  *time.Time
	kind string
	turn agents.Turn // the rollout's last turn (Codex)
	out  *FakeAgents
}

func newTurnRig(t *testing.T, kind string) *turnRig {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: kind, out: &FakeAgents{}}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	queueLine(t, r.a, r.p, "finished", now) // briefed, worked, idle
	if kind == "codex" {
		r.turn = agents.Turn{ID: "old", Ended: true, Error: "usage_limit_exceeded", Details: "limit",
			Reset: now.Add(time.Hour)}
	} else if _, err := r.a.stoppedCall(wire.StoppedReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "limit",
		Agent: "pj-rev", Role: "reviewer"}, Error: "rate_limit",
		Details: "limit|" + strconv.FormatInt(now.Add(time.Hour).Unix(), 10)}); err != nil {
		t.Fatal(err)
	}
	r.deliver()
	if b := r.p.out.Brief("pj-rev"); b == nil || b.Stop() == nil || r.stops() != 1 || r.finished() != 0 {
		t.Fatalf("precondition: one stop on an open brief, no finished line: %+v, %d stops, %d finished",
			b, r.stops(), r.finished())
	}
	return r
}

// setKind makes pj-rev's pane of r's kind (an event: observed).
func (r *turnRig) setKind() {
	pane := r.a.obs["w:rev"].pane
	pane.Agent = r.kind
	eventNow(r.a, port.Event{Kind: port.EventStatus, Pane: pane.ID, Status: pane.Status, Agent: r.kind, New: pane})
}

// deliver is the line steps of advance's list a turn goes through, in its order (the seen work logged, the role
// turns read, the finished briefs' lines, the deliveries), the rollout's last turn r.turn (Codex).
func (r *turnRig) deliver() {
	f := r.a.activity.(*fakePanes)
	f.turn, f.turned = r.turn, r.kind == "codex" && r.turn.ID != ""
	fx := linerLoop(r.out)
	r.a.logWorked(r.p)
	r.a.roleTurns(context.Background(), r.p)
	r.a.briefsDone(r.p, fx, r.a.opt.Now())
	r.a.deliver(context.Background(), r.p, fx)
}

// status is pj-rev's pane status as herdr reports it.
func (r *turnRig) status(s string) { lineStatus(r.a, "w:rev", s, *r.now) }

// hook is pj-rev's turn request: its Stop hook's (ended), else its UserPromptSubmit's.
func (r *turnRig) hook(ended bool) string {
	reply, err := r.a.turnCall(wire.TurnReq{Envelope: wire.Envelope{Root: r.p.root, Agent: "pj-rev", Role: "reviewer"},
		Ended: ended})
	if err != nil {
		r.t.Fatal(err)
	}
	return reply
}

// facts counts the log's facts of the lines with step whose data contains sub.
func (r *turnRig) facts(step, sub string) int {
	recs, err := event.ReadLog(r.p.root)
	if err != nil {
		r.t.Fatal(err)
	}
	n := 0
	for _, rec := range recs {
		if rec.Task == event.MsgTask && rec.Kind == event.KindFact && rec.Step == step && strings.Contains(string(rec.Data), sub) {
			n++
		}
	}
	return n
}

func (r *turnRig) stops() int { return r.facts(event.StepStopped, `"agent":"pj-rev"`) }

func (r *turnRig) finished() int { return r.facts(event.StepMessage, "pj-rev finished") }

// state is pj-rev's brief as the folds hold it: open, stopped (its turn), followed, worked.
func (r *turnRig) state() string {
	b := r.p.out.Brief("pj-rev")
	if b == nil {
		return "closed"
	}
	s := "open"
	if b.Stop() != nil {
		s += " stopped(" + b.Stop().Turn + ")"
	}
	if b.Followed() {
		s += " followed"
	}
	if b.Worked() {
		s += " worked"
	}
	return s
}

// replayed restarts serve (the log replayed, the pane seen anew) and runs two delivery passes on the same evidence:
// no new line or fact, the same state.
func (r *turnRig) replayed() {
	r.t.Helper()
	state, stops, finished, turned := r.state(), r.stops(), r.finished(), r.facts(event.StepTurned, "")
	r.a, r.p = lineReload(r.t, r.a, r.p, r.now)
	r.setKind()
	r.deliver()
	r.deliver()
	if r.state() != state || r.stops() != stops || r.finished() != finished || r.facts(event.StepTurned, "") != turned {
		r.t.Errorf("after a replay: %s, %d stops, %d finished, %d turned; want %s, %d, %d, %d", r.state(), r.stops(),
			r.finished(), r.facts(event.StepTurned, ""), state, stops, finished, turned)
	}
}

// A Codex role's next turn starts while herdr still says idle → the stop ends, the brief stays open, no
// finished line; that turn's task_complete → the finished line, once.
func TestTurnCodexStartWhileIdle(t *testing.T) {
	t.Parallel()
	r := newTurnRig(t, "codex")
	r.turn = agents.Turn{ID: "new"} // task_started; the pane still idle
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open followed" || r.finished() != 0 || r.facts(event.StepTurned, "") != 1 {
		t.Fatalf("at the start: %s, %d finished, %d turned; want open followed, 0, 1", s, r.finished(),
			r.facts(event.StepTurned, ""))
	}
	r.replayed()
	r.turn = agents.Turn{ID: "new", Ended: true} // task_complete
	r.deliver()
	r.deliver()
	if s := r.state(); s != "closed" || r.finished() != 1 {
		t.Fatalf("at the end: %s, %d finished; want closed, 1", s, r.finished())
	}
	r.replayed()
}

// The resumed turn starts, then hits its limit too → a second stop, the brief open, its wake due after the
// new reset (and not before).
func TestTurnCodexStartThenLimit(t *testing.T) {
	t.Parallel()
	r := newTurnRig(t, "codex")
	r.turn = agents.Turn{ID: "new"}
	r.deliver()
	reset := r.now.Add(2 * time.Hour)
	r.turn = agents.Turn{ID: "new", Ended: true, Error: "usage_limit_exceeded", Details: "limit", Reset: reset}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open stopped(new)" || r.stops() != 2 || r.finished() != 0 {
		t.Fatalf("after the second limit: %s, %d stops, %d finished; want open stopped(new), 2, 0", s, r.stops(),
			r.finished())
	}
	r.replayed()
	*r.now = reset.Add(time.Minute)
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	if n := typedTo(r.out, roleContinue); n != 0 {
		t.Fatalf("woken %d times before the new reset+2m", n)
	}
	*r.now = reset.Add(wakeAfter)
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	if n := typedTo(r.out, roleContinue); n != 1 {
		t.Fatalf("at the new reset+2m: %d wakes, want 1", n)
	}
	r.replayed()
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	if n := typedTo(r.out, roleContinue); n != 1 {
		t.Errorf("after a replay: %d wakes, want 1", n)
	}
}

func typedTo(l *FakeAgents, line string) int {
	n := 0
	for _, c := range l.Lines() {
		if strings.HasSuffix(c, ": "+line) {
			n++
		}
	}
	return n
}

// The control for the Codex turn: the role is seen working first (its start read with it), then idle with the turn's
// end → the finished line once.
func TestTurnCodexWorkingFirst(t *testing.T) {
	t.Parallel()
	r := newTurnRig(t, "codex")
	r.status("working")
	r.turn = agents.Turn{ID: "new"}
	r.deliver()
	if s := r.state(); s != "open followed" || r.finished() != 0 {
		t.Fatalf("working: %s, %d finished; want open followed, 0", s, r.finished())
	}
	r.status("idle")
	r.turn = agents.Turn{ID: "new", Ended: true}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "closed" || r.finished() != 1 {
		t.Fatalf("idle, the turn ended: %s, %d finished; want closed, 1", s, r.finished())
	}
	r.replayed()
}

// A Claude role's start hook was missed (serve down, the request timed out); its work is seen while the
// stop is in force, then its Stop hook → the stop ends and the finished line follows, once.
func TestTurnClaudeMissedStart(t *testing.T) {
	t.Parallel()
	r := newTurnRig(t, "claude")
	r.status("working")
	r.deliver() // the work logged (fact worked); held by the stop
	if s := r.state(); s != "open stopped() worked" || r.finished() != 0 {
		t.Fatalf("working, start missed: %s, %d finished; want open stopped() worked, 0", s, r.finished())
	}
	if reply := r.hook(true); reply != "TURN pj-rev (its brief's turn ended)" {
		t.Fatalf("Stop hook: %q", reply)
	}
	if r.p.out.Brief("pj-rev").Stop() != nil {
		t.Fatal("the stop still in force after the Stop hook")
	}
	r.status("idle")
	r.deliver()
	r.deliver()
	if s := r.state(); s != "closed" || r.finished() != 1 {
		t.Fatalf("after the Stop hook, idle: %s, %d finished; want closed, 1", s, r.finished())
	}
	r.replayed()
}

// The control for the Claude turn: its start hook, then its Stop hook (no status seen between) → the finished line
// once.
func TestTurnClaudeStartThenStop(t *testing.T) {
	t.Parallel()
	r := newTurnRig(t, "claude")
	if reply := r.hook(false); reply != "TURN pj-rev (the stop of its brief ended)" {
		t.Fatalf("start hook: %q", reply)
	}
	r.deliver()
	if s := r.state(); s != "open followed" || r.finished() != 0 {
		t.Fatalf("after the start hook: %s, %d finished; want open followed, 0", s, r.finished())
	}
	r.replayed()
	if reply := r.hook(true); reply != "TURN pj-rev (its brief's turn ended)" {
		t.Fatalf("Stop hook: %q", reply)
	}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "closed" || r.finished() != 1 {
		t.Fatalf("after the Stop hook: %s, %d finished; want closed, 1", s, r.finished())
	}
	r.replayed()
	if reply := r.hook(true); reply != "TURN pj-rev (no stop)" || r.facts(event.StepTurned, "") != 2 {
		t.Errorf("a later Stop hook: %q, %d turned facts; want no stop, 2", reply, r.facts(event.StepTurned, ""))
	}
}

// workedRig is the line core with pj-rev (Claude) briefed (a fresh start's brief) and its work seen: no stop, unlike
// newTurnRig's.
func workedRig(t *testing.T) *turnRig {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: "claude", out: &FakeAgents{}}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	if _, err := r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1", Role: "lead"},
		To: "pj-rev"}); err != nil {
		t.Fatal(err)
	}
	r.status("working")
	r.deliver()
	if s := r.state(); s != "open worked" || r.finished() != 0 {
		t.Fatalf("precondition: briefed, working: %s, %d finished; want open worked, 0", s, r.finished())
	}
	return r
}

// bgHook is pj-rev's turn request, its reply: a Stop hook's (ended) or a UserPromptSubmit's, running: its event
// reported background work still running.
func (r *turnRig) bgHook(ended, running bool) string {
	r.t.Helper()
	reply, err := r.a.turnCall(wire.TurnReq{Envelope: wire.Envelope{Root: r.p.root, Agent: "pj-rev", Role: "reviewer"},
		Ended: ended, Running: running})
	if err != nil {
		r.t.Fatal(err)
	}
	return reply
}

// holds is the log's running-work hold facts of pj-rev's brief; holdsOn the ones that set it.
func (r *turnRig) holds() int   { return r.facts(event.StepHold, `"to":"pj-rev"`) }
func (r *turnRig) holdsOn() int { return r.facts(event.StepHold, `"on":true`) }

// restart is an orderly restart of serve (the log replayed, the pane seen anew, idle) and two delivery passes.
func (r *turnRig) restart() {
	r.t.Helper()
	r.a, r.p = lineReload(r.t, r.a, r.p, r.now)
	r.setKind()
	r.deliver()
	r.deliver()
}

// A role agent's Stop hook that reports running background work (a subagent, a background task) keeps its worked
// brief open though its pane is idle, obor status showing it held (working while its pane works); a later stop with
// none running ends that and the finished line follows, once. Its next turn's start (a subagent's report, a prompt)
// ends the hold by following the turn: no finished line until that turn's stop, which holds it again if work still
// runs. A confirmed start of the agent ends the hold. A gone agent ends the brief with the mark set; a stop with
// nothing running finishes it as before.
func TestBriefWaitsForRunningBackgroundWork(t *testing.T) {
	t.Parallel()
	worked := workedRig
	hook := func(r *turnRig, ended, running bool) { r.t.Helper(); r.bgHook(ended, running) }
	stage := func(r *turnRig) string {
		bs := r.a.Status().Project.Briefs
		if len(bs) != 1 {
			r.t.Fatalf("want one open brief, got %+v", bs)
		}
		return bs[0].Stage
	}
	// held: the Stop hook reports running work, the pane goes idle, two passes: the brief stays open, held.
	held := func(t *testing.T) *turnRig {
		r := worked(t)
		hook(r, true, true)
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Running {
			t.Fatalf("precondition: the stop's running work marks the brief: %+v", b)
		}
		r.status("idle")
		r.deliver()
		r.deliver()
		if s := r.state(); s != "open worked" || r.finished() != 0 {
			t.Fatalf("idle, the last stop's work running: %s, %d finished; want open worked, 0", s, r.finished())
		}
		if got := stage(r); got != wire.BriefHeld {
			t.Fatalf("idle, the last stop's work running: stage %q, want %q", got, wire.BriefHeld)
		}
		return r
	}

	t.Run("held, its pane working: the stage is working", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		r.status("working")
		if got := stage(r); got != wire.BriefWorking {
			t.Errorf("held, its pane working: stage %q, want %q", got, wire.BriefWorking)
		}
	})
	t.Run("a later stop with none running", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		hook(r, true, false)
		r.deliver()
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Errorf("a stop with none running: %s, %d finished; want closed, 1", s, r.finished())
		}
	})
	t.Run("the next turn's start", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		if reply := r.bgHook(false, false); reply != "TURN pj-rev (the hold of its brief ended: the brief follows the turn)" {
			t.Errorf("the next prompt's reply %q; want the hold ended", reply)
		}
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running || r.holds() != 1 {
			t.Fatalf("the next prompt: %+v, %d hold facts; want the brief open, unmarked, no hold fact of its own", b,
				r.holds())
		}
		r.deliver()
		r.deliver()
		if s := r.state(); s != "open followed" || r.finished() != 0 {
			t.Fatalf("the next prompt, the pane idle: %s, %d finished; want open followed, 0", s, r.finished())
		}
		hook(r, true, true) // that turn's stop reports running work again: held again
		r.deliver()
		r.deliver()
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Running || r.holdsOn() != 2 || r.finished() != 0 {
			t.Fatalf("that turn's stop, work running: %+v, %d holds set, %d finished; want held again, 2, 0", b,
				r.holdsOn(), r.finished())
		}
		hook(r, true, false)
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Errorf("a stop with none running after the followed turn: %s, %d finished; want closed, 1", s,
				r.finished())
		}
	})
	t.Run("a confirmed start of its agent", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		if reply, err := r.a.startedCall(*wire.StartedRequest(r.p.root, "pj-rev")); err != nil ||
			reply != "STARTED pj-rev" {
			t.Fatalf("the start: %q, %v", reply, err)
		}
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running || r.holds() != 2 || r.holdsOn() != 1 {
			t.Fatalf("after the start: %+v, %d hold facts, %d set; want unmarked, 2, 1", b, r.holds(), r.holdsOn())
		}
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Errorf("a started agent, its pane idle: %s, %d finished; want closed, 1", s, r.finished())
		}
		if _, err := r.a.startedCall(*wire.StartedRequest(r.p.root, "pj-rev")); err != nil || r.holds() != 2 {
			t.Errorf("a start with no held brief: %v, %d hold facts; want none recorded, 2", err, r.holds())
		}
	})
	t.Run("its agent gone", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		pane := r.a.obs["w:rev"].pane
		pane.Agent, pane.Status = "", ""
		eventNow(r.a, port.Event{Kind: port.EventStatus, Pane: pane.ID, New: pane})
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Errorf("its agent at its shell, the mark set: %s, %d finished; want closed, 1", s, r.finished())
		}
	})
	t.Run("no running work", func(t *testing.T) {
		t.Parallel()
		r := worked(t)
		hook(r, true, false)
		r.status("idle")
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Errorf("a stop with nothing running, idle: %s, %d finished; want closed, 1", s, r.finished())
		}
	})
}

// The running-work hold is the outbox's own fact (hold), so an orderly restart keeps it: a stop that reported running
// work, then a restart, and the idle pane still finishes no brief; a later stop with none running, logged before the
// restart, leaves it cleared; the next turn's start, logged before the restart, leaves it cleared and the brief
// following that turn, not done. A new brief starts without a hold, and an older brief's hold does not mark it.
func TestRunningHoldSurvivesRestart(t *testing.T) {
	t.Parallel()
	// setHeld: the stop reports running work, the pane idle (two passes: open, working).
	setHeld := func(t *testing.T) *turnRig {
		r := workedRig(t)
		r.bgHook(true, true)
		r.status("idle")
		r.deliver()
		r.deliver()
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Running || r.finished() != 0 || r.holds() != 1 {
			t.Fatalf("precondition: running stop: brief %+v, %d finished, %d hold facts; want marked, 0, 1", b,
				r.finished(), r.holds())
		}
		return r
	}
	done := func(t *testing.T, r *turnRig, holds int) {
		t.Helper()
		if b := r.p.out.Brief("pj-rev"); b != nil && b.Running {
			t.Errorf("after the restart the brief is still held: %+v", b)
		}
		if s := r.state(); s != "closed" || r.finished() != 1 || r.holds() != holds {
			t.Errorf("after the restart: %s, %d finished, %d hold facts; want closed, 1, %d", s, r.finished(), r.holds(), holds)
		}
	}

	t.Run("a running stop, a restart: the brief is not done", func(t *testing.T) {
		t.Parallel()
		r := setHeld(t)
		r.restart()
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Running {
			t.Fatalf("after the restart the hold is gone: %+v", b)
		}
		if s := r.state(); s != "open worked" || r.finished() != 0 || r.holds() != 1 {
			t.Errorf("after the restart: %s, %d finished, %d hold facts; want open worked, 0, 1", s, r.finished(), r.holds())
		}
		r.bgHook(true, false) // the work ended: the restart's brief ends as one that never restarted
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Errorf("a stop with none running after the restart: %s, %d finished; want closed, 1", s, r.finished())
		}
	})
	t.Run("a running stop, a clearing stop, a restart: done", func(t *testing.T) {
		t.Parallel()
		r := setHeld(t)
		r.bgHook(true, false)
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running || r.holds() != 2 {
			t.Fatalf("precondition: the clearing stop: %+v, %d hold facts; want unmarked, 2", b, r.holds())
		}
		r.restart()
		done(t, r, 2)
	})
	t.Run("a running stop, a turn start, a restart: followed, not done", func(t *testing.T) {
		t.Parallel()
		r := setHeld(t)
		r.bgHook(false, false)
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running || r.holds() != 1 {
			t.Fatalf("precondition: the turn's start: %+v, %d hold facts; want unmarked, 1", b, r.holds())
		}
		r.restart()
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running {
			t.Errorf("after the restart the brief is held again: %+v", b)
		}
		if s := r.state(); s != "open followed" || r.finished() != 0 || r.holds() != 1 {
			t.Errorf("after the restart: %s, %d finished, %d hold facts; want open followed, 0, 1", s, r.finished(),
				r.holds())
		}
	})
	t.Run("a new brief starts without the hold", func(t *testing.T) {
		t.Parallel()
		r := setHeld(t)
		if _, err := r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b2", Role: "lead"},
			To: "pj-rev", Text: "again"}); err != nil {
			t.Fatal(err)
		}
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running {
			t.Fatalf("the newer brief starts held: %+v", b)
		}
		r.restart()
		if b := r.p.out.Brief("pj-rev"); b == nil || b.Running {
			t.Errorf("after the restart the older brief's hold marks the newer brief: %+v", b)
		}
	})
}

// A hold comes from either source of a Stop event's running work, each through its hook (agy's transport turns
// fullyIdle false into one running background task, Claude's own background_tasks run as they are), and survives a
// restart.
func TestRunningHoldFromEachSourceSurvivesRestart(t *testing.T) {
	t.Parallel()
	// agyStop is agy's Stop event through its transport: the Claude-shaped event obor's stop hook gets.
	agyStop := func(t *testing.T) []byte {
		var got []byte
		run := func(name string, event []byte) ([]byte, []byte, int, error) {
			if name == "stop" {
				got = event
			}
			return nil, nil, 0, nil
		}
		in := `{"hookEventName":"Stop","conversationId":"c1","cwd":"/p","terminationReason":"NO_TOOL_CALL","fullyIdle":false}`
		agykind.Hook([]byte(in), "/p", run, func(string) bool { return true }, io.Discard)
		if got == nil {
			t.Fatal("agy's transport ran no stop hook")
		}
		return got
	}
	// running is guard.Turn's reading of such an event: a running background task.
	running := func(t *testing.T, ev []byte) bool {
		var e struct {
			Tasks []struct {
				Status string `json:"status"`
			} `json:"background_tasks"`
		}
		if err := json.Unmarshal(ev, &e); err != nil {
			t.Fatal(err)
		}
		for _, bt := range e.Tasks {
			if bt.Status == "running" {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		name  string
		event func(t *testing.T) []byte
	}{
		{"agy's fullyIdle false", agyStop},
		{"Claude's running background task", func(*testing.T) []byte {
			return []byte(`{"hook_event_name":"Stop","background_tasks":[{"status":"completed"},{"status":"running"}]}`)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ev := c.event(t)
			if !running(t, ev) {
				t.Fatalf("precondition: the event %s reports no running work", ev)
			}
			r := workedRig(t)
			r.bgHook(true, running(t, ev))
			r.status("idle")
			r.restart()
			if b := r.p.out.Brief("pj-rev"); b == nil || !b.Running {
				t.Fatalf("after the restart the hold is gone: %+v", b)
			}
			if s := r.state(); s != "open worked" || r.finished() != 0 {
				t.Errorf("after the restart: %s, %d finished; want open worked, 0", s, r.finished())
			}
		})
	}
}

// A hold fact is recorded on a change only: a repeated running stop, a stop with none running and a turn's start with
// no hold set add none.
func TestRunningHoldFactOnlyOnAChange(t *testing.T) {
	t.Parallel()
	r := workedRig(t)
	r.bgHook(true, false)
	r.bgHook(false, false)
	if n := r.holds(); n != 0 {
		t.Fatalf("with no hold set, a clearing stop and a turn's start recorded %d hold facts; want 0", n)
	}
	r.bgHook(true, true)
	r.bgHook(true, true)
	if n := r.holds(); n != 1 {
		t.Fatalf("a running stop, repeated: %d hold facts; want 1", n)
	}
	r.bgHook(true, false)
	r.bgHook(true, false)
	r.bgHook(false, false)
	if n := r.holds(); n != 2 {
		t.Errorf("a clearing stop, repeated, and a turn's start: %d hold facts in all; want 2 (set, clear)", n)
	}
}

// A held brief whose pane sits identified and ready for 5 minutes with no new turn lines the lead once, keyed by
// its hold fact (a second pass and a restart line none), the brief staying open; a new turn before the 5 minutes
// lines none. The finished line still comes when the hold ends.
func TestBriefHeldIdleLine(t *testing.T) {
	t.Parallel()
	held := func(t *testing.T) *turnRig {
		r := workedRig(t)
		r.bgHook(true, true)
		if b := r.p.out.Brief("pj-rev"); b == nil || !b.Running {
			t.Fatalf("precondition: the stop's running work marks the brief: %+v", b)
		}
		r.status("idle")
		r.deliver()
		r.deliver()
		if n := r.facts(event.StepMessage, "is idle, its brief still open"); n != 0 || r.finished() != 0 {
			t.Fatalf("precondition: held and idle just now: %d held lines, %d finished; want 0, 0", n, r.finished())
		}
		return r
	}
	heldLines := func(r *turnRig) int {
		return r.facts(event.StepMessage, "is idle, its brief still open")
	}

	t.Run("held and idle 5 minutes: one line, none repeated, finished when the hold ends", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		*r.now = (*r.now).Add(briefHeldAfter)
		r.deliver()
		if n := heldLines(r); n != 1 {
			t.Fatalf("held and idle 5 minutes: %d held lines; want 1", n)
		}
		recs, err := event.ReadLog(r.p.root)
		if err != nil {
			t.Fatal(err)
		}
		line := ""
		for _, rec := range recs {
			if rec.Kind == event.KindFact && rec.Step == event.StepMessage {
				var m event.Message
				if json.Unmarshal(rec.Data, &m) == nil && strings.Contains(m.Line, "is idle") {
					line = m.Line
				}
			}
		}
		if want := "[obor] pj-rev is idle, its brief still open: it reported background work running (obor read pj-rev)"; line != want {
			t.Fatalf("the held line %q; want %q", line, want)
		}
		if s := r.state(); s != "open worked" || r.finished() != 0 {
			t.Fatalf("after the held line: %s, %d finished; want the brief open, 0", s, r.finished())
		}
		r.deliver()
		r.restart()
		if n := heldLines(r); n != 1 {
			t.Fatalf("a second pass and a restart: %d held lines; want 1", n)
		}
		*r.now = (*r.now).Add(briefHeldAfter) // the restart's own passes started the count: past it again, still one line
		r.deliver()
		if n := heldLines(r); n != 1 {
			t.Fatalf("a restart and 5 more minutes held: %d held lines; want 1 (its did key, not the restarted count)", n)
		}
		r.bgHook(true, false) // the hold ends: the finished line as before
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 || heldLines(r) != 1 {
			t.Errorf("the hold ended after the line: %s, %d finished, %d held lines; want closed, 1, 1", s,
				r.finished(), heldLines(r))
		}
	})
	t.Run("a new hold between passes gets five minutes", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		first := r.p.out.Brief("pj-rev").HoldSeq()
		*r.now = r.now.Add(briefHeldAfter - time.Second)
		r.bgHook(false, false)
		r.bgHook(true, true)
		if seq := r.p.out.Brief("pj-rev").HoldSeq(); first == 0 || seq <= first {
			t.Fatalf("want a new hold after %d, got %d", first, seq)
		}
		*r.now = r.now.Add(time.Second)
		r.deliver()
		if n := heldLines(r); n != 0 {
			t.Fatalf("first pass of the new hold: %d held lines; want 0", n)
		}
		*r.now = r.now.Add(briefHeldAfter)
		r.deliver()
		if n := heldLines(r); n != 1 {
			t.Fatalf("new hold after five minutes: %d held lines; want 1", n)
		}
	})
	t.Run("a new turn before 5 minutes: no line", func(t *testing.T) {
		t.Parallel()
		r := held(t)
		*r.now = (*r.now).Add(4 * time.Minute)
		if reply := r.bgHook(false, false); reply != "TURN pj-rev (the hold of its brief ended: the brief follows the turn)" {
			t.Fatalf("the new turn's reply %q; want the hold ended", reply)
		}
		r.deliver()
		*r.now = (*r.now).Add(10 * time.Minute)
		r.deliver()
		r.deliver()
		if n := heldLines(r); n != 0 || r.finished() != 0 {
			t.Fatalf("a new turn first: %d held lines, %d finished; want 0, 0", n, r.finished())
		}
		if s := r.state(); s != "open followed" {
			t.Errorf("a new turn first: %s; want open followed", s)
		}
	})
}

// An aborted turn after the stop, its work seen → finished; a turn that ends on a new error at once → a new stop.
func TestTurnCodexAbortedAndNewError(t *testing.T) {
	t.Parallel()
	t.Run("aborted after work", func(t *testing.T) {
		t.Parallel()
		r := newTurnRig(t, "codex")
		r.status("working")
		r.status("idle")
		r.turn = agents.Turn{ID: "new", Ended: true} // turn_aborted
		r.deliver()
		if s := r.state(); s != "closed" || r.finished() != 1 {
			t.Fatalf("aborted: %s, %d finished; want closed, 1", s, r.finished())
		}
		r.replayed()
	})
	t.Run("new error at once", func(t *testing.T) {
		t.Parallel()
		r := newTurnRig(t, "codex")
		r.turn = agents.Turn{ID: "new", Ended: true, Error: "usage_limit_exceeded", Details: "again",
			Reset: r.now.Add(3 * time.Hour)}
		r.deliver()
		if s := r.state(); s != "open stopped(new)" || r.stops() != 2 || r.finished() != 0 {
			t.Fatalf("new error: %s, %d stops, %d finished; want open stopped(new), 2, 0", s, r.stops(), r.finished())
		}
		r.replayed()
	})
}

// newBriefRig is the line core with a Codex pj-rev briefed and never seen working: by a start that carried the brief
// (typed false: a review's, the brief recorded once the start returned), else by a line typed into its idle pane (the
// line delivered on the first pass), its rollout's last turn prior at that delivery (none: unreadable).
func newBriefRig(t *testing.T, typed bool, prior agents.Turn) *turnRig {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: "codex", out: &FakeAgents{}, turn: prior}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	var err error
	if typed {
		_, err = r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1", Role: "lead"},
			To: "pj-rev", Text: "verify finding 1"})
	} else {
		_, err = r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1", Role: "lead"},
			To: "pj-rev"})
	}
	if err != nil {
		t.Fatal(err)
	}
	r.deliver()
	b := r.p.out.Brief("pj-rev")
	if b == nil || b.Worked() || b.Stop() != nil || r.stops() != 0 || r.finished() != 0 {
		t.Fatalf("precondition: an open brief, no work seen, no stop, no finished line: %+v, %d stops, %d finished",
			b, r.stops(), r.finished())
	}
	if q := r.p.out.Line(b.Seq()); typed && q != nil {
		t.Fatalf("precondition: the brief's line delivered, still %v", q.State())
	}
	return r
}

// leadTold counts the texts sent to the lead's pane that hold sub.
func (r *turnRig) leadTold(sub string) int {
	n := 0
	for _, s := range r.out.Texts() {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

// The incident: a Codex reviewer started on its brief, its first turn ended 2 s later on the usage limit, before
// the start returned and the brief was recorded (0.3 s before its time), never sampled working → fact stopped with
// the brief (call id turn.<id>), the brief open and stopped, no finished line, the lead's line, and the wake due at
// the reset the message names ("try again at Dec 10th, 2026 9:00 AM": the kind's read, no reset from the rollout).
// More passes and a replay record nothing more.
func TestTurnCodexBriefLimitUnseen(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, false, agents.Turn{})
	msg := "You’ve hit your usage limit. Upgrade to Pro or try again at Dec 10th, 2026 9:00 AM."
	r.turn = agents.Turn{ID: "t1", Ended: true, Error: "usage_limit_exceeded", Details: msg}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open stopped(t1)" || r.stops() != 1 || r.finished() != 0 {
		t.Fatalf("after the failed turn: %s, %d stops, %d finished; want open stopped(t1), 1, 0", s, r.stops(),
			r.finished())
	}
	seq := strconv.FormatInt(r.p.out.Brief("pj-rev").Seq(), 10)
	if n := r.facts(event.StepStopped, `"brief":`+seq); n != 1 {
		t.Errorf("stopped facts with the brief %s: %d, want 1", seq, n)
	}
	if n := r.facts(event.StepStopped, `"call":"turn.t1"`); n != 1 {
		t.Errorf("stopped facts of call turn.t1: %d, want 1", n)
	}
	if n := r.leadTold("[obor] pj-rev stopped: usage_limit_exceeded"); n != 1 {
		t.Errorf("the lead's stopped line sent %d times, want 1: %q", n, r.out.Texts())
	}
	reset := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if s := r.p.out.Brief("pj-rev").Stop(); s.Reset != reset.Unix() {
		t.Errorf("the stop's reset = %v, want the message's %v", time.Unix(s.Reset, 0).UTC(), reset)
	}
	r.replayed()
	*r.now = reset.Add(wakeAfter - time.Second)
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	if n := typedTo(r.out, roleContinue); n != 0 {
		t.Fatalf("woken %d times before the reset+2m", n)
	}
	*r.now = reset.Add(wakeAfter)
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	if n := typedTo(r.out, roleContinue); n != 1 {
		t.Errorf("at the reset+2m: %d wakes, want 1", n)
	}
}

// The same unseen turn on another error ends the brief with the lead's line: no finished line, once.
func TestTurnCodexBriefErrorUnseen(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, false, agents.Turn{})
	r.turn = agents.Turn{ID: "t1", Ended: true, Error: "http_connection_failed", Details: "502"}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "closed" || r.stops() != 1 || r.finished() != 0 {
		t.Fatalf("after the failed turn: %s, %d stops, %d finished; want closed, 1, 0", s, r.stops(), r.finished())
	}
	if n := r.facts(event.StepStopped, `"ends":"pj-rev"`); n != 1 {
		t.Errorf("stopped facts ending the brief: %d, want 1", n)
	}
	if n := r.leadTold("[obor] pj-rev stopped: http_connection_failed (502)"); n != 1 {
		t.Errorf("the lead's stopped line sent %d times, want 1: %q", n, r.out.Texts())
	}
	r.replayed()
	if r.stops() != 1 || r.finished() != 0 {
		t.Errorf("after a replay: %d stops, %d finished; want 1, 0", r.stops(), r.finished())
	}
}

// briefIntents counts the log's delivery intents of pj-rev's brief line whose data holds sub.
func (r *turnRig) briefIntents(sub string) int {
	r.t.Helper()
	b := r.p.out.Brief("pj-rev")
	if b == nil {
		r.t.Fatal("no brief open for pj-rev")
	}
	recs, err := event.ReadLog(r.p.root)
	if err != nil {
		r.t.Fatal(err)
	}
	n := 0
	for _, rec := range recs {
		if rec.Task == event.MsgTask && rec.Kind == event.KindIntent &&
			rec.Step == outbox.StepDeliver+strconv.FormatInt(b.Seq(), 10) && strings.Contains(string(rec.Data), sub) {
			n++
		}
	}
	return n
}

// earlierTurn is pj-rev's previous turn as its rollout records it when the brief's line goes out: ended 10 s before
// on errText (the line waited for idle, then went out; the log's whole seconds cannot tell the two apart).
func earlierTurn(errText, details string, reset time.Time) agents.Turn {
	return agents.Turn{ID: "old", Ended: true, Error: errText, Details: details, Reset: reset}
}

// ownLimit is the brief's own turn after the line, ended on a usage limit resetting at reset: one stop on the open
// brief (its turn's, call turn.t1) with that reset, and after a replay the same.
func (r *turnRig) ownLimit(reset time.Time) {
	r.t.Helper()
	r.turn = agents.Turn{ID: "t1", Ended: true, Error: "usage_limit_exceeded", Details: "limit", Reset: reset}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open stopped(t1)" || r.stops() != 1 || r.facts(event.StepStopped, `"call":"turn.t1"`) != 1 {
		r.t.Fatalf("the brief's own failed turn: %s, %d stops; want open stopped(t1), 1 of call turn.t1", s, r.stops())
	}
	if got := r.p.out.Brief("pj-rev").Stop().Reset; got != reset.Unix() {
		r.t.Errorf("the stop's reset = %v, want its own turn's %v", time.Unix(got, 0).UTC(), reset)
	}
	r.replayed()
}

// RV-379's first probe: a brief typed right after its agent's previous turn failed on another error (10 s before)
// → its delivery records that turn's id, and the turn is none of the brief's: no stop, the brief open and unstopped,
// no line to the lead, and the same after a replay (the id folds back). The brief's own turn then fails on a usage
// limit → one stop on the brief with its reset.
func TestRV379EarlierTurnWithinMinute(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, true, earlierTurn("http_connection_failed", "502", time.Time{}))
	if n := r.briefIntents(`"turn":"old"`); n != 1 {
		t.Fatalf("precondition: the brief's delivery intents naming the turn before: %d, want 1", n)
	}
	*r.now = r.now.Add(10 * time.Second)
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open" || r.stops() != 0 || r.finished() != 0 || r.leadTold("pj-rev stopped") != 0 {
		t.Fatalf("the earlier turn: %s, %d stops, %d finished, %d stopped lines; want open, 0, 0, 0", s, r.stops(),
			r.finished(), r.leadTold("pj-rev stopped"))
	}
	r.replayed()
	r.ownLimit(r.now.Add(2 * time.Hour))
}

// RV-379's second probe: the previous turn failed on a usage limit 10 s before the line → no stop: the brief open and
// unstopped, no wake at that turn's reset, the same after a replay. The brief's own turn on a limit → one stop with its
// own reset, not the earlier one's.
func TestRV379EarlierLimitWithinMinute(t *testing.T) {
	t.Parallel()
	old := time.Date(2026, 10, 30, 13, 0, 0, 0, time.UTC)
	r := newBriefRig(t, true, earlierTurn("usage_limit_exceeded", "limit", old))
	if n := r.briefIntents(`"turn":"old"`); n != 1 {
		t.Fatalf("precondition: the brief's delivery intents naming the turn before: %d, want 1", n)
	}
	*r.now = r.now.Add(10 * time.Second)
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open" || r.stops() != 0 || r.finished() != 0 {
		t.Fatalf("the earlier limit: %s, %d stops, %d finished; want open, 0, 0", s, r.stops(), r.finished())
	}
	r.replayed()
	at := *r.now
	*r.now = old.Add(wakeAfter)
	r.a.roleWakes(context.Background(), r.p, linerLoop(r.out))
	if n := typedTo(r.out, roleContinue); n != 0 {
		t.Fatalf("woken %d times at the earlier turn's reset", n)
	}
	*r.now = at
	r.ownLimit(old.Add(3 * time.Hour))
}

// newRefusedBriefRig is a typed brief rig whose first delivery is refused before a byte is typed: the previous
// turn prior (ended on an error) is read for that attempt, no byte goes out, and the line stays queued.
func newRefusedBriefRig(t *testing.T, prior agents.Turn) *turnRig {
	t.Helper()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: "codex", out: &FakeAgents{OnPrompt: refusePrompt}, turn: prior}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	if _, err := r.a.briefCall(wire.BriefReq{Envelope: wire.Envelope{Root: r.p.root, CallID: "b1", Role: "lead"},
		To: "pj-rev", Text: "verify finding 1"}); err != nil {
		t.Fatal(err)
	}
	r.deliver() // refused before typing
	b := r.p.out.Brief("pj-rev")
	if b == nil || b.Worked() || b.Stop() != nil || r.stops() != 0 || r.finished() != 0 {
		t.Fatalf("precondition: an open brief, no work seen, no stop, no finished line: %+v, %d stops, %d finished",
			b, r.stops(), r.finished())
	}
	if q := r.p.out.Line(b.Seq()); q == nil {
		t.Fatal("precondition: the brief's line still queued after the refusal")
	}
	if ps := r.out.Prompts(); len(ps) != 1 || ps[0].Began {
		t.Fatalf("precondition: one prompt, refused before a byte: %+v", ps)
	}
	if n := r.briefIntents(`"turn":"old"`); n != 1 {
		t.Fatalf("precondition: one delivery intent naming the turn before: %d, want 1", n)
	}
	return r
}

// RV-379's retry probe: the previous turn ended, the brief's first delivery is refused before typing, a retry
// reuses that delivery intent (no fresh intent) and types the line, then the brief's own unseen turn fails on a
// usage limit → one stop on the brief with its own reset; the turn before still owns no stop. The same after a
// serve restart between the refusal and the retry (the replay keeps the turn-before id).
func TestRV379VerifyRetryFastFailure(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		restart bool
	}{
		{"retry after a refusal", false},
		{"retry after a refusal and a restart", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			oldReset := time.Date(2026, 10, 30, 13, 0, 0, 0, time.UTC)
			r := newRefusedBriefRig(t, earlierTurn("usage_limit_exceeded", "limit", oldReset))
			if b := r.p.out.Brief("pj-rev"); b == nil || !b.Prior("old") || b.Owns("old") || !b.Owns("t1") {
				t.Fatalf("after the refusal: prior(old)=%v owns(old)=%v owns(t1)=%v; want true, false, true",
					b != nil && b.Prior("old"), b != nil && b.Owns("old"), b != nil && b.Owns("t1"))
			}
			if c.restart {
				r.a, r.p = lineReload(t, r.a, r.p, r.now)
				r.setKind()
				b := r.p.out.Brief("pj-rev")
				if b == nil || !b.Prior("old") || b.Owns("old") || !b.Owns("t1") {
					t.Fatalf("after a restart: prior(old)=%v owns(old)=%v owns(t1)=%v; want true, false, true",
						b != nil && b.Prior("old"), b != nil && b.Owns("old"), b != nil && b.Owns("t1"))
				}
				if q := r.p.out.Line(b.Seq()); q == nil {
					t.Fatal("precondition: the refused line still queued after a restart")
				}
				if n := r.briefIntents(`"turn":"old"`); n != 1 {
					t.Fatalf("precondition: one delivery intent naming the turn before after a restart: %d, want 1", n)
				}
			}
			r.out.OnPrompt = nil
			r.deliver() // the retry: the intent is reused, the line typed
			b := r.p.out.Brief("pj-rev")
			if b == nil {
				t.Fatal("the brief closed on the retry")
			}
			if q := r.p.out.Line(b.Seq()); q != nil {
				t.Fatalf("the retry did not deliver the line: still %v", q.State())
			}
			if ps := r.out.Prompts(); len(ps) != 2 || ps[0].Began || !ps[1].Began {
				t.Fatalf("prompts: %+v; want one refused before a byte, then one typed", ps)
			}
			if n := r.briefIntents(`"turn":"old"`); n != 1 {
				t.Fatalf("delivery intents naming the turn before: %d, want 1 (the retry reuses the intent)", n)
			}
			*r.now = r.now.Add(10 * time.Second)
			r.deliver()
			r.deliver()
			if s := r.state(); s != "open" || r.stops() != 0 || r.finished() != 0 || r.leadTold("pj-rev stopped") != 0 {
				t.Fatalf("the earlier turn: %s, %d stops, %d finished, %d stopped lines; want open, 0, 0, 0", s,
					r.stops(), r.finished(), r.leadTold("pj-rev stopped"))
			}
			if n := r.facts(event.StepStopped, `"call":"turn.old"`); n != 0 {
				t.Fatalf("stopped facts of the earlier turn: %d, want 0 (owned by nobody)", n)
			}
			r.ownLimit(oldReset.Add(3 * time.Hour))
			if b := r.p.out.Brief("pj-rev"); b == nil || !b.Prior("old") || b.Owns("old") || !b.Owns("t1") {
				t.Fatalf("after the brief's own failure: prior(old)=%v owns(old)=%v owns(t1)=%v; want true, false, true",
					b != nil && b.Prior("old"), b != nil && b.Owns("old"), b != nil && b.Owns("t1"))
			}
			if r.stops() != 1 || r.finished() != 0 {
				t.Errorf("counts: %d stops, %d finished; want 1, 0", r.stops(), r.finished())
			}
		})
	}
}

// The turn read before the line is never the brief's, even with the brief's work seen: the pane works and goes idle
// while its rollout still ends on that failed turn → no stop.
func TestTurnCodexBriefEarlierTurnWorked(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, true, earlierTurn("usage_limit_exceeded", "limit", time.Time{}))
	r.status("working")
	r.deliver()
	if b := r.p.out.Brief("pj-rev"); b == nil || !b.Worked() {
		t.Fatalf("precondition: the brief's work seen: %+v", b)
	}
	r.status("idle")
	r.deliver()
	r.deliver()
	if r.stops() != 0 || r.leadTold("pj-rev stopped") != 0 {
		t.Errorf("the earlier turn after the brief's work: %s, %d stops; want none", r.state(), r.stops())
	}
}

// A brief typed while its rollout's last turn is still running (task_started, the pane idle) records no turn: the line
// may land in that turn (Codex takes typed input into a running turn), so its error end after the brief's work is seen
// → the stop.
func TestTurnCodexBriefRunningAtDelivery(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, true, agents.Turn{ID: "t1"})
	if n := r.briefIntents(""); n != 1 || r.briefIntents(`"turn"`) != 0 {
		t.Fatalf("precondition: one delivery intent of the brief, no turn named: %d, %d", n, r.briefIntents(`"turn"`))
	}
	r.status("working")
	r.deliver()
	r.turn = agents.Turn{ID: "t1", Ended: true, Error: "usage_limit_exceeded", Details: "limit"}
	r.status("idle")
	r.deliver()
	if s := r.state(); s != "open stopped(t1)" || r.stops() != 1 {
		t.Errorf("the running turn's error end after the brief's work: %s, %d stops; want open stopped(t1), 1", s,
			r.stops())
	}
}

// A brief typed while its rollout cannot be read records no turn before it: a bare error end read after is no turn of
// the brief (no identity, no work seen: no stop, the brief open); a turn whose start is seen working after the line,
// then its error end → the stop.
func TestTurnCodexBriefUnreadAtDelivery(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, true, agents.Turn{})
	if n := r.briefIntents(""); n != 1 || r.briefIntents(`"turn"`) != 0 {
		t.Fatalf("precondition: one delivery intent of the brief, no turn named: %d, %d", n, r.briefIntents(`"turn"`))
	}
	r.turn = agents.Turn{ID: "t1", Ended: true, Error: "usage_limit_exceeded", Details: "limit"}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open" || r.stops() != 0 {
		t.Fatalf("a bare error end: %s, %d stops; want open, 0", s, r.stops())
	}
	r.replayed()
	r.turn = agents.Turn{ID: "t2"}
	r.status("working")
	r.deliver()
	r.turn = agents.Turn{ID: "t2", Ended: true, Error: "usage_limit_exceeded", Details: "limit"}
	r.status("idle")
	r.deliver()
	if s := r.state(); s != "open stopped(t2)" || r.stops() != 1 {
		t.Errorf("a turn started after the line, then its error end: %s, %d stops; want open stopped(t2), 1", s, r.stops())
	}
}

// A brief's line still queued (its pane busy) is not out: a failed turn read then is no turn of the brief.
func TestTurnCodexBriefQueuedLine(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	r := &turnRig{t: t, now: &now, kind: "codex", out: &FakeAgents{}}
	r.a, r.p = lineApp(t, lineRoot(t), r.now)
	r.setKind()
	queueLine(t, r.a, r.p, "brief", now)
	b := r.p.out.Brief("pj-rev")
	if q := r.p.out.Line(b.Seq()); q == nil {
		t.Fatal("precondition: the brief's line queued")
	}
	r.turn = agents.Turn{ID: "t0", Ended: true, Error: "usage_limit_exceeded", Details: "limit"}
	f := r.a.activity.(*fakePanes)
	f.turn, f.turned = r.turn, true
	r.a.roleTurns(context.Background(), r.p)
	if r.stops() != 0 || r.p.out.Brief("pj-rev").Stop() != nil {
		t.Errorf("a turn read with the line queued: %d stops, want 0", r.stops())
	}
}

// A turn that ended at once with no error, never seen working, finishes nothing: the brief stays open with no
// finished line and no fact (seen work arms the finish; an unseen clean turn is not read as the brief's work).
func TestTurnCodexBriefCleanUnseen(t *testing.T) {
	t.Parallel()
	r := newBriefRig(t, false, agents.Turn{})
	r.turn = agents.Turn{ID: "t1", Ended: true}
	r.deliver()
	r.deliver()
	if s := r.state(); s != "open" || r.stops() != 0 || r.finished() != 0 || r.facts(event.StepTurned, "") != 0 {
		t.Errorf("after the clean turn: %s, %d stops, %d finished, %d turned; want open, 0, 0, 0", s, r.stops(),
			r.finished(), r.facts(event.StepTurned, ""))
	}
}

// Workers have no brief: their hooks' start and end of the resumed turn each end the stop (fact resumed); a Codex
// worker's rollout the same, by its next turn's start or its end, and that check goes on to judge. No brief is made or
// read.
func TestTurnWorkerPhases(t *testing.T) {
	t.Parallel()
	for _, ended := range []bool{false, true} {
		name := map[bool]string{false: "start", true: "end"}[ended]
		t.Run("hook "+name, func(t *testing.T) {
			t.Parallel()
			h, _, _, _ := promptRig(t, true)
			addRecord(t, h, "T-1", event.StepWork, event.KindIntent, promptData{Agent: "pj-l-01", Job: "T-1/1/work"})
			h.connect()
			if _, err := h.a.stoppedCall(wire.StoppedReq{Envelope: wire.Envelope{Root: h.root, CallID: "limit",
				Agent: "pj-l-01", Role: "worker"}, Lane: "L-01", Error: "rate_limit", Details: "429"}); err != nil {
				t.Fatal(err)
			}
			p := h.proj()
			if !p.stops("T-1") {
				t.Fatal("precondition: T-1 stopped")
			}
			reply, err := h.a.turnCall(wire.TurnReq{Envelope: wire.Envelope{Root: h.root, Agent: "pj-l-01",
				Role: "worker"}, Lane: "L-01", Ended: ended})
			if err != nil || reply != "TURN pj-l-01 (the stop of T-1 ended)" || p.stops("T-1") || p.briefCount() != 0 {
				t.Errorf("%s hook: %q, %v, stopped %v, %d briefs; want the stop ended, none", name, reply, err,
					p.stops("T-1"), p.briefCount())
			}
		})
		t.Run("rollout "+name, func(t *testing.T) {
			t.Parallel()
			h, _, _, _ := promptRig(t, true)
			addRecord(t, h, "T-1", event.StepWork, event.KindIntent, promptData{Agent: "pj-l-01", Job: "T-1/1/work"})
			h.connect()
			p := h.proj()
			h.a.mu.Lock()
			defer h.a.mu.Unlock()
			w := p.tasks["T-1"]
			at, _ := h.a.agentOf(p, w.lane)
			if at.State != Identified || !Ready(at.Pane.Status) {
				t.Fatalf("precondition: the worker identified and idle: %+v", at)
			}
			turn := func(tu agents.Turn) bool {
				return h.a.turnStop(p, "T-1", w, map[string]*evidence{at.Pane.ID: {turn: tu, turned: true}})
			}
			if !turn(agents.Turn{ID: "t1", Ended: true, Error: "usage_limit_exceeded", Details: "limit"}) || !p.stops("T-1") {
				t.Fatal("precondition: the rollout's limit is T-1's stop")
			}
			if turn(agents.Turn{ID: "t1", Ended: true, Error: "usage_limit_exceeded", Details: "limit"}) {
				t.Fatal("the stopped turn read again decided something")
			}
			went := turn(agents.Turn{ID: "t2", Ended: ended})
			if went || p.stops("T-1") || p.briefCount() != 0 {
				t.Errorf("the next turn's %s: went on %v, stopped %v, %d briefs; want the stop ended, none, and judge's turn",
					name, went, p.stops("T-1"), p.briefCount())
			}
		})
	}
}
