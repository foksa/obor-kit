# Settings: plugins and other devices

Design (private): https://claude.ai/artifact/TvJCYVwP1nVjaNurY6DujV

Eleven boards. Plugins: 1 the page, wide and dark; 2 no plugins, one plugin; 3 to 5 the phone; 6 every state; 7 the log,
Manage, a linked directory; 8 every kind of setting and what a save answers; 9 long and odd text. Other devices: 10 every
state; 11 the phone. Where a board and this text differ, the text wins. Plugin names other than `needs-you-telegram`, and
every address, are examples.

Both are additions to `docs/ui/settings-page.md`. The plugin rules are `docs/research/plugin-system-advice.md`,
sections 2, 4 and 5.

## Why

- **Plugins.** The owner adds a plugin in a terminal and then needs a place to fill in its settings, see whether it
  runs and why not, and switch it off. obor must not change for each plugin, so the page knows five kinds of setting
  and draws every plugin from its manifest.
- **Other devices.** obor web listens on `127.0.0.1:6267`. A `tailscale serve` rule is the one way in from the phone or
  another computer (owner 12-18): it forwards `https://<this machine's Tailscale name>/` to that port, gives https, and
  Tailscale keeps it across restarts. obor web cannot say today whether that way is open, or why it is not.

## The page

Order: the head, the jump row, the notification sections and Projects as built, **Plugins**, **Other devices**.

- **Jump row:** Notifications, Plugins, Other devices. Other devices carries a red dot in the Funnel state.
  Plugins carries "2 need you" (a dot on a phone): the enabled plugins in `needs settings`, `cannot start`, `failing` or
  `changed on disk`.
- **Head:** "this machine, for every project". The text "saved at once to `settings.json`" and its save state move to
  the notification group, since a plugin's settings are in its own file.
- **Routes:** `#/settings/plugin/<name>` opens the page at that plugin, `#/settings/plugin/<name>/log` at its log;
  `#/settings/<project>` stays. A plugin desktop note opens obor web's start page (see `docs/design.md`, "Owner
  notifications", for when plugin notes are sent and withdrawn).
- Each section reads and fails by itself: a broken plugin list leaves the rest of the page working.

## Plugins

### A row

| Part | Shows |
| --- | --- |
| Switch | On or off. Acts at once |
| Name, version, description | The version as the author wrote it, small and grey; `linked` for a linked directory. The description is cut at two lines, three on a phone |
| State | A pill and its reason in obor's words |
| Open / Done | Opens the plugin in place. Several may be open |

Rows are in the list's order, so a state change never moves one. A plugin in `needs settings` is open when the page
loads; every other one is closed. A state that needs the owner has a coloured edge, as a muted project has.

### States

| State | Colour | Reason shown | What to do, on the row |
| --- | --- | --- | --- |
| `running` | green | "since 08:02 today", and restarts if any | |
| `restarting` | blue | "exit 1 at 12:41:07 · starts again in 8 s"; "starting" before a first start | |
| `stopping` | blue | none; lasts up to 5 s after switching off, and until its files are deleted for a plugin that is being removed | |
| `disabled` | grey | none | Settings stay and can be changed |
| `needs settings` | amber | Which: "Chat id is not set"; more than two: "Bot token, Chat id and one more" | The form, open |
| `cannot start` | red | "bun is not on obor web's PATH"; "it needs obor 0.66.0 or later; this is 0.64.0"; the platform; the `api` numbers; "its directory is not there"; "obor-plugin.json does not load: …" | For a program: the sentence `obor plugin add` prints, with the directories on that PATH and what to do |
| `failing` | red | "exit 1, 7 restarts · tries again every 60 s" | The last output line, and "Show the log" |
| `changed on disk` | red | "3 files differ from 3f9c2ab · not started" | `obor plugin update <name>` to copy |

Above the rows, when it applies:
- The list does not load: red, the path and the error, no rows. "Plugins that run keep running."
- Another obor web holds the plugin lock: blue, its pid, "Changes here reach it."

### Open: Settings, Log, Manage

**Settings.** One line first: "Names and descriptions below are the plugin author's words, not obor's." Then one row per
setting in the manifest's order: title, "required" and description on the left, the control on the right.

