package app_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// answerAction is a keys-face action on agent's dialog (obor web's {action}, obor answer <agent> <action>).
func (r *loopRig) answerAction(callID, agent string, act agents.QuestionAct) (string, error) {
	return r.ask(&wire.AnswerReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: agent, CallID: callID}, Action: act.Name,
		Digit: act.Digit, Text: act.Text, Step: act.Step, Source: wire.PromptWeb})
}

// probeFrames are question probe captures as frames, each status "" (kept) but a name's after a `=` (name=idle); a
// name after `ownoff:` is an OpenCode capture with its free row's line left out (custom answers off: a question that
// allows no own answer, its last option where the free row would be; a single choice's `4. Type your own answer`, a
// multi-select's `4. [ ] Type your own answer`).
func probeFrames(t *testing.T, names ...string) []testkit.Frame {
	t.Helper()
	var fs []testkit.Frame
	for _, n := range names {
		n, ownOff := strings.CutPrefix(n, "ownoff:")
		name, status, _ := strings.Cut(n, "=")
		f := probeFrame(t, name, status)
		if ownOff {
			var lines []string
			for _, l := range strings.Split(f.Screen, "\n") {
				if !strings.HasSuffix(strings.TrimSpace(l), " Type your own answer") {
					lines = append(lines, l)
				}
			}
			f.Screen = strings.Join(lines, "\n")
		}
		fs = append(fs, f)
	}
	return fs
}

