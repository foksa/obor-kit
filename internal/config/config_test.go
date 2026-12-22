package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func writeProject(t *testing.T, cfg, local string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(filepath.Join(root, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if cfg != "" {
		os.WriteFile(filepath.Join(root, ".obor", "config.json"), []byte(cfg), 0o644)
	}
	if local != "" {
		os.WriteFile(filepath.Join(root, ".obor", "local.json"), []byte(local), 0o644)
	}
	return root
}

// noGit is Validate's options where the trunk is not what the test is about: every branch resolves, no git runs.
var noGit = ValidateOptions{Trunk: func(string) bool { return true }}

func load(t *testing.T, cfg, local string) *Config {
	t.Helper()
	c, err := Load(writeProject(t, cfg, local))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// raw is `obor config get <path>`'s output and whether the key exists.
func raw(c *Config, path string) (string, bool) {
	if _, ok := c.Get(path); !ok {
		return "", false
	}
	s, _ := c.Raw(path)
	return s, true
}

func TestDefaultsAndDerivedKeys(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{"models":{"cx":{"kind":"codex","id":"gpt-x"}}}}`, "")
	for path, want := range map[string]string{
		".merge.target_branch":     "main",
		".lanes.task_branch":       "task/{id}",
		".project.task_id_pattern": "T-[0-9]+[a-z]?",
		".lanes.dir":               "../proj-wt",
	} {
		if got, ok := raw(c, path); !ok || got != want {
			t.Errorf("%s = %q (exists %v), want %q", path, got, ok, want)
		}
	}
	if want := filepath.Join(filepath.Dir(c.Root), "proj-wt", "merge"); c.ScratchDir() != want {
		t.Errorf("ScratchDir = %s, want %s", c.ScratchDir(), want)
	}
	if _, ok := c.Get(".agents.roles.leads"); ok {
		t.Error(".agents.roles.leads: no longer derived (T-467)")
	}
	if _, ok := c.Get(".agents.models.cx.settings"); ok {
		t.Errorf("the Remote Control default is applied at launch, not in the config (T-280)")
	}
	if c.LanesDir() != filepath.Join(filepath.Dir(c.Root), "proj-wt") {
		t.Errorf("LanesDir = %s", c.LanesDir())
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(writeProject(t, "", "")); !errors.Is(err, ErrNoConfig) {
		t.Errorf("no config: %v", err)
	}
	if _, err := Load(writeProject(t, "{", "")); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("bad JSON: %v", err)
	}
	if _, err := Load(writeProject(t, "[]", "")); err == nil {
		t.Error("array config: no error")
	}
	if _, err := Load(writeProject(t, "{}", "5")); err == nil {
		t.Error("local not an object: no error")
	}
}

func TestOrderedMapsKeepOrder(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},
		"agents":{"models":{"z":{"kind":"codex","id":"z1"},"a":{"kind":"codex","id":"a1"}},
		"kinds":{"opencode":{"args":["--o"]},"claude":{"args":["--c"]}}},
		"commands":{"zz":"z","aa":null,"mm":{"cmd":"m","timeout":5}}}`,
		`{"agents":{"models":{"b":{"kind":"codex","id":"b1"},"z":{"kind":"codex","id":"z2"}}}}`)
	for _, k := range []struct {
		got, want []string
	}{{c.Data.Agents.Models.Keys, []string{"z", "a", "b"}}, {c.Data.Agents.Kinds.Keys, []string{"opencode", "claude"}},
		{c.Data.Commands.Keys, []string{"zz", "aa", "mm"}}} {
		if !reflect.DeepEqual(k.got, k.want) {
			t.Errorf("keys = %q, want %q (a known key keeps its place, a new one is appended)", k.got, k.want)
		}
	}
	if m, _ := c.Model("z"); m.ID != "z2" {
		t.Errorf("models.z = %+v, want local.json's model", m)
	}
	got, _ := raw(c, ".commands")
	if want := "{\n  \"zz\": \"z\",\n  \"aa\": null,\n  \"mm\": {\n    \"cmd\": \"m\",\n    \"timeout\": 5\n  }\n}"; got != want {
		t.Errorf("config get .commands = %s, want %s", got, want)
	}
	if _, ok := c.Command("aa"); ok {
		t.Error("a null command is set")
	}
}

func TestGet(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":2},`+
		`"agents":{"roles":{"integrator":"opus:high"},"handoff_tokens":0}}`, "")
	for _, tc := range []struct {
		path, want string
		ok         bool
	}{
		{".project.agent_prefix", "pj", true},
		{".lanes.count", "2", true},
		{".agents.roles.integrator", "opus:high", true},
		{".agents.handoff_tokens", "0", true},
		{".agents.roles.leads", "", false},
		{".nope", "", false},
		{".project.agent_prefix.x", "", false},
		{".nightly.at", "", false},
	} {
		if got, ok := raw(c, tc.path); got != tc.want || ok != tc.ok {
			t.Errorf("get %s = %q, %v; want %q, %v", tc.path, got, ok, tc.want, tc.ok)
		}
	}
	if all, ok := c.Raw("."); !ok || !strings.HasPrefix(all, "{\n  \"version\"") {
		t.Errorf("get . = %.40q", all)
	}
}

