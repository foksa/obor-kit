//go:build integration

package checks

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/project"
)

// An upgraded project's lane holds a symlink to the main checkout's untracked, non-ignored file of the same path (the
// settings link, or a lanes.links entry) from before the upgrade, and no linker has run on the new binary: no
// info/exclude line, no LinkInto. The lane is free in the lane table, the worker's submission commits its work but
// never the link, its lane test runs green and the test's cleanup (reset --hard, clean -fd) keeps the link, and
// Lane.Free lets a drop through with the link still there. The main checkout's own file stays untracked and not
// ignored: git status shows it and git add of it succeeds.
func TestPreexistingLinkKeepsTheLaneClean(t *testing.T) {
	t.Parallel()
	path := project.PluginSettings
	y := newSx(t, cmd("check", probe))
	// The upgraded project: the fixture's lane copy of the settings and its .claude/ exclude lines go, so the
	// main checkout's file is untracked and ignored nowhere, and the lane has none of its own.
	exclude := filepath.Join(y.Root, ".git", "info", "exclude")
	var kept []string
	for _, line := range strings.Split(y.Read(".git/info/exclude"), "\n") {
		if !strings.Contains(line, ".claude") {
			kept = append(kept, line)
		}
	}
	y.Write(exclude, strings.Join(kept, "\n"))
	if err := os.Remove(filepath.Join(y.lane, project.PluginSettings)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	y.Write(path, "main's own\n")
	if _, err := project.Git(y.Root, "ls-files", "--error-unmatch", "--", path); err == nil {
		t.Fatalf("precondition: git tracks %s", path)
	}
	if out, err := project.Git(y.Root, "check-ignore", "-v", path); err == nil {
		t.Fatalf("precondition: %s is ignored: %s", path, out)
	}
	link := filepath.Join(y.lane, path)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(y.Root, path), link); err != nil {
		t.Fatal(err)
	}
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: raw git status of the link %q, want it untracked", st)
	}
	isLink := func(when string) {
		t.Helper()
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s: %s is no link (%v)", when, link, err)
		}
	}
	cfg := y.s.Cfg

	sha := y.submit()
	if out := y.Git(y.lane, "ls-tree", "-r", "--name-only", sha); strings.Contains(out, path) {
		t.Errorf("the submission committed the link: %q", out)
	}
	if out := y.Git(y.lane, "ls-tree", "-r", "--name-only", sha); !strings.Contains(out, "feature.txt") {
		t.Errorf("the submission lacks the lane's work feature.txt: %q", out)
	}
	s := stateOf(NewLaneTable(context.Background(), cfg), "L-01")
	if s.State != port.LaneFree || s.Dirty() || len(s.Paths) != 0 {
		t.Fatalf("lane table: %+v; want free with no dirty paths", s)
	}

	cand := y.green(lane(sha))
	o, err := y.test(ctx, cand)
	if err != nil || o.Kind != port.OutcomeGreen {
		t.Fatalf("lane test: %+v, %v; want green", o, err)
	}
	isLink("after the lane test's cleanup")

	l := Lane{Cfg: cfg, Out: io.Discard}
	line, err := l.Free(ctx, port.FreeInput{Lane: "L-01", Dir: y.lane, Branch: "task/T-05", Target: cand.SHA})
	if err != nil {
		t.Fatalf("free: %v; want the drop let through", err)
	}
	if line != "" {
		t.Errorf("free discarded %q; want nothing (the link is obor's)", line)
	}
	isLink("after the drop")

	if b, _ := os.ReadFile(exclude); strings.Contains(string(b), path) {
		t.Errorf("info/exclude names %s:\n%s", path, b)
	}
	if st := y.Git(y.Root, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Errorf("main checkout's git status of %s: %q, want it untracked and shown", path, st)
	}
	if out, err := project.Git(y.Root, "add", "--", path); err != nil {
		t.Errorf("git add %s in the main checkout: %v %s", path, err, out)
	}
}

