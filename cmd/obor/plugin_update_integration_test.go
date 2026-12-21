//go:build integration

package main

import (
	"bytes"
	"context"
	stdiio "io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"obor/internal/osnotify"
	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/testkit"
)

// updateRig is a git plugin's repository and a machine whose supervisor runs what the list names, with real git and
// real processes.
type updateRig struct {
	t      *testing.T
	repo   string
	home   string
	env    project.Env // the plugin command's (the terminal)
	webEnv project.Env // the supervisor's; nil: env

	mu    sync.Mutex
	notes []string
}

func newUpdateRig(t *testing.T) *updateRig {
	t.Helper()
	home, _ := pluginStateHome(t)
	g := &updateRig{t: t, repo: filepath.Join(testkit.Dir(t), "repo"), home: home,
		env: pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+os.Getenv("PATH"))}
	pluginInitRepo(t, g.repo)
	return g
}

// dirRig is a plugin machine with no git repository: tests construct checkouts directly under the state home.
func dirRig(t *testing.T) *updateRig {
	t.Helper()
	home, _ := pluginStateHome(t)
	return &updateRig{t: t, home: home,
		env: pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+os.Getenv("PATH"))}
}

// commit commits version to the repository: its script logs "runs <version>" and stays. extra is more manifest keys.
func (g *updateRig) commit(version, extra string) string {
	g.t.Helper()
	pluginWrite(g.t, filepath.Join(g.repo, plugins.ManifestFile), `{"api":1,"name":"demo","version":"`+version+
		`","description":"A test plugin","run":{"command":["sh","run.sh"]}`+extra+"}\n", 0o644)
	pluginWrite(g.t, filepath.Join(g.repo, "run.sh"), "echo runs "+version+"\nexec sleep 300\n", 0o644)
	return pluginGitCommit(g.t, g.repo, "version "+version)
}

// plugin is one plugin command; answer is what is typed at a terminal, "" for no terminal.
func (g *updateRig) plugin(answer string, args ...string) (int, string) {
	var out bytes.Buffer
	rc := pluginRun(args, &pluginIO{env: g.env, in: strings.NewReader(answer), out: &out, err: &out, tty: answer != ""})
	return rc, out.String()
}

// want runs one plugin command and checks its exit code and what it says.
func (g *updateRig) want(rc int, says []string, answer string, args ...string) string {
	g.t.Helper()
	got, out := g.plugin(answer, args...)
	if got != rc {
		g.t.Fatalf("%v: exit %d, want %d:\n%s", args, got, rc, out)
	}
	for _, s := range says {
		if !strings.Contains(out, s) {
			g.t.Errorf("%v does not say %q:\n%s", args, s, out)
		}
	}
	return out
}

// supervise runs the machine's plugins until the test ends.
func (g *updateRig) supervise() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	say := func(line string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.notes = append(g.notes, line)
	}
	env := g.webEnv
	if env == nil {
		env = g.env
	}
	s := &plugins.Supervisor{Env: env, Shim: "/kit/bin/obor", Out: stdiio.Discard, Checkout: checkoutChanges,
		Notify:   func(_ context.Context, n osnotify.Note) error { say("note " + n.Key); return nil },
		Withdraw: func(_ context.Context, key string) error { say("withdraw " + key); return nil }}
	go func() { defer close(done); s.Run(ctx) }()
	g.t.Cleanup(func() { cancel(); <-done })
}

func (g *updateRig) noted() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.notes, ", ")
}

var runsRe = regexp.MustCompile(`(?m)^runs (.*)$`)

// runs is the version of the plugin's last run, and how many runs there were.
func (g *updateRig) runs() (version string, n int) {
	path, _ := plugins.LogPath(g.env, "demo")
	b, _ := os.ReadFile(path)
	all := runsRe.FindAllStringSubmatch(string(b), -1)
	if len(all) == 0 {
		return "", 0
	}
	return all[len(all)-1][1], len(all)
}

func (g *updateRig) state() plugins.PluginState {
	st, err := plugins.LoadState(g.env)
	if err != nil {
		g.t.Fatal(err)
	}
	return st.Plugins["demo"]
}

