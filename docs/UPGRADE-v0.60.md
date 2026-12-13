# Upgrading an obor project from v0.59 to v0.60

## v0.60.0 (notification settings; notes only when you have to act)

From v0.59.0. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **Notification defaults change.** With no settings file (`~/.obor/settings.json`; none is written at upgrade):
  - a project's "needs you" reaches you only while no lead runs there; with a lead running, the lead acts on it;
  - "an agent waits at a dialog" and "the lead asks you" go after 60 s, and only if the agent still waits;
  - "a project is idle" and "the lead asks you" are off.
  To get v0.59's behaviour back, open obor web → **Settings**: turn the kinds on, set the wait to **At once**, and
  untick "only when no lead is running".
- **The settings file** is machine-wide JSON, edited on the Settings page or by hand. A project's lead may write it;
  obor's guard denies every other agent. If it does not load, each running serve keeps the last settings it read, and
  a serve started meanwhile uses the defaults: fix the file by hand.
- **No catch-up notes** after serve was down: what fell due meanwhile is not shown.
- **A terminal record that cannot be read** (`.obor/state/terminal-kind`, e.g. a directory or no permission) now stops
  obor's commands in that project with an error naming the path, where obor used to fall back to herdr. An absent or
  empty record still means the default terminal.
