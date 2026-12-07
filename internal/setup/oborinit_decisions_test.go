// obor init's decisions, on a fake git (newFakeGitInitFx): the steps it reports, the config it writes, the lanes it adds,
// the panes it places, the commit it makes or refuses. What git itself ends up holding (a real init commit, real
// lane worktrees) is oborinit_integration_test.go's.

package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/testkit"
)

// obor init writes setup.confirmed: false when the config has no such key, and a rerun keeps the owner's true; a config
// without the key (written before the table) gets false again: nothing there says the owner saw the table.
func TestOborInitRecordsTheSetupAnswer(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, true)
	out := x.init(t)
	cfg, err := config.Load(x.Root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Data.Agents.Confirmed == nil || *cfg.Data.Agents.Confirmed {
		t.Fatalf("a new project's setup.confirmed = %v, want false", cfg.Data.Agents.Confirmed)
	}
	if stateOf(out, "setup") != "done" || !strings.Contains(summary(out, "setup"), "the lead asks the owner") {
		t.Errorf("setup step %q", summary(out, "setup"))
	}
	// The owner answers at the first session: a rerun keeps that answer.
	doc, err := config.EditJSON([]byte(x.Read(".obor/config.json")), []string{"agents", "confirmed"}, true)
	if err != nil {
		t.Fatal(err)
	}
	x.Write(".obor/config.json", string(doc))
	out = x.init(t)
	if cfg, err = config.Load(x.Root); err != nil {
		t.Fatal(err)
	}
	if cfg.Data.Agents.Confirmed == nil || !*cfg.Data.Agents.Confirmed {
		t.Errorf("a rerun changed setup.confirmed to %v, want the owner's true", cfg.Data.Agents.Confirmed)
	}
	if stateOf(out, "setup") != "already" || !strings.HasSuffix(summary(out, "setup"), "confirmed by the owner") {
		t.Errorf("setup step after the answer: %q", summary(out, "setup"))
	}
	// The key gone (a config written before the table): false again.
	x.editConfig(t, []string{"agents", "confirmed"}, nil)
	out = x.init(t)
	if cfg, err = config.Load(x.Root); err != nil {
		t.Fatal(err)
	}
	if cfg.Data.Agents.Confirmed == nil || *cfg.Data.Agents.Confirmed {
		t.Errorf("setup.confirmed = %v, want false (init restores it when the key is absent)", cfg.Data.Agents.Confirmed)
	}
	if stateOf(out, "setup") != "done" {
		t.Errorf("setup step without the key %q", summary(out, "setup"))
	}
}

