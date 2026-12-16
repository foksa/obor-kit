package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/app"
	"obor/internal/project"
	"obor/internal/testkit"
)

// A stopped project keeps its entry in the machine's list (obor stop leaves it) and stays out of what the list's
// readers show, as before: obor projects does not list it, obor send <its name> does not find it, obor events --all
// does not follow it. Precondition: the entry is in the file.
func TestStoppedProjectNotListedOrFound(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	q := testkit.NewPlain(t)
	q.Config(testkit.Set("project.name", "other"), testkit.Set("project.agent_prefix", "ot"))
	home := t.TempDir()
	penv := p.Env("OBOR_STATE_HOME=" + home)
	for _, root := range []string{p.Root, q.Root} {
		if _, err := project.Register(root, penv); err != nil {
			t.Fatal(err)
		}
	}
	if err := project.WriteStopMarker(q.Root, project.StopMarker{Why: "test"}); err != nil {
		t.Fatal(err)
	}
	if ls := project.Listed(penv); len(ls) != 2 || ls[0].Name != "other" || !ls[0].Stopped {
		t.Fatalf("precondition: the list %+v, want other kept and stopped", ls)
	}
	env := []string{"OBOR_STATE_HOME=" + home, "OBOR_ROLE=lead", "OBOR_AGENT=pj-lead"}
	if rc, stdout, _ := run(t, p.Root, env, "projects"); rc != 0 || stdout != "proj "+p.Root+" serve down\n" {
		t.Errorf("obor projects: exit %d, %q; want proj alone", rc, stdout)
	}
	if rc, stdout, _ := run(t, p.Root, env, "send", "other", "x"); rc != 1 ||
		stdout != "FAIL no obor project named other (known: proj)\n" {
		t.Errorf("obor send other: exit %d, %q; want the stopped project unknown", rc, stdout)
	}
	rc, stdout, stderr := run(t, p.Root, env, "events", "--all")
	if strings.Contains(stdout, "other") || !strings.Contains(stdout, "proj") {
		t.Errorf("obor events --all: exit %d, %q (stderr %q); want proj's feed alone", rc, stdout, stderr)
	}
}

// obor projects lists the projects this machine knows by name, by name: "<name> <root> serve <up|down>", a
// stale entry left out (its root now holds another project); serve is up while the project's serve holds its lock.
func TestProjectsListsKnownProjects(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	q := testkit.NewPlain(t)
	q.Config(testkit.Set("project.name", "other"), testkit.Set("project.agent_prefix", "ot"))
	r := testkit.NewPlain(t)
	r.Config(testkit.Set("project.name", "gone"), testkit.Set("project.agent_prefix", "gn"))
	home := t.TempDir()
	env := []string{"OBOR_STATE_HOME=" + home}
	penv := p.Env("OBOR_STATE_HOME=" + home)

	if rc, stdout, _ := run(t, p.Root, env, "projects"); rc != 0 ||
		stdout != "no obor projects known yet (obor serve and obor init register one)\n" {
		t.Fatalf("no project registered: exit %d, %q", rc, stdout)
	}
	if rc, stdout, _ := run(t, p.Root, env, "projects", "--names"); rc != 0 || stdout != "" {
		t.Errorf("obor projects --names with no projects: exit %d, %q; want no lines", rc, stdout)
	}
	for _, root := range []string{p.Root, q.Root, r.Root} {
		if _, err := project.Register(root, penv); err != nil {
			t.Fatal(err)
		}
	}
	r.Config(testkit.Set("project.name", "another")) // the root is there, its project is not the "gone" the list names
	if rc, stdout, _ := run(t, p.Root, env, "projects", "extra"); rc != 1 ||
		stdout != "FAIL usage: obor projects [--names]\n" {
		t.Errorf("obor projects with an argument: exit %d, %q", rc, stdout)
	}

	// other's serve holds its lock; none runs for proj.
	lock := project.NewLock(app.FlockFile(q.Root))
	held, err := lock.Try()
	if err != nil || !held {
		t.Fatalf("precondition: holding other's serve lock: held %v, %v", held, err)
	}
	defer lock.Unlock()
	want := "other " + q.Root + " serve up\nproj " + p.Root + " serve down\n"
	if rc, stdout, _ := run(t, p.Root, env, "projects"); rc != 0 || stdout != want {
		t.Errorf("obor projects: exit %d\n%q\nwant %q", rc, stdout, want)
	}
	if rc, stdout, _ := run(t, p.Root, env, "projects", "--names"); rc != 0 || stdout != "other\nproj\n" {
		t.Errorf("obor projects --names: exit %d, %q; want other and proj", rc, stdout)
	}
}

// obor projects --names prints a project whose name and path have spaces as one line: its name alone.
func TestProjectsNamesWithSpaces(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	home := t.TempDir()
	env := []string{"OBOR_STATE_HOME=" + home}
	penv := p.Env("OBOR_STATE_HOME=" + home)
	root := filepath.Join(t.TempDir(), "sony project dir")
	if err := os.MkdirAll(filepath.Join(root, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(project.ConfigFile(root), []byte(`{"project":{"name":"sony video converter"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := project.Register(root, penv); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(project.ProjectsFile(penv))
	if err != nil || !strings.Contains(string(raw), "sony video converter") {
		t.Fatalf("precondition: registered project list %q, %v", raw, err)
	}
	if rc, stdout, _ := run(t, p.Root, env, "projects", "--names"); rc != 0 || stdout != "sony video converter\n" {
		t.Errorf("obor projects --names: exit %d, %q; want the spaced name on one line", rc, stdout)
	}
}
