package hc_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
	"obor/internal/hc"
	"obor/internal/hc/hctest"
)

var ctx = context.Background()

// agentCore is a core with t1, a shell terminal (pid 41000) at /proj whose foreground is an agent (pid 41100) that
// reports status s.
func agentCore(s *hc.Status) *hctest.Core {
	core := hctest.New()
	core.Add(hc.Record{Address: "t1", PID: 41000, Cwd: "/proj", Labels: map[string]string{hc.LabelProject: "proj"},
		Reported: true, Status: s, Foreground: &hc.Foreground{PID: 41100, Name: "agent", Cwd: "/proj"}})
	return core
}

// hc's own answer is the backstop in front of which obor's guard reads the pane: a send refused with kind blocked (the
// agent reported a dialog after that read) is refused as Blocked before any typing. Prompt reads no pane itself.
func TestPromptBlocked(t *testing.T) {
	core := agentCore(&hc.Status{State: "blocked", Kind: "permission", Msg: "approve Bash: touch f"})
	began, err := core.Client().Prompt(ctx, "t1", "[obor job T-1/1/work] call the obor job_next tool now (connected; it returns your job)", false)
	if began || !port.Blocked(err) {
		t.Fatalf("Prompt of a blocked agent = began %v, %v; want hc's refusal as Blocked", began, err)
	}
	if reqs := core.Requests(); slices.Contains(reqs, "terminal.get") {
		t.Errorf("Prompt read the pane (%q); the guard in front of every terminal's Prompt does", reqs)
	}
	if got := core.Sent("t1"); len(got) != 0 {
		t.Errorf("typed %q, want nothing", got)
	}
	if got := core.Keys("t1"); len(got) != 0 {
		t.Errorf("pressed %q, want nothing", got)
	}
}

// A send appends to the terminal's unsent input (P2), so Prompt with clear presses ctrl+u before it: the agent gets
// the text alone; without clear the text follows what was there.
func TestPromptClears(t *testing.T) {
	core := agentCore(&hc.Status{State: "done", App: "claude-code"})
	c := core.Client()
	core.Type("t1", "left")
	if began, err := c.Prompt(ctx, "t1", "wake", true); !began || err != nil {
		t.Fatalf("Prompt with clear = %v, %v", began, err)
	}
	core.Type("t1", "left")
	if began, err := c.Prompt(ctx, "t1", "wake", false); !began || err != nil {
		t.Fatalf("Prompt without clear = %v, %v", began, err)
	}
	if got, want := core.Sent("t1"), []string{"wake", "leftwake"}; !slices.Equal(got, want) {
		t.Errorf("delivered %q, want %q", got, want)
	}
	if got := core.Keys("t1"); !slices.Equal(got, []string{"ctrl+u"}) {
		t.Errorf("keys %q, want one ctrl+u (the clear)", got)
	}
}

// Prompt's send waits up to SendBound, above hc's 60 s draft_wait: a send hc holds 65 s for a person's draft is
// delivered; one held past the bound fails at 70 s with began true (hc may still paste it).
func TestPromptBound(t *testing.T) {
	if hc.SendBound != 70*time.Second {
		t.Fatalf("precondition: SendBound %s, want 70 s", hc.SendBound)
	}
	synctest.Test(t, func(t *testing.T) {
		core := agentCore(&hc.Status{State: "idle", App: "claude-code"})
		c := core.Client()
		core.SetSendWait(65 * time.Second)
		start := time.Now()
		if began, err := c.Prompt(ctx, "t1", "wake", false); !began || err != nil {
			t.Errorf("Prompt held 65 s = %v, %v; want delivered", began, err)
		}
		if d := time.Since(start); d != 65*time.Second {
			t.Errorf("the held send returned after %s, want 65 s", d)
		}
		core.SetSendWait(75 * time.Second)
		start = time.Now()
		began, err := c.Prompt(ctx, "t1", "wake", false)
		if !began || err == nil {
			t.Errorf("Prompt held 75 s = %v, %v; want a failure that may have typed", began, err)
		}
		if d := time.Since(start); d != hc.SendBound {
			t.Errorf("the send gave up after %s, want %s", d, hc.SendBound)
		}
		synctest.Wait()
		time.Sleep(10 * time.Second) // the core's held answer ends
		core.Down()
	})
}

