package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/hc"
	"obor/internal/project"
	"obor/internal/testkit"
)

// initFx is a bare project (no config) for obor init: a fake `claude` (and, with codex, a fake `codex`) first on the
// runs' PATH, a herdr with no pane, and a Serve that counts its calls. The fake claude logs its argv to claude.log; `plugin install <p>`
// enables <p> in the project's .claude/settings.json unless <bin>/fail exists (exit 7).
type initFx struct {
	*fx
	bin, log string
	serves   int
}

func newInitFx(t *testing.T, codex bool) *initFx {
	t.Helper()
	return initFxOn(t, bare(t), codex)
}

// newGitInitFx is newInitFx in a git repository (bareGit): for the integration tests of what obor init leaves in git.
func newGitInitFx(t *testing.T, codex bool) *initFx {
	t.Helper()
	return initFxOn(t, bareGit(t), codex)
}

// newFakeGitInitFx is newGitInitFx with no git process: bareFakeGit, for the tests of what init decides (the steps, the
// lanes it adds, the panes it places). A test of git's own result keeps newGitInitFx.
func newFakeGitInitFx(t *testing.T, codex bool) *initFx {
	t.Helper()
	return initFxOn(t, bareFakeGit(t), codex)
}

// initFxOn is newInitFx on the project of f.
func initFxOn(t *testing.T, f *fx, codex bool) *initFx {
	t.Helper()
	x := &initFx{fx: f}
	x.h.Panes = nil // no tab of its own: the fake numbers new tabs t1, t2 … (the caller's tab is none)
	x.bin = filepath.Join(x.Base, "fakebin")
	x.log = filepath.Join(x.bin, "claude.log")
	script := `#!/bin/sh
d=${0%/*}
echo "$*" >> "$d/claude.log"
case "$*" in
"plugin install "*)
	[ -e "$d/fail" ] && exit 7
	mkdir -p .claude
	printf '{"enabledPlugins":{"%s":true}}' "$3" > .claude/settings.json ;;
"plugin uninstall "*)
	printf '{"enabledPlugins":{"%s":false}}' "$3" > .claude/settings.json ;;
esac
`
	if err := os.MkdirAll(x.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	testkit.Script(t, x.bin, "claude", script) // one cached copy (no exec scan per test): its paths come from $0
	if codex {
		testkit.Script(t, x.bin, "codex", "#!/bin/sh\nexit 0\n")
	}
	x.env = append(x.env, "PATH="+x.bin+":/usr/bin:/bin")
	x.serve = func(context.Context, *config.Config) (string, string, error) {
		x.serves++
		if x.serves > 1 {
			return "already", "obor.serve.proj installed and loaded", nil
		}
		return "done", "INSTALLED obor.serve.proj", nil
	}
	return x
}

func (x *initFx) init(t *testing.T, args ...string) string {
	t.Helper()
	return x.ok(t, append([]string{"obor-init"}, args...)...)
}

func (x *initFx) claudeCalls() string { b, _ := os.ReadFile(x.log); return string(b) }

// summary is the step line of name in out ("" when none): "  name  state  what".
func summary(out, name string) string {
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 1 && strings.HasPrefix(l, "  ") && f[0] == name {
			return strings.Join(f[1:], " ")
		}
	}
	return ""
}

func stateOf(out, name string) string {
	f := strings.Fields(summary(out, name))
	return append(f, "")[0]
}

func (x *initFx) agents(t *testing.T) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, p := range x.h.Panes {
		if p.Name != "" {
			got[p.Name] = p.Tab
		}
	}
	return got
}

// no claude on PATH: FAIL (the lead needs it), nothing written.
func TestOborInitFailsWithoutClaude(t *testing.T) {
	t.Parallel()
	x := newInitFx(t, true)
	os.Remove(filepath.Join(x.bin, "claude"))
	x.failing(t, "FAIL claude is not on PATH (the lead runs it): install it, then obor init again", "obor-init")
	if x.Exists(".obor/config.json") || x.Exists("BACKLOG.md") {
		t.Errorf("wrote before the FAIL")
	}
}

