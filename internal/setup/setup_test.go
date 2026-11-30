package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/claude"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/testkit"
)

func TestMain(m *testing.M) {
	// obor init commits a fresh repository's files: git needs an identity in the tests' config-less environment.
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "obor test", "GIT_AUTHOR_EMAIL": "obor-test@example.invalid",
		"GIT_COMMITTER_NAME": "obor test", "GIT_COMMITTER_EMAIL": "obor-test@example.invalid"} {
		os.Setenv(k, v)
	}
	// A start reports its session to the project's serve, which no test here runs: the call ends in 0.2 s, not after
	// retrying for the report's 2 s (1.8 s per pane start). This is the short deadline
	// for calls meant to miss a serve; it is the binary's, so a test here that served would clear it for its calls.
	testkit.Isolate() // before the Setenv: it clears OBOR_*
	os.Setenv("OBOR_CALL_DEADLINE", "0.2")
	os.Exit(testkit.Run(m))
}

// kit is this checkout: the templates and githooks setup reads.
var kit = func() string { d, _ := filepath.Abs("../.."); return d }()

type fx struct {
	*testkit.Project
	h      *herdrtest.Fake
	srv    *herdrtest.Server // the herdr socket setup talks to
	mark   int               // reqs starts here (reset)
	env    []string          // more env for the runs ("VAR=value")
	screen string            // what pane read shows of every pane
	kit    string            // the kit setup reads ("": this checkout)
	// mcpCheck is obor mcp --check (nil: a handshake that works)
	mcpCheck func(project.Env) (string, error)
	rollout  time.Duration // a fresh Codex start's rollout search (0: 20 ms)
	// open is the files processes hold open (launch.Launcher.Open; nil: none)
	open func(pids []int) []string
	// serve is Setup.Serve (obor init's serve install; nil: none)
	serve func(context.Context, *config.Config) (string, string, error)
	// installed is Setup.Installed (the serve LaunchAgent's plist when installed; nil: none is)
	installed func(*config.Config) (string, bool)
	// install is Setup.Install (the machine of the doctor's install checks; nil: an empty one, so a test never reads
	// this machine's CLIs)
	install func() agents.InstallHost
	// shellWait is the launcher's Shell (0: launch.ShellWait), for tests that count on the bound
	shellWait time.Duration
	// host is Setup.host, the git seam (nil: the real calls); fake is the fakeGit of bareFakeGit, which host then is
	host gitHost
	fake *fakeGit
	tb   testing.TB
	// poll and up are the launcher's Poll and Up (0: its defaults, 1 s and 30 s), for a start that polls
	poll, up time.Duration
	// where is serve's where answer to Locate (launch.Launcher.Where; nil: the project's socket, which no test
	// serves: serve down)
	where func(context.Context, wire.WhereReq) (wire.WhereReply, error)
}

// newFx is a project with a config (prefix pj, lanes.dir ../proj-wt, the fixture's models and levels; edits on top) and a fake
// herdr: tab w1:t1 with pane w1:p1, tab w1:t2 with w1:q1 (200×50 each),
// both shells of this project (workspace w1, cwd the root: the project's own tabs). The project is plain
// (testkit.NewPlain): its role worktrees are laid out as files and no git process runs, so a lane comes from
// x.lane; a test of what git does with what setup installs uses newGitFx.
func newFx(t *testing.T, edits ...func(map[string]any)) *fx {
	t.Helper()
	x := bare(t)
	x.Config(edits...)
	return x
}

// newGitFx is newFx in a git repository (testkit.New): for the integration tests, whose subject is the git state setup
// leaves (lane worktrees, core.hooksPath, obor init's commit).
func newGitFx(t *testing.T, edits ...func(map[string]any)) *fx {
	t.Helper()
	x := bareGit(t)
	x.Config(edits...)
	return x
}

// bare is newFx without a config.
func bare(t *testing.T) *fx {
	t.Helper()
	return withHerdr(t, testkit.NewPlain(t))
}

// bareGit is newGitFx without a config.
func bareGit(t *testing.T) *fx {
	t.Helper()
	return withHerdr(t, testkit.New(t))
}

// bareFakeGit is bareGit with no git process: a plain project (testkit.NewDir) that is a repository the fake keeps (one
// commit on main holding the .gitignore testkit.New commits), setup's git calls go to it (Setup.host), and x.Git answers
// from it: for the tests of what setup decides (the steps, the lanes it adds, the hooks path it sets). A test of git's
// own result (a real commit, a real worktree, a real hook) uses bareGit.
func bareFakeGit(t *testing.T) *fx {
	t.Helper()
	x := withHerdr(t, testkit.NewDir(t))
	const ignore = ".task-done.md\n"
	x.Write(".gitignore", ignore)
	x.fake = newFakeGit()
	x.host = x.fake
	if err := x.fake.seed(x.Root, map[string]string{".gitignore": ignore}); err != nil {
		t.Fatal(err)
	}
	return x
}

// newFakeGitFx is newFx on bareFakeGit.
func newFakeGitFx(t *testing.T, edits ...func(map[string]any)) *fx {
	t.Helper()
	x := bareFakeGit(t)
	x.Config(edits...)
	return x
}

// Git is the fixture's git: the fake's answer in a fake-git fixture, else testkit's real git; the test fails on an
// error either way.
func (x *fx) Git(dir string, args ...string) string {
	if x.fake == nil {
		return x.Project.Git(dir, args...)
	}
	x.tb.Helper()
	out, err := x.fake.Git(dir, args...)
	if err != nil {
		x.tb.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}

// gitIn is git -C dir args…: its stdout trimmed and its error.
func gitIn(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// gitOut is git -C dir args…, its stdout trimmed and its error: the fake's in a fake-git fixture, else the real one.
func (x *fx) gitOut(dir string, args ...string) (string, error) {
	if x.fake == nil {
		return gitIn(dir, args...)
	}
	out, err := x.fake.Git(dir, args...)
	return strings.TrimSpace(out), err
}

// hasCommit: dir's repository has a commit.
func (x *fx) hasCommit(dir string) bool {
	_, err := x.gitOut(dir, "rev-parse", "-q", "--verify", "HEAD")
	return err == nil
}

// lane is `obor setup lane <name>` in a plain project: the lane's worktree is laid out as files first
// (testkit.PlainLane), so setup finds it and runs no git; the config edit, links and lane_setup are setup's.
func (x *fx) lane(t *testing.T, name string) string {
	t.Helper()
	x.PlainLane(name, "")
	return x.ok(t, "lane", name)
}

// withHerdr is p with the fake herdr of newFx.
func withHerdr(t *testing.T, p *testkit.Project) *fx {
	t.Helper()
	h := herdrtest.New()
	h.Tab("w1:t1", 200, 50, "w1:p1")
	h.Tab("w1:t2", 200, 50, "w1:q1")
	x := &fx{Project: p, h: h, srv: herdrtest.Serve(t, h), tb: t}
	x.srv.ClosePanes = true
	for _, p := range h.Panes {
		p.Cwd = x.Root // in workspace w1, its id's
	}
	// A screen applies to every pane read, whatever pane it names (the fake's per-pane Screen is empty here), after
	// what the pane's shell printed (the env line's mark).
	x.srv.Before(func(r herdrtest.Request) {
		if x.screen == "" || r.Method != "pane.read" {
			return
		}
		var p struct {
			Pane string `json:"pane_id"`
		}
		if json.Unmarshal(r.Params, &p) == nil {
			x.h.Set(p.Pane, func(p *herdrtest.Pane) {
				if !strings.Contains(p.Screen, x.screen) {
					p.Screen += x.screen
				}
			})
		}
	})
	return x
}

// run is `obor setup <args>` in the main checkout: its output and exit code.
func (x *fx) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	return x.runIn(t, x.Root, args...)
}

// runIn is `obor setup <args>` with dir as the caller's cwd: its output and exit code.
func (x *fx) runIn(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	s, out := x.newSetup(t)
	s.Dir = dir
	rc := s.Run(context.Background(), args)
	return out.String(), rc
}

// newSetup is the Setup runIn builds, with its own output buffer (nil: none), for a start `obor setup` does not run
// itself: the owner's drive agent (obor drive, StartDrive).
func (x *fx) newSetup(t *testing.T) (*Setup, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	k := kit
	if x.kit != "" {
		k = x.kit
	}
	check := x.mcpCheck
	if check == nil {
		check = func(project.Env) (string, error) { return "MCP OK (-: no tools)", nil }
	}
	rollout := x.rollout
	if rollout == 0 {
		rollout = 20 * time.Millisecond
	}
	open := x.open
	if open == nil {
		open = func([]int) []string { return nil }
	}
	install := x.install
	if install == nil {
		install = func() agents.InstallHost { return agents.InstallHost{} }
	}
	env, h := x.Env(x.env...), x.srv.Client()
	return &Setup{Kit: k, Env: env, T: &herdr.Setup{Socket: h, Env: env}, Out: &out, McpCheck: check,
		Launcher: func(cfg *config.Config) port.Launcher {
			return &launch.Launcher{Cfg: cfg, Env: env, Kit: k, H: h, Out: &out, Rollout: rollout, Open: open, Poll: x.poll, Up: x.up,
				Where: x.where, Shell: x.shellWait}
		}, Serve: x.serve, Installed: x.installed, Install: install, host: x.host}, &out
}

// reqs is the requests the fake herdr socket got since reset, each as req's one line, e.g. "pane.split cwd=/w
// direction=right env={OBOR_AGENT=,OBOR_LANE=,OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=worker,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=} target_pane_id=w1:p1".
func (x *fx) reqs() []string {
	all := x.srv.Requests()
	var out []string
	for _, r := range all[min(x.mark, len(all)):] {
		out = append(out, req(r))
	}
	return out
}

// reset starts the request log over: reqs then shows only later requests.
func (x *fx) reset() { x.mark = len(x.srv.Requests()) }

// req is one request as one line: its method, then its params by name (a map's keys and a list's items sorted, so a
// line is the same however herdr's JSON orders them).
func req(r herdrtest.Request) string {
	var m map[string]any
	if len(r.Params) == 0 || json.Unmarshal(r.Params, &m) != nil || len(m) == 0 {
		return r.Method
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+param(m[k]))
	}
	return r.Method + " " + strings.Join(parts, " ")
}

