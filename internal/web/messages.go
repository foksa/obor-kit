package web

// An agent's chat rows over v1: /api/v1/agent/messages pages its session's transcript backward by byte offset, a
// stream with messages in its want sends the rows of each whole line the file gains from messages_from or from the end
// its first event carries, and an agent row's can.messages says whether either works. The transcript is the file
// serve's status names for the agent (wire.AgentStatus.Transcript), read by the kind serve's status names
// (wire.AgentStatus.Agent) through agents.MessagesOf; serve reads no transcript for this. Offsets and pages are pure
// over the file's bytes (messagePage, messageGrowth over an io.ReaderAt).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/view"
)

// codeNoMessages is the refusal of the messages route for an agent with no chat rows to read: no transcript or session
// recorded, or a kind that is unknown or reads none.
const codeNoMessages = "no_messages"

const (
	// messagePageMax is how many bytes one page reads back from its end; a line longer than that is read whole.
	messagePageMax = 256 << 10
	// messageLineMax is the longest line read: a longer one (a screenshot's base64) is stepped over, its bytes
	// skipped and no rows read from it, so it never stalls a page.
	messageLineMax = 1 << 20
	// messageGrowthMax is the most bytes the stream reads of what the file gained in one poll.
	messageGrowthMax = 4 << 20
	// messageScan is the step a scan for a line's start or end reads.
	messageScan = 64 << 10
)

// MessageRow is one chat row of an agent's transcript: who (role: user, assistant, tool or result), its text, when
// (epoch seconds; absent: its line names no time), off, the byte offset of its line in the file, a tool call's and its
// result's id, a tool's name, whether the tool failed and whether the text was cut (agents.MessageCut).
type MessageRow struct {
	Role  string `json:"role"`
	Text  string `json:"text"`
	At    int64  `json:"at,omitempty"`
	Off   int64  `json:"off"`
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Error bool   `json:"error,omitempty"`
	Cut   bool   `json:"cut,omitempty"`
}

// MessagesPage is /api/v1/agent/messages' answer: the agent's session id (the token a stream's messages_session is
// compared with), the rows of the whole lines between start and end (byte offsets of the file). The page before it is
// asked with before=start; start 0 is the file's first page.
type MessagesPage struct {
	Session  string       `json:"session"`
	Messages []MessageRow `json:"messages"`
	Start    int64        `json:"start"`
	End      int64        `json:"end"`
}

// MessageEvent is a stream's message event: the agent and its session id, the rows of the whole lines the transcript
// gained, and end, the offset after them. Messages is an empty array, never absent, on an event with no rows that is no
// reset, so a client learns where its next events follow. Reset: the file shrank, the agent's session is another one,
// or the client's messages_from is past the file or not at a line start; the rows shown are stale, and the stream goes
// on from end, the new file's end (a client reads the page before it from the route).
type MessageEvent struct {
	Agent    string       `json:"agent"`
	Session  string       `json:"session"`
	Messages []MessageRow `json:"messages,omitempty"`
	End      int64        `json:"end"`
	Reset    bool         `json:"reset,omitempty"`
}

// MarshalJSON writes e: messages is an empty array when e has no rows and is no reset, never absent, so the stream's
// first event tells a client the offset its later events follow.
func (e MessageEvent) MarshalJSON() ([]byte, error) {
	if e.Reset {
		return json.Marshal(struct {
			Agent   string `json:"agent"`
			Session string `json:"session"`
			End     int64  `json:"end"`
			Reset   bool   `json:"reset"`
		}{e.Agent, e.Session, e.End, true})
	}
	rows := e.Messages
	if rows == nil {
		rows = []MessageRow{}
	}
	return json.Marshal(struct {
		Agent    string       `json:"agent"`
		Session  string       `json:"session"`
		Messages []MessageRow `json:"messages"`
		End      int64        `json:"end"`
	}{e.Agent, e.Session, rows, e.End})
}

// errNoMessages is an agent whose chat rows cannot be read: no transcript or session, or a kind that is unknown or
// reads none.
var errNoMessages = errors.New("no chat rows to read")