// One walk engine runs each keys-face action from the read as it is, with the question serve holds or with none, each
// key decided on the screen the last one left, until the action's own end: next and back when another step shows,
// choose when the step moves on (a single choice) or the row's tick changes (a multi-select; Up first off Claude's free
// row), text when the step moves on (Claude's multi-select: the text, Down to Submit, Enter; agy's box: its digit, the
// text, Enter), submit when the dialog closes (Claude: Down to Submit, Enter, Enter at the review), go when the step it
// names shows (Left twice from Claude's review to the colour). A held record is proven on the screen before the action
// (the action takes it only then). OpenCode with custom answers off (a record that allows no own answer): the proof
// places the frame with no free row, and choose 3 presses the last option's digit, a single question's and a
// two-question call's multi-select alike.
func TestAnswerActionWalks(t *testing.T) {
	t.Parallel()
	colourOne := &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
	claudeOne := &wire.Question{ID: "toolu_q", Questions: colourFruits("toolu_q").Questions[:1]}
	colourNoOwn := &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{colourOne.Questions[0]}}
	colourNoOwn.Questions[0].NoOwn = true
	bothNoOwn := colourFruits("call_2")
	for i := range bothNoOwn.Questions {
		bothNoOwn.Questions[i].NoOwn = true
	}
	for _, c := range []struct {
		name, kind string
		held       *wire.Question
		frames     []string
		act        agents.QuestionAct
		reply      string
		sent       string
	}{
		{"next, held", "claude", colourFruits("toolu_q"), []string{"claude-rightleft-0-open.txt",
			"claude-rightleft-1-right.txt"}, agents.QuestionAct{Name: agents.ActionNext},
			"ANSWERED pj-rev (next: 1 keys)", "keys right"},
		{"next, no record", "claude", nil, []string{"claude-rightleft-0-open.txt", "claude-rightleft-1-right.txt"},
			agents.QuestionAct{Name: agents.ActionNext}, "ANSWERED pj-rev (next: 1 keys)", "keys right"},
		{"choose toggles a tick", "claude", colourFruits("toolu_q"), []string{"claude-rightleft-1-right.txt",
			"claude-rightleft-2-1.txt"}, agents.QuestionAct{Name: agents.ActionChoose, Digit: 1},
			"ANSWERED pj-rev (choose: 1 keys)", "keys 1"},
		{"back", "claude", colourFruits("toolu_q"), []string{"claude-rightleft-2-1.txt", "claude-rightleft-3-left.txt"},
			agents.QuestionAct{Name: agents.ActionBack}, "ANSWERED pj-rev (back: 1 keys)", "keys left"},
		{"choose answers a single choice", "claude", colourFruits("toolu_q"), []string{"claude-rightleft-3-left.txt",
			"claude-rightleft-4-2.txt"}, agents.QuestionAct{Name: agents.ActionChoose, Digit: 2},
			"ANSWERED pj-rev (choose: 1 keys)", "keys 2"},
		{"choose off the free row", "claude", claudeOne, []string{"claude-upfree-1-down3.txt", "claude-upfree-2-up.txt",
			"claude-upfree-3-2.txt=idle"}, agents.QuestionAct{Name: agents.ActionChoose, Digit: 2},
			"ANSWERED pj-rev (choose: 2 keys)", "keys up | keys 2"},
		{"text into a multi-select, then on", "claude", colourFruits("toolu_q"), []string{"claude-keys-3-3.txt",
			"claude-keys-4-text.txt", "claude-keys-5-down.txt", "claude-keys-6-enter.txt"},
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, "ANSWERED pj-rev (text: 3 keys)",
			"write Kiwi | keys down | keys enter"},
		{"text through agy's box, no record", "agy", nil, []string{"agy-writein-0-open.txt", "agy-writein-1-4.txt",
			"agy-writein-2-text.txt", "agy-writein-3-enter.txt=working"},
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, "ANSWERED pj-rev (text: 3 keys)",
			"keys 4 | write Purple | keys enter"},
		{"text through agy's box, held", "agy", colourOne, []string{"agy-writein-0-open.txt", "agy-writein-1-4.txt",
			"agy-writein-2-text.txt", "agy-writein-3-enter.txt=working"},
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, "ANSWERED pj-rev (text: 3 keys)",
			"keys 4 | write Purple | keys enter"},
		{"submit from the last question", "claude", colourFruits("toolu_q"), []string{"claude-keys-4-text.txt",
			"claude-keys-5-down.txt", "claude-keys-6-enter.txt", "claude-keys-7-enter2.txt=idle"},
			agents.QuestionAct{Name: agents.ActionSubmit}, "ANSWERED pj-rev (submit: 3 keys)",
			"keys down | keys enter | keys enter"},
		{"submit at the review, held", "claude", colourFruits("toolu_q"), []string{"claude-keys-6-enter.txt",
			"claude-keys-7-enter2.txt=idle"}, agents.QuestionAct{Name: agents.ActionSubmit},
			"ANSWERED pj-rev (submit: 1 keys)", "keys enter"},
		{"submit at the review, no record", "claude", nil, []string{"claude-keys-6-enter.txt",
			"claude-keys-7-enter2.txt=idle"}, agents.QuestionAct{Name: agents.ActionSubmit},
			"ANSWERED pj-rev (submit: 1 keys)", "keys enter"},
		{"choose the last option, custom answers off, held", "opencode", colourNoOwn, []string{
			"ownoff:opencode-textone-0-open.txt", "opencode-textone-3-enter.txt=working"},
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 3}, "ANSWERED pj-rev (choose: 1 keys)", "keys 3"},
		{"choose the last box, custom answers off, two questions, held", "opencode", bothNoOwn, []string{
			"ownoff:opencode-act-2-choose1-1.txt", "ownoff:opencode-act-3-choose3-3.txt"},
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 3}, "ANSWERED pj-rev (choose: 1 keys)", "keys 3"},
		{"go back from the review to the colour", "claude", colourFruits("toolu_q"), []string{"claude-keys-6-enter.txt",
			"claude-keys-5-down.txt", "claude-rightleft-3-left.txt"}, agents.QuestionAct{Name: agents.ActionGo, Step: 1},
			"ANSWERED pj-rev (go: 2 keys)", "keys left | keys left"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, c.held, probeFrames(t, c.frames...)...)
				if c.held != nil {
					r.waitProven(c.held.ID)
				}
				if reply, err := r.answerAction("a1", "pj-rev", c.act); err != nil || reply != c.reply {
					t.Fatalf("%s: %q, %v; want %q", c.act.Name, reply, err, c.reply)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != c.sent {
					t.Errorf("sent into w1:p6: %q; want %q", s, c.sent)
				}
			})
		})
	}
}

// An action's fact records the action, its digit and its text's length (never the text), the outcome and the reply;
// its call id repeated gets the stored reply and sends nothing again.
func TestAnswerActionFact(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrames(t, "claude-keys-3-3.txt",
			"claude-keys-4-text.txt", "claude-keys-5-down.txt", "claude-keys-6-enter.txt")...)
		const want = "ANSWERED pj-rev (text: 3 keys)"
		act := agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}
		if reply, err := r.answerAction("a1", "pj-rev", act); err != nil || reply != want {
			t.Fatalf("text: %q, %v; want %q", reply, err, want)
		}
		wantFact := event.OwnerAnswer{From: "owner", Agent: "pj-rev", Pane: "w1:p6", Action: agents.ActionText, Len: 4,
			Outcome: wire.AnswerDone, Source: wire.PromptWeb, Call: "a1", Reply: want}
		if f := r.ownerAnswers(); len(f) != 1 || !reflect.DeepEqual(f[0], wantFact) {
			t.Errorf("owner.answer facts %+v; want one %+v", f, wantFact)
		}
		for _, rec := range r.records() {
			if strings.Contains(string(rec.Data), "Kiwi") {
				t.Errorf("the log holds the action's text: %s %s", rec.Step, rec.Data)
			}
		}
		if again, err := r.answerAction("a1", "pj-rev", act); err != nil || again != want {
			t.Errorf("the repeated call: %q, %v; want the stored reply %q", again, err, want)
		}
		if s := r.sentInto("w1:p6"); len(s) != 3 {
			t.Errorf("the repeated call sent again: %q", s)
		}
	})
}

