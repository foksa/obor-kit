//go:build e2e

package web

// The browser tests' backend (web/e2e, `make web-e2e`): obor web's own handlers (Server.Handler) serving the embedded
// page and /api, with serve and the terminal replaced by a script. Each test makes a scripted project of a named
// scenario (POST /e2e/new): one lead of the scenario's kind (claude, opencode or agy) whose status, note, screen frame
// and held question are the script's current step. serve's status says of the step what serve itself says: the held
// question once a read of the step's frame proved it in this blocked spell (and whether a question step proved it),
// and how the scenario's question ended (asked); obor web builds the stream's row from that and the frame, as it does
// on serve's answer. Every write the page sends reaches Server.Call, which records it (GET /e2e/writes: the request
// serve gets, with its arrival time) and answers it as the step says: a reply, a refusal, and the step its keys, text
// or action walk to. The terminal view's socket (Server.Term) paints the step's frame as the pane's screen, again at
// each step, and records what is typed into it (a write of method term: its keys or its text), walking the script by
// it as an answer's keys do. A step may hold its screen's first read for a while (a press's reply then reaches the
// page well before its screen does). POST /e2e/step moves the script one step on by hand (a new frame with no write),
// and GET /e2e/streams counts the stream connections open now (the agent's and the list feed's). The frames are the
// conformance suite's captures (tests/conformance/testdata/question), some with the highlight moved or a mark changed.
//
// It runs only when asked: `go test -c -tags e2e` builds it, and the binary run with -test.run '^TestE2EBackend$'
// serves on WEB_E2E_LISTEN (default 127.0.0.1:0), writes its URL to WEB_E2E_ADDR_FILE, and stops on SIGTERM or
// SIGINT (web/e2e/setup.ts starts and stops it).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// e2eCaptures is where the question frames come from; e2eDialogs the page's samples of the other dialogs (a
// permission dialog, Codex's); e2eTranscript the Claude transcript a chat scenario's agent has (its session e2eSession).
var (
	e2eCaptures   = filepath.Join("..", "..", "tests", "conformance", "testdata", "question")
	e2eDialogs    = filepath.Join("..", "..", "web", "src", "lib", "testdata")
	e2eTranscript = filepath.Join("..", "..", "kinds", "claude", "kind", "testdata", "messages", "conversation.jsonl")
)

const e2eSession = "s1"

// e2eStep is one state of a scripted agent and what a write taken in it gets. Status and Note are its pane's status,
// Frame its screen, Question the question serve holds (only while blocked: serve's status carries it once proven,
// e2eProject.prove), and Asked ("web" or "terminal"; "": none) how the scenario's question ended. A write's reply is
// Reply ("": serve's own words for it) unless Refuse names a refusal code (Text its prose); the write then walks On key
// by key: each key of a keys answer or typed in the terminal, "text" for its text, "action:<name>" for an action
// ("action:choose:<digit>" for a choice), "prompt" for a prompt; a key On does not name leaves the step as it is. A
// refused write moves to On["refused"] when it names one. Hold keeps every screen read waiting until the step has
// lasted that long.
type e2eStep struct {
	Status, Note, Frame string
	Question            *wire.Question
	Asked               string
	Reply               string
	Refuse, Text        string
	On                  map[string]int
	Hold                time.Duration
}

