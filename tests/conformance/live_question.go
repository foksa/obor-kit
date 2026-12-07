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
	"slices"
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
	termName := envOr("QUESTION_TERM", "herdr")
	pt, err := openTerm(termName)
	if err != nil {
		report("SKIP", "QST", termName+": no throwaway session: "+err.Error(), qstPlan)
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
			if q.rowsNamed() {
				q.claude()
			}
			q.claudeHooks()
		case "agy":
			q.agy()
		case "opencode":
			if q.rowsNamed() {
				q.opencode()
			}
			q.opencodeHooks()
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

// keep moves the hook's saved files to the captures as <kind>-<probe>-<file>, scrubbed, and empties cap/; the names it
// kept, and those of them that hold a valid question call (isQuestionPayload).
func (q *qrun) keep(probe string) (kept, valid []string) {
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
		if isQuestionPayload(q.kind, b) {
			valid = append(valid, name)
		}
	}
	return kept, valid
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

// replyRE is the reply's mark Q<n>A and the answer token after it (its parts joined by hyphens).
func replyRE(n int) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`Q%dA[- ]?([A-Z0-9]{3,}(?:-[A-Z0-9+]+)*)`, n))
}

// replied is the answer the turn's reply names (the text after Q<n>A) and the fact saying so, read off the whole visible
// screen (a tall pane, hc's, holds it above the last 30 lines) for up to 30 s: the answer token, or "" when no reply
// named one. A hyphen or a space after the mark (a model's Q1A-GREEN, OpenCode's Q2A PURPLE) is let through.
func (q *qrun) replied(n int) (string, string) {
	re := replyRE(n)
	var m [][]string
	if poll(30*time.Second, func() bool {
		s, _ := q.pt.c.Screen(q.ctx(), q.pane, 200)
		m = re.FindAllStringSubmatch(s, -1)
		return m != nil
	}) {
		return m[len(m)-1][1], "the reply says " + m[len(m)-1][1]
	}
	return "", "no reply naming an answer (screen ends " + tail(q.screen(), 3) + ")"
}

// transcriptReply is the answer the turn's reply names in the agent's transcript, for a terminal whose screen read
// keeps no scrollback (hc: Claude's reply is out of view once the dialog closes): the transcript_path of a payload the
// hook saved (Claude's), the last Q<n>A token in it.
func (q *qrun) transcriptReply(n int) (string, bool) {
	re := replyRE(n)
	for _, name := range q.payloads() {
		b, err := os.ReadFile(filepath.Join(q.box, "cap", name))
		if err != nil {
			continue
		}
		var p struct {
			Transcript string `json:"transcript_path"`
		}
		if json.Unmarshal(b, &p) != nil || p.Transcript == "" {
			continue
		}
		t, err := os.ReadFile(p.Transcript)
		if err != nil {
			continue
		}
		if m := re.FindAllStringSubmatch(string(t), -1); m != nil {
			return m[len(m)-1][1], true
		}
	}
	return "", false
}

// next is the next prompt's number.
func (q *qrun) next() int { q.seq++; return q.seq }

// walk opens a dialog with prompt and sends steps one at a time, saving the screen when it opens and after each step
// as <kind>-<probe>-<i>-<label>.txt; it stops when the dialog closed (no dialog line on screen and the pane not
// blocked). The facts: the payloads the hook had saved when the dialog was up, then per step the dialog still up (its
// first dialog line) or closed, then the reply, then the payloads kept. Beside the facts it returns what it observed
// for the verdict: a refused prompt, whether a dialog came up, the valid question payloads captured, each refused send,
// the planned steps and the one that closed the dialog (none: the Escape fallback did), and the answer the reply named.
// asked are the questions the prompt asks, as the rule places a read by them (sendSteps' check of a step's action); with
// them the first step waits until the kind's reader reads a question (agy's `esc to cancel` bar shows before its dialog
// draws, and a key sent then is lost).
func (q *qrun) walk(probe, prompt string, n int, steps []step, asked []agents.AskedQuestion) ([]string, walkSeen) {
	var seen walkSeen
	for _, st := range steps {
		seen.Steps = append(seen.Steps, st.label)
	}
	s, up, err := q.open(prompt)
	if err != nil {
		seen.Refused = err.Error()
		return []string{"the prompt was refused: " + err.Error()}, seen
	}
	if !up {
		q.turnEnd(60 * time.Second)
		kept, valid := q.keep(probe)
		seen.Payloads = valid
		return []string{"no dialog came up (" + tail(q.screen(), 4) + ", " + q.shot(probe, "0-none", q.screen()) + ")",
			"payloads: " + orNone(strings.Join(kept, ", "))}, seen
	}
	seen.Dialog = true
	facts := []string{fmt.Sprintf("dialog up, %s, first line %q (%s); payloads saved by then: %s", s, firstDialogLine(s.screen),
		q.shot(probe, "0-open", s.screen), orNone(strings.Join(q.payloads(), ", ")))}
	if asked != nil && !poll(30*time.Second, func() bool {
		text, err := q.pt.c.Screen(q.ctx(), q.pane, port.AnswerScreen)
		_, ok := agents.QuestionOnScreen(q.k, text)
		return err == nil && ok
	}) {
		facts = append(facts, "the reader read no question in 30 s ("+q.shot(probe, "0-noread", q.screen())+")")
	}
	facts = append(facts, q.sendSteps(probe, steps, asked, &seen)...)
	q.turnEnd(120 * time.Second)
	answer, said := q.replied(n)
	seen.Answer = answer
	kept, valid := q.keep(probe)
	seen.Payloads = valid
	return append(facts, said, "payloads: "+orNone(strings.Join(kept, ", "))), seen
}

