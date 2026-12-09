package sessions

import (
	"path/filepath"
	"sort"
	"strings"

	"obor/internal/agents"
)

// PlanSessions is the sessions found that obor may delete, in two classes (Class): probe leftovers, then
// unrecorded worktree sessions (their cwd in one of obor's own worktrees under a project's lanes dir, no live
// pane in their worktree). A session any project's store records (a session fact, deleted or not) is never
// planned: serve's session.delete deletes recorded sessions itself, with its open-work and lock checks. It never
// plans a live pane's session, a root session (the owner's own, or a recorded role's), or a worktree session of
// a project whose store or terminal could not be read, an ambiguous session (its encoded cwd matches two or more
// worktrees), which the plan counts in Plan.Ambiguous, or a session in a directory under a lanes dir that is not
// one of obor's own worktrees, which the plan counts in Plan.KeptNotOwn per project and directory.
func PlanSessions(found []Found, projects []Project) Plan {
	recorded := map[string][]string{} // session id → the kinds its facts name ("" counts for any kind)
	for _, p := range projects {
		for _, s := range p.Facts {
			recorded[s.ID] = append(recorded[s.ID], s.Kind)
		}
	}
	var items []Item
	ambiguous := 0
	kept := map[string]int{} // "<project>\x00<dir>" → count of sessions kept as not obor's own worktree
	for _, f := range found {
		if f.Ambiguous && !recordedKind(recorded[f.ID], f.Kind) {
			ambiguous++
		}
		if it, ok := classify(f, recorded[f.ID], projects); ok {
			items = append(items, it)
		} else if project, dir, ok := notOwnWorktree(f, recorded[f.ID], projects); ok {
			kept[project+"\x00"+dir]++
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
	var keptNotOwn []KeptDir
	for key, n := range kept {
		project, dir, _ := strings.Cut(key, "\x00")
		keptNotOwn = append(keptNotOwn, KeptDir{Project: project, Dir: dir, Count: n})
	}
	sortKeptDirs(keptNotOwn)
	return Plan{Groups: groups, Ambiguous: ambiguous, KeptNotOwn: keptNotOwn}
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
	// Only obor's own worktrees: a person's worktree kept under lanes.dir (or a sibling project's, when
	// lanes.dir is a shared parent) is never pruned.
	if dir := worktreeName(p.LanesDir, f.Cwd); dir == "" || !p.ownWorktree(dir) {
		return Item{}, false
	}
	if !p.FactsKnown || !p.LiveKnown || busyWorktree(f, p.Live, p.LanesDir) {
		return Item{}, false
	}
	return Item{Found: f, Class: ClassWorktree, Project: p.Name}, true
}

// ownWorktree reports name is one of p's own worktree names (config.IsOwnWorktreeName; no config: none is).
func (p Project) ownWorktree(name string) bool {
	return p.cfg != nil && p.cfg.IsOwnWorktreeName(name)
}

// notOwnWorktree is f's project and first directory under its lanes dir when f is unrecorded, unambiguous, not
// a probe leftover and that directory is not one of obor's own worktrees (ok false otherwise): the sessions the
// plan counts as kept because their directory is not an obor worktree.
func notOwnWorktree(f Found, recordedKinds []string, projects []Project) (string, string, bool) {
	if recordedKind(recordedKinds, f.Kind) || f.Ambiguous || f.Probe || IsProbeCwd(f.Cwd) {
		return "", "", false
	}
	i, ok := laneProject(f.Cwd, projects)
	if !ok {
		return "", "", false
	}
	p := projects[i]
	dir := worktreeName(p.LanesDir, f.Cwd)
	if dir == "" || p.ownWorktree(dir) {
		return "", "", false
	}
	return p.Name, dir, true
}

// sortKeptDirs orders kept directories by project, then directory: the dry run's one line per project.
func sortKeptDirs(kept []KeptDir) {
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].Project != kept[j].Project {
			return kept[i].Project < kept[j].Project
		}
		return kept[i].Dir < kept[j].Dir
	})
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

// worktreeName is cwd's first directory name under lanes ("" none): the name classify tests against obor's own.
func worktreeName(lanes, cwd string) string {
	wt := worktreeOf(lanes, cwd)
	if wt == "" {
		return ""
	}
	return filepath.Base(wt)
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
