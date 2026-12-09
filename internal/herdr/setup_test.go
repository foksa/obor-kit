package herdr_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
)

// ResumeHint: herdr's config.toml ($HERDR_CONFIG_PATH, else ~/.config/herdr/config.toml) counts
// only `[session] resume_agents_on_restore = false` as set (a comment after it too); a missing file, another value, the
// key in another section or a file that does not parse gives the one line to add, naming the file.
func TestResumeHint(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, body string
		set        bool
	}{
		{"no config", "", false},
		{"false under [session]", "[session]\nresume_agents_on_restore = false\n", true},
		{"false with a comment", "[ui]\nx = 1\n[session]\nresume_agents_on_restore = false # obor\n", true},
		{"true", "[session]\nresume_agents_on_restore = true\n", false},
		{"false outside [session]", "[other]\nresume_agents_on_restore = false\n", false},
		{"a later section ends [session]", "[session]\n[other]\nresume_agents_on_restore = false\n", false},
		{"does not parse", "[session]\nresume_agents_on_restore = [\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			if c.body != "" {
				if err := os.WriteFile(path, []byte(c.body), 0o644); err != nil {
					t.Fatal(err)
				}
				if got, _ := os.ReadFile(path); string(got) != c.body {
					t.Fatalf("precondition: config holds %q", got)
				}
			}
			h := &herdr.Setup{Env: func(k string) (string, bool) {
				if k == "HERDR_CONFIG_PATH" {
					return path, true
				}
				return "", false
			}}
			hint := h.ResumeHint()
			if c.set {
				if hint != "" {
					t.Fatalf("set in %s: hint %q, want none", path, hint)
				}
				return
			}
			if !strings.Contains(hint, "set resume_agents_on_restore = false under [session] in "+path) {
				t.Errorf("hint %q, want the line naming %s", hint, path)
			}
			got, err := os.ReadFile(path)
			if c.body == "" && err == nil {
				t.Errorf("herdr's config created: %q", got)
			} else if c.body != "" && (err != nil || string(got) != c.body) {
				t.Errorf("herdr's config edited: %q, %v", got, err)
			}
		})
	}
}

// ResumeHint with no HERDR_CONFIG_PATH names ~/.config/herdr/config.toml under HOME.
func TestResumeHintHomePath(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	h := &herdr.Setup{Env: func(k string) (string, bool) {
		if k == "HOME" {
			return home, true
		}
		return "", false
	}}
	want := filepath.Join(home, ".config", "herdr", "config.toml")
	if hint := h.ResumeHint(); !strings.Contains(hint, " in "+want+" ") {
		t.Errorf("hint %q, want %s", hint, want)
	}
}

// (tab ids here are x-numbered: the fake names the tabs it makes t1, t2 …)
// placeKit is a herdr with a project workspace w1 (labelled proj) and a project whose agents are pj-lead (the lead)
// and pj-l-NN (lanes): the fake, the server's requests and a Setup placing on it.
type placeKit struct {
	f   *herdrtest.Fake
	srv *herdrtest.Server
	h   *herdr.Setup
	pr  port.PlaceProject
}

func newPlaceKit(t *testing.T, f *herdrtest.Fake) *placeKit {
	t.Helper()
	f.Group("w1", "proj")
	srv := herdrtest.Serve(t, f)
	return &placeKit{f: f, srv: srv, h: &herdr.Setup{Socket: srv.Client(), Env: func(string) (string, bool) { return "", false }},
		pr: port.PlaceProject{Name: "proj", Root: "/proj", MaxPanes: 3,
			Has: func(cwd string) bool { return strings.HasPrefix(cwd, "/proj") },
			KindOf: func(l string) port.PaneKind {
				switch {
				case l == "pj-lead":
					return port.KindLead
				case strings.HasPrefix(l, "pj-l-"):
					return port.KindLane
				}
				return ""
			}}}
}

// methods are the herdr methods the placements sent, in order.
func (k *placeKit) methods() []string {
	var out []string
	for _, r := range k.srv.Requests() {
		out = append(out, r.Method)
	}
	return out
}

