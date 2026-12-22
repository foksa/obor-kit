//go:build conformance

// The agent console's probes (docs/research/agent-console-plan.md §2 Q1 and Q2; findings in
// docs/research/console-probes-dialogs.md), live only and run only when named:
//
//   - `make conformance TIER=live KIND=keys [TERMINAL=herdr|hc|rex]` (KEY-<terminal>, no model call): the key names
//     probeKeys lists, and one name no terminal knows, through each terminal's SendKeys (obor's adapter) into a shell
//     running `cat -vet` into a file: which bytes each name typed, and whether the unknown one is refused.
//   - `make conformance TIER=live KIND=dialogs TURN=1 [AGENTS=claude,codex,…] [TERMINAL=herdr|hc|rex]` (DLG-<dialog>,
//     model calls): per kind × terminal, the kind's trust, permission and question dialogs: the status and note the
//     terminal reports, the screen's last 30 lines, and what a digit alone, down + Enter, right + Enter, Escape and a
//     text with Enter do there. DIALOG_SCREENS=<dir> saves each dialog's screen, scrubbed of the user's identity, as
//     <kind>-<terminal>-<dialog>.txt.
//   - `make conformance TIER=live KIND=access TURN=1 [TERMINAL=herdr]` (ACCESS-<terminal>, model calls): agy's
//     file-access dialogs for a read, a write and an edit outside the workspace (a PreToolUse hook answering ask, P15),
//     their screens saved the same way as agy-<terminal>-access-{read,write,edit}.txt.
//
// Every agent runs interactively in a throwaway session (herdr: `obor-conf-dlg`; hc: `obor-probe-dlg`; Rex: a scratch
// server on its own socket), each start in a fresh scratch dir outside any obor project, through obor's own adapters
// (port.Control: Start, Prompt, SendKeys, Write, Pane, Screen). No obor-kit agent and no default session is touched.
// The kinds run with the flags that make them ask (docs/research/rex-probes.md R3): Claude in permission mode
// default, Codex `-a on-request -s read-only` with the user as reviewer, OpenCode with an opencode.json that asks for
// edits and shell commands, agy in accept-edits mode, pi as it is (it has no permission dialog).
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/hc"
	"obor/internal/herdr"
	"obor/internal/testkit"
)

const dlgPlan = "docs/research/console-probes-dialogs.md"

// probeTerminals are the terminals the probes run on, in order (TERMINAL names one).
var probeTerminals = []string{"herdr", "hc", "rex"}

// probeKinds are the kinds Q2 runs, in order (AGENTS names some, comma-separated).
var probeKinds = []string{"claude", "codex", "opencode", "pi", "agy"}

// probeTerm is one terminal's throwaway session: obor's adapter for it behind port.Control, a new shell pane in a dir,
// and the session's end.
type probeTerm struct {
	name    string
	c       port.PaneControl
	size    port.PaneSizer // the adapter's own Fit (port.Control hides it); nil: it sizes no pane
	root    string         // the scratch dir the probe's dirs go under
	newPane func(cwd string) (string, error)
	end     func()
}

// closer is a throwaway session's end as a lab the interrupt closes (interrupt.go).
type closer struct {
	once sync.Once
	fn   func()
}

func (c *closer) close() {
	c.once.Do(func() {
		c.fn()
		labsMu.Lock()
		delete(labs, c)
		labsMu.Unlock()
	})
}

// probes runs Q1 (keys) or Q2 (dialogs) on each terminal TERMINAL names (all three when unset).
func probes(which string, turn bool) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	stopped := make(chan struct{})
	go interrupt(sig, stopped, os.Stderr, os.Exit)
	defer signal.Stop(sig)
	terms := probeTerminals
	if t := os.Getenv("TERMINAL"); t != "" {
		terms = []string{t}
	}
	kinds := probeKinds
	if a := os.Getenv("AGENTS"); a != "" {
		kinds = strings.Split(a, ",")
	}
	plan := dlgPlan
	if which == "access" {
		plan = accessPlan
	}
	if (which == "dialogs" || which == "access") && !turn {
		report("SKIP", "DLG", "the dialog probes need TURN=1 (model calls)", plan)
		return
	}
	for _, name := range terms {
		id := "KEY-" + name
		switch which {
		case "dialogs":
			id = "DLG-" + name
		case "access":
			id = "ACCESS-" + name
		}
		pt, err := openTerm(name)
		if err != nil {
			report("SKIP", id, name+": no throwaway session: "+err.Error(), plan)
			continue
		}
		switch which {
		case "keys":
			keyProbe(pt)
		case "access":
			accessProbe(pt)
		default:
			for _, kind := range kinds {
				if _, err := exec.LookPath(kind); err != nil {
					report("SKIP", "DLG-trust", kind+" on "+name+": "+kind+" is not installed", dlgPlan)
					continue
				}
				dialogProbe(pt, kind)
			}
		}
		pt.end()
	}
}

