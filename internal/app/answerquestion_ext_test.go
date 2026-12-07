package app_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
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

// greenApplesCherriesKiwi is the probe's answer to colourFruits: Green, then Apple and Cherry and the own text Kiwi.
var greenApplesCherriesKiwi = []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}, Text: "Kiwi"}}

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

// claudeWalk is Claude's two-question probe walk as frames: each capture, the next one shown per key or write, the
// dialog closed (pj-rev idle) after the review's Enter.
func claudeWalk(t *testing.T) []testkit.Frame {
	var fs []testkit.Frame
	for _, n := range []string{"0-open", "1-2", "2-1", "3-3", "4-text", "5-down", "6-enter"} {
		fs = append(fs, probeFrame(t, "claude-keys-"+n+".txt", ""))
	}
	return append(fs, probeFrame(t, "claude-keys-7-enter2.txt", "idle"))
}

// questionRig is promptRig with web.control on and pj-rev (w1:p6, kind) blocked at a question whose screens are frames
// (the observed row told), holding q when q is not nil.
func questionRig(t *testing.T, kind string, q *wire.Question, frames ...testkit.Frame) *loopRig {
	t.Helper()
	return questionRigOn(t, nil, kind, q, frames...)
}

// questionRigOn is questionRig with the config's edits (a project's terminal) beside web.control on.
func questionRigOn(t *testing.T, edits []func(map[string]any), kind string, q *wire.Question,
	frames ...testkit.Frame) *loopRig {
	t.Helper()
	edits = append(edits, testkit.Set("agents.roles.reviewer", ""), testkit.Set("web.control", "on"))
	r := newLoopRig(t, noCheck(), withConfig(edits...))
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

// answerQuestion is obor web's form answer to agent's question id.
func (r *loopRig) answerQuestion(callID, agent, id string, answers []agents.QuestionAnswer) (string, error) {
	return r.ask(&wire.AnswerReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: agent, CallID: callID}, Question: id,
		Answers: answers, Source: wire.PromptWeb})
}

// The walk answers Claude's two questions one action at a time, each decided on the screen the last one left: the
// colour's digit, the fruits' digits, the own text typed bare, Down to Submit, Enter, then Enter at the review; the
// dialog closing after that last step is done. The fact records the question's id, each question's chosen options and
// own text's length, and the outcome.
func TestAnswerQuestionDone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), claudeWalk(t)...)
		const want = "ANSWERED pj-rev (question toolu_q: 7 actions)"
		if reply, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || reply != want {
			t.Fatalf("answer: %q, %v; want %q", reply, err, want)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 2 | keys 1 | keys 3 | write Kiwi | keys down | keys enter | keys enter" {
			t.Errorf("sent into w1:p6: %q; want the walk's seven actions in order", s)
		}
		wantFact := event.OwnerAnswer{From: "owner", Agent: "pj-rev", Pane: "w1:p6", Question: "toolu_q",
			Answers: []event.AnswerChoice{{Options: []int{1}}, {Options: []int{0, 2}, Len: 4}}, Outcome: wire.AnswerDone,
			Source: wire.PromptWeb, Call: "q1", Reply: want}
		if f := r.ownerAnswers(); len(f) != 1 || !reflect.DeepEqual(f[0], wantFact) {
			t.Errorf("owner.answer facts %+v; want one %+v", f, wantFact)
		}
	})
}

// A terminal that reads Claude done from the own text on (herdr once Kiwi is typed into the Fruits tab) while the
// dialog is still up does not stop the walk: each read of the pane takes the dialog on its screen as blocked, so Down,
// Enter and the review's Enter go out and the walk is done in its seven actions.
func TestAnswerQuestionDoneWhileTerminalReadsDone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		fs := claudeWalk(t)
		fs[4].Status = "done" // claude-keys-4-text.txt, the frame after the own text's write
		r := questionRig(t, "claude", colourFruits("toolu_q"), fs...)
		const want = "ANSWERED pj-rev (question toolu_q: 7 actions)"
		if reply, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || reply != want {
			t.Fatalf("answer: %q, %v; want %q", reply, err, want)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 2 | keys 1 | keys 3 | write Kiwi | keys down | keys enter | keys enter" {
			t.Errorf("sent into w1:p6: %q; want the walk's seven actions in order", s)
		}
	})
}

