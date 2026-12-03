package agents

import (
	"os"
	"path/filepath"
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
