//go:build e2e

package web

// The browser tests' backend (web/e2e, `make web-e2e`): obor web's own handlers (Server.Handler) serving the embedded
// page and /api, with serve and the terminal replaced by a script. Each test makes a scripted project of a named
// scenario (POST /e2e/new): one lead of the scenario's kind (claude) whose status, note and screen frame are
// the script's current step, as serve's status says them. obor web builds the stream's row from that and the frame, as
// it does on serve's answer. Every write the page sends reaches Server.Call, which records it (GET /e2e/writes: the request
// serve gets, with its arrival time) and answers it as the step says: a reply, a refusal, and the step its keys or
// text walk to; a terminal view's seen report (wire.SeenReq) is answered and not recorded. The terminal view's socket (Server.Term) paints the step's frame as the pane's screen, again at
// each step, and records what is typed into it (a write of method term: its keys or its text), walking the script by
// it as an answer's keys do. A step may hold its screen's first read for a while (a press's reply then reaches the
// page well before its screen does). POST /e2e/step moves the script one step on by hand (a new frame with no write),
// and GET /e2e/streams counts the stream connections open now (the agent's and the list feed's). The machine settings
// file lives in a temp state home, the Settings page lists the scripted projects, and /e2e/settings reads (GET) or
// writes (PUT; empty removes it) the file by hand, as an editor would. Whether other devices can open obor web is one of
// e2eReach's recorded Tailscale answers, read as obor reads Tailscale's own (POST /e2e/reach names it; none at first: no
// rule), never this machine's. The plugins of the Settings page are e2e_plugins_test.go's, the shown pages
// e2e_shown_test.go's. The frames are the
// conformance suite's captures (tests/conformance/testdata/question), some with the highlight moved or a mark changed.
//
// It runs only when asked: `go test -c -tags e2e` builds it, and the binary run with -test.run '^TestE2EBackend$'
// serves on WEB_E2E_LISTEN (default 127.0.0.1:0), writes its URL to WEB_E2E_ADDR_FILE, and stops on SIGTERM or
// SIGINT (web/e2e/setup.ts starts and stops it).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/testkit"
	"obor/internal/view"
)

// e2eCaptures is where the question frames come from.
var e2eCaptures = filepath.Join("..", "..", "tests", "conformance", "testdata", "question")

// e2eStep is one state of a scripted agent and what a write taken in it gets. Status and Note are its pane's status,
// Frame its screen. A write's reply is Reply ("": serve's own words for it) unless Refuse names a refusal code (Text its prose); the write then walks On key
// by key: each key typed in the terminal, "text" for its text, "prompt" for a prompt; a key On does not name leaves the
// step as it is. A refused write moves to On["refused"] when it names one.
type e2eStep struct {
	Status, Note, Frame string
	Reply               string
	Refuse, Text        string
	On                  map[string]int
}

// e2eScript is a scenario: its agent's kind and its steps.
type e2eScript struct {
	kind  string
	steps []e2eStep
}

// e2eWrite is one write as serve got it: its method (term: typed into the terminal view), the request (a term write's
// keys or text), the step it was taken at and when it arrived (unix ms).
type e2eWrite struct {
	Method string          `json:"method"`
	Req    json.RawMessage `json:"req"`
	Step   int             `json:"step"`
	At     int64           `json:"at"`
}

// e2eProject is one scripted project: its name, root and agent, its script and the step it is at, since when its
// agent has its status (the status's age) and since when it is at its step, the writes it took, and moved, closed at
// the next move (the terminal view repaints).
type e2eProject struct {
	name, root, agent string
	e2eScript
	at             int
	since, entered time.Time
	writes         []e2eWrite
	moved          chan struct{}
}

// move puts the script at step next; a new status starts its age anew.
func (p *e2eProject) move(next int) {
	if p.steps[next].Status != p.steps[p.at].Status {
		p.since = time.Now()
	}
	p.at, p.entered = next, time.Now()
	close(p.moved)
	p.moved = make(chan struct{})
}

// e2eBackend is the script behind Server: the projects by name, the config every project reads (cfgFile its
// .obor/config.json, copied into each project's root for the reads that load it there: the terminal view's) and the
// open stream connections.
type e2eBackend struct {
	base      string
	stateHome string // the settings file's state home (OBOR_STATE_HOME)
	reach     string // the e2eReach answer /api/reach gives; "broken": the route fails
	cfg       *config.Config
	cfgFile   string
	agent     string
	mu        sync.Mutex
	order     []*e2eProject
	streams   atomic.Int64
	// pluginLock is the plugin supervisor's lock, held while a set of plugins is there (e2e_plugins_test.go).
	pluginLock *project.Lock
	probes     []string // the requests a hostile page got through (e2e_shown_test.go)
}