// An action is refused before any key, nothing sent and nothing recorded: gone (the pane not blocked; a screen with
// no question dialog its kind reads), no_text (a text where the screen takes none: Claude's review; the row's own rule:
// a multi-select's bare text on hc), mismatch (an action the read does not take: back on the first question, go to the
// step shown; a kind with no question reader; with no record, OpenCode's last option where custom answers are off, read
// as its free row), worker (a text to a lane worker).
func TestAnswerActionRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, kind, agent, status, screen string
		frames                            []string
		terminal                          string // the project's terminal kind ("": herdr's)
		act                               agents.QuestionAct
		code, why                         string
		noRecord                          bool
	}{
		{name: "the pane not blocked", kind: "claude", agent: "pj-rev", status: "working",
			frames: []string{"claude-rightleft-0-open.txt"}, act: agents.QuestionAct{Name: agents.ActionNext},
			code: wire.AnswerGone, why: "answer: pj-rev waits at no question (pane w1:p6 working): nothing is sent"},
		{name: "no question on screen", kind: "claude", agent: "pj-rev", screen: "claude-herdr-permission.txt",
			act: agents.QuestionAct{Name: agents.ActionChoose, Digit: 1}, code: wire.AnswerGone,
			why: "answer: pj-rev's screen shows no question dialog its kind (claude) reads: nothing is sent " +
				"(obor read pj-rev shows it)"},
		{name: "text at the review", kind: "claude", agent: "pj-rev", frames: []string{"claude-keys-6-enter.txt"},
			act: agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, code: wire.AnswerNoText,
			why: "answer: pj-rev's question takes no own answer on its screen now (claude on herdr): nothing is sent"},
		{name: "a bare text on hc", kind: "claude", agent: "pj-rev", frames: []string{"claude-keys-3-3.txt"},
			terminal: "hc",
			act:      agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, code: wire.AnswerNoText,
			why: "answer: pj-rev's question takes no own answer on its screen now (claude on hc): nothing is sent"},
		{name: "back on the first question", kind: "claude", agent: "pj-rev",
			frames: []string{"claude-rightleft-0-open.txt"}, act: agents.QuestionAct{Name: agents.ActionBack},
			code: wire.AnswerMismatch, why: "answer: pj-rev's dialog does not take back on its screen now: nothing is " +
				"sent (obor read pj-rev shows it)"},
		{name: "a kind with no reader", kind: "codex", agent: "pj-rev", screen: "codex-hc-question.txt",
			act: agents.QuestionAct{Name: agents.ActionChoose, Digit: 1}, code: wire.AnswerMismatch,
			why: "answer: pj-rev's kind (codex) reads no question dialog: nothing is sent (obor answer pj-rev <key>… " +
				"answers it)"},
		{name: "a text to a worker", kind: "claude", agent: "pj-l-01", frames: []string{"claude-keys-3-3.txt"},
			act: agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, code: wire.PromptWorker},
		{name: "go to the step shown", kind: "claude", agent: "pj-rev", frames: []string{"claude-rightleft-0-open.txt"},
			act: agents.QuestionAct{Name: agents.ActionGo, Step: 1}, code: wire.AnswerMismatch,
			why: "answer: pj-rev's dialog does not take go on its screen now: nothing is sent (obor read pj-rev shows it)"},
		{name: "the last option, custom answers off, no record", kind: "opencode", agent: "pj-rev", noRecord: true,
			frames: []string{"ownoff:opencode-textone-0-open.txt"}, act: agents.QuestionAct{Name: agents.ActionChoose,
				Digit: 3}, code: wire.AnswerMismatch, why: "answer: pj-rev's dialog does not take choose on its screen " +
				"now: nothing is sent (obor read pj-rev shows it)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				held := colourFruits("toolu_q")
				if c.noRecord {
					held = nil
				}
				r := questionRigOn(t, c.terminal, c.kind, held, probeFrames(t, c.frames...)...)
				if c.screen != "" {
					r.setScreen("w1:p6", dialogSample(t, c.screen))
				}
				if c.status != "" {
					r.setPane("w1:p6", func(p *port.Pane) { p.Status = c.status })
				}
				_, err := r.answerAction("a1", c.agent, c.act)
				if refusalCode(err) != c.code || c.why != "" && err.Error() != c.why {
					t.Fatalf("%s: %v (code %q); want %q with %q", c.act.Name, err, refusalCode(err), c.code, c.why)
				}
				for _, pane := range []string{"w1:p6", "w1:p1"} {
					if s := r.sentInto(pane); len(s) != 0 {
						t.Errorf("a refused action sent into %s: %q", pane, s)
					}
				}
				if f := r.ownerAnswers(); len(f) != 0 {
					t.Errorf("a refused action recorded %+v", f)
				}
			})
		})
	}
}

