package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/herdr/herdrtest"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
)

// leadFx is a project (prefix pj, lane type opus: claude --model opus, roles.lead.type opus) and a fake herdr with
// no panes.
type leadFx struct {
	p     *testkit.Project
	f     *herdrtest.Fake
	srv   *herdrtest.Server // f over the socket: what `obor lead` itself asks
	env   []string          // more env ("VAR=value")
	spawn [][]string        // the detached runs started
	// where is serve's answer to Locate's where request (nil: serve is not running)
	where func(ctx context.Context, req wire.WhereReq) (wire.WhereReply, error)
}

func newLeadFx(t *testing.T, edits ...func(map[string]any)) *leadFx {
	t.Helper()
	p := testkit.NewPlain(t)
	p.Config(append([]func(map[string]any){
		testkit.Set("agents.roles.lead", "opus"),
	}, edits...)...)
	f := herdrtest.New()
	return &leadFx{p: p, f: f, srv: herdrtest.Serve(t, f)}
}

// launcher tunes a launcher for tests: fast waits, a ps with no stopped job, detached runs recorded, serve's session
// report stubbed (no serve runs here, and no row asserts what Report sends: launch's own tests pin that).
func (x *leadFx) launcher(l *launch.Launcher) {
	l.Wait, l.Poll, l.Sched, l.Rollout = time.Second, time.Millisecond, time.Second, time.Millisecond
	l.PS = func(args ...string) ([]byte, error) { return nil, nil }
	l.Spawn = func(dir string, args []string, out string) error { x.spawn = append(x.spawn, args); return nil }
	l.Where = x.where
	l.Report = func(context.Context, store.Session) error { return nil }
}

// run is `obor lead <args>` in the main checkout: its output and exit code.
func (x *leadFx) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	r := leadRun{dir: x.p.Root, kit: x.p.Base, env: x.p.Env(x.env...), t: fakeTerminal(x.srv.Client(), x.p.Env(x.env...)), out: &out, tune: x.launcher}
	rc := r.run(context.Background(), args)
	return out.String(), rc
}

// runWakes is run with obor start's outside systems faked: serve up or down, its agents nothing to stop (its wake
// needs no herdr). Its output carries the start's lines and the lead's, its serve the requests start made.
func (x *leadFx) runWakes(t *testing.T, up bool, args ...string) (string, int, *sleepServe) {
	t.Helper()
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	serve := &sleepServe{root: x.p.Root, up: up}
	wake := &sleeper{Cfg: cfg, Env: x.p.Env(x.env...), Cwd: x.p.Root, Out: &out, Wait: 300 * time.Millisecond,
		Ask: serve.ask, Call: serve.call}
	r := leadRun{dir: x.p.Root, kit: x.p.Base, env: x.p.Env(x.env...), t: fakeTerminal(x.srv.Client(), x.p.Env(x.env...)), out: &out,
		tune: x.launcher, wake: wake}
	rc := r.run(context.Background(), args)
	return out.String(), rc, serve
}

// calls is what herdr was asked: the socket requests (method and params, as sent).
func (x *leadFx) calls() string {
	var all []string
	for _, r := range x.srv.Requests() {
		all = append(all, strings.TrimSpace(r.Method+" "+string(r.Params)))
	}
	return strings.Join(all, "\n")
}

// startCall is the agent.start request for name in pane with args, as the socket client sends it.
func startCall(name, pane string, args ...string) string {
	b, _ := json.Marshal(map[string]any{"name": name, "kind": "claude", "pane_id": pane, "args": args})
	return "agent.start " + string(b)
}

// uuidArg matches the session id obor names a fresh start with: random, so the tests write it "NEW".
var uuidArg = regexp.MustCompile(`"--session-id","[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"`)

func noSessionID(calls string) string {
	return uuidArg.ReplaceAllString(calls, `"--session-id","NEW"`)
}

var leadStart = startCall("pj-lead", "w1:p1", "--model", "opus", "--permission-mode", "auto") // no Remote Control default

