//go:build integration

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/plugins"
	"obor/internal/testkit"
)

// pluginGit runs git in dir for a test fixture; the source repos are the test's own, local only.
func pluginTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git -C %s %v: %v\n%s", dir, args, err, out)
	}
	return string(out)
}

func pluginWrite(t *testing.T, path, body string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), perm); err != nil {
		t.Fatal(err)
	}
}

func pluginGitCommit(t *testing.T, repo, msg string) string {
	t.Helper()
	pluginTestGit(t, repo, "add", "-A")
	pluginTestGit(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "-m", msg)
	return strings.TrimSpace(pluginTestGit(t, repo, "rev-parse", "HEAD"))
}

func pluginInitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pluginTestGit(t, dir, "init", "-q", "-b", "main")
}

// TestPluginAddGitLifecycle covers a local git source: add with --yes, the screen with the commit's date, subject
// and file count, the recorded full commit, the checkout that replaces a leftover code directory, and list.
func TestPluginAddGitLifecycle(t *testing.T) {
	home, env := pluginStateHome(t)
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "run.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	commit := pluginGitCommit(t, repo, "first")
	leftover, err := plugins.CodeDir(env, "demo", commit)
	if err != nil {
		t.Fatal(err)
	}
	pluginWrite(t, filepath.Join(leftover, "leftover.txt"), "old\n", 0o644)
	if _, err := os.Stat(leftover); err != nil {
		t.Fatalf("precondition: the leftover code directory: %v", err)
	}
	envs := []string{"OBOR_STATE_HOME=" + home}

	rc, stdout, stderr := run(t, base, envs, "plugin", "add", pluginFileURL(repo), "--yes")
	if rc != 0 {
		t.Fatalf("add --yes: exit %d\nstdout:\n%s\nstderr:\n%s", rc, stdout, stderr)
	}
	for _, want := range []string{"demo 1.0.0 — A test plugin", "source    " + pluginFileURL(repo), "git repository", "(2 files)", "runs      sh run.sh", "obor does not sandbox plugins",
		plugins.TerminalPathNotice(false)} {
		if !strings.Contains(stdout, want) {
			t.Errorf("add screen lacks %q:\n%s", want, stdout)
		}
	}
	commitLine := regexp.MustCompile(`commit    ` + commit[:8] + `  \d{4}-\d{2}-\d{2}  "first"   \(2 files\)`)
	if !commitLine.MatchString(stdout) {
		t.Errorf("add screen lacks the commit line with date, subject and file count:\n%s", stdout)
	}
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 {
		t.Fatalf("list after add = %+v, %v", l, err)
	}
	e := l.Plugins[0]
	if e.Name != "demo" || e.Linked || !e.Enabled || e.Commit != commit || e.Source != pluginFileURL(repo) || e.Path != "" || e.Ref != "" {
		t.Errorf("entry = %+v; want git demo pinned to %s, enabled, no ref/path", e, commit)
	}
	codeDir, _ := plugins.CodeDir(env, "demo", commit)
	if b, err := os.ReadFile(filepath.Join(codeDir, "obor-plugin.json")); err != nil || !bytes.Contains(b, []byte(`"version":"1.0.0"`)) {
		t.Errorf("checkout manifest = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(codeDir, "leftover.txt")); !os.IsNotExist(err) {
		t.Errorf("the leftover code survived the add (%v)", err)
	}
	if fi, err := os.Stat(filepath.Join(codeDir, "run.sh")); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Errorf("checkout run.sh mode lost: %v, %v", fi, err)
	}
	rc, stdout, _ = run(t, base, envs, "plugin", "list")
	if rc != 0 || !strings.Contains(stdout, "demo 1.0.0 — A test plugin") || !strings.Contains(stdout, "commit  "+commit) ||
		!strings.Contains(stdout, "obor web is not running") {
		t.Errorf("list after add: exit %d, %q", rc, stdout)
	}
}