// One fixture, a table of init's decisions. The first row is the whole project set up by one run: config (name, prefix,
// the starter models of the kinds on PATH, difficulty, the lead's model), L-01 opus and L-02 sonnet with worktrees, the
// integrator opus and (codex on PATH) the example's Codex reviewer, the plugin installed from the kit's marketplace,
// four labelled panes and no agent, serve installed; the summary says each step done and ends with the lead line. The
// other rows change the project before its first init (before, args, no codex) or rerun init after a user's edit
// (then).
func TestOborInitSetsUpTheProject(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		noCodex bool                                      // no codex on PATH
		before  func(x *initFx)                           // the project before its first init
		args    []string                                  // the first init's
		then    func(t *testing.T, x *initFx, out string) // out: the first init's output
	}{
		{name: "a new project", then: func(t *testing.T, x *initFx, out string) {
			if !strings.HasSuffix(out, "OK init proj (prefix proj): the lead starts in its own lead tab\n") {
				t.Errorf("no OK line in\n%s", out)
			}
			cfg, err := config.Load(x.Root)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Data.Project.Name != "proj" || cfg.Data.Project.AgentPrefix != "proj" {
				t.Errorf("name %q prefix %q", cfg.Data.Project.Name, cfg.Data.Project.AgentPrefix)
			}
			if cfg.LaneCount() != 2 {
				t.Errorf("lanes = %d, want 2", cfg.LaneCount())
			}
			// init writes config shape 2: no lane types, a lanes count, roles as model refs.
			doc := x.Read(".obor/config.json")
			if strings.Contains(doc, "lane_types") || !strings.Contains(doc, `"version": 2`) ||
				!regexp.MustCompile(`(?m)^    "count": 2,?$`).MatchString(doc) ||
				!regexp.MustCompile(`"integrator": "opus"`).MatchString(doc) || !strings.Contains(doc, `"lead": "opus:high"`) {
				t.Errorf("config.json is not the new shape:\n%s", doc)
			}
			// a kit kind needs no plugin line: obor answers it in process
			if strings.Contains(doc, `"plugin"`) || strings.Contains(doc, "obor-kind-") {
				t.Errorf("config.json names a kit kind's plugin:\n%s", doc)
			}
			for _, lane := range []string{"L-01", "L-02"} {
				if _, err := os.Stat(filepath.Join(cfg.LanesDir(), lane, ".git")); err != nil {
					t.Errorf("no worktree for %s: %v", lane, err)
				}
			}
			if rc, _ := cfg.Role("integrator"); rc.Type != "opus" {
				t.Errorf("integrator type %q", rc.Type)
			}
			if rc, _ := cfg.Role("reviewer"); rc.Type != "sol" {
				t.Errorf("reviewer type %q, want the example's sol (codex on PATH)", rc.Type)
			}
			// the template names the lead's model, kept by init
			if rc, _ := cfg.Role("lead"); rc.Type != "opus" || rc.Effort != "high" {
				t.Errorf("lead %+v, want the template's opus:high", rc)
			}
			has(t, summary(out, "lanes"), "lead opus:high", "lanes step")
			for _, wt := range []string{"review", "deep-dive"} { // the reviewer runs in the main checkout
				if x.Exists(filepath.Join(cfg.LanesDir(), wt)) {
					t.Errorf("init made a %s worktree", wt)
				}
			}
			// agents.models: the starter list's entries of the kinds whose CLI is on PATH (Claude and Codex here, no
			// OpenCode), in the list's order; difficulty from the Claude kind's alone, so no level lists deepseek
			// (OpenCode) on a machine that never opted in.
			var want []string
			for _, e := range StarterModels {
				if e.Kind == "claude" || e.Kind == "codex" {
					want = append(want, e.Name)
				}
				if m, ok := cfg.Model(e.Name); ok && (m.Kind != e.Kind || m.ID != e.ID) {
					t.Errorf("model %s = %s %s, want the starter list's %s %s", e.Name, m.Kind, m.ID, e.Kind, e.ID)
				}
			}
			if len(want) < 5 || !slices.Contains(want, "luna") {
				t.Fatalf("precondition: the starter list has claude and codex models: %q", want)
			}
			if got := cfg.ModelNames(); !slices.Equal(got, want) {
				t.Errorf("agents.models = %q, want the starter list's claude and codex models %q (no opencode: not on PATH)", got, want)
			}
			if len(cfg.Data.Agents.Difficulty) == 0 {
				t.Errorf("difficulty not written:\n%s", doc)
			}
			for level, list := range cfg.Data.Agents.Difficulty {
				for _, ref := range list {
					if typ, _ := config.ParseModelRef(ref); typ == "deepseek" {
						t.Errorf("level %s lists %s without OpenCode opted in", level, ref)
					}
				}
			}
			if got := cfg.Data.Agents.Difficulty["simple"]; strings.Join(got, ",") != "sonnet,haiku" {
				t.Errorf("simple = %v, want sonnet,haiku", got)
			}
			// agents.kinds.<kind>.args: the seed of each kind whose CLI is on PATH (Claude and Codex), none for OpenCode.
			for _, kind := range []string{"claude", "codex"} {
				if got := cfg.KindEntry(kind).Args; !slices.Equal(got, config.UpgradeKindArgs[kind]) || len(got) == 0 {
					t.Errorf("agents.kinds.%s.args = %q, want the seed %q", kind, got, config.UpgradeKindArgs[kind])
				}
			}
			if got := cfg.KindEntry("opencode").Args; got != nil {
				t.Errorf("agents.kinds.opencode.args = %q with no opencode on PATH, want no key", got)
			}
			// init registers the project in the machine's list of obor projects by name.
			if ps := project.Projects(x.Env()); len(ps) != 1 || ps[0] != (project.Project{Name: "proj", Root: x.Root}) {
				t.Errorf("the machine's project list %+v, want proj at its root\n%s", ps, out)
			}
			mkt, err := kitMarketplace(kit)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := x.claudeCalls(), "plugin marketplace add "+kit+"\nplugin install obor@"+mkt+" --scope project\n"; got != want {
				t.Errorf("claude calls:\n%s\nwant:\n%s", got, want)
			}
			// The fake numbers a new tab's pane n<k> and the tab t<k>. Every pane init places is labelled and holds no
			// agent: dispatch starts a lane's, the first use a role's; obor has no monitor role.
			panes := map[string]string{}
			for _, p := range x.h.Panes {
				if p.Label != "" {
					panes[p.Label] = p.ID + " " + p.Tab
				}
				if p.Name != "" || p.Kind != "" {
					t.Errorf("pane %s holds an agent: %+v", p.Label, p)
				}
			}
			for _, q := range x.reqs() {
				if strings.HasPrefix(q, "agent.start") {
					t.Errorf("init started an agent: %s", q)
				}
			}
			has(t, out, "pane wn1:n4 labelled proj-int, no agent (started on first use)", "integrator line")
			has(t, out, "labelled proj-rev, no agent (started on first use)", "reviewer line")
			o, s := panes["proj-l-01"], panes["proj-l-02"]
			i, r := panes[cfg.AgentName("integrator", "")], panes[cfg.AgentName("reviewer", "")]
			tab := func(v string) string { return append(strings.Fields(v), "", "")[1] }
			// No pane of the project anywhere: one workspace of its own, wn1, made first.
			if len(panes) != 4 || !strings.HasPrefix(o, "wn1:n") || !strings.HasPrefix(r, "wn1:n") || tab(s) != tab(o) ||
				tab(i) == tab(o) || tab(r) != tab(i) {
				t.Errorf("agents (the lanes in a new tab of the new workspace, the integrator and the reviewer in another): %v",
					panes)
			}
			reqs := strings.Join(x.reqs(), "\n")
			if n := strings.Count(reqs, "workspace.create cwd="+x.Root+" focus=false label=proj"); n != 1 {
				t.Errorf("workspace.create for the root %d times, want once", n)
			}
			var tabs []string
			for _, q := range x.reqs() {
				if strings.HasPrefix(q, "tab.create") {
					tabs = append(tabs, q)
				}
			}
			if len(tabs) != 2 || !strings.Contains(tabs[0], "label=lanes") || !strings.Contains(tabs[1], "label=roles") {
				t.Errorf("tabs created: %q", tabs)
			}
			if strings.Contains(reqs, "text=obor monitor") || strings.Contains(reqs, "label=system") {
				t.Errorf("init touched a monitor pane:\n%s", reqs)
			}
			if x.serves != 1 {
				t.Errorf("serve install called %d times", x.serves)
			}
			for _, st := range []string{"project", "projects", "lanes", "plugin", "L-01", "L-02", "integrator", "reviewer", "serve"} {
				if stateOf(out, st) != "done" {
					t.Errorf("step %s: %q, want done\n%s", st, summary(out, st), out)
				}
			}
			if stateOf(out, "commands") != "skipped" {
				t.Errorf("commands with no build files: %q", summary(out, "commands"))
			}
			has(t, out, "detected: claude, codex on PATH; no build files", "detected line")
			// A repository with a commit: init commits nothing and names the files to commit.
			if log := x.Git(x.Root, "log", "--format=%s"); strings.Contains(log, "obor init") {
				t.Errorf("init committed in a repository with a commit: %q", log)
			}
			has(t, out, "nothing committed: review, then commit .obor/config.json, .gitignore, BACKLOG.md, docs/decisions.md, "+
				"docs/agents/", "the files to commit named")
			has(t, out, "hint: after a herdr restart obor replaces the agents herdr resumes in its panes; to save that double "+
				"start, set resume_agents_on_restore = false", "herdr hint: optional")
			if n := strings.Count(out, "resume_agents_on_restore"); n != 1 {
				t.Errorf("the herdr hint %d times (once, in the summary)", n)
			}
			// The summary is the step lines, no setup table and no prose (the lead shows the table and asks); the one
			// merge.compile line is the no-compile warning (config's rule: TestValidateTrunkRef).
			if i := strings.Index(out, "obor init proj:\n"); i < 0 || !strings.Contains(out[i:], "  serve ") {
				t.Errorf("the step lines are gone:\n%s", out)
			}
			prose := strings.ReplaceAll(out, "warning: merge.compile is empty and merge.target_branch main is the default branch: "+
				config.NoCompile+"\n", "")
			if prose == out {
				t.Errorf("precondition: the no-compile warning is in the output:\n%s", out)
			}
			for _, gone := range []string{"models and effort", "\nlanes: ", "\nroles: ", "\nconfirmed:", "starting point",
				"merge.check is what", "merge.compile", "set merge.compile to", "--no-verify", "change any of it", "next:",
				"waiting on"} {
				hasNot(t, prose, gone, "the trimmed summary")
			}
		}},
		{name: "another project's agents hold the prefix: the first free one",
			before: func(x *initFx) {
				x.h.Agent("w9:a1", "proj-lead", "idle", "/elsewhere").Label = "proj-lead"
				x.h.Agent("w9:a2", "proj2-lead", "idle", "/elsewhere2").Label = "proj2-lead"
			},
			then: func(t *testing.T, x *initFx, out string) {
				if cfg, err := config.Load(x.Root); err != nil || cfg.Data.Project.AgentPrefix != "proj3" {
					t.Errorf("prefix %q (%v), want proj3", cfg.Data.Project.AgentPrefix, err)
				}
			}},
		{name: "--prefix: kept though an agent holds it",
			before: func(x *initFx) { x.h.Agent("w9:a1", "proj-lead", "idle", "/elsewhere").Label = "proj-lead" },
			args:   []string{"--prefix", "proj"},
			then: func(t *testing.T, x *initFx, out string) {
				if cfg, err := config.Load(x.Root); err != nil || cfg.Data.Project.AgentPrefix != "proj" {
					t.Errorf("explicit prefix %q (%v)", cfg.Data.Project.AgentPrefix, err)
				}
			}},
		{name: "no codex on PATH: the reviewer is opus", noCodex: true, then: func(t *testing.T, x *initFx, out string) {
			cfg, err := config.Load(x.Root)
			if err != nil {
				t.Fatal(err)
			}
			if rc, _ := cfg.Role("reviewer"); rc.Type != "opus" {
				t.Errorf("reviewer type %q, want opus (the example's reviewer is a Codex type)", rc.Type)
			}
			has(t, summary(out, "lanes"), "reviewer sol:high → opus", "lanes step")
			// the reviewer's pane is labelled and holds no agent; its type decides what the first review starts.
			if a := x.h.Pane(x.paneOf(cfg.AgentName("reviewer", ""))); a == nil || a.Kind != "" || a.Name != "" {
				t.Errorf("reviewer pane: %+v, want labelled with no agent", a)
			}
			has(t, out, "detected: claude on PATH;", "detected line")
		}},
		{name: "a go.mod: its check written, the owner's kept on a rerun",
			before: func(x *initFx) { x.Write("go.mod", "module x\n") },
			then: func(t *testing.T, x *initFx, out string) {
				if cfg, _ := config.Load(x.Root); cfg.Data.Merge.Check.Cmd != "go test ./..." {
					t.Errorf("merge.check %+v", cfg.Data.Merge.Check)
				}
				if stateOf(out, "commands") != "done" {
					t.Errorf("commands step %q", summary(out, "commands"))
				}
				has(t, out, "go.mod", "detected line")
				x.editConfig(t, []string{"merge", "check"}, "make mine")
				out = x.init(t)
				if cfg, _ := config.Load(x.Root); cfg.Data.Merge.Check.Cmd != "make mine" {
					t.Errorf("the user's check overwritten: %+v", cfg.Data.Merge.Check)
				}
				if stateOf(out, "commands") != "already" {
					t.Errorf("commands step on the rerun %q", summary(out, "commands"))
				}
			}},
		{name: "a package.json: merge.compile left unset, the owner's kept on a rerun",
			before: func(x *initFx) {
				// the fake git's worktrees hold no package.json: the detected install would fail there, so the config
				// brings its own.
				x.Config(testkit.Set("lanes.setup", "true"), testkit.Set("lanes.ready", "true"))
				x.Write("package.json", `{"scripts":{"typecheck":"tsc --noEmit","test":"vitest run"}}`)
			},
			then: func(t *testing.T, x *initFx, out string) {
				cfg, err := config.Load(x.Root)
				if err != nil {
					t.Fatal(err)
				}
				// a moved candidate re-runs merge.check; the typecheck suggestion is the lead's
				if c := cfg.Data.Merge.Compile; c.Cmd != "" {
					t.Errorf("merge.compile = %+v, want it unset", c)
				}
				if c := cfg.Data.Merge.Check; c.Cmd != "npm run typecheck && npm run test" {
					t.Errorf("merge.check = %+v", c)
				}
				hasNot(t, out, "set merge.compile to", "the compile suggestion is the lead's")
				x.editConfig(t, []string{"merge", "compile"}, "tsc --noEmit")
				hasNot(t, x.init(t), "set merge.compile to", "no suggestion with compile set")
				if cfg, _ = config.Load(x.Root); cfg.Data.Merge.Compile.Cmd != "tsc --noEmit" {
					t.Errorf("the user's compile overwritten: %+v", cfg.Data.Merge.Compile)
				}
			}},
		{name: "a rerun keeps the lanes, places nothing and changes no config",
			then: func(t *testing.T, x *initFx, _ string) {
				agents, wt, doc := x.agents(t), x.Git(x.Root, "worktree", "list"), x.Read(".obor/config.json")
				x.reset()
				out := x.init(t)
				if stateOf(out, "lanes") != "already" || !strings.Contains(summary(out, "lanes"), "L-01, L-02") {
					t.Errorf("lanes step %q", summary(out, "lanes"))
				}
				if got := x.agents(t); len(got) != len(agents) {
					t.Errorf("agents %v, were %v", got, agents)
				}
				if got := x.Git(x.Root, "worktree", "list"); got != wt {
					t.Errorf("worktrees:\n%s\nwere:\n%s", got, wt)
				}
				for _, r := range x.reqs() {
					if strings.HasPrefix(r, "agent.start") || strings.HasPrefix(r, "tab.create") || strings.HasPrefix(r, "pane.split") {
						t.Errorf("rerun sent %s", r)
					}
				}
				if x.Read(".obor/config.json") != doc {
					t.Errorf("config changed on a rerun")
				}
			}},
		{name: "a lane's worktree gone: the rerun adds it again",
			then: func(t *testing.T, x *initFx, _ string) {
				cfg, err := config.Load(x.Root)
				if err != nil {
					t.Fatal(err)
				}
				x.Git(x.Root, "worktree", "remove", "--force", filepath.Join(cfg.LanesDir(), "L-01"))
				out := x.init(t)
				if _, err := os.Stat(filepath.Join(cfg.LanesDir(), "L-01", ".git")); err != nil || stateOf(out, "lanes") != "done" {
					t.Errorf("worktree not recreated (%v), lanes %q", err, summary(out, "lanes"))
				}
				if cfg, _ := config.Load(x.Root); cfg.LaneCount() != 2 {
					t.Errorf("lanes after the recreation %d", cfg.LaneCount())
				}
			}},
		{name: "the lead's model: unset gets opus, the owner's stays",
			then: func(t *testing.T, x *initFx, _ string) {
				x.editConfig(t, []string{"agents", "roles", "lead"}, nil) // a hand-written config that omits the lead
				cfg, err := config.Load(x.Root)
				if err != nil {
					t.Fatal(err)
				}
				if rc, _ := cfg.Role("lead"); rc.Type != "" {
					t.Fatalf("precondition: the lead has no model, got %+v", rc)
				}
				out := x.init(t)
				if cfg, err = config.Load(x.Root); err != nil {
					t.Fatal(err)
				}
				if rc, _ := cfg.Role("lead"); rc.Type != "opus" { // obor lead refuses an untyped lead
					t.Errorf("lead type %q, want opus", rc.Type)
				}
				has(t, summary(out, "lanes"), "lead unset → opus", "lanes step")
				x.editConfig(t, []string{"agents", "roles", "lead"}, "sonnet")
				out = x.init(t)
				if cfg, err = config.Load(x.Root); err != nil {
					t.Fatal(err)
				}
				if lead, ok := cfg.Data.Agents.Roles.M["lead"]; !ok || lead.Model != "sonnet" {
					t.Errorf("a kept lead model: %+v", lead)
				}
				if got := summary(out, "lanes"); !strings.Contains(got, "lead sonnet") || strings.Contains(got, "lead sonnet →") {
					t.Errorf("lanes step %q", got)
				}
			}},
		{name: "a difficulty the owner set stays",
			then: func(t *testing.T, x *initFx, _ string) {
				// opted in: the user lists deepseek
				x.editConfig(t, []string{"agents", "difficulty"}, map[string][]string{"simple": {"deepseek", "sonnet"}})
				x.init(t)
				cfg, err := config.Load(x.Root)
				if err != nil {
					t.Fatal(err)
				}
				if got := cfg.Data.Agents.Difficulty["simple"]; strings.Join(got, ",") != "deepseek,sonnet" {
					t.Errorf("an existing difficulty was changed: simple = %v", got)
				}
				if _, set := cfg.Data.Agents.Difficulty["hard"]; set {
					t.Errorf("rerun added levels to an existing difficulty: %v", cfg.Data.Agents.Difficulty)
				}
			}},
		{name: "a rerun leaves the terminal kind to obor init's switch: --terminal writes neither config nor state",
			args: []string{"--terminal", "hc"},
			then: func(t *testing.T, x *initFx, _ string) {
				if x.Read(".obor/state/terminal-kind") != "hc\n" {
					t.Fatalf("precondition: the first init recorded no hc kind: %q", x.Read(".obor/state/terminal-kind"))
				}
				doc := x.Read(".obor/config.json")
				x.init(t, "--terminal", "herdr")
				if got := x.Read(".obor/state/terminal-kind"); got != "hc\n" || x.Read(".obor/config.json") != doc {
					t.Errorf("a rerun with --terminal herdr: terminal-kind %q, config changed %v; want both as they were "+
						"(the move is obor init's kindSwitch, before setup)", got, x.Read(".obor/config.json") != doc)
				}
			}},
		{name: "L-02 gone, an unknown pane in L-01's tab: L-02 in a new tab, nothing split",
			then: func(t *testing.T, x *initFx, _ string) {
				o, s := x.paneOf("proj-l-01"), x.paneOf("proj-l-02")
				if o == "" || s == "" {
					t.Fatalf("precondition: L-01 %q and L-02 %q placed", o, s)
				}
				otab := x.h.Pane(o).Tab
				ows, _, _ := strings.Cut(o, ":") // the fake's pane ids name their workspace
				if x.h.Pane(s).Tab != otab || ows == "" {
					t.Fatalf("precondition: L-02 beside L-01 in %s of a workspace (%q)", otab, ows)
				}
				x.h.Remove(s)
				x.h.Tab(otab, 200, 50, ows+":zz") // a pane with an unknown cwd (maybe another project's) in L-01's tab
				if x.h.Pane(ows+":zz").Cwd != "" || x.paneOf("proj-l-02") != "" {
					t.Fatal("precondition: an unknown-cwd pane in L-01's tab, L-02 gone")
				}
				x.reset()
				out := x.init(t)
				calls := strings.Join(x.reqs(), "\n")
				hasNot(t, calls, "pane.split", "the mixed tab is not split")
				has(t, calls, "label=lanes workspace_id="+ows, "a new tab in the project's workspace")
				if ns := x.paneOf("proj-l-02"); ns == "" || x.h.Pane(ns).Tab == otab {
					t.Errorf("L-02 in pane %q, want one in a new tab (not %s)", ns, otab)
				}
				if stateOf(out, "L-02") != "done" || stateOf(out, "L-01") != "already" {
					t.Errorf("L-01 %q, L-02 %q; want already, done", summary(out, "L-01"), summary(out, "L-02"))
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFakeGitInitFx(t, !c.noCodex)
			if x.Exists(".obor/config.json") {
				t.Fatal("precondition: no config")
			}
			if c.before != nil {
				c.before(x)
			}
			c.then(t, x, x.init(t, c.args...))
		})
	}
}

