package web

// The list feed's tests: every registered project's rows and attention items from narrow reads, and the one stream that
// sends them when they change.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/testkit"
	"obor/internal/view"
)

// feedClock is the feed's fake clock: the test moves it, and the fakes' pane ages grow with it, as serve's ages grow
// with the real clock.
type feedClock struct {
	mu   sync.Mutex
	unix int64
}

func (c *feedClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Unix(c.unix, 0)
}

func (c *feedClock) add(seconds int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unix += seconds
}

// feedState is the feed's injected narrow read: each project root's view (a test changes it mid-stream) and its config,
// loaded from the project as view.LoadRows loads it, with every live pane's age as serve reports it at the fake
// clock's now (now less the pane's start).
type feedState struct {
	mu       sync.Mutex
	clock    *feedClock
	projects map[string]*testkit.Project // root -> project
	views    map[string]view.Project     // root -> the view the narrow read builds from
	starts   map[string]map[string]int64 // root -> agent -> its pane status's start (epoch seconds)
	wobble   bool                        // serve's age a second off, as two clocks' rounding can be
	reads    int
}

func (f *feedState) rows(_ context.Context, root string) (view.Rows, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	p, ok := f.projects[root]
	if !ok {
		return view.Rows{}, fmt.Errorf("no project at %s", root)
	}
	cfg, err := config.Load(p.Root)
	if err != nil {
		return view.Rows{}, err
	}
	return view.Rows{Project: f.aged(root, f.views[root], f.clock.now().Unix()), Config: cfg}, nil
}

// aged is v with each live pane's age as serve reports it now: now less its start, a second off while wobble is on.
func (f *feedState) aged(root string, v view.Project, now int64) view.Project {
	age := func(agent string) (int64, bool) {
		start, ok := f.starts[root][agent]
		if !ok {
			return 0, false
		}
		n := now - start
		if f.wobble {
			n--
		}
		return max(n, 0), true
	}
	if v.Lead != nil {
		if n, ok := age(v.Lead.Agent); ok {
			v.Lead.Age = n
		}
	}
	for i := range v.Roles {
		if n, ok := age(v.Roles[i].Agent); ok {
			v.Roles[i].Age = n
		}
	}
	for i := range v.Agents {
		if n, ok := age(v.Agents[i].Name); ok {
			v.Agents[i].Age = n
		}
	}
	return v
}

// setWobble makes the fakes' ages a second off serve's clock, as the two clocks' rounding can leave them.
func (f *feedState) setWobble(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wobble = on
}

// readCount is how many narrow reads the feed ran.
func (f *feedState) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// start is the pane status's start of agent in the project at root.
func (f *feedState) start(root, agent string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts[root][agent]
}

// feedFixture is three projects: pj has a lead and a lane worker at work with two needs-you facts, px has a lead, a
// working reviewer and a lane worker waiting on the owner, and pd's serve is down (its lane row stays, without status).
type feedFixture struct {
	a, b, d *testkit.Project
	state   *feedState
	s       *Server
	aview   view.Project
	bview   view.Project
	dview   view.Project
	aLead   string
	aWorker string
	bLead   string
	bRev    string
	bWorker string
	dWorker string
}

