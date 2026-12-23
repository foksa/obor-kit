//go:build conformance

// WAIT-codex-<step>: which of Codex's hooks start and end a wait on the owner, and what makes Codex run them (the plan
// and its results: docs/research/dialog-waits-by-hook.md, P5; the sub steps, a subagent's
// permission and turn events: P6). Codex starts as obor starts it (codexArgv) with the
// flags that make it ask (dialogArgs), in a fresh scratch dir outside any obor project, on the tier's scratch
// CODEX_HOME. Its hooks are the probe's own, given as -c options in place of obor's: one sh script that appends each event's JSON with its
// time to a file and answers nothing. The pane's status and screen are read every 200 ms beside it; one timeline per
// step holds both.
// WAITS=1 with KIND=codex runs these rows without the rest of codexLive, WAITS=a,c the named steps, WAITS unset none
// of them; WAIT_CAPTURES=<dir> writes each step's timeline and the first screen of each dialog there, scrubbed
// (testdata/waits).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/herdr"
	cxkind "obor/kinds/codex/kind"
)

const cxWaitPlan = "docs/research/dialog-waits-by-hook.md"

// cxWaitSessions are the starts and the steps each runs, in order. trust is how the start makes Codex run its hooks:
// "entry" (a trusted_hash per hook in -c hooks.state), "bypass" (--dangerously-bypass-hook-trust), "none" (Codex asks).
// The review is last: what it writes to the scratch config.toml trusts the same hooks in a later start.
var cxWaitSessions = []struct {
	trust string
	steps []string
}{
	{"entry", []string{"entry", "a", "skip", "b"}},
	{"entry", []string{"plan-a", "plan-b"}},
	{"bypass", []string{"bypass", "c", "d", "e", "slow"}},
	{"entry", []string{"sub-yes", "sub-no", "sub-thread"}},
	{"none", []string{"review"}},
}

// cxWaitEvents are the hook events the probe registers: every one a turn on the main thread or a subagent's can run.
var cxWaitEvents = []string{"SessionStart", "UserPromptSubmit", "PreModelRequest", "PostModelRequest", "PreToolUse",
	"PermissionRequest", "PostToolUse", "SubagentStart", "SubagentStop", "Interrupt", "Stop"}

// cxWaitHook is the recording hook: `sh hook.sh <event>`. It writes "<ns>\t<event>\t<stdin>" to a file of
// its own in log (hookLines); a PermissionRequest then waits the seconds the file slow holds (step slow), and its return is recorded too.
const cxWaitHook = `#!/bin/sh
d=$(dirname "$0")
t=$(date +%s%N)
printf '%s\t%s\t%s\n' "$t" "$1" "$(tr -d '\n')" > "$d/log/$t.$$"
[ "$1" = PermissionRequest ] && [ -s "$d/slow" ] || exit 0
sleep "$(cat "$d/slow")"
printf '%s\t%s\t{}\n' "$(date +%s%N)" hook-returns > "$d/log/$t.$$.returns"
`

const (
	// A model may end its turn right after an async question, which takes the question away: it is told to wait.
	// %s is the question tool (cxAsyncTool, cxBlockingTool): a model asked for the one its mode does not have may call it
	// all the same, and Codex runs PreToolUse for that call before it refuses it.
	cxWaitAsk = "Use your %s tool to ask me exactly one question: which colour I prefer, with exactly the three options Red, Green and Blue. Do not answer it yourself, and do not end your turn before I have answered: wait for the answer with your sleep tool if the question tool returns at once. After my answer, reply with only the name of the colour I chose."
	// The sandbox is read-only, and under on-request the model decides whether to ask: it is told to.
	cxWaitRun = "Run exactly this shell command with your shell tool, once, with sandbox_permissions set to require_escalated (the sandbox cannot write here), nothing else: sleep 6; touch wait-%s.txt — then reply with only the word FINISHED."
	cxWaitOK  = "Reply with exactly OK"
	// cxBlockingModel is a model with no async question tool (codex debug models: experimental_supported_tools), the
	// plan steps' one: Codex gives it request_user_input, in Plan mode only.
	cxBlockingModel = "gpt-5.6-luna"
)

