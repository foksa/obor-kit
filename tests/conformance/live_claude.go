//go:build conformance

package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/project"
)

// sourceRegexp is the regexp a driver file compiles as `var <name> = regexp.MustCompile(` + "`…`" + `)`: the check
// uses the driver's own pattern, not a copy. nil when the file no longer has it.
func sourceRegexp(file, name string) *regexp.Regexp {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	m := regexp.MustCompile(`var ` + name + " = regexp.MustCompile\\(`([^`]*)`\\)").FindSubmatch(b)
	if m == nil {
		return nil
	}
	re, err := regexp.Compile(string(m[1]))
	if err != nil {
		return nil
	}
	return re
}

func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// hookCmd is a Claude or Codex hook entry that runs the stub as hook name.
func (l *lab) hookCmd(name string) map[string]any {
	return map[string]any{"type": "command", "command": shq(filepath.Join(l.kit, "bin", "obor")) + " hook " + name, "timeout": 10}
}

// claudeLive: one strict start in the lane through a symlinked path (CC-L1, CC-L2, CC-L3, CC-L5, H-L1, H-L2 at the
// trust dialog), with TURN=1 one turn through the inbox (CC-L4, CC-L6) and a resume (CC-L1); then a start without the
// strict flag as the control for the hidden manifest server.
func claudeLive(l *lab, turn bool) {
	if os.Getenv("WAITS") != "" { // the rows of Claude's hooks for a wait on the owner alone (live_waits_claude.go)
		claudeWaits(l, turn)
		return
	}
	k := kindOf("claude")
	pane, err := l.workspace("conf", l.root)
	if err != nil {
		report("FAIL", "CC-L1", "no workspace in the throwaway session: "+err.Error(), "deep dive §6")
		return
	}
	link := filepath.Join(l.root, "lane-link") // CC-L2: the session starts in a symlinked dir
	if err := os.Symlink(l.lane, link); err != nil {
		report("FAIL", "CC-L1", "symlink: "+err.Error(), "deep dive §6")
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(link)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "CC-L1", fmt.Sprintf("the env line failed (status %d, %v)", st, err), at(launchGo, "func envLine"))
		return
	}
	plugin, err := l.manifestPlugin()
	if err != nil {
		report("FAIL", "CC-L1", "the --plugin-dir plugin: "+err.Error(), "deep dive §6")
		return
	}
	sid := uuid()
	settings := map[string]any{
		"env": map[string]string{"OBOR_CONF_X": "1"},
		"hooks": map[string]any{
			"SessionStart": []any{map[string]any{"hooks": []any{l.hookCmd("SessionStart")}}},
			"Stop":         []any{map[string]any{"hooks": []any{l.hookCmd("Stop")}}},
		},
	}
	base := []string{"--model", "haiku", "--permission-mode", "auto", "--plugin-dir", plugin}
	argv := argvOf(k, agents.Start{Kit: l.kit, Args: base, Session: sid, Settings: settings, StrictMCP: true})
	where1 := at(claudeStart, "func start(") + ", " + at(claudeStart, "func MCPConfig") + ", F1.1, CAP §2.2"

	t0 := time.Now()
	s := l.start("conf-claude", "claude", pane, argv, 30*time.Second)
	trustShown := trustDialog(l, pane, s)
	ready := l.readyAfter(s, t0, "idle")
	startSeq, _ := l.completionSeq(pane) // H3's baseline: before any turn
	reportStart("claude (trust dialog on screen)", s, 0)
	if !trustShown && ready == 0 {
		report("FAIL", "CC-L1", "claude did not come up: "+tail(l.visible(pane), 6), where1)
		l.stopAgent(pane)
		return
	}

	mcp := l.waitRecords("mcp", "", 20*time.Second)
	hooks := l.waitRecords("hook", "SessionStart", 20*time.Second)
	hidden := len(l.records("mcp", "manifest")) == 0
	ccL1(l, pane, mcp, where1)
	ccL3(mcp, hooks)

	if turn {
		ccTurn(l, k, hooks)
	} else {
		report("SKIP", "CC-L4", "needs TURN=1 (a model call)", at(claudeGo, "func deliver(")+", F4.2")
		report("SKIP", "CC-L6", "needs TURN=1 (a model call)", "internal/guard/stop.go")
	}
	turn1Seq := ccL8(l, pane, startSeq, turn)
	// CC-L12: a working agent interrupted through obor's own interrupt stays running and takes the next prompt.
	interruptLiveRow(l, pane, "claude", "CC-L12", turn)
	// CC-L2's existence check runs after the turn: Claude creates the transcript at the first prompt (CAP §2.4).
	ccL2(out, sid, hooks, turn, "internal/guard/session.go, "+at(claudeStart, "func start(")+", F4.3, F4.4")

	st := k.Stop()
	where5 := at(claudeGo, `"quit": "/exit"`) + ", CAP §2.6"
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		report("FAIL", "CC-L5", fmt.Sprintf("%s + the recipe: exit status %d (%v)", st.Quit, code, orOK(err)), where5)
		l.stopAgent(pane)
	} else {
		report("PASS", "CC-L5", recipeFact(st)+" (a second Enter after a poll) exits with status 0", where5)
	}

	ccResume(l, k, pane, base, settings, sid, turn)

	// The control: without --strict-mcp-config the --plugin-dir manifest's server starts; with it (above) it did not.
	l.fresh()
	argv = argvOf(k, agents.Start{Kit: l.kit, Args: base, Settings: settings})
	t0 = time.Now()
	s = l.start("conf-claude2", "claude", pane, argv, 30*time.Second)
	ready = l.readyAfter(s, t0, "idle")
	reportStart("claude", s, ready)
	ccL8Restart(l, pane, turn1Seq, turn)
	shown := len(l.waitRecords("mcp", "manifest", 20*time.Second)) > 0
	where := at(claudeStart, "const StrictFlag") + ", T-445, T-770"
	switch {
	case !shown:
		report("FAIL", "CC-L1", "the control start without "+"--strict-mcp-config ran no --plugin-dir manifest server, so the hidden one proves nothing", where)
	case !hidden:
		report("FAIL", "CC-L1", "--strict-mcp-config did not hide the plugin manifest's server", where)
	default:
		report("PASS", "CC-L1", "--strict-mcp-config hides the plugin manifest's server (a start without it runs it)", where)
	}
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	ccL7(l, pane, turn)
	ccL9(l, pane, turn)
	ccL10(l, pane)
	ccL11(l, pane, turn)
	ccOwnerPrompt(l, turn)
	claudeWaitRow(l, pane, turn)
	claudeWaits(l, turn)
	out.note("claude: ~/.claude.json keeps a trust entry for " + link + " (" + l.lane + "); Claude's trust dialog writes it (known leftover, deep dive §6)")
}

