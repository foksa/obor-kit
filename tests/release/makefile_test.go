//go:build release

package release

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/testkit"
)

// Tests for the Makefile's check target, the merge gate: build first, a sandbox-safe GOCACHE. A fake go logs
// each call (args and the GOCACHE it got) and answers `go env GOCACHE` with $FAKE_GOCACHE; `go build` fails.

// makeCheck runs `make -s check` on a kit copy with the fake go (no GOCACHE in the environment, TMPDIR the copy); it
// returns the output, whether make failed, the fake go's log lines and TMPDIR.
func makeCheck(t *testing.T, gocache string) (string, bool, []string, string) {
	t.Helper()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	log := filepath.Join(dir, "go.log")
	fake := filepath.Join(dir, "fake-go")
	writeExec(t, fake, `#!/bin/bash
echo "$* GOCACHE=$GOCACHE" >> "`+log+`"
case "$1" in
  env) echo "$FAKE_GOCACHE" ;;
  build) echo "cmd/obor: broken" >&2; exit 1 ;;
esac
`)
	cmd := exec.Command("make", "-s", "-C", dir, "check", "GO="+fake)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GOCACHE=") && !strings.HasPrefix(kv, "TMPDIR=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "FAKE_GOCACHE="+gocache, "TMPDIR="+dir)
	out, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(log)
	return string(out), err != nil, strings.Split(strings.TrimSpace(string(data)), "\n"), dir
}

// writeKit makes dir a kit copy for `make build`: the tree's Makefile, VERSION 1.2.3 and a fake go at dir/bin/go that
// logs its argv to dir/go.log and answers the affected list (`go run ./tools/affected`) with one package. dir/bin goes
// first on PATH, so a test can stub git there too. The tree's scripts/web-deps and a web/ lockfile are there too, so
// check-web reaches its link step (no copy under the test's cache: its skip line).
func writeKit(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(dir, "scripts", "web-deps"), string(treeFile(t, "scripts/web-deps")))
	writeFile(t, filepath.Join(dir, "scripts", "release-lib.sh"), string(treeFile(t, "scripts/release-lib.sh")))
	writeFile(t, filepath.Join(dir, "web", "package.json"), "{}\n")
	writeFile(t, filepath.Join(dir, "web", "package-lock.json"), "{\"lockfileVersion\": 3}\n")
	writeExec(t, filepath.Join(dir, "bin", "go"), "#!/bin/bash\necho \"$*\" >> \""+filepath.Join(dir, "go.log")+"\"\n"+
		"case \"$1 $2\" in \"run ./tools/affected\") echo fx/a ;; esac\n")
}

// makeBuild runs `make -s -C dir build` on a kit copy (writeKit) and returns the fake go's logged argv.
func makeBuild(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("make", "-s", "-C", dir, "build", "GO="+filepath.Join(dir, "bin", "go"))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PATH=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make build: %v\n%s", err, out)
	}
	return strings.TrimSpace(readFile(t, filepath.Join(dir, "go.log")))
}

// stamp is the version makeBuild handed the linker's -X.
func stamp(t *testing.T, build string) string {
	t.Helper()
	const key = "obor/internal/version.Version="
	i := strings.Index(build, key)
	if i < 0 {
		t.Fatalf("precondition: the build stamps %s: %q", key, build)
	}
	v := build[i+len(key):]
	if j := strings.IndexAny(v, " \t"); j >= 0 {
		v = v[:j]
	}
	return v
}

// repo is a throwaway repo that is a kit copy: its files committed, so the test can tag and commit on top.
func repo(t *testing.T) *testkit.Project {
	t.Helper()
	p := testkit.New(t)
	writeKit(t, p.Root)
	p.Git(p.Root, "add", "-A")
	p.Git(p.Root, "commit", "-q", "-m", "kit")
	return p
}

// releaseRepo is main past tag v0.4.0 while the newest release tag, v0.14.0, sits on a release commit off main
// (the release procedure's shape); it returns the repo and main's short sha. It fails unless the fixture has the shape
// the stamp must handle: `git describe` on main names v0.4.0.
func releaseRepo(t *testing.T) (*testkit.Project, string) {
	t.Helper()
	p := repo(t)
	p.Git(p.Root, "tag", "v0.4.0")
	p.Git(p.Root, "checkout", "-q", "-b", "release")
	writeFile(t, filepath.Join(p.Root, "RELEASE"), "0.14.0\n")
	p.Git(p.Root, "add", "-A")
	p.Git(p.Root, "commit", "-q", "-m", "release v0.14.0")
	p.Git(p.Root, "tag", "v0.14.0")
	p.Git(p.Root, "checkout", "-q", "main")
	writeFile(t, filepath.Join(p.Root, "main.txt"), "main moves on\n")
	p.Git(p.Root, "add", "-A")
	p.Git(p.Root, "commit", "-q", "-m", "main goes past v0.4.0")
	if d := p.Git(p.Root, "describe", "--tags", "--always", "--dirty"); !strings.HasPrefix(d, "v0.4.0-") {
		t.Fatalf("precondition: describe on main names the old tag (the bug), got %q", d)
	}
	return p, p.Git(p.Root, "rev-parse", "--short", "HEAD")
}

// the build stamps the tag when HEAD is exactly at one, else the newest release tag by version order plus
// -dev+<short sha> (-dirty when the tree is modified): release tags sit on release commits off main, so describe on
// main names an older tag. Outside a git checkout it falls back to the VERSION file.
func TestMakeBuildStampsVersion(t *testing.T) {
	t.Parallel()
	t.Run("HEAD exactly at a tag", func(t *testing.T) {
		t.Parallel()
		p := repo(t)
		p.Git(p.Root, "tag", "v0.14.0")
		if got := stamp(t, makeBuild(t, p.Root)); got != "v0.14.0" {
			t.Errorf("HEAD at the tag v0.14.0 stamps %q, want %q", got, "v0.14.0")
		}
	})
	t.Run("dirty tree at a tag", func(t *testing.T) {
		t.Parallel()
		p := repo(t)
		p.Git(p.Root, "tag", "v0.14.0")
		writeFile(t, filepath.Join(p.Root, "VERSION"), "1.2.4\n")
		if got := stamp(t, makeBuild(t, p.Root)); got != "v0.14.0-dirty" {
			t.Errorf("a modified tracked file at the tag stamps %q, want %q", got, "v0.14.0-dirty")
		}
	})
	t.Run("past a tag: newest release tag, dev sha", func(t *testing.T) {
		t.Parallel()
		p, sha := releaseRepo(t)
		want := "v0.14.0-dev+" + sha
		if got := stamp(t, makeBuild(t, p.Root)); got != want {
			t.Errorf("main past v0.4.0 stamps %q, want %q", got, want)
		}
	})
	t.Run("dirty tree", func(t *testing.T) {
		t.Parallel()
		p, sha := releaseRepo(t)
		writeFile(t, filepath.Join(p.Root, "main.txt"), "uncommitted\n")
		want := "v0.14.0-dev+" + sha + "-dirty"
		if got := stamp(t, makeBuild(t, p.Root)); got != want {
			t.Errorf("a modified tracked file stamps %q, want %q", got, want)
		}
	})
	t.Run("not a git checkout: VERSION", func(t *testing.T) {
		t.Parallel()
		dir := testkit.Dir(t)
		writeKit(t, dir)
		writeExec(t, filepath.Join(dir, "bin", "git"), "#!/bin/bash\nexit 128\n")
		if got := stamp(t, makeBuild(t, dir)); got != "v1.2.3" {
			t.Errorf("outside a checkout the VERSION file stamps %q, want %q", got, "v1.2.3")
		}
	})
	t.Run("a checkout with no release tag: VERSION", func(t *testing.T) {
		t.Parallel()
		p := repo(t)
		if got := stamp(t, makeBuild(t, p.Root)); got != "v1.2.3" {
			t.Errorf("a checkout with no v* tag stamps %q, want the VERSION file's %q", got, "v1.2.3")
		}
	})
}

