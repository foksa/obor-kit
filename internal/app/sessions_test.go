package app

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/version"
)

// A Claude start records one session fact with its id and transcript; a second start of the agent a second
// fact, the newest its current one; a repeat of a session records none; a replay folds the same; the store's readers
// (launch, the hooks) read the same facts.
func TestSessionFacts(t *testing.T) {
	t.Parallel()
	h, _ := newIdentHarness(t)
	h.connect()
	if got := h.sessions("pj-l-01"); len(got) != 0 {
		t.Fatalf("precondition: no session recorded, got %q", got)
	}
	now := time.Now().Unix()
	eqs(t, h.session("pj-l-01", "s1", "/t/s1.jsonl", now-60), "SESSION pj-l-01 s1", "reply")
	eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "s1 /t/s1.jsonl", "one fact, id and transcript")
	eqs(t, h.current("pj-l-01"), "s1", "current")

	h.session("pj-l-01", "s2", "/t/s2.jsonl", now)
	eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "s1 /t/s1.jsonl,s2 /t/s2.jsonl", "a second start: a second fact")
	eqs(t, h.current("pj-l-01"), "s2", "current = newest")

	eqs(t, h.session("pj-l-01", "s1", "/t/s1.jsonl", now+60), "SESSION pj-l-01 s1", "a repeat's reply")
	eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "s1 /t/s1.jsonl,s2 /t/s2.jsonl", "a repeat (a resume): no fact")
	eqs(t, h.current("pj-l-01"), "s2", "current unchanged by the repeat")

	ss, err := store.ReadSessionsAt(h.root)
	if err != nil || len(ss) != 2 {
		t.Fatalf("store: %d sessions (%v), want 2", len(ss), err)
	}
	if s, ok := store.FoldSessions(ss).Current("pj-l-01"); !ok || s.ID != "s2" || s.Transcript != "/t/s2.jsonl" || s.Lane != "L-01" ||
		s.Task != "T-1" || s.Pane != "w1:p1" || s.Kind != "claude" || s.Started != now {
		t.Errorf("store's current %+v, want s2 with its fields", s)
	}
	eqs(t, store.TranscriptAt(h.root, "s1"), "/t/s1.jsonl", "transcript by id")

	h.a.closeLog()
	h.a = newTestApp(Options{Root: h.root, Now: h.a.opt.Now, Out: h.a.opt.Out}, h.panes, h.lanes)
	h.connect()
	eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "s1 /t/s1.jsonl,s2 /t/s2.jsonl", "replay: the same facts")
	eqs(t, h.current("pj-l-01"), "s2", "replay: current")
}

// The identity reads the recorded session first: a pane whose herdr session is the record is identified by
// session; one whose herdr session differs is still identified by its label, or its start, as before, and the
// difference is logged once (not adopted).
func TestSessionIdentityCrossCheck(t *testing.T) {
	t.Parallel()
	t.Run("label", func(t *testing.T) {
		t.Parallel()
		h, out := newIdentHarness(t)
		h.connect()
		h.session("pj-l-01", "s1", "", time.Now().Unix())
		h.connect()
		eqs(t, h.where("pj-l-01"), "identified w1:p1 session", "herdr's session is the record")

		h.status("w1:p1", func(p *port.Pane) { p.Session = "s-herdr" })
		eqs(t, h.where("pj-l-01"), "identified w1:p1 label", "a differing herdr session: by label")
		h.status("w1:p1", func(p *port.Pane) { p.Status = "working" })
		const line = "the terminal reports session s-herdr for pj-l-01 at pane w1:p1; its recorded session is s1 (kept)"
		if n := strings.Count(out.String(), line); n != 1 {
			t.Errorf("logged %d times, want once:\n%s", n, out)
		}
		eqs(t, h.current("pj-l-01"), "s1", "not adopted")
	})
	t.Run("start", func(t *testing.T) {
		t.Parallel()
		h, out := newIdentHarness(t)
		h.pane("w1:p1").Label, h.pane("w1:p1").Session = "", "s-herdr"
		h.started("pj-l-01", "w1:p1", "t1", "")
		h.connect()
		h.session("pj-l-01", "s1", "", time.Now().Unix())
		h.connect()
		eqs(t, h.where("pj-l-01"), "identified w1:p1 start", "a differing herdr session: by start")
		if !strings.Contains(out.String(), "the terminal reports session s-herdr for pj-l-01 at pane w1:p1; its recorded session is s1 (kept)") {
			t.Errorf("not logged:\n%s", out)
		}
	})
}

