package herdr

import (
	"context"

	"obor/internal/app/port"
)

// Focus is a notification click's focus of pane (port.PaneOps): herdr's adapter has none, so the click opens obor web
// (port.Unsupported).
func (s *Socket) Focus(ctx context.Context, pane string) (string, error) {
	return "", port.FocusUnsupported("herdr")
}