func TestMakeCheckFailsOnBrokenBuild(t *testing.T) {
	t.Parallel()
	out, failed, calls, _ := makeCheck(t, t.TempDir())
	if !strings.Contains(strings.Join(calls, "\n"), "build ") {
		t.Fatalf("precondition: make check runs go build: %q", calls)
	}
	if !failed || !slices.Contains(strings.Split(out, "\n"), "FAIL make build") {
		t.Errorf("a failing build fails make check with FAIL make build (failed %v):\n%s", failed, out)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "vet ") || strings.HasPrefix(c, "test ") {
			t.Errorf("make check goes on after a failed build: %s", c)
		}
	}
}

// makeGate runs `make -s check-compile` on a kit copy whose fake go logs its argv with the GOOS, GOARCH and
// CGO_ENABLED it got, passes except where env says (FAIL_LINUX_BUILD=1 fails the amd64 Linux build,
// FAIL_LINUX_VET=1 the Linux vet), and whose gofmt passes; it returns the output, whether make failed and the
// logged calls. check-compile starts with GO_GATE, so no go test or deadcode run masks the gate's own steps.
func makeGate(t *testing.T, env ...string) (string, bool, []string) {
	t.Helper()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	log := filepath.Join(dir, "go.log")
	writeExec(t, filepath.Join(dir, "fake-go"), `#!/bin/bash
echo "$* GOOS=$GOOS GOARCH=$GOARCH CGO_ENABLED=$CGO_ENABLED" >> "`+log+`"
case "$1" in
  env) echo "`+filepath.Join(dir, "cache")+`" ;;
  build) if [ "$FAIL_LINUX_BUILD" = 1 ] && [ "$GOOS" = linux ] && [ "$GOARCH" = amd64 ]; then echo "broken linux build" >&2; exit 1; fi ;;
  vet) if [ "$FAIL_LINUX_VET" = 1 ] && [ "$GOOS" = linux ]; then echo "broken linux vet" >&2; exit 1; fi ;;
esac
`)
	writeExec(t, filepath.Join(dir, "stub", "gofmt"), "#!/bin/bash\nexit 0\n")
	var makeEnv []string
	for _, kv := range plainMakeEnv() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "GOOS", "GOARCH", "CGO_ENABLED", "FAIL_LINUX_BUILD", "FAIL_LINUX_VET":
			continue
		}
		makeEnv = append(makeEnv, kv)
	}
	cmd := exec.Command("make", "-s", "-C", dir, "check-compile", "GO="+filepath.Join(dir, "fake-go"))
	cmd.Env = append(makeEnv, "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(log)
	return string(out), err != nil, strings.Split(strings.TrimSpace(string(data)), "\n")
}

// GO_GATE builds ./cmd/obor for Linux amd64 and arm64 (to a temp dir), vets for Linux, then vets WINDOWS_PKGS
// for Windows: a broken Linux build or vet fails the gate with its FAIL linux line, and the Windows list is
// vetted. The Windows packages below are the list that passes GOOS=windows go vet today; it only grows.
func TestMakeGateLinuxBuildVetWindows(t *testing.T) {
	t.Parallel()
	windowsPkgs := []string{"./internal/app/event", "./internal/app/identity", "./internal/app/layout",
		"./internal/app/port", "./internal/help", "./internal/linestream", "./internal/osnotify",
		"./internal/progstatus", "./internal/roles", "./internal/selfexec", "./internal/service", "./internal/spec",
		"./internal/store", "./internal/sysproc", "./internal/terminal"}
	t.Run("a broken Linux build fails with FAIL linux/amd64 build", func(t *testing.T) {
		t.Parallel()
		out, failed, calls := makeGate(t, "FAIL_LINUX_BUILD=1")
		joined := strings.Join(calls, "\n")
		if !strings.Contains(joined, "vet -tags integration ./... GOOS= ") {
			t.Fatalf("precondition: the darwin vet ran before the Linux build: %q", calls)
		}
		if !failed || !strings.Contains(out, "FAIL linux/amd64 build:") {
			t.Errorf("a broken amd64 Linux build fails the gate with FAIL linux/amd64 build (failed %v):\n%s", failed, out)
		}
		if strings.Contains(joined, "GOARCH=arm64") || strings.Contains(joined, "GOOS=windows") {
			t.Errorf("the gate went on after the broken Linux build: %q", calls)
		}
	})
	t.Run("a broken Linux vet fails with FAIL linux vet", func(t *testing.T) {
		t.Parallel()
		out, failed, calls := makeGate(t, "FAIL_LINUX_VET=1")
		joined := strings.Join(calls, "\n")
		for _, arch := range []string{"amd64", "arm64"} {
			if !strings.Contains(joined, "GOOS=linux GOARCH="+arch+" ") {
				t.Fatalf("precondition: the Linux %s build ran: %q", arch, calls)
			}
		}
		if !failed || !strings.Contains(out, "FAIL linux vet:") {
			t.Errorf("a broken Linux vet fails the gate with FAIL linux vet (failed %v):\n%s", failed, out)
		}
		if strings.Contains(joined, "GOOS=windows") {
			t.Errorf("the Windows vet ran after the broken Linux vet: %q", calls)
		}
	})
	t.Run("the gate builds Linux both arches, vets Linux and the Windows list", func(t *testing.T) {
		t.Parallel()
		out, failed, calls := makeGate(t)
		if failed || !strings.Contains(out, "compile: build, gofmt, vet, deadcode OK") {
			t.Fatalf("a passing fake go passes the gate (failed %v):\n%s", failed, out)
		}
		joined := strings.Join(calls, "\n")
		for _, arch := range []string{"amd64", "arm64"} {
			want := "obor-linux-" + arch + " ./cmd/obor GOOS=linux GOARCH=" + arch + " CGO_ENABLED=0"
			if !strings.Contains(joined, want) {
				t.Errorf("no Linux %s build to a temp dir (%q): %q", arch, want, calls)
			}
		}
		if !strings.Contains(joined, "vet -tags integration ./... GOOS=linux") {
			t.Errorf("no Linux vet: %q", calls)
		}
		win := goCall(calls, "vet ")
		// goCall returns the last vet, the Windows one: the GOOS it got is in the log suffix.
		if !strings.Contains(win, "GOOS=windows") {
			t.Fatalf("precondition: the last vet is the Windows vet: %q", calls)
		}
		if !tagged(win, "integration") {
			t.Errorf("the Windows vet passes no -tags integration: %q", win)
		}
		for _, pkg := range windowsPkgs {
			if !strings.Contains(win, pkg) {
				t.Errorf("the Windows vet lacks %s: %q", pkg, win)
			}
		}
	})
}

// checkDeadcode runs `make -s check` on a kit copy whose fake go marks deadcode's run in dir/deadcode.ran (a
// precondition: the marker is absent before the run), logs its calls, answers deadcode with deadcodeRC and go test with
// testOut (its stdout) and testRC. It returns the output, whether make failed, whether deadcode ran and the go calls.
func checkDeadcode(t *testing.T, deadcodeRC int, testOut string, testRC int) (string, bool, bool, []string) {
	t.Helper()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	log := filepath.Join(dir, "go.log")
	marker := filepath.Join(dir, "deadcode.ran")
	writeExec(t, filepath.Join(dir, "fake-go"), `#!/bin/bash
echo "$*" >> "`+log+`"
case "$1" in
  run) case "$2" in
         golang.org/x/tools/cmd/deadcode*) : > "`+marker+`"; exit `+strconv.Itoa(deadcodeRC)+` ;;
       esac ;;
  test) printf '%s\n' "`+testOut+`"; exit `+strconv.Itoa(testRC)+` ;;
esac
`)
	writeExec(t, filepath.Join(dir, "stub", "gofmt"), "#!/bin/bash\nexit 0\n")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s exists before make: %v", marker, err)
	}
	cmd := exec.Command("make", "-s", "-C", dir, "check", "GO="+filepath.Join(dir, "fake-go"))
	cmd.Env = append(plainMakeEnv(), "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	_, statErr := os.Stat(marker)
	return string(out), err != nil, statErr == nil, strings.Split(strings.TrimSpace(readFile(t, log)), "\n")
}