// The fact of a question's answer carries the own text's length, never the text: agy's write-in answered with Purple
// (its digit, the text, then Enter) leaves no Purple anywhere in the log.
func TestAnswerQuestionFactHasNoText(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		colour := &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
			Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
		r := questionRig(t, "agy", colour, probeFrame(t, "agy-writein-0-open.txt", ""),
			probeFrame(t, "agy-writein-1-4.txt", ""), probeFrame(t, "agy-writein-2-text.txt", ""),
			probeFrame(t, "agy-writein-3-enter.txt", "working"))
		reply, err := r.answerQuestion("q1", "pj-rev", "call_1", []agents.QuestionAnswer{{Text: "Purple"}})
		if err != nil || reply != "ANSWERED pj-rev (question call_1: 3 actions)" {
			t.Fatalf("answer: %q, %v; want done in 3 actions", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4 | write Purple | keys enter" {
			t.Errorf("sent into w1:p6: %q; want the write-in's digit, the text, then Enter", s)
		}
		f := r.ownerAnswers()
		if len(f) != 1 || len(f[0].Answers) != 1 || f[0].Answers[0].Len != 6 || f[0].Answers[0].Options != nil {
			t.Fatalf("owner.answer facts %+v; want one with the text's length 6 and no option", f)
		}
		for _, rec := range r.records() {
			if strings.Contains(string(rec.Data), "Purple") {
				t.Errorf("the log holds the answer's text: %s %s", rec.Step, rec.Data)
			}
		}
	})
}

// On a terminal that types text only with Enter (hc) the write-in's text goes with its Enter, the box's next action, in
// one: two actions, done.
func TestAnswerQuestionEnterOnlyTerminal(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		colour := &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
			Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
		r := questionRigOn(t, []func(map[string]any){testkit.Set("project.terminal", "hc")}, "agy", colour,
			probeFrame(t, "agy-writein-0-open.txt", ""), probeFrame(t, "agy-writein-1-4.txt", ""),
			probeFrame(t, "agy-writein-3-enter.txt", "working"))
		reply, err := r.answerQuestion("q1", "pj-rev", "call_1", []agents.QuestionAnswer{{Text: "Purple"}})
		if err != nil || reply != "ANSWERED pj-rev (question call_1: 2 actions)" {
			t.Fatalf("answer: %q, %v; want done in 2 actions", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4 | write Purple +enter" {
			t.Errorf("sent into w1:p6: %q; want the write-in's digit, then the text with Enter", s)
		}
	})
}

// agyColour is agy's one-question write-in call; agyWorkingRig is its pane at the captured frames, the digit's frame
// read as working (herdr can read agy's open dialog so), then the text, then the closed dialog after the Enter.
func agyColour() *wire.Question {
	return &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
}

func agyWorkingRig(t *testing.T) *loopRig {
	return questionRig(t, "agy", agyColour(), probeFrame(t, "agy-writein-0-open.txt", ""),
		probeFrame(t, "agy-writein-1-4.txt", "working"), probeFrame(t, "agy-writein-2-text.txt", ""),
		probeFrame(t, "agy-writein-3-enter.txt", "working"))
}

// A status that leaves blocked while the screen still shows the question (herdr can read agy's open dialog as working)
// does not close the dialog: the walk waits for the pane to read blocked again before its next action, which then
// goes out; here the pane is blocked again two polls after the first key, and the walk is done in its three actions.
func TestAnswerQuestionStatusBrieflyNotBlockedWaits(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := agyWorkingRig(t)
		r.tt.Before(func(c testkit.Call) error {
			if c.Op == testkit.OpKeys && c.Pane == "w1:p6" && len(r.tt.Calls(testkit.OpKeys)) == 1 {
				time.AfterFunc(250*time.Millisecond, func() {
					r.setPane("w1:p6", func(p *port.Pane) { p.Status = "blocked" })
				})
			}
			return nil
		})
		reply, err := r.answerQuestion("q1", "pj-rev", "call_1", []agents.QuestionAnswer{{Text: "Purple"}})
		if err != nil || reply != "ANSWERED pj-rev (question call_1: 3 actions)" {
			t.Fatalf("answer: %q, %v; want done in 3 actions", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4 | write Purple | keys enter" {
			t.Errorf("sent into w1:p6: %q; want the write-in's three actions in order", s)
		}
	})
}

// A pane that stays not blocked through the whole wait while the dialog is up ends the walk partial: the reply says
// the agent stopped reading as blocked, and nothing goes out after the refused action.
func TestAnswerQuestionStatusLastingNotBlockedIsPartial(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := agyWorkingRig(t)
		start := time.Now()
		reply, err := r.answerQuestion("q1", "pj-rev", "call_1", []agents.QuestionAnswer{{Text: "Purple"}})
		if err != nil || !strings.HasPrefix(reply, "PARTIAL pj-rev (question call_1): not all answers went in: action 2 ") ||
			!strings.Contains(reply, "was not sent: the agent stopped reading as blocked for 2s") {
			t.Fatalf("answer: %q, %v; want partial at action 2, not sent, the agent stopped reading as blocked", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4" {
			t.Errorf("sent into w1:p6: %q; want the write-in's digit alone", s)
		}
		if d := time.Since(start); d < 2*time.Second {
			t.Errorf("the walk gave up after %s; want it to wait out 2s", d)
		}
	})
}

