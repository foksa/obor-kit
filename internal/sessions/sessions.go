// Package sessions is the one reading of the agent CLIs' saved sessions and the one plan a machine-wide
// `obor sessions prune` builds from it: which sessions no project records and obor no longer needs, in two
// classes (probe leftovers and unrecorded worktree sessions). A session any project's store records is serve's
// alone: its session.delete deletes it, with its lock and open-work checks, and prune never deletes it. Prune
// deletes through the kinds' own session delete (agents.SessionDeleter, internal/app's sessiondelete.go), never
// by a kind's files. The probe teardown (tests/conformance) and the command share it, so a delete verb lives in
// one place.
//
// Discovery reads each kind's store read-only (HOME and its own config dir): Claude's project transcripts, Codex's
// state and thread-history databases, OpenCode's database, agy's conversation summaries and pi's session files.
// Classification is pure over what discovery found and what the projects' stores record; nothing is deleted until
// the caller asks, and a project whose store or terminal cannot be read keeps its sessions. Before a project's
// batch is deleted its panes are read again, and a session whose worktree then has a running agent is kept.
package sessions

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// Class is why a session is disposable: the owner's three classes (docs/research/disposable-sessions.md §5).
type Class int

const (
	ClassProbe    Class = iota + 1 // cwd under one of obor's temp probe roots
	ClassWorktree                  // cwd in one of obor's own worktrees under a project's lanes.dir, unrecorded and no live pane in its worktree
)

// Name is the class's heading in the report.
func (c Class) Name() string {
	switch c {
	case ClassProbe:
		return "probe leftovers"
	case ClassWorktree:
		return "worktree sessions"
	}
	return "unknown"
}

// Found is one saved session in a kind's store, as discovery read it.
type Found struct {
	Kind       string
	ID         string
	Cwd        string // the session's cwd ("" when the store does not record one)
	Ambiguous  bool   // its encoded cwd matched two or more known worktrees (Claude): kept, counted in the dry run
	Transcript string // its transcript file ("" when the kind keeps none)
	Bytes      int64  // what the session takes on disk now
	Probe      bool   // its cwd is under an obor probe root (Claude's encoded dir decides it too)
	// Env are the variables its store is read and deleted with when it is not the user's own (a probe lab's
	// scratch CODEX_HOME or XDG dirs); nil: the caller's environment.
	Env map[string]string
}

// Live is one pane a terminal runs an agent in: the agent's name (the pane's label), its raw session id, its
// transcript and its cwd when the terminal reports them. A session one of these names runs now and is never
// deleted; a session in the same worktree as it waits with it.
type Live struct {
	Agent      string
	Session    string
	Transcript string
	Cwd        string // the pane's cwd ("" when the terminal reports none)
}

// Project is one obor project the plan reads: its config's paths, the sessions its store recorded, and what its
// terminal shows.
type Project struct {
	Name     string
	Root     string
	LanesDir string
	// Facts are the project's recorded sessions, deleted included (store.FoldSessionsAt's All): a session any
	// fact names is serve's to delete, never prune's.
	Facts []store.Session
	// RecordedServe is the count of its recorded, not-yet-deleted sessions (distinct kind and id) serve's rule
	// can delete (their agent is named by the config and is not the lead), and RecordedKept the rest (the lead's,
	// and sessions of agents the config no longer names): the dry run reports both per project, for information.
	RecordedServe int
	RecordedKept  int
	// FactsKnown is false when the store could not be read: no worktree session for the project then (which of
	// its sessions a fact records is then unknown).
	FactsKnown bool
	// Live are the project's panes; LiveKnown false when its terminal could not be read (its sessions are kept).
	Live      []Live
	LiveKnown bool
	// Deleters are the kinds' session deletes this project's config names (the kit's kinds among them).
	Deleters Deleters
	// cfg is the loaded config its panes are read with again at delete time (loadProjects sets it).
	cfg *config.Config
}

// Item is one session the plan deletes: what discovery found, the project it belongs to ("" for a probe leftover)
// and its class.
type Item struct {
	Found
	Class   Class
	Project string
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

// KeptDir is the count of unrecorded sessions kept in one project because their directory under its lanes dir
// is not one of obor's own worktrees.
type KeptDir struct {
	Project, Dir string
	Count        int
}

// Plan is every session the prune would delete, in class, project and kind order.
type Plan struct {
	Groups []Group
	// Ambiguous is the count of unrecorded sessions kept because their encoded cwd matches two or more worktrees.
	Ambiguous int
	// KeptNotOwn is the unrecorded sessions kept because their directory under a project's lanes dir is not an
	// obor worktree, per project and directory, in project and directory order.
	KeptNotOwn []KeptDir
}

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
	// Probes are the probe roots discovery reads scratch stores and leftovers from (agents.ProbeRoots; nil: those).
	Probes []string
}