// check runs deadcode before its go test. A red suite the nightly's retest turns green is a red: a commit
// the nightly pins never has its dead-code check run unmeasured; and when deadcode
// fails the tests do not run. The tests' summary stays the target's last line, which the nightly's report reads.
func TestMakeCheckRunsDeadcodeBeforeGoTest(t *testing.T) {
	t.Parallel()
	t.Run("a failing go test still ran deadcode", func(t *testing.T) {
		t.Parallel()
		out, failed, ran, calls := checkDeadcode(t, 0, "FAIL\texample.com/fx\t0.01s", 1)
		if !failed {
			t.Fatalf("a failing go test passed make check:\n%s", out)
		}
		if !ran {
			t.Errorf("check stopped before deadcode ran (calls %q):\n%s", calls, out)
		}
		if got, want := decisionLine(out), "go test: 0 pass, 1 fail"; got != want {
			t.Errorf("the target's last line %q; want the tests' summary %q (the nightly reads it):\n%s", got, want, out)
		}
	})
	t.Run("deadcode failing: FAIL deadcode, no go test", func(t *testing.T) {
		t.Parallel()
		out, failed, ran, calls := checkDeadcode(t, 1, "ok\texample.com/fx\t0.01s", 0)
		if !failed {
			t.Fatalf("a failing deadcode passed make check:\n%s", out)
		}
		if !ran {
			t.Errorf("precondition: the fake deadcode ran: %q", calls)
		}
		if got, want := decisionLine(out), "FAIL deadcode"; got != want {
			t.Errorf("the target's last line %q; want %q:\n%s", got, want, out)
		}
		if got := goCall(calls, "test "); got != "" {
			t.Errorf("go test ran after deadcode failed: %q", got)
		}
	})
}

func TestMakeCheckGocacheFallback(t *testing.T) {
	t.Parallel()
	writable := filepath.Join(t.TempDir(), "cache")
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "")
	for _, tc := range []struct {
		name, gocache string
		fallback      bool
	}{
		{"writable kept", writable, false},
		{"unwritable falls back", filepath.Join(file, "cache"), true}, // under a regular file: mkdir fails
		{"empty falls back", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, calls, tmp := makeCheck(t, tc.gocache)
			var build string
			for _, c := range calls {
				if strings.HasPrefix(c, "build ") {
					build = c
				}
			}
			if build == "" {
				t.Fatalf("precondition: make check runs go build: %q", calls)
			}
			got := build[strings.LastIndex(build, "GOCACHE=")+len("GOCACHE="):]
			if tc.fallback {
				if got != filepath.Join(tmp, "obor-go-build") {
					t.Errorf("GOCACHE %q: the build gets the $TMPDIR/obor-go-build fallback, got %q", tc.gocache, got)
				}
			} else if got != "" {
				t.Errorf("writable GOCACHE: the build keeps go's default (no override), got %q", got)
			}
		})
	}
}

// makeCheckShort runs `make -s check` on a kit copy whose go logs each call and passes (writeKit) and whose gofmt passes,
// with env added; it returns the logged go calls.
func makeCheckShort(t *testing.T, env ...string) []string {
	t.Helper()
	dir := testkit.Dir(t)
	writeKit(t, dir)
	log := filepath.Join(dir, "go.log")
	writeExec(t, filepath.Join(dir, "stub", "gofmt"), "#!/bin/bash\nexit 0\n")
	cmd := exec.Command("make", "-s", "-C", dir, "check", "GO="+filepath.Join(dir, "bin", "go"))
	cmd.Env = append(plainMakeEnv(), "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make check: %v\n%s", err, out)
	}
	return strings.Split(strings.TrimSpace(readFile(t, log)), "\n")
}

// makeCheckTier runs `make -s <target>` on a kit copy whose go and gofmt log their argv to go.log; the fake go answers
// `go run ./tools/affected` with one package (fx/a), as the kit's tool would. It returns the output, the logged go argv
// lines and the affected list's call ("": the tool was not asked). env is appended to the make environment.
func makeCheckTier(t *testing.T, target string, env ...string) (string, []string, string) {
	t.Helper()
	dir := testkit.Dir(t)
	writeKit(t, dir)
	log := filepath.Join(dir, "go.log")
	writeExec(t, filepath.Join(dir, "stub", "gofmt"), "#!/bin/bash\necho \"gofmt $*\" >> \""+log+"\"\n")
	cmd := exec.Command("make", "-s", "-C", dir, target, "GO="+filepath.Join(dir, "bin", "go"))
	cmd.Env = append(plainMakeEnv(), "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	// The page's targets read the machine's prepared web/node_modules from the user cache dir: a test's cache is its
	// own, never the developer's.
	cmd.Env = append(cmd.Env, "XDG_CACHE_HOME="+filepath.Join(dir, "cache"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make %s: %v\n%s", target, err, out)
	}
	calls := strings.Split(strings.TrimSpace(readFile(t, log)), "\n")
	return string(out), calls, goCall(calls, "run ./tools/affected")
}

// check-compile (commands.compile, the merge slot's tier) runs the compile steps only — build, gofmt, vet
// and deadcode — with no go test (nor the affected list it would test). The lane's class checks run go test and nothing
// else of the compile tier: check-affected asks tools/affected for the list and runs go test (no build, gofmt, vet or
// deadcode), and check-web skips the build too — the slot compiled the same commit.
func TestMakeCheckTiers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		target   string
		build    bool
		gate     bool // gofmt and go vet
		deadcode bool
		test     bool
		affected bool
	}{
		{"check-compile", true, true, true, false, false},
		{"check-affected", false, false, false, true, true},
		{"check-web", false, false, false, true, false},
	} {
		t.Run(c.target, func(t *testing.T) {
			t.Parallel()
			out, calls, affected := makeCheckTier(t, c.target)
			ran := func(prefix string) bool {
				return slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
			}
			if got := ran("build "); got != c.build {
				t.Errorf("the tier runs go build %v; want %v: %q", got, c.build, calls)
			}
			for _, step := range []string{"vet ", "gofmt -l cmd internal tools kinds"} {
				if got := ran(step); got != c.gate {
					t.Errorf("the tier runs %q %v; want %v: %q", step, got, c.gate, calls)
				}
			}
			if got := ran("run golang.org/x/tools/cmd/deadcode"); got != c.deadcode {
				t.Errorf("the tier runs deadcode %v; want %v: %q", got, c.deadcode, calls)
			}
			var test string
			for _, call := range calls {
				if strings.HasPrefix(call, "test ") {
					test = call
				}
			}
			if got := test != ""; got != c.test {
				t.Errorf("go test ran %v; want %v (calls %q)", got, c.test, calls)
			}
			if c.target == "check-affected" {
				if !slices.Contains(strings.Fields(test), "-count=1") {
					t.Errorf("check-affected's go test %q passes no -count=1", test)
				}
				if slices.Contains(strings.Fields(test), "-short") {
					t.Errorf("check-affected's go test %q passes -short; want the whole suite", test)
				}
			}
			if c.target == "check-affected" {
				// the reader globs ride on the one Go run: the non-Go files a package reads select that package
				for _, want := range []string{"-reads skills/**=cmd/obor,internal/roles", "-reads README.md=cmd/obor", "-reads bin/obor=cmd/obor",
					"-reads githooks/**=cmd/obor,internal/checks,internal/setup", "-reads opencode/**=cmd/obor"} {
					if !strings.Contains(affected, want) {
						t.Errorf("check-affected asks the affected list %q: no %q", affected, want)
					}
				}
			}
			if got := affected != ""; got != c.affected {
				t.Errorf("the affected list was asked %v; want %v (only check-affected asks it)", got, c.affected)
			}
			if got := strings.Contains(out, "go test: 0 pass, 0 fail"); got != c.test {
				t.Errorf("the tests' summary printed %v; want %v:\n%s", got, c.test, out)
			}
			if got := strings.Contains(out, "compile: build, gofmt, vet, deadcode OK"); got != c.gate {
				t.Errorf("the compile tier's line printed %v; want %v:\n%s", got, c.gate, out)
			}
		})
	}
}

