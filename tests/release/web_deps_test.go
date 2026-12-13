//go:build release

package release

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"obor/internal/testkit"
)

// scripts/web-deps gives a gate worktree the page's node_modules from one machine-level copy per
// web/package-lock.json (the installed tree in <cache>/<hash>/node_modules): check-web and web-e2e link it and never
// run npm ci, the copy is prepared once with it. A lockfile with no copy is the script's SKIP line and exit 3, never a
// red. The tests below run the script and the two make targets on a kit copy with a stub npm, whose argv they log.

// The fake Playwright a stub npm ci installs and prepareCopy prepares: a version and a chromium revision no real
// build has, so its browser cache is the test's own temp dir (PLAYWRIGHT_BROWSERS_PATH, webDepsEnv) and no test
// downloads or touches the developer's. Its playwright-core answers chromium.executablePath() by Playwright's own
// rules (PLAYWRIGHT_BROWSERS_PATH, else the platform default: ~/Library/Caches/ms-playwright on macOS whatever
// XDG_CACHE_HOME says, XDG_CACHE_HOME/ms-playwright elsewhere), the revision read from its browsers.json.
const (
	fakePlaywrightVersion = "9.9.9"
	fakeChromiumRevision  = "1234"
	fakeBrowsersJSON      = "{\n  \"browsers\": [\n    {\n      \"name\": \"chromium\",\n      \"revision\": \"" + fakeChromiumRevision + "\"\n    }\n  ]\n}\n"
	fakePlaywrightPackage = "{\"version\": \"" + fakePlaywrightVersion + "\"}\n"
	fakePlaywrightJS      = `const fs = require("fs");
const os = require("os");
const path = require("path");
function executablePath() {
  let base = process.env.PLAYWRIGHT_BROWSERS_PATH;
  if (base === "0") {
    base = path.join(__dirname, ".local-browsers");
  } else if (base) {
    base = path.isAbsolute(base) ? base : path.resolve(process.env.INIT_CWD || process.cwd(), base);
  } else if (process.platform === "darwin") {
    base = path.join(os.homedir(), "Library", "Caches", "ms-playwright");
  } else if (process.platform === "win32") {
    base = path.join(process.env.LOCALAPPDATA || path.join(os.homedir(), "AppData", "Local"), "ms-playwright");
  } else {
    base = path.join(process.env.XDG_CACHE_HOME || path.join(os.homedir(), ".cache"), "ms-playwright");
  }
  const browsers = JSON.parse(fs.readFileSync(path.join(__dirname, "browsers.json"), "utf8"));
  const revision = browsers.browsers.find(function (b) { return b.name === "chromium"; }).revision;
  return path.join(base, "chromium-" + revision, "chrome");
}
module.exports = { chromium: { executablePath: executablePath } };
`
	fakePlaywrightBash = "mkdir -p node_modules/@playwright/test node_modules/playwright-core\n" +
		"printf '%s\\n' '{\"version\": \"" + fakePlaywrightVersion + "\"}' > node_modules/@playwright/test/package.json\n" +
		"printf '%s\\n' '{\"version\": \"" + fakePlaywrightVersion + "\"}' > node_modules/playwright-core/package.json\n" +
		": > node_modules/playwright-core/browsers.json\n" +
		"printf '%s\\n' '{' '  \"browsers\": [' '    {' '      \"name\": \"chromium\",' '      \"revision\": \"" + fakeChromiumRevision + "\"' '    }' '  ]' '}' >> node_modules/playwright-core/browsers.json\n" +
		"cat > node_modules/playwright-core/index.js <<'EOF'\n" + fakePlaywrightJS + "EOF\n"
	fakeNpxInstallBash = "exe=$(node -e 'console.log(require(\"playwright-core\").chromium.executablePath())')\n" +
		"mkdir -p \"$(dirname \"$exe\")\" && : > \"$exe\"\n"
)