// An action takes the held record only while it is proven: OpenCode with custom answers off, its record (no own answer)
// held while serve sees the pane working, so no screen check proves it, and the terminal's own read blocked at the
// dialog. The status entry carries no question, and choose 3 goes the no-record way: the reader's free row is no option
// to choose (mismatch), nothing sent, nothing recorded; the proven record presses 3 (TestAnswerActionWalks).
func TestAnswerActionUnprovenRecord(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t, noCheck(), withConfig(testkit.Set("agents.roles.reviewer", ""), testkit.Set("web.control", "on")))
		r.guarded = true
		r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root))
		r.addPane(agentPane("w1:p6", "pj-rev", r.p.Root))
		r.start()
		r.setPane("w1:p6", func(p *port.Pane) { p.Agent = "opencode" })
		r.tt.SetFrames("w1:p6", probeFrames(t, "ownoff:opencode-textone-0-open.txt")...)
		r.statusEvent("w1:p6", "working", "opencode")
		r.waitFor("pj-rev working", func() bool { a, ok := r.revEntry(); return ok && a.Status == "working" })
		q := &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
			Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}, NoOwn: true}}}
		r.mustHold(q)
		r.setPane("w1:p6", func(p *port.Pane) { p.Status = "blocked" })
		r.passes()
		if got := r.revQuestion(); got != nil {
			t.Fatalf("precondition: the entry carries %+v; want none (the record is not proven)", got)
		}
		_, err := r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionChoose, Digit: 3})
		const why = "answer: pj-rev's dialog does not take choose on its screen now: nothing is sent (obor read pj-rev " +
			"shows it)"
		if refusalCode(err) != wire.AnswerMismatch || err.Error() != why {
			t.Fatalf("choose 3: %v (code %q); want %q with %q", err, refusalCode(err), wire.AnswerMismatch, why)
		}
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Errorf("an unproven record's action sent into w1:p6: %q", s)
		}
		if f := r.ownerAnswers(); len(f) != 0 {
			t.Errorf("a refused action recorded %+v", f)
		}
	})
}

// An action stops partial once keys went out: a key that does not take (no progress in walkWait: next, go), and submit
// that reaches a question other than the one it began on (it never walks past a question it cannot see answered); the
// reply is recorded with outcome partial.
func TestAnswerActionPartial(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		frames []string
		act    agents.QuestionAct
		reply  string
		sent   string
	}{
		{"no progress", []string{"claude-rightleft-0-open.txt"}, agents.QuestionAct{Name: agents.ActionNext},
			"PARTIAL pj-rev (next): next stopped: the screen showed no progress in 2s after action 1 (right)",
			"keys right"},
		{"submit at a question still open", []string{"claude-keys-3-3.txt", "claude-rightleft-3-left.txt"},
			agents.QuestionAct{Name: agents.ActionSubmit},
			"PARTIAL pj-rev (submit): submit stopped: question 1 is still open", "keys down"},
		{"go with no progress", []string{"claude-rightleft-1-right.txt"}, agents.QuestionAct{Name: agents.ActionGo,
			Step: 1}, "PARTIAL pj-rev (go): go stopped: the screen showed no progress in 2s after action 1 (left)",
			"keys left"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrames(t, c.frames...)...)
				r.waitProven("toolu_q")
				if reply, err := r.answerAction("a1", "pj-rev", c.act); err != nil || reply != c.reply {
					t.Fatalf("%s: %q, %v; want %q", c.act.Name, reply, err, c.reply)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != c.sent {
					t.Errorf("sent into w1:p6: %q; want %q", s, c.sent)
				}
				if f := r.ownerAnswers(); len(f) != 1 || f[0].Outcome != wire.AnswerPartial || f[0].Reply != c.reply {
					t.Errorf("owner.answer facts %+v; want one partial with the reply", f)
				}
			})
		})
	}
}

