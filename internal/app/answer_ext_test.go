package app_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/testkit"
)

// dialogAnswer is the owner's answer request (obor answer, source cli; source web: obor web's): keys, then text, to agent.
func (r *loopRig) dialogAnswer(callID, agent, source string, keys []string, text string) (string, error) {
	return r.ask(&wire.AnswerReq{Envelope: wire.Envelope{Root: r.p.Root, Agent: agent, CallID: callID}, Keys: keys,
		Text: text, Source: source})
}

// ownerAnswers is the log's owner.answer facts' data, oldest first.
func (r *loopRig) ownerAnswers() []event.OwnerAnswer {
	var out []event.OwnerAnswer
	for _, rec := range r.records() {
		if rec.Task == event.PromptTask && rec.Step == event.StepOwnerAnswer && rec.Kind == event.KindFact {
			var d event.OwnerAnswer
			_ = json.Unmarshal(rec.Data, &d)
			out = append(out, d)
		}
	}
	return out
}

// sentInto is every key press and write the terminal got for pane, in order ("keys a,b", "write text +enter").
func (r *loopRig) sentInto(pane string) []string {
	var out []string
	for _, c := range r.tt.Calls("") {
		switch {
		case c.Pane != pane:
		case c.Op == testkit.OpKeys:
			out = append(out, "keys "+strings.Join(c.Keys, ","))
		case c.Op == testkit.OpWrite && c.Submit:
			out = append(out, "write "+c.Text+" +enter")
		case c.Op == testkit.OpWrite:
			out = append(out, "write "+c.Text)
		}
	}
	return out
}

// blockedAt puts pj-rev's pane (w1:p6) at a dialog the terminal reports with note, its kind kind; the observed row
// is not told (the answer's own read decides).
func blockedAt(r *loopRig, kind, note string) {
	r.setPane("w1:p6", func(p *port.Pane) { p.Agent, p.Status, p.Note = kind, "blocked", note })
}

// An answer to an agent blocked at a dialog sends its keys in order behind the read, then a question's text with
// Enter, and records fact owner.answer (agent, pane, keys, the text's length, source, call, reply; never the text); a
// repeated call id gets the stored reply and sends nothing again.
func TestAnswerSendsKeysAtADialog(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		blockedAt(r, "claude", "question: answer: Which colour do you prefer? (Red · Green · Blue)")
		r.setScreen("w1:p6", dialogSample(t, "claude-hc-question.txt"))
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Fatalf("precondition: sent into w1:p6 before the answer: %q", s)
		}
		const want = "ANSWERED pj-rev (down, 4, a text of 6 bytes, enter)"
		reply, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, []string{port.KeyDown, "4"}, "Purple")
		if err != nil || reply != want {
			t.Fatalf("answer: %q, %v; want %q", reply, err, want)
		}
		if s := r.sentInto("w1:p6"); strings.Join(s, " | ") != "keys down,4 | write Purple +enter" {
			t.Errorf("sent into w1:p6: %q; want the keys in order, then the text with Enter", s)
		}
		wantFact := event.OwnerAnswer{From: "owner", Agent: "pj-rev", Pane: "w1:p6", Keys: []string{"down", "4"}, Len: 6,
			Source: wire.PromptCLI, Call: "a1", Reply: want}
		if f := r.ownerAnswers(); len(f) != 1 || !reflect.DeepEqual(f[0], wantFact) {
			t.Errorf("owner.answer facts %+v; want one %+v", f, wantFact)
		}
		for _, rec := range r.records() {
			if strings.Contains(string(rec.Data), "Purple") {
				t.Errorf("the log holds the answer's text: %s %s", rec.Step, rec.Data)
			}
		}
		if again, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, []string{port.KeyDown, "4"}, "Purple"); err != nil || again != want {
			t.Errorf("the repeated call: %q, %v; want the stored reply %q", again, err, want)
		}
		if s := r.sentInto("w1:p6"); len(s) != 2 {
			t.Errorf("the repeated call sent again: %q", s)
		}
	})
}

