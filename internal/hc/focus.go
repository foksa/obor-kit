package hc

import (
	"context"

	"obor/internal/app/port"
)

// Focus is a notification click's focus of pane (port.PaneOps): hc's adapter has none, so the click opens obor web
// (port.Unsupported).
func (cl *Client) Focus(ctx context.Context, pane string) (string, error) {
	return "", port.FocusUnsupported("hc")
}
