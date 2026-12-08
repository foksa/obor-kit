package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/roles"
	"obor/internal/terminal"
	"obor/internal/testkit"
	"obor/internal/version"
	"obor/internal/view"
)

// TestMetaAPI: /api/v1/meta names the API version, this obor build and the embedded page's build (the same id every
// /api/ answer carries).
func TestMetaAPI(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	r := get(t, s.Handler(), "/api/v1/meta")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/meta: %d %s", r.Code, r.Body.String())
	}
	var m Meta
	decode(t, r, &m)
	if m.API != 1 || m.Obor != version.Version || m.Build != buildID(distFS) {
		t.Errorf("/api/v1/meta %+v, want api 1, obor %q, build %q", m, version.Version, buildID(distFS))
	}
	if h := r.Header().Get(BuildHeader); h != m.Build {
		t.Errorf("/api/v1/meta build %q, the answer's %s is %q", m.Build, BuildHeader, h)
	}
	var keys map[string]any
	decode(t, r, &keys)
	if got, want := jsonKeys(keys), []string{"api", "build", "obor"}; !slices.Equal(got, want) {
		t.Errorf("meta keys %v, want %v", got, want)
	}
}

// TestAgentsAPI: /api/v1/agents lists the lead, the role agents (the integrator its own class) and each lane's agent,
// each with its role class, task, status, note, since and the one web rule's capabilities (wire.WebControls); the
// shape is the AgentRow's JSON, and the prompt's limit rides only a row that can be prompted.
func TestAgentsAPI(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.PlainLane("L-02", "task/T-02")
	p.Config()
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	worker := cfg.AgentName("worker", "L-01")
	drive := roles.DriveAgent(cfg.AgentName("worker", "L-02"))
	reviewer := cfg.AgentName("reviewer", "")
	integrator := cfg.AgentName("integrator", "")
	if lead == "" || worker == "" || drive == "" || reviewer == "" || integrator == "" {
		t.Fatalf("precondition: the config names the five agents: %q %q %q %q %q", lead, worker, drive, reviewer, integrator)
	}
	v := view.Project{Serve: view.Serve{Up: true, Project: true},
		Lead: &view.Role{Role: "lead", Agent: lead, Status: "idle", Age: 120},
		Roles: []view.Role{{Role: "reviewer", Agent: reviewer, Status: "blocked", Note: "permission: approve Bash", Age: 60},
			{Role: "integrator", Agent: integrator, Status: "working", Age: 5}},
		Lanes: []view.Lane{
			{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: worker}, AgentStatus: "working", Column: "working"},
			{Lane: port.Lane{Name: "L-02", Task: "T-02", Agent: drive}, AgentStatus: "idle", Column: "working"},
		},
		Agents: []wire.AgentStatus{{Name: worker, Lane: "L-01", Task: "T-01", Status: "working", Age: 30},
			{Name: drive, Lane: "L-02", Task: "T-02", Status: "idle", Age: 10}}}
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		Rows: rowsOf(p, narrowView(v))}
	before := time.Now().Unix()
	r := get(t, s.Handler(), "/api/v1/agents?project=pj")
	after := time.Now().Unix()
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents: %d %s", r.Code, r.Body.String())
	}
	var rows []AgentRow
	decode(t, r, &rows)
	if len(rows) != 5 {
		t.Fatalf("rows %+v, want the lead, the reviewer, the integrator, the worker and the drive agent", rows)
	}
	want := []struct {
		name, role, task, status, note string
		age                            int64
	}{
		{lead, wire.RoleLead, "", "idle", "", 120},
		{reviewer, wire.RoleRole, "", "blocked", "permission: approve Bash", 60},
		{integrator, wire.RoleIntegrator, "", "working", "", 5},
		{worker, wire.RoleWorker, "T-01", "working", "", 30},
		{drive, wire.RoleDrive, "T-02", "idle", "", 10},
	}
	for i, w := range want {
		got := rows[i]
		if got.Name != w.name || got.Role != w.role || got.Task != w.task || got.Status != w.status || got.Note != w.note {
			t.Errorf("row %d %+v, want %s (%s, task %q, status %q, note %q)", i, got, w.name, w.role, w.task, w.status, w.note)
		}
		if got.Since < before-w.age || got.Since > after-w.age {
			t.Errorf("%s since %d, want now less its age %ds (%d..%d)", w.name, got.Since, w.age, before-w.age, after-w.age)
		}
		if got.Can != (Can{Screen: true}) {
			t.Errorf("%s can %+v while web.control is off, want only screen", w.name, got.Can)
		}
	}
	// The JSON shape: a worker's row names its task and capabilities, and a can has exactly its six verbs.
	var maps []map[string]any
	decode(t, r, &maps)
	if got, want := jsonKeys(maps[3]), []string{"can", "name", "role", "since", "status", "task"}; !slices.Equal(got, want) {
		t.Errorf("worker row keys %v, want %v", got, want)
	}
	can, ok := maps[3]["can"].(map[string]any)
	if !ok {
		t.Fatalf("worker row can %T, want an object", maps[3]["can"])
	}
	if got, want := jsonKeys(can), []string{"answer", "interrupt", "prompt", "resume", "screen", "start"}; !slices.Equal(got, want) {
		t.Errorf("can keys %v, want %v", got, want)
	}
	// web.control on: each row's can is the one rule's for its class.
	p.Config(testkit.Set("web.control", "on"))
	cfg = p.Cfg()
	r = get(t, s.Handler(), "/api/v1/agents?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents with web.control on: %d %s", r.Code, r.Body.String())
	}
	decode(t, r, &rows)
	if len(rows) != len(want) {
		t.Fatalf("rows with web.control on %+v, want the same %d", rows, len(want))
	}
	term, ok := terminal.Of(cfg.TerminalKind())
	if !ok || term.PromptMax <= 0 {
		t.Fatalf("precondition: the project's terminal %q states a prompt limit: %+v", cfg.TerminalKind(), term)
	}
	// The wiring: each row's can is the one rule's (wire.WebControls, whose per-class table its own tests hold) for
	// its class, with screen.
	for i, w := range want {
		web := wire.WebControls(w.role, cfg)
		wantCan := Can{Screen: true, Prompt: web.Prompt, Interrupt: web.Interrupt, Resume: web.Resume,
			Answer: web.Answer, Start: web.Start}
		if got := rows[i].Can; got != wantCan {
			t.Errorf("%s can %+v with web.control on, want %+v", w.name, got, wantCan)
		}
		// the prompt's limit rides a row that can be prompted only: the terminal's, never a worker's or the integrator's.
		wantMax := 0
		if wantCan.Prompt {
			wantMax = term.PromptMax
		}
		if rows[i].PromptMax != wantMax {
			t.Errorf("%s prompt_max %d with web.control on, want %d", w.name, rows[i].PromptMax, wantMax)
		}
	}
}

