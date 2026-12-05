package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/testkit"
	"obor/internal/view"
)

// claudeKind is the kit's Claude kind as a project's config builds it: the kind whose rows these tests read.
func claudeKind(t *testing.T) agents.Kind {
	t.Helper()
	p := testkit.NewPlain(t)
	p.Config()
	k, ok := p.Cfg().Kind("claude")
	if !ok || !k.Caps().Messages {
		t.Fatalf("precondition: the config's claude kind reads chat rows: %v", ok)
	}
	return k
}

// claudeLine is one synthetic Claude transcript line: a user prompt of text, newline-terminated.
func claudeLine(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "sessionId": "sid-1", "timestamp": "2026-12-05T10:00:00Z",
		"message": map[string]any{"content": text}})
	return string(b) + "\n"
}

// textAt is the prompt text of the Claude line that starts at off in data ("": no line starts there).
func textAt(t *testing.T, data []byte, off int64) string {
	t.Helper()
	if off < 0 || off >= int64(len(data)) || off > 0 && data[off-1] != '\n' {
		return ""
	}
	line := data[off:]
	if i := strings.IndexByte(string(line), '\n'); i >= 0 {
		line = line[:i]
	}
	var l struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &l); err != nil {
		t.Fatalf("line at %d: %v", off, err)
	}
	return l.Message.Content
}

// pageOfFile is messagePage over the file at path, as the route reads it.
func pageOfFile(t *testing.T, path string, before int64, k agents.Kind) (MessagesPage, bool) {
	t.Helper()
	f, size, err := openTranscript(path)
	if err != nil || f == nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	page, known, err := messagePage(f, size, before, k)
	if err != nil {
		t.Fatalf("page of %s before %d: %v", path, before, err)
	}
	return page, known
}

// TestMessagePagesWalkTheFile: the last page ends at the file's last whole line (a line still being written is not
// read), its partial first line dropped so it starts at a line; each next page by start ends where the one after it
// starts; the walk ends at offset 0 with the first line; every row's off is its line's file offset; and the pages
// together are every line once, in order.
func TestMessagePagesWalkTheFile(t *testing.T) {
	t.Parallel()
	k := claudeKind(t)
	var b strings.Builder
	var want []string
	for i := range 400 { // ~440 KiB: two pages
		text := fmt.Sprintf("msg-%04d %s", i, strings.Repeat("x", 1000))
		want = append(want, text)
		b.WriteString(claudeLine(text))
	}
	whole := int64(b.Len())
	b.WriteString(`{"type":"user","sessionId":"sid-1","message":{"content":"still be`) // a partial last line
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	data := []byte(b.String())

	last, known := pageOfFile(t, path, int64(len(data)), k)
	if !known || len(last.Messages) == 0 {
		t.Fatalf("last page known %v with %d rows, want Claude's rows", known, len(last.Messages))
	}
	if last.End != whole {
		t.Errorf("last page end %d, want the last whole line's end %d (not the partial line's %d)", last.End, whole, len(data))
	}
	if lo := whole - messagePageMax; textAt(t, data, lo) != "" {
		t.Fatalf("precondition: the window's first byte %d is inside a line", lo)
	}
	if last.Start <= whole-messagePageMax || data[last.Start-1] != '\n' {
		t.Errorf("last page start %d, want the line start after the window's partial first line (%d bytes before its end %d)",
			last.Start, messagePageMax, whole)
	}
	if last.Messages[0].Off != last.Start || last.Messages[0].At == 0 {
		t.Errorf("last page's first row %+v, want the line at start %d with its time", last.Messages[0], last.Start)
	}

	var got []string
	page, pages := last, 0
	for {
		pages++
		for _, m := range page.Messages {
			if at := textAt(t, data, m.Off); at != m.Text {
				t.Fatalf("row %q off %d: the line there is %q", m.Text[:8], m.Off, at)
			}
		}
		texts := make([]string, 0, len(page.Messages))
		for _, m := range page.Messages {
			texts = append(texts, m.Text)
		}
		got = append(texts, got...)
		if page.Start == 0 {
			break
		}
		next, _ := pageOfFile(t, path, page.Start, k)
		if next.End != page.Start || next.Start >= page.Start {
			t.Fatalf("page before %d is %d..%d, want one that ends at %d and starts below it", page.Start, next.Start, next.End, page.Start)
		}
		page = next
	}
	if pages < 2 {
		t.Errorf("%d pages, want the walk to take more than one", pages)
	}
	if page.Messages[0].Off != 0 || page.Messages[0].Text != want[0] {
		t.Errorf("the walk's last page begins with %+v, want the first line at offset 0", page.Messages[0])
	}
	if !slices.Equal(got, want) {
		t.Errorf("the pages hold %d rows, want every line once in order (%d)", len(got), len(want))
	}
}

