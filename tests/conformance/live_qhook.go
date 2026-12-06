//go:build conformance

// The answer-by-hook probes (docs/research/question-hooks.md, "Addendum 2026-12-06: answering through the hook or the
// plugin"), part of the question tier: `make conformance TIER=live KIND=question AGENTS=claude,opencode
// [QUESTION_ROWS=QST-claude-hookwait,…] [QUESTION_HOOK_LONG=<s>]` (QST-<kind>-hook<probe>, non-gating).
//
// The kind's own hook or plugin, in its scratch box (<lab>/q-<kind>), never obor's, holds the question tool's call and
// waits for box/answer.json, which the probe writes when the row says (the stand-in for serve's reply), up to the bound
// in box/wait; with no answer by then it gives up and lets the tool run as without it:
//
//   - claude: a PreToolUse hook from `--settings`, matcher AskUserQuestion (hookScript): it saves the payload, then
//     prints `permissionDecision: "allow"` with `updatedInput` = the call's input + the answers, or nothing.
//   - opencode, --standalone: a scratch plugin (ocHookPlugin) whose ctx.tool.transform replaces the question tool's
//     execute: it returns {answers} itself, or calls the tool's own execute (the form).
//
// While the hook waits the probe reads the pane once a second: the status and note the terminal reports, whether a
// dialog shows (obor's reader, agents.QuestionOnScreen, or a dialog line new since the prompt), and screens as
// <kind>-<probe>-wait-<s>.txt. The hook writes box/mark/<start|answered|gaveup|killed>-<n> (epoch seconds) so the probe
// knows how it ended. Claude's transcript lines of the call are kept as <kind>-<probe>-transcript.jsonl; OpenCode's
// execute.after of the call as <kind>-<probe>-execute-after.jsonl.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
)

// hookRow is one answer-by-hook probe: the check id, the kind and probe (captures <kind>-<probe>-…), the prompt for
// reply number n, the answer per question (a string, or a []string for a multi-select given as a list; nil: the hook
// gets no answer and gives up), the hook's bound (wait) and its timeout in the settings (Claude; 0: the default
// hookTimeout), when the probe writes the answer (seconds after the hook started; 0 with answers nil), an action the
// probe takes while the hook waits (P4: at 5 s), the keys that answer the dialog when it shows (blind: also when no
// dialog shows after the hook gave up), the answer the reply must name, and whether the row observes an open question
// (observe: P4, a timeout below the wait) rather than testing an expected outcome.
type hookRow struct {
	id, kind, probe string
	prompt          func(n int) string
	answers         []any
	wait, timeout   int
	answerAt        int
	during          func(q *qrun, n int) string
	steps           []step
	blind           bool
	want            string
	observe         bool
}

// hookTimeout is the Claude hook's timeout in the settings for every row that names none: above every wait.
const hookTimeout = 900

// hookLong is P5's long wait: QUESTION_HOOK_LONG seconds, 300 when unset.
func hookLong() int {
	if v, err := strconv.Atoi(os.Getenv("QUESTION_HOOK_LONG")); err == nil && v > 0 {
		return v
	}
	return 300
}