// transcriptOf is agent's transcript file, its session id and the kind that reads it, from serve's status in read:
// errNoMessages (wrapped, with why) when serve's status names no transcript or session for it, or its kind is unknown
// or reads no chat rows.
func transcriptOf(read view.Rows, agent string) (path, session string, k agents.Kind, err error) {
	for _, a := range read.Project.Agents {
		if a.Name != agent {
			continue
		}
		if a.Transcript == "" {
			return "", "", nil, fmt.Errorf("%w: %s has no transcript recorded", errNoMessages, agent)
		}
		if a.Session == "" {
			return "", "", nil, fmt.Errorf("%w: %s has no session recorded", errNoMessages, agent)
		}
		k, ok := read.Config.Kind(a.Agent)
		if !ok {
			return "", "", nil, fmt.Errorf("%w: %s's kind %q is unknown", errNoMessages, agent, a.Agent)
		}
		if !k.Caps().Messages {
			return "", "", nil, fmt.Errorf("%w: kind %s reads no chat rows", errNoMessages, a.Agent)
		}
		return a.Transcript, a.Session, k, nil
	}
	return "", "", nil, fmt.Errorf("%w: serve's status lists no pane of %s", errNoMessages, agent)
}

// messagePage is the page of r (size bytes) that ends at before: the rows of the whole lines in up to messagePageMax
// bytes back from the last line end at or before before, the first line dropped when it begins before them (unless it
// is the file's first). A line longer than the page is read whole, or stepped over (no rows; start its first byte)
// when longer than messageLineMax, so every page but the file's first ends with start below end. known: a line of the
// page is of k's format.
func messagePage(r io.ReaderAt, size, before int64, k agents.Kind) (page MessagesPage, known bool, err error) {
	before = min(max(before, 0), size)
	end, err := lineEndBefore(r, before)
	if err != nil {
		return MessagesPage{}, false, err
	}
	page = MessagesPage{Messages: []MessageRow{}, Start: end, End: end}
	if end == 0 {
		return page, false, nil
	}
	lo := end - messagePageMax
	if lo <= 0 {
		lo = 0
	} else {
		lo-- // one byte more: a newline there makes the window's first line whole
	}
	buf := make([]byte, end-lo)
	if _, err := r.ReadAt(buf, lo); err != nil {
		return MessagesPage{}, false, err
	}
	start := lo
	if lo > 0 {
		start = lo + int64(bytes.IndexByte(buf, '\n')) + 1 // buf ends with a newline: one is always found
	}
	if start == end { // the window is the tail of one line longer than the page: read it whole, or step over it
		if start, err = lineEndBefore(r, lo); err != nil {
			return MessagesPage{}, false, err
		}
		if end-start > messageLineMax {
			page.Start = start
			return page, false, nil
		}
		buf = make([]byte, end-start)
		if _, err := r.ReadAt(buf, start); err != nil {
			return MessagesPage{}, false, err
		}
	} else {
		buf = buf[start-lo:]
	}
	page.Messages, known = messageRows(k, buf, start)
	page.Start = start
	return page, known, nil
}

// messageGrowth is what r (size bytes) gained after from, an offset at a line start: the rows of the whole lines
// after from, read up to messageGrowthMax bytes, and end, the offset after the last of them (from: none is whole yet).
// A line longer than the read is stepped over once its end is written.
func messageGrowth(r io.ReaderAt, size, from int64, k agents.Kind) ([]MessageRow, int64, error) {
	if size <= from {
		return nil, from, nil
	}
	buf := make([]byte, min(size-from, messageGrowthMax))
	if _, err := r.ReadAt(buf, from); err != nil {
		return nil, from, err
	}
	if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
		rows, _ := messageRows(k, buf[:i+1], from)
		return rows, from + int64(i) + 1, nil
	}
	if from+int64(len(buf)) == size {
		return nil, from, nil // the one line after from is still being written
	}
	end, found, err := lineEndAfter(r, size, from+int64(len(buf)))
	if err != nil || !found {
		return nil, from, err // the long line is still being written
	}
	return nil, end, nil
}

// messageRows is k's rows of chunk (whole lines, its first byte at base in the file), each with its line's file
// offset; a line longer than messageLineMax is stepped over. known: a line of chunk is of k's format.
func messageRows(k agents.Kind, chunk []byte, base int64) ([]MessageRow, bool) {
	rows, known := []MessageRow{}, false
	read := func(part []byte, at int) {
		if len(part) == 0 {
			return
		}
		msgs, ok := agents.MessagesOf(k, part)
		known = known || ok
		for _, m := range msgs {
			rows = append(rows, messageRow(m, base+int64(at)))
		}
	}
	from := 0
	for off := 0; off < len(chunk); {
		n := bytes.IndexByte(chunk[off:], '\n')
		if n < 0 {
			break
		}
		if n > messageLineMax {
			read(chunk[from:off], from)
			from = off + n + 1
		}
		off += n + 1
	}
	read(chunk[from:], from)
	return rows, known
}