// goCall is the last logged go call whose text starts with prefix ("" when there is none).
func goCall(calls []string, prefix string) string {
	for i := len(calls) - 1; i >= 0; i-- {
		if strings.HasPrefix(calls[i], prefix) {
			return calls[i]
		}
	}
	return ""
}

// tagged reports whether a logged go call passes tag to -tags.
func tagged(call, tag string) bool {
	f := strings.Fields(call)
	for i, a := range f {
		if a == "-tags" && i+1 < len(f) {
			return slices.Contains(strings.Split(f[i+1], ","), tag)
		}
	}
	return false
}

// every check that gates or measures passes -tags integration to go test, go vet and deadcode, so a test behind
// `//go:build integration` keeps running wherever it gates; the worker's plain `make test` / `go test` does not (the next
// test shows that).
func TestMakeChecksPassIntegrationTag(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		target string
		env    []string // make variables the target needs
		test   bool
		vet    bool // GO_GATE's vet
		dead   bool // make deadcode
	}{
		{target: "check", test: true, vet: true, dead: true},
		{target: "check-affected", test: true},
		{target: "check-retest", env: []string{"TESTS=^(TestX)$", "OBOR_FAILED_PKGS=example.com/pkg"}, test: true},
		{target: "check-web", test: true},
		{target: "check-release", test: true, vet: true},
		{target: "check-compile", vet: true, dead: true},
	} {
		t.Run(c.target, func(t *testing.T) {
			t.Parallel()
			var calls []string
			if c.target == "check" {
				calls = makeCheckShort(t) // the fixture's go passes, so check reaches deadcode too
			} else {
				_, calls, _ = makeCheckTier(t, c.target, c.env...)
			}
			check := func(prefix, step string, want bool) {
				t.Helper()
				call := goCall(calls, prefix)
				if got := call != ""; got != want {
					t.Errorf("%s runs %s %v; want %v: %q", c.target, step, got, want, calls)
					return
				}
				if call != "" && !tagged(call, "integration") {
					t.Errorf("%s: %s %q passes no -tags integration", c.target, step, call)
				}
			}
			check("test ", "go test", c.test)
			check("vet ", "go vet", c.vet)
			check("run golang.org/x/tools/cmd/deadcode", "deadcode", c.dead)
			if c.target == "check-release" && !tagged(goCall(calls, "test "), "release") {
				t.Errorf("check-release dropped its release tag: %q", goCall(calls, "test "))
			}
		})
	}
}

// the tag's point — a test behind `//go:build integration` runs in check and check-affected and is left out by a
// plain go test. The fixture is a tiny module whose scratch package has a unit test and a tagged test that fails, so a
// run of the tagged one is visible in the output; its go is the real go except build (it writes the affected-list
// stub), the affected list (it prints the fixture's package), deadcode and the Windows vet (the fixture has none
// of WINDOWS_PKGS' packages).
func TestIntegrationTagRunsInChecksNotInPlainGoTest(t *testing.T) {
	t.Parallel()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go on PATH: %v", err)
	}
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/fx\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "scratch", "unit_test.go"),
		"package scratch\n\nimport \"testing\"\n\nfunc TestUnit(t *testing.T) {}\n")
	writeFile(t, filepath.Join(dir, "scratch", "integration_test.go"),
		"//go:build integration\n\npackage scratch\n\nimport \"testing\"\n\n"+
			"func TestIntegration(t *testing.T) { t.Fatal(\"the integration tag's test ran\") }\n")
	// check-affected always tests internal/checks/treescan's TestImportBoundaries when its list lacks it: the fixture
	// has the package (with no test file, so the focused run is green) as the kit does.
	writeFile(t, filepath.Join(dir, "internal", "checks", "treescan", "treescan.go"), "package treescan\n")
	writeExec(t, filepath.Join(dir, "bin", "go"), `#!/bin/bash
echo "$*" >> "`+filepath.Join(dir, "go.log")+`"
case "$1" in
  build)
    out=; prev=
    for a; do [ "$prev" != -o ] || out=$a; prev=$a; done
    mkdir -p "$(dirname "$out")" || exit 1
    printf '#!/bin/sh\necho example.com/fx/scratch\n' > "$out" || exit 1
    chmod +x "$out"; exit 0 ;;
  run)
    [ "$2" != ./tools/affected ] || { echo example.com/fx/scratch; exit 0; }
    exit 0 ;; # make deadcode
  vet) [ "$GOOS" != windows ] || exit 0 ;; # the Windows vet: the fixture has no WINDOWS_PKGS package
esac
exec `+goBin+` "$@"
`)
	writeExec(t, filepath.Join(dir, "stub", "gofmt"), "#!/bin/sh\nexit 0\n")
	env := append(plainMakeEnv(), "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	run := func(args ...string) (string, error) {
		cmd := exec.Command(goBin, args...)
		cmd.Dir, cmd.Env = dir, env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run("test", "-count=1", "./...")
	if err != nil {
		t.Fatalf("plain go test failed; it must leave the tagged test out: %v\n%s", err, out)
	}
	if strings.Contains(out, "the integration tag's test ran") {
		t.Fatalf("plain go test ran the tagged test:\n%s", out)
	}
	// The precondition: the file is there and fails with the tag on, so the plain run's pass is the tag's doing.
	if out, err := run("test", "-count=1", "-tags", "integration", "./..."); err == nil {
		t.Fatalf("precondition: go test -tags integration passed; the tagged test must fail:\n%s", out)
	} else if !strings.Contains(out, "the integration tag's test ran") {
		t.Fatalf("precondition: go test -tags integration did not run the tagged test:\n%s", out)
	}
	for _, target := range []string{"check", "check-affected"} {
		cmd := exec.Command("make", "-s", "-C", dir, target, "GO="+filepath.Join(dir, "bin", "go"))
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("%s passed; a test behind //go:build integration failed:\n%s", target, out)
			continue
		}
		if !strings.Contains(string(out), "the integration tag's test ran") {
			t.Errorf("%s did not run the tagged test:\n%s", target, out)
		}
	}
}

// check-affected asks tools/affected for the list and runs go test, dropping the rest of GO_GATE, but the lane
// still catches a vet error: go test runs vet's high-confidence subset (printf here) on the packages it builds, so a
// changed file with a format mistake fails the tier. The fixture's tool is a real build whose binary prints the changed
// package.
func TestMakeCheckAffectedCatchesVetError(t *testing.T) {
	t.Parallel()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go on PATH: %v", err)
	}
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(dir, "go.mod"), "module obor\n\ngo 1.21\n")
	// check-affected runs the real tests/budget -missing first, so the fixture carries the tool. The fixture has
	// no test packages, so the step is silent and green.
	writeFile(t, filepath.Join(dir, "tests", "budget", "main.go"), string(treeFile(t, filepath.Join("tests", "budget", "main.go"))))
	writeFile(t, filepath.Join(dir, "tools", "affected", "main.go"),
		"package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"obor/bad\") }\n") // the affected-list stub
	// check-affected also tests internal/checks/treescan's TestImportBoundaries; the fixture has the package (with no
	// test file, so the focused run is green) as the kit does.
	writeFile(t, filepath.Join(dir, "internal", "checks", "treescan", "treescan.go"), "package treescan\n")
	writeFile(t, filepath.Join(dir, "bad", "bad.go"),
		"package bad\n\nimport \"fmt\"\n\nfunc Wrong() { fmt.Printf(\"%d\\n\", \"not a number\") }\n")
	cmd := exec.Command("make", "-s", "-C", dir, "check-affected", "GO="+goBin)
	cmd.Env = plainMakeEnv()
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("check-affected passed a changed file with a printf error:\n%s", out)
	}
	for _, want := range []string{"affected: 1 package(s): obor/bad", "fmt.Printf", "go test: 0 pass, 1 fail"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the vet failure does not print %q:\n%s", want, out)
		}
	}
	for _, gate := range []string{"FAIL make build", "FAIL gofmt", "FAIL go vet"} {
		if strings.Contains(string(out), gate) {
			t.Errorf("check-affected ran the compile gate (%q):\n%s", gate, out)
		}
	}
}