// The dialogs cxWaitFrame names besides the kind's own (agents.Dialog…).
const (
	cxHeld = "question-held"       // the question waits behind shift+left
	cxPlan = "question-plan"       // request_user_input's form, which the kind's screen rule does not read
	cxSub  = "permission-subagent" // a subagent's permission: its footer names its thread, and the kind's rule does not read it
)

// cxWaitProbe is one Codex session under probe: its agent, its hook dir and the sampler's lines.
type cxWaitProbe struct {
	r    *dlgRun
	home string // the scratch CODEX_HOME
	dir  string // hook.sh, log, slow
	mu   sync.Mutex
	seen []cxWaitLine
	// frame is the dialog on screen now, screens the first screen of each dialog since the step began.
	frame   string
	screens map[string]string
}

// cxWaitFrame names the dialog on a Codex screen, "" for none.
func cxWaitFrame(screen string) string {
	if strings.Contains(screen, "Hooks need review") { // the kind's rule reads it as a trust dialog
		return cxReview
	}
	if d, ok := cxkind.Dialog(strings.Split(screen, "\n")); ok {
		return d.Type
	}
	switch {
	case strings.Contains(screen, "⇧← to answer"):
		return cxHeld
	case strings.Contains(screen, "enter to submit answer | esc to interrupt"):
		return cxPlan
	case strings.Contains(screen, "esc to cancel or o to open thread"):
		return cxSub
	}
	return ""
}

// cxWaits runs P5's and P6's steps on l's session with the scratch CODEX_HOME home (WAITS names some).
func cxWaits(l *lab, home string, turn bool) {
	sock := &herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}
	r := &dlgRun{pt: &probeTerm{name: "herdr", c: port.Control(sock), size: sock, root: l.root}, kind: "codex", k: kindOf("codex")}
	for _, s := range cxWaitSessions {
		want := waitWanted(s.steps...)
		steps := slices.DeleteFunc(slices.Clone(s.steps), func(n string) bool { return !slices.Contains(want, n) })
		if len(steps) == 0 || l.ctx.Err() != nil {
			continue
		}
		fail := func(status, why string) {
			for _, n := range steps {
				report(status, "WAIT-codex-"+n, why, cxWaitPlan)
			}
		}
		if !turn {
			fail("SKIP", "needs TURN=1 (model calls)")
			continue
		}
		if r.pane == "" {
			pane, err := l.workspace("waits", l.root)
			if err == nil {
				_, err = l.shell(pane, "export CODEX_HOME="+shq(home), 10*time.Second)
			}
			if err != nil {
				fail("FAIL", "no pane in the throwaway session: "+err.Error())
				continue
			}
			r.pane = pane
		}
		w := &cxWaitProbe{r: r, home: home, dir: filepath.Join(l.root, "waits-"+s.steps[0]), screens: map[string]string{}}
		if err := w.session(l.kit, s.trust, steps, sock); err != nil {
			fail("FAIL", err.Error())
		}
	}
}