// unborn is a new repository on main with no commit, dir under the fixture's base.
func (x *initFx) unborn(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(x.Base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	x.Git(dir, "init", "-q", "-b", "main")
	return dir
}

// In a repository with no commit, init makes the one "obor init" commit of its own paths. A file at one of them is
// init's input: it goes into the commit with the bytes it has (BACKLOG.md, an agents doc, a hand-written config with
// init's edits; .gitignore with init's lines added). Any other file of the owner's stays untracked and untouched, and
// the summary says how many it left.
func TestOborInitCommitsAUnbornRepositoryFilesAtItsPaths(t *testing.T) {
	t.Parallel()
	const mine = `{"project": {"name": "mine", "agent_prefix": "mine"}}` + "\n"
	for _, c := range []struct {
		name  string
		files []string // the owner's text in each
		want  string   // the summary's line
	}{
		{"BACKLOG.md", []string{"BACKLOG.md"}, "committed obor init: "},
		{"an agents doc", []string{"docs/agents/worker.md"}, "committed obor init: "},
		{".gitignore", []string{".gitignore"}, "committed obor init: "},
		{"a hand-written config", []string{".obor/config.json"}, "committed obor init: "},
		{"a README", []string{"README.md"}, "1 file left uncommitted"},
		{"two files", []string{"README.md", ".DS_Store"}, "2 files left uncommitted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFakeGitInitFx(t, true)
			dir := x.unborn(t, "unborn")
			text := func(f string) string {
				if f == ".obor/config.json" {
					return mine
				}
				return "the owner's text\n"
			}
			for _, f := range c.files {
				x.Write(filepath.Join(dir, f), text(f))
			}
			out, rc := x.runIn(t, dir, "obor-init")
			if rc != 0 {
				t.Fatalf("exit %d\n%s", rc, out)
			}
			if got := x.Git(dir, "log", "--format=%s"); got != "obor init" {
				t.Errorf("commits %q, want the one obor init", got)
			}
			commit := committedFiles(x, dir)
			for _, f := range []string{".obor/config.json", ".gitignore", "BACKLOG.md", "docs/decisions.md"} {
				if !slices.Contains(commit, f) {
					t.Errorf("the commit lacks init's %s: %v", f, commit)
				}
			}
			untracked := x.Git(dir, "status", "--porcelain", "--untracked-files=all")
			for _, f := range c.files {
				own := f != "README.md" && f != ".DS_Store" // at one of init's paths
				if slices.Contains(commit, f) != own {
					t.Errorf("the commit holds %s: %v, want %v (%v)", f, !own, own, commit)
				}
				got := x.Read(filepath.Join(dir, f))
				switch {
				case f == ".obor/config.json":
					if cfg, err := config.Load(dir); err != nil || cfg.Name() != "mine" {
						t.Errorf("the config is not the hand-written one: %v", err)
					}
				case !own:
					has(t, untracked, "?? "+f, "the owner's file untracked")
					if got != text(f) {
						t.Errorf("%s is now %q, want the owner's text", f, got)
					}
				case f == ".gitignore": // init adds its lines
					if !strings.HasPrefix(got, text(f)) {
						t.Errorf("%s is now %q, want the user's text kept", f, got)
					}
				case got != text(f):
					t.Errorf("%s is now %q, want the user's bytes", f, got)
				}
			}
			has(t, out, c.want, "the summary")
		})
	}
}