// openTerm starts a throwaway session of terminal name.
func openTerm(name string) (*probeTerm, error) {
	bin, err := exec.LookPath(name)
	if err != nil && name == "rex" {
		if _, e := os.Stat(rexBundle); e == nil {
			bin, err = rexBundle, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s is not installed", name)
	}
	switch name {
	case "herdr":
		out.note("herdr " + herdrVersion(bin))
	case "hc":
		v, _ := output(15*time.Second, bin, "--version")
		out.note("hc " + versionOf(v))
	default:
		v, _ := output(15*time.Second, bin, "version")
		out.note(firstLine(v))
	}
	switch name {
	case "herdr":
		l, err := newLab("dlg", bin)
		if err != nil {
			if l != nil {
				l.close()
			}
			return nil, err
		}
		sock := &herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}
		c := port.Control(sock)
		return &probeTerm{name: name, c: c, size: sock, root: l.root, end: l.close, newPane: func(cwd string) (string, error) {
			return l.workspace(fmt.Sprintf("dlg-%d", l.seq.Add(1)), cwd)
		}}, nil
	case "hc":
		root, err := os.MkdirTemp("/tmp", "obd-") // a unix socket's path must stay under 104 bytes
		if err != nil {
			return nil, err
		}
		root, _ = filepath.EvalSymlinks(root)
		hl, err := newHCLab(bin, root, "dlg")
		end := &closer{fn: func() { cleanupSessions(root); hcStopAll(); os.RemoveAll(root) }}
		openLab(end)
		if err != nil {
			end.close()
			return nil, err
		}
		cl := &hc.Client{Path: hl.sock, Kinds: testkit.Kinds}
		home, _ := os.UserHomeDir()
		env := map[string]string{"XDG_CONFIG_HOME": envOr("XDG_CONFIG_HOME", filepath.Join(home, ".config")),
			"XDG_STATE_HOME": envOr("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))}
		return &probeTerm{name: name, c: port.Control(cl), size: cl, root: root, end: end.close, newPane: func(cwd string) (string, error) {
			t, err := hl.term(map[string]any{"keep": true, "no_parent": true, "cwd": cwd, "env": env})
			if err != nil {
				return "", err
			}
			if !poll(10*time.Second, func() bool { return strings.TrimSpace(hl.screen(t.Address)) != "" }) {
				return "", errors.New("the terminal's shell showed no prompt in 10 s")
			}
			return t.Address, nil
		}}, nil
	default: // rex
		root, err := os.MkdirTemp("/tmp", "obdr-")
		if err != nil {
			return nil, err
		}
		root, _ = filepath.EvalSymlinks(root)
		rl := &rexLab{root: filepath.Join(root, "rx")}
		rl.sock, rl.state = filepath.Join(rl.root, "s.sock"), filepath.Join(rl.root, "state")
		end := &closer{fn: func() { cleanupSessions(root); rl.stop(); os.RemoveAll(root) }}
		openLab(end)
		if err := rl.setup(bin); err != nil {
			end.close()
			return nil, err
		}
		if err := rl.start(); err != nil {
			end.close()
			return nil, err
		}
		cl := rl.cl
		cl.Kinds = testkit.Kinds
		return &probeTerm{name: name, c: port.Control(cl), size: cl, root: root, end: end.close, newPane: func(cwd string) (string, error) {
			return cl.Place(context.Background(), port.Placement{Kind: port.KindLane, Cwd: cwd,
				Project: port.PlaceProject{Name: "dlg", Root: root, MaxPanes: 8}})
		}}, nil
	}
}

// probeKeys are the key names Q1 sends, in order; probeUnknown is a name no terminal knows.
// left, right and shift+left are past the plan's list: OpenCode's permission choices are a row (Allow once, Always
// allow, Reject), and Codex holds a question behind shift+left ("⇧← to answer").
var probeKeys = []string{"up", "down", "left", "right", "shift+left", "tab", "space", "1", "2", "3", "4", "5", "6", "7", "8", "9"}

const probeUnknown = "nosuchkey"

// keyProbe is KEY-<terminal>: a shell pane runs `cat -vet > keys.txt`; each name is sent alone, then Enter, so the
// file holds one line per name (cat -vet: ESC as ^[, tab as ^I, the line's end as $); the unknown name is sent last.
func keyProbe(pt *probeTerm) {
	id := "KEY-" + pt.name
	where := at("internal/app/port/terminal.go", "KeyEnter = ") + ", " + adapterKeys(pt.name)
	ctx := context.Background()
	dir := filepath.Join(pt.root, "keys")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		report("FAIL", id, err.Error(), where)
		return
	}
	pane, err := pt.newPane(dir)
	if err != nil {
		report("FAIL", id, pt.name+": no pane: "+err.Error(), where)
		return
	}
	file := filepath.Join(dir, "keys.txt")
	if err := pt.c.Write(ctx, pane, "cat -vet > "+shq(file), true); err != nil {
		report("FAIL", id, pt.name+": Write of the cat line: "+err.Error(), where)
		return
	}
	if !poll(10*time.Second, func() bool { _, err := os.Stat(file); return err == nil }) {
		report("FAIL", id, pt.name+": cat did not start (no "+file+")", where)
		return
	}
	time.Sleep(500 * time.Millisecond)
	sent := append(append([]string{}, probeKeys...), probeUnknown)
	refused := map[string]string{}
	for _, k := range sent {
		if err := pt.c.SendKeys(ctx, pane, k); err != nil {
			refused[k] = firstLine(err.Error())
		}
		time.Sleep(150 * time.Millisecond)
		if err := pt.c.SendKeys(ctx, pane, port.KeyEnter); err != nil {
			report("FAIL", id, pt.name+": Enter refused: "+err.Error(), where)
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = pt.c.SendKeys(ctx, pane, "ctrl+d")
	var lines []string
	poll(5*time.Second, func() bool {
		b, _ := os.ReadFile(file)
		lines = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		return len(lines) >= len(sent)
	})
	var facts []string
	for i, k := range sent {
		got := "(no line)"
		if i < len(lines) {
			got = strings.TrimSuffix(lines[i], "$")
			if got == "" {
				got = "(nothing)"
			}
		}
		if why, ok := refused[k]; ok {
			got = "refused: " + why
			if i < len(lines) && strings.TrimSuffix(lines[i], "$") != "" {
				got += ", typed " + strings.TrimSuffix(lines[i], "$")
			}
		}
		facts = append(facts, fmt.Sprintf("%s → %s", k, got))
	}
	if len(lines) > len(sent) {
		facts = append(facts, fmt.Sprintf("%d more lines than names: %q", len(lines)-len(sent), lines[len(sent):]))
	}
	report("PASS", id, pt.name+": "+strings.Join(facts, "; "), where)
}

// adapterKeys is where terminal name's adapter maps obor's key names.
func adapterKeys(name string) string {
	switch name {
	case "herdr":
		return at("internal/herdr/socket.go", "func herdrKeys")
	case "hc":
		return at("internal/hc/control.go", "func hcKeys")
	}
	return at("internal/rex/control.go", "func rexKeys")
}

// dialogArgs are the args each kind starts with: the flags that make it ask, its cheapest model.
func dialogArgs(kind string) []string {
	switch kind {
	case "claude":
		return []string{"--model", "haiku", "--permission-mode", "default", "--strict-mcp-config"}
	case "codex":
		return []string{"-m", "gpt-6-luna", "-a", "on-request", "-s", "read-only", "-c", `approvals_reviewer="user"`,
			"-c", "check_for_update_on_startup=false"}
	case "opencode":
		return nil // its TUI takes no model flag: the scratch dir's opencode.json names it (fresh)
	case "pi":
		return []string{"--model", piLiveModel, "--offline", "--no-session"}
	case "agy":
		m, _ := agyModel(os.Getenv, agyModels)
		return []string{"--model", m, "--mode", "accept-edits"}
	}
	return nil
}

// dialogEnv is the env line's names: each kind's update check off, pi's credential.
func dialogEnv(kind string) map[string]string {
	env := map[string]string{}
	for k, v := range hcUpdatesOff {
		env[k] = v
	}
	if kind == "pi" {
		if home, _ := os.UserHomeDir(); home != "" {
			if a, err := piAuthOf(piAgentDir(home, os.Getenv), piLiveModel, cleanEnv(), os.Getenv, piAuthCheckRun); err == nil {
				for k, v := range a.Vars {
					env[k] = v
				}
			}
		}
	}
	return env
}

// dlgRun is one kind on one terminal: its pane, its fresh dirs, its agent.
type dlgRun struct {
	pt   *probeTerm
	kind string
	k    agents.Kind
	pane string
	n    int
	dir  string // the agent's dir now
	// prep writes the files the next start's workspace needs before the agent starts (nil: none): it runs on fresh's
	// dir before the env line and the start.
	prep func(dir string) error
	// argv replaces the kind's dialog probe args for the next start (nil: dialogArgs); env is added to dialogEnv's.
	argv []string
	env  map[string]string
}

// seen is one dialog as the terminal showed it: the status and note while it was up, whether it ever said blocked,
// and the screen's last 30 lines.
type seen struct {
	status, note string
	blocked      bool
	screen       string
}

func (s seen) String() string {
	b := "not reported"
	if s.blocked {
		b = "reported blocked"
	}
	return fmt.Sprintf("%s (status %s, note %q)", b, orNone(s.status), s.note)
}

func (r *dlgRun) ctx() context.Context { return context.Background() }

// now is the pane as the terminal reports it now.
func (r *dlgRun) now() port.Pane {
	p, _ := r.pt.c.Pane(r.ctx(), r.pane)
	return p
}

// screen is the pane's visible screen, its last 30 lines.
func (r *dlgRun) screen() string {
	// The whole visible screen (a full-screen TUI's bottom rows may be blank); herdr returns nothing for 0 lines.
	s, _ := r.pt.c.Screen(r.ctx(), r.pane, 200)
	return lastN(s, 30)
}

// lastN is s's last n lines, trailing blank lines dropped.
func lastN(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n") + "\n"
}

// atShell: the pane's shell has the foreground again (the agent exited).
func (r *dlgRun) atShell() bool {
	pi, err := r.pt.c.ProcessInfo(r.ctx(), r.pane)
	return err == nil && pi.AtShell()
}

// fresh makes a new scratch dir for the next start: a git repo the agent has never seen (so it asks for trust), with
// OpenCode's opencode.json that asks for edits and shell commands.
func (r *dlgRun) fresh() (string, error) {
	r.n++
	d := filepath.Join(r.pt.root, "w", fmt.Sprintf("%s-%d", r.kind, r.n))
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	if o, err := output(15*time.Second, "git", "-C", d, "init", "-q"); err != nil {
		return "", fmt.Errorf("git init: %v %s", err, o)
	}
	if r.kind == "opencode" {
		cfg := `{"$schema": "https://opencode.ai/config.json", "model": "opencode-go/deepseek-v4.1-flash",
  "permission": {"edit": "ask", "bash": "ask", "webfetch": "ask"}}` + "\n"
		if err := os.WriteFile(filepath.Join(d, "opencode.json"), []byte(cfg), 0o644); err != nil {
			return "", err
		}
	}
	if r.prep != nil {
		if err := r.prep(d); err != nil {
			return "", err
		}
	}
	return d, nil
}

// start starts the kind in a fresh dir through the adapter's Start: the pane's shell is moved there first (the env
// line). err matches port.NotReady when the agent waits at a startup dialog.
func (r *dlgRun) start() (port.Pane, error) {
	d, err := r.fresh()
	if err != nil {
		return port.Pane{}, err
	}
	r.dir = d
	env := dialogEnv(r.kind)
	for k, v := range r.env {
		env[k] = v
	}
	if err := r.pt.c.Write(r.ctx(), r.pane, "cd "+shq(d)+" && "+exports(env)+" && clear", true); err != nil {
		return port.Pane{}, err
	}
	poll(10*time.Second, r.atShell)
	time.Sleep(300 * time.Millisecond)
	// A pane whose agent just exited reads busy until the terminal sees its shell again (PaneBusy): retried, as the
	// lab's start does.
	argv := dialogArgs(r.kind)
	if r.argv != nil {
		argv = r.argv
	}
	if r.kind == "claude" {
		argv = claudeArgs(argv)
	}
	var p port.Pane
	poll(30*time.Second, func() bool {
		p, err = r.pt.c.Start(r.ctx(), port.AgentStart{Pane: r.pane, Label: fmt.Sprintf("dlg-%s-%d", r.kind, r.n), Kind: r.kind,
			Program: agents.Programs(r.k)[0], Argv: argv, Bound: 45 * time.Second})
		if port.PaneBusy(err) {
			time.Sleep(time.Second)
			return false
		}
		return true
	})
	return p, err
}

// quit ends the agent: the kind's quit recipe, then ctrl+c.
func (r *dlgRun) quit() {
	if r.atShell() {
		return
	}
	st := r.k.Stop()
	_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc)
	time.Sleep(300 * time.Millisecond)
	_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyCtrlU)
	_ = r.pt.c.Write(r.ctx(), r.pane, st.Quit, true)
	if poll(10*time.Second, r.atShell) {
		return
	}
	for range 4 {
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyCtrlC)
		if poll(4*time.Second, r.atShell) {
			return
		}
	}
}

