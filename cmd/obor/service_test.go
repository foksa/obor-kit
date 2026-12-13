package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/testkit"
)

// restartStub is servedProject with its serve LaunchAgent installed as far as launchd is concerned: a plist naming the
// project's root under home, and a fake launchctl that reports the label loaded and accepts kickstart (recording its
// argv in log).
func restartStub(t *testing.T, p *testkit.Project) (home, bin, log string) {
	t.Helper()
	home, bin = t.TempDir(), t.TempDir()
	log = filepath.Join(bin, "calls")
	plist := filepath.Join(home, "Library", "LaunchAgents", "obor.serve.proj.plist")
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte("<key>WorkingDirectory</key><string>"+p.Root+"</string>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ndir=$(dirname \"$0\")\necho \"$*\" >> \"$dir/calls\"\n" +
		"case \"$1\" in print) printf '\\tpid = 999999\\n' ;; esac\n"
	testkit.Script(t, bin, "launchctl", script)
	return home, bin, log
}

// serveStatusAfter binds root's app socket after d and answers one status request, then leaves: the serve of a restart,
// which replays its log before it binds.
func serveStatusAfter(t *testing.T, root string, d time.Duration) {
	t.Helper()
	sock := wire.SocketPath(root)
	lnc := make(chan net.Listener, 1)
	go func() {
		time.Sleep(d)
		if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
			t.Error(err)
			lnc <- nil
			return
		}
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Error(err)
			lnc <- nil
			return
		}
		lnc <- ln
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = bufio.NewReader(c).ReadBytes('\n')
		_, _ = c.Write([]byte("{\"status\":{}}\n"))
	}()
	t.Cleanup(func() {
		if ln := <-lnc; ln != nil {
			_ = ln.Close()
		}
	})
}

// restart returns once the new serve answers, not when launchd has started it: a big replay binds its socket
// after that. Here the first serve's socket answers nothing and the new one answers 1.5 s in.
func TestServeRestartWaitsForServe(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := servedProject(t)
	home, bin, log := restartStub(t, p)
	env := []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH"), "OBOR_STATE_HOME=" + t.TempDir(),
		"HERDR_SOCKET_PATH="}
	sock := wire.SocketPath(p.Root)
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatalf("socket before the restart: %v", err)
	}
	serveStatusAfter(t, p.Root, 1500*time.Millisecond)
	start := time.Now()
	rc, stdout, stderr := run(t, p.Root, env, "serve", "restart")
	elapsed := time.Since(start)
	if rc != 0 || stdout != "RESTARTED obor.serve.proj\nserve ready\n" {
		t.Fatalf("restart: %d %q %q; want its line and serve ready", rc, stdout, stderr)
	}
	if elapsed < time.Second {
		t.Errorf("restart returned in %s, before the socket answered (1.5 s in): it did not wait", elapsed)
	}
	if calls, _ := os.ReadFile(log); !strings.Contains(string(calls), "kickstart -k gui/") {
		t.Errorf("launchctl never got the kickstart:\n%s", calls)
	}
}

// a serve that never answers fails after the wait (shortened here), naming the deadline and where to look, and
// prints no line as if the restart had succeeded.
func TestServeRestartServeNeverAnswers(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := servedProject(t)
	home, bin, _ := restartStub(t, p)
	env := []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH"), "OBOR_STATE_HOME=" + t.TempDir(),
		"HERDR_SOCKET_PATH=", "OBOR_SERVE_READY_WAIT=0.1"}
	if _, err := os.Stat(wire.SocketPath(p.Root)); !os.IsNotExist(err) {
		t.Fatalf("socket before the restart: %v", err)
	}
	start := time.Now()
	rc, stdout, stderr := run(t, p.Root, env, "serve", "restart")
	elapsed := time.Since(start)
	want := "FAIL obor serve restart: launchd restarted it but serve did not answer in 100ms (obor status; its log: "
	if rc != 1 || stdout != "" || !strings.HasPrefix(stderr, want) || !strings.HasSuffix(stderr, "serve.log)\n") {
		t.Fatalf("restart: %d %q %q; want the FAIL line after %q … serve.log)", rc, stdout, stderr, want)
	}
	if elapsed < 100*time.Millisecond {
		t.Errorf("restart failed in %s, before the 100ms deadline: it did not wait", elapsed)
	}
}