// TestE2EBackend serves the scripted backend until it is stopped (see the file's comment). It is no test of its own:
// web/e2e's tests drive it through the page.
func TestE2EBackend(t *testing.T) {
	p := testkit.NewPlain(t)
	p.Config(testkit.Set("web.control", "on"))
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("the config names no lead")
	}
	b := &e2eBackend{base: t.TempDir(), cfg: cfg, cfgFile: filepath.Join(p.Root, ".obor", "config.json"), agent: lead,
		stateHome: t.TempDir(), reach: "no-rule"}
	// Kit is this checkout: /api/help reads its README, the text the page shows. The settings file lives in a temp state
	// home and the Settings page lists the scripted projects, never this machine's.
	s := &Server{Projects: b.list, Build: b.build, Rows: b.rows, Agent: b.detail, Task: b.detail, Call: b.call,
		Kit: filepath.Join("..", ".."), Term: b.term, StreamPoll: 250 * time.Millisecond, Env: b.env, Listed: b.listed,
		ClickFocus: true, Reach: b.reachOf,
		CommitDate: func(context.Context, string, string) time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) }}
	mux := http.NewServeMux()
	mux.HandleFunc("/e2e/reach", b.reachAPI)
	mux.HandleFunc("/api/reach", func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		broken := b.reach == "broken"
		b.mu.Unlock()
		if broken {
			fail(w, http.StatusInternalServerError, "scripted failure")
			return
		}
		s.Handler().ServeHTTP(w, r)
	})
	mux.HandleFunc("/e2e/settings", b.settingsAPI)
	mux.HandleFunc("/e2e/plugins", b.pluginsAPI)
	mux.HandleFunc("/e2e/plugins/", b.pluginsAPI)
	mux.HandleFunc("/e2e/new", b.newAPI)
	mux.HandleFunc("/e2e/writes", b.writesAPI)
	mux.HandleFunc("/e2e/step", b.stepAPI)
	mux.HandleFunc("/e2e/streams", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]int64{"open": b.streams.Load()})
	})
	mux.HandleFunc("/e2e/show", b.showAPI)
	mux.HandleFunc("/e2e/probes", b.probesAPI)
	mux.Handle("/", b.probed(b.counted(s.Handler())))
	listen := os.Getenv("WEB_E2E_LISTEN")
	if listen == "" {
		listen = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	url := "http://" + ln.Addr().String()
	if f := os.Getenv("WEB_E2E_ADDR_FILE"); f != "" {
		if err := os.WriteFile(f, []byte(url+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("e2e backend on", url)
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	_ = srv.Close()
}

// counted counts the stream connections open through h.
func (b *e2eBackend) counted(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == streamPath || r.URL.Path == feedStreamPath {
			b.streams.Add(1)
			defer b.streams.Add(-1)
		}
		h.ServeHTTP(w, r)
	})
}

// byRoot is the project at root (nil: none).
func (b *e2eBackend) byRoot(root string) *e2eProject {
	for _, p := range b.order {
		if p.root == root {
			return p
		}
	}
	return nil
}

// byName is the project of a control request's ?project= (nil: the 404 is written).
func (b *e2eBackend) byName(w http.ResponseWriter, r *http.Request) *e2eProject {
	name := r.URL.Query().Get("project")
	for _, p := range b.order {
		if p.name == name {
			return p
		}
	}
	http.Error(w, "no scripted project "+strconv.Quote(name), http.StatusNotFound)
	return nil
}

func (b *e2eBackend) list() []project.Project {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]project.Project, 0, len(b.order))
	for _, p := range b.order {
		out = append(out, project.Project{Name: p.name, Root: p.root})
	}
	return out
}

// listed is the scripted projects as the machine's list (none stopped).
func (b *e2eBackend) listed() []project.ListedProject {
	var out []project.ListedProject
	for _, p := range b.list() {
		out = append(out, project.ListedProject{Project: p})
	}
	return out
}

// env is the machine environment the settings and plugin routes read: OBOR_STATE_HOME, the temp state home, and a PATH.
func (b *e2eBackend) env(key string) (string, bool) {
	switch key {
	case "OBOR_STATE_HOME":
		return b.stateHome, true
	case "PATH":
		return "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin", true
	}
	return "", false
}

