package main

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"obor/internal/app"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/hc"
	"obor/internal/hc/hctest"
	"obor/internal/herdr"
	"obor/internal/herdrapp"
	"obor/internal/herdrapp/herdrapptest"
	"obor/internal/testkit"
)

// obor lead with no lead pane, typed in a herdr pane: the caller's pane becomes the lead's when it qualifies.

// herdrCaller is a fixture whose caller sits in herdr pane w1:p1 (HERDR_PANE_ID), a shell in the project root alone in
// tab w1:tc of workspace w1 (labelled "shell"), with obor lead in its foreground.
func herdrCaller(t *testing.T) *leadFx {
	t.Helper()
	x := newLeadFx(t)
	x.f.Tab("w1:tc", 80, 24, "w1:p1")
	x.f.Shell("w1:p1", "", x.p.Root)
	x.f.Group("w1", "shell")
	x.env = []string{"HERDR_PANE_ID=w1:p1"}
	pg := syscall.Getpgrp() // obor lead runs in this process: its group is the one the offer names as the caller's
	x.srv.Reply("pane.process_info", map[string]any{"type": "pane_process_info", "process_info": map[string]any{
		"pane_id": "w1:p1", "shell_pid": 1, "foreground_process_group_id": pg,
		"foreground_processes": []any{map[string]any{"pid": pg, "argv0": "obor"}}}})
	return x
}

// methods is every request method herdr was asked, in order.
func (x *leadFx) methods() []string {
	var out []string
	for _, r := range x.srv.Requests() {
		out = append(out, r.Method)
	}
	return out
}

// A qualifying herdr pane: labelled the lead's, its tab labelled lead, its workspace the project's name; the lead's
// start is scheduled there (once obor lead exits) and no tab or workspace is made.
func TestLeadTakesTheCallersHerdrPane(t *testing.T) {
	t.Parallel()
	x := herdrCaller(t)
	if p := x.f.Pane("w1:p1"); p == nil || p.Label != "" || x.f.TabLabels["w1:tc"] != "" {
		t.Fatalf("precondition: an unlabelled pane w1:p1 in an unlabelled tab, got %+v, tab %q", p, x.f.TabLabels["w1:tc"])
	}
	out, rc := x.run(t)
	if rc != 0 || lastLine(out) != "STARTING pj-lead in this pane (w1:p1) once obor lead exits" {
		t.Fatalf("exit %d, want the start scheduled in the caller's pane:\n%s", rc, out)
	}
	if !strings.Contains(out, "lead pane: pane w1:p1 labelled pj-lead, tab w1:tc labelled lead, workspace w1 labelled proj") {
		t.Errorf("no line saying what was taken:\n%s", out)
	}
	if p := x.f.Pane("w1:p1"); p.Label != "pj-lead" {
		t.Errorf("pane w1:p1 labelled %q, want pj-lead", p.Label)
	}
	if got := x.f.TabLabels["w1:tc"]; got != "lead" {
		t.Errorf("tab w1:tc labelled %q, want lead", got)
	}
	if i := slices.IndexFunc(x.f.Workspaces, func(w herdr.Workspace) bool { return w.ID == "w1" }); i < 0 || x.f.Workspaces[i].Label != "proj" {
		t.Errorf("workspaces %+v, want w1 labelled proj", x.f.Workspaces)
	}
	if len(x.spawn) != 1 || strings.Join(x.spawn[0], " ") != "restart pj-lead --pane w1:p1 --fresh" {
		t.Errorf("detached runs %v, want one fresh restart of pj-lead in w1:p1", x.spawn)
	}
	m := x.methods()
	if slices.Contains(m, "tab.create") || slices.Contains(m, "workspace.create") || slices.Contains(m, "pane.split") ||
		slices.Contains(m, "agent.start") {
		t.Errorf("requests %q: want no new tab, workspace or split, and no start while obor lead has the foreground", m)
	}
}

