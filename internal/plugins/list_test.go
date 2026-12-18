package plugins_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"obor/internal/config"
	"obor/internal/plugins"
)

// TestListFile covers the list's writers and readers: a missing file, a round trip with a version written in,
// and an empty list.
func TestListFile(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	env := envWith(state)
	if l, rev, err := plugins.ReadList(env); err != nil || rev != plugins.AbsentRev || len(l.Plugins) != 0 {
		t.Fatalf("ReadList(no file) = %+v, %q, %v", l, rev, err)
	}
	gitCommit := strings.Repeat("a", 40)
	want := plugins.List{Plugins: []plugins.Entry{
		{Name: "local-one", Source: "/src/local-one", Linked: true, Enabled: true},
		{Name: "git-one", Source: "owner/repo", Ref: "main", Commit: gitCommit, Enabled: false, Restarts: 2},
	}}
	rev, err := plugins.UpdateList(env, func(l *plugins.List) error { *l = want; return nil })
	if err != nil {
		t.Fatalf("UpdateList: %v", err)
	}
	path, _ := plugins.ListPath(env)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rev != config.Rev(b) {
		t.Errorf("UpdateList rev %q, want the file's %q", rev, config.Rev(b))
	}
	var doc struct {
		Version *int            `json:"version"`
		Plugins []plugins.Entry `json:"plugins"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version == nil || *doc.Version != 1 {
		t.Errorf("saved version %v, want 1 written in", doc.Version)
	}
	got, readRev, err := plugins.ReadList(env)
	if err != nil || readRev != rev {
		t.Fatalf("ReadList = %+v, %q, %v", got, readRev, err)
	}
	if len(got.Plugins) != 2 || got.Plugins[0] != want.Plugins[0] || got.Plugins[1] != want.Plugins[1] {
		t.Errorf("ReadList = %+v, want %+v", got.Plugins, want.Plugins)
	}
	// A missing file read as an empty list is written back as one.
	emptyState := t.TempDir()
	emptyEnv := envWith(emptyState)
	rev2, err := plugins.UpdateList(emptyEnv, func(*plugins.List) error { return nil })
	if err != nil {
		t.Fatalf("UpdateList(empty): %v", err)
	}
	emptyPath, _ := plugins.ListPath(emptyEnv)
	if got, err := plugins.LoadList(emptyEnv); err != nil || got.Plugins == nil || len(got.Plugins) != 0 || rev2 != config.Rev([]byte(mustRead(t, emptyPath))) {
		t.Errorf("empty list round trip = %+v, %v, rev %q", got, err, rev2)
	}
}

// TestListValidation checks the list's entry refusals and that a refused list writes no file.
func TestListValidation(t *testing.T) {
	t.Parallel()
	commit := strings.Repeat("a", 40)
	for _, c := range []struct {
		name    string
		list    plugins.List
		wantErr string
	}{
		{"invalid name", plugins.List{Plugins: []plugins.Entry{{Name: "../x", Source: "/s", Linked: true}}}, "name \"../x\" is invalid"},
		{"duplicate name", plugins.List{Plugins: []plugins.Entry{
			{Name: "a", Source: "/s", Linked: true}, {Name: "a", Source: "/t", Linked: true},
		}}, "duplicate plugin \"a\""},
		{"missing source", plugins.List{Plugins: []plugins.Entry{{Name: "a", Linked: true}}}, "source: required"},
		{"linked with a commit", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "/s", Linked: true, Commit: commit}}}, "linked plugin has no ref or commit"},
		{"git without a commit", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "owner/repo"}}}, "commit"},
		{"git with a short commit", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "owner/repo", Commit: "abc1234"}}}, "commit"},
		{"git with a non-hex commit", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "owner/repo", Commit: strings.Repeat("z", 40)}}}, "commit"},
		{"git with an escaping path", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "owner/repo", Commit: commit, Path: "../out"}}}, "path"},
		{"git with an absolute path", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "owner/repo", Commit: commit, Path: "/abs"}}}, "path"},
		{"git with a control character in its path", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "owner/repo", Commit: commit, Path: "a\nb"}}}, "path"},
		{"data kept with no removal", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "/s", Linked: true, KeepData: true}}}, "keep_data"},
		{"linked with a path", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "/s", Linked: true, Path: "sub"}}}, "linked plugin has no path"},
		{"linked relative source", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "s", Linked: true}}}, "absolute path"},
		{"negative restarts", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "/s", Linked: true, Restarts: -1}}}, "restarts -1 is negative"},
		{"source over-long", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: strings.Repeat("s", 2049), Linked: true}}}, "source: too long"},
		{"ref over-long", plugins.List{Plugins: []plugins.Entry{{Name: "a", Source: "o/r", Commit: commit, Ref: strings.Repeat("r", 257)}}}, "ref: too long"},
		{"version 2", plugins.List{Version: intPtr(2)}, "version 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			env := envWith(state)
			_, err := plugins.UpdateList(env, func(l *plugins.List) error { *l = c.list; return nil })
			if !errors.Is(err, plugins.ErrInvalid) || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("UpdateList error %v, want ErrInvalid containing %q", err, c.wantErr)
			}
			path, _ := plugins.ListPath(env)
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a refused save wrote %s (%v)", path, err)
			}
		})
	}
}

func intPtr(v int) *int { return &v }

// TestListReadErrors checks a malformed or unknown-shaped list file is refused.
func TestListReadErrors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file, wantErr string
	}{
		{"bad JSON", `{"plugins":`, "not a JSON object"},
		{"not an object", `[]`, "not a JSON object"},
		{"unknown field", `{"version":1,"plugins":[{"name":"a","source":"/s","linked":true,"bogus":1}]}`, "unknown field"},
		{"bad entry", `{"version":1,"plugins":[{"name":"A","source":"/s","linked":true}]}`, "invalid"},
		{"version 2", `{"version":2,"plugins":[]}`, "version 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			env := envWith(state)
			path, _ := plugins.ListPath(env)
			if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := plugins.ReadList(env); err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("ReadList error %v, want one containing %q", err, c.wantErr)
			}
		})
	}
}

// TestTwoWritersOnList checks two concurrent updates both land: neither loses the other's change.
func TestTwoWritersOnList(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	env := envWith(state)
	listed(t, env, "base")
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i, name := range []string{"one", "two"} {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			<-start
			_, errs[i] = plugins.UpdateList(env, func(l *plugins.List) error {
				l.Plugins = append(l.Plugins, plugins.Entry{Name: name, Source: "/src/" + name, Linked: true, Enabled: true})
				return nil
			})
		}(i, name)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("writer %d: %v", i, err)
		}
	}
	got, err := plugins.LoadList(env)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	for _, e := range got.Plugins {
		names[e.Name]++
	}
	for _, name := range []string{"base", "one", "two"} {
		if names[name] != 1 {
			t.Errorf("list has %q %d times (%v), want once", name, names[name], names)
		}
	}
}