// after_interrupt and while_working ride a row that can be prompted, from the kind serve's pane status names: Claude
// restores its input and steers a prompt typed while it works, a kind that leaves nothing is empty and steers too, a
// kind that states no while_working is unknown there (agy), and no pane or a kind the config does not know is unknown
// for both; a worker, which takes no typed prompt, carries neither.
func TestAgentRowKindFacts(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("web.control", "on"))
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	for _, c := range []struct{ kind, afterInterrupt, whileWorking string }{
		{"claude", "restores", "steers"},
		{"codex", "empty", "steers"},
		{"pi", "empty", "steers"},
		{"agy", "unknown", "unknown"},
		{"nonesuch", "unknown", "unknown"},
	} {
		v := view.Project{Lead: &view.Role{Role: "lead", Agent: lead, Status: "idle"},
			Agents: []wire.AgentStatus{{Name: lead, Agent: c.kind, Status: "idle"}}}
		rows := agentRows(view.Rows{Project: v, Config: cfg}, time.Now().Unix())
		if len(rows) != 1 || rows[0].AfterInterrupt != c.afterInterrupt || rows[0].WhileWorking != c.whileWorking {
			t.Errorf("lead on kind %q: rows %+v, want after_interrupt %q and while_working %q",
				c.kind, rows, c.afterInterrupt, c.whileWorking)
		}
	}
	v := view.Project{Lead: &view.Role{Role: "lead", Agent: lead, Status: "stopped"}}
	if rows := agentRows(view.Rows{Project: v, Config: cfg}, time.Now().Unix()); len(rows) != 1 ||
		rows[0].AfterInterrupt != "unknown" || rows[0].WhileWorking != "unknown" {
		t.Errorf("lead with no pane: rows %+v, want after_interrupt and while_working unknown", rows)
	}
	worker := cfg.AgentName("worker", "L-01")
	v = view.Project{Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: worker}, AgentStatus: "working"}},
		Agents: []wire.AgentStatus{{Name: worker, Agent: "claude", Lane: "L-01", Task: "T-01", Status: "working"}}}
	if rows := agentRows(view.Rows{Project: v, Config: cfg}, time.Now().Unix()); len(rows) != 1 ||
		rows[0].Can.Prompt || rows[0].AfterInterrupt != "" || rows[0].WhileWorking != "" {
		t.Errorf("worker row: %+v, want no after_interrupt or while_working (it takes no typed prompt)", rows)
	}
}

