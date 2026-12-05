package view

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// TestMain isolates the tests and removes the project template New copies.
func TestMain(m *testing.M) { testkit.Main(m) }

// the task and agent pages' reads spawn no git and no ps; the overview runs both. The injected runners count the
// spawns and the injected serve answer makes the overview's background scan reach ps.
func TestNarrowReadsSpawnNoProcesses(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Dispatched("L-01")
	p.Spec("T-01", "# T-01 — a task title\n\nDifficulty: simple\n")
	now := time.Now()
	ss := wire.Status{Since: now.Add(-time.Hour).UTC().Format(time.RFC3339), Connected: true,
		Project: &wire.ProjectStatus{Name: "pj", Root: p.Root,
			Agents: []wire.AgentStatus{{Pane: "w1:p1", Name: "pj-l-01", Lane: "L-01", Status: "working"}},
			Tasks:  []wire.TaskStatus{{Task: "T-01", Lane: "L-01", State: "working"}},
			Facts: []event.Record{{Seq: 1, Task: "T-01", Step: event.StepNeedsYou, Kind: event.KindFact,
				Data: []byte(`{"lane":"L-01","reason":"asks: may I edit x.go?"}`)}},
			Answers: map[int64]string{1: `obor resume T-01 "<answer>"`}}}
	var git, ps int
	r := reading{
		ask:   func(context.Context, string) (wire.Status, error) { return ss, nil },
		git:   func(context.Context, string, ...string) (string, error) { git++; return "", errors.New("no git") },
		procs: func(context.Context) ([]Proc, error) { ps++; return nil, errors.New("no ps") },
		info:  func(context.Context, string) (port.ProcessInfo, error) { return port.ProcessInfo{}, nil },
	}
	reads := func(name string, fn func() error) (int, int) {
		g, q := git, ps
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return git - g, ps - q
	}

	// the task page: serve's task on its lane and the task's spec, from the store's rows alone
	if g, q := reads("task", func() error {
		d, err := r.task(context.Background(), p.Root)
		if err != nil {
			return err
		}
		if tk := d.Project.Tasks["T-01"]; tk.Lane != "L-01" || tk.SpecRev != 1 || tk.TaskState != "working" {
			t.Errorf("task read: %+v, want T-01 on L-01 at spec rev 1, working", tk)
		}
		if n := d.Project.NeedsYou; len(n) != 1 || n[0].Reason != "asks: may I edit x.go?" ||
			n[0].Answer != `obor resume T-01 "<answer>"` {
			t.Errorf("task read: needs-you %+v, want the ask with its answer", n)
		}
		return nil
	}); g != 0 || q != 0 {
		t.Errorf("task read spawned %d git, %d ps; want none", g, q)
	}

	// the agent page: serve's agent, from the status answer alone
	if g, q := reads("agent", func() error {
		d, err := r.agent(context.Background(), p.Root)
		if err != nil {
			return err
		}
		if len(d.Project.Agents) != 1 || d.Project.Agents[0].Name != "pj-l-01" {
			t.Errorf("agent read: agents %+v, want serve's pj-l-01", d.Project.Agents)
		}
		return nil
	}); g != 0 || q != 0 {
		t.Errorf("agent read spawned %d git, %d ps; want none", g, q)
	}

	// the agent rows: serve's agent and the store's lane rows
	if g, q := reads("rows", func() error {
		rr, err := r.rows(context.Background(), p.Root)
		if err != nil {
			return err
		}
		if rr.Config == nil || rr.Config.Root != p.Root {
			t.Errorf("rows read: config %+v, want the project's", rr.Config)
		}
		if lanes := rr.Project.Lanes; len(lanes) != 1 || lanes[0].Name != "L-01" || lanes[0].Task != "T-01" ||
			lanes[0].Agent != "pj-l-01" || lanes[0].AgentStatus != "working" {
			t.Errorf("rows read: lanes %+v, want L-01 on T-01's store task with serve's working pj-l-01", lanes)
		}
		if len(rr.Project.Agents) != 1 || rr.Project.Agents[0].Name != "pj-l-01" {
			t.Errorf("rows read: agents %+v, want serve's pj-l-01", rr.Project.Agents)
		}
		return nil
	}); g != 0 || q != 0 {
		t.Errorf("rows read spawned %d git, %d ps; want none", g, q)
	}

	// the setup page: the lane table's git (a lane's state), and still no ps
	if g, q := reads("setup", func() error {
		_, err := r.setup(context.Background(), p.Root)
		return err
	}); g == 0 || q != 0 {
		t.Errorf("setup read spawned %d git, %d ps; want git and no ps", g, q)
	}

	// the overview: both
	if g, q := reads("overview", func() error {
		_, err := r.load(context.Background(), p.Root, now, 5)
		return err
	}); g == 0 || q == 0 {
		t.Errorf("overview spawned %d git, %d ps; want both", g, q)
	}
}