func TestRolesAndAgentNames(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":1},`+
		`"agents":{"roles":{"reviewer":"opus","deep_dive":"sonnet:high","integrator":"opus"}}}`, "")
	for _, tc := range []struct{ role, lane, want string }{
		{"worker", "L-01", "pj-l-01"}, {"reviewer", "", "pj-rev"}, {"lead", "", "pj-lead"}, {"integrator", "", "pj-int"},
		{"nobody", "", ""},
	} {
		if got := c.AgentName(tc.role, tc.lane); got != tc.want {
			t.Errorf("AgentName(%s) = %q, want %q", tc.role, got, tc.want)
		}
	}
	if got, ok := c.Role("reviewer"); !ok || got.Agent != "pj-rev" || got.Type != "opus" || !got.Configured {
		t.Errorf("reviewer = %+v, %v", got, ok)
	}
	if got, _ := c.Role("deep_dive"); got.Type != "sonnet" || got.Effort != "high" {
		t.Errorf("deep_dive = %+v: a role ref names its model and effort", got)
	}
	if got := c.ReviewsDirSet(); got != "" {
		t.Errorf("ReviewsDirSet = %q, want none set", got)
	}
}

func TestAgentLookupPrecedence(t *testing.T) {
	root := writeProject(t, `{"version":2,"project":{"agent_prefix":"pj"},
		"lanes":{"dir":"../proj-wt","count":2},
		"agents":{"roles":{"lead":"opus:high","integrator":"sonnet","triage":"","deep_dive":"opus"}}}`, "")
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.LaneAgent("L-01"); got != "pj-l-01" { // derived only
		t.Errorf("LaneAgent = %#v", got)
	}
	if _, ok := c.AgentLookup("pj-advisor", ""); ok {
		t.Error("an optional role that is not configured is known")
	}
	wt := filepath.Join(filepath.Dir(root), "proj-wt")
	for name, want := range map[string]AgentInfo{
		"pj-l-01":       {Role: "worker", Lane: "L-01", Cwd: wt + "/L-01"},
		"pj-l-02":       {Role: "worker", Lane: "L-02", Cwd: wt + "/L-02"},
		"pj-l-02-drive": {Role: "driver", Lane: "L-02", Cwd: wt + "/L-02"},             // a lane's drive: its lane and worktree
		"pj-int":        {Role: "integrator", Type: "sonnet", Cwd: wt + "/integrator"}, // its role worktree
		"pj-lead":       {Role: "lead", Type: "opus", Effort: "high", Cwd: root},
		"pj-deep-dive":  {Role: "deep_dive", Type: "opus", Cwd: wt + "/deep_dive"}, // its role worktree
		"pj-triage":     {Role: "triage", Cwd: root},
	} {
		if got, ok := c.AgentLookup(name, ""); !ok || got != want {
			t.Errorf("AgentLookup(%q) = %+v, %v; want %+v", name, got, ok, want)
		}
	}
	if got, ok := c.AgentLookup("unknown", wt+"/L-02"); !ok || got.Role != "worker" || got.Lane != "L-02" {
		t.Errorf("cwd lane lookup = %+v, %v", got, ok)
	}
	if _, ok := c.AgentLookup("unknown", ""); ok {
		t.Error("unknown agent found")
	}
	if _, ok := c.AgentLookup("pj-l-03-drive", ""); ok {
		t.Error("the drive name of a lane the config does not have is known")
	}
	want := []string{"pj-l-01", "pj-l-01-drive", "pj-l-02", "pj-l-02-drive"}
	if got := c.Agents(); len(got) < len(want) || !reflect.DeepEqual(got[:len(want)], want) {
		t.Errorf("Agents = %v, want the lanes' workers and drives first: %v", got, want)
	}
	// the removed forms resolve to nothing: the compact lane alias (pj-l1), an unconfigured name (adv) and the bare
	// lane name (l-01).
	for _, name := range []string{"pj-l1", "adv", "l-01"} {
		if got, ok := c.AgentLookup(name, ""); ok {
			t.Errorf("AgentLookup(%q) = %+v; want unknown", name, got)
		}
	}
	// NamesOtherAgent: a label the config names other than the agent reserves the pane; the agent's own name, an
	// old alias and a person's label name nobody.
	for _, tc := range []struct {
		name, label string
		names       []string
		want        bool
	}{
		{"another lane's worker", "pj-l-02", []string{"pj-l-01"}, true},
		{"a role's agent", "pj-int", []string{"pj-l-01"}, true},
		{"a lane's drive agent", "pj-l-01-drive", []string{"pj-l-01"}, true},
		{"its own drive name", "pj-l-01-drive", []string{"pj-l-01-drive"}, false},
		{"its own name", "pj-l-01", []string{"pj-l-01"}, false},
		{"its own name, another agent's list", "pj-l-01", []string{"pj-l-02"}, true},
		{"an old alias", "pj-l1", []string{"pj-l-01"}, false},
		{"a person's label", "notes", []string{"pj-l-01"}, false},
		{"no label", "", []string{"pj-l-01"}, false},
	} {
		if got := c.NamesOtherAgent(tc.label, tc.names...); got != tc.want {
			t.Errorf("%s: NamesOtherAgent(%q, %v) = %v, want %v", tc.name, tc.label, tc.names, got, tc.want)
		}
	}
}

