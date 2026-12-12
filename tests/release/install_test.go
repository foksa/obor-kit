//go:build release

package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"obor/internal/testkit"
)

// Tests for install.sh (P7-1): a local kit repo with two release tags, whose bin/release-url is a file:// directory with
// the release binary and its checksum line, installed into a temp HOME. The tree's bin/obor runs, so `obor version`
// really fetches and checksum-checks the release.

// installFixture is the kit source repo (tags v0.1.0, v0.2.0), its bare clone (what OBOR_KIT_REPO names), the release
// download dir, the install script (the tree's install.sh) and a temp HOME.
type installFixture struct {
	*testkit.Project
	src, bare, download, home, script string
}

func newInstallFixture(t *testing.T) *installFixture {
	t.Helper()
	return newInstallFixtureVersions(t, "0.1.0", "0.2.0")
}

// newInstallFixtureVersions is the kit source repo with those release tags (in order), its bare clone, the release
// download dir, the install script and a temp HOME.
func newInstallFixtureVersions(t *testing.T, versions ...string) *installFixture {
	t.Helper()
	f := &installFixture{
		Project:  testkit.New(t),
		download: filepath.Join(testkit.Dir(t), "download"),
		home:     filepath.Join(testkit.Dir(t), "home"),
	}
	f.src = f.Root
	f.bare = filepath.Join(filepath.Dir(f.download), "kit.git")
	f.script = treePath(t, "install.sh")
	for _, v := range versions {
		f.commitVersion(t, v)
	}
	f.Git(filepath.Dir(f.bare), "clone", "-q", "--bare", f.src, f.bare)
	return f
}

// treePath is an absolute path to a file of the kit checkout these tests run in.
func treePath(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// commitVersion writes a kit at version v into the source repo and tags it: the tree's shim, VERSION v,
// a file:// release URL, and the checksum line for a fake release binary it places in the download dir. The binary
// reports v from `obor version`, as a release's does.
func (f *installFixture) commitVersion(t *testing.T, v string) {
	t.Helper()
	f.commitVersionReporting(t, v, v)
}

// commitVersionReporting is commitVersion for a release binary whose `obor version` reports reported: a cache holding
// another release's file under this tag's name.
func (f *installFixture) commitVersionReporting(t *testing.T, v, reported string) {
	t.Helper()
	f.commitVersionFake(t, v, reported, true)
}

// commitVersionWithoutFrom is commitVersion for a release binary with no `from`: it answers `obor from` as a
// release that does not know the subcommand does (`unknown subcommand: from`, exit 2).
func (f *installFixture) commitVersionWithoutFrom(t *testing.T, v string) {
	t.Helper()
	f.commitVersionFake(t, v, v, false)
}

// commitVersionFake writes the fake release for v: `version` reports reported, and `from` answers with its usage
// line (exit 2, as a release that knows it does with no args) when knowsFrom, else as an unknown subcommand.
func (f *installFixture) commitVersionFake(t *testing.T, v, reported string, knowsFrom bool) {
	t.Helper()
	asset := shimAsset(v)
	bin := filepath.Join(f.download, asset)
	fromLine := "from) echo \"obor: unknown subcommand: from\" >&2; exit 2 ;;\n"
	if knowsFrom {
		fromLine = "from) echo \"usage: obor from <kit> <args...>\" >&2; exit 2 ;;\n"
	}
	writeExec(t, bin, "#!/bin/bash\ncase \"$1\" in\n"+
		"version) echo \"obor v"+reported+" (/releases/"+asset+")\" ;;\n"+
		fromLine+
		"*) echo \"release binary $*\" ;;\nesac\n")
	sum := sha256.Sum256([]byte(readFile(t, bin)))
	writeExec(t, filepath.Join(f.src, "bin", "obor"), string(treeFile(t, "bin/obor")))
	writeFile(t, filepath.Join(f.src, "VERSION"), v+"\n")
	writeFile(t, filepath.Join(f.src, "bin", "release-url"), "file://"+f.download+"/obor-%VERSION%-%OS%-%ARCH%\n")
	// The catalog is cumulative, as `make release` leaves it: an older tree's release stays listed beside this one.
	catalog := ""
	if b, err := os.ReadFile(filepath.Join(f.src, "bin", "checksums.txt")); err == nil {
		catalog = string(b)
	}
	writeFile(t, filepath.Join(f.src, "bin", "checksums.txt"),
		catalog+fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset))
	f.Git(f.src, "add", "-A")
	f.Git(f.src, "commit", "-q", "-m", "release v"+v)
	f.Git(f.src, "tag", "v"+v)
}

