package kind_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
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

// Messages is OpenCode's reader over the plugin's synthetic session files (testdata/messages), through the protocol as
// obor calls it (agents.MessagesOf): a session file mixing token and message lines yields a row per message line (a
// user prompt, an assistant block whole, a shell call's command, a file tool's path, another tool's input JSON
// compacted, a result's text and its error mark) and none for a token line, a message line with no known role, an
// unparseable line or a partial last line; each row's Off its line's offset and At its line's time. A file of token
// lines only is known with no rows; a chunk with neither is not known.
func TestMessages(t *testing.T) {
	k := opencode(t, t.TempDir())
	if !k.Caps().Messages {
		t.Fatal("precondition: the manifest says messages")
	}
	for _, c := range []struct {
		file  string
		known bool
		want  []row
	}{
		{"session", true, []row{
			{role: "user", text: "[obor job T-1/1/work] call job_next", line: 0},
			{role: "assistant", text: "Listing them.\nThen reading.", line: 2},
			{role: "tool", text: "ls -la", id: "call_1", name: "shell", line: 3},
			{role: "result", text: "a.go\nb.go", id: "call_1", line: 4},
			{role: "tool", text: "/w/a.go", id: "call_2", name: "read", line: 5},
			{role: "result", text: "File not found: /w/a.go", id: "call_2", err: true, line: 6},
			{role: "tool", text: `{"job":"T-1"}`, id: "call_3", name: "obor_job_next", line: 7},
			{role: "assistant", text: "Done.", line: 11},
		}},
		{"tokens", true, nil},
		{"other", false, nil},
	} {
		chunk := readChunk(t, c.file)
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

// The message lines leave a session file's context as its token lines alone give it: the last token line's count and
// time, a message line after it notwithstanding.
func TestContextSkipsMessageLines(t *testing.T) {
	k := opencode(t, t.TempDir())
	chunk := readChunk(t, "session")
	var tokens []string
	for _, l := range strings.Split(string(chunk), "\n") {
		if strings.Contains(l, `"tokens"`) {
			tokens = append(tokens, l)
		}
	}
	if len(tokens) != 2 || !bytes.Contains(chunk, []byte(`"obor":"msg"`)) {
		t.Fatalf("precondition: the file mixes two token lines with message lines, got %d token lines", len(tokens))
	}
	want, ok := k.Context([]byte(strings.Join(tokens, "\n") + "\n"))
	if !ok || want.Tokens != 11007 {
		t.Fatalf("precondition: the token lines alone read 11007, got %+v, %v", want, ok)
	}
	got, ok := k.Context(chunk)
	if !ok || got != want {
		t.Errorf("Context of the mixed file = %+v, %v; want the token lines' %+v", got, ok, want)
	}
}

// readChunk is testdata/messages/<name>.jsonl.
func readChunk(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "messages", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lineOff is the byte offset of line i (from 0) in chunk.
func lineOff(chunk []byte, i int) int {
	off := 0
	for ; i > 0; i-- {
		off += bytes.IndexByte(chunk[off:], '\n') + 1
	}
	return off
}
