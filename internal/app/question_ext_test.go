package app_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/wire"
	"obor/internal/store"
	"obor/internal/testkit"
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

// Each clearing rule drops the held question, and the entry says it ended in the terminal (serve sent nothing into the
// pane): the pane seen blocked after it came and then not blocked, the agent's turn (begun or ended), its session
// starting, its pane gone, and a newer question in its place.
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
				if a, _ := r.revEntry(); a.Asked != nil {
					t.Fatalf("precondition: held, the entry says it ended: %+v", a.Asked)
				}
				c.clear(r)
				r.revIs("blocked") // blocked again (a later dialog): no question held for it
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
			r.mustHold(colours("toolu_1"))
			newer := colours("toolu_2")
			newer.Questions[0].Question = "Which colour now?"
			r.mustHold(newer)
			r.revIs("blocked")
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

// A question that ends within wire.AnsweredWithin after serve sent an answer into its pane ended from the web: a walk
// of the form, and keys. Keys sent longer before the pane left blocked do not count: it ended in the terminal. The
// entry says so for wire.AskedFor, then no more.
func TestQuestionAskedFromTheWeb(t *testing.T) {
	t.Parallel()
	t.Run("a walk", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := questionRig(t, "claude", colourFruits("toolu_q"), claudeWalk(t)...)
			if _, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil {
				t.Fatalf("answer: %v", err)
			}
			r.waitFor("pj-rev idle", func() bool { a, _ := r.revEntry(); return a.Status == "idle" })
			r.askedIs("toolu_q", wire.EndedWeb)
			r.clock.Add(wire.AskedFor + time.Second)
			if a, _ := r.revEntry(); a.Asked != nil {
				t.Errorf("after %s: the entry's asked %+v; want none", wire.AskedFor, a.Asked)
			}
		})
	})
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
			})
		})
	}
}

// Serve holds questions in memory only: a restarted serve holds none for the pane still blocked at it (the keys face
// answers it), no stale question shows at a later dialog, nothing says it ended, and no state file is written.
func TestQuestionNoneAcrossARestart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		q := colours("toolu_1")
		r.mustHold(q)
		r.revIs("blocked")
		if got := r.revQuestion(); !reflect.DeepEqual(got, q) {
			t.Fatalf("precondition: blocked, the entry carries %+v; want %+v", got, q)
		}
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
		r.revIs("idle")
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

// A lost terminal stream drops every held question and its proof: back on the stream with the pane blocked at another
// question's last step (OpenCode's Submit page, which lists no texts: only a proof made before the loss would match it),
// the entry carries no question and no proof, so the row offers none.
func TestQuestionDroppedOnALostStream(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "opencode", colourFruits("call_1"), probeFrame(t, "opencode-keys-0-open.txt", ""))
		r.waitFor("the proof made", func() bool { a, _ := r.revEntry(); return a.QuestionShown })
		if got := r.revQuestion(); got == nil || got.ID != "call_1" {
			t.Fatalf("precondition: proven, the entry carries %+v; want call_1", got)
		}
		// While the stream is down, call_1 is answered and another question's dialog reaches its Submit page.
		r.tt.SetFrames("w1:p6", probeFrame(t, "opencode-keys-7-tab.txt", ""))
		n := strings.Count(r.out.String(), "subscribed again")
		r.endStream()
		r.waitFor("back on the stream", func() bool { return strings.Count(r.out.String(), "subscribed again") > n })
		r.passes()
		a, _ := r.revEntry()
		if a.Status != "blocked" {
			t.Fatalf("precondition: back on the stream, pj-rev reads %q; want blocked", a.Status)
		}
		if a.Question != nil || a.QuestionShown {
			t.Errorf("back on the stream at another question's Submit page: the entry carries %+v, question_shown %v; "+
				"want none, false", a.Question, a.QuestionShown)
		}
		if a.Asked != nil {
			t.Errorf("a question dropped on the lost stream: the entry says it ended: %+v", a.Asked)
		}
	})
}

// A layout refresh of the terminal's stream (herdr's on a workspace created or renamed, a pane moved) keeps the held
// question and resets its proof: back on the stream with Claude's dialog unchanged on the screen, the screen check
// reads it again and proves it, and the entry carries the question and the proof.
func TestQuestionKeptOnARefresh(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		q := colourFruits("toolu_1")
		r := questionRig(t, "claude", q, probeFrame(t, "claude-keys-0-open.txt", ""))
		r.waitFor("the proof made", func() bool { a, _ := r.revEntry(); return a.QuestionShown })
		r.passes()
		reads := r.screenReads("w1:p6")
		r.passes()
		if got := r.screenReads("w1:p6"); got != reads {
			t.Fatalf("precondition: proven, the screen check read w1:p6 %d more times; want none", got-reads)
		}
		if got := r.revQuestion(); !reflect.DeepEqual(got, q) {
			t.Fatalf("precondition: proven, the entry carries %+v; want %+v", got, q)
		}
		r.connectedAgain() // ends serve's stream as a refresh and waits for the next one
		r.passes()
		a, _ := r.revEntry()
		if a.Status != "blocked" {
			t.Fatalf("precondition: after the refresh, pj-rev reads %q; want blocked", a.Status)
		}
		if !reflect.DeepEqual(a.Question, q) {
			t.Errorf("after the refresh: the entry carries %+v; want %+v (the record kept)", a.Question, q)
		}
		if !a.QuestionShown {
			t.Errorf("after the refresh, the dialog unchanged: question_shown false; want true (proven again)")
		}
		if got := r.screenReads("w1:p6"); got <= reads {
			t.Errorf("after the refresh: no new screen read of w1:p6; want the proof made again from a read")
		}
		if a.Asked != nil {
			t.Errorf("a question kept across a refresh: the entry says it ended: %+v", a.Asked)
		}
		if s := r.out.String(); strings.Contains(s, "held question(s) dropped") {
			t.Errorf("a refresh logged a drop:\n%s", s)
		}
	})
}

