// sleep.go: serve puts its own project to sleep once no agent of it has been live for sleepAfter: the count, the rule,
// and what an unfinished stop leaves.
package app

import (
	"context"
	"errors"
	"slices"
	"sort"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// The stop is obor stop's own path, run as a detached process (Options.Sleep), because it ends this serve and still has
// the marker to write. It pauses serve, reads again that nothing is live or open (wire.ProjectStatus.Awake and the
// terminal's panes) and refuses otherwise.
//
// A pane labelled and placed as an agent's that runs a program with no kind reported (an agent at its trust dialog) is
// live; at its shell it is not (Options.Live). Only time without an agent is counted. Open work does not end the count, it holds the stop: a nightly run every night
// would else start the count again every day. Time that no read covers (no terminal, a failed read of a pane's processes,
// a restore, a config that does not load, serve down) is no time without an agent: the count's start moves on by it, and past sleepBlind the count starts
// again, because an agent may have come and gone unseen.

const ruleSleep = "sleep"

const (
	sleepAfter = 24 * time.Hour   // no agent for this long: the project goes to sleep
	sleepBlind = 10 * time.Minute // unread time past this starts the count again
	sleepRetry = 10 * time.Minute // a refused stop is tried again after this
	sleepRead  = time.Minute      // how often the count reads the panes' processes and is recorded
)

// sleepState is the count of p's time without an agent and the stop it started. The merge loop's goroutine only, but
// tried and stopping (under mu).
type sleepState struct {
	count  project.NoAgent // zero: an agent was live at the last read
	loaded bool            // the record of the serve before was read
	blind  bool            // a pass since count.Seen could not tell: none of the time since then counts
	read   time.Time       // when the panes' processes were last read
	tried  time.Time       // when the last stop was refused
	// stopping: the stop this serve started runs.
	stopping bool
}

// sleepRule counts the time without an agent on every connected pass, and stops the project (Options.Sleep) once it
// lasted sleepAfter, no work is open and a fresh read of the terminal shows no agent. While quiet hours hold the
// owner's note the stop waits, because the note is sent once, by the stop. A refusal is one log line and a try
// sleepRetry later, never a failed action.
func sleepRule(ctx context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	if a.opt.Sleep == nil || a.opt.Live == nil {
		return 0, action{}, false
	}
	cfg := cfgOf(fx)
	if cfg == nil { // a project that does not merge has no Loop
		cfg = a.servedCfg()
	}
	if !a.countNoAgent(ctx, p, cfg, now) || now.Sub(p.sleep.count.Since) < sleepAfter {
		return 0, action{}, false
	}
	a.mu.Lock()
	ps := p.paused(now)
	held := p.sleep.stopping || now.Sub(p.sleep.tried) < sleepRetry || a.awake(p, cfg, now) != "" || ps != nil && ps.Why == wire.StopPause // obor stop by hand runs
	a.mu.Unlock()
	if held || a.quietHolds(p, now) {
		return 0, action{}, false
	}
	snap, err := a.panes.Snapshot(ctx)
	if err != nil || liveAgent(p, cfg, snap.Panes) != "" {
		return 0, action{}, false
	}
	if live, err := a.liveProgram(ctx, cfg, snap.Panes); err != nil || live != "" {
		return 0, action{}, false
	}
	return p.sleep.count.Since.Unix(), action{call: func(ctx context.Context) error {
		a.startSleep(ctx, p)
		return nil
	}}, true
}

// countNoAgent brings p's count to now and records it, at most once every sleepRead: true when it did. An agent the
// observed panes show ends the count on any pass; that no pane runs one unseen needs the panes' processes
// (Options.Live), read then.
func (a *App) countNoAgent(ctx context.Context, p *proj, cfg *config.Config, now time.Time) bool {
	s := &p.sleep
	if !s.loaded {
		rec, err := project.ReadNoAgent(p.root)
		if err != nil {
			a.logf("%s: the time without an agent is not read (%v): it starts again", p.name, err)
		}
		s.count, s.loaded, s.blind = rec, true, true // nothing was read since the record's last read
	}
	a.mu.Lock()
	panes, blind := a.panesSeen(), cfg == nil || a.restoring()
	a.mu.Unlock()
	if blind {
		s.blind = true
		return false
	}
	live := liveAgent(p, cfg, panes)
	if live == "" {
		if !s.read.IsZero() && now.Sub(s.read) < sleepRead {
			return false
		}
		s.read = now
		var err error
		if live, err = a.liveProgram(ctx, cfg, panes); err != nil {
			s.blind = true
			return false
		}
	}
	a.mu.Lock()
	unread := a.unread
	a.unread = 0
	a.mu.Unlock()
	if s.blind {
		unread = now.Sub(s.count.Seen)
	}
	s.blind = false
	if live != "" {
		s.count = project.NoAgent{}
		a.sleepSaved(p, project.EndNoAgent(p.root))
		return false
	}
	if s.count.Since.IsZero() || unread < 0 || unread > sleepBlind {
		s.count.Since = now.Round(0) // the wall clock's: the count goes on while the machine sleeps, as no agent runs then
	} else {
		s.count.Since = s.count.Since.Add(unread)
	}
	s.count.Seen = now
	a.sleepSaved(p, project.WriteNoAgent(p.root, s.count))
	return true
}

// liveProgram names a pane among panes that Options.Live says runs an agent of the project ("": none). An error: a
// pane's processes were not read, so nothing is told.
func (a *App) liveProgram(ctx context.Context, cfg *config.Config, panes []port.Pane) (string, error) {
	live, err := a.opt.Live(ctx, cfg, panes)
	if err != nil || len(live) == 0 {
		return "", err
	}
	return "a program in pane " + live[0].ID, nil
}

// sleepSaved logs a failed write of p's count: a restart then starts it again, or goes on from an older record.
func (a *App) sleepSaved(p *proj, err error) {
	if err != nil {
		a.logf("%s: the time without an agent is not recorded: %v", p.name, err)
	}
}

// panesSeen is the panes serve observes, by id (under mu).
func (a *App) panesSeen() []port.Pane {
	panes := make([]port.Pane, 0, len(a.obs))
	for _, o := range a.obs {
		panes = append(panes, o.pane)
	}
	sort.Slice(panes, func(i, j int) bool { return panes[i].ID < panes[j].ID })
	return panes
}

// liveAgent names an agent among panes that is p's ("": none), whatever its status: any agent in the project's group,
// and one in another group whose pane is labelled and placed as an agent of the project.
func liveAgent(p *proj, cfg *config.Config, panes []port.Pane) string {
	i := slices.IndexFunc(panes, func(pane port.Pane) bool {
		return pane.Agent != "" && (pane.Group == p.name || project.AgentPane(cfg, pane.Label, pane.Cwd))
	})
	switch {
	case i < 0:
		return ""
	case panes[i].Label == "":
		return "agent " + panes[i].Agent + " in pane " + panes[i].ID
	}
	return "agent " + panes[i].Label + " in pane " + panes[i].ID
}

// awake is what keeps p from going to sleep now ("": nothing), an agent the observed panes show or open work (under mu,
// so no pane's processes are read: the rule and the stop read those themselves). A wait on the
// owner, a watch, an undelivered line, and a needs-you about a line or the disk keep nothing awake.
func (a *App) awake(p *proj, cfg *config.Config, now time.Time) string {
	switch {
	case !a.connected:
		return "the terminal is not connected"
	case cfg == nil:
		return "the config does not load"
	case a.restoring():
		return "a restore of the panes"
	}
	if agent := liveAgent(p, cfg, a.panesSeen()); agent != "" {
		return agent
	}
	for _, task := range p.loopTasks() {
		mt := p.folded.loop[task]
		if !states[mt.state].ended {
			return openTaskText(mt)
		}
		if mt.state == stMerged && mt.after < len(afterSteps) && !mt.needs.held() {
			return task + " after-merge steps pending"
		}
	}
	if id := p.folded.rv.Cycle().Open(); id != "" {
		return id + " open"
	}
	if why := p.reviewIdleText(); why != "" {
		return why
	}
	if p.verifyDue {
		return "a review's verify pending"
	}
	for agent := range p.out.Briefs() {
		return agent + " holds a brief"
	}
	if holds, cut := a.restartHolds(p, now); len(holds)+len(cut) > 0 {
		return append(holds, cut...)[0]
	}
	if !p.restarting.IsZero() {
		return "a restart on a new obor binary"
	}
	// The disk's needs-you holds the nightly and is no open work, so a nightly it holds is none either.
	if p.merging && len(p.folded.active[event.DiskTask]) == 0 && nightlyStep(p.night, cfg.NightlyAt(), now) != "" {
		return "the nightly check is due"
	}
	return ""
}

// quietHolds: quiet hours would hold the owner's note of the stop now.
func (a *App) quietHolds(p *proj, now time.Time) bool {
	if a.opt.Settings == nil {
		return false
	}
	name, ok := settingsName(p)
	if !ok {
		return false
	}
	outcome, _ := settings.Decide(a.settingsNow(), name, osnotify.KindNeedsYou, now, false)
	return outcome == settings.OutcomeHeld
}

// startSleep starts the stop beside the pass. A stop that succeeds ends this serve, so one that returns while serve
// runs was refused or cut.
func (a *App) startSleep(ctx context.Context, p *proj) {
	a.mu.Lock()
	p.sleep.stopping = true
	a.mu.Unlock()
	a.effects.Add(1)
	go func() {
		defer a.effects.Done()
		err := a.opt.Sleep(ctx)
		if ctx.Err() != nil {
			return // serve ends, by this stop or not: the stop goes on without it
		}
		if err == nil {
			err = errors.New("the stop ended and serve still runs")
		}
		a.logf("%s: %s, not put to sleep: %v (again in %s)", p.name, project.NoAgentWhy, err, sleepRetry)
		a.undoStopping(p)
		a.mu.Lock()
		p.sleep.stopping, p.sleep.tried = false, a.opt.Now()
		a.mu.Unlock()
		a.wake()
	}()
}

// undoStopping settles a stop serve started that did not end (project.StoppingFile), at serve's start and once a stop
// it started returns: its pause ends, the one it replaced is restored while it holds, and the project is awake. A stop
// that still runs finds its file gone and refuses.
func (a *App) undoStopping(p *proj) {
	m, ok, err := project.ReadStopping(p.root)
	if err == nil && !ok {
		return
	}
	if err == nil {
		a.mu.Lock()
		ps := p.paused(a.opt.Now())
		a.mu.Unlock()
		if ps != nil && ps.Why == wire.StopPause {
			_, err = a.pauseCall(*wire.EndStopPause(wire.Envelope{Root: p.root}, m, a.opt.Now()))
		}
	}
	if err == nil {
		err = project.DropStopping(p.root)
	}
	if err != nil {
		a.logf("%s: an unfinished stop is not undone: %v", p.name, err)
		return
	}
	a.logf("%s: an unfinished stop (%s) is undone: the project is awake", p.name, m.Why)
}
