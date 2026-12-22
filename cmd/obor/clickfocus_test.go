package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/settings"
	terminals "obor/internal/terminal"
	"obor/internal/web"
)

// A note's click through obor web open with the terminal step asking the project's serve (a fake serve call, which
// answers the bundle id to raise or why not): notifications.click terminal on macOS has serve focus the target's pane,
// raises the app serve names (`open -b`) and opens no page; an error serve answers, serve naming no app, a raise that
// fails, no answer within the wait and a project this machine does not know open today's page after one line that says
// why; click web, and Linux, ask no serve, raise nothing and say nothing. The opener itself runs as on Linux (one probe,
// no launchd); the step's goos is darwin unless a row says otherwise. In a bubble: the timeout row's wait is the fake
// clock's.
func TestClickFocus(t *testing.T) {
	t.Parallel()
	base := "http://" + web.DefaultListen + "/"
	for _, c := range []struct {
		name   string
		goos   string // the step's ("": darwin)
		click  string // notifications.click as read ("": terminal)
		target webTarget
		bundle string // serve's answer
		serve  error  // serve's error
		block  bool   // serve answers only after the test
		raise  error  // what `open -b` answers
		asked  string // the target serve got, "<kind> <id>" at "/p/proj" ("": serve was not asked)
		raised string // the bundle id raised ("": none)
		url    string // the page opened ("": none)
		why    string // the log line ("": none)
	}{
		{name: "an agent: serve focuses it, the app is raised, no page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			bundle: "dev.herdr.app", asked: "a pj-l-01", raised: "dev.herdr.app"},
		{name: "serve names no app: nothing raised, the page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			asked: "a pj-l-01", url: base + "#/a/proj/pj-l-01", why: "no app is recorded for the terminal's panes"},
		{name: "a project: the project's own target", target: webTarget{set: true, kind: "p", project: "proj"},
			bundle: "com.superlogical.rex", asked: "p ", raised: "com.superlogical.rex"},
		{name: "a task: the task's own target", target: webTarget{set: true, kind: "t", project: "proj", id: "T-7"},
			bundle: "dev.herdr.app", asked: "t T-7", raised: "dev.herdr.app"},
		{name: "serve refuses (a task with no lane): the page", target: webTarget{set: true, kind: "t", project: "proj", id: "T-8"},
			serve: errors.New("task T-8 holds no lane"), asked: "t T-8", url: base + "#/t/proj/T-8", why: "task T-8 holds no lane"},
		{name: "serve cannot focus: the page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			serve: errors.New("focus w1:p3: pane w1:p3 not found"), asked: "a pj-l-01", url: base + "#/a/proj/pj-l-01",
			why: "focus w1:p3: pane w1:p3 not found"},
		{name: "no serve runs: the page", target: webTarget{set: true, kind: "p", project: "proj"},
			serve: errors.New("obor serve is not running (dial unix /p/proj/.obor/state/serve.sock: connect: no such file or directory)"),
			asked: "p ", url: base + "#/p/proj",
			why: "obor serve is not running (dial unix /p/proj/.obor/state/serve.sock: connect: no such file or directory)"},
		{name: "the app cannot be raised: the page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			bundle: "dev.herdr.app", raise: errors.New("open -b dev.herdr.app: exit status 1"), asked: "a pj-l-01",
			raised: "dev.herdr.app", url: base + "#/a/proj/pj-l-01", why: "open -b dev.herdr.app: exit status 1"},
		{name: "no answer within the wait: the page", target: webTarget{set: true, kind: "p", project: "proj"},
			block: true, asked: "p ", url: base + "#/p/proj", why: "the terminal did not answer within 3s"},
		{name: "a project this machine does not know: the page, serve not asked", target: webTarget{set: true, kind: "p", project: "gone"},
			url: base + "#/p/gone", why: `this machine knows no project "gone"`},
		{name: "click web: serve not asked, the page, nothing said", click: settings.ClickWeb,
			target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"}, url: base + "#/a/proj/pj-l-01"},
		{name: "linux: serve not asked, the page, nothing said", goos: "linux",
			target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"}, url: base + "#/a/proj/pj-l-01"},
		{name: "no target: serve not asked, the start page", url: base},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				var asked, raised []string
				step := clickFocus{goos: "darwin",
					click: func() (string, error) { return cmp.Or(c.click, settings.ClickTerminal), nil },
					root:  func(name string) (string, bool) { return "/p/" + name, name == "proj" },
					serve: func(_ context.Context, root string, tg webTarget) (string, error) {
						asked = append(asked, root+" "+tg.kind+" "+tg.id)
						if c.block {
							<-release
						}
						return c.bundle, c.serve
					},
					raise: func(_ context.Context, bundle string) error { raised = append(raised, bundle); return c.raise },
					wait:  clickFocusWait,
				}
				if c.goos != "" {
					step.goos = c.goos
				}
				var opened []string
				var log, stderr bytes.Buffer
				o := webOpener{w: service.Web{GOOS: "linux"}, target: c.target, focus: step.focus, log: &log,
					probe: func(context.Context) error { return nil },
					open:  func(_ context.Context, url string) error { opened = append(opened, url); return nil },
				}
				start := time.Now()
				rc := o.run(context.Background(), &stderr)
				took := time.Since(start)
				close(release)
				synctest.Wait() // the stub goroutine's recorded answer is read below
				if rc != 0 || stderr.Len() != 0 {
					t.Errorf("exit %d, stderr %q; want 0 and no FAIL", rc, &stderr)
				}
				var want []string
				if c.asked != "" {
					want = []string{"/p/proj " + c.asked}
				}
				if !slices.Equal(asked, want) {
					t.Errorf("serve was asked %q, want %q", asked, want)
				}
				if want := nonEmpty(c.raised); !slices.Equal(raised, want) {
					t.Errorf("raised %q, want %q", raised, want)
				}
				if want := nonEmpty(c.url); !slices.Equal(opened, want) {
					t.Errorf("opened %q, want %q", opened, want)
				}
				line := log.String()
				if c.why == "" && line != "" || c.why != "" && (strings.Count(line, "\n") != 1 ||
					line != "obor web open: the terminal: "+c.why+": obor web opens\n") {
					t.Errorf("log %q, want the one line of %q", line, c.why)
				}
				if c.block && took != clickFocusWait {
					t.Errorf("the step took %s, want its wait %s", took, clickFocusWait)
				}
			})
		})
	}
}

