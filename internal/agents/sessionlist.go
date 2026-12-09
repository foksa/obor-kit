package agents

// The kinds' listing of their CLI's saved sessions, the other half of SessionDeleter: a machine-wide prune
// (obor sessions prune) and the live probes' teardown read every kind's store, and only the kind knows where its
// CLI keeps one. A kit kind implements ListSessions (its package's); a plugin kind has no listing call, so its
// sessions are not pruned. The helpers below are the file and path forms every listing shares.

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// SessionListing is one saved session a kind's store holds, as its kind read it.
type SessionListing struct {
	ID         string
	Cwd        string            // the session's cwd ("" when the store does not record one)
	Ambiguous  bool              // the store's encoded cwd matched two or more known worktrees, so no single cwd is read
	Transcript string            // its transcript file ("" when the kind keeps none)
	Bytes      int64             // what the session takes on disk now
	Env        map[string]string // the store's own variables when it is not the user's (a probe's scratch home), nil otherwise
}

// SessionLister is a kind's ListSessions: every saved session of its CLI, with warnings for stores it could not read
// (the rest is still listed). env is the environment the CLI's store paths are read from (HOME and the kind's own
// dir variable); known are the worktree paths a listing decodes an encoded cwd against (each project's lanes and
// role worktrees; only Claude encodes one); probes are the probe dirs whose scratch stores and session files are
// read too.
type SessionLister func(env func(string) string, known, probes []string) (found []SessionListing, warnings []string)

// PathBytes is path's size: a file's size, or a tree's files added up (0 when it is missing or unreadable).
func PathBytes(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	if !fi.IsDir() {
		return fi.Size()
	}
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// FirstLine is path's first line (bounded), ok false when it cannot be read or is empty.
func FirstLine(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, _ := bufio.NewReader(io.LimitReader(f, 1<<20)).ReadBytes('\n')
	if len(b) == 0 {
		return "", false
	}
	return string(b), true
}

// NewestVersioned is dir's file named prefix<N>suffix with the highest N ("" when there is none).
func NewestVersioned(dir, prefix, suffix string) string {
	files, _ := filepath.Glob(filepath.Join(dir, prefix+"*"+suffix))
	best, bestN := "", -1
	for _, f := range files {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), prefix), suffix))
		if err == nil && n > bestN {
			best, bestN = f, n
		}
	}
	return best
}

// IsDir reports path is a directory.
func IsDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// AbsClean is p absolute and clean, without resolving symlinks (/tmp and /private/tmp stay apart).
func AbsClean(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

// CleanPath is p with its symlinks resolved, an ancestor's too when p itself is gone (a probe's cwd no longer
// exists after the probe): a temp dir is /var/folders in one form and /private/var/folders in the other.
func CleanPath(p string) string {
	if p == "" {
		return ""
	}
	abs := AbsClean(p)
	real, rest := abs, ""
	for {
		if r, err := filepath.EvalSymlinks(real); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(real)
		if parent == real {
			return abs
		}
		rest = filepath.Join(filepath.Base(real), rest)
		real = parent
	}
}

// PathForms is p as AbsClean and as CleanPath: a path that is gone cannot be resolved, and a temp dir may be
// /var/folders in one form and /private/var/folders in the other.
func PathForms(p string) []string {
	a, b := AbsClean(p), CleanPath(p)
	if a == b {
		return []string{a}
	}
	return []string{a, b}
}

// UnderDir reports p is strictly under base, both cleaned (the base itself is not under it, and a sibling sharing a
// name prefix is outside).
func UnderDir(base, p string) bool {
	if base == "" || p == "" {
		return false
	}
	for _, b := range PathForms(base) {
		for _, q := range PathForms(p) {
			rel, err := filepath.Rel(b, q)
			if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}
