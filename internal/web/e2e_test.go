//go:build e2e

package web

// The browser tests' backend (web/e2e, `make web-e2e`): obor web's own handlers (Server.Handler) serving the embedded
// page and /api, with serve and the terminal replaced by a script. Each test makes a scripted project of a named
// scenario (POST /e2e/new): one Claude lead whose status, note, screen frame and held question are the script's
// current step. Every write the page sends reaches Server.Call, which records it (GET /e2e/writes: the request serve
// gets, with its arrival time) and answers it as the step says: a reply, a refusal, and the step its keys walk to.
// POST /e2e/step moves the script one step on by hand (a new frame with no write), and GET /e2e/streams counts the
// stream connections open now (the agent's and the list feed's). The frames are the conformance suite's captures
// (tests/conformance/testdata/question), some with the highlight moved or a line added.
//
// It runs only when asked: `go test -c -tags e2e` builds it, and the binary run with -test.run '^TestE2EBackend$'
// serves on WEB_E2E_LISTEN (default 127.0.0.1:0), writes its URL to WEB_E2E_ADDR_FILE, and stops on SIGTERM or
// SIGINT (web/e2e/setup.ts starts and stops it).

import (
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

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/testkit"
	"obor/internal/view"
)

// e2eCaptures is where the frames come from.
var e2eCaptures = filepath.Join("..", "..", "tests", "conformance", "testdata", "question")

// e2eStep is one state of a scripted agent and what a write taken in it gets. Status and Note are its pane's status,
// Frame its screen, Question the question serve holds (only while blocked). A write's reply is Reply ("": serve's
// own words for it) unless Refuse names a refusal code (Text its prose); the write then walks On key by key: each key
// of a keys answer, "text" for its text, "question" for a form's answers, "prompt" for a prompt; a key On does not
// name leaves the step as it is. A refused write moves to On["refused"] when it names one.
type e2eStep struct {
	Status, Note, Frame string
	Question            *wire.Question
	Reply               string
	Refuse, Text        string
	On                  map[string]int
}

// e2eWrite is one write as serve got it: its method, the request, the step it was taken at and when it arrived (unix
// ms).
type e2eWrite struct {
	Method string          `json:"method"`
	Req    json.RawMessage `json:"req"`
	Step   int             `json:"step"`
	At     int64           `json:"at"`
}

// e2eProject is one scripted project: its name, root and agent, its steps and where it is, since when its agent has
// its status (the status's age), and the writes it took.
type e2eProject struct {
	name, root, agent string
	steps             []e2eStep
	at                int
	since             time.Time
	writes            []e2eWrite
}

// move puts the script at step next; a new status starts its age anew.
func (p *e2eProject) move(next int) {
	if p.steps[next].Status != p.steps[p.at].Status {
		p.since = time.Now()
	}
	p.at = next
}

