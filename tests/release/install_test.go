//go:build release

package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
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
	lsregister, lslog                 string
	xdgData                           string // the XDG_DATA_HOME the install runs with ("" : unset)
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
	// The lsregister stub every install runs with (OBOR_LSREGISTER): a test never registers an app on the Mac it
	// runs on, and the stub's log is what the app tests assert registration by.
	stubdir := testkit.Dir(t)
	f.lsregister = filepath.Join(stubdir, "lsregister")
	f.lslog = filepath.Join(stubdir, "lsregister.log")
	writeExec(t, f.lsregister, "#!/bin/sh\necho \"$@\" >> \""+f.lslog+"\"\n")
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

// commitVersionWithApp is commitVersion for a tree holding the thin app (macos/obor.app) with marker as its
// distinguishing content, sealed (its _CodeSignature/CodeResources present) when sealed.
func (f *installFixture) commitVersionWithApp(t *testing.T, v, marker string, sealed bool) {
	t.Helper()
	f.commitVersionApp(t, v, v, true, true, sealed, marker)
}

// commitVersionWithoutFromWithApp is commitVersionWithoutFrom for a tree holding a sealed thin app with marker.
func (f *installFixture) commitVersionWithoutFromWithApp(t *testing.T, v, marker string) {
	t.Helper()
	f.commitVersionApp(t, v, v, false, true, true, marker)
}

// appInfoPlist is a thin app's Info.plist carrying the bundle identifier id.
func appInfoPlist(id string) string {
	return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\">\n<dict>\n" +
		"\t<key>CFBundleIdentifier</key>\n\t<string>" + id + "</string>\n</dict>\n</plist>\n"
}

// commitVersionFake writes the fake release for v: `version` reports reported, and `from` answers with its usage
// line (exit 2, as a release that knows it does with no args) when knowsFrom, else as an unknown subcommand.
func (f *installFixture) commitVersionFake(t *testing.T, v, reported string, knowsFrom bool) {
	t.Helper()
	f.commitVersionApp(t, v, reported, knowsFrom, false, false, "")
}

// commitVersionApp is commitVersionFake with, when withApp, the thin app in the tree: its Info.plist (obor's
// identifier), its stub executable and a marker file holding marker, and its sealed mark when sealed.
func (f *installFixture) commitVersionApp(t *testing.T, v, reported string, knowsFrom, withApp, sealed bool, marker string) {
	t.Helper()
	fromLine := "from) echo \"obor: unknown subcommand: from\" >&2; exit 2 ;;\n"
	if knowsFrom {
		fromLine = "from) echo \"usage: obor from <kit> <args...>\" >&2; exit 2 ;;\n"
	}
	// Every platform's asset, so a test that stubs the installer's uname onto another platform (the linux
	// launcher tests) fetches the same fake release there: the runtime platform's asset plus the four
	// release platforms, one checksum line each below.
	var catalogLines string
	seen := map[string]bool{}
	for _, asset := range []string{shimAsset(v), "obor-" + v + "-darwin-amd64", "obor-" + v + "-darwin-arm64", "obor-" + v + "-linux-amd64", "obor-" + v + "-linux-arm64"} {
		if seen[asset] {
			continue
		}
		seen[asset] = true
		bin := filepath.Join(f.download, asset)
		writeExec(t, bin, "#!/bin/bash\ncase \"$1\" in\n"+
			"version) echo \"obor v"+reported+" (/releases/"+asset+")\" ;;\n"+
			fromLine+
			"*) echo \"release binary $*\" ;;\nesac\n")
		sum := sha256.Sum256([]byte(readFile(t, bin)))
		catalogLines += fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset)
	}
	writeExec(t, filepath.Join(f.src, "bin", "obor"), string(treeFile(t, "bin/obor")))
	writeFile(t, filepath.Join(f.src, "VERSION"), v+"\n")
	writeFile(t, filepath.Join(f.src, "bin", "release-url"), "file://"+f.download+"/obor-%VERSION%-%OS%-%ARCH%\n")
	// The catalog is cumulative, as `make release` leaves it: an older tree's release stays listed beside this one.
	catalog := ""
	if b, err := os.ReadFile(filepath.Join(f.src, "bin", "checksums.txt")); err == nil {
		catalog = string(b)
	}
	writeFile(t, filepath.Join(f.src, "bin", "checksums.txt"), catalog+catalogLines)
	if withApp {
		app := filepath.Join(f.src, "macos", "obor.app")
		writeFile(t, filepath.Join(app, "Contents", "Info.plist"), appInfoPlist("dev.foksa.obor.app"))
		writeFile(t, filepath.Join(app, "Contents", "Resources", "marker"), marker+"\n")
		writeExec(t, filepath.Join(app, "Contents", "MacOS", "obor-app"), "#!/bin/sh\nexit 0\n")
		if sealed {
			writeFile(t, filepath.Join(app, "Contents", "_CodeSignature", "CodeResources"), "sealed "+marker+"\n")
		}
	}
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
		if k != "HOME" && k != "OBOR_KIT_REPO" && k != "OBOR_LSREGISTER" && k != "PATH" && k != "XDG_DATA_HOME" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+f.home, "OBOR_KIT_REPO="+f.bare, "OBOR_LSREGISTER="+f.lsregister, "PATH="+path)
	if f.xdgData != "" {
		cmd.Env = append(cmd.Env, "XDG_DATA_HOME="+f.xdgData)
	}
	return cmd
}