func TestLeadRunningTouchesNothing(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t)
	x.f.Agent("w1:p1", "pj-lead", "working", x.p.Root).Label = "pj-lead"
	for _, args := range [][]string{nil, {"--resume"}} {
		out, rc := x.run(t, args...)
		if rc != 0 || lastLine(out) != "OK pj-lead runs (pane w1:p1)" {
			t.Errorf("running lead %v: exit %d\n%s", args, rc, out)
		}
	}
	for _, c := range strings.Split(x.calls(), "\n") {
		if c != "pane.list {}" && c != `agent.get {"target":"pj-lead"}` {
			t.Errorf("running lead: only the panes and the terminal's holder of the name asked, no input sent: %q", x.calls())
		}
	}
}

// The lead that already runs is the agent Locate finds: in the pane labelled with its name, whatever name the terminal
// runs that agent under; and in a pane a person relabelled, by serve's proof (its recorded session) and the terminal's
// name: OK naming the pane and its label, and nothing is placed, renamed, typed or started.
func TestLeadRunsByItsPaneLabel(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "someone"} {
		x := newLeadFx(t)
		x.f.Agent("w1:p1", name, "working", x.p.Root).Label = "pj-lead"
		if out, rc := x.run(t); rc != 0 || lastLine(out) != "OK pj-lead runs (pane w1:p1)" {
			t.Errorf("labelled pj-lead, herdr name %q: exit %d\n%s", name, rc, out)
		}
		if c := x.calls(); strings.Contains(c, "agent.start") || strings.Contains(c, "pane.send_input") {
			t.Errorf("labelled pj-lead, herdr name %q: nothing started or typed:\n%s", name, c)
		}
	}

	x := newLeadFx(t)
	x.f.Agent("w1:p1", "pj-lead", "working", x.p.Root).Label = "notes"
	x.p.Session("pj-lead", "s1")
	asked := false
	x.where = func(_ context.Context, req wire.WhereReq) (wire.WhereReply, error) {
		asked = req.Name == "pj-lead"
		return wire.WhereReply{State: wire.WhereIdentified, Pane: "w1:p1", Source: "session", Label: "notes",
			Runs: map[string]string{"w1:p1": "pj-lead"}}, nil
	}
	out, rc := x.run(t)
	if !asked {
		t.Fatalf("precondition: serve was asked where pj-lead runs\n%s", out)
	}
	if rc != 0 || lastLine(out) != "OK pj-lead runs (pane w1:p1, labelled notes)" {
		t.Fatalf("pj-lead in a pane labelled notes: exit %d, want OK naming the pane and its label\n%s", rc, out)
	}
	c := x.calls()
	for _, m := range []string{"tab.create", "pane.split", "pane.rename", "agent.rename", "pane.send_input",
		"pane.send_keys", "agent.start"} {
		if strings.Contains(c, m) {
			t.Errorf("relabelled lead: no %s, nothing touched:\n%s", m, c)
		}
	}
	if p := x.f.Pane("w1:p1"); p.Kind == "" || p.Name != "pj-lead" || p.Label != "notes" {
		t.Errorf("the relabelled pane's agent = %+v, want pj-lead still running, label notes", p)
	}
}

// `obor lead` starts fresh; --resume continues the recorded session (--fresh is no flag). A fresh
// start names its session itself, and herdr's session is no source of a Claude resume.
func TestLeadLabelledPaneSession(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args   []string
		record bool
		want   string
		start  []string // the agent.start args
	}{
		{nil, false, "RESTARTED pj-lead (pane w1:p1, session new)", // the lead skill is the first prompt
			[]string{"--model", "opus", "--permission-mode", "auto", "--session-id", "NEW", "--name", "proj pj-lead", "/obor:lead"}},
		{[]string{"--resume"}, true, "RESTARTED pj-lead (pane w1:p1, session old-sid)",
			[]string{"--model", "opus", "--permission-mode", "auto", "--resume", "old-sid", "--name", "proj pj-lead"}},
	} {
		x := newLeadFx(t)
		x.f.Shell("w1:p1", "pj-lead", x.p.Root).Session = "old-sid" // herdr still knows the ended session
		if c.record {
			x.p.Session("pj-lead", "old-sid")
		}
		out, rc := x.run(t, c.args...)
		if rc != 0 || lastLine(out) != c.want {
			t.Fatalf("labelled pane %v: exit %d\n%s", c.args, rc, out)
		}
		call := startCall("pj-lead", "w1:p1", c.start...)
		if calls := noSessionID(x.calls()); !strings.Contains(calls, call) || strings.Contains(calls, "tab create") {
			t.Errorf("labelled pane %v: starts %s in pane w1:p1, no new tab:\n%s", c.args, call, calls)
		}
		if len(x.spawn) != 0 {
			t.Errorf("labelled pane %v: not scheduled: %v", c.args, x.spawn)
		}
	}
}

