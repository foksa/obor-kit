package main

import (
	"bytes"
	"testing"

	"obor/internal/config"
	"obor/internal/herdr"
	"obor/internal/testkit"
)

// obor lead's start records the host app bundle id from __CFBundleIdentifier in the project's state dir beside
// terminal-kind when it runs inside a herdr pane (HERDR_PANE_ID set): a start without the bundle id, or with it but
// without a herdr pane, keeps the old record.
func TestLeadRecordsHostApp(t *testing.T) {
	t.Parallel()
	x := newLeadFx(t)
	x.f.Agent("w1:p1", "pj-lead", "working", x.p.Root).Label = "pj-lead"
	if x.p.Exists(herdr.AppFile(x.p.Root)) {
		t.Fatal("precondition: no host app recorded yet")
	}
	x.env = []string{"HERDR_PANE_ID=w1:p1", "__CFBundleIdentifier=so.pen.herdr-gpui", "TERM_PROGRAM=herdr"}
	if out, rc := x.run(t); rc != 0 {
		t.Fatalf("obor lead: exit %d\n%s", rc, out)
	}
	if got := x.p.Read(herdr.AppFile(x.p.Root)); got != "so.pen.herdr-gpui\n" {
		t.Errorf("host app recorded = %q, want so.pen.herdr-gpui", got)
	}
	x.env = []string{"HERDR_PANE_ID=w1:p1", "TERM_PROGRAM=herdr"}
	if out, rc := x.run(t); rc != 0 {
		t.Fatalf("obor lead without the bundle id: exit %d\n%s", rc, out)
	}
	if got := x.p.Read(herdr.AppFile(x.p.Root)); got != "so.pen.herdr-gpui\n" {
		t.Errorf("host app after a start without the bundle id = %q, want the old so.pen.herdr-gpui", got)
	}
	// Overwrite first so a wrong write shows.
	x.p.Write(herdr.AppFile(x.p.Root), "com.mitchellh.ghostty\n")
	x.env = []string{"__CFBundleIdentifier=so.pen.herdr-gpui", "TERM_PROGRAM=herdr"}
	if out, rc := x.run(t); rc != 0 {
		t.Fatalf("obor lead outside a herdr pane: exit %d\n%s", rc, out)
	}
	if got := x.p.Read(herdr.AppFile(x.p.Root)); got != "com.mitchellh.ghostty\n" {
		t.Errorf("host app after a start outside a herdr pane = %q, want the old com.mitchellh.ghostty", got)
	}
}

// Only herdr's terminal kind records a host app: a project on another terminal records none, and the herdr adapter
// built for a project carries its root (where Focus reads the record).
func TestRecordHostAppOnHerdrOnly(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	p.Write(".obor/state/terminal-kind", "hc\n")
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := p.Env("HERDR_PANE_ID=w1:p1", "__CFBundleIdentifier=so.pen.herdr-gpui")
	recordHostApp(cfg, env, &out)
	if out.Len() != 0 || p.Exists(herdr.AppFile(p.Root)) {
		t.Errorf("an hc project recorded a host app: output %q, exists %t", out.String(), p.Exists(herdr.AppFile(p.Root)))
	}

	p.Write(".obor/state/terminal-kind", "herdr\n")
	if cfg, err = config.Load(p.Root); err != nil {
		t.Fatal(err)
	}
	recordHostApp(cfg, env, &out)
	if got := p.Read(herdr.AppFile(p.Root)); got != "so.pen.herdr-gpui\n" {
		t.Errorf("host app recorded = %q, want so.pen.herdr-gpui", got)
	}
	term, err := terminal(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	if s := term.Panes.(herdr.Panes).S; s.Root != p.Root {
		t.Errorf("herdr socket root = %q, want the project root %q", s.Root, p.Root)
	}
}
