package view

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/config"
	"obor/internal/store"
)

// reading is a load's outside facts beyond the project's files and store: serve's status (ask), the lane table's git,
// the agents' one ps and their panes' process info. Zero fields are the real things but info, which the caller
// supplies (the read model has no terminal); a test sets them to count what a read spawns.
type reading struct {
	ask   func(ctx context.Context, path string) (wire.Status, error)
	git   func(ctx context.Context, dir string, args ...string) (string, error)
	procs func(ctx context.Context) ([]Proc, error)
	info  func(ctx context.Context, pane string) (port.ProcessInfo, error)
}

// inputs is what the reads share: one config snapshot (cfg; warn is its line for a key this binary does not know), the
// lane table (rows are the store's; States runs git), serve's answer (serr: it gave none) and the store (nil: none yet).
// close ends the store; err is the config's: the project cannot be read at all.
type inputs struct {
	p     *checks.LaneTable
	cfg   *config.Config
	warn  string
	ss    wire.Status
	serr  error
	db    *sql.DB
	close func()
	err   error
}

// open reads one load's shared inputs (one config snapshot per request).
func (r reading) open(ctx context.Context, root string) inputs {
	in := inputs{close: func() {}}
	cfg, warn, err := config.LoadReader(root)
	if err != nil {
		in.err = err
		return in
	}
	in.cfg, in.warn, in.p = cfg, warn, r.lanes(ctx, cfg)
	in.ss, in.serr = r.status(ctx, cfg.Root)
	in.db, in.close = storeAt(cfg.Root)
	return in
}

// Load is reading{}.load: the project's whole view, built as `obor status --json` builds it but for a lane whose changes
// git did not read in time (shownLanes). `obor web` builds every project of the machine this way; the CLI builds the
// same Input itself, since it also needs the config for serve's and web's service lines. info is the terminal's process
// info of one pane (ScanBackground; nil: no background processes read).
func Load(ctx context.Context, root string, now time.Time, events int,
	info func(ctx context.Context, pane string) (port.ProcessInfo, error)) (Project, error) {
	return reading{info: info}.load(ctx, root, now, events)
}

// load is Load: serve is asked (down: its error, not an error here), the lane table is read from git and the store
// read-only (closed before it returns). A config key this binary does not know is a note, not an error
// (config.LoadReader).
func (r reading) load(ctx context.Context, root string, now time.Time, events int) (Project, error) {
	in := r.open(ctx, root)
	defer in.close()
	if in.err != nil {
		return Project{}, in.err
	}
	return Build(Input{Status: in.ss, Err: in.serr, Lanes: in.p, DB: in.db, Now: now, Events: events,
		Notes: Notes(in.cfg.Root, in.warn), Background: r.background(ctx, in.cfg.Root, in.ss, in.serr), Page: true}), nil
}

// LoadTask is the task pages' read, narrow: serve's answer, one config read and the store's lane rows and
// specs. It runs no git and no ps: a task page needs its task and its needs-you; the lanes' git facts are the
// overview's.
func LoadTask(ctx context.Context, root string) (Detail, error) {
	return reading{}.task(ctx, root)
}

func (r reading) task(ctx context.Context, root string) (Detail, error) {
	in := r.open(ctx, root)
	defer in.close()
	if in.err != nil {
		return Detail{}, in.err
	}
	rows, _ := in.p.Rows()
	v := Project{}
	ps := serveOf(&v, in.ss, in.serr, in.p, nil)
	v.Tasks = tasks(ps, rowLanes(in.cfg, rows), readSpecs(in.db))
	return Detail{Root: in.cfg.Root, Project: v}, nil
}

// Rows is the agent rows' read: serve's answer and the project as far as one row reaches (the lead, the role agents,
// the agents serve sees, and each configured lane's agent with the store's task and serve's pane status), plus the
// config a row's verbs, lane names and prompt limit come from. It runs no git and no ps: a lane's state and the
// overview's background processes are the overview's.
type Rows struct {
	Project Project
	Config  *config.Config
}

