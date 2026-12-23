// Package view is the project's read model: one function, Build, joins obor serve's status answer (none when
// serve is down), the git lane table and the store (read-only) into one Project, and Load is that build for a project at
// a root. Every reader of project state goes through this package: `obor status` prints the Project as JSON or renders it
// as text, and the web UI serves it. The drill-down pages read narrow: LoadTask, LoadAgent and LoadSetup build
// only what their page needs — no git and no ps for a task or an agent page. app never imports view; only entry packages
// do (internal/checks/treescan/boundary_test.go).
package view

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// Project is the project's state as one struct (the `obor status --json` shape): serve up or down, what serve does
// without an agent (running, pending), the lanes (the store's rows and what git says of each worktree, with serve's
// task and agent), serve's open tasks and agents, the role agents, needs-you with the commands that answer it, the
// last full check, the pause, the lines not typed yet, the review line, the lead's watches, the queue and the recent
// events.
type Project struct {
	Serve Serve `json:"serve"`
	// Web is the machine's obor web agent: one service job for every project's page. A nil Web is a
	// host without a service manager, and the reader prints no line. The caller fills it (cmd/obor asks the service adapter).
	Web       *Web               `json:"web,omitempty"`
	Running   []Running          `json:"running"`
	Pending   []wire.PendingStep `json:"pending"` // the open command steps whose effect does not run now
	Lanes     []Lane             `json:"lanes"`
	Tasks     map[string]Task    `json:"tasks"`          // every task the view knows, by id (tasks)
	Agents    []wire.AgentStatus `json:"agents"`         // the agents serve sees in the project
	Roles     []Role             `json:"roles"`          // the role agents on no lane (integrator, reviewer, deep dive, advisor)
	Lead      *Role              `json:"lead,omitempty"` // the lead's agent, when serve sees its pane (its background processes)
	NeedsYou  []NeedsYou         `json:"needs_you"`
	FullCheck *FullCheck         `json:"full_check"`
	Paused    *Pause             `json:"paused"`
	// ModelPauses is the model pauses in force (obor pause --model), by model name (the Setup page;
	// obor status --json prints them as model_pauses).
	ModelPauses map[string]*Pause      `json:"model_pauses,omitempty"`
	Messages    []wire.MessageStatus   `json:"messages"`              // the lines not typed yet
	Review      string                 `json:"review,omitempty"`      // the open review request, or "review due: …"
	ReviewOpen  *wire.ReviewOpenStatus `json:"review_open,omitempty"` // the open review and its stage (nil: none)
	Watches     []wire.WatchStatus     `json:"watches,omitempty"`     // the lead's open watches (obor status)
	// Idle is the project's idle state: the pipeline is empty, what ended it and the lead's acknowledgement.
	// obor status and obor web show it; a dispatch or a review request ends it.
	Idle *Idle `json:"idle,omitempty"`
	// OwnerWait is the owner-wait in force (obor idle --owner), whatever the pipeline does: obor status and obor web
	// show it.
	OwnerWait *wire.OwnerWaitStatus `json:"owner_wait,omitempty"`
	Queue     Queue                 `json:"queue"`
	Events    []Event               `json:"events"` // the newest worded records, newest first
	Facts     []event.Record        `json:"-"`      // serve's facts in force (obor status --facts)
	// Untested is the agent kinds whose version differs from their last green live conformance record
	// (.obor/state/<kind>-live-version), by tool name: "claude 2.1.355 (was 2.1.352), pi 1.11.0 (was 1.10.0)";
	// "" when every kind matches or no kit kind has a live-record file (obor status prints it as the untested line).
	Untested string `json:"untested,omitempty"`
	// Notes are the project's own lines above serve's: a config key this binary does not know, a stopped
	// project (Notes builds them); then serve's line on a lane table older than its tick.
	Notes []string `json:"notes,omitempty"`
}

