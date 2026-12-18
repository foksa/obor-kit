//go:build integration

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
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

func pluginManifestJSON(name, version string) string {
	return `{"api":1,"name":"` + name + `","version":"` + version + `","description":"A test plugin","run":{"command":["sh","run.sh"]}}`
}

func pluginFileURL(path string) string { return "file://" + filepath.ToSlash(path) }

// TestPluginAddGitLifecycle covers a local git source: add with --yes, the screen, the recorded full commit, the
// checkout, list and a duplicate refusal.
func TestPluginAddGitLifecycle(t *testing.T) {
	home, env := pluginStateHome(t)
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "run.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	commit := pluginGitCommit(t, repo, "first")
	envs := []string{"OBOR_STATE_HOME=" + home}

	rc, stdout, stderr := run(t, base, envs, "plugin", "add", pluginFileURL(repo), "--yes")
	if rc != 0 {
		t.Fatalf("add --yes: exit %d\nstdout:\n%s\nstderr:\n%s", rc, stdout, stderr)
	}
	for _, want := range []string{"demo 1.0.0 — A test plugin", "source    " + pluginFileURL(repo), "git repository", "commit    " + commit[:8], "(2 files)", "runs      sh run.sh", "obor does not sandbox plugins",
		plugins.TerminalPathNotice(false)} {
		if !strings.Contains(stdout, want) {
			t.Errorf("add screen lacks %q:\n%s", want, stdout)
		}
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
	if fi, err := os.Stat(filepath.Join(codeDir, "run.sh")); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Errorf("checkout run.sh mode lost: %v, %v", fi, err)
	}
	rc, stdout, _ = run(t, base, envs, "plugin", "list")
	if rc != 0 || !strings.Contains(stdout, "demo 1.0.0 — A test plugin") || !strings.Contains(stdout, "commit  "+commit) ||
		!strings.Contains(stdout, "obor web is not running") {
		t.Errorf("list after add: exit %d, %q", rc, stdout)
	}
	if rc, stdout, _ := run(t, base, envs, "plugin", "add", pluginFileURL(repo), "--yes"); rc != 1 || !strings.Contains(stdout, "already in the list") {
		t.Errorf("duplicate add: exit %d, %q", rc, stdout)
	}
	if l, err := plugins.LoadList(env); err != nil || len(l.Plugins) != 1 {
		t.Errorf("duplicate add changed the list: %+v, %v", l, err)
	}
}

// TestPluginAddGitReplacesLeftoverCode checks an add whose commit's src directory was left behind succeeds: the add
// moves the leftover aside and places the fresh checkout.
func TestPluginAddGitReplacesLeftoverCode(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "run.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	commit := pluginGitCommit(t, repo, "first")
	home, env := pluginStateHome(t)
	leftover, err := plugins.CodeDir(env, "demo", commit)
	if err != nil {
		t.Fatal(err)
	}
	pluginWrite(t, filepath.Join(leftover, "leftover.txt"), "old\n", 0o644)
	if _, err := os.Stat(leftover); err != nil {
		t.Fatalf("precondition: the leftover code directory: %v", err)
	}
	rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo), "--yes")
	if rc != 0 {
		t.Fatalf("add after a leftover src/<commit>: exit %d, %q, %q", rc, stdout, stderr)
	}
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 || l.Plugins[0].Name != "demo" || l.Plugins[0].Commit != commit {
		t.Fatalf("list after add = %+v, %v", l, err)
	}
	if _, err := os.Stat(filepath.Join(leftover, "leftover.txt")); !os.IsNotExist(err) {
		t.Errorf("the leftover code survived the add (%v)", err)
	}
	if b, err := os.ReadFile(filepath.Join(leftover, "obor-plugin.json")); err != nil || !bytes.Contains(b, []byte(`"1.0.0"`)) {
		t.Errorf("placed checkout manifest = %q, %v", b, err)
	}
}