// writeFakePlaywright puts the fake Playwright's package files in a node_modules tree (prepareCopy).
func writeFakePlaywright(t *testing.T, tree string) {
	t.Helper()
	writeFile(t, filepath.Join(tree, "@playwright", "test", "package.json"), fakePlaywrightPackage)
	writeFile(t, filepath.Join(tree, "playwright-core", "package.json"), fakePlaywrightPackage)
	writeFile(t, filepath.Join(tree, "playwright-core", "browsers.json"), fakeBrowsersJSON)
	writeFile(t, filepath.Join(tree, "playwright-core", "index.js"), fakePlaywrightJS)
}

// fakeChromiumExecutable is where the fake Playwright's executablePath() points with PLAYWRIGHT_BROWSERS_PATH set
// to cache/ms-playwright (webDepsEnv).
func fakeChromiumExecutable(cache string) string {
	return filepath.Join(cache, "ms-playwright", "chromium-"+fakeChromiumRevision, "chrome")
}

// webDepsKit makes dir a kit copy whose page targets can run (writeKit: the tree's Makefile, fake go, scripts/web-deps
// and a web/ lockfile) and puts a stub npm first on PATH, whose argv goes to the returned log. The stub npm ci installs
// the fake Playwright beside the body's tree, as the real lockfile's does; a stub npx (its argv in the same log) fakes
// `playwright install chromium` by asking that Playwright where its Chromium is and writing that executable file,
// never a download.
func webDepsKit(t *testing.T, npmBody string) (dir, npmLog string) {
	t.Helper()
	dir = testkit.Dir(t)
	writeKit(t, dir)
	npmLog = filepath.Join(dir, "npm.log")
	writeExec(t, filepath.Join(dir, "stub", "npm"),
		"#!/bin/bash\nprintf '%s %s\\n' \"$PWD\" \"$*\" >> \""+npmLog+"\"\n"+npmBody+fakePlaywrightBash)
	writeExec(t, filepath.Join(dir, "stub", "npx"),
		"#!/bin/bash\nprintf '%s %s\\n' \"$PWD\" \"$*\" >> \""+npmLog+"\"\n"+fakeNpxInstallBash)
	return dir, npmLog
}

// npmRan is the stub npm's log, "" when it never ran.
func npmRan(t *testing.T, log string) string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		return ""
	}
	return string(b)
}

// webDepsHash is the lockfile's hash, the name scripts/web-deps keys the copy by.
func webDepsHash(t *testing.T, dir string) string {
	t.Helper()
	return fmt.Sprintf("%x", sha256.Sum256([]byte(readFile(t, filepath.Join(dir, "web", "package-lock.json")))))
}

// webDepsCopy is the copy scripts/web-deps prepares for hash: the installed tree, in a folder named node_modules so a
// package inside it resolves its siblings by walking up.
func webDepsCopy(cache, hash string) string {
	return filepath.Join(cache, "obor", "web-node_modules", hash, "node_modules")
}

// prepareCopy makes the machine's copy for hash by hand (no npm), under cache, and returns its node_modules.
func prepareCopy(t *testing.T, cache, hash string) string {
	t.Helper()
	copy := webDepsCopy(cache, hash)
	writeFile(t, filepath.Join(copy, ".bin", "vitest"), "#!/bin/sh\n")
	writeFakePlaywright(t, copy)
	return copy
}

