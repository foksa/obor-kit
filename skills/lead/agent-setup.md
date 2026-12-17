# What agents load, and where to change it

Every agent but the lead starts with the owner's own plugins and skills off; pi is the exception (its kind keeps the
owner's extensions, packages and skills, 2026-11-28); every other user setting (env, hooks, statusLine, permissions)
applies. Claude agents do not get the owner's `~/.claude/CLAUDE.md`, rules or skills.
What a change to this is: the owner's call (ask first), committed in the project, so every lane gets it through git.
Details, per CLI: the kit's `README.md`, "Customizing agents".

| The owner wants, for the project's agents | Where |
| --- | --- |
| a skill | `.agents/skills/<name>/SKILL.md`, with `.claude/skills` a symlink to `../.agents/skills`; the role text (`docs/agents/<role>.md`) names which roles use it. pi reads `.agents/skills` and `.pi/skills` from the cwd up to the repository root, not `.claude/skills` |
| an MCP server (e.g. Blender) | the CLI's project file: Claude `.mcp.json` plus `enabledMcpjsonServers` in `.claude/settings.json` (lane agents load it then); Codex `mcp_servers` in `.codex/config.toml`; OpenCode `mcp` in `opencode.json`; pi: obor writes no file: the extension registers the project's `.agents/mcp_config.json` servers at each start (pi does not read that file itself) |
| a setting for everyone who opens the project, lead and owner included | the CLI's project file (`.claude/settings.json`, `.codex/config.toml`, `opencode.json`, pi `.pi/settings.json`, which pi ranks above the user's settings and `--approve` trusts for the run): it wins over the user's per key, but cannot remove a user hook or MCP server |
| one of the owner's plugins or skills, or a user setting obor's agents keep | the CLI's project file: a plugin in its `enabledPlugins` (Claude) or config (Codex, OpenCode, pi); obor's non-lead agents take the project's word for every key it sets |
| model, effort, lanes, a kind's extra args | `.obor/config.json` (`agents.difficulty`, `agents.roles`, `lanes.count`, `agents.kinds.<kind>.args`) |

After a change: `obor config validate` (it warns on a file left in `.obor/<kind>/`, naming the CLI's config file its
setting belongs in), commit, and the next start of each agent picks it up (`obor restart <agent> --fresh` for a
running role agent).

## Connectors and artifacts

Claude role agents (designer, researcher, advisor, any non-lane role) keep the owner's claude.ai connectors and Claude
Code's own servers, beside the project's approved `.mcp.json` servers and obor's. Claude artifacts is one of these
connectors (an artifact is private on publish). A lane worker starts strict: only the project's approved `.mcp.json`
servers and obor's. To give a worker a server, declare it in `.mcp.json` and name it in `enabledMcpjsonServers` in
`.claude/settings.json` (the table's MCP row). When a task needs a connector that is not an MCP server, give that part
to a role agent.

## Permissions for workers

A worker in auto mode may refuse an action on the owner's device or outside the repo (`adb install`, a long device run)
even when the lead relays the owner's approval. The durable fix is allow rules in the project's committed
`.claude/settings.json` (`permissions.allow`): lanes read it through git, and it is the owner's call (ask first). One
example rule: `"Bash(adb install:*)"`. Codex's equivalents are `approval_policy` and `sandbox_mode` in
`.codex/config.toml`, OpenCode's are rules under `permission` in `opencode.json`, and pi asks for no permission.
