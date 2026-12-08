package app_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/store"
	"obor/internal/testkit"
)

// colourFruits is the probes' two-question call as pj-rev's hook posts it: a single choice, then a multi-select.
func colourFruits(id string) *wire.Question {
	return &wire.Question{ID: id, Questions: []wire.QuestionItem{
		{Header: "Colour", Question: "Which colour do you prefer?",
			Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}},
		{Header: "Fruits", Question: "Which fruits do you like?", Multi: true,
			Options: []wire.QuestionOption{{Label: "Apple"}, {Label: "Banana"}, {Label: "Cherry"}}}}}
}

// probeFrame is a question probe's capture (tests/conformance/testdata/question) as a frame of pj-rev's pane; status:
// the pane's status from that frame on ("" kept).
func probeFrame(t *testing.T, name, status string) testkit.Frame {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question", name))
	if err != nil {
		t.Fatal(err)
	}
	return testkit.Frame{Screen: string(b), Status: status}
}

// probeFrames are probeFrame's frames of names, each "<capture>" or "<capture>=<status>".
func probeFrames(t *testing.T, names ...string) []testkit.Frame {
	t.Helper()
	var fs []testkit.Frame
	for _, n := range names {
		name, status, _ := strings.Cut(n, "=")
		fs = append(fs, probeFrame(t, name, status))
	}
	return fs
}

// questionRig is promptRig with web.control on and pj-rev (w1:p6, kind) blocked at a question whose screens are frames
// (the observed row told), holding q when q is not nil.
func questionRig(t *testing.T, kind string, q *wire.Question, frames ...testkit.Frame) *loopRig {
	t.Helper()
	r := newLoopRig(t, noCheck(),
		withConfig(testkit.Set("agents.roles.reviewer", ""), testkit.Set("web.control", "on")))
	r.guarded = true
	r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root))
	r.addPane(agentPane("w1:p6", "pj-rev", r.p.Root))
	r.start()
	r.setPane("w1:p6", func(p *port.Pane) { p.Agent = kind })
	r.tt.SetFrames("w1:p6", frames...)
	r.statusEvent("w1:p6", "blocked", kind)
	r.waitFor("pj-rev blocked", func() bool { a, ok := r.revEntry(); return ok && a.Status == "blocked" })
	if q != nil {
		r.mustHold(q)
	}
	if s := r.sentInto("w1:p6"); len(s) != 0 {
		t.Fatalf("precondition: sent into w1:p6 before the answer: %q", s)
	}
	return r
}

// agyColour is agy's one-question write-in call.
func agyColour() *wire.Question {
	return &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
}

