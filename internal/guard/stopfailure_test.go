package guard

import (
	"testing"
	"time"
)

// Turn and StopFailure name the lane's derived agent with no env (an OpenCode plugin's shared process
// carries none), for every kind; a stale OBOR_AGENT is ignored; a cwd that is no lane names no agent (nothing is sent).
func TestTurnAndStopFailureResolveTheLaneAgent(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"claude", "codex", "opencode"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f, o1 := sessionFx(t, true)
			f.runs(map[string]string{"claude": "opus", "codex": "luna", "opencode": "deepseek"}[kind])
			turnEvent := []byte(`{"hook_event_name": "UserPromptSubmit", "cwd": "` + o1 + `"}`)
			failureEvent := []byte(`{"hook_event_name": "StopFailure", "cwd": "` + o1 + `", "error": "rate_limit", "error_details": "429"}`)

			turn, ok := Turn(turnEvent, f.Env())
			if !ok || turn.Agent != "pj-l-01" || turn.Role != "worker" || turn.Lane != "L-01" || turn.Root != f.Root {
				t.Errorf("Turn from the lane: %+v, %v; want the lane's agent", turn, ok)
			}
			stop, ok, err := StopFailure(failureEvent, f.Env(), time.Now())
			if err != nil || !ok || stop.Agent != "pj-l-01" || stop.Role != "worker" || stop.Lane != "L-01" ||
				stop.Error != "rate_limit" || stop.Details != "429" {
				t.Errorf("StopFailure from the lane: %+v, %v, %v; want the lane's agent", stop, ok, err)
			}

			// A stale OBOR_AGENT (a reused shell, a renamed project) is ignored: the derived name.
			env := f.Env("OBOR_AGENT=pj-other")
			if turn, _ := Turn(turnEvent, env); turn.Agent != "pj-l-01" {
				t.Errorf("Turn with a stale OBOR_AGENT: agent %q, want pj-l-01", turn.Agent)
			}
			if stop, _, _ := StopFailure(failureEvent, env, time.Now()); stop.Agent != "pj-l-01" {
				t.Errorf("StopFailure with a stale OBOR_AGENT: agent %q, want pj-l-01", stop.Agent)
			}
			// A role in the main checkout: its derived name, not the stale one.
			intEvent := []byte(`{"hook_event_name": "StopFailure", "cwd": "` + f.Root + `", "error": "rate_limit"}`)
			if stop, _, _ := StopFailure(intEvent, f.Env("OBOR_ROLE=integrator", "OBOR_AGENT=pj-old-int"), time.Now()); stop.Agent != "pj-int" {
				t.Errorf("StopFailure of the integrator with a stale OBOR_AGENT: agent %q, want pj-int", stop.Agent)
			}

			// The main checkout is no lane: no agent to name.
			outside := []byte(`{"hook_event_name": "UserPromptSubmit", "cwd": "` + f.Root + `"}`)
			if turn, ok := Turn(outside, f.Env()); ok || turn.Agent != "" {
				t.Errorf("Turn outside a lane: %+v, %v; want no agent", turn, ok)
			}
			// A role agent there tells its turn (its brief's stop ends); the lead never does (its hooks ask for its lines).
			if turn, ok := Turn(outside, f.Env("OBOR_ROLE=reviewer")); !ok || turn.Agent != "pj-rev" || turn.Role != "reviewer" ||
				turn.Root != f.Root {
				t.Errorf("Turn of the reviewer: %+v, %v; want pj-rev's", turn, ok)
			}
			if turn, ok := Turn(outside, f.Env("OBOR_ROLE=lead")); ok {
				t.Errorf("Turn of the lead: %+v; want none", turn)
			}
			outsideFailure := []byte(`{"hook_event_name": "StopFailure", "cwd": "` + f.Root + `", "error": "rate_limit"}`)
			if stop, _, _ := StopFailure(outsideFailure, f.Env(), time.Now()); stop.Agent != "" {
				t.Errorf("StopFailure outside a lane: agent %q, want none", stop.Agent)
			}
		})
	}
}

// Turn's Running: a Stop event's background_tasks with a running entry; entries that all ended, or none, are no
// running work. Claude's artifact watch (a running monitor described live updates or presence on an artifact)
// is none either; a monitor the agent started and every unknown type still count.
func TestTurnRunningBackgroundWork(t *testing.T) {
	t.Parallel()
	f, o1 := sessionFx(t, true)
	f.runs("opus")
	for _, c := range []struct {
		name, tasks string // tasks: the event's background_tasks ("": the key absent)
		want        bool
	}{
		{"one running among ended", `[{"status":"completed"},{"status":"running"}]`, true},
		{"an artifact watch", `[{"type":"monitor","status":"running","description":"live updates for artifact https://claude.ai/artifact/x (auto-armed on publish)"},{"type":"monitor","status":"running","description":"presence on artifact https://claude.ai/artifact/x"}]`, false},
		{"a monitor the agent started", `[{"type":"monitor","status":"running","description":"Watch deploy events","command":"tail -f deploy.log"}]`, true},
		{"an unknown type", `[{"type":"frobnicate","status":"running","description":"live updates for artifact https://claude.ai/artifact/x"}]`, true},
		{"all ended", `[{"status":"completed"},{"status":"failed"}]`, false},
		{"empty", `[]`, false},
		{"absent", ``, false},
	} {
		ev := `{"hook_event_name": "Stop", "cwd": "` + o1 + `"`
		if c.tasks != "" {
			ev += `, "background_tasks": ` + c.tasks
		}
		s, ok := Turn([]byte(ev+"}"), f.Env())
		if !ok || s.Agent != "pj-l-01" || s.Running != c.want {
			t.Errorf("%s: %+v, %v; want pj-l-01's turn, running %v", c.name, s, ok, c.want)
		}
	}
}
