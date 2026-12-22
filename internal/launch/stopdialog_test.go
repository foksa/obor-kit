package launch_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/launch"
)

// The stop's interrupt phase is one loop over observations: the terminal's status and the kind's dialog rule on the
// same screen read. A dialog on the screen, whatever the status, gets the kind's interrupt and the next observation,
// up to three rounds; the quit, the input's clear and the after-Escape keys are never typed while a dialog shows.
// The launchers here are built as cmd/obor builds them: the terminal behind port.ControlAt with the project's kinds'
// dialog rule.

// step is what the pane shows after an Escape: its screen and its agent's status as the terminal reads it.
type step struct{ screen, status string }

// escSteps is a terminal where the n-th Escape to a pane brings steps[n-1]; past the list the pane stays as it is.
type escSteps struct {
	control
	f     *term
	mu    sync.Mutex
	steps []step
}

func (e *escSteps) SendKeys(ctx context.Context, pane string, keys ...string) error {
	err := e.control.SendKeys(ctx, pane, keys...)
	if !slices.Contains(keys, port.KeyEsc) {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.steps) > 0 {
		s := e.steps[0]
		e.steps = e.steps[1:]
		e.f.Set(pane, func(p *mpane) { p.Screen, p.Status = s.screen, s.status })
	}
	return err
}

// capture is a captured screen, its path under the repository's root.
func capture(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, path...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The captured dialogs: Claude's question with text typed in its free row and without; agy's write-in box ("esc
// Back") and the question it goes back to (docs/research/question-hooks.md).
func claudeQuestion(t *testing.T) (typed, plain string) {
	plain = capture(t, "web", "src", "lib", "testdata", "dialogs", "claude-herdr-question.txt")
	return strings.Replace(plain, "4. Type something else", "4. Kiwi", 1), plain
}

func agyWriteIn(t *testing.T) (box, question string) {
	dir := []string{"tests", "conformance", "testdata", "question"}
	return capture(t, append(dir, "agy-writein-1-4.txt")...), capture(t, append(dir, "agy-writein-0-open.txt")...)
}

// dialogFx is a launcher fixture with an agent of kind in pane w1:p3, its terminal reading status, its screen screen;
// each Escape brings the next of steps (the fake's own Escape changes nothing). Every key of the quit's (the quit, a
// clear, the after-Escape keys) typed while the pane's screen shows a dialog of kind fails the test.
func dialogFx(t *testing.T, kind, status, screen string, steps ...step) *fx {
	t.Helper()
	x := setup(t)
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	seen := func(kind, screen string) bool { return agents.DialogShown(cfg.Kinds(), kind, screen) }
	a := x.agent("w1:p3", "pj-l-01", kind, status)
	x.f.Set(a.ID, func(p *mpane) { p.Screen, p.OnEsc = screen, "ignore" })
	x.wrap = func(h control) control {
		return port.ControlAt(&escSteps{control: h, f: x.f, steps: steps}, seen, nil)
	}
	x.f.Before(func(call string) {
		quitKey := strings.HasPrefix(call, "Write pane=w1:p3") || hasParts(call, "SendKeys pane=w1:p3 keys=[ctrl+c]") ||
			hasParts(call, "SendKeys pane=w1:p3 keys=[ctrl+u]")
		if quitKey && seen(kind, x.f.At("w1:p3").Screen) {
			t.Errorf("typed while the dialog shows: %s", call)
		}
	})
	return x
}

// keysBeforeExit is the keys sent to pane w1:p3 before the quit was typed (all of them when it never was).
func keysBeforeExit(x *fx) string {
	var keys []string
	for _, c := range x.f.Calls() {
		switch {
		case hasParts(c, "Write pane=w1:p3 submit=true text=/exit"):
			return strings.Join(keys, " ")
		case hasParts(c, "SendKeys pane=w1:p3"):
			keys = append(keys, strings.Fields(c[strings.Index(c, "keys="):])[0])
		}
	}
	return strings.Join(keys, " ")
}

func TestStopInterruptPhase(t *testing.T) {
	t.Parallel()
	box, question := agyWriteIn(t)
	typed, plain := claudeQuestion(t)
	for _, c := range []struct {
		name, kind, status, screen string
		steps                      []step
		keys                       string // the keys sent before the quit (or all of them, when none was typed)
	}{{
		name: "agy write-in, blocked: Escape back to its question, still blocked, a second Escape, then the quit",
		kind: "agy", status: "blocked", screen: box,
		steps: []step{{question, "blocked"}, {"", "idle"}},
		keys:  "keys=[esc] keys=[esc] keys=[ctrl+u]",
	}, {
		name: "agy write-in, the terminal reads working: two Escapes, then the quit, never /exit into the dialog",
		kind: "agy", status: "working", screen: box,
		steps: []step{{question, "working"}, {"", "idle"}},
		keys:  "keys=[esc] keys=[esc] keys=[ctrl+u]",
	}, {
		name: "Claude question, the terminal reads done, text typed: an Escape per step, then the quit",
		kind: "claude", status: "done", screen: typed,
		steps: []step{{plain, "done"}, {"", "idle"}},
		keys:  "keys=[esc] keys=[esc] keys=[ctrl+c]",
	}, {
		name: "working, no dialog, idle after Escape: the quit (unchanged)",
		kind: "claude", status: "working", screen: "",
		steps: []step{{"", "idle"}},
		keys:  "keys=[esc] keys=[ctrl+c]",
	}, {
		name: "idle, no dialog: the input cleared, the quit (unchanged)",
		kind: "claude", status: "idle", screen: "❯ \n",
		keys: "keys=[ctrl+u]",
	}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := dialogFx(t, c.kind, c.status, c.screen, c.steps...)
			out, ok := x.stop("pj-l-01", "", false)
			eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
			if !ok || x.f.All[0].Kind != "" || len(x.calls("text=/exit")) != 1 {
				t.Errorf("the quit typed once, the agent gone: %+v %q", x.f.All[0], x.f.Calls())
			}
			eq(t, keysBeforeExit(x), c.keys, "the keys before the quit")
		})
	}
	t.Run("a dialog that survives three rounds, no force: FAIL naming the dialog, nothing of the quit typed", func(t *testing.T) {
		t.Parallel()
		x := dialogFx(t, "claude", "done", typed)
		x.wait = shortWait
		out, ok := x.stop("pj-l-01", "", false)
		eq(t, keysBeforeExit(x), "keys=[esc] keys=[esc] keys=[esc]", "three Escapes, no clear")
		eq(t, failLine(out), "FAIL pj-l-01 still shows its question dialog after 3 interrupts (--force terminates it)", "result")
		if ok || len(x.calls("Write")) > 0 || x.f.All[0].Kind != "claude" || x.f.All[0].Screen != typed {
			t.Errorf("not stopped, nothing typed: %+v %q", x.f.All[0], x.f.Calls())
		}
		// serve's drop refuses on this refusal alone: port.NeedsForce reads it.
		if _, err := x.launcher(io.Discard).Stop(context.Background(), "pj-l-01", "", false); !port.NeedsForce(err) {
			t.Errorf("the refusal %v is no stop only force ends", err)
		}
	})
	t.Run("a dialog that survives three rounds, --force: terminated, nothing of the quit typed", func(t *testing.T) {
		t.Parallel()
		x := dialogFx(t, "claude", "done", typed)
		x.wait = shortWait
		x.onKill = func(_ int, sig syscall.Signal) {
			if sig == syscall.SIGTERM { // the signal ends it at once
				x.f.Set("w1:p3", func(p *mpane) { p.Kind, p.Name, p.Status, p.Foreground, p.Procs = "", "", "", 1, nil })
				x.gone["2"] = true
			}
		}
		out, ok := x.stop("pj-l-01", "", true)
		eq(t, keysBeforeExit(x), "keys=[esc] keys=[esc] keys=[esc]", "three Escapes, no clear")
		contains(t, out, "warning: pj-l-01 still shows its question dialog after 3 interrupts: terminating it", "said")
		eq(t, last(out), "STOPPED pj-l-01 (pane w1:p3)", "result")
		if !ok || len(x.calls("Write")) > 0 || strings.Join(x.kills, ",") != "2 terminated" {
			t.Errorf("SIGTERM, nothing typed: %q %q", x.kills, x.f.Calls())
		}
	})
}