// The caller's pane stays as it is, and the lead gets a new lead tab whose line names workspace, tab and pane, when
// the caller is an agent (OBOR_ROLE): the one row proving the caller's env reaches the decision. The rule's other rows
// (a shared tab, a program, a foreign workspace) are layout_test.go TestHome and herdr's TestTakeLeadAsksLayoutHome.
func TestLeadNewTabWhenTheCallersPaneDoesNotQualify(t *testing.T) {
	t.Parallel()
	const why, last = "this pane is a worker's (OBOR_ROLE is set)", "OK pj-lead runs in workspace shell, tab lead (pane w1:n1)"
	x := herdrCaller(t)
	x.env = append(x.env, "OBOR_ROLE=worker")
	x.srv.Clear("pane.process_info") // the new tab's shell is at its prompt
	out, rc := x.run(t)
	if rc != 0 || lastLine(out) != last {
		t.Fatalf("exit %d, want the last line %q:\n%s", rc, last, out)
	}
	if !strings.Contains(out, "this pane stays as it is: "+why) {
		t.Errorf("no line saying why the pane stays (%s):\n%s", why, out)
	}
	if p := x.f.Pane("w1:p1"); p.Label != "" || x.f.TabLabels["w1:tc"] != "" {
		t.Errorf("the caller's pane %+v, tab %q: want both untouched", p, x.f.TabLabels["w1:tc"])
	}
	m := x.methods()
	if !slices.Contains(m, "tab.create") || slices.Contains(m, "tab.rename") || slices.Contains(m, "workspace.rename") {
		t.Errorf("requests %q, want a tab.create and no rename of a tab or workspace", m)
	}
	if len(x.spawn) != 0 {
		t.Errorf("detached runs %v, want none (the start runs in the new tab)", x.spawn)
	}
}

// hcCaller is an hc project whose caller sits in terminal addr (HC_TERMINAL_ID), a shell herdr-app started in the
// project root in tab tb1 of space "work", obor lead in its foreground: this test process's own process group, as a
// shell runs a typed command (docs/research/hc-probes.md P9).
type hcCaller struct {
	*leadFx
	core *hctest.Core
	app  *herdrapptest.App
	cl   *hc.Client
	addr string
	move kindSwitch // obor lead's move to the caller's terminal (its fakes; none: a move fails the test)
}

func newHCCaller(t *testing.T) *hcCaller {
	t.Helper()
	x := newLeadFx(t)
	x.p.Write(".obor/state/terminal-kind", "hc\n")
	k := &hcCaller{leadFx: x, core: hctest.New(), app: herdrapptest.New()}
	k.app.StartTerminals(k.core.AppTerminals(false))
	k.cl = k.core.Client()
	k.cl.App = k.app.Client()
	k.app.AddSpace(herdrapptest.Space{ID: "sp1", Name: "work", Folder: x.p.Root, Tabs: []herdrapptest.Tab{{ID: "tb1", Name: "1"}}})
	k.addr = k.core.AppTerminals(false)("sp1", "tb1", x.p.Root)
	k.core.SetForeground(k.addr, hc.Foreground{PID: syscall.Getpgrp(), Name: "obor", Argv: []string{"obor", "lead"}, Cwd: x.p.Root})
	x.env = []string{"HC_TERMINAL_ID=" + k.addr}
	k.move = kindSwitch{
		live: func(context.Context, *config.Config) ([]port.Pane, error) {
			t.Error("the caller's terminal is serve's: no move, no read of another terminal's panes")
			return nil, nil
		},
		serve: func(context.Context, *config.Config, func() error) error {
			t.Error("the caller's terminal is serve's: no move, serve untouched")
			return nil
		},
	}
	return k
}

