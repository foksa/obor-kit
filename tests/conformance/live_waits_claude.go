//go:build conformance

// WAIT-claude-<step>: which of Claude's hooks start and end a wait on the owner (the plan and its results:
// docs/research/dialog-waits-by-hook.md, P1; the sub, own and bare steps: P6). Each session starts in a fresh scratch dir with the probe's own hooks,
// one sh script that appends each event's JSON with its time to a file and answers nothing (step i's sleeps, and
// allows once). The pane's status and screen are read every 200 ms beside it, and one timeline per step holds both.
// WAITS=1 with KIND=claude runs these rows alone, WAITS=a,e the named steps, WAITS unset none of them;
// WAIT_CAPTURES=<dir> writes each step's timeline and first dialog frame there, scrubbed (testdata/waits).
package main

import (
	"context"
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
	clkind "obor/kinds/claude/kind"
)

const waitPlan = "docs/research/dialog-waits-by-hook.md"

// waitSteps are P1's steps, then P6's, in the order they run: a background subagent's permission in a session with a
// name, as obor starts its agents (sub-…), and without one (bare-…), and one of the agent's own turn (own-…).
var waitSteps = []string{"a", "b", "c", "d", "e", "f", "g", "h-a", "h-e", "i-sleep", "i-allow", "j-a", "j-e", "k",
	"sub-yes", "sub-no", "sub-amend", "sub-stop", "sub-local", "own-yes", "own-amend", "sub-auto",
	"bare-yes", "bare-no", "bare-amend", "bare-esc", "bare-stop"}

// waitEvents are the hook events the probe registers; PreToolUse alone has a matcher.
var waitEvents = []string{"PreToolUse", "PermissionRequest", "PermissionDenied", "PostToolUse", "PostToolUseFailure",
	"Notification", "Interrupt", "Stop"}

// waitHook is the recording hook: `sh hook.sh <event>`. It writes "<ns>\t<event>\t<stdin>" to a file of
// its own in log (Claude runs hooks at once, and two that append to one file can tear each other's line); on a
// PermissionRequest it then does what the file mode says: "sleep <n>" waits and answers nothing, "allow <n>" waits and
// allows, each recorded when it returns.
const waitHook = `#!/bin/sh
d=$(dirname "$0")
t=$(date +%s%N)
printf '%s\t%s\t%s\n' "$t" "$1" "$(cat | tr -d '\n')" > "$d/log/$t.$$"
[ "$1" = PermissionRequest ] && [ -s "$d/mode" ] || exit 0
read -r what n < "$d/mode"
sleep "$n"
printf '%s\t%s\t{}\n' "$(date +%s%N)" "hook-returns-$what" > "$d/log/$t.$$.returns"
[ "$what" = allow ] || exit 0
printf '{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}\n'
`

const (
	waitAsk = "Use your AskUserQuestion tool to ask me exactly one question: which colour I prefer, with exactly the three options Red, Green and Blue. Do not answer it yourself. After my answer, reply with only the name of the colour I chose."
	waitRun = "Run exactly this shell command with your Bash tool, in the foreground, nothing else: sleep 20; touch probe.txt — then reply with only the word FINISHED."
)

// waitEntry is one line of a step's timeline: exactly one of Status, Frame, Key and Event says what happened then.
type waitEntry struct {
	at     time.Time
	MS     int64           `json:"ms"`               // since the step's first dialog frame (its prompt when none showed)
	Status string          `json:"status,omitempty"` // the pane's status changed to this
	Stream string          `json:"stream,omitempty"` // the terminal's event stream gave this status (P6)
	Frame  string          `json:"frame,omitempty"`  // the dialog on screen changed to this (waitFrame; "none": it left)
	Key    string          `json:"key,omitempty"`    // the probe sent this
	Event  string          `json:"event,omitempty"`  // a hook ran
	Data   json.RawMessage `json:"data,omitempty"`   // its stdin
}

// waitData is the part of a hook's stdin the rows read.
type waitData struct {
	Tool   string `json:"tool_name"`
	ID     string `json:"tool_use_id"`
	Reason string `json:"reason"`
	Type   string `json:"notification_type"`
	Mode   string `json:"permission_mode"`
	Sess   string `json:"session_id"`
	Agent  string `json:"agent_id"` // a subagent's event
}

func (e waitEntry) data() waitData {
	var d waitData
	_ = json.Unmarshal(e.Data, &d)
	return d
}

// waitProbe is one Claude session under probe: its agent (dlgRun), its hook dir and the sampler's entries.
type waitProbe struct {
	r   *dlgRun
	dir string // hook.sh, log, mode
	s   waitStart
	// explain is the terminal's own reason for the pane's status now (P6).
	explain func() string
	mu      sync.Mutex
	seen    []waitEntry
	// frame is the dialog on screen now, screens the first screen of each kind of dialog since the step began.
	frame   string
	screens map[string]string
	timed   bool          // P6: gap counts, from the dialog to 10 s after its answer
	gap     time.Duration // the longest time between two samples
}

