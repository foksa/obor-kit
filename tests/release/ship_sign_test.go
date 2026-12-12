//go:build release

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// make ship on a held (signed) release: scripts/sign signs the two darwin files in the scratch worktree, notarizes
// them, and scripts/release --finish tags; then ship goes on as for any tagged release. codesign, security and xcrun
// are stubs on PATH (no keychain, no network): a file the codesign stub signs ends in a "signed:<identifier>" line,
// and the xcrun stub's notarytool answers from files in its state dir.

// notary is the stubs' state dir and log, outside the repo so the release's clean-tree check still holds.
type notary struct {
	bin   string // the stubs: codesign, security, xcrun
	state string // status (wait's answer, default Accepted), submits (a counter), submit-fail (submit fails with its text), zipped, identities, no-profile,
	// fail-copyback-add, fail-main-update (the git wrapper's injected finish failures)
	log string // one line per stub call
}

const testIdentities = `  1) 1111111111111111111111111111111111111111 "Apple Development: Test Person (AAAAAAAAAA)"
  2) 2222222222222222222222222222222222222222 "Developer ID Application: Test Person (BBBBBBBBBB)"
     2 valid identities found
`

func newNotary(t *testing.T, base string) *notary {
	t.Helper()
	n := &notary{bin: filepath.Join(base, "notarybin"), state: filepath.Join(base, "notary"), log: filepath.Join(base, "notary.log")}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("precondition: git on PATH for the wrapper stub: %v", err)
	}
	writeFile(t, filepath.Join(n.state, "identities"), testIdentities)
	writeExec(t, filepath.Join(n.bin, "codesign"), `#!/bin/sh
echo "codesign $*" >> "`+n.log+`"
f=
for a in "$@"; do f=$a; done
m=$f
[ -d "$f" ] && m="$f/Contents/_CodeSignature/CodeResources"
id=$(sed -n 's/^signed://p' "$m" 2> /dev/null | tail -n 1)
team=$(sed -n 's/^team://p' "$m" 2> /dev/null | tail -n 1)
case " $* " in
  *" --remove-signature "*)
    sed '/^signed:/d' "$f" > "$f.stubtmp" && mv "$f.stubtmp" "$f" ;;
  *" --sign "*)
    ident= prev=
    for a in "$@"; do [ "$prev" != --identifier ] || ident=$a; prev=$a; done
    printf 'signed:%s\n' "$ident" >> "$f" ;;
  *" --check-notarization "*) echo "$f: no usable notarization ticket" >&2; exit 3 ;;
  *" --verify "*) [ -n "$id" ] || { echo "$f: code object is not signed at all" >&2; exit 1; } ;;
  *" -dv "*) [ -n "$id" ] || { echo "$f: code object is not signed at all" >&2; exit 1; }; echo "Executable=$f" >&2; echo "Identifier=$id" >&2; echo "TeamIdentifier=${team:-TESTTEAM}" >&2 ;;
  *) echo "codesign stub: unexpected $*" >&2; exit 2 ;;
esac
`)
	writeExec(t, filepath.Join(n.bin, "security"), `#!/bin/sh
echo "security $*" >> "`+n.log+`"
cat "`+n.state+`/identities"
`)
	// wait: In Progress exits 1 (a timeout); Invalid exits 0, so a script that trusted the exit code would go on.
	writeExec(t, filepath.Join(n.bin, "xcrun"), `#!/bin/sh
echo "xcrun $*" >> "`+n.log+`"
st="`+n.state+`"
[ "$1" = notarytool ] || exit 2
case $2 in
  history) [ ! -f "$st/no-profile" ] || { echo "No Keychain password item found for profile: obor-notary" >&2; exit 1; } ;;
  submit)
    k=$(( $(cat "$st/submits" 2> /dev/null || echo 0) + 1 ))
    echo "$k" > "$st/submits"
    if [ -f "$st/submit-fail" ]; then cat "$st/submit-fail"; exit 1; fi
    unzip -Z1 "$3" >> "$st/zipped"
    printf '{"message":"Successfully uploaded file","path":"%s","id":"sub-%s"}\n' "$3" "$k" ;;
  wait)
    s=$(cat "$st/status" 2> /dev/null || echo Accepted)
    printf '{"id":"%s","status":"%s","message":"Processing complete"}\n' "$3" "$s"
    [ "$s" != "In Progress" ] || exit 1 ;;
  *) echo "xcrun stub: unexpected $*" >&2; exit 2 ;;
esac
`)
	// git delegates to the real git, except a flagged `git add bin/checksums.txt` (the copy-back's own add: two
	// arguments, not the scratch tag commit's) or a flagged update-ref of main, which fail: the injected
	// interruptions of a finish after the tag (the resume tests below flag them, then clear them). It logs
	// nothing: the log above counts the sign and notary calls.
	writeExec(t, filepath.Join(n.bin, "git"), `#!/bin/sh
st="`+n.state+`"
if [ -f "$st/fail-copyback-add" ] && [ "$1" = add ] && [ "$2" = bin/checksums.txt ] && [ "$#" = 2 ]; then
  echo "injected failure: git add bin/checksums.txt" >&2
  exit 1
fi
if [ -f "$st/fail-main-update" ] && [ "$1" = update-ref ]; then
  for a in "$@"; do
    [ "$a" != refs/heads/main ] || { echo "injected failure: git update-ref refs/heads/main" >&2; exit 1; }
  done
fi
exec "`+realGit+`" "$@"
`)
	return n
}

