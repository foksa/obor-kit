//go:build conformance

// The role pane rows on Rex (`make conformance TIER=live KIND=rex`, after the REX rows; ROLES=1: these alone, about
// four minutes): this tree's own `obor serve` and `obor restart` open the pane of a role agent that has none, on a
// throwaway Rex server and a scratch project whose role panes were never made.
//
//	RX-P1  a brief to a role agent opens one pane in a roles tab, labelled with its name, and the agent starts there
//	RX-P2  a second brief to it goes to that agent: no second pane, no second start
//	RX-P3  a review's start opens the reviewer's pane, as RX-P1
//	RX-P4  obor restart of a role agent opens its pane, as RX-P1; a second restart opens none
//	RX-P5  Rex restarted while serve runs, a brief right after to an agent that has no pane: none is placed while the
//	       terminal connection is younger than serve's wait, then one
//	RX-P6  the same restart, a brief to an agent whose pane Rex brings back: one pane, the agent started on the brief
//
// Everything runs in a scratch dir: HOME, TMPDIR, OBOR_STATE_HOME (its own project list, notifications off), the Rex
// server and the project. The `rex` on serve's PATH is a script that names the scratch server and --autostart=false, so no call
// reaches the person's; `launchctl` there does nothing. The agent is the stub (stubmcp's agent) under the name claude:
// no model is called. These rows only observe: a failing one prints the panes and serve's last log lines.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"obor/internal/app/port"
	"obor/internal/rex"
	"obor/internal/terminal"
)

const (
	// rolesWait is serve's wait for a terminal's panes after it connects (app.Options.Gone's default).
	rolesWait = time.Minute
	// rolesPass is serve's tick (30 s) and a margin: a start that waits happens within it once it is due.
	rolesPass = 45 * time.Second
)

// rolesLab is the scratch project with its own serve on a throwaway Rex server.
type rolesLab struct {
	*lab
	rx    *rexLab
	env   []string // serve's and every obor command's
	obor  string   // this tree's obor
	log   string   // serve's output
	serve *exec.Cmd
	ended chan struct{} // closed once serve ended
}

// rexRoles runs the RX-P rows with the rex CLI bin.
func rexRoles(bin string) {
	fail := func(what string, err error) { report("FAIL", "RX-P", what+": "+err.Error(), rexPlan) }
	root, err := os.MkdirTemp("/tmp", "obrp-") // /tmp: a unix socket's path is short
	if err != nil {
		fail("no scratch dir", err)
		return
	}
	root, _ = filepath.EvalSymlinks(root)
	r := &rolesLab{lab: &lab{kind: "claude", root: root, kit: filepath.Join(root, "kit"), main: filepath.Join(root, "proj"),
		lane: filepath.Join(root, "proj-wt", "L-01")}, rx: &rexLab{root: filepath.Join(root, "rx"), restore: true}}
	r.rx.sock, r.rx.state = filepath.Join(r.rx.root, "s.sock"), filepath.Join(r.rx.root, "state")
	defer r.end()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		<-sig
		r.end()
		os.Exit(130)
	}()
	if v, err := output(15*time.Second, bin, "version"); err == nil {
		out.note("rex " + firstLine(v))
	}
	if err := r.setup(bin); err != nil {
		fail("scratch setup", err)
		return
	}
	if err := r.rx.start(); err != nil {
		fail("no scratch server", err)
		return
	}
	connected := time.Now()
	if err := r.startServe(); err != nil {
		fail("obor serve", err)
		return
	}
	if ps, err := r.panes(); err != nil || len(ps) > 0 {
		fail("before the rows", fmt.Errorf("panes %v (%v), want none", ps, err))
		return
	}
	time.Sleep(time.Until(connected.Add(rolesWait + 5*time.Second))) // the first rows are on an old connection

	deepDive, ok := r.briefRow()
	r.reviewRow()
	r.restartRow()
	r.waitRows(deepDive, ok)
}