// TestAgentRowDialog: a blocked row carries its dialog's type as the terminal's note names it, the lead's and a lane
// worker's alike; a blocked row with no note (herdr) has no type; a row that is not blocked has no dialog in its JSON.
func TestAgentRowDialog(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg := p.Cfg()
	lead, worker := cfg.AgentName("lead", ""), cfg.AgentName("worker", "L-01")
	if lead == "" || worker == "" {
		t.Fatal("precondition: the config names a lead and L-01's worker")
	}
	const question = "question: answer: Which colour?"
	for _, c := range []struct {
		name, note string
		v          func(status, note string) view.Project
		want       RowDialog
	}{
		{"the lead, question note", question, leadAt(lead), RowDialog{Type: "question"}},
		{"a worker, question note", question, workerAt(worker), RowDialog{Type: "question"}},
		{"the lead, no note", "", leadAt(lead), RowDialog{}},
	} {
		rows := agentRows(view.Rows{Project: c.v("blocked", c.note), Config: cfg}, time.Now().Unix())
		if len(rows) != 1 || rows[0].Dialog == nil || *rows[0].Dialog != c.want {
			t.Errorf("blocked, %s: rows %+v, want one with dialog %+v", c.name, rows, c.want)
		}
	}
	rows := agentRows(view.Rows{Project: leadAt(lead)("working", question), Config: cfg}, time.Now().Unix())
	if len(rows) != 1 {
		t.Fatalf("rows %+v, want the lead's", rows)
	}
	b, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Dialog != nil || strings.Contains(string(b), `"dialog"`) {
		t.Errorf("working row: dialog %+v, JSON %s, want none", rows[0].Dialog, b)
	}
}

// TestAgentRowAsked: how an agent's posted question ended, as serve's status entry carries it, is on its row; an entry
// with none gives a row with none.
func TestAgentRowAsked(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	lead := p.Cfg().AgentName("lead", "")
	v := leadAt(lead)("idle", "")
	if rows := agentRows(view.Rows{Project: v, Config: p.Cfg()}, time.Now().Unix()); len(rows) != 1 || rows[0].Asked != nil {
		t.Fatalf("precondition: rows %+v, want the lead's with no asked", rows)
	}
	end := &wire.QuestionEnd{ID: "toolu_01", How: wire.EndedTerminal, At: 1700000000}
	v.Agents[0].Asked = end
	if rows := agentRows(view.Rows{Project: v, Config: p.Cfg()}, time.Now().Unix()); len(rows) != 1 ||
		!reflect.DeepEqual(rows[0].Asked, end) {
		t.Errorf("rows %+v, want the lead's with asked %+v", rows, end)
	}
}

// leadAt is a view whose lead runs Claude at status with note.
func leadAt(lead string) func(status, note string) view.Project {
	return func(status, note string) view.Project {
		return view.Project{Lead: &view.Role{Role: "lead", Agent: lead, Status: status, Note: note},
			Agents: []wire.AgentStatus{{Name: lead, Agent: "claude", Status: status, Note: note}}}
	}
}

// workerAt is a view whose L-01 worker runs Claude for T-01 at status with note.
func workerAt(worker string) func(status, note string) view.Project {
	return func(status, note string) view.Project {
		return view.Project{Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: worker},
			AgentStatus: status, AgentNote: note}},
			Agents: []wire.AgentStatus{{Name: worker, Agent: "claude", Lane: "L-01", Task: "T-01", Status: status, Note: note}}}
	}
}

// TestAgentRowsAreTheViews: the agents route and a stream's first status give the fixture's rows as the overview built
// them: the same agents in the same order with the same role, task, status, note, can and prompt limit (since is the
// moment of the read).
func TestAgentRowsAreTheViews(t *testing.T) {
	p, want, s := fixture(t)
	full := agentRows(view.Rows{Project: want, Config: p.Cfg()}, time.Now().Unix())
	same := func(name string, got, want []AgentRow) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %d rows, want the view's %d: %+v", name, len(got), len(want), got)
		}
		for i := range want {
			g, w := got[i], want[i]
			if g.Name != w.Name || g.Role != w.Role || g.Task != w.Task || g.Status != w.Status || g.Note != w.Note ||
				g.Can != w.Can || g.PromptMax != w.PromptMax {
				t.Errorf("%s: row %d %+v, want the view's %+v", name, i, g, w)
			}
			if d := g.Since - w.Since; d < -2 || d > 2 {
				t.Errorf("%s: %s since %d, want the view's %d", name, g.Name, g.Since, w.Since)
			}
		}
	}
	r := get(t, s.Handler(), "/api/v1/agents?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents: %d %s", r.Code, r.Body.String())
	}
	var rows []AgentRow
	decode(t, r, &rows)
	same("/api/v1/agents", rows, full)
	s.StreamPoll = 20 * time.Millisecond
	status := statusRow(t, waitEvent(t, streamEvents(t, s, "pj-l1"), "status", 3*time.Second))
	same("the stream's status", []AgentRow{status}, slices.DeleteFunc(slices.Clone(full), func(r AgentRow) bool {
		return r.Name != "pj-l1"
	}))
}