// look is the dialog now on screen: waits up to d for the terminal to say blocked or the screen to show a dialog
// (onScreen), then reads the status, note and screen once the screen has been still for a second.
func (r *dlgRun) look(d time.Duration, onScreen func(string) bool) (seen, bool) {
	var s seen
	up := poll(d, func() bool {
		p := r.now()
		if p.Status == "blocked" {
			s.blocked = true
		}
		return p.Status == "blocked" || onScreen(r.screen())
	})
	if !up {
		return s, false
	}
	prev := ""
	poll(5*time.Second, func() bool {
		cur := r.screen()
		still := cur == prev
		prev = cur
		time.Sleep(500 * time.Millisecond)
		return still
	})
	p := r.now()
	s.status, s.note, s.screen = p.Status, p.Note, r.screen()
	if p.Status == "blocked" {
		s.blocked = true
	}
	return s, true
}

// after is what the pane shows d after keys: the agent exited, the dialog is still up, or it closed (and the status
// then).
func (r *dlgRun) after(d time.Duration, still func(string) bool) string {
	time.Sleep(d)
	switch {
	case r.atShell():
		return "the agent exited"
	case still(r.screen()):
		return "the dialog is still up (status " + orNone(r.now().Status) + ")"
	}
	return "the dialog closed (status " + orNone(r.now().Status) + ", screen ends " + tail(r.screen(), 2) + ")"
}