// committedFiles are the paths of dir's last commit.
func committedFiles(x *initFx, dir string) []string {
	return strings.Fields(x.Git(dir, "show", "--name-only", "--format=", "HEAD"))
}

// The count init reports after its commit: every path git status lists, untracked and staged alike, one per path (a
// path both staged and on disk counts once).
func TestUncommittedCount(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		write []string
		stage []string
		want  int
	}{
		{"clean", nil, nil, 0},
		{"untracked only", []string{"README.md"}, nil, 1},
		{"staged only", []string{"README.md"}, []string{"README.md"}, 1},
		{"mixed", []string{"README.md", "docs/plan.md"}, []string{"docs/plan.md"}, 2},
		{"a staged change of a committed file", nil, []string{".gitignore"}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFakeGitFx(t)
			// the fixture's config is on disk but not in the fake's commit (a plain project leaves it uncommitted):
			// init's own commit holds it, as it does after obor init.
			if err := x.fake.Commit(x.Root, "obor init", []string{".obor/config.json"}); err != nil {
				t.Fatal(err)
			}
			for _, f := range c.write {
				x.Write(f, "the owner's text\n")
			}
			if len(c.stage) > 0 {
				if err := x.fake.stage(x.Root, c.stage...); err != nil {
					t.Fatal(err)
				}
			}
			s := &Setup{Dir: x.Root, Env: x.Env(), host: x.host}
			if err := s.findRoot(); err != nil {
				t.Fatal(err)
			}
			if got := s.uncommittedCount(); got != c.want {
				t.Errorf("count %d, want %d", got, c.want)
			}
		})
	}
}

