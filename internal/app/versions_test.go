package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
)

// The versions of the tools obor drives. The pass reads them every versionsEvery and records a change as fact
// version; serve sends no lead line. On the rule harness (a lead, a clock the test moves): no process, no socket,
// no sleep.

// versionRig is the rule harness with a scripted reader: the map the test changes, each call counted.
type versionRig struct {
	*harness
	fx    *Loop
	read  map[string]string
	calls int
}

func newVersionRig(t *testing.T) *versionRig {
	t.Helper()
	v := &versionRig{harness: ruleHarness(t), read: map[string]string{}}
	v.fx = &Loop{Versions: func(context.Context) map[string]string {
		v.calls++
		return v.read
	}}
	v.a.mu.Lock()
	ver := v.a.termVer
	v.a.mu.Unlock()
	if ver != "" {
		t.Fatalf("precondition: the harness's terminal names version %q, want none", ver)
	}
	return v
}

// tick moves the clock by d and runs one versionTick.
func (v *versionRig) tick(d time.Duration) {
	v.clock.add(d)
	v.a.versionTick(context.Background(), v.proj(), v.fx)
}

// facts is the log's version facts, in order: each "<what> <version> <was>".
func (v *versionRig) facts() []string {
	v.t.Helper()
	var out []string
	for _, r := range readLog(v.t, v.root) {
		if r.Task != event.VersionTask {
			continue
		}
		var d event.Version
		if r.Kind != event.KindFact || r.Step != event.StepVersion || json.Unmarshal(r.Data, &d) != nil {
			v.t.Fatalf("a record of task version that is no version fact: %+v", r)
		}
		out = append(out, strings.TrimSpace(d.What+" "+d.Version+" <- "+d.Was))
	}
	return out
}

// want fails unless the log's version facts are exactly these.
func (v *versionRig) want(when string, facts ...string) {
	v.t.Helper()
	if got := v.facts(); strings.Join(got, "\n") != strings.Join(facts, "\n") {
		v.t.Fatalf("%s: version facts %q, want %q", when, got, facts)
	}
}

// seq is the seq of what's folded version fact.
func (v *versionRig) seq(what string) int64 {
	v.a.mu.Lock()
	defer v.a.mu.Unlock()
	return v.proj().folded.versions[what].seq
}

// terminal sets what serve knows of the terminal, as a snapshot does.
func (v *versionRig) terminal(ver string, connected bool) {
	v.a.mu.Lock()
	v.a.termVer, v.a.connected = ver, connected
	v.a.mu.Unlock()
}

const (
	claude322 = "2.1.322 (Claude Code)"
	claude400 = "2.1.400 (Claude Code)"
)

// A first sighting is a fact with no was; the same reading again is no fact; a read is made only once versionsEvery
// has passed; a changed reading is a fact naming the old line.
func TestVersionTickRecordsAChange(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	v.read = map[string]string{"claude": claude322}

	v.tick(0)
	v.want("the first read", "claude "+claude322+" <-")
	if v.calls != 1 {
		t.Fatalf("the first pass read %d times, want 1", v.calls)
	}

	v.tick(versionsEvery - time.Second)
	if v.calls != 1 {
		t.Errorf("not due: the reader was called %d times, want still 1", v.calls)
	}
	v.tick(time.Second)
	if v.calls != 2 {
		t.Fatalf("due again: the reader was called %d times, want 2", v.calls)
	}
	v.want("the same reading", "claude "+claude322+" <-")

	v.read = map[string]string{"claude": claude400}
	v.tick(versionsEvery)
	v.want("a changed reading", "claude "+claude322+" <-", "claude "+claude400+" <- "+claude322)
}

// A version change records its fact and sends the lead no line, also after the rule pass.
func TestVersionChangeSendsNoLine(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	v.read = map[string]string{"claude": claude322}
	v.tick(0)
	v.read = map[string]string{"claude": claude400}
	v.tick(versionsEvery)
	v.want("the change", "claude "+claude322+" <-", "claude "+claude400+" <- "+claude322)

	v.a.rulePass(context.Background(), rules, v.fx)
	for _, r := range readLog(t, v.root) {
		if r.Task != event.MsgTask || r.Step != event.StepMessage || r.Kind != event.KindFact {
			continue
		}
		var m event.Message
		if json.Unmarshal(r.Data, &m) != nil {
			t.Fatalf("a message record that does not decode: %+v", r)
		}
		if m.Of.Kind == "version.changed" || strings.Contains(m.Line, "changed version") {
			t.Errorf("a version change sent a line: %+v", m)
		}
	}
}