// TestPluginAddGitRefPathAndEveryRef checks --ref tag, branch and commit, and a plugin in a --path subdirectory.
func TestPluginAddGitRefPathAndEveryRef(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	c1 := pluginGitCommit(t, repo, "one")
	pluginTestGit(t, repo, "tag", "v1")
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "2.0.0")+"\n", 0o644)
	c2 := pluginGitCommit(t, repo, "two")

	for _, c := range []struct {
		name, ref, commit, version string
	}{
		{"tag", "v1", c1, "1.0.0"},
		{"branch", "main", c2, "2.0.0"},
		{"commit", c1, c1, "1.0.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, env := pluginStateHome(t)
			rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo), "--ref", c.ref, "--yes")
			if rc != 0 {
				t.Fatalf("add --ref %s: exit %d, %q, %q", c.ref, rc, stdout, stderr)
			}
			l, err := plugins.LoadList(env)
			if err != nil || len(l.Plugins) != 1 {
				t.Fatalf("list = %+v, %v", l, err)
			}
			e := l.Plugins[0]
			if e.Ref != c.ref || e.Commit != c.commit {
				t.Errorf("entry ref=%q commit=%q; want ref=%q commit=%q", e.Ref, e.Commit, c.ref, c.commit)
			}
			rc, stdout, _ = run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "list")
			if rc != 0 || !strings.Contains(stdout, c.version) {
				t.Errorf("list: exit %d, %q; want version %s", rc, stdout, c.version)
			}
		})
	}

	t.Run("path", func(t *testing.T) {
		repoPath := filepath.Join(base, "repo-path")
		pluginInitRepo(t, repoPath)
		pluginWrite(t, filepath.Join(repoPath, "plugins", "subdemo", "obor-plugin.json"), pluginManifestJSON("subdemo", "3.0.0")+"\n", 0o644)
		commit := pluginGitCommit(t, repoPath, "subdir")
		home, env := pluginStateHome(t)
		rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repoPath), "--path", "plugins/subdemo", "--yes")
		if rc != 0 {
			t.Fatalf("add --path: exit %d, %q, %q", rc, stdout, stderr)
		}
		l, err := plugins.LoadList(env)
		if err != nil || len(l.Plugins) != 1 || l.Plugins[0].Path != "plugins/subdemo" || l.Plugins[0].Name != "subdemo" {
			t.Fatalf("list = %+v, %v", l, err)
		}
		root, err := plugins.EntryRoot(env, l.Plugins[0])
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(home, "plugins", "subdemo", "src", commit, "plugins", "subdemo")
		if root != want {
			t.Errorf("EntryRoot = %q, want %q", root, want)
		}
		rc, stdout, _ = run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "list")
		if rc != 0 || !strings.Contains(stdout, "subdemo 3.0.0") || !strings.Contains(stdout, "path plugins/subdemo") {
			t.Errorf("list --path: exit %d, %q", rc, stdout)
		}
	})
}

// TestPluginPathWithGitIsLinkedAndFileURLPinned checks the rev 4 source rule: a path with .git is still a linked
// directory and edits are seen at the next read, while the same repository by file:// is cloned and pinned.
func TestPluginPathWithGitIsLinkedAndFileURLPinned(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	commit := pluginGitCommit(t, repo, "one")

	home, env := pluginStateHome(t)
	rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", repo, "--yes")
	if rc != 0 {
		t.Fatalf("add path with .git: exit %d, %q, %q", rc, stdout, stderr)
	}
	if !strings.Contains(stdout, "linked directory") {
		t.Errorf("path add screen does not say linked directory: %q", stdout)
	}
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 {
		t.Fatalf("list after path add = %+v, %v", l, err)
	}
	e := l.Plugins[0]
	if !e.Linked || e.Source != repo || e.Commit != "" || e.Ref != "" || e.Path != "" {
		t.Errorf("entry for a path with .git = %+v; want linked at %s", e, repo)
	}
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "2.0.0")+"\n", 0o644)
	rc, stdout, _ = run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "list")
	if rc != 0 || !strings.Contains(stdout, "2.0.0") {
		t.Errorf("linked path list after edit: exit %d, %q; want 2.0.0", rc, stdout)
	}

	home2, env2 := pluginStateHome(t)
	rc, stdout, stderr = run(t, base, []string{"OBOR_STATE_HOME=" + home2}, "plugin", "add", pluginFileURL(repo), "--yes")
	if rc != 0 {
		t.Fatalf("add file://: exit %d, %q, %q", rc, stdout, stderr)
	}
	if !strings.Contains(stdout, "git repository") {
		t.Errorf("file:// add screen does not say git repository: %q", stdout)
	}
	l2, err := plugins.LoadList(env2)
	if err != nil || len(l2.Plugins) != 1 {
		t.Fatalf("list after file:// add = %+v, %v", l2, err)
	}
	e2 := l2.Plugins[0]
	if e2.Linked || e2.Source != pluginFileURL(repo) || e2.Commit != commit {
		t.Errorf("entry for file:// = %+v; want pinned to %s", e2, commit)
	}
	rc, stdout, _ = run(t, base, []string{"OBOR_STATE_HOME=" + home2}, "plugin", "list")
	if rc != 0 || !strings.Contains(stdout, "1.0.0") || strings.Contains(stdout, "2.0.0") {
		t.Errorf("pinned file:// list = exit %d, %q; want committed 1.0.0, not uncommitted 2.0.0", rc, stdout)
	}

	home3, _ := pluginStateHome(t)
	for _, args := range [][]string{{"--ref", "main"}, {"--path", "sub"}} {
		add := append([]string{"plugin", "add", repo}, args...)
		add = append(add, "--yes")
		rc, stdout, _ := run(t, base, []string{"OBOR_STATE_HOME=" + home3}, add...)
		form := "file://" + filepath.ToSlash(repo)
		if rc != 1 || !strings.Contains(stdout, "file://") || !strings.Contains(stdout, form) {
			t.Errorf("path with %v: exit %d, %q; want refusal naming %s", args, rc, stdout, form)
		}
	}
	pluginAddLeftNothing(t, home3)
}