// A layout refresh resets the proof: back on the stream with the pane blocked at another question's last step
// (OpenCode's Submit page, which lists no texts), no read proves the held question again, so the entry carries no
// proof and the row offers no question (the row's rule: a last step takes the question only on a proof or texts it
// names).
func TestQuestionUnprovenOnARefreshAtAnotherReview(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "opencode", colourFruits("call_1"), probeFrame(t, "opencode-keys-0-open.txt", ""))
		r.waitFor("the proof made", func() bool { a, _ := r.revEntry(); return a.QuestionShown })
		if got := r.revQuestion(); got == nil || got.ID != "call_1" {
			t.Fatalf("precondition: proven, the entry carries %+v; want call_1", got)
		}
		// Around the refresh, call_1 is answered and another question's dialog reaches its Submit page.
		r.tt.SetFrames("w1:p6", probeFrame(t, "opencode-keys-7-tab.txt", ""))
		reads := r.screenReads("w1:p6")
		r.connectedAgain()
		r.passes()
		r.passes()
		a, _ := r.revEntry()
		if a.Status != "blocked" {
			t.Fatalf("precondition: after the refresh, pj-rev reads %q; want blocked", a.Status)
		}
		if a.Question == nil || a.Question.ID != "call_1" {
			t.Errorf("after the refresh: the entry carries %+v; want call_1 (the record kept, a refresh is no loss)",
				a.Question)
		}
		if a.QuestionShown {
			t.Errorf("after the refresh at another question's Submit page: question_shown true; want false (the " +
				"proof reset, so the row offers no question)")
		}
		if got := r.screenReads("w1:p6"); got <= reads {
			t.Errorf("after the refresh, no screen read of w1:p6; want the screen check to read it (a proof not made " +
				"on a read, not for want of one)")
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
				if a, _ := r.revEntry(); a.Question == nil || a.Question.ID != "q_1" || a.QuestionShown != (c.first == c.open) {
					t.Fatalf("precondition: the first read, the entry carries %+v, question_shown %v; want q_1, %v",
						a.Question, a.QuestionShown, c.first == c.open)
				}
				r.tt.SetFrames("w1:p6", probeFrame(t, c.open, ""))
				r.passes()
				r.passes()
				if a, _ := r.revEntry(); !a.QuestionShown {
					t.Errorf("its dialog drawn: question_shown false; want true (proven on a later pass)")
				}
				r.tt.SetFrames("w1:p6", probeFrame(t, c.last, ""))
				r.passes()
				r.passes()
				if a, _ := r.revEntry(); a.Question == nil || a.Question.ID != "q_1" || !a.QuestionShown {
					t.Errorf("its last step: the entry carries %+v, question_shown %v; want q_1, true", a.Question,
						a.QuestionShown)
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

// The entry's question_shown says serve's screen read showed one of the held question's question steps while the pane
// is blocked: the dialog at its first question, yes; first read at the dialog's last step, no (Claude's review names
// its texts: no log line; OpenCode's Submit page lists none: one line).
func TestQuestionShownMark(t *testing.T) {
	t.Parallel()
	const line = "question toolu_q of pj-rev: pane w1:p6 is blocked, but its screen shows none of it"
	for _, c := range []struct {
		name, kind, capture string
		shown               bool
		lines               int
	}{
		{"Claude's first question", "claude", "claude-keys-0-open.txt", true, 0},
		{"Claude's review first", "claude", "claude-keys-6-enter.txt", false, 0},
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
				if a.Question == nil || a.Question.ID != "toolu_q" {
					t.Fatalf("precondition: blocked, the entry carries %+v; want toolu_q", a.Question)
				}
				if a.QuestionShown != c.shown {
					t.Errorf("the entry's question_shown %v; want %v", a.QuestionShown, c.shown)
				}
				if n := strings.Count(r.out.String(), line); n != c.lines {
					t.Errorf("serve log has %d lines %q; want %d:\n%s", n, line, c.lines, r.out.String())
				}
			})
		})
	}
}