// The project ran in herdr (no terminal-kind), no agent of it live there: obor lead typed in an hc terminal moves it
// to hc (terminal-kind hc, the old terminal's records dropped) with serve down and started again around the switch,
// then takes the caller's terminal for the lead as on a project already on hc.
func TestLeadMovesTheProjectToTheCallersTerminal(t *testing.T) {
	t.Parallel()
	k := newHCCaller(t)
	if err := os.Remove(config.KindFile(k.p.Root)); err != nil {
		t.Fatal(err)
	}
	k.p.Write(".obor/state/terminal-runs", `{"w1:p1":"100"}`)
	if cfg, err := config.Load(k.p.Root); err != nil || cfg.TerminalKind() != "herdr" {
		t.Fatalf("precondition: the project runs in herdr: %v", err)
	}
	read, served := 0, 0
	k.move = kindSwitch{
		live: func(_ context.Context, cfg *config.Config) ([]port.Pane, error) {
			if read++; cfg.TerminalKind() != "herdr" {
				t.Errorf("live agents read in %s, want serve's herdr", cfg.TerminalKind())
			}
			return nil, nil
		},
		serve: func(_ context.Context, _ *config.Config, apply func() error) error {
			served++
			if b, _ := os.ReadFile(config.KindFile(k.p.Root)); len(b) != 0 {
				t.Errorf("terminal-kind %q before serve went down, want none", b)
			}
			return apply()
		},
	}
	out, rc := k.run(t)
	want := "STARTING pj-lead in this pane (" + k.addr + ") once obor lead exits"
	if rc != 0 || lastLine(out) != want {
		t.Fatalf("exit %d, want %q:\n%s", rc, want, out)
	}
	if read != 1 || served != 1 {
		t.Errorf("live agents read %d times, serve restarted %d times; want once each", read, served)
	}
	if got := k.p.Read(".obor/state/terminal-kind"); got != "hc\n" {
		t.Errorf("terminal-kind %q, want hc", got)
	}
	if k.p.Exists(".obor/state/terminal-runs") {
		t.Error("herdr's panes' runs kept, want them dropped")
	}
	if !strings.Contains(out, "terminal: proj runs in hc (it ran in herdr)\n") {
		t.Errorf("no line saying the project moved:\n%s", out)
	}
	if l := k.core.Labels(k.addr); l[hc.LabelAgent] != "pj-lead" {
		t.Errorf("terminal %s labels %v, want the lead's", k.addr, l)
	}
}

// A config that still holds project.terminal with a terminal kind recorded: one WARN (the recorded state's), and the
// key decides nothing (it names herdr, the project runs in hc where the caller sits: no move, nothing recorded, the
// lead takes the caller's terminal).
func TestLeadWarnsOfAConfigsTerminalKey(t *testing.T) {
	t.Parallel()
	k := newHCCaller(t)
	k.p.Config(testkit.Set("agents.roles.lead", "opus"), testkit.Set("project.terminal", "herdr"))
	cfg, err := config.Load(k.p.Root)
	if err != nil || !cfg.KindRecorded() || cfg.KindToRecord() != "" {
		t.Fatalf("precondition: hc recorded, nothing to record (%v)", err)
	}
	out, rc := k.run(t)
	if want := "STARTING pj-lead in this pane (" + k.addr + ") once obor lead exits"; rc != 0 || lastLine(out) != want {
		t.Fatalf("exit %d, want %q:\n%s", rc, want, out)
	}
	if n := strings.Count(out, cfg.TerminalKeyWarning()+"\n"); n != 1 {
		t.Errorf("the WARN %d times, want once:\n%s", n, out)
	}
	if strings.Contains(out, "recorded from project.terminal") {
		t.Errorf("the key recorded over the recorded kind:\n%s", out)
	}
	if b, _ := os.ReadFile(config.KindFile(k.p.Root)); string(b) != "hc\n" {
		t.Errorf("terminal-kind %q, want hc kept", b)
	}
}

