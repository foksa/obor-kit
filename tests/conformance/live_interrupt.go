//go:build conformance

package main

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"obor/internal/store"
)

// interruptLiveRow is T-1771's live row for kind: a working agent, interrupted through launch.Launcher.Interrupt (the
// kind's own keys and nothing else), stays running and takes the next prompt. The turn is hL14Prompt (a shell sleep
// that keeps the agent working), so the row needs TURN=1: two model calls.
func interruptLiveRow(l *lab, pane, kind, id string, turn bool) {
	where := at("internal/launch/stop.go", "func (l *Launcher) Interrupt(") + ", " +
		at("kinds/"+kind+"/kind/kind.go", `"interrupt"`)
	if !turn {
		report("SKIP", id, "needs TURN=1 (two model calls)", where)
		return
	}
	status := func() string {
		a, _ := l.agent(pane)
		return a.Status
	}
	ready := func(s string) bool { return s == "idle" || s == "done" }
	if !poll(60*time.Second, func() bool { return ready(status()) }) {
		report("FAIL", id, "precondition: the agent is not idle before the row (status "+orNone(status())+")", where)
		return
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "[obor conf] " + hL14Prompt}, 15*time.Second); err != nil {
		report("FAIL", id, "agent.prompt: "+err.Error(), where)
		return
	}
	if !poll(90*time.Second, func() bool { return status() == "working" }) {
		report("FAIL", id, "precondition: the agent is not working on the turn (status "+orNone(status())+"); screen: "+
			tail(l.visible(pane), 4), where)
		return
	}
	info, err := l.agent(pane)
	if err != nil || info.Name == "" {
		report("FAIL", id, "agent.get names no agent to interrupt: "+orOK(err), where)
		return
	}
	var out bytes.Buffer
	ln := l.launcher(&out, func(string) (store.Session, bool) { return store.Session{}, false })
	line, err := ln.Interrupt(l.ctx, info.Name, pane, kind)
	keys := l.kindOf(kind).Stop().Interrupt
	if len(keys) == 0 {
		keys = []string{"esc"}
	}
	if err != nil {
		report("FAIL", id, fmt.Sprintf("launch.Launcher.Interrupt (%s) on a working agent: %v; obor said: %s",
			strings.Join(keys, ", "), err, tail(out.String(), 4)), where)
		l.stopAgent(pane)
		return
	}
	if !poll(90*time.Second, func() bool { return status() != "working" }) {
		report("FAIL", id, fmt.Sprintf("%s: the agent is still working 90 s after the keys (%s); screen: %s",
			line, strings.Join(keys, ", "), tail(l.visible(pane), 4)), where)
		l.stopAgent(pane)
		return
	}
	if l.atShell(pane) {
		report("FAIL", id, line+": the agent exited; an interrupt keeps it running", where)
		return
	}
	if !poll(60*time.Second, func() bool { return ready(status()) }) {
		report("FAIL", id, fmt.Sprintf("%s: the agent is %s after the interrupt, not ready for the next prompt",
			line, orNone(status())), where)
		l.stopAgent(pane)
		return
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
		report("FAIL", id, "after the interrupt, the next prompt: agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	if err := waitLooseTurn(l, pane, 120*time.Second); err != nil {
		report("FAIL", id, line+": the next prompt ran no turn: "+err.Error()+"; screen: "+tail(l.visible(pane), 4), where)
		l.stopAgent(pane)
		return
	}
	if l.atShell(pane) {
		report("FAIL", id, line+": the agent exited after the next prompt", where)
		return
	}
	report("PASS", id, fmt.Sprintf("a working %s agent interrupted with obor's launch interrupt (%s): %s; it stayed running and took the next prompt",
		kind, strings.Join(keys, ", "), line), where)
}

// waitLooseTurn waits for a prompt to leave the agent ready and come back ready (idle or done): the kinds' own status
// words, where completion_seq is not what the row is about.
func waitLooseTurn(l *lab, pane string, d time.Duration) error {
	seen := false
	start := time.Now()
	for time.Now().Before(start.Add(d)) {
		a, err := l.agent(pane)
		if err != nil {
			return err
		}
		switch {
		case a.Status != "idle" && a.Status != "done":
			seen = true
		case seen:
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	a, _ := l.agent(pane)
	return fmt.Errorf("status %s after %.0fs", orNone(a.Status), d.Seconds())
}
