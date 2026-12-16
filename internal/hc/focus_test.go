package hc_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/port"
	"obor/internal/hc"
	"obor/internal/hc/hctest"
	"obor/internal/herdrapp"
	"obor/internal/herdrapp/herdrapptest"
)

// callsOf is app's calls as CLI argument lines (bare herdr-app is "").
func callsOf(app *herdrapptest.App) []string {
	var out []string
	for _, c := range app.Calls() {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

// hc's Focus on the fake core and window: an open window focuses the pane with its address and returns Herdr's bundle
// id; a nonzero agent.focus reply is an error; with the window closed and the core alive it opens the window, waits
// for status to answer, then focuses; a core down or a gone terminal is an error without opening the window; an empty
// pane address is refused before any call.
func TestFocus(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		pane        string
		windowDown  bool
		coreDown    bool
		gone        bool
		fail        string // agent.focus error reply
		wantBundle  string
		wantErr     string
		wantCalls   []string
		wantFocused string
	}{
		{name: "open window: agent.focus with the terminal address, Herdr's bundle id",
			pane: "t7", wantBundle: herdrapp.BundleID,
			wantCalls: []string{"--version", "status", `do agent.focus {"terminal":"t7"}`}, wantFocused: "t7"},
		{name: "nonzero agent.focus exit: an error, no bundle id",
			pane: "t7", fail: "terminal t7 is gone", wantErr: "terminal t7 is gone",
			wantCalls: []string{"--version", "status", `do agent.focus {"terminal":"t7"}`}},
		{name: "window closed, core alive: open, wait for status, then focus",
			pane: "t7", windowDown: true, wantBundle: herdrapp.BundleID,
			wantCalls: []string{"--version", "status", "", "status", `do agent.focus {"terminal":"t7"}`}, wantFocused: "t7"},
		{name: "window closed, core down: an error without opening the window",
			pane: "t7", windowDown: true, coreDown: true, wantErr: "no hc core answers",
			wantCalls: []string{"--version", "status"}},
		{name: "window closed, terminal gone: an error without opening the window",
			pane: "t7", windowDown: true, gone: true, wantErr: "not_found",
			wantCalls: []string{"--version", "status"}},
		{name: "empty pane address: refused before any call", wantErr: "needs the pane's hc address"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			core, app := hctest.New(), herdrapptest.New()
			if !c.gone && !c.coreDown {
				core.Add(hc.Record{Address: "t7", State: "live", Cwd: "/w"})
			} else if c.coreDown {
				core.Down()
			}
			if c.windowDown {
				app.Down()
			}
			if c.fail != "" {
				app.Fail("agent.focus", c.fail)
			}
			cl := core.Client()
			cl.App = app.Client()
			bundle, err := cl.Focus(context.Background(), c.pane)
			if bundle != c.wantBundle {
				t.Errorf("Focus bundle = %q, want %q", bundle, c.wantBundle)
			}
			switch {
			case c.wantErr == "" && err != nil:
				t.Errorf("Focus = %v, want no error", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Errorf("Focus = %v, want an error naming %q", err, c.wantErr)
			}
			if c.name == "window closed, core down: an error without opening the window" && !port.NotRunning(err) {
				t.Errorf("core down Focus = %v, want port.NotRunning", err)
			}
			if c.gone && !port.NotFound(err) {
				t.Errorf("gone terminal Focus = %v, want port.NotFound", err)
			}
			if got := callsOf(app); !slices.Equal(got, c.wantCalls) {
				t.Errorf("calls = %q, want %q", got, c.wantCalls)
			}
			if got := app.Focused(); got != c.wantFocused {
				t.Errorf("focused = %q, want %q", got, c.wantFocused)
			}
		})
	}
}

// hc's Focused on the fake window: the terminal of the window's focused pane (status' focused_pane, found in ls) is
// focused, another terminal is not, a window with no focused pane focuses none; each answers Herdr's bundle id. A
// closed window is a NotRunning error, and Focused never opens it; an empty pane address is refused before any call.
func TestFocused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	window := func(t *testing.T) (*hc.Client, *herdrapptest.App) {
		t.Helper()
		core, app := hctest.New(), herdrapptest.New()
		app.AddSpace(herdrapptest.Space{ID: "sp1", Name: "proj", Folder: "/w",
			Tabs: []herdrapptest.Tab{{ID: "tb1", Name: "lead"}, {ID: "tb2", Name: "lanes"}}})
		cl := core.Client()
		cl.App = app.Client()
		return cl, app
	}

	cl, _ := window(t)
	if focused, bundle, err := cl.Focused(ctx, "t1"); focused || bundle != herdrapp.BundleID || err != nil {
		t.Errorf("Focused with no pane focused = %v, %q, %v; want false, %s, nil", focused, bundle, err, herdrapp.BundleID)
	}
	if err := cl.App.AgentFocus(ctx, "t2"); err != nil {
		t.Fatalf("precondition: focus t2: %v", err)
	}
	if focused, bundle, err := cl.Focused(ctx, "t2"); !focused || bundle != herdrapp.BundleID || err != nil {
		t.Errorf("Focused of the focused terminal = %v, %q, %v; want true, %s, nil", focused, bundle, err, herdrapp.BundleID)
	}
	if focused, _, err := cl.Focused(ctx, "t1"); focused || err != nil {
		t.Errorf("Focused of another terminal = %v, %v; want false, nil", focused, err)
	}

	cl, app := window(t)
	app.Down()
	focused, bundle, err := cl.Focused(ctx, "t1")
	if focused || bundle != "" || !port.NotRunning(err) {
		t.Errorf("Focused with the window closed = %v, %q, %v; want false, no bundle, a NotRunning error", focused, bundle, err)
	}
	for _, c := range callsOf(app) {
		if c == "" {
			t.Errorf("Focused opened the window (calls %q)", callsOf(app))
		}
	}

	cl, app = window(t)
	if _, _, err := cl.Focused(ctx, ""); err == nil || !strings.Contains(err.Error(), "needs the pane's hc address") {
		t.Errorf("Focused of an empty address = %v, want the refusal", err)
	}
	if got := callsOf(app); len(got) != 0 {
		t.Errorf("calls %q for an empty address, want none", got)
	}
}

// A window opened by Focus that never answers status ends the wait at the short bound, so T-2227 opens obor web
// instead. The fake clock makes the bound exact.
func TestFocusWindowOpensWithinABound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		core, app := hctest.New(), herdrapptest.New()
		core.Add(hc.Record{Address: "t7", State: "live", Cwd: "/w"})
		app.Down()
		statuses := 0
		cl := core.Client()
		cl.App = &herdrapp.Client{Run: func(ctx context.Context, args []string) (herdrapp.Reply, error) {
			if len(args) == 0 {
				return herdrapp.Reply{}, nil // the window does not come up
			}
			if args[0] == "status" {
				statuses++
			}
			return app.Run(ctx, args)
		}}
		start := time.Now()
		bundle, err := cl.Focus(context.Background(), "t7")
		took := time.Since(start)
		if bundle != "" || err == nil || !strings.Contains(err.Error(), "did not answer within") {
			t.Errorf("Focus = %q, %v; want no bundle and the bound error", bundle, err)
		}
		if took != 2*time.Second {
			t.Errorf("Focus waited %s, want the 2s bound", took)
		}
		if statuses < 2 {
			t.Errorf("status asked %d times, want it polled after the open", statuses)
		}
	})
}
