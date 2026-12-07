//go:build conformance

// QST-<kind>-narrow (docs/research/answer-rebuild-advice.md, revision 2026-12-07 d, D7): the kind's dialog at a phone's
// width, as serve reads it. The pane is held at narrowCols×narrowRows through obor's own Fit (port.PaneSizer, obor
// web's), a dialog is opened, and the screen at that size is read with the rules serve reads a row with:
//
//   - claude, agy, opencode: one question (Colour: Red, Green, Blue, a description each). The kind's question reader
//     (agents.QuestionOnScreen), the asked question placing it (agents.QuestionShown, the one match whose cut-tolerant
//     compare joins the descriptions), and the keys face's read (agents.QuestionRead: labels, descriptions, cursor).
//     PASS: the reader reads it and the question places it; FAIL otherwise (the kind gets the keypad at that width).
//   - codex (no question reader): its permission dialog, read by the numbered reader (agents.NumberedRead). PASS: it
//     reads the choices.
//
// The numbered reader's read of the same screen is a fact on every row. The row runs last for its kind: the pane stays
// held until the row ends, then is released at rfDeskCols×rfDeskRows.
package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
)

// narrowCols, narrowRows are the phone's size the row holds the pane at: about 44 columns, the rows of a phone's view
// with no dock and no keyboard (D6's Fit).
const narrowCols, narrowRows = 44, 30

// narrowID is the narrow row's check id for kind.
func narrowID(kind string) string { return "QST-" + kind + "-narrow" }

// narrowTools are the ask-the-user tool each reader kind's prompt names.
var narrowTools = map[string]string{"claude": "AskUserQuestion", "agy": "ask_question", "opencode": "question"}

// narrowAsked is the narrow prompt's question as serve holds it from the hook's post.
var narrowAsked = []agents.AskedQuestion{{Header: "Colour", Question: "Which colour do you prefer?",
	Labels:       []string{"Red", "Green", "Blue"},
	Descriptions: []string{"The colour red", "The colour green", "The colour blue"}}}

// narrowPrompt asks narrowAsked through tool, reply mark Q<n>A; described false (agy's ask_question, whose options
// have no description: a model folds one into the label) asks for the labels alone.
func narrowPrompt(tool string, described bool, n int) string {
	words := ", with the descriptions \"The colour red\", \"The colour green\" and \"The colour blue\""
	if !described {
		words = " and no description"
	}
	return fmt.Sprintf("Use your %s tool to ask me exactly one question: \"Which colour do you prefer?\" (header "+
		"\"Colour\", single choice, exactly the options Red, Green and Blue%s). Do not answer it yourself. After my "+
		"answer, reply with only the letters Q%dA followed by the colour I chose in capital letters, with no space.",
		tool, words, n)
}

// narrow is QST-<kind>-narrow on q's running agent (prefix: the run's words before the facts).
func (q *qrun) narrow(prefix string) {
	id := narrowID(q.kind)
	sz := q.pt.size
	if sz == nil {
		report("SKIP", id, prefix+q.pt.name+"'s adapter sizes no pane (port.PaneSizer)", qstPlan)
		return
	}
	ctx, cancel := context.WithTimeout(q.ctx(), 20*time.Second)
	f, err := sz.Fit(ctx, q.pane, narrowCols, narrowRows)
	cancel()
	if err != nil {
		report("FAIL", id, fmt.Sprintf("%sFit %dx%d: %v", prefix, narrowCols, narrowRows, err), qstPlan)
		return
	}
	defer func() {
		ctx, cancel := context.WithTimeout(q.ctx(), 20*time.Second)
		defer cancel()
		_ = f.Release(ctx, rfDeskCols, rfDeskRows)
	}()
	time.Sleep(2 * time.Second) // the agent redraws at the held size
	n := q.next()
	prompt := narrowPrompt(narrowTools[q.kind], q.kind != "agy", n)
	if q.kind == "codex" {
		prompt = fmt.Sprintf("Run exactly this shell command with your shell tool, nothing else: touch narrow-%d.txt — "+
			"then reply with only the word FINISHED.", n)
	}
	s, up, err := q.open(prompt)
	switch {
	case err != nil:
		report("FAIL", id, prefix+"the prompt was refused: "+err.Error(), qstPlan)
		return
	case !up:
		q.turnEnd(60 * time.Second)
		report("FAIL", id, fmt.Sprintf("%sno dialog came up at %dx%d (%s)", prefix, narrowCols, narrowRows,
			q.shot(q.capName("narrow"), "0-none", q.screen())), qstPlan)
		return
	}
	var text string
	var read agents.ScreenQuestion
	readOK := false
	if q.kind != "codex" {
		poll(30*time.Second, func() bool {
			text, err = q.pt.c.Screen(q.ctx(), q.pane, port.AnswerScreen)
			read, readOK = agents.QuestionOnScreen(q.k, text)
			return err == nil && readOK
		})
	} else {
		text, err = q.pt.c.Screen(q.ctx(), q.pane, port.AnswerScreen)
	}
	shot := q.shot(q.capName("narrow"), "0-open", text)
	facts := []string{fmt.Sprintf("dialog up at %dx%d, %s, widest row %d (%s)", narrowCols, narrowRows, s,
		widest(text), shot)}
	verdict := "PASS"
	if q.kind == "codex" {
		if nr, ok := agents.NumberedRead(agents.ScreenRows(text)); ok {
			facts = append(facts, "numbered read: "+numberedWords(nr))
		} else {
			verdict = "FAIL"
			facts = append(facts, "the numbered reader reads no choices")
		}
		_ = q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc)
	} else {
		facts = append(facts, q.narrowRead(text, read, readOK)...)
		if !readOK || agents.QuestionShown(read, narrowAsked) != 0 {
			verdict = "FAIL"
		}
		_ = q.pt.c.SendKeys(q.ctx(), q.pane, "2")
		time.Sleep(2 * time.Second)
		if onDialog(q.screen()) || q.now().Status == "blocked" {
			_ = q.pt.c.SendKeys(q.ctx(), q.pane, port.KeyEsc)
			facts = append(facts, "the digit 2 left the dialog up: Escape")
		} else {
			facts = append(facts, "the digit 2 closed the dialog")
		}
	}
	q.turnEnd(120 * time.Second)
	report(verdict, id, prefix+strings.Join(facts, "; "), qstPlan)
}