// An agent at no dialog at the answer's read (working or idle, whatever the observed row says) is refused with
// not_blocked: no key, no fact. There is no force.
func TestAnswerRefusedAtNoDialog(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"working", "idle"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, nil)
				r.setPane("w1:p6", func(p *port.Pane) { p.Status = status })
				_, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, []string{"1"}, "")
				why := "answer: w1:p6 is at no dialog (" + status + "): a key would type into its input; nothing is sent " +
					"(obor read pj-rev shows it)"
				if err == nil || refusalCode(err) != wire.AnswerNotBlocked || err.Error() != why {
					t.Fatalf("answer at no dialog: %v (code %q); want %q with %q", err, refusalCode(err), wire.AnswerNotBlocked, why)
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

// Refusals before anything is sent, each with its code: a key outside the set (before any read of the pane; a word of
// another answer form, `obor answer <agent> choose 2`, is one), a text to
// a lane worker (keys only), a text into a permission dialog (it would approve); the rule's refusals reach the answer,
// one row each (admit's: a web answer while web.control is off; whereRefusal's: a name no pane proves; their texts are
// pinned by their own tests). Each records nothing.
func TestAnswerRefusals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, agent, source, text string
		keys                      []string
		code, why                 string
	}{
		{"unknown key", "pj-rev", wire.PromptCLI, "", []string{"1", "ctrl+c"}, wire.AnswerBadKey,
			`answer: "ctrl+c" is no key an answer sends (enter, esc, up, down, left, right, shift+left, tab, space, 1-9)`},
		{"an action form", "pj-rev", wire.PromptCLI, "", []string{"choose", "2"}, wire.AnswerBadKey,
			`answer: "choose" is no key an answer sends (enter, esc, up, down, left, right, shift+left, tab, space, 1-9)`},
		{"text to a worker", "pj-l-01", wire.PromptCLI, "Purple", nil, wire.PromptWorker,
			`answer: pj-l-01 is a lane worker: it takes keys only, never a text (obor resume <T-xx> "<text>" sends your word to its task)`},
		{"text into a permission", "pj-rev", wire.PromptCLI, "No, do not", []string{port.KeyDown}, wire.AnswerNoText,
			"answer: pj-rev's permission dialog (claude) takes no text: keys answer it; nothing is sent"},
		{"web while off", "pj-rev", wire.PromptWeb, "", []string{"1"}, wire.Disabled, ""},
		{"no such agent", "pj-nobody", wire.PromptCLI, "", []string{"1"}, wire.PromptNoAgent, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, nil)
				blockedAt(r, "claude", "permission: approve Bash: touch perm-1.txt")
				reads := len(r.tt.Calls(testkit.OpPane))
				_, err := r.dialogAnswer("a1", c.agent, c.source, c.keys, c.text)
				if err == nil || refusalCode(err) != c.code || c.why != "" && err.Error() != c.why {
					t.Fatalf("answer: %v (code %q); want refused %q with %q", err, refusalCode(err), c.code, c.why)
				}
				if c.code == wire.AnswerBadKey && len(r.tt.Calls(testkit.OpPane)) != reads {
					t.Errorf("an unknown key's refusal read the pane: %v", r.tt.Calls(testkit.OpPane)[reads:])
				}
				for _, pane := range []string{"w1:p6", "w1:p1"} {
					if s := r.sentInto(pane); len(s) != 0 {
						t.Errorf("a refused answer sent into %s: %q", pane, s)
					}
				}
				if f := r.ownerAnswers(); len(f) != 0 {
					t.Errorf("a refused answer recorded %+v", f)
				}
			})
		})
	}
}

