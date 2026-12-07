package web

import (
	"context"
	"maps"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/view"
)

// overviewOf is /api/projects' one entry for a server whose only project's view is v.
func overviewOf(t *testing.T, v view.Project) ProjectsEntry {
	t.Helper()
	s := &Server{Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: "/work/pj"}} },
		Build: func(context.Context, string) (view.Project, error) { return v, nil }}
	var got []ProjectsEntry
	decode(t, get(t, s.Handler(), "/api/projects"), &got)
	if len(got) != 1 || got[0].Error != "" {
		t.Fatalf("/api/projects: %+v, want one project without an error", got)
	}
	return got[0]
}

// TestOverviewListsAgentsWaitingForYou: a blocked lead, a blocked role agent and a blocked lane worker are the
// entry's three waiting agents, each with its role, since when (serve's age back from now) and its pane's note as
// text (markup kept as written, for the page to escape; none when the pane has none); a role done or idle and a lane
// worker still working are not waiting, and with every agent working, done or idle the list is empty, not null; the
// needs-you count stays serve's records. The entry carries the owner-wait in force as serve's status sent it.
func TestOverviewListsAgentsWaitingForYou(t *testing.T) {
	t.Parallel()
	ow := &wire.OwnerWaitStatus{Why: "the API key", Since: 100}
	v := view.Project{Serve: view.Serve{Up: true}, OwnerWait: ow,
		Lead: &view.Role{Role: "lead", Agent: "pj-lead", Status: "blocked", Age: 21, Note: "permission: approve Bash: ls"},
		Roles: []view.Role{{Role: "reviewer", Agent: "pj-rev", Status: "blocked", Age: 60},
			{Role: "advisor", Agent: "pj-adv", Status: "done"}, {Role: "deep_dive", Agent: "pj-dd", Status: "idle"}},
		Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: "pj-l1"}, AgentStatus: "blocked",
			AgentNote: "question: <b>Trust</b> this folder?", Column: "working"},
			{Lane: port.Lane{Name: "L-02", Task: "T-03", Agent: "pj-l2"}, AgentStatus: "working", Column: "working"}},
		Agents: []wire.AgentStatus{{Name: "pj-l1", Lane: "L-01", Status: "blocked", Age: 300},
			{Name: "pj-l2", Lane: "L-02", Status: "working", Age: 42}},
		NeedsYou: []view.NeedsYou{{Task: "T-02", Reason: "held"}}}
	before := time.Now().Unix()
	e := overviewOf(t, v)
	after := time.Now().Unix()
	if e.NeedsYou != 1 {
		t.Errorf("needs-you %d, want 1: serve's records only, the waiting agents counted apart", e.NeedsYou)
	}
	if e.OwnerWait == nil || *e.OwnerWait != *ow {
		t.Errorf("/api/projects owner_wait %+v, want %+v", e.OwnerWait, ow)
	}
	want := []struct {
		agent, role, lane, note string
		age                     int64
	}{{"pj-lead", "lead", "", "permission: approve Bash: ls", 21}, {"pj-rev", "reviewer", "", "", 60},
		{"pj-l1", "worker", "L-01", "question: <b>Trust</b> this folder?", 300}}
	if len(e.Waiting) != len(want) {
		t.Fatalf("waiting %+v, want the lead, the reviewer and L-01's worker", e.Waiting)
	}
	for i, w := range want {
		g := e.Waiting[i]
		if g.Agent != w.agent || g.Role != w.role || g.Lane != w.lane || g.Note != w.note {
			t.Errorf("waiting[%d] %+v, want %s (%s, lane %q, note %q)", i, g, w.agent, w.role, w.lane, w.note)
		}
		if g.Since < before-w.age || g.Since > after-w.age {
			t.Errorf("waiting[%d] since %d, want now less its age %ds (%d..%d)", i, g.Since, w.age, before-w.age, after-w.age)
		}
	}
	// The same overview with every agent working, done or idle: an empty waiting list, not null, and the needs-you
	// record does not make one.
	idle := v
	idle.Lead = &view.Role{Role: "lead", Agent: "pj-lead", Status: "working", Age: 21}
	idle.Roles = []view.Role{{Role: "reviewer", Agent: "pj-rev", Status: "done"},
		{Role: "advisor", Agent: "pj-adv", Status: "done"}, {Role: "deep_dive", Agent: "pj-dd", Status: "idle"}}
	idle.Lanes = []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: "pj-l1"}, AgentStatus: "working",
		Column: "working"}}
	idle.Agents = []wire.AgentStatus{{Name: "pj-l1", Lane: "L-01", Status: "working", Age: 300}}
	e = overviewOf(t, idle)
	if e.NeedsYou != 1 || e.Working != 1 {
		t.Fatalf("precondition: needs-you %d, working %d; want 1 and the working lead", e.NeedsYou, e.Working)
	}
	if e.Waiting == nil || len(e.Waiting) != 0 {
		t.Errorf("waiting %+v, want an empty list", e.Waiting)
	}
}

