package kind_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"obor/internal/agents"
)

// row is a chat row a testdata chunk yields: line is the index of its line in the chunk (its Off is that line's
// offset, its At the line's time: second line, .250).
type row struct {
	role, text, id, name string
	err                  bool
	line                 int
}

// Messages is Codex's reader over synthetic rollout chunks (testdata/messages), through the protocol as obor calls it
// (agents.MessagesOf): Q3's rows (a user's text parts, an agent's text parts, a command joined with its aggregated
// output, an MCP call's server/tool and arguments with its content, a file change's paths with its status) and none
// for a response_item twin, a reasoning item, a partial last line or a line that does not parse; an error command's
// and an MCP result's Error; each row's Off its line's offset, At its line's time and ID its item's id; a chunk with no
// Codex rollout line is not known.
func TestMessages(t *testing.T) {
	k := codex(t)
	if !k.Caps().Messages {
		t.Fatal("precondition: the manifest says messages")
	}
	for _, c := range []struct {
		file  string
		known bool
		want  []row
	}{
		{"user", true, []row{{role: "user", text: "hello there", id: "u1"}}},
		{"assistant", true, []row{{role: "assistant", text: "First part.", id: "a1"},
			{role: "assistant", text: "Second part.", id: "a1", line: 0}}},
		{"command", true, []row{{role: "tool", text: "/bin/zsh -lc ls -la", id: "cmd1", name: "CommandExecution"},
			{role: "result", text: "a.go\nb.go", id: "cmd1"}}},
		{"command-error", true, []row{{role: "tool", text: "/bin/zsh -lc false", id: "cmd2", name: "CommandExecution"},
			{role: "result", text: "boom", id: "cmd2", err: true}}},
		{"mcp", true, []row{{role: "tool", text: `{"path":"/w/x.go"}`, id: "mcp1", name: "read/file"},
			{role: "result", text: "x body", id: "mcp1"}}},
		{"mcp-error", true, []row{{role: "tool", text: "{}", id: "mcp2", name: "read/file"},
			{role: "result", text: "denied", id: "mcp2", err: true}}},
		{"file-change", true, []row{{role: "tool", text: "/w/a.go ⏎ /w/b.go", id: "f1", name: "FileChange"},
			{role: "result", text: "completed", id: "f1"}}},
		{"response-item", true, nil},
		{"reasoning", true, nil},
		{"bookkeeping", true, nil},
		{"partial", true, []row{{role: "user", text: "whole line", id: "u1"}}},
		{"non-codex", false, nil},
		{"conversation", true, []row{
			{role: "user", text: "list the files", id: "u1", line: 2},
			{role: "assistant", text: "Listing them.", id: "a1", line: 3},
			{role: "tool", text: "ls", id: "cmd1", name: "CommandExecution", line: 4},
			{role: "result", text: "a.go\nb.go", id: "cmd1", line: 4},
			{role: "tool", text: `{"path":"/w/x.go"}`, id: "mcp1", name: "read/file", line: 5},
			{role: "result", text: "x body", id: "mcp1", line: 5},
			{role: "tool", text: "/w/a.go ⏎ /w/b.go", id: "f1", name: "FileChange", line: 6},
			{role: "result", text: "completed", id: "f1", line: 6},
		}},
	} {
		chunk, err := os.ReadFile(filepath.Join("testdata", "messages", c.file+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		msgs, known := agents.MessagesOf(k, chunk)
		if known != c.known || len(msgs) != len(c.want) {
			t.Errorf("%s: %d rows %+v, known %v; want %d, known %v", c.file, len(msgs), msgs, known, len(c.want), c.known)
			continue
		}
		for i, m := range msgs {
			w := c.want[i]
			off := lineOff(chunk, w.line)
			at := time.Date(2026, 12, 5, 10, 0, w.line, 250e6, time.UTC)
			if m.Role != w.role || m.Text != w.text || m.ID != w.id || m.Name != w.name || m.Error != w.err ||
				m.Off != off || !m.At.Equal(at) || m.Cut {
				t.Errorf("%s row %d = %+v; want %+v at offset %d, %s", c.file, i, m, w, off, at.Format(time.RFC3339Nano))
			}
		}
	}
	if msgs, known := agents.MessagesOf(k, nil); known || msgs != nil {
		t.Errorf("an empty chunk: %+v, known %v; want none, not known", msgs, known)
	}
}

// lineOff is the byte offset of line i (from 0) in chunk.
func lineOff(chunk []byte, i int) int {
	off := 0
	for ; i > 0; i-- {
		off += bytes.IndexByte(chunk[off:], '\n') + 1
	}
	return off
}
