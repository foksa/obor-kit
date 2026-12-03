package config

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"obor/internal/agents"
	"obor/internal/roles"
)

// The models: the config names a model with its effort, `<model>[:<effort>]` (a model ref), in difficulty
// levels, roles, agents and a spec's Model: line. A model is agents.models.<name> {kind, id}, the one place a name
// resolves; what starts it is its model id as the kind takes it (agents.Kinds.ModelArgs), then kinds.<kind>.args (a
// kind's start adds its own fixed flags). The effort is the kind's own flag (agents.Start.Effort).

// NamedModel is one agents.models entry with its name: the kind and the model id the kind starts it with.
type NamedModel struct{ Name, Kind, ID string }

// Member is e as one member of agents.models, ready to paste: "opus": {"kind": "claude", "id": "opus"}.
func (e NamedModel) Member() string {
	return fmt.Sprintf("%s: {\"kind\": %s, \"id\": %s}", Compact(e.Name), Compact(e.Kind), Compact(e.ID))
}

// UpgradeModels are the entries `obor setup agents` adds for a name the config's levels or roles name without an
// agents.models entry (UpgradeEntries), the kind it gives an existing entry with no kind (KindFills), and the entry an
// unknown-model refusal quotes ready to paste (UnknownModel). No name resolves from it. The list is frozen: it holds
// the former built-in models as they were, and a starter model's bump (internal/setup's StarterModels) leaves it.
var UpgradeModels = []NamedModel{
	{"opus", "claude", "opus"},
	{"sonnet", "claude", "sonnet"},
	{"haiku", "claude", "haiku"},
	{"fable", "claude", "fable"},
	{"deepseek", "opencode", "opencode-go/deepseek-v4.1-flash"},
	{"terra", "codex", "gpt-6.1-terra"},
	{"sol", "codex", "gpt-6.1-sol"},
	{"luna", "codex", "gpt-6-luna"},
}

// UpgradeEntries are the UpgradeModels the config's levels or roles name (UsedModels) that agents.models lacks, in
// UpgradeModels' order: what `obor setup agents` adds.
func (c *Config) UpgradeEntries() []NamedModel {
	used := c.UsedModels()
	var out []NamedModel
	for _, e := range UpgradeModels {
		if _, has := c.Data.Agents.Models.M[e.Name]; !has && slices.Contains(used, e.Name) {
			out = append(out, e)
		}
	}
	return out
}

// KindFills are the UpgradeModels entries an existing agents.models entry has without a kind, in UpgradeModels' order:
// what `obor setup agents` gives its former kind, its id and every other member kept. c is the shared config
// (LoadMain): only the entries .obor/config.json has are filled, and an explicit kind is left as it is.
func (c *Config) KindFills() []NamedModel {
	var out []NamedModel
	for _, e := range UpgradeModels {
		if m, ok := c.Data.Agents.Models.M[e.Name]; ok && m.Kind == "" {
			out = append(out, e)
		}
	}
	return out
}

// SeedFlag is one policy flag of a seeded kind's args (UpgradeKindArgs): Value is the flag and its value as the seed
// writes them, Flags the spellings that set it in a project's args list, ConfigKey the -c key an args list sets instead
// (Codex's sandbox_mode, approval_policy, check_for_update_on_startup), and FileKey the key of the CLI's project config
// file (SeedProjectFile) that sets it too, dotted (Claude's permissions.defaultMode). Without is what the CLI does when
// none of them sets it.
type SeedFlag struct {
	Value     []string
	Flags     []string
	ConfigKey string
	FileKey   string
	Without   string
}

