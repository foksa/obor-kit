package launch_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/launch"
)

// A stop reads its agent's status through the launcher's terminal control, which cmd/obor builds with the project's
// kinds' dialog rule (port.ControlAt): an agent its terminal reads done or idle at its kind's dialog is blocked, so the
// stop sends the interrupt and never types the quit into the dialog. Stop and Restart share the one read (stop), and
// every launcher (obor restart, serve's stops) is built over that control.

// escCloses is a terminal where the dialog on a pane's screen closes at the need-th Escape.
type escCloses struct {
	control
	f    *term
	need int
	seen int
}

func (e *escCloses) SendKeys(ctx context.Context, pane string, keys ...string) error {
	err := e.control.SendKeys(ctx, pane, keys...)
	if slices.Contains(keys, port.KeyEsc) {
		if e.seen++; e.seen == e.need {
			e.f.Set(pane, func(p *mpane) { p.Screen = "" })
		}
	}
	return err
}

// dialogFx is a launcher fixture whose control is cmd/obor's: the terminal behind port.ControlAt with the project's
// kinds' dialog rule; the dialog closes at the need-th Escape. It returns the question frame with text typed in its
// free row, the captured Claude question (web/src/lib/testdata/dialogs).
func dialogFx(t *testing.T, need int) (*fx, string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "testdata", "dialogs", "claude-herdr-question.txt"))
	if err != nil {
		t.Fatal(err)
	}
	frame := strings.Replace(string(b), "4. Type something.", "4. Kiwi", 1)
	x := setup(t)
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !agents.DialogShown(cfg.Kinds(), "claude", frame) {
		t.Fatal("precondition: the question frame is a dialog of the claude kind")
	}
	x.wrap = func(h control) control {
		return port.ControlAt(&escCloses{control: h, f: x.f, need: need}, func(kind, screen string) bool {
			return agents.DialogShown(cfg.Kinds(), kind, screen)
		})
	}
	return x, frame
}

// keysBeforeExit is the keys sent to pane before the quit was typed.
func keysBeforeExit(x *fx) []string {
	var keys []string
	for _, c := range x.f.Calls() {
		switch {
		case hasParts(c, "Write pane=w1:p3 submit=true text=/exit"):
			return keys
		case hasParts(c, "SendKeys pane=w1:p3"):
			keys = append(keys, strings.Fields(c[strings.Index(c, "keys="):])[0])
		}
	}
	return keys
}

func TestStopAtADialog(t *testing.T) {
	t.Parallel()
	t.Run("the terminal reads done at the question, text typed: Escape, idle, /exit, exited", func(t *testing.T) {
		t.Parallel()
		x, frame := dialogFx(t, 1)
		x.agent("w1:p3", "pj-l-01", "claude", "done")
		x.f.Set("w1:p3", func(p *mpane) { p.Screen = frame })
		out, ok := x.stop("pj-l-01", "", false)
		eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
		esc, wait, exit := x.index("SendKeys keys=[esc] pane=w1:p3"), x.index("WaitStatus"), x.index("Write pane=w1:p3 submit=true text=/exit")
		if !ok || esc < 0 || wait < esc || exit < wait || x.f.All[0].Kind != "" {
			t.Errorf("Escape, then the idle wait, then /exit, the agent gone: %+v %q", x.f.All[0], x.f.Calls())
		}
		eq(t, strings.Join(keysBeforeExit(x), " "), "keys=[esc] keys=[ctrl+c]", "one Escape, the kind's after-Escape clear, then the quit")
	})
	t.Run("the dialog survives the first Escape: a second Escape, then /exit", func(t *testing.T) {
		t.Parallel()
		x, frame := dialogFx(t, 2)
		x.agent("w1:p3", "pj-l-01", "claude", "done")
		x.f.Set("w1:p3", func(p *mpane) { p.Screen = frame })
		out, ok := x.stop("pj-l-01", "", false)
		eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
		if !ok || x.f.All[0].Kind != "" {
			t.Errorf("stopped: %+v %q", x.f.All[0], x.f.Calls())
		}
		eq(t, strings.Join(keysBeforeExit(x), " "), "keys=[esc] keys=[esc] keys=[ctrl+c]", "two Escapes, the after-Escape clear, then the quit")
	})
	t.Run("the dialog stays after the second Escape: FAIL naming --force, no /exit typed", func(t *testing.T) {
		t.Parallel()
		x, frame := dialogFx(t, 99)
		x.wait = shortWait
		x.agent("w1:p3", "pj-l-01", "claude", "done")
		x.f.Set("w1:p3", func(p *mpane) { p.Screen = frame })
		out, ok := x.stop("pj-l-01", "", false)
		if got := strings.Join(keysBeforeExit(x), " "); got != "keys=[esc] keys=[esc]" {
			t.Fatalf("precondition: two Escapes sent, got %q", got)
		}
		contains(t, failLine(out), "FAIL pj-l-01 still blocked", "result")
		contains(t, failLine(out), "after Escape (--force stops it)", "result")
		if ok || len(x.calls("text=/exit")) > 0 || x.f.All[0].Kind != "claude" || x.f.All[0].Screen != frame {
			t.Errorf("not stopped, nothing typed into the dialog: %+v %q", x.f.All[0], x.f.Calls())
		}
	})
	t.Run("the terminal reads blocked at the dialog: one Escape, then /exit (unchanged)", func(t *testing.T) {
		t.Parallel()
		x, frame := dialogFx(t, 1)
		x.agent("w1:p3", "pj-l-01", "claude", "blocked")
		x.f.Set("w1:p3", func(p *mpane) { p.Screen = frame })
		out, ok := x.stop("pj-l-01", "", false)
		eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
		if !ok || x.f.All[0].Kind != "" {
			t.Errorf("stopped: %+v %q", x.f.All[0], x.f.Calls())
		}
		eq(t, strings.Join(keysBeforeExit(x), " "), "keys=[esc] keys=[ctrl+c]",
			"Escape, the restored prompt cleared, then the quit")
	})
	t.Run("an idle agent with no dialog: input cleared, /exit, no Escape (unchanged)", func(t *testing.T) {
		t.Parallel()
		x, _ := dialogFx(t, 1)
		x.agent("w1:p3", "pj-l-01", "claude", "idle")
		x.f.Set("w1:p3", func(p *mpane) { p.Screen = "❯ \n" })
		out, ok := x.stop("pj-l-01", "", false)
		eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
		if !ok || x.f.All[0].Kind != "" || len(x.calls("WaitStatus")) > 0 {
			t.Errorf("stopped with no idle wait: %+v %q", x.f.All[0], x.f.Calls())
		}
		eq(t, strings.Join(keysBeforeExit(x), " "), "keys=[ctrl+u]", "only the input cleared before the quit")
	})
}