// Write with submit types whatever runs in the pane, a blocked program too (force): terminal.send, Enter after it.
func TestWrite(t *testing.T) {
	core := agentCore(&hc.Status{State: "blocked", Kind: "permission"})
	if err := core.Client().Write(ctx, "t1", "/exit", true); err != nil {
		t.Errorf("Write at a blocked program = %v, want it typed", err)
	}
	if got := core.Sent("t1"); !slices.Equal(got, []string{"/exit"}) {
		t.Errorf("sent %q, want the submitted /exit", got)
	}
	if got := core.Typed("t1"); len(got) != 0 {
		t.Errorf("a submitted Write typed %q through an attach, want terminal.send alone", got)
	}
}

// Write without submit types the text alone, case and all, at a blocked program too: one attach that types (no
// observe), at the terminal's own size, the text as its DATA, then detached; no terminal.send, no key, no Enter. The
// text waits in the input: a later send goes after it.
func TestWriteBare(t *testing.T) {
	core := agentCore(&hc.Status{State: "blocked", Kind: "question"})
	core.Update("t1", func(r *hc.Record) { r.Cols, r.Rows = 120, 40 })
	c := core.Client()
	if err := c.Write(ctx, "t1", "Kiwi Pie", false); err != nil {
		t.Fatalf("Write without submit = %v, want it typed", err)
	}
	if got := core.Typed("t1"); !slices.Equal(got, []string{"Kiwi Pie"}) {
		t.Errorf("typed %q, want the text exact in one DATA", got)
	}
	if got := core.Sized("t1"); !slices.Equal(got, []string{"attach 120x40", "close"}) {
		t.Errorf("sizing viewers did %q; want one attach at the terminal's own size, then its close", got)
	}
	if n, _ := core.Viewers("t1"); n != 0 {
		t.Errorf("%d viewers after the Write, want it detached", n)
	}
	if got := core.Keys("t1"); len(got) != 0 {
		t.Errorf("pressed %q, want no key (no Enter)", got)
	}
	if err := c.Write(ctx, "t1", "!", true); err != nil {
		t.Fatal(err)
	}
	if got := core.Sent("t1"); !slices.Equal(got, []string{"Kiwi Pie!"}) {
		t.Errorf("sent %q; want the bare text, unsent until the send after it", got)
	}
}

// A text with a newline goes as one bracketed paste, its newlines as CR, when the first paint leaves the program's
// bracketed paste on; with it off (the paint resets every mode first), or with an escape byte in the text, nothing is
// typed and the refusal is port.Unsent.
func TestWriteBarePaste(t *testing.T) {
	const reset, on = "\x1b[?2004l\x1b[H\x1b[2J", "\x1b[?2004h"
	core := agentCore(&hc.Status{State: "idle", App: "claude-code"})
	c := core.Client()
	core.SetScreen("t1", reset+on+"> ")
	if err := c.Write(ctx, "t1", "one\ntwo", false); err != nil {
		t.Fatalf("a paste into a program with bracketed paste on = %v, want it typed", err)
	}
	if got, want := core.Typed("t1"), []string{"\x1b[200~one\rtwo\x1b[201~"}; !slices.Equal(got, want) {
		t.Errorf("typed %q, want %q", got, want)
	}
	core.SetScreen("t1", reset+"$ ")
	err := c.Write(ctx, "t1", "one\ntwo", false)
	if !port.Unsent(err) {
		t.Errorf("a paste into a program with bracketed paste off = %v, want a refusal before sending", err)
	}
	if err := c.Write(ctx, "t1", "x\x1b[201~y", false); !port.Unsent(err) {
		t.Errorf("a text with an escape byte = %v, want a refusal before sending", err)
	}
	if got := core.Typed("t1"); len(got) != 1 {
		t.Errorf("typed %q after the refusals, want the first paste alone", got)
	}
}