// From the lead's own pane at its shell obor lead itself has the foreground, and herdr starts an agent only at the
// shell prompt: the start runs detached once obor lead has exited (fresh unless --resume).
func TestLeadOwnPaneStartsOnceItExits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		// The scheduled run carries no first prompt: a fresh start of a role agent gets its role's,
		// the lead's /obor:lead.
		{nil, "restart pj-lead --pane w1:p1 --fresh"},
		{[]string{"--resume"}, "restart pj-lead --pane w1:p1"},
	} {
		x := newLeadFx(t)
		x.f.Shell("w1:p1", "pj-lead", x.p.Root).Session = "old-sid"
		x.p.Session("pj-lead", "old-sid") // the resume's source is the record, not herdr's session
		x.env = []string{"OBOR_PANE=w1:p1"}
		x.srv.Reply("pane.process_info", map[string]any{"type": "pane_process_info", "process_info": map[string]any{
			"pane_id": "w1:p1", "shell_pid": 1, "foreground_process_group_id": 77,
			"foreground_processes": []any{map[string]any{"pid": 77, "argv0": "obor"}}}}) // obor lead itself has the foreground
		var buf bytes.Buffer
		r := leadRun{dir: x.p.Root, kit: x.p.Base, env: x.p.Env(x.env...), t: fakeTerminal(x.srv.Client(), x.p.Env(x.env...)), out: &buf, tune: x.launcher}
		rc := r.run(context.Background(), c.args)
		out := buf.String()
		if rc != 0 || lastLine(out) != "STARTING pj-lead in this pane (w1:p1) once obor lead exits" || strings.Contains(out, "SCHEDULED") {
			t.Fatalf("own pane %v: exit %d\n%s", c.args, rc, out)
		}
		if len(x.spawn) != 1 || strings.Join(x.spawn[0], " ") != c.want {
			t.Errorf("own pane %v: one detached restart %q: %v", c.args, c.want, x.spawn)
		}
		if calls := x.calls(); strings.Contains(calls, "agent.start") || strings.Contains(calls, "pane.send_input") {
			t.Errorf("nothing typed while obor lead has the foreground:\n%s", calls)
		}
	}
}

// obor lead in the lead's own pane with the kind's args absent: the start's argv is built before anything is
// scheduled, so obor lead itself refuses in the foreground and starts no detached run.
func TestLeadOwnPaneRefusesBeforeScheduling(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t, func(c map[string]any) {
		delete(c["agents"].(map[string]any)["kinds"].(map[string]any), "claude")
	})
	x.f.Shell("w1:p1", "pj-lead", x.p.Root)
	x.env = []string{"OBOR_PANE=w1:p1"}
	x.srv.Reply("pane.process_info", map[string]any{"type": "pane_process_info", "process_info": map[string]any{
		"pane_id": "w1:p1", "shell_pid": 1, "foreground_process_group_id": 77,
		"foreground_processes": []any{map[string]any{"pid": 77, "argv0": "obor"}}}}) // obor lead itself has the foreground
	out, rc := x.run(t)
	want := `FAIL pj-lead: agents.kinds.claude.args is absent: run obor setup agents (or set "args": [] for none)`
	if rc != 1 || lastLine(out) != want {
		t.Fatalf("absent args in the lead's own pane: exit %d\n%s", rc, out)
	}
	if len(x.spawn) != 0 {
		t.Errorf("refused before scheduling: %v", x.spawn)
	}
	if calls := x.calls(); strings.Contains(calls, "agent.start") || strings.Contains(calls, "pane.send_input") {
		t.Errorf("nothing typed or started:\n%s", calls)
	}
}