// installCommand is the tree's install.sh under sh (not bash: it must be POSIX) in the base dir (outside any repo),
// with HOME and OBOR_KIT_REPO for the fixture and path as the child's PATH.
func (f *installFixture) installCommand(t *testing.T, path string, stdout, stderr *bytes.Buffer) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sh", f.script)
	cmd.Dir, cmd.Stdout, cmd.Stderr = filepath.Dir(f.bare), stdout, stderr
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k != "HOME" && k != "OBOR_KIT_REPO" && k != "PATH" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+f.home, "OBOR_KIT_REPO="+f.bare, "PATH="+path)
	return cmd
}

// install runs the tree's install.sh and returns the child's exit code, stdout and stderr.
func (f *installFixture) install(t *testing.T, path string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := f.installCommand(t, path, &stdout, &stderr)
	err := cmd.Run()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, stdout.String(), stderr.String()
}

// kitDir is the installed checkout, link the ~/.local/bin/obor symlink.
func (f *installFixture) kitDir() string { return filepath.Join(f.home, ".obor", "kit") }
func (f *installFixture) link() string   { return filepath.Join(f.home, ".local", "bin", "obor") }

// P7-1: bin/release-url points at the public repo's GitHub Releases (the placeholder here meant a fresh user's plugin
// copy, which has no dist/obor, could fetch no binary at all).
func TestReleaseURLLocation(t *testing.T) {
	t.Parallel()
	want := "https://github.com/foksa/obor-kit/releases/download/v%VERSION%/obor-%VERSION%-%OS%-%ARCH%\n"
	if got := string(treeFile(t, "bin/release-url")); got != want {
		t.Errorf("bin/release-url = %q, want %q", got, want)
	}
}

// P7-1: a fresh install clones the kit, checks out the newest release tag, links obor into ~/.local/bin and runs `obor
// version` once (the shim fetches the release binary and checks its checksum).
func TestInstallFresh(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if f.Exists(f.kitDir()) {
		t.Fatal("precondition: no kit checkout yet")
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if tag := f.Git(f.kitDir(), "describe", "--tags", "--exact-match"); tag != "v0.2.0" {
		t.Errorf("kit checkout at %q, want the newest tag v0.2.0", tag)
	}
	if target, err := os.Readlink(f.link()); err != nil || target != filepath.Join(f.kitDir(), "bin", "obor") {
		t.Errorf("~/.local/bin/obor -> %q (%v), want %q", target, err, filepath.Join(f.kitDir(), "bin", "obor"))
	}
	if !strings.Contains(stdout, "obor v0.2.0") {
		t.Errorf("`obor version` did not run the fetched v0.2.0 release:\n%s", stdout)
	}
	if !f.Exists(filepath.Join(f.home, ".obor", "bin", shimAsset("0.2.0"))) {
		t.Errorf("the v0.2.0 release binary was not fetched into ~/.obor/bin")
	}
}

// P7-1: re-running install.sh after a new tag is the upgrade: the checkout moves to it and the new release is fetched.
func TestInstallUpgrades(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	if tag := f.Git(f.kitDir(), "describe", "--tags", "--exact-match"); tag != "v0.2.0" {
		t.Fatalf("precondition: the first install is at %q, want v0.2.0", tag)
	}
	f.commitVersion(t, "0.3.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.3.0")
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("second install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if tag := f.Git(f.kitDir(), "describe", "--tags", "--exact-match"); tag != "v0.3.0" {
		t.Errorf("re-running install moved the checkout to %q, want v0.3.0", tag)
	}
	if !f.Exists(filepath.Join(f.home, ".obor", "bin", shimAsset("0.3.0"))) {
		t.Errorf("the v0.3.0 release binary was not fetched into ~/.obor/bin")
	}
}

// installVersion commits version v, pushes its tag to the fixture's bare repo and installs the kit.
func (f *installFixture) installVersion(t *testing.T, v string) {
	t.Helper()
	f.commitVersion(t, v)
	f.Git(f.src, "push", "-q", f.bare, "v"+v)
	if rc, stdout, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install v%s: exit %d\nstdout: %s\nstderr: %s", v, rc, stdout, stderr)
	}
}