// With no serve socket the click's real call to serve answers at once with the error that says so (never a retry
// until the wait is over): the step is not done, and its why is that error.
func TestClickFocusNoServe(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	step := clickFocus{goos: "darwin",
		click: func() (string, error) { return settings.ClickTerminal, nil },
		root:  func(string) (string, bool) { return root, true },
		serve: askServe,
		raise: func(context.Context, string) error { t.Error("nothing is raised without an answer"); return nil },
		wait:  clickFocusWait,
	}
	start := time.Now()
	done, why := step.focus(context.Background(), webTarget{set: true, kind: "p", project: "proj"})
	if done || why == nil || !strings.Contains(why.Error(), "obor serve is not running") {
		t.Errorf("focus = %v, %v; want not done, with the error that serve is not running", done, why)
	}
	if took := time.Since(start); took > clickFocusWait/2 {
		t.Errorf("the step took %s with no socket, want an answer at once", took)
	}
}

// The click path reads no PATH and none of the terminals' variables (their pane and socket variables, the session and
// the XDG directories that move a registry) from its own environment: the bare process obor.app starts has none of
// them, and the terminal's environment is serve's. It reads what finds the machine's own files (HOME).
func TestClickFocusReadsNoTerminalEnvironment(t *testing.T) {
	t.Parallel()
	forbidden := map[string]bool{"PATH": true}
	for _, d := range terminals.All {
		forbidden[d.PaneVar], forbidden[d.Socket] = true, true
		for _, v := range d.Env {
			forbidden[v] = true
		}
	}
	delete(forbidden, "")
	if len(forbidden) < 5 {
		t.Fatalf("precondition: the forbidden variables are PATH and the terminals', got %v", forbidden)
	}
	home := t.TempDir()
	var read []string
	env := project.Env(func(key string) (string, bool) {
		read = append(read, key)
		if key == "HOME" {
			return home, true
		}
		return "", false
	})
	step := clickFocusOf(env, "darwin")
	step.root = func(string) (string, bool) { return "/p/proj", true } // the registry's own files are not this test's
	var served, raised int
	step.serve = func(context.Context, string, webTarget) (string, error) { served++; return "dev.herdr.app", nil }
	step.raise = func(context.Context, string) error { raised++; return nil }
	done, why := step.focus(context.Background(), webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"})
	if !done || why != nil || served != 1 || raised != 1 {
		t.Fatalf("focus = %v, %v with %d serve calls and %d raises; want done, one of each", done, why, served, raised)
	}
	if !slices.Contains(read, "HOME") {
		t.Fatalf("precondition: the step read the settings file through HOME, read %v", read)
	}
	for _, key := range read {
		if forbidden[key] {
			t.Errorf("the click path read %s from its own environment", key)
		}
	}
}

// nonEmpty is v as a one-item list, none when it is empty.
func nonEmpty(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}
