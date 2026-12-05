package kind

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"obor/internal/agents"
)

// tagEchoes start a user line's text that is Claude Code's echo of a command, a shell or a task notification, not a
// prompt.
var tagEchoes = []string{"<bash-input>", "<bash-stdout>", "<command-name>", "<command-message>",
	"<local-command-stdout>", "<local-command-caveat>", "<task-notification>"}

// messageLine is what Messages reads of a transcript line; every other field (toolUseResult, usage, an api-request's
// body) is stepped over unread.
type messageLine struct {
	Type             string  `json:"type"`
	SessionID        *string `json:"sessionId"`
	Timestamp        string  `json:"timestamp"`
	IsSidechain      bool    `json:"isSidechain"`
	IsMeta           bool    `json:"isMeta"`
	IsCompactSummary bool    `json:"isCompactSummary"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is what Messages reads of a content block: text, tool_use {id, name, input}, tool_result {tool_use_id,
// content, is_error}; a thinking block's text and an image's data are stepped over.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// Messages are a transcript part's chat rows, whole lines only (the bytes after the last newline are a line still being
// written), each row's Off its line's offset in chunk. A line is Claude's when it is a JSON object with a type and a
// sessionId (a file-history-* line has none); known: one line is. Rows:
//   - user: each text block of a user line (a string content is one), not isMeta, not isCompactSummary, not a text
//     that starts with a tag echo (tagEchoes); obor's own [obor …] prompts are user rows like any other;
//   - assistant: each text block of an assistant line (one block per line, no joining by message.id);
//   - tool: each tool_use block, Text a summary of its input (toolSummary);
//   - result: each tool_result block of a user line, Text its string content or the text parts of its list (an image
//     part is [image]), Error its is_error.
//
// A sidechain line, thinking, an attachment and every other type is no row; a line that does not parse is skipped.
// Each line is decoded once into the fields above, so a line of hundreds of KB costs its length.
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
		var l messageLine
		if json.Unmarshal(line, &l) != nil || l.Type == "" ||
			l.SessionID == nil && !strings.HasPrefix(l.Type, "file-history-") {
			continue
		}
		known = true
		if l.IsSidechain || l.Type != "user" && l.Type != "assistant" ||
			l.Type == "user" && (l.IsMeta || l.IsCompactSummary) {
			continue
		}
		at, _ := time.Parse(time.RFC3339, l.Timestamp)
		row := func(m agents.Message) {
			m.At, m.Off = at, start
			msgs = append(msgs, m)
		}
		for _, b := range blocks(l.Message.Content) {
			switch {
			case b.Type == "text" && b.Text != "" && l.Type == "assistant":
				row(agents.Message{Role: agents.RoleAssistant, Text: b.Text})
			case b.Type == "text" && b.Text != "" && !echo(b.Text):
				row(agents.Message{Role: agents.RoleUser, Text: b.Text})
			case b.Type == "tool_use" && l.Type == "assistant":
				row(agents.Message{Role: agents.RoleTool, ID: b.ID, Name: b.Name, Text: toolSummary(b.Name, b.Input)})
			case b.Type == "tool_result" && l.Type == "user":
				row(agents.Message{Role: agents.RoleResult, ID: b.ToolUseID, Text: resultText(b.Content), Error: b.IsError})
			}
		}
	}
	return msgs, known
}

// blocks are a message's content blocks: a string content is one text block; none when it is neither.
func blocks(content json.RawMessage) []block {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var bs []block
	if json.Unmarshal(content, &bs) != nil {
		return nil
	}
	return bs
}

// echo: text starts with one of tagEchoes.
func echo(text string) bool {
	for _, t := range tagEchoes {
		if strings.HasPrefix(text, t) {
			return true
		}
	}
	return false
}

// toolSummary is a tool call's input in one row: Bash's command, a file tool's path (file_path, notebook_path), else
// the input's JSON, compacted.
func toolSummary(name string, input json.RawMessage) string {
	var in struct {
		Command      string `json:"command"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	_ = json.Unmarshal(input, &in)
	switch {
	case name == "Bash" && in.Command != "":
		return in.Command
	case in.FilePath != "":
		return in.FilePath
	case in.NotebookPath != "":
		return in.NotebookPath
	}
	var b bytes.Buffer
	if json.Compact(&b, input) != nil {
		return string(input)
	}
	return b.String()
}

// resultText is a tool_result's content as text: a string as it is, a list's text parts joined by newlines with an
// image part as [image] (other parts skipped).
func resultText(content json.RawMessage) string {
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
