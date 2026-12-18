package plugins

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"obor/internal/project"
	"obor/internal/sysproc"
)

const (
	// removeWait bounds Remove's wait for obor web: its poll, a stop's time from TERM to KILL, and some more.
	removeWait = pollEvery + stopGrace + 4*time.Second
	// removeRetry is how often the supervisor tries again to delete files it could not. It is shorter than removeWait, so
	// a second remove sees one more try.
	removeRetry = 5 * time.Second
)

// ErrStillStopping is a removal that obor web has not finished within removeWait: it finishes it later.
var ErrStillStopping = errors.New("still stopping: obor web removes it once it has stopped")

// Remove removes the plugin name: its process group ends first, then its files go (data/ stays with keepData), then its
// entry. It marks the entry, and from there whoever holds the supervisor lock does the rest: the obor web that runs the
// plugins, or this call when there is none. A removal that was cut short leaves the marked entry, which the next
// supervisor or another Remove finishes; the last Remove's keepData counts.
func Remove(ctx context.Context, env project.Env, name string, keepData bool) error {
	if _, err := UpdateList(env, func(l *List) error {
		i := l.Index(name)
		if i < 0 {
			return fmt.Errorf("no plugin named %q", name)
		}
		l.Plugins[i].Removing, l.Plugins[i].KeepData = true, keepData
		return nil
	}); err != nil {
		return err
	}
	lockPath, err := SupervisorLockPath(env)
	if err != nil {
		return err
	}
	if err := ensurePrivateDir(filepath.Dir(lockPath)); err != nil {
		return fmt.Errorf("obor: cannot prepare %s: %v", filepath.Dir(lockPath), err)
	}
	lock := project.NewLock(lockPath)
	for deadline := time.Now().Add(removeWait); ; {
		// Tried at each turn: an obor web that ends meanwhile leaves the rest to this call.
		got, err := lock.Try()
		if err != nil {
			return fmt.Errorf("obor: cannot lock %s: %v", lockPath, err)
		}
		if got {
			defer lock.Unlock()
			if err := endLeft(ctx, env, name); err != nil {
				return err
			}
			return finishRemoval(env, name)
		}
		l, err := LoadList(env)
		if err != nil {
			return err
		}
		if i := l.Index(name); i < 0 || !l.Plugins[i].Removing {
			return nil
		}
		if !time.Now().Before(deadline) {
			return ErrStillStopping
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(groupPoll):
		}
	}
}

// endLeft ends what an obor web that died left of name's process group. The caller holds the supervisor lock.
func endLeft(ctx context.Context, env project.Env, name string) error {
	st, err := LoadState(env)
	if err != nil {
		return fmt.Errorf("obor: cannot tell whether plugin %s still runs: %v", name, err)
	}
	p := st.Plugins[name]
	if p.PGID <= 0 {
		return nil
	}
	running, err := sysproc.Processes(ctx)
	if err != nil {
		return fmt.Errorf("obor: cannot tell whether plugin %s still runs: %v", name, err)
	}
	if ownGroup(p, running) && !endGroup(p.PGID, stopGrace) {
		return fmt.Errorf("obor: plugin %s: its process group %d does not end", name, p.PGID)
	}
	return nil
}

// finishRemoval deletes the files and then the entry of the plugin name, whose process group has ended. The caller holds
// the supervisor lock. It holds the list's lock throughout, so the choice of data/ cannot change under it; an entry that
// is gone or not being removed is left as it is.
func finishRemoval(env project.Env, name string) error {
	_, err := UpdateList(env, func(l *List) error {
		i := l.Index(name)
		if i < 0 || !l.Plugins[i].Removing {
			return nil
		}
		if err := RemoveFiles(env, name, l.Plugins[i].KeepData); err != nil {
			return err
		}
		l.Plugins = slices.Delete(l.Plugins, i, i+1)
		return nil
	})
	return err
}

// dropOldCode deletes what is in e's src/ besides the commit that e names and now runs: no process runs from it any
// more. It does nothing once the list names another commit: that one's start does it.
func dropOldCode(env project.Env, e Entry) error {
	codeDir, err := CodeDir(env, e.Name, e.Commit)
	if err != nil {
		return err
	}
	src := filepath.Dir(codeDir)
	if found, err := os.ReadDir(src); err != nil || len(found) < 2 {
		return err
	}
	listPath, err := ListPath(env)
	if err != nil {
		return err
	}
	lock, err := lockFile(listPath) // an update places its checkout under this lock
	if err != nil {
		return err
	}
	defer lock.Unlock()
	l, err := LoadList(env)
	if err != nil {
		return err
	}
	if i := l.Index(e.Name); i < 0 || l.Plugins[i].Commit != e.Commit {
		return nil
	}
	found, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, d := range found {
		if d.Name() != e.Commit {
			err = errors.Join(err, os.RemoveAll(filepath.Join(src, d.Name())))
		}
	}
	return err
}