// Sessions loaded from a versioned tree run that tree until they restart, so three installs in a row keep the first
// tree while it is younger than 14 days, though no link names it.
func TestInstallKeepsAYoungOldTree(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t, "0.1.0")
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	for _, v := range []string{"0.2.0", "0.3.0"} {
		f.installVersion(t, v)
	}
	if target, err := os.Readlink(f.kitDir()); err != nil || target != filepath.Join(f.home, ".obor", "kits", "v0.3.0") {
		t.Fatalf("~/.obor/kit -> %q (%v), want the v0.3.0 tree", target, err)
	}
	if fi, err := os.Stat(filepath.Join(f.home, ".obor", "kits", "v0.1.0")); err != nil || !fi.IsDir() {
		t.Errorf("the v0.1.0 tree is gone after three installs: no link names it, but it is younger than 14 days (%v)", err)
	}
}

// A tree older than 14 days goes once no link names it; the link's previous target stays whatever its age (the pair a
// rollback keeps), so a session still running that tree loses nothing.
func TestInstallPrunesTreesOlderThanFourteenDays(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t, "0.1.0")
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	first := filepath.Join(f.home, ".obor", "kits", "v0.1.0")
	if fi, err := os.Stat(first); err != nil || !fi.IsDir() {
		t.Fatalf("precondition: the v0.1.0 tree is installed (%v)", err)
	}
	older := time.Now().Add(-20 * 24 * time.Hour)
	if err := os.Chtimes(first, older, older); err != nil {
		t.Fatal(err)
	}
	// The second install's previous target is the aged v0.1.0: it stays.
	f.installVersion(t, "0.2.0")
	if fi, err := os.Stat(first); err != nil || !fi.IsDir() {
		t.Errorf("the previous target's tree is gone after the install (%v)", err)
	}
	// The third install's previous target is v0.2.0: the aged v0.1.0 goes.
	f.installVersion(t, "0.3.0")
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Errorf("the v0.1.0 tree is still there after 20 days with no link naming it: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(f.home, ".obor", "kits", "v0.2.0")); err != nil || !fi.IsDir() {
		t.Errorf("the previous target's tree v0.2.0 is gone after the install (%v)", err)
	}
}

// P7-1: a missing release file fails the install (non-zero) with the shim's fetch message: the last step is what proves
// the release exists.
func TestInstallMissingRelease(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	asset := shimAsset("0.2.0")
	if !f.Exists(filepath.Join(f.download, asset)) {
		t.Fatal("precondition: the release file exists before it is removed")
	}
	if err := os.Remove(filepath.Join(f.download, asset)); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc == 0 {
		t.Fatalf("install succeeded with no release file:\nstdout: %s\nstderr: %s", stdout, stderr)
	}
	if want := "FAIL cannot fetch " + asset; !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stderr %q; want the shim's %q", rc, stderr, want)
	}
	if strings.Contains(stdout, "obor installed:") {
		t.Errorf("the install reported a version it never fetched:\n%s", stdout)
	}
}

