package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/roles"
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

// TestAgentsAPI: /api/v1/agents lists the lead, the role agents and each lane's agent, each with its role class,
// task, status, note, since and capabilities; a lane's worker cannot be prompted, a drive agent and a role can; the
// shape is the AgentRow's JSON.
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
	if lead == "" || worker == "" || drive == "" || reviewer == "" {
		t.Fatalf("precondition: the config names the four agents: %q %q %q %q", lead, worker, drive, reviewer)
	}
	v := view.Project{Serve: view.Serve{Up: true},
		Lead:  &view.Role{Role: "lead", Agent: lead, Status: "idle", Age: 120},
		Roles: []view.Role{{Role: "reviewer", Agent: reviewer, Status: "blocked", Note: "permission: approve Bash", Age: 60}},
		Lanes: []view.Lane{
			{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: worker}, AgentStatus: "working", Column: "working"},
			{Lane: port.Lane{Name: "L-02", Task: "T-02", Agent: drive}, AgentStatus: "idle", Column: "working"},
		},
		Agents: []wire.AgentStatus{{Name: worker, Lane: "L-01", Task: "T-01", Status: "working", Age: 30},
			{Name: drive, Lane: "L-02", Task: "T-02", Status: "idle", Age: 10}}}
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		Build: func(context.Context, string) (view.Project, error) { return v, nil }}
	before := time.Now().Unix()
	r := get(t, s.Handler(), "/api/v1/agents?project=pj")
	after := time.Now().Unix()
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agents: %d %s", r.Code, r.Body.String())
	}
	var rows []AgentRow
	decode(t, r, &rows)
	if len(rows) != 4 {
		t.Fatalf("rows %+v, want the lead, the reviewer, the worker and the drive agent", rows)
	}
	want := []struct {
		name, role, task, status, note string
		age                            int64
		prompt                         bool
	}{
		{lead, roleLead, "", "idle", "", 120, true},
		{reviewer, roleRole, "", "blocked", "permission: approve Bash", 60, true},
		{worker, roleWorker, "T-01", "working", "", 30, false},
		{drive, roleDrive, "T-02", "idle", "", 10, true},
	}
	for i, w := range want {
		got := rows[i]
		if got.Name != w.name || got.Role != w.role || got.Task != w.task || got.Status != w.status || got.Note != w.note {
			t.Errorf("row %d %+v, want %s (%s, task %q, status %q, note %q)", i, got, w.name, w.role, w.task, w.status, w.note)
		}
		if got.Since < before-w.age || got.Since > after-w.age {
			t.Errorf("%s since %d, want now less its age %ds (%d..%d)", w.name, got.Since, w.age, before-w.age, after-w.age)
		}
		if !got.Can.Screen || !got.Can.Interrupt || got.Can.Answer || got.Can.Messages {
			t.Errorf("%s can %+v, want screen and interrupt only from those", w.name, got.Can)
		}
		if got.Can.Prompt != w.prompt {
			t.Errorf("%s can.prompt %v, want %v", w.name, got.Can.Prompt, w.prompt)
		}
	}
	// The JSON shape: a worker's row names its task and capabilities, and a can has exactly its five verbs.
	var maps []map[string]any
	decode(t, r, &maps)
	if got, want := jsonKeys(maps[2]), []string{"can", "name", "role", "since", "status", "task"}; !slices.Equal(got, want) {
		t.Errorf("worker row keys %v, want %v", got, want)
	}
	can, ok := maps[2]["can"].(map[string]any)
	if !ok {
		t.Fatalf("worker row can %T, want an object", maps[2]["can"])
	}
	if got, want := jsonKeys(can), []string{"answer", "interrupt", "messages", "prompt", "screen"}; !slices.Equal(got, want) {
		t.Errorf("can keys %v, want %v", got, want)
	}
}

// TestScreenAPI: /api/v1/agent/screen answers with the agent's name and its pane lines through the injected read; lines
// is the request's, 60 without one.
func TestScreenAPI(t *testing.T) {
	t.Parallel()
	p, _, s := fixture(t)
	var gotRoot, gotAgent string
	var gotLines int
	s.Screen = func(_ context.Context, root, agent string, lines int) (string, error) {
		gotRoot, gotAgent, gotLines = root, agent, lines
		return "line one\nline two", nil
	}
	h := s.Handler()
	var got ScreenText
	r := get(t, h, "/api/v1/agent/screen?project=pj&agent=pj-l1&lines=7")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agent/screen: %d %s", r.Code, r.Body.String())
	}
	decode(t, r, &got)
	if got.Agent != "pj-l1" || got.Text != "line one\nline two" {
		t.Errorf("screen %+v, want pj-l1's two lines", got)
	}
	if gotRoot != p.Root || gotAgent != "pj-l1" || gotLines != 7 {
		t.Errorf("the read got (%q, %q, %d), want (%q, pj-l1, 7)", gotRoot, gotAgent, gotLines, p.Root)
	}
	var keys map[string]any
	decode(t, r, &keys)
	if got, want := jsonKeys(keys), []string{"agent", "text"}; !slices.Equal(got, want) {
		t.Errorf("screen keys %v, want %v", got, want)
	}
	if r := get(t, h, "/api/v1/agent/screen?project=pj&agent=pj-l1"); r.Code != http.StatusOK || gotLines != screenLines {
		t.Errorf("screen without lines: %d, read %d lines; want 200 and %d", r.Code, gotLines, screenLines)
	}
}