// webDepsEnv is the environment of a page command: the test process's make variables stripped, the stub npm first on
// PATH, and the cache (with the Playwright browser cache in it) under the test's own dir (never the developer's).
func webDepsEnv(dir, cache string) []string {
	var env []string
	for _, kv := range plainMakeEnv() {
		if !strings.HasPrefix(kv, "PLAYWRIGHT_BROWSERS_PATH=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"XDG_CACHE_HOME="+cache, "PLAYWRIGHT_BROWSERS_PATH="+filepath.Join(cache, "ms-playwright"))
	return env
}

// webDepsEnvNoBrowsersPath is webDepsEnv with PLAYWRIGHT_BROWSERS_PATH unset and HOME at home: Playwright's own
// default location is then under home (on macOS whatever XDG_CACHE_HOME, set to cache here, says).
func webDepsEnvNoBrowsersPath(dir, cache, home string) []string {
	var env []string
	for _, kv := range plainMakeEnv() {
		if !strings.HasPrefix(kv, "PLAYWRIGHT_BROWSERS_PATH=") && !strings.HasPrefix(kv, "HOME=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+filepath.Join(dir, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"XDG_CACHE_HOME="+cache, "HOME="+home)
	return env
}

// shWebDeps runs `sh scripts/web-deps <arg>` in dir; it returns the output and the exit code.
func shWebDeps(t *testing.T, dir, cache, arg string) (string, int) {
	t.Helper()
	return shWebDepsEnv(t, dir, webDepsEnv(dir, cache), arg)
}

// shWebDepsEnv is shWebDeps with an explicit environment.
func shWebDepsEnv(t *testing.T, dir string, env []string, arg string) (string, int) {
	t.Helper()
	cmd := exec.Command("sh", "scripts/web-deps", arg)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if e, ok := err.(*exec.ExitError); ok {
		return string(out), e.ExitCode()
	}
	t.Fatalf("sh scripts/web-deps %s: %v\n%s", arg, err, out)
	return "", 0
}

// webDepsMake runs `make -s -C dir <target> GO=dir/bin/go` with the stub npm first on PATH.
func webDepsMake(t *testing.T, dir, cache, target string) (string, error) {
	t.Helper()
	return webDepsMakeEnv(t, dir, webDepsEnv(dir, cache), target)
}

// webDepsMakeEnv is webDepsMake with an explicit environment.
func webDepsMakeEnv(t *testing.T, dir string, env []string, target string) (string, error) {
	t.Helper()
	cmd := exec.Command("make", "-s", "-C", dir, target, "GO="+filepath.Join(dir, "bin", "go"))
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// prepare installs one copy per lockfile (npm ci --ignore-scripts) under the user cache dir, installs that
// Playwright's Chromium once when its build is missing (an existing copy with no build installs it, a present build
// runs no second install), and links the copy into the worktree; a copy that exists runs no second npm, and a new
// lockfile makes the old link stale (link says there is no copy for it, never runs the old one).
func TestWebDepsPreparesOneCopyPerLockfileAndLinksIt(t *testing.T) {
	t.Parallel()
	dir, npmLog := webDepsKit(t, "mkdir -p node_modules/.bin && touch node_modules/.bin/marker\n")
	cache := filepath.Join(dir, "cache")
	hash := webDepsHash(t, dir)
	copy := webDepsCopy(cache, hash)

	if out, code := shWebDeps(t, dir, cache, "prepare"); code != 0 {
		t.Fatalf("prepare: exit %d\n%s", code, out)
	}
	if got := readFile(t, filepath.Join(copy, ".bin", "marker")); got != "" {
		t.Errorf("the copy %s was not made from npm's node_modules: %q", copy, got)
	}
	if log := readFile(t, npmLog); !strings.Contains(log, "ci --ignore-scripts --no-audit --no-fund") {
		t.Errorf("prepare ran npm %q, want npm ci --ignore-scripts", log)
	}
	if log := readFile(t, npmLog); !strings.Contains(log, "playwright install chromium") {
		t.Errorf("prepare ran %q, want npx playwright install chromium for the missing build", log)
	}
	if got := readFile(t, fakeChromiumExecutable(cache)); got != "" {
		t.Errorf("prepare's Chromium install left no build at %s: %q", fakeChromiumExecutable(cache), got)
	}

	// One prepare per lockfile: the copy is there, so no second npm ci; with the build gone, a prepare of the
	// existing copy installs Chromium again, and with it present, no prepare installs it a second time.
	if err := os.Remove(fakeChromiumExecutable(cache)); err != nil {
		t.Fatal(err)
	}
	if out, code := shWebDeps(t, dir, cache, "prepare"); code != 0 {
		t.Fatalf("a second prepare (no Chromium build): exit %d\n%s", code, out)
	}
	if out, code := shWebDeps(t, dir, cache, "prepare"); code != 0 {
		t.Fatalf("a third prepare: exit %d\n%s", code, out)
	}
	if log := readFile(t, npmLog); strings.Count(log, "ci ") != 1 {
		t.Errorf("a second prepare ran npm ci again: %q", log)
	}
	if log := readFile(t, npmLog); strings.Count(log, "playwright install chromium") != 2 {
		t.Errorf("prepare installed Chromium %q, want twice (once per missing build, never a present one)", log)
	}

	if out, code := shWebDeps(t, dir, cache, "link"); code != 0 {
		t.Fatalf("link: exit %d\n%s", code, out)
	}
	if target, err := os.Readlink(filepath.Join(dir, "web", "node_modules")); err != nil || target != copy {
		t.Errorf("web/node_modules links to %q (%v), want %q", target, err, copy)
	}

	// A new lockfile has no copy: the stale link to the old copy gives way, and the line is a skip, not a red.
	writeFile(t, filepath.Join(dir, "web", "package-lock.json"), "{\"lockfileVersion\": 3, \"changed\": true}\n")
	newHash := fmt.Sprintf("%x", sha256.Sum256([]byte("{\"lockfileVersion\": 3, \"changed\": true}\n")))
	out, code := shWebDeps(t, dir, cache, "link")
	if code != 3 {
		t.Fatalf("link for a lockfile with no copy: exit %d, want 3 (skip)\n%s", code, out)
	}
	if want := "SKIP web-deps: no prepared web/node_modules for lockfile " + newHash +
		" (run make web-deps once, with the network)\n"; out != want {
		t.Errorf("the skip line = %q, want %q", out, want)
	}
	if _, err := os.Lstat(filepath.Join(dir, "web", "node_modules")); !os.IsNotExist(err) {
		t.Errorf("web/node_modules still links to the old lockfile's copy: %v", err)
	}
}

// A package in the prepared copy finds its own dependency through the link: node walks up from the package's realpath
// to a folder named node_modules, which is the copy's own.
func TestWebDepsCopyResolvesAPackagesDependencyThroughTheLink(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("no node to resolve a package's dependency through the link: %v", err)
	}
	dir, _ := webDepsKit(t, "mkdir -p node_modules/dep-use node_modules/dep-once\n"+
		"echo \"module.exports = require.resolve('dep-once')\" > node_modules/dep-use/index.js\n"+
		"echo '' > node_modules/dep-once/index.js\n")
	cache := filepath.Join(dir, "cache")
	if out, code := shWebDeps(t, dir, cache, "prepare"); code != 0 {
		t.Fatalf("prepare: exit %d\n%s", code, out)
	}
	if out, code := shWebDeps(t, dir, cache, "link"); code != 0 {
		t.Fatalf("link: exit %d\n%s", code, out)
	}
	copy := webDepsCopy(cache, webDepsHash(t, dir))
	if target, err := os.Readlink(filepath.Join(dir, "web", "node_modules")); err != nil || target != copy {
		t.Fatalf("precondition: web/node_modules links to %q (%v), want %q", target, err, copy)
	}

	// Require dep-use through web/node_modules, as a page command does; its index.js requires its sibling dep-once.
	cmd := exec.Command(node, "-e", "console.log(require(process.argv[1]))",
		filepath.Join(dir, "web", "node_modules", "dep-use"))
	cmd.Env = webDepsEnv(dir, cache)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("dep-use's require of dep-once through web/node_modules: %v\n%s", err, out)
	}
	want := filepath.Join(copy, "dep-once", "index.js")
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("dep-use resolved dep-once at %q, want %q", got, want)
	}
}

// A cache <hash> that holds an old layout's installed tree rather than a copy's node_modules is not removed (a link
// may still name it): prepare runs npm ci and publishes <hash>/node_modules beside the tree, which is what link then
// names, and the tree stays for a later prune.
func TestWebDepsPublishesBesideALegacyTreeAtTheCacheRoot(t *testing.T) {
	t.Parallel()
	dir, npmLog := webDepsKit(t, "mkdir -p node_modules/.bin && touch node_modules/.bin/marker\n")
	cache := filepath.Join(dir, "cache")
	hash := webDepsHash(t, dir)
	hashDir := filepath.Join(cache, "obor", "web-node_modules", hash)
	writeFile(t, filepath.Join(hashDir, "vite", "marker"), "the installed tree\n")

	if out, code := shWebDeps(t, dir, cache, "prepare"); code != 0 {
		t.Fatalf("prepare beside an old-layout tree at <hash>: exit %d\n%s", code, out)
	}
	if log := readFile(t, npmLog); strings.Count(log, "ci ") != 1 {
		t.Errorf("prepare beside an old-layout tree ran npm %q, want one npm ci", log)
	}
	copy := webDepsCopy(cache, hash)
	if got := readFile(t, filepath.Join(copy, ".bin", "marker")); got != "" {
		t.Errorf("the copy %s was not made from npm's node_modules: %q", copy, got)
	}
	if got := readFile(t, filepath.Join(hashDir, "vite", "marker")); got != "the installed tree\n" {
		t.Errorf("the old-layout tree at %s lost its files: %q", hashDir, got)
	}

	if out, code := shWebDeps(t, dir, cache, "link"); code != 0 {
		t.Fatalf("link: exit %d\n%s", code, out)
	}
	if target, err := os.Readlink(filepath.Join(dir, "web", "node_modules")); err != nil || target != copy {
		t.Errorf("web/node_modules links to %q (%v), want %q", target, err, copy)
	}
}

// Two concurrent prepares of one lockfile publish one copy and leave it in place: the prepare that publishes second
// finds the copy, uses it and discards its own scratch. The stub rm reproduces the interleaving a review found
// deleting a published copy: it holds the first removal until the second prepare reaches its own (so both are past
// the copy's existence check), then lets the second wait for that copy and records the published tree it removes.
func TestWebDepsConcurrentPreparesPublishOneCopy(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	writeKit(t, dir)
	cache := filepath.Join(dir, "cache")
	hash := webDepsHash(t, dir)
	hashDir := filepath.Join(cache, "obor", "web-node_modules", hash)
	copy := webDepsCopy(cache, hash)
	stub := filepath.Join(dir, "stub")

	// Each install names itself: the first npm run marks its tree A, the second B, and both installs run together.
	npmLog := filepath.Join(dir, "npm.log")
	writeExec(t, filepath.Join(stub, "npm"), "#!/bin/bash\n"+
		"printf '%s %s\\n' \"$PWD\" \"$*\" >> \""+npmLog+"\"\n"+
		"if mkdir \""+filepath.Join(dir, "first-run")+"\" 2>/dev/null; then m=A; else m=B; fi\n"+
		"mkdir -p node_modules/.bin\n"+
		"echo \"$m\" > node_modules/.bin/marker\n"+
		"echo \"$m\" > node_modules/.bin/install\n"+
		"sleep 0.2\n"+fakePlaywrightBash)
	writeExec(t, filepath.Join(stub, "npx"), "#!/bin/bash\n"+
		"printf '%s %s\\n' \"$PWD\" \"$*\" >> \""+npmLog+"\"\n"+fakeNpxInstallBash)

	real, err := exec.LookPath("rm")
	if err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(dir, "rm-first"), filepath.Join(dir, "rm-second")
	removed := filepath.Join(dir, "rm.log")
	writeExec(t, filepath.Join(stub, "rm"), "#!/bin/bash\n"+
		"last=\nfor a in \"$@\"; do last=$a; done\n"+
		"if [ \"$last\" = \""+hashDir+"\" ]; then\n"+
		"  if mkdir \""+first+"\" 2>/dev/null; then\n"+
		"    for i in $(seq 1 500); do [ -e \""+second+"\" ] && break; sleep 0.02; done\n"+
		"  else\n"+
		"    touch \""+second+"\"\n"+
		"    for i in $(seq 1 500); do [ -d \""+copy+"\" ] && break; sleep 0.02; done\n"+
		"    if [ -f \""+copy+"/.bin/marker\" ]; then echo \"removed $(cat \""+copy+"/.bin/marker\")\" >> \""+removed+"\"; fi\n"+
		"  fi\n"+
		"fi\n"+
		"exec \""+real+"\" \"$@\"\n")

	run := func() (string, error) {
		cmd := exec.Command("sh", "scripts/web-deps", "prepare")
		cmd.Dir = dir
		cmd.Env = webDepsEnv(dir, cache)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	type result struct {
		out string
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			out, err := run()
			results <- result{out, err}
		}()
	}
	for range 2 {
		if r := <-results; r.err != nil || !strings.Contains(r.out, "prepared") {
			t.Fatalf("a concurrent prepare: %v, output %q, want a prepared line", r.err, r.out)
		}
	}

	// Both installs ran, so the prepares really overlapped.
	if log := readFile(t, npmLog); strings.Count(log, "ci ") != 2 {
		t.Fatalf("precondition: both prepares ran npm ci: %q", log)
	}
	if b, err := os.ReadFile(removed); err == nil {
		t.Errorf("a prepare removed the published copy: %s", b)
	}
	if got, want := strings.TrimSpace(readFile(t, filepath.Join(copy, ".bin", "marker"))), strings.TrimSpace(readFile(t, filepath.Join(copy, ".bin", "install"))); got != want || (got != "A" && got != "B") {
		t.Errorf("the published copy mixes installs: marker %q, install %q", got, want)
	}
	// The loser discarded its own scratch and the winner released the lock: one hash dir is left.
	entries, err := os.ReadDir(filepath.Join(cache, "obor", "web-node_modules"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != hash {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the cache holds %q after both prepares, want only the copy's hash dir", names)
	}

	if out, code := shWebDeps(t, dir, cache, "link"); code != 0 {
		t.Fatalf("link: exit %d\n%s", code, out)
	}
	if target, err := os.Readlink(filepath.Join(dir, "web", "node_modules")); err != nil || target != copy {
		t.Errorf("web/node_modules links to %q (%v), want %q", target, err, copy)
	}
}

// The link can never be committed: .gitignore names web/node_modules without a trailing slash, which covers the
// symlink (a trailing slash matches a directory only).
func TestWebDepsLinkIsIgnoredByGit(t *testing.T) {
	t.Parallel()
	dir, _ := webDepsKit(t, "")
	writeFile(t, filepath.Join(dir, ".gitignore"), string(treeFile(t, ".gitignore")))
	cache := filepath.Join(dir, "cache")
	prepareCopy(t, cache, webDepsHash(t, dir))
	if out, code := shWebDeps(t, dir, cache, "link"); code != 0 {
		t.Fatalf("link: exit %d\n%s", code, out)
	}
	link := filepath.Join(dir, "web", "node_modules")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("precondition: web/node_modules is a link: %v", err)
	}

	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = webDepsEnv(dir, cache)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	writeFile(t, filepath.Join(dir, "web", "untracked.txt"), "")
	status := git("status", "--porcelain", "--untracked-files=all")
	if !strings.Contains(status, "?? web/untracked.txt") {
		t.Fatalf("precondition: git reports web/untracked.txt: %q", status)
	}
	if strings.Contains(status, "web/node_modules") {
		t.Errorf("git does not ignore the link:\n%s", status)
	}
}

// make web-deps is the one command a person runs for a lockfile with no copy: it prepares the machine's copy (npm ci)
// and links it into the worktree.
func TestMakeWebDepsPreparesAndLinks(t *testing.T) {
	t.Parallel()
	dir, npmLog := webDepsKit(t, "mkdir -p node_modules/.bin && touch node_modules/.bin/marker\n")
	cache := filepath.Join(dir, "cache")

	if out, err := webDepsMake(t, dir, cache, "web-deps"); err != nil {
		t.Fatalf("make web-deps: %v\n%s", err, out)
	}
	copy := webDepsCopy(cache, webDepsHash(t, dir))
	if got := readFile(t, filepath.Join(copy, ".bin", "marker")); got != "" {
		t.Errorf("make web-deps did not prepare the copy %s: %q", copy, got)
	}
	if log := readFile(t, npmLog); !strings.Contains(log, "ci --ignore-scripts") {
		t.Errorf("make web-deps ran npm %q, want npm ci --ignore-scripts", log)
	}
	if target, err := os.Readlink(filepath.Join(dir, "web", "node_modules")); err != nil || target != copy {
		t.Errorf("web/node_modules links to %q (%v), want %q", target, err, copy)
	}
}

// A gate worktree never runs npm ci: with no prepared copy for the lockfile, check-web prints the skip line and stays
// green, and Vitest (npm) does not run at all.
func TestCheckWebSkipsWithoutAPreparedCopy(t *testing.T) {
	t.Parallel()
	dir, npmLog := webDepsKit(t, "exit 1\n")
	cache := filepath.Join(dir, "cache")
	out, err := webDepsMake(t, dir, cache, "check-web")
	if err != nil {
		t.Fatalf("check-web with no prepared copy is red: %v\n%s", err, out)
	}
	if want := "SKIP web-deps: no prepared web/node_modules for lockfile " + webDepsHash(t, dir); !strings.Contains(out, want) {
		t.Errorf("check-web printed no skip line %q:\n%s", want, out)
	}
	if log := npmRan(t, npmLog); log != "" {
		t.Errorf("check-web ran npm with no prepared copy: %q", log)
	}
	if _, err := os.Lstat(filepath.Join(dir, "web", "node_modules")); !os.IsNotExist(err) {
		t.Errorf("check-web left a web/node_modules with no prepared copy: %v", err)
	}
}

// With a prepared copy, check-web links it into the worktree and runs the page's own suite (svelte-check, then
// Vitest): a failing case reddens the check with its line.
func TestCheckWebRunsThePageSuiteFromThePreparedCopy(t *testing.T) {
	t.Parallel()
	// svelte-check passes, Vitest finds the broken case.
	dir, npmLog := webDepsKit(t, "case \"$*\" in test) echo 'FAIL web/src/lib/x.test.ts > x'; exit 1 ;; esac\n")
	cache := filepath.Join(dir, "cache")
	copy := prepareCopy(t, cache, webDepsHash(t, dir))

	out, err := webDepsMake(t, dir, cache, "check-web")
	if err == nil {
		t.Fatalf("check-web is green while Vitest fails:\n%s", out)
	}
	if !strings.Contains(out, "FAIL web-test") {
		t.Errorf("check-web's red names no failing suite:\n%s", out)
	}
	if log := readFile(t, npmLog); !strings.Contains(log, "run check") || !strings.Contains(log, "test") {
		t.Errorf("check-web ran npm %q, want svelte-check then Vitest", log)
	}
	if target, err := os.Readlink(filepath.Join(dir, "web", "node_modules")); err != nil || target != copy {
		t.Errorf("web/node_modules links to %q (%v), want the prepared copy %q", target, err, copy)
	}
}

// web-e2e (the nightly's web_e2e) runs the browser suite from the same copy, and a lockfile with no copy is its skip
// line and exit 0, never a red. With a copy but no Chromium where Playwright says it is (PLAYWRIGHT_BROWSERS_PATH
// under cache) it is the SKIP web-e2e line naming make web-deps and the suite does not run, never a download; with
// the executable present the suite command runs.
func TestWebE2ERunsFromThePreparedCopyOrSkips(t *testing.T) {
	t.Parallel()
	dir, npmLog := webDepsKit(t, "exit 0\n")
	cache := filepath.Join(dir, "cache")

	out, err := webDepsMake(t, dir, cache, "web-e2e")
	if err != nil {
		t.Fatalf("web-e2e with no prepared copy is red: %v\n%s", err, out)
	}
	if !strings.Contains(out, "SKIP web-deps: no prepared web/node_modules") {
		t.Errorf("web-e2e printed no skip line:\n%s", out)
	}
	if log := npmRan(t, npmLog); log != "" {
		t.Errorf("web-e2e ran npm with no prepared copy: %q", log)
	}

	prepareCopy(t, cache, webDepsHash(t, dir))
	if _, err := os.Stat(fakeChromiumExecutable(cache)); !os.IsNotExist(err) {
		t.Fatalf("precondition: the browser cache holds a Chromium build: %v", err)
	}
	out, err = webDepsMake(t, dir, cache, "web-e2e")
	if err != nil {
		t.Fatalf("web-e2e with no Chromium build is red: %v\n%s", err, out)
	}
	if want := "SKIP web-e2e: no Chromium for Playwright " + fakePlaywrightVersion +
		" (run make web-deps once, with the network)\n"; !strings.Contains(out, want) {
		t.Errorf("web-e2e printed no Chromium skip line %q:\n%s", want, out)
	}
	if log := npmRan(t, npmLog); log != "" {
		t.Errorf("web-e2e ran the suite with no Chromium build: %q", log)
	}
	writeFile(t, fakeChromiumExecutable(cache), "")
	if out, err := webDepsMake(t, dir, cache, "web-e2e"); err != nil {
		t.Fatalf("web-e2e with a prepared copy and a Chromium build: %v\n%s", err, out)
	}
	if log := readFile(t, npmLog); !strings.Contains(log, "run e2e") {
		t.Errorf("web-e2e ran npm %q, want npm run e2e", log)
	}
}

// A macOS-style row: XDG_CACHE_HOME set, PLAYWRIGHT_BROWSERS_PATH unset, Chromium present where Playwright says
// (on macOS ~/Library/Caches/ms-playwright whatever XDG_CACHE_HOME says, Playwright's platform default elsewhere)
// -> the suite runs (no SKIP web-e2e line) and prepare accepts the present build, running no install.
func TestWebDepsAsksPlaywrightWhereChromiumIsWithXDGSet(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skipf("no node to ask the fake Playwright where Chromium is: %v", err)
	}
	dir, npmLog := webDepsKit(t, "exit 0\n")
	cache := filepath.Join(dir, "cache")
	home := filepath.Join(dir, "home")
	env := webDepsEnvNoBrowsersPath(dir, cache, home)
	prepareCopy(t, cache, webDepsHash(t, dir))

	exe := filepath.Join(cache, "ms-playwright", "chromium-"+fakeChromiumRevision, "chrome")
	if runtime.GOOS == "darwin" {
		exe = filepath.Join(home, "Library", "Caches", "ms-playwright", "chromium-"+fakeChromiumRevision, "chrome")
	}
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Fatalf("precondition: a Chromium executable is already where Playwright says (%s): %v", exe, err)
	}
	writeFile(t, exe, "")

	out, err := webDepsMakeEnv(t, dir, env, "web-e2e")
	if err != nil {
		t.Fatalf("web-e2e with XDG_CACHE_HOME set, PLAYWRIGHT_BROWSERS_PATH unset and Chromium where Playwright says: %v\n%s", err, out)
	}
	if strings.Contains(out, "SKIP web-e2e") {
		t.Errorf("web-e2e skipped although Chromium is where Playwright says:\n%s", out)
	}
	if log := npmRan(t, npmLog); !strings.Contains(log, "run e2e") {
		t.Errorf("web-e2e ran npm %q, want npm run e2e", log)
	}

	if out, code := shWebDepsEnv(t, dir, env, "prepare"); code != 0 {
		t.Fatalf("prepare with Chromium where Playwright says: exit %d\n%s", code, out)
	}
	if log := npmRan(t, npmLog); strings.Contains(log, "playwright install chromium") {
		t.Errorf("prepare installed Chromium although it is where Playwright says: %q", log)
	}
}

// The kit's own nightly runs the page's browser suite: commands.web_e2e is the web-e2e target, and nightly.also_run
// names it (validate refuses a name that is no command, never one the nightly does not run).
func TestWebE2EIsANightlyCommand(t *testing.T) {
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
	c, ok := cfg.Commands["web_e2e"]
	if !ok {
		t.Fatal("precondition: .obor/config.json defines commands.web_e2e")
	}
	if c.Cmd != "make -s web-e2e" {
		t.Errorf("commands.web_e2e.cmd = %q, want make -s web-e2e", c.Cmd)
	}
	if c.Timeout <= 0 {
		t.Errorf("commands.web_e2e has no timeout (a browser suite starts Chrome)")
	}
	if !slices.Contains(cfg.Nightly.AlsoRun, "web_e2e") {
		t.Errorf("nightly.also_run = %q, want web_e2e in it", cfg.Nightly.AlsoRun)
	}
}
