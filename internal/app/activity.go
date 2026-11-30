// activity.go: the port the watchdogs read an agent's own record of its work through: its transcript's last write and
// last turn, and whether a child runs under its pane's agent. The core reads no transcript and no process table for it:
// internal/activity implements the port, from the agents' files and the machine's process table.
package app

import (
	"context"
	"errors"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
)

// AgentActivity is what an agent itself records of its work: its transcript's last write and last turn, and whether a
// child runs under its pane's agent. internal/activity implements it; a test scripts it (Options.Activity).
type AgentActivity interface {
	// Transcript is pane's transcript file, its agent of kind k (the project's kind of pane.Agent; nil: none): the path
	// the terminal reports, else the file the pane's session id names under the agent's home ("" when none is found).
	Transcript(k agents.Kind, pane port.Pane) string
	// Activity is when pane's agent (of kind k) last wrote its transcript, the path the pane carries (the recorded
	// session's, sessionPane): known is false when obor cannot tell (no session, a kind whose transcripts obor cannot
	// find, the file not there: unknown, not inactive).
	Activity(k agents.Kind, pane port.Pane) (last time.Time, known bool)
	// Turn is the last turn pane's agent's transcript records, for a kind k whose turns are read (agents.TurnsRead):
	// the file transcript names (its agent's recorded session's), else the one the pane's session names; ok false
	// when obor cannot tell.
	Turn(k agents.Kind, pane port.Pane, transcript string) (agents.Turn, bool)
	// Busy: the agent in pane still runs a child besides the agent CLI (a command, a background job). An error means
	// unknown, not idle.
	Busy(ctx context.Context, pane port.Pane) (bool, error)
}

// activityOf is the app's activity: opt, or noActivity when Options.Activity is nil.
func activityOf(opt AgentActivity) AgentActivity {
	if opt != nil {
		return opt
	}
	return noActivity{}
}

// noActivity is the evidence of an app built without Options.Activity: nothing known, which is never idle.
type noActivity struct{}

var _ AgentActivity = noActivity{}

func (noActivity) Transcript(agents.Kind, port.Pane) string { return "" }

func (noActivity) Activity(agents.Kind, port.Pane) (time.Time, bool) { return time.Time{}, false }

func (noActivity) Turn(agents.Kind, port.Pane, string) (agents.Turn, bool) {
	return agents.Turn{}, false
}

func (noActivity) Busy(context.Context, port.Pane) (bool, error) {
	return false, errors.New("obor: no activity adapter")
}
