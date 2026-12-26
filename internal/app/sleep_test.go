package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/outbox"
	"obor/internal/app/port"
	"obor/internal/app/review"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/settings"
)

// sleepRig is a harness whose project has two panes at their shells and no agent, and whose stop (Options.Sleep) is
// counted and refused.
type sleepRig struct {
	*harness
	out   *syncBuffer
	stops int
	// program is the pane in which a program with no kind reported has the foreground ("": every pane without an agent is
	// at its shell); procErr is what a read of the panes' processes fails with. reads counts them.
	program string
	procErr error
	reads   int
}

func newSleepRig(t *testing.T, cfg string) *sleepRig {
	t.Helper()
	h, out := newIdentHarness(t)
	r := &sleepRig{harness: h, out: out}
	h.withLead()
	if cfg != "" {
		h.write(filepath.Join(h.root, ".obor", "config.json"), cfg)
	}
	for i := range h.snap.Panes {
		h.snap.Panes[i].Agent, h.snap.Panes[i].Status = "", ""
	}
	h.panes.snap = &h.snap
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }
	h.a.opt.Sleep = func(context.Context) error { r.stops++; return errors.New("refused in the test") }
	h.a.opt.Live = func(_ context.Context, _ *config.Config, panes []port.Pane) (live []port.Pane, err error) {
		r.reads++
		for _, p := range panes {
			if p.ID == r.program {
				live = append(live, p)
			}
		}
		return live, r.procErr
	}
	h.connect()
	t.Cleanup(func() { h.a.closeLog() })
	return r
}

// pass moves the clock by d and runs the rule once, with the end of a stop it started waited for.
func (r *sleepRig) pass(d time.Duration) {
	r.t.Helper()
	r.clock.add(d)
	i := slices.IndexFunc(rules, func(x rule) bool { return x.name == ruleSleep })
	if i < 0 {
		r.t.Fatal("precondition: no sleep rule in rules")
	}
	r.a.rulePass(context.Background(), rules[i:i+1], withAppCfg(r.a, &Loop{}))
	r.a.effects.Wait()
}

// want checks how many stops the rule has started.
func (r *sleepRig) want(when string, stops int) {
	r.t.Helper()
	if r.stops != stops {
		r.t.Errorf("%s: %d stops, want %d; log:\n%s", when, r.stops, stops, r.out.String())
	}
}

// agent puts an agent in pane w1:p2, or none.
func (r *sleepRig) agent(kind string) {
	r.status("w1:p2", func(p *port.Pane) { p.Agent, p.Status = kind, "idle" })
}

// away ends the terminal's stream; h.connect is its return.
func (r *sleepRig) away() {
	r.a.mu.Lock()
	r.a.disconnected()
	r.a.mu.Unlock()
}

// restart is a new serve on the project: the log replayed, nothing live kept.
func (r *sleepRig) restart() {
	r.t.Helper()
	r.a.closeLog()
	was := r.a.opt
	r.a = newTestApp(was, r.panes, r.lanes)
	r.connect()
}

