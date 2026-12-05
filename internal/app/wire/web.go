package wire

// The web's rule of what the owner may do to an agent: one predicate for serve's refusals and obor web's rows, so a
// new restriction is written once. The rule is by role class, not by the agent's role name or kind.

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

// Controls is what the owner may do from obor web to an agent of a role class: type a prompt into it, interrupt its
// turn, resume its task, answer the dialog it waits at, or start it while it is stopped.
type Controls struct {
	Prompt    bool
	Interrupt bool
	Resume    bool
	Answer    bool
	Start     bool
}

// WebControls is the one rule of what obor web may do to an agent of role class while the project's web.control is as
// cfg reads it: nothing while it is off; the lead, a role agent and a drive agent take a prompt and an interrupt; a
// lane's worker takes an interrupt and a resume, never a typed prompt; the integrator, serve's job agent, takes no
// prompt, interrupt or resume (obor resume re-prompts its job). Each of the five takes an answer at a dialog (a key is
// no prompt; a worker's answer is keys only, serve's rule). The lead and a role agent take a start while stopped; a
// lane's agent starts by its dispatch or obor drive, the integrator by serve's jobs. A class outside these five gets
// nothing.
func WebControls(class string, cfg *config.Config) Controls {
	if cfg == nil || !cfg.WebControlOn() {
		return Controls{}
	}
	switch class {
	case RoleWorker:
		return Controls{Interrupt: true, Resume: true, Answer: true}
	case RoleIntegrator:
		return Controls{Answer: true}
	case RoleLead, RoleRole:
		return Controls{Prompt: true, Interrupt: true, Answer: true, Start: true}
	case RoleDrive:
		return Controls{Prompt: true, Interrupt: true, Answer: true}
	}
	return Controls{}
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
// web's row alike: its type (agents.DialogType: the one the terminal's note names, else the one k's rule finds on the
// pane's screen, read once through screen), and what the owner's answer may send there: k's facts for that type
// (agents.Caps.Dialog), never a text to a lane worker (RoleWorker), which takes keys only. k nil (a kind the config does
// not know): the note's type and neither fact. No type: neither fact (fail closed: the keypad only).
func DialogAnswer(class string, k agents.Kind, note string, screen func() (string, error)) (string, agents.DialogFacts) {
	dialog := agents.DialogType(k, note, screen)
	if k == nil {
		return dialog, agents.DialogFacts{}
	}
	facts := k.Caps().Dialog.Of(dialog)
	if class == RoleWorker {
		facts.Text = false
	}
	return dialog, facts
}
