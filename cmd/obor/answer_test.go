package main

import (
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// obor answer <agent> <key>… [--text "<t>"] is one answer request to obor serve: the envelope's agent is the target,
// the keys in order, the text, source cli as the owner; serve's reply is printed. A usage error sends nothing.
func TestAnswerRequest(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	home, serve := startFakeServe(t, p.Root, wire.Status{}, "ANSWERED pj-lead (down, 4, a text of 6 bytes, enter)", "")
	env := []string{"OBOR_STATE_HOME=" + home}
	for _, args := range [][]string{{"answer"}, {"answer", "pj-lead"}, {"answer", "pj-lead", "--text"},
		{"answer", "pj-lead", "--text", " "}, {"answer", "pj-lead", "1", "--force"}} {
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

// obor answer <agent> choose <digit> | text "<t>" | next | back | submit [--step <n>] | go <step> is one answer request
// per action: the target, the action with its digit, text or step (go's to walk to, --step the one an action is meant
// for) and no keys, source cli; serve's reply is printed. A malformed action is a usage error that sends nothing.
func TestAnswerActionRequest(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	home, serve := startFakeServe(t, p.Root, wire.Status{}, "ANSWERED pj-lead (next: 1 keys)", "")
	env := []string{"OBOR_STATE_HOME=" + home}
	for _, args := range [][]string{{"answer", "pj-lead", "choose"}, {"answer", "pj-lead", "choose", "0"},
		{"answer", "pj-lead", "choose", "two"}, {"answer", "pj-lead", "text"}, {"answer", "pj-lead", "text", " "},
		{"answer", "pj-lead", "next", "1"}, {"answer", "pj-lead", "submit", "--force"}, {"answer", "pj-lead", "go"},
		{"answer", "pj-lead", "go", "0"}, {"answer", "pj-lead", "go", "two"}, {"answer", "pj-lead", "next", "--step", "0"},
		{"answer", "pj-lead", "go", "2", "--step", "1"}, {"answer", "pj-lead", "choose", "--step", "1"}} {
		if rc, stdout, _ := run(t, p.Root, env, args...); rc != 1 || !strings.HasPrefix(stdout, "FAIL usage: obor answer") {
			t.Errorf("obor %q: exit %d, %q; want 1, FAIL usage", args, rc, stdout)
		}
	}
	if _, n := serve.requests(); n != 0 {
		t.Fatalf("a refused command sent %d requests", n)
	}
	for i, c := range []struct {
		args         []string
		action, text string
		digit, step  int
	}{
		{[]string{"choose", "2"}, "choose", "", 2, 0},
		{[]string{"text", "Kiwi pie"}, "text", "Kiwi pie", 0, 0},
		{[]string{"next"}, "next", "", 0, 0},
		{[]string{"back"}, "back", "", 0, 0},
		{[]string{"submit"}, "submit", "", 0, 0},
		{[]string{"go", "2"}, "go", "", 0, 2},
		{[]string{"choose", "2", "--step", "1"}, "choose", "", 2, 1},
		{[]string{"next", "--step", "2"}, "next", "", 0, 2},
	} {
		rc, stdout, _ := run(t, p.Root, env, append([]string{"answer", "pj-lead"}, c.args...)...)
		if rc != 0 || stdout != "ANSWERED pj-lead (next: 1 keys)\n" {
			t.Fatalf("obor answer pj-lead %q: exit %d, %q; want serve's reply", c.args, rc, stdout)
		}
		calls, _ := serve.requests()
		if len(calls) != i+1 || serve.sentMethods()[i] != wire.MethodAnswer {
			t.Fatalf("requests %+v (methods %q), want one answer more", calls, serve.sentMethods())
		}
		if got := calls[i]; got.Agent != "pj-lead" || got.Action != c.action || got.Digit != c.digit ||
			got.Step != c.step || got.Text != c.text || len(got.Keys) != 0 || got.Source != wire.PromptCLI ||
			got.Role != "" || got.CallID == "" {
			t.Errorf("obor answer pj-lead %q: request %+v, want action %s, digit %d, step %d, text %q, no keys, "+
				"source cli", c.args, got, c.action, c.digit, c.step, c.text)
		}
	}
}
