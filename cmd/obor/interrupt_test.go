package main

import (
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// obor interrupt's argument check ends before the command reads its directory or sends a request.
func TestInterruptArguments(t *testing.T) {
	for _, args := range [][]string{{}, {"a", "b"}, {""}} {
		if rc, stdout := callCmd(t, interruptCmd, args...); rc != 1 || !strings.HasPrefix(stdout, "FAIL usage: obor interrupt") {
			t.Errorf("interrupt %q: exit %d, %q; want 1, FAIL usage", args, rc, stdout)
		}
	}
}

// obor interrupt <agent> is one interrupt request to obor serve: the envelope's agent is the target, the source is cli,
// and serve's reply is printed.
func TestInterruptRequest(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	home, serve := startFakeServe(t, p.Root, wire.Status{}, "INTERRUPTED pj-l-01 (pane w1:p1)", "")
	rc, stdout, _ := run(t, p.Root, []string{"OBOR_STATE_HOME=" + home}, "interrupt", "pj-l-01")
	if rc != 0 || stdout != "INTERRUPTED pj-l-01 (pane w1:p1)\n" {
		t.Fatalf("interrupt: exit %d, %q", rc, stdout)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 || serve.sentMethods()[0] != wire.MethodInterrupt {
		t.Fatalf("requests %v, want one %s", calls, wire.MethodInterrupt)
	}
	if c := calls[0]; c.Agent != "pj-l-01" || c.Source != "cli" || c.Role != "" || c.Root != p.Root || c.CallID == "" {
		t.Errorf("interrupt request %+v, want the target pj-l-01 from cli as the owner", c)
	}
}
