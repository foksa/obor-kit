package shown

// The originals: the agents' own files a page was made from. A delete and the sweep remove those that are temporary
// files and leave every other one.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"obor/internal/project"
)

// fate is what a delete does with an original.
type fate int

const (
	stays fate = iota // not a temporary file, or in doubt
	goes              // a temporary file
	gone              // nothing at its path
)

// fateOf is the fate of the original recorded at path. It goes only when path is still its own resolved path (no part
// became a symlink), is a regular file under one of bases, and no folder above it is a git checkout or an obor project.
// The folders are read up to the file system's root, not only to the base: a temp folder may lie in a checkout.
func fateOf(path string, bases []string) fate {
	if !filepath.IsAbs(path) {
		return stays
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return gone
	}
	if err != nil || !fi.Mode().IsRegular() {
		return stays
	}
	if resolved, err := filepath.EvalSymlinks(path); err != nil || resolved != path {
		return stays
	}
	temp := false
	for _, base := range bases {
		temp = temp || under(path, base)
	}
	if !temp {
		return stays
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		for _, mark := range []string{filepath.Join(dir, ".git"), project.ConfigFile(dir)} {
			if _, err := os.Lstat(mark); !errors.Is(err, os.ErrNotExist) {
				return stays
			}
		}
		if dir == filepath.Dir(dir) {
			return goes
		}
	}
}

// tempBases are the machine's temp folders, resolved: /tmp, the process's own and, on macOS, the user's under
// /var/folders, which a process started by launchd may not have in TMPDIR.
func tempBases() []string {
	dirs := []string{"/tmp", os.TempDir()}
	if runtime.GOOS == "darwin" {
		users, _ := filepath.Glob("/var/folders/*/*/T")
		for _, dir := range users {
			if fi, err := os.Stat(dir); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Getuid() {
					dirs = append(dirs, dir)
				}
			}
		}
	}
	var bases []string
	for _, dir := range dirs {
		if real, err := filepath.EvalSymlinks(dir); err == nil && filepath.IsAbs(real) && real != "/" {
			bases = append(bases, real)
		}
	}
	return bases
}

// originals are the recorded paths of the page's files.
func (s Shown) originals() []string {
	if s.Kind != kindImages {
		return []string{s.Path}
	}
	paths := make([]string, len(s.Images))
	for i, im := range s.Images {
		paths[i] = im.Path
	}
	return paths
}

// staying is how many of the page's originals a delete would leave now.
func (s Shown) staying(bases []string) int {
	n := 0
	for _, path := range s.originals() {
		if fateOf(path, bases) == stays {
			n++
		}
	}
	return n
}

// removeOriginals removes the page's temporary originals and says how many went; an error for each that could not be
// removed names the page.
func (s Shown) removeOriginals(bases []string) (removed int, errs []error) {
	for _, path := range s.originals() {
		if fateOf(path, bases) != goes {
			continue
		}
		err := os.Remove(path)
		switch {
		case err == nil:
			removed++
		case !errors.Is(err, os.ErrNotExist):
			errs = append(errs, fmt.Errorf("page %s %q stays: %w", s.ID, s.Title, err))
		}
	}
	return removed, errs
}
