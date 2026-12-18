package plugins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"time"

	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
	"obor/internal/sysproc"
)

// The supervisor's times.
const (
	pollEvery    = time.Second      // how often the list and the settings files are read
	lockRetry    = 30 * time.Second // how often an obor web that runs no plugins looks whether the lock is free
	urlEvery     = 30 * time.Second // how often the address for other devices is asked while a plugin is enabled
	urlWait      = 10 * time.Second // how long the first start waits for that address
	stopGrace    = 5 * time.Second  // a group's time from TERM to KILL
	backoffMax   = 60 * time.Second // the longest wait before a restart, and the wait while failing
	stableAfter  = 30 * time.Second // a run this long sets the backoff back
	failingAfter = 5                // this many exits in a row with no such run is the state failing
	membersFirst = 2 * time.Second  // a run's group is first recorded this long after its start
	membersEvery = 30 * time.Second // and then this often
	lineEvery    = 5 * time.Second  // how often a running plugin's last output line is recorded
)

// Supervisor runs the plugins of the list: one process group each, started, stopped and restarted as the list, the
// settings files and the address for other devices change. One runs per machine, the one that holds the lock file. One
// goroutine (Run) decides everything; the others only wait for a process or the address and report to it.
type Supervisor struct {
	Env     project.Env
	Shim    string    // the kit's bin/obor: OBOR_BIN
	Version string    // this obor's version
	Out     io.Writer // obor web's own output
	// WebURL is obor web's address for other devices, "" for none; ok false when that is not known, and the last
	// known address stays. nil: there is never one.
	WebURL func(context.Context) (url string, ok bool)
	// Checkout counts the files in dir, a git plugin's checkout, that are not as commit has them. A git plugin starts
	// only when there is none: without Checkout none starts.
	Checkout func(ctx context.Context, dir, commit string) (changed int, err error)
	// Notify shows the owner a note: an osnotify.UnavailableError when nothing showed, any other error when it may have.
	// Withdraw takes the one shown under key away. nil: no notes.
	Notify   func(context.Context, osnotify.Note) error
	Withdraw func(ctx context.Context, key string) error

	// A test replaces these; Run sets the ones left out.
	launch    func(startSpec, io.Writer, time.Duration) (*process, error)
	processes func(context.Context) ([]sysproc.Process, error)
	grace     time.Duration

	lock     *project.Lock // held while this supervisor runs the plugins
	lockAt   time.Time     // the next try for the lock
	units    map[string]*unit
	exits    chan exited
	listRead bool              // the list has loaded once: units is what it holds
	said     map[string]string // the last line said per subject

	saved   State  // what state.json holds
	rev     string // and its revision
	path    string // the PATH at Run's start, recorded in state.json
	url     string // the last known address for other devices
	urls    chan webURL
	asking  bool
	asked   time.Time // the first question
	askAt   time.Time // the next question
	answers int

	noted    map[string]string // the state each plugin's note tells of, by name
	told     chan func()       // what follows a note that was sent or withdrawn
	telling  bool
	settings settings.Settings // the last that loaded
}

// unit is one plugin as the supervisor runs it.
type unit struct {
	entry   Entry
	key     string // what a change of restarts the plugin
	removed bool   // it is in the list no more, with no removal asked for
	log     *pluginLog
	st      PluginState

	proc      *process // nil while nothing runs
	stopping  bool     // proc was told to end
	values    Values   // the settings proc was started with
	url       string   // the address proc was started with
	startedAt time.Time
	startAt   time.Time // the next start, or the next try to remove it; zero for none
	delay     time.Duration
	exits     int       // in a row, with no stable run between them
	membersAt time.Time // the next look at proc's group
	lineAt    time.Time // the next look at its output
	noteAt    time.Time // the next try of its note
}

type exited struct {
	u *unit
	e Exit
}

type webURL struct {
	url string
	ok  bool
}

