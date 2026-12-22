//go:build conformance

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/launch"
	"obor/internal/setup"
	"obor/internal/store"
)

// startPlan is where the start probe's findings are written up.
const startPlan = "docs/research/console-probes-start.md"

// startProbe is the agent console's probe Q6 (`make conformance TIER=live KIND=start TURN=1`, live only, run only when
// named): serve's start of a stopped role agent (advisor) and of a stopped lead, as serve's launcher makes it
// (launch.Launcher.Launch with NoStop, its where answer, its session record), in a throwaway herdr session's scratch
// project (newLab), each kind Claude on haiku. Per agent four rows: no pane at all and no Place (what serve's launcher
// does today); a placed pane (Place, the layout obor setup role asks of herdr) with a first prompt; the agent quit at
// its labelled pane, then started again with no flag (the recorded session); the same with Fresh and no prompt (the
// role's own first prompt). The session record is the SessionStart hook's (the lab's stub serve), else the id obor
// named the start (port.Started.Session). Two model calls (one reply per agent), more if the lead's /obor:lead runs.
func startProbe(turn bool) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	stopped := make(chan struct{})
	go interrupt(sig, stopped, os.Stderr, os.Exit)
	defer signal.Stop(sig)
	if !turn {
		report("SKIP", "ST", "the start probe needs TURN=1 (model calls)", startPlan)
		return
	}
	herdrBin, err := exec.LookPath("herdr")
	if err != nil {
		report("SKIP", "ST", "herdr is not installed", startPlan)
		return
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		report("SKIP", "ST", "claude is not installed", startPlan)
		return
	}
	v, _ := output(15*time.Second, claude, "--version")
	out.note("herdr " + herdrVersion(herdrBin) + ", claude " + versionOf(v))
	l, err := newLab("start", herdrBin)
	if err != nil {
		report("FAIL", "ST", "the throwaway session could not be set up: "+err.Error(), startPlan)
		if l != nil {
			l.close()
		}
		return
	}
	defer l.close()
	if _, err := l.realKit(); err != nil {
		report("SKIP", "ST", "the repository's own obor is not built: "+err.Error(), startPlan)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("SKIP", "ST", err.Error(), startPlan)
		return
	}
	if err := editAgents(l.main, func(agentsDoc, roles map[string]any) {
		roles["lead"] = "haiku"
		roles["advisor"] = "haiku"
		// A lead's start is untrimmed (config.Model.LaunchOf keeps the user's settings for a lead), so the lab's
		// Claude args carry the phone keys false for the probe's throwaway lead too.
		kinds, _ := agentsDoc["kinds"].(map[string]any)
		if kinds == nil {
			kinds = map[string]any{}
			agentsDoc["kinds"] = kinds
		}
		claude, _ := kinds["claude"].(map[string]any)
		if claude == nil {
			claude = map[string]any{}
			kinds["claude"] = claude
		}
		args, _ := claude["args"].([]any)
		for _, a := range claudeArgs(nil) {
			args = append(args, a)
		}
		claude["args"] = args
	}); err != nil {
		report("FAIL", "ST", "the roles in the lab config: "+err.Error(), startPlan)
		return
	}
	for _, role := range []string{"advisor", "lead"} {
		if l.ctx.Err() != nil {
			return
		}
		startRows(l, role)
	}
}

// startRec is serve's session record as the probe keeps it: agent → its current session.
type startRec struct {
	mu sync.Mutex
	m  map[string]store.Session
}

func (r *startRec) get(agent string) (store.Session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.m[agent]
	return s, ok
}

func (r *startRec) put(s store.Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[s.Agent] = s
}