// param is one request param as a log line reads it: a string bare, a list as [a b] and a map as {k=v,…}, else JSON.
func param(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []any:
		items := make([]string, 0, len(v))
		for _, x := range v {
			items = append(items, param(x))
		}
		return "[" + strings.Join(items, " ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]string, 0, len(keys))
		for _, k := range keys {
			items = append(items, k+"="+param(v[k]))
		}
		return "{" + strings.Join(items, ",") + "}"
	}
	if b, err := json.Marshal(v); err == nil {
		return string(b)
	}
	return fmt.Sprint(v)
}

// noAgents: herdr runs no agent (tab panes stay, at their shells, labels kept; agent-only panes go).
func (x *fx) noAgents() {
	var kept []*herdrtest.Pane
	for _, p := range x.h.Panes {
		if p.Tab != "" {
			p.Kind, p.Name, p.Status = "", "", ""
			kept = append(kept, p)
		}
	}
	x.h.Panes = kept
}

// running: herdr runs these agents (name, cwd), each in a pane of its own; no other.
func (x *fx) running(agents ...[2]string) {
	x.noAgents()
	for i, a := range agents {
		x.h.Agent(fmt.Sprintf("w1:x%d", i+1), a[0], "idle", a[1]).Label = a[0] // labelled, as obor's start leaves its pane
	}
}

// serveSaysNone: serve answers every where request with no proof (it runs, it identifies no pane).
func serveSaysNone(context.Context, wire.WhereReq) (wire.WhereReply, error) {
	return wire.WhereReply{State: wire.WhereNone, Why: "no proof"}, nil
}