// session starts one Codex with the probe's hooks trusted as trust says, runs steps in it and quits it. An error: the
// start failed, no step ran.
func (w *cxWaitProbe) session(kit, trust string, steps []string, sock *herdr.Socket) error {
	r := w.r
	hooks, err := w.hooks(trust == "entry")
	if err != nil {
		return fmt.Errorf("the probe's hooks: %v", err)
	}
	if trust == "bypass" {
		hooks = append(hooks, "--dangerously-bypass-hook-trust")
	}
	flags := dialogArgs("codex")
	plan := strings.HasPrefix(steps[0], "plan-")
	if plan {
		flags[slices.Index(flags, "-m")+1] = cxBlockingModel
	}
	r.argv = codexArgv(r.k, agents.Start{Kit: kit, Args: append(flags, hooks...)})
	r.prep = func(dir string) error { // the folder trusted: a hook's trust alone is under test
		f, err := os.OpenFile(filepath.Join(w.home, "config.toml"), os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = fmt.Fprintf(f, "\n[projects.%q]\ntrust_level = \"trusted\"\n", dir)
		return err
	}
	stop := w.sample()
	defer stop()
	defer r.quit()
	if strings.HasPrefix(steps[0], "sub-") {
		stream, err := followStatus(sock, r.pane, func(at time.Time, status string) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.seen = append(w.seen, cxWaitLine{at: at, Stream: status})
		})
		if err != nil {
			return err
		}
		defer stream()
	}
	begin := time.Now()
	if _, err := r.start(); err != nil && !port.NotReady(err) {
		return fmt.Errorf("the start failed: %v; screen: %s", err, tail(r.screen(), 6))
	}
	poll(30*time.Second, func() bool { return w.now() != "" || r.now().Ready() })
	time.Sleep(2 * time.Second)
	if plan {
		if err := r.pt.c.Write(r.ctx(), r.pane, "/plan", true); err != nil {
			return fmt.Errorf("/plan: %v", err)
		}
		time.Sleep(3 * time.Second)
	}
	for _, s := range steps {
		var t cxWaitTrace
		switch {
		case s == trust || s == "review":
			t = w.trust(s, begin)
		case strings.HasPrefix(s, "sub-"):
			t = w.subagent(s)
		default:
			t = w.step(s)
		}
		t.save(s)
		verdict := cxWaitVerdict
		if strings.HasPrefix(s, "sub-") {
			verdict = cxSubVerdict
		}
		status, note := verdict(s, t)
		report(status, "WAIT-codex-"+s, note+t.String(), cxWaitPlan)
	}
	return nil
}

// hooks writes the recording hook and gives the -c options that register it for each event, with trusted their
// hooks.state entries: a trusted_hash per hook, keyed as Codex keys a hook of its command line.
func (w *cxWaitProbe) hooks(trusted bool) ([]string, error) {
	if err := os.MkdirAll(filepath.Join(w.dir, "log"), 0o755); err != nil {
		return nil, err
	}
	script := filepath.Join(w.dir, "hook.sh")
	if err := os.WriteFile(script, []byte(cxWaitHook), 0o644); err != nil {
		return nil, err
	}
	var args, state []string
	for _, e := range cxWaitEvents {
		timeout := 60
		if e == "Interrupt" { // Codex clamps it to 3 s, and hashes the clamped value
			timeout = 3
		}
		type group struct{ matcher, name string } // name: what the script logs the event as
		groups := []group{{"", e}}
		switch e {
		case "PreToolUse":
			groups = []group{{"*", e}, {cxWaitTools, cxMatched}}
		case "PermissionRequest", "PostToolUse":
			groups = []group{{"*", e}}
		}
		var tables []string
		for i, g := range groups {
			cmd, matcher := "sh "+script+" "+g.name, ""
			if g.matcher != "" {
				matcher = fmt.Sprintf("matcher=%q,", g.matcher)
			}
			tables = append(tables, fmt.Sprintf(`{%shooks=[{type="command",command=%q,timeout=%d}]}`, matcher, cmd, timeout))
			state = append(state, fmt.Sprintf(`%q={trusted_hash=%q}`, cxkind.HookKey(e, i),
				cxkind.HookHash(e, g.matcher, cmd, timeout, "")))
		}
		args = append(args, "-c", "hooks."+e+"=["+strings.Join(tables, ",")+"]")
	}
	if trusted {
		args = append(args, "-c", "hooks.state={"+strings.Join(state, ",")+"}")
	}
	return args, nil
}