// settingsAPI is /e2e/settings, the settings file by hand: GET its bytes ("" for none), PUT them (an empty body removes
// the file), as an editor would, outside settings.Save.
func (b *e2eBackend) settingsAPI(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(b.stateHome, "settings.json")
	switch r.Method {
	case http.MethodGet:
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(data)
	case http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err == nil && len(data) == 0 {
			err = os.Remove(path)
			if os.IsNotExist(err) {
				err = nil
			}
		} else if err == nil {
			err = os.WriteFile(path, data, 0o600)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "GET or PUT", http.StatusMethodNotAllowed)
	}
}

// e2eReach are the recorded answers of tailscale status --json and tailscale serve status --json, by name.
var e2eReach = map[string]struct{ status, serve string }{
	"no-rule":    {rvRunning, `{}`},
	"listen":     {rvRunning, `{}`}, // the direct listener on the Mac's Tailscale address
	"serve":      {rvRunning, rvServeRoot},
	"funnel":     {rvRunning, rvFunnelRoot},
	"other-port": {rvRunning, `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8788"}}}}}`},
	// three ways in: the internet's on 8443, the tailnet's on 443, and one that runs in a terminal's foreground
	"several": {rvRunning, `{"TCP":{"443":{"HTTPS":true},"8443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}},` +
		`"mac.tailnet-abc.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:8443":true},` +
		`"Foreground":{"sess-1":{"TCP":{"10000":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:10000":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}}}}}`},
	"stopped":        {rvStopped, rvServeRoot},
	"stopped-funnel": {rvStopped, rvFunnelRoot},
	"stopped-bare":   {rvStopped, `{}`},
	"starting":       {`{"BackendState":"Starting"}`, `{}`},
	"signed-out":     {`{"BackendState":"NeedsLogin"}`, `{}`},
	"approval":       {`{"BackendState":"NeedsMachineAuth"}`, `{}`},
	"could-not-ask":  {"", ""},
}

// reachOf is Server.Reach: the named recorded answer as obor web words it for its listener, or for the Mac's
// Tailscale address when the state is the direct listener.
func (b *e2eBackend) reachOf(ctx context.Context, listen string) Reach {
	b.mu.Lock()
	rec := e2eReach[b.reach]
	missing := b.reach == "not-installed"
	direct := b.reach == "listen"
	b.mu.Unlock()
	if missing {
		return notInstalled(errors.New("no tailscale CLI: neither tailscale on PATH nor " + tailscaleApp))
	}
	if direct {
		listen = rvListen
	}
	r, _ := tailscaleReach(ctx, listen, tailscaleBin{path: "tailscale", word: "tailscale"},
		func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if rec.status == "" {
				return nil, errors.New("timed out")
			}
			if args[0] == "serve" {
				return []byte(rec.serve), nil
			}
			return []byte(rec.status), nil
		})
	return r
}

