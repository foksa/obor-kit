package kind

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"

	"obor/internal/agents"
)

// scratchDigitsRe is the <digits> folder name Claude gives one session under <temp base>/s/: digits only.
var scratchDigitsRe = regexp.MustCompile(`^[0-9]+$`)

// claudeTempBase is the user's own Claude temp dir: CLAUDE_CODE_TMPDIR's value when set, else /tmp on macOS and
// TMPDIR (os.tmpdir) on Linux, with Claude's /claude-<uid> folder appended (Claude Code's env-vars and
// claude-directory docs).
func claudeTempBase(env map[string]string) string {
	tmp := "/tmp"
	if runtime.GOOS != "darwin" {
		if v := env["TMPDIR"]; v != "" {
			tmp = v
		}
	}
	if v := env["CLAUDE_CODE_TMPDIR"]; v != "" {
		tmp = v
	}
	return filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))
}

// removeScratch removes the <digits> folder of scratch, a session's Claude scratchpad path, through agents.RemovePaths.
// The path comes from outside, so it is accepted only when it is <temp base>/s/<digits>/scratchpad after symlinks are
// resolved, neither folder is a symlink, and both are folders of this user; any other path removes nothing and says
// why. A folder already gone is a success, and a failed removal is an error. The said line names what happened.
func removeScratch(env map[string]string, scratch string) (string, error) {
	refuse := func(why string) (string, error) { return "its scratch folder not removed: " + why, nil }
	if scratch == "" {
		return refuse("no scratch path")
	}
	if !filepath.IsAbs(scratch) || filepath.Clean(scratch) != scratch {
		return refuse("not a Claude scratchpad path")
	}
	if filepath.Base(scratch) != "scratchpad" {
		return refuse("not a Claude scratchpad path")
	}
	digitsDir := filepath.Dir(scratch)
	digits := filepath.Base(digitsDir)
	if !scratchDigitsRe.MatchString(digits) || filepath.Base(filepath.Dir(digitsDir)) != "s" {
		return refuse("not a Claude scratchpad path")
	}
	base := resolvePath(claudeTempBase(env))
	want := filepath.Join(base, "s", digits, "scratchpad")

	// What exists must be this user's plain folders: a symlink in place of the scratchpad or its <digits> folder, or
	// another user's folder, is refused before anything is removed.
	fi, err := os.Lstat(scratch)
	scratchExist := err == nil
	switch {
	case err == nil:
		if fi.Mode()&os.ModeSymlink != 0 {
			return refuse("the scratchpad folder is a symlink")
		}
		if !fi.IsDir() {
			return refuse("the scratchpad is not a folder")
		}
		if !ownedByMe(fi) {
			return refuse("the scratchpad folder is owned by another user")
		}
	case errors.Is(err, fs.ErrNotExist):
	default:
		return "", err
	}
	di, derr := os.Lstat(digitsDir)
	digitsExist := derr == nil
	switch {
	case derr == nil:
		if why := scratchFolderProblem(digits, di); why != "" {
			return refuse(why)
		}
	case errors.Is(derr, fs.ErrNotExist):
	case derr != nil:
		return "", derr
	}
	if resolvePath(scratch) != want {
		return refuse("not in the Claude temp directory")
	}
	if !scratchExist && !digitsExist {
		return "nothing of its scratch folder left", nil
	}
	if scratchExist && !digitsExist {
		return refuse("its folder is missing")
	}
	said, err := agents.RemovePaths(base, "its scratch folder", []string{digitsDir})
	if err != nil {
		return "", err
	}
	return said, nil
}

// scratchFolderProblem is why fi, the <digits> folder named digits, cannot be removed: a symlink, not a folder, or
// another user's; "" it is this user's folder.
func scratchFolderProblem(digits string, fi os.FileInfo) string {
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return "the " + digits + " folder is a symlink"
	case !fi.IsDir():
		return "the " + digits + " folder is not a folder"
	case !ownedByMe(fi):
		return "the " + digits + " folder is owned by another user"
	}
	return ""
}

// resolvePath is p with the symlinks of its existing prefix resolved (a path that does not exist yet keeps its
// names after the nearest existing ancestor, as a folder already gone must still tell its place).
func resolvePath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	var tail []string
	cur := p
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(append([]string{real}, tail...)...)
		}
	}
}

// ownedByMe is whether fi is owned by the current user.
func ownedByMe(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
