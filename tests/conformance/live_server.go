//go:build conformance

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/herdr"
	"obor/internal/project"
	"obor/internal/terminal"
)

// live_server.go: what obor's start of a herdr server (internal/herdr/server.go) relies on, on the throwaway session,
// its servers started by obor's own code: H-L15 a second server on a held socket, H-L16 two serves at once over a
// killed server's socket, and what the new server restores, H-L17 a server with launchd's environment (its panes'
// environment, a client that attaches later), H-L18 the order in which a stopped server saves its session, closes its
// socket and ends. SERVER=1 runs these rows alone.

const serverGo = "internal/herdr/server.go"

// sessionServers are the pids of the throwaway session's server processes.
func (l *lab) sessionServers() []int {
	var pids []int
	for _, p := range processes() {
		if strings.HasSuffix(p.command, "herdr --session "+l.session+" server") {
			pids = append(pids, p.pid)
		}
	}
	slices.Sort(pids)
	return pids
}

// serveStarts has n serves with environ subscribe at once, and takes the one server there is then as the lab's.
func (l *lab) serveStarts(n int, environ []string) error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			st, err := herdr.Panes{S: &herdr.Socket{Path: l.sock}, Server: &herdr.Server{Environ: environ}}.Subscribe(l.ctx)
			if err == nil {
				st.Close()
			}
			errs[i] = err
		})
	}
	wg.Wait()
	pids := l.sessionServers()
	out.note(fmt.Sprintf("herdr: obor started server pid %v (session %s)", pids, l.session))
	if len(pids) > 0 {
		p, err := os.FindProcess(pids[0])
		if err != nil {
			return err
		}
		l.server = &exec.Cmd{Process: p}
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	if len(pids) != 1 {
		return fmt.Errorf("%d servers run", len(pids))
	}
	return nil
}

// serverRows are H-L15 to H-L18. pane is a shell in the session; the lab has a running server after them.
func serverRows(l *lab, pane string) {
	hL15(l)
	if hL16(l, pane) && hL18(l) {
		hL17(l)
	}
}

func hL15(l *lab) {
	where := at(serverGo, "func (s *Server) start(")
	first := l.server.Process.Pid
	said, err := outputEnv(10*time.Second, l.env, l.herdr, "--session", l.session, "server")
	_, ping := l.call("ping", nil, 5*time.Second)
	pids := l.sessionServers()
	report(passIf(err != nil && ping == nil && slices.Equal(pids, []int{first})), "H-L15", fmt.Sprintf(
		"a second server on a held socket ends (%v, %q); the first answers on (ping error %v, servers %v, the first %d)",
		err, firstLine(strings.TrimSpace(said)), ping, pids, first), where)
}

func hL16(l *lab, pane string) bool {
	where := at(serverGo, "func nobody(")
	if _, err := l.call("pane.rename", map[string]any{"pane_id": pane, "label": "conf-srv"}, 10*time.Second); err != nil {
		report("FAIL", "H-L16", "pane.rename: "+err.Error(), where)
		return false
	}
	state := filepath.Join(filepath.Dir(l.sock), "session.json")
	if !poll(60*time.Second, func() bool { b, _ := os.ReadFile(state); return strings.Contains(string(b), "conf-srv") }) {
		report("FAIL", "H-L16", "session.json did not get the pane's label in 60 s", where)
		return false
	}
	first := l.server.Process.Pid
	_ = syscall.Kill(first, syscall.SIGKILL)
	poll(5*time.Second, func() bool { return len(l.sessionServers()) == 0 })
	_, stale := os.Lstat(l.sock)
	err := l.serveStarts(2, l.env)
	var panes []struct {
		ID    string `json:"pane_id"`
		Label string `json:"label"`
		Cwd   string `json:"cwd"`
	}
	if r, err := l.call("pane.list", nil, 10*time.Second); err == nil {
		get(r, "panes", &panes)
	}
	back := false
	for _, p := range panes {
		back = back || p.Label == "conf-srv" && same(p.Cwd, l.lane) && l.waitShell(p.ID, 15*time.Second)
	}
	report(passIf(stale == nil && err == nil && back), "H-L16", fmt.Sprintf(
		"after a SIGKILL the socket file stays (%v); two serves at once start one server over it (error %v), and its pane is back as a shell with its label and cwd: %v",
		stale == nil, err, back), where)
	return err == nil
}