// TestPluginResolveRefs checks branch, tag and full commit refs resolve to the commit they name in a cloned
// repository, and an unknown ref is refused.
func TestPluginResolveRefs(t *testing.T) {
	base := testkit.Dir(t)
	origin := filepath.Join(base, "origin")
	pluginInitRepo(t, origin)
	pluginWrite(t, filepath.Join(origin, "a.txt"), "one\n", 0o644)
	c1 := pluginGitCommit(t, origin, "one")
	pluginTestGit(t, origin, "tag", "v1")
	pluginWrite(t, filepath.Join(origin, "a.txt"), "two\n", 0o644)
	c2 := pluginGitCommit(t, origin, "two")

	io := &pluginIO{env: pluginTestEnv("HOME=" + base), ctx: t.Context()}
	workspace := t.TempDir()
	repo, tmplDir, err := gitCloneSource(io, pluginSource{git: true, record: pluginFileURL(origin), clone: pluginFileURL(origin)}, workspace)
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	for _, c := range []struct {
		name, ref, commit string
	}{
		{"branch", "main", c2},
		{"tag", "v1", c1},
		{"full commit", c1, c1},
	} {
		t.Run(c.name, func(t *testing.T) {
			commit, tree, err := gitResolveAndCheckout(io, repo, tmplDir, c.ref, "")
			if err != nil || commit != c.commit {
				t.Fatalf("resolve %q = %q, %v; want %s", c.ref, commit, err, c.commit)
			}
			if len(tree) != 1 || tree[0].Path != "a.txt" {
				t.Errorf("tree of %s = %+v, want its one file a.txt", c.commit, tree)
			}
		})
	}
	if _, _, err := gitResolveAndCheckout(io, repo, tmplDir, "no-such-ref", ""); err == nil || !strings.Contains(err.Error(), `cannot resolve ref "no-such-ref"`) {
		t.Errorf("resolve an unknown ref: %v; want refusal", err)
	}
}

// pluginAddLeftNothing checks a refused add left no list, plugin dir or staging dir in home.
func pluginAddLeftNothing(t *testing.T, home string) {
	t.Helper()
	entries, err := os.ReadDir(home)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".plugin-add-") || e.Name() == "plugins.json" || e.Name() == "plugins" {
			t.Errorf("refused add left %s in %s", e.Name(), home)
		}
	}
}

// TestPluginAddGitRefusesLinksAndSubmodules checks a symlink and a submodule under the plugin root are refused
// from the commit tree before checkout, naming the entry, and leave nothing behind.
func TestPluginAddGitRefusesLinksAndSubmodules(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	if err := os.Symlink("missing.txt", filepath.Join(repo, "aaa-link")); err != nil {
		t.Fatal(err)
	}
	pluginTestGit(t, repo, "add", "-A")
	pluginTestGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("a", 40)+",zz-sub")
	pluginTestGit(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "links")
	for _, c := range []struct {
		name string
		args []string
		want []string
	}{
		{"symlink", nil, []string{`symlink "aaa-link"`, "holds no symlinks"}},
		{"submodule", []string{"--path", "zz-sub"}, []string{`submodule "zz-sub"`, "holds no symlinks or submodules"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, env := pluginStateHome(t)
			addArgs := append([]string{"plugin", "add", pluginFileURL(repo)}, c.args...)
			addArgs = append(addArgs, "--yes")
			rc, stdout, _ := run(t, base, []string{"OBOR_STATE_HOME=" + home}, addArgs...)
			if rc != 1 {
				t.Errorf("add: exit %d, %q; want refusal", rc, stdout)
			}
			for _, want := range c.want {
				if !strings.Contains(stdout, want) {
					t.Errorf("refusal lacks %q: %q", want, stdout)
				}
			}
			path, _ := plugins.ListPath(env)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("refused add wrote a list (%v)", err)
			}
			pluginAddLeftNothing(t, home)
		})
	}
}

