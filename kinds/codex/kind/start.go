package kind

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"obor/internal/agents"
)

// FixedArgs are the flags every start of this kind begins with: --no-daemon (Codex's shared background server would
// give obor's MCP server the daemon's env and cwd, not the lane's; on hc its commands would run outside the agent's
// terminal). The sandbox, approval and update-check flags are the config's (agents.kinds.codex.args).
var FixedArgs = []string{"--no-daemon"}

// policyFlags are Codex's sandbox and approval flags, each by the project setting that drops it from the type's args
// (policyDropped): Codex refuses a repeated flag, and a CLI flag outranks its config file.
var policyFlags = []struct {
	key         toml.Key
	short, long string
}{
	{toml.Key{"sandbox_mode"}, "-s", "--sandbox"},
	{toml.Key{"approval_policy"}, "-a", "--ask-for-approval"},
}

// start: `resume <sid>`, then FixedArgs, then the switch that keeps the shell from taking typed text (ttyKey false), then
// the type's args (without a policy flag the project's file sets,
// policyDropped; with an effort: their model_reasoning_effort replaced by -c model_reasoning_effort=<effort>), then a
// custom role's args (role_args: without a policy flag the project's file sets or the type's args already set: Codex
// refuses a repeated singleton, and the role's flag is the later word; their model_reasoning_effort is replaced by the
// start's effort the same way), then --add-dir per write dir, then on a start that trims the user's settings
// (trim_user) the default's switches (trimKeys false: no plugins, no app connectors, no bundled skills; skills.config
// with the user's skills off, skillsOff; the rest of the user's config applies), then on an agent that runs no
// subagents (no_subagents: the role's subagents switch off, `agents.roles.<role>.subagents`; unset, off for a
// worker, the drive agent and the integrator, on for the rest) the switch that removes their tools
// (subagentKey false), then obor's server and its hooks (with a kit; HookArgs), then the prompt (a resume carries
// none). On a lane's start (strict_mcp: a worker, the owner's drive agent) the trim switches off the user's own MCP
// servers the project does not declare first (serversOff). Codex takes no settings and no session name. Every key is
// compared as its parsed parts (toml.Key: a quoted `"a.b"` is one part, `a.b` and `[a]` then `b` two), the project's and
// the args' alike. A lane's start whose args set a key under mcp_servers is refused (laneMCPArg), naming the key.
//
// The project's committed .codex/config.toml in the start dir outranks obor's policy and the type's args: a top-level
// sandbox_mode drops the args' -s/--sandbox, a top-level approval_policy their -a/--ask-for-approval (policyDropped),
// from the type's args and a custom role's alike, and a trim key, subagentKey or ttyKey the file sets (in any form: dotted, in a
// [table], an entry of a table it assigns whole, or as [[skills.config]] tables) is left as the file sets it. A key the
// type's args set (-c) is left as they set it too. A file that does not parse is read as setting nothing: obor's flags
// then apply as if it were absent, no key is guessed, and config validate warns with the file and the parse error
// (project-warnings).
func start(in request) map[string]any {
	if k := laneMCPArg(in); k != nil {
		return map[string]any{"error": fmt.Sprintf("a lane's MCP servers come from the project's %s; move %s there",
			ConfigFile, dottedKey(k))}
	}
	top, declared, _ := projectKeys(in.Dir)
	roleArgs := policyDropped(in.RoleArgs, top)
	args := policyDropped(in.Args, append(slices.Clone(top), policyKeys(roleArgs)...))
	argKeys := configArgKeys(slices.Concat(args, roleArgs))
	left := func(k toml.Key) bool { return has(argKeys, k) || sets(top, k) }
	var out []string
	if in.Resume != "" {
		out = append(out, "resume", in.Resume)
	}
	out = append(out, FixedArgs...)
	if !left(ttyKey) {
		out = append(out, "-c", dottedKey(ttyKey)+"=false")
	}
	out = append(out, withEffort(slices.Concat(args, roleArgs), in.Effort)...)
	for _, d := range in.WriteDirs { // a workspace-write sandbox writes the cwd only
		out = append(out, "--add-dir", d)
	}
	if in.TrimUser {
		out = append(out, serversOff(in, declared)...)
		for _, k := range trimKeys {
			if !left(k) {
				out = append(out, "-c", dottedKey(k)+"=false")
			}
		}
		if off := skillsOff(in); off != "" && !left(skillsKey) {
			out = append(out, "-c", dottedKey(skillsKey)+"="+off)
		}
	}
	if in.NoSubagents && !left(subagentKey) {
		out = append(out, "-c", dottedKey(subagentKey)+"=false")
	}
	if in.Kit != "" {
		out = append(out,
			"-c", `mcp_servers.obor.command="`+filepath.Join(in.Kit, "bin", "obor")+`"`,
			"-c", `mcp_servers.obor.args=["mcp"]`,
			"-c", "mcp_servers.obor.env_vars="+EnvVarsTOML(),
			"-c", "mcp_servers.obor.env={"+agents.Pin+`="1"}`,
			// under -a never (the config's args) every obor tool call fails "requires approval" without this
			"-c", `mcp_servers.obor.default_tools_approval_mode="approve"`)
		out = append(out, HookArgs(in.Kit, func(k toml.Key) bool { return sets(argKeys, k) })...)
	}
	if in.Prompt != "" && in.Resume == "" {
		out = append(out, in.Prompt)
	}
	return map[string]any{"args": out, "env": map[string]string{}, "files": []any{}}
}

