# Upgrading an obor project from v0.67 to v0.68

## v0.68.0 (Shown cleanup, session scratch cleanup, Claude desktop MCP)

From v0.67.0. Nothing to do by hand in your projects or machine settings.

```sh
# nothing to do in the projects
```

- **Running sessions:** Only Claude sessions started on v0.68.0 record their scratch folder on `SessionStart` for automatic removal; scratch folders left by earlier sessions stay.
- **Claude desktop app (optional):** obor writes nothing into the app's config. On macOS, open `~/Library/Application Support/Claude/claude_desktop_config.json` (create it if absent) and add the `"obor"` entry under `"mcpServers"`, keeping any entries already in the file. Use the full path of `~/.obor/bin/obor` (`obor help mcp` prints the snippet with your home directory expanded):

```json
{
  "mcpServers": {
    "obor": {
      "command": "/Users/<you>/.obor/bin/obor",
      "args": ["mcp", "--desktop"]
    }
  }
}
```

Quit and open the Claude desktop app to load the server. To verify the server from a plain terminal tab (outside any lane or role worktree, with `OBOR_ROLE` unset), run `obor mcp --desktop --check`.

Whether the app asks before a tool runs follows its own permission mode: in auto mode it sent a line to a lead without asking. Tried in a normal chat; the Cowork and Code tabs were not tried.

The `tell_lead` tool needs that project's `obor serve` on v0.68.0: an older serve refuses the message and follows the installed obor once its work ends (at most 30 minutes), or run `obor serve restart` in that project.
