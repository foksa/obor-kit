package config

import (
	"slices"
	"strings"
	"testing"

	"obor/internal/agents"
)

// models is an agents.models member naming one model of each kind and two more of codex: what the tests below start.
const models = `"models":{"opus":{"kind":"claude","id":"opus"},"deepseek":{"kind":"opencode","id":"opencode-go/deepseek-v4.1-flash"},` +
	`"terra":{"kind":"codex","id":"gpt-6.1-terra"},"sol":{"kind":"codex","id":"gpt-6.1-sol"},"luna":{"kind":"codex","id":"gpt-6-luna"}}`

// seededKinds is agents.kinds as obor init writes it: each seeded kind's args (UpgradeKindArgs).
const seededKinds = `{"agy":{"args":["--settings","{\"agentMode\":\"auto\"}"]},` +
	`"claude":{"args":["--permission-mode","auto"]},` +
	`"codex":{"args":["-s","workspace-write","-a","never","-c","check_for_update_on_startup=false","-c","history.persistence=none"]},` +
	`"opencode":{"args":["--auto"]}}`

// a model name resolves from agents.models only: with no entry no name is a model (a name obor init's starter list
// has too); each entry resolves to its kind, its id as the kind takes it (claude --model, codex -m, opencode --model)
// and no other args (agents.kinds.<kind>.args come after; a kind's start adds its own fixed flags), in config order.
func TestModelsResolveFromConfigOnly(t *testing.T) {
	none := load(t, `{"version":2,"project":{"agent_prefix":"pj"}}`, "")
	for _, name := range []string{"opus", "sonnet", "deepseek", "terra"} {
		if m, ok := none.Model(name); ok {
			t.Errorf("Model(%s) with no agents.models = %+v, want no model", name, m)
		}
	}
	if got := none.ModelNames(); len(got) != 0 {
		t.Errorf("ModelNames with no agents.models = %q, want none", got)
	}
	// a version or a variant is one more entry, its id verbatim; model "" starts the kind without a model.
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+strings.TrimSuffix(models, "}")+
		`,"opus-1m":{"kind":"claude","id":"opus[1m]"},"muse":{"kind":"opencode","id":""},"bare":{"id":"x"}}}}`, "")
	for _, tc := range []struct {
		name, kind, id string
		args           []string
	}{
		{"opus", "claude", "opus", []string{"--model", "opus"}},
		{"opus-1m", "claude", "opus[1m]", []string{"--model", "opus[1m]"}},
		{"muse", "opencode", "", []string{}},
		{"deepseek", "opencode", "opencode-go/deepseek-v4.1-flash", []string{"--model", "opencode-go/deepseek-v4.1-flash"}},
		{"terra", "codex", "gpt-6.1-terra", []string{"-m", "gpt-6.1-terra"}},
	} {
		m, ok := c.Model(tc.name)
		if !ok || m.Name != tc.name || m.Kind != tc.kind || m.ID != tc.id || !slices.Equal(m.Args, tc.args) {
			t.Errorf("Model(%s) = %+v, %v; want kind %s, id %s, args %q", tc.name, m, ok, tc.kind, tc.id, tc.args)
		}
	}
	for _, name := range []string{"sonnet", "bare"} { // no entry; an entry with no kind
		if m, ok := c.Model(name); ok {
			t.Errorf("Model(%s) = %+v, want no model", name, m)
		}
	}
	if got := c.ModelNames(); !slices.Equal(got, []string{"opus", "deepseek", "terra", "sol", "luna", "opus-1m", "muse", "bare"}) {
		t.Errorf("ModelNames = %q, want agents.models' names in config order", got)
	}
}