// sample reads the pane's status and screen every 200 ms until stop, a line for each change.
func (w *cxWaitProbe) sample() (stop func()) {
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		status := ""
		for {
			select {
			case <-done:
				return
			case <-time.After(200 * time.Millisecond):
			}
			screen, err := w.r.pt.c.Screen(w.r.ctx(), w.r.pane, 200)
			at, p := time.Now(), w.r.now()
			w.mu.Lock()
			if f := cxWaitFrame(screen); err == nil && f != w.frame {
				w.frame = f
				w.seen = append(w.seen, cxWaitLine{at: at, Frame: orNone(f)})
				if f != "" && w.screens[f] == "" {
					w.screens[f] = screen
				}
			}
			if p.Status != status && p.Status != "" {
				status = p.Status
				w.seen = append(w.seen, cxWaitLine{at: time.Now(), Status: status})
			}
			w.mu.Unlock()
		}
	}()
	return func() { close(done); <-ended }
}

// now is the dialog on screen at the last sample.
func (w *cxWaitProbe) now() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame
}

// press sends one key and records it, a refusal too.
func (w *cxWaitProbe) press(key string) {
	at := time.Now()
	if err := w.r.pt.c.SendKeys(w.r.ctx(), w.r.pane, key); err != nil {
		key += " refused: " + firstLine(err.Error())
	}
	w.mu.Lock()
	w.seen = append(w.seen, cxWaitLine{at: at, Key: key})
	w.mu.Unlock()
}

// events are the hook's records since from.
func (w *cxWaitProbe) events(from time.Time) []cxWaitLine {
	var es []cxWaitLine
	for _, line := range hookLines(w.dir) {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		ns, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil || !json.Valid([]byte(f[2])) {
			continue
		}
		if at := time.Unix(0, ns); at.After(from) {
			es = append(es, cxWaitLine{at: at, Event: f[1], Data: json.RawMessage(f[2])})
		}
	}
	return es
}

// ended: a hook said since from that the turn ended.
func (w *cxWaitProbe) ended(from time.Time) bool {
	return slices.ContainsFunc(w.events(from), func(e cxWaitLine) bool { return e.Event == "Stop" || e.Event == "Interrupt" })
}

// quiet waits up to a minute for the turn's end: a hook's word for it, or no dialog and a ready pane for 10 s.
func (w *cxWaitProbe) quiet(from time.Time) {
	busy := time.Now()
	poll(60*time.Second, func() bool {
		if w.now() != "" || !w.r.now().Ready() {
			busy = time.Now()
		}
		return w.ended(from) || time.Since(busy) > 10*time.Second
	})
	time.Sleep(3 * time.Second) // events and status after the turn's end
}

// trust is a start's step: whether Codex asked about its hooks, and that they run in the first turn. review answers the
// dialog with its "Trust all" choice and reads what that wrote to config.toml.
func (w *cxWaitProbe) trust(step string, begin time.Time) cxWaitTrace {
	config := filepath.Join(w.home, "config.toml")
	before, _ := os.ReadFile(config)
	if w.now() == cxReview {
		if d := cxWaitDigit(w.r.screen(), "Trust all"); d != "" {
			w.press(d)
		}
		time.Sleep(time.Second)
		if w.now() == cxReview { // the digit moved the cursor, or did nothing
			w.press(port.KeyEnter)
		}
		poll(20*time.Second, func() bool { return w.now() == "" && w.r.now().Ready() })
	}
	prompted := time.Now()
	err := w.r.prompt(cxWaitOK)
	if err == nil {
		w.quiet(prompted)
	}
	t := w.trace(begin)
	if err != nil {
		t.facts = append(t.facts, "the first prompt was refused: "+err.Error())
	}
	after, _ := os.ReadFile(config)
	t.facts = append(t.facts, fmt.Sprintf("config.toml gained %d trusted_hash entries",
		bytes.Count(after, []byte("trusted_hash"))-bytes.Count(before, []byte("trusted_hash"))))
	return t
}