// A lane's agent (a worker, the owner's drive agent) starts with --strict-mcp-config, obor's MCP server and the
// project's approved .mcp.json servers, none of the user's. Every agent but a lead starts trimmed of the user's
// settings, each kind with its own switches (claude its settings file in place of the user's source; codex its three
// -c keys); a lead start carries none of them. A worker's, the drive agent's and the integrator's start runs no
// subagents (codex: one more -c key); a lead's and a read-only role's keeps them. The policy flags are the config's
// agents.kinds.<kind>.args (a seeded project's: UpgradeKindArgs), after the model; `"args": []` starts with none.
func TestLaunchArgs(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+models+`,"kinds":`+seededKinds+`}}`, "")
	if !slices.Equal(c.KindEntry("codex").Args, UpgradeKindArgs["codex"]) { // the precondition: a seeded config
		t.Fatalf("codex args = %q, want the seed", c.KindEntry("codex").Args)
	}
	opus, _ := c.Model("opus")
	luna, _ := c.Model("luna")
	deepseek, _ := c.Model("deepseek")
	none := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+models+
		`,"kinds":{"claude":{"args":[]},"codex":{"args":[]},"opencode":{"args":[]}}}}`, "")
	opusNone, _ := none.Model("opus")
	lunaNone, _ := none.Model("luna")
	deepseekNone, _ := none.Model("deepseek")
	for _, tc := range []struct {
		name string
		m    Model
		role string
		want string
	}{
		{"worker: strict, the settings file", opus, "worker",
			"--model opus --permission-mode auto --strict-mcp-config --setting-sources project,local --settings /state/settings/a.json"},
		{"drive agent: strict, the settings file too", opus, "driver",
			"--model opus --permission-mode auto --strict-mcp-config --setting-sources project,local --settings /state/settings/a.json"},
		{"lead: no settings file, no strict", opus, "lead", "--model opus --permission-mode auto"},
		{"integrator: no strict, the settings file", opus, "integrator",
			"--model opus --permission-mode auto --setting-sources project,local --settings /state/settings/a.json"},
		{"codex integrator: trimmed, no subagents", luna, "integrator", "--no-daemon -m gpt-6-luna -s workspace-write -a never -c check_for_update_on_startup=false -c history.persistence=none -c features.plugins=false -c features.apps=false -c skills.bundled.enabled=false -c agents.enabled=false"},
		{"codex worker: its kind's start, strict means nothing to it", luna, "worker",
			"--no-daemon -m gpt-6-luna -s workspace-write -a never -c check_for_update_on_startup=false -c history.persistence=none -c features.plugins=false -c features.apps=false -c skills.bundled.enabled=false -c agents.enabled=false"},
		{"codex lead: no trim", luna, "lead", "--no-daemon -m gpt-6-luna -s workspace-write -a never -c check_for_update_on_startup=false -c history.persistence=none"},
		{"codex reviewer: trimmed, subagents stay", luna, "reviewer",
			"--no-daemon -m gpt-6-luna -s workspace-write -a never -c check_for_update_on_startup=false -c history.persistence=none -c features.plugins=false -c features.apps=false -c skills.bundled.enabled=false"},
		{"opencode lead: --auto from the args", deepseek, "lead", "--standalone --auto"},
		{"args []: claude lead, no permission mode", opusNone, "lead", "--model opus"},
		{"args []: codex lead, no sandbox, approval or update check", lunaNone, "lead", "--no-daemon -m gpt-6-luna"},
		{"args []: opencode lead, no --auto", deepseekNone, "lead", "--standalone"},
	} {
		if got := strings.Join(launchArgs(t, tc.m, tc.role, ""), " "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if len(opus.Args) != 4 {
		t.Errorf("Launch changed the model's args: %q", opus.Args)
	}
}

// A configured agents.roles.<role>.subagents reaches the start: Model.Launch (LaunchOf's caller) sets
// agents.Start.NoSubagents from Config.Subagents, so codex carries -c agents.enabled=false exactly for a role
// whose subagents resolve off — a worker's and the integrator's configured true turns it off, a reviewer's
// configured false turns it on, and an unset role keeps the default rule.
func TestLaunchSubagentsConfigured(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+models+`,"kinds":`+seededKinds+`,`+
		`"roles":{"worker":{"subagents":true},"integrator":{"model":"luna","subagents":true},`+
		`"reviewer":{"subagents":false}}}}`, "")
	if !c.Subagents("worker") || !c.Subagents("integrator") || c.Subagents("reviewer") || !c.Subagents("lead") {
		t.Fatalf("precondition: Subagents worker=%v integrator=%v reviewer=%v lead=%v, want true true false true",
			c.Subagents("worker"), c.Subagents("integrator"), c.Subagents("reviewer"), c.Subagents("lead"))
	}
	luna, _ := c.Model("luna")
	for role, wantOff := range map[string]bool{"worker": false, "integrator": false, "reviewer": true, "lead": false} {
		args := strings.Join(launchArgs(t, luna, role, ""), " ")
		if got := strings.Contains(args, "agents.enabled=false"); got != wantOff {
			t.Errorf("%s start: agents.enabled=false present=%v, want %v: %q", role, got, wantOff, args)
		}
	}
}

