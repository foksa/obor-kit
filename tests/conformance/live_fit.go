//go:build conformance

// FIT-L1 (FIT=1 with TERMINAL=herdr|hc|rex): obor web's Fit through obor's own adapter (port.PaneSizer, the terminal's
// Size) on the scratch tier's shell pane, alone and beside a client standing in for the owner's desktop view (a herdr
// client, an hc viewer, a Rex owner). The pane's size is read back by the shell's own
// `stty size`: before; held at fitCols×fitRows, with a long line printed then and read back as the terminal wrapped it
// (does the shell's line rewrap at that width); resized to a second width; released at the size from before (is it
// that size again). With FIT=1 a tier runs this row on its shell, then ends the kind: no agent starts.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"obor/internal/app/port"
	"obor/internal/project"
	"obor/internal/terminal"
	"obor/internal/web"
)

const fitPlan = "internal/web/fit.go (the Terminal view's Fit)"

// fitProbe: the run asks for the Fit row (FIT=1).
func fitProbe() bool { return os.Getenv("FIT") == "1" }

// fitCols, fitRows are the phone's size the row holds the pane at; fitWider the second width.
const fitCols, fitRows, fitWider = 44, 20, 60

// fitShell is FIT-L1 on term's shell pane through sz, without and then with t's desktop client attached.
func fitShell(ctl port.PaneControl, sz port.PaneSizer, st port.PaneStreamer, term string, t fitTerm, pane string) {
	fitOnce(ctl, sz, st, term, t, pane, "no client attached")
	if t.desktop == nil {
		return
	}
	stop, how, err := t.desktop(fitDeskCols, fitDeskRows)
	if err != nil {
		report("WARN", "FIT-L1", term+": the desktop client did not start: "+err.Error(), fitPlan)
		return
	}
	time.Sleep(2 * time.Second)
	fitOnce(ctl, sz, st, term, t, pane, how)
	stop()
}

// fitOnce is one Fit, resize and release of pane, beside when (the desktop's state).
func fitOnce(ctl port.PaneControl, sz port.PaneSizer, st port.PaneStreamer, term string, t fitTerm, pane, when string) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	before := fitStty(ctl, t, pane)
	var cols, rows int
	if _, err := fmt.Sscanf(before, "stty %dx%d", &cols, &rows); err != nil {
		report("FAIL", "FIT-L1", fmt.Sprintf("%s shell, %s: the size before: %s", term, when, before), fitPlan)
		return
	}
	t0 := time.Now()
	f, err := sz.Fit(ctx, pane, fitCols, fitRows)
	if err != nil {
		report("FAIL", "FIT-L1", fmt.Sprintf("%s shell, %s: Fit %dx%d: %v", term, when, fitCols, fitRows, err), fitPlan)
		return
	}
	took := time.Since(t0)
	held := fitStty(ctl, t, pane)
	wrap := fitWrap(ctl, t, pane)
	drawn, sok := fitStream(ctx, st, pane)
	rerr := f.Resize(ctx, fitWider, fitRows)
	wider := fitStty(ctl, t, pane)
	t1 := time.Now()
	lerr := f.Release(ctx, cols, rows)
	back := time.Since(t1)
	time.Sleep(time.Second) // a desktop client takes the pane back after the hold ends
	after := fitStty(ctl, t, pane)
	_, now := fitSizeFact(t)
	verdict := "PASS"
	if held != fmt.Sprintf("stty %dx%d", fitCols, fitRows) || wider != fmt.Sprintf("stty %dx%d", fitWider, fitRows) ||
		after != before || rerr != nil || lerr != nil || strings.HasPrefix(wrap, "not") || !sok {
		verdict = "FAIL"
	}
	report(verdict, "FIT-L1", fmt.Sprintf("%s shell, %s: %s before; Fit %dx%d (%s): %s, the long line %s, %s; resized to %dx%d "+
		"(err %v): %s; released at %dx%d (err %v, %s): %s, the terminal says %s", term, when, before, fitCols, fitRows,
		took.Round(time.Millisecond), held, wrap, drawn, fitWider, fitRows, rerr, wider, cols, rows, lerr,
		back.Round(time.Millisecond), after, now), fitPlan)
}

