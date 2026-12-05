package kind

import (
	"bytes"
	"encoding/json"
	"strings"

	"obor/internal/agents"
)

// entryTypes are the types of pi's session lines (pi's session-format.md): a line that parses, names one of them and
// carries its entry's timestamp is a pi transcript line, even when it holds no chat row.
var entryTypes = map[string]bool{
	"session":               true,
	"message":               true,
	"model_change":          true,
	"thinking_level_change": true,
	"usage":                 true,
	"compaction":            true,
	"context_edit":          true,
	"branch_summary":        true,
	"custom":                true,
	"custom_message":        true,
	"label":                 true,
	"session_info":          true,
}

// messageLine is what Messages reads of a session line: its type and time, a message's role and content, a tool
// result's call id and error mark, and a shell execution's command, output and exit code. Every other field (usage,
// provider, model, details) is stepped over unread.
type messageLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"toolCallId"`
		IsError    bool            `json:"isError"`
		Command    *string         `json:"command"`
		Output     *string         `json:"output"`
		ExitCode   *int            `json:"exitCode"`
	} `json:"message"`
}

// block is what Messages reads of an assistant content block: a text block's text or a tool call's id, name and
// arguments; a thinking block's text and an image part's data are stepped over.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// Messages are a session part's chat rows, whole lines only (the bytes after the last newline are a line still being
// written), each row's Off its line's offset in chunk. A line is pi's when it parses, names one of pi's entry types
// (entryTypes) and carries its timestamp; known: one line is. Rows, from the message lines (pi's session-format.md and
// message-types.md):
//   - user: the message's content as text (contentText: a string as it is, else its text parts joined by newlines with
//     an image part as [image]), empty content no row; obor's own [obor …] prompts are user rows like any other;
//   - assistant: one row per non-empty text block, one tool row per toolCall block (ID its id, Name, Text a summary of
//     its arguments, toolSummary); thinking is no row;
//   - toolResult: the result's content as text, ID its toolCallId, Error its isError;
//   - bashExecution: a tool row of its command and a result row of its output when the message carries both, else no
//     row; Error when its exit code is non-zero.
//
// Every row's At is its line's time. A session header, a model or thinking level change, a session name, a system
// message, usage, custom, label, context_edit, compaction, branch_summary or custom_message line is no row (a
// custom_message is never shown: Message has no system role); a branched session shows both branches (no parentId walk
// here). A line that does not parse is skipped.
func Messages(chunk []byte) ([]agents.Message, bool) {
	var msgs []agents.Message
	known := false
	for off := 0; off < len(chunk); {
		n := bytes.IndexByte(chunk[off:], '\n')
		if n < 0 {
			break
		}
		start, raw := off, chunk[off:off+n]
		off += n + 1
		var l messageLine
		if json.Unmarshal(raw, &l) != nil || l.Timestamp == "" || !entryTypes[l.Type] {
			continue
		}
		known = true
		if l.Type != "message" {
			continue
		}
		at := entryTime(l.Timestamp)
		row := func(m agents.Message) {
			m.At, m.Off = at, start
			msgs = append(msgs, m)
		}
		switch l.Message.Role {
		case "user":
			if text := contentText(l.Message.Content); text != "" {
				row(agents.Message{Role: agents.RoleUser, Text: text})
			}
		case "assistant":
			for _, b := range blocks(l.Message.Content) {
				switch {
				case b.Type == "text" && b.Text != "":
					row(agents.Message{Role: agents.RoleAssistant, Text: b.Text})
				case b.Type == "toolCall":
					row(agents.Message{Role: agents.RoleTool, ID: b.ID, Name: b.Name,
						Text: toolSummary(b.Name, b.Arguments)})
				}
			}
		case "toolResult":
			row(agents.Message{Role: agents.RoleResult, ID: l.Message.ToolCallID, Text: contentText(l.Message.Content),
				Error: l.Message.IsError})
		case "bashExecution":
			if l.Message.Command != nil && l.Message.Output != nil {
				row(agents.Message{Role: agents.RoleTool, Text: *l.Message.Command, Name: "bashExecution"})
				row(agents.Message{Role: agents.RoleResult, Text: *l.Message.Output,
					Error: l.Message.ExitCode != nil && *l.Message.ExitCode != 0})
			}
		}
	}
	return msgs, known
}

// blocks are an assistant message's content blocks; none when the content is not a list.
func blocks(content json.RawMessage) []block {
	var bs []block
	if json.Unmarshal(content, &bs) != nil {
		return nil
	}
	return bs
}

// contentText is a message's content as text: a string as it is, else its text parts joined by newlines with an image
// part as [image] (other parts skipped).
func contentText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) != nil {
		return ""
	}
	var out []string
	for _, p := range parts {
		switch p.Type {
		case "text":
			out = append(out, p.Text)
		case "image":
			out = append(out, "[image]")
		}
	}
	return strings.Join(out, "\n")
}

// toolSummary is a tool call's arguments in one row, as Claude's reader summarises its calls: bash's command, a file
// tool's path (pi's file tools name it path), else the arguments' JSON, compacted.
func toolSummary(name string, args json.RawMessage) string {
	var in struct {
		Command string `json:"command"`
		Path    string `json:"path"`
	}
	_ = json.Unmarshal(args, &in)
	switch {
	case name == "bash" && in.Command != "":
		return in.Command
	case in.Path != "":
		return in.Path
	}
	var b bytes.Buffer
	if json.Compact(&b, args) != nil {
		return string(args)
	}
	return b.String()
}
