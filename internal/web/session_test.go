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
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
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

// TestAgentRowDialog: a blocked row carries its dialog by serve's answer rule: a question note on a list row (which reads
// no screen, so it shows no free-text choice) is a question that takes a digit and no text, the lead's and a lane
// worker's alike; a blocked row with no note (herdr) and no screen read has no type and takes neither (the
// page shows the keypad); a row that is not blocked has no dialog in its JSON.
func TestAgentRowDialog(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg := p.Cfg()
	lead, worker := cfg.AgentName("lead", ""), cfg.AgentName("worker", "L-01")
	if lead == "" || worker == "" {
		t.Fatal("precondition: the config names a lead and L-01's worker")
	}
	k, ok := cfg.Kind("claude")
	if q := k.Caps().Dialog.Question; !ok || !q.Digits || !q.Text {
		t.Fatalf("precondition: Claude's question dialog takes a digit and a text: %+v (kind known %v)", q, ok)
	}
	const question = "question: answer: Which colour?"
	for _, c := range []struct {
		name, note string
		v          func(status, note string) view.Project
		want       RowDialog
	}{
		{"the lead, question note", question, leadAt(lead), RowDialog{Type: "question", Digits: true}},
		{"a worker, question note", question, workerAt(worker), RowDialog{Type: "question", Digits: true}},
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

// withoutRead is d without its keys-face reads (RowDialog.Read, RowDialog.Numbered): the fields a dialog's type and
// free-text choice set.
func withoutRead(d RowDialog) RowDialog {
	d.Read, d.Numbered = nil, nil
	return d
}

// dialogFrames is Claude's herdr screens at a question and at a permission dialog, by type, and the dialog each is
// as a stream's status row of the lead carries it (no bare text: Claude reads its question, whose own answer goes as
// the text action).
func dialogFrames(t *testing.T) (frames map[string]string, want map[string]RowDialog) {
	t.Helper()
	frames = map[string]string{}
	for typ, file := range map[string]string{"question": "claude-herdr-question.txt", "permission": "claude-herdr-permission.txt"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "dialogs", file))
		if err != nil {
			t.Fatal(err)
		}
		frames[typ] = string(b)
	}
	return frames, map[string]RowDialog{"question": {Type: "question", Free: 4, Digits: true},
		"permission": {Type: "permission", Digits: true}}
}

// TestStreamDialogFromThePollsScreen: a stream of the lead's Claude row blocked with no note (herdr) takes the
// dialog's type from the poll's own screen read: the terminal's frames alternate between a question and a permission
// dialog, and each poll's status names the dialog of the screen event that follows it (one frame), the question's with
// the keys face's read of that frame (dialog.read) and the permission's with none but its numbered choices from that
// frame (dialog.numbered: the four choices, the cursor's glyph on the first), with a single terminal read per poll.
func TestStreamDialogFromThePollsScreen(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	lead := p.Cfg().AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	frames, want := dialogFrames(t)
	order := []string{"question", "permission"}
	v := leadAt(lead)("blocked", "")
	v.Serve = view.Serve{Up: true, Project: true}
	rows := rowsOf(p, v)
	var reads, screens atomic.Int64
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		StreamPoll: 20 * time.Millisecond,
		Rows: func(ctx context.Context, root string) (view.Rows, error) {
			reads.Add(1)
			return rows(ctx, root)
		},
		Screen: func(context.Context, string, string, int, bool) (launch.Screen, error) {
			n := screens.Add(1)
			return launch.Screen{Text: frames[order[(n-1)%2]], Format: port.FormatText}, nil
		}}
	ch := streamEvents(t, s, lead)
	for poll := range 4 {
		st := nextEvent(t, ch, 3*time.Second)
		sc := nextEvent(t, ch, 3*time.Second)
		if st.name != "status" || sc.name != "screen" {
			t.Fatalf("poll %d: events %s, %s; want a status, then a screen", poll, st.name, sc.name)
		}
		row, text := statusRow(t, st), screenText(t, sc).Text
		if row.Dialog == nil || frames[row.Dialog.Type] != text || withoutRead(*row.Dialog) != want[row.Dialog.Type] {
			t.Errorf("poll %d: status dialog %+v, want the dialog of the screen sent after it (%q first)", poll,
				row.Dialog, strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
			continue
		}
		// the question's read from the same frame (choose and the lead's own answer among its actions); none at the
		// permission dialog, which has no reader
		switch read := row.Dialog.Read; {
		case row.Dialog.Type == "question" && (read == nil || !slices.Contains(read.Actions, agents.ActionChoose) ||
			!slices.Contains(read.Actions, agents.ActionText) || len(read.Choices) == 0):
			t.Errorf("poll %d: the question's read %+v, want its choices with choose and text offered", poll, read)
		case row.Dialog.Type == "permission" && read != nil:
			t.Errorf("poll %d: the permission dialog's read %+v, want none", poll, read)
		case row.Dialog.Type == "question" && row.Dialog.Numbered != nil:
			t.Errorf("poll %d: the question's numbered read %+v, want none beside its read", poll, row.Dialog.Numbered)
		}
		if n := row.Dialog.Numbered; row.Dialog.Type == "permission" &&
			(n == nil || len(n.Choices) != 4 || n.Choices[0].Label != "Yes" || n.Cursor != 1 || len(n.Actions) != 0) {
			t.Errorf("poll %d: the permission dialog's numbered read %+v, want its four choices, Yes first, the cursor on "+
				"1, no actions", poll, n)
		}
	}
	// Each poll reads the rows before the screen, and the start's rows read has no screen: one terminal read a poll is
	// at most one read fewer than the rows reads.
	n := screens.Load()
	if r := reads.Load(); n < 4 || n > r-1 {
		t.Errorf("%d screen reads over %d rows reads (the start's included), want one per poll", n, r)
	}
}