// TestInstallMigratesTheCheckout: a kit installed before the versioned trees (a real ~/.obor/kit checkout) upgrades to
// the link: the old tree moves beside the new one first, so the upgrade's only gap is the same one rename.
func TestInstallMigratesTheCheckout(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	// The layout the install before the versioned trees made: a real checkout at v0.1.0, its binary fetched, the link.
	if err := os.MkdirAll(filepath.Dir(f.kitDir()), 0o755); err != nil {
		t.Fatal(err)
	}
	f.Git(filepath.Dir(f.kitDir()), "clone", "-q", f.bare, f.kitDir())
	f.Git(f.kitDir(), "checkout", "-q", "--detach", "v0.1.0")
	writeExec(t, filepath.Join(f.home, ".obor", "bin", shimAsset("0.1.0")),
		readFile(t, filepath.Join(f.download, shimAsset("0.1.0"))))
	if err := os.MkdirAll(filepath.Dir(f.link()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.kitDir(), "bin", "obor"), f.link()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(f.kitDir()); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("precondition: %s is a real checkout (%v)", f.kitDir(), err)
	}

	if rc, stdout, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	fi, err := os.Lstat(f.kitDir())
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%s is not a link after the upgrade", f.kitDir())
	}
	if target, err := os.Readlink(f.kitDir()); err != nil ||
		target != filepath.Join(f.home, ".obor", "kits", "v0.2.0") {
		t.Errorf("%s -> %q (%v), want the v0.2.0 tree", f.kitDir(), target, err)
	}
	if tag := f.Git(f.kitDir(), "describe", "--tags", "--exact-match"); tag != "v0.2.0" {
		t.Errorf("the linked kit is at %q, want v0.2.0", tag)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(f.home, ".obor", "kits", "v0.1.0", "VERSION"))); got != "0.1.0" {
		t.Errorf("the old tree moved to ~/.obor/kits/v0.1.0 has VERSION %q, want 0.1.0", got)
	}
	if !f.Exists(filepath.Join(f.home, ".obor", "bin", shimAsset("0.2.0"))) {
		t.Errorf("the v0.2.0 binary was not fetched into ~/.obor/bin")
	}
}

// A stopped install between the legacy directory's move and the link puts the directory back at ~/.obor/kit, for both
// migration branches: its version's tree is free (the directory moved there), or it is already beside the new one (the
// directory moved aside until the link exists). The ln wrapper terminates the installer at the swap link that follows
// the move; the EXIT trap restores the legacy checkout.
func TestInstallMigrationRestoresTheLegacyDirectory(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		existing bool
	}{
		{"the version's tree is free", false},
		{"the version's tree is already there", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newInstallFixture(t)
			legacy := f.kitDir()
			if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
				t.Fatal(err)
			}
			f.Git(filepath.Dir(legacy), "clone", "-q", f.bare, legacy)
			f.Git(legacy, "checkout", "-q", "--detach", "v0.1.0")
			if c.existing {
				old := filepath.Join(f.home, ".obor", "kits", "v0.1.0")
				if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
					t.Fatal(err)
				}
				f.Git(filepath.Dir(old), "clone", "-q", f.bare, old)
				f.Git(old, "checkout", "-q", "--detach", "v0.1.0")
			}
			real, err := exec.LookPath("ln")
			if err != nil {
				t.Fatal(err)
			}
			wrap := testkit.Dir(t)
			writeExec(t, filepath.Join(wrap, "ln"), "#!/bin/sh\nlast=\nfor a in \"$@\"; do last=$a; done\n"+
				"case \"$last\" in\n*/.kit-link.*) kill -TERM \"$PPID\" 2> /dev/null; exit 1 ;;\nesac\n"+
				"exec \""+real+"\" \"$@\"\n")
			rc, stdout, stderr := f.install(t, wrap+string(os.PathListSeparator)+os.Getenv("PATH"))
			if rc == 0 {
				t.Fatalf("install succeeded with the migration interrupted\nstdout: %s\nstderr: %s", stdout, stderr)
			}
			fi, err := os.Lstat(legacy)
			if err != nil {
				t.Fatalf("~/.obor/kit is gone after the stopped install: %v", err)
			}
			if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				t.Errorf("~/.obor/kit is not the legacy checkout after the stopped install (mode %v)", fi.Mode())
			}
			if got := strings.TrimSpace(readFile(t, filepath.Join(legacy, "VERSION"))); got != "0.1.0" {
				t.Errorf("~/.obor/kit/VERSION = %q after the stopped install, want 0.1.0", got)
			}
			if fi, err := os.Stat(filepath.Join(legacy, "bin", "obor")); err != nil || fi.Mode().Perm()&0o111 == 0 {
				t.Errorf("~/.obor/kit/bin/obor is not executable after the stopped install: %v", err)
			}
			if c.existing {
				if left, _ := filepath.Glob(filepath.Join(f.home, ".obor", ".kit-old.*")); len(left) != 0 {
					t.Errorf("the stopped install left the directory it moved aside: %q", left)
				}
			}
		})
	}
}