// herdr reports no session for a pane (a trimmed Claude start loads no user hooks, herdr's among them): the agent
// is identified all the same, by its start or by its label, its own session report is recorded and stays its current
// session, and nothing is cross-checked.
func TestSessionIdentityWithoutHerdrSession(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, label, want string }{
		{"by its start", "", "identified w1:p1 start"},
		{"by its label", "pj-l-01", "identified w1:p1 label"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h, out := newIdentHarness(t)
			h.pane("w1:p1").Label, h.pane("w1:p1").Session = c.label, ""
			if c.label == "" {
				h.started("pj-l-01", "w1:p1", "t1", "")
			}
			h.connect()
			if p := h.pane("w1:p1"); p.Session != "" {
				t.Fatalf("precondition: herdr reports no session for the pane, got %q", p.Session)
			}
			eqs(t, h.session("pj-l-01", "s1", "/t/s1.jsonl", time.Now().Unix()), "SESSION pj-l-01 s1", "the agent's own report")
			h.connect()
			eqs(t, h.where("pj-l-01"), c.want, "identified without herdr's session")
			eqs(t, h.current("pj-l-01"), "s1", "the recorded session is its current one")
			h.status("w1:p1", func(p *port.Pane) { p.Status = "working" })
			eqs(t, h.where("pj-l-01"), c.want, "still identified after a pane event")
			if strings.Contains(out.String(), "the terminal reports session") {
				t.Errorf("a cross-check line with no herdr session:\n%s", out)
			}
		})
	}
}

// obor status shows an identified agent's current session: its id, transcript and start.
func TestSessionInStatus(t *testing.T) {
	t.Parallel()
	h, _ := newIdentHarness(t)
	h.connect()
	now := time.Now().Unix()
	h.session("pj-l-01", "s1", "/t/s1.jsonl", now)
	h.connect()
	st := h.a.Status()
	var got *wire.AgentStatus
	for i, a := range st.Project.Agents {
		if a.Pane == "w1:p1" {
			got = &st.Project.Agents[i]
		}
	}
	if got == nil || got.Name != "pj-l-01" {
		t.Fatalf("pj-l-01 not in the status: %+v", st.Project.Agents)
	}
	if got.Session != "s1" || got.Transcript != "/t/s1.jsonl" || got.Started != now {
		t.Errorf("status session %q %q %d, want s1 /t/s1.jsonl %d", got.Session, got.Transcript, got.Started, now)
	}
}

