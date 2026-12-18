# Settings: plugins and obor web's address

Design (private): https://claude.ai/artifact/TvJCYVwP1nVjaNurY6DujV

Twelve boards. Plugins: 1 the page, wide and dark; 2 no plugins, one plugin; 3 to 5 the phone; 6 every state; 7 the log,
Manage, a linked directory; 8 every kind of setting and what a save answers; 9 long and odd text. The address: 10 every
state; 11 and 12 the phone. Where a board and this text differ, the text wins. Plugin names other than
`needs-you-telegram`, and every address, are examples.

Both are additions to `docs/ui/settings-page.md`. The plugin rules are `docs/research/plugin-system-advice.md`,
sections 2, 4 and 5.

## Why

- **Plugins.** The owner adds a plugin in a terminal and then needs a place to fill in its settings, see whether it
  runs and why not, and switch it off. obor must not change for each plugin, so the page knows five kinds of setting
  and draws every plugin from its manifest.
- **The address.** The `obor.web` job listens on `127.0.0.1:6267`. A second obor web, started by hand with
  `obor web --listen <tailscale-ip>:<port>`, serves the phone and is gone after a restart.

## Three facts found on this Mac (12-18)

1. **Tailscale is stopped** (`tailscale status --json`: `BackendState` `Stopped`). Until it runs, the phone cannot
   reach obor web, whatever obor does.
2. **A `tailscale serve` rule already forwards `https://<this Mac's Tailscale name>/` to `127.0.0.1:6267`.**
   Tailscale keeps the rule. When Tailscale runs, every tailnet device can open obor web through it, with the new
   setting off. So "off" must not claim that nobody else gets in: the page reads the rule and shows it (board 10).
3. **A stopped Tailscale still lists its addresses** in `TailscaleIPs`. An address is usable only when `BackendState` is
   `Running`.

## The page

Order: the head, the jump row, the notification sections and Projects as built, **Plugins**, **Address**.

- **Jump row:** Notifications, Plugins, Address. Plugins carries "2 need you" (a dot on a phone): the enabled plugins in
  `needs settings`, `cannot start`, `failing` or `changed on disk`.
- **Head:** "this machine, for every project". The text "saved at once to `settings.json`" and its save state move to
  the notification group, since the two new sections have their own files.
- **Routes:** `#/settings/plugin/<name>` opens the page at that plugin, `#/settings/plugin/<name>/log` at its log (the
  target of the `failing` and `changed on disk` notes), `#/settings/address` at the address. `#/settings/<project>` stays.
  A project named `address` would collide, so `#/settings/address` wins only when no project has that name.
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
| `stopping` | blue | none; lasts up to 5 s after switching off | |
| `disabled` | grey | none | Settings stay and can be changed |
| `needs settings` | amber | Which: "Chat id is not set"; more than two: "Bot token, Chat id and one more" | The form, open |
| `cannot start` | red | "bun is not on obor web's PATH"; "it needs obor 0.66.0 or later; this is 0.64.0"; the platform; the `api` numbers; "its directory is not there"; "obor-plugin.json does not load: …" | For a program: the directories on that PATH, and "switch the plugin off and on" |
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
| Changed elsewhere meanwhile | Amber: the edits are kept and not saved, the other fields show the new values; Save mine, Discard |
| No answer from obor web | "Maybe not saved: …", then the file is read again, as the page does today |

A background refresh never changes a field with an unsaved edit. Closing the row keeps its edits and marks it "unsaved
changes"; leaving the page drops them, as Setup does. A typed secret lives only in the page's memory. While a form has
edits its foot sticks to the window's bottom, so a long form can be saved from anywhere.

**Log.** The last 200 lines, newest at the bottom, the plugin's output and obor's own lines together. It follows while
open and stops when the reader scrolls up or presses Pause. `obor plugin logs <name>` has the rest. Empty: "Nothing
written yet." obor web replaces every stored secret's value with dots before sending a line: a plugin that prints its
own token must not break "obor never shows a stored secret".

**Manage.** What it is, then the commands.
- Source, the ref it follows, the commit and its date, the command it runs. A linked directory shows its path and "No
  fixed version. It runs whatever is in that directory at each start", and names the project when it lies inside one.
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
- The commands contain only the name, which is `[a-z0-9-]+`.

## obor web's address

