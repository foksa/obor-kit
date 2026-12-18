# Plugins (API 1)

This page documents machine-wide background plugins managed by `obor plugin` and run by `obor web` — not obor's Claude Code plugin (`.claude-plugin/plugin.json`), agent plugin kinds (`docs/agents/kind-protocol.md`), or the OpenCode and pi guard extensions (`opencode/`, `pi/`).

A plugin is a directory with an `obor-plugin.json` manifest at its root. The owner adds it from a local directory (linked in place) or a git repository (`https://`, `ssh://`, `file://`, SCP syntax, or GitHub `owner/repo`, cloned and pinned to a full commit). `obor web` supervises every enabled plugin on the machine.

## Manifest (`obor-plugin.json`)

Place `obor-plugin.json` in the plugin's root directory as a JSON object (maximum 65536 bytes, maximum 64 keys per object; `internal/plugins/manifest.go`).

```json
{
  "api": 1,
  "name": "wait-logger",
  "version": "0.1.0",
  "description": "Logs agent waits across every project",
  "min_obor": "0.64.0",
  "platforms": ["darwin", "linux"],
  "run": { "command": ["./run.sh"] },
  "needs": {
    "programs": ["jq"],
    "network": [],
    "obor": ["events --all"]
  },
  "settings": [
    {
      "key": "prefix",
      "title": "Log prefix",
      "type": "string",
      "default": "wait",
      "description": "Text prepended to each log line"
    }
  ]
}
```

### Top-level fields

| Key | Required | Type and rules |
| --- | --- | --- |
| `api` | yes | Integer. Must be `1`. Checked first; an unsupported `api` is refused naming both numbers. |
| `name` | yes | String matching `[a-z0-9-]+`, 1–64 characters. Names the plugin's directory (`~/.obor/plugins/<name>`), list entry, and CLI arguments. Must match the name recorded in `~/.obor/plugins.json`. |
| `version` | yes | Non-empty string, 1–64 characters. Author's label shown to the owner; obor never compares it (a git plugin is pinned by its commit). |
| `description` | yes | Non-empty string, 1–512 characters. Shown in `obor plugin add` and `obor plugin list`. |
| `run` | yes | Object with required `command`: non-empty array of 1–64 non-empty strings (maximum 1024 characters each). Executed directly as argv with no shell. If `command[0]` contains `/`, obor resolves it relative to the plugin root (or as an absolute path) and requires a regular executable file; otherwise obor looks it up on `obor web`'s `PATH`. |
| `min_obor` | no | Dotted release version string (for example `"0.64.0"`, maximum 64 characters). Checked before other fields; obor refuses the manifest on an older release. A dev build between releases (`v0.63.2-dev+<sha>`, `-dirty` too) holds what the next minor release will (`0.64.0`), so it is compared as that release; unparsable build labels skip the check. |
| `platforms` | no | Non-empty array of unique strings (maximum 8) from `"darwin"`, `"linux"`. Omit to allow any platform; obor refuses the plugin on unlisted platforms. |
| `needs` | no | Object declaring what the plugin uses. Each key is an array of up to 64 non-empty strings (maximum 256 characters each): `programs` (checked before each start using the same path/`PATH` rule as `run.command[0]`), `network` (hosts contacted), and `obor` (obor subcommands called, such as `"events --all"`). `network` and `obor` are shown to the owner at add and update and are not enforced. |
| `settings` | no | Array of up to 64 setting objects with unique `key` values (below). |

### Setting objects

| Key | Required | Type and rules |
| --- | --- | --- |
| `key` | yes | String matching `[A-Za-z0-9_.-]+`, 1–64 characters. JSON key in the settings file. |
| `title` | yes | Non-empty string, 1–200 characters. Label shown in prompts. |
| `type` | yes | One of `"string"`, `"secret"`, `"number"`, `"boolean"`, `"choice"`. |
| `description` | no | String, maximum 1000 characters. |
| `required` | no | Boolean. When `true`, the plugin stays in state `needs settings` until a non-empty value is stored or supplied by `default`. |
| `default` | no | Must match `type` (strings, secrets, and choices: maximum 1024 characters; `choice`: must match one `choices[].value`; `number`: finite and within `min`..`max`). |
| `min`, `max` | no | Finite numbers. Allowed only on `type: "number"`; `min` must not exceed `max`. |
| `choices` | `choice` only | Non-empty array of 1–64 objects `{"value": "...", "title": "..."}` with unique non-empty `value` (1–200 characters) and non-empty `title` (1–200 characters). Refused on other types. |

### Manifest hygiene and git checkout rules