// Running is one step that runs without an agent (wire.RunningStep) with the configured command it runs ("": a
// step of git alone, such as publish); the text renderers count its elapsed time from Since.
type Running struct {
	Step    string `json:"step"` // gate, publish, after_merge, nightly or restart
	Task    string `json:"task,omitempty"`
	Command string `json:"command,omitempty"`
	Since   int64  `json:"since"`
	// Waits, Cuts: a pending self-restart's wait and the work it cuts past its bound (wire.RunningStep).
	Waits string `json:"waits,omitempty"`
	Cuts  string `json:"cuts,omitempty"`
}

// Serve: serve answered (Up, since when) or not (Error); the project's state in it.
type Serve struct {
	Up           bool   `json:"up"`
	Since        string `json:"since,omitempty"`
	Error        string `json:"error,omitempty"`         // why it is down
	Terminal     bool   `json:"terminal"`                // serve's terminal subscription is live
	TerminalNote string `json:"terminal_note,omitempty"` // the adapter's note on a terminal newer than it knows
	// Outage is the terminal's outage while Terminal is false (nil: none).
	Outage *wire.OutageStatus `json:"outage,omitempty"`
	// Skew names the agents whose calls carry another obor release than serve's, with both versions ("" when none;
	// wire.Status.Skew). The reader prints it.
	Skew     string `json:"skew,omitempty"`
	Project  bool   `json:"project"`             // serve has this project loaded
	Starting bool   `json:"starting,omitempty"`  // it has read no terminal snapshot yet: its agents are not known
	Merging  bool   `json:"merging"`             // its merge loop runs for it
	LogError string `json:"log_error,omitempty"` // its event log's last append error
	PID      int    `json:"pid,omitempty"`       // the serve that answered (its serve.flock's pid)
	// Backend is the service manager of the project's serve job: "launchd", "systemd" or "none" (no manager);
	// "": not asked.
	Backend string `json:"backend,omitempty"`
	// State is that job as its manager reports it, against the serve that answered: "running" (the manager's
	// process is the serve that answered), "loaded" (the manager has the job, and the serve that answered is
	// another process or none), "none" (the manager has no such job, or there is no manager), "could not ask"
	// (the manager could not be asked); "": not asked.
	State string `json:"state,omitempty"`
	// Launchd is the project's launchd agent, for readers of the JSON field: on launchd, "none", "loaded" or
	// "running" as State reads (a manager that could not be asked reads "none"); "": not launchd, or not asked.
	// The caller fills PID, Backend, State and Launchd (cmd/obor asks the service adapter).
	Launchd   string    `json:"launchd,omitempty"`
	SinceTime time.Time `json:"-"` // Since, parsed (zero: unknown)
}

// Web is the machine's obor web page agent: one service job, obor.web, for every project's page. Backend is its
// manager ("launchd", "systemd" or "none"); State is "running" (PID is its process, URL the page), "none" (no
// such job, or none running) or "could not ask" (the manager could not be asked). Launchd carries State on
// launchd ("running" or "none"; a manager that could not be asked reads "none") and is empty elsewhere. obor
// status prints its line; a nil Web is a host without a service manager.
type Web struct {
	Backend string `json:"backend,omitempty"`
	State   string `json:"state,omitempty"`
	Launchd string `json:"launchd,omitempty"`
	PID     int    `json:"pid,omitempty"`
	URL     string `json:"url,omitempty"`
}

