package config_test

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"obor/internal/config"
)

// the kit's default rows (advisor, researcher, triage) keep working from a config that names them as strings:
// same agent names, their writes from the default row; an object replaces the write list, a string sets the model.
func TestFoldedRolesFromStrings(t *testing.T) {
	p := newProject(t)
	edits := []edit{set("agents.roles.advisor", "opus:high"), set("agents.roles.researcher", "sonnet:medium"), set("agents.roles.triage", "sonnet")}
	if got := validate(t, p, edits...); len(got) != 0 {
		t.Fatalf("validate = %q, want OK", got)
	}
	c, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		role, agent, model, effort string
		write                      []string
	}{
		{"advisor", "pj-advisor", "opus", "high", []string{"docs/research/", "docs/plan/"}},
		{"researcher", "pj-researcher", "sonnet", "medium", []string{"docs/research/"}},
		{"triage", "pj-triage", "sonnet", "", []string{"docs/BUGS.md"}},
	} {
		rc, ok := c.Role(w.role)
		if !ok || !rc.Configured || rc.Agent != w.agent || rc.Type != w.model || rc.Effort != w.effort ||
			!rc.Role.Custom || !rc.Role.GitReadOnly || !reflect.DeepEqual(rc.Role.WritePaths, w.write) {
			t.Errorf("Role(%s) = %+v, %v; want agent %s, model %s:%s, writes %q", w.role, rc, ok, w.agent, w.model,
				w.effort, w.write)
		}
		if info, ok := c.AgentLookup(w.agent, ""); !ok || info.Role != w.role || info.Cwd != p.Root {
			t.Errorf("AgentLookup(%s) = %+v, %v; want role %s in the main checkout", w.agent, info, ok, w.role)
		}
		if c.Self(w.role, "") != w.agent {
			t.Errorf("Self(%s) = %q, want %s", w.role, c.Self(w.role, ""), w.agent)
		}
	}
	if rc, ok := c.Role("advisor"); !ok || rc.Role.Seeds != nil {
		t.Errorf("advisor seeds = %v, want none", rc.Role.Seeds)
	}

	// Not named: a default row is known (the guard holds a session to it) but no role agent.
	p2 := newProject(t)
	validate(t, p2)
	c2, _ := config.Load(p2.Root)
	if rc, ok := c2.Role("researcher"); !ok || rc.Configured {
		t.Errorf("unnamed researcher = %+v, %v; want known, not configured", rc, ok)
	}
	for _, rc := range c2.RoleAgents() {
		if rc.Role.Custom {
			t.Errorf("unnamed default row %s counts as a role agent", rc.Role.Name)
		}
	}

	// An object replaces the write list and keeps the model; an object without write keeps the default row's; its
	// args are the lists keyed by kind (RoleArgs).
	validate(t, p, set("agents.roles.researcher", `{"model": "sonnet", "write": ["notes/"]}`),
		set("agents.roles.advisor", `{"model": "opus", "args": {"claude": ["--disallowedTools", "Agent"]}}`))
	c, _ = config.Load(p.Root)
	if rc, _ := c.Role("researcher"); rc.Type != "sonnet" || !reflect.DeepEqual(rc.Role.WritePaths, []string{"notes/"}) {
		t.Errorf("researcher object = %+v, want sonnet writing notes/", rc)
	}
	if rc, _ := c.Role("advisor"); !reflect.DeepEqual(rc.Role.WritePaths, []string{"docs/research/", "docs/plan/"}) {
		t.Errorf("advisor object without write = %+v, want the default row's writes", rc.Role.WritePaths)
	}
	if got := c.RoleArgs("advisor", "claude"); !reflect.DeepEqual(got, []string{"--disallowedTools", "Agent"}) {
		t.Errorf("RoleArgs(advisor, claude) = %q, want its list", got)
	}
	if got := c.RoleArgs("advisor", "codex"); got != nil {
		t.Errorf("RoleArgs(advisor, codex) = %q, want none", got)
	}
	if got := c.RoleArgs("lead", "claude"); got != nil {
		t.Errorf("RoleArgs(lead, claude) = %q, want none (a string row names no args)", got)
	}
	// A built-in role's object row is refused by validate; its list still never reaches a lane's start.
	p.Config(set("agents.roles.worker", `{"model": "opus", "args": {"claude": ["--x"]}}`))
	c, _ = config.Load(p.Root)
	if got := c.RoleArgs("worker", "claude"); got != nil {
		t.Errorf("RoleArgs(worker, claude) = %q, want none", got)
	}
}

