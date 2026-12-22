package main

// Codex's GUARD verdicts: what a step's hook log, files and rollout prove. This file carries no build tag, so its unit
// tests run in `go test ./...`; the live tier that records the steps is behind the conformance tag.

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// guardWanted are those of steps GUARDS asks for, as waitWanted reads WAITS.
func guardWanted(steps ...string) []string { return wanted("GUARDS", steps...) }

// cxGuardEvent is one run of the probe's hook: Codex's event, or cxGuardReturn when that run ended by itself (a hook
// Codex killed has none).
type cxGuardEvent struct {
	at    time.Time
	MS    int64           `json:"ms"` // since the step's first event
	Event string          `json:"event"`
	Files string          `json:"files,omitempty"` // the cwd's files as the hook ran
	Data  json.RawMessage `json:"data"`            // its stdin; a return's {event, exit}
}

const cxGuardReturn = "return"

// cxGuardInput is the part of a hook's stdin the verdicts read.
type cxGuardInput struct {
	Tool       string          `json:"tool_name"`
	ID         string          `json:"tool_use_id"`
	Input      json.RawMessage `json:"tool_input"`
	Agent      string          `json:"agent_id"`
	Cwd        string          `json:"cwd"`
	Workspace  string          `json:"workspace_cwd"`
	Transcript string          `json:"transcript_path"`
}

func (e cxGuardEvent) input() cxGuardInput {
	var in cxGuardInput
	_ = json.Unmarshal(e.Data, &in)
	return in
}

// cxGuardTrace is one step's outcome: the hook's log, the files its commands left, and what its rollouts (the
// session's and its subagents') gave the model.
type cxGuardTrace struct {
	events []cxGuardEvent
	files  []string
	model  string
	tools  []string // the tools the rollouts declare to the model
}

// cxGuardWant is one call a step asks the model for. mark is in the call's input and names the hook's answer to it.
type cxGuardWant struct {
	mark string
	tool string // the tool_name its PreToolUse carries; "" when Codex runs no hook for it
	runs bool   // the call runs
	sees string // what the model then reads ("": not asserted)
	sub  bool   // a subagent makes it
}

// ran: the call's own file exists, or (a call that writes none) its PostToolUse ran.
func (t cxGuardTrace) ran(w cxGuardWant, id string) bool {
	if strings.HasSuffix(w.mark, ".txt") {
		for _, f := range t.files {
			if f == w.mark {
				return true
			}
		}
		return false
	}
	for _, e := range t.events {
		if e.Event == "PostToolUse" && id != "" && e.input().ID == id {
			return true
		}
	}
	return false
}

// pre is the PreToolUse of w's call.
func (t cxGuardTrace) pre(w cxGuardWant) (cxGuardInput, bool) {
	for _, e := range t.events {
		if in := e.input(); e.Event == "PreToolUse" && in.Tool == w.tool && strings.Contains(string(in.Input), w.mark) {
			return in, true
		}
	}
	return cxGuardInput{}, false
}

// spawned: a subagent started.
func (t cxGuardTrace) spawned() bool {
	return slices.ContainsFunc(t.events, func(e cxGuardEvent) bool { return e.Event == "SubagentStart" })
}

// cxGuardVerdict is a step's status and its calls as facts: a FAIL when a call differs from its want, a SKIP when the
// model did not make one (nothing about the kind was proven).
func cxGuardVerdict(wants []cxGuardWant, t cxGuardTrace) (status, note string) {
	status = "PASS"
	var facts []string
	worse := func(s, fact string) {
		if s == "FAIL" || status == "PASS" {
			status = s
		}
		facts = append(facts, fact)
	}
	for _, w := range wants {
		if w.tool == "" {
			for _, e := range t.events {
				if in := e.input(); e.Event == "PreToolUse" && strings.Contains(string(in.Input), w.mark) {
					worse("FAIL", fmt.Sprintf("%s: PreToolUse ran for it, as %s", w.mark, in.Tool))
				}
			}
			switch ran := strings.Contains(t.model, w.sees) && t.ran(w, ""); {
			case strings.HasSuffix(w.mark, ".txt") && !ran, !strings.Contains(t.model, w.sees):
				worse("SKIP", w.mark+": the model did not make the call")
			default:
				facts = append(facts, w.mark+": ran with no PreToolUse")
			}
			continue
		}
		in, ok := t.pre(w)
		ran := t.ran(w, in.ID)
		fact := fmt.Sprintf("%s: %s, ran %t", w.mark, w.tool, ran)
		switch {
		case w.sub && !t.spawned():
			worse("SKIP", w.mark+": the model started no subagent")
		case !ok && ran:
			worse("FAIL", w.mark+": it ran and no PreToolUse of "+w.tool+" carried it")
		case !ok:
			worse("SKIP", w.mark+": the model did not make the call")
		case ran != w.runs:
			worse("FAIL", fact+fmt.Sprintf(" (want %t)", w.runs))
		case w.sub != (in.Agent != ""):
			worse("FAIL", fact+fmt.Sprintf(", agent_id %q", in.Agent))
		case !strings.Contains(t.model, w.sees):
			worse("FAIL", fact+fmt.Sprintf(", and the model did not read %q", w.sees))
		default:
			facts = append(facts, fact)
		}
	}
	return status, strings.Join(facts, "; ")
}

// cxGuardHash is the trusted_hash of a PreToolUse group whose hook says what its failure means: the kind's HookHash with
// the handler's onFailure ("block" or "continue").
func cxGuardHash(matcher, command string, timeout int, onFailure string) string {
	b, _ := json.Marshal(map[string]any{"event_name": "pre_tool_use", "matcher": matcher, "hooks": []any{map[string]any{
		"type": "command", "command": command, "timeout": timeout, "async": false, "onFailure": onFailure}}})
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) // the probe's commands hold nothing json escapes for HTML
}