// otherProject is a repository beside the project, no pane of which is the project's.
func (x *fx) otherProject(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(x.Base, "other")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// projectStep is the project step of `obor init` (initProject calls it too): the files it writes, its lines, or the
// error.
func (x *fx) projectStep(t *testing.T, name, prefix string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	k := kit
	if x.kit != "" {
		k = x.kit
	}
	s := &Setup{Kit: k, Dir: x.Root, Env: x.Env(), T: &herdr.Setup{Socket: x.srv.Client(), Env: x.Env()}, Out: &out,
		host: x.host}
	if err := s.findRoot(); err != nil {
		t.Fatal(err)
	}
	_, err := s.initProject(name, prefix)
	return out.String(), err
}

// ok runs and wants exit 0.
func (x *fx) ok(t *testing.T, args ...string) string {
	t.Helper()
	out, rc := x.run(t, args...)
	if rc != 0 {
		t.Fatalf("setup %v: exit %d\n%s", args, rc, out)
	}
	return out
}

// failing runs and wants exit 1 and the FAIL line want last.
func (x *fx) failing(t *testing.T, want string, args ...string) string {
	t.Helper()
	out, rc := x.run(t, args...)
	if rc != 1 || last(out) != want {
		t.Fatalf("setup %v: exit %d, last line %q, want %q\n%s", args, rc, last(out), want, out)
	}
	return out
}

func last(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	return lines[len(lines)-1]
}

// named hides the session id obor names a fresh Claude start with: it is random, so the expectations write
// it NEW.
var namedRE = regexp.MustCompile(`--session-id [0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)

// settingsFileRE is a start's --settings <the agent's settings file in the state dir>: the expectations write the
// path <file>.
var settingsFileRE = regexp.MustCompile(`--settings \S+/\.obor/state/settings/[^/ ]+\.json`)

func named(text string) string {
	return settingsFileRE.ReplaceAllString(namedRE.ReplaceAllString(text, "--session-id NEW"), "--settings <file>")
}

func has(t *testing.T, text, want, what string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("%s: no %q in\n%s", what, want, text)
	}
}

func hasNot(t *testing.T, text, unwanted, what string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Errorf("%s: %q in\n%s", what, unwanted, text)
	}
}

func count(text, line string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if l == line {
			n++
		}
	}
	return n
}

// --- init -------------------------------------------------------------------------------------------------------------

// bash setup.test.sh case_init_never_overwrites_and_is_idempotent
func TestInitNeverOverwritesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	x := bare(t)
	x.Write("docs/agents/lead.md", "mine\n")
	x.Write(".gitignore", x.Read(".gitignore")+".obor/state/") // no trailing newline: appended lines must not glue on
	out, err := x.projectStep(t, "", "pj")
	if err != nil {
		t.Fatalf("project step: %v\n%s", err, out)
	}
	has(t, out, "skip docs/agents/lead.md (exists)", "existing doc said")
	if x.Read("docs/agents/lead.md") != "mine\n" {
		t.Error("existing role doc kept")
	}
	gi := x.Read(".gitignore")
	if count(gi, ".obor/local.json") != 1 || count(gi, ".obor/state/") != 1 {
		t.Errorf("no repeat, new line after the unterminated one:\n%s", gi)
	}

	x.Write("docs/agents/worker.md", "edited\n")
	x.Write(".obor/config.json", strings.Replace(x.Read(".obor/config.json"), `"name": "proj"`, `"name": "kept"`, 1))
	if !strings.Contains(x.Read(".obor/config.json"), `"name": "kept"`) {
		t.Fatal("precondition: name edited")
	}
	out, err = x.projectStep(t, "other", "zz")
	if err != nil {
		t.Fatalf("project step: %v\n%s", err, out)
	}
	has(t, out, "skip .obor/config.json (exists)", "config skipped")
	has(t, out, "skip BACKLOG.md (exists)", "backlog skipped")
	has(t, out, "skip docs/decisions.md (exists)", "decisions skipped")
	cfg, _ := config.Load(x.Root)
	if cfg.Data.Project.Name != "kept" || cfg.Data.Project.AgentPrefix != "pj" {
		t.Errorf("config not overwritten: %q %q", cfg.Data.Project.Name, cfg.Data.Project.AgentPrefix)
	}
	if x.Read("docs/agents/worker.md") != "edited\n" {
		t.Error("role doc not overwritten")
	}
	if x.Read(".gitignore") != gi {
		t.Errorf("gitignore unchanged on rerun:\n%s", x.Read(".gitignore"))
	}
	hasNot(t, out, "created", "nothing created on rerun")
}

// bash setup.test.sh case_init_refuses_a_bad_prefix
func TestInitRefusesABadPrefix(t *testing.T) {
	t.Parallel()
	x := bare(t)
	_, err := x.projectStep(t, "", "Bad_Prefix")
	if err == nil || err.Error() != "bad prefix Bad_Prefix (must match ^[a-z][a-z0-9-]{0,7}$)" {
		t.Fatalf("err %v", err)
	}
	if x.Exists(".obor/config.json") {
		t.Error("no config written")
	}
}

func TestDefaultPrefix(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"obor-kit": "obor", "My Proj": "mypr", "2048 game": "game", "42": "obor",
		"axis-alies": "axis"} {
		if got := defaultPrefix(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// `obor setup` has no init subcommand (obor init sets a project up): the usage line names no init, and
// an init subcommand is unknown.
func TestSetupUsageNamesNoInit(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.failing(t, "FAIL "+Usage(), "init", "--prefix", "pj")
	hasNot(t, Usage(), "init", "the usage line")
}

// --- lane -------------------------------------------------------------------------------------------------------------

// lanes are L-01 … L-NN in order: setup lane takes a configured lane or the next one, nothing else, and one
// name only (no type).
func TestLaneTakesOnlyTheNextLNN(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	for _, name := range []string{"O-01", "L-02", "review"} {
		x.failing(t, "FAIL lanes are L-01 … L-NN in order (lanes: 0): the next one is L-01", "lane", name)
		if x.Exists(x.LaneDir(name)) {
			t.Errorf("worktree %s made", name)
		}
	}
	x.lane(t, "L-01")
	x.failing(t, "FAIL lanes are L-01 … L-NN in order (lanes: 1): the next one is L-02", "lane", "L-03")
	x.lane(t, "L-02")
	if cfg, _ := config.Load(x.Root); cfg.LaneCount() != 2 {
		t.Errorf("lanes = %d, want 2", cfg.LaneCount())
	}
	for _, args := range [][]string{{"lane"}, {"lane", "L-03", "opus"}} {
		if out, rc := x.run(t, args...); rc != 1 || !strings.Contains(last(out), "usage: obor setup lane <L-NN> |") {
			t.Errorf("%q: exit %d, %q", args, rc, last(out))
		}
	}
}

// a lane pane without --start is labelled and starts nothing; with --start it runs the default kind with no
// model (no dispatch names one), as obor restart does.
func TestPaneOnALaneStartsTheDefaultKindWithoutADispatch(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.lane(t, "L-01")
	x.reset()
	out := x.ok(t, "pane", "L-01", "--tab", "w1:t1")
	has(t, out, "no agent started", "a pane without --start")
	got := strings.Join(x.reqs(), "\n")
	has(t, got, "pane.split", "the pane is made")
	has(t, got, "OBOR_LANE=L-01", "the lane's env")
	if strings.Contains(got, "agent.start") {
		t.Errorf("no agent starts: %s", got)
	}
	x.reset()
	x.ok(t, "pane", "L-01", "--pane", "w1:n1", "--start")
	has(t, named(strings.Join(x.reqs(), "\n")), "agent.start args=["+laneArgs+" --session-id NEW --name proj pj-l-01] kind=claude name=pj-l-01", "the default kind, no model")
}

// the owner's drive agent (role driver) is a lane's agent too: its Claude start is strict — obor's MCP server
// alone, the user's MCP servers out of its context on every job.
func TestDriveStartIsStrict(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.lane(t, "L-01")
	x.reset()
	s, out := x.newSetup(t)
	s.Dir = x.Root
	if err := s.StartDrive(context.Background(), Drive{Task: "T-1", Agent: "pj-l-01-drive", Lane: "L-01", Cwd: x.LaneDir("L-01"),
		Prompt: "drive T-1"}); err != nil {
		t.Fatalf("StartDrive: %v\n%s", err, out)
	}
	reqs := strings.Join(x.reqs(), "\n")
	has(t, reqs, "OBOR_ROLE=driver", "the drive agent's role")
	has(t, named(reqs), "agent.start args=["+laneArgs+" --session-id NEW --name proj pj-l-01-drive -- drive T-1] kind=claude name=pj-l-01-drive", "a strict start, obor's server alone")
}

// A drive start whose lane already holds another agent (serve and the terminal prove the drive in no pane) is
// refused: the occupant labelled with a name the config gives an agent is stopped by that name, any other (a pane
// nobody labelled: its kind; a person's label) is quit in its pane, since obor restart <label> --stop could not stop
// it.
func TestDriveStartQuitHintNamesAnUnlabelledPane(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, label, want string }{
		{"unlabelled", "", "claude still runs in lane L-01 (pane w1:x1): quit the agent in pane w1:x1 first"},
		{"a person's label", "notes", "notes still runs in lane L-01 (pane w1:x1): quit the agent in pane w1:x1 first"},
		{"labelled", "pj-l-01", "pj-l-01 still runs in lane L-01 (pane w1:x1): obor restart pj-l-01 --stop first"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFx(t)
			x.lane(t, "L-01")
			x.where = serveSaysNone
			x.h.Agent("w1:x1", "claude", "idle", x.LaneDir("L-01")).Label = c.label
			s, _ := x.newSetup(t)
			s.Dir = x.Root
			err := s.StartDrive(context.Background(), Drive{Task: "T-07", Agent: "pj-l-01-drive", Lane: "L-01",
				Cwd: x.LaneDir("L-01"), Prompt: "drive T-07"})
			if err == nil || err.Error() != c.want {
				t.Errorf("StartDrive: %v, want %q", err, c.want)
			}
		})
	}
}

// A drive's name is its lane's (config.AgentLookup): another project's pane labelled with it is that project's. Its
// idle pane is no home of this drive (a new pane is placed and the drive starts there), and its live drive is no
// proof that this one runs (refused, nothing started). obor drive's retry is the same start.
func TestDriveStartLeavesAnotherProjectsDrivePane(t *testing.T) {
	t.Parallel()
	drive := func(t *testing.T, x *fx) (string, error) {
		t.Helper()
		s, out := x.newSetup(t)
		s.Dir = x.Root
		err := s.StartDrive(context.Background(), Drive{Task: "T-07", Agent: "pj-l-01-drive", Lane: "L-01",
			Cwd: x.LaneDir("L-01"), Prompt: "drive T-07"})
		return out.String(), err
	}
	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		x := newFx(t)
		x.lane(t, "L-01")
		foreign := x.h.Shell("w1:f1", "pj-l-01-drive", x.otherProject(t))
		if foreign.Kind != "" || foreign.Label != "pj-l-01-drive" {
			t.Fatalf("precondition: another project's idle pane labelled with the drive's name: %+v", foreign)
		}
		x.reset()
		if out, err := drive(t, x); err != nil {
			t.Fatalf("StartDrive: %v\n%s", err, out)
		}
		calls := named(strings.Join(x.reqs(), "\n"))
		has(t, calls, "label=pj-l-01-drive pane_id=wn1:n2", "a pane of the drive's own, labelled")
		has(t, calls, "kind=claude name=pj-l-01-drive pane_id=wn1:n2", "the drive starts in it")
		hasNot(t, calls, "w1:f1", "the other project's pane untouched")
	})
	t.Run("live", func(t *testing.T) {
		t.Parallel()
		x := newFx(t)
		x.lane(t, "L-01")
		other := x.otherProject(t)
		x.h.Agent("w1:f1", "pj-l-01-drive", "idle", other).Label = "pj-l-01-drive"
		x.reset()
		out, err := drive(t, x)
		want := "pj-l-01-drive runs in pane w1:f1 with cwd " + other + ", outside " + x.Root + " (another project's " +
			"agent of that name? the config's prefix names every agent: obor setup rename changes it)"
		if err == nil || err.Error() != want {
			t.Errorf("StartDrive: %v, want %q\n%s", err, want, out)
		}
		hasNot(t, out, "already running", "another project's drive is not this one running")
		hasNot(t, strings.Join(x.reqs(), "\n"), "agent.start", "nothing started")
	})
}

// A drive whose running pane the owner relabelled is that drive running (the terminal holds its name there): obor
// drive's retry says so and starts nothing; it is not refused as another agent in its lane.
func TestDriveRetryFindsItsRelabelledPane(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.lane(t, "L-01")
	x.h.Agent("w1:x1", "pj-l-01-drive", "idle", x.LaneDir("L-01")).Label = "notes"
	x.reset()
	s, out := x.newSetup(t)
	s.Dir = x.Root
	if err := s.StartDrive(context.Background(), Drive{Task: "T-07", Agent: "pj-l-01-drive", Lane: "L-01",
		Cwd: x.LaneDir("L-01"), Prompt: "drive T-07"}); err != nil {
		t.Fatalf("StartDrive: %v\n%s", err, out)
	}
	if got := last(out.String()); got != "OK L-01: pj-l-01-drive already running" {
		t.Errorf("last line %q, want the drive running", got)
	}
	for _, m := range []string{"pane.split", "pane.rename", "pane.send_input", "agent.start"} {
		hasNot(t, strings.Join(x.reqs(), "\n"), m, "nothing touched")
	}
}

// A drive's failed start prints the drive's own command: obor drive <T-xx> starts its agent again with its prompt,
// where a restart would start the driver role with no prompt of the drive's. The error carries that command
// (project.RetryHint) unless its hint names something else to do (a trust dialog), so obor drive adds no second one.
func TestDriveStartHintNamesTheDrive(t *testing.T) {
	t.Parallel()
	drive := func(t *testing.T, x *fx) error {
		t.Helper()
		s, _ := x.newSetup(t)
		s.Dir = x.Root
		return s.StartDrive(context.Background(), Drive{Task: "T-07", Agent: "pj-l-01-drive", Lane: "L-01",
			Cwd: x.LaneDir("L-01"), Type: "luna", Prompt: "drive T-07"})
	}
	t.Run("a pane that never becomes a shell", func(t *testing.T) {
		t.Parallel()
		x := newFx(t)
		x.lane(t, "L-01")
		x.h.NewPaneBusy = 15 * time.Second
		x.shellWait = 300 * time.Millisecond
		err := drive(t, x)
		if want := "pane w1:n1 is not an available shell after 300ms: start the agent there with obor drive T-07"; err == nil || err.Error() != want {
			t.Errorf("StartDrive: %v, want %q", err, want)
		}
		if err != nil && !project.RetryHinted(err) {
			t.Errorf("StartDrive: %v; want the error to carry the drive's command", err)
		}
	})
	t.Run("a startup dialog", func(t *testing.T) {
		t.Parallel()
		x := newFx(t)
		x.lane(t, "L-01")
		x.screen = "Updating Codex via npm install -g @openai/codex\nUpdated to 0.161.0. Restart Codex.\n$ \n"
		x.srv.Fail("agent.start", "agent_exited", "the agent exited")
		err := drive(t, x)
		if want := "start failed in w1:n1 (codex updated itself and exited in pane w1:n1: start it again with obor drive T-07)"; err == nil || err.Error() != want {
			t.Errorf("StartDrive: %v, want %q", err, want)
		}
		if err != nil && !project.RetryHinted(err) {
			t.Errorf("StartDrive: %v; want the error to carry the drive's command", err)
		}
	})
	t.Run("a trust dialog, whose hint names no command", func(t *testing.T) {
		t.Parallel()
		x := newFx(t)
		x.lane(t, "L-01")
		x.screen = "Trust this folder?"
		x.srv.Fail("agent.start", "agent_not_ready", "blocked during startup")
		err := drive(t, x)
		if want := "start failed in w1:n1 (pj-l-01-drive waits at a 'Trust this folder?' dialog in pane w1:n1: select its " +
			"trust option there (once per repo))"; err == nil || err.Error() != want {
			t.Errorf("StartDrive: %v, want %q", err, want)
		}
		if err != nil && project.RetryHinted(err) {
			t.Errorf("StartDrive: %v; want no command, so obor drive adds the retry", err)
		}
	})
}

// bash setup.test.sh case_lane_refuses_unknown_type_type_change_and_failing_setup: a failing lane_setup fails the lane.
func TestLaneRefusesAFailingSetup(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("lanes.setup", "echo boom; exit 3"))
	x.PlainLane("L-01", "") // the worktree is git's (TestLaneAddsConfigWorktreeLinksAndRunsLaneSetup): here, files
	out := x.failing(t, "FAIL lane_setup exited 3 in "+x.LaneDir("L-01")+": echo boom; exit 3", "lane", "L-01")
	has(t, out, "boom", "setup output shown")
}

// Serve's add (EnsureLane) writes the lane's add marker before it starts: a lane_setup failing after the worktree is
// there leaves it (the lane table calls the lane missing: checks' TestLanePendingAddIsMissing), `obor setup lane`
// succeeding (the manual repair) removes it, and so does a later add that succeeds.
func TestEnsureLaneMarksTheAddUntilItSucceeds(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("lanes.count", 1), testkit.Set("lanes.setup", "echo boom; exit 3"))
	x.PlainLane("L-01", "")
	marker := project.LaneAddMarker(x.Root, "L-01")
	if x.Exists(marker) || !x.Exists(x.LaneDir("L-01")) {
		t.Fatal("precondition: the lane's worktree there, no add marker")
	}
	s, out := x.newSetup(t)
	s.Dir = x.Root // serve's root (newSetup leaves the cwd's)
	if err := s.EnsureLane(context.Background(), "L-01"); err == nil || !strings.Contains(err.Error(), "lane_setup exited 3") {
		t.Fatalf("EnsureLane: %v, want lane_setup's failure\n%s", err, out)
	}
	if !x.Exists(marker) {
		t.Error("the add whose setup failed left no add marker")
	}
	x.Config(testkit.Set("lanes.setup", "true"))
	x.ok(t, "lane", "L-01")
	if x.Exists(marker) {
		t.Error("obor setup lane succeeding left the add marker")
	}
	s, _ = x.newSetup(t)
	s.Dir = x.Root
	if err := s.EnsureLane(context.Background(), "L-01"); err != nil {
		t.Fatalf("EnsureLane with a passing setup: %v", err)
	}
	if x.Exists(marker) {
		t.Error("the add that succeeded left its marker")
	}
}

// --- pane -------------------------------------------------------------------------------------------------------------

const settings = `--setting-sources project,local --settings <file>`

// laneArgs is a lane agent's start args before its first prompt: obor's MCP server, then the strict flag that
// hides every other one, then the settings.
var laneArgs = "--mcp-config " + claude.MCPConfig(kit) + " --strict-mcp-config " + settings

// bash setup.test.sh case_pane_splits_the_tab_and_starts_the_agent_in_order
func TestPaneSplitsTheTabAndStartsTheAgentInOrder(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.lane(t, "L-01")
	lane := x.LaneDir("L-01")
	out := x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1")
	if last(out) != "OK L-01: pj-l-01 in pane w1:n1" {
		t.Errorf("last line %q", last(out))
	}
	// Locate (the pane list, the terminal's holder of the name), then the lane's panes (no other agent in its worktree)
	// before anything is placed; the new pane's id is herdr's answer to the split (its facts read from the pane list),
	// so its shell, once up, gets the env line with OBOR_PANE before the start; after it, the pane's process info for the start record (the restore's
	// proof that obor started the agent there).
	want := []string{"pane.list", "agent.get target=pj-l-01", "pane.list", "pane.list", "pane.layout pane_id=w1:p1",
		"pane.split cwd=" + lane + " direction=right env={OBOR_AGENT=,OBOR_LANE=L-01,OBOR_LANE_CPUS=2,OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=worker,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=} target_pane_id=w1:p1",
		"pane.list", "pane.process_info pane_id=w1:n1", "pane.process_info pane_id=w1:n1",
		"pane.send_input keys=[Enter] pane_id=w1:n1 text=cd " + lane + " && unset OBOR_AGENT OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS && export OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:n1 OBOR_LANE_CPUS=2 && echo obor-env-M || echo obor-env-M",
		"pane.read lines=60 pane_id=w1:n1 source=recent_unwrapped strip_ansi=true",
		"pane.rename label=pj-l-01 pane_id=w1:n1",
		"agent.start args=[" + laneArgs + " --session-id NEW --name proj pj-l-01] kind=claude name=pj-l-01 pane_id=w1:n1",
		"pane.process_info pane_id=w1:n1"}
	marks := regexp.MustCompile(`obor-env-"?[0-9a-z]+"?`)
	if got := marks.ReplaceAllString(named(strings.Join(x.reqs(), "\n")), "obor-env-M"); got != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

// a lane's pane gets the generic fact OBOR_LANE_CPUS (lanes.cpus) and the project's lanes.env, its
// {cpus} replaced, in the split's env and the env line (setup is one of the three consumers of config.LaneEnv).
func TestPaneLaneEnv(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("lanes.cpus", 3), testkit.Set("lanes.env",
		`{"GOMAXPROCS": "{cpus}", "GOFLAGS": "-p={cpus} -trimpath"}`))
	x.lane(t, "L-01")
	x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1")
	calls := strings.Join(x.reqs(), "\n")
	has(t, calls, "env={GOFLAGS=-p=3 -trimpath,GOMAXPROCS=3,OBOR_AGENT=,OBOR_LANE=L-01,OBOR_LANE_CPUS=3,"+
		"OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=worker,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=}", "the split's env")
	has(t, calls, "export OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:n1 GOFLAGS='-p=3 -trimpath' GOMAXPROCS=3 "+
		"OBOR_LANE_CPUS=3", "the env line")
}

// STATUS 2026-10-13: hk-int got a 1-line pane: the largest pane is split (not the last), right when wide, else down.
// panes of the same area go to the last one, as before (50×20 and 100×10 are both 1000 cells).
func TestPaneSplitsTheLargestPane(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		panes  [][3]int // w, h and the pane's number: pane w1:p<n>
		target int      // the pane's number split
		dir    string   // the split's direction
	}{
		{"the big one, not the last one: tall → down", [][3]int{{100, 50, 1}, {100, 2, 2}}, 1, "down"},
		{"the big one, not the last one: wide → right", [][3]int{{50, 20, 1}, {150, 20, 2}}, 2, "right"},
		{"equal areas: the last of the tie, not the first", [][3]int{{50, 20, 1}, {100, 10, 2}}, 2, "right"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFx(t)
			x.lane(t, "L-01")
			x.h.Panes = nil
			for _, p := range c.panes {
				x.h.Tab("w1:t1", p[0], p[1], fmt.Sprintf("w1:p%d", p[2]))
			}
			if len(x.h.Panes) != len(c.panes) {
				t.Fatalf("precondition: %d panes, want %d", len(x.h.Panes), len(c.panes))
			}
			a, b := c.panes[0], c.panes[1]
			area := func(p [3]int) int { return p[0] * p[1] }
			if c.target == b[2] && area(b) < area(a) || c.target == a[2] && area(a) <= area(b) {
				t.Fatalf("precondition: pane %d (area %d) and pane %d (area %d) do not make pane %d the split's target",
					a[2], area(a), b[2], area(b), c.target)
			}
			x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1")
			has(t, strings.Join(x.reqs(), "\n"), "direction="+c.dir+
				" env={OBOR_AGENT=,OBOR_LANE=L-01,OBOR_LANE_CPUS=2,OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=worker,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=} "+
				fmt.Sprintf("target_pane_id=w1:p%d", c.target), c.name)
		})
	}
}

// An explicit --tab into a full tab (maxPanesPerTab) opens a new tab of the pane's kind, never a refusal.
func TestPaneFullTabOpensANewTab(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.lane(t, "L-01")
	x.h.Tab("w1:t1", 200, 50, "w1:p2", "w1:p3")
	x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1")
	has(t, strings.Join(x.reqs(), "\n"), "pane.split ", "precondition: 3 of 4 panes is not full")

	x.noAgents()
	x.h.Pane("w1:n1").Label = ""
	if n := len(x.inTab("w1:t1")); n != 4 {
		t.Fatalf("precondition: tab w1:t1 holds %d panes, want 4", n)
	}
	x.reset()
	out := x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1")
	calls := strings.Join(x.reqs(), "\n")
	has(t, out, "tab w1:t1 is full (4 of 4 panes)", "the full tab said")
	hasNot(t, calls, "pane.split", "no split of the full tab")
	has(t, calls, "label=lanes workspace_id=w1", "a new lanes tab in the project's workspace")
	has(t, calls, "agent.start", "the agent started there")
}

// R-28 §2: the new pane is labelled the agent name before the start; a pane labelled with its name at its shell is
// its home: the start goes there, no split, and --pane naming another pane → FAIL; --pane labelled for another agent
// the config names → FAIL before any split or start; a failing rename → FAIL, no start.
// bash setup.test.sh case_pane_label_set_and_refused
func TestPaneLabelSetAndRefused(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles.advisor", "opus"))
	x.lane(t, "L-01")
	out := x.ok(t, "pane", "--start", "L-01", "--pane", "w1:p1")
	has(t, out, "labelled pane w1:p1 pj-l-01", "said")
	if x.h.Pane("w1:p1").Label != "pj-l-01" {
		t.Error("label set in herdr")
	}
	has(t, named(strings.Join(x.reqs(), "\n")), "pane.rename label=pj-l-01 pane_id=w1:p1\nagent.start args=["+laneArgs+" --session-id NEW --name proj pj-l-01] kind=claude name=pj-l-01 pane_id=w1:p1",
		"rename, then the start")

	x.noAgents()
	if out := x.ok(t, "pane", "--start", "L-01", "--pane", "w1:p1"); last(out) != "OK L-01: pj-l-01 in pane w1:p1" {
		t.Errorf("own label on --pane → fine: %q", last(out))
	}

	x.noAgents()
	x.reset()
	x.failing(t, "FAIL pane w1:p1 is already labelled pj-l-01 (obor restart pj-l-01 there)",
		"pane", "--start", "L-01", "--pane", "w1:q1")
	calls := strings.Join(x.reqs(), "\n")
	hasNot(t, calls, "pane.rename", "--pane beside the home → no label")
	hasNot(t, calls, "agent.start", "--pane beside the home → no start")

	x.reset()
	if out := x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1"); last(out) != "OK L-01: pj-l-01 in pane w1:p1" {
		t.Errorf("the home pane: %q", out)
	}
	calls = strings.Join(x.reqs(), "\n")
	hasNot(t, calls, "pane.split", "the home pane → no split")
	has(t, named(calls), "agent.start args=["+laneArgs+" --session-id NEW --name proj pj-l-01] kind=claude name=pj-l-01 pane_id=w1:p1",
		"the home pane → the start there")

	x.noAgents()
	x.h.Pane("w1:p1").Label = ""
	x.h.Pane("w1:q1").Label = "pj-advisor"
	x.reset()
	x.failing(t, "FAIL pane w1:q1 is labelled pj-advisor, not pj-l-01",
		"pane", "--start", "L-01", "--pane", "w1:q1")
	hasNot(t, strings.Join(x.reqs(), "\n"), "agent.start", "foreign label on --pane → no start")

	x.srv.Fail("pane.rename", "pane_not_found", "gone")
	x.reset()
	x.failing(t, "FAIL terminal pane rename w1:p1 pj-l-01 failed", "pane", "--start", "L-01", "--pane", "w1:p1")
	hasNot(t, strings.Join(x.reqs(), "\n"), "agent.start", "rename failed → no start")
}

// A lane pane start while the lane's worker runs in a pane the owner relabelled (the terminal holds its name there) is
// that worker running: OK already running, nothing touched; with --pane naming another pane it is refused with
// Locate's line naming the worker's pane. Another agent in the lane's worktree (serve and the terminal prove the
// worker in no pane) is refused, its pane named.
func TestPaneSkipsALaneWhoseAgentRuns(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.lane(t, "L-01")
	x.noAgents()
	x.h.Agent("w1:x1", "pj-l-01", "idle", x.LaneDir("L-01")).Label = "notes"
	untouched := func(what string) {
		t.Helper()
		calls := strings.Join(x.reqs(), "\n")
		for _, m := range []string{"pane.split", "tab.create", "pane.rename", "pane.send_input", "agent.start"} {
			hasNot(t, calls, m, what+": no "+m)
		}
	}
	x.reset()
	if out := x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1"); last(out) != "OK L-01: pj-l-01 already running" {
		t.Errorf("relabelled worker: last line %q", last(out))
	}
	untouched("relabelled worker")

	x.reset()
	x.failing(t, "FAIL pj-l-01 already runs in pane w1:x1 (proof: name; label notes): obor restart pj-l-01 --pane w1:x1 "+
		"restarts it there, or quit it there first", "pane", "--start", "L-01", "--pane", "w1:p1")
	untouched("--pane elsewhere")

	x.running([2]string{"someone", x.LaneDir("L-01")})
	x.where = serveSaysNone
	x.reset()
	x.failing(t, "FAIL someone still runs in lane L-01 (pane w1:x1): quit the agent in pane w1:x1 first",
		"pane", "--start", "L-01", "--tab", "w1:t1")
	untouched("another agent in the lane")
}

// A failed start reads the pane (only then, the one launch.Start): a trust dialog or a Codex self-update names
// its fix; herdr's agent_not_ready alone says the agent waits; any other failure is herdr's.
// bash setup.test.sh case_pane_trust_dialog_fails_with_hint, case_pane_codex_self_update_fails_with_hint
func TestPaneNotReadyHints(t *testing.T) {
	t.Parallel()
	notReady := herdrtest.Failure{Code: "agent_not_ready", Message: "blocked during startup"}
	exited := herdrtest.Failure{Code: "agent_exited", Message: "the agent exited"}
	for _, c := range []struct {
		screen string
		fail   herdrtest.Failure
		want   string
	}{
		{"> You are in /x\n  Do you trust the contents of this directory?\n  Trust this folder? 1. Yes  2. No\n", notReady,
			"FAIL start failed in w1:n1 (pj-l-01 waits at a 'Trust this folder?' dialog in pane w1:n1: select its trust option " +
				"there (once per repo))"},
		{"Updating Codex via npm install -g @openai/codex\nUpdated to 0.161.0. Restart Codex.\n$ \n", exited,
			"FAIL start failed in w1:n1 (codex updated itself and exited in pane w1:n1: start it again with " +
				"obor restart pj-l-01 --fresh --pane w1:n1)"},
		{"", notReady, "FAIL start failed in w1:n1 (pj-l-01 waits at a startup dialog in pane w1:n1: answer it there)"},
		{"$ \n", exited, "FAIL start failed in w1:n1 (no agent runs there: the pane is at its shell, maybe mid-command: run " +
			"obor restart pj-l-01 --fresh --pane w1:n1 again or start it by hand)"},
	} {
		x := newFx(t)
		x.lane(t, "L-01")
		x.State("L-01", map[string]any{"task": "T-1", "type": "luna"})
		x.screen = c.screen
		x.srv.Fail("agent.start", c.fail.Code, c.fail.Message)
		out := x.failing(t, c.want, "pane", "--start", "L-01", "--tab", "w1:t1")
		has(t, strings.Join(x.reqs(), "\n"), "kind=codex name=pj-l-01 pane_id=w1:n1", "precondition: agent start ran")
		has(t, out, "("+c.fail.Code+")", "herdr's error printed")
	}
	x := newFx(t)
	x.lane(t, "L-01")
	x.State("L-01", map[string]any{"task": "T-1", "type": "luna"})
	x.screen = "Trust this folder?"
	x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t1")
	reqs := strings.Join(x.reqs(), "\n")
	_, afterStart, started := strings.Cut(reqs, "agent.start ")
	if !started {
		t.Fatalf("precondition: the agent start ran: %s", reqs)
	}
	hasNot(t, afterStart, "pane.read", "a start herdr took: no screen read after it")
}

// bash setup.test.sh case_pane_refuses_an_unknown_lane_and_ambiguous_placement
func TestPaneRefusesUnknownLaneAndAmbiguousPlacement(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.failing(t, "FAIL unknown lane L-09 (lanes: 0; obor setup lane L-09 first)", "pane", "L-09", "--tab", "w1:t1")
	x.lane(t, "L-01")
	x.failing(t, "FAIL pass at most one of --tab, --new-tab, --pane", "pane", "--start", "L-01", "--tab", "w1:t1", "--new-tab", "x")
}

// --- role -------------------------------------------------------------------------------------------------------------

// envLines is the text typed at a shell since reset (pane.send_input), one per line.
func (x *fx) envLines() []string {
	var out []string
	for _, r := range x.reqs() {
		if _, text, ok := strings.Cut(r, " text="); ok && strings.HasPrefix(r, "pane.send_input") {
			out = append(out, text)
		}
	}
	return out
}

// A reused pane (--pane) gets the env line a restart types, so a shell that holds the env of the agent that ran there
// before (a stale OBOR_AGENT, OBOR_LANE) starts the new agent with its own: cd, exports and unsets, before the start.
func TestSetupPaneTypesTheEnvAtAReusedPane(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"integrator": "opus"}`))
	x.lane(t, "L-01")
	x.reset()
	x.ok(t, "role", "integrator", "--pane", "w1:p1", "--start")
	lines := x.envLines()
	// the integrator's cwd is its role worktree.
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "cd "+x.LaneDir("integrator")+" && unset OBOR_AGENT OBOR_LANE OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS && export OBOR_ROLE=integrator OBOR_PANE=w1:p1 && echo obor-env-") {
		t.Fatalf("typed %q, want one env line: cd its role worktree, unset every registry var it does not set (a stale OBOR_AGENT, OBOR_LANE, another kind's), export integrator and its pane, then the marks", lines)
	}
	calls := strings.Join(x.reqs(), "\n")
	if strings.Index(calls, "pane.send_input") > strings.Index(calls, "agent.start") || !strings.Contains(calls, "agent.start") {
		t.Errorf("the env line comes before the start:\n%s", calls)
	}

	x.noAgents()
	x.h.Pane("w1:p1").Label = ""
	x.reset()
	x.ok(t, "pane", "--start", "L-01", "--pane", "w1:p1")
	lines = x.envLines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "cd "+x.LaneDir("L-01")+" && unset OBOR_AGENT OBOR_OPENCODE_MODEL OBOR_OPENCODE_RESUME OBOR_PI_RESUME OPENCODE_CONFIG OPENCODE_DISABLE_CLAUDE_CODE_SKILLS && export OBOR_ROLE=worker OBOR_LANE=L-01 OBOR_PANE=w1:p1 OBOR_LANE_CPUS=2 && echo obor-env-") {
		t.Errorf("typed %q, want a lane's env: its worktree, worker, L-01, its pane (no OBOR_AGENT)", lines)
	}

	// a new pane gets its env from herdr at creation (OBOR_PANE empty: its id is herdr's answer), then the env line
	// with its id once its shell is up
	x.noAgents()
	x.h.Pane("w1:p1").Label = ""
	x.reset()
	out := x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t2")
	has(t, strings.Join(x.reqs(), "\n"), "OBOR_PANE=,", "precondition: a new pane, made without a pane id")
	if lines := x.envLines(); len(lines) != 1 || !strings.Contains(lines[0], " OBOR_PANE=w1:n1 ") ||
		!strings.Contains(last(out), "pane w1:n1") {
		t.Errorf("a new pane (%s) got typed %q; want one env line exporting OBOR_PANE=w1:n1", last(out), lines)
	}
}