// Lane is one configured lane: the lane table's row (port.Lane: its worktree as git and the store's row say, its task
// by id, Project.Tasks has the task's own fields; its Agent is serve's agent in the lane, else the lane row's),
// a restart in progress, the agent's status and whether it is free.
type Lane struct {
	port.Lane
	Op          string `json:"op,omitempty"`
	AgentStatus string `json:"agent_status,omitempty"`
	// AgentNote is the agent's pane note as serve sees it (wire.AgentStatus.Note), "" when none: shown only.
	AgentNote string `json:"agent_note,omitempty"`
	// Free: no task holds the lane: its state column is the one free rule's free or dirty-free (port.FreeState: its
	// row's task landed at the lane's HEAD or a lane HEAD the target holds, or it has none) and so serve has no phase of a
	// task on it (a free lane keeps its last branch's task).
	Free bool `json:"free"`
	// Column is the state column of obor status: serve's phase of the task (computed once, by serve),
	// else the lane's State (no task serve has: free, dirty-free, working, missing).
	Column string `json:"column"`
	// Since is when the state column began, as far as the view can tell (epoch seconds; nil: unknown, or a lane with
	// no task): the needs-you's fact, the gate or publish running on the task, the task_done's record (submitted), the
	// lane row's dispatch (a task working). obor web's fleet page shows it.
	Since *int64 `json:"since,omitempty"`
	// ReadAge is how old git's part of the row is, in seconds, when the lane's git read failed and the row is the last
	// good one (LaneMemory; Reason is the error). nil: git answered, or no good row is known.
	ReadAge *int64 `json:"read_age,omitempty"`
	// Background is the lane agent's long-running background processes (Input.Background).
	Background []Background `json:"background,omitempty"`
}

// MarshalJSON writes l flat, the lane table's fields first, with an empty branch, task, reason and warning as null
// (obor status --json and types.ts: string | null), and its dirty (port.Lane.Dirty: derived from its paths) last.
func (l Lane) MarshalJSON() ([]byte, error) {
	type flat Lane // no MarshalJSON: encoding/json writes the fields
	b, err := json.Marshal(struct {
		flat
		Dirty bool `json:"dirty"`
	}{flat(l), l.Dirty()})
	if err != nil {
		return nil, err
	}
	// These keys come before any nested object, and an unescaped `,"` never occurs inside a JSON string: the first
	// match is the lane's own key.
	for _, k := range []string{"branch", "task", "reason", "warning"} {
		b = bytes.Replace(b, []byte(`,"`+k+`":""`), []byte(`,"`+k+`":null`), 1)
	}
	return b, nil
}

// Job is an open job: its id (<task>/<attempt>/<step>) and whether its agent's job_next fetched it.
type Job struct {
	ID        string `json:"id"`
	Delivered bool   `json:"delivered"`
}

// Role is a role agent on no lane: its role and agent name, the model it runs as the Setup page names it
// (config.ModelRef: "opus:high"; "": the lead's row), its pane's status and for how long (seconds; Status "": serve
// sees no pane of it; RoleStopped: serve or the lead stopped it), the brief it is on (nil: none) and its current
// recorded session.
type Role struct {
	Role    string            `json:"role"`
	Agent   string            `json:"agent"`
	Type    string            `json:"type,omitempty"`
	Status  string            `json:"status,omitempty"`
	Note    string            `json:"note,omitempty"` // its pane's note (wire.AgentStatus.Note): shown only
	Age     int64             `json:"age,omitempty"`
	Brief   *wire.BriefStatus `json:"brief,omitempty"`
	Session string            `json:"session,omitempty"`
	// Background is the agent's long-running background processes (Input.Background).
	Background []Background `json:"background,omitempty"`
}

// NeedsYou is one needs-you fact in force, of a task by id (its lane is the task's) or of the project (its loop
// error, its lines).
type NeedsYou struct {
	Task string `json:"task"`
	// Reason is the fact's text (describe.NeedsText): its reason, then a blocked pane's question and where a person
	// answers it.
	Reason string `json:"reason"`
	Answer string `json:"answer,omitempty"` // the commands that answer it (serve's ProjectStatus.Answers)
	Since  int64  `json:"since,omitempty"`  // when serve recorded the fact (epoch seconds)
}

// FullCheck is the last full check (.obor/state/last-full-check).
type FullCheck struct {
	SHA     string `json:"sha"`
	Verdict string `json:"verdict"` // GREEN | RED
	At      int64  `json:"at"`
	Summary string `json:"summary"`
}

// Pause is serve's pause in force (event.Pause): until (epoch seconds; null: until cleared), why, who paused.
type Pause struct {
	Until  *int64 `json:"until"`
	Reason string `json:"reason"`
	By     string `json:"by,omitempty"`
}

