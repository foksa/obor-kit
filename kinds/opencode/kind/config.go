package kind

import (
	"encoding/json"
	"path/filepath"

	"obor/internal/agents"
)

// ProjectConfig is the file a setting for OpenCode's agents belongs in: the project's own config, which OpenCode ranks
// above the config obor generates for a start.
const ProjectConfig = "opencode.json"

// UserDir is the user's OpenCode config dir in env (a request's snapshot): $XDG_CONFIG_HOME/opencode, else
// $HOME/.config/opencode; "" when env names neither (no user file is read).
func UserDir(env map[string]string) string {
	if d := env["XDG_CONFIG_HOME"]; d != "" {
		return filepath.Join(d, Name)
	}
	if h := env["HOME"]; h != "" {
		return filepath.Join(h, ".config", Name)
	}
	return ""
}

// config is one start's generated config as the inputs it reads: the kit, the user's config dir (userDir), the start
// dir (dir: the project's own opencode.json(c) live there), lane (a worker's or the drive agent's start: the user's
// own MCP servers stay out), noSubagents (a start that runs no subagents: its config denies OpenCode's subagent
// tool) and read (the kind's I/O: the user's and the project's files).
type config struct {
	kit         string
	userDir     string
	dir         string
	lane        bool
	noSubagents bool
	read        agents.ReadFile
}

// Config is the generated config of a start from kit, subagents on: mcp.servers.obor runs the kit's `bin/obor mcp`,
// pinned to the kit (agents.Pin), and plugins names the kit's plugin package dir (<kit>/opencode: opencode loads a
// package dir from an env config, not a plain .js file).
func Config(kit string) []byte { return config{kit: kit}.bytes() }

// subagentDeny is the permissions entry a start that runs no subagents writes: OpenCode's subagent tool denied for
// every resource. The tool is named `subagent` and its permission action is `subagent` (OpenCode 2.2.0,
// docs/research/opencode-tool-names.md:19): installed 2.2.0's `opencode debug config --standalone` resolves the
// permission spelling to this entry and `opencode debug agents --standalone` resolves it onto every agent, the
// build agent included, so the tool is gone before obor's plugin sees a call. MCP and other tools are untouched.
func subagentDeny() []any {
	return []any{map[string]any{"action": "subagent", "resource": "*", "effect": "deny"}}
}

// bytes is the generated config: mcp.servers.obor is obor's own and plugins is obor's plugin. A lane's start also reads
// the user's opencode.json then opencode.jsonc (userDir; one that is absent or does not parse: nothing) and writes each
// server the project's own config (dir) does not define as the user's whole definition with "disabled": true, so a
// lane's agent reaches obor's server and the project's own, not the user's. OpenCode loads the user's own config below
// the file (opencode 2.2.0: the OPENCODE_CONFIG file ranks above it, a project's config above the file). A start that
// runs no subagents (noSubagents) also writes subagentDeny: a project's own or the inline config's entry for the
// subagent tool ranks above this file, so theirs stands; a start that runs subagents writes no entry at all.
func (c config) bytes() []byte {
	list := map[string]any{}
	if c.lane {
		for name, entry := range c.disabled(c.userConfig()) {
			list[name] = entry
		}
	}
	list["obor"] = map[string]any{"type": "local", "command": []string{filepath.Join(c.kit, "bin", "obor"), "mcp"},
		"environment": map[string]string{agents.Pin: "1"}}
	doc := map[string]any{
		"mcp":     map[string]any{"servers": list},
		"plugins": []any{pluginEntry(c.kit)},
	}
	if c.noSubagents {
		doc["permissions"] = subagentDeny()
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return append(b, '\n')
}

// userConfig is the user's own config: userDir's opencode.json then opencode.jsonc (the later file's keys win); nothing
// when the start names no config dir, or neither file parses.
func (c config) userConfig() map[string]any {
	doc := map[string]any{}
	if c.userDir == "" || c.read == nil {
		return doc
	}
	for _, name := range []string{"opencode.json", "opencode.jsonc"} {
		if b, err := c.read(filepath.Join(c.userDir, name)); err == nil {
			if user, err := agents.JSONObject(plainJSON(b)); err == nil {
				doc = agents.MergePatch(doc, user)
			}
		}
	}
	return doc
}

// disabled is the entry a lane's start writes for each of the user's own MCP servers: the user's whole definition with
// "disabled": true (OpenCode ignores a bare {"disabled": true}). obor's own server stays obor's, and a name the
// project's own opencode.json(c) in the start dir defines loads from the project's layer, above the generated config, so
// disabling it here would be no word of obor's. A user entry that is no object stays the user's.
func (c config) disabled(user map[string]any) map[string]any {
	out := map[string]any{}
	project := c.projectServers()
	for name, def := range servers(user) {
		entry, _ := def.(map[string]any)
		_, projectOwn := project[name]
		if name == "obor" || projectOwn || entry == nil {
			continue
		}
		out[name] = agents.MergePatch(entry, map[string]any{"disabled": true})
	}
	return out
}

// projectServers is the names the project's own config files (ProjectFiles, in the start dir) define under
// mcp.servers: OpenCode lays them above the generated config, whatever it holds.
func (c config) projectServers() map[string]bool {
	out := map[string]bool{}
	if c.dir == "" || c.read == nil {
		return out
	}
	for _, rel := range ProjectFiles {
		b, err := c.read(filepath.Join(c.dir, rel))
		if err != nil {
			continue
		}
		doc, err := agents.JSONObject(plainJSON(b))
		if err != nil {
			continue
		}
		for name := range servers(doc) {
			out[name] = true
		}
	}
	return out
}

// servers are doc's mcp.servers; nil when it names none.
func servers(doc map[string]any) map[string]any {
	mcp, _ := doc["mcp"].(map[string]any)
	s, _ := mcp["servers"].(map[string]any)
	return s
}