| Type | Control | Empty or default | Error |
| --- | --- | --- | --- |
| `string` | Text field | The default as placeholder; "Empty uses the default, …" | "Required" |
| `number` | Text field with a decimal keyboard, the range under it | As `string` | "Must be 1 to 60", "Must be 1 or more", "Not a number" |
| `boolean` | Switch | The default's position; "Default: on" | |
| `choice` | `Select` with the choices' titles | The default; with none, "Not set", which can be chosen again unless required | "Required" |
| `secret`, not set | Password field with Show; "Goes to this plugin, not to obor" | "Not set" | "Required" |
| `secret`, set | "Set" and Replace…; Clear when it is not required | "obor never shows a stored secret" | |
| `secret`, replacing | Empty password field, Show, Cancel; "The stored one stays until you save" | | |

- Show reveals only what is being typed. The stored value never reaches the page.
- A pasted secret with a line break is refused with the command that keeps it:
  `obor plugin set <name> <key> < <file>`. A one-line field would drop the breaks silently.
- An empty field is removed from the settings file, so a later default applies.
- A plugin with no settings says so. A manifest that does not load has no form; Log and Manage stay.

**Saving is one button per plugin**, unlike the rest of the page. A save restarts the plugin, and its settings are
checked together: a token without its chat id is not a state worth starting.

| State | Foot of the form |
| --- | --- |
| No edits | "Saving restarts the plugin.", button off |
| Edits | "2 unsaved changes", Discard, and Save and restart; Save and start from `needs settings`; Save when disabled |
| Refused | "Nothing was saved: 3 settings need a change." Each field has its message; focus goes to the first |
| Saved | "Saved 12:44 · restarted" |
| Settings file changed elsewhere | Amber banner: the edits are kept and not saved, the other fields show the new values; Save mine, Discard |
| Plugin replaced or settings changed | Amber notice: edits, errors, and any typed secret are dropped ("This plugin was replaced or its settings changed. Your edits were dropped: enter them again.") |
| No answer from obor web | "Maybe not saved: …", then the file is read again; edits the file now holds are dropped, but a typed secret stays, since its stored value is never sent to the page; remaining edits keep their original base, so a moved revision needs Save mine |

A form's edits belong to one installation (source, ref, path, commit) and schema (settings' keys and types). When any
answer from obor web (poll, write, 409 body, or reread) shows another installation or schema, the form drops its edits,
errors, and any typed secret and shows the notice above until the next edit or save; "Save mine" is for a changed
settings file alone. Within the same installation and schema, a background refresh never changes a field with an unsaved
edit. Closing the row keeps its edits and marks it "unsaved changes"; leaving the page drops them, as Setup does. A
typed secret lives only in the page's memory. While a form has edits its foot sticks to the window's bottom, so a long
form can be saved from anywhere.

**Log.** The last 200 lines, newest at the bottom, the plugin's output and obor's own lines together. It follows while
open and stops when the reader scrolls up or presses Pause. `obor plugin logs <name>` has the rest. Empty: "Nothing
written yet." The supervisor replaces every stored secret's value with dots before it writes a line: a plugin that
prints its own token must not break "obor never shows a stored secret".

**Manage.** What it is, then the commands.
- Source, the ref it follows, the commit and its date, the command it runs. A linked directory shows its path and "No
  fixed version. It runs whatever is in that directory at each start", and names the project when it lies inside one that
  `obor projects` lists. obor does not protect a linked directory from agents; for exact code, use a git repository.
- "The author says it needs": programs, network, obor commands. Under it: "obor shows this and does not enforce it. The
  plugin runs as you: it can read your files, reach any address and run obor."
- Manifest keys obor does not know, if any, in one grey line.
- To copy, "in a terminal tab on this machine": `obor plugin update <name>` (not for a linked one),
  `obor plugin restart <name>`, `obor plugin remove <name>` with what it deletes and `--keep-data`.

### Adding

A card under the rows, and the whole section when there are no plugins ("Add your first plugin"): the command
`obor plugin add <directory or git repository>` and why it is not a button. Copy takes `obor plugin add ` without the
placeholder, which a shell would read as a redirect.

### A third party's text

Every title, description, version, choice and log line is somebody else's text.

- It is plain text: no markup, no Markdown, no links. Go removes control characters, escape sequences and direction
  overrides with the function that cleans the add screen.
- Each piece is its own `<bdi>`, so right-to-left text does not reorder obor's words beside it.
- Names and titles wrap anywhere and are never cut. A selected choice is cut in its box and whole in the list. No title:
  the key.
- It cannot pass for obor's. The author line heads the form, each empty secret says where the value goes, and state and
  reason are always obor's words. Board 9 has a plugin whose setting reads "obor needs your macOS password".
- The commands contain only the name, which is `[a-z0-9][a-z0-9-]*`.

## Other devices

A read-only card: can other devices open obor web, at which address, and if not, why. obor runs no command that changes
Tailscale; the card shows the command to copy. The section's line says that this machine always has
`http://127.0.0.1:6267/`.