// TestStreamIsNeverCompressed: the stream keeps its body plain even when the client accepts gzip, and an event still
// arrives while the connection stays open: it is neither buffered nor compressed.
func TestStreamIsNeverCompressed(t *testing.T) {
	_, _, s := fixture(t)
	s.StreamPoll = 20 * time.Millisecond
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/agent/stream?project=pj&agent=pj-l1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("stream: %d %s", resp.StatusCode, body)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		t.Errorf("the stream with Accept-Encoding gzip: Content-Encoding %q, want none", enc)
	}
	waitEvent(t, scanSSE(resp.Body), "status", 3*time.Second)
}

// TestStreamRefusesAnUnknownAgent: the stream names the agent's identity before it starts one, so an agent the view
// does not list is a 404 {error, code: no_agent}, not an endless empty stream.
func TestStreamRefusesAnUnknownAgent(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	r := get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent=pj-nobody")
	if r.Code != http.StatusNotFound || !strings.Contains(r.Body.String(), wire.PromptNoAgent) {
		t.Errorf("stream of an unknown agent: %d %s, want 404 and code %q", r.Code, r.Body.String(), wire.PromptNoAgent)
	}
}

// TestStreamStatusReadIsUnavailable: a failed status read sends one unavailable (unreadable, read status, its prose) and
// one line on Log with that prose; the stream keeps polling without a second one, and the first successful read after
// it sends the current status again even unchanged.
func TestStreamStatusReadIsUnavailable(t *testing.T) {
	p, want, s := fixture(t)
	var mu sync.Mutex
	fail := false
	log := &logLines{}
	s.Log = log
	ok := rowsOf(p, narrowView(want))
	s.Rows = func(ctx context.Context, root string) (view.Rows, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return view.Rows{}, fmt.Errorf("config: cannot read the project")
		}
		return ok(ctx, root)
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != "pj-l1" {
		t.Fatalf("first status %+v, want the lane's worker", first)
	}
	mu.Lock()
	fail = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != codeUnreadable ||
		read != readStatus || msg == "" {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and the build's prose", code, read, msg, codeUnreadable, readStatus)
	}
	if got := log.String(); !strings.Contains(got, "pj-l1") || !strings.Contains(got, "cannot read the project") ||
		strings.Count(got, "\n") != 1 {
		t.Errorf("log %q, want one line naming the agent and the read's error", got)
	}
	noEvent(t, events, "unavailable", 5*s.StreamPoll)
	mu.Lock()
	fail = false
	mu.Unlock()
	if again := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); again.Name != first.Name ||
		again.Role != first.Role || again.Status != first.Status {
		t.Errorf("recovered status %+v, want the row %+v sent again", again, first)
	}
	if got := strings.Count(log.String(), "\n"); got != 1 {
		t.Errorf("log has %d lines, want the spell's one line", got)
	}
}

// TestStreamStatusReadFailsSeveralPolls: a status read that fails for several polls sends one unavailable and one line on
// Log, never one per poll; the first successful read after the spell sends the status again.
func TestStreamStatusReadFailsSeveralPolls(t *testing.T) {
	p, want, s := fixture(t)
	ok := rowsOf(p, narrowView(want))
	var mu sync.Mutex
	failing, failed := false, 0
	log := &logLines{}
	s.Log = log
	s.Rows = func(ctx context.Context, root string) (view.Rows, error) {
		mu.Lock()
		defer mu.Unlock()
		if failing {
			failed++
			return view.Rows{}, fmt.Errorf("config: cannot read the project")
		}
		return ok(ctx, root)
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != "pj-l1" {
		t.Fatalf("first status %+v, want the lane's worker", first)
	}
	mu.Lock()
	failing = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != codeUnreadable ||
		read != readStatus || !strings.Contains(msg, "cannot read the project") {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and the read's error", code, read, msg, codeUnreadable, readStatus)
	}
	noEvent(t, events, "unavailable", 10*s.StreamPoll)
	mu.Lock()
	fails := failed
	failing = false
	mu.Unlock()
	if fails < 3 {
		t.Fatalf("the status read failed %d polls, want several", fails)
	}
	if got := log.String(); !strings.Contains(got, "pj-l1") || !strings.Contains(got, "cannot read the project") ||
		strings.Count(got, "\n") != 1 {
		t.Errorf("log %q, want one line for the spell, naming the agent and the read's error", got)
	}
	if again := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); again.Name != first.Name ||
		again.Role != first.Role || again.Status != first.Status {
		t.Errorf("recovered status %+v, want the row %+v sent again", again, first)
	}
	if got := strings.Count(log.String(), "\n"); got != 1 {
		t.Errorf("log has %d lines, want the spell's one line", got)
	}
}