func (g *updateRig) entry() plugins.Entry {
	g.t.Helper()
	l, err := plugins.LoadList(g.env)
	if err != nil || len(l.Plugins) != 1 {
		g.t.Fatalf("the list: %+v, %v; want one plugin", l, err)
	}
	return l.Plugins[0]
}

// is checks that the list names commit and waits until version's nth run is the one that runs.
func (g *updateRig) is(when, commit, version string, n int) {
	g.t.Helper()
	if e := g.entry(); e.Commit != commit || e.Ref != "main" || !e.Enabled {
		g.t.Fatalf("%s: the list has %+v, want %s", when, e, commit)
	}
	waitUntil(g.t, when+": a run of "+version, func() bool {
		v, got := g.runs()
		return v == version && got == n && g.state().State == plugins.StateRunning
	})
}

func (g *updateRig) codeDir(commit string) string {
	g.t.Helper()
	dir, err := plugins.CodeDir(g.env, "demo", commit)
	if err != nil {
		g.t.Fatal(err)
	}
	return dir
}

// TestPluginUpdate is the one end-to-end real git update: it follows the recorded ref, shows what the new version
// asks for before the prompt (which --yes does not skip), switches the pin and the code the supervisor runs, and
// removes a setting the new version does not take.
func TestPluginUpdate(t *testing.T) {
	t.Parallel()
	g := newUpdateRig(t)
	asked := `,"settings":[{"key":"gone","title":"Gone","type":"string"}]`
	c1 := g.commit("v1", asked)
	g.want(0, nil, "", "add", pluginFileURL(g.repo), "--ref", "main", "--yes")
	g.want(0, nil, "", "set", "demo", "gone", "a value")
	g.supervise()
	g.is("added", c1, "v1", 1)
	more := `,"needs":{"network":["example.org"]},"settings":[{"key":"extra","title":"Extra","type":"string"}]`
	c2 := g.commit("v2", more)
	g.want(0, []string{"demo v1 → v2 — A test plugin\n  asks for more:\n            network   + example.org\n" +
		"            setting   + extra (string) \"Extra\"\n            setting   - gone\n  source ",
		c1[:8] + " → " + c2[:8], "commits   1 new\n", "files     2 changed", "M run.sh",
		"Update it? [y/N]", "OK plugin demo updated", "were removed: gone"}, "y\n", "update", "demo", "--yes")
	g.is("updated", c2, "v2", 2)
	waitUntil(t, "the old code's end", func() bool {
		src, err := os.ReadDir(filepath.Dir(g.codeDir(c2)))
		return err == nil && len(src) == 1 && src[0].Name() == c2
	})
	if left, _ := filepath.Glob(filepath.Join(g.home, ".plugin-*")); len(left) != 0 {
		t.Errorf("staging directories left: %v", left)
	}
	if got := g.noted(); got != "" {
		t.Errorf("the update sent %s", got)
	}
}

// TestPluginUpdatePutsFilesBack checks an update whose fetched commit is the installed one puts back files that
// differ from the commit, from the fetched checkout.
func TestPluginUpdatePutsFilesBack(t *testing.T) {
	t.Parallel()
	g := newUpdateRig(t)
	c1 := g.commit("v1", "")
	g.want(0, nil, "", "add", pluginFileURL(g.repo), "--yes")
	dir := g.codeDir(c1)
	pluginWrite(t, filepath.Join(dir, "run.sh"), "echo tampered\n", 0o644)
	g.want(0, []string{"the files of " + c1[:8] + " are back"}, "", "update", "demo")
	if b, err := os.ReadFile(filepath.Join(dir, "run.sh")); err != nil || !strings.Contains(string(b), "echo runs v1") {
		t.Errorf("run.sh after the repair = %q, %v; want the commit's", b, err)
	}
}

// writeCode writes a directory checkout of demo version with script.
func writeCode(t *testing.T, dir, version, script string) {
	t.Helper()
	pluginWrite(t, filepath.Join(dir, plugins.ManifestFile), pluginManifestJSON("demo", version)+"\n", 0o644)
	pluginWrite(t, filepath.Join(dir, "run.sh"), script, 0o755)
}