// appDest is ~/Applications/obor.app in the fixture's temp HOME.
func (f *installFixture) appDest() string { return filepath.Join(f.home, "Applications", "obor.app") }

// lsregisterCalls is the lsregister stub's log lines: each registration's arguments.
func (f *installFixture) lsregisterCalls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(f.lslog)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			calls = append(calls, line)
		}
	}
	return calls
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
// fetched binary, executable, no link) on darwin (launchd's relay) and on linux (the launcher entry's
// program), absent elsewhere. The branch is the test binary's own platform (these runs use the real uname):
// a darwin or linux run asserts present, another platform run asserts absent.
func assertFixedBinary(t *testing.T, f *installFixture, v string) {
	t.Helper()
	fixed := filepath.Join(f.home, ".obor", "bin", "obor")
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if f.Exists(fixed) {
			t.Errorf("%s exists off darwin and linux; the fixed path is darwin and linux only", fixed)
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

// Darwin and linux: a copy to the fixed binary's temp name that fails stops the install before the kit link
// moves: the installer exits 1, ~/.obor/kit still names the old tree, and no temp file is left. Off darwin
// and linux the fixed path is never written, so the same wrapper is inert and the install succeeds onto the
// new tree.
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
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if rc != 0 {
			t.Fatalf("install off darwin and linux: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
		}
		if target, err := os.Readlink(f.kitDir()); err != nil ||
			target != filepath.Join(f.home, ".obor", "kits", "v0.3.0") {
			t.Errorf("~/.obor/kit -> %q (%v) after the install off darwin and linux, want the v0.3.0 tree", target, err)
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
// the shim form. Off darwin the absence is not asserted (on linux the launcher's copy is made whatever
// `from` says), so only the install's success is asserted there.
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
	if runtime.GOOS == "darwin" && f.Exists(fixed) {
		t.Errorf("%s exists after installing a release without `from`", fixed)
	}
	if runtime.GOOS == "darwin" && !strings.Contains(stdout, "launchd keeps the shim form") {
		t.Errorf("install of a release without `from` printed no shim-form line:\n%s", stdout)
	}
}

// Darwin: installing a release without `from` over one with it removes the fixed binary a newer install left
// there, so a plist never starts `~/.obor/bin/obor from <kit>` on a release that exits on `from`; off darwin
// the removal is not asserted (on linux the fixed path holds the launcher's binary throughout).
func TestInstallReleaseWithoutFromRemovesAnExistingFixedBinary(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	assertFixedBinary(t, f, "0.2.0") // precondition: the fixed binary is in place (absent off darwin and linux)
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
	if runtime.GOOS == "darwin" && f.Exists(fixed) {
		t.Errorf("%s still exists after installing a release without `from` over one with it", fixed)
	}
	if runtime.GOOS == "darwin" && !strings.Contains(stdout, "launchd keeps the shim form") {
		t.Errorf("install of a release without `from` printed no shim-form line:\n%s", stdout)
	}
}

// Darwin: a fresh install of a release that knows `from` whose tree holds a sealed app copies the app to
// ~/Applications/obor.app and registers it (lsregister -f, through the stub); off darwin no app is installed
// and the stub is never called.
func TestInstallCopiesTheSealedAppOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	f.commitVersionWithApp(t, "0.1.0", "one", true)
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	dest := f.appDest()
	if f.Exists(dest) {
		t.Fatal("precondition: no app installed yet")
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if runtime.GOOS != "darwin" {
		if f.Exists(dest) {
			t.Errorf("%s exists off darwin; the app step is darwin only", dest)
		}
		if calls := f.lsregisterCalls(t); len(calls) != 0 {
			t.Errorf("lsregister called off darwin: %q", calls)
		}
		return
	}
	if got := readFile(t, filepath.Join(dest, "Contents", "Resources", "marker")); got != "one\n" {
		t.Errorf("the installed app's marker = %q, want the tree's %q", got, "one\n")
	}
	if !strings.Contains(readFile(t, filepath.Join(dest, "Contents", "Info.plist")), "dev.foksa.obor.app") {
		t.Errorf("the installed app's Info.plist does not carry obor's bundle identifier")
	}
	if !f.Exists(filepath.Join(dest, "Contents", "_CodeSignature", "CodeResources")) {
		t.Errorf("the installed app is not sealed")
	}
	if calls := f.lsregisterCalls(t); len(calls) != 1 || calls[0] != "-f "+dest {
		t.Errorf("lsregister calls = %q, want one registration of %s", calls, dest)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), ".obor.app.*")); len(left) != 0 {
		t.Errorf("the install left app temp copies behind: %q", left)
	}
}

// Darwin: re-running the install with the same app already in ~/Applications leaves it untouched: same mtime
// and no further registration. Off darwin no app is ever installed.
func TestInstallLeavesTheSameAppUntouchedOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	f.commitVersionWithApp(t, "0.1.0", "one", true)
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	dest := f.appDest()
	if rc, stdout, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if runtime.GOOS != "darwin" {
		if f.Exists(dest) {
			t.Errorf("%s exists off darwin; the app step is darwin only", dest)
		}
		return
	}
	marker := filepath.Join(dest, "Contents", "Resources", "marker")
	fi, err := os.Stat(marker)
	if err != nil {
		t.Fatalf("precondition: the installed app's marker (%v)", err)
	}
	if calls := f.lsregisterCalls(t); len(calls) != 1 {
		t.Fatalf("precondition: %d registrations, want the first install's one", len(calls))
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("second install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	after, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(fi.ModTime()) {
		t.Errorf("the same app was touched: its marker's mtime %v, want %v", after.ModTime(), fi.ModTime())
	}
	if calls := f.lsregisterCalls(t); len(calls) != 1 {
		t.Errorf("lsregister calls = %q after re-running with the same app, want still one", calls)
	}
}

// Darwin: an upgrade whose tree's sealed app differs from ~/Applications/obor.app replaces the installed app
// with the tree's and registers it again. Off darwin no app is ever installed.
func TestInstallReplacesADifferentAppOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	f.commitVersionWithApp(t, "0.1.0", "one", true)
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	dest := f.appDest()
	if rc, stdout, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if runtime.GOOS != "darwin" {
		if f.Exists(dest) {
			t.Errorf("%s exists off darwin; the app step is darwin only", dest)
		}
		return
	}
	marker := filepath.Join(dest, "Contents", "Resources", "marker")
	if got := readFile(t, marker); got != "one\n" {
		t.Fatalf("precondition: the installed app's marker = %q, want %q", got, "one\n")
	}
	f.commitVersionWithApp(t, "0.2.0", "two", true)
	f.Git(f.src, "push", "-q", f.bare, "v0.2.0")
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if rc != 0 {
		t.Fatalf("second install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if got := readFile(t, marker); got != "two\n" {
		t.Errorf("the installed app's marker = %q after the upgrade, want the new tree's %q", got, "two\n")
	}
	if calls := f.lsregisterCalls(t); len(calls) != 2 || calls[1] != "-f "+dest {
		t.Errorf("lsregister calls = %q, want the replacement registered too", calls)
	}
}

// Darwin: the app step's gate: an unsealed tree, and a sealed tree whose release does not know `from`, install
// no app and never register one (the install itself goes on).
func TestInstallAppGateNeedsFromAndASealedAppOnDarwin(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		commit func(t *testing.T, f *installFixture)
	}{
		{"unsealed tree", func(t *testing.T, f *installFixture) { f.commitVersionWithApp(t, "0.1.0", "one", false) }},
		{"no from", func(t *testing.T, f *installFixture) { f.commitVersionWithoutFromWithApp(t, "0.1.0", "one") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newInstallFixtureVersions(t)
			c.commit(t, f)
			f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
			dest := f.appDest()
			if f.Exists(dest) {
				t.Fatal("precondition: no app installed yet")
			}
			rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
			if rc != 0 {
				t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
			}
			if f.Exists(dest) {
				t.Errorf("%s exists; the app step needs `from` and a sealed app", dest)
			}
			if calls := f.lsregisterCalls(t); len(calls) != 0 {
				t.Errorf("lsregister calls = %q, want none", calls)
			}
		})
	}
}