One switch: **also answer on this machine's Tailscale address**. `127.0.0.1:6267` always answers, so the switch can never
lock the owner out on the machine itself. The port is the same, 6267.

### Who can open it

Shown before switching on and for as long as it is on:

> **No login.** Every device on your tailnet can open this page and has full control: it reads every project and agent,
> types to them, and changes settings, this one included.

Before switching on, also: "That includes people you shared this machine with in Tailscale, unless your Tailscale access
rules stop them."

### States

| State | Shown |
| --- | --- |
| Off | "Only this machine opens obor web" |
| Switching on | In place, never a browser dialog: the warning, "Open it to my tailnet", Cancel |
| On | "obor web answers on your tailnet · since 12:41"; the address by name ("stays right when the address changes") and by number, each with Copy; the warning |
| On, Tailscale stopped, starting or signed out | Amber, "Waiting for Tailscale", which of these it is, "It answers there by itself when Tailscale runs. This machine is not affected." |
| On, the address changed | Green, the new address, and a blue line: when it changed and which links stopped working. The line goes at obor web's next start |
| On, the port is taken | Red, who holds it when known, "tries again every 30 s" |
| No Tailscale installed | Off and disabled, with the reason. If it was on: "Waiting for Tailscale" |
| A `tailscale serve` rule forwards here | Amber while the switch is off: "Your tailnet can still open obor web", its `https://` address, the warning, the command that ends it. While on: one more address in the list |
| A Tailscale Funnel rule forwards here | Red, whatever the switch says: "Anyone on the internet can open obor web", and the command that ends it |
| Started by hand with `--listen` | Disabled: the switch is for the obor web that starts at login |
| The file does not load | Red, the path and error. obor web answers on this machine only |

obor never changes Tailscale's own configuration; it shows the command.

### The page you are on

| You | Opened through | What happens |
| --- | --- | --- |
| Switch on | Any address | The page stays. Nothing reloads, terminals stay open |
| Switch off | `127.0.0.1`, an SSH tunnel, `tailscale serve` | The page stays. Pages open on other devices through the Tailscale address stop |
| Switch off | The Tailscale address | It asks first: "You are on this page through that address, so it stops here too. To switch it on again you need this machine itself." After obor web's answer the whole page becomes "obor web is closed to your tailnet" with the local address (board 12), and stops asking |
| Do nothing; the address changes | By name | "refresh failed", then it recovers by itself |
| Do nothing; the address changes | By number | "refresh failed" until the new address is opened |
| Do nothing; Tailscale stops | Either | "refresh failed", and it recovers when Tailscale runs |

obor web answers the save first and closes the address after it, so the page always learns the result.

## Narrow width

At 700 px and under (boards 3 to 5, 11, 12):
- A plugin is a block: name and switch, description, state, a full-width Open. Settings, Log and Manage share the width.
- A setting's control goes under its text. Fields and buttons are 44 px high; fields use 16 px text.
- Discard and Save share a row. Commands wrap, with Copy beside them.
- Over plain http on the Tailscale address the browser gives no clipboard: Copy selects the text, as `Command.svelte`
  does today.
- Nothing scrolls sideways at 390 px, the odd text included.

## Data

None of this exists yet. Go decides every state, reason and time; the page presents them.

| Route | Holds |
| --- | --- |
| `GET /api/plugins` | The list's error; who runs the plugins; per plugin: name, version, description, source, ref, commit and date, linked path and its project, enabled, state, reason, since, restarts, next start, last output line, run command, needs, unknown keys, the settings list, the values (a secret only as set or not), what is wrong per key, the settings file's revision |
| `GET /api/plugins/log?name=` | The last 200 lines, cleaned, secrets replaced |
| `POST /api/plugins/save` | `{name, base, set, clear}`. 409 with the current answer, 400 with a message per key. No message repeats a secret |
| `POST /api/plugins/enable` | `{name, enabled}` |
| `GET /api/web` | The switch, the state and reason, the addresses, since, the previous address, serve and Funnel rules, and how this request came in |
| `POST /api/web/save` | `{base, tailscale}` |

- `log` is a route the research does not list.
- The three `POST` routes join `writeRoutes` and the guard's `webWriteRoutes`, so no agent can call them.
- "How this request came in" is the connection's local address, read by the server. The browser's address bar cannot tell
  an SSH tunnel from the machine itself.

### What the address needs in obor web

