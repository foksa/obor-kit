package kind

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"obor/internal/agents"
)

// StrictFlag is Claude's flag that hides every MCP server the command line does not name: the plugin manifest's obor
// server included.
const StrictFlag = "--strict-mcp-config"

// SettingsFile is the project's committed settings file, relative to the start dir.
const SettingsFile = ".claude/settings.json"

// LocalSettingsFile is the project's own uncommitted settings file, relative to the start dir.
const LocalSettingsFile = ".claude/settings.local.json"

// MCPFile is the project's committed MCP server file, relative to the start dir: its mcpServers, which the project's
// settings approve.
const MCPFile = ".mcp.json"

// StateSettings is the settings file of agent's start, as a name in the project's state dir.
func StateSettings(agent string) string { return "settings/" + agent + ".json" }

// serversKey is the map of MCP server name → definition, in a .mcp.json and an --mcp-config file.
const serversKey = "mcpServers"

// pluginsKey is the settings map of plugin id → enabled.
const pluginsKey = "enabledPlugins"

// MCPConfig is the --mcp-config JSON of this kit's obor server alone, as the plugin manifest declares it but with the
// kit's path spelled out (a strict start has no ${CLAUDE_PLUGIN_ROOT}) and the pin, so bin/obor runs this kit. The
// OBOR_* variables need no entry: Claude passes its own environment to the server.
func MCPConfig(kit string) string { return mcpConfig(kit, "") }

