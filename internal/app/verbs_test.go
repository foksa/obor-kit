package app

import (
	"testing"

	"obor/internal/app/wire"
)

// leadOrOwner admits the owner (no role) and the lead alone: a built-in role and a custom one are refused in the one
// line every lead-or-owner method shares, which starts with the command's words (spec set), not the method's.
func TestLeadOrOwner(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, agent, role string
		allowed           bool
	}{
		{"owner", "", "", true},
		{"lead", "pj-lead", "lead", true},
		{"a role", "pj-l-01", "worker", false},
		{"a custom role", "pj-tracker", "tracker", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := leadOrOwner(wire.MethodSpecSet, "sets a spec", wire.Envelope{Agent: c.agent, Role: c.role})
			if c.allowed {
				if err != nil {
					t.Fatalf("allowed: %v; want nil", err)
				}
				return
			}
			want := "spec set: the lead or the owner sets a spec, not " + Dash(c.agent) + " (role " + c.role + ")"
			if err == nil || err.Error() != want {
				t.Fatalf("refused: %v; want %q", err, want)
			}
		})
	}
}