// check-affected asks tools/affected for the changed packages and their importers, always: an OBOR_PROMOTION=1
// (an older serve's lane env) changes nothing. It passes the
// full-suite globs as -full flags.
func TestMakeCheckAffectedAsksImporters(t *testing.T) {
	t.Parallel()
	for _, env := range [][]string{nil, {"OBOR_PROMOTION=1"}} {
		_, _, affected := makeCheckTier(t, "check-affected", env...)
		if !strings.HasPrefix(affected, "run ./tools/affected") {
			t.Errorf("env %q: check-affected asked %q, want the affected list", env, affected)
		}
		if !strings.Contains(affected, "-full Makefile") {
			t.Errorf("env %q: check-affected passed no -full globs: %q", env, affected)
		}
	}
}

// go test runs with Go's own 10-minute per-package timeout, not a TEST_TIMEOUT override; the check's
// own commands.check budget still bounds the run.
func TestMakeCheckGoTestNoTimeout(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"check-affected", "check-release"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			_, calls, _ := makeCheckTier(t, target)
			var test string
			for _, c := range calls {
				if strings.HasPrefix(c, "test ") {
					test = c
				}
			}
			if test == "" {
				t.Fatalf("precondition: %s runs go test: %q", target, calls)
			}
			if slices.Contains(strings.Fields(test), "-timeout") {
				t.Errorf("%s: go test %q passes -timeout; want Go's 10-minute default", target, test)
			}
		})
	}
}

// check-retest (commands.retest, a red lane test's one rerun) tests only what the red named: the
// -run regexp of TESTS (obor fills commands.retest's {tests}) and the packages of OBOR_FAILED_PKGS, CHECK_CPUS as -p,
// the other tiers' summary line.
// No build, gofmt or vet.
func TestMakeCheckRetest(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	log := filepath.Join(dir, "go.log")
	fake := filepath.Join(dir, "fake-go")
	writeExec(t, fake, "#!/bin/bash\necho \"$*\" >> \""+log+"\"\ncase \"$1\" in env) echo \""+dir+"/cache\" ;; esac\n"+
		"echo \"ok example.com/pkg 0.01s\"\n") // go env GOCACHE: a writable cache, so GO_CACHE keeps go's default
	var env []string // the test's own: an inherited TESTS, OBOR_FAILED_* or CHECK_CPUS must not win over the ones set here
	for _, kv := range plainMakeEnv() {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, "OBOR_FAILED_") && name != "TESTS" && name != "CHECK_CPUS" {
			env = append(env, kv)
		}
	}
	cmd := exec.Command("make", "-s", "-C", dir, "check-retest", "GO="+fake)
	cmd.Env = append(env, "TESTS=^(TestAlpha|TestBeta)$",
		"OBOR_FAILED_PKGS=example.com/pkg example.com/other", "CHECK_CPUS=3")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make check-retest: %v\n%s", err, out)
	}
	calls := strings.Split(strings.TrimSpace(readFile(t, log)), "\n")
	want := "test -count=1 -tags integration -p 3 -run ^(TestAlpha|TestBeta)$ example.com/pkg example.com/other"
	if got := calls[len(calls)-1]; got != want {
		t.Errorf("go test: %q, want %q", got, want)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "build ") || strings.HasPrefix(c, "vet ") {
			t.Errorf("check-retest runs no %q", c)
		}
	}
	if !strings.Contains(string(out), "go test: 1 pass, 0 fail") {
		t.Errorf("the tests' summary missing:\n%s", out)
	}
}

// retestKit is a kit copy (the tree's Makefile and VERSION) beside one dependency-free module, example.com/retest:
// TestFlaky fails while FLAKY_FAILS=1.
func retestKit(t *testing.T) string {
	t.Helper()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/retest\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "retest", "retest_test.go"), `package retest

import (
	"os"
	"testing"
)

func TestFlaky(t *testing.T) {
	if os.Getenv("FLAKY_FAILS") == "1" {
		t.Fatal("the failure the retry must see")
	}
}
`)
	return dir
}

