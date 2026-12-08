package main

import (
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// obor answer <agent> <key>… [--text "<t>"] is one answer request to obor serve: the envelope's agent is the target,
// the keys in order, the text, source cli as the owner; serve's reply is printed. A usage error sends nothing: a flag
// other than --text (--step among them) is one.
func TestAnswerRequest(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	home, serve := startFakeServe(t, p.Root, wire.Status{}, "ANSWERED pj-lead (down, 4, a text of 6 bytes, enter)", "")
	env := []string{"OBOR_STATE_HOME=" + home}
	for _, args := range [][]string{{"answer"}, {"answer", "pj-lead"}, {"answer", "pj-lead", "--text"},
		{"answer", "pj-lead", "--text", " "}, {"answer", "pj-lead", "1", "--force"},
		{"answer", "pj-lead", "next", "--step", "2"}} {
		if rc, stdout, _ := run(t, p.Root, env, args...); rc != 1 || !strings.HasPrefix(stdout, "FAIL usage: obor answer") {
			t.Errorf("obor %q: exit %d, %q; want 1, FAIL usage", args, rc, stdout)
		}
	}
	if _, n := serve.requests(); n != 0 {
		t.Fatalf("a refused command sent %d requests", n)
	}
	rc, stdout, _ := run(t, p.Root, env, "answer", "pj-lead", "down", "4", "--text", "Purple")
	if rc != 0 || stdout != "ANSWERED pj-lead (down, 4, a text of 6 bytes, enter)\n" {
		t.Fatalf("obor answer: exit %d, %q", rc, stdout)
	}
	calls, _ := serve.requests()
	if len(calls) != 1 || serve.sentMethods()[0] != wire.MethodAnswer {
		t.Fatalf("requests %+v (methods %q), want one answer", calls, serve.sentMethods())
	}
	if c := calls[0]; c.Agent != "pj-lead" || strings.Join(c.Keys, ",") != "down,4" || c.Text != "Purple" ||
		c.Source != wire.PromptCLI || c.Role != "" || c.Root != p.Root || c.CallID == "" {
		t.Errorf("request %+v, want the target pj-lead, keys down,4, the text, source cli, the owner's envelope", c)
	}
}