// One row per detection: a Makefile check: target, go.mod, package.json with each lockfile and script, nothing. A
// package.json never picks merge.compile: a script name is no proof a moved gate's command is enough, so a moved
// candidate re-runs check; a typecheck script is suggested instead, with the lockfile's manager.
func TestDetectCommands(t *testing.T) {
	t.Parallel()
	nowrite := `package.json script %q writes files (--write): run it without it, %q`
	notest := `no test step: add a "test" script to package.json: merge.check runs no tests`
	for _, c := range []struct {
		name                      string
		files                     map[string]string
		check, laneSetup, suggest string
		warn                      []string
	}{
		{"makefile check", map[string]string{"Makefile": "build:\n\tgo build\ncheck: build\n\tgo test\n", "go.mod": "module x\n"}, "make check", "", "", nil},
		{"makefile without check", map[string]string{"Makefile": "build:\n\tgo build\nprecheck:\n"}, "", "", "", nil},
		{"go.mod", map[string]string{"go.mod": "module x\n"}, "go test ./...", "", "", nil},
		{"bun.lockb", map[string]string{"package.json": `{"scripts":{"check":"tsc","test":"x"}}`, "bun.lockb": ""}, "bun run check && bun run test", "bun install --frozen-lockfile", "", nil},
		{"bun.lock", map[string]string{"package.json": `{"scripts":{"test":"x"}}`, "bun.lock": ""}, "bun run test", "bun install --frozen-lockfile", "", nil},
		{"pnpm", map[string]string{"package.json": `{"scripts":{"test":"x"}}`, "pnpm-lock.yaml": ""}, "pnpm run test", "pnpm install --frozen-lockfile", "", nil},
		{"npm lock", map[string]string{"package.json": `{"scripts":{"check":"x"}}`, "package-lock.json": "{}"}, "npm run check", "npm ci", "",
			[]string{notest}},
		{"check that writes", map[string]string{"package.json": `{"scripts":{"check":"biome check --write src/"}}`}, "npm run check", "npm install", "",
			[]string{
				`package.json script "check" writes files (--write): run it without it, "biome check src/"`,
				notest,
			}},
		{"lint, typecheck and test", map[string]string{"package.json": `{"scripts":{"lint":"biome check src/","typecheck":"tsc --noEmit","test":"vitest run"}}`},
			"npm run lint && npm run typecheck && npm run test", "npm install", "npm run typecheck", nil},
		{"a lint that writes", map[string]string{"package.json": `{"scripts":{"lint":"biome check --write src/","test":"vitest run"}}`},
			"npm run lint && npm run test", "npm install", "",
			[]string{fmt.Sprintf(nowrite, "lint", "biome check src/")}},
		{"test only", map[string]string{"package.json": `{"scripts":{"test":"vitest run"}}`}, "npm run test", "npm install", "", nil},
		{"check beside the tests", map[string]string{"package.json": `{"scripts":{"check":"svelte-check --tsconfig ./tsconfig.json","test":"vitest run"}}`},
			"npm run check && npm run test", "npm install", "", nil},
		{"check that runs test", map[string]string{"package.json": `{"scripts":{"check":"biome check src/ && npm run test"}}`}, "npm run check", "npm install", "", nil},
		{"check that runs test, test script too", map[string]string{"package.json": `{"scripts":{"check":"tsc && npm run test","test":"vitest run"}}`},
			"npm run check", "npm install", "", nil},
		{"check that runs lint", map[string]string{"package.json": `{"scripts":{"lint":"biome check src/","check":"npm run lint && tsc","test":"vitest run"}}`},
			"npm run check && npm run test", "npm install", "", nil},
		{"check that runs typecheck", map[string]string{"package.json": `{"scripts":{"typecheck":"tsc --noEmit","check":"npm run typecheck && svelte-check","test":"vitest run"}}`},
			"npm run check && npm run test", "npm install", "npm run typecheck", nil},
		{"no lockfile, no script", map[string]string{"package.json": `{}`}, "", "npm install", "", nil},
		{"makefile and package.json", map[string]string{"Makefile": "check:\n", "package.json": `{"scripts":{"test":"x"}}`, "pnpm-lock.yaml": ""}, "make check", "pnpm install --frozen-lockfile", "", nil},
		{"typecheck and test", map[string]string{"package.json": `{"scripts":{"typecheck":"tsc --noEmit","build":"vite build","test":"vitest run"}}`, "pnpm-lock.yaml": ""},
			"pnpm run typecheck && pnpm run test", "pnpm install --frozen-lockfile", "pnpm run typecheck", nil},
		{"build and test", map[string]string{"package.json": `{"scripts":{"build":"vite build","test":"vitest run"}}`, "bun.lock": ""},
			"bun run test", "bun install --frozen-lockfile", "", nil},
		{"vite build beside svelte-check and test", map[string]string{"package.json": `{"scripts":{"build":"vite build","check":"svelte-check","test":"vitest run"}}`},
			"npm run check && npm run test", "npm install", "", nil},
		{"nothing", map[string]string{"README.md": "hi"}, "", "", "", nil},
	} {
		dir := t.TempDir()
		for f, body := range c.files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		d := detectCommands(dir)
		ready := ""
		if c.laneSetup != "" {
			ready = "test -d node_modules"
		}
		if d.check != c.check || d.laneSetup != c.laneSetup || d.laneReady != ready || d.suggest != c.suggest {
			t.Errorf("%s: check %q lane_setup %q lane_ready %q suggest %q, want %q %q %q %q", c.name, d.check,
				d.laneSetup, d.laneReady, d.suggest, c.check, c.laneSetup, ready, c.suggest)
		}
		if !slices.Equal(d.warn, c.warn) {
			t.Errorf("%s: warnings %q, want %q", c.name, d.warn, c.warn)
		}
		if (len(d.from) == 0) != (c.name == "nothing" || c.name == "makefile without check") {
			t.Errorf("%s: from %v", c.name, d.from)
		}
	}
}

