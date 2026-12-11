package guard

import "testing"

// `agy agentapi new-conversation` starts a conversation no obor hook ever sees — an unguarded agent, the same
// class as run_workflow — so the guard's shell rule denies it to every agent with a role, any kind (the agy binary
// or $ANTIGRAVITY_AGENTAPI_EXE, any path, flags before the pair allowed, in a pipeline or an && chain too).
// `agentapi send-message` (obor's own delivery) and the other agentapi verbs pass, and a role-less session in the
// main checkout (the owner's own) has no opinion.
const agentapiWhy = "agy agentapi new-conversation starts a conversation obor's hooks never see; obor agents do not run it"

func TestAgentapiNewConversationDenied(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	check(t, f.Project, []tc{
		bash("lead", P, "agy agentapi new-conversation x", agentapiWhy),
		bash("worker", L, "agy agentapi new-conversation x", agentapiWhy),
		bash("reviewer", P, "agy agentapi new-conversation x", agentapiWhy),
		bash("lead", P, "/opt/x/agy agentapi new-conversation", agentapiWhy),
		bash("lead", P, `"$ANTIGRAVITY_AGENTAPI_EXE" agentapi new-conversation`, agentapiWhy),
		bash("lead", P, "cd a && agy agentapi new-conversation", agentapiWhy),
		bash("lead", P, "agy --model x agentapi new-conversation hi", agentapiWhy),
		bash("lead", P, "echo x | agy agentapi new-conversation", agentapiWhy),
		bash("lead", P, "./agentapi new-conversation x", agentapiWhy),
		bash("worker", L, "timeout 60 agy agentapi new-conversation x", agentapiWhy),
		bash("lead", P, "env agentapi new-conversation x", agentapiWhy), // the pair denies whatever the program: no program name is matched
		bash("worker", L, "./my-agy-wrapper agentapi new-conversation x", agentapiWhy),
		bash("lead", P, "agentapi send-message conv-1 hi", ""),
		bash("lead", P, "agy agentapi send-message conv-1 hi", ""),
		bash("worker", L, "agy agentapi send-message conv-1 hi", ""),
		bash("lead", P, "agy agentapi get-conversation-metadata conv-1", ""),
		bash("lead", P, `echo "agy agentapi new-conversation"`, ""),
		bash("-", P, "agy agentapi new-conversation x", ""),
	})
	// With the variable in the guard's environment the exe word expands to its path (basename agentapi).
	check(t, f.Project, []tc{
		bash("lead", P, `"$ANTIGRAVITY_AGENTAPI_EXE" agentapi new-conversation`, agentapiWhy),
		bash("lead", P, `"$ANTIGRAVITY_AGENTAPI_EXE" agentapi send-message conv-1 hi`, ""),
	}, "ANTIGRAVITY_AGENTAPI_EXE=/h/.gemini/antigravity-cli/bin/agentapi")
}