// A dialog that closed (no question on screen, the pane not blocked) is done as before, without the wait: the walk
// takes its polls only.
func TestAnswerQuestionClosedDialogDoesNotWait(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "agy", agyColour(), probeFrame(t, "agy-writein-0-open.txt", ""),
			probeFrame(t, "agy-writein-1-4.txt", ""), probeFrame(t, "agy-writein-2-text.txt", ""),
			probeFrame(t, "agy-writein-3-enter.txt", "working"))
		start := time.Now()
		reply, err := r.answerQuestion("q1", "pj-rev", "call_1", []agents.QuestionAnswer{{Text: "Purple"}})
		if err != nil || reply != "ANSWERED pj-rev (question call_1: 3 actions)" {
			t.Fatalf("answer: %q, %v; want done in 3 actions", reply, err)
		}
		if d := time.Since(start); d >= 2*time.Second {
			t.Errorf("the walk took %s; want no wait for a closed dialog", d)
		}
	})
}

// The first action with the pane not blocked is gone, nothing sent and no wait, on agy as on Claude.
func TestAnswerQuestionFirstActionNotBlockedIsGone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := agyWorkingRig(t)
		r.setPane("w1:p6", func(p *port.Pane) { p.Status = "working" })
		start := time.Now()
		_, err := r.answerQuestion("q1", "pj-rev", "call_1", []agents.QuestionAnswer{{Text: "Purple"}})
		if refusalCode(err) != wire.AnswerGone {
			t.Fatalf("answer: %v (code %q); want gone", err, refusalCode(err))
		}
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Errorf("a refused answer sent %q", s)
		}
		if d := time.Since(start); d >= time.Second {
			t.Errorf("the refusal took %s; want no wait", d)
		}
	})
}

// gone, nothing sent and nothing recorded: no question held, another question's id, or the question's pane no longer
// blocked at the walk's first read.
func TestAnswerQuestionGone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		held   *wire.Question
		status string // the pane's status at the walk's read
		why    string
	}{
		{"no question held", nil, "", "answer: pj-rev holds no question toolu_q (answered, dismissed or replaced): " +
			"nothing is sent"},
		{"another question", colourFruits("toolu_other"), "", "answer: pj-rev holds no question toolu_q (answered, " +
			"dismissed or replaced): nothing is sent"},
		{"the pane not blocked", colourFruits("toolu_q"), "working", "answer: pj-rev's question toolu_q is not up " +
			"(pane w1:p6 working): nothing is sent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, "claude", c.held, claudeWalk(t)...)
				if c.status != "" {
					r.setPane("w1:p6", func(p *port.Pane) { p.Status = c.status })
				}
				_, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi)
				if refusalCode(err) != wire.AnswerGone || err.Error() != c.why {
					t.Fatalf("answer: %v (code %q); want gone with %q", err, refusalCode(err), c.why)
				}
				if s := r.sentInto("w1:p6"); len(s) != 0 {
					t.Errorf("a refused answer sent %q", s)
				}
				if f := r.ownerAnswers(); len(f) != 0 {
					t.Errorf("a refused answer recorded %+v", f)
				}
			})
		})
	}
}

// mismatch, nothing sent: the screen shows the question's second tab (the owner began in the terminal).
func TestAnswerQuestionMismatch(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrame(t, "claude-keys-1-2.txt", ""))
		_, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi)
		const why = "answer: pj-rev's screen does not show its question toolu_q at its first question, untouched: " +
			"nothing is sent (obor read pj-rev shows it)"
		if refusalCode(err) != wire.AnswerMismatch || err.Error() != why {
			t.Fatalf("answer: %v (code %q); want mismatch with %q", err, refusalCode(err), why)
		}
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Errorf("a refused answer sent %q", s)
		}
	})
}