// a built-in role's object may carry subagents: the worker's row may omit its model (its model comes from
// agents.difficulty), every other built-in role's object row names its model, and a model on its object is a
// model ref like the string form's (validated, still not its dispatch's model). A non-bool subagents is refused
// at the load.
func TestBuiltInRoleObjectSubagents(t *testing.T) {
	p := newProject(t)
	got := validate(t, p,
		set("agents.roles.worker", `{"subagents": true}`),
		set("agents.roles.reviewer", `{"model": "opus", "subagents": false}`),
		set("agents.roles.lead", `{"model": "opus", "subagents": true}`))
	if len(got) != 0 {
		t.Fatalf("validate = %q, want OK", got)
	}
	c, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	if rc, _ := c.Role("worker"); !rc.Configured || rc.Type != "" {
		t.Errorf("Role(worker) = %+v, want configured, no model named (difficulty picks it)", rc)
	}
	if rc, _ := c.Role("reviewer"); rc.Type != "opus" {
		t.Errorf("Role(reviewer) = %+v, want its object's model opus", rc)
	}
	if !c.Subagents("worker") || c.Subagents("reviewer") || !c.Subagents("lead") {
		t.Errorf("Subagents worker=%v reviewer=%v lead=%v, want true false true",
			c.Subagents("worker"), c.Subagents("reviewer"), c.Subagents("lead"))
	}

	p.Config(set("agents.roles.reviewer", `{"model": "opus", "subagents": "yes"}`))
	if _, _, err := config.LoadForValidate(p.Root); err == nil || !strings.Contains(err.Error(), "subagents") {
		t.Errorf("a non-bool subagents: LoadForValidate err = %v, want one naming subagents", err)
	}
}

// the drive agent's row takes only subagents: an object holding only subagents (true or false) validates and
// Config.Subagents reads it; a string row, an object with a model or with any other field is refused.
func TestDriverRoleSubagentsOnly(t *testing.T) {
	p := newProject(t)
	for _, want := range []bool{true, false} {
		row := `{"subagents": false}`
		if want {
			row = `{"subagents": true}`
		}
		if got := validate(t, p, set("agents.roles.driver", row)); len(got) != 0 {
			t.Fatalf("driver %s: validate = %q, want OK", row, got)
		}
		c, err := config.Load(p.Root)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Subagents("driver"); got != want {
			t.Errorf("driver %s: Subagents(driver) = %v, want %v", row, got, want)
		}
	}
	want := "FAIL .agents.roles.driver: the drive agent's role is not configured: obor drive starts it"
	for _, cc := range []struct {
		name string
		row  string
	}{
		{"string", "opus"},
		{"model only", `{"model": "opus"}`},
		{"subagents and model", `{"subagents": true, "model": "opus"}`},
		{"write", `{"write": ["x/"]}`},
		{"subagents and verbs", `{"subagents": true, "verbs": ["send"]}`},
		{"subagents and args", `{"subagents": true, "args": {"claude": ["--x"]}}`},
	} {
		got := validate(t, p, set("agents.roles.driver", cc.row))
		if !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, want) }) {
			t.Errorf("driver %s (%s): validate = %q, want a line starting %q", cc.row, cc.name, got, want)
		}
	}
}