// reachAPI is POST /e2e/reach {"state": name}: the recorded answer from now on (an e2eReach name, not-installed or
// broken).
func (b *e2eBackend) reachAPI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, ok := e2eReach[body.State]; !ok && body.State != "not-installed" && body.State != "broken" {
		http.Error(w, "no recorded answer "+strconv.Quote(body.State), http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	b.reach = body.State
	b.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// viewOf is the project's view at its current step as serve answers it: serve up, the lead at the step's status and
// note.
func (b *e2eBackend) viewOf(root string) (view.Project, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byRoot(root)
	if p == nil {
		return view.Project{}, fmt.Errorf("no scripted project at %s", root)
	}
	st := p.steps[p.at]
	age := int64(time.Since(p.since).Seconds())
	a := wire.AgentStatus{Name: p.agent, Agent: p.kind, Pane: "w1:p1", Status: st.Status, Note: st.Note, Age: age}
	return view.Project{Serve: view.Serve{Up: true, Project: true},
		Lead:   &view.Role{Role: "lead", Agent: p.agent, Status: st.Status, Note: st.Note, Age: age},
		Agents: []wire.AgentStatus{a}}, nil
}

func (b *e2eBackend) build(_ context.Context, root string) (view.Project, error) {
	return b.viewOf(root)
}

func (b *e2eBackend) rows(_ context.Context, root string) (view.Rows, error) {
	v, err := b.viewOf(root)
	return view.Rows{Project: v, Config: b.cfg}, err
}

func (b *e2eBackend) detail(_ context.Context, root string) (view.Detail, error) {
	v, err := b.viewOf(root)
	return view.Detail{Root: root, Project: v}, err
}

// answerRows is a screen text's last port.AnswerScreen rows (agents.ScreenRows): the bottom of the screen, where a
// kind's rule finds a dialog.
func answerRows(text string) string {
	rows := agents.ScreenRows(text)
	if len(rows) > port.AnswerScreen {
		rows = rows[len(rows)-port.AnswerScreen:]
	}
	return strings.Join(rows, "\n")
}

// term is the agent's pane for the terminal view: a stream that paints the current step's frame as the whole screen,
// and again at each move of the script, at a size every frame of the script fits (the first paint carries it); and a
// control that records what is typed (e2eTermControl). The pane cannot be sized alone (no Fit).
func (b *e2eBackend) term(ctx context.Context, root, agent string) (TermPane, error) {
	b.mu.Lock()
	p := b.byRoot(root)
	if p == nil || agent != p.agent {
		b.mu.Unlock()
		return TermPane{}, launch.ErrUnknownAgent
	}
	cols, rows := 0, 0
	for _, st := range p.steps {
		lines := strings.Split(strings.TrimRight(st.Frame, "\n"), "\n")
		rows = max(rows, len(lines))
		for _, l := range lines {
			cols = max(cols, utf8.RuneCountInString(l))
		}
	}
	b.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan port.Chunk)
	go func() {
		defer close(ch)
		first := true
		for {
			b.mu.Lock()
			frame, moved := p.steps[p.at].Frame, p.moved
			b.mu.Unlock()
			c := port.Chunk{Data: []byte(strings.ReplaceAll(strings.TrimRight(frame, "\n"), "\n", "\r\n")), Repaint: true}
			if first {
				c.Cols, c.Rows, first = cols, rows, false
			}
			select {
			case ch <- c:
			case <-ctx.Done():
				return
			}
			select {
			case <-moved:
			case <-ctx.Done():
				return
			}
		}
	}()
	return TermPane{Pane: "w1:p1", Stream: &port.PaneStream{C: ch, Err: func() error { return nil }, Close: cancel},
		Control: &e2eTermControl{b: b, p: p}}, nil
}

// e2eTermControl types into a scripted pane: each SendKeys and Write is a write of method term (its keys, or its text
// and whether Enter followed), and walks the script by its keys ("text" for a text) as an answer's do.
type e2eTermControl struct {
	port.PaneControl
	b *e2eBackend
	p *e2eProject
}

func (c *e2eTermControl) SendKeys(_ context.Context, _ string, keys ...string) error {
	return c.typed(map[string]any{"keys": keys}, keys)
}

func (c *e2eTermControl) Write(_ context.Context, _, text string, submit bool) error {
	walk := []string{"text"}
	if submit {
		walk = append(walk, port.KeyEnter)
	}
	return c.typed(map[string]any{"text": text, "submit": submit}, walk)
}

// typed records req as a term write and walks the script by walk.
func (c *e2eTermControl) typed(req map[string]any, walk []string) error {
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	if err := c.p.record("term", req); err != nil {
		return err
	}
	c.p.walk(walk)
	return nil
}

// call is serve: the write recorded, answered by the current step, and the script walked on by its keys. A seen report
// from the terminal view is a view signal, not a write: answered and not recorded.
func (b *e2eBackend) call(_ context.Context, root string, r wire.Req) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byRoot(root)
	if p == nil {
		return "", errServeDown
	}
	if seen, ok := r.(*wire.SeenReq); ok {
		return "SEEN " + seen.Agent, nil
	}
	if err := p.record(r.Method(), r); err != nil {
		return "", err
	}
	st := p.steps[p.at]
	if st.Refuse != "" {
		if next, ok := st.On["refused"]; ok {
			p.move(next)
		}
		return "", &wire.Refusal{Code: st.Refuse, Text: st.Text}
	}
	reply := st.Reply
	var walk []string
	switch r.(type) {
	case *wire.OwnerPromptReq:
		walk = []string{"prompt"}
		if reply == "" {
			reply = "SENT to " + p.agent
		}
	default:
		return "", fmt.Errorf("the script takes no %s", r.Method())
	}
	p.walk(walk)
	return reply, nil
}

// record keeps a write serve got (under mu): its method, req as JSON, the step it was taken at and now.
func (p *e2eProject) record(method string, req any) error {
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	p.writes = append(p.writes, e2eWrite{Method: method, Req: raw, Step: p.at, At: time.Now().UnixMilli()})
	return nil
}