func TestLeadNoPaneSetsUp(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t)
	out, rc := x.run(t)
	// No pane of the project anywhere: its own herdr workspace first, wn1.
	if rc != 0 || lastLine(out) != "OK pj-lead runs in workspace proj, tab lead (pane wn1:n2)" {
		t.Fatalf("no pane: exit %d\n%s", rc, out)
	}
	c := x.calls()
	if !strings.Contains(c, `workspace.create {"cwd":"`+x.p.Root+`","focus":false,"label":"proj"}`) ||
		!strings.Contains(c, `tab.create {"cwd":"`+x.p.Root+`","env":{"OBOR_AGENT":"","OBOR_LANE":"","OBOR_OPENCODE_MODEL":"","OBOR_OPENCODE_RESUME":"","OBOR_PANE":"","OBOR_PI_RESUME":"","OBOR_ROLE":"lead","OPENCODE_CONFIG":"","OPENCODE_DISABLE_CLAUDE_CODE_SKILLS":""},"focus":false,"label":"lead","workspace_id":"wn1"}`) ||
		!strings.Contains(c, "export OBOR_ROLE=lead OBOR_PANE=wn1:n2 ") || // the new pane's id, before the start
		!strings.Contains(noSessionID(c), startCall("pj-lead", "wn1:n2", "--model", "opus", "--permission-mode", "auto", "--session-id", "NEW", "--name", "proj pj-lead", "/obor:lead")) || strings.Contains(c, "--resume") {
		t.Errorf("obor setup role lead (no flag: a new tab lead), fresh:\n%s", c)
	}
}

// only a new pane needs roles.lead.
func TestLeadNoRoleTypeFailsOnlyForANewPane(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t, testkit.Set("agents.roles.lead", ""))
	out, rc := x.run(t)
	if rc != 1 || !strings.HasPrefix(lastLine(out), "FAIL roles.lead is not set") {
		t.Errorf("no roles.lead, no pane: exit %d\n%s", rc, out)
	}
	if c := x.calls(); strings.Contains(c, "tab create") || strings.Contains(c, "agent.start") {
		t.Errorf("no roles.lead: no tab, no start:\n%s", c)
	}
}

func TestLeadUntypedRunningOrLabelled(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t, testkit.Set("agents.roles.lead", ""))
	x.f.Agent("w1:p1", "pj-lead", "working", x.p.Root).Label = "pj-lead"
	if out, rc := x.run(t); rc != 0 || lastLine(out) != "OK pj-lead runs (pane w1:p1)" {
		t.Errorf("untyped running lead: exit %d\n%s", rc, out)
	}

	x = newLeadFx(t, testkit.Set("agents.roles.lead", ""))
	x.f.Shell("w1:p1", "pj-lead", x.p.Root).Session = "old-sid"
	x.p.Session("pj-lead", "old-sid") // a resume reads the record, never herdr's session
	out, rc := x.run(t, "--resume")
	if rc != 0 || lastLine(out) != "RESTARTED pj-lead (pane w1:p1, session old-sid)" {
		t.Fatalf("untyped labelled pane: exit %d\n%s", rc, out)
	}
	if c := x.calls(); !strings.Contains(c, `"kind":"claude","name":"pj-lead","pane_id":"w1:p1"`) ||
		!strings.Contains(c, `"--resume","old-sid"`) || strings.Contains(c, "tab create") {
		t.Errorf("untyped labelled pane: resumes old-sid in w1:p1 as claude, no new tab:\n%s", c)
	}
}

func TestLeadUsage(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t)
	for _, args := range [][]string{{"--fres"}, {"lead"}, {"--fresh"}, {"--fresh2"}, {"--resume", "--nope"}, {""}} {
		if out, rc := x.run(t, args...); rc != 1 || lastLine(out) != "FAIL "+help.Usage("lead") {
			t.Errorf("obor lead %q: exit %d\n%s", args, rc, out)
		}
	}
	if c := x.calls(); c != "" {
		t.Errorf("refused before herdr is asked: %q", c)
	}
}

// the lead's first prompt names its skill for every kind, in a labelled pane and in a new tab: the slash command
// where the kind takes it, here the skill file a codex lead reads; --resume none.
func TestLeadStartPromptPerKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		prep func(x *leadFx)
		want string // the OK/RESTARTED line's prefix
	}{
		{"codex lead, labelled pane", func(x *leadFx) { x.f.Shell("w1:p1", "pj-lead", x.p.Root) }, "RESTARTED pj-lead"},
		{"codex lead, new tab", nil, "OK pj-lead runs in workspace proj, tab lead (pane wn1:n2)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := newLeadFx(t, testkit.Set("agents.roles.lead", "luna"))
			x.env = []string{"OBOR_PLUGIN_ROOT=" + x.p.Base} // the kit the prompt names, derived in a real run
			if c.prep != nil {
				c.prep(x)
			}
			if out, rc := x.run(t); rc != 0 || !strings.HasPrefix(lastLine(out), c.want) {
				t.Fatalf("exit %d\n%s", rc, out)
			}
			calls := x.calls()
			if prompt := "[obor] read " + x.p.Base + "/skills/lead/SKILL.md and follow it"; !strings.Contains(calls, "agent.start") ||
				!strings.Contains(calls, prompt) || strings.Contains(calls, "/obor:lead") {
				t.Errorf("started without the plain prompt %q:\n%s", prompt, calls)
			}
		})
	}
}

