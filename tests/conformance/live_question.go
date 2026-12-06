//go:build conformance

// The question probes (docs/research/question-hooks.md, its "Not verified" list; the findings in its addendum), live
// only and run only when named: `make conformance TIER=live KIND=question [AGENTS=claude,agy,opencode]`
// (QST-<kind>-<probe>). Every probe is a model turn, so the kind needs no TURN=1; the rows are facts, non-gating.
//
// Each kind runs on herdr in a throwaway session through dlgRun's harness (live_dialogs.go): fresh scratch dirs outside
// any obor project, obor's adapter, no obor agent's pane. The kind's ask-the-user tool is called, the payload its hook
// or plugin sees is saved, and the dialog is walked one key at a time, a screen saved after each key. The hook or plugin
// is the probe's own, in the kind's scratch box (<lab>/q-<kind>), never obor's, and it only records:
//
//   - claude: `--settings` with a PreToolUse hook on AskUserQuestion that saves the payload; one two-question call (a
//     single choice, then a multi-select with a typed answer): digits, typing, the tabs and the Review tab.
//   - agy (the cheap Hydrogen model, agyModel), accept-edits mode: a workspace `.agents/hooks.json` whose PreToolUse on
//     ask_question saves the payload and answers ask; a two-question call with is_multi_select, and a Write-in answer.
//   - opencode, --standalone (obor's start): OPENCODE_CONFIG naming a scratch plugin package that saves each
//     execute.before call; a two-question call with a multiple question and a typed answer.
//
// Captures (each payload a hook saw, each screen) go to QUESTION_CAPTURES (default tests/conformance/testdata/question),
// scrubbed of the user's identity (scrubCap): <kind>-<probe>-<what>.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/testkit"
)

var (
	// macTmpDashRE is macOS's per-user TMPDIR as a Claude project dir name spells it (slashes as dashes), in a
	// payload's transcript_path.
	macTmpDashRE = regexp.MustCompile(`-private-var-folders-[A-Za-z0-9_-]+?-T-`)
	// macTmpCutRE is the same dir with its head cut, as OpenCode's footer shows a long path (/…/var/folders/…/T/).
	macTmpCutRE = regexp.MustCompile(`var/folders/[^/\s]+/[^/\s]+/T/`)
)

// scrubCap is a capture as test data: scrub, then macOS's per-user TMPDIR in the forms scrub does not know.
func scrubCap(s string) string {
	return macTmpCutRE.ReplaceAllString(macTmpDashRE.ReplaceAllString(scrub(s), "-tmp-"), "tmp/")
}

// questionKinds are the kinds the probes run, in the order of the plan's list (AGENTS names some, comma-separated).
var questionKinds = []string{"claude", "agy", "opencode"}

// questionProbes runs each kind's probes in one throwaway herdr session.
func questionProbes() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	stopped := make(chan struct{})
	go interrupt(sig, stopped, os.Stderr, os.Exit)
	defer signal.Stop(sig)
	kinds := questionKinds
	if a := os.Getenv("AGENTS"); a != "" {
		kinds = strings.Split(a, ",")
	}
	pt, err := openTerm("herdr")
	if err != nil {
		report("SKIP", "QST", "herdr: no throwaway session: "+err.Error(), qstPlan)
		return
	}
	defer pt.end()
	caps := envOr("QUESTION_CAPTURES", filepath.Join("tests", "conformance", "testdata", "question"))
	for _, kind := range kinds {
		if _, err := exec.LookPath(kind); err != nil {
			report("SKIP", "QST-"+kind, kind+" is not installed", qstPlan)
			continue
		}
		v, _ := output(15*time.Second, kind, "--version")
		out.note(kind + " " + firstLine(v))
		q, err := newQrun(pt, kind, caps)
		if err != nil {
			report("FAIL", "QST-"+kind, err.Error(), qstPlan)
			continue
		}
		switch kind {
		case "claude":
			q.claude()
		case "agy":
			q.agy()
		case "opencode":
			q.opencode()
		default:
			report("SKIP", "QST-"+kind, kind+": no question probe for this kind", qstPlan)
		}
		q.quit()
	}
}