// argvOf is k's start argv for in (agents.StartOf); a start the kind refuses panics the run (no case here asks for
// one it refuses: none trims the user's settings). A Claude start's argv carries the two phone keys false.
func argvOf(k agents.Kind, in agents.Start) []string {
	l, err := agents.StartOf(k, in)
	if err != nil {
		panic("conformance: the start of " + k.Name() + ": " + err.Error())
	}
	if k.Name() == "claude" {
		return claudeArgs(l.Args)
	}
	return l.Args
}

// ccL7: claude starts as a worker of the lab's project with the repository's own `obor mcp` (not the stub) and
// one job_next call's rendered reply reaches the session's transcript. The start is the shipped launch's (launchOf),
// so an approval path or a tool the start does not grant is a FAIL, not a pass the case's own flags bought.
// A client that cannot list the server's tools, or cannot call one, leaves no such result.
func ccL7(l *lab, pane string, turn bool) {
	where := at("internal/mcp/mcp.go", "func Serve") + ", F1.1, CAP §2.2, T-898"
	if !turn {
		report("SKIP", "CC-L7", "needs TURN=1 (a model call that uses the tool)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CC-L7", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "CC-L7", err.Error(), where)
		return
	}
	k := kindOf("claude")
	model, ok := liveModel("claude")
	if !ok {
		report("FAIL", "CC-L7", "obor init's starter list has no claude model", at("internal/setup/models.go", "var StarterModels")+", T-910")
		return
	}
	start, err := l.launchOf("claude", model, real, nil, nil)
	if err != nil {
		report("FAIL", "CC-L7", "the launch of "+model+" cannot be built: "+err.Error(), at("internal/config/models.go", "func (m Model) Launch")+", T-910")
		return
	}
	sid := uuid()
	argv := argvOf(k, agents.Start{Kit: real, Args: start.args, Session: sid})
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-claude-mcp", "claude", pane, argv, 30*time.Second)
	ready := l.readyAfter(s, t0, "idle")
	if ready == 0 {
		report("FAIL", "CC-L7", "claude did not come up for the real server: "+tail(l.visible(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	// Claude creates a session's transcript at its first prompt (CAP §2.4), so the case reads it once the
	// turn's tool result is there; the kind's own pattern names it (the start names the session id).
	path := k.Transcript(l.envOf, sid)
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": mcpPrompt}, 15*time.Second); err != nil {
		report("FAIL", "CC-L7", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	text, ok := waitTranscript(180*time.Second, func() string { return transcripts(path) }, mcpJobHead, mcpMarker)
	st := k.Stop()
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	fact := l.mcpFact("the real `obor mcp`'s job_next result reached the session transcript under "+filepath.Dir(path), text, ok)
	if ok {
		report("PASS", "CC-L7", fact, where)
	} else {
		report("FAIL", "CC-L7", fact, where)
	}
}

// manifestPlugin is a plugin dir for --plugin-dir whose manifest declares a second MCP server: the stub as
// `mcp manifest`.
func (l *lab) manifestPlugin() (string, error) {
	dir := filepath.Join(l.root, "plugin")
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		return "", err
	}
	b, _ := json.MarshalIndent(map[string]any{
		"name": "obor-conformance", "version": "0.0.1", "description": "obor conformance: a manifest MCP server",
		"mcpServers": map[string]any{"conf-manifest": map[string]any{
			"command": filepath.Join(l.kit, "bin", "obor"), "args": []string{"mcp", "manifest"}}},
	}, "", "  ")
	return dir, os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), b, 0o644)
}

// trustDialog: CC-L5's trust dialog against the driver's trustRE, and H-L2 there (agent.prompt refused, nothing typed;
// pane.send_input typed, which answers the dialog). Whether a trust dialog showed.
func trustDialog(l *lab, pane string, s started) bool {
	whereT := at("internal/agents/agents.go", "var trustRE") + ", CAP §2.1"
	whereB := at(launchGo, "l.H.Prompt(") + ", " + at(socketGo, "func (s *Socket) Prompt") + ", F3.3"
	trust := sourceRegexp("internal/agents/agents.go", "trustRE")
	if trust == nil {
		report("FAIL", "CC-L5", "internal/agents/agents.go has no trustRE to check", whereT)
		return false
	}
	var screen string
	shown := poll(10*time.Second, func() bool {
		screen = l.visible(pane)
		return strings.Contains(strings.ToLower(screen), "trust")
	})
	if !shown {
		report("SKIP", "CC-L5", "no trust dialog showed (the scratch dir is trusted already?): "+tail(screen, 3), whereT)
		report("SKIP", "H-L2", "no known dialog to prompt into", whereB)
		return false
	}
	if !trust.MatchString(screen) {
		report("FAIL", "CC-L5", "the trust dialog no longer matches trustRE "+trust.String()+": "+tail(screen, 8), whereT)
	} else {
		report("PASS", "CC-L5", "the trust dialog matches trustRE (agent.start answered "+orOK(s.err)+")", whereT)
	}
	// The wake targets the pane (launch.go); while herdr's launch is pending the pane has no named agent yet, so the
	// agent's name is tried too.
	poll(15*time.Second, func() bool {
		a, err := l.agent(s.name)
		return err == nil && !a.LaunchPending && a.Status == "blocked"
	})
	before, _ := l.agent(pane)
	var answers []string
	refused := true
	for _, target := range []string{pane, s.name} {
		_, perr := l.call("agent.prompt", map[string]any{"target": target, "text": "obor-conformance"}, 10*time.Second)
		answers = append(answers, target+": "+orOK(perr))
		refused = refused && perr != nil
	}
	time.Sleep(time.Second)
	after := l.visible(pane)
	untouched := trust.MatchString(after) && !l.atShell(pane)
	_, ierr := l.call("pane.send_input", map[string]any{"pane_id": pane, "keys": []string{"down", "enter"}}, 10*time.Second)
	answered := poll(10*time.Second, func() bool { return !trust.MatchString(l.visible(pane)) })
	fact := fmt.Sprintf("Claude's trust dialog (the pane's agent: status %s, launch_pending %t): agent.prompt answered %s, the dialog %s; pane.send_input (down, enter) answered %v and %s",
		orNone(before.Status), before.LaunchPending, strings.Join(answers, "; "), map[bool]string{true: "untouched", false: "changed"}[untouched], orOK(ierr),
		map[bool]string{true: "answered the dialog", false: "did not answer it"}[answered])
	switch {
	case !refused || !untouched:
		report("FAIL", "H-L2", fact+": agent.prompt does not refuse a blocked agent", whereB)
	case ierr != nil || !answered:
		report("FAIL", "H-L2", fact, whereB)
	default:
		report("PASS", "H-L2", fact+": a wake through agent.prompt cannot type into a dialog", whereB)
	}
	return true
}

// ccL1: the strict start's obor server sees the identity env and runs in the lane.
func ccL1(l *lab, pane string, mcp []record, where string) {
	if len(mcp) == 0 {
		report("FAIL", "CC-L1", "the strict start ran no obor MCP server (the kit's bin/obor mcp) in 20s", where)
		return
	}
	r := mcp[0]
	var bad []string
	for k, v := range map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane, agents.Pin: "1"} {
		if r.Env[k] != v {
			bad = append(bad, fmt.Sprintf("%s=%q (want %s)", k, r.Env[k], v))
		}
	}
	if !same(r.Cwd, l.lane) {
		bad = append(bad, "cwd "+r.Cwd+", not the lane")
	}
	slices.Sort(bad)
	if len(bad) > 0 {
		report("FAIL", "CC-L1", "the obor server: "+strings.Join(bad, ", "), where)
		return
	}
	report("PASS", "CC-L1", fmt.Sprintf("strict start: the obor server sees OBOR_ROLE, OBOR_LANE, OBOR_PANE, %s and runs in the lane (cwd %s)", agents.Pin, r.Cwd), where)
}

// ccL3: --settings env reaches the hooks and the MCP server.
func ccL3(mcp, hooks []record) {
	where := at(claudeStart, `"--settings"`) + ", P8, CAP §2.3"
	if len(mcp) == 0 || len(hooks) == 0 {
		report("FAIL", "CC-L3", fmt.Sprintf("no records to read (%d MCP, %d SessionStart)", len(mcp), len(hooks)), where)
		return
	}
	h, m := hooks[0].Env["OBOR_CONF_X"], mcp[0].Env["OBOR_CONF_X"]
	if h != "1" || m != "1" {
		report("FAIL", "CC-L3", fmt.Sprintf(`--settings {"env":{"OBOR_CONF_X":"1"}}: the hook sees %q, the MCP server %q`, h, m), where)
		return
	}
	report("PASS", "CC-L3", `--settings {"env":{"OBOR_CONF_X":"1"}} reaches the SessionStart hook and the MCP server`, where)
}

// ccTurn (TURN=1): one "Reply with exactly OK" posted to the session's inbox in the driver's envelope (Deliver):
// it starts a turn (CC-L4) and the Stop hook carries last_assistant_message (CC-L6).
func ccTurn(l *lab, k agents.Kind, hooks []record) {
	where4 := at(claudeGo, "func deliver(") + ", F4.2"
	where6 := "internal/guard/stop.go, CAP §2.3"
	if len(hooks) == 0 {
		report("FAIL", "CC-L4", "no SessionStart record to read the inbox from", where4)
		report("SKIP", "CC-L6", "no turn", where6)
		return
	}
	rec := k.InboxRecord(func(n string) string { return hooks[0].Env[n] })
	d, ok := k.Deliver("Reply with exactly OK", rec)
	if !ok {
		report("FAIL", "CC-L4", "the SessionStart hook env names no messaging socket (CLAUDE_CODE_MESSAGING_SOCKET)", where4)
		report("SKIP", "CC-L6", "no turn", where6)
		return
	}
	if err := post(d.Socket, d.Lines); err != nil {
		report("FAIL", "CC-L4", "posting to the inbox: "+err.Error(), where4)
		report("SKIP", "CC-L6", "no turn", where6)
		return
	}
	stops := l.waitRecords("hook", "Stop", 120*time.Second)
	if len(stops) == 0 {
		report("FAIL", "CC-L4", "the envelope (auth + user line) started no turn in 120s under --permission-mode auto", where4)
		report("SKIP", "CC-L6", "no turn", where6)
		return
	}
	report("PASS", "CC-L4", "the envelope (auth + user line) started a turn under --permission-mode auto", where4)
	p := stops[0].payload()
	if strings.TrimSpace(p.LastMessage) == "" {
		report("FAIL", "CC-L6", "the Stop payload has no last_assistant_message", where6)
		return
	}
	report("PASS", "CC-L6", fmt.Sprintf("the Stop payload carries last_assistant_message %q (StopFailure stays docs-only)", p.LastMessage), where6)
}

// ccL8 (H3): completion_seq on agent.get across two short turns of one Claude agent: the value after the start,
// after the inbox's turn and after a second typed turn, whether it grew, and what herdr says about detection. Returns
// the value after turn 1 (the restart probe compares a fresh agent's with it).
func ccL8(l *lab, pane string, start *uint64, turn bool) *uint64 {
	where := at(socketGo, "completion_seq") + ", H3, F4.2"
	if !turn {
		report("SKIP", "CC-L8", "needs TURN=1 (two short model calls)", where)
		return nil
	}
	if err := l.waitIdle(pane, 60*time.Second); err != nil {
		report("FAIL", "CC-L8", "after the inbox's turn the agent is not idle: "+err.Error(), where)
		return nil
	}
	turn1, err := l.completionSeq(pane)
	if err != nil {
		report("FAIL", "CC-L8", "agent.get after turn 1: "+err.Error(), where)
		return nil
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
		report("FAIL", "CC-L8", "the second turn: agent.prompt: "+err.Error(), where)
		return nil
	}
	if err := l.waitTurn(pane, turn1, 120*time.Second); err != nil {
		report("FAIL", "CC-L8", "the second turn did not finish: "+err.Error(), where)
		return nil
	}
	turn2, err := l.completionSeq(pane)
	if err != nil {
		report("FAIL", "CC-L8", "agent.get after turn 2: "+err.Error(), where)
		return nil
	}
	a, _ := l.agent(pane)
	fact := fmt.Sprintf("completion_seq on agent.get of one Claude agent: %s after the start, %s after turn 1, %s after turn 2 (grew: %t, %t); screen_detection_skipped %t, herdr's agent_session %s",
		seqFact(start), seqFact(turn1), seqFact(turn2), grew(start, turn1), grew(turn1, turn2), a.ScreenSkipped, sessionFact(a.Session))
	report("PASS", "CC-L8", fact, where)
	return turn1
}

// ccL8Restart (H3): completion_seq of a fresh Claude agent in the pane the first one was quit from, after one
// typed turn: a per-agent counter reads the quit agent's after-one-turn value or below, a server-wide one goes on.
func ccL8Restart(l *lab, pane string, oldTurn1 *uint64, turn bool) {
	where := at(socketGo, "completion_seq") + ", H3"
	if !turn {
		return
	}
	if err := l.waitIdle(pane, 30*time.Second); err != nil {
		report("FAIL", "CC-L8", "the fresh agent is not idle for the restart probe: "+err.Error(), where)
		return
	}
	start, err := l.completionSeq(pane)
	if err != nil {
		report("FAIL", "CC-L8", "agent.get of the fresh agent: "+err.Error(), where)
		return
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
		report("FAIL", "CC-L8", "the fresh agent's turn: agent.prompt: "+err.Error(), where)
		return
	}
	if err := l.waitTurn(pane, start, 120*time.Second); err != nil {
		report("FAIL", "CC-L8", "the fresh agent's turn did not finish: "+err.Error(), where)
		return
	}
	after, err := l.completionSeq(pane)
	if err != nil {
		report("FAIL", "CC-L8", "agent.get after the fresh agent's turn: "+err.Error(), where)
		return
	}
	fact := fmt.Sprintf("a fresh Claude start in the pane the first one was quit from: completion_seq %s after it was ready, %s after its first turn; the quit agent read %s after its first turn",
		seqFact(start), seqFact(after), seqFact(oldTurn1))
	switch {
	case oldTurn1 == nil || after == nil:
		fact += "; not comparable (a null reading after a turn)"
	case *after <= *oldTurn1:
		fact += "; per agent: the counter restarts with the agent"
	default:
		fact += "; not per agent: the counter goes on across the restart"
	}
	report("PASS", "CC-L8", fact, where)
}

// waitIdle waits until the agent in pane reads idle.
func (l *lab) waitIdle(pane string, d time.Duration) error {
	var a agentInfo
	if !poll(d, func() bool {
		var err error
		a, err = l.agent(pane)
		return err == nil && a.Status == "idle"
	}) {
		return fmt.Errorf("status %s after %.0fs", orNone(a.Status), d.Seconds())
	}
	return nil
}

// waitTurn waits for a turn an agent.prompt started to finish: the agent leaves idle (or completion_seq grows) and reads
// idle again. before is its completion_seq when the prompt went in.
func (l *lab) waitTurn(pane string, before *uint64, d time.Duration) error {
	started := false
	var a agentInfo
	deadline := time.Now().Add(d)
	for {
		var err error
		a, err = l.agent(pane)
		if err != nil {
			return err
		}
		if a.Status != "idle" || grew(before, a.CompletionSeq) {
			started = true
		}
		if started && a.Status == "idle" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("status %s, completion_seq %s after %.0fs", orNone(a.Status), seqFact(a.CompletionSeq), d.Seconds())
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// post writes lines to the unix socket path.
func post(path string, lines []string) error {
	c, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	for _, line := range lines {
		if _, err := c.Write([]byte(line + "\n")); err != nil {
			return err
		}
	}
	time.Sleep(500 * time.Millisecond) // let the receiver read before the close
	return nil
}

// ccResume: a resume's argv keeps --settings and obor's --mcp-config; with TURN=1 (a session has no transcript before
// its first turn) the resume runs and its SessionStart (source resume) and MCP server are seen.
func ccResume(l *lab, k agents.Kind, pane string, base []string, settings map[string]any, sid string, turn bool) {
	where := at(claudeStart, "func start(") + ", F1.1"
	argv := argvOf(k, agents.Start{Kit: l.kit, Args: base, Settings: settings, StrictMCP: true, Resume: sid})
	if !slices.Contains(argv, "--settings") || !slices.Contains(argv, "--mcp-config") || !slices.Contains(argv, "--resume") {
		report("FAIL", "CC-L1", "the resume argv drops --settings or --mcp-config: "+strings.Join(argv, " "), where)
		return
	}
	if !turn {
		report("PASS", "CC-L1", "the resume argv keeps --settings and --mcp-config (run live with TURN=1: no transcript to resume before a turn)", where)
		return
	}
	l.fresh()
	s := l.start("conf-claude-resume", "claude", pane, argv, 30*time.Second)
	hooks := l.waitRecords("hook", "SessionStart", 30*time.Second)
	mcp := l.waitRecords("mcp", "", 20*time.Second)
	st := k.Stop()
	defer func() {
		if _, err := l.quit(pane, st); err != nil {
			l.stopAgent(pane)
		}
	}()
	switch {
	case len(hooks) == 0:
		report("FAIL", "CC-L1", "the resume ran no SessionStart hook (start answered "+orOK(s.err)+")", where)
	case hooks[0].payload().Source != "resume" || hooks[0].payload().SessionID != sid:
		report("FAIL", "CC-L1", fmt.Sprintf("the resume's SessionStart: source %s, session %s (want resume, %s)",
			hooks[0].payload().Source, hooks[0].payload().SessionID, sid), where)
	case len(mcp) == 0 || mcp[0].Env["OBOR_CONF_X"] != "1":
		report("FAIL", "CC-L1", "the resume ran no obor MCP server with the settings env", where)
	default:
		report("PASS", "CC-L1", "--resume keeps --settings (SessionStart source resume, its env) and --mcp-config (the obor server runs)", where)
	}
}

// ccL9: a lane whose committed .claude/settings.json approves its .mcp.json server (enabledMcpjsonServers) stays
// strict, and that server joins obor's in the start's own --mcp-config (the repository's own obor, from the real kit):
// obor's job_next result reaches the transcript, the project's .mcp.json server (the stub, `mcp project`) starts
// beside it, and the session lists one obor server's tools: the plugin manifest's server (--plugin-dir) stays hidden.
func ccL9(l *lab, pane string, turn bool) {
	where := at(claudeStart, "func mcpConfig") + ", " + at(claudeStart, "func approvedServers") + ", T-1506"
	if !turn {
		report("SKIP", "CC-L9", "needs TURN=1 (a model call that uses the tool)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CC-L9", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "CC-L9", err.Error(), where)
		return
	}
	manifest, err := os.ReadFile(filepath.Join(".claude-plugin", "plugin.json"))
	if err != nil {
		report("FAIL", "CC-L9", "the plugin manifest: "+err.Error(), where)
		return
	}
	files := map[string]string{
		filepath.Join(real, ".claude-plugin", "plugin.json"): string(manifest),
		filepath.Join(l.lane, ".claude", "settings.json"):    `{"enabledMcpjsonServers":["conf_proj"]}`,
		filepath.Join(l.lane, ".mcp.json"): `{"mcpServers":{"conf_proj":{"command":` +
			strconv.Quote(filepath.Join(l.kit, "bin", "obor")) + `,"args":["mcp","project"]}}}`,
	}
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte(body), 0o644)
		}
		if err != nil {
			report("FAIL", "CC-L9", err.Error(), where)
			return
		}
	}
	defer func() {
		_ = os.RemoveAll(filepath.Join(l.lane, ".claude"))
		_ = os.Remove(filepath.Join(l.lane, ".mcp.json"))
	}()
	k := kindOf("claude")
	model, _ := liveModel("claude")
	start, err := l.launchOf("claude", model, real, nil, nil)
	if err != nil {
		report("FAIL", "CC-L9", "the launch of "+model+" cannot be built: "+err.Error(), where)
		return
	}
	if !slices.Contains(start.args, "--strict-mcp-config") {
		report("FAIL", "CC-L9", "the lane's enabledMcpjsonServers dropped --strict-mcp-config from the launch: "+strings.Join(start.args, " "), where)
		return
	}
	sid := uuid()
	argv := argvOf(k, agents.Start{Kit: real, Args: append(start.args, "--plugin-dir", real), Session: sid, Dir: l.lane,
		Read: os.ReadFile})
	var conf string
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == "--mcp-config" {
			conf = argv[i+1]
		}
	}
	if !strings.Contains(conf, `"conf_proj"`) || !strings.Contains(conf, `"obor"`) {
		report("FAIL", "CC-L9", "the strict start's --mcp-config names neither the project's approved server nor obor's: "+
			strings.Join(argv, " "), where)
		return
	}
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-claude-proj", "claude", pane, argv, 30*time.Second)
	if l.readyAfter(s, t0, "idle") == 0 {
		report("FAIL", "CC-L9", "claude did not come up: "+tail(l.visible(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	path := k.Transcript(l.envOf, sid)
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": mcpPrompt}, 15*time.Second); err != nil {
		report("FAIL", "CC-L9", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	text, ok := waitTranscript(180*time.Second, func() string { return transcripts(path) }, mcpJobHead, mcpMarker)
	proj := len(l.waitRecords("mcp", "project", 20*time.Second)) > 0
	st := k.Stop()
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	var jobNext, projTools []string
	for _, n := range mcpToolNames(text) {
		if strings.HasSuffix(n, "__job_next") {
			jobNext = append(jobNext, n)
		}
		if strings.Contains(n, "conf_proj") {
			projTools = append(projTools, n)
		}
	}
	fact := l.mcpFact(fmt.Sprintf("strict start with --mcp-config naming conf_proj and obor; obor's job_next "+
		"result in the transcript: %v; the .mcp.json server started: %v; job_next tools: %s; conf_proj tools: %s",
		ok, proj, orNone(strings.Join(jobNext, " ")), orNone(strings.Join(projTools, " "))), text, ok)
	if ok && proj && len(jobNext) == 1 && len(projTools) > 0 {
		report("PASS", "CC-L9", fact, where)
	} else {
		report("FAIL", "CC-L9", fact, where)
	}
}

// ccL10: a worker's start as obor launches one (the config's args, a trimmed settings file whose no_subagents deny names
// the subagent tools) runs one turn that calls job_next on the repository's own `obor mcp`: the call reaches the lab's
// serve, and the tool lists the CLI sent the model carry neither Agent nor Workflow. The start is config.Model.Launch's,
// one call with the real kit and the session obor names, so a start the case's own flags bought is not a pass.
func ccL10(l *lab, pane string) {
	where := at(claudeStart, "func start(") + ", " + at("internal/config/models.go", "func (m Model) LaunchOf") +
		", " + at("docs/design.md", "runs no subagents")
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CC-L10", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "CC-L10", err.Error(), where)
		return
	}
	cfg := l.config()
	if cfg == nil {
		report("FAIL", "CC-L10", "the lab project's config does not load", where)
		return
	}
	model, ok := liveModel("claude")
	if !ok {
		report("FAIL", "CC-L10", "obor init's starter list has no claude model", where)
		return
	}
	m, ok := cfg.Model(model)
	if !ok {
		report("FAIL", "CC-L10", "the lab project's config has no model "+model, where)
		return
	}
	k := kindOf("claude")
	kindArgs := cfg.KindEntry("claude").Args
	sid := uuid()
	launch, err := m.Launch("worker", agents.Start{Agent: "live", Kit: real, Dir: l.lane, Root: l.main, Env: l.envOf,
		Session: sid, WriteState: project.StateWriter(l.main)})
	if err != nil {
		report("FAIL", "CC-L10", "the worker launch of "+model+": "+err.Error(), where)
		return
	}
	argv := launch.Args
	settingsPath := flagValue(argv, "--settings")
	var settings []byte
	if settingsPath != "" {
		settings, _ = os.ReadFile(settingsPath)
	}
	deny := deniedTools(settings)
	argsIn := seqIn(argv, kindArgs)
	switch {
	case len(settings) == 0:
		report("FAIL", "CC-L10", fmt.Sprintf("the worker launch names no settings file to read (--settings %q)", settingsPath), where)
		return
	case flagValue(argv, "--setting-sources") != "project,local":
		report("FAIL", "CC-L10", fmt.Sprintf("the worker launch's --setting-sources %q does not trim the user's settings",
			flagValue(argv, "--setting-sources")), where)
		return
	case len(kindArgs) == 0 || !argsIn:
		report("FAIL", "CC-L10", fmt.Sprintf("the worker launch does not carry the config's agents.kinds.claude.args %q: %s",
			strings.Join(kindArgs, " "), strings.Join(argv, " ")), where)
		return
	case !slices.Contains(deny, "Agent") || !slices.Contains(deny, "Workflow"):
		report("FAIL", "CC-L10", fmt.Sprintf("the settings file's deny %q does not name both Agent and Workflow",
			strings.Join(deny, " ")), where)
		return
	}

	calls := jobNexts(l)
	t0 := time.Now()
	s := l.start("conf-claude-worker", "claude", pane, argv, 30*time.Second)
	if l.readyAfter(s, t0, "idle") == 0 {
		report("FAIL", "CC-L10", "claude did not come up for the worker launch: "+answer(s)+"; "+tail(l.visible(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	path := k.Transcript(l.envOf, sid)
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": mcpPrompt}, 15*time.Second); err != nil {
		report("FAIL", "CC-L10", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	text, ok := waitTranscript(180*time.Second, func() string { return transcripts(path) }, mcpJobHead, mcpMarker)
	st := k.Stop()
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	tools, shapes := sessionToolNames(text)
	reached := jobNexts(l) > calls
	fact := fmt.Sprintf("a worker's launch (--setting-sources project,local, settings file %s whose deny lists %s, "+
		"agents.kinds.claude.args %s) ran one turn: the stub serve was asked %s; %d API request shapes list %d tools: %s",
		settingsPath, strings.Join(deny, " "), strings.Join(kindArgs, " "), orNone(strings.Join(l.app.asked(), " ")),
		shapes, len(tools), orNone(strings.Join(tools, " ")))
	switch {
	case !ok:
		fact += "; no job_next result reached the session record: " + tail(text, 3)
	case !reached:
		fact += "; no job_next call reached the stub serve"
	case shapes == 0 || len(tools) == 0:
		fact += "; the session record names no API request's tool list"
	case slices.Contains(tools, "Agent") || slices.Contains(tools, "Workflow"):
		fact += "; the tool list still offers the subagent tools"
	}
	if ok && reached && shapes > 0 && len(tools) > 0 && !slices.Contains(tools, "Agent") && !slices.Contains(tools, "Workflow") {
		report("PASS", "CC-L10", fact, where)
	} else {
		report("FAIL", "CC-L10", fact, where)
	}
}

// ccL11 (TURN=1): a worker's start as obor launches one (config.Model.Launch with the real kit, as CC-L10) sees the
// project's ui-sdk skill in the lab's lane (live_skill.go): Claude reads .claude/skills, the symlink to
// .agents/skills, under the worker's --setting-sources project,local.
func ccL11(l *lab, pane string, turn bool) {
	where := at(claudeStart, "func start(") + ", " + at("skills/lead/agent-setup.md", "| a skill |") + ", T-1768"
	if !turn {
		report("SKIP", "CC-L11", "needs TURN=1 (a model call)", where)
		return
	}
	if err := l.installSkill(); err != nil {
		report("FAIL", "CC-L11", err.Error(), where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CC-L11", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "CC-L11", err.Error(), where)
		return
	}
	model, ok := liveModel("claude")
	if !ok {
		report("FAIL", "CC-L11", "obor init's starter list has no claude model", where)
		return
	}
	m, ok := l.config().Model(model)
	if !ok {
		report("FAIL", "CC-L11", "the lab project's config has no model "+model, where)
		return
	}
	k := kindOf("claude")
	sid := uuid()
	launch, err := m.Launch("worker", agents.Start{Agent: "live", Kit: real, Dir: l.lane, Root: l.main, Env: l.envOf,
		Session: sid, WriteState: project.StateWriter(l.main)})
	if err != nil {
		report("FAIL", "CC-L11", "the worker launch of "+model+": "+err.Error(), where)
		return
	}
	t0 := time.Now()
	s := l.start("conf-claude-skill", "claude", pane, launch.Args, 30*time.Second)
	if l.readyAfter(s, t0, "idle") == 0 {
		report("FAIL", "CC-L11", "claude did not come up for the worker launch: "+answer(s)+"; "+tail(l.visible(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	path := k.Transcript(l.envOf, sid)
	fact, ok := l.skillTurn(pane, func() string { return transcripts(path) })
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	if ok {
		report("PASS", "CC-L11", fact, where)
	} else {
		report("FAIL", "CC-L11", fact, where)
	}
}

// claudeWaitPlugin writes a plugin dir holding the kit's own hooks/hooks.json (its wait hooks) and a bin/obor that
// runs the repository's obor (realKit's wrapper: it records each hook's stdin and runs the built binary), and returns
// its path: the wait row starts Claude with it so the shipped hooks reach the built `obor hook wait`.
func claudeWaitPlugin(l *lab, real string) (string, error) {
	dir := filepath.Join(l.root, "wait-plugin")
	hooks, err := os.ReadFile(filepath.Join("hooks", "hooks.json"))
	if err != nil {
		return "", err
	}
	manifest := `{"name":"obor-wait","version":"0.0.1","description":"obor conformance: the kit's wait hooks"}` + "\n"
	wrapper := "#!/bin/bash\nexec " + shq(filepath.Join(real, "bin", "obor")) + ` "$@"` + "\n"
	for path, body := range map[string]string{
		filepath.Join(dir, ".claude-plugin", "plugin.json"): manifest,
		filepath.Join(dir, "hooks", "hooks.json"):           string(hooks),
		filepath.Join(dir, "bin", "obor"):                   wrapper,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		mode := os.FileMode(0o644)
		if filepath.Base(path) == "obor" {
			mode = 0o755
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// WAIT-claude: the kit's hooks/hooks.json reports one question to serve through `obor hook wait`: a start from
// PermissionRequest (type question, the question's text) and an end from PostToolUse on AskUserQuestion. The prompt
// asks one question in the lane's worker session, which the row answers by its digit (2, Green). A model that opens
// no dialog SKIPs the row (never WARN or PASS): scripts/conformance-live records a tool's version only with no fail or
// skip.
func claudeWaitRow(l *lab, pane string, turn bool) {
	where := at("hooks/hooks.json", `"PermissionRequest"`) + ", " + at("internal/guard/stopfailure.go", "func Wait(")
	if !turn {
		report("SKIP", "WAIT-claude", "needs TURN=1 (a model call)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "WAIT-claude", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "WAIT-claude", err.Error(), where)
		return
	}
	plugin, err := claudeWaitPlugin(l, real)
	if err != nil {
		report("FAIL", "WAIT-claude", "the wait plugin: "+err.Error(), where)
		return
	}
	k := kindOf("claude")
	sid := uuid()
	argv := argvOf(k, agents.Start{Args: []string{"--model", "haiku", "--permission-mode", "auto", "--plugin-dir", plugin},
		Session: sid, StrictMCP: true})
	t0 := time.Now()
	s := l.start("conf-claude-wait", "claude", pane, argv, 30*time.Second)
	if l.readyAfter(s, t0, "idle") == 0 {
		report("FAIL", "WAIT-claude", "claude did not come up: "+answer(s)+"; "+tail(l.visible(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	defer func() {
		if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}()
	from := len(l.app.waitReqs())
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "[obor conf] " + waitAsk}, 15*time.Second); err != nil {
		report("FAIL", "WAIT-claude", "agent.prompt: "+err.Error(), where)
		return
	}
	var start wire.WaitReq
	found := poll(120*time.Second, func() bool {
		for _, w := range l.app.waitReqs()[from:] {
			if w.Event == wire.WaitStart && w.Session == sid {
				start = w
				return true
			}
		}
		return false
	})
	if !found {
		dialog := waitFrame(l.visible(pane)) != ""
		fact := fmt.Sprintf("no wait start reached serve in 120 s; dialog on screen: %t; screen: %s", dialog, tail(l.visible(pane), 6))
		if dialog {
			report("FAIL", "WAIT-claude", fact, where)
		} else {
			report("SKIP", "WAIT-claude", "the model opened no dialog: "+fact, where)
		}
		return
	}
	if start.Agent != "cf-l-01" || start.Role != "worker" || start.Type != "question" || !strings.Contains(start.Text, "colour") {
		report("FAIL", "WAIT-claude", fmt.Sprintf("the hook's wait start %+v: want cf-l-01's question with its text", start), where)
		return
	}
	if !poll(30*time.Second, func() bool { return waitFrame(l.visible(pane)) != "" }) {
		report("FAIL", "WAIT-claude", "the wait start reached serve but no dialog showed: "+tail(l.visible(pane), 6), where)
		return
	}
	if err := l.keys(pane, "2"); err != nil {
		report("FAIL", "WAIT-claude", "the answer key: "+err.Error(), where)
		return
	}
	var end wire.WaitReq
	ended := poll(90*time.Second, func() bool {
		for _, w := range l.app.waitReqs()[from:] {
			if w.Event == wire.WaitEnd && w.Session == sid {
				end = w
				return true
			}
		}
		return false
	})
	if !ended {
		report("FAIL", "WAIT-claude", fmt.Sprintf("serve got the question start %+v but no end in 90 s after key 2; waits: %+v; screen: %s",
			start, l.app.waitReqs()[from:], tail(l.visible(pane), 6)), where)
		return
	}
	report("PASS", "WAIT-claude", fmt.Sprintf("serve got the wait start and end through obor hook wait from the kit's hooks.json: start %s type %s text %q, end %s id %q, for cf-l-01's session %s",
		start.Event, start.Type, start.Text, end.Event, end.ID, sid), where)
}

// flagValue is flag's value in argv ("" when argv names no flag or no value after it).
func flagValue(argv []string, flag string) string {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == flag {
			return argv[i+1]
		}
	}
	return ""
}

// seqIn: seq appears in list as one contiguous run.
func seqIn(list, seq []string) bool {
	if len(seq) == 0 {
		return false
	}
	for i := 0; i+len(seq) <= len(list); i++ {
		if slices.Equal(list[i:i+len(seq)], seq) {
			return true
		}
	}
	return false
}

// jobNexts is how many job_next calls the lab's stub serve has answered.
func jobNexts(l *lab) int {
	n := 0
	for _, method := range l.app.asked() {
		if method == wire.MethodJobNext {
			n++
		}
	}
	return n
}