// Place carries out the decision's three answers as herdr calls: a refusal is an error and sends nothing that changes
// herdr; a new tab is a tab.create in the project's workspace under the name the answer gave (its progress line said),
// beside a person's pane left untouched; a tab is a pane.split of it. What the answers are is layout's table.
func TestPlaceCarriesOutTheDecision(t *testing.T) {
	t.Parallel()
	t.Run("a refusal: an error naming the tab, nothing sent that changes herdr", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", "pj-lead", "/proj")
		k := newPlaceKit(t, f)
		if n := len(k.srv.Requests()); n != 0 {
			t.Fatalf("precondition: %d requests before the placement", n)
		}
		_, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-01", In: "w1:x1", Project: k.pr})
		if err == nil || !strings.Contains(err.Error(), "w1:x1") || !strings.Contains(err.Error(), "--new-tab") {
			t.Fatalf("Place into the lead's tab = %v, want the refusal naming the tab and --new-tab", err)
		}
		if ms := k.methods(); slices.Contains(ms, "pane.split") || slices.Contains(ms, "tab.create") {
			t.Errorf("the refusal sent %q", ms)
		}
	})
	t.Run("a new tab: tab.create in the project's workspace, the person's pane untouched, the line said", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1", "w1:p2", "w1:p3")
		for _, id := range []string{"w1:p1", "w1:p2", "w1:p3"} {
			f.Shell(id, "pj-l-0"+id[len(id)-1:], "/proj-wt/L-0"+id[len(id)-1:])
		}
		f.Tab("w9:x1", 80, 24, "w9:p1") // another workspace: where a careless placement would go
		f.Shell("w9:p1", "", "/elsewhere")
		k := newPlaceKit(t, f)
		var said []string
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-04", In: "w1:x1", Project: k.pr,
			Say: func(l string) { said = append(said, l) }})
		if err != nil {
			t.Fatalf("Place into a full tab = %v", err)
		}
		p := f.Pane(pane)
		if p == nil || p.Tab == "w1:x1" || p.Workspace != "w1" || p.Cwd != "/proj-wt/L-04" || f.TabLabels[p.Tab] != "lanes" {
			t.Errorf("new pane %s = %+v (tab labelled %q), want a pane in a new lanes tab of w1, in the lane's cwd", pane, p, f.TabLabels[p.Tab])
		}
		if ms := k.methods(); slices.Contains(ms, "pane.split") || !slices.Contains(ms, "tab.create") {
			t.Errorf("requests %q, want a tab.create and no pane.split", ms)
		}
		if len(said) == 0 || !strings.Contains(said[0], "w1:x1") {
			t.Errorf("progress lines %q, want the decision's line about w1:x1 first", said)
		}
		if q := f.Pane("w9:p1"); q == nil || q.Tab != "w9:x1" || len(f.Panes) != 5 {
			t.Errorf("the other workspace's pane %+v, %d panes in all, want it untouched and one made", q, len(f.Panes))
		}
	})
	t.Run("a tab: a split of it", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", "pj-l-01", "/proj-wt/L-01")
		k := newPlaceKit(t, f)
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Tab != "w1:x1" {
			t.Fatalf("Place of a lane beside a lane = %q, %v; want a pane in w1:x1", pane, err)
		}
		if ms := k.methods(); !slices.Contains(ms, "pane.split") || slices.Contains(ms, "tab.create") {
			t.Errorf("requests %q, want a pane.split and no tab.create", ms)
		}
	})
}