// checkRetest runs `make -s check-retest` on the retestKit at dir for its TestFlaky with the real go, env added; it
// returns the output and whether make failed.
func checkRetest(t *testing.T, dir string, env ...string) (string, bool) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("no go on PATH: %v", err)
	}
	cmd := exec.Command("make", "-s", "-C", dir, "check-retest", "GO="+goBin,
		"TESTS=^(TestFlaky)$", "OBOR_FAILED_PKGS=example.com/retest/retest")
	cmd.Env = append(plainMakeEnv(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// check-retest reruns the test the red run named: still failing is red, and passing then is green.
func TestMakeCheckRetestRedAndGreen(t *testing.T) {
	t.Parallel()
	dir := retestKit(t)
	out, failed := checkRetest(t, dir, "FLAKY_FAILS=1")
	if !failed {
		t.Fatalf("a test that still fails passed the retry:\n%s", out)
	}
	if !strings.Contains(out, "--- FAIL: TestFlaky") {
		t.Errorf("the retry ran the test and failed it:\n%s", out)
	}
	out, failed = checkRetest(t, dir, "FLAKY_FAILS=")
	if failed {
		t.Fatalf("the passing retry is green:\n%s", out)
	}
	if !strings.Contains(out, "go test: 1 pass, 0 fail") {
		t.Errorf("the retry's summary missing:\n%s", out)
	}
}

// check-retest selects GOCACHE as GO_GATE does, so a retry under an unwritable default cache
// (/dev/null here) uses the $TMPDIR fallback and runs instead of failing before any test.
func TestMakeCheckRetestGocacheFallback(t *testing.T) {
	t.Parallel()
	dir := retestKit(t)
	tmp := filepath.Join(dir, "tmp") // not dir itself: go ignores a go.mod in the system temp root
	writeFile(t, filepath.Join(tmp, ".keep"), "")
	out, failed := checkRetest(t, dir, "GOCACHE=/dev/null", "TMPDIR="+tmp)
	if failed {
		t.Fatalf("GOCACHE=/dev/null: the retry used no fallback:\n%s", out)
	}
	if strings.Contains(out, "failed to initialize build cache") {
		t.Errorf("the retry failed on the cache instead of falling back:\n%s", out)
	}
	if !strings.Contains(out, "go test: 1 pass, 0 fail") {
		t.Errorf("the retry's summary missing:\n%s", out)
	}
}

// P7-1: make release refuses a plugin.json version that differs from VERSION, before it builds anything (the plugin
// version keys Claude's cache dir: a mismatch serves the old copy).
func TestMakeReleaseVersionMismatch(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"obor","version":"0.9.9"}`+"\n")
	log := filepath.Join(dir, "go.log")
	fake := filepath.Join(dir, "fake-go")
	writeExec(t, fake, "#!/bin/bash\necho \"$*\" >> \""+log+"\"\n")
	cmd := exec.Command("make", "-s", "-C", dir, "release", "GO="+fake)
	cmd.Env = plainMakeEnv()
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("make release with plugin 0.9.9 and VERSION 1.2.3 succeeded:\n%s", out)
	}
	for _, want := range []string{"0.9.9", "1.2.3"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the failure names %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(log); err == nil {
		t.Errorf("make release built before failing the version check: %s", readFile(t, log))
	}
}

var publishPlatforms = []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"}

// releaseBinaries are the binaries a release ships, one per platform each.
var releaseBinaries = []string{"obor"}

// releaseAssets are version v's release files' names (<binary>-<v>-<os>-<arch>), in scripts/release-lib.sh's order.
func releaseAssets(v string) []string {
	var out []string
	for _, b := range releaseBinaries {
		for _, pl := range publishPlatforms {
			out = append(out, b+"-"+v+"-"+pl)
		}
	}
	return out
}

// releaseMarketplace is the marketplace name a release tag ships (main says obor-kit-dev).
// It is devMarketplace with only its top-level name flipped.
var releaseMarketplace = strings.Replace(devMarketplace, `"name": "obor-kit-dev"`, `"name": "obor-kit"`, 1)

// releaseNotes is a release's notes file (docs/releases/v1.2.3.md in publishFixture): a summary line, bold-led bullets
// and an Upgrading line, no Full Changelog line (publish adds that).
const releaseNotes = "A release of the kit.\n\n- **New:** something changed.\n- **Fixed:** a bug.\n\nUpgrading: re-run the installer.\n"

// publishFixture is a repo shaped like a finished release of 1.2.3: the four dist files, bin/checksums.txt listing them,
// VERSION and plugin.json at 1.2.3, the release notes at docs/releases/v1.2.3.md, all committed and tagged v1.2.3; a
// logging gh stub is first on PATH. The stub reads the releases to compare with from releases (one tag per line) and the
// repo slug from slug, both outside the repo, and keeps the notes file gh release create got in notes.
type publishFixture struct {
	*testkit.Project
	log      string
	notes    string
	releases string
	slug     string
}

func newPublishFixture(t *testing.T) *publishFixture {
	t.Helper()
	p := testkit.New(t)
	dir := p.Root
	f := &publishFixture{
		Project:  p,
		log:      filepath.Join(p.Base, "gh.log"),
		notes:    filepath.Join(p.Base, "created-notes"),
		releases: filepath.Join(p.Base, "releases"),
		slug:     filepath.Join(p.Base, "slug"),
	}
	writeFile(t, filepath.Join(dir, "Makefile"), string(treeFile(t, "Makefile")))
	writeExec(t, filepath.Join(dir, "scripts", "publish"), string(treeFile(t, "scripts/publish")))
	writeFile(t, filepath.Join(dir, "scripts", "release-lib.sh"), string(treeFile(t, "scripts/release-lib.sh")))
	writeFile(t, filepath.Join(dir, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"obor","version":"1.2.3"}`+"\n")
	writeFile(t, filepath.Join(dir, "docs", "releases", "v1.2.3.md"), releaseNotes)
	// The tag's source parent: main's dev marketplace (publish compares the tag's against it).
	writeFile(t, filepath.Join(dir, ".claude-plugin", "marketplace.json"), devMarketplace+"\n")
	p.Git(dir, "add", "-A")
	p.Git(dir, "commit", "-q", "-m", "obor v1.2.3: VERSION, plugin version")
	writeFile(t, filepath.Join(dir, ".claude-plugin", "marketplace.json"), releaseMarketplace+"\n")
	var catalog string
	for _, a := range releaseAssets("1.2.3") {
		writeFile(t, filepath.Join(dir, "dist", a), "binary "+a)
		catalog += fileSum(t, filepath.Join(dir, "dist", a)) + "  dist/" + a + "\n"
	}
	writeFile(t, filepath.Join(dir, "bin", "checksums.txt"), catalog)
	log := f.log
	writeExec(t, filepath.Join(dir, "stub", "gh"), `#!/bin/bash
printf '%s\n' "$*" | sed 's/--notes-file [^ ]*/--notes-file <notes>/' >> "`+log+`"
case "$1 $2" in
  "release list") [ ! -f "`+filepath.Join(p.Base, "list-fail")+`" ] || exit 1; cat "`+f.releases+`" 2> /dev/null || true ;;
  "repo view") cat "`+f.slug+`" 2> /dev/null ;;
  "release create")
    prev=
    for a; do
      [ "$prev" != --notes-file ] || cat "$a" > "`+f.notes+`"
      prev=$a
    done ;;
esac
`)
	p.Git(dir, "add", "-A")
	p.Git(dir, "commit", "-q", "-m", "release 1.2.3")
	p.Git(dir, "tag", "v1.2.3")
	return f
}

// fileSum is the sha256 hex of a file.
func fileSum(t *testing.T, path string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(readFile(t, path)))
	return hex.EncodeToString(sum[:])
}

// publish runs `make publish` (plus extra make args) and returns the output, whether it failed and gh's calls, one line
// each (the notes file's path as <notes>; nil when gh was not called).
func (f *publishFixture) publish(t *testing.T, extra ...string) (string, bool, []string) {
	t.Helper()
	cmd := exec.Command("make", append([]string{"-s", "-C", f.Root, "publish"}, extra...)...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(f.Root, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	data, rerr := os.ReadFile(f.log)
	if rerr != nil {
		return string(out), err != nil, nil
	}
	return string(out), err != nil, strings.Split(strings.TrimSpace(string(data)), "\n")
}

// publishCheck runs `sh scripts/publish <v> --check` in the fixture (the tag checks ship runs before it pushes).
func (f *publishFixture) publishCheck(t *testing.T, v string) (string, bool) {
	t.Helper()
	cmd := exec.Command("sh", "scripts/publish", v, "--check")
	cmd.Dir = f.Root
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(f.Root, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// wantFail asserts a failed publish: FAIL naming want, gh never called.
func wantPublishFail(t *testing.T, out string, failed bool, gh []string, want string) {
	t.Helper()
	if !failed || !strings.Contains(out, "FAIL") || !strings.Contains(out, want) {
		t.Errorf("want a FAIL naming %q (failed %v):\n%s", want, failed, out)
	}
	if gh != nil {
		t.Errorf("gh was called despite the failure: %q", gh)
	}
}

// commitAll commits the working tree as a replacement of the tag's commit, on the same source parent (the tag stays
// where it was until a test moves it): the tag's marketplace is still compared with main's dev one.
func (f *publishFixture) commitAll(t *testing.T) {
	t.Helper()
	f.Git(f.Root, "add", "-A")
	f.Git(f.Root, "commit", "-q", "--amend", "-m", "release 1.2.3, changed")
}

// make publish uploads exactly the four checked binaries of the tag (obor, per platform):
// a literal list passed to gh as explicit arguments (no glob, no GOOS_LIST override), each file's sha256 equal
// to its line in the tag's catalog.
// the create carries the release's title and its notes from the tag.
func TestMakePublish(t *testing.T) {
	t.Parallel()
	create := "release create v1.2.3 --verify-tag --title obor 1.2.3 --notes-file <notes>"
	for _, a := range releaseAssets("1.2.3") {
		create += " dist/" + a
	}
	wantCalls := []string{"release list --limit 100 --json tagName --jq .[].tagName", create}
	t.Run("control: release, commit catalog, tag, publish", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		out, failed, gh := f.publish(t)
		if failed || !slices.Equal(gh, wantCalls) {
			t.Errorf("publish failed %v, gh got %q; want %q\n%s", failed, gh, wantCalls, out)
		}
	})
	t.Run("an extra .bak file is not uploaded", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, "dist", "obor-1.2.3-darwin-arm64.bak"), "old")
		if !f.Exists(filepath.Join(f.Root, "dist", "obor-1.2.3-darwin-arm64.bak")) {
			t.Fatal("precondition: the extra file exists")
		}
		out, failed, gh := f.publish(t)
		if failed || !slices.Equal(gh, wantCalls) {
			t.Errorf("publish failed %v, gh got %q; want exactly %q\n%s", failed, gh, wantCalls, out)
		}
	})
	t.Run("GOOS_LIST/GOARCH_LIST overrides do not narrow the four", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		for _, pl := range publishPlatforms[1:] {
			if err := os.Remove(filepath.Join(f.Root, "dist", "obor-1.2.3-"+pl)); err != nil {
				t.Fatal(err)
			}
		}
		out, failed, gh := f.publish(t, "GOOS_LIST=darwin", "GOARCH_LIST=arm64")
		wantPublishFail(t, out, failed, gh, "dist/obor-1.2.3-darwin-amd64")
	})
	t.Run("a missing file", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		if err := os.Remove(filepath.Join(f.Root, "dist", "obor-1.2.3-linux-amd64")); err != nil {
			t.Fatal(err)
		}
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "dist/obor-1.2.3-linux-amd64")
	})
	t.Run("an artifact altered after release", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, "dist", "obor-1.2.3-linux-arm64"), "tampered")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "dist/obor-1.2.3-linux-arm64")
	})
	t.Run("the tag's catalog lacks a line", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		catalog := readFile(t, filepath.Join(f.Root, "bin", "checksums.txt"))
		var kept []string
		for _, l := range strings.Split(strings.TrimSpace(catalog), "\n") {
			if !strings.HasSuffix(l, "-linux-amd64") {
				kept = append(kept, l)
			}
		}
		writeFile(t, filepath.Join(f.Root, "bin", "checksums.txt"), strings.Join(kept, "\n")+"\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		// the working catalog is complete again: only the tag's lacks the line
		writeFile(t, filepath.Join(f.Root, "bin", "checksums.txt"), catalog)
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "dist/obor-1.2.3-linux-amd64")
	})
	t.Run("the working catalog is right but the tag's differs", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		path := filepath.Join(f.Root, "bin", "checksums.txt")
		good := readFile(t, path)
		writeFile(t, path, strings.Replace(good, fileSum(t, filepath.Join(f.Root, "dist", "obor-1.2.3-darwin-arm64")), strings.Repeat("0", 64), 1))
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, path, good)
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "dist/obor-1.2.3-darwin-arm64")
	})
	t.Run("the tag's plugin version differs from VERSION", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "plugin.json"), `{"name":"obor","version":"1.2.2"}`+"\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "plugin.json"), `{"name":"obor","version":"1.2.3"}`+"\n")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "plugin.json")
	})
	t.Run("the tag's marketplace name differs", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		// main's name: the dev checkout's marketplace, which a release tag must rename before publishing.
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), `{"name":"obor-kit-dev","plugins":[{"name":"obor","source":"./"}]}`+"\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), releaseMarketplace+"\n")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "marketplace.json")
	})
	// a tag whose flip renamed every "name", the plugin entry too: obor@obor-kit does not resolve.
	t.Run("the tag's flip renamed the plugin entry too", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), v0172Marketplace+"\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), releaseMarketplace+"\n")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "plugin name at v1.2.3 is 'obor-kit', want 'obor'")
	})
	t.Run("the tag's marketplace differs from main's beyond the name", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"),
			`{"name": "obor-kit","owner":{"name":"obor-kit"},"plugins":[{"name":"obor","source":"./"}]}`+"\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), releaseMarketplace+"\n")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "differs from its source's in more than the top-level name")
	})
	t.Run("the tag's marketplace does not parse", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), `{"name": "obor-kit",`+"\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, filepath.Join(f.Root, ".claude-plugin", "marketplace.json"), releaseMarketplace+"\n")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "does not parse")
	})
	t.Run("the tag's VERSION differs", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		writeFile(t, filepath.Join(f.Root, "VERSION"), "1.2.2\n")
		f.commitAll(t)
		f.Git(f.Root, "tag", "-f", "v1.2.3")
		writeFile(t, filepath.Join(f.Root, "VERSION"), "1.2.3\n")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "VERSION")
	})
	t.Run("no tag", func(t *testing.T) {
		t.Parallel()
		f := newPublishFixture(t)
		f.Git(f.Root, "tag", "-d", "v1.2.3")
		out, failed, gh := f.publish(t)
		wantPublishFail(t, out, failed, gh, "v1.2.3")
	})
}