// a custom role is an agents.roles.<name> row (a model ref string, or an object with a write list) and its
// doc; it validates, is a role agent (in config order after the table and default rows) named <prefix>-<name, _ → ->.
func TestValidCustomRoles(t *testing.T) {
	p := newProject(t)
	p.Write("docs/agents/buddy.md", "# Role: buddy\n")
	p.Write("docs/agents/ux_designer.md", "# Role: ux_designer\n")
	got := validate(t, p, set("agents.roles.buddy", "sonnet"),
		set("agents.roles.ux_designer", `{"model": "opus:high", "write": ["docs/design/", "STYLE.md", "./docs/ux/"]}`))
	if len(got) != 0 {
		t.Fatalf("validate = %q, want OK", got)
	}
	c, _ := config.Load(p.Root)
	buddy, ok := c.Role("buddy")
	if !ok || !buddy.Configured || buddy.Agent != "pj-buddy" || buddy.Type != "sonnet" || !buddy.Role.Custom ||
		buddy.Role.WritePaths != nil {
		t.Errorf("buddy = %+v, %v; want pj-buddy, sonnet, writing nothing", buddy, ok)
	}
	ux, _ := c.Role("ux_designer")
	if ux.Agent != "pj-ux-designer" || ux.Type != "opus" || ux.Effort != "high" ||
		!reflect.DeepEqual(ux.Role.WritePaths, []string{"docs/design/", "STYLE.md", "./docs/ux/"}) {
		t.Errorf("ux_designer = %+v", ux)
	}
	var names []string
	for _, rc := range c.RoleAgents() {
		names = append(names, rc.Role.Name)
	}
	if want := []string{"lead", "integrator", "reviewer", "buddy", "ux_designer"}; !reflect.DeepEqual(names, want) {
		t.Errorf("RoleAgents = %q, want %q", names, want)
	}
	if info, ok := c.AgentLookup("pj-ux-designer", ""); !ok || info.Role != "ux_designer" || info.Type != "opus" {
		t.Errorf("AgentLookup(pj-ux-designer) = %+v, %v", info, ok)
	}
	if c.RoleDoc("ux_designer") != "docs/agents/ux_designer.md" {
		t.Errorf("RoleDoc = %q, want docs/agents/ux_designer.md", c.RoleDoc("ux_designer"))
	}
	if !slices.Contains(c.UsedModels(), "opus") {
		t.Errorf("UsedModels = %q, want the custom role's opus", c.UsedModels())
	}
	if c.MayPush("buddy") {
		t.Error("a custom role may push")
	}
	// The effective config keeps both shapes (obor config get).
	if v, ok := c.Raw("agents.roles.buddy"); !ok || v != "sonnet" {
		t.Errorf("config get agents.roles.buddy = %q, %v", v, ok)
	}
	if v, ok := c.Raw("agents.roles.ux_designer.model"); !ok || v != "opus:high" {
		t.Errorf("config get agents.roles.ux_designer.model = %q, %v", v, ok)
	}
}

// RoleDoc names a role's doc by one rule outside the kit's table: a custom role's <name>.md, whether a row configures it
// or not; a table role keeps its own file.
func TestRoleDocFollowsTheCustomRule(t *testing.T) {
	p := newProject(t)
	p.Write("docs/agents/buddy.md", "# Role: buddy\n")
	p.Config(set("agents.roles.buddy", "sonnet"))
	c, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct{ name, want string }{
		{"ux_designer", "docs/agents/ux_designer.md"}, // no row: the custom-role rule, not _ → -
		{"buddy", "docs/agents/buddy.md"},             // a configured custom role
		{"deep_dive", "docs/agents/deep-dive.md"},     // a table role
	} {
		if got := c.RoleDoc(w.name); got != w.want {
			t.Errorf("RoleDoc(%s) = %q, want %q", w.name, got, w.want)
		}
	}
}

