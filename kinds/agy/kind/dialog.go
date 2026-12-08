package kind

import (
	"slices"
	"strconv"
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the status row, the hint row and
// the dialog's title and choices above them.
const dialogRows = 14

// Dialog is the agy dialog at the bottom of a screen's rows, from its hint row (one of the last two rows that
// are not blank: agy draws its `esc to cancel` and mode row below it, or the mode row alone) and one row of the dialog
// above it (docs/research/console-probes-dialogs.md; the frames are web/src/lib/testdata/dialogs/agy-*):
//   - permission (agy-herdr-permission.txt): the hint `↑/↓ Navigate · tab Amend · …` and the title `Run this command?`
//     or `Requesting permission for:`; its file-access dialogs (agy-herdr-access-read.txt, -write.txt, -edit.txt): the
//     hint `↑/↓ Navigate` (its own row, or with `· f full diff`) and the title `Allow access to this file?`,
//     `Allow creation of this file?` or `Accept this file edit?`;
//   - question (agy-herdr-question.txt): the hint `↑/↓ Navigate · enter Select · esc Skip` and the title `Question 1/1:
//     …`, its free-text choice by its label (agents.FreeChoice: agy's `Write-in...` is none, it takes no typed text
//     until selected);
//   - trust (agy-herdr-trust.txt): the hint `↑/↓ Navigate · enter Confirm` and the choice `Yes, I trust this folder`.
//
// Any other question frame read whole (questionFrame: `→ Next` and `space Toggle` lists, the write-in's open box) is a
// question too, with no free-text choice (its write-in takes no typed text until selected). ok false for any other
// bottom: the input box, a shell.
func Dialog(rows []string) (agents.ScreenDialog, bool) {
	bottom := agents.BottomRows(rows, dialogRows)
	for h := len(bottom) - 1; h >= 1 && h >= len(bottom)-2; h-- {
		hint, above := bottom[h], bottom[:h]
		switch {
		case strings.HasPrefix(hint, "↑/↓ Navigate · tab Amend") && slices.ContainsFunc(above, func(r string) bool {
			return r == "Run this command?" || r == "Requesting permission for:"
		}):
			return agents.ScreenDialog{Type: agents.DialogPermission}, true
		case strings.HasPrefix(hint, "↑/↓ Navigate") && slices.ContainsFunc(above, func(r string) bool {
			return r == "Allow access to this file?" || r == "Allow creation of this file?" || r == "Accept this file edit?"
		}):
			return agents.ScreenDialog{Type: agents.DialogPermission}, true
		case strings.HasPrefix(hint, "↑/↓ Navigate · enter Select") && slices.ContainsFunc(above, func(r string) bool {
			return strings.HasPrefix(r, "Question ") && strings.Contains(r, ": ")
		}):
			return agents.ScreenDialog{Type: agents.DialogQuestion, Free: agents.FreeChoice(above)}, true
		case hint == "↑/↓ Navigate · enter Confirm" && slices.ContainsFunc(above, func(r string) bool {
			return strings.HasSuffix(r, "Yes, I trust this folder")
		}):
			return agents.ScreenDialog{Type: agents.DialogTrust}, true
		}
	}
	if questionFrame(rows) {
		return agents.ScreenDialog{Type: agents.DialogQuestion}, true
	}
	return agents.ScreenDialog{}, false
}

// questionFrame: the rows show agy's question dialog (ask_question), read whole
// (tests/conformance/testdata/question/agy-*, web/src/lib/testdata/dialogs/agy-herdr-question.txt): its hint (one of
// the last two rows that are not blank: agy draws its `esc to cancel` and mode row below it), above it its title row
// `Question 1/2: Which colour do you prefer?`, and between them a numbered row (`> 1. Red`, `2. [x] Apple`) before any
// `Your answer:` row. The hint is `↑/↓ Navigate · … esc Skip` (a choice list: `→ Next`, `← Back`, `space Toggle`,
// `enter Select`, `enter Submit` or `enter Submit All` among its keys) or the free row's text box open (boxHint).
func questionFrame(rows []string) bool {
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
	top := -1
	for i := hint - 1; i >= 0 && top < 0; i-- {
		if titleRow(rows[i]) {
			top = i
		}
	}
	if hint < 0 || top < 0 {
		return false
	}
	for _, r := range rows[top+1 : hint] {
		t := strings.TrimSpace(r)
		if t == "Your answer:" {
			return false
		}
		if _, ok := agents.ParseChoice(r, ">"); ok && t != "" {
			return true
		}
	}
	return false
}

// titleRow is the question's title row `Question 1/2: <text>`: a step 1 or more, of steps no fewer.
func titleRow(r string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(r), "Question ")
	if !ok {
		return false
	}
	count, _, ok := strings.Cut(rest, ": ")
	a, b, ok2 := strings.Cut(count, "/")
	i, err1 := strconv.Atoi(a)
	n, err2 := strconv.Atoi(b)
	return ok && ok2 && err1 == nil && err2 == nil && i >= 1 && n >= i
}

// boxHint is the hint of the free row's open text box: `enter Submit · esc Back`, or in a multi-select `enter Submit
// All · esc Back` (its Enter submits the whole dialog).
func boxHint(t string) bool {
	return t == "enter Submit · esc Back" || t == "enter Submit All · esc Back"
}