// commands.trim_go_cache runs make trim-go-cache, which deletes every file in the Go build cache — however
// recently used (the owner's 11-08 decision: the nightly empties it; at 18-25 GB a 48 h trim freed nothing) — and
// prints "go cache: freed <size>, <size> left". It keeps the 00-ff directories and README: a Go command running beside
// it sees misses, not a missing cache directory. GOCACHE names a throwaway cache: a test never trims the machine's.
func TestOborKitTrimGoCache(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("../..")
	cache := t.TempDir()
	env := append(os.Environ(), "GOCACHE="+cache)
	// Precondition: the target trims the cache this test made, never the machine's — it reads GOCACHE with `go env`.
	probe := exec.Command("go", "env", "GOCACHE")
	probe.Env = env
	got, err := probe.Output()
	if err != nil {
		t.Skipf("no go to ask for GOCACHE: %v", err)
	}
	if want := cache; strings.TrimSpace(string(got)) != want {
		t.Fatalf("precondition: go env GOCACHE = %q, want the test's %q", got, want)
	}
	// cacheFile is a cache entry of size bytes, last used age ago.
	cacheFile := func(name string, size int64, age time.Duration) string {
		t.Helper()
		path := filepath.Join(cache, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(path, when, when); err != nil { // after the truncate: it sets the mtime
			t.Fatal(err)
		}
		return path
	}
	old := cacheFile("aa/aa-1-a", 3<<20, 72*time.Hour)
	fresh := cacheFile("bb/bb-1-b", 2<<20, time.Hour)
	readme := cacheFile("README", 100, time.Hour)
	for _, p := range []string{old, fresh, readme} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("precondition: %v", err)
		}
	}
	cmd := exec.Command("make", "-s", "-C", repo, "trim-go-cache")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make trim-go-cache: %v\n%s", err, out)
	}
	for _, p := range []string{old, fresh} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("the entry %s is still there (%v): every entry goes, however recently used", p, err)
		}
	}
	for _, d := range []string{filepath.Join(cache, "aa"), filepath.Join(cache, "bb")} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Errorf("the cache's directory %s is gone (%v): a Go command beside the trim sees misses, not a missing cache", d, err)
		}
	}
	if _, err := os.Stat(readme); err != nil {
		t.Errorf("README is gone (%v): the trim deletes the entries, not the cache's own file", err)
	}
	if want := "go cache: freed 5.0 MiB, 100 B left"; !strings.Contains(string(out), want) {
		t.Errorf("output %q lacks %q", out, want)
	}
}