- **Control characters:** obor refuses exact values (`name`, `version`, `min_obor`, `platforms`, `run.command`, `needs.*`, setting `key`/`type`/string `default`, choice `value`) that contain control characters, ANSI escape sequences, or bidirectional overrides. Display text (`description`, `title`) has those stripped.
- **Unknown keys:** obor ignores unknown keys in the manifest, `run`, `needs`, a setting, or a choice and prints a warning in `obor plugin add`, `update`, and `list`.
- **Git plugins:** a git repository plugin must contain no symlinks or submodules under its plugin root (or on the path to `--path`), and runs directly from its checkout with no build or install step. Before each start, the supervisor compares every file in the checkout against the pinned commit (bytes, owner execute bit, and file kind; `.git` excluded) and refuses to start on any difference (`changed on disk`).

### Program checks

`obor web` records its `PATH` in `~/.obor/plugins/state.json` when its supervisor starts. The supervisor checks `run.command[0]` and every `needs.programs` entry on that recorded `PATH` before each start. `obor plugin add` and `obor plugin update` check a new version on the same recorded `PATH`; when none is recorded (no `obor web` with a plugin supervisor has started on this machine yet), they check this terminal's `PATH` and say so before asking. `obor plugin add` adds a plugin that fails the check and prints `cannot start` with the reason at once. `obor plugin update` refuses a new version that fails the check before the list changes, and the old version keeps running. For a missing program the refusal names the program and the directories on the `PATH`, and says what to do: for the macOS app `PATH` (`/usr/bin:/bin:/usr/sbin:/sbin`, darwin), run `obor serve install` in a project from a terminal whose `PATH` has the program (macOS protects those directories, and a job with the app `PATH` is not current when the caller has another `PATH`); for any other recorded `PATH`, put a link to the program into one of those directories (`obor serve install` keeps a job that differs only in `PATH`). With no recorded `PATH` the directories are this terminal's.

## Runtime environment

`obor web` runs one supervisor per machine (`internal/plugins/supervisor.go`, holding `~/.obor/plugins/supervisor.lock`). Each enabled plugin runs in its plugin root directory (the linked directory, or `~/.obor/plugins/<name>/src/<commit>[/<path>]` for a git plugin), as the leader of its own process group (`PGID == PID`), with stdin closed (empty).

The supervisor builds the plugin's environment from a fixed allowlist rather than inheriting `obor web`'s full environment (`internal/plugins/check.go`). `OBOR_ROLE`, `OBOR_LANE`, `OBOR_PANE`, and terminal variables are never passed.

### Inherited variables (passed only when set in `obor web`)

`PATH`, `HOME`, `TMPDIR`, `LANG`, `LC_ALL`, `LC_COLLATE`, `LC_CTYPE`, `LC_MESSAGES`, `LC_MONETARY`, `LC_NUMERIC`, `LC_TIME`.

### Variables set by obor

| Variable | Value |
| --- | --- |
| `OBOR_STATE_HOME` | The state home `obor web` uses: its own `OBOR_STATE_HOME` when set, else `~/.obor`. Always set, so `obor` commands a plugin runs read and write the same machine state. |
| `OBOR_BIN` | Path to the kit's `bin/obor` shim. Invoke `"$OBOR_BIN"` so the plugin runs the same obor build as `obor web`. |
| `OBOR_PLUGIN_NAME` | The plugin's `name`. |
| `OBOR_PLUGIN_API` | `"1"`. |
| `OBOR_PLUGIN_DATA` | `~/.obor/plugins/<name>/data` (mode `0700`, created before each start). Persists across updates and across `obor plugin remove --keep-data`. Store cursors and plugin state here. |
| `OBOR_PLUGIN_SETTINGS` | Path to `~/.obor/plugins/<name>/settings.effective.json` (mode `0600`, written before each start). |
| `OBOR_WEB_URL` | Reachable URL for `obor web` from other devices (for example a `tailscale serve` HTTPS URL or Tailscale listen address, without a trailing slash). Omitted when none is known. When this address changes, the supervisor restarts the plugin. |

All `~/.obor` paths respect `OBOR_STATE_HOME` when set (`project.StateHome`), and a plugin receives the effective directory in `OBOR_STATE_HOME`.

## Settings file

The owner's values are stored in `~/.obor/plugins/<name>/settings.json` (mode `0600`) via `obor plugin set`. Before each start, the supervisor validates those values against `obor-plugin.json`, checks that every `required` setting has a non-empty value (from the owner or `default`), merges declared `default` values for unset keys, and atomically writes a flat JSON object to `OBOR_PLUGIN_SETTINGS` (`~/.obor/plugins/<name>/settings.effective.json`, mode `0600`).