// TestMessagePageStepsOverALongLine: a line longer than messageLineMax (a 2 MiB screenshot) is a page of no rows that
// starts at the line's first byte, so the walk goes on past it; a line longer than a page but under the cap is read
// whole.
func TestMessagePageStepsOverALongLine(t *testing.T) {
	t.Parallel()
	k := claudeKind(t)
	mid := strings.Repeat("m", 600<<10)
	huge := strings.Repeat("h", 2<<20)
	lines := []string{claudeLine("first"), claudeLine(mid), claudeLine(huge), claudeLine("last")}
	data := []byte(strings.Join(lines, ""))
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	offs := []int64{0}
	for _, l := range lines {
		offs = append(offs, offs[len(offs)-1]+int64(len(l)))
	}

	p, _ := pageOfFile(t, path, int64(len(data)), k)
	if len(p.Messages) != 1 || p.Messages[0].Text != "last" || p.Start != offs[3] {
		t.Fatalf("last page %d..%d %d rows, want the last line alone from %d", p.Start, p.End, len(p.Messages), offs[3])
	}
	p, _ = pageOfFile(t, path, p.Start, k)
	if len(p.Messages) != 0 || p.Start != offs[2] || p.End != offs[3] {
		t.Fatalf("page before the last line %d..%d with %d rows, want the 2 MiB line stepped over: %d..%d, no rows",
			p.Start, p.End, len(p.Messages), offs[2], offs[3])
	}
	p, _ = pageOfFile(t, path, p.Start, k)
	if len(p.Messages) != 1 || p.Messages[0].Text != mid || p.Start != offs[1] {
		t.Fatalf("page before the long line %d..%d %d rows, want the 600 KiB line whole from %d", p.Start, p.End,
			len(p.Messages), offs[1])
	}
	p, _ = pageOfFile(t, path, p.Start, k)
	if len(p.Messages) != 1 || p.Messages[0].Text != "first" || p.Start != 0 {
		t.Fatalf("first page %d..%d %d rows, want the first line at 0", p.Start, p.End, len(p.Messages))
	}
}

// msgAgents is the four agents the flow tests read: the lead's claude session with a Claude transcript, the reviewer's
// claude session with none recorded, the integrator's agy session (a kind that reads no chat rows) over a Claude
// transcript, and the worker's claude session over a file of another format.
type msgAgents struct{ lead, reviewer, integrator, worker string }

