// clickfocus.go: a desktop note's click, answered in serve: the target's agent resolved from the project's own state and
// its pane focused through the loop's Focus, the terminal serve holds the environment of.
package app

import (
	"context"
	"errors"
	"fmt"

	"obor/internal/app/wire"
	"obor/internal/config"
)

// clickFocusCall answers the socket's click_focus request (wire.ClickFocusReq): the pane of the agent the target names
// (clickAgent) focused through the loop's Focus, the reply the bundle id of the app to bring forward ("": none). It
// records nothing and changes no state: a read of the terminal and a focus. Refused: no served project at the
// request's root, no loop or no Focus, what clickAgent refuses, and Focus's own error.
func (a *App) clickFocusCall(ctx context.Context, c wire.ClickFocusReq) (string, error) {
	a.mu.Lock()
	p := a.projAt(c.Root)
	a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodClickFocus, c.Root)
	}
	fx, err := a.loopOf(p)
	if err != nil {
		return "", fmt.Errorf("%s: %v", wire.MethodClickFocus, err)
	}
	if fx.Focus == nil {
		return "", fmt.Errorf("%s: serve has no terminal focus for %s", wire.MethodClickFocus, p.name)
	}
	a.mu.Lock()
	agent, err := p.clickAgent(fx.Cfg, c)
	a.mu.Unlock()
	if err != nil {
		return "", err
	}
	bundle, err := fx.Focus(ctx, agent)
	if err != nil {
		return "", err
	}
	return bundle, nil
}

// clickAgent is the agent whose pane c's click focuses (under mu): an agent target's own name, the project's lead, or the
// agent of the lane that holds the task and has not landed it (a lane row of the task, as the lane table reads it). A
// name that is empty, a project with no lead and a task with no lane are refused, naming what is missing.
func (p *proj) clickAgent(cfg *config.Config, c wire.ClickFocusReq) (string, error) {
	switch c.Kind {
	case "a":
		if c.ID == "" {
			return "", errors.New("click: an agent target names no agent")
		}
		return c.ID, nil
	case "p":
		if lead := cfg.AgentName("lead", ""); lead != "" {
			return lead, nil
		}
		return "", fmt.Errorf("project %s names no lead agent", p.name)
	case "t":
		for _, row := range p.laneTable() {
			if row.Task == c.ID && !row.Landed {
				return cfg.LaneAgent(row.Lane), nil
			}
		}
		return "", fmt.Errorf("task %s holds no lane", c.ID)
	}
	return "", errors.New("unknown target kind " + c.Kind)
}