// An unborn repository whose owner has an uncommitted package.json and lockfile: init commits its own paths, makes the
// lanes and runs no lanes.setup in them (HEAD holds only init's paths and the files are not in a lane yet); the summary
// says setup waits for the files. The deferral is derived from HEAD on every run, not from this run's commit: a rerun
// before the owner commits defers it again. A repository whose HEAD holds another file runs it
// (TestOborInitLaneSetupOnARerun).
func TestOborInitDefersLaneSetupUntilTheOwnerCommits(t *testing.T) {
	// Not parallel: the lane's shell reads this process's PATH, where the fake npm is first.
	x := newFakeGitInitFx(t, true)
	dir := x.unborn(t, "unborn")
	x.Write(filepath.Join(dir, "package.json"), `{"scripts":{"test":"vitest run"}}`)
	x.Write(filepath.Join(dir, "package-lock.json"), "{}\n")
	marker := filepath.Join(x.Base, "npm-ran")
	testkit.Script(t, x.bin, "npm", "#!/bin/sh\necho \"$*\" >> '"+marker+"'\n")
	t.Setenv("PATH", x.bin+":/usr/bin:/bin")
	out, rc := x.runIn(t, dir, "obor-init")
	if rc != 0 {
		t.Fatalf("exit %d\n%s", rc, out)
	}
	if x.Exists(marker) {
		t.Fatalf("lane_setup ran in a lane without the owner's files: %q", x.Read(marker))
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Data.Lanes.Setup.Cmd; got != "npm ci" {
		t.Errorf("lanes.setup = %q, want the detected npm ci", got)
	}
	for _, lane := range []string{"L-01", "L-02"} {
		if _, err := os.Stat(filepath.Join(cfg.LanesDir(), lane, ".git")); err != nil {
			t.Errorf("no worktree for %s: %v", lane, err)
		}
	}
	has(t, out, "2 files left uncommitted", "the owner's files counted")
	const waits = "lanes.setup waits for the files to be committed: commit the files, then obor init again runs lane setup"
	has(t, out, waits, "the deferred setup line")
	if commit := committedFiles(x, dir); !slices.Contains(commit, ".obor/config.json") || slices.Contains(commit, "package.json") {
		t.Fatalf("precondition: HEAD is init's commit without package.json: %v", commit)
	}
	if out, rc = x.runIn(t, dir, "obor-init"); rc != 0 {
		t.Fatalf("rerun: exit %d\n%s", rc, out)
	}
	if x.Exists(marker) {
		t.Fatalf("the rerun ran lane_setup before the owner committed: %q", x.Read(marker))
	}
	has(t, out, waits, "the rerun's deferred setup line")
}

// A plain directory with files: init makes it a repository and the same commit of its own paths; the owner's files stay
// untracked and untouched.
func TestOborInitInAPlainDirWithFiles(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, true)
	dir := filepath.Join(x.Base, "plain")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	x.Write(filepath.Join(dir, "README.md"), "the owner's text\n")
	out, rc := x.runIn(t, dir, "obor-init")
	if rc != 0 {
		t.Fatalf("exit %d\n%s", rc, out)
	}
	has(t, out, "git init -b main in "+dir, "the git init line")
	if got := x.Git(dir, "log", "--format=%s"); got != "obor init" {
		t.Errorf("commits %q, want the one obor init", got)
	}
	if commit := committedFiles(x, dir); slices.Contains(commit, "README.md") || !slices.Contains(commit, ".obor/config.json") {
		t.Errorf("the commit: %v, want init's files and not the owner's README.md", commit)
	}
	if got := x.Read(filepath.Join(dir, "README.md")); got != "the owner's text\n" {
		t.Errorf("README.md is now %q, want the owner's text", got)
	}
	has(t, x.Git(dir, "status", "--porcelain", "--untracked-files=all"), "?? README.md", "the owner's file untracked")
	has(t, out, "1 file left uncommitted", "the uncommitted count")
}