// TestPluginAddGitNoTerminalAndProtocols checks non-interactive add without --yes refuses before writing, and
// other protocols are refused without running anything.
func TestPluginAddGitNoTerminalAndProtocols(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	pluginGitCommit(t, repo, "first")
	home, _ := pluginStateHome(t)
	rc, stdout, _ := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo))
	if rc != 1 || !strings.Contains(stdout, "no terminal") || !strings.Contains(stdout, "plain terminal") || !strings.Contains(stdout, "--yes") {
		t.Errorf("add no tty: exit %d, %q", rc, stdout)
	}
	if entries, err := os.ReadDir(home); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".plugin-add-") || e.Name() == "plugins.json" || e.Name() == "plugins" {
				t.Errorf("a refused add left %s", e.Name())
			}
		}
	}
	marker := filepath.Join(base, "ext-ran")
	for _, source := range []string{"http://127.0.0.1:1/repo", "git://127.0.0.1:1/repo", "ext::sh -c 'touch " + marker + "'"} {
		rc, stdout, _ := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", source, "--yes")
		if rc != 1 || !strings.Contains(stdout, "unsupported protocol") {
			t.Errorf("add %q: exit %d, %q; want unsupported protocol", source, rc, stdout)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("an unsupported protocol ran its command")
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

// TestPluginAddGitPathTraversal checks a --path with ".." or an absolute path is refused before any clone.
func TestPluginAddGitPathTraversal(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo-traversal")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
	pluginGitCommit(t, repo, "first")
	home, _ := pluginStateHome(t)
	for _, p := range []string{"../outside", "/abs", "a/../../outside"} {
		rc, stdout, _ := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo), "--path", p, "--yes")
		if rc != 1 || !strings.Contains(stdout, "relative path inside the checkout") {
			t.Errorf("--path %q: exit %d, %q", p, rc, stdout)
		}
	}
	pluginAddLeftNothing(t, home)
}