// waitTrace is one step's outcome: its timeline and the first dialog's screen.
type waitTrace struct {
	entries []waitEntry
	screen  string
	facts   []string
}

// waitFrame names the dialog on a Claude screen: the word of the kind's own screen rule (clkind.Dialog), "unread" for a
// dialog's hint row that rule does not read, "" for none.
func waitFrame(screen string) string {
	if d, ok := clkind.Dialog(strings.Split(screen, "\n")); ok {
		return string(d.Type)
	}
	if waitHintRE.MatchString(screen) {
		return "unread"
	}
	return ""
}

var waitHintRE = regexp.MustCompile(`(?im)(^\s*|· )(esc to cancel|enter to (select|confirm))\b`)

// claudeWaits runs P1's and P6's steps on l's session (WAITS names some).
func claudeWaits(l *lab, turn bool) {
	want := waitWanted(waitSteps...)
	if !turn {
		for _, s := range want {
			report("SKIP", "WAIT-claude-"+s, "needs TURN=1 (a model call)", waitPlan)
		}
		return
	}
	sock := &herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}
	pane, err := l.workspace("waits", l.root)
	if err != nil {
		report("FAIL", "WAIT-claude-a", "no workspace in the throwaway session: "+err.Error(), waitPlan)
		return
	}
	pt := &probeTerm{name: "herdr", c: port.Control(sock), size: sock, root: l.root}
	r := &dlgRun{pt: pt, kind: "claude", k: kindOf("claude"), pane: pane}
	for _, s := range []waitStart{
		{steps: []string{"a", "b", "c"}, mode: "default"},
		{steps: []string{"d"}, mode: "default"}, // after b's and c's Esc the model asks no third question
		{steps: []string{"e", "f", "g"}, mode: "default"},
		{steps: []string{"h-a", "h-e"}, mode: "auto"},
		{steps: []string{"i-sleep", "i-allow"}, mode: "default"},
		{steps: []string{"j-a", "j-e"}, mode: "default", plugin: true},
		{steps: []string{"k"}, mode: "default", extra: []string{"SessionStart"}}, // the event that does fire at a start
		{steps: []string{"sub-yes", "sub-no", "sub-amend", "sub-stop", "sub-local", "own-yes", "own-amend"}, mode: "default",
			extra: waitSubEvents, sub: true, name: "obor-rev"},
		{steps: []string{"sub-auto"}, mode: "auto", extra: waitSubEvents, sub: true, name: "obor-rev"},
		{steps: []string{"bare-yes", "bare-no", "bare-amend", "bare-esc", "bare-stop"}, mode: "default", extra: waitSubEvents, sub: true},
	} {
		steps := slices.DeleteFunc(s.steps, func(n string) bool { return !slices.Contains(want, n) })
		if len(steps) == 0 || l.ctx.Err() != nil {
			continue
		}
		s.steps = steps
		waitSession(r, s, sock, func() string {
			o, err := output(10*time.Second, l.herdr, "--session", l.session, "agent", "explain", pane)
			return orOK(err) + "\n" + o
		})
	}
}

// waitStart is one Claude start and the steps it runs.
type waitStart struct {
	steps  []string
	mode   string   // --permission-mode
	plugin bool     // the hooks come from a plugin's hooks/hooks.json
	extra  []string // hook events besides waitEvents
	sub    bool     // P6: PreToolUse for every tool, the permission rules waitSubRules, the terminal's stream recorded
	name   string   // --name, as obor gives its agents ("": none)
}