// Idle is the project's idle state: since when the pipeline is empty, what ended it, and the lead's
// acknowledgement, as serve sends it.
type Idle = wire.IdleStatus

// Input is what Build joins: serve's answer (Err: it gave none), the lane table, the store (nil: none yet), the
// clock and how many worded events to keep.
type Input struct {
	Status wire.Status
	Err    error
	Lanes  *checks.LaneTable
	DB     *sql.DB
	Now    time.Time
	Events int
	Notes  []string // the project's own lines (Notes)
	// Background is each agent's long-running background processes by agent name (ScanBackground; nil: none read).
	Background map[string][]Background
	// Memory is obor web's last good lane rows (nil: none kept; obor status shows a failed read as unknown).
	Memory *LaneMemory
}

// Notes is the project's own lines for Input.Notes: warn (config.LoadReader's, "" for none), then
// project.StoppedLine when root is stopped (obor stop).
func Notes(root, warn string) []string {
	var out []string
	if warn != "" {
		out = append(out, warn)
	}
	if project.Stopped(root) {
		out = append(out, project.StoppedLine)
	}
	return out
}

// RoleStopped is a Role's Status when its only labelled pane is at its shell: serve stopped the agent once its work was
// done or the lead did, and no pane runs it.
const RoleStopped = "stopped"

// Build is the project's view: serve's answer joined to the lane table and the store. Serve down: its error, no
// agents and no roles (nothing stale), the lanes from git and the store alone.
func Build(in Input) Project {
	p := in.Lanes
	v := Project{Lanes: []Lane{}, Agents: []wire.AgentStatus{}, Roles: []Role{},
		NeedsYou: []NeedsYou{}, Messages: []wire.MessageStatus{}, Running: []Running{}, Pending: []wire.PendingStep{},
		Events: []Event{}, Notes: in.Notes}
	ps := serveOf(&v, in.Status, in.Err, p, in.Background)
	specs, starts := readSpecs(in.DB), startsOf(ps)
	states, ages := in.Memory.recall(p, in.Now)
	rows, _ := p.Rows()
	v.Tasks = tasks(ps, states, specs)
	for i, s := range states {
		l := lane(p, s, &v, ps, rows[s.Name], starts)
		l.ReadAge = ages[i]
		if l.Agent != "" {
			l.Background = in.Background[l.Agent]
		}
		v.Lanes = append(v.Lanes, l)
	}
	v.FullCheck = readFullCheck(p.Root, "last-full-check")
	v.Untested = untested(p.Root, in.DB)
	v.Queue = queue(&v, ps, p.Cfg.NightlyAt(), specs, dispatchedTasks(in.DB), in.Now)
	v.Events = events(in.DB, in.Events, v.Serve)
	return v
}

// serveOf is Build's mapping of serve's answer into v (up or down, running, pending, agents, the role rows and the
// lead, messages, review, watches, idle, facts, needs-you, the pauses and the notes it carries) and the status it read.
// p is the project's lane table: the configured command a running step runs is p's, and a serve of another project
// answers none of it. bg is each agent's background processes (nil: none read).
func serveOf(v *Project, ss wire.Status, err error, p *checks.LaneTable, bg map[string][]Background) wire.ProjectStatus {
	var ps wire.ProjectStatus
	if err != nil {
		v.Serve.Error = err.Error()
		v.NeedsYou = needsYou(ps)
		return ps
	}
	v.Serve.Up, v.Serve.Since, v.Serve.Terminal, v.Serve.TerminalNote, v.Serve.Skew = true, ss.Since, ss.Connected, ss.TerminalNote, ss.Skew
	v.Serve.Outage = ss.Outage
	v.Serve.SinceTime, _ = time.Parse(time.RFC3339, ss.Since)
	if x := ss.Project; x != nil && filepath.Clean(x.Root) == filepath.Clean(p.Root) {
		ps, v.Serve.Project, v.Serve.Starting = *x, true, x.Starting
	}
	for _, r := range ps.Running {
		v.Running = append(v.Running, Running{Step: r.Step, Task: r.Task, Command: runningCommand(p, r),
			Since: r.Since, Waits: r.Waits, Cuts: r.Cuts})
	}
	v.Pending = append(v.Pending, ps.Pending...)
	v.Serve.Merging, v.Serve.LogError = ps.Merging, ps.LogError
	if ps.Lanes != "" { // serve's lane table is older than its tick: obor status and the page show its age
		v.Notes = append(slices.Clip(v.Notes), ps.Lanes)
	}
	v.Agents = append(v.Agents, ps.Agents...)
	v.Messages = append(v.Messages, ps.Messages...)
	v.Review, v.ReviewOpen, v.Watches = ps.Review, ps.ReviewOpen, ps.Watches
	v.Idle = ps.Idle
	v.OwnerWait = ps.OwnerWait
	v.Facts = ps.Facts
	v.NeedsYou = needsYou(ps)
	v.Roles, v.Lead = roles(p.Cfg, ps, bg), lead(p.Cfg, ps, bg)
	pausesOf(v, ps)
	return ps
}