func newFeedFixture(t *testing.T) *feedFixture {
	t.Helper()
	a := testkit.NewPlain(t)
	a.PlainLane("L-01", "task/T-01")
	a.Config(testkit.Set("project.agent_prefix", "pa"))
	b := testkit.NewPlain(t)
	b.PlainLane("L-01", "task/T-09")
	b.Config(testkit.Set("project.agent_prefix", "pb"))
	d := testkit.NewPlain(t)
	d.PlainLane("L-01", "task/T-04")
	d.Config(testkit.Set("project.agent_prefix", "pd"))
	f := &feedFixture{a: a, b: b, d: d}
	f.aLead, f.aWorker = a.Cfg().AgentName("lead", ""), a.Cfg().AgentName("worker", "L-01")
	f.bLead, f.bRev, f.bWorker = b.Cfg().AgentName("lead", ""), b.Cfg().AgentName("reviewer", ""),
		b.Cfg().AgentName("worker", "L-01")
	f.dWorker = d.Cfg().AgentName("worker", "L-01")
	if f.aLead == "" || f.aWorker == "" || f.bLead == "" || f.bRev == "" || f.bWorker == "" || f.dWorker == "" {
		t.Fatalf("precondition: every fixture project names its agents: %+v", f)
	}
	f.aview = view.Project{
		Serve:  view.Serve{Up: true, Project: true},
		Lead:   &view.Role{Role: "lead", Agent: f.aLead, Status: "idle", Age: 120},
		Lanes:  []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: f.aWorker}, AgentStatus: "working"}},
		Agents: []wire.AgentStatus{{Name: f.aWorker, Lane: "L-01", Task: "T-01", Status: "working", Age: 30}},
		NeedsYou: []view.NeedsYou{
			{Task: "T-02", Reason: "held: decide the API", Since: 400},
			{Task: event.LoopTask, Reason: "loop: a drive step failed", Since: 100},
		},
	}
	f.bview = view.Project{
		Serve: view.Serve{Up: true, Project: true},
		Lead:  &view.Role{Role: "lead", Agent: f.bLead, Status: "idle", Age: 50},
		Roles: []view.Role{{Role: "reviewer", Agent: f.bRev, Status: "working", Age: 10}},
		Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-09", Agent: f.bWorker}, AgentStatus: "working"}},
		Agents: []wire.AgentStatus{
			{Name: f.bRev, Status: "working", Age: 10},
			{Name: f.bWorker, Lane: "L-01", Task: "T-09", Status: "working", Age: 20,
				Waits: &wire.WaitStatus{Why: "interrupted by the owner: resume its task", Since: 900}},
		},
	}
	f.dview = view.Project{Serve: view.Serve{Error: "obor serve is not running"},
		Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-04", Agent: f.dWorker}}}}
	clock := &feedClock{unix: time.Now().Unix()}
	starts := map[string]map[string]int64{a.Root: {}, b.Root: {}, d.Root: {}}
	for root, v := range map[string]view.Project{a.Root: f.aview, b.Root: f.bview, d.Root: f.dview} {
		if v.Lead != nil {
			starts[root][v.Lead.Agent] = clock.unix - v.Lead.Age
		}
		for _, r := range v.Roles {
			starts[root][r.Agent] = clock.unix - r.Age
		}
		for _, a := range v.Agents {
			starts[root][a.Name] = clock.unix - a.Age
		}
	}
	f.state = &feedState{
		clock:    clock,
		projects: map[string]*testkit.Project{a.Root: a, b.Root: b, d.Root: d},
		views:    map[string]view.Project{a.Root: f.aview, b.Root: f.bview, d.Root: f.dview},
		starts:   starts}
	f.s = &Server{Projects: func() []project.Project {
		return []project.Project{{Name: "pj", Root: a.Root}, {Name: "px", Root: b.Root}, {Name: "pd", Root: d.Root}}
	}, Rows: f.state.rows}
	f.s.clock = clock.now
	return f
}

// view is the test's current view of the project at root.
func (f *feedFixture) view(root string) view.Project {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	return f.state.views[root]
}

// set is the view the narrow read builds from root now.
func (f *feedFixture) set(root string, v view.Project) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.views[root] = v
}

// TestFeedAgentsAcrossProjects: /api/v1/agents without project lists every registered project's rows in the machine's
// order, each naming its project, and a project whose serve is down still contributes its lanes' rows, without status.
// The per-project route never names the project on a row.
func TestFeedAgentsAcrossProjects(t *testing.T) {
	f := newFeedFixture(t)
	r := get(t, f.s.Handler(), "/api/v1/agents")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents: %d %s", r.Code, r.Body.String())
	}
	var rows []AgentRow
	decode(t, r, &rows)
	want := []struct{ project, name, status string }{
		{"pj", f.aLead, "idle"},
		{"pj", f.aWorker, "working"},
		{"px", f.bLead, "idle"},
		{"px", f.bRev, "working"},
		{"px", f.bWorker, "working"},
		{"pd", f.dWorker, ""},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows %+v, want each project's lead, roles and lane agents", rows)
	}
	for i, w := range want {
		g := rows[i]
		if g.Project != w.project || g.Name != w.name || g.Status != w.status {
			t.Errorf("row %d %+v, want %s of %s with status %q", i, g, w.name, w.project, w.status)
		}
		if w.status == "" && (g.Since != 0 || g.Note != "") {
			t.Errorf("%s of %s %+v, want no status, since or note while its serve is down", w.name, w.project, g)
		}
	}
	r = get(t, f.s.Handler(), "/api/v1/agents?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents?project=pj: %d %s", r.Code, r.Body.String())
	}
	var one []AgentRow
	decode(t, r, &one)
	for _, row := range one {
		if row.Project != "" {
			t.Errorf("the per-project route names the project on %s's row: %+v", row.Name, row)
		}
	}
}