// A tool that was not read has no version: no fact while it is gone, and none when the old line is back.
func TestVersionNotReadIsNoChange(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	v.read = map[string]string{"claude": claude322}
	v.tick(0)
	v.want("precondition: the first read", "claude "+claude322+" <-")

	for _, gone := range []map[string]string{{}, nil, {"claude": ""}} {
		v.read = gone
		v.tick(versionsEvery)
	}
	if v.calls != 4 {
		t.Fatalf("the reader was called %d times, want 4", v.calls)
	}
	v.want("the CLI gone", "claude "+claude322+" <-")
	v.read = map[string]string{"claude": claude322}
	v.tick(versionsEvery)
	if v.calls != 5 {
		t.Fatalf("the reader was called %d times, want 5", v.calls)
	}
	v.want("the old line again", "claude "+claude322+" <-")
}

// The terminal's version is the last snapshot's while serve is connected: a first sighting, then a change; not
// connected, nothing is read of it.
func TestVersionOfTheTerminal(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	v.terminal("0.9.5", false)
	v.tick(0)
	v.want("not connected")
	if v.calls != 1 {
		t.Fatalf("precondition: the read ran %d times, want 1", v.calls)
	}

	v.terminal("0.9.5", true)
	v.tick(versionsEvery)
	v.want("connected", "herdr 0.9.5 <-")

	v.terminal("0.9.6", false)
	v.tick(versionsEvery)
	v.want("a new version, not connected", "herdr 0.9.5 <-")

	v.terminal("0.9.6", true)
	v.tick(versionsEvery)
	v.want("a new version", "herdr 0.9.5 <-", "herdr 0.9.6 <- 0.9.5")
	if v.read[v.proj().terminal] != "" {
		t.Errorf("the tick wrote the terminal into the reader's map: %v", v.read)
	}
}

// A replay rebuilds the newest version per tool, and the same version after a restart records no fact.
func TestVersionReplay(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	v.fact(event.VersionTask, event.StepVersion, event.Version{What: "claude", Version: claude322})
	v.fact(event.VersionTask, event.StepVersion, event.Version{What: "claude", Version: claude400, Was: claude322})
	v.fact(event.VersionTask, event.StepVersion, event.Version{Version: "9"})  // no tool: folds to nothing
	v.fact(event.VersionTask, event.StepVersion, event.Version{What: "codex"}) // no version: folds to nothing
	seq := v.seq("claude")

	reloadRig(t, v.harness)
	v.a.mu.Lock()
	got := v.proj().folded.versions
	v.a.mu.Unlock()
	if len(got) != 1 || got["claude"] != (versionAt{event.Version{What: "claude", Version: claude400, Was: claude322}, seq}) {
		t.Fatalf("replayed versions %+v, want claude's newest alone (seq %d)", got, seq)
	}
	v.read = map[string]string{"claude": claude400}
	v.tick(0) // a loaded project reads on its first pass
	if v.calls != 1 {
		t.Fatalf("the first pass after a load read %d times, want 1", v.calls)
	}
	if n := len(v.facts()); n != 4 {
		t.Errorf("the same version after a restart recorded a fact: %d version facts, want 4", n)
	}
}

// Two tools change in one read: two facts in name order.
func TestVersionTwoChanges(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	v.read = map[string]string{"codex": "codex-cli 0.167.0", "claude": claude322}
	v.tick(0)
	v.read = map[string]string{"codex": "codex-cli 0.168.0", "claude": claude400}
	v.tick(versionsEvery)
	v.want("two changes", "claude "+claude322+" <-", "codex codex-cli 0.167.0 <-",
		"claude "+claude400+" <- "+claude322, "codex codex-cli 0.168.0 <- codex-cli 0.167.0")
	first, second := v.seq("claude"), v.seq("codex")
	if first == 0 || first >= second {
		t.Fatalf("precondition: claude's fact %d, codex's %d, want name order", first, second)
	}
}

// A refused append leaves no fact and no folded version; the next read records the same difference.
func TestVersionRefusedAppendIsReadAgain(t *testing.T) {
	t.Parallel()
	v := newVersionRig(t)
	p := v.proj()
	refuse := func(err error) {
		p.log.Mu.Lock()
		defer p.log.Mu.Unlock()
		p.log.Refuse = nil
		if err != nil {
			p.log.Refuse = func(event.Record) error { return err }
		}
	}
	v.read = map[string]string{"claude": claude322}
	refuse(errors.New("database or disk is full"))
	v.tick(0)
	v.want("the append refused")
	refuse(nil)
	v.tick(versionsEvery)
	v.want("the next read", "claude "+claude322+" <-")
}
