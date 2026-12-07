//go:build conformance

// FIT-L1 (FIT=1 with TERMINAL=herdr|hc|rex): obor web's Fit through obor's own adapter (port.PaneSizer, the terminal's
// Size) on the scratch tier's shell pane, alone and beside a client standing in for the owner's desktop view (the
// reflow rows' desktop: a herdr client, an hc viewer, a Rex owner). The pane's size is read back by the shell's own
// `stty size`: before; held at fitCols×fitRows, with a long line printed then and read back as the terminal wrapped it
// (does the shell's line rewrap at that width); resized to a second width; released at the size from before (is it
// that size again). With FIT=1 a tier runs this row on its shell, then ends the kind: no agent starts.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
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
func fitShell(ctl port.PaneControl, sz port.PaneSizer, st port.PaneStreamer, term string, t rfTerm, pane string) {
	fitOnce(ctl, sz, st, term, t, pane, "no client attached")
	if t.desktop == nil {
		return
	}
	stop, how, err := t.desktop(rfDeskCols, rfDeskRows)
	if err != nil {
		report("WARN", "FIT-L1", term+": the desktop client did not start: "+err.Error(), fitPlan)
		return
	}
	time.Sleep(2 * time.Second)
	fitOnce(ctl, sz, st, term, t, pane, how)
	stop()
}

// fitOnce is one Fit, resize and release of pane, beside when (the desktop's state).
func fitOnce(ctl port.PaneControl, sz port.PaneSizer, st port.PaneStreamer, term string, t rfTerm, pane, when string) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	before := rfStty(ctl, t, pane)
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
	held := rfStty(ctl, t, pane)
	wrap := fitWrap(ctl, t, pane)
	drawn, sok := fitStream(ctx, st, pane)
	rerr := f.Resize(ctx, fitWider, fitRows)
	wider := rfStty(ctl, t, pane)
	t1 := time.Now()
	lerr := f.Release(ctx, cols, rows)
	back := time.Since(t1)
	time.Sleep(time.Second) // a desktop client takes the pane back after the hold ends
	after := rfStty(ctl, t, pane)
	_, now := rfSizeFact(t)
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

// fitWrap prints rfWrapCmd and reads it back as the terminal wrapped it: "rewrapped: N rows of at most W columns" when
// its rows break at fitCols or less, else what was read ("not …"). hc's read joins the rows it wrapped (the reflow
// rows' RF-L1), so on hc the line is printed and not judged.
func fitWrap(ctl port.PaneControl, t rfTerm, pane string) string {
	if t.name == "hc" {
		return "printed (hc's read joins its soft wraps: the rewrap shows only on screen)"
	}
	if err := ctl.Write(context.Background(), pane, rfWrapCmd, true); err != nil {
		return "not printed: " + err.Error()
	}
	var span []string
	poll(10*time.Second, func() bool {
		s, _ := t.wrapped()
		span, _, _ = rfSpan(s, "rfw001", "RFW42")
		return span != nil
	})
	if span == nil {
		return "not read back in 10 s"
	}
	widest := 0
	for _, r := range span {
		widest = max(widest, len(strings.TrimRight(r, " ")))
	}
	if widest > fitCols || len(span) < len(rfWrapWant)/fitCols {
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
