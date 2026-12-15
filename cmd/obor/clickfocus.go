package main

// A desktop note's click on macOS: the target's pane focused in its terminal and the terminal's app brought forward,
// before obor web open opens a page. notifications.click (internal/settings) chooses it ("terminal", the default) or
// obor web's page ("web"); Linux has no such step. The step resolves the target's project by its name
// (~/.obor/projects.json), the project's configured terminal and the pane (an agent's by its label, a project's by its
// lead's, a task's by its lane's agent while the task holds a lane), then asks the terminal's adapter to focus it
// (port.PaneOps.Focus) and runs `open -b` of the app it names. A failure, an adapter that cannot focus, or no answer
// within clickFocusWait opens the page as without the step, after one line that says why (never an alert).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"time"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/settings"
	"obor/internal/store"
)

// clickFocusWait bounds the whole terminal step: a click that cannot reach the pane by then opens the page.
const clickFocusWait = 3 * time.Second

// clickFocus is a click's terminal step and what it touches outside this process.
type clickFocus struct {
	goos  string
	click func() (string, error)                              // notifications.click as settings.Click reads the file
	root  func(name string) (string, bool)                    // the root of the project the machine knows as name
	load  func(root string) (*config.Config, error)           // that project's config
	term  func(cfg *config.Config) (port.PaneControl, error)  // its configured terminal's pane control
	lanes func(root string) (map[string]store.LaneRow, error) // its lane rows, by lane
	raise func(ctx context.Context, bundle string) error      // brings the app with that bundle id forward
	wait  time.Duration
}

// clickFocusOf is the step over this machine: env's settings file, project registry and terminals, `open -b`.
func clickFocusOf(env project.Env, goos string) clickFocus {
	return clickFocus{
		goos: goos,
		click: func() (string, error) {
			s, _, err := settings.Load(env)
			return settings.Click(s), err
		},
		root: func(name string) (string, bool) { return project.RootOf(name, env) },
		load: config.Load,
		term: func(cfg *config.Config) (port.PaneControl, error) {
			t, err := terminal(cfg, env)
			return t.Control, err
		},
		lanes: store.ReadLanesAt,
		raise: raiseApp,
		wait:  clickFocusWait,
	}
}

// focus is the step for t. done: the pane is focused and its app raised, so no page opens. Not done with a nil error:
// no step (not macOS, no target, notifications.click says web). Not done with an error: why the page opens instead.
func (c clickFocus) focus(ctx context.Context, t webTarget) (done bool, why error) {
	if c.goos != "darwin" || !t.set {
		return false, nil
	}
	click, err := c.click()
	if err != nil {
		return false, err
	}
	if click != settings.ClickTerminal {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.wait)
	defer cancel()
	res := make(chan error, 1) // the step's answer, read here or dropped once the wait is over
	go func() { res <- c.focusPane(ctx, t) }()
	select {
	case err := <-res:
		return err == nil, err
	case <-ctx.Done():
		return false, fmt.Errorf("the terminal did not answer within %s", c.wait)
	}
}

// focusPane resolves t's pane in its project's terminal, focuses it and raises the app the adapter names.
func (c clickFocus) focusPane(ctx context.Context, t webTarget) error {
	root, ok := c.root(t.project)
	if !ok {
		return fmt.Errorf("this machine knows no project %q", t.project)
	}
	cfg, err := c.load(root)
	if err != nil {
		return err
	}
	agent, err := c.agentOf(cfg, root, t)
	if err != nil {
		return err
	}
	h, err := c.term(cfg)
	if err != nil {
		return err
	}
	l := &launch.Launcher{Cfg: cfg, H: h, Out: io.Discard}
	pane, err := l.PaneOf(ctx, agent, "")
	if err != nil {
		return fmt.Errorf("the pane of %s: %w", agent, err)
	}
	bundle, err := h.Focus(ctx, pane)
	switch {
	case port.Unsupported(err):
		return err // the terminal's own words: <kind> cannot focus a pane
	case err != nil:
		return fmt.Errorf("focus %s: %w", pane, err)
	}
	if bundle == "" {
		return nil
	}
	return c.raise(ctx, bundle)
}

// agentOf is the agent whose pane t's click focuses: an agent target's own, a project's lead, a task's lane agent while
// the task holds a lane (a lane row of the task that has not landed).
func (c clickFocus) agentOf(cfg *config.Config, root string, t webTarget) (string, error) {
	switch t.kind {
	case "a":
		return t.id, nil
	case "p":
		if lead := cfg.AgentName("lead", ""); lead != "" {
			return lead, nil
		}
		return "", fmt.Errorf("project %s names no lead agent", t.project)
	case "t":
		rows, err := c.lanes(root)
		if err != nil {
			return "", err
		}
		for _, lane := range slices.Sorted(maps.Keys(rows)) {
			if r := rows[lane]; r.Task == t.id && !r.Landed {
				return cfg.LaneAgent(lane), nil
			}
		}
		return "", fmt.Errorf("task %s holds no lane", t.id)
	}
	return "", errors.New("unknown target kind " + t.kind)
}

// raiseApp brings the app with bundle id forward: `open -b <bundle>`.
func raiseApp(ctx context.Context, bundle string) error {
	if b, err := exec.CommandContext(ctx, "/usr/bin/open", "-b", bundle).CombinedOutput(); err != nil {
		return fmt.Errorf("open -b %s: %v: %s", bundle, err, b)
	}
	return nil
}
