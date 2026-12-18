package plugins

import (
	"fmt"
	"math"

	"obor/internal/project"
)

// SetEnabled switches the plugin name on or off in the list.
func SetEnabled(env project.Env, name string, enabled bool) error {
	return changeEntry(env, name, func(e *Entry) error {
		e.Enabled = enabled
		return nil
	})
}

// RequestRestart has the supervisor stop and start the plugin name: a change of its restart counter does.
func RequestRestart(env project.Env, name string) error {
	return changeEntry(env, name, func(e *Entry) error {
		if e.Restarts == math.MaxInt {
			return fmt.Errorf("plugin %q: restart count is at its limit", name)
		}
		e.Restarts++
		return nil
	})
}

// changeEntry applies change to name's entry in the list. One that is being removed is not changed.
func changeEntry(env project.Env, name string, change func(*Entry) error) error {
	_, err := UpdateList(env, func(l *List) error {
		for i := range l.Plugins {
			if e := &l.Plugins[i]; e.Name == name {
				if err := e.Changeable(); err != nil {
					return err
				}
				return change(e)
			}
		}
		return fmt.Errorf("no plugin named %q", name)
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
