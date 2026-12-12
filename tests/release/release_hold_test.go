//go:build release

package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A signed release (SIGN=1, the Makefile's default) holds before the tag: `make release V=x.y.z` checks and builds in
// its scratch worktree, then stops with exit 0 naming the owner's make ship. A re-run with the build still fresh
// builds nothing; a stale one is built again. `scripts/release <v> --finish` (make ship's, once it signed the darwin
// files) refuses an unsigned darwin file and tags a signed build. codesign is a stub on PATH: a file it "signs" ends
// in a "signed:<identifier>" line (a signature changes the bytes).

const holdLine = "; next (owner): make ship (signs, notarizes, tags, publishes)"

// fullCheckTest is the full `make check`'s go test line in the fixture's go log (with CHECK_CPUS's -p when the
// gate exports it).
var fullCheckTest = regexp.MustCompile(`^test -count=1 -tags integration (-p [0-9]+ )?\./\.\.\.$`)

// fullCheckRan reports whether calls (the fixture go log) has the full check's go test line.
func fullCheckRan(calls string) bool {
	for _, l := range strings.Split(calls, "\n") {
		if fullCheckTest.MatchString(l) {
			return true
		}
	}
	return false
}

// holdEnv is the fixture's environment in signed mode: no SIGN at all (the Makefile's default) and a codesign stub
// first on PATH, outside the repo so the release's clean-tree check still holds.
func (f *releaseFixture) holdEnv(t *testing.T) []string {
	t.Helper()
	signbin := filepath.Join(f.Base, "signbin")
	writeExec(t, filepath.Join(signbin, "codesign"), `#!/bin/sh
f=
for a in "$@"; do f=$a; done
m=$f
[ -d "$f" ] && m="$f/Contents/_CodeSignature/CodeResources"
id=$(sed -n 's/^signed://p' "$m" 2> /dev/null | tail -n 1)
team=$(sed -n 's/^team://p' "$m" 2> /dev/null | tail -n 1)
case " $* " in
  *" --verify "*) [ -n "$id" ] || { echo "$f: code object is not signed at all" >&2; exit 1; } ;;
  *" -dv "*) [ -n "$id" ] || { echo "$f: code object is not signed at all" >&2; exit 1; }; echo "Executable=$f" >&2; echo "Identifier=$id" >&2; echo "TeamIdentifier=${team:-TESTTEAM}" >&2 ;;
  *) echo "codesign stub: unexpected $*" >&2; exit 2 ;;
esac
`)
	var env []string
	for _, kv := range f.env() {
		switch {
		case strings.HasPrefix(kv, "SIGN="):
			continue
		case strings.HasPrefix(kv, "PATH="):
			kv = "PATH=" + signbin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
		env = append(env, kv)
	}
	return env
}

// releaseSigned runs `make release V=<v>` in signed mode (holdEnv).
func (f *releaseFixture) releaseSigned(t *testing.T, v string) (string, bool) {
	t.Helper()
	cmd := exec.Command("make", "-s", "-C", f.Root, "release", "V="+v)
	cmd.Env = f.holdEnv(t)
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// finish runs `sh scripts/release <v> --finish` in the fixture, as make ship does.
func (f *releaseFixture) finish(t *testing.T, v string) (string, bool) {
	t.Helper()
	cmd := exec.Command("sh", "scripts/release", v, "--finish")
	cmd.Dir = f.Root
	cmd.Env = f.holdEnv(t)
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// held runs the signed release of 1.2.4 on a staging branch (so main is the branch the release must not move) and
// asserts the hold; it returns main's sha before the release.
func (f *releaseFixture) held(t *testing.T) string {
	t.Helper()
	f.Git(f.Root, "checkout", "-q", "-b", "staging")
	main := f.Git(f.Root, "rev-parse", "refs/heads/main")
	out, failed := f.releaseSigned(t, "1.2.4")
	if failed {
		t.Fatalf("the signed release failed, want the hold (exit 0):\n%s", out)
	}
	scratch, err := filepath.EvalSymlinks(f.scratch("1.2.4"))
	if err != nil {
		t.Fatalf("no scratch worktree after the hold: %v\n%s", err, out)
	}
	if want := "built v1.2.4 in " + scratch + holdLine; !strings.Contains(out, want) {
		t.Errorf("the hold does not print %q:\n%s", want, out)
	}
	if f.hasTag("v1.2.4") {
		t.Errorf("the hold made the tag v1.2.4")
	}
	return main
}

// sign "signs" the scratch's darwin file of arch with identifier id (the stub's form: a trailing line).
func (f *releaseFixture) sign(t *testing.T, arch, id string) {
	t.Helper()
	p := filepath.Join(f.scratch("1.2.4"), "dist", "obor-1.2.4-darwin-"+arch)
	fh, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("precondition: the held build has %s: %v", p, err)
	}
	defer fh.Close()
	if _, err := fh.WriteString("signed:" + id + "\n"); err != nil {
		t.Fatal(err)
	}
}

// The default (no SIGN) checks, builds the four files in the scratch worktree and stops before the tag: exit 0, the
// hold line, no tag, no commit on main, nothing copied back.
func TestMakeReleaseHoldsBeforeTheTag(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	main := f.held(t)

	// The checks ran and the build is complete in the scratch worktree (else the hold is vacuous).
	calls := readFile(t, f.log)
	for _, want := range []string{"./tests/upgrade", "./tests/release", "-o dist/obor-1.2.4-darwin-arm64"} {
		if !strings.Contains(calls, want) {
			t.Errorf("the signed release did not run go with %q before the hold:\n%s", want, calls)
		}
	}
	for _, a := range releaseAssets("1.2.4") {
		if !f.Exists(filepath.Join(f.scratch("1.2.4"), "dist", a)) {
			t.Errorf("the held build lacks %s", a)
		}
	}
	var market struct{ Name string }
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(f.scratch("1.2.4"), ".claude-plugin", "marketplace.json"))), &market); err != nil {
		t.Fatal(err)
	}
	if market.Name != "obor-kit" {
		t.Errorf("the held build's marketplace name is %q, want obor-kit", market.Name)
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != main {
		t.Errorf("the hold moved main from %s to %s", main, got)
	}
	if got := f.Git(f.Root, "log", "-1", "--format=%s"); got != "obor v1.2.4: VERSION, plugin version" {
		t.Errorf("staging's last commit is %q, want the version commit only (no checksums commit)", got)
	}
	if f.Exists(filepath.Join(f.Root, "dist", "obor-1.2.4-darwin-arm64")) {
		t.Errorf("the hold copied the build into this checkout's dist/")
	}
}

// A re-run with the build fresh (only docs came in since) skips the checks and the build and prints the same line.
func TestMakeReleaseHoldRerunBuildsNothing(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	f.held(t)
	built := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD")
	if err := os.Remove(f.log); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.Root, "docs", "notes.md"), "a docs change while the release waits for the owner\n")
	f.Git(f.Root, "add", "-A")
	f.Git(f.Root, "commit", "-q", "-m", "docs: a note")

	out, failed := f.releaseSigned(t, "1.2.4")
	if failed {
		t.Fatalf("the re-run failed:\n%s", out)
	}
	if !strings.Contains(out, "built v1.2.4 in ") || !strings.Contains(out, holdLine) {
		t.Errorf("the re-run does not print the hold line:\n%s", out)
	}
	if f.Exists(f.log) {
		t.Errorf("the re-run ran go (a check or a build):\n%s", readFile(t, f.log))
	}
	if got := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD"); got != built {
		t.Errorf("the scratch worktree moved from %s to %s: the build was redone", built, got)
	}
	if f.hasTag("v1.2.4") {
		t.Errorf("the re-run made the tag")
	}
}