// a stopped project is woken before its lead: obor start's steps run first (its STARTED line, no marker,
// the project registered), then the lead starts; a start that fails ends obor lead with its error at once and starts
// no lead; a running project runs no start at all.
func TestLeadWakesAStoppedProjectFirst(t *testing.T) {
	t.Run("stopped", func(t *testing.T) {
		fakeLaunchctl(t) // the start installs serve (darwin); no t.Parallel: the fake is the process's
		x := newLeadFx(t)
		if err := project.WriteStopMarker(x.p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
			t.Fatal(err)
		}
		out, rc, serve := x.runWakes(t, true)
		if rc != 0 || !strings.HasSuffix(out, "OK pj-lead runs in workspace proj, tab lead (pane wn1:n2)\n") || serve.asks == 0 {
			t.Fatalf("stopped: exit %d\n%s", rc, out)
		}
		started, lead := strings.Index(out, "STARTED proj (agents start on first use)"), strings.Index(out, "OK lead:")
		if started < 0 || started > lead {
			t.Errorf("start's STARTED not printed before the lead starts:\n%s", out)
		}
		if project.Stopped(x.p.Root) {
			t.Error("the marker survives: the project was not woken")
		}
		if _, ok := project.RootOf("proj", x.p.Env()); !ok {
			t.Error("the woken project is not in the machine's list")
		}
		if c := x.calls(); !strings.Contains(c, "tab.create") || !strings.Contains(c, "agent.start") {
			t.Errorf("the lead did not launch after the start:\n%s", c)
		}
	})
	t.Run("serve's own stop, cut before its marker", func(t *testing.T) {
		fakeLaunchctl(t)
		x := newLeadFx(t)
		if err := project.BeginStopping(x.p.Root, project.StopMarker{At: time.Now(), Why: project.NoAgentWhy}); err != nil {
			t.Fatal(err)
		}
		out, rc, _ := x.runWakes(t, true)
		if rc != 0 || !strings.Contains(out, "STARTED proj") || !strings.HasSuffix(out, "OK pj-lead runs in workspace proj, tab lead (pane wn1:n2)\n") {
			t.Fatalf("exit %d\n%s", rc, out)
		}
		if project.Stopped(x.p.Root) || project.Stopping(x.p.Root) {
			t.Error("the project was not woken: its stop's file or marker is left")
		}
	})
	t.Run("stopped, start fails", func(t *testing.T) {
		fakeLaunchctl(t)
		x := newLeadFx(t)
		if err := project.WriteStopMarker(x.p.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
			t.Fatal(err)
		}
		out, rc, _ := x.runWakes(t, false)
		if rc != 1 || !strings.Contains(out, "FAIL obor serve does not answer for ") || strings.Contains(out, "OK lead") {
			t.Fatalf("start fails: exit %d\n%s", rc, out)
		}
		if c := x.calls(); c != "" {
			t.Errorf("start failed, yet herdr was asked (a lead started?):\n%s", c)
		}
		if _, err := os.Stat(project.StartingFile(x.p.Root)); err != nil {
			t.Errorf("no starting file for obor start's rerun: %v", err)
		}
	})
	t.Run("running", func(t *testing.T) {
		x := newLeadFx(t)
		out, rc, serve := x.runWakes(t, true)
		if rc != 0 || !strings.HasSuffix(out, "OK pj-lead runs in workspace proj, tab lead (pane wn1:n2)\n") || strings.Contains(out, "STARTED") {
			t.Fatalf("running: exit %d\n%s", rc, out)
		}
		if serve.asks != 0 {
			t.Errorf("a running project: start asked serve %d times", serve.asks)
		}
	})
}