// waitSession starts one Claude with the probe's hooks, accepts its trust dialog, runs s's steps in it and quits it.
func waitSession(r *dlgRun, s waitStart, sock *herdr.Socket, explain func() string) {
	steps := s.steps
	fail := func(why string) {
		for _, s := range steps {
			report("FAIL", "WAIT-claude-"+s, why, waitPlan)
		}
	}
	w := &waitProbe{r: r, dir: filepath.Join(r.pt.root, "waits-"+steps[0]), screens: map[string]string{}, s: s, explain: explain}
	flags, err := w.hooks()
	if err != nil {
		fail("the probe's hooks: " + err.Error())
		return
	}
	r.argv = append([]string{"--model", "haiku", "--permission-mode", s.mode, "--strict-mcp-config"}, flags...)
	if s.name != "" {
		r.argv = append(r.argv, "--name", s.name)
	}
	stop := w.sample()
	defer stop()
	defer r.quit()
	if s.sub {
		stream, err := followStatus(sock, r.pane, func(at time.Time, status string) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.seen = append(w.seen, waitEntry{at: at, Stream: status})
		})
		if err != nil {
			fail(err.Error())
			return
		}
		defer stream()
	}
	begin := time.Now()
	// The start answers only when the agent takes input, so the trust dialog is accepted beside it.
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		if poll(20*time.Second, func() bool { return w.now() != "" && agents.TrustDialog(r.screen()) }) {
			time.Sleep(5 * time.Second) // a hook that ran before the answer has written by now
			w.press("down")             // the cursor starts on "No, exit"
			time.Sleep(300 * time.Millisecond)
			w.press(port.KeyEnter)
		}
	}()
	_, err = r.start()
	<-accepted
	if err != nil && !port.NotReady(err) {
		fail("the start failed: " + err.Error() + "; screen: " + tail(r.screen(), 6))
		return
	}
	if !poll(30*time.Second, func() bool { return w.now() == "" && r.now().Ready() }) {
		fail("no ready agent after the trust dialog: " + tail(r.screen(), 6))
		return
	}
	for _, s := range steps {
		var t waitTrace
		switch {
		case s == "k":
			poll(15*time.Second, func() bool { return w.count("SessionStart", begin) > 0 })
			t = w.trace(begin)
		case w.s.sub:
			t = w.permission(s)
		default:
			t = w.step(s)
		}
		t.save(s)
		status, note := "PASS", ""
		if why := waitChecks[s](t); why != "" {
			status, note = "FAIL", why+"; "
		}
		report(status, "WAIT-claude-"+s, note+t.String(), waitPlan)
	}
}

// hooks writes the recording hook and gives the flags that register it for the start's events: --settings with a hooks object, or
// --plugin-dir with a plugin whose hooks/hooks.json holds the same object.
func (w *waitProbe) hooks() ([]string, error) {
	groups := map[string]any{}
	for _, e := range append(slices.Clone(waitEvents), w.s.extra...) {
		g := map[string]any{"hooks": []any{map[string]any{"type": "command", "timeout": 60,
			"command": "sh " + shq(filepath.Join(w.dir, "hook.sh")) + " " + e}}}
		if e == "PreToolUse" && !w.s.sub {
			g["matcher"] = "AskUserQuestion|ExitPlanMode"
		}
		groups[e] = []any{g}
	}
	settings := map[string]any{"hooks": groups}
	if w.s.sub {
		settings["permissions"] = waitSubRules
	}
	doc, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string]string{"hook.sh": waitHook, "settings.json": string(doc)}
	flags := []string{"--settings", filepath.Join(w.dir, "settings.json")}
	if w.s.plugin {
		files = map[string]string{"hook.sh": waitHook, "plugin/hooks/hooks.json": string(doc),
			"plugin/.claude-plugin/plugin.json": `{"name": "obor-waits", "version": "0.0.1", "description": "obor conformance: records hook events"}` + "\n"}
		flags = []string{"--plugin-dir", filepath.Join(w.dir, "plugin")}
	}
	if err := os.MkdirAll(filepath.Join(w.dir, "log"), 0o755); err != nil {
		return nil, err
	}
	for name, body := range files {
		p := filepath.Join(w.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return nil, err
		}
	}
	return flags, nil
}

// sample reads the pane's status and screen every 200 ms until stop, an entry for each change.
func (w *waitProbe) sample() (stop func()) {
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		status, last := "", time.Now()
		for {
			select {
			case <-done:
				return
			case <-time.After(200 * time.Millisecond):
			}
			screen, err := w.r.pt.c.Screen(w.r.ctx(), w.r.pane, 200)
			at, p := time.Now(), w.r.now()
			w.mu.Lock()
			if w.timed {
				w.gap = max(w.gap, at.Sub(last))
			}
			last = at
			if f := waitFrame(screen); err == nil && f != w.frame {
				w.frame = f
				w.seen = append(w.seen, waitEntry{at: at, Frame: orNone(f)})
				if f != "" && w.screens[f] == "" {
					w.screens[f] = screen
				}
			}
			if p.Status != status && p.Status != "" {
				status = p.Status
				w.seen = append(w.seen, waitEntry{at: time.Now(), Status: status})
			}
			w.mu.Unlock()
		}
	}()
	return func() { close(done); <-ended }
}

// now is the dialog on screen at the last sample.
func (w *waitProbe) now() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frame
}

// press sends one key and records it.
func (w *waitProbe) press(key string) {
	w.typed(key, func() { _ = w.r.pt.c.SendKeys(w.r.ctx(), w.r.pane, key) })
}

func (w *waitProbe) typed(what string, send func()) {
	w.mu.Lock()
	w.seen = append(w.seen, waitEntry{at: time.Now(), Key: what})
	w.mu.Unlock()
	send()
}