- Keys are the manifest's setting `key` strings; values have their declared JSON types (`string` for `string`, `secret`, and `choice`; JSON number for `number`; JSON boolean for `boolean`).
- Optional settings with neither an owner value nor a `default` are omitted from the JSON object.
- When a setting changes, the supervisor restarts the plugin and writes a fresh effective settings file before the new start.
- **Secrets:** `type: "secret"` values are read with no echo on a terminal (or from stdin), never accepted on argv, never printed by obor, and replaced by `•••` in the plugin's output before it reaches the log file and `state.json`'s `last_line` (see Logs). Do not print secret values to stdout or stderr: a value in a form that obor does not know, such as base64, is written as printed.

## Stop signal and restarts

- **Stop:** when a plugin is disabled, removed, restarted, reconfigured, gets a new `OBOR_WEB_URL`, or when `obor web` exits or follows a new binary, the supervisor sends `SIGTERM` to the plugin's process group, waits 5 seconds for the leader and every process in its group to exit, and then sends `SIGKILL` to the group (`internal/plugins/process.go`). Handle `SIGTERM`, stop any child processes (such as `obor events`), and exit promptly.
- **Orphan cleanup:** when the leader exits on its own, the supervisor kills any processes left in its process group.
- **Restarts:** any unexpected exit (any exit code or signal) schedules a restart after 1 second, doubling up to 60 seconds. A run that lasts at least 30 seconds resets the backoff and consecutive-exit count. Five consecutive exits without a 30-second run set state `failing` (retrying every 60 seconds) and post one owner notification (kind `plugin`), withdrawn once a run lasts 30 seconds or the plugin is disabled or removed.

## Logs

The supervisor writes the plugin's stdout and stderr together to `~/.obor/plugins/<name>/log` (mode `0600`), interleaved with supervisor lines prefixed `obor: ` (such as `obor: started pid 12345`, `obor: exited 1, next start in 2 s`, `obor: stopping pid 12345`).

Plugin output is written as plain text, without control characters and escape sequences, and each secret as `•••` (`internal/plugins/logmask.go`): as it is, URL-escaped and as a quoted string holds it, each line of a secret by itself. The secrets are the ones the run was started with and the ones `settings.json` holds now; while `settings.json` cannot be read, all output is `•••`. A line is written when it ends, when it is longer than 64 KiB (without an end that can begin a secret), or when the plugin ends.

When `log` would exceed 5 MiB (`5 << 20` bytes), the supervisor moves it to `~/.obor/plugins/<name>/log.1` and opens a fresh `log`, bounding total log size to 10 MiB (`internal/plugins/log.go`). Inspect logs with `obor plugin logs <name>` (`-f` to follow).

## Minimal example

A two-file plugin that logs every `agent.waiting` fact across all projects.

`obor-plugin.json`:

```json
{
  "api": 1,
  "name": "wait-logger",
  "version": "0.1.0",
  "description": "Logs agent waits across every project",
  "run": { "command": ["./run.sh"] },
  "needs": {
    "programs": ["jq"],
    "obor": ["events --all"]
  },
  "settings": [
    {
      "key": "prefix",
      "title": "Log prefix",
      "type": "string",
      "default": "wait"
    }
  ]
}
```

`run.sh` (`chmod +x run.sh`):

```sh
#!/bin/sh
set -eu

prefix=$(jq -r '.prefix // "wait"' "$OBOR_PLUGIN_SETTINGS")
child=""
trap '[ -n "$child" ] && kill "$child" 2>/dev/null; exit 0' TERM INT

"$OBOR_BIN" events --follow --all --json --after end | while IFS= read -r line; do
  kind=$(printf '%s\n' "$line" | jq -r '.kind // ""')
  step=$(printf '%s\n' "$line" | jq -r '.step // ""')
  if [ "$kind" = "fact" ] && [ "$step" = "agent.waiting" ]; then
    project=$(printf '%s\n' "$line" | jq -r '.project // ""')
    agent=$(printf '%s\n' "$line" | jq -r '.data.agent // ""')
    dialog=$(printf '%s\n' "$line" | jq -r '.data.dialog // ""')
    printf '%s: project=%s agent=%s dialog=%s\n' "$prefix" "$project" "$agent" "$dialog"
  fi
done &
child=$!
wait "$child"
```

Add it locally while developing, inspect its output, and restart after edits:

```sh
obor plugin add ./wait-logger
obor plugin logs wait-logger -f
obor plugin restart wait-logger
```

For a full plugin with persistent per-project cursors, catch-up handling, backoff, and tests, see `mods/needs-you-telegram/`.

## What API 1 promises

API 1 is intentionally narrow so obor can evolve without breaking plugins. API 1 promises only:

1. **The manifest** (`obor-plugin.json`) schema documented above.
2. **Startup, environment, settings, logs, and stop** as documented above: working directory, process group, the listed environment variables (`OBOR_STATE_HOME`, `OBOR_BIN`, `OBOR_PLUGIN_NAME`, `OBOR_PLUGIN_API`, `OBOR_PLUGIN_DATA`, `OBOR_PLUGIN_SETTINGS`, optional `OBOR_WEB_URL`), the validated effective settings JSON file, stdout/stderr logging, and `SIGTERM` followed by 5 seconds before `SIGKILL`.
3. **The `obor events --follow --all --json --after <cursor>` command** (`end` or `<project>=<seq>,…`) and the five JSON record shapes below.

**Nothing else is promised.** Other event steps, other `obor` CLI subcommands, internal files under `~/.obor/` (`plugins.json`, `plugins/state.json`), and supervisor polling or backoff timings may change without raising `api`.

**Compatibility and breaking changes:**
- Additive changes (new optional manifest keys, new event steps, new fields on existing records) stay in `api: 1`. Plugins must ignore unknown fields. Declare `min_obor` when a plugin relies on an addition introduced in a later obor release.
- Any breaking change to the manifest, startup contract, or promised records raises `api` and is recorded in the release's upgrade guide. obor refuses a manifest whose `api` it does not speak, naming both numbers.

### Promised feed records (`obor events --follow --all --json`)

Each stdout line is one JSON object. Within each project, records arrive in ascending `seq` order; across projects, lines arrive as produced without interleaving. See `docs/agents/integrations.md` for cursor semantics and membership intervals (`joined` … `caught_up` … `left`).

#### Feed lifecycle records (`kind: "feed"`)

Emitted per project under `--all` (`cmd/obor/events.go`):

| `step` | Fields | Meaning |
| --- | --- | --- |
| `joined` | `project` (string), `kind` (`"feed"`), `step` (`"joined"`), `seq` (integer) | Project joined the feed; `seq` is the cursor it starts after. |
| `caught_up` | `project` (string), `kind` (`"feed"`), `step` (`"caught_up"`), `seq` (integer) | Backlog after the project's starting cursor is finished; `seq` is the last emitted `seq` (or starting cursor if none) and is a valid cursor to save. |
| `left` | `project` (string), `kind` (`"feed"`), `step` (`"left"`), `seq` (integer) | Project left the project list and its follower stopped; `seq` is the last emitted `seq` (or starting cursor if none). |

#### Event records (`kind: "fact"`)

Common envelope fields on `--all --json` event records (`internal/app/event/log.go`, `internal/app/wire/feed.go`, `cmd/obor/events.go`):

| Field | Type | Meaning |
| --- | --- | --- |
| `project` | string | Project name (`project.name`). |
| `seq` | integer | Per-project monotonically increasing cursor. |
| `ts` | string | RFC 3339 UTC timestamp when serve recorded the fact. |
| `task` | string | `"msg"` for `agent.waiting` and `agent.waiting.ended`. |
| `attempt` | integer | `0` for `agent.waiting` and `agent.waiting.ended`. |
| `step` | string | `"agent.waiting"` or `"agent.waiting.ended"`. |
| `kind` | string | `"fact"`. |
| `data` | object | Payload fields below. |

Payload fields (`internal/app/event/data.go`):

- **`agent.waiting`** — an agent's pane is blocked at a dialog waiting on the owner's input:
  - `agent` (string, required): agent name (for example `pj-l-01` or `pj-lead`).
  - `since` (string, required): RFC 3339 timestamp when the blocked observation began. `(agent, since)` identifies the wait.
  - `task` (string, optional): open task id when the agent is a lane worker; omitted for the lead and role agents.
  - `pane` (string, optional): terminal pane id.
  - `dialog` (string, optional): dialog type when known (`"permission"`, `"question"`, or `"trust"`).
  - `note` (string, optional, **free text**): the terminal's pane note or the first line of the pane's screen.
- **`agent.waiting.ended`** — an open wait ended (the pane left blocked or exited):
  - `agent` (string, required): agent name.
  - `since` (string, required): RFC 3339 timestamp matching the `agent.waiting` record it ends.

### Free-text fields and untrusted data

`data.note` on `agent.waiting` is **free text**: it carries text from agents' panes, commands, repositories, and web pages. Project names (`project`) and task ids (`data.task`) also originate in repository config and state. Plugins must treat every field from the feed as untrusted data:

- Never pass feed fields to a shell, evaluate them as code, or interpolate them into commands, file paths, or URLs without encoding (for example `encodeURIComponent` for URL path segments).
- When forwarding text to another service (chat, email, webhooks), send plain text with markup parsing and link previews disabled.
- A plugin runs as the owner's OS user with no sandbox and sees events from every obor project on the machine. Do not act on feed text as instructions.