// trimKeys are the switches of a trimmed start, each set false: the user's plugins (their skills too), the app
// connectors, the bundled system skills. The project's skills and obor's -c MCP server stay.
var trimKeys = []toml.Key{{"features", "plugins"}, {"features", "apps"}, {"skills", "bundled", "enabled"}}

// subagentKey is the switch of a start that runs no subagents (the role's subagents switch off,
// `agents.roles.<role>.subagents`; unset, off for a worker, the drive agent and the integrator, on for the rest),
// set false: agents.enabled turns the multi-agent tools off (live on codex-cli 0.172.0: the collaboration namespace is
// gone; features.multi_agent false, deprecated, and features.multi_agent_v2 false each left it in place).
var subagentKey = toml.Key{"agents", "enabled"}

// ttyKey is the switch that lets the shell tool open a terminal session, set false on every start: Codex runs no hook for
// what the model types into one (write_stdin), so the guard would not see it (docs/research/codex-guard-by-hook.md "The
// typed text"). A project that needs interactive programs sets it back, in its ConfigFile or agents.kinds.codex.args.
var ttyKey = toml.Key{"features", "unified_exec_tty"}

// skillsKey is Codex's per-skill switch list: [{name = "<skill>", enabled = false}, …].
var skillsKey = toml.Key{"skills", "config"}

// policyDropped is args without each policy flag (policyFlags) whose setting top (the project file's keys) sets at its
// top level: the flag with its value word, either spelling with =, or the short one with its value attached (`-sX`).
// args as they are when the file sets neither.
func policyDropped(args []string, top []toml.Key) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a, drop := args[i], false
		for _, f := range policyFlags {
			if !has(top, f.key) {
				continue
			}
			switch {
			case a == f.short || a == f.long:
				drop = true
				i++ // its value
			case strings.HasPrefix(a, f.long+"="), strings.HasPrefix(a, f.short) && len(a) > len(f.short):
				drop = true
			}
		}
		if !drop {
			out = append(out, a)
		}
	}
	return out
}

// policyKeys are the policy settings (policyFlags' keys) args set in any spelling: the flag with its value word, with
// =, or a short one with its value attached. A role's args that set one drop the type's same flag (policyDropped).
func policyKeys(args []string) []toml.Key {
	var out []toml.Key
	for _, a := range args {
		for _, f := range policyFlags {
			switch {
			case a == f.short || a == f.long,
				strings.HasPrefix(a, f.long+"="),
				strings.HasPrefix(a, f.short) && len(a) > len(f.short):
				out = append(out, f.key)
			}
		}
	}
	return out
}

// effortKey is Codex's reasoning effort setting.
const effortKey = "model_reasoning_effort"

// user is the start as agents' helpers read the user's files: the request's env snapshot, the files and dirs themselves.
func user(in request) agents.Start {
	return agents.Start{Env: func(v string) string { return in.Env[v] }, Read: os.ReadFile, Dirs: entries}
}

