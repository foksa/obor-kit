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

// Messages is Claude's reader over synthetic transcript chunks (testdata/messages), through the protocol as obor
// calls it (agents.MessagesOf): Q3's rows (a typed or obor prompt, text blocks, each assistant text block on its own,
// a tool call's summary, a result's text parts with an image as [image], an error result) and none for isMeta, a
// compact summary, each tag echo, thinking, a sidechain, bookkeeping, an unparseable line or a partial last line;
// each row's Off is its line's offset and At its line's time; a chunk with no Claude line is not known.
func TestMessages(t *testing.T) {
	k := claude(t)
	if !k.Caps().Messages {
		t.Fatal("precondition: the manifest says messages")
	}
	for _, c := range []struct {
		file  string
		known bool
		want  []row
	}{
		{"user-string", true, []row{{role: "user", text: "hello there"},
			{role: "user", text: "[obor job T-1/1/work] call job_next", line: 1}}},
		{"user-blocks", true, []row{{role: "user", text: "from a text block"}}},
		{"meta", true, nil},
		{"compact-summary", true, nil},
		{"tag-echoes", true, nil},
		{"assistant-text", true, []row{{role: "assistant", text: "First block."},
			{role: "assistant", text: "Second block, same message id.", line: 1}}},
		{"thinking", true, nil},
		{"tool-use", true, []row{{role: "tool", text: "go test ./...", id: "toolu_1", name: "Bash"},
			{role: "tool", text: "/w/main.go", id: "toolu_2", name: "Read", line: 1},
			{role: "tool", text: `{"pattern":"func main","path":"/w"}`, id: "toolu_3", name: "Grep", line: 2}}},
		{"tool-result-string", true, []row{{role: "result", text: "ok  \tobor/x\t0.2s", id: "toolu_1"}}},
		{"tool-result-image", true, []row{{role: "result", text: "Screenshot taken\n[image]\n1 x 1", id: "toolu_4"}}},
		{"tool-result-error", true, []row{{role: "result", text: "Exit code 1\nboom", id: "toolu_5", err: true}}},
		{"sidechain", true, nil},
		{"bookkeeping", true, nil},
		{"file-history", true, nil},
		{"conversation", true, []row{{role: "user", text: "list the files", line: 1},
			{role: "assistant", text: "Listing them.", line: 3},
			{role: "tool", text: "ls", id: "toolu_9", name: "Bash", line: 6},
			{role: "result", text: "a.go\nb.go", id: "toolu_9", line: 7}}},
		{"partial", true, []row{{role: "user", text: "whole line"}}},
		{"no-claude", false, nil},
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
