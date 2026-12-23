// Package port holds the ports of obor's core (docs/module-map.md): the interfaces the core drives its adapters
// through and the plain types they exchange. It is a leaf below package app, so an adapter reaches the core's contract
// without importing the core: the terminal's events and snapshot (Pane, Snapshot, Event, Stream, Panes) and the one
// value cmd/obor builds of them (Terminal), the lane table (Lane, Lanes) and the effects (Launcher,
// Prompter, PaneControl, PaneOps, Scratch, LaneSetup and their types).
package port

import (
	"context"
	"errors"

	"obor/internal/osnotify"
)

// Pane is one terminal pane as the core sees it: the pane's own fields and those of the agent that runs in it (none:
// the agent fields are empty). It is the one shape the terminal adapter's agent and pane answers, its snapshot and its
// stream's events use, in terminal-neutral terms (the herdr adapter keeps herdr's own tab and workspace
// ids, and the name it runs an agent under, to itself).
type Pane struct {
	ID string
	// Group is the group the terminal shows the pane in, by the name a person reads (herdr: its workspace's label):
	// the app serves a pane whose group is its project's name. Set by Panes' snapshot and stream; "" in PaneControl's
	// answers and when the terminal reports none.
	Group      string
	Cwd        string
	Label      string // the pane's label (obor's agent name, set by its launch); kept when an event has none
	Agent      string // the agent's kind ("" when none runs)
	Status     string // idle, working, blocked, done, unknown
	Transcript string // the agent's transcript file when the terminal reports one, else ""
	// Session is the agent's raw session as the terminal reports it (an id, or a path), "" when none: the session's
	// identity, independent of whether its transcript file is found.
	Session string
	// Terminal is the terminal's own id of what runs in the pane, kept when the pane moves (herdr: terminal_id): the
	// identity table's key (registry.go); "" when the terminal reports none. Kept when an event has none.
	Terminal string
	// Run names the run of the pane's own program (hc: its shell's pid): the terminal replaces that program, and the
	// agent in it, exactly when Run changes (Snapshot.PaneRuns). "" where the adapter cannot tell. Kept when an event
	// has none. A stream never changes a pane's Run in an event: it ends as a refresh (Refreshed), so the change shows
	// in the next snapshot, which serve's restore compares.
	Run string
	// Note is the terminal's own one-line description of the agent's status (hc: what its OSC 7501 record says, such
	// as "permission: approve Bash: ls"), "" when it gives none: shown (obor status, a blocked pane's needs-you, the
	// web); the one decision on it is the owner's answer at a dialog, which types a text only where the dialog type it
	// names (agents.DialogOf; none named: the kind's rule on the screen, agents.DialogType) takes one.
	Note string
}

// Ready: the pane's agent is idle: it takes a prompt now (done is idle with an unviewed reply).
func (p Pane) Ready() bool { return p.Status == "idle" || p.Status == "done" }

// Busy: the pane's agent works or waits on a person (working, blocked).
func (p Pane) Busy() bool { return p.Status == "working" || p.Status == "blocked" }

// Snapshot is the terminal's session at one moment: every pane.
type Snapshot struct {
	Version string // the terminal's version as the snapshot said ("" when not read)
	// Instance identifies the terminal's run (herdr: its socket file's modification time, in RFC 3339 with
	// nanoseconds, set when the server creates the socket at its start and untouched while it runs): a terminal
	// restart changes it, so it is the instance serve's restore compares (internal/app/restore.go). "" where the
	// adapter cannot tell. It decides serve's restore only where PaneRuns is false.
	Instance string
	// PaneRuns: each pane's Run says when the terminal replaced its program, so serve's restore restarts exactly the
	// panes whose Run changed since serve last saw them (hc). False: the adapter cannot tell which panes lost their
	// program, and a lost connection or a terminal restart loses every pane (herdr: its restart replaces every pane).
	PaneRuns bool
	// Note is the adapter's own sentence when the terminal is newer than the adapter knows (herdr: its protocol above
	// obor's), else "": obor status shows it.
	Note  string
	Panes []Pane
}

// Event kinds.
const (
	EventStatus  = "status"  // Pane's agent, its status or its metadata changed: New
	EventCreated = "created" // a new pane: New
	EventClosed  = "closed"  // Pane was closed
	EventExited  = "exited"  // Pane's shell exited and the terminal removed it
)

// Event is one terminal event. New is the whole pane as the terminal reported it after the event (status, created): it
// replaces what the app knew of the pane, metadata too. An event without it (New.ID "") carries Status and Agent only.
type Event struct {
	Kind, Pane    string
	Status, Agent string
	New           Pane
}

// Stream is one subscription: Snapshot was read once it was live, C carries the later events and closes when the
// stream ends (Err says why). Close ends it.
type Stream struct {
	Snapshot Snapshot
	C        <-chan Event
	Err      func() error
	Close    func()
}