// TypeByModes types what pick makes of the attach's first paint, in one attach at the terminal's own size: the
// alternate screen (1049, 1047 or 47), the SGR mouse reports it takes (1006 with a tracking mode, motion with 1002 or
// 1003) and the terminal's rows; pick's bytes are the DATA, none for nothing sent.
func TestTypeByModes(t *testing.T) {
	const reset = "\x1b[?1049l\x1b[?1000l\x1b[?1002l\x1b[?1006l\x1b[H\x1b[2J"
	core := agentCore(&hc.Status{State: "idle", App: "claude-code"})
	core.Update("t1", func(r *hc.Record) { r.Cols, r.Rows = 120, 40 })
	c := core.Client()
	read := func() (port.PaneModes, error) {
		var got port.PaneModes
		err := c.TypeByModes(ctx, "t1", func(m port.PaneModes) ([]byte, error) {
			got = m
			return []byte("x"), nil
		})
		return got, err
	}
	for _, tc := range []struct {
		name   string
		screen string
		want   port.PaneModes
	}{
		{"alternate screen with any-motion reports", reset + "\x1b[?1049h\x1b[?1003h\x1b[?1006h> ",
			port.PaneModes{Alternate: true, Mouse: port.MouseMode{On: true, Motion: true}, Rows: 40}},
		{"alternate screen 1047 with normal reports", reset + "\x1b[?1047h\x1b[?1000h\x1b[?1006h> ",
			port.PaneModes{Alternate: true, Mouse: port.MouseMode{On: true}, Rows: 40}},
		{"alternate screen 47, no reports", reset + "\x1b[?47h> ",
			port.PaneModes{Alternate: true, Rows: 40}},
		{"a shell on the primary screen", reset + "$ ", port.PaneModes{Rows: 40}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core.SetScreen("t1", tc.screen)
			if got, err := read(); err != nil || got != tc.want {
				t.Errorf("TypeByModes = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
	if got, want := core.Typed("t1"), []string{"x", "x", "x", "x"}; !slices.Equal(got, want) {
		t.Errorf("typed %q, want one DATA of the pick's bytes per attach", got)
	}
	if got, want := core.Sized("t1"), []string{"attach 120x40", "close", "attach 120x40", "close",
		"attach 120x40", "close", "attach 120x40", "close"}; !slices.Equal(got, want) {
		t.Errorf("the attaches did %q; want one at the terminal's own size and its close each", got)
	}
	core.SetScreen("t1", reset+"$ ")
	if err := c.TypeByModes(ctx, "t1", func(port.PaneModes) ([]byte, error) { return nil, nil }); err != nil {
		t.Fatalf("TypeByModes with no bytes = %v", err)
	}
	if got := core.Typed("t1"); len(got) != 4 {
		t.Errorf("the no-bytes attach typed %d DATAs, want none", len(got)-4)
	}
}

// Scroll types the shared policy's bytes (shellpane.ScrollData) through one attach at the terminal's own size, by the
// modes the first paint leaves on: the wheel to a program with SGR reports, PageUp/PageDown to one on the alternate
// screen without them; the rule reaches the policy (the wheel refused with web.control off, before any DATA); a
// program on the primary screen is refused with hc's own line, before anything is sent; ScrollBottom sends nothing.
// What each mode sends is shellpane's test.
func TestScroll(t *testing.T) {
	const reset = "\x1b[?1049l\x1b[?1000l\x1b[?1006l\x1b[H\x1b[2J"
	core := agentCore(&hc.Status{State: "idle", App: "claude-code"})
	core.Update("t1", func(r *hc.Record) { r.Cols, r.Rows = 120, 40 })
	c := core.Client()
	scroll := func(lines int, rule port.ScrollRule) error {
		_, err := c.Scroll(ctx, "t1", lines, rule)
		return err
	}
	core.SetScreen("t1", reset+"\x1b[?1049h\x1b[?1000h\x1b[?1006h> ")
	if err := scroll(-6, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatalf("Scroll up of a program with mouse reports = %v", err)
	}
	if err := scroll(-6, port.ScrollRule{}); !errors.Is(err, port.InputRefused) {
		t.Errorf("the wheel with web.control off = %v, want port.InputRefused", err)
	}
	core.SetScreen("t1", reset+"\x1b[?1049h> ")
	if err := scroll(-3, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatalf("Scroll up of a full-screen program with no mouse reports = %v", err)
	}
	if err := scroll(3, port.ScrollRule{Control: true, Input: true}); err != nil {
		t.Fatal(err)
	}
	core.SetScreen("t1", reset+"$ ")
	if err := scroll(-1, port.ScrollRule{Control: true, Input: true}); !port.Unsent(err) || !strings.Contains(err.Error(), "not available") {
		t.Errorf("Scroll of a shell = %v, want a refusal before sending that says scrolling is not available", err)
	}
	if err := scroll(port.ScrollBottom, port.ScrollRule{}); err != nil {
		t.Fatalf("ScrollBottom = %v, want nothing sent", err)
	}
	want := []string{shellpane.Wheel(-6, 40), "\x1b[5~", "\x1b[6~"}
	if got := core.Typed("t1"); !slices.Equal(got, want) {
		t.Errorf("typed %q, want %q (nothing for the refusals and ScrollBottom)", got, want)
	}
	attaches := 0
	for _, s := range core.Sized("t1") {
		switch s {
		case "attach 120x40":
			attaches++
		case "close":
		default:
			t.Errorf("a scroll's viewer did %q, want an attach at the terminal's own size, then its close", s)
		}
	}
	if want := 5; attaches != want { // the wheel, its refusal, the two pages and the primary screen's; ScrollBottom none
		t.Errorf("%d attaches, want %d: one per scroll that reads the pane", attaches, want)
	}
}

// SendKeys sends hc's names: obor's mapped (newline as ctrl+j), others lowercased (hc reads names without case: no key depends on it).
func TestSendKeysNames(t *testing.T) {
	core := shellCore()
	if err := core.Client().SendKeys(ctx, "t1", port.KeyEsc, port.KeyCtrlU, port.KeyNewline, "1", "Enter"); err != nil {
		t.Fatal(err)
	}
	if got, want := core.Keys("t1"), []string{"esc", "ctrl+u", "ctrl+j", "1", "enter"}; !slices.Equal(got, want) {
		t.Errorf("keys %q, want %q", got, want)
	}
}

// The dialog keys reach terminal.keys as they are, and so does a name hc does not know: hc refuses it.
func TestSendKeysDialogKeys(t *testing.T) {
	core := shellCore()
	keys := []string{port.KeyUp, port.KeyDown, port.KeyLeft, port.KeyRight, port.KeyShiftLeft, port.KeyTab, port.KeySpace}
	if err := core.Client().SendKeys(ctx, "t1", keys...); err != nil {
		t.Fatal(err)
	}
	if got := core.Keys("t1"); !slices.Equal(got, keys) {
		t.Errorf("keys %q, want %q", got, keys)
	}
	if err := core.Client().SendKeys(ctx, "t1", "nosuchkey"); err != nil {
		t.Fatal(err)
	}
	if got := core.Keys("t1"); !slices.Equal(got, append(slices.Clone(keys), "nosuchkey")) {
		t.Errorf("keys after an unknown key %q, want the dialog keys and nosuchkey", got)
	}
}

// hc's WaitStatus is shellpane's wait (the rule's rows are there) on hc's own stream: one row that it ends when the
// agent's report says the turn ended.
func TestWaitStatusTurnEnds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		app   string
		steps []string // after working; the last ends the turn
		until []string
	}{
		{"claude", "claude-code", []string{"working", "done"}, []string{"idle", "done"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				core := agentCore(&hc.Status{State: "working", App: tc.app})
				done := make(chan error, 1)
				go func() { done <- core.Client().WaitStatus(ctx, "t1", tc.until, time.Minute) }()
				synctest.Wait()
				if core.Subscribers() != 1 {
					t.Fatalf("precondition: %d subscribers, want the wait's", core.Subscribers())
				}
				for i, w := range tc.steps {
					core.SetStatus("t1", &hc.Status{State: w, App: tc.app, Msg: "msg"})
					synctest.Wait()
					select {
					case err := <-done:
						if i < len(tc.steps)-1 || err != nil {
							t.Fatalf("the wait ended at %s (step %d): %v; want it to end without error at %s", w, i,
								err, tc.steps[len(tc.steps)-1])
						}
					default:
						if i == len(tc.steps)-1 {
							t.Fatalf("the wait did not end at %s", w)
						}
					}
				}
				core.Down()
			})
		})
	}
}

