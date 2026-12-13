package web

// The list feed: every registered project's agent rows and what needs the owner, read narrow (view.LoadRows per
// project: serve's answer, the config and the store's lane rows; no git and no ps) and served as one stream, so the
// page's shell needs one poll, never one per project. /api/v1/agents without project lists the rows,
// /api/v1/attention the items, and /api/v1/feed/stream sends both, each when it changes.

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/view"
)

// feedStreamPath is the list feed's stream: its response flushes per event, so gzipHandler never compresses it.
const feedStreamPath = "/api/v1/feed/stream"

// readAgents is the feed's read name in its unavailable event: the rows read, whose status a down serve empties.
const readAgents = "agents"

// The attention items' kinds: a needs-you fact in force, or an agent waiting for the owner.
const (
	attentionNeedsYou = "needs_you"
	attentionWaiting  = "waiting"
)

// Attention is one item of /api/v1/attention and the feed's attention event: its project, its kind (needs_you: serve's
// needs-you fact; waiting: an agent whose pane is blocked at a prompt or that serve says waits on the owner), the agent
// (waiting only), whether that agent's pane is blocked at a prompt (waiting only: it needs the owner; false: a recorded
// wait on the owner alone, which waits for the owner), the task (a needs-you fact's, or a waiting agent's lane's), why
// it needs the owner, since when (epoch seconds; 0: unknown), and the console's route that shows it.
type Attention struct {
	Project string `json:"project"`
	Kind    string `json:"kind"`
	Agent   string `json:"agent,omitempty"`
	Blocked bool   `json:"blocked,omitempty"`
	Task    string `json:"task,omitempty"`
	Why     string `json:"why"`
	Since   int64  `json:"since,omitempty"`
	URL     string `json:"url"`
}

// feedDown is one project whose state the feed cannot read now: serve is down (wire.PromptServeDown: its rows are there
// without status and it has no attention items) or the read failed (codeUnreadable: the project is left out).
type feedDown struct {
	project string
	code    string
	why     string
}

// feed is one poll of every registered project: the rows in the machine's project order, each naming its project, the
// attention items newest first, and the projects whose state could not be read.
type feed struct {
	rows  []AgentRow
	items []Attention
	down  []feedDown
}

// feedRead is the feed's read: one narrow rows read per registered project, never the overview.
func (s *Server) feedRead(ctx context.Context, now int64) feed {
	f := feed{rows: []AgentRow{}, items: []Attention{}}
	for _, p := range s.projects() {
		pctx, cancel := context.WithTimeout(ctx, askTimeout)
		read, err := s.rowsRead(pctx, p.Root)
		cancel()
		if err != nil {
			f.down = append(f.down, feedDown{project: p.Name, code: codeUnreadable, why: err.Error()})
			continue
		}
		rows := agentRows(read, now)
		for i := range rows {
			rows[i].Project = p.Name
		}
		f.rows = append(f.rows, rows...)
		if serveDown(read.Project) {
			f.down = append(f.down, feedDown{project: p.Name, code: wire.PromptServeDown, why: serveDownMsg(read.Project)})
			continue
		}
		f.items = append(f.items, attentionOf(p.Name, rows, read.Project, now)...)
	}
	slices.SortStableFunc(f.items, func(a, b Attention) int { return cmp.Compare(b.Since, a.Since) })
	return f
}

// attentionOf is one project's attention items: serve's needs-you facts, then the agents waiting for the owner (blocked
// at a prompt or a recorded wait), each with the console's route that shows it.
func attentionOf(name string, rows []AgentRow, v view.Project, now int64) []Attention {
	out := []Attention{}
	for _, n := range v.NeedsYou {
		out = append(out, Attention{Project: name, Kind: attentionNeedsYou, Task: n.Task, Why: n.Reason,
			Since: n.Since, URL: needsURL(name, n.Task)})
	}
	for _, w := range waitingOf(v, now) {
		out = append(out, Attention{Project: name, Kind: attentionWaiting, Agent: w.Agent, Blocked: w.Blocked,
			Task: laneTaskOf(rows, w.Agent), Why: waitingWhy(w), Since: w.Since, URL: AgentURL(name, w.Agent)})
	}
	return out
}

