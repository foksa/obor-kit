package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/hc"
	"obor/internal/herdr"
	"obor/internal/osnotify"
	"obor/internal/project"
	terminals "obor/internal/terminal"
	"obor/internal/testkit"
	"obor/internal/web"
)

// obor web's Tailscale name is read again until Tailscale answers: a lookup that fails twice and then succeeds sets
// the name once, and the one success line is all it says (a failed retry says nothing). Not parallel: it shortens the
// package's retry waits.
func TestTailscaleRetrySetsTheNameOnce(t *testing.T) {
	every, max := tailscaleEvery, tailscaleMax
	tailscaleEvery, tailscaleMax = time.Millisecond, 3*time.Millisecond
	t.Cleanup(func() { tailscaleEvery, tailscaleMax = every, max })

	const name = "mac.tailnet-abc.ts.net"
	calls := 0
	lookup := func(context.Context) (string, error) {
		calls++
		if calls <= 2 {
			return "", errors.New("Tailscale is not up yet")
		}
		return name, nil
	}
	var w bytes.Buffer
	ws := &web.Server{}
	tailscaleRetry(context.Background(), ws, lookup, &w)
	if calls != 3 {
		t.Errorf("the retries read %d times, want 3 (two failures, then the answer)", calls)
	}
	if got := ws.Tailscale(); got != name {
		t.Errorf("the name is %q, want %q once the third read answered", got, name)
	}
	want := "obor web: https://" + name + "/ (Tailscale serve; the certificate is Tailscale's)\n"
	if got := w.String(); got != want {
		t.Errorf("the retries said %q, want the one success line %q", got, want)
	}
}

// Tailscale comes up after obor web's start: the background watch that started with the server learns the DNS name,
// and from then on the Host check answers a request under that name with no restart.
func TestTailscaleNameLearnedAfterStartServesHost(t *testing.T) {
	every, max := tailscaleEvery, tailscaleMax
	tailscaleEvery, tailscaleMax = time.Millisecond, 3*time.Millisecond
	t.Cleanup(func() { tailscaleEvery, tailscaleMax = every, max })

	const name = "mac.tailnet-abc.ts.net"
	calls := 0
	lookup := func(context.Context) (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("Tailscale is not up yet")
		}
		return name, nil
	}
	ws := &web.Server{Reach: func(context.Context, string) web.Reach {
		return web.Reach{State: web.ReachServe, Name: name, Addresses: []web.ReachAddress{{Address: "https://" + name, Kind: web.ReachKindServe}}}
	}}
	h := ws.Handler()
	code := func() int {
		r := httptest.NewRequest(http.MethodGet, "/api/reach", nil)
		r.Host = name
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := code(); got != http.StatusForbidden {
		t.Fatalf("precondition: before Tailscale answers, GET /api/reach as %s: %d, want 403", name, got)
	}
	var w bytes.Buffer
	go tailscaleWatch(context.Background(), ws, lookup, &w)
	waitUntil(t, "the Tailscale name", func() bool { return ws.Tailscale() == name })
	if got := code(); got != http.StatusOK {
		t.Errorf("GET /api/reach as %s after Tailscale answered: %d, want 200", name, got)
	}
	if calls < 2 {
		t.Errorf("the watch read Tailscale %d times, want a failed start read and a later one", calls)
	}
}

// obor web is localhost only — a --listen whose host is not loopback (or has no host: every interface) is
// refused before anything starts, exit 2 (the hosts it refuses: internal/web's TestListenLocalhostOnly) — and the
// binary and the shim know the command.
func TestWebRefusesNonLocalhostListen(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	if rc, stdout, stderr := run(t, dir, nil, "web", "--listen", "0.0.0.0:8787"); rc != 2 || stdout != "" ||
		!strings.Contains(stderr, "obor web: ") {
		t.Errorf("obor web --listen 0.0.0.0:8787: exit %d, stdout %q, stderr %q; want 2 and the refusal", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, dir, nil, "web", "--bogus"); rc != 2 || stdout != "" ||
		!strings.Contains(stderr, "usage: obor web [--listen 127.0.0.1:<port> | <tailscale-ip>:<port>]") {
		t.Errorf("obor web --bogus: exit %d, %q, %q; want 2 and the usage", rc, stdout, stderr)
	}
	// a refused flag: the one run of obor web open that ends before launchd, the browser and the alert
	if rc, stdout, stderr := run(t, dir, nil, "web", "open", "--bogus"); rc != 2 || stdout != "" ||
		stderr != "usage: obor web open [--alert] [--target <t|a|p> <project> <id>]\n" {
		t.Errorf("obor web open --bogus: exit %d, %q, %q; want 2 and its usage", rc, stdout, stderr)
	}
	// a refused --target value: one line, exit 2, and nothing opened (the run ends before any probe or browser)
	if rc, stdout, stderr := run(t, dir, nil, "web", "open", "--target", "x", "pj", "T-1"); rc != 2 || stdout != "" ||
		!strings.Contains(stderr, "--target") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("obor web open --target x pj T-1: exit %d, %q, %q; want 2 and one --target line", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, dir, nil, "has", "web"); rc != 0 || stdout+stderr != "" {
		t.Errorf("obor has web: exit %d, %q %q; want 0 and nothing", rc, stdout, stderr)
	}
}

// obor web's startup line on a Tailscale address says that every tailnet device has full control; on loopback it is
// the localhost line.
func TestWebBanner(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]string{
		"100.67.51.2:8787": "obor web: http://100.67.51.2:8787/ (Tailscale; no login: every tailnet device has full control)",
		"[fd7a:115c:a1e0::1]:8787": "obor web: http://[fd7a:115c:a1e0::1]:8787/ (Tailscale; no login: every tailnet " +
			"device has full control)",
		"127.0.0.1:6267": "obor web: http://127.0.0.1:6267/ (localhost; Ctrl-C ends it)",
	} {
		if got := webBanner(addr); got != want {
			t.Errorf("webBanner(%q) = %q, want %q", addr, got, want)
		}
	}
}

