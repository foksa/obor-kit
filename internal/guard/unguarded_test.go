package guard

import (
	"testing"
	"time"

	"obor/internal/project"
	"obor/internal/testkit"
)

// A call a kind's transport cannot hand the guard (tool_name "unguarded", here agy's run_workflow) is denied with
// the transport's reason for every session but a role-less one in the main checkout (the owner's own agent), which
// has no opinion; a reason the transport left empty is denied naming the tool. A subagent call follows the role's
// subagents switch instead (TestSubagentCallFollowsTheRolesSubagentsSwitch). In a stopped project the guard never
// loads: no opinion for anyone.
func TestUnguardedDeniedButTheOwners(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	const why = "obor cannot guard a workflow script; run commands with run_command"
	check(t, f.Project, []tc{
		unguardedCall("worker", L, why, why),
		unguardedCall("-", L, why, why), // a lane cwd makes a worker
		unguardedCall("reviewer", P, why, why),
		unguardedCall("lead", P, why, why),
		unguardedCall("integrator", P, why, why),
		unguardedCall("-", P, why, ""), // the owner's own session
		unguardedCall("worker", L, "", "tool run_workflow is one obor cannot guard, and its transport gives no reason"),
	})
	if code, reason := runAs(f.Project, "worker", unguardedCall("worker", L, why, "").input(nil)); code != 2 || reason != why {
		t.Errorf("a worker's unguarded call: %d %q, want a deny with exactly the transport's reason", code, reason)
	}

	if err := project.WriteStopMarker(f.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	check(t, f.Project, []tc{unguardedCall("worker", L, why, ""), unguardedCall("lead", P, why, "")})
}

// A call that starts a subagent whose sessions the transport binds to the agent's (tool_name "subagent", agy's
// invoke_subagent with its root conversation) follows the session role's subagents switch (config.Subagents:
// agents.roles.<role>.subagents, else the default rule): no opinion where it is on, a deny with exactly the
// transport's reason where it is off; a role-less session in the main checkout has no opinion; a role the config
// does not know (no row, and no kit default row) is denied the same way, the switch's default notwithstanding.
// The same tool sent as unguarded (agy's invoke_subagent whose event names no root conversation) stays denied
// where the switch is on.
func TestSubagentCallFollowsTheRolesSubagentsSwitch(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	const offWhy = "the role's subagents switch is off (agents.roles.<role>.subagents): this agent starts no agy subagent"
	const unboundWhy = "agy's hook event names no root conversation (rootConversationId)"
	if cfg := f.Cfg(); cfg.Subagents("worker") || !cfg.Subagents("reviewer") || !cfg.Subagents("ux_buddy") {
		t.Fatalf("precondition: default Subagents(worker)=%v reviewer=%v ux_buddy=%v, want false/true/true",
			cfg.Subagents("worker"), cfg.Subagents("reviewer"), cfg.Subagents("ux_buddy"))
	}
	if _, ok := f.Cfg().Role("ux_buddy"); ok {
		t.Fatalf("precondition: config knows ux_buddy, want a role it does not know")
	}
	check(t, f.Project, []tc{
		subagentCall("worker", L, offWhy, offWhy),                                   // default off: denied
		subagentCall("reviewer", P, offWhy, ""),                                     // default on: no opinion
		subagentCall("-", P, offWhy, ""),                                            // role-less in main: no opinion
		subagentCall("ux_buddy", P, offWhy, offWhy),                                 // unknown role: denied, switch default notwithstanding
		subagentCall("advisor", P, offWhy, ""),                                      // a kit default row: known, default on
		unguardedToolCall("reviewer", P, "invoke_subagent", unboundWhy, unboundWhy), // unbound: denied, switch on
	})
	if code, reason := runAs(f.Project, "worker", subagentCall("worker", L, offWhy, "").input(nil)); code != 2 || reason != offWhy {
		t.Errorf("a worker's subagent call, switch off: %d %q, want a deny with exactly the transport's reason", code, reason)
	}
	f.Config(testkit.Set("rules.protected_files", `["src/core/types.ts"]`),
		testkit.Set("agents.roles.worker", `{"subagents":true}`),
		testkit.Set("agents.roles.reviewer", `{"subagents":false}`))
	if cfg := f.Cfg(); !cfg.Subagents("worker") || cfg.Subagents("reviewer") {
		t.Fatalf("precondition: configured Subagents(worker)=%v reviewer=%v, want true/false",
			cfg.Subagents("worker"), cfg.Subagents("reviewer"))
	}
	check(t, f.Project, []tc{
		subagentCall("worker", L, offWhy, ""),                                                // configured on: no opinion
		subagentCall("reviewer", P, offWhy, offWhy),                                          // configured off: denied
		unguardedToolCall("worker", L, "invoke_subagent", unboundWhy, unboundWhy),            // unbound: denied, switch on
		unguardedCall("worker", L, "obor cannot guard a workflow script", "workflow script"), // switch on: still denied
	})
}

// A write naming no file and a Bash call with no command are denied for every session, the owner's own too, naming
// the missing argument; the same call with its argument is allowed (the precondition: the deny is the empty one's).
func TestEmptyArgumentsDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	check(t, f.Project, []tc{
		edit("-", P, "Write", P+"/notes.md", ""),
		edit("lead", P, "Edit", P+"/notes.md", ""),
		bash("-", P, "ls", ""),
		bash("lead", P, "ls", ""),
	})
	for _, who := range []string{"-", "lead", "worker", "reviewer"} {
		cwd := P
		if who == "worker" {
			cwd = L
		}
		check(t, f.Project, []tc{
			edit(who, cwd, "Write", "", "a Write call naming no file (tool_input.file_path is empty)"),
			edit(who, cwd, "Edit", "", "an Edit call naming no file (tool_input.file_path is empty)"),
			edit(who, cwd, "MultiEdit", "", "(tool_input.file_path is empty)"),
			edit(who, cwd, "NotebookEdit", "", "a NotebookEdit call naming no file (tool_input.notebook_path is empty)"),
			bash(who, cwd, "", "a Bash call with no command (tool_input.command is empty)"),
			bash(who, cwd, "  \n", "a Bash call with no command (tool_input.command is empty)"),
		})
	}
}