// e2eScript is a scenario: its agent's kind, the question it asks (asked's id), its steps, and whether serve's status
// names its transcript (chat: e2eTranscript, so the page shows its Chat).
type e2eScript struct {
	kind     string
	question *wire.Question
	steps    []e2eStep
	chat     bool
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
// agent has its status (the status's age) and since when it is at its step, the writes it took, serve's proof of the
// held question in this blocked spell (shown: a read showed one of its question steps; named: its last step named
// them; prove), and moved, closed at the next move (the terminal view repaints).
type e2eProject struct {
	name, root, agent string
	e2eScript
	at             int
	since, entered time.Time
	writes         []e2eWrite
	shown, named   bool
	moved          chan struct{}
}

// move puts the script at step next; a new status starts its age anew, and one that is not blocked ends serve's proof
// (sweepQuestions).
func (p *e2eProject) move(next int) {
	if p.steps[next].Status != p.steps[p.at].Status {
		p.since = time.Now()
	}
	if p.steps[next].Status != "blocked" {
		p.shown, p.named = false, false
	}
	p.at, p.entered = next, time.Now()
	close(p.moved)
	p.moved = make(chan struct{})
}

// prove is serve's screen check of the held question on the current step's frame (questionShownRule), latched for
// the blocked spell: whether serve's status carries the question now, and whether a question step proved it.
func (p *e2eProject) prove(cfg *config.Config) (proven, shown bool) {
	st := p.steps[p.at]
	if st.Status != "blocked" || st.Question == nil {
		return false, false
	}
	if k, ok := cfg.Kind(p.kind); ok {
		if seen, ok := agents.QuestionOnScreen(k, answerRows(st.Frame)); ok {
			asked := st.Question.Asked()
			at := agents.QuestionShown(seen, asked)
			p.shown = p.shown || at >= 0 && at < len(asked)
			p.named = p.named || at == len(asked) && agents.ReviewNames(seen, asked)
		}
	}
	return p.shown || p.named, p.shown
}

// e2eBackend is the script behind Server: the projects by name, the config every project reads (cfgFile its
// .obor/config.json, copied into each project's root for the reads that load it there: the terminal view's), the
// chat scenarios' transcript (e2eTranscript's absolute path) and the open stream connections.
type e2eBackend struct {
	base       string
	cfg        *config.Config
	cfgFile    string
	agent      string
	transcript string
	mu         sync.Mutex
	order      []*e2eProject
	streams    atomic.Int64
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
	transcript, err := filepath.Abs(e2eTranscript)
	if err != nil {
		t.Fatal(err)
	}
	b := &e2eBackend{base: t.TempDir(), cfg: cfg, cfgFile: filepath.Join(p.Root, ".obor", "config.json"), agent: lead,
		transcript: transcript}
	s := &Server{Projects: b.list, Build: b.build, Rows: b.rows, Agent: b.detail, Task: b.detail, Call: b.call,
		Screen: b.screen, Term: b.term, StreamPoll: 250 * time.Millisecond}
	mux := http.NewServeMux()
	mux.HandleFunc("/e2e/new", b.newAPI)
	mux.HandleFunc("/e2e/writes", b.writesAPI)
	mux.HandleFunc("/e2e/step", b.stepAPI)
	mux.HandleFunc("/e2e/streams", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]int64{"open": b.streams.Load()})
	})
	mux.Handle("/", b.counted(s.Handler()))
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

// viewOf is the project's view at its current step as serve answers it: serve up, the lead at the step's status and
// note, its question while serve's proof holds (prove), and how the scenario's question ended (asked).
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
	if proven, shown := p.prove(b.cfg); proven {
		a.Question, a.QuestionShown = st.Question, shown
	}
	if st.Asked != "" {
		a.Asked = &wire.QuestionEnd{ID: p.question.ID, How: st.Asked, At: p.entered.Unix()}
	}
	if p.chat {
		a.Session, a.Transcript = e2eSession, b.transcript
	}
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

