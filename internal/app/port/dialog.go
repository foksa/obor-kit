package port

// DialogSeen is a kind's dialog rule: screen, a pane's text, shows a dialog of the agent kind named kind at its bottom
// (cmd/obor and serve give the project's kinds' own rule, agents.DialogShown). false for a kind it does not know.
type DialogSeen func(kind, screen string) bool

// AtDialog is p as its screen shows it: an agent its terminal reads idle or done whose screen (screen, read once and
// only then) shows its kind's dialog (seen) is blocked, Note kept. Every other pane keeps the terminal's word: no agent,
// any other status (working above all: input to a working agent stays refused), no rule (seen nil), no screen (screen
// nil), a read that failed, no dialog on it.
func AtDialog(p Pane, seen DialogSeen, screen func() (string, error)) Pane {
	if p.Agent == "" || !p.Ready() || seen == nil || screen == nil {
		return p
	}
	text, err := screen()
	if err != nil || !seen(p.Agent, text) {
		return p
	}
	p.Status = "blocked"
	return p
}
