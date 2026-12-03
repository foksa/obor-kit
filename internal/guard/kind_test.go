package guard

import (
	"bytes"
	"encoding/json"
	"time"

	"obor/internal/agents"
	"obor/internal/testkit"
	clkind "obor/kinds/claude/kind"
)

// xKindHandle is a sixth kind whose executable is not its name (as cursor's is cursor-agent): Claude's kind but for
// its name and headless forms, with the probe line's context read (the tests size a session with it where no kit
// kind's line applies). Linked for every test of this package: the hooks line lists it.
func xKindHandle(call string, req []byte) ([]byte, error) {
	switch call {
	case "describe":
		return patched(call, req, map[string]any{"name": "xkind",
			"headless": map[string]any{"programs": []string{"x-agent"}, "print_flag": true, "flags": []string{"--prompt"}}})
	case "turn":
		var in struct {
			What, Tail string
		}
		var l struct {
			Type   string `json:"type"`
			Tokens int    `json:"tokens"`
			At     string `json:"at"`
		}
		if json.Unmarshal(req, &in) == nil && in.What == "context" &&
			json.Unmarshal(bytes.TrimSpace([]byte(in.Tail)), &l) == nil && l.Type == "ctx-probe" {
			if _, err := time.Parse(time.RFC3339, l.At); err != nil {
				return json.Marshal(map[string]any{"version": 1, "ok": false})
			}
			return json.Marshal(map[string]any{"version": 1, "ok": true,
				"context": map[string]any{"tokens": l.Tokens, "at": l.At}})
		}
	}
	return clkind.Handle(call, req)
}

// patched is Claude's reply to call with set's fields in place of its own.
func patched(call string, req []byte, set map[string]any) ([]byte, error) {
	out, err := clkind.Handle(call, req)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, err
	}
	for k, v := range set {
		m[k] = v
	}
	return json.Marshal(m)
}

// flagKind is a kind whose only headless form is a long flag (a manifest's headless.flags): the hooks line names it.
type flagKind struct{ agents.Kind }

func (flagKind) Name() string { return "flagkind" }

func (flagKind) Headless() agents.Headless {
	return agents.Headless{Programs: []string{"f-agent"}, Flags: []string{"--prompt"}}
}

func init() {
	testkit.LinkKind("xkind", xKindHandle)
	testkit.LinkKind(testkit.HookKindName, testkit.HookHandle) // a lead of it takes its lines through its hooks (leadlines_test.go)
}