// Lookup (obor config get) knows the unset fields of existing collection members, not invented members or Go names.
func TestLookupCollectionDefaults(t *testing.T) {
	t.Parallel()
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"commands":{"lint":{"cmd":"true"}},
		"merge":{"check":"make check","by_path":{"rules":[{"name":"go","paths":["**/*.go"]}]}},
		"agents":{"models":{"m":{"kind":"claude","id":"x"}},"kinds":{"claude":{"args":["--a"]}}},"lanes":{"count":1}}`, "")
	for _, tc := range []struct {
		path, want string
		known      bool
	}{
		{".mcp.jobs", "", false}, // removed: no field, so no such key
		{".commands.lint.heavy", "false", true},
		{`.commands["lint"].heavy`, "false", true},
		{".commands.lint.cmd", `"true"`, true},
		{".merge.check.heavy", "false", true}, // a fixed command given as a string
		{".merge.check.cmd", `"make check"`, true},
		{".merge.compile.cmd", `""`, true},
		{".agents.kinds.claude.job_note", `""`, true},
		{`.agents.kinds["claude"].job_note`, `""`, true},
		{".agents.models.m.kind", `"claude"`, true},
		{".merge.by_path.rules[0].full", "false", true},
		{".merge.by_path.rules.0.full", "false", true},
		{".merge.by_path.rules[0].also_on_full", "false", true},
		{".commands.nope.heavy", "", false},
		{".commands.lint.nope", "", false},
		{".agents.kinds.codex.args", "", false},
		{".agents.models.nope.kind", "", false},
		{".merge.by_path.rules[1].full", "", false},
		{".merge.by_path.rules[-1].full", "", false},
		{".commands.Keys", "", false},
		{".agents.models.M", "", false},
		{".project.agent_prefix.x", "", false},
	} {
		v, ok := c.Lookup(tc.path)
		if ok != tc.known || (ok && string(v) != tc.want) {
			t.Errorf("Lookup(%s) = %s, %v; want %s, %v", tc.path, v, ok, tc.want, tc.known)
		}
	}
}

// A string role row answers a get below it as an object row with only its model does: .model is the ref, .effort
// the ref's effort, another field (subagents, unset on both) the same Lookup and Raw result.
func TestRoleRowStringAndObjectGetTheSame(t *testing.T) {
	t.Parallel()
	stringRow := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{"roles":{"lead":"opus:high"}}}`, "")
	objectRow := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{"roles":{"lead":{"model":"opus:high"}}}}`, "")
	for _, tc := range []struct {
		field      string
		wantGet    string
		wantLookup string
		wantRaw    string
		getOK      bool
	}{
		{".model", `"opus:high"`, `"opus:high"`, "opus:high", true},
		{".effort", `"high"`, `"high"`, "high", true},
		{".subagents", "", "null", "", false},
	} {
		path := "agents.roles.lead" + tc.field
		for name, c := range map[string]*Config{"a string row": stringRow, "an object row": objectRow} {
			got, getOK := c.Get(path)
			if getOK != tc.getOK || (getOK && string(got) != tc.wantGet) {
				t.Errorf("%s: Get(%s) = %s, %v; want %s, %v", name, path, got, getOK, tc.wantGet, tc.getOK)
			}
			lv, lok := c.Lookup(path)
			if !lok || string(lv) != tc.wantLookup {
				t.Errorf("%s: Lookup(%s) = %s, %v; want %s, true", name, path, lv, lok, tc.wantLookup)
			}
			rv, rok := c.Raw(path)
			wantRawOK := tc.wantRaw != ""
			if rv != tc.wantRaw || rok != wantRawOK {
				t.Errorf("%s: Raw(%s) = %q, %v; want %q, %v", name, path, rv, rok, tc.wantRaw, wantRawOK)
			}
		}
	}
}

// TaskIDOK and TaskFromBranch (from package lanes) follow project.task_id_pattern and lanes.task_branch; TaskBranch is
// TaskFromBranch's inverse.
func TestTaskFromBranch(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj","task_id_pattern":"TK[0-9]+"},`+
		`"lanes":{"task_branch":"wip/{id}-lane"}}`, "")
	if c.TaskFromBranch("wip/TK12-lane") != "TK12" || c.TaskFromBranch("wip/T-12-lane") != "" ||
		c.TaskFromBranch("task/TK12") != "" {
		t.Error("TaskFromBranch")
	}
	if got := c.TaskBranch("TK12"); got != "wip/TK12-lane" || c.TaskFromBranch(got) != "TK12" {
		t.Errorf("TaskBranch(TK12) = %q, want the template's branch and back (T-896)", got)
	}
	if !c.TaskIDOK("TK1") || c.TaskIDOK("TK1x") || c.TaskIDOK("xTK1") || c.TaskIDOK("TK1\n") {
		t.Error("TaskIDOK matches a whole id only")
	}
	if bad := load(t, `{"version":2,"project":{"agent_prefix":"pj","task_id_pattern":"("}}`, ""); bad.TaskIDOK("(") {
		t.Error("a pattern that does not compile matches nothing")
	}
}

