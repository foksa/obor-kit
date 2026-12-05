//go:build conformance

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/herdr"
)

// The owner prompt's rows (TURN=1; internal/app/ownerprompt.go): serve types the owner's own prompt untagged into an
// agent's pane through its terminal's Prompter behind port.Control's rule, the input line kept. Each row types through
// that same path on the lab's herdr (ownerPrompt) into an idle agent that runs no wrong-tab guard (a lead, a role
// agent, or a kind with no hook), and reads the agent's answer off the screen (pi: its session files, its view stops
// following the latest message): a marker the prompt asks for that its own text does not carry.
//   - OP-L1: the prompt runs a turn;
//   - OP-L2: a draft in the input box stays and the prompt lands after it (the two halves make one request);
//   - OP-L3: a 2 KB text arrives whole (its request is at its end), 8 KB and 16 KB as facts: herdr's PromptMax;
//   - OP-L4: a three-line text is one prompt (the agent counts three lines), or each line its own submit;
//   - OP-L5: on a lead whose prompt hook tells a typed prompt (Claude, OpenCode, pi), the hook reports it to serve
//     (owner_typed).

// opWhere is the owner prompt rows' code: serve's send and the terminal's typing.
var opWhere = at("internal/app/ownerprompt.go", "func (a *App) ownerPromptCall") + ", " + at("internal/herdr/socket.go",
	"func (s *Socket) Prompt") + ", " + at("internal/terminal/terminal.go", "PromptMax:")

// ownerPrompt types text into pane as serve types an owner prompt: port.Control's rule in front of herdr's
// agent.prompt (internal/herdr), the input line kept (clear false).
func (l *lab) ownerPrompt(pane, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := port.Control(&herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}).Prompt(ctx, pane, text, false)
	return err
}

// answered waits up to d for the agent's answer mark<number> in what read returns (spaces or markdown stars between
// them allowed): mark and the number, "" when none came.
func answered(read func() string, mark string, d time.Duration) string {
	re := regexp.MustCompile(mark + `[\s*]*([0-9]+)`)
	var m string
	poll(d, func() bool {
		if s := re.FindStringSubmatch(read()); s != nil {
			m = mark + s[1]
		}
		return m != ""
	})
	return m
}

// settle waits for the agent in pane to take a prompt again (idle or done), the turn's answer drawn.
func (l *lab) settle(pane string) {
	poll(90*time.Second, func() bool { a, err := l.agent(pane); return err == nil && (a.Status == "idle" || a.Status == "done") })
	time.Sleep(2 * time.Second)
}

// promptRows is OP-L1..OP-L4 on the idle agent of kind in pane; read is where its answers show (nil: the pane's recent
// screen).
func promptRows(l *lab, kind, pane string, read func() string) {
	if read == nil {
		read = func() string { return l.screen(pane) }
	}
	l.settle(pane)
	// OP-L1: one prompt, one turn.
	if err := l.ownerPrompt(pane, "Compute 17+25 and reply with only the letters OPA followed by the result."); err != nil {
		report("FAIL", "OP-L1", kind+": the owner prompt was refused: "+err.Error(), opWhere)
	} else if m := answered(read, "OPA", 120*time.Second); m != "OPA42" {
		report("FAIL", "OP-L1", fmt.Sprintf("%s: no answer OPA42 to the owner prompt in 120s (answer %q); screen: %s", kind, m, tail(l.screen(pane), 12)), opWhere)
	} else {
		report("PASS", "OP-L1", kind+": an owner prompt typed into the idle agent ran a turn (it answered OPA42)", opWhere)
	}
	l.settle(pane)

	// OP-L4: a three-line text.
	multi := "This message has three lines.\nThis is the second line.\nReply with only the letters OPD followed by the number of lines in this message."
	if err := l.ownerPrompt(pane, multi); err != nil {
		report("FAIL", "OP-L4", kind+": the multi-line owner prompt was refused: "+err.Error(), opWhere)
	} else {
		switch m := answered(read, "OPD", 120*time.Second); m {
		case "OPD3":
			report("PASS", "OP-L4", kind+": a three-line owner prompt is one prompt (the agent counted 3 lines: OPD3)", opWhere)
		case "":
			report("FAIL", "OP-L4", kind+": no OPD<n> answer to the three-line owner prompt in 120s; screen: "+tail(l.screen(pane), 8), opWhere)
		default:
			report("FAIL", "OP-L4", kind+": the three-line owner prompt did not arrive as one prompt (the agent answered "+m+
				"): its lines were submitted on their own; screen: "+tail(l.screen(pane), 8), opWhere)
		}
	}
	l.settle(pane)

	// OP-L2: a draft in the box, the prompt after it.
	const draft = "Compute 30+12, then"
	if _, err := l.call("pane.send_input", map[string]any{"pane_id": pane, "text": draft}, 10*time.Second); err != nil {
		report("FAIL", "OP-L2", kind+": the draft could not be typed: "+err.Error(), opWhere)
	} else {
		time.Sleep(time.Second)
		if err := l.ownerPrompt(pane, " reply with only the letters OPB followed by the result."); err != nil {
			report("FAIL", "OP-L2", kind+": the owner prompt after a draft was refused: "+err.Error(), opWhere)
		} else if m := answered(read, "OPB", 120*time.Second); m != "OPB42" {
			report("FAIL", "OP-L2", fmt.Sprintf("%s: the draft %q and the owner prompt after it did not make one request (answer %q); screen: %s",
				kind, draft, m, tail(l.screen(pane), 6)), opWhere)
		} else {
			report("PASS", "OP-L2", fmt.Sprintf("%s: a draft (%q) stays in the box and the owner prompt lands after it: one request (OPB42)",
				kind, draft), opWhere)
		}
	}
	l.settle(pane)

	opL3(l, kind, pane, read)
}