// fitWrap prints fitWrapCmd and reads it back as the terminal wrapped it: "rewrapped: N rows of at most W columns" when
// its rows break at fitCols or less, else what was read ("not …"). hc's read joins the rows it wrapped, so on hc the
// line is printed and not judged.
func fitWrap(ctl port.PaneControl, t fitTerm, pane string) string {
	if t.name == "hc" {
		return "printed (hc's read joins its soft wraps: the rewrap shows only on screen)"
	}
	if err := ctl.Write(context.Background(), pane, fitWrapCmd, true); err != nil {
		return "not printed: " + err.Error()
	}
	var span []string
	poll(10*time.Second, func() bool {
		s, _ := t.wrapped()
		span, _, _ = fitSpan(s, "rfw001", "RFW42")
		return span != nil
	})
	if span == nil {
		return "not read back in 10 s"
	}
	widest := 0
	for _, r := range span {
		widest = max(widest, len(strings.TrimRight(r, " ")))
	}
	if widest > fitCols || len(span) < len(fitWrapWant)/fitCols {
		return fmt.Sprintf("not rewrapped: %d rows, the widest %d columns", len(span), widest)
	}
	return fmt.Sprintf("rewrapped: %d rows of at most %d columns", len(span), widest)
}

// fitStream opens pane's stream as obor web's terminal view does while a Fit holds it (port.SizedStreamer's AttachAt
// at the held size where the stream draws at a size of its own, else Attach) and reads it for up to 5 s: its first
// paint's size and whether the long line is in what it drew; ok when that size is the held one.
func fitStream(ctx context.Context, st port.PaneStreamer, pane string) (string, bool) {
	var s *port.PaneStream
	var err error
	how := "Attach"
	if ss, ok := st.(port.SizedStreamer); ok {
		how = fmt.Sprintf("AttachAt %dx%d", fitCols, fitRows)
		s, err = ss.AttachAt(ctx, pane, fitCols, fitRows)
	} else {
		s, err = st.Attach(ctx, pane)
	}
	if err != nil {
		return "the stream (" + how + "): " + err.Error(), false
	}
	defer s.Close()
	var first port.Chunk
	var drew strings.Builder
	timeout := time.After(5 * time.Second)
	for !strings.Contains(drew.String(), "RFW42") {
		select {
		case c, ok := <-s.C:
			if !ok {
				return fmt.Sprintf("the stream (%s) ended: %v", how, s.Err()), false
			}
			if first.Cols == 0 && c.Cols > 0 {
				first = c
			}
			drew.Write(c.Data)
		case <-timeout:
			return fmt.Sprintf("the stream (%s): first paint %dx%d, the line not in 5 s", how, first.Cols, first.Rows),
				first.Cols == fitCols && first.Rows == fitRows
		}
	}
	return fmt.Sprintf("the stream (%s): first paint %dx%d with the line", how, first.Cols, first.Rows),
		first.Cols == fitCols && first.Rows == fitRows
}

