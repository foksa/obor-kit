package rex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/testkit"
)

// A prompt's paste is one block.event of type paste carrying the text whole (several lines stand in an agent's input
// as one prompt, R7), Enter is `rex send-key enter`, and obor's other keys map to Rex's binding names (a digit as it
// is).
func TestTypingRequests(t *testing.T) {
	b, err := json.Marshal(pasteParams("session:s", "block:b", "line one\nline two"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"block_id":"block:b","event":{"type":"paste","payload":{"text":"line one\nline two"}},"session_id":"session:s"}`
	if string(b) != want {
		t.Errorf("paste params %s, want %s", b, want)
	}
	got := keyArgs("session:s", "block:b", []string{port.KeyEnter, port.KeyEsc, port.KeyCtrlC, port.KeyCtrlU, port.KeyNewline, "1"})
	if want := []string{"send-key", "-s", "session:s", "-b", "block:b", "enter", "escape", "ctrl+c", "ctrl+u", "ctrl+j", "1"}; !slices.Equal(got, want) {
		t.Errorf("send-key args %q, want %q", got, want)
	}
}

// The dialog keys reach `rex send-key` as they are, and so does a name Rex does not know: Rex refuses it.
func TestSendKeysDialogKeys(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := `#!/bin/sh
printf '%s\n' "$*" >> ` + shq(log) + `
case "$1" in
api) printf '%s\n' '{"results":[{"status":"resolved","target":{"session_id":"s1","window_id":"w1"}}]}' ;;
send-key) ;;
*) printf 'unexpected call %s\n' "$1" >&2; exit 1 ;;
esac
`
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cl := &Client{Bin: bin, Env: []string{"PATH=/usr/bin:/bin"}}
	ctx := context.Background()
	keys := []string{port.KeyUp, port.KeyDown, port.KeyLeft, port.KeyRight, port.KeyShiftLeft, port.KeyTab, port.KeySpace}
	if err := cl.SendKeys(ctx, "block:b", keys...); err != nil {
		t.Fatal(err)
	}
	if err := cl.SendKeys(ctx, "block:b", "nosuchkey"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`api call target.resolve {"kinds":["block"],"queries":["block:b"]}`,
		`send-key -s s1 -b block:b up down left right shift+left tab space`,
		`api call target.resolve {"kinds":["block"],"queries":["block:b"]}`,
		`send-key -s s1 -b block:b nosuchkey`,
	}
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// modesRex is a Rex client whose stub answers target.resolve, the modes method (setModes: the screen and the DEC
// private modes set, beside an ANSI mode 1006 that is no SGR's), the size method (40 rows), the write method and
// send-key, and logs every call (calls).
func modesRex(t *testing.T) (cl *Client, setModes func(screen string, on ...int), calls func() []string) {
	dir := t.TempDir()
	log, modes := filepath.Join(dir, "calls"), filepath.Join(dir, "modes.json")
	script := `#!/bin/sh