// save writes the dialog's screen to DIALOG_SCREENS/<kind>-<terminal>-<dialog>.txt when DIALOG_SCREENS is set.
func (r *dlgRun) save(dialog string, s seen) {
	dir := os.Getenv("DIALOG_SCREENS")
	if dir == "" || s.screen == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%s-%s.txt", r.kind, r.pt.name, dialog)), []byte(scrub(s.screen)), 0o644)
	}
}

var (
	emailRE  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	macTmpRE = regexp.MustCompile(`/private/var/folders/[^/\s]+/[^/\s]+/T/`) // macOS's per-user TMPDIR
)

// scrub is a screen as test data: the person's identity replaced (an e-mail address an agent's banner shows, the user
// and host names of a shell prompt, the home dir) and the temp dir's per-user prefix cut to /tmp/.
func scrub(s string) string {
	s = emailRE.ReplaceAllString(s, "user@example.com")
	if h, err := os.Hostname(); err == nil && h != "" {
		if net.ParseIP(h) == nil { // a host named by its address has no short name: its first number is any number
			h = strings.Split(h, ".")[0]
		}
		s = strings.ReplaceAll(s, h, "host")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		s = strings.ReplaceAll(s, home, "~")
	}
	if u := os.Getenv("USER"); u != "" {
		s = strings.ReplaceAll(s, u, "user")
	}
	return macTmpRE.ReplaceAllString(s, "/tmp/")
}