// serveRestarter: launchd's own serve ends as a signal ends it (launchd starts the new build), never by
// kickstart; any other serve (launchd's agent not installed, or another process: this one runs in a pane) ends and is
// marked to exec the kit's shim; a kit without its shim is an error, nothing ended.
func TestServeRestarter(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only (TestServeRestarterOffLaunchd covers the exec path everywhere)")
	}
	p := servedProject(t)
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	pid, calls := filepath.Join(bin, "pid"), filepath.Join(bin, "calls")
	launchctl := "#!/bin/sh\ndir=$(dirname \"$0\")\necho \"$*\" >> \"$dir/calls\"\n" +
		"case \"$1\" in print) [ -f \"$dir/pid\" ] || exit 113; " +
		"echo \"\tpid = $(cat \"$dir/pid\")\" ;; kickstart) exit 1 ;; esac\n"
	testkit.Script(t, bin, "launchctl", launchctl)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	env := kitEnv(t, true)
	ran := func() string { b, _ := os.ReadFile(calls); return string(b) }
	try := func(what string, wantExec bool) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		end := &serveEnd{stop: cancel}
		if err := serveRestarter(cfg, env, end)(context.Background()); err != nil || ctx.Err() == nil ||
			end.exec.Load() != wantExec {
			t.Errorf("%s: %v, cancelled %v, exec %v; want nil, serve's context ended, exec %v", what, err, ctx.Err(),
				end.exec.Load(), wantExec)
		}
	}
	try("not installed", true)
	if err := os.WriteFile(pid, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	try("another process is launchd's (this one in a pane)", true)
	if err := os.WriteFile(pid, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	try("this serve is launchd's", false)
	if got := ran(); strings.Contains(got, "kickstart") {
		t.Errorf("the restart kicked launchd instead of exiting gracefully:\n%s", got)
	}
}

// Off launchd (Linux, or no agent: launchd is no restarter there) serve's restart ends it and marks the exec of the
// kit's shim; a kit without bin/obor is an error and serve goes on.
func TestServeRestarterOffLaunchd(t *testing.T) {
	p := servedProject(t)
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir() // a launchctl that knows no agent (darwin); unused elsewhere
	testkit.Script(t, bin, "launchctl", "#!/bin/sh\nexit 113\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, c := range []struct {
		name string
		shim bool
	}{{"the kit's shim there", true}, {"no shim", false}} {
		ctx, cancel := context.WithCancel(context.Background())
		end := &serveEnd{stop: cancel}
		err := serveRestarter(cfg, kitEnv(t, c.shim), end)(context.Background())
		switch {
		case c.shim && (err != nil || ctx.Err() == nil || !end.exec.Load()):
			t.Errorf("%s: %v, cancelled %v, exec %v; want nil, ended, exec", c.name, err, ctx.Err(), end.exec.Load())
		case !c.shim && (err == nil || !strings.Contains(err.Error(), "no kit shim") || ctx.Err() != nil || end.exec.Load()):
			t.Errorf("%s: %v, cancelled %v, exec %v; want the error, serve running", c.name, err, ctx.Err(), end.exec.Load())
		}
		cancel()
	}
}

// kitEnv is the process env with HOME a temp dir and OBOR_PLUGIN_ROOT a temp kit (with an executable bin/obor when
// shim).
func kitEnv(t *testing.T, shim bool) project.Env {
	t.Helper()
	home, kit := t.TempDir(), t.TempDir()
	if shim {
		if err := os.MkdirAll(filepath.Join(kit, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kit, "bin", "obor"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return project.Env(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return home, true
		case "OBOR_PLUGIN_ROOT":
			return kit, true
		}
		return os.LookupEnv(k)
	})
}

// setup's Installed is the definition file of the project's serve job under HOME, there or not, loaded or
// not: a definition installed but inactive still refuses rename. A manager that could not be asked is an
// error (rename refuses on it too).
func TestServeInstalledIsTheServeJobsDefinition(t *testing.T) {
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	env := testkit.MapEnv(map[string]string{"HOME": home})
	s := serviceOf(cfg, env)
	if !s.Supported() {
		t.Skip("launchd: darwin only")
	}
	fakeLaunchctl(t) // the job not loaded: print exits 113
	ctx := context.Background()
	installed := serveInstalled(env)
	file := filepath.Join(home, "Library", "LaunchAgents", "obor.serve.proj.plist")
	if got, ok, err := installed(ctx, cfg); err != nil || ok || got != file {
		t.Fatalf("no definition: %s, %v, %v; want %s, false, nil", got, ok, err, file)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, serveDefinition(cfg.Root), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := installed(ctx, cfg); err != nil || !ok || got != file {
		t.Errorf("a definition there, its job not loaded: %s, %v, %v; want %s, true, nil", got, ok, err, file)
	}
	unaskableLaunchctl(t)
	if _, ok, err := installed(ctx, cfg); err == nil || ok ||
		!strings.Contains(err.Error(), "could not ask launchd about "+s.Label()) {
		t.Errorf("a manager that could not be asked: ok %v, err %v; want the refusal", ok, err)
	}
}

// serviceOf carries the terminal's own variables from the caller's env into the job: the adapter names them (herdr:
// HERDR_SOCKET_PATH), and one the caller does not have is left out.
func TestServiceOfTakesTheTerminalsVariables(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	s := serviceOf(cfg, testkit.MapEnv(map[string]string{"HOME": t.TempDir(), "PATH": "/opt/bin",
		"HERDR_SOCKET_PATH": "/tmp/h.sock"}))
	if len(s.Env) != 1 || s.Env[0] != (service.EnvVar{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h.sock"}) {
		t.Fatalf("the terminal's variables = %+v, want HERDR_SOCKET_PATH=/tmp/h.sock", s.Env)
	}
	s = serviceOf(cfg, testkit.MapEnv(map[string]string{"HOME": t.TempDir(), "PATH": "/opt/bin"}))
	if len(s.Env) != 0 {
		t.Errorf("the caller has none of the terminal's variables, but the plist carries %+v", s.Env)
	}
}

// webOf carries the same PATH and terminal variables into the web job, one job for the machine: the label
// obor.web, obor web from the kit in the user's home, its log in ~/.obor. (What a definition carries is
// internal/service's golden tests'; here the wiring is the job's fields.) The manager follows the job's GOOS:
// launchd's plist on darwin, systemd's user unit on linux, so each case sets the GOOS the job carries and a
// fake systemctl answers the reachability probe with the unit directory (the replaced call is the process's,
// so this test does not run parallel, as fakeLaunchctl's users do not).
func TestWebOf(t *testing.T) {
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	unitDir := filepath.Join(home, ".config", "systemd", "user")
	was := service.ExecSystemctl
	service.ExecSystemctl = func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) > 0 && args[len(args)-1] == "UnitPath" {
			return []byte("UnitPath=" + unitDir + "\n"), nil
		}
		return nil, errors.New("systemctl: no other call in TestWebOf")
	}
	t.Cleanup(func() { service.ExecSystemctl = was })
	w := webOf(cfg, testkit.MapEnv(map[string]string{"HOME": home, "PATH": "/opt/bin",
		"HERDR_SOCKET_PATH": "/tmp/h.sock"}))
	for _, c := range []struct {
		goos, manager, file string
	}{
		{"darwin", "launchd", filepath.Join(home, "Library", "LaunchAgents", "obor.web.plist")},
		{"linux", "systemd", filepath.Join(unitDir, "obor-web.service")},
	} {
		web := w
		web.GOOS = c.goos
		if web.Label() != "obor.web" || web.File() != c.file || web.Manager() != c.manager ||
			web.LogPath() != filepath.Join(home, ".obor", "web.log") {
			t.Errorf("%s: the web job: label %q, file %s, manager %q, log %s; want obor.web, %s, %s, its log in ~/.obor",
				c.goos, web.Label(), web.File(), web.Manager(), web.LogPath(), c.file, c.manager)
		}
	}
	if len(w.Env) != 1 || w.Env[0] != (service.EnvVar{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h.sock"}) || w.Path != "/opt/bin" {
		t.Errorf("the web job's variables and PATH = %+v, %q; want HERDR_SOCKET_PATH=/tmp/h.sock, /opt/bin", w.Env, w.Path)
	}
}

// unaskableLaunchctl makes the service manager unaskable for the test: every launchctl call fails exit 1, as a
// manager that cannot be asked (not one that does not know the label: that is exit 113).
func unaskableLaunchctl(t *testing.T) {
	t.Helper()
	was := service.ExecLaunchctl
	service.ExecLaunchctl = func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("exit status 1: launchd unavailable")
	}
	t.Cleanup(func() { service.ExecLaunchctl = was })
}

// webLaunchd answers launchctl in process with one loaded state per label: a loaded label prints pid 4242, a
// bootstrap loads it, a bootout unloads it, and every call is a line in the file it returns. Serve's start asks about
// two labels at once (obor.serve's must stay loaded while obor.web's is installed), and the process-wide fake keeps
// one.
func webLaunchd(t *testing.T) (calls string, loaded map[string]bool) {
	t.Helper()
	calls = filepath.Join(t.TempDir(), "calls")
	loaded = map[string]bool{}
	var mu sync.Mutex
	was := service.ExecLaunchctl
	service.ExecLaunchctl = func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		f, err := os.OpenFile(calls, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
		label := strings.TrimSuffix(filepath.Base(args[len(args)-1]), ".plist")
		switch args[0] {
		case "bootstrap":
			loaded[label] = true
		case "bootout":
			if !loaded[label] {
				return nil, errors.New("exit status 3")
			}
			delete(loaded, label)
		case "print":
			if !loaded[label] {
				return nil, errors.New("exit status 113")
			}
			return []byte("pid = 4242\n"), nil
		}
		return nil, nil
	}
	t.Cleanup(func() { service.ExecLaunchctl = was })
	return calls, loaded
}

// webAtServeStart applies installUnloadedWeb's rule (TestWebOpen) only when serve is launchd's own run (the label holds
// its pid): the install is said, a loaded agent is not, and a serve not under launchd installs nothing.
func TestServeStartInstallsWeb(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	env := p.Env("PATH=" + os.Getenv("PATH"))
	s, w := serviceOf(cfg, env), webOf(cfg, env)
	ctx := context.Background()
	calls, loaded := webLaunchd(t)
	var said bytes.Buffer

	// A serve in a pane: launchd's label is not loaded, so the page agent is not installed.
	webAtServeStart(ctx, s, w, os.Getpid(), &said)
	if _, err := os.Stat(w.File()); !os.IsNotExist(err) {
		t.Fatalf("a serve not under launchd installed the web agent: %v", err)
	}
	if b, _ := os.ReadFile(calls); strings.Contains(string(b), "bootstrap") || strings.Contains(string(b), "bootout") {
		t.Errorf("a serve not under launchd loaded or unloaded the web agent: %q", b)
	}

	// launchd's own serve (its print names 4242): the missing agent is installed and said.
	loaded[s.Label()] = true
	webAtServeStart(ctx, s, w, 4242, &said)
	if b, err := os.ReadFile(w.File()); err != nil || !strings.Contains(string(b), "<string>web</string>") {
		t.Errorf("the web definition after the install: %v\n%s", err, b)
	}
	if c, _ := os.ReadFile(calls); !strings.Contains(string(c), "bootstrap gui/501 "+w.File()) {
		t.Errorf("the web agent was not bootstrapped: %q", c)
	}
	if !strings.Contains(said.String(), "obor serve: INSTALLED obor.web (") {
		t.Errorf("what serve said of the install: %q", said.String())
	}

	// Loaded: nothing said.
	said.Reset()
	webAtServeStart(ctx, s, w, 4242, &said)
	if said.Len() != 0 {
		t.Errorf("a loaded agent was reported: %q", said.String())
	}
}

// missingAppLine: on darwin with no obor app installed in the home, the one line naming the installer and the
// missing app; with the app installed, or off darwin, nothing.
func TestMissingAppLine(t *testing.T) {
	home := t.TempDir()
	s := service.Service{Home: home, GOOS: "darwin"}
	if _, err := os.Stat(filepath.Join(home, "Applications", "obor.app", "Contents", "Info.plist")); !os.IsNotExist(err) {
		t.Fatalf("precondition: no app installed: %v", err)
	}
	want := "warning: no obor.app at " + filepath.Join(home, "Applications", "obor.app") +
		": the plists name no app in Login Items: run the installer (install.sh) again, then run obor serve install again"
	if got := missingAppLine(s); got != want {
		t.Errorf("missingAppLine with no app = %q, want %q", got, want)
	}
	dir := filepath.Join(home, "Applications", "obor.app", "Contents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Info.plist"), []byte("<plist/>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := missingAppLine(s); got != "" {
		t.Errorf("missingAppLine with the app installed = %q, want nothing", got)
	}
	if err := os.Remove(filepath.Join(dir, "Info.plist")); err != nil {
		t.Fatal(err)
	}
	s.GOOS = "linux"
	if got := missingAppLine(s); got != "" {
		t.Errorf("missingAppLine off darwin = %q, want nothing", got)
	}
}

// installWeb reports a current web agent as nothing (no launchctl call: serve install leaves it alone) and installs
// a stale one, with its line: an explicit `obor serve install` is the path that refreshes a plist a serve start
// leaves alone.
func TestInstallWeb(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	env := p.Env("PATH=" + os.Getenv("PATH"))
	w := webOf(cfg, env)
	ctx := context.Background()
	calls, _ := fakeLaunchctl(t)
	if _, err := w.Install(ctx); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(calls)
	if line, err := installWeb(ctx, w); err != nil || line != "" {
		t.Errorf("a current agent: %q, %v; want nothing done", line, err)
	}
	after, _ := os.ReadFile(calls)
	if added := string(after[len(before):]); strings.Contains(added, "bootstrap") || strings.Contains(added, "bootout") {
		t.Errorf("launchd loaded or unloaded a current agent: %q", added)
	}
	// Another PATH than the plist's alone: current too, so installWeb leaves it alone.
	moved := w
	moved.Path = "/opt/bin"
	if line, err := installWeb(ctx, moved); err != nil || line != "" {
		t.Errorf("an agent differing only in PATH: %q, %v; want nothing done", line, err)
	}
	stale := w
	stale.Env = []service.EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h.sock"}}
	after, _ = os.ReadFile(calls)
	line, err := installWeb(ctx, stale)
	if err != nil || !strings.HasPrefix(line, "INSTALLED obor.web (") {
		t.Errorf("a stale agent: %q, %v; want it installed", line, err)
	}
	if b, _ := os.ReadFile(w.File()); !strings.Contains(string(b), "<key>HERDR_SOCKET_PATH</key>") {
		t.Errorf("the stale definition was not rewritten with the terminal's variable:\n%s", b)
	}
	// The stale agent was loaded: the refresh replaces its page, so it is taken out and loaded afresh.
	c, _ := os.ReadFile(calls)
	if added := string(c[len(after):]); !strings.Contains(added, "bootout gui/") ||
		!strings.Contains(added, "bootstrap gui/") {
		t.Errorf("a loaded stale agent was not reloaded: %q", added)
	}
}

// installWeb with the web agent loaded but its installed PATH still holding a per-shell fnm entry (fnm's stable
// alias there): not current, so installWeb installs it once — the stable PATH written — and again does nothing.
func TestInstallWebReinstallsPerShellFnmPATH(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	fnmDir := t.TempDir()
	alias := filepath.Join(fnmDir, "aliases", "default", "bin")
	if err := os.MkdirAll(alias, 0o755); err != nil {
		t.Fatal(err)
	}
	env := p.Env("PATH=/usr/bin", "FNM_DIR="+fnmDir)
	w := webOf(cfg, env)
	calls, _ := fakeLaunchctl(t)
	if _, err := w.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if !w.Inspect(ctx).Current {
		t.Fatal("precondition: current after the install")
	}
	multi := filepath.Join(w.Home, ".local", "state", "fnm_multishells", "1_2", "bin")
	installed := mustRead(t, w.File())
	stale := strings.Replace(installed, "<string>/usr/bin</string>", "<string>"+multi+":/usr/bin</string>", 1)
	if stale == installed || !strings.Contains(stale, "fnm_multishells/1_2/bin") {
		t.Fatalf("precondition: the installed plist's PATH holds the per-shell entry:\n%s", stale)
	}
	if err := os.WriteFile(w.File(), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	if w.Inspect(ctx).Current {
		t.Fatal("precondition: a per-shell PATH is not current")
	}
	before, _ := os.ReadFile(calls)
	line, err := installWeb(ctx, w)
	if err != nil || !strings.HasPrefix(line, "INSTALLED obor.web (") {
		t.Fatalf("installWeb of a per-shell PATH: %q, %v; want it installed", line, err)
	}
	if b, _ := os.ReadFile(w.File()); strings.Contains(string(b), "fnm_multishells") || !w.Inspect(ctx).Current {
		t.Errorf("the definition installWeb wrote:\n%s", b)
	}
	after, _ := os.ReadFile(calls)
	if added := string(after[len(before):]); strings.Count(added, "bootstrap gui/") != 1 {
		t.Errorf("installWeb bootstrapped the agent %d times, want once: %q", strings.Count(added, "bootstrap gui/"), added)
	}
	before, _ = os.ReadFile(calls)
	if line, err := installWeb(ctx, w); err != nil || line != "" {
		t.Errorf("installWeb again: %q, %v; want nothing done", line, err)
	}
	after, _ = os.ReadFile(calls)
	if added := string(after[len(before):]); strings.Contains(added, "bootstrap") || strings.Contains(added, "bootout") {
		t.Errorf("installWeb again loaded or unloaded the agent: %q", added)
	}
}

// init's installer (serveInstaller) with both agents loaded and their plists differing only in PATH (a new
// shell's): already, and no bootout or bootstrap for either — launchd is only asked whether they are loaded.
func TestServeInstallerLeavesPathOnlyAgentsAlone(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	calls, loaded := webLaunchd(t)
	env := p.Env("PATH=/usr/bin:/bin")
	state, line, err := serveInstaller(env)(ctx, cfg)
	if err != nil || state != "done" {
		t.Fatalf("the installer's first run: state %q, %q, %v", state, line, err)
	}
	s, w := serviceOf(cfg, env), webOf(cfg, env)
	if !loaded[s.Label()] || !loaded[w.Label()] {
		t.Fatal("precondition: both agents loaded after the installer's first run")
	}
	// A new shell's PATH: both definitions on disk hold the first shell's PATH, not the new one, and are
	// current for the new shell's jobs (a PATH difference alone is current: internal/service pins it).
	env2 := p.Env("PATH=/opt/bin:/usr/bin:/bin")
	s2, w2 := serviceOf(cfg, env2), webOf(cfg, env2)
	for agent, a := range map[string]struct {
		onDisk  string
		current bool
	}{
		"serve": {mustRead(t, s.File()), s2.Inspect(ctx).Current},
		"web":   {mustRead(t, w.File()), w2.Inspect(ctx).Current},
	} {
		if !strings.Contains(a.onDisk, "<string>/usr/bin:/bin</string>") || strings.Contains(a.onDisk, "/opt/bin") {
			t.Fatalf("precondition: the %s definition on disk holds the first shell's PATH:\n%s", agent, a.onDisk)
		}
		if !a.current {
			t.Fatalf("precondition: the %s agent differing only in PATH is current", agent)
		}
	}
	before, _ := os.ReadFile(calls)
	state, line, err = serveInstaller(env2)(ctx, cfg)
	if err != nil || state != "already" || line != s.Label()+" installed and loaded ("+s.File()+")" {
		t.Fatalf("the installer with PATH-only plists: state %q, line %q, %v", state, line, err)
	}
	after, _ := os.ReadFile(calls)
	if added := string(after[len(before):]); strings.Contains(added, "bootstrap") || strings.Contains(added, "bootout") {
		t.Errorf("launchd loaded or unloaded a PATH-only agent: %q", added)
	}
}

// serveInstallStep on a host with no service manager: skipped, and init explains the manual steps (run obor
// serve and obor web yourself) — the manual commands stay usable, nothing is installed. With a manager that
// could not be asked: the install is refused with the could-not-ask line, no definition written, launchctl
// never told to bootstrap.
func TestServeInstallStepManualHostAndUnaskableManager(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	manual := service.Service{Name: "proj", Root: "/proj", Kit: "/kit", Home: home, GOOS: "linux", Path: "/usr/bin"}
	state, line, err := serveInstallStep(ctx, manual, service.Web{Kit: "/kit", Home: home, GOOS: "linux", Path: "/usr/bin"})
	if err != nil || state != "skipped" ||
		line != "run `obor serve` yourself, and `obor web` yourself (no service manager on this platform)" {
		t.Fatalf("a manual host: state %q, line %q, err %v", state, line, err)
	}
	if runtime.GOOS != "darwin" {
		return // the unaskable manager is launchd's fake, for a darwin job
	}
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	env := p.Env("PATH=" + os.Getenv("PATH"))
	s, w := serviceOf(cfg, env), webOf(cfg, env)
	unaskableLaunchctl(t)
	state, line, err = serveInstallStep(ctx, s, w)
	if err == nil || !strings.Contains(err.Error(), "could not ask launchd about "+s.Label()) {
		t.Fatalf("an unaskable manager: state %q, line %q, err %v; want the refusal", state, line, err)
	}
	if _, err := os.Stat(s.File()); !os.IsNotExist(err) {
		t.Errorf("the install wrote a definition on its say-so: %v", err)
	}
}

// mustRead reads path (failing the test on an error).
func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