// A stale build (code came in since) is removed and built again at HEAD after the full `make check` runs again at
// HEAD, and the release holds again.
func TestMakeReleaseHoldRebuildsAStaleBuild(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	f.held(t)
	old := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD")
	if err := os.Remove(f.log); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.Root, "cmd", "obor", "fix.go"), "package main\n")
	f.Git(f.Root, "add", "-A")
	f.Git(f.Root, "commit", "-q", "-m", "a code fix after the build")
	head := f.Git(f.Root, "rev-parse", "HEAD")

	out, failed := f.releaseSigned(t, "1.2.4")
	if failed {
		t.Fatalf("the re-run failed:\n%s", out)
	}
	if got := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD"); got == old || got != head {
		t.Errorf("the scratch worktree is at %s, want the new HEAD %s (was %s)", got, head, old)
	}
	calls := readFile(t, f.log)
	if !strings.Contains(calls, "-o dist/obor-1.2.4-linux-amd64") {
		t.Errorf("the stale build was not built again:\n%s", calls)
	}
	if !fullCheckRan(calls) {
		t.Errorf("the rebuild after a code merge did not run the full make check:\n%s", calls)
	}
	if want := "code merged since the version commit (" + f.Git(f.Root, "rev-parse", "--short", head) + "): running make check"; !strings.Contains(out, want) {
		t.Errorf("the rebuild does not say %q:\n%s", want, out)
	}
	if !strings.Contains(out, "built v1.2.4 in ") || !strings.Contains(out, holdLine) {
		t.Errorf("the rebuild does not hold:\n%s", out)
	}
	if f.hasTag("v1.2.4") {
		t.Errorf("the rebuild made the tag")
	}
}

