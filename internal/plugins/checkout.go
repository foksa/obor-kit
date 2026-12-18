package plugins

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// checkoutWait bounds the check of a git plugin's checkout before a start.
const checkoutWait = 20 * time.Second

// TreeEntry is one entry of a commit's tree: its mode and object as git writes them, and its path from the root.
type TreeEntry struct{ Mode, Object, Path string }

// The modes of a tree's entries that are a file on disk. A checkout under core.symlinks=false writes a symlink as a
// plain file that holds its target.
const (
	ModeFile    = "100644"
	ModeExec    = "100755"
	ModeSymlink = "120000"
	ModeModule  = "160000"
	ModeTree    = "040000"
)

// CompareCheckout counts the files in dir that are not as tree has them: changed, missing, or not in it. It compares
// bytes, the owner's execute bit and the kind of file, and asks git nothing, so an ignore rule, a filter or an index
// flag hides no file. dir's own .git is left out; an empty directory is no file.
func CompareCheckout(ctx context.Context, dir string, tree []TreeEntry) (int, error) {
	want := map[string]TreeEntry{}
	for _, e := range tree {
		switch e.Mode {
		case ModeFile, ModeExec, ModeSymlink:
			want[e.Path] = e
		case ModeModule, ModeTree:
		default:
			return 0, fmt.Errorf("%s has the unknown mode %s", Clean(e.Path), Clean(e.Mode))
		}
	}
	differ := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			return relErr
		}
		if rel == ".git" {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err != nil { // a directory that cannot be read: what it holds is not known to be the commit's
			differ++
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel = filepath.ToSlash(rel)
		e, ok := want[rel]
		delete(want, rel)
		if !ok || !sameFile(path, e) {
			differ++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return differ + len(want), nil
}

// sameFile reports whether the file at path is e. One that cannot be read is not.
func sameFile(path string, e TreeEntry) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || (fi.Mode()&0o100 != 0) != (e.Mode == ModeExec) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var h hash.Hash = sha1.New()
	if len(e.Object) == hex.EncodedLen(sha256.Size) {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", fi.Size())
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == e.Object
}

// pinned checks that e's checkout is its recorded commit: the state and reason that keep it from a start, both empty
// when it is. A linked plugin has no commit, and a checkout that is not there is check's to report.
func (h host) pinned(ctx context.Context, e Entry) (state, reason string, err error) {
	if e.Linked {
		return "", "", nil
	}
	dir, err := CodeDir(h.env, e.Name, e.Commit)
	if err != nil {
		return StateCannotStart, Clean(err.Error()), err
	}
	if fi, statErr := os.Stat(dir); statErr != nil || !fi.IsDir() {
		return "", "", nil
	}
	if h.checkout == nil {
		err := errors.New("obor cannot check its files")
		return StateCannotStart, StartErrorReason(err), err
	}
	ctx, cancel := context.WithTimeout(ctx, checkoutWait)
	defer cancel()
	n, err := h.checkout(ctx, dir, e.Commit)
	switch {
	case ctx.Err() != nil:
		err := fmt.Errorf("its files were not checked within %s", checkoutWait)
		return StateCannotStart, StartErrorReason(err), err
	case errors.Is(err, exec.ErrNotFound):
		return StateCannotStart, MissingProgramReason("git", WebPath), err
	case err != nil:
		return StateChangedOnDisk, UnreadableCommitReason(e.Commit), err
	case n > 0:
		return StateChangedOnDisk, ChangedOnDiskReason(n, e.Commit), nil
	}
	return "", "", nil
}
