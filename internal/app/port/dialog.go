package port

// DialogSeen is a kind's dialog rule: screen, a pane's text, shows a dialog of the agent kind named kind at its bottom
// (cmd/obor and serve give the project's kinds' own rule, agents.DialogShown). false for a kind it does not know.
type DialogSeen func(kind, screen string) bool

// AtDialog is p at a dialog or not: an agent its terminal reads idle or done is blocked, Note kept, when its own hook
// reported a wait still open (waits; no screen read then), else when its screen (screen, read once and only then) shows
// its kind's dialog (seen). Every other pane keeps the terminal's word: no agent, any other status (working above all:
// input to a working agent stays refused), and with no open wait no rule (seen nil), no screen (screen nil), a read
// that failed, no dialog on it.
func AtDialog(p Pane, waits bool, seen DialogSeen, screen func() (string, error)) Pane {
	if p.Agent == "" || !p.Ready() {
		return p
	}
	if waits {
		p.Status = "blocked"
		return p
	}
	if seen == nil || screen == nil {
		return p
	}
	text, err := screen()
	if err != nil || !seen(p.Agent, text) {
		return p
	}
	p.Status = "blocked"
	return p
}