// the effort of a model ref is its kind's own flag at start (claude --effort, codex -c
// model_reasoning_effort=), each kind's own values (OpenCode's, a plugin kind: TestOpencodeModelEffort).
func TestModelEffortPerKind(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+models+`}}`, "")
	for _, tc := range []struct {
		model, effort, inArgs string
	}{
		{"opus", "high", "--effort high"},
		{"terra", "xhigh", "-c model_reasoning_effort=xhigh"},
		{"terra", "max", "-c model_reasoning_effort=max"},
		{"terra", "ultra", "-c model_reasoning_effort=ultra"},
	} {
		m, _ := c.Model(tc.model)
		if err := c.CheckModelRef(tc.model + ":" + tc.effort); err != nil {
			t.Errorf("%s:%s refused: %v", tc.model, tc.effort, err)
		}
		if got := strings.Join(launchArgs(t, m, "lead", tc.effort), " "); !strings.Contains(got, tc.inArgs) {
			t.Errorf("%s at %s: args %q, want %q in them", tc.model, tc.effort, got, tc.inArgs)
		}
		if got := strings.Join(launchArgs(t, m, "lead", ""), " "); strings.Contains(got, "effort") {
			t.Errorf("%s with no effort: args %q set one (the kind's default stands)", tc.model, got)
		}
	}
	for ref, refusal := range map[string]string{
		"opus:minimal": `effort "minimal" is not one of the efforts claude --help lists`,
		"luna:minimal": `effort "minimal" is not one of the efforts codex debug models lists (low, medium, high, xhigh, max)`,
	} {
		if err := c.CheckModelRef(ref); err == nil || !strings.Contains(err.Error(), refusal) {
			t.Errorf("CheckModelRef(%s) = %v, want %q", ref, err, refusal)
		}
	}
}

// kinds.<kind>.args are appended after the model, to every model of the kind and no other; a model's work job carries
// its kind's own note and a config's agents.kinds.<kind>.job_note, the kind's first.
func TestKindsArgsAppended(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},
		"agents":{`+models+`,"kinds":{"claude":{"args":["--strict-mcp-config"],"job_note":"Quote failures only."},
		"opencode":{"job_note":"Ask when unsure."},
		"codex":{"args":["-c","sandbox_workspace_write.network_access=true"]}}}}`, "")
	opus, _ := c.Model("opus")
	if want := []string{"--model", "opus", "--strict-mcp-config"}; !slices.Equal(opus.Args, want) {
		t.Errorf("opus args = %q, want %q", opus.Args, want)
	}
	if opus.PromptExtra != "Quote failures only." {
		t.Errorf("opus job note = %q", opus.PromptExtra)
	}
	sol, _ := c.Model("sol")
	if want := []string{"-m", "gpt-6.1-sol", "-c", "sandbox_workspace_write.network_access=true"}; !slices.Equal(sol.Args, want) {
		t.Errorf("sol args = %q, want %q", sol.Args, want)
	}
	if sol.PromptExtra != "" {
		t.Errorf("sol job note = %q, want none (claude's is claude's)", sol.PromptExtra)
	}
	ds, _ := c.Model("deepseek")
	if slices.Contains(ds.Args, "--strict-mcp-config") {
		t.Errorf("deepseek args = %q: another kind's args", ds.Args)
	}
	oc, ok := c.Kind("opencode")
	if note := agents.JobNoteOf(oc); !ok || note == "" || ds.PromptExtra != note+"\n\nAsk when unsure." {
		t.Errorf("deepseek job note = %q, want opencode's note %q then the config's", ds.PromptExtra, note)
	}
}

// a ref naming no model, or an effort its kind rejects, is refused with the config's names.
func TestUnknownModelRefused(t *testing.T) {
	c := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{"models":{"muse":{"kind":"opencode","id":""},`+
		`"sol":{"kind":"codex","id":"gpt-6.1-sol"}}}}`, "")
	if _, ok := c.Model("gpt"); ok {
		t.Error("Model(gpt) is known")
	}
	for ref, refusal := range map[string]string{
		"gpt":       `"gpt" is not a model (agents.models: muse, sol)`,
		"gpt:high":  `"gpt" is not a model (agents.models: muse, sol)`,
		"opus:high": `"opus" is not a model (agents.models: muse, sol)`,
		"deepseek":  `"deepseek" is not a model (agents.models: muse, sol)`,
		"sol:":      "names no effort after the colon",
		"sol:turbo": `effort "turbo" is not one of the efforts codex debug models lists (low, medium, high, xhigh, max, ultra)`,
	} {
		err := c.CheckModelRef(ref)
		if err == nil {
			t.Errorf("CheckModelRef(%s) passed, want %q", ref, refusal)
			continue
		}
		if strings.HasPrefix(refusal, `"`) && err.Error() != refusal || !strings.Contains(err.Error(), refusal) {
			t.Errorf("CheckModelRef(%s) = %v, want %q", ref, err, refusal)
		}
	}
	empty := load(t, `{"version":2,"project":{"agent_prefix":"pj"}}`, "")
	if err := empty.CheckModelRef("gpt"); err == nil ||
		err.Error() != `"gpt" is not a model (agents.models: none)` {
		t.Errorf("CheckModelRef(gpt) with no agents.models = %v, want none listed", err)
	}
	if err := empty.CheckModelRef("opus"); err == nil ||
		err.Error() != `"opus" is not a model (agents.models: none)` {
		t.Errorf("CheckModelRef(opus) with no agents.models = %v, want none listed", err)
	}
}