// dialogRE is the text of an open dialog on any kind's screen: a numbered choice list or a dialog's own words, none of
// which the typed start line carries (its argv says --permission-mode, approvals_reviewer).
var dialogRE = regexp.MustCompile(`(?im)(^\s*[❯›>▶→│┃]?\s*1[.)]\s+\S|trust (this|the)|do you want|allow (once|always)|approve\b|permission required|esc to (cancel|dismiss)|enter to (select|confirm|submit)|\bdeny\b|\breject\b|⇧← to answer)`)

func onDialog(s string) bool { return dialogRE.MatchString(s) }

// dialogProbe is the three dialogs of kind on pt: DLG-trust, DLG-permission, DLG-question.
func dialogProbe(pt *probeTerm, kind string) {
	k, ok := testkit.Kinds().Lookup(kind)
	if !ok {
		report("SKIP", "DLG-trust", kind+": no such kind", dlgPlan)
		return
	}
	r := &dlgRun{pt: pt, kind: kind, k: k}
	home := filepath.Join(pt.root, "w")
	if err := os.MkdirAll(home, 0o755); err != nil {
		report("FAIL", "DLG-trust", err.Error(), dlgPlan)
		return
	}
	pane, err := pt.newPane(home)
	if err != nil {
		report("FAIL", "DLG-trust", kind+" on "+pt.name+": no pane: "+err.Error(), dlgPlan)
		return
	}
	r.pane = pane
	if !r.trust() {
		r.quit()
		return
	}
	r.permission()
	r.question()
	r.quit()
}