// TestFeedCanMessages: the machine-wide list and the feed's first agents event say can.messages for a readable Claude
// transcript, as the project route does, and false for a row without one, a kind that reads no chat rows and a file of
// another format.
func TestFeedCanMessages(t *testing.T) {
	t.Parallel()
	s, a, _, _, _, _ := messagesServer(t)
	r := get(t, s.Handler(), "/api/v1/agents")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents: %d %s", r.Code, r.Body.String())
	}
	var rows []AgentRow
	decode(t, r, &rows)
	want := map[string]bool{a.lead: true, a.reviewer: false, a.integrator: false, a.worker: false}
	if len(rows) != len(want) {
		t.Fatalf("the machine-wide list %+v, want the four agents", rows)
	}
	for _, row := range rows {
		if row.Can.Messages != want[row.Name] {
			t.Errorf("%s can.messages %v, want %v", row.Name, row.Can.Messages, want[row.Name])
		}
	}

	s.FeedPoll = 20 * time.Millisecond
	first := afterCursors(t, feedBurst(t, feedStream(t, s), 3*time.Second, 5*s.FeedPoll))
	if got, names := namesOf(first), []string{"agents", "attention"}; !slices.Equal(got, names) {
		t.Fatalf("the first events %v, want %v", got, names)
	}
	fed := feedRows(t, first[0])
	if len(fed) != len(want) {
		t.Fatalf("the first agents event %+v, want the four agents", fed)
	}
	for _, row := range fed {
		if row.Can.Messages != want[row.Name] {
			t.Errorf("the feed's %s can.messages %v, want %v", row.Name, row.Can.Messages, want[row.Name])
		}
	}
}

// TestFeedStreamsMessagesTurn: when the lead's transcript becomes readable the feed sends an agents event with
// can.messages true, and none while it stays true.
func TestFeedStreamsMessagesTurn(t *testing.T) {
	t.Parallel()
	s, a, lead, _, _, _ := messagesServer(t)
	s.FeedPoll = 20 * time.Millisecond
	writeFile(t, lead, `{"kind":"another tool's line"}`+"\n")
	events := feedStream(t, s)
	first := afterCursors(t, feedBurst(t, events, 3*time.Second, 5*s.FeedPoll))
	if got, want := namesOf(first), []string{"agents", "attention"}; !slices.Equal(got, want) {
		t.Fatalf("the first events %v, want %v", got, want)
	}
	if row := feedRow(t, feedRows(t, first[0]), a.lead); row.Can.Messages {
		t.Fatalf("the lead's row %+v, want can.messages false while its file has none of Claude's lines", row)
	}

	appendFile(t, lead, claudeLine("one"))
	next := feedBurst(t, events, 3*time.Second, 5*s.FeedPoll)
	if got, want := namesOf(next), []string{"agents"}; !slices.Equal(got, want) {
		t.Fatalf("when a Claude line appears the events %v, want %v", got, want)
	}
	if row := feedRow(t, feedRows(t, next[0]), a.lead); !row.Can.Messages {
		t.Errorf("the lead's row %+v, want can.messages true", row)
	}
	if again := feedBurst(t, events, 10*s.FeedPoll, 5*s.FeedPoll); len(again) != 0 {
		t.Errorf("the stream sent %v with can.messages unchanged", namesOf(again))
	}
}