// messagesServer is the session rig of the flow tests: a project whose serve status lists the four agents, its rows
// read counted (reads) and the transcript path and session of the lead set by setLead; the screen read counted
// (screens).
func messagesServer(t *testing.T) (s *Server, a msgAgents, lead string, setLead func(path, session string), reads, screens *atomic.Int64) {
	t.Helper()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	cfg := p.Cfg()
	a = msgAgents{cfg.AgentName("lead", ""), cfg.AgentName("reviewer", ""), cfg.AgentName("integrator", ""),
		cfg.AgentName("worker", "L-01")}
	if k, ok := cfg.Kind("agy"); !ok || k.Caps().Messages {
		t.Fatalf("precondition: the config's agy kind reads no chat rows: %v", ok)
	}
	dir := t.TempDir()
	lead = filepath.Join(dir, "lead.jsonl")
	writeFile(t, lead, claudeLine("one")+claudeLine("two")+claudeLine("three"))
	other := filepath.Join(dir, "integrator.jsonl")
	writeFile(t, other, claudeLine("one"))
	foreign := filepath.Join(dir, "worker.jsonl")
	writeFile(t, foreign, `{"kind":"another tool's line"}`+"\n")
	var mu sync.Mutex
	leadPath, leadSession := lead, "session-lead"
	setLead = func(path, session string) { mu.Lock(); leadPath, leadSession = path, session; mu.Unlock() }
	reads, screens = new(atomic.Int64), new(atomic.Int64)
	s = &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		StreamPoll: 20 * time.Millisecond,
		Screen: func(context.Context, string, string, int, bool) (launch.Screen, error) {
			screens.Add(1)
			return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
		},
		Rows: func(context.Context, string) (view.Rows, error) {
			reads.Add(1)
			cfg, err := config.Load(p.Root)
			if err != nil {
				return view.Rows{}, err
			}
			mu.Lock()
			path, session := leadPath, leadSession
			mu.Unlock()
			v := view.Project{Serve: view.Serve{Up: true, Project: true},
				Lead:  &view.Role{Role: "lead", Agent: a.lead, Status: "idle"},
				Roles: []view.Role{{Role: "reviewer", Agent: a.reviewer, Status: "idle"}, {Role: "integrator", Agent: a.integrator, Status: "idle"}},
				Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: a.worker}, AgentStatus: "working"}},
				Agents: []wire.AgentStatus{
					{Name: a.lead, Agent: "claude", Status: "idle", Session: session, Transcript: path},
					{Name: a.reviewer, Agent: "claude", Status: "idle"},
					{Name: a.integrator, Agent: "agy", Status: "idle", Session: "session-integrator", Transcript: other},
					{Name: a.worker, Agent: "claude", Lane: "L-01", Task: "T-01", Status: "working",
						Session: "session-worker", Transcript: foreign}}}
			return view.Rows{Project: v, Config: cfg}, nil
		}}
	return s, a, lead, setLead, reads, screens
}

// writeFile replaces path's text, or fails the test: a temp file beside it renamed over it, so a stream reading path
// never sees the file between a write's truncate and its content (that moment's empty file would read as a shrink).
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		t.Fatal(err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		t.Fatal(err)
	}
}

// appendFile appends text to path, or fails the test.
func appendFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// fileSize is path's size, or the test fails.
func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

// TestMessagesCan: can.messages is true for an agent whose kind reads chat rows and whose recorded transcript's last
// page is of its format, and false with no transcript, a kind without the capability or a file of another format;
// the stream's status row carries it too.
func TestMessagesCan(t *testing.T) {
	t.Parallel()
	s, a, _, _, _, _ := messagesServer(t)
	r := get(t, s.Handler(), "/api/v1/agents?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents: %d %s", r.Code, r.Body.String())
	}
	var rows []AgentRow
	decode(t, r, &rows)
	want := map[string]bool{a.lead: true, a.reviewer: false, a.integrator: false, a.worker: false}
	if len(rows) != len(want) {
		t.Fatalf("rows %+v, want the four agents", rows)
	}
	for _, row := range rows {
		if row.Can.Messages != want[row.Name] {
			t.Errorf("%s can.messages %v, want %v", row.Name, row.Can.Messages, want[row.Name])
		}
	}
	if row := statusRow(t, waitEvent(t, streamEvents(t, s, a.lead), "status", 3*time.Second)); !row.Can.Messages {
		t.Errorf("the stream's status row of %s %+v, want can.messages", a.lead, row.Can)
	}
}