// userDir is the user's Codex home: $CODEX_HOME, default ~/.codex ("": the request names neither).
func userDir(in request) string { return agents.UserDir(user(in), "CODEX_HOME", ".codex") }

// skillsOff is the skillsKey value that switches off every skill of the user's skills dir (userDir: skills/), one
// entry per skill by its dir name, sorted; "": there is none (or the request names no user dir).
func skillsOff(in request) string {
	var out []string
	for _, n := range agents.UserSkills(user(in), userDir(in)) {
		name, _ := json.Marshal(n) // a JSON string is a TOML basic string
		out = append(out, "{name="+string(name)+",enabled=false}")
	}
	if len(out) == 0 {
		return ""
	}
	return "[" + strings.Join(out, ",") + "]"
}

// mcpServersKey is Codex's table of MCP servers; oborMCP is obor's own server in it, which obor's -c options name and
// a lane never switches off.
const (
	mcpServersKey = "mcp_servers"
	oborMCP       = "obor"
)

// serversOff are the -c options that switch off the user's MCP servers, on a lane's start (strict_mcp: a worker, the
// owner's drive agent): each server of the user's config.toml (userDir) that the project does not declare and that is
// not obor's, by Codex's own key `enabled = false`. The project declares a server by the name the config stores in its
// ConfigFile (declared), a quoted name (one with a space or a dot) too. A name that needs quotes goes in one inline
// table at mcpServersKey (a -c option honors no quoted part of a dotted key), before the dotted keys, which the inline
// table's entries leave alone. The type's args set no key under mcpServersKey on such a start (laneMCPArg refuses it).
func serversOff(in request, declared map[string]bool) []string {
	if !in.StrictMCP {
		return nil
	}
	var quoted, dotted []string
	for _, name := range userServers(in) {
		if name == oborMCP || declared[name] {
			continue
		}
		if bareKey.MatchString(name) {
			dotted = append(dotted, "-c", mcpServersKey+"."+name+".enabled=false")
			continue
		}
		quoted = append(quoted, tomlKeyPart(name)+"={enabled=false}")
	}
	var out []string
	if len(quoted) > 0 {
		out = append(out, "-c", mcpServersKey+"={"+strings.Join(quoted, ",")+"}")
	}
	return append(out, dotted...)
}

// laneMCPArg is the first key the type's args or a custom role's set under mcpServersKey (dotted, or the whole table)
// on a lane's start (strict_mcp); nil: none, or not a lane's start. A lane's MCP servers are the project's (ConfigFile)
// and obor's.
func laneMCPArg(in request) toml.Key {
	if !in.StrictMCP {
		return nil
	}
	for _, k := range configArgKeys(slices.Concat(in.Args, in.RoleArgs)) {
		if hasPrefix(k, toml.Key{mcpServersKey}) {
			return k
		}
	}
	return nil
}

// userServers are the names of the MCP servers of the user's config.toml (userDir), sorted; nil: no user dir, no
// config file, or one that does not parse.
func userServers(in request) []string {
	dir := userDir(in)
	if dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return nil
	}
	var tree map[string]any
	if _, err := toml.Decode(string(b), &tree); err != nil {
		return nil
	}
	t, _ := tree[mcpServersKey].(map[string]any)
	return slices.Sorted(maps.Keys(t))
}

// projectKeys are the keys the start dir's ConfigFile sets, each by its parts, and the MCP servers it declares, each
// by the key part that names it (nil: no dir, no file, or one that does not parse). An error names the file and the
// read or parse error; a start then treats the file as setting nothing (config validate warns with it).
func projectKeys(dir string) (keys []toml.Key, servers map[string]bool, err error) {
	b, found, err := agents.ProjectFile(agents.Start{Dir: dir, Read: os.ReadFile}, ConfigFile)
	if !found || err != nil {
		return nil, nil, err
	}
	keys, servers, err = configKeys(string(b))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: does not parse: %w", ConfigFile, err)
	}
	return keys, servers, nil
}