// codeScript is a run script that says "code there" when stopped if run.sh is still beside it.
func codeScript(version string) string {
	return "trap 'sleep 0.2; if [ -f run.sh ]; then echo code there; else echo code gone; fi; exit 0' TERM\n" +
		"echo runs " + version + "\ntouch started\nwhile :; do sleep 0.1; done\n"
}

// startCode starts dir/run.sh and waits for the run to start, returning the command with its output.
func startCode(t *testing.T, dir string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	cmd := exec.Command("sh", "run.sh")
	cmd.Dir = dir
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})
	waitUntil(t, "the old code's start", func() bool {
		_, err := os.Stat(filepath.Join(dir, "started"))
		return err == nil
	})
	return cmd, &out
}

// stopCode signals the running code to stop and waits for what its trap printed.
func stopCode(t *testing.T, cmd *exec.Cmd, out *bytes.Buffer) string {
	t.Helper()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the old code did not stop")
	}
	return out.String()
}

// TestPluginUpdateKeepsRunningCode drives update's placement with directory checkouts and no git: the old code of a
// run stays readable through a second switch, and an update that puts changed files back moves the changed code
// aside instead of deleting it; the code the run started with is there when it stops.
func TestPluginUpdateKeepsRunningCode(t *testing.T) {
	for _, repair := range []struct {
		name string
		run  func(t *testing.T, g *updateRig, c1, c2, c3 string)
	}{
		{"two updates", func(t *testing.T, g *updateRig, c1, c2, c3 string) {
			for i, c := range []string{c2, c3} {
				src := filepath.Join(t.TempDir(), "src")
				version := []string{"v2", "v3"}[i]
				writeCode(t, src, version, codeScript(version))
				e := g.entry()
				f := fetchedPlugin{repo: src, root: src, commit: c}
				p, rc, stop := prepareUpdate(&pluginIO{env: g.env, ctx: t.Context()}, e, f, true)
				if stop {
					t.Fatalf("prepare update to %s: exit %d", c, rc)
				}
				var out bytes.Buffer
				if rc := finishUpdate(&pluginIO{env: g.env, ctx: t.Context(), out: &out}, e, pluginUpdateOpts{yes: true}, f, p); rc != 0 {
					t.Fatalf("update to %s: exit %d, %q", c, rc, out.String())
				}
			}
		}},
		{"files put back", func(t *testing.T, g *updateRig, c1, c2, c3 string) {
			src := filepath.Join(t.TempDir(), "src")
			writeCode(t, src, "v1", codeScript("v1"))
			e := g.entry()
			f := fetchedPlugin{repo: src, root: src, commit: c1}
			var out bytes.Buffer
			if rc := updateUnchanged(&pluginIO{env: g.env, ctx: t.Context(), out: &out}, e, pluginUpdateOpts{yes: true}, f, false); rc != 0 {
				t.Fatalf("repair update: exit %d, %q", rc, out.String())
			}
		}},
	} {
		t.Run(repair.name, func(t *testing.T) {
			t.Parallel()
			g := dirRig(t)
			c1, c2, c3 := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
			oldDir := g.codeDir(c1)
			writeCode(t, oldDir, "v1", codeScript("v1"))
			setPluginList(t, g.env, plugins.Entry{Name: "demo", Source: "file://repo", Ref: "main", Commit: c1, Enabled: true})
			cmd, out := startCode(t, oldDir)
			repair.run(t, g, c1, c2, c3)
			last := c1
			if repair.name == "two updates" {
				last = c3
			}
			if e := g.entry(); e.Commit != last {
				t.Fatalf("list commit = %s, want %s", e.Commit, last)
			}
			if got := stopCode(t, cmd, out); !strings.Contains(got, "runs v1") || !strings.Contains(got, "code there") {
				t.Errorf("the old code's output = %q; want its run and its files still there", got)
			}
			if _, err := os.Stat(filepath.Join(g.codeDir(last), "run.sh")); err != nil {
				t.Errorf("the new code is not in place: %v", err)
			}
		})
	}
}