// Run discovers the machine's sessions and every project the machine's list holds (a stopped one too: project.Listed),
// plans the prune and reports it; with opt.Yes it deletes the plan through the kinds' deletes. Before a project's
// batch is deleted its panes are read
// again: a session whose worktree then has a running agent is skipped, and a project whose panes cannot be read
// again is skipped whole, said. A project, store or terminal it cannot read is a WARN line and never the run's
// failure; a failed session delete is a FAIL line for that session and never the run's failure. The dry run also
// names each planned worktree directory with its count under its per-kind line, prints per project the sessions
// kept in directories that are not obor worktrees and its recorded not-yet-deleted count split between what
// serve deletes itself and what it never deletes (the lead's, and agents the config no longer names), and how
// many sessions an ambiguous encoding kept.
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
	probes := opt.Probes
	if probes == nil {
		probes = probeRoots()
	}
	found, foundWarns := Discover(env, known, probes, opt.Listers)
	warns = append(warns, foundWarns...)
	for _, w := range warns {
		fmt.Fprintf(out, "WARN %s\n", w)
	}
	plan := PlanSessions(found, projects)
	if !opt.Yes && plan.Ambiguous > 0 {
		fmt.Fprintf(out, "%d ambiguous, kept: an encoded cwd matches more than one worktree\n", plan.Ambiguous)
	}
	if len(plan.Groups) == 0 {
		fmt.Fprintln(out, "nothing to prune: no session obor started is disposable")
		if !opt.Yes {
			printKeptNotOwn(out, plan.KeptNotOwn)
			printRecorded(out, projects)
		}
		fmt.Fprintln(out, vacuumNote)
		return nil
	}
	byProject := make(map[string]Project, len(projects))
	for _, p := range projects {
		byProject[p.Name] = p
	}
	kit := KitDeleters()
	var failed []Warning
	attempted, skipped := 0, 0
	fresh, freshOK, freshTried := map[string][]Live{}, map[string]bool{}, map[string]bool{}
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
			if g.Class == ClassWorktree {
				printPlannedDirs(out, g, byProject[g.Project].LanesDir)
			}
			continue
		}
		items := g.Items
		if g.Project != "" {
			p := byProject[g.Project]
			if !freshTried[p.Name] {
				freshTried[p.Name] = true
				switch {
				case opt.Live == nil:
					fmt.Fprintf(out, "WARN %s: its terminal's panes could not be read again (no pane reader): its sessions are kept\n", p.Name)
				default:
					if live, err := opt.Live(p.cfg); err != nil {
						fmt.Fprintf(out, "WARN %s: its terminal's panes could not be read again (%v): its sessions are kept\n", p.Name, err)
					} else {
						fresh[p.Name], freshOK[p.Name] = live, true
					}
				}
			}
			if !freshOK[p.Name] {
				skipped += len(items)
				continue
			}
			var kept []Item
			nSkipped := 0
			for _, it := range items {
				if busyWorktree(it.Found, fresh[p.Name], p.LanesDir) {
					nSkipped++
				} else {
					kept = append(kept, it)
				}
			}
			if nSkipped > 0 {
				skipped += nSkipped
				fmt.Fprintf(out, "  skipped %d %s sessions in %s: a pane now runs in their worktree\n", nSkipped, g.Kind, g.Project)
			}
			items = kept
		}
		del := byProject[g.Project].Deleters
		if del == nil {
			del = kit
		}
		failed = append(failed, Delete(env, items, del)...)
		attempted += len(items)
	}
	for _, w := range failed {
		if w.Project == "" {
			fmt.Fprintf(out, "FAIL %s %s: %s\n", w.Kind, w.ID, w.Why)
			continue
		}
		fmt.Fprintf(out, "FAIL %s %s %s: %s\n", w.Kind, w.ID, w.Project, w.Why)
	}
	if !opt.Yes {
		printKeptNotOwn(out, plan.KeptNotOwn)
		printRecorded(out, projects)
		fmt.Fprintf(out, "dry run: nothing deleted; %d sessions, %s in %d classes (--yes deletes them)\n",
			plan.Count(), Size(plan.Bytes()), classes)
	} else {
		fmt.Fprintf(out, "deleted %d of %d sessions, %s; %d failed", attempted-len(failed), plan.Count(),
			Size(plan.Bytes()), len(failed))
		if skipped > 0 {
			fmt.Fprintf(out, ", %d skipped", skipped)
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out, vacuumNote)
	return nil
}

// printPlannedDirs is a worktree group's planned directories in the dry run, each with its count in the group:
// the first directory under lanes holding each planned session.
func printPlannedDirs(out io.Writer, g Group, lanes string) {
	counts := map[string]int{}
	for _, it := range g.Items {
		if dir := worktreeName(lanes, it.Cwd); dir != "" {
			counts[dir]++
		}
	}
	var dirs []string
	for dir := range counts {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		fmt.Fprintf(out, "    %s: %d sessions\n", dir, counts[dir])
	}
}