// screen is the current step's frame, its last lines rows, as the terminal's text read: once the step has lasted its
// Hold.
func (b *e2eBackend) screen(ctx context.Context, root, agent string, lines int, _ bool) (launch.Screen, error) {
	b.mu.Lock()
	p := b.byRoot(root)
	if p == nil || agent != p.agent {
		b.mu.Unlock()
		return launch.Screen{}, launch.ErrUnknownAgent
	}
	wait := p.steps[p.at].Hold - time.Since(p.entered)
	b.mu.Unlock()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return launch.Screen{}, ctx.Err()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	rows := strings.Split(strings.TrimRight(p.steps[p.at].Frame, "\n"), "\n")
	if len(rows) > lines {
		rows = rows[len(rows)-lines:]
	}
	return launch.Screen{Text: strings.Join(rows, "\n") + "\n", Format: port.FormatText}, nil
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

// call is serve: the write recorded, answered by the current step, and the script walked on by its keys.
func (b *e2eBackend) call(_ context.Context, root string, r wire.Req) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byRoot(root)
	if p == nil {
		return "", errServeDown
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
	switch c := r.(type) {
	case *wire.AnswerReq:
		switch {
		case c.Action != "":
			walk = []string{"action:" + c.Action}
			if c.Action == "choose" {
				walk[0] += ":" + strconv.Itoa(c.Digit)
			}
			if reply == "" {
				reply = "ANSWERED " + p.agent + " (" + walk[0] + ")"
			}
		default:
			walk = append(walk, c.Keys...)
			if c.Text != "" {
				walk = append(walk, "text")
			}
			if reply == "" {
				reply = "ANSWERED " + p.agent + " (" + strings.Join(walk, ", ") + ")"
			}
		}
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

// e2eFrame is a capture's text (one of the page's samples when it names its folder: dialogs/…, screens/…).
func e2eFrame(file string) (string, error) {
	dir := e2eCaptures
	if strings.Contains(file, "/") {
		dir = e2eDialogs
	}
	b, err := os.ReadFile(filepath.Join(dir, file))
	return string(b), err
}

// e2eNoDialog is frame repainting: its rows from the dialog's first rule on are dots, so no reader finds a dialog in
// it and it has as many rows as frame.
func e2eNoDialog(frame string) string {
	lines := strings.Split(frame, "\n")
	from := len(lines)
	for i, l := range lines {
		if strings.HasPrefix(l, "───") {
			from = i
			break
		}
	}
	for i := from; i < len(lines); i++ {
		if lines[i] != "" || i < len(lines)-1 {
			lines[i] = "  ·"
		}
	}
	return strings.Join(lines, "\n")
}

// e2eQuestion is the question a capture's question event asks, as serve holds it: Claude's PreToolUse
// (AskUserQuestion), agy's PreToolUse (ask_question: its string options as labels) or OpenCode's tool.execute.before
// (question: its first line).
func e2eQuestion(kind, file string) (*wire.Question, error) {
	b, err := os.ReadFile(filepath.Join(e2eCaptures, file))
	if err != nil {
		return nil, err
	}
	if line, _, ok := bytes.Cut(b, []byte("\n")); ok {
		b = line
	}
	type item struct {
		Question, Header string
		Options          []wire.QuestionOption
		Multi            bool
	}
	var id string
	var items []item
	switch kind {
	case "claude":
		var ev struct {
			ID    string `json:"tool_use_id"`
			Input struct {
				Questions []struct {
					Question, Header string
					Options          []wire.QuestionOption
					MultiSelect      bool
				}
			} `json:"tool_input"`
		}
		err = json.Unmarshal(b, &ev)
		id = ev.ID
		for _, q := range ev.Input.Questions {
			items = append(items, item{q.Question, q.Header, q.Options, q.MultiSelect})
		}
	case "agy":
		var ev struct {
			ToolCall struct {
				ID   string `json:"id"`
				Args struct {
					Questions []struct {
						Question string   `json:"question"`
						Options  []string `json:"options"`
						Multi    bool     `json:"is_multi_select"`
					} `json:"questions"`
				} `json:"args"`
			} `json:"toolCall"`
		}
		err = json.Unmarshal(b, &ev)
		id = ev.ToolCall.ID
		for _, q := range ev.ToolCall.Args.Questions {
			it := item{Question: q.Question, Multi: q.Multi}
			for _, o := range q.Options {
				it.Options = append(it.Options, wire.QuestionOption{Label: o})
			}
			items = append(items, it)
		}
	case "opencode":
		var ev struct {
			ID    string `json:"id"`
			Input struct {
				Questions []struct {
					Question, Header string
					Options          []wire.QuestionOption
					Multiple         bool
				}
			}
		}
		err = json.Unmarshal(b, &ev)
		id = ev.ID
		for _, q := range ev.Input.Questions {
			items = append(items, item{q.Question, q.Header, q.Options, q.Multiple})
		}
	default:
		return nil, fmt.Errorf("no question event for kind %s", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	q := &wire.Question{ID: id}
	for _, it := range items {
		q.Questions = append(q.Questions, wire.QuestionItem{Header: it.Header, Question: it.Question, Options: it.Options,
			Multi: it.Multi})
	}
	if q.ID == "" || len(q.Questions) == 0 {
		return nil, errors.New(file + ": no question in the event")
	}
	return q, nil
}

// e2eHighlight is frame with Claude's highlight (❯) on its numbered choice n.
func e2eHighlight(frame string, n int) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		for d := 1; d <= 9; d++ {
			mark := strconv.Itoa(d) + ". "
			if strings.HasPrefix(l, "❯ "+mark) || strings.HasPrefix(l, "  "+mark) {
				lead := "  "
				if d == n {
					lead = "❯ "
				}
				lines[i] = lead + strings.TrimPrefix(strings.TrimPrefix(l, "❯ "), "  ")
			}
		}
	}
	return strings.Join(lines, "\n")
}

// e2eScenario is a named scenario's script for agent (an unknown name, or a capture that cannot be read, is an error).
func e2eScenario(name, agent string) (e2eScript, error) {
	frames := map[string]string{}
	for _, f := range []string{"claude-keys-0-open.txt", "claude-keys-1-2.txt", "claude-keys-7-enter2.txt",
		"claude-digitone-0-open.txt", "claude-digitone-1-text.txt", "claude-digitone-2-enter.txt",
		"claude-act-0-open.txt", "claude-act-1-next-right.txt", "claude-act-2-choose1-1.txt",
		"claude-act-4-back-left.txt", "claude-act-10-submit-enter.txt", "claude-act-11-submit-enter.txt",
		"opencode-act-0-open.txt", "opencode-act-1-next-tab.txt", "opencode-act-9-submit-enter.txt",
		"agy-act-0-open.txt", "agy-act-1-next-right.txt", "agy-act-8-submit-enter.txt",
		"dialogs/claude-herdr-permission.txt", "screens/herdr-codex-dialog.txt"} {
		text, err := e2eFrame(f)
		if err != nil {
			return e2eScript{}, err
		}
		frames[f] = text
	}
	questions := map[string]*wire.Question{}
	for name, ev := range map[string][2]string{"two": {"claude", "claude-keys-PreToolUse-0.json"},
		"one": {"claude", "claude-digitone-PreToolUse-0.json"}, "act": {"claude", "claude-act-PreToolUse-0.json"},
		"opencodeact": {"opencode", "opencode-act-execute-before.jsonl"}, "agyact": {"agy", "agy-act-PreToolUse-0.json"}} {
		q, err := e2eQuestion(ev[0], ev[1])
		if err != nil {
			return e2eScript{}, err
		}
		questions[name] = q
	}
	two, one := questions["two"], questions["one"]
	open, second, done := frames["claude-keys-0-open.txt"], frames["claude-keys-1-2.txt"], frames["claude-keys-7-enter2.txt"]
	// held is the two questions held on frame
	held := func(frame string) e2eStep { return e2eStep{Status: "blocked", Frame: frame, Question: two} }
	claude := func(steps ...e2eStep) (e2eScript, error) {
		return e2eScript{kind: "claude", question: two, steps: steps}, nil
	}
	switch name {
	case "answered":
		// The two questions at their start; by hand: Colour answered in the terminal (Fruits showing, the tab ☒), then
		// back to Colour, its tab still ☒.
		back := strings.Replace(open, "☐ Colour", "☒ Colour", 1)
		if back == open {
			return e2eScript{}, errors.New("claude-keys-0-open.txt: no ☐ Colour tab")
		}
		return claude(held(open), held(second), held(back))
	case "keys", "keysq":
		// The dialog with no question held (keys), or with the two questions held (keysq): ↑ and ↓ move the highlight
		// over choices 1-5.
		steps := make([]e2eStep, 5)
		for i := range steps {
			on := map[string]int{}
			if i > 0 {
				on["up"] = i - 1
			}
			if i < len(steps)-1 {
				on["down"] = i + 1
			}
			steps[i] = e2eStep{Status: "blocked", Frame: e2eHighlight(open, i+1), On: on}
			if name == "keysq" {
				steps[i].Question = two
			}
		}
		return claude(steps...)

	case "freerow":
		// The one question with the highlight on its empty free-text row (step 0): a digit there is typed into the row
		// (steps 1-3, as the capture's "2Tone" was); off the row (↑ to Blue, step 4; ↓ to Chat about this, step 5) a
		// digit chooses its colour and the dialog closes with it (steps 6-8).
		oneOpen, typed, closed := frames["claude-digitone-0-open.txt"], frames["claude-digitone-1-text.txt"],
			frames["claude-digitone-2-enter.txt"]
		steps := []e2eStep{{Status: "blocked", Frame: e2eHighlight(oneOpen, 4),
			On: map[string]int{"1": 1, "2": 2, "3": 3, "up": 4, "down": 5}}}
		for d := 1; d <= 3; d++ {
			steps = append(steps, e2eStep{Status: "blocked", Frame: strings.Replace(typed, "4. 2Tone", "4. "+strconv.Itoa(d), 1)})
		}
		// the choose action of the keys face: serve lifts the highlight off the row first, so the colour is chosen
		for d := 1; d <= 3; d++ {
			steps[0].On["action:choose:"+strconv.Itoa(d)] = 5 + d
		}
		choose := map[string]int{"1": 6, "2": 7, "3": 8}
		steps = append(steps, e2eStep{Status: "blocked", Frame: e2eHighlight(oneOpen, 3), On: choose},
			e2eStep{Status: "blocked", Frame: e2eHighlight(oneOpen, 5), On: choose})
		for _, colour := range []string{"Red", "Green", "Blue"} {
			frame := strings.NewReplacer("→ 2Tone", "→ "+colour, "Q3A2TONE", "Q3A"+strings.ToUpper(colour)).Replace(closed)
			steps = append(steps, e2eStep{Status: "idle", Frame: frame})
		}
		return e2eScript{kind: "claude", question: one, steps: steps}, nil
	case "act":
		// Claude's two questions on the keys face (the claude-act captures): Colour at its start; Next to Fruits, Next to
		// the Submit tab, Back; Submit answers from Fruits or the Submit tab closes the dialog.
		act := questions["act"]
		at := func(file string, on map[string]int) e2eStep {
			return e2eStep{Status: "blocked", Frame: frames[file], Question: act, On: on}
		}
		return e2eScript{kind: "claude", question: act, steps: []e2eStep{
			at("claude-act-0-open.txt", map[string]int{"action:next": 1}),
			at("claude-act-1-next-right.txt", map[string]int{"action:back": 0, "action:next": 2, "action:submit": 3}),
			at("claude-act-10-submit-enter.txt", map[string]int{"action:back": 1, "action:submit": 3}),
			{Status: "idle", Frame: frames["claude-act-11-submit-enter.txt"], Asked: "web"}}}, nil
	case "actmismatch":
		// Claude's Fruits on the keys face; Next is refused mismatch (the terminal went back to Colour first): the read
		// is Colour's.
		act := questions["act"]
		fruits := e2eStep{Status: "blocked", Frame: frames["claude-act-1-next-right.txt"], Question: act,
			Refuse: wire.AnswerMismatch, On: map[string]int{"refused": 1},
			Text: fmt.Sprintf("answer: %s's dialog does not take next now: nothing is sent", agent)}
		return e2eScript{kind: "claude", question: act, steps: []e2eStep{fruits,
			{Status: "blocked", Frame: frames["claude-act-4-back-left.txt"], Question: act}}}, nil
	case "keytable":
		// Claude's two questions on the keys face (the claude-act captures), for the page's keys:
		// Colour; Next to Fruits, Next to the Submit tab, Back each way; Submit answers from the Submit tab closes the
		// dialog.
		act := questions["act"]
		at := func(file string, on map[string]int) e2eStep {
			return e2eStep{Status: "blocked", Frame: frames[file], Question: act, On: on}
		}
		return e2eScript{kind: "claude", question: act, steps: []e2eStep{
			at("claude-act-0-open.txt", map[string]int{"action:next": 1}),
			at("claude-act-1-next-right.txt", map[string]int{"action:back": 0, "action:next": 2}),
			at("claude-act-10-submit-enter.txt", map[string]int{"action:back": 1, "action:submit": 3}),
			{Status: "idle", Frame: frames["claude-act-11-submit-enter.txt"], Asked: "web"}}}, nil
	case "arrowwait":
		// The dialog with no question held, the highlight on Red; ↓ moves it to Green, whose screen is first read 1.5 s
		// after the step began (the press's reply reaches the page well before its screen).
		return claude(e2eStep{Status: "blocked", Frame: e2eHighlight(open, 1), On: map[string]int{"down": 1}},
			e2eStep{Status: "blocked", Frame: e2eHighlight(open, 2), Hold: 1500 * time.Millisecond})
	case "chips", "unanswered":
		// Claude's two questions, their tab row reading Colour and Fruits with no answer. chips: Colour,
		// Next to Fruits. unanswered: Fruits (the read offers go), where an action is refused unanswered (nothing is
		// sent), then go walks to Colour.
		act := questions["act"]
		at := func(file string, on map[string]int) e2eStep {
			return e2eStep{Status: "blocked", Frame: frames[file], Question: act, On: on}
		}
		if name == "chips" {
			return e2eScript{kind: "claude", question: act, steps: []e2eStep{
				at("claude-act-0-open.txt", map[string]int{"action:next": 1}),
				at("claude-act-1-next-right.txt", nil)}}, nil
		}
		refused := at("claude-act-1-next-right.txt", map[string]int{"refused": 1})
		refused.Refuse, refused.Text = "unanswered", fmt.Sprintf("answer: %s's dialog has a question with no answer: "+
			"nothing is sent", agent)
		return e2eScript{kind: "claude", question: act, steps: []e2eStep{refused,
			at("claude-act-1-next-right.txt", map[string]int{"action:go": 2}),
			at("claude-act-0-open.txt", nil)}}, nil
	case "sendsubmit":
		// agy's two questions: Colour; Next to Fruits, the last question, where its own answer ends the
		// dialog (the read's closing: text).
		q := questions["agyact"]
		return e2eScript{kind: "agy", question: q, steps: []e2eStep{
			{Status: "blocked", Frame: frames["agy-act-0-open.txt"], Question: q, On: map[string]int{"action:next": 1}},
			{Status: "blocked", Frame: frames["agy-act-1-next-right.txt"], Question: q}}}, nil
	case "flicker":
		// Claude's Fruits on the keys face; by hand: Apple ticked, a frame read mid-repaint (no dialog),
		// Apple ticked again, the tick off.
		act := questions["act"]
		plain, ticked := frames["claude-act-1-next-right.txt"], frames["claude-act-2-choose1-1.txt"]
		st := func(frame string) e2eStep { return e2eStep{Status: "blocked", Frame: frame, Question: act} }
		return e2eScript{kind: "claude", question: act, steps: []e2eStep{st(plain), st(ticked), st(e2eNoDialog(ticked)),
			st(ticked), st(plain)}}, nil
	case "nothing": // blocked at a frame with no dialog any reader reads, no question held
		return claude(e2eStep{Status: "blocked", Frame: e2eNoDialog(open)})
	case "opencodeact", "agyact":
		// The kind's two questions on the keys face (its act captures): Next to the second question, whose Submit
		// answers closes the dialog.
		kind, pre := strings.TrimSuffix(name, "act"), strings.TrimSuffix(name, "act")+"-act-"
		next, end := pre+"1-next-tab.txt", pre+"9-submit-enter.txt"
		if kind == "agy" {
			next, end = pre+"1-next-right.txt", pre+"8-submit-enter.txt"
		}
		q := questions[name]
		return e2eScript{kind: kind, question: q, steps: []e2eStep{
			{Status: "blocked", Frame: frames[pre+"0-open.txt"], Question: q, On: map[string]int{"action:next": 1}},
			{Status: "blocked", Frame: frames[next], Question: q, On: map[string]int{"action:submit": 2}},
			{Status: "idle", Frame: frames[end], Asked: "web"}}}, nil
	case "endclosed", "endother", "endblink", "endpartial", "endgone", "endbusy":
		return e2eEnds(name, agent, questions["act"], frames), nil
	case "permission": // Claude's permission dialog: a digit chooses
		return claude(e2eStep{Status: "blocked", Frame: frames["dialogs/claude-herdr-permission.txt"]})
	case "codex": // Codex's approval dialog: no reader of serve's, the page's read
		return e2eScript{kind: "codex", steps: []e2eStep{
			{Status: "blocked", Frame: frames["screens/herdr-codex-dialog.txt"]}}}, nil
	case "chat": // idle at Claude's prompt, serve's status naming its transcript (the page shows Chat)
		return e2eScript{kind: "claude", steps: []e2eStep{{Status: "idle", Frame: done}}, chat: true}, nil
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
	}
	return e2eScript{}, fmt.Errorf("no scenario %q (answered, keys, keysq, freerow, act, actmismatch, keytable, "+
		"arrowwait, chips, unanswered, sendsubmit, flicker, nothing, opencodeact, agyact, endclosed, endother, endblink, "+
		"endpartial, endgone, endbusy, permission, codex, chat, follow)", name)
}

// e2eEnds is a scenario of how a question ends, or how an action of the keys face falls, on Claude's two questions
// (the claude-act captures, Fruits showing) with act held.
func e2eEnds(name, agent string, act *wire.Question, frames map[string]string) e2eScript {
	shown := frames["claude-act-1-next-right.txt"]
	at := func(frame string, on map[string]int) e2eStep {
		return e2eStep{Status: "blocked", Frame: frame, Question: act, On: on}
	}
	idle := func(how string) e2eStep {
		return e2eStep{Status: "idle", Frame: frames["claude-act-11-submit-enter.txt"], Asked: how}
	}
	script := func(steps ...e2eStep) e2eScript { return e2eScript{kind: "claude", question: act, steps: steps} }
	switch name {
	case "endclosed": // idle (the owner drafts a prompt), then Fruits; by hand: closed in the terminal
		return script(idle(""), at(shown, nil), idle("terminal"))
	case "endother": // Fruits, where Submit answers closes the dialog (answered from the web)
		return script(at(shown, map[string]int{"action:submit": 1}), idle("web"))
	case "endblink": // Fruits; by hand: one poll without the question (the highlight moved), then back with its id
		return script(at(shown, nil), e2eStep{Status: "blocked", Frame: e2eHighlight(shown, 2)}, at(shown, nil))
	case "endpartial": // Fruits, where Submit answers is partial with serve's why; the walk left the dialog at Colour
		st := at(shown, map[string]int{"action:submit": 1})
		st.Reply = wire.ActionPartial(agent, "submit", "submit stopped: question 1 is still open")
		return script(st, at(frames["claude-act-4-back-left.txt"], nil))
	case "endgone": // Fruits, where an action is refused gone (closed in the terminal a moment before); by hand: idle
		st := at(shown, nil)
		st.Refuse, st.Text = wire.AnswerGone, fmt.Sprintf("answer: %s waits at no question (pane w1:p1 idle): nothing "+
			"is sent", agent)
		return script(st, idle("terminal"))
	}
	// endbusy: Fruits, where an action is refused busy (another answer walks the dialog); the next one is taken, Next
	// to the Submit tab
	st := at(shown, map[string]int{"refused": 1})
	st.Refuse, st.Text = wire.AnswerBusy, fmt.Sprintf("answer: another answer is walking %s's dialog: nothing is sent",
		agent)
	return script(st, at(shown, map[string]int{"action:next": 2}), at(frames["claude-act-10-submit-enter.txt"], nil))
}
