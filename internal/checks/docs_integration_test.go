//go:build integration

package checks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGrepDocs: a search's hit is a line of a markdown file git's index tracks that holds every word, case aside, as a
// fixed string; a line holding only some of them is no hit, a file git does not track (an untracked .md) or one that is
// not markdown is not searched, and no match is no error. The tracked docs' files are read in the checkout, not the
// index's blobs: an unstaged edit is searched at its checkout line numbers, and a tracked doc deleted from the
// checkout, or replaced by a symlink, is skipped.
func TestGrepDocs(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(path, text string) {
		t.Helper()
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "t@example.com")
	git("config", "user.name", "t")
	write("docs/a.md", "# a\nalpha beta on one line\nalpha only here\nbeta only here\nMiXeD CaSe both\n")
	write("notes.txt", "alpha beta, not markdown\n")
	for _, f := range []string{"edited", "gone", "linked"} {
		write("docs/"+f+".md", "committed "+f+"\n")
	}
	git("add", ".")
	git("commit", "-q", "-m", "one")
	write("docs/draft.md", "untracked alpha beta\n")

	ctx := context.Background()
	grep := func(words ...string) []DocMatch {
		t.Helper()
		ms, err := GrepDocs(ctx, root, words)
		if err != nil {
			t.Fatalf("GrepDocs%v: %v", words, err)
		}
		return ms
	}
	if got := grep("committed"); len(got) != 3 {
		t.Fatalf("precondition: GrepDocs(committed) = %+v, want the three committed docs' lines", got)
	}
	// The checkout, not the index: a tracked doc edited without staging (its committed line gone, a new line at
	// its checkout line number), one deleted from the checkout and one replaced by a symlink (not read, so nothing
	// outside the root is a hit) are read as the checkout has them, without an error.
	write("docs/edited.md", "# edited\nunstaged zeta\n")
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("outside secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"gone", "linked"} {
		if err := os.Remove(filepath.Join(root, "docs", f+".md")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "docs", "linked.md")); err != nil {
		t.Fatal(err)
	}
	if got, want := grep("zeta"), (DocMatch{Path: "docs/edited.md", Line: 2, Text: "unstaged zeta"}); len(got) != 1 || got[0] != want {
		t.Errorf("GrepDocs(zeta) = %+v, want only %+v: the checkout's line 2, which the index does not have", got, want)
	}
	want := DocMatch{Path: "docs/a.md", Line: 2, Text: "alpha beta on one line"}
	if got := grep("alpha", "beta"); len(got) != 1 || got[0] != want {
		t.Errorf("GrepDocs(alpha, beta) = %+v, want only %+v: a line holding both words (lines 3 and 4 hold one each)", got, want)
	}
	if got := grep("mixed", "CASE"); len(got) != 1 || got[0].Path != "docs/a.md" || got[0].Line != 5 {
		t.Errorf("GrepDocs(mixed, CASE) = %+v, want docs/a.md:5: case aside", got)
	}
	got := grep("alpha")
	if len(got) != 2 || got[0].Line != 2 || got[1].Line != 3 {
		t.Errorf("GrepDocs(alpha) = %+v, want docs/a.md's lines 2 and 3, and neither the untracked draft nor notes.txt", got)
	}
	for _, words := range [][]string{{"untracked"}, {"alpha", "zzz"}, {"alpha", "-n"}, nil, {"committed"}, {"secret"}} {
		if got := grep(words...); len(got) != 0 {
			t.Errorf("GrepDocs%v = %+v, want no hit", words, got)
		}
	}
}

