# Module map

obor is one app per project (`obor serve`): a **core** that owns task state and reacts to events, and **adapters**
that each talk to one outside system. Agents never message each other; the app reacts.

**Addressing.** The core addresses everything as (machine, workspace, pane). A project is a herdr workspace, and obor
never touches panes in other workspaces. Only the `herdr` and `checks` adapters know how to reach a machine;
multi-machine itself is later, but no interface may assume local.

## Layers and import rules

The layers are base, bridge, core, adapter, view, entry, test helpers, tools (probes under `tests/`, the kit's own
programs under `tools/`: `affected`, the Go packages a change can break, run by the Makefile's `check-affected`)
and the kit's kinds (`kinds/<name>`: each kind's packages, which implement the kind protocol; they import the
bridge and their own tree only). The enforced table
(which package is in which layer, and who may import whom) is `layerOf` in `internal/checks/treescan/boundary_test.go`; the merge
gate runs it. Adapters never import each other: one that needs another goes through an interface the core defines
(e.g. `launch` gets panes via `app.PaneControl`, not `herdr`). A package with no layer fails the test: add it to
`layerOf`.

## Packages

**base** — shared leaves, no obor state of their own.
- `project`: find the project, main checkout, lane dirs, session role/agent. `project.Find(dir)`, `Env`; the running
  project a hook stands inside (`project.Running`, `project.InProject`: the nearest repository's main checkout holds an
  obor config and no stop marker, a nested repository its own); `ShellQuote`, `EnvLine` and `RunEnvLine` (`shell.go`: one word of a shell command line, the env line, and the one handshake that types it at a pane's shell and awaits its mark, for launch and the hc adapter); the file lock (`lock.go`: `Lock`, and the per-lane restart lock `RestartLock` that launch's stop and start and serve's session delete hold),
  `LabelOurs` (whether a labelled pane is this project's), the sid files and the opencode plugin marker (`plugin.go`), the background Bash calls the PreToolUse hook records
  (`background.go`) and the Bash calls its parser rejects (`unparsed.go`), the caller's own pane (`pane.go`: `Pane`, the one resolver: `OBOR_PANE`, else the
  terminal's `HERDR_PANE_ID` for a pane obor did not start, else `ErrNoPane`; here, not in `herdr`, because adapters
  never import each other), the identity names a terminal server must not pass to its panes (`identity.go`:
  `ForeignIdentity`, read by hc and rex),
  the machine's list of obor projects by name (`projects.go`: `Register`, `Projects` (running), `Listed` (stopped
  ones too, marked), `RootOf`); a stopped project (`stopped.go`: `Stopped`, `WriteStopMarker`,
  `BeginStart`/`EndStart`: obor stop / obor start; `BeginStopping`/`FinishStopping`: the stop serve starts itself;
  `Unregister`: obor uninstall); since when a project has had no agent (`noagent.go`: `NoAgent`);
  the machine's record of a terminal kind's outage (`outage.go`: `BeginOutage`, `ClaimOutageNote`, `EndOutage`);
  `sweep.go`: the nightly sweep of `.obor` (daily backups past the newest 7 dates, gzip'd or the older
  uncompressed ones, and only after a successful backup; files of lanes and agents the config does not
  names, the retired state names, the cache files of a kit kind the config answers in process, old drafts, the logs
  nothing needs (the names no code writes, and
  `launch.log`/`restart-<agent>.log` 14 days unwritten; a task's step logs are serve's), `flakes.jsonl`'s
  entries older than the 7 days `obor flakes` reads, and stop-failure entries; the shown folder has its own step
  (`shown.Sweep`, called beside it because `shown` imports this package).
- `settings`: the machine settings file (`Path(env)`: `project.StateHome(env)/settings.json`, absolute) and the
  notification decision. `Load(env)`: a missing file is the zero settings; unknown v1 keys are warnings and the
  known keys apply, any other failure (bad JSON, another version, a value mistyped or out of range) is an error.
  `Decide(s, project, kind, now, leadRuns)`: a kind off (the project's explicit value, else the machine's, else
  its default — off for `idle` and `lead_asks`), a muted project, or a `needs_you` while the lead runs with
  `lead_handles_needs` on (the default) drops a note, quiet hours hold it (except `restart_failed` and `internet_open`);
  `QuietAt(s, now)` gives the local quiet
  period's start and end (DST gap and fold defined there); `Eligible` is the decision without the
  quiet-hours step (`Decide` and the quiet hours' morning summary both call it), `KindOn` and `Muted` its effective
  kind and mute reads, `Defaults`
  the machine defaults. Read at each decision; `Save(env, base, s)`
  is its one writer (obor web's settings save): a bounded `project.NewLock` on the sibling lock file,
  a fresh read's revision compare (`config.Rev`'s form, `absent` for no file), `Validate`,
  `project.WritePrivate` (0600, temp and rename), a final symlink refused.
- `plugins`: the machine-wide plugin files and their rules: `ParseManifest`/`LoadManifest` for `obor-plugin.json` (API 1,
  bounded and cleaned as hostile input, `Clean`, `Run.CommandLine`), the list `~/.obor/plugins.json` (`ReadList`,
  `SaveList`, `UpdateList`), the supervisor's `state.json` (`PluginState`, `Exit`, `ReadState`, `SaveState`, the eight
  state words, `Describe` and the reason builders the CLI and web page share, `StartPath` and the recorded `obor web`
  `PATH`), a plugin's `settings.json`
  checked against its manifest (`ReadStored`, which reads it value by value, `SaveSettings`, `ApplyDefaults`,
  `MissingRequired`, `ValidateSettings`, the never-printing `Secret` and `Values`), and the paths under `project.StateHome`. `State.Shown` is a listed plugin's state on
  the Settings page, and `change.go` has the page's changes of the list. `LogLines` (`logread.go`) is a log's bytes as the lines `obor
  plugin logs` and the page (`LogTail`) show: cleaned of control characters. Each file is written under a lock with a revision check and a private 0600
  write in a 0700 directory. `Supervisor` runs the plugins (`obor web` starts it, `cmd/obor/webplugins.go`): one per
  machine, by `supervisor.lock`; `Run` is its one deciding goroutine, which reads the list and the settings files every
  second and makes the processes match. `host.check` (`check.go`) is what must hold before a start and the environment,
  built from a list; `launch` (`process.go`) a plugin's process group; `pluginLog` (`log.go`) its bounded log, whose only
  writer is obor web; it writes a plugin's output through `mask` (`logmask.go`), each stored secret as dots, and keeps
  back an unfinished line. A plugin reads `settings.effective.json` (`EffectiveSettingsPath`), the owner's values with the
  manifest's defaults. `state.json` records each group's processes by pid and start time, so the next obor web ends what
  one that died left running (`ownGroup`) and no other program. Before each start of a git plugin `host.pinned`
  (`checkout.go`) has `CompareCheckout` hold its files against the recorded commit's tree, which `cmd/obor` lists with git
  (`checkoutChanges`); a mismatch is looked at again every 60 s. `notes.go` keeps one owner note per plugin that is
  down (`noteState`), by `settings.Decide`. `runnable` (`check.go`) checks `run.command[0]` and
  `needs.programs` on a given `PATH` for `host.check` and `StartRefusal`; `StartRefusal` and `StartPath` are
  `obor plugin add` and `update`'s (`cmd/obor/plugin.go`, `plugin_update.go`), and `DropStaleSettings` is `update`'s.
  A checkout comes from `add`'s `fetchPlugin`. `remove.go` has what deletes a plugin's
  files, and only the holder of `supervisor.lock` does: `Remove` marks the entry (`Entry.Removing`) and waits for obor web
  to finish it, or finishes it when none runs; `dropOldCode` deletes an update's old checkouts after the restart.
- `config`: effective config. `config.Load(root) (*Config, error)` (every command's, serve's: an unknown key is ignored
  with a warning); `LoadReader` (obor status, obor stop/start, web: the warning returned);
  `LoadForValidate` (obor config validate, the one strict place: a FAIL line per unknown key); `Validate` (removed keys
  WARN), `TaskIDOK` /
  `TaskFromBranch` / `TaskBranch`; `edit.go`: `Edit`, the one setup change obor web may make, applied to config.json's bytes
  in their own layout, and `LoadWith` (what it would load as); `models.go`: `Config.Model`, a name resolved from
  `agents.models` alone.
- `background`: the agents' live processes, the one check of them — the machine's process table
  (`ReadProcs`, `ParseProcs`, `Proc`), a recorded background Bash call matched to the process it started
  (`Match` by command and time; `Live`, the newest call still running in an agent's descendants; `Mine`, an agent's
  calls; `Text`), an agent's descendants (`ProcIndex.Descendants`) and a hook's agent (`AgentOf`). The view's
  background scan and the Stop hook's block both read it.
- `roles`: role names and defaults. `spec`: a spec text's title, sections and globs (the text is the store's).
- `progstatus`: what obor makes of a program's own status as a terminal relays it (OSC 7501): the root record's
  four fields (`Report`: state, kind, msg, app) and the rules on them (`Word`, `Note`, `Shown`, `TurnEnded`). An
  adapter decodes its terminal's wire into a `Report`; no obor imports.