// setup makes the kits, the project with its roles, the scratch home and the environment.
func (r *rolesLab) setup(bin string) error {
	if err := r.makeKit(); err != nil {
		return err
	}
	kit, err := r.realKit()
	if err != nil {
		return err
	}
	r.obor = filepath.Join(kit, "bin", "obor-real")
	for _, d := range []string{"templates", "skills", "VERSION"} { // what serve reads of the kit
		src, err := filepath.Abs(d)
		if err != nil {
			return err
		}
		if err := os.Symlink(src, filepath.Join(kit, d)); err != nil {
			return err
		}
	}
	if err := r.makeProject(); err != nil {
		return err
	}
	if err := r.addRoles(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.rx.root, 0o700); err != nil {
		return err
	}
	if err := r.rx.setup(bin); err != nil {
		return err
	}

	home, tools := filepath.Join(r.root, "home"), filepath.Join(r.root, "tools")
	path := tools + ":/usr/bin:/bin:/usr/sbin:/sbin"
	if jq, err := exec.LookPath("jq"); err == nil {
		path += ":" + filepath.Dir(jq)
	}
	files := map[string]string{
		filepath.Join(tools, "rex"): "#!/bin/sh\n[ \"$1\" = --autostart=false ] && shift\nexec " + shq(r.rx.bin) +
			" -S " + shq("unix://"+r.rx.sock) + " --autostart=false \"$@\"\n",
		filepath.Join(tools, "claude"): "#!/bin/sh\n[ \"$1\" = --version ] && { echo '0.0.0 (obor stub)'; exit 0; }\nexec " +
			shq(filepath.Join(r.kit, "bin", "obor-stub")) + " agent \"$@\"\n",
		filepath.Join(tools, "launchctl"): "#!/bin/sh\nexit 113\n",
		filepath.Join(home, ".zshrc"):     "export HOME=" + shq(home) + " PATH=" + shq(path) + "\n",
		filepath.Join(home, ".obor", "settings.json"): `{"notifications": {"kinds": {"needs_you": false, "dialog": false, ` +
			`"lead_asks": false, "idle": false, "restart_failed": false, "terminal_gone": false, "internet_open": false, "plugin": false}}}`,
		filepath.Join(r.main, ".obor", "state", "terminal-kind"): terminal.Rex.Name + "\n",
	}
	for file, text := range files {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
			return err
		}
	}
	for _, kv := range r.rx.env {
		if k, _, _ := strings.Cut(kv, "="); !slices.Contains([]string{"HOME", "PATH", "SHELL", "TMPDIR"}, k) {
			r.env = append(r.env, kv)
		}
	}
	tmp := filepath.Join(r.root, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	r.env = append(r.env, "HOME="+home, "TMPDIR="+tmp, "ZDOTDIR="+home, "SHELL=/bin/zsh", "PATH="+path,
		"OBOR_STATE_HOME="+filepath.Join(home, ".obor"), "OBOR_PLUGIN_ROOT="+kit, "OBOR_NO_SELF_HOST=1",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	// the server's blocks inherit its environment: the scratch home's, and nothing that names obor
	r.rx.env = slices.DeleteFunc(slices.Clone(r.env), func(kv string) bool { return strings.HasPrefix(kv, "OBOR_") })
	r.rx.env = append(r.rx.env, "OBOR_STATE_HOME="+filepath.Join(home, ".obor"))
	r.rx.cl.Env, r.rx.cl.Kinds = r.rx.env, r.kinds
	r.log = filepath.Join(r.root, "serve.log")
	return nil
}

// addRoles configures the rows' role agents in the scratch project, committed.
func (r *rolesLab) addRoles() error {
	file := filepath.Join(r.main, ".obor", "config.json")
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	doc["agents"].(map[string]any)["roles"] = map[string]any{"integrator": "haiku", "reviewer": "haiku", "deep_dive": "haiku",
		"advisor": map[string]any{"model": "haiku", "write": []string{"docs/research/"}}}
	if b, err = json.MarshalIndent(doc, "", "  "); err != nil {
		return err
	}
	if err := os.WriteFile(file, b, 0o644); err != nil {
		return err
	}
	o, err := output(time.Minute, "git", "-C", r.main, "-c", "user.name=obor-conformance", "-c",
		"user.email=conformance@obor.invalid", "-c", "commit.gpgsign=false", "commit", "-qam", "roles")
	if err != nil {
		return fmt.Errorf("git commit: %v: %s", err, firstLine(o))
	}
	return nil
}

// startServe runs the tree's obor serve for the scratch project until its running line.
func (r *rolesLab) startServe() error {
	f, err := os.Create(r.log)
	if err != nil {
		return err
	}
	r.serve = exec.Command(r.obor, "serve")
	r.serve.Dir, r.serve.Env, r.serve.Stdout, r.serve.Stderr = r.main, r.env, f, f
	r.serve.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := r.serve.Start(); err != nil {
		f.Close()
		return err
	}
	r.ended = make(chan struct{})
	go func() { _ = r.serve.Wait(); f.Close(); close(r.ended) }()
	if !poll(30*time.Second, func() bool { return strings.Contains(r.serveLog(0), "obor serve: running") }) {
		return errors.New("no running line in 30 s: " + r.serveLog(5))
	}
	return nil
}

// end stops serve and the server, says what is left of the run, and removes the scratch dir (KEEP=1 keeps it).
// It runs once: an interrupt's call and the run's own do not meet.
func (r *rolesLab) end() { r.closeOnce.Do(r.endNow) }

func (r *rolesLab) endNow() {
	if r.ended != nil {
		_ = syscall.Kill(-r.serve.Process.Pid, syscall.SIGTERM)
		select {
		case <-r.ended:
		case <-time.After(20 * time.Second):
			_ = syscall.Kill(-r.serve.Process.Pid, syscall.SIGKILL)
			<-r.ended
		}
	}
	r.rx.stop()
	var left []proc
	poll(5*time.Second, func() bool { left = r.stragglers(); return len(left) == 0 })
	for _, p := range left {
		report("WARN", "RX-P cleanup", fmt.Sprintf("pid %d still runs: %s", p.pid, p.command), rexPlan)
	}
	if os.Getenv("KEEP") == "1" {
		out.note("rex roles: scratch dir kept (KEEP=1): " + r.root)
		return
	}
	os.RemoveAll(r.root)
	out.note(fmt.Sprintf("rex roles: serve and the scratch server stopped, %d processes left, %s removed", len(left), r.root))
}

// serveLog is serve's last n log lines (0: all).
func (r *rolesLab) serveLog(n int) string {
	b, _ := os.ReadFile(r.log)
	if n == 0 {
		return string(b)
	}
	return tail(string(b), n)
}

// run is one obor command in the scratch project, as the owner types it.
func (r *rolesLab) run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.obor, args...)
	cmd.Dir, cmd.Env = r.main, r.env
	b, err := cmd.CombinedOutput()
	if err != nil {
		return string(b), fmt.Errorf("obor %s: %v: %s", strings.Join(args, " "), err, tail(string(b), 4))
	}
	return string(b), nil
}