// obor init's lanes: at least two (a fresh config counts none), every lane a config counts.
func TestInitLaneNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		doc  string
		want []string
	}{
		{"a fresh config: two", `{"version":2,"project":{"agent_prefix":"pj"}}`, []string{"L-01", "L-02"}},
		{"a count of four: all four", `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":4}}`,
			[]string{"L-01", "L-02", "L-03", "L-04"}},
		{"a count of one: still two", `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":1}}`,
			[]string{"L-01", "L-02"}},
	} {
		cfg, err := config.LoadWith(t.TempDir(), []byte(c.doc))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := initLaneNames(cfg); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// obor init on an existing config.json this obor cannot load (a key of a type the config does not take) is refused
// with the load's own error before it writes anything (it would edit the config in place): the file as it was, no init
// file, claude not called.
func TestOborInitRefusesAnUnloadableConfig(t *testing.T) {
	t.Parallel()
	x := newInitFx(t, true)
	unloadable := `{"version":2,"project":{"agent_prefix":"pj"},"lanes":1}` + "\n"
	x.Write(".obor/config.json", unloadable)
	out, rc := x.run(t, "obor-init")
	want := ".obor/config.json: "
	if rc != 1 || !strings.HasPrefix(last(out), "FAIL ") || !strings.Contains(last(out), want) {
		t.Fatalf("exit %d, last line %q, want the load's own FAIL\n%s", rc, last(out), out)
	}
	if x.Read(".obor/config.json") != unloadable || x.Exists("BACKLOG.md") || x.claudeCalls() != "" {
		t.Errorf("wrote or called claude before the FAIL:\n%s", out)
	}
}

// A serve socket path over the unix limit is refused before any write, naming its length and the limit: a serve
// installed there would fail every start.
func TestOborInitRefusesATooLongSocketPath(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, false)
	// A directory outside the fixture's repository: init would make this one a repository. Its name is sized so
	// the serve socket path is one byte over the platform's limit on any host: TMPDIR's length is the host's
	// (/tmp is short, this Mac's is long), and the limit itself differs (103 on macOS, 107 on Linux).
	atLimit := filepath.Join(x.Base, ".obor", "state", "serve.sock")
	pad := project.MaxSocketPath - len(atLimit)
	if pad < 1 {
		t.Fatalf("precondition: %s leaves no room for a name under the %d-byte socket limit", x.Base, project.MaxSocketPath)
	}
	dir := filepath.Join(x.Base, strings.Repeat("d", pad))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, ".obor", "state", "serve.sock")
	if len(sock) <= project.MaxSocketPath {
		t.Fatalf("precondition: %s is %d bytes, not over %d", sock, len(sock), project.MaxSocketPath)
	}
	out, rc := x.runIn(t, dir, "obor-init")
	want := fmt.Sprintf("socket path is %d bytes, longer than the %d", len(sock), project.MaxSocketPath)
	if rc != 1 || !strings.HasPrefix(last(out), "FAIL ") || !strings.Contains(last(out), want) ||
		!strings.Contains(last(out), sock) {
		t.Fatalf("exit %d, last line %q; want FAIL naming %s and %d\n%s", rc, last(out), sock, project.MaxSocketPath, out)
	}
	for _, f := range []string{".git", ".obor", "BACKLOG.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("init wrote %s before the FAIL", f)
		}
	}
	if calls := x.claudeCalls(); calls != "" {
		t.Errorf("init called claude before the FAIL: %s", calls)
	}
}