// TestWaitingNoteIsTheHeldQuestion: a blocked agent whose status entry carries a question (a proven record) has its
// first text as its waiting note, over the pane's note or none; a blocked one with no question has the pane's note.
func TestWaitingNoteIsTheHeldQuestion(t *testing.T) {
	t.Parallel()
	asked := &wire.Question{ID: "q1", Questions: []wire.QuestionItem{{Question: "Which colour?"}, {Question: "Which fruit?"}}}
	v := view.Project{Serve: view.Serve{Up: true},
		Lead:  &view.Role{Role: "lead", Agent: "pj-lead", Status: "blocked", Note: "permission: approve Bash"},
		Roles: []view.Role{{Role: "researcher", Agent: "pj-res", Status: "blocked"}},
		Lanes: []view.Lane{{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: "pj-l1"}, AgentStatus: "blocked",
			AgentNote: "question: may I edit?"}},
		Agents: []wire.AgentStatus{{Name: "pj-lead", Status: "blocked", Question: asked},
			{Name: "pj-res", Status: "blocked", Question: asked}, {Name: "pj-l1", Lane: "L-01", Status: "blocked"}}}
	got := map[string]string{}
	for _, w := range overviewOf(t, v).Waiting {
		got[w.Agent] = w.Note
	}
	want := map[string]string{"pj-lead": "Which colour?", "pj-res": "Which colour?", "pj-l1": "question: may I edit?"}
	if !maps.Equal(got, want) {
		t.Errorf("waiting notes %q, want %q", got, want)
	}
}

// TestWaitingAtPerSource: a blocked agent's at is question while serve's status carries its held question (over a
// permission note), else the type its pane's note names when that is permission or trust, else dialog (a note's
// question without a held one, an unknown note, no note); an agent that only waits on the owner has none.
func TestWaitingAtPerSource(t *testing.T) {
	t.Parallel()
	asked := &wire.Question{ID: "q1", Questions: []wire.QuestionItem{{Question: "Which colour?"}}}
	v := view.Project{Serve: view.Serve{Up: true},
		Lead: &view.Role{Role: "lead", Agent: "pj-lead", Status: "blocked", Note: "permission: approve Bash: ls"},
		Roles: []view.Role{{Role: "reviewer", Agent: "pj-rev", Status: "blocked", Note: "permission: approve Bash: ls"},
			{Role: "advisor", Agent: "pj-adv", Status: "blocked", Note: "Trust: this folder?"},
			{Role: "researcher", Agent: "pj-res", Status: "blocked", Note: "question: answer: Which colour?"},
			{Role: "designer", Agent: "pj-des", Status: "blocked", Note: "something odd"},
			{Role: "deep_dive", Agent: "pj-dd", Status: "blocked"},
			{Role: "drive", Agent: "pj-drv", Status: "idle"}},
		Agents: []wire.AgentStatus{{Name: "pj-lead", Status: "blocked", Question: asked},
			{Name: "pj-drv", Status: "idle", Waits: &wire.WaitStatus{Why: "the API key", Since: 100}}}}
	got := map[string]string{}
	for _, w := range overviewOf(t, v).Waiting {
		got[w.Agent] = w.At
	}
	want := map[string]string{"pj-lead": "question", "pj-rev": "permission", "pj-adv": "trust", "pj-res": "dialog",
		"pj-des": "dialog", "pj-dd": "dialog", "pj-drv": ""}
	if !maps.Equal(got, want) {
		t.Errorf("waiting at %q, want %q", got, want)
	}
}

