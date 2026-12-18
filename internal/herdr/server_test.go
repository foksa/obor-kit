package herdr_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
)

// startRig is serve's subscribe to a fake herdr that is down, its socket the default session's of a home of the test's;
// each start is recorded, and brings the fake up unless fail says why it ends.
type startRig struct {
	t      *testing.T
	srv    *herdrtest.Server
	p      herdr.Panes
	now    time.Time
	starts [][]string // each start's args
	fail   string
	ended  chan string // the last start's process
}

// die ends the server, and the process of the last start with it.
func (r *startRig) die() {
	r.srv.Die()
	if r.ended != nil {
		r.ended <- "herdr server ended (exit status 0)"
		r.ended = nil
	}
}

func newStartRig(t *testing.T) *startRig {
	t.Helper()
	home, err := os.MkdirTemp("", "h") // short: a unix socket's path is bounded
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	r := &startRig{t: t, srv: herdrtest.Serve(t, fixture()), now: time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)}
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(r.srv.Path), filepath.Join(home, ".config", "herdr")); err != nil {
		t.Fatal(err)
	}
	r.srv.Die()
	r.p = herdr.Panes{S: &herdr.Socket{Path: filepath.Join(home, ".config", "herdr", "herdr.sock")},
		Server: &herdr.Server{Home: home, Now: func() time.Time { return r.now },
			Start: func(_, _ string, args, _ []string) (<-chan string, error) {
				r.starts = append(r.starts, args)
				ended := make(chan string, 1)
				if r.fail != "" {
					ended <- r.fail
				} else {
					r.srv.Revive(t)
					r.ended = ended
				}
				return ended, nil
			}}}
	return r
}

// subscribe is one subscribe, its stream closed again, and checks the starts made so far.
func (r *startRig) subscribe(when string, starts int) error {
	r.t.Helper()
	st, err := r.p.Subscribe(ctx)
	if err == nil {
		st.Close()
	}
	if len(r.starts) != starts {
		r.t.Fatalf("%s: %d starts (%q), want %d", when, len(r.starts), r.starts, starts)
	}
	return err
}

// No server at serve's start: one start, then subscribed. A server that runs: no start. One that serve has seen running
// and is gone is started only after StartGrace, and not when it is back before.
func TestSubscribeStartsServer(t *testing.T) {
	t.Parallel()
	r := newStartRig(t)
	if err := r.subscribe("none running", 1); err != nil {
		t.Fatalf("subscribe after the start: %v", err)
	}
	if !slices.Equal(r.starts[0], []string{"server"}) {
		t.Errorf("herdr %q, want herdr server", r.starts[0])
	}
	gone := func(when string, starts int) {
		t.Helper()
		if err := r.subscribe(when, starts); !port.NotRunning(err) || port.StartFailure(err) != "" {
			t.Errorf("%s: %v, want not running and no failed start", when, err)
		}
	}
	r.die()
	gone("the server serve started, just gone", 1)
	r.now = r.now.Add(herdr.StartGrace - time.Second)
	gone("a second before the grace ends", 1)
	r.srv.Revive(t) // its owner started it
	for _, when := range []string{"back before the grace ended", "running"} {
		if err := r.subscribe(when, 1); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
	}
	r.die()
	r.now = r.now.Add(time.Hour)
	gone("gone again: a new grace", 1)
	r.now = r.now.Add(herdr.StartGrace)
	if err := r.subscribe("the grace over", 2); err != nil {
		t.Errorf("subscribe after the second start: %v", err)
	}
}

// A start that fails reads as not running with its reason, the same at every subscribe until the next start, 30 s later,
// then 60 s; a server that runs ends it.
func TestSubscribeBacksOffFailedStarts(t *testing.T) {
	t.Parallel()
	r := newStartRig(t)
	r.fail = "herdr server ended (exit status 1): no"
	failed := func(when string, starts int) {
		t.Helper()
		if err := r.subscribe(when, starts); !port.NotRunning(err) || port.StartFailure(err) != r.fail {
			t.Errorf("%s: %v (start failure %q), want not running with %q", when, err, port.StartFailure(err), r.fail)
		}
	}
	failed("the first", 1)
	failed("at once again", 1)
	r.now = r.now.Add(29 * time.Second)
	failed("29s later", 1)
	r.now = r.now.Add(time.Second)
	failed("30s later", 2)
	r.now = r.now.Add(59 * time.Second)
	failed("59s after the second", 2)
	r.now = r.now.Add(time.Second)
	failed("60s after the second", 3)
	for range 8 { // the wait's cap: a start at least every 5 minutes
		n := len(r.starts)
		r.now = r.now.Add(5 * time.Minute)
		failed("5m later", n+1)
	}
	r.srv.Revive(t)
	if err := r.subscribe("running", len(r.starts)); err != nil {
		t.Errorf("subscribe to a server that runs: %v", err)
	}
}

// Without Server (every command but serve) a subscribe only dials.
func TestSubscribeWithoutServerStartsNothing(t *testing.T) {
	t.Parallel()
	r := newStartRig(t)
	p := herdr.Panes{S: r.p.S}
	if _, err := p.Subscribe(ctx); !port.NotRunning(err) || len(r.starts) != 0 {
		t.Errorf("subscribe: %v, %d starts; want not running and none", err, len(r.starts))
	}
}

// The server's command line names the session whose socket it is; a socket of no session is refused.
func TestServerArgs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ path, want string }{
		{"/h/.config/herdr/herdr.sock", "server"},
		{"/h/.config/herdr/sessions/work/herdr.sock", "--session work server"},
		{"/tmp/x/herdr.sock", ""},
		{"/h/.config/herdr/sessions/work/other.sock", ""},
		{"/other/.config/herdr/herdr.sock", ""},
	} {
		args, err := herdr.ServerArgs("/h", c.path)
		if got := strings.Join(args, " "); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s: %q, %v; want %q", c.path, got, err, c.want)
		}
	}
}

// The server's environment is serve's without any terminal's, obor's or a Claude session's identity; herdr's config
// file name stays.
func TestServerEnv(t *testing.T) {
	t.Parallel()
	got := herdr.ScrubEnv([]string{"PATH=/usr/bin", "HOME=/h", "SSH_AUTH_SOCK=/s", "HERDR_CONFIG_PATH=/c", "HERDR_PANE_ID=w1:p2",
		"HERDR_SOCKET_PATH=/x", "HERDR_SESSION=x", "OBOR_ROLE=lead", "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=s",
		"HC_TERMINAL_ID=t3", "REX_BLOCK=block:1"})
	if want := []string{"PATH=/usr/bin", "HOME=/h", "SSH_AUTH_SOCK=/s", "HERDR_CONFIG_PATH=/c"}; !slices.Equal(got, want) {
		t.Errorf("env %q\nwant %q", got, want)
	}
}