// Restart's stop is the same one: an agent its terminal reads done at its dialog is blocked, a restart without force
// refuses it as it refuses a working one (nothing typed), and --force interrupts it first. obor restart and serve's
// stops build their launcher over the same control (cmd/obor's terminal rows: port.ControlAt).
func TestRestartAtADialog(t *testing.T) {
	t.Parallel()
	x, frame := dialogFx(t, 1)
	x.sid("pj-l-01", "sid-1")
	x.agent("w1:p3", "pj-l-01", "claude", "done")
	x.f.Set("w1:p3", func(p *mpane) { p.Screen = frame })
	out, ok := x.restart(launch.Request{Agent: "pj-l-01"})
	eq(t, failLine(out), "FAIL pj-l-01 is blocked (--force to restart anyway)", "result")
	if ok || len(x.calls("Write")) > 0 || len(x.calls("SendKeys")) > 0 || x.startCall() != "" {
		t.Fatalf("nothing typed or started: %q", x.f.Calls())
	}
	out, ok = x.restart(launch.Request{Agent: "pj-l-01", Force: true})
	restarted(t, last(out), "pj-l-01", "w1:p3", "sid-1")
	esc, exit := x.index("SendKeys keys=[esc] pane=w1:p3"), x.index("Write pane=w1:p3 submit=true text=/exit")
	if !(ok && esc >= 0 && esc < exit) {
		t.Errorf("--force: Escape, then /exit: %q", x.f.Calls())
	}
}

// --force at a dialog that stays after both Escapes terminates the agent: the quit is never typed into the dialog.
func TestForceStopTerminatesAtAStuckDialog(t *testing.T) {
	t.Parallel()
	x, frame := dialogFx(t, 99)
	x.wait = shortWait
	a := x.agent("w1:p3", "pj-l-01", "claude", "done")
	x.f.Set(a.ID, func(p *mpane) { p.Screen = frame })
	x.onKill = func(_ int, sig syscall.Signal) {
		if sig == syscall.SIGTERM { // the signal ends it at once
			x.f.Set(a.ID, func(p *mpane) { p.Kind, p.Name, p.Status, p.Foreground, p.Procs = "", "", "", 1, nil })
			x.gone["2"] = true
		}
	}
	out, ok := x.stop("pj-l-01", "", true)
	if got := strings.Join(keysBeforeExit(x), " "); !strings.HasPrefix(got, "keys=[esc] keys=[esc]") {
		t.Fatalf("precondition: two Escapes sent, got %q", got)
	}
	contains(t, out, "warning: pj-l-01 still blocked", "said")
	eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
	if !ok || len(x.calls("text=/exit")) > 0 || strings.Join(x.kills, ",") != "2 terminated" {
		t.Errorf("SIGTERM, no /exit typed into the dialog: %q %q", x.kills, x.f.Calls())
	}
}

// A fresh brief's start interrupts an agent at a dialog its terminal reads done (Escape, then the quit), and starts it
// on the brief; nothing is typed into the dialog. A working agent is still refused without force.
func TestFreshBriefAtADialog(t *testing.T) {
	t.Parallel()
	x, frame := dialogFx(t, 1)
	x.agent("w1:p3", "pj-l-01", "claude", "done")
	x.f.Set("w1:p3", func(p *mpane) { p.Screen = frame })
	out, ok := x.restart(launch.Request{Agent: "pj-l-01", Fresh: true, Prompt: "the brief"})
	if !ok {
		t.Fatalf("a fresh brief at a dialog was not started:\n%s", out)
	}
	esc, exit, start := x.index("SendKeys keys=[esc] pane=w1:p3"), x.index("Write pane=w1:p3 submit=true text=/exit"), x.index("Start")
	if esc < 0 || exit < esc || start < exit {
		t.Errorf("Escape, then /exit, then the start: %q", x.f.Calls())
	}
	contains(t, x.startCall(), "the brief", "started on the brief")
	for _, c := range x.calls("Write pane=w1:p3") {
		if !strings.Contains(c, "text=/exit") && !strings.Contains(c, "text=cd ") && !strings.Contains(c, "&&") {
			t.Errorf("typed into the pane: %q", c)
		}
	}

	w := setup(t)
	w.agent("w1:p3", "pj-l-01", "claude", "working")
	out, ok = w.restart(launch.Request{Agent: "pj-l-01", Fresh: true, Prompt: "the brief"})
	eq(t, failLine(out), "FAIL pj-l-01 is working (--force to restart anyway)", "a working agent")
	if ok || len(w.calls("SendKeys")) > 0 {
		t.Errorf("a working agent is not interrupted: %q", w.f.Calls())
	}
}
