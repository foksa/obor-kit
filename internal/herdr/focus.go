package herdr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"obor/internal/project"
)

// appFile is the file under the project's state dir that records the bundle id of the app hosting herdr's panes:
// beside terminal-kind (config.KindFile), written at obor lead's and obor serve's start (RecordApp), read by Focus.
const appFile = "terminal-app"

// AppFile is the project at root's recorded host app bundle id: <root>/.obor/state/terminal-app.
func AppFile(root string) string { return filepath.Join(project.StateDir(root), appFile) }

// RecordApp records the host app of a start inside a herdr pane in the project at root: the bundle id in env's
// __CFBundleIdentifier (TERM_PROGRAM is only a hint of the TUI, never a bundle id). Only a start with HERDR_PANE_ID
// set and non-empty, and a non-empty id, records; anything else records nothing, so the old record stays.
func RecordApp(root string, env project.Env) error {
	if env.Get("HERDR_PANE_ID") == "" {
		return nil
	}
	id := strings.TrimSpace(env.Get("__CFBundleIdentifier"))
	if id == "" {
		return nil
	}
	if err := os.MkdirAll(project.StateDir(root), 0o755); err != nil {
		return err
	}
	return project.WriteAtomic(AppFile(root), []byte(id+"\n"))
}

// recordedApp is the bundle id recorded for root ("" when none was recorded).
func recordedApp(root string) (string, error) {
	b, err := os.ReadFile(AppFile(root))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// Focused is whether herdr's server holds pane focused (session.snapshot's focused_pane_id), and the bundle id of the
// app hosting herdr recorded at the project's start ("" when none was recorded: the caller cannot tell the app is in
// front). The focused pane is the server's, one for all its clients. No herdr server is an error, never a server
// started.
func (s *Socket) Focused(ctx context.Context, pane string) (bool, string, error) {
	if s.Root == "" {
		return false, "", errors.New("herdr focused: project root is not set")
	}
	snap, err := s.Snapshot(ctx)
	if err != nil {
		return false, "", err
	}
	app, err := recordedApp(s.Root)
	if err != nil {
		return false, "", err
	}
	return pane != "" && snap.FocusedPane == pane, app, nil
}

// Focus shows pane in herdr's UI (port.PaneOps): herdr's agent.focus for the pane's agent; a pane with no agent
// (agent_not_found) is focused by its tab (tab.focus). Then the bundle id of the app hosting herdr recorded at the
// project's start ("" when none was recorded: the pane is focused, nothing raised). No herdr server is an error, never
// a server started.
func (s *Socket) Focus(ctx context.Context, pane string) (string, error) {
	if s.Root == "" {
		return "", errors.New("herdr focus: project root is not set")
	}
	if err := s.call(ctx, 0, nil, "agent.focus", map[string]any{"target": pane}); err != nil {
		var e *Error
		if !errors.As(err, &e) || e.Code != "agent_not_found" {
			return "", err
		}
		p, perr := s.paneAt(ctx, pane)
		if perr != nil || p.Tab == "" {
			return "", err
		}
		if err := s.call(ctx, 0, nil, "tab.focus", map[string]any{"tab_id": p.Tab}); err != nil {
			return "", err
		}
	}
	return recordedApp(s.Root)
}
