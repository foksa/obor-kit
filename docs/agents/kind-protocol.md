# The kind protocol

An agent kind is the part of obor that differs per agent CLI (`agents.Kind`, `internal/agents/agents.go`). Every kind
is a **plugin kind**, one obor's `internal/agents/plugin` package implements `agents.Kind` for: an executable, in any
language, that answers this protocol, or a kit kind obor links into itself and answers in process. Both speak this
protocol, so nothing above the bridge changes (`docs/plan/architecture-target.md` §2a).

**OpenCode is the reference plugin kind**: `kinds/opencode/` in the kit (the kind itself is package
`kinds/opencode/kind`, standard library and obor's `agents` only). obor links it and answers it in process
(`plugin.Local`, registered by `cmd/obor` under the name `obor-kind-opencode`; a test binary's by testkit): the same
requests and replies, no process, no manifest cache. `make build` writes one binary, `dist/obor`, which carries the
kind; no `obor-kind-*` binary is built, shipped or fetched. `opencode/obor.js` stays its hook transport.
The kit's second plugin kind is agy (Antigravity CLI), `kinds/agy`, linked and answered the same way
(`obor-kind-agy`): obor's MCP server and hooks through the project's `.agents/mcp_config.json` and `.agents/hooks.json`
(`install`'s `where: project`); its hook transport is `obor kind agy hook`, which runs obor's hook in process; its
inbox is the agentapi variables of the commands the agent runs (`inbox_record`, recorded by the agent's `obor`
commands), which its `deliver` sends with (`sent`).
The kit's third plugin kind is pi, `kinds/pi` (`obor-kind-pi`): the extension `<kit>/pi/obor.js`, loaded with `-e` at
every start, registers obor's MCP server itself (`install`'s `mcp: {where: start}`) and carries the hooks; a start
with a session id passes `--session-id <id>`, obor's own on a fresh start (`named_session`) or the resumed one (pi
opens the current directory's session of that id, or creates one under it: an id with no file yet, or one made under
another directory, starts instead of exiting or asking to fork), and a resume sets `OBOR_PI_RESUME` (unset on a fresh
start), the session JSONL under `~/.pi/agent/sessions` is its transcript, and its inbox is the
extension's per-session socket (`${HOME}/.obor/pi/<session>.sock`, named in the session-start hook's env as
`OBOR_PI_INBOX`, the kind's `inbox_record`): `deliver` posts one line there and the extension hands it to pi as a
custom message (pi appends it, or queues it while it runs) and wakes the session for a turn. A model id's `:level`
suffix is its effort when the start names none and the suffix is one of pi's levels, any other suffix being part of the
id (pi's `splitThinkingSuffix`). Its model id is checked
against `pi --list-models` run with the type's args and the selected model in the start's dir (one file per key under
`~/.obor/pi`, the model in the key), and a
model the list lacks is a start warning, not a refusal (pi itself is the authority on what it can run); the list runs
with the launch's `--approve` (the launch trusts the project) and only a launch lists, while a session
flag in the args (`--continue`/`-c`, `--resume`/`-r`, `--session`, `--session-id`, `--fork`, `--no-session`; `--session-dir`
is not one) is refused, since the start owns them; the session it
opens is named by the start's `name` (`--name`), and a project `.pi/mcp.json` server the project's committed MCP
config does not declare is a warning (`project-warnings`). `pi/verified-version` names the pi the extension was verified on: a session's start
warns once when the running pi is not that one, since a pi update may move a hook's event or a path rule. pi ignores
`trim_user`: its agents keep the user's extensions, packages and skills (pi's extensions are its
features); a project turns one off in its `.pi/settings.json`. From a tool it is headless whatever its arguments (pi
starts print mode whenever stdin or stdout is no TTY), so the guard denies a pi command unless its first argument is
one of its `except` forms, which run no agent: `--help`, `-h`, `--version`, `-v`, `--list-models`, `--export` or
`list`; the other headless forms (`-p`/`--print`, `--mode`, the config subcommands) still deny after such a first
argument, so an ambiguous mix fails closed.

The kit's fourth plugin kind is Codex, `kinds/codex` (`obor-kind-codex`): its `start` owns its fixed flag
(`--no-daemon`) and drops the args' `-s`/`--sandbox` when the project's file sets a top-level `sandbox_mode`, their
`-a`/`--ask-for-approval` when it sets `approval_policy` (Codex refuses a repeated flag), and a custom role's same flag
from the type's args (`role_args` wins the singleton), reads the project's
`.codex/config.toml` in `dir` and the user's `config.toml` and skills dir (`env`'s `CODEX_HOME`, else `${HOME}/.codex`) itself, and
registers obor's MCP server and its wait hooks as `-c` options on every start (`install`'s `where: start`); its status is `transcript` (`turn` reads the rollout), every
line is typed (`typed`), a model goes on as `-m <id>` (`model_flags`), and `install-check` turns the quarantined files
of its package (`install_files`) into a setup warning and a start's refusal.