// pressBetween makes a press in the terminal between the walk's first and second key: once the first key went out and
// the walk's poll read the pane (and then its screen, the frame the key left), the next read of the pane (the second
// key's own read) finds the screen at frame, so that key's check sees a dialog other than the one it was decided on.
func pressBetween(r *loopRig, frame testkit.Frame) { pressAfter(r, 1, frame) }

// pressAfter is pressBetween after the walk's sends-th send (a key or a write) instead of its first.
func pressAfter(r *loopRig, sends int, frame testkit.Frame) {
	panes := 0
	r.tt.Before(func(c testkit.Call) error {
		if c.Op != testkit.OpPane || c.Pane != "w1:p6" ||
			len(r.tt.Calls(testkit.OpKeys))+len(r.tt.Calls(testkit.OpWrite)) != sends {
			return nil
		}
		if panes++; panes == 2 {
			r.tt.SetScreen("w1:p6", frame.Screen)
		}
		return nil
	})
}

// A press in the terminal between two of the walk's keys ends it partial, the second key never sent: the form's walk
// (the owner ticks Apple after the colour's digit went in) and an action's (the owner moves the cursor back up after
// submit's Down) alike.
func TestAnswerPressBetweenKeysIsPartial(t *testing.T) {
	t.Parallel()
	t.Run("form", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := questionRig(t, "claude", colourFruits("toolu_q"), claudeWalk(t)...)
			pressBetween(r, probeFrame(t, "claude-keys-2-1.txt", ""))
			const want = "PARTIAL pj-rev (question toolu_q): not all answers went in: action 2 (1) at question 2 was " +
				"not sent: the dialog moved since the screen was read"
			if reply, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || reply != want {
				t.Fatalf("answer: %q, %v; want %q", reply, err, want)
			}
			if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 2" {
				t.Errorf("sent into w1:p6: %q; want the first key alone", s)
			}
		})
	})
	t.Run("action", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrames(t, "claude-keys-4-text.txt",
				"claude-keys-5-down.txt", "claude-keys-6-enter.txt")...)
			r.waitProven("toolu_q")
			pressBetween(r, probeFrame(t, "claude-keys-4-text.txt", ""))
			const want = "PARTIAL pj-rev (submit): submit stopped: action 2 (enter) was not sent: the dialog moved " +
				"since the screen was read"
			if reply, err := r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionSubmit}); err != nil ||
				reply != want {
				t.Fatalf("submit: %q, %v; want %q", reply, err, want)
			}
			if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys down" {
				t.Errorf("sent into w1:p6: %q; want the first key alone", s)
			}
		})
	})
}

// edited is probe capture name as a frame with old replaced by new once (the owner's edit in the terminal).
func edited(t *testing.T, name, old, new string) testkit.Frame {
	t.Helper()
	f := probeFrame(t, name, "")
	if strings.Count(f.Screen, old) != 1 {
		t.Fatalf("precondition: %s holds %q %d times; want once", name, old, strings.Count(f.Screen, old))
	}
	f.Screen = strings.Replace(f.Screen, old, new, 1)
	return f
}