// TestFeedAttention: /api/v1/attention lists serve's needs-you facts and the agents waiting for the owner, newest
// first, each with the console route that shows it: a waiting agent's console, a task's page, or the project page for
// the project's own needs-you. A project whose serve is down has no items.
func TestFeedAttention(t *testing.T) {
	f := newFeedFixture(t)
	r := get(t, f.s.Handler(), "/api/v1/attention")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/attention: %d %s", r.Code, r.Body.String())
	}
	var items []Attention
	decode(t, r, &items)
	want := []Attention{
		{Project: "px", Kind: attentionWaiting, Agent: f.bWorker, Task: "T-09",
			Why: "interrupted by the owner: resume its task", Since: 900, URL: "#/a/px/" + f.bWorker},
		{Project: "pj", Kind: attentionNeedsYou, Task: "T-02", Why: "held: decide the API", Since: 400,
			URL: "#/t/pj/T-02"},
		{Project: "pj", Kind: attentionNeedsYou, Task: event.LoopTask, Why: "loop: a drive step failed", Since: 100,
			URL: "#/p/pj"},
	}
	if len(items) != len(want) {
		t.Fatalf("attention %+v, want the waiting worker and pj's two facts, newest first", items)
	}
	for i, w := range want {
		if items[i] != w {
			t.Errorf("attention[%d] %+v, want %+v", i, items[i], w)
		}
	}
	if slices.ContainsFunc(items, func(a Attention) bool { return a.Project == "pd" }) {
		t.Errorf("attention %+v, want none from the down project", items)
	}
}

// TestFeedAttentionBlocked: a waiting item says `blocked: true` when the agent's pane is blocked at a dialog (it needs
// the owner) and carries no `blocked` field for a recorded wait on the owner alone (it waits for the owner).
func TestFeedAttentionBlocked(t *testing.T) {
	f := newFeedFixture(t)
	v := f.view(f.b.Root)
	lead := *v.Lead
	lead.Status, lead.Note = "blocked", "question: Layout"
	v.Lead = &lead
	f.set(f.b.Root, v)
	r := get(t, f.s.Handler(), "/api/v1/attention")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/attention: %d %s", r.Code, r.Body.String())
	}
	var items []map[string]any
	decode(t, r, &items)
	byAgent := map[string]map[string]any{}
	for _, it := range items {
		if it["kind"] == attentionWaiting {
			byAgent[it["agent"].(string)] = it
		}
	}
	blocked, waits := byAgent[f.bLead], byAgent[f.bWorker]
	if blocked == nil || waits == nil {
		t.Fatalf("attention %v, want waiting items for the blocked lead and the worker's recorded wait", items)
	}
	if blocked["blocked"] != true || blocked["why"] != "question: Layout" {
		t.Errorf("the blocked lead's item %v, want blocked: true with its pane's note", blocked)
	}
	if _, ok := waits["blocked"]; ok {
		t.Errorf("the recorded wait's item %v, want no blocked field", waits)
	}
}