// A lane with three links, two gitignored (one named with a non-ASCII character, which git quotes in its answers) and
// one untracked and not ignored: the submission's git add stages the worker's work and no link. An exclude pathspec
// that names an ignored path fails git add, so an ignored link needs no exclude.
func TestAddAllLeavesIgnoredAndPlainLinksOut(t *testing.T) {
	t.Parallel()
	const (
		linked   = "local.env" // untracked and ignored nowhere
		nonASCII = "lïnk"      // gitignored, and quoted in git's answer about it
	)
	y := newSx(t, func(m map[string]any) {
		lanes, _ := m["lanes"].(map[string]any)
		lanes["links"] = []any{linked, nonASCII}
	})
	y.Write(filepath.Join(".git", "info", "exclude"), y.Read(".git/info/exclude")+"/"+nonASCII+"\n")
	links := []string{linked, nonASCII, project.PluginSettings} // project.LinksIn's order: lanes.links, then the settings
	for _, path := range links {
		y.Write(path, "main's own\n")
		if err := os.Remove(filepath.Join(y.lane, path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(y.Root, path), filepath.Join(y.lane, path)); err != nil {
			t.Fatal(err)
		}
	}
	if got := project.LinksIn(y.s.Cfg, y.lane, y.s.call); strings.Join(got, " ") != strings.Join(links, " ") {
		t.Fatalf("precondition: AddAll's links %q; want %q", got, links)
	}
	for _, c := range []struct {
		path    string
		ignored bool
	}{{project.PluginSettings, true}, {nonASCII, true}, {linked, false}} {
		if _, err := project.Git(y.lane, "check-ignore", "-q", c.path); (err == nil) != c.ignored {
			t.Fatalf("precondition: git ignoring %s = %v; want %v", c.path, err == nil, c.ignored)
		}
	}

	left, err := y.s.gio().AddAll(y.lane)
	if err != nil {
		t.Fatalf("AddAll: %v; want every link left out, the ignored ones without an exclude", err)
	}
	if len(left) > 0 {
		t.Errorf("AddAll named %q as left out; want obor's own links unnamed", left)
	}
	if staged := y.Git(y.lane, "diff", "--cached", "--name-only"); staged != "feature.txt" {
		t.Errorf("staged %q; want only the worker's feature.txt, no link", staged)
	}
}

// link makes target the symlink path in the lane, creating its directories.
func link(t *testing.T, path, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// outsideFile is a file outside the lane's worktree: its path, made now.
func outsideFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(p, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// An untracked symlink whose target resolves outside the lane's worktree is left out of the lane commit and named by
// the submission, each such path once.
func TestSubmitLeavesOutAnUntrackedLinkOutOfTheTree(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	out := outsideFile(t)
	link(t, filepath.Join(y.lane, "tool"), out)
	link(t, filepath.Join(y.lane, "vendor", "lib"), out)
	for _, path := range []string{"tool", "vendor/lib"} {
		if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
			t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
		}
		if _, err := project.Git(y.lane, "check-ignore", "-q", path); err == nil {
			t.Fatalf("precondition: %s is ignored", path)
		}
	}

	sha, left := y.submitLeft()
	if got := leftText(left); got != "tool (symlink pointing outside the worktree), vendor/lib (symlink pointing outside the worktree)" {
		t.Errorf("the submission left out %q; want each out-of-tree link once with why", got)
	}
	tree := y.Git(y.lane, "ls-tree", "-r", "--name-only", sha)
	for _, path := range []string{"tool", "vendor/lib"} {
		if slices.Contains(lines(tree), path) {
			t.Errorf("the lane commit holds the out-of-tree link %s: %q", path, tree)
		}
	}
	if !slices.Contains(lines(tree), "feature.txt") {
		t.Errorf("the lane commit lacks the worker's feature.txt: %q", tree)
	}
}

// An untracked symlink whose target resolves inside the lane's worktree is committed as it is, and the submission names
// nothing left out.
func TestSubmitKeepsAnUntrackedLinkInsideTheTree(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	link(t, filepath.Join(y.lane, "inside"), "shared.txt")
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", "inside"); st != "?? inside" {
		t.Fatalf("precondition: git status of inside %q; want it untracked", st)
	}

	sha, left := y.submitLeft()
	if len(left) > 0 {
		t.Errorf("the submission left out %q; want the in-tree link staged and nothing named", left)
	}
	tree := y.Git(y.lane, "ls-tree", "-r", "--name-only", sha)
	if !slices.Contains(lines(tree), "inside") {
		t.Errorf("the lane commit lacks the in-tree link: %q", tree)
	}
	if !slices.Contains(lines(tree), "feature.txt") {
		t.Errorf("the lane commit lacks the worker's feature.txt: %q", tree)
	}
}

// A tracked symlink's change is committed even when its new target is outside the worktree, and the submission names
// nothing left out.
func TestSubmitKeepsATrackedLinkChange(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	path := filepath.Join(y.lane, "tracked")
	link(t, path, "shared.txt")
	y.Git(y.lane, "add", "tracked")
	y.Git(y.lane, "commit", "-qm", "tracked link")
	out := outsideFile(t)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	link(t, path, out)
	if tracked := y.Git(y.lane, "ls-files", "tracked"); tracked != "tracked" {
		t.Fatalf("precondition: ls-files %q; want the link tracked", tracked)
	}
	if st := y.Git(y.lane, "status", "--porcelain", "--", "tracked"); st != "M tracked" {
		t.Fatalf("precondition: git status of tracked %q; want its change", st)
	}

	sha, left := y.submitLeft()
	if len(left) > 0 {
		t.Errorf("the submission left out %q; want the tracked link's change staged and nothing named", left)
	}
	if got := y.Git(y.lane, "show", sha+":tracked"); got != out {
		t.Errorf("the lane commit's tracked link points at %q; want %q", got, out)
	}
}

// A gitignored symlink stays out of the lane commit as git's ignore rules keep it out: it gets no exclude pathspec
// (one naming an ignored path fails git add) and the submission names nothing left out.
func TestSubmitLeavesAnIgnoredLinkUntouched(t *testing.T) {
	t.Parallel()
	const ignored = "ignored-link"
	y := newSx(t)
	y.Write(filepath.Join(".git", "info", "exclude"), y.Read(".git/info/exclude")+"/"+ignored+"\n")
	link(t, filepath.Join(y.lane, ignored), outsideFile(t))
	if fi, err := os.Lstat(filepath.Join(y.lane, ignored)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("precondition: %s is no link (%v)", ignored, err)
	}
	if _, err := project.Git(y.lane, "check-ignore", "-q", ignored); err != nil {
		t.Fatalf("precondition: %s is not ignored: %v", ignored, err)
	}

	sha, left := y.submitLeft()
	if len(left) > 0 {
		t.Errorf("the submission left out %q; want the ignored link as git leaves it and nothing named", left)
	}
	tree := y.Git(y.lane, "ls-tree", "-r", "--name-only", sha)
	if strings.Contains(tree, ignored) {
		t.Errorf("the lane commit holds the ignored link: %q", tree)
	}
	if !slices.Contains(lines(tree), "feature.txt") {
		t.Errorf("the lane commit lacks the worker's feature.txt: %q", tree)
	}
}
