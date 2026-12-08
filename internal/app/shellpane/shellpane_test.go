package shellpane_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/shellpane"
	"obor/internal/config"
)

var ctx = context.Background()

// term is a shell pane as a start sees it: shell is what a read shows before the command line is typed, agent what it
// shows after (the program the line ran, as it reports itself), each read of it once at most every poll. typeErr
// fails the typing (began: the line may have reached the pane).
type term struct {
	mu      sync.Mutex
	shell   shellpane.Look
	agent   shellpane.Look
	typed   []string
	marks   []string
	typeErr error
	began   bool
}

func (t *term) Name() string { return "tm" }

func (t *term) Look(context.Context, string) (shellpane.Look, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.typed) == 0 {
		return t.shell, nil
	}
	return t.agent, nil
}

func (t *term) Mark(_ context.Context, pane, label, kind string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.marks = append(t.marks, pane+" "+label+" "+kind)
	return nil
}

func (t *term) Type(_ context.Context, _ string, line string) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.typeErr != nil {
		return t.began, t.typeErr
	}
	t.typed = append(t.typed, line)
	return true, nil
}

// atShell is a pane whose shell holds the foreground; running a pane whose program reports pane's status.
var atShell = shellpane.Look{Up: true, Pane: port.Pane{ID: "p1"}}

func running(program string, reported bool, p port.Pane) shellpane.Look {
	p.ID = "p1"
	return shellpane.Look{Up: true, Program: program, Reported: reported, Pane: p}
}

// A start types the kind's program and its argv, each word quoted, at the pane's shell after marking the pane with
// the agent and its kind, and is up once the program in the foreground reports a status naming the kind: idle, or
// working, or blocked at a dialog, on its first prompt. A program that reports blocked with no first prompt, or
// blocked naming another kind, waits at a startup dialog (NotReady at once: Claude's trust dialog); one that reports nothing by the bound may wait at a silent one (NotReady at the bound: Codex's trust
// dialog), as may one whose status names another kind; a shell that never gives the foreground up is TimedOut. Each
// failure after the typing is Accepted. A pane whose shell is not up, or that runs a program, is PaneBusy, nothing
// marked or typed.
func TestStart(t *testing.T) {
	idle := port.Pane{Agent: "claude", Status: "idle", Label: "pj-w1"}
	for _, tc := range []struct {
		name   string
		shell  shellpane.Look
		agent  shellpane.Look
		prompt string
		check  func(err error) bool // nil: up
		after  time.Duration        // when the start returns
		typed  bool
	}{
		{name: "up", shell: atShell, agent: running("claude", true, idle), typed: true},
		{name: "working on its first prompt", shell: atShell, prompt: "go", typed: true,
			agent: running("claude", true, port.Pane{Agent: "claude", Status: "working", Label: "pj-w1"})},
		{name: "blocked at a dialog its first prompt opened", shell: atShell, prompt: "go", typed: true,
			agent: running("claude", true, port.Pane{Agent: "claude", Status: "blocked", Note: "question: answer: Which?", Label: "pj-w1"})},
		{name: "another kind blocked on a first-prompt start", shell: atShell, prompt: "go", typed: true,
			agent: running("codex", true, port.Pane{Agent: "codex", Status: "blocked"}),
			check: func(err error) bool { return port.NotReady(err) && port.Accepted(err) }},
		{name: "trust dialog", shell: atShell, typed: true,
			agent: running("claude", true, port.Pane{Agent: "claude", Status: "blocked", Note: "permission: trust this folder"}),
			check: func(err error) bool {
				return port.NotReady(err) && port.Accepted(err) && strings.Contains(err.Error(), "permission: trust this folder")
			}},
		{name: "silent dialog", shell: atShell, agent: running("claude", false, port.Pane{Status: "unknown"}), typed: true,
			check: func(err error) bool { return port.NotReady(err) && port.Accepted(err) }, after: 5 * time.Second},
		{name: "another kind's status", shell: atShell, agent: running("codex", true, port.Pane{Agent: "codex", Status: "idle"}),
			typed: true, check: func(err error) bool { return port.NotReady(err) && port.Accepted(err) }, after: 5 * time.Second},
		{name: "no agent", shell: atShell, agent: atShell, typed: true,
			check: func(err error) bool { return port.TimedOut(err) && port.Accepted(err) }, after: 5 * time.Second},
		{name: "shell not up", shell: shellpane.Look{Pane: port.Pane{ID: "p1"}},
			check: func(err error) bool { return port.PaneBusy(err) && !port.Accepted(err) }},
		{name: "a program runs there", shell: running("vim", false, port.Pane{Status: "unknown"}),
			check: func(err error) bool {
				return port.PaneBusy(err) && !port.Accepted(err) && strings.Contains(err.Error(), "vim runs there")
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tm := &term{shell: tc.shell, agent: tc.agent}
				began := time.Now()
				p, err := shellpane.Start(ctx, tm, port.AgentStart{Pane: "p1", Label: "pj-w1", Kind: "claude", Program: "claude",
					Argv: []string{"--model", "a b's"}, Prompt: tc.prompt, Bound: 5 * time.Second, Poll: time.Second})
				if d := time.Since(began); d != tc.after {
					t.Errorf("Start returned after %s, want %s", d, tc.after)
				}
				switch {
				case tc.check == nil && (err != nil || p.ID != "p1" || p.Agent != "claude" || p.Label != "pj-w1"):
					t.Errorf("Start = %+v, %v; want p1 running claude labelled pj-w1", p, err)
				case tc.check != nil && !tc.check(err):
					t.Errorf("Start = %+v, %v; want the %s failure", p, err, tc.name)
				}
				typed, marks := []string(nil), []string(nil)
				if tc.typed {
					typed, marks = []string{`claude --model 'a b'\''s'`}, []string{"p1 pj-w1 claude"}
				}
				if !slices.Equal(tm.typed, typed) || !slices.Equal(tm.marks, marks) {
					t.Errorf("typed %q, marked %q; want %q, %q", tm.typed, tm.marks, typed, marks)
				}
			})
		})
	}
}