// TestPluginAddGitRefusesLinksAndSubmodules checks a symlink or submodule under the plugin root, or a symlink on
// the way to --path, is refused from the commit tree before checkout, naming the entry, and leaves nothing behind.
func TestPluginAddGitRefusesLinksAndSubmodules(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, base, repo string) []string
		want  []string
	}{
		{"symlink to a file inside", func(t *testing.T, base, repo string) []string {
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			pluginWrite(t, filepath.Join(repo, "real.txt"), "inside\n", 0o644)
			if err := os.Symlink("real.txt", filepath.Join(repo, "link")); err != nil {
				t.Fatal(err)
			}
			pluginGitCommit(t, repo, "link")
			return nil
		}, []string{`symlink "link"`, "holds no symlinks"}},
		{"symlink to a file outside", func(t *testing.T, base, repo string) []string {
			outside := filepath.Join(base, "outside.txt")
			pluginWrite(t, outside, "outside\n", 0o644)
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			if err := os.Symlink(outside, filepath.Join(repo, "link")); err != nil {
				t.Fatal(err)
			}
			pluginGitCommit(t, repo, "link")
			return nil
		}, []string{`symlink "link"`, "holds no symlinks"}},
		{"symlink to a missing file", func(t *testing.T, base, repo string) []string {
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			if err := os.Symlink("missing.txt", filepath.Join(repo, "link")); err != nil {
				t.Fatal(err)
			}
			pluginGitCommit(t, repo, "link")
			return nil
		}, []string{`symlink "link"`, "holds no symlinks"}},
		{"the manifest itself is a symlink", func(t *testing.T, base, repo string) []string {
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "real.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			if err := os.Symlink("real.json", filepath.Join(repo, "obor-plugin.json")); err != nil {
				t.Fatal(err)
			}
			pluginGitCommit(t, repo, "manifest link")
			return nil
		}, []string{`symlink "obor-plugin.json"`, "holds no symlinks"}},
		{"symlink on the way to --path", func(t *testing.T, base, repo string) []string {
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "real", "plugin", "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			if err := os.Symlink("real", filepath.Join(repo, "linkdir")); err != nil {
				t.Fatal(err)
			}
			pluginGitCommit(t, repo, "path link")
			return []string{"--path", "linkdir/plugin"}
		}, []string{`symlink "linkdir"`, "holds no symlinks"}},
		{"--path in another letter case", func(t *testing.T, base, repo string) []string {
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "plugin", "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			pluginGitCommit(t, repo, "plugin dir")
			return []string{"--path", "Plugin"}
		}, []string{`--path "Plugin" is not a directory in the commit`}},
		{"submodule under the root", func(t *testing.T, base, repo string) []string {
			sub := filepath.Join(base, "subrepo")
			pluginInitRepo(t, sub)
			pluginWrite(t, filepath.Join(sub, "secret.txt"), "submodule content\n", 0o644)
			pluginGitCommit(t, sub, "sub")
			pluginInitRepo(t, repo)
			pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("demo", "1.0.0")+"\n", 0o644)
			pluginTestGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", sub, "sub")
			pluginGitCommit(t, repo, "submodule")
			return nil
		}, []string{`submodule "sub"`, "holds no symlinks or submodules"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := testkit.Dir(t)
			repo := filepath.Join(base, "repo")
			args := c.setup(t, base, repo)
			home, env := pluginStateHome(t)
			addArgs := append([]string{"plugin", "add", pluginFileURL(repo)}, args...)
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

// TestPluginAddGitSymlinkElsewhereAllowed checks a symlink outside the plugin root still lets the add in, with no
// link on disk and no target content read.
func TestPluginAddGitSymlinkElsewhereAllowed(t *testing.T) {
	base := testkit.Dir(t)
	outside := filepath.Join(base, "outside.txt")
	pluginWrite(t, outside, "OUTSIDE-SECRET\n", 0o644)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, "plugin", "obor-plugin.json"), pluginManifestJSON("away", "1.0.0")+"\n", 0o644)
	if err := os.Symlink(outside, filepath.Join(repo, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	commit := pluginGitCommit(t, repo, "elsewhere link")
	home, env := pluginStateHome(t)
	rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo), "--path", "plugin", "--yes")
	if rc != 0 {
		t.Fatalf("add with symlink elsewhere: exit %d, %q, %q", rc, stdout, stderr)
	}
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 || l.Plugins[0].Name != "away" || l.Plugins[0].Commit != commit || l.Plugins[0].Path != "plugin" {
		t.Fatalf("list = %+v, %v", l, err)
	}
	codeDir, _ := plugins.CodeDir(env, "away", commit)
	p := filepath.Join(codeDir, "elsewhere")
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatalf("checkout symlink entry: %v", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		t.Errorf("elsewhere on disk mode = %v; want a regular file (core.symlinks=false)", fi.Mode())
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "OUTSIDE-SECRET") {
		t.Errorf("checkout elsewhere = %q; read the link target's content", b)
	}
}

// TestPluginAddGitHooksAndFilterNeverRun checks a source repository's hooks and filter config do not run and
// the checkout keeps the raw file bytes.
func TestPluginAddGitHooksAndFilterNeverRun(t *testing.T) {
	base := testkit.Dir(t)
	repo := filepath.Join(base, "repo")
	pluginInitRepo(t, repo)
	pluginWrite(t, filepath.Join(repo, ".gitattributes"), "*.txt filter=evil text eol=crlf ident\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "obor-plugin.json"), pluginManifestJSON("filtered", "1.0.0")+"\n", 0o644)
	pluginWrite(t, filepath.Join(repo, "data.txt"), "raw $Id$ bytes\n", 0o644)
	commit := pluginGitCommit(t, repo, "files")
	// The source repository's own config defines a filter and a hook that would leave markers if used.
	filterMarker := filepath.Join(base, "filter-ran")
	hookMarker := filepath.Join(base, "hook-ran")
	pluginTestGit(t, repo, "config", "filter.evil.smudge", "sh -c 'touch "+filterMarker+"; cat'")
	pluginTestGit(t, repo, "config", "filter.evil.clean", "sh -c 'touch "+filterMarker+"; cat'")
	hooks := filepath.Join(repo, ".git", "hooks")
	pluginWrite(t, filepath.Join(hooks, "post-checkout"), "#!/bin/sh\ntouch "+hookMarker+"\n", 0o755)
	home, env := pluginStateHome(t)
	rc, stdout, stderr := run(t, base, []string{"OBOR_STATE_HOME=" + home}, "plugin", "add", pluginFileURL(repo), "--yes")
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
	if b, err := os.ReadFile(filepath.Join(codeDir, "data.txt")); err != nil || string(b) != "raw $Id$ bytes\n" {
		t.Errorf("checked-out data.txt = %q, %v; want raw bytes (no filter, line ending or keyword)", b, err)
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