- Two listeners in one process. The second follows the setting and Tailscale with no restart: a check every 30 s, and at
  once on a save. While the switch is on, it listens on each address in `TailscaleIPs`.
- The address comes from `tailscale status --json` and only while `BackendState` is `Running`. Not from the address
  range alone: 100.64.0.0/10 is shared by carriers and other VPNs, so a range match could open obor web to a network
  that is not the tailnet.
- `Server.Listen` is one address, and the Host check uses it. It becomes a set that changes while requests run.
- An obor web without `--listen` reads the setting; one with `--listen` does not. A hand-started obor web follows a new
  binary by starting itself with `--listen <the address it bound>` (`cmd/obor/web.go`), so it would stop reading the
  setting. It must pass on the arguments it was started with.
- The setting is in its own file, `~/.obor/web.json`, mode 0600, written as `settings.json` is (decision 2).

## Changes by file

| File | Change |
| --- | --- |
| `internal/web/plugins.go` (new) | The four plugin routes over `internal/plugins` |
| `internal/web/address.go` (new), `cmd/obor/web.go` | The two address routes, the second listener, reading Tailscale's state and rules |
| `internal/web/web.go` | `writeRoutes`; `Listen` as a set |
| `internal/guard` | `webWriteRoutes`; `~/.obor/web.json` denied to every role |
| `web/src/pages/Settings.svelte` | The jump row, the head's text, the two sections. Its notification sections stay |
| `web/src/ui/PluginRow.svelte`, `PluginForm.svelte`, `PluginLog.svelte`, `PluginManage.svelte` (new) | One plugin |
| `web/src/ui/SecretField.svelte` (new) | The three forms of a secret |
| `web/src/ui/WebAddress.svelte`, `web/src/ui/Closed.svelte` (new) | The address card; the closed page, shown by `App.svelte` |
| `web/src/ui/Command.svelte` | A placeholder that is shown and not copied |
| `web/src/ui/TextField.svelte` | An error message and a keyboard type. `NumberField` is not used: it cannot be empty |
| `web/src/lib/route.ts` | The three routes |
| `web/src/lib/plugins.ts` (new) | Edits, messages and state words, with their tests |

`Toggle`, `Segmented`, `Select`, `Pill` and `Stale` are used as they are. No new token in `app.css`. The address does not
depend on the plugin tasks and can go first.

## For the lead

- **The plugin supervisor must record** the next start time, a state between an exit and the next start, and the stopping
  state. The page needs them; `obor plugin list` should say the same words.
- **No command refreshes obor web's PATH.** A job that differs only in PATH counts as current (`docs/design.md`, "Service
  managers"), so a program installed in a new directory stays "not on obor web's PATH" after `obor serve install`. The
  page can only list the directories. `obor serve install` should say how to take the new PATH.
- **The commands that end a Tailscale rule** (`tailscale serve --https=443 off`, `tailscale funnel --https=443 off`) were
  not run here. Check them, and the Funnel field of `tailscale serve status --json`, when building.

## Open decisions for the owner

| # | Decision | Recommendation |
| --- | --- | --- |
| 1 | **The existing `tailscale serve` rule on this Mac.** It already opens obor web to the tailnet over HTTPS, after restarts too. Keep it, or end it once the switch exists? | End it, so one switch decides. Keep it only if you want HTTPS on the phone (Copy works there, and the browser shows no "not secure"). The page shows it either way |
| 2 | **Who may change the address setting.** In `settings.json` a project's lead could write it, and so open obor web to the tailnet | Only you: its own file, denied to every agent |
| 3 | **Switching the address from another device.** Any tailnet device could switch it off | Allow it, with the question first. Such a device already has full control, and being able to close it from the phone is useful |
| 4 | **Plugin settings from another device.** A tailnet device could replace a plugin's token or switch a plugin on | Allow it, for the same reason. It cannot add or update one, and never sees a stored secret |
| 5 | **One Save button per plugin**, while the rest of the page saves at once | Yes: each save restarts the plugin, and its settings belong together |
| 6 | **Giving plugins obor web's address**, so the phone notifier need not ask for it. It becomes part of what plugin API 1 promises | Yes, as a variable `OBOR_WEB_URL`, absent while the address is off, and decided before API 1 is released. A plugin restarts when it changes. `web_url` stays as an optional override |
| 7 | **The port.** The address you start by hand uses 8788; the switch uses 6267 | 6267, with no port setting. The phone's bookmark changes once |
