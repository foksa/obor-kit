//go:build release

package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// conformance-live (commands.conformance_live, the nightly's non-gating line): the agent CLIs update themselves, so
// each kind's live conformance tier runs only when `<kind> --version` differs from the version its last green live
// run recorded, and the command prints the one line the nightly shows, one part per kind. No live tier is ever run
// here: make is a stub that logs its argv and prints a conformance summary, the tools are fakes that print a version,
// and git is a stub that answers the common-dir lookup.
//
// conformanceLiveFixture is a plain project dir (no git) for `make conformance-live`: the tree's Makefile and
// scripts/conformance-live in it, its records under .obor/state (which the script finds through git), a stub make (a
// live-fail file in Base makes it fail, a live-skip file makes every row skip; it logs each call's argv and
// CONF_OPENCODE_MODEL), a stub dir where a test writes its tool versions, and the stub git that answers the common-dir
// path.
type conformanceLiveFixture struct {
	Base    string // the test's temp dir
	Root    string // the plain project dir, <Base>/proj
	stub    string // the stub dir: first on PATH
	makeLog string // the stub make's argv, one line per call
	confLog string // each stub make call's argv and CONF_OPENCODE_MODEL, one line per call
}

func newConformanceLiveFixture(t *testing.T) *conformanceLiveFixture {
	t.Helper()
	base := t.TempDir()
	f := &conformanceLiveFixture{Base: base, Root: filepath.Join(base, "proj"), stub: filepath.Join(base, "stub"),
		makeLog: filepath.Join(base, "make.log"), confLog: filepath.Join(base, "conf.log")}
	writeFile(t, f.Path("Makefile"), string(treeFile(t, "Makefile")))
	writeFile(t, f.Path("VERSION"), "1.2.3\n")
	writeExec(t, f.Path("scripts/conformance-live"), string(treeFile(t, "scripts/conformance-live")))
	f.git(t, ".git")
	writeExec(t, filepath.Join(f.stub, "make"), `#!/bin/sh
echo "$*" >> "`+f.makeLog+`"
printf '%s|%s\n' "$*" "${CONF_OPENCODE_MODEL-}" >> "`+f.confLog+`"
if [ -f "`+filepath.Join(f.Base, "live-skip")+`" ]; then
  echo "conformance: 0 pass, 0 fail, 13 skip, 0 warn"
  exit 0
fi
if [ -f "`+filepath.Join(f.Base, "live-fail")+`" ]; then
  echo "conformance: 9 pass, 1 fail, 0 skip, 0 warn"
  echo "make: *** [conformance] Error 1" >&2
  exit 1
fi
if [ -f "`+filepath.Join(f.Base, "live-warn")+`" ]; then
  echo "conformance: 9 pass, 0 fail, 0 skip, 3 warn"
  exit 0
fi
echo "conformance: 9 pass, 0 fail, 0 skip, 0 warn"
`)
	return f
}

// git writes the fixture's stub git, which answers `rev-parse --git-common-dir` with common: `.git` for the plain
// project dir, as a main checkout answers it, or the main checkout's absolute .git path for a lane worktree.
func (f *conformanceLiveFixture) git(t *testing.T, common string) {
	t.Helper()
	writeExec(t, filepath.Join(f.stub, "git"), `#!/bin/sh
[ "$*" = "rev-parse --git-common-dir" ] || { echo "stub git: $*" >&2; exit 1; }
echo '`+common+`'
`)
}

// Path is rel in the fixture's project dir (an absolute rel as it is).
func (f *conformanceLiveFixture) Path(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(f.Root, rel)
}

// Read is the fixture file rel, "" when it does not exist.
func (f *conformanceLiveFixture) Read(rel string) string {
	b, _ := os.ReadFile(f.Path(rel))
	return string(b)
}

// Exists reports whether the fixture file rel exists.
func (f *conformanceLiveFixture) Exists(rel string) bool {
	_, err := os.Lstat(f.Path(rel))
	return err == nil
}