// startRows is one role's four rows (startProbe).
func startRows(l *lab, role string) {
	cfg := l.config()
	if cfg == nil {
		report("FAIL", "ST-"+role, "the lab config does not load", startPlan)
		return
	}
	agent := cfg.AgentName(role, "")
	info, _ := cfg.AgentLookup(agent, "")
	kind := port.KindRole
	if role == "lead" {
		kind = port.KindLead
	}
	where := at("internal/launch/launch.go", "func (l *Launcher) launch(")
	rec := &startRec{m: map[string]store.Session{}}
	var said bytes.Buffer
	ln := l.launcher(&said, rec.get)
	ln.Report = func(_ context.Context, s store.Session) error { rec.put(s); return nil } // serve records a resumed session
	sock := &herdr.Socket{Path: l.sock, Timeout: 10 * time.Second}
	env := func(key string) (string, bool) { v := l.envOf(key); return v, v != "" }
	ts := &herdr.Setup{Socket: sock, Env: env}
	var placed []string
	place := &port.Placer{Place: func(ctx context.Context, env []string) (string, error) {
		return ts.Place(ctx, port.Placement{Kind: kind, Cwd: info.Cwd, Env: env, Starts: true,
			Say: func(line string) { placed = append(placed, line) }, Project: setup.PlaceProjectOf(cfg, l.main)})
	}}
	launchIt := func(req launch.Request) (port.Started, error) {
		said.Reset()
		ctx, cancel := context.WithTimeout(l.ctx, 3*time.Minute)
		defer cancel()
		return ln.Launch(ctx, req)
	}
	id := func(n string) string { return "ST-" + role + "-" + n }

	// 1: no pane at all, serve's launcher as it is (no Place).
	before := paneCount(l)
	_, err := launchIt(launch.Request{Agent: agent, NoStop: true})
	fact := fmt.Sprintf("%s never started, no pane: Launch{NoStop} without Place: %s; panes %d → %d", agent, errLine(err),
		before, paneCount(l))
	if err == nil {
		report("FAIL", id("1"), fact+": started with no pane to start in", where)
	} else {
		report("PASS", id("1"), fact, where)
	}

	// 2: a placed pane (Place: the layout obor setup role asks of the terminal), fresh, with a first prompt.
	mark := "STARTED-" + strings.ToUpper(role) + "-ONE"
	st, err := launchIt(launch.Request{Agent: agent, NoStop: true, Fresh: true, Place: place,
		Prompt: "[obor conf] Reply with exactly " + mark + " and nothing else."})
	trust := port.TrustHeld(err)
	if trust != nil {
		answerTrust(l, st.Pane)
		err = nil
	}
	if err != nil || st.Pane == "" {
		report("FAIL", id("2"), "Launch{NoStop, Fresh, Place, Prompt}: "+errLine(err)+"; said: "+tail(said.String(), 6), where)
		return
	}
	replied := poll(120*time.Second, func() bool { return strings.Count(l.visible(st.Pane), mark) >= 2 })
	tab, beside := tabOf(l, st.Pane)
	source := "the SessionStart hook's record"
	s, ok := l.app.session(st.Session)
	if !ok {
		s, source = store.Session{Agent: agent, Kind: st.Kind, ID: st.Session, Pane: st.Pane}, "the id obor named the start"
	}
	s.Agent = agent
	rec.put(s)
	fact = fmt.Sprintf("%s placed: %s; pane %s in tab %s beside [%s]; placement said %q; trust dialog %t; session %s (%s); "+
		"first prompt answered %t", agent, st.Line, st.Pane, tab, strings.Join(beside, ", "), strings.Join(placed, "; "),
		trust != nil, orNone(st.Session), source, replied)
	if !replied {
		report("FAIL", id("2"), fact+"; screen: "+tail(l.visible(st.Pane), 6), where)
		halt(l, "claude", st.Pane)
		return
	}
	report("PASS", id("2"), fact, where)
	pane := st.Pane

	// 3: quit at its labelled pane, then serve's start as it is: Launch{NoStop}, no flag.
	lag, ok := stopAt(l, ln, agent, pane, id("3"), where)
	if !ok {
		return
	}
	st, err = launchIt(launch.Request{Agent: agent, NoStop: true})
	retried := ""
	if err != nil { // herdr may keep the exited agent's name for a while: one more start 30 s later tells a lag from a hold
		retried = fmt.Sprintf("; the first Launch{NoStop}: %s; said: %s; retried 30s later", errLine(err), tail(said.String(), 3))
		time.Sleep(30 * time.Second)
		st, err = launchIt(launch.Request{Agent: agent, NoStop: true})
	}
	if err != nil {
		report("FAIL", id("3"), fmt.Sprintf("stopped at its labelled pane (herdr dropped the agent %.1fs after the shell "+
			"came back)%s: Launch{NoStop}: %s; said: %s", lag.Seconds(), retried, errLine(err), tail(said.String(), 6)), where)
		l.stopAgent(pane)
		return
	}
	idle := poll(60*time.Second, func() bool { a, _ := l.agent(pane); return a.Status == "idle" })
	resumed := strings.Contains(said.String(), "resuming "+s.ID)
	shown := strings.Contains(l.visible(st.Pane), mark)
	fact = fmt.Sprintf("%s stopped at its labelled pane %s (herdr dropped the agent %.1fs after the shell came back): "+
		"Launch{NoStop}: %s%s; resumed the recorded %s %t; earlier reply on screen %t; idle with no prompt typed %t; said: %s",
		agent, pane, lag.Seconds(), st.Line, retried, s.ID, resumed, shown, idle, tail(said.String(), 4))
	if st.Pane != pane || !resumed {
		report("FAIL", id("3"), fact, where)
	} else {
		report("PASS", id("3"), fact, where)
	}

	// 4: the same, Fresh with no prompt: the role's own first prompt.
	if _, ok := stopAt(l, ln, agent, st.Pane, id("4"), where); !ok {
		return
	}
	st, err = launchIt(launch.Request{Agent: agent, NoStop: true, Fresh: true})
	if err != nil {
		report("FAIL", id("4"), "Launch{NoStop, Fresh}: "+errLine(err)+"; said: "+tail(said.String(), 6), where)
		return
	}
	time.Sleep(15 * time.Second) // the role's prompt, if it has one, shows and runs
	screen := l.visible(st.Pane)
	first := "none"
	if i := strings.Index(screen, "/obor:"); i >= 0 {
		first = firstLine(screen[i:])
	}
	report("PASS", id("4"), fmt.Sprintf("%s Launch{NoStop, Fresh} with no prompt: %s; the role's first prompt on screen: %s; "+
		"screen: %s", agent, st.Line, first, tail(screen, 4)), where)
	halt(l, "claude", st.Pane)
}

