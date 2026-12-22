//go:build integration

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"obor/internal/testkit"
)

// Tests for bin/obor, the kit's one bash file: self-hosting (inside an obor checkout, main or lane
// worktree, `obor` runs the MAIN checkout's bin/obor; elsewhere the installed ("stable") copy runs) and finding the Go
// binary (dev build, installed release, fetch + checksum; a hook checks `has` first). Every fixture kit carries its
// own VERSION (shimVersion), so the tests pass with any VERSION in the tree. A fake dist/obor marks which root ran.

// shimVersion is the VERSION of every fixture kit.
const shimVersion = "1.2.3-dev"

// shimAsset is the release asset name of version v on this platform (bin/obor's uname mapping is Go's GOOS/GOARCH).
func shimAsset(v string) string { return "obor-" + v + "-" + runtime.GOOS + "-" + runtime.GOARCH }

// treeFile is a file of the kit checkout these tests run in.
func treeFile(t *testing.T, rel string) []byte {
	t.Helper()
	return []byte(readFile(t, filepath.Join("..", "..", rel)))
}

func writeExec(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// marker is a dev binary that prints "ran: <label> root=… hosted=…".
func marker(t *testing.T, path, label string) {
	writeExec(t, path, "#!/bin/bash\necho \"ran: "+label+" root=$OBOR_PLUGIN_ROOT hosted=${OBOR_SELF_HOSTED:-}\"\n")
}

// fakeGo is a Go binary that prints its argv, OBOR_VERSION_SOURCE and OBOR_PLUGIN_ROOT.
func fakeGo(t *testing.T, path string) {
	writeExec(t, path, `#!/bin/bash
printf 'argv:'
for arg in "$@"; do printf ' <%s>' "$arg"; done
printf ' source=%s root=%s\n' "${OBOR_VERSION_SOURCE:-}" "${OBOR_PLUGIN_ROOT:-}"
`)
	warmScript(t, path)
}

// staleGo is built without `has`: it knows only `hook noop`, anything else is usage + exit 2.
func staleGo(t *testing.T, path string) {
	writeExec(t, path, "#!/bin/bash\n[ \"$1 $2\" = \"hook noop\" ] && exit 0\necho \"usage: obor hook noop\" >&2\nexit 2\n")
	warmScript(t, path)
}

// hang is how long hangGo's `has` sleeps: past the shim's bound (hookTimeoutEnv), so a shim that waited it out would
// run the dev build's hook instead of the release.
const hang = 3 * time.Second

// hangGo logs its argv to <dir>/stub.log; its `has` never returns (it writes its pid to <dir>/stub.pids, then execs
// sleep for hang: no child).
func hangGo(t *testing.T, path, dir string) {
	writeExec(t, path, fmt.Sprintf("#!/bin/bash\necho \"$*\" >> %q\n"+
		"[ \"$1\" = has ] && { echo \"$$\" > %q; exec sleep %d; }\necho \"ran: hang $*\"\n",
		filepath.Join(dir, "stub.log"), filepath.Join(dir, "stub.pids"), int(hang.Seconds())))
	warmScript(t, path)
	writeFile(t, filepath.Join(dir, "stub.log"), "") // the warm-up's line, not the hook's
}

// kit is a plugin root at dir: the tree's bin/obor, VERSION shimVersion, a release URL that never reaches the
// network, no checksums, a marker dist/obor labelled label, and a plugin.json named obor.
func kit(t *testing.T, dir, label string) {
	t.Helper()
	writeExec(t, filepath.Join(dir, "bin", "obor"), string(treeFile(t, "bin/obor")))
	for path, text := range map[string]string{
		"bin/release-url":            "file://" + dir + "/no-such-release-%VERSION%\n",
		"bin/checksums.txt":          "",
		"VERSION":                    shimVersion + "\n",
		".claude-plugin/plugin.json": `{"name":"obor","version":"0.0.0"}` + "\n",
	} {
		writeFile(t, filepath.Join(dir, path), text)
	}
	marker(t, filepath.Join(dir, "dist", "obor"), label)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// plainMakeEnv is the test process's environment without the make variables an enclosing make exports into every
// recipe: the gate run as `MAKEFLAGS=' V=0.17.2' make check` (or a test inside `make release V=…`) would otherwise put
// a test's own `make release` on the V= path.
func plainMakeEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "MAKEFLAGS", "MFLAGS", "MAKELEVEL", "V", "DRY":
			continue
		}
		env = append(env, kv)
	}
	return env
}

// shimFixture: a stable kit at <Base>/stable; an obor checkout at Root (kit committed, marker "main") with lane L-01
// (its own uncommitted marker "lane"); a plain repo at <Base>/other; HOME at <Base>/home.
type shimFixture struct {
	*testkit.Project
	stable, lane, other, home string
}

