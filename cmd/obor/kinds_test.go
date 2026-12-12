package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/testkit"
)

// An agy lead's command that records its inbox (obor version) in an environment with agy's address and token but
// no root conversation variable appends the missing-root WARN to the project's serve.log once; the same command
// again appends nothing. The WARN's text is pinned where MissingRootWarn writes it (kinds/agy/kind's
// TestMissingRootWarn); here only the wiring: one line in the log, naming the agent and the variable.
func TestAgyRootWarnIsLoggedOnce(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("agents.models.gem", map[string]any{"kind": "agy", "id": "gemini-3-flash"}),
		testkit.Set("agents.roles.lead", "gem"))
	log := filepath.Join(p.Root, ".obor", "state", "logs", "serve.log")
	warns := func() int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "WARN agy")
	}
	if n := warns(); n != 0 {
		t.Fatalf("precondition: serve.log holds %d WARN agy lines, want none", n)
	}
	env := []string{"OBOR_ROLE=lead", "ANTIGRAVITY_LS_ADDRESS=localhost:5011", "ANTIGRAVITY_CSRF_TOKEN=tok-1",
		"ANTIGRAVITY_CONVERSATION_ID=conv-old", "ANTIGRAVITY_LS_VERSION=cli-1.5.20",
		"ANTIGRAVITY_ROOT_CONVERSATION_ID="}
	if rc, _, stderr := run(t, p.Root, env, "version"); rc != 0 || stderr != "" {
		t.Fatalf("the first command: exit %d, stderr %q; want 0, nothing (the WARN goes to serve.log)", rc, stderr)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the first command: serve.log unreadable: %v; want the WARN appended", err)
	}
	if n := warns(); n != 1 || !strings.Contains(string(b), "pj-lead") ||
		!strings.Contains(string(b), "ANTIGRAVITY_ROOT_CONVERSATION_ID") {
		t.Errorf("after the first command: serve.log %q; want one WARN agy line naming pj-lead and the variable", b)
	}
	if rc, _, stderr := run(t, p.Root, env, "version"); rc != 0 || stderr != "" {
		t.Fatalf("the second command: exit %d, stderr %q; want 0, nothing", rc, stderr)
	}
	if n := warns(); n != 1 {
		t.Errorf("after the second command: serve.log holds %d WARN agy lines, want one", n)
	}
}