// A project that chose hc by project.terminal and has no terminal kind recorded (one upgraded from a release that read
// the key): obor lead's first run from its terminal records the key's kind and moves nothing: serve untouched, the
// terminal's instance and panes' runs kept, one WARN (the recorded state's), the lead in the caller's terminal.
func TestLeadRecordsTheConfigsTerminalKey(t *testing.T) {
	t.Parallel()
	k := newHCCaller(t) // its move fakes fail the test on a move
	if err := os.Remove(config.KindFile(k.p.Root)); err != nil {
		t.Fatal(err)
	}
	k.p.Config(testkit.Set("agents.roles.lead", "opus"), testkit.Set("project.terminal", "hc"))
	k.p.Write(".obor/state/terminal-instance", "2026-12-01T10:00:00Z\n")
	k.p.Write(".obor/state/terminal-runs", `{"t9":"100"}`)
	if cfg, err := config.Load(k.p.Root); err != nil || cfg.KindRecorded() || cfg.TerminalKind() != "hc" {
		t.Fatalf("precondition: none recorded, the key's hc the kind (%v)", err)
	}
	out, rc := k.run(t)
	if want := "STARTING pj-lead in this pane (" + k.addr + ") once obor lead exits"; rc != 0 || lastLine(out) != want {
		t.Fatalf("exit %d, want %q:\n%s", rc, want, out)
	}
	if b, _ := os.ReadFile(config.KindFile(k.p.Root)); string(b) != "hc\n" {
		t.Errorf("terminal-kind %q, want hc recorded", b)
	}
	if n := strings.Count(out, "terminal: hc recorded from project.terminal\n"); n != 1 {
		t.Errorf("the record said %d times, want once:\n%s", n, out)
	}
	cfg, err := config.Load(k.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "WARN "); n != 1 || !strings.Contains(out, cfg.TerminalKeyWarning()+"\n") {
		t.Errorf("%d WARN lines, want the recorded state's once (%q):\n%s", n, cfg.TerminalKeyWarning(), out)
	}
	if b, _ := os.ReadFile(app.InstanceFile(k.p.Root)); string(b) != "2026-12-01T10:00:00Z\n" {
		t.Errorf("terminal-instance %q, want kept", b)
	}
	if b, _ := os.ReadFile(app.RunsFile(k.p.Root)); string(b) != `{"t9":"100"}` {
		t.Errorf("terminal-runs %q, want kept", b)
	}
}

func (k *hcCaller) run(t *testing.T) (string, int) {
	t.Helper()
	var out bytes.Buffer
	r := leadRun{dir: k.p.Root, kit: k.p.Base, env: k.p.Env(k.env...), out: &out, tune: k.launcher,
		t: port.Terminal{Panes: hc.Panes{C: k.cl}, Control: port.Control(k.cl), Setup: k.cl}, move: k.move}
	rc := r.run(context.Background(), nil)
	return out.String(), rc
}

// tabName is the name of tab id in the window ("" when none).
func (k *hcCaller) tabName(id string) string {
	for _, s := range k.app.Spaces() {
		for _, tab := range s.Tabs {
			if tab.ID == id {
				return tab.Name
			}
		}
	}
	return ""
}

// A qualifying hc terminal: labelled as the lead's (agent, project, kind), kept, its tab named lead and its space
// named after the project; the lead's start is scheduled there and no tab or space is made.
func TestLeadTakesTheCallersHCTerminal(t *testing.T) {
	t.Parallel()
	k := newHCCaller(t)
	if l := k.core.Labels(k.addr); l[hc.LabelAgent] != "" || len(k.app.Spaces()) != 1 {
		t.Fatalf("precondition: an unlabelled terminal in the one space, got %v, %d spaces", l, len(k.app.Spaces()))
	}
	if r := k.core.Live()[0]; r.Foreground == nil || r.Foreground.PID == r.PID {
		t.Fatalf("precondition: obor lead, not the shell, in the caller's foreground: %+v", r)
	}
	out, rc := k.run(t)
	want := "STARTING pj-lead in this pane (" + k.addr + ") once obor lead exits"
	if rc != 0 || lastLine(out) != want {
		t.Fatalf("exit %d, want %q:\n%s", rc, want, out)
	}
	l := k.core.Labels(k.addr)
	if l[hc.LabelAgent] != "pj-lead" || l[hc.LabelProject] != "proj" || l[hc.LabelPlace] != "lead" ||
		l[herdrapp.LabelTab] != "tb1" || !k.core.Kept(k.addr) {
		t.Errorf("terminal %s labels %v, kept %v: want the lead's labels in tb1, kept", k.addr, l, k.core.Kept(k.addr))
	}
	if got := k.tabName("tb1"); got != "lead" {
		t.Errorf("tab tb1 named %q, want lead", got)
	}
	spaces := k.app.Spaces()
	if len(spaces) != 1 || spaces[0].Name != "proj" || len(spaces[0].Tabs) != 1 {
		t.Errorf("spaces %+v, want the one space named proj with its one tab", spaces)
	}
	if len(k.spawn) != 1 || strings.Join(k.spawn[0], " ") != "restart pj-lead --pane "+k.addr+" --fresh" {
		t.Errorf("detached runs %v, want one fresh restart of pj-lead in %s", k.spawn, k.addr)
	}
	if n := len(k.core.Live()); n != 1 {
		t.Errorf("%d live terminals, want the caller's alone (no new tab's)", n)
	}
}