// A pi on PATH gets one line naming the agents.models entry to add (init writes no pi model); without pi the line is
// absent. The pi CLI is a stub: no test runs the real one.
func TestOborInitNamesThePiModelToAdd(t *testing.T) {
	t.Parallel()
	entry := `"pi-sonnet": {"kind": "pi", "id": "<provider>/<model>"}`
	x := newFakeGitInitFx(t, false)
	if out := x.init(t); strings.Contains(out, entry) {
		t.Errorf("pi is not on PATH, yet the pi model hint:\n%s", out)
	}
	x = newFakeGitInitFx(t, false)
	testkit.Script(t, x.bin, "pi", "#!/bin/sh\nexit 0\n")
	out := x.init(t)
	if !strings.Contains(out, "detected: claude, pi on PATH;") {
		t.Fatalf("precondition: the pi stub is not detected:\n%s", out)
	}
	if !strings.Contains(out, "hint: pi is on PATH: add "+entry+" to agents.models") {
		t.Errorf("pi on PATH: no line naming the agents.models entry to add:\n%s", out)
	}
}

// The terminal init was told (--terminal: the caller's, obor init decides it) is state, never config: a new config
// leaves the terminal out, and .obor/state/terminal-kind names the kind (herdr's written out when
// init says nothing); one that is not a terminal obor knows is the usage line, nothing written.
func TestOborInitRecordsTheTerminalKindNotInTheConfig(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--terminal", "hc"}, "hc"},
		{[]string{"--terminal", "rex"}, "rex"},
		{[]string{"--terminal", "herdr"}, "herdr"},
		{nil, "herdr"},
	} {
		x := newFakeGitInitFx(t, true)
		if x.Exists(".obor/config.json") {
			t.Fatalf("%v: a config before init", c.args)
		}
		x.init(t, c.args...)
		cfg, err := config.Load(x.Root)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if strings.Contains(x.Read(".obor/config.json"), `"terminal"`) {
			t.Errorf("init %v: config.json holds a terminal key, want none", c.args)
		}
		if got := x.Read(".obor/state/terminal-kind"); got != c.want+"\n" || cfg.TerminalKind() != c.want {
			t.Errorf("init %v: terminal-kind %q (kind %s), want %s", c.args, got, cfg.TerminalKind(), c.want)
		}
	}
	x := newFakeGitInitFx(t, true)
	x.failing(t, "FAIL "+InitUsage, "obor-init", "--terminal", "zellij")
	x.failing(t, "FAIL "+InitUsage, "obor-init", "--terminal")
	if x.Exists(".obor/config.json") {
		t.Error("a bad --terminal wrote a config")
	}
}

