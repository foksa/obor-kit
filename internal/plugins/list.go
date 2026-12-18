package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"obor/internal/config"
	"obor/internal/project"
)

// The list's bounds.
const (
	maxSourceLen = 2048
	maxRefLen    = 256
	maxPathLen   = 1024
)

// Entry is one plugin in the list ~/.obor/plugins.json.
type Entry struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Linked   bool   `json:"linked,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Path     string `json:"path,omitempty"`
	Commit   string `json:"commit,omitempty"`
	Enabled  bool   `json:"enabled"`
	Restarts int    `json:"restarts,omitempty"`
	// Removing marks a plugin that is being removed: it never starts again, and the holder of the supervisor lock deletes
	// its files and then this entry. KeepData leaves its data/.
	Removing bool `json:"removing,omitempty"`
	KeepData bool `json:"keep_data,omitempty"`
}

// List is ~/.obor/plugins.json, version 1.
type List struct {
	Version *int    `json:"version,omitempty"`
	Plugins []Entry `json:"plugins"`
}

// Index is where name's entry is in the list, -1 when it has none.
func (l List) Index(name string) int {
	return slices.IndexFunc(l.Plugins, func(e Entry) bool { return e.Name == name })
}

// ReadList reads the plugin list: a missing file is the zero List and AbsentRev; the returned rev is config.Rev
// of the bytes parsed.
func ReadList(env project.Env) (List, string, error) {
	path, err := ListPath(env)
	if err != nil {
		return List{}, "", err
	}
	l, rev, err := readListFile(path)
	if err != nil {
		return List{}, "", err
	}
	return l, rev, nil
}

// LoadList is ReadList without its revision.
func LoadList(env project.Env) (List, error) {
	l, _, err := ReadList(env)
	return l, err
}

// SaveList writes l to the plugin list under a bounded lock, checking base against the file's fresh revision
// (ErrConflict) and validating l (ErrInvalid), atomically (0600 in a 0700 directory), refusing a final symlink. It
// returns the new file's revision.
func SaveList(env project.Env, base string, l List) (string, error) {
	path, err := ListPath(env)
	if err != nil {
		return "", err
	}
	if err := ensurePrivateDir(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("obor: cannot prepare %s: %v", filepath.Dir(path), err)
	}
	lock, err := lockFile(path)
	if err != nil {
		return "", err
	}
	defer lock.Unlock()
	if err := checkBase(path, base); err != nil {
		return "", err
	}
	return writeListLocked(path, l)
}

// UpdateList applies update to the plugin list under its lock: it reads the list fresh, calls update and writes
// the result atomically, returning the new revision. Two writers racing both apply their change.
func UpdateList(env project.Env, update func(*List) error) (string, error) {
	path, err := ListPath(env)
	if err != nil {
		return "", err
	}
	if err := ensurePrivateDir(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("obor: cannot prepare %s: %v", filepath.Dir(path), err)
	}
	lock, err := lockFile(path)
	if err != nil {
		return "", err
	}
	defer lock.Unlock()
	l, _, err := readListFile(path)
	if err != nil {
		return "", err
	}
	if err := update(&l); err != nil {
		return "", fmt.Errorf("obor: update plugin list: %v", err)
	}
	return writeListLocked(path, l)
}

// ValidateList checks l: version 1 (absent is 1), every entry's name valid and unique, its source in bounds, a
// linked entry with no ref or commit and a git entry with a full commit, restarts not negative, and keep_data only with
// removing.
func ValidateList(l List) error {
	if l.Version != nil && *l.Version != 1 {
		return fmt.Errorf("version %d (only version 1 is supported)", *l.Version)
	}
	seen := map[string]bool{}
	for i, e := range l.Plugins {
		at := fmt.Sprintf("plugins[%d]", i)
		if !ValidName(e.Name) {
			return fmt.Errorf("%s.name %q is invalid: must match [a-z0-9-]+ with 1 to %d characters", at, e.Name, maxNameLen)
		}
		if seen[e.Name] {
			return fmt.Errorf("%s.name: duplicate plugin %q", at, e.Name)
		}
		seen[e.Name] = true
		if err := checkText(e.Source, at+".source", maxSourceLen); err != nil {
			return err
		}
		if e.Source == "" {
			return fmt.Errorf("%s.source: required", at)
		}
		if e.Linked {
			if e.Ref != "" || e.Commit != "" {
				return fmt.Errorf("%s: a linked plugin has no ref or commit", at)
			}
			if e.Path != "" {
				return fmt.Errorf("%s: a linked plugin has no path inside a checkout", at)
			}
			if !filepath.IsAbs(e.Source) {
				return fmt.Errorf("%s.source %q is not an absolute path", at, e.Source)
			}
		} else {
			if !validCommit(e.Commit) {
				return fmt.Errorf("%s.commit %q is invalid: expected a full lowercase hex commit", at, e.Commit)
			}
			if e.Ref != "" {
				if err := checkText(e.Ref, at+".ref", maxRefLen); err != nil {
					return err
				}
			}
			if e.Path != "" {
				if err := checkText(e.Path, at+".path", maxPathLen); err != nil {
					return err
				}
				if !ValidSubpath(e.Path) {
					return fmt.Errorf("%s.path %q is invalid: expected a relative path inside the checkout", at, e.Path)
				}
			}
		}
		if e.Restarts < 0 {
			return fmt.Errorf("%s.restarts %d is negative", at, e.Restarts)
		}
		if e.KeepData && !e.Removing {
			return fmt.Errorf("%s.keep_data: only a plugin that is being removed has it", at)
		}
	}
	return nil
}

// readListFile reads and validates the list at path.
func readListFile(path string) (List, string, error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return List{}, AbsentRev, nil
	case err != nil:
		return List{}, "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	rev := config.Rev(b)
	if !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) || !json.Valid(b) {
		return List{}, rev, fmt.Errorf("obor: %s is not a JSON object", path)
	}
	var l List
	if err := decodeStrict(b, &l); err != nil {
		return List{}, rev, fmt.Errorf("obor: %s: %v", path, err)
	}
	if err := ValidateList(l); err != nil {
		return List{}, rev, fmt.Errorf("obor: %s: %v", path, err)
	}
	return l, rev, nil
}

// writeListLocked validates and writes l to path (the caller holds the lock).
func writeListLocked(path string, l List) (string, error) {
	if err := ValidateList(l); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	doc := l
	version := 1
	doc.Version = &version
	if doc.Plugins == nil {
		doc.Plugins = []Entry{}
	}
	out, err := marshalDoc(doc)
	if err != nil {
		return "", fmt.Errorf("obor: cannot encode the plugin list: %v", err)
	}
	if err := refuseSymlink(path); err != nil {
		return "", err
	}
	if err := writePrivate(path, out); err != nil {
		return "", fmt.Errorf("obor: cannot write %s: %v", path, err)
	}
	return config.Rev(out), nil
}

// ValidSubpath reports whether p is a clean relative path inside a checkout: not absolute, no ".." component, not "."
// and with no control character.
func ValidSubpath(p string) bool {
	if p == "" || p == "." || filepath.IsAbs(p) || filepath.Clean(p) != p || strings.ContainsFunc(p, unicode.IsControl) {
		return false
	}
	for _, part := range strings.Split(p, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// validCommit reports whether commit is a full lowercase hex git commit (40 or 64 characters).
func validCommit(commit string) bool {
	if len(commit) != 40 && len(commit) != 64 {
		return false
	}
	for i := 0; i < len(commit); i++ {
		c := commit[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// checkText checks s at at: bounded runes and no NUL.
func checkText(s, at string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return fmt.Errorf("%s: too long (limit %d characters)", at, max)
	}
	for _, r := range s {
		if r == 0 {
			return fmt.Errorf("%s: contains a NUL character", at)
		}
	}
	return nil
}

// decodeStrict decodes one JSON value into v, refusing unknown fields.
func decodeStrict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}