printf '%s\n' "$*" >> ` + shq(log) + `
case "$1 $3" in
"api target.resolve") printf '%s\n' '{"results":[{"status":"resolved","target":{"session_id":"s1","window_id":"w1"}}]}' ;;
"api com.superlogical.terminal.modes") cat ` + shq(modes) + ` ;;
"api com.superlogical.terminal.size") printf '%s\n' '{"columns":80,"rows":40}' ;;
"api com.superlogical.terminal.write") printf '%s\n' '{"bytes_written":1}' ;;
send-key*) ;;
*) printf 'unexpected call %s\n' "$*" >&2; exit 1 ;;
esac
`
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	setModes = func(screen string, on ...int) {
		ms := []map[string]any{{"name": "bracketed_paste", "number": 2004, "set": true},
			{"name": "insert", "number": 1006, "ansi": true, "set": true}} // an ANSI mode of the same number: not SGR
		for _, n := range on {
			ms = append(ms, map[string]any{"name": "m", "number": n, "set": true})
		}
		b, _ := json.Marshal(map[string]any{"screen": screen, "modes": ms})
		if err := os.WriteFile(modes, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	calls = func() []string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return &Client{Bin: bin, Env: []string{"PATH=/usr/bin:/bin"}}, setModes, calls
}

const (
	resolveCall = `api call target.resolve {"kinds":["block"],"queries":["block:b"]}`
	modesCall   = `api call com.superlogical.terminal.modes {"args":{},"block_id":"block:b","session_id":"s1"}`
)

// Scroll goes to the program by the modes method: SGR mouse reports on, the wheel (shellpane.Wheel at the middle of
// the size method's rows) typed by the write method; the alternate screen without them, `rex send-key`
// pageup or pagedown; the primary screen, refused with no call past the modes read. ScrollBottom calls nothing. The
// rule each branch needs (the wheel view, the pages input) is TestScrollRule's.
func TestScroll(t *testing.T) {
	cl, setModes, calls := modesRex(t)
	ctx := context.Background()
	setModes("alternate", 1049, 1002, 1006)
	if _, err := cl.Scroll(ctx, "block:b", -6, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatalf("Scroll up of a program with mouse reports = %v", err)
	}
	if _, err := cl.Scroll(ctx, "block:b", port.ScrollBottom, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatal(err)
	}
	setModes("alternate", 1049, 1002) // mouse reports, but not SGR's
	if _, err := cl.Scroll(ctx, "block:b", -3, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatalf("Scroll up of a full-screen program with no SGR mouse reports = %v", err)
	}
	if _, err := cl.Scroll(ctx, "block:b", 3, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatal(err)
	}
	setModes("primary")
	if _, err := cl.Scroll(ctx, "block:b", -1, port.ScrollRule{Control: true, Input: true}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("Scroll of a shell = %v, want a refusal that says scrolling is not available", err)
	}
	want := []string{resolveCall, modesCall,
		`api call com.superlogical.terminal.size {"args":{},"block_id":"block:b","session_id":"s1"}`,
		`api call com.superlogical.terminal.write {"args":{"data":"\u001b[\u003c64;1;20M\u001b[\u003c64;1;20M"},"block_id":"block:b","session_id":"s1"}`,
		resolveCall, modesCall, `send-key -s s1 -b block:b pageup`,
		resolveCall, modesCall, `send-key -s s1 -b block:b pagedown`,
		resolveCall, modesCall,
	}
	if got := calls(); !slices.Equal(got, want) {
		t.Errorf("calls %q,\nwant %q", got, want)
	}
}

// The branch a scroll would send says which permission it needs: the wheel is view, so web.control alone sends it (a
// view-only role's scroll too); PageUp/PageDown are input, refused under the role rule. With web.control off the wheel
// is refused too. A refusal comes after the modes read (it is a read) and nothing is written or sent as a key;
// ScrollBottom sends nothing.
func TestScrollRule(t *testing.T) {
	cl, setModes, calls := modesRex(t)
	ctx := context.Background()
	setModes("alternate", 1049, 1002, 1006)
	if _, err := cl.Scroll(ctx, "block:b", -6, port.ScrollRule{Control: true}); err != nil {
		t.Fatalf("the wheel with web.control on = %v, want it sent", err)
	}
	writeWheel := `api call com.superlogical.terminal.write {"args":{"data":"\u001b[\u003c64;1;20M\u001b[\u003c64;1;20M"},"block_id":"block:b","session_id":"s1"}`
	if _, err := cl.Scroll(ctx, "block:b", -6, port.ScrollRule{}); !errors.Is(err, port.InputRefused) {
		t.Errorf("the wheel with web.control off = %v, want port.InputRefused", err)
	}
	setModes("alternate", 1049, 1002)
	if _, err := cl.Scroll(ctx, "block:b", 3, port.ScrollRule{Control: true}); !errors.Is(err, port.InputRefused) {
		t.Errorf("PageDown without the role's input = %v, want port.InputRefused", err)
	}
	if _, err := cl.Scroll(ctx, "block:b", 3, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatalf("PageDown with the role's input = %v, want it sent", err)
	}
	if _, err := cl.Scroll(ctx, "block:b", port.ScrollBottom, port.ScrollRule{}); err != nil {
		t.Errorf("ScrollBottom with web.control off = %v, want nothing sent", err)
	}
	want := []string{
		resolveCall, modesCall,
		`api call com.superlogical.terminal.size {"args":{},"block_id":"block:b","session_id":"s1"}`, writeWheel,
		resolveCall, modesCall,
		resolveCall, modesCall,
		resolveCall, modesCall, `send-key -s s1 -b block:b pagedown`,
	}
	if got := calls(); !slices.Equal(got, want) {
		t.Errorf("calls %q,\nwant %q", got, want)
	}
}

// Mouse goes to the program by the modes method: SGR reports with button-event tracking, a drag's press, motion and
// release typed by one write method call at their cells, answered on with motion; without SGR reports no call past
// the modes read, answered off.
func TestMouse(t *testing.T) {
	cl, setModes, calls := modesRex(t)
	ctx := context.Background()
	drag := []port.MouseEvent{{Press: true, Col: 4, Row: 9}, {Motion: true, Col: 6, Row: 9}, {Col: 6, Row: 9}}
	setModes("alternate", 1049, 1002, 1006)
	if mode, err := cl.Mouse(ctx, "block:b", drag); err != nil || mode != (port.MouseMode{On: true, Motion: true}) {
		t.Fatalf("Mouse of a program with SGR button-event reports = %+v, %v; want on with motion", mode, err)
	}
	setModes("alternate", 1049, 1002) // mouse reports, but not SGR's
	if mode, err := cl.Mouse(ctx, "block:b", drag); err != nil || mode.On {
		t.Errorf("Mouse of a program with no SGR reports = %+v, %v; want off", mode, err)
	}
	want := []string{resolveCall, modesCall,
		`api call com.superlogical.terminal.write {"args":{"data":"\u001b[\u003c0;4;9M\u001b[\u003c32;6;9M\u001b[\u003c0;6;9m"},"block_id":"block:b","session_id":"s1"}`,
		resolveCall, modesCall,
	}
	if got := calls(); !slices.Equal(got, want) {
		t.Errorf("calls %q,\nwant %q", got, want)
	}
}

// A start reads a block as up only by the owner rule: a program in the foreground (not the shell) whose root record
// it owns is up (its report's word); one that has not reported is a program with no report (shellpane: NotReady at
// the bound); a record a dead agent left, its shell back in the foreground, is no start at all (no program), and one
// left behind for a newer program in the foreground is no report of that program. No foreground: the shell is not up.
func TestStartedRule(t *testing.T) {
	login := Process{PID: 100, Name: "login", Path: "/usr/bin/login"}
	zsh := Process{PID: 200, Name: "zsh", Path: "/bin/zsh", Argv0: "-zsh"}
	claude := Process{PID: 300, Name: "2.1.332", Path: "/u/.local/share/claude/versions/2.1.332", Argv0: "claude"}
	newer := Process{PID: 400, Name: "2.1.332", Path: claude.Path, Argv0: "claude"}
	rec := func(state string, owner int) *Record {
		r := &Record{State: state, App: "claude-code"}
		r.Owner = &struct {
			PID int `json:"pid"`
		}{owner}
		return r
	}
	under := func(fg Process) Processes {
		return Processes{Child: &login, Foreground: &fg, Ancestors: []Process{login, zsh}}
	}
	for _, c := range []struct {
		name     string
		proc     Processes
		status   *Record
		up       bool
		program  string
		reported bool
		word     string
	}{
		{"reported: its own record", under(claude), rec("idle", 300), true, "claude", true, "idle"},
		{"not reported yet", under(claude), nil, true, "claude", false, "unknown"},
		{"a dead owner's record, the shell back", Processes{Child: &login, Foreground: &zsh, Ancestors: []Process{login}},
			rec("done", 300), true, "", false, ""},
		{"a dead owner's record, a newer program", under(newer), rec("done", 300), true, "claude", false, "unknown"},
		{"a dead owner's record, the block's own shell back", Processes{Child: &zsh, Foreground: &zsh}, rec("done", 300),
			true, "", false, ""},
		{"a record without an owner does not count", under(claude), &Record{State: "working", App: "claude-code"},
			true, "claude", false, "unknown"},
		{"login itself in the foreground (the shell not up)", Processes{Child: &login, Foreground: &login}, nil,
			true, "", false, ""},
		{"no foreground", Processes{Child: &login}, nil, false, "", false, ""},
	} {
		l := term{Block: Block{ID: "block:b", Label: "pj-w1"}, Proc: c.proc, Status: c.status}.started(testkit.Kinds())
		if l.Up != c.up || l.Program != c.program || l.Reported != c.reported || l.Pane.Status != c.word || l.Pane.Label != "pj-w1" {
			t.Errorf("%s: %+v; want up %v, program %q, reported %v, status %q, label pj-w1", c.name, l, c.up, c.program, c.reported, c.word)
		}
	}
}

// A label Rex made up is no label: the flavor's short name a new block starts with and the default an empty label
// restores ("Block " and the id's last 8 characters, docs: session.set_block_label); obor's own and any other stays.
func TestLabel(t *testing.T) {
	const id = "block:01a21254-3f53-72c6-9d28-bfc521b1db16"
	for l, want := range map[string]string{"shell": "", "Block 21b1db16": "", "Block 3f5372c6": "Block 3f5372c6", "pj-w1": "pj-w1", "": ""} {
		if got := label(Block{ID: id, Label: l}); got != want {
			t.Errorf("label(%q) = %q, want %q", l, got, want)
		}
	}
}

// A block's shell is the first process of its chain that is no login wrapper: the foreground at the shell, the
// ancestor below the agent.
func TestShell(t *testing.T) {
	login := Process{PID: 100, Name: "login", Path: "/usr/bin/login"}
	zsh := Process{PID: 200, Name: "zsh", Path: "/bin/zsh"}
	claude := Process{PID: 300, Name: "2.1.332"}
	for name, c := range map[string]struct {
		proc Processes
		want int
	}{
		"at login's shell":         {Processes{Child: &login, Foreground: &zsh, Ancestors: []Process{login}}, 200},
		"an agent at login's":      {Processes{Child: &login, Foreground: &claude, Ancestors: []Process{login, zsh}}, 200},
		"the block's own shell":    {Processes{Child: &zsh, Foreground: &zsh}, 200},
		"login only (not up)":      {Processes{Child: &login, Foreground: &login}, 0},
		"no foreground (none yet)": {Processes{Child: &login}, 0},
	} {
		got := 0
		if sh := (term{Proc: c.proc}).shell(); sh != nil {
			got = sh.PID
		}
		if got != c.want {
			t.Errorf("%s: shell %d, want %d", name, got, c.want)
		}
	}
}

// rexStub is a rex CLI on its own: target.resolve finds every block in session s1, the size method answers 80x2, the
// format method answers the vt file for a vt read (exit 1 when vtFail) and the text file for any other; each call's
// params go to the log, a line each.
func rexStub(t *testing.T, vt, text string, vtFail bool) (*Client, func() []string) {
	t.Helper()
	dir := t.TempDir()
	answer := func(name, content string) string {
		b, err := json.Marshal(map[string]string{"content": content})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	fail := ""
	if vtFail {
		fail = "echo 'vt refused' >&2; exit 1"
	}
	log := filepath.Join(dir, "calls")
	script := `#!/bin/sh