// The count, one table: the project stops once no agent was live for 24 hours; an agent in between starts the count
// again; time no read covers is not counted, and past sleepBlind the count starts again; a serve restart goes on with
// it, and obor start gives a full day.
func TestSleepCount(t *testing.T) {
	t.Parallel()
	const almost = sleepAfter - time.Minute
	for _, c := range []struct {
		name  string
		steps func(r *sleepRig)
	}{
		{"no agent for 24h", func(r *sleepRig) {
			r.pass(almost)
			r.want("a minute before", 0)
			r.pass(time.Minute)
			r.want("at 24h", 1)
		}},
		{"an agent live at 23h", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.agent("claude")
			r.pass(time.Minute)
			if _, err := os.Stat(project.NoAgentFile(r.root)); !os.IsNotExist(err) {
				r.t.Errorf("the count's record stays with an agent live: %v", err)
			}
			r.agent("")
			r.pass(time.Minute)
			r.pass(almost)
			r.want("a minute before a day after it", 0)
			r.pass(time.Minute)
			r.want("a day after it", 1)
		}},
		{"a serve restart in between", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.restart()
			r.pass(time.Minute) // the restart's minute was not read
			r.pass(59 * time.Minute)
			r.want("a minute short", 0)
			r.pass(time.Minute)
			r.want("24h counted", 1)
		}},
		{"a serve down for longer than sleepBlind", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.restart()
			r.pass(sleepBlind + time.Second)
			r.pass(almost)
			r.want("a minute before a day after it", 0)
			r.pass(time.Minute)
			r.want("a day after it", 1)
		}},
		{"an agent live after a restart", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.agent("claude")
			r.restart()
			r.pass(time.Minute)
			r.agent("")
			r.restart()
			r.pass(time.Minute)
			r.pass(almost)
			r.want("a minute before a day after it", 0)
		}},
		{"the terminal away for a while", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.away()
			r.pass(5 * time.Minute)
			r.connect()
			r.pass(59 * time.Minute)
			r.want("24h04 past, 5 minutes of them unread", 0)
			r.pass(time.Minute)
			r.want("24h counted", 1)
		}},
		{"the terminal away at 24h", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.away()
			r.pass(2 * time.Hour)
			r.want("no terminal", 0)
			r.connect()
			r.pass(0)
			r.want("back", 0)
			r.pass(almost)
			r.want("a minute before a day after it", 0)
			r.pass(time.Minute)
			r.want("a day after it", 1)
		}},
		{"a config that does not load", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			b, err := os.ReadFile(filepath.Join(r.root, ".obor", "config.json"))
			if err != nil {
				r.t.Fatal(err)
			}
			r.write(filepath.Join(r.root, ".obor", "config.json"), "{")
			r.clock.add(2 * time.Hour)
			r.a.rulePass(context.Background(), rules, nil)
			r.want("unreadable", 0)
			r.write(filepath.Join(r.root, ".obor", "config.json"), string(b))
			r.pass(time.Minute)
			r.want("read again", 0)
		}},
		{"a program with no kind reported at 23h", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.program = "w1:p1"
			r.pass(time.Minute)
			r.pass(2 * time.Hour)
			r.want("while it runs", 0)
			r.program = ""
			r.pass(time.Minute)
			r.pass(almost)
			r.want("a minute before a day after it", 0)
			r.pass(time.Minute)
			r.want("a day after it", 1)
		}},
		{"processes not read for a while", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			r.procErr = errors.New("no answer")
			r.pass(5 * time.Minute)
			r.procErr = nil
			r.pass(time.Minute)
			r.pass(59 * time.Minute)
			r.want("24h05 past, 6 minutes of them unread", 0)
			r.pass(time.Minute)
			r.want("24h counted", 1)
		}},
		{"processes not read at 24h", func(r *sleepRig) {
			r.pass(almost)
			r.procErr = errors.New("no answer")
			r.pass(time.Hour)
			r.want("no read", 0)
		}},
		{"passes seconds apart read the processes once a minute", func(r *sleepRig) {
			r.pass(time.Minute)
			was := r.reads
			for range 6 {
				r.pass(10 * time.Second)
			}
			if r.reads != was+1 {
				r.t.Errorf("%d reads in a minute of passes, want 1", r.reads-was)
			}
		}},
		{"obor start", func(r *sleepRig) {
			r.pass(23 * time.Hour)
			if err := project.WriteStopMarker(r.root, project.StopMarker{Why: "by hand"}); err != nil {
				r.t.Fatal(err)
			}
			if _, moved, _, err := project.BeginStart(r.root); !moved || err != nil {
				r.t.Fatalf("precondition: obor start's first step: %v, %v", moved, err)
			}
			r.restart()
			r.pass(time.Minute)
			r.pass(almost)
			r.want("a minute before a full day", 0)
			r.pass(time.Minute)
			r.want("a full day", 1)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newSleepRig(t, "")
			r.pass(0)
			r.want("precondition: at the start", 0)
			c.steps(r)
		})
	}
}

// Any agent of the project keeps it awake, whatever its role, status and pane; another project's does not.
func TestSleepLiveAgents(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		pane  func(r *sleepRig) port.Pane
		stops int
	}{
		{"the lead, idle", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "pj", Cwd: r.root, Label: "pj-lead", Status: "idle"}
		}, 0},
		{"a lane worker, working", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "pj", Cwd: r.lane("L-01"), Label: "pj-l-01", Status: "working"}
		}, 0},
		{"the integrator, done", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "pj", Cwd: r.root, Label: "pj-int", Status: "done"}
		}, 0},
		{"a role agent, waiting on the owner", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "pj", Cwd: r.root, Label: "pj-advisor", Status: "blocked"}
		}, 0},
		{"a drive agent or a custom role's, status unknown", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "pj", Cwd: r.lane("L-01"), Label: "pj-other", Status: "unknown"}
		}, 0},
		{"an agent with no label", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "pj", Cwd: r.root, Status: "idle"}
		}, 0},
		{"the lead in another group", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "elsewhere", Cwd: r.root, Label: "pj-lead", Status: "idle"}
		}, 0},
		{"another project's agent", func(r *sleepRig) port.Pane {
			return port.Pane{Group: "elsewhere", Cwd: "/elsewhere", Label: "pj-lead", Status: "idle"}
		}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newSleepRig(t, "")
			pane := c.pane(r)
			pane.ID, pane.Agent = "w1:p9", "claude"
			r.add(pane)
			r.connect()
			r.pass(0)
			r.pass(sleepAfter)
			r.want("after 24h", c.stops)
		})
	}
}