// herdr's facts the decision is asked with: a pane with an unknown cwd or one outside the project blocks its tab (it
// may be another project's) though it is labelled for a lane; the lead's pane is the lead's wherever it works; a tab
// the user names with --tab is the decision's whatever its workspace, and is split only at the panes of this project;
// a tab of another workspace is not one the default placement picks.
func TestPlaceAsksWithHerdrsFacts(t *testing.T) {
	t.Parallel()
	lane := func(t *testing.T, f *herdrtest.Fake, cwd string) *placeKit {
		t.Helper()
		f.Tab("w1:x0", 80, 24, "w1:p0") // the project's workspace holds a pane of the project
		f.Shell("w1:p0", "", "/proj")
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", "pj-l-01", cwd)
		return newPlaceKit(t, f)
	}
	t.Run("a lane pane in the project: its tab takes the next lane", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		k := lane(t, f, "/proj-wt/L-01")
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Tab != "w1:x1" {
			t.Errorf("Place = %q, %v; want a pane in w1:x1", pane, err)
		}
	})
	for _, c := range []struct{ name, cwd string }{
		{"a lane pane with an unknown cwd: its tab is not taken", ""},
		{"a lane pane outside the project: its tab is not taken", "/elsewhere"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := herdrtest.New()
			k := lane(t, f, c.cwd)
			if p := f.Pane("w1:p1"); p.Label != "pj-l-01" || p.Cwd != c.cwd {
				t.Fatalf("precondition: the lane pane = %+v", p)
			}
			pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", Project: k.pr})
			if p := f.Pane(pane); err != nil || p == nil || p.Tab == "w1:x1" || p.Tab == "w1:x0" {
				t.Errorf("Place = %q (%+v), %v; want a pane in a new tab", pane, p, err)
			}
			if slices.Contains(k.methods(), "pane.split") {
				t.Errorf("requests %q, want no pane.split", k.methods())
			}
		})
	}
	t.Run("the lead's pane outside the project's cwds still keeps its tab alone", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		k := lane(t, f, "/proj-wt/L-01")
		f.Shell("w1:p1", "pj-lead", "") // the lead, its cwd unknown
		_, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", In: "w1:x1", Project: k.pr})
		if err == nil || !strings.Contains(err.Error(), "w1:x1") {
			t.Errorf("Place into the lead's tab = %v, want a refusal naming it", err)
		}
	})
	t.Run("a tab named with --tab in another workspace: honoured, split at the project's pane only", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		k := lane(t, f, "/proj-wt/L-01")
		f.Tab("w9:x1", 80, 24, "w9:p1", "w9:p2")
		f.Shell("w9:p1", "", "/elsewhere")
		f.Shell("w9:p2", "", "/proj-wt/L-03")
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", In: "w9:x1", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Tab != "w9:x1" {
			t.Fatalf("Place --tab w9:x1 = %q, %v; want a pane in w9:x1", pane, err)
		}
		for _, r := range k.srv.Requests() {
			if r.Method == "pane.split" && strings.Contains(r.String(), "w9:p1") {
				t.Errorf("another project's pane was split: %s", r)
			}
		}
	})
	t.Run("a lane tab of the workspace with fewer project panes is not picked by default", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		k := lane(t, f, "/proj-wt/L-01")
		f.Tab("w9:x1", 80, 24, "w9:p1")
		f.Shell("w9:p1", "pj-l-03", "/proj-wt/L-03")
		if ws := f.Pane("w9:p1").Workspace; ws != "w9" {
			t.Fatalf("precondition: the lane tab is in %s, want w9 (w1 holds two panes of the project, w9 one)", ws)
		}
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Workspace != "w1" || p.Tab == "w9:x1" {
			t.Errorf("Place = %q (%+v), %v; want a new tab in the project's workspace w1", pane, p, err)
		}
	})
}

// The workspace the decision is asked about is the project's: the one whose panes work in the project (most of them,
// when several do); with none, a workspace of its own made once a run, never one of another project's. An unknown cwd
// may be another project's pane, so it counts for no workspace and against none; a pane outside the project makes its
// workspace not the project's.
func TestPlaceChoosesTheProjectsWorkspace(t *testing.T) {
	t.Parallel()
	count := func(k *placeKit, method string) int {
		n := 0
		for _, m := range k.methods() {
			if m == method {
				n++
			}
		}
		return n
	}
	t.Run("no pane of the project anywhere: one workspace made, both lanes in it, none in another project's", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w5:x1", 80, 24, "w5:p1")
		f.Shell("w5:p1", "", "/elsewhere/other")
		k := newPlaceKit(t, f)
		var said []string
		say := func(l string) { said = append(said, l) }
		var ws []string
		for _, cwd := range []string{"/proj-wt/L-01", "/proj-wt/L-02"} {
			pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: cwd, Project: k.pr, Say: say})
			p := f.Pane(pane)
			if err != nil || p == nil || p.Workspace == "w5" || p.Workspace == "w1" {
				t.Fatalf("Place %s = %q (%+v), %v; want a pane in a workspace made for the project", cwd, pane, p, err)
			}
			ws = append(ws, p.Workspace)
		}
		if ws[0] != ws[1] {
			t.Errorf("the lanes are in %q, want one workspace", ws)
		}
		if n := count(k, "workspace.create"); n != 1 {
			t.Errorf("%d workspace.create calls, want 1 (the second lane finds the first's workspace)", n)
		}
		if len(said) == 0 || !strings.Contains(said[0], "workspace "+ws[0]+" created for proj") {
			t.Errorf("progress lines %q, want the workspace line first", said)
		}
		if slices.Contains(k.methods(), "pane.split") && f.Pane("w5:p1").Tab != "w5:x1" {
			t.Errorf("another project's pane moved: %+v", f.Pane("w5:p1"))
		}
	})
	t.Run("a workspace with a pane outside the project is not the project's, though it holds one of its panes", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", "pj-l-01", "/proj-wt/L-01")
		f.Tab("w1:x9", 80, 24, "w1:p9")
		f.Shell("w1:p9", "", "/elsewhere/other")
		k := newPlaceKit(t, f)
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Workspace == "w1" {
			t.Fatalf("Place = %q (%+v), %v; want a pane in a workspace of its own", pane, p, err)
		}
		if n := count(k, "workspace.create"); n != 1 || slices.Contains(k.methods(), "pane.split") {
			t.Errorf("requests %q, want a workspace.create and no pane.split", k.methods())
		}
	})
	t.Run("only panes of the project and unknown-cwd ones: that workspace, none made", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", "", "/proj")
		f.Tab("w1:x2", 80, 24, "w1:q1")
		f.Shell("w1:q1", "", "")
		f.Tab("w5:x9", 80, 24, "w5:p9")
		f.Shell("w5:p9", "", "/elsewhere/other")
		k := newPlaceKit(t, f)
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-01", In: "", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Workspace != "w1" {
			t.Fatalf("Place = %q (%+v), %v; want a pane in w1", pane, p, err)
		}
		if n := count(k, "workspace.create"); n != 0 {
			t.Errorf("%d workspace.create calls, want none", n)
		}
	})
	t.Run("several workspaces hold project panes: the one with most", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", "", "/proj-wt/L-01")
		f.Tab("wB:x2", 80, 24, "wB:p1", "wB:p2")
		f.Shell("wB:p1", "", "/proj-wt/L-01")
		f.Shell("wB:p2", "", "/proj")
		k := newPlaceKit(t, f)
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-02", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Workspace != "wB" {
			t.Errorf("Place = %q (%+v), %v; want a pane in wB (two project panes, w1 one)", pane, p, err)
		}
		if n := count(k, "workspace.create"); n != 0 {
			t.Errorf("%d workspace.create calls, want none", n)
		}
	})
}