// TestStreamQuestionFromThePollsScreen: a stream of the lead's Claude row blocked with no note (herdr), whose question
// serve holds (the probe's two questions), carries it from each poll's own screen read: the terminal's frames
// alternate between the first question open and the multi-select tab after the colour was chosen, and each poll's
// status has the question (its id and its questions: header, text, options, multi; no start, no own) on both; the
// list row of the same read has none.
func TestStreamQuestionFromThePollsScreen(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	lead := p.Cfg().AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	captures := filepath.Join("..", "..", "tests", "conformance", "testdata", "question")
	frames := []string{}
	for _, file := range []string{"claude-keys-0-open.txt", "claude-keys-1-2.txt"} {
		b, err := os.ReadFile(filepath.Join(captures, file))
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, string(b))
	}
	held := &wire.Question{ID: "toolu_01", Questions: []wire.QuestionItem{
		{Header: "Colour", Question: "Which colour do you prefer?",
			Options: []wire.QuestionOption{{Label: "Red", Description: "Red"}, {Label: "Green", Description: "Green"}, {Label: "Blue", Description: "Blue"}}},
		{Header: "Fruits", Question: "Which fruits do you like?", Multi: true,
			Options: []wire.QuestionOption{{Label: "Apple", Description: "Apple"}, {Label: "Banana", Description: "Banana"}, {Label: "Cherry", Description: "Cherry"}}},
	}}
	want := &RowQuestion{ID: "toolu_01", Questions: []RowQuestionItem{
		{Header: "Colour", Question: held.Questions[0].Question, Options: held.Questions[0].Options},
		{Header: "Fruits", Question: held.Questions[1].Question, Options: held.Questions[1].Options, Multi: true},
	}}
	v := leadAt(lead)("blocked", "")
	v.Agents[0].Question = held
	v.Serve = view.Serve{Up: true, Project: true}
	rows := rowsOf(p, v)
	read, err := rows(context.Background(), p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if list := agentRows(read, time.Now().Unix()); len(list) != 1 || list[0].Question != nil {
		t.Fatalf("list rows %+v, want the lead's with no question (no screen read)", list)
	}
	var screens atomic.Int64
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		StreamPoll: 20 * time.Millisecond, Rows: rows,
		Screen: func(context.Context, string, string, int, bool) (launch.Screen, error) {
			n := screens.Add(1)
			return launch.Screen{Text: frames[(n-1)%2], Format: port.FormatText}, nil
		}}
	ch := streamEvents(t, s, lead)
	seen := map[bool]bool{}
	for poll := range 4 {
		st := nextEvent(t, ch, 3*time.Second)
		sc := nextEvent(t, ch, 3*time.Second)
		if st.name != "status" || sc.name != "screen" {
			t.Fatalf("poll %d: events %s, %s; want a status, then a screen", poll, st.name, sc.name)
		}
		row, first := statusRow(t, st), screenText(t, sc).Text == frames[0]
		seen[first] = true
		if !reflect.DeepEqual(row.Question, want) {
			t.Errorf("poll %d (first frame %v): status question %+v, want %+v", poll, first, row.Question, want)
		}
		var raw struct {
			Question struct {
				Questions []map[string]any `json:"questions"`
			} `json:"question"`
		}
		var keys struct {
			Question map[string]any `json:"question"`
		}
		if json.Unmarshal(st.data, &raw) != nil || json.Unmarshal(st.data, &keys) != nil {
			t.Fatalf("poll %d: status data %s", poll, st.data)
		}
		if got := jsonKeys(keys.Question); !slices.Equal(got, []string{"id", "questions"}) {
			t.Errorf("poll %d: the question's keys %v, want id and questions (no start)", poll, got)
		}
		for i, item := range raw.Question.Questions {
			if got := jsonKeys(item); !slices.Equal(got, []string{"header", "multi", "options", "question"}) {
				t.Errorf("poll %d: question %d's keys %v, want header, multi, options, question (no own)", poll, i+1, got)
			}
		}
	}
	if !seen[true] || !seen[false] {
		t.Errorf("frames seen %v, want both", seen)
	}
}