func newShimFixture(t *testing.T) *shimFixture {
	t.Helper()
	p := testkit.New(t)
	f := &shimFixture{Project: p, stable: filepath.Join(p.Base, "stable"), other: filepath.Join(p.Base, "other"),
		home: filepath.Join(p.Base, "home")}
	kit(t, f.stable, "stable")
	p.Prepare("shim plugin", func() {
		kit(t, p.Root, "main")
		p.Git(p.Root, "add", "-A")
		p.Git(p.Root, "commit", "-q", "-m", "plugin")
	})
	f.lane = p.Lane("L-01", "task/T-1")
	p.Prepare("shim lane marker", func() {
		marker(t, filepath.Join(f.lane, "dist", "obor"), "lane")
	})
	emptyRepo(t, f.other)
	return f
}

// otherRepo is the empty repository newShimFixture copies to its other repo, built once per test binary.
var otherRepo struct {
	once sync.Once
	dir  string
	err  error
}

// emptyRepo makes dir an empty git repository (branch main), copying the one git init built once per test binary.
func emptyRepo(t *testing.T, dir string) {
	t.Helper()
	otherRepo.once.Do(func() {
		otherRepo.dir, otherRepo.err = os.MkdirTemp("", "obor-other")
		if otherRepo.err != nil {
			return
		}
		if out, err := exec.Command("git", "-C", otherRepo.dir, "-c", "init.defaultBranch=main", "init", "-q").CombinedOutput(); err != nil {
			otherRepo.err = fmt.Errorf("git init %s: %v\n%s", otherRepo.dir, err, out)
			os.RemoveAll(otherRepo.dir)
			return
		}
		d := otherRepo.dir
		afterAll(func() { os.RemoveAll(d) })
	})
	if otherRepo.err != nil {
		t.Fatal(otherRepo.err)
	}
	if out, err := exec.Command("cp", "-Rp", otherRepo.dir, dir).CombinedOutput(); err != nil {
		t.Fatalf("copy the empty repo to %s: %v\n%s", dir, err, out)
	}
}

// newKitFixture is a shimFixture with no git: the stable kit and the kit at Root (marker "main"), HOME at <Base>/home.
// For the shim's runs that never ask git (OBOR_NO_SELF_HOST=1 in Root: which binary runs, the fetch, the hook's hint);
// self-hosting, lanes and other repos are newShimFixture's.
func newKitFixture(t *testing.T) *shimFixture {
	t.Helper()
	p := testkit.NewDir(t)
	f := &shimFixture{Project: p, stable: filepath.Join(p.Base, "stable"), home: filepath.Join(p.Base, "home")}
	kit(t, f.stable, "stable")
	kit(t, p.Root, "main")
	return f
}

// shim runs bash <script> args… in dir with stdin /dev/null, HOME = f.home, and env added: exit code, stdout, stderr.
func (f *shimFixture) shim(t *testing.T, dir string, env []string, script string, args ...string) (int, string, string) {
	t.Helper()
	return f.shimStdin(t, dir, env, "", script, args...)
}

// shimStdin is shim with stdin ("" is /dev/null).
func (f *shimFixture) shimStdin(t *testing.T, dir string, env []string, stdin, script string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Env = append(append(os.Environ(), "HOME="+f.home), env...)
	err := cmd.Run()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, stdout.String(), stderr.String()
}

var noSelfHost = []string{"OBOR_NO_SELF_HOST=1"}

func TestShimDispatchAndUsage(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	obor := filepath.Join(f.stable, "bin", "obor")
	for _, c := range []struct {
		args []string
		rc   int
		err  []string
		out  []string
	}{
		// any well-formed subcommand reaches the binary, which refuses an unknown one (TestExitCodes)
		{[]string{"no-such-sub"}, 0, nil, []string{"ran: stable"}},
		{nil, 2, []string{"usage: obor"}, nil},
		{[]string{"../lib/obor"}, 2, []string{"usage: obor"}, nil},
		{[]string{"help"}, 0, nil, []string{"plugin root: " + f.stable + "\n", "ran: stable"}},
		{[]string{"--version"}, 0, nil, []string{"ran: stable"}},
	} {
		rc, stdout, stderr := f.shim(t, f.Base, nil, obor, c.args...)
		ok := rc == c.rc && (c.out != nil || stdout == "")
		for _, s := range c.err {
			ok = ok && strings.Contains(stderr, s)
		}
		for _, s := range c.out {
			ok = ok && strings.Contains(stdout, s)
		}
		if !ok {
			t.Errorf("obor %v: exit %d, stdout %q, stderr %q; want %d, stderr %q, stdout %q", c.args, rc, stdout, stderr,
				c.rc, c.err, c.out)
		}
	}
	// via a symlink on PATH, from an unrelated directory
	bin, x := filepath.Join(f.Base, "bin"), filepath.Join(f.Base, "x")
	for _, d := range []string{bin, x} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(obor, filepath.Join(bin, "obor")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", "obor help")
	cmd.Dir, cmd.Env = x, append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), "ran: stable") ||
		!strings.Contains(string(out), "plugin root: "+f.stable) {
		t.Errorf("obor help via a symlink on PATH: %v\n%s", err, out)
	}
}

