package wire

import (
	"testing"

	"obor/internal/config"
)

// TestWebControls: the owner's web verbs by role class, with web.control off and on: off gives nothing; on gives the
// lead, a role agent and a drive agent a prompt and an interrupt, a worker an interrupt and a resume (no prompt), the
// integrator only an answer, every class an answer, and only the lead and a role agent a start.
func TestWebControls(t *testing.T) {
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
		on    Controls
	}{
		{RoleLead, Controls{Prompt: true, Interrupt: true, Answer: true, Start: true}},
		{RoleRole, Controls{Prompt: true, Interrupt: true, Answer: true, Start: true}},
		{RoleIntegrator, Controls{Answer: true}},
		{RoleDrive, Controls{Prompt: true, Interrupt: true, Answer: true}},
		{RoleWorker, Controls{Interrupt: true, Resume: true, Answer: true}},
		{"", Controls{}},
	} {
		if got := WebControls(c.class, off); got != (Controls{}) {
			t.Errorf("%q with web.control off: %+v, want nothing", c.class, got)
		}
		if got := WebControls(c.class, on); got != c.on {
			t.Errorf("%q with web.control on: %+v, want %+v", c.class, got, c.on)
		}
	}
	if got := WebControls(RoleLead, nil); got != (Controls{}) {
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