// printKeptNotOwn is the dry run's per-project kept line: the count of unrecorded sessions kept in directories
// under the project's lanes dir that are not obor worktrees, with those directory names.
func printKeptNotOwn(out io.Writer, kept []KeptDir) {
	for i := 0; i < len(kept); {
		total, dirs := 0, []string{}
		j := i
		for ; j < len(kept) && kept[j].Project == kept[i].Project; j++ {
			total += kept[j].Count
			dirs = append(dirs, kept[j].Dir)
		}
		fmt.Fprintf(out, "%s: %d sessions kept in %s: not an obor worktree\n", kept[i].Project, total, strings.Join(dirs, ", "))
		i = j
	}
}

// printRecorded is the dry run's per-project recorded lines: the count of recorded, not-yet-deleted sessions
// serve's rule can delete (serve deletes those itself), and, when there are any, the rest it never deletes. A
// project whose store could not be read has no lines.
func printRecorded(out io.Writer, projects []Project) {
	for _, p := range projects {
		if !p.FactsKnown {
			continue
		}
		fmt.Fprintf(out, "%s: %d recorded sessions: serve deletes these itself\n", p.Name, p.RecordedServe)
		if p.RecordedKept > 0 {
			fmt.Fprintf(out, "%s: %d recorded sessions kept: the lead's, and sessions of agents the config no longer names\n",
				p.Name, p.RecordedKept)
		}
	}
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

// loadProjects reads every project the machine's list holds, a stopped one too (project.Listed: obor stop keeps
// its entry, and its unrecorded worktree sessions are prune's as a running project's are): its config, its
// recorded sessions (deleted included), its panes and its kinds' deletes. A project it cannot read is a warning and
// left out (its sessions are kept).
func loadProjects(env project.Env, live func(cfg *config.Config) ([]Live, error)) ([]Project, []string) {
	var out []Project
	var warns []string
	for _, known := range project.Listed(env) {
		cfg, err := config.Load(known.Root)
		if err != nil {
			warns = append(warns, fmt.Sprintf("%s: %v: its sessions are kept", known.Name, err))
			continue
		}
		lanes := cfg.LanesDir()
		if lanes == "" {
			warns = append(warns, fmt.Sprintf("%s: the config names no lanes dir (%s): its sessions are kept",
				known.Name, config.NoPrefixLine))
			continue
		}
		p := Project{Name: known.Name, Root: known.Root, LanesDir: lanes,
			Deleters: DeletersOf(cfg.Kinds()), cfg: cfg}
		if fold, err := store.FoldSessionsAt(known.Root); err != nil {
			warns = append(warns, fmt.Sprintf("%s: its session facts: %v: its sessions are kept", known.Name, err))
		} else {
			p.Facts, p.FactsKnown = fold.All(), true
			p.RecordedServe, p.RecordedKept = recordedSplit(fold.Live(), cfg)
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

// projectDirs are the paths discovery uses to place a Claude transcript's encoded project dir: every project's
// configured lane, role and merge-scratch worktrees, and every dir actually under its lanes dir, obor's own worktree
// or not (a lane beyond the count, a person's own worktree kept there). Classification keeps a non-own dir's
// sessions and counts them as kept; matching two or more candidates is ambiguous and fails closed. A transcript
// in none of them (a root session, a gone worktree's) decodes to "" and is kept.
func projectDirs(ps []Project) []string {
	var out []string
	for _, p := range ps {
		if p.cfg == nil {
			continue
		}
		for _, l := range p.cfg.Lanes() {
			out = append(out, l.Dir)
		}
		out = append(out, p.cfg.RoleWorktrees()...)
		out = append(out, p.cfg.ScratchDir())
		if entries, err := os.ReadDir(p.LanesDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					out = append(out, filepath.Join(p.LanesDir, e.Name()))
				}
			}
		}
	}
	return out
}

// recordedSplit counts live's recorded, not-yet-deleted sessions (distinct kind and id) in two parts: serve's,
// whose agent the config names and is not the lead (serve's session.delete's rule can delete them), and the
// kept rest (the lead's, and sessions of agents the config no longer names).
func recordedSplit(live []store.Session, cfg *config.Config) (serve, kept int) {
	seen := map[string]bool{}
	for _, s := range live {
		key := s.Kind + "\x00" + s.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		known, isLead := false, false
		if cfg != nil {
			var info config.AgentInfo
			info, known = cfg.AgentLookup(s.Agent, "")
			isLead = info.Role == "lead"
		}
		if known && !isLead {
			serve++
		} else {
			kept++
		}
	}
	return serve, kept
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
