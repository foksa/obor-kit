package guard

import (
	"testing"
	"time"

	"obor/internal/project"
	"obor/internal/testkit"
)

// A call a kind's transport cannot hand the guard (tool_name "unguarded", here agy's run_workflow) is denied with
// the transport's reason for every session but a role-less one in the main checkout (the owner's own agent), which
// has no opinion; a reason the transport left empty is denied naming the tool. agy's invoke_subagent gets the same
// deny for every agent with a role (TestInvokeSubagentDeniedWhateverTheRolesSubagentsSwitch). In a stopped project
// the guard never loads: no opinion for anyone.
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

// agy's invoke_subagent goes to the guard as unguarded like run_workflow and swarm, and the guard denies it for
// every agent with a role, whatever the session role's subagents switch says (unset, true or false): obor cannot
// tell a subagent's session from the agent's, so a subagent would take over the agent's session and inbox. A
// role-less session in the main checkout keeps its no opinion.
func TestInvokeSubagentDeniedWhateverTheRolesSubagentsSwitch(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	const subWhy = "obor cannot tell an agy subagent's session from the agent's, so a subagent would take over the agent's session and inbox; the role's subagents switch does not apply on agy yet"
	cases := func() []tc {
		return []tc{
			unguardedToolCall("worker", L, "invoke_subagent", subWhy, subWhy),
			unguardedToolCall("reviewer", P, "invoke_subagent", subWhy, subWhy),
			unguardedToolCall("deep_dive", P, "invoke_subagent", subWhy, subWhy),
			unguardedToolCall("-", P, "invoke_subagent", subWhy, ""), // role-less in main: no opinion
		}
	}
	if cfg := f.Cfg(); cfg.Subagents("worker") || !cfg.Subagents("reviewer") || !cfg.Subagents("deep_dive") {
		t.Fatalf("precondition: unset Subagents(worker)=%v reviewer=%v deep_dive=%v, want false/true/true",
			cfg.Subagents("worker"), cfg.Subagents("reviewer"), cfg.Subagents("deep_dive"))
	}
	check(t, f.Project, cases())
	f.Config(testkit.Set("rules.protected_files", `["src/core/types.ts"]`),
		testkit.Set("agents.roles.worker", `{"subagents":true}`),
		testkit.Set("agents.roles.reviewer", `{"subagents":true}`),
		testkit.Set("agents.roles.deep_dive", `{"subagents":true}`))
	if cfg := f.Cfg(); !cfg.Subagents("worker") || !cfg.Subagents("reviewer") || !cfg.Subagents("deep_dive") {
		t.Fatalf("precondition: configured Subagents(worker)=%v reviewer=%v deep_dive=%v, want true/true/true",
			cfg.Subagents("worker"), cfg.Subagents("reviewer"), cfg.Subagents("deep_dive"))
	}
	check(t, f.Project, cases())
	f.Config(testkit.Set("rules.protected_files", `["src/core/types.ts"]`),
		testkit.Set("agents.roles.worker", `{"subagents":false}`),
		testkit.Set("agents.roles.reviewer", `{"subagents":false}`),
		testkit.Set("agents.roles.deep_dive", `{"subagents":false}`))
	if cfg := f.Cfg(); cfg.Subagents("worker") || cfg.Subagents("reviewer") || cfg.Subagents("deep_dive") {
		t.Fatalf("precondition: configured Subagents(worker)=%v reviewer=%v deep_dive=%v, want false/false/false",
			cfg.Subagents("worker"), cfg.Subagents("reviewer"), cfg.Subagents("deep_dive"))
	}
	check(t, f.Project, cases())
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
