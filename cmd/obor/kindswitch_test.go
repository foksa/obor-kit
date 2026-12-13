package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"obor/internal/app"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/testkit"
)

// The kind obor lead moves the project to is the caller's terminal when it is another than serve's: a Rex caller
// moves a herdr project; a caller in serve's terminal, or in none, moves nothing (serve's kind stays).
func TestMovesTo(t *testing.T) {
	t.Parallel()
	envOf := func(kv ...string) project.Env {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	onHerdr, onHC := config.OnTerminal(""), config.OnTerminal("hc")
	for _, c := range []struct {
		name string
		env  project.Env
		cfg  *config.Config
		want string
	}{
		{"a Rex caller, the project on herdr", envOf("REX_BLOCK", "block:1"), onHerdr, "rex"},
		{"a Rex block that inherited a herdr pane, the project on herdr", envOf("REX_BLOCK", "block:1", "HERDR_PANE_ID", "w1:p1"), onHerdr, "rex"},
		{"a herdr caller, the project on herdr", envOf("HERDR_PANE_ID", "w1:p1"), onHerdr, ""},
		{"an hc caller, the project on hc", envOf("HC_TERMINAL_ID", "t1"), onHC, ""},
		{"a caller in no terminal, the project on hc", envOf(), onHC, ""},
	} {
		if got := movesTo(c.env, c.cfg); got != c.want {
			t.Errorf("%s: movesTo = %q, want %q", c.name, got, c.want)
		}
	}
}

// switchFx is a plain project (proj, prefix pj) on herdr (no terminal-kind) with herdr's records, and a kindSwitch
// whose live agents are agents and whose serve restart is counted around the switch.
type switchFx struct {
	p      *testkit.Project
	out    bytes.Buffer
	agents []port.Pane
	served int
}

func newSwitchFx(t *testing.T) *switchFx {
	t.Helper()
	x := &switchFx{p: testkit.NewPlain(t)}
	x.p.Config()
	x.p.Write(".obor/state/terminal-instance", "2026-12-01T10:00:00Z\n")
	x.p.Write(".obor/state/terminal-runs", `{"w1:p2":"100"}`)
	return x
}

func (x *switchFx) run(t *testing.T, to string) (*config.Config, error) {
	t.Helper()
	cfg, err := config.Load(x.p.Root)
	if err != nil || cfg.TerminalKind() != "herdr" {
		t.Fatalf("precondition: the project runs in herdr: %v", err)
	}
	m := kindSwitch{out: &x.out,
		live: func(context.Context, *config.Config) ([]port.Pane, error) { return x.agents, nil },
		serve: func(_ context.Context, _ *config.Config, apply func() error) error {
			x.served++
			return apply()
		},
	}
	return m.run(context.Background(), cfg, to)
}

// No agent of the project live in herdr: the move to Rex records rex as the kind, drops herdr's instance and panes'
// runs, restarts serve around it once, and returns the config as it reads now (rex).
func TestKindSwitchMovesWhenNoAgentIsLive(t *testing.T) {
	t.Parallel()
	x := newSwitchFx(t)
	cfg, err := x.run(t, "rex")
	if err != nil || cfg == nil || cfg.TerminalKind() != "rex" {
		t.Fatalf("move to rex: %v; want the config on rex", err)
	}
	if x.served != 1 {
		t.Errorf("serve restarted %d times, want once", x.served)
	}
	if got := x.p.Read(".obor/state/terminal-kind"); got != "rex\n" {
		t.Errorf("terminal-kind %q, want rex", got)
	}
	for _, f := range []string{app.InstanceFile(x.p.Root), app.RunsFile(x.p.Root)} {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v, want herdr's record dropped", f, err)
		}
	}
	if want := "terminal: rex recorded, herdr's instance and panes' runs dropped (its panes are identified afresh)\n" +
		"terminal: proj runs in rex (it ran in herdr)\n"; x.out.String() != want {
		t.Errorf("output %q, want %q", x.out.String(), want)
	}
}