// A session obor named before a start (no transcript yet) is confirmed by its SessionStart hook. The same id
// fills the transcript in, one record for the agent, nothing logged; another id — Claude ran what it was not given —
// wins, one log line, and the pre-record stays in the history.
func TestSessionConfirmation(t *testing.T) {
	t.Parallel()
	// launch is serve's fact for the id obor chose (the launcher's session request before the start).
	launch := func(h *harness, id string, at int64) {
		h.t.Helper()
		if _, err := h.a.sessionCall(*wire.SessionRequest(h.root, store.Session{Agent: "pj-l-01", Kind: "claude", ID: id,
			Pane: "w1:p1", Lane: "L-01", Started: at, Source: "launch"})); err != nil {
			h.t.Fatal(err)
		}
	}
	t.Run("the same id: one record, the hook's transcript", func(t *testing.T) {
		t.Parallel()
		h, out := newIdentHarness(t)
		h.connect()
		now := time.Now().Unix()
		launch(h, "chosen", now)
		eqs(t, h.current("pj-l-01"), "chosen", "precondition: the launch's id is current")

		h.session("pj-l-01", "chosen", "/t/chosen.jsonl", now+1)
		eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "chosen /t/chosen.jsonl", "one record, its transcript filled in")
		eqs(t, h.current("pj-l-01"), "chosen", "the same session")
		if strings.Contains(out.String(), "chosen") {
			t.Errorf("logged a confirmation:\n%s", out)
		}
	})
	t.Run("another id: the hook's wins, one log line", func(t *testing.T) {
		t.Parallel()
		h, out := newIdentHarness(t)
		h.connect()
		now := time.Now().Unix()
		launch(h, "chosen", now)

		h.session("pj-l-01", "ran", "/t/ran.jsonl", now+1)
		eqs(t, h.current("pj-l-01"), "ran", "the session Claude ran")
		eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "chosen ,ran /t/ran.jsonl", "the pre-record kept, the session added")
		const line = "pj: pj-l-01 runs session ran, not chosen (the id obor chose): the reported session is recorded"
		if n := strings.Count(out.String(), line); n != 1 {
			t.Errorf("logged %d times, want once:\n%s", n, out)
		}
	})
	t.Run("replay: the confirmation in its record's place", func(t *testing.T) {
		t.Parallel()
		h, _ := newIdentHarness(t)
		h.connect()
		now := time.Now().Unix()
		launch(h, "chosen", now)
		h.session("pj-l-01", "chosen", "/t/chosen.jsonl", now+1)

		h.a.closeLog()
		h.a = newTestApp(Options{Root: h.root, Now: h.a.opt.Now, Out: h.a.opt.Out}, h.panes, h.lanes)
		h.connect()
		eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "chosen /t/chosen.jsonl", "one record on replay too")
		if ss, err := store.ReadSessionsAt(h.root); err != nil || len(ss) != 1 || ss[0].Transcript != "/t/chosen.jsonl" {
			t.Errorf("store: %+v (%v), want the confirmation alone", ss, err)
		}
	})
}

// The SessionStart hook's scratchpad path is recorded beside the transcript in the session's one record: the
// confirmation fills a launch record in, a later event with another path moves it (same transcript, or with a new
// transcript), an event naming none records none, and a kind that names none records none; the store reads the same.
func TestSessionScratchRecord(t *testing.T) {
	t.Parallel()
	h, out := newIdentHarness(t)
	h.connect()
	now := time.Now().Unix()
	report := func(s store.Session) string {
		t.Helper()
		reply, err := h.a.sessionCall(*wire.SessionRequest(h.root, s))
		if err != nil {
			t.Helper()
			t.Fatalf("session %s: %v", s.ID, err)
		}
		return reply
	}
	records := func() int {
		n := 0
		for _, r := range h.records() {
			if r.Task == store.SessionTask && r.Step == store.StepSession && r.Kind == event.KindFact {
				n++
			}
		}
		return n
	}
	launch := store.Session{Agent: "pj-l-01", Kind: "claude", ID: "chosen", Pane: "w1:p1", Lane: "L-01", Started: now,
		Source: "launch"}
	report(launch)
	const first, second = "/tmp/claude-501/s/100/scratchpad", "/tmp/claude-501/s/200/scratchpad"
	before := records()
	reply := report(store.Session{Agent: "pj-l-01", Kind: "claude", ID: "chosen", Transcript: "/t/chosen.jsonl",
		Scratch: first, Pane: "w1:p1", Lane: "L-01", Started: now + 1, Source: "SessionStart hook"})
	eqs(t, reply, "SESSION pj-l-01 chosen", "the confirmation's reply")
	h.a.mu.Lock()
	all := h.proj().folded.sessions.All()
	h.a.mu.Unlock()
	if len(all) != 1 || all[0].Transcript != "/t/chosen.jsonl" || all[0].Scratch != first || all[0].Started != now+1 {
		t.Fatalf("records after the launch record's confirmation %+v, want one with transcript, scratch and start", all)
	}
	if n := records() - before; n != 1 {
		t.Errorf("the confirmation added %d session facts, want 1", n)
	}
	if strings.Contains(out.String(), "scratch path is moved") {
		t.Errorf("the confirmation logged a move:\n%s", out)
	}

	before = records()
	report(store.Session{Agent: "pj-l-01", Kind: "claude", ID: "chosen", Transcript: "/t/chosen.jsonl", Scratch: second,
		Started: now + 2, Source: "SessionStart hook"})
	h.a.mu.Lock()
	all = h.proj().folded.sessions.All()
	h.a.mu.Unlock()
	if len(all) != 1 || all[0].Transcript != "/t/chosen.jsonl" || all[0].Scratch != second || all[0].Started != now+1 {
		t.Errorf("after moving the scratch path %+v, want one record at the new path, its old start", all)
	}
	if n := records() - before; n != 1 {
		t.Errorf("moving the scratch path added %d session facts, want 1", n)
	}
	line := "pj: pj-l-01's session chosen has scratch " + second + " now, not " + first + ": its scratch path is moved"
	if n := strings.Count(out.String(), line); n != 1 {
		t.Errorf("logged the scratch move %d times, want once:\n%s", n, out)
	}

	before = records()
	report(store.Session{Agent: "pj-l-01", Kind: "claude", ID: "chosen", Transcript: "/t/chosen.jsonl", Started: now + 3})
	if n := records() - before; n != 0 {
		t.Errorf("a report naming no paths added %d session facts, want none", n)
	}
	report(store.Session{Agent: "pj-l-01", Kind: "claude", ID: "chosen", Transcript: "/t/new.jsonl", Started: now + 4})
	if s, ok := store.CurrentAt(h.root, "pj-l-01"); !ok || s.ID != "chosen" || s.Transcript != "/t/new.jsonl" || s.Scratch != second {
		t.Errorf("store's current %+v %v, want chosen at the new transcript with scratch %s kept", s, ok, second)
	}
	// A kind that names no scratch records none.
	h.session("pj-l-01", "no-scratch", "/t/none.jsonl", now+5)
	if s, ok := store.CurrentAt(h.root, "pj-l-01"); !ok || s.ID != "no-scratch" || s.Scratch != "" {
		t.Errorf("a session naming no scratch reads %+v %v, want none", s, ok)
	}
}

