package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// DeleteLimit bounds one run of a kind CLI's session delete (under the delete-session call's 30 s).
const DeleteLimit = 20 * time.Second

// sessionIDRe is the shape of a session id a kind deletes: a word of letters, digits, `_`, `.` and `-` that starts
// with a letter or digit, so it is never read as a flag, never names a path's parent and never names every session.
var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// CheckSessionID refuses an id a delete must not run with: empty (a CLI's clean with no id cleans them all), a
// flag, or a path.
func CheckSessionID(id string) error {
	if !sessionIDRe.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("session id %q: not a session id (letters, digits, _ . -)", id)
	}
	return nil
}

// goneRe is a CLI's word for a session it does not have: its delete of a session already gone is a success.
var goneRe = regexp.MustCompile(`(?i)not found|no such|does not exist|doesn't exist|no saved session|unknown session|matched 0`)

// DeleteByCLI runs argv, a kind CLI's delete of one session, as RunGroup does under DeleteLimit, with env's non-empty
// values (the request's snapshot: HOME, the CLI's own config dir) over the process's own: said is the command and its
// output's last line. A failure whose output says the session is not there is a delete that succeeded (a delete runs
// again after a crash); any other failure is the error.
func DeleteByCLI(env map[string]string, argv ...string) (said string, err error) {
	var vars []string
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if env[k] != "" {
			vars = append(vars, k+"="+env[k])
		}
	}
	stdout, stderr, err := RunGroup(DeleteLimit, 0, "", vars, argv...)
	cmd := strings.Join(argv, " ")
	out := strings.TrimSpace(string(stdout) + "\n" + string(stderr))
	switch {
	case err != nil && goneRe.MatchString(out):
		return cmd + ": already gone (" + LastLine(out) + ")", nil
	case err != nil:
		return "", fmt.Errorf("%s: %w", cmd, err)
	case LastLine(out) != "":
		return cmd + ": " + LastLine(out), nil
	}
	return cmd, nil
}

// RemovePaths removes each of paths (a file, or a dir with what it holds) that is under base (both read through their
// symlinks: a temp dir's /var is /private/var): one missing is gone already, and a path outside base is never
// touched. said names what it removed ("nothing of <what> left" when none was there); the error names each path it
// could not remove.
func RemovePaths(base, what string, paths []string) (said string, err error) {
	var removed, failed []string
	seen := map[string]bool{}
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}
	for _, p := range paths {
		p = filepath.Clean(p)
		if real, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
			p = filepath.Join(real, filepath.Base(p))
		}
		if seen[p] || !under(base, p) {
			continue
		}
		seen[p] = true
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		removed = append(removed, p)
	}
	if len(failed) > 0 {
		return "", errors.New(strings.Join(failed, "; "))
	}
	if len(removed) == 0 {
		return "nothing of " + what + " left", nil
	}
	return "removed " + strings.Join(removed, ", "), nil
}

// under: p is base or below it (both clean; base "" is no base, so nothing is).
func under(base, p string) bool {
	if base == "" {
		return false
	}
	base = filepath.Clean(base)
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
