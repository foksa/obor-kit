package setup

// The starter models: what obor init writes into a new project's agents.models and agents.difficulty. Only init
// reads these lists; a project's models are its config's (config.Config.Model).

import (
	"slices"
	"strings"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/project"
)

// StarterModels are the models obor init writes for each kind whose CLI is on PATH, in this order.
var StarterModels = []config.NamedModel{
	{Name: "opus", Kind: "claude", ID: "opus"},
	{Name: "sonnet", Kind: "claude", ID: "sonnet"},
	{Name: "haiku", Kind: "claude", ID: "haiku"},
	{Name: "fable", Kind: "claude", ID: "fable"},
	{Name: "deepseek", Kind: "opencode", ID: "opencode-go/deepseek-v4.1-flash"},
	{Name: "terra", Kind: "codex", ID: "gpt-6.1-terra"},
	{Name: "sol", Kind: "codex", ID: "gpt-6.2-sol"},
	{Name: "luna", Kind: "codex", ID: "gpt-6-luna"},
}

// StarterDifficulty is each level's model refs as obor init writes them, before initDifficulty keeps only the Claude
// kind's: hard wants opus at effort high, simple the cheap models.
var StarterDifficulty = map[string][]string{
	"hard":   {"opus:high"},
	"medium": {"sonnet", "deepseek"},
	"simple": {"deepseek", "sonnet", "haiku"},
}

// ModelHint is a kind obor init writes no starter model for and the agents.models entry the summary names for it.
type ModelHint struct{ Kind, Entry, Note string }

// ModelHints are the kinds obor init writes no starter model for, in the summary's order: when the kind's CLI is on
// PATH and the config has no agents.models entry of that kind, init writes no model and the summary says which entry
// to add (Entry, in config form) and Note.
var ModelHints = []ModelHint{
	{Kind: "pi", Entry: `"pi-sonnet": {"kind": "pi", "id": "<provider>/<model>"}`, Note: "pi --list-models lists the ids"},
}

// initModels writes agents.models from StarterModels: the entries of each kind whose CLI is on PATH. A config with
// agents.models already is kept.
func (s *Setup) initModels() error {
	if len(s.cfg.ModelNames()) > 0 {
		return nil
	}
	var add []config.NamedModel
	for _, e := range StarterModels {
		if _, err := project.LookPath(s.Env.Get("PATH"), e.Kind); err == nil {
			add = append(add, e)
		}
	}
	if len(add) == 0 {
		return nil
	}
	if err := s.editConfig(func(doc []byte) (config.Write, error) { return config.AddModels(doc, add) }); err != nil {
		return err
	}
	return s.load()
}

// upgradeKindArgs is obor setup agents' kind args step: each seeded kind (config.UpgradeKindArgs) that a model of the
// shared config names and whose agents.kinds.<kind> has no args key gets the seed (config.Config.KindArgsFills), in
// .obor/config.json uncommitted. An args key the file has, `[]` too, is left as it is.
func (s *Setup) upgradeKindArgs() error {
	shared, err := config.LoadMain(s.root)
	if err != nil {
		return project.Failf("%v", err)
	}
	return s.seedKindArgs(shared.KindArgsFills(), ": commit it")
}

// warnLocalKindArgs is `obor setup agents`' note for a seeded kind whose model only .obor/local.json names and whose
// agents.kinds.<kind>.args key is absent: the shared seed step cannot reach it, so the note names local.json and the
// seed to add there (config.KindArgsLocal, config.KindArgsLocalNote).
func (s *Setup) warnLocalKindArgs() error {
	if s.cfg == nil || s.root == "" {
		return nil
	}
	shared, err := config.LoadMain(s.root)
	if err != nil {
		return project.Failf("%v", err)
	}
	for _, kind := range s.cfg.KindArgsLocal(shared) {
		s.say("WARN %s", config.KindArgsLocalNote(kind))
	}
	return nil
}

// initKindArgs is obor init's kind args step: each seeded kind (config.UpgradeKindArgs) whose CLI is on PATH and whose
// agents.kinds.<kind> in .obor/config.json has no args key gets the seed.
func (s *Setup) initKindArgs() error {
	shared, err := config.LoadMain(s.root)
	if err != nil {
		return project.Failf("%v", err)
	}
	var kinds []string
	for _, kind := range config.SeedKinds() {
		if _, err := project.LookPath(s.Env.Get("PATH"), kind); err == nil && shared.KindEntry(kind).Args == nil {
			kinds = append(kinds, kind)
		}
	}
	return s.seedKindArgs(kinds)
}

// seedKindArgs writes the seed args of kinds into .obor/config.json (config.SeedKindArgs) and reloads; none: nothing.
func (s *Setup) seedKindArgs(kinds []string, note ...string) error {
	if len(kinds) == 0 {
		return nil
	}
	if err := s.editConfig(func(doc []byte) (config.Write, error) { return config.SeedKindArgs(doc, kinds) },
		note...); err != nil {
		return err
	}
	return s.load()
}

// fallbackStarter is the starter entry (StarterModels) init adds when no agents.models entry is of the Claude kind: the
// model a role falls back to then.
const fallbackStarter = "opus"

// fallbackModel is the Claude model the roles fall back to, from shared (.obor/config.json): its first agents.models
// entry of the kind init requires (agents.Default), in config order. With none, the starter entry fallbackStarter,
// returned as add for the caller to write; a config that has an entry of that name of another kind fails naming
// roles and the entry to add under a name of its own.
func fallbackModel(shared *config.Config, roles []string) (name string, add *config.NamedModel, err error) {
	for _, n := range shared.ModelNames() {
		if m, ok := shared.Model(n); ok && m.Kind == agents.Default {
			return n, nil, nil
		}
	}
	e, ok := starterModel(fallbackStarter)
	if !ok {
		return "", nil, project.Failf("no starter entry for %s: a role falls back to it", fallbackStarter)
	}
	if _, taken := shared.Data.Agents.Models.M[e.Name]; taken {
		return "", nil, project.Failf("no %s model in agents.models for %s (init falls a role back to one) and %s names "+
			"another kind: add one to .obor/config.json, %s", agents.Default, strings.Join(roles, ", "), e.Name,
			config.NamedModel{Name: "<name>", Kind: e.Kind, ID: e.ID}.Member())
	}
	return e.Name, &e, nil
}

// starterModel is the StarterModels entry of name (ok false: none).
func starterModel(name string) (config.NamedModel, bool) {
	i := slices.IndexFunc(StarterModels, func(e config.NamedModel) bool { return e.Name == name })
	if i < 0 {
		return config.NamedModel{}, false
	}
	return StarterModels[i], true
}

// starterLevels is StarterDifficulty with only the Claude kind's models (agents.Default, which init requires on
// PATH), each level that keeps one.
func starterLevels(cfg *config.Config) map[string][]string {
	out := map[string][]string{}
	for level, listed := range StarterDifficulty {
		for _, ref := range listed {
			typ, _ := config.ParseModelRef(ref)
			if m, ok := cfg.Model(typ); ok && m.Kind == agents.Default {
				out[level] = append(out[level], ref)
			}
		}
	}
	return out
}