// opL3 is OP-L3: long texts, their request at the end.
func opL3(l *lab, kind, pane string, read func() string) {
	var whole, cut []string
	for _, c := range []struct {
		size   int
		marker string
	}{{2048, "OPC"}, {8192, "OPF"}, {16384, "OPG"}} {
		const head = "This is one long message from me, the user, to test long prompts: the filler words carry no task and my request is at its end. "
		ask := " My request: compute 50-8 and reply with only the letters " + c.marker + " followed by the result."
		text := head + longText(c.size-len(head)-len(ask)) + ask
		err := l.ownerPrompt(pane, text)
		m := ""
		if err == nil {
			m = answered(read, c.marker, 120*time.Second)
		}
		fact := fmt.Sprintf("%d bytes", len(text))
		switch {
		case err != nil:
			cut = append(cut, fact+" refused ("+err.Error()+")")
		case m != c.marker+"42":
			cut = append(cut, fact+" not whole (answer "+orNone(m)+")")
			_ = l.keys(pane, "esc") // a cut text may leave the rest in the box or a turn running
			_ = l.keys(pane, "ctrl+u")
		default:
			whole = append(whole, fact)
		}
		l.settle(pane)
	}
	fact := fmt.Sprintf("%s through herdr: whole: %s; not whole: %s", kind, orNone(strings.Join(whole, ", ")),
		orNone(strings.Join(cut, ", ")))
	if slices.Contains(whole, "2048 bytes") {
		report("PASS", "OP-L3", fact, opWhere)
	} else {
		report("FAIL", "OP-L3", fact+"; screen: "+tail(l.screen(pane), 4), opWhere)
	}
}

// longText is n bytes of filler words that ask nothing (n ≤ 0: none).
func longText(n int) string {
	const words = "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau. "
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(words)
	}
	return b.String()[:max(n, 0)]
}

// leadTyped is OP-L5 on the lead of kind in pane, its prompt hook the kit's own and the lab's stub serve answering:
// an owner prompt typed into it makes the hook report the owner's typed prompt (owner_typed).
func leadTyped(l *lab, kind, pane string, read func() string) {
	if read == nil {
		read = func() string { return l.screen(pane) }
	}
	where := at("internal/guard/prompt.go", "func typedByPerson") + ", " + opWhere
	l.settle(pane)
	count := func() int {
		n := 0
		for _, m := range l.app.asked() {
			if m == wire.MethodOwnerTyped {
				n++
			}
		}
		return n
	}
	before := count()
	if err := l.ownerPrompt(pane, "Compute 40+2 and reply with only the letters OPE followed by the result."); err != nil {
		report("FAIL", "OP-L5", kind+": the owner prompt to the lead was refused: "+err.Error(), where)
		return
	}
	m := answered(read, "OPE", 120*time.Second)
	reported := poll(20*time.Second, func() bool { return count() > before })
	switch {
	case !reported:
		report("FAIL", "OP-L5", fmt.Sprintf("%s: the lead's prompt hook did not report the owner prompt as typed (no owner_typed; answer %q); serve was asked %s",
			kind, m, orNone(strings.Join(l.app.asked(), " "))), where)
	case m != "OPE42":
		report("FAIL", "OP-L5", kind+": the hook reported owner_typed but the lead gave no answer OPE42; screen: "+tail(l.screen(pane), 6), where)
	default:
		report("PASS", "OP-L5", kind+": the lead's prompt hook reported the owner prompt as the owner's typed prompt (owner_typed) and the lead answered OPE42", where)
	}
	l.settle(pane)
}

// promptSkip reports the owner prompt rows SKIP with why: OP-L1..OP-L4, and OP-L5 for a kind whose lead hook tells
// a typed prompt (lead).
func promptSkip(lead bool, why string) {
	ids := []string{"OP-L1", "OP-L2", "OP-L3", "OP-L4"}
	if lead {
		ids = append(ids, "OP-L5")
	}
	for _, id := range ids {
		report("SKIP", id, why, opWhere)
	}
}

