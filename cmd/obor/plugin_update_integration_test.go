//go:build integration

package main

import (
	"bytes"
	"context"
	stdiio "io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"obor/internal/osnotify"
	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/testkit"
)

// updateRig is a git plugin's repository and a machine whose supervisor runs what the list names, with real git and
// real processes.
type updateRig struct {
	t    *testing.T
	repo string
	home string
	env  project.Env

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
	s := &plugins.Supervisor{Env: g.env, Shim: "/kit/bin/obor", Out: stdiio.Discard, Checkout: checkoutChanges,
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

// An update follows the recorded ref: the new commit runs once it is confirmed, a change of what the plugin asks for
// needs an answer at a terminal whatever the flags, and every refusal leaves the list and the running process alone.
func TestPluginUpdate(t *testing.T) {
	t.Parallel()
	g := newUpdateRig(t)
	asked := `,"settings":[{"key":"gone","title":"Gone","type":"string"}]`
	c1 := g.commit("v1", asked)
	g.want(0, nil, "", "add", pluginFileURL(g.repo), "--ref", "main", "--yes")
	g.want(0, nil, "", "set", "demo", "gone", "a value")
	g.supervise()
	g.is("added", c1, "v1", 1)
	listPath, err := plugins.ListPath(g.env)
	if err != nil {
		t.Fatal(err)
	}
	// keeps checks that the command changes neither the list, which is all the supervisor acts on, nor the process.
	keeps := func(rc int, says []string, answer string, args ...string) string {
		t.Helper()
		list, err := os.ReadFile(listPath)
		if err != nil {
			t.Fatal(err)
		}
		pid := g.state().PID
		out := g.want(rc, says, answer, args...)
		if now, err := os.ReadFile(listPath); err != nil || !bytes.Equal(now, list) {
			t.Errorf("%v changed the list: %s, %v", args, now, err)
		}
		if st := g.state(); pid == 0 || st.PID != pid || st.State != plugins.StateRunning {
			t.Errorf("%v: %+v, want pid %d still running", args, st, pid)
		}
		return out
	}

	keeps(0, []string{"OK plugin demo is up to date (main at " + c1[:8] + ")"}, "", "update", "demo", "--yes")

	c2 := g.commit("v2", asked)
	out := keeps(0, []string{"demo v1 → v2", c1[:8] + " → " + c2[:8], "commits   1 new\n", "files     2 changed", "M run.sh",
		"dry run: nothing changed"}, "", "update", "--all", "--dry-run")
	if strings.Contains(out, "asks for more") {
		t.Errorf("the same needs ask for more:\n%s", out)
	}
	keeps(1, []string{"no terminal on stdin", "it stays at " + c1[:8]}, "", "update", "demo")
	g.want(0, []string{"OK plugin demo updated"}, "", "update", "demo", "--yes")
	g.is("the same needs", c2, "v2", 2)

	more := `,"needs":{"network":["example.org"]},"settings":[{"key":"extra","title":"Extra","type":"string"}]`
	c3 := g.commit("v3", more)
	out = keeps(1, []string{"it asks for more, which --yes does not cover"}, "", "update", "demo", "--yes")
	if want := "demo v2 → v3 — A test plugin\n  asks for more:\n            network   + example.org\n" +
		"            setting   + extra (string) \"Extra\"\n            setting   - gone\n  source "; !strings.HasPrefix(out, want) {
		t.Errorf("the screen does not list first what is new:\n%s\nwant it to start\n%s", out, want)
	}
	keeps(1, []string{"Update it? [y/N] not updated"}, "n\n", "update", "demo", "--yes")
	g.want(0, []string{"OK plugin demo updated", "were removed: gone"}, "y\n", "update", "demo", "--yes")
	g.is("asks for more, answered", c3, "v3", 3)

	g.commit("", more)
	keeps(1, []string{"version is required", "it stays at " + c3[:8]}, "y\n", "update", "demo", "--yes")
	g.commit("v5", `,"needs":{"programs":["no-such-program"]}`)
	keeps(1, []string{"cannot start: no-such-program is not on this terminal's PATH"}, "y\n", "update", "demo", "--yes")

	pluginTestGit(t, g.repo, "reset", "-q", "--hard", c2)
	c6 := g.commit("v6", more)
	g.want(0, []string{"commits   1 new, and 1 of the installed version's are not in it", "M run.sh"}, "", "update", "demo", "--yes")
	g.is("a rewritten branch", c6, "v6", 4)

	pluginTestGit(t, g.repo, "branch", "-m", "main", "other")
	keeps(1, []string{`cannot resolve ref "main"`, "it stays at " + c6[:8]}, "", "update", "demo", "--yes")
	g.is("a deleted ref", c6, "v6", 4)

	waitUntil(t, "the old commits' end", func() bool {
		src, err := os.ReadDir(filepath.Dir(g.codeDir(c6)))
		return err == nil && len(src) == 1 && src[0].Name() == c6
	})
	if left, _ := filepath.Glob(filepath.Join(g.home, ".plugin-*")); len(left) != 0 {
		t.Errorf("staging directories left: %v", left)
	}
	if got := g.noted(); got != "" {
		t.Errorf("the updates sent %s", got)
	}
}

// A changed, an added and an ignored file each keep a git plugin from starting, with one note; update puts the files
// back and remove with a new add does too, and the note goes.
func TestPluginChangedOnDisk(t *testing.T) {
	t.Parallel()
	g := newUpdateRig(t)
	pluginWrite(t, filepath.Join(g.repo, ".gitignore"), "*.log\n", 0o644)
	commit := g.commit("v1", "")
	add := []string{"add", pluginFileURL(g.repo), "--ref", "main", "--yes"}
	g.want(0, nil, "", add...)
	dir := g.codeDir(commit)
	for i, name := range []string{"run.sh", "added.sh", "ignored.log"} {
		if n, err := checkoutChanges(context.Background(), dir, commit); n != i || err != nil {
			t.Fatalf("before %s: %d files differ, %v; want %d", name, n, err, i)
		}
		pluginWrite(t, filepath.Join(dir, name), "echo runs tampered\n", 0o644)
	}
	g.supervise()
	changed := func() bool { return g.state().State == plugins.StateChangedOnDisk }
	waitUntil(t, "changed on disk", changed)
	if got, want := g.state().Reason, "3 files differ from "+commit[:7]+" · not started"; got != want {
		t.Errorf("reason %q, want %q", got, want)
	}
	g.want(0, []string{"an update puts them back"}, "", "update", "demo", "--dry-run")
	waitUntil(t, "the note", func() bool { return g.noted() != "" })
	if v, n := g.runs(); n != 0 || !changed() {
		t.Fatalf("a changed checkout ran %q, or a dry run changed its state %+v", v, g.state())
	}
	g.want(0, []string{"the files of " + commit[:8] + " are back"}, "", "update", "demo")
	g.is("repaired by update", commit, "v1", 1)
	const once = "note plugin/demo, withdraw plugin/demo"
	waitUntil(t, "the note's end", func() bool { return g.noted() == once })

	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	g.want(0, nil, "", "restart", "demo")
	waitUntil(t, "a checkout without its commit", func() bool { return changed() && strings.Contains(g.state().Reason, "cannot be read") })
	g.want(0, nil, "", "remove", "demo")
	waitUntil(t, "the removal", func() bool { return g.state().State == "" })
	g.want(0, nil, "", add...)
	g.is("repaired by a new add", commit, "v1", 1)
	waitUntil(t, "the second note's end", func() bool { return g.noted() == once+", "+once })
}

// The code a plugin runs from is there until it has stopped, through a second update before that and through an update
// that replaces changed files; once the new run has started, only its commit is left.
func TestPluginUpdateKeepsRunningCode(t *testing.T) {
	for _, repair := range []bool{false, true} {
		t.Run(map[bool]string{false: "two updates", true: "files put back"}[repair], func(t *testing.T) {
			t.Parallel()
			g := newUpdateRig(t)
			pluginWrite(t, filepath.Join(g.repo, plugins.ManifestFile), pluginManifestJSON("demo", "v1")+"\n", 0o644)
			pluginWrite(t, filepath.Join(g.repo, "run.sh"), `trap 'sleep 2; if [ -f run.sh ]; then echo code there; else echo code gone; fi; exit 0' TERM
echo runs v1
while :; do sleep 0.1; done
`, 0o644)
			last, version := pluginGitCommit(t, g.repo, "version v1"), "v1"
			g.want(0, nil, "", "add", pluginFileURL(g.repo), "--ref", "main", "--yes")
			g.supervise()
			g.is("added", last, "v1", 1)
			if repair {
				pluginWrite(t, filepath.Join(g.codeDir(last), "added.sh"), "", 0o644)
				g.want(0, []string{"are back"}, "", "update", "demo")
			} else {
				g.commit("v2", "")
				g.want(0, []string{"updated"}, "", "update", "demo", "--yes")
				last, version = g.commit("v3", ""), "v3"
				g.want(0, []string{"updated"}, "", "update", "demo", "--yes")
			}
			if _, n := g.runs(); n != 1 {
				t.Fatalf("precondition: %d runs before the updates were done, want the first one", n)
			}
			g.is("updated", last, version, 2)
			path, _ := plugins.LogPath(g.env, "demo")
			if b, _ := os.ReadFile(path); !strings.Contains(string(b), "code there") {
				t.Errorf("the code went under the running plugin:\n%s", b)
			}
			waitUntil(t, "the old code's end", func() bool {
				src, err := os.ReadDir(filepath.Dir(g.codeDir(last)))
				return err == nil && len(src) == 1 && src[0].Name() == last
			})
		})
	}
}