// a web whose port is held exits non-zero with one line naming the port: launchd's retry is the agent's way back, and
// the port is not hunted.
func TestWebPortHeld(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	rc, stdout, stderr := run(t, testkit.Dir(t), nil, "web", "--listen", ln.Addr().String())
	if rc != 1 || stdout != "" || !strings.Contains(stderr, ln.Addr().String()) ||
		strings.Count(strings.TrimSpace(stderr), "\n") != 0 {
		t.Errorf("a held port: exit %d, %q, %q; want 1, nothing on stdout and one line naming %s", rc, stdout, stderr,
			ln.Addr())
	}
}

// obor web reads each project's panes through that project's own terminal (its terminal-kind): hc's client for an hc
// project, herdr's socket for one on the default, beside each other in one web; a project with no config reads none.
func TestWebProcessPicksEachProjectsTerminal(t *testing.T) {
	t.Parallel()
	env := project.Env(func(k string) (string, bool) {
		v, ok := map[string]string{"HC_SOCKET": "/tmp/hc.sock", "HERDR_SOCKET_PATH": "/tmp/herdr.sock"}[k]
		return v, ok
	})
	onHC := testkit.NewPlain(t)
	onHC.Config()
	onHC.Write(".obor/state/terminal-kind", terminals.HC.Name+"\n")
	onHerdr := testkit.NewPlain(t)
	onHerdr.Config()
	if cfg, err := config.Load(onHC.Root); err != nil || cfg.TerminalKind() != terminals.HC.Name {
		t.Fatalf("precondition: the hc project's terminal kind is hc: %v", err)
	}
	ht, err := webTerminal(env, onHC.Root)
	if cl, ok := ht.Panes.(hc.Panes); err != nil || !ok || cl.C.Path != "/tmp/hc.sock" {
		t.Errorf("the hc project's terminal: panes %T, %v; want hc's client of /tmp/hc.sock", ht.Panes, err)
	}
	dt, err := webTerminal(env, onHerdr.Root)
	if p, ok := dt.Panes.(herdr.Panes); err != nil || !ok || p.S.Path != "/tmp/herdr.sock" {
		t.Errorf("the herdr project's terminal: panes %T, %v; want herdr's socket /tmp/herdr.sock", dt.Panes, err)
	}
	if webProcess(env)(onHC.Root) == nil || webProcess(env)(onHerdr.Root) == nil {
		t.Errorf("webProcess reads no process info of a project whose terminal builds")
	}
	if f := webProcess(env)(testkit.NewDir(t).Root); f != nil {
		t.Errorf("webProcess of a project with no config reads process info, want none")
	}
}

// obor web's desktop backend is the chooser's, with no terminal and no script fallback behind it: its test note
// is shown by the backend or answered with the backend's reason, named; Info is the backend's name and passive
// state as they are. A platform with none gives the page no desktop backend.
func TestWebDesktop(t *testing.T) {
	t.Parallel()
	capable := true
	var showErr error
	var scripts int
	desk := osnotify.Desktop{Name: "app",
		Show: func(context.Context, osnotify.Note) error { return showErr },
		Script: func(context.Context, osnotify.Note) error {
			scripts++
			return nil
		},
		State: func() osnotify.DesktopState {
			return osnotify.DesktopState{Capable: &capable, Authorization: "denied", Updated: 1700000000}
		},
		Close: func() error { return nil },
	}
	d := webDesktop(desk)
	if d == nil {
		t.Fatal("webDesktop of the app backend = nil, want a desktop backend")
	}
	info := d.Info()
	if info.Backend != "app" || info.Capable == nil || !*info.Capable || info.Authorization != "denied" ||
		info.AuthorizationUpdated != 1700000000 {
		t.Errorf("Info = %+v, want the app's name, capability and last authorization", info)
	}
	if backend, err := d.Show(context.Background(), osnotify.Note{Title: "t"}); backend != "app" || err != nil {
		t.Errorf("test note = %q, %v; want shown by app", backend, err)
	}
	showErr = &osnotify.UnavailableError{Reason: "no installed obor.app can take notifications"}
	backend, err := d.Show(context.Background(), osnotify.Note{Title: "t"})
	var ns *port.NotShown
	if backend != "app" || !errors.As(err, &ns) || ns.Reason != "no installed obor.app can take notifications" {
		t.Errorf("test note with no capable app = %q, %v; want app's reason as not shown", backend, err)
	}
	if scripts != 0 {
		t.Errorf("the test note reached the script fallback %d times, want never", scripts)
	}
	dbus := osnotify.DesktopFor("linux", "", "", nil)
	defer func() { _ = dbus.Close() }()
	if info := webDesktop(dbus).Info(); info != (web.NotifyInfo{Backend: "dbus"}) {
		t.Errorf("D-Bus Info = %+v, want its name only", info)
	}
	if d := webDesktop(osnotify.DesktopFor("plan9", "", "", nil)); d != nil {
		t.Errorf("webDesktop with no platform backend = %v, want none", d)
	}
}
