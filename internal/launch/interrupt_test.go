package launch_test

import (
	"bytes"
	"context"
	"testing"
)

// An interrupt is stop's first half alone: the kind's keys, each on its own send, and nothing else — no quit, no wait,
// and no after_escape clear (the input stays as the kind leaves it).
func TestInterruptSendsTheKindsKeysAndNoQuit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind  string
		keys  []string
		after []string
		input string // what the kind leaves in the input after the keys
	}{
		{"opencode", []string{"esc", "esc"}, nil, ""},
		{"claude", []string{"esc"}, []string{"ctrl+c"}, "(the interrupted prompt)"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			x := setup(t)
			x.agent("w1:p3", "pj-l-01", c.kind, "working")
			var out bytes.Buffer
			line, err := x.launcher(&out).Interrupt(context.Background(), "pj-l-01", "w1:p3", c.kind)
			if err != nil {
				t.Fatalf("interrupt: %v (%s)", err, out.String())
			}
			want := "INTERRUPTED pj-l-01 (pane w1:p3)"
			if line != want {
				t.Errorf("line = %q, want %q", line, want)
			}
			// Precondition: the kind's recipe is the one this row asserts.
			got := x.calls("SendKeys")
			if len(got) != len(c.keys) {
				t.Fatalf("SendKeys calls %v, want %d", got, len(c.keys))
			}
			for i, k := range c.keys {
				if want := "SendKeys keys=[" + k + "] pane=w1:p3"; got[i] != want {
					t.Errorf("call %d = %q, want %q", i, got[i], want)
				}
			}
			for _, k := range c.after {
				if n := len(x.calls("SendKeys keys=[" + k + "]")); n != 0 {
					t.Errorf("%s was sent %d times: after_escape belongs to the stop's quit, not the interrupt", k, n)
				}
			}
			if n := len(x.calls("Write")); n != 0 {
				t.Errorf("%d writes: an interrupt quits nothing", n)
			}
			if n := len(x.calls("WaitStatus")); n != 0 {
				t.Errorf("%d waits: an interrupt waits for nothing", n)
			}
			if got := x.f.At("w1:p3").Input; got != c.input {
				t.Errorf("the input holds %q after the interrupt, want %q: what the kind leaves is not cleared", got, c.input)
			}
		})
	}
}