// TestTrackedDocs: the doc list is the .md files git tracks under the root, in every directory, each with its newest
// commit's time; an untracked file, a gitignored one, a symlink and a non-markdown file are not in it, and HEAD is the
// sha rev-parse names. IndexFile is true only for a path the index tracks as a regular file (a staged one too, one git
// rm --cached dropped not), and DocsIndex is the index file's key, new after a git add.
func TestTrackedDocs(t *testing.T) {
	root := t.TempDir()
	git := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(path, text string) {
		t.Helper()
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(ts string) []string {
		return []string{"GIT_AUTHOR_DATE=" + ts + " +0000", "GIT_COMMITTER_DATE=" + ts + " +0000"}
	}
	git(nil, "init", "-q", "-b", "main")
	git(nil, "config", "user.email", "t@example.com")
	git(nil, "config", "user.name", "t")
	write("README.md", "# readme\n")
	write("docs/plan/a.md", "# a\n")
	write("main.go", "package main\n")
	write(".gitignore", "docs/reviews/\n")
	git(nil, "add", ".")
	git(at("1700000000"), "commit", "-q", "-m", "one")
	write("docs/plan/a.md", "# a, again\n")
	write("BACKLOG.md", "# backlog\n")
	if err := os.Symlink("README.md", filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	git(nil, "add", ".")
	git(at("1700000500"), "commit", "-q", "-m", "two")
	write("docs/staged.md", "staged, not committed\n")
	git(nil, "add", "docs/staged.md")
	write("draft.md", "untracked\n")
	write("docs/reviews/RV-1.md", "gitignored\n")

	ctx := context.Background()
	st := git(nil, "status", "--porcelain", "--ignored")
	if !strings.Contains(st, "!! docs/reviews/") || !strings.Contains(st, "?? draft.md") {
		t.Fatalf("precondition: git status has the ignored review and the untracked draft:\n%s", st)
	}
	docs, err := TrackedDocs(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, d := range docs {
		got[d.Path] = d.Updated
	}
	want := map[string]int64{"BACKLOG.md": 1700000500, "README.md": 1700000000, "docs/plan/a.md": 1700000500,
		"docs/staged.md": 0}
	if len(got) != len(want) {
		t.Errorf("TrackedDocs = %v, want %v", got, want)
	}
	for p, ts := range want {
		if u, ok := got[p]; !ok || u != ts {
			t.Errorf("%s: updated %d (listed %v), want %d", p, u, ok, ts)
		}
	}
	for _, p := range []string{"draft.md", "docs/reviews/RV-1.md", "link.md", "main.go"} {
		if _, ok := got[p]; ok {
			t.Errorf("%s is listed: untracked, gitignored, symlinked and non-markdown files are not", p)
		}
	}
	head, err := DocsHead(ctx, root)
	if want := git(nil, "rev-parse", "HEAD"); err != nil || head+"\n" != want {
		t.Errorf("DocsHead = %q, %v; want %q", head, err, want)
	}
	for _, c := range []struct {
		path string
		want bool
	}{
		{"README.md", true}, {"docs/staged.md", true}, {"draft.md", false}, {"link.md", false},
		{"docs/reviews/RV-1.md", false}, {"docs", false}, {"missing.md", false},
	} {
		if got, err := IndexFile(ctx, root, c.path); err != nil || got != c.want {
			t.Errorf("IndexFile(%s) = %v, %v; want %v", c.path, got, err, c.want)
		}
	}
	mtime, size, err := DocsIndex(root)
	if err != nil || mtime == 0 || size == 0 {
		t.Fatalf("DocsIndex = %d, %d, %v; want the index file's key", mtime, size, err)
	}
	write("docs/later.md", "later\n")
	git(nil, "add", "docs/later.md")
	if m2, s2, err := DocsIndex(root); err != nil || (m2 == mtime && s2 == size) {
		t.Errorf("DocsIndex after git add = %d, %d, %v; want a new key", m2, s2, err)
	}
	if got, err := IndexFile(ctx, root, "docs/later.md"); err != nil || !got {
		t.Errorf("IndexFile of a newly staged doc = %v, %v; want true", got, err)
	}
	write("docs/a[1].md", "brackets\n")
	git(nil, "add", "docs/a[1].md")
	if got, err := IndexFile(ctx, root, "docs/a[1].md"); err != nil || !got {
		t.Errorf("IndexFile of a staged name with glob characters = %v, %v; want true", got, err)
	}
	git(nil, "rm", "-q", "--cached", "README.md")
	if got, err := IndexFile(ctx, root, "README.md"); err != nil || got {
		t.Errorf("IndexFile of a doc git rm --cached dropped = %v, %v; want false", got, err)
	}
}