// needsYou is serve's needs-you facts in force with the commands that answer each.
func needsYou(ps wire.ProjectStatus) []NeedsYou {
	out := []NeedsYou{}
	for _, f := range ps.Facts {
		if f.Step != event.StepNeedsYou {
			continue
		}
		n := NeedsYou{Task: f.Task, Reason: describe.NeedsText(f.Fact()), Answer: ps.Answers[f.Seq]}
		if t, err := time.Parse(time.RFC3339, f.TS); err == nil {
			n.Since = t.Unix()
		}
		out = append(out, n)
	}
	return out
}

// pausesOf is serve's pause and model pauses as the view shows them.
func pausesOf(v *Project, ps wire.ProjectStatus) {
	if ps.Paused != nil {
		v.Paused = pauseOf(ps.Paused)
	}
	for m, mp := range ps.ModelPauses {
		if v.ModelPauses == nil {
			v.ModelPauses = map[string]*Pause{}
		}
		v.ModelPauses[m] = pauseOf(mp)
	}
}

// lane is s's row of the view: the lane table's facts, its task's id, the agent in it, whether it is free, its state
// column and since when (v.Tasks has its task). starts is when serve last tried to start a task's lane agent
// (startsOf).
func lane(p *checks.LaneTable, s port.Lane, v *Project, ps wire.ProjectStatus, row store.LaneRow,
	starts map[string]int64) Lane {
	l := Lane{Lane: s, Op: restartOp(p.Root, s.Name)}
	// a lane serve owns shows the task its row records and the dispatch's branch, whatever git's HEAD says: a
	// lane test checks the candidate out detached, so git names no branch. An unowned lane keeps git's reading.
	if ts := laneTaskOn(ps, s.Name); ts != nil && row.Task == ts.Task {
		l.Task = ts.Task
		if row.Branch != "" {
			l.Branch = row.Branch
		}
	}
	if l.Warning == "" && s.State == port.LaneWorking && pluginMissing(p, s, starts) {
		l.Warning = "no-plugin"
	}
	if a, ok := serveAgent(ps, s.Name); ok { // else the lane's derived agent (s.Agent), no status
		l.Agent, l.AgentStatus, l.AgentNote = a.Name, a.Status, a.Note
	}
	l.Column = l.State
	if phase := v.TaskOn(l).Phase; phase != "" {
		l.Column = phase
	}
	l.Free = l.Column == port.LaneFree || l.Column == port.LaneDirtyFree
	l.Since = laneSince(l, v, p.Now, row.DispatchedAt)
	return l
}

// laneTaskOn is serve's open task on lane (nil: none): the task whose record owns the lane's row, even while git has
// the lane detached at its candidate.
func laneTaskOn(ps wire.ProjectStatus, lane string) *wire.TaskStatus {
	for i := range ps.Tasks {
		if ts := &ps.Tasks[i]; ts.Lane == lane && !ts.Ended {
			return ts
		}
	}
	return nil
}