// colours is a question pj-rev's CLI shows: one single choice, call id id.
func colours(id string) *wire.Question {
	return &wire.Question{ID: id, Questions: []wire.QuestionItem{{Header: "Colour", Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
}

// postQuestion is pj-rev's question hook posting q in session ("": none named).
func (r *loopRig) postQuestion(session string, q *wire.Question) (string, error) {
	return r.ask(&wire.QuestionReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-rev", Role: "reviewer",
		CallID: wire.NewCallID()}, Session: session, Question: q})
}

// mustHold posts q for pj-rev and fails unless serve holds it.
func (r *loopRig) mustHold(q *wire.Question) {
	r.t.Helper()
	if reply, err := r.postQuestion("", q); err != nil || reply != "HELD pj-rev "+q.ID {
		r.t.Fatalf("question %s: %q, %v; want HELD pj-rev %s", q.ID, reply, err, q.ID)
	}
}

// revIs sends pj-rev's pane (w1:p6) the status event status and waits until obor status shows it.
func (r *loopRig) revIs(status string) {
	r.t.Helper()
	r.statusEvent("w1:p6", status, "claude")
	r.waitFor("pj-rev "+status, func() bool {
		a, ok := r.revEntry()
		return ok && a.Status == status
	})
}

// revEntry is pj-rev's entry in obor status (ok false: none).
func (r *loopRig) revEntry() (wire.AgentStatus, bool) {
	for _, a := range r.app.Status().Project.Agents {
		if a.Name == "pj-rev" {
			return a, true
		}
	}
	return wire.AgentStatus{}, false
}

// revQuestion is the question pj-rev's status entry carries (nil: none, or no entry).
func (r *loopRig) revQuestion() *wire.Question {
	a, _ := r.revEntry()
	return a.Question
}

// atDialog shows pj-rev's pane (w1:p6) at Claude's colourFruits dialog, its first question, on every read.
func (r *loopRig) atDialog() { r.tt.SetFrames("w1:p6", probeFrame(r.t, "claude-keys-0-open.txt", "")) }

// dialogGone shows pj-rev's pane with Claude's dialog closed: serve takes an idle or done status as it comes.
func (r *loopRig) dialogGone() {
	r.tt.SetFrames("w1:p6", probeFrame(r.t, "claude-keys-7-enter2.txt", ""))
}

// waitProven waits until pj-rev's entry carries question id: the screen check proved it.
func (r *loopRig) waitProven(id string) {
	r.t.Helper()
	r.waitFor("pj-rev's question "+id+" proven", func() bool { q := r.revQuestion(); return q != nil && q.ID == id })
}

// The question hook fires before the dialog draws: serve holds the question in memory, its status entry carries it
// only while the pane is blocked (and the screen proves it), and the event log gets nothing of it.
func TestQuestionOnTheStatusOnlyWhileBlocked(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		before := len(r.records())
		r.atDialog()
		r.revIs("working")
		q := colourFruits("toolu_1")
		r.mustHold(q)
		r.passes()
		if got := r.revQuestion(); got != nil {
			t.Errorf("working: the entry carries %+v; want none until the pane is blocked", got)
		}
		r.revIs("blocked")
		r.waitProven("toolu_1")
		if got := r.revQuestion(); !reflect.DeepEqual(got, q) {
			t.Errorf("blocked: the entry carries %+v; want %+v", got, q)
		}
		recs := r.records()
		for _, rec := range recs[before:] {
			if strings.Contains(string(rec.Data), "toolu_1") || strings.Contains(string(rec.Data), "colour") {
				t.Errorf("the event log holds the question: %s %s", rec.Step, rec.Data)
			}
		}
		if len(recs) != before {
			t.Errorf("the question added %d records to the event log; want none", len(recs)-before)
		}
	})
}

