# A generic plugin system for obor

Advisor answer (ob-advisor, Fable), 2026-12-18, at staging `eed7423b6` (v0.63.2). Design only: no code, no visual
design. Question from the owner through the lead: plugins added with `obor plugin add` or similar, no obor code per
plugin, third parties thought through, no terminal pane kept for one.

Sources: `docs/agents/integrations.md`, `docs/agents/kind-protocol.md`, `docs/research/first-mod-gaps.md`,
`docs/research/bun-rewrite-advice.md`, `docs/decisions.md`, `docs/design.md`, `BACKLOG.md`, `AGENTS.md`,
`mods/needs-you-telegram/`, `internal/service`, `internal/settings`, `internal/guard`, `cmd/obor/web.go`, the files
under `~/.obor` and `~/Library/LaunchAgents` (read only), and the public docs of gh, Claude Code, herdr, VS Code and
Raycast (section 6). **Fact** = read today in the code or a cited page. **Opinion** = mine, marked or under a
"Recommendation" heading.

## Answer

**A plugin is a directory with a manifest, `obor-plugin.json`, added with `obor plugin add <directory | git
repository>`, pinned to a commit, and run by obor web.** No obor code names a plugin: obor reads the manifest for the
command to run, the settings to ask for and what the plugin says it needs.

1. **One package, several sorts.** Adding, pinning, the list, settings and trust are the same for every plugin. What a
   plugin provides is a key of its manifest. The first version has one sort: `run`, a background process. An agent
   kind keeps its own protocol (`docs/agents/kind-protocol.md`) and joins the package as a second key when a kind
   outside the kit exists. Not built: terminal adapter, web panel, command, notification channel (section 1).
2. **Commands:** `add`, `list`, `remove`, `update`, `enable`, `disable`, `restart`, `set`, `logs`. Sources: a local
   directory (linked in place) and a git repository (cloned, recorded with its commit). No automatic update, no build
   step, no registry.
3. **obor web runs the plugins.** It is the one obor process per machine, starts at login under launchd (systemd on
   Linux), is restarted when it dies and follows a new obor binary (`docs/design.md:672-677`, `:852-869`). A plugin is
   its child: restarted with a backoff, its output in `~/.obor/plugins/<name>/log`. No new launchd job, so no new
   row in macOS Login Items. Plugins are machine-wide.
4. **A plugin does what an integration does** (`docs/agents/integrations.md`): it runs `obor events --follow --all
   --json` with its own cursor and calls the obor CLI. Its settings are a list in the manifest; obor stores the
   values in `~/.obor/plugins/<name>/settings.json` (0600) and hands the plugin that file's path. The Settings page
   draws the form from the manifest, so a new plugin needs no change to obor or the page.
5. **Trust: obor shows, it does not sandbox.** A plugin runs as the owner's OS user and can read every file the owner
   can, reach any host and run `obor` as the owner. obor enforces what is its own: only the owner, in a terminal, adds
   or updates a plugin (the guard denies every agent, the lead included); the code that runs is the commit the owner
   approved; every update is shown and confirmed; a project's repository never installs or enables one.
6. **The first version** is five obor tasks and one mod task (section 7). Its proof: needs-you-telegram added with
   `obor plugin add`, the Mac restarted, a wait reaching the phone with no terminal open, and `grep -ri telegram cmd
   internal kinds` printing nothing (it prints nothing today).

**What of the 2026-12-09 trial default still holds** (`docs/decisions.md:122-125`):

- **Holds: Go stays, no Bun rewrite, no TypeScript layer inside obor.** A plugin is out of process, in any language,
  on the points that exist. This is option (b1) of that advice, "the way to grow, one point at a time, each with a
  named first user" (`docs/research/bun-rewrite-advice.md:130`); the first user is needs-you-telegram. It also matches
  the accepted target architecture: "agent kinds and integrations become out-of-process plugins"
  (`docs/decisions.md:388`).
- **Holds: event commands wait** for a second plugin that wants push in place of a follower
  (`docs/research/first-mod-gaps.md:69-71`).
- **Changes: "nobody needs a plugin system".** None of the four reopen triggers fired. What reopened it is a gap that
  advice did not see: a mod has no one to start it. Its README says "run it in a terminal, tmux, or your own launchd
  job" (`mods/needs-you-telegram/README.md:45-46`), and a restart on 12-17 left the phone silent for every project
  (`BACKLOG.md:30-37`). The missing part is who installs and runs a plugin, not a new extension point.
- **Still true, and owed with this design: a plugin API is a compatibility promise** (`docs/research/bun-rewrite-advice.md:31-33`),
  against the rule that compatibility is kept only for obor-kit and axis-alies (`docs/decisions.md:361`). Owner
  decision 6 keeps the promise narrow.