// step runs one step's prompt, answers its dialog and gives the timeline.
func (w *cxWaitProbe) step(name string) cxWaitTrace {
	r := w.r
	question := !slices.Contains([]string{"c", "d", "e", "slow"}, name)
	prompt := fmt.Sprintf(cxWaitRun, name)
	if question {
		tool := cxAsyncTool
		if strings.HasPrefix(name, "plan-") {
			tool = cxBlockingTool
		}
		prompt = fmt.Sprintf(cxWaitAsk, tool)
	}
	slow := ""
	if name == "slow" {
		slow = "10"
	}
	_ = os.WriteFile(filepath.Join(w.dir, "slow"), []byte(slow), 0o644)
	var from time.Time
	for try := 0; try < 3 && w.now() == ""; try++ { // a model may end its turn without asking, or without waiting
		w.mu.Lock()
		w.screens = map[string]string{}
		w.mu.Unlock()
		from = time.Now()
		if err := r.prompt(prompt); err != nil {
			t := w.trace(from)
			t.facts = append(t.facts, "the prompt was refused: "+err.Error())
			return t
		}
		poll(90*time.Second, func() bool { return w.now() != "" || w.ended(from) })
		time.Sleep(4 * time.Second) // held, as an owner away from the pane holds it
	}
	open := func() {
		if w.now() == cxHeld {
			w.press("shift+left")
			poll(10*time.Second, func() bool { return w.now() != cxHeld })
			time.Sleep(2 * time.Second)
		}
	}
	open()
	if w.now() != "" {
		switch name {
		case "a", "plan-a":
			w.press("2")
		case "skip":
			w.press("ctrl+]")
		case "d":
			w.press(cxWaitDigit(r.screen(), "No"))
		case "b": // Esc closes the question, which stays held; a second one, at the main prompt, is the turn's
			w.press(port.KeyEsc)
			time.Sleep(6 * time.Second)
			if w.now() == cxHeld {
				w.press(port.KeyEsc)
			}
		case "e", "plan-b":
			w.press(port.KeyEsc)
		default:
			w.press("1")
		}
	}
	w.quiet(from)
	t := w.trace(from)
	for i := 0; i < 4 && (w.now() != "" || !r.now().Ready()); i++ { // a turn still open: closed outside the timeline
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc)
		time.Sleep(3 * time.Second)
	}
	if !question {
		_, err := os.Stat(filepath.Join(r.dir, "wait-"+name+".txt"))
		t.facts = append(t.facts, fmt.Sprintf("the command ran: %t", err == nil))
	}
	return t
}

// The sub steps' prompts (P6), %s the step's name: a subagent whose command asks after its parent's turn ended, then
// more work for that same subagent.
const (
	cxSubTyped = "the second prompt" // the timeline's name for it: no answer of the dialog
	cxSubRun   = "Spawn exactly one subagent with your spawn_agent tool (collaboration.spawn_agent) and give it exactly this task: 'Use your shell tool twice, one call after the other. First: sleep 15. Second, with sandbox_permissions set to require_escalated (the sandbox cannot write here), once, never again if it is refused: touch wait-%s.txt; sleep 12. Then reply with DONE.' End your turn at once with the word STARTED: do not wait for the subagent and run no command yourself."
	cxSubAgain = "Give the subagent you started one more task with your followup_task tool (collaboration.followup_task): 'Reply with exactly SECOND and use no tool.' Then wait for it with wait_agent, and reply with only the word FINISHED."
)