// TestFeedStreamSendsOnChange: the feed stream sends `agents` and `attention` once, then only the changed one: a new
// needs-you fact sends attention alone and a status change agents alone, with no overview built (no git, no process
// scan) for any of it.
func TestFeedStreamSendsOnChange(t *testing.T) {
	f := newFeedFixture(t)
	f.set(f.d.Root, view.Project{Serve: view.Serve{Up: true, Project: true}}) // pd is up: this test changes pj mid-stream
	var built, git int
	f.s.Build = func(context.Context, string) (view.Project, error) { built++; return view.Project{}, nil }
	f.s.Git = func(context.Context, string, ...string) (string, error) { git++; return "", nil }
	f.s.Process = func(string) func(context.Context, string) (port.ProcessInfo, error) { return nil }
	f.s.FeedPoll = 20 * time.Millisecond
	events := feedStream(t, f.s)

	first := afterCursors(t, feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll))
	if got, want := namesOf(first), []string{"agents", "attention"}; !slices.Equal(got, want) {
		t.Fatalf("the first events %v, want %v", got, want)
	}
	if rows := feedRows(t, first[0]); len(rows) != 5 || rows[0].Project != "pj" || rows[4].Project != "px" {
		t.Errorf("the first agents event %+v, want the five rows of pj and px", rows)
	}
	if items := feedItems(t, first[1]); len(items) != 3 {
		t.Errorf("the first attention event %+v, want the three items", items)
	}

	// serve's ages grow with the clock between polls; an unchanged pane is no event even then.
	f.state.clock.add(2)
	if again := feedBurst(t, events, 10*f.s.FeedPoll, 5*f.s.FeedPoll); len(again) != 0 {
		t.Errorf("the stream sent %v while only the panes' ages grew", namesOf(again))
	}
	// serve's age a second off web's clock moves only a since: still no event, and turning it off is no event either.
	f.state.setWobble(true)
	if again := feedBurst(t, events, 10*f.s.FeedPoll, 5*f.s.FeedPoll); len(again) != 0 {
		t.Errorf("the stream sent %v while a since only rounded a second", namesOf(again))
	}
	f.state.setWobble(false)
	if again := feedBurst(t, events, 10*f.s.FeedPoll, 5*f.s.FeedPoll); len(again) != 0 {
		t.Errorf("the stream sent %v when the rounding ended", namesOf(again))
	}

	v := f.view(f.a.Root)
	v.NeedsYou = append(slices.Clone(v.NeedsYou), view.NeedsYou{Task: "T-03", Reason: "held: a review question", Since: 500})
	f.set(f.a.Root, v)
	next := feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := namesOf(next), []string{"attention"}; !slices.Equal(got, want) {
		t.Fatalf("after a new needs-you fact the events %v, want %v", got, want)
	}
	if items := feedItems(t, next[0]); len(items) != 4 || items[1].Task != "T-03" {
		t.Errorf("the changed attention %+v, want T-03 newest after the wait", items)
	}

	v = f.view(f.a.Root)
	v.Lead = &view.Role{Role: "lead", Agent: f.aLead, Status: "working", Age: 5}
	f.set(f.a.Root, v)
	next = feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := namesOf(next), []string{"agents"}; !slices.Equal(got, want) {
		t.Fatalf("after a status change the events %v, want %v", got, want)
	}
	rows := feedRows(t, next[0])
	if rows[0].Status != "working" {
		t.Errorf("the changed agents event starts with %+v, want pj's lead working", rows[0])
	}
	if start := f.state.start(f.a.Root, f.aLead); rows[0].Since != start {
		t.Errorf("the changed row's since %d, want its start %d: the poll's clock, not the stream's start", rows[0].Since, start)
	}

	if again := feedBurst(t, events, 10*f.s.FeedPoll, 5*f.s.FeedPoll); len(again) != 0 {
		t.Errorf("the stream sent %v with no change", namesOf(again))
	}
	if built != 0 || git != 0 {
		t.Errorf("the feed built the overview %d times and ran %d git calls; want the narrow rows read only", built, git)
	}
	if f.state.readCount() == 0 {
		t.Errorf("the feed never ran its narrow rows read")
	}
}