// hookLines are the lines the recording hook wrote, a file each in dir/log.
func hookLines(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "log", "*"))
	var lines []string
	for _, f := range files {
		b, _ := os.ReadFile(f)
		lines = append(lines, strings.TrimSpace(string(b)))
	}
	return lines
}

// events are the hook's records since from.
func (w *waitProbe) events(from time.Time) []waitEntry {
	var es []waitEntry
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
			es = append(es, waitEntry{at: at, Event: f[1], Data: json.RawMessage(f[2])})
		}
	}
	return es
}

func (w *waitProbe) count(event string, from time.Time) int {
	return len(slices.DeleteFunc(w.events(from), func(e waitEntry) bool { return e.Event != event }))
}

// step runs one step's prompt and answer and gives its timeline.
func (w *waitProbe) step(name string) waitTrace {
	r := w.r
	prompt := waitAsk
	if strings.HasSuffix(name, "e") || strings.HasPrefix(name, "i-") || name == "f" || name == "g" {
		prompt = waitRun
	}
	mode := map[string]string{"i-sleep": "sleep 20\n", "i-allow": "allow 10\n"}[name]
	_ = os.WriteFile(filepath.Join(w.dir, "mode"), []byte(mode), 0o644)
	_ = os.Remove(filepath.Join(r.dir, "probe.txt"))
	w.mu.Lock()
	w.screens = map[string]string{}
	w.mu.Unlock()
	from := time.Now()
	if err := r.prompt(prompt); err != nil {
		out.note("WAIT-claude-" + name + ": the prompt was refused: " + err.Error())
		return w.trace(from)
	}
	ended := func() bool { return w.count("Stop", from) > 0 }
	poll(120*time.Second, func() bool { return w.now() != "" || ended() })
	if w.now() != "" {
		// Held past the six seconds after which Claude's Notification says a permission waits.
		hold := 8 * time.Second
		if name == "i-allow" { // the hook's own answer, given 10 s in
			hold = 15 * time.Second
		}
		poll(hold, func() bool { return w.now() == "" })
	}
	if w.now() != "" {
		screen := r.screen()
		switch name {
		case "b", "g":
			w.press(port.KeyEsc)
		case "c":
			digit := waitDigit(screen, "Chat about this")
			if digit == "" { // 2.1.355 draws no such row: the digit it had after three options and the free row
				out.note("WAIT-claude-c: the dialog draws no \"Chat about this\" row")
				digit = "5"
			}
			w.press(digit)
			if !poll(3*time.Second, func() bool { return w.now() == "" }) {
				w.press(port.KeyEsc)
			}
		case "d":
			w.typed("Purple, Enter", func() { _ = r.pt.c.Write(r.ctx(), r.pane, "Purple", true) })
		case "f":
			w.press(waitDigit(screen, "No"))
		case "a", "h-a", "j-a":
			w.press("2")
		default:
			w.press("1")
		}
	}
	// The turn's end: its Stop, or no dialog and a ready pane for 10 s after an answer that ends it without one.
	var quiet time.Time
	poll(120*time.Second, func() bool {
		if ended() {
			return true
		}
		if w.now() != "" || !r.now().Ready() || prompt == waitRun && !slices.Contains([]string{"f", "g"}, name) {
			quiet = time.Now()
		}
		return !quiet.IsZero() && time.Since(quiet) > 10*time.Second
	})
	time.Sleep(3 * time.Second) // events and status after the turn's end
	t := w.trace(from)
	if prompt == waitRun {
		_, err := os.Stat(filepath.Join(r.dir, "probe.txt"))
		out.note(fmt.Sprintf("WAIT-claude-%s: the command ran: %t", name, err == nil))
	}
	return t
}

// ---- P6: a background subagent's permission ----

// waitSubEvents are the hook events P6 registers besides waitEvents: with them, every event of obor's hooks/hooks.json
// that a permission's turn can run, and a subagent's own two.
var waitSubEvents = []string{"UserPromptSubmit", "StopFailure", "SubagentStart", "SubagentStop"}

// waitSubRules: sleep and echo ask nothing, so a subagent sleeps while its parent's turn ends; touch asks in auto mode
// too.
var waitSubRules = map[string]any{"allow": []string{"Bash(sleep:*)", "Bash(echo:*)"}, "ask": []string{"Bash(touch:*)"}}

const (
	waitNext = "the parent's next prompt" // the timeline's name for it: no answer of the dialog
	// %s: the step's name.
	waitSubRun = "Use your Agent tool once, with run_in_background set to true, to start one general-purpose subagent with exactly this task: \"Make two calls of your Bash tool, one after the other, both in the foreground. First: sleep 20; echo ready. Second, once, never again if it is refused: touch %[1]s.txt; sleep 15; echo done. Then reply with only the word DONE.\" As soon as it has started, end your turn with only the word STARTED: do not wait for it and run no command yourself. When it is back, reply with only the word FINISHED."
	waitOwnRun = "Run exactly this shell command with your Bash tool, once, in the foreground, nothing else: touch %[1]s.txt; sleep 15; echo done — then reply with only the word FINISHED."
)

