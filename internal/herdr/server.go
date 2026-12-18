package herdr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"obor/internal/project"
	"obor/internal/terminal"
)

// server.go: serve's start of a herdr server that does not run. The server is the owner's, not serve's: it gets a
// session and process group of its own and none of serve's files, so serve's end (a restart, launchd ending its job)
// leaves it and its panes running, and obor never stops or restarts one. The facts about herdr's server are the
// conformance rows H-L15 to H-L18 (tests/conformance/live_server.go).

const (
	// StartGrace is how long a server that this serve has seen running must be gone before serve starts one. Whoever
	// stopped it may be about to start it themselves: an update replaces the binary, stops the server and has the user's
	// client start the new one. 30 s is above such a hand-over and short beside the owner's note at 5 minutes.
	StartGrace = 30 * time.Second
	// listenBound bounds the wait for a started server's socket, and for another serve's start.
	listenBound = 20 * time.Second
	// startRetry is the wait after a first failed start; it doubles up to startRetryMax.
	startRetry    = 30 * time.Second
	startRetryMax = 5 * time.Minute
)

// Server is serve's hold on herdr's server (Panes.Server): each subscribe first starts one when none runs. Its state is
// the subscribing goroutine's.
type Server struct {
	Environ []string // serve's own environment (os.Environ())
	Home    string   // the user's home directory ("": os.UserHomeDir)
	Now     func() time.Time
	// Start starts herdr with args and env; ended gives the reason once the process has ended (nil: herdr on PATH, spawn).
	Start func(home, path string, args, env []string) (ended <-chan string, err error)

	seen    bool          // a server ran in this serve's life: StartGrace applies
	gone    time.Time     // when it was first found not running (zero: it ran at the last look)
	failure string        // why the last start failed ("": none failed since a server ran)
	wait    time.Duration // the wait after that failure
	next    time.Time     // no start before it
	ended   <-chan string // the last start's process (nil: none, or its end was read)
}

// ready makes sure a server listens on path, starting one when none does. A server that listens, or a dial that fails
// in any other way than "nobody listens" (a busy server's timeout), starts nothing: the subscribe's own answer counts.
func (s *Server) ready(ctx context.Context, path string) error {
	err := listens(ctx, path)
	if err == nil {
		s.runs()
		return nil
	}
	if !nobody(err) {
		return nil
	}
	now := s.now()
	if s.gone.IsZero() {
		s.gone = now
	}
	if s.seen && now.Sub(s.gone) < StartGrace {
		return &Error{Kind: Unavailable, Op: "ping", Msg: fmt.Sprintf("%v (obor starts it once it is gone for %s)", err, StartGrace)}
	}
	if now.Before(s.next) {
		return s.down(err)
	}
	if why := s.start(ctx, path); why != "" {
		s.failure = why
		s.wait = min(max(2*s.wait, startRetry), startRetryMax)
		s.next = s.now().Add(s.wait)
	}
	if err := listens(ctx, path); err != nil {
		return s.down(err)
	}
	s.runs()
	return nil
}

// runs notes that a server listens: the failures and the time without one are over.
func (s *Server) runs() {
	s.seen, s.gone, s.failure, s.wait, s.next = true, time.Time{}, "", 0, time.Time{}
}

func (s *Server) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// down is the subscribe's error while no server listens, with the last failed start's reason (Error.StartFailure).
func (s *Server) down(err error) error {
	e := &Error{Kind: Unavailable, Op: "ping", Msg: err.Error(), start: s.failure}
	if s.failure != "" {
		e.Op, e.Msg = "server", "obor could not start it: "+s.failure
	}
	return e
}

