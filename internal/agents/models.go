package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// ModelCache is a kind's cache of its CLI's model list: Path is the file of the list's last good answer ("" : no
// cache), Valid whether bytes read as the kind's list (a file that names no model is no list).
type ModelCache struct {
	Path  string
	Valid func([]byte) bool
}

// Cached is the cached list and whether there is one (no path, no file, or a file that names no model: none).
func (c ModelCache) Cached() ([]byte, bool) {
	if c.Path == "" {
		return nil, false
	}
	b, err := os.ReadFile(c.Path)
	if err != nil || !c.Valid(b) {
		return nil, false
	}
	return b, true
}

// Keep writes out as the cached list: best effort (a cache obor cannot write is no start's failure), through a temp
// file and a rename, so a start reading it at the same time reads a whole list or none.
func (c ModelCache) Keep(out []byte) {
	if c.Path == "" {
		return
	}
	dir := filepath.Dir(c.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.CreateTemp(dir, "models-*")
	if err != nil {
		return
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write(out); err != nil {
		f.Close()
		return
	}
	if err := f.Close(); err != nil {
		return
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return
	}
	os.Rename(name, c.Path)
}

// EffortsCache is a kind's cache of the efforts its CLI states (EffortList: its --help line, a model catalog). File
// keeps the last list read ("": none kept), keyed by the binary Program resolves to on PATH (symlinks followed), its
// size and mtime: a hit costs a stat and a small read, and a CLI update reads the list again. A file older than
// effortsTTL is read again though the binary's key matches, so an update behind a launcher script is picked up within
// a day. Process (nil: none) is for a list that changes without a binary change (a catalog the CLI fetches): a file
// hit does not count, and the list is read once per obor process, kept in Process, which the kind holds for its
// process. Read is the kind's read of the list from the binary (its resolved path): the list (empty: the CLI
// states none) and its source ("claude 2.1.335 --help"); an error: the list could not be read (a timeout, a line that
// no longer parses).
type EffortsCache struct {
	File    string
	Program string
	Process *EffortsMemo
	Read    func(binary string) (list []string, source string, err error)
}

// binaryKey is a CLI binary as an EffortsCache keys it: its resolved path, size and mtime (Unix nanoseconds).
type binaryKey struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

// effortsFile is an EffortsCache's file: the binary the list was read from, the list and its source.
type effortsFile struct {
	Binary binaryKey `json:"binary"`
	List   []string  `json:"list"`
	Source string    `json:"source"`
}

// EffortsMemo are the lists an EffortsCache with Process read in this process, by cache file and binary (the zero
// value holds none).
type EffortsMemo struct{ lists sync.Map }

// memoKey is an EffortsMemo entry: the cache file and the binary its list was read from.
type memoKey struct {
	file string
	bin  binaryKey
}

// effortsTTL is how long an EffortsCache file stands without reading the CLI again: a day, so an update behind a
// launcher script (a new binary at the same path, size and mtime) takes effect within one.
const effortsTTL = 24 * time.Hour

// List is the efforts the CLI states: the file's list when the binary is the one it was read from (Process: this
// process's read of this binary), else Read's, kept. A file older than effortsTTL is read again. Read failing (or no
// binary on PATH): the last kept list with a Warning naming why, and with none kept no list and that Warning.
func (c EffortsCache) List() EffortList {
	file := ModelCache{Path: c.File, Valid: func(b []byte) bool {
		var f effortsFile
		return json.Unmarshal(b, &f) == nil && f.Binary.Path != ""
	}}
	var kept effortsFile
	b, haveKept := file.Cached()
	if haveKept {
		json.Unmarshal(b, &kept)
	}
	fresh := haveKept && !stale(c.File, time.Now())
	bin, err := resolveBinary(c.Program)
	if err == nil {
		memo := memoKey{c.File, bin}
		if c.Process != nil {
			if l, ok := c.Process.lists.Load(memo); ok {
				return l.(EffortList)
			}
		} else if fresh && kept.Binary == bin {
			return EffortList{List: kept.List, Source: kept.Source}
		}
		var list []string
		var source string
		if list, source, err = c.Read(bin.Path); err == nil {
			l := EffortList{List: list, Source: source}
			if out, merr := json.Marshal(effortsFile{Binary: bin, List: list, Source: source}); merr == nil {
				file.Keep(out)
			}
			if c.Process != nil {
				c.Process.lists.Store(memo, l)
			}
			return l
		}
	}
	why := fmt.Sprintf("could not read the efforts %s takes (%v)", c.Program, err)
	if haveKept && len(kept.List) > 0 {
		return EffortList{List: kept.List, Source: kept.Source, Warning: why + ": the list cached from " + kept.Source}
	}
	return EffortList{Warning: why}
}

// stale is whether the cache file at path is older than effortsTTL (a file that cannot be stat'ed is stale: it is
// read again).
func stale(path string, now time.Time) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return true
	}
	return now.Sub(fi.ModTime()) > effortsTTL
}

// resolveBinary is program's binary on PATH (a path with a slash as it is), symlinks followed, with its size and mtime.
func resolveBinary(program string) (binaryKey, error) {
	path, err := exec.LookPath(program)
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		return binaryKey{}, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return binaryKey{}, err
	}
	return binaryKey{Path: path, Size: fi.Size(), Mtime: fi.ModTime().UnixNano()}, nil
}