// Darwin: another vendor's ~/Applications/obor.app (no obor bundle identifier in its Info.plist) stops the
// install before the kit link moves: exit 1, a FAIL naming it, the link unchanged and the foreign app as it
// was. Off darwin the app step never runs: the install goes on and the foreign app is untouched.
func TestInstallRefusesAForeignAppOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	f.commitVersionWithApp(t, "0.1.0", "one", true)
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	dest := f.appDest()
	writeFile(t, filepath.Join(dest, "Contents", "Info.plist"), appInfoPlist("com.example.other"))
	writeFile(t, filepath.Join(dest, "Contents", "Resources", "marker"), "foreign\n")
	writeExec(t, filepath.Join(dest, "Contents", "MacOS", "obor-app"), "#!/bin/sh\nexit 0\n")
	if !f.Exists(dest) || f.Exists(f.kitDir()) {
		t.Fatal("precondition: a foreign app is installed and no kit link yet")
	}
	rc, stdout, stderr := f.install(t, os.Getenv("PATH"))
	if runtime.GOOS != "darwin" {
		if rc != 0 {
			t.Fatalf("install off darwin: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
		}
		if got := readFile(t, filepath.Join(dest, "Contents", "Resources", "marker")); got != "foreign\n" {
			t.Errorf("the foreign app's marker = %q off darwin, want it untouched", got)
		}
		if calls := f.lsregisterCalls(t); len(calls) != 0 {
			t.Errorf("lsregister calls = %q off darwin, want none", calls)
		}
		return
	}
	if rc != 1 {
		t.Fatalf("install with a foreign app: exit %d, want 1\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	for _, want := range []string{dest, "is not obor's: move it away, then re-run"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("exit %d, stderr %q; want %q", rc, stderr, want)
		}
	}
	if f.Exists(f.kitDir()) {
		t.Errorf("the kit link moved to %s despite the foreign app", f.kitDir())
	}
	if got := readFile(t, filepath.Join(dest, "Contents", "Resources", "marker")); got != "foreign\n" {
		t.Errorf("the foreign app's marker = %q, want it untouched", got)
	}
	if calls := f.lsregisterCalls(t); len(calls) != 0 {
		t.Errorf("lsregister calls = %q, want none", calls)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), ".obor.app.*")); len(left) != 0 {
		t.Errorf("the refused install left app temp copies behind: %q", left)
	}
}