// sendSteps sends steps into the open dialog one at a time, saving the screen after each as
// <kind>-<probe>-<i>-<label>.txt, and stops when the dialog closed (no dialog line on screen and the pane not blocked);
// when no step closed it, Escape. Its facts per step; seen gets each refused send, each step whose action the rule did
// not offer on the read before it or named another key for (ruleSays, asked placing the read), and the step that closed
// the dialog.
func (q *qrun) sendSteps(probe string, steps []step, asked []agents.AskedQuestion, seen *walkSeen) []string {
	var facts []string
	refused := func(st step, what string, err error) {
		fact := fmt.Sprintf("%s: %s refused: %v", st.label, what, err)
		seen.SendErrs = append(seen.SendErrs, fact)
		facts = append(facts, fact)
	}
	for i, st := range steps {
		if why := q.ruleSays(st, asked); why != "" {
			seen.RuleErrs = append(seen.RuleErrs, why)
			facts = append(facts, why)
		}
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
			seen.ClosedAt = i + 1
			break
		}
		facts = append(facts, fmt.Sprintf("%s: still up, first line %q (%s)", st.label, firstDialogLine(cur), name))
	}
	if seen.ClosedAt == 0 {
		if err := q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc); err != nil {
			refused(step{label: "Escape"}, "SendKeys", err)
		}
		facts = append(facts, "dismissed with Escape after the last step")
	}
	return facts
}

// ruleSays is "" when st is no action (act "") or the rule takes it on the screen as it is now: the kind reads a question
// there, the keys face offers st's action on that read (agents.QuestionRead, asked placing it) and names st's first key for
// it (agents.ActionKey); else the clause that names what the rule said instead.
func (q *qrun) ruleSays(st step, asked []agents.AskedQuestion) string {
	if st.act == "" {
		return ""
	}
	text, err := q.pt.c.Screen(q.ctx(), q.pane, port.AnswerScreen)
	seen, ok := agents.QuestionOnScreen(q.k, text)
	if err != nil || !ok {
		return fmt.Sprintf("%s: the reader reads no question before it (%v)", st.label, err)
	}
	f := q.k.Caps().Dialog.Question
	if offered := agents.QuestionRead(f, seen, asked, true).Actions; !slices.Contains(offered, st.act) {
		return fmt.Sprintf("%s: the rule offers %v, not %s", st.label, offered, st.act)
	}
	key, ok := agents.ActionKey(f, seen, asked, agents.QuestionAct{Name: st.act, Digit: st.digit})
	if !ok || key.Key != st.keys[0] {
		return fmt.Sprintf("%s: the rule names %v for %s, the step sends %s", st.label, key, st.act, st.keys[0])
	}
	return ""
}