// A workspace this run made keeps herdr's empty first tab (a bare shell in the root) beside obor's own first tab:
// after that tab lands, obor closes herdr's — only that tab, only while it still holds the one root shell (a second
// pane, an agent, or another cwd leaves it); a workspace that already existed is never touched, and a failed close
// is said once and never fails the placement.
func TestPlaceClosesAMadeWorkspacesFirstTab(t *testing.T) {
	t.Parallel()
	count := func(k *placeKit, method string) int {
		n := 0
		for _, m := range k.methods() {
			if m == method {
				n++
			}
		}
		return n
	}
	firstTabLines := func(said []string) []string {
		var out []string
		for _, l := range said {
			if strings.Contains(l, "first tab") {
				out = append(out, l)
			}
		}
		return out
	}
	t.Run("a fresh workspace: herdr's first tab closed, the new tab and its pane kept, once", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		k := newPlaceKit(t, f)
		if len(f.Panes) != 0 {
			t.Fatalf("precondition: %d panes before the placement, want none (a fresh workspace)", len(f.Panes))
		}
		var said []string
		say := func(l string) { said = append(said, l) }
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-01", Project: k.pr, Say: say})
		if err != nil {
			t.Fatalf("Place = %v", err)
		}
		if p := f.Pane(pane); p == nil || p.Workspace != "wn1" || p.Tab == "wn1:t1" {
			t.Errorf("the new pane %s = %+v, want it kept in its own new tab of wn1", pane, p)
		}
		if f.Pane("wn1:p1") != nil {
			t.Errorf("herdr's first pane wn1:p1 kept, want its tab closed")
		}
		if n := count(k, "tab.close"); n != 1 {
			t.Errorf("%d tab.close calls, want 1 (herdr's first tab)", n)
		}
		for _, r := range k.srv.Requests() {
			if r.Method == "tab.close" && !strings.Contains(r.String(), "tab_id=wn1:t1") {
				t.Errorf("tab.close sent %s, want wn1:t1", r)
			}
		}
		if got := firstTabLines(said); len(got) != 0 {
			t.Errorf("first-tab lines %q, want none (a closed first tab says nothing)", got)
		}
		// a second new tab of the run (the lead's) does not close again
		pane, err = k.h.Place(ctx, port.Placement{Kind: port.KindLead, Cwd: "/proj", Project: k.pr, Say: say})
		if err != nil {
			t.Fatalf("second Place = %v", err)
		}
		if f.Pane(pane) == nil {
			t.Errorf("the second new pane %s gone, want it kept", pane)
		}
		if n := count(k, "tab.close"); n != 1 {
			t.Errorf("%d tab.close calls after the second new tab, want still 1", n)
		}
	})
	for _, c := range []struct {
		name  string
		spoil func(*herdrtest.Fake)
		held  func(*herdrtest.Fake) bool
	}{
		{"a second pane in herdr's first tab: kept",
			func(f *herdrtest.Fake) {
				f.Shell("wn1:p2", "", "/proj", func(p *herdrtest.Pane) { p.Tab = "wn1:t1" })
			},
			func(f *herdrtest.Fake) bool { p := f.Pane("wn1:p2"); return p != nil && p.Tab == "wn1:t1" }},
		{"an agent in herdr's first tab: kept",
			func(f *herdrtest.Fake) { f.Agent("wn1:p1", "pj-l-99", "idle", "/proj") },
			func(f *herdrtest.Fake) bool {
				p := f.Pane("wn1:p1")
				return p != nil && p.Kind == "claude" && p.Tab == "wn1:t1"
			}},
		{"herdr's first pane in another cwd: kept",
			func(f *herdrtest.Fake) { f.Set("wn1:p1", func(p *herdrtest.Pane) { p.Cwd = "/elsewhere" }) },
			func(f *herdrtest.Fake) bool {
				p := f.Pane("wn1:p1")
				return p != nil && p.Cwd == "/elsewhere" && p.Tab == "wn1:t1"
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := herdrtest.New()
			k := newPlaceKit(t, f)
			spoiled := false
			k.srv.Before(func(r herdrtest.Request) {
				if r.Method == "tab.create" && !spoiled {
					spoiled = true
					c.spoil(f)
				}
			})
			pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-01", Project: k.pr})
			if err != nil {
				t.Fatalf("Place = %v", err)
			}
			if !spoiled {
				t.Fatal("precondition: the spoil never ran before the tab landed")
			}
			if !c.held(f) {
				t.Errorf("precondition: the spoiled first tab does not hold what the spoil put there")
			}
			if f.Pane("wn1:p1") == nil {
				t.Errorf("herdr's first pane gone, want the first tab kept")
			}
			if f.Pane(pane) == nil {
				t.Errorf("the new pane %s gone, want it kept", pane)
			}
			if n := count(k, "tab.close"); n != 0 {
				t.Errorf("%d tab.close calls, want none (the first tab is not herdr's empty shell)", n)
			}
		})
	}
	t.Run("a workspace that already existed: no close", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		f.Tab("w1:x1", 80, 24, "w1:p1", "w1:p2", "w1:p3")
		for _, id := range []string{"w1:p1", "w1:p2", "w1:p3"} {
			f.Shell(id, "pj-l-0"+id[len(id)-1:], "/proj-wt/L-0"+id[len(id)-1:])
		}
		k := newPlaceKit(t, f)
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-04", In: "w1:x1", Project: k.pr})
		if err != nil {
			t.Fatalf("Place = %v", err)
		}
		if p := f.Pane(pane); p == nil || p.Workspace != "w1" || p.Tab == "w1:x1" {
			t.Errorf("the new pane %s = %+v, want it in a new tab of the existing w1", pane, p)
		}
		for _, id := range []string{"w1:p1", "w1:p2", "w1:p3"} {
			if f.Pane(id) == nil {
				t.Errorf("the existing pane %s gone, want it kept", id)
			}
		}
		if n := count(k, "tab.close"); n != 0 {
			t.Errorf("%d tab.close calls, want none (obor did not make w1)", n)
		}
		if n := count(k, "workspace.create"); n != 0 {
			t.Errorf("%d workspace.create calls, want none", n)
		}
	})
	t.Run("the close failing: placement succeeds, one line said", func(t *testing.T) {
		t.Parallel()
		f := herdrtest.New()
		k := newPlaceKit(t, f)
		k.srv.Once("tab.close", herdrtest.Failure{Code: "internal_error", Message: "boom: cannot close"})
		var said []string
		say := func(l string) { said = append(said, l) }
		pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-01", Project: k.pr, Say: say})
		if err != nil {
			t.Fatalf("Place = %v, want success despite the failed close", err)
		}
		if f.Pane(pane) == nil {
			t.Errorf("the new pane %s gone, want it kept", pane)
		}
		if f.Pane("wn1:p1") == nil {
			t.Errorf("herdr's first pane gone, want it left in place after the failed close")
		}
		if got := firstTabLines(said); len(got) != 1 || !strings.Contains(got[0], "boom: cannot close") {
			t.Errorf("first-tab lines %q, want the one failure line naming the error", got)
		}
		if n := count(k, "tab.close"); n != 1 {
			t.Errorf("%d tab.close calls, want 1", n)
		}
		// a second new tab of the run neither retries nor says again
		pane, err = k.h.Place(ctx, port.Placement{Kind: port.KindLead, Cwd: "/proj", Project: k.pr, Say: say})
		if err != nil {
			t.Fatalf("second Place = %v", err)
		}
		if f.Pane(pane) == nil {
			t.Errorf("the second new pane %s gone, want it kept", pane)
		}
		if n := count(k, "tab.close"); n != 1 {
			t.Errorf("%d tab.close calls after the second new tab, want still 1", n)
		}
		if got := firstTabLines(said); len(got) != 1 {
			t.Errorf("first-tab lines %q after the second new tab, want still the one", got)
		}
	})
}

