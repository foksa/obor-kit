package guard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/background"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
)

type hfx struct{ *testkit.Project }

// newHfx is a plain project laid out as files (testkit.NewPlain): the guard reads the repository (project.Find) but
// runs no git.
func newHfx(t *testing.T) hfx { return hfx{testkit.NewPlain(t)} }

// result is one Stop hook run: its stdout (the verdict) and stderr, and whether it told an unreported stop.
type result struct {
	t          *testing.T
	out, err   string
	unreported bool
}

// told checks the run's unreported stop is want.
func (r result) told(what string, want bool) result {
	r.t.Helper()
	if r.unreported != want {
		r.t.Errorf("%s: unreported %v, want %v", what, r.unreported, want)
	}
	return r
}

// stop runs the Stop hook with OBOR_ROLE=role ("-" = unset) on an event in cwd plus the extra event fields (a JSON
// object text); env adds VAR=value (OBOR_AGENT=…).
func (f hfx) stop(t *testing.T, role, cwd, extra string, env ...string) result {
	t.Helper()
	return f.stopLines(t, role, cwd, extra, nil, env...)
}

// stopLines is stop with lines as the hook's ask for the lead's lines.
func (f hfx) stopLines(t *testing.T, role, cwd, extra string, lines LeadLines, env ...string) result {
	t.Helper()
	ev := map[string]any{"session_id": "s1", "hook_event_name": "Stop", "cwd": cwd, "stop_hook_active": false}
	if extra != "" {
		var x map[string]any
		if err := json.Unmarshal([]byte(extra), &x); err != nil {
			t.Fatal(err)
		}
		for k, v := range x {
			ev[k] = v
		}
	}
	if role != "-" {
		env = append(env, "OBOR_ROLE="+role)
	}
	b, _ := json.Marshal(ev)
	var out, errw bytes.Buffer
	unreported := Stop(b, f.Env(env...), &out, &errw, lines)
	return result{t, out.String(), errw.String(), unreported}
}

// reason is the block reason ("" when the hook allowed).
func (r result) reason() string {
	if r.out == "" {
		return ""
	}
	var v struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(r.out), &v); err != nil || v.Decision != "block" {
		r.t.Fatalf("not a block verdict: %q", r.out)
	}
	return v.Reason
}

func (r result) block(what string) result {
	r.t.Helper()
	if r.out == "" {
		r.t.Errorf("%s: allowed, want block (stderr %q)", what, r.err)
	} else {
		r.reason()
	}
	return r
}

func (r result) allow(what string) result {
	r.t.Helper()
	if r.out != "" {
		r.t.Errorf("%s: blocked, want allow: %s", what, r.out)
	}
	return r
}

func (r result) has(what string, needles ...string) result {
	r.t.Helper()
	for _, n := range needles {
		if !strings.Contains(r.reason(), n) {
			r.t.Errorf("%s: no %q in the reason:\n%s", what, n, r.reason())
		}
	}
	return r
}

func (r result) hasNot(what string, needles ...string) result {
	r.t.Helper()
	for _, n := range needles {
		if strings.Contains(r.reason(), n) {
			r.t.Errorf("%s: %q in the reason:\n%s", what, n, r.reason())
		}
	}
	return r
}

// nudges is where a nudge ledger would live: the hook writes none.
func (f hfx) nudges() string { return f.Root + "/.obor/state/nudges" }

// state writes lane L-01's row (task T-01, agent pj-l1, base main) dispatched at.
func (f hfx) state(at int64) {
	f.State("L-01", `{"lane":"L-01","task":"T-01","branch":"task/T-01","agent":"pj-l1","base":"main","dispatched_at":`+
		strconv.FormatInt(at, 10)+`,"allowed":["src/**"]}`)
}

func ago(secs int64) int64 { return time.Now().Unix() - secs }

func (f hfx) integrator() { f.Config(testkit.Set("agents.roles", `{"integrator": "opus"}`)) }

// doneLane: lane L-04 on task/T-04 with its task_done (the commit a real lane has is no part of the row).
func (f hfx) doneLane() string {
	o4 := f.PlainLane("L-04", "task/T-04")
	f.Submit("L-04")
	return o4
}