// Run runs the plugins until ctx ends, and returns once they are stopped. With no plugin in the list it reads the list
// and does nothing else.
func (s *Supervisor) Run(ctx context.Context) {
	if s.launch == nil {
		s.launch = launch
	}
	if s.processes == nil {
		s.processes = sysproc.Processes
	}
	if s.grace == 0 {
		s.grace = stopGrace
	}
	s.units, s.said = map[string]*unit{}, map[string]string{}
	s.exits, s.urls = make(chan exited), make(chan webURL, 1)
	s.noted, s.told = map[string]string{}, make(chan func())
	s.path = s.Env.Get("PATH")
	if s.Shim == "" {
		s.say("shim", "the kit's bin/obor is not known: no plugin runs")
		return
	}
	for ctx.Err() == nil {
		if s.holds(ctx) {
			s.reconcile()
			s.askURL(ctx)
			s.advance(ctx)
			s.notes(ctx)
			s.save()
		}
		wake := time.NewTimer(time.Until(s.nextWake()))
		select {
		case <-ctx.Done():
		case x := <-s.exits:
			s.ended(x.u, x.e)
		case a := <-s.urls:
			s.asking = false
			s.answers++
			if a.ok {
				s.url = a.url
			}
		case done := <-s.told:
			s.telling = false
			done()
		case <-wake.C:
		}
		wake.Stop()
	}
	s.shutdown()
}

// holds reports whether this supervisor runs the plugins. It takes the lock once there is a plugin to run or a record of
// one that ran, and first ends what an obor web that died left running.
func (s *Supervisor) holds(ctx context.Context) bool {
	if s.lock != nil {
		return true
	}
	if time.Now().Before(s.lockAt) {
		return false
	}
	list, err := LoadList(s.Env)
	if err != nil {
		s.say("list", "%v", err)
	}
	path, perr := StatePath(s.Env)
	if perr != nil {
		s.say("list", "%v", perr)
		return false
	}
	rev, err := currentRev(path)
	if len(list.Plugins) == 0 && err == nil && rev == AbsentRev {
		return false
	}
	lockPath, err := SupervisorLockPath(s.Env)
	if err == nil {
		var dir string
		if dir, err = PluginsDir(s.Env); err == nil {
			err = ensurePrivateDir(dir)
		}
	}
	if err != nil {
		s.say("lock", "%v", err)
		return false
	}
	lock := project.NewLock(lockPath)
	got, err := lock.Try()
	switch {
	case err != nil:
		s.lockAt = time.Now().Add(lockRetry)
		s.say("lock", "cannot lock %s: %v", lockPath, err)
		return false
	case !got:
		s.lockAt = time.Now().Add(lockRetry)
		s.say("lock", "another obor web runs them (pid %s)", lock.Holder())
		return false
	}
	if err := s.takeOver(ctx); err != nil {
		_ = lock.Unlock()
		s.say("lock", "cannot tell what an earlier obor web left running: %v", err)
		return false
	}
	s.lock = lock
	s.quiet("lock")
	return true
}

// takeOver ends the process groups state.json records that still run, and reads the last known address and which notes
// the owner has.
func (s *Supervisor) takeOver(ctx context.Context) error {
	st, rev, err := ReadState(s.Env)
	if err != nil {
		// Nothing in it can be trusted to name a process. The next save replaces it.
		s.say("state", "%v", err)
		st = State{}
	}
	recorded := false
	for _, p := range st.Plugins {
		recorded = recorded || p.PGID > 0
	}
	if recorded {
		running, err := s.processes(ctx)
		if err != nil {
			return err
		}
		var wg sync.WaitGroup
		for name, p := range st.Plugins {
			if ownGroup(p, running) {
				s.say("left "+name, "%s: ending pid %d, left by an obor web that died", name, p.PGID)
				wg.Go(func() { _ = endGroup(p.PGID, s.grace) })
			}
		}
		wg.Wait()
	}
	s.saved, s.rev, s.url = st, rev, st.WebURL
	maps.Copy(s.noted, st.Noted)
	return nil
}

// reconcile reads the list and the settings files and restarts, starts or stops what changed. A list that does not load
// changes nothing.
func (s *Supervisor) reconcile() {
	list, err := LoadList(s.Env)
	if err != nil {
		s.say("list", "%v", err)
		return
	}
	s.quiet("list")
	s.listRead = true
	listed := map[string]bool{}
	for _, e := range list.Plugins {
		listed[e.Name] = true
		u := s.units[e.Name]
		if u == nil {
			u = &unit{log: s.logOf(e.Name)}
			s.units[e.Name] = u
		}
		if key := s.keyOf(e); key != u.key || u.removed {
			u.entry, u.key, u.removed = e, key, false
			s.changed(u)
		}
	}
	for name, u := range s.units {
		if !listed[name] && !u.removed {
			u.removed = true
			s.changed(u)
		}
	}
}

