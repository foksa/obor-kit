package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/settings"
)

// AbsentRev is the revision of no file: the base a save names when it builds on a missing file.
const AbsentRev = settings.AbsentRev

// ErrConflict is a save whose base is not the file's current revision.
var ErrConflict = errors.New("the file changed since it was read")

// ErrInvalid is a save or check that validation refused.
var ErrInvalid = errors.New("invalid plugin file")

// saveWait bounds a save's wait for its file lock.
const saveWait = 10 * time.Second

// lockFile takes path's sibling lock file, bounded by saveWait.
func lockFile(path string) (*project.Lock, error) {
	l := project.NewLock(path + ".lock")
	l.Output = io.Discard
	ctx, cancel := context.WithTimeout(context.Background(), saveWait)
	defer cancel()
	if err := l.Wait(ctx, saveWait); err != nil {
		return nil, fmt.Errorf("obor: cannot lock %s: %v", path, err)
	}
	return l, nil
}

// currentRev is path's revision: AbsentRev for no file, config.Rev of its bytes otherwise.
func currentRev(path string) (string, error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return AbsentRev, nil
	case err != nil:
		return "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	return config.Rev(b), nil
}

// checkBase refuses base when it is not path's current revision.
func checkBase(path, base string) error {
	cur, err := currentRev(path)
	if err != nil {
		return err
	}
	if base != cur {
		return fmt.Errorf("%w (base %s, file %s)", ErrConflict, base, cur)
	}
	return nil
}

// ensurePrivateDir makes dir exist with mode 0700.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// refuseSymlink refuses to write through a final symlink.
func refuseSymlink(path string) error {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("obor: %s is a symlink: refusing to write through a link", path)
	}
	return nil
}

// writePrivate writes data atomically to path (0600) in a 0700 directory.
func writePrivate(path string, data []byte) error {
	if err := ensurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	return project.WritePrivate(path, data)
}

// marshalDoc is v as indented JSON with a final newline.
func marshalDoc(v any) ([]byte, error) {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
