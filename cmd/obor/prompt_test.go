package main

import (
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// obor prompt <agent> "<text>" is one owner_prompt request to obor serve from the owner (no role), source cli, the
// agent and the text as given; serve's reply is printed. A usage error sends nothing; serve's refusal is FAIL with its
// prose.
func TestPromptRequest(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	home, serve := startFakeServe(t, p.Root, wire.Status{}, "PROMPTED pj-lead (typed into pane w1:p1)", "")
	env := []string{"OBOR_STATE_HOME=" + home}
	for _, args := range [][]string{{"prompt"}, {"prompt", "pj-lead"}, {"prompt", "pj-lead", " "},
		{"prompt", " ", "hi"}, {"prompt", "pj-lead", "a", "b"}, {"prompt", "pj-lead", "hi", "--clear", "x"}} {
		if rc, stdout, _ := run(t, p.Root, env, args...); rc != 1 || !strings.HasPrefix(stdout, "FAIL usage: obor prompt") {
			t.Errorf("obor %q: exit %d, %q; want 1, FAIL usage", args, rc, stdout)
		}
	}
	if _, n := serve.requests(); n != 0 {
		t.Fatalf("a refused command sent %d requests", n)
	}
	const text = "look at the failing test\nthen tell me"
	if rc, stdout, _ := run(t, p.Root, env, "prompt", "pj-lead", text); rc != 0 ||
		stdout != "PROMPTED pj-lead (typed into pane w1:p1)\n" {
		t.Errorf("obor prompt: exit %d, %q", rc, stdout)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 || serve.sentMethods()[0] != wire.MethodOwnerPrompt {
		t.Fatalf("requests %+v (methods %q), want one owner_prompt", calls, serve.sentMethods())
	}
	if c := calls[0]; c.To != "pj-lead" || c.Note != text || c.Source != wire.PromptCLI || c.Role != "" ||
		c.Agent != "" || c.Root != p.Root || c.CallID == "" || c.Clear {
		t.Errorf("request %+v, want to pj-lead, the text, source cli, the owner's envelope, no clear", c)
	}
	// --clear is the request's clear: the owner replaces the input line first.
	if rc, stdout, _ := run(t, p.Root, env, "prompt", "pj-lead", "replace it", "--clear"); rc != 0 ||
		stdout != "PROMPTED pj-lead (typed into pane w1:p1)\n" {
		t.Errorf("obor prompt --clear: exit %d, %q", rc, stdout)
	}
	calls, _ = serve.requests()
	if len(calls) != 2 || calls[1].Note != "replace it" || !calls[1].Clear || calls[1].Source != wire.PromptCLI {
		t.Errorf("requests %+v, want the second one the text with clear", calls)
	}

	const why = "prompt: pj-l-01 is lane L-01's worker on T-1: an owner prompt goes to the lead, a role agent or a drive agent"
	home2, refusing := startFakeServe(t, p.Root, wire.Status{}, "", why)
	if rc, stdout, _ := run(t, p.Root, []string{"OBOR_STATE_HOME=" + home2}, "prompt", "pj-l-01", "hi"); rc != 1 ||
		stdout != "FAIL "+why+"\n" {
		t.Errorf("serve's refusal: exit %d, %q; want FAIL with its prose", rc, stdout)
	}
	refusing.stop()
}