// fitWeb is FIT_WEB=<duration> on herdr and Rex: after FIT-L1, obor web's own handlers (web.Server) serve the embedded page on
// 127.0.0.1 for that long (or until the run is interrupted), with the lab's project (web.control turned on in its
// scratch config) as the one project and its terminal view opening the scratch shell pane through obor's adapter, so
// a person or a browser driver can try Fit at a narrow width. The URL of the pane's Terminal view is written to
// FIT_WEB_ADDR (a file) and noted. At the end every pane a Fit holds gets its size back (ReleaseFits).
func fitWeb(name, root string, sz port.PaneSizer, st port.PaneStreamer, ctl port.PaneControl, pane string) {
	d, err := time.ParseDuration(os.Getenv("FIT_WEB"))
	if err != nil {
		return
	}
	term, _ := terminal.Of(name)
	path := project.ConfigFile(root)
	b, err := os.ReadFile(path)
	var c map[string]any
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		report("WARN", "FIT-WEB", "the lab's config: "+fmt.Sprint(err), fitPlan)
		return
	}
	c["web"] = map[string]any{"control": "on"}
	b, _ = json.Marshal(c)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		report("WARN", "FIT-WEB", "the lab's config: "+err.Error(), fitPlan)
		return
	}
	s := &web.Server{
		Projects: func() []project.Project { return []project.Project{{Name: "conf", Root: root}} },
		Term: func(ctx context.Context, _, _ string) (web.TermPane, error) {
			stream, err := st.Attach(ctx, pane)
			if err != nil {
				return web.TermPane{}, err
			}
			tp := web.TermPane{Pane: pane, Stream: stream, Control: ctl, Size: sz, Fit: term.Fit}
			if ss, ok := st.(port.SizedStreamer); ok {
				tp.AttachAt = func(ctx context.Context, cols, rows int) (*port.PaneStream, error) {
					return ss.AttachAt(ctx, pane, cols, rows)
				}
			}
			return tp, nil
		},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		report("WARN", "FIT-WEB", err.Error(), fitPlan)
		return
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	url := fmt.Sprintf("http://%s/#/a/conf/cf-l-01/term", ln.Addr())
	if f := os.Getenv("FIT_WEB_ADDR"); f != "" {
		_ = os.WriteFile(f, []byte(url+"\n"), 0o644)
	}
	out.note("FIT-WEB: " + url + " for " + d.String())
	go func() { _ = srv.Serve(ln) }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	select {
	case <-time.After(d):
	case <-sig:
	}
	_ = srv.Close()
	if err := s.ReleaseFits(); err != nil {
		report("FAIL", "FIT-WEB", "the release at the end: "+err.Error(), fitPlan)
		return
	}
	report("PASS", "FIT-WEB", "served "+url+"; every Fit released at the end", fitPlan)
}

// fitTerm is one terminal's screen read, size and desktop client for a pane: what FIT-L1 reads a Fit's effect back by.
type fitTerm struct {
	name string
	// wrapped is the text as the terminal draws it, its soft wraps as row breaks (herdr recent, hc terminal.read of the
	// screen, Rex format trimmed).
	wrapped func() (string, error)
	// size is the pane's size as the terminal reports it, and any more it says (Rex: the owner, each client's size).
	size func() (cols, rows int, more string, err error)
	// desktop attaches a client standing in for the owner's desktop view at cols×rows, held until stop.
	desktop func(cols, rows int) (stop func(), how string, err error)
}

// fitDeskCols, fitDeskRows is the size of the client standing in for the owner's desktop view.
const fitDeskCols, fitDeskRows = 100, 40

// fitHerdr is herdr's pane: a recent text read, its size from its rect in pane.layout (the pty is one column narrower
// than an unsplit pane's rect), and a desktop by a herdr client in a pty of that size (the last client to attach sets
// the size).
func fitHerdr(l *lab, pane string) fitTerm {
	wrapped := func() (string, error) {
		r, err := l.call("pane.read", map[string]any{"pane_id": pane, "source": "recent", "lines": 200, "strip_ansi": true}, 10*time.Second)
		if err != nil {
			return "", err
		}
		var text string
		if !get(r, "read.text", &text) {
			return "", fmt.Errorf("pane.read: no read.text")
		}
		return text, nil
	}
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
		for _, p := range snap.Panes { // the pty is one column narrower than the pane's rect
			if p.PaneID == pane {
				more := fmt.Sprintf("rect %dx%d, area %dx%d, %d panes", p.Rect.Width, p.Rect.Height, snap.Area.Width,
					snap.Area.Height, len(snap.Panes))
				return p.Rect.Width - 1, p.Rect.Height, more, nil
			}
		}
		return 0, 0, "", fmt.Errorf("pane.layout: %s not in %s", pane, firstLine(string(r)))
	}
	desktop := func(cols, rows int) (func(), string, error) {
		v, err := fitView(l.env, l.root, cols, rows, l.herdr, "--session", l.session)
		if err != nil {
			return nil, "", err
		}
		poll(10*time.Second, func() bool { c, _, _, _ := size(); return c <= cols })
		return v.stop, fmt.Sprintf("a herdr client in a %dx%d pty", cols, rows), nil
	}
	return fitTerm{name: "herdr", wrapped: wrapped, size: size, desktop: desktop}
}

