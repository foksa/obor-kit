package project

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"obor/internal/config"
)

// configAt puts a minimal obor config naming name at root.
func configAt(t *testing.T, root, name string) {
	t.Helper()
	configBytesAt(t, root, `{"version":2,"project":{"name":"`+name+`"}}`+"\n")
}

// configBytesAt puts config, an obor config's bytes as they are, at root.
func configBytesAt(t *testing.T, root, config string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".obor", "config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
}

// stateEnv is the environment of a machine's state home under t's temp dir.
func stateEnv(t *testing.T) Env {
	t.Helper()
	home := filepath.Join(t.TempDir(), "state")
	return func(key string) (string, bool) {
		if key == "OBOR_STATE_HOME" {
			return home, true
		}
		return "", false
	}
}

// the machine's list of obor projects by name: obor serve and obor init register a project under its config
// name, and obor send's names (Projects, RootOf) read it back from <state home>/projects.json.
func TestProjectsByName(t *testing.T) {
	t.Parallel()
	env := stateEnv(t)
	if got := Projects(env); len(got) != 0 {
		t.Fatalf("precondition: %+v known", got)
	}
	dir := t.TempDir()
	axis, kit := filepath.Join(dir, "axis-alies"), filepath.Join(dir, "obor-kit")
	configAt(t, axis, "axis-alies")
	configBytesAt(t, kit, `{"version":2,"project":{"agent_prefix":"so"},"name":"loose"}`+"\n") // a name outside project is none
	if _, err := Register(axis, env); err != nil {
		t.Fatal(err)
	}
	if root, ok := RootOf("axis-alies", env); !ok || root != Physical(axis) {
		t.Errorf("RootOf(axis-alies) = %q, %v; want %q", root, ok, Physical(axis))
	}
	if _, ok := RootOf("nobody", env); ok {
		t.Error("RootOf(nobody) is known")
	}
	if _, err := Register(kit, env); err != nil { // no name in the config: the directory's base name
		t.Fatal(err)
	}
	got := Projects(env)
	if len(got) != 2 || got[0] != (Project{"axis-alies", Physical(axis)}) || got[1] != (Project{"obor-kit", Physical(kit)}) {
		t.Errorf("Projects = %+v; want both, by name", got)
	}
	if changed, err := Register(axis, env); err != nil || changed {
		t.Errorf("a second register of axis-alies: changed %v, %v; want the list as it was", changed, err)
	}
	b, err := os.ReadFile(ProjectsFile(env))
	if err != nil {
		t.Fatal(err)
	}
	var list map[string]string
	if err := json.Unmarshal(b, &list); err != nil || len(list) != 2 || list["axis-alies"] != Physical(axis) {
		t.Errorf("the file %q: %v; want {\"<name>\": \"<root>\"}", b, err)
	}
}

// the list keeps a project whose config this binary cannot load (a newer shape, a broken key): a read leaves its
// entry out only when its root has no .obor/config.json, or its config names another project. Those stale entries stay
// in the file; a register of another project never drops one.
func TestProjectsKeepsWhatItsEntriesName(t *testing.T) {
	t.Parallel()
	env := stateEnv(t)
	dir := t.TempDir()
	old, broken, moved, renamed, gone, kit := filepath.Join(dir, "axis-alies"), filepath.Join(dir, "obor-kit"),
		filepath.Join(dir, "moved"), filepath.Join(dir, "renamed"), filepath.Join(dir, "gone"), filepath.Join(dir, "kit")
	// A key of a type the config does not take: this binary refuses it at the load, and its project.name still counts.
	configBytesAt(t, old, `{"project":{"name":"axis-alies"},"lanes":1}`+"\n")
	configBytesAt(t, broken, `{"name": "obor-kit",`+"\n")
	configAt(t, moved, "moved")
	configAt(t, renamed, "renamed")
	configAt(t, gone, "gone")
	configAt(t, kit, "kit")
	if _, err := config.Load(old); err == nil {
		t.Fatal("precondition: the unloadable config loads")
	}
	if _, err := config.Load(broken); err == nil {
		t.Fatal("precondition: the unparsable config loads")
	}
	for _, root := range []string{old, broken, moved, renamed, gone} {
		if _, err := Register(root, env); err != nil {
			t.Fatalf("register %s: %v", root, err)
		}
	}
	movedRoot := Physical(moved) // before the rename: Physical of a gone path does not resolve its symlinks
	if err := os.Rename(moved, moved+"-elsewhere"); err != nil {
		t.Fatal(err)
	}
	configAt(t, renamed, "another-name") // the directory is there, its project is not the one the list names
	if err := os.Remove(filepath.Join(gone, ".obor", "config.json")); err != nil {
		t.Fatal(err)
	}

	if root, ok := RootOf("axis-alies", env); !ok || root != Physical(old) {
		t.Errorf("RootOf(axis-alies) = %q, %v; want %q (the old-shape config keeps the entry)", root, ok, Physical(old))
	}
	want := []Project{{"axis-alies", Physical(old)}, {"obor-kit", Physical(broken)}}
	if got := Projects(env); !slices.Equal(got, want) {
		t.Errorf("Projects = %+v; want the two unloadable configs under their own names", got)
	}
	for _, name := range []string{"moved", "renamed", "gone"} {
		if _, ok := RootOf(name, env); ok {
			t.Errorf("%s: known; want the stale entry skipped", name)
		}
	}

	if _, err := Register(kit, env); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(ProjectsFile(env))
	if err != nil {
		t.Fatal(err)
	}
	var list map[string]string
	kept := map[string]string{"axis-alies": Physical(old), "obor-kit": Physical(broken), "kit": Physical(kit),
		"moved": movedRoot, "renamed": Physical(renamed), "gone": Physical(gone)}
	if err := json.Unmarshal(b, &list); err != nil || !maps.Equal(list, kept) {
		t.Errorf("the file after a write %q: %v; want %v (every entry kept, stale or not)", b, err, kept)
	}
}