// transcript writes a Claude transcript whose last main-chain assistant line has context ctx (input 10 + cache read
// ctx-1010 + cache creation 1000), after an older line with a small context.
func transcript(f hfx, file string, ctx int64) string {
	f.Write(file, `{"type":"assistant","timestamp":"2026-10-13T10:00:00.000Z","message":{"model":"m","usage":{"input_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":0}}}`+"\n"+
		`{"type":"assistant","timestamp":"2026-10-13T10:05:00.000Z","message":{"model":"m","usage":{"input_tokens":10,"cache_read_input_tokens":`+
		strconv.FormatInt(ctx-1010, 10)+`,"cache_creation_input_tokens":1000}}}`+"\n")
	return file
}

func session(sid, tr string) string {
	return `{"session_id":"` + sid + `","transcript_path":"` + tr + `"}`
}

// a worker whose task awaits its task_done (dispatched in the event log, no submission) is blocked with the
// hint, the sections named; the hook writes nothing (no nudges ledger, the lane row as it was).
func TestStopWorkerNoTaskDoneBlocks(t *testing.T) {
	t.Parallel()
	f := newHfx(t)
	o1 := f.PlainLane("L-01", "task/T-01")
	f.Config()
	f.state(ago(100))
	f.Dispatched("L-01")
	before, _ := f.Row("L-01")
	f.stop(t, "-", o1, "").block("no task_done yet").
		has("reason", "no task_done for T-01 yet", "call the obor task_done tool", "report argument",
			"Summary, Self-check, Skipped, Open questions", "call task_done with a Blocked: report naming what you need", "Already sent one? Stop again.").
		hasNot("no done file text", "done file", ".task-done.md")
	if f.Exists(f.nudges()) {
		t.Errorf("the worker hook wrote the nudges ledger: %s", f.Read(f.nudges()))
	}
	if after, _ := f.Row("L-01"); after != before {
		t.Errorf("the lane row changed: %+v, was %+v", after, before)
	}
}

// A worker's first stop with its task awaiting task_done blocks with the nudge (it names how a stop without a report
// is shown) and tells no unreported stop; the second, in the active stop loop (stop_hook_active), is allowed and told
// as unreported, also with only an artifact watch running; with a shell running it is allowed and tells nothing (the
// background paths handle it). The same second stop with the row blocked (its Blocked: report in force) or finished
// (submitted), or with no row, is allowed and tells nothing; a lead's stop in an active loop tells nothing.
func TestStopWorkerUnreported(t *testing.T) {
	t.Parallel()
	const active = `{"stop_hook_active":true}`
	f := newHfx(t)
	o1 := f.PlainLane("L-01", "task/T-01")
	f.Config()
	f.state(ago(100))
	f.Dispatched("L-01")
	f.stop(t, "-", o1, "").block("the first stop").told("the first stop", false).
		has("the first stop", "Already sent one? Stop again.",
			"A stop without a report is shown to the lead and the owner as your question.")
	f.stop(t, "-", o1, active).allow("the second stop").told("the second stop", true)
	f.stop(t, "-", o1, `{"stop_hook_active":"true"}`).block("a string stop_hook_active is no loop").
		told("a string stop_hook_active", false)
	f.stop(t, "-", o1, `{"stop_hook_active":true,"background_tasks":[{"type":"shell","status":"running","description":"go test"}]}`).
		allow("the second stop, a shell running").told("the second stop, a shell running", false)
	f.stop(t, "-", o1, `{"stop_hook_active":true,"background_tasks":[{"type":"monitor","status":"running",`+
		`"description":"live updates for artifact https://claude.ai/artifact/x (y)"}]}`).
		allow("the second stop, an artifact watch alone").told("the second stop, an artifact watch alone", true)

	row := map[string]any{"task": "T-01", "branch": "task/T-01", "agent": "pj-l1", "base": "main",
		"dispatched_at": ago(100), "blocked": true}
	f.State("L-01", row)
	f.stop(t, "-", o1, active).allow("the row blocked").told("the row blocked", false)
	row["blocked"], row["finished"] = false, ago(10)
	f.State("L-01", row)
	f.stop(t, "-", o1, active).allow("the row finished").told("the row finished", false)
	f.ClearState("L-01")
	f.stop(t, "-", o1, active).allow("no row").told("no row", false)
	f.stop(t, "lead", f.Root, active).allow("the lead").told("the lead", false)
}