// SeedFlags are the policy flags of each seeded kind, in UpgradeKindArgs' order: the permission, approval and sandbox
// flags an unattended agent needs, Codex's update check off, and agy's settings (its mode auto). KindArgsWarnings reads
// them for a project's own args list; nothing else does.
var SeedFlags = map[string][]SeedFlag{
	"agy": {{Value: []string{"--settings", `{"agentMode":"auto"}`}, Flags: []string{"--settings"},
		Without: "agy keeps its own agent mode instead of auto"}},
	"claude": {{Value: []string{"--permission-mode", "auto"}, Flags: []string{"--permission-mode"},
		FileKey: "permissions.defaultMode", Without: "Claude asks for permission, and an unattended agent sits on the prompt"}},
	"codex": {
		{Value: []string{"-s", "workspace-write"}, Flags: []string{"-s", "--sandbox"}, ConfigKey: "sandbox_mode",
			FileKey: "sandbox_mode", Without: "Codex's default sandbox is read-only, so an agent cannot write its worktree"},
		{Value: []string{"-a", "never"}, Flags: []string{"-a", "--ask-for-approval"}, ConfigKey: "approval_policy",
			FileKey: "approval_policy", Without: "Codex asks for approval, and an unattended agent sits on the prompt"},
		{Value: []string{"-c", "check_for_update_on_startup=false"}, ConfigKey: "check_for_update_on_startup",
			FileKey: "check_for_update_on_startup", Without: "Codex's update check can hold a fresh start on its menu"},
	},
	"opencode": {{Value: []string{"--auto"}, Flags: []string{"--auto"},
		Without: "OpenCode asks for permission, and an unattended agent sits on the prompt"}},
}

// SeedProjectFile is the CLI's project config file whose key sets a seed flag (SeedFlag.FileKey), relative to the
// project root: a TOML file's top-level key, a JSON file's dotted key. A kind without a line has no file that sets one.
var SeedProjectFile = map[string]string{"claude": ".claude/settings.json", "codex": ".codex/config.toml"}

// UpgradeKindArgs are the agents.kinds.<kind>.args a project gets for a kit kind: the permission, approval and sandbox
// flags an unattended agent needs, Codex's update check off, and agy's settings (its mode auto): SeedFlags' values, in
// their order. Only setup reads it: `obor setup agents` writes a kind's seed when the config has a model of the kind
// and no args key (KindArgsFills; `"args": []` stays), `obor init` for each kind whose CLI is on PATH. No start reads
// it: a project's args are its config's.
var UpgradeKindArgs = func() map[string][]string {
	out := make(map[string][]string, len(SeedFlags))
	for kind, flags := range SeedFlags {
		var args []string
		for _, f := range flags {
			args = append(args, f.Value...)
		}
		out[kind] = args
	}
	return out
}()

// SeedKinds are the kinds of UpgradeKindArgs, sorted.
func SeedKinds() []string { return slices.Sorted(maps.Keys(UpgradeKindArgs)) }

// KindArgsFills are the kinds of UpgradeKindArgs (SeedKinds' order) that an agents.models entry of c names and whose
// agents.kinds.<kind> has no args key: what `obor setup agents` writes the seed for, and what launch.build refuses a
// typed start of. c is the shared config (LoadMain) for setup's fill, the merged one for config validate's warning.
func (c *Config) KindArgsFills() []string {
	var out []string
	for _, kind := range SeedKinds() {
		if c.Data.Agents.Kinds.M[kind].Args == nil && c.HasModelOf(kind) {
			out = append(out, kind)
		}
	}
	return out
}

// KindArgsLocal are the kinds of c's KindArgsFills that only .obor/local.json's models use: shared (config.json alone)
// has no model of the kind, so seeding it cannot make an agent of the kind start. The seed belongs in local.json.
func (c *Config) KindArgsLocal(shared *Config) []string {
	var out []string
	for _, kind := range c.KindArgsFills() {
		if !shared.HasModelOf(kind) {
			out = append(out, kind)
		}
	}
	return out
}

// KindArgsLocalNote is what config validate, launch.build and `obor setup agents` tell the owner of a kind whose model
// only .obor/local.json names and whose agents.kinds.<kind>.args key is absent: the seed to add there, or [] for none.
func KindArgsLocalNote(kind string) string {
	return "agents.kinds." + kind + ".args is absent, and its model is only in .obor/local.json: add " +
		Compact(UpgradeKindArgs[kind]) + " to .obor/local.json's agents.kinds." + kind + ".args (or [] for none)"
}

