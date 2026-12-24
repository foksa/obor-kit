# Upgrading an obor project from v0.66 to v0.67

## v0.67.0 (multi-image `obor show`, automatic role panes)

From v0.66.0. Nothing to do by hand in your projects or machine settings.

```sh
# nothing to do in the projects
```

- **Running agents:** Agents already running pick up the updated `obor show` line (several images on one page and when to show without being asked) at their next start through `SessionStart` (Codex runs `SessionStart` with its first turn, so idle starts and resumed sessions get it too).