// runRows walks each row of the table for q's kind through walk and reports its verdict against the row's expected
// answer: the check line is the walk's facts, then the verdict's clause when there is one.
func (q *qrun) runRows(prefix string) {
	prefix = q.pt.name + ", " + prefix
	for _, r := range walkRows {
		if r.kind != q.kind || !rowNamed(r.id) {
			continue
		}
		n := q.next()
		facts, seen := q.walk(q.capName(r.probe), r.prompt(n), n, r.steps, actAsked[r.probe])
		status, why := walkVerdict(seen, r.want)
		if why != "" {
			facts = append(facts, why)
		}
		report(status, r.id, prefix+strings.Join(facts, "; "), qstPlan)
	}
	for _, r := range ruleRows {
		if r.kind != q.kind || !rowNamed(r.id) {
			continue
		}
		f := q.k.Caps().Dialog.Question
		if r.bare && f.MultiTextBare && q.pt.name == "hc" {
			report("SKIP", r.id, prefix+"hc types text only with Enter: a multi-select's own text goes in bare", qstPlan)
			continue
		}
		n := q.next()
		r.probe = q.capName(r.probe)
		facts, seen := q.ruleWalk(r, n)
		status, why := walkVerdict(seen, r.want)
		if why != "" {
			facts = append(facts, why)
		}
		report(status, r.id, prefix+strings.Join(facts, "; "), qstPlan)
	}
	for _, r := range actRows {
		if r.kind != q.kind || !rowNamed(r.id) {
			continue
		}
		n := q.next()
		r.probe = q.capName(r.probe)
		facts, seen := q.actWalk(r, n)
		status, why := walkVerdict(seen, r.want)
		if why != "" {
			facts = append(facts, why)
		}
		report(status, r.id, prefix+strings.Join(facts, "; "), qstPlan)
	}
}

// capName is a probe's name in its captures: the probe on herdr (the first captures' terminal), probe-<terminal> on
// another, so one row run on each terminal keeps each one's screens.
func (q *qrun) capName(probe string) string {
	if q.pt.name == "herdr" {
		return probe
	}
	return probe + "-" + q.pt.name
}

// rowsNamed: QUESTION_ROWS names a key walk, a rule walk or an action walk of q's kind (their agent starts with the
// recording hook).
func (q *qrun) rowsNamed() bool {
	for _, r := range walkRows {
		if r.kind == q.kind && rowNamed(r.id) {
			return true
		}
	}
	for _, r := range ruleRows {
		if r.kind == q.kind && rowNamed(r.id) {
			return true
		}
	}
	for _, r := range actRows {
		if r.kind == q.kind && rowNamed(r.id) {
			return true
		}
	}
	return false
}

// rowNamed: QUESTION_ROWS (comma-separated check ids) names id, or is unset (every row).
func rowNamed(id string) bool {
	names := os.Getenv("QUESTION_ROWS")
	return names == "" || slices.Contains(strings.Split(names, ","), id)
}

// actAsked are the questions each action row's prompt asks (walkRows with an act), by probe.
var actAsked = map[string][]agents.AskedQuestion{"upfree": colourFruits[:1], "rightleft": colourFruits, "tableft": colourFruits,
	"left": colourFruits}

// ruleRow is one walk by the answer rule (agents.NextKey) rather than fixed steps: the check id, the kind and probe
// (captures <kind>-<probe>-…), the prompt for reply number n, the questions it asks and the answers to give, whether a
// multi-select's own text is among them (bare: Claude types it without Enter, which hc cannot), and the answer the reply
// must name.
type ruleRow struct {
	id, kind, probe string
	prompt          func(n int) string
	asked           []agents.AskedQuestion
	answers         []agents.QuestionAnswer
	bare            bool
	want            string
}

// colourFruits are twoQuestions' questions as the agree rule compares them.
var colourFruits = []agents.AskedQuestion{
	{Question: "Which colour do you prefer?", Labels: []string{"Red", "Green", "Blue"}},
	{Question: "Which fruits do you like?", Labels: []string{"Apple", "Banana", "Cherry"}, Multi: true},
}