// A start reads no kind: it types the program the caller gives (a plugin kind the terminal's kinds do not hold yet
// starts), and with no program it is refused before anything is marked or typed: the program is the launcher's to
// give, and no default stands in for it.
func TestStartTypesTheStartsProgram(t *testing.T) {
	tm := &term{shell: atShell, agent: running("opencode", true, port.Pane{Agent: "opencode", Status: "idle"})}
	if p, err := shellpane.Start(ctx, tm, port.AgentStart{Pane: "p1", Kind: "opencode", Program: "opencode"}); err != nil || p.Agent != "opencode" {
		t.Errorf("Start = %+v, %v; want opencode up in p1", p, err)
	}
	if !slices.Equal(tm.typed, []string{"opencode"}) {
		t.Errorf("typed %q, want the program alone", tm.typed)
	}
	tm = &term{shell: atShell}
	_, err := shellpane.Start(ctx, tm, port.AgentStart{Pane: "p1", Label: "pj-w1", Kind: "claude"})
	if err == nil || err.Error() != "tm: no program for agent kind claude" {
		t.Errorf("Start with no program = %v; want the no-program refusal", err)
	}
	if len(tm.typed) != 0 || len(tm.marks) != 0 {
		t.Errorf("typed %q, marked %q; want nothing", tm.typed, tm.marks)
	}
}

// A typing that fails is Accepted only when the line may have reached the pane (began): a refusal before any key is
// the terminal's error alone.
func TestStartTypingFails(t *testing.T) {
	for _, began := range []bool{true, false} {
		tm := &term{shell: atShell, typeErr: errors.New("send failed"), began: began}
		_, err := shellpane.Start(ctx, tm, port.AgentStart{Pane: "p1", Kind: "claude", Program: "claude"})
		if err == nil || port.Accepted(err) != began || !strings.Contains(err.Error(), "send failed") {
			t.Errorf("began %v: Start = %v (accepted %v); want the typing's error, accepted %v", began, err, port.Accepted(err), began)
		}
	}
}

func TestCommandLine(t *testing.T) {
	if got := shellpane.CommandLine("claude", []string{"--model", "a b's", ""}); got != `claude --model 'a b'\''s' ''` {
		t.Errorf("CommandLine = %s", got)
	}
}

// Agents is the panes whose status names an agent, in their order; a pane at a shell names none.
func TestAgents(t *testing.T) {
	ps := []port.Pane{{ID: "p1", Agent: "claude"}, {ID: "p2"}, {ID: "p3", Agent: "codex", Label: "w1"}}
	got := shellpane.Agents(ps)
	if len(got) != 2 || got[0].ID != "p1" || got[1].ID != "p3" {
		t.Errorf("Agents = %+v, want p1 and p3", got)
	}
	if got := shellpane.Agents(nil); got == nil || len(got) != 0 {
		t.Errorf("no panes: Agents = %#v, want an empty list", got)
	}
}

// Kinds is the client's function read once per call, those of no config (config.NoConfigKinds) when it has none.
func TestKinds(t *testing.T) {
	k := agents.WithPlugins(nil)
	calls := 0
	if got := shellpane.Kinds(func() agents.Kinds { calls++; return k }); calls != 1 || !reflect.DeepEqual(got, k) {
		t.Errorf("Kinds = %+v after %d calls, want the function's %+v after one", got, calls, k)
	}
	if got := shellpane.Kinds(nil).Names(); !slices.Equal(got, config.NoConfigKinds().Names()) {
		t.Errorf("no function: Kinds %q, want those of no config", got)
	}
}

