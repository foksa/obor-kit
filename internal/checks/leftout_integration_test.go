//go:build integration

package checks

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An untracked file over 5 MB is left out of the lane commit and named with its size: a stray build or archive is no
// file of the task, and the worker's own text work still stages.
func TestSubmitLeavesOutAnUntrackedLargeFile(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "build/artifact.bin"
	y.Write(filepath.Join(y.lane, path), strings.Repeat("x", 6_000_000))
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
	}

	sha, left := y.submitLeft()
	if got := leftText(left); got != path+" (over 5 MB)" {
		t.Errorf("the submission left out %q; want the 6 MB file named with its size", got)
	}
	tree := lines(y.Git(y.lane, "ls-tree", "-r", "--name-only", sha))
	if slices.Contains(tree, path) {
		t.Errorf("the lane commit holds the large file: %q", tree)
	}
	if !slices.Contains(tree, "feature.txt") {
		t.Errorf("the lane commit lacks the worker's feature.txt: %q", tree)
	}
}

// An untracked small executable binary (ELF magic in its first bytes) is left out of the lane commit and named as
// one: a build in the tree is no source of the task.
func TestSubmitLeavesOutAnUntrackedExecutable(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "tool.bin"
	y.Write(filepath.Join(y.lane, path), "\x7fELF\x02\x01\x01\x00"+strings.Repeat("\x00", 32))
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
	}

	sha, left := y.submitLeft()
	if got := leftText(left); got != path+" (executable binary)" {
		t.Errorf("the submission left out %q; want the small ELF named as an executable binary", got)
	}
	tree := lines(y.Git(y.lane, "ls-tree", "-r", "--name-only", sha))
	if slices.Contains(tree, path) {
		t.Errorf("the lane commit holds the executable: %q", tree)
	}
	if !slices.Contains(tree, "feature.txt") {
		t.Errorf("the lane commit lacks the worker's feature.txt: %q", tree)
	}
}

// An untracked small text file stages as today: the size and magic rules leave a task's own files alone.
func TestSubmitStagesAnUntrackedTextFile(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "notes.txt"
	y.Write(filepath.Join(y.lane, path), "notes\n")
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
	}

	sha, left := y.submitLeft()
	if len(left) > 0 {
		t.Errorf("the submission left out %q; want the small text file staged and nothing named", leftText(left))
	}
	tree := lines(y.Git(y.lane, "ls-tree", "-r", "--name-only", sha))
	if !slices.Contains(tree, path) {
		t.Errorf("the lane commit lacks the untracked text file: %q", tree)
	}
}

// A tracked file over 5 MB whose content changes stages as today: the rules read only the untracked files.
func TestSubmitStagesATrackedLargeFileChange(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "data.txt"
	full := filepath.Join(y.lane, path)
	y.Write(full, strings.Repeat("a", 6_000_000))
	y.Git(y.lane, "add", path)
	y.Git(y.lane, "commit", "-qm", "a large tracked file")
	changed := "changed" + strings.Repeat("a", 6_000_000-len("changed"))
	y.Write(full, changed)
	if tracked := y.Git(y.lane, "ls-files", "--", path); tracked != path {
		t.Fatalf("precondition: ls-files %q; want the large file tracked", tracked)
	}
	if st := y.Git(y.lane, "status", "--porcelain", "--", path); st != "M "+path {
		t.Fatalf("precondition: git status of %s %q; want its change", path, st)
	}

	sha, left := y.submitLeft()
	if len(left) > 0 {
		t.Errorf("the submission left out %q; want the tracked large file's change staged and nothing named", leftText(left))
	}
	got := y.Git(y.lane, "show", sha+":"+path)
	if len(got) != len(changed) {
		t.Fatalf("the lane commit's %s is %d bytes; want the tracked file's %d-byte change staged", path, len(got), len(changed))
	}
	if !strings.HasPrefix(got, "changed") {
		t.Errorf("the lane commit's %s does not hold the change (it starts %q)", path, got[:len("changed")])
	}
}
