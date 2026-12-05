//go:build conformance

// RF-L0 to RF-L3 (REFLOW=1 with TERMINAL=herdr|hc|rex, informational: docs/research/console-probes-reflow.md): can a
// narrow client get real reflow from the terminal, per terminal and kind. RF-L0 records the API surface a reflow could
// use (any call that sets a pane's size, an attach with a size, a read that joins soft wraps), from the scratch
// server's own description (REFLOW_DUMP=<dir> keeps the whole of it). RF-L1 is a long shell line read with and without
// the terminal's unwrap, at each size RF-L2 sets (does the terminal reflow what it wrapped). RF-L2 is the size paths at
// the shell, read back by the shell's own `stty size`: herdr's clients (in a pty of a size) and its split, hc's viewers
// (`hc attach`, watch-only, two at once) and terminal.run's size, Rex's resize from a per-call CLI client and from a
// long-lived owner (a Lua script), each beside a client standing in for the owner's desktop view. RF-L3 is the agent,
// with that desktop client attached: a turn that answers a long paragraph, a long shell command line and a table, read
// with and without unwrap (does the TUI hard-break its text, does the read join it), then with a phone-sized client by
// the terminal's path (does the TUI redraw at that width), then with that client gone. Samples go under rfScreens
// (scScreens/reflow) as <terminal>-<kind>-<state>-<cols>.txt. With REFLOW=1 a tier runs these rows in place of WW-L1.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/shellpane"
)

const rfPlan = "docs/research/console-probes-reflow.md"

// reflowProbe: the run asks for the reflow rows (REFLOW=1).
func reflowProbe() bool { return os.Getenv("REFLOW") == "1" }

// rfSizeWords are the words in a method's name, description or params that mark it as part of a size or wrap path.
var rfSizeWords = regexp.MustCompile(`(?i)resize|\bsize\b|\bcols\b|columns|\bwidth\b|\bwrap|unwrap|attach|observe|viewport|client`)

// rfDumped holds the terminals whose RF-L0 ran: the API is the same for every kind.
var rfDumped = map[string]bool{}

// rfDocs is RF-L0 on term: the API surface named by rfSizeWords, as the scratch server describes itself (extra: the
// terminal's description, one line per method). REFLOW_DUMP=<dir> also saves the whole description there.
func rfDocs(term string, describe func() (summary string, full []byte)) {
	if rfDumped[term] {
		return
	}
	rfDumped[term] = true
	summary, full := describe()
	if d := os.Getenv("REFLOW_DUMP"); d != "" && len(full) > 0 {
		if err := os.MkdirAll(d, 0o755); err == nil {
			_ = os.WriteFile(filepath.Join(d, term+"-api.json"), full, 0o644)
		}
	}
	report("PASS", "RF-L0", term+": "+summary, rfPlan)
}

// rfHerdrDocs is herdr's api schema: each request method whose name or params match rfSizeWords, with its params; the
// read sources pane.read takes.
func rfHerdrDocs(herdrBin string) func() (string, []byte) {
	return func() (string, []byte) {
		b, err := exec.Command(herdrBin, "api", "schema", "--json").Output()
		if err != nil {
			return "herdr api schema --json failed: " + err.Error(), nil
		}
		var s schema
		if json.Unmarshal(b, &s) != nil {
			return "herdr api schema --json: unreadable", b
		}
		var all, hits []string
		for _, m := range s.Schemas.Request.OneOf {
			name := m.Properties.Method.Const
			all = append(all, name)
			ref := strings.TrimPrefix(m.Properties.Params.Ref, "#/schemas/request/$defs/")
			d := s.Schemas.Request.Defs[ref]
			props := names(d.Properties)
			if rfSizeWords.MatchString(name) || rfSizeWords.MatchString(strings.Join(props, " ")) {
				hits = append(hits, fmt.Sprintf("%s(%s)", name, strings.Join(props, ", ")))
			}
		}
		sort.Strings(all)
		sources := "unknown"
		var raw map[string]any
		if json.Unmarshal(b, &raw) == nil {
			if i := strings.Index(string(b), `"ReadSource"`); i >= 0 {
				sources = strings.Join(strings.Fields(string(b[i:min(i+300, len(b))])), " ")
			}
		}
		// The CLI's terminal commands: its public stream of a pane's output (RF-L4), if any.
		for _, args := range [][]string{{"--help"}, {"terminal", "--help"}, {"terminal", "session", "--help"},
			{"terminal", "session", "observe", "--help"}, {"terminal", "session", "control", "--help"}, {"terminal", "attach", "--help"}} {
			h, _ := exec.Command(herdrBin, args...).CombinedOutput()
			b = append(b, []byte("\n=== herdr "+strings.Join(args, " ")+"\n"+string(h))...)
		}
		return fmt.Sprintf("%d request methods; size or wrap: %s; ReadSource: %s; all: %s", len(all),
			orNone(strings.Join(hits, "; ")), sources, strings.Join(all, " ")), b
	}
}

