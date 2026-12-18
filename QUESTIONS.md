# Questions for the lead

## T-2288: `docs/design.md` does not name the internet note

"Owner notifications" lists the note kinds and the settings file's keys. Proposed:

- **Kinds:** add `internet_open` to both lists (on by default).
- A bullet after `terminal_gone`: "**`internet_open`:** while a Tailscale Funnel rule opens obor web to the internet, one
  note from obor web, on the desktop path alone. It is the machine's, of no project. obor web asks Tailscale every 5
  minutes when no page does, records the note in `${OBOR_STATE_HOME:-~/.obor}/internet-open-<port>`, and withdraws it once
  a read of the rules says the rule is gone. On Linux a note whose obor web restarted meanwhile stays until it expires."
- **The decision:** "quiet hours → held (not `restart_failed`)" becomes "(not `restart_failed` or `internet_open`)".

## T-2281: `docs/design.md` has no section on plugins

`docs/design.md` is yours. It needs three facts about `obor web`:

- `obor web` runs the machine's plugins (`~/.obor/plugins.json`). The one that holds `~/.obor/plugins/supervisor.lock`
  runs them; any other tries the lock again every 30 s.
- "Following a new obor binary": `obor web` stops its plugins before it exits or execs, in at most 10 s.
- `~/.obor/plugins/state.json` is written by that `obor web` only.

## T-2282: `docs/design.md` does not name the plugin note

"Owner notifications" lists the note kinds and the settings file's keys. Proposed:

- **Kinds:** add `plugin` to both lists (on by default).
- A bullet after `internet_open`: "**`plugin`:** while a plugin is `failing` or `changed on disk`, one note from the
  `obor web` that runs the plugins, on the desktop path alone. It is the machine's, of no project. Quiet hours hold it; it
  goes after them if the state is still there. `noted` in `~/.obor/plugins/state.json` records it, so a restart of `obor web`
  sends no second one. It is withdrawn once a run lasts 30 s, the files are the commit's again, or the plugin is switched
  off or removed."

## T-2289: `docs/design.md` names nine write routes

"obor web's write path" needs these facts:

- `obor web` has eleven write routes: add `POST /api/plugins/save` and `POST /api/plugins/enable`, the Settings page's plugin
  section.
- The exceptions to "each other write is a request on the project's app socket" include both. They write
  `~/.obor/plugins/<name>/settings.json` and `~/.obor/plugins.json` under their file locks, the save with a revision check.
  The supervisor acts on the changed files.
- No answer holds a stored secret. `obor plugin logs` and `GET /api/plugins/log` show each one as dots.