// tool writes the fixture's stub kind, whose --version prints line.
func (f *conformanceLiveFixture) tool(t *testing.T, kind, line string) {
	t.Helper()
	writeExec(t, filepath.Join(f.stub, kind), "#!/bin/sh\necho '"+line+"'\n")
}

// record writes kind's last green live version.
func (f *conformanceLiveFixture) record(t *testing.T, kind, version string) {
	t.Helper()
	writeFile(t, f.Path(".obor/state/"+kind+"-live-version"), version+"\n")
}

// recorded is the version kind's live tier last recorded, "" when none did.
func (f *conformanceLiveFixture) recorded(kind string) string {
	return f.Read(".obor/state/" + kind + "-live-version")
}

// baselineTools writes the five agent CLI stubs at their baseline versions.
func (f *conformanceLiveFixture) baselineTools(t *testing.T) {
	t.Helper()
	f.tool(t, "claude", "2.1.352 (Claude Code)")
	f.tool(t, "codex", "codex-cli 0.167.0")
	f.tool(t, "opencode", "2.2.0")
	f.tool(t, "agy", "1.5.14")
	f.tool(t, "pi", "1.7.0")
}

// baselineRecords writes the five kinds' last green live versions at their baseline versions.
func (f *conformanceLiveFixture) baselineRecords(t *testing.T) {
	t.Helper()
	for kind, version := range map[string]string{"claude": "2.1.352", "codex": "0.167.0", "opencode": "2.2.0",
		"agy": "1.5.14", "pi": "1.7.0"} {
		f.record(t, kind, version)
	}
}

// agentKinds are the kinds the script runs, in its order.
var agentKinds = []string{"claude", "codex", "opencode", "agy", "pi"}

// env is the fixture's environment: the stub dir first on PATH, then the test's own PATH without every directory that
// holds one of the agent CLIs (the script must see the stub, or none, never the machine's), and no ambient
// CONF_OPENCODE_MODEL.
func (f *conformanceLiveFixture) env(t *testing.T) []string {
	t.Helper()
	var env []string
	for _, kv := range plainMakeEnv() {
		if strings.HasPrefix(kv, "CONF_OPENCODE_MODEL=") {
			continue
		}
		if !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	path := []string{f.stub}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir != "" && !hasTool(dir, agentKinds...) {
			path = append(path, dir)
		}
	}
	return append(env, "PATH="+strings.Join(path, string(os.PathListSeparator)))
}