// TestMessagesAPI: the route answers the page of the lead's transcript that ends at before (the file's end without
// it) with the lead's session, its last rows with limit and the page before by start; an agent with no transcript is
// 404 no_messages, an unknown one 404 no_agent, and a before that is no offset or a limit that is no positive number
// 400 bad_request.
func TestMessagesAPI(t *testing.T) {
	t.Parallel()
	s, a, lead, _, _, _ := messagesServer(t)
	h := s.Handler()
	page := func(query string) MessagesPage {
		t.Helper()
		r := get(t, h, "/api/v1/agent/messages?project=pj&agent="+a.lead+query)
		if r.Code != http.StatusOK {
			t.Fatalf("messages%s: %d %s", query, r.Code, r.Body.String())
		}
		var p MessagesPage
		decode(t, r, &p)
		return p
	}
	texts := func(p MessagesPage) []string {
		var out []string
		for _, m := range p.Messages {
			out = append(out, m.Text)
		}
		return out
	}
	size := fileSize(t, lead)
	all := page("")
	if got := texts(all); !slices.Equal(got, []string{"one", "two", "three"}) || all.Start != 0 || all.End != size {
		t.Errorf("the whole page %v %d..%d, want one two three over 0..%d", got, all.Start, all.End, size)
	}
	if all.Session != "session-lead" {
		t.Errorf("the page's session %q, want the lead's session-lead", all.Session)
	}
	last := page("&limit=1")
	if got := texts(last); !slices.Equal(got, []string{"three"}) || last.Start != all.Messages[2].Off || last.End != size ||
		last.Session != all.Session {
		t.Errorf("limit 1 %v %d..%d session %q, want three from its line %d with the session %q", got, last.Start,
			last.End, last.Session, all.Messages[2].Off, all.Session)
	}
	before := page(fmt.Sprintf("&before=%d", last.Start))
	if got := texts(before); !slices.Equal(got, []string{"one", "two"}) || before.End != last.Start {
		t.Errorf("the page before %d: %v ending %d, want one two", last.Start, got, before.End)
	}
	for _, c := range []struct {
		query, code string
		status      int
	}{
		{"&agent=" + a.reviewer, codeNoMessages, http.StatusNotFound},
		{"&agent=nobody", wire.PromptNoAgent, http.StatusNotFound},
		{"&agent=" + a.lead + "&before=-1", codeBadRequest, http.StatusBadRequest},
		{"&agent=" + a.lead + "&limit=0", codeBadRequest, http.StatusBadRequest},
	} {
		status, code, msg := refusal(t, get(t, h, "/api/v1/agent/messages?project=pj"+c.query))
		if status != c.status || code != c.code || msg == "" {
			t.Errorf("%s: %d %s %q, want %d %s with its prose", c.query, status, code, msg, c.status, c.code)
		}
	}
}

// nextEvent is the stream's next event, or the test fails after d.
func nextEvent(t *testing.T, ch <-chan sseEvent, d time.Duration) sseEvent {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("the stream ended")
		}
		return e
	case <-time.After(d):
		t.Fatalf("no event in %v", d)
	}
	return sseEvent{}
}

// messageEvent is the stream's next event as a message event: the test fails on any other event.
func messageEvent(t *testing.T, ch <-chan sseEvent) MessageEvent {
	t.Helper()
	e := nextEvent(t, ch, 3*time.Second)
	if e.name != "message" {
		t.Fatalf("event %s %s, want a message event alone", e.name, e.data)
	}
	var m MessageEvent
	if err := json.Unmarshal(e.data, &m); err != nil {
		t.Fatalf("message data %q: %v", e.data, err)
	}
	return m
}

// quiet fails when the stream sends any event within d.
func quiet(t *testing.T, ch <-chan sseEvent, d time.Duration) {
	t.Helper()
	select {
	case e := <-ch:
		t.Fatalf("event %s %s, want none", e.name, e.data)
	case <-time.After(d):
	}
}

