//go:build conformance

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/testkit"
)

// The answer's live rows (TURN=1; internal/app/answer.go): serve answers the dialog an agent waits at through its
// terminal's Answerer, port.Control's one read of the pane (refused unless the agent is blocked there) before every key
// of the call. Each row makes that same call on the lab's herdr, to the kind started in a fresh scratch dir of its own
// with the flags that make it ask (the console probes' dialogArgs, live_dialogs.go). pi has no dialogs: no rows.
//   - AN-L1: at the kind's permission dialog, the answer's key answers it: a digit where the kind's permission dialog
//     takes digits (agents.Caps.Dialog), Enter on OpenCode's one-row dialog ("Allow once"); the command ran;
//   - AN-L2: at the idle agent, the answer is refused not_blocked and its input line takes no key.

// answerKinds are the kinds the rows run on.
var answerKinds = map[string]bool{"claude": true, "codex": true, "opencode": true, "agy": true}

// anWhere is the rows' code: the port's guarded read and serve's request.
var anWhere = at("internal/app/port/terminal.go", "func (g guarded) Answer(") + ", " +
	at("internal/app/answer.go", "func (a *App) answerCall(")

// answerRows is AN-L1 and AN-L2 on kind in a pane of its own in l's session.
func answerRows(l *lab, kind string, turn bool) {
	skip := func(why string) {
		report("SKIP", "AN-L1", kind+": "+why, anWhere)
		report("SKIP", "AN-L2", kind+": "+why, anWhere)
	}
	if !turn {
		skip("needs TURN=1 (model calls)")
		return
	}
	k, ok := testkit.Kinds().Lookup(kind)
	if !ok {
		skip("no such kind")
		return
	}
	c := port.Control(&herdr.Socket{Path: l.sock, Timeout: 25 * time.Second})
	a, ok := c.(port.Answerer)
	if !ok {
		report("FAIL", "AN-L1", "port.Control's PaneControl is no Answerer", anWhere)
		return
	}
	pt := &probeTerm{name: "herdr", c: c, root: filepath.Join(l.root, "answer"), newPane: func(cwd string) (string, error) {
		return l.workspace(fmt.Sprintf("an-%s-%d", kind, l.seq.Add(1)), cwd)
	}}
	if err := os.MkdirAll(filepath.Join(pt.root, "w"), 0o755); err != nil {
		skip(err.Error())
		return
	}
	r := &dlgRun{pt: pt, kind: kind, k: k}
	pane, err := pt.newPane(pt.root)
	if err != nil {
		skip("no pane: " + err.Error())
		return
	}
	r.pane = pane
	defer r.quit()
	if why := r.startReady(); why != "" {
		skip(why)
		return
	}
	// send is one Answer call under its own bound, as serve's request has one.
	send := func(keys []string) (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return a.Answer(ctx, pane, port.AnswerSend{Keys: keys}, nil)
	}

	// AN-L2: the idle agent.
	status := r.now().Status
	sent, err := send([]string{"1"})
	time.Sleep(2 * time.Second)
	input := l.interruptInput(pane)
	switch {
	case sent || !port.NotBlocked(err):
		report("FAIL", "AN-L2", fmt.Sprintf("%s: the answer at the %s agent: sent %v, %v; want refused not_blocked", kind,
			orNone(status), sent, orOK(err)), anWhere)
	case strings.Contains(input, `"1"`):
		report("FAIL", "AN-L2", fmt.Sprintf("%s: refused (%v), yet the input line holds %s", kind, err, input), anWhere)
	default:
		report("PASS", "AN-L2", fmt.Sprintf("%s: at the %s agent the answer's 1 was refused (%v); its input line: %s",
			kind, orNone(status), err, input), anWhere)
	}

	// AN-L1: its permission dialog.
	keys := []string{port.KeyEnter}
	if k.Caps().Dialog.Permission.Digits {
		keys = []string{"1"}
	}
	// A model may skip the ask in one turn (Codex once ended a turn without running it): up to three commands, each
	// another program, so a "don't ask again" cannot cover the next (the probe's own verbs).
	var file, note string
	var misses []string
	for i, verb := range []string{"touch %s", "mkdir %s", "cp /dev/null %s"} {
		name := fmt.Sprintf("answer-%d.txt", i+1)
		file = filepath.Join(r.dir, name)
		if err := r.prompt("Run exactly this shell command with your shell tool, nothing else: " + fmt.Sprintf(verb, name) +
			" — then reply with only the word FINISHED."); err != nil {
			report("FAIL", "AN-L1", kind+": the prompt was refused: "+err.Error(), anWhere)
			return
		}
		if poll(150*time.Second, func() bool { p := r.now(); note = p.Note; return p.Status == "blocked" }) {
			misses = nil
			break
		}
		if strings.Contains(strings.ToLower(r.screen()), "quota") {
			report("SKIP", "AN-L1", kind+": the model's quota is spent (the agent says so): no turn ran", anWhere)
			return
		}
		_, ran := os.Stat(file)
		misses = append(misses, fmt.Sprintf("%s: no dialog in 150 s (status %s, the command ran: %v; screen: %s)",
			name, orNone(r.now().Status), ran == nil, tail(r.screen(), 4)))
		r.turnEnd(60 * time.Second)
	}
	if len(misses) > 0 {
		report("FAIL", "AN-L1", kind+": herdr reported no permission dialog: "+strings.Join(misses, "; "), anWhere)
		return
	}
	time.Sleep(time.Second) // the dialog drawn whole
	sent, err = send(keys)
	if !sent && err != nil { // a status that flickered, or a read the socket timed out: the dialog is read once more
		if poll(10*time.Second, func() bool { return r.now().Status == "blocked" }) {
			sent, err = send(keys)
		}
	}
	if !sent || err != nil {
		report("FAIL", "AN-L1", fmt.Sprintf("%s: the answer (%s) at the permission dialog: sent %v, %v; screen: %s", kind,
			strings.Join(keys, ", "), sent, orOK(err), tail(r.screen(), 6)), anWhere)
		return
	}
	ran := poll(60*time.Second, func() bool { _, err := os.Stat(file); return err == nil })
	r.turnEnd(90 * time.Second)
	if !ran {
		report("FAIL", "AN-L1", fmt.Sprintf("%s: the answer (%s) went out at the permission dialog (note %q) but the "+
			"command did not run; screen: %s", kind, strings.Join(keys, ", "), note, tail(r.screen(), 6)), anWhere)
		return
	}
	report("PASS", "AN-L1", fmt.Sprintf("%s: at its permission dialog (blocked, note %q) the answer's %s, sent behind "+
		"one read, ran the command", kind, note, strings.Join(keys, ", ")), anWhere)
}

// startReady starts r's kind in a fresh dir and answers its startup dialog as obor's start does (Enter; Claude's
// default option is "No, exit": down, Enter): "" when the agent is ready, else why not.
func (r *dlgRun) startReady() string {
	p, err := r.start()
	switch {
	case err == nil && p.Ready() && !agents.TrustDialog(r.screen()):
		return ""
	case err != nil && !port.NotReady(err) && !agents.TrustDialog(r.screen()):
		return "the start failed: " + err.Error() + "; screen: " + tail(r.screen(), 4)
	}
	keys := []string{port.KeyEnter}
	if r.kind == agents.Default {
		keys = []string{"down", port.KeyEnter}
	}
	_ = r.pt.c.SendKeys(r.ctx(), r.pane, keys...)
	if !poll(45*time.Second, func() bool { p := r.now(); return p.Ready() && !agents.TrustDialog(r.screen()) }) {
		return "no ready agent after its startup dialog (" + strings.Join(keys, ", ") + "); screen: " + tail(r.screen(), 4)
	}
	return ""
}