// With web.control on, obor web's answer goes through as the owner's, recorded with source web.
func TestAnswerFromTheWebWhileControlIsOn(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRigWithControl(t, "on")
		blockedAt(r, "claude", "permission: approve Bash: ls")
		if reply, err := r.dialogAnswer("a1", "pj-rev", wire.PromptWeb, []string{"1"}, ""); err != nil || reply != "ANSWERED pj-rev (1)" {
			t.Fatalf("web answer while on: %q, %v", reply, err)
		}
		if s := r.sentInto("w1:p6"); strings.Join(s, " | ") != "keys 1" {
			t.Errorf("sent into w1:p6: %q, want the key once", s)
		}
		if f := r.ownerAnswers(); len(f) != 1 || f[0].Source != wire.PromptWeb {
			t.Errorf("owner.answer facts %+v, want one with source web", f)
		}
	})
}

// An answer while serve's loop is busy in a slow pass (its disk read held) is not queued behind the pass: the keys go
// and the reply comes while that pass still waits, with no wait of its own.
func TestAnswerNotQueuedBehindASlowPass(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		var hold atomic.Bool
		entered, release := make(chan struct{}, 1), make(chan struct{})
		r := promptRig(t, func(r *loopRig) {
			r.disk = &app.Disk{Volume: "/vol/proj", Free: func() (uint64, error) {
				if hold.Load() {
					select {
					case entered <- struct{}{}:
					default:
					}
					<-release
				}
				return 40 << 30, nil
			}}
		})
		defer close(release)
		blockedAt(r, "claude", "question: answer: Which colour do you prefer? (Red · Green · Blue)")
		hold.Store(true)
		r.clock.Add(app.DiskEvery) // the next pass reads the disk, and waits there
		<-entered
		passes := app.StreamPasses(r.app)
		at := time.Now()
		reply, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, []string{port.KeyDown}, "")
		if took := time.Since(at); took > 300*time.Millisecond {
			t.Errorf("the answer took %v of the bubble's clock, want no wait of its own (≤ 300 ms)", took)
		}
		if err != nil || reply != "ANSWERED pj-rev (down)" {
			t.Fatalf("answer during a slow pass: %q, %v", reply, err)
		}
		if s := r.sentInto("w1:p6"); strings.Join(s, " | ") != "keys down" {
			t.Errorf("sent into w1:p6: %q, want the key", s)
		}
		if n := app.StreamPasses(r.app); n != passes {
			t.Errorf("%d passes ended during the answer, want the slow one still waiting", n-passes)
		}
	})
}

// dialogSample is the console probes' dialog screen name (web/src/lib/testdata/dialogs).
func dialogSample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "dialogs", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// screenReads is how many screen reads the terminal got for pane.
func (r *loopRig) screenReads(pane string) int {
	n := 0
	for _, c := range r.tt.Calls(testkit.OpScreen) {
		if c.Pane == pane {
			n++
		}
	}
	return n
}

