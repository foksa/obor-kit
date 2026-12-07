package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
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

// questionRig is promptRig with web.control on and pj-rev (w1:p6, kind) blocked at a question whose screens are frames
// (the observed row told), holding q when q is not nil.
func questionRig(t *testing.T, kind string, q *wire.Question, frames ...testkit.Frame) *loopRig {
	t.Helper()
	return questionRigOn(t, "", kind, q, frames...)
}

// questionRigOn is questionRig on the project's terminal kind terminal ("": herdr's) with web.control on.
func questionRigOn(t *testing.T, terminal, kind string, q *wire.Question,
	frames ...testkit.Frame) *loopRig {
	t.Helper()
	r := newLoopRig(t, noCheck(), onTerminal(terminal),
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

// agyColour is agy's one-question write-in call; agyWorkingRig is its pane at the captured frames, held and proven,
// the digit's frame read as working (herdr can read agy's open dialog so), then the text, then the closed dialog after
// the Enter.
func agyColour() *wire.Question {
	return &wire.Question{ID: "call_1", Questions: []wire.QuestionItem{{Question: "Which colour do you prefer?",
		Options: []wire.QuestionOption{{Label: "Red"}, {Label: "Green"}, {Label: "Blue"}}}}}
}

func agyWorkingRig(t *testing.T) *loopRig {
	r := questionRig(t, "agy", agyColour(), probeFrame(t, "agy-writein-0-open.txt", ""),
		probeFrame(t, "agy-writein-1-4.txt", "working"), probeFrame(t, "agy-writein-2-text.txt", ""),
		probeFrame(t, "agy-writein-3-enter.txt", "working"))
	r.waitProven("call_1")
	return r
}

// purple is the text action through agy's write-in box: its digit, the text, then Enter.
var purple = agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}

// A status that leaves blocked while the screen still shows the question (herdr can read agy's open dialog as working)
// does not close the dialog: the walk waits for the pane to read blocked again before its next key, which then goes
// out; here the pane is blocked again two polls after the first key, and the text is done in its three keys.
func TestAnswerActionStatusBrieflyNotBlockedWaits(t *testing.T) {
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
		reply, err := r.answerAction("a1", "pj-rev", purple)
		if err != nil || reply != "ANSWERED pj-rev (text: 3 keys)" {
			t.Fatalf("text: %q, %v; want done in 3 keys", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4 | write Purple | keys enter" {
			t.Errorf("sent into w1:p6: %q; want the write-in's three keys in order", s)
		}
	})
}

// A pane that stays not blocked through the whole wait while the dialog is up ends the walk partial: the reply says
// the agent stopped reading as blocked, nothing goes out after the refused key, and the walk waited out walkWait.
func TestAnswerActionStatusLastingNotBlockedIsPartial(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := agyWorkingRig(t)
		start := time.Now()
		reply, err := r.answerAction("a1", "pj-rev", purple)
		if err != nil || !strings.HasPrefix(reply, "PARTIAL pj-rev (text): text stopped: action 2 ") ||
			!strings.Contains(reply, "was not sent: the agent stopped reading as blocked for 2s") {
			t.Fatalf("text: %q, %v; want partial at action 2, not sent, the agent stopped reading as blocked", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4" {
			t.Errorf("sent into w1:p6: %q; want the write-in's digit alone", s)
		}
		if d := time.Since(start); d < 2*time.Second {
			t.Errorf("the walk gave up after %s; want it to wait out 2s", d)
		}
		if f := r.ownerAnswers(); len(f) != 1 || f[0].Outcome != wire.AnswerPartial || f[0].Reply != reply {
			t.Errorf("owner.answer facts %+v; want one partial with the reply", f)
		}
	})
}

// A dialog that closed (no question on screen, the pane not blocked) is done without the wait: the walk takes its
// polls only.
func TestAnswerActionClosedDialogDoesNotWait(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "agy", agyColour(), probeFrame(t, "agy-writein-0-open.txt", ""),
			probeFrame(t, "agy-writein-1-4.txt", ""), probeFrame(t, "agy-writein-2-text.txt", ""),
			probeFrame(t, "agy-writein-3-enter.txt", "working"))
		r.waitProven("call_1")
		start := time.Now()
		reply, err := r.answerAction("a1", "pj-rev", purple)
		if err != nil || reply != "ANSWERED pj-rev (text: 3 keys)" {
			t.Fatalf("text: %q, %v; want done in 3 keys", reply, err)
		}
		if d := time.Since(start); d >= 2*time.Second {
			t.Errorf("the walk took %s; want no wait for a closed dialog", d)
		}
	})
}

// A first action on a pane not blocked is gone, nothing sent, nothing recorded and no wait, on agy as on Claude
// (TestAnswerActionRefused).
func TestAnswerActionFirstNotBlockedIsGone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := agyWorkingRig(t)
		r.setPane("w1:p6", func(p *port.Pane) { p.Status = "working" })
		start := time.Now()
		_, err := r.answerAction("a1", "pj-rev", purple)
		if refusalCode(err) != wire.AnswerGone {
			t.Fatalf("text: %v (code %q); want gone", err, refusalCode(err))
		}
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Errorf("a refused action sent %q", s)
		}
		if f := r.ownerAnswers(); len(f) != 0 {
			t.Errorf("a refused action recorded %+v", f)
		}
		if d := time.Since(start); d >= time.Second {
			t.Errorf("the refusal took %s; want no wait", d)
		}
	})
}

// On a terminal that types text only with Enter (hc) the write-in's text goes with its Enter, the box's next key, in
// one: two keys, done.
func TestAnswerActionEnterOnlyTerminal(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRigOn(t, "hc", "agy", agyColour(),
			probeFrame(t, "agy-writein-0-open.txt", ""), probeFrame(t, "agy-writein-1-4.txt", ""),
			probeFrame(t, "agy-writein-3-enter.txt", "working"))
		r.waitProven("call_1")
		reply, err := r.answerAction("a1", "pj-rev", purple)
		if err != nil || reply != "ANSWERED pj-rev (text: 2 keys)" {
			t.Fatalf("text: %q, %v; want done in 2 keys", reply, err)
		}
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys 4 | write Purple +enter" {
			t.Errorf("sent into w1:p6: %q; want the write-in's digit, then the text with Enter", s)
		}
	})
}

// busy, nothing sent by it: a second action (another call id) or plain keys while an action's walk into the same agent
// runs; the first walk then completes.
func TestAnswerActionBusy(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := questionRig(t, "claude", colourFruits("toolu_q"), probeFrames(t, "claude-keys-4-text.txt",
			"claude-keys-5-down.txt", "claude-keys-6-enter.txt", "claude-keys-7-enter2.txt=idle")...)
		r.waitProven("toolu_q")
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
			_, err := r.answerAction("a1", "pj-rev", agents.QuestionAct{Name: agents.ActionSubmit})
			first <- err
		}()
		<-entered
		const why = "answer: another answer is walking pj-rev's dialog: nothing is sent"
		if _, err := r.answerAction("a2", "pj-rev", agents.QuestionAct{Name: agents.ActionBack}); refusalCode(err) !=
			wire.AnswerBusy || err.Error() != why {
			t.Errorf("an action during the walk: %v (code %q); want busy with %q", err, refusalCode(err), why)
		}
		if _, err := r.dialogAnswer("k1", "pj-rev", wire.PromptCLI, []string{"1"}, ""); refusalCode(err) !=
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
		if s := strings.Join(r.sentInto("w1:p6"), " | "); s != "keys down | keys enter | keys enter" {
			t.Errorf("sent into w1:p6: %q; want the first walk's three keys only", s)
		}
	})
}