// An edit in the terminal between two of the walk's keys ends it partial, the next key never sent, though that key is
// the one the walk would send anyway: a tick toggled between two Downs of Claude's submit (RV-352's probe), an own text
// typed between two Downs of next, and the own text's tick taken off between the form's write and its Down.
func TestAnswerEditBetweenKeysIsPartial(t *testing.T) {
	t.Parallel()
	steps := []string{"claude-act-5-text-text6-enter.txt", "claude-act-6-submit-down.txt",
		"claude-act-7-submit-down.txt", "claude-act-8-submit-down.txt", "claude-act-9-submit-down.txt",
		"claude-act-10-submit-enter.txt", "claude-act-11-submit-enter.txt=idle"}
	for _, c := range []struct {
		name   string
		frames func(*testing.T) []testkit.Frame
		sends  int
		edit   func(*testing.T) testkit.Frame
		walk   func(*loopRig) (string, error)
		reply  string
		sent   string
	}{
		{"a tick toggled between Downs of submit", func(t *testing.T) []testkit.Frame {
			return probeFrames(t, steps...)
		}, 1, func(t *testing.T) testkit.Frame {
			return edited(t, "claude-act-6-submit-down.txt", "❯ 2. [ ] Banana", "❯ 2. [✔] Banana")
		}, func(r *loopRig) (string, error) {
			return r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionSubmit})
		}, "PARTIAL pj-rev (submit): submit stopped: action 2 (down) was not sent: the dialog moved since the screen " +
			"was read", "keys down"},
		{"a typed text between Downs of next", func(t *testing.T) []testkit.Frame {
			return probeFrames(t, steps...)
		}, 1, func(t *testing.T) testkit.Frame {
			return edited(t, "claude-act-6-submit-down.txt", "  4. [ ] Type something", "  4. [✔] Kiwi")
		}, func(r *loopRig) (string, error) {
			return r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionNext})
		}, "PARTIAL pj-rev (next): next stopped: action 2 (down) was not sent: the dialog moved since the screen was read",
			"keys down"},
		{"the form: a tick changed on the second question", claudeWalk, 4, func(t *testing.T) testkit.Frame {
			return edited(t, "claude-keys-4-text.txt", "❯ 4. [✔] Kiwi", "❯ 4. [ ] Kiwi")
		}, func(r *loopRig) (string, error) {
			return r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi)
		}, "PARTIAL pj-rev (question toolu_q): not all answers went in: action 5 (down) at question 2 was not sent: the " +
			"dialog moved since the screen was read", "keys 2 | keys 1 | keys 3 | write Kiwi"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, "claude", colourFruits("toolu_q"), c.frames(t)...)
				r.waitProven("toolu_q")
				pressAfter(r, c.sends, c.edit(t))
				if reply, err := c.walk(r); err != nil || reply != c.reply {
					t.Fatalf("walk: %q, %v; want %q", reply, err, c.reply)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != c.sent {
					t.Errorf("sent into w1:p6: %q; want %q", s, c.sent)
				}
				if f := r.ownerAnswers(); len(f) != 1 || f[0].Outcome != wire.AnswerPartial || f[0].Reply != c.reply {
					t.Errorf("owner.answer facts %+v; want one partial with the reply", f)
				}
			})
		})
	}
}

// agyAsked is a two-question call as agy's hook posts it (no headers): the colour and the fruits in order, or the
// fruits first (fruitsFirst).
func agyAsked(fruitsFirst bool) *wire.Question {
	q := colourFruits("call_9")
	q.Questions[0].Header, q.Questions[1].Header = "", ""
	if fruitsFirst {
		q.Questions[0], q.Questions[1] = q.Questions[1], q.Questions[0]
	}
	return q
}

// revRecord is serve's answer record on pj-rev's status entry, as a test names it (answeredOf's words).
func (r *loopRig) revRecord() string {
	a, _ := r.revEntry()
	if a.QuestionAnswered == nil {
		return "none"
	}
	var out []string
	for _, b := range a.QuestionAnswered {
		switch {
		case b == nil:
			out = append(out, "absent")
		case *b:
			out = append(out, "true")
		default:
			out = append(out, "false")
		}
	}
	return "[" + strings.Join(out, " ") + "]"
}

// agyNext walks next from agy's first question (its first frame) to the second, as serve's action: the record reads
// the first question false (left with no answer).
func agyNext(t *testing.T, r *loopRig) {
	t.Helper()
	if reply, err := r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionNext}); err != nil ||
		reply != "ANSWERED pj-rev (next: 1 keys)" {
		t.Fatalf("next: %q, %v; want one key", reply, err)
	}
	if got := r.revRecord(); got != "[false absent]" {
		t.Fatalf("precondition: the record after next reads %s; want [false absent]", got)
	}
}

