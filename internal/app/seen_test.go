package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"obor/internal/app/wire"
)

// sendSeen sends one seen request through the socket's handler, as obor web's call arrives.
func sendSeen(t *testing.T, a *App, root, agent, role, callID string) (string, error) {
	t.Helper()
	call, err := json.Marshal(wire.SeenReq{Envelope: wire.Envelope{Root: root, Agent: agent, Role: role, CallID: callID}})
	if err != nil {
		t.Fatal(err)
	}
	do, ok := a.handlers()[wire.MethodSeen]
	if !ok {
		t.Fatalf("the socket has no %s method", wire.MethodSeen)
	}
	return do(wire.MethodSeen, call)
}

// A seen request round-trips on the socket as wire.SeenReq and is refused without an agent, by a caller with a role,
// and for a root serve does not serve.
func TestSeenRequestRoundTrip(t *testing.T) {
	h := newHarness(t)
	h.connect()
	srv := ServeMem(t, h.a)
	reply, err := srv.Call(t, &wire.SeenReq{Envelope: wire.Envelope{Root: h.root, Agent: "pj-l-01", CallID: "s1"}})
	if err != nil || reply != "SEEN pj-l-01" {
		t.Errorf("seen = %q, %v; want SEEN pj-l-01", reply, err)
	}
	for _, c := range []struct{ name, root, agent, role, want string }{
		{"no agent", h.root, "", "", "seen: the agent is required"},
		{"a role", h.root, "pj-l-01", "worker", "seen: obor web reports an agent seen, not role worker's"},
		{"another root", "/elsewhere", "pj-l-01", "", "seen: no served project at /elsewhere"},
	} {
		t.Run(c.name, func(t *testing.T) {
			reply, err := sendSeen(t, h.a, c.root, c.agent, c.role, "c-"+c.name)
			if err == nil || reply != "" || !strings.Contains(err.Error(), c.want) {
				t.Errorf("seen = %q, %v; want error %q", reply, err, c.want)
			}
		})
	}
}

// A seen report makes the owner look at that agent's pane for 15 s: 10 s ago looking, 20 s ago not, and another
// agent's seen says nothing about this one. Seen alone is enough with no terminal or Mac read, and the terminal rule
// still looks when the report is stale.
func TestSeenLooking(t *testing.T) {
	const worker = "pj-l-01"
	for _, c := range []struct {
		name, seenAgent string
		ago             time.Duration
		terminal        func(context.Context, string) bool
		want            bool
	}{
		{"seen 10 s ago: looking", worker, 10 * time.Second, nil, true},
		{"seen 20 s ago: not looking", worker, 20 * time.Second, nil, false},
		{"another agent's seen: not looking", "pj-lead", 10 * time.Second, nil, false},
		{"seen 10 s ago with the terminal rule false: still looking", worker, 10 * time.Second,
			func(context.Context, string) bool { return false }, true},
		{"seen 20 s ago with the terminal rule true: looking", worker, 20 * time.Second,
			func(context.Context, string) bool { return true }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.connect()
			if reply, err := sendSeen(t, h.a, h.root, c.seenAgent, "", "s1"); err != nil || reply != "SEEN "+c.seenAgent {
				t.Fatalf("seen for %s = %q, %v; want SEEN %s", c.seenAgent, reply, err, c.seenAgent)
			}
			h.now = h.now.Add(c.ago)
			fx := withCfg(h.root, &Loop{Looking: c.terminal})
			if got := h.a.looking(context.Background(), fx, worker, "w1:p1", map[string]bool{}); got != c.want {
				t.Errorf("looking at %s = %v, want %v (seen for %s %s ago)", worker, got, c.want, c.seenAgent, c.ago)
			}
		})
	}
}