// ccOwnerPrompt (TURN=1) is the owner prompt rows on a Claude lead: OBOR_ROLE=lead in the main checkout, the kit
// the repository's own obor, its UserPromptSubmit hook the plugin's (hooks/hooks.json) run from that kit, the lab's
// stub serve answering it. The main checkout's trust dialog is answered as CC-L5 answers the lane's.
func ccOwnerPrompt(l *lab, turn bool) {
	if !turn {
		promptSkip(true, "needs TURN=1 (model calls)")
		return
	}
	real, err := l.realKit()
	if err != nil {
		promptSkip(true, "the repository's own obor is not built: "+err.Error())
		return
	}
	if err := l.startStubServe(); err != nil {
		promptSkip(true, err.Error())
		return
	}
	pane, err := l.workspace("conf-claude-lead", l.main)
	if err != nil {
		promptSkip(true, "no workspace in the main checkout: "+err.Error())
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "lead", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(l.main)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		promptSkip(true, fmt.Sprintf("the env line failed (status %d, %v)", st, err))
		return
	}
	hook := map[string]any{"type": "command", "timeout": 10,
		"command": "OBOR_NO_SELF_HOST=1 bash " + shq(filepath.Join(real, "bin", "obor")) + " hook user-prompt-submit"}
	settings := map[string]any{"hooks": map[string]any{"UserPromptSubmit": []any{map[string]any{"hooks": []any{hook}}}}}
	k := kindOf("claude")
	argv := argvOf(k, agents.Start{Kit: real, Args: []string{"--model", "haiku", "--permission-mode", "auto"}, Settings: settings})
	t0 := time.Now()
	s := l.start("conf-claude-lead", "claude", pane, argv, 30*time.Second)
	if poll(30*time.Second, func() bool {
		a, _ := l.agent(pane)
		return strings.Contains(strings.ToLower(l.visible(pane)), "trust this folder") || a.Status == "idle"
	}) && strings.Contains(strings.ToLower(l.visible(pane)), "trust this folder") {
		trusted := func() bool { return !strings.Contains(strings.ToLower(l.visible(pane)), "trust this folder") }
		for i := 0; i < 3 && !trusted(); i++ {
			time.Sleep(time.Second)
			_ = l.keys(pane, "down")
			time.Sleep(300 * time.Millisecond)
			_ = l.keys(pane, "enter")
			poll(5*time.Second, trusted)
		}
	}
	if l.readyAfter(s, t0, "idle") == 0 {
		promptSkip(true, "the Claude lead did not come up: "+tail(l.visible(pane), 6))
		l.stopAgent(pane)
		return
	}
	promptRows(l, "claude", pane, nil)
	leadTyped(l, "claude", pane, nil)
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}

// ocOwnerPrompt (TURN=1) is the owner prompt rows on an OpenCode lead: the lab's opencode model as the project's
// lead (so the lead's kind is opencode, whose hook tells a typed prompt), OBOR_ROLE=lead in the main checkout, the
// shipped lead launch (launchAs: its generated config loads the repository's own kit's plugin and `obor mcp`), the
// scratch XDG dirs, and the lab's stub serve answering the hooks.
func ocOwnerPrompt(l *lab, pane string, xdg map[string]string) {
	real, err := l.realKit()
	if err != nil {
		promptSkip(true, "the repository's own obor is not built: "+err.Error())
		return
	}
	if err := l.startStubServe(); err != nil {
		promptSkip(true, err.Error())
		return
	}
	model, ok := liveModel("opencode")
	if !ok {
		promptSkip(true, "obor init's starter list has no opencode model")
		return
	}
	if err := editAgents(l.main, func(_, roles map[string]any) { roles["lead"] = model }); err != nil {
		promptSkip(true, "the lead's model in the lab config: "+err.Error())
		return
	}
	start, err := l.launchAs("lead", l.main, "opencode", model, real, func(name string, data []byte) (string, error) {
		path := filepath.Join(l.root, "state", "lead-"+name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return path, os.WriteFile(path, data, 0o644)
	}, nil)
	if err != nil || start.env[ocConfigVar] == "" {
		promptSkip(true, fmt.Sprintf("the lead launch of %s names no generated config (%v, %v)", model, start.env, err))
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "lead", agents.PaneVar: pane}
	for name, v := range start.env {
		paneEnv[name] = v
	}
	for name, v := range xdg {
		paneEnv[name] = v
	}
	l.stopAgent(pane)
	if code, err := l.shell(pane, "cd "+shq(l.main)+" && unset OBOR_LANE && "+exports(paneEnv), 10*time.Second); err != nil || code != 0 {
		promptSkip(true, fmt.Sprintf("the env line failed (status %d, %v)", code, err))
		return
	}
	t0 := time.Now()
	s := l.start("conf-opencode-lead", "opencode", pane, start.args, 30*time.Second)
	if l.readyAfter(s, t0, "idle") == 0 || l.atShell(pane) {
		promptSkip(true, "the OpenCode lead did not come up: "+tail(l.screen(pane), 6))
		l.stopAgent(pane)
		return
	}
	promptRows(l, "opencode", pane, nil)
	leadTyped(l, "opencode", pane, nil)
	if code, err := l.quit(pane, kindOf("opencode").Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}
