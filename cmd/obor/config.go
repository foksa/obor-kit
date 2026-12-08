package main

import (
	"fmt"

	"obor/internal/config"
	"obor/internal/guard"
	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/spec"
)

// configCmd is `obor config [get <path> | validate]`: the effective config (config.json * local.json * defaults), one
// value (a string raw, anything else as JSON, null → nothing; FAIL on stderr and exit 1 when there is no such key), or
// the checks: WARN lines, then a FAIL line per problem (exit 1) or the OK line, which says when serve reads a change
// (config.ReloadLine). Exit 3 without .obor/config.json. validate checks the checkout it runs in (the merge guard runs
// it in the candidate's worktree); every other form reads the main checkout's config. validate is
// the one strict reader: a key this obor does not know is a FAIL line naming it (config.LoadForValidate),
// where every other command ignores it with a warning.
func configCmd(args []string) int {
	validate := len(args) == 1 && args[0] == "validate"
	var unknown []string
	load := load
	if validate {
		load = func() (*project.Repo, *config.Config, int) {
			return loadWith(func(root string) (cfg *config.Config, err error) {
				cfg, unknown, err = config.LoadForValidate(root)
				return cfg, err
			}, true)
		}
	}
	_, cfg, rc := load()
	if rc != 0 {
		return rc
	}
	bad := func() int { errf("%s", help.Usage("config")); return 2 }
	switch {
	case len(args) == 0:
		s, _ := cfg.Raw(".")
		fmt.Fprintln(out, s)
	case args[0] == "get":
		if len(args) != 2 {
			return bad()
		}
		if _, ok := cfg.Lookup(args[1]); !ok {
			errf("FAIL no such key: %s", args[1])
			return 1
		}
		if s, ok := cfg.Raw(args[1]); ok {
			fmt.Fprintln(out, s)
		}
	case validate:
		tracked := func(path string) bool { return project.TrackedIn(cfg.Root, path, project.Git) }
		warns, fails := cfg.Validate(config.ValidateOptions{Overlap: spec.Overlap, Tracked: tracked})
		fails = append(unknown, fails...)
		for _, line := range append(warns, fails...) {
			fmt.Fprintln(out, line)
		}
		if len(fails) > 0 {
			return 1
		}
		fmt.Fprintln(out, config.ReloadLine())
	default:
		return bad()
	}
	return 0
}

// whoami is `obor whoami [--json]`: role, agent name (when it derives one), lane (only when the role has one) and source;
// the project's terminal and its manual; the lane row's task, branch and base, the task's stored spec rev and the
// protected files it unlocks, or "lane row: none".
func whoami(args []string) int {
	asJSON, canPush := false, false
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--json":
		asJSON = true
	case len(args) == 1 && args[0] == "--can-push": // hidden: the pre-push hook's question for a role
		canPush = true
	default:
		errf("%s", help.Usage("whoami"))
		return 2
	}
	repo, cfg, rc := load()
	if rc != 0 {
		return rc
	}
	w, err := guard.Whoami(repo, cfg, project.OSEnv)
	if err != nil {
		errf("%v", err)
		return 1
	}
	if canPush { // exit 0 = may push (config.MayPush), 1 = may not
		if cfg.MayPush(w.Role.Role) {
			return 0
		}
		return 1
	}
	if asJSON {
		fmt.Fprint(out, config.Pretty(w.JSON()))
		return 0
	}
	k, ok := kindOf(cfg)
	if !ok {
		errf("%v", unknownTerminal(cfg))
		return 1
	}
	if project.Stopped(cfg.Root) { // obor stop: the hooks stand down
		fmt.Fprintln(out, project.StoppedLine)
	}
	fmt.Fprintf(out, "role: %s\n", w.Role.Role)
	if w.Agent != "" {
		fmt.Fprintf(out, "agent: %s\n", w.Agent)
	}
	if w.Role.Lane != "" {
		fmt.Fprintf(out, "lane: %s\n", w.Role.Lane)
	}
	fmt.Fprintf(out, "source: %s\n", w.Role.Source)
	lines := func() int { // after the other lines: the project's terminal and its manual, then a lead's how its lines
		// reach it (skills/lead/SKILL.md "Lines to you")
		fmt.Fprintf(out, "terminal: %s (its manual: %s)\n", k.Name, k.Manual)
		if w.Lines != "" {
			fmt.Fprintf(out, "lines: %s\n", w.Lines)
		}
		return 0
	}
	if w.State == nil {
		fmt.Fprintln(out, "lane row: none")
		return lines()
	}
	fmt.Fprintf(out, "task: %s\nbranch: %s\nbase: %s\n", w.State.Task, w.State.Branch, w.State.Base)
	if w.Rev == 0 {
		fmt.Fprintf(out, "spec: none in obor serve's store\n")
		return lines()
	}
	fmt.Fprintf(out, "spec: rev %d\n", w.Rev)
	for _, p := range w.Protected {
		fmt.Fprintf(out, "protected file unlocked: %s\n", p)
	}
	return lines()
}
