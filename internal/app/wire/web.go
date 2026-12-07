package wire

// The rule of what the owner may do to an agent: one role table for serve's refusals from every source and obor web's
// rows, and the web's switch in front of it, so a new restriction is written once. The rule is by role class, not by
// the agent's role name or kind.

import (
	"obor/internal/agents"
	"obor/internal/config"
)

// The role classes of a web agent row: what a client acts on. A role agent is "role", except the integrator, which is
// serve's job agent and its own class.
const (
	RoleLead       = "lead"
	RoleRole       = "role"
	RoleIntegrator = "integrator"
	RoleDrive      = "drive"
	RoleWorker     = "worker"
)

// Can is what the owner may do to an agent of a role class: type a prompt into it, interrupt its turn, resume its task,
// answer the dialog it waits at, or start it while it is stopped.
type Can struct {
	Prompt    bool
	Interrupt bool
	Resume    bool
	Answer    bool
	Start     bool
}

// Controls is the role table: what the owner may do to an agent of role class from any source. The lead, a role agent
// and a drive agent take a prompt and an interrupt; a lane's worker takes an interrupt and a resume, never a typed
// prompt; the integrator, serve's job agent, takes no prompt, interrupt or resume (obor resume re-prompts its job).
// Each of the five takes an answer at a dialog (a key is no prompt; a worker's answer is keys only, serve's rule). The
// lead and a role agent take a start while stopped; a lane's agent starts by its dispatch or obor drive, the integrator
// by serve's jobs. A class outside these five gets nothing.
func Controls(class string) Can {
	switch class {
	case RoleWorker:
		return Can{Interrupt: true, Resume: true, Answer: true}
	case RoleIntegrator:
		return Can{Answer: true}
	case RoleLead, RoleRole:
		return Can{Prompt: true, Interrupt: true, Answer: true, Start: true}
	case RoleDrive:
		return Can{Prompt: true, Interrupt: true, Answer: true}
	}
	return Can{}
}

// WebControls is what obor web may do to an agent of role class while the project's web.control is as cfg reads it:
// the role table (Controls) while it is on, nothing while it is off or no config loads.
func WebControls(class string, cfg *config.Config) Can {
	if cfg == nil || !cfg.WebControlOn() {
		return Can{}
	}
	return Controls(class)
}

// RoleClass is the web role class of a config role name: the lead, a lane worker, the drive agent, the integrator or
// another role agent ("role").
func RoleClass(role string) string {
	switch role {
	case RoleLead, RoleWorker, RoleIntegrator, RoleDrive:
		return role
	case "driver":
		return RoleDrive
	}
	return RoleRole
}

// DialogAnswer is the one rule of the dialog a blocked agent of role class and kind k waits at, serve's answer and obor
// web's row alike: the dialog (agents.DialogAt: its type as the terminal's note names it, else as k's rule finds it on
// the pane's screen, and the free-text choice that screen shows, read once through screen), and what the owner's
// answer may send there: k's facts for that type (agents.Caps.Dialog), a text only where the screen shows a free-text
// choice, never to a lane worker (RoleWorker), which takes keys only, and, for a text with no key before it (bare:
// obor web's row, whose page sends a free row's text alone), only where BareText allows it. k nil (a kind the config
// does not know): the note's type and neither fact. No type: neither fact (fail closed: the keypad only).
func DialogAnswer(class string, k agents.Kind, note string, screen func() (string, error), bare bool) (agents.ScreenDialog, agents.DialogFacts) {
	d := agents.DialogAt(k, note, screen)
	if k == nil {
		return d, agents.DialogFacts{}
	}
	facts := k.Caps().Dialog.Of(d.Type)
	if class == RoleWorker || d.Free == 0 || bare && !BareText(k) {
		facts.Text = false
	}
	return d, facts
}

// BareText: a text with no key before it may go into a dialog of kind k: only where k has no question reader
// (agents.Caps.QuestionCall; Codex): a kind that reads its question dialog takes its own answer as the text action,
// which opens the free row where the kind needs it.
func BareText(k agents.Kind) bool {
	return k == nil || !k.Caps().QuestionCall
}
