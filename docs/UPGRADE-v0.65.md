# Upgrading an obor project from v0.64 to v0.65

## v0.65.0 (hook waits, Codex hooks, fewer lead lines)

From v0.64.0. Projects with no agy model need nothing by hand.

```sh
# in each project that uses an agy model:
obor setup agents
```

- **agy projects' `.agents/hooks.json`:** `obor setup agents` adds the `PostToolUse` group matching `ask_question` into `.agents/hooks.json`. Commit `.agents/hooks.json` (a protected file): an agy worker or role start refuses an outdated `obor` entry (a lead warns), and agy question waits need the `PostToolUse` group to end.
- **Codex hooks and interactive programs:** Codex hook trust needs nothing by hand: obor passes its hooks and their hashes (`-c hooks.<Event>` and `-c hooks.state`) at each start without modifying `~/.codex/config.toml`. If a Codex update rejects the hashes and stops at "Hooks need review", add `--dangerously-bypass-hook-trust` to `agents.kinds.codex.args` in `.obor/config.json` (this also trusts unreviewed user and project hooks). By default every Codex start also sets `-c features.unified_exec_tty=false`, so obor's guard checks every command. A project whose Codex agents need interactive programs, and accepts that commands typed into an open shell session then pass obor's guard unchecked (Codex's sandbox still applies), sets `features.unified_exec_tty = true` in `.codex/config.toml` or pass `-c features.unified_exec_tty=true` in `agents.kinds.codex.args` (or in a custom role's `agents.roles.<name>.args.codex`). Running Codex agents pick up obor's hooks and the setting at their next start.
- **Claude phone push notifications:** Non-lead Claude agents start with `agentPushNotifEnabled` set to `false` at their next start. A project that wants non-lead Claude agents to push to the phone must set `"agentPushNotifEnabled": true` in `.claude/settings.json` or `.claude/settings.local.json`.
- **Owner-waits (`obor idle --owner`):** An owner-wait has no 12-hour expiry. Any `obor idle --owner` wait from v0.64 that had expired after 12 hours reopens after the upgrade until your next typed prompt to a Claude Code, OpenCode or pi lead, an `obor prompt` or obor web prompt to the lead, or a plain `obor idle "<why>"` (an agy or Codex lead does not report a prompt typed in its terminal).
