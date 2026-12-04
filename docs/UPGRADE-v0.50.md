# Upgrading an obor project from v0.49 to v0.50

## v0.50.0 (agent settings in config; one kind mechanism; efforts from each CLI)

From v0.49.2. The permission, approval and sandbox flags are now config (`agents.kinds.<kind>.args`): obor adds none
itself. Until `obor setup agents` has written them, a start of claude, codex, opencode or agy is refused and names that
command.

Read this before installing:

- Add nothing to `agents.kinds.<kind>.args` before the install. v0.49.2 adds its own flags, Codex refuses `-s` given
  twice, and agy would lose obor's settings.
- A project with its own list for claude, codex, opencode or agy, in `.obor/config.json` or `.obor/local.json` (an
  empty `[]` included): run `obor pause "v0.50 upgrade"` before the install. Setup leaves an existing list alone, and no
  start is refused for it.
- If `obor status` shows a gate, a lane test or the nightly running, let it end before the block: `obor serve restart`
  kills serve.

```sh
# After updating the kit, in the project's main checkout, in this order:
obor serve restart       # serve on v0.50 before the config changes: a v0.49 serve must never read the new args
obor setup agents        # writes the args of each kind that has a model and no "args" key
git diff --quiet .obor/config.json || git commit -m "obor v0.50: agents.kinds args" .obor/config.json
obor config validate     # no "WARN agents.kinds.<kind>.args" line may remain
```

- What setup writes: claude `--permission-mode auto`; codex `-s workspace-write -a never -c
  check_for_update_on_startup=false`; opencode `--auto`; agy `--settings {"agentMode":"auto"}`.
- A serve that launchd does not run (in a pane, on Linux): `obor serve restart` does nothing there; stop it and start
  `obor serve` again before `obor setup agents`.
- A `WARN agents.kinds.<kind>.args: no …` line: the project's own list lacks that flag. Add what the line names to the
  file that holds the list (a `local.json` list replaces `config.json`'s whole). An `"args": []` you did not mean as "no
  flags": delete the key and run `obor setup agents` again. An agy list with its own `--settings` object needs
  `"agentMode":"auto"` in it; no WARN says so. Then `obor pause --clear`.
- A model only `.obor/local.json` defines, with no model of its kind in `config.json`: `obor setup agents` seeds the
  shared file only, so its WARN names the seed to add to `.obor/local.json`'s `agents.kinds.<kind>.args` (`"args": []`
  there says none).
- Agents already running keep the flags they started with; nothing needs a restart.
- `.codex/config.toml` in the project: a top-level `approval_policy` or `sandbox_mode` now outranks the args' `-a` and
  `-s`, and the args' update-check setting outranks the file's `check_for_update_on_startup`. For unattended agents
  remove `approval_policy` or set it to `never`.
- Claude workers, the drive agent and the integrator start without the `Agent` and `Workflow` tools.
- Efforts come from each CLI. A Codex effort is checked per model (`luna:ultra` is refused: use `max`); an OpenCode
  effort passes unchecked with a WARN. If pi refuses an effort its new version takes, the cached list is read again
  within a day; delete `~/.obor/pi/efforts` to read it again now.
- A custom role may take its CLI's own flags: `agents.roles.<name>.args.<kind>` (`docs/design.md`, Custom roles).
- A pane started by hand that obor restarts (no type, no role) gets no flags from obor.
- Back to v0.49.2: `obor pause` first; remove the seeded flags from `agents.kinds.codex.args` and
  `agents.kinds.agy.args`, and every `agents.roles.<name>.args`; install v0.49.2; `obor serve restart`; `obor pause
  --clear`.

## v0.50.1

```sh
# nothing to do
```

## v0.50.2

```sh
# nothing to do
```
