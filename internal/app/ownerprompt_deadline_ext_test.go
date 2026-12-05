package app_test

import (
	"testing"
	"time"

	"obor/internal/app/wire"
	"obor/internal/terminal"
	"obor/internal/testkit"
)

// ownerPromptWait is obor prompt's request by the owner with the caller's own wait: a send held longer than
// MemServe.Call's 5 s is waited for as the caller waits, up to wait.
func (r *loopRig) ownerPromptWait(callID, agent, text string, wait time.Duration) (string, error) {
	c := &wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: callID}, To: agent, Text: text,
		Source: wire.PromptCLI}
	if r.mem != nil {
		return r.mem.CallBound(r.t, wait, c)
	}
	return r.ask(c)
}

// An owner prompt's send may take up to its terminal's bound: one held 65 s (above the old 15 s default, under hc's
// 70 s bound) is waited out and recorded as typed; one past every bound is recorded as typed with the terminal's
// answer, as before.
func TestOwnerPromptWaitsOutASlowSend(t *testing.T) {
	if terminal.HCSendBound != 70*time.Second || terminal.OwnerPromptTimeout() <= terminal.HCSendBound ||
		terminal.OwnerPromptDeadline() <= terminal.OwnerPromptTimeout() {
		t.Fatalf("precondition: hc's send bound %s, serve's owner prompt bound %s, the caller's %s; want the caller's "+
			"the longest and both above every send bound", terminal.HCSendBound, terminal.OwnerPromptTimeout(),
			terminal.OwnerPromptDeadline())
	}
	const pane = "w1:p5"
	for _, c := range []struct {
		name  string
		delay time.Duration
		reply string
	}{
		{"under the bound", 65 * time.Second, "PROMPTED pj-lead (typed into pane w1:p5)"},
		{"past every bound", 85 * time.Second,
			"PROMPTED pj-lead (typed into pane w1:p5; the terminal then answered: context deadline exceeded)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := newLoopRig(t, noCheck(), withConfig(testkit.Set("project.terminal", "hc")))
				r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root))
				r.tick = time.Hour // no tick runs while the send is held
				r.start()
				r.tt.SetPromptDelay(c.delay)
				if reply, err := r.ownerPromptWait("o1", "pj-lead", "hi", terminal.OwnerPromptDeadline()); err != nil || reply != c.reply {
					t.Fatalf("owner prompt with a %s send: %q, %v; want %q", c.delay, reply, err, c.reply)
				}
				if typed := r.typedInto(pane); len(typed) != 1 || typed[0].Text != "hi" {
					t.Errorf("typed into %s: %+v; want the text once", pane, typed)
				}
				facts := r.ownerPrompts()
				if len(facts) != 1 {
					t.Fatalf("owner.prompt facts %+v; want one", facts)
				}
				if f := facts[0]; f.To != "pj-lead" || f.Pane != pane || f.Source != wire.PromptCLI || f.Call != "o1" ||
					f.Reply != c.reply {
					t.Errorf("owner.prompt fact %+v; want to pj-lead, pane %s, source cli, call o1, reply %q", f, pane,
						c.reply)
				}
			})
		})
	}
}