// A kept terminal whose shell exits with a code is finished for good (P8): the pane is gone to every read and write
// (not found), the snapshot leaves it out, and the stream sends its exit and stays open (no `restarted` to wait for).
func TestFinishedWithCode(t *testing.T) {
	core, st := startedCore(t)
	c := core.Client()
	if _, err := c.Pane(ctx, "t1"); err != nil {
		t.Fatalf("precondition: t1 is live: %v", err)
	}
	core.Exit("t1", 1)
	if ev, ok := next(t, st); !ok || ev.Kind != port.EventExited || ev.Pane != "t1" {
		t.Errorf("event = %+v, %v; want t1's exit", ev, ok)
	}
	if _, err := c.Pane(ctx, "t1"); !port.NotFound(err) {
		t.Errorf("Pane = %v, want not found", err)
	}
	if began, err := c.Prompt(ctx, "t1", "wake", true); began || !port.NotFound(err) {
		t.Errorf("Prompt = %v, %v; want not found before typing", began, err)
	}
	if err := c.Write(ctx, "t1", "echo x", true); !port.NotFound(err) {
		t.Errorf("Write = %v, want not found (hc's finished)", err)
	}
	if err := c.SendKeys(ctx, "t1", port.KeyEnter); !port.NotFound(err) {
		t.Errorf("SendKeys = %v, want not found (hc's finished)", err)
	}
	if err := c.WaitStatus(ctx, "t1", []string{"idle"}, time.Second); !port.NotFound(err) {
		t.Errorf("WaitStatus = %v, want not found", err)
	}
	if snap, err := (hc.Panes{C: c}).Snapshot(ctx); err != nil || len(snap.Panes) != 0 {
		t.Errorf("Snapshot = %+v, %v; want no pane", snap, err)
	}
	select {
	case ev, ok := <-st.C:
		t.Errorf("after the exit the stream sent %+v (open %v), err %v; want it open and quiet", ev, ok, st.Err())
	case <-time.After(100 * time.Millisecond):
	}
}