// Subagents resolves agents.roles.<role>.subagents: unset (a string row, or no row) is the default rule (a worker,
// the drive agent and the integrator run none; a lead's, a read-only role's and a custom role's keep them); false
// turns a role's off, true a default-off role's on.
func TestSubagents(t *testing.T) {
	unset := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+models+
		`,"roles":{"worker":"opus","buddy":"opus"}}}`, "")
	for role, want := range map[string]bool{
		"worker": false, "driver": false, "integrator": false,
		"lead": true, "reviewer": true, "deep_dive": true, "buddy": true,
	} {
		if got := unset.Subagents(role); got != want {
			t.Errorf("unset Subagents(%s) = %v, want %v", role, got, want)
		}
	}
	set := load(t, `{"version":2,"project":{"agent_prefix":"pj"},"agents":{`+models+
		`,"roles":{"worker":{"subagents":true},"integrator":{"model":"opus","subagents":true},`+
		`"reviewer":{"subagents":false},"lead":{"model":"opus","subagents":false},`+
		`"buddy":{"model":"opus","subagents":false}}}}`, "")
	for role, want := range map[string]bool{
		"worker": true, "integrator": true, "reviewer": false, "lead": false, "buddy": false,
		"driver": false, // no row: the default stands
	} {
		if got := set.Subagents(role); got != want {
			t.Errorf("set Subagents(%s) = %v, want %v", role, got, want)
		}
	}
	var none *Config
	if none.Subagents("worker") || !none.Subagents("lead") {
		t.Errorf("no config: Subagents(worker)=%v (lead %v), want the default rule", none.Subagents("worker"), none.Subagents("lead"))
	}
}

// stateNamed is a start's state writer that writes nothing: the file's path is /state/<name>.
func stateNamed(name string, _ []byte) (string, error) { return "/state/" + name, nil }

// launchArgs is m.Launch's args of a start of agent a with no kit, dir, write dirs or prompt (the type's
// launch args; a start file is named in /state, not written); an error fails the test.
func launchArgs(t *testing.T, m Model, role, effort string) []string {
	t.Helper()
	// no user dir: a kind reads none of the developer's own files
	noHome := func(string) string { return "" }
	l, err := m.Launch(role, agents.Start{Agent: "a", Effort: effort, WriteState: stateNamed, Env: noHome})
	if err != nil {
		t.Fatalf("Launch(%s, %s): %v", role, effort, err)
	}
	return l.Args
}
