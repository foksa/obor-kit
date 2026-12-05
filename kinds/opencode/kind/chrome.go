package kind

import (
	"strings"
	"unicode"

	"obor/internal/agents"
)

// Chrome is OpenCode's input area on a screen's rows, found from the bottom up: the box's bottom edge (a `╹▀` row), the
// run of `┃` rows directly above it (the input's rows, its last the agent and model row), and the blank row above the
// run. A transcript message draws its text with `┃` rows too, so the box is the last run that ends at an edge. From is
// the run's top row, To the screen's end (the status row below the edge included); Draft the text typed in the box, its
// rows joined by newlines with the box's padding rows trimmed ("" an empty box, or its placeholder). OpenCode's question
// dialog draws `┃` rows with no edge below them: ok false.
func Chrome(rows []string) (agents.Chrome, bool) {
	edge := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if edgeRow(rows[i]) {
			edge = i
			break
		}
	}
	if edge < 1 {
		return agents.Chrome{}, false
	}
	top := edge - 1
	for top > 0 && boxRow(rows[top-1]) {
		top--
	}
	if !boxRow(rows[top]) || top == 0 || edge-top < 2 || !blank(rows[top-1]) {
		return agents.Chrome{}, false
	}
	draft := make([]string, 0, edge-top)
	for _, r := range rows[top : edge-1] {
		line := strings.TrimPrefix(strings.TrimLeftFunc(r, unicode.IsSpace), "┃")
		line = strings.TrimPrefix(line, "  ")
		draft = append(draft, strings.TrimRightFunc(line, unicode.IsSpace))
	}
	for len(draft) > 0 && draft[0] == "" {
		draft = draft[1:]
	}
	for len(draft) > 0 && draft[len(draft)-1] == "" {
		draft = draft[:len(draft)-1]
	}
	text := strings.Join(draft, "\n")
	if strings.HasPrefix(text, "Ask anything…") {
		text = "" // the empty box's placeholder, not a draft
	}
	return agents.Chrome{From: top, To: len(rows), Draft: text}, true
}

// edgeRow is the box's bottom edge: a row that starts with `╹▀`, its left padding aside.
func edgeRow(r string) bool {
	r = strings.TrimLeftFunc(strings.TrimRightFunc(r, unicode.IsSpace), unicode.IsSpace)
	return strings.HasPrefix(r, "╹▀")
}

// boxRow is a row of the box: its text starts with the left bar `┃`.
func boxRow(r string) bool { return strings.HasPrefix(strings.TrimLeftFunc(r, unicode.IsSpace), "┃") }

// blank is a row of space alone.
func blank(r string) bool { return strings.TrimSpace(r) == "" }