// TestStreamStatusFollowsWebControl: the status read reloads the config each poll, so a web.control change reaches the
// open stream: the next status carries the new can, off → on and on → off, the prompt, interrupt and resume flags the
// one rule gives the row's class, and the answer beside them.
func TestStreamStatusFollowsWebControl(t *testing.T) {
	p, _, s := fixture(t)
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	if got := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); got.Can != (Can{Screen: true}) {
		t.Fatalf("first status can %+v while web.control is off, want only screen", got.Can)
	}
	p.Config(testkit.Set("web.control", "on"))
	if got := waitStatusCan(t, events, Can{Screen: true, Interrupt: true, Resume: true, Answer: true}, 3*time.Second); got.Name != "pj-l1" {
		t.Errorf("the status after web.control on is %+v, want the lane's worker", got)
	}
	p.Config(testkit.Set("web.control", "off"))
	if got := waitStatusCan(t, events, Can{Screen: true}, 3*time.Second); got.Name != "pj-l1" {
		t.Errorf("the status after web.control off is %+v, want the lane's worker", got)
	}
}

// TestStreamConfigFailureIsUnavailable: a config that cannot be loaded breaks the status read: the stream sends one
// unavailable {unreadable, status} with its prose, then the status again once the config loads.
func TestStreamConfigFailureIsUnavailable(t *testing.T) {
	p, _, s := fixture(t)
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if err := os.WriteFile(filepath.Join(p.Root, ".obor", "config.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != codeUnreadable ||
		read != readStatus || msg == "" {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and the config's prose", code, read, msg, codeUnreadable, readStatus)
	}
	noEvent(t, events, "unavailable", 5*s.StreamPoll)
	p.Config()
	if got := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); got.Name != "pj-l1" {
		t.Errorf("the recovered status is %+v, want the lane's worker", got)
	}
}

// TestStreamRowLeftIsUnavailable: a row that leaves the view (serve down mid-stream, so a lead's row is gone) sends one
// unavailable with serve_down and read status, not a stale status; the first successful view after it sends the row
// again.
func TestStreamRowLeftIsUnavailable(t *testing.T) {
	p, _, s := fixture(t)
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names the lead")
	}
	up := view.Project{Serve: view.Serve{Up: true, Project: true},
		Lead: &view.Role{Role: "lead", Agent: lead, Status: "idle", Age: 5}}
	down := view.Project{Serve: view.Serve{Error: "obor serve is not running"}}
	var mu sync.Mutex
	gone := false
	s.Rows = func(context.Context, string) (view.Rows, error) {
		mu.Lock()
		defer mu.Unlock()
		v := up
		if gone {
			v = down
		}
		cfg, err := config.Load(p.Root)
		if err != nil {
			return view.Rows{}, err
		}
		return view.Rows{Project: narrowView(v), Config: cfg}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, lead)
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != lead || first.Role != wire.RoleLead {
		t.Fatalf("first status %+v, want the lead's row", first)
	}
	mu.Lock()
	gone = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != wire.PromptServeDown ||
		read != readStatus || msg == "" {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and serve's prose", code, read, msg, wire.PromptServeDown, readStatus)
	}
	noEvent(t, events, "unavailable", 5*s.StreamPoll)
	mu.Lock()
	gone = false
	mu.Unlock()
	if again := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); again.Name != first.Name ||
		again.Role != first.Role || again.Status != first.Status {
		t.Errorf("recovered status %+v, want the lead's row %+v sent again", again, first)
	}
}

// TestStreamWorkerServeDownIsUnavailable: a worker's lane-derived row stays in a down view, so the stream checks serve
// down before it accepts any row: it sends one unavailable (serve_down, read status) instead of a row with no status,
// and the first successful view after it sends the row again.
func TestStreamWorkerServeDownIsUnavailable(t *testing.T) {
	p, up, s := fixture(t)
	worker := "pj-l1"
	if _, found := agentRowIn(view.Rows{Project: up, Config: p.Cfg()}, worker, time.Now().Unix()); !found {
		t.Fatalf("precondition: the view lists the lane's worker %s", worker)
	}
	down := view.Project{Serve: view.Serve{Error: "obor serve is not running"},
		Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: worker}}}}
	var mu sync.Mutex
	gone := false
	s.Rows = func(context.Context, string) (view.Rows, error) {
		mu.Lock()
		defer mu.Unlock()
		v := up
		if gone {
			v = down
		}
		cfg, err := config.Load(p.Root)
		if err != nil {
			return view.Rows{}, err
		}
		return view.Rows{Project: narrowView(v), Config: cfg}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, worker)
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != worker || first.Role != wire.RoleWorker {
		t.Fatalf("first status %+v, want L-01's worker", first)
	}
	mu.Lock()
	gone = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != wire.PromptServeDown ||
		read != readStatus || msg == "" {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and serve's prose", code, read, msg, wire.PromptServeDown, readStatus)
	}
	noEvent(t, events, "unavailable", 5*s.StreamPoll)
	mu.Lock()
	gone = false
	mu.Unlock()
	if again := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); again.Name != first.Name ||
		again.Role != first.Role || again.Status != first.Status {
		t.Errorf("recovered status %+v, want the worker's row %+v sent again", again, first)
	}
}

