package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
	"obor/internal/view"
)

// TestMain isolates the tests and removes the project template New copies.
func TestMain(m *testing.M) { testkit.Main(m) }

// fixture is one project with a store and serve's answer, the view built from both (as obor status builds it) and a
// server over that one project. The store holds: T-01's dispatch, submission (a report), spec and a green gate; a job's
// prompt text; an agent's session (with a transcript file), a brief and a line; T-02 waits (a dispatch waiting after
// T-01). Serve's answer says T-01 works on L-01 with its job fetched, and holds one needs-you.
func fixture(t *testing.T) (*testkit.Project, view.Project, *Server) {
	t.Helper()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Spec("T-01", "# T-01 — a task title\n\nDifficulty: simple\n")
	p.Dispatched("L-01")
	p.Submit("L-01", "Summary: built it.\nSelf-check: ok.\nSkipped: none.\nOpen questions: none.")
	addEvent(t, p.Root, "T-01", event.StepGate, event.KindResult, event.ClassGit, map[string]any{
		"outcome": "green", "line": "GREEN T-01 (ok 212 tests, 71s)", "spec_rev": 1,
		"candidate": map[string]any{"sha": "cafe1234", "checks": "212 tests"}})
	transcript := p.Write("transcript.jsonl", `{"type":"user"}`+"\n")
	now := time.Now()
	addEvent(t, p.Root, store.SessionTask, store.StepSession, event.KindFact, event.ClassFact, store.Session{
		Agent: "pj-l1", Kind: "claude", ID: "sid-1", Transcript: transcript, Pane: "w1:p1", Lane: "L-01", Task: "T-01",
		Started: now.Add(-time.Hour).Unix(), Source: "hook"})
	addEvent(t, p.Root, event.MsgTask, event.StepMessage, event.KindFact, event.ClassFact, event.Message{
		To: "pj-l1", From: "pj-lead", Line: "[obor pj-lead] work on T-01"})
	writePrompt(t, p.Root, store.PromptRow{Agent: "pj-l1", Kind: store.PromptJob, Job: "T-01/1/work", Task: "T-01",
		TS: now.UTC().Format(time.RFC3339), Text: "the whole job prompt"})
	writePrompt(t, p.Root, store.PromptRow{Agent: "pj-l1", Kind: store.PromptBrief, TS: now.UTC().Format(time.RFC3339),
		Text: "the brief's line"})
	ss := wire.Status{Since: now.Add(-2 * time.Hour).UTC().Format(time.RFC3339), Connected: true,
		Project: &wire.ProjectStatus{Name: "pj", Root: p.Root, Merging: true,
			Agents: []wire.AgentStatus{{Pane: "w1:p1", Name: "pj-l1", Agent: "claude", Lane: "L-01", Task: "T-01",
				Status: "working", Session: "sid-1"}},
			Tasks: []wire.TaskStatus{{Task: "T-01", Lane: "L-01", Attempt: 1, State: "working", Job: "T-01/1/work",
				Delivered: true}, {Task: "T-02", Attempt: 1, State: "waiting", Waiting: true, Rank: 1,
				After: []string{"T-01"}, Why: "dispatch T-02: no free lane"}},
			Facts:   []event.Record{fact(t, 1, "T-01", event.FactData{Lane: "L-01", Reason: "asks: may I edit x.go?"})},
			Answers: map[int64]string{1: `obor resume T-01 "<answer>"`}}}
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenRO(store.File(p.Root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	want := view.Build(view.Input{Status: ss, Lanes: laneTable(p, cfg, oneLane), DB: db, Now: now, Events: 20})
	if !want.Serve.Up || len(want.NeedsYou) != 1 || len(want.Lanes) != 1 {
		t.Fatalf("precondition: serve up, one needs-you, one lane: %+v", want)
	}
	// the idle state is part of the view the page draws.
	want.Idle = &view.Idle{Since: now.Unix(), Last: "T-1 merged abc1234", Acked: true, Why: "nothing to dispatch"}
	s := &Server{
		Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		Env:      p.Env(),
		Build:    func(context.Context, string) (view.Project, error) { return want, nil },
		Rows:     rowsOf(p, narrowView(want)),
		Task: func(context.Context, string) (view.Detail, error) {
			return view.Detail{Root: p.Root, Project: want}, nil
		},
		Agent: func(context.Context, string) (view.Detail, error) {
			return view.Detail{Root: p.Root, Project: want}, nil
		},
		Git:    laneGit(p, oneLane),
		Events: 20,
		Log:    io.Discard, // a stream's failure line is the one test that asserts it, not the suite's output
	}
	return p, want, s
}

// rowsOf is a test server's agent rows read: the row fields of v and the project's config as it is on disk now (the
// stream reloads it each poll, so a web.control change reaches an open stream).
func rowsOf(p *testkit.Project, v view.Project) func(context.Context, string) (view.Rows, error) {
	return func(context.Context, string) (view.Rows, error) {
		cfg, err := config.Load(p.Root)
		if err != nil {
			return view.Rows{}, err
		}
		return view.Rows{Project: v, Config: cfg}, nil
	}
}

// narrowView is v as the agent rows read fills it: serve's answer, the lead and role agents, serve's agents and each
// lane's agent with its task and pane status. A lane's git state and the overview's fields are left empty.
func narrowView(v view.Project) view.Project {
	lanes := make([]view.Lane, 0, len(v.Lanes))
	for _, l := range v.Lanes {
		lanes = append(lanes, view.Lane{Lane: port.Lane{Name: l.Name, Task: l.Task, Agent: l.Agent},
			AgentStatus: l.AgentStatus, AgentNote: l.AgentNote})
	}
	return view.Project{Serve: v.Serve, Lead: v.Lead, Roles: v.Roles, Agents: v.Agents, Lanes: lanes}
}

// fact is a needs-you record of task, as serve's status lists it.
func fact(t *testing.T, seq int64, task string, d event.FactData) event.Record {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return event.Record{Seq: seq, Task: task, Step: event.StepNeedsYou, Kind: event.KindFact, Data: b}
}

// addEvent appends one record to the project's store, as serve does (the next seq, now).
func addEvent(t *testing.T, root, task, step, kind, class string, data any) {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data)
		VALUES ((SELECT COALESCE(MAX(seq), 0) + 1 FROM events), ?, ?, 1, ?, ?, ?, ?)`,
		time.Now().UTC().Format(time.RFC3339), task, step, kind, class, string(b)); err != nil {
		t.Fatal(err)
	}
}

// writePrompt stores one prompts row, as serve does when it sends a job, a brief or a start.
func writePrompt(t *testing.T, root string, r store.PromptRow) {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var seq int64
	if err := db.QueryRow("SELECT COALESCE(MAX(seq), 0) + 1 FROM prompts").Scan(&seq); err != nil {
		t.Fatal(err)
	}
	r.Seq = seq
	if err := store.WritePrompt(db, r); err != nil {
		t.Fatal(err)
	}
}

// newestSeq is the store's newest record's seq.
func newestSeq(t *testing.T, root string) int64 {
	t.Helper()
	db, err := store.OpenRO(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	recs, err := event.RecentEvents(db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) == 0 {
		t.Fatal("precondition: the store has no records")
	}
	return recs[0].Seq
}

// get runs one GET on the handler, as the page sends it: under a loopback name (every route checks the Host).
func get(t *testing.T, h http.Handler, url string) *httptest.ResponseRecorder {
	t.Helper()
	return at(h, http.MethodGet, url, DefaultListen)
}

// at runs one request of method to url under host, the name it arrives as.
func at(h http.Handler, method, url, host string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, nil)
	r.Host = host
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// decode reads r's body into v.
func decode(t *testing.T, r *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", r.Body.String(), err)
	}
}

// TestViewAPIIsTheViewsJSON: /api/view answers with the project's view, field for field the struct view.Build built
// (what `obor status --json` prints), and /api/projects sums it (the needs-you count, the queue's length).
func TestViewAPIIsTheViewsJSON(t *testing.T) {
	_, want, s := fixture(t)
	h := s.Handler()

	r := get(t, h, "/api/view?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/view: %d %s", r.Code, r.Body.String())
	}
	var got, expect any
	if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil {
		t.Fatalf("view JSON: %v\n%s", err, r.Body.String())
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &expect); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, expect) {
		t.Errorf("/api/view is not the view:\n got %s\nwant %s", r.Body.String(), b)
	}
	var idle view.Project
	decode(t, r, &idle)
	if idle.Idle == nil || !idle.Idle.Acked || idle.Idle.Why != "nothing to dispatch" || idle.Idle.Last != "T-1 merged abc1234" {
		t.Errorf("/api/view idle %+v, want the acknowledged state", idle.Idle)
	}
	// the page renders the idle state (idle, not acknowledged since <time>; idle: <why> once acknowledged).
	for _, want := range []string{"not acknowledged since", "obor idle", "last: "} {
		if !strings.Contains(bundle(t), want) {
			t.Errorf("the page's bundle has no %q: the idle state is not rendered", want)
		}
	}

	r = get(t, h, "/api/projects")
	var entries []ProjectsEntry
	decode(t, r, &entries)
	if len(entries) != 1 {
		t.Fatalf("/api/projects: %+v, want one project", entries)
	}
	if e := entries[0]; e.Name != "pj" || e.NeedsYou != len(want.NeedsYou) ||
		e.Queue != len(want.Queue.Merge)+len(want.Queue.Waiting) {
		t.Errorf("/api/projects: %+v, want pj with %d needs-you and %d queued", e, len(want.NeedsYou),
			len(want.Queue.Merge)+len(want.Queue.Waiting))
	}
	// the landing's row says whether serve is up and how many lanes are busy (L-01 works on) and free.
	if e := entries[0]; !e.Up || e.Busy != 1 || e.Free != 0 || e.Running == nil {
		t.Errorf("/api/projects: up %v, busy %d, free %d, running %v; want up, 1 busy, 0 free, a running list", e.Up,
			e.Busy, e.Free, e.Running)
	}
}

// a role on no lane has an agent page too: the detail joins the matching role row, so a stopped role
// is found with its status and its history, and a role with no history is not a 404; an active agent's lane, task and
// status keep precedence.
func TestAgentPageOfRoles(t *testing.T) {
	p, _, s := fixture(t)
	p.Config(testkit.Set("agents.roles.reviewer", "opus"),
		testkit.Set("agents.roles.advisor", "opus"))
	// the reviewer was sent a line (its history); the advisor has none.
	addEvent(t, p.Root, event.MsgTask, event.StepMessage, event.KindFact, event.ClassFact, event.Message{
		To: "pj-rev", From: "pj-lead", Line: "[obor pj-lead] review T-01"})
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenRO(store.File(p.Root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	ss := wire.Status{Since: now.Add(-time.Hour).UTC().Format(time.RFC3339), Connected: true,
		Project: &wire.ProjectStatus{Name: "pj", Root: p.Root,
			Agents: []wire.AgentStatus{{Pane: "w1:p1", Name: "pj-l1", Agent: "claude", Lane: "L-01", Task: "T-01",
				Status: "working"}},
			Stopped: []string{"pj-rev", "pj-advisor"}}}
	v := view.Build(view.Input{Status: ss, Lanes: laneTable(p, cfg, oneLane), DB: db, Now: now, Events: 20})
	roles := map[string]view.Role{}
	for _, r := range v.Roles {
		roles[r.Agent] = r
	}
	if r := roles["pj-rev"]; r.Status != view.RoleStopped {
		t.Fatalf("precondition: the reviewer's role row says %q, want stopped: %+v", r.Status, v.Roles)
	}
	if r, ok := roles["pj-advisor"]; !ok || r.Status != view.RoleStopped {
		t.Fatalf("precondition: the advisor's role row says stopped: %+v, %v", r, ok)
	}
	s.Agent = func(context.Context, string) (view.Detail, error) { return view.Detail{Root: p.Root, Project: v}, nil }
	h := s.Handler()
	for _, c := range []struct {
		agent string
		lines int
	}{{"pj-rev", 1}, {"pj-advisor", 0}} {
		r := get(t, h, "/api/agent?project=pj&agent="+c.agent)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.agent, r.Code, r.Body.String())
		}
		var a view.AgentDetail
		decode(t, r, &a)
		if a.Status != view.RoleStopped {
			t.Errorf("%s: status %q, want %q (its role row's)", c.agent, a.Status, view.RoleStopped)
		}
		if len(a.Lines) != c.lines {
			t.Errorf("%s: %d lines, want %d (its history)", c.agent, len(a.Lines), c.lines)
		}
	}
	// The active agent's page keeps its own lane, task and status, and lists its sessions with the transcript path and
	// when it was last written (never the contents), its briefs, the lines it was sent and its jobs with their text.
	var a view.AgentDetail
	decode(t, get(t, h, "/api/agent?project=pj&agent=pj-l1"), &a)
	if a.Status != "working" || a.Lane != "L-01" || a.Task != "T-01" {
		t.Errorf("active agent: %+v, want working on L-01/T-01", a)
	}
	if len(a.Sessions) != 1 {
		t.Fatalf("sessions %+v, want one", a.Sessions)
	}
	if sess := a.Sessions[0]; sess.ID != "sid-1" || sess.Transcript == "" || sess.LastWrite == 0 || sess.Task != "T-01" ||
		strings.Contains(sess.Transcript, "\n") {
		t.Errorf("session %+v, want sid-1 with its transcript path and its last write", sess)
	}
	if len(a.Briefs) != 1 || a.Briefs[0].Text != "the brief's line" {
		t.Errorf("briefs %+v, want the brief's line", a.Briefs)
	}
	if len(a.Lines) != 1 || a.Lines[0].Line != "[obor pj-lead] work on T-01" || a.Lines[0].From != "pj-lead" {
		t.Errorf("lines %+v, want the line posted to the agent", a.Lines)
	}
	if len(a.Jobs) != 1 || a.Jobs[0].Text != "the whole job prompt" {
		t.Errorf("jobs %+v, want the job's prompt text", a.Jobs)
	}
}

// TestCursorIsTheNewestSeq: /api/cursor answers with the seq of the store's newest record, worded or not, without
// building the view; a project with no store answers 0.
func TestCursorIsTheNewestSeq(t *testing.T) {
	p, _, s := fixture(t)
	s.Build = func(context.Context, string) (view.Project, error) {
		t.Error("/api/cursor built the view")
		return view.Project{}, errors.New("no view")
	}
	bare := testkit.NewPlain(t)
	s.Projects = func() []project.Project {
		return []project.Project{{Name: "pj", Root: p.Root}, {Name: "bare", Root: bare.Root}}
	}
	h := s.Handler()
	newest := newestSeq(t, p.Root)
	if newest < 3 {
		t.Fatalf("precondition: %d records, want a store with a history", newest)
	}
	r := get(t, h, "/api/cursor?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("cursor: %d %s", r.Code, r.Body.String())
	}
	if got := strings.TrimSpace(r.Body.String()); got != fmt.Sprintf(`{"seq":%d}`, newest) {
		t.Errorf("/api/cursor: %s, want the newest seq %d and nothing else", got, newest)
	}
	var c Cursor
	decode(t, get(t, h, "/api/cursor?project=bare"), &c)
	if c.Seq != 0 {
		t.Errorf("/api/cursor of a project with no store: seq %d, want 0", c.Seq)
	}
}

// the task, agent, setup and job pages never build the overview: their narrow reads answer (one row each that the
// route serves its read: the task page with its jobs' text, the setup read model with the fixture's bare dispatches
// counted as unknown, the job's prompts row from the store alone), and a Build that counts is not asked. /api/view
// still builds it. Every /api/ answer names the embedded page's build (BuildHeader), the same id for each.
func TestDetailPagesDoNotBuildTheView(t *testing.T) {
	_, _, s := fixture(t)
	built := 0
	s.Build = func(context.Context, string) (view.Project, error) {
		built++
		return view.Project{}, nil
	}
	h := s.Handler()
	var task view.TaskDetail
	var setup view.Setup
	var job view.Prompt
	for url, v := range map[string]any{"/api/task?project=pj&task=T-01": &task, "/api/agent?project=pj&agent=pj-l1": nil,
		"/api/setup?project=pj": &setup, "/api/job?project=pj&job=T-01/1/work": &job} {
		r := get(t, h, url)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", url, r.Code, r.Body.String())
		}
		if id := r.Header().Get(BuildHeader); id == "" || id != buildID(distFS) {
			t.Errorf("%s: %s = %q, want the page's build %q", url, BuildHeader, id, buildID(distFS))
		}
		if v != nil {
			decode(t, r, v)
		}
	}
	if task.Title != "a task title" || len(task.Jobs) != 1 || task.Jobs[0].Text != "the whole job prompt" ||
		task.Jobs[0].Job != "T-01/1/work" {
		t.Errorf("task %+v, want T-01 with the job's prompt text", task)
	}
	if want := []view.DispatchCount{{Level: "", Type: "", Recent: 2, All: 2}}; !slices.Equal(setup.Distribution, want) {
		t.Errorf("setup distribution %+v, want the fixture's two dispatches, unknown", setup.Distribution)
	}
	if job.Text != "the whole job prompt" || job.Agent != "pj-l1" || job.Task != "T-01" || job.Kind != store.PromptJob {
		t.Errorf("job %+v, want the prompts row's text, agent, task and kind", job)
	}
	if built != 0 {
		t.Errorf("the detail, setup and job pages built the overview %d times; want none", built)
	}
	if r := get(t, h, "/api/view?project=pj"); r.Code != http.StatusOK || built != 1 {
		t.Errorf("/api/view: %d, %d overview builds; want 200 and one", r.Code, built)
	}
}

// TestUnknownProjectAndTaskAre404: a project or a task the machine does not know is a 404; a missing parameter is a 400.
// A refusal names the page's build too (BuildHeader).
func TestUnknownProjectAndTaskAre404(t *testing.T) {
	_, _, s := fixture(t)
	h := s.Handler()
	for _, c := range []struct {
		url  string
		code int
	}{
		{"/api/view?project=nope", http.StatusNotFound},
		{"/api/view", http.StatusBadRequest},
		{"/api/setup?project=nope", http.StatusNotFound},
		{"/api/setup", http.StatusBadRequest},
		{"/api/task?project=pj&task=T-999", http.StatusNotFound},
		{"/api/task?project=nope&task=T-01", http.StatusNotFound},
		{"/api/task?project=pj", http.StatusBadRequest},
		{"/api/agent?project=pj&agent=nobody", http.StatusNotFound},
		{"/api/job?project=pj&job=T-999/1/work", http.StatusNotFound},
		{"/api/job?project=nope&job=T-01/1/work", http.StatusNotFound},
		{"/api/job?project=pj", http.StatusBadRequest},
		{"/api/nothing?project=pj", http.StatusNotFound},
	} {
		r := get(t, h, c.url)
		if r.Code != c.code {
			t.Errorf("%s: %d, want %d (%s)", c.url, r.Code, c.code, r.Body.String())
		}
		if id := r.Header().Get(BuildHeader); id == "" || id != buildID(distFS) {
			t.Errorf("%s: %s = %q, want the page's build %q", c.url, BuildHeader, id, buildID(distFS))
		}
	}
}

// TestEveryRouteRefusesAForeignHost: obor web answers only to its own names — a loopback name on any port — on every
// route. Any other Host is 403 naming it, so a DNS rebinding page reads nothing, and its POST is refused before the page
// checks. The page's own checks stay: a POST from another origin is 403.
func TestEveryRouteRefusesAForeignHost(t *testing.T) {
	_, _, s := fixture(t)
	kit := t.TempDir()
	readme := "# obor\n\n## First steps\n\nw\n\n## Requirements\n\nv\n\n## Install\n\nx\n\n## Set up a project\n\ny\n\n## Other devices\n\nz\n"
	if err := os.WriteFile(filepath.Join(kit, "README.md"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	spy := &callSpy{reply: "OK"}
	s.Call, s.Kit = spy.call, kit
	h := s.Handler()
	gets := []string{"/api/projects", "/api/view?project=pj", "/api/setup?project=pj",
		"/api/task?project=pj&task=T-01", "/api/agent?project=pj&agent=pj-l1", "/api/job?project=pj&job=T-01/1/work",
		"/api/cursor?project=pj", "/api/help", "/"}
	posts := []struct{ url, body string }{
		{"/api/config?project=pj", `{"changes":[{"key":"lanes.L-01","value":"opus"}],"base":"r1"}`},
		{"/api/pause?project=pj", `{"clear":true}`},
	}
	for _, url := range gets {
		w := at(h, http.MethodGet, url, "evil.example:8787")
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "evil.example:8787") {
			t.Errorf("GET %s under a foreign Host: %d %s, want 403 naming the Host", url, w.Code, w.Body.String())
		}
	}
	for _, c := range posts {
		w := post(h, c.url, c.body, "evil.example:8787")
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "evil.example:8787") {
			t.Errorf("POST %s under a foreign Host: %d %s, want 403 naming the Host", c.url, w.Code, w.Body.String())
		}
	}
	if got := len(spy.all()); got != 0 {
		t.Errorf("a request under a foreign Host asked serve %d times", got)
	}
	// A loopback name on any port is one of obor web's names: the page itself, an SSH tunnel on any local port.
	for _, host := range []string{"localhost:9000", "127.0.0.1:65535", "[::1]:8787"} {
		for _, url := range gets {
			if w := at(h, http.MethodGet, url, host); w.Code != http.StatusOK {
				t.Errorf("GET %s as %s: %d %s, want 200", url, host, w.Code, w.Body.String())
			}
		}
		for _, c := range posts {
			if w := post(h, c.url, c.body, host); w.Code != http.StatusOK {
				t.Errorf("POST %s as %s: %d %s, want 200", c.url, host, w.Code, w.Body.String())
			}
		}
	}
	// The POST's own checks stay: a loopback Host and another page's Origin is 403.
	w := post(h, "/api/pause?project=pj", `{"clear":true}`, "localhost:9000",
		func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") })
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "Origin") {
		t.Errorf("a POST from another origin: %d %s, want 403 naming the Origin", w.Code, w.Body.String())
	}
}

// TestTailscaleNamePassesTheHostAndOriginRules: with this Mac's Tailscale name set, the page `tailscale serve`'s HTTPS
// proxy serves passes both rules — the name as Host (any port, whatever the proxy does with it) and Origin
// https://<name> — while another ts.net name and the name over http under another Host are refused. With no name,
// nothing but the loopback names passes, as before.
func TestTailscaleNamePassesTheHostAndOriginRules(t *testing.T) {
	_, _, s := fixture(t)
	const name = "mac.tailnet-abc.ts.net"
	s.SetTailscale(name)
	spy := &callSpy{reply: "PAUSE CLEARED"}
	s.Call = spy.call
	h := s.Handler()
	for _, host := range []string{name, name + ":8787"} {
		if w := at(h, http.MethodGet, "/api/projects", host); w.Code != http.StatusOK {
			t.Errorf("GET as %s: %d %s, want 200", host, w.Code, w.Body.String())
		}
	}
	https := func(r *http.Request) { r.Header.Set("Origin", "https://"+name) }
	for _, host := range []string{DefaultListen, name} {
		if w := post(h, "/api/pause?project=pj", `{"clear":true}`, host, https); w.Code != http.StatusOK {
			t.Errorf("a POST of the https page, Host %s: %d %s, want 200", host, w.Code, w.Body.String())
		}
	}
	if got := len(spy.all()); got != 2 {
		t.Errorf("the page's two POSTs asked serve %d times", got)
	}
	for _, c := range []struct{ origin, host string }{
		{"https://other.ts.net", DefaultListen},  // another ts.net name is no name of obor web's
		{"https://" + name, "evil.example:8787"}, // the https origin does not admit a foreign Host
		{"http://" + name, DefaultListen},        // the https page's name is not the http one under another Host
	} {
		w := post(h, "/api/pause?project=pj", `{"clear":true}`, c.host,
			func(r *http.Request) { r.Header.Set("Origin", c.origin) })
		if w.Code != http.StatusForbidden {
			t.Errorf("POST Origin %s under Host %s: %d %s, want 403", c.origin, c.host, w.Code, w.Body.String())
		}
	}
	if got := len(spy.all()); got != 2 {
		t.Errorf("a refused POST asked serve: %d calls, want 2", got)
	}
	s.SetTailscale("")
	if w := at(h, http.MethodGet, "/api/projects", name); w.Code != http.StatusForbidden {
		t.Errorf("GET as the name with no name read: %d, want 403", w.Code)
	}
	if w := post(h, "/api/pause?project=pj", `{"clear":true}`, DefaultListen, https); w.Code != http.StatusForbidden {
		t.Errorf("the https origin with no name read: %d %s, want 403", w.Code, w.Body.String())
	}
}

// TestTailscaleNameSetAfterStart: the name read after obor web started is the one its Host and Origin rules answer
// under from then on: a request under the name is refused before it is set and passes after, with no restart.
func TestTailscaleNameSetAfterStart(t *testing.T) {
	_, _, s := fixture(t)
	spy := &callSpy{reply: "PAUSE CLEARED"}
	s.Call = spy.call
	h := s.Handler()
	const name = "mac.tailnet-abc.ts.net"
	if w := at(h, http.MethodGet, "/api/projects", name); w.Code != http.StatusForbidden {
		t.Fatalf("precondition: before the name is read, GET as %s: %d %s, want 403", name, w.Code, w.Body.String())
	}
	s.SetTailscale(name)
	if w := at(h, http.MethodGet, "/api/projects", name); w.Code != http.StatusOK {
		t.Errorf("GET as %s once set: %d %s, want 200", name, w.Code, w.Body.String())
	}
	https := func(r *http.Request) { r.Header.Set("Origin", "https://"+name) }
	if w := post(h, "/api/pause?project=pj", `{"clear":true}`, name, https); w.Code != http.StatusOK {
		t.Errorf("the https page's POST as %s once set: %d %s, want 200", name, w.Code, w.Body.String())
	}
	if got := len(spy.all()); got != 1 {
		t.Errorf("the page's one POST asked serve %d times, want once", got)
	}
}

// TestListenLocalhostOnly: --listen takes a loopback host and a port ("" is the fixed default); any other host is
// refused, and so is no host at all (every interface).
func TestListenLocalhostOnly(t *testing.T) {
	for _, c := range []struct{ listen, want string }{
		{"", DefaultListen},
		{"127.0.0.1:0", "127.0.0.1:0"},
		{"127.0.0.1:8787", "127.0.0.1:8787"},
		{"localhost:9000", "localhost:9000"},
		{"127.0.0.2:9000", "127.0.0.2:9000"},
		{"[::1]:9000", "[::1]:9000"},
	} {
		got, err := ListenAddr(c.listen)
		if err != nil || got != c.want {
			t.Errorf("ListenAddr(%q) = %q, %v; want %q", c.listen, got, err, c.want)
		}
	}
	for _, bad := range []string{"0.0.0.0:8787", ":8787", "example.com:80", "192.168.1.4:8787", "127.0.0.1", "127.0.0.1:x"} {
		if got, err := ListenAddr(bad); err == nil {
			t.Errorf("ListenAddr(%q) = %q, want a refusal (localhost only)", bad, got)
		}
	}
}

// TestListenTailscale: --listen takes an IP in Tailscale's ranges (100.64.0.0/10, fd7a:115c:a1e0::/48) besides
// loopback; a LAN address and every interface stay refused, the refusal naming both kinds it takes.
func TestListenTailscale(t *testing.T) {
	for _, c := range []struct{ listen, want string }{
		{"100.67.51.2:8787", "100.67.51.2:8787"},
		{"[fd7a:115c:a1e0::1]:8787", "[fd7a:115c:a1e0::1]:8787"},
		{"100.64.0.1:0", "100.64.0.1:0"},
		{"100.127.255.254:9000", "100.127.255.254:9000"},
	} {
		got, err := ListenAddr(c.listen)
		if err != nil || got != c.want {
			t.Errorf("ListenAddr(%q) = %q, %v; want %q", c.listen, got, err, c.want)
		}
	}
	for _, bad := range []string{"192.168.1.21:8787", "0.0.0.0:8787", "[::]:8787", "100.63.255.255:8787",
		"100.128.0.1:8787", "[fd7a:115c:a1e1::1]:8787", "10.0.0.5:8787"} {
		got, err := ListenAddr(bad)
		if err == nil {
			t.Errorf("ListenAddr(%q) = %q, want a refusal", bad, got)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, "loopback") || !strings.Contains(msg, "Tailscale") {
			t.Errorf("ListenAddr(%q): %q, want the refusal to name loopback and Tailscale", bad, msg)
		}
	}
}

// TestTailscaleListenHostServed: with obor web listening on its Tailscale address, a request whose Host is that address
// (IP and port) is served, a GET and the page's POST; the same IP on another port, a LAN IP and another name are 403.
// Without Listen the Tailscale Host is a foreign one.
func TestTailscaleListenHostServed(t *testing.T) {
	_, _, s := fixture(t)
	spy := &callSpy{reply: "OK"}
	s.Call = spy.call
	h := s.Handler()
	const ts = "100.67.51.2:8787"
	if w := at(h, http.MethodGet, "/api/projects", ts); w.Code != http.StatusForbidden {
		t.Fatalf("precondition: with no Listen, Host %s: %d, want 403", ts, w.Code)
	}
	s.Listen = ts
	if w := at(h, http.MethodGet, "/api/projects", ts); w.Code != http.StatusOK {
		t.Errorf("GET under the listen address %s: %d %s, want 200", ts, w.Code, w.Body.String())
	}
	if w := post(h, "/api/pause?project=pj", `{"clear":true}`, ts); w.Code != http.StatusOK {
		t.Errorf("the page's POST under the listen address %s: %d %s, want 200", ts, w.Code, w.Body.String())
	}
	if n := len(spy.all()); n != 1 {
		t.Errorf("serve was asked %d times, want once (the POST)", n)
	}
	for _, host := range []string{"100.67.51.2:9000", "100.67.51.2", "100.67.51.3:8787", "192.168.1.21:8787",
		"evil.example:8787"} {
		if w := at(h, http.MethodGet, "/api/projects", host); w.Code != http.StatusForbidden ||
			!strings.Contains(w.Body.String(), host) {
			t.Errorf("GET under Host %s: %d %s, want 403 naming it", host, w.Code, w.Body.String())
		}
	}
	s.Listen = "[fd7a:115c:a1e0::1]:8787"
	if w := at(h, http.MethodGet, "/api/projects", "[fd7a:115c:a1e0::1]:8787"); w.Code != http.StatusOK {
		t.Errorf("GET under the IPv6 listen address: %d %s, want 200", w.Code, w.Body.String())
	}
}

// TestTailscaleName: `tailscale status --json`'s Self.DNSName is obor web's name, lower case and without its trailing
// dot, read within tailscaleWait; a failed command, unreadable JSON or no name is no name, with the reason. With no
// tailscale CLI at all — neither on PATH nor Tailscale's Mac app — there is no name either.
func TestTailscaleName(t *testing.T) {
	for _, c := range []struct {
		name, out, want string
		fail            bool
	}{
		{"trailing dot dropped and lower case", `{"Self":{"DNSName":"MacBook-Pro.tailnet-abc.ts.net."}}`,
			"macbook-pro.tailnet-abc.ts.net", false},
		{"no trailing dot", `{"Self":{"DNSName":"mac.tailnet-abc.ts.net"}}`, "mac.tailnet-abc.ts.net", false},
		{"other fields aside", `{"Self":{"DNSName":"mac.ts.net.","TailscaleIPs":["100.67.51.2"]},"Peer":{}}`,
			"mac.ts.net", false},
		{"no name", `{"Self":{}}`, "", true},
		{"not JSON", `not json`, "", true},
		{"a command that fails", "", "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := tailscaleBin{path: "/fake/tailscale", word: "tailscale"}
			run := func(ctx context.Context, path string, args ...string) ([]byte, error) {
				if path != bin.path || strings.Join(args, " ") != "status --json" {
					t.Errorf("ran %q %v, want %q status --json", path, args, bin.path)
				}
				if d, ok := ctx.Deadline(); !ok || time.Until(d) > tailscaleWait {
					t.Errorf("the read's context has no deadline within %v", tailscaleWait)
				}
				if c.fail && c.out == "" {
					return nil, errors.New("exit status 1")
				}
				return []byte(c.out), nil
			}
			got, err := tailscaleName(context.Background(), bin, run)
			if got != c.want || (err != nil) != c.fail {
				t.Errorf("tailscaleName() = %q, %v; want %q, an error: %v", got, err, c.want, c.fail)
			}
		})
	}
	t.Setenv("PATH", t.TempDir())
	app := tailscaleApp
	tailscaleApp = filepath.Join(t.TempDir(), "Tailscale")
	t.Cleanup(func() { tailscaleApp = app })
	if name, err := TailscaleName(context.Background()); err == nil || name != "" {
		t.Errorf("no CLI: TailscaleName() = %q, %v; want no name and the reason", name, err)
	}
}

// a project whose config has a key this binary does not know (a long-running obor web older than the config:
// "unknown field roles.researcher") is served with the warning among the view's notes instead of failing the page,
// and a stopped project says so; the landing's row carries no error.
func TestViewOfANewerConfigWarns(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("zz_future", "")) // agents.roles.<name> is a custom role now, no unknown key
	p.Spec("T-01", "# T-01 — stored, never dispatched\n\nDifficulty: simple\n")
	if _, unknown, err := config.LoadForValidate(p.Root); err != nil || len(unknown) != 1 {
		t.Fatalf("precondition: the strict validate load refuses the unknown key: %q, %v", unknown, err)
	}
	if err := project.WriteStopMarker(p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	h := (&Server{Projects: func() []project.Project { return []project.Project{{Name: "proj", Root: p.Root}} }, Env: p.Env()}).Handler()
	r := get(t, h, "/api/view?project=proj")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/view: %d %s", r.Code, r.Body.String())
	}
	var v view.Project
	decode(t, r, &v)
	if len(v.Notes) != 2 || !strings.HasPrefix(v.Notes[0], "WARN ") || !strings.Contains(v.Notes[0], `"zz_future"`) ||
		v.Notes[1] != project.StoppedLine {
		t.Errorf("notes %q, want the unknown key's warning and the stopped line", v.Notes)
	}
	// the page's view is view.Build's (view.Load), and serve is down: T-01's stored spec is not listed as never
	// dispatched.
	if len(v.Queue.Waiting) != 0 {
		t.Errorf("queue %+v, want none with serve down: a stored-only spec is not listed", v.Queue.Waiting)
	}
	var entries []ProjectsEntry
	decode(t, get(t, h, "/api/projects"), &entries)
	if len(entries) != 1 || entries[0].Error != "" {
		t.Errorf("/api/projects: %+v, want the project without an error", entries)
	}
}

// TestOverviewShowsWorkingRoles: a project whose only work is a working deep dive lists it in /api/projects
// (busy stays the lane count, and working counts the deep dive alone); a role with a brief waiting counts as listed,
// not as at work; a stopped role and an idle one are not listed; and the page script shows the roles on the card.
func TestOverviewShowsWorkingRoles(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("agents.roles.deep_dive", "opus"),
		testkit.Set("agents.roles.reviewer", "opus"),
		testkit.Set("agents.roles.advisor", "opus"))
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	deep, rev, adv := cfg.AgentName("deep_dive", ""), cfg.AgentName("reviewer", ""), cfg.AgentName("advisor", "")
	now := time.Now()
	ss := wire.Status{Since: now.Add(-time.Hour).UTC().Format(time.RFC3339), Connected: true,
		Project: &wire.ProjectStatus{Name: "pj", Root: p.Root,
			Agents:  []wire.AgentStatus{{Pane: "w1:p1", Name: deep, Agent: "claude", Status: "working", Age: 540}},
			Stopped: []string{rev},
			Briefs:  []wire.BriefStatus{{To: adv}}}}
	v := view.Build(view.Input{Status: ss, Lanes: laneTable(p, cfg, nil), Now: now, Events: 20})
	if len(v.Roles) < 3 {
		t.Fatalf("precondition: the view lists the three roles: %+v", v.Roles)
	}
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} }, Env: p.Env(),
		Build: func(context.Context, string) (view.Project, error) { return v, nil }}
	var entries []ProjectsEntry
	decode(t, get(t, s.Handler(), "/api/projects"), &entries)
	if len(entries) != 1 || entries[0].Busy != 0 {
		t.Fatalf("/api/projects: %+v, want one project with no busy lane", entries)
	}
	got := map[string]string{}
	for _, r := range entries[0].Roles {
		got[r.Role] = r.Status
	}
	if len(got) != 2 || got["deep_dive"] != "working" {
		t.Errorf("roles %v, want the working deep dive and the advisor with a brief only", got)
	}
	if _, ok := got["advisor"]; !ok {
		t.Errorf("roles %v: the advisor has a brief waiting and counts", got)
	}
	if _, ok := got["reviewer"]; ok {
		t.Errorf("roles %v: the stopped reviewer is listed", got)
	}
	// the advisor has a brief but no working pane: listed, not one of the agents at work
	if entries[0].Working != 1 {
		t.Errorf("/api/projects: working %d, want 1 (the deep dive only)", entries[0].Working)
	}
	if !strings.Contains(bundle(t), ".roles") {
		t.Error("the page does not read the overview's roles")
	}
}

// TestOverviewShowsWorkingLead: /api/projects lists the lead among the agents at work while its pane works (with every
// lane free, its status is not the lane count's), and not while it is idle.
func TestOverviewShowsWorkingLead(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead agent")
	}
	entries := func(t *testing.T, status string) ProjectsEntry {
		t.Helper()
		ss := wire.Status{Connected: true, Project: &wire.ProjectStatus{Name: "pj", Root: p.Root,
			Agents: []wire.AgentStatus{{Pane: "w1:p1", Name: lead, Agent: "claude", Status: status, Age: 90}}}}
		v := view.Build(view.Input{Status: ss, Lanes: laneTable(p, cfg, nil), Now: time.Now(), Events: 20})
		if v.Lead == nil || v.Lead.Status != status {
			t.Fatalf("precondition: the view's lead has status %q: %+v", status, v.Lead)
		}
		if len(v.Lanes) != 0 || slices.ContainsFunc(v.Roles, func(r view.Role) bool { return r.Status != "" || r.Brief != nil }) {
			t.Fatalf("precondition: no busy lane and no role agent at work: %+v, %+v", v.Lanes, v.Roles)
		}
		s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} }, Env: p.Env(),
			Build: func(context.Context, string) (view.Project, error) { return v, nil }}
		var got []ProjectsEntry
		decode(t, get(t, s.Handler(), "/api/projects"), &got)
		if len(got) != 1 {
			t.Fatalf("/api/projects: %+v, want one project", got)
		}
		return got[0]
	}
	working := entries(t, "working")
	if working.Busy != 0 || working.Free != 0 {
		t.Errorf("/api/projects: busy %d, free %d, want no lane", working.Busy, working.Free)
	}
	if len(working.Roles) != 1 || working.Roles[0].Role != "lead" || working.Roles[0].Agent != lead {
		t.Errorf("/api/projects roles %+v, want the working lead %s", working.Roles, lead)
	}
	if working.Working != 1 {
		t.Errorf("/api/projects: working %d, want 1 (the lead at work)", working.Working)
	}
	idle := entries(t, "idle")
	if len(idle.Roles) != 0 || idle.Working != 0 {
		t.Errorf("/api/projects: roles %+v, working %d, want none with the lead idle", idle.Roles, idle.Working)
	}
	// a lead working or idle is not waiting: the list is empty, not null; no owner-wait in force is none.
	for _, e := range []ProjectsEntry{working, idle} {
		if e.Waiting == nil || len(e.Waiting) != 0 || e.OwnerWait != nil {
			t.Errorf("/api/projects: waiting %+v, owner_wait %+v; want an empty list and none", e.Waiting, e.OwnerWait)
		}
	}
}

// /api/projects counts the agents' recorded background processes for the overview card (a long
// foreground command is not counted), and an agent page shows the processes its read supplies (the narrow agent
// read scans none; the overview is where they are read); the page reads both.
func TestBackgroundOnOverviewAndAgentPage(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Dispatched("L-01") // its row holds T-01, not landed: busy
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	lead := cfg.AgentName("lead", "")
	ss := wire.Status{Connected: true, Project: &wire.ProjectStatus{Name: "pj", Root: p.Root, Agents: []wire.AgentStatus{
		{Pane: "w1:p1", Name: "pj-l1", Lane: "L-01", Status: "working"}, {Pane: "w1:p2", Name: lead, Status: "idle"}}}}
	conv := view.Background{PID: 42, Command: "python convert.py", Background: true, Label: "convert maps", Age: 900}
	v := view.Build(view.Input{Status: ss, Lanes: laneTable(p, cfg, oneLane), Now: time.Now(), Events: 20,
		Background: map[string][]view.Background{"pj-l1": {conv}, lead: {{PID: 7, Command: "sleep 600", Background: true, Age: 45},
			{PID: 8, Command: "go test ./...", Age: 300}}}})
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} }, Env: p.Env(),
		Build: func(context.Context, string) (view.Project, error) { return v, nil },
		Agent: func(context.Context, string) (view.Detail, error) { return view.Detail{Root: p.Root, Project: v}, nil }}
	var entries []ProjectsEntry
	decode(t, get(t, s.Handler(), "/api/projects"), &entries)
	if len(entries) != 1 || entries[0].Background != 2 {
		t.Errorf("/api/projects: %+v, want 2 background processes", entries)
	}
	// the fleet page's lanes: L-01 busy with T-01 and its agent
	if l := entries[0].Lanes; len(l) != 1 || l[0].Lane != "L-01" || l[0].Task.Task != "T-01" || l[0].Agent != "pj-l1" {
		t.Errorf("/api/projects lanes %+v, want L-01 on T-01 with pj-l1", l)
	}
	var a view.AgentDetail
	decode(t, get(t, s.Handler(), "/api/agent?project=pj&agent=pj-l1"), &a)
	if len(a.Background) != 1 || a.Background[0] != conv {
		t.Errorf("agent background %+v, want %+v", a.Background, conv)
	}
	if !strings.Contains(bundle(t), ".background") {
		t.Error("the page does not read the agents' background processes")
	}
}

// TestNoPageCanFrameTheWeb: every response, the page, an asset, an API route, a v1 route, the stream and a refusal,
// tells a browser not to frame it, so a crafted page cannot frame Send, Interrupt, Resume or Setup's switch.
func TestNoPageCanFrameTheWeb(t *testing.T) {
	_, _, s := fixture(t)
	h := s.Handler()
	entries, err := fs.ReadDir(distFS, "assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("dist/assets: %v", err)
	}
	routes := []struct{ method, url string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/assets/" + entries[0].Name()},
		{http.MethodGet, "/api/projects"},
		{http.MethodGet, "/api/v1/meta"},
		{http.MethodHead, "/api/v1/agent/stream?project=pj&agent=pj-l1"},
		{http.MethodGet, "/api/nothing"},
	}
	for _, c := range routes {
		w := at(h, c.method, c.url, DefaultListen)
		if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s %s: X-Frame-Options %q, want DENY", c.method, c.url, got)
		}
		if got := w.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
			t.Errorf("%s %s: Content-Security-Policy %q, want frame-ancestors 'none'", c.method, c.url, got)
		}
	}
	// a refusal is a response too
	w := at(h, http.MethodGet, "/api/projects", "evil.example:8787")
	if w.Code != http.StatusForbidden || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("a foreign Host: %d, X-Frame-Options %q; want 403 with DENY", w.Code, w.Header().Get("X-Frame-Options"))
	}
}

// gzipGet runs one GET as the page sends it, accepting gzip.
func gzipGet(t *testing.T, h http.Handler, url string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, url, nil)
	r.Host = DefaultListen
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// TestGzipWhenAccepted: an asset and the JSON are compressed when the client accepts gzip and decode to the plain
// bytes, and come plain without it; a compressed answer varies by Accept-Encoding.
func TestGzipWhenAccepted(t *testing.T) {
	_, _, s := fixture(t)
	h := s.Handler()
	entries, err := fs.ReadDir(distFS, "assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("dist/assets: %v", err)
	}
	asset := "assets/" + entries[0].Name()
	want, err := fs.ReadFile(distFS, asset)
	if err != nil {
		t.Fatal(err)
	}
	plain := get(t, h, "/"+asset)
	if enc := plain.Header().Get("Content-Encoding"); enc != "" {
		t.Errorf("an asset without Accept-Encoding: Content-Encoding %q, want none", enc)
	}
	if !bytes.Equal(plain.Body.Bytes(), want) {
		t.Errorf("an asset without Accept-Encoding is not the stored file")
	}
	zipped := gzipGet(t, h, "/"+asset)
	if enc := zipped.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("an asset accepting gzip: Content-Encoding %q, want gzip", enc)
	}
	if !slices.Contains(zipped.Header().Values("Vary"), "Accept-Encoding") {
		t.Errorf("an asset accepting gzip: Vary %v, want Accept-Encoding", zipped.Header().Values("Vary"))
	}
	zr, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatalf("an asset accepting gzip: %v", err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("an asset accepting gzip: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("an asset accepting gzip decodes to %d bytes, want the stored %d", len(got), len(want))
	}
	// the JSON of an API route is compressed the same way
	zj := gzipGet(t, h, "/api/v1/meta")
	if enc := zj.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("/api/v1/meta accepting gzip: Content-Encoding %q, want gzip", enc)
	}
	jr, err := gzip.NewReader(zj.Body)
	if err != nil {
		t.Fatalf("/api/v1/meta accepting gzip: %v", err)
	}
	var m Meta
	if err := json.NewDecoder(jr).Decode(&m); err != nil {
		t.Fatalf("/api/v1/meta accepting gzip: %v", err)
	}
	if m.API != 1 || m.Build != buildID(distFS) {
		t.Errorf("/api/v1/meta accepting gzip %+v, want api 1 and the page's build", m)
	}
}