// A session restarted before its first brief runs in a new transcript (pi: the first start reports a path it never
// writes, the resumed start a new one for the same id): the restart's report moves the recorded transcript, so the
// brief's readers take the new file (sessionPane: its transcript and kind), as does a replay and the store's
// reader; the session stays one record and the agent's current one, the move logged once.
func TestRestartedSessionReadsItsNewTranscript(t *testing.T) {
	t.Parallel()
	out := &bytes.Buffer{}
	h, _ := seedSched(t, false, func(h *harness) { h.a.opt.Out = out })
	h.a.opt.Kinds = func() agents.Kinds { return agents.WithPlugins([]agents.Kind{ctxKind{}}) }
	reloadProj(t, h)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "2026-11-29T10-00-00_ses-1.jsonl"), filepath.Join(dir, "2026-11-29T10-05-00_ses-1.jsonl")
	start := func(tr string, at int64) {
		t.Helper()
		if _, err := h.a.sessionCall(*wire.SessionRequest(h.root, store.Session{Agent: "pj-l-01", Kind: "ctxprobe",
			ID: "ses-1", Transcript: tr, Pane: "w1:p1", Lane: "L-01", Task: "T-1", Started: at,
			Source: "SessionStart hook"})); err != nil {
			t.Fatal(err)
		}
	}
	pane := port.Pane{ID: "w1:p1"}
	read := func() (transcript, kind string) {
		h.a.mu.Lock()
		defer h.a.mu.Unlock()
		o, kind := h.a.p.sessionPane(pane)
		return o.Transcript, kind
	}

	start(first, 100) // the first start: its file never written
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("precondition: the first start's transcript exists (%v)", err)
	}
	if o, kind := read(); o != first || kind != "ctxprobe" {
		t.Fatalf("precondition: the readers take %q (%s), want the first path, ctxprobe", o, kind)
	}

	// the restart: launch reports the session it resumed (no path), then the resumed session's start its new file
	if err := h.a.Report(h.root, store.Session{Agent: "pj-l-01", Kind: "ctxprobe", ID: "ses-1", Pane: "w1:p1",
		Lane: "L-01", Source: "launch"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	start(second, 200)

	o, kind := read()
	eqs(t, o, second, "the readers' transcript (sessionPane)")
	eqs(t, kind, "ctxprobe", "the kind that reads it")
	eqs(t, strings.Join(h.sessions("pj-l-01"), ","), "ses-1 "+second, "one record, at the new path")
	eqs(t, h.current("pj-l-01"), "ses-1", "the agent's current session")
	line := "pj: pj-l-01's session ses-1 runs in " + second + " now, not " + first + ": its transcript is moved"
	if n := strings.Count(out.String(), line); n != 1 {
		t.Errorf("logged the move %d times, want once:\n%s", n, out)
	}

	reloadProj(t, h) // a replay of the log
	if o, _ := read(); o != second {
		t.Errorf("replay: the readers take %q, want the new path", o)
	}
	if s, ok := store.CurrentAt(h.root, "pj-l-01"); !ok || s.ID != "ses-1" || s.Transcript != second {
		t.Errorf("CurrentAt %+v %v, want ses-1 at the new path", s, ok)
	}
}

// ctxKind is a plugin kind that keeps a transcript: the kind a recorded session names, read as that kind.
type ctxKind struct{ agents.Kind }

func (ctxKind) Name() string      { return "ctxprobe" }
func (ctxKind) Caps() agents.Caps { return agents.Caps{Transcript: true} }

// One session id belongs to one agent: an id that is another agent's current session is refused (nothing
// recorded, both agents in serve's log, the first agent unchanged); a repeat by its owner is one fact; a log holding
// such a duplicate replays with one owner; the registry-failure shape (two starts, one rollout) records the id for
// the agent that reported it first only.
func TestSessionOneOwner(t *testing.T) {
	t.Parallel()
	h, out := newIdentHarness(t)
	h.connect()
	now := time.Now().Unix()
	h.session("pj-a", "x", "/t/x.jsonl", now-60)
	eqs(t, h.current("pj-a"), "x", "precondition: A holds x")

	err := h.refused("pj-b", "x", now)
	has(t, err, "pj-b", "the refusal names the reporter")
	has(t, err, "pj-a", "the refusal names the holder")
	eqs(t, h.current("pj-b"), "", "B has no current session")
	eqs(t, strings.Join(h.sessions("pj-b"), ","), "", "B has no session fact")
	eqs(t, strings.Join(h.sessions("pj-a"), ","), "x /t/x.jsonl", "A unchanged")
	has(t, out.String(), "pj-b's session x refused: it is pj-a's current session", "serve's log names both")

	h.session("pj-a", "x", "/t/x.jsonl", now+60)
	eqs(t, strings.Join(h.sessions("pj-a"), ","), "x /t/x.jsonl", "A reports x twice: one fact")

	t.Run("an id A has moved on from is free", func(t *testing.T) {
		h.session("pj-a", "y", "/t/y.jsonl", now+120)
		eqs(t, h.current("pj-a"), "y", "precondition: A moved on to y")
		eqs(t, h.refused("pj-b", "x", now+180), "", "x is no one's current session: B records it")
		eqs(t, h.current("pj-b"), "x", "B holds x")
	})

	t.Run("replay of a log with a duplicate", func(t *testing.T) {
		t.Parallel()
		h2, _ := newIdentHarness(t)
		h2.connect()
		dir := t.TempDir()
		own, dup := filepath.Join(dir, "own-zzzz0001.jsonl"), filepath.Join(dir, "dup-zzzz0001.jsonl")
		for _, f := range []string{own, dup} {
			if err := os.WriteFile(f, []byte("{}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		h2.session("pj-a", "zzzz0001", own, now)
		// the duplicate, as an older log may hold it: written to the log directly, after the owner's (the readers'
		// newest fact of the id)
		p := h2.proj()
		if !h2.a.record(p, event.Record{Task: store.SessionTask, Step: store.StepSession, Kind: event.KindFact},
			store.Session{Agent: "pj-b", ID: "zzzz0001", Transcript: dup, Started: now + 60}) {
			t.Fatal("precondition: the duplicate is in the log")
		}
		if got := h2.current("pj-b"); got != "" {
			t.Errorf("B owns zzzz0001 live: %q", got)
		}
		h2.a.closeLog()
		h2.a = newTestApp(Options{Root: h2.root, Now: h2.a.opt.Now, Out: h2.a.opt.Out}, h2.panes, h2.lanes)
		h2.connect()
		eqs(t, h2.current("pj-a"), "zzzz0001", "replay: A owns zzzz0001")
		eqs(t, h2.current("pj-b"), "", "replay: B does not")

		// The store's readers apply the same rule (the session fold): the owner's only.
		if s, ok := store.CurrentAt(h2.root, "pj-a"); !ok || s.ID != "zzzz0001" || s.Transcript != own {
			t.Errorf("CurrentAt A: %+v %v, want zzzz0001 at %s", s, ok, own)
		}
		if s, ok := store.CurrentAt(h2.root, "pj-b"); ok {
			t.Errorf("CurrentAt B: %+v, want none", s)
		}
		eqs(t, store.TranscriptAt(h2.root, "zzzz0001"), own, "TranscriptAt: the owner's")
		eqs(t, project.TranscriptOf(h2.root, "zzzz0001", func(string) (string, bool) { return "", false }, agents.Kinds{}), own, "TranscriptOf: the owner's")
	})

	t.Run("registry failure: two starts, one rollout", func(t *testing.T) {
		t.Parallel()
		h3, _ := newIdentHarness(t)
		h3.connect()
		// both searches found the first start's rollout: the true owner reports it first, the other after
		eqs(t, h3.refused("pj-c", "r1", now), "", "the first report is recorded")
		has(t, h3.refused("pj-d", "r1", now+1), "pj-c", "the second start's report of r1 is refused")
		eqs(t, h3.current("pj-c"), "r1", "the true owner records it")
		eqs(t, h3.current("pj-d"), "", "the other does not")
	})
}

// sessionFactGolden is a session fact's data as an older serve recorded it (the flat session call): the stored
// shape the one session type keeps, key for key.
const sessionFactGolden = `{"agent":"pj-l-01","kind":"claude","id":"sid-1","transcript":"/t/sid-1.jsonl","pane":"w1:p1",` +
	`"lane":"L-01","task":"T-1","started":1700000000,"source":"SessionStart hook"}`

// An older stored session fact folds the same, and a session recorded now is stored in that shape.
func TestSessionFactGoldenFolds(t *testing.T) {
	t.Parallel()
	want := store.Session{Agent: "pj-l-01", Kind: "claude", ID: "sid-1", Transcript: "/t/sid-1.jsonl", Pane: "w1:p1",
		Lane: "L-01", Task: "T-1", Started: 1700000000, Source: "SessionStart hook"}
	p := &proj{}
	p.foldSession(event.Record{Task: store.SessionTask, Step: store.StepSession, Kind: event.KindFact,
		Data: []byte(sessionFactGolden)})
	if all := p.folded.sessions.All(); len(all) != 1 || all[0] != want {
		t.Errorf("the golden fact folds to %+v, want [%+v]", all, want)
	}
	h, _ := newIdentHarness(t)
	h.connect()
	h.session("pj-l-01", "sid-1", "/t/sid-1.jsonl", 1700000000)
	var data string
	for _, rec := range h.records() {
		if rec.Task == store.SessionTask && rec.Step == store.StepSession && rec.Kind == event.KindFact {
			data = string(rec.Data)
		}
	}
	if data != sessionFactGolden {
		t.Errorf("a session recorded now is stored as %s, want %s", data, sessionFactGolden)
	}
}

// The session call's shape changed with its key (session_fact, not the flat session id): a hook older than
// serve sends the flat fields, and serve refuses it naming both versions, recording nothing; a serve older than its
// hook reads the new call as one without a session id (its refusal names both versions, as above), never as an
// unreadable request.
func TestSessionCallShapeSkewRefusedByVersion(t *testing.T) {
	t.Parallel()
	h, _ := newIdentHarness(t)
	h.connect()
	ln := newMemListener()
	t.Cleanup(func() { ln.Close() })
	go h.a.Listen(ln)
	client, server := net.Pipe()
	ln.conns <- server
	old := `{"method":"session","call":{"root":` + strconv.Quote(h.root) + `,"agent":"pj-l-01","role":"","call_id":"",` +
		`"task":"T-1","version":"v0.1.0","session":"sid-old","kind":"claude","transcript":"/t/old.jsonl","started":5}}`
	go func() { _, _ = client.Write([]byte(old + "\n")) }()
	ans := read(t, client)
	client.Close()
	want := "session: the agent and the session id are required (caller pj-l-01 runs obor v0.1.0, serve " +
		version.Version + ")"
	if ans.Error != want {
		t.Errorf("an old hook's session call: error %q, want %q", ans.Error, want)
	}
	if got := h.sessions("pj-l-01"); len(got) != 0 {
		t.Errorf("an old hook's refused call recorded %v", got)
	}

	call, err := json.Marshal(wire.SessionRequest(h.root, store.Session{Agent: "pj-l-01", ID: "sid-new", Kind: "claude"}))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(wire.Request{Method: wire.MethodSession, Call: call})
	var older struct { // the call as an older obor decodes it
		Call struct {
			Agent   string `json:"agent"`
			Session string `json:"session"`
		} `json:"call"`
	}
	if err := json.Unmarshal(b, &older); err != nil {
		t.Fatalf("an older serve cannot read the new session call %s: %v", b, err)
	}
	if older.Call.Agent != "pj-l-01" || older.Call.Session != "" {
		t.Errorf("an older serve reads agent %q, session %q; want pj-l-01 and no session id (its refusal)",
			older.Call.Agent, older.Call.Session)
	}
}

// Serve's own launchers record and read sessions through the App in process, as the socket's session and started
// requests do: a report records the session fact (a repeat none, another agent's id refused), Sessions reads the fold
// of them, and a report or a start ends the agent's skew entry (the process before it is not the one running now).
func TestSessionsAndReportsInProcess(t *testing.T) {
	t.Parallel()
	h, _ := newIdentHarness(t)
	h.connect()
	if _, ok := h.a.Sessions(h.root, "pj-l-01"); ok {
		t.Fatal("precondition: no session recorded")
	}
	behind := func(agent string) bool {
		h.a.mu.Lock()
		defer h.a.mu.Unlock()
		_, ok := h.a.behind[agent]
		return ok
	}
	skew := func(agent string) {
		h.a.mu.Lock()
		h.a.behind = map[string]string{agent: "v0.1.0"}
		h.a.mu.Unlock()
	}
	now := time.Now().Unix()
	skew("pj-l-01")
	if err := h.a.Report(h.root, store.Session{Agent: "pj-l-01", Kind: "claude", ID: "s1", Started: now}); err != nil {
		t.Fatal(err)
	}
	if s, ok := h.a.Sessions(h.root, "pj-l-01"); !ok || s.ID != "s1" || s.Kind != "claude" || s.Started != now {
		t.Errorf("Sessions after the report: %+v, %v; want s1", s, ok)
	}
	eqs(t, h.current("pj-l-01"), "s1", "the socket's reads see the in-process report")
	if behind("pj-l-01") {
		t.Error("a report left the agent's skew entry: a session began")
	}
	if err := h.a.Report(h.root, store.Session{Agent: "pj-l-01", Kind: "claude", ID: "s1", Started: now + 5}); err != nil ||
		len(h.sessions("pj-l-01")) != 1 {
		t.Errorf("a repeat of the session: %v, %d facts; want no error and one", err, len(h.sessions("pj-l-01")))
	}
	if err := h.a.Report(h.root, store.Session{Agent: "pj-l-02", Kind: "claude", ID: "s1"}); err == nil ||
		!strings.Contains(err.Error(), refusedMark+"pj-l-01") {
		t.Errorf("another agent's report of s1: %v, want it refused naming pj-l-01", err)
	}
	if _, ok := h.a.Sessions(h.root+"-other", "pj-l-01"); ok {
		t.Error("Sessions answered for a project serve does not serve")
	}
	if err := h.a.Report(h.root+"-other", store.Session{Agent: "pj-l-01", ID: "s9"}); err == nil {
		t.Error("a report for a project serve does not serve was accepted")
	}

	skew("pj-l-01")
	if err := h.a.Started(h.root, "pj-l-01"); err != nil || behind("pj-l-01") {
		t.Errorf("Started: %v, skew entry kept %v; want it ended", err, behind("pj-l-01"))
	}
	if err := h.a.Started(h.root, ""); err == nil {
		t.Error("a start naming no agent was accepted")
	}
	if err := h.a.Started(h.root+"-other", "pj-l-01"); err == nil {
		t.Error("a start in a project serve does not serve was accepted")
	}
}
