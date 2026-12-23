package port

// DialogSeen is a kind's dialog rule: screen, a pane's text, shows a dialog of the agent kind named kind at its bottom
// (cmd/obor and serve give the project's kinds' own rule, agents.DialogShown). false for a kind it does not know.
type DialogSeen func(kind, screen string) bool

// InputRule is a kind's own word on whether its agent takes typed input: why it does not, from the pane's screen, or ""
// (it does, or nothing says it does not). screen reads the pane's last InputScreen lines, only when called: a kind with
// no such rule costs no read. cmd/obor gives the project's kinds' own (agents.NoInput).
type InputRule func(kind string, screen func() (string, error)) (why string)

// InputScreen is how many screen lines an InputRule reads: the whole screen of a tall pane, for an input box can sit in
// its middle.
const InputScreen = 200

// Wait is what an agent's own hook reported open of a wait on the owner, as AtDialog reads it.
type Wait int

const (
	WaitNone     Wait = iota // none open
	WaitOpen                 // one that holds until its end
	WaitSubagent             // a subagent's permission: it holds only while its dialog is on the screen
)

// AtDialog is p at a dialog or not: an agent its terminal reads idle or done is blocked, Note kept, when its own hook
// reported a wait still open (WaitOpen; no screen read then), else when its screen (screen, read once and only then)
// shows its kind's dialog (seen). With a subagent's permission open (WaitSubagent) the screen alone tells, whatever the
// terminal reads but blocked: a terminal can read working through that dialog. Every other pane keeps the terminal's
// word: no agent, any other status (working above all: input to a working agent stays refused), no rule (seen nil), no
// screen (screen nil), a read that failed, no dialog on it.
func AtDialog(p Pane, wait Wait, seen DialogSeen, screen func() (string, error)) Pane {
	if p.Agent == "" || p.Status == "blocked" || !p.Ready() && wait != WaitSubagent {
		return p
	}
	if wait == WaitOpen {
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