// A config that counts four lanes gets all four worktrees: init leaves no configured lane missing (L-03 and L-04
// waited for a hand-run of obor setup lane). A fresh config still makes two (TestOborInitSetsUpTheProject), and a
// rerun with every lane done adds nothing.
func TestOborInitSetsUpEveryConfiguredLane(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, true)
	x.Config(testkit.Set("lanes.count", 4))
	if cfg, err := config.Load(x.Root); err != nil || cfg.LaneCount() != 4 {
		t.Fatalf("precondition: a config counting four lanes (%v)", err)
	}
	for _, lane := range []string{"L-01", "L-02", "L-03", "L-04"} {
		if _, err := os.Stat(x.LaneDir(lane)); err == nil {
			t.Fatalf("precondition: no worktree for %s yet", lane)
		}
	}
	out := x.init(t)
	cfg, err := config.Load(x.Root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LaneCount() != 4 {
		t.Errorf("lanes = %d, want the config's 4", cfg.LaneCount())
	}
	for _, lane := range []string{"L-01", "L-02", "L-03", "L-04"} {
		if _, err := os.Stat(filepath.Join(cfg.LanesDir(), lane, ".git")); err != nil {
			t.Errorf("no worktree for %s: %v", lane, err)
		}
	}
	if got := summary(out, "lanes"); stateOf(out, "lanes") != "done" ||
		!strings.Contains(got, "L-01, L-02, L-03, L-04") {
		t.Errorf("lanes step %q", got)
	}
	// Panes stay as they are: init places L-01's and L-02's beside the integrator's and the reviewer's, a later lane's
	// pane comes at dispatch.
	var labels []string
	for _, p := range x.h.Panes {
		if p.Label != "" {
			labels = append(labels, p.Label)
		}
	}
	slices.Sort(labels)
	if want := []string{cfg.AgentName("integrator", ""), cfg.AgentName("worker", "L-01"), cfg.AgentName("worker", "L-02"),
		cfg.AgentName("reviewer", "")}; !slices.Equal(labels, want) {
		t.Errorf("labelled panes %q, want %q", labels, want)
	}
	for _, step := range []string{"L-01", "L-02", "integrator", "reviewer", "serve"} {
		if stateOf(out, step) != "done" {
			t.Errorf("step %s %q, want done", step, summary(out, step))
		}
	}
	// A rerun with all four done skips them: no worktree added, nothing reported done.
	worktrees := x.Git(x.Root, "worktree", "list")
	x.reset()
	out = x.init(t)
	if stateOf(out, "lanes") != "already" {
		t.Errorf("lanes step on the rerun %q", summary(out, "lanes"))
	}
	if got := x.Git(x.Root, "worktree", "list"); got != worktrees {
		t.Errorf("the rerun changed the worktrees:\n%s\nwere:\n%s", got, worktrees)
	}
}