// validate refuses a bad name, a collision with a table role (its name or agent suffix), a write path outside
// the project or into .obor/, a missing role doc (naming the file to write), an allow_push listing a custom role, an
// object for a table role and a roles.driver.
func TestCustomRoleRefusals(t *testing.T) {
	p := newProject(t)
	p.Write("docs/agents/buddy.md", "# Role: buddy\n")
	for _, c := range []struct {
		name  string
		edits []edit
		want  string
	}{
		{"bad name", []edit{set("agents.roles.Buddy", "sonnet")}, `FAIL .agents.roles.Buddy: a custom role's name must match ^[a-z][a-z0-9_]{0,23}$, got "Buddy"`},
		{"bad name: dash", []edit{set("agents.roles.ux-buddy", "sonnet")}, `FAIL .agents.roles["ux-buddy"]: a custom role's name must match`},
		{"too long", []edit{set("agents.roles.abcdefghijklmnopqrstuvwxy", "sonnet")}, "FAIL .agents.roles.abcdefghijklmnopqrstuvwxy: a custom role's name must match"},
		{"table suffix", []edit{set("agents.roles.rev", "sonnet")}, `FAIL .agents.roles.rev: collides with the built-in role reviewer (its name or agent suffix), got "rev"`},
		{"table suffix: int", []edit{set("agents.roles.int", "sonnet")}, "FAIL .agents.roles.int: collides with the built-in role integrator"},
		{"table suffix: drive", []edit{set("agents.roles.drive", "sonnet")}, "FAIL .agents.roles.drive: collides with the built-in role driver"},
		{"reserved", []edit{set("agents.roles.none", "sonnet")}, "FAIL .agents.roles.none: none is reserved"},
		{"driver", []edit{set("agents.roles.driver", "sonnet")}, "FAIL .agents.roles.driver: the drive agent's role is not configured: obor drive starts it"},
		{"table object", []edit{set("agents.roles.reviewer", `{"model": "opus", "write": ["x/"]}`)}, "FAIL .agents.roles.reviewer: a built-in role's object takes only model and subagents"},
		{"write in .obor", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": [".obor/state/"]}`)}, `FAIL .agents.roles.buddy.write[0]: in .obor/: obor's own state is no role's to write, got ".obor/state/"`},
		{"write .obor itself", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": ["docs/", ".obor"]}`)}, "FAIL .agents.roles.buddy.write[1]: in .obor/"},
		{"write the root", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": ["./"]}`)}, "FAIL .agents.roles.buddy.write[0]: in .obor/"},
		{"write outside", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": ["../other/"]}`)}, `FAIL .agents.roles.buddy.write[0]: outside the project: a write path is relative to its root, got "../other/"`},
		{"write outside via ..", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": ["docs/../../x"]}`)}, "FAIL .agents.roles.buddy.write[0]: outside the project"},
		{"write absolute", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": ["/tmp/x/"]}`)}, "FAIL .agents.roles.buddy.write[0]: outside the project"},
		{"write empty", []edit{set("agents.roles.buddy", `{"model": "sonnet", "write": [""]}`)}, "FAIL .agents.roles.buddy.write[0]: an empty path"},
		{"default row write outside", []edit{set("agents.roles.researcher", `{"model": "sonnet", "write": ["../x/"]}`)}, "FAIL .agents.roles.researcher.write[0]: outside the project"},
		{"allow_push lists it", []edit{set("agents.roles.buddy", "sonnet"), set("rules.may_push", `["lead", "buddy"]`)}, `FAIL .rules.may_push: "buddy" is a custom role: it never pushes (remove it)`},
		{"allow_push lists a default row", []edit{set("agents.roles.advisor", "opus"), set("rules.may_push", `["advisor"]`)}, `FAIL .rules.may_push: "advisor" is a custom role`},
		{"bad model", []edit{set("agents.roles.buddy", `{"model": "nosuch"}`)}, `FAIL .agents.roles.buddy.model: "nosuch" is not a model`},
		{"object with no model", []edit{set("agents.roles.buddy", `{"subagents": false}`)}, "FAIL .agents.roles.buddy.model: required in an object row: name a model, or for a custom role an integration (a script or service, never started as an agent) list its verbs"},
		{"object with a write list only", []edit{set("agents.roles.buddy", `{"write": ["x/"]}`)}, "FAIL .agents.roles.buddy.model: required in an object row: name a model, or for a custom role an integration"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := validate(t, p, c.edits...)
			if !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, c.want) }) {
				t.Errorf("validate = %q, want a line starting %q", got, c.want)
			}
		})
	}

	// The doc: a custom row without <agents.docs_dir>/<name>.md fails naming the file; a default row needs none (the kit
	// ships its text).
	p = newProject(t)
	got := validate(t, p, set("agents.roles.designer", "opus"), set("agents.roles.advisor", "opus"))
	if want := []string{"FAIL .agents.roles.designer: no role doc: write docs/agents/designer.md (what the role does, what it writes)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("validate = %q, want %q", got, want)
	}
	got = validate(t, p, set("agents.roles.designer", "opus"), set("agents.docs_dir", "doc/roles"))
	if want := "FAIL .agents.roles.designer: no role doc: write doc/roles/designer.md"; len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Errorf("validate = %q, want %q", got, want)
	}
	p.Write("doc/roles/designer.md", "# Role: designer\n")
	if got := validate(t, p, set("agents.roles.designer", "opus"), set("agents.docs_dir", "doc/roles")); len(got) != 0 {
		t.Errorf("with its doc: validate = %q, want OK", got)
	}
	// An invalid row is no role.
	validate(t, p, set("agents.roles.rev", "opus"))
	c, _ := config.Load(p.Root)
	if rc, ok := c.Role("rev"); ok {
		t.Errorf("roles.rev = %+v, want no role", rc)
	}
	if info, ok := c.AgentLookup("pj-rev", ""); !ok || info.Role != "reviewer" {
		t.Errorf("pj-rev = %+v, %v; want the reviewer", info, ok)
	}
}

// removing a custom role's row leaves its doc behind: validate warns of it, the role appears in no list
// (no derived name, no role agent), nothing else changes; a doc without a "# Role:" first line is no role doc.
func TestRemovedCustomRoleRow(t *testing.T) {
	p := newProject(t)
	p.Write("docs/agents/buddy.md", "# Role: buddy\n")
	p.Write("docs/agents/gotchas.md", "# Gotchas\n")
	if got := validate(t, p, set("agents.roles.buddy", "sonnet")); len(got) != 0 {
		t.Fatalf("precondition: with its row validate = %q, want OK", got)
	}
	c, _ := config.Load(p.Root)
	if _, ok := c.AgentLookup("pj-buddy", ""); !ok {
		t.Fatal("precondition: pj-buddy is a role agent")
	}
	got := validate(t, p)
	want := []string{"WARN .agents.roles.buddy: docs/agents/buddy.md is a role doc but agents.roles.buddy is not set: no agent runs it (add the row, or remove the doc)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("row removed: validate = %q, want %q", got, want)
	}
	c, _ = config.Load(p.Root)
	if _, ok := c.Role("buddy"); ok {
		t.Error("a removed row is still a role")
	}
	if c.Self("buddy", "") != "" {
		t.Errorf("Self(buddy) = %q, want none", c.Self("buddy", ""))
	}
	if _, ok := c.AgentLookup("pj-buddy", ""); ok {
		t.Error("pj-buddy is still a role agent")
	}
	for _, rc := range c.RoleAgents() {
		if rc.Role.Name == "buddy" {
			t.Error("buddy still counts as a role agent")
		}
	}
	// A kit default row's doc with its row unset (obor init stubs one for each) and a table role's doc never warn.
	p.Write("docs/agents/advisor.md", "# Role: advisor — here\n")
	p.Write("docs/agents/reviewer.md", "# Role: reviewer — here\n")
	os.Remove(p.Path("docs/agents/buddy.md"))
	if got = validate(t, p); len(got) != 0 {
		t.Errorf("validate = %q, want OK", got)
	}
}

// the setup edit of a custom role's model: a string row is replaced, an object row keeps its write list (its
// model key is set); an unconfigured custom role is refused like any optional role.
func TestEditCustomRoleModel(t *testing.T) {
	p := newProject(t)
	p.Write("docs/agents/buddy.md", "# Role: buddy\n")
	p.Write("docs/agents/designer.md", "# Role: designer\n")
	validate(t, p, set("agents.roles.buddy", "sonnet"), set("agents.roles.designer", `{"model": "sonnet", "write": ["docs/design/"]}`))
	c, _ := config.Load(p.Root)
	doc, _ := os.ReadFile(p.Path(".obor/config.json"))
	ch, err := c.Edit(doc, "agents.roles.designer", []byte(`"opus:high"`))
	if err != nil {
		t.Fatal(err)
	}
	after, err := config.LoadWith(p.Root, ch.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if rc, _ := after.Role("designer"); rc.Type != "opus" || rc.Effort != "high" ||
		!reflect.DeepEqual(rc.Role.WritePaths, []string{"docs/design/"}) {
		t.Errorf("designer after the edit = %+v, want opus:high still writing docs/design/", rc)
	}
	ch, err = c.Edit(doc, "agents.roles.buddy", []byte(`"haiku"`))
	if err != nil {
		t.Fatal(err)
	}
	if after, _ := config.LoadWith(p.Root, ch.Doc); after == nil || func() string { rc, _ := after.Role("buddy"); return rc.Type }() != "haiku" {
		t.Errorf("buddy after the edit: %s", ch.Doc)
	}
	if _, err := c.Edit(doc, "agents.roles.researcher", []byte(`"opus"`)); err == nil || !strings.Contains(err.Error(), "not a configured role") ||
		!strings.Contains(err.Error(), "buddy, designer") {
		t.Errorf("an unnamed default row: %v, want refused naming the configured roles", err)
	}
}

// roles.<name>.verbs are the wire methods serve admits a custom role to (roles.Verbs): a custom row's and a kit
// default row's validate and reach Role (its HasVerb, nothing else granted, the effective config keeps them); validate
// refuses an unknown method, one listed twice and verbs on a built-in role.
func TestCustomRoleVerbs(t *testing.T) {
	p := newProject(t)
	p.Write("docs/agents/tracker.md", "# Role: tracker\n")
	if got := validate(t, p, set("agents.roles.tracker", `{"model": "sonnet", "verbs": ["spec_set", "dispatch"]}`),
		set("agents.roles.triage", `{"model": "sonnet", "verbs": ["send"]}`)); len(got) != 0 {
		t.Fatalf("validate = %q, want OK", got)
	}
	c, _ := config.Load(p.Root)
	tr, ok := c.Role("tracker")
	if !ok || !tr.Configured || !tr.Role.Custom || !reflect.DeepEqual(tr.Role.Verbs, []string{"spec_set", "dispatch"}) ||
		!tr.Role.HasVerb("spec_set") || !tr.Role.HasVerb("dispatch") || tr.Role.HasVerb("send") || tr.Role.WritePaths != nil {
		t.Errorf("tracker = %+v, %v; want a custom role with verbs spec_set, dispatch, writing nothing", tr, ok)
	}
	if triage, _ := c.Role("triage"); !reflect.DeepEqual(triage.Role.Verbs, []string{"send"}) ||
		!reflect.DeepEqual(triage.Role.WritePaths, []string{"docs/BUGS.md"}) {
		t.Errorf("triage = %+v; want verbs send and the default row's writes", triage.Role)
	}
	if lead, _ := c.Role("lead"); lead.Role.Verbs != nil || lead.Role.HasVerb("spec_set") {
		t.Errorf("lead = %+v; want no verbs (a built-in role's rights are its own)", lead.Role)
	}
	if v, ok := c.Raw("agents.roles.tracker.verbs"); !ok || strings.Join(strings.Fields(v), "") != `["spec_set","dispatch"]` {
		t.Errorf("config get agents.roles.tracker.verbs = %q, %v", v, ok)
	}

	for _, cc := range []struct {
		name string
		edit edit
		want string
	}{
		{"unknown method", set("agents.roles.tracker", `{"model": "sonnet", "verbs": ["spec_set", "nope"]}`),
			`FAIL .agents.roles.tracker.verbs[1]: unknown wire method "nope": a verb is one of spec_set, dispatch, watch, send, brief`},
		{"a method no role is granted", set("agents.roles.tracker", `{"model": "sonnet", "verbs": ["accept"]}`),
			`FAIL .agents.roles.tracker.verbs[0]: unknown wire method "accept"`},
		{"twice", set("agents.roles.tracker", `{"model": "sonnet", "verbs": ["dispatch", "dispatch"]}`), "FAIL .agents.roles.tracker.verbs[1]: dispatch is listed twice"},
		{"built-in role", set("agents.roles.reviewer", `{"model": "opus", "verbs": ["spec_set"]}`),
			"FAIL .agents.roles.reviewer.verbs: a built-in role's rights are its own: verbs are a custom role's"},
	} {
		got := validate(t, p, cc.edit)
		if !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, cc.want) }) {
			t.Errorf("%s: validate = %q, want a line starting %q", cc.name, got, cc.want)
		}
	}
}