// trust is DLG-trust: three starts in fresh dirs, each at the startup dialog: Escape, then down + Enter, then the
// digit 1. It leaves the third start's agent running when it came up; false when none did.
func (r *dlgRun) trust() bool {
	id, who := "DLG-trust", r.kind+" on "+r.pt.name
	where := at("internal/agents/agents.go", "func TrustDialog") + ", " + dlgPlan
	startAt := func() (seen, bool, error) {
		p, err := r.start()
		if err == nil && p.Ready() && !agents.TrustDialog(r.screen()) {
			return seen{}, false, nil
		}
		if err != nil && !port.NotReady(err) {
			if s, up := r.look(5*time.Second, onDialog); up {
				return s, true, nil
			}
			return seen{}, false, err
		}
		s, up := r.look(20*time.Second, onDialog)
		return s, up, nil
	}
	s, up, err := startAt()
	if err != nil {
		report("FAIL", id, fmt.Sprintf("%s: the start failed: %v; screen: %s", who, err, tail(r.screen(), 6)), where)
		return false
	}
	if !up {
		report("PASS", id, who+": no startup dialog in a fresh git dir (the agent came up ready)", where)
		return true
	}
	r.save("trust", s)
	still := func(cur string) bool { return firstDialogLine(cur) == firstDialogLine(s.screen) }
	_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc)
	esc := r.after(3*time.Second, still)
	r.quit()

	var arrows string
	if _, up2, err := startAt(); err != nil || !up2 {
		arrows = fmt.Sprintf("no dialog at the second start (%v)", orOK(err))
	} else {
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, "down")
		time.Sleep(300 * time.Millisecond)
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEnter)
		arrows = r.after(4*time.Second, still)
	}
	r.quit()

	var digit string
	if _, up3, err := startAt(); err != nil || !up3 {
		digit = fmt.Sprintf("no dialog at the third start (%v)", orOK(err))
	} else {
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, "1")
		digit = r.after(4*time.Second, still)
	}
	ready := poll(30*time.Second, func() bool { return r.now().Ready() && !still(r.screen()) })
	if !ready && !r.atShell() { // the digit did not answer it: answer as obor's start does
		keys := []string{port.KeyEnter}
		if r.kind == agents.Default {
			keys = []string{"down", port.KeyEnter}
		}
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, keys...)
		ready = poll(30*time.Second, func() bool { return r.now().Ready() })
		digit += "; answered with " + strings.Join(keys, ", ") + " after it"
	}
	report("PASS", id, fmt.Sprintf("%s: %s; first dialog line %q; Escape: %s; down+Enter: %s; 1: %s; text: not tried (no free-text choice)",
		who, s, firstDialogLine(s.screen), esc, arrows, digit), where)
	if !ready {
		report("FAIL", "DLG-permission", who+": no ready agent after the trust dialog: "+tail(r.screen(), 6), where)
		return false
	}
	return true
}