## 1. What a plugin is

### The manifest

`obor-plugin.json` in the plugin's root directory. JSON, as obor's own config; no new dependency.

```json
{
  "api": 1,
  "name": "needs-you-telegram",
  "version": "1.0.0",
  "description": "An agent's wait on the owner, as a Telegram message",
  "min_obor": "0.64.0",
  "platforms": ["darwin", "linux"],
  "run": {"command": ["bun", "run", "main.ts"]},
  "needs": {
    "programs": ["bun"],
    "network": ["api.telegram.org"],
    "obor": ["events --all"]
  },
  "settings": [
    {"key": "bot_token", "title": "Bot token", "type": "secret", "required": true, "description": "From @BotFather"},
    {"key": "chat_id", "title": "Chat id", "type": "string", "required": true},
    {"key": "web_url", "title": "obor web's address as the phone reaches it", "type": "string", "required": true},
    {"key": "push_after_min", "title": "Minutes a wait stands before its push", "type": "number", "default": 5, "min": 1}
  ]
}
```

| Key | Meaning | obor's use |
|---|---|---|
| `api` | The plugin API the plugin was written for: the manifest's shape, the variables it is started with, the settings file, the stop signal, and the feed records the API's page names | Refused when obor does not speak it, naming both numbers. Today the only value is `1` |
| `name` | `[a-z0-9-]+`, the plugin's name on this machine | Its directory, its row in the list, its commands. A second plugin of the same name is refused, as gh does |
| `version` | The author's label | Shown. Never compared: the commit is what identifies the code |
| `min_obor` | Optional: the oldest obor release with what the plugin uses inside its `api` (a feed record added later) | Refused at add and at start on an older obor (`internal/version` already compares releases) |
| `platforms` | Optional: `darwin`, `linux` | Refused elsewhere |
| `run.command` | The background process: an argv, no shell, run in the plugin's directory | The supervisor starts it (section 3) |
| `needs` | What the author says the plugin uses: programs on `PATH`, hosts, obor commands | `programs` is checked before each start. The rest is **shown, not enforced** (section 5) |
| `settings` | The values the owner gives (section 4) | The form in `obor plugin set` and on the Settings page; checked before each start |

A key obor does not know is ignored with a warning in `obor plugin list`, as a kind ignores an unknown field
(`docs/agents/kind-protocol.md:95`), so adding a key needs no new `api`.

### Versioning: three numbers, three jobs