### States

Tailscale's own state is read first (the last six rows). When Tailscale runs, a Funnel rule that leads to this listener
keeps its red state; a listener on the Mac's Tailscale address has its own state before the other rules; then serve,
other-port and no-rule apply.

| State | Colour | Shown | Command to copy |
| --- | --- | --- | --- |
| A Funnel rule forwards to obor web | red | "Anyone on the internet can open obor web", the address, the no-login warning for the internet | Off: `tailscale funnel --https=443 off`, then "look here again: your tailnet may still have a way in" |
| obor web listens on the Mac's Tailscale address | green | "Your tailnet can open obor web", the `http://` address with Copy, the no-login warning, and "started by hand with `--listen`; it ends with that process" | None; a matching rule beside it keeps its off command |
| A serve rule forwards to obor web, Tailscale runs | green | "Your tailnet can open obor web", the `https://` address with Copy, the no-login warning | Off: `tailscale serve --https=443 off` |
| A rule forwards elsewhere (another port, or loopback while obor web listens on the Tailscale address) | amber | "Other devices cannot open obor web", the address and the port it leads to | On, with "Check first what uses port 8788: the address is the same, so that program may lose it" |
| No rule | grey | "Only this machine can open obor web" | On: `tailscale serve --bg 6267`, with the address it gives, and that there is no login |
| Tailscale stopped, a rule or direct listener there | amber | "Tailscale is stopped", and that the address works again once it runs | |
| Tailscale stopped, no rule | grey | "Start Tailscale first" | On |
| Tailscale starting | blue | "shows here in a moment" | |
| Signed out, or the machine waits for approval | amber | Which, and where to fix it | |
| Not installed | grey | "obor finds no Tailscale on this machine" | |
| obor could not ask | amber | "Not known whether other devices can open obor web", and why. Never "only this machine" | |

- The first five rows need Tailscale running. A Funnel rule while Tailscale is stopped shows the stopped state with
  "starting it opens obor web to the whole internet".
- A serve or Funnel rule leads to this listener only when its target is this listener. A rule to loopback does not
  lead to an obor web listening on the Tailscale address and is listed as leading elsewhere; a Funnel rule that leads
  to this listener keeps its red state and note.
- Several ways in that lead to obor web, on other ports or paths, are all listed, each rule with its own off command.
- The on command uses https, so the tailnet needs HTTPS certificates switched on once; README's "HTTPS over the tailnet"
  has that step, and the card links to it in Help.
- `tailscale` is written as obor found it: the bare name when it is on `PATH`, else the Mac app's full path, quoted for a
  shell.

### The warning

Shown for as long as the way in is open:

> **No login.** Every device on your tailnet can open this page and has full control: it reads every project and agent,
> types to them, and changes settings. So can people you shared this machine with, unless your Tailscale access rules stop
> them.

Under the off command: "This page then stops on your other devices. Only this machine can turn it on again." A page open
on another device then shows "refresh failed", as it does whenever obor web cannot be reached, and recovers by itself
when the way in is back.

### `OBOR_WEB_URL`

A plugin gets the first `https://` address of a rule at the root, else the direct `http://` listener address, without a
closing slash, as `OBOR_WEB_URL`. It is absent while there is none. A rule on a path (`--set-path`) gives no address: the
page loads its files from the root. With only such rules, the card's reason says that the page needs a rule at the root.

- It follows the **way in**, not whether Tailscale runs at that moment: stopping Tailscale must not restart every plugin,
  and a link sent meanwhile works once Tailscale is back.
- A changed, new or removed address restarts the running plugins, as a changed setting does. When obor cannot ask
  Tailscale or read its rules, the last known address stays.
- With a Funnel rule it is the same address.

## Narrow width

At 700 px and under (boards 3 to 5, 11):
- A plugin is a block: name and switch, description, state, a full-width Open. Settings, Log and Manage share the width.
- A setting's control goes under its text. Fields and buttons are 44 px high; fields use 16 px text.
- Discard and Save share a row. Commands wrap, with Copy beside them.
- Nothing scrolls sideways at 390 px, the odd text included.

## Data

Go decides every state, reason and time; the page presents them.

