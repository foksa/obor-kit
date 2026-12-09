// Package sessions is the one reading of the agent CLIs' saved sessions and the one plan a machine-wide
// `obor sessions prune` builds from it: which sessions obor started and no longer needs, in three classes (probe
// leftovers, worktree sessions of ended tasks, and sessions a session fact names for a stopped non-lead agent). It
// deletes through the kinds' own session delete (agents.SessionDeleter, internal/app's sessiondelete.go), never by a
// kind's files. The probe teardown (tests/conformance) and the command share it, so a delete verb lives in one place.
//
// Discovery reads each kind's store read-only (HOME and its own config dir): Claude's project transcripts, Codex's
// state and thread-history databases, OpenCode's database, agy's conversation summaries and pi's session files.
// Classification is pure over what discovery found and what the projects' stores record; nothing is deleted until
// the caller asks, and a project whose store or terminal cannot be read keeps its sessions.
package sessions

import (
	"fmt"
	"io"
	"os"
	"sort"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// Class is why a session is disposable: the owner's three classes (docs/research/disposable-sessions.md §5).
type Class int

const (
	ClassProbe    Class = iota + 1 // cwd under one of obor's temp probe roots
	ClassWorktree                  // cwd under a project's lanes.dir worktrees, no open task and no live pane
	ClassFact                      // a session fact names it for a stopped non-lead agent whose task is closed
)

// Name is the class's heading in the report.
func (c Class) Name() string {
	switch c {
	case ClassProbe:
		return "probe leftovers"
	case ClassWorktree:
		return "worktree sessions"
	case ClassFact:
		return "session facts"
	}
	return "unknown"
}

// Found is one saved session in a kind's store, as discovery read it.
type Found struct {
	Kind       string
	ID         string
	Cwd        string // the session's cwd ("" when the store does not record one)
	Transcript string // its transcript file ("" when the kind keeps none)
	Bytes      int64  // what the session takes on disk now
	Probe      bool   // its cwd is under an obor probe root (Claude's encoded dir decides it too)
	// Env are the variables its store is read and deleted with when it is not the user's own (a probe lab's
	// scratch CODEX_HOME or XDG dirs); nil: the caller's environment.
	Env map[string]string
}

// Live is one pane a terminal runs an agent in: the agent's name (the pane's label), its raw session id and its
// transcript when the terminal reports them. A session one of these names runs now and is never deleted.
type Live struct {
	Agent      string
	Session    string
	Transcript string
	// Cwd is the pane's own cwd, set only when the pane runs an agent but names no session or transcript: then any
	// session seen in that cwd may be the live one, and is kept.
	Cwd string
}

// Project is one obor project the plan reads: its config's paths and roles, the sessions its store recorded, and
// what its terminal shows.
type Project struct {
	Name     string
	Root     string
	LanesDir string
	Lead     string
	// Role is an agent's role from the config ("" when the config names no such agent). Facts for an agent it cannot
	// name are kept: an old lead is unknowable.
	Role func(agent string) string
	// Facts are the project's live session records (store.ReadSessionsAt): one per (agent, id), deleted ones left out.
	Facts []store.Session
	// Closed is every task with a merged or dropped fact: a task it does not name is open.
	Closed map[string]bool
	// FactsKnown is false when the store or the config could not be read: no class 2 or 3 for the project then.
	FactsKnown bool
	// Live are the project's panes; LiveKnown false when its terminal could not be read (its sessions are kept).
	Live      []Live
	LiveKnown bool
	// Deleters are the kinds' session deletes this project's config names (the kit's kinds among them).
	Deleters Deleters
}

// open reports whether task is open: something of obor may still resume it.
func (p Project) open(task string) bool { return task != "" && !p.Closed[task] }

// lead reports whether agent is the project's lead: never a session of it is deleted.
func (p Project) lead(agent string) bool {
	return agent != "" && (agent == p.Lead || p.Role != nil && p.Role(agent) == "lead")
}

// known reports whether the config names agent at all.
func (p Project) known(agent string) bool {
	return agent != "" && (agent == p.Lead || p.Role != nil && p.Role(agent) != "")
}

// Item is one session the plan deletes: what discovery found, the project it belongs to ("" for a probe leftover)
// and its class.
type Item struct {
	Found
	Class   Class
	Project string
	// Fact is the session fact the class 3 choice read (nil: none).
	Fact *store.Session
}

// Group is one report line: a class, a project ("probes" for class 1) and a kind, with its sessions.
type Group struct {
	Class   Class
	Project string
	Kind    string
	Items   []Item
}

// Count is the group's session count.
func (g Group) Count() int { return len(g.Items) }

// Bytes is what the group's sessions take now.
func (g Group) Bytes() int64 {
	var n int64
	for _, it := range g.Items {
		n += it.Bytes
	}
	return n
}

// Plan is every session the prune would delete, in class, project and kind order.
type Plan struct{ Groups []Group }

// Sessions is every item in the plan, in report order.
func (p Plan) Sessions() []Item {
	var out []Item
	for _, g := range p.Groups {
		out = append(out, g.Items...)
	}
	return out
}

// Count is the plan's session count.
func (p Plan) Count() int { return len(p.Sessions()) }

// Bytes is what the plan's sessions take now.
func (p Plan) Bytes() int64 {
	var n int64
	for _, g := range p.Groups {
		n += g.Bytes()
	}
	return n
}

// Options are one prune run.
type Options struct {
	Yes bool      // delete (false: the dry run)
	Out io.Writer // where the report goes (nil: os.Stdout)
	// Live reads a project's terminal panes; an error means the terminal could not be read, so the project's
	// sessions are kept (nil: no project's panes are known).
	Live func(cfg *config.Config) ([]Live, error)
	// Listers are the kinds' session listings, by kind name (cmd/obor's kit kinds; nil: nothing is read).
	Listers map[string]agents.SessionLister
}

// Run discovers the machine's sessions and every project obor projects lists, plans the prune and reports it; with
// opt.Yes it deletes the plan through the kinds' deletes. A project, store or terminal it cannot read is a WARN line
// and never the run's failure; a failed session delete is a FAIL line for that session and never the run's failure.
func Run(env project.Env, opt Options) error {
	out := opt.Out
	if out == nil {
		out = os.Stdout
	}
	if len(opt.Listers) == 0 {
		return fmt.Errorf("no kind lists its sessions: nothing to read")
	}
	projects, warns := loadProjects(env, opt.Live)
	known := projectDirs(projects)
	found, foundWarns := Discover(env, known, probeRoots(), opt.Listers)
	warns = append(warns, foundWarns...)
	for _, w := range warns {
		fmt.Fprintf(out, "WARN %s\n", w)
	}
	plan := PlanSessions(found, projects)
	if len(plan.Groups) == 0 {
		fmt.Fprintln(out, "nothing to prune: no session obor started is disposable")
		fmt.Fprintln(out, vacuumNote)
		return nil
	}
	byName := make(map[string]Deleters, len(projects))
	for _, p := range projects {
		byName[p.Name] = p.Deleters
	}
	kit := KitDeleters()
	var failed []Warning
	deleted := 0
	last := Class(0)
	classes := 0
	for _, g := range plan.Groups {
		if g.Class != last {
			fmt.Fprintf(out, "%s:\n", g.Class.Name())
			last = g.Class
			classes++
		}
		fmt.Fprintf(out, "  %s %s %d sessions, %s\n", groupProject(g), g.Kind, g.Count(), Size(g.Bytes()))
		if !opt.Yes {
			continue
		}
		del := byName[g.Project]
		if del == nil {
			del = kit
		}
		failed = append(failed, Delete(env, g.Items, del)...)
		deleted += g.Count()
	}
	for _, w := range failed {
		if w.Project == "" {
			fmt.Fprintf(out, "FAIL %s %s: %s\n", w.Kind, w.ID, w.Why)
			continue
		}
		fmt.Fprintf(out, "FAIL %s %s %s: %s\n", w.Kind, w.ID, w.Project, w.Why)
	}
	if !opt.Yes {
		fmt.Fprintf(out, "dry run: nothing deleted; %d sessions, %s in %d classes (--yes deletes them)\n",
			plan.Count(), Size(plan.Bytes()), classes)
	} else {
		fmt.Fprintf(out, "deleted %d of %d sessions, %s; %d failed\n", deleted-len(failed), deleted,
			Size(plan.Bytes()), len(failed))
	}
	fmt.Fprintln(out, vacuumNote)
	return nil
}

// vacuumNote is what the report says about the two kinds whose store keeps its size after a session goes.
const vacuumNote = "codex's thread history and opencode's database keep their size after their sessions go: " +
	"a VACUUM needs every codex and opencode process stopped."

// groupProject is a group's project as the report names it: class 1 has no project but the probes.
func groupProject(g Group) string {
	if g.Project == "" {
		return "probes"
	}
	return g.Project
}

// loadProjects reads every live project obor projects lists: its config, its session facts and closed tasks, its
// panes and its kinds' deletes. A project it cannot read is a warning and left out (its sessions are kept).
func loadProjects(env project.Env, live func(cfg *config.Config) ([]Live, error)) ([]Project, []string) {
	var out []Project
	var warns []string
	for _, known := range project.Projects(env) {
		cfg, err := config.Load(known.Root)
		if err != nil {
			warns = append(warns, fmt.Sprintf("%s: %v: its sessions are kept", known.Name, err))
			continue
		}
		lanes, lead := cfg.LanesDir(), cfg.AgentName("lead", "")
		if lanes == "" || lead == "" {
			warns = append(warns, fmt.Sprintf("%s: the config names no lanes dir or lead (%s): its sessions are kept",
				known.Name, config.NoPrefixLine))
			continue
		}
		p := Project{Name: known.Name, Root: known.Root, LanesDir: lanes, Lead: lead,
			Role: func(agent string) string {
				info, ok := cfg.AgentLookup(agent, "")
				if !ok {
					return ""
				}
				return info.Role
			}, Deleters: DeletersOf(cfg.Kinds()), Closed: map[string]bool{}}
		if p.Facts, err = store.ReadSessionsAt(known.Root); err != nil {
			warns = append(warns, fmt.Sprintf("%s: its session facts: %v: its sessions are kept", known.Name, err))
		} else if p.Closed, err = closedTasks(known.Root); err != nil {
			warns = append(warns, fmt.Sprintf("%s: its ended tasks: %v: its sessions are kept", known.Name, err))
		} else {
			p.FactsKnown = true
		}
		if live != nil {
			p.Live, err = live(cfg)
			p.LiveKnown = err == nil
			if err != nil {
				warns = append(warns, fmt.Sprintf("%s: its terminal's panes: %v: its sessions are kept", known.Name, err))
			}
		}
		out = append(out, p)
	}
	return out, warns
}

// projectDirs are the paths discovery uses to place a Claude transcript's encoded project dir: every project's root
// and lanes dir (a role worktree lies under the lanes dir).
func projectDirs(ps []Project) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Root, p.LanesDir)
	}
	return out
}

