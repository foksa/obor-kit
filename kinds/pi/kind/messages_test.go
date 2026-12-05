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

// Messages is pi's reader over synthetic session chunks (testdata/messages), through the protocol as obor calls it
// (agents.MessagesOf): Q3's rows (a string prompt and obor's own, a user message's text parts with its image as
// [image], each assistant text block, a tool call's summary, a result's text parts with its image and its error mark, a
// shell execution's command and output) and none for a text+toolCall line's thinking, a thinking-only message, a
// session header, bookkeeping, a custom message shown or hidden, a bashExecution without its output, an unparseable
// line or a partial last line; each row's Off its line's offset and At its line's time; a chunk with no pi line is not
// known.
func TestMessages(t *testing.T) {
	k := pi(t, t.TempDir())
	if !k.Caps().Messages {
		t.Fatal("precondition: the manifest says messages")
	}
	for _, c := range []struct {
		file  string
		known bool
		want  []row
	}{
		{"user-string", true, []row{{role: "user", text: "hello there", line: 1},
			{role: "user", text: "[obor job T-1/1/work] call job_next", line: 2}}},
		{"user-blocks", true, []row{{role: "user", text: "from a text block\n[image]"},
			{role: "user", text: "[image]", line: 1}}},
		{"assistant-text", true, []row{{role: "assistant", text: "First block."},
			{role: "assistant", text: "Second block, one line."}}},
		{"assistant-toolcall", true, []row{
			{role: "assistant", text: "Listing them."},
			{role: "tool", text: "ls -la", id: "call_1", name: "bash"},
			{role: "tool", text: "/w/main.go", id: "call_2", name: "read"},
			{role: "tool", text: `{"job":"T-1"}`, id: "call_3", name: "mcp__obor__job_next"},
		}},
		{"thinking", true, nil},
		{"tool-result", true, []row{{role: "result", text: "ok\n[image]\n1 x 1", id: "call_1"}}},
		{"tool-result-error", true, []row{{role: "result", text: "Exit code 1\nboom", id: "call_2", err: true}}},
		{"custom-message", true, nil},
		{"bookkeeping", true, nil},
		{"bash-execution", true, []row{{role: "tool", text: "ls -la", name: "bashExecution"},
			{role: "result", text: "a.go\nb.go"}}},
		{"partial", true, []row{{role: "user", text: "whole line"}}},
		{"non-pi", false, nil},
		{"conversation", true, []row{
			{role: "user", text: "list the files", line: 1},
			{role: "assistant", text: "Listing them.", line: 2},
			{role: "tool", text: "ls", id: "call_9", name: "bash", line: 3},
			{role: "result", text: "a.go\nb.go", id: "call_9", line: 4},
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
