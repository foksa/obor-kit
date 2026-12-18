package herdr

import "context"

// StartAgent is herdr's agent start as sent, with its name-taken retry (startAgent), for the external tests.
func (s *Socket) StartAgent(ctx context.Context, name, kind, pane string, say func(format string, args ...any), args ...string) (Pane, error) {
	return s.startAgent(ctx, name, kind, pane, say, args...)
}

// Read is the pane as herdr reports it now with herdr's own fields (read), for the external tests.
func (s *Socket) Read(ctx context.Context, id string) (Pane, error) { return s.read(ctx, id) }

// Ready is ready, ServerArgs serverArgs and ScrubEnv scrub, for the external tests.
func (s *Server) Ready(ctx context.Context, path string) error { return s.ready(ctx, path) }

func ServerArgs(home, path string) ([]string, error) { return serverArgs(home, path) }

func ScrubEnv(environ []string) []string { return scrub(environ) }