// TestRowsListTheOwnerWait: an agent row copies serve's wait on the owner (why, since, why line) and the waiting list
// lists an agent that waits without a dialog once, an agent that is both blocked and waiting once with both on its
// entry, and a blocked one once; /api/projects' waiting list counts each agent once.
func TestRowsListTheOwnerWait(t *testing.T) {
	t.Parallel()
	worker := &wire.WaitStatus{Why: "interrupted by the owner: resume its task", Since: 900}
	v := view.Project{Serve: view.Serve{Up: true},
		Lead:  &view.Role{Role: "lead", Agent: "pj-lead", Status: "blocked", Age: 21, Note: "permission: approve Bash"},
		Roles: []view.Role{{Role: "reviewer", Agent: "pj-rev", Status: "working", Age: 10}},
		Lanes: []view.Lane{
			{Lane: port.Lane{Name: "L-01", Task: "T-01", Agent: "pj-l1"}, AgentStatus: "blocked",
				AgentNote: "question: may I edit?"},
			{Lane: port.Lane{Name: "L-02", Task: "T-02", Agent: "pj-l2"}, AgentStatus: "working"},
		},
		Agents: []wire.AgentStatus{
			{Name: "pj-lead", Status: "blocked", Age: 21, Waits: &wire.WaitStatus{Why: "the API key", Since: 100}},
			{Name: "pj-rev", Status: "working", Age: 10, Waits: worker},
			{Name: "pj-l1", Lane: "L-01", Status: "blocked", Age: 300},
			{Name: "pj-l2", Lane: "L-02", Status: "working", Age: 42, Waits: worker},
		}}
	rows := agentRows(view.Rows{Project: v}, time.Now().Unix())
	find := func(name string) AgentRow {
		t.Helper()
		for _, r := range rows {
			if r.Name == name {
				return r
			}
		}
		t.Fatalf("no row for %s: %+v", name, rows)
		return AgentRow{}
	}
	for _, c := range []struct {
		name       string
		since      int64
		why        string
		wantNoWait bool
	}{
		{"pj-lead", 100, "the API key", false}, {"pj-rev", 900, worker.Why, false},
		{"pj-l1", 0, "", true}, {"pj-l2", 900, worker.Why, false},
	} {
		r := find(c.name)
		if c.wantNoWait {
			if r.Waits != "" || r.WaitsSince != 0 || r.WaitsWhy != "" {
				t.Errorf("%s's row %+v, want no wait: its dialog is the wait", c.name, r)
			}
			continue
		}
		if r.Waits != waitOwner || r.WaitsSince != c.since || r.WaitsWhy != c.why {
			t.Errorf("%s's row %+v, want a wait on the owner since %d: %q", c.name, r, c.since, c.why)
		}
	}
	before := time.Now().Unix()
	e := overviewOf(t, v)
	after := time.Now().Unix()
	if len(e.Waiting) != 4 {
		t.Fatalf("waiting %+v, want the four agents, each once", e.Waiting)
	}
	byAgent := map[string]Waiting{}
	for _, w := range e.Waiting {
		if _, dup := byAgent[w.Agent]; dup {
			t.Errorf("%s is listed twice: %+v", w.Agent, e.Waiting)
		}
		byAgent[w.Agent] = w
	}
	lead := byAgent["pj-lead"]
	if !lead.Blocked || lead.Role != "lead" || lead.Waits != waitOwner || lead.WaitsSince != 100 || lead.WaitsWhy != "the API key" ||
		lead.Note == "" || lead.Since < before-21 || lead.Since > after-21 {
		t.Errorf("the lead's entry %+v, want its dialog and the owner-wait since 100", lead)
	}
	rev := byAgent["pj-rev"]
	if rev.Blocked || rev.Role != "reviewer" || rev.Waits != waitOwner || rev.WaitsSince != 900 || rev.WaitsWhy != worker.Why ||
		rev.Since != 900 {
		t.Errorf("the reviewer's entry %+v, want the wait since 900 alone", rev)
	}
	blocked := byAgent["pj-l1"]
	if !blocked.Blocked || blocked.Role != "worker" || blocked.Lane != "L-01" || blocked.Waits != "" || blocked.Note == "" ||
		blocked.Since < before-300 || blocked.Since > after-300 {
		t.Errorf("the blocked worker's entry %+v, want its dialog alone", blocked)
	}
	waiting := byAgent["pj-l2"]
	if waiting.Blocked || waiting.Role != "worker" || waiting.Lane != "L-02" || waiting.Waits != waitOwner || waiting.WaitsSince != 900 ||
		waiting.Since != 900 {
		t.Errorf("the waiting worker's entry %+v, want the wait since 900 alone", waiting)
	}
}