// On herdr, whose blocked status carries no note, a text's rule (a text after a key: Claude takes no text alone) reads
// the pane's screen once, after the pane's read and before any key, and takes the dialog's type from the kind's rule:
// at Claude's question the key and the text are answered; at its
// permission dialog the text is refused no_text with nothing sent, and a digit is answered with no screen read. A note
// that names a type wins over the screen's type; the screen, read then too, still names the free-text choice: a
// question note over a permission screen shows none, and its text is refused.
func TestAnswerTypeFromTheScreenWhenTheNoteNamesNone(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		blockedAt(r, "claude", "")
		r.setScreen("w1:p6", dialogSample(t, "claude-herdr-question.txt"))
		base := r.screenReads("w1:p6") // serve's own reads of the pane while it read idle (its dialog rule)
		const want = "ANSWERED pj-rev (down, a text of 6 bytes, enter)"
		if reply, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, []string{port.KeyDown}, "Purple"); err != nil || reply != want {
			t.Fatalf("text at the question: %q, %v; want %q", reply, err, want)
		}
		if s := r.sentInto("w1:p6"); strings.Join(s, " | ") != "keys down | write Purple +enter" {
			t.Errorf("sent into w1:p6: %q; want the key, then the text with Enter", s)
		}
		if n := r.screenReads("w1:p6") - base; n != 1 {
			t.Errorf("screen reads of w1:p6 for the question's text: %d, want 1", n)
		}

		r.setScreen("w1:p6", dialogSample(t, "claude-herdr-permission.txt"))
		_, err := r.dialogAnswer("a2", "pj-rev", wire.PromptCLI, []string{port.KeyDown}, "No, do not")
		why := "answer: pj-rev's permission dialog (claude) takes no text: keys answer it; nothing is sent"
		if err == nil || refusalCode(err) != wire.AnswerNoText || err.Error() != why {
			t.Fatalf("text at the permission: %v (code %q); want %q with %q", err, refusalCode(err), wire.AnswerNoText, why)
		}
		if s := r.sentInto("w1:p6"); len(s) != 2 {
			t.Errorf("the refused text sent into w1:p6: %q", s[2:])
		}
		if reply, err := r.dialogAnswer("a3", "pj-rev", wire.PromptCLI, []string{"1"}, ""); err != nil ||
			reply != "ANSWERED pj-rev (1)" {
			t.Fatalf("digit at the permission: %q, %v", reply, err)
		}
		if n := r.screenReads("w1:p6") - base; n != 2 {
			t.Errorf("screen reads of w1:p6 after the permission's text and digit: %d, want 2 (the digit reads none)", n)
		}

		blockedAt(r, "claude", "question: answer: Which colour do you prefer?")
		_, err = r.dialogAnswer("a4", "pj-rev", wire.PromptCLI, []string{port.KeyDown}, "Teal")
		if err == nil || refusalCode(err) != wire.AnswerNoText {
			t.Fatalf("text with a question note over a permission screen: %v (code %q); want %q", err, refusalCode(err),
				wire.AnswerNoText)
		}
		if n := r.screenReads("w1:p6") - base; n != 3 {
			t.Errorf("screen reads of w1:p6 with a note that names a type: %d, want 3 (one more)", n)
		}
		if s := r.sentInto("w1:p6"); len(s) != 3 {
			t.Errorf("the refused text sent into w1:p6: %q", s[3:])
		}
	})
}

// questionSample is the text of Claude's tabbed question screen name (web/src/lib/testdata/questions).
func questionSample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "questions", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A text (after a key) needs a free-text choice on the screen, read once before any key under any note: Claude's
// question with its free choice empty, and with typed text in it, takes the text; its review tab (`1. Submit answers`, `2. Cancel`: Enter
// there submits the answers) is a question with none, refused no_text with nothing sent, on herdr (no note) and under a
// hc or Rex note that names the question alike, while a digit still answers it.
func TestAnswerTextNeedsAFreeChoice(t *testing.T) {
	t.Parallel()
	const refused = "answer: pj-rev's question (claude) shows no free-text choice on its screen: keys answer it; nothing " +
		"is sent"
	for _, c := range []struct {
		name, note, screen string
		admitted           bool
	}{
		{"the free choice empty", "", "claude-question-tabs.txt", true},
		{"the free choice typed", "", "claude-question-typing.txt", true},
		{"the review tab", "", "claude-question-last.txt", false},
		{"the review tab under a question note", "question: answer: Review your answers", "claude-question-last.txt", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, nil)
				blockedAt(r, "claude", c.note)
				r.setScreen("w1:p6", questionSample(t, c.screen))
				base := r.screenReads("w1:p6") // serve's own reads of the pane while it read idle
				reply, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, []string{port.KeyDown}, "Purple")
				if n := r.screenReads("w1:p6") - base; n != 1 {
					t.Errorf("screen reads of w1:p6 for the text: %d, want 1", n)
				}
				if c.admitted {
					if err != nil || reply != "ANSWERED pj-rev (down, a text of 6 bytes, enter)" {
						t.Fatalf("text: %q, %v; want answered", reply, err)
					}
					if s := r.sentInto("w1:p6"); strings.Join(s, " | ") != "keys down | write Purple +enter" {
						t.Errorf("sent into w1:p6: %q; want the text with Enter", s)
					}
					return
				}
				if err == nil || refusalCode(err) != wire.AnswerNoText || err.Error() != refused {
					t.Fatalf("text: %v (code %q); want %q with %q", err, refusalCode(err), wire.AnswerNoText, refused)
				}
				if s := r.sentInto("w1:p6"); len(s) != 0 {
					t.Errorf("the refused text sent into w1:p6: %q", s)
				}
				if f := r.ownerAnswers(); len(f) != 0 {
					t.Errorf("a refused answer recorded %+v", f)
				}
				if reply, err := r.dialogAnswer("a2", "pj-rev", wire.PromptCLI, []string{"1"}, ""); err != nil ||
					reply != "ANSWERED pj-rev (1)" {
					t.Errorf("a digit at the review tab: %q, %v; want answered", reply, err)
				}
			})
		})
	}
}