// The shim passes `serve` to the binary. The stub dist/obor argv-echoes and fails as the real one does with no app
// running; the real serve's own output is covered by serve_test.go's tests.
func TestShimServeReachesBinary(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	writeExec(t, filepath.Join(f.Root, "dist", "obor"), `#!/bin/bash
printf 'argv:'
for arg in "$@"; do printf ' <%s>' "$arg"; done
printf '\n'
echo 'FAIL obor serve is not running' >&2
exit 1
`)
	rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, filepath.Join(f.Root, "bin", "obor"), "serve", "dump")
	if want := "argv: <serve> <dump>\n"; rc != 1 || stdout != want || strings.Contains(stderr, "unknown subcommand") ||
		!strings.Contains(stderr, "not running") {
		t.Errorf("obor serve dump: exit %d, stdout %q, stderr %q; want exit 1, %q and the binary's own not-running failure",
			rc, stdout, stderr, want)
	}
}

// self-host: a lane's bin/obor runs main's build; OBOR_NO_SELF_HOST opts out without a loop; it needs the obor manifest
func TestShimSelfHost(t *testing.T) {
	t.Parallel()
	f := newShimFixture(t)
	stable, own := filepath.Join(f.stable, "bin", "obor"), filepath.Join(f.Root, "bin", "obor")
	if err := os.MkdirAll(filepath.Join(f.Root, "docs", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The lane's docs dir (testkit's fixture carries no docs/tasks).
	if err := os.MkdirAll(filepath.Join(f.lane, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	main := "ran: main root=" + f.Root + " hosted=1\n"
	for _, c := range []struct {
		name, dir string
		env       []string
		script    string
		want      string
	}{
		{"main checkout of an obor project runs its own bin", f.Root, nil, stable, main},
		{"from a subdirectory too", filepath.Join(f.Root, "docs", "sub"), nil, stable, main},
		{"a non-obor repo runs the stable copy", f.other, nil, stable, "ran: stable root=" + f.stable + " hosted=\n"},
		{"outside any repo runs the stable copy", f.Base, nil, stable, "ran: stable root=" + f.stable + " hosted=\n"},
		{"a lane worktree runs the main checkout's bin, not the lane's", f.lane, nil, stable, main},
		{"from a lane subdirectory too", filepath.Join(f.lane, "docs"), nil, stable, main},
		{"the lane's own bin/obor hops to the main checkout", f.lane, nil, filepath.Join(f.lane, "bin", "obor"), main},
		{"OBOR_NO_SELF_HOST=1 ./bin/obor in the lane runs the lane's copy", f.lane, noSelfHost, "./bin/obor",
			"ran: lane root=" + f.lane + " hosted=\n"},
		{"OBOR_NO_SELF_HOST=1 keeps the stable copy", f.Root, noSelfHost, stable,
			"ran: stable root=" + f.stable + " hosted=\n"},
		{"OBOR_SELF_HOSTED=1 means no second hop", f.Root, []string{"OBOR_SELF_HOSTED=1"}, stable,
			"ran: stable root=" + f.stable + " hosted=1\n"},
		{"the project's own bin does not hop to itself", f.Root, nil, own, "ran: main root=" + f.Root + " hosted=\n"},
	} {
		if rc, stdout, stderr := f.shim(t, c.dir, c.env, c.script, "version"); rc != 0 || stdout != c.want {
			t.Errorf("%s: exit %d, %q (stderr %q); want %q", c.name, rc, stdout, stderr, c.want)
		}
	}
	// An obor checkout needs both bin/obor and a plugin.json named obor.
	f.Write(".claude-plugin/plugin.json", `{"name":"not-obor"}`+"\n")
	if _, stdout, _ := f.shim(t, f.Root, nil, stable, "version"); stdout != "ran: stable root="+f.stable+" hosted=\n" {
		t.Errorf("bin/obor without a name:obor manifest is not an obor checkout: %q", stdout)
	}
	f.Write(".claude-plugin/plugin.json", `{"name":"obor"}`+"\n")
	if _, stdout, _ := f.shim(t, f.Root, nil, stable, "version"); stdout != main {
		t.Fatalf("precondition: a name:obor manifest with bin/obor self-hosts: %q", stdout)
	}
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if _, stdout, _ := f.shim(t, f.Root, nil, stable, "version"); stdout != "ran: stable root="+f.stable+" hosted=\n" {
		t.Errorf("a manifest without bin/obor is not an obor checkout: %q", stdout)
	}
}

// The install's kit at ~/.obor/kit is a link to the versioned tree it holds now; the shim's plugin root is the link's
// path, not the tree it points to: launchd plists and MCP registrations name it, and the tree is pruned at the next
// release.
func TestShimPluginRootKeepsTheLinkPath(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	link := filepath.Join(f.Base, "kit-link")
	if err := os.Symlink(f.Root, link); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr := f.shim(t, f.Base, noSelfHost, filepath.Join(link, "bin", "obor"), "help")
	if want := "plugin root: " + link + "\n"; rc != 0 || !strings.HasPrefix(stdout, want) ||
		!strings.Contains(stdout, "root="+link+" ") {
		t.Errorf("a kit reached through a link: exit %d, %q (stderr %q); want plugin root %q", rc, stdout, stderr, link)
	}
}

// the command list is the binary's (`obor help`), so
// the shim prints the plugin root and runs the binary with help (-h and --help too), never the shim's own list.
func TestShimHelpPrintsPluginRoot(t *testing.T) {
	t.Parallel()
	f := newShimFixture(t)
	stable := filepath.Join(f.stable, "bin", "obor")
	for _, c := range []struct {
		dir  string
		want []string
	}{
		{f.other, []string{"plugin root: " + f.stable + "\n", "ran: stable"}},
		{f.lane, []string{"plugin root: " + f.Root + "\n", "ran: main"}},
	} {
		rc, stdout, _ := f.shim(t, c.dir, nil, stable, "help")
		for _, s := range c.want {
			if rc != 0 || !strings.Contains(stdout, s) {
				t.Errorf("obor help in %s: exit %d, no %q:\n%s", c.dir, rc, s, stdout)
			}
		}
	}
	fakeGo(t, filepath.Join(f.stable, "dist", "obor"))
	for _, arg := range []string{"help", "-h", "--help"} {
		rc, stdout, _ := f.shim(t, f.other, nil, stable, arg)
		if want := "plugin root: " + f.stable + "\nargv: <help> "; rc != 0 || !strings.HasPrefix(stdout, want) ||
			strings.Contains(stdout, "  whoami") {
			t.Errorf("obor %s: exit %d, %q; want 0 and %q (the binary's help, not the shim's list)", arg, rc, stdout, want)
		}
	}
}

// which binary runs, and that it gets the argv in order and the version source.
// The rows run in turn on one fixture: a leftover project pin in the second does not change what the release row asserts.
func TestShimPicksBinary(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	obor := filepath.Join(f.Root, "bin", "obor")
	release := filepath.Join(f.home, ".obor", "bin", shimAsset(shimVersion))
	fakeGo(t, filepath.Join(f.Root, "dist", "obor"))
	fakeGo(t, release)
	rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, obor, "version")
	if want := "argv: <version> source=dev build root=" + f.Root + "\n"; rc != 0 || stdout != want {
		t.Errorf("a built dev binary in the checkout takes precedence: exit %d, %q (stderr %q); want %q", rc, stdout, stderr, want)
	}
	// no dev binary: a leftover project pin is ignored, the kit's VERSION selects the release, and hook and its argument
	// reach it in order
	os.Remove(filepath.Join(f.Root, "dist", "obor"))
	f.Write(".obor/config.json", `{"obor": {"version": "pin-9"}}`+"\n")
	rc, stdout, stderr = f.shim(t, f.Root, noSelfHost, obor, "hook", "noop")
	if want := "argv: <hook> <noop> source=kit default root=" + f.Root + "\n"; rc != 0 || stdout != want {
		t.Errorf("a leftover pin is ignored, hook and its argument reach the release in order: exit %d, %q (stderr %q); want %q",
			rc, stdout, stderr, want)
	}
}

// a stale dist/obor is not run for a hook: the
// installed release that has it is; a good dist/obor wins. A command runs the dev build without asking (a stale one
// says "unknown subcommand": make build).
func TestShimHookSkipsStaleDevBuild(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	obor := filepath.Join(f.Root, "bin", "obor")
	staleGo(t, filepath.Join(f.Root, "dist", "obor"))
	fakeGo(t, filepath.Join(f.home, ".obor", "bin", shimAsset(shimVersion)))
	rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, obor, "hook", "pre-tool-use")
	if want := "argv: <hook> <pre-tool-use> source=kit default root=" + f.Root + "\n"; rc != 0 || stdout != want ||
		strings.Contains(stderr, "usage") {
		t.Errorf("stale dist/obor → the release runs the hook: exit %d, %q, stderr %q; want %q", rc, stdout, stderr, want)
	}
	if rc, _, stderr := f.shim(t, f.Root, noSelfHost, obor, "status"); rc != 2 || !strings.Contains(stderr, "usage: obor hook noop") {
		t.Errorf("a command runs the dev build as it is (its error shows): exit %d, %q", rc, stderr)
	}
	fakeGo(t, filepath.Join(f.Root, "dist", "obor"))
	rc, stdout, _ = f.shim(t, f.Root, noSelfHost, obor, "hook", "pre-tool-use")
	if want := "argv: <hook> <pre-tool-use> source=dev build root=" + f.Root + "\n"; rc != 0 || stdout != want {
		t.Errorf("good dist/obor → it runs the hook: exit %d, %q; want %q", rc, stdout, want)
	}
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// a dist/obor whose `has` never returns is
// skipped (OBOR_HOOK_TIMEOUT, 1 s here) and killed (its own pid: no process group); the release runs.
func TestShimHookSkipsHangingDevBuild(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	hangGo(t, filepath.Join(f.Root, "dist", "obor"), f.Base)
	fakeGo(t, filepath.Join(f.home, ".obor", "bin", shimAsset(shimVersion)))
	rc, stdout, stderr := f.shim(t, f.Root, append([]string{hookTimeoutEnv}, noSelfHost...),
		filepath.Join(f.Root, "bin", "obor"), "hook", "stop")
	if want := "argv: <hook> <stop> source=kit default root=" + f.Root + "\n"; rc != 0 || stdout != want {
		t.Errorf("hanging dist/obor → the release runs the hook: exit %d, %q; want %q", rc, stdout, want)
	}
	if stderr != "" {
		t.Errorf("nothing on stderr (no job notice): %q", stderr)
	}
	// No wall-clock bound: the release's argv and the log say the shim gave up on the hang (had it waited, the dev
	// build's `has` returns 0 and the dev build runs the hook instead).
	if log := f.Read(filepath.Join(f.Base, "stub.log")); log != "has hook stop\n" {
		t.Errorf("asked has once, never run: %q", log)
	}
	var pid int
	if n, _ := fmt.Sscanf(f.Read(filepath.Join(f.Base, "stub.pids")), "%d", &pid); n != 1 {
		t.Fatalf("precondition: the hanging binary recorded its pid: %q", f.Read(filepath.Join(f.Base, "stub.pids")))
	}
	if !waitFor(func() bool { return !alive(pid) }) {
		t.Errorf("hanging binary %d still alive", pid)
		syscall.Kill(pid, syscall.SIGKILL)
	}
}

// without a dev build or an
// installed release, a command fetches the release from
// bin/release-url (a local file here) into ~/.obor/bin and runs it only when its bin/checksums.txt line matches.
func TestShimFetchVerifiesChecksum(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		version string // the kit's VERSION
		line    string // checksum line: "%s" the sha256, "%[2]s" the asset
		rc      int
		want    string // stdout (%s: the project root), or a stderr substring when rc != 0
	}{
		{"the kit's dev version", shimVersion, "%s  %s\n", 0, "argv: <version> source=kit default root=%s\n"},
		{"a release version, catalog line as make release writes it", "0.9.1", "%s  dist/%s\n", 0,
			"argv: <version> source=kit default root=%s\n"},
		{"a checksum mismatch is refused", shimVersion, strings.Repeat("0", 64) + "  %[2]s\n", 1, "checksum mismatch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newKitFixture(t)
			os.Remove(filepath.Join(f.Root, "dist", "obor"))
			f.Write("VERSION", c.version+"\n")
			asset := shimAsset(c.version)
			download := filepath.Join(f.Base, "download")
			fakeGo(t, filepath.Join(download, asset))
			sum := sha256.Sum256([]byte(readFile(t, filepath.Join(download, asset))))
			f.Write("bin/release-url", "file://"+download+"/obor-%VERSION%-%OS%-%ARCH%\n")
			f.Write("bin/checksums.txt", fmt.Sprintf(c.line, hex.EncodeToString(sum[:]), asset))
			installed := filepath.Join(f.home, ".obor", "bin", asset)
			if f.Exists(installed) {
				t.Fatal("precondition: cold cache")
			}
			rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, filepath.Join(f.Root, "bin", "obor"), "version")
			if c.rc == 0 {
				if want := fmt.Sprintf(c.want, f.Root); rc != 0 || stdout != want {
					t.Errorf("exit %d, %q (stderr %q); want %q", rc, stdout, stderr, want)
				}
				if st, err := os.Stat(installed); err != nil || st.Mode().Perm()&0o111 == 0 {
					t.Errorf("the verified release is installed executable at %s: %v", installed, err)
				}
				return
			}
			if rc != c.rc || !strings.Contains(stderr, c.want) {
				t.Errorf("exit %d, stderr %q; want %d, %q", rc, stderr, c.rc, c.want)
			}
			if f.Exists(installed) {
				t.Errorf("a refused binary was installed at %s", installed)
			}
		})
	}
}

