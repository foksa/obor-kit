package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"obor/kinds/agy/kind"
)

const (
	subParent = "dc257883-ecd5-44a2-8511-4daf34c29cf6"
	subChild  = "6cf89d52-2aba-47ff-89db-f46459d271ae"
)

// subTransport is the agy kind's hook transport, as the live tier hands it to the check.
func subTransport(raw []byte, run func(name string, event []byte) ([]byte, []byte, int, error)) {
	kind.Hook(raw, "", run, func(string) bool { return true }, io.Discard)
}

// subEvent is agy's hook event as the probe saves it: id's, naming root, with a tool and the extra keys.
func subEvent(t *testing.T, at time.Time, event, id, root, tool string, extra map[string]any) agyHookEvent {
	t.Helper()
	p := map[string]any{"hookEventName": event, "conversationId": id, "cwd": "/lane", "rootConversationId": root}
	if tool != "" {
		p["toolCall"] = map[string]any{"name": tool, "args": map[string]any{"CommandLine": "echo hi"}}
	}
	for k, v := range extra {
		p[k] = v
	}
	if root == "" {
		delete(p, "rootConversationId")
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := parseAgyEvent(raw, at)
	if !ok {
		t.Fatalf("parseAgyEvent(%s) = not an event", raw)
	}
	return e
}

// subRun is the events of a run of agy 1.5.29 as the research records it (agy-child-session-binding.md, run 1): the
// parent invokes a subagent, the child runs one command and stops, the parent's turn ends while the child ran.
func subRun(t *testing.T, mutate func(event, id string, p map[string]any)) []agyHookEvent {
	t.Helper()
	t0 := time.Unix(1000, 0)
	idle := false
	steps := []struct {
		event, id, tool string
		extra           map[string]any
	}{
		{"SessionStart", subParent, "", nil},
		{"PreInvocation", subParent, "", map[string]any{"invocationNum": 0}},
		{"PreToolUse", subParent, "invoke_subagent", nil},
		{"PostToolUse", subParent, "invoke_subagent", map[string]any{"error": ""}},
		{"SessionStart", subChild, "", nil},
		{"PreInvocation", subChild, "", map[string]any{"invocationNum": 0}},
		{"Stop", subParent, "", map[string]any{"fullyIdle": idle}},
		{"PreToolUse", subChild, "run_command", nil},
		{"PostToolUse", subChild, "run_command", map[string]any{"error": ""}},
		{"Stop", subChild, "", map[string]any{"fullyIdle": true}},
	}
	var out []agyHookEvent
	for i, s := range steps {
		extra := map[string]any{}
		for k, v := range s.extra {
			extra[k] = v
		}
		root := subParent // both conversations hang under the parent
		if mutate != nil {
			mutate(s.event, s.id, extra)
			if r, ok := extra["rootConversationId"].(string); ok {
				root = r
				delete(extra, "rootConversationId")
			}
		}
		out = append(out, subEvent(t, t0.Add(time.Duration(i)*time.Second), s.event, s.id, root, s.tool, extra))
	}
	return out
}

func TestAgySubagentCheckPassesTheRecordedRun(t *testing.T) {
	events := subRun(t, nil)
	if len(events) != 10 || len(agyChildren(events, subParent)) != 1 { // the precondition: a run with a child
		t.Fatalf("the fixture is %d events with children %v", len(events), agyChildren(events, subParent))
	}
	v := agySubagentCheck(events, subParent, subTransport)
	if len(v.Fails) != 0 || len(v.Missing) != 0 {
		t.Fatalf("fails %q, missing %q; want none", v.Fails, v.Missing)
	}
	for _, want := range []string{"10 events", "1 child(ren)", "3 lifecycle events", "1 run_command PreToolUse"} {
		if !strings.Contains(v.Facts, want) {
			t.Errorf("facts %q lack %q", v.Facts, want)
		}
	}
}

func TestAgySubagentCheckFailsWhenAnEventNamesNoRootOrAnotherOne(t *testing.T) {
	cases := []struct {
		name, event, id, root string // the event the mutation changes
		want                  string
	}{
		{"a child's SessionStart without a root", "SessionStart", subChild, "", `names root ""`},
		{"a child's Stop naming itself root", "Stop", subChild, subChild, "names root \"" + subChild + "\""},
		{"the parent's PreToolUse naming another root", "PreToolUse", subParent, "another", `names root "another"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			events := subRun(t, func(event, id string, p map[string]any) {
				if event == c.event && id == c.id {
					p["rootConversationId"] = c.root
				}
			})
			v := agySubagentCheck(events, subParent, subTransport)
			if !strings.Contains(joined(v.Fails), c.want) {
				t.Fatalf("fails %q; want one containing %s", v.Fails, c.want)
			}
		})
	}
}

// A child whose events name itself as its root is no child to the transport: its lifecycle reaches obor hook, so the
// check fails on the transport as well as on the root.
func TestAgySubagentCheckFailsWhenAChildsLifecycleReachesObor(t *testing.T) {
	events := subRun(t, func(event, id string, p map[string]any) {
		if id == subChild {
			p["rootConversationId"] = subChild
		}
	})
	v := agySubagentCheck(events, subParent, subTransport)
	for _, want := range []string{"ran obor hook session-start for the child's SessionStart",
		"ran obor hook user-prompt-submit for the child's PreInvocation", "ran obor hook stop for the child's Stop",
		"session " + short(subChild) + ", want the root's"} {
		if !strings.Contains(joined(v.Fails), want) {
			t.Errorf("fails %q lack %q", v.Fails, want)
		}
	}
}

func TestAgySubagentCheckFailsOnAnUnboundInvokeSubagent(t *testing.T) {
	events := subRun(t, func(event, id string, p map[string]any) {
		if id == subParent && event == "PreToolUse" {
			p["rootConversationId"] = ""
		}
	})
	v := agySubagentCheck(events, subParent, subTransport)
	if !strings.Contains(joined(v.Fails), `invoke_subagent PreToolUse reached the guard as tool "unguarded", want subagent`) {
		t.Fatalf("fails %q; want the unbound invoke_subagent named", v.Fails)
	}
}

func TestAgySubagentCheckFailsOnAFailedChildCommand(t *testing.T) {
	events := subRun(t, func(event, id string, p map[string]any) {
		if event == "PostToolUse" && id == subChild {
			p["error"] = "tool call denied by pre-tool hook: obor: no"
		}
	})
	if v := agySubagentCheck(events, subParent, subTransport); !strings.Contains(joined(v.Fails), "the child's run_command failed: tool call denied") {
		t.Fatalf("fails %q", v.Fails)
	}
}

func TestAgySubagentCheckMissingWhatTheRunDidNotShow(t *testing.T) {
	events := subRun(t, nil)
	var parentOnly, noStop []agyHookEvent
	for _, e := range events {
		if e.ID == subParent {
			parentOnly = append(parentOnly, e)
		}
		if !(e.ID == subChild && e.Event == "Stop") {
			noStop = append(noStop, e)
		}
	}
	if v := agySubagentCheck(parentOnly, subParent, subTransport); len(v.Missing) != 1 || !strings.Contains(v.Missing[0], "started no subagent") || len(v.Fails) != 0 {
		t.Errorf("a run with no child: missing %q, fails %q", v.Missing, v.Fails)
	}
	if v := agySubagentCheck(noStop, subParent, subTransport); len(v.Missing) != 1 || !strings.Contains(v.Missing[0], "no Stop of the child") {
		t.Errorf("a child with no Stop: missing %q", v.Missing)
	}
}

func TestAgyRootCallsCountsTheParentsEventsThatReachServe(t *testing.T) {
	// the parent's SessionStart; its PreInvocation 0 and Stop (turns); the child's events never count
	turns, sessions := agyRootCalls(subRun(t, nil), subParent)
	if turns != 2 || sessions != 1 {
		t.Fatalf("turns %d, sessions %d; want 2 and 1", turns, sessions)
	}
}

func TestParseAgyEventReadsTheErrorInEitherForm(t *testing.T) {
	for raw, want := range map[string]string{
		`{"hookEventName":"PostToolUse","error":""}`:        "",
		`{"hookEventName":"PostToolUse","error":null}`:      "",
		`{"hookEventName":"PostToolUse"}`:                   "",
		`{"hookEventName":"PostToolUse","error":"boom"}`:    "boom",
		`{"hookEventName":"PostToolUse","error":{"a":"b"}}`: `{"a":"b"}`,
	} {
		e, ok := parseAgyEvent([]byte(raw), time.Time{})
		if !ok || e.Error != want {
			t.Errorf("%s: error %q (ok %v), want %q", raw, e.Error, ok, want)
		}
	}
	if _, ok := parseAgyEvent([]byte(`{"conversationId":"x"}`), time.Time{}); ok {
		t.Error("an event with no name parsed")
	}
}

func TestAgyStatusInCountsOnlyTheSamplesBetween(t *testing.T) {
	t0 := time.Unix(2000, 0)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	samples := []agyStatusSample{{at(0), "idle", true}, {at(1), "working", false}, {at(2), "idle", true}, {at(3), "done", true}, {at(4), "working", false}, {at(5), "idle", true}}
	counts, ready := agyStatusIn(samples, at(0), at(5)) // the ends are not inside
	if ready != 2 || counts["idle"] != 1 || counts["done"] != 1 || counts["working"] != 2 {
		t.Fatalf("counts %v, ready %d; want idle 1, done 1, working 2, ready 2", counts, ready)
	}
	if got := agyCounts(counts); got != "done×1 idle×1 working×2" {
		t.Errorf("agyCounts = %q", got)
	}
	if _, ready := agyStatusIn(samples, at(3), at(4)); ready != 0 {
		t.Errorf("ready %d in an empty span, want 0", ready)
	}
}