// setup role --pane types the env line through the same setEnv as restart. A cd that fails echoes the
// line's failure word, not its success word, so the agent is not started with the shell's old cwd and OBOR_* env.
func TestSetupPaneStopsWhenTheEnvLineFailed(t *testing.T) {
	t.Parallel()
	t.Run("cd fails: the failure mark, no start, FAIL", func(t *testing.T) {
		t.Parallel()
		x := newFx(t, testkit.Set("agents.roles", `{"integrator": "opus"}`))
		x.h.Tab("w1:t1", 200, 50, "w1:p3")
		pane := x.h.Pane("w1:p3")
		pane.OnRun = "fail"
		x.failing(t, "FAIL the env line in w1:p3 failed (nothing started; check the pane)", "role", "integrator", "--pane", "w1:p3", "--start")
		lines := x.envLines()
		if len(lines) != 1 {
			t.Fatalf("one env line typed, got %q", lines)
		}
		okWord, badWord := envWords(t, lines[0])
		if strings.Contains(pane.Screen, okWord) || !strings.Contains(pane.Screen, badWord) {
			t.Errorf("the screen shows the failure mark only, want %q:\n%s", badWord, pane.Screen)
		}
		hasNot(t, strings.Join(x.reqs(), "\n"), "agent.start", "no start after a failed env line")
	})
	t.Run("the line runs: the success mark, the agent starts", func(t *testing.T) {
		t.Parallel()
		x := newFx(t, testkit.Set("agents.roles", `{"integrator": "opus"}`))
		x.h.Tab("w1:t1", 200, 50, "w1:p3")
		pane := x.h.Pane("w1:p3")
		if out := x.ok(t, "role", "integrator", "--pane", "w1:p3", "--start"); last(out) != "OK integrator: pj-int in pane w1:p3" {
			t.Errorf("last line %q", last(out))
		}
		lines := x.envLines()
		if len(lines) != 1 {
			t.Fatalf("one env line typed, got %q", lines)
		}
		okWord, badWord := envWords(t, lines[0])
		if !strings.Contains(pane.Screen, okWord) || strings.Contains(pane.Screen, badWord) {
			t.Errorf("the screen shows the success mark only, want %q:\n%s", okWord, pane.Screen)
		}
		has(t, named(strings.Join(x.reqs(), "\n")), "agent.start args=[--permission-mode auto --model opus "+settings+" --session-id NEW --name proj pj-int] kind=claude name=pj-int pane_id=w1:p3",
			"the agent starts after the env line succeeded")
	})
}