// The lead live in herdr: the move is refused with the line naming it, its pane and the two ways on; serve is not
// touched and nothing is recorded. Two agents live: both named, the way on for each.
func TestKindSwitchRefusesWhileAnAgentIsLive(t *testing.T) {
	t.Parallel()
	x := newSwitchFx(t)
	x.agents = []port.Pane{{ID: "wP:p2", Label: "pj-lead", Agent: "claude", Cwd: x.p.Root}}
	_, err := x.run(t, "rex")
	if want := "proj runs in herdr: pj-lead at wP:p2. Use it there, or `obor restart pj-lead --stop` and run obor lead " +
		"here again"; err == nil || err.Error() != want {
		t.Errorf("refusal %v, want %q", err, want)
	}
	if x.served != 0 || x.p.Exists(".obor/state/terminal-kind") || !x.p.Exists(".obor/state/terminal-runs") {
		t.Errorf("serve restarted %d times, terminal-kind there %v, runs kept %v: want nothing changed", x.served,
			x.p.Exists(".obor/state/terminal-kind"), x.p.Exists(".obor/state/terminal-runs"))
	}
	x.agents = append(x.agents, port.Pane{ID: "wP:p3", Label: "pj-l-01", Agent: "claude", Cwd: x.p.Root})
	_, err = x.run(t, "rex")
	if want := "proj runs in herdr: pj-lead at wP:p2, pj-l-01 at wP:p3. Use them there, or `obor restart <agent> " +
		"--stop` for each and run obor lead here again"; err == nil || err.Error() != want {
		t.Errorf("refusal of two %v, want %q", err, want)
	}
}

// A pane labelled as the project's lead whose foreground is a program that reports no status (Codex at its trust
// dialog: hc's and Rex's unknown, no agent) is live by the terminal's process evidence, so the move is refused; the
// same pane at its shell is none, whatever status the terminal gives (herdr says unknown at a shell). obor stop's
// projectAgent keeps its meaning: the silent pane is no agent of it.
func TestLivePanesCountsAProgramWithNoStatus(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	codex := func(shell, fg int) port.ProcessInfo {
		return port.ProcessInfo{ShellPID: shell, FgPGID: fg, Processes: []port.Process{{PID: fg, Argv0: "codex"}}}
	}
	atShell := port.ProcessInfo{ShellPID: 100, FgPGID: 100, Processes: []port.Process{{PID: 100, Argv0: "-zsh"}}}
	for _, c := range []struct {
		name string
		pane port.Pane
		info port.ProcessInfo
		live bool
	}{
		{"hc: codex at its trust dialog", port.Pane{ID: "t3", Label: "pj-lead", Cwd: p.Root, Status: "unknown"}, codex(100, 200), true},
		{"rex: codex at its trust dialog", port.Pane{ID: "block:3", Label: "pj-lead", Cwd: p.Root, Status: "unknown"}, codex(101, 300), true},
		{"hc: the labelled pane at its shell", port.Pane{ID: "t3", Label: "pj-lead", Cwd: p.Root}, atShell, false},
		{"herdr: the labelled pane at its shell, status unknown", port.Pane{ID: "w1:p3", Label: "pj-lead", Cwd: p.Root, Status: "unknown"}, atShell, false},
		{"an unlabelled pane running codex", port.Pane{ID: "t4", Cwd: p.Root, Status: "unknown"}, codex(100, 200), false},
	} {
		term := testkit.NewTerm()
		term.Put(c.pane)
		term.SetInfo(c.pane.ID, c.info)
		if projectAgent(cfg, c.pane) {
			t.Fatalf("%s: precondition: projectAgent names the pane (it reports no agent)", c.name)
		}
		got, err := livePanes(context.Background(), cfg, term.Control(), term.Table())
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if live := len(got) == 1 && got[0].ID == c.pane.ID; live != c.live || len(got) > 1 {
			t.Errorf("%s: live %+v, want live %v", c.name, got, c.live)
		}
	}
	// An agent that reports its kind is live without a process read; a labelled silent pane whose processes are not
	// read is no proof either way: an error.
	term := testkit.NewTerm()
	term.Put(port.Pane{ID: "t2", Label: "pj-lead", Agent: "codex", Status: "idle", Cwd: p.Root})
	if got, err := livePanes(context.Background(), cfg, term.Control(), term.Table()); err != nil || len(got) != 1 ||
		len(term.Calls(testkit.OpProcessInfo)) != 0 {
		t.Errorf("an agent with a status: live %+v, err %v, process reads %d; want it live, no read", got, err,
			len(term.Calls(testkit.OpProcessInfo)))
	}
	term.Put(port.Pane{ID: "t3", Label: "pj-lead", Cwd: p.Root, Status: "unknown"})
	term.Before(func(c testkit.Call) error {
		if c.Op == testkit.OpProcessInfo {
			return errors.New("terminal.get: timed out")
		}
		return nil
	})
	if _, err := livePanes(context.Background(), cfg, term.Control(), term.Table()); err == nil ||
		err.Error() != "pane t3 (pj-lead): its processes not read: terminal.get: timed out" {
		t.Errorf("a failed process read: %v, want the error naming the pane", err)
	}
}