// waitingWhy is a waiting agent's line: serve's recorded wait on the owner, else its pane's note, else the plain line
// ("needs you" at a dialog, "waiting for you" for a recorded wait).
func waitingWhy(w Waiting) string {
	if w.WaitsWhy != "" {
		return w.WaitsWhy
	}
	if w.Note != "" {
		return w.Note
	}
	if w.Blocked {
		return "needs you"
	}
	return "waiting for you"
}

// laneTaskOf is a waiting agent's lane task from its row ("" when it has none).
func laneTaskOf(rows []AgentRow, agent string) string {
	for _, r := range rows {
		if r.Name == agent {
			return r.Task
		}
	}
	return ""
}

// AgentURL is an agent's console route, TaskURL a task's and ProjectURL a project's: the page's hash routes,
// escaped as href builds them. obor web open builds its --target page with them, so a click opens one of the
// page's own routes and nothing else.
func AgentURL(project, agent string) string {
	return "#/a/" + url.PathEscape(project) + "/" + url.PathEscape(agent)
}

func TaskURL(project, task string) string {
	return "#/t/" + url.PathEscape(project) + "/" + url.PathEscape(task)
}

func ProjectURL(project string) string {
	return "#/p/" + url.PathEscape(project)
}

// needsURL is the console's route of a needs-you item: its task's page, or the project page for the project's own
// needs-you (the loop's error, the nightly's red).
func needsURL(project, task string) string {
	if task == event.LoopTask || task == event.NightlyTask {
		return ProjectURL(project)
	}
	return TaskURL(project, task)
}

// FeedCursor is the feed's cursor event: a project and the seq of its store's newest record (no store: 0).
type FeedCursor struct {
	Project string `json:"project"`
	Seq     int64  `json:"seq"`
}

// feedCursors is every registered project's newest seq, read from its store alone; a project whose store cannot be
// read is left out until it can.
func (s *Server) feedCursors() []FeedCursor {
	out := []FeedCursor{}
	for _, p := range s.projects() {
		seq, err := storeSeq(p.Root)
		if err != nil {
			continue
		}
		out = append(out, FeedCursor{Project: p.Name, Seq: seq})
	}
	return out
}

// attentionAPI is /api/v1/attention: the machine's needs-you items and waiting agents, newest first. A project whose
// serve is down has no items. Each project's read has its own askTimeout under the request's context: a slow project
// never spends another's budget.
func (s *Server) attentionAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.feedRead(r.Context(), s.feedTime().Unix()).items)
}

// feedStreamAPI is /api/v1/feed/stream: the list feed as server-sent events. It sends `cursor` per project (FeedCursor),
// the first time and when its seq changes, from a read of every project's store alone about every 300 ms: a page reads
// itself again when its project's seq passes the one it read past, so the page holds this one stream and no poll of its
// own per project. Beside it, about every two seconds, every project's narrow read sends `agents` with every project's
// rows and `attention` with the items, each the first time and then only when its JSON changes. A project whose serve is
// down contributes its rows without status and no items, and the stream sends `unavailable` with serve_down once per
// failure spell, naming its project; a project whose read fails is left out and sends unavailable with unreadable once,
// also naming its project. Each read takes the clock and the change key leaves out the since values that come from a
// pane's age, so a live age and the two clocks' rounding never resend an unchanged list. The two reads never wait on
// each other: a slow project's status delays no cursor.
func (s *Server) feedStreamAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, "a stream needs a flushing response")
		return
	}
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sent := feedSent{w: w, fl: fl, failing: map[string]bool{}, seqs: map[string]int64{}}
	if !sent.cursors(s.feedCursors()) {
		return
	}
	reads := s.feedReads(ctx)
	tick := time.NewTicker(s.cursorPoll())
	defer tick.Stop()
	for { // the one writer of the response
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !sent.cursors(s.feedCursors()) {
				return
			}
		case f := <-reads:
			if !sent.feed(f) {
				return
			}
		}
	}
}