// A shipped-instruction change, or a change to this release's notes or guide, while the release waits for the
// owner makes the held build stale: --finish refuses it naming what HEAD may have past the build, and a re-run
// builds it again at HEAD and holds again. Shipped instructions are code to the version commit's done evidence, so
// that rebuild runs the full `make check` first; a change to only the notes or guide is `main_neutral`, so that
// rebuild runs no full check. (A change to another doc keeps the build fresh:
// TestMakeReleaseHoldRerunBuildsNothing.)
func TestMakeReleaseHoldStaleOnShippedInstructionsAndReleaseFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		path      string
		fullCheck bool
		prepare   func(t *testing.T, f *releaseFixture)
	}{
		{"a skills change", "skills/example/SKILL.md", true, func(t *testing.T, f *releaseFixture) {
			writeFile(t, filepath.Join(f.Root, "skills", "example", "SKILL.md"), "# shipped instructions\n")
		}},
		{"a release notes change", notesPath("1.2.4"), false, func(t *testing.T, f *releaseFixture) {
			p := filepath.Join(f.Root, notesPath("1.2.4"))
			writeFile(t, p, readFile(t, p)+"A correction while the release waits.\n")
		}},
		{"a release guide change", "docs/UPGRADE-v1.2.md", false, func(t *testing.T, f *releaseFixture) {
			p := filepath.Join(f.Root, "docs", "UPGRADE-v1.2.md")
			writeFile(t, p, readFile(t, p)+"A correction while the release waits.\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newReleaseFixture(t)
			f.held(t)
			old := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD")
			tc.prepare(t, f)
			f.Git(f.Root, "add", "-A")
			f.Git(f.Root, "commit", "-q", "-m", "a change while the release waits")
			head := f.Git(f.Root, "rev-parse", "HEAD")
			// Precondition: HEAD really has the change past the held build (else the refusal below is vacuous).
			if diff := f.Git(f.Root, "diff", "--name-only", old, "HEAD"); !strings.Contains(diff, tc.path) {
				t.Fatalf("precondition: the diff past the build lacks %s:\n%s", tc.path, diff)
			}
			if err := os.Remove(f.log); err != nil {
				t.Fatal(err)
			}

			out, failed := f.finish(t, "1.2.4")
			if !failed || !strings.Contains(out, "only docs other than this release's notes and guide, and no shipped instructions") ||
				!strings.Contains(out, "nothing is tagged") {
				t.Errorf("--finish must refuse the stale build naming what may be past it (failed %v):\n%s", failed, out)
			}
			if f.hasTag("v1.2.4") {
				t.Errorf("the refused --finish made the tag")
			}
			if got := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD"); got != old {
				t.Errorf("the refused --finish moved the scratch worktree from %s to %s", old, got)
			}

			out, failed = f.releaseSigned(t, "1.2.4")
			if failed {
				t.Fatalf("the re-run failed:\n%s", out)
			}
			if got := f.Git(f.scratch("1.2.4"), "rev-parse", "HEAD"); got != head {
				t.Errorf("the scratch worktree is at %s, want HEAD %s (the build was not redone)", got, head)
			}
			calls := readFile(t, f.log)
			if !strings.Contains(calls, "-o dist/obor-1.2.4-linux-amd64") {
				t.Errorf("the stale build was not built again:\n%s", calls)
			}
			if tc.fullCheck {
				if !fullCheckRan(calls) {
					t.Errorf("the rebuild after a shipped-instructions change did not run the full make check:\n%s", calls)
				}
				if want := "code merged since the version commit (" + f.Git(f.Root, "rev-parse", "--short", head) + "): running make check"; !strings.Contains(out, want) {
					t.Errorf("the rebuild does not say %q:\n%s", want, out)
				}
			} else if fullCheckRan(calls) || strings.Contains(out, "code merged since the version commit") {
				t.Errorf("the rebuild after a change to only this release's notes or guide ran the full make check:\n%s\n%s", calls, out)
			}
			if !strings.Contains(out, "built v1.2.4 in ") || !strings.Contains(out, holdLine) {
				t.Errorf("the rebuild does not hold:\n%s", out)
			}
			if f.hasTag("v1.2.4") {
				t.Errorf("the rebuild made the tag")
			}
		})
	}
}