// The newest activity of a Stop event's running background tasks: an entry with no active_at, or one that is no number
// or in the future, counts as none and spoils neither the event nor another entry's time.
func TestLastActive(t *testing.T) {
	t.Parallel()
	const now = 10000
	entry := func(more string) string { return `{"type":"subagent","status":"running"` + more + `}` }
	for _, c := range []struct {
		name, tasks string
		want        int64
	}{
		{"no entry", ``, 0},
		{"active now", entry(`,"active_at":10000`), 10000},
		{"active long ago", entry(`,"active_at":4000`), 4000},
		{"two, the first fresher", entry(`,"active_at":9990`) + `,` + entry(`,"active_at":4000`), 9990},
		{"two, the second fresher", entry(`,"active_at":4000`) + `,` + entry(`,"active_at":9990`), 9990},
		{"no field", entry(``), 0},
		{"no field beside a dated one", entry(``) + `,` + entry(`,"active_at":9990`), 9990},
		{"in the future", entry(`,"active_at":10001`), 0},
		{"in the future beside a dated one", entry(`,"active_at":10001`) + `,` + entry(`,"active_at":4000`), 4000},
		{"a string", entry(`,"active_at":"9990"`), 0},
		{"null", entry(`,"active_at":null`), 0},
		{"an object", entry(`,"active_at":{"at":9990}`), 0},
		{"a number out of range", entry(`,"active_at":1e999`), 0},
		{"negative", entry(`,"active_at":-5`), 0},
		{"a finished one", `{"type":"subagent","status":"completed","active_at":9990}`, 0},
		{"an artifact watch", `{"type":"monitor","status":"running","description":"presence on artifact x","active_at":9990}`, 0},
	} {
		var ev stopEvent
		if err := json.Unmarshal([]byte(`{"background_tasks":[`+c.tasks+`]}`), &ev); err != nil {
			t.Errorf("%s: the event does not decode: %v", c.name, err)
			continue
		}
		if got := ev.BackgroundTasks.lastActive(now); got != c.want {
			t.Errorf("%s: last active %d, want %d", c.name, got, c.want)
		}
	}
}

// The Stop hook reads the lane row's blocked, serve's
// fold's answer (lanerows_test.go), so with serve down the row still says whether a question is in force. A question
// in force allows the stop; the fold's ended question blocks again; a drive's answer, a dispatch and a sendback leave
// the question in force, and an unblocked ends it.
func TestStopWorkerBlockedRowRows(t *testing.T) {
	t.Parallel()
	type fact struct {
		task, step, kind string
		data             any
	}
	for _, c := range []struct {
		name    string
		blocked bool // the row's blocked: serve's fold's answer
		events  []fact
		block   bool
	}{
		{"a question in force", true, []fact{{"T-01", "needs-you", "fact", map[string]string{"reason": "asks: need help"}}}, false},
		{"the question answered", false, []fact{{"T-01", "needs-you", "fact", map[string]string{"reason": "asks: need help"}},
			{"msg", "answered", "fact", map[string]any{"task": "T-01"}}}, true},
		{"a drive's answer answers no question", true, []fact{{"T-01", "needs-you", "fact", map[string]string{"reason": "asks: need help"}},
			{"msg", "answered", "fact", map[string]any{"task": "T-01", "driver": true}}}, false},
		{"a dispatch leaves it in force", true, []fact{{"T-01", "needs-you", "fact", map[string]string{"reason": "asks: need help"}},
			{"T-01", "dispatch", "fact", nil}}, false},
		{"a sendback leaves it in force", true, []fact{{"T-01", "needs-you", "fact", map[string]string{"reason": "asks: need help"}},
			{"T-01", "sendback", "fact", nil}}, false},
		{"an unblocked ends it", false, []fact{{"T-01", "needs-you", "fact", map[string]string{"reason": "asks: need help"}},
			{"T-01", "unblocked", "fact", nil}}, true},
		{"serve down: the row set", true, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newHfx(t)
			o1 := f.PlainLane("L-01", "task/T-01")
			f.Config()
			row := map[string]any{"task": "T-01", "branch": "task/T-01", "agent": "pj-l1", "base": "main",
				"dispatched_at": ago(100), "blocked": c.blocked}
			f.State("L-01", row)
			for _, e := range c.events {
				f.appendEvent(t, e.task, e.step, e.kind, e.data)
			}
			if got := f.stop(t, "-", o1, ""); c.block {
				got.block(c.name).has("reason", "no task_done for T-01 yet")
			} else {
				got.allow(c.name)
			}
		})
	}
}