// keyOf is what e's process depends on: a change of it restarts the plugin.
func (s *Supervisor) keyOf(e Entry) string {
	rev := "no path"
	if path, err := SettingsPath(s.Env, e.Name); err == nil {
		if rev, err = currentRev(path); err != nil {
			rev = err.Error()
		}
	}
	return fmt.Sprintf("%t %t %t %q %q %s %d %s", e.Removing, e.Enabled, e.Linked, e.Source, e.Path, e.Commit, e.Restarts, rev)
}

func (s *Supervisor) logOf(name string) *pluginLog {
	path, _ := LogPath(s.Env, name) // the list's names are valid
	prev, _ := LogPrevPath(s.Env, name)
	return &pluginLog{path: path, prev: prev, max: maxLog}
}

// changed applies a change to u: what runs is stopped first, and the backoff and the counts start over.
func (s *Supervisor) changed(u *unit) {
	u.delay, u.exits, u.startAt = 0, 0, time.Time{}
	u.st.Restarts, u.st.LastExit, u.st.LastLine = 0, nil, ""
	if u.proc != nil {
		s.stop(u)
		return
	}
	s.settle(u)
}

// stop tells u's process group to end; ended takes it from there.
func (s *Supervisor) stop(u *unit) {
	if u.stopping {
		return
	}
	u.stopping = true
	u.st.State, u.st.Reason = StateStopping, ""
	u.log.say("stopping pid %d", u.proc.pid)
	u.proc.stop()
}

// wanted reports whether the list wants u to run.
func (u *unit) wanted() bool { return u.entry.Enabled && !u.entry.Removing && !u.removed }

// settle puts u, which runs nothing, where the list wants it: gone, disabled, or removed or started at the next advance.
func (s *Supervisor) settle(u *unit) {
	if u.removed {
		u.log.close()
		delete(s.units, u.entry.Name)
		return
	}
	if u.entry.Removing {
		u.startAt = time.Now()
		u.st = PluginState{State: StateStopping}
		return
	}
	if !u.entry.Enabled {
		u.log.close()
		u.st = PluginState{State: StateDisabled}
		return
	}
	u.startAt = time.Now()
	u.st = PluginState{State: StateRestarting}
}

// askURL asks for the address for other devices, at its interval and while a plugin is enabled. The question can take
// seconds, so its answer comes back through s.urls.
func (s *Supervisor) askURL(ctx context.Context) {
	enabled := false
	for _, u := range s.units {
		enabled = enabled || u.wanted()
	}
	now := time.Now()
	if s.WebURL == nil || !enabled || s.asking || now.Before(s.askAt) {
		return
	}
	if s.asked.IsZero() {
		s.asked = now
	}
	s.asking, s.askAt = true, now.Add(urlEvery)
	go func() {
		url, ok := s.WebURL(ctx)
		select {
		case s.urls <- webURL{url, ok}:
		case <-ctx.Done():
		}
	}()
}

// urlReady reports whether a plugin may start: the address has been asked once, or the answer takes too long. A start
// before the answer would be followed by a restart.
func (s *Supervisor) urlReady() bool {
	return s.WebURL == nil || s.answers > 0 || (!s.asked.IsZero() && time.Since(s.asked) >= urlWait)
}

// advance does what is due: starts, removals, a run that has become stable, a changed address, and a running plugin's
// group and last output line.
func (s *Supervisor) advance(ctx context.Context) {
	now := time.Now()
	for _, u := range s.units {
		if u.proc == nil && u.entry.Removing {
			if !now.Before(u.startAt) {
				s.remove(u)
			}
			continue
		}
		if u.proc == nil {
			if !u.startAt.IsZero() && !now.Before(u.startAt) && s.urlReady() {
				s.start(ctx, u)
			}
			continue
		}
		if u.stopping {
			continue
		}
		if u.url != s.url {
			u.log.say("the address for other devices changed")
			s.changed(u)
			continue
		}
		if u.exits > 0 && now.Sub(u.startedAt) >= stableAfter {
			u.exits, u.delay = 0, 0
			u.st.State = StateRunning
		}
		if !now.Before(u.membersAt) {
			u.membersAt = now.Add(membersEvery)
			s.recordGroup(ctx, u)
		}
		if !now.Before(u.lineAt) {
			u.lineAt = now.Add(lineEvery)
			u.readLine(false)
		}
	}
}