// closedTasks is every task in the project at root that has a merged or dropped fact: a task the log does not mark
// that way is treated as open, so its sessions stay.
func closedTasks(root string) (map[string]bool, error) {
	db, err := store.OpenAt(root)
	if err != nil || db == nil {
		return map[string]bool{}, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT DISTINCT task FROM events WHERE kind = 'fact' AND step IN ('merged', 'dropped')`)
	if err != nil {
		return nil, fmt.Errorf("ended tasks: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var task string
		if err := rows.Scan(&task); err != nil {
			return nil, fmt.Errorf("ended tasks: %w", err)
		}
		out[task] = true
	}
	return out, rows.Err()
}

// Size is n bytes as the report shows it: bytes below a kilobyte, then one decimal of KB, MB, GB or TB.
func Size(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, names := float64(n), []string{"KB", "MB", "GB", "TB"}
	i := 0
	for v >= unit && i < len(names) {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, names[i-1])
}

// Deleters are the kinds' session deletes by kind name.
type Deleters map[string]agents.SessionDeleter

// DeletersOf is ks' session deletes (a kind without one is left out).
func DeletersOf(ks agents.Kinds) Deleters {
	out := Deleters{}
	for _, name := range ks.Names() {
		k, ok := ks.Lookup(name)
		if !ok {
			continue
		}
		if d, ok := agents.SessionDeleterOf(k); ok {
			out[name] = d
		}
	}
	return out
}

// KitDeleters are the kit kinds' session deletes, with no project config: a probe leftover was started with the
// kit's kind, whatever a project's config names for it now.
func KitDeleters() Deleters {
	out := Deleters{}
	if agents.Plugins == nil {
		return out
	}
	for name, cmd := range config.KitKinds {
		if d, ok := agents.SessionDeleterOf(agents.Plugins.Kind(name, cmd, "")); ok {
			out[name] = d
		}
	}
	return out
}

// Warning is one session delete that failed: the kind and id it named, its project ("" for probes) and why.
type Warning struct {
	Kind, ID, Project, Why string
}

// Delete deletes items through del, in order, and returns one warning per failure (a kind with no delete is a
// failure too, named). A delete never stops the others.
func Delete(env project.Env, items []Item, del Deleters) []Warning {
	var warns []Warning
	for _, it := range items {
		d := del[it.Kind]
		if d == nil {
			warns = append(warns, Warning{Kind: it.Kind, ID: it.ID, Project: it.Project,
				Why: "kind " + it.Kind + " has no session delete"})
			continue
		}
		if _, err := d.DeleteSession(it.env(env), agents.SessionRef{ID: it.ID, Transcript: it.Transcript}); err != nil {
			warns = append(warns, Warning{Kind: it.Kind, ID: it.ID, Project: it.Project, Why: err.Error()})
		}
	}
	return warns
}

// env is the environment the session's store is named in: its own overrides over the caller's.
func (f Found) env(base project.Env) func(string) string {
	if len(f.Env) == 0 {
		return base.Get
	}
	return func(k string) string {
		if v, ok := f.Env[k]; ok {
			return v
		}
		return base.Get(k)
	}
}

// sortItems orders items by class, project, kind and id: the report's and the deletes' one order.
func sortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Class != b.Class {
			return a.Class < b.Class
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
}
