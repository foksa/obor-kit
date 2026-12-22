//go:build conformance

// The rows of a kind's own events for a wait on the owner (docs/research/dialog-waits-by-hook.md, probes P2 to P4), in
// each kind's live tier with TURN=1 (model calls), or alone:
//
//	`make conformance KIND=opencode|agy|pi TIER=live TURN=1 [WAITS=1|<step>,…] [WAIT_CAPTURES=<dir>]`
//
// WAIT-<kind>-<step> opens one dialog in a pane of the kind's throwaway herdr session, in a fresh scratch dir outside
// any obor project, and answers it with keys. The kind runs the probe's own plugin (OpenCode), workspace hook (agy) or
// extension (pi), never obor's: it appends each event as one line {at, src, name, data} (at: epoch ms) to a file, and
// answers nothing but agy's neutral ask. Meanwhile the pane's status (the terminal's own word) and screen are read
// every 200 ms, so each event has a time against the dialog's first frame and against the key that answered it.
// A row FAILs when an event the plan's wait record needs is missing or its id pairs with no start. It WARNs when the
// model opened no dialog, and when agy draws no choices for a question its hook answered ask. WAITS=1 runs these rows
// without the rest of the kind's tier, WAITS=a,c those steps alone. WAIT_CAPTURES saves each step scrubbed, as
// <kind>-<step>-events.jsonl, -timeline.txt (the status changes), -screen.txt (the dialog's first frame),
// -gate-screen.txt (a dialog that came before it) and -key-<n>.txt (the screen after each key).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/testkit"
)

const kindWaitPlan = "docs/research/dialog-waits-by-hook.md"

// waitsOnly: the run asks for the WAIT rows alone (WAITS set).
func waitsOnly() bool { return os.Getenv("WAITS") != "" }

// waitWanted are those of steps the run asks for: all of them unless WAITS names some.
func waitWanted(steps ...string) []string {
	v := os.Getenv("WAITS")
	if v == "" || v == "1" {
		return steps
	}
	var out []string
	for _, s := range steps {
		if slices.Contains(strings.Split(v, ","), s) {
			out = append(out, s)
		}
	}
	return out
}

// waitKinds are the kinds with WAIT rows.
var waitKinds = map[string]func(w *kindWaits){"opencode": opencodeWaits, "agy": agyWaits, "pi": piWaits}

// kindWaits is one kind's WAIT rows: its pane, and the scratch dir its plugin, hook or extension and log sit in.
type kindWaits struct {
	*dlgRun
	box string
	log string // the events' file
}

// waitRows runs kind's WAIT rows in a pane of its own in l's session.
func waitRows(l *lab, kind string, turn bool) {
	rows, ok := waitKinds[kind]
	if !ok {
		return
	}
	skip := func(why string) {
		for _, id := range liveIDs[kind] {
			if strings.HasPrefix(id, "WAIT-") {
				report("SKIP", id, why, kindWaitPlan)
			}
		}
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
	pt := &probeTerm{name: "herdr", c: port.Control(&herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}),
		root: filepath.Join(l.root, "waits"), newPane: func(cwd string) (string, error) {
			return l.workspace(fmt.Sprintf("wait-%s-%d", kind, l.seq.Add(1)), cwd)
		}}
	w := &kindWaits{dlgRun: &dlgRun{pt: pt, kind: kind, k: k}, box: filepath.Join(pt.root, "box")}
	w.log = filepath.Join(w.box, "events.jsonl")
	if err := os.MkdirAll(w.box, 0o755); err != nil {
		skip(err.Error())
		return
	}
	rows(w)
	if w.pane != "" {
		w.quit()
	}
}

// ready starts the kind for steps in a new pane, the last start's agent ended first, and says whether to run them:
// false when the run asks for none of them, or the kind did not come up (each step's FAIL).
func (w *kindWaits) ready(steps ...string) bool {
	steps = waitWanted(steps...)
	if len(steps) == 0 {
		return false
	}
	if w.pane != "" {
		w.quit()
	}
	pane, err := w.pt.newPane(w.pt.root)
	why := ""
	if err != nil {
		why = "no pane: " + err.Error()
	} else {
		w.pane = pane
		why = w.startReady()
	}
	if why == "" {
		return true
	}
	for _, s := range steps {
		report("FAIL", w.id(s), why, kindWaitPlan)
	}
	return false
}