// A catalog that also lists an obor-kind-* asset (an older release fetched it beside obor's) fetches obor's alone: the
// kit's kinds are linked into obor and no kind binary is fetched.
func TestShimFetchIgnoresKindAssets(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	os.Remove(filepath.Join(f.Root, "dist", "obor"))
	f.Write("VERSION", "0.9.1\n")
	asset, kind := shimAsset("0.9.1"), "obor-kind-opencode-0.9.1-"+runtime.GOOS+"-"+runtime.GOARCH
	download := filepath.Join(f.Base, "download")
	fakeGo(t, filepath.Join(download, asset))
	writeExec(t, filepath.Join(download, kind), "#!/bin/sh\necho kind\n")
	sum := sha256.Sum256([]byte(readFile(t, filepath.Join(download, asset))))
	kindSum := sha256.Sum256([]byte(readFile(t, filepath.Join(download, kind))))
	f.Write("bin/release-url", "file://"+download+"/obor-%VERSION%-%OS%-%ARCH%\n")
	f.Write("bin/checksums.txt", fmt.Sprintf("%s  dist/%s\n%s  dist/%s\n", hex.EncodeToString(sum[:]), asset,
		hex.EncodeToString(kindSum[:]), kind))
	bin := filepath.Join(f.home, ".obor", "bin")
	if f.Exists(filepath.Join(bin, asset)) {
		t.Fatal("precondition: cold cache")
	}
	rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, filepath.Join(f.Root, "bin", "obor"), "version")
	if want := "argv: <version> source=kit default root=" + f.Root + "\n"; rc != 0 || stdout != want {
		t.Fatalf("the fetch runs the release: exit %d, %q (stderr %q); want %q", rc, stdout, stderr, want)
	}
	if !f.Exists(filepath.Join(bin, asset)) {
		t.Errorf("the release binary is not installed")
	}
	if f.Exists(filepath.Join(bin, kind)) {
		t.Errorf("an obor-kind-* asset in the catalog was fetched")
	}
}

