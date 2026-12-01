# Upgrading an obor project from v0.48 to v0.49

## v0.49.2 (owner-wait and install fixes)

From v0.49.1. No step.

```sh
# nothing to run after updating the kit
```

- A serve busy with tasks follows the new binary when its work ends (30 minutes at most); until then a tool-version
  notice from it can end an owner-wait. The lead is told when a prompt ends its wait and can put it back.
- An owner-wait now shows in `obor status`, on the fleet card and on the project page also while tasks run.

## v0.49.1 (a safe install; an inbox heals itself)

From v0.49.0. One step after the install: restart pi and OpenCode sessions that were open during it (Claude sessions
need nothing).

```sh
# after updating the kit, for each pi or OpenCode agent that was running:
#   obor restart <agent>
```

- `~/.obor/kit` is now a link to `~/.obor/kits/<tag>`; the first install moves the old directory to
  `~/.obor/kits/v0.49.0`. An install switches the link in one step, so hooks always find a kit and a binary.
- pi and OpenCode sessions open during the install keep the old extension in memory: until they restart, their
  prompt and stop hooks do not re-register a lost inbox.
- A serve still on v0.49.0 refuses the new `inbox` request for up to a minute, until it follows the new binary.

## v0.49.0 (settings at project level; owner-wait)

From v0.48.x. Read this before installing: three settings obor read until now are gone.

```sh
# before updating the kit, in the project (only if it applies):
#   lanes.list in .obor/config.json or .obor/local.json → replace it with lanes.count
#   files in .obor/claude, .obor/codex, .obor/opencode, .obor/agy → move each setting (table below), delete the files
# after updating the kit, in the project:
obor setup agents          # removes the kit kinds' plugin lines from .obor/config.json
git diff --quiet .obor/config.json || git commit -m "obor v0.49: setup agents" .obor/config.json
```

- **`lanes.list` is gone** (and with it `keep_agent`: every lane starts a fresh agent per task). Use `lanes.count`, in
  `config.json` and in `local.json`. A project with `keep_agent` lanes lets them finish and their queue drain on
  v0.48.x first; a leftover `lanes.list` fails `obor config validate` and leaves no lanes.
- **`.obor/<kind>/*_override` files are read by nothing.** Settings live in each CLI's own project config, where your
  own use of the CLI in that project reads them too:

  | Was | Now |
  | --- | --- |
  | `.obor/claude/claude_override.json` (settings) | `.claude/settings.json` |
  | a Claude MCP server in it | `.mcp.json`, plus its approval in `.claude/settings.json` |
  | `.obor/codex/config_override.toml` | `.codex/config.toml` |
  | `.obor/opencode/opencode_override.json` | `opencode.json` |
  | `.obor/agy/settings_override.json` | `~/.gemini/antigravity-cli/settings.json` (shared by every project of that user); agy lanes already get `always-proceed` |

  `obor config validate` warns on a file left there.
- **`agents.kinds.<kind>.job_note`**: each kind now carries its own note. Move project rules from it into
  `AGENTS.md` and delete the key: while it stays, each job carries both notes and validate warns. A kit kind's
  `plugin` line warns too; `obor setup agents` removes it from `config.json` (one in `local.json` goes by hand).

**New: `obor idle --owner "<why>"`** records that the lead waits on you. Until you answer, merge waves send the lead a
line that needs no ack and you get one "waits on you" notification instead of the 30-minute idle pings. The wait ends
at your typed prompt to the lead (Claude, OpenCode and pi leads; agy and Codex leads cannot tell), a plain
`obor idle "<why>"`, or 12 h, when it reminds once.

Hook behaviour ships in the binary: nothing to restart beyond what `make ship`'s upgrade already does.
