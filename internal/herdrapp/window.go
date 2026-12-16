package herdrapp

import (
	"context"
	"encoding/json"
)

// Status asks whether a window answers (`herdr-app status`): nil when it does, a port.NotRunning error when no window
// is open.
func (c *Client) Status(ctx context.Context) error {
	if err := c.check(ctx); err != nil {
		return err
	}
	r, err := c.call(ctx, "status", "status")
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return failure("status", r)
	}
	return nil
}

// FocusedTerminal is the hc terminal address of the pane the window has focused: `herdr-app status`'s focused_pane,
// found among `herdr-app ls`' terminals ("" when status names no pane or ls lists no terminal for it). No window is a
// port.NotRunning error; an answer it cannot read is an error.
func (c *Client) FocusedTerminal(ctx context.Context) (string, error) {
	if err := c.check(ctx); err != nil {
		return "", err
	}
	var st struct {
		FocusedPane string `json:"focused_pane"`
	}
	if err := c.read(ctx, "status", &st); err != nil {
		return "", err
	}
	if st.FocusedPane == "" {
		return "", nil
	}
	var list struct {
		Spaces []struct {
			Tabs []struct {
				Terminals []struct {
					Terminal string `json:"terminal"`
					Pane     string `json:"pane"`
				} `json:"terminals"`
			} `json:"tabs"`
		} `json:"spaces"`
	}
	if err := c.read(ctx, "ls", &list); err != nil {
		return "", err
	}
	for _, s := range list.Spaces {
		for _, t := range s.Tabs {
			for _, term := range t.Terminals {
				if term.Pane == st.FocusedPane {
					return term.Terminal, nil
				}
			}
		}
	}
	return "", nil
}

// read runs the CLI's verb and decodes its JSON answer into v: a nonzero exit or an answer it cannot decode is an
// error.
func (c *Client) read(ctx context.Context, verb string, v any) error {
	r, err := c.call(ctx, verb, verb)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return failure(verb, r)
	}
	if err := json.Unmarshal([]byte(r.Stdout), v); err != nil {
		msg := line(r.Stdout)
		if msg == "" {
			msg = line(r.Stderr)
		}
		return &Error{Op: verb, Msg: "unreadable answer: " + msg}
	}
	return nil
}

// Open opens or raises the window with bare `herdr-app`. It returns once the CLI has asked; the window may still be
// starting, and Status answers when it is up.
func (c *Client) Open(ctx context.Context) error {
	if err := c.check(ctx); err != nil {
		return err
	}
	r, err := c.call(ctx, "open")
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return failure("open", r)
	}
	return nil
}

// AgentFocus shows the hc terminal address in the window (`agent.focus` with its address).
func (c *Client) AgentFocus(ctx context.Context, terminal string) error {
	if terminal == "" {
		return &Error{Op: "agent.focus", Msg: "agent.focus needs a terminal address"}
	}
	if err := c.check(ctx); err != nil {
		return err
	}
	_, err := c.do(ctx, "agent.focus", map[string]any{"terminal": terminal})
	return err
}