// TestStreamMessages: a stream with want=messages first sends one message event with no rows, the transcript's end and
// the agent's session, then sends one message event with the rows of the lines the file gains (each off its file offset,
// end the new end), nothing while it is unchanged, a reset at the new end when the file shrinks and when the session's
// transcript is another file; it sends no status and reads no screen. A want that names another read is refused.
func TestStreamMessages(t *testing.T) {
	t.Parallel()
	s, a, lead, setLead, _, screens := messagesServer(t)
	status, code, _ := refusal(t, get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent="+a.lead+"&want=messages,chat"))
	if status != http.StatusBadRequest || code != codeBadRequest {
		t.Errorf("want=messages,chat: %d %s, want 400 bad_request", status, code)
	}
	ch := streamQuery(t, s, a.lead, "&want=messages")
	if m := messageEvent(t, ch); m.Messages == nil || len(m.Messages) != 0 || m.End != fileSize(t, lead) ||
		m.Session != "session-lead" || m.Reset {
		t.Errorf("the first message event %+v, want an empty messages array at the file's end %d in session-lead", m,
			fileSize(t, lead))
	}
	quiet(t, ch, 100*time.Millisecond)

	was := fileSize(t, lead)
	appendFile(t, lead, claudeLine("four"))
	m := messageEvent(t, ch)
	if len(m.Messages) != 1 || m.Messages[0].Text != "four" || m.Messages[0].Off != was || m.End != fileSize(t, lead) ||
		m.Session != "session-lead" || m.Reset {
		t.Errorf("message after a line %+v, want four at %d, end %d in session-lead", m, was, fileSize(t, lead))
	}
	quiet(t, ch, 150*time.Millisecond)

	writeFile(t, lead, claudeLine("anew"))
	if m := messageEvent(t, ch); !m.Reset || len(m.Messages) != 0 || m.End != fileSize(t, lead) ||
		m.Session != "session-lead" {
		t.Errorf("message after a shrink %+v, want a reset at %d in session-lead", m, fileSize(t, lead))
	}
	next := filepath.Join(t.TempDir(), "next.jsonl")
	writeFile(t, next, claudeLine("a")+claudeLine("b"))
	setLead(next, "session-next")
	if m := messageEvent(t, ch); !m.Reset || m.End != fileSize(t, next) || m.Session != "session-next" {
		t.Errorf("message after a new transcript %+v, want a reset at its end %d in session-next", m, fileSize(t, next))
	}
	if n := screens.Load(); n != 0 {
		t.Errorf("%d screen reads, want none for want=messages", n)
	}
}

// TestStreamMessagesFrom: a stream whose messages_from and messages_session are the client's page first sends the rows
// of the lines the file gained since that page, once; a reconnect with the last end and session sends only the lines
// gained since, so nothing is lost or repeated; an offset past the file or one that is no line start is a reset at the
// file's end, one that is no offset is refused, and another session with a line break at the client's offset is a reset
// with the new session (the case the offset alone misses).
func TestStreamMessagesFrom(t *testing.T) {
	t.Parallel()
	s, a, lead, setLead, _, _ := messagesServer(t)
	for _, from := range []string{"-1", "x"} {
		status, code, _ := refusal(t, get(t, s.Handler(),
			"/api/v1/agent/stream?project=pj&agent="+a.lead+"&want=messages&messages_from="+from))
		if status != http.StatusBadRequest || code != codeBadRequest {
			t.Errorf("messages_from=%s: %d %s, want 400 bad_request", from, status, code)
		}
	}
	r := get(t, s.Handler(), "/api/v1/agent/messages?project=pj&agent="+a.lead)
	if r.Code != http.StatusOK {
		t.Fatalf("messages: %d %s", r.Code, r.Body.String())
	}
	var page MessagesPage
	decode(t, r, &page)
	if len(page.Messages) != 3 || page.End != fileSize(t, lead) || page.Session != "session-lead" {
		t.Fatalf("precondition: the page %d..%d has %d rows in session %q, want the file's three lines in session-lead",
			page.Start, page.End, len(page.Messages), page.Session)
	}

	appendFile(t, lead, claudeLine("four"))
	ch := streamQuery(t, s, a.lead,
		fmt.Sprintf("&want=messages&messages_from=%d&messages_session=%s", page.End, page.Session))
	m := messageEvent(t, ch)
	if len(m.Messages) != 1 || m.Messages[0].Text != "four" || m.Messages[0].Off != page.End ||
		m.End != fileSize(t, lead) || m.Session != page.Session || m.Reset {
		t.Errorf("after the page and a line %+v, want four at %d, end %d in %q", m, page.End, fileSize(t, lead),
			page.Session)
	}
	quiet(t, ch, 150*time.Millisecond)

	appendFile(t, lead, claudeLine("five"))
	again := streamQuery(t, s, a.lead,
		fmt.Sprintf("&want=messages&messages_from=%d&messages_session=%s", m.End, page.Session))
	n := messageEvent(t, again)
	if len(n.Messages) != 1 || n.Messages[0].Text != "five" || n.Messages[0].Off != m.End ||
		n.End != fileSize(t, lead) || n.Session != page.Session || n.Reset {
		t.Errorf("a reconnect at %d %+v, want five at %d alone, end %d in %q", m.End, n, m.End, fileSize(t, lead),
			page.Session)
	}
	quiet(t, again, 150*time.Millisecond)

	size := fileSize(t, lead)
	for _, c := range []struct {
		name string
		from int64
	}{
		{"past the file", size + 1},
		{"inside a line", page.End + 1},
	} {
		past := streamQuery(t, s, a.lead,
			fmt.Sprintf("&want=messages&messages_from=%d&messages_session=%s", c.from, page.Session))
		if m := messageEvent(t, past); !m.Reset || len(m.Messages) != 0 || m.End != size || m.Session != page.Session {
			t.Errorf("messages_from %d (%s): %+v, want a reset at the file's end %d in %q", c.from, c.name, m, size,
				page.Session)
		}
	}

	// Another session whose first line breaks exactly at the client's offset: the offset is valid, so only the session
	// id tells the stream the page is stale.
	pad := int(page.End) - len(claudeLine(""))
	if pad <= 0 {
		t.Fatalf("precondition: the page end %d is shorter than one line", page.End)
	}
	bFirst := claudeLine(strings.Repeat("x", pad))
	if len(bFirst) != int(page.End) {
		t.Fatalf("precondition: the new session's first line is %d bytes, want a break at %d", len(bFirst), page.End)
	}
	bPath := filepath.Join(t.TempDir(), "session-b.jsonl")
	writeFile(t, bPath, bFirst+claudeLine("b-two"))
	setLead(bPath, "session-b")
	other := streamQuery(t, s, a.lead,
		fmt.Sprintf("&want=messages&messages_from=%d&messages_session=%s", page.End, page.Session))
	if m := messageEvent(t, other); !m.Reset || len(m.Messages) != 0 || m.Session != "session-b" ||
		m.End != fileSize(t, bPath) {
		t.Errorf("a page from %q then session-b %+v, want a reset at its end %d in session-b", page.Session, m,
			fileSize(t, bPath))
	}
	quiet(t, other, 150*time.Millisecond)
}

// TestStreamFollowsTheStyledScreen: the stream sends the first status and screen with its text, styled form and format,
// sends a screen when only the styled form changed (a selection's colour), never the same read again, and stops
// polling when the client goes.
func TestStreamFollowsTheStyledScreen(t *testing.T) {
	s, a, _, _, _, _ := messagesServer(t)
	var mu sync.Mutex
	screen := launch.Screen{Text: "first", Styled: "\x1b[1mfirst\x1b[0m", Format: port.FormatANSI}
	calls := 0
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return screen, nil
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.URL+"/api/v1/agent/stream?project=pj&agent="+a.lead, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("stream: %d %s", resp.StatusCode, body)
	}
	events := scanSSE(resp.Body)
	if row := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); row.Name != a.lead || row.Role != wire.RoleLead {
		t.Errorf("status %+v, want the lead's row", row)
	}
	first := screenText(t, waitEvent(t, events, "screen", 3*time.Second))
	if first.Agent != a.lead || first.Text != "first" || first.Styled != "\x1b[1mfirst\x1b[0m" ||
		first.Format != port.FormatANSI {
		t.Errorf("first screen %+v, want the lead's first read with its text, styled form and format", first)
	}
	// Only the colour moves: the same text, another styled form, and the stream sends it.
	mu.Lock()
	screen.Styled = "\x1b[7mfirst\x1b[0m"
	mu.Unlock()
	second := screenText(t, waitEvent(t, events, "screen", 3*time.Second))
	if second.Text != "first" || second.Styled != "\x1b[7mfirst\x1b[0m" {
		t.Errorf("second screen %+v, want the colour-only change with the same text", second)
	}
	// Only a change is sent: a few more polls bring no screen event at all.
	noEvent(t, events, "screen", 5*s.StreamPoll)
	cancel()
	time.Sleep(3 * s.StreamPoll) // in-flight reads finish
	mu.Lock()
	stopped := calls
	mu.Unlock()
	time.Sleep(5 * s.StreamPoll)
	mu.Lock()
	after := calls
	mu.Unlock()
	if after != stopped {
		t.Errorf("the screen read ran %d times, then %d after the client left: the stream still polls", stopped, after)
	}
}