// RenameProject relabels the project's terminals (obor.project old → name, each agent label relabel maps), leaves
// another project's alone, and says Already on a rerun.
func TestRenameProject(t *testing.T) {
	core := hctest.New()
	for _, r := range []hc.Record{
		{Address: "t1", Labels: map[string]string{hc.LabelProject: "pj", hc.LabelAgent: "pj-w1"}},
		{Address: "t2", Labels: map[string]string{hc.LabelProject: "pj", hc.LabelAgent: "mine"}},
		{Address: "t3", Labels: map[string]string{hc.LabelProject: "other", hc.LabelAgent: "pj-w1"}},
	} {
		core.Add(r)
	}
	c := core.Client()
	relabel := func(l string) string {
		if l == "pj-w1" {
			return "nw-w1"
		}
		return l
	}
	done, err := c.RenameProject(ctx, "pj", "nw", relabel)
	if err != nil || done.Already {
		t.Fatalf("RenameProject = %+v, %v", done, err)
	}
	panes, _ := (hc.Panes{C: c}).Snapshot(ctx)
	got := map[string]string{}
	for _, p := range panes.Panes {
		got[p.ID] = p.Group + "/" + p.Label
	}
	if want := map[string]string{"t1": "nw/nw-w1", "t2": "nw/mine", "t3": "other/pj-w1"}; !maps.Equal(got, want) {
		t.Errorf("after the rename %v, want %v", got, want)
	}
	if again, err := c.RenameProject(ctx, "pj", "nw", relabel); err != nil || !again.Already {
		t.Errorf("a rerun = %+v, %v; want Already", again, err)
	}
}
