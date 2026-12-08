# Upgrading an obor project from v0.50 to v0.51

## v0.51.0 (the agent page is a terminal; a project runs in the terminal obor is called from)

From v0.50.2. No pause and no edit before the install. Running agents keep working.

```sh
# After updating the kit, in each project's main checkout:
obor config validate     # a "WARN project.terminal …" line: see the hc and Rex steps below
```

**Steps by terminal.** v0.50.2 already recorded each project's terminal in `.obor/state/terminal-kind` the first time
its serve connected; v0.51 reads that record and never `project.terminal` once it exists.

- **A herdr project** (no `project.terminal` key): nothing to do.
- **An hc or Rex project** (`project.terminal` set): check that `cat .obor/state/terminal-kind` names the same
  terminal, then delete `project.terminal` from `.obor/config.json` and commit it. Type `obor lead` only in that
  terminal. Delete the key only once every project on the machine runs v0.51: a v0.50.2 binary reads the key, and none
  means herdr.
- If the record names another terminal than the key, the project runs in the record's. Type `obor lead` in the
  terminal it should run in (below).

**A project runs in the terminal `obor lead` (or `obor init`) is typed in.** Typed in another terminal while none of
the project's agents is live in the old one, `obor lead` moves the project there (serve restarted, the old terminal's
records dropped). With an agent still live there it says where and starts nothing. Typing it in the old terminal moves
the project back. A project that never served under v0.50 gets `project.terminal` recorded at serve's first start or
`obor lead`.

**The `make ship` window.** Serves follow the new binary within 30 s when idle, 30 minutes at most. Until a project's
serve has followed, `obor prompt`, `obor interrupt`, `obor answer`, the page's writes and Setup's `web.control` switch
answer `unknown method` or are refused there. `obor serve restart` makes it immediate; let a running gate or lane test
end first.

**Running agents.** A Claude session started before the upgrade posts its questions to serve only after its restart
(the plugin's hooks are read at the session's start).

**`web.control`** is off by default, per project: Setup → Web → Control, or `"web": {"control": "on"}` in
`.obor/config.json`. Off, the agent page's Terminal is view only and the page sends nothing to an agent.

**The Tailscale listen.** `obor web --listen <tailscale-ip>:<port>`, started by hand (the launchd agent stays on
loopback). There is no login: every device of the tailnet has the owner's full control of every registered project,
Setup's edits, the pause and turning `web.control` on included, so `web.control` off is no barrier there. A LAN address
is refused.

**Lane commits refuse stray files.** `task_done` (and the lane commit itself) refuses an untracked symlink that points
outside the worktree, a new untracked file over 5 MB (one Git LFS would store, too) and an executable binary, naming
each. A build output: ignore it in `.gitignore`. A file the task must add: the lead commits it on the target by hand
from the main checkout and the worker deletes its copy (`skills/lead/commands.md`, "A worker's Blocked report about a
stray file").

**Back to v0.50.2.** Remove the `web` block from `.obor/config.json` (v0.50.2's validate fails on it), put
`project.terminal` back with the word in `.obor/state/terminal-kind` for an hc or Rex project, install v0.50.2 and run
`obor serve restart`. Untested beyond reading the code.
