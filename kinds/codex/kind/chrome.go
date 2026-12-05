package kind

import (
	"regexp"
	"strings"
	"unicode"

	"obor/internal/agents"
)

// placeholder is the text of Codex's empty input row after its `›` marker.
const placeholder = "Ask Codex to do anything"

// Chrome is Codex's input area on a screen's rows, found from the bottom up: the last `› ` row (the input row, with no
// frame of its own), and the rows to the screen's end (the blank row and the status rows below the box). A numbered
// `› n.` row is a dialog's choice, never the box: ok false. Draft is the input row's text after `› ` ("" for the
// placeholder) and the rows below it to the next blank row (the box's further draft rows, indented two spaces), joined
// by newlines, with trailing space trimmed.
func Chrome(rows []string) (agents.Chrome, bool) {
	prompt := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if promptRow(rows[i]) {
			prompt = i
			break
		}
	}
	if prompt < 0 || choice.MatchString(rows[prompt]) {
		return agents.Chrome{}, false
	}
	first := strings.TrimRightFunc(strings.TrimPrefix(strings.TrimPrefix(rows[prompt], "›"), " "), unicode.IsSpace)
	draft := []string{first}
	if first == placeholder {
		draft[0] = ""
	}
	for i := prompt + 1; i < len(rows) && !blank(rows[i]); i++ {
		draft = append(draft, strings.TrimRightFunc(strings.TrimPrefix(rows[i], "  "), unicode.IsSpace))
	}
	return agents.Chrome{From: prompt, To: len(rows), Draft: strings.TrimRight(strings.Join(draft, "\n"), "\n")}, true
}

// promptRow is the input row's marker at the row's first column: `›` and a space (the placeholder or the draft after
// it) or `›` alone.
func promptRow(r string) bool { return strings.HasPrefix(r, "› ") || r == "›" }

// choice is a `›` row that is a dialog's numbered choice (`› 1. Yes, proceed`): never a box (a draft that begins so
// shows the screen whole).
var choice = regexp.MustCompile(`^›[\s\x{a0}]*\d+\.\s`)

// blank is a row of space alone.
func blank(r string) bool { return strings.TrimSpace(r) == "" }