// Refreshed: err ended a stream only so the caller reads a new snapshot and subscribes again (a layout change the
// subscription cannot follow): the app subscribes again with no line in Out.
func Refreshed(err error) bool {
	var e interface{ Refreshed() bool }
	return errors.As(err, &e) && e.Refreshed()
}

// Terminal is the project's terminal as cmd/obor builds it from the project's terminal kind (config.TerminalKind): the
// panes and their events (Panes), the pane operations launch needs and the wakes and lines typed to agents
// (PaneControl, a Prompter) and what setup asks of it (TerminalSetup). They are fields, not one interface: an adapter
// may answer them from separate values (herdr's Setup is one setup run's); a terminal implements all three. Check is
// the terminal's own check, `obor setup check`'s line or its refusal (nil: the terminal has none).
type Terminal struct {
	Panes   Panes
	Control PaneControl
	Setup   TerminalSetup
	Check   func(ctx context.Context) (string, error)
	// Note is the terminal's own line on a version it runs that obor knows less than ("": none, or a known one): obor
	// setup show and obor init's summary print it.
	Note func(ctx context.Context) (string, error)
	// Stream is a pane's raw stream, obor web's terminal view (nil: the terminal offers none).
	Stream PaneStreamer
	// Size sets one pane's size, obor web's Fit (nil: the terminal cannot size one pane alone).
	Size PaneSizer
}

// Panes is a terminal's panes and events, as an adapter implements it.
type Panes interface {
	Subscribe(ctx context.Context) (*Stream, error)
	// Snapshot reads the terminal's session now: one session.snapshot, the same source Subscribe's Snapshot is built
	// from. A pane's cwd can change with no event (a cd in it, obor setup pane moving it into a lane), so the snapshot
	// the stream gave can be stale.
	Snapshot(ctx context.Context) (Snapshot, error)
}

// Notifier is an optional capability of a terminal's Panes: Notify shows the owner a toast (herdr's
// notification.show), a NotShown when it did not. cmd/obor's notification chain puts it after the platform's
// desktop backend; a terminal whose adapter has none gets the platform's script fallback there instead.
type Notifier interface {
	Notify(ctx context.Context, n osnotify.Note) error
}

// Lane is one lane of a project, the lane table's row (checks.LaneTable; obor status --json's lane, which view.Lane
// embeds): its worktree, branch and the task id in it ("": detached, no task id), its state (the Lane* constants;
// Reason says why it is unknown), the model it runs (Type: the dispatch's while it works, else none),
// how long ago its task's task_done was recorded (nil: none), uncommitted changes (Paths: their paths), a live
// warning ("": none) and its agent (derived from the lane). Lanes, the app's read of it, holds Task only while the
// lane works and Dir as the physical path a pane's cwd reports.
type Lane struct {
	Name    string `json:"lane"`
	Type    string `json:"type"`
	Dir     string `json:"dir"`
	Branch  string `json:"branch"`
	Task    string `json:"task"`
	State   string `json:"state"`
	Reason  string `json:"reason"`
	DoneAge *int64 `json:"done_age"`
	// Paths is the lane's uncommitted work as git status --porcelain names it (nil: clean; Dirty): the paths a wait or
	// a refusal names, so the lane's state says why it is no free one.
	Paths   []string `json:"paths,omitempty"`
	Warning string   `json:"warning"`
	Agent   string   `json:"agent,omitempty"`
	// Late is what the store and HEAD say of a lane whose changes git did not read in time (nil: it did, or another
	// read failed). It is for showing only, and only obor web's view reads it (view.shownLanes): a free in it is never
	// an authority for a dispatch, a restore or a drop, which read State.
	Late *LateLane `json:"-"`
}

// LateLane is a lane's state by FreeState without what git did not read in time (no changes, no merge evidence), and
// git's error.
type LateLane struct{ State, Why string }

// Dirty: the lane has uncommitted work (Paths). obor status --json writes it as the lane's "dirty" (view.Lane).
func (l Lane) Dirty() bool { return len(l.Paths) > 0 }

// The lane states Lane.State holds (FreeState's rule; checks.LaneTable.LaneState's doc): a lane is free once
// no task holds it (its row's task landed at the lane's HEAD, or at a HEAD the target branch holds, or it has none) and
// nothing is uncommitted, dirty-free when no task holds it but it has uncommitted changes, working while its row's task
// has not landed or the lane's HEAD is neither the recorded head nor in the target's history, missing when its dir is no
// worktree, unknown when git or the store cannot say. The page's free set (web/src/lib/format.ts) is the two free
// ones, and internal/web's TestTSStringSetsMatchGo keeps it so.
const (
	LaneFree      = "free"
	LaneDirtyFree = "dirty-free"
	LaneWorking   = "working"
	LaneMissing   = "missing"
	LaneUnknown   = "unknown"
)

// Lanes reads a project's lanes (its git reads end with ctx).
type Lanes interface {
	Lanes(ctx context.Context, root string) ([]Lane, error)
}