// A pane's kind is herdr's live agent name, whatever its label says: the lead relabelled "notes" still keeps its tab
// alone (--tab refused, no default placement picks it); a lead whose pane is labelled with a lane agent's name does not
// make its tab a lanes tab; a pane labelled for the lead keeps its tab the lead's, whatever agent runs there.
func TestPlaceReadsTheLiveAgentNotTheLabel(t *testing.T) {
	t.Parallel()
	live := func(label, name string) func(*herdrtest.Pane) {
		return func(p *herdrtest.Pane) { p.Label, p.Name, p.Kind, p.Status = label, name, "claude", "idle" }
	}
	// kit: a tab w1:x1 of the lead's pane (live agent name, label) and a lane pane beside it when beside; w1:x0 a shell.
	kit := func(t *testing.T, label, name string, beside bool) (*herdrtest.Fake, *placeKit) {
		t.Helper()
		f := herdrtest.New()
		f.Tab("w1:x0", 80, 24, "w1:q0")
		f.Shell("w1:q0", "", "/proj")
		f.Tab("w1:x1", 80, 24, "w1:p1")
		f.Shell("w1:p1", label, "/proj", live(label, name))
		if beside {
			f.Tab("w1:x1", 80, 24, "w1:p2")
			f.Shell("w1:p2", "pj-l-01", "/proj-wt/L-01")
		}
		if p := f.Pane("w1:p1"); p.Label != label || p.Name != name || p.Tab != "w1:x1" {
			t.Fatalf("precondition: the pane = %+v, want label %q, agent %q in w1:x1", p, label, name)
		}
		return f, newPlaceKit(t, f)
	}
	refused := func(t *testing.T, k *placeKit, tab string) {
		t.Helper()
		before := len(k.methods())
		_, err := k.h.Place(ctx, port.Placement{Kind: port.KindLane, Cwd: "/proj-wt/L-03", In: tab, Project: k.pr})
		if err == nil || !strings.Contains(err.Error(), tab) {
			t.Errorf("Place into %s = %v, want a refusal naming it", tab, err)
		}
		if ms := k.methods()[before:]; slices.Contains(ms, "pane.split") || slices.Contains(ms, "tab.create") {
			t.Errorf("the refusal sent %q", ms)
		}
	}
	newTab := func(t *testing.T, f *herdrtest.Fake, k *placeKit, kind port.PaneKind, avoid string) {
		t.Helper()
		pane, err := k.h.Place(ctx, port.Placement{Kind: kind, Cwd: "/proj-wt/L-03", Project: k.pr})
		if p := f.Pane(pane); err != nil || p == nil || p.Tab == avoid {
			t.Fatalf("Place = %q (%+v), %v; want a pane outside %s", pane, p, err, avoid)
		}
		if slices.Contains(k.methods(), "pane.split") {
			t.Errorf("requests %q, want no pane.split", k.methods())
		}
	}
	t.Run("lead labelled notes: --tab into its tab refused", func(t *testing.T) {
		t.Parallel()
		_, k := kit(t, "notes", "pj-lead", false)
		refused(t, k, "w1:x1")
	})
	t.Run("lead labelled notes, a lane pane beside it: the default placement does not pick its tab", func(t *testing.T) {
		t.Parallel()
		f, k := kit(t, "notes", "pj-lead", true)
		newTab(t, f, k, port.KindLane, "w1:x1")
	})
	t.Run("lead in a pane labelled pj-l-01: its tab is not a lanes tab", func(t *testing.T) {
		t.Parallel()
		f, k := kit(t, "pj-l-01", "pj-lead", true)
		newTab(t, f, k, port.KindLane, "w1:x1")
		refused(t, k, "w1:x1")
	})
	t.Run("a pane labelled pj-lead running a lane agent: its tab is still the lead's", func(t *testing.T) {
		t.Parallel()
		f, k := kit(t, "pj-lead", "pj-l-01", true)
		newTab(t, f, k, port.KindLane, "w1:x1")
		refused(t, k, "w1:x1")
	})
}