// TestStreamScreenWithoutAStyledForm: the session rig's terminal has no styled read, so its screen is the text alone,
// format text; a change of that text still sends the next screen.
func TestStreamScreenWithoutAStyledForm(t *testing.T) {
	s, a, _, _, _, _ := messagesServer(t)
	var mu sync.Mutex
	text := "first"
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		mu.Lock()
		defer mu.Unlock()
		// The adapter answers its text in the styled slot too; web sends the text alone.
		return launch.Screen{Text: text, Styled: text, Format: port.FormatText}, nil
	}
	events := streamEvents(t, s, a.lead)
	if row := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); row.Name != a.lead {
		t.Fatalf("status %+v, want the lead's row", row)
	}
	got := screenText(t, waitEvent(t, events, "screen", 3*time.Second))
	if got.Text != "first" || got.Styled != "" || got.Format != port.FormatText {
		t.Errorf("screen %+v, want the text alone in format %q", got, port.FormatText)
	}
	mu.Lock()
	text = "second"
	mu.Unlock()
	if got := screenText(t, waitEvent(t, events, "screen", 3*time.Second)); got.Text != "second" || got.Format != port.FormatText {
		t.Errorf("screen after a text change %+v, want the new text in format %q", got, port.FormatText)
	}
}

// TestScreenChrome: on the same Claude screen, the stream's screen event and the screen route carry chrome for an agent
// the status read lists as Claude (its rule's area), and the event has no chrome key for one listed as a kind without
// the call (agy).
func TestScreenChrome(t *testing.T) {
	s, a, _, _, _, _ := messagesServer(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "screens", "herdr-claude-idle.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: string(b), Format: port.FormatText}, nil
	}
	cfg, err := config.Load(s.Projects()[0].Root)
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := cfg.Kind("agy"); !ok || k.Caps().Chrome {
		t.Fatalf("precondition: the config's agy kind has no Chrome call: %v", ok)
	}
	want := agents.Chrome{From: 35, To: 41}
	got := screenText(t, waitEvent(t, streamEvents(t, s, a.lead), "screen", 3*time.Second))
	if got.Text != string(b) || got.Chrome == nil || *got.Chrome != want {
		t.Errorf("the Claude lead's screen chrome %+v, want %+v", got.Chrome, want)
	}
	e := waitEvent(t, streamEvents(t, s, a.integrator), "screen", 3*time.Second)
	var keys map[string]any
	if err := json.Unmarshal(e.data, &keys); err != nil || keys["text"] != string(b) {
		t.Fatalf("the agy integrator's screen %s (%v), want the same text", e.data, err)
	}
	if _, ok := keys["chrome"]; ok {
		t.Errorf("the agy integrator's screen carries chrome: %s", keys["chrome"])
	}
	r := get(t, s.Handler(), "/api/v1/agent/screen?project=pj&agent="+a.lead)
	var route ScreenText
	decode(t, r, &route)
	if r.Code != http.StatusOK || route.Chrome == nil || *route.Chrome != want {
		t.Errorf("the screen route for the lead: %d, chrome %+v; want %+v", r.Code, route.Chrome, want)
	}
}

