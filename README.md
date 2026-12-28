# obor

obor runs a small team of coding agents on one repository: a **lead** you talk to, **workers** that each implement
one task in their own git worktree, an **integrator** that reviews and merges, and a **reviewer** from another model
family. Every agent runs in a visible terminal pane ([herdr](https://github.com/herdrdev/herdr), `hc` or `rex`). A background process, `obor serve`,
dispatches tasks, runs the merge checks, merges and tells the lead what needs a human.

It ships as a Claude Code plugin (`obor`: the lead skill, role texts, guard hooks, an MCP server) plus one Go binary.
Workers can be Claude Code, Codex, OpenCode, agy (Antigravity CLI) or pi (experimental, also as
the lead and every role agent, accepted on herdr: `make conformance TIER=live KIND=pi` is its live check).

> **Status:** early: built and used daily by one person on two projects. Expect rough edges and breaking changes
> between minor versions; each release has an upgrade guide in `docs/UPGRADE-v<x.y>.md` (the current minor's in
> `docs/`, older ones in the tag of their release: `git show v0.43.0:docs/UPGRADE-v0.43.md`). macOS primary;
> Linux is supported with systemd user units and `hc` or `rex` (see [Linux](#linux)).

## How it works

```
you ─── lead (Claude Code) ── writes a spec ── obor spec set T-12 .obor/drafts/T-12.md / obor dispatch T-12
                                                        │
        obor serve ── picks the first unpaused model of the spec's difficulty on the first free lane,
            │         cuts task/T-12 from the target branch
            │
            ├─ worker (lane L-01, its own worktree) ── implements, runs the task's checks, task_done
            ├─ merge slot compiles onto the target ── lane test ── integrator reviews ── merge
            └─ "needs-you" lines to the lead: a question, a hold, a failed check
```

- **Lanes** are a pool of identical worktrees (`../<repo>-wt/L-01`, …; `lanes.count` of them). A spec says
  `Difficulty: hard | medium | simple`; each level has a list of models (`agents.difficulty`), and dispatch runs the
  first unpaused model of that list on the first free lane. An optional `Model: <model>[, …]` line puts its models ahead
  of the level's list (the level's models stay the fallback); a model that is paused (`obor pause --model`) is
  skipped. `obor dispatch --model a,b` names the request's own list instead of the level's.
- **The target branch** is `merge.target_branch` (`main` unless you set another; obor-kit itself uses `staging`). Tasks
  are cut from it and merged into it: by default as a merge commit (`Merge T-xx: <title>`), or as one commit per task
  (`T-xx: <title>`) with `merge.style` `squash`.
- **Tests run in three places.** The worker runs the task's checks in its lane before it submits. After that the
  merge slot compiles the merge onto the target branch (`merge.compile`), then the lane test runs in the task's own
  lane: `merge.check`, or the smaller checks your `merge.by_path` rules pick for the changed files. The nightly
  (`nightly.at`, a local time such as `02:00`) runs `lanes.setup`, `merge.check` and `nightly.slow_check`; a failure
  of either check is red and becomes a needs-you line. The commands in `nightly.also_run` come after those, and a
  failure there is only a warning.
- **Reviews.** When the unreviewed merges exceed `reviews.due_after` (default 3; 0: never) `obor status` says
  "review due" and the lead asks for one; a hard task gets one when it merges unless `reviews.hard_tasks` is false.
  The reviewer, from another model family, reviews the merged work; its findings become fix
  tasks, and it verifies them. `obor status` and `obor web` show an open review's stage (reviewing, the lead's turn,
  fixes, verifying, approved).
- **Guards** (Claude Code hooks, Codex hooks, an OpenCode plugin, agy hooks, a pi extension) keep a worker inside its lane: no pushes, no edits outside its
  worktree, no edits to protected files unless its spec allows them.
- **The lead never merges and never polls.** serve sends it one line when something needs it, and the lead answers
  with `obor resume` or `obor drop`.
- **State** lives in serve's store (`.obor/state/obor.db`, an append-only log), not in chat. A crashed serve replays
  it and carries on.

## Requirements

- A supported terminal: [herdr](https://github.com/herdrdev/herdr) (0.9.5 or later; default on macOS), `hc` (0.1.21 or later, experimental; primary on Linux), or `rex` (experimental)
- [Claude Code](https://claude.com/claude-code) (required by `obor init`; default for the lead and integrator); optionally Codex, OpenCode, agy (Antigravity CLI) or pi (experimental) for workers and any role (lead included)
- git, jq, curl; macOS `/bin/bash` 3.2 is enough (no Go needed: the binary is downloaded)

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/foksa/obor-kit/main/install.sh | sh
```

This installs the newest release as a tree under `~/.obor/kits/` and links `~/.obor/kit` to it, links
`~/.local/bin/obor` (it prints the `PATH` line if needed), then downloads the release binary for your platform and
checks its checksum. To upgrade, run the same line again.

On macOS it also puts a small app, `obor`, in `~/Applications`. A click on it opens obor web
(`http://127.0.0.1:6267/`) in the default browser, with or without a project: the app runs `obor web open`, which
starts obor web first when it does not run. When the page cannot open, an alert says why; when obor itself is gone, the
click opens these install steps. macOS shows the app's name for obor's background processes in System Settings > Login
Items.

To remove obor from the machine, run `obor uninstall` in each project, then delete `~/.obor`, `~/.local/bin/obor` and
`~/Applications/obor.app`.

## Linux

The install above works on Linux: it writes a launcher entry, `dev.foksa.obor.desktop`, with obor's icon under
your XDG data home (`~/.local/share` by default), and a click on it opens obor web through the fixed binary's
`from <kit>` relay, as the macOS app does.
`obor init` sets up what it sets up on macOS, with systemd user units in place of launchd agents: one
`obor-serve-<project>.service` per project and `obor-web.service` for the page, kept alive by your user
manager. Notifications carry obor's name and icon through the desktop entry.

On Linux, also remove the launcher entry and its four icons — `$XDG_DATA_HOME/applications/dev.foksa.obor.desktop`
and `$XDG_DATA_HOME/icons/hicolor/<size>/apps/dev.foksa.obor.png` (under `~/.local/share` by default):

```sh
rm -f "${XDG_DATA_HOME:-$HOME/.local/share}/applications/dev.foksa.obor.desktop" \
  "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/48/apps/dev.foksa.obor.png" \
  "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/128/apps/dev.foksa.obor.png" \
  "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/256/apps/dev.foksa.obor.png" \
  "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/512/apps/dev.foksa.obor.png"
```

Not supported yet: Windows has no installer and no support. The terminal is hc first on Linux
(`docs/plan/platform.md`): herdr is not the Linux target, and Rex's server is tested too.

## First steps

### Install what obor needs

The list in [Requirements](#requirements). Run `claude` once and log in: a first-time `claude` that is not logged in
shows its own login in the lead's pane.

### Open your project in herdr

Start herdr and open a shell in a new workspace. Go to your project's directory there; an empty directory works too.

```sh
herdr
```

### Set up the project

In that shell:

```sh
obor init
```

It writes `.obor/config.json`, makes git worktrees for the workers beside your project, installs the git hooks and the
Claude Code plugin, starts `obor serve` and ends by starting the lead. If it stops with a line that starts with `FAIL`,
that line says what to fix: fix it and run the same command again. If the shell answers `obor: command not found`, the
installer printed a `PATH` line: add that line to `~/.zshrc` and open a new shell. `obor uninstall` undoes the setup.

### Answer the lead's first questions

The lead is a Claude Code session in the same pane, or in a tab named lead. In its first session it asks up to two
things: whether to commit the files git lists as uncommitted (workers see only committed files), and whether to keep
the models and the number of lanes (worktrees for workers) that obor init chose. The answers it recommends are fine
to start with.

No lead running? Start it from the project's directory:

```sh
obor lead
```

### Ask for a first change

Tell the lead what you want, in your own words, and keep the first one small. If nothing comes to mind, paste this:

```text
Look through this project and suggest three small tasks to start with. I will pick one.
```

**What you will see then**

1. The lead writes a spec, the text that says what to do, and dispatches it as a task.
2. A worker starts on it in its own worktree, in a herdr pane you can watch.
3. When the worker is done, the checks run, the integrator reviews the work, and obor merges it into your target branch
   (`main` unless you set another).
4. If something needs you on the way, the lead gets a line and asks you.

## Set up a project

In the project's directory (an empty one works: init runs `git init` and makes the first commit), inside herdr,
from a shell in a herdr workspace of its own or one where none of another project's panes run:

```sh
obor init       # the plugin, the git hooks, .obor/config.json, lane worktrees, agent panes, obor serve
```

`obor init` detects the check commands and the agent CLIs on your machine, writes the lane count, the models of each
CLI it found (`agents.models`: name → kind and model id; add an entry for a new model or version, no obor release
needed) and the models of each difficulty level, installs the plugin and the git hooks and its `obor serve` and `obor web` launchd agents,
then prints each step and the file to change (`.obor/config.json`). It ends by starting the lead. Run it once on a
machine with `claude` on PATH.
With no pane of the project open yet, init creates a herdr workspace for it. The lead's first session shows the lane
count and the models and asks you to confirm them (`agents.confirmed`).

`obor uninstall` undoes it: the project's agents, serve, panes, lane and role worktrees, task branches, git hooks and
plugin go, and `.obor/config.json`, the committed files and `.obor/state` stay (`--purge` removes the state too;
`--dry-run` lists what it would do; `--discard` also takes dirty worktrees and unmerged branches, `--force` open tasks).
`obor init` sets the project up again from the kept config.

obor commits with `--no-verify`, so your own pre-commit and commit-msg hooks never run on its lane and merge commits:
put formatting and secret scans in `merge.check` (the merge check) instead.

To bring the lead back when none is running, run `obor lead` in the project's directory: it starts the lead in its own
pane, else in this one when it is alone in its tab, else in a new `lead` tab; a project never set up runs `obor init`
first, which starts it.

## Customizing agents

Agents read the project's own committed CLI config in their start dir (a lane worktree, or the main checkout for a
role), as they do outside obor. obor starts each one with a few policy flags; a key the project file sets wins over
the flag for it:

| CLI | Project file | Key it sets | obor then leaves out |
| --- | --- | --- | --- |
| Claude | `.claude/settings.json` | `enableAllProjectMcpServers: true` or a non-empty `enabledMcpjsonServers` (a name `disabledMcpjsonServers` lists stays out whatever they say) | nothing: those `.mcp.json` servers join a lane agent's own `--mcp-config`, beside obor's (the list also approves them, so no prompt waits) |
| Claude | `.claude/settings.json` or `.claude/settings.local.json` | any settings entry (`remoteControlAtStartup`, `autoMemoryEnabled`, an `env` variable, a plugin in `enabledPlugins`, `statusLine`, …) | that entry of the agent's settings file (non-lead roles, below): the project's value applies |
| Codex | `.codex/config.toml`, top-level (before any `[table]`) | `sandbox_mode` | `-s`/`--sandbox` and its value from `agents.kinds.codex.args`, and from a custom role's `agents.roles.<name>.args.codex` |
| Codex | same | `approval_policy` | `-a`/`--ask-for-approval` and its value from `agents.kinds.codex.args`, and from a custom role's `agents.roles.<name>.args.codex` |
| Codex | `.codex/config.toml`, anywhere (dotted, or under its `[table]`) | `features.plugins`, `features.apps`, `skills.bundled.enabled`, `skills.config` | that key's `-c` option (non-lead roles): `-c <key>=false` for the user's plugins with their skills, the app connectors and the bundled skills, and `-c skills.config=[{name="<skill>",enabled=false},…]` for each skill (a dir holding a `SKILL.md`) in `~/.codex/skills`; the rest of the user's config applies, and user skills in `~/.agents/skills` stay |
| OpenCode | `opencode.json[c]`, `.opencode/opencode.json[c]` | any key | nothing, but the project's value applies: OpenCode ranks the project's config above the config obor generates for the start (`OPENCODE_CONFIG`: obor's MCP server and plugin), and that one above your user config. `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` is in every non-lead start's env (no opt-out) and hides the Claude skill dirs, `~/.claude/skills` and the project's `.claude/skills`; the user's `opencode.json`, plugins, `~/.config/opencode/skills` and `~/.agents/skills` stay. To let only the project's OpenCode workers use subagents, commit `"permissions": [{"action": "subagent", "resource": "*", "effect": "allow"}]` here (`agents.roles.worker.subagents: true` in `.obor/config.json` turns them on for workers of every CLI) |
| pi | `.pi/settings.json` | any key | nothing: the project's `.pi/settings.json` applies (pi ranks it above the user's) |

obor's MCP server, the session id, the prompt, the model ref each role and difficulty level names (`<model>[:<effort>]`,
e.g. `opus:high`) and the rest of `agents.kinds.<kind>.args` stay (change those in `.obor/config.json`: `agents.roles`,
`agents.difficulty`, `agents.kinds.<kind>.args`). The policy flags are those args: `obor init` writes Claude's
`--permission-mode auto`, Codex's `-s workspace-write -a never -c check_for_update_on_startup=false -c history.persistence=none`, OpenCode's
`--auto` and agy's `--settings '{"agentMode":"auto"}'` (agy's mode auto, folded into the start's own settings file so
obor's entries stay), and `obor setup agents` writes them for a kind with a model and no `args` key (`"args": []` means
none). agy's args may not set `toolPermission`: they reach every agent, the lead included; a custom role's args may, since
they reach that role's starts alone. A project's own non-empty
`args` list that does not set one of them, and whose CLI project file does not set the same setting either, gets a WARN
naming the flag, what its CLI does without it and the value to add. Codex reads a project's `.codex/` only when the
project is trusted in `~/.codex/config.toml`. A file that does not parse counts as
absent. `obor config validate` warns on such a file, on `disableAllHooks: true` in `.claude/settings.json` (it turns
off obor's guard hooks), on an OpenCode project config (`opencode.json[c]`, `.opencode/opencode.json[c]`) that
defines `mcp.servers.obor` (it replaces obor's server), and on a file left in a kind's `.obor/<kind>/` dir, naming the
CLI's config file its setting belongs in.

**Your own user settings.** The lead starts on your user-level settings as they are. Every other agent keeps them
too, except a default obor switches off: your plugins and skills.

A project's settings live in the CLI's own committed project config files (the table above), never in an obor file: a
scalar (`model`, `statusLine`, …) and a plugin in `enabledPlugins` win over yours, `env` wins per variable, permission
lists and hooks add up with yours, and a setting meant for obor's agents only or the removal of one of yours (a hook,
an MCP server) is the project's word for everyone who opens it. `obor config validate` warns on a file left in
`.obor/<kind>/` and names the config file its setting belongs in.

Claude agents (all but the lead) start with `--setting-sources project,local --settings <file>`: the file,
`.obor/state/settings/<agent>.json`, is written at each start from your `settings.json`. They keep every key of it
(`env`, hooks, `statusLine`, permissions, …) except: each plugin you enable is off (obor's own stays, and the
project's own `enabledPlugins` decides for the plugins it names), an entry the project's own settings set is left to
the project (the second Claude row above), and obor sets `agentPushNotifEnabled`, `remoteControlAtStartup` and
`autoMemoryEnabled` false. They lose what is not in `settings.json`: your `~/.claude/CLAUDE.md`, your rules (`~/.claude/rules`), your skills
(`~/.claude/skills`) and the skills Claude syncs from claude.ai do not reach them. `--settings` in
`agents.kinds.claude.args` is no way around the file (obor passes its own `--settings`).

Your MCP servers are not in `settings.json` but in `~/.claude.json`: a lane's agent starts without them
(`--strict-mcp-config`), a role agent keeps them. A lane's start loads the project's approved `.mcp.json` servers and
obor's own, through one `--mcp-config` holding them (`.mcp.json`'s servers its settings approve: `enableAllProjectMcpServers`,
or a name in `enabledMcpjsonServers`; a `disabledMcpjsonServers` name never joins). Strict means those are all the
agent loads: the MCP servers of other plugins and your claude.ai connectors are hidden too. Claude role agents
(designer, researcher, advisor, any non-lane role) are not strict: they keep your claude.ai connectors and Claude
Code's own servers, beside the project's approved `.mcp.json` servers and obor's. Claude artifacts is one of these
connectors (an artifact is private on publish). To give a lane worker a server, declare it in `.mcp.json` and name it
in `enabledMcpjsonServers` in `.claude/settings.json` (the first table row); a task that needs a connector that is not
an MCP server has that part done by a role agent.

Codex agents (all but the lead) keep your `~/.codex/config.toml` and get `-c` options over it: the switches of the
Codex rows above. Codex has no option that deletes one of your keys: switch an entry off in the project's own
`.codex/config.toml` the way Codex itself does (`enabled = false` on an MCP server or a plugin).

OpenCode agents keep your `~/.config/opencode` as it is. The config obor generates for a start (`.obor/state/opencode.json`
for a lead or a role agent, `opencode-lane-<dir hash>.json` for a lane's worker and drive agent, one per start dir;
named by `OPENCODE_CONFIG`, which OpenCode ranks above your own config) is obor's MCP server and plugin. A lane's config
also holds each MCP server of yours that the project's own `opencode.json[c]` does not define as its whole definition
with `"disabled": true`, so a lane's agent reaches obor's server and the project's, not yours. OpenCode still reads your
own config below it: remove a server of yours there, or define it in the project's config; `"plugins": ["-<id>"]` in
your config removes a plugin (the id its module declares, e.g. `herdr.opencode`, not its file name). OpenCode's hooks
are plugins. The project's own OpenCode config still wins over all of it.

The Codex and OpenCode trims are best effort, not a project-only view: whatever a CLI has no switch for stays visible.

**Project skills and MCP servers.**
- Skills: one tree, `.agents/skills/<name>/SKILL.md` (Codex, OpenCode, agy (gemini) and pi read it; pi also reads
  `.pi/skills`), with `.claude/skills` a symlink to `../.agents/skills` (Claude reads that). Keep the tree in
  `.agents/skills`, not in `.claude/skills`: OpenCode's switch hides the project's `.claude/skills` too. The role text
  (`docs/agents/<role>.md`) names which skills a role uses; every role sees all of them.
- MCP servers (say, a Blender server for a game project): each CLI's own project file. Claude: `.mcp.json`, with the
  approval row of the table (`enabledMcpjsonServers`) so a lane's agent loads it; Codex: `mcp_servers` in
  `.codex/config.toml`; OpenCode: `mcp` in `opencode.json`; agy: `.agents/mcp_config.json`; pi: obor's extension
  registers `.agents/mcp_config.json` servers at each start.

## Everyday commands

`obor help` (or obor web's Help page) lists every command, its usage and what it does. The ones you meet first:

- `obor lead`: start the lead in its own tab
- `obor status`: serve, lanes, agents, what needs you, the last full check
- `obor web`: a localhost page for every project on this machine (macOS keeps it up as its `obor.web` launchd agent)
- `obor dispatch T-12`: run a task on the first free lane of its difficulty
- `obor resume T-12 "<text>"`: answer a task's needs-you, send it back or re-run its gate; `obor resume nightly
  "<why>"` ends a RED full check
- `obor drop T-12 "<why>"`: stop a task's worker and free its lane

The lead's full playbook is `skills/lead/SKILL.md`; the role texts are in `templates/agents/`.

### The agent console in obor web

Each agent has a page in obor web with two tabs: **Terminal** (the agent's pane in a terminal emulator, typed into
directly; the default) and **History** (its jobs, briefs, the lines obor sent it, what you sent it, drafts not sent).
From it you type to the agent in its terminal (copy by selecting there), prompt the lead, a role agent or a drive
agent from History, send a lane worker a resume, interrupt, answer a dialog (its keys typed, or its rows clicked, in
the Terminal), and start a stopped lead or role agent
(Start and a worker's Resume show under the terminal). The **Lead** link in the sidebar and on the project page opens
the lead's page. The controls are the project's `web.control` switch (Setup → Web → Control), off by default.

Trust dialogs: obor's start answers them; one it does not answer waits in the terminal. pi shows no dialogs.

### Settings

Settings in obor web's sidebar holds what belongs to this machine rather than to a project, in
`~/.obor/settings.json` (`$OBOR_STATE_HOME/settings.json` when that is set). Its section is notifications: each kind of
note on or off (something needs you, an agent at a dialog, the lead asking you, an idle project, a failed background
restart, a terminal that is gone, obor web open to the internet, a plugin that does not run; idle and the lead's questions are off by default, and a needs-you goes only while no lead runs), how long a
dialog or the lead's question waits before its note (a worker's or role agent's dialog waits the shorter of 5 s and
`wait_delay`), daily quiet hours, a test note through this machine's desktop
notifications, and per project a mute or kinds that differ from the machine's. Each change saves the file at once;
a file that does not load, or holds a key obor does not know, shows read only until it is fixed by hand. You may edit
the file by hand too; of the agents, only a project's lead may write it, and obor's guard denies every other one.

```json
{
  "version": 1,
  "notifications": {
    "kinds": {
      "needs_you": true,
      "dialog": true,
      "lead_asks": false,
      "idle": false,
      "restart_failed": true,
      "terminal_gone": true,
      "internet_open": true,
      "plugin": true
    },
    "lead_handles_needs": true,
    "wait_delay": 60,
    "click": "terminal",
    "quiet": { "enabled": true, "from": "22:00", "to": "08:00" },
    "projects": {
      "my-project": {
        "mute": "on",
        "kinds": { "idle": true }
      }
    }
  }
}
```

The JSON above shows example overrides, not every default. Top-level settings (`version`, `notifications`, and keys
under `notifications` or `projects.<name>`) may be omitted; absent values use `version` `1`, `wait_delay` `60`, `click`
`"terminal"`, `lead_handles_needs` `true`, `idle` and `lead_asks` `false` (other kinds `true`), no quiet hours, and no
project overrides. If `notifications.quiet` is present, `from` and `to` are both required valid, different local `HH:MM`
times, even with `enabled: false`. `wait_delay` takes `0..3600` seconds: a dialog note goes after it, except a worker's
or role agent's dialog, which uses the shorter of 5 s and `wait_delay`; the lead's own dialog and `obor idle --owner`
keep `wait_delay`. `click` is `"terminal"` or `"web"` (macOS only;
Linux ignores it); `projects.<name>.mute` is `"on"` or an RFC 3339 timestamp.

## Other devices

**On a phone: an SSH tunnel, or the tailnet.** obor web listens on loopback (`127.0.0.1:6267`) and trusts every
process of your OS user (`docs/decisions.md`). From the phone, open a tunnel to the Mac and browse through it:

```
ssh -L 6267:127.0.0.1:6267 <mac>
```

then open `http://127.0.0.1:6267` in the phone's browser. Or start it by hand on the Mac's Tailscale address
(`obor web --listen <tailscale-ip>:<port>`; the launchd agent stays on loopback, and a LAN address is refused): there
is no login, and every device of the tailnet has the owner's full control of every registered project, Setup's
`web.control` switch included.

**HTTPS over the tailnet: `tailscale serve`.** `tailscale serve --bg 6267` puts Tailscale's HTTPS proxy in front of
obor web's loopback listen, at `https://<machine>.<tailnet>.ts.net`, with a certificate Tailscale issues; obor web
answers under this Mac's Tailscale DNS name beside loopback, and takes the page's writes and the terminal's socket from
it. Enable HTTPS certificates for the tailnet once in the Tailscale admin console's DNS page: the certificate's name
goes to the public certificate transparency logs, so the machine's name is public.

**What is open now.** Settings in obor web's sidebar, "Other devices", says whether other devices can open obor web, at
which address, and if not, why, with the `tailscale` command that turns the way in on or off. obor runs none of them.
When a Tailscale Funnel rule opens obor web to the internet, you get one desktop note, in quiet hours too, withdrawn
once the rule is gone.

## Plugins

Plugins are machine-wide background processes managed by `obor plugin` and supervised by `obor web` (started at login with `obor.web` on macOS or `obor-web.service` on Linux):

- `obor plugin add <dir | url | owner/repo>` — add a local directory (linked in place) or a git repository (`https://`, `ssh://`, `file://`, SCP syntax, or GitHub `owner/repo`, cloned and pinned to a commit; `--ref <tag|branch|commit>`, `--path <subdir>`). A private repository is reached over `ssh://` (`obor`'s fetch reads none of your git config or credential helpers). Shows what the plugin runs and says it needs, asks for confirmation before running anything, then prompts for required settings.
- `obor plugin set <name> [<key> [<value>]]` — set or clear settings (no key prompts for each). Secrets are read with no echo on a terminal or from stdin, never as an argument.
- `obor plugin list` — show each plugin's source, commit, state, and whether `obor web` is running (`obor plugin logs <name> [-f]` prints or follows its log; `update`, `enable`, `disable`, and `restart` also manage plugins).
- `obor plugin remove <name>` — stop the plugin and delete its code, settings, and data (`--keep-data` keeps its data directory).

obor does not sandbox plugins: a plugin runs as you and can read your files, reach any host, and run `obor` as you. Only you add or change plugins: in a plain terminal tab, or on the Settings page. obor refuses its agents the commands that change plugins. For every kit kind (each runs obor's hooks), obor's guard also refuses writes to obor's plugin files and reads of a plugin's settings and log; a plugin's code and data stay readable. A linked directory runs whatever is in it, and obor does not protect it from agents; for exact code, use a git repository.

To write a plugin, see `docs/agents/plugins.md`. For the included Telegram wait notifier, see `mods/needs-you-telegram/README.md`.

## Repository layout

```
bin/obor           the CLI shim: finds or downloads the Go binary and runs it
cmd/obor, internal Go source (make build → dist/obor; make check → the full suite: nightly, before a release)
kinds/             the kit's plugin kinds (claude, codex, opencode, agy, pi), linked into obor and answered in process
opencode/          the OpenCode guard plugin
pi/                the pi guard, MCP and inbox extension
web/               obor web Svelte frontend (built into internal/web/dist)
skills/            Claude Code skills: lead, setup
hooks/             Claude Code hook wiring (every hook is `obor hook <name>`)
githooks/          git hooks installed by `obor setup githooks`
macos/             the signed `obor.app` launcher and macOS notifier
linux/             desktop icons for the Linux launcher entry
templates/         role texts, task spec, BACKLOG/decisions templates, config examples
docs/              design (design.md, state-model.md, module-map.md), plans, decisions, the current upgrade guide
tests/             conformance, release, upgrade and test-budget suites
tools/             helper tools (`tools/affected`: affected-package selector for `make check-affected`)
scripts/           release, signing, Linux container check and live conformance scripts
mods/              optional machine-wide plugins (`needs-you-telegram`)
```

obor is developed by its own swarm: `BACKLOG.md`, `docs/decisions.md` and `docs/plan/` are that project's working
files, kept in the open.

## Releasing

See [`RELEASING.md`](RELEASING.md).

## License

MIT, see [LICENSE](LICENSE).
