//go:build integration

package checks

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An untracked file over 5 MB is a stray named with its size: a stray build or archive is no file of the task, and the
// worker's own text work is not a stray.
func TestStraysNameAnUntrackedLargeFile(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "build/artifact.bin"
	y.Write(filepath.Join(y.lane, path), strings.Repeat("x", 6_000_000))
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
	}

	if got := strayText(y.strays()); got != path+" (over 5 MB)" {
		t.Errorf("the lane's strays %q; want the 6 MB file named with its size", got)
	}
}

// An untracked small executable binary (ELF magic in its first bytes) is a stray named as one: a build in the tree is
// no source of the task.
func TestStraysNameAnUntrackedExecutable(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "tool.bin"
	y.Write(filepath.Join(y.lane, path), "\x7fELF\x02\x01\x01\x00"+strings.Repeat("\x00", 32))
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
	}

	if got := strayText(y.strays()); got != path+" (executable binary)" {
		t.Errorf("the lane's strays %q; want the small ELF named as an executable binary", got)
	}
}

// An untracked small text file is no stray: the size and magic rules leave a task's own files alone, and the submission
// commits it.
func TestAnUntrackedTextFileIsNoStray(t *testing.T) {
	t.Parallel()
	y := newSx(t)
	const path = "notes.txt"
	y.Write(filepath.Join(y.lane, path), "notes\n")
	if st := y.Git(y.lane, "status", "--porcelain", "--untracked-files=all", "--", path); st != "?? "+path {
		t.Fatalf("precondition: git status of %s %q; want it untracked", path, st)
	}

	if got := strayText(y.strays()); got != "" {
		t.Errorf("the lane's strays %q; want the small text file no stray", got)
	}
	sha := y.submit()
	tree := lines(y.Git(y.lane, "ls-tree", "-r", "--name-only", sha))
	if !slices.Contains(tree, path) {
		t.Errorf("the lane commit lacks the untracked text file: %q", tree)
	}
}

// A gitignored file over 5 MB is no stray, however large: git's ignore rules keep it out of the untracked read, and it
// stays out of the lane commit.
func TestAnIgnoredLargeFileIsNoStray(t *testing.T) {
	t.Parallel()
	const path = "dist.tar"
	y := newSx(t)
	y.Write(filepath.Join(".git", "info", "exclude"), y.Read(".git/info/exclude")+"/"+path+"\n")
	y.Write(filepath.Join(y.lane, path), strings.Repeat("x", 6_000_000))
	if _, err := y.s.call(y.lane, "check-ignore", "-q", path); err != nil {
		t.Fatalf("precondition: %s is not ignored: %v", path, err)
	}

	if got := strayText(y.strays()); got != "" {
		t.Errorf("the lane's strays %q; want the ignored large file no stray", got)
	}
	sha := y.submit()
	if tree := y.Git(y.lane, "ls-tree", "-r", "--name-only", sha); slices.Contains(lines(tree), path) {
		t.Errorf("the lane commit holds the ignored large file: %q", tree)
	}
}

// A tracked file over 5 MB whose content changes is no stray: the strays read only the untracked files, and the
// submission commits the change.
func TestATrackedLargeFileChangeIsNoStray(t *testing.T) {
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

	if got := strayText(y.strays()); got != "" {
		t.Errorf("the lane's strays %q; want the tracked large file's change no stray", got)
	}
	sha := y.submit()
	got := y.Git(y.lane, "show", sha+":"+path)
	if len(got) != len(changed) {
		t.Fatalf("the lane commit's %s is %d bytes; want the tracked file's %d-byte change staged", path, len(got), len(changed))
	}
	if !strings.HasPrefix(got, "changed") {
		t.Errorf("the lane commit's %s does not hold the change (it starts %q)", path, got[:len("changed")])
	}
}