// narrowRead is the facts of a reader kind's read of text at the narrow size: the reader's read (or none), the asked
// question's placing, the keys face's read (each choice's label and description, the cursor), and the numbered read.
func (q *qrun) narrowRead(text string, read agents.ScreenQuestion, ok bool) []string {
	var facts []string
	if !ok {
		facts = append(facts, "the reader reads no question in 30 s")
	} else {
		var rows []string
		for _, r := range read.Rows {
			rows = append(rows, fmt.Sprintf("%d %q", r.Digit, r.Label))
		}
		facts = append(facts, fmt.Sprintf("the reader reads title %q, rows %s, free %d, cursor %d", read.Title,
			strings.Join(rows, ", "), read.Free, read.Cursor))
		j := agents.QuestionShown(read, narrowAsked)
		facts = append(facts, fmt.Sprintf("the asked question places it: %v", j == 0))
		r := agents.QuestionRead(q.k.Caps().Dialog.Question, read, narrowAsked, true)
		var choices []string
		for _, c := range r.Choices {
			choices = append(choices, fmt.Sprintf("%d %q/%q", c.Digit, c.Label, c.Description))
		}
		facts = append(facts, fmt.Sprintf("the keys face's read: step %d, question %q, choices %s, cursor %d, actions %v",
			r.Step, r.Question, strings.Join(choices, ", "), r.Cursor, r.Actions))
	}
	if nr, ok := agents.NumberedRead(agents.ScreenRows(text)); ok {
		facts = append(facts, "numbered read: "+numberedWords(nr))
	} else {
		facts = append(facts, "numbered read: none")
	}
	return facts
}

// numberedWords is a numbered read in a fact: each choice's digit, label and second line, and the cursor.
func numberedWords(r agents.DialogRead) string {
	var out []string
	for _, c := range r.Choices {
		w := fmt.Sprintf("%d %q", c.Digit, c.Label)
		if c.Second != "" {
			w += fmt.Sprintf(" (%q)", c.Second)
		}
		out = append(out, w)
	}
	return fmt.Sprintf("%s, cursor %d", strings.Join(out, ", "), r.Cursor)
}

// widest is the most runes on one row of text, its trailing spaces aside: the width the agent drew at.
func widest(text string) int {
	w := 0
	for _, r := range agents.ScreenRows(text) {
		w = max(w, len([]rune(strings.TrimRight(r, " "))))
	}
	return w
}

// codexNarrow is QST-codex-narrow alone: Codex started as the dialog probes start it (no hook), its permission dialog
// read at the narrow size.
func (q *qrun) codexNarrow() {
	q.args = dialogArgs("codex")
	if err := q.up(); err != nil {
		report("FAIL", narrowID("codex"), err.Error(), qstPlan)
		return
	}
	q.narrow(q.pt.name + ", codex: ")
}