// An action that ends the dialog is refused unanswered, nothing sent by it, while a question other than the one shown
// reads answered false: Claude's submit from the fruits with the colour's tab `☐`; on agy, whose frames mark no
// question answered, by serve's record (serve's next left the first question with no answer, its key the one sent): a
// choice on its last question when that is a single choice (its digit submits), an own text on its last question (its
// box's Enter submits).
func TestAnswerActionUnanswered(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, kind string
		held       *wire.Question
		frames     []string
		next       bool // serve's next first (agyNext)
		act        agents.QuestionAct
	}{
		{"Claude's submit", "claude", colourFruits("toolu_q"), []string{"claude-rightleft-1-right.txt"}, false,
			agents.QuestionAct{Name: agents.ActionSubmit}},
		{"agy's choice on the last single choice", "agy", agyAsked(true), []string{"agy-rulefirst-0-open.txt",
			"agy-rulefirst-3-right.txt", "agy-rulefirst-4-2.txt=working"}, true,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 2}},
		{"agy's own text on the last question", "agy", agyAsked(false), []string{"agy-act-0-open.txt",
			"agy-act-1-next-right.txt", "agy-act-5-text-4.txt"}, true,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, c.held, probeFrames(t, c.frames...)...)
				r.waitProven(c.held.ID)
				sent, facts := "", 0
				if c.next {
					agyNext(t, r)
					sent, facts = "keys right", 1
				}
				_, err := r.answerAction("a2", "pj-rev", c.act)
				want := "answer: pj-rev's dialog has no answer at step 1, and " + c.act.Name + " would send it without " +
					"one: nothing is sent"
				if refusalCode(err) != wire.AnswerUnanswered || err.Error() != want {
					t.Fatalf("%s: %v (code %q); want %q with %q", c.act.Name, err, refusalCode(err),
						wire.AnswerUnanswered, want)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != sent {
					t.Errorf("sent into w1:p6: %q; want %q", s, sent)
				}
				if f := r.ownerAnswers(); len(f) != facts {
					t.Errorf("owner.answer facts %+v; want none for the refused action", f)
				}
			})
		})
	}
}

// The step shown is judged by what the closing action does: submit gives it no answer, so a shown step that reads none
// refuses it unanswered at that step, nothing sent by it (agy's empty last multi-select after the colour chosen: its
// Enter is Submit All; Claude's and OpenCode's empty fruits, a forward walk to their last step); a closing choose
// answers it (agy's last single choice after the fruits ticked: its digit submits); submit on a shown step with a tick
// goes (OpenCode's fruits ticked: Tab to its Submit page, Enter).
func TestAnswerActionShownUnanswered(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, kind string
		held       *wire.Question
		frames     []string
		before     []agents.QuestionAct // actions walked first, each answered
		record     string               // serve's record after them (revRecord)
		act        agents.QuestionAct
		refused    int    // the step the refusal names (0: the action goes)
		reply      string // the action's reply where it goes
		sent       string // every key sent into the pane
	}{
		{"agy's submit on its empty last multi-select", "agy", agyAsked(false), []string{"agy-left-0-open.txt",
			"agy-left-1-1.txt"}, []agents.QuestionAct{{Name: agents.ActionChoose, Digit: 1}}, "[true absent]",
			agents.QuestionAct{Name: agents.ActionSubmit}, 2, "", "keys 1"},
		{"agy's choose on its last single choice", "agy", agyAsked(true), []string{"agy-rulefirst-0-open.txt",
			"agy-rulefirst-1-1.txt", "agy-rulefirst-3-right.txt", "agy-rulefirst-4-2.txt=working"},
			[]agents.QuestionAct{{Name: agents.ActionChoose, Digit: 1}, {Name: agents.ActionNext}}, "[true absent]",
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 2}, 0, "ANSWERED pj-rev (choose: 1 keys)",
			"keys 1 | keys right | keys 2"},
		{"Claude's submit from its empty last question", "claude", colourFruits("toolu_q"),
			[]string{"claude-keys-1-2.txt"}, nil, "none", agents.QuestionAct{Name: agents.ActionSubmit}, 2, "", ""},
		{"OpenCode's submit from its empty last question", "opencode", colourFruits("call_1"),
			[]string{"opencode-keys-1-2.txt"}, nil, "none", agents.QuestionAct{Name: agents.ActionSubmit}, 2, "", ""},
		{"OpenCode's submit from its ticked last question", "opencode", colourFruits("call_1"),
			[]string{"opencode-act-3-choose3-3.txt", "opencode-act-8-submit-tab.txt",
				"opencode-act-9-submit-enter.txt=working"}, nil, "none", agents.QuestionAct{Name: agents.ActionSubmit}, 0,
			"ANSWERED pj-rev (submit: 2 keys)", "keys tab | keys enter"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, c.held, probeFrames(t, c.frames...)...)
				r.waitProven(c.held.ID)
				for i, b := range c.before {
					if _, err := r.answerAction(fmt.Sprintf("b%d", i), "pj-rev", b); err != nil {
						t.Fatalf("precondition: %s: %v", b.Name, err)
					}
				}
				if got := r.revRecord(); got != c.record {
					t.Fatalf("precondition: the record reads %s; want %s", got, c.record)
				}
				facts := len(r.ownerAnswers())
				reply, err := r.answerAction("a1", "pj-rev", c.act)
				switch {
				case c.refused > 0:
					want := fmt.Sprintf("answer: pj-rev's dialog has no answer at step %d, and %s would send it without "+
						"one: nothing is sent", c.refused, c.act.Name)
					if refusalCode(err) != wire.AnswerUnanswered || err.Error() != want {
						t.Fatalf("%s: %q, %v (code %q); want %q with %q", c.act.Name, reply, err, refusalCode(err),
							wire.AnswerUnanswered, want)
					}
					if f := r.ownerAnswers(); len(f) != facts {
						t.Errorf("owner.answer facts %+v; want none for the refused action", f[facts:])
					}
				case err != nil || reply != c.reply:
					t.Fatalf("%s: %q, %v; want %q", c.act.Name, reply, err, c.reply)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != c.sent {
					t.Errorf("sent into w1:p6: %q; want %q", s, c.sent)
				}
			})
		})
	}
}