// A lead placed by default never splits into a tab that is there: a tab labelled lead holding a person's shell gets a
// new tab beside it, the shell untouched.
func TestPlaceLeadByDefaultTakesANewTab(t *testing.T) {
	t.Parallel()
	f := herdrtest.New()
	f.Tab("w1:x5", 80, 24, "w1:p5")
	f.Shell("w1:p5", "", "/proj") // a person's shell in the lead's tab
	f.TabLabels = map[string]string{"w1:x5": "lead"}
	k := newPlaceKit(t, f)
	if p := f.Pane("w1:p5"); p == nil || p.Tab != "w1:x5" || p.Label != "" {
		t.Fatalf("precondition: the person's shell = %+v, want an unlabelled pane in w1:x5", p)
	}
	pane, err := k.h.Place(ctx, port.Placement{Kind: port.KindLead, Cwd: "/proj", Project: k.pr})
	if err != nil {
		t.Fatalf("lead Place = %v", err)
	}
	if p := f.Pane(pane); p == nil || p.Tab == "w1:x5" {
		t.Errorf("the lead's pane %s = %+v, want it in a new tab", pane, p)
	}
	if ms := k.methods(); !slices.Contains(ms, "tab.create") || slices.Contains(ms, "pane.split") {
		t.Errorf("requests %q, want a tab.create and no pane.split", ms)
	}
	if p := f.Pane("w1:p5"); p == nil || p.Tab != "w1:x5" || p.Label != "" {
		t.Errorf("the person's shell after the placement = %+v, want it untouched in w1:x5", p)
	}
}

