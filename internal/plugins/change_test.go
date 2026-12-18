package plugins_test

import (
	"testing"

	"obor/internal/plugins"
)

// SetEnabled raises the restart counter only when it turns an off plugin on, so a repaired or enabled cannot-start
// plugin starts at once.
func TestSetEnabledRaisesRestarts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		enabled   bool
		restarts  int
		wantOn    bool
		wantAgain int
	}{
		{"off to on", false, 0, true, 1},
		{"already on", true, 1, true, 1},
		{"on to off", true, 1, false, 1},
		{"already off", false, 1, false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env := envWith(t.TempDir())
			if _, err := plugins.UpdateList(env, func(l *plugins.List) error {
				l.Plugins = []plugins.Entry{{Name: "demo", Source: "/src/demo", Linked: true, Enabled: c.enabled, Restarts: c.restarts}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := plugins.SetEnabled(env, "demo", c.wantOn); err != nil {
				t.Fatalf("SetEnabled = %v", err)
			}
			l, err := plugins.LoadList(env)
			if err != nil || len(l.Plugins) != 1 {
				t.Fatalf("list = %+v, %v", l, err)
			}
			if e := l.Plugins[0]; e.Enabled != c.wantOn || e.Restarts != c.wantAgain {
				t.Errorf("entry = %+v, want enabled %v restarts %d", e, c.wantOn, c.wantAgain)
			}
		})
	}
}
