package shown

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The sweep's retentions: a page stays 30 days after its last show (updated), and a leftover temp file stays a day.
const (
	sweepKeep  = 30 * 24 * time.Hour
	tempKeep   = 24 * time.Hour
	tempPrefix = ".obor-tmp-"
)

// Sweep removes what root's shown folder no longer needs, under the folder's lock: a page whose last show
// (updated) is over 30 days ago goes, seen or not, its record first and then its content and seen files; content
// and seen files no remaining record names go; a temp file over a day old goes. Files of other names stay. It
// returns the nightly report's lines: one naming the count removed, and one per removal it could not make (the
// sweep goes on).
func Sweep(root string, now time.Time) []string {
	dir := Dir(root)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var lines []string
	if err := withLock(root, func() error {
		lines = sweepDir(dir, now)
		return nil
	}); err != nil {
		return []string{"sweep " + err.Error()}
	}
	return lines
}

// sweepDir is Sweep's work inside dir under the lock.
func sweepDir(dir string, now time.Time) []string {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []string{fmt.Sprintf("sweep shown: %v", err)}
	}
	var lines []string
	removed := 0
	remove := func(path string) {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		if err != nil {
			lines = append(lines, fmt.Sprintf("sweep shown: %v", err))
			return
		}
		removed++
	}
	// The records first: an expired page's record goes, and a record that stays keeps its content and seen file.
	kept := map[string]int{} // a remaining record's id -> its current revision
	cutoff := now.Add(-sweepKeep).Unix()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !validID(id) {
			continue
		}
		rec, ok := readRecord(dir, id)
		if !ok {
			continue // a record that does not parse names no content
		}
		if rec.Updated >= cutoff {
			kept[id] = rec.Rev
			continue
		}
		path := filepath.Join(dir, name)
		err := os.Remove(path)
		switch {
		case err == nil:
			removed++
		case errors.Is(err, os.ErrNotExist):
			// already gone: nothing to remove
		default:
			lines = append(lines, fmt.Sprintf("sweep shown: %v", err))
			kept[id] = rec.Rev // the record stayed, so its content and seen file stay too
		}
	}
	// Then the content, seen and temp files no remaining record needs.
	tempCutoff := now.Add(-tempKeep)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		path := filepath.Join(dir, name)
		if strings.HasPrefix(name, tempPrefix) {
			if fi, err := e.Info(); err == nil && fi.ModTime().Before(tempCutoff) {
				remove(path)
			}
			continue
		}
		id, rest, ok := strings.Cut(name, ".")
		if !ok || !validID(id) {
			continue
		}
		if rest == "seen" {
			if _, ok := kept[id]; !ok {
				remove(path)
			}
			continue
		}
		if rev, ok := contentRev(rest); ok && kept[id] != rev {
			remove(path)
		}
	}
	if removed > 0 {
		lines = append([]string{fmt.Sprintf("sweep shown: %d removed", removed)}, lines...)
	}
	return lines
}

// contentRev is a content file's revision suffix: a canonical positive decimal revision.
func contentRev(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || strconv.Itoa(n) != s {
		return 0, false
	}
	return n, true
}