// panes are the server's terminal blocks, read by obor's adapter.
func (r *rolesLab) panes() ([]port.Pane, error) {
	s, err := rex.Panes{C: r.rx.cl}.Snapshot(context.Background())
	return s.Panes, err
}

// labelled are the panes labelled agent.
func (r *rolesLab) labelled(agent string) []port.Pane {
	ps, _ := r.panes()
	return slices.DeleteFunc(ps, func(p port.Pane) bool { return p.Label != agent })
}

// window is the label of the window that holds block ("": none does).
func (r *rolesLab) window(block string) string {
	var list struct {
		Sessions []rex.Session `json:"sessions"`
	}
	b, err := r.rx.rex("api", "call", "session.list", "{}")
	if err != nil || json.Unmarshal([]byte(b), &list) != nil {
		return ""
	}
	for _, s := range list.Sessions {
		var v struct {
			Windows []struct {
				Label  string `json:"label"`
				Layers []struct {
					Blocks []rex.Block `json:"blocks"`
				} `json:"layers"`
			} `json:"windows"`
		}
		b, err := r.rx.rex("api", "call", "session.view", fmt.Sprintf(`{"session_id":%q}`, s.ID))
		if err != nil || json.Unmarshal([]byte(b), &v) != nil {
			continue
		}
		for _, w := range v.Windows {
			for _, l := range w.Layers {
				if slices.ContainsFunc(l.Blocks, func(b rex.Block) bool { return b.ID == block }) {
					return w.Label
				}
			}
		}
	}
	return ""
}

// starts are the stub agent's starts in pane whose argv holds text.
func (r *rolesLab) starts(pane, text string) int {
	n := 0
	for _, rec := range r.records("agent", "") {
		if rec.Env["OBOR_PANE"] == pane && strings.Contains(strings.Join(rec.Argv, "\n"), text) {
			n++
		}
	}
	return n
}

// typed is whether a line with text reached a running stub agent in pane.
func (r *rolesLab) typed(pane, text string) bool {
	return slices.ContainsFunc(r.records("agentline", "*"), func(rec record) bool {
		return rec.Env["OBOR_PANE"] == pane && strings.Contains(rec.Stdin, text)
	})
}

