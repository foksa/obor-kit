package app_test

import (
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"obor/internal/app/wire"
	"obor/internal/store"
)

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

// The question hook fires before the dialog draws: serve holds the question in memory, its status entry carries it
// only while the pane is blocked, and the event log gets nothing of it.
func TestQuestionOnTheStatusOnlyWhileBlocked(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		before := len(r.records())
		r.revIs("working")
		q := colours("toolu_1")
		r.mustHold(q)
		if got := r.revQuestion(); got != nil {
			t.Errorf("working: the entry carries %+v; want none until the pane is blocked", got)
		}
		r.revIs("blocked")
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

// Each clearing rule drops the held question: the pane seen blocked after it came and then not blocked, the agent's
// turn (begun or ended), its session starting, its pane gone, and a newer question in its place.
func TestQuestionClearing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		clear func(r *loopRig)
	}{
		{"seen blocked, then not blocked", func(r *loopRig) {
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
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, nil)
				r.mustHold(colours("toolu_1"))
				r.revIs("blocked")
				if r.revQuestion() == nil {
					t.Fatal("precondition: blocked, the entry carries the question")
				}
				c.clear(r)
				r.revIs("blocked") // blocked again (a later dialog): no question held for it
				if got := r.revQuestion(); got != nil {
					t.Errorf("after %s: the entry carries %+v; want none", c.name, got)
				}
			})
		})
	}
	t.Run("a newer question", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil)
			r.mustHold(colours("toolu_1"))
			newer := colours("toolu_2")
			newer.Questions[0].Question = "Which colour now?"
			r.mustHold(newer)
			r.revIs("blocked")
			if got := r.revQuestion(); !reflect.DeepEqual(got, newer) {
				t.Errorf("the entry carries %+v; want the newer %+v", got, newer)
			}
		})
	})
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
		_, err := r.postQuestion("s-9", colours("toolu_1"))
		const want = "question: session s-9 is not pj-rev's current session s-1: not held"
		if err == nil || err.Error() != want {
			t.Errorf("a foreign session's question: %v; want %q", err, want)
		}
		r.revIs("blocked")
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
				if got := r.revQuestion(); got == nil || got.ID != c.q.ID {
					t.Fatalf("precondition: blocked, the entry carries %+v; want question %s", got, c.q.ID)
				}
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
