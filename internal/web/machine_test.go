package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"obor/internal/project"
)

// /api/machine counts the machine's running projects and names its stopped ones, read from the project list as
// project.Listed gives it: a stale entry (its root holds no obor config) is no project.
func TestMachineAPI(t *testing.T) {
	t.Parallel()
	const running, stopped, stale = "running", "stopped", "stale"
	for _, c := range []struct {
		name     string
		projects map[string]string // a project's name and what it is
		want     string
	}{
		{"no project", nil, `{"running":0,"stopped":[]}`},
		{"one running", map[string]string{"myapp": running}, `{"running":1,"stopped":[]}`},
		{"one stopped", map[string]string{"myapp": stopped}, `{"running":0,"stopped":["myapp"]}`},
		{"a stale entry counts as none", map[string]string{"gone": stale}, `{"running":0,"stopped":[]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			write := func(path, text string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			list := map[string]string{}
			for name, is := range c.projects {
				root := filepath.Join(home, "work", name)
				list[name] = root
				if is != stale {
					write(project.ConfigFile(root), `{"project":{"name":"`+name+`"}}`)
				}
				if is == stopped {
					write(project.StoppedFile(root), "{}")
				}
			}
			b, err := json.Marshal(list)
			if err != nil {
				t.Fatal(err)
			}
			env := project.Env(func(key string) (string, bool) { return home, key == "OBOR_STATE_HOME" })
			write(project.ProjectsFile(env), string(b))

			s := &Server{Listed: func() []project.ListedProject { return project.Listed(env) }}
			r := get(t, s.Handler(), "/api/machine")
			if r.Code != http.StatusOK {
				t.Fatalf("/api/machine: %d %s", r.Code, r.Body.String())
			}
			var got json.RawMessage
			decode(t, r, &got)
			if string(got) != c.want {
				t.Errorf("/api/machine = %s, want %s", got, c.want)
			}
		})
	}
}