// A release binary whose `obor version` is not the tag (a wrong file under the release's cache name) stops the install
// before the link moves: the message names both versions and ~/.obor/kit still points at the old tree.
func TestInstallStopsOnAVersionMismatch(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t, "0.1.0")
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install v0.1.0: exit %d\n%s", rc, stderr)
	}
	old := filepath.Join(f.home, ".obor", "kits", "v0.1.0")
	if target, err := os.Readlink(f.kitDir()); err != nil || target != old {
		t.Fatalf("precondition: ~/.obor/kit -> %q (%v), want the v0.1.0 tree", target, err)
	}
	f.commitVersionReporting(t, "0.2.0", "0.1.9")
	f.Git(f.src, "push", "-q", f.bare, "v0.2.0")
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc == 0 {
		t.Fatalf("install succeeded with a binary that reports another version:\nstdout: %s\nstderr: %s", stdout, stderr)
	}
	for _, want := range []string{"v0.2.0", "v0.1.9"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("exit %d, stderr %q; want both versions, %q missing", rc, stderr, want)
		}
	}
	if target, err := os.Readlink(f.kitDir()); err != nil || target != old {
		t.Errorf("~/.obor/kit -> %q (%v) after the stopped install, want the old tree %q", target, err, old)
	}
}

// The version refusal names the cached file it ran (a restored cache, a fork) and says to remove it and re-run; once
// removed, the re-run fetches the release over the missing file and the install finishes.
func TestInstallRefusalNamesTheCachedBinary(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t, "0.1.0")
	if rc, stdout, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install v0.1.0: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	old := filepath.Join(f.home, ".obor", "kits", "v0.1.0")
	if target, err := os.Readlink(f.kitDir()); err != nil || target != old {
		t.Fatalf("precondition: ~/.obor/kit -> %q (%v), want the v0.1.0 tree", target, err)
	}
	f.commitVersion(t, "0.2.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.2.0")
	// The upgrade's release file is right, but its cache name already holds another release's binary: the shim runs
	// the file instead of fetching over it.
	cached := filepath.Join(f.home, ".obor", "bin", shimAsset("0.2.0"))
	writeExec(t, cached, "#!/bin/sh\necho \"obor v0.1.9 (/restored/cache)\"\n")
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc == 0 {
		t.Fatalf("install succeeded with a cached binary that reports another version:\nstdout: %s\nstderr: %s", stdout, stderr)
	}
	for _, want := range []string{cached, "remove it, then re-run"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("exit %d, stderr %q; want %q", rc, stderr, want)
		}
	}
	if target, err := os.Readlink(f.kitDir()); err != nil || target != old {
		t.Errorf("~/.obor/kit -> %q (%v) after the refused install, want the v0.1.0 tree %q", target, err, old)
	}
	if err := os.Remove(cached); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr = f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("install after removing %s: exit %d\nstdout: %s\nstderr: %s", cached, rc, stdout, stderr)
	}
	if target, err := os.Readlink(f.kitDir()); err != nil ||
		target != filepath.Join(f.home, ".obor", "kits", "v0.2.0") {
		t.Errorf("~/.obor/kit -> %q (%v) after the re-run, want the v0.2.0 tree", target, err)
	}
	if !strings.Contains(stdout, "obor installed: obor v0.2.0") {
		t.Errorf("the re-run did not report the fetched v0.2.0:\n%s", stdout)
	}
}

// P7-1: the one export PATH line is printed when ~/.local/bin is not on PATH, and not when it is; nothing else touches
// the shell's rc.
func TestInstallPathLine(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	bindir := filepath.Dir(f.link())
	path := os.Getenv("PATH")
	for _, p := range filepath.SplitList(path) {
		if p == bindir {
			t.Fatalf("precondition: the temp bindir %s is not on PATH", bindir)
		}
	}
	rc, stdout, stderr := f.install(t, path)
	if rc != 0 {
		t.Fatalf("install without %s on PATH: exit %d\n%s", bindir, rc, stderr)
	}
	if want := `export PATH="` + bindir + `:$PATH"`; !strings.Contains(stdout, want) {
		t.Errorf("~/.local/bin off PATH: no %q line:\n%s", want, stdout)
	}
	rc, stdout, stderr = f.install(t, bindir+string(os.PathListSeparator)+path)
	if rc != 0 {
		t.Fatalf("install with %s on PATH: exit %d\n%s", bindir, rc, stderr)
	}
	if strings.Contains(stdout, "export PATH=") {
		t.Errorf("~/.local/bin on PATH: the install printed a PATH line:\n%s", stdout)
	}
}