// a lane's env is the generic fact OBOR_LANE_CPUS (slots.lane_cpus) and the project's lanes.env, its
// {cpus} replaced by that budget, names in order; a project without lane_env gets the fact alone (no Go names), and a
// value with no placeholder is kept as it is.
func TestLaneEnv(t *testing.T) {
	for _, c := range []struct {
		name, config string
		want         []string
	}{
		{"no lane_env: the fact alone", `{"version":2}`, []string{"OBOR_LANE_CPUS=2"}},
		{"lane_cpus 3", `{"version":2,"lanes":{"cpus":3}}`, []string{"OBOR_LANE_CPUS=3"}},
		{"a template", `{"version":2,"lanes":{"env":{"GOFLAGS":"-p={cpus} -trimpath","GOMAXPROCS":"{cpus}"}}}`,
			[]string{"OBOR_LANE_CPUS=2", "GOFLAGS=-p=2 -trimpath", "GOMAXPROCS=2"}},
		{"a template on lane_cpus 3", `{"version":2,"lanes":{"cpus":3,"env":{"X":"-p={cpus}"}}}`,
			[]string{"OBOR_LANE_CPUS=3", "X=-p=3"}},
		{"no placeholder: kept as it is", `{"version":2,"lanes":{"env":{"CGO_ENABLED":"0"}}}`,
			[]string{"OBOR_LANE_CPUS=2", "CGO_ENABLED=0"}},
		{"the placeholder twice", `{"version":2,"lanes":{"env":{"X":"{cpus}/{cpus}"}}}`,
			[]string{"OBOR_LANE_CPUS=2", "X=2/2"}},
	} {
		if got := LaneEnv(load(t, c.config, "")); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: LaneEnv = %q, want %q", c.name, got, c.want)
		}
	}
	if got := LaneEnv(nil); !reflect.DeepEqual(got, []string{"OBOR_LANE_CPUS=2"}) {
		t.Errorf("nil config: LaneEnv = %q, want the fact alone", got)
	}
}

