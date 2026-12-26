package kind

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"obor/internal/agents"
)

// UserSettingsFile is the user's saved agy settings, relative to HOME.
const UserSettingsFile = ".gemini/antigravity-cli/settings.json"

// ProjectConfig is the manifest's project_config, the file a setting for agy's agents belongs in: agy keeps no project
// settings file, so it is the user's saved settings.
const ProjectConfig = "~/" + UserSettingsFile

// MCPRule is the permission rule that lets obor's MCP tools run with no prompt (the workspace server is named obor).
const MCPRule = "mcp(obor/*)"

// CommandRule is the permission rule that lets obor's own commands run with no reviewer prompt on an unsandboxed re-run.
const CommandRule = "command(obor)"

// UserSettings are the user's saved settings (UserSettingsFile under env's HOME); none: no HOME, no file, or one that
// does not parse.
func UserSettings(env map[string]string, read func(string) ([]byte, error)) map[string]any {
	home := env["HOME"]
	if home == "" {
		return map[string]any{}
	}
	b, err := read(filepath.Join(home, UserSettingsFile))
	if err != nil {
		return map[string]any{}
	}
	m, err := agents.JSONObject(b)
	if err != nil {
		return map[string]any{}
	}
	return m
}

// Settings is a start's --settings document. agy lays it over the user's saved settings by top-level key, a key it
// names replacing the saved value whole. project is the object the start's args name (agents.kinds.agy.args'
// --settings: its keys, agentMode among them), laid over obor's entries; obor's wiring entries follow it:
//   - toolPermission "always-proceed" on a lane start (a worker's or the drive agent's: lane): agy's allow rules
//     cannot cover a compound command's every part, so its own permission dialog would ask for a lane's checks and
//     read-only shell (docs/research/agy-probes.md P12), while obor's hooks (hook.go, whose deny is final) guard
//     every call. It is role-scoped, so it is the code's on a lane start whatever the project's args say;
//   - permissions, the user's allow list (a project one, when the args name the key: agy replaces the saved value
//     whole) gaining MCPRule and CommandRule, on a trimmed start TemplatesRule(kit) (kit ""): none, and on a start
//     with a probe dir (probe ""): none, the rules of ProbeRules(probe) unless the start is a lane's (lane: its
//     always-proceed asks for no write);
//   - trustedWorkspaces gaining dir when dir is a worktree obor made for the agent (a lane's or a role's: dir is not
//     root): agy trusts by exact path and loads the workspace's MCP config and hooks only in a folder trusted when it
//     starts, so a lane at agy's trust dialog would run without obor's server even once it is answered. A start in
//     root leaves the key to the saved or project value: trusting the main checkout is the owner's answer to agy's
//     dialog.
//
// The project's other keys (agentMode) pass through as they are: agy validates them as its own settings.
func Settings(user, project map[string]any, lead, lane bool, dir, root, kit, probe string) map[string]any {
	out := maps.Clone(project)
	if out == nil {
		out = map[string]any{}
	}
	if lane {
		out["toolPermission"] = "always-proceed"
	}
	perms, _ := user["permissions"].(map[string]any)
	if p, ok := project["permissions"]; ok {
		perms, _ = p.(map[string]any)
	}
	perms = maps.Clone(perms)
	if perms == nil {
		perms = map[string]any{}
	}
	rules := []string{MCPRule, CommandRule}
	if !lead && kit != "" {
		rules = append(rules, TemplatesRule(kit))
	}
	if !lane && probe != "" {
		rules = append(rules, ProbeRules(probe)...)
	}
	perms["allow"] = with(perms["allow"], rules...)
	out["permissions"] = perms
	trusted := user["trustedWorkspaces"]
	if t, ok := project["trustedWorkspaces"]; ok {
		trusted = t
	}
	if dir != "" && root != "" && filepath.Clean(dir) != filepath.Clean(root) {
		out["trustedWorkspaces"] = with(trusted, filepath.Clean(dir))
	}
	return out
}

// TemplatesRule is the permission rule that lets an agent read the kit's templates dir (its role texts, which the
// session start names for a read) with no prompt: obor's PreToolUse hook answers an allowed read with no output, which
// leaves it to agy's own check, and that asks for a file outside the workspace; a read_file rule naming a dir covers
// the files under it (docs/research/agy-probes.md P15, P19).
func TemplatesRule(kit string) string {
	return "read_file(" + filepath.Join(kit, "templates") + ")"
}