// A text with no key before it goes only to a kind whose question takes it without a key: Claude's (keyed) is refused
// no_text before its screen is read, pointing the owner at Claude's terminal and naming no digit command, nothing sent
// and nothing recorded; Codex's question takes it, the text with Enter.
func TestAnswerTextAloneOnlyWhereNotKeyed(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		blockedAt(r, "claude", "")
		r.setScreen("w1:p6", dialogSample(t, "claude-herdr-question.txt"))
		base := r.screenReads("w1:p6")
		_, err := r.dialogAnswer("a1", "pj-rev", wire.PromptCLI, nil, "Purple")
		const why = `answer: pj-rev's kind (claude) takes a text only after a key: type the answer in pj-rev's terminal ` +
			`(the web Terminal or the terminal app); nothing is sent`
		if refusalCode(err) != wire.AnswerNoText || err.Error() != why {
			t.Fatalf("a text alone to Claude: %v (code %q); want %q with %q", err, refusalCode(err), wire.AnswerNoText, why)
		}
		if n := r.screenReads("w1:p6") - base; n != 0 {
			t.Errorf("screen reads of w1:p6 for the refused text: %d, want 0", n)
		}
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Errorf("the refused text sent into w1:p6: %q", s)
		}
		if f := r.ownerAnswers(); len(f) != 0 {
			t.Errorf("a refused answer recorded %+v", f)
		}
		blockedAt(r, "codex", "question: answer: Which colour do you prefer?")
		r.setScreen("w1:p6", dialogSample(t, "codex-hc-question.txt"))
		if reply, err := r.dialogAnswer("a2", "pj-rev", wire.PromptCLI, nil, "Purple"); err != nil ||
			reply != "ANSWERED pj-rev (a text of 6 bytes, enter)" {
			t.Fatalf("a text alone to Codex: %q, %v; want answered", reply, err)
		}
		if s := r.sentInto("w1:p6"); strings.Join(s, " | ") != "write Purple +enter" {
			t.Errorf("sent into w1:p6: %q; want the text with Enter", s)
		}
	})
}

// obor web's answer meets the same text rule as obor answer's: a text after a key at Claude's review tab is refused
// no_text, the same code and words, nothing sent.
func TestAnswerTextRefusalFromTheWeb(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRigWithControl(t, "on")
		blockedAt(r, "claude", "")
		r.setScreen("w1:p6", questionSample(t, "claude-question-last.txt"))
		_, err := r.dialogAnswer("a1", "pj-rev", wire.PromptWeb, []string{port.KeyDown}, "Purple")
		if err == nil || refusalCode(err) != wire.AnswerNoText || !strings.Contains(err.Error(), "shows no free-text choice") {
			t.Fatalf("web text at the review tab: %v (code %q); want %q, no free-text choice", err, refusalCode(err),
				wire.AnswerNoText)
		}
		if s := r.sentInto("w1:p6"); len(s) != 0 {
			t.Errorf("the refused text sent into w1:p6: %q", s)
		}
	})
}
