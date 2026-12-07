// kindswitch.go: a project's move to another terminal kind drops the records serve kept for the old terminal.
package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"obor/internal/config"
	"obor/internal/project"
)

// SwitchKind makes kind the terminal kind of cfg's project (project.RecordKind) while no serve runs: when the kind
// it runs is another (config.TerminalKind: the recorded one, else project.terminal while none is recorded, else
// herdr's), the old terminal's instance and panes' runs are removed first, so the next serve neither restores nor
// skips anything on the new terminal and watches it afresh. The identity table's start rows name the old terminal's
// pane and terminal ids, which no pane of the new one has (herdr's wN:pN and term_…, hc's tN, Rex's block:…), so every
// agent is identified afresh by its label and session; each agent's next start replaces its row. line says what was
// done ("": kind was the recorded one).
func SwitchKind(cfg *config.Config, kind string) (line string, err error) {
	root, was := cfg.Root, cfg.TerminalKind()
	if was == kind && cfg.KindRecorded() {
		return "", nil
	}
	if was != kind {
		for _, f := range []string{InstanceFile(root), RunsFile(root)} {
			if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("terminal: %s's record %s not removed: %v", was, filepath.Base(f), err)
			}
		}
	}
	if err := project.RecordKind(root, kind); err != nil {
		return "", fmt.Errorf("terminal kind not recorded: %v", err)
	}
	if was == kind {
		return fmt.Sprintf("terminal: %s recorded", kind), nil
	}
	return fmt.Sprintf("terminal: %s recorded, %s's instance and panes' runs dropped (its panes are identified afresh)",
		kind, was), nil
}