// ruleRows are the walks by the rule, per kind: two questions, an own text in the multi-select where the kind takes one
// there and in the single choice (the one an Enter-only terminal can send for Claude), and agy's multi-select asked first
// (left by Right).
var ruleRows = []ruleRow{
	{id: "QST-claude-rule", kind: "claude", probe: "rule", asked: colourFruits, bare: true,
		prompt:  func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		answers: []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}, Text: "Kiwi"}},
		want:    "GREEN-APPLE+CHERRY+KIWI"},
	{id: "QST-claude-ruletext", kind: "claude", probe: "ruletext", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		answers: []agents.QuestionAnswer{{Text: "Purple"}, {Options: []int{0, 2}}},
		want:    "PURPLE-APPLE+CHERRY"},
	{id: "QST-opencode-rule", kind: "opencode", probe: "rule", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("question", "multiple: true", n) },
		answers: []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}, Text: "Kiwi"}},
		want:    "GREEN-APPLE+CHERRY+KIWI"},
	{id: "QST-opencode-ruletext", kind: "opencode", probe: "ruletext", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("question", "multiple: true", n) },
		answers: []agents.QuestionAnswer{{Text: "Purple"}, {Options: []int{0, 2}}},
		want:    "PURPLE-APPLE+CHERRY"},
	{id: "QST-agy-rule", kind: "agy", probe: "rule", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) },
		answers: []agents.QuestionAnswer{{Text: "Purple"}, {Options: []int{0, 2}}},
		want:    "PURPLE-APPLE+CHERRY"},
	// an own text whose first character is a digit, per kind: it lands whole (a digit typed alone chooses)
	{id: "QST-claude-ruledigit", kind: "claude", probe: "ruledigit", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		answers: []agents.QuestionAnswer{{Text: "2Tone"}, {Options: []int{0, 2}}},
		want:    "2TONE-APPLE+CHERRY"},
	{id: "QST-opencode-ruledigit", kind: "opencode", probe: "ruledigit", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("question", "multiple: true", n) },
		answers: []agents.QuestionAnswer{{Text: "2Tone"}, {Options: []int{0, 2}}},
		want:    "2TONE-APPLE+CHERRY"},
	{id: "QST-agy-ruledigit", kind: "agy", probe: "ruledigit", asked: colourFruits,
		prompt:  func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) },
		answers: []agents.QuestionAnswer{{Text: "2Tone"}, {Options: []int{0, 2}}},
		want:    "2TONE-APPLE+CHERRY"},
	{id: "QST-agy-rulefirst", kind: "agy", probe: "rulefirst", asked: []agents.AskedQuestion{colourFruits[1], colourFruits[0]},
		prompt:  func(n int) string { return fruitsFirst("ask_question", "is_multi_select: true", n) },
		answers: []agents.QuestionAnswer{{Options: []int{0, 2}}, {Options: []int{1}}},
		want:    "GREEN-APPLE+CHERRY"},
}

// ruleWalk opens r's dialog with its prompt and answers it by the rule as serve's walk does: the screen must show the
// first question untouched (agents.QuestionAgrees); then per action, the rule on the last read (agents.NextKey), the
// action sent, and reads every 150 ms until it took (agents.KeyTook; up to 5 s, serve's bound is 2 s: each fact names
// the time it took) or the dialog closed. Never the same action twice on one read. Screens are saved as
// <kind>-<probe>-<n>-<action>.txt, and the screen at the end as <kind>-<probe>-end.txt when no reply names an
// answer. The facts and the walkSeen as walk's (Steps: the actions sent).
func (q *qrun) ruleWalk(r ruleRow, n int) ([]string, walkSeen) {
	var seen walkSeen
	s, up, err := q.open(r.prompt(n))
	if err != nil {
		seen.Refused = err.Error()
		return []string{"the prompt was refused: " + err.Error()}, seen
	}
	if !up {
		q.turnEnd(60 * time.Second)
		kept, valid := q.keep(r.probe)
		seen.Payloads = valid
		return []string{"no dialog came up (" + tail(q.screen(), 4) + ")", "payloads: " + orNone(strings.Join(kept, ", "))}, seen
	}
	seen.Dialog = true
	facts := []string{fmt.Sprintf("dialog up, %s (%s)", s, q.shot(r.probe, "0-open", s.screen))}
	f := q.k.Caps().Dialog.Question
	read := func() (agents.ScreenQuestion, bool) {
		text, err := q.pt.c.Screen(q.ctx(), q.pane, port.AnswerScreen)
		if err != nil {
			return agents.ScreenQuestion{}, false
		}
		return agents.QuestionOnScreen(q.k, text)
	}
	var cur agents.ScreenQuestion
	agree := poll(5*time.Second, func() bool {
		var ok bool
		cur, ok = read()
		return ok && agents.QuestionAgrees(cur, r.asked)
	})
	if !agree {
		facts = append(facts, fmt.Sprintf("the screen does not show the first question untouched (read %+v)", cur))
	}
	for i, k := 0, 0; agree && k < 40; k++ {
		act, ok := agents.NextKey(f, cur, r.asked, r.answers, i)
		if q.pt.name == "hc" && act.Text != "" {
			act.Enter = true // hc types text only with Enter, as serve's walk sends it there
		}
		if !ok {
			facts = append(facts, fmt.Sprintf("no action at question %d on the read %+v", i, cur))
			break
		}
		label := fmt.Sprintf("%d-%s", k+1, strings.NewReplacer("(", "", ")", "", "+", "-").Replace(act.String()))
		if act.Key != "" {
			err = q.pt.c.SendKeys(q.ctx(), q.pane, act.Key)
		} else {
			err = q.pt.c.Write(q.ctx(), q.pane, act.Text, act.Enter)
		}
		if err != nil {
			fact := fmt.Sprintf("%s: refused: %v", label, err)
			seen.SendErrs = append(seen.SendErrs, fact)
			facts = append(facts, fact)
			break
		}
		seen.Steps = append(seen.Steps, act.String())
		start := time.Now()
		took, closed := false, false
		for time.Since(start) < 5*time.Second && !took && !closed {
			time.Sleep(150 * time.Millisecond)
			next, ok := read()
			switch {
			case ok && agents.KeyTook(cur, next, r.asked, i, act):
				if j := agents.QuestionShown(next, r.asked); j > i {
					i = j
				}
				cur, took = next, true
			case !ok && q.now().Status != "blocked":
				closed = true
			}
		}
		ms := time.Since(start).Milliseconds()
		name := q.shot(r.probe, label, q.screen())
		switch {
		case closed:
			facts = append(facts, fmt.Sprintf("%s: the dialog closed in %d ms (%s)", label, ms, name))
			seen.ClosedAt = len(seen.Steps)
		case took:
			facts = append(facts, fmt.Sprintf("%s: took in %d ms, at question %d (%s)", label, ms, i, name))
		default:
			facts = append(facts, fmt.Sprintf("%s: no progress in 5 s (%s)", label, name))
		}
		if !took {
			break
		}
	}
	if seen.ClosedAt == 0 {
		if err := q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc); err != nil {
			facts = append(facts, "Escape refused: "+err.Error())
		}
		facts = append(facts, "dismissed with Escape")
	}
	q.turnEnd(120 * time.Second)
	answer, said := q.replied(n)
	if answer == "" {
		said += " (" + q.shot(r.probe, "end", q.screen()) + ")"
		if a, ok := q.transcriptReply(n); ok {
			answer, said = a, said+"; the transcript's reply says "+a
		}
	}
	seen.Answer = answer
	kept, valid := q.keep(r.probe)
	seen.Payloads = valid
	return append(facts, said, "payloads: "+orNone(strings.Join(kept, ", "))), seen
}