// TestStreamStartingServeIsNotNoAgent: a serve that answers before it has read its terminal lists no lead yet: the
// stream sends one unavailable serve_down (the starting prose), never no_agent, and the lead's row again once serve
// lists it; an answer of a serve that is not starting and does not list the lead still sends no_agent.
func TestStreamStartingServeIsNotNoAgent(t *testing.T) {
	cases := []struct {
		name     string
		starting bool
		code     string
		msg      string
	}{
		{"a starting serve lists no lead yet", true, wire.PromptServeDown, errServeStarting},
		{"a serve that is up lists no lead", false, wire.PromptNoAgent, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, _, s := fixture(t)
			lead := p.Cfg().AgentName("lead", "")
			if lead == "" {
				t.Fatal("precondition: the config names the lead")
			}
			up := view.Project{Serve: view.Serve{Up: true, Project: true},
				Lead: &view.Role{Role: "lead", Agent: lead, Status: "idle", Age: 5}}
			after := view.Project{Serve: view.Serve{Up: true, Project: true, Starting: tc.starting}}
			var mu sync.Mutex
			switched := false
			s.Rows = func(context.Context, string) (view.Rows, error) {
				mu.Lock()
				defer mu.Unlock()
				v := up
				if switched {
					v = after
				}
				cfg, err := config.Load(p.Root)
				if err != nil {
					return view.Rows{}, err
				}
				return view.Rows{Project: v, Config: cfg}, nil
			}
			s.StreamPoll = 20 * time.Millisecond
			events := streamEvents(t, s, lead)
			if first := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); first.Name != lead {
				t.Fatalf("first status %+v, want the lead's row", first)
			}
			mu.Lock()
			switched = true
			mu.Unlock()
			code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second))
			if code != tc.code || read != readStatus || (tc.msg != "" && msg != tc.msg) {
				t.Errorf("unavailable %q %q %q, want code %q, read %q and prose %q", code, read, msg, tc.code, readStatus, tc.msg)
			}
			noEvent(t, events, "unavailable", 5*s.StreamPoll)
			mu.Lock()
			switched = false
			mu.Unlock()
			if again := statusRow(t, waitEvent(t, events, "status", 3*time.Second)); again.Name != lead {
				t.Errorf("recovered status %+v, want the lead's row again", again)
			}
		})
	}
}

// TestStreamStartStartingServe: a stream started while serve has not read its terminal is serve_down for an agent the
// config names (the lead, not listed yet), and no_agent for one it does not.
func TestStreamStartStartingServe(t *testing.T) {
	p, _, s := fixture(t)
	lead := p.Cfg().AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names the lead")
	}
	s.Rows = rowsOf(p, view.Project{Serve: view.Serve{Up: true, Project: true, Starting: true}})
	status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent="+lead))
	if status != http.StatusServiceUnavailable || code != wire.PromptServeDown || msg != errServeStarting {
		t.Errorf("stream start of the lead, serve starting: %d %q %q, want 503 %q %q", status, code, msg, wire.PromptServeDown, errServeStarting)
	}
	status, code, _ = refusal(t, get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent=pj-nobody"))
	if status != http.StatusNotFound || code != wire.PromptNoAgent {
		t.Errorf("stream start of an unknown agent, serve starting: %d %q, want 404 %q", status, code, wire.PromptNoAgent)
	}
}

// TestAgentsAPIServeDown: a project whose serve is down is refused with serve_down, never a 200 list that leaves out
// its lead and role agents.
func TestAgentsAPIServeDown(t *testing.T) {
	p, _, s := fixture(t)
	s.Rows = rowsOf(p, view.Project{Serve: view.Serve{Error: "obor serve is not running"}})
	status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agents?project=pj"))
	if status != http.StatusServiceUnavailable || code != wire.PromptServeDown || msg == "" {
		t.Errorf("/api/v1/agents with serve down: %d %q %q, want 503 %q and serve's prose", status, code, msg, wire.PromptServeDown)
	}
}

// TestAgentsAPIUnreadable: a project whose rows read fails (a config that does not load) is refused 503 with
// unreadable and the read's prose, never disabled: web control has nothing to do with it.
func TestAgentsAPIUnreadable(t *testing.T) {
	_, _, s := fixture(t)
	s.Rows = func(context.Context, string) (view.Rows, error) {
		return view.Rows{}, errors.New("config: cannot read the project")
	}
	status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agents?project=pj"))
	if status != http.StatusServiceUnavailable || code != codeUnreadable || msg != "config: cannot read the project" {
		t.Errorf("/api/v1/agents with a failing read: %d %q %q, want 503 %q and the read's prose", status, code, msg,
			codeUnreadable)
	}
}