// TestFeedStreamSendsCursors: the stream starts with one cursor event per project, before its agents, carrying the
// project's newest seq (no store: 0); a record landing in one project's store sends that project's cursor again and
// nothing for the others, and no record sends no cursor.
func TestFeedStreamSendsCursors(t *testing.T) {
	f := newFeedFixture(t)
	f.set(f.d.Root, view.Project{Serve: view.Serve{Up: true, Project: true}}) // pd is up: no unavailable among the events
	addEvent(t, f.a.Root, "T-01", event.StepSendback, event.KindFact, event.ClassFact, map[string]any{"note": "fix x"})
	seq := newestSeq(t, f.a.Root)
	if seq == 0 {
		t.Fatal("precondition: pj's store has a record")
	}
	f.s.FeedPoll = 20 * time.Millisecond
	f.s.CursorPoll = 20 * time.Millisecond
	events := feedStream(t, f.s)

	first := feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := namesOf(first), []string{"cursor", "cursor", "cursor", "agents", "attention"}; !slices.Equal(got, want) {
		t.Fatalf("the first events %v, want %v", got, want)
	}
	want := []FeedCursor{{Project: "pj", Seq: seq}, {Project: "px", Seq: 0}, {Project: "pd", Seq: 0}}
	if got := feedCursorsOf(t, first[:3]); !slices.Equal(got, want) {
		t.Errorf("the first cursors %+v, want %+v", got, want)
	}
	if again := feedBurst(t, events, 10*f.s.FeedPoll, 5*f.s.FeedPoll); len(again) != 0 {
		t.Errorf("the stream sent %v with no record", namesOf(again))
	}

	addEvent(t, f.b.Root, "T-09", event.StepSendback, event.KindFact, event.ClassFact, map[string]any{"note": "fix y"})
	next := feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := feedCursorsOf(t, next), []FeedCursor{{Project: "px", Seq: newestSeq(t, f.b.Root)}}; !slices.Equal(got, want) {
		t.Errorf("after a record in px the events %v (cursors %+v), want px's cursor alone %+v", namesOf(next), got, want)
	}
	addEvent(t, f.a.Root, "T-01", event.StepSendback, event.KindFact, event.ClassFact, map[string]any{"note": "fix z"})
	next = feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := feedCursorsOf(t, next), []FeedCursor{{Project: "pj", Seq: seq + 1}}; !slices.Equal(got, want) {
		t.Errorf("after a record in pj the events %v (cursors %+v), want pj's cursor alone %+v", namesOf(next), got, want)
	}
}

// TestFeedStreamCursorHasItsOwnCadence: a record written after the first burst sends its cursor within half a second
// while the agents read is an hour apart, so the cursor never rides on that read; the default cursor poll is 300 ms.
func TestFeedStreamCursorHasItsOwnCadence(t *testing.T) {
	f := newFeedFixture(t)
	f.set(f.d.Root, view.Project{Serve: view.Serve{Up: true, Project: true}})
	if got := (&Server{}).cursorPoll(); got != 300*time.Millisecond {
		t.Errorf("the default cursor poll %v, want 300ms", got)
	}
	f.s.FeedPoll = time.Hour
	f.s.CursorPoll = 20 * time.Millisecond
	events := feedStream(t, f.s)
	if first := feedBurst(t, events, 3*time.Second, 100*time.Millisecond); len(first) != 5 {
		t.Fatalf("the first events %v, want the three cursors, agents and attention", namesOf(first))
	}

	addEvent(t, f.a.Root, "T-01", event.StepSendback, event.KindFact, event.ClassFact, map[string]any{"note": "fix x"})
	next := feedBurst(t, events, 500*time.Millisecond, 100*time.Millisecond)
	if got, want := feedCursorsOf(t, next), []FeedCursor{{Project: "pj", Seq: newestSeq(t, f.a.Root)}}; !slices.Equal(got, want) {
		t.Errorf("within 500ms of a record in pj the events %v (cursors %+v), want pj's cursor alone %+v", namesOf(next), got, want)
	}
}

// TestFeedStreamCursorsNeverWaitOnTheFeedRead: while the feed's read of a project's status hangs, a new record's cursor
// still comes on time.
func TestFeedStreamCursorsNeverWaitOnTheFeedRead(t *testing.T) {
	f := newFeedFixture(t)
	f.set(f.d.Root, view.Project{Serve: view.Serve{Up: true, Project: true}})
	rows := f.s.Rows
	var hang atomic.Bool
	entered := make(chan struct{}, 1)
	f.s.Rows = func(ctx context.Context, root string) (view.Rows, error) {
		if hang.Load() {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return view.Rows{}, ctx.Err()
		}
		return rows(ctx, root)
	}
	f.s.FeedPoll = 20 * time.Millisecond
	f.s.CursorPoll = 20 * time.Millisecond
	events := feedStream(t, f.s)
	if first := feedBurst(t, events, 3*time.Second, 100*time.Millisecond); len(first) != 5 {
		t.Fatalf("the first events %v, want the three cursors, agents and attention", namesOf(first))
	}

	hang.Store(true)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("precondition: the feed's next read never reached the hanging status read")
	}
	addEvent(t, f.b.Root, "T-09", event.StepSendback, event.KindFact, event.ClassFact, map[string]any{"note": "fix y"})
	next := feedBurst(t, events, 500*time.Millisecond, 100*time.Millisecond)
	if got, want := feedCursorsOf(t, next), []FeedCursor{{Project: "px", Seq: newestSeq(t, f.b.Root)}}; !slices.Equal(got, want) {
		t.Errorf("with the feed read hanging, the events %v (cursors %+v), want px's cursor alone %+v", namesOf(next), got, want)
	}
}

