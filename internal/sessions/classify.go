package sessions

import (
	"obor/internal/agents"
	"path/filepath"
	"strings"

	"obor/internal/store"
)

// PlanSessions is the sessions found that obor may delete, in three classes (Class): a probe leftover first, then a
// worktree session of an ended task, then a session a fact names for a stopped non-lead agent whose task is closed.
// It never plans the lead's sessions, a session a live pane runs, an open task's sessions, a root session without a
// fact (the owner's own), Codex's guardian threads (discovery leaves them out), or anything of a project whose store or
// terminal could not be read.
func PlanSessions(found []Found, projects []Project) Plan {
	index := map[string][]factRef{}
	for i := range projects {
		for _, s := range projects[i].Facts {
			index[s.ID] = append(index[s.ID], factRef{p: i, s: s})
		}
	}
	current := make(map[int]map[string]string, len(projects)) // project index → agent → its current session id
	for i := range projects {
		fold := store.FoldSessions(projects[i].Facts)
		m := map[string]string{}
		for agent := range currentAgents(projects[i].Facts) {
			if s, ok := fold.Current(agent); ok {
				m[agent] = s.ID
			}
		}
		current[i] = m
	}
	var items []Item
	for _, f := range found {
		items = append(items, classify(f, index[f.ID], projects, current)...)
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
	return Plan{Groups: groups}
}

// factRef is one fact with the project it came from (an index into PlanSessions' projects).
type factRef struct {
	p int
	s store.Session
}

// currentAgents are the agents a project's facts name.
func currentAgents(facts []store.Session) map[string]bool {
	out := map[string]bool{}
	for _, s := range facts {
		out[s.Agent] = true
	}
	return out
}

// classify is one session's item, nil when it is kept.
func classify(f Found, facts []factRef, projects []Project, current map[int]map[string]string) []Item {
	facts = sameKind(facts, f.Kind)
	// Never the lead's, an agent the config no longer names, or a session whose task is still open: any fact that says
	// so keeps the session, whatever its cwd.
	for _, fr := range facts {
		p := projects[fr.p]
		if p.lead(fr.s.Agent) || !p.known(fr.s.Agent) || p.open(fr.s.Task) {
			return nil
		}
	}
	if probe := f.Probe || IsProbeCwd(f.Cwd); probe {
		if liveHit(f, liveOf(projects, -1), current, -1) {
			return nil
		}
		return []Item{{Found: f, Class: ClassProbe, Fact: firstFact(facts)}}
	}
	if i, ok := laneProject(f.Cwd, projects); ok {
		p := projects[i]
		if !p.FactsKnown || !p.LiveKnown || liveHit(f, p.Live, current, i) {
			return nil
		}
		return []Item{{Found: withFactTranscript(f, facts), Class: ClassWorktree, Project: p.Name}}
	}
	if len(facts) == 0 {
		return nil
	}
	fr := facts[0]
	p := projects[fr.p]
	if !p.FactsKnown || !p.LiveKnown || p.lead(fr.s.Agent) || !p.known(fr.s.Agent) || p.open(fr.s.Task) {
		return nil
	}
	if liveHit(f, p.Live, current, fr.p) {
		return nil
	}
	f = withFactTranscript(f, facts)
	it := Item{Found: f, Class: ClassFact, Project: p.Name, Fact: &fr.s}
	return []Item{it}
}

// sameKind keeps the facts of the session's own kind: an old record may name no kind, then it counts.
func sameKind(facts []factRef, kind string) []factRef {
	var out []factRef
	for _, fr := range facts {
		if kind == "" || fr.s.Kind == "" || fr.s.Kind == kind {
			out = append(out, fr)
		}
	}
	return out
}

// firstFact is facts[0] or nil.
func firstFact(facts []factRef) *store.Session {
	if len(facts) == 0 {
		return nil
	}
	return &facts[0].s
}

// withFactTranscript is f with the fact's recorded transcript when discovery found none: Claude and pi delete by
// the path a session reported.
func withFactTranscript(f Found, facts []factRef) Found {
	if f.Transcript != "" {
		return f
	}
	for _, fr := range facts {
		if fr.s.Transcript != "" {
			f.Transcript = fr.s.Transcript
			break
		}
	}
	return f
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

// liveHit reports a pane in live runs f: its session id matches, its transcript is f's, or its label is the fact's
// agent and f is that agent's current session (a pane that reports neither id nor transcript).
func liveHit(f Found, live []Live, current map[int]map[string]string, project int) bool {
	for _, l := range live {
		if sessionMatches(l.Session, f.ID) {
			return true
		}
		if l.Transcript != "" && f.Transcript != "" && agents.CleanPath(l.Transcript) == agents.CleanPath(f.Transcript) {
			return true
		}
		if l.Cwd != "" && f.Cwd != "" && agents.CleanPath(l.Cwd) == agents.CleanPath(f.Cwd) {
			return true // an agent pane with no id or transcript: anything seen in its cwd may be it
		}
		if l.Agent != "" && project >= 0 && current[project][l.Agent] == f.ID {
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