// start is the start's argv and, for a start that trims the user's settings (trim_user: every agent but a lead), its
// settings file: the type's args (with an effort: their --effort replaced by --effort <effort>; a --settings the args
// name is merged into the one settings the start carries, argsSettings), then
// --strict-mcp-config for a lane's agent (strict_mcp: once, also when the args name it), then the settings: --settings
// <settings> as inline JSON, or on a trimmed start `--setting-sources project,local --settings {file:<StateSettings>}`
// (Claude loads the project's settings and that file, never the user's own, so what the file leaves out of the user's
// settings is off; the file carries nonLead, merged; --setting-sources as the args name it, when they do), then
// --session-id <session> (a fresh start obor names) or --resume <sid>, then --name <name> when it is set and the args
// name neither --name nor -n (a resume's title too); obor's --mcp-config pair is spliced in before the strict flag (the flag stops --mcp-config's variadic
// value): the start dir's .mcp.json servers the project's settings approve, then obor's own, so a lane loads the
// project's declared servers and none of the user's (mcpConfig); then one `--` when a config flag could take the
// prompt, then the prompt. The prompt is positional, never a config value; a resume carries none. The only `--` is
// obor's own (config validate refuses one in the args).
//
// The project's committed .claude/settings.json in the start dir outranks obor's policy for its --settings keys: a key
// the file sets is left out (no --settings when it sets all); a file that does not parse counts as absent (config
// validate warns). The args' own settings rank above both (their keys win). A start that runs no subagents
// (no_subagents: the role's subagents switch off, `agents.roles.<role>.subagents`; unset, off for a worker, the
// drive agent and the integrator, on for the rest) denies Claude's subagent tools after every merge,
// so neither the project nor the args can leave one on. A trimmed start names its agent (the file's name): one that
// names none is refused. The args' merged settings that switch the hooks off (disableAllHooks true, a --settings file
// included) refuse the start: obor's guard rides on them.
func start(in request) map[string]any {
	proj, _ := projectSettings(in.Dir)
	args := withEffort(in.Args, in.Effort)
	args, fromArgs, err := argsSettings(args, in.Dir)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	// config validate's check start reads no file the args name, so only a launch refuses what a settings file turns
	// off; validate's own hook-off check covers the args' inline JSON.
	if !in.Check {
		if off, ok := fromArgs["disableAllHooks"].(bool); ok && off {
			return map[string]any{"error": "the args' --settings name disableAllHooks true: it turns off obor's guard hooks (the plugin's hooks): remove it"}
		}
	}
	if in.StrictMCP {
		args = withStrict(args)
	}
	var files []map[string]string
	if in.TrimUser {
		if in.Agent == "" {
			return map[string]any{"error": "a start that trims the user's settings names no agent for its settings file"}
		}
		name := StateSettings(in.Agent)
		settings := agents.MergePatch(merged(in), fromArgs)
		if in.NoSubagents {
			settings = withDenied(settings, subagentTools)
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(settings) // a map of JSON values: cannot fail
		files = append(files, map[string]string{"name": name, "bytes": b.String()})
		if !hasFlag(args, "--setting-sources") {
			args = append(args, "--setting-sources", "project,local")
		}
		args = append(args, "--settings", "{file:"+name+"}")
	} else {
		settings := agents.MergePatch(proj.unset(in.Settings), fromArgs)
		if in.NoSubagents {
			settings = withDenied(settings, subagentTools)
		}
		if len(settings) > 0 {
			args = append(args, "--settings", compact(settings))
		}
	}
	prompt := in.Prompt
	if in.Resume != "" {
		args = append(args, "--resume", in.Resume)
		prompt = ""
	} else if in.Session != "" {
		args = append(args, "--session-id", in.Session)
	}
	if in.Name != "" && !hasFlag(args, "--name") && !hasFlag(args, "-n") {
		args = append(args, "--name", in.Name)
	}
	p := parse(args)
	out := make([]string, 0, len(args)+4)
	if p.needsObor(in.Kit) {
		out = append(out, args[:p.strict]...)
		out = append(out, "--mcp-config", mcpConfig(in.Kit, in.Dir))
		out = append(out, args[p.strict:]...)
		p.hasConf = true
	} else {
		out = append(out, args...)
	}
	if p.hasConf && prompt != "" {
		out = append(out, "--")
	}
	if prompt != "" {
		out = append(out, prompt)
	}
	return map[string]any{"args": out, "files": files}
}

// lane is how a lane's start of args (its argv as start built it) gets obor's server: the plugin manifest's when the
// start is not strict (static); none with no kit; else per start, by obor's --mcp-config (the pair start splices in
// before the strict flag, an --mcp-config value right before it whose obor server is the kit's, or args that name no
// obor server: the how names MCPConfig) or by an obor server the type's args name in --mcp-config.
func lane(kit string, args []string) (how string, registered, static bool) {
	p := parse(args)
	switch {
	case p.strict < 0:
		return "", true, true
	case kit == "":
		return StrictFlag + " and no obor kit to point at", false, false
	case p.needsObor(kit) ||
		p.strict >= 2 && args[p.strict-2] == "--mcp-config" && oborOf(args[p.strict-1]) == oborOf(MCPConfig(kit)):
		return StrictFlag + " hides the plugin manifest's server; obor adds --mcp-config " + MCPConfig(kit), true, false
	}
	return "the type's args name an obor server in --mcp-config", true, false
}

// oborOf is the obor server of value, an inline --mcp-config JSON, as compact JSON ("": none, or no JSON).
func oborOf(value string) string {
	var f struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal([]byte(value), &f) != nil || f.Servers["obor"] == nil {
		return ""
	}
	var b bytes.Buffer
	if json.Compact(&b, f.Servers["obor"]) != nil {
		return ""
	}
	return b.String()
}

// mcpConfig is a strict start's --mcp-config JSON: the servers of dir's .mcp.json the project's settings approve and do
// not reject, then this kit's obor server (obor's entry replaces a project one of that name).
func mcpConfig(kit, dir string) string {
	servers := approvedServers(dir)
	if kit != "" {
		servers["obor"] = oborServer(kit)
	}
	b, _ := json.Marshal(map[string]any{serversKey: servers})
	return string(b)
}

// approvedServers are the servers of dir's .mcp.json that the project's settings approve and do not reject
// (enableAllProjectMcpServers: all; else those enabledMcpjsonServers names; a disabledMcpjsonServers name never joins),
// by name as written; none without a start dir, a file or an approval.
func approvedServers(dir string) map[string]any {
	out := map[string]any{}
	if dir == "" {
		return out
	}
	proj, _ := projectSettings(dir)
	own, _ := objectFile(filepath.Join(dir, MCPFile))[serversKey].(map[string]any)
	for name, def := range own {
		if proj.approves(name) {
			out[name] = def
		}
	}
	return out
}

// oborServer is the kit's obor server as an mcpServers entry.
func oborServer(kit string) map[string]any {
	return map[string]any{
		"command": filepath.Join(kit, "bin", "obor"),
		"args":    []string{"mcp"},
		"env":     map[string]string{agents.Pin: "1"},
	}
}

// settings are the keys of a project's settings file (nil: no file, or one that does not parse).
type settings map[string]json.RawMessage

// projectSettings is dir's SettingsFile; nil settings: no dir, no such file, or one that does not read or parse (err
// then, unless it is absent).
func projectSettings(dir string) (settings, error) {
	if dir == "" {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, SettingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s settings
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return s, nil
}

// approvesAll: enableAllProjectMcpServers is true.
func (s settings) approvesAll() bool {
	var all bool
	return json.Unmarshal(s["enableAllProjectMcpServers"], &all) == nil && all
}

// approves: the project approves its .mcp.json server name (approvesAll, or enabledMcpjsonServers names it), unless
// disabledMcpjsonServers rejects it: a rejection beats both approvals (Claude Code's own precedence).
func (s settings) approves(name string) bool {
	var disabled []string
	if json.Unmarshal(s["disabledMcpjsonServers"], &disabled) == nil && slices.Contains(disabled, name) {
		return false
	}
	var names []string
	return s.approvesAll() || json.Unmarshal(s["enabledMcpjsonServers"], &names) == nil && slices.Contains(names, name)
}

// unset is want without the keys s sets.
func (s settings) unset(want map[string]any) map[string]any {
	out := make(map[string]any, len(want))
	for k, v := range want {
		if _, set := s[k]; !set {
			out[k] = v
		}
	}
	return out
}

// nonLead are the settings of every agent but a lead (a trimmed start): only the lead on the phone (Remote Control
// and push notifications), and only the lead keeps auto memory. A key the project's settings set wins (merged).
func nonLead() map[string]any {
	return map[string]any{"agentPushNotifEnabled": false, "remoteControlAtStartup": false, "autoMemoryEnabled": false}
}

// subagentTools are Claude Code's tools that spawn subagents, as a live turn's tool list names them (2.1.332,
// 2026-11-30: Agent "Launch a new agent to handle complex, multi-step tasks", Workflow "Execute a workflow script that
// orchestrates multiple subagents"). ListAgents and SendMessage only address agents that already exist, so a start
// that runs no subagents keeps them.
var subagentTools = []string{"Agent", "Workflow"}

// withDenied is settings whose permissions.deny lists each of tools it lacks: Claude adds the deny lists of its
// settings sources up, so the project's own list and the args' stay, and a start that runs no subagents keeps the
// tools off whatever they say.
func withDenied(settings map[string]any, tools []string) map[string]any {
	perms, _ := settings["permissions"].(map[string]any)
	if perms == nil {
		perms = map[string]any{}
	}
	deny, _ := perms["deny"].([]any)
	has := func(tool string) bool {
		for _, d := range deny {
			if s, ok := d.(string); ok && s == tool {
				return true
			}
		}
		return false
	}
	for _, tool := range tools {
		if !has(tool) {
			deny = append(deny, tool)
		}
	}
	perms["deny"] = deny
	settings["permissions"] = perms
	return settings
}

// argsSettings is args without their --settings (either spelling), and the settings the flags named, each laid over
// the last (a value that names a key twice: the last flag's wins). Claude reads one --settings flag and drops the
// others (live 2.1.335: of two flags only the last applied), so the kind merges the args' settings into its own file
// and the start carries one. A value is inline JSON or the path of a file of it (a relative path as the start dir,
// the agent's cwd, sees it); a flag with no value refuses the start.
func argsSettings(args []string, dir string) ([]string, map[string]any, error) {
	out := make([]string, 0, len(args))
	patch := map[string]any{}
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], "--settings="); ok {
			m, err := settingsValue(v, dir)
			if err != nil {
				return nil, nil, err
			}
			patch = agents.MergePatch(patch, m)
			continue
		}
		if args[i] != "--settings" {
			out = append(out, args[i])
			continue
		}
		if i+1 == len(args) {
			return nil, nil, errors.New("the args' --settings names no value")
		}
		i++
		m, err := settingsValue(args[i], dir)
		if err != nil {
			return nil, nil, err
		}
		patch = agents.MergePatch(patch, m)
	}
	return out, patch, nil
}