// The env-line handshake reads the pane's recent output, not its visible screen (T-970, T-1356): a stale visible
// screen (herdr's after Claude exited) with the mark only in recent output still starts the agent, in a reused pane
// (SetEnv before the start) and in a fresh pane (the start's Env step).
func TestSetupSeesTheEnvLineInRecentOutputWhenTheScreenIsStale(t *testing.T) {
	t.Parallel()
	// markInRecentOnly: the precondition of the stale case, the success mark in pane's recent output only.
	markInRecentOnly := func(t *testing.T, x *fx, pane string) {
		t.Helper()
		lines := x.envLines()
		if len(lines) != 1 {
			t.Fatalf("one env line typed, got %q", lines)
		}
		okWord, _ := envWords(t, lines[0])
		p := x.h.Pane(pane)
		if p == nil || strings.Contains(p.Screen, okWord) || !strings.Contains(p.Later, okWord) {
			t.Fatalf("precondition: the mark %q in pane %s's recent output only, got %+v", okWord, pane, p)
		}
	}
	t.Run("reused pane (SetEnv): sees the mark, starts", func(t *testing.T) {
		t.Parallel()
		x := newFx(t, testkit.Set("agents.roles", `{"integrator": "opus"}`))
		x.h.Tab("w1:t1", 200, 50, "w1:p3")
		x.h.Set("w1:p3", func(p *herdrtest.Pane) { p.Screen, p.Stale = "╭─ Claude Code ─╮\n❯ a half-typed line", true })
		out := x.ok(t, "role", "integrator", "--pane", "w1:p3", "--start")
		markInRecentOnly(t, x, "w1:p3")
		if last(out) != "OK integrator: pj-int in pane w1:p3" {
			t.Errorf("last line %q", last(out))
		}
		has(t, named(strings.Join(x.reqs(), "\n")), "agent.start", "the agent starts")
	})
	t.Run("fresh pane (Start.Env): sees the mark, starts", func(t *testing.T) {
		t.Parallel()
		x := newFx(t)
		x.lane(t, "L-01")
		x.reset()
		// the new pane's visible screen goes stale just before the env line is typed there
		x.srv.Before(func(r herdrtest.Request) {
			var p struct {
				Pane string `json:"pane_id"`
			}
			if r.Method == "pane.send_input" && json.Unmarshal(r.Params, &p) == nil {
				x.h.Set(p.Pane, func(p *herdrtest.Pane) { p.Stale = true })
			}
		})
		out := x.ok(t, "pane", "--start", "L-01", "--tab", "w1:t2")
		has(t, strings.Join(x.reqs(), "\n"), "OBOR_PANE=,", "precondition: a new pane, made without a pane id")
		markInRecentOnly(t, x, "w1:n1")
		has(t, last(out), "pane w1:n1", "the result")
		has(t, named(strings.Join(x.reqs(), "\n")), "agent.start", "the agent starts")
	})
}