// opened waits up to d for agent's one pane with its agent idle there, started with text in its argv: the pane, or
// what is wrong.
func (r *rolesLab) opened(agent, text string, d time.Duration) (port.Pane, error) {
	var ps []port.Pane
	up := poll(d, func() bool {
		ps = r.labelled(agent)
		return len(ps) > 1 || len(ps) == 1 && ps[0].Agent == "claude" && ps[0].Ready()
	})
	switch {
	case len(ps) != 1:
		return port.Pane{}, fmt.Errorf("%d panes labelled %s, want 1", len(ps), agent)
	case !up:
		return ps[0], fmt.Errorf("pane %s: status %q, agent %q after %s, want an idle agent", ps[0].ID, ps[0].Status, ps[0].Agent, d)
	}
	if w := r.window(ps[0].ID); !strings.HasPrefix(w, "roles") {
		return ps[0], fmt.Errorf("pane %s is in window %q, want a roles tab", ps[0].ID, w)
	}
	if n := r.starts(ps[0].ID, text); n != 1 {
		return ps[0], fmt.Errorf("%d agent starts in pane %s with %q in the arguments, want 1", n, ps[0].ID, text)
	}
	return ps[0], nil
}

// said reports row id: PASS with fact, or FAIL with err, the panes and serve's last log lines.
func (r *rolesLab) said(id, fact, where string, err error) bool {
	if err == nil {
		report("PASS", id, fact, where)
		return true
	}
	var ps []string
	all, perr := r.panes()
	for _, p := range all {
		ps = append(ps, fmt.Sprintf("%s %q group %q status %q agent %q cwd %s", p.ID, p.Label, p.Group, p.Status, p.Agent, p.Cwd))
	}
	report("FAIL", id, fmt.Sprintf("%v; panes (%v): %s; serve's log: %s", err, orOK(perr), orNone(strings.Join(ps, ", ")),
		r.serveLog(12)), where)
	return false
}

// briefRow is RX-P1 and RX-P2, on the deep dive's agent: its pane, and whether both hold.
func (r *rolesLab) briefRow() (port.Pane, bool) {
	const agent = "cf-deep-dive"
	where := at("internal/app/deliver.go", "func (a *App) routeOf")
	t0 := time.Now()
	reply, err := r.run("brief", agent, "first brief")
	var p port.Pane
	if err == nil {
		p, err = r.opened(agent, "first brief", rolesPass)
	}
	if !r.said("RX-P1", fmt.Sprintf("%q: one pane in the roles tab after %.0fs, %s started there on the brief", firstLine(reply),
		time.Since(t0).Seconds(), agent), where, err) {
		return p, false
	}
	reply, err = r.run("brief", agent, "second brief")
	if err == nil && !poll(rolesPass, func() bool { return r.typed(p.ID, "second brief") }) {
		err = fmt.Errorf("the second brief did not reach the agent in pane %s in %s", p.ID, rolesPass)
	}
	if q, e := r.opened(agent, "", 15*time.Second); err == nil && (e != nil || q.ID != p.ID) {
		err = fmt.Errorf("after the second brief: pane %s, was %s (%v)", q.ID, p.ID, e)
	}
	return p, r.said("RX-P2", fmt.Sprintf("%q: the running agent got it, still one pane and one start", firstLine(reply)), where, err)
}

// reviewRow is RX-P3.
func (r *rolesLab) reviewRow() {
	const agent = "cf-rev"
	t0 := time.Now()
	reply, err := r.run("review", "start")
	if err == nil {
		_, err = r.opened(agent, "", rolesPass)
	}
	r.said("RX-P3", fmt.Sprintf("%q: one pane in the roles tab after %.0fs, %s started there", firstLine(reply),
		time.Since(t0).Seconds(), agent), at("internal/app/review.go", "func (a *App) fireReview"), err)
}