// Each clearing rule drops the held question, and the entry says it ended in the terminal (serve sent nothing into the
// pane): the pane seen blocked after it came and then not blocked, the agent's turn (begun or ended), its session
// starting, its pane gone, its pane running another kind, and a newer question in its place.
func TestQuestionClearing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		clear func(r *loopRig)
	}{
		{"seen blocked, then not blocked", func(r *loopRig) {
			r.dialogGone()
			r.revIs("idle")
		}},
		{"its turn", func(r *loopRig) {
			if _, err := r.ask(&wire.TurnReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-rev", Role: "reviewer"},
				Ended: true}); err != nil {
				r.t.Fatalf("turn: %v", err)
			}
		}},
		{"its session starting", func(r *loopRig) {
			if _, err := r.ask(wire.SessionRequest(r.p.Root, store.Session{Agent: "pj-rev", ID: "s-2", Kind: "claude"})); err != nil {
				r.t.Fatalf("session: %v", err)
			}
		}},
		{"its pane gone", func(r *loopRig) {
			r.closePane("w1:p6")
			r.waitFor("pj-rev gone", func() bool { _, ok := r.revEntry(); return !ok })
			// Back under the same id, already blocked: no sighting of it unblocked clears the question.
			back := agentPane("w1:p6", "pj-rev", r.p.Root)
			back.Status = "blocked"
			r.addPane(back)
			r.announce("w1:p6")
			r.waitFor("pj-rev back", func() bool { _, ok := r.revEntry(); return ok })
		}},
		{"its pane running another kind", func(r *loopRig) {
			r.setPane("w1:p6", func(p *port.Pane) { p.Agent = "codex" })
			r.statusEvent("w1:p6", "blocked", "codex")
			r.waitFor("pj-rev in codex", func() bool { a, ok := r.revEntry(); return ok && a.Agent == "codex" })
			r.passes()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, nil)
				r.atDialog()
				r.mustHold(colourFruits("toolu_1"))
				r.revIs("blocked")
				r.waitProven("toolu_1")
				if a, _ := r.revEntry(); a.Asked != nil {
					t.Fatalf("precondition: held, the entry says it ended: %+v", a.Asked)
				}
				c.clear(r)
				r.atDialog()
				r.revIs("blocked") // blocked again (a later dialog): no question held for it
				r.passes()
				if got := r.revQuestion(); got != nil {
					t.Errorf("after %s: the entry carries %+v; want none", c.name, got)
				}
				r.askedIs("toolu_1", wire.EndedTerminal)
			})
		})
	}
	t.Run("a newer question", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil)
			r.atDialog()
			r.mustHold(colourFruits("toolu_1"))
			newer := colourFruits("toolu_2")
			r.mustHold(newer)
			r.revIs("blocked")
			r.waitProven("toolu_2")
			if got := r.revQuestion(); !reflect.DeepEqual(got, newer) {
				t.Errorf("the entry carries %+v; want the newer %+v", got, newer)
			}
			r.askedIs("toolu_1", wire.EndedTerminal)
		})
	})
}

// askedIs fails unless pj-rev's entry says its question id ended how.
func (r *loopRig) askedIs(id, how string) {
	r.t.Helper()
	a, _ := r.revEntry()
	if a.Asked == nil || a.Asked.ID != id || a.Asked.How != how || a.Asked.At != r.clock.Now().Unix() {
		r.t.Errorf("the entry's asked %+v; want question %s ended %s now", a.Asked, id, how)
	}
}

// A question that ends within wire.AnsweredWithin after serve sent an answer's keys into its pane ended from the web;
// keys sent longer before the pane left blocked do not count: it ended in the terminal. The entry says so for
// wire.AskedFor, then no more.
func TestQuestionAskedFromTheWeb(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		after time.Duration // from the keys to the pane leaving blocked
		how   string
	}{
		{"keys, the pane leaving blocked at once", 0, wire.EndedWeb},
		{"keys, the pane leaving blocked later", wire.AnsweredWithin + time.Second, wire.EndedTerminal},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, "claude", colours("toolu_k"), probeFrame(t, "claude-keys-0-open.txt", ""),
					probeFrame(t, "claude-keys-7-enter2.txt", "")) // the dialog gone after the keys, no event
				if _, err := r.ask(&wire.AnswerReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-rev", CallID: "k1"},
					Keys: []string{"esc"}, Source: wire.PromptWeb}); err != nil {
					t.Fatalf("keys: %v", err)
				}
				if s := r.sentInto("w1:p6"); len(s) != 1 {
					t.Fatalf("precondition: sent into w1:p6 %q; want the keys", s)
				}
				r.clock.Add(c.after)
				r.revIs("idle")
				r.askedIs("toolu_k", c.how)
				r.clock.Add(wire.AskedFor + time.Second)
				if a, _ := r.revEntry(); a.Asked != nil {
					t.Errorf("after %s: the entry's asked %+v; want none", wire.AskedFor, a.Asked)
				}
			})
		})
	}
}