// serveAround with a manager that could not be asked: the move is refused before apply runs — nothing is
// recorded, the job is neither uninstalled nor reinstalled, on a state nobody read.
func TestServeAroundRefusesWhenTheManagerCouldNotBeAsked(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd's serve: darwin only")
	}
	x := newSwitchFx(t)
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	fakeLaunchctl(t)
	unaskableLaunchctl(t)
	applied := false
	err = serveAround(context.Background(), cfg, x.p.Env("PATH="+os.Getenv("PATH")), &x.out,
		func() error { applied = true; return nil })
	if err == nil || !strings.Contains(err.Error(), "could not ask launchd about obor.serve.proj") {
		t.Fatalf("serveAround: %v, want the could-not-ask refusal", err)
	}
	if applied || x.p.Exists(".obor/state/terminal-kind") {
		t.Errorf("applied %v, terminal-kind there %v: want nothing changed", applied,
			x.p.Exists(".obor/state/terminal-kind"))
	}
}

// A live program with no status in the lead's pane: the move is refused naming the pane and the way on (answer or
// quit it there); beside an agent with a status, both ways are named.
func TestKindSwitchRefusesWhileAProgramWithNoStatusRuns(t *testing.T) {
	t.Parallel()
	x := newSwitchFx(t)
	x.agents = []port.Pane{{ID: "t3", Label: "pj-lead", Status: "unknown", Cwd: x.p.Root}}
	_, err := x.run(t, "hc")
	if want := "proj runs in herdr: pj-lead at t3 (a program with no status: an agent at a dialog?). Answer or quit it " +
		"there and run obor lead here again"; err == nil || err.Error() != want {
		t.Errorf("refusal %v, want %q", err, want)
	}
	if x.served != 0 || x.p.Exists(".obor/state/terminal-kind") {
		t.Errorf("serve restarted %d times, terminal-kind there %v: want nothing changed", x.served,
			x.p.Exists(".obor/state/terminal-kind"))
	}
	x.agents = append(x.agents, port.Pane{ID: "t4", Label: "pj-l-01", Agent: "claude", Status: "idle", Cwd: x.p.Root})
	_, err = x.run(t, "hc")
	if want := "proj runs in herdr: pj-lead at t3 (a program with no status: an agent at a dialog?), pj-l-01 at t4. " +
		"Use them there, or `obor restart <agent> --stop` for pj-l-01 and answer or quit pj-lead there, and run obor " +
		"lead here again"; err == nil || err.Error() != want {
		t.Errorf("refusal of both %v, want %q", err, want)
	}
}