// shimVersionFiles writes version v's release binary for this platform into dir, with mtime when (a fetched file's mtime
// is its fetch time, which ranks versions for pruning).
func shimVersionFiles(t *testing.T, dir, v string, when time.Time) {
	t.Helper()
	path := filepath.Join(dir, shimAsset(v))
	writeExec(t, path, "#!/bin/sh\necho "+v+"\n")
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

// A successful fetch removes the release binaries of every version no kit tree names in VERSION (the trees under
// ~/.obor/kits and the legacy ~/.obor/kit directory), the kit's own version aside; a file that is not one of those
// stays.
func TestShimFetchPrunesOldBinaries(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	os.Remove(filepath.Join(f.Root, "dist", "obor"))
	f.Write("VERSION", "0.9.1\n")
	asset := shimAsset("0.9.1")
	download := filepath.Join(f.Base, "download")
	fakeGo(t, filepath.Join(download, asset))
	sum := sha256.Sum256([]byte(readFile(t, filepath.Join(download, asset))))
	f.Write("bin/release-url", "file://"+download+"/obor-%VERSION%-%OS%-%ARCH%\n")
	f.Write("bin/checksums.txt", fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset))
	bin := filepath.Join(f.home, ".obor", "bin")
	// Three older versions, 0.8.1 fetched last; the legacy directory names 0.6.0 and a tree names 0.7.0, so those stay
	// and 0.8.1's binary goes.
	now := time.Now()
	for i, v := range []string{"0.6.0", "0.7.0", "0.8.1"} {
		shimVersionFiles(t, bin, v, now.Add(time.Duration(i-3)*time.Hour))
	}
	writeFile(t, filepath.Join(f.home, ".obor", "kit", "VERSION"), "0.6.0\n")
	writeFile(t, filepath.Join(f.home, ".obor", "kits", "v0.7.0", "VERSION"), "0.7.0\n")
	writeFile(t, filepath.Join(bin, "notes.txt"), "not a binary\n")
	oldKind := "obor-kind-opencode-0.8.1-" + runtime.GOOS + "-" + runtime.GOARCH
	writeExec(t, filepath.Join(bin, oldKind), "#!/bin/sh\necho kind\n")
	if f.Exists(filepath.Join(bin, asset)) {
		t.Fatal("precondition: cold cache")
	}
	rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, filepath.Join(f.Root, "bin", "obor"), "version")
	if want := "argv: <version> source=kit default root=" + f.Root + "\n"; rc != 0 || stdout != want {
		t.Fatalf("the fetch runs the release: exit %d, %q (stderr %q); want %q", rc, stdout, stderr, want)
	}
	want := []string{
		asset,
		shimAsset("0.6.0"),
		shimAsset("0.7.0"),
		oldKind,
		"notes.txt",
	}
	entries, err := os.ReadDir(bin)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Name())
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("~/.obor/bin after the fetch = %q; want the kit's asset, the binaries of the two tree-named versions, an older release's kind binary, and the file that is not one: %q",
			got, want)
	}
	if body := readFile(t, filepath.Join(bin, "notes.txt")); body != "not a binary\n" {
		t.Errorf("a file that is not an obor binary was changed: %q", body)
	}
}

