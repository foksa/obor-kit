package kind

import "strings"

// The reasons NoInput gives.
const (
	notDrawn   = "it has not drawn its screen"
	noModel    = "its input box names no loaded model"
	highlights = "its \"What's new\" dialog is open: Enter closes it"
)

// NoInput is why OpenCode loses a text typed now, from its screen's rows, "" for every other screen, one this rule does
// not know included (OpenCode 2.6.7, testdata/input). herdr reads OpenCode idle about 3.5 s after its start whatever it
// has drawn, and a text typed too early is gone or stays unsent:
//   - nothing drawn: the screen is blank, or still the shell's with the start's command line (--standalone, FixedArgs)
//     and none of OpenCode's gutters;
//   - the release highlights ("What's new in <version>", the first start after an update) over the input box: the
//     prompt's Enter closes the dialog;
//   - the input box's last row, which names the model, is empty (agents and models not loaded) or names none that can
//     run: Enter does nothing.
//
// The row above the box's lower edge is the one read, so a draft or a conversation that quotes any of these is not taken
// for one. A ready box always fills it, with no more than the model's name in a narrow pane.
func NoInput(rows []string) string {
	edge := -1
	for i, r := range rows {
		if strings.HasPrefix(strings.TrimSpace(r), "╹▀") {
			edge = i
		}
	}
	whole := edge >= 0 && strings.Trim(strings.TrimSpace(rows[edge]), "╹▀") == ""
	switch {
	case !whole && highlightsOpen(rows):
		return highlights
	case edge > 0:
		model, box := strings.CutPrefix(strings.TrimSpace(rows[edge-1]), "┃")
		model = strings.TrimSpace(model)
		if box && (model == "" || strings.Contains(model, "(unavailable)") || strings.Contains(model, "No provider selected")) {
			return noModel
		}
		return ""
	}
	text := "" // the rows joined: a narrow pane wraps the command line
	for _, r := range rows {
		text += strings.TrimSpace(r)
	}
	if text == "" || strings.Contains(text, FixedArgs[0]) && !strings.ContainsAny(text, "┃╹") {
		return notDrawn
	}
	return ""
}

// highlightsOpen: the rows show the release highlights' dialog, its title row and, below it, its button's.
func highlightsOpen(rows []string) bool {
	title := false
	for _, r := range rows {
		t := strings.TrimSpace(r)
		switch {
		case strings.HasPrefix(t, "What's new in ") && strings.HasSuffix(t, " esc"):
			title = true
		case title && strings.HasSuffix(t, "ok enter"):
			return true
		}
	}
	return false
}