// actRow is one walk by the keys face's actions as serve's engine runs them (agents.ActionKey, ActionTook, ActionEnd):
// the check id, the kind and probe (captures <kind>-<probe>-…), the prompt for reply number n, the questions it asks
// (the record serve holds, placing each read), the actions in order, the one serve refuses unanswered (1-based; 0:
// none: a closing action, agents.ActionCloses, while another step reads no answer, nothing sent) and the answer the
// reply must name.
type actRow struct {
	id, kind, probe string
	prompt          func(n int) string
	asked           []agents.AskedQuestion
	acts            []agents.QuestionAct
	refused         int
	want            string
}

// actSeq is every kind's action walk of twoQuestions: next past the colour unanswered, two fruits chosen, back to the
// colour, Purple typed as its own answer (which moves on to the fruits), then submit from the last question.
var actSeq = []agents.QuestionAct{{Name: agents.ActionNext}, {Name: agents.ActionChoose, Digit: 1},
	{Name: agents.ActionChoose, Digit: 3}, {Name: agents.ActionBack}, {Name: agents.ActionText, Text: "Purple"},
	{Name: agents.ActionSubmit}}

// actTyped names a step of an action walk that is no action: its Text typed bare into the dialog, as the owner types in
// the terminal (the rule is not asked).
const actTyped = "typed"