// messageRow is m as v1 sends it, its offset moved by base (the file offset of the part m was read from).
func messageRow(m agents.Message, base int64) MessageRow {
	row := MessageRow{Role: m.Role, Text: m.Text, Off: base + int64(m.Off), ID: m.ID, Name: m.Name, Error: m.Error, Cut: m.Cut}
	if !m.At.IsZero() {
		row.At = m.At.Unix()
	}
	return row
}

// lineEndBefore is the offset after the last newline of r before off (0: none).
func lineEndBefore(r io.ReaderAt, off int64) (int64, error) {
	buf := make([]byte, messageScan)
	for off > 0 {
		lo := max(off-messageScan, 0)
		b := buf[:off-lo]
		if _, err := r.ReadAt(b, lo); err != nil {
			return 0, err
		}
		if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
			return lo + int64(i) + 1, nil
		}
		off = lo
	}
	return 0, nil
}

// lineEndAfter is the offset after the first newline of r (size bytes) at or after off; found false: none is written
// yet.
func lineEndAfter(r io.ReaderAt, size, off int64) (end int64, found bool, err error) {
	buf := make([]byte, messageScan)
	for off < size {
		b := buf[:min(size-off, messageScan)]
		if _, err := r.ReadAt(b, off); err != nil {
			return 0, false, err
		}
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			return off + int64(i) + 1, true, nil
		}
		off += int64(len(b))
	}
	return 0, false, nil
}

// limitRows is rows' last limit (0: all), widened to every row of the first kept row's line, and the page's start
// moved to that line: the page before it then reads the rows left out.
func limitRows(page MessagesPage, limit int) MessagesPage {
	if limit <= 0 || len(page.Messages) <= limit {
		return page
	}
	i := len(page.Messages) - limit
	for i > 0 && page.Messages[i-1].Off == page.Messages[i].Off {
		i--
	}
	if i == 0 {
		return page
	}
	page.Messages, page.Start = page.Messages[i:], page.Messages[i].Off
	return page
}

// openTranscript is path's file and size: a missing file is size 0 with a nil file (a session that has written
// nothing yet).
func openTranscript(path string) (*os.File, int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

// messagesAPI is /api/v1/agent/messages?project=<name>&agent=<name>&before=<offset>&limit=<n>: the page of the agent's
// transcript that ends at before (absent: the file's end) and names the agent's session, its last limit rows (absent:
// all; a line's rows stay together). An agent the read does not list is no_agent, one whose rows cannot be read (no
// transcript or session, a missing file, an unknown kind or one that reads none) no_messages, a down serve serve_down,
// a query value it cannot take bad_request, and a read that fails unreadable.
func (s *Server) messagesAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	agent := q.Get("agent")
	if agent == "" {
		refuseV1(w, http.StatusBadRequest, wire.PromptNoAgent, "missing agent")
		return
	}
	before, limit := int64(-1), 0
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			refuseV1(w, http.StatusBadRequest, codeBadRequest, "before is no offset: "+v)
			return
		}
		before = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			refuseV1(w, http.StatusBadRequest, codeBadRequest, "limit is no positive number: "+v)
			return
		}
		limit = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	read, err := s.rowsRead(ctx, p.Root)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, err.Error())
		return
	}
	if serveDown(read.Project) {
		refuseV1(w, http.StatusServiceUnavailable, wire.PromptServeDown, serveDownMsg(read.Project))
		return
	}
	if _, found := agentRowIn(read, agent, time.Now().Unix()); !found {
		refuseV1(w, http.StatusNotFound, wire.PromptNoAgent, "no such agent: "+agent)
		return
	}
	path, session, k, err := transcriptOf(read, agent)
	if err != nil {
		refuseV1(w, http.StatusNotFound, codeNoMessages, err.Error())
		return
	}
	f, size, err := openTranscript(path)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, err.Error())
		return
	}
	if f == nil {
		refuseV1(w, http.StatusNotFound, codeNoMessages, "no transcript file: "+path)
		return
	}
	defer f.Close()
	if before < 0 {
		before = size
	}
	page, _, err := messagePage(f, size, before, k)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, err.Error())
		return
	}
	page.Session = session
	writeJSON(w, http.StatusOK, limitRows(page, limit))
}

// messagesKnown caches can.messages' file read: whether a transcript's last page is of its kind's format, per path,
// kind and size, so a poll of an unchanged file does not parse it again.
type messagesKnown struct {
	mu sync.Mutex
	m  map[knownKey]bool
}

