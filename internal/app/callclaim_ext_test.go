package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// answer is one request's reply or refusal.
type answer struct {
	reply string
	err   error
}

// retryInFlight sends first in a goroutine, waits until the terminal holds its send (sent: the send began), then sends
// again (retry, the same call id) while it is held: both answers, the first's then the retry's.
func retryInFlight(t *testing.T, sent func() bool, first, retry func() (string, error)) (answer, answer) {
	t.Helper()
	done := make(chan answer, 1)
	go func() {
		reply, err := first()
		done <- answer{reply, err}
	}()
	time.Sleep(time.Second) // the bubble's clock: the first request runs until its send is held
	if !sent() {
		t.Fatal("precondition: the first request's send did not begin")
	}
	select {
	case a := <-done:
		t.Fatalf("precondition: the first request answered before its retry: %q, %v", a.reply, a.err)
	default:
	}
	reply, err := retry()
	return <-done, answer{reply, err}
}

// ownerPromptRetryJoins: an owner prompt from source retried with its call id while the terminal holds the first send
// (3 s, under the caller's 5 s wait) types the text once, both callers get the same reply, and one fact records it.
func ownerPromptRetryJoins(t *testing.T, source string) {
	bubble(t, func(t *testing.T) {
		r := promptRigWithControl(t, "on")
		r.tt.SetPromptDelay(3 * time.Second)
		const pane, text = "w1:p5", "look at the failing test"
		ask := func() (string, error) {
			return r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: "o1"}, To: "pj-lead",
				Text: text, Source: source})
		}
		if n := len(r.typedInto(pane)); n != 0 {
			t.Fatalf("precondition: %d prompts typed into %s before the owner's", n, pane)
		}
		first, retry := retryInFlight(t, func() bool { return len(r.typedInto(pane)) == 1 }, ask, ask)
		const want = "PROMPTED pj-lead (typed into pane w1:p5)"
		if first.err != nil || first.reply != want {
			t.Fatalf("the first request: %q, %v; want %q", first.reply, first.err, want)
		}
		if retry.err != nil || retry.reply != want {
			t.Errorf("the retry in flight: %q, %v; want the first's reply %q", retry.reply, retry.err, want)
		}
		if typed := r.typedInto(pane); len(typed) != 1 || typed[0].Text != text {
			t.Errorf("typed into %s: %+v; want the text once", pane, typed)
		}
		if facts := r.ownerPrompts(); len(facts) != 1 || facts[0].Call != "o1" || facts[0].Source != source {
			t.Errorf("owner.prompt facts %+v; want one, call o1, source %s", facts, source)
		}
	})
}

// obor web's prompt retried while its first send is held is typed once; both get its reply; one fact.
func TestOwnerPromptWebRetryInFlightJoinsTheFirst(t *testing.T) {
	t.Parallel()
	ownerPromptRetryJoins(t, wire.PromptWeb)
}

// obor prompt's (the CLI's) retried while its first send is held is typed once; both get its reply; one fact.
func TestOwnerPromptCLIRetryInFlightJoinsTheFirst(t *testing.T) {
	t.Parallel()
	ownerPromptRetryJoins(t, wire.PromptCLI)
}