// appendEvent writes one event of task (attempt 1) with data to the project's event log, as serve records it: the
// lane projection is not updated (the caller states its row).
func (f hfx) appendEvent(t *testing.T, task, step, kind string, data any) {
	t.Helper()
	db, err := store.OpenRW(store.File(f.Root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data)
		VALUES ((SELECT COALESCE(MAX(seq), 0) + 1 FROM events), ?, ?, 1, ?, ?, '', ?)`,
		time.Now().UTC().Format(time.RFC3339), task, step, kind, string(b)); err != nil {
		t.Fatal(err)
	}
}

// no task to finish → allow: no lane row (not a lane serve dispatched), or a row whose task_done is in
// (finished); the lanes table unreadable → allow, saying so.
func TestStopWorkerNoServeTaskAllows(t *testing.T) {
	t.Parallel()
	f := newHfx(t)
	o1 := f.PlainLane("L-01", "task/T-01")
	f.Config()
	f.Dispatched("L-01")
	f.stop(t, "-", o1, "").block("precondition: the dispatched lane's row awaits task_done")
	f.ClearState("L-01")
	f.stop(t, "-", o1, "").allow("no row: not a dispatched lane")
	f.State("L-01", `{"lane":"L-01","task":"T-09","agent":"pj-l1","finished":1}`)
	f.stop(t, "-", o1, "").allow("a row whose task_done is in")
	f.State("L-01", `{"lane":"L-01","task":"T-09","agent":"pj-l1"}`)
	f.stop(t, "-", o1, "").block("precondition: a row awaiting task_done blocks")
	f.Write(".obor/state/obor.db", "not a database\n")
	f.allowsWithError(t, 2, "-", o1, "") // the lanes table unreadable: allow, saying so on stderr, every stop
}

// while a background Bash call recorded for this session still runs (its process in the table, project's
// record), every agent's stop — the worker's, a role agent's, the lead's — is blocked with the call's description, and
// stop_hook_active blocks too: the agent is waiting, and the block ends with the call. Its process ended, another
// session's or another agent's call, no record, and an unreadable record file allow the stop. Only
// the stopping agent's own processes count — the agent that ran the hook (its ancestry) and that agent's descendants:
// another agent's process running the same command, with this agent's own run alive or ended, allows the stop, and so
// does a hook whose agent process cannot be found.
func TestStopBackgroundRunStillGoing(t *testing.T) {
	f := newHfx(t)
	o1 := f.PlainLane("L-01", "task/T-01")
	f.Config()
	oldProcs, oldSelf := stopProcs, stopSelf
	t.Cleanup(func() { stopProcs, stopSelf = oldProcs, oldSelf })
	stopSelf = func() int { return 601 }
	// The hook (601) runs in its shell (600) under this agent's CLI (500); another agent's CLI is 800 (its hook 850).
	agents := []background.Proc{{PID: 500, PPID: 1, Age: time.Hour, Command: "/usr/local/bin/claude"},
		{PID: 600, PPID: 500, Age: 0, Command: "/bin/sh -c OBOR_NO_SELF_HOST=1 bash obor hook stop"},
		{PID: 601, PPID: 600, Age: 0, Command: "/Users/x/.obor/bin/obor hook stop"},
		{PID: 800, PPID: 1, Age: time.Hour, Command: "/usr/local/bin/claude"},
		{PID: 850, PPID: 800, Age: 0, Command: "/Users/x/.obor/bin/obor hook stop"}}
	run := func(agent, pid int, command string) []background.Proc { // a Bash call's shell and its process
		return []background.Proc{{PID: pid, PPID: agent, Age: 6 * time.Second, Command: "/bin/zsh -c eval '" + command + "'"},
			{PID: pid + 1, PPID: pid, Age: 6 * time.Second, Command: command}}
	}
	procs := func(runs ...[]background.Proc) {
		table := append([]background.Proc(nil), agents...)
		for _, r := range runs {
			table = append(table, r...)
		}
		stopProcs = func(context.Context) ([]background.Proc, error) { return table, nil }
	}
	record := func(c project.BackgroundCall) {
		os.Remove(project.BackgroundFile(f.Root))
		if c.Command != "" {
			project.AppendBackground(f.Root, c)
		}
	}
	call := project.BackgroundCall{At: ago(6), Agent: "pj-l-01", Session: "s1", Pane: "w1:p1",
		Description: "bench the build", Command: "go test -bench . ./..."}
	mine, theirs := run(500, 700, call.Command), run(800, 810, call.Command)

	record(project.BackgroundCall{})
	procs(mine)
	f.stop(t, "-", o1, "").allow("no background record")

	record(call)
	f.stop(t, "-", o1, "").block("a live recorded call").has("reason", "a background run you started is still running",
		"bench the build", "started ", " ago", "wait for it in this turn")
	f.stop(t, "-", o1, `{"stop_hook_active":true}`).block("the same loop again: the agent is waiting").
		has("reason", "bench the build")
	procs(mine, theirs)
	f.stop(t, "-", o1, "").block("its own run alive beside another agent's").has("reason", "bench the build")

	procs()
	f.stop(t, "-", o1, "").allow("the call's process ended")
	procs(theirs)
	f.stop(t, "-", o1, "").allow("own run ended, another agent's same command alive")
	stopSelf = func() int { return 850 } // precondition: the same table, from the other agent's side, is live
	f.stop(t, "-", o1, "").block("the other agent's own run, seen from it").has("reason", "bench the build")
	stopSelf = func() int { return 601 }

	procs(mine)
	stopSelf = func() int { return 999 }
	f.stop(t, "-", o1, "").allow("the hook's agent process not found")
	stopSelf = func() int { return 601 }

	other := call
	other.Session = "s2"
	record(other)
	f.stop(t, "-", o1, "").allow("another session's call")
	other = call
	other.Agent = "pj-l2"
	record(other)
	f.stop(t, "-", o1, "").allow("another agent's call")

	other = call
	other.Agent = "" // recorded in the session's pane: still this session's
	record(other)
	f.stop(t, "-", o1, "", "OBOR_PANE=w1:p1").block("a call recorded without an agent in our pane").
		has("reason", "bench the build")

	// a run whose shell started 5 s after the agent (within the view's helper slack of its
	// start) still blocks: the helper filter is the view's alone.
	record(call)
	early := append([]background.Proc(nil), agents...)
	early[0].Age = 11 * time.Second
	early = append(early, mine...)
	stopProcs = func(context.Context) ([]background.Proc, error) { return early, nil }
	for _, f := range background.NewProcIndex(early).Descendants(500, -1) {
		if f.PID == 701 {
			t.Fatalf("precondition: the view's walk hides the early run, found %+v", f)
		}
	}
	f.stop(t, "-", o1, "").block("a recorded run started in the agent's first seconds").has("reason", "bench the build")

	record(call)
	procs(mine)
	if os.Geteuid() != 0 { // root ignores the mode: the file reads as a live record
		if err := os.Chmod(project.BackgroundFile(f.Root), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(project.BackgroundFile(f.Root), 0o644) })
		f.stop(t, "-", o1, "").allow("the record file unreadable")
	}

	record(project.BackgroundCall{At: ago(6), Agent: "pj-int", Session: "s1", Description: "run the gate",
		Command: "make check"})
	procs(run(500, 900, "make check"))
	f.stop(t, "integrator", f.Root, "").block("a role agent's live call").has("reason", "run the gate")
	record(project.BackgroundCall{At: ago(6), Agent: "pj-lead", Session: "s1", Description: "read the logs",
		Command: "tail -f serve.log"})
	procs(run(500, 900, "tail -f serve.log"))
	f.stop(t, "lead", f.Root, "").block("the lead's live call").has("reason", "read the logs")
	// A lead taking its lines through its hooks, lines queued: the run blocks first, and its lines are not asked for (they wait).
	f.Config(testkit.HookModel(), testkit.Set("agents.roles.lead", "hooky"))
	a := &askLines{text: twoLines}
	f.stopLines(t, "lead", f.Root, "", a.ask).block("the lead's live call, lines queued").has("reason", "read the logs").
		hasNot("reason", twoLines)
	if len(a.asks) != 0 {
		t.Errorf("lines asked for behind a live run: %q", a.asks)
	}
}

func TestStopNoConfigOrOtherRolesAllow(t *testing.T) {
	t.Parallel()
	f := newHfx(t)
	o1 := f.PlainLane("L-01", "task/T-01")
	f.stop(t, "-", o1, "").allow("worker lane without config")
	if r := f.stop(t, "integrator", f.Root, "").allow("integrator without config"); r.err != "" {
		t.Errorf("stderr: %q", r.err)
	}
	f.Config()
	f.stop(t, "reviewer", f.Root, "").allow("reviewer")
	f.stop(t, "-", f.Root, "").allow("no role")
	f.state(ago(100))
	f.Dispatched("L-01")
	f.stop(t, "-", o1, "").block("the same lane with a config")
}

func TestStopInternalErrorAllowsWithStderr(t *testing.T) {
	t.Parallel()
	f := newHfx(t)
	f.PlainLane("L-01", "task/T-01")
	f.Config()
	f.Write(".obor/config.json", "{broken\n")
	if r := f.stop(t, "integrator", f.Root, "").allow("broken config"); !strings.HasPrefix(r.err, "obor stop hook: internal error") ||
		strings.Count(r.err, "\n") != 1 {
		t.Errorf("stderr: %q, want one internal-error line", r.err)
	}
	for _, in := range []string{"", "not json", "[]", `{"cwd": 5}`} {
		var out, errw bytes.Buffer
		Stop([]byte(in), f.Env(), &out, &errw, nil)
		if out.Len()+errw.Len() != 0 {
			t.Errorf("input %q: %q %q", in, out.String(), errw.String())
		}
	}
}

func (f hfx) allowsWithError(t *testing.T, n int, role, cwd, extra string) {
	t.Helper()
	for i := 1; i <= n; i++ {
		if r := f.stop(t, role, cwd, extra).allow("Stop " + strconv.Itoa(i)); !strings.Contains(r.err, "obor stop hook: internal error") {
			t.Errorf("Stop %d: stderr %q", i, r.err)
		}
	}
}

// the lead and the integrator stop freely: a done lane (serve's), with or without an integrator
// configured, serve down (no socket), at a context above the handoff limit (no Stop block for context size: the
// reminder rides on each prompt, prompt_test.go); nothing is written.
func TestStopLeadAndIntegratorNeverBlock(t *testing.T) {
	t.Parallel()
	for _, withInt := range []bool{false, true} {
		for _, role := range []string{"lead", "integrator"} {
			t.Run(fmt.Sprintf("%s/integrator=%v", role, withInt), func(t *testing.T) {
				t.Parallel()
				f := newHfx(t)
				f.doneLane()
				if withInt {
					f.integrator()
				} else {
					f.Config()
				}
				if row, ok, err := store.ReadLaneAt(f.Root, "L-04"); err != nil || !ok || row.Finished == 0 {
					t.Fatalf("precondition: L-04 a done lane: %+v %v %v", row, ok, err)
				}
				f.stop(t, role, f.Root, "", "OBOR_AGENT=pj-"+role).allow("a done lane")
				f.stop(t, role, f.Root, "").allow("no agent name")
				tr := transcript(f, f.Base+"/projects/p/s1.jsonl", 900000) // no block for context size: the prompt reminds
				if c, ok := project.ContextOf(testkit.Kinds(), "claude", tr); !ok || c.Tokens != 900000 {
					t.Fatalf("precondition: transcript context %d %v, want 900000", c.Tokens, ok)
				}
				f.stop(t, role, f.Root, session("s1", tr), "OBOR_AGENT=pj-"+role).allow("900k context, above the handoff limit")
				if f.Exists(f.nudges()) {
					t.Error("a nudge ledger written")
				}
			})
		}
	}
}
