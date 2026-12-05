package kind

import (
	"bytes"
	"encoding/json"
	"time"

	"obor/internal/agents"
)

// MsgMark is the obor field of a message line obor's plugin (opencode/obor.js) writes to a session's token file
// (TranscriptGlob): {"obor":"msg","role","text","id","name","error","at"}, one line per message event.
const MsgMark = "msg"

// fileLine is what Messages reads of a line of the plugin's session file: a token line's type and count (Context's),
// and a message line's mark, role, text, tool call id and name, error mark and time.
type fileLine struct {
	Type   string `json:"type"`
	Tokens *int   `json:"tokens"`
	Obor   string `json:"obor"`
	Role   string `json:"role"`
	Text   string `json:"text"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Error  bool   `json:"error"`
	At     string `json:"at"`
}

// roles are the roles a message line may name.
var roles = map[string]bool{agents.RoleUser: true, agents.RoleAssistant: true, agents.RoleTool: true, agents.RoleResult: true}

// Messages are a session file part's chat rows, whole lines only (the bytes after the last newline are a line still
// being written), each row's Off its line's offset in chunk and At its line's time. OpenCode keeps its sessions in its
// own SQLite database, which obor does not read: the rows are the message lines obor's plugin appends to its session
// file beside the token lines (MsgMark), one per OpenCode event it reads for the agent's own session (never a child's):
//   - user: a prompt the session's inbox took (a typed one, obor's [obor …] line, a stop's reason), as the plugin got it;
//   - assistant: one whole text block of the reply;
//   - tool: a call, ID its id, Name the tool's, Text a summary of its input (toolSummary: the plugin writes the input's
//     JSON whole);
//   - result: a call's result, ID the call's, Text its text, Error a failed call.
//
// So the history is what happened while obor's plugin ran: a session made or resumed before it has no rows for its
// earlier turns (the terminal's screen shows them). A message line with no known role, a token line, a line that is
// neither, and a line that does not parse are no row. known: one line is the file's (a token line with a count, or a
// message line).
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
		var l fileLine
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		switch {
		case l.Obor == MsgMark:
			known = true
		case l.Type == "context" && l.Tokens != nil:
			known = true
			continue
		default:
			continue
		}
		if !roles[l.Role] {
			continue
		}
		at, _ := time.Parse(time.RFC3339, l.At)
		m := agents.Message{Role: l.Role, Text: l.Text, At: at, Off: start}
		switch l.Role {
		case agents.RoleTool:
			m.ID, m.Name, m.Text = l.ID, l.Name, toolSummary(l.Name, l.Text)
		case agents.RoleResult:
			m.ID, m.Error = l.ID, l.Error
		}
		msgs = append(msgs, m)
	}
	return msgs, known
}

// toolSummary is a tool call's input (its JSON, as the plugin writes it) in one row, as the other kinds' readers
// summarise their calls: a shell's command (OpenCode 2 names its shell tool shell, 1.x bash), a file tool's path
// (2.x path, 1.x filePath), else the input's JSON, compacted; input that is no JSON as it is.
func toolSummary(name, input string) string {
	var in struct {
		Command  string `json:"command"`
		Path     string `json:"path"`
		FilePath string `json:"filePath"`
	}
	_ = json.Unmarshal([]byte(input), &in)
	switch {
	case (name == "shell" || name == "bash") && in.Command != "":
		return in.Command
	case in.Path != "":
		return in.Path
	case in.FilePath != "":
		return in.FilePath
	}
	var b bytes.Buffer
	if json.Compact(&b, []byte(input)) != nil {
		return input
	}
	return b.String()
}