// no binary: a hook never fetches, its command fails; a missing curl fails with the install hint
func TestShimNoBinary(t *testing.T) {
	t.Parallel()
	f := newKitFixture(t)
	obor := filepath.Join(f.Root, "bin", "obor")
	os.Remove(filepath.Join(f.Root, "dist", "obor"))
	if rc, stdout, stderr := f.shim(t, f.Root, noSelfHost, obor, "hook", "noop"); rc != 0 || stdout != "" || stderr != "" {
		t.Errorf("no binary, not an obor project: the hook is silent (no fetch): exit %d, %q, %q", rc, stdout, stderr)
	}
	if rc, _, stderr := f.shim(t, f.Root, noSelfHost, obor, "version"); rc != 1 || !strings.Contains(stderr, "FAIL cannot fetch") {
		t.Errorf("a command fails when the fetch does: exit %d, %q", rc, stderr)
	}
	// PATH with only what bin/obor needs up to the fetch: no curl.
	path := filepath.Join(f.Base, "no-curl")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"git", "jq", "cat", "dirname", "uname", "tr", "mkdir"} {
		resolved, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(resolved, filepath.Join(path, tool)); err != nil {
			t.Fatal(err)
		}
	}
	want := "FAIL curl not found: install it or put the binary at " +
		filepath.Join(f.home, ".obor", "bin", shimAsset(shimVersion))
	if rc, _, stderr := f.shim(t, f.Root, append([]string{"PATH=" + path}, noSelfHost...), obor, "version"); rc != 1 ||
		!strings.Contains(stderr, want) {
		t.Errorf("no curl: exit %d, %q; want 1, %q", rc, stderr, want)
	}
}

