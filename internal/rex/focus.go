package rex

import (
	"context"

	"obor/internal/app/port"
)

// Focus is a notification click's focus of pane (port.PaneOps): Rex's adapter has none, so the click opens obor web
// (port.Unsupported).
func (cl *Client) Focus(ctx context.Context, pane string) (string, error) {
	return "", port.FocusUnsupported("rex")
}