// KindArgsWarnings are the notes `obor config validate` and `obor setup agents` give a seeded kind that has a model and
// its own non-empty agents.kinds.<kind>.args list: each seed policy flag (SeedFlags) neither the list sets in any
// spelling nor the CLI's project config file (SeedProjectFile) sets, naming the flag, what the CLI does without it and
// the seed value to add. An absent key is KindArgsFills' note (setup fills it), and `"args": []` says none: neither
// warns here.
func (c *Config) KindArgsWarnings() []string {
	if c == nil || c.Root == "" {
		return nil
	}
	var out []string
	for _, kind := range SeedKinds() {
		args := c.KindEntry(kind).Args
		if len(args) == 0 || !c.HasModelOf(kind) {
			continue
		}
		file := c.seedProjectKeys(kind)
		for _, f := range SeedFlags[kind] {
			if seedFlagSet(args, f) || file[f.FileKey] {
				continue
			}
			value := Compact(strings.Join(f.Value, " "))
			w := "agents.kinds." + kind + ".args: no " + value + ": " + f.Without + "; add " + value
			if rel := SeedProjectFile[kind]; f.FileKey != "" {
				w += " or set " + f.FileKey + " in " + rel
			}
			out = append(out, w)
		}
	}
	return out
}

// seedFlagSet is whether args set the policy flag f: a flag spelling (f.Flags) alone, with =, with its value in the
// next word, or a short one with the value attached; or a -c/--config option whose key is f.ConfigKey, any spelling. The
// value is not compared: the project sets the flag and chose its value.
func seedFlagSet(args []string, f SeedFlag) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		for _, flag := range f.Flags {
			if a == flag || strings.HasPrefix(a, flag+"=") ||
				len(flag) == 2 && flag[0] == '-' && flag[1] != '-' && strings.HasPrefix(a, flag) && len(a) > 2 {
				return true
			}
		}
		if f.ConfigKey == "" {
			continue
		}
		if key, next := seedArgKey(args, i); key == f.ConfigKey {
			return true
		} else if next > i {
			i = next // the -c option's value word
		}
	}
	return false
}

// seedArgKey is the key a -c/--config option at args[i] sets ("" none): `-c key=value`, `--config key=value`,
// `-c=key=value`, `--config=key=value`, or the attached `-ckey=value`. next is the option's value word, when it is the
// next one.
func seedArgKey(args []string, i int) (key string, next int) {
	a := args[i]
	switch {
	case a == "-c" || a == "--config":
		if i+1 < len(args) {
			if key, _, ok := strings.Cut(args[i+1], "="); ok {
				return strings.TrimSpace(key), i + 1
			}
		}
	case strings.HasPrefix(a, "-c="), strings.HasPrefix(a, "--config="):
		_, rest, _ := strings.Cut(a, "=")
		key, _, _ := strings.Cut(rest, "=")
		return strings.TrimSpace(key), i
	case strings.HasPrefix(a, "-c") && len(a) > 2:
		key, _, _ := strings.Cut(strings.TrimPrefix(a[2:], "="), "=")
		return strings.TrimSpace(key), i
	}
	return "", i
}

// seedProjectKeys are the keys the CLI's project config file (SeedProjectFile) of a seeded kind sets, by their dotted
// parts: a TOML file's top-level key, a JSON file's key of an object. nil: the kind names no file, no file is there, or
// it does not parse (the kind's own config validate note names that).
func (c *Config) seedProjectKeys(kind string) map[string]bool {
	rel := SeedProjectFile[kind]
	if rel == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(c.Root, rel))
	if err != nil {
		return nil
	}
	var doc map[string]any
	if filepath.Ext(rel) == ".toml" {
		if _, err := toml.Decode(string(b), &doc); err != nil {
			return nil
		}
	} else {
		m, err := agents.JSONObject(b)
		if err != nil {
			return nil
		}
		doc = m
	}
	keys := map[string]bool{}
	addKeys(keys, "", doc)
	return keys
}

// addKeys adds every dotted key of doc to keys, objects by their parts.
func addKeys(keys map[string]bool, prefix string, doc map[string]any) {
	for k, v := range doc {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		keys[path] = true
		if m, ok := v.(map[string]any); ok {
			addKeys(keys, path, m)
		}
	}
}