// envMarksRE is the env line's two words as typed: its success word, then its failure word.
var envMarksRE = regexp.MustCompile(` && echo obor-env-"([0-9a-z]+)" \|\| echo obor-env-"([0-9a-z]+)"$`)

// envWords is the success and failure words the typed env line echoes, quotes removed.
func envWords(t *testing.T, line string) (ok, bad string) {
	t.Helper()
	m := envMarksRE.FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("the env line has no success and failure marks: %q", line)
	}
	return "obor-env-" + m[1], "obor-env-" + m[2]
}

// bash setup.test.sh case_role_lead_new_tab_gets_role_and_agent_env
func TestRoleLeadNewTabGetsRoleEnv(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"lead": "opus"}`))
	if out := x.ok(t, "role", "lead", "--new-tab", "lead", "--start"); last(out) != "OK lead: pj-lead in pane w1:n1" {
		t.Errorf("last line %q", last(out))
	}
	calls := strings.Join(x.reqs(), "\n")
	has(t, calls, "tab.create cwd="+x.Root+" env={OBOR_AGENT=,OBOR_LANE=,OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=lead,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=} focus=false label=lead", "env")
	has(t, named(calls), "agent.start args=[--permission-mode auto --model opus --session-id NEW --name proj pj-lead /obor:lead] kind=claude name=pj-lead pane_id=w1:n1", "the agent named by its derived name, no Remote Control default (T-280)")
}

// A role start while its agent runs in a pane a person relabelled (a live agent holds its name there) is that agent
// running: OK already running, and no pane is placed or renamed, nothing typed or started; with --pane naming another
// pane it is refused with Locate's line, the same nothing touched.
func TestRoleStartWhenALiveAgentHoldsTheName(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"lead": "opus"}`))
	holder := x.h.Agent("w1:x1", "pj-lead", "idle", x.Root)
	holder.Label = "notes"
	untouched := func(what string) {
		t.Helper()
		calls := strings.Join(x.reqs(), "\n")
		for _, m := range []string{"tab.create", "pane.split", "pane.rename", "agent.rename", "pane.send_input", "agent.start"} {
			hasNot(t, calls, m, what+": no "+m)
		}
		if p := x.h.Pane("w1:x1"); p.Name != "pj-lead" || p.Kind != "claude" || p.Label != "notes" {
			t.Errorf("%s: the holder = %+v, want pj-lead (label notes) still running in w1:x1", what, p)
		}
	}
	if out := x.ok(t, "role", "lead", "--new-tab", "lead", "--start"); last(out) != "OK lead: pj-lead already running" {
		t.Errorf("relabelled pane: %q", out)
	}
	untouched("relabelled pane")
	if x.h.Pane("w1:n1") != nil {
		t.Error("relabelled pane: a new pane was placed")
	}

	x.reset()
	x.failing(t, "FAIL pj-lead already runs in pane w1:x1 (proof: name; label notes): obor restart pj-lead --pane w1:x1 "+
		"restarts it there, or quit it there first", "role", "lead", "--pane", "w1:p1", "--start")
	untouched("--pane elsewhere")
}