// two registers at once (two serves starting) both end up in the list: the read-modify-write holds
// projects.lock.
func TestProjectsRegisterAtOnce(t *testing.T) {
	t.Parallel()
	env := stateEnv(t)
	dir := t.TempDir()
	var roots []string
	for _, name := range []string{"a", "b", "c", "d"} {
		root := filepath.Join(dir, name)
		configAt(t, root, name)
		roots = append(roots, root)
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(roots))
	for _, root := range roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := Register(root, env)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got, want := Projects(env), []Project{{"a", Physical(roots[0])}, {"b", Physical(roots[1])},
		{"c", Physical(roots[2])}, {"d", Physical(roots[3])}}; len(got) != len(want) {
		t.Fatalf("Projects = %+v; want all four registers", got)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("Projects[%d] = %+v; want %+v", i, got[i], want[i])
			}
		}
	}
}

// A stopped project keeps its entry (obor stop leaves it): Projects and RootOf leave it out (obor projects, obor
// send, obor events --all), a starting one (obor start's marker moved aside) is running and listed; Listed has all
// three, the stopped one marked.
func TestProjectsLeavesOutStopped(t *testing.T) {
	t.Parallel()
	env := stateEnv(t)
	dir := t.TempDir()
	run, stop, start := filepath.Join(dir, "run"), filepath.Join(dir, "stop"), filepath.Join(dir, "start")
	for _, root := range []string{run, stop, start} {
		configAt(t, root, filepath.Base(root))
		if _, err := Register(root, env); err != nil {
			t.Fatal(err)
		}
	}
	for _, root := range []string{stop, start} {
		if err := WriteStopMarker(root, StopMarker{Why: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, moved, _, err := BeginStart(start); err != nil || !moved {
		t.Fatalf("precondition: start's marker moved %v, %v", moved, err)
	}
	if !Stopped(stop) || Stopped(start) {
		t.Fatalf("precondition: stopped %v (stop), %v (start)", Stopped(stop), Stopped(start))
	}
	want := []Project{{"run", Physical(run)}, {"start", Physical(start)}}
	if got := Projects(env); !slices.Equal(got, want) {
		t.Errorf("Projects = %+v; want %+v (the stopped one left out, the starting one kept)", got, want)
	}
	if _, ok := RootOf("stop", env); ok {
		t.Error("RootOf(stop) found the stopped project")
	}
	if root, ok := RootOf("start", env); !ok || root != Physical(start) {
		t.Errorf("RootOf(start) = %q, %v; want the starting project", root, ok)
	}
	wantAll := []ListedProject{{Project{"run", Physical(run)}, false}, {Project{"start", Physical(start)}, false},
		{Project{"stop", Physical(stop)}, true}}
	if got := Listed(env); !slices.Equal(got, wantAll) {
		t.Errorf("Listed = %+v; want %+v (all three, the stopped one marked)", got, wantAll)
	}
}