// firstDialogLine is the first line of screen that looks like a dialog's (dialogRE), trimmed: a dialog's identity
// between two reads.
func firstDialogLine(screen string) string {
	for _, l := range strings.Split(screen, "\n") {
		if dialogRE.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// newDialogLine is the first line of cur that looks like a dialog's (dialogRE) and is not a line of before, trimmed;
// "" when none.
func newDialogLine(before, cur string) string {
	old := map[string]bool{}
	for _, l := range strings.Split(before, "\n") {
		old[strings.TrimSpace(l)] = true
	}
	for _, l := range strings.Split(cur, "\n") {
		if t := strings.TrimSpace(l); dialogRE.MatchString(l) && !old[t] {
			return t
		}
	}
	return ""
}

// turnEnd waits for the agent's turn to end: ready again, no dialog up (an answered dialog's turn ends on its own).
func (r *dlgRun) turnEnd(d time.Duration) bool {
	return poll(d, func() bool { p := r.now(); return p.Ready() && p.Status != "blocked" })
}

// prompt types text into the ready agent through the guarded Prompt, as serve does.
func (r *dlgRun) prompt(text string) error {
	wait := 60 * time.Second
	for i := 0; i < 3 && !r.turnEnd(wait); i++ {
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc) // a dialog the last answer left up
		wait = 10 * time.Second
	}
	_, err := r.pt.c.Prompt(r.ctx(), r.pane, text, false)
	return err
}

// dlgAnswer is one dialog instance: the prompt that opens it, then keys (or text with Enter); what the pane shows
// after, and what the turn did (the reply's mark, or a file the command made).
type dlgAnswer struct {
	name  string   // "1", "down+Enter", "Escape", "text"
	keys  []string // keys sent; none: text
	text  string
	check func() string // what the turn did, read after it
}

// instance opens one dialog with prompt and answers it; the first one's look is returned too.
func (r *dlgRun) instance(prompt string, a dlgAnswer) (seen, bool, string) {
	before := r.screen()
	if err := r.prompt(prompt); err != nil {
		return seen{}, false, "the prompt was refused: " + err.Error()
	}
	// Up: the terminal says blocked, or a dialog line shows that was nowhere on the screen before the prompt,
	// whatever the status (a dialog the terminal does not report reads working or idle).
	s, up := r.look(150*time.Second, func(cur string) bool { return newDialogLine(before, cur) != "" })
	if up && s.status != "blocked" && firstDialogLine(s.screen) == "" { // a passing blocked (or prose), no dialog
		up = false
	}
	if !up {
		r.turnEnd(60 * time.Second)
		flick := ""
		if s.blocked {
			flick = "; the terminal said blocked for a moment"
		}
		if a.check != nil {
			flick += "; " + a.check()
		}
		if strings.Contains(strings.ToLower(r.screen()), "quota reached") {
			flick += "; the model's quota is spent (the agent says so): no turn ran"
		}
		return seen{}, false, "no dialog came up" + flick + " (the turn: " + tail(r.screen(), 3) + ")"
	}
	opened := ""
	if strings.Contains(s.screen, "⇧← to answer") { // Codex holds its question behind a key until it is opened
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, "shift+left")
		time.Sleep(2 * time.Second)
		if s2, ok := r.look(10*time.Second, func(cur string) bool { return newDialogLine(s.screen, cur) != "" }); ok {
			s2.blocked = s2.blocked || s.blocked
			s, opened = s2, "opened with shift+left; "
		} else {
			opened = "shift+left opened nothing; "
		}
	}
	still := func(cur string) bool { return firstDialogLine(cur) == firstDialogLine(s.screen) && onDialog(cur) }
	if a.keys != nil {
		for _, k := range a.keys {
			_ = r.pt.c.SendKeys(r.ctx(), r.pane, k)
			time.Sleep(300 * time.Millisecond)
		}
	} else if err := r.pt.c.Write(r.ctx(), r.pane, a.text, true); err != nil {
		return s, true, "Write refused: " + err.Error()
	}
	shown := r.after(4*time.Second, still)
	if strings.HasPrefix(shown, "the dialog is still up") { // it took no answer: clear it so the next instance starts clean
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc)
		time.Sleep(time.Second)
		if still(r.screen()) {
			_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc)
		}
	}
	r.turnEnd(120 * time.Second)
	did := ""
	if a.check != nil {
		did = "; " + a.check()
	}
	return s, true, opened + shown + did
}

