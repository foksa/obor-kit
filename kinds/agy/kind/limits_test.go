package kind

import (
	"testing"
	"time"

	"obor/internal/agents/plugin"
)

// Each handler's own limit sits under the protocol timeout of the call that runs it: a slow agy fails the handler, whose
// error names what ran, before the transport gives up on the call.
func TestHandlerLimitsUnderCallTimeouts(t *testing.T) {
	for _, c := range []struct {
		name, call string
		limit      time.Duration
	}{
		{"agy models", "start", modelsLimit},
		{"agentapi send-message", "deliver", SendLimit},
	} {
		if c.limit <= 0 {
			t.Fatalf("precondition: %s's limit is %s", c.name, c.limit)
		}
		if call := plugin.Timeouts[c.call]; c.limit >= call {
			t.Errorf("%s's limit %s is not under %s's %s call timeout", c.name, c.limit, c.call, call)
		}
	}
}