// LoadRows is the agent rows' read, narrow: serve's answer, one config read and the store's lane rows. It runs no
// git and no ps: the v1 agents route and a stream's status read build their rows from it, never the overview.
func LoadRows(ctx context.Context, root string) (Rows, error) {
	return reading{}.rows(ctx, root)
}

func (r reading) rows(ctx context.Context, root string) (Rows, error) {
	in := r.open(ctx, root)
	defer in.close()
	if in.err != nil {
		return Rows{}, in.err
	}
	v := Project{}
	ps := serveOf(&v, in.ss, in.serr, in.p, nil)
	lanes, _ := in.p.Rows()
	v.Lanes = agentLanes(in.cfg, lanes, ps)
	return Rows{Project: v, Config: in.cfg}, nil
}

// LoadAgent is the agent pages' read, narrow: serve's answer, one config read and its role rows. It runs no
// git and no ps: the page's history is the store's (Detail.Agent) and the agent's long-running processes are the
// overview's.
func LoadAgent(ctx context.Context, root string) (Detail, error) {
	return reading{}.agent(ctx, root)
}

func (r reading) agent(ctx context.Context, root string) (Detail, error) {
	in := r.open(ctx, root)
	defer in.close()
	if in.err != nil {
		return Detail{}, in.err
	}
	v := Project{}
	serveOf(&v, in.ss, in.serr, in.p, nil)
	return Detail{Root: in.cfg.Root, Project: v}, nil
}

// status is wire.Ask for the serve of the project at root (a test's own when set).
func (r reading) status(ctx context.Context, root string) (wire.Status, error) {
	if r.ask != nil {
		return r.ask(ctx, wire.SocketPath(root))
	}
	return wire.Ask(ctx, wire.SocketPath(root))
}

// lanes is cfg's lane table, its git reads run by r.git (project.GitCtx when nil).
func (r reading) lanes(ctx context.Context, cfg *config.Config) *checks.LaneTable {
	p := checks.NewLaneTable(ctx, cfg)
	p.Git = r.git
	return p
}

// shownLanes is p's lanes as obor web shows them: a lane whose changes git did not read in time has the state the store
// and its HEAD give now (port.Lane.Late), with git's error as its reason, in place of unknown.
func shownLanes(p *checks.LaneTable) []port.Lane {
	out := slices.Clone(p.States())
	for i, s := range out {
		if s.Late != nil {
			s.State, s.Reason = s.Late.State, s.Late.Why
			out[i] = p.Stored(s)
		}
	}
	return out
}

// storeAt is the project's store at root, read-only, and the func that closes it (no project root or no store yet: a
// nil handle and a no-op, as the readers of the view read).
func storeAt(root string) (*sql.DB, func()) {
	if root == "" {
		return nil, func() {}
	}
	db, _ := store.OpenAt(root)
	if db == nil {
		return nil, func() {}
	}
	return db, func() { db.Close() }
}

// rowLanes is the store's lanes rows as lane statuses: what the lanes table alone says of a lane (no git), for a read
// that needs a task's lane and agent, not a lane's state or dirty worktree.
func rowLanes(cfg *config.Config, rows map[string]store.LaneRow) []port.Lane {
	out := make([]port.Lane, 0, len(rows))
	for _, lane := range slices.Sorted(maps.Keys(rows)) {
		out = append(out, port.Lane{Name: lane, Task: rows[lane].Task, Agent: cfg.AgentName("worker", lane)})
	}
	return out
}

// agentLanes is the lanes the agent rows read: every configured lane in config order, its store task and its derived
// worker agent, with serve's agent in it (name, status, note) when serve sees one. No git: a lane's state and dirty
// worktree are the overview's.
func agentLanes(cfg *config.Config, rows map[string]store.LaneRow, ps wire.ProjectStatus) []Lane {
	lanes := cfg.Lanes()
	out := make([]Lane, 0, len(lanes))
	for _, lane := range lanes {
		l := Lane{Lane: port.Lane{Name: lane.Name, Task: rows[lane.Name].Task, Agent: cfg.AgentName("worker", lane.Name)}}
		if a, ok := serveAgent(ps, lane.Name); ok {
			l.Agent, l.AgentStatus, l.AgentNote = a.Name, a.Status, a.Note
		}
		out = append(out, l)
	}
	return out
}