// ProbeRules are the permission rules that let an agent create, write and read files under its probe dir (probe:
// project.ProbeDir) with no prompt: obor's PreToolUse hook answers an allowed write and read with no output, which
// leaves them to agy's own check, and that asks for a path outside the workspace. A rule names a dir and covers the
// file itself and everything under it, subdirs too; it must name the resolved path, the one agy's check matches
// (project.ProbeDir resolves the temp dir). docs/research/agy-probes.md P16.
func ProbeRules(probe string) []string {
	dir := filepath.Clean(probe)
	return []string{"read_file(" + dir + ")", "write_file(" + dir + ")"}
}

// SettingsArgs is the kind's args (agents.kinds.agy.args) without their --settings flags, and the object the flags
// name: each value is an inline JSON object or a file path, laid over the one before by top-level key; nil for none. A
// relative path is the start dir's (agy's cwd), ~/ home's. A value that is neither, or a file that does not read or
// hold one, is the start's error, naming the arg. An object naming toolPermission is the start's error too: these args
// reach every agy agent, the lead included, and the lead never takes always-proceed (11-22); a lane's is the code's.
// read nil is a check start (agents.Kinds.LaneRefusal): no file is read, so a path value stays in rest unread (no CLI
// runs) and only an inline object is parsed.
func SettingsArgs(args []string, dir, home string, read func(string) ([]byte, error)) (rest []string, project map[string]any, err error) {
	return settingsArgs(args, dir, home, read, true, "agents.kinds.agy.args")
}

// RoleSettingsArgs is SettingsArgs for a custom role's args (agents.roles.<name>.args.agy): a toolPermission is the
// role's own and is accepted (a lane's always-proceed stays the code's, set after it).
func RoleSettingsArgs(args []string, dir, home string, read func(string) ([]byte, error)) (rest []string, project map[string]any, err error) {
	return settingsArgs(args, dir, home, read, false, "a role's args")
}

// settingsArgs is SettingsArgs (RoleSettingsArgs) with refuseToolPermission saying whether a toolPermission in the
// object is refused, and label naming the args a bad value is the error of.
func settingsArgs(args []string, dir, home string, read func(string) ([]byte, error), refuseToolPermission bool,
	label string) (rest []string, project map[string]any, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		value, ok := "", false
		switch {
		case a == "--settings" && i+1 < len(args):
			value, ok = args[i+1], true
		case strings.HasPrefix(a, "--settings="):
			value, ok = strings.TrimPrefix(a, "--settings="), true
		case a == "--settings":
			return nil, nil, fmt.Errorf("%s: --settings with no value", label)
		}
		if !ok {
			rest = append(rest, a)
			continue
		}
		if read == nil && !strings.HasPrefix(strings.TrimSpace(value), "{") {
			rest = append(rest, a)
			if a == "--settings" {
				rest = append(rest, value)
				i++
			}
			continue
		}
		m, err := settingsObject(value, dir, home, read, label)
		if err != nil {
			return nil, nil, err
		}
		if a == "--settings" {
			i++
		}
		if project == nil {
			project = m
			continue
		}
		maps.Copy(project, m)
	}
	if refuseToolPermission {
		if _, ok := project["toolPermission"]; ok {
			return nil, nil, fmt.Errorf("agents.kinds.agy.args: --settings names toolPermission, which every agy agent would take, a lead too " +
				"(a lane's always-proceed is obor's own): remove it")
		}
	}
	return rest, project, nil
}

// settingsObject is value as agy reads it: an inline JSON object, or the file it names (a value that does not start
// with "{" after space), holding one. label names the args a failure is the error of.
func settingsObject(value, dir, home string, read func(string) ([]byte, error), label string) (map[string]any, error) {
	fail := func(err error) error {
		return fmt.Errorf("%s: --settings %s: %v", label, value, err)
	}
	if strings.HasPrefix(strings.TrimSpace(value), "{") {
		m, err := agents.JSONObject([]byte(value))
		if err != nil {
			return nil, fail(err)
		}
		return m, nil
	}
	p := value
	if strings.HasPrefix(p, "~/") && home != "" {
		p = filepath.Join(home, p[2:])
	} else if !filepath.IsAbs(p) && dir != "" {
		p = filepath.Join(dir, p)
	}
	b, err := read(p)
	if err != nil {
		return nil, fail(err)
	}
	m, err := agents.JSONObject(b)
	if err != nil {
		return nil, fail(err)
	}
	return m, nil
}

// with is the list v (a JSON array; anything else: none) with each of add appended that it lacks.
func with(v any, add ...string) []any {
	list, _ := v.([]any)
	list = slices.Clone(list)
	for _, a := range add {
		if !slices.Contains(list, any(a)) {
			list = append(list, a)
		}
	}
	return list
}