// hasTool reports whether dir holds an executable of any name.
func hasTool(dir string, names ...string) bool {
	for _, name := range names {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

// live runs `make -s conformance-live` in the fixture with env: the real make (found on the test process's PATH, the
// recipe's `make` is the stub) and the fixture's own PATH.
func (f *conformanceLiveFixture) live(t *testing.T, env []string) (string, bool) {
	t.Helper()
	makePath, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make: %v", err)
	}
	cmd := exec.Command(makePath, "-s", "-C", f.Root, "conformance-live")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// shell is sh -c cmd in env: how a test asks the fixture's PATH what a command resolves to.
func shell(t *testing.T, env []string, cmdline string) (string, bool) {
	t.Helper()
	cmd := exec.Command("sh", "-c", cmdline)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err == nil
}

// wantVersion asserts the precondition that env's PATH finds the fixture's kind printing line.
func (f *conformanceLiveFixture) wantVersion(t *testing.T, env []string, kind, line string) {
	t.Helper()
	got, ok := shell(t, env, kind+" --version")
	if !ok || got != line {
		t.Fatalf("precondition: %s --version = %q (ok %v), want the fixture's %q", kind, got, ok, line)
	}
}

const unchangedSummary = "claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
	"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.14 unchanged, live tier skipped; " +
	"pi 1.7.0 unchanged, live tier skipped"

func TestOborKitConformanceLive(t *testing.T) {
	t.Parallel()
	t.Run("the versions their last runs recorded: one skip line, no make", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		env := f.env(t)
		f.wantVersion(t, env, "claude", "2.1.352 (Claude Code)")
		f.wantVersion(t, env, "agy", "1.5.14")
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("make conformance-live failed on unchanged versions:\n%s", out)
		}
		want := "conformance_live: " + unchangedSummary
		if got := strings.TrimSpace(out); got != want {
			t.Errorf("output %q, want %q", got, want)
		}
		if f.Exists(f.makeLog) {
			t.Errorf("the live tier ran on unchanged versions: make %q", readFileOr(f.makeLog))
		}
		for kind, version := range map[string]string{"claude": "2.1.352", "codex": "0.167.0", "opencode": "2.2.0",
			"agy": "1.5.14", "pi": "1.7.0"} {
			if got := f.recorded(kind); got != version+"\n" {
				t.Errorf("%s's record is %q, want the version it held", kind, got)
			}
		}
	})
	t.Run("a different version: the live tier, then the version recorded", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "agy", "1.5.15")
		env := f.env(t)
		f.wantVersion(t, env, "agy", "1.5.15")
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("make conformance-live failed:\n%s", out)
		}
		if got := strings.TrimSpace(readFileOr(f.makeLog)); got != "conformance TIER=live KIND=agy TURN=1" {
			t.Errorf("the live tier ran as make %q, want conformance TIER=live KIND=agy TURN=1", got)
		}
		if got := f.recorded("agy"); got != "1.5.15\n" {
			t.Errorf("agy's record is %q after the run, want the version it ran at", got)
		}
		want := "conformance_live: claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
			"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.15 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"pi 1.7.0 unchanged, live tier skipped"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
	})
	t.Run("claude, codex and opencode changes: each runs its own live tier and records", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "claude", "2.1.353 (Claude Code)")
		f.tool(t, "codex", "codex-cli 0.168.0")
		f.tool(t, "opencode", "2.3.0")
		out, failed := f.live(t, f.env(t))
		if failed {
			t.Fatalf("make conformance-live failed:\n%s", out)
		}
		wantMake := "conformance TIER=live KIND=claude TURN=1\nconformance TIER=live KIND=codex TURN=1\n" +
			"conformance TIER=live KIND=opencode TURN=1"
		if got := strings.TrimSpace(readFileOr(f.makeLog)); got != wantMake {
			t.Errorf("the live tiers ran as make %q, want %q", got, wantMake)
		}
		for kind, version := range map[string]string{"claude": "2.1.353", "codex": "0.168.0", "opencode": "2.3.0"} {
			if got := f.recorded(kind); got != version+"\n" {
				t.Errorf("%s's record is %q after the run, want the version it ran at", kind, got)
			}
		}
		want := "conformance_live: claude 2.1.353 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"codex 0.168.0 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"opencode 2.3.0 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"agy 1.5.14 unchanged, live tier skipped; pi 1.7.0 unchanged, live tier skipped"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
	})
	t.Run("opencode runs with the first opencode model id in config", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "opencode", "2.3.0")
		writeFile(t, f.Path(".obor/config.json"), `{"version":2,"agents":{"models":{`+
			`"opus":{"kind":"claude","id":"opus"},`+
			`"a":{"kind":"opencode","id":""},`+
			`"first":{"kind":"opencode","id":"provider/first"},`+
			`"second":{"kind":"opencode","id":"provider/second"}}}}`)
		out, failed := f.live(t, f.env(t))
		if failed {
			t.Fatalf("make conformance-live failed:\n%s", out)
		}
		want := "conformance TIER=live KIND=opencode TURN=1|provider/first"
		if got := strings.TrimSpace(readFileOr(f.confLog)); got != want {
			t.Errorf("the opencode live tier ran as %q, want %q", got, want)
		}
	})
	t.Run("opencode with no model id runs without CONF_OPENCODE_MODEL", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "opencode", "2.3.0")
		writeFile(t, f.Path(".obor/config.json"), `{"version":2,"agents":{"models":{"opus":{"kind":"claude","id":"opus"}}}}`)
		env := append(f.env(t), "CONF_OPENCODE_MODEL=ambient")
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("make conformance-live failed:\n%s", out)
		}
		want := "conformance TIER=live KIND=opencode TURN=1|"
		if got := strings.TrimSpace(readFileOr(f.confLog)); got != want {
			t.Errorf("the opencode live tier ran as %q, want %q", got, want)
		}
	})
	t.Run("pi's version changed: pi's live tier runs, agy's not", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "pi", "1.7.1")
		env := f.env(t)
		f.wantVersion(t, env, "pi", "1.7.1")
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("make conformance-live failed:\n%s", out)
		}
		if got := strings.TrimSpace(readFileOr(f.makeLog)); got != "conformance TIER=live KIND=pi TURN=1" {
			t.Errorf("the live tier ran as make %q, want conformance TIER=live KIND=pi TURN=1", got)
		}
		if got := f.recorded("pi"); got != "1.7.1\n" {
			t.Errorf("pi's record is %q after the run, want the version it ran at", got)
		}
		want := "conformance_live: claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
			"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.14 unchanged, live tier skipped; " +
			"pi 1.7.1 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
	})
	t.Run("a live run with WARN lines: recorded, the summary counts them", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "agy", "1.5.15")
		writeFile(t, filepath.Join(f.Base, "live-warn"), "")
		out, failed := f.live(t, f.env(t))
		if failed {
			t.Fatalf("WARN lines must not fail the line:\n%s", out)
		}
		if got := f.recorded("agy"); got != "1.5.15\n" {
			t.Errorf("agy's record is %q after a run with WARNs, want the version it ran at", got)
		}
		want := "conformance_live: claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
			"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.15 live tier: conformance: 9 pass, 0 fail, 0 skip, 3 warn; " +
			"pi 1.7.0 unchanged, live tier skipped"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
	})
	t.Run("an all-skip live run: not recorded, the next run retries", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "agy", "1.5.15")
		writeFile(t, filepath.Join(f.Base, "live-skip"), "")
		env := f.env(t)
		f.wantVersion(t, env, "agy", "1.5.15")
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("an all-skip live run must not fail the line:\n%s", out)
		}
		if got := f.recorded("agy"); got != "1.5.14\n" {
			t.Errorf("agy's record is %q after an all-skip run at 1.5.15, want the version it held", got)
		}
		want := "conformance_live: claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
			"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.15 live tier not recorded: conformance: 0 pass, 0 fail, 13 skip, 0 warn; " +
			"pi 1.7.0 unchanged, live tier skipped"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
		// The record still names the old version, so the next run does not skip the tier: this one runs it and records.
		if err := os.Remove(filepath.Join(f.Base, "live-skip")); err != nil {
			t.Fatal(err)
		}
		out, failed = f.live(t, env)
		if failed {
			t.Fatalf("the next live run failed:\n%s", out)
		}
		if got := strings.Count(readFileOr(f.makeLog), "conformance TIER=live KIND=agy TURN=1\n"); got != 2 {
			t.Errorf("agy's live tier ran %d times, want the all-skip run and the retry", got)
		}
		if got := f.recorded("agy"); got != "1.5.15\n" {
			t.Errorf("agy's record is %q after the retry, want the version it ran at", got)
		}
		want = "conformance_live: claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
			"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.15 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"pi 1.7.0 unchanged, live tier skipped"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
	})
	t.Run("never run: every live tier, then every version recorded", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		for _, kind := range agentKinds {
			if f.Exists(".obor/state/" + kind + "-live-version") {
				t.Fatalf("precondition: the fixture has no recorded version for %s", kind)
			}
		}
		env := f.env(t)
		f.wantVersion(t, env, "claude", "2.1.352 (Claude Code)")
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("make conformance-live failed with no recorded version:\n%s", out)
		}
		want := "conformance TIER=live KIND=claude TURN=1\nconformance TIER=live KIND=codex TURN=1\n" +
			"conformance TIER=live KIND=opencode TURN=1\nconformance TIER=live KIND=agy TURN=1\n" +
			"conformance TIER=live KIND=pi TURN=1"
		if got := strings.TrimSpace(readFileOr(f.makeLog)); got != want {
			t.Errorf("the live tiers ran as make %q, want %q", got, want)
		}
		for kind, version := range map[string]string{"claude": "2.1.352", "codex": "0.167.0", "opencode": "2.2.0",
			"agy": "1.5.14", "pi": "1.7.0"} {
			if got := f.recorded(kind); got != version+"\n" {
				t.Errorf("%s's record is %q after the run, want the version it ran at", kind, got)
			}
		}
		wantLine := "conformance_live: claude 2.1.352 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"codex 0.167.0 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"opencode 2.2.0 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"agy 1.5.14 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn; " +
			"pi 1.7.0 live tier: conformance: 9 pass, 0 fail, 0 skip, 0 warn"
		if line := decisionLine(out); line != wantLine {
			t.Errorf("the line the nightly shows is %q, want %q", line, wantLine)
		}
	})
	t.Run("no tool: one skip line, no make", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		env := f.env(t)
		for _, kind := range agentKinds {
			if got, ok := shell(t, env, "command -v "+kind); ok {
				t.Fatalf("precondition: the fixture's PATH finds a %s at %q", kind, got)
			}
		}
		out, failed := f.live(t, env)
		if failed {
			t.Fatalf("make conformance-live failed with no tools:\n%s", out)
		}
		want := "conformance_live: claude not on PATH, live tier skipped; codex not on PATH, live tier skipped; " +
			"opencode not on PATH, live tier skipped; agy not on PATH, live tier skipped; pi not on PATH, live tier skipped"
		if got := strings.TrimSpace(out); got != want {
			t.Errorf("output %q, want %q", got, want)
		}
		if f.Exists(f.makeLog) {
			t.Errorf("the live tier ran with no tools: make %q", readFileOr(f.makeLog))
		}
		for _, kind := range agentKinds {
			if f.Exists(".obor/state/" + kind + "-live-version") {
				t.Errorf("%s's version was recorded: %q", kind, f.recorded(kind))
			}
		}
	})
	t.Run("a failed live run: the nightly's WARN line is the summary, the record unchanged", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		f.tool(t, "agy", "1.5.15")
		writeFile(t, filepath.Join(f.Base, "live-fail"), "")
		out, failed := f.live(t, f.env(t))
		if !failed {
			t.Fatalf("a failed live run must fail the line:\n%s", out)
		}
		want := "conformance_live: claude 2.1.352 unchanged, live tier skipped; codex 0.167.0 unchanged, live tier skipped; " +
			"opencode 2.2.0 unchanged, live tier skipped; agy 1.5.15 live tier not recorded: conformance: 9 pass, 1 fail, 0 skip, 0 warn; " +
			"pi 1.7.0 unchanged, live tier skipped"
		if line := decisionLine(out); line != want {
			t.Errorf("the line the nightly shows is %q, want %q", line, want)
		}
		// make appends its failed-recipe trailer after the summary: a bare last line would lose it (the prefixed
		// line is what nonGatingLine reads).
		if last := lastLine(out); !makeErrorLine.MatchString(last) {
			t.Errorf("last line %q is not make's failed-recipe trailer:\n%s", last, out)
		}
		// A red run records nothing: the tier runs again at the next nightly, at the same version.
		if got := f.recorded("agy"); got != "1.5.14\n" {
			t.Errorf("agy's record is %q after a failed run at 1.5.15, want the version it held", got)
		}
	})
	t.Run("a failed first run: no record", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		f.baselineRecords(t)
		if err := os.Remove(f.Path(".obor/state/agy-live-version")); err != nil {
			t.Fatal(err)
		}
		f.tool(t, "agy", "1.5.15")
		writeFile(t, filepath.Join(f.Base, "live-fail"), "")
		if f.Exists(".obor/state/agy-live-version") {
			t.Fatal("precondition: the fixture has no recorded agy version")
		}
		out, failed := f.live(t, f.env(t))
		if !failed {
			t.Fatalf("a failed live run must fail the line:\n%s", out)
		}
		if f.Exists(".obor/state/agy-live-version") {
			t.Errorf("a failed first run recorded %q, want no record", f.recorded("agy"))
		}
	})
	t.Run("run in a lane worktree: the records are the main checkout's", func(t *testing.T) {
		t.Parallel()
		f := newConformanceLiveFixture(t)
		f.baselineTools(t)
		// obor nightly runs the command in its own worktree: a plain lane dir whose git common dir is the main
		// checkout's, so the records go there.
		lane := filepath.Join(f.Base, "proj-wt", "L-01")
		if err := os.MkdirAll(lane, 0o755); err != nil {
			t.Fatal(err)
		}
		f.git(t, f.Path(".git"))
		for _, kind := range agentKinds {
			if f.Exists(".obor/state/" + kind + "-live-version") {
				t.Fatalf("precondition: the main checkout has no recorded version for %s", kind)
			}
		}
		cmd := exec.Command("sh", f.Path("scripts/conformance-live"))
		cmd.Dir, cmd.Env = lane, f.env(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("scripts/conformance-live in the lane: %v\n%s", err, out)
		}
		for kind, version := range map[string]string{"claude": "2.1.352", "codex": "0.167.0", "opencode": "2.2.0",
			"agy": "1.5.14", "pi": "1.7.0"} {
			if got := f.recorded(kind); got != version+"\n" {
				t.Errorf("the main checkout's %s record is %q after the lane ran it, want the version it ran at", kind, got)
			}
		}
		// The worktree's own state dir would be reset and lost with it.
		for _, kind := range agentKinds {
			if _, err := os.Stat(filepath.Join(lane, ".obor", "state", kind+"-live-version")); !os.IsNotExist(err) {
				t.Errorf("the lane wrote %s's record into its own worktree, want the project's .obor/state", kind)
			}
		}
	})
}

