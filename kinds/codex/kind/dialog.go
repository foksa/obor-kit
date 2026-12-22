package kind

import (
	"strings"

	"obor/internal/agents"
)

// dialogRows is how many non-blank rows at the screen's bottom the dialog rule reads: the hint row and the dialog's
// choices above it (a choice may wrap).
const dialogRows = 10

// Dialog is the Codex dialog at the bottom of a screen's rows, from its hint row (the last row that is not
// blank) and one of its choices above it, as codex-cli 0.172.0 draws them (docs/research/console-probes-dialogs.md,
// web/src/lib/testdata/dialogs/codex-*):
//   - permission (codex-herdr-permission.txt): the hint `Press enter to confirm or esc to cancel` and the choice
//     `› 1. Yes, proceed (y)`;
//   - question, once opened with shift+left (codex-rex-question.txt): the hint `enter submit   ⌃] skip   ⇧→ main
//     prompt` and the free-text choice `4. Other`, whose digit it gives (agents.FreeChoice);
//   - trust (codex-herdr-trust.txt): the hint `enter continue · esc back` and the choice `› 1. Trust and continue`;
//   - trust, of a start's hooks (codex-cli 0.177.1, tests/conformance/testdata/waits/codex-review-hooks-review.txt):
//     the hint `enter confirm · esc skip` and the choice `2. Trust all and continue`. Codex shows it when a hash of
//     obor's (HookHash) is not its own, and herdr reads the pane idle.
//
// ok false for any other bottom: the input box, and the question held behind shift+left (`? 1 question`, `⇧← to
// answer` above the box, codex-herdr-question.txt): a digit there goes to the input.
func Dialog(rows []string) (agents.ScreenDialog, bool) {
	bottom := agents.BottomRows(rows, dialogRows)
	if len(bottom) < 2 {
		return agents.ScreenDialog{}, false
	}
	hint, above := bottom[len(bottom)-1], bottom[:len(bottom)-1]
	switch {
	case hint == "Press enter to confirm or esc to cancel" && numbered(above, "Yes, proceed"):
		return agents.ScreenDialog{Type: agents.DialogPermission}, true
	case strings.HasPrefix(hint, "enter submit") && strings.Contains(hint, "⇧→ main prompt") && numbered(above, "Other"):
		return agents.ScreenDialog{Type: agents.DialogQuestion, Free: agents.FreeChoice(above)}, true
	case hint == "enter continue · esc back" && numbered(above, "Trust and continue"),
		hint == "enter confirm · esc skip" && numbered(above, "Trust all and continue"):
		return agents.ScreenDialog{Type: agents.DialogTrust}, true
	}
	return agents.ScreenDialog{}, false
}

// numbered: some row of rows is a numbered choice (`› 1. Yes, proceed (y)`, `4. Other`) whose text starts with text, its
// selection mark aside.
func numbered(rows []string, text string) bool {
	for _, r := range rows {
		r = strings.TrimSpace(strings.TrimPrefix(r, "›"))
		i := 0
		for i < len(r) && r[i] >= '0' && r[i] <= '9' {
			i++
		}
		if i > 0 && strings.HasPrefix(r[i:], ". "+text) {
			return true
		}
	}
	return false
}