// restartRow is RX-P4.
func (r *rolesLab) restartRow() {
	const agent = "cf-int"
	reply, err := r.run("restart", agent)
	var p port.Pane
	if err == nil {
		p, err = r.opened(agent, "", 15*time.Second)
	}
	if err == nil {
		_, err = r.run("restart", agent, "--fresh")
	}
	if err == nil {
		var ps []port.Pane
		if !poll(15*time.Second, func() bool {
			ps = r.labelled(agent)
			return len(ps) == 1 && ps[0].ID == p.ID && ps[0].Ready() && r.starts(p.ID, "") == 2
		}) {
			err = fmt.Errorf("after a second restart: %d panes, %d starts in %s, want 1 and 2", len(ps), r.starts(p.ID, ""), p.ID)
		}
	}
	r.said("RX-P4", fmt.Sprintf("%q: one pane in the roles tab with the agent; a second restart starts it in that pane", tail(reply, 1)),
		at("cmd/obor/restart.go", "func roleAgentPlacer"), err)
}

// waitRows are RX-P5 (the advisor, whose pane was never made) and RX-P6 (the deep dive, whose pane deepDive Rex brings
// back; ok: RX-P1 and RX-P2 hold): the server stopped and started on its state while serve runs, a brief to each at once.
func (r *rolesLab) waitRows(deepDive port.Pane, ok bool) {
	const never, back = "cf-advisor", "cf-deep-dive"
	where := at("internal/app/workerstart.go", "func (a *App) waitsForPane")
	if n := len(r.labelled(never)); n > 0 {
		r.said("RX-P5", "", where, fmt.Errorf("%s has %d panes before the row, want none", never, n))
		return
	}
	r.rx.stop()
	started := time.Now() // serve connects to the new server after this
	if err := r.rx.start(); err != nil {
		r.said("RX-P5", "", where, fmt.Errorf("the server's second start: %v", err))
		return
	}
	if ok {
		if err := r.shellIsScratch(deepDive.ID); err != nil { // else its `claude` could be the person's
			report("SKIP", "RX-P6", err.Error(), where)
			ok = false
		}
	}
	// serve may not be connected to the new server yet: a brief recorded before that waits the same way
	reply, err := r.run("brief", never, "after the restart")
	var backReply string
	var backErr error
	if ok {
		backReply, backErr = r.run("brief", back, "after the restart")
	}
	briefed := time.Since(started)
	var first time.Duration // when the advisor's pane was first seen
	most := map[string]int{}
	for time.Since(started) < rolesWait+2*rolesPass { // two passes after the wait: a double would be there
		for _, agent := range []string{never, back} {
			most[agent] = max(most[agent], len(r.labelled(agent)))
		}
		if most[never] > 0 && first == 0 {
			first = time.Since(started)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err == nil {
		_, err = r.opened(never, "after the restart", time.Second)
	}
	switch {
	case err != nil:
	case most[never] != 1:
		err = fmt.Errorf("%s had %d panes at once", never, most[never])
	case first < rolesWait:
		err = fmt.Errorf("%s's pane was placed %.0fs after the server's start, before serve's wait of %s", never, first.Seconds(), rolesWait)
	}
	r.said("RX-P5", fmt.Sprintf("briefed %.0fs after Rex's restart (%q): no pane until %.0fs, then one and never two in %.0fs, the agent started there",
		briefed.Seconds(), firstLine(reply), first.Seconds(), time.Since(started).Seconds()), where, err)
	if !ok {
		return
	}
	if backErr == nil {
		_, backErr = r.opened(back, "after the restart", time.Second)
	}
	if backErr == nil && most[back] != 1 {
		backErr = fmt.Errorf("%s had %d panes at once", back, most[back])
	}
	r.said("RX-P6", fmt.Sprintf("%q: Rex brought its pane back, one pane and never two, the agent started there on the brief",
		firstLine(backReply)), where, backErr)
}

// shellIsScratch is nil when the shell Rex brought back in pane finds the stub as claude.
func (r *rolesLab) shellIsScratch(pane string) error {
	file, ctx := filepath.Join(r.root, "back.txt"), context.Background()
	if !poll(10*time.Second, func() bool { p, err := r.rx.cl.Pane(ctx, pane); return err == nil && p.Status == "" && p.Cwd != "" }) {
		return fmt.Errorf("pane %s did not come back at its shell", pane)
	}
	if err := r.rx.cl.Write(ctx, pane, "command -v claude > "+shq(file), true); err != nil {
		return err
	}
	var b []byte
	poll(10*time.Second, func() bool { b, _ = os.ReadFile(file); return len(b) > 0 })
	if got := strings.TrimSpace(string(b)); got != filepath.Join(r.root, "tools", "claude") {
		return fmt.Errorf("the shell in the pane Rex brought back finds claude at %q, not the stub: nothing is started there", got)
	}
	return nil
}
