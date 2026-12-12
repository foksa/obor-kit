package guard

import "testing"

// obor interrupt ends another agent's turn in its pane: every obor agent is denied it, the lead included, while the
// owner (no role) may run it. It is not the terminal CLIs' rule: obor itself is the command.
func TestOborInterruptDeniedToEveryAgent(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	check(t, f.Project, []tc{
		bash("worker", L, "obor interrupt pj-l-01", "obor interrupt"),
		bash("integrator", P, "obor interrupt pj-l-01", "obor interrupt"),
		bash("lead", P, "obor interrupt pj-l-01", "obor interrupt"),
		bash("lead", P, "bin/obor interrupt pj-l-01", "obor interrupt"),
		bash("lead", P, "env OBOR_NO_SELF_HOST=1 obor interrupt pj-l-01", "obor interrupt"),
		bash("lead", P, "bash -c 'obor interrupt pj-l-01'", "obor interrupt"),
		bash("-", P, "obor interrupt pj-l-01", ""),
		bash("lead", P, "obor status", ""),
		bash("-", P, "obor status", ""),
	})
}

// obor answer presses keys at the dialog another agent waits at: denied to every obor agent beside obor interrupt and
// obor prompt, the owner (no role) runs it.
func TestOborAnswerDeniedToEveryAgent(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	check(t, f.Project, []tc{
		bash("worker", L, "obor answer pj-lead 1", "obor answer answers the dialog another agent waits at"),
		bash("lead", P, "bin/obor answer pj-l-01 down enter", "obor answer"),
		bash("-", P, "obor answer pj-l-01 1", ""),
	})
}

// obor from <kit> <verb> hands <verb> to the kit's shim, so the guard reads it as <verb>: a wrapped prompt is denied
// like obor prompt, and a wrapped version passes.
func TestOborFromWrappedPromptDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	check(t, f.Project, []tc{
		bash("worker", L, "obor from ~/.obor/kit prompt x y", "obor prompt"),
		bash("lead", P, "obor from ~/.obor/kit prompt x y", "obor prompt"),
		bash("worker", L, "obor from ~/.obor/kit version", ""),
	})
}