// TestQuestionOfPerCapture: the row of the lead's blocked Claude pane carries the question serve holds while the
// screen (Claude's probe captures) shows one of its questions or its last step: the first question untouched, a tick,
// an own text typed, a question answered in the terminal (its tab's `☒`, the next question shown) and the Review step
// alike. The Review step carries it only when its lines name the record's question texts (Claude's) or serve proved one
// of its question steps on the screen in this blocked spell (OpenCode's Submit page lists no texts). Another dialog on
// the screen (a permission), a stale record (the screen shows another question), Claude's Review of another record's
// texts, OpenCode's Submit page with no proof, no record, a pane not blocked and a failed screen read carry none.
func TestQuestionOfPerCapture(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	frame := func(dir, file string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	capture := func(file string) string {
		return frame(filepath.Join("tests", "conformance", "testdata", "question"), file)
	}
	colour := wire.QuestionItem{Header: "Colour", Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}
	fruits := wire.QuestionItem{Header: "Fruits", Question: "Which fruits do you like?", Multi: true,
		Options: []wire.QuestionOption{{Label: "Apple"}, {Label: "Banana"}, {Label: "Cherry"}}}
	both := &wire.Question{ID: "toolu_keys", Questions: []wire.QuestionItem{colour, fruits}}
	one := &wire.Question{ID: "toolu_one", Questions: []wire.QuestionItem{colour}}
	multi := &wire.Question{ID: "toolu_multi", Questions: []wire.QuestionItem{fruits}}
	tea := wire.QuestionItem{Header: "Tea", Question: "Which tea do you drink?",
		Options: []wire.QuestionOption{{Label: "Green"}, {Label: "Black"}}}
	herbs := wire.QuestionItem{Header: "Herbs", Question: "Which herbs do you grow?", Multi: true,
		Options: []wire.QuestionOption{{Label: "Mint"}, {Label: "Sage"}}}
	other := &wire.Question{ID: "toolu_other", Questions: []wire.QuestionItem{tea, herbs}}
	failed := errors.New("no screen")
	for _, c := range []struct {
		name, status, screen string
		held                 *wire.Question
		kind                 string // the pane's kind ("": claude)
		proven               bool   // serve's QuestionShown
		err                  error  // the screen read's
		want                 bool
	}{
		{"at its start", "blocked", capture("claude-keys-0-open.txt"), both, "", false, nil, true},
		{"a tick", "blocked", capture("claude-multione-1-1.txt"), multi, "", false, nil, true},
		{"an own text typed", "blocked", capture("claude-digitone-1-text.txt"), one, "", false, nil, true},
		{"a question answered (☒), the next shown", "blocked", capture("claude-keys-1-2.txt"), both, "", false, nil, true},
		{"its last step", "blocked", capture("claude-keys-6-enter.txt"), both, "", false, nil, true},
		{"another record's last step", "blocked", capture("claude-keys-6-enter.txt"), other, "", false, nil, false},
		{"OpenCode's last step, proven", "blocked", capture("opencode-keys-7-tab.txt"), both, "opencode", true, nil, true},
		{"OpenCode's last step, not proven", "blocked", capture("opencode-keys-7-tab.txt"), both, "opencode", false, nil,
			false},
		{"another dialog", "blocked", frame(filepath.Join("web", "src", "lib", "testdata", "dialogs"),
			"claude-herdr-permission.txt"), both, "", false, nil, false},
		{"a stale record", "blocked", capture("claude-keys-0-open.txt"), multi, "", false, nil, false},
		{"no record", "blocked", capture("claude-keys-0-open.txt"), nil, "", false, nil, false},
		{"not blocked", "working", capture("claude-keys-0-open.txt"), both, "", false, nil, false},
		{"a failed screen read", "blocked", capture("claude-keys-0-open.txt"), both, "", false, failed, false},
	} {
		v := leadAt(lead)(c.status, "")
		v.Agents[0].Question, v.Agents[0].QuestionShown = c.held, c.proven
		if c.kind != "" {
			v.Agents[0].Agent = c.kind
		}
		screen := func() (string, error) { return c.screen, c.err }
		got := questionOf(view.Rows{Project: v, Config: cfg}, lead, screen)
		switch {
		case !c.want && got != nil:
			t.Errorf("%s: question %+v, want none", c.name, got)
		case c.want && got == nil:
			t.Errorf("%s: no question, want %s", c.name, c.held.ID)
		case c.want && (got.ID != c.held.ID || len(got.Questions) != len(c.held.Questions)):
			t.Errorf("%s: question %s with %d questions, want %s with %d", c.name, got.ID, len(got.Questions),
				c.held.ID, len(c.held.Questions))
		}
	}
}

// TestDialogReadConstructedCases (RV-350): the row's read of Claude's last step with no record has the tab row's steps
// and the last one shown (no record places it at step 1 with no tabs), the same last step with the record; OpenCode's
// question with custom answers off (its last option drawn where the free row would be) read with its record (no own
// answer) lists that option as a choice and offers no text, a two-question call's multi-select alike (Cherry a ticked
// choice), and the row carries the question with its two questions; read with no record it keeps the reader's free row
// and offers no choose to its digit.
func TestDialogReadConstructedCases(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	capture := func(file string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question", file))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ownOffOf := func(file string) string {
		var lines []string
		for _, l := range strings.Split(capture(file), "\n") {
			if !strings.HasSuffix(strings.TrimSpace(l), " Type your own answer") {
				lines = append(lines, l)
			}
		}
		return strings.Join(lines, "\n")
	}
	ownOff := ownOffOf("opencode-textone-0-open.txt")
	colour := wire.QuestionItem{Header: "Colour", Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}
	fruits := wire.QuestionItem{Header: "Fruits", Question: "Which fruits do you like?", Multi: true,
		Options: []wire.QuestionOption{{Label: "Apple"}, {Label: "Banana"}, {Label: "Cherry"}}}
	both := &wire.Question{ID: "toolu_keys", Questions: []wire.QuestionItem{colour, fruits}}
	colourOff, fruitsOff := colour, fruits
	colourOff.NoOwn, fruitsOff.NoOwn = true, true
	one := &wire.Question{ID: "que_one", Questions: []wire.QuestionItem{colourOff}}
	bothOff := &wire.Question{ID: "que_both", Questions: []wire.QuestionItem{colourOff, fruitsOff}}
	readAt := func(kind, screen string, held *wire.Question) *agents.DialogRead {
		t.Helper()
		v := leadAt(lead)("blocked", "")
		v.Agents[0].Agent, v.Agents[0].Question = kind, held
		d := dialogOf(view.Rows{Project: v, Config: cfg}, lead, wire.RoleLead, "blocked", "",
			func() (string, error) { return screen, nil })
		if d == nil || d.Read == nil {
			t.Fatalf("%s: dialog %+v, want a question's read", kind, d)
		}
		return d.Read
	}
	for _, held := range []*wire.Question{nil, both} {
		r := readAt("claude", capture("claude-keys-6-enter.txt"), held)
		if len(r.Steps) != 3 || r.Step != 3 || !slices.Contains(r.Actions, agents.ActionSubmit) {
			t.Errorf("Claude's last step, record %v: steps %+v, step %d, actions %v; want three steps, the third "+
				"shown, submit offered", held != nil, r.Steps, r.Step, r.Actions)
		}
	}
	held := readAt("opencode", ownOff, one)
	if len(held.Choices) != 3 || held.Choices[2].Free || held.Choices[2].Label != "Blue" ||
		slices.Contains(held.Actions, agents.ActionText) {
		t.Errorf("OpenCode custom answers off, held: %+v; want Blue as the third choice, no free row, no text", held)
	}
	bare := readAt("opencode", ownOff, nil)
	if len(bare.Choices) != 3 || !bare.Choices[2].Free {
		t.Errorf("OpenCode custom answers off, no record: %+v; want the reader's free row kept", bare)
	}
	multi := readAt("opencode", ownOffOf("opencode-act-3-choose3-3.txt"), bothOff)
	if len(multi.Choices) != 3 || multi.Choices[2].Free || !multi.Choices[2].Ticked || multi.Step != 2 ||
		slices.Contains(multi.Actions, agents.ActionText) {
		t.Errorf("OpenCode custom answers off, two questions, the multi-select: %+v; want Cherry a ticked third "+
			"choice at step 2, no free row, no text", multi)
	}
	v := leadAt(lead)("blocked", "")
	v.Agents[0].Agent, v.Agents[0].Question, v.Agents[0].QuestionShown = "opencode", bothOff, true
	row := questionOf(view.Rows{Project: v, Config: cfg}, lead,
		func() (string, error) { return ownOffOf("opencode-act-0-open.txt"), nil })
	if row == nil || row.ID != bothOff.ID || len(row.Questions) != 2 {
		t.Errorf("OpenCode custom answers off, the row: %+v; want its question with the two questions", row)
	}
}

// TestDialogReadTakesTheRecord: a stream row's keys-face read of agy's fruits (its frames mark no question answered)
// takes serve's answer record from the status entry: the colour reads false with the record and absent without it;
// the read's closing names the own text and submit (the last question of a dialog with no last step).
func TestDialogReadTakesTheRecord(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question",
		"agy-act-1-next-right.txt"))
	if err != nil {
		t.Fatal(err)
	}
	held := &wire.Question{ID: "call_9", Questions: []wire.QuestionItem{
		{Question: "Which colour do you prefer?", Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"},
			{Label: "Blue"}}},
		{Question: "Which fruits do you like?", Multi: true, Options: []wire.QuestionOption{{Label: "Apple"},
			{Label: "Banana"}, {Label: "Cherry"}}}}}
	readWith := func(record []*bool) *agents.DialogRead {
		t.Helper()
		v := leadAt(lead)("blocked", "")
		v.Agents[0].Agent, v.Agents[0].Question, v.Agents[0].QuestionAnswered = "agy", held, record
		d := dialogOf(view.Rows{Project: v, Config: cfg}, lead, wire.RoleLead, "blocked", "",
			func() (string, error) { return string(b), nil })
		if d == nil || d.Read == nil || len(d.Read.Steps) != 2 || d.Read.Step != 2 {
			t.Fatalf("dialog %+v; want agy's read at its second of two steps", d)
		}
		return d.Read
	}
	if bare := readWith(nil); bare.Steps[0].Answered != nil {
		t.Fatalf("precondition: with no record the colour reads %v; want absent", *bare.Steps[0].Answered)
	}
	no := false
	r := readWith([]*bool{&no, nil})
	if r.Steps[0].Answered == nil || *r.Steps[0].Answered {
		t.Errorf("with the record the colour reads %v; want false", r.Steps[0].Answered)
	}
	if !slices.Equal(r.Closing, []string{agents.ActionText, agents.ActionSubmit}) {
		t.Errorf("closing %v; want text and submit", r.Closing)
	}
}