// TestRowsReadMatchTheView: the agent rows read carries the same agent facts as the full view for the same inputs:
// the lead, the role agents, serve's agents and each lane's agent, task, pane status and note. Only the overview's
// fields are left out, so the v1 rows stay what they were when the route built the overview.
func TestRowsReadMatchTheView(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Dispatched("L-01")
	cfg := p.Cfg()
	lead, reviewer, lane := cfg.AgentName("lead", ""), cfg.AgentName("reviewer", ""), cfg.AgentName("worker", "L-01")
	if lead == "" || reviewer == "" || lane == "" {
		t.Fatalf("precondition: the config names the lead, the reviewer and the lane's worker: %q %q %q", lead, reviewer, lane)
	}
	now := time.Now()
	ss := wire.Status{Since: now.Add(-time.Hour).UTC().Format(time.RFC3339), Connected: true,
		Project: &wire.ProjectStatus{Name: "pj", Root: p.Root,
			Agents: []wire.AgentStatus{
				{Pane: "w1:p1", Name: lead, Status: "idle", Age: 90},
				{Pane: "w1:p2", Name: reviewer, Status: "blocked", Note: "permission: approve Bash", Age: 30},
				{Pane: "w1:p3", Name: lane, Lane: "L-01", Task: "T-01", Status: "working", Note: "on T-01", Age: 12}},
			Tasks: []wire.TaskStatus{{Task: "T-01", Lane: "L-01", State: "working"}}}}
	r := reading{
		ask:   func(context.Context, string) (wire.Status, error) { return ss, nil },
		git:   laneGit(p, oneLane),
		procs: func(context.Context) ([]Proc, error) { return nil, nil },
		info:  func(context.Context, string) (port.ProcessInfo, error) { return port.ProcessInfo{}, nil },
	}
	full, err := r.load(context.Background(), p.Root, now, 5)
	if err != nil {
		t.Fatal(err)
	}
	rr, err := r.rows(context.Background(), p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full.Serve, rr.Project.Serve) {
		t.Errorf("rows read serve %+v, want the view's %+v", rr.Project.Serve, full.Serve)
	}
	if !reflect.DeepEqual(full.Agents, rr.Project.Agents) {
		t.Errorf("rows read agents %+v, want the view's %+v", rr.Project.Agents, full.Agents)
	}
	roles := func(lead *Role, rs []Role) []string {
		out := make([]string, 0, len(rs)+1)
		if lead != nil {
			out = append(out, lead.Role+" "+lead.Agent+" "+lead.Status+" "+lead.Note+" "+fmt.Sprint(lead.Age))
		}
		for _, r := range rs {
			out = append(out, r.Role+" "+r.Agent+" "+r.Status+" "+r.Note+" "+fmt.Sprint(r.Age))
		}
		return out
	}
	if got, want := roles(rr.Project.Lead, rr.Project.Roles), roles(full.Lead, full.Roles); !slices.Equal(got, want) {
		t.Errorf("rows read roles %v, want the view's %v", got, want)
	}
	lanes := func(ls []Lane) []string {
		out := make([]string, 0, len(ls))
		for _, l := range ls {
			out = append(out, l.Name+" "+l.Task+" "+l.Agent+" "+l.AgentStatus+" "+l.AgentNote)
		}
		return out
	}
	if got, want := lanes(rr.Project.Lanes), lanes(full.Lanes); !slices.Equal(got, want) {
		t.Errorf("rows read lanes %v, want the view's %v", got, want)
	}
}

// serve down is no error for the pages either, as for Load: the rows and the store answer, serve's error is the
// view's (the endpoints still answer as today).
func TestNarrowReadsWithoutServe(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Dispatched("L-01")
	p.Spec("T-01", "# T-01 — a task title\n\nDifficulty: simple\n")
	d, err := LoadTask(context.Background(), p.Root)
	if err != nil || d.Project.Serve.Up || d.Project.Serve.Error == "" {
		t.Fatalf("task read: %v, serve up %v, error %q; want the store's rows and serve's error",
			err, d.Project.Serve.Up, d.Project.Serve.Error)
	}
	if tk := d.Project.Tasks["T-01"]; tk.Lane != "L-01" || tk.SpecRev != 1 {
		t.Errorf("task read: %+v, want T-01 on L-01 at spec rev 1", tk)
	}
	d, err = LoadAgent(context.Background(), p.Root)
	if err != nil || d.Project.Serve.Error == "" || len(d.Project.Roles) != 0 {
		t.Errorf("agent read: %v, serve error %q, %d roles; want serve's error and no stale roles",
			err, d.Project.Serve.Error, len(d.Project.Roles))
	}
	rr, err := LoadRows(context.Background(), p.Root)
	if err != nil || rr.Project.Serve.Error == "" || len(rr.Project.Roles) != 0 || rr.Config == nil {
		t.Errorf("rows read: %v, serve error %q, %d roles, config %v; want serve's error, no stale roles and the config",
			err, rr.Project.Serve.Error, len(rr.Project.Roles), rr.Config != nil)
	}
	s, err := LoadSetup(context.Background(), p.Root, laneGit(p, oneLane))
	if err != nil || len(s.Lanes) != 1 || s.Lanes[0].Lane != "L-01" || s.Lanes[0].State != "working" {
		t.Errorf("setup read: %v, lanes %+v; want L-01 working (the injected git's reading)", err, s.Lanes)
	}
}
