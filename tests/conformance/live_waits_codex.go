//go:build conformance

// WAIT-codex-<step>: which of Codex's hooks start and end a wait on the owner, and what makes Codex run them (the plan
// and its results: docs/research/dialog-waits-by-hook.md, P5). Codex starts as obor starts it (codexArgv) with the
// flags that make it ask (dialogArgs), in a fresh scratch dir outside any obor project, on the tier's scratch
// CODEX_HOME. Its hooks are the probe's own, given as -c options: one sh script that appends each event's JSON with its
// time to a file and answers nothing. The pane's status and screen are read every 200 ms beside it; one timeline per
// step holds both.
// WAITS=1 with KIND=codex runs these rows without the rest of codexLive, WAITS=a,c the named steps, WAITS unset none
// of them; WAIT_CAPTURES=<dir> writes each step's timeline and the first screen of each dialog there, scrubbed
// (testdata/waits).
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	{"none", []string{"review"}},
}

// cxWaitEvents are the hook events the probe registers: every one a turn on the main thread can run.
var cxWaitEvents = []string{"SessionStart", "UserPromptSubmit", "PreModelRequest", "PostModelRequest", "PreToolUse",
	"PermissionRequest", "PostToolUse", "Interrupt", "Stop"}

// cxWaitHook is the recording hook: `sh hook.sh <event>`. It appends "<ns>\t<event>\t<stdin>" to log; a
// PermissionRequest then waits the seconds the file slow holds (step slow), and its return is recorded too.
const cxWaitHook = `#!/bin/sh
d=$(dirname "$0")
t=$(date +%s%N)
printf '%s\t%s\t%s\n' "$t" "$1" "$(tr -d '\n')" >> "$d/log"
[ "$1" = PermissionRequest ] && [ -s "$d/slow" ] || exit 0
sleep "$(cat "$d/slow")"
printf '%s\t%s\t{}\n' "$(date +%s%N)" hook-returns >> "$d/log"
`

const (
	// A model may end its turn right after an async question, which takes the question away: it is told to wait.
	cxWaitAsk = "Use your request_user_input tool to ask me exactly one question: which colour I prefer, with exactly the three options Red, Green and Blue. Do not answer it yourself, and do not end your turn before I have answered: wait for the answer with your sleep tool if the question tool returns at once. After my answer, reply with only the name of the colour I chose."
	// The sandbox is read-only, and under on-request the model decides whether to ask: it is told to.
	cxWaitRun = "Run exactly this shell command with your shell tool, once, with sandbox_permissions set to require_escalated (the sandbox cannot write here), nothing else: sleep 6; touch wait-%s.txt — then reply with only the word FINISHED."
	cxWaitOK  = "Reply with exactly OK"
	// cxBlockingModel is a model with no async question tool (codex debug models: experimental_supported_tools), the
	// plan steps' one: Codex gives it request_user_input, in Plan mode only.
	cxBlockingModel = "gpt-5.6-luna"
)

// The dialogs cxWaitFrame names besides the kind's own (agents.Dialog…).
const (
	cxHeld = "question-held" // the question waits behind shift+left
	cxPlan = "question-plan" // request_user_input's form, which the kind's screen rule does not read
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
	if d, ok := cxkind.Dialog(strings.Split(screen, "\n")); ok {
		return d.Type
	}
	switch {
	case strings.Contains(screen, "⇧← to answer"):
		return cxHeld
	case strings.Contains(screen, "Hooks need review"):
		return cxReview
	case strings.Contains(screen, "enter to submit answer | esc to interrupt"):
		return cxPlan
	}
	return ""
}

// cxWaits runs P5's steps on l's session with the scratch CODEX_HOME home (WAITS names some).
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
		if err := w.session(l.kit, s.trust, steps); err != nil {
			fail("FAIL", err.Error())
		}
	}
}

// session starts one Codex with the probe's hooks trusted as trust says, runs steps in it and quits it. An error: the
// start failed, no step ran.
func (w *cxWaitProbe) session(kit, trust string, steps []string) error {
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
		if s == trust || s == "review" {
			t = w.trust(s, begin)
		} else {
			t = w.step(s)
		}
		t.save(s)
		status, note := cxWaitVerdict(s, t)
		report(status, "WAIT-codex-"+s, note+t.String(), cxWaitPlan)
	}
	return nil
}

// hooks writes the recording hook and gives the -c options that register it for each event, with trusted their
// hooks.state entries: a trusted_hash per hook, keyed as Codex keys a hook of its command line.
func (w *cxWaitProbe) hooks(trusted bool) ([]string, error) {
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return nil, err
	}
	script := filepath.Join(w.dir, "hook.sh")
	if err := os.WriteFile(script, []byte(cxWaitHook), 0o644); err != nil {
		return nil, err
	}
	var args, state []string
	for _, e := range cxWaitEvents {
		timeout, event := 60, cxSnake(e)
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
			hash, err := cxHookHash(event, g.matcher, cmd, timeout)
			if err != nil {
				return nil, err
			}
			state = append(state, fmt.Sprintf(`"/<session-flags>/config.toml:%s:%d:0"={trusted_hash=%q}`, event, i, hash))
		}
		args = append(args, "-c", "hooks."+e+"=["+strings.Join(tables, ",")+"]")
	}
	if trusted {
		args = append(args, "-c", "hooks.state={"+strings.Join(state, ",")+"}")
	}
	return args, nil
}

var cxUpper = regexp.MustCompile(`([a-z])([A-Z])`)

// cxSnake is a hook event's name as Codex's hook keys and hashes spell it (PreToolUse: pre_tool_use).
func cxSnake(event string) string {
	return strings.ToLower(cxUpper.ReplaceAllString(event, "${1}_${2}"))
}

// cxHookHash is Codex's hash of a hook group of one command, the value its trusted_hash holds (0.177.1): the SHA-256 of
// the group as compact JSON with sorted keys, every default written out (async, timeout), no matcher key when it has none.
func cxHookHash(event, matcher, command string, timeout int) (string, error) {
	doc := map[string]any{"event_name": event, "hooks": []any{map[string]any{"type": "command", "command": command,
		"timeout": timeout, "async": false}}}
	if matcher != "" {
		doc["matcher"] = matcher
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(bytes.TrimSpace(b.Bytes()))), nil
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
	b, _ := os.ReadFile(filepath.Join(w.dir, "log"))
	var es []cxWaitLine
	for _, line := range strings.Split(string(b), "\n") {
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
		prompt = cxWaitAsk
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
		switch {
		case e.Status != "":
			s = "status " + e.Status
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
