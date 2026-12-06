package kind

import (
	"strconv"
	"strings"

	"obor/internal/agents"
)

// writeIn is the label of agy's free row (it opens a text box when selected).
const writeIn = "Write-in..."

// chosenMark is the mark before a single choice's option chosen earlier, shown when Back returns to its question
// (`> 1. ✓ Red`, agy-left-2-left).
const chosenMark = "✓ "

// Question is agy's question dialog (ask_question) on a screen's rows, read whole
// (tests/conformance/testdata/question/agy-*, web/src/lib/testdata/dialogs/agy-herdr-question.txt): from its hint (one
// of the last two rows that are not blank: agy draws its `esc to cancel` and mode row below it) up to its title row
// `Question 1/2: Which colour do you prefer?` (Step 1 of Steps 2, the title the text after the colon and the rows that
// continue it). The hint is `↑/↓ Navigate · … esc Skip` (a choice list: `→ Next`, `← Back`, `space Toggle`, `enter
// Select`, `enter Submit` or `enter Submit All` among its keys) or the free row's text box open (boxHint: Open, its
// text the rows under `Your answer:`, Typed). The numbered rows are those at the first one's indent, the cursor `>`
// before one (Cursor), tick boxes `[ ]`/`[x]` on a multi-select, a single choice chosen earlier marked `✓` (Ticked,
// once Back returns to its question); each keeps its screen row (QuestionRow.Row); the free row is the one labelled
// `Write-in...`.
//
// ok false for any other bottom, and for a question frame with no numbered row.
func Question(rows []string) (agents.ScreenQuestion, bool) {
	hint := -1
	for i, seen := len(rows)-1, 0; i >= 0 && seen < 2; i-- {
		if t := strings.TrimSpace(rows[i]); t != "" {
			seen++
			if (strings.HasPrefix(t, "↑/↓ Navigate · ") && strings.HasSuffix(t, "esc Skip")) || boxHint(t) {
				hint = i
				break
			}
		}
	}
	top, step, steps, text := -1, 0, 0, ""
	for i := hint - 1; i >= 0 && top < 0; i-- {
		if step, steps, text = titleRow(rows[i]); step > 0 {
			top = i
		}
	}
	if hint < 0 || top < 0 {
		return agents.ScreenQuestion{}, false
	}
	q := agents.ScreenQuestion{Step: step, Steps: steps, Open: boxHint(strings.TrimSpace(rows[hint]))}
	title := []string{text}
	col, box, titled := -1, false, false
	var typed []string
	for j, r := range rows[top+1 : hint] {
		t := strings.TrimSpace(r)
		c, ok := agents.ParseChoice(r, ">")
		switch {
		case t == "":
			titled = true
		case box:
			typed = append(typed, t)
		case t == "Your answer:":
			box = true
		case ok && (col < 0 || c.Col == col):
			col, titled = c.Col, true
			if after, chosen := strings.CutPrefix(c.Label, chosenMark); chosen && !c.Boxed {
				c.Label, c.Ticked = strings.TrimSpace(after), true
			}
			q.Rows = append(q.Rows, agents.QuestionRow{Digit: c.Digit, Label: c.Label, Ticked: c.Ticked, Row: top + 1 + j})
			q.Multi = q.Multi || c.Boxed
			if c.Cursor {
				q.Cursor = c.Digit
			}
			if c.Label == writeIn {
				q.Free = c.Digit
			}
		case !titled:
			title = append(title, t)
		}
	}
	if len(q.Rows) == 0 {
		return agents.ScreenQuestion{}, false
	}
	q.Title, q.Typed = strings.Join(title, " "), strings.Join(typed, " ")
	return q, true
}

// titleRow is the question's title row `Question 1/2: <text>`: its step, its steps and its text; step 0 for any other
// row.
func titleRow(r string) (step, steps int, text string) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(r), "Question ")
	if !ok {
		return 0, 0, ""
	}
	count, text, ok := strings.Cut(rest, ": ")
	a, b, ok2 := strings.Cut(count, "/")
	i, err1 := strconv.Atoi(a)
	n, err2 := strconv.Atoi(b)
	if !ok || !ok2 || err1 != nil || err2 != nil || i < 1 || n < i {
		return 0, 0, ""
	}
	return i, n, strings.TrimSpace(text)
}

// boxHint is the hint of the free row's open text box: `enter Submit · esc Back`, or in a multi-select `enter Submit
// All · esc Back` (its Enter submits the whole dialog).
func boxHint(t string) bool {
	return t == "enter Submit · esc Back" || t == "enter Submit All · esc Back"
}
