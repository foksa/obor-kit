# What agents load, and where to change it

Non-lead starts trim user plugins and skills where the CLI has a switch: Claude and Codex turn off user plugins and
skills (Claude non-lead agents also omit `~/.claude/CLAUDE.md`, rules and skills; Codex keeps `~/.agents/skills`),
OpenCode sets `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` (hiding `~/.claude/skills` and `.claude/skills` while keeping
OpenCode user plugins, `~/.config/opencode/skills` and `~/.agents/skills`), and agy and pi keep user plugins/extensions,
packages and skills. Other user settings (env, hooks, statusLine, permissions) apply.
What a change to this is: the owner's call (ask first), committed in the project, so every lane gets it through git.
Full per-CLI override and trim rules: the kit's `README.md`, "Customizing agents".
obor's own session context (role, lane, task, hooks, role text and the line saying how to show the owner a file with `obor show`) reaches an agent at its start: a kind that runs obor's SessionStart hook gets all of it there; Codex gets the `obor show` line alone, from its own SessionStart hook with the session's first turn. It is obor's, not a project setting.

| The owner wants, for the project's agents | Where |
| --- | --- |
| a skill | `.agents/skills/<name>/SKILL.md` (loaded by Codex, OpenCode, agy (gemini) and pi; pi also loads `.pi/skills` from cwd up to the repository root), with `.claude/skills` a symlink to `../.agents/skills` for Claude; the role text (`docs/agents/<role>.md`) names which roles use it |
| an MCP server (e.g. Blender) | the CLI's project file: Claude `.mcp.json` plus `enabledMcpjsonServers` in `.claude/settings.json`; Codex `mcp_servers` in `.codex/config.toml`; OpenCode `mcp` in `opencode.json`; agy `.agents/mcp_config.json` (the guard limits lane agents to servers listed there plus obor's); pi: obor's extension registers `.agents/mcp_config.json` servers at each start (pi does not read that file itself) |
| a setting for everyone who opens the project, lead and owner included | the CLI's project file: Claude `.claude/settings.json`, Codex `.codex/config.toml`, OpenCode `opencode.json`, pi `.pi/settings.json` (trusted for the run by `--approve`); agy has no project settings file (user settings live in `~/.gemini/antigravity-cli/settings.json`; project-wide agy settings except `toolPermission` go in `agents.kinds.agy.args` `--settings`). A project file wins over user settings per key, but cannot remove a user hook or MCP server |
| one of the owner's plugins or skills, or a user setting obor's agents keep | the CLI's project file (`enabledPlugins` in Claude, config in Codex/OpenCode/pi); agy and pi keep user plugins and skills. See `README.md`, "Customizing agents" |
| model, effort, lanes, a kind's extra args | `.obor/config.json` (`agents.difficulty`, `agents.roles`, `lanes.count`, `agents.kinds.<kind>.args`) |

After a change: `obor config validate` (it warns on a file left in `.obor/<kind>/`, naming the CLI's config file its
setting belongs in), commit, and the next start of each agent picks it up (`obor restart <agent> --fresh` for a
running role agent).

## Connectors and artifacts

Claude role agents keep the owner's claude.ai connectors (such as Claude artifacts) and Claude Code's servers; lane
workers start strict with only approved `.mcp.json` servers and obor's (see `README.md`, "Customizing agents"). Give
work that needs a non-MCP connector to a role agent.

## Permissions for workers

A worker in auto mode may refuse an action on the owner's device or outside the repo (`adb install`, a long device run)
even when the lead relays the owner's approval. The durable fix is allow rules in the project's committed
`.claude/settings.json` (`permissions.allow`): lanes read it through git, and it is the owner's call (ask first). One
example rule: `"Bash(adb install:*)"`. Codex's equivalents are `approval_policy` and `sandbox_mode` in
`.codex/config.toml`, OpenCode's are rules under `permission` in `opencode.json`, agy's are `permissions.allow` in
`~/.gemini/antigravity-cli/settings.json` (shared across projects; agy lanes start with `toolPermission: "always-proceed"`
under obor's hooks), and pi asks for no permission.
