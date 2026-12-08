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

// screenKind is a kind with Claude's dialog facts whose screen rule finds d.
type screenKind struct {
	agents.Kind
	d agents.ScreenDialog
}

func (k screenKind) Caps() agents.Caps {
	return agents.Caps{DialogCall: true, Dialog: agents.Dialogs{Permission: agents.DialogFacts{Digits: true},
		Question: agents.DialogFacts{Digits: true, Text: true}}}
}
func (k screenKind) Dialog([]string) (agents.ScreenDialog, bool) { return k.d, k.d.Type != "" }

// keyedKind is screenKind whose question takes a text only after a key (agents.DialogFacts.Keyed: Claude, OpenCode,
// agy).
type keyedKind struct{ screenKind }

func (k keyedKind) Caps() agents.Caps {
	c := k.screenKind.Caps()
	c.Dialog.Question.Keyed = true
	return c
}

// TestDialogAnswer: the dialog's type is the note's, else the kind's rule on the screen, and its free-text choice is
// the screen's under either; what the answer may send is the kind's facts for the type, a text only where the screen
// shows a free-text choice, never for a lane worker, and a bare text (no key before it) never for a kind whose question
// takes a text only after a key (keyed); a screen the rule does not know, or a kind the config does not know, takes neither.
func TestDialogAnswer(t *testing.T) {
	t.Parallel()
	screen := func() (string, error) { return "the screen", nil }
	free := agents.ScreenDialog{Type: agents.DialogQuestion, Free: 4}
	review := agents.ScreenDialog{Type: agents.DialogQuestion}
	perm := agents.ScreenDialog{Type: agents.DialogPermission}
	for _, c := range []struct {
		name, class, note string
		k                 agents.Kind
		d                 agents.ScreenDialog
		facts             agents.DialogFacts
		bare              bool
	}{
		{"a question note, a free choice on the screen", RoleLead, "question: answer: Colour?", screenKind{d: free},
			free, agents.DialogFacts{Digits: true, Text: true}, false},
		{"a question note, a screen without a free choice", RoleLead, "question: answer: Colour?", screenKind{d: review},
			review, agents.DialogFacts{Digits: true}, false},
		{"a question note, a permission on the screen", RoleLead, "question: answer: Colour?", screenKind{d: perm},
			review, agents.DialogFacts{Digits: true}, false},
		{"a question on the screen, the lead", RoleLead, "", screenKind{d: free}, free,
			agents.DialogFacts{Digits: true, Text: true}, false},
		{"the review tab on the screen, the lead", RoleLead, "", screenKind{d: review}, review,
			agents.DialogFacts{Digits: true}, false},
		{"a question on the screen, a worker", RoleWorker, "", screenKind{d: free}, free, agents.DialogFacts{Digits: true}, false},
		{"a permission on the screen", RoleLead, "", screenKind{d: perm}, perm, agents.DialogFacts{Digits: true}, false},
		{"a screen the rule does not know", RoleLead, "", screenKind{}, agents.ScreenDialog{}, agents.DialogFacts{}, false},
		{"no kind", RoleLead, "question: answer: Colour?", nil, review, agents.DialogFacts{}, false},
		{"a bare text, a kind not keyed", RoleLead, "", screenKind{d: free}, free,
			agents.DialogFacts{Digits: true, Text: true}, true},
		{"a bare text, a keyed kind", RoleLead, "", keyedKind{screenKind{d: free}}, free,
			agents.DialogFacts{Digits: true, Keyed: true}, true},
		{"keys then a text, a keyed kind", RoleLead, "", keyedKind{screenKind{d: free}}, free,
			agents.DialogFacts{Digits: true, Text: true, Keyed: true}, false},
	} {
		d, facts := DialogAnswer(c.class, c.k, c.note, screen, c.bare)
		if d != c.d || facts != c.facts {
			t.Errorf("%s: DialogAnswer = %+v, %+v; want %+v, %+v", c.name, d, facts, c.d, c.facts)
		}
	}
}