// make release (a fake go) replaces its
// own version's lines of bin/checksums.txt (an obor-kind-* line for it is stale too) and keeps the catalog sorted.
func TestShimReleaseCatalog(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "0.6.5\n")
	writeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"obor","version":"0.6.5"}`+"\n")
	var old []string
	for _, p := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		old = append(old, fmt.Sprintf("%064x  dist/obor-0.6.4-dev-%s", len(old)+1, p))
	}
	// stale lines of the version being released: replaced
	stale := strings.Repeat("f", 64) + "  dist/obor-0.6.5-linux-amd64"
	staleKind := strings.Repeat("e", 64) + "  dist/obor-kind-opencode-0.6.5-linux-amd64"
	writeFile(t, filepath.Join(dir, "bin", "checksums.txt"), strings.Join(append(slices.Clone(old), stale, staleKind), "\n")+"\n")
	fake := filepath.Join(dir, "fake-go")
	writeExec(t, fake, `#!/bin/bash
out=
while [ "$#" -gt 0 ]; do
  if [ "$1" = -o ]; then shift; out=$1; fi
  shift
done
mkdir -p "$(dirname "$out")"
printf '%s/%s\n' "$GOOS" "$GOARCH" > "$out"
`)
	cmd := exec.Command("make", "-C", dir, "release", "GO="+fake)
	cmd.Env = plainMakeEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make release: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(readFile(t, filepath.Join(dir, "bin", "checksums.txt")), "\n"), "\n")
	var kept, released []string
	for _, l := range lines {
		switch {
		case strings.Contains(l, "dist/obor-0.6.4-dev-"):
			kept = append(kept, l)
		case strings.Contains(l, "dist/obor-0.6.5-"):
			released = append(released, l)
		case strings.Contains(l, "dist/obor-kind-"):
			t.Errorf("the catalog of the version being released keeps a kind line: %q", l)
		}
	}
	slices.Sort(old)
	if slices.Sort(kept); !slices.Equal(kept, old) {
		t.Errorf("release retains the prior version's exact checksum lines:\n%s\nwant\n%s", kept, old)
	}
	if len(released) != 4 || slices.Contains(released, stale) {
		t.Errorf("release writes exactly four fresh entries for its version (stale one replaced): %q", released)
	}
	if len(lines) != 8 {
		t.Errorf("catalog = four old and four new entries, got %d:\n%s", len(lines),
			strings.Join(lines, "\n"))
	}
	if !slices.IsSortedFunc(lines, func(a, b string) int { return strings.Compare(fields2(a), fields2(b)) }) {
		t.Errorf("release checksum catalog is sorted by name:\n%s", strings.Join(lines, "\n"))
	}
}

// fields2 is a checksum line's file name.
func fields2(line string) string {
	if f := strings.Fields(line); len(f) > 1 {
		return f[1]
	}
	return ""
}

// hookEventJSON is the event hookEvent sends: a tool call with a command and a file path in cwd.
func hookEventJSON(tool, cwd string) string {
	return `{"tool_name":"` + tool + `","cwd":"` + cwd + `","tool_input":{"command":"ls","file_path":"x"}}`
}

// hookEvent runs `<shim> hook <name>` in dir with the event JSON on stdin: exit code, stdout and stderr.
func (f *shimFixture) hookEvent(t *testing.T, shim, name, tool, cwd string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("bash", shim, "hook", name)
	cmd.Dir, cmd.Stdout, cmd.Stderr = f.Base, &stdout, &stderr
	cmd.Env = append(os.Environ(), "HOME="+f.home, "OBOR_NO_SELF_HOST=1")
	cmd.Stdin = strings.NewReader(hookEventJSON(tool, cwd))
	rc := 0
	if ee, ok := cmd.Run().(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if cmd.ProcessState == nil {
		t.Fatal("hook did not run")
	}
	return rc, stdout.String(), stderr.String()
}

// An obor project with no usable binary: pre-tool-use denies with the repair hint.
func TestShimProjectNoBinary(t *testing.T) {
	t.Parallel()
	f := newShimFixture(t)
	f.Config()
	os.Remove(filepath.Join(f.Root, "dist", "obor"))
	want := "obor: no usable Go binary in " + f.Root + " — run: make -C " + f.Root + " build\n"
	if rc, stdout, stderr := f.hookEvent(t, filepath.Join(f.Root, "bin", "obor"), "pre-tool-use", "Edit", f.Root); rc != 2 ||
		stdout != "" || stderr != want {
		t.Errorf("obor project: exit %d, stdout %q, stderr %q; want 2, %q, %q", rc, stdout, stderr, "", want)
	}
}

// A kit between trees (the pinned binary of its VERSION is not in ~/.obor/bin yet, as while an install switches) runs
// the highest release binary there below its VERSION that verifies against bin/checksums.txt, saying so on stderr; one
// that does not verify is not run, and with none the repair hint stands.
func TestShimHookFallsBackToVerifiedRelease(t *testing.T) {
	t.Parallel()
	f := newShimFixture(t)
	f.Config()
	os.Remove(filepath.Join(f.Root, "dist", "obor"))
	bin := filepath.Join(f.home, ".obor", "bin")
	catalog := filepath.Join(f.Root, "bin", "checksums.txt")
	// release writes a release binary to ~/.obor/bin at time t, and adds its catalog line when verify.
	release := func(asset, body string, verify bool, at time.Time) string {
		t.Helper()
		path := filepath.Join(bin, asset)
		writeExec(t, path, body)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		if verify {
			sum := sha256.Sum256([]byte(body))
			writeFile(t, catalog, readFile(t, catalog)+hex.EncodeToString(sum[:])+"  dist/"+asset+"\n")
		}
		return path
	}
	now := time.Now()
	older := release(shimAsset("1.2.2"), "#!/bin/bash\n[ \"$1\" = has ] && exit 0\ncat\n",
		true, now.Add(-time.Hour))
	release(shimAsset("1.2.3"), "#!/bin/bash\n[ \"$1\" = has ] && exit 0\necho 'unverified release ran'\n",
		false, now)
	shim := filepath.Join(f.Root, "bin", "obor")
	want := "obor: no usable " + shimAsset(shimVersion) + " — running the verified release binary at " + older + "\n"
	wantOut := hookEventJSON("Edit", f.Root) + "\n"
	if rc, stdout, stderr := f.hookEvent(t, shim, "pre-tool-use", "Edit", f.Root); rc != 0 || stdout != wantOut ||
		stderr != want {
		t.Errorf("highest verified release below the kit: exit %d, stdout %q, stderr %q; want 0, %q, %q", rc, stdout,
			stderr, wantOut, want)
	}
	// Only an unverified release is left: it is not run, and the hook denies with the repair hint as with none.
	if err := os.Remove(older); err != nil {
		t.Fatal(err)
	}
	hint := "obor: no usable Go binary in " + f.Root + " — run: make -C " + f.Root + " build\n"
	if rc, stdout, stderr := f.hookEvent(t, shim, "pre-tool-use", "Edit", f.Root); rc != 2 || stdout != "" || stderr != hint {
		t.Errorf("no verified release: exit %d, stdout %q, stderr %q; want 2, %q, %q", rc, stdout, stderr, "", hint)
	}
	// A real binary runs the fallback's hook with the event: the guard's deny still denies.
	real := filepath.Join(bin, shimAsset("1.2.1"))
	body, err := os.ReadFile(oborBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, body, 0o755); err != nil {
		t.Fatal(err)
	}
	warmScript(t, real) // the shim's 2 s has watchdog must not race the platform's first exec of the copy
	sum := sha256.Sum256(body)
	writeFile(t, catalog, readFile(t, catalog)+hex.EncodeToString(sum[:])+"  dist/"+shimAsset("1.2.1")+"\n")
	wantHint := "obor: no usable " + shimAsset(shimVersion) + " — running the verified release binary at " + real + "\n"
	rc, stdout, stderr := f.shimStdin(t, f.Base, noSelfHost, bashEvent(f.lane, "git commit -m x"), shim,
		"hook", "pre-tool-use")
	if rc != 2 || stdout != "" || !strings.HasPrefix(stderr, wantHint) ||
		!strings.Contains(stderr, "obor: workers don't run git commit") {
		t.Errorf("real fallback binary: exit %d, stdout %q, stderr %q; want 2, nothing, %q and the worker's git commit deny",
			rc, stdout, stderr, wantHint)
	}
}