// a var of the start's kind env that lanes.env also names takes the config's value: obor merges nothing
// into it (the config line is the policy).
func TestWithLaneEnv(t *testing.T) {
	cfg := load(t, `{"version":2,"lanes":{"env":{"GOFLAGS":"-p={cpus}"}}}`, "")
	got := WithLaneEnv(map[string]string{"GOFLAGS": "-mod=mod", "KEEP": "1"}, cfg)
	want := map[string]string{"GOFLAGS": "-p=2", "KEEP": "1", "OBOR_LANE_CPUS": "2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("WithLaneEnv = %q, want %q", got, want)
	}
	if vars := map[string]string{"GOFLAGS": "-mod=mod"}; WithLaneEnv(vars, nil)["GOFLAGS"] != "-mod=mod" {
		t.Error("no config: the kind env's own var stays")
	}
}

// lanes.env's names are env names and {cpus} its one placeholder: an unknown {…} or a name that is no env
// name fails validate, a value with no placeholder is fine.
func TestLaneEnvValidate(t *testing.T) {
	for _, c := range []struct {
		name  string
		env   string
		fails []string
	}{
		{name: "the template", env: `{"GOMAXPROCS": "{cpus}", "GOFLAGS": "-p={cpus} -trimpath"}`},
		{name: "no placeholder", env: `{"CGO_ENABLED": "0"}`},
		{name: "an unknown placeholder", env: `{"GOFLAGS": "-p={tests}"}`,
			fails: []string{`FAIL .lanes.env.GOFLAGS: unknown placeholder {tests}: the one placeholder is {cpus} (lanes.cpus)`}},
		{name: "a name that is no env name", env: `{"GO FLAGS": "-p={cpus}"}`,
			fails: []string{`FAIL .lanes.env["GO FLAGS"]: is no env name: letters, digits and _ only, not starting with a digit, got "GO FLAGS"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cfg := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"env":`+c.env+`}}`, "")
			_, all := cfg.Validate(noGit)
			var fails []string
			for _, f := range all {
				if strings.HasPrefix(f, "FAIL .lanes.env") {
					fails = append(fails, f)
				}
			}
			if !slices.Equal(fails, c.fails) {
				t.Errorf("validate = %q, want %q", fails, c.fails)
			}
		})
	}
}