// HasModelOf: an agents.models entry of c is of kind.
func (c *Config) HasModelOf(kind string) bool {
	for _, name := range c.Data.Agents.Models.Keys {
		if c.Data.Agents.Models.M[name].Kind == kind {
			return true
		}
	}
	return false
}

// KindEntry is agents.kinds.<kind>: Args are extra args for every start of that CLI, JobNote the text a config adds to
// every work job of the kind (a project rule belongs in the project's AGENTS.md; config validate warns of a note here,
// and the kind's own comes from the kind), Plugin makes it a plugin kind: the executable answering obor's kind
// protocol (docs/agents/kind-protocol.md), a path (relative: to the project root; KindCommand).
type KindEntry struct {
	Args    []string `json:"args,omitzero"`
	JobNote string   `json:"job_note,omitempty"`
	Plugin  string   `json:"plugin,omitempty"`
}

// KindEntry is agents.kinds.<name> (the zero entry when the config does not name it): its args and a config note for
// its work jobs.
func (c *Config) KindEntry(name string) KindEntry { return c.Data.Agents.Kinds.M[name] }

// KitKinds are the plugin kinds the kit links into itself, by name: the name of the kit binary each is answered under
// in process (plugin.Local). A kit kind needs no agents.kinds.<name>.plugin line: with none, or one naming that binary
// (or a path ending in it), obor answers it in process. Such a line is redundant (RedundantKitPlugin): config validate
// warns of it and `obor setup agents` removes it. Any other path replaces the kit kind and runs as any plugin kind.
var KitKinds = map[string]string{"agy": "obor-kind-agy", "claude": "obor-kind-claude", "codex": "obor-kind-codex",
	"opencode": "obor-kind-opencode", "pi": "obor-kind-pi"}

// RedundantKitPlugin is whether plugin is name's redundant line: the name of the kit binary a kit kind is answered
// under (KitKinds[name]), or a path whose base name is that. obor answers such a line's kind in process; config
// validate warns of it and `obor setup agents` removes it. Another path is a replacement and is kept.
func RedundantKitPlugin(name, plugin string) bool {
	bin, kit := KitKinds[name]
	return kit && plugin != "" && (plugin == bin || filepath.Base(plugin) == bin)
}

// KindCommand is agents.kinds.<name>.plugin as the command obor runs ("": name is no plugin kind of this config): a
// kit kind with no plugin, or a redundant one (its kit binary's name or a path ending in it), is that binary's name
// as it is (KitKinds: obor answers it in process), any other relative path relative to the project root.
func (c *Config) KindCommand(name string) string {
	cmd := c.Data.Agents.Kinds.M[name].Plugin
	switch {
	case cmd == "" || RedundantKitPlugin(name, cmd):
		return KitKinds[name]
	case filepath.IsAbs(cmd):
		return cmd
	default:
		return filepath.Join(c.Root, cmd)
	}
}

// PluginKinds are this config's plugin kinds: each agents.kinds.<name> with a plugin, in config order, then each kit
// kind it names no plugin for (KitKinds, sorted).
func (c *Config) PluginKinds() []string {
	var out []string
	for _, name := range c.Data.Agents.Kinds.Keys {
		if c.Data.Agents.Kinds.M[name].Plugin != "" {
			out = append(out, name)
		}
	}
	var kit []string
	for name := range KitKinds {
		if !slices.Contains(out, name) {
			kit = append(kit, name)
		}
	}
	slices.Sort(kit)
	return append(out, kit...)
}

// StateDir is the project's state dir (project.StateDir: config cannot import project).
func (c *Config) StateDir() string { return filepath.Join(c.Root, ".obor", "state") }

// buildKinds are this config's plugin kinds (PluginKinds, the kit's among them), each with the manifest obor setup
// agents cached: no process runs (every load, hooks included). A binary without the plugin package has none.
func (c *Config) buildKinds() agents.Kinds {
	if agents.Plugins == nil {
		return agents.Kinds{}
	}
	var ks []agents.Kind
	for _, name := range c.PluginKinds() {
		ks = append(ks, agents.Plugins.Kind(name, c.KindCommand(name), c.StateDir()))
	}
	return agents.WithPlugins(ks)
}