// feedCursorsOf decodes events that are all cursor events, or the test fails.
func feedCursorsOf(t *testing.T, events []sseEvent) []FeedCursor {
	t.Helper()
	out := []FeedCursor{}
	for _, e := range events {
		if e.name != "cursor" {
			t.Fatalf("event %s %s among %v, want cursor events only", e.name, e.data, namesOf(events))
		}
		var c FeedCursor
		if err := json.Unmarshal(e.data, &c); err != nil {
			t.Fatalf("cursor data %q: %v", e.data, err)
		}
		out = append(out, c)
	}
	return out
}

// afterCursors is a stream's first events past its leading cursor events (TestFeedStreamSendsCursors pins them): a
// first burst with none fails.
func afterCursors(t *testing.T, events []sseEvent) []sseEvent {
	t.Helper()
	i := 0
	for i < len(events) && events[i].name == "cursor" {
		i++
	}
	if i == 0 {
		t.Fatalf("the first events %v, want the cursor events first", namesOf(events))
	}
	return events[i:]
}

// TestFeedReadFailureIsUnreadable: a project whose rows read fails is left out of the feed and listed down with
// unreadable and the read's prose, never disabled; the other projects are read as before.
func TestFeedReadFailureIsUnreadable(t *testing.T) {
	f := newFeedFixture(t)
	rows := f.s.Rows
	f.s.Rows = func(ctx context.Context, root string) (view.Rows, error) {
		if root == f.b.Root {
			return view.Rows{}, errors.New("config: cannot read the project")
		}
		return rows(ctx, root)
	}
	got := f.s.feedRead(context.Background(), time.Now().Unix())
	i := slices.IndexFunc(got.down, func(d feedDown) bool { return d.project == "px" })
	if i < 0 {
		t.Fatalf("down %+v, want px listed", got.down)
	}
	if d := got.down[i]; d.code != codeUnreadable || d.why != "config: cannot read the project" {
		t.Errorf("px down %+v, want code %q and the read's prose", d, codeUnreadable)
	}
	if slices.ContainsFunc(got.rows, func(r AgentRow) bool { return r.Project == "px" }) {
		t.Errorf("rows %+v, want none of px", got.rows)
	}
	if !slices.ContainsFunc(got.rows, func(r AgentRow) bool { return r.Project == "pj" }) {
		t.Errorf("rows %+v, want pj's rows still read", got.rows)
	}
}