// fitHC is hc's terminal: its one text read (the screen), its size in terminal.get, and a desktop by a viewer of that
// size (`hc attach` in a pty of it), detached to restore.
func fitHC(hl *hcLab, pane string) fitTerm {
	wrapped := func() (string, error) {
		r, err := hl.call("terminal.read", map[string]any{"terminal": pane, "lines": 0})
		if err != nil {
			return "", err
		}
		var text string
		if !get(r, "text", &text) {
			return "", fmt.Errorf("terminal.read: no text")
		}
		return text, nil
	}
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
	desktop := func(cols, rows int) (func(), string, error) {
		v, err := fitView(hl.env, filepath.Join(hl.root, "work"), cols, rows, hl.hc, "attach", pane)
		if err != nil {
			return nil, "", err
		}
		poll(10*time.Second, func() bool { c, _, _, _ := size(); return c == cols })
		return v.stop, fmt.Sprintf("hc attach in a %dx%d pty", cols, rows), nil
	}
	return fitTerm{name: "hc", wrapped: wrapped, size: size, desktop: desktop}
}

// fitRex is Rex's block: its format text trimmed without unwrap, the terminal's size method, and a desktop by a
// long-lived owner at that size (a Lua script), resized back to restore.
func fitRex(rl *rexLab, pane string) fitTerm {
	wrapped := func() (string, error) {
		o, err := fitBlockCall(rl, pane, "com.superlogical.terminal.format", map[string]any{"format": "text", "trim": true, "unwrap": false})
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
	size := func() (int, int, string, error) {
		o, err := fitBlockCall(rl, pane, "com.superlogical.terminal.size", map[string]any{})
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
			owner = fitShort(*s.Owner)
		}
		var want []string
		for _, d := range s.Desired {
			c := "?"
			if d.ClientID != nil {
				c = fitShort(*d.ClientID)
			}
			want = append(want, fmt.Sprintf("%s %dx%d", c, d.Columns, d.Rows))
		}
		return s.Columns, s.Rows, fmt.Sprintf("owner %s, desired [%s]", owner, strings.Join(want, ", ")), nil
	}
	// desktop is a long-lived owner at the size (fitRexOwner): obor's per-call CLI resize is dropped while another
	// client owns the block. Its stop stops the owner; with no other client in line the size stays, so the stop then
	// resizes back by a CLI call (no owner: it applies at once).
	desktop := func(cols, rows int) (func(), string, error) {
		c0, r0, _, err := size()
		if err != nil {
			return nil, "", err
		}
		sid, err := fitSessionOf(rl, pane)
		if err != nil {
			return nil, "", err
		}
		owner, stop, err := fitRexOwner(rl, size, sid, pane, cols, rows)
		if err != nil {
			return nil, "", err
		}
		return func() {
			stop()
			if poll(3*time.Second, func() bool { c, _, _, _ := size(); return c == c0 }) {
				return
			}
			_, _ = fitBlockCall(rl, pane, "com.superlogical.terminal.resize", map[string]any{"columns": c0, "rows": r0})
		}, fmt.Sprintf("a long-lived client taking the block at %dx%d (%s)", cols, rows, owner), nil
	}
	return fitTerm{name: "rex", wrapped: wrapped, size: size, desktop: desktop}
}

// fitViewer is a client of its own size: a program in a pty sized cols×rows (macOS script), its stdin a pipe held open.
type fitViewer struct {
	cmd *exec.Cmd
	in  *os.File
}

// fitView starts argv in a pty of cols×rows.
func fitView(env []string, dir string, cols, rows int, argv ...string) (*fitViewer, error) {
	return fitStart(env, dir, io.Discard, cols, rows, argv...)
}

// fitStart starts argv, its stdin a pipe held open and its stdout to out: in a pty of cols×rows, or with no pty when
// cols is 0.
func fitStart(env []string, dir string, out io.Writer, cols, rows int, argv ...string) (*fitViewer, error) {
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
	return &fitViewer{cmd: cmd, in: w}, nil
}