func hL18(l *lab) bool {
	where := at(serverGo, "StartGrace = ")
	state := filepath.Join(filepath.Dir(l.sock), "session.json")
	mod := func() time.Time {
		fi, err := os.Stat(state)
		if err != nil {
			return time.Time{}
		}
		return fi.ModTime()
	}
	pid := l.server.Process.Pid
	asked := time.Now()
	since := func() time.Duration { return time.Since(asked).Round(time.Millisecond) }
	go func() { _, _ = output(15*time.Second, l.herdr, "--session", l.session, "server", "stop") }()
	var closed, ended time.Duration
	var atClose time.Time
	poll15 := time.Now().Add(15 * time.Second)
	for time.Now().Before(poll15) && ended == 0 {
		if _, err := os.Lstat(l.sock); err != nil && closed == 0 {
			closed, atClose = since(), mod()
		}
		if syscall.Kill(pid, 0) != nil {
			ended = since()
		}
		time.Sleep(time.Millisecond)
	}
	after := mod()
	report(passIf(closed > 0 && ended > 0 && after.Equal(atClose)), "H-L18", fmt.Sprintf(
		"server stop: the socket is gone after %s, the process after %s; session.json is not written after the socket is gone: %v",
		closed, ended, after.Equal(atClose)), where)
	return ended > 0
}

func hL17(l *lab) {
	where := at(serverGo, "func scrub(")
	// launchd's environment, and the names a serve in a pane would carry
	bare := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	for _, kv := range l.env {
		if k, _, _ := strings.Cut(kv, "="); slices.Contains([]string{"HOME", "USER", "LOGNAME", "SHELL", "TMPDIR"}, k) {
			bare = append(bare, kv)
		}
	}
	environ := append(slices.Clone(bare), "OBOR_ROLE=lead", "CLAUDECODE=1", "HC_TERMINAL_ID=t9", "HERDR_PANE_ID=w99:p99")
	if err := l.serveStarts(1, environ); err != nil {
		report("FAIL", "H-L17", "a start with launchd's environment: "+err.Error(), where)
		return
	}
	pane, err := l.workspace("srv", l.lane)
	if err == nil {
		err = l.waitPrompt(pane)
	}
	file := filepath.Join(l.root, "pane-env")
	if err == nil {
		_, err = l.shell(pane, "env > "+file, 15*time.Second)
	}
	if err != nil {
		report("FAIL", "H-L17", "the pane's environment: "+err.Error(), where)
		return
	}
	b, _ := os.ReadFile(file)
	var path, foreign []string
	for _, kv := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(kv, "=")
		if k == "PATH" {
			path = pathDirs(v)
		}
		if project.ForeignIdentity(terminal.Herdr.Name, k) || v == "w99:p99" {
			foreign = append(foreign, k)
		}
	}
	said, _ := outputEnv(30*time.Second, bare, os.Getenv("SHELL"), "-l", "-i", "-c", "echo PATH=$PATH")
	_, said, _ = strings.Cut(said, "PATH=")
	login := pathDirs(firstLine(said))
	report(passIf(len(path) > 0 && slices.Equal(path, login) && len(foreign) == 0), "H-L17", fmt.Sprintf(
		"a server started with launchd's PATH: a pane's PATH is the user's login shell's: %v (%d directories); other identities in its environment: %s",
		slices.Equal(path, login), len(path), orNone(strings.Join(foreign, " "))), where)

	screen := filepath.Join(l.root, "client-screen")
	f, err := os.Create(screen)
	if err != nil {
		report("FAIL", "H-L17", "client: "+err.Error(), where)
		return
	}
	defer f.Close()
	server := l.sessionServers()
	v, err := fitStart(l.env, l.root, f, 120, 40, l.herdr, "--session", l.session)
	if err != nil {
		report("FAIL", "H-L17", "client: "+err.Error(), where)
		return
	}
	drew := poll(15*time.Second, func() bool { b, _ := os.ReadFile(screen); return strings.Contains(string(b), "srv") })
	v.stop()
	_, ping := l.call("ping", nil, 5*time.Second)
	report(passIf(drew && ping == nil && slices.Equal(server, l.sessionServers())), "H-L17", fmt.Sprintf(
		"a client attaches later and draws the workspace: %v; the same server answers after it ended: %v", drew,
		ping == nil && slices.Equal(server, l.sessionServers())), where)
}

// pathDirs are the directories of a PATH but fnm's, which each shell makes anew.
func pathDirs(path string) []string {
	return slices.DeleteFunc(strings.Split(path, ":"), func(d string) bool { return strings.Contains(d, "/fnm_multishells/") })
}
