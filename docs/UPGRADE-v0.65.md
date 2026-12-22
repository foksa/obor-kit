# Upgrading an obor project from v0.64 to v0.65

## v0.65.0

From v0.64.0.

```sh
obor setup agents
```

- **agy projects' `.agents/hooks.json`:** `obor setup agents` writes the `PostToolUse` group matching `ask_question` into the project's hooks file; commit `.agents/hooks.json` (a protected file) for the question waits to end.