// A custom role's object row with verbs and no model is an integration (a script or a service, never started as an
// agent): it validates in config.json and in local.json. A built-in model-bearing role's object with no model, with or
// without verbs, and a custom object with neither a model nor verbs stay refused, naming both ways out.
func TestIntegrationRoleHasNoModel(t *testing.T) {
	const tracker = `{"verbs": ["spec_set", "dispatch"]}`
	p := newProject(t)
	p.Write("docs/agents/tracker.md", "# Role: tracker\n")
	if got := validate(t, p, set("agents.roles.tracker", tracker)); len(got) != 0 {
		t.Fatalf("committed row: validate = %q, want OK", got)
	}
	if r, ok := p.Cfg().Role("tracker"); !ok || r.Type != "" || !r.Role.HasVerb("dispatch") {
		t.Fatalf("precondition: tracker = %+v, %v; want a role with verbs and no model", r, ok)
	}

	p = newProject(t)
	p.Write("docs/agents/tracker.md", "# Role: tracker\n")
	p.Write(".obor/local.json", `{"agents":{"roles":{"tracker":`+tracker+`}}}`)
	if got := validate(t, p); len(got) != 0 {
		t.Fatalf("local.json row: validate = %q, want OK", got)
	}
	if _, ok := p.Cfg().Role("tracker"); !ok {
		t.Fatal("precondition: local.json's tracker row did not reach the config")
	}

	p = newProject(t)
	p.Write("docs/agents/tracker.md", "# Role: tracker\n")
	const model = "FAIL .agents.roles.%s.model: required in an object row: name a model, or for a custom role an integration"
	for _, c := range []struct{ name, role, row, want string }{
		{"built-in role", "reviewer", `{"subagents": false}`, model},
		{"built-in role with verbs", "reviewer", `{"verbs": ["spec_set"]}`, model},
		{"custom role with write only", "tracker", `{"write": ["x/"]}`, model},
		{"custom role with empty verbs", "tracker", `{"verbs": []}`, model},
	} {
		got := validate(t, p, set("agents.roles."+c.role, c.row))
		want := fmt.Sprintf(c.want, c.role)
		if !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, want) }) {
			t.Errorf("%s: validate = %q, want a line starting %q", c.name, got, want)
		}
	}
}