// walk moves the script by keys in order (under mu): each to the step the step it is at names for it in On.
func (p *e2eProject) walk(keys []string) {
	for _, key := range keys {
		if next, ok := p.steps[p.at].On[key]; ok {
			p.move(next)
		}
	}
}

// newAPI is POST /e2e/new {"scenario": name}: a new scripted project of that scenario, {project, agent}.
func (b *e2eBackend) newAPI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Scenario string `json:"scenario"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	script, err := e2eScenario(body.Scenario, b.agent)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	name := fmt.Sprintf("e2e-%d-%s", len(b.order)+1, body.Scenario)
	root := filepath.Join(b.base, name)
	cfg, err := os.ReadFile(b.cfgFile)
	if err == nil {
		err = os.MkdirAll(filepath.Join(root, ".obor"), 0o755)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(root, ".obor", "config.json"), cfg, 0o644)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b.order = append(b.order, &e2eProject{name: name, root: root, agent: b.agent, e2eScript: script, since: time.Now(),
		entered: time.Now(), moved: make(chan struct{})})
	writeJSON(w, http.StatusOK, map[string]string{"project": name, "agent": b.agent})
}

// writesAPI is GET /e2e/writes?project=: the writes the project's serve got, in order, and the step it is at.
func (b *e2eBackend) writesAPI(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byName(w, r)
	if p == nil {
		return
	}
	writes := p.writes
	if writes == nil {
		writes = []e2eWrite{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"writes": writes, "step": p.at})
}

// stepAPI is POST /e2e/step?project=: the script one step on, with no write (the last step stays); {step}.
func (b *e2eBackend) stepAPI(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byName(w, r)
	if p == nil {
		return
	}
	if p.at < len(p.steps)-1 {
		p.move(p.at + 1)
	}
	writeJSON(w, http.StatusOK, map[string]int{"step": p.at})
}

// e2eHighlight is frame with Claude's highlight (❯) on its numbered choice n.
func e2eHighlight(frame string, n int) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		for d := 1; d <= 9; d++ {
			mark := strconv.Itoa(d) + ". "
			if strings.HasPrefix(l, "  ❯ "+mark) || strings.HasPrefix(l, "    "+mark) {
				lead := "    "
				if d == n {
					lead = "  ❯ "
				}
				lines[i] = lead + strings.TrimPrefix(strings.TrimPrefix(l, "  ❯ "), "    ")
			}
		}
	}
	return strings.Join(lines, "\n")
}

// e2eScenario is a named scenario's script for agent (an unknown name, or a capture that cannot be read, is an error).
func e2eScenario(name, agent string) (e2eScript, error) {
	frames := map[string]string{}
	for _, f := range []string{"claude-keys-0-open.txt", "claude-keys-7-enter2.txt"} {
		b, err := os.ReadFile(filepath.Join(e2eCaptures, f))
		if err != nil {
			return e2eScript{}, err
		}
		frames[f] = string(b)
	}
	open, done := frames["claude-keys-0-open.txt"], frames["claude-keys-7-enter2.txt"]
	claude := func(steps ...e2eStep) (e2eScript, error) {
		return e2eScript{kind: "claude", steps: steps}, nil
	}
	switch name {
	case "keys":
		// The dialog: ↑ and ↓ move the highlight over choices 1-4.
		steps := make([]e2eStep, 4)
		for i := range steps {
			on := map[string]int{}
			if i > 0 {
				on["up"] = i - 1
			}
			if i < len(steps)-1 {
				on["down"] = i + 1
			}
			steps[i] = e2eStep{Status: "blocked", Frame: e2eHighlight(open, i+1), On: on}
		}
		return claude(steps...)

	case "chat": // idle at Claude's prompt (the phone's History test)
		return e2eScript{kind: "claude", steps: []e2eStep{{Status: "idle", Frame: done}}}, nil
	case "follow": // the agent works and its screen grows by a few lines a step
		steps := []e2eStep{}
		for i := range 8 {
			var out []string
			for n := 1; n <= 70+4*i; n++ {
				out = append(out, fmt.Sprintf("⏺ output line %d of step %d", n, i))
			}
			steps = append(steps, e2eStep{Status: "working", Frame: strings.Join(out, "\n") + "\n" + done})
		}
		return claude(steps...)
	case "stopped": // the agent is not running: the Terminal's slot shows its Start
		return claude(e2eStep{Status: "stopped", Frame: done})
	}
	return e2eScript{}, fmt.Errorf("no scenario %q (keys, chat, follow, stopped)", name)
}
