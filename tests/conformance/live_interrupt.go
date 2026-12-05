//go:build conformance

package main

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"obor/internal/store"
)

// interruptMark is the part of the row's prompt a restored prompt keeps in the input line: hL14Prompt's shell command.
const interruptMark = "sleep 70"

// interruptOutputPrompt is the second timing's turn: it prints OBT42 (which its own text does not carry) before it runs
// the sleep, so the row can interrupt after the turn printed output.
const interruptOutputPrompt = hL14Prompt + " Before that, reply with only the letters OBT followed by 42."

// interruptTiming is one moment at which the row interrupts the working turn: as soon as it starts, or after it has
// printed output. The input line it leaves is the fact the row reports.
type interruptTiming struct {
	name   string // the timing in the fact line
	prompt string // the turn to interrupt
	mark   string // the letters the turn prints as its output ("" when the timing needs no output)
}

// interruptLiveRow is the interrupt live row for kind: a working agent, interrupted through launch.Launcher.Interrupt (the
// kind's own keys and nothing else), stays running and takes the next prompt. The turn is hL14Prompt (a shell sleep
// that keeps the agent working), so the row needs TURN=1: four model calls. After each of two interrupts — one sent
// right after the turn starts, one after the turn printed output — the row reads the screen's input line and reports
// what it holds as a note: empty, the interrupted prompt, or other. C1 is that window: the input line a kind leaves
// decides whether the next owner prompt is typed after the interrupted one.
func interruptLiveRow(l *lab, pane, kind, id string, turn bool) {
	where := at("internal/launch/stop.go", "func (l *Launcher) Interrupt(") + ", " +
		at("kinds/"+kind+"/kind/kind.go", `"interrupt"`)
	if !turn {
		report("SKIP", id, "needs TURN=1 (four model calls)", where)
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
	var keys []string
	var line string
	for _, timing := range []interruptTiming{
		{name: "right after the turn starts", prompt: hL14Prompt},
		{name: "after the turn printed output", prompt: interruptOutputPrompt, mark: "OBT"},
	} {
		said, interruptedKeys, ok := interruptRound(l, pane, kind, id, timing, where)
		if !ok {
			return
		}
		line, keys = said, interruptedKeys
	}
	if l.atShell(pane) {
		report("FAIL", id, line+": the agent exited after the next prompt", where)
		return
	}
	report("PASS", id, fmt.Sprintf("a working %s agent interrupted with obor's launch interrupt (%s): %s; it stayed running and took the next prompt after each interrupt",
		kind, strings.Join(keys, ", "), line), where)
}

// interruptRound prompts the row's long turn, interrupts it at timing, reads the input line, and sends the next prompt.
// It returns the interrupt's line, its keys, and whether the round ran; a false means a FAIL was reported.
func interruptRound(l *lab, pane, kind, id string, timing interruptTiming, where string) (string, []string, bool) {
	status := func() string {
		a, _ := l.agent(pane)
		return a.Status
	}
	ready := func(s string) bool { return s == "idle" || s == "done" }
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "[obor conf] " + timing.prompt}, 15*time.Second); err != nil {
		report("FAIL", id, timing.name+": agent.prompt: "+err.Error(), where)
		return "", nil, false
	}
	if !poll(90*time.Second, func() bool { return status() == "working" }) {
		report("FAIL", id, timing.name+": precondition: the agent is not working on the turn (status "+orNone(status())+"); screen: "+
			tail(l.visible(pane), 4), where)
		return "", nil, false
	}
	printed := true
	if timing.mark != "" {
		printed = answered(func() string { return l.visible(pane) }, timing.mark, 60*time.Second) != ""
		if !printed {
			// The turn printed nothing the row can see: it is not the timing's turn any more, but an interrupt that
			// leaves the input line is still the row's fact.
			time.Sleep(2 * time.Second)
		}
		if status() != "working" {
			report("FAIL", id, timing.name+": the turn printed its output and ended before the interrupt (status "+
				orNone(status())+"); screen: "+tail(l.visible(pane), 4), where)
			return "", nil, false
		}
	}
	info, err := l.agent(pane)
	if err != nil || info.Name == "" {
		report("FAIL", id, timing.name+": agent.get names no agent to interrupt: "+orOK(err), where)
		return "", nil, false
	}
	var lnOut bytes.Buffer
	ln := l.launcher(&lnOut, func(string) (store.Session, bool) { return store.Session{}, false })
	line, err := ln.Interrupt(l.ctx, info.Name, pane, kind)
	keys := l.kindOf(kind).Stop().Interrupt
	if len(keys) == 0 {
		keys = []string{"esc"}
	}
	if err != nil {
		report("FAIL", id, fmt.Sprintf("%s: launch.Launcher.Interrupt (%s) on a working agent: %v; obor said: %s",
			timing.name, strings.Join(keys, ", "), err, tail(lnOut.String(), 4)), where)
		l.stopAgent(pane)
		return "", nil, false
	}
	if !poll(90*time.Second, func() bool { return status() != "working" }) {
		report("FAIL", id, fmt.Sprintf("%s: %s: the agent is still working 90 s after the keys (%s); screen: %s",
			timing.name, line, strings.Join(keys, ", "), tail(l.visible(pane), 4)), where)
		l.stopAgent(pane)
		return "", nil, false
	}
	if l.atShell(pane) {
		report("FAIL", id, timing.name+": "+line+": the agent exited; an interrupt keeps it running", where)
		return "", nil, false
	}
	if !poll(60*time.Second, func() bool { return ready(status()) }) {
		report("FAIL", id, fmt.Sprintf("%s: %s: the agent is %s after the interrupt, not ready for the next prompt",
			timing.name, line, orNone(status())), where)
		l.stopAgent(pane)
		return "", nil, false
	}
	when := timing.name
	if timing.mark != "" && !printed {
		when += " (the turn printed no " + timing.mark + " in 60 s)"
	}
	out.note(fmt.Sprintf("%s %s input after the interrupt, %s: %s", id, kind, when, l.interruptInput(pane)))
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
		report("FAIL", id, timing.name+": after the interrupt, the next prompt: agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return "", nil, false
	}
	if err := waitLooseTurn(l, pane, 120*time.Second); err != nil {
		report("FAIL", id, timing.name+": "+line+": the next prompt ran no turn: "+err.Error()+"; screen: "+tail(l.visible(pane), 4), where)
		l.stopAgent(pane)
		return "", nil, false
	}
	return line, keys, true
}