// actRows are the action walks, one per kind, then Claude's with an own text typed in the terminal's row (the keys
// face's open question 2, docs/research/answer-rebuild-advice.md revision 2026-12-07 b):
//   - uptext: Ki typed in the colour's row, next (Up, then Right: the step moves, Ki stays, the colour's tab reads
//     `☐`), Apple, back (Ki still in the colour's row), Green, back to the answered colour (the cursor's row on
//     return), next, Cherry, submit. A Right that does nothing stops the walk; one that edits the text makes Apple Red;
//   - upback: Green, Apple, Kiwi typed in the fruits' row (its tab's mark before it is left), back (Up, then Left), next
//     to the fruits (the row holds Kiwi, the cursor off it: choose presses its digit), Cherry, submit;
//   - addtext: Pur typed in the colour's row, then text ple (typed after it, with Enter: the colour is Purple and the
//     dialog on the fruits), Apple, Ki typed in the fruits' row, then text wi (typed after it, then Down to `Submit` and
//     Enter: the review), submit.
var actRows = []actRow{
	{id: "QST-claude-act", kind: "claude", probe: "act", asked: colourFruits, acts: actSeq, want: "PURPLE-APPLE+CHERRY",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) }},
	{id: "QST-claude-uptext", kind: "claude", probe: "uptext", asked: colourFruits, want: "GREEN-APPLE+CHERRY",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		acts: []agents.QuestionAct{{Name: actTyped, Text: "Ki"}, {Name: agents.ActionNext},
			{Name: agents.ActionChoose, Digit: 1}, {Name: agents.ActionBack}, {Name: agents.ActionChoose, Digit: 2},
			{Name: agents.ActionBack}, {Name: agents.ActionNext}, {Name: agents.ActionChoose, Digit: 3},
			{Name: agents.ActionSubmit}}},
	{id: "QST-claude-upback", kind: "claude", probe: "upback", asked: colourFruits, want: "GREEN-APPLE+CHERRY+KIWI",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		acts: []agents.QuestionAct{{Name: agents.ActionChoose, Digit: 2}, {Name: agents.ActionChoose, Digit: 1},
			{Name: actTyped, Text: "Kiwi"}, {Name: agents.ActionBack}, {Name: agents.ActionNext},
			{Name: agents.ActionChoose, Digit: 3}, {Name: agents.ActionSubmit}}},
	{id: "QST-claude-addtext", kind: "claude", probe: "addtext", asked: colourFruits, want: "PURPLE-APPLE+KIWI",
		prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
		acts: []agents.QuestionAct{{Name: actTyped, Text: "Pur"}, {Name: agents.ActionText, Text: "ple"},
			{Name: agents.ActionChoose, Digit: 1}, {Name: actTyped, Text: "Ki"}, {Name: agents.ActionText, Text: "wi"},
			{Name: agents.ActionSubmit}}},
	{id: "QST-opencode-act", kind: "opencode", probe: "act", asked: colourFruits, acts: actSeq, want: "PURPLE-APPLE+CHERRY",
		prompt: func(n int) string { return twoQuestions("question", "multiple: true", n) }},
	{id: "QST-agy-act", kind: "agy", probe: "act", asked: colourFruits, acts: actSeq, want: "PURPLE-APPLE+CHERRY",
		prompt: func(n int) string { return twoQuestions("ask_question", "is_multi_select: true", n) }},
	{id: "QST-claude-actgo", kind: "claude", probe: "actgo", asked: colourFruits, acts: actGoSeq(true), refused: 3,
		want: "PURPLE-APPLE+KIWI", prompt: func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) }},
	{id: "QST-opencode-actgo", kind: "opencode", probe: "actgo", asked: colourFruits, acts: actGoSeq(true), refused: 3,
		want: "PURPLE-APPLE+KIWI", prompt: func(n int) string { return twoQuestions("question", "multiple: true", n) }},
	{id: "QST-agy-actgo", kind: "agy", probe: "actgo", asked: colourFruits, acts: actGoSeq(false), refused: 3,
		want: "PURPLE-APPLE+KIWI", prompt: func(n int) string {
			return twoQuestions("ask_question", "is_multi_select: true", n)
		}},
}

// actGoSeq is every kind's walk of twoQuestions with an own answer on the multi-select, a go and an unanswered refusal:
// next past the colour unanswered, Apple, submit (refused unanswered: the colour reads no answer, Claude's by its tab,
// OpenCode's and agy's by serve's record; nothing sent), go back to the colour, Purple as its own answer (it moves on),
// Kiwi as the fruits' own answer, then submit where a step follows it (submit false: agy, whose last question has no
// last step, so that own answer's Enter submits the dialog).
func actGoSeq(submit bool) []agents.QuestionAct {
	seq := []agents.QuestionAct{{Name: agents.ActionNext}, {Name: agents.ActionChoose, Digit: 1},
		{Name: agents.ActionSubmit}, {Name: agents.ActionGo, Step: 1}, {Name: agents.ActionText, Text: "Purple"},
		{Name: agents.ActionText, Text: "Kiwi"}}
	if submit {
		seq = append(seq, agents.QuestionAct{Name: agents.ActionSubmit})
	}
	return seq
}

// actLabel is an action as a step's label: its name, with its digit (choose), its step (go) or its text (a step typed
// raw).
func actLabel(a agents.QuestionAct) string {
	switch a.Name {
	case agents.ActionChoose:
		return fmt.Sprintf("%s%d", a.Name, a.Digit)
	case actTyped:
		return a.Name + a.Text
	case agents.ActionGo:
		return fmt.Sprintf("%s%d", a.Name, a.Step)
	}
	return a.Name
}