// calls is the stub log's lines that contain s.
func (n *notary) calls(t *testing.T, s string) []string {
	t.Helper()
	b, err := os.ReadFile(n.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, s) {
			out = append(out, l)
		}
	}
	return out
}

func (n *notary) setStatus(t *testing.T, s string) {
	t.Helper()
	writeFile(t, filepath.Join(n.state, "status"), s+"\n")
}

// failSubmit makes the xcrun stub's submit print text on stdout and exit 1.
func (n *notary) failSubmit(t *testing.T, text string) {
	t.Helper()
	writeFile(t, filepath.Join(n.state, "submit-fail"), text+"\n")
}

// failGit flags the git wrapper to fail the named step (fail-copyback-add, fail-main-update) until clearGitFailure.
func (n *notary) failGit(t *testing.T, flag string) {
	t.Helper()
	writeFile(t, filepath.Join(n.state, flag), "")
}

// clearGitFailure removes a failGit flag: the step succeeds again (the transient failure is gone).
func (n *notary) clearGitFailure(t *testing.T, flag string) {
	t.Helper()
	if err := os.Remove(filepath.Join(n.state, flag)); err != nil {
		t.Fatal(err)
	}
}

// env is base with the stubs first on PATH and no SIGN or OBOR_SIGN_IDENTITY (the defaults: a signed release, the
// partial identity name).
func (n *notary) env(base []string) []string {
	var env []string
	for _, kv := range base {
		switch {
		case strings.HasPrefix(kv, "SIGN="), strings.HasPrefix(kv, "OBOR_SIGN_IDENTITY="):
			continue
		case strings.HasPrefix(kv, "PATH="):
			kv = "PATH=" + n.bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
		env = append(env, kv)
	}
	return env
}

// heldShip is a ship fixture whose 1.2.4 is held by make release (signed mode) on a staging branch; it returns the
// stubs and main's sha before the release.
func heldShip(t *testing.T) (*shipFixture, *notary, string) {
	t.Helper()
	f := newShipFixture(t)
	n := newNotary(t, f.Base)
	f.Git(f.Root, "checkout", "-q", "-b", "staging")
	main := f.Git(f.Root, "rev-parse", "refs/heads/main")
	cmd := exec.Command("make", "-s", "-C", f.Root, "release", "V=1.2.4")
	cmd.Env = n.env(f.env())
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), holdLine) {
		t.Fatalf("precondition: make release V=1.2.4 holds (err %v):\n%s", err, out)
	}
	if f.hasTag("v1.2.4") {
		t.Fatalf("precondition: the hold made no tag")
	}
	return f, n, main
}