// stop ends the viewer: hc's detach key (ctrl+\), then its stdin closed, then SIGTERM and SIGKILL to its process group.
func (v *fitViewer) stop() {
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

// fitSttySeq numbers the stty reads so each one's answer is told from the last.
var fitSttySeq int

// fitStty is the size the pane's shell sees: `stty size` typed at it, read back from t's wrapped read.
func fitStty(ctl port.PaneControl, t fitTerm, pane string) string {
	fitSttySeq++
	mark := fmt.Sprintf("RFSZ%d-", fitSttySeq)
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

// fitSizeFact is t's size as one fact.
func fitSizeFact(t fitTerm) (int, string) {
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

// fitWrapCmd prints fitWrapWant: 40 words of 6 letters and the mark, one line of 284 characters, wider than any pane.
const fitWrapCmd = `for i in $(seq 1 40); do printf 'rfw%03d ' $i; done; echo RFW$((40+2))`

var fitWrapWant = func() string {
	var b strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "rfw%03d ", i)
	}
	return b.String() + "RFW42"
}()

// fitSpan is the rows of text from the last row holding start through the first row after it holding end (nil: none),
// and how many rows hold start. A text whose start is off the read (a TUI that keeps no scrollback scrolled it away)
// but holds end gives the rows from the blank row above end, cut true.
func fitSpan(text, start, end string) (span []string, n int, cut bool) {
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

// fitSessionOf is the session that holds block pane (target.resolve).
func fitSessionOf(rl *rexLab, pane string) (string, error) {
	q, _ := json.Marshal(map[string]any{"kinds": []string{"block"}, "queries": []string{pane}})
	o, err := rl.rex("api", "call", "target.resolve", string(q))
	if err != nil {
		return "", err
	}
	var r struct {
		Results []struct {
			Target *struct {
				SessionID string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(o), &r) != nil || len(r.Results) != 1 || r.Results[0].Target == nil {
		return "", fmt.Errorf("target.resolve: no session for %s", pane)
	}
	return r.Results[0].Target.SessionID, nil
}

// fitBlockCall is one block method on pane with args, its answer as the CLI printed it; pre are rex's flags before
// `api call` (a client to act as: -C <id>).
func fitBlockCall(rl *rexLab, pane, method string, args map[string]any, pre ...string) (string, error) {
	sid, err := fitSessionOf(rl, pane)
	if err != nil {
		return "", err
	}
	p, _ := json.Marshal(map[string]any{"session_id": sid, "block_id": pane, "args": args})
	return rl.rex(append(pre, "api", "call", method, string(p))...)
}

// fitShort is an id's last 8 characters (Rex's client ids are long).
func fitShort(id string) string {
	if len(id) > 8 {
		return "…" + id[len(id)-8:]
	}
	return id
}

// fitRexOwnerLua is a long-lived client that owns a block at a size: attached to the session (`rex do -s`), it takes the
// block, asks its size, and stays connected while it listens for an event (`--for`). The CLI's `api call` cannot be
// one: its client leaves when the call returns, and `-C <client>` does not make the call act as another client.
const fitRexOwnerLua = `
local a = rex.args
rex.call("session.own_block", {session_id = a.sid, block_ids = {a.bid}, mode = "take"})
rex.call("com.superlogical.terminal.resize", {session_id = a.sid, block_id = a.bid, args = {columns = a.cols, rows = a.rows}})
rex.on("block_owner_changed", function(e) end)
`

// fitRexOwner starts fitRexOwnerLua for pane at cols×rows and waits until the block's size is that and its owner is
// another than before; it returns the owner (size's owner) and the stop (by PID). The script's stderr is in the error.
func fitRexOwner(rl *rexLab, size func() (int, int, string, error), sid, pane string, cols, rows int) (string, func(), error) {
	_, _, before, _ := size()
	args, _ := json.Marshal(map[string]any{"sid": sid, "bid": pane, "cols": cols, "rows": rows})
	cmd := exec.Command(rl.bin, "-S", "unix://"+rl.sock, "--autostart=false", "do", "-s", sid, "--for", "10m", "-e", fitRexOwnerLua,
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