// Serve's answer record of a held question on agy (memory only, on the status entry while the record is proven): a
// choice on a single choice that moved on sets it true; next leaving a question with no answer sets it false; a
// walk's first read that shows another step than serve's last walk ended on clears it (the terminal moved the
// dialog), though that action is then refused; it ends with the record (the agent's turn ended it, and a new hold
// of the same question starts with none). Claude, whose tabs mark each question, keeps none.
func TestAnswerRecord(t *testing.T) {
	t.Parallel()
	t.Run("set true", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			q := agyAsked(false)
			r := questionRig(t, "agy", q, probeFrames(t, "agy-left-0-open.txt", "agy-left-1-1.txt")...)
			r.waitProven(q.ID)
			if got := r.revRecord(); got != "none" {
				t.Fatalf("precondition: a record %s before any action", got)
			}
			if reply, err := r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionChoose, Digit: 1}); err != nil ||
				reply != "ANSWERED pj-rev (choose: 1 keys)" {
				t.Fatalf("choose 1: %q, %v; want one key", reply, err)
			}
			if got := r.revRecord(); got != "[true absent]" {
				t.Errorf("the record after choose reads %s; want [true absent]", got)
			}
		})
	})
	t.Run("set false", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			q := agyAsked(false)
			r := questionRig(t, "agy", q, probeFrames(t, "agy-act-0-open.txt", "agy-act-1-next-right.txt")...)
			r.waitProven(q.ID)
			agyNext(t, r)
		})
	})
	t.Run("cleared by a terminal move", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			q := agyAsked(false)
			r := questionRig(t, "agy", q, probeFrames(t, "agy-act-0-open.txt", "agy-act-1-next-right.txt")...)
			r.waitProven(q.ID)
			agyNext(t, r)
			r.setScreen("w1:p6", probeFrame(t, "agy-act-4-back-left.txt", "").Screen) // Left pressed in the terminal
			if _, err := r.answerAction("a2", "pj-rev", agents.QuestionAct{Name: agents.ActionBack}); refusalCode(err) !=
				wire.AnswerMismatch {
				t.Fatalf("back on the first question: %v; want mismatch", err)
			}
			if got := r.revRecord(); got != "none" {
				t.Errorf("the record after the terminal moved reads %s; want none", got)
			}
		})
	})
	t.Run("dropped with the record", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			q := agyAsked(false)
			r := questionRig(t, "agy", q, probeFrames(t, "agy-act-0-open.txt", "agy-act-1-next-right.txt")...)
			r.waitProven(q.ID)
			agyNext(t, r)
			if _, err := r.ask(&wire.TurnReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: "pj-rev", Role: "reviewer"},
				Ended: true}); err != nil {
				t.Fatalf("turn: %v", err)
			}
			if a, _ := r.revEntry(); a.Question != nil || a.Asked == nil || a.Asked.ID != q.ID {
				t.Fatalf("precondition: after the turn the entry carries %+v, asked %+v; want no question, %s ended",
					a.Question, a.Asked, q.ID)
			}
			r.mustHold(q)
			r.waitProven(q.ID)
			if got := r.revRecord(); got != "none" {
				t.Errorf("the record of the new hold reads %s; want none", got)
			}
		})
	})
	t.Run("Claude keeps none", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrames(t, "claude-rightleft-0-open.txt",
				"claude-rightleft-1-right.txt")...)
			r.waitProven("toolu_q")
			if reply, err := r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionNext}); err != nil ||
				reply != "ANSWERED pj-rev (next: 1 keys)" {
				t.Fatalf("next: %q, %v; want one key", reply, err)
			}
			if got := r.revRecord(); got != "none" {
				t.Errorf("Claude's record after next reads %s; want none", got)
			}
		})
	})
}