// obor init's rerun is the repair path for a lane, and the last run's outcome decides: a failed lane_setup
// runs again, a finished one is skipped, and a lane dir that is no worktree of the repo is a FAIL (never a skip).
// Slow: seven cases, each two or three real obor init runs (its commit, its lanes' worktree adds: the code under test
// runs git, so no fake), ≈0.35 s a case.
func TestOborInitLaneSetupOnARerun(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		run  func(t *testing.T, x *initFx)
	}{
		{"lane_setup failed last run: the rerun runs it", func(t *testing.T, x *initFx) {
			x.editConfig(t, []string{"lanes", "setup"}, "echo boom; exit 3")
			out := x.failing(t, "FAIL lane_setup exited 3 in "+x.LaneDir("L-01")+": echo boom; exit 3", "obor-init")
			has(t, out, "boom", "the setup's output shown")
			for _, lane := range []string{"L-01", "L-02"} {
				if x.Exists(".obor/state/lanes/" + lane + ".setup") {
					t.Errorf("%s: a failed lane_setup left the done marker", lane)
				}
			}
			x.editConfig(t, []string{"lanes", "setup"}, "pwd > setup-ran")
			out = x.init(t)
			for _, lane := range []string{"L-01", "L-02"} {
				if got, want := x.Read(x.LaneDir(lane)+"/setup-ran"), x.LaneDir(lane)+"\n"; got != want {
					t.Errorf("%s: the rerun's lane_setup wrote %q, want %q", lane, got, want)
				}
				if !x.Exists(".obor/state/lanes/" + lane + ".setup") {
					t.Errorf("%s: no done marker after its lane_setup finished", lane)
				}
			}
			if stateOf(out, "lanes") != "done" {
				t.Errorf("lanes step %q", summary(out, "lanes"))
			}
		}},
		{"lane_setup changed since it finished: the rerun runs it", func(t *testing.T, x *initFx) {
			x.editConfig(t, []string{"lanes", "setup"}, "pwd > setup-ran")
			x.init(t)
			for _, lane := range []string{"L-01", "L-02"} {
				if !x.Exists(".obor/state/lanes/" + lane + ".setup") {
					t.Fatalf("precondition: %s's lane_setup ran and left its marker", lane)
				}
				os.Remove(filepath.Join(x.LaneDir(lane), "setup-ran"))
			}
			x.editConfig(t, []string{"lanes", "setup"}, "pwd > setup-ran-again")
			out := x.init(t)
			for _, lane := range []string{"L-01", "L-02"} {
				if !x.Exists(x.LaneDir(lane) + "/setup-ran-again") {
					t.Errorf("%s: the rerun did not run the edited lane_setup", lane)
				}
			}
			if stateOf(out, "lanes") != "done" {
				t.Errorf("lanes step %q", summary(out, "lanes"))
			}
		}},
		{"lane_setup finished last run: the rerun skips it", func(t *testing.T, x *initFx) {
			x.editConfig(t, []string{"lanes", "setup"}, "pwd > setup-ran")
			x.init(t)
			for _, lane := range []string{"L-01", "L-02"} {
				if !x.Exists(".obor/state/lanes/" + lane + ".setup") {
					t.Fatalf("precondition: %s's lane_setup ran and left its marker", lane)
				}
				os.Remove(filepath.Join(x.LaneDir(lane), "setup-ran"))
			}
			out := x.init(t)
			for _, lane := range []string{"L-01", "L-02"} {
				if x.Exists(x.LaneDir(lane) + "/setup-ran") {
					t.Errorf("%s: the rerun ran lane_setup again", lane)
				}
			}
			if stateOf(out, "lanes") != "already" {
				t.Errorf("lanes step %q", summary(out, "lanes"))
			}
		}},
		{"a lane dir that is no worktree of the repo: FAIL", func(t *testing.T, x *initFx) {
			dir := x.LaneDir("L-01")
			x.Git(x.Root, "worktree", "remove", "--force", dir)
			os.MkdirAll(dir, 0o755)
			x.Write(dir+"/keep", "a plain directory, not a worktree\n")
			x.failing(t, "FAIL "+dir+" exists and is not a worktree of "+x.Root, "obor-init")
			if !x.Exists(dir + "/keep") {
				t.Error("the directory was touched")
			}
		}},
		{"lane_ready fails with no lane_setup to run: FAIL", func(t *testing.T, x *initFx) {
			x.editConfig(t, []string{"lanes", "ready"}, "false")
			x.failing(t, "FAIL lane L-01: lane_ready fails (false) and lanes.setup is not set", "obor-init")
		}},
		{"lane_ready still fails after lane_setup: FAIL, never done", func(t *testing.T, x *initFx) {
			x.editConfig(t, []string{"lanes", "ready"}, "echo not ready; exit 1")
			x.editConfig(t, []string{"lanes", "setup"}, "true")
			out, rc := x.run(t, "obor-init")
			want := "FAIL lane L-01: lane_ready still fails after lane_setup (echo not ready; exit 1): not ready"
			if rc != 1 || last(out) != want {
				t.Fatalf("exit %d, last line %q, want %q\n%s", rc, last(out), want, out)
			}
			if strings.Contains(out, "OK init") || stateOf(out, "lanes") == "done" {
				t.Errorf("a lane that is still not ready was reported done:\n%s", out)
			}
		}},
		{"lane_ready passes after lane_setup: done", func(t *testing.T, x *initFx) {
			x.editConfig(t, []string{"lanes", "ready"}, "test -f ready")
			x.editConfig(t, []string{"lanes", "setup"}, "touch ready")
			out := x.init(t)
			for _, lane := range []string{"L-01", "L-02"} {
				if !x.Exists(x.LaneDir(lane) + "/ready") {
					t.Errorf("%s: the rerun's lane_setup did not run", lane)
				}
			}
			if stateOf(out, "lanes") != "done" {
				t.Errorf("lanes step %q", summary(out, "lanes"))
			}
			if out := x.init(t); stateOf(out, "lanes") != "already" {
				t.Errorf("rerun after it was ready: lanes step %q", summary(out, "lanes"))
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newFakeGitInitFx(t, true)
			// an ordinary repository holds a file of its own: HEAD is not only init's paths, so the derived deferral
			// does not apply and its lane setup runs as it did before.
			x.Write("README.md", "the project\n")
			if err := x.fake.Commit(x.Root, "the project", []string{"README.md"}); err != nil {
				t.Fatal(err)
			}
			x.init(t)
			c.run(t, x)
		})
	}
}