// TestAgentsAPIWrongProjectIsServeDown: a serve that answers for another project is serve_down too: its answer is not
// this project's complete agent list.
func TestAgentsAPIWrongProjectIsServeDown(t *testing.T) {
	p, _, s := fixture(t)
	s.Rows = rowsOf(p, view.Project{Serve: view.Serve{Up: true}})
	status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agents?project=pj"))
	if status != http.StatusServiceUnavailable || code != wire.PromptServeDown || msg == "" {
		t.Errorf("/api/v1/agents for another project: %d %q %q, want 503 %q and its prose", status, code, msg, wire.PromptServeDown)
	}
}

// TestStreamStartServeDown: a stream started for the lead of a down serve is serve_down, not no_agent: the lead exists,
// only its state cannot be read.
func TestStreamStartServeDown(t *testing.T) {
	p, _, s := fixture(t)
	lead := p.Cfg().AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names the lead")
	}
	s.Rows = rowsOf(p, view.Project{Serve: view.Serve{Error: "obor serve is not running"}})
	status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent="+lead))
	if status != http.StatusServiceUnavailable || code != wire.PromptServeDown || msg == "" {
		t.Errorf("stream start with serve down: %d %q %q, want 503 %q and serve's prose", status, code, msg, wire.PromptServeDown)
	}
}

// TestV1RoutesShareTheChecks: the v1 reads go through methods like every route: a foreign Host is 403, a POST is 405,
// and HEAD is answered without a stream body.
func TestV1RoutesShareTheChecks(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	h := s.Handler()
	urls := []string{"/api/v1/meta", "/api/v1/agents?project=pj", "/api/v1/attention",
		"/api/v1/agent/stream?project=pj&agent=pj-l1", "/api/v1/feed/stream"}
	for _, url := range urls {
		if w := at(h, http.MethodGet, url, "evil.example:8787"); w.Code != http.StatusForbidden {
			t.Errorf("GET %s under a foreign Host: %d, want 403", url, w.Code)
		}
		if w := at(h, http.MethodPost, url, DefaultListen); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: %d, want 405", url, w.Code)
		}
	}
	if r := get(t, h, "/api/v1/meta"); r.Code != http.StatusOK {
		t.Errorf("GET /api/v1/meta: %d %s, want 200", r.Code, r.Body.String())
	}
}

// TestDeletedRoutesAreGone: the screen read /api/v1/agent/screen and the answer write POST /api/v1/agent/answer have no
// route: a GET on either is 404 no such route, and the answer path takes no POST (405: it is no write route).
func TestDeletedRoutesAreGone(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	h := s.Handler()
	for _, url := range []string{"/api/v1/agent/screen?project=pj&agent=pj-l1", "/api/v1/agent/answer?project=pj"} {
		r := get(t, h, url)
		if r.Code != http.StatusNotFound || !strings.Contains(r.Body.String(), "no such route") {
			t.Errorf("GET %s: %d %s, want 404 no such route", url, r.Code, r.Body.String())
		}
	}
	w := post(h, "/api/v1/agent/answer", `{"project":"pj","agent":"pj-l1","keys":["1"],"call_id":"c"}`, DefaultListen)
	if w.Code != http.StatusMethodNotAllowed || strings.Contains(w.Body.String(), "/api/v1/agent/answer") {
		t.Errorf("POST /api/v1/agent/answer: %d %s, want 405 and no route of that name", w.Code, w.Body.String())
	}
}

// sseEvent is one server-sent event: its name and its data line.
type sseEvent struct {
	name string
	data []byte
}

// scanSSE reads a server-sent stream's events. The channel is buffered and drops past its bound, so a test that stops
// reading never blocks the reader.
func scanSSE(r io.Reader) <-chan sseEvent {
	ch := make(chan sseEvent, 128)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(r)
		var ev sseEvent
		for sc.Scan() {
			switch line := sc.Text(); {
			case strings.HasPrefix(line, "event: "):
				ev.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev.data = []byte(strings.TrimPrefix(line, "data: "))
			case line == "" && ev.name != "":
				select {
				case ch <- ev:
				default:
				}
				ev = sseEvent{}
			}
		}
	}()
	return ch
}

// jsonKeys is a decoded JSON object's keys, sorted.
func jsonKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// waitEvent is the next event of name, or the test fails after timeout.
func waitEvent(t *testing.T, ch <-chan sseEvent, name string, timeout time.Duration) sseEvent {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("the stream ended before its %s event", name)
			}
			if e.name == name {
				return e
			}
		case <-deadline:
			t.Fatalf("no %s event in %v", name, timeout)
		}
	}
}