- **`api`** detects a break. obor raises it when it changes something a plugin was promised (a variable's name, a
  promised feed record's shape). A plugin of an older `api` is then refused with one line naming what to update;
  obor may speak two for a release.
- **`min_obor`** detects a missing feature inside one `api`. herdr has only this one (`min_herdr_version`); VS Code
  and Claude Code use a range (`engines`). A range's upper bound is always a guess, so obor takes the minimum.
- **The commit** identifies the code. `version` is for people.

### One "plugin" idea or two

**Recommendation: one package idea, one contract per sort.** A background plugin and an agent kind share how they
are added, pinned, listed, updated and trusted. They do not share a contract, and should not:

| | Background plugin (`run`) | Agent kind |
|---|---|---|
| Runs | One process for the machine, for as long as obor web runs | One process per call, which exits (`docs/agents/kind-protocol.md:92`) |
| Chosen | Machine-wide, by the owner | Per project, in committed config: `agents.kinds.<name>.plugin` (`docs/agents/kind-protocol.md:72-75`) |
| Authority inside obor | None: it reads the feed | Its manifest feeds the guard's headless rules and its `start` builds an agent's argv (`docs/agents/kind-protocol.md:86-88`, `:112`) |

So the kind protocol stays as it is. When a kind outside the kit exists, the manifest gains `"kinds": {"<name>":
{"command": [...]}}` and a project's config names the installed plugin in place of a path. Not in the first version:
no config names a third-party kind (`docs/research/bun-rewrite-advice.md:70`).

### Other sorts

| Sort | Verdict | Why |
|---|---|---|
| **Background process** (`run`) | First version | needs-you-telegram |
| **Agent kind** (`kinds`) | Named, not built | The protocol exists; the packaging waits for the first kind outside the kit |
| **Notification channel** | Named, not built; the likely second sort | A channel would receive the notes obor has decided to show (`settings.Decide`, `docs/design.md:1097-1100`) with their withdrawal, so quiet hours, mute and kinds apply to the phone as to the desktop. Today the mod decides by itself from the raw feed. Build it when a second channel is wanted or the owner wants the phone to follow Settings |
| **Event command** (`on.<step>` runs a command per record) | Waits | It does not fit this plugin: a push after N minutes needs a timer and state (`docs/research/first-mod-gaps.md:44-51`) |
| **Command** (`obor <name> …`, as gh's extensions) | Waits | No user. Cheap when wanted: `obor plugin exec <name> [args]` |
| **Terminal adapter** | Do not build | About 35 port methods and a stream; the API would be larger than an adapter (`docs/research/bun-rewrite-advice.md:84-86`) |
| **Web panel** | Do not build | obor web has no login on a tailnet address (`docs/design.md:461`), so a third party's script in the page's origin could use every write route of every project. If one is ever wanted: a frame from another origin, never a script in obor's page |

## 2. Commands and sources

| Command | What it does |
|---|---|
| `obor plugin add <source> [--ref <tag\|branch\|commit>] [--path <subdir>] [--yes]` | Fetches into a staging directory, runs nothing, shows the confirmation (section 5), then records the plugin, asks for its required settings and enables it |
| `obor plugin list` | Each plugin: name, version, source, commit, state (`running since …`, `disabled`, `needs settings: bot_token`, `cannot start: bun is not on obor web's PATH`, `failing: exit 1, 7 restarts`, `changed on disk`), and whether obor web runs |
| `obor plugin remove <name> [--keep-data]` | Stops it, deletes its code, settings and data |
| `obor plugin update [<name>\|--all] [--dry-run] [--yes]` | Resolves the recorded ref again; on a new commit shows what changed and asks (section 5) |
| `obor plugin enable\|disable <name>` | Switches it on or off; settings and data stay |
| `obor plugin restart <name>` | Stops and starts it: after an edit to a linked directory |
| `obor plugin set <name> [<key> [<value>]]` | Sets a setting; no arguments asks for each. A `secret` is read with no echo or from stdin, never from argv (shell history) |
| `obor plugin logs <name> [-f]` | Prints its log |

Nine verbs. `status` is `list`; `enable`/`disable` stay because a failing or doubted plugin must be stoppable without
losing its settings.

**How a command reaches the supervisor:** through one file. `~/.obor/plugins.json` is the list (name, source, ref,
commit, enabled, a restart counter), written under a lock with a revision check, as `settings.Save` writes
`~/.obor/settings.json` (`internal/settings/settings.go:184-225`). The supervisor reads it at its start and when it
changes, and makes the processes match. No socket, and a command works while obor web is down.

### Sources

- **A local directory**, linked in place and never copied (gh's `install .`, herdr's `link`). It is the way to write a
  plugin. It has no pin: `list` marks it `linked`, `update` skips it, and `add` warns when the directory lies inside
  an obor project's checkout, since that project's agents can change the code.
- **A git repository**: a URL or `owner/repo` (GitHub), with `--path` for a plugin in a subdirectory. Cloned to
  `~/.obor/plugins/<name>/src/<commit>`.
- **Nothing else.** No npm, archive or registry name. A registry is later a lookup from a name to a git URL and a
  commit, which is what the list already records; herdr's marketplace is an index of tagged GitHub repositories and
  Claude Code's is a JSON file of sources. The format blocks neither.

### Pinning and updates

- Every git plugin is recorded with its full commit. That commit is what runs.
- `--ref` records what `update` follows: a branch or tag is resolved again at each `update`; a commit never moves;
  no `--ref` follows the remote's default branch.
- **No automatic update and no background check.** An update is new code that runs as the owner. `obor plugin update
  --dry-run` asks the remotes.
- **No build step.** A plugin runs from its checkout as it is. An install step (`npm install`) would run a third
  party's scripts before the owner has seen anything run; herdr has `[[build]]` and runs it after the confirmation.
  needs-you-telegram has no dependency to install. A compiled plugin waits (section 7).

### Layout (under `project.StateHome`, `~/.obor`)

```
~/.obor/plugins.json                  the list
~/.obor/plugins/state.json            what the supervisor last saw per plugin (pid, since, state, restarts, last exit)
~/.obor/plugins/<name>/src/<commit>/  the code (a linked plugin: none, the list names its directory)
~/.obor/plugins/<name>/settings.json  the values, 0600
~/.obor/plugins/<name>/data/          the plugin's own state, kept across updates
~/.obor/plugins/<name>/log, log.1     its output
```

## 3. Who runs it

**Recommendation: obor web.**

| Host | For | Against |
|---|---|---|
| **obor web** | One per machine, covers every project. Starts at login (`RunAtLoad`, `KeepAlive`: `internal/service/launchd.go:70-72`). Follows a new obor binary. systemd runs the same job on Linux. It already owns the Settings page and the machine settings write. No new background item | A web crash restarts the plugins. A web that cannot bind its port runs none |
| **A launchd job per plugin** | launchd restarts each one independently | One more Login Items row and banner per plugin, named by the interpreter's signer (bun), not obor; the owner chose "one supervisor entry" as the direction and rejected per-project launcher copies (`docs/decisions.md:86-88`, `BACKLOG.md:89-93`). A second implementation for systemd. A plist per third-party program |
| **serve** | It already runs | One per project: wrong scope for "every project on this Mac", and six candidates |

The supervisor is a package (`internal/plugins`) that `obor web` starts. If the coupling to web ever hurts, the same
package runs under its own job with no change to a manifest or the list.

**How it runs a plugin** (opinion, the design):

- **One supervisor per machine:** the obor web that holds a lock file runs the plugins. A second `obor web` started by
  hand (a tailnet `--listen`) finds the lock held and runs none.
- **Before a start** it checks: enabled, `api`, `min_obor`, `platforms`, each of `needs.programs` on its own `PATH`,
  every required setting present and valid, and for a git plugin that the checkout's commit is the recorded one with
  no changed file. A failed check is a state with its reason in `list`, and no start.
- **The process:** `run.command`, working directory the plugin's code, its own process group (`AGENTS.md:35`), stdin
  closed, stdout and stderr to its log. Its environment is built, not inherited: `PATH`, `HOME`, the locale, `TMPDIR`,
  and `OBOR_BIN` (the kit's shim, so the plugin's `obor` is the version obor web runs), `OBOR_PLUGIN_NAME`,
  `OBOR_PLUGIN_API`, `OBOR_PLUGIN_DATA`, `OBOR_PLUGIN_SETTINGS`. No `OBOR_ROLE`, `OBOR_LANE`, `OBOR_PANE` or terminal
  variable. `OBOR_PLUGIN_ROOT` is not used: that name is the kit's root (`internal/project/project.go:267`).
- **A stop** is TERM to the group, 5 s, then KILL. The mod already ends on TERM (`mods/needs-you-telegram/main.ts:21`).
- **After an exit, whatever the code:** a restart after 1 s, doubling to 60 s, back to 1 s once a run lasted 30 s
  (the mod's own numbers for its child, `mods/needs-you-telegram/follow.ts:38`). Five exits in a row with no 30 s run
  is the state `failing` and one owner note, withdrawn when a run lasts; the retries continue at 60 s.
- **Logs:** the plugin's output and the supervisor's own lines (`obor: started pid …`, `obor: exited 1, next start in
  8 s`) in one file, rotated by size as `serve.log` is (`internal/service/service.go:226-229`).

**The cases the lead named:**

- **The Mac restarts:** launchd starts `obor.web` at login, obor web starts the plugins. No terminal is involved. A
  LaunchAgent starts at login, not at boot: until the owner logs in, nothing of obor runs, plugins included.
- **A plugin crashes:** the backoff above.
- **An obor update:** obor web exits 0 for launchd to start the new build (`cmd/obor/web.go:111-116`), about twice a
  day (`docs/research/bun-rewrite-advice.md:31`). It stops its plugins first; the new web starts them. A plugin that
  keeps its cursor repeats nothing and misses nothing (`docs/agents/integrations.md:59-61`).
- **Linux:** `obor-web.service` under the systemd user manager (`docs/design.md:645-648`), same supervisor. With no
  service manager, a hand-started `obor web` runs them.
- **`PATH`:** obor web's job carries the `PATH` of the shell that installed it (`docs/design.md:650-654`). Fact: on
  this Mac the plist's `PATH` has `~/.bun/bin`. On another machine a missing `bun` is the state `cannot start`, with
  the `PATH` named.
- **macOS:** a plugin is a child of obor's signed program, so it adds no Login Items row (opinion, from
  `docs/research/macos-background-banners.md:15`; not probed). It also means a macOS permission dialog for something
  a plugin does names obor (from `docs/research/macos-responsibility.md`; not probed).

**Machine-wide or per project: machine-wide.** One list, one process per plugin, every project's events. A plugin
that should skip a project takes that as a setting of its own. **A project's config never installs or enables a
plugin**: a cloned repository must not be able to start code on the machine. A project asking for a plugin (shown to
the owner, who adds it) can come later.

## 4. What a plugin may do

**Events in.** The plugin runs `"$OBOR_BIN" events --follow --all --json --after <cursor>` itself and keeps its
cursor in `OBOR_PLUGIN_DATA`, as the mod does today. Nothing new in obor. The alternative, the supervisor feeding
records on stdin and keeping the cursor, would take about 130 lines out of each plugin (gaps 1 and 2,
`docs/research/first-mod-gaps.md:19-20`) but needs an acknowledgement protocol; it waits for the second plugin.

**Calls into obor.** The obor CLI. Reads (`events`, `status`, `projects`) need no verb
(`docs/agents/integrations.md:43`). A write goes through a custom role's verbs, which each project grants in its own
committed config (`docs/agents/integrations.md:10-24`); a machine-wide plugin gets nothing in a project that does not
name its role. needs-you-telegram calls no verb. A plugin that acts (an answer sent from the phone) is a different
class of trust and is not designed here (section 5).

**Notifications.** A plugin sends through its own channel. obor notifies the owner of one thing about plugins: a
plugin that is `failing` (a new owner-note kind, shown by the same rules as the others). A plugin asking obor to
show a desktop note waits for a user.

### Settings and secrets

**The manifest declares, obor stores, the plugin reads one file.**

- A setting has `key`, `title`, `type`, and optionally `description`, `required`, `default`, `min`, `max`, `choices`
  (`[{"value", "title"}]`). Types: `string`, `secret`, `number`, `boolean`, `choice`. Raycast's `preferences`, VS
  Code's `contributes.configuration` and Claude Code's `userConfig` are this same idea (section 6).
- obor stores the values in `~/.obor/plugins/<name>/settings.json`, mode 0600, written under a lock with a revision
  check. The plugin is started with `OBOR_PLUGIN_SETTINGS=<that path>` and reads one JSON object. obor has checked
  it against the manifest, so the plugin needs no parser and no mode check (the mod's `settings.ts`, 54 lines, goes).
- A changed setting restarts the plugin.
- **Not in `~/.obor/settings.json`**, for three reasons: the lead may write that file (`docs/decisions.md:45`) and a
  plugin's settings are the owner's alone; its writer drops a key it does not know
  (`internal/settings/settings.go:27-28`, `:184`); and a token does not belong beside notification preferences.
- **A secret** is in the same 0600 file in the first version, as the Telegram token is today
  (`mods/needs-you-telegram/settings.ts:36-41`). The type marks it: obor never prints it, never logs it, and obor
  web never sends it to the page. The macOS Keychain can take over the `secret` type later with no manifest change.

### The Settings page, with no obor change per plugin

obor web serves `GET /api/plugins`: each plugin's name, version, source, commit, state with its reason, the
manifest's `settings` list, and the stored values, a secret only as set or not set. The page draws one section per
plugin from that list: a text field for `string`, a field that shows "set" and takes a new value for `secret`, a
number field with `min` and `max`, a switch for `boolean`, a select for `choice`. The state `needs settings` is the
page's prompt to fill them. Two writes join the write-route table (`docs/design.md:448-450`): save a plugin's
settings, and switch it on or off. **Add, update and remove are not on the page** (section 5). The look is the
designer's.

## 5. Third parties and trust

A plugin runs as the owner's OS user. That sentence decides most of this section.

### What obor can enforce

These are rules about obor's own behaviour.

| Rule | How |
|---|---|
| Nothing runs that the owner did not add | `add`, `update`, `remove`, `enable`, `disable`, `restart` and `set` are the role-less owner's. The guard denies them to every role, the lead included, as it denies `obor answer` and `obor prompt` (`internal/guard/shell.go:871-896`), and denies a role's write to `~/.obor/plugins.json` and under `~/.obor/plugins/`, as it does the settings file (`internal/guard/guard.go:448-474`) |
| The code that runs is the code approved | A git plugin is pinned to a commit; before each start the supervisor checks the checkout is that commit with no changed file. A mismatch is `changed on disk`, an owner note, and no start |
| No silent change | No automatic update. Every update is shown and confirmed |
| A repository cannot install a plugin | Nothing in a project's config adds or enables one |
| Add and update happen in a terminal | obor web has no login on a tailnet address, where "every tailnet device has full control" (`docs/design.md:461`). An add route there would let any tailnet device run code as the owner |
| obor does not leak a secret | Never in a log line, an API answer or argv |
| Version gates | `api`, `min_obor`, `platforms`, `needs.programs` |

### What obor can only show

- **`needs` is the author's statement.** obor does not confine a plugin. It can read every file the owner can (SSH
  keys, every repository, another plugin's token), talk to any host, and start any program.
- **It can act as the owner in obor.** obor takes a caller's role from its environment (`OBOR_ROLE`,
  `internal/project/project.go:285-289`); a process with none is the owner. A plugin can run `obor answer` (approve
  an agent's permission dialog), `obor prompt`, `obor dispatch`. Role verbs order cooperating callers; they are no
  boundary against code running as the user.
- **The guard is an accident guard** (`internal/guard/guard.go:36-38`). It stops an agent that follows its rules or
  slips. An agent that writes the list through an interpreter is not stopped. obor can detect code that differs
  from the approved record; it cannot detect a forged record, because the record is a file of the same user.
- **A linked directory has no pin.** Whoever can write the directory changes what runs.

**The step from showing to enforcing is an OS sandbox** built from `needs` (file writes only under the data
directory, no read of `~/.ssh`): `sandbox-exec` on macOS, bubblewrap or Landlock on Linux. Not verified, not in the
first version. Take it up before the first plugin the owner has neither written nor read.

### What the owner sees and confirms

**At add**, before anything of the plugin runs:

```
needs-you-telegram 1.0.0 — An agent's wait on the owner, as a Telegram message
  source    https://github.com/<owner>/obor-needs-you-telegram   ref main
  commit    3f9c2ab1…  2026-12-18  "<subject>"   (14 files)
  runs      bun run main.ts          at login, for as long as obor web runs
  says it needs
            programs  bun
            network   api.telegram.org
            obor      events --all   (reads every project's events: tasks, agents' questions, pane text)
  asks for  bot_token (secret), chat_id, web_url, push_after_min
obor does not sandbox plugins: this code runs as you and can read your files.
Add it? [y/N]
```

**At update**: the old and new commit, the number of commits, the changed files, and first, under `asks for
more:`, every change to `run.command`, `needs` or `settings`. Every update is confirmed. `--yes` covers an update
whose command and `needs` did not change; one that asks for more is confirmed at a terminal, whatever the flag.

### Can an agent add or change a plugin?

**No, no role, the lead included.** This is stricter than the settings file, which the lead may write
(`docs/decisions.md:45`). Reason: a plugin is code that runs as the owner outside every lane, review and guard, and
text an agent read in a repository or a web page must not be able to become installed code. An agent proposes: one
line to the owner with the `obor plugin add …` command to run. The limit is the accident guard's, stated above.

One case needs its own rule: a plugin linked from a directory inside a project's checkout. A merged task changes
what runs at the plugin's next start, with no confirmation. So `add` warns on such a link, and the owner's own
installation of needs-you-telegram links the released kit's copy (`~/.obor/kit/mods/needs-you-telegram`, which moves
only with an obor release) or a git repository, never obor-kit's working checkout.

### Event text reaches the plugin

A record's `reason`, a `question` (a pane's last lines), a task's title and a spec's `Ref:` are text written by
agents from what they read in repositories and on the web (`docs/research/first-mod-gaps.md:24`). What follows:

1. **A plugin treats it as data.** Never a command, a path, a URL or markup. The mod sends plain text, with no
   `parse_mode` and link previews off (`mods/needs-you-telegram/telegram.ts:33`, `:43`). The API's page says which
   fields are free text.
2. **It leaves the machine.** A dialog's text can hold a token an agent was about to use. `needs.network` is where
   the owner reads where every project's text can go; it is a statement, not a filter.
3. **A plugin sees every project**, a client's repository included. The add screen says so.
4. **A plugin that takes orders from outside** (an answer sent from the phone) turns that channel into a remote
   control of the agents, steered in part by text an attacker can influence. Not designed here. It needs its own
   declaration, its own confirmation, and its own advice.

## 6. How others do it

| Tool | A plugin is | Sources and pin | Who runs it | Settings | Trust, in their words | Taken |
|---|---|---|---|---|---|---|
| **gh extensions** | A repository `gh-<name>` with an executable of that name at its root, or release binaries. No manifest | `owner/repo`, a URL, or `.` (a symlink). `--pin <tag\|commit>`. `upgrade --all`, `--dry-run`. A daily notice of new versions | gh, per invocation | None | "Extensions are not verified, signed, or endorsed by GitHub." "When you install or upgrade an extension, you are trusting its publisher." | The two sources, the link, the pin, the plain sentence. Not: no manifest |
| **Claude Code plugins** | A directory with `.claude-plugin/plugin.json`; only `name` required | Marketplaces (a JSON list of sources: GitHub, git, archive, npm, a path), `--plugin-dir`. Automatic update per marketplace, off for most | Claude Code starts hooks, MCP and LSP servers, monitors | `userConfig`: typed keys, `sensitive` ones in the credential store, the rest in `settings.json`; given as `CLAUDE_PLUGIN_OPTION_<KEY>` | "A Claude Code plugin you install can execute arbitrary code on your machine with your user privileges." No new prompt at an update is documented | Typed settings with a secret type. A data directory that survives updates (`CLAUDE_PLUGIN_DATA`) apart from the code. Not: automatic update |
| **herdr plugins** | A directory with `herdr-plugin.toml`: `id`, `name`, `version`, `min_herdr_version`, `platforms`, tables of commands | `install owner/repo[/subdir]` (GitHub only, `--ref`), `link <path>` for a local one. `update` skips linked ones | herdr, one process per event, action or pane. Startup hooks are "one-shot initialization commands rather than supervised daemons" | A config directory and a state directory per plugin, as variables | "A plugin is ordinary code that runs on your machine." herdr "does not review or sandbox plugin code." A preview of source and commands at install; a manifest changed after the preview aborts | `min_*_version`, `platforms`, install and link as two sources, the preview before anything runs, the abort on a changed manifest. Not: no supervised process, which is the one thing this plugin needs |
| **hc** | No plugin command in `hc --help` today | | | | | |
| **VS Code** | A package with `package.json`; `engines.vscode` required | A signed marketplace | The extension host | `contributes.configuration`: a JSON Schema the Settings editor draws; secrets apart, in `SecretStorage` | "The extension host has the same permissions as VS Code itself." A dialog to trust the publisher at first install; the marketplace scans and signs | The settings form drawn from the manifest. Not: a range of host versions, a marketplace |
| **Raycast** | A package whose `package.json` holds the manifest | One reviewed public repository | One Node process, an isolate per extension | `preferences`: `textfield`, `password`, `checkbox`, `dropdown`, `required`, `default` | "Extensions are not further sandboxed"; every extension is open source and reviewed before merge | The `password` type, and a required setting that blocks use until it is given |

Every one of the six runs plugins with the user's full authority and says so. None sandboxes. Two add review
(Raycast, VS Code's marketplace), which needs a marketplace. Only herdr and Claude Code show the owner anything
before code runs. obor's addition is the confirmation at every update, with what the plugin newly asks for listed
first.

Sources: gh: <https://cli.github.com/manual/gh_extension>, <https://cli.github.com/manual/gh_extension_install>,
<https://docs.github.com/en/github-cli/github-cli/creating-github-cli-extensions>. Claude Code:
<https://code.claude.com/docs/en/plugins/manifest-reference>, <https://code.claude.com/docs/en/plugins/security>,
<https://code.claude.com/docs/en/plugins/loading>. herdr:
<https://raw.githubusercontent.com/herdrdev/herdr/v0.9.5/docs/next/website/src/content/docs/plugins.mdx>, and
`herdr plugin --help` on this Mac. VS Code: <https://code.visualstudio.com/api/references/extension-manifest>,
<https://code.visualstudio.com/api/references/contribution-points>,
<https://code.visualstudio.com/docs/configure/extensions/extension-runtime-security>. Raycast:
<https://developers.raycast.com/information/manifest>, <https://developers.raycast.com/information/security>.

## 7. The first version

**Whole means:** the owner adds needs-you-telegram with one command, gives its settings once, and from then on it
runs after every login, restarts after a crash and an obor update, shows its state and log, and can be updated,
switched off and removed. obor has no line that names it.

### Tasks

| # | Task | Size |
|---|---|---|
| 1 | **`internal/plugins`: the manifest and the list.** Parse and validate `obor-plugin.json` (`api` 1); the list file under a lock with a revision check; the paths under `project.StateHome`; the settings file's check against the manifest. Table tests | M |
| 2 | **`obor plugin add`, `list`, `remove`, `enable`, `disable`, `restart`, `set`.** A linked directory and a git repository (`--ref`, `--path`); the add screen; a secret read with no echo. Tests on a local git repository as the source | M |
| 3 | **The supervisor in obor web.** The lock, the list's reread, the checks before a start, the process group and built environment, the backoff, the log with rotation, `state.json`, the stop when obor web exits or follows a new binary; `obor plugin logs`. Rig: a shell script as the plugin | M to L |
| 4 | **`obor plugin update` and the pin.** The update screen with `asks for more`; the commit check before each start; the `failing` owner note | M |
| 5 | **The guard and the contract.** Deny the writing `obor plugin` verbs and writes under the plugin paths to every role. The API's page, `docs/agents/plugins.md`: the manifest, the variables, the settings file, the stop signal, and the feed records API 1 promises, with their free-text fields. `docs/design.md` and the help text (the lead's) | S, plus docs |
| 6 | **needs-you-telegram as a plugin.** The manifest; settings from `OBOR_PLUGIN_SETTINGS`; state under `OBOR_PLUGIN_DATA`; `OBOR_BIN`; its env-file parser and default paths deleted; README | S |
| 7 | **The owner's live proof.** `obor plugin add`, `set`, restart the Mac, a wait reaches the phone with no terminal open | owner |

After the owner has read this and the designer has drawn it: **8** obor web's `GET /api/plugins` and the two writes,
**9** the Settings page's plugin section.

Order: 1, then 2 and 3 side by side, then 4, 5 and 6. Task 5's page versions the feed contract, which
`BACKLOG.md:101-103` still lists as open and which was the condition for the mod leaving the kit
(`docs/decisions.md:110-112`). The backlog's note to put a store id on the feed's `joined` line "before the feed's
contract is versioned" (`BACKLOG.md:99-100`) is due with it: decide it in task 5.

### What waits, and for what

| Waits | Until |
|---|---|
| The feed on stdin with a cursor obor keeps | A second plugin is written |
| A notification channel sort | A second channel, or the phone should follow quiet hours and mute |
| Kinds in the package (`kinds`) | A kind outside the kit |
| Event commands, `obor plugin exec` | A plugin that needs one |
| A build step, release binaries | A plugin that is compiled or has dependencies to install |
| The Keychain for `secret` | The owner wants the token out of a file |
| A sandbox from `needs` | Before the first plugin the owner has not read |
| A plugin that acts (verbs, answers from outside) | Its own advice |
| A registry, search, update notices | Other users |
| Per-project plugins, a project asking for one | A request |
| Windows | The Windows port (`docs/plan/windows-backlog.md` gets the line) |

## Owner decisions

| # | Decision | Recommendation | Change later |
|---|---|---|---|
| 1 | **The word**: `obor plugin`, or `obor mod` (the docs' word today, `docs/agents/integrations.md:131`) | `plugin`: the owner's word, and the package kinds join later. "Mod" stops being used | Easy before a release, hard after a third party writes one |
| 2 | **Who runs plugins** | obor web | Easy: the supervisor moves to its own job with no format change |
| 3 | **Who may add or update**: the owner in a terminal only; no agent, the lead included; not obor web | Yes | Easy to loosen, hard to tighten |
| 4 | **Sources and updates**: a linked directory and a pinned git repository; no automatic update, no build step | Yes | Easy: more sources are additions |
| 5 | **Secrets** in a 0600 file per plugin for the first version | Yes, the Keychain later | Easy: the `secret` type stays |
| 6 | **The promise**: API 1 is the manifest, the variables and the feed records its page names. A break raises `api`, is said in the UPGRADE guide, and old plugins are refused with one line. Nothing else is promised | Yes, and keep the page's list of records short | **Hard once a third party depends on it.** The one decision here to make slowly |
| 7 | **No sandbox in the first version**: `needs` is shown, not enforced | Accept while every plugin is the owner's own | Medium: `needs` is already in the manifest for a sandbox to read |
| 8 | **Machine-wide only**; a project's config never installs or enables a plugin | Yes | Easy to add a project's request; the "never installs" half should stay |
| 9 | **Where needs-you-telegram lives**: in `mods/` and linked from the released kit for the proof, or its own repository first | In `mods/` for the proof; its own repository after task 5, as decided on 12-09 | Easy |

## Concerns

- **The tailnet `obor web --listen` is started by hand too** and has been down since the same restart
  (`BACKLOG.md:36-37`, `:47`). It is not a plugin. A machine setting for obor web's address
  (`docs/ui/settings-page.md:147`) fixes it, and would let obor give a plugin the address in place of the `web_url`
  setting (gap 4, `docs/research/first-mod-gaps.md:22`). Without it, the phone gets a push whose link does not open.
- **"Plugin" already has four meanings in obor**: the kit as a Claude Code plugin (`OBOR_PLUGIN_ROOT`), plugin kinds
  (`internal/agents/plugin`, `agents.kinds.<name>.plugin`), the OpenCode and pi plugin files, and obor's herdr
  plugin. Decision 1 adds a fifth. The API's page should say which one it means in its first line.
- **The phone ignores Settings.** Quiet hours, mute and kinds apply to desktop notes; the mod decides from the raw
  feed. Owner's call whether that is wanted; the notification channel sort is the fix.
- **`AGENTS.md:33-34` says "No python, node or bun in shipped code"**, and the mod in the kit needs Bun. As a plugin
  it declares it (`needs.programs`); in its own repository the rule is true again without a footnote.

## Not verified

- That a child of obor web adds no Login Items row or banner, and that macOS names obor in a permission dialog a
  plugin causes: read from the two macOS research notes, not probed (the standing rule is no launchd probes).
- `sandbox-exec`, bubblewrap or Landlock as a sandbox for a plugin that must run `obor events`: not tried.
- How often obor web crashes or fails to bind in practice: not measured. It decides how much the coupling in
  decision 2 costs.
- gh: what `upgrade` does to a pinned extension is not on the pages read. herdr: the page read documents no enable
  or disable command; `herdr plugin --help` on this Mac lists both. Claude Code: the settings reference and the
  marketplace reference were not read. VS Code: the contribution-points page was read in part.
- The task sizes are judgment. No task was costed against the code beyond the files cited.