// e2eBackend is the script behind Server: the projects by name, the config every project reads, and the open
// stream connections.
type e2eBackend struct {
	base    string
	cfg     *config.Config
	agent   string
	mu      sync.Mutex
	order   []*e2eProject
	streams atomic.Int64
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
	b := &e2eBackend{base: t.TempDir(), cfg: cfg, agent: lead}
	s := &Server{Projects: b.list, Build: b.build, Rows: b.rows, Agent: b.detail, Task: b.detail, Call: b.call,
		Screen: b.screen, StreamPoll: 250 * time.Millisecond}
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

// viewOf is the project's view at its current step: serve up, the lead at the step's status, note and question.
func (b *e2eBackend) viewOf(root string) (view.Project, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byRoot(root)
	if p == nil {
		return view.Project{}, fmt.Errorf("no scripted project at %s", root)
	}
	st := p.steps[p.at]
	age := int64(time.Since(p.since).Seconds())
	a := wire.AgentStatus{Name: p.agent, Agent: "claude", Pane: "w1:p1", Status: st.Status, Note: st.Note, Age: age}
	if st.Status == "blocked" {
		a.Question = st.Question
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

// screen is the current step's frame, its last lines rows, as the terminal's text read.
func (b *e2eBackend) screen(_ context.Context, root, agent string, lines int, _ bool) (launch.Screen, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byRoot(root)
	if p == nil || agent != p.agent {
		return launch.Screen{}, launch.ErrUnknownAgent
	}
	rows := strings.Split(strings.TrimRight(p.steps[p.at].Frame, "\n"), "\n")
	if len(rows) > lines {
		rows = rows[len(rows)-lines:]
	}
	return launch.Screen{Text: strings.Join(rows, "\n") + "\n", Format: port.FormatText}, nil
}

// call is serve: the write recorded, answered by the current step, and the script walked on by its keys.
func (b *e2eBackend) call(_ context.Context, root string, r wire.Req) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.byRoot(root)
	if p == nil {
		return "", errServeDown
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	p.writes = append(p.writes, e2eWrite{Method: r.Method(), Req: raw, Step: p.at, At: time.Now().UnixMilli()})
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
		case c.Question != "":
			walk = []string{"question"}
			if reply == "" {
				reply = wire.QuestionAnswered(p.agent, c.Question, 2*len(c.Answers))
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
	for _, key := range walk {
		if next, ok := p.steps[p.at].On[key]; ok {
			p.move(next)
		}
	}
	return reply, nil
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
	steps, err := e2eScenario(body.Scenario, b.agent)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	name := fmt.Sprintf("e2e-%d-%s", len(b.order)+1, body.Scenario)
	root := filepath.Join(b.base, name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b.order = append(b.order, &e2eProject{name: name, root: root, agent: b.agent, steps: steps, since: time.Now()})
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

// e2eFrame is a capture's text.
func e2eFrame(file string) (string, error) {
	b, err := os.ReadFile(filepath.Join(e2eCaptures, file))
	return string(b), err
}

// e2eHook is the question a capture's PreToolUse event asks (Claude's AskUserQuestion), as serve holds it.
func e2eHook(file string) (*wire.Question, error) {
	b, err := os.ReadFile(filepath.Join(e2eCaptures, file))
	if err != nil {
		return nil, err
	}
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
	if err := json.Unmarshal(b, &ev); err != nil {
		return nil, err
	}
	q := &wire.Question{ID: ev.ID}
	for _, item := range ev.Input.Questions {
		q.Questions = append(q.Questions, wire.QuestionItem{Header: item.Header, Question: item.Question,
			Options: item.Options, Multi: item.MultiSelect})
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

// e2eScenario is a named scenario's steps for agent (an unknown name, or a capture that cannot be read, is an error).
func e2eScenario(name, agent string) ([]e2eStep, error) {
	frames := map[string]string{}
	for _, f := range []string{"claude-keys-0-open.txt", "claude-keys-1-2.txt", "claude-keys-7-enter2.txt",
		"claude-digitone-0-open.txt", "claude-digitone-1-text.txt", "claude-digitone-2-enter.txt"} {
		text, err := e2eFrame(f)
		if err != nil {
			return nil, err
		}
		frames[f] = text
	}
	two, err := e2eHook("claude-keys-PreToolUse-0.json")
	if err != nil {
		return nil, err
	}
	one, err := e2eHook("claude-digitone-PreToolUse-0.json")
	if err != nil {
		return nil, err
	}
	open, second, done := frames["claude-keys-0-open.txt"], frames["claude-keys-1-2.txt"], frames["claude-keys-7-enter2.txt"]
	asked := func(on map[string]int) e2eStep {
		return e2eStep{Status: "blocked", Frame: open, Question: two, On: on}
	}
	idle := e2eStep{Status: "idle", Frame: done}
	switch name {
	case "question": // the two questions; Submit walks them and the dialog closes
		return []e2eStep{asked(map[string]int{"question": 1}), idle}, nil
	case "single": // one question
		oneOpen, oneDone := frames["claude-digitone-0-open.txt"], frames["claude-digitone-2-enter.txt"]
		return []e2eStep{{Status: "blocked", Frame: oneOpen, Question: one, On: map[string]int{"question": 1}},
			{Status: "idle", Frame: oneDone}}, nil
	case "partial": // the walk answers the first question, then stops at the multi-select
		st := asked(map[string]int{"question": 1})
		st.Reply = wire.QuestionPartial(agent, two.ID, "the multi-select did not show Cherry ticked: nothing more was sent")
		return []e2eStep{st, {Status: "blocked", Frame: second, Question: two}}, nil
	case "gone": // the dialog was answered in the terminal before the walk
		st := asked(map[string]int{"refused": 1})
		st.Refuse, st.Text = wire.AnswerGone, fmt.Sprintf("answer: %s holds no question %s (answered, dismissed or "+
			"replaced): nothing is sent", agent, two.ID)
		return []e2eStep{st, idle}, nil
	case "busy": // another answer is walking the dialog
		st := asked(nil)
		st.Refuse, st.Text = wire.AnswerBusy, fmt.Sprintf("answer: another answer is walking %s's dialog: nothing is "+
			"sent", agent)
		return []e2eStep{st}, nil
	case "mismatch": // a key went in from the terminal: the screen no longer shows the first question untouched
		st := asked(map[string]int{"refused": 1})
		st.Refuse, st.Text = wire.AnswerMismatch, fmt.Sprintf("answer: %s's screen does not show its question %s at "+
			"its first question, untouched: nothing is sent (obor read %s shows it)", agent, two.ID, agent)
		return []e2eStep{st, {Status: "blocked", Frame: second, Question: two}}, nil
	case "keys", "keysq":
		// The dialog with no question held (keys), or with the two questions held (keysq: the owner turns from the form
		// to the keys): ↑ and ↓ move the highlight over choices 1-5.
		var held *wire.Question
		if name == "keysq" {
			held = two
		}
		steps := make([]e2eStep, 5)
		for i := range steps {
			on := map[string]int{}
			if i > 0 {
				on["up"] = i - 1
			}
			if i < len(steps)-1 {
				on["down"] = i + 1
			}
			steps[i] = e2eStep{Status: "blocked", Frame: e2eHighlight(open, i+1), Question: held, On: on}
		}
		return steps, nil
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
		choose := map[string]int{"1": 6, "2": 7, "3": 8}
		steps = append(steps, e2eStep{Status: "blocked", Frame: e2eHighlight(oneOpen, 3), On: choose},
			e2eStep{Status: "blocked", Frame: e2eHighlight(oneOpen, 5), On: choose})
		for _, colour := range []string{"Red", "Green", "Blue"} {
			frame := strings.NewReplacer("→ 2Tone", "→ "+colour, "Q3A2TONE", "Q3A"+strings.ToUpper(colour)).Replace(closed)
			steps = append(steps, e2eStep{Status: "idle", Frame: frame})
		}
		return steps, nil
	case "follow": // the agent works and its screen grows by a few lines a step
		steps := []e2eStep{}
		for i := range 8 {
			var out []string
			for n := 1; n <= 70+4*i; n++ {
				out = append(out, fmt.Sprintf("⏺ output line %d of step %d", n, i))
			}
			steps = append(steps, e2eStep{Status: "working", Frame: strings.Join(out, "\n") + "\n" + done})
		}
		return steps, nil
	}
	return nil, fmt.Errorf("no scenario %q (question, single, partial, gone, busy, mismatch, keys, keysq, freerow, follow)", name)
}