// Open work holds the stop and not the count: once it ends the project stops at the next pass. What waits on the
// owner, a watch, a line and the disk hold nothing.
func TestSleepOpenWork(t *testing.T) {
	t.Parallel()
	const nightlyCfg = `{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"nightly":{"at":"00:00"},` +
		`"agents":{"roles":{"integrator":"","lead":"","advisor":""}}}`
	fact := func(task, step string, data any) func(r *sleepRig) {
		return func(r *sleepRig) { r.fact(task, step, data) }
	}
	live := func(f func(p *proj)) func(r *sleepRig) {
		return func(r *sleepRig) {
			r.a.mu.Lock()
			defer r.a.mu.Unlock()
			f(r.proj())
		}
	}
	nightDone := live(func(p *proj) {
		p.night = nightlyState{step: event.StepNightly + "." + p.sleep.read.Local().Format("2006-01-02"), done: true}
	})
	for _, c := range []struct {
		name  string
		cfg   string
		begin func(r *sleepRig)
		end   func(r *sleepRig) // nil: it holds nothing
	}{
		{"an open task", "", fact("T-1", event.StepDispatched, event.Dispatch{Lane: "L-01"}), fact("T-1", event.StepDropped, nil)},
		{"a waiting dispatch", "", fact("T-1", event.StepWaiting, event.Dispatch{After: []string{"T-0"}}), fact("T-1", event.StepDropped, nil)},
		{"a queued review", "", fact(event.ReviewTask, event.StepReviewRequest, review.Data{}), fact(event.ReviewTask, event.StepReviewRm, review.Data{})},
		{"an open review", "", fact(event.ReviewTask, event.StepReviewStarted, review.Data{ID: "RV-1", Head: "abc"}),
			fact(event.ReviewTask, event.StepReviewClosed, review.Data{ID: "RV-1", Head: "abc"})},
		{"an open brief", "", func(r *sleepRig) { r.brief("pj-advisor", "look") },
			live(func(p *proj) { p.out = outbox.New(p.out.Lead(), "claude") })},
		{"a due nightly", nightlyCfg, func(*sleepRig) {}, nightDone},
		{"a running nightly", "", live(func(p *proj) { p.night.running = true }), live(func(p *proj) { p.night.running = false })},
		{"a publish in progress", "", live(func(p *proj) { p.running = event.Key{Task: "T-9", Step: event.StepPublish} }),
			live(func(p *proj) { p.running = event.Key{} })},
		{"obor stop by hand", "", func(r *sleepRig) { r.stopPause(wire.PauseReq{Why: wire.StopPause}) },
			func(r *sleepRig) { r.stopPause(wire.PauseReq{Clear: true}) }},

		{"a pause", "", func(r *sleepRig) { r.stopPause(wire.PauseReq{Why: "quota"}) }, nil},
		{"a wait on the owner", "", fact(event.IdleTask, event.StepIdleAck, idleAck{Why: "the key", Owner: true}), nil},
		{"a watch whose task is over", "", func(r *sleepRig) {
			r.fact("T-1", event.StepDispatched, event.Dispatch{Lane: "L-01"})
			r.fact("T-1", event.StepDropped, nil)
			r.fact(event.WatchTask, event.StepWatch, WatchData{Task: "T-1"})
		}, nil},
		{"an undelivered line and its needs-you", "", func(r *sleepRig) {
			r.fact(event.MsgTask, event.StepMessage, event.Message{To: "pj-lead", From: "obor", Line: "[obor] hello"})
			r.fact(event.MsgTask, event.StepNeedsYou, event.FactData{Reason: "a line waits"})
		}, nil},
		{"low disk, which holds the due nightly", nightlyCfg, fact(event.DiskTask, event.StepNeedsYou, event.FactData{Reason: "disk low"}), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newSleepRig(t, c.cfg)
			r.pass(0)
			c.begin(r)
			r.pass(sleepAfter)
			if c.end == nil {
				r.want("it holds nothing", 1)
				return
			}
			r.want("while it is open", 0)
			c.end(r)
			r.pass(time.Minute)
			r.want("once it ended", 1)
		})
	}
}

// stopPause is one pause request as the owner's.
func (r *sleepRig) stopPause(c wire.PauseReq) {
	r.t.Helper()
	c.Envelope = wire.Envelope{Root: r.root, CallID: wire.NewCallID()}
	if _, err := r.a.pauseCall(c); err != nil {
		r.t.Fatal(err)
	}
}