// TestFeedStreamServeDownIsUnavailable: a project whose serve goes down sends one unavailable with serve_down and read
// agents, its rows stay without status, its attention items go, and nothing is repeated while it stays down; its
// recovery sends the rows and the items again without another unavailable.
func TestFeedStreamServeDownIsUnavailable(t *testing.T) {
	f := newFeedFixture(t)
	f.set(f.d.Root, view.Project{Serve: view.Serve{Up: true, Project: true}}) // only px goes down here
	f.s.FeedPoll = 20 * time.Millisecond
	events := feedStream(t, f.s)
	if first := afterCursors(t, feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)); !slices.Equal(namesOf(first), []string{"agents", "attention"}) {
		t.Fatalf("the first events %v, want agents and attention", namesOf(first))
	}

	f.set(f.b.Root, view.Project{Serve: view.Serve{Error: "obor serve is not running"},
		Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-09", Agent: f.bWorker}}}})
	next := feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := namesOf(next), []string{"unavailable", "agents", "attention"}; !slices.Equal(got, want) {
		t.Fatalf("when px goes down the events %v, want %v", got, want)
	}
	if code, read, msg := unavailableEvent(t, next[0]); code != wire.PromptServeDown || read != readAgents ||
		!strings.Contains(msg, "px") {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and px's serve prose", code, read, msg, wire.PromptServeDown, readAgents)
	}
	if u := feedUnavailable(t, next[0]); u.Project != "px" {
		t.Errorf("unavailable project %q, want %q", u.Project, "px")
	}
	rows := feedRows(t, next[1])
	if i := slices.IndexFunc(rows, func(r AgentRow) bool { return r.Project == "px" }); i < 0 || len(rows) != 3 {
		t.Fatalf("the rows while px is down %+v, want px's lane agent without the lead and reviewer", rows)
	} else if rows[i].Status != "" || rows[i].Name != f.bWorker {
		t.Errorf("px's row while down %+v, want its lane agent without status", rows[i])
	}
	if items := feedItems(t, next[2]); slices.ContainsFunc(items, func(a Attention) bool { return a.Project == "px" }) {
		t.Errorf("attention while px is down %+v, want none from it", items)
	}
	if again := feedBurst(t, events, 10*f.s.FeedPoll, 5*f.s.FeedPoll); len(again) != 0 {
		t.Errorf("while px stays down the stream sent %v, want no repetition", namesOf(again))
	}

	f.set(f.b.Root, f.bview)
	next = feedBurst(t, events, 3*time.Second, 5*f.s.FeedPoll)
	if got, want := namesOf(next), []string{"agents", "attention"}; !slices.Equal(got, want) {
		t.Errorf("when px recovers the events %v, want %v without another unavailable", got, want)
	}
}

// feedStream starts the feed stream on s and returns its events; it asks for gzip, which the stream must never use. The
// test's cleanup ends it.
func feedStream(t *testing.T, s *Server) <-chan sseEvent {
	t.Helper()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+feedStreamPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("feed stream: %d", resp.StatusCode)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		t.Errorf("the feed stream with Accept-Encoding gzip: Content-Encoding %q, want none", enc)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("feed stream Content-Type %q, want text/event-stream", ct)
	}
	return scanSSE(resp.Body)
}

// feedBurst is the events one change sends: it waits up to wait for the first, then reads until the stream is quiet for
// quiet (no event: an empty slice).
func feedBurst(t *testing.T, ch <-chan sseEvent, wait, quiet time.Duration) []sseEvent {
	t.Helper()
	var out []sseEvent
	select {
	case e, ok := <-ch:
		if !ok {
			return out
		}
		out = append(out, e)
	case <-time.After(wait):
		return out
	}
	timer := time.NewTimer(quiet)
	defer timer.Stop()
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, e)
			timer.Reset(quiet)
		case <-timer.C:
			return out
		}
	}
}

// namesOf is events' names in order.
func namesOf(events []sseEvent) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.name)
	}
	return out
}

// feedRows decodes an agents event's rows.
func feedRows(t *testing.T, e sseEvent) []AgentRow {
	t.Helper()
	var rows []AgentRow
	if err := json.Unmarshal(e.data, &rows); err != nil {
		t.Fatalf("agents data %q: %v", e.data, err)
	}
	return rows
}

// feedItems decodes an attention event's items.
func feedItems(t *testing.T, e sseEvent) []Attention {
	t.Helper()
	var items []Attention
	if err := json.Unmarshal(e.data, &items); err != nil {
		t.Fatalf("attention data %q: %v", e.data, err)
	}
	return items
}

// feedRow is name's row of an agents event's rows, or the test fails.
func feedRow(t *testing.T, rows []AgentRow, name string) AgentRow {
	t.Helper()
	i := slices.IndexFunc(rows, func(r AgentRow) bool { return r.Name == name })
	if i < 0 {
		t.Fatalf("no row for %s in %+v", name, rows)
	}
	return rows[i]
}

// feedUnavailable decodes an unavailable event, the feed's with its project.
func feedUnavailable(t *testing.T, e sseEvent) Unavailable {
	t.Helper()
	var u Unavailable
	if err := json.Unmarshal(e.data, &u); err != nil {
		t.Fatalf("unavailable data %q: %v", e.data, err)
	}
	return u
}
