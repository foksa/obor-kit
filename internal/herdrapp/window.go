package herdrapp

import "context"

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
