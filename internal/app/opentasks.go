package app

import (
	"errors"
	"io/fs"

	"obor/internal/app/event"
)

// OpenTasks is the tasks of the project at root that have not ended, in task order, by the fold serve makes of the
// event log at its start (the merge loop's: a task is open from its dispatch, or its wait for others, until it is
// merged, dropped or rejected). It reads the log read-only, so it works with serve down; a project serve never
// loaded has no log and no open task. An unreadable log is an error: nothing is known of its tasks.
func OpenTasks(root string) ([]string, error) {
	recs, err := event.ReadLog(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := &proj{folded: newFolded(), waitLine: map[string]waitRefusal{}}
	for _, r := range recs {
		if !notRunResult(r) && !p.lateSubmission(r) {
			p.foldLoop(r)
		}
	}
	var open []string
	for _, task := range p.loopTasks() {
		if !states[p.folded.loop[task].state].ended {
			open = append(open, task)
		}
	}
	return open, nil
}