// stopAt quits agent in pane with the launcher's stop and checks the pane is at its shell, then waits until herdr lists
// no agent in it (a stopped agent as serve's start would meet it): how long that took after the shell came back, for
// the fact.
func stopAt(l *lab, ln *launch.Launcher, agent, pane, id, where string) (time.Duration, bool) {
	poll(60*time.Second, func() bool { a, _ := l.agent(pane); return a.Status == "idle" })
	ctx, cancel := context.WithTimeout(l.ctx, time.Minute)
	defer cancel()
	line, err := ln.Stop(ctx, agent, pane, true)
	if err != nil || !l.waitShell(pane, 20*time.Second) {
		report("FAIL", id, fmt.Sprintf("the stop of %s in %s: %s, %s; screen: %s", agent, pane, line, errLine(err),
			tail(l.visible(pane), 4)), where)
		l.stopAgent(pane)
		return 0, false
	}
	t0 := time.Now()
	if !poll(90*time.Second, func() bool { a, err := l.agent(pane); return err != nil || a.Agent == "" }) {
		a, _ := l.agent(pane)
		report("FAIL", id, fmt.Sprintf("%s stopped (%s), its pane %s at its shell, but herdr still lists agent %s/%s there after 90s",
			agent, line, pane, a.Agent, a.Status), where)
		return 0, false
	}
	return time.Since(t0), true
}

// answerTrust answers Claude's trust dialog in pane as the owner would ("Yes, I trust this folder").
func answerTrust(l *lab, pane string) {
	trusted := func() bool { return !agents.TrustDialog(l.visible(pane)) }
	for i := 0; i < 3 && !trusted(); i++ {
		time.Sleep(time.Second)
		_ = l.keys(pane, "down")
		time.Sleep(300 * time.Millisecond)
		_ = l.keys(pane, "enter")
		poll(5*time.Second, trusted)
	}
}

// paneCount is how many panes the session lists (-1: the list failed).
func paneCount(l *lab) int {
	ps, err := listPanes(l)
	if err != nil {
		return -1
	}
	return len(ps)
}

// startPane is the part of pane.list's entry the start probe reads.
type startPane struct {
	ID    string `json:"pane_id"`
	Tab   string `json:"tab_id"`
	Label string `json:"label"`
}

func listPanes(l *lab) ([]startPane, error) {
	r, err := l.call("pane.list", nil, 10*time.Second)
	if err != nil {
		return nil, err
	}
	var ps []startPane
	if !get(r, "panes", &ps) {
		return nil, errors.New("pane.list: no panes in " + firstLine(string(r)))
	}
	return ps, nil
}

// tabOf is pane's tab id and the labels of the other panes in that tab.
func tabOf(l *lab, pane string) (string, []string) {
	ps, err := listPanes(l)
	if err != nil {
		return "unknown (" + err.Error() + ")", nil
	}
	tab := ""
	for _, p := range ps {
		if p.ID == pane {
			tab = p.Tab
		}
	}
	var beside []string
	for _, p := range ps {
		if p.Tab == tab && p.ID != pane {
			beside = append(beside, orNone(p.Label))
		}
	}
	return orNone(tab), beside
}

// errLine is err's one line for a fact ("ok": none).
func errLine(err error) string {
	if err == nil {
		return "ok"
	}
	b, _ := json.Marshal(err.Error())
	return string(b)
}
