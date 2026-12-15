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

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/service"
	"obor/internal/settings"
	"obor/internal/store"
	"obor/internal/testkit"
	"obor/internal/web"
)

// A note's click through obor web open with the terminal step on a fake terminal (testkit.Term): notifications.click
// terminal on macOS focuses the target's pane (an agent's by its label, a project's lead's, a task's lane agent while
// the task holds a lane) and raises the app the adapter names, opening no page; a focus error, an adapter that cannot
// focus, no answer within the wait, a task with no lane and a project this machine does not know open today's page
// after one line that says why; click web, and Linux, focus nothing and say nothing. The opener itself runs as on
// Linux (one probe, no launchd); the step's goos is darwin unless a row says otherwise. In a bubble: the timeout row's
// wait is the fake clock's.
func TestClickFocus(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config(func(c map[string]any) { c["lanes"].(map[string]any)["count"] = 1 })
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	lane := p.LaneDir("L-01")
	if cfg.AgentName("lead", "") != "pj-lead" || cfg.LaneAgent("L-01") != "pj-l-01" {
		t.Fatalf("precondition: the lead %q and L-01's agent %q, want pj-lead and pj-l-01", cfg.AgentName("lead", ""),
			cfg.LaneAgent("L-01"))
	}
	base := "http://" + web.DefaultListen + "/"
	held := map[string]store.LaneRow{"L-01": {Lane: "L-01", Task: "T-7"}}
	landed := map[string]store.LaneRow{"L-01": {Lane: "L-01", Task: "T-7", Landed: true}}
	for _, c := range []struct {
		name    string
		goos    string // the step's ("": darwin)
		click   string // notifications.click as read ("": terminal)
		target  webTarget
		lanes   map[string]store.LaneRow
		focus   error // the fake's Focus answer
		block   bool  // Focus answers only after the test
		app     string
		focused string // the pane Focus got ("": none)
		raised  string // the bundle id raised ("": none)
		url     string // the page opened ("": none)
		why     string // the log line ("": none)
	}{
		{name: "an agent: its pane focused, the app raised, no page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			app: "dev.herdr.app", focused: "w1:p3", raised: "dev.herdr.app"},
		{name: "an adapter that names no app: focused, nothing raised, no page",
			target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"}, focused: "w1:p3"},
		{name: "a project: the lead's pane", target: webTarget{set: true, kind: "p", project: "proj"},
			app: "com.superlogical.rex", focused: "w1:p2", raised: "com.superlogical.rex"},
		{name: "a task that holds a lane: its lane agent's pane", target: webTarget{set: true, kind: "t", project: "proj", id: "T-7"},
			lanes: held, app: "dev.herdr.app", focused: "w1:p3", raised: "dev.herdr.app"},
		{name: "a task whose lane landed: the page", target: webTarget{set: true, kind: "t", project: "proj", id: "T-7"},
			lanes: landed, url: base + "#/t/proj/T-7", why: "task T-7 holds no lane"},
		{name: "a task with no lane: the page", target: webTarget{set: true, kind: "t", project: "proj", id: "T-8"},
			lanes: held, url: base + "#/t/proj/T-8", why: "task T-8 holds no lane"},
		{name: "a focus error: the page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			focus: errors.New("pane w1:p3 not found"), focused: "w1:p3", url: base + "#/a/proj/pj-l-01",
			why: "focus w1:p3: pane w1:p3 not found"},
		{name: "an adapter that cannot focus: the page", target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"},
			focus: port.FocusUnsupported("herdr"), focused: "w1:p3", url: base + "#/a/proj/pj-l-01",
			why: "herdr cannot focus a pane"},
		{name: "no answer within the wait: the page", target: webTarget{set: true, kind: "p", project: "proj"},
			block: true, focused: "w1:p2", url: base + "#/p/proj", why: "the terminal did not answer within 3s"},
		{name: "a project this machine does not know: the page", target: webTarget{set: true, kind: "p", project: "gone"},
			url: base + "#/p/gone", why: `this machine knows no project "gone"`},
		{name: "click web: no focus, the page, nothing said", click: settings.ClickWeb,
			target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"}, url: base + "#/a/proj/pj-l-01"},
		{name: "linux: no focus, the page, nothing said", goos: "linux",
			target: webTarget{set: true, kind: "a", project: "proj", id: "pj-l-01"}, url: base + "#/a/proj/pj-l-01"},
		{name: "no target: no focus, the start page", url: base},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				term := testkit.NewTerm()
				term.Put(port.Pane{ID: "w1:p2", Label: "pj-lead", Agent: "claude", Cwd: p.Root})
				term.Put(port.Pane{ID: "w1:p3", Label: "pj-l-01", Agent: "claude", Cwd: lane})
				term.SetFocusApp(c.app)
				release := make(chan struct{})
				term.Before(func(call testkit.Call) error {
					if call.Op != testkit.OpFocus {
						return nil
					}
					if c.block {
						<-release
					}
					return c.focus
				})
				var raised []string
				step := clickFocus{goos: "darwin",
					click: func() (string, error) { return cmp.Or(c.click, settings.ClickTerminal), nil },
					root: func(name string) (string, bool) {
						return p.Root, name == "proj"
					},
					load:  func(string) (*config.Config, error) { return cfg, nil },
					term:  func(*config.Config) (port.PaneControl, error) { return term.Control(), nil },
					lanes: func(string) (map[string]store.LaneRow, error) { return c.lanes, nil },
					raise: func(_ context.Context, bundle string) error { raised = append(raised, bundle); return nil },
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
				if rc != 0 || stderr.Len() != 0 {
					t.Errorf("exit %d, stderr %q; want 0 and no FAIL", rc, &stderr)
				}
				var focused []string
				for _, call := range term.Calls(testkit.OpFocus) {
					focused = append(focused, call.Pane)
				}
				if want := nonEmpty(c.focused); !slices.Equal(focused, want) {
					t.Errorf("Focus got %q, want %q", focused, want)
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

// nonEmpty is v as a one-item list, none when it is empty.
func nonEmpty(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}