// --finish refuses while a darwin file is unsigned, naming it, and tags nothing; once both are signed with
// dev.foksa.obor it takes the catalog again (the signed bytes), tags, copies back and moves main.
func TestReleaseFinishNeedsSignedDarwinFiles(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	main := f.held(t)
	f.sign(t, "arm64", "dev.foksa.obor")

	out, failed := f.finish(t, "1.2.4")
	if !failed || !strings.Contains(out, "dist/obor-1.2.4-darwin-amd64 does not verify as signed") {
		t.Fatalf("--finish with an unsigned darwin-amd64 must refuse naming it (failed %v):\n%s", failed, out)
	}
	if f.hasTag("v1.2.4") {
		t.Errorf("the refused --finish made the tag")
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != main {
		t.Errorf("the refused --finish moved main")
	}

	f.sign(t, "amd64", "dev.foksa.obor")
	out, failed = f.finish(t, "1.2.4")
	if failed {
		t.Fatalf("--finish with both darwin files signed failed:\n%s", out)
	}
	if !f.hasTag("v1.2.4") {
		t.Fatalf("--finish made no tag:\n%s", out)
	}
	// The tag's catalog names the signed bytes, and this checkout's dist/ has them.
	tagcat := f.Git(f.Root, "show", "v1.2.4:bin/checksums.txt")
	for _, a := range []string{"obor-1.2.4-darwin-arm64", "obor-1.2.4-darwin-amd64"} {
		p := filepath.Join(f.Root, "dist", a)
		if !strings.Contains(readFile(t, p), "signed:dev.foksa.obor") {
			t.Errorf("this checkout's %s is not the signed file", a)
		}
		if line := fileSum(t, p) + "  dist/" + a; !strings.Contains(tagcat, line) {
			t.Errorf("the tag's catalog lacks %q (the signed file's sum):\n%s", line, tagcat)
		}
	}
	head := f.Git(f.Root, "rev-parse", "HEAD")
	if got := f.Git(f.Root, "log", "-1", "--format=%s"); got != "checksums: v1.2.4" {
		t.Errorf("staging's last commit is %q, want the copy-back's checksums: v1.2.4", got)
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != head {
		t.Errorf("main is %s, want the release commit %s", got, head)
	}
	if f.Exists(f.scratch("1.2.4")) {
		t.Errorf("the scratch worktree is still there after --finish")
	}
}

// breakApp removes the fixture app's seal and commits it: the precondition the app-guard tests share (the fixture
// app starts sealed, or the refusal below would be vacuous).
func (f *releaseFixture) breakApp(t *testing.T) {
	t.Helper()
	seal := filepath.Join(f.Root, "macos", "obor.app", "Contents", "_CodeSignature", "CodeResources")
	if got := readFile(t, seal); !strings.Contains(got, "signed:dev.foksa.obor.app") {
		t.Fatalf("precondition: the fixture app's seal is %q, want signed:dev.foksa.obor.app", got)
	}
	if err := os.Remove(seal); err != nil {
		t.Fatal(err)
	}
	f.Git(f.Root, "add", "-A")
	f.Git(f.Root, "commit", "-q", "-m", "drop the app's seal")
}

// A signed release (SIGN=1, the default) refuses before the build when the tree's app does not verify, naming the
// owner's sh scripts/sign app and the lead's commit of macos/obor.app: nothing is checked, built or tagged.
func TestMakeReleaseSignedRefusesABrokenAppBeforeTheBuild(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	f.breakApp(t)
	head := f.Git(f.Root, "rev-parse", "HEAD")

	out, failed := f.releaseSigned(t, "1.2.4")
	want := "macos/obor.app does not verify as signed with the identifier dev.foksa.obor.app"
	if !failed || !strings.Contains(out, "FAIL "+want) || !strings.Contains(out, "the owner runs sh scripts/sign app") ||
		!strings.Contains(out, "the lead commits macos/obor.app") || !strings.Contains(out, "nothing is built") {
		t.Fatalf("a signed release with a broken app must refuse before the build naming both steps (failed %v):\n%s", failed, out)
	}
	f.untouched(t, "1.2.4", head)
}

func TestReleaseAppSourceHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		resigned, unsigned bool
	}{
		{name: "source changed"},
		{name: "program signed again", resigned: true},
		{name: "unsigned with changed source", unsigned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReleaseFixture(t)
			writeFile(t, filepath.Join(f.Root, "macos/main.c"), "int main(void) { return 1; }\n")
			f.Git(f.Root, "commit", "-qam", "change app source")
			if tc.resigned {
				writeFile(t, filepath.Join(f.Root, "macos/obor.app/Contents/MacOS/obor-app"), "rebuilt sealed executable\n")
				f.Git(f.Root, "commit", "-qam", "sign rebuilt app")
				f.held(t)
				return
			}
			if tc.unsigned {
				out, failed := f.release(t, "V=1.2.4")
				if failed || !f.hasTag("v1.2.4") {
					t.Fatalf("unsigned release must tag despite changed source:\n%s", out)
				}
				return
			}
			head := f.Git(f.Root, "rev-parse", "HEAD")
			out, failed := f.releaseSigned(t, "1.2.4")
			if !failed || !strings.Contains(out, "FAIL macos/main.c") ||
				!strings.Contains(out, "the owner runs sh scripts/sign app --force, the lead commits macos/obor.app") {
				t.Fatalf("expected refusal naming both steps:\n%s", out)
			}
			f.untouched(t, "1.2.4", head)
		})
	}
}