// hookRows are the answer-by-hook probes, Claude's grouped by their timeout (one start each), in the order they run.
func hookRows() []hookRow {
	long := hookLong()
	return []hookRow{
		// P1: the hook waits ~20 s, then answers a single choice, a multi-select and a free text in one call.
		{id: "QST-claude-hookwait", kind: "claude", probe: "hookwait", prompt: threeQuestions,
			answers: []any{"Green", "Apple, Cherry", "Turtle"}, wait: 60, answerAt: 20, want: "GREEN-APPLE+CHERRY-TURTLE"},
		// P2: the hook gives up after ~20 s: the dialog shows and takes a digit.
		{id: "QST-claude-hookgiveup", kind: "claude", probe: "hookgiveup",
			prompt: func(n int) string { return oneQuestion("AskUserQuestion", n) },
			wait:   20, steps: []step{{label: "2", keys: []string{"2"}}}, want: "GREEN"},
		// P3: the answer formats: a multi-select as ", "-joined labels and as a list, a free text alone.
		{id: "QST-claude-hookjoined", kind: "claude", probe: "hookjoined",
			prompt:  func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
			answers: []any{"Green", "Apple, Cherry"}, wait: 30, answerAt: 3, want: "GREEN-APPLE+CHERRY"},
		{id: "QST-claude-hookarray", kind: "claude", probe: "hookarray",
			prompt:  func(n int) string { return twoQuestions("AskUserQuestion", "multiSelect: true", n) },
			answers: []any{"Green", []string{"Apple", "Cherry"}}, wait: 30, answerAt: 3, want: "GREEN-APPLE+CHERRY"},
		{id: "QST-claude-hookfree", kind: "claude", probe: "hookfree",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Purple"}, wait: 30, answerAt: 3, want: "PURPLE"},
		// P4: Escape, or a typed message, while the hook waits; the answer is written at 20 s whatever happened.
		{id: "QST-claude-hookesc", kind: "claude", probe: "hookesc",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Green"}, wait: 40, answerAt: 20, during: pressEsc, want: "GREEN", observe: true},
		{id: "QST-claude-hooktype", kind: "claude", probe: "hooktype",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Green"}, wait: 40, answerAt: 20, during: typeMessage, want: "GREEN", observe: true},
		// P5: a long wait under the default timeout here, then timeouts shorter than the hook's wait (one start each).
		{id: "QST-claude-hooklong", kind: "claude", probe: "hooklong",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Green"}, wait: long + 60, answerAt: long, want: "GREEN"},
		{id: "QST-claude-hooktimeout", kind: "claude", probe: "hooktimeout",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Green"}, wait: 70, timeout: 15, answerAt: 55, steps: []step{{label: "2", keys: []string{"2"}}},
			want: "GREEN", observe: true},
		{id: "QST-claude-hooktimeout25", kind: "claude", probe: "hooktimeout25",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Green"}, wait: 40, timeout: 15, answerAt: 25, steps: []step{{label: "2", keys: []string{"2"}}},
			want: "GREEN", observe: true},
		{id: "QST-claude-hooktimeout5", kind: "claude", probe: "hooktimeout5",
			prompt:  func(n int) string { return oneQuestion("AskUserQuestion", n) },
			answers: []any{"Green"}, wait: 60, timeout: 5, answerAt: 45, steps: []step{{label: "2", keys: []string{"2"}}},
			want: "GREEN", observe: true},
		// P6: the plugin's execute waits ~20 s, then returns {answers}: a single choice, a multi-select with an own text.
		{id: "QST-opencode-hookwait", kind: "opencode", probe: "hookwait",
			prompt:  func(n int) string { return twoQuestions("question", "multiple: true", n) },
			answers: []any{"Green", []string{"Apple", "Cherry", "Kiwi"}}, wait: 60, answerAt: 20, want: "GREEN-APPLE+CHERRY+KIWI"},
		// P7: the plugin gives up after ~20 s, and at once, and calls the tool's own execute: the form shows and takes a
		// digit (sent blind when no form shows).
		{id: "QST-opencode-hookgiveup", kind: "opencode", probe: "hookgiveup",
			prompt: func(n int) string { return oneQuestion("question", n) },
			wait:   20, steps: []step{{label: "2", keys: []string{"2"}}}, blind: true, want: "GREEN"},
		{id: "QST-opencode-hookgiveup0", kind: "opencode", probe: "hookgiveup0",
			prompt: func(n int) string { return oneQuestion("question", n) },
			wait:   0, steps: []step{{label: "2", keys: []string{"2"}}}, blind: true, want: "GREEN"},
	}
}

// threeQuestions is the prompt for one AskUserQuestion call with a single choice, a multi-select and a single choice
// whose answer will be a free text.
func threeQuestions(n int) string {
	return fmt.Sprintf("Use your AskUserQuestion tool to ask me three questions in one single call: first \"Which colour do you prefer?\" (header \"Colour\", single choice, exactly the options Red, Green and Blue); second \"Which fruits do you like?\" (header \"Fruits\", multiSelect: true, exactly the options Apple, Banana and Cherry); third \"Which pet would you like?\" (header \"Pet\", single choice, exactly the options Cat, Dog and Fish). Do not answer them yourself. After my answers, reply with only the letters Q%dA, then the colour in capitals, a hyphen, every fruit I chose in capitals joined by a plus sign, a hyphen, and the pet I chose or typed in capitals, with no spaces.", n)
}

// pressEsc is P4's Escape while the hook waits.
func pressEsc(q *qrun, _ int) string {
	if err := q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc); err != nil {
		return "Escape refused: " + err.Error()
	}
	return "sent Escape"
}

// zebraRE is the reply typeMessage's message asks for (ZEBRA and the prompt's number): the typed text itself does not
// match it.
func zebraRE(n int) *regexp.Regexp { return regexp.MustCompile(fmt.Sprintf(`ZEBRA ?%d\b`, n)) }

// typeMessage is P4's message typed with Enter while the hook waits.
func typeMessage(q *qrun, n int) string {
	if err := q.pt.c.Write(q.ctx(), q.pane, fmt.Sprintf("Reply with only the word ZEBRA followed by the number %d", n), true); err != nil {
		return "typing refused: " + err.Error()
	}
	return "typed a message with Enter"
}

// hookSeen is what one answer-by-hook probe observed.
type hookSeen struct {
	Refused   string // the prompt's error
	Started   bool   // the hook (Claude) or the replaced execute (OpenCode) started
	Payload   bool   // a valid question payload was saved
	DialogAt  int    // the second after the hook's start when a dialog first showed, -1 never
	End       string // how the hook ended: answered, gaveup, killed, "" (no end seen)
	EndAt     int    // the second after its start when it ended, -1 unknown
	Answered  bool   // the probe wrote the answer
	TurnEnded int    // the second after the hook's start when the turn ended, -1 not seen
	Walk      walkSeen
	Answer    string // the answer the reply named
	Result    string // the tool's result as the model read it (Claude's tool_result, OpenCode's content), "" unread
}

// hookVerdict is o's status and the clause naming what it saw, "" when the probe saw what it tests. A refused prompt or a
// call the hook never saw is inconclusive (WARN). An observing row (an action while the hook waits, a timeout below the
// wait) is a PASS on each outcome it can see, named: the hook's answer landing, the dialog showing and taking the keys,
// or the turn ending with no answer before the answer was written; anything else a FAIL. A row the hook answers is a
// FAIL when a dialog showed, the hook did not end answered, or the reply names another answer. A row whose hook gives up
// is a FAIL when no dialog showed after the hook's end, or when the walk of that dialog (walkVerdict's rules) fails.
func hookVerdict(r hookRow, o hookSeen) (status, why string) {
	switch {
	case o.Refused != "":
		return "WARN", "inconclusive: the prompt was refused"
	case !o.Started && o.DialogAt >= 0:
		return "FAIL", "the dialog showed with no hook holding the call"
	case !o.Started || !o.Payload:
		return "WARN", "inconclusive: the model did not call the tool"
	case r.observe:
		switch {
		case o.DialogAt < 0 && o.End == "answered" && o.Answer != "" && hookSame(o.Answer, r.want):
			return "PASS", fmt.Sprintf("outcome: the hook's answer landed (the hook ended at %d s)", o.EndAt)
		case o.DialogAt < 0 && o.End == "answered" && resultNames(o.Result, r.answers):
			return "PASS", fmt.Sprintf("outcome: the hook's answer landed in the tool's result (the hook ended at %d s); the reply names none", o.EndAt)
		case o.DialogAt >= 0 && o.Walk.ClosedAt > 0 && o.Answer != "" && hookSame(o.Answer, r.want):
			return "PASS", fmt.Sprintf("outcome: the dialog showed at %d s and took the keys", o.DialogAt)
		case o.Answer == "" && o.TurnEnded >= 0 && o.TurnEnded < r.answerAt:
			return "PASS", fmt.Sprintf("outcome: the turn ended at %d s with no answer, before the answer was written", o.TurnEnded)
		}
		return "FAIL", "no outcome seen (reply " + orNone(o.Answer) + ")"
	case r.answers != nil:
		switch {
		case o.DialogAt >= 0:
			return "FAIL", fmt.Sprintf("a dialog showed at %d s", o.DialogAt)
		case o.End != "answered":
			return "FAIL", "the hook did not answer (end " + orNone(o.End) + ")"
		case o.Answer == "":
			return "FAIL", "no reply naming an answer"
		case !hookSame(o.Answer, r.want):
			return "FAIL", "the reply says " + o.Answer + ", not " + r.want
		}
		return "PASS", ""
	}
	switch {
	case o.DialogAt < 0:
		return "FAIL", "no dialog after the hook's end"
	case o.DialogAt < r.wait-2:
		return "FAIL", fmt.Sprintf("the dialog showed at %d s, before the hook's bound (%d s)", o.DialogAt, r.wait)
	}
	w := o.Walk // the dialog's walk: up, with the call's payload (checked above) and the reply's answer
	w.Dialog, w.Payloads, w.Answer = true, []string{"the call"}, o.Answer
	return walkVerdict(w, r.want)
}

// resultNames is whether result, the tool's result as the model read it, quotes every answer of answers (a list as its
// labels joined by ", ", the form both kinds' results print).
func resultNames(result string, answers []any) bool {
	if result == "" || len(answers) == 0 {
		return false
	}
	for _, a := range answers {
		s, ok := a.(string)
		if l, isList := a.([]string); isList {
			s, ok = strings.Join(l, ", "), true
		}
		if !ok || !strings.Contains(result, `"`+s+`"`) {
			return false
		}
	}
	return true
}

// hookSame is sameAnswer with a third hyphen-joined part (threeQuestions' pet) compared exactly.
func hookSame(got, want string) bool {
	if strings.Count(want, "-") < 2 {
		return sameAnswer(got, want)
	}
	gi, wi := strings.LastIndex(got, "-"), strings.LastIndex(want, "-")
	return gi > 0 && got[gi:] == want[wi:] && sameAnswer(got[:gi], want[:wi])
}

// hookNamed: some hook row of kind is named (QUESTION_ROWS).
func hookNamed(kind string, timeout int) bool {
	for _, r := range hookRows() {
		if r.kind == kind && rowTimeout(r) == timeout && rowNamed(r.id) {
			return true
		}
	}
	return false
}

// rowTimeout is r's hook timeout in the settings.
func rowTimeout(r hookRow) int {
	if r.timeout == 0 {
		return hookTimeout
	}
	return r.timeout
}

// ---- Claude ----

// hookScript is the probe's Claude hook (box/hook.sh): it saves the payload as cap/PreToolUse-<n>.json, then waits up to
// box/wait seconds for box/answer.json ({"answers": {…}}) and prints the allow with updatedInput = tool_input + the
// answers (also kept as cap/hook-out-<n>.json); with no answer by then it prints nothing. Its marks: box/mark/start-<n>,
// then answered-<n>, gaveup-<n> or, on a signal, killed-<n>.
const hookScript = `#!/bin/sh
d=$(dirname "$0")
n=$(ls "$d/cap" | wc -l | tr -d ' ')
cat > "$d/cap/PreToolUse-$n.json"
date +%s > "$d/mark/start-$n"
trap 'date +%s > "$d/mark/killed-$n"; exit 143' TERM INT HUP
wait=$(cat "$d/wait" 2>/dev/null || echo 20)
i=0
while [ "$i" -lt $((wait * 2)) ]; do
  if [ -f "$d/answer.json" ]; then
    jq -c --slurpfile a "$d/answer.json" '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "allow", updatedInput: (.tool_input + $a[0])}}' "$d/cap/PreToolUse-$n.json" > "$d/cap/hook-out-$n.json"
    cat "$d/cap/hook-out-$n.json"
    date +%s > "$d/mark/answered-$n"
    exit 0
  fi
  sleep 0.5
  i=$((i + 1))
done
date +%s > "$d/mark/gaveup-$n"
exit 0
`

// claudeHooks runs Claude's hook rows: one start per timeout their settings name, the hook answering by updatedInput.
func (q *qrun) claudeHooks() {
	hook := filepath.Join(q.box, "hook.sh")
	if err := os.WriteFile(hook, []byte(hookScript), 0o755); err != nil {
		report("FAIL", "QST-claude-hook", err.Error(), qstPlan)
		return
	}
	var timeouts []int
	for _, r := range hookRows() {
		if t := rowTimeout(r); r.kind == "claude" && hookNamed("claude", t) && !containsInt(timeouts, t) {
			timeouts = append(timeouts, t)
		}
	}
	for _, t := range timeouts {
		if !q.quitFirst("QST-claude-hook") {
			return
		}
		settings, _ := json.MarshalIndent(map[string]any{"hooks": map[string]any{"PreToolUse": []any{map[string]any{
			"matcher": "AskUserQuestion", "hooks": []any{map[string]any{"type": "command", "command": "sh " + shq(hook), "timeout": t}}}}}}, "", "  ")
		sf := filepath.Join(q.box, fmt.Sprintf("settings-%d.json", t))
		if err := os.WriteFile(sf, settings, 0o644); err != nil {
			report("FAIL", "QST-claude-hook", err.Error(), qstPlan)
			return
		}
		q.args = append(dialogArgs("claude"), "--settings", sf)
		if err := q.up(); err != nil {
			report("FAIL", "QST-claude-hook", err.Error(), qstPlan)
			return
		}
		q.runHookRows(fmt.Sprintf("claude (hook timeout %d s): ", t), t)
	}
}

// quitFirst ends the agent the pane runs (an earlier start's) and is whether the pane's shell has the foreground again;
// when it has not (a quit typed into a busy turn is queued, and the next start would then type into that agent), it
// reports a FAIL under id, so no row runs under the earlier start's settings.
func (q *qrun) quitFirst(id string) bool {
	for range 2 {
		q.quit()
		if poll(10*time.Second, q.atShell) {
			return true
		}
		_ = q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc)
		time.Sleep(time.Second)
	}
	report("FAIL", id, "the earlier agent did not quit: "+scrubCap(tail(q.screen(), 4)), qstPlan)
	return false
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// claudeAnswers is Claude's answers object for the call in payload: question text → the row's answer of the same index.
func claudeAnswers(payload []byte, answers []any) (map[string]any, int, error) {
	var p struct {
		Input struct {
			Questions []struct {
				Question string `json:"question"`
			} `json:"questions"`
		} `json:"tool_input"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, 0, err
	}
	m := map[string]any{}
	for i, qq := range p.Input.Questions {
		if i < len(answers) {
			m[qq.Question] = answers[i]
		}
	}
	return map[string]any{"answers": m}, len(p.Input.Questions), nil
}

// ---- OpenCode ----

// ocHookPlugin is the probe's OpenCode plugin (box/plugin/index.js; %q: the box). execute.before saves each call as a
// line of cap/execute-before.jsonl, execute.after the question's result as cap/execute-after.jsonl, the server's form
// and permission events as cap/events.jsonl. ctx.tool.transform
// replaces the question tool's execute: it waits up to box/wait seconds for box/answer.json ({"answers": [[…], …]}) and
// returns {output: {answers}, content} as the tool's own answer would read; with no answer by then it calls the tool's
// own execute (the form). Its marks as hookScript's.
const ocHookPlugin = `import fs from "node:fs";
const box = %q;
let seq = 0;
const mark = (what, k) => fs.writeFileSync(box + "/mark/" + what + "-" + k, String(Math.floor(Date.now() / 1000)));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const line = (file, v) => fs.appendFileSync(box + "/cap/" + file, JSON.stringify(v) + "\n");

async function setup(ctx) {
  await ctx.tool.hook("execute.before", async (call) => {
    line("execute-before.jsonl", { tool: call.tool, id: call.id, sessionID: call.sessionID, input: call.input });
  });
  await ctx.tool.hook("execute.after", async (call) => {
    if (call.tool !== "question") return;
    line("execute-after.jsonl", { tool: call.tool, id: call.id, status: call.status, result: call.result,
      error: call.error === undefined ? undefined : String(call.error?.message ?? call.error) });
  });
  if (typeof ctx.event?.subscribe === "function") {
    (async () => {
      for await (const e of ctx.event.subscribe({ types: ["form.created", "form.replied", "form.cancelled", "permission.asked", "permission.replied"] })) {
        line("events.jsonl", { type: e.type, location: e.location ?? null, data: e.data });
      }
    })().catch((err) => line("events.jsonl", { error: String(err) }));
  }
  await ctx.tool.transform((editor) => editor.update("question", (t) => {
    const own = t.execute;
    t.execute = async (input, c) => {
      const k = seq++;
      mark("start", k);
      let wait = 20;
      try { const w = parseInt(fs.readFileSync(box + "/wait", "utf8"), 10); if (Number.isFinite(w)) wait = w; } catch {}
      for (let i = 0; i < wait * 2; i++) {
        if (c?.signal?.aborted) { mark("killed", k); throw new Error("aborted"); }
        let a;
        try { a = JSON.parse(fs.readFileSync(box + "/answer.json", "utf8")); } catch {}
        if (a) {
          const answers = a.answers;
          const said = input.questions.map((q, j) => '"' + q.question + '"="' + (answers[j]?.length ? answers[j].join(", ") : "Unanswered") + '"');
          mark("answered", k);
          return { output: { answers }, content: "User has answered your questions: " + said.join(", ") + ". You can now continue with the user's answers in mind.", metadata: { answers } };
        }
        await sleep(500);
      }
      mark("gaveup", k);
      return own(input, c);
    };
  }));
}

export default { id: "obor.question-hook-probe", setup };
`

// opencodeHooks runs OpenCode's hook rows, --standalone, with the plugin that answers through the replaced execute.
func (q *qrun) opencodeHooks() {
	if !hookNamed("opencode", hookTimeout) {
		return
	}
	if !q.quitFirst("QST-opencode-hook") {
		return
	}
	pdir := filepath.Join(q.box, "hookplugin")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		report("FAIL", "QST-opencode-hook", err.Error(), qstPlan)
		return
	}
	pkg := `{"name": "obor-question-hook-probe", "version": "0.0.0", "private": true, "type": "module", "main": "index.js", "exports": {".": "./index.js"}}` + "\n"
	cfg, _ := json.Marshal(map[string]any{"plugins": []any{"file://" + pdir}})
	cf := filepath.Join(q.box, "opencode-hook-config.json")
	for path, body := range map[string]string{filepath.Join(pdir, "package.json"): pkg,
		filepath.Join(pdir, "index.js"): fmt.Sprintf(ocHookPlugin, q.box), cf: string(cfg)} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			report("FAIL", "QST-opencode-hook", err.Error(), qstPlan)
			return
		}
	}
	q.args = []string{"--standalone"}
	q.env = map[string]string{"OPENCODE_CONFIG": cf}
	if err := q.up(); err != nil {
		report("FAIL", "QST-opencode-hook", err.Error(), qstPlan)
		return
	}
	q.runHookRows("opencode (--standalone): ", hookTimeout)
}

// opencodeAnswers is OpenCode's answers for the call in the execute-before lines: per question, the row's answer of
// the same index as a list of labels.
func opencodeAnswers(lines []byte, answers []any) (map[string]any, int, error) {
	n := 0
	for _, l := range strings.Split(string(lines), "\n") {
		var p struct {
			Tool  string `json:"tool"`
			Input struct {
				Questions []json.RawMessage `json:"questions"`
			} `json:"input"`
		}
		if json.Unmarshal([]byte(l), &p) == nil && p.Tool == "question" {
			n = len(p.Input.Questions)
		}
	}
	out := make([][]string, 0, n)
	for i := 0; i < n; i++ {
		switch a := answerAt(answers, i).(type) {
		case string:
			out = append(out, []string{a})
		case []string:
			out = append(out, a)
		default:
			out = append(out, []string{})
		}
	}
	return map[string]any{"answers": out}, n, nil
}

func answerAt(answers []any, i int) any {
	if i < len(answers) {
		return answers[i]
	}
	return nil
}

// ---- the probe ----

// runHookRows runs each named hook row of q's kind whose timeout is timeout.
func (q *qrun) runHookRows(prefix string, timeout int) {
	prefix = q.pt.name + ", " + prefix
	for _, r := range hookRows() {
		if r.kind != q.kind || rowTimeout(r) != timeout || !rowNamed(r.id) {
			continue
		}
		n := q.next()
		r.probe = q.capName(r.probe)
		facts, seen := q.hookWalk(r, n)
		status, why := hookVerdict(r, seen)
		if why != "" {
			facts = append(facts, why)
		}
		report(status, r.id, prefix+strings.Join(facts, "; "), qstPlan)
	}
}

// marks are the hook's marks so far: what → epoch seconds (the first of each kind).
func (q *qrun) marks() map[string]int64 {
	es, _ := os.ReadDir(filepath.Join(q.box, "mark"))
	m := map[string]int64{}
	for _, e := range es {
		what, _, _ := strings.Cut(e.Name(), "-")
		b, err := os.ReadFile(filepath.Join(q.box, "mark", e.Name()))
		if err != nil {
			continue
		}
		v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		if _, ok := m[what]; err == nil && !ok {
			m[what] = v
		}
	}
	return m
}

// hookEnd is how the hook ended, from its marks, and the second after its start, -1 when it has not ended.
func hookEnd(m map[string]int64) (string, int) {
	for _, what := range []string{"answered", "gaveup", "killed"} {
		if v, ok := m[what]; ok {
			return what, int(v - m["start"])
		}
	}
	return "", -1
}

// dialogShows is whether screen shows a dialog: obor's reader sees a question, or the pane reads blocked and a dialog
// line not on before shows (a line alone also matches prose, such as Claude's tip "pre-approve and pre-deny").
func (q *qrun) dialogShows(before, screen string) bool {
	if _, ok := agents.QuestionOnScreen(q.k, screen); ok {
		return true
	}
	return newDialogLine(before, screen) != "" && q.now().Status == "blocked"
}

// span is one stretch of the pane's status while the hook waits.
type span struct {
	status, note string
	from, to     int
}

// spans is the status timeline as text: "working 0-19 s, idle (note \"…\") 20-25 s".
func spans(ss []span) string {
	var parts []string
	for _, s := range ss {
		st := orNone(s.status)
		if s.note != "" {
			st += fmt.Sprintf(" (note %q)", s.note)
		}
		parts = append(parts, fmt.Sprintf("%s %d-%d s", st, s.from, s.to))
	}
	return strings.Join(parts, ", ")
}

// hookWalk runs one hook row: clears the box, writes the bound, types the prompt and waits for the hook to start (or a
// dialog to show without it); then reads the pane each second while the hook waits, takes the row's action at 5 s and
// writes the answer at answerAt, until a dialog shows, or the hook ended and the turn ended (or 15 s passed after the
// hook's end). A dialog that shows is walked with the row's steps. Then the reply, Claude's transcript lines of the
// call, and the payloads kept. The facts and what it observed.
func (q *qrun) hookWalk(r hookRow, n int) ([]string, hookSeen) {
	o := hookSeen{DialogAt: -1, EndAt: -1, TurnEnded: -1}
	for _, d := range []string{"mark", "cap"} {
		_ = os.RemoveAll(filepath.Join(q.box, d))
		_ = os.MkdirAll(filepath.Join(q.box, d), 0o755)
	}
	_ = os.Remove(filepath.Join(q.box, "answer.json"))
	_ = os.WriteFile(filepath.Join(q.box, "wait"), []byte(strconv.Itoa(r.wait)), 0o644)
	before := q.screen()
	if err := q.prompt(r.prompt(n)); err != nil {
		o.Refused = err.Error()
		return []string{"the prompt was refused: " + err.Error()}, o
	}
	var early string
	poll(150*time.Second, func() bool {
		if _, ok := q.marks()["start"]; ok {
			return true
		}
		if cur := q.screen(); q.dialogShows(before, cur) {
			early = cur
			return true
		}
		return false
	})
	for _, st := range r.steps {
		o.Walk.Steps = append(o.Walk.Steps, st.label)
	}
	if _, ok := q.marks()["start"]; !ok {
		if early != "" {
			o.DialogAt = 0
			facts := []string{"a dialog showed and the hook never started (" + q.shot(r.probe, "0-dialog", early) + ")"}
			facts = append(facts, q.sendSteps(r.probe, r.steps, nil, &o.Walk)...)
			q.turnEnd(60 * time.Second)
			kept, valid := q.keep(r.probe)
			o.Payload = len(valid) > 0
			return append(facts, "payloads: "+orNone(strings.Join(kept, ", "))), o
		}
		q.turnEnd(60 * time.Second)
		kept, valid := q.keep(r.probe)
		o.Payload = len(valid) > 0
		return []string{"the hook never started (" + scrubCap(tail(q.screen(), 3)) + ", " + q.shot(r.probe, "0-none", q.screen()) + ")",
			"payloads: " + orNone(strings.Join(kept, ", "))}, o
	}
	o.Started = true
	t0 := time.Now()
	facts := []string{"the hook started"}
	var ss []span
	shots := map[int]bool{2: true, 10: true}
	if r.answerAt > 1 {
		shots[r.answerAt-1] = true
	} else {
		shots[max(r.wait-1, 1)] = true
	}
	limit := max(r.wait, r.answerAt) + 20
	var endSeen time.Time
	acted := false
	for sec := 0; sec <= limit; sec = int(time.Since(t0).Seconds()) {
		if r.during != nil && sec >= 5 && !acted {
			facts = append(facts, fmt.Sprintf("at %d s: %s", sec, r.during(q, n)))
			acted = true
		}
		if r.answers != nil && !o.Answered && sec >= r.answerAt {
			if err := q.writeAnswer(r); err != nil {
				facts = append(facts, "no answer written: "+err.Error())
			} else {
				facts = append(facts, fmt.Sprintf("answer written at %d s", sec))
			}
			o.Answered = true
		}
		p := q.now()
		if len(ss) == 0 || ss[len(ss)-1].status != p.Status || ss[len(ss)-1].note != p.Note {
			ss = append(ss, span{status: p.Status, note: p.Note, from: sec, to: sec})
		} else {
			ss[len(ss)-1].to = sec
		}
		cur := q.screen()
		for at := range shots {
			if sec >= at {
				facts = append(facts, fmt.Sprintf("at %d s the screen ends %s (%s)", sec, scrubCap(tail(cur, 2)), q.shot(r.probe, fmt.Sprintf("wait-%d", at), cur)))
				delete(shots, at)
				break
			}
		}
		if q.dialogShows(before, cur) {
			o.DialogAt = sec
			facts = append(facts, fmt.Sprintf("a dialog showed at %d s, first line %q (%s)", sec, firstDialogLine(cur), q.shot(r.probe, "0-open", cur)))
			break
		}
		if o.TurnEnded < 0 && p.Ready() && p.Status != "blocked" && sec > 1 {
			o.TurnEnded = sec
		}
		if end, _ := hookEnd(q.marks()); end != "" {
			if endSeen.IsZero() {
				endSeen = time.Now()
			}
			if (o.TurnEnded >= 0 && (r.during == nil || o.Answered)) || time.Since(endSeen) > 15*time.Second {
				break
			}
		} else if o.TurnEnded >= 0 && o.Answered && sec > r.answerAt+5 {
			break // the turn ended and the hook's end was never marked (killed outright)
		}
		time.Sleep(time.Second)
	}
	facts = append(facts, "status while waiting: "+spans(ss))
	o.End, o.EndAt = hookEnd(q.marks())
	if o.End != "" {
		facts = append(facts, fmt.Sprintf("the hook ended %s at %d s", o.End, o.EndAt))
	} else {
		facts = append(facts, "the hook's end was not marked")
	}
	if o.TurnEnded >= 0 {
		facts = append(facts, fmt.Sprintf("the turn ended at %d s", o.TurnEnded))
	}
	if o.DialogAt < 0 && r.blind && o.End == "gaveup" {
		facts = append(facts, "no dialog showed: the steps sent blind")
	}
	if o.DialogAt >= 0 || (r.blind && o.End == "gaveup") {
		facts = append(facts, q.sendSteps(r.probe, r.steps, nil, &o.Walk)...)
	}
	q.turnEnd(120 * time.Second)
	answer, said := q.replied(n)
	if answer == "" {
		said += " (" + q.shot(r.probe, "end", q.screen()) + ")"
		if a, ok := q.transcriptReply(n); ok {
			answer, said = a, said+"; the transcript's reply says "+a
		}
	}
	o.Answer = answer
	facts = append(facts, said)
	if r.during != nil {
		s, _ := q.pt.c.Screen(q.ctx(), q.pane, 200)
		if m := zebraRE(n).FindString(s); m != "" {
			facts = append(facts, "the typed message's reply shows ("+m+")")
		} else if strings.Contains(strings.Join(facts, "|"), "typed a message") {
			facts = append(facts, "no reply to the typed message on screen")
		}
		facts = append(facts, "the screen ends "+scrubCap(tail(q.screen(), 3))+" ("+q.shot(r.probe, "after", q.screen())+")")
	}
	if q.kind == "claude" {
		fact, res := q.keepTranscript(r.probe)
		o.Result = res
		facts = append(facts, fact)
	} else {
		o.Result = q.opencodeResult()
	}
	kept, valid := q.keep(r.probe)
	o.Payload = len(valid) > 0
	return append(facts, "payloads: "+orNone(strings.Join(kept, ", "))), o
}

// writeAnswer writes box/answer.json for r from the payload the hook saved, keyed as the kind's answer takes it; through
// a rename, so the hook never reads half a file.
func (q *qrun) writeAnswer(r hookRow) error {
	var a map[string]any
	var nq int
	var err error
	switch q.kind {
	case "claude":
		var b []byte
		for _, name := range q.payloads() {
			if strings.HasPrefix(name, "PreToolUse-") {
				b, _ = os.ReadFile(filepath.Join(q.box, "cap", name))
			}
		}
		a, nq, err = claudeAnswers(b, r.answers)
	default:
		b, _ := os.ReadFile(filepath.Join(q.box, "cap", "execute-before.jsonl"))
		a, nq, err = opencodeAnswers(b, r.answers)
	}
	if err != nil {
		return err
	}
	if nq != len(r.answers) {
		return fmt.Errorf("the call asks %d questions, the row answers %d", nq, len(r.answers))
	}
	b, _ := json.Marshal(a)
	tmp := filepath.Join(q.box, "answer.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(q.box, "answer.json"))
}

// opencodeResult is the question's result as the model read it, from the plugin's execute.after line: its content's
// text, "" when none.
func (q *qrun) opencodeResult() string {
	b, _ := os.ReadFile(filepath.Join(q.box, "cap", "execute-after.jsonl"))
	var text []string
	for _, l := range strings.Split(string(b), "\n") {
		var e struct {
			Result struct {
				Content json.RawMessage `json:"content"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(l), &e) != nil {
			continue
		}
		var parts []struct {
			Text string `json:"text"`
		}
		var s string
		if json.Unmarshal(e.Result.Content, &parts) == nil {
			for _, p := range parts {
				text = append(text, p.Text)
			}
		} else if json.Unmarshal(e.Result.Content, &s) == nil {
			text = append(text, s)
		}
	}
	return strings.Join(text, "\n")
}

// keepTranscript keeps the transcript lines of the call (its tool_use_id) as <kind>-<probe>-transcript.jsonl, scrubbed;
// the fact: the tool_result the model read, or why none.
func (q *qrun) keepTranscript(probe string) (fact, result string) {
	var p struct {
		Transcript string `json:"transcript_path"`
		ID         string `json:"tool_use_id"`
	}
	for _, name := range q.payloads() {
		if b, err := os.ReadFile(filepath.Join(q.box, "cap", name)); err == nil && strings.HasPrefix(name, "PreToolUse-") {
			_ = json.Unmarshal(b, &p)
		}
	}
	if p.Transcript == "" || p.ID == "" {
		return "no transcript path in the payload", ""
	}
	t, err := os.ReadFile(p.Transcript)
	if err != nil {
		return "the transcript: " + err.Error(), ""
	}
	var lines []string
	result = ""
	for _, l := range strings.Split(string(t), "\n") {
		if !strings.Contains(l, p.ID) {
			continue
		}
		lines = append(lines, l)
		var e struct {
			Message struct {
				Content []map[string]any `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(l), &e) != nil {
			continue
		}
		for _, c := range e.Message.Content {
			if c["type"] == "tool_result" && c["tool_use_id"] == p.ID {
				if s, ok := c["content"].(string); ok {
					result = s
				} else {
					b, _ := json.Marshal(c["content"])
					result = string(b)
				}
				if c["is_error"] == true {
					result = "(is_error) " + result
				}
			}
		}
	}
	name := fmt.Sprintf("%s-%s-transcript.jsonl", q.kind, probe)
	_ = os.WriteFile(filepath.Join(q.caps, name), []byte(scrubCap(strings.Join(lines, "\n")+"\n")), 0o644)
	if result == "" {
		return "no tool_result for the call in the transcript (" + name + ")", ""
	}
	return fmt.Sprintf("the tool_result: %q (%s)", result, name), result
}