// editConfig sets key to val in the project's .obor/config.json: the fix a user makes, then runs obor init again.
func (x *initFx) editConfig(t *testing.T, key []string, val any) {
	t.Helper()
	doc, err := config.EditJSON([]byte(x.Read(".obor/config.json")), key, val)
	if err != nil {
		t.Fatal(err)
	}
	x.Write(".obor/config.json", string(doc))
}

func (x *initFx) paneOf(name string) string {
	for _, p := range x.h.Panes {
		if p.Label == name {
			return p.ID
		}
	}
	return ""
}

// A failed plugin install is a FAIL that says to fix it and rerun; the rerun then installs it.
func TestOborInitPluginFailureIsRepairedByARerun(t *testing.T) {
	t.Parallel()
	x := newFakeGitInitFx(t, true)
	x.Write(filepath.Join(x.bin, "fail"), "")
	out, rc := x.run(t, "obor-init")
	if rc != 1 || !strings.Contains(last(out), "FAIL claude plugin install obor@") || !strings.Contains(last(out), "(exit 7)") {
		t.Fatalf("exit %d, last %q", rc, last(out))
	}
	if len(x.agents(t)) != 0 {
		t.Errorf("agents started without the plugin: %v", x.agents(t))
	}
	cfg, err := config.Load(x.Root)
	if err != nil {
		t.Fatal(err)
	}
	if x.Exists(filepath.Join(cfg.LanesDir(), "L-01")) {
		t.Error("a worktree was made before the plugin was installed")
	}
	os.Remove(filepath.Join(x.bin, "fail"))
	out = x.init(t)
	if stateOf(out, "plugin") != "done" || stateOf(out, "lanes") != "done" {
		t.Errorf("rerun: plugin %q, lanes %q", summary(out, "plugin"), summary(out, "lanes"))
	}
}

// A config init finds without project.agent_prefix (the hc trial's `{"version": 2, "project": {"terminal": "hc"}}`)
// gets one, derived as for a new config, so the lead has a name; --prefix wins; a config with a prefix keeps it.
func TestOborInitFillsTheMissingPrefixOfAFoundConfig(t *testing.T) {
	t.Parallel()
	const found = `{"version": 2, "project": {"terminal": "hc"}}` + "\n"
	for _, tc := range []struct {
		name, config string
		args         []string
		want         string
	}{
		{"derived from the project's name, unique against the running agents", found, nil, ""},
		{"--prefix wins", found, []string{"--prefix", "abc"}, "abc"},
		{"a prefix the config has is kept", `{"version": 2, "project": {"name": "mine", "agent_prefix": "keep"}}` + "\n",
			[]string{"--prefix", "abc"}, "keep"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			x := newFakeGitInitFx(t, true)
			want := tc.want
			if want == "" {
				base := filepath.Base(x.Root)
				x.h.Agent("w9:a1", defaultPrefix(base)+"-lead", "idle", "/elsewhere").Label = defaultPrefix(base) + "-lead"
				want = defaultPrefix(base) + "2"
			}
			x.Write(".obor/config.json", tc.config)
			out := x.init(t, tc.args...)
			cfg, err := config.Load(x.Root)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Prefix() != want {
				t.Errorf("prefix %q, want %q", cfg.Prefix(), want)
			}
			if got := cfg.AgentName("lead", ""); got != want+"-lead" {
				t.Errorf("the lead's name %q, want %s-lead", got, want)
			}
			if _, fails := cfg.Validate(config.ValidateOptions{}); len(fails) > 0 {
				t.Errorf("config validate fails: %v", fails)
			}
			if got := summary(out, "project"); !strings.Contains(got, "(prefix "+want+")") {
				t.Errorf("project step %q does not name the prefix %s", got, want)
			}
			wrote := strings.Contains(out, "config project.agent_prefix = "+want)
			if wrote != (tc.want != "keep") {
				t.Errorf("the prefix write line present = %v in\n%s", wrote, out)
			}
			if tc.want == "keep" && cfg.Name() != "mine" {
				t.Errorf("project.name %q, want the config's mine", cfg.Name())
			}
			if tc.want != "keep" && cfg.Data.Project.Terminal != "hc" {
				t.Errorf("project.terminal %q, want the owner's hc", cfg.Data.Project.Terminal)
			}
		})
	}
}