// Serve holds questions in memory only: a restarted serve holds none for the pane still blocked at it, no stale question
// shows at a later dialog, nothing says it ended, and no state file is written.
func TestQuestionNoneAcrossARestart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		r.atDialog()
		q := colourFruits("toolu_1")
		r.mustHold(q)
		r.revIs("blocked")
		r.waitProven("toolu_1")
		file := filepath.Join(r.p.Root, ".obor", "state", "questions.json")
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("a question held: the state file %s: %v; want none", file, err)
		}
		r.stop()
		r.start()
		r.waitFor("pj-rev blocked", func() bool { a, ok := r.revEntry(); return ok && a.Status == "blocked" })
		r.passes()
		if got := r.revQuestion(); got != nil {
			t.Errorf("after the restart, the dialog still up: the entry carries %+v; want none", got)
		}
		r.dialogGone()
		r.revIs("idle")
		r.atDialog()
		r.revIs("blocked") // a later dialog
		r.passes()
		if got := r.revQuestion(); got != nil {
			t.Errorf("a later dialog: the entry carries %+v; want none", got)
		}
		if a, _ := r.revEntry(); a.Asked != nil {
			t.Errorf("a question serve did not hold across the restart: the entry says it ended: %+v", a.Asked)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("the state file %s: %v; want none", file, err)
		}
	})
}

// streamEnds are the ends of serve's terminal stream, each returning once serve is on the next stream: a refresh
// (port.Refreshed: hc's subscriber gap, Rex's events process exiting, herdr's layout change) and a lost connection.
var streamEnds = []struct {
	name string
	end  func(r *loopRig)
}{
	{"a refresh", func(r *loopRig) { r.connectedAgain() }},
	{"a lost connection", func(r *loopRig) {
		n := strings.Count(r.out.String(), "subscribed again")
		r.endStream()
		r.waitFor("back on the stream", func() bool { return strings.Count(r.out.String(), "subscribed again") > n })
	}},
}

// Any end of the terminal's stream keeps the held question and resets its proof: back on the stream with Claude's
// dialog unchanged on the screen, the screen check reads it again and proves it, and the entry carries the question
// and the proof.
func TestQuestionKeptOnAStreamEnd(t *testing.T) {
	t.Parallel()
	for _, c := range streamEnds {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				q := colourFruits("toolu_1")
				r := questionRig(t, "claude", q, probeFrame(t, "claude-keys-0-open.txt", ""))
				r.waitFor("the proof made", func() bool { a, _ := r.revEntry(); return a.Question != nil })
				r.passes()
				reads := r.screenReads("w1:p6")
				r.passes()
				if got := r.screenReads("w1:p6"); got != reads {
					t.Fatalf("precondition: proven, the screen check read w1:p6 %d more times; want none", got-reads)
				}
				c.end(r)
				r.passes()
				a, _ := r.revEntry()
				if a.Status != "blocked" {
					t.Fatalf("precondition: after %s, pj-rev reads %q; want blocked", c.name, a.Status)
				}
				if !reflect.DeepEqual(a.Question, q) {
					t.Errorf("after %s: the entry carries %+v; want %+v (the record kept)", c.name, a.Question, q)
				}
				if got := r.screenReads("w1:p6"); got <= reads {
					t.Errorf("after %s: no new screen read of w1:p6; want the proof made again from a read", c.name)
				}
				if a.Asked != nil {
					t.Errorf("a question kept across %s: the entry says it ended: %+v", c.name, a.Asked)
				}
			})
		})
	}
}