// feedReads is the feed's reads: one at once, the next feedPoll after the last one's result is taken; the channel
// carries each result until ctx ends. A slow read holds only this goroutine.
func (s *Server) feedReads(ctx context.Context) <-chan feed {
	out := make(chan feed)
	go func() {
		for {
			f := s.feedRead(ctx, s.feedTime().Unix())
			select {
			case out <- f:
			case <-ctx.Done():
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.feedPoll()):
			}
		}
	}()
	return out
}

// feedSent is what one feed stream has sent, so an event goes out only when it changes.
type feedSent struct {
	w  http.ResponseWriter
	fl http.Flusher

	seqs                      map[string]int64 // project → the seq its last cursor event sent
	failing                   map[string]bool  // project → its failure spell's unavailable is sent
	agents, attention         string           // the change keys last sent
	sentAgents, sentAttention bool
}

// cursors sends each project's cursor event whose seq is new or changed. False when the client is gone.
func (e *feedSent) cursors(cs []FeedCursor) bool {
	for _, c := range cs {
		if last, ok := e.seqs[c.Project]; ok && last == c.Seq {
			continue
		}
		if !writeEvent(e.w, e.fl, "cursor", c) {
			return false
		}
		e.seqs[c.Project] = c.Seq
	}
	return true
}

// feed sends what one feed read changed: unavailable for each project newly down, then agents and attention when their
// keys differ from the last sent. False when the client is gone.
func (e *feedSent) feed(f feed) bool {
	down := map[string]bool{}
	for _, d := range f.down {
		down[d.project] = true
		if !e.failing[d.project] {
			if !writeEvent(e.w, e.fl, "unavailable", Unavailable{Code: d.code, Read: readAgents,
				Project: d.project, Error: d.project + ": " + d.why}) {
				return false
			}
		}
		e.failing[d.project] = true
	}
	for name := range e.failing {
		if !down[name] {
			delete(e.failing, name)
		}
	}
	if agents := agentsKey(f.rows); agents != e.agents || !e.sentAgents {
		if !writeEvent(e.w, e.fl, "agents", f.rows) {
			return false
		}
		e.agents, e.sentAgents = agents, true
	}
	if attention := attentionKey(f.items); attention != e.attention || !e.sentAttention {
		if !writeEvent(e.w, e.fl, "attention", f.items) {
			return false
		}
		e.attention, e.sentAttention = attention, true
	}
	return true
}

// marshalString is v's JSON (a failed marshal: "", which never equals a sent value).
func marshalString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// agentsKey is the agents event's change key: the rows' JSON with each since zeroed. A row's since is serve's age of the
// pane back from the poll's clock, so a live age moving and the serve/web clock rounding apart by a second would change
// it with nothing else changed; a changed since alone is no event. The next real change sends the current since.
func agentsKey(rows []AgentRow) string {
	key := make([]AgentRow, len(rows))
	for i, r := range rows {
		r.Since = 0
		key[i] = r
	}
	return marshalString(key)
}

// attentionKey is the attention event's change key: the items' JSON with a waiting item's since zeroed, since that is
// the pane's age back from the clock like a row's; a needs-you fact's since is the fact's own time and stays in the key.
func attentionKey(items []Attention) string {
	key := make([]Attention, len(items))
	for i, a := range items {
		if a.Kind == attentionWaiting {
			a.Since = 0
		}
		key[i] = a
	}
	return marshalString(key)
}

// feedTime is the feed's clock: Server.clock when a test supplies one (its rows' fake ages grow with it), time.Now
// otherwise.
func (s *Server) feedTime() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// feedPoll is how often the feed stream reads the agents and the attention items.
func (s *Server) feedPoll() time.Duration {
	if s.FeedPoll > 0 {
		return s.FeedPoll
	}
	return 2 * time.Second
}

// cursorPoll is how often the feed stream reads the projects' newest seqs.
func (s *Server) cursorPoll() time.Duration {
	if s.CursorPoll > 0 {
		return s.CursorPoll
	}
	return 300 * time.Millisecond
}