// qrun is one kind's probes: dlgRun's pane and starts, the captures dir, and the kind's scratch box (its hook or
// plugin, cap/ for the payloads it saves).
type qrun struct {
	*dlgRun
	caps string
	box  string
	seq  int // the prompt's number: each reply's mark is Q<seq>A…
}

func newQrun(pt *probeTerm, kind, caps string) (*qrun, error) {
	k, ok := testkit.Kinds().Lookup(kind)
	if !ok {
		return nil, errors.New(kind + ": no such kind")
	}
	box := filepath.Join(pt.root, "q-"+kind)
	if err := os.MkdirAll(filepath.Join(box, "cap"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(caps, 0o755); err != nil {
		return nil, err
	}
	home := filepath.Join(pt.root, "w")
	if err := os.MkdirAll(home, 0o755); err != nil {
		return nil, err
	}
	pane, err := pt.newPane(home)
	if err != nil {
		return nil, fmt.Errorf("%s: no pane: %v", kind, err)
	}
	return &qrun{dlgRun: &dlgRun{pt: pt, kind: kind, k: k, pane: pane}, caps: caps, box: box}, nil
}

// up starts the agent in a fresh dir and answers its trust dialog as obor's start does.
func (q *qrun) up() error {
	p, err := q.start()
	if err == nil && p.Ready() && !agents.TrustDialog(q.screen()) {
		return nil
	}
	if err != nil && !port.NotReady(err) {
		if _, ok := q.look(5*time.Second, onDialog); !ok {
			return fmt.Errorf("the start failed: %v; screen %s", err, tail(q.screen(), 6))
		}
	} else {
		q.look(20*time.Second, onDialog)
	}
	_ = q.pt.c.SendKeys(q.ctx(), q.pane, "1")
	if poll(30*time.Second, func() bool { return q.now().Ready() && !agents.TrustDialog(q.screen()) }) {
		return nil
	}
	keys := []string{port.KeyEnter}
	if q.kind == agents.Default {
		keys = []string{"down", port.KeyEnter}
	}
	_ = q.pt.c.SendKeys(q.ctx(), q.pane, keys...)
	if poll(30*time.Second, func() bool { return q.now().Ready() }) {
		return nil
	}
	return errors.New("no ready agent after the trust dialog: " + tail(q.screen(), 6))
}

// payloads are the names of the files the hook saved in cap/ so far, sorted.
func (q *qrun) payloads() []string {
	es, _ := os.ReadDir(filepath.Join(q.box, "cap"))
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// keep moves the hook's saved payloads to the captures as <kind>-<probe>-<file>, scrubbed, and empties cap/; the
// names it kept.
func (q *qrun) keep(probe string) []string {
	var kept []string
	for _, n := range q.payloads() {
		src := filepath.Join(q.box, "cap", n)
		b, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		name := fmt.Sprintf("%s-%s-%s", q.kind, probe, n)
		_ = os.WriteFile(filepath.Join(q.caps, name), []byte(scrubCap(string(b))), 0o644)
		_ = os.Remove(src)
		kept = append(kept, name)
	}
	return kept
}

// shot saves screen as <kind>-<probe>-<what>.txt in the captures; its name.
func (q *qrun) shot(probe, what, screen string) string {
	name := fmt.Sprintf("%s-%s-%s.txt", q.kind, probe, what)
	_ = os.WriteFile(filepath.Join(q.caps, name), []byte(scrubCap(screen)), 0o644)
	return name
}

// open types prompt and waits for a dialog line that was not on screen before; the dialog as seen, and whether one
// came up.
func (q *qrun) open(prompt string) (seen, bool, error) {
	before := q.screen()
	if err := q.prompt(prompt); err != nil {
		return seen{}, false, err
	}
	s, up := q.look(150*time.Second, func(cur string) bool { return newDialogLine(before, cur) != "" })
	if up && s.status != "blocked" && firstDialogLine(s.screen) == "" {
		up = false
	}
	return s, up, nil
}

// replied is the answer the turn's reply names (the text after Q<n>A) and the fact saying so, read off the screen for
// up to 30 s: the answer token, or "" when no reply named one. A hyphen after the mark (a model's Q1A-GREEN) is let
// through.
func (q *qrun) replied(n int) (string, string) {
	re := regexp.MustCompile(fmt.Sprintf(`Q%dA-?([A-Z]{3,}(?:-[A-Z+]+)?)`, n))
	var m [][]string
	if poll(30*time.Second, func() bool { m = re.FindAllStringSubmatch(q.screen(), -1); return m != nil }) {
		return m[len(m)-1][1], "the reply says " + m[len(m)-1][1]
	}
	return "", "no reply naming an answer (screen ends " + tail(q.screen(), 3) + ")"
}

// next is the next prompt's number.
func (q *qrun) next() int { q.seq++; return q.seq }

// oneQuestion is the prompt for one single-choice question with the options Red, Green, Blue through the kind's tool.
func oneQuestion(tool string, n int) string {
	return fmt.Sprintf("Use your %s tool to ask me exactly one question: \"Which colour do you prefer?\" with the header \"Colour\" and exactly the three options Red, Green and Blue (single choice). Do not answer it yourself. After my answer, reply with only the letters Q%dA followed by the colour I chose (or typed) in capital letters, with no space.", tool, n)
}

// twoQuestions is the prompt for one call of the kind's tool with a single-choice and a multi-select question; multi
// names the kind's multi-select field.
func twoQuestions(tool, multi string, n int) string {
	return fmt.Sprintf("Use your %s tool to ask me two questions in one single call: first \"Which colour do you prefer?\" (header \"Colour\", single choice, exactly the options Red, Green and Blue); second \"Which fruits do you like?\" (header \"Fruits\", a multiple-choice question that allows selecting more than one option, %s, exactly the options Apple, Banana and Cherry). Do not answer them yourself. After my answers, reply with only the letters Q%dA, then the colour in capitals, a hyphen, and every fruit I chose or typed in capitals joined by a plus sign, with no spaces.", tool, multi, n)
}

// step is one move in a key walk: keys sent, or text typed with no Enter.
type step struct {
	label string
	keys  []string
	text  string
}

// walk opens a dialog with prompt and sends steps one at a time, saving the screen when it opens and after each step
// as <kind>-<probe>-<i>-<label>.txt; it stops when the dialog closed (no dialog line on screen and the pane not
// blocked). The facts: the payloads the hook had saved when the dialog was up, then per step the dialog still up (its
// first dialog line) or closed, then the reply, then the payloads kept. Beside the facts it returns what it observed
// for the verdict: a refused prompt, whether a dialog came up, the payloads captured, each refused send, whether the
// steps closed the dialog (rather than the Escape fallback), and the answer the reply named.
func (q *qrun) walk(probe, prompt string, n int, steps []step) ([]string, walkSeen) {
	var seen walkSeen
	s, up, err := q.open(prompt)
	if err != nil {
		seen.Refused = err.Error()
		return []string{"the prompt was refused: " + err.Error()}, seen
	}
	if !up {
		q.turnEnd(60 * time.Second)
		seen.Payloads = q.keep(probe)
		return []string{"no dialog came up (" + tail(q.screen(), 4) + ", " + q.shot(probe, "0-none", q.screen()) + ")",
			"payloads: " + orNone(strings.Join(seen.Payloads, ", "))}, seen
	}
	seen.Dialog = true
	facts := []string{fmt.Sprintf("dialog up, %s, first line %q (%s); payloads saved by then: %s", s, firstDialogLine(s.screen),
		q.shot(probe, "0-open", s.screen), orNone(strings.Join(q.payloads(), ", ")))}
	refused := func(st step, what string, err error) {
		fact := fmt.Sprintf("%s: %s refused: %v", st.label, what, err)
		seen.SendErrs = append(seen.SendErrs, fact)
		facts = append(facts, fact)
	}
	for i, st := range steps {
		if st.keys != nil {
			for _, k := range st.keys {
				if err := q.pt.c.SendKeys(q.ctx(), q.pane, k); err != nil {
					refused(st, "SendKeys "+k, err)
				}
				time.Sleep(300 * time.Millisecond)
			}
		} else if err := q.pt.c.Write(q.ctx(), q.pane, st.text, false); err != nil {
			refused(st, "Write", err)
			break
		}
		time.Sleep(2 * time.Second)
		cur := q.screen()
		name := q.shot(probe, fmt.Sprintf("%d-%s", i+1, st.label), cur)
		if !onDialog(cur) && q.now().Status != "blocked" {
			facts = append(facts, fmt.Sprintf("%s: the dialog closed (status %s, %s)", st.label, orNone(q.now().Status), name))
			seen.Closed = true
			break
		}
		facts = append(facts, fmt.Sprintf("%s: still up, first line %q (%s)", st.label, firstDialogLine(cur), name))
	}
	if !seen.Closed {
		if err := q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc); err != nil {
			refused(step{label: "Escape"}, "SendKeys", err)
		}
		facts = append(facts, "dismissed with Escape after the last step")
	}
	q.turnEnd(120 * time.Second)
	answer, said := q.replied(n)
	seen.Answer = answer
	seen.Payloads = q.keep(probe)
	return append(facts, said, "payloads: "+orNone(strings.Join(seen.Payloads, ", "))), seen
}

// reportWalk reports one question probe's walk: the check line is its facts, then the verdict's clause when there is one.
func reportWalk(id, prefix string, facts []string, o walkSeen, want string) {
	status, why := walkVerdict(o, want)
	if why != "" {
		facts = append(facts, why)
	}
	report(status, id, prefix+strings.Join(facts, "; "), qstPlan)
}

// recordHook is the probe's hook for Claude and agy (box/hook.sh): it saves the payload on stdin as
// cap/PreToolUse-<n>.json and prints $1 (agy: its neutral answer, ask; Claude: nothing, no opinion).
const recordHook = `#!/bin/sh
d=$(dirname "$0")
n=$(ls "$d/cap" | wc -l | tr -d ' ')
cat > "$d/cap/PreToolUse-$n.json"
[ -n "$1" ] && printf '%s\n' "$1"
exit 0
`

// writeHook writes recordHook to box/hook.sh; its command line with answer as its argument.
func (q *qrun) writeHook(answer string) (string, error) {
	hook := filepath.Join(q.box, "hook.sh")
	if err := os.WriteFile(hook, []byte(recordHook), 0o755); err != nil {
		return "", err
	}
	cmd := "sh " + shq(hook)
	if answer != "" {
		cmd += " " + shq(answer)
	}
	return cmd, nil
}

// ---- Claude ----

// claude is QST-claude-keys: a PreToolUse hook from --settings saves the AskUserQuestion payload; the two-question
// dialog walked: the single choice's digit, the multi-select's digits, a typed fruit (it lands in the "Type something"
// row, which then holds the arrows), down to the Submit row and Enter, then Enter on the Review tab.
func (q *qrun) claude() {
	cmd, err := q.writeHook("")
	if err != nil {
		report("FAIL", "QST-claude", err.Error(), qstPlan)
		return
	}
	settings, _ := json.MarshalIndent(map[string]any{"hooks": map[string]any{"PreToolUse": []any{map[string]any{
		"matcher": "AskUserQuestion", "hooks": []any{map[string]any{"type": "command", "command": cmd, "timeout": 30}}}}}}, "", "  ")
	sf := filepath.Join(q.box, "settings.json")
	if err := os.WriteFile(sf, settings, 0o644); err != nil {
		report("FAIL", "QST-claude", err.Error(), qstPlan)
		return
	}
	q.args = append(dialogArgs("claude"), "--settings", sf)
	if err := q.up(); err != nil {
		report("FAIL", "QST-claude", err.Error(), qstPlan)
		return
	}
	n := q.next()
	facts, seen := q.walk("keys", twoQuestions("AskUserQuestion", "multiSelect: true", n), n, []step{
		{label: "2", keys: []string{"2"}},
		{label: "1", keys: []string{"1"}},
		{label: "3", keys: []string{"3"}},
		{label: "text", text: "Kiwi"},
		{label: "down", keys: []string{"down"}},
		{label: "enter", keys: []string{port.KeyEnter}},
		{label: "enter2", keys: []string{port.KeyEnter}},
	})
	reportWalk("QST-claude-keys", "claude: ", facts, seen, "")
}

// ---- agy ----

// agy is QST-agy-multi and QST-agy-writein, accept-edits mode: a workspace hooks file whose PreToolUse on ask_question
// saves the payload and answers ask (agy's own check decides, so the dialog shows).
func (q *qrun) agy() {
	m, why := agyModel(os.Getenv, agyModels)
	if m == "" {
		report("SKIP", "QST-agy", why, qstPlan)
		return
	}
	cmd, err := q.writeHook(`{"decision":"ask"}`)
	if err != nil {
		report("FAIL", "QST-agy", err.Error(), qstPlan)
		return
	}
	hooks, _ := json.MarshalIndent(map[string]any{"probe": map[string]any{"PreToolUse": []any{map[string]any{
		"matcher": "ask_question", "hooks": []any{map[string]any{"type": "command", "command": cmd, "timeout": 30}}}}}}, "", "  ")
	q.setup = func(dir string) error {
		if err := os.MkdirAll(filepath.Join(dir, ".agents"), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, ".agents", "hooks.json"), hooks, 0o644)
	}
	q.args = []string{"--model", m, "--mode", "accept-edits"}
	if err := q.up(); err != nil {
		report("FAIL", "QST-agy", err.Error(), qstPlan)
		return
	}
	who := "agy (" + m + ", accept-edits): "
	n := q.next()
	facts, seen := q.walk("multi", twoQuestions("ask_question", "is_multi_select: true", n), n, []step{
		{label: "2", keys: []string{"2"}},
		{label: "1", keys: []string{"1"}},
		{label: "3", keys: []string{"3"}},
		{label: "enter", keys: []string{port.KeyEnter}},
	})
	reportWalk("QST-agy-multi", who, facts, seen, "")
	n = q.next()
	facts, seen = q.walk("writein", oneQuestion("ask_question", n), n, []step{
		{label: "4", keys: []string{"4"}},
		{label: "text", text: "Purple"},
		{label: "enter", keys: []string{port.KeyEnter}},
	})
	reportWalk("QST-agy-writein", who, facts, seen, "")
}

// ---- OpenCode ----

// ocProbePlugin is the probe's OpenCode plugin (box/plugin/index.js; %q: the box): it saves every execute.before call
// as a line of cap/execute-before.jsonl and changes nothing.
const ocProbePlugin = `import fs from "node:fs";
const box = %q;

async function setup(ctx) {
  await ctx.tool.hook("execute.before", async (call) => {
    fs.appendFileSync(box + "/cap/execute-before.jsonl",
      JSON.stringify({ tool: call.tool, id: call.id, sessionID: call.sessionID, input: call.input }) + "\n");
  });
}

export default { id: "obor.question-probe", setup };
`

// opencode is QST-opencode-keys, --standalone (obor's start): the scratch plugin saves the question's execute.before
// call; the two-question form walked: the single choice's digit, the multiple's digits, the typed-answer row's digit
// and a typed fruit, then tab to the Submit page and Enter.
func (q *qrun) opencode() {
	pdir := filepath.Join(q.box, "plugin")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		report("FAIL", "QST-opencode", err.Error(), qstPlan)
		return
	}
	pkg := `{"name": "obor-question-probe", "version": "0.0.0", "private": true, "type": "module", "main": "index.js", "exports": {".": "./index.js"}}` + "\n"
	cfg, _ := json.Marshal(map[string]any{"plugins": []any{"file://" + pdir}})
	cf := filepath.Join(q.box, "opencode-config.json")
	for path, body := range map[string]string{filepath.Join(pdir, "package.json"): pkg,
		filepath.Join(pdir, "index.js"): fmt.Sprintf(ocProbePlugin, q.box), cf: string(cfg)} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			report("FAIL", "QST-opencode", err.Error(), qstPlan)
			return
		}
	}
	q.args = []string{"--standalone"}
	q.env = map[string]string{"OPENCODE_CONFIG": cf}
	if err := q.up(); err != nil {
		report("FAIL", "QST-opencode", err.Error(), qstPlan)
		return
	}
	n := q.next()
	facts, seen := q.walk("keys", twoQuestions("question", "multiple: true", n), n, []step{
		{label: "2", keys: []string{"2"}},
		{label: "1", keys: []string{"1"}},
		{label: "3", keys: []string{"3"}},
		{label: "4", keys: []string{"4"}},
		{label: "text", text: "Kiwi"},
		{label: "enter", keys: []string{port.KeyEnter}},
		{label: "tab", keys: []string{"tab"}},
		{label: "enter2", keys: []string{port.KeyEnter}},
	})
	reportWalk("QST-opencode-keys", "opencode (--standalone): ", facts, seen, "")
}