// CloseProject closes the labelled panes the project owns and no other: another project's pane in the same tab, a pane
// with no label and the caller's own (Ours says no) stay; with Dry nothing closes.
func TestCloseProjectClosesOnlyWhatIsOurs(t *testing.T) {
	t.Parallel()
	f := herdrtest.New()
	f.Shell("w1:a", "pj-o-01", "/pj", func(p *herdrtest.Pane) { p.Tab = "w1:t1" })
	f.Shell("w1:b", "pj-o-02", "/pj", func(p *herdrtest.Pane) { p.Tab = "w1:t1" })
	f.Shell("w1:c", "zz-o-01", "/zz", func(p *herdrtest.Pane) { p.Tab = "w1:t1" }) // another project's, same tab
	f.Shell("w1:d", "", "/pj", func(p *herdrtest.Pane) { p.Tab = "w1:t1" })        // no label
	f.Shell("w1:e", "pj-lead", "/pj", func(p *herdrtest.Pane) { p.Tab = "w1:t2" }) // the caller's own
	srv := herdrtest.ServeMem(t, f)
	srv.ClosePanes = true
	h := &herdr.Setup{Socket: srv.Client()}
	ours := func(p port.Pane) bool { return strings.HasPrefix(p.Label, "pj-") && p.ID != "w1:e" }
	ids := func() string {
		var out []string
		for _, p := range f.Panes {
			out = append(out, p.ID)
		}
		return strings.Join(out, " ")
	}

	lines, err := h.CloseProject(context.Background(), port.CloseProject{Name: "pj", Ours: ours, Dry: true})
	if err != nil || len(lines) != 2 || ids() != "w1:a w1:b w1:c w1:d w1:e" {
		t.Fatalf("dry run: %v, %v, panes %s", lines, err, ids())
	}
	lines, err = h.CloseProject(context.Background(), port.CloseProject{Name: "pj", Ours: ours})
	if err != nil || len(lines) != 2 {
		t.Fatalf("close: %v, %v", lines, err)
	}
	if got := ids(); got != "w1:c w1:d w1:e" {
		t.Errorf("panes left %q, want another project's, the unlabelled and the caller's", got)
	}
	if again, err := h.CloseProject(context.Background(), port.CloseProject{Name: "pj", Ours: ours}); err != nil || len(again) != 0 {
		t.Errorf("second run: %v, %v, want nothing", again, err)
	}
}

