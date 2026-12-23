package app

import (
	"encoding/json"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/config"
	"obor/internal/testkit"
)

// floored: a worker's, role agent's or lane agent's live dialog wait with a delay past the floor is due at the floor:
// the watchdog's fact (it names its lane) and a trust dialog of a worker or role agent; the lead's trust dialog, a
// watchdog fact with no lane and no role agent, and a delay not past the floor keep the settings' delay.
func TestFloored(t *testing.T) {
	t.Parallel()
	p := testkit.NewDir(t)
	p.Lane("L-01", "task/T-1")
	p.Config(testkit.Set("agents.roles.integrator", ""))
	cfg := p.Cfg()
	if info, ok := cfg.AgentLookup("pj-l-01", ""); !ok || info.Lane != "L-01" {
		t.Fatalf("precondition: pj-l-01 is L-01's worker, got %+v, %v", info, ok)
	}
	rec := func(task string, d event.FactData) event.Record {
		data, _ := json.Marshal(d)
		return event.Record{Task: task, Step: event.StepNeedsYou, Kind: event.KindFact, Data: data}
	}
	blocked := rec("T-1", event.FactData{Lane: "L-01", Pane: "w1:p1", Agent: "pj-l-01", Reason: "blocked"})
	const delay = time.Minute
	for _, c := range []struct {
		name  string
		cfg   *config.Config
		r     event.Record
		delay time.Duration
		want  bool
	}{
		{name: "a lane worker's blocked: floored", cfg: cfg, r: blocked, delay: delay, want: true},
		{name: "a lane worker's blocked with no config: floored (the fact names its lane)", r: blocked, delay: delay,
			want: true},
		{name: "a watchdog fact with no lane: the delay", cfg: cfg,
			r: rec("T-1", event.FactData{Pane: "w1:p1", Reason: "blocked"}), delay: delay},
		{name: "a lane worker's trust dialog: floored", cfg: cfg,
			r: rec(event.TrustTask, event.FactData{Pane: "w1:p1", Agent: "pj-l-01"}), delay: delay, want: true},
		{name: "a role agent's trust dialog: floored", cfg: cfg,
			r: rec(event.TrustTask, event.FactData{Pane: "w1:p9", Agent: "pj-int"}), delay: delay, want: true},
		{name: "a reviewer's trust dialog: floored", cfg: cfg,
			r: rec(event.TrustTask, event.FactData{Pane: "w1:p8", Agent: "pj-rev"}), delay: delay, want: true},
		{name: "the lead's trust dialog: the delay", cfg: cfg,
			r: rec(event.TrustTask, event.FactData{Pane: "w1:p5", Agent: "pj-lead"}), delay: delay},
		{name: "a trust dialog with no config: the delay",
			r: rec(event.TrustTask, event.FactData{Pane: "w1:p1", Agent: "pj-l-01"}), delay: delay},
		{name: "a delay of the floor: the delay", cfg: cfg, r: blocked, delay: dialogFloor},
		{name: "a delay of 0: the delay", cfg: cfg, r: blocked},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := floored(c.cfg, c.r, c.delay); got != c.want {
				t.Errorf("floored = %v, want %v", got, c.want)
			}
		})
	}
}