// remove deletes the files and the entry of u, whose process group has ended. What cannot be deleted is tried again.
func (s *Supervisor) remove(u *unit) {
	u.log.close()
	name := u.entry.Name
	if err := finishRemoval(s.Env, name); err != nil {
		s.say("remove "+name, "%s: not removed yet: %v", name, err)
		u.startAt = time.Now().Add(removeRetry)
		return
	}
	s.quiet("remove " + name)
	delete(s.units, name)
}

// readLine records the plugin's last output line, its secrets taken out.
func (u *unit) readLine(ended bool) {
	if line := u.log.lastLine(ended); line != "" {
		u.st.LastLine = bounded(withoutSecrets(line, u.values), maxLastLineLen)
	}
}

// start checks u and starts it, or records why not. A start the system refused and a checkout that is not its commit
// are tried again; any other failed check waits for a change.
func (s *Supervisor) start(ctx context.Context, u *unit) {
	u.startAt = time.Time{}
	h := host{env: s.Env, goos: runtime.GOOS, version: s.Version, shim: s.Shim, webURL: s.url,
		path: pathLookup{value: s.path, recorded: true}, checkout: s.Checkout}
	state, reason, err := h.pinned(ctx, u.entry)
	if ctx.Err() != nil { // obor web ends: the check was cut off and says nothing
		return
	}
	if state != "" {
		if next := (PluginState{State: state, Reason: bounded(reason, maxReasonLen)}); !reflect.DeepEqual(u.st, next) {
			u.st = next
			u.log.say("not started: %s", reason)
			if err != nil {
				u.log.say("%s", Clean(err.Error()))
			}
		}
		u.startAt = time.Now().Add(backoffMax)
		return
	}
	spec, state, reason := h.check(u.entry)
	if state != "" {
		u.st = PluginState{State: state, Reason: bounded(reason, maxReasonLen)}
		return
	}
	var p *process
	err = h.prepare(u.entry.Name, spec.values)
	if err == nil {
		p, err = s.launch(spec, u.log, s.grace)
	}
	now := time.Now()
	if err != nil {
		u.startAt = now.Add(backoffMax)
		u.st = PluginState{State: StateCannotStart, Reason: bounded(StartErrorReason(err), maxReasonLen)}
		return
	}
	u.proc, u.stopping, u.values, u.url = p, false, spec.values, s.url
	u.startedAt, u.membersAt, u.lineAt = now, now.Add(membersFirst), now.Add(lineEvery)
	if u.st.LastExit != nil {
		u.st.Restarts++
	}
	if u.st.State != StateFailing { // failing lasts until a run does
		u.st.State = StateRunning
	}
	u.st.PID, u.st.PGID, u.st.PIDStart = p.pid, p.pid, ""
	u.st.Since, u.st.NextStart, u.st.Reason = now, time.Time{}, ""
	s.recordGroup(ctx, u)
	u.log.say("started pid %d", p.pid)
	if !u.entry.Linked {
		if err := dropOldCode(s.Env, u.entry); err != nil {
			s.say("code "+u.entry.Name, "%s: its old code is not deleted: %v", u.entry.Name, err)
		}
	}
	go func() { s.exits <- exited{u, <-p.done} }()
}

// recordGroup records the processes of u's group with their start times: what the next obor web knows them by, should
// this one die.
func (s *Supervisor) recordGroup(ctx context.Context, u *unit) {
	running, err := s.processes(ctx)
	if err != nil {
		s.say("processes", "cannot read the running processes: %v", err)
		return
	}
	s.quiet("processes")
	for _, r := range running {
		if r.PID == u.proc.pid && r.PGID == u.proc.pid {
			u.st.PIDStart = r.Start
		}
	}
	u.st.Members = groupMembers(u.proc.pid, running)
}