// Timeout is the client's, else the 10 s every request and a stream's sync get.
func TestTimeout(t *testing.T) {
	if got := shellpane.Timeout(3 * time.Second); got != 3*time.Second {
		t.Errorf("Timeout = %s, want the client's 3s", got)
	}
	if got := shellpane.Timeout(0); got != 10*time.Second {
		t.Errorf("Timeout = %s, want 10s", got)
	}
}

// LastLines is text's last n lines; n ≤ 0 and a text no longer than n are the text.
func TestLastLines(t *testing.T) {
	text := "a\nb\nc"
	for _, c := range []struct {
		n    int
		want string
	}{{2, "b\nc"}, {5, text}, {0, text}, {-1, text}, {1, "c"}} {
		if got := shellpane.LastLines(text, c.n); got != c.want {
			t.Errorf("LastLines(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

// Wheel is one SGR report per 3 rows, at least one and at most 50, up 64 and down 65, at the screen's middle row.
func TestWheel(t *testing.T) {
	up, down := "\x1b[<64;1;20M", "\x1b[<65;1;20M"
	for _, c := range []struct {
		lines, rows int
		want        string
	}{
		{-1, 40, up}, {-3, 40, up}, {-4, 40, up + up}, {6, 40, down + down}, {0, 40, ""},
		{-1000, 40, strings.Repeat(up, 50)}, {1, 1, "\x1b[<65;1;1M"},
	} {
		if got := shellpane.Wheel(c.lines, c.rows); got != c.want {
			t.Errorf("Wheel(%d, %d) = %q, want %q", c.lines, c.rows, got, c.want)
		}
	}
}

// MouseModeOf takes SGR reports (1006) with a tracking mode (1000, 1002, 1003), motion with 1002 or 1003; nothing
// without 1006 or without tracking.
func TestMouseModeOf(t *testing.T) {
	for _, c := range []struct {
		modes []int
		want  port.MouseMode
	}{
		{[]int{1006, 1000}, port.MouseMode{On: true}},
		{[]int{1006, 1002}, port.MouseMode{On: true, Motion: true}},
		{[]int{1006, 1000, 1003}, port.MouseMode{On: true, Motion: true}},
		{[]int{1000, 1002}, port.MouseMode{}},
		{[]int{1006}, port.MouseMode{}},
		{nil, port.MouseMode{}},
	} {
		if got := shellpane.MouseModeOf(func(n int) bool { return slices.Contains(c.modes, n) }); got != c.want {
			t.Errorf("MouseModeOf(%v) = %+v, want %+v", c.modes, got, c.want)
		}
	}
}

// MouseReports is CSI < b ; col ; row M for a press, m for a release of the same button, M with b + 32 for a motion
// (dropped where the program takes no motion), a wheel's reports at its own cell (64 up, 65 down, one per 3 rows,
// sent with or without motion), b + 8 with Alt and + 16 with Ctrl; nothing where it takes no mouse reports.
func TestMouseReports(t *testing.T) {
	click := []port.MouseEvent{{Button: 0, Press: true, Col: 12, Row: 7}, {Button: 0, Col: 12, Row: 7}}
	drag := []port.MouseEvent{{Button: 2, Press: true, Col: 1, Row: 1}, {Button: 2, Motion: true, Col: 3, Row: 2},
		{Button: 2, Col: 3, Row: 2}}
	held := []port.MouseEvent{{Press: true, Col: 5, Row: 9, Alt: true}, {Motion: true, Col: 6, Row: 9, Ctrl: true},
		{Col: 6, Row: 9, Alt: true, Ctrl: true}}
	wheel := []port.MouseEvent{{Press: true, Col: 4, Row: 2}, {Wheel: -6, Col: 40, Row: 11},
		{Wheel: 1, Col: 40, Row: 12, Ctrl: true}}
	for _, c := range []struct {
		evs  []port.MouseEvent
		mode port.MouseMode
		want string
	}{
		{click, port.MouseMode{On: true}, "\x1b[<0;12;7M\x1b[<0;12;7m"},
		{drag, port.MouseMode{On: true, Motion: true}, "\x1b[<2;1;1M\x1b[<34;3;2M\x1b[<2;3;2m"},
		{drag, port.MouseMode{On: true}, "\x1b[<2;1;1M\x1b[<2;3;2m"},
		{held, port.MouseMode{On: true, Motion: true}, "\x1b[<8;5;9M\x1b[<48;6;9M\x1b[<24;6;9m"},
		{wheel, port.MouseMode{On: true}, "\x1b[<0;4;2M\x1b[<64;40;11M\x1b[<64;40;11M\x1b[<81;40;12M"},
		{wheel, port.MouseMode{}, ""},
		{click, port.MouseMode{}, ""},
		{nil, port.MouseMode{On: true}, ""},
	} {
		if got := shellpane.MouseReports(c.evs, c.mode); got != c.want {
			t.Errorf("MouseReports(%+v, %+v) = %q, want %q", c.evs, c.mode, got, c.want)
		}
	}
}

// typer is a port.ModalTyper that holds the modes it is given and collects the bytes pick makes of them.
type typer struct {
	modes port.PaneModes
	typed []string
}

func (t *typer) TypeByModes(_ context.Context, _ string, pick func(port.PaneModes) ([]byte, error)) error {
	b, err := pick(t.modes)
	if err != nil {
		return err
	}
	if len(b) > 0 {
		t.typed = append(t.typed, string(b))
	}
	return nil
}

// The mouse policy: evs go to the program as SGR mouse reports where it takes them (its presses and releases, a motion
// only where it takes motion), nothing where it takes none or evs make none; the answer is the mode.
func TestMouse(t *testing.T) {
	click := []port.MouseEvent{{Press: true, Col: 4, Row: 9}, {Col: 4, Row: 9}}
	drag := []port.MouseEvent{{Press: true, Col: 4, Row: 9}, {Motion: true, Col: 6, Row: 9}, {Col: 6, Row: 9}}
	for _, c := range []struct {
		name string
		evs  []port.MouseEvent
		mode port.MouseMode
		want string
	}{
		{"on with motion", drag, port.MouseMode{On: true, Motion: true},
			"\x1b[<0;4;9M\x1b[<32;6;9M\x1b[<0;6;9m"},
		{"on without motion", drag, port.MouseMode{On: true}, "\x1b[<0;4;9M\x1b[<0;6;9m"},
		{"none taken", click, port.MouseMode{}, ""},
		{"none made", nil, port.MouseMode{On: true, Motion: true}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ty := &typer{modes: port.PaneModes{Mouse: c.mode}}
			if got, err := shellpane.Mouse(ctx, ty, "t1", c.evs); err != nil || got != c.mode {
				t.Errorf("Mouse = %+v, %v; want %+v, no error", got, err, c.mode)
			}
			want := []string{}
			if c.want != "" {
				want = append(want, c.want)
			}
			if !slices.Equal(ty.typed, want) {
				t.Errorf("typed %q, want %q", ty.typed, want)
			}
		})
	}
}

// ScrollData is the scroll policy, once. The wheel where the program takes the mouse (view: the wheel rule alone);
// PageUp up and PageDown down where it is on the alternate screen without the mouse (input: the key rule too); a
// program on the primary screen pages nothing (ErrPrimaryScreen). A refused branch comes before anything is sent.
func TestScrollData(t *testing.T) {
	mouse := port.PaneModes{Mouse: port.MouseMode{On: true, Motion: true}, Rows: 40}
	pages := port.PaneModes{Alternate: true, Rows: 40}
	both := port.PaneModes{Alternate: true, Mouse: port.MouseMode{On: true}, Rows: 40}
	for _, c := range []struct {
		name  string
		lines int
		modes port.PaneModes
		rule  port.ScrollRule
		want  string
		err   error
	}{
		{"the wheel up", -6, mouse, port.ScrollRule{Control: true}, shellpane.Wheel(-6, 40), nil},
		{"the wheel down", 1, mouse, port.ScrollRule{Control: true, Input: true}, shellpane.Wheel(1, 40), nil},
		{"the mouse comes before the screen", -3, both, port.ScrollRule{Control: true}, shellpane.Wheel(-3, 40), nil},
		{"the wheel is view", -6, mouse, port.ScrollRule{}, "", port.InputRefused},
		{"PageUp", -3, pages, port.ScrollRule{Control: true, Input: true}, "\x1b[5~", nil},
		{"PageDown", 3, pages, port.ScrollRule{Control: true, Input: true}, "\x1b[6~", nil},
		{"the pages are input", 3, pages, port.ScrollRule{Control: true}, "", port.InputRefused},
		{"the pages need web.control", 3, pages, port.ScrollRule{Input: true}, "", port.InputRefused},
		{"the primary screen pages nothing", -3, port.PaneModes{Rows: 40},
			port.ScrollRule{Control: true, Input: true}, "", shellpane.ErrPrimaryScreen},
	} {
		t.Run(c.name, func(t *testing.T) {
			data, err := shellpane.ScrollData(c.lines, c.modes, c.rule)
			if c.err != nil {
				if !errors.Is(err, c.err) || data != nil {
					t.Errorf("ScrollData = %q, %v; want no bytes and %v", data, err, c.err)
				}
				return
			}
			if err != nil || string(data) != c.want {
				t.Errorf("ScrollData = %q, %v; want %q", data, err, c.want)
			}
		})
	}
}