// noEvent fails when the stream sends name within d, draining the events it does send meanwhile.
func noEvent(t *testing.T, ch <-chan sseEvent, name string, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return
			}
			if e.name == name {
				t.Fatalf("the stream sent %s again: %s", name, e.data)
			}
		case <-deadline:
			return
		}
	}
}

// streamEvents starts s's stream of agent (its status alone) and returns its events; the test's cleanup ends it.
func streamEvents(t *testing.T, s *Server, agent string) <-chan sseEvent {
	t.Helper()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.URL+"/api/v1/agent/stream?project=pj&agent="+agent+"&want=status", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("stream: %d %s", resp.StatusCode, body)
	}
	return scanSSE(resp.Body)
}

// logLines is a Server.Log sink the stream writes from its goroutine: a test reads it without a race.
type logLines struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// unavailableEvent decodes an unavailable event's code, failed read and prose.
func unavailableEvent(t *testing.T, e sseEvent) (string, string, string) {
	t.Helper()
	var u struct {
		Code  string `json:"code"`
		Read  string `json:"read"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(e.data, &u); err != nil {
		t.Fatalf("unavailable data %q: %v", e.data, err)
	}
	return u.Code, u.Read, u.Error
}

// statusRow decodes a status event's row.
func statusRow(t *testing.T, e sseEvent) AgentRow {
	t.Helper()
	var row AgentRow
	if err := json.Unmarshal(e.data, &row); err != nil {
		t.Fatalf("status data %q: %v", e.data, err)
	}
	return row
}

// waitStatusCan is the next status event whose can is want, or the test fails after timeout: the events between may
// carry the row before a mid-stream change.
func waitStatusCan(t *testing.T, ch <-chan sseEvent, want Can, timeout time.Duration) AgentRow {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("the stream ended before a status with can %+v", want)
			}
			if e.name == "status" {
				if row := statusRow(t, e); row.Can == want {
					return row
				}
			}
		case <-deadline:
			t.Fatalf("no status with can %+v in %v", want, timeout)
		}
	}
}

// refusal is a v1 answer's refusal: its status, code and prose.
func refusal(t *testing.T, r *httptest.ResponseRecorder) (int, string, string) {
	t.Helper()
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	decode(t, r, &body)
	return r.Code, body.Code, body.Error
}

// rigAgents is the four agents the stream flow tests read: the lead (Claude), the reviewer (Claude), the integrator
// (agy) and the worker (Claude in lane L-01).
type rigAgents struct{ lead, reviewer, integrator, worker string }

// sessionRig is the stream flow tests' server: a project whose read lists the four agents.
func sessionRig(t *testing.T) (s *Server, a rigAgents) {
	t.Helper()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	cfg := p.Cfg()
	a = rigAgents{cfg.AgentName("lead", ""), cfg.AgentName("reviewer", ""), cfg.AgentName("integrator", ""),
		cfg.AgentName("worker", "L-01")}
	s = &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		StreamPoll: 20 * time.Millisecond,
		Rows: func(context.Context, string) (view.Rows, error) {
			cfg, err := config.Load(p.Root)
			if err != nil {
				return view.Rows{}, err
			}
			v := view.Project{Serve: view.Serve{Up: true, Project: true},
				Lead:  &view.Role{Role: "lead", Agent: a.lead, Status: "idle"},
				Roles: []view.Role{{Role: "reviewer", Agent: a.reviewer, Status: "idle"}, {Role: "integrator", Agent: a.integrator, Status: "idle"}},
				Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: a.worker}, AgentStatus: "working"}},
				Agents: []wire.AgentStatus{
					{Name: a.lead, Agent: "claude", Status: "idle"},
					{Name: a.reviewer, Agent: "claude", Status: "idle"},
					{Name: a.integrator, Agent: "agy", Status: "idle"},
					{Name: a.worker, Agent: "claude", Lane: "L-01", Task: "T-01", Status: "working"}}}
			return view.Rows{Project: v, Config: cfg}, nil
		}}
	return s, a
}

// TestStreamRefusesUnknownWants: a stream asked for a read it has not got, screen and messages among them, is refused
// 400 bad_request, its prose naming the want and the read the stream sends.
func TestStreamRefusesUnknownWants(t *testing.T) {
	t.Parallel()
	s, a := sessionRig(t)
	for _, want := range []string{"screen", "messages", "messages,status", "status,screen"} {
		status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent="+a.lead+"&want="+want))
		if status != http.StatusBadRequest || code != codeBadRequest || !strings.Contains(msg, "(status)") {
			t.Errorf("want=%s: %d %s %q, want 400 bad_request naming the want and the stream's read", want, status, code, msg)
		}
		if want != "status,screen" && !strings.Contains(msg, `"`+strings.SplitN(want, ",", 2)[0]+`"`) {
			t.Errorf("want=%s: the refusal %q does not name the want", want, msg)
		}
	}
}