// Restart's stop is the same one: an agent its terminal reads done at its dialog is blocked, a restart without force
// refuses it as it refuses a working one (nothing typed), and --force interrupts it first.
func TestRestartAtADialog(t *testing.T) {
	t.Parallel()
	typed, _ := claudeQuestion(t)
	x := dialogFx(t, "claude", "done", typed, step{"", "idle"})
	x.sid("pj-l-01", "sid-1")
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

// A fresh brief's start (serve's stop: it interrupts an agent at a dialog without force) at a question with text typed,
// its terminal reading working: an Escape per step, the quit, then the start on the brief; nothing is typed into the
// dialog. A working agent with no dialog is still refused without force.
func TestFreshBriefAtADialog(t *testing.T) {
	t.Parallel()
	typed, plain := claudeQuestion(t)
	x := dialogFx(t, "claude", "working", typed, step{plain, "working"}, step{"", "idle"})
	out, ok := x.restart(launch.Request{Agent: "pj-l-01", Fresh: true, Prompt: "the brief"})
	if !ok {
		t.Fatalf("a fresh brief at a dialog was not started:\n%s", out)
	}
	eq(t, keysBeforeExit(x), "keys=[esc] keys=[esc] keys=[ctrl+c]", "two Escapes, the after-Escape clear, then the quit")
	if exit, start := x.index("Write pane=w1:p3 submit=true text=/exit"), x.index("Start"); exit < 0 || start < exit {
		t.Errorf("/exit, then the start: %q", x.f.Calls())
	}
	contains(t, x.startCall(), "the brief", "started on the brief")

	w := setup(t)
	w.agent("w1:p3", "pj-l-01", "claude", "working")
	out, ok = w.restart(launch.Request{Agent: "pj-l-01", Fresh: true, Prompt: "the brief"})
	eq(t, failLine(out), "FAIL pj-l-01 is working (--force to restart anyway)", "a working agent")
	if ok || len(w.calls("SendKeys")) > 0 {
		t.Errorf("a working agent is not interrupted: %q", w.f.Calls())
	}
}