printf '%s %s\n' "$3" "$4" >> ` + shq(log) + `
case "$3" in
target.resolve) printf '%s\n' '{"results":[{"status":"resolved","target":{"session_id":"s1","window_id":"w1"}}]}' ;;
com.superlogical.terminal.size) printf '%s\n' '{"columns":80,"rows":2}' ;;
com.superlogical.terminal.format)
	case "$4" in
	*'"format":"vt"'*) ` + fail + `
		cat ` + shq(answer("vt.json", vt)) + ` ;;
	*) cat ` + shq(answer("text.json", text)) + ` ;;
	esac ;;
*) printf 'unexpected method %s\n' "$3" >&2; exit 1 ;;
esac
`
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	calls := func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return &Client{Bin: bin, Env: []string{"PATH=/usr/bin:/bin"}}, calls
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Styled is the format method's vt, trimmed and not unwrapped, cut to the last lines with the open colour carried in;
// a vt read over VTBudget or one that fails answers the text read of the block, format text; a block id that is none
// is not found, with no call.
func TestStyled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const vtArgs = `"args":{"format":"vt","trim":true,"unwrap":false}`
	const textArgs = `"args":{"format":"text","trim":true,"unwrap":false}`

	cl, calls := rexStub(t, "\x1b[1mtop\r\nmid\r\nend\r\n", "top\nmid\nend", false)
	s, format, err := cl.Styled(ctx, "block:b", 2)
	if err != nil || s != "\x1b[1mmid\r\nend" || format != port.FormatVT {
		t.Errorf("Styled = %q, %q, %v; want the vt's last 2 rows with the open bold carried in, vt", s, format, err)
	}
	if c := calls(); len(c) != 2 || !strings.HasPrefix(c[1], "com.superlogical.terminal.format ") || !strings.Contains(c[1], vtArgs) {
		t.Errorf("calls %q, want target.resolve then one format call with %s", c, vtArgs)
	}

	cl, calls = rexStub(t, strings.Repeat("x", VTBudget+1), "top\nmid\nend", false)
	if s, format, err := cl.Styled(ctx, "block:b", 2); err != nil || s != "mid\nend" || format != port.FormatText {
		t.Errorf("Styled over the budget = %q, %q, %v; want the text read's last 2 lines, text", s, format, err)
	}
	if c := calls(); len(c) != 3 || !strings.Contains(c[1], vtArgs) || !strings.Contains(c[2], textArgs) {
		t.Errorf("calls over the budget %q, want the vt read, then the text read with %s", c, textArgs)
	}

	cl, calls = rexStub(t, "", "top\nmid\nend", true)
	if s, format, err := cl.Styled(ctx, "block:b", 2); err != nil || s != "mid\nend" || format != port.FormatText {
		t.Errorf("Styled after a failed vt read = %q, %q, %v; want the text read, text", s, format, err)
	}
	if c := calls(); len(c) != 3 || !strings.Contains(c[2], textArgs) {
		t.Errorf("calls after a failed vt read %q, want the text read last", c)
	}

	if _, _, err := cl.Styled(ctx, "w1:p1", 2); !port.NotFound(err) {
		t.Errorf("Styled of no block id = %v, want not found", err)
	}
}