// Any end of the terminal's stream resets the proof, and an unproven record is not used: back on the stream with the
// pane blocked at another question's last step (OpenCode's Submit page, which lists no texts: only a proof made
// before the end would match it), the record is kept (the screen check still reads for it, and nothing says it
// ended) but the entry carries no question and no proof, and no toast carries its words. A worker's needs-you takes
// the screen's words over an unproven record (TestWatchdogTable's row 11).
func TestQuestionUnprovenOnARefreshAtAnotherReview(t *testing.T) {
	t.Parallel()
	const line = "question call_1 of pj-rev: pane w1:p6 is blocked, but its screen shows none of it"
	for _, c := range streamEnds {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, "opencode", colourFruits("call_1"), probeFrame(t, "opencode-keys-0-open.txt", ""))
				r.waitFor("the proof made", func() bool { a, _ := r.revEntry(); return a.Question != nil })
				if got := r.revQuestion(); got == nil || got.ID != "call_1" {
					t.Fatalf("precondition: proven, the entry carries %+v; want call_1", got)
				}
				if strings.Contains(r.out.String(), line) {
					t.Fatalf("precondition: proven, serve logged %q", line)
				}
				// Around the end, call_1 is answered and another question's dialog reaches its Submit page.
				r.tt.SetFrames("w1:p6", probeFrame(t, "opencode-keys-7-tab.txt", ""))
				toasts := len(r.notifications())
				c.end(r)
				r.passes()
				r.passes()
				a, _ := r.revEntry()
				if a.Status != "blocked" {
					t.Fatalf("precondition: after %s, pj-rev reads %q; want blocked", c.name, a.Status)
				}
				if a.Question != nil {
					t.Errorf("after %s at another question's Submit page: the entry carries %+v; want none (an "+
						"unproven record is not used)", c.name, a.Question)
				}
				if !strings.Contains(r.out.String(), line) {
					t.Errorf("after %s: serve logged no %q; want the screen check reading for the record kept:\n%s",
						c.name, line, r.out.String())
				}
				if a.Asked != nil {
					t.Errorf("a record kept across %s: the entry says it ended: %+v", c.name, a.Asked)
				}
				for _, n := range r.notifications()[toasts:] {
					if strings.Contains(n.Body, "Which colour do you prefer?") {
						t.Errorf("after %s: toast %q carries the unproven record's words", c.name, n.Body)
					}
				}
			})
		})
	}
}

// A record follows its agent, not the pane id: herdr moves the blocked reviewer's pane from w1:p6 to w1:p9 (same
// terminal, same agent) and refreshes its stream; the record is kept for the new pane id and proven again from its
// screen, the entry carries it, and nothing says it ended.
func TestQuestionFollowsAMovedPane(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		q := colourFruits("toolu_1")
		r := questionRig(t, "claude", q, probeFrame(t, "claude-keys-0-open.txt", ""))
		if !r.setPane("w1:p6", func(p *port.Pane) { p.Terminal = "term-6" }) {
			t.Fatal("precondition: pane w1:p6 missing")
		}
		r.connectedAgain()
		r.waitFor("the proof made", func() bool { a, _ := r.revEntry(); return a.Question != nil })
		if !r.setPane("w1:p6", func(p *port.Pane) { p.ID = "w1:p9" }) {
			t.Fatal("precondition: pane w1:p6 missing")
		}
		r.tt.SetName("w1:p9", "pj-rev")
		r.tt.SetFrames("w1:p9", probeFrame(t, "claude-keys-0-open.txt", ""))
		reads := r.screenReads("w1:p9")
		r.connectedAgain()
		r.passes()
		a, ok := r.revEntry()
		if !ok || a.Pane != "w1:p9" || a.Status != "blocked" {
			t.Fatalf("precondition: after the move, pj-rev's entry %v reads pane %s %q; want w1:p9 blocked", ok, a.Pane,
				a.Status)
		}
		if !reflect.DeepEqual(a.Question, q) {
			t.Errorf("after the move: the entry carries %+v; want %+v (kept, proven again)", a.Question, q)
		}
		if got := r.screenReads("w1:p9"); got <= reads {
			t.Errorf("after the move: no screen read of w1:p9; want the proof made again from the new pane's screen")
		}
		if a.Asked != nil {
			t.Errorf("a question that followed its agent's pane: the entry says it ended: %+v", a.Asked)
		}
	})
}

