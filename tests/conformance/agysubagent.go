package main

// The agy subagent row's pure half (AG-L22, live_agy.go): the hook events agy handed the root probe, read back and
// judged. This file carries no build tag, so its test runs in `go test ./...`.

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// agyHookEvent is one hook event of agy's the root probe saved: its name, conversation, root conversation and (for a
// tool event) tool, the PreInvocation's invocation number, a Stop's fullyIdle, a PostToolUse's error, when the probe
// saved it (the file's mtime) and the payload itself.
type agyHookEvent struct {
	Event         string
	ID, Root      string
	Tool          string
	InvocationNum int
	FullyIdle     *bool
	Error         string
	At            time.Time
	Raw           []byte
}

// parseAgyEvent is the event raw (agy's payload) saved at at; ok false when it is no JSON object.
func parseAgyEvent(raw []byte, at time.Time) (agyHookEvent, bool) {
	var p struct {
		Event         string          `json:"hookEventName"`
		ID            string          `json:"conversationId"`
		Root          string          `json:"rootConversationId"`
		InvocationNum int             `json:"invocationNum"`
		FullyIdle     *bool           `json:"fullyIdle"`
		Error         json.RawMessage `json:"error"`
		ToolCall      struct {
			Name string `json:"name"`
		} `json:"toolCall"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Event == "" {
		return agyHookEvent{}, false
	}
	failure := ""
	var text string
	switch s := strings.TrimSpace(string(p.Error)); {
	case json.Unmarshal(p.Error, &text) == nil:
		failure = text
	case s != "" && s != "null":
		failure = s
	}
	return agyHookEvent{Event: p.Event, ID: p.ID, Root: p.Root, Tool: p.ToolCall.Name, InvocationNum: p.InvocationNum,
		FullyIdle: p.FullyIdle, Error: failure, At: at, Raw: raw}, true
}

// agyOf is the events of conversation id, in order; with event, those named so.
func agyOf(events []agyHookEvent, id, event string) []agyHookEvent {
	var out []agyHookEvent
	for _, e := range events {
		if e.ID == id && (event == "" || e.Event == event) {
			out = append(out, e)
		}
	}
	return out
}

// agyChildren are the conversations of events other than parent, in the order they first appear.
func agyChildren(events []agyHookEvent, parent string) []string {
	var ids []string
	for _, e := range events {
		if e.ID != "" && e.ID != parent && !slices.Contains(ids, e.ID) {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// agyHookRunner is the hook transport (the agy kind's Hook, the code `obor kind agy hook` runs) on one event: it calls run
// for the obor hook the event maps to, if any (the live tier passes the kind's, a test too: this file imports no kind).
type agyHookRunner func(raw []byte, run func(name string, event []byte) (stdout, stderr []byte, code int, err error))

// agyReplayed is what the hook transport does with an event: the obor
// hook it ran ("" none: it answered itself), the session id and tool name it handed that hook.
type agyReplayed struct {
	Hook, Session, ToolName string
}

// agyReplay runs agy's event raw through the transport in a project, with a stand-in for obor hook that records what
// it was handed and answers with nothing to say.
func agyReplay(transport agyHookRunner, raw []byte) agyReplayed {
	var r agyReplayed
	run := func(name string, event []byte) ([]byte, []byte, int, error) {
		var e struct {
			Session string `json:"session_id"`
			Tool    string `json:"tool_name"`
		}
		_ = json.Unmarshal(event, &e)
		r = agyReplayed{Hook: name, Session: e.Session, ToolName: e.Tool}
		return nil, nil, 0, nil
	}
	transport(raw, run)
	return r
}

// agySubagentVerdict is the binding checks over the events of a run of parent (its conversation) that called
// invoke_subagent once: fails are what the binding got wrong, missing what the run needed and did not show (no
// check ran for it), facts the line the PASS gives.
type agySubagentVerdict struct {
	Fails, Missing []string
	Facts          string
}

// agySubagentCheck judges events (the run's, oldest first): every one names parent as its rootConversationId; the
// run has a child conversation with its SessionStart, PreInvocation, Stop and a run_command (PreToolUse and a
// PostToolUse with no error); the transport, given each saved payload, ends the child's lifecycle events itself (no
// obor hook runs), hands obor's guard the child's PreToolUse with the root's session id, and recognises the parent's
// invoke_subagent as a subagent call (the role's switch decides) rather than an unbound one.
func agySubagentCheck(events []agyHookEvent, parent string, transport agyHookRunner) agySubagentVerdict {
	var v agySubagentVerdict
	for _, e := range events {
		if e.Root != parent {
			v.Fails = append(v.Fails, fmt.Sprintf("%s of %s names root %q, want the parent %s", e.Event, short(e.ID), e.Root, short(parent)))
		}
	}
	children := agyChildren(events, parent)
	if len(children) == 0 {
		v.Missing = append(v.Missing, "no conversation but the parent's: the agent started no subagent")
		return v
	}
	lifecycle, tools := 0, 0
	for _, id := range children {
		for _, name := range []string{"SessionStart", "PreInvocation", "Stop"} {
			evs := agyOf(events, id, name)
			if len(evs) == 0 {
				v.Missing = append(v.Missing, "no "+name+" of the child "+short(id))
			}
			for _, e := range evs {
				lifecycle++
				if r := agyReplay(transport, e.Raw); r.Hook != "" {
					v.Fails = append(v.Fails, fmt.Sprintf("the transport ran obor hook %s for the child's %s", r.Hook, name))
				}
			}
		}
		ran := false
		for _, e := range agyOf(events, id, "PreToolUse") {
			if e.Tool != "run_command" {
				continue
			}
			ran = true
			tools++
			switch r := agyReplay(transport, e.Raw); {
			case r.Hook != "pre-tool-use" || r.ToolName != "Bash":
				v.Fails = append(v.Fails, fmt.Sprintf("the child's run_command PreToolUse reached obor hook %q as tool %q, want pre-tool-use as Bash", r.Hook, r.ToolName))
			case r.Session != parent:
				v.Fails = append(v.Fails, fmt.Sprintf("the child's run_command PreToolUse reached the guard with session %s, want the root's %s", short(r.Session), short(parent)))
			}
		}
		if !ran {
			v.Missing = append(v.Missing, "no run_command PreToolUse of the child "+short(id))
		}
		done := false
		for _, e := range agyOf(events, id, "PostToolUse") {
			if e.Tool == "run_command" {
				done = true
				if e.Error != "" {
					v.Fails = append(v.Fails, "the child's run_command failed: "+e.Error)
				}
			}
		}
		if !done {
			v.Missing = append(v.Missing, "no run_command PostToolUse of the child "+short(id))
		}
	}
	invoked := false
	for _, e := range agyOf(events, parent, "PreToolUse") {
		if e.Tool != "invoke_subagent" {
			continue
		}
		invoked = true
		if r := agyReplay(transport, e.Raw); r.ToolName != "subagent" {
			v.Fails = append(v.Fails, fmt.Sprintf("the parent's invoke_subagent PreToolUse reached the guard as tool %q, want subagent", r.ToolName))
		}
	}
	if !invoked {
		v.Missing = append(v.Missing, "no invoke_subagent PreToolUse of the parent")
	}
	v.Facts = fmt.Sprintf("%d events, each naming root %s; %d child(ren): %d lifecycle events the transport answers itself, %d run_command PreToolUse handed the guard as the root's",
		len(events), short(parent), len(children), lifecycle, tools)
	return v
}

// agyRootCalls is how many obor hook calls that reach serve the parent's events (a run's window) make: a PreInvocation
// of invocation 0 (user-prompt-submit) and a Stop (stop) each tell serve a turn, a SessionStart a session.
func agyRootCalls(events []agyHookEvent, parent string) (turns, sessions int) {
	for _, e := range events {
		switch {
		case e.ID != parent:
		case e.Event == "PreInvocation" && e.InvocationNum == 0, e.Event == "Stop":
			turns++
		case e.Event == "SessionStart":
			sessions++
		}
	}
	return turns, sessions
}

// joined is parts as one line.
func joined(parts []string) string { return strings.Join(parts, "; ") }

// short is the head of a conversation id, as the research notes print them.
func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// agyStatusSample is the pane status herdr gave at a moment, and whether it is ready (idle or done: the pane takes a
// prompt, which obor's brief completion reads as the agent finished; the caller applies port.Pane.Ready).
type agyStatusSample struct {
	At     time.Time
	Status string
	Ready  bool
}

// agyStatusIn counts the statuses of the samples strictly between from and to, and how many of them are ready (idle
// or done: what obor's brief completion reads as the agent finished).
func agyStatusIn(samples []agyStatusSample, from, to time.Time) (counts map[string]int, ready int) {
	counts = map[string]int{}
	for _, s := range samples {
		if s.At.After(from) && s.At.Before(to) {
			counts[s.Status]++
			if s.Ready {
				ready++
			}
		}
	}
	return counts, ready
}

// agyCounts is counts as "name×n" words in name order.
func agyCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return "no sample"
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(counts)) {
		parts = append(parts, fmt.Sprintf("%s×%d", k, counts[k]))
	}
	return strings.Join(parts, " ")
}
