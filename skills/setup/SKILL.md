---
name: setup
description: Add a lane, a pane or a role agent to a project obor already set up (`obor init` sets a project up).
disable-model-invocation: true
---

# /obor:setup — add a lane / pane / role

`obor init` sets a project up: `.obor/config.json`, the lane worktrees, the panes and agents, the plugin and
`obor serve`. Use this skill to change what it made. `obor setup …` subcommands are idempotent and end with `OK …` or
`FAIL …`; read the last line, fix, rerun. Nothing is committed for you: show the user the diff and commit by explicit
path when they agree.

## Add a lane
A default `obor init` makes L-01 and L-02, so its next lane is L-03: take the next name from the config as it is now
(`obor setup show` prints the lanes).
```
obor setup lane L-03
```
Takes the next lane name (`L-01` … `L-NN`, in order) or one already configured (a rerun). It raises the config's
`lanes.count`, adds a worktree detached at the main checkout's branch under `<lanes.dir>`, symlinks `lanes.links`,
runs `lanes.setup` there. It places no pane: serve places the lane's worker pane in a lanes tab at its first dispatch (`obor setup pane L-03`
places one now, if you want it there before). A `FAIL lane_setup …` shows the command's output: fix with the user. A lane has no model: the task spec's
`Model:` line tries those models first, its `Difficulty:` level picks the rest at dispatch, and
`obor dispatch <task> --model <model>[,<model>…]` overrides both (`obor setup show` prints the levels).