// The screen check reads again on each pass while the pane stays blocked and the proof is not yet made: a first read
// with no question on the screen (the dialog not drawn yet) is "not yet", one log line; OpenCode's dialog drawn later is
// proven on a later pass, and its Submit page keeps the proof (the row's). Claude's Review after the proof keeps the
// question and the proof.
func TestQuestionProofRetried(t *testing.T) {
	t.Parallel()
	const line = "question q_1 of pj-rev: pane w1:p6 is blocked, but its screen shows none of it"
	for _, c := range []struct {
		kind, first, open, last string
		lines                   int
	}{
		{"opencode", "opencode-keys-8-enter2.txt", "opencode-keys-0-open.txt", "opencode-keys-7-tab.txt", 1},
		{"claude", "claude-keys-0-open.txt", "claude-keys-0-open.txt", "claude-keys-6-enter.txt", 0},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, colourFruits("q_1"), probeFrame(t, c.first, ""))
				r.passes()
				r.passes()
				proven := c.first == c.open
				if a, _ := r.revEntry(); (a.Question != nil) != proven {
					t.Fatalf("precondition: the first read, the entry carries %+v; want q_1 %v", a.Question, proven)
				}
				r.tt.SetFrames("w1:p6", probeFrame(t, c.open, ""))
				r.passes()
				r.passes()
				if a, _ := r.revEntry(); a.Question == nil || a.Question.ID != "q_1" {
					t.Errorf("its dialog drawn: the entry carries %+v; want q_1 (proven on a later pass)", a.Question)
				}
				r.tt.SetFrames("w1:p6", probeFrame(t, c.last, ""))
				r.passes()
				r.passes()
				if a, _ := r.revEntry(); a.Question == nil || a.Question.ID != "q_1" {
					t.Errorf("its last step: the entry carries %+v; want q_1", a.Question)
				}
				if n := strings.Count(r.out.String(), line); n != c.lines {
					t.Errorf("serve log has %d lines %q; want %d:\n%s", n, line, c.lines, r.out.String())
				}
			})
		})
	}
}

// A question serve holds for a blocked pane whose screen shows none of it is one line in serve's log naming what the
// kind's reader read (a permission dialog: no question dialog); a screen that shows it is no line.
func TestQuestionNotOnScreenLogged(t *testing.T) {
	t.Parallel()
	const line = "question toolu_1 of pj-rev: pane w1:p6 is blocked, but its screen shows none of it: claude's reader " +
		"finds no question dialog in its last"
	permission, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "dialogs",
		"claude-herdr-permission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		frame testkit.Frame
		lines int
	}{
		{"a permission dialog", testkit.Frame{Screen: string(permission)}, 1},
		{"the question's dialog", probeFrame(t, "claude-keys-0-open.txt", ""), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, "claude", colourFruits("toolu_1"), c.frame)
				r.passes()
				r.passes()
				if n := strings.Count(r.out.String(), line); n != c.lines {
					t.Errorf("serve log has %d lines %q; want %d:\n%s", n, line, c.lines, r.out.String())
				}
			})
		})
	}
}

// A question posted from a session that is not the agent's current recorded one (a subagent's, a foreign session's)
// is refused and not held.
func TestQuestionOfAnotherSessionNotHeld(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		if _, err := r.ask(wire.SessionRequest(r.p.Root, store.Session{Agent: "pj-rev", ID: "s-1", Kind: "claude"})); err != nil {
			t.Fatalf("precondition: pj-rev's session recorded: %v", err)
		}
		r.atDialog() // a record held would be proven
		_, err := r.postQuestion("s-9", colourFruits("toolu_1"))
		const want = "question: session s-9 is not pj-rev's current session s-1: not held"
		if err == nil || err.Error() != want {
			t.Errorf("a foreign session's question: %v; want %q", err, want)
		}
		r.revIs("blocked")
		r.passes()
		if got := r.revQuestion(); got != nil {
			t.Errorf("the entry carries %+v; want none", got)
		}
		if reply, err := r.postQuestion("s-1", colours("toolu_2")); err != nil || reply != "HELD pj-rev toolu_2" {
			t.Errorf("the agent's own session's question: %q, %v; want held", reply, err)
		}
	})
}

