package rex

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"obor/internal/project"
)

// BundleID is the bundle id of Rex's app, which holds a Rex pane's window (port.PaneOps.Focus).
const BundleID = "com.superlogical.rex"

// Focus shows pane's block in Rex's app and brings focus to the block inside the block's session
// (port.PaneOps.Focus): the app client is found (client ls), the block's session is selected in the app
// (`-C <client> do session.select session_id=<sid>`), and the block is focused (`focus <block>`). Every call passes
// --autostart=false: a click never starts a Rex server. A block that is gone leaves the session selected; a session
// that is gone is an error. A client action refused because Remote Control is off in the app is an error naming it,
// so the click's log says why obor web opens instead; Rex's settings are never changed.
func (cl *Client) Focus(ctx context.Context, pane string) (string, error) {
	// A click's calls never start a server, whatever the client's default is.
	click := *cl
	click.NoAutostart = true

	client, err := click.appClient(ctx)
	if err != nil {
		return "", err
	}
	a, err := click.find(ctx, pane)
	if err != nil {
		return "", err
	}
	if err := click.selectSession(ctx, client, a.Session); err != nil {
		return "", err
	}
	if err := click.focusBlock(ctx, pane); err != nil {
		return "", err
	}
	return BundleID, nil
}

// Focused is never focused (port.PaneOps.Focused): Rex does not expose the session its app shows, so obor cannot tell
// a block is in front. It makes no call.
func (cl *Client) Focused(context.Context, string) (bool, string, error) {
	return false, BundleID, nil
}

// clientInfo is one client of client.list as far as Focus reads it: whether it is an app, whether it is connected, and
// whether it is on this Mac (principal.kind peer: Unix socket credentials).
type clientInfo struct {
	ID   string `json:"client_id"`
	Info struct {
		Kind string `json:"kind"`
	} `json:"info"`
	Principal struct {
		Kind string `json:"kind"`
	} `json:"principal"`
	ConnectionState string `json:"connection_state"`
}

// appClient is the Rex app client a click drives: the only app client connected, or when several are connected, the
// one on this Mac. None, or several with none or more than one on this Mac, is an error.
func (cl *Client) appClient(ctx context.Context) (string, error) {
	out, err := cl.run(ctx, "client ls", nil, "client", "ls", "--json")
	if err != nil {
		return "", err
	}
	var r struct {
		Clients []clientInfo `json:"clients"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return "", &Error{Op: "client ls", Msg: "unreadable answer: " + project.FirstLine(strings.TrimSpace(string(out)))}
	}
	var apps []clientInfo
	for _, c := range r.Clients {
		if c.Info.Kind == "app" && c.ConnectionState != "lost" {
			apps = append(apps, c)
		}
	}
	switch len(apps) {
	case 0:
		return "", errorf("client ls", "no Rex app client is connected")
	case 1:
	default:
		var local []clientInfo
		for _, c := range apps {
			if c.Principal.Kind == "peer" {
				local = append(local, c)
			}
		}
		if len(local) != 1 {
			return "", errorf("client ls", "%d Rex app clients are connected and %d are on this Mac: cannot choose one",
				len(apps), len(local))
		}
		apps = local
	}
	if apps[0].ID == "" {
		return "", errorf("client ls", "the Rex app client has no client_id")
	}
	return apps[0].ID, nil
}

// selectSession runs the session.select client action in the app client: `rex -C <client> do session.select
// session_id=<sid>`. A refusal (the app's Remote Control is off) names Remote Control in the error.
func (cl *Client) selectSession(ctx context.Context, client, sid string) error {
	_, err := cl.run(ctx, "session.select", nil, "-C", client, "do", "session.select", "session_id="+sid)
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) && e.Code == "refused" {
		if strings.Contains(strings.ToLower(e.Msg), "remote control") {
			return err
		}
		msg := e.Msg
		if msg == "" {
			msg = "the app refused the action"
		}
		return &Error{Op: e.Op, Code: e.Code, Msg: "Rex Remote Control is off: " + msg}
	}
	return err
}

// focusBlock focuses the block inside its session: `rex focus <block>`. A block that is gone is not an error: the
// session is already selected, so the click shows the session without the block.
func (cl *Client) focusBlock(ctx context.Context, block string) error {
	_, err := cl.run(ctx, "focus", nil, "focus", block)
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) && e.Code == "not_found" {
		return nil
	}
	return err
}