// ended records that u's process group has ended and plans what comes next: what the list wants after a stop, a restart
// after the backoff otherwise.
func (s *Supervisor) ended(u *unit, e Exit) {
	now := time.Now()
	u.proc = nil
	u.st.PID, u.st.PGID, u.st.PIDStart, u.st.Members, u.st.Since = 0, 0, "", nil, time.Time{}
	if u.stopping {
		u.stopping = false
		u.log.say("stopped")
		s.settle(u)
		return
	}
	u.readLine(true)
	if now.Sub(u.startedAt) >= stableAfter {
		u.exits, u.delay = 0, 0
	} else {
		u.exits++
	}
	u.delay = min(max(2*u.delay, time.Second), backoffMax)
	u.st.State = StateRestarting
	if u.exits >= failingAfter {
		u.st.State, u.delay = StateFailing, backoffMax
	}
	u.startAt = now.Add(u.delay)
	e.At = now
	u.st.LastExit, u.st.NextStart = &e, u.startAt
	ending := "exited " + strconv.Itoa(e.Code)
	if e.Signal != "" {
		ending = "ended by " + e.Signal
	}
	u.log.say("%s, next start in %d s", ending, u.delay/time.Second)
}

// nextWake is when the loop has something to do next: the poll, or an earlier start or stable run.
func (s *Supervisor) nextWake() time.Time {
	wake := time.Now().Add(pollEvery)
	sooner := func(t time.Time) {
		if t.Before(wake) {
			wake = t
		}
	}
	for _, u := range s.units {
		switch {
		case u.proc == nil && !u.startAt.IsZero() && s.urlReady():
			sooner(u.startAt)
		case u.proc != nil && !u.stopping && u.exits > 0:
			sooner(u.startedAt.Add(stableAfter))
		}
	}
	return wake
}

// shutdown stops every plugin at once, waits until all have ended, and leaves a state with no process in it.
func (s *Supervisor) shutdown() {
	if s.lock == nil {
		return
	}
	running := 0
	for _, u := range s.units {
		if u.proc != nil {
			running++
			s.stop(u)
		}
	}
	if running > 0 {
		s.save()
	}
	for ; running > 0; running-- {
		x := <-s.exits
		s.ended(x.u, x.e)
	}
	for _, u := range s.units {
		u.log.close()
		if u.st.State == StateRestarting {
			u.st = PluginState{State: StateRestarting} // the next obor web starts it
		}
		u.st.NextStart = time.Time{}
	}
	s.save()
	_ = s.lock.Unlock()
	s.lock = nil
}

// save writes state.json when it would change. A write that fails is said and tried again at the next wake; it stops no
// plugin.
func (s *Supervisor) save() {
	next := State{Plugins: map[string]PluginState{}, WebURL: s.url, Path: s.path}
	for name, u := range s.units {
		next.Plugins[name] = u.st
	}
	if len(s.noted) > 0 {
		next.Noted = maps.Clone(s.noted)
	}
	if s.rev != "" && reflect.DeepEqual(next, State{Plugins: s.saved.Plugins, WebURL: s.saved.WebURL, Path: s.saved.Path, Noted: s.saved.Noted}) {
		return
	}
	rev, err := SaveState(s.Env, s.rev, next)
	if errors.Is(err, ErrConflict) { // this supervisor is the file's one writer: whatever is there is replaced
		var path string
		if path, err = StatePath(s.Env); err == nil {
			if rev, err = currentRev(path); err == nil {
				rev, err = SaveState(s.Env, rev, next)
			}
		}
	}
	if err != nil {
		s.say("state", "%v", err)
		return
	}
	s.saved, s.rev = next, rev
	s.quiet("state")
}

// say writes one line to obor web's output, once while it stays the same line for subject.
func (s *Supervisor) say(subject, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if s.said[subject] == line {
		return
	}
	s.said[subject] = line
	fmt.Fprintf(s.Out, "obor web: plugins: %s\n", line)
}

// quiet forgets subject's line, so the same trouble is said again when it comes back.
func (s *Supervisor) quiet(subject string) { delete(s.said, subject) }
