package sessions

import (
	"path/filepath"
	"strings"

	"obor/internal/agents"
)

// PlanSessions is the sessions found that obor may delete, in two classes (Class): probe leftovers, then
// unrecorded worktree sessions (their cwd under a project's lanes dir, no live pane in their worktree). A session
// any project's store records (a session fact, deleted or not) is never planned: serve's session.delete deletes
// recorded sessions itself, with its open-work and lock checks. It never plans a live pane's session, a root
// session (the owner's own, or a recorded role's), or a worktree session of a project whose store or terminal
// could not be read, or an ambiguous session (its encoded cwd matches two or more worktrees), which the plan
// counts in Plan.Ambiguous.
func PlanSessions(found []Found, projects []Project) Plan {
	recorded := map[string][]string{} // session id → the kinds its facts name ("" counts for any kind)
	for _, p := range projects {
		for _, s := range p.Facts {
			recorded[s.ID] = append(recorded[s.ID], s.Kind)
		}
	}
	var items []Item
	ambiguous := 0
	for _, f := range found {
		if f.Ambiguous && !recordedKind(recorded[f.ID], f.Kind) {
			ambiguous++
		}
		if it, ok := classify(f, recorded[f.ID], projects); ok {
			items = append(items, it)
		}
	}
	sortItems(items)
	var groups []Group
	for _, it := range items {
		if n := len(groups); n > 0 && groups[n-1].Class == it.Class && groups[n-1].Project == it.Project &&
			groups[n-1].Kind == it.Kind {
			groups[n-1].Items = append(groups[n-1].Items, it)
			continue
		}
		groups = append(groups, Group{Class: it.Class, Project: it.Project, Kind: it.Kind, Items: []Item{it}})
	}
	return Plan{Groups: groups, Ambiguous: ambiguous}
}

// classify is one session's item, false when it is kept. recordedKinds are the kinds the stores' facts name for
// f's id: a recorded session (any kind a fact names, or none) is serve's and is kept whatever its cwd. An
// ambiguous session (its encoded cwd matches two or more worktrees) is kept too: no worktree is read for it.
func classify(f Found, recordedKinds []string, projects []Project) (Item, bool) {
	if recordedKind(recordedKinds, f.Kind) {
		return Item{}, false
	}
	if f.Ambiguous {
		return Item{}, false
	}
	if f.Probe || IsProbeCwd(f.Cwd) {
		if liveHit(f, liveOf(projects, -1)) {
			return Item{}, false
		}
		return Item{Found: f, Class: ClassProbe}, true
	}
	i, ok := laneProject(f.Cwd, projects)
	if !ok {
		return Item{}, false
	}
	p := projects[i]
	if !p.FactsKnown || !p.LiveKnown || busyWorktree(f, p.Live, p.LanesDir) {
		return Item{}, false
	}
	return Item{Found: f, Class: ClassWorktree, Project: p.Name}, true
}

// recordedKind reports a fact names kind: an old record may name no kind, then it counts for any.
func recordedKind(kinds []string, kind string) bool {
	for _, k := range kinds {
		if k == "" || kind == "" || k == kind {
			return true
		}
	}
	return false
}

// laneProject is the project whose lanes dir holds cwd (the longest such dir when two share one; ok false: none).
func laneProject(cwd string, projects []Project) (int, bool) {
	best, bestLen := -1, -1
	for i, p := range projects {
		if p.LanesDir == "" || !agents.UnderDir(p.LanesDir, cwd) {
			continue
		}
		if n := len(agents.CleanPath(p.LanesDir)); n > bestLen {
			best, bestLen = i, n
		}
	}
	return best, best >= 0
}

// liveOf is every project's panes (i < 0) or project i's.
func liveOf(projects []Project, i int) []Live {
	if i >= 0 {
		return projects[i].Live
	}
	var out []Live
	for _, p := range projects {
		out = append(out, p.Live...)
	}
	return out
}

// busyWorktree reports a pane in live runs in f's worktree: it names f (its session or transcript), sits in f's
// cwd, or runs any agent (a person's or obor's) in the same worktree under lanes. The last is the safe reading
// of a pane that names another session: its worktree is in use, so its old sessions wait.
func busyWorktree(f Found, live []Live, lanes string) bool {
	if liveHit(f, live) {
		return true
	}
	for _, l := range live {
		if l.Cwd != "" && f.Cwd != "" && sameWorktree(lanes, l.Cwd, f.Cwd) {
			return true
		}
	}
	return false
}

// sameWorktree reports a and b lie in the same worktree under lanes (the first dir under lanes holding each).
func sameWorktree(lanes, a, b string) bool {
	wa, wb := worktreeOf(lanes, a), worktreeOf(lanes, b)
	return wa != "" && agents.CleanPath(wa) == agents.CleanPath(wb)
}

// worktreeOf is cwd's worktree under lanes: lanes joined with cwd's first component under it ("" none).
func worktreeOf(lanes, cwd string) string {
	if lanes == "" || cwd == "" || !agents.UnderDir(lanes, cwd) {
		return ""
	}
	for _, base := range agents.PathForms(lanes) {
		for _, q := range agents.PathForms(cwd) {
			rel, err := filepath.Rel(base, q)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			return filepath.Join(base, strings.Split(rel, string(filepath.Separator))[0])
		}
	}
	return ""
}

// liveHit reports a pane in live runs f: its session id matches, its transcript is f's, or its cwd is f's cwd
// (a pane whose terminal names no more: anything seen in its cwd may be it).
func liveHit(f Found, live []Live) bool {
	for _, l := range live {
		if sessionMatches(l.Session, f.ID) {
			return true
		}
		if l.Transcript != "" && f.Transcript != "" && agents.CleanPath(l.Transcript) == agents.CleanPath(f.Transcript) {
			return true
		}
		if l.Cwd != "" && f.Cwd != "" && agents.CleanPath(l.Cwd) == agents.CleanPath(f.Cwd) {
			return true
		}
	}
	return false
}

// sessionMatches reports raw (a pane's raw session: an id, a file path) names id.
func sessionMatches(raw, id string) bool {
	if raw == "" || id == "" {
		return false
	}
	if raw == id {
		return true
	}
	base := filepath.Base(raw)
	return base == id || base == id+".jsonl" || strings.HasSuffix(base, "_"+id) ||
		strings.HasSuffix(base, "_"+id+".jsonl")
}