// An hc terminal sharing its tab stays as it is: the lead gets a new lead tab in the project's space, the last line
// naming space, tab and terminal. The one hc row of the new tab; the rule's rows are layout_test.go TestHome, the
// program and other-space facts internal/setup's TestInitLeavesTheCallersSpaceWhenItDoesNotQualify.
func TestLeadNewTabWhenTheCallersHCTerminalHasASibling(t *testing.T) {
	t.Parallel()
	k := newHCCaller(t)
	other := k.core.AppTerminals(false)("sp1", "tb1", k.p.Root)
	k.core.Program("claude", &hc.Status{State: "idle", App: "claude-code"})
	out, rc := k.run(t)
	if rc != 0 || !strings.HasPrefix(lastLine(out), "OK pj-lead runs in space proj, tab lead (pane ") {
		t.Fatalf("exit %d, want the lead in a new tab:\n%s", rc, out)
	}
	if !strings.Contains(out, "this pane stays as it is: pane "+k.addr+" shares its tab with 1 other pane(s)") {
		t.Errorf("no line saying why the terminal stays:\n%s", out)
	}
	for _, a := range []string{k.addr, other} {
		if l := k.core.Labels(a); l[hc.LabelAgent] != "" || l[hc.LabelProject] != "" {
			t.Errorf("terminal %s labels %v: want it untouched", a, l)
		}
	}
	if got := k.tabName("tb1"); got != "1" {
		t.Errorf("tab tb1 named %q, want it untouched", got)
	}
	if len(k.spawn) != 0 {
		t.Errorf("detached runs %v, want none", k.spawn)
	}
}

// obor init --terminal hc typed in herdr: init recorded hc, and its lead start stays there, with no move back to the
// caller's herdr (the fixture's move fails the test when used): the lead runs in a new tab on hc. obor init with no
// flag from the same herdr caller keeps obor lead's rule: the move to herdr is asked (here refused, an agent live).
func TestInitTerminalFlagStartsTheLeadThereWithNoMoveBack(t *testing.T) {
	t.Parallel()
	k := newHCCaller(t)
	k.env = []string{"HERDR_PANE_ID=w1:p1"}
	k.core.Program("claude", &hc.Status{State: "idle", App: "claude-code"})
	if callerTerminal(k.p.Env(k.env...)) != "herdr" || k.p.Read(".obor/state/terminal-kind") != "hc\n" {
		t.Fatal("precondition: a herdr caller, the project recorded on hc")
	}
	var out bytes.Buffer
	flow := initFlow{
		init: func([]string) int { return 0 }, // init's steps ran: hc recorded
		lead: func(ctx context.Context, on string) int {
			r := leadRun{dir: k.p.Root, kit: k.p.Base, env: k.p.Env(k.env...), out: &out, tune: k.launcher, on: on,
				t: port.Terminal{Panes: hc.Panes{C: k.cl}, Control: port.Control(k.cl), Setup: k.cl}, move: k.move}
			return r.run(ctx, nil)
		},
	}
	if rc := flow.run(context.Background(), []string{"--terminal", "hc"}); rc != 0 ||
		!strings.HasPrefix(lastLine(out.String()), "OK pj-lead runs in space proj, tab lead (pane ") {
		t.Fatalf("exit %d, want the lead in a new tab on hc:\n%s", rc, out.String())
	}
	if got := k.p.Read(".obor/state/terminal-kind"); got != "hc\n" || strings.Contains(out.String(), "terminal: ") {
		t.Errorf("terminal-kind %q, output:\n%s\nwant hc and no move", got, out.String())
	}

	read := 0
	k.move.live = func(_ context.Context, cfg *config.Config) ([]port.Pane, error) {
		read++
		return []port.Pane{{ID: "t9", Label: "pj-l-01", Agent: "claude", Status: "idle"}}, nil
	}
	out.Reset()
	if rc := flow.run(context.Background(), nil); rc != 1 || read != 1 ||
		!strings.HasPrefix(lastLine(out.String()), "FAIL proj runs in hc: pj-l-01 at t9.") {
		t.Errorf("no flag: exit %d, live agents read %d times, want the move to herdr asked once and refused:\n%s", rc,
			read, out.String())
	}
}
