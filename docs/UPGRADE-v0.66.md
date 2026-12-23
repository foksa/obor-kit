# Upgrading an obor project from v0.65 to v0.66

## v0.66.0 (`obor show`, role-agent dialog alerts)

From v0.65.0. Nothing to do by hand in your projects or machine settings.

```sh
# nothing to do in the projects
```

- **Running agents:** Agents already running pick up `obor show` at their next start: every kind gets the line in its session context through `SessionStart` (Codex runs `SessionStart` with its first turn, so idle starts and resumed sessions get it too). Running Codex agents also get write access to `<root>/.obor/state/shown` (`--add-dir`) at their next start; restart a running Codex agent if you want it to run `obor show` immediately.