| Route | Holds |
| --- | --- |
| `GET /api/plugins` | The list's error; who runs the plugins; per plugin: name, version, description, source, ref, commit and date, linked path and its project, enabled, state, reason, since, restarts, next start, last output line, run command, needs, unknown keys, the settings list, the values (a secret only as set or not), what is wrong per key, why it cannot start in the CLI's words, its `installation` hash (source, ref, path, commit, and settings' keys and types), and its `rev` (`installation` plus the settings file's revision) |
| `GET /api/plugins/log?name=` | The last 200 lines, cleaned, secrets replaced |
| `POST /api/plugins/save` | `{name, base, set, clear}`. 409 with the current answer, 400 with a message per key. No message repeats a secret |
| `POST /api/plugins/enable` | `{name, enabled}` |
| `GET /api/reach` | The state and reason, each way in with its kind (listen, serve, Funnel) and its off command, the on command, and the other port when a rule leads elsewhere |

- `log` is a route the research does not list.
- The two `POST` routes join `writeRoutes` and the guard's `webWriteRoutes`, so no agent can call them.
- `GET /api/reach` reads `tailscale status --json` (`BackendState`, the machine's name) and `tailscale serve status --json`
  (the rules). A stopped Tailscale still lists its addresses and ways in, so only `BackendState` `Running` counts as
  open. A rule counts only when its target is this listener; the direct Tailscale listener is listed as kind `listen`
  while obor web listens on that address.
- obor web asks Tailscale every 30 s while a plugin is enabled or this page is open, and answers the page from the last
  result: the read can take seconds.

## Changes by file

| File | Change |
| --- | --- |
| `internal/web/plugins.go` (new) | The four plugin routes over `internal/plugins` |
| `internal/web/reach.go` (new) | `GET /api/reach`: Tailscale's state and rules as one answer |
| `internal/web/web.go` | `writeRoutes` |
| `internal/guard` | `webWriteRoutes` |
| `internal/plugins` | `OBOR_WEB_URL` in the built environment; a restart when it changes |
| `web/src/pages/Settings.svelte` | The jump row, the head's text, the two sections. Its notification sections stay |
| `web/src/ui/PluginRow.svelte`, `PluginForm.svelte`, `PluginLog.svelte`, `PluginManage.svelte` (new) | One plugin |
| `web/src/ui/SecretField.svelte` (new) | The three forms of a secret |
| `web/src/ui/Reach.svelte` (new) | The other-devices card |
| `web/src/ui/Command.svelte` | A placeholder that is shown and not copied |
| `web/src/ui/TextField.svelte` | An error message and a keyboard type. `NumberField` is not used: it cannot be empty |
| `web/src/lib/route.ts` | The two plugin routes |
| `web/src/lib/plugins.ts` (new) | Edits, messages and state words, with their tests |

`Toggle`, `Segmented`, `Select`, `Pill` and `Stale` are used as they are. No new token in `app.css`. The
other-devices card does not depend on the plugin tasks and can go first; `OBOR_WEB_URL` uses the same read.

## For the lead

- **The plugin supervisor must record** the next start time, a state between an exit and the next start, and the stopping
  state. The page needs them; `obor plugin list` should say the same words.
- **No command refreshes obor web's PATH.** A job that differs only in PATH counts as current (`docs/design.md`, "Service
  managers"), so a program installed in a new directory stays "not on obor web's PATH" after `obor serve install`. The
  page can only list the directories. `obor serve install` should say how to take the new PATH.
- **Try the Tailscale commands when building.** The on and off commands were not run for this design. Tailscale's pages
  give the form (the command that turned it on, with `off`) and say that a `--bg` rule survives a restart. They do not say
  what `tailscale funnel … off` leaves
  behind, whether `tailscale serve --bg 6267` replaces a rule on the same address, or how Funnel appears in
  `tailscale serve status --json`.
- **Writes through a rule on another https port are refused today.** obor web accepts `https://<name>` without a port as the
  page's own origin (`originCheck`, `internal/web/web.go`). Such a page reads but cannot save; the card should say so, or
  the check should take the port.
- **The phone notifier's `web_url`** becomes optional: the setting wins over `OBOR_WEB_URL`, and with neither it sends no
  link. The boards still draw it as required.

## Open decisions for the owner

| # | Decision | Recommendation |
| --- | --- | --- |
| 1 | **Plugin settings from another device.** A tailnet device could replace a plugin's token or switch a plugin on | Allow it: such a device already has full control. It cannot add or update a plugin, and never sees a stored secret |
| 2 | **One Save button per plugin**, while the rest of the page saves at once | Yes: each save restarts the plugin, and its settings belong together |
| 3 | **A desktop note when a Funnel rule opens obor web to the internet.** The red state is seen only by someone who opens Settings | Yes, one note, withdrawn when the rule is gone. obor web must then ask Tailscale every 30 s at all times, not only for this page or a plugin |