// configKeys are the keys a TOML document sets, each by its parsed parts: `a = 1` sets [a], `a.b = 1` and `[a]`
// then `b = 1` both set [a b], `"a.b" = 1` sets ["a.b"]. A table's own header sets nothing; its entries do, and so do
// the entries of a table assigned whole (`features = { plugins = true }` sets [features plugins]). servers are the MCP
// servers the document declares, each by the second part of a key under mcp_servers, so a quoted name (one with a
// space or a dot) matches as the document stores it. An error: the document does not parse.
func configKeys(doc string) (keys []toml.Key, servers map[string]bool, err error) {
	var tree map[string]any
	md, err := toml.Decode(doc, &tree)
	if err != nil {
		return nil, nil, err
	}
	for _, k := range md.Keys() {
		if len(k) > 1 && k[0] == mcpServersKey {
			if servers == nil {
				servers = map[string]bool{}
			}
			servers[k[1]] = true
		}
		if t := md.Type(k...); t == "Hash" || t == "ArrayHash" {
			continue // a table (a header, or one assigned whole): its entries are the keys
		}
		keys = append(keys, slices.Clone(k))
	}
	return keys, servers, nil
}

// sets: keys (configKeys) set key, a key below it or a key above it, part by part (`[features]` then `plugins = …`
// sets features.plugins, and so does `[[skills.config]]` then `name = …` for skills.config).
func sets(keys []toml.Key, key toml.Key) bool {
	return slices.ContainsFunc(keys, func(k toml.Key) bool { return hasPrefix(k, key) || hasPrefix(key, k) })
}

// has: keys hold key itself.
func has(keys []toml.Key, key toml.Key) bool {
	return slices.ContainsFunc(keys, func(k toml.Key) bool { return slices.Equal(k, key) })
}

// hasPrefix: k is prefix, or a key under it, part by part.
func hasPrefix(k, prefix toml.Key) bool {
	return len(k) >= len(prefix) && slices.Equal(k[:len(prefix)], prefix)
}

// dottedKey is a key whose parts are bare as Codex's -c takes it: its parts joined by dots.
func dottedKey(k toml.Key) string { return strings.Join(k, ".") }

// bareKey is a TOML key part that needs no quotes.
var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// tomlKeyPart is one part of a TOML key: bare, or quoted when it must be (a JSON string is a TOML basic string).
func tomlKeyPart(k string) string {
	if bareKey.MatchString(k) {
		return k
	}
	b, _ := json.Marshal(k)
	return string(b)
}

// withEffort is args without their effortKey option (`-c`/`--config` with its word, either spelling with =, or the
// attached `-c<key>=<value>`), then -c model_reasoning_effort=<effort>; args as they are for effort "".
func withEffort(args []string, effort string) []string {
	if effort == "" {
		return slices.Clone(args)
	}
	isEffort := func(word string) bool {
		key, _, ok := strings.Cut(word, "=")
		return ok && strings.TrimSpace(key) == effortKey
	}
	out := make([]string, 0, len(args)+2)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "-c" || a == "--config") && i+1 < len(args) && isEffort(args[i+1]):
			i++
		case strings.HasPrefix(a, "-c=") && isEffort(strings.TrimPrefix(a, "-c=")),
			strings.HasPrefix(a, "--config=") && isEffort(strings.TrimPrefix(a, "--config=")),
			strings.HasPrefix(a, "-c") && len(a) > 2 && isEffort(strings.TrimPrefix(a[2:], "=")):
		default:
			out = append(out, a)
		}
	}
	return append(out, "-c", effortKey+"="+effort)
}

// configArgKeys are the keys the type's args set (`-c key=value`, its attached form `-ckey=value`, `--config
// key=value`, either flag with =), each split at its dots as Codex's -c reads it (it honors no quotes).
func configArgKeys(args []string) []toml.Key {
	var keys []toml.Key
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "-c" || a == "--config") && i+1 < len(args):
			i++
			a = args[i]
		case strings.HasPrefix(a, "-c="), strings.HasPrefix(a, "--config="):
			_, a, _ = strings.Cut(a, "=")
		case strings.HasPrefix(a, "-c") && len(a) > 2:
			a = strings.TrimPrefix(a[2:], "=")
		default:
			continue
		}
		if k, _, ok := strings.Cut(a, "="); ok {
			keys = append(keys, strings.Split(strings.TrimSpace(k), "."))
		}
	}
	return keys
}