// knownKey is one read of messagesKnown: the file, the kind that reads it and the file's size.
type knownKey struct {
	path, kind string
	size       int64
}

// knownCap bounds messagesKnown: past it the cache starts over (a project has a few sessions at a time).
const knownCap = 256

// known is whether path's last page is of k's format (false: a missing file, or one that cannot be read).
func (c *messagesKnown) known(path string, k agents.Kind) bool {
	f, size, err := openTranscript(path)
	if err != nil || f == nil {
		return false
	}
	defer f.Close()
	key := knownKey{path: path, kind: k.Name(), size: size}
	c.mu.Lock()
	v, hit := c.m[key]
	c.mu.Unlock()
	if hit {
		return v
	}
	_, v, err = messagePage(f, size, size, k)
	if err != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= knownCap {
		c.m = map[knownKey]bool{}
	}
	c.m[key] = v
	return v
}

// withMessages sets each row's can.messages: its kind reads chat rows, serve's status names its transcript and the
// file's last page is of the kind's format.
func (s *Server) withMessages(read view.Rows, rows []AgentRow) []AgentRow {
	for i := range rows {
		if path, _, k, err := transcriptOf(read, rows[i].Name); err == nil {
			rows[i].Can.Messages = s.known.known(path, k)
		}
	}
	return rows
}

// messageFollow is a stream's messages read: the transcript and session it follows, the offset after its last whole
// line read, and, before the first poll, the client's page end (messages_from) and session (messages_session) to check
// it against.
type messageFollow struct {
	path      string
	session   string // the agent's session last poll read
	end       int64
	started   bool
	from      int64
	hasFrom   bool
	client    string // the client's messages_session
	hasClient bool
}

// poll is the event the transcript's change since the last poll sends (nil: none). The first poll starts the follow:
// a client session that is not the agent's current one is a reset at the file's end; with messages_from it sends the
// whole lines after that offset (none: no event); without it, it sends a message event with no rows and the file's end,
// so the client knows where its later events follow. An offset past the file or not at a line start is a reset too.
// After the first, a new path, another session or a file shorter than end is a reset at the new end; new whole lines
// are a message event with their rows. A file that does not exist yet is empty.
func (f *messageFollow) poll(agent, session, path string, k agents.Kind) (*MessageEvent, error) {
	file, size, err := openTranscript(path)
	if err != nil {
		return nil, err
	}
	if file != nil {
		defer file.Close()
	}
	if !f.started {
		end, err := messageEnd(file, size)
		if err != nil {
			return nil, err
		}
		f.path, f.session, f.started = path, session, true
		if f.hasClient && f.client != session {
			f.end = end
			return &MessageEvent{Agent: agent, Session: session, End: end, Reset: true}, nil
		}
		if !f.hasFrom {
			f.end = end
			return &MessageEvent{Agent: agent, Session: session, End: end}, nil
		}
		f.end = f.from
		if f.from > size {
			f.end = end
			return &MessageEvent{Agent: agent, Session: session, End: end, Reset: true}, nil
		}
		start, err := atLineStart(file, f.from)
		if err != nil {
			return nil, err
		}
		if !start {
			f.end = end
			return &MessageEvent{Agent: agent, Session: session, End: end, Reset: true}, nil
		}
	} else if path != f.path || session != f.session || size < f.end {
		end, err := messageEnd(file, size)
		if err != nil {
			return nil, err
		}
		f.path, f.session, f.end = path, session, end
		return &MessageEvent{Agent: agent, Session: session, End: end, Reset: true}, nil
	}
	if file == nil || size == f.end {
		return nil, nil
	}
	rows, end, err := messageGrowth(file, size, f.end, k)
	if err != nil || end == f.end {
		return nil, err
	}
	f.end = end
	return &MessageEvent{Agent: agent, Session: session, Messages: rows, End: end}, nil
}

// messageEnd is the offset after f's last whole line (size bytes): 0 for a transcript that does not exist, or has none.
func messageEnd(f *os.File, size int64) (int64, error) {
	if f == nil {
		return 0, nil
	}
	return lineEndBefore(f, size)
}

// atLineStart is whether off is a line's first byte of f: 0 is, otherwise the byte before it is a newline. A transcript
// that does not exist yet has no line but its offset 0.
func atLineStart(f *os.File, off int64) (bool, error) {
	if off == 0 {
		return true, nil
	}
	if f == nil {
		return false, nil
	}
	var b [1]byte
	if _, err := f.ReadAt(b[:], off-1); err != nil {
		return false, err
	}
	return b[0] == '\n', nil
}