// start starts a server on path and waits until it listens; why it failed ("": it listens, another serve is starting
// one, or ctx ended). The lock beside the socket lets one serve of the machine start at a time, and the one that waited
// for it finds the server of the one before.
func (s *Server) start(ctx context.Context, path string) (why string) {
	home := s.Home
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return err.Error()
		}
	}
	args, err := serverArgs(home, path)
	if err != nil {
		return err.Error()
	}
	lock := project.NewLock(filepath.Join(filepath.Dir(path), "obor-start.lock"))
	lock.Output = io.Discard
	if err := lock.Wait(ctx, listenBound); err != nil {
		if errors.Is(err, project.ErrLockTimeout) || ctx.Err() != nil {
			return ""
		}
		return err.Error()
	}
	defer lock.Unlock()
	if err := listens(ctx, path); !nobody(err) {
		return ""
	}
	select {
	case <-s.ended: // the last started server has ended since
		s.ended = nil
	default:
	}
	if s.ended == nil { // else that process still runs and does not listen: wait for it, never a second one beside it
		run := s.Start
		if run == nil {
			run = spawn
		}
		if s.ended, err = run(home, path, args, scrub(s.Environ)); err != nil {
			s.ended = nil
			return err.Error()
		}
	}
	bound := time.NewTimer(listenBound)
	defer bound.Stop()
	look := time.NewTicker(50 * time.Millisecond)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return ""
		case why := <-s.ended:
			s.ended = nil
			if listens(ctx, path) == nil { // another server took the socket first
				return ""
			}
			return why
		case <-bound.C:
			return fmt.Sprintf("herdr server does not listen on %s after %s", path, listenBound)
		case <-look.C:
			if listens(ctx, path) == nil {
				return ""
			}
		}
	}
}

// serverArgs is the herdr command line of the server whose socket is path: the default session's, or a named one's
// (~/.config/herdr/sessions/<name>/herdr.sock). Any other path is refused: it names no session, so
// obor cannot tell whose state (session.json) a server on it would load and save.
func serverArgs(home, path string) ([]string, error) {
	dir := filepath.Join(home, ".config", "herdr")
	if path == filepath.Join(dir, "herdr.sock") {
		return []string{"server"}, nil
	}
	if at := filepath.Dir(path); filepath.Base(path) == "herdr.sock" && filepath.Dir(at) == filepath.Join(dir, "sessions") {
		return []string{"--session", filepath.Base(at), "server"}, nil
	}
	return nil, fmt.Errorf("%s is the socket of no herdr session", path)
}

// scrub is environ (NAME=VALUE entries) without the names a server must not hand to its panes: other terminals', obor's
// and a Claude session's (project.ForeignIdentity), and herdr's own (a pane's, or another session's: serverArgs names
// the session) but for the config file's.
func scrub(environ []string) []string {
	var out []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if project.ForeignIdentity(terminal.Herdr.Name, name) ||
			strings.HasPrefix(name, "HERDR_") && name != "HERDR_CONFIG_PATH" {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// listens is nil when a process accepts connections on the socket at path, else the dial's error.
func listens(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return err
	}
	return c.Close()
}

// nobody is whether the dial error err says that no process has the socket: no file, or one a dead server left.
func nobody(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

// spawn starts herdr on PATH in its own session and process group, in home, its input empty and its output appended to
// the server's own log beside the socket at path. No context ends it.
func spawn(home, path string, args, env []string) (<-chan string, error) {
	bin, err := exec.LookPath("herdr")
	if err != nil {
		return nil, err
	}
	logPath := filepath.Join(filepath.Dir(path), "herdr-server.log")
	out, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	var from int64
	if fi, err := out.Stat(); err == nil {
		from = fi.Size()
	}
	cmd := exec.Command(bin, args...)
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = env, home, out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ended := make(chan string, 1)
	go func() { // reaps it while this serve lives
		_ = cmd.Wait()
		ended <- fmt.Sprintf("herdr server ended (%s)%s", cmd.ProcessState, saidError(logPath, from))
	}()
	return ended, nil
}

// saidError is the last "error: …" line the log at path got after from, as ": <message>" ("": none). Its other lines
// carry their time, which would make each failed start's reason a new one.
func saidError(path string, from int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.NewSectionReader(f, from, 1<<16))
	said := ""
	for _, l := range strings.Split(string(b), "\n") {
		if msg, ok := strings.CutPrefix(strings.TrimSpace(l), "error: "); ok {
			said = ": " + msg
		}
	}
	return said
}