// The stop needs a fresh read of the terminal: a failed one, or one that shows an agent the stream has not shown yet,
// starts none. A project that does not merge goes to sleep too. A refused stop is one log line, no needs-you, and a try
// sleepRetry later. Quiet hours, which would hold the owner's note, hold the stop.
func TestSleepStop(t *testing.T) {
	t.Parallel()
	t.Run("a failed read", func(t *testing.T) {
		t.Parallel()
		r := newSleepRig(t, "")
		r.pass(0)
		r.panes.snapErr = errors.New("no answer")
		r.pass(sleepAfter)
		r.want("no read", 0)
		if r.panes.snaps == 0 {
			t.Fatal("precondition: the terminal was not asked")
		}
		r.panes.snapErr = nil
		r.pass(time.Minute)
		r.want("read again", 1)
	})
	t.Run("an agent only the fresh read shows", func(t *testing.T) {
		t.Parallel()
		r := newSleepRig(t, "")
		r.pass(0)
		fresh := port.Snapshot{Panes: []port.Pane{{ID: "w1:p9", Group: "pj", Agent: "claude", Status: "unknown"}}}
		r.panes.snap = &fresh
		r.pass(sleepAfter)
		r.want("the fresh read has an agent", 0)
	})
	t.Run("a project that does not merge", func(t *testing.T) {
		t.Parallel()
		r := newSleepRig(t, `{"version":2,"project":{"name":"pj","agent_prefix":"pj"}}`)
		if r.proj().merging {
			t.Fatal("precondition: the project merges")
		}
		r.pass(0)
		r.clock.add(sleepAfter)
		r.a.rulePass(context.Background(), rules, nil) // its pass has no Loop
		r.a.effects.Wait()
		r.want("after 24h", 1)
	})
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		r := newSleepRig(t, "")
		r.pass(0)
		r.pass(sleepAfter)
		r.pass(sleepRetry - time.Second)
		r.want("before the retry", 1)
		for range ruleFails {
			r.pass(sleepRetry)
		}
		r.want("retried", 1+ruleFails)
		if n := strings.Count(r.out.String(), "refused in the test"); n != 1+ruleFails {
			t.Errorf("%d log lines for %d refusals:\n%s", n, 1+ruleFails, r.out.String())
		}
		if fs := r.proj().folded.active[event.RuleTask]; len(fs) != 0 {
			t.Errorf("a refused stop is a needs-you: %v", fs)
		}
	})
	t.Run("quiet hours", func(t *testing.T) {
		t.Parallel()
		r := newSleepRig(t, "")
		on, enabled := true, true
		r.a.opt.Settings = func() (settings.Settings, []string, error) {
			var s settings.Settings
			if on {
				now := r.clock.now().Local()
				s.Notifications.Quiet = &settings.Quiet{Enabled: &enabled, From: now.Add(-time.Hour).Format("15:04"),
					To: now.Add(time.Hour).Format("15:04")}
			}
			return s, nil, nil
		}
		r.pass(0)
		r.pass(sleepAfter)
		r.want("in quiet hours", 0)
		on = false
		r.pass(time.Minute)
		r.want("after them", 1)
	})
}

// A stop serve started that was cut between its pause and the marker is undone at the next serve start: the pause it
// replaced is back while it holds, else none is in force, and the project is awake. Another pause in force stays.
func TestCutSleepUndoneAtStart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		m     project.StopMarker
		pause string // in force at the cut
		want  string // in force after the start ("": none)
	}{
		{"no pause before it", project.StopMarker{}, wire.StopPause, ""},
		{"a pause before it", project.StopMarker{PauseWhy: "quota"}, wire.StopPause, "quota"},
		{"a pause before it that expired", project.StopMarker{PauseWhy: "quota", PauseUntil: 1}, wire.StopPause, ""},
		{"cut before its pause", project.StopMarker{}, "quota", "quota"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newSleepRig(t, "")
			c.m.Why = project.NoAgentWhy
			if err := project.BeginStopping(r.root, c.m); err != nil {
				t.Fatal(err)
			}
			r.stopPause(wire.PauseReq{Why: c.pause})
			r.restart()
			got := ""
			if ps := r.a.Status().Project.Paused; ps != nil {
				got = ps.Why
			}
			if got != c.want {
				t.Errorf("pause %q in force, want %q", got, c.want)
			}
			if project.Stopping(r.root) || project.Stopped(r.root) {
				t.Errorf("stopping %v, stopped %v: want neither", project.Stopping(r.root), project.Stopped(r.root))
			}
		})
	}
}
