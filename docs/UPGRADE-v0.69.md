# Upgrading an obor project from v0.68 to v0.69

## v0.69.2 (two settings for how much a project reviews)

From v0.69.1. Nothing to do by hand in your projects or machine settings.

```sh
# nothing to do in the projects
```

- **Fewer reviews, if a project wants them:** Both keys are optional and go under `reviews` in `.obor/config.json`: `"hard_tasks": false` (a merged hard task asks for no review by itself) and `"due_after": 10` (`review due` after more than 10 unreviewed merges; `0`: never). Run `obor config validate`, then commit the file.
- **Set them only after the upgrade:** An older obor does not know these keys, and its `obor config validate` fails naming them.

## v0.69.1 (agents show only what the owner has to see; OpenCode workers wait for subagents)

From v0.69.0. Nothing to do by hand in your projects or machine settings.

```sh
# nothing to do in the projects
```

- **Running agents:** The instruction about `obor show` is given at a session's start, so an agent that is already running keeps the old one until its next session (`obor restart <agent> --handoff` for a lead, at a break).
- **A role that should show things:** Only the lead shows unasked. If a role of yours exists to show something (a designer, say), write that in its role text, `docs/agents/<role>.md`.
- **Subagents for OpenCode workers:** Off unless a project's committed `opencode.json` allows them (README, "Customizing agents"). A subagent does not get obor's session text: put its files, "no git" and "the worker alone submits" in the prompt the worker gives it. An OpenCode agent that is already running keeps the old plugin until it is restarted; each task starts its worker anew.

## v0.69.0 (shown image viewer, automatic project sleep, agy hook allow)

From v0.68.0. Nothing to do by hand in your projects or machine settings.

```sh
# nothing to do in the projects
```

- **Running agy sessions:** No restart is needed. `.agents/hooks.json` invokes `obor kind agy hook` on every tool call (and neither `.agents/hooks.json` nor agy's launch `--settings` changed), so an already-running agy session gets the new no-output allow answer from the upgraded `obor` binary on its next tool call.
- **24-hour sleep clock:** The 24 hours start when each project's `obor serve` moves onto v0.69.0, not from before the upgrade (`.obor/state/no-agent.json` does not exist on v0.68.0, so the first v0.69.0 pass with no live agent starts the count then). A running `obor serve` follows the installed binary automatically once nothing runs (at most 30 minutes), or right away with `obor serve restart`.