// TestAgentRowAsked: how an agent's posted question ended, as serve's status entry carries it, is on its list row (no
// screen read needed); an entry with none gives a row with none.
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

// TestStreamAtOnceAfterAnAnswer: an answer serve took through obor web makes the answered agent's stream poll at once
// and send its status and its screen, unchanged as they are, long before the next poll; a refused answer, and an
// answer to another agent, send nothing.
func TestStreamAtOnceAfterAnAnswer(t *testing.T) {
	t.Parallel()
	s, a, _, screens := sessionRig(t)
	s.StreamPoll = time.Hour // only the first poll and the answers' reads: no poll brings a screen in this test
	rows := s.Rows
	s.Rows = func(ctx context.Context, root string) (view.Rows, error) { // the lead's age grows with the clock, as serve's
		r, err := rows(ctx, root)
		if r.Project.Lead != nil {
			l := *r.Project.Lead
			l.Age = time.Now().Unix() - 1700000000
			r.Project.Lead = &l
		}
		return r, err
	}
	spy := &callSpy{reply: "ANSWERED " + a.lead + " (down)"}
	s.Call = spy.call
	answer := func(agent, call string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"project":"pj","agent":%q,"keys":["down"],"call_id":%q}`, agent, call)
		if w := post(s.Handler(), "/api/v1/agent/answer", body, DefaultListen); w.Code != want {
			t.Fatalf("answer %s: %d %s, want %d", call, w.Code, w.Body.String(), want)
		}
	}
	ch := streamEvents(t, s, a.lead)
	firstStatus := statusRow(t, waitEvent(t, ch, "status", 3*time.Second))
	first := screenText(t, waitEvent(t, ch, "screen", 3*time.Second))
	quiet(t, ch, 100*time.Millisecond)
	before := screens.Load()

	answer(a.reviewer, "c-other", http.StatusOK)
	quiet(t, ch, 100*time.Millisecond)
	spy.mu.Lock()
	spy.err = &wire.Refusal{Code: wire.AnswerNotBlocked, Text: "answer: at no dialog"}
	spy.mu.Unlock()
	answer(a.lead, "c-refused", http.StatusConflict)
	quiet(t, ch, 100*time.Millisecond)
	if n := screens.Load(); n != before {
		t.Fatalf("precondition: %d screen reads after an answer to another agent and a refused one, want none", n-before)
	}

	spy.mu.Lock()
	spy.err = nil
	spy.mu.Unlock()
	at := time.Now()
	answer(a.lead, "c-1", http.StatusOK)
	st := nextEvent(t, ch, 2*time.Second)
	if st.name != "status" {
		t.Fatalf("first event after the answer %s, want the status", st.name)
	}
	got := screenText(t, waitEvent(t, ch, "screen", 2*time.Second))
	took := time.Since(at)
	t.Logf("answer reply → screen event: %v", took)
	if row := statusRow(t, st); !reflect.DeepEqual(row, firstStatus) {
		t.Errorf("status after the answer %+v, want the lead's status as it was (%+v): sent even unchanged", row, firstStatus)
	}
	if got.Text != first.Text || got.Agent != a.lead {
		t.Errorf("screen after the answer %+v, want the lead's screen as it was (%q): sent even unchanged", got, first.Text)
	}
	if n := screens.Load(); n != before+1 {
		t.Errorf("%d screen reads for the answer, want one", n-before)
	}
	quiet(t, ch, 100*time.Millisecond)
}

// TestStreamFreeChoiceUnderANote: a stream of the lead's Claude row blocked under a note that names the question (hc,
// Rex) still reads the poll's screen for the free-text choice: Claude's question with typed text in its free choice 3
// is free 3 and typed, and takes no bare text (Claude reads its question: its own answer goes as the text action); its
// review tab shows none and takes digits only.
func TestStreamFreeChoiceUnderANote(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	lead := p.Cfg().AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	for file, want := range map[string]RowDialog{
		"claude-question-typing.txt": {Type: "question", Free: 3, Typed: true, Digits: true},
		"claude-question-last.txt":   {Type: "question", Digits: true},
	} {
		b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "questions", file))
		if err != nil {
			t.Fatal(err)
		}
		v := leadAt(lead)("blocked", "question: answer: Apart from (3)…")
		v.Serve = view.Serve{Up: true, Project: true}
		s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
			StreamPoll: 20 * time.Millisecond, Rows: rowsOf(p, v),
			Screen: func(context.Context, string, string, int, bool) (launch.Screen, error) {
				return launch.Screen{Text: string(b), Format: port.FormatText}, nil
			}}
		st := nextEvent(t, streamEvents(t, s, lead), 3*time.Second)
		if st.name != "status" {
			t.Fatalf("%s: first event %s, want status", file, st.name)
		}
		if row := statusRow(t, st); row.Dialog == nil || withoutRead(*row.Dialog) != want {
			t.Errorf("%s: status dialog %+v, want %+v", file, row.Dialog, want)
		}
	}
}

// TestListRowsReadNoTerminal: the agents route (one project's and the machine's), the attention route and the feed's
// agents event read no terminal: the lead's Claude row blocked with no note (herdr), at a screen Claude's rule reads as
// a question, lists a dialog with no type (the keypad).
func TestListRowsReadNoTerminal(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg := p.Cfg()
	lead := cfg.AgentName("lead", "")
	if lead == "" {
		t.Fatal("precondition: the config names a lead")
	}
	frames, _ := dialogFrames(t)
	if k, ok := cfg.Kind("claude"); !ok || agents.DialogOnScreen(k, frames["question"]).Type != "question" {
		t.Fatalf("precondition: Claude's rule reads the screen as a question (kind known %v)", ok)
	}
	v := leadAt(lead)("blocked", "")
	v.Serve = view.Serve{Up: true, Project: true}
	var screens atomic.Int64
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: p.Root}} },
		FeedPoll: 20 * time.Millisecond, Rows: rowsOf(p, v),
		Screen: func(context.Context, string, string, int, bool) (launch.Screen, error) {
			screens.Add(1)
			return launch.Screen{Text: frames["question"], Format: port.FormatText}, nil
		}}
	keypad := func(where string, rows []AgentRow) {
		t.Helper()
		if len(rows) != 1 || rows[0].Status != "blocked" || rows[0].Dialog == nil || *rows[0].Dialog != (RowDialog{}) {
			t.Errorf("%s: rows %+v, want the blocked lead with a dialog of no type", where, rows)
		}
	}
	for _, path := range []string{"/api/v1/agents?project=pj", "/api/v1/agents"} {
		r := get(t, s.Handler(), path)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body.String())
		}
		var rows []AgentRow
		decode(t, r, &rows)
		keypad(path, rows)
	}
	r := get(t, s.Handler(), "/api/v1/attention")
	var items []Attention
	decode(t, r, &items)
	if r.Code != http.StatusOK || len(items) != 1 || items[0].Agent != lead {
		t.Errorf("/api/v1/attention: %d %+v, want the waiting lead", r.Code, items)
	}
	ch := feedStream(t, s)
	keypad("the feed's agents event", feedRows(t, waitEvent(t, ch, "agents", 3*time.Second)))
	waitEvent(t, ch, "attention", 3*time.Second)
	if n := screens.Load(); n != 0 {
		t.Errorf("%d screen reads by the list routes and the feed, want none", n)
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
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	status := statusRow(t, waitEvent(t, streamEvents(t, s, "pj-l1"), "status", 3*time.Second))
	same("the stream's status", []AgentRow{status}, slices.DeleteFunc(slices.Clone(full), func(r AgentRow) bool {
		return r.Name != "pj-l1"
	}))
}

// TestScreenAPI: /api/v1/agent/screen answers the stream's read (the styled form) at the request's lines, 60 without
// one; lines over the viewport are answered by the text read (format text, no styled form). The read gets the project,
// the agent, the lines and which form to read.
func TestScreenAPI(t *testing.T) {
	t.Parallel()
	p, _, s := fixture(t)
	var gotRoot, gotAgent string
	var gotLines int
	var gotStyled bool
	s.Screen = func(_ context.Context, root, agent string, lines int, styled bool) (launch.Screen, error) {
		gotRoot, gotAgent, gotLines, gotStyled = root, agent, lines, styled
		if styled {
			return launch.Screen{Text: "line one\nline two", Styled: "\x1b[1mline one\x1b[0m\nline two", Format: port.FormatANSI}, nil
		}
		return launch.Screen{Text: "ten\nlines\nof\ntext", Format: port.FormatText}, nil
	}
	h := s.Handler()
	var got ScreenText
	r := get(t, h, "/api/v1/agent/screen?project=pj&agent=pj-l1&lines=7")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agent/screen: %d %s", r.Code, r.Body.String())
	}
	decode(t, r, &got)
	if got.Agent != "pj-l1" || got.Text != "line one\nline two" || got.Styled != "\x1b[1mline one\x1b[0m\nline two" ||
		got.Format != port.FormatANSI {
		t.Errorf("screen %+v, want pj-l1's styled two lines", got)
	}
	if gotRoot != p.Root || gotAgent != "pj-l1" || gotLines != 7 || !gotStyled {
		t.Errorf("the read got (%q, %q, %d, styled %v), want (%q, pj-l1, 7, styled true)", gotRoot, gotAgent, gotLines,
			gotStyled, p.Root)
	}
	var keys map[string]any
	decode(t, r, &keys)
	if want := []string{"agent", "format", "styled", "text"}; !slices.Equal(jsonKeys(keys), want) {
		t.Errorf("screen keys %v, want %v", jsonKeys(keys), want)
	}
	if r := get(t, h, "/api/v1/agent/screen?project=pj&agent=pj-l1"); r.Code != http.StatusOK || gotLines != screenLines || !gotStyled {
		t.Errorf("screen without lines: %d, read %d lines (styled %v); want 200 and the styled %d", r.Code, gotLines, gotStyled, screenLines)
	}
	r = get(t, h, "/api/v1/agent/screen?project=pj&agent=pj-l1&lines=200")
	if r.Code != http.StatusOK {
		t.Fatalf("/api/v1/agent/screen?lines=200: %d %s", r.Code, r.Body.String())
	}
	decode(t, r, &got)
	if got.Text != "ten\nlines\nof\ntext" || got.Styled != "" || got.Format != port.FormatText {
		t.Errorf("screen over the viewport %+v, want the text read alone (format %q)", got, port.FormatText)
	}
	if gotLines != 200 || gotStyled {
		t.Errorf("the read over the viewport got (%d lines, styled %v), want (200, styled false)", gotLines, gotStyled)
	}
}

// TestScreenRefusalCodes: each v1 read refusal is {error, code} with its code from the closed set: the screen read's
// typed refusals map to no_agent, not_identified and unreadable, a missing or unknown project is no_project, and a
// missing agent (no_agent) or bad lines (bad_request) is refused before any read.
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
			fmt.Errorf("%w pj-nobody (no lane, role or recorded session)", launch.ErrUnknownAgent), http.StatusNotFound, wire.PromptNoAgent},
		{"the pane is not identified", "/api/v1/agent/screen?project=pj&agent=pj-l1",
			fmt.Errorf("%w labelled pj-l1", launch.ErrNoPane), http.StatusNotFound, wire.PromptNotIdentified},
		{"the terminal is unreachable", "/api/v1/agent/screen?project=pj&agent=pj-l1",
			fmt.Errorf("%w: herdr went away", launch.ErrTerminalUnreachable), http.StatusServiceUnavailable, codeUnreadable},
		{"the project is unknown", "/api/v1/agent/screen?project=nope&agent=pj-l1", nil,
			http.StatusNotFound, codeNoProject},
		{"the project is missing", "/api/v1/agent/screen?agent=pj-l1", nil, http.StatusBadRequest, codeNoProject},
		{"the agent is missing", "/api/v1/agent/screen?project=pj", nil, http.StatusBadRequest, wire.PromptNoAgent},
		{"lines is no number", "/api/v1/agent/screen?project=pj&agent=pj-l1&lines=x", nil, http.StatusBadRequest, codeBadRequest},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) { return launch.Screen{}, c.err }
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

// TestStreamScreenNoPaneIsUnavailable: a screen read of a closed pane sends one unavailable (not_identified, read
// screen, the screen refusal's code) with its prose, the stream keeps polling without a second one, and the same text
// read again is sent as a screen event: a failed read never leaves the last screen current.
func TestStreamScreenNoPaneIsUnavailable(t *testing.T) {
	_, _, s := fixture(t)
	var mu sync.Mutex
	fail := false
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return launch.Screen{}, fmt.Errorf("%w labelled pj-l1", launch.ErrNoPane)
		}
		return launch.Screen{Text: "the same screen", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	waitEvent(t, events, "status", 3*time.Second)
	first := waitEvent(t, events, "screen", 3*time.Second)
	if got := screenText(t, first); got.Text != "the same screen" {
		t.Fatalf("first screen %+v, want the pane's text", got)
	}
	mu.Lock()
	fail = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != wire.PromptNotIdentified ||
		read != readScreen || msg == "" {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and the pane's prose", code, read, msg, wire.PromptNotIdentified, readScreen)
	}
	noEvent(t, events, "unavailable", 5*s.StreamPoll)
	mu.Lock()
	fail = false
	mu.Unlock()
	if got := screenText(t, waitEvent(t, events, "screen", 3*time.Second)); got.Text != "the same screen" {
		t.Errorf("recovered screen %+v, want the same text sent again", got)
	}
}

// TestStreamScreenTerminalUnreachableIsUnavailable: a terminal that cannot read the pane sends one unavailable with
// the screen read's code (unreadable) and read (screen), not a stale screen, and not one per poll.
func TestStreamScreenTerminalUnreachableIsUnavailable(t *testing.T) {
	_, _, s := fixture(t)
	var mu sync.Mutex
	fail := false
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return launch.Screen{}, fmt.Errorf("%w: herdr went away", launch.ErrTerminalUnreachable)
		}
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	waitEvent(t, events, "status", 3*time.Second)
	waitEvent(t, events, "screen", 3*time.Second)
	mu.Lock()
	fail = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != codeUnreadable ||
		read != readScreen || msg == "" {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and the terminal's prose", code, read, msg, codeUnreadable, readScreen)
	}
	noEvent(t, events, "unavailable", 5*s.StreamPoll)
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
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != "pj-l1" {
		t.Fatalf("first status %+v, want the lane's worker", first)
	}
	waitEvent(t, events, "screen", 3*time.Second)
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
// Log, never one per poll, while the screen read keeps sending its events; the first successful read after the spell
// sends the status again.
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
	screens := 0
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		mu.Lock()
		defer mu.Unlock()
		screens++
		return launch.Screen{Text: fmt.Sprintf("the pane, frame %d", screens), Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != "pj-l1" {
		t.Fatalf("first status %+v, want the lane's worker", first)
	}
	waitEvent(t, events, "screen", 3*time.Second)
	mu.Lock()
	failing = true
	mu.Unlock()
	if code, read, msg := unavailableEvent(t, waitEvent(t, events, "unavailable", 3*time.Second)); code != codeUnreadable ||
		read != readStatus || !strings.Contains(msg, "cannot read the project") {
		t.Errorf("unavailable %q %q %q, want code %q, read %q and the read's error", code, read, msg, codeUnreadable, readStatus)
	}
	// The screen read is no part of the spell: its events keep arriving (the text changes each read).
	waitEvent(t, events, "screen", 3*time.Second)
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
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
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
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, "pj-l1")
	statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	waitEvent(t, events, "screen", 3*time.Second)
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
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, lead)
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != lead || first.Role != wire.RoleLead {
		t.Fatalf("first status %+v, want the lead's row", first)
	}
	waitEvent(t, events, "screen", 3*time.Second)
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
	s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
		return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
	}
	s.StreamPoll = 20 * time.Millisecond
	events := streamEvents(t, s, worker)
	first := statusRow(t, waitEvent(t, events, "status", 3*time.Second))
	if first.Name != worker || first.Role != wire.RoleWorker {
		t.Fatalf("first status %+v, want L-01's worker", first)
	}
	waitEvent(t, events, "screen", 3*time.Second)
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
			s.Screen = func(context.Context, string, string, int, bool) (launch.Screen, error) {
				return launch.Screen{Text: "the pane", Format: port.FormatText}, nil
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
		"/api/v1/agent/screen?project=pj&agent=pj-l1", "/api/v1/agent/stream?project=pj&agent=pj-l1",
		"/api/v1/feed/stream"}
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

// streamEvents starts s's stream of agent and returns its events; the test's cleanup ends it.
func streamEvents(t *testing.T, s *Server, agent string) <-chan sseEvent {
	t.Helper()
	return streamQuery(t, s, agent, "")
}

// streamQuery is streamEvents with query added to the stream's URL ("&want=screen").
func streamQuery(t *testing.T, s *Server, agent, query string) <-chan sseEvent {
	t.Helper()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.URL+"/api/v1/agent/stream?project=pj&agent="+agent+query, nil)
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

// screenText decodes a screen event's text.
func screenText(t *testing.T, e sseEvent) ScreenText {
	t.Helper()
	var s ScreenText
	if err := json.Unmarshal(e.data, &s); err != nil {
		t.Fatalf("screen data %q: %v", e.data, err)
	}
	return s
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

// quiet fails when the stream sends any event within d.
func quiet(t *testing.T, ch <-chan sseEvent, d time.Duration) {
	t.Helper()
	select {
	case e := <-ch:
		t.Fatalf("event %s %s, want none", e.name, e.data)
	case <-time.After(d):
	}
}

// rigAgents is the four agents the stream flow tests read: the lead (Claude), the reviewer (Claude), the integrator
// (agy, a kind with no chrome call) and the worker (Claude in lane L-01).
type rigAgents struct{ lead, reviewer, integrator, worker string }

// sessionRig is the stream flow tests' server: a project whose read lists the four agents, its rows read counted
// (reads) and its screen read counted (screens, the plain text read).
func sessionRig(t *testing.T) (s *Server, a rigAgents, reads, screens *atomic.Int64) {
	t.Helper()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	cfg := p.Cfg()
	a = rigAgents{cfg.AgentName("lead", ""), cfg.AgentName("reviewer", ""), cfg.AgentName("integrator", ""),
		cfg.AgentName("worker", "L-01")}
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
	return s, a, reads, screens
}

// TestStreamRefusesMessagesAsUnknownWant: a stream asked for a read it has not got, messages among them, is refused
// 400 bad_request, its prose naming the want and the reads the stream sends.
func TestStreamRefusesMessagesAsUnknownWant(t *testing.T) {
	t.Parallel()
	s, a, _, _ := sessionRig(t)
	for _, want := range []string{"messages", "messages,status"} {
		status, code, msg := refusal(t, get(t, s.Handler(), "/api/v1/agent/stream?project=pj&agent="+a.lead+"&want="+want))
		if status != http.StatusBadRequest || code != codeBadRequest || !strings.Contains(msg, `"messages"`) ||
			!strings.Contains(msg, "(status, screen)") {
			t.Errorf("want=%s: %d %s %q, want 400 bad_request naming the want and the stream's reads", want, status, code, msg)
		}
	}
}

// TestStreamFollowsTheStyledScreen: the stream sends the first status and screen with its text, styled form and format,
// sends a screen when only the styled form changed (a selection's colour), never the same read again, and stops
// polling when the client goes.
func TestStreamFollowsTheStyledScreen(t *testing.T) {
	s, a, _, _ := sessionRig(t)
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
	s, a, _, _ := sessionRig(t)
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
	s, a, _, _ := sessionRig(t)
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

// TestStreamChromeOnlyOnAChangedText: the stream finds the screen's input area again only when the text changed: polls
// over the same text call the chrome rule once, while the screen event still carries the rule's area, and a new text
// calls it again.
func TestStreamChromeOnlyOnAChangedText(t *testing.T) {
	t.Parallel()
	s, a, _, screens := sessionRig(t)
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