// TakeLead refuses a pane that runs an agent (a person's agent typed obor lead) and one this herdr does not have,
// touching nothing; a qualifying pane whose workspace already carries the project's name keeps that label.
func TestTakeLeadRefusesAnAgentsPane(t *testing.T) {
	t.Parallel()
	f := herdrtest.New()
	f.Tab("w1:tc", 80, 24, "w1:p1")
	f.Agent("w1:p1", "", "idle", "/proj")
	f.Tab("w2:tc", 80, 24, "w2:p1")
	f.Shell("w2:p1", "", "/proj")
	f.Group("w2", "proj")
	srv := herdrtest.Serve(t, f)
	h := &herdr.Setup{Socket: srv.Client(), Env: func(string) (string, bool) { return "", false }}
	pr := port.PlaceProject{Name: "proj", Root: "/proj", MaxPanes: 4,
		Has: func(cwd string) bool { return strings.HasPrefix(cwd, "/proj") }, KindOf: func(string) port.PaneKind { return "" }}
	for pane, why := range map[string]string{"w1:p1": "pane w1:p1 runs an agent (claude)", "w9:p9": "pane w9:p9 is not a live pane of this terminal"} {
		got, err := h.TakeLead(ctx, port.LeadPane{Pane: pane, Agent: "pj-lead", Project: pr})
		if err != nil || got.Taken || got.Line != why {
			t.Errorf("TakeLead(%s) = %+v, %v; want not taken: %s", pane, got, err, why)
		}
	}
	for _, r := range srv.Requests() {
		if strings.HasSuffix(r.Method, ".rename") {
			t.Errorf("a refusal sent %s", r)
		}
	}
	got, err := h.TakeLead(ctx, port.LeadPane{Pane: "w2:p1", Agent: "pj-lead", Project: pr})
	if err != nil || !got.Taken || got.Line != "pane w2:p1 labelled pj-lead, tab w2:tc labelled lead" {
		t.Errorf("TakeLead(w2:p1) = %+v, %v; want taken, no workspace rename", got, err)
	}
	if f.Pane("w2:p1").Label != "pj-lead" || f.TabLabels["w2:tc"] != "lead" {
		t.Errorf("pane %+v, tab %q: want pj-lead and lead", f.Pane("w2:p1").Label, f.TabLabels["w2:tc"])
	}
}

// TakeLead's refusals are layout.Home's: a pane sharing its tab, a workspace holding another project's pane, and a
// foreground program that is not the command offering the pane. Each touches nothing; the offering command's own
// foreground still qualifies.
func TestTakeLeadAsksLayoutHome(t *testing.T) {
	t.Parallel()
	f := herdrtest.New()
	f.Tab("w1:tc", 80, 24, "w1:p1", "w1:p2") // shares its tab
	f.Shell("w1:p1", "", "/proj")
	f.Shell("w1:p2", "", "/proj")
	f.Tab("w2:tc", 80, 24, "w2:p1") // a workspace with another project's pane
	f.Shell("w2:p1", "", "/proj")
	f.Tab("w2:t2", 80, 24, "w2:p2")
	f.Shell("w2:p2", "", "/elsewhere")
	f.Tab("w3:tc", 80, 24, "w3:p1") // a program in the foreground
	f.Shell("w3:p1", "", "/proj", func(p *herdrtest.Pane) {
		p.Foreground = 7
		p.Procs = []herdr.Process{{PID: 7, Name: "vim", Argv0: "/usr/bin/vim"}}
	})
	srv := herdrtest.Serve(t, f)
	h := &herdr.Setup{Socket: srv.Client(), Env: func(string) (string, bool) { return "", false }}
	pr := port.PlaceProject{Name: "proj", Root: "/proj", MaxPanes: 4,
		Has: func(cwd string) bool { return strings.HasPrefix(cwd, "/proj") }, KindOf: func(string) port.PaneKind { return "" }}
	for pane, why := range map[string]string{
		"w1:p1": "pane w1:p1 shares its tab with 1 other pane(s)",
		"w2:p1": "its group holds pane w2:p2 of another project (/elsewhere)",
		"w3:p1": "pane w3:p1 runs a program (vim)",
	} {
		got, err := h.TakeLead(ctx, port.LeadPane{Pane: pane, Agent: "pj-lead", Project: pr})
		if err != nil || got.Taken || got.Line != why {
			t.Errorf("TakeLead(%s) = %+v, %v; want not taken: %s", pane, got, err, why)
		}
	}
	for _, r := range srv.Requests() {
		if strings.HasSuffix(r.Method, ".rename") {
			t.Errorf("a refusal sent %s", r)
		}
	}
	got, err := h.TakeLead(ctx, port.LeadPane{Pane: "w3:p1", Agent: "pj-lead", Project: pr, Caller: 7})
	if err != nil || !got.Taken {
		t.Errorf("TakeLead(w3:p1) with the offering command in the foreground = %+v, %v; want taken", got, err)
	}
}