// a lead of a type without settings keeps Remote Control; a worker does not. (Setup role lead, the one lead.)
func TestLeadKeepsRemoteControl(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"lead": "opus"}`))
	if out := x.ok(t, "role", "lead", "--new-tab", "lead", "--start"); last(out) != "OK lead: pj-lead in pane w1:n1" {
		t.Fatalf("setup role lead: %q", out)
	}
	calls := strings.Join(x.reqs(), "\n")
	has(t, named(calls), "agent.start args=[--permission-mode auto --model opus --session-id NEW --name proj pj-lead /obor:lead] kind=claude name=pj-lead pane_id=w1:n1", "lead: type args, no --settings")
	hasNot(t, calls, "remoteControlAtStartup", "lead")
}

// OBOR_ROLE=triage,
// so its identity is derived like every other role's.
func TestRoleTriageRunsInTheRootWithItsRoleEnvAndCreatesBugsMd(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.failing(t, `FAIL roles.triage is not set (a model ref, e.g. <model>[:<effort>])`, "role", "triage", "--new-tab", "triage", "--start")
	if x.Exists("docs/BUGS.md") {
		t.Fatal("precondition: no BUGS.md after the FAIL")
	}
	x.Config(testkit.Set("agents.roles", `{"triage": "opus"}`))
	if out := x.ok(t, "role", "triage", "--new-tab", "triage", "--start"); last(out) != "OK triage: pj-triage in pane w1:n1" {
		t.Errorf("last line %q", last(out))
	}
	calls := strings.Join(x.reqs(), "\n")
	has(t, calls, "tab.create cwd="+x.Root+" env={OBOR_AGENT=,OBOR_LANE=,OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=triage,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=} focus=false label=triage", "the triage role env (T-796)")
	has(t, x.Read("docs/BUGS.md"), "Severity", "BUGS.md from the template")
	x.Write("docs/BUGS.md", "mine\n")
	x.noAgents()
	x.h.Pane("w1:n1").Label = ""
	x.ok(t, "role", "triage", "--new-tab", "triage", "--start")
	if x.Read("docs/BUGS.md") != "mine\n" {
		t.Error("BUGS.md not overwritten")
	}
}

// obor setup role places a custom role like any other (its name with - or _), in the main checkout with
// OBOR_ROLE=<name>, its agent <prefix>-<name, _ → ->; it seeds nothing (only a default row with Seeds does); a name with
// no row is the usage line.
func TestRoleCustomPlaced(t *testing.T) {
	t.Parallel()
	x := newFx(t)
	x.failing(t, "FAIL "+Usage(), "role", "ux_buddy", "--new-tab", "ux", "--start")
	x.Write("docs/agents/ux_buddy.md", "# Role: ux_buddy\n")
	x.Config(testkit.Set("agents.roles", `{"ux_buddy": {"model": "opus", "write": ["docs/ux/"]}}`))
	if out := x.ok(t, "role", "ux-buddy", "--new-tab", "ux", "--start"); last(out) != "OK ux_buddy: pj-ux-buddy in pane w1:n1" {
		t.Errorf("last line %q", last(out))
	}
	calls := strings.Join(x.reqs(), "\n")
	has(t, calls, "tab.create cwd="+x.Root+" env={OBOR_AGENT=,OBOR_LANE=,OBOR_OPENCODE_MODEL=,OBOR_OPENCODE_RESUME=,OBOR_PANE=,OBOR_PI_RESUME=,OBOR_ROLE=ux_buddy,OPENCODE_CONFIG=,OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=} focus=false label=ux", "the custom role's env")
	has(t, calls, "name=pj-ux-buddy", "the custom role's agent")
	if x.Exists("docs/BUGS.md") || x.Exists("docs/ux") {
		t.Error("a custom role seeded a file")
	}
	if !strings.Contains(Usage(), "advisor|researcher|triage|<custom role>") {
		t.Errorf("usage names the default rows and custom roles: %s", Usage())
	}
}

// --- githooks ---------------------------------------------------------------------------------------------------------
// githooks_integration_test.go: what setup githooks leaves in git config, and the hooks git runs.

// --- agents -----------------------------------------------------------------------------

// `obor setup mcp` says per kind whether the server is registered, then runs the handshake: all OK, a broken handshake
// a WARN and a FAIL.
func TestSetupMCPDoctor(t *testing.T) {
	x := newFx(t, testkit.Set("agents.roles.reviewer", "luna"))
	x.env = []string{"XDG_CONFIG_HOME=" + filepath.Join(x.Base, "xdg")}
	out := x.ok(t, "mcp")
	has(t, out, "mcp claude: registered", "claude: the kit's plugin.json")
	has(t, out, "mcp codex: registered per start", "codex: launch args")
	has(t, out, "env OBOR_NO_SELF_HOST=1", "codex: the pin")
	if strings.Contains(out, "without the OBOR_NO_SELF_HOST pin") {
		t.Errorf("a pinned claude manifest warns about the pin:\n%s", out)
	}
	has(t, out, `env_vars=["OBOR_ROLE","OBOR_LANE","OBOR_PANE","OBOR_STATE_HOME"]`, "codex: forwarded variables")
	has(t, out, "mcp opencode: registered per start (OPENCODE_CONFIG", "opencode: its generated config (T-809)")
	has(t, out, "MCP OK (", "the handshake line of obor mcp --check")
	has(t, last(out), "OK mcp", "result")

	x.mcpCheck = func(project.Env) (string, error) { return "", errors.New("the server answered nothing") }
	out, rc := x.run(t, "mcp")
	has(t, out, "WARN mcp check: the server answered nothing", "a broken handshake")
	if rc != 1 || last(out) != "FAIL mcp" {
		t.Errorf("broken handshake: exit %d, last %q", rc, last(out))
	}
}

// The plugin manifest's mcpServers: the obor server is `bash ${CLAUDE_PLUGIN_ROOT}/bin/obor mcp`, nothing else.
func TestKitManifestMCPServers(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(kit, ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		McpServers map[string]struct {
			Command string
			Args    []string
			Env     map[string]string
		}
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	h := got.McpServers["obor"]
	if len(got.McpServers) != 1 || h.Command != "bash" || strings.Join(h.Args, " ") != "${CLAUDE_PLUGIN_ROOT}/bin/obor mcp" ||
		len(h.Env) != 1 || h.Env["OBOR_NO_SELF_HOST"] != "1" {
		t.Errorf("plugin.json mcpServers: %s", b)
	}
	// the bridge's entry is the shipped one.
	k, _ := agents.Kinds{}.Lookup("claude")
	m := k.Install(kit, nil).MCP
	if state, path, err := registration(m); state != entryPinned || err != nil || path != filepath.Join(kit, ".claude-plugin", "plugin.json") {
		t.Errorf("registration of the kit's manifest = %d, %s, %v", state, path, err)
	}
	m.Path = filepath.Join(kit, "nope.json")
	if state, _, err := registration(m); state != entryNone || err != nil {
		t.Errorf("registration of a missing manifest = %d, %v", state, err)
	}
}

// obor setup pane and setup role start Codex through launch's one start path, so the rollout
// the fresh start's process holds open (the fake herdr's agent: pid 2) is recorded as the agent's session: serve down
// here, so it is said and nothing is recorded (no .sid file).
func TestCodexSetupStartRecordsItsSession(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, agent, wt string
		args            []string
		edit            func(map[string]any)
	}{
		{"setup pane", "pj-l-01", "L-01", []string{"pane", "--start", "L-01", "--tab", "w1:t1"}, func(map[string]any) {}},
		{"setup role", "pj-rev", "review", []string{"role", "reviewer", "--tab", "w1:t1", "--start"},
			testkit.Set("agents.roles", `{"reviewer": "luna"}`)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFx(t, c.edit)
			x.rollout = 10 * time.Second
			if c.args[0] == "pane" {
				x.lane(t, c.wt)
				x.State(c.wt, map[string]any{"task": "T-1", "type": "luna"})
			}
			cwd := x.LaneDir(c.wt)
			rollout := filepath.Join(x.Base, "home", ".codex", "sessions", "2026", "10", "30", "rollout-cx-new.jsonl")
			x.open = func(pids []int) []string {
				if slices.Contains(pids, 2) {
					return []string{rollout}
				}
				return nil
			}
			x.srv.Before(func(r herdrtest.Request) {
				if r.Method != "agent.start" {
					return
				}
				at := time.Now().UTC()
				x.Write(rollout,
					`{"timestamp":"`+at.Format(time.RFC3339Nano)+`","type":"session_meta","payload":{"id":"cx-new","source":"cli","timestamp":"`+
						at.Format(time.RFC3339Nano)+`","cwd":"`+cwd+`"}}`+"\n")
			})
			out := x.ok(t, c.args...)
			has(t, strings.Join(x.reqs(), "\n"), "kind=codex name="+c.agent, "precondition: a codex start")
			has(t, out, "session cx-new (", "the new session found")
			has(t, out, "session cx-new of "+c.agent+" not recorded", "serve down: said, nothing recorded")
			if _, err := os.Stat(filepath.Join(x.Env().Get("OBOR_STATE_HOME"), "agents", c.agent+".sid")); err == nil {
				t.Errorf("a .sid file written\n%s", out)
			}
		})
	}
}