// NoConfigKinds are the kinds of no config (a nil or literal Config, a client given no kinds): the kit's kind a start
// with no type runs as (agents.Default) alone, with no state dir; a loaded config holds every kit kind. A binary without
// the plugin package has none.
func NoConfigKinds() agents.Kinds {
	if agents.Plugins == nil {
		return agents.Kinds{}
	}
	return agents.WithPlugins([]agents.Kind{agents.Plugins.Kind(agents.Default, KitKinds[agents.Default], "")})
}

// Kinds are the kinds this config runs: its plugin kinds, the kit's among them, built once at its load. A Config not
// loaded (a literal, or nil: no config) holds NoConfigKinds.
func (c *Config) Kinds() agents.Kinds {
	if c == nil || len(c.kinds.Names()) == 0 {
		return NoConfigKinds()
	}
	return c.kinds
}

// Kind is the kind name of this config (Kinds): a kit kind, or one of its own plugin kinds; ok false: no such kind.
func (c *Config) Kind(name string) (agents.Kind, bool) { return c.Kinds().Lookup(name) }

// ModelEntry is agents.models.<name>: Kind is the kind that starts it (required), ID the model id the kind takes,
// verbatim ("" starts the kind without a model: its own choice).
type ModelEntry struct {
	Kind string `json:"kind,omitempty"`
	ID   string `json:"id"`
}

// Model is a resolved model: what starts an agent of it. Name is the model's name in the config, ID the model id the
// kind starts ("": the kind's own choice), Args the full launch args (model, agents.kinds.<kind>.args),
// PromptExtra the job note its work jobs carry: the kind's own, then the config's agents.kinds.<kind>.job_note.
type Model struct {
	Name, Kind, ID string
	Args           []string
	PromptExtra    string
	kinds          agents.Kinds // the kinds of the config that resolved it (Config.Model; a literal: NoConfigKinds)
}

// ParseModelRef splits a model ref `<model>[:<effort>]`: the model's name and the effort ("": the kind's default).
func ParseModelRef(ref string) (model, effort string) {
	model, effort, _ = strings.Cut(ref, ":")
	return model, effort
}

// ModelRef is the ref of model with effort (ParseModelRef's inverse): the model alone without an effort or a model.
func ModelRef(model, effort string) string {
	if model == "" || effort == "" {
		return model
	}
	return model + ":" + effort
}

// Model resolves name from agents.models; ok false: the config has no entry of that name, or one with no kind
// (UnknownModel says which).
func (c *Config) Model(name string) (Model, bool) {
	e, ok := c.Data.Agents.Models.M[name]
	if !ok || e.Kind == "" {
		return Model{}, false
	}
	m := Model{Name: name, Kind: e.Kind, ID: e.ID, kinds: c.Kinds()}
	var args []string
	if m.ID != "" {
		if with, err := m.kinds.ModelArgs(m.Kind, args, m.ID); err == nil {
			args = with
		} else {
			args = append(args, "--model", m.ID)
		}
	}
	k := c.Data.Agents.Kinds.M[m.Kind]
	m.Args = append(args, k.Args...)
	var notes []string // the kind's own note first, then the config's
	if kn, ok := m.kinds.Lookup(m.Kind); ok {
		if note := agents.JobNoteOf(kn); note != "" {
			notes = append(notes, note)
		}
	}
	if k.JobNote != "" {
		notes = append(notes, k.JobNote)
	}
	m.PromptExtra = strings.Join(notes, "\n\n")
	return m, true
}

// ModelNames are the models this config knows: agents.models' names in config order.
func (c *Config) ModelNames() []string { return slices.Clone(c.Data.Agents.Models.Keys) }

// UnknownModel is why name resolves to no model (Config.Model): agents.models has no such entry — the message lists
// the names it has and, for a name of UpgradeModels, carries that entry ready to paste and names `obor setup agents`,
// which adds it — or its entry names no kind.
func (c *Config) UnknownModel(name string) error {
	if e, ok := c.Data.Agents.Models.M[name]; ok && e.Kind == "" {
		return fmt.Errorf("%s names no kind: set agents.models%s.kind (%s)", Compact(name), key(name),
			strings.Join(c.Kinds().Names(), ", "))
	}
	names := strings.Join(c.ModelNames(), ", ")
	if names == "" {
		names = "none"
	}
	err := fmt.Errorf("%s is not a model (agents.models: %s)", Compact(name), names)
	if i := slices.IndexFunc(UpgradeModels, func(e NamedModel) bool { return e.Name == name }); i >= 0 {
		err = fmt.Errorf("%v: add it to agents.models in .obor/config.json: %s (obor setup agents adds every former built-in name the config uses)",
			err, UpgradeModels[i].Member())
	}
	return err
}

