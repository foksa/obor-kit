//go:build integration

package herdr_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/herdr"
)

// The test binary is also the processes these tests start: herdr's server (fakeHerdr, behind a herdr script on PATH)
// and a serve that holds one (fakeServe).
func TestMain(m *testing.M) {
	switch os.Getenv("SERVER_TEST_AS") {
	case "herdr":
		fakeHerdr()
	case "serve":
		fakeServe()
	}
	os.Exit(m.Run())
}

// fakeHerdr is `herdr server`: it notes its start (pid, directory, arguments) and its environment in HOME, then listens
// on the default session's socket until a test kills it. It looks whether the socket is held before it takes it, and
// takes it late: two of them at once would both serve.
func fakeHerdr() {
	home := os.Getenv("HOME")
	path := filepath.Join(home, ".config", "herdr", "herdr.sock")
	cwd, _ := os.Getwd()
	f, err := os.OpenFile(filepath.Join(home, "starts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(f, "%d %s %s\n", os.Getpid(), cwd, strings.Join(os.Args[1:], " "))
	f.Close()
	if err := os.WriteFile(filepath.Join(home, "env"), []byte(strings.Join(os.Environ(), "\n")), 0o644); err != nil {
		panic(err)
	}
	if _, err := os.Stat(filepath.Join(home, "refuse")); err == nil {
		fmt.Println("error: no room")
		os.Exit(1)
	}
	if c, err := net.Dial("unix", path); err == nil {
		c.Close()
		fmt.Println("error: herdr server is already running")
		os.Exit(1)
	}
	time.Sleep(200 * time.Millisecond)
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		panic(err)
	}
	fmt.Println("herdr server running")
	time.AfterFunc(time.Minute, func() { os.Exit(0) }) // a test that died leaves none behind
	for {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}
}

// fakeServe is a serve that makes sure a server runs, says so, and lives until it is killed.
func fakeServe() {
	home := os.Getenv("HOME")
	s := &herdr.Server{Environ: os.Environ()}
	if err := s.Ready(context.Background(), filepath.Join(home, ".config", "herdr", "herdr.sock")); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("ready")
	time.Sleep(time.Minute)
	os.Exit(0)
}

// serverHome is a home whose default session has no server, with the fake herdr on PATH; its servers are killed at the
// test's end.
func serverHome(t *testing.T) (home, path string) {
	t.Helper()
	home, err := os.MkdirTemp("", "h")
	if err != nil {
		t.Fatal(err)
	}
	if home, err = filepath.EvalSymlinks(home); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nSERVER_TEST_AS=herdr exec '%s' \"$@\"\n", exe)
	if err := os.WriteFile(filepath.Join(bin, "herdr"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Cleanup(func() {
		for _, s := range startsIn(t, home) {
			_ = syscall.Kill(s.pid, syscall.SIGKILL)
		}
		os.RemoveAll(home)
	})
	return home, filepath.Join(home, ".config", "herdr", "herdr.sock")
}

type fakeStart struct {
	pid       int
	cwd, args string
}

// startsIn are the starts of the fake herdr in home.
func startsIn(t *testing.T, home string) []fakeStart {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(home, "starts"))
	var out []fakeStart
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.SplitN(l, " ", 3)
		if len(f) != 3 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid <= 1 {
			t.Fatalf("a start's line %q", l)
		}
		out = append(out, fakeStart{pid, f[1], f[2]})
	}
	return out
}

func listening(path string) bool {
	c, err := net.Dial("unix", path)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// The server of a serve whose whole process group is killed lives on and listens: it has a process group of its own. It
// runs in the home directory, with serve's environment less obor's names, and writes to herdr's own log.
func TestServerOutlivesServe(t *testing.T) {
	home, path := serverHome(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	serve := exec.Command(exe)
	serve.Env = append(os.Environ(), "SERVER_TEST_AS=serve", "OBOR_ROLE=lead", "HERDR_PANE_ID=w9:p9", "KEPT=yes")
	serve.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := serve.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}
	said, _ := bufio.NewReader(out).ReadString('\n')
	starts := startsIn(t, home)
	if said != "ready\n" || len(starts) != 1 || !listening(path) {
		_ = syscall.Kill(-serve.Process.Pid, syscall.SIGKILL)
		t.Fatalf("precondition: serve said %q, starts %+v, listening %v", said, starts, listening(path))
	}
	pgid, err := syscall.Getpgid(starts[0].pid)
	if err != nil || pgid != starts[0].pid {
		t.Errorf("the server's process group %d, %v; want its own, %d", pgid, err, starts[0].pid)
	}
	if err := syscall.Kill(-serve.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = serve.Wait()
	if !listening(path) {
		t.Error("the server ended with the serve that started it")
	}

	if starts[0].cwd != home || starts[0].args != "server" {
		t.Errorf("started %+v, want `herdr server` in %s", starts[0], home)
	}
	b, err := os.ReadFile(filepath.Join(home, "env"))
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Split(string(b), "\n")
	if !slices.Contains(env, "KEPT=yes") || !slices.Contains(env, "HOME="+home) {
		t.Errorf("serve's environment did not reach the server: %q", env)
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "OBOR_") || strings.HasPrefix(kv, "HERDR_") {
			t.Errorf("the server's environment holds %s", kv)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "herdr-server.log")); !strings.Contains(string(log), "herdr server running") {
		t.Errorf("herdr's log %q, want the server's output in it", log)
	}
}

// Two serves at once over a dead server's socket file: one start, and both find its server.
func TestServersAtOnceStartOne(t *testing.T) {
	home, path := serverHome(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	if _, err := os.Lstat(path); err != nil || listening(path) {
		t.Fatalf("precondition: a socket file nobody listens on: %v", err)
	}
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- (&herdr.Server{Environ: os.Environ()}).Ready(context.Background(), path) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("a serve's start: %v", err)
		}
	}
	if starts := startsIn(t, home); len(starts) != 1 || !listening(path) {
		t.Errorf("starts %+v, listening %v; want one server", starts, listening(path))
	}
}

// A herdr that refuses to serve: the failure is its exit and its own error line. No herdr on PATH: that.
func TestServerStartFailure(t *testing.T) {
	home, path := serverHome(t)
	if err := os.WriteFile(filepath.Join(home, "refuse"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := (&herdr.Server{Environ: os.Environ()}).Ready(context.Background(), path)
	if got, want := port.StartFailure(err), "herdr server ended (exit status 1): no room"; got != want || !port.NotRunning(err) {
		t.Errorf("start failure %q (%v), want %q", got, err, want)
	}
	if n := len(startsIn(t, home)); n != 1 {
		t.Errorf("%d starts, want 1", n)
	}
	t.Setenv("PATH", t.TempDir())
	err = (&herdr.Server{Environ: os.Environ()}).Ready(context.Background(), path)
	if got := port.StartFailure(err); !strings.Contains(got, "herdr") || !strings.Contains(got, "not found") {
		t.Errorf("start failure with no herdr: %q", got)
	}
}