// check-race (commands.race, the nightly's non-gating race line) runs the suite once under the race detector
// and decides on data race reports only: a test that fails on timing under the detector's slowdown is not this line's
// failure (the nightly check owns it), a race is exit 1, so the nightly prints a WARN and keeps the whole output, and a
// run in which no package ran is a FAIL and exit 2 — never "0 reports". Every outcome ends in a `race: ` line: the
// counts, or the build that did not run, so the nightly's result line carries that summary and not the
// trailer make appends to a failed recipe (`make: *** [check-race] Error 2`, or GNU Make 4.x's
// `make: *** [Makefile:N: check-race] Error 2`), which make itself exits 2 for. The cases are canned go test
// output, so no real race build runs here; the real build is covered once by the task's own run of the target on
// ./internal/spec. The go stub answers `go env GOCACHE` with a temp cache and logs its argv, so the test also proves
// the target asks Go for -race.
func TestOborKitCheckRace(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("../..")
	const failedBuild = "race: the race build did not run (FAIL)"
	for _, c := range []struct {
		name     string
		canned   string // what the stub's go test prints
		wantCode int    // make's exit status (0, or 2 for any failed recipe)
		wantExit int    // the recipe's own exit status, as make's trailing line names it
		wantLine string // the target's own last line, above make's
	}{
		{
			name:     "clean",
			canned:   "ok  \tobor/internal/a\t0.1s\n",
			wantCode: 0,
			wantExit: 0,
			wantLine: "race: 0 data race report(s), 0 package(s) with failing tests under -race",
		},
		{
			name: "timing failure only",
			canned: "--- FAIL: TestX (1.00s)\nFAIL\nFAIL\tobor/internal/a\t1.2s\n" +
				"ok  \tobor/internal/b\t0.1s\n",
			wantCode: 0,
			wantExit: 0,
			wantLine: "race: 0 data race report(s), 1 package(s) with failing tests under -race",
		},
		{
			name: "a test's own FAIL line",
			canned: "FAIL obor serve dump /x: no such file or directory\n" +
				"FAIL\tobor/internal/a\t1.2s\n",
			wantCode: 0,
			wantExit: 0,
			wantLine: "race: 0 data race report(s), 1 package(s) with failing tests under -race",
		},
		{
			name: "a race",
			canned: "==================\nWARNING: DATA RACE\nRead at 0x00c0000b4010 by goroutine 7:\n" +
				"  obor/internal/a.TestX()\n\nWARNING: DATA RACE\nWrite at 0x00c0000b4010 by goroutine 8:\n" +
				"FAIL\tobor/internal/a\t1.2s\n",
			wantCode: 2,
			wantExit: 1,
			wantLine: "race: 2 data race report(s), 1 package(s) with failing tests under -race",
		},
		{
			name:     "build did not run",
			canned:   "go: -race requires cgo; enable cgo by setting CGO_ENABLED=1\n",
			wantCode: 2,
			wantExit: 2,
			wantLine: failedBuild,
		},
		{
			name:     "build failed",
			canned:   "FAIL\tobor/internal/a [build failed]\n",
			wantCode: 2,
			wantExit: 2,
			wantLine: failedBuild,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			canned := filepath.Join(dir, "go-test.out")
			writeFile(t, canned, c.canned)
			log := filepath.Join(dir, "go.log")
			stub := filepath.Join(dir, "go")
			writeExec(t, stub, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \""+log+"\"\ncase \"$1\" in\n"+
				"  env) echo \""+filepath.Join(dir, "cache")+"\" ;;\n  *) cat \""+canned+"\" ;;\nesac\n")
			// Precondition: the stub logged nothing yet, so the -race check below is about this run's call.
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("precondition: %s exists before make: %v", log, err)
			}
			cmd := exec.Command("make", "-s", "-C", repo, "check-race", "GO="+stub)
			cmd.Env = plainMakeEnv()
			out, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				var ee *exec.ExitError
				if !errors.As(err, &ee) {
					t.Fatalf("make check-race: %v\n%s", err, out)
				}
				code = ee.ExitCode()
			}
			calls := strings.Split(strings.TrimSpace(readFile(t, log)), "\n")
			var test string
			for _, call := range calls {
				if strings.HasPrefix(call, "test ") {
					test = call
				}
			}
			if !slices.Contains(strings.Fields(test), "-race") {
				t.Errorf("check-race's go test %q passes no -race: %q", test, calls)
			}
			if code != c.wantCode {
				t.Errorf("%s: make exits %d; want %d:\n%s", c.name, code, c.wantCode, out)
			}
			if line := decisionLine(string(out)); line != c.wantLine {
				t.Errorf("%s: the target's last line %q; want %q:\n%s", c.name, line, c.wantLine, out)
			}
			// The recipe's own status, which the nightly's line carries inside make's message: 1 is a data race (WARN,
			// log kept), 2 a race build that did not run (also a WARN — never "0 reports").
			if c.wantExit > 0 {
				last := lastLine(string(out))
				m := makeErrorLine.FindStringSubmatch(last)
				if m == nil {
					t.Errorf("%s: last line %q is not make's error line for a failed recipe:\n%s", c.name, last, out)
				} else if m[1] != strconv.Itoa(c.wantExit) {
					t.Errorf("%s: the recipe's status %s; want %d (last line %q):\n%s", c.name, m[1], c.wantExit, last, out)
				}
			}
		})
	}
}

// makeErrorLine is make's trailing line for a failed recipe, both formats in use where this kit runs: GNU Make 3.81
// prints `make: *** [check-race] Error N`, GNU Make 4.x `make: *** [Makefile:165: check-race] Error N` (and a sub-make
// prefixes its own `make[1]:`). Group 1 is the recipe's exit status; the target is any (check, check-race).
var makeErrorLine = regexp.MustCompile(`^make(?:\[\d+\])?: \*\*\* \[(?:.+: )?[^\]]+\] Error (\d+)$`)

// decisionLine is the target's own last non-blank line: the output above make's trailing error line, which make appends
// to every failed recipe (and which the nightly's last-line report reads instead).
func decisionLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" && !makeErrorLine.MatchString(l) {
			return l
		}
	}
	return ""
}

// lastLine is the last non-blank line of s ("" when there is none).
func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

// make's trailing error line has two formats where the kit runs (GNU Make 3.81 on macOS, 4.x on Linux), and the
// test above goes through it on both: this machine's make prints 3.81's, so the 4.x form is pinned here. Both the
// status assert and decisionLine must read either.
func TestOborKitMakeErrorLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line, status string
	}{
		{"make: *** [check-race] Error 1", "1"},
		{"make: *** [Makefile:165: check-race] Error 1", "1"},
		{"make[1]: *** [Makefile:165: check-race] Error 2", "2"},
		{"make: *** [Makefile:165: check-race] Error 12", "12"},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			m := makeErrorLine.FindStringSubmatch(c.line)
			if m == nil {
				t.Fatalf("%q does not match make's error line", c.line)
			}
			if m[1] != c.status {
				t.Errorf("the recipe's status %q, want %q", m[1], c.status)
			}
			if got := decisionLine("the target's line\n" + c.line + "\n"); got != "the target's line" {
				t.Errorf("decisionLine does not skip %q: got %q", c.line, got)
			}
		})
	}
	// Precondition for the skip above: a line that is not make's comes back, so decisionLine returning the target's
	// line is not vacuous.
	if got := decisionLine("race: 0 data race report(s)\nmake: *** [Makefile:165: check-race] Error 1\n"); got != "race: 0 data race report(s)" {
		t.Errorf("decisionLine returned %q, want the target's line", got)
	}
}

// the Makefile exports GOFLAGS with -trimpath for every target's Go command, keeping a GOFLAGS from the
// environment (a lane's: config.LaneEnv sets -p and -trimpath) and adding -trimpath once, never twice. The go the target
// runs is a stub that records the GOFLAGS it got; trim-go-cache is the cheapest target that calls go.
func TestOborKitGoFlagsTrimpath(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("../..")
	for _, c := range []struct {
		name    string
		goflags string // GOFLAGS in the environment
		want    string
	}{
		{"none", "", "-trimpath"},
		{"a lane's -p kept", "-p=2", "-p=2 -trimpath"},
		{"already there: not doubled", "-p=2 -trimpath", "-p=2 -trimpath"},
		{"other flags kept in front", "-mod=mod", "-mod=mod -trimpath"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			record, stub := filepath.Join(dir, "goflags"), filepath.Join(dir, "go")
			missing := filepath.Join(dir, "no-cache")
			writeExec(t, stub, `#!/bin/sh
printf '%s' "$GOFLAGS" > "`+record+`"
echo "`+missing+`"
`)
			// Precondition: the stub names a cache that does not exist, so the target stops after `go env GOCACHE` and the
			// only go call is the stub's; and the record is absent until it writes it.
			if _, err := os.Stat(missing); !os.IsNotExist(err) {
				t.Fatalf("precondition: the stub's cache exists: %v", err)
			}
			if _, err := os.Stat(record); !os.IsNotExist(err) {
				t.Fatalf("precondition: %s exists before make: %v", record, err)
			}
			var env []string
			for _, kv := range os.Environ() {
				if !strings.HasPrefix(kv, "GOFLAGS=") {
					env = append(env, kv)
				}
			}
			env = append(env, "GOFLAGS="+c.goflags)
			cmd := exec.Command("make", "-s", "-C", repo, "trim-go-cache", "GO="+stub)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make trim-go-cache: %v\n%s", err, out)
			}
			b, err := os.ReadFile(record)
			if err != nil {
				t.Fatalf("the Makefile ran no go command: %v\n%s", err, out)
			}
			if got := string(b); got != c.want {
				t.Errorf("GOFLAGS=%q, want %q", got, c.want)
			}
		})
	}
}