// rfHCDocs is the live core's rpc.discover: each method matching rfSizeWords with its params and summary.
func rfHCDocs(hl *hcLab) func() (string, []byte) {
	return func() (string, []byte) {
		r, err := hl.call("rpc.discover", map[string]any{})
		if err != nil {
			return "rpc.discover failed: " + err.Error(), nil
		}
		var d struct {
			Methods []struct {
				Name        string `json:"name"`
				Summary     string `json:"summary"`
				Description string `json:"description"`
				Params      []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"params"`
			} `json:"methods"`
		}
		_ = json.Unmarshal(r, &d)
		var all, hits []string
		for _, m := range d.Methods {
			all = append(all, m.Name)
			text := m.Name + " " + m.Summary + " " + m.Description
			var ps []string
			for _, p := range m.Params {
				ps = append(ps, p.Name+": "+strings.Join(strings.Fields(p.Description), " "))
				text += " " + p.Name + " " + p.Description
			}
			if rfSizeWords.MatchString(text) {
				desc := m.Summary
				if desc == "" {
					desc = m.Description
				}
				hits = append(hits, fmt.Sprintf("%s — %s [%s]", m.Name, strings.Join(strings.Fields(desc), " "), strings.Join(ps, "; ")))
			}
		}
		full := append([]byte{}, r...)
		for _, args := range [][]string{{"attach", "--help"}, {"--help"}} {
			h, _ := hl.run(hl.env, args...)
			full = append(full, []byte("\n=== hc "+strings.Join(args, " ")+"\n"+h)...)
		}
		return fmt.Sprintf("%d methods; size or wrap: %s; all: %s", len(all), orNone(strings.Join(hits, " || ")),
			strings.Join(all, " ")), full
	}
}

// rfRexDocs is the scratch server's method list and the description of each method matching rfSizeWords (server and
// terminal block methods).
func rfRexDocs(rl *rexLab) func() (string, []byte) {
	return func() (string, []byte) {
		list, err := rl.rex("api", "list", "--quiet")
		if err != nil {
			return "api list failed: " + firstLine(list), nil
		}
		var hits []string
		var full []byte
		methods := strings.Fields(list)
		for _, m := range methods {
			d, err := rl.rex("api", "describe", "--json", m)
			if err != nil {
				continue
			}
			full = append(full, d...)
			full = append(full, '\n')
			var r struct {
				Description string `json:"description"`
				Input       struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"input_schema"`
				Args struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"args_schema"`
			}
			if json.Unmarshal([]byte(d), &r) != nil {
				continue
			}
			params := append(names(r.Input.Properties), names(r.Args.Properties)...)
			if !rfSizeWords.MatchString(m) && !rfSizeWords.MatchString(r.Description) &&
				!rfSizeWords.MatchString(strings.Join(params, " ")) {
				continue
			}
			hits = append(hits, fmt.Sprintf("%s — %s (%s)", m, strings.Join(strings.Fields(r.Description), " "),
				strings.Join(params, ", ")))
		}
		// The CLI's own help: which commands hold a connection open (attach, events), the only long-lived client a
		// probe can run.
		for _, args := range [][]string{{"--help"}, {"api", "--help"}, {"api", "call", "--help"}, {"events", "--help"},
			{"do", "--help"}, {"actions", "--help"}, {"client", "--help"}, {"-vvv", "api", "call", "server.status"}} {
			h, _ := rl.rex(args...)
			full = append(full, []byte("\n=== rex "+strings.Join(args, " ")+"\n"+h)...)
		}
		return fmt.Sprintf("%d methods; size or wrap: %s", len(methods), orNone(strings.Join(hits, " || "))), full
	}
}

// rfTerm is one terminal's reads and size path for a pane.
type rfTerm struct {
	name string
	// wrapped is the text as the terminal draws it, its soft wraps as row breaks (herdr recent, hc terminal.read of the
	// screen, Rex format trimmed: the screen and the scrollback).
	wrapped func() (string, error)
	// unwrapped joins the rows the terminal wrapped (herdr recent_unwrapped, Rex unwrap); nil: the terminal has none.
	unwrapped func() (string, error)
	// size is the pane's size as the terminal reports it, and any more it says (Rex: the owner, each client's size).
	size func() (cols, rows int, more string, err error)
	// narrow puts the pane at cols×rows by the terminal's own path, returning how and the restore.
	narrow func(cols, rows int) (restore func() error, how string, err error)
	// desktop attaches a client standing in for the owner's desktop view at cols×rows, held until stop.
	desktop func(cols, rows int) (stop func(), how string, err error)
	// stream starts a watch-only stream of the pane's screen into out (RF-L4); nil: the terminal has no documented
	// one, noStream says why.
	stream   func(out io.Writer) (stop func(), how string, err error)
	ndjson   bool // the stream is newline-delimited JSON records whose base64 strings are the content (herdr)
	noStream string
}

// rfDesk is the size of the client standing in for the owner's desktop view in RF-L3.
const rfDeskCols, rfDeskRows = 100, 40

// rfNarrow is the phone-sized width and height the rows narrow a pane to.
const rfNarrowCols, rfNarrowRows = 44, 50

// rfHerdr is herdr's pane: recent and recent_unwrapped text reads, its size from its rect in pane.layout (the pty is one
// column narrower than an unsplit pane's rect), and a narrow and a desktop by a herdr client in a pty of that size (the
// last client to attach sets the size; RF-L2).
func rfHerdr(l *lab, pane string) rfTerm {
	read := func(source string) func() (string, error) {
		return func() (string, error) {
			r, err := l.call("pane.read", map[string]any{"pane_id": pane, "source": source, "lines": 200, "strip_ansi": true}, 10*time.Second)
			if err != nil {
				return "", err
			}
			var text string
			if !get(r, "read.text", &text) {
				return "", fmt.Errorf("pane.read: no read.text")
			}
			return text, nil
		}
	}
	var ctrl [2]int // the size of the control session held by narrow, if any
	size := func() (int, int, string, error) {
		r, err := l.call("pane.layout", map[string]any{"pane_id": pane}, 10*time.Second)
		if err != nil {
			return 0, 0, "", err
		}
		type rect struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		var snap struct {
			Area  rect `json:"area"`
			Panes []struct {
				PaneID string `json:"pane_id"`
				Rect   rect   `json:"rect"`
			} `json:"panes"`
		}
		if !get(r, "layout", &snap) {
			_ = json.Unmarshal(r, &snap)
		}
		for _, p := range snap.Panes { // the pty is one column narrower than the pane's rect (stty, RF-L2)
			if p.PaneID == pane {
				more := fmt.Sprintf("rect %dx%d, area %dx%d, %d panes", p.Rect.Width, p.Rect.Height, snap.Area.Width,
					snap.Area.Height, len(snap.Panes))
				if ctrl[0] > 0 { // a control session sets the pty's size, not the rect's
					return ctrl[0], ctrl[1], "the control session's; " + more, nil
				}
				return p.Rect.Width - 1, p.Rect.Height, more, nil
			}
		}
		return 0, 0, "", fmt.Errorf("pane.layout: %s not in %s", pane, firstLine(string(r)))
	}
	// narrow is herdr's control session of a size (`herdr terminal session control --cols --rows`, CLI reference): it
	// sets the pty's size and leaves the layout's rect alone, so size() answers the session's size while it is held.
	narrow := func(cols, rows int) (func() error, string, error) {
		v, err := rfStart(l.env, l.root, io.Discard, 0, 0, l.herdr, "--session", l.session, "terminal", "session", "control",
			pane, "--cols", fmt.Sprint(cols), "--rows", fmt.Sprint(rows))
		if err != nil {
			return nil, "", err
		}
		time.Sleep(2 * time.Second)
		ctrl = [2]int{cols, rows}
		return func() error { v.stop(); ctrl = [2]int{}; return nil }, fmt.Sprintf("herdr terminal session control --cols %d --rows %d held open "+
			"(the layout's rect unchanged)", cols, rows), nil
	}
	// desktop is a herdr client in a pty of the size, standing in for the owner's app.
	desktop := func(cols, rows int) (func(), string, error) {
		v, err := rfView(l.env, l.root, cols, rows, l.herdr, "--session", l.session)
		if err != nil {
			return nil, "", err
		}
		poll(10*time.Second, func() bool { c, _, _, _ := size(); return c <= cols })
		return v.stop, fmt.Sprintf("a herdr client in a %dx%d pty", cols, rows), nil
	}
	stream := func(out io.Writer) (func(), string, error) {
		v, err := rfStart(l.env, l.root, out, 0, 0, l.herdr, "--session", l.session, "terminal", "session", "observe", pane)
		if err != nil {
			return nil, "", err
		}
		return v.stop, "herdr terminal session observe (newline-delimited JSON terminal.frame records, base64 ANSI)", nil
	}
	return rfTerm{name: "herdr", wrapped: read("recent"), unwrapped: read("recent_unwrapped"), size: size, narrow: narrow,
		desktop: desktop, stream: stream, ndjson: true}
}

// rfHerdrSplit narrows t's pane by layout: a split to its right at the ratio that leaves it cols wide, closed to
// restore. herdr has no call that sets a pane's size, only its share of a split.
func rfHerdrSplit(l *lab, t rfTerm, pane string) func(cols, rows int) (func() error, string, error) {
	size := t.size
	return func(cols, rows int) (func() error, string, error) {
		w, _, _, err := size()
		if err != nil {
			return nil, "", err
		}
		ratio := float64(cols+1) / float64(w+1)
		r, err := l.call("pane.split", map[string]any{"target_pane_id": pane, "direction": "right", "ratio": ratio,
			"cwd": l.root, "focus": false}, 10*time.Second)
		if err != nil {
			return nil, "", err
		}
		var id string
		if !get(r, "pane.pane_id", &id) {
			return nil, "", fmt.Errorf("pane.split: no pane.pane_id in %s", firstLine(string(r)))
		}
		got, _, _, _ := size()
		how := fmt.Sprintf("pane.split right of it at ratio %.3f: its width %d → %d", ratio, w, got)
		if got > cols+3 || got < cols-3 { // the ratio may be the new pane's share
			_, err := l.call("layout.set_split_ratio", map[string]any{"pane_id": pane, "path": []bool{}, "ratio": ratio}, 10*time.Second)
			got, _, _, _ = size()
			how += fmt.Sprintf("; layout.set_split_ratio %.3f (%v): %d", ratio, err, got)
		}
		return func() error {
			_, err := l.call("pane.close", map[string]any{"pane_id": id}, 10*time.Second)
			return err
		}, how, nil
	}
}

// rfHC is hc's terminal: its one text read (the screen), its size in terminal.get, and a narrow by a viewer of that
// size (`hc attach` in a pty of it), detached to restore.
func rfHC(hl *hcLab, pane string) rfTerm {
	size := func() (int, int, string, error) {
		r, err := hl.call("terminal.get", map[string]any{"terminal": pane})
		if err != nil {
			return 0, 0, "", err
		}
		var t struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		_ = json.Unmarshal(r, &t)
		return t.Cols, t.Rows, "", nil
	}
	narrow := func(cols, rows int) (func() error, string, error) {
		v, err := rfView(hl.env, filepath.Join(hl.root, "work"), cols, rows, hl.hc, "attach", pane)
		if err != nil {
			return nil, "", err
		}
		poll(10*time.Second, func() bool { c, _, _, _ := size(); return c == cols })
		return func() error { v.stop(); return nil }, fmt.Sprintf("hc attach in a %dx%d pty", cols, rows), nil
	}
	desktop := func(cols, rows int) (func(), string, error) {
		restore, how, err := narrow(cols, rows)
		if err != nil {
			return nil, "", err
		}
		return func() { _ = restore() }, how, nil
	}
	stream := func(out io.Writer) (func(), string, error) {
		v, err := rfStart(hl.env, filepath.Join(hl.root, "work"), out, rfDeskCols, rfDeskRows, hl.hc, "attach", "--observe", pane)
		if err != nil {
			return nil, "", err
		}
		return v.stop, "hc attach --observe in a pty (its output: a first paint, then the terminal's bytes)", nil
	}
	return rfTerm{name: "hc", wrapped: hcForms(hl, pane)[0].read, size: size, narrow: narrow, desktop: desktop, stream: stream}
}

// rfRex is Rex's block: format text trimmed without and with unwrap (obor's Screen and Recent), the terminal's size
// method, and a narrow by its resize method (from obor's per-call CLI client), resized back to restore.
func rfRex(rl *rexLab, pane string) rfTerm {
	read := func(unwrap bool) func() (string, error) {
		return func() (string, error) {
			o, err := rexBlockCall(rl, pane, "com.superlogical.terminal.format", map[string]any{"format": "text", "trim": true, "unwrap": unwrap})
			if err != nil {
				return "", err
			}
			var r struct {
				Content *string `json:"content"`
			}
			if json.Unmarshal([]byte(o), &r) != nil || r.Content == nil {
				return "", fmt.Errorf("format: no content in %q", firstLine(o))
			}
			return *r.Content, nil
		}
	}
	size := func() (int, int, string, error) {
		o, err := rexBlockCall(rl, pane, "com.superlogical.terminal.size", map[string]any{})
		if err != nil {
			return 0, 0, "", err
		}
		var s struct {
			Columns int     `json:"columns"`
			Rows    int     `json:"rows"`
			Owner   *string `json:"owner"`
			Desired []struct {
				ClientID *string `json:"client_id"`
				Columns  int     `json:"columns"`
				Rows     int     `json:"rows"`
			} `json:"desired"`
		}
		if err := json.Unmarshal([]byte(o), &s); err != nil {
			return 0, 0, "", fmt.Errorf("size: %q", firstLine(o))
		}
		owner := "none"
		if s.Owner != nil {
			owner = rfShort(*s.Owner)
		}
		var want []string
		for _, d := range s.Desired {
			c := "?"
			if d.ClientID != nil {
				c = rfShort(*d.ClientID)
			}
			want = append(want, fmt.Sprintf("%s %dx%d", c, d.Columns, d.Rows))
		}
		return s.Columns, s.Rows, fmt.Sprintf("owner %s, desired [%s]", owner, strings.Join(want, ", ")), nil
	}
	// narrow is a long-lived owner at the size (rfRexOwner): obor's per-call CLI resize is dropped while another
	// client owns the block (RF-L2). Its restore stops it; with no other client in line the size stays, so the
	// restore then resizes back by a CLI call (no owner: it applies at once).
	narrow := func(cols, rows int) (func() error, string, error) {
		c0, r0, _, err := size()
		if err != nil {
			return nil, "", err
		}
		sid, err := rexSessionOf(rl, pane)
		if err != nil {
			return nil, "", err
		}
		owner, stop, err := rfRexOwner(rl, size, sid, pane, cols, rows)
		if err != nil {
			return nil, "", err
		}
		return func() error {
			stop()
			if poll(3*time.Second, func() bool { c, _, _, _ := size(); return c == c0 }) {
				return nil
			}
			_, err := rexBlockCall(rl, pane, "com.superlogical.terminal.resize", map[string]any{"columns": c0, "rows": r0})
			return err
		}, fmt.Sprintf("a long-lived client taking the block at %dx%d (%s)", cols, rows, owner), nil
	}
	desktop := func(cols, rows int) (func(), string, error) {
		restore, how, err := narrow(cols, rows)
		if err != nil {
			return nil, "", err
		}
		return func() { _ = restore() }, how, nil
	}
	return rfTerm{name: "rex", wrapped: read(false), unwrapped: read(true), size: size, narrow: narrow, desktop: desktop,
		noStream: "Rex's only content stream is data.connect (a ticket for a WebSocket at /api/data, subprotocol " +
			"rex.data.terminal.v1, on a connection attached to the session); its HELLO and terminal message layout is not " +
			"described (the API, the docs site, the Lua API), and no event, CLI command or Lua call carries screen content"}
}

// rfShort is an id's last 8 characters (Rex's client ids are long).
func rfShort(id string) string {
	if len(id) > 8 {
		return "…" + id[len(id)-8:]
	}
	return id
}

// rfViewer is a client of its own size: a program in a pty sized cols×rows (macOS script), its stdin a pipe held open.
type rfViewer struct {
	cmd *exec.Cmd
	in  *os.File
}

// rfView starts argv in a pty of cols×rows.
func rfView(env []string, dir string, cols, rows int, argv ...string) (*rfViewer, error) {
	return rfStart(env, dir, io.Discard, cols, rows, argv...)
}

// rfStart starts argv, its stdin a pipe held open and its stdout to out: in a pty of cols×rows, or with no pty when
// cols is 0.
func rfStart(env []string, dir string, out io.Writer, cols, rows int, argv ...string) (*rfViewer, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	if cols > 0 {
		line := fmt.Sprintf(`stty cols %d rows %d; exec "$@"`, cols, rows)
		cmd = exec.Command("script", append([]string{"-q", "/dev/null", "sh", "-c", line, "sh"}, argv...)...)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Env, cmd.Dir = r, out, io.Discard, env, dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	r.Close()
	go func() { _ = cmd.Wait() }()
	return &rfViewer{cmd: cmd, in: w}, nil
}

// stop ends the viewer: hc's detach key (ctrl+\), then its stdin closed, then SIGTERM and SIGKILL to its process group.
func (v *rfViewer) stop() {
	_, _ = v.in.Write([]byte{0x1c})
	time.Sleep(500 * time.Millisecond)
	v.in.Close()
	pid := v.cmd.Process.Pid
	for i, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		if i > 0 || !poll(2*time.Second, func() bool { return syscall.Kill(pid, 0) != nil }) {
			_ = syscall.Kill(-pid, sig)
		}
	}
	poll(3*time.Second, func() bool { return syscall.Kill(pid, 0) != nil })
}

// rfSttySeq numbers the stty reads so each one's answer is told from the last.
var rfSttySeq int

// rfStty is the size the pane's shell sees: `stty size` typed at it, read back from t's wrapped read.
func rfStty(ctl port.PaneControl, t rfTerm, pane string) string {
	rfSttySeq++
	mark := fmt.Sprintf("RFSZ%d-", rfSttySeq)
	if err := ctl.Write(context.Background(), pane, `echo "`+mark+`$(stty size | tr ' ' x)"`, true); err != nil {
		return "stty: " + err.Error()
	}
	re := regexp.MustCompile(regexp.QuoteMeta(mark) + `(\d+)x(\d+)`)
	var m []string
	poll(10*time.Second, func() bool { s, _ := t.wrapped(); m = re.FindStringSubmatch(s); return m != nil })
	if m == nil {
		return "stty: no answer in 10 s"
	}
	return "stty " + m[2] + "x" + m[1]
}

// rfSizeFact is t's size as one fact.
func rfSizeFact(t rfTerm) (int, string) {
	c, r, more, err := t.size()
	if err != nil {
		return 0, "size: " + err.Error()
	}
	s := fmt.Sprintf("%dx%d", c, r)
	if more != "" {
		s += " (" + more + ")"
	}
	return c, s
}

// rfWrapCmd prints rfWrapWant: 40 words of 6 letters and the mark, one line of 284 characters, wider than any pane.
const rfWrapCmd = `for i in $(seq 1 40); do printf 'rfw%03d ' $i; done; echo RFW$((40+2))`

var rfWrapWant = func() string {
	var b strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "rfw%03d ", i)
	}
	return b.String() + "RFW42"
}()

// rfSpan is the rows of text from the last row holding start through the first row after it holding end (nil: none),
// and how many rows hold start. A text whose start is off the read (a TUI that keeps no scrollback scrolled it away)
// but holds end gives the rows from the blank row above end, cut true.
func rfSpan(text, start, end string) (span []string, n int, cut bool) {
	rows := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	from := -1
	for i, r := range rows {
		if strings.Contains(r, start) {
			from = i
			n++
		}
	}
	if from < 0 {
		for i := len(rows) - 1; i >= 0; i-- {
			if !strings.Contains(rows[i], end) {
				continue
			}
			j := i
			for j > 0 && strings.TrimSpace(rows[j-1]) != "" {
				j--
			}
			return rows[j : i+1], 0, true
		}
		return nil, 0, false
	}
	for i := from; i < len(rows); i++ {
		if strings.Contains(rows[i], end) {
			return rows[from : i+1], n, false
		}
	}
	return nil, n, false
}

// rfRows is a span's shape: its rows, their widths (min..max), how many are cols wide (a terminal's soft wrap fills
// the row), and the continuation rows' indent.
func rfRows(rows []string, cols int) string {
	if rows == nil {
		return "not in the read"
	}
	lo, hi, full := 1<<30, 0, 0
	indent := map[int]int{}
	for i, r := range rows {
		w := utf8.RuneCountInString(r)
		lo, hi = min(lo, w), max(hi, w)
		if w == cols {
			full++
		}
		if i > 0 {
			indent[len(r)-len(strings.TrimLeft(r, " "))]++
		}
	}
	return fmt.Sprintf("%d rows, widths %d..%d, %d of %d cols wide, continuation indents %v", len(rows), lo, hi, full, cols, indent)
}

// rfJoins: the rows joined as they are, and padded to cols (a read that trims each row drops the spaces a soft wrap
// fell on), are want.
func rfJoins(rows []string, cols int, want string) string {
	if rows == nil {
		return ""
	}
	padded := ""
	for i, r := range rows {
		if i < len(rows)-1 {
			r += strings.Repeat(" ", max(0, cols-utf8.RuneCountInString(r)))
		}
		padded += r
	}
	return fmt.Sprintf("joined as read %v, joined padded to the width %v", strings.TrimRight(strings.Join(rows, ""), " ") == want,
		strings.TrimRight(padded, " ") == want)
}

// rfScreens is where the reflow samples go: a folder of their own under scScreens, out of the page tests' glob of
// scScreens (each sample there is a fixture with listed expectations).
var rfScreens = filepath.Join(scScreens, "reflow")

// rfSaved is the samples saved in this run.
var rfSaved = map[string]bool{}

// rfSave writes s as <name>.txt under rfScreens, once per name in a run; the saved path or why not.
func rfSave(name, s string) string {
	saved := filepath.Join(rfScreens, name+".txt")
	if rfSaved[name] { // a later read at the same reported width (herdr's pty can differ from its rect) keeps the first
		return saved + " (kept: saved earlier in this run)"
	}
	rfSaved[name] = true
	if err := os.MkdirAll(rfScreens, 0o755); err != nil {
		return "not saved: " + err.Error()
	}
	if err := os.WriteFile(saved, []byte(s), 0o644); err != nil {
		return "not saved: " + err.Error()
	}
	return saved
}

// rfShellLine is RF-L1's fact at one size: the wrap line's rows in the wrapped read (and the unwrapped one), whether
// they join back to the line, saved as <term>-shell-wrap-<cols>[-unwrapped].
func rfShellLine(t rfTerm, when string, cols int) string {
	w, err := t.wrapped()
	if err != nil {
		return when + ": the read failed: " + err.Error()
	}
	rows, _, _ := rfSpan(w, "rfw001", "RFW42")
	fact := fmt.Sprintf("%s, %d cols: the %d-character line is %s; %s; saved %s", when, cols, len(rfWrapWant),
		rfRows(rows, cols), rfJoins(rows, cols, rfWrapWant), rfSave(fmt.Sprintf("%s-shell-wrap-%d", t.name, cols), w))
	if t.unwrapped == nil {
		return fact + "; no unwrapped read"
	}
	u, err := t.unwrapped()
	if err != nil {
		return fact + "; the unwrapped read failed: " + err.Error()
	}
	urows, _, _ := rfSpan(u, "rfw001", "RFW42")
	return fact + fmt.Sprintf("; unwrapped: %s, %s", rfRows(urows, cols), rfJoins(urows, cols, rfWrapWant))
}

// rfShellDone holds the terminals whose shell rows ran: they are the same for every kind.
var rfShellDone = map[string]bool{}

// rfShell is RF-L1 and RF-L2 on term's pane at its shell: its size (the terminal's and stty's), the wrap line read at
// that width; then narrowed by the terminal's path to rfNarrowCols: the size, the same line read again (did the
// terminal reflow what it had wrapped), the restore and how long the size took to come back, the line once more; then
// extra (the terminal's other size paths; nil: none).
func rfShell(ctl port.PaneControl, t rfTerm, pane string, extra func()) {
	if rfShellDone[t.name] {
		return
	}
	rfShellDone[t.name] = true
	ctx := context.Background()
	cols, size := rfSizeFact(t)
	report("PASS", "RF-L2", fmt.Sprintf("%s shell: size %s, %s", t.name, size, rfStty(ctl, t, pane)), rfPlan)
	if err := ctl.Write(ctx, pane, rfWrapCmd, true); err != nil {
		report("WARN", "RF-L1", t.name+": the wrap line could not be typed: "+err.Error(), rfPlan)
		return
	}
	if !poll(10*time.Second, func() bool { s, _ := t.wrapped(); return strings.Contains(s, "RFW42") }) {
		report("WARN", "RF-L1", t.name+": the wrap line's output did not show in 10 s", rfPlan)
		return
	}
	report("PASS", "RF-L1", t.name+" shell, "+rfShellLine(t, "printed", cols), rfPlan)
	restore, how, err := t.narrow(rfNarrowCols, rfNarrowRows)
	if err != nil {
		report("WARN", "RF-L2", t.name+" shell: the narrow failed: "+err.Error(), rfPlan)
		return
	}
	time.Sleep(2 * time.Second)
	ncols, nsize := rfSizeFact(t)
	report("PASS", "RF-L2", fmt.Sprintf("%s shell, narrowed by %s: size %s, %s", t.name, how, nsize, rfStty(ctl, t, pane)), rfPlan)
	report("PASS", "RF-L1", t.name+" shell, "+rfShellLine(t, "after the narrow", ncols), rfPlan)
	if err := restore(); err != nil {
		report("WARN", "RF-L2", t.name+" shell: the restore failed: "+err.Error(), rfPlan)
	}
	t0 := time.Now() // from the client's end: its stop's own waits are not the terminal's
	back := poll(30*time.Second, func() bool { c, _, _, _ := t.size(); return c == cols })
	took := time.Since(t0)
	rcols, rsize := rfSizeFact(t)
	report("PASS", "RF-L2", fmt.Sprintf("%s shell, restored: the width back to %d: %v in %dms; size %s, %s", t.name, cols, back,
		took.Milliseconds(), rsize, rfStty(ctl, t, pane)), rfPlan)
	report("PASS", "RF-L1", t.name+" shell, "+rfShellLine(t, "after the restore", rcols), rfPlan)
	if extra != nil {
		extra()
	}
}

// rfHCExtra is hc's other size paths at the shell: a watch-only viewer at the narrow size, two viewers (the narrow one
// first, then a wider one, as the owner's desktop would be) and the size after each leaves, and a terminal made at the
// narrow size (terminal.run's size) with nobody attached.
func rfHCExtra(ctl port.PaneControl, hl *hcLab, t rfTerm, pane string) func() {
	return func() {
		dir := filepath.Join(hl.root, "work")
		cols, before := rfSizeFact(t)
		if v, err := rfView(hl.env, dir, rfNarrowCols, rfNarrowRows, hl.hc, "attach", "--observe", pane); err != nil {
			report("WARN", "RF-L2", "hc: the watch-only viewer did not start: "+err.Error(), rfPlan)
		} else {
			time.Sleep(2 * time.Second)
			_, during := rfSizeFact(t)
			report("PASS", "RF-L2", fmt.Sprintf("hc shell, a watch-only viewer (hc attach --observe) at %dx%d: size %s before, %s while it watches, %s",
				rfNarrowCols, rfNarrowRows, before, during, rfStty(ctl, t, pane)), rfPlan)
			v.stop()
		}
		a, err := rfView(hl.env, dir, rfNarrowCols, rfNarrowRows, hl.hc, "attach", pane)
		if err != nil {
			report("WARN", "RF-L2", "hc: the narrow viewer did not start: "+err.Error(), rfPlan)
			return
		}
		time.Sleep(2 * time.Second)
		_, one := rfSizeFact(t)
		b, err := rfView(hl.env, dir, 100, 30, hl.hc, "attach", pane)
		if err != nil {
			a.stop()
			report("WARN", "RF-L2", "hc: the wide viewer did not start: "+err.Error(), rfPlan)
			return
		}
		time.Sleep(2 * time.Second)
		_, two := rfSizeFact(t)
		tty := rfStty(ctl, t, pane)
		b.stop()
		time.Sleep(2 * time.Second)
		_, afterB := rfSizeFact(t)
		a.stop()
		t0 := time.Now()
		poll(10*time.Second, func() bool { c, _, _, _ := t.size(); return c == cols })
		took := time.Since(t0)
		_, afterA := rfSizeFact(t)
		report("PASS", "RF-L2", fmt.Sprintf("hc shell, two viewers: %dx%d alone %s; then a 100x30 one too: %s, %s; the wide one gone: %s; "+
			"the narrow one gone too: %s after %dms", rfNarrowCols, rfNarrowRows, one, two, tty, afterB, afterA, took.Milliseconds()), rfPlan)
		nt, err := hl.term(map[string]any{"no_parent": true, "cwd": dir, "size": map[string]any{"cols": rfNarrowCols, "rows": rfNarrowRows}})
		if err != nil {
			report("WARN", "RF-L2", "hc: terminal.run with a size failed: "+err.Error(), rfPlan)
			return
		}
		defer hl.call("terminal.kill", map[string]any{"terminal": nt.Address}) //nolint:errcheck
		poll(10*time.Second, func() bool { return strings.TrimSpace(hl.screen(nt.Address)) != "" })
		nterm := rfHC(hl, nt.Address)
		_, ns := rfSizeFact(nterm)
		report("PASS", "RF-L2", fmt.Sprintf("hc shell, a terminal.run with size %dx%d and nobody attached: size %s, %s", rfNarrowCols,
			rfNarrowRows, ns, rfStty(ctl, nterm, nt.Address)), rfPlan)
	}
}

// rfRexOwnerLua is a long-lived client that owns a block at a size: attached to the session (`rex do -s`), it takes the
// block, asks its size, and stays connected while it listens for an event (`--for`). The CLI's `api call` cannot be
// one: its client leaves when the call returns, and `-C <client>` does not make the call act as another client.
const rfRexOwnerLua = `
local a = rex.args
rex.call("session.own_block", {session_id = a.sid, block_ids = {a.bid}, mode = "take"})
rex.call("com.superlogical.terminal.resize", {session_id = a.sid, block_id = a.bid, args = {columns = a.cols, rows = a.rows}})
rex.on("block_owner_changed", function(e) end)
`

// rfRexOwner starts rfRexOwnerLua for pane at cols×rows and waits until the block's size is that and its owner is
// another than before; it returns the owner (size's owner) and the stop (by PID). The script's stderr is in the error.
func rfRexOwner(rl *rexLab, size func() (int, int, string, error), sid, pane string, cols, rows int) (string, func(), error) {
	_, _, before, _ := size()
	args, _ := json.Marshal(map[string]any{"sid": sid, "bid": pane, "cols": cols, "rows": rows})
	cmd := exec.Command(rl.bin, "-S", "unix://"+rl.sock, "--autostart=false", "do", "-s", sid, "--for", "10m", "-e", rfRexOwnerLua,
		"--args", string(args))
	var stderr strings.Builder
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = rl.env, filepath.Join(rl.root, "work"), io.Discard, &stderr
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop := func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}
	var more string
	ok := poll(10*time.Second, func() bool {
		c, r, m, err := size()
		more = m
		return err == nil && c == cols && r == rows && m != before && !strings.HasPrefix(m, "owner none")
	})
	select {
	case <-done:
		return "", nil, fmt.Errorf("the script ended: %s", firstLine(stderr.String()))
	default:
	}
	if !ok {
		stop()
		return "", nil, fmt.Errorf("no owner at %dx%d in 10 s (%s): %s", cols, rows, more, firstLine(stderr.String()))
	}
	return more, stop, nil
}

// rfRexExtra is Rex's owner path at the shell: a client standing in for the owner's desktop app (rfRexOwner at
// 100x30); obor's per-call CLI asks the narrow size while it owns the block; a second long-lived client (obor's, were it
// to hold one) takes the block at the narrow size; then it leaves and the size goes back to the desktop's (timed), and
// the desktop's leaves.
func rfRexExtra(ctl port.PaneControl, rl *rexLab, t rfTerm, pane string) func() {
	return func() {
		sid, err := rexSessionOf(rl, pane)
		if err != nil {
			report("WARN", "RF-L2", "rex: no session: "+err.Error(), rfPlan)
			return
		}
		c0, r0, _, _ := t.size()
		defer rexBlockCall(rl, pane, "com.superlogical.terminal.resize", map[string]any{"columns": c0, "rows": r0}) //nolint:errcheck
		desk, stopDesk, err := rfRexOwner(rl, t.size, sid, pane, 100, 30)
		if err != nil {
			report("WARN", "RF-L2", "rex: the desktop's stand-in owner: "+err.Error(), rfPlan)
			return
		}
		facts := []string{"the desktop's stand-in owns it at 100x30: " + desk + ", " + rfStty(ctl, t, pane)}
		if _, err := rexBlockCall(rl, pane, "com.superlogical.terminal.resize", map[string]any{"columns": rfNarrowCols, "rows": rfNarrowRows}); err != nil {
			facts = append(facts, "obor's plain CLI resize failed: "+firstLine(err.Error()))
		} else {
			time.Sleep(time.Second)
			_, s := rfSizeFact(t)
			facts = append(facts, fmt.Sprintf("obor's plain CLI resize %dx%d: size %s", rfNarrowCols, rfNarrowRows, s))
		}
		ob, stopOb, err := rfRexOwner(rl, t.size, sid, pane, rfNarrowCols, rfNarrowRows)
		if err != nil {
			facts = append(facts, "obor's long-lived owner: "+err.Error())
		} else {
			facts = append(facts, "obor's long-lived owner takes it: "+ob+", "+rfStty(ctl, t, pane))
			report("PASS", "RF-L1", "rex shell, "+rfShellLine(t, "obor's owner at the narrow size", rfNarrowCols), rfPlan)
			stopOb()
			t0 := time.Now()
			back := poll(10*time.Second, func() bool { c, _, _, _ := t.size(); return c == 100 })
			_, s := rfSizeFact(t)
			facts = append(facts, fmt.Sprintf("obor's owner gone: back to the desktop's 100 cols %v in %dms, size %s, %s", back,
				time.Since(t0).Milliseconds(), s, rfStty(ctl, t, pane)))
		}
		stopDesk()
		time.Sleep(time.Second)
		_, s := rfSizeFact(t)
		facts = append(facts, "the desktop's gone too: size "+s)
		report("PASS", "RF-L2", "rex shell, the owner path: "+strings.Join(facts, "; "), rfPlan)
	}
}

// rfHerdrExtra is herdr's other size paths at the shell: the split (rfHerdrSplit) with no client attached, then with a
// herdr client in a 100x30 pty (the owner's desktop) attached; and two clients, the desktop's and a narrow one, joining
// in each order, the pane's size with each and after each leaves.
func rfHerdrExtra(ctl port.PaneControl, l *lab, t rfTerm, pane string) func() {
	return func() {
		split := rfHerdrSplit(l, t, pane)
		narrowed := func(when string) {
			restore, how, err := split(rfNarrowCols, rfNarrowRows)
			if err != nil {
				report("WARN", "RF-L2", "herdr: the split "+when+" failed: "+err.Error(), rfPlan)
				return
			}
			time.Sleep(2 * time.Second)
			ncols, ns := rfSizeFact(t)
			report("PASS", "RF-L2", fmt.Sprintf("herdr shell, %s, narrowed by %s: size %s, %s", when, how, ns, rfStty(ctl, t, pane)), rfPlan)
			report("PASS", "RF-L1", "herdr shell, "+rfShellLine(t, "split "+when, ncols), rfPlan)
			_ = restore()
			time.Sleep(2 * time.Second)
		}
		client := func(cols, rows int) *rfViewer {
			v, err := rfView(l.env, l.root, cols, rows, l.herdr, "--session", l.session)
			if err != nil {
				report("WARN", "RF-L2", fmt.Sprintf("herdr: a %dx%d client did not start: %v", cols, rows, err), rfPlan)
				return nil
			}
			time.Sleep(3 * time.Second)
			return v
		}
		narrowed("with no client attached")
		_, before := rfSizeFact(t)
		a := client(100, 30)
		if a == nil {
			return
		}
		acols, one := rfSizeFact(t)
		one += ", " + rfStty(ctl, t, pane)
		report("PASS", "RF-L1", "herdr shell, "+rfShellLine(t, "a 100x30 client attached", acols), rfPlan)
		narrowed("with a 100x30 client attached")
		b := client(rfNarrowCols, rfNarrowRows)
		if b == nil {
			a.stop()
			return
		}
		_, two := rfSizeFact(t)
		two += ", " + rfStty(ctl, t, pane)
		b.stop()
		time.Sleep(2 * time.Second)
		_, afterB := rfSizeFact(t)
		a.stop()
		time.Sleep(2 * time.Second)
		_, afterA := rfSizeFact(t)
		report("PASS", "RF-L2", fmt.Sprintf("herdr shell, the desktop's client first: none %s; a 100x30 client %s; a %dx%d client too %s; "+
			"the narrow one gone %s; both gone %s", before, one, rfNarrowCols, rfNarrowRows, two, afterB, afterA), rfPlan)
		b = client(rfNarrowCols, rfNarrowRows)
		if b == nil {
			return
		}
		_, one = rfSizeFact(t)
		a = client(100, 30)
		if a == nil {
			b.stop()
			return
		}
		_, two = rfSizeFact(t)
		two += ", " + rfStty(ctl, t, pane)
		a.stop()
		time.Sleep(2 * time.Second)
		_, afterA = rfSizeFact(t)
		b.stop()
		time.Sleep(2 * time.Second)
		_, afterB = rfSizeFact(t)
		report("PASS", "RF-L2", fmt.Sprintf("herdr shell, the narrow client first: a %dx%d client %s; a 100x30 client too %s; the 100x30 one gone %s; "+
			"both gone %s", rfNarrowCols, rfNarrowRows, one, two, afterA, afterB), rfPlan)
	}
}

// rfSink is a stream's reader: it counts the bytes and records, keeps the decoded content's last 256 KiB, and notes when
// each awaited mark first shows in it. An NDJSON stream (herdr) is decoded per record: its base64 strings are the
// content.
type rfSink struct {
	mu             sync.Mutex
	ndjson         bool
	pending        []byte
	bytes, records int
	first          string // the first NDJSON record's shape: its fields and their kinds
	tail           []byte
	seen           map[string]time.Time
}

func (s *rfSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.bytes += len(p)
	if !s.ndjson {
		s.records++
		s.add(p, now)
		return len(p), nil
	}
	s.pending = append(s.pending, p...)
	for {
		i := bytes.IndexByte(s.pending, '\n')
		if i < 0 {
			break
		}
		line := append([]byte{}, s.pending[:i]...)
		s.pending = append([]byte{}, s.pending[i+1:]...)
		s.records++
		s.add(s.frame(line), now)
	}
	return len(p), nil
}

// frame is one NDJSON record's content: its base64 strings decoded (one level of nesting); the first record's shape is
// kept.
func (s *rfSink) frame(line []byte) []byte {
	var m map[string]any
	if json.Unmarshal(line, &m) != nil {
		if s.first == "" {
			s.first = "not JSON: " + firstLine(string(line))
		}
		return nil
	}
	var out []byte
	var shape []string
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch v := m[k].(type) {
			case string:
				if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(v) >= 8 {
					out = append(out, b...)
					shape = append(shape, prefix+k+" (base64)")
				} else {
					shape = append(shape, fmt.Sprintf("%s%s %q", prefix, k, firstLine(v)))
				}
			case map[string]any:
				walk(prefix+k+".", v)
			default:
				shape = append(shape, fmt.Sprintf("%s%s %v", prefix, k, v))
			}
		}
	}
	walk("", m)
	if s.first == "" {
		s.first = strings.Join(shape, ", ")
	}
	return out
}

func (s *rfSink) add(b []byte, now time.Time) {
	s.tail = append(s.tail, b...)
	if len(s.tail) > 256<<10 {
		s.tail = append([]byte{}, s.tail[len(s.tail)-(256<<10):]...)
	}
	for mark, t := range s.seen {
		if t.IsZero() && bytes.Contains(s.tail, []byte(mark)) {
			s.seen[mark] = now
		}
	}
}

// await starts looking for mark in what arrives from now.
func (s *rfSink) await(mark string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tail = nil
	s.seen[mark] = time.Time{}
}

// at is when mark first showed (zero: not yet).
func (s *rfSink) at(mark string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[mark]
}

// count is the bytes and records so far.
func (s *rfSink) count() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bytes, s.records
}

// rfPushShell is RF-L4 on term's pane at its shell: a watch-only stream started (t.stream), its first paint, its bytes
// over 10 quiet seconds, whether it changed the pane's size, and the latency of a line the shell prints 2 s after it
// was typed: when the stream carried it against a text read polled every 50 ms (today's styled poll runs once a
// second).
func rfPushShell(ctl port.PaneControl, t rfTerm, pane string) {
	if t.stream == nil {
		report("PASS", "RF-L4", t.name+" shell: no watch-only stream to measure: "+t.noStream, rfPlan)
		return
	}
	_, before := rfSizeFact(t)
	sink := &rfSink{ndjson: t.ndjson, seen: map[string]time.Time{}}
	stop, how, err := t.stream(sink)
	if err != nil {
		report("WARN", "RF-L4", t.name+" shell: the stream did not start: "+err.Error(), rfPlan)
		return
	}
	defer stop()
	time.Sleep(2 * time.Second)
	paint, precs := sink.count()
	time.Sleep(10 * time.Second)
	quiet, qrecs := sink.count()
	_, during := rfSizeFact(t)
	tty := rfStty(ctl, t, pane)
	const mark = "RFPUSH42"
	sink.await(mark)
	t0 := time.Now()
	if err := ctl.Write(context.Background(), pane, `sleep 2; echo RFPUSH$((40+2))`, true); err != nil {
		report("WARN", "RF-L4", t.name+" shell: the mark's line could not be typed: "+err.Error(), rfPlan)
		return
	}
	var polled time.Duration
	for time.Since(t0) < 15*time.Second {
		if s, _ := t.wrapped(); strings.Contains(s, mark) {
			polled = time.Since(t0)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	poll(5*time.Second, func() bool { return !sink.at(mark).IsZero() })
	streamed := "never"
	if at := sink.at(mark); !at.IsZero() {
		streamed = fmt.Sprintf("%dms", at.Sub(t0).Milliseconds())
	}
	first := ""
	if t.ndjson {
		sink.mu.Lock()
		first = "; its first record: " + sink.first
		sink.mu.Unlock()
	}
	report("PASS", "RF-L4", fmt.Sprintf("%s shell, %s: first paint %d bytes in %d records; quiet shell %d bytes in %d records over "+
		"10 s; size %s before, %s while it watches, %s; a line printed 2 s after typing: in the stream at %s, in a 50 ms text "+
		"poll at %dms%s", t.name, how, paint, precs, quiet-paint, qrecs-precs, before, during, tty, streamed, polled.Milliseconds(), first), rfPlan)
}

// rfPushWindow is one RF-L4 window on the agent: over d, the stream's bytes and records (nil sink: none), and today's
// poll beside it: the adapter's styled read (60 lines) once a second, the reads that changed and their bytes (what
// obor web sends: a read only when it changed).
func rfPushWindow(ctl port.PaneControl, pane string, sink *rfSink, d time.Duration) string {
	b0, r0 := 0, 0
	if sink != nil {
		b0, r0 = sink.count()
	}
	reads, changed, sent, last := 0, 0, 0, ""
	for t0 := time.Now(); time.Since(t0) < d; time.Sleep(time.Second) {
		s, _, err := ctl.Styled(context.Background(), pane, 60)
		if err != nil {
			continue
		}
		reads++
		if s != last {
			changed++
			sent += len(s)
			last = s
		}
	}
	per := float64(time.Minute) / float64(d)
	fact := fmt.Sprintf("the 1 s styled poll: %d reads, %d changed, %.0f bytes a minute sent", reads, changed, float64(sent)*per)
	if sink != nil {
		b, r := sink.count()
		fact = fmt.Sprintf("the stream: %.0f bytes in %.0f records a minute; ", float64(b-b0)*per, float64(r-r0)*per) + fact
	}
	return fact
}

// rfPushAgent is RF-L4 on the agent (TURN=1): the stream (where the terminal has one) and today's styled poll side by
// side over 20 s idle and 15 s working (a turn that runs `sleep 20`), and whether the stream changed the pane's size.
func rfPushAgent(ctl port.PaneControl, kind, term, pane string, t rfTerm, turn bool) {
	if !turn {
		return
	}
	ctx := context.Background()
	who := kind + " on " + term
	_, before := rfSizeFact(t)
	var sink *rfSink
	how := "no stream (" + t.noStream + ")"
	if t.stream != nil {
		sink = &rfSink{ndjson: t.ndjson, seen: map[string]time.Time{}}
		stop, h, err := t.stream(sink)
		if err != nil {
			report("WARN", "RF-L4", who+": the stream did not start: "+err.Error(), rfPlan)
			return
		}
		defer stop()
		how = h
		time.Sleep(2 * time.Second)
	}
	_, during := rfSizeFact(t)
	if !poll(60*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Ready() }) {
		report("WARN", "RF-L4", who+": the agent is not idle", rfPlan)
		return
	}
	idle := rfPushWindow(ctl, pane, sink, 20*time.Second)
	work := "Run the shell command `sleep 20` and wait for it to finish. Then reply with only the letters RFW followed by the result of 3+4."
	working := "the working turn did not start"
	if ok, err := ctl.Prompt(ctx, pane, work, false); err == nil && ok &&
		poll(60*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Status == "working" }) {
		working = rfPushWindow(ctl, pane, sink, 15*time.Second)
	}
	report("PASS", "RF-L4", fmt.Sprintf("%s, %s: size %s before, %s while it watches; idle 20 s: %s; working 15 s: %s", who, how,
		before, during, idle, working), rfPlan)
	poll(120*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Ready() })
}

// rfHerdrControl is herdr's control session as a size path (RF-L2): `herdr terminal session control <pane> --cols
// --rows` held open with no command sent, alone and beside a 100x30 client, the pane's size with it and after it ends.
func rfHerdrControl(ctl port.PaneControl, l *lab, t rfTerm, pane string) {
	for _, desk := range []bool{false, true} {
		when := "no client attached"
		var a *rfViewer
		if desk {
			when = "a 100x30 client attached"
			v, err := rfView(l.env, l.root, 100, 30, l.herdr, "--session", l.session)
			if err != nil {
				report("WARN", "RF-L2", "herdr: the desktop client did not start: "+err.Error(), rfPlan)
				return
			}
			a = v
			time.Sleep(3 * time.Second)
		}
		_, before := rfSizeFact(t)
		var out bytes.Buffer
		c, err := rfStart(l.env, l.root, &out, 0, 0, l.herdr, "--session", l.session, "terminal", "session", "control", pane,
			"--cols", fmt.Sprint(rfNarrowCols), "--rows", fmt.Sprint(rfNarrowRows))
		if err != nil {
			report("WARN", "RF-L2", "herdr: the control session did not start: "+err.Error(), rfPlan)
			return
		}
		time.Sleep(2 * time.Second)
		_, with := rfSizeFact(t)
		with += ", " + rfStty(ctl, t, pane)
		c.stop()
		time.Sleep(2 * time.Second)
		_, after := rfSizeFact(t)
		after += ", " + rfStty(ctl, t, pane)
		if a != nil {
			a.stop()
		}
		report("PASS", "RF-L2", fmt.Sprintf("herdr shell, %s: size %s; a control session (herdr terminal session control --cols %d --rows %d) "+
			"held open: %s; it ended: %s; it printed %d bytes", when, before, rfNarrowCols, rfNarrowRows, with, after, out.Len()), rfPlan)
	}
}

// rfPrompt is RF-L3's turn: a long paragraph on one line, a long shell command line in a code block and a table, each
// between marks the rows find.
const rfPrompt = "Reply with exactly three parts and nothing else, and run no tools. Part 1: one paragraph of about 90 words, " +
	"written as a single line with no line breaks, about why terminals wrap long lines; its first word is RFPARA and its " +
	"last word is RFPEND. Part 2: a fenced code block holding one shell command on a single line: echo RFCMD alpha beta " +
	"gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega " +
	"RFCEND. Part 3: a Markdown table with the header row | RFTAB | Wraps | Reflows | Notes | and three rows for herdr, " +
	"hc and rex, each Notes cell a sentence of about twelve words; the last row's Notes cell ends with the word RFTEND."

// rfParts are the answer's three parts and their marks.
var rfParts = []struct{ name, start, end string }{
	{"paragraph", "RFPARA", "RFPEND"}, {"command", "RFCMD", "RFCEND"}, {"table", "RFTAB", "RFTEND"},
}

// rfAnswer reads the answer in each form at cols and reports each part's rows (rfRows), whether the unwrapped read
// joined them (fewer rows) and how often the part's first mark shows (a TUI that reprints on a resize shows it twice);
// saved as <term>-<kind>-<state>-<cols>[-unwrapped].
func rfAnswer(t rfTerm, who, kind, state string, cols int) {
	w, err := t.wrapped()
	if err != nil {
		report("WARN", "RF-L3", who+", "+state+": the read failed: "+err.Error(), rfPlan)
		return
	}
	u := ""
	if t.unwrapped != nil {
		u, _ = t.unwrapped()
	}
	saved := rfSave(fmt.Sprintf("%s-%s-%s-%d", t.name, kind, state, cols), w)
	if t.unwrapped != nil {
		saved += ", " + rfSave(fmt.Sprintf("%s-%s-%s-unwrapped-%d", t.name, kind, state, cols), u)
	}
	var facts []string
	for _, p := range rfParts {
		cutFact := func(cut bool) string {
			if cut {
				return " (its start off the read: from the blank row above its end)"
			}
			return ""
		}
		rows, n, cut := rfSpan(w, p.start, p.end)
		f := fmt.Sprintf("%s: wrapped %s%s, %s shows %d times", p.name, rfRows(rows, cols), cutFact(cut), p.start, n)
		if t.unwrapped != nil {
			urows, un, ucut := rfSpan(u, p.start, p.end)
			f += fmt.Sprintf("; unwrapped %s%s (%d times)", rfRows(urows, cols), cutFact(ucut), un)
			if rows != nil && urows != nil {
				f += fmt.Sprintf(", the unwrapped rows are the wrapped rows joined: %v", strings.Join(urows, "") == strings.Join(rows, ""))
			}
		}
		facts = append(facts, f)
	}
	report("PASS", "RF-L3", fmt.Sprintf("%s, %s, %d cols: %s; saved %s", who, state, cols, strings.Join(facts, " | "), saved), rfPlan)
}

// rfAgent is RF-L3 on the idle agent of kind in pane on term (TURN=1), with a client standing in for the owner's desktop
// view attached throughout (t.desktop at rfDesk): the turn's answer read at the desktop's width, then a phone-sized
// client by the terminal's path (does the TUI redraw at the width, does its scrollback reflow), then that client gone
// (is the desktop's size back, how fast, and does the TUI redraw again).
func rfAgent(ctl port.PaneControl, kind, term, pane string, t rfTerm, turn bool) {
	ctx := context.Background()
	who := kind + " on " + term
	if !turn {
		report("SKIP", "RF-L3", who+": needs TURN=1 (a model call)", rfPlan)
		return
	}
	stopDesk, dhow, err := t.desktop(rfDeskCols, rfDeskRows)
	if err != nil {
		report("WARN", "RF-L3", who+": the desktop's stand-in did not attach: "+err.Error(), rfPlan)
		return
	}
	defer stopDesk()
	time.Sleep(3 * time.Second) // the TUI's redraw at the desktop's size
	_, dsize := rfSizeFact(t)
	report("PASS", "RF-L3", who+": the desktop's stand-in attached, "+dhow+": size "+dsize, rfPlan)
	trusted := false // Codex on herdr shows its folder-trust dialog again after the start: answered as the start does
	if !poll(90*time.Second, func() bool {
		p, err := ctl.Pane(ctx, pane)
		if s, _ := t.wrapped(); err == nil && !trusted && kind != agents.Default && p.Status == "blocked" && agents.TrustDialog(shellpane.LastLines(s, 12)) {
			trusted = true
			_ = ctl.SendKeys(ctx, pane, port.KeyEnter)
			report("PASS", "RF-L3", who+": a folder-trust dialog showed before the turn; answered with enter", rfPlan)
		}
		return err == nil && p.Ready()
	}) {
		p, _ := ctl.Pane(ctx, pane)
		s, _ := t.wrapped()
		report("WARN", "RF-L3", fmt.Sprintf("%s: the agent is not idle in 90 s (status %s); screen: %s", who, orNone(p.Status), tail(worded(s), 6)), rfPlan)
		return
	}
	if ok, err := ctl.Prompt(ctx, pane, rfPrompt, false); err != nil || !ok {
		report("WARN", "RF-L3", fmt.Sprintf("%s: the prompt: began %v, %v", who, ok, err), rfPlan)
		return
	}
	shown := func() bool {
		s, _ := t.wrapped()
		if t.unwrapped != nil {
			u, _ := t.unwrapped()
			s += u
		}
		return strings.Contains(s, "RFTEND")
	}
	if !poll(180*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Ready() && shown() }) {
		s, _ := t.wrapped()
		report("WARN", "RF-L3", who+": the answer's RFTEND did not show in 180 s; screen: "+tail(worded(s), 6), rfPlan)
		return
	}
	time.Sleep(2 * time.Second) // a TUI repaints at the turn's end
	cols, size := rfSizeFact(t)
	report("PASS", "RF-L3", who+": answered at size "+size, rfPlan)
	rfAnswer(t, who, kind, "answer", cols)
	restore, how, err := t.narrow(rfNarrowCols, rfNarrowRows)
	if err != nil {
		report("WARN", "RF-L3", who+": the narrow failed: "+err.Error(), rfPlan)
		return
	}
	time.Sleep(4 * time.Second) // the TUI's redraw after SIGWINCH
	ncols, nsize := rfSizeFact(t)
	p, _ := ctl.Pane(ctx, pane)
	report("PASS", "RF-L3", fmt.Sprintf("%s: a phone-sized client by %s: size %s, status %s", who, how, nsize, orNone(p.Status)), rfPlan)
	rfAnswer(t, who, kind, "answer", ncols)
	if err := restore(); err != nil {
		report("WARN", "RF-L3", who+": the phone-sized client's leave failed: "+err.Error(), rfPlan)
	}
	t0 := time.Now() // from the client's end: its stop's own waits are not the terminal's
	back := poll(30*time.Second, func() bool { c, _, _, _ := t.size(); return c == cols })
	took := time.Since(t0)
	time.Sleep(4 * time.Second)
	rcols, rsize := rfSizeFact(t)
	report("PASS", "RF-L3", fmt.Sprintf("%s: the phone-sized client gone, the desktop's width %d back: %v in %dms; size %s", who, cols, back,
		took.Milliseconds(), rsize), rfPlan)
	rfAnswer(t, who, kind, "answer-restored", rcols)
}