// roles is one row per role agent on no lane that the config names (config.RoleAgents: an optional role, a custom one
// too, only when configured; the worker's are the lanes, the lead is the reader), with its pane's status and session as
// serve sees it and its open brief.
func roles(cfg *config.Config, ps wire.ProjectStatus, bg map[string][]Background) []Role {
	out := []Role{}
	for _, rc := range cfg.RoleAgents() {
		name, agent := rc.Role.Name, rc.Agent
		if name == "lead" || agent == "" {
			continue
		}
		r := Role{Role: name, Agent: agent, Type: config.ModelRef(rc.Type, rc.Effort), Background: bg[agent]}
		for _, a := range ps.Agents {
			if a.Name == agent && a.Lane == "" {
				r.Status, r.Note, r.Age, r.Session = a.Status, a.Note, a.Age, a.Session
			}
		}
		if r.Status == "" && slices.Contains(ps.Stopped, agent) {
			r.Status = RoleStopped // serve or the lead stopped it: not missing
		}
		for _, b := range ps.Briefs {
			if b.To == agent {
				b := b
				r.Brief = &b
			}
		}
		out = append(out, r)
	}
	return out
}

// lead is the lead's row (its status and session as serve sees its pane, its background processes); nil when the
// config names no lead agent or serve sees no pane of it.
func lead(cfg *config.Config, ps wire.ProjectStatus, bg map[string][]Background) *Role {
	agent := cfg.AgentName("lead", "")
	if agent == "" {
		return nil
	}
	for _, a := range ps.Agents {
		if a.Name == agent && a.Lane == "" {
			return &Role{Role: "lead", Agent: agent, Status: a.Status, Note: a.Note, Age: a.Age, Session: a.Session,
				Background: bg[agent]}
		}
	}
	return nil
}

// laneSince is when l's state column began, as far as the view can tell (nil: a free lane, no task, or nothing
// recorded): the needs-you's fact (needs-you, held), the gate, lane test or publish running on its task (a waiting
// one: its failure's time, else its intent's), the task_done's record (a task submitted) or the lane row's dispatch.
func laneSince(l Lane, v *Project, now, dispatched int64) *int64 {
	at := func(n int64) *int64 { return &n }
	switch l.Column {
	case wire.PhaseNeedsYou, wire.PhaseHeld:
		var best *int64
		for _, n := range v.NeedsYou {
			if n.Since == 0 || v.Tasks[n.Task].Lane != l.Name && (l.Task == "" || n.Task != l.Task) {
				continue
			}
			if best == nil || n.Since > *best {
				best = at(n.Since)
			}
		}
		return best
	case wire.PhaseGating, wire.PhaseTesting, wire.PhaseMerging:
		for _, r := range v.Running {
			if l.Task != "" && r.Task == l.Task && r.Since != 0 {
				return at(r.Since)
			}
		}
	case wire.PhaseGatePending, wire.PhaseTestPending, wire.PhasePublishPending:
		for _, p := range v.Pending {
			if l.Task == "" || p.Task != l.Task {
				continue
			}
			if p.FailedAt != 0 {
				return at(p.FailedAt)
			}
			if p.Since != 0 {
				return at(p.Since)
			}
		}
	}
	if l.DoneAge != nil {
		return at(now - *l.DoneAge)
	}
	if l.Task != "" && dispatched != 0 {
		return at(dispatched)
	}
	return nil
}

// runningCommand is the configured command r runs, for the running line: for a gate or a lane test the command serve
// says it runs now (compile, the class's, the guard or check; its name when not configured; "" while
// unknown, never a guess), the full check for the nightly check, merge.after for
// after_merge; "" for a step of
// git alone (publish) or an unset command.
func runningCommand(p *checks.LaneTable, r wire.RunningStep) string {
	name := ""
	switch r.Step {
	case event.StepGate, event.StepTest:
		if name = r.Command; name == "" {
			return ""
		}
	case event.StepNightly:
		name = "check"
	case event.StepAfterMerge:
		name = event.StepAfterMerge
	}
	cmd, ok := p.Cfg.Command(name)
	if !ok && (r.Step == event.StepGate || r.Step == event.StepTest) {
		return name
	}
	return cmd.Cmd
}