// interruptInput is what pane's visible screen shows in the agent's input line after an interrupt: "empty", "the
// interrupted prompt", or "other: …". The input line is the bottom-most of the screen's last lines that starts with an
// agent's input marker (Claude's ❯, Codex's ›, agy's, pi's or OpenCode's >); the conversation above may quote the
// prompt, so only the bottom lines count. A composer with no marker (OpenCode's box, pi's two rules) is the text
// between its bottom border and the next border above it.
func (l *lab) interruptInput(pane string) string {
	var lines []string
	for _, line := range strings.Split(l.visible(pane), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-8; i-- {
		if text, ok := inputMarkerText(lines[i]); ok {
			return interruptHolds(text)
		}
	}
	// A composer with no marker (OpenCode's box, pi's two rules): the text between its bottom border and the next
	// border above it, leaving out the agent's own footer hints there.
	bottom := -1
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-16; i-- {
		if inputBorder(lines[i]) {
			bottom = i
			break
		}
	}
	if bottom < 0 {
		return "other: no input line"
	}
	var text []string
	for j := bottom - 1; j >= 0; j-- {
		if inputBorder(lines[j]) {
			break
		}
		if s := inputEdgeText(lines[j]); s != "" && !inputFooter(s) {
			text = append([]string{s}, text...)
		}
	}
	return interruptHolds(strings.Join(text, " "))
}

// inputEdgeText is line without its composer's edge characters, empty when only they remained.
func inputEdgeText(line string) string {
	return strings.Trim(line, " │┃|▌▐╎┆┊╹▀▄")
}

// inputMarkerText is line's input text when it starts with an agent's input marker, and whether it does.
func inputMarkerText(line string) (string, bool) {
	line = strings.TrimLeft(line, " │┃|▌▐╎┆┊")
	for _, marker := range []string{"❯", "›", ">"} {
		if strings.HasPrefix(line, marker) {
			return strings.TrimSpace(strings.Trim(line[len(marker):], " │┃|▌▐╎┆┊")), true
		}
	}
	return "", false
}

// inputBorder: a line of box drawing only (an empty composer's edge).
func inputBorder(line string) bool {
	return strings.Trim(line, "─━│┃╭╮╰╯┌┐└┘├┤┬┴┼╎┆┊╹▀▄█▌▐▔▁▕▏▎ ") == ""
}

// inputFooter: a line of the agent's own hints and status below the input line, not its content.
func inputFooter(line string) bool {
	for _, h := range []string{"? for shortcuts", "for shortcuts", "esc to interrupt", "ctrl+p", "esc interrupt",
		"Build ·", "Build auto ·", "MCP", "bypass permissions", "shift+tab", "auto ·"} {
		if strings.Contains(line, h) {
			return true
		}
	}
	return false
}

// interruptHolds names what an input line holds: empty, the interrupted prompt, or other with its text.
func interruptHolds(text string) string {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return "empty"
	case strings.Contains(text, interruptMark):
		return "the interrupted prompt"
	case inputPlaceholder(text):
		return "empty"
	default:
		if len(text) > 120 {
			text = text[:120] + "…"
		}
		return "other: " + fmt.Sprintf("%q", text)
	}
}

// inputPlaceholder: the empty composer's own hint (not typed text).
func inputPlaceholder(text string) bool {
	for _, h := range []string{"Ask anything", "Ask Codex to do anything", `Try "`, "Type your message", "Message …"} {
		if strings.HasPrefix(text, h) {
			return true
		}
	}
	return false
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