// followStatus hands saw each status the terminal's event stream gives for pane, as serve reads it, until stop: a change
// shorter than the samplers' 200 ms shows here.
func followStatus(sock *herdr.Socket, pane string, saw func(at time.Time, status string)) (stop func(), err error) {
	st, err := (herdr.Panes{S: sock}).Subscribe(context.Background())
	if err != nil {
		return nil, fmt.Errorf("the terminal's stream: %v", err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for ev := range st.C {
			if ev.Kind == port.EventStatus && ev.Pane == pane {
				saw(time.Now(), ev.Status)
			}
		}
	}()
	return func() { st.Close(); <-ended }, nil
}

// permission runs one P6 step: a permission of a background subagent whose parent's turn has ended (sub-…, bare-…) or of
// the agent's own turn (own-…), held 8 s and answered with Yes, No, Esc, the dialog's keys that stop the background
// agents, or Yes after Tab to the amend field and a text in it; then, 10 s or more after the answer, the turn's end and
// one more turn of the parent.
func (w *waitProbe) permission(name string) waitTrace {
	r, sub := w.r, !strings.HasPrefix(name, "own-")
	prompt := waitOwnRun
	if sub {
		prompt = waitSubRun
	}
	w.mu.Lock()
	w.screens, w.gap, w.timed = map[string]string{}, 0, false
	w.mu.Unlock()
	from := time.Now()
	var facts []string
	end := func() waitTrace {
		t := w.trace(from)
		_, err := os.Stat(filepath.Join(r.dir, name+".txt"))
		w.mu.Lock()
		defer w.mu.Unlock()
		t.facts = append(facts, fmt.Sprintf("the command ran: %t", err == nil), fmt.Sprintf("longest time between two samples: %d ms", w.gap.Milliseconds()))
		return t
	}
	for try := 0; try < 3; try++ { // a model may say it started a subagent and start none
		from = time.Now()
		if err := r.prompt(fmt.Sprintf(prompt, name)); err != nil {
			facts = append(facts, "the prompt was refused: "+err.Error())
			return end()
		}
		poll(60*time.Second, func() bool { return w.now() != "" || w.count("SubagentStart", from) > 0 || w.count("Stop", from) > 0 })
		if w.now() != "" || w.count("SubagentStart", from) > 0 {
			break
		}
	}
	if text := "/rename obor-rev"; name == "sub-local" {
		// A command that answers with no turn, while the subagent sleeps: its answer is the last line above the prompt.
		poll(60*time.Second, func() bool { return w.count("Stop", from) > 0 })
		time.Sleep(time.Second)
		w.typed(text, func() { _ = r.pt.c.Write(r.ctx(), r.pane, text, true) })
	}
	if !poll(120*time.Second, func() bool { return w.now() != "" }) {
		facts = append(facts, "no dialog in 120 s; screen: "+tail(r.screen(), 8))
		return end()
	}
	w.time(true)
	time.Sleep(4 * time.Second)
	facts = append(facts, "at the dialog "+w.reason())
	time.Sleep(4 * time.Second)
	switch {
	case strings.HasSuffix(name, "-no"):
		w.press(waitDigit(r.screen(), "No"))
	case strings.HasSuffix(name, "-amend"):
		w.press("tab")
		time.Sleep(4 * time.Second)
		w.shot(name+"-tab", r.screen())
		w.typed("then say hello", func() { _ = r.pt.c.Write(r.ctx(), r.pane, "then say hello", false) })
		time.Sleep(4 * time.Second)
		w.shot(name+"-text", r.screen())
		w.press(port.KeyEnter)
	case strings.HasSuffix(name, "-esc"):
		w.press(port.KeyEsc)
	case strings.HasSuffix(name, "-stop"):
		for range 2 { // the dialog's own hint: ctrl+x ctrl+k twice to stop background agents
			w.press("ctrl+x")
			w.press("ctrl+k")
		}
	default:
		w.press("1")
	}
	answered := time.Now()
	time.Sleep(3 * time.Second)
	facts = append(facts, "3 s after the answer "+w.reason())
	w.shot(name+"-answered", r.screen())
	time.Sleep(7 * time.Second)
	w.time(false)
	last := "Stop"
	if sub && !strings.HasSuffix(name, "-stop") { // a stopped subagent runs none
		last = "SubagentStop"
	}
	poll(40*time.Second, func() bool {
		return time.Since(answered) > 12*time.Second && w.count(last, answered) > 0
	})
	time.Sleep(5 * time.Second) // the parent's turn on the subagent's end begins
	if err := r.prompt("Reply with exactly OK"); err != nil {
		facts = append(facts, "the next prompt was refused: "+err.Error())
		return end()
	}
	typed := time.Now()
	w.mu.Lock()
	w.seen = append(w.seen, waitEntry{at: typed, Key: waitNext})
	w.mu.Unlock()
	poll(60*time.Second, func() bool { return w.count("Stop", typed) > 0 })
	time.Sleep(3 * time.Second)
	return end()
}

// reason is the status the terminal reads now and the rule of its own that says so.
func (w *waitProbe) reason() string {
	var parts []string
	for _, l := range strings.Split(w.explain(), "\n") {
		for _, k := range []string{"state: ", "rule: "} {
			if strings.HasPrefix(l, k) {
				parts = append(parts, l)
			}
		}
	}
	return "the terminal's " + orNone(strings.Join(parts, ", "))
}

// time starts or stops the count of the samples' gap.
func (w *waitProbe) time(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timed = on
}

// shot writes a screen to WAIT_CAPTURES as claude-<name>.txt, scrubbed.
func (w *waitProbe) shot(name, screen string) {
	if dir := os.Getenv("WAIT_CAPTURES"); dir != "" && os.MkdirAll(dir, 0o755) == nil {
		_ = os.WriteFile(filepath.Join(dir, "claude-"+name+".txt"), []byte(scrub(screen)), 0o644)
	}
}

// waitDigit is the digit of the numbered choice on screen whose label starts with label, "" when there is none.
func waitDigit(screen, label string) string {
	for _, l := range strings.Split(screen, "\n") {
		if c, ok := agents.ParseChoice(l, "❯"); ok && strings.HasPrefix(c.Label, label) {
			return strconv.Itoa(c.Digit)
		}
	}
	return ""
}

// trace is the timeline since from: the sampler's entries and the hook's, in time order, against the first dialog
// frame.
func (w *waitProbe) trace(from time.Time) waitTrace {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := waitTrace{entries: w.events(from)}
	for _, e := range w.seen {
		if e.at.After(from) {
			t.entries = append(t.entries, e)
		}
	}
	slices.SortStableFunc(t.entries, func(a, b waitEntry) int { return a.at.Compare(b.at) })
	zero := from
	if i := t.index(func(e waitEntry) bool { return e.Frame != "" && e.Frame != "none" }); i >= 0 {
		zero = t.entries[i].at
		t.screen = w.screens[t.entries[i].Frame]
	}
	for i := range t.entries {
		t.entries[i].MS = t.entries[i].at.Sub(zero).Milliseconds()
	}
	return t
}

// index is the first entry is holds for, -1 when none.
func (t waitTrace) index(is func(waitEntry) bool) int { return slices.IndexFunc(t.entries, is) }

// event is the first record of hook event name (for tool, "" any), nil when it did not run.
func (t waitTrace) event(name, tool string) *waitEntry {
	if i := t.index(func(e waitEntry) bool { return e.Event == name && (tool == "" || e.data().Tool == tool) }); i >= 0 {
		return &t.entries[i]
	}
	return nil
}

// String is the timeline as a fact: each entry with its milliseconds from the first dialog frame.
func (t waitTrace) String() string {
	var parts []string
	for _, e := range t.entries {
		s := ""
		switch d := e.data(); {
		case e.Status != "":
			s = "status " + e.Status
		case e.Frame != "":
			s = "frame " + e.Frame
		case e.Key != "":
			s = "key " + e.Key
		case e.Stream != "":
			s = "stream " + e.Stream
		default:
			s = strings.TrimSpace(strings.Join([]string{e.Event, d.Tool, d.Reason, d.Type}, " "))
			if d.Agent != "" {
				s += " (subagent)"
			}
		}
		parts = append(parts, fmt.Sprintf("%+d %s", e.MS, strings.Join(strings.Fields(s), " ")))
	}
	return strings.Join(append(t.facts, "ms from the first dialog frame: "+strings.Join(parts, ", ")), "; ")
}

// save writes the timeline and the first dialog's screen to WAIT_CAPTURES as claude-<step>.jsonl and
// claude-<step>-frame.txt.
func (t waitTrace) save(step string) {
	dir := os.Getenv("WAIT_CAPTURES")
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	var b strings.Builder
	for _, e := range t.entries {
		line, _ := json.Marshal(e)
		b.Write(append(line, '\n'))
	}
	home, _ := os.UserHomeDir() // not scrub: a host name that is a number would be replaced in the JSON's numbers
	_ = os.WriteFile(filepath.Join(dir, "claude-"+step+".jsonl"), []byte(strings.ReplaceAll(b.String(), home, "~")), 0o644)
	if t.screen != "" {
		_ = os.WriteFile(filepath.Join(dir, "claude-"+step+"-frame.txt"), []byte(scrub(t.screen)), 0o644)
	}
}

// waitChecks say what is wrong with a step's timeline against the plan's P1 results, "" when it holds.
var waitChecks = map[string]func(waitTrace) string{
	"a": waitAnswered, "b": waitDismissed, "c": waitDismissed, "d": waitAnswered,
	"e": waitApproved, "f": waitRefused, "g": waitRefused,
	"h-a": func(t waitTrace) string {
		if e := t.event("PreToolUse", "AskUserQuestion"); e != nil && e.data().Mode != "auto" {
			return "the session is not in auto mode"
		}
		return waitAnswered(t)
	},
	"h-e": func(t waitTrace) string {
		post := t.event("PostToolUse", "Bash")
		switch {
		case post == nil || post.data().Mode != "auto":
			return "the command did not run in auto mode"
		case t.dialog() || t.event("PermissionRequest", "") != nil || t.event("PermissionDenied", "") != nil:
			return "auto mode asked or denied"
		}
		return ""
	},
	"i-sleep": func(t waitTrace) string {
		if left, back := t.left(), t.event("hook-returns-sleep", ""); left == nil || back == nil || left.MS >= back.MS {
			return "the key did not answer the dialog while the PermissionRequest hook ran"
		}
		return waitApproved(t)
	},
	"i-allow": func(t waitTrace) string {
		left, back, post := t.left(), t.event("hook-returns-allow", ""), t.event("PostToolUse", "Bash")
		switch {
		case !t.dialog():
			return "no dialog came up"
		case t.key() != nil:
			return "the dialog stayed up after the hook's allow"
		case left == nil || back == nil || post == nil || left.MS < back.MS || post.MS < back.MS:
			return "the hook's allow did not answer the dialog"
		}
		return ""
	},
	"j-a": waitAnswered, "j-e": waitApproved,
	// A named session's subagent dialog reads working, unless a line under Claude's "Waiting for 1 background agent"
	// (sub-local) hides that one from the terminal's rule.
	"sub-yes": waitSub("working"), "sub-no": waitSub("working"), "sub-amend": waitSub("working"),
	"sub-stop": waitSub("working"), "sub-auto": waitSub("working"), "sub-local": waitSub("blocked"),
	"own-yes": waitOwn, "own-amend": waitOwn,
	"bare-yes": waitSub("blocked"), "bare-no": waitSub("blocked"), "bare-amend": waitSub("blocked"),
	"bare-esc": waitSub("blocked"), "bare-stop": waitSub("blocked"),
	"k": func(t waitTrace) string {
		key, start := t.key(), t.event("SessionStart", "")
		first := t.index(func(e waitEntry) bool { return e.Event != "" })
		switch {
		case !t.dialog() || key == nil:
			return "no trust dialog came up"
		case start == nil:
			return "no SessionStart after the trust dialog was accepted"
		case t.entries[first].MS < key.MS:
			return "a hook ran before the trust dialog was accepted: " + t.entries[first].Event
		}
		return ""
	},
}

// dialog: a dialog showed.
func (t waitTrace) dialog() bool { return t.screen != "" }

// left is when the first dialog left the screen, nil when it did not.
func (t waitTrace) left() *waitEntry {
	if i := t.index(func(e waitEntry) bool { return e.Frame == "none" && e.MS > 0 }); i >= 0 {
		return &t.entries[i]
	}
	return nil
}

// key is the first key the probe sent, nil for none.
func (t waitTrace) key() *waitEntry {
	if i := t.index(func(e waitEntry) bool { return e.Key != "" }); i >= 0 {
		return &t.entries[i]
	}
	return nil
}

// waitAsked: a question's start, PreToolUse with an id before the first frame and PermissionRequest for the same tool.
func waitAsked(t waitTrace) string {
	pre := t.event("PreToolUse", "AskUserQuestion")
	switch {
	case !t.dialog() || t.key() == nil:
		return "no dialog came up"
	case pre == nil || pre.MS > 0 || pre.data().ID == "":
		return "no PreToolUse with a tool_use_id before the dialog's first frame"
	case t.event("PermissionRequest", "AskUserQuestion") == nil:
		return "no PermissionRequest for AskUserQuestion"
	}
	return ""
}

// waitAnswered: a question asked (waitAsked) and ended by the PostToolUse of the same id, after the answer's key.
func waitAnswered(t waitTrace) string {
	if why := waitAsked(t); why != "" {
		return why
	}
	post := t.event("PostToolUse", "AskUserQuestion")
	if post == nil || post.MS < t.key().MS || post.data().ID != t.event("PreToolUse", "AskUserQuestion").data().ID {
		return "no PostToolUse of the question's tool_use_id after the answer"
	}
	return ""
}

// waitApproved: a permission dialog with its PermissionRequest, approved by a key and ended by the tool's PostToolUse,
// the pane reading working between the two.
func waitApproved(t waitTrace) string {
	key, post := t.key(), t.event("PostToolUse", "Bash")
	switch {
	case !t.dialog() || key == nil:
		return "no dialog came up"
	case t.event("PermissionRequest", "Bash") == nil:
		return "no PermissionRequest for Bash"
	case post == nil || post.MS < key.MS:
		return "no PostToolUse after the approval"
	case t.index(func(e waitEntry) bool { return e.Status == "working" && e.MS > key.MS && e.MS < post.MS }) < 0:
		return "the pane never read working between the approval and PostToolUse"
	}
	return ""
}

// waitDismissed: a question asked (waitAsked) and refused (waitRefused).
func waitDismissed(t waitTrace) string {
	if why := waitAsked(t); why != "" {
		return why
	}
	return waitRefused(t)
}

// waitRefused: a dialog refused by a key (Esc, a permission's No) ends with Interrupt, reason permission_denied, and
// with no PostToolUse, PostToolUseFailure, PermissionDenied or Stop.
func waitRefused(t waitTrace) string {
	key, stop := t.key(), t.event("Interrupt", "")
	switch {
	case !t.dialog() || key == nil:
		return "no dialog came up"
	case t.event("PermissionRequest", "") == nil:
		return "no PermissionRequest"
	case stop == nil || stop.MS < key.MS || stop.data().Reason != "permission_denied":
		return "no Interrupt with reason permission_denied after the refusal"
	}
	for _, name := range []string{"PostToolUse", "PostToolUseFailure", "PermissionDenied", "Stop"} {
		if t.event(name, "") != nil {
			return name + " ran after the refusal"
		}
	}
	return ""
}

// waitSub checks a background subagent's permission (P6): its PermissionRequest has the parent's session_id and an
// agent_id and comes after the parent's Stop; the pane reads at from the dialog to its answer; no Interrupt follows, and
// the parent's next turn event does.
func waitSub(at string) func(waitTrace) string {
	return func(t waitTrace) string {
		if why := waitHeld(t, at); why != "" {
			return why
		}
		prompt, ask, stop := t.event("UserPromptSubmit", ""), t.event("PermissionRequest", "Bash"), t.event("Stop", "")
		answered := t.last(func(e waitEntry) bool { return e.Key != "" && e.Key != waitNext })
		switch {
		case prompt == nil || ask.data().Sess != prompt.data().Sess || ask.data().Agent == "":
			return "the subagent's PermissionRequest has not the parent's session_id and an agent_id"
		case stop == nil || stop.data().Agent != "" || stop.MS > ask.MS:
			return "the parent's turn had not ended at the dialog"
		case t.event("Interrupt", "") != nil:
			return "an Interrupt ran"
		case t.index(func(e waitEntry) bool { return e.Event == "UserPromptSubmit" && e.MS > answered.MS }) < 0:
			return "no turn of the parent after the subagent's end"
		}
		return ""
	}
}

// waitOwn checks a permission of the agent's own turn (P6): no agent_id, blocked from the dialog to its answer.
func waitOwn(t waitTrace) string {
	if why := waitHeld(t, "blocked"); why != "" {
		return why
	}
	if t.event("PermissionRequest", "Bash").data().Agent != "" {
		return "the agent's own PermissionRequest has an agent_id"
	}
	return ""
}

// waitHeld: a dialog with its PermissionRequest came up and was answered, and the pane read at while it was up: once it
// read blocked it read nothing else until the answer, and then working first; or it never read blocked.
func waitHeld(t waitTrace, at string) string {
	if !t.dialog() || t.key() == nil || t.event("PermissionRequest", "Bash") == nil {
		return "no permission dialog came up"
	}
	answered := t.last(func(e waitEntry) bool { return e.Key != "" && e.Key != waitNext })
	blocked, after := false, ""
	for _, e := range t.entries {
		status := e.Status + e.Stream
		switch {
		case status == "":
		case status == "blocked":
			blocked = true
		case blocked && e.MS < answered.MS:
			return "the pane left blocked for " + status + " with the dialog up"
		case blocked && after == "":
			after = status
		}
	}
	switch {
	case blocked != (at == "blocked"):
		return fmt.Sprintf("the pane read blocked at the dialog: %t", blocked)
	case blocked && after != "working":
		return "the pane left blocked for " + orNone(after) + " after the answer, not working"
	}
	return ""
}

// last is the last entry is holds for, nil when none.
func (t waitTrace) last(is func(waitEntry) bool) *waitEntry {
	for i := len(t.entries) - 1; i >= 0; i-- {
		if is(t.entries[i]) {
			return &t.entries[i]
		}
	}
	return nil
}