// readFullCheck is .obor/state/<name> ("<sha> <epoch> GREEN|RED <summary>": last-full-check, obor nightly's); nil
// when there is none.
func readFullCheck(root, name string) *FullCheck {
	b, err := os.ReadFile(filepath.Join(project.StateDir(root), name))
	if err != nil {
		return nil
	}
	f := strings.SplitN(project.FirstLine(string(b)), " ", 4)
	if len(f) < 3 {
		return nil
	}
	at, _ := strconv.ParseInt(f[1], 10, 64)
	fc := &FullCheck{SHA: f[0], At: at, Verdict: f[2]}
	if len(f) == 4 {
		fc.Summary = f[3]
	}
	return fc
}

// startsOf is when serve last tried to start each task's lane agent (TaskStatus.Started, by task; serve's own
// fold, not the view's guess from the log): a resume runs the failed step again under its next key, so it is the current
// attempt's (pluginMissing). Serve down: none.
func startsOf(ps wire.ProjectStatus) map[string]int64 {
	out := map[string]int64{}
	for _, t := range ps.Tasks {
		if t.Started != 0 {
			out[t.Task] = t.Started
		}
	}
	return out
}

// pluginSettle is how long after serve's last attempt to start a lane's agent (the dispatch, or a resume's retry) the
// agent's plugin may still check in: it runs the session-start hook on its session's first event, which comes after the
// agent started — and obor restart starts an agent outside any dispatch (a lane restarted by hand and resumed
// was flagged while its plugin was fine and checked in a minute later).
const pluginSettle = 2 * time.Minute

// A Claude lane is missing it when its worktree has no .claude/settings.json enabling obor's plugin.
// pluginMissing: a lane whose kind runs obor's hooks through obor's plugin (agents.HooksPlugin: opencode) has
// no plugin marker newer than the dispatch that started its work (obor status warns: the lane runs with no obor
// guard). None at all, or one older than the lane row's dispatched_at (a leftover from before this dispatch): missing.
// No row: a marker at all is fresh, nothing to compare it against. A start the lane's agent has not had the time to
// check in from yet (pluginSettle after the dispatch and after its last agent.start, starts) is no answer either.
func pluginMissing(p *checks.LaneTable, s port.Lane, starts map[string]int64) bool {
	kind := project.RunningKind(p.Cfg, config.AgentInfo{Type: s.Type})
	if k, known := p.Cfg.Kind(kind); known && k.Caps().ProjectPlugin { // Claude loads the plugin from the worktree's own .claude/settings.json
		return !config.PluginEnabledIn(s.Dir)
	}
	if k, known := p.Cfg.Kind(kind); !known || k.Caps().Hooks != agents.HooksPlugin {
		return false
	}
	rows, _ := p.Rows()
	row, rowOK := rows[s.Name]
	task := s.Task
	if task == "" {
		task = row.Task
	}
	started := row.DispatchedAt
	if st := starts[task]; st > started {
		started = st
	}
	if started > 0 && p.Now-started < int64(pluginSettle/time.Second) {
		return false
	}
	m, ok := project.PluginMarkerAt(p.Root, s.Name)
	if !ok {
		return true
	}
	return rowOK && m.At < row.DispatchedAt
}

// restartOp is "restart" while a restart of lane holds its restart lock, else "".
func restartOp(root, lane string) string {
	if project.RestartLock(root, lane, "").Held() {
		return "restart"
	}
	return ""
}

// pauseOf is serve's pause record as the view shows it: its reason, who paused and its end (nil: until cleared).
func pauseOf(ps *event.Pause) *Pause {
	p := &Pause{Reason: ps.Why, By: ps.Caller}
	if n := ps.Until; n != 0 {
		p.Until = &n
	}
	return p
}
