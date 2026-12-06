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
	"obor/internal/project"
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

// Serve keeps the questions it holds in its state file (mode 0600): a restarted serve holds the question again for the
// pane still blocked at it. One the pane left while serve was down is dropped at the first sweep (it ended in the
// terminal), and the file goes with the last question.
func TestQuestionAcrossARestart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		q := colours("toolu_1")
		r.mustHold(q)
		r.revIs("blocked")
		file := project.QuestionsFile(r.p.Root)
		fi, err := os.Stat(file)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("the state file: %v, %v; want it, mode 0600", fi, err)
		}
		r.stop()
		r.start()
		r.waitFor("the question held again", func() bool { return reflect.DeepEqual(r.revQuestion(), q) })
		r.stop()
		r.setPane("w1:p6", func(p *port.Pane) { p.Status = "idle" }) // answered in the terminal while serve was down
		r.start()
		r.waitFor("pj-rev idle", func() bool { a, _ := r.revEntry(); return a.Status == "idle" })
		r.askedIs("toolu_1", wire.EndedTerminal)
		r.revIs("blocked")
		if got := r.revQuestion(); got != nil {
			t.Errorf("a stale question after the restart: the entry carries %+v; want none", got)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("the state file with no question held: %v; want none", err)
		}
	})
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

// heldUnseen fails unless serve's state file holds pj-rev's question id with its pane not yet seen blocked.
func (r *loopRig) heldUnseen(id string) {
	r.t.Helper()
	b, err := os.ReadFile(project.QuestionsFile(r.p.Root))
	if err != nil || !strings.Contains(string(b), id) || strings.Contains(string(b), `"seen"`) {
		r.t.Fatalf("precondition: the state file holds %s unseen: %s, %v", id, b, err)
	}
}

// A question the state file kept unseen (its hook posted it, its pane never seen blocked) is restored only when the
// first screen read of its pane after the restart shows one of its questions. Its pane idle (the dialog closed while
// serve was down): it is dropped with one log line, and a later unrelated dialog shows no old question on the entry or
// in the owner's toast, and nothing ended. Its dialog up: it is held and shown, proven on the screen.
func TestQuestionRestoredUnseen(t *testing.T) {
	t.Parallel()
	const dropped = "question toolu_1 of pj-rev: serve's state file kept it unseen, and pane w1:p6's screen shows none " +
		"of its questions: dropped"
	permission, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "dialogs",
		"claude-herdr-permission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	t.Run("its pane idle, then an unrelated dialog", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil)
			r.revIs("working")
			r.mustHold(colourFruits("toolu_1"))
			r.heldUnseen("toolu_1")
			r.stop()
			r.setPane("w1:p6", func(p *port.Pane) { p.Status = "idle" }) // dismissed while serve was down
			r.start()
			r.passes()
			if n := strings.Count(r.out.String(), dropped); n != 1 {
				t.Errorf("serve log has %d lines %q; want 1:\n%s", n, dropped, r.out.String())
			}
			r.tt.SetFrames("w1:p6", testkit.Frame{Screen: string(permission)})
			r.revIs("blocked")
			r.passes()
			if got := r.revQuestion(); got != nil {
				t.Errorf("an unrelated dialog: the entry carries %+v; want none", got)
			}
			for _, n := range r.notifications() {
				if strings.Contains(n.Body, "Which colour") || strings.Contains(n.Title, "Which colour") {
					t.Errorf("an unrelated dialog: the toast %+v carries the old question", n)
				}
			}
			if a, _ := r.revEntry(); a.Asked != nil {
				t.Errorf("a dropped question: the entry says it ended: %+v", a.Asked)
			}
			if _, err := os.Stat(project.QuestionsFile(r.p.Root)); !os.IsNotExist(err) {
				t.Errorf("the state file with no question held: %v; want none", err)
			}
		})
	})
	t.Run("its dialog up", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil)
			r.revIs("working")
			q := colourFruits("toolu_1")
			r.mustHold(q)
			r.heldUnseen("toolu_1")
			r.stop()
			r.tt.SetFrames("w1:p6", probeFrame(t, "claude-keys-0-open.txt", ""))
			r.setPane("w1:p6", func(p *port.Pane) { p.Status = "blocked" }) // the dialog drew while serve was down
			r.start()
			r.waitFor("the question held again", func() bool { return reflect.DeepEqual(r.revQuestion(), q) })
			if a, _ := r.revEntry(); !a.QuestionShown {
				t.Errorf("restored by its screen: the entry's question_shown false; want true")
			}
			if strings.Contains(r.out.String(), dropped) {
				t.Errorf("serve log drops it:\n%s", r.out.String())
			}
		})
	})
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