// A first owner prompt the terminal refuses (held 3 s, then an error before any key) refuses its retry in flight with
// the same refusal, and releases the call id's claim: a retry after it is decided afresh, typed and recorded.
func TestOwnerPromptRefusedFirstReleasesTheClaim(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		const pane = "w1:p5"
		refuse := true
		r.tt.Before(func(c testkit.Call) error {
			if c.Op == testkit.OpPrompt && refuse {
				time.Sleep(3 * time.Second)
				return &testkit.TermError{Msg: "the pane's input is busy"}
			}
			return nil
		})
		ask := func() (string, error) { return r.ownerPrompt("o1", "pj-lead", "hi") }
		first, retry := retryInFlight(t, func() bool { return len(r.typedInto(pane)) == 1 }, ask, ask)
		if first.err == nil {
			t.Fatalf("the first request: %q; want refused", first.reply)
		}
		if retry.err == nil || retry.err.Error() != first.err.Error() {
			t.Errorf("the retry in flight: %q, %v; want the first's refusal %v", retry.reply, retry.err, first.err)
		}
		if n := len(r.typedInto(pane)); n != 1 {
			t.Errorf("%d sends to %s; want one, the first's", n, pane)
		}
		if facts := r.ownerPrompts(); len(facts) != 0 {
			t.Fatalf("owner.prompt facts %+v after the refusal; want none", facts)
		}
		refuse = false // read by the next send only: no send runs now
		const want = "PROMPTED pj-lead (typed into pane w1:p5)"
		if reply, err := ask(); err != nil || reply != want {
			t.Fatalf("a retry after the refusal: %q, %v; want decided afresh, %q", reply, err, want)
		}
		if n := len(r.typedInto(pane)); n != 2 {
			t.Errorf("%d sends to %s; want two, the refused one and the retry's", n, pane)
		}
		if facts := r.ownerPrompts(); len(facts) != 1 || facts[0].Call != "o1" {
			t.Errorf("owner.prompt facts %+v; want one, call o1", facts)
		}
	})
}

// An interrupt retried with its call id while the launcher holds the first's keys (3 s) sends the keys once: both
// callers get the first's line, one fact records it; another call id's interrupt after it sends them again.
func TestInterruptRetryInFlightSendsTheKeysOnce(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, func(r *loopRig) {
			r.agents.OnInterrupt = func(context.Context, string, string, string) error {
				time.Sleep(3 * time.Second)
				return nil
			}
		})
		const pane = "w1:p5"
		keys := func() int { // the launcher's interrupts of pj-lead in its pane: one per keys sent
			n := 0
			for _, e := range r.agents.Events() {
				if strings.HasPrefix(e, "interrupt pj-lead "+pane+" ") {
					n++
				}
			}
			return n
		}
		interrupt := func(call string) func() (string, error) {
			return func() (string, error) {
				return r.ask(&wire.InterruptReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-lead", CallID: call},
					Source: wire.PromptCLI})
			}
		}
		if n := keys(); n != 0 {
			t.Fatalf("precondition: %d keys sent to %s before the interrupt", n, pane)
		}
		first, retry := retryInFlight(t, func() bool { return keys() >= 1 }, interrupt("x1"), interrupt("x1"))
		const want = "INTERRUPTED pj-lead (pane w1:p5)"
		if first.err != nil || first.reply != want {
			t.Fatalf("the first interrupt: %q, %v; want %q", first.reply, first.err, want)
		}
		if retry.err != nil || retry.reply != want {
			t.Errorf("the retry in flight: %q, %v; want the first's line %q", retry.reply, retry.err, want)
		}
		if n := keys(); n != 1 {
			t.Errorf("keys sent to %s %d times for x1 and its retry; want once", pane, n)
		}
		if facts := interruptFacts(r); len(facts) != 1 || facts[0].Call != "x1" {
			t.Errorf("interrupted facts %+v; want one, call x1", facts)
		}
		if reply, err := interrupt("x2")(); err != nil || reply != want {
			t.Fatalf("another call id's interrupt: %q, %v; want %q", reply, err, want)
		}
		if n := keys(); n != 2 {
			t.Errorf("keys sent to %s %d times after x2; want twice, x1's and x2's", pane, n)
		}
	})
}

// interruptFacts is the log's interrupted facts' data.
func interruptFacts(r *loopRig) []event.Interrupted {
	var out []event.Interrupted
	for _, rec := range r.records() {
		if rec.Kind == event.KindFact && rec.Step == event.StepInterrupted {
			var d event.Interrupted
			_ = json.Unmarshal(rec.Data, &d)
			out = append(out, d)
		}
	}
	return out
}