// ModelDetail is ref as a table shows it after its name: " (<kind> <model id>, effort <effort>)", the model id left
// out when the kind picks its own and the effort when the ref names none; " (no such model)" for an unknown one.
func (c *Config) ModelDetail(ref string) string {
	name, effort := ParseModelRef(ref)
	m, ok := c.Model(name)
	if !ok {
		return " (no such model)"
	}
	detail := m.Kind
	if m.ID != "" {
		detail += " " + m.ID
	}
	if effort != "" {
		detail += ", effort " + effort
	}
	return " (" + detail + ")"
}

// CheckModelRef is why ref names no model of this config, or an effort its kind does not take (agents.Kinds.CheckEffort:
// the list its CLI states, else a plugin kind's cached manifest); nil when it is fine.
func (c *Config) CheckModelRef(ref string) error { return c.checkModelRef(ref, nil) }

// checkModelRef is CheckModelRef with the kinds of described in place of the config's (obor config validate: the
// plugin kinds as their describe just answered, not their cached manifests).
func (c *Config) checkModelRef(ref string, described map[string]agents.Kind) error {
	name, effort := ParseModelRef(ref)
	m, ok := c.Model(name)
	if !ok {
		return c.UnknownModel(name)
	}
	if strings.HasSuffix(ref, ":") {
		return fmt.Errorf("%s names no effort after the colon", Compact(ref))
	}
	check := func() error { return c.Kinds().CheckEffortArgs(m.Kind, m.ID, m.Args, effort) }
	if k, ok := described[m.Kind]; ok {
		check = func() error { return agents.CheckEffortOf(k, m.ID, m.Args, effort) }
	}
	if err := check(); err != nil {
		return fmt.Errorf("%s: %v", ref, err)
	}
	return nil
}

// Launch is a start of this model as its kind builds it (agents.StartOf: one call of a plugin kind): in, the
// launch boundary's complete start (kit, effort, dir, write dirs, the role's args, resume or first prompt, session, env,
// readers and writer), with the model's args, no settings and a lane's strictness. The args with effort: the kind sets
// it; a lane's agent starts strict (obor's MCP server and the project's approved .mcp.json servers, none of the user's).
// Every agent but a lead starts trimmed (agents.Start.TrimUser: the kind's default part of the user's own settings
// off, and the kind's own keys for a non-lead agent, Claude's Remote Control and auto memory off); a
// lead's start keeps the user's own settings untrimmed. A worker's, the owner's drive agent's and the integrator's
// start has its subagent tools off (agents.Start.NoSubagents); a lead's and a read-only role's keeps them. role is
// the agent's (roles.Role.Name; "": none). A kind obor has no bridge for: the args alone, no env. What the env does
// not set the start unsets (agents.Kinds.StartVars): an earlier OpenCode start's model never carries into another
// kind's.
// An error: the start cannot carry the effort, or a kind's start failed.
func (m Model) Launch(role string, in agents.Start) (agents.Launch, error) {
	k, ok := m.kinds.Lookup(m.Kind)
	if !ok {
		return agents.Launch{Args: append([]string(nil), m.Args...)}, nil
	}
	return m.LaunchOf(k, role, in)
}

// LaunchOf is Launch as the kind k builds it, k the model's kind as the start has it (agents.AsNow), not the
// config's.
func (m Model) LaunchOf(k agents.Kind, role string, in agents.Start) (agents.Launch, error) {
	in.Args, in.Settings, in.StrictMCP, in.TrimUser = m.Args, nil, roles.LaneBound(role), role != "lead"
	in.NoSubagents = roles.NoSubagents(role)
	return agents.StartOf(k, in)
}