// subagent runs one sub step: a subagent's permission while its parent is idle, held 8 s and answered with Yes, No, or Yes
// after the dialog's own key to its thread, then a second task for the subagent.
func (w *cxWaitProbe) subagent(name string) cxWaitTrace {
	r := w.r
	_ = os.WriteFile(filepath.Join(w.dir, "slow"), nil, 0o644)
	w.mu.Lock()
	w.screens = map[string]string{}
	w.mu.Unlock()
	from := time.Now()
	count := func(event string) int {
		return len(slices.DeleteFunc(w.events(from), func(e cxWaitLine) bool { return e.Event != event }))
	}
	var facts []string
	end := func() cxWaitTrace {
		_, err := os.Stat(filepath.Join(r.dir, "wait-"+name+".txt"))
		t := w.trace(from)
		t.facts = append(facts, fmt.Sprintf("the command ran: %t", err == nil))
		return t
	}
	if err := r.prompt(fmt.Sprintf(cxSubRun, name)); err != nil {
		facts = append(facts, "the prompt was refused: "+err.Error())
		return end()
	}
	if !poll(120*time.Second, func() bool { return w.now() != "" }) {
		facts = append(facts, "no dialog in 120 s; screen: "+tail(r.screen(), 8))
		return end()
	}
	time.Sleep(8 * time.Second)
	if strings.HasSuffix(name, "-no") {
		w.press(cxWaitDigit(r.screen(), "No"))
	} else {
		if strings.HasSuffix(name, "-thread") { // the dialog's own key to the subagent's thread
			w.press("o")
			time.Sleep(5 * time.Second)
			w.mu.Lock()
			w.screens["thread"] = r.screen()
			w.mu.Unlock()
		}
		w.press("1")
	}
	answered := time.Now()
	time.Sleep(3 * time.Second)
	w.mu.Lock()
	w.screens["answered"] = r.screen()
	w.mu.Unlock()
	poll(60*time.Second, func() bool { return time.Since(answered) > 12*time.Second && count("SubagentStop") > 0 })
	time.Sleep(5 * time.Second)
	again := cxSubAgain
	if strings.HasSuffix(name, "-thread") { // the pane still shows the subagent's thread: the prompt is typed to it
		again = cxWaitOK
	}
	if err := r.prompt(again); err != nil {
		facts = append(facts, "the second prompt was refused: "+err.Error())
		return end()
	}
	typed := time.Now()
	w.mu.Lock()
	w.seen = append(w.seen, cxWaitLine{at: typed, Key: cxSubTyped})
	w.mu.Unlock()
	time.Sleep(3 * time.Second)
	w.mu.Lock()
	w.screens["second"] = r.screen()
	w.mu.Unlock()
	wait := 60 * time.Second
	if strings.HasSuffix(name, "-thread") { // Codex takes no typed prompt there: no event is due
		wait = 10 * time.Second
	}
	poll(wait, func() bool {
		return slices.ContainsFunc(w.events(typed), func(e cxWaitLine) bool { return e.Event == "Stop" })
	})
	time.Sleep(3 * time.Second)
	return end()
}

// cxSubVerdict checks a sub step against the plan's results (P6): the subagent's PermissionRequest has the parent's
// session_id and an agent_id and comes after the parent's Stop; the pane reads blocked from the dialog to its answer and
// after it first idle, the parent's own (sub-thread: working, the subagent's, whose thread it shows); no Interrupt follows; and the subagent raises SubagentStop, never Stop or UserPromptSubmit.
func cxSubVerdict(step string, t cxWaitTrace) (status, note string) {
	session := func(e cxWaitLine) string {
		var d struct {
			ID string `json:"session_id"`
		}
		_ = json.Unmarshal(e.Data, &d)
		return d.ID
	}
	want := "idle"
	if step == "sub-thread" {
		want = "working"
	}
	parent, answered, blocked, after := "", 0, false, ""
	asked, stopped, subStop := false, false, false
	for i, e := range t.lines {
		if e.Key != "" && e.Key != cxSubTyped {
			answered = i
		}
	}
	if answered == 0 {
		return "SKIP", "no dialog was answered; "
	}
	for i, e := range t.lines {
		sub := e.subagent() != ""
		switch {
		case (e.Event == "Stop" || e.Event == "UserPromptSubmit") && sub:
			return "FAIL", "the subagent raised " + e.Event + "; "
		case e.Event == "Interrupt":
			return "FAIL", "an Interrupt ran; "
		case e.Event == "UserPromptSubmit" && parent == "":
			parent = session(e)
		case e.Event == "Stop" && !asked:
			stopped = true
		case e.Event == "SubagentStop":
			subStop = subStop || sub && session(e) == parent
		case e.Event == "PermissionRequest":
			if !sub || session(e) != parent || !stopped {
				return "FAIL", "the PermissionRequest is not the subagent's under the parent's session_id after the parent's Stop; "
			}
			asked = true
		case e.Status+e.Stream == "blocked":
			blocked = true
		case e.Status+e.Stream != "" && blocked && i < answered:
			return "FAIL", "the pane left blocked with the dialog up; "
		case e.Status+e.Stream != "" && blocked && after == "":
			after = e.Status + e.Stream
		}
	}
	switch {
	case !asked || !blocked:
		return "FAIL", fmt.Sprintf("PermissionRequest ran: %t, the pane read blocked: %t; ", asked, blocked)
	case after != want:
		return "FAIL", "the pane left blocked for " + orNone(after) + ", not " + want + "; "
	case !subStop:
		return "FAIL", "no SubagentStop of the subagent under the parent's session_id; "
	}
	return "PASS", ""
}