// obor config validate refuses a negative lanes.count, and the load one that is no number; neither, nor no lanes key,
// is a lane; LaneName is L-NN, wider past 99.
func TestLanesCountRefused(t *testing.T) {
	neg := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":-1}}`, "")
	var fails []string
	_, all := neg.Validate(noGit)
	for _, f := range all {
		if strings.HasPrefix(f, "FAIL .lanes") {
			fails = append(fails, f)
		}
	}
	want := []string{"FAIL .lanes.count: must be a non-negative integer (how many lanes), got -1"}
	if !slices.Equal(fails, want) || len(neg.Lanes()) != 0 {
		t.Errorf("a negative count: validate %q, lanes %v; want %q, none", fails, neg.Lanes(), want)
	}
	if _, err := Load(writeProject(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":"two"}}`, "")); err == nil ||
		!strings.Contains(err.Error(), "lanes.count") {
		t.Errorf("a count that is no number: load %v, want an error naming lanes.count", err)
	}
	if none := load(t, `{"version":2,"project":{"agent_prefix":"pj"}}`, ""); len(none.Lanes()) != 0 {
		t.Errorf("no lanes key: %d lanes", len(none.Lanes()))
	}
	if LaneName(12) != "L-12" || LaneName(100) != "L-100" {
		t.Errorf("LaneName: %s %s", LaneName(12), LaneName(100))
	}
}

// project.name holds no comma (the --all cursor list cannot carry one): validate refuses it, naming
// project.name and the rename; a name with a space or "=" is fine.
func TestProjectNameCommaRefused(t *testing.T) {
	for _, c := range []struct {
		name  string
		fails []string
	}{
		{name: "a,b", fails: []string{`FAIL .project.name: a project name holds no comma, got "a,b": rename it (obor setup rename)`}},
		{name: "My Game"},
		{name: "a=b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cfg := load(t, `{"version":2,"project":{"name":`+Compact(c.name)+`,"agent_prefix":"pj"}}`, "")
			if cfg.Name() != c.name {
				t.Fatalf("precondition: name = %q, want %q", cfg.Name(), c.name)
			}
			_, all := cfg.Validate(noGit)
			var fails []string
			for _, f := range all {
				if strings.HasPrefix(f, "FAIL .project.name") {
					fails = append(fails, f)
				}
			}
			if !slices.Equal(fails, c.fails) {
				t.Errorf("validate = %q, want %q", fails, c.fails)
			}
		})
	}
}

// IsOwnWorktreeName: a lane name (configured or beyond lanes.count), a table role's worktree name and the merge
// scratch are obor's own; a stranger's directory (or a malformed lane name) is not.
func TestIsOwnWorktreeName(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"count":4}}`, "")
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"L-01", true}, {"L-04", true}, {"L-07", true}, {"L-100", true}, // configured and beyond the count
		{"integrator", true}, {"reviewer", true}, {"deep_dive", true}, // table role worktrees
		{"merge", true}, // the merge scratch
		{"my-feature", false}, {"L-", false}, {"L-01x", false}, {"l-01", false}, {"", false},
	} {
		if got := c.IsOwnWorktreeName(tc.name); got != tc.want {
			t.Errorf("IsOwnWorktreeName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// obor config validate refuses lanes.list, naming the key and lanes.count in its place; the loaders drop it as any
// unknown key (no lanes from it).
func TestLanesListIsRefused(t *testing.T) {
	root := writeProject(t, `{"version":2,"project":{"agent_prefix":"pj"},"lanes":{"list":[{"name":"L-01","keep_agent":true}]}}`, "")
	cfg, fails, err := LoadForValidate(root)
	if err != nil || cfg == nil {
		t.Fatalf("LoadForValidate: %v", err)
	}
	want := []string{"FAIL .lanes.list: retired: use lanes.count (how many lanes) (.obor/config.json)"}
	if !slices.Equal(fails, want) {
		t.Errorf("validate %q, want %q", fails, want)
	}
	if n := len(cfg.Lanes()); n != 0 {
		t.Errorf("lanes %v, want none (the list dropped)", cfg.Lanes())
	}
}

// obor config validate refuses project.terminal, naming the key and the state that holds the terminal kind in its
// place; the loaders drop it as any unknown key (the terminal kind stays the recorded one, else the default).
func TestProjectTerminalIsRefused(t *testing.T) {
	root := writeProject(t, `{"version":2,"project":{"agent_prefix":"pj","terminal":"rex"}}`, "")
	cfg, fails, err := LoadForValidate(root)
	if err != nil || cfg == nil {
		t.Fatalf("LoadForValidate: %v", err)
	}
	want := []string{"FAIL .project.terminal: retired: use the terminal kind is recorded in .obor/state/terminal-kind " +
		"(obor init, obor lead) (.obor/config.json)"}
	if !slices.Equal(fails, want) {
		t.Errorf("validate %q, want %q", fails, want)
	}
	if got := cfg.TerminalKind(); got != "herdr" {
		t.Errorf("TerminalKind %q, want the default herdr", got)
	}
}

// isGitRepo reads a repository checkout from its files: a .git git dir, a .git gitdir file (a linked worktree or
// separate git dir), or a bare git dir at root; a plain directory, an empty .git or a bad marker is none.
func TestIsGitRepoReadsFiles(t *testing.T) {
	write := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name   string
		layout func(t *testing.T, root string)
		want   bool
	}{
		{"main checkout", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
			if err := os.MkdirAll(filepath.Join(root, ".git", "objects"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"bare git dir", func(t *testing.T, root string) {
			write(t, filepath.Join(root, "HEAD"), "ref: refs/heads/main\n")
			if err := os.MkdirAll(filepath.Join(root, "objects"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"linked worktree", func(t *testing.T, root string) {
			admin := filepath.Join(root, ".git", "worktrees", "L-01")
			write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
			if err := os.MkdirAll(filepath.Join(root, ".git", "objects"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(root, "wt", ".git"), "gitdir: "+admin+"\n")
			write(t, filepath.Join(admin, "commondir"), "../..\n")
			write(t, filepath.Join(admin, "HEAD"), "ref: refs/heads/task/T-1\n")
		}, true},
		{"plain dir", func(t *testing.T, root string) {}, false},
		{"empty .git dir", func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"bad .git file", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".git"), "not a gitdir file\n")
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			c.layout(t, root)
			dir := root
			if _, err := os.Stat(filepath.Join(root, "wt", ".git")); err == nil {
				dir = filepath.Join(root, "wt")
			}
			if got := isGitRepo(dir); got != c.want {
				t.Errorf("isGitRepo(%s) = %v, want %v", dir, got, c.want)
			}
		})
	}
}