func (w *kindWaits) id(step string) string { return "WAIT-" + w.kind + "-" + step }

// waitEvent is one line of the log.
type waitEvent struct {
	At   float64         `json:"at"` // epoch ms
	Src  string          `json:"src"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

// str is the string at the dotted path in the event's data, "" when none.
func (e waitEvent) str(path string) string {
	var s string
	get(e.Data, path, &s)
	return s
}

// events are the log's whole lines after the first skip bytes.
func (w *kindWaits) events(skip int64) []waitEvent {
	b, err := os.ReadFile(w.log)
	if err != nil || int64(len(b)) <= skip {
		return nil
	}
	var out []waitEvent
	for _, line := range bytes.Split(b[skip:], []byte("\n")) {
		var e waitEvent
		if json.Unmarshal(line, &e) == nil && e.Name != "" {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// size is the log's length now: a step's events are the lines after it.
func (w *kindWaits) size() int64 {
	if fi, err := os.Stat(w.log); err == nil {
		return fi.Size()
	}
	return 0
}

// waitStep is one dialog: the prompt that opens it, how its frame is told on the screen, and the keys that answer it.
// more are sent, one at a time, while the frame (or moreUp's) is still up 2 s after the last key. A dialog in the way of
// it (gate, nil: none) is answered with the digit 1 after 3 s.
type waitStep struct {
	name, prompt string
	up, gate     func(screen string) bool
	keys, more   []string
	moreUp       func(screen string) bool
	asked        bool // agy: the hook answers the question's call ask
}

// waitSeen is what one step showed. Zero times: it did not happen.
type waitSeen struct {
	step              waitStep
	first, sent, gone time.Time // the dialog's first frame, the first key, the first read without the frame after it
	gated, granted    time.Time // the gate's first frame seen, and its key
	gateFrame         string
	keys              []waitKey
	frame             string // the first frame's screen, read again once it was drawn
	changes           []waitChange
	events            []waitEvent
	why               string // why the step proves nothing (no dialog came up, no key answers it): a WARN
}

// waitKey is one key sent: when, the send's refusal, and the screen 700 ms later.
type waitKey struct {
	name, screen string
	at           time.Time
	err          error
}

// waitChange is the pane's status or the frame changing between two reads.
type waitChange struct {
	at     time.Time
	status string
	up     bool
}

// watch reads the pane's status and screen every 200 ms until stop is called, which returns the changes.
func (w *kindWaits) watch(up func(string) bool, on func(waitChange)) (stop func() []waitChange) {
	var changes []waitChange
	end, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			screen, _ := w.pt.c.Screen(w.ctx(), w.pane, 200)
			c := waitChange{at: time.Now(), status: orNone(w.now().Status), up: up(screen)}
			if n := len(changes); n == 0 || changes[n-1].status != c.status || changes[n-1].up != c.up {
				changes = append(changes, c)
				on(c)
			}
			select {
			case <-end:
				return
			case <-tick.C:
			}
		}
	}()
	return func() []waitChange { close(end); <-ended; return changes }
}

// run opens s's dialog, holds it for 3 s, answers it, and waits for the turn's end.
func (w *kindWaits) run(s waitStep) waitSeen {
	seen := waitSeen{step: s}
	from := w.size()
	if !w.turnEnd(60 * time.Second) {
		seen.why = "the agent was not ready for the prompt; screen: " + tail(w.screen(), 4)
		return seen
	}
	var mu sync.Mutex
	var other time.Time // since when the pane reads blocked without s's frame: another dialog
	stop := w.watch(s.up, func(c waitChange) {
		mu.Lock()
		defer mu.Unlock()
		other = time.Time{}
		if c.status == "blocked" && !c.up {
			other = c.at
		}
		switch {
		case c.up && seen.first.IsZero():
			seen.first = c.at
		case !c.up && !seen.sent.IsZero() && seen.gone.IsZero():
			seen.gone = c.at
		}
	})
	is := func(t *time.Time) func() bool {
		return func() bool { mu.Lock(); defer mu.Unlock(); return !t.IsZero() }
	}
	if _, err := w.pt.c.Prompt(w.ctx(), w.pane, s.prompt, false); err != nil {
		seen.why = "the prompt was refused: " + err.Error()
	} else if poll(90*time.Second, func() bool {
		if s.gate != nil && seen.granted.IsZero() {
			if screen := w.screen(); s.gate(screen) {
				seen.gated, seen.gateFrame = time.Now(), screen
				time.Sleep(3 * time.Second)
				seen.granted = time.Now()
				_ = w.pt.c.SendKeys(w.ctx(), w.pane, "1")
			}
		}
		mu.Lock()
		defer mu.Unlock()
		return !seen.first.IsZero() || !other.IsZero() && time.Since(other) > 10*time.Second
	}); !is(&seen.first)() {
		seen.frame = w.screen()
		seen.why = "the step's dialog did not come up (status " + orNone(w.now().Status) + "); screen: " + tail(seen.frame, 6)
		_ = w.pt.c.SendKeys(w.ctx(), w.pane, port.KeyEsc)
	} else {
		time.Sleep(3 * time.Second)
		seen.frame = w.screen()
		mu.Lock()
		seen.sent = time.Now()
		mu.Unlock()
		press := func(k string) {
			key := waitKey{name: k, at: time.Now()}
			key.err = w.pt.c.SendKeys(w.ctx(), w.pane, k)
			time.Sleep(700 * time.Millisecond)
			key.screen = w.screen()
			seen.keys = append(seen.keys, key)
		}
		for _, k := range s.keys {
			press(k)
		}
		still := s.up
		if s.moreUp != nil {
			still = s.moreUp
		}
		for _, k := range s.more {
			time.Sleep(2 * time.Second)
			if still(w.screen()) {
				press(k)
			}
		}
		if !poll(10*time.Second, is(&seen.gone)) { // no key answered it
			_ = w.pt.c.SendKeys(w.ctx(), w.pane, port.KeyEsc)
		}
	}
	time.Sleep(time.Second) // the turn goes on: the status leaves blocked
	if !w.turnEnd(120 * time.Second) {
		_ = w.pt.c.SendKeys(w.ctx(), w.pane, port.KeyEsc)
	}
	time.Sleep(time.Second) // the turn's last events
	seen.changes = stop()
	seen.events = w.events(from)
	w.capture(seen)
	return seen
}

// ms is t against base in ms, signed ("+120 ms").
func ms(t, base time.Time) string { return fmt.Sprintf("%+d ms", t.Sub(base).Milliseconds()) }

func (e waitEvent) time() time.Time { return time.UnixMicro(int64(e.At * 1000)) }

// timeline is the status and frame changes against the dialog's first frame.
func (s waitSeen) timeline() string {
	base := s.first
	if base.IsZero() && len(s.changes) > 0 {
		base = s.changes[0].at
	}
	var parts []string
	for _, c := range s.changes {
		frame := "no dialog"
		if c.up {
			frame = "dialog"
		}
		parts = append(parts, fmt.Sprintf("%s %s/%s", ms(c.at, base), c.status, frame))
	}
	return strings.Join(parts, ", ")
}

// named are the step's events of one of names, in order.
func (s waitSeen) named(names ...string) []waitEvent {
	var out []waitEvent
	for _, e := range s.events {
		for _, n := range names {
			if e.Name == n {
				out = append(out, e)
			}
		}
	}
	return out
}

// eventFact is the events' names and times: a start against the first frame, one after the key against the key; the
// names alone when no frame came.
func (s waitSeen) eventFact(es []waitEvent) string {
	var parts []string
	if s.first.IsZero() {
		for _, e := range es {
			parts = append(parts, e.Name)
		}
		return orNone(strings.Join(parts, ", "))
	}
	for _, e := range es {
		at := ms(e.time(), s.first) + " of the first frame"
		for _, k := range s.keys { // the last key before the event
			if e.time().After(k.at) {
				at = ms(e.time(), k.at) + " of the key " + k.name
			}
		}
		parts = append(parts, e.Name+" "+at)
	}
	return orNone(strings.Join(parts, ", "))
}

// verdict reports step's row: a FAIL naming what is missing, a WARN with a step's why, else a PASS.
func (w *kindWaits) verdict(step string, facts []string, missing []string, seen ...waitSeen) {
	status := "PASS"
	for _, s := range seen {
		if s.why != "" {
			status = "WARN"
			facts = append(facts, s.step.name+": "+s.why)
		}
		if !s.granted.IsZero() {
			facts = append(facts, s.step.name+": another dialog came first, answered with 1")
		}
		facts = append(facts, s.step.name+" status: "+s.timeline())
	}
	if len(missing) > 0 {
		status = "FAIL"
		facts = append([]string{"missing: " + strings.Join(missing, "; ")}, facts...)
	}
	report(status, w.id(step), strings.Join(facts, "; "), kindWaitPlan)
}

// capture saves the step's events, status changes and first frame to WAIT_CAPTURES, scrubbed.
func (w *kindWaits) capture(s waitSeen) {
	dir := os.Getenv("WAIT_CAPTURES")
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	save := func(what, text string) {
		if strings.TrimSpace(text) != "" {
			_ = os.WriteFile(filepath.Join(dir, w.kind+"-"+s.step.name+"-"+what), []byte(scrub(text)), 0o644)
		}
	}
	var lines strings.Builder
	for _, e := range s.events {
		b, _ := json.Marshal(e)
		lines.Write(append(b, '\n'))
	}
	save("events.jsonl", lines.String())
	clock := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.UnixMilli()
	}
	if !s.granted.IsZero() {
		save("gate-screen.txt", s.gateFrame)
	}
	head := fmt.Sprintf("gate's frame at %d, its key at %d; first frame at %d, key at %d, frame gone at %d (epoch ms; 0: never)\n", clock(s.gated), clock(s.granted), clock(s.first), clock(s.sent), clock(s.gone))
	save("timeline.txt", head+strings.ReplaceAll(s.timeline(), ", ", "\n")+"\n")
	save("screen.txt", s.frame)
	for i, k := range s.keys {
		save(fmt.Sprintf("key-%d.txt", i+1), fmt.Sprintf("%s at %d (%v)\n%s", k.name, clock(k.at), orOK(k.err), k.screen))
	}
}

// askColour is the prompt of one question; tool names the kind's question tool.
func askColour(tool, mark string) string {
	return "Use your " + tool + " tool to ask me exactly one question: which colour I prefer, with exactly the three options " +
		"Red, Green and Blue. Do not answer it yourself. After my answer, or if I dismiss it, reply with only the word " + mark + "."
}

// runCommand is the prompt of one shell command.
func runCommand(command, mark string) string {
	return "Run exactly this shell command with your shell tool, nothing else: " + command + " — then reply with only the word " + mark + "."
}

// paired: the starts and ends hold one wait each way: at least one start, and every start's id has its end. The gaps.
func paired(starts, ends []waitEvent, startID, endID string) []string {
	if len(starts) == 0 {
		return []string{"no start event"}
	}
	var gaps []string
	for _, st := range starts {
		id, found := st.str(startID), false
		for _, e := range ends {
			found = found || e.str(endID) == id
		}
		if id == "" || !found {
			gaps = append(gaps, fmt.Sprintf("no end for %s %s=%q", st.Name, startID, id))
		}
	}
	return gaps
}

// ---- OpenCode (P2) ----

// ocWaitTypes are the plan's five event types.
var ocWaitTypes = []string{"form.created", "form.replied", "form.cancelled", "permission.asked", "permission.replied"}

// ocWaitPlugin is the probe's OpenCode plugin (%s: the log's path and the types it subscribes to, null for no filter,
// as JSON). An event of no wait type is logged by its name and session alone.
const ocWaitPlugin = `import fs from "node:fs";
const LOG = %s, TYPES = %s, WAITS = %s;
const log = (src, name, data) => fs.appendFileSync(LOG, JSON.stringify({ at: Date.now(), src, name, data }) + "\n");

async function setup(ctx) {
  log("plugin", "setup", { directory: ctx.location?.directory ?? null });
  await ctx.tool.hook("execute.before", async (c) => log("hook", "execute.before", { tool: c.tool, id: c.id, sessionID: c.sessionID, input: c.input }));
  await ctx.tool.hook("execute.after", async (c) => log("hook", "execute.after", { tool: c.tool, id: c.id, sessionID: c.sessionID, status: c.status ?? null }));
  (async () => {
    for await (const e of TYPES ? ctx.event.subscribe({ types: TYPES }) : ctx.event.subscribe()) {
      if (WAITS.includes(e.type) || e.type === "session.created") log("event", e.type, e);
      else log("event", e.type, { sessionID: e.data?.sessionID ?? null });
    }
  })().catch((err) => log("plugin", "subscribe-error", { message: String(err?.message ?? err) }));
}

export default { id: "obor.wait-probe", setup };
`

// ocPlugin writes the plugin subscribed to types (nil: no filter) and points the next start's config at it.
func (w *kindWaits) ocPlugin(name string, types []string) error {
	dir := filepath.Join(w.box, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	cfg := filepath.Join(w.box, name+".json")
	for path, body := range map[string]string{
		filepath.Join(dir, "package.json"): `{"name": "obor-wait-probe", "version": "0.0.0", "private": true, "type": "module", "main": "index.js", "exports": {".": "./index.js"}}`,
		filepath.Join(dir, "index.js"):     fmt.Sprintf(ocWaitPlugin, js(w.log), js(types), js(ocWaitTypes)),
		cfg:                                js(map[string]any{"plugins": []string{"file://" + dir}}),
	} {
		if err := os.WriteFile(path, []byte(body+"\n"), 0o644); err != nil {
			return err
		}
	}
	w.argv, w.env = []string{"--standalone"}, map[string]string{ocConfigVar: cfg}
	return nil
}

func ocQuestionUp(s string) bool { return strings.Contains(s, "esc dismiss") }

func ocPermissionUp(s string) bool {
	return strings.Contains(s, "Permission required") && strings.Contains(s, "Allow once")
}

// opencodeWaits is P2: a a question answered by its digit, b one dismissed, c a shell command allowed once, always and
// rejected; then, with no type filter on the subscription, all a's question again and d a question a subagent asks
// (its config allows the question tool, which OpenCode gives its primary agents alone).
func opencodeWaits(w *kindWaits) {
	if err := w.ocPlugin("five", ocWaitTypes); err != nil {
		report("FAIL", w.id("a"), err.Error(), kindWaitPlan)
		return
	}
	if w.ready("a", "b", "c") {
		for _, step := range waitWanted("a", "b", "c") {
			switch step {
			case "a":
				w.ocForm(step, w.ocQuestion(step, "2"), "form.replied")
			case "b":
				w.ocForm(step, w.ocQuestion(step, port.KeyEsc), "form.cancelled")
			case "c":
				w.ocPermission()
			}
		}
	}

	if err := w.ocPlugin("all", nil); err != nil {
		report("FAIL", w.id("all"), err.Error(), kindWaitPlan)
		return
	}
	w.prep = func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(`{"$schema": "https://opencode.ai/config.json",
  "model": "opencode-go/deepseek-v4.1-flash", "permission": {"question": "allow"}}`+"\n"), 0o644)
	}
	if w.ready("all", "d") {
		for _, step := range waitWanted("all", "d") {
			if step == "all" {
				w.ocForm(step, w.ocQuestion(step, "2"), "form.replied")
				continue
			}
			w.ocForm(step, w.run(waitStep{name: step, up: ocQuestionUp, keys: []string{"2"},
				prompt: "Use your subagent tool to start one general subagent, with this task for it: \"" + askColour("question", "ASKED") +
					"\" Ask me nothing yourself. When it is back, reply with only the word FINISHED."}), "form.replied")
		}
	}
}

// ocQuestion runs step name: one question of the question tool, answered with keys.
func (w *kindWaits) ocQuestion(name string, keys ...string) waitSeen {
	return w.run(waitStep{name: name, prompt: askColour("question", "FINISHED"), up: ocQuestionUp, keys: keys})
}

// ocForm reports a question's row: form.created paired with the end event named end by the form's id, the sessions the
// turn's events name, and how many of each type came.
func (w *kindWaits) ocForm(step string, s waitSeen, end string) {
	var missing []string
	waits := s.named("form.created", "form.replied", "form.cancelled")
	if s.why == "" {
		missing = paired(s.named("form.created"), s.named(end), "data.form.id", "data.id")
	}
	facts := []string{s.eventFact(waits)}
	count := map[string]int{}
	for _, e := range s.events {
		if e.Src == "event" {
			count[e.Name]++
		}
	}
	var types []string
	for _, n := range names(count) {
		types = append(types, fmt.Sprintf("%s ×%d", n, count[n]))
	}
	facts = append(facts, "event types: "+orNone(strings.Join(types, ", ")))
	for _, e := range append(s.named("session.created"), waits...) {
		facts = append(facts, e.Name+" "+string(e.Data))
	}
	w.verdict(step, facts, missing, s)
}

// ocPermission is step c: three shell commands that ask, each another program so an "always" covers no later one.
func (w *kindWaits) ocPermission() {
	var facts, missing []string
	var all []waitSeen
	for _, s := range []waitStep{
		{name: "c-once", prompt: runCommand("touch wait-1.txt", "FINISHED"), keys: []string{port.KeyEnter}},
		{name: "c-always", prompt: runCommand("mkdir wait-2.txt", "FINISHED"), keys: []string{"right", port.KeyEnter},
			more: []string{port.KeyEnter}, moreUp: func(s string) bool { return strings.Contains(s, "Always allow") }},
		{name: "c-reject", prompt: runCommand("cp /dev/null wait-3.txt", "FINISHED"), keys: []string{"right", "right", port.KeyEnter},
			more: []string{port.KeyEnter}, moreUp: func(s string) bool { return strings.Contains(s, "Reject permission") }},
	} {
		s.up = ocPermissionUp
		seen := w.run(s)
		all = append(all, seen)
		if seen.why != "" {
			continue
		}
		waits := seen.named("permission.asked", "permission.replied")
		for _, m := range paired(seen.named("permission.asked"), seen.named("permission.replied"), "data.id", "data.requestID") {
			missing = append(missing, s.name+": "+m)
		}
		facts = append(facts, s.name+": "+seen.eventFact(waits))
		for _, e := range waits {
			facts = append(facts, e.Name+" "+string(e.Data))
		}
	}
	w.verdict("c", facts, missing, all...)
}

// ---- agy (P3) ----

// agyWaitHook is the probe's agy hook (%s: the log's path, quoted for perl, and the tools it answers ask, as a pattern):
// it logs the event on stdin and answers those tools' PreToolUse ask (agy's own check decides), any other with no output
// (no opinion).
const agyWaitHook = `#!/usr/bin/perl
use strict;
use Time::HiRes qw(time);
my $at = time * 1000;
local $/;
my $in = <STDIN>;
$in =~ s/\s*\n\s*/ /g;
my ($name) = $in =~ /"hookEventName"\s*:\s*"(\w+)"/;
$name = "unnamed" unless $name;
open(my $f, ">>", %s) or exit 0;
syswrite($f, sprintf("{\"at\":%%.0f,\"src\":\"hook\",\"name\":\"%%s\",\"data\":%%s}\n", $at, $name, $in));
close($f);
print "{\"decision\":\"ask\"}" if $name eq "PreToolUse" && $in =~ /"name"\s*:\s*"(%s)"/;
`

// agyWaitEvents are the events the probe's hook is registered for; the two tool events take a matcher.
var agyWaitEvents = []string{"PreToolUse", "PostToolUse", "Stop", "PreInvocation", "PostInvocation"}

// agyWaits is P3, the hook answering nothing for ask_question: a a question answered by its digit and b one skipped,
// under a lane start's toolPermission always-proceed. Then, the hook answering it ask as obor's transport does: a-ask the
// same question as a lane, c a shell command approved and a-default a's question in agy's default mode (agentMode "",
// obor's role starts), where the ask first opens a permission dialog for the tool (gate).
func agyWaits(w *kindWaits) {
	steps := []string{"a", "b", "a-ask", "c", "a-default"}
	fail := func(status, why string) {
		for _, s := range waitWanted(steps...) {
			report(status, w.id(s), why, kindWaitPlan)
		}
	}
	model, why := agyModel(os.Getenv, agyModels)
	if model == "" {
		fail("SKIP", why)
		return
	}
	lane, role := filepath.Join(w.box, "lane.json"), filepath.Join(w.box, "role.json")
	err := errors.Join(os.WriteFile(lane, []byte("{\"toolPermission\": \"always-proceed\"}\n"), 0o644),
		os.WriteFile(role, []byte("{\"agentMode\": \"\"}\n"), 0o644))
	if err != nil {
		fail("FAIL", err.Error())
		return
	}
	const waiting = "Waiting..." // a question whose choices agy does not draw: its title row and this one
	drawn := func(s string) bool { return strings.Contains(s, "esc Skip") }
	question := waitStep{prompt: askColour("ask_question", "FINISHED"), keys: []string{"2"}, up: drawn}
	skipped, asked := question, question
	asked.asked = true
	skipped.keys = []string{port.KeyEsc}
	asked.up = func(s string) bool {
		return drawn(s) || strings.Contains(s, "? Which colour") && strings.Contains(s, waiting)
	}
	asked.gate = func(s string) bool { return strings.Contains(s, "Grant requested permission?") }

	w.agyStart(model, lane, "run_command")
	if w.ready("a", "b") {
		w.agyStep("a", question, "ask_question")
		w.agyStep("b", skipped, "ask_question")
	}
	w.agyStart(model, lane, "ask_question|run_command")
	if w.ready("a-ask") {
		w.agyStep("a-ask", asked, "ask_question")
	}
	w.agyStart(model, role, "ask_question|run_command")
	if w.ready("c", "a-default") {
		w.agyStep("c", waitStep{prompt: runCommand("touch wait-1.txt", "FINISHED"), keys: []string{"1"},
			up: func(s string) bool { return strings.Contains(s, "↑/↓ Navigate · tab Amend") }}, "run_command")
		w.agyStep("a-default", asked, "ask_question")
	}
}

// agyStart sets the next start: model, the settings file, and a workspace hooks file whose hook answers the tools of
// the pattern ask.
func (w *kindWaits) agyStart(model, settings, ask string) {
	w.argv = []string{"--model", model, "--settings", settings}
	w.prep = func(dir string) error {
		hook := filepath.Join(dir, "hook.pl")
		groups := map[string]any{}
		for _, e := range agyWaitEvents {
			handler := []any{map[string]any{"type": "command", "command": hook, "timeout": 30}}
			groups[e] = handler
			if strings.HasSuffix(e, "ToolUse") {
				groups[e] = []any{map[string]any{"matcher": "*", "hooks": handler}}
			}
		}
		b, _ := json.MarshalIndent(map[string]any{"wait-probe": groups}, "", "  ")
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, ".agents"), 0o755),
			os.WriteFile(hook, []byte(fmt.Sprintf(agyWaitHook, shq(w.log), ask)), 0o755),
			os.WriteFile(filepath.Join(dir, ".agents", "hooks.json"), b, 0o644)); err != nil {
			return err
		}
		return commitAll(dir, "the wait probe's hooks")
	}
}

// agyStep runs step name and reports its row: every event of the turn, and the call of tool paired by its toolCall.id.
func (w *kindWaits) agyStep(name string, s waitStep, tool string) {
	if len(waitWanted(name)) == 0 {
		return
	}
	s.name = name
	seen := w.run(s)
	if seen.why != "" && strings.Contains(strings.ToLower(seen.frame), "quota") {
		report("SKIP", w.id(name), "the model's quota is spent (agy says so): no turn ran", kindWaitPlan)
		return
	}
	var starts, ends []waitEvent
	for _, e := range seen.events {
		if e.str("toolCall.name") != tool {
			continue
		}
		if e.Name == "PreToolUse" {
			starts = append(starts, e)
		} else {
			ends = append(ends, e)
		}
	}
	var missing []string
	if seen.why == "" {
		missing = paired(starts, ends, "toolCall.id", "toolCall.id")
	}
	if len(starts) > 0 && len(missing) > 0 && s.asked { // agy 1.6.2's own doing: a fact, no regression
		seen.why, missing = "agy draws no choices after the hook's ask, and no key answers the question", nil
	}
	facts := []string{"every event: " + seen.eventFact(seen.events)}
	for _, e := range append(starts, ends...) {
		facts = append(facts, e.Name+" "+string(e.Data))
	}
	w.verdict(name, facts, missing, seen)
}

// ---- pi (P4) ----

// piWaitExtension is the probe's pi extension (%s: the log's path as JSON): two tools that open a dialog, logging the
// call and its answer, and a logger on each prompt event.
const piWaitExtension = `import fs from "node:fs";
const LOG = %s;
const log = (src: string, name: string, data: unknown) => fs.appendFileSync(LOG, JSON.stringify({ at: Date.now(), src, name, data }) + "\n");
const text = (t: string) => ({ content: [{ type: "text" as const, text: t }], details: {} });

export default function (pi: any) {
  for (const name of ["ui_prompt_start", "ui_prompt_end"]) pi.on(name, async (event: any) => log("event", name, event));
  const tool = (name: string, description: string, open: (ctx: any) => Promise<unknown>) =>
    pi.registerTool({
      name, label: name, description, parameters: { type: "object", properties: {} },
      async execute(id: string, _params: unknown, _signal: unknown, _onUpdate: unknown, ctx: any) {
        log("tool", "open", { tool: name, id });
        const answer = await open(ctx);
        log("tool", "answered", { tool: name, id, answer: answer ?? null });
        return text("The user's answer: " + String(answer ?? "none"));
      },
    });
  tool("wait_select", "Asks the user for a colour.", (ctx) => ctx.ui.select("Which colour do you prefer?", ["Red", "Green", "Blue"]));
  tool("wait_confirm", "Asks the user to confirm.", (ctx) => ctx.ui.confirm("Paint the wall?", "The probe's confirm."));
}
`

// piWaits is P4: select a ctx.ui.select answered, esc one cancelled, confirm a ctx.ui.confirm answered.
func piWaits(w *kindWaits) {
	steps := []string{"select", "esc", "confirm"}
	ext := filepath.Join(w.box, "wait-probe.ts")
	log, _ := json.Marshal(w.log)
	if err := os.WriteFile(ext, []byte(fmt.Sprintf(piWaitExtension, log)), 0o644); err != nil {
		report("FAIL", w.id("select"), err.Error(), kindWaitPlan)
		return
	}
	w.argv = append(dialogArgs("pi"), "-e", ext)
	if !w.ready(steps...) {
		return
	}
	for _, s := range []struct {
		name, tool string
		keys       []string
	}{
		{"select", "wait_select", []string{"down", port.KeyEnter}},
		{"esc", "wait_select", []string{port.KeyEsc}},
		{"confirm", "wait_confirm", []string{port.KeyEnter}},
	} {
		if len(waitWanted(s.name)) == 0 {
			continue
		}
		seen := w.run(waitStep{name: s.name, keys: s.keys,
			prompt: "Call your " + s.tool + " tool once, then reply with only the word FINISHED, whatever it answers.",
			up:     func(cur string) bool { return strings.Contains(cur, "↑↓ navigate") }})
		starts, ends := seen.named("ui_prompt_start"), seen.named("ui_prompt_end")
		var missing []string
		if seen.why == "" {
			missing = paired(starts, ends, "kind", "kind")
		}
		facts := []string{seen.eventFact(seen.events)}
		for _, e := range seen.events {
			facts = append(facts, e.Name+" "+string(e.Data))
		}
		w.verdict(s.name, facts, missing, seen)
	}
}
