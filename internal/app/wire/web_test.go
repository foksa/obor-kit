package wire

import (
	"testing"

	"obor/internal/agents"
	"obor/internal/config"
)

// TestControls: the owner's verbs by role class (the role table), and the web's switch in front of it: the lead, a
// role agent and a drive agent take a prompt and an interrupt, a worker an interrupt and a resume (no prompt), the
// integrator only an answer, every class an answer, and only the lead and a role agent a start; web.control off (or no
// config) gives the web nothing, on gives it the table.
func TestControls(t *testing.T) {
	t.Parallel()
	off, err := config.LoadWith(t.TempDir(), []byte(`{"version":2,"project":{"agent_prefix":"pj"}}`))
	if err != nil {
		t.Fatal(err)
	}
	on, err := config.LoadWith(t.TempDir(),
		[]byte(`{"version":2,"project":{"agent_prefix":"pj"},"web":{"control":"on"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		class string
		can   Can
	}{
		{RoleLead, Can{Prompt: true, Interrupt: true, Answer: true, Start: true}},
		{RoleRole, Can{Prompt: true, Interrupt: true, Answer: true, Start: true}},
		{RoleIntegrator, Can{Answer: true}},
		{RoleDrive, Can{Prompt: true, Interrupt: true, Answer: true}},
		{RoleWorker, Can{Interrupt: true, Resume: true, Answer: true}},
		{"", Can{}},
	} {
		if got := Controls(c.class); got != c.can {
			t.Errorf("Controls(%q) = %+v, want %+v", c.class, got, c.can)
		}
		if got := WebControls(c.class, off); got != (Can{}) {
			t.Errorf("%q with web.control off: %+v, want nothing", c.class, got)
		}
		if got := WebControls(c.class, on); got != c.can {
			t.Errorf("%q with web.control on: %+v, want the table's %+v", c.class, got, c.can)
		}
	}
	if got := WebControls(RoleLead, nil); got != (Can{}) {
		t.Errorf("no config: %+v, want nothing", got)
	}
}

// TestRoleClass: a config role name maps to its web class; every other role agent is "role".
func TestRoleClass(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ role, want string }{
		{"lead", RoleLead}, {"worker", RoleWorker}, {"integrator", RoleIntegrator},
		{"driver", RoleDrive}, {"reviewer", RoleRole}, {"advisor", RoleRole}, {"", RoleRole},
	} {
		if got := RoleClass(c.role); got != c.want {
			t.Errorf("RoleClass(%q) = %q, want %q", c.role, got, c.want)
		}
	}
}

// screenKind is a kind with Claude's dialog facts whose screen rule finds dialog.
type screenKind struct {
	agents.Kind
	dialog string
}

func (k screenKind) Caps() agents.Caps {
	return agents.Caps{DialogCall: true, Dialog: agents.Dialogs{Permission: agents.DialogFacts{Digits: true},
		Question: agents.DialogFacts{Digits: true, Text: true}}}
}
func (k screenKind) Dialog([]string) (string, bool) { return k.dialog, k.dialog != "" }

// TestDialogAnswer: the dialog's type is the note's, else the kind's rule on the screen; what the answer may send is
// the kind's facts for it, with no text for a lane worker; a screen the rule does not know, or a kind the config does
// not know, takes neither.
func TestDialogAnswer(t *testing.T) {
	t.Parallel()
	screen := func() (string, error) { return "the screen", nil }
	for _, c := range []struct {
		name, class, note string
		k                 agents.Kind
		dialog            string
		facts             agents.DialogFacts
	}{
		{"a question note, the lead", RoleLead, "question: answer: Colour?", screenKind{dialog: agents.DialogPermission},
			agents.DialogQuestion, agents.DialogFacts{Digits: true, Text: true}},
		{"a question on the screen, the lead", RoleLead, "", screenKind{dialog: agents.DialogQuestion},
			agents.DialogQuestion, agents.DialogFacts{Digits: true, Text: true}},
		{"a question on the screen, a worker", RoleWorker, "", screenKind{dialog: agents.DialogQuestion},
			agents.DialogQuestion, agents.DialogFacts{Digits: true}},
		{"a permission on the screen", RoleLead, "", screenKind{dialog: agents.DialogPermission},
			agents.DialogPermission, agents.DialogFacts{Digits: true}},
		{"a screen the rule does not know", RoleLead, "", screenKind{}, "", agents.DialogFacts{}},
		{"no kind", RoleLead, "question: answer: Colour?", nil, agents.DialogQuestion, agents.DialogFacts{}},
	} {
		dialog, facts := DialogAnswer(c.class, c.k, c.note, screen)
		if dialog != c.dialog || facts != c.facts {
			t.Errorf("%s: DialogAnswer = %q, %+v; want %q, %+v", c.name, dialog, facts, c.dialog, c.facts)
		}
	}
}