// settingsValue is the settings one --settings value names: inline JSON (the value starts with an object), or the
// JSON object of the file it names, a relative path under dir (the start dir). The error names the value.
func settingsValue(v, dir string) (map[string]any, error) {
	if strings.TrimSpace(v) == "" {
		return nil, errors.New("the args' --settings names no value")
	}
	if b := bytes.TrimSpace([]byte(v)); len(b) > 0 && b[0] == '{' {
		m, err := agents.JSONObject(b)
		if err != nil {
			return nil, fmt.Errorf("the args' --settings %s: %v", v, err)
		}
		return m, nil
	}
	path := v
	if dir != "" && !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the args' --settings %s: %v", v, err)
	}
	m, err := agents.JSONObject(b)
	if err != nil {
		return nil, fmt.Errorf("the args' --settings %s: %v", v, err)
	}
	return m, nil
}

// merged is the settings file of a start that trims the user's settings, built in this order:
//   - the user's settings file ($CLAUDE_CONFIG_DIR, default ~/.claude: settings.json; none, or one that does not
//     parse: empty);
//   - the default: every plugin it enables set false (obor's own stays);
//   - every entry the project's settings set (dir's SettingsFile and LocalSettingsFile) dropped (dropSet): the file
//     ranks above the project's, the user's settings rank below them;
//   - nonLead, then the request's settings laid over it (obor's own keys), without those the project's settings set.
//
// The user's skills and the skills Claude syncs from claude.ai do not load without the user source.
func merged(in request) map[string]any {
	user := map[string]any{}
	env := func(k string) string { return in.Env[k] }
	if dir := agents.UserDir(agents.Start{Env: env}, "CLAUDE_CONFIG_DIR", ".claude"); dir != "" {
		user = objectFile(filepath.Join(dir, "settings.json"))
	}
	if plugins, ok := user[pluginsKey].(map[string]any); ok {
		for id, v := range plugins {
			if v != false && !isObor(id) {
				plugins[id] = false
			}
		}
	}
	own := agents.MergePatch(nonLead(), in.Settings)
	if in.Dir != "" {
		for _, rel := range []string{SettingsFile, LocalSettingsFile} {
			set := objectFile(filepath.Join(in.Dir, rel))
			dropSet(user, set)
			dropSet(own, set)
		}
	}
	return agents.MergePatch(user, own)
}