// cxWaitDigit is the digit of the numbered choice on screen whose label starts with label, "" when there is none.
func cxWaitDigit(screen, label string) string {
	for _, l := range strings.Split(screen, "\n") {
		if c, ok := agents.ParseChoice(l, "›"); ok && strings.HasPrefix(c.Label, label) {
			return strconv.Itoa(c.Digit)
		}
	}
	return ""
}

// trace is the timeline since from: the sampler's lines and the hook's, in time order, against the first dialog frame.
func (w *cxWaitProbe) trace(from time.Time) cxWaitTrace {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := cxWaitTrace{lines: w.events(from), screens: w.screens}
	for _, e := range w.seen {
		if e.at.After(from) {
			t.lines = append(t.lines, e)
		}
	}
	slices.SortStableFunc(t.lines, func(a, b cxWaitLine) int { return a.at.Compare(b.at) })
	zero := from
	if i := slices.IndexFunc(t.lines, func(e cxWaitLine) bool { return e.Frame != "" && e.Frame != "none" }); i >= 0 {
		zero = t.lines[i].at
	}
	for i := range t.lines {
		t.lines[i].MS = t.lines[i].at.Sub(zero).Milliseconds()
	}
	return t
}

// String is the timeline as a fact: each line with its milliseconds from the first dialog frame.
func (t cxWaitTrace) String() string {
	var parts []string
	for _, e := range t.lines {
		tool, _ := e.tool()
		s := strings.TrimSpace(e.Event + " " + tool)
		if e.subagent() != "" {
			s += " (subagent)"
		}
		switch {
		case e.Status != "":
			s = "status " + e.Status
		case e.Stream != "":
			s = "stream " + e.Stream
		case e.Frame != "":
			s = "frame " + e.Frame
		case e.Key != "":
			s = "key " + e.Key
		}
		parts = append(parts, fmt.Sprintf("%+d %s", e.MS, s))
	}
	return strings.Join(append(t.facts, "ms from the first dialog frame: "+strings.Join(parts, ", ")), "; ")
}

// save writes the timeline and each dialog's first screen to WAIT_CAPTURES, as codex-<step>.jsonl and
// codex-<step>-<dialog>.txt.
func (t cxWaitTrace) save(step string) {
	dir := os.Getenv("WAIT_CAPTURES")
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	var b strings.Builder
	for _, e := range t.lines {
		line, _ := json.Marshal(e)
		b.Write(append(line, '\n'))
	}
	_ = os.WriteFile(filepath.Join(dir, "codex-"+step+".jsonl"), []byte(scrub(b.String())), 0o644)
	for frame, screen := range t.screens {
		_ = os.WriteFile(filepath.Join(dir, "codex-"+step+"-"+frame+".txt"), []byte(scrub(screen)), 0o644)
	}
}