// TestStreamMessagesRecoveryClears: a transcript read that fails sends one unavailable (unreadable, read messages); the
// first read that succeeds again with nothing gained sends a message event with no rows at the file's current end, in
// the same session and no reset, so the client knows its messages are current again; then nothing while it is
// unchanged.
func TestStreamMessagesRecoveryClears(t *testing.T) {
	t.Parallel()
	s, a, lead, _, _, _ := messagesServer(t)
	ch := streamQuery(t, s, a.lead, "&want=messages")
	if m := messageEvent(t, ch); m.End != fileSize(t, lead) || m.Reset {
		t.Fatalf("precondition: the first message event %+v starts at the file's end %d", m, fileSize(t, lead))
	}
	if err := os.Chmod(lead, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(lead, 0o644) })
	if f, err := os.Open(lead); err == nil {
		f.Close()
		t.Fatal("precondition: a file of mode 0 cannot be opened (the test runs as a user that is not root)")
	}
	e := nextEvent(t, ch, 3*time.Second)
	if code, read, _ := unavailableEvent(t, e); e.name != "unavailable" || code != codeUnreadable || read != readMessages {
		t.Fatalf("event %s %s while the transcript cannot be read, want unavailable unreadable for messages", e.name, e.data)
	}
	quiet(t, ch, 100*time.Millisecond)
	if err := os.Chmod(lead, 0o644); err != nil {
		t.Fatal(err)
	}
	if m := messageEvent(t, ch); m.Messages == nil || len(m.Messages) != 0 || m.End != fileSize(t, lead) ||
		m.Session != "session-lead" || m.Reset {
		t.Errorf("the message event after the recovery %+v, want no rows at the file's end %d in session-lead", m,
			fileSize(t, lead))
	}
	quiet(t, ch, 100*time.Millisecond)
}

