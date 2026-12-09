# Upgrading an obor project from v0.53 to v0.54

## v0.54.0 (the machine-wide feed, Codex limit stops, launchd reinstalls)

From v0.53.0. Nothing to change in a project's config.

```sh
# After updating the kit, in each project's main checkout:
obor serve restart
```

- **The phone mod:** stop it and start it again after the install (`bun run mods/needs-you-telegram/main.ts`). At
  its first start it re-keys its state file (`~/.obor/mods/needs-you-telegram/state.json`) from project paths to
  project names and keeps your cursors and pending waits.
- **The feed and the mod know a project by `project.name`.** Give each checkout that runs serve its own name. After
  re-creating a project under a name the mod already knows (a fresh clone, `.obor/state` removed), remove that
  name's entry from the mod's `state.json`; likewise the old name's entry after `obor setup rename`.
- **A review open across the upgrade** whose Codex reviewer went silent on a limit is recorded as stopped at serve's
  first pass and woken after its reset when the reviewer was started on its brief. A brief typed into a running
  session before the upgrade keeps the old rule until it ends.
- **macOS:** a launchd plist that still holds an fnm per-shell PATH entry is rewritten once, at the next `obor start`,
  `obor init` or `obor serve install` (one "Background Items Added" notice each); after that a PATH-only difference
  never reinstalls. To give serve a new PATH on purpose: `obor serve install` in the project.
- **A `project.name` with a comma** is refused by `obor config validate`: rename it (`obor setup rename`) before
  restarting serve.