// actWalk opens r's dialog with its prompt and walks r's actions as serve's engine does, each from the read as it is:
// the read must offer the action (agents.QuestionRead, else a rule fact and the walk stops); a closing action
// (agents.ActionCloses) while a step it does not answer reads no answer (DialogRead.Unanswered: the shown step's rows,
// the tab marks, else serve's answer record, agents.AnswerRecord, kept after each action that ended where the tab row
// marks none) sends nothing: a fact
// when it is r's refused action, a rule fact (the walk stops) otherwise, and r's refused action that is not refused is
// one too; per key, the rule on the last read (agents.ActionKey; a text with Enter on hc, which types text only with
// it), sent, then reads every 150 ms until it took (agents.ActionTook; up to 5 s, serve's bound is 2 s) or the dialog
// closed; the action ends at its own end (agents.ActionEnd; submit halting at a question is a rule fact) or with the
// dialog. Screens are saved as <kind>-<probe>-<n>-<action>-<key>.txt. A text carries the row's own text at its start
// (QuestionAct.Typed). A step typed raw (actTyped) is typed bare, then read until it took, its screen saved as
// <kind>-<probe>-<n>-typed<text>.txt. The facts and the walkSeen as walk's (Steps: the actions).
func (q *qrun) actWalk(r actRow, n int) ([]string, walkSeen) {
	var seen walkSeen
	for _, a := range r.acts {
		seen.Steps = append(seen.Steps, actLabel(a))
	}
	s, up, err := q.open(r.prompt(n))
	if err != nil {
		seen.Refused = err.Error()
		return []string{"the prompt was refused: " + err.Error()}, seen
	}
	if !up {
		q.turnEnd(60 * time.Second)
		kept, valid := q.keep(r.probe)
		seen.Payloads = valid
		return []string{"no dialog came up (" + tail(q.screen(), 4) + ")", "payloads: " + orNone(strings.Join(kept, ", "))}, seen
	}
	seen.Dialog = true
	facts := []string{fmt.Sprintf("dialog up, %s (%s)", s, q.shot(r.probe, "0-open", s.screen))}
	f := q.k.Caps().Dialog.Question
	read := func() (agents.ScreenQuestion, bool) {
		text, err := q.pt.c.Screen(q.ctx(), q.pane, port.AnswerScreen)
		if err != nil {
			return agents.ScreenQuestion{}, false
		}
		return agents.QuestionOnScreen(q.k, text)
	}
	var cur agents.ScreenQuestion
	if !poll(30*time.Second, func() bool { var ok bool; cur, ok = read(); return ok }) {
		facts = append(facts, "the reader read no question in 30 s ("+q.shot(r.probe, "0-noread", q.screen())+")")
		seen.RuleErrs = append(seen.RuleErrs, "no question read")
	}
	shot := 0
	var rec []*bool // serve's answer record (agents.AnswerRecord), kept as its walk keeps it
walk:
	for i, act := range r.acts {
		if len(seen.RuleErrs) > 0 {
			break
		}
		label := actLabel(act)
		if act.Name == actTyped {
			if err := q.pt.c.Write(q.ctx(), q.pane, act.Text, false); err != nil {
				fact := fmt.Sprintf("%s: refused: %v", label, err)
				seen.SendErrs, facts = append(seen.SendErrs, fact), append(facts, fact)
				break
			}
			was := cur
			poll(5*time.Second, func() bool {
				next, ok := read()
				if ok && agents.ActionTook(was, next, r.asked, agents.KeyAction{Text: act.Text}) {
					cur = next
					return true
				}
				return false
			})
			shot++
			facts = append(facts, fmt.Sprintf("%s: the row holds %q (%s)", label, cur.Typed,
				q.shot(r.probe, fmt.Sprintf("%d-%s", shot, label), q.screen())))
			continue
		}
		if act.Name == agents.ActionText {
			act.Typed = cur.Typed // what text sends goes after the row's own text, as serve's walk carries it
		}
		keeps := !agents.MarksSteps(cur) // serve's answer record, where the tab row marks no step answered
		asked := slices.Clone(r.asked)
		for j := range asked {
			if keeps && j < len(rec) {
				asked[j].Answered = rec[j]
			}
		}
		dr := agents.QuestionRead(f, cur, asked, true)
		if !slices.Contains(dr.Actions, act.Name) {
			why := fmt.Sprintf("%s: the read offers %v", label, dr.Actions)
			seen.RuleErrs, facts = append(seen.RuleErrs, why), append(facts, why)
			break
		}
		step := 0
		if agents.ActionCloses(f, cur, asked, act.Name) {
			step = dr.Unanswered(act.Name)
		}
		switch {
		case step > 0 && i+1 == r.refused:
			facts = append(facts, fmt.Sprintf("%s: refused unanswered (step %d reads no answer), nothing sent", label,
				step))
			continue
		case step > 0:
			why := fmt.Sprintf("%s: refused unanswered (step %d reads no answer)", label, step)
			seen.RuleErrs, facts = append(seen.RuleErrs, why), append(facts, why)
			break walk
		case i+1 == r.refused:
			why := fmt.Sprintf("%s: not refused unanswered (steps %+v)", label, dr.Steps)
			seen.RuleErrs, facts = append(seen.RuleErrs, why), append(facts, why)
			break walk
		}
		from, keys, reads := cur, []string{}, []agents.ScreenQuestion{cur}
		for k := 0; ; k++ {
			key, ok := agents.ActionKey(f, cur, asked, act)
			if q.pt.name == "hc" && key.Text != "" {
				key.Enter = true
			}
			if !ok || k == 20 {
				why := fmt.Sprintf("%s: no key on the read after %v (%+v)", label, keys, cur)
				seen.RuleErrs, facts = append(seen.RuleErrs, why), append(facts, why)
				break walk
			}
			if key.Key != "" {
				err = q.pt.c.SendKeys(q.ctx(), q.pane, key.Key)
			} else {
				err = q.pt.c.Write(q.ctx(), q.pane, key.Text, key.Enter)
			}
			if err != nil {
				fact := fmt.Sprintf("%s: %v refused: %v", label, key, err)
				seen.SendErrs, facts = append(seen.SendErrs, fact), append(facts, fact)
				break walk
			}
			keys = append(keys, key.String())
			start := time.Now()
			took, closed := false, false
			for time.Since(start) < 5*time.Second && !took && !closed {
				time.Sleep(150 * time.Millisecond)
				next, ok := read()
				switch {
				case ok && agents.ActionTook(cur, next, asked, key):
					cur, took = next, true
					reads = append(reads, next)
				case !ok && q.now().Status != "blocked":
					closed = true
				}
			}
			shot++
			name := q.shot(r.probe, fmt.Sprintf("%d-%s-%s", shot, label,
				strings.NewReplacer("(", "", ")", "", "+", "-").Replace(key.String())), q.screen())
			switch {
			case closed:
				facts = append(facts, fmt.Sprintf("%s: %v, the dialog closed in %d ms (%s)", label, keys,
					time.Since(start).Milliseconds(), name))
				seen.ClosedAt = i + 1
				break walk
			case !took:
				facts = append(facts, fmt.Sprintf("%s: %v, no progress in 5 s (%s)", label, keys, name))
				break walk
			}
			ended, halt, open := agents.ActionEnd(f, from, cur, asked, act)
			if halt {
				why := fmt.Sprintf("%s: halted at question %d (%s)", label, open, name)
				seen.RuleErrs, facts = append(seen.RuleErrs, why), append(facts, why)
				break walk
			}
			if ended {
				facts = append(facts, fmt.Sprintf("%s: %v, ended in %d ms (%s)", label, keys,
					time.Since(start).Milliseconds(), name))
				break
			}
		}
		if keeps {
			rec = agents.AnswerRecord(rec, asked, act.Name, reads, true)
		}
	}
	if seen.ClosedAt == 0 {
		if err := q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc); err != nil {
			facts = append(facts, "Escape refused: "+err.Error())
		}
		facts = append(facts, "dismissed with Escape")
	}
	q.turnEnd(120 * time.Second)
	answer, said := q.replied(n)
	if answer == "" {
		said += " (" + q.shot(r.probe, "end", q.screen()) + ")"
		if a, ok := q.transcriptReply(n); ok {
			answer, said = a, said+"; the transcript's reply says "+a
		}
	}
	seen.Answer = answer
	kept, valid := q.keep(r.probe)
	seen.Payloads = valid
	return append(facts, said, "payloads: "+orNone(strings.Join(kept, ", "))), seen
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
	q.runRows("claude: ")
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
	q.runRows("agy (" + m + ", accept-edits): ")
}

// ---- OpenCode ----

// ocProbePlugin is the probe's OpenCode plugin (box/plugin/index.js; %q: the box): it saves every execute.before call
// as a line of cap/execute-before.jsonl, and the server's form events as cap/events.jsonl, and changes nothing; the
// verdict counts only the line that is a question call.
const ocProbePlugin = `import fs from "node:fs";
const box = %q;

async function setup(ctx) {
  await ctx.tool.hook("execute.before", async (call) => {
    fs.appendFileSync(box + "/cap/execute-before.jsonl",
      JSON.stringify({ tool: call.tool, id: call.id, sessionID: call.sessionID, input: call.input }) + "\n");
  });
  if (typeof ctx.event?.subscribe === "function") {
    (async () => {
      for await (const e of ctx.event.subscribe({ types: ["form.created", "form.replied", "form.cancelled"] })) {
        fs.appendFileSync(box + "/cap/events.jsonl", JSON.stringify({ type: e.type, location: e.location ?? null, data: e.data }) + "\n");
      }
    })().catch(() => {});
  }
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
	q.runRows("opencode (--standalone): ")
}