// TestStreamChromeOnlyOnAChangedText: the stream finds the screen's input area again only when the text changed: polls
// over the same text call the chrome rule once, while the screen event still carries the rule's area, and a new text
// calls it again.
func TestStreamChromeOnlyOnAChangedText(t *testing.T) {
	t.Parallel()
	s, a, _, _, _, screens := messagesServer(t)
	var mu sync.Mutex
	text := "first"
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		screens.Add(1)
		mu.Lock()
		defer mu.Unlock()
		return launch.Screen{Text: text, Format: port.FormatText}, nil
	}
	var calls atomic.Int64
	area := agents.Chrome{From: 1, To: 2}
	s.chrome = func(view.Rows, string, string) *agents.Chrome {
		calls.Add(1)
		c := area
		return &c
	}
	ch := streamQuery(t, s, a.lead, "&want=screen")
	if got := screenText(t, waitEvent(t, ch, "screen", 3*time.Second)); got.Text != "first" || got.Chrome == nil ||
		*got.Chrome != area {
		t.Fatalf("first screen %+v, want the text with the rule's area", got)
	}
	start := screens.Load()
	deadline := time.Now().Add(3 * time.Second)
	for screens.Load() < start+3 && time.Now().Before(deadline) {
		time.Sleep(s.StreamPoll)
	}
	if n := screens.Load(); n < start+3 {
		t.Fatalf("precondition: the stream read the same screen again: %d reads", n)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d chrome rule calls over %d reads of one text, want 1", n, screens.Load())
	}
	mu.Lock()
	text = "second"
	mu.Unlock()
	if got := screenText(t, waitEvent(t, ch, "screen", 3*time.Second)); got.Text != "second" || got.Chrome == nil {
		t.Errorf("screen after a text change %+v, want the new text with the rule's area", got)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("%d chrome rule calls after a text change, want 2", n)
	}
}
