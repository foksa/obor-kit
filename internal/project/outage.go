package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Outage is a terminal kind's outage as the machine records it (OutageFile): one record for every project's serve on
// that terminal, so the owner gets one note per outage, whichever serve posts it and however often a serve restarts.
type Outage struct {
	Since time.Time `json:"since"`          // when the first serve found the terminal not running
	Noted time.Time `json:"noted,omitzero"` // when a serve claimed the outage's owner note (zero: none has)
}

// OutageFile is the record of terminal's outage: <state home>/terminal-gone-<terminal>.json, there while it lasts.
func OutageFile(env Env, terminal string) string {
	return filepath.Join(StateHome(env), "terminal-gone-"+SafeName(terminal)+".json")
}

// BeginOutage is terminal's outage in force, recorded as begun at since when none is.
func BeginOutage(env Env, terminal string, since time.Time) (Outage, error) {
	var o Outage
	err := withOutage(env, terminal, func(path string) error {
		var ok bool
		var err error
		if o, ok, err = readOutage(path); ok || err != nil {
			return err
		}
		o = Outage{Since: since}
		return writeOutage(path, o)
	})
	return o, err
}

// ClaimOutageNote claims the one owner note of terminal's outage at now: true for the one caller that posts it, false
// when a serve has claimed it, or no outage is in force (another serve found the terminal back).
func ClaimOutageNote(env Env, terminal string, now time.Time) (bool, error) {
	claimed := false
	err := withOutage(env, terminal, func(path string) error {
		o, ok, err := readOutage(path)
		if err != nil || !ok || !o.Noted.IsZero() {
			return err
		}
		o.Noted = now
		if err := writeOutage(path, o); err != nil {
			return err
		}
		claimed = true
		return nil
	})
	return claimed, err
}

// EndOutage ends terminal's outage and returns it as it was recorded (zero: none was in force).
func EndOutage(env Env, terminal string) (Outage, error) {
	if _, err := os.Stat(OutageFile(env, terminal)); errors.Is(err, os.ErrNotExist) {
		return Outage{}, nil
	}
	var o Outage
	err := withOutage(env, terminal, func(path string) error {
		o, _, _ = readOutage(path) // one that cannot be read ends all the same
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
	return o, err
}

// outageWait bounds the wait for the record's lock, held for one read and one write.
const outageWait = 2 * time.Second

// withOutage runs f on terminal's record under the record's lock.
func withOutage(env Env, terminal string, f func(path string) error) error {
	if terminal == "" {
		return errors.New("the terminal's outage: no terminal kind named")
	}
	path := OutageFile(env, terminal)
	lock := NewLock(path + ".lock")
	if err := lock.Wait(context.Background(), outageWait); err != nil {
		return fmt.Errorf("the record of %s's outage: %w", terminal, err)
	}
	defer lock.Unlock()
	return f(path)
}

// readOutage is the record at path; ok false when there is none, or it does not parse (the next write replaces it).
func readOutage(path string) (o Outage, ok bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Outage{}, false, nil
	}
	if err != nil {
		return Outage{}, false, err
	}
	if json.Unmarshal(b, &o) != nil || o.Since.IsZero() {
		return Outage{}, false, nil
	}
	return o, true, nil
}

func writeOutage(path string, o Outage) error {
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return WriteAtomic(path, append(b, '\n'))
}
