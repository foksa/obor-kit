package plugins

import (
	"fmt"
	"math"

	"obor/internal/project"
)

// SetEnabled switches the plugin name on or off in the list. Turning a plugin on raises its restart counter, so one
// that was off starts again at once.
func SetEnabled(env project.Env, name string, enabled bool) error {
	return changeEntry(env, name, func(e *Entry) error {
		if enabled && !e.Enabled {
			if err := e.RequestRestart(); err != nil {
				return err
			}
		}
		e.Enabled = enabled
		return nil
	})
}

// RequestRestart has the supervisor stop and start the plugin name: a change of its restart counter does. A
// disabled plugin is refused: enable it first.
func RequestRestart(env project.Env, name string) error {
	return changeEntry(env, name, func(e *Entry) error {
		if !e.Enabled {
			return fmt.Errorf("plugin %q is disabled: enable it first", name)
		}
		return e.RequestRestart()
	})
}

// RequestRestart raises e's restart counter, up to its limit.
func (e *Entry) RequestRestart() error {
	if e.Restarts == math.MaxInt {
		return fmt.Errorf("plugin %q: restart count is at its limit", e.Name)
	}
	e.Restarts++
	return nil
}

// Lookup is name's entry in l, refused when it is being removed: every verb that changes a plugin gets it here.
func (l *List) Lookup(name string) (*Entry, error) {
	i := l.Index(name)
	if i < 0 {
		return nil, fmt.Errorf("no plugin named %q", name)
	}
	e := &l.Plugins[i]
	if err := e.Changeable(); err != nil {
		return nil, err
	}
	return e, nil
}

// changeEntry applies change to name's entry in the list. One that is being removed is not changed.
func changeEntry(env project.Env, name string, change func(*Entry) error) error {
	_, err := UpdateList(env, func(l *List) error {
		e, err := l.Lookup(name)
		if err != nil {
			return err
		}
		return change(e)
	})
	return err
}

// Changeable is why e takes no change: it is being removed, and a file written now could outlive it.
func (e Entry) Changeable() error {
	if e.Removing {
		return fmt.Errorf("plugin %q is being removed", e.Name)
	}
	return nil
}
