package kind

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
)

// rolloutTypes are the top-level types a Codex rollout line has: a line with one is a Codex transcript part, even when
// it carries no chat row.
var rolloutTypes = map[string]bool{
	"session_meta":            true,
	"response_item":           true,
	"event_msg":               true,
	"turn_context":            true,
	"thread_settings_applied": true,
	"token_usage_record":      true,
	"world_state":             true,
	"additional_tools":        true,
}

// item is what Messages reads of an event_msg item_completed's item: the chat items' text parts, a command's argv, its
// output and exit code, an MCP call's server, tool, arguments and result, and a file change's paths and status.
type item struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Content json.RawMessage `json:"content"`

	Command          []string `json:"command"`
	ExitCode         *int     `json:"exit_code"`
	AggregatedOutput string   `json:"aggregated_output"`

	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    *struct {
		Content json.RawMessage `json:"content"`
		IsError bool            `json:"isError"`
	} `json:"result"`

	Changes map[string]json.RawMessage `json:"changes"`
	Status  string                     `json:"status"`
}

// Messages are a rollout part's chat rows, whole lines only (the bytes after the last newline are a line still being
// written), each row's Off its line's offset in chunk. A line is Codex's when it has the line shape of a rollout
// ({timestamp, type, payload}) with one of its types (rolloutTypes); known: one line is. Only an event_msg
// item_completed item makes rows:
//   - UserMessage: each text part is a user row;
//   - AgentMessage: each text part is an assistant row (its phase is not a field of a row);
//   - CommandExecution: a tool row (its argv joined) and a result row (its aggregated output, Error when its exit code
//     is non-zero);
//   - McpToolCall: a tool row (server/tool, its arguments) and a result row (its content, Error its isError);
//   - FileChange: a tool row (its paths) and a result row (its status).
//
// Every row's ID is its item's id and At its line's time. A response_item (the event's twin, injected context), a
// reasoning, token, turn or session line is no row; a line that does not parse is skipped.
func Messages(chunk []byte) ([]agents.Message, bool) {
	var msgs []agents.Message
	known := false
	for off := 0; off < len(chunk); {
		n := bytes.IndexByte(chunk[off:], '\n')
		if n < 0 {
			break
		}
		start, line := off, chunk[off:off+n]
		off += n + 1
		var l struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(line, &l) != nil || l.Timestamp == "" || len(l.Payload) == 0 ||
			string(l.Payload) == "null" || !rolloutTypes[l.Type] {
			continue
		}
		known = true
		if l.Type != "event_msg" {
			continue
		}
		var p struct {
			Type string `json:"type"`
			Item item   `json:"item"`
		}
		if json.Unmarshal(l.Payload, &p) != nil || p.Type != "item_completed" {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
		row := func(role, text, name string, err bool) {
			msgs = append(msgs, agents.Message{Role: role, Text: text, At: at, Off: start, ID: p.Item.ID, Name: name,
				Error: err})
		}
		switch p.Item.Type {
		case "UserMessage":
			for _, t := range textParts(p.Item.Content) {
				row(agents.RoleUser, t, "", false)
			}
		case "AgentMessage":
			for _, t := range textParts(p.Item.Content) {
				row(agents.RoleAssistant, t, "", false)
			}
		case "CommandExecution":
			row(agents.RoleTool, strings.Join(p.Item.Command, " "), "CommandExecution", false)
			row(agents.RoleResult, p.Item.AggregatedOutput, "", p.Item.ExitCode != nil && *p.Item.ExitCode != 0)
		case "McpToolCall":
			row(agents.RoleTool, compactJSON(p.Item.Arguments), p.Item.Server+"/"+p.Item.Tool, false)
			text, err := "", false
			if p.Item.Result != nil {
				text, err = textContent(p.Item.Result.Content), p.Item.Result.IsError
			}
			row(agents.RoleResult, text, "", err)
		case "FileChange":
			row(agents.RoleTool, strings.Join(paths(p.Item.Changes), "\n"), "FileChange", false)
			row(agents.RoleResult, p.Item.Status, "", false)
		}
	}
	return msgs, known
}

// textParts are an item's content text parts (a user's "text", an agent's "Text"), the empty ones skipped.
func textParts(content json.RawMessage) []string {
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) != nil {
		return nil
	}
	var out []string
	for _, p := range parts {
		if strings.EqualFold(p.Type, "text") && p.Text != "" {
			out = append(out, p.Text)
		}
	}
	return out
}

// textContent is a result content as text: a string as it is, a list's text parts joined by newlines.
func textContent(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	return strings.Join(textParts(content), "\n")
}

// compactJSON is raw compacted, or as given when it does not parse; "" for none.
func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(raw)
	}
	return b.String()
}

// paths are a file change's changed paths, sorted.
func paths(changes map[string]json.RawMessage) []string {
	out := make([]string, 0, len(changes))
	for path := range changes {
		out = append(out, path)
	}
	slices.Sort(out)
	return out
}