The kit's fifth plugin kind is Claude (Claude Code), `kinds/claude` (`obor-kind-claude`): its `start` reads the project's
`.claude/settings.json`, `.claude/settings.local.json` and `.mcp.json` in `dir` and the user's `settings.json` (`env`'s
`CLAUDE_CONFIG_DIR`, else `${HOME}/.claude`) itself. A trimmed start (`trim_user`) answers one file,
`settings/<agent>.json` (the request's `agent`): the user's settings with the user's plugins off (the project's and
obor's own left on), without what the project's settings set, and the kind's own keys for a non-lead agent
(`agentPushNotifEnabled`, `remoteControlAtStartup` and `autoMemoryEnabled` false) with obor's `settings` over them;
its args load it with
`--setting-sources project,local --settings {file:settings/<agent>.json}`. An untrimmed start passes obor's
`settings` inline (`--settings <json>`, none when they are empty), less the keys the project's settings set. A lane's start (`strict_mcp`) adds
`--strict-mcp-config` and, before it, one `--mcp-config` with obor's server and the `.mcp.json` servers the project's
settings approve, unless a config of the args names obor already; `--resume` or `--session-id` (`named_session`),
`--name`, then `--` and the prompt follow. Its MCP server is the kit's plugin manifest's (`install`'s
`where: manifest`, `.claude-plugin/plugin.json`), which `--strict-mcp-config` hides, so `mcp_lane` is `call: true`
(its `mcp-lane` reads the start's argv). Its inbox is Claude Code's messaging socket (`inbox_socket`), its server
definitions belong in `.mcp.json` (`mcp_project_file`), and its status is `terminal`. Its `delete-session` removes the
session's transcript, tool results and file history under the config dir and, when `scratch` names a Claude
scratchpad path (`<temp base>/s/<digits>/scratchpad`, owned by the user, no symlink in its way), renames that
`<digits>` folder to a free `obor-deleted-<digits>` name in `s/` and starts one detached `/bin/sh` with the paths as
its arguments for it and the `obor-deleted-<digits>` leftovers in `s/` (this user's plain folders, never a symlink),
returning at once with a `said` that the folder is being removed and, when `s/` holds `obor-deleted-<digits>` folders
older than an hour by their change time, how many and one of their paths. The process gives the owner `u+rwx` to each
directory at or below those paths that lacks it, top down and before descending into it (directories only, never
following symlinks), then removes the paths with `/bin/rm -rf --`; a failure in the walk does not stop the removal.

## Register one

```json
"agents": { "kinds": { "mykind": { "plugin": "tools/obor-kind-mykind", "args": ["--auto"] } } }
```

- `agents.kinds.<name>.plugin`: the executable (relative: to the project root). `<name>` is the kind's name everywhere
  (`agents.models.<model>.kind`, herdr's `--kind`). On herdr a kind's name must be one of herdr's agent kinds.
- A kit kind (`claude`, `codex`, `opencode`, `agy`, `pi`: `config.KitKinds`) needs no line: obor answers it in process (`plugin.Local`
  has its handler), so no process runs, no manifest is cached, and `obor setup agents` and serve skip it. A plugin
  line for a kit kind's name overrides it and runs as any plugin kind. `obor init` writes no line for them.
- `obor config validate` checks the file is executable and that its `describe` answers with a manifest of `<name>`.
- obor serve runs `describe` and caches the reply (the **manifest**) as `.obor/state/kinds/<name>.json` at its start
  and again once the command's mtime (or its path) differs from the cached one; `obor init` and
  `obor setup agents` cache it too (setup agents then runs `install`, whose answer `obor setup mcp` checks). A call that runs
  the command describes it again by itself, too, once the command changed.
- What the manifest answers is read from the cache, never by running the command: hooks and the guard load the config
  and run no process. A kind with no cache has no answers: every call that would run it fails
  with `kind <name>: no manifest cached (…): run obor setup agents`, and the guard denies every command that runs its
  program (its headless forms are unknown).

## One call

obor runs `<command> <call>` with one JSON object on stdin and reads one JSON object from stdout; the process exits.

- The request always has `"version": 1` and `"call": "<call>"`, then the call's fields below.
- A request and a manifest may gain fields: a kind ignores the ones it does not know.
- The reply must have `"version": 1`. `"error": "<why>"` in a reply makes the call fail with that text.
- The command runs in its own process group with obor's environment, under a timeout: `describe` 10 s, `install`
  30 s, `start` and `turn` 5 s, `turn` `what: context` 1 s (it runs inside a lead's hook and under serve's lock),
  `deliver` 3 s, `not-ready`, `install-check`, `mcp-lane`, `dialog` and `no-input` 2 s, `efforts` 10 s. A kit kind answered in process runs under no
  timeout: it runs no process. A timeout, a non-zero exit (its stderr's first line is quoted), a reply that does not
  parse or names another version is an error naming the kind and the call:
  `kind mykind: start: no reply within 5s`, `kind mykind: turn: exit 3: boom`, `kind mykind: deliver: malformed reply: …`.
- Bytes (a transcript's tail, a file's contents) travel as JSON strings (text).
- `env` in a request is a snapshot of the variables the manifest's `env` names (from the start's environment where
  obor has one, else obor's own).

## The calls

| Call | Request fields | Reply | Implements (`agents.Kind`) | When |
|---|---|---|---|---|
| `describe` | — | the manifest (below) | `Name`, `Caps`, `Efforts`, `Vars`, `Stop`, `Headless`, `Transcript`, `InboxRecord`, `MCPRegistration.Lane` | `obor setup agents`, `obor config validate`, a changed command |
| `start` | `env`, `kit`, `args`, `role_args`, `settings`, `resume`, `prompt`, `name`, `agent`, `effort`, `strict_mcp`, `trim_user`, `no_subagents`, `session`, `write_dirs`, `dir`, `root`, `probe_dir`, `check` | `args` (argv after the binary), `env` (variable → value, "" unsets), `files: [{name, bytes}]`, `warnings` (lines obor logs, a start's notes on what it could not check: no failure) | `StartWhole` (`agents.Whole`) | once per agent start, with every field of the start: its argv, env and files applied together; also the effort check (`check: true` with `args` and `effort` alone: `agents.ArgsChecker`) and `obor setup mcp --model`'s start check (`check: true` with the whole start: `agents.Start.Check`), each writing no file, and a check reads no CLI live data that runs project code |
| `not-ready` | `screen` | `why` ("" ready) | `NotReady` | per poll during a start, when the manifest says `not_ready: {call: true}` |
| `install` | `kit`, `root`, `env` | `mcp: {where, path, key, entry, unpinned}`; optional `hooks: {where, path, key, entry}` | `Install` | `obor setup agents`, `obor setup mcp` |
| `install-check` | `files: [{path, flags}]` (the manifest's `install_files` that carry `com.apple.quarantine`, beside the kind's program on `PATH` with its symlinks followed, in `install_files`' order, each with its flags) | `warnings` (lines `obor setup mcp` prints), `refusal` ("" the start may go ahead) | `agents.InstallChecker`, `agents.StartChecker` | on macOS, when the manifest names `install_files` and one of them is flagged: `obor setup mcp`, each launch (a worker's or role's start is refused, a lead's or drive's warns); a failed call is the warning and the refusal |
| `turn` | `what: last` + `tail`; `what: session` + `first`; `what: context` + `tail`; `what: reset` + `error`, `details`, `at` | last: `ok`, `turn: {id, error, details, ended, reset}`; session: `ok`, `session: {id, cwd, started}`; context: `ok`, `context: {tokens, at, ttl}`; reset: `limited`, `reset` | `LastTurn`, `Session`, `Context`, `Reset` | per transcript poll (status `transcript`), a launch finding a session, the handoff reminder, a stop on an error |
| `deliver` | `text`, `record` | `ok`, `why` (ok false: why the record is no inbox), `delivery: {typed, socket, lines, sent}` | `Deliver` | per line delivered, unless the manifest says `typed: true`; `sent`: the kind delivered the text itself (agy's `agentapi send-message`), no socket; a send it tried and was refused answers `error` (the reason: nothing delivered); an empty `text` checks the record and sends nothing |
| `dialog` | `rows` (a screen's text split at `\n`, a `\r` dropped: row i is the page's row i) | `ok` (a dialog of the kind's found), `dialog` (`permission`, `question` or `trust`), `free` (a question's free-text choice's digit, 1-9; 0 or absent: none), `typed` (that choice holds text typed in the terminal) | `Dialog` (`agents.DialogOnScreen`) | serve's answer with a text, for an agent blocked at a dialog, under any note (the note may name the type, never the free-text choice), and the screen correction of a terminal's idle or done at a dialog (`port.AtDialog`, a stop's look at its pane), when the manifest says `dialog_call: true` |
| `no-input` | `rows` (as `dialog`'s) | `why` (why the agent takes no typed input on this screen; "" it does, or the rule does not know the screen) | `NoInput` (the function `agents.NoInput`) | in front of every prompt typed into a pane whose agent is not working (`port.InputRule`, the pane's whole screen), when the manifest says `no_input_call: true`: a `why` refuses the prompt before any key |
| `project-warnings` | `dir` | `warnings: ["<file>: <why>", …]` | `agents.ProjectChecker` | `obor config validate`, when the manifest says `project_warnings: true` (the kind reads the project's CLI files in `dir` itself) |
| `mcp-lane` | `kit`, `args` (a lane's whole start argv, obor's own additions in it) | `how`, `registered`, `static` | `MCPRegistration.Lane` | `obor setup mcp --model`, when the manifest says `mcp_lane: {call: true}`; a failed call is its error, nothing registered |
| `delete-session` | `env`, `id` (a session obor recorded and is done with), `transcript` (the path the session reported, "" none), `scratch` (the session's scratch folder path, "" none or kept because another session still names it; a kind that does not use it ignores it) | `said` (what it removed, one line; "" nothing to say) | `DeleteSession` (`agents.SessionDeleter`) | serve's session delete, when the manifest says `session_delete: true`: once the agent's process is confirmed gone and nothing of obor resumes the session (a lane's task merged or dropped, a stopped role agent with no work open, a session a newer one replaced; never the lead's). A session already gone is a success (a delete runs again after a crash); an id that is empty, a flag or a path is refused. A failed call is said in serve's log and never fails the stop, merge or drop |
| `release-claims` | `env`, `ids` (the session ids obor recorded for an agent whose process is confirmed gone) | `released` (the ids whose claim was cleared), `warning` ("" none; a missing database, another schema or a busy one, said fail-soft) | `ReleaseClaims` (`agents.ClaimReleaser`) | a stop's success and a restart's stop half, when the manifest says `claim_release: true`; the kind clears its own database's claim on each id (the session stays) |
| `release-orphan-claims` | `env`, `recorded` (this project's recorded session ids for the kind), `keep` (the session ids live panes' agents own) | `released`, `left` (the claimed sessions no recorded id named, left alone), `warning` | `ReleaseOrphanClaims` (`agents.ClaimReleaser`) | serve's first connect, when the manifest says `claim_release: true`: the kind clears the claims of the recorded ids `keep` does not name, never another claim, and counts the rest in `left` |
| `efforts` | `model` (the model id, "" none), `args` (the model's args) | `efforts` (the list the CLI states for that start; none: it states none here, any effort passes), `source` (where the kind read it: `claude 2.1.335 --help`), `warning` (a cached list in place of one it could not read, or none read: obor logs it as a WARN) | `agents.EffortLister` (in place of the manifest's `efforts`) | when the manifest says `efforts_call: true`: `obor spec set`, dispatch, a move, the drive, `obor config` edits and validate, a launch, and the Setup page's list; hooks never run it. An effort outside the list is refused naming the list and its source; no list passes it (with the warning a WARN naming why); a failed call is no list, its error the WARN. A kind keys what it reads on its CLI's binary (`agents.EffortsCache`: the binary's resolved path, size and mtime; per obor process for a list that changes without a binary change) |

An install reply registers nothing user-global: `mcp.where` is
`manifest`, `start` or `project`, never `config`, and no `plugin` link is in it. A reply that carries either is refused
with an error naming the field; a kind registers per launch or through the project's own files.

`where: project` is a file the project commits: `path` relative to the project's root (the request's `root`; an
absolute path or one with `..` is refused), `key` the obor entry's place in the file's JSON (outermost first), `entry`
the entry. `obor setup agents` writes the entry into the file, keeping its other entries, when the config has a model
of the kind, and adds the file's path to `rules.protected_files`; the lead commits both. `obor setup mcp` checks the
entry and, since such an entry names `obor` by `PATH`, warns when the `obor` on `PATH` is not the running kit's.
agy's: `{"where": "project", "path": ".agents/mcp_config.json", "key": ["mcpServers", "obor"], "entry": {"command":
"obor", "args": ["mcp"]}}`. With no `root` (outside a project) the path stays as the reply names it.
`hooks` is a kind's hooks entry in a file of the project, `where: project` only (any other `where` is refused), written
and protected by `obor setup agents` as `mcp`'s is; agy's: `.agents/hooks.json`, key `["obor"]`, its named hook.

Times are RFC 3339 strings ("" none).

`turn` `what: context` is the kind's own transcript format: the tail's last main-chain line with a token count, its
time and the cache TTL the line names (`"1h"`, `"5m"`, `"30m"`; `""` none). obor reads a session's context this way
(`project.ContextOf`): the file's last 400 lines go to the kind the session is recorded as, that kind alone (a kind
that keeps no transcript is not asked); a kind whose format the tail is not answers `ok: false`.

`dialog` names the type of the dialog at the screen's bottom, from the kind's own frame text (its hint row and a row of
the dialog above it: Claude's `Do you want to proceed?`, its question's `Type something.`): `permission`, `question` or
`trust`, the types of `caps.dialog`; on a question, `free` is the digit of its free-text choice as the screen shows it
(Claude's by its place above the rule over `Chat about this`, also while it holds typed text, then `typed`; the other
kinds' by its label, `agents.FreeChoice`: `Type your own answer`, `Other`), 0 for a question without one (Claude's
review tab, `1. Submit answers` / `2. Cancel`, where Enter submits). obor asks it for an agent blocked at a dialog:
serve's answer reads the pane's screen once, after its read of the pane and before any key, and types a text only where
that type's `caps.dialog` says `text` and the screen shows a free-text choice (`wire.DialogAnswer`). obor web's agent
row carries the dialog type its terminal's note names (`agents.DialogOf`), and its page answers the dialog in the
Terminal: the dialog's keys and its rows' clicks are the Terminal's input, a lane worker's or the integrator's only
while serve's status says it is blocked, under the project's `web.control`. A note that names a type wins
for the type; the screen still names the free-text choice (none without a screen read). A screen the rule does not
recognise answers `ok: false`: no type, so no text and no digits (fail closed); a reply naming another word is no type
too, and a `free` on any dialog but a question, or past 9, is none. A kind whose manifest does not say
`dialog_call: true` is never asked; a failed call is no type, logged.

`no-input` names only the screens the kind knows lose a typed text: OpenCode's before it has drawn, its input box with no
loaded model, its "What's new" dialog. A screen it does not know answers `""` and the text is typed. It is no `not-ready`:
that one says the start failed, this one that the same agent takes the text later (a resumed session's wake is tried again
until then, an owner prompt is refused). A failed call is `""`, logged.

### start: the closures as data

Three things a start needs from obor's side travel as data:

1. **Read a file**: the kind reads it itself. `dir` is the start dir (the agent's cwd), where a project's
   committed CLI config lives; the plugin decides what of it outranks obor's flags.
2. **Write a state file** (`Start.WriteState`): each of `files` is written as `<name>` in the project's state dir
   (`.obor/state/<name>`, a name, no `..`), and every `{file:<name>}` in the reply's `args` and `env` values is replaced
   with its path.
3. **Whether a lane's start gets obor's MCP server** (`MCPRegistration.Lane`): the manifest's `mcp_lane`, or with
   `call: true` the kind's `mcp-lane` reply.

A kind's `start` owns its own fixed flags, only what obor's wiring needs (Codex `--no-daemon`, OpenCode `--standalone`,
pi `--approve`): it puts them in the `args` it returns, around the type's args given in `args` (the model's flags, then
`agents.kinds.<kind>.args`). A custom role's `agents.roles.<name>.args.<kind>` travel apart, as the start's
`role_args`, so a kind can tell them from the type's; a kind whose manifest does not name `role_args` gets them
appended to `args`, after the type's. A policy flag an agent CLI's release or the owner may change is no fixed flag: the
permission, approval, sandbox and startup flags (`config.SeedFlags`, `internal/config/models.go`; listed in
`docs/design.md` "Config") are `agents.kinds.<kind>.args`, which `obor init` writes and `obor setup agents` fills when
the key is absent (`config.UpgradeKindArgs`; `"args": []` means none and stays). A project's own non-empty list that
does not set one of
those flags gets a WARN from `obor config validate` and `obor setup agents`, naming the flag, what the CLI does without
it and the value to add, unless the CLI's project config file sets the same setting; `"args": []` stays silent. agy
takes the last `--settings` alone, so its kind folds the args' object into the start's own settings file instead of
passing it beside that file: obor's entries stay, the project's keys laid over them. A `toolPermission` in those args
is refused: they reach a lead's start too, and a lane's always-proceed is obor's. A custom role's `--settings`
(`role_args`) is laid over the kind's by top-level key, the role's value winning, and may name a `toolPermission`: it
is the role's own, and a lane's always-proceed still follows it.

`agent` is the agent's name (`agents.Start.Agent`), for a kind that writes a state file per agent (Claude's
`settings/<agent>.json`); "" names none.

Every variable in `env` that gives a value must be among the manifest's `vars` (`agents.Kinds.Vars`: a start unsets
every registry var it does not set). A variable `env` names empty that `vars` does not is one this start clears from
the pane's shell (OpenCode: a lane's `OPENCODE_CONFIG_CONTENT`, the user's inline config layer); every other kind's or
role's start leaves it as the pane has it.

`strict_mcp` (`agents.Start.StrictMCP`) is true for a lane's agent (a worker, the owner's drive agent): the kind hides
the user's own MCP servers where its CLI has a way (Claude's `--strict-mcp-config`, OpenCode's generated config); a
lead's start and a role agent's keep them.

`no_subagents` (`agents.Start.NoSubagents`) is true when the role's subagents switch is off
(`agents.roles.<role>.subagents`; unset: off for the worker, the drive agent and the integrator, on for the rest):
the kind switches off its CLI's subagent tools where it has them (Codex's `-c agents.enabled=false`; Claude's
`permissions.deny` of `Agent` and `Workflow` in its settings file; OpenCode's `permissions` deny of its `subagent`
tool in its generated config); a start whose role's switch is on keeps them.

`trim_user` (`agents.Start.TrimUser`) is true for every agent but a lead: the kind switches off its default part of
the user's own settings (the user's plugins and skills, as far as its CLI has a switch); every other user setting
applies. A lead's start has `trim_user` false and keeps the user's own settings untrimmed.

`probe_dir` (`agents.Start.ProbeDir`) is the dir outside every checkout the agent probes in (`project.ProbeDir`, resolved);
a kind whose CLI asks before a write there adds the rules for it to its start (agy: `read_file(<dir>)` and
`write_file(<dir>)`), and a kind with no such prompt ignores it.

`root` is the project's root. A setting a project wants for its agents goes in the CLI's own project config
(`agents.ProjectConfig`: `.claude/settings.json`, `.codex/config.toml`, `opencode.json`, `.pi/settings.json`; agy's is
the user's saved settings), which the kind reads itself from `dir` where its CLI does.

OpenCode: `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` in `env` on a trimmed start ("" for a lead) hides the Claude skill
dirs only; its generated config holds obor's own entries, and a lane's start disables the user's own MCP servers the
project's `opencode.json[c]` does not define. A lane's start also names `OPENCODE_CONFIG_CONTENT` empty, so no server
of the user's inline config reaches it; a lead's or role's start names it not at all, so the pane's own value stands.
What the CLI has no switch for stays visible.

## The manifest

```json
{
  "version": 1,
  "name": "mykind",
  "status": "terminal",
  "caps": {"hooks": "none", "after_interrupt": "unknown", "while_working": "unknown", "inbox": false, "hook_answers": false, "typed_prompts": false,
           "resume": true, "skills": false, "sessions": false, "named_session": false, "project_plugin": false,
           "model_arg": false, "version_var": "", "app": "",
           "dialog": {"permission": {"digits": true}, "question": {"digits": true, "text": true, "keyed": false}}},
  "efforts": ["low", "high"],
  "efforts_call": false,
  "role_args": false,
  "vars": ["MYKIND_CONFIG"],
  "env": ["HOME", "MYKIND_HOME"],
  "env_defaults": {"MYKIND_HOME": "${HOME}/.mykind"},
  "stop": {"quit": "/exit", "second_enter": false, "clear_input": ["ctrl+u"], "interrupt": ["esc"], "after_escape": [],
           "program": "", "dialog": {"option": "Quit anyway", "key": "(\\d)\\. Quit anyway"}},
  "headless": {"programs": [], "subcommands": ["run"], "anywhere": [], "value_opts": ["--model"], "short_opts": ["-np"],
               "print_flag": false, "flags": ["--prompt"], "always": false, "except": [],
               "required_flag": "", "required_why": ""},
  "claim_release": false,
  "session_delete": false,
  "transcript": "${MYKIND_HOME}/sessions/{sid}.jsonl",
  "inbox_record": ["MYKIND_INBOX"],
  "not_ready": {"pattern": "Updating", "why": "is updating itself"},
  "typed": true,
  "inbox_socket": {"socket": "MYKIND_SOCKET", "token": "MYKIND_TOKEN"},
  "mcp_lane": {"how": "MYKIND_CONFIG (the start's generated config: {kit}/bin/obor mcp)", "registered": true, "static": false, "call": false},
  "project_warnings": false,
  "dialog_call": false,
  "no_input_call": false,
  "project_config": ".mykind/settings.json",
  "mcp_project_file": ".mykind/mcp.json",
  "job_note": "You run in mykind, not in a sandbox: obor's extension enforces the role text's denials.",
  "model_flags": ["-m", "--model"],
  "hook_off": {"flags": ["--bare"], "settings_flag": "--settings", "settings_key": "disableAllHooks"},
  "install_files": ["mykind", "mykind-helper"]
}
```

| Field | Meaning (the `agents` field it fills) |
|---|---|
| `version`, `name` | 1, and the config's `<name>`: anything else is refused |
| `status` | where the agents' status and turns come from (`Caps.Status`): `terminal` (the terminal's agent detection: herdr's own, else the `app` an agent reports in OSC 7501), `hooks` (the kind's hooks report turns), `transcript` (`turn` reads them from the session's transcript) |
| `caps` | `Caps`; `hooks` is `none`, `native`, `plugin` or `start` (`HookTransport`; "Hook transport" below); `after_interrupt` is what the kind leaves in its input line after an interrupt: `empty`, `restores` (the interrupted prompt comes back) or `unknown` (absent: `unknown`; the fact a client uses to offer "replace the input" only where it is needed); `while_working` is what the kind does with a prompt typed while its agent works: `steers` (the agent takes it in the running turn), `queued` (it waits until the turn ends) or `unknown` (absent: `unknown`; the fact a client uses to tell the owner what a typed prompt will do); `dialog` is what the kind's dialogs take per type (`permission`, `question`, `trust`; `Dialogs`): `digits`, a digit alone chooses and confirms a numbered choice, `text`, text typed with Enter reaches a free-text choice (absent: false; serve's answer types text only into a dialog whose type, as the blocked pane's note names it or else the kind's `dialog` call finds on its screen, says `text`, never into a permission dialog, where Enter approves), and `keyed`, a text reaches that choice only after the choice's own key, which opens or selects it (absent: false; serve refuses a text sent with no key before it, `wire.BareText`: the owner types it in the agent's terminal; the kit's Claude, OpenCode and agy kinds say true, Codex false); `hook_answers` (absent: false) says its hook transport acts on the answers of `user-prompt-submit` (the context) and `stop` (the block), so a lead of it with no live inbox (none, none recorded, or its socket gone) takes its lines through them (design
"Lines to the lead"); `typed_prompts` (absent: false) says its `user-prompt-submit` carries a person's typed text only for a prompt a person typed (obor's own lines come tagged `[obor] ` or `[obor `), so the lead's hook reports the owner's typed prompt to serve (an owner-wait's end; design "Lines to the lead"); `app` is the name its agents report in a terminal's status (hc's OSC 7501 `status.app`; `""`: the kind's name). `Caps.Transcript` is `transcript` being set |
| `efforts` | the values a model ref's `:<effort>` may take (`Efforts`; none: no effort) |
| `efforts_call` | the kind answers `efforts` (the list its CLI states per start), which obor checks in place of `efforts`; absent: `efforts` is the list |
| `role_args` | the kind's `start` reads the role's args as their own field (`role_args`), apart from the type's `args`; absent: obor appends them to `args`, as a kind without the field takes them |
| `vars` | every variable `start`'s `env` may set (`Vars`) |
| `env` | the variables obor snapshots into each request, and the only ones `transcript` may name |
| `env_defaults` | the value a variable of `env` takes in `transcript` when the environment has it empty, `${VAR}` of `env` in it (Codex's `CODEX_HOME`: `${HOME}/.codex`); one empty there too: no transcript |
| `stop`, `headless` | `Stop` (the quit recipe; `dialog.key` a regular expression; `clear_input` the keys that clear the input line, which an owner prompt with `clear` sends before its text, and which a stop sends before its quit; `interrupt` the keys a stop sends a working agent, each on its own, absent or empty: one `esc`) and `Headless` (the argv forms the guard denies; `programs` empty: the name; `flags` are long flags that run it headless, as `print_flag` is `-p`/`--print`; `short_opts` are a kind's short options of more than one letter, `pi`'s `-np`/`-ne`, which the guard reads whole rather than as a cluster holding `p`; `always` and `except`: the program runs headless from a tool whatever its arguments, so the guard denies it unless its first argument is one of `except`, the forms that run no agent (`--help`, `--version`, `list`); the other denied forms still count after such a first argument; `required_flag` and `required_why`: a long flag every run must carry before `--` (opencode's `--standalone`), denied naming the flag and `required_why`, unless its first argument is one of `except`) |
| `claim_release` | the kind answers `release-claims` and `release-orphan-claims` (`agents.ClaimReleaser`): clearing, in its own database, the resumable claim its CLI holds on a stopped agent's sessions; absent: no call is made |
| `session_delete` | the kind answers `delete-session` (`agents.SessionDeleter`): deleting one of its CLI's saved sessions once obor is done with it; absent: its sessions stay (serve says so once) |
| `transcript` | the glob of a session's transcript: `{sid}` the session id, `${VAR}` a variable of `env` (one empty, its `env_defaults` value aside: none) |
| `inbox_record` | the variables whose values, as a JSON object, are a session's inbox record (written by the SessionStart hook from its env, and by any `obor` command run with them in its env but `obor hook`, `obor kind`, `obor mcp` and `obor from`; given back to `deliver` as `record`); one empty: no record. The writer asks `deliver` (empty `text`) for the record's socket, or `sent` (the kind sends with it), and keeps that beside the record: `obor serve` posts only while that socket is there, or while no send with a `sent` record was refused (a refusal marks it; the next `obor` command that records it clears the mark); else the lead's hooks take its lines |
| `inbox_socket` | `{socket, token}`: the variables of an inbox record that names its socket itself, `{"socket": <socket's value>, "token": <token's value>}` (`token` omitted when it names none or is empty); the socket's empty: no record. In place of `inbox_record` (Claude's: Claude Code's messaging socket and token); the guard reads the socket from the record directly, and only the SessionStart hook records it |
| `not_ready` | `{pattern, why}`: a regular expression on the start's screen, `why` the reason; `{call: true}`: run `not-ready` per poll; absent: ready once started |
| `typed` | every line is typed into the pane: `deliver` is never called |
| `mcp_lane` | `obor setup mcp --model`'s answer for a lane's start: how (`{kit}` the kit install names), registered, static (served by an installed file setup checks); `call: true`: run `mcp-lane` with the start's argv instead |
| `project_warnings` | the kind answers `project-warnings` |
| `dialog_call` | the kind answers `dialog`, the type of the dialog on a screen (`Caps.DialogCall`); absent: false, and it is never asked (the kit's Claude, Codex, OpenCode and agy kinds say true; pi has no dialogs) |
| `no_input_call` | the kind answers `no-input`, why its agent takes no typed input on a screen (`Caps.NoInputCall`); absent: false, and it is never asked (of the kit's kinds OpenCode says true) |
| `project_config` | the CLI's config file a setting for its agents belongs in (`agents.ProjectConfig`), relative to a project's root (agy's: the user's saved settings): `obor config validate` names it in its warning on a file left in the project's `.obor/<name>/` dir |
| `mcp_project_file` | the file of a project its MCP server definitions belong in when it is not `project_config` (`agents.MCPProjectFile`, Claude's `.mcp.json`), relative to the root; absent: `project_config` |
| `model_flags` | the spellings of the flag a model id goes on the args with (`agents.ModelEditor`, `config.Model`): one of them in the args takes the id in place, else the first is appended; absent: `--model` |
| `hook_off` | the args that switch off the hooks obor's guard rides on (`agents.HookOff`): `flags` alone, and `settings_flag`'s inline JSON value naming `settings_key` true (`{"disableAllHooks": true}`); `obor config validate` refuses one in `agents.kinds.<kind>.args` or a custom role's `agents.roles.<name>.args`; absent: none |
| `install_files` | the files of the CLI's package beside its program on `PATH` whose `com.apple.quarantine` obor reads on macOS for `install-check`; absent: no check |
| `job_note` | the kind's note (`agents.JobNoter`): the text every work job of the kind's agents carries after the job's wake, what the CLI does that the job must know (`obor's extension, not a sandbox, enforces the role text's denials`); `""` none. A project's own rules belong in its `AGENTS.md`, not here |

## Where the core branches on status

`Caps.Status` says where a kind's agent status and turns come from. The core reads it through `agents.TurnsRead` (status `transcript`) in
`AgentActivity.Turn` (`internal/app/activity.go`, answered by `internal/activity`) and `internal/app/stopped.go`
(`turnsRead`: a worker's or role agent's stop and its end are read from the transcript). `terminal` and `hooks` change
nothing yet: the terminal's agent detection still gives every pane its status. Claude: `terminal`, Codex `transcript`,
OpenCode `terminal`, agy `terminal`, pi `terminal`.

## Hook transport

A kind's hooks reach obor as `obor hook <name>`: `hooks: native` is the CLI's own hooks file running it (Claude
Code's plugin `hooks/hooks.json`), `hooks: plugin` is obor's plugin for the CLI, which maps the CLI's events to the
same calls (`opencode/obor.js`, `pi/obor.js`; agy's transport, which the project's `.agents/hooks.json` runs as `obor kind agy
hook`: that command answers in process, and agy's transport runs obor's hook in process too, so a tool call starts
obor once after the shim), and `hooks: start` is a start's own args registering the hooks (Codex, `kinds/codex/kind/hook.go`:
`obor kind codex hook guard` is the guard, `obor kind codex hook` the waits on the owner, the role's `obor show` line at `SessionStart` and a lead's lines; the turns
come from the transcript). A transport
reads its CLI's event, runs `obor hook <name>` with the event's JSON on stdin and reads the answer; a transport that only rewrites events holds none of obor's rules. The hooks read the agent from
its environment (`OBOR_ROLE`, `OBOR_LANE`, `OBOR_PANE`, and the pane's own variable: herdr's `HERDR_PANE_ID`, hc's
`HC_TERMINAL_ID`, Rex's `REX_BLOCK`), so a transport passes it through.

`bin/obor` runs both of those on its hook path: it never fetches a binary there, runs the first one that has the
command (`hook <name>`, or `kind` for `obor kind <name> hook`), and
with none answers for the hook — a deny with the repair hint for `pre-tool-use`, nothing for the other hooks, and for
`obor kind <name> hook` by event: an event named PreToolUse or carrying a tool call in a running project is denied
with the repair, one elsewhere nothing (agy's own check decides), nothing for the other events. `obor kind codex hook
guard` with none exits 2 with the repair on stderr in a running project, 0 elsewhere.

Every hook exits 0 but `pre-tool-use`'s denial, and a hook never fails: an unreadable event allows, and a kind's hook
answers one by the rule above.

- **An allow is no opinion**, never an approval: a transport maps it to its CLI's fall-through, which leaves the call
  to the CLI's own permission check. agy's is no output (exit 0), never `ask` or `allow`: `ask` makes agy prompt for
  every tool with no native rule and ignores its grants (`docs/research/agy-probes.md` P17, P19), while no output
  keeps agy's own check and grants in force for every tool with a native rule and runs a tool with none.
- **When `obor hook` fails or is too slow** (not found, a non-zero exit but `pre-tool-use`'s 2, no answer within the
  transport's bound), the transport still answers, per hook: `pre-tool-use` a deny naming the failure (obor cannot
  guard the call); every other hook nothing (no context, no block). Outside an obor project a transport runs no hook
  and answers nothing (a tool call: nothing, so the CLI's own check decides).
- **`session-start` runs once per conversation the CLI starts**, again after a clear (a new conversation), and not
  for a resume: the session record comes from it, and a resumed conversation already has its context. A transport
  whose inbox lives in its own process runs it at a resumed session's start too (OpenCode's plugin, which reads the
  session id from `OBOR_OPENCODE_RESUME`, the variable the kind's start sets on a resume): the session's inbox
  exists from that start, not from its first turn. It runs it only for the agent's own session: a transport that can
  see child sessions (a subagent's) asks its CLI for the session's parent first (agy's: the event's
  `rootConversationId`), and a child never runs `session-start`, is never recorded and never
  gets an inbox. Its events name the kind in `agent_kind`.

| `obor hook` | The event fields it reads | The answer |
|---|---|---|
| `pre-tool-use` | `tool_name` (`Bash`, `Edit`, `Write`, `MultiEdit`, `NotebookEdit`, `mcp`, `unguarded`, `subagent`; any other allows), `cwd`, `session_id`, `tool_input.command`, `tool_input.file_path` (or `notebook_path`), `tool_input.run_in_background`, `tool_input.description`, `tool_input.mcp_server`, `tool_input.mcp_file`, `tool_input.tool`, `tool_input.why` | exit 0: allow, no output (one line on stderr after a recovered panic, which also allows), an allowed background Bash call recorded for the `stop` hook; exit 2: deny, one line `obor: <reason>` on stderr |
| `session-start` | `cwd`, `session_id`, `transcript_path`, `scratchpad_dir` (the session's scratch folder, "" none), `agent_kind` (a kind's transport names its kind: the session's kind when the config knows it, else the kind the agent runs as) | obor's context lines on stdout (role, lane, task, the spec's protected files, the hooks line, the role text; a `WARN` line for unknown config keys, or the one line of a config that does not load), nothing else; with a session id, the session is recorded and reported to serve with its transcript, its inbox record written and a plugin kind's marker |
| `user-prompt-submit` | `cwd`, `session_id`, `transcript_path`, `prompt`, the origin fields `origin` (a string or `{"kind": …}`), `turn_origin`/`turnOrigin`, `prompt_source`/`promptSource`, `source` (`user` or absent: not a turn of its own; anything else: not a person's), `agent_id` (present: a prompt in a subagent's context, not a person's) | one UserPromptSubmit context object on stdout, `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":…}}`: the lead's queued lines when no live inbox takes them and `hook_answers` (asked from serve, which records them as delivered), the line that says the prompt ended the lead's owner-wait, and its handoff reminder, or a worker's wrong-tab guard; nothing when neither applies; a worker's or role agent's turn is reported to serve as begun, and with `typed_prompts` the lead's prompt a person typed (`owner_typed`, an owner-wait's end) |
| `stop` | `cwd`, `session_id`, `transcript_path`, `stop_hook_active` (only `true` counts), `background_tasks`, each with its `type`, `status` and `description` (`running` counts, except Claude's artifact watch: a `monitor` described `live updates for artifact …` or `presence on artifact …`) and optional `active_at`, the epoch seconds it last did something (without it, only the lane's age decides whether a worker's running entry is stale) | `{"decision":"block","reason":…}` on stdout (a background run this session started still running, a worker before its `task_done`, or the lead's queued lines when no live inbox takes them and `hook_answers`, not within an active stop loop: asked from serve, which records them as delivered), or nothing; a worker's or role agent's turn is reported to serve as ended |
| `stop-failure` | `cwd`, `error`, `error_details` (both raw JSON, logged as written) | nothing: the event is logged under the project's state dir and, with an agent's name, its error reported to serve |
| `wait` | `cwd`, `session_id` (the session that asks: a subagent's own), `event` (`start` or `end`), `id` (the ask's; absent: an end closes the session's wait), and on a start `type` (`question` or `permission`) and `text` | nothing, exit 0: the wait on the owner is reported to serve (`docs/design.md` "Machine load", Hook waits). `session-start`, `user-prompt-submit`, `stop` and `stop-failure` each end their `session_id`'s open wait |
| `noop` | — | nothing |

A CLI's MCP tool call is `tool_name` `mcp` with the server's name in `tool_input.mcp_server` (the name its CLI's MCP
config registers the server under; `obor` is obor's own, `mcpServers.obor`). The guard denies a lane-bound role — a
worker, `obor drive` — any server the project does not declare, and a call that names none: allowed are the servers of
the project's committed `.agents/mcp_config.json` (read from the main checkout; `obor`'s always among them), so obor
lanes use the project's MCP servers only (`.agents/mcp_config.json`); a missing or unreadable file allows
only `obor`. The deny names the file `tool_input.mcp_file` carries when the event has one (Codex's transport sends
`.codex/config.toml`, the file its servers are declared in), else `.agents/mcp_config.json`. A lead's and a role
agent's call: no opinion.

A CLI's tool call that obor cannot guard is `tool_name` `unguarded`, with the CLI's tool in `tool_input.tool` and why
obor cannot guard it in `tool_input.why`: a transport sends it for a tool whose effects no hook sees (agy's
`run_workflow` and `swarm`, a Python script run with no hook) or whose session cannot be told from the agent's (agy's
`invoke_subagent` when its event names no root conversation), and for a tool it has no row for ("obor has no rule for agy tool <X>: update obor"). OpenCode's
plugin sends it for a name it knows nothing about ("obor has no rule for OpenCode tool <X>: update obor"), and allows
`execute` (Code Mode, the carrier of every MCP tool), whose inner calls reach the hook as `<namespace>_<tool>` ids: one
passes only when `ctx.tool.list()` gives it the namespace of an MCP server the runtime reports connected
(`ctx.mcp.list()`; obor's own always), and never by prefix.
OpenCode's own tools (`opencode_*`) are classified one by one: its worktree create and remove go as the guard's `Bash`
event for the git command they run, its session move goes as `unguarded` with the transport's own reason (a session's
directory is the cwd its tools run in, and the transport does not follow a move: an obor agent stays where obor started
it), its session rename and read tools pass, and any other is unguarded until obor has a row for it (the catalog is
re-probed on an OpenCode upgrade). Which tools those are and why are the CLI's facts, so they stay in the
transport; the decision is the guard's: a deny with
`tool_input.why` for every session but a role-less one in the main checkout (the owner's own agent), which has no
opinion. A CLI's tool call that starts a subagent whose sessions the transport binds to the agent's (the child's
lifecycle events run no hook, its tool calls reach `pre-tool-use` as the agent's, `session_id` the agent's) is
`tool_name` `subagent`, the CLI's tool in `tool_input.tool` and the reason for a deny in `tool_input.why`: agy's
`invoke_subagent` when its event names its root conversation (`rootConversationId`). The guard follows the session
role's subagents switch (`agents.roles.<role>.subagents`, else the default rule): no opinion where it is on, else
the `unguarded` rule. In a stopped
project (`obor stop`) no hook loads: a transport runs none (agy's reads `.obor/state/stopped`).

A write naming no file (an empty `tool_input.file_path`, or `notebook_path` for `NotebookEdit`) and a `Bash` call with
an empty `tool_input.command` are denied for every session, naming the missing argument: a renamed CLI argument
arrives as an empty one.

## Not covered

- Live conformance of a plugin kind of a project's own: the static tier, `make conformance TIER=static KIND=plugin`,
  runs against `tests/conformance/kindplugin/obor-kind-shell`, a shell-script kind answering every call, and against
  the kit's agy kind, built as an external command from its test main `tests/conformance/kindmain/agy` and named by
  its path (P-S8: describe and start), so the external-command path stays tested for the kit's own kind too. The kit's
  OpenCode keeps its live tier (`make conformance TIER=live KIND=opencode`), against the linked kind in process, and
  pi's (`make conformance TIER=live KIND=pi`) starts the shipped extension on the cheapest Anthropic model: one tiny
  prompt proves the extension's session-start hook, obor's MCP tool, the guard's block and the Stop hook; `/quit`
  exits, and the user's `~/.pi` is unchanged beyond the `--session-dir` the start names. pi also runs the hc and Rex
  tiers (`TERMINAL=hc|rex KIND=pi`) on the lab's `pi-live` model, as the other kinds run there.