// busy, nothing sent by it: a second answer (another call id), a keys-face action or plain keys while a walk into the
// same agent runs; the first walk then completes.
func TestAnswerQuestionBusy(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), claudeWalk(t)...)
		entered, release := make(chan struct{}), make(chan struct{})
		r.tt.Before(func(c testkit.Call) error {
			if c.Op == testkit.OpKeys && c.Pane == "w1:p6" && len(r.tt.Calls(testkit.OpKeys)) == 1 {
				close(entered)
				<-release
			}
			return nil
		})
		first := make(chan error, 1)
		go func() {
			_, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi)
			first <- err
		}()
		<-entered
		_, err := r.answerQuestion("q2", "pj-rev", "toolu_q", greenApplesCherriesKiwi)
		const why = "answer: another answer is walking pj-rev's dialog: nothing is sent"
		if refusalCode(err) != wire.AnswerBusy || err.Error() != why {
			t.Errorf("the second answer: %v (code %q); want busy with %q", err, refusalCode(err), why)
		}
		if _, err := r.answerAction("q3", "pj-rev", agents.QuestionAct{Name: agents.ActionNext}); refusalCode(err) !=
			wire.AnswerBusy || err.Error() != why {
			t.Errorf("an action during the walk: %v (code %q); want busy with %q", err, refusalCode(err), why)
		}
		if _, err := r.dialogAnswer("q4", "pj-rev", wire.PromptCLI, []string{"1"}, ""); refusalCode(err) !=
			wire.AnswerBusy || err.Error() != why {
			t.Errorf("keys during the walk: %v (code %q); want busy with %q", err, refusalCode(err), why)
		}
		if n := len(r.tt.Calls(testkit.OpKeys)); n != 1 {
			t.Errorf("%d key presses while the first walk waits; want its one", n)
		}
		close(release)
		if err := <-first; err != nil {
			t.Errorf("the first walk: %v; want done", err)
		}
		if s := r.sentInto("w1:p6"); len(s) != 7 {
			t.Errorf("sent into w1:p6: %q; want the first walk's seven actions only", s)
		}
	})
}

// partialRig is pj-rev's question whose screen shows no progress after the first key (no frame follows the first).
func partialRig(t *testing.T) *loopRig {
	return questionRig(t, "claude", colourFruits("toolu_q"), probeFrame(t, "claude-keys-0-open.txt", ""))
}

// partialReply is the partial walk's reply after one key and no progress.
const partialReply = "PARTIAL pj-rev (question toolu_q): not all answers went in: the screen showed no progress in 2s " +
	"after action 1 (2) at question 1"

// A key that does not take (the screen unchanged walkWait after it) ends the walk partial: the key went once, never
// again, and the reply is recorded with outcome partial.
func TestAnswerQuestionPartialOnNoProgress(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := partialRig(t)
		if reply, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || reply != partialReply {
			t.Fatalf("answer: %q, %v; want %q", reply, err, partialReply)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 2" {
			t.Errorf("sent into w1:p6: %q; want the one key, never again", s)
		}
		if f := r.ownerAnswers(); len(f) != 1 || f[0].Outcome != wire.AnswerPartial || f[0].Reply != partialReply {
			t.Errorf("owner.answer facts %+v; want one partial with the reply", f)
		}
	})
}

// A partial walk's call id repeated gets its stored reply and sends nothing: keys went out the first time.
func TestAnswerQuestionRepeatedCallSendsNothing(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := partialRig(t)
		if reply, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || reply != partialReply {
			t.Fatalf("precondition: answer %q, %v; want %q", reply, err, partialReply)
		}
		sent := len(r.sentInto("w1:p6"))
		if again, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || again != partialReply {
			t.Errorf("the repeated call: %q, %v; want the stored reply %q", again, err, partialReply)
		}
		if s := r.sentInto("w1:p6"); len(s) != sent {
			t.Errorf("the repeated call sent again: %q", s)
		}
	})
}

// The dialog closing after an action that could not end it (the first question's digit of two) is partial.
func TestAnswerQuestionPartialOnEarlyClose(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrame(t, "claude-keys-0-open.txt", ""),
			probeFrame(t, "claude-keys-7-enter2.txt", "idle"))
		const want = "PARTIAL pj-rev (question toolu_q): not all answers went in: the dialog closed after action 1 (2) " +
			"at question 1 of 2"
		if reply, err := r.answerQuestion("q1", "pj-rev", "toolu_q", greenApplesCherriesKiwi); err != nil || reply != want {
			t.Fatalf("answer: %q, %v; want %q", reply, err, want)
		}
		if f := r.ownerAnswers(); len(f) != 1 || f[0].Outcome != wire.AnswerPartial {
			t.Errorf("owner.answer facts %+v; want one partial", f)
		}
	})
}

// A lane worker takes keys only: an answer with an own text to its question is refused (worker), nothing sent.
func TestAnswerQuestionWorkerTextRefused(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), claudeWalk(t)...)
		_, err := r.answerQuestion("q1", "pj-l-01", "toolu_q", greenApplesCherriesKiwi)
		if refusalCode(err) != wire.PromptWorker {
			t.Fatalf("answer to a worker with a text: %v (code %q); want %q", err, refusalCode(err), wire.PromptWorker)
		}
		for _, pane := range []string{"w1:p6", "w1:p1"} {
			if s := r.sentInto(pane); len(s) != 0 {
				t.Errorf("a refused answer sent into %s: %q", pane, s)
			}
		}
	})
}