// dropSet drops from file every entry set sets: where both hold an object under a key, entry by entry the same way
// (an object left empty goes); where both hold a list the file's stays (Claude adds the lists of its sources up);
// any other value of file's goes.
func dropSet(file, set map[string]any) {
	for k, sv := range set {
		fv, ok := file[k]
		if !ok {
			continue
		}
		fm, fIsMap := fv.(map[string]any)
		sm, sIsMap := sv.(map[string]any)
		_, fIsList := fv.([]any)
		_, sIsList := sv.([]any)
		switch {
		case fIsMap && sIsMap:
			if dropSet(fm, sm); len(fm) == 0 {
				delete(file, k)
			}
		case fIsList && sIsList:
		default:
			delete(file, k)
		}
	}
}

// objectFile is the JSON object of the file at path, its numbers as written; an empty one: no such file, or one that
// does not read or parse as an object.
func objectFile(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	m, err := agents.JSONObject(b)
	if err != nil {
		return map[string]any{}
	}
	return m
}

// isObor: id (<plugin>@<marketplace>) is obor's own plugin, from any marketplace.
func isObor(id string) bool {
	plugin, _, _ := strings.Cut(id, "@")
	return plugin == "obor"
}

// projectWarnings: dir's settings file that does not parse (obor's start flags then apply as without it), and
// disableAllHooks true (it turns off the plugin's hooks, obor's guards among them).
func projectWarnings(dir string) []string {
	s, err := projectSettings(dir)
	if err != nil {
		return []string{SettingsFile + ": does not parse (" + err.Error() + "): obor's start flags apply as if it were absent"}
	}
	var off bool
	if json.Unmarshal(s["disableAllHooks"], &off) == nil && off {
		return []string{SettingsFile + ": disableAllHooks is true: it turns off obor's guard hooks (the plugin's hooks)"}
	}
	return nil
}