// TestPluginAddGitHooksAndFilterNeverRun checks a source repository's hooks and filter config do not run, the
// checkout keeps the raw file bytes, and a symlink outside the plugin root is checked out as a plain file without
// reading its target.
func TestPluginAddGitHooksAndFilterNeverRun(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, ".gitattributes"), "*.txt filter=evil text eol=crlf ident\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "plugin", "obor-plugin.json"), pluginManifestJSON("filtered", "1.0.0")+"\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "plugin", "data.txt"), "raw $Id$ bytes\n", 0o644)
	outside := filepath.Join(base, "outside.txt")
	pluginWrite(t, outside, "OUTSIDE-SECRET\n", 0o644)
	if err := os.Symlink(outside, filepath.Join(repo, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	commit := pluginGitCommit(t, repo, "files")
	// The source repository's own config defines a filter and a hook that would leave markers if used.
	filterMarker := filepath.Join(base, "filter-ran")
	hookMarker := filepath.Join(base, "hook-ran")
	pluginTestGit(t, repo, "config", "filter.evil.smudge", "sh -c 'touch "+filterMarker+"; cat'")
	pluginTestGit(t, repo, "config", "filter.evil.clean", "sh -c 'touch "+filterMarker+"; cat'")
	hooks := filepath.Join(repo, ".git", "hooks")
	pluginWrite(t, filepath.Join(hooks, "post-checkout"), "#!/bin/sh\ntouch "+hookMarker+"\n", 0o755)
	home, env := pluginStateHome(t)
	rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo), "--path", "plugin", "--yes")
	if rc != 0 {
		t.Fatalf("add: exit %d, %q, %q", rc, stdout, stderr)
	}
	for _, marker := range []string{filterMarker, hookMarker} {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("source config or hook ran: %s exists (%v)", marker, err)
		}
	}
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 {
		t.Fatalf("list = %+v, %v", l, err)
	}
	codeDir, _ := plugins.CodeDir(env, "filtered", commit)
	if b, err := os.ReadFile(filepath.Join(codeDir, "plugin", "data.txt")); err != nil || string(b) != "raw $Id$ bytes\n" {
		t.Errorf("checked-out data.txt = %q, %v; want raw bytes (no filter, line ending or keyword)", b, err)
	}
	link := filepath.Join(codeDir, "elsewhere")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		t.Errorf("checked-out symlink elsewhere = %v, %v; want a regular file (core.symlinks=false)", fi, err)
	}
	if b, _ := os.ReadFile(link); strings.Contains(string(b), "OUTSIDE-SECRET") {
		t.Errorf("checked-out elsewhere = %q; read the link target's content", b)
	}
	if n, err := checkoutChanges(t.Context(), codeDir, commit); n != 0 || err != nil {
		t.Errorf("a fresh checkout: %d files differ from its commit, %v", n, err)
	}
	want := strings.TrimSpace(pluginTestGit(t, codeDir, "show", "-s", "--format=%ci", commit))
	if at := commitDates()(t.Context(), codeDir, commit); at.Format("2006-01-02 15:04:05 -0700") != want {
		t.Errorf("the commit's date = %s, want git's %s", at, want)
	}
	if b, err := os.ReadFile(filepath.Join(codeDir, ".git", "config")); err == nil &&
		(strings.Contains(string(b), "filter.evil") || strings.Contains(string(b), "hooksPath")) {
		t.Errorf("checkout .git/config copied source config: %s", b)
	}
}

// pluginSignalWriter records stdout and closes ready when the add confirmation prompt has been written.
type pluginSignalWriter struct {
	mu    sync.Mutex
	b     bytes.Buffer
	ready chan struct{}
	once  sync.Once
}

func (w *pluginSignalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.b.Write(p)
	if strings.Contains(w.b.String(), "Add it? [y/N]") {
		w.once.Do(func() { close(w.ready) })
	}
	return n, err
}

// TestPluginAddSignalCleansStaging interrupts add while it waits for the confirmation with a git staging
// checkout present: the signal path removes the staging directory and exits non-zero despite the blocked stdin read.
func TestPluginAddSignalCleansStaging(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	pluginTestGit(t, repo, "add", "-A")
	pluginTestGit(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "one")
	home, env := pluginStateHome(t)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()
	w := &pluginSignalWriter{ready: make(chan struct{})}
	io := &pluginIO{env: env, in: pr, out: w, tty: true, now: time.Now}
	sigs := make(chan os.Signal, 1)
	exitCh := make(chan int, 1)
	done := make(chan int, 1)
	go func() {
		done <- pluginRunSignals([]string{"add", pluginFileURL(repo)}, io, sigs, func(code int) { exitCh <- code })
	}()
	select {
	case <-w.ready:
	case <-time.After(30 * time.Second):
		t.Fatal("add never reached the confirmation prompt")
	}
	sigs <- os.Interrupt
	select {
	case code := <-exitCh:
		if code == 0 {
			t.Error("SIGINT exit code = 0, want non-zero")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the signal handler did not run while stdin was blocked")
	}
	entries, err := os.ReadDir(home)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".plugin-add-") {
			t.Errorf("SIGINT at add's prompt left staging %s", e.Name())
		}
		if e.Name() == "plugins.json" {
			t.Errorf("SIGINT at add's prompt recorded the plugin")
		}
	}
	// Unblock the reader so the test command can finish after the simulated exit.
	_ = pw.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("add did not finish after stdin was unblocked")
	}
}