// a directory (or a symlink to one) where the ~/.local/bin/obor link goes fails the install naming it, before
// `ln` could drop a link inside it, and the directory is left as it was.
func TestInstallDirectoryAtLink(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"directory", "symlink to a directory"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := newInstallFixture(t)
			target := f.link()
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			keep := target
			if kind == "directory" {
				if err := os.Mkdir(target, 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				keep = filepath.Join(f.home, "elsewhere")
				if err := os.MkdirAll(keep, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(keep, target); err != nil {
					t.Fatal(err)
				}
			}
			rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
			if rc == 0 || !strings.Contains(stderr, "FAIL") || !strings.Contains(stderr, target) {
				t.Errorf("exit %d; want non-zero and a FAIL naming %s\nstdout: %s\nstderr: %s", rc, target, stdout, stderr)
			}
			if fi, err := os.Stat(target); err != nil || !fi.IsDir() {
				t.Errorf("%s is no longer a directory: %v", target, err)
			}
			if entries, _ := os.ReadDir(keep); len(entries) != 0 {
				t.Errorf("the install put %d entries into %s", len(entries), keep)
			}
		})
	}
}

// assertFixedBinary checks ~/.obor/bin/obor for version v: the checked release itself (byte-equal to the
// fetched binary, executable, no link) on darwin, absent elsewhere. This harness has no platform override
// (no uname fake beside these tests), so the branch is the test binary's own platform: a darwin run asserts
// present, a non-darwin run asserts absent.
func assertFixedBinary(t *testing.T, f *installFixture, v string) {
	t.Helper()
	fixed := filepath.Join(f.home, ".obor", "bin", "obor")
	if runtime.GOOS != "darwin" {
		if f.Exists(fixed) {
			t.Errorf("%s exists off darwin; the fixed path is darwin only", fixed)
		}
		return
	}
	src := filepath.Join(f.home, ".obor", "bin", shimAsset(v))
	if !f.Exists(src) {
		t.Fatalf("precondition: the fetched v%s release %s is missing", v, src)
	}
	fi, err := os.Lstat(fixed)
	if err != nil {
		t.Fatalf("%s: %v; want the checked v%s release binary there", fixed, err, v)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("%s is a symlink; want the checked release binary itself", fixed)
	}
	if fi.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s is not executable (mode %v)", fixed, fi.Mode().Perm())
	}
	if got, want := readFile(t, fixed), readFile(t, src); got != want {
		t.Errorf("%s is not byte-equal to the fetched %s", fixed, src)
	}
}

// Darwin: a fresh install puts the checked release binary at ~/.obor/bin/obor, executable and byte-equal to
// the fetched release; off darwin the file stays absent.
func TestInstallPutsTheCheckedBinaryAtTheFixedPathOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	fixed := filepath.Join(f.home, ".obor", "bin", "obor")
	if f.Exists(fixed) {
		t.Fatal("precondition: no fixed binary yet")
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	assertFixedBinary(t, f, "0.2.0")
}

// Darwin: an upgrade replaces ~/.obor/bin/obor with the new checked release; off darwin it stays absent.
func TestInstallUpgradeReplacesTheFixedBinaryOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	assertFixedBinary(t, f, "0.2.0") // precondition: the old version is in place (absent off darwin)
	f.commitVersion(t, "0.3.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.3.0")
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("second install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	assertFixedBinary(t, f, "0.3.0")
}