// unameStub is a PATH whose uname answers sys for -s and mach for -m (the real uname otherwise): the
// installer and the kit shim it runs branch on uname, so a test on any host runs the install as that
// platform. The returned PATH has the stub dir first.
func unameStub(t *testing.T, sys, mach string) string {
	t.Helper()
	real, err := exec.LookPath("uname")
	if err != nil {
		t.Fatal(err)
	}
	dir := testkit.Dir(t)
	writeExec(t, filepath.Join(dir, "uname"),
		"#!/bin/sh\ncase \"${1:-}\" in\n"+
			"-s) echo "+sys+" ;;\n"+
			"-m) echo "+mach+" ;;\n"+
			"*) exec \""+real+"\" \"$@\" ;;\n"+
			"esac\n")
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// addLinuxIcons copies the tree's linux icons (linux/icons) into the fixture source, so the version
// committed next carries them as a release tree does.
func addLinuxIcons(t *testing.T, f *installFixture) {
	t.Helper()
	root := treePath(t, "linux/icons")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		writeFile(t, filepath.Join(f.src, "linux", "icons", rel), string(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// pngSize is path's PNG dimensions, from its IHDR.
func pngSize(t *testing.T, path string) (int, int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 24 || string(b[:4]) != "\x89PNG" {
		t.Fatalf("%s does not start with the PNG magic", path)
	}
	return int(binary.BigEndian.Uint32(b[16:20])), int(binary.BigEndian.Uint32(b[20:24]))
}

// Linux: a fresh install writes the launcher entry and the icons under the XDG data home (a custom one
// here), puts the checked release at the fixed path the entry runs, and re-running the install writes the
// same entry again.
func TestInstallWritesTheLinuxLauncherEntryAndIcons(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	addLinuxIcons(t, f)
	f.commitVersion(t, "0.1.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	f.xdgData = filepath.Join(f.home, "xdg-data")
	path := unameStub(t, "Linux", "x86_64")
	dest := filepath.Join(f.xdgData, "applications", "dev.foksa.obor.desktop")
	if f.Exists(dest) {
		t.Fatal("precondition: no desktop entry yet")
	}
	rc, stdout, stderr := f.install(t, path)
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	wantDesktop := "# Written by obor: its install rewrites this file.\n[Desktop Entry]\nName=obor\n" +
		"Exec=" + filepath.Join(f.home, ".obor", "bin", "obor") + " from " + filepath.Join(f.home, ".obor", "kit") + " web open\n" +
		"Icon=dev.foksa.obor\nType=Application\nCategories=Development;\nStartupNotify=false\n"
	if got := readFile(t, dest); got != wantDesktop {
		t.Errorf("desktop entry = %q, want %q", got, wantDesktop)
	}
	if desktop := readFile(t, dest); !strings.Contains(desktop, " from "+filepath.Join(f.home, ".obor", "kit")+" web open") {
		t.Errorf("the desktop entry's Exec carries no from <kit> relay:\n%s", desktop)
	}
	for _, size := range []int{48, 128, 256, 512} {
		icon := filepath.Join(f.xdgData, "icons", "hicolor", fmt.Sprint(size), "apps", "dev.foksa.obor.png")
		if w, h := pngSize(t, icon); w != size || h != size {
			t.Errorf("%s is %dx%d, want %dx%d", icon, w, h, size, size)
		}
		want := string(treeFile(t, filepath.Join("linux", "icons", "hicolor", fmt.Sprint(size), "apps", "dev.foksa.obor.png")))
		if got := readFile(t, icon); got != want {
			t.Errorf("%s differs from the tree's icon of that size", icon)
		}
	}
	fixed := filepath.Join(f.home, ".obor", "bin", "obor")
	srcbin := filepath.Join(f.home, ".obor", "bin", "obor-0.1.0-linux-amd64")
	if !f.Exists(srcbin) {
		t.Fatalf("precondition: the fetched linux release %s is missing", srcbin)
	}
	if got, want := readFile(t, fixed), readFile(t, srcbin); got != want {
		t.Errorf("%s is not byte-equal to the fetched %s the launcher entry runs", fixed, srcbin)
	}
	if fi, err := os.Stat(fixed); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s is not executable (mode %v, %v)", fixed, fi.Mode().Perm(), err)
	}
	if f.Exists(filepath.Join(f.home, ".local", "share", "applications", "dev.foksa.obor.desktop")) {
		t.Errorf("a desktop entry was written under the default data home despite XDG_DATA_HOME")
	}
	rc, stdout, stderr = f.install(t, path)
	if rc != 0 {
		t.Fatalf("second install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if got := readFile(t, dest); got != wantDesktop {
		t.Errorf("desktop entry after re-running the install = %q, want %q", got, wantDesktop)
	}
}

// Linux: a desktop entry that is not obor's at the launcher's path (under the default data home here) is
// left alone with one line naming it, the install goes on, and the icons still install.
func TestInstallLeavesAForeignDesktopEntryAloneOnLinux(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	addLinuxIcons(t, f)
	f.commitVersion(t, "0.1.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	dest := filepath.Join(f.home, ".local", "share", "applications", "dev.foksa.obor.desktop")
	foreign := "[Desktop Entry]\nName=other\nExec=/bin/true\nIcon=other\nType=Application\n"
	writeFile(t, dest, foreign)
	rc, stdout, stderr := f.install(t, unameStub(t, "Linux", "x86_64"))
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if got := readFile(t, dest); got != foreign {
		t.Errorf("the foreign desktop entry = %q, want it untouched %q", got, foreign)
	}
	if n := strings.Count(stdout+stderr, dest); n != 1 {
		t.Errorf("the install named %s %d times, want one line:\nstdout: %s\nstderr: %s", dest, n, stdout, stderr)
	}
	icon := filepath.Join(f.home, ".local", "share", "icons", "hicolor", "512", "apps", "dev.foksa.obor.png")
	if !f.Exists(icon) {
		t.Errorf("icon %s was not installed beside the foreign entry", icon)
	}
}

// Darwin (the uname stubbed, on any host): an install writes no desktop entry and no icons, though the
// tree it installs holds the linux icons.
func TestInstallWritesNoDesktopEntryOnDarwin(t *testing.T) {
	t.Parallel()
	f := newInstallFixtureVersions(t)
	addLinuxIcons(t, f)
	f.commitVersion(t, "0.1.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.1.0")
	rc, stdout, stderr := f.install(t, unameStub(t, "Darwin", "x86_64"))
	if rc != 0 {
		t.Fatalf("install: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	for _, p := range []string{
		filepath.Join(f.home, ".local", "share", "applications", "dev.foksa.obor.desktop"),
		filepath.Join(f.home, ".local", "share", "icons", "hicolor", "512", "apps", "dev.foksa.obor.png"),
	} {
		if f.Exists(p) {
			t.Errorf("%s was written on darwin", p)
		}
	}
}