// The kit's own nightly runs it: commands.conformance_live is the conformance-live target, and nightly.also_run
// names it (validate refuses a name that is no command, never one the nightly does not run).
func TestConformanceLiveIsANightlyCommand(t *testing.T) {
	t.Parallel()
	var cfg struct {
		Nightly struct {
			AlsoRun []string `json:"also_run"`
		} `json:"nightly"`
		Commands map[string]struct {
			Cmd     string `json:"cmd"`
			Timeout int    `json:"timeout"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(treeFile(t, ".obor/config.json"), &cfg); err != nil {
		t.Fatalf(".obor/config.json: %v", err)
	}
	c, ok := cfg.Commands["conformance_live"]
	if !ok {
		t.Fatal("precondition: .obor/config.json defines commands.conformance_live")
	}
	if c.Cmd != "make -s conformance-live" {
		t.Errorf("commands.conformance_live.cmd = %q, want make -s conformance-live", c.Cmd)
	}
	if c.Timeout <= 0 {
		t.Errorf("commands.conformance_live has no timeout (a live tier starts agents and calls the model)")
	}
	if !slices.Contains(cfg.Nightly.AlsoRun, "conformance_live") {
		t.Errorf("nightly.also_run = %q, want conformance_live in it", cfg.Nightly.AlsoRun)
	}
}