- `run`: commands under a timeout as a process group; machine-wide check slots. `run.Group`, `run.Slots`.
- `sysproc`: the one owner of a child command's process group, standard library only: `Group(cmd, grace)` (cmd's own
  group; its cancel TERM-then-KILL after grace, or KILL at once when grace is 0; the returned cleanup KILLs what is
  left), `SignalGroup(pgid, sig)`, `Alive(pid)` (it runs: on Linux a zombie, `/proc/<pid>/stat` state `Z`, has
  ended), `Processes(ctx)` (every running process with its group and start time: `/proc` on Linux, `ps` elsewhere). Callers keep their deadlines and `WaitDelay`. `project.Group` is `Group` with `project.Grace` and its
  `WaitDelay`; `project.PIDAlive` is `Alive`; `agents.RunGroup` runs its commands through `Group` with the caller's
  grace (0 for a --help read, a model list, a delete; agy's TERM grace for its models and sends): the kinds' one way
  to a group. Off unix `Group` makes no group and its cancel and `SignalGroup` refuse with `ErrUnsupported`;
  `Alive` is false.
- `linestream`: a source of lines (a socket, a subprocess's stdout) as a channel of events: one goroutine drains the
  lines from the start, `Run` applies each with the caller's rules (`Apply`, `End`, an optional quiet timeout), the
  first error ends the stream once (`Err`, `Close`). The terminal adapters' event streams (`hc`, `rex`) run on it.
- `terminal`: each terminal obor drives panes through as data, one `Descriptor` per terminal (`terminal.All`: herdr,
  hc, rex): its pane variable, identity names, the variables that pick its server, its socket variable, manual, group
  word, the longest prompt it takes and the bound on one send, and the CLIs that drive it with their reads. The owner
  prompt's caller deadline and serve's operation bound derive from the longest send bound (`OwnerPromptDeadline`,
  `OwnerPromptTimeout`). It imports no obor package; every per-terminal table outside the adapters reads it (config's
  kinds, project's pane variables and identity names, the guard's CLI rules and banner, the usage lines, testkit's
  isolation, cmd/obor's terminal rows).
- `osnotify`: the desktop notification backends and their one chooser, `DesktopFor(goos, home, app, open)`: a
  `Desktop` value named `dbus` (Linux: `DBusNotifier`, whose click opens the note's target), `app` (macOS: the
  obor app's spool, `AppNotifier`, with osascript as its script fallback) or `""` (none, which answers why), with
  its show, its withdraw by key, its script fallback, its passive state for the Settings page and its close. The
  chain (the desktop backend, then the terminal's own toast, then the script fallback where the terminal has
  none) is assembled in `cmd/obor` once per owner (serve, the detached restart; obor web uses the backend
  alone).
  `TargetKind.Route` is a target's route letter, read by the spool and by the click opener.
  `Note.Kind` is the closed set of note kinds the settings file keys on (`KindNeedsYou`, `KindDialog`,
  `KindLeadAsks`, `KindIdle`, `KindRestartFailed`, `KindTerminalGone`, `KindInternetOpen`, `KindPlugin`); the spool and platform backends ignore it.
  `Alert`: a macOS alert, for `obor web open --alert`. `ReadPresence` (`presence.go`): the Mac's front app, lock and
  input idle time (`lsappinfo`, `ioreg`, full paths, no environment; none off macOS), and `Presence.Looking`, the
  owner-at-the-Mac half of serve's "is the owner looking at this pane" (cmd/obor's `lookerOf` adds the terminal's
  `Focused`).
- `inbox`: the one post into an agent's session inbox, `app.Poster`: `Poster{Root, Kinds}.Post` reads the project's
  record for the agent's slot, takes the pane's kind's lines from it (or the kind sends with it) and writes them to
  its socket, marking the record refused on a refused send or a dead socket. serve's lines and job wakes and the
  live conformance tier's inbox row post through it.
- `version`: build version line.
- `agents/plugin`: a plugin kind, an `agents.Kind` whose CLI-specific part is an executable answering the kind
  protocol (`docs/agents/kind-protocol.md`), run as a process group under a per-call timeout. `config` builds the
  kinds its `agents.kinds.<name>.plugin` name through `agents.Plugins` (it cannot import this package) on every load,
  each with the manifest obor serve, `obor init` or `obor setup agents` cached (`plugin.Ensure`, `plugin.Cache`,
  `.obor/state/kinds/<name>.json`): no process runs at load; a kit kind answered in process has no cache file. The
  loaded config holds them (`cfg.Kinds()`, `cfg.Kind(name)`); a load changes no package state (boundary test).
  Base, not bridge: it runs processes and writes the cache. `Local`: the commands answered in process by a Go
  handler instead of a process, by the command a config names (the kit's kinds under their binary's name, which
  `cmd/obor`'s `kinds.go` registers; testkit's in a test binary); any other command runs. `Main`: the binary's side,
  one call with the request on stdin and the reply on stdout, which `cmd/obor` and the conformance test mains use.
- `help`: the one list of obor commands (`help.Commands`: name, usage, description, group), printed by
  `obor help` and shown by obor web's Help page, and README's "First steps", "Requirements", "Install" and "Set up a project" sections (`Sections`).
- `selfexec`: a long-running obor process follows a new obor binary: `Candidate` (the binary the kit's shim
  would run now), `Watch.Changed`, `Exec` (the shim, in place). Callers: serve, web.
- `shown`: the files agents show the owner (`obor show`, `<root>/.obor/state/shown/`): `<id>.json` (the record),
  `<id>.<rev>` (the content; `<id>.<rev>.<n>` for each of several images) and `<id>.seen` (the last revision the owner
  opened), no serve, event log or database
  involved. `Dir(root)`, `Put(root, Show{File, More, Title, Agent, Task}, now)` (resolve symlinks, a regular file only,
  image 20 MB and the rest 2 MB, the secret names and folders, the kind by name, an image's bytes and UTF-8 text
  checked, the title; with `More`, a new page of 2 to 12 images, 40 MB together, that nothing updates), `List(root)`
  (last shown first), `Open(root, id, rev)` (`ErrNone` for no such page or revision), `OpenImage(root, id, rev, n)`
  (image `n`, from 1, of several), `Seen(root, id, rev)`,
  `Delete(root, ids)` (the pages and their temporary originals, `fateOf`) and `Sweep(root, now)` (the nightly's shown
  step: pages last shown over 30 days ago as `Delete` removes them, content and
  seen files no record names, and temp files over a day old; its report lines name the count removed). A reader trusts
  no record: the id is the file's name and its alphabet, the kind is one of the five, the size is the content's, and a
  record that does not parse is left out.
- `store`: the project's SQLite database (`.obor/state/obor.db`) and the rules of one writer: `store.OpenRW` for
  serve (WAL, `synchronous=FULL`, one connection, schema version in `meta`), `store.OpenRO` for hooks and CLIs
  (read-only, short `busy_timeout`), `store.Backup`/`BackupDaily` (`VACUUM INTO`; a daily backup is gzip'd,
  `obor-<YYYY-MM-DD>.db.gz`). Tables: `events`,
  `lanes` (each lane's dispatched task, serve's projection of the log; readers use `store.ReadLaneAt` /
  `ReadLanesAt`), `specs` (each task's spec and rev; `obor spec set` is a serve request, readers use
  `store.ReadSpecAt` / `ReadSpecsAt`; the gate puts the current rev into every merge's message), `prompts`
  (the text of every job, brief, start and owner prompt serve sent, by the seq of the fact it belongs to and
  its own id, one row per distinct text a job's fetch returned; serve writes it, readers use `store.ReadPrompts`, pruned
  to 3 days at the nightly backup; `store.OpenAt` is the read-only handle a reader that runs several queries holds, as
  obor web's feed cursor read does). The agents'
  sessions are `events` facts on task key `session` (`sessions.go`: `store.Session`, readers
  `ReadSessionsAt` / `CurrentAt` / `TranscriptAt` for launch and the hooks).

- `sessions`: the agent CLIs' saved sessions and the machine-wide prune's one plan: `Discover` (each kind's store read-only: Claude's transcripts, Codex's state and history databases, OpenCode's database, agy's summaries and pi's files), `PlanSessions` (the two classes: probe leftovers and unrecorded worktree sessions; a session any project's store records, deleted or not, is serve's to delete, never prune's; never a live pane's or a root session without a fact) and `Delete` (the kinds' `agents.SessionDeleter`). `obor sessions prune` and the live probes' teardown share it.

**bridge** — `agents`:
**what** differs per agent CLI, as data and pure functions, with the caches the plugin kinds share (their CLI's model
list, `agents.ModelCache`; the efforts it states, `agents.EffortsCache`, keyed by its binary); standard library only,
imports no obor package but `internal/sysproc`, which runs its CLI's commands (`RunGroup`) as process groups — the
one treescan exception, so a kind reaches sysproc only through the agents runner (every other layer may import it). `agents.Kind`: `Name`, `NotReady(screen)`, `Stop() Stop` (quit recipe), `Headless() Headless` (argv forms the guard denies), `Install(kit, env)
Install` (MCP registration), `Transcript(env, sid)` (a glob: the file of that session id, no cwd — a
kind's directory for it is the kind's own), `Session(first line)` (the session a
transcript begins with: Codex's `session_meta`), `Context(tail)` (a session's context size from its own transcript
format; `project.ContextOf` reads a file's tail and gives it to the session's recorded kind alone), `Deliver(text, record) (Delivery,
bool)` (typed
vs inbox post), `Caps()` (hooks transport — the plugin marker is `Caps().Hooks == HooksPlugin` —, inbox, resume,
transcript, a named session: `NamedSession`, obor chooses the id of a fresh start; `Status`, where the status and
turns come from: `terminal`, `hooks`, `transcript`; `App`, the name its agents report in a terminal's status). Every kind is a plugin kind and starts as `agents.Whole`
(its one start call: its argv, env and files together). A project's kinds are an `agents.Kinds` its config builds (its
plugin kinds; Claude, Codex, OpenCode, agy and pi the kit's, `kinds/claude`, `kinds/codex`, `kinds/opencode`,
`kinds/agy`, `kinds/pi`, answered in process; no config: `config.NoConfigKinds`), read as `cfg.Kind(name)` /
`cfg.Kinds()`; a start is built once at the launch boundary from the complete `agents.Start` (`agents.StartOf`), and a
kind's start and install can fail (`StartOf`, `InstallOf`). `Install` and `Transcript`
take the environment (config dirs: `XDG_CONFIG_HOME`, `CLAUDE_CONFIG_DIR`, `CODEX_HOME`). A project's kinds:
`Kinds.Lookup`, `Names`, `Vars`/`StartVars`; `Default`. All I/O stays in the adapters, which ask the kind
what differs (the kinds' shared caches, `agents.ModelCache` and `agents.EffortsCache`, are the one exception); non-lead default settings stay in
`config.Model.Launch`, which asks the kind to render them. No kind name outside the bridges and the kit's kinds (boundary test).
Adding a kind = a plugin kind's executable (`docs/agents/kind-protocol.md`) + `agents.kinds.<name>.plugin`.

**kind packages** — `kinds/opencode`: the OpenCode kind as the reference plugin kind, linked into obor (its
`kind.Handle` in `plugin.Local` under the name `obor-kind-opencode`, the shared kind binary `plugin.Main` as
`obor kind opencode`: `cmd/obor/kinds.go`); obor builds, ships and fetches no kind binary. Package
`kinds/opencode/kind` is
the kind: the manifest, `start` (the args without `--model`, `--prompt`; `OBOR_OPENCODE_MODEL` model#effort and
`OPENCODE_CONFIG`, the generated config with obor's MCP server and plugin `<kit>/opencode`), `turn` (a `rate_limit`'s
reset; no turn, session or context read), `project-warnings`, `release-claims`/`release-orphan-claims` (`claims.go`: clearing a stopped agent's sessions' claims in opencode's database, so its background service cannot resume them; every run without `--standalone` is headless-denied). It imports `agents` and the sqlite driver only (`Pin`, `ResetIn`); testkit
registers its handler in a test binary. `kinds/agy` (`obor-kind-agy`), linked the same way: package
`kinds/agy/kind` is the manifest, `start` (`--settings` with the start's settings file, `settings.go`: the user's saved
agy settings, the args' own `--settings` object folded over them and obor's entries after; the model and `--effort`;
`-i` or `--conversation`), `install` (`where: project`, `.agents/mcp_config.json` and `.agents/hooks.json`), `turn` (`context`
from `transcript.jsonl`, a limit's reset), `deliver` (`deliver.go`: agy's `agentapi send-message` with the record an
agent's `obor` command wrote), and the hook transport (`hook.go`: `RunHook`, which `obor kind agy hook` runs with
obor's hook in process; agy's event → `obor hook <name>` → agy's answer). `kinds/pi` (`obor-kind-pi`), linked the same
way: package `kinds/pi/kind` is the manifest, `start` (`--approve`, `-e <kit>/pi/obor.js`, `--model <provider/id>`,
`--thinking`, `--session-id` on a named or resumed start, then `--` and the prompt; `OBOR_PI_RESUME`), `install`
(`where: start`: the extension registers obor's MCP server), `turn` (`last`, `session` and `context` from the session
JSONL, a limit's reset; `turn.go`), `deliver` (one line to the session's inbox socket,
recorded from `OBOR_PI_INBOX`
by the extension's session-start hook), and the hooks through the extension `pi/obor.js`. `kinds/codex`
(`obor-kind-codex`), linked the same way: package `kinds/codex/kind` is the manifest, `start` (`start.go`: `resume
<sid>`, its fixed flag `--no-daemon`, the args' `-s`/`-a` dropped where a project's `.codex/config.toml` sets
`sandbox_mode`/`approval_policy`, the effort, the trim and subagent `-c` keys that file leaves to obor, the user's MCP
servers off on a lane's start, obor's MCP server and hooks as `-c` options; the TOML parser for those files), the
hooks (`hook.go`: the groups, the hash Codex trusts each by, `WaitEvents`, which `obor kind codex hook` runs), the guard's
transport (`guard.go`: the tool table and `Guard`, which `obor kind codex hook guard` runs with obor's hook in process),
`install` (`where: start`), `install-check` (the
quarantined package files obor read: a setup warning and a start's refusal), `turn` (`last`, `session` and `context`
from the rollout, a usage limit's reset; `turn.go`), `project-warnings` and `efforts` (each model's efforts from
`codex debug models`, with `--bundled` as the retry; `efforts.go`); its lines are typed. `kinds/claude`
(`obor-kind-claude`), linked the same way: package `kinds/claude/kind` is the manifest (`kind.go`: the stop recipe and
its background-task dialog, the inbox socket, the print flag), `start` (`start.go`: the effort, a lane's strict MCP
with the project's approved `.mcp.json` servers and obor's `--mcp-config`, the merged settings file of a trimmed start
(the user's settings with their plugins off, less what the project's settings set, and obor's) or obor's `--settings`,
`--resume` or `--session-id`, `--name`, then `--` and the prompt), `install` (`where: manifest`, the kit's
`.claude-plugin/plugin.json`), `mcp-lane` (how a lane's start gets obor's server), `turn` (`context` from the
transcript, a `StopFailure`'s reset), `deliver` (the auth and user lines to Claude's messaging socket),
`project-warnings`. Every kit kind answers `delete-session` (`agents.SessionDeleter`, serve's session delete):
Claude's and pi's by removing the session's own files by id, Codex's, OpenCode's and agy's by their CLI's delete
(`agents.DeleteByCLI`, a process group under `agents.DeleteLimit`; `internal/agents/deletesession.go`).

**core** — `app`: the only place with obor logic. One concern per file (a test, `TestModuleMapAppFiles`, fails
on a file missing from this table or a listed file that is gone); the entry is the function to read first:

| file | concern | entry function |
|---|---|---|
| `activity.go` | the agents' own activity as the core reads it: the `AgentActivity` port (transcripts' last write and last turn, child processes under a pane's agent) the watchdogs take as evidence; the reader is the `activity` adapter | `AgentActivity` |
| `agentstart.go` | the owner's start of a stopped lead or role agent (`obor web`'s Start): the launcher's one start under NoStop, in its pane or one `Loop.PlaceAgent` places, resumed or fresh; fact `owner.start`, and the refusal codes | `App.agentStartCall` |
| `answer.go` | the owner's answer at an agent's dialog (`obor answer`): keys from a closed set, and a question's text (alone only to a kind whose question takes it without a key: `wire.BareText`), behind the port's one read of a blocked pane; the text rule, fact `owner.answer`, and the refusal codes | `App.answerCall` |
| `app.go` | types, options | `Ready` |
| `block.go` | the merge loop's needs-you as a block on a task's phase | `mtask.block` |
| `blocked.go` | a blocked agent's toast rule: every agent pane obor resolves that the terminal reports blocked, once per wait, and one `agent.waiting`/`agent.waiting.ended` fact pair per wait, `agent.waiting` again when the agent's hook wait changes | `blockedRule` |
| `brief.go` | the brief lifecycle: a brief recorded, the work serve sees on it, the finished brief's line, a held brief's idle line, its line in `obor status` | `App.recordBrief` |
| `callclaim.go` | a call in flight: one request per call id runs the call, a repeat with the same id waits for and answers with its reply or refusal | `App.joinCall` |
| `cfg.go` | where the core reads the project's config: `Loop.Cfg` for a pass and the verbs that take a Loop, `proj.cfgNow` at the other entries | `proj.cfgNow` |
| `claims.go` | the serve-start backstop sweep: at serve's first connect, each kind that keeps a resumable claim in its own database (`agents.ClaimReleaser`) releases the claims of this project's recorded sessions for it whose agent has no live pane, and says how many claimed sessions no fact of this project recorded (left) | `App.releaseOrphanClaims` |
| `clickfocus.go` | a desktop note's click in serve: the target's agent (an agent's own name, the lead, a task's lane agent) resolved and its pane focused through `Loop.Focus`, the reply the bundle id to raise | `App.clickFocusCall` |
| `configset.go` | the owner's setup edit from obor web, through the `ConfigFile` port | `App.configCall` |
| `cutwait.go` | a wait that is cut (uncounted waits, `cutWaits`, `cutEnd`) | `App.uncounted` |
| `deliver.go` | the lines' delivery pass over `app/outbox`'s state: `deliver`, `route`, `deliverLine`, `deliverLead` | `App.deliver` |
| `disk.go` | low disk: free space below diskLow is a needs-you that holds the gate and the nightly | `App.diskTick` |
| `dispatch.go` | `obor dispatch`: the lane and task a dispatch takes | `App.dispatchCall` |
| `drive.go` | the owner's drive and land: `obor drive`, `obor land`, the driving state | `App.driveCall` |
| `feed.go` | the socket's `events` request: the event feed after a seq, streamed with `--follow` | `App.feed` |
| `fetch.go` | jobs by fetch: the wake, the first fetch's delivered fact, the job a call names | `App.jobNext` |
| `follow.go` | serve follows a new obor binary and takes the self-restart path, preferring an idle moment | `App.followTicks` |
| `gitprune.go` | `obor prune`: branches and worktrees of ended tasks | `App.pruneCall` |
| `hookwait.go` | the open waits on the owner that the agents' hooks report: the facts `hook.wait` and `hook.wait.ended`, their fold (one open wait per agent), what opens and closes it, and its text as the wait's note | `App.waitCall` |
| `idle.go` | the idle rules and `obor idle` | `proj.foldIdle` |
| `inbox.go` | an agent session's inbox registration (its hooks' inbox request), recorded for the session when the stored record is missing or differs, a prompt or stop keeping another live session's record | `App.inboxCall` |
| `interrupt.go` | the owner's or the web's interrupt: the kind's keys to an agent's pane through the launcher, fact `interrupted`, and the refusal codes | `App.interruptCall` |
| `jobs.go` | the watch on an open job, its timer, and the job's id | `App.watchJob` |
| `jobstart.go` | job start, texts | `App.job` |
| `kindswitch.go` | a project's move to another terminal kind while no serve runs: the kind recorded, the old terminal's instance and panes' runs dropped | `SwitchKind` |
| `laneadd.go` | serve's add of a configured lane's missing worktree, as `obor setup lane` does, off the pass | `App.laneAddPass` |
| `lanepick.go` | the lane a dispatch takes and the replies that say why none was free | `App.held` |
| `lanerows.go` | the `lanes` table projection | `proj.foldLanes` |
| `lanesync.go` | the target merged into a sent-back attempt's lane before its fix job (`lane.sync`, row 24a), and the fix job's line on it | `App.laneSync` |
| `lanescan.go` | the lane table as a cached observation: scanned on the tick and by a refresher, never per pane event | `App.scan` |
| `leadlines.go` | a lead whose kind has no inbox takes its lines through its hooks (`lead_lines` call), recorded as a post's delivery | `App.leadLinesCall` |
| `logs.go` | a task's step logs go when it ends, and at load for every task the replayed log folds as ended | `App.endTaskLogs` |
| `loop.go` | the merge loop: wake, advance, record, do, drive, the picks | `App.wake` |
| `mergewatch.go` | the merge watch: what a set of tasks' merge is waiting on | `proj.foldWatch` |
| `messages.go` | the line fold over `app/outbox`'s state, and `obor send`'s line to another project's lead | `proj.foldMsg` |
| `move.go` | `obor dispatch --model` on a working task: a redo dispatch on the same lane and worktree | `App.moveTask` |
| `mtask.go` | the merge loop's state fold and its accessors (what holds a task) | `proj.foldLoop` |
| `needs.go` | the needs-you lines: a line waiting too long, the rule that lines the lead about each needs-you in force, the facts `obor status` reads | `needsRule` |
| `nightly.go` | the nightly run | `App.nightly` |
| `nightlygreen.go` | the lead's line for a GREEN full check's new or changed non-gating failure | `nightlyGreenRule` |
| `opentasks.go` | the tasks the event log has not ended, read offline with the merge loop's own fold (`obor stop --free`'s lane rule) | `OpenTasks` |
| `openwork.go` | whether a role agent has work open, the restore's question before it restarts the agent's pane | `App.OpenWork` |
| `ownerprompt.go` | the owner's own prompt (`obor prompt`, `obor web`) typed untagged into the lead's, a role agent's or a drive agent's pane, its own refusals' codes, its fact, the lead's owner-wait ended | `App.ownerPromptCall` |
| `ownerwrite.go` | the one admission rule of the owner's writes to an agent (prompt, interrupt, answer, start) from the CLI (`obor answer` among them) and obor web: the call's preamble, the agent's role class, the role table and the web's switch (`wire.Controls`, `wire.WebControls`), and the refusal of the agent as serve resolves its pane | `admit` |
| `panes.go` | herdr events to projects, each pane's status as serve reads it (an idle or done agent at its kind's dialog on its screen is blocked, read again every 2 s while it lasts) | `App.connect` |
| `outage.go` | serve with no terminal: the outage in `obor status`, the owner's one note per terminal, the wait between two subscribes | `App.awaitTerminal` |
| `pause.go` | the pause of a model or of all work, the rate-limit evidence | `proj.foldPause` |
| `preview.go` | the worker's `merge_preview` MCP tool: whether its lane's work merges cleanly | `App.mergePreview` |
| `project.go` | load, log, fold | `App.load` |
| `prompt.go` | the send of a prompt to an agent and its delivery | `App.send` |
| `prompts.go` | the `prompts` table's writes and prune | `App.prompt` |
| `prune.go` | serve's side of the backup, and the nightly prune of ended tasks' records and old sessions, 30 days on (`mtask.ended` is the end both it and the logs' removal read) | `App.backup` |
| `quiet.go` | the quiet hours' morning summary: at a period's end, one note listing what the night held that is still in force (`quietMember`'s membership, needs first) | `quietRule` |
| `registry.go` | agent identity: a start's result folded into the `app/identity` table; `reconcile` collects the proofs the table accepts; `whereIs` and the table's `WhoIs` the only lookups, never herdr's name | `App.whereIs` |
| `report.go` | a worker's report as its readers parse it: its sections, what a missing one refuses, an open question, a `Blocked:` report's ask | `reportRefusal` |
| `restore.go` | the restore of the project's panes after a lost terminal connection came back, through the `Restorer` port, and at serve's first connect when herdr restarted while serve was down | `App.restoreWhy` |
| `resume.go` | `obor resume` | `App.resume` |
| `review.go` | a review request: `obor review start` records it and the merge loop fires the reviewer's start | `proj.foldReview` |
| `reviewclose.go` | a review's close is a call to serve, which commits it and records `review.closed` | `App.reviewCloseCall` |
| `reviewonmerge.go` | the Review: on merge rule: a hard or risky task's spec asks for a review at its merge | `reviewOnMergeRule` |
| `reviewverify.go` | a review's fix round and its verify, briefed in the reviewer's session | `verifyRule` |
| `roledone.go` | a role agent that is done: the done reminder's rule (`role.done`), its line and the stop hint | `roleDoneRule` |
| `rolestop.go` | the role stop rules: serve stops the integrator and the reviewer once done, and a fresh brief's stop | `integratorStopRule` |
| `roleworktree.go` | role worktrees: serve moves the reviewer's and the deep dive's to the head it hands them | `App.briefMove` |
| `rules.go` | the rule pass: rule-tier steps | `App.rulePass` |
| `scheduler.go` | the scheduler's rule for serve's worktree: pass order, who holds the scratch, what a step waits | `proj.passOrder` |
| `serve.go` | New, Serve, run, the serve flock | `Serve` |
| `sessions.go` | the agents' recorded sessions | `App.sessionCall` |
| `sessiondelete.go` | the session delete rule: every session obor started but the lead's, deleted through its kind once nothing of obor resumes it (a lane's task merged or dropped, a stopped role agent with no work open, a session a newer one replaced), intent and result per session | `sessionDeleteRule` |
| `settle.go` | settling a task's open records when it ends | `App.settleEnded` |
| `sleep.go` | the project's own sleep: the time without an agent (`project.NoAgent`), what keeps the project awake (`App.awake`), the rule that starts `obor stop` after 24 hours, and the undo of a stop that was cut | `sleepRule` |
| `socket.go` | the socket's server half: `Listen`, the methods, the skew notes, the started and exit requests (`obor stop`) | `App.Listen` |
| `specs.go` | the specs table: `obor spec set` and the readers | `App.specSet` |
| `states.go` | the state table | `init` |
| `status.go` | the status snapshot: what serve shows now | `App.Status` |
| `steps.go` | scratch/after steps, submit, gate, publish, unpin, fix | `App.scratchStep` |
| `stopped.go` | the agents' stop report (`stopped` call): a worker's and a role's stop | `App.stoppedCall` |
| `stopstep.go` | a task worker's stop as a step of the merge loop, for a move or a drop | `mtask.foldStop` |
| `stopwake.go` | the wake of a stopped agent at its rate limit's reset | `App.stopWakes` |
| `toast.go` | the owner's toast, a rule action's best-effort after, and its delivery result in serve's log | `App.toast` |
| `trust.go` | a pane's trust prompt: the needs-you it raises and its answer | `trustHeld` |
| `verbs.go` | `leadOrOwner`: the lead's and the owner's admission of a method, its one refusal line; `leadOr`: a custom role's grant by its `roles.<name>.verbs` | `leadOrOwner` |
| `verdict.go` | a job's verdict call and its fold | `App.verdict` |
| `versions.go` | the versions of the tools obor drives: the periodic read and fact `version` | `App.versionTick` |
| `waiting.go` | a dispatch that waits for the tasks it names (`--after`) or for a lane: fold, pick, dispatch | `App.waitTask` |
| `watchdog.go` | the watchdogs over panes and lanes | `App.check` |
| `workerstart.go` | the worker start rule: a lane's worker started again while its job is outstanding | `workerStartRule` |
| `worktext.go` | the work job's wake: its text, the send to the worker and the watch on its delivery | `App.sendWork` |

- `app/port` (core, a leaf below `app`): the ports and the types they exchange: the terminal's `Pane`
  (terminal-neutral: its `Group`, no tab or workspace), `Snapshot`, `Event`, `Stream`, `Panes`; `Lane`, `Lanes`;
  `TerminalSetup` (setup's terminal: `Agents`, `Place` a `Placement`, `Integrate`, `RenameProject`); and the
  effects (`Launcher`, the one way an agent is started, `Prompter`, `PaneOps`, `PaneControl`,
  `Scratch`, `LaneSetup`, `Review` and their inputs and outcomes, and `Workflow`, the git workflow behind one
  interface: those three and the dispatch's `Target`), with the rules of the port's own: `Control` in front of
  every terminal's `Prompt` and its name registry (`cmd/obor` builds each kind through `ControlAt`; `Blocked` reads its
  refusal), its reverse, `Answerer`'s one read of a blocked pane before an answer's keys (`AnswerKey`, `NotBlocked`),
  and `AtDialog`, an idle or done agent read as blocked (it has an open hook wait, or its screen shows its kind's dialog,
  `DialogSeen`), which `ControlAt`'s reads (the waits through `WithWaits`) and serve's observation apply; `InputRule`, a
  kind's own word that its agent takes no typed input yet (`agents.NoInput`), refuses a prompt as `NoInput` before any key.
  Adapters import it instead of `app`.
- `app/layout` (core, a leaf below `app`): the one placement decision of every terminal adapter, pure: `Place` (an
  `Ask`: the new pane's kind, `Group`/`In`, the group's `Tab`s with their `Pane`s' kinds → an `Answer`: which tab, a new
  tab of which name, or the refusal's text), `Label` (a new tab's name for a kind) and `Home` (whether the caller's pane
  qualifies as the lead's home, from a `Caller`'s facts, else why not). No terminal call: each adapter reads its facts
  into these types and does what the answer says. It imports `app/port` only (`PaneKind`).
- `app/shellpane` (core, a leaf below `app`): the shell pane model of the terminals that type an agent's command line
  at a pane's login shell (`hc`, `rex`; herdr reads only its scroll and mouse policy): `Start` (the agent start, `port.PaneOps.Start`: the quoted command line (`CommandLine`)
  typed after the pane is marked, then up by the status rule, with its refusals and failures as the port's
  predicates) over a `Terminal` each adapter gives (`Look`: a pane's facts; `Mark`; `Type`), and `WaitStatus` (a wait
  for an agent's status on the terminal's own `port.Panes` subscription, a refresh subscribed again), and the parts
  both clients answer the same way: `Agents` (the panes whose status names an agent), `Kinds`, `Timeout` and
  `LastLines`. It imports `app/port`, `progstatus`,
  `project` and `agents` only.
- `app/event` (core, a leaf below `app`): the event log's vocabulary and its store: `Record`, `Key`, `Intent`,
  `FactData`, the `Kind*`/`Class*` constants, every exported `Step*` and the task keys (`MsgTask` …), the data type of
  every record kind serve writes (`Pause`, `Message`, `MergedData`, `Submit`, `Stop`, `GateIn`, `GateOut`,
  `TestIn`, `TestOut`, `Note`, `Dispatch`, `PrepareOut`, `Start`, `StartOut`, `Job`, `Verdict`, `VerdictResult`,
  `Version`, `SpecSet`, `ConfigSet`, `Pruned`), `Log` (`OpenLog`, `Append`, `Do` …), the readers (`ReadLog`,
  `Dump`, `RecentEvents`, `RecordsOf`, `MessagesTo`, `Since`, `Facts`, `FactTasks`, `DBFile`: the view's queries) and `Merge`/`ReadMerges`, and `StepN`. It imports `store` and `app/port` (a dispatch's, a gate's and a start's data carry the port's types) only.
- `app/identity` (core, a leaf below `app`): a project's identity table, `Registry`, and its rules: the start
  rows (`RecordStart`, `Start`), `Reconcile` (the tie rules over `Claims`, the strongest proof of each agent and
  terminal), `Proof`, `CrossCheck`, the lookups `WhoIs` and `Lookup` (`whereIs`'s one query), `TermOf`, `SameSession`.
  Its maps are unexported, so only it names them. No lock: under `App.mu`. It imports `app/port` only, never `app`;
  `whereIs`, `why`, `candidates` and the proof collection (`App.reconcile`) stay in `app`'s `registry.go`.
- `app/outbox` (core, a leaf below `app`): a project's lines to its agents, `Outbox`: the undelivered lines
  (`Line`, its delivery `State` and `Next`), the open briefs (`Brief`, a role agent's `RoleStop`), the needs-you lines'
  delivery times, the line and stop fact data (`Stopped`, `Turned`, `Worked`, `LineData`), and `Fold`: a record of the
  lines folded, returning what it ended (`Ended`: a did key, a stored reply, a drive's or review's line, a worker's
  stop, an answered question, a brief's end) for `app`'s `foldMsg` to apply in its fold order. Queries `Lead`, `Brief`,
  `Briefs`, `Line`, `Queued`, `Waits`, `Delivered`, `Post`, `BriefStatus`, `MessageStatus`. Its maps are unexported, so
  only it names them. No lock: under `App.mu`. It imports `app/event` and `app/wire` only, never `app`; delivery
  stays in `app`'s `deliver.go`.
- `app/review` (core, a leaf below `app`): a project's review cycle, `State`: the reviews the log started (start,
  finished verifies, close snapshot, close), the kernel's merges and the open verify briefs, and `Fold`: a record
  folded, returning a review fact's data (`Data`) for `app`'s `foldReview` (the requests, a call's stored reply) to
  apply in its fold order. What a review covered and the next one's scope are decided here only: the queries `Cycle`
  (covered, reviewed head, `Pending` over the fix `Link`s) and `Next` (id, scope, the review it follows), with `Last`,
  `Prev`, `Closing`, `Failed`, `MergeOf`, `BriefFile`; `Round` is the fix round (its links and their
  states), `ID`/`Number` a review's id. Its fields are unexported, so only it names them. No lock: under `App.mu`. It imports `app/event` and
  `app/outbox` (a stop's data) only, never `app`; the effects (the start and its brief, the verify, the close's commit
  and crash read, the reviewer's stop, the on-merge request, dispatch's `Fixes:` check) stay in `app`'s review files.
- `app/wire` (core, a leaf above `app/event`): the app socket's client half, what a caller can ask serve: every
  `Method*`, `Call`, `Request`/`Answer`, `Ask`, `Verdict` (with its retries and `OBOR_CALL_DEADLINE`), `SocketPath`,
  `NewCallID`, `JobReply`, `ResumeArgs` and `Resume*`, the status types (`Status`, `ProjectStatus`, `TaskStatus` …,
  `Scratch*`) and the `Backup` client. The owner's rule (`web.go`): the role classes of an agent row (`RoleLead`,
  `RoleRole`, `RoleIntegrator`, `RoleDrive`, `RoleWorker`, and `RoleClass` of a config role name), `Controls`, the
  role table of what the owner may do to a class from any source (`Can`: prompt, interrupt, resume, answer, start),
  and `WebControls`, that table behind the web's switch (web.control): serve's refusals and the web's rows call them. The event feed (`feed.go`): `FeedRecord` (a record and its task's spec `Ref`), `FeedSince` (the
  one read of it: serve's and `obor events`' while serve is down) and the `Feed` client. It imports `app/event`,
  `store`, `project`, `config` and `terminal`, never `app`; `mcp`, `launch`, `checks`, `view` and `web` import it
  instead of `app`. `Listen` and the handlers stay in `app`.
- `app/describe` (core, a leaf below `app`): a record as the readers word it, decoded with the types serve writes it
  with: `Describe` (`Described`, the event list's line and the facts the pages read), the event kinds
  (`Kind*`: the web's icons and filters), `NeedsText` (a needs-you fact's text) and `Age` (an age as obor status
  writes it). It imports `agents`, `app/event`, `app/review` and `app/wire` only, never `app`: the view, the web and `obor
  events` read records here, so a change in the core does not select them.
- Task state and the per-project event log (the `events` table of `.obor/state/obor.db`; intent before an effect,
  result after).
- Scheduler rules: readiness (`--after`), dispatch, accept/reject/sendback, moved target, the integrator slot (no cap
  yet).
- Watchdogs: idle with a task, working without activity, blocked, pane exited.
- Interfaces it drives adapters through: `Panes` (subscribe, snapshot), `Options.Notify` (the owner's notification
  chain, which cmd/obor builds over the platform's desktop backend and the terminal's toast), `Lanes` (a project's lanes), and,
  on its `Loop`, `Scratch` (submit/gate/resolved/publish/after_merge/landed/unpin), `Agents` (launch/stop/interrupt), `Prompter`
  (a job's wake, a line typed to the agent in a pane), `Poster` (posted to a session's inbox), `Specs`, `Nightly` and `Restart` (serve's own restart after a code merge).
  API: `app.New(Options, Panes, Lanes)`, `(*App).Serve(ctx)`. Its rig tests (`*_ext_test.go`) run in a
  `testing/synctest` bubble on in-memory connections (`bubble`, `rig_bubble_ext_test.go`), and the ones that need a unix
  socket are `*_integration_test.go` files.

**adapters** — one outside system each.
- `herdr`: herdr socket client (events.subscribe, session.snapshot, agent.prompt, pane.*). Implements `port.Panes`,
  `port.PaneOps` (a pane read by its id, the two ways to type: `Write` into a pane, `Prompt` to its agent; `start.go`:
  herdr's agent start, its name-taken retry and the evidence rule on `launch_pending`) with `port.Prompter`,
  `port.PaneControl` (its name registry), and `port.TerminalSetup` as `Setup` (`setup.go`: setup's placements carried out in tabs,
  workspaces and splits (`Place` reads herdr's tabs into `app/layout`'s types and does what its answer says), herdr's `resume_agents_on_restore` hint, the workspace rename); herdr's own `Pane` (tab and workspace ids, the name herdr runs an agent under) stays
  here; `server.go`: `Server` for serve's subscribe, a herdr server that does not run started in a session of its own;
  `cmd/obor`'s `terminal` builds the project's `port.Terminal` over these; `herdr/herdrtest` is its fake (test
  helper).
- `hc`: the herdr-core (`hc`) socket client, the second terminal adapter (its facts in `docs/research/hc-probes.md`;
  a project runs on it when `obor lead` is called from an hc terminal, experimental): `hello` and the version rule (`client.go`), the
  core's environment (`env.go`: `CheckEnv` refuses a core holding another terminal's identity (`project.ForeignIdentity`), `Check` for
  `obor setup check`, `Core` for serve's subscribe: a core that is down started from a scrubbed environment), a terminal record as a pane (labels `obor.project`/`obor.agent`
  as its group and label, the kind from its status's app, else the `obor.kind` label) and `port.Panes` (`panes.go`),
  one unfiltered `events.subscribe` and its endings (`stream.go`), `port.PaneOps`: its reads (`client.go`) and
  `control.go` (`Prompt`: `terminal.send`, whose native `blocked` answer is `port.Blocked`; `Write`, `SendKeys`,
  `RenamePane`, `WaitStatus`: `app/shellpane`'s on its own subscription), and its start
  (`start.go`: `app/shellpane`'s start over the terminal record), `setup.go` (`RenameProject`), `place.go` (`Place`), and `contract.go` (what obor sends and reads, checked against a committed copy of hc's schema); `hc/hctest` is
  its fake (test helper).
- `rex`: the Rex client, the third terminal adapter (a project runs on it
  when `obor lead` is called from a Rex block): the `rex` CLI on PATH, one `rex api call` per request and its errors (`client.go`: exit status 4 is no server,
  Rex's `code=` its answer; no `rex` on PATH the refusal naming the app bundle's directory, `Check` for `obor setup
  check`), a terminal block as a pane (its session's label the group, its label the label, the root
  `program_status` record as a `progstatus.Report` only while its `owner.pid` is the foreground) and `port.Panes`
  (`panes.go`), one `rex events --all --json` with the client lines dropped, synced before
  the snapshot, its block events applied and its exit a refresh (`stream.go`), `port.PaneOps`
  (`control.go`: a block found by its id (`target.resolve`), a paste and `rex send-key` for the
  typing behind `port.Control`, `WaitStatus` and `Start` by `app/shellpane`), `port.TerminalSetup` (`place.go`:
  one session per project labelled with its name, its windows `app/layout`'s tabs, every window and block unfocused;
  `setup.go`: the agents, the rename, the close, the lead's home), a block's environment (`env.go`: every block obor
  makes runs its shell through `env -u` for each pane or session identity name the server's environment holds, read by
  a probe block), and `contract.go` (the methods, params, options and fields obor uses, checked against a committed
  copy of `rex api describe`; the stream's event names, which no schema has; the CLI commands; the stream's delivery
  guarantee). Only `cmd/obor/terminal.go` and `tests/conformance` import it; no fake Rex server (mapping functions are
  tested on recorded JSON, the live tier reads a scratch server).
- `checks`: git and the merge gate: lanes (`checks.Lane`, `LaneSetup`), serve's worktree `<lanes_dir>/merge` (submit,
  gate: merge and compile, resolved, publish, after_merge over pins under `refs/obor/`), the lane test of a candidate in
  the task's lane worktree (`lanetest.go`, `Scratch.Test`: the class's checks), nightly/milestone checks in their own worktree,
  flakes, and the lane table (`LaneTable`: worktree facts for `obor status` and `app.Lanes`, merge evidence; `Lanes` is serve's
  `app.Lanes` adapter, each lane's configured type), and the docs page's git (`docs.go`: `TrackedDocs`, `DocsHead`,
  `IndexFile`, `DocsIndex`, `GrepDocs`: a search's lines over the docs' files in the checkout).
  Implements `port.Workflow` as `ScratchFF` (`workflow.go`, merge.workflow `scratch-ff`: `Scratch`, the lane steps
  `Lane` takes over its config, the target, the review git cmd/obor gives it). `Scratch` decides over git's answers; its git goes through `gitReader`/`gitWriter`
  (`gitio.go`: `realGit`, the one adapter over real git), so its decision tests run on `fakegit_test.go`'s fake; the
  workflow contract table (`testkit.WorkflowContract`, run on internal/app's `FakeWorkflow` too) and the real-git cases
  are behind `//go:build integration` (`workflow_integration_test.go`, `scratch_integration_test.go`, `gitlock_integration_test.go`).
- `activity`: the agents' own record of their work, the watchdogs' evidence, as the core's `AgentActivity` port: `Files`
  (`activity.go`) reads each agent's transcript (its last write, and `lastTurn` from the file's tail a chunk at a time)
  and the machine's process table (`background.ReadProcs`), with a pane's process info from the terminal
  (`Options.Info`); `ErrUnknown` is the child check's "cannot tell", never idle. serve builds it; the core reads no file
  or process table for activity.
- `launch`: start, stop (the kill sequence; a confirmed stop also releases the stopped agent's sessions' claims in its kind's database, `agents.ClaimReleaser`), interrupt (stop's first half: the kind's keys alone) and restart an agent
  CLI in its pane (`Launcher`, panes via
  `app.PaneControl`, the agent's start itself the terminal's `port.PaneOps.Start`; implements `app.Agents` and `app.Starter`); under the per-lane restart lock (`project.RestartLock`); a start whose
  agent's newest session serve deleted is fresh, said; `locate.go`: `Locate`, the one decision before a start or stop touches a pane (serve's `where`
  answer, the pane list, the terminal's holder of the name), under that lock; the restore after the terminal restarts (`Restorer`: serve's run for its project, after a
  lost connection or at its first connect after a herdr restart, under its `RestoreLock`); `session.go`: the id obor names a fresh Claude
  start and records before it runs, and a fresh Codex start's session from the transcript its process holds
  open (a Codex rollout), both reported to serve; `CLIVersions`: the first line of each kind's
  `<kind> --version`, for serve's version read.
- `herdrapp`: the herdr-app window's CLI client (`herdr-app ls`, `do <command> '<json>'`, `commands`, `--version`), the
  surface that shows hc's terminals: `Spaces` (each space's id, name, folder, named flag and machine, its tabs) and the
  local layout it needs — `EnsureSpace` (a project's space by name and folder: `space.new`, or an unnamed space at that
  folder renamed), `NewTab` (`tab.new`), `RenameTab` and `Labels` (`herdr.space`/`herdr.tab`
  for a terminal to show in a tab); a typed no-window error (`port.NotRunning`: place by labels later, never start the
  app), the version rule (≥ 0.1.16) and `contract.go` (the commands and arguments obor sends, checked against a
  committed copy of `herdr-app commands`; `tests/conformance` compares the copy with the installed app). Only
  `internal/hc` imports it, for the hc layout; `herdrapptest` is its fake (test helper).
- `mcp`: stdio shim from an agent to the app's socket; typed tools per role: the worker's `job_next`/`task_done`/`merge_preview`, the
  integrator's jobs and verdicts. The lead gets no tools: its chat work goes through the CLI, one request path.
- `guard`: the Claude Code hooks: PreToolUse (Bash parse, edit checks, the headless ban, every terminal CLI command but its reads outside the lead (`terminal.CLI.Reads`),
  obor's plugins: `plugins.go`), Stop (the worker's
  task_done, and every agent's live background run), StopFailure, SessionStart, UserPromptSubmit, whoami.
- `setup`: make a project obor-ready (config, lanes, panes, roles, githooks, Claude plugin, agent kinds (`setup agents`), MCP report; it
  starts agents through the launcher's one start (`port.Launcher.Launch`, given setup's placement and refusing rather
  than stopping a running agent; a pane with no `--start` is the same launch with its `NoAgent` option: label the pane and
  type its env, start no agent) that `cmd/obor` injects as a `port.Launcher`, and asks the terminal for panes through
  `port.TerminalSetup`, whose adapter lays them out; `obor setup check` runs the terminal's own check, `check.go`;
  `models.go`: the starter models and levels init writes, and setup agents' `agents.models` upgrade step); `obor init`
  (`oborinit.go`: the steps chained with no questions; serve install through `Setup.Serve`, which `cmd/obor` wires
  to `service`); `obor uninstall` (`uninstall.go`: those steps undone in reverse; serve, the agents and the main
  repo's git through `Setup.Down`, which `cmd/obor/uninstall.go` wires to the stop path, `service` and `checks.GitPruner`;
  the terminal closes the project's panes through `port.TerminalSetup.CloseProject`).
- `service`: the service jobs behind a manager backend (launchd on darwin; systemd's user manager on linux when
  one answers with the user unit directory on its UnitPath; elsewhere no manager, and each verb says to run
  `obor serve` yourself): each project's serve job and the machine's web job, read as one `State` (installed
  definition, current, loaded, pid, owner, could-not-ask) by every caller — install, init, start, stop, uninstall,
  kind switch, the binary followers, `obor status`' serve and web lines — with `launchctl` bootstrap / bootout /
  kickstart / print inside the launchd backend (its plists under `~/Library/LaunchAgents/`); the systemd unit text,
  the `systemctl show` state mapping and the systemd backend (`systemdctl.go`: `systemctl --user` daemon-reload /
  enable --now / restart / disable --now through `ExecSystemctl`, its units under `~/.config/systemd/user/`, the
  web unit's changes serialized across projects by a flock, `lockfile_unix.go`).

**view** — `view`: the project's read model. `view.Build(view.Input{Status, Err, Lanes, DB, Now, Events})`
joins serve's status answer (none when serve is down, with its error), the git lane table (`checks.LaneTable`) and the
store (read-only: specs, events) into one `view.Project`: serve, running and pending, the lanes (state column, spec
rev, open job), serve's tasks and agents, the role agents, needs-you, the full check, the pause, the lines, the queue
(merge loop with stages and the next by id, waiting dispatches: after | lane | never dispatched, the review request,
the outbox, pause, nightly) and the newest worded events (seq, ts, task, line). `view.Load` is that build for one
project at a root (serve's answer, the lane table, the store), as `obor web` builds every project the machine knows.
`background.go` is the agents' long-running background processes (`Input.Background`, by agent name;
`ScanBackground`: one `ps` per build, each agent pane's foreground leader from the caller's process info, its descendants
running > 30 s through its shells, helpers left out), labelled from the PreToolUse hook's records
(`project.AppendBackground` / `BackgroundCalls`, `.obor/state/background.jsonl`); the process table and the call's
matching are `internal/background`'s.
`view.Detail` is the drill-down the API serves and nothing else: a task's state, spec, report, gate line and log,
needs-you, records and jobs; every task the store knows (`TaskList`, the tasks page: one read each of the specs, the
dispatch, merge, drop and review facts and the log's activity per task); an agent's sessions (a transcript path and last write, never contents), briefs, lines and
jobs; a job's text (a `prompts` row). The pages read narrow: `view.LoadTask`, `view.LoadAgent`, `view.LoadSetup`
and `view.LoadRows` (the v1 agent rows) build only their read's facts (a task, agent or rows read runs no git and no
ps; setup reads the lane states). `NewestSeq` is the log's newest seq, a page's cursor. `docs.go` is the docs page's list (`DocCache`: the
tracked `.md` files `checks.TrackedDocs` reads, each with its first level-1 heading (`DocTitle`), pinned and grouped by
`BuildDocs`, read again when HEAD, git's index or one of those files moves) and `ReadDoc`, the one read of a doc's text
(only a path git's index tracks at the read, as a regular file, never out of the root); `docsearch.go` is `Search`, the
docs search: the listed docs' lines holding every word of a query (`checks.GrepDocs`), each text cut around its first
hit, at most `MaxDocHits`. It may import base, core and the adapters; only entry packages import it. **Every reader of
project state goes through `view`**:
`obor status` (`--json` prints `view.Project` as is) and `obor web` render the same struct, so a field added for one
appears in both; the narrow page reads share its mapping helpers, and there is no second Project builder.

**test helpers** — `testkit` (fixture projects, the store helpers tests use, the workflow and terminal contract tables),
`herdr/herdrtest` (the fake herdr socket: scripted panes and plugins, and every request a test's client sent),
`hc/hctest` (an in-memory hc core: terminal records, the methods the hc client calls, events with seq, heartbeat and
missed, and a shell that runs the programs a test names, with each send and key it got), and
`herdrapp/herdrapptest` (an in-memory herdr-app window: spaces and tabs, `ls`/`do`/`commands`/`--version` JSON replies,
and every call a test's client made).

**entry** — `cmd/obor`: flags and wiring only; `obor status`' rendering of
`view.Project` (rendering only: no state is joined there); the
thin `app.Specs`, `Lanes`, `Poster` adapters and the review git (`reviewGit`, `port.Review`) live here; `workflowOf`
picks the workflow by merge.workflow (and `configFile`, `app.ConfigFile` on the main checkout's git); `terminal.go`
builds the project's terminal (`port.Terminal`: herdr, hc with serve's hold on its core, or rex), and no other production file imports
`internal/herdr`, `internal/hc` or `internal/rex` (`TestOneTerminalBuilder`). The lead's chat commands use the same CLI;
every subcommand `cmd/obor` dispatches is listed in `help.Commands` (`internal/help/help.go`, enforced by
`TestHelpTableMatchesDispatch`).
- `web` (`internal/web`): `obor web`'s HTTP server over the read model — the API (`/api/projects`,
  `/api/machine` (how many projects run and the stopped ones' names), `/api/view`, `/api/setup`, `/api/task`, `/api/tasks`, `/api/agent`, `/api/job`, `/api/cursor` (the store's newest seq, a page's starting cursor),
  `/api/help`: `help.Commands` and the kit's README sections, read at the request; `/api/docs` and `/api/doc`: the
  markdown files git's index tracks in the main checkout, `view.DocCache` per HEAD, index and each doc's file stat, a
  path outside that list or one the index no longer tracks refused; `/api/docsearch`: those files searched for the lines
  holding every word of `q` (`view.DocCache.Search`, at most `view.MaxDocHits`)), the agent-session API (v1; its
  contract is `docs/design.md` "obor web's agent-session API (v1)"): the reads `/api/v1/meta`, `/api/v1/agents` and
  `/api/v1/agent/stream` (`session.go`: the routes and the reads' refusal codes;
  `rows.go`: the agent rows and a stream's status, from `view.LoadRows`'s narrow read — serve's answer, the config and
  the store's lane rows, no git and no ps; SSE polled while a client stays), `/api/v1/attention` and `/api/v1/feed/stream` (`feed.go`:
  every project's rows, what needs the owner and each project's newest seq, one stream), and the writes `/api/v1/agent/prompt`,
  `/api/v1/agent/interrupt`, `/api/v1/agent/start` and `/api/v1/task/resume` (`control.go`:
  the owner's text typed into an agent's pane, an agent's turn ended, a stopped agent started, and the owner's word to a
  lane worker's task, with serve's refusal codes and their statuses,
  and `indeterminate` (504) for a call its deadline ended unanswered), the terminal view's WebSocket
  `/api/v1/agent/term` (`term.go`: the pane's stream relayed byte for byte, and the page's input under web.control and
  the role table (`wire.WebControls`): text where a row can be prompted, a dialog's keys where it can answer and waits
  at one (a lane worker and the integrator too), the mouse where the program takes it, a scroll of the pane in the
  terminal (its scrollback, or the program's own); `ws.go`: the RFC 6455 server side it needs), the Fits a view
  takes (`fit.go`: the pane's size held for one view at a time and given back when the Fit ends or obor web stops;
  `fitoff.go`: `GET /api/v1/fits` and the state record each obor web leaves, so `obor fit off` finds it), and the
  page: a Svelte app whose source is `web/` at the repo's root, built by `make web` into `internal/web/dist`
  (committed, `embed`; the Go build needs no Node, `TestDistFresh` fails on a stale build). Loopback or the Mac's
  Tailscale address (`ListenAddr`), no auth; its own process, never inside serve. Its thirteen write routes, one table
  (`writeRoutes`, which the guard's list of web writes matches): `POST /api/config` (a list of changes and the config
  revision they were made on, one commit), `POST /api/pause`, the four agent-session writes,
  `POST /api/v1/fits/release` (obor web's own Fit state, `fitoff.go`) and the Settings page's
  `POST /api/settings/save` and `POST /api/settings/test` (`settings.go`, beside the read
  `GET /api/settings`), `POST /api/plugins/save` and `POST /api/plugins/enable` (`plugins.go`, beside the reads
  `GET /api/plugins` and `GET /api/plugins/log`), and the Shown pages' `POST /api/shown/seen` and
  `POST /api/shown/delete` (`shown.go`, beside the reads `GET /api/shown`, `GET /api/shown/text` and
  `GET /api/shown/image`), taken only from the page's own origin: all but the release, the settings writes, the plugin
  writes and the shown writes are requests on the project's app socket (`wire`), where serve writes; the plugin writes
  change `internal/plugins`' files under their locks, no answer holds a stored secret, and the plugin's supervisor acts on
  the changed files; the shown writes change `internal/shown`'s files in the project's `.obor/state/shown/`; the release
  ends a hold
  obor web keeps in memory, and the settings save writes the machine settings file itself under its
  lock and revision check while the test note submits through the desktop backend (`Server.Desktop`,
  wired in `cmd/obor/web.go`) and writes nothing. `GET /api/reach` (`reach.go`) says in words whether other devices can
  open it through a Tailscale rule; `internet.go` (`WatchInternet`) reads the same answers, asks itself after 5 minutes
  without one, and keeps the one desktop note of a Funnel rule that opens obor web to the internet.