// setup's direct starter goes through the one start: herdr accepts it at once with launch_pending
// and lists the start's kind with a stale idle, still pending, for three reads: OK only once the new agent is up
// (interactive_ready); a replacement never up is a FAIL, not OK.
func TestSetupStartWaitsForTheLaunch(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		reads int
		ok    bool
	}{
		{"up after three pending reads: OK", 3, true},
		{"pending past the bound: FAIL", 1 << 30, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFx(t)
			x.poll, x.up = time.Millisecond, 100*time.Millisecond
			x.lane(t, "L-01")
			x.h.Set("w1:p1", func(p *herdrtest.Pane) { p.StartPending = c.reads })
			x.reset()
			out, rc := x.run(t, "pane", "--start", "L-01", "--pane", "w1:p1")
			reqs := named(strings.Join(x.reqs(), "\n"))
			has(t, reqs, "agent.start ", "precondition: the start was sent")
			reads := strings.Count(reqs[strings.LastIndex(reqs, "agent.start "):], "agent.get target=w1:p1")
			if !c.ok {
				if rc == 0 || strings.HasPrefix(last(out), "OK ") {
					t.Fatalf("a start whose agent never came up said OK (exit %d):\n%s", rc, out)
				}
				has(t, out, "no claude agent came up in w1:p1 within 100ms", "why")
				return
			}
			if rc != 0 || last(out) != "OK L-01: pj-l-01 in pane w1:p1" {
				t.Fatalf("exit %d:\n%s", rc, out)
			}
			p := x.h.Pane("w1:p1")
			x.h.Locked(func() {
				if p.StartPending != 0 || !p.InteractiveReady {
					t.Errorf("pending reads left %d, interactive_ready %t: want the launch read until up", p.StartPending, p.InteractiveReady)
				}
			})
			if reads < 4 {
				t.Errorf("%d reads of w1:p1 after the start: want the 3 pending ones and the one up", reads)
			}
		})
	}
}

// --- a config.json that fails to load -----------------------------------------------------------

// unloadableConfig is a config.json this binary cannot load: valid JSON, a key of a type the config does not take.
const unloadableConfig = `{"version":2,"project":{"agent_prefix":"pj"},"lanes":1}` + "\n"

// loadFail is what the load's own error names: the file and its key, where the generic text names no file.
const loadFail = ".obor/config.json: "

// noUsable is setup's today text for a project with no config.json.
const noUsable = "FAIL no usable .obor/config.json (obor init, then obor config validate)"

// entry is one setup entry point: what it is called and how the test runs it (output and exit code, Run's FAIL line
// included).
type entry struct {
	name string
	run  func(t *testing.T, x *fx) (string, int)
}

// loadEntries are the commands that load the config through s.load, and the drive start (obor drive, StartDrive).
func loadEntries() []entry {
	cmd := func(args ...string) func(*testing.T, *fx) (string, int) {
		return func(t *testing.T, x *fx) (string, int) { return x.run(t, args...) }
	}
	return []entry{
		{"show", cmd("show")},
		{"lane", cmd("lane", "L-01")},
		{"pane", cmd("pane", "L-01")},
		{"role", cmd("role", "reviewer")},
		{"rename", cmd("rename", "--name", "renamed", "--prefix", "rn")},
		{"mcp --model", cmd("mcp", "--model", "opus")},
		{"StartDrive", func(t *testing.T, x *fx) (string, int) {
			s, out := x.newSetup(t)
			s.Dir = x.Root
			if err := s.StartDrive(context.Background(), Drive{Agent: "pj-l-01-drive", Lane: "L-01", Cwd: x.Root}); err != nil {
				fmt.Fprintf(out, "FAIL %s\n", err)
				return out.String(), 1
			}
			return out.String(), 0
		}},
	}
}

// TestSetupRefusesAnUnloadableConfig: an existing config.json that fails to load fails every s.load entry point with
// the load's own error, not the generic "no usable" text; with no config.json at all that text stays.
func TestSetupRefusesAnUnloadableConfig(t *testing.T) {
	t.Parallel()
	for _, c := range loadEntries() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := bare(t)
			x.Write(".obor/config.json", unloadableConfig)
			out, rc := c.run(t, x)
			if rc != 1 || !strings.Contains(last(out), loadFail) {
				t.Errorf("an unloadable config: exit %d, last line %q, want the load's own FAIL\n%s", rc, last(out), out)
			}
			if strings.Contains(out, "no usable .obor/config.json") {
				t.Errorf("the generic no-usable text for an existing config:\n%s", out)
			}

			y := bare(t)
			if out, rc := c.run(t, y); rc != 1 || last(out) != noUsable {
				t.Errorf("no config.json: exit %d, last line %q, want %q\n%s", rc, last(out), noUsable, out)
			}
		})
	}
}

// TestSetupAgentsAndMCPRefuseAnUnloadableConfig: setup agents (cachePlugins) and setup mcp (usedKinds) load the config
// without s.load: an existing config that fails to load fails them too, instead of reporting success; with no
// config.json at all today's behaviour stays.
func TestSetupAgentsAndMCPRefuseAnUnloadableConfig(t *testing.T) {
	x := bare(t)
	x.Write(".obor/config.json", unloadableConfig)
	for _, args := range [][]string{{"agents"}, {"mcp"}} {
		out, rc := x.run(t, args...)
		if rc != 1 || !strings.Contains(last(out), loadFail) {
			t.Errorf("setup %v with an unloadable config: exit %d, last line %q, want the load's own FAIL\n%s",
				args, rc, last(out), out)
		}
	}

	y := bare(t)
	if out, rc := y.run(t, "agents"); rc != 0 {
		t.Errorf("setup agents with no config.json: exit %d, want today's success\n%s", rc, out)
	}
	if out, rc := y.run(t, "mcp"); rc != 0 || last(out) != "OK mcp" {
		t.Errorf("setup mcp with no config.json: exit %d, last line %q, want today's OK mcp\n%s", rc, last(out), out)
	}
}