// ship runs make ship with the stubs.
func (f *shipFixture) shipSigned(t *testing.T, n *notary) (string, bool) {
	t.Helper()
	cmd := exec.Command("make", "-s", "-C", f.Root, "ship")
	cmd.Env = n.env(f.env())
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// darwinFiles is the held build's two darwin files in the scratch worktree, by its physical path (the one ship names).
func (f *shipFixture) darwinFiles(t *testing.T) []string {
	t.Helper()
	scratch, err := filepath.EvalSymlinks(f.scratch("1.2.4"))
	if err != nil {
		t.Fatalf("precondition: the held build's scratch worktree: %v", err)
	}
	return []string{
		filepath.Join(scratch, "dist", "obor-1.2.4-darwin-arm64"),
		filepath.Join(scratch, "dist", "obor-1.2.4-darwin-amd64"),
	}
}

// notFinished asserts a ship that stopped before the tag: no tag, main where it was, nothing pushed, nothing installed.
func (f *shipFixture) notFinished(t *testing.T, main string) {
	t.Helper()
	if f.hasTag("v1.2.4") {
		t.Errorf("the ship made the tag v1.2.4")
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != main {
		t.Errorf("the ship moved main from %s to %s", main, got)
	}
	if exec.Command("git", "-C", f.origin, "rev-parse", "-q", "--verify", "refs/tags/v1.2.4").Run() == nil {
		t.Errorf("the ship pushed v1.2.4")
	}
	if f.Exists(f.instlog) {
		t.Errorf("the ship ran install.sh")
	}
}

// The held release: both darwin files signed with the identifier, hardened runtime and a timestamp (the linux files
// not), one submission of a zip of the two, a wait on its id, then --finish tags with the signed sums and ship pushes,
// publishes and installs.
func TestShipSignsNotarizesAndFinishesAHeldRelease(t *testing.T) {
	t.Parallel()
	f, n, _ := heldShip(t)
	files := f.darwinFiles(t) // the scratch worktree goes once the ship finishes

	out, failed := f.shipSigned(t, n)
	if failed {
		t.Fatalf("make ship on the held release failed:\n%s", out)
	}
	signs := n.calls(t, "codesign --force --sign")
	if len(signs) != 2 {
		t.Errorf("codesign signed %d times, want the two darwin files once each:\n%s", len(signs), strings.Join(signs, "\n"))
	}
	for _, p := range files {
		want := "codesign --force --sign Developer ID Application --identifier dev.foksa.obor --options runtime --timestamp " + p
		if len(n.calls(t, want)) != 1 {
			t.Errorf("no %q:\n%s", want, strings.Join(signs, "\n"))
		}
	}
	if got := n.calls(t, "linux"); len(got) != 0 {
		t.Errorf("a linux file went to codesign or the notary: %v", got)
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 1 || strings.Contains(got[0], "--wait") {
		t.Errorf("notarytool submit calls = %v, want one without --wait", got)
	}
	if got := strings.Fields(readFile(t, filepath.Join(n.state, "zipped"))); strings.Join(got, " ") != "obor-1.2.4-darwin-arm64 obor-1.2.4-darwin-amd64" {
		t.Errorf("the submitted zip holds %v, want the two darwin files", got)
	}
	if got := n.calls(t, "notarytool wait sub-1 --keychain-profile obor-notary --timeout 2h"); len(got) != 1 {
		t.Errorf("no wait on the submission's id sub-1 with the 2h bound:\n%s", readFile(t, n.log))
	}
	if !f.hasTag("v1.2.4") {
		t.Fatalf("make ship made no tag:\n%s", out)
	}
	tagcat := f.Git(f.Root, "show", "v1.2.4:bin/checksums.txt")
	for _, a := range []string{"obor-1.2.4-darwin-arm64", "obor-1.2.4-darwin-amd64"} {
		p := filepath.Join(f.Root, "dist", a)
		if !strings.HasSuffix(readFile(t, p), "signed:dev.foksa.obor\n") {
			t.Errorf("this checkout's %s is not the signed file", a)
		}
		if line := fileSum(t, p) + "  dist/" + a; !strings.Contains(tagcat, line) {
			t.Errorf("the tag's catalog lacks the signed file's line %q:\n%s", line, tagcat)
		}
	}
	if got, want := f.Git(f.origin, "rev-parse", "refs/tags/v1.2.4"), f.Git(f.Root, "rev-parse", "refs/tags/v1.2.4"); got != want {
		t.Errorf("origin's v1.2.4 = %s, want the local %s: ship did not go on to push", got, want)
	}
	if !f.Exists(f.instlog) {
		t.Errorf("ship did not go on to install:\n%s", out)
	}
}

// A wait that times out stops before the tag naming the kept id; the re-run signs nothing again, submits nothing, waits
// on that id and finishes.
func TestShipRerunAfterNotaryTimeoutWaitsOnTheKeptId(t *testing.T) {
	t.Parallel()
	f, n, main := heldShip(t)
	n.setStatus(t, "In Progress")

	out, failed := f.shipSigned(t, n)
	if !failed || !strings.Contains(out, "re-run make ship: it waits on sub-1") {
		t.Fatalf("a timed-out wait must stop naming the re-run and the id (failed %v):\n%s", failed, out)
	}
	f.notFinished(t, main)
	kept := filepath.Join(f.scratch("1.2.4"), "dist", "notary-submission")
	if got := readFile(t, kept); !strings.HasPrefix(got, "id sub-1\n") {
		t.Errorf("the kept submission file is %q, want id sub-1 first", got)
	}
	if len(n.calls(t, "codesign --force --sign")) != 2 {
		t.Fatalf("precondition: the first ship signed both darwin files:\n%s", readFile(t, n.log))
	}

	n.setStatus(t, "Accepted")
	out, failed = f.shipSigned(t, n)
	if failed {
		t.Fatalf("the re-run failed:\n%s", out)
	}
	if got := n.calls(t, "codesign --force --sign"); len(got) != 2 {
		t.Errorf("the re-run signed again (%d sign calls in all, want the first ship's 2)", len(got))
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 1 {
		t.Errorf("the re-run submitted again: %v", got)
	}
	if got := n.calls(t, "notarytool wait sub-1 "); len(got) != 2 {
		t.Errorf("waits on sub-1 = %d, want one per run:\n%s", len(got), readFile(t, n.log))
	}
	if !f.hasTag("v1.2.4") {
		t.Errorf("the re-run made no tag:\n%s", out)
	}
}

// A kept id whose files changed since (their sums differ) is discarded: the re-run submits again and waits on the new id.
func TestShipResubmitsWhenTheKeptFilesChanged(t *testing.T) {
	t.Parallel()
	f, n, _ := heldShip(t)
	n.setStatus(t, "In Progress")
	if out, failed := f.shipSigned(t, n); !failed || !strings.Contains(out, "it waits on sub-1") {
		t.Fatalf("precondition: the first ship times out on sub-1 (failed %v):\n%s", failed, out)
	}
	// Still a file that verifies with dev.foksa.obor (so sign skips it), with other bytes.
	fh, err := os.OpenFile(f.darwinFiles(t)[0], os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString("other bytes\nsigned:dev.foksa.obor\n"); err != nil {
		t.Fatal(err)
	}
	fh.Close()

	n.setStatus(t, "Accepted")
	out, failed := f.shipSigned(t, n)
	if failed {
		t.Fatalf("the re-run failed:\n%s", out)
	}
	if !strings.Contains(out, "the kept submission sub-1 is for other bytes: discarded") {
		t.Errorf("the re-run does not say it discarded sub-1:\n%s", out)
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 2 {
		t.Errorf("submits = %d, want a second one for the changed files", len(got))
	}
	if got := n.calls(t, "notarytool wait sub-2 "); len(got) != 1 {
		t.Errorf("no wait on the new id sub-2:\n%s", readFile(t, n.log))
	}
	if !f.hasTag("v1.2.4") {
		t.Errorf("the re-run made no tag:\n%s", out)
	}
}

// Invalid (here with exit 0) stops before the tag, prints the notarytool log command, and removes the kept
// submission and both signatures, so a re-run (now Accepted) signs twice, submits once more and tags.
func TestShipInvalidNotarizationStopsBeforeTheTag(t *testing.T) {
	t.Parallel()
	f, n, main := heldShip(t)
	files := f.darwinFiles(t)
	n.setStatus(t, "Invalid")

	out, failed := f.shipSigned(t, n)
	if !failed {
		t.Fatalf("an Invalid notarization must fail the ship:\n%s", out)
	}
	if !strings.Contains(out, "notarization sub-1 is Invalid: see xcrun notarytool log sub-1 --keychain-profile obor-notary") {
		t.Errorf("the refusal does not print the log command:\n%s", out)
	}
	if !strings.Contains(out, "the signatures are removed: fix the cause (`sh scripts/sign --check` shows the identity), then re-run make ship: it signs and submits again") {
		t.Errorf("the refusal does not say the signatures are removed and to fix the cause and re-run:\n%s", out)
	}
	if len(n.calls(t, "notarytool wait sub-1")) != 1 {
		t.Fatalf("precondition: the ship waited on sub-1:\n%s", readFile(t, n.log))
	}
	if got := n.calls(t, "codesign --remove-signature"); len(got) != 2 {
		t.Errorf("codesign removed the signature %d times, want both darwin files:\n%s", len(got), strings.Join(got, "\n"))
	}
	kept := filepath.Join(f.scratch("1.2.4"), "dist", "notary-submission")
	if f.Exists(kept) {
		t.Errorf("the kept submission %s is still there after the rejection:\n%s", kept, readFile(t, kept))
	}
	for _, p := range files {
		cmd := exec.Command("codesign", "--verify", "--strict", p)
		cmd.Env = n.env(f.env())
		if b, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("%s still verifies after its signature was removed:\n%s", p, b)
		}
	}
	f.notFinished(t, main)
	if got := n.calls(t, "codesign --force --sign"); len(got) != 2 {
		t.Fatalf("precondition: the first ship signed both darwin files:\n%s", readFile(t, n.log))
	}

	n.setStatus(t, "Accepted")
	out, failed = f.shipSigned(t, n)
	if failed {
		t.Fatalf("the re-run after fixing the cause failed:\n%s", out)
	}
	if got := n.calls(t, "codesign --force --sign"); len(got) != 4 {
		t.Errorf("signs = %d, want the re-run to sign both files again (2 + 2):\n%s", len(got), strings.Join(got, "\n"))
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 2 {
		t.Errorf("submits = %d, want the re-run to submit once more (2 in all):\n%s", len(got), strings.Join(got, "\n"))
	}
	if got := n.calls(t, "notarytool wait sub-2 "); len(got) != 1 {
		t.Errorf("no wait on the new submission sub-2:\n%s", readFile(t, n.log))
	}
	if !f.hasTag("v1.2.4") {
		t.Errorf("the re-run made no tag:\n%s", out)
	}
}

// A submit that exits 1 with text on stdout: the FAIL line carries that text, and nothing is waited on, kept or tagged.
func TestShipSubmitFailureCarriesItsOutput(t *testing.T) {
	t.Parallel()
	f, n, main := heldShip(t)
	text := "submit failed: the network is unreachable (stub)"
	n.failSubmit(t, text)

	out, failed := f.shipSigned(t, n)
	if !failed {
		t.Fatalf("a submit that exits 1 must fail the ship:\n%s", out)
	}
	want := "xcrun notarytool submit returned no id (output: " + text + ")"
	if !strings.Contains(out, want) {
		t.Errorf("the FAIL line does not carry the submit's output %q:\n%s", want, out)
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 1 {
		t.Fatalf("precondition: the ship submitted once:\n%s", readFile(t, n.log))
	}
	if got := n.calls(t, "notarytool wait"); len(got) != 0 {
		t.Errorf("the failed submit was waited on: %v", got)
	}
	kept := filepath.Join(f.scratch("1.2.4"), "dist", "notary-submission")
	if f.Exists(kept) {
		t.Errorf("a failed submit kept a submission:\n%s", readFile(t, kept))
	}
	f.notFinished(t, main)
}

// A merge since the held build that makes it stale (scripts/release's rule: code, or this release's own notes)
// refuses before anything is signed or submitted, naming the merge and the repair.
func TestShipRefusesAStaleHeldBuildBeforeSigning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, path string }{
		{"code merge", "cmd/obor/fix.go"},
		{"release notes merge", "docs/releases/v1.2.4.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, n, main := heldShip(t)
			f.Git(f.Root, "checkout", "-q", "-b", "task/T-9")
			writeFile(t, filepath.Join(f.Root, tc.path), "a change after the build\n")
			f.Git(f.Root, "add", "-A")
			f.Git(f.Root, "commit", "-q", "-m", "a change")
			f.Git(f.Root, "checkout", "-q", "staging")
			f.Git(f.Root, "merge", "-q", "--no-ff", "-m", "Merge T-9: a change", "task/T-9")

			out, failed := f.shipSigned(t, n)
			if !failed || !strings.Contains(out, "merged since the held build of 1.2.4") ||
				!strings.Contains(out, "T-9; make release V=1.2.4 builds it again (nothing is signed)") {
				t.Fatalf("ship must refuse the stale build naming T-9 and make release (failed %v):\n%s", failed, out)
			}
			if got := n.calls(t, "codesign --force --sign"); len(got) != 0 {
				t.Errorf("the refused ship signed: %v", got)
			}
			if got := n.calls(t, "notarytool"); len(got) != 0 {
				t.Errorf("the refused ship called the notary: %v", got)
			}
			f.notFinished(t, main)
		})
	}
}

// scripts/sign --check signs nothing and reports what it found, or the one thing missing: the identity, the profile.
func TestSignCheck(t *testing.T) {
	t.Parallel()
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "sign"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, identities string
		noProfile        bool
		failed           bool
		want, not        string
	}{
		{name: "ready", identities: testIdentities,
			want: "sign: identity: Developer ID Application: Test Person (BBBBBBBBBB) (OBOR_SIGN_IDENTITY 'Developer ID Application')\nsign: notary profile: obor-notary answers\n"},
		{name: "missing identity", identities: `  1) 1111111111111111111111111111111111111111 "Apple Development: Test Person (AAAAAAAAAA)"` + "\n",
			failed: true, want: "FAIL missing: no codesigning identity matches 'Developer ID Application'", not: "profile"},
		{name: "missing profile", identities: testIdentities, noProfile: true,
			failed: true, want: "FAIL missing: the notary profile obor-notary does not answer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			n := newNotary(t, base)
			writeFile(t, filepath.Join(n.state, "identities"), tc.identities)
			if tc.noProfile {
				writeFile(t, filepath.Join(n.state, "no-profile"), "")
			}
			cmd := exec.Command("sh", script, "--check")
			cmd.Dir = base
			cmd.Env = n.env(os.Environ())
			b, err := cmd.CombinedOutput()
			out := string(b)
			if (err != nil) != tc.failed || !strings.Contains(out, tc.want) {
				t.Errorf("--check (failed %v, want %v) does not print %q:\n%s", err != nil, tc.failed, tc.want, out)
			}
			if tc.not != "" && strings.Contains(out, tc.not) {
				t.Errorf("--check names more than the one missing thing (%q):\n%s", tc.not, out)
			}
			if len(n.calls(t, "security find-identity -v -p codesigning")) != 1 {
				t.Errorf("--check did not ask security for the codesigning identities:\n%s", out)
			}
			if got := n.calls(t, "codesign "); len(got) != 0 {
				t.Errorf("--check ran codesign: %v", got)
			}
		})
	}
}

// A finish interrupted at the copy-back (its git add fails after the tag): the re-run resumes the finish -- the
// copy-back and the main move -- without signing or submitting again, then goes on to push, publish and install.
func TestShipResumesFinishInterruptedAtCopyBack(t *testing.T) {
	t.Parallel()
	f, n, main := heldShip(t)
	n.failGit(t, "fail-copyback-add")

	out, failed := f.shipSigned(t, n)
	if !failed {
		t.Fatalf("a ship whose finish fails at the copy-back must fail:\n%s", out)
	}
	if !strings.Contains(out, "re-run make ship") {
		t.Fatalf("the interrupted ship must tell the owner to re-run make ship:\n%s", out)
	}
	if !f.hasTag("v1.2.4") {
		t.Fatalf("precondition: the interrupted finish made the tag:\n%s", out)
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != main {
		t.Fatalf("precondition: the interrupted finish moved main from %s to %s", main, got)
	}
	if subjects := f.Git(f.Root, "log", "--first-parent", "--format=%s", "refs/heads/main"); strings.Contains(subjects, "checksums: v1.2.4") {
		t.Fatalf("precondition: main already has the checksums commit:\n%s", subjects)
	}
	if !f.Exists(f.scratch("1.2.4")) {
		t.Fatalf("precondition: the copy-back failure removed the scratch worktree")
	}
	if len(n.calls(t, "codesign --force --sign")) != 2 || len(n.calls(t, "notarytool submit")) != 1 {
		t.Fatalf("precondition: the first ship signed twice and submitted once:\n%s", readFile(t, n.log))
	}

	n.clearGitFailure(t, "fail-copyback-add")
	out, failed = f.shipSigned(t, n)
	if failed {
		t.Fatalf("the re-run must resume the finish and ship:\n%s", out)
	}
	if !strings.Contains(out, "resuming the finish") {
		t.Errorf("the re-run does not say it resumed the finish:\n%s", out)
	}
	if got := n.calls(t, "codesign --force --sign"); len(got) != 2 {
		t.Errorf("the re-run signed again (%d sign calls in all, want the first ship's 2)", len(got))
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 1 {
		t.Errorf("the re-run submitted again: %v", got)
	}
	if got := n.calls(t, "notarytool wait "); len(got) != 1 {
		t.Errorf("the re-run waited on a submission again (%d waits in all, want the first ship's 1):\n%s", len(got), readFile(t, n.log))
	}
	if subjects := f.Git(f.Root, "log", "--first-parent", "--format=%s", "refs/heads/main"); !strings.Contains(subjects, "checksums: v1.2.4") {
		t.Errorf("main has no 'checksums: v1.2.4' commit after the re-run:\n%s", subjects)
	}
	if f.Exists(f.scratch("1.2.4")) {
		t.Errorf("the resumed finish left the scratch worktree")
	}
	if got, want := f.Git(f.origin, "rev-parse", "refs/heads/main"), f.Git(f.Root, "rev-parse", "refs/heads/main"); got != want {
		t.Errorf("origin's main = %s, want the local %s: the re-run did not go on to push", got, want)
	}
	if got, want := f.Git(f.origin, "rev-parse", "refs/tags/v1.2.4"), f.Git(f.Root, "rev-parse", "refs/tags/v1.2.4"); got != want {
		t.Errorf("origin's v1.2.4 = %s, want the local %s: the re-run did not go on to push", got, want)
	}
	if !f.Exists(f.instlog) {
		t.Errorf("the re-run did not go on to install:\n%s", out)
	}
}

// A finish interrupted at the main move (its update-ref of main fails after the copy-back, scratch already gone):
// the re-run resumes the finish -- the main move -- without signing or submitting again, then ships as above.
func TestShipResumesFinishInterruptedAtMainMove(t *testing.T) {
	t.Parallel()
	f, n, main := heldShip(t)
	n.failGit(t, "fail-main-update")

	out, failed := f.shipSigned(t, n)
	if !failed {
		t.Fatalf("a ship whose finish fails at the main move must fail:\n%s", out)
	}
	if !strings.Contains(out, "re-run make ship") {
		t.Fatalf("the interrupted ship must tell the owner to re-run make ship:\n%s", out)
	}
	if !f.hasTag("v1.2.4") {
		t.Fatalf("precondition: the interrupted finish made the tag:\n%s", out)
	}
	if got := f.Git(f.Root, "rev-parse", "refs/heads/main"); got != main {
		t.Fatalf("precondition: the interrupted finish moved main from %s to %s", main, got)
	}
	if subjects := f.Git(f.Root, "log", "--first-parent", "--format=%s", "refs/heads/main"); strings.Contains(subjects, "checksums: v1.2.4") {
		t.Fatalf("precondition: main already has the checksums commit:\n%s", subjects)
	}
	if got := f.Git(f.Root, "log", "-1", "--format=%s"); got != "checksums: v1.2.4" {
		t.Fatalf("precondition: the copy-back commit is not HEAD (got %q)", got)
	}
	if f.Exists(f.scratch("1.2.4")) {
		t.Fatalf("precondition: the scratch worktree is still there after the copy-back")
	}
	if len(n.calls(t, "codesign --force --sign")) != 2 || len(n.calls(t, "notarytool submit")) != 1 {
		t.Fatalf("precondition: the first ship signed twice and submitted once:\n%s", readFile(t, n.log))
	}

	n.clearGitFailure(t, "fail-main-update")
	out, failed = f.shipSigned(t, n)
	if failed {
		t.Fatalf("the re-run must resume the finish and ship:\n%s", out)
	}
	if !strings.Contains(out, "resuming the finish") {
		t.Errorf("the re-run does not say it resumed the finish:\n%s", out)
	}
	if got := n.calls(t, "codesign --force --sign"); len(got) != 2 {
		t.Errorf("the re-run signed again (%d sign calls in all, want the first ship's 2)", len(got))
	}
	if got := n.calls(t, "notarytool submit"); len(got) != 1 {
		t.Errorf("the re-run submitted again: %v", got)
	}
	if got := n.calls(t, "notarytool wait "); len(got) != 1 {
		t.Errorf("the re-run waited on a submission again (%d waits in all, want the first ship's 1):\n%s", len(got), readFile(t, n.log))
	}
	if got, want := f.Git(f.Root, "rev-parse", "refs/heads/main"), f.Git(f.Root, "rev-parse", "HEAD"); got != want {
		t.Errorf("main = %s, want HEAD %s (the checksums commit): the re-run did not move main", got, want)
	}
	if got, want := f.Git(f.origin, "rev-parse", "refs/heads/main"), f.Git(f.Root, "rev-parse", "refs/heads/main"); got != want {
		t.Errorf("origin's main = %s, want the local %s: the re-run did not go on to push", got, want)
	}
	if got, want := f.Git(f.origin, "rev-parse", "refs/tags/v1.2.4"), f.Git(f.Root, "rev-parse", "refs/tags/v1.2.4"); got != want {
		t.Errorf("origin's v1.2.4 = %s, want the local %s: the re-run did not go on to push", got, want)
	}
	if !f.Exists(f.instlog) {
		t.Errorf("the re-run did not go on to install:\n%s", out)
	}
}
