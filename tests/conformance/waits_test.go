package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWaitWantedIsEmptyWhenWAITSIsUnset(t *testing.T) {
	t.Setenv("WAITS", "")
	if got := waitWanted("a", "b", "c"); len(got) != 0 {
		t.Errorf("WAITS unset: waitWanted = %q, want none", got)
	}
}

func TestWaitWantedSelectsAllForOneAndNamesOtherwise(t *testing.T) {
	t.Setenv("WAITS", "1")
	if got := waitWanted("a", "b", "c"); strings.Join(got, ",") != "a,b,c" {
		t.Errorf("WAITS=1: waitWanted = %q, want a,b,c", got)
	}
	t.Setenv("WAITS", "a,c")
	if got := waitWanted("a", "b", "c"); strings.Join(got, ",") != "a,c" {
		t.Errorf("WAITS=a,c: waitWanted = %q, want a,c", got)
	}
}

func TestCXWaitVerdictSkipsInconclusiveSteps(t *testing.T) {
	start := cxWaitLine{Event: "PreToolUse", Data: json.RawMessage(`{"tool_name":"request_user_input_async","tool_use_id":"t1"}`)}
	for _, c := range []struct {
		name string
		line []cxWaitLine
		note string
	}{
		{
			name: "the model opened no dialog",
			line: []cxWaitLine{{Event: "UserPromptSubmit"}},
			note: "the model opened no dialog in three prompts",
		},
		{
			name: "the model ended its turn before the answer",
			line: []cxWaitLine{start, {Event: cxMatched}, {Frame: "question"}, {Frame: "none"}},
			note: "the model ended its turn before the answer",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			status, note := cxWaitVerdict("a", cxWaitTrace{lines: c.line})
			if status != "SKIP" {
				t.Errorf("status = %s, want SKIP (note %q)", status, note)
			}
			if !strings.Contains(note, c.note) {
				t.Errorf("note = %q, want it to contain %q", note, c.note)
			}
		})
	}
}