// On a terminal with a check of its own (hc) it is init's first step: a leaked core is a FAIL with its line before
// any file is written or claude is called; a clean one is a step of the summary. A terminal that is down is a FAIL
// naming it, first too.
func TestOborInitChecksTheTerminalFirstAndNamesItWhenUnreachable(t *testing.T) {
	t.Parallel()
	leak := "hc core env: " + hc.LeakLine + " (its environment holds OBOR_ROLE)"
	x := newFakeGitInitFx(t, true)
	s, out := x.newSetup(t)
	s.Dir = x.Root
	s.Check = func(context.Context) (string, error) { return "", errors.New(leak) }
	if rc := s.Run(context.Background(), []string{"obor-init", "--terminal", "hc"}); rc != 1 || last(out.String()) != "FAIL terminal hc: "+leak {
		t.Fatalf("a leaked core: exit %d, last line %q", rc, last(out.String()))
	}
	if x.Exists(".obor/config.json") || x.Exists("BACKLOG.md") || x.claudeCalls() != "" {
		t.Errorf("wrote or called claude after a leaked core:\n%s", out)
	}

	s, out = x.newSetup(t)
	s.Dir = x.Root
	s.Check = func(context.Context) (string, error) {
		return "hc's core environment holds no other terminal's or agent's identity", nil
	}
	if rc := s.Run(context.Background(), []string{"obor-init", "--terminal", "hc"}); rc != 0 {
		t.Fatalf("a clean core: exit %d\n%s", rc, out)
	}
	if got := summary(out.String(), "terminal"); got != "done hc: hc's core environment holds no other terminal's or agent's identity" {
		t.Errorf("the terminal step %q", got)
	}

	y := newInitFx(t, true)
	y.srv.Die()
	out2, rc := y.run(t, "obor-init", "--terminal", "hc")
	if rc != 1 || !strings.HasPrefix(last(out2), "FAIL the terminal (hc) is not reachable (") ||
		!strings.HasSuffix(last(out2), "): start it, then obor init again") {
		t.Errorf("hc down: exit %d, last line %q", rc, last(out2))
	}
	if y.Exists(".obor/config.json") || y.Exists("BACKLOG.md") || y.claudeCalls() != "" {
		t.Errorf("wrote or called claude before the terminal's FAIL:\n%s", out2)
	}
}

// noResume is a terminal setup without ResumeHint: the optional capability, hidden.
type noResume struct{ port.TerminalSetup }

// A terminal whose setup has no ResumeHint resumes no agent obor would restart: init's summary carries no restart hint.
func TestOborInitNoRestartHintWithoutResumeHinter(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, true)
	s, out := x.newSetup(t)
	if _, ok := s.T.(port.ResumeHinter); !ok {
		t.Fatal("precondition: the fixture's herdr setup has a restart hint to hide")
	}
	s.Dir, s.T = x.Root, noResume{s.T}
	if rc := s.Run(context.Background(), []string{"obor-init", "--terminal", "herdr"}); rc != 0 {
		t.Fatalf("obor init: exit %d\n%s", rc, out)
	}
	if strings.Contains(out.String(), "resume_agents_on_restore") {
		t.Errorf("a restart hint on a setup with no ResumeHint:\n%s", out)
	}
}

// obor init's summary prints the terminal's note on an API version obor does not know after its check line.
func TestOborInitPrintsTheTerminalNote(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, true)
	s, out := x.newSetup(t)
	s.Dir = x.Root
	const note = "the terminal speaks a version obor knows less than"
	s.Check = func(context.Context) (string, error) { return "rex CLI /opt/rex/rex", nil }
	s.Note = func(context.Context) (string, error) { return note, nil }
	if rc := s.Run(context.Background(), []string{"obor-init", "--terminal", "rex"}); rc != 0 {
		t.Fatalf("obor init: exit %d\n%s", rc, out)
	}
	if got, want := summary(out.String(), "terminal"), "done rex: rex CLI /opt/rex/rex; "+note; got != want {
		t.Errorf("the terminal step %q, want %q", got, want)
	}
}