// runInit is obor lead in a project with no .obor/config.json: initRun stands for obor init (it writes the config
// as a real init would when initRC is 0) and counts its runs.
func (x *leadFx) runInit(t *testing.T, initRC int, runs *int) (string, int) {
	t.Helper()
	var out bytes.Buffer
	r := leadRun{dir: x.p.Root, kit: x.p.Base, env: x.p.Env(), t: fakeTerminal(x.srv.Client(), x.p.Env()), out: &out, tune: x.launcher,
		initRun: func(ctx context.Context) int {
			*runs++
			out.WriteString("OK init step\n")
			if initRC == 0 {
				x.p.Config(testkit.Set("agents.roles.lead", "opus"))
			}
			return initRC
		}}
	rc := r.run(context.Background(), nil)
	return out.String(), rc
}

// No config: the one line, then init's steps and its rc: obor lead starts no lead itself (init does, as its last step).
func TestLeadWithoutAConfigRunsInitAndReturnsItsRC(t *testing.T) {
	t.Parallel()
	x := &leadFx{p: testkit.NewPlain(t), f: herdrtest.New()}
	x.srv = herdrtest.Serve(t, x.f)
	if _, err := os.Stat(x.p.Path(".obor/config.json")); !os.IsNotExist(err) {
		t.Fatalf("precondition: the config exists (%v)", err)
	}
	runs := 0
	out, rc := x.runInit(t, 0, &runs)
	lines := strings.Split(out, "\n")
	if rc != 0 || runs != 1 || lines[0] != "no obor config here: running obor init" || lines[1] != "OK init step" {
		t.Fatalf("exit %d, init runs %d\n%s", rc, runs, out)
	}
	if c := x.calls(); strings.Contains(c, "tab.create") || len(x.spawn) != 0 {
		t.Errorf("obor lead started a lead after init (init does that):\n%s\n%s", out, c)
	}
}

// Outside a repository: init runs too (it makes the repository), and its rc is the result.
func TestLeadOutsideARepositoryRunsInit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := project.Find(dir); err == nil {
		t.Skip("the temp dir is inside a repository")
	}
	var out bytes.Buffer
	runs := 0
	r := leadRun{dir: dir, env: project.OSEnv, out: &out, initRun: func(context.Context) int { runs++; return 7 }}
	if rc := r.run(context.Background(), nil); rc != 7 || runs != 1 || out.String() != "no obor config here: running obor init\n" {
		t.Fatalf("exit %d, init runs %d\n%s", rc, runs, out.String())
	}
}

// A config that exists but does not load: the load error in the text, init not run.
func TestLeadBrokenConfigNamesItsError(t *testing.T) {
	t.Parallel()
	x := &leadFx{p: testkit.NewPlain(t), f: herdrtest.New()}
	x.srv = herdrtest.Serve(t, x.f)
	if err := os.MkdirAll(x.p.Path(".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(x.p.Path(".obor/config.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, loadErr := config.Load(x.p.Root)
	if loadErr == nil {
		t.Fatal("precondition: the broken config loads")
	}
	runs := 0
	out, rc := x.runInit(t, 0, &runs)
	want := "FAIL the config does not load: " + loadErr.Error() + " (obor config validate)"
	if rc != 1 || runs != 0 || strings.TrimSpace(out) != want {
		t.Errorf("exit %d, init runs %d, out %q; want %q", rc, runs, out, want)
	}
}

// A config with no project.agent_prefix derives no lead name: obor lead says what to do and asks the terminal nothing
// (an unlabelled pane is not the lead).
func TestLeadWithoutAPrefixTouchesNoPane(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t, testkit.Set("project.agent_prefix", ""))
	x.f.Agent("w1:p1", "", "idle", x.p.Root) // unlabelled: its label "" must not match the lead's empty name
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Prefix() != "" || cfg.AgentName("lead", "") != "" {
		t.Fatalf("precondition: no prefix and no lead name, got %q / %q", cfg.Prefix(), cfg.AgentName("lead", ""))
	}
	out, rc := x.run(t)
	if rc != 1 || strings.TrimSpace(out) != "FAIL "+config.NoPrefixLine {
		t.Errorf("exit %d, out %q; want FAIL %s", rc, out, config.NoPrefixLine)
	}
	if c := x.calls(); c != "" {
		t.Errorf("no pane read or touched, herdr was asked:\n%s", c)
	}
}