// Darwin: a copy to the fixed binary's temp name that fails stops the install before the kit link moves:
// the installer exits 1, ~/.obor/kit still names the old tree, and no temp file is left. Off darwin the
// fixed path is never written, so the same wrapper is inert and the install succeeds onto the new tree.
func TestInstallFailedCopyLeavesTheOldKitLinkedOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	old := filepath.Join(f.home, ".obor", "kits", "v0.2.0")
	if target, err := os.Readlink(f.kitDir()); err != nil || target != old {
		t.Fatalf("precondition: ~/.obor/kit -> %q (%v), want the v0.2.0 tree", target, err)
	}
	assertFixedBinary(t, f, "0.2.0") // precondition: the old version is in place (absent off darwin)
	f.commitVersion(t, "0.3.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.3.0")
	real, err := exec.LookPath("cp")
	if err != nil {
		t.Fatal(err)
	}
	wrap := testkit.Dir(t)
	writeExec(t, filepath.Join(wrap, "cp"), "#!/bin/sh\nlast=\nfor a in \"$@\"; do last=$a; done\n"+
		"case \"$last\" in\n*/.obor/bin/.obor.*) printf 'partial\\n' > \"$last\"; exit 1 ;;\nesac\n"+
		"exec \""+real+"\" \"$@\"\n")
	rc, stdout, stderr := f.install(t, wrap+string(os.PathListSeparator)+os.Getenv("PATH"))
	if runtime.GOOS != "darwin" {
		if rc != 0 {
			t.Fatalf("install off darwin: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
		}
		if target, err := os.Readlink(f.kitDir()); err != nil ||
			target != filepath.Join(f.home, ".obor", "kits", "v0.3.0") {
			t.Errorf("~/.obor/kit -> %q (%v) after the install off darwin, want the v0.3.0 tree", target, err)
		}
		return
	}
	if rc != 1 {
		t.Fatalf("install with a failing copy: exit %d, want 1\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if target, err := os.Readlink(f.kitDir()); err != nil || target != old {
		t.Errorf("~/.obor/kit -> %q (%v) after the failed copy, want the old tree %q", target, err, old)
	}
	if left, _ := filepath.Glob(filepath.Join(f.home, ".obor", "bin", ".obor.*")); len(left) != 0 {
		t.Errorf("the failed copy left temp files behind: %q", left)
	}
	assertFixedBinary(t, f, "0.2.0")
}

// Darwin: a release without `from` is not put at ~/.obor/bin/obor; the install goes on and says launchd keeps
// the shim form. Off darwin the fixed path is never written, so only the install's success is asserted there.
func TestInstallReleaseWithoutFromLeavesNoFixedBinary(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	f.commitVersionWithoutFrom(t, "0.1.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	fixed := filepath.Join(f.home, ".obor", "bin", "obor")
	if f.Exists(fixed) {
		t.Fatal("precondition: no fixed binary yet")
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if tag := f.Git(f.kitDir(), "describe", "--tags", "--exact-match"); tag != "v0.1.0" {
		t.Errorf("kit checkout at %q, want the no-from release v0.1.0", tag)
	}
	if f.Exists(fixed) {
		t.Errorf("%s exists after installing a release without `from`", fixed)
	}
	if runtime.GOOS == "darwin" && !strings.Contains(stdout, "launchd keeps the shim form") {
		t.Errorf("install of a release without `from` printed no shim-form line:\n%s", stdout)
	}
}

// Darwin: installing a release without `from` over one with it removes the fixed binary a newer install left
// there, so a plist never starts `~/.obor/bin/obor from <kit>` on a release that exits on `from`; off darwin
// the fixed path stays absent throughout.
func TestInstallReleaseWithoutFromRemovesAnExistingFixedBinary(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	assertFixedBinary(t, f, "0.2.0") // precondition: the fixed binary is in place (absent off darwin)
	fixed := filepath.Join(f.home, ".obor", "bin", "obor")
	if runtime.GOOS == "darwin" && !f.Exists(fixed) {
		t.Fatal("precondition: the fixed binary from the first install is missing")
	}
	f.commitVersionWithoutFrom(t, "0.3.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.3.0")
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("second install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if tag := f.Git(f.kitDir(), "describe", "--tags", "--exact-match"); tag != "v0.3.0" {
		t.Errorf("kit checkout at %q, want the no-from release v0.3.0", tag)
	}
	if f.Exists(fixed) {
		t.Errorf("%s still exists after installing a release without `from` over one with it", fixed)
	}
	if runtime.GOOS == "darwin" && !strings.Contains(stdout, "launchd keeps the shim form") {
		t.Errorf("install of a release without `from` printed no shim-form line:\n%s", stdout)
	}
}
