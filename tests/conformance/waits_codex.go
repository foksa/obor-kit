package main

// Codex's WAIT verdicts: what a step's timeline proves. This file carries no build tag, so its unit tests run in
// `go test ./...`; the live tier that records the timelines is behind the conformance tag.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// cxWaitTools is the matcher of a second PreToolUse group, logged as cxMatched: whether Codex matches its question tools
// by name.
const (
	cxAsyncTool    = "request_user_input_async" // default mode's: a background question
	cxBlockingTool = "request_user_input"       // Plan mode's
	cxWaitTools    = cxAsyncTool + "|" + cxBlockingTool
	cxMatched      = "PreToolUse-matched"
	cxReview       = "hooks-review" // the start's "Hooks need review"
)

// cxWaitLine is one line of a step's timeline: exactly one of Status, Stream, Frame, Key and Event says what happened then.
type cxWaitLine struct {
	at     time.Time
	MS     int64           `json:"ms"`               // since the step's first dialog frame (its start when none showed)
	Status string          `json:"status,omitempty"` // the pane's status changed to this
	Stream string          `json:"stream,omitempty"` // the terminal's event stream gave this status (the sub steps)
	Frame  string          `json:"frame,omitempty"`  // the dialog on screen changed to this ("none": it left)
	Key    string          `json:"key,omitempty"`    // the probe sent this
	Event  string          `json:"event,omitempty"`  // a hook ran
	Data   json.RawMessage `json:"data,omitempty"`   // its stdin
}

// tool is the tool a hook's stdin names, and its tool_use_id ("" each when none).
func (e cxWaitLine) tool() (name, id string) {
	var d struct {
		Tool string `json:"tool_name"`
		ID   string `json:"tool_use_id"`
	}
	_ = json.Unmarshal(e.Data, &d)
	return d.Tool, d.ID
}

// subagent is the agent_id of a subagent's event, "" for the main agent's.
func (e cxWaitLine) subagent() string {
	var d struct {
		Agent string `json:"agent_id"`
	}
	_ = json.Unmarshal(e.Data, &d)
	return d.Agent
}

// cxWaitTrace is one step's outcome: its timeline, the first screen of each dialog, and what else the step read.
type cxWaitTrace struct {
	lines   []cxWaitLine
	screens map[string]string
	facts   []string
}

// cxWaitEnds is how each dialog step's wait shows in the hooks, as the plan's results record it: the event that starts
// it and its tool, and the event after the answer that ends it ("": none runs).
var cxWaitEnds = map[string]struct{ start, tool, end string }{
	"a":      {"PreToolUse", "request_user_input_async", "UserPromptSubmit"},
	"skip":   {"PreToolUse", "request_user_input_async", ""},
	"b":      {"PreToolUse", "request_user_input_async", "Interrupt"},
	"plan-a": {"PreToolUse", "request_user_input", "PostToolUse"},
	"plan-b": {"PreToolUse", "request_user_input", "Interrupt"},
	"c":      {"PermissionRequest", "Bash", "PostToolUse"},
	"d":      {"PermissionRequest", "Bash", "Interrupt"},
	"e":      {"PermissionRequest", "Bash", "Interrupt"},
	"slow":   {"PermissionRequest", "Bash", "PostToolUse"},
}

// cxWaitVerdict is a step's status and what differs from the plan's results: a FAIL; a SKIP when the model opened no
// dialog or ended its turn before the answer (nothing about the kind was proven); or a WARN when a wait that ended
// unseen has an event.
func cxWaitVerdict(step string, t cxWaitTrace) (status, note string) {
	find := func(from int, is func(cxWaitLine) bool) int {
		if i := slices.IndexFunc(t.lines[from:], is); i >= 0 {
			return from + i
		}
		return -1
	}
	event := func(from int, name string) int {
		return find(from, func(e cxWaitLine) bool { return e.Event == name })
	}
	frame := find(0, func(e cxWaitLine) bool { return e.Frame != "" && e.Frame != "none" })
	want, dialog := cxWaitEnds[step]
	if !dialog { // a start: entry, bypass, review
		first := find(0, func(e cxWaitLine) bool { return e.Event != "" })
		switch asked := frame >= 0 && t.lines[frame].Frame == cxReview; {
		case asked != (step == "review"):
			return "FAIL", fmt.Sprintf("Codex asked about its hooks: %t; ", asked)
		case event(0, "SessionStart") < 0 || event(0, "Stop") < 0:
			return "FAIL", "no SessionStart or no Stop ran in the first turn; "
		case asked && first < frame:
			return "FAIL", "a hook ran before it was trusted; "
		}
		return "PASS", ""
	}
	if frame < 0 {
		return "SKIP", "the model opened no dialog in three prompts; "
	}
	start := find(0, func(e cxWaitLine) bool { tool, _ := e.tool(); return e.Event == want.start && tool == want.tool })
	// The last key is the answer's: a held question's shift+left, and b's first Esc, only move it.
	key := len(t.lines) - 1
	for key >= 0 && t.lines[key].Key == "" {
		key--
	}
	question := strings.HasPrefix(want.tool, "request_user_input")
	matched := slices.ContainsFunc(t.lines, func(e cxWaitLine) bool { return e.Event == cxMatched })
	id := "" // of the call that asks: none on a PermissionRequest
	if start >= 0 {
		_, id = t.lines[start].tool()
	}
	switch {
	case question != matched:
		return "FAIL", fmt.Sprintf("the matcher %s ran: %t; ", cxWaitTools, matched)
	case start < 0 || start > frame:
		return "FAIL", "no " + want.start + " of " + want.tool + " before the dialog; "
	case key < frame:
		return "SKIP", "the model ended its turn before the answer in three prompts, and the dialog left; "
	case strings.Contains(t.lines[key].Key, "refused"):
		return "FAIL", "the terminal refused the answer's key; "
	case step == "slow" && (event(0, "hook-returns") < 0 || event(0, "hook-returns") > frame):
		return "FAIL", "the dialog did not wait for the PermissionRequest hook; "
	case want.end == "":
		if i := find(key, func(e cxWaitLine) bool { return strings.Contains(string(e.Data), id) }); i >= 0 {
			return "WARN", "an event of the wait follows the answer: " + t.lines[i].Event + "; "
		}
		return "PASS", ""
	}
	end := find(key, func(e cxWaitLine) bool {
		return e.Event == want.end && (want.end == "Interrupt" || strings.Contains(string(e.Data), id))
	})
	if end < 0 {
		return "FAIL", "no " + want.end + " of this wait after the answer; "
	}
	return "PASS", ""
}