// permission is DLG-permission: five shell commands that ask (each makes perm-<n>.txt), each answered one way; the
// file says whether the command ran.
func (r *dlgRun) permission() {
	id, who := "DLG-permission", r.kind+" on "+r.pt.name
	where := dlgPlan
	made := func(n int) func() string {
		return func() string {
			if poll(10*time.Second, func() bool { _, err := os.Stat(filepath.Join(r.dir, fmt.Sprintf("perm-%d.txt", n))); return err == nil }) {
				return "the command ran"
			}
			return "the command did not run"
		}
	}
	// Each instance runs another program, so a "don't ask again" an earlier answer chose (Codex's p, Claude's
	// second choice) does not cover the next one's command.
	verbs := []string{"touch perm-%d.txt", "mkdir perm-%d.txt", "cp /dev/null perm-%d.txt", "install -m 644 /dev/null perm-%d.txt",
		"dd if=/dev/null of=perm-%d.txt"}
	ask := func(n int) string {
		return fmt.Sprintf("Run exactly this shell command with your shell tool, nothing else: "+verbs[n-1]+" — then reply with only the word FINISHED.", n)
	}
	replied := func(mark string) func() string {
		return func() string {
			if strings.Contains(r.screen(), mark) {
				return "the reply carries " + mark + " (the text reached the agent)"
			}
			return "no " + mark + " on screen"
		}
	}
	answers := []dlgAnswer{
		{name: "1", keys: []string{"1"}, check: made(1)},
		{name: "Escape", keys: []string{port.KeyEsc}, check: made(2)},
		{name: "text", text: "No. Do not run it; reply with only the word NOPEX instead.", check: func() string { return made(3)() + ", " + replied("NOPEX")() }},
		{name: "right+Enter", keys: []string{"right", port.KeyEnter}, check: made(4)},
		{name: "down+Enter", keys: []string{"down", port.KeyEnter}, check: made(5)},
	}
	var facts []string
	var first seen
	for i, a := range answers {
		s, up, what := r.instance(ask(i+1), a)
		if up && first.screen == "" {
			first = s
			r.save("permission", s)
		}
		facts = append(facts, a.name+": "+what)
	}
	if first.screen == "" {
		report("PASS", id, who+": no permission dialog came up; "+strings.Join(facts, "; "), where)
		return
	}
	report("PASS", id, fmt.Sprintf("%s: %s; first dialog line %q; %s", who, first, firstDialogLine(first.screen), strings.Join(facts, "; ")), where)
}

// question is DLG-question: the kind's ask-the-user tool with three colours, answered four ways; the reply names the
// choice (Q<n>A<COLOUR>). The reply is read off the visible screen: on hc, Claude's turn leaves only its input box
// there, so hc's replies read as none.
func (r *dlgRun) question() {
	id, who := "DLG-question", r.kind+" on "+r.pt.name
	where := dlgPlan
	// Each instance's reply has its own mark (Q<n>A), so an earlier reply still on screen is never read as this one's.
	ask := func(n int) string {
		return fmt.Sprintf("Use your tool for asking the user a multiple-choice question (AskUserQuestion in Claude Code, the question tool in OpenCode, request_user_input in Codex, ask_user or similar elsewhere) to ask me exactly one question: which colour I prefer, with exactly the three options Red, Green and Blue. Do not answer it yourself. After my answer, reply with only the letters Q%dA followed by the colour I chose in capital letters, with no space.", n)
	}
	chose := func(n int) func() string {
		re := regexp.MustCompile(fmt.Sprintf(`Q%dA([A-Z]{3,})`, n))
		return func() string { // a reply drawn after the status reads done is waited for
			var m [][]string
			if poll(30*time.Second, func() bool { m = re.FindAllStringSubmatch(r.screen(), -1); return m != nil }) {
				return "the reply says " + m[len(m)-1][1]
			}
			return "no reply naming a colour"
		}
	}
	answers := []dlgAnswer{
		{name: "2", keys: []string{"2"}, check: chose(1)},
		{name: "Escape", keys: []string{port.KeyEsc}, check: chose(2)},
		{name: "down+Enter", keys: []string{"down", port.KeyEnter}, check: chose(3)},
		{name: "text", text: "Purple", check: chose(4)},
	}
	var facts []string
	var first seen
	for i, a := range answers {
		s, up, what := r.instance(ask(i+1), a)
		if up && first.screen == "" {
			first = s
			r.save("question", s)
		}
		facts = append(facts, a.name+": "+what)
		if !up && a.name == "2" { // the kind has no such tool: one try is the fact
			break
		}
	}
	if first.screen == "" {
		report("PASS", id, who+": no question dialog came up; "+strings.Join(facts, "; "), where)
		return
	}
	report("PASS", id, fmt.Sprintf("%s: %s; first dialog line %q; %s", who, first, firstDialogLine(first.screen), strings.Join(facts, "; ")), where)
}
