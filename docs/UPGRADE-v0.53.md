# Upgrading an obor project from v0.52 to v0.53

## v0.53.0 (disposable sessions, OpenCode's service, the phone push)

From v0.52.0.

**Before the install: the first serve on v0.53.0 deletes the backlog of finished sessions, and it cannot be undone.**
It deletes every session obor recorded that nothing of obor will resume: workers' sessions of merged or dropped
tasks, stopped role agents' sessions with no open work, replaced sessions. It keeps the lead's sessions, the sessions
of open tasks and open reviews, and any session a pane is running. If you want an old worker's or role agent's
transcript, copy it out first. It runs in batches of at most 5 seconds per serve pass (obor-kit: about 2,500
deletes in 5 minutes).

From now on a stopped role agent with no open work loses its session (a pane closed or at its shell counts, a crash
included): `obor restart <role>` then starts it fresh. A role agent with an unfinished brief, an open integrator job
or an open review keeps its session.

```sh
# After updating the kit, in each project's main checkout:
obor serve restart       # serve on v0.53.0; its first passes delete the session backlog
# A project with its own Codex args list: Codex agents keep no prompt history (below); commit the config after.
jq 'if (.agents.kinds.codex.args | type) == "array" and (.agents.kinds.codex.args | index("history.persistence=none") | not)
    then .agents.kinds.codex.args += ["-c", "history.persistence=none"] else . end' .obor/config.json > .obor/config.json.new
mv .obor/config.json.new .obor/config.json
obor config validate
```

**Once per machine, with the lanes idle:** `obor sessions prune` and read the dry run (it names the directories it
would delete in and the ones it keeps), then `obor sessions prune --yes`. It deletes only probe leftovers and
unrecorded sessions in obor's own worktrees (`L-NN`, the role worktrees, `merge`); recorded sessions are serve's.
Codex's thread history and OpenCode's database keep their size until an offline SQLite `VACUUM` with every Codex and
OpenCode process stopped.

**OpenCode.** Agents and the lead must run `opencode --standalone …`; a plain `opencode` command is denied, because it
can start OpenCode's background service, which resumes interrupted sessions, obor's dead workers included.
`opencode upgrade`, `uninstall`, `service …` and `pair` are denied for agents: run them in your own shell.
Recommended once per machine: add `"disabled": true` to `~/.config/opencode/service.json` (keep its other keys), so
your own plain `opencode` commands start no service either. It does not cover `opencode service start`, `pair` or the
Desktop app. On OpenCode 1.x serve logs `cannot read the claimed opencode sessions` at each start: harmless, 1.x has
no such service.

**Codex.** A project with its own `agents.kinds.codex.args` list gets a WARN from `obor config validate` until it adds
`"-c", "history.persistence=none"`; nothing is blocked. A `failed to delete session` line in serve's log for a Codex
session means the session was already gone.

**The integrator's worktree gets `lanes.ready` and `lanes.setup`** before each job starts. The first start after the
upgrade may run the setup (an install) inside the merge loop; a setup that fails in `<lanes.dir>/integrator` stops
integrator starts and raises a needs-you. If in doubt, run the ready command there once by hand.

**The phone push is optional:** `mods/needs-you-telegram/README.md` (Bun, a Telegram bot, `telegram.env` at mode
0600). A serve restart, this upgrade's included, pushes a still-open wait again after the delay.