// withEffort is args without their --effort (either spelling), then --effort effort; args as they are for effort "".
func withEffort(args []string, effort string) []string {
	if effort == "" {
		return append([]string(nil), args...)
	}
	out := make([]string, 0, len(args)+2)
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--effort" && i+1 < len(args):
			i++
		case strings.HasPrefix(a, "--effort="):
		default:
			out = append(out, a)
		}
	}
	return append(out, "--effort", effort)
}

// withStrict is args with the strict flag last, unless they already name it (either spelling): a lane's agent starts
// with obor's MCP server and the project's approved .mcp.json servers, none of the user's.
func withStrict(args []string) []string {
	if hasFlag(args, StrictFlag) {
		return args
	}
	return append(args, StrictFlag)
}

// hasFlag: args name flag, either spelling (`flag` or `flag=<value>`).
func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag || strings.HasPrefix(a, flag+"=") {
			return true
		}
	}
	return false
}

// compact is v as one line of JSON, HTML characters as they are.
func compact(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// argv is a start's args parsed once: where --strict-mcp-config sits, whether an --mcp-config flag is there and every
// value of them.
type argv struct {
	strict  int      // index of --strict-mcp-config (either spelling), -1 when none
	hasConf bool     // an --mcp-config flag is there
	configs []string // the --mcp-config values, in either spelling
}

// parse reads a once. --mcp-config takes several values, so every value after a flag counts up to the next option;
// `--mcp-config=<v>` takes the same variadic tail.
func parse(a []string) argv {
	p := argv{strict: -1}
	for i := 0; i < len(a); i++ {
		w := a[i]
		if w == StrictFlag || strings.HasPrefix(w, StrictFlag+"=") {
			if p.strict < 0 {
				p.strict = i
			}
			continue
		}
		v, eq := strings.CutPrefix(w, "--mcp-config=")
		if !eq && w != "--mcp-config" {
			continue
		}
		p.hasConf = true
		if eq {
			p.configs = append(p.configs, v)
		}
		for i+1 < len(a) && !strings.HasPrefix(a[i+1], "-") {
			i++
			p.configs = append(p.configs, a[i])
		}
	}
	return p
}

// needsObor: the start is strict, has a kit to name and its configs name no obor server (an explicit one wins).
func (p argv) needsObor(kit string) bool {
	if kit == "" || p.strict < 0 {
		return false
	}
	for _, value := range p.configs {
		if namesObor(value) {
			return false
		}
	}
	return true
}

// namesObor: value, a --mcp-config value (inline JSON, or the path of a file of it), registers a server named obor.
// A value that is neither JSON nor a file that reads names none.
func namesObor(value string) bool {
	b := []byte(value)
	if !json.Valid(b) {
		var err error
		if b, err = os.ReadFile(value); err != nil {
			return false
		}
	}
	var f struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(b, &f) != nil {
		return false
	}
	_, ok := f.Servers["obor"]
	return ok
}