// A terminal that reads an agent idle or done while its screen still shows its kind's question dialog (herdr, once
// text is typed into the free row) leaves serve reading it blocked: the entry stays blocked and carries the held
// question. Once the dialog is gone with no event from the terminal, serve's recheck reads the terminal's word again
// and the question is cleared. Claude's capture with Kiwi typed in the Fruits tab reads done; OpenCode's own text in
// its Fruits tab and agy's write-in box read idle.
func TestQuestionHeldWhileTerminalReadsIdleAtDialog(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind, status        string
		q                   *wire.Question
		open, typed, closed string
	}{
		{"claude", "done", colourFruits("toolu_q"), "claude-keys-0-open.txt", "claude-keys-4-text.txt",
			"claude-keys-7-enter2.txt"},
		{"opencode", "idle", colourFruits("call_q"), "opencode-keys-0-open.txt", "opencode-keys-5-text.txt",
			"opencode-keys-8-enter2.txt"},
		{"agy", "idle", agyColour(), "agy-writein-0-open.txt", "agy-writein-2-text.txt", "agy-writein-3-enter.txt"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, c.q, probeFrame(t, c.open, ""))
				r.waitProven(c.q.ID)
				r.tt.SetFrames("w1:p6", probeFrame(t, c.typed, ""))
				r.statusEvent("w1:p6", c.status, c.kind)
				synctest.Wait() // serve has taken the event
				if a, _ := r.revEntry(); a.Status != "blocked" || a.Question == nil || a.Question.ID != c.q.ID {
					t.Errorf("%s at the typed dialog: the entry reads %q with question %+v; want blocked with %s", c.status,
						a.Status, a.Question, c.q.ID)
				}
				r.tt.SetFrames("w1:p6", probeFrame(t, c.closed, "")) // the dialog gone, no event
				r.waitFor("pj-rev "+c.status, func() bool { a, ok := r.revEntry(); return ok && a.Status == c.status })
				if got := r.revQuestion(); got != nil {
					t.Errorf("the dialog gone: the entry carries %+v; want none", got)
				}
			})
		})
	}
}

// The entry carries the held question once a screen read proves it while the pane is blocked: the dialog at its first
// question, carried; first read at the dialog's last step: Claude's review names its texts (carried, no log line),
// OpenCode's Submit page lists none (not carried: one line).
func TestQuestionProvenAtTheFirstRead(t *testing.T) {
	t.Parallel()
	const line = "question toolu_q of pj-rev: pane w1:p6 is blocked, but its screen shows none of it"
	for _, c := range []struct {
		name, kind, capture string
		carried             bool
		lines               int
	}{
		{"Claude's first question", "claude", "claude-keys-0-open.txt", true, 0},
		{"Claude's review first", "claude", "claude-keys-6-enter.txt", true, 0},
		{"OpenCode's first question", "opencode", "opencode-keys-0-open.txt", true, 0},
		{"OpenCode's Submit page first", "opencode", "opencode-keys-7-tab.txt", false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, colourFruits("toolu_q"), probeFrame(t, c.capture, ""))
				r.passes()
				r.passes()
				a, _ := r.revEntry()
				if a.Status != "blocked" {
					t.Fatalf("precondition: pj-rev reads %q; want blocked", a.Status)
				}
				if got := a.Question != nil && a.Question.ID == "toolu_q"; got != c.carried {
					t.Errorf("the entry carries %+v; want toolu_q %v", a.Question, c.carried)
				}
				if n := strings.Count(r.out.String(), line); n != c.lines {
					t.Errorf("serve log has %d lines %q; want %d:\n%s", n, line, c.lines, r.out.String())
				}
			})
		})
	}
}