// SIGN=0 is the unsigned release: it does not check the app at all and goes straight through to the tag.
func TestMakeReleaseUnsignedSkipsTheAppGuard(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	f.breakApp(t)

	out, failed := f.release(t, "V=1.2.4")
	if failed {
		t.Fatalf("SIGN=0 with a broken app must release unsigned:\n%s", out)
	}
	if !f.hasTag("v1.2.4") {
		t.Errorf("SIGN=0 with a broken app made no tag:\n%s", out)
	}
	if strings.Contains(out, "does not verify as signed") {
		t.Errorf("SIGN=0 checked the app:\n%s", out)
	}
}

// --finish refuses a Team ID mismatch between the app it ships (the held build's) and the signed darwin files,
// naming both sides and the re-signing with --force, with nothing tagged and main unmoved.
func TestReleaseFinishRefusesAForeignApp(t *testing.T) {
	t.Parallel()
	f := newReleaseFixture(t)
	main := f.held(t)
	f.sign(t, "arm64", "dev.foksa.obor")
	f.sign(t, "amd64", "dev.foksa.obor")
	seal := filepath.Join(f.scratch("1.2.4"), "macos", "obor.app", "Contents", "_CodeSignature", "CodeResources")
	if got := readFile(t, seal); !strings.Contains(got, "signed:dev.foksa.obor.app") {
		t.Fatalf("precondition: the held build's app seal is %q, want signed:dev.foksa.obor.app", got)
	}
	// The stub's TeamIdentifier for a darwin file with no team: line is TESTTEAM; the app now reports another.
	writeFile(t, seal, "signed:dev.foksa.obor.app\nteam:OTHERTEAM\n")

	out, failed := f.finish(t, "1.2.4")
	if !failed || !strings.Contains(out, "Team ID is 'TESTTEAM'") || !strings.Contains(out, "macos/obor.app's OTHERTEAM") ||
		!strings.Contains(out, "sh scripts/sign app --force") || !strings.Contains(out, "nothing is tagged") {
		t.Fatalf("--finish with a foreign app must refuse naming the mismatch (failed %v):\n%s", failed, out)
	}
	if f.hasTag("v1.2.4") {
		t.Errorf("the refused --finish made the tag")
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != main {
		t.Errorf("the refused --finish moved main")
	}
}
