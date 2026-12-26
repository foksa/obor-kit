package project

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// NoAgent is since when no agent of a project has been live, as its serve counts it: a state file, not a fact, because
// Seen moves with every minute of the count.
type NoAgent struct {
	Since time.Time `json:"since"` // the count's start, moved on by the time no read told
	Seen  time.Time `json:"seen"`  // the last read that found no agent
}

// NoAgentFile is the record of root's count: <root>/.obor/state/no-agent.json, there while no agent is live.
func NoAgentFile(root string) string { return filepath.Join(StateDir(root), "no-agent.json") }

// ReadNoAgent is root's recorded count (zero: none, or a file that does not parse).
func ReadNoAgent(root string) (NoAgent, error) {
	b, err := os.ReadFile(NoAgentFile(root))
	if errors.Is(err, os.ErrNotExist) {
		return NoAgent{}, nil
	}
	if err != nil {
		return NoAgent{}, err
	}
	var n NoAgent
	if json.Unmarshal(b, &n) != nil || n.Since.IsZero() || n.Seen.IsZero() {
		return NoAgent{}, nil
	}
	return n, nil
}

// WriteNoAgent records root's count.
func WriteNoAgent(root string, n NoAgent) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return WriteAtomic(NoAgentFile(root), append(b, '\n'))
}

// EndNoAgent removes root's count (none: nil).
func EndNoAgent(root string) error { return removeFile(NoAgentFile(root)) }
