package herdr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/app/port"
	"obor/internal/project"
)

var _ port.PaneSizer = (*Socket)(nil)

// Fit holds the pane at cols×rows (port.PaneSizer): `herdr terminal session control <pane> --cols --rows` (the CLI
// reference: a writable stream of the pane; one controller at a time, --takeover replaces it), held open with nothing
// sent on its stdin, its frames read and dropped. herdr has no socket call that sizes a pane (pane.resize and
// layout.set_split_ratio move a split's border, which resizes its neighbour); the control session sizes the pane's pty
// alone and leaves the layout as it is, so the owner's herdr window keeps its layout and shows the pane's program at
// the held size inside the pane's box (docs/research/console-probes-reflow.md). Fit returns once the session's first
// frame came; a pane another controller holds is refused with herdr's line. Resize takes over with a session of the
// new size, then ends the old one; Release takes over at the given size, then ends the session: an attached herdr
// client then sizes the pane again, and with none attached the pane keeps the given size.
func (s *Socket) Fit(ctx context.Context, pane string, cols, rows int) (port.PaneFit, error) {
	if _, _, err := s.paneSize(ctx, pane); err != nil {
		return nil, err
	}
	f := &controlFit{s: s, pane: pane}
	if err := f.take(ctx, cols, rows, false); err != nil {
		return nil, err
	}
	return f, nil
}

// controlFit is one pane's held control session; stop ends it.
type controlFit struct {
	s    *Socket
	pane string
	mu   sync.Mutex
	stop context.CancelFunc
}

// take starts a control session of cols×rows (takeover: replacing the one holding the pane), waits within ctx for its
// first frame, then ends the session it replaces.
func (f *controlFit) take(ctx context.Context, cols, rows int, takeover bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	sctx, stop := context.WithCancel(context.Background())
	src, err := f.s.control(sctx, f.pane, cols, rows, takeover)
	if err != nil {
		stop()
		return err
	}
	first := make(chan error, 1)
	go func() {
		r := bufio.NewReaderSize(src, 1<<20)
		seen := false
		for {
			line, err := r.ReadBytes('\n')
			if !seen {
				var fr frame
				_ = json.Unmarshal(bytes.TrimSpace(line), &fr)
				switch {
				case fr.Type == "terminal.frame":
					seen = true
					first <- nil
				case fr.Type == "terminal.closed":
					first <- &Error{Kind: Unavailable, Op: "terminal session control", Msg: "herdr closed the session"}
					return
				case err != nil:
					first <- controlEnded(src)
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case err := <-first:
		if err != nil {
			stop()
			return err
		}
	case <-ctx.Done():
		stop()
		return &Error{Kind: Unavailable, Op: "terminal session control", Msg: "no frame before " + ctx.Err().Error()}
	}
	if f.stop != nil {
		f.stop()
	}
	f.stop = stop
	return nil
}

// controlEnded is a session that ended before its first frame: its stderr's line (a pane herdr does not know
// NotFound).
func controlEnded(src io.Reader) error {
	msg := "the control session ended"
	if c, ok := src.(interface{ Stderr() string }); ok {
		if l := project.FirstLine(strings.TrimSpace(c.Stderr())); l != "" {
			msg += ": " + l
		}
	}
	if strings.Contains(msg, "not found") {
		return &Error{Kind: NotFound, Op: "terminal session control", Msg: msg}
	}
	return &Error{Kind: Unavailable, Op: "terminal session control", Msg: msg}
}

// Resize holds the pane at cols×rows: a session of that size takes over from the one holding it.
func (f *controlFit) Resize(ctx context.Context, cols, rows int) error {
	return f.take(ctx, cols, rows, true)
}

// Release takes over at cols×rows, then ends the session (Fit).
func (f *controlFit) Release(ctx context.Context, cols, rows int) error {
	err := f.take(ctx, cols, rows, true)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	return err
}

// control is a control session's output: s.Control's when set (a test's records), else `herdr terminal session control
// <pane> --cols <cols> --rows <rows> [--takeover]` run against the socket's server with its stdin held open, ended
// (SIGTERM) with ctx. The pane goes first, as for the observer.
func (s *Socket) control(ctx context.Context, pane string, cols, rows int, takeover bool) (io.Reader, error) {
	if s.Control != nil {
		return s.Control(ctx, pane, cols, rows, takeover)
	}
	bin, err := exec.LookPath("herdr")
	if err != nil {
		return nil, &Error{Kind: Unavailable, Op: "terminal session control", Msg: "herdr is not on PATH"}
	}
	args := []string{"terminal", "session", "control", pane, "--cols", strconv.Itoa(cols), "--rows", strconv.Itoa(rows)}
	if takeover {
		args = append(args, "--takeover")
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "HERDR_SOCKET_PATH="+s.Path)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	out := &observer{}
	cmd.Stderr = &out.stderr
	if _, err := cmd.StdinPipe(); err != nil { // held open until the process is waited for: nothing is sent
		return nil, &Error{Kind: Unavailable, Op: "terminal session control", Msg: err.Error()}
	}
	pr, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &Error{Kind: Unavailable, Op: "terminal session control", Msg: err.Error()}
	}
	if err := cmd.Start(); err != nil {
		return nil, &Error{Kind: Unavailable, Op: "terminal session control", Msg: "herdr did not start: " + err.Error()}
	}
	out.r, out.wait = pr, cmd.Wait
	return out, nil
}