## Add a pane or a role agent
Spawning panes can be blocked by the auto-mode classifier: ask the user to approve, or to run the command.
```
obor setup pane L-03                          # a lane: into a lanes tab with room, else a new tab "lanes"
obor setup role integrator                    # lead | integrator | reviewer: into a roles tab, else a new tab "roles"
obor setup role reviewer                      # reviewer gets <lanes.dir>/reviewer
obor setup role triage                        # optional bug inbox: <project.agent_prefix>-triage in the main checkout, docs/BUGS.md
```
Placement goes by the pane's kind: the lead's tab holds the lead alone; a lane's pane goes to a tab of lane panes
with room (a tab holds 4), a role's pane to a tab of role panes, else a new tab `lanes` / `roles`. A tab's kind comes
from its panes' labels; a tab with a shell in it is no kind's. `--tab <id>` splits that tab (not the lead's: refused),
`--new-tab <label>` opens a tab of that label, `--pane <id>` uses an existing shell pane. `obor setup pane` labels the pane and types the env but starts no agent (dispatch starts a fresh worker anyway); add `--start` to start it now. `obor init` and `obor setup role` likewise label their panes and start no agent (each starts on first use: a job, a review, a brief); `--start` starts it now. Panes get
`--cwd` the lane and `OBOR_ROLE` / `OBOR_LANE`; agents are named `<project.agent_prefix>-<lane lower>` (`<project.agent_prefix>-int`,
`<project.agent_prefix>-rev`, `<project.agent_prefix>-lead`); Claude agents except leads start with Remote Control and auto memory off, on a settings file obor writes (`.obor/state/settings/<agent>.json`: the user's settings with the user's plugins off and the project's `.claude/settings.json` left to itself; a lead keeps Remote Control, auto memory and the user's settings as they are).
- `FAIL tab … holds the lead's pane` → drop `--tab`, or use `--new-tab <label>`.
- `FAIL start failed in <pane> (… Trust this folder? …)` → ask the user to answer the dialog in that pane (Enter = trust,
  once per repo). `… updated itself and exited …` → run the command the hint prints (`obor restart <agent> [--fresh] --pane <id>`,
  or `obor drive <T-xx>`).
Rerunning `obor setup pane` for a lane whose agent runs is a no-op (`OK … already running`).
Optional: offer a bug-triage agent (`agents.roles.triage` = a model ref like `<model>[:<effort>]`, then `obor setup role triage --new-tab triage`): the person reports bugs to it, it keeps `docs/BUGS.md` and hands fixes to the project's lead (`templates/agents/triage.md`, override in `docs/agents/triage.md`).

## Other setup commands
- `obor setup githooks [--remove]` — sets repo-local `core.hooksPath` to `<kit>/githooks` (chaining an existing project `hooksPath` or `.git/hooks` through `<kit>/githooks/chain` and `obor.hooksChain`); `--remove` restores the chained path or unsets `core.hooksPath` when it is obor's.
- `obor setup agents` — fills missing seed kind args for configured kinds, caches each external plugin kind's manifest in `.obor/state/kinds/` (the kit's built-in kinds run in process), checks every kind's install, and writes project-file registrations when the config has a model of that kind (no kind installs anything outside the project):
  - Claude: the plugin manifest (`mcpServers` and hooks).
  - Codex: launch args (`-c mcp_servers.obor.*`).
  - OpenCode: obor's MCP server and plugin (`<kit>/opencode`, providing the file guard, session context, and hook answers) from each start's generated config (`OPENCODE_CONFIG`, under `.obor/state/`).
  - agy: `.agents/mcp_config.json` and `.agents/hooks.json`, written by `obor setup agents` and added to `rules.protected_files` (commit both).
  - pi: `<kit>/pi/obor.js` loaded with `-e` at each start (registers obor's MCP server and carries hooks and inbox).
- `obor setup mcp [--model <name>]` — read-only doctor: checks obor's MCP server (and any project hooks file) for each kind the project configures and runs `obor mcp --check`; `--model <name>` checks one model's effective start args.
- `obor setup show` — read-only table of difficulty levels, models, effort, lanes, roles, owner confirmation, and any terminal version note.
- `obor setup check` — runs the project's terminal check (see Terminals below).
- `obor setup rename --name N --prefix P` — renames the project and its agents in `.obor/config.json`, `.obor/local.json`, and the terminal workspace/panes (moving `lanes.dir` when its path carries the old name). Refuses while the project's serve service job is installed (run `obor serve uninstall` first), while the service manager cannot be asked, or while serve or an agent runs.

## Terminals
On any terminal: the project runs in the terminal `obor lead` (or `obor init`) is called from (herdr, the default, hc
or rex; kept in `.obor/state/terminal-kind`, never in the config). Called from another terminal than serve's, `obor
lead` moves the project there (serve restarted around the switch, the old terminal's records dropped, its panes
identified afresh), unless an agent of the project still runs in the old one: then it refuses, naming the agent and
its pane (`obor restart <agent> --stop`, then `obor lead` again); placement goes by the pane's kind as above,
and `obor setup check` runs the terminal's own check (`OK check: …` or `FAIL …`).
- **herdr:** workspaces, tabs and splits are herdr's; serve restores obor's panes itself after a herdr restart,
  replacing an agent herdr resumed there; `resume_agents_on_restore = false` under `[session]` in herdr's config.toml
  (optional, user-global) saves that double start. `obor setup check` has nothing of its own to check.
- **hc** (herdr-core, experimental, hc ≥ 0.1.21): obor lays herdr-app out like herdr (a space for the project, tabs
  `lead`, `lanes`, `roles`) and places each terminal by its labels. `obor setup check` reads hc's core environment and
  fails when it holds another terminal's identity (`HERDR_`, `OBOR_`, `REX_`, a Claude session's markers: a core
  started from an obor pane, another terminal or a Claude session gives every terminal that one's identity): run
  `hc server restart --fresh` from a shell outside any pane. obor serve starts a core that is down from a scrubbed
  environment and never restarts or stops one that runs. Codex starts with `--no-daemon` and OpenCode with
  `--standalone` on every terminal (each kind's fixed args).
- **rex** (Rex, experimental): the project is a Rex session labelled with its name, a tab a window, a pane a terminal
  block; obor drives the server the `rex` CLI reaches by default. `obor setup check` (and `obor init`, serve's
  connect) fails when no `rex` is on `PATH`: put `/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS`
  there (obor never runs it from the bundle itself). A block inherits the Rex server's whole environment, so every
  block obor makes drops the identity names of other terminals (`OBOR_`, `HERDR_`, `HC_TERMINAL_`, a Claude session's
  markers) before its own; Rex's own `REX_BLOCK` and `REX_SESSION` stay.
