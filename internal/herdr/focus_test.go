package herdr_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
)

func envOf(m map[string]string) project.Env {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

// Focus sends herdr's agent.focus for the pane and answers the host app recorded for the project: none recorded is
// "" (the pane is focused, nothing raised, no error). No herdr server is an error.
func TestSocketFocus(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	f := fixture()
	srv := herdrtest.Serve(t, f)
	c := srv.Client()
	c.Root = root

	bundle, err := c.Focus(ctx, "w1:p1")
	if err != nil || bundle != "" {
		t.Fatalf("Focus with no host app recorded = %q, %v; want \"\", nil", bundle, err)
	}
	if got, want := lastParams(t, srv, "agent.focus"), `{"target":"w1:p1"}`; got != want {
		t.Errorf("agent.focus params = %s, want %s", got, want)
	}
	if n := count(srv, "agent.focus"); n != 1 {
		t.Errorf("agent.focus sent %d times, want once", n)
	}

	if err := herdr.RecordApp(root, envOf(map[string]string{
		"HERDR_PANE_ID": "w1:p1", "__CFBundleIdentifier": "so.pen.herdr-gpui", "TERM_PROGRAM": "herdr",
	})); err != nil {
		t.Fatal(err)
	}
	if bundle, err = c.Focus(ctx, "w1:p1"); err != nil || bundle != "so.pen.herdr-gpui" {
		t.Errorf("Focus with a recorded host app = %q, %v; want so.pen.herdr-gpui, nil", bundle, err)
	}
	if n := count(srv, "agent.focus"); n != 2 {
		t.Errorf("agent.focus sent %d times, want 2", n)
	}

	// A pane herdr does not hold is herdr's refusal, with no host app answered.
	if bundle, err = c.Focus(ctx, "w9:p9"); err == nil || bundle != "" {
		t.Errorf("Focus of a missing pane = %q, %v; want an error and no host app", bundle, err)
	}

	// No server: an error from agent.focus, never a server started.
	dead := &herdr.Socket{Path: filepath.Join(t.TempDir(), "herdr.sock"), Root: root}
	bundle, err = dead.Focus(ctx, "w1:p1")
	if err == nil || bundle != "" {
		t.Fatalf("Focus with no herdr server = %q, %v; want an error and no host app", bundle, err)
	}
	e := herdrErr(t, err)
	if e.Kind != herdr.Unavailable || e.Op != "agent.focus" || !port.NotRunning(err) {
		t.Errorf("Focus with no herdr server = %v, want Unavailable from agent.focus", err)
	}
}

// RecordApp records __CFBundleIdentifier in the project's state dir beside terminal-kind for a start inside a herdr
// pane (HERDR_PANE_ID set): a start without the pane variable or without a bundle id records nothing and keeps the
// old record. TERM_PROGRAM is no bundle id.
func TestRecordApp(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
		old  string
		want string // the file after; "" none
	}{
		{"a start inside Sheprd records its bundle id", map[string]string{
			"HERDR_PANE_ID": "w1:p1", "__CFBundleIdentifier": "so.pen.herdr-gpui", "TERM_PROGRAM": "herdr"}, "",
			"so.pen.herdr-gpui\n"},
		{"a start without the bundle id keeps the old one", map[string]string{"HERDR_PANE_ID": "w1:p1",
			"TERM_PROGRAM": "herdr"}, "com.mitchellh.ghostty\n", "com.mitchellh.ghostty\n"},
		{"a bundle id without a herdr pane keeps the old one", map[string]string{"__CFBundleIdentifier": "so.pen.herdr-gpui"},
			"com.mitchellh.ghostty\n", "com.mitchellh.ghostty\n"},
		{"a bundle id without a herdr pane records nothing", map[string]string{"__CFBundleIdentifier": "so.pen.herdr-gpui"},
			"", ""},
		{"TERM_PROGRAM is no bundle id", map[string]string{"HERDR_PANE_ID": "w1:p1", "TERM_PROGRAM": "ghostty"}, "", ""},
		{"a new host app replaces the old one", map[string]string{"HERDR_PANE_ID": "w1:p1",
			"__CFBundleIdentifier": "com.mitchellh.ghostty"}, "so.pen.herdr-gpui\n", "com.mitchellh.ghostty\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if c.old != "" {
				if err := herdr.RecordApp(root, envOf(map[string]string{"HERDR_PANE_ID": "w1:p1",
					"__CFBundleIdentifier": strings.TrimSpace(c.old)})); err != nil {
					t.Fatal(err)
				}
				if got, err := os.ReadFile(herdr.AppFile(root)); err != nil || string(got) != c.old {
					t.Fatalf("precondition: old record %q, %v; want %q", got, err, c.old)
				}
			}
			if err := herdr.RecordApp(root, envOf(c.env)); err != nil {
				t.Fatalf("RecordApp = %v", err)
			}
			got := ""
			b, err := os.ReadFile(herdr.AppFile(root))
			switch {
			case err == nil:
				got = string(b)
			case !os.IsNotExist(err):
				t.Fatalf("read recorded host app: %v", err)
			}
			if got != c.want {
				t.Errorf("recorded host app = %q, want %q", got, c.want)
			}
		})
	}
}