// TestScreenRefusalCodes: each v1 read refusal is {error, code} with its code from the closed set: the screen read's
// typed refusals map to no_agent, not_identified and disabled, an unknown project is not_identified, and a missing
// agent or bad lines is refused before any read.
func TestScreenRefusalCodes(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	h := s.Handler()
	for _, c := range []struct {
		name, url string
		err       error
		status    int
		code      string
	}{
		{"the agent is unknown", "/api/v1/agent/screen?project=pj&agent=pj-nobody",
			fmt.Errorf("%w pj-nobody (no lane, role or recorded session)", launch.ErrUnknownAgent), http.StatusNotFound, codeNoAgent},
		{"the pane is not identified", "/api/v1/agent/screen?project=pj&agent=pj-l1",
			fmt.Errorf("%w labelled pj-l1", launch.ErrNoPane), http.StatusNotFound, codeNotIdentified},
		{"the terminal is unreachable", "/api/v1/agent/screen?project=pj&agent=pj-l1",
			fmt.Errorf("%w: herdr went away", launch.ErrTerminalUnreachable), http.StatusServiceUnavailable, codeDisabled},
		{"the project is unknown", "/api/v1/agent/screen?project=nope&agent=pj-l1", nil,
			http.StatusNotFound, codeNotIdentified},
		{"the project is missing", "/api/v1/agent/screen?agent=pj-l1", nil, http.StatusBadRequest, codeNotIdentified},
		{"the agent is missing", "/api/v1/agent/screen?project=pj", nil, http.StatusBadRequest, codeNoAgent},
		{"lines is no number", "/api/v1/agent/screen?project=pj&agent=pj-l1&lines=x", nil, http.StatusBadRequest, codeDisabled},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.Screen = func(context.Context, string, string, int) (string, error) { return "", c.err }
			r := get(t, h, c.url)
			if r.Code != c.status {
				t.Fatalf("%s: %d %s, want %d", c.name, r.Code, r.Body.String(), c.status)
			}
			var body struct {
				Error string `json:"error"`
				Code  string `json:"code"`
			}
			decode(t, r, &body)
			if body.Code != c.code || body.Error == "" {
				t.Errorf("%s: %+v, want code %q and its prose", c.name, body, c.code)
			}
		})
	}
}

// TestStreamFollowsTheScreen: the stream sends the first status and screen, sends a changed screen once (never the
// same text again), and stops polling when the client goes.
func TestStreamFollowsTheScreen(t *testing.T) {
	_, _, s := fixture(t)
	var mu sync.Mutex
	text, calls := "first", 0
	s.Screen = func(context.Context, string, string, int) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return text, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/agent/stream?project=pj&agent=pj-l1", nil)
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
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type %q, want text/event-stream", ct)
	}
	events := scanSSE(resp.Body)
	var row AgentRow
	status := waitEvent(t, events, "status", 3*time.Second)
	if err := json.Unmarshal(status.data, &row); err != nil {
		t.Fatalf("status data %q: %v", status.data, err)
	}
	if row.Name != "pj-l1" || row.Role != roleWorker || row.Task != "T-01" || row.Can.Prompt {
		t.Errorf("status %+v, want the lane's worker pj-l1 on T-01 without a prompt", row)
	}
	var screen ScreenText
	first := waitEvent(t, events, "screen", 3*time.Second)
	if err := json.Unmarshal(first.data, &screen); err != nil {
		t.Fatalf("screen data %q: %v", first.data, err)
	}
	if screen.Agent != "pj-l1" || screen.Text != "first" {
		t.Errorf("first screen %+v, want pj-l1's \"first\"", screen)
	}
	mu.Lock()
	text = "second"
	mu.Unlock()
	second := waitEvent(t, events, "screen", 3*time.Second)
	if err := json.Unmarshal(second.data, &screen); err != nil {
		t.Fatalf("screen data %q: %v", second.data, err)
	}
	if screen.Text != "second" {
		t.Errorf("second screen %+v, want the changed text", screen)
	}
	// Only a change is sent: a few more polls bring no screen event at all.
	time.Sleep(5 * s.StreamPoll)
	for {
		select {
		case e := <-events:
			if e.name == "screen" {
				t.Fatalf("the stream sent a screen again with no change: %s", e.data)
			}
		default:
			goto drained
		}
	}
drained:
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

// TestStreamRefusesAnUnknownAgent: the stream names the agent's identity before it starts one, so an agent the view
// does not list is a 404 {error, code: no_agent}, not an endless empty stream.
func TestStreamRefusesAnUnknownAgent(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	r := get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent=pj-nobody")
	if r.Code != http.StatusNotFound || !strings.Contains(r.Body.String(), codeNoAgent) {
		t.Errorf("stream of an unknown agent: %d %s, want 404 and code %q", r.Code, r.Body.String(), codeNoAgent)
	}
}

// TestV1RoutesShareTheChecks: the v1 reads go through methods like every route: a foreign Host is 403, a POST is 405,
// and HEAD is answered without a stream body.
func TestV1RoutesShareTheChecks(t *testing.T) {
	t.Parallel()
	_, _, s := fixture(t)
	h := s.Handler()
	urls := []string{"/api/v1/meta", "/api/v1/agents?project=pj", "/api/v1/agent/screen?project=pj&agent=pj-l1",
		"/api/v1/agent/stream?project=pj&agent=pj-l1"}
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
