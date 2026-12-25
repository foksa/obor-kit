package kind

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"syscall"
)

// scratchDigitsRe is the <digits> folder name Claude gives one session under <temp base>/s/: digits only.
var scratchDigitsRe = regexp.MustCompile(`^[0-9]+$`)

// scratchDeletedRe is a scratch folder renamed for removal: obor-deleted-<digits>.
var scratchDeletedRe = regexp.MustCompile(`^obor-deleted-[0-9]+$`)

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

// removeScratch renames the <digits> folder of scratch, a session's Claude scratchpad path, to a free
// obor-deleted-<digits> name in <temp base>/s/ and starts one detached `/bin/rm -rf --` for it and the leftovers in
// s/ (this user's plain folders named obor-deleted-<digits>, never a symlink), returning without waiting. The path
// comes from outside, so it is accepted only when it is <temp base>/s/<digits>/scratchpad after symlinks are
// resolved, neither folder is a symlink, and both are folders of this user; any other path removes nothing and says
// why. A folder already gone or renamed is a success, and a failed rename or start is an error. said tells that the
// folder is being removed, not that it was.
func removeScratch(env map[string]string, scratch string) (string, error) {
	return removeScratchUsing(env, scratch, startScratchRemove)
}

// removeScratchUsing is removeScratch with start launching the detached remover of its paths.
func removeScratchUsing(env map[string]string, scratch string, start func([]string) error) (string, error) {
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
	sDir := filepath.Join(base, "s")
	resolvedDir := filepath.Join(sDir, digits)
	if !scratchExist && !digitsExist {
		leftovers, err := scratchLeftovers(sDir)
		if err != nil {
			return "", err
		}
		if len(leftovers) > 0 {
			if err := start(leftovers); err != nil {
				return "", err
			}
			for _, p := range leftovers {
				if filepath.Base(p) == "obor-deleted-"+digits {
					return "its scratch folder is being removed", nil
				}
			}
		}
		return "nothing of its scratch folder left", nil
	}
	if scratchExist && !digitsExist {
		return refuse("its folder is missing")
	}
	leftovers, err := scratchLeftovers(sDir)
	if err != nil {
		return "", err
	}
	target, err := renameScratchFolder(sDir, digits, resolvedDir)
	if err != nil {
		return "", err
	}
	paths := leftovers
	if target != "" {
		paths = append([]string{target}, leftovers...)
	}
	if len(paths) > 0 {
		if err := start(paths); err != nil {
			return "", err
		}
	}
	return "its scratch folder is being removed", nil
}

// renameScratchFolder renames digitsDir to a free obor-deleted-<digits> name in sDir (a different name of that shape
// when the first exists, never merging into an existing entry) and returns the new path. A folder gone meanwhile is
// the rename that already ran: the returned path is "".
func renameScratchFolder(sDir, digits, digitsDir string) (string, error) {
	for n := 0; n < 1000; n++ {
		target := filepath.Join(sDir, deletedScratchName(digits, n))
		if _, err := os.Lstat(target); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err := os.Rename(digitsDir, target); err != nil {
			if _, lerr := os.Lstat(digitsDir); errors.Is(lerr, fs.ErrNotExist) {
				return "", nil
			}
			if _, terr := os.Lstat(target); terr == nil {
				continue
			}
			return "", err
		}
		return target, nil
	}
	return "", fmt.Errorf("no free obor-deleted-%s name in %s", digits, sDir)
}

// deletedScratchName is the n-th name of a scratch folder renamed for removal: obor-deleted-<digits>, then the
// digits with n appended (still a number of the same shape).
func deletedScratchName(digits string, n int) string {
	if n == 0 {
		return "obor-deleted-" + digits
	}
	return "obor-deleted-" + digits + strconv.Itoa(n)
}

// scratchLeftovers is the leftovers in sDir: entries named exactly obor-deleted-<digits> that are this user's plain
// folders, never a symlink; any other entry is not one.
func scratchLeftovers(sDir string) ([]string, error) {
	entries, err := os.ReadDir(sDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !scratchDeletedRe.MatchString(e.Name()) {
			continue
		}
		p := filepath.Join(sDir, e.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() || !ownedByMe(fi) {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// startScratchRemove starts `/bin/rm -rf -- paths` in a detached process (its own session, no terminal, output
// discarded) and returns once it started; a goroutine reaps it, so no zombie stays under serve.
func startScratchRemove(paths []string) error {
	cmd := exec.Command("/bin/rm", append([]string{"-rf", "--"}, paths...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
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
