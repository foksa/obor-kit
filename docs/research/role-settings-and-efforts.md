# Role-scoped settings and efforts read from the harness: advice

Advice for the lead, 2026-12-03, at `533f077f` (staging). Read: `docs/research/hardcoded-settings.md`, `docs/design.md`
§Config and §Roles, `docs/decisions.md` (11-08, 11-10, 11-21, 11-22, 11-24, 11-30), `.obor/config.json`,
`internal/config/{models,config,validate}.go`, `internal/roles/roles.go`, `internal/agents/agents.go`,
`internal/agents/plugin`, `kinds/*/kind`, `opencode/obor.js`, `tests/conformance/static.go`, `BACKLOG.md`,
`docs/research/codex-subagents.md`. Probes (no headless runs, no git writes): `claude` 2.1.335, `codex` 0.172.0,
`opencode` 2.2.0, `agy` 1.5.22 (1.5.23 a few minutes later: it updated itself between two probes), `pi` 1.7.0; their
`--help`, list commands and the files in their homes. Two probes were denied by obor's guard and are marked "not
probed": `opencode api GET /api/model` and `pi --thinking bogus --version`.

## Recommendation

1. **Role settings: a custom role takes its CLI's own flags, `agents.roles.<name>.args`, keyed by kind. The role-class
   rules stay in code.** The trim, the no-subagents rule and the lane MCP policy are obor's own policy plus knowledge
   of each CLI's keys; they are not a project's settings, and half of each is computed from the user's files, so it
   cannot be a config value. What a project lacks is a way to give one role a flag: per-role args are that way, in the
   CLI's native format, and they cannot reach a lane (a worker and the drive agent have no row). Two kinds need a small
   change to honour a `--settings` flag in args (agy, Claude). The Claude kind gets its missing `no_subagents` switch
   in code.
2. **Efforts: each kit kind reads the list from what its CLI states, through one `efforts` call with a cache, and no
   list stays in code.** Claude, agy and pi state it on one `--help` line; Codex states it per model in `codex debug
   models`; OpenCode states it only inside a running server, so obor passes any variant and its plugin is the place
   for a check. An effort outside a list obor could read is refused; when obor cannot read a list it warns and passes
   the effort to the CLI.

## 1. Role-scoped settings

### What the code does today

One function turns a role into three switches (`Model.LaunchOf`, `internal/config/models.go:325-331`); each kind maps a
switch onto its CLI.

| rule | who | decided at | Claude | Codex | OpenCode | agy | pi |
|---|---|---|---|---|---|---|---|
| trim (`trim_user`) | every role but the lead | `models.go:326` | merged settings file: user plugins false; Remote Control and auto memory off (`start.go:67-81,245-267`, `models.go:328-330`) | `-c features.plugins/apps=false`, `skills.bundled.enabled=false`, `skills.config` per user skill (`start.go:68-78`) | `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` (`kind.go:219`) | only the `read_file(<kit>/templates)` rule (`settings.go:69`) | none (no field, `kind.go:71`) |
| no subagents (`no_subagents`) | worker, driver, integrator (`roles.go:167`) | `models.go:327` | **none** (no field, `kind.go:36-58`) | `-c agents.enabled=false` (`start.go:79`) | none (no field, `kind.go:87`) | the guard denies `invoke_subagent` for every agent (`hook.go:97`) | none |
| lane MCP (`strict_mcp`) | worker, driver (`roles.go:163`) | `models.go:326` | `--strict-mcp-config` plus obor's file (`start.go:63,97-100`) | user servers `enabled=false`; an `mcp_servers` arg is refused (`start.go:46,155-189`) | lane config, `OPENCODE_CONFIG_CONTENT=""` (`kind.go:222,237`) | the guard's server rule; `toolPermission: "always-proceed"` (`settings.go:59-61`) | none |

**A custom role today** (`designer`, `gemini_advisor`, the kit's advisor, researcher, triage) is none of the named
roles, so it gets: the trim; subagents left on where the CLI has them (Claude, Codex, OpenCode); every MCP server of the
user and the project; the kind's args; on agy `agentMode: "auto"` and no `toolPermission`. The guard holds it to the
main checkout, git reads and its `write` list (`docs/design.md:313-316`). Nothing in the config can change any of this
for one role: `agents.kinds.<kind>.args` is every start of the kind, and the project's CLI file is every agent and
person in the repo.

The case that exists now: `gemini_advisor` is an agy role. agy's own permission dialog can ask it for a compound
command, agy's dialogs show as idle, and the only place to set `toolPermission` for it is the owner's saved agy
settings, which every agy session on the machine reads, the lead's included (11-22: the lead never takes it). 11-24
allowed a role to take it from the project's override; 11-30 deleted that file, the carrier, and said nothing against
the permission.

### Options

**A. Keep everything in code; the project's CLI file is the escape hatch** (the survey's D2).
- Custom role gets: the defaults above, with no per-role change.
- Pros: no code and no new key. No config value can reach a safety rule. A CLI key rename is fixed once, by a release,
  for every project (the nightly check added by T-1740 reports it the night it ships).
- Cons: the escape hatch is not role-scoped (lead, workers and people get it too), and agy has none. The
  `gemini_advisor` case stays open. A role that needs one plugin back has to enable it for every Claude agent.
- Native formats first: fully (11-08). Cost: none.

**B. Per-role args: `agents.roles.<name>.args`, the CLI's own flags.**
```jsonc
"gemini_advisor": { "model": "gemini", "write": ["docs/research/", "docs/plan/"],
                    "args": { "agy": ["--settings", "{\"toolPermission\":\"always-proceed\"}"] } },
"designer":       { "model": "opus:high", "write": ["docs/ui/"],
                    "args": { "claude": ["--settings", "{\"enabledPlugins\":{\"<plugin>@<marketplace>\":true}}"] } }
```
  A start of the role appends the list of its model's kind after `agents.kinds.<kind>.args`. Each kind already lets
  args win over its own policy keys (Codex: a `-c` key in the args, `start.go:52`; Claude: `--setting-sources`,
  `start.go:78`).
- Custom role gets: the defaults above until its row names args.
- Pros: it is the CLI's command line, the same format as the existing `agents.kinds.<kind>.args`, so no new
  vocabulary. It covers the agy case, a per-role plugin, and a per-role subagent switch in the CLI's own words (Codex
  `-c agents.enabled=false`, Claude `--disallowedTools`), so the BACKLOG's `agents.roles.<role>.subagents` key is not
  needed for one kind. Lanes cannot be reached: a built-in role's row is a string (`validate.go:485-490`), the worker
  has no row and the driver is never configured.
- Cons: flags belong to a kind, hence the key by kind (below). It carries nothing for a CLI with no flag for the
  setting: OpenCode's TUI takes only `--auto`, `--standalone`, `--session`, `--prompt` (`opencode --help`). Inline
  JSON in JSON reads badly. A role's args can name a flag that turns hooks off, as `agents.kinds.<kind>.args` can
  today (see Safety). Two kinds need work: agy passes its own `--settings` file and must lay the args' one over its
  policy keys (the survey's T-C); Claude's trimmed start ends with obor's own `--settings {file}`, and whether Claude
  merges two `--settings` flags is not probed, so the kind should merge the args' value into its file.
- Native formats first: yes. This is not the shape rejected on 11-10. That was `{settings, off}`, an invented
  vocabulary for native keys. Role-scoped keys under `agents.roles.<name>` are accepted already: `write`, `verbs`,
  and 11-10's planned `skills`. It is per role, not per lane (11-30).
- Cost: about 100 lines for the key (parse, validate, the append at `internal/launch/launch.go:1203-1215`) plus its
  unit tests; about 60 for agy; about 30 for Claude after one probe.
- By kind or flat: a flat list is shorter, but when the role's model moves to another kind the new CLI gets foreign
  flags and exits at the role's next brief, days after the edit. Keyed by kind, the other kind's start gets none, and
  `obor config validate` can warn "no args for <kind>, the kind of its model" at edit time. I recommend the key.

**C. Role classes in config**: classes (lead, role, lane) with per-kind args or settings each, seeded by `obor init`.
- Custom role gets: the "role" class; it could name another.
- Pros: the CLI keys a release may rename (the survey's S13, S15, S17, S20) become config edits.
- Cons: the three switches are not a partition (trim: all but the lead; no subagents: worker, driver, integrator; lane
  MCP: worker, driver), so it needs four classes or args per switch. Half of each rule is computed from the user's
  files (each user plugin set false, `claude start.go:251-257`; one `skills.config` entry per user skill, `codex
  start.go:130-140`; each user server switched off, `:155-175`), so every rule would be split between code and config.
  The lane class would put the lane MCP policy in a config block. A key rename would need an edit in every project
  instead of one release. It is a new vocabulary, which is the 11-10 objection. A custom role has no lane, so the only
  class choice that means anything for it is "untrimmed".
- Cost: 300-600 lines with the seed, the upgrade fill and validation, and a design rewrite.

**D. Role switches in obor's words**: `agents.roles.<name>.subagents: false`, later `skills`, perhaps `trim: false`.
- Pros: kind-neutral, so it survives a model change. A closed set: no switch for the lane MCP policy is offered.
  Matches the BACKLOG line and 11-10's `skills`.
- Cons: each new wish is a key and a release, and it cannot carry a CLI's own setting (`toolPermission`). Claude and
  OpenCode have no subagent switch to map it to today.
- Cost: 60-100 lines per switch plus each kind's mapping. Worth it only when one switch must work across kinds; with B
  a role's own CLI flag does the job first.

**E. The model entry carries the args**: `agents.models.<name>.args`, and the role names that entry.
- Pros: the args are bound to a kind by construction and no role shape is added ("a variant is one more entry",
  `docs/design.md:161-162`). The lane checks for a model's args exist (`validate.go:252-264`, Codex's refusal,
  Claude's strict flag).
- Cons: it is per model, not per role. A level or a `Model:` line can name the entry and start a worker with a role's
  flags. The role's row no longer shows its settings, and each role needs an alias entry.
- Cost: about 50 lines. A fallback if the owner wants no role-scoped args.

### Safety: what config must not switch off

- **The lane MCP policy** (11-22; the survey's S11, S16, S17, S18 and agy's guard rule). It is keyed on
  `roles.LaneBound` in code. Under B no role key reaches it. If role args are ever opened to built-in roles, the worker
  and the driver stay excluded.
- **The guard's transport**: Claude's plugin hooks, pi's `-e obor.js`, OpenCode's plugin entry, agy's hooks file.
  Flags can drop it today in `agents.kinds.<kind>.args`, for workers too: Claude's `--bare` ("skip hooks", `claude
  --help`) and an inline `--settings` with `disableAllHooks`. Validate warns of `disableAllHooks` only in the project
  file (`kinds/claude/kind/start.go:316-325`). B adds a second place for the same mistake, so one validate rule should
  cover both keys (task R5).
- **The headless-run deny and the tool tables**: code, untouched by any option.
- **A custom role's limits**: its `write` list and `rules.may_push` never listing it (validate) stay as they are.
- Not safety but grants, which are the owner's to give: permission mode, sandbox, approvals, agy's `agentMode` and
  `toolPermission`. **`toolPermission` on a role** has the same boundary as on a lane (obor's hooks, whose deny is
  final, and the role's write list); the difference is that a role works in the main checkout, so a guard miss lands
  there and not in a worktree. With B the agy kind should take `toolPermission` only from a role's args: refuse it in
  `agents.kinds.agy.args`, where it would reach the lead (11-22).

### The Claude kind's missing `no_subagents`

Only Codex acts on the switch. Claude's and OpenCode's requests have no such field, so a Claude worker keeps its Agent
tool, while `docs/design.md:183` says "the kind's switch below removes their tools". BACKLOG records the gap ("Claude
and OpenCode allow children for every role, workers included"). Membership (worker, driver, integrator) is the owner's
rule and stays in code. The Claude switch is small: the kind already writes a settings file for every non-lead start,
and its `permissions.deny` can gain the subagent tools (lists add up across Claude's sources, so the project's own deny
list stays). The tool names (`Agent`; this session also has `Workflow`) are CLI knowledge like Codex's `agents.enabled`
and need a live check: `claude --help` lists no tools, so the nightly static tier cannot hold them. A project cannot
win over a deny entry, unlike Codex's key; say so in the design. OpenCode needs a probe for a native switch first.

## 2. Efforts read from the harness

### Today

`obor spec set`, dispatch, `obor config validate` and a start refuse an effort that is not in the kind's code list
(`internal/agents/agents.go:892-898`; the lists: `kinds/claude/kind/kind.go:33`, `codex:36`, `opencode:84`, `agy:48`,
`pi:53`). A plugin kind is then asked through a check start (`internal/agents/plugin/calls.go:235-244`). The kit's
kinds answer `describe` in process on every config load, hooks included, so `describe` cannot run a CLI. agy's start
already reads `agy models` live with a cached copy (`kinds/agy/kind/kind.go:397-430`).

### Where each CLI states its efforts

| CLI | where | per model | cost | stability | an effort it does not know |
|---|---|---|---|---|---|
| claude | `claude --help`: `--effort <level> … (low, medium, high, xhigh, max)` | no | 55 ms | public help; the nightly CC-S1 parses this line (`tests/conformance/static.go:181-195`) | **warns and runs the default effort**, exit 0: `Warning: Unknown --effort value 'bogus' — ignoring it and using the default effort. Valid values: low, medium, high, xhigh, max.` The pane's TUI covers the line |
| claude (not recommended) | `~/.claude/cache/model-catalog/<account>-<hash>-cc.json`: `runtime.effort_levels` per model | yes (opus-4-6 and sonnet-4-6 have no xhigh; haiku-4-5 has none) | a file read | undocumented cache, schema `version: 2`, the account's id in its name, about 1 h TTL, absent until a session fetched it | — |
| codex | `codex debug models`: JSON, `.models[].supported_reasoning_levels[].effort`, `default_reasoning_level` | yes (luna: no ultra; gpt-5.5: no max) | 88 ms (fresh cache); `--bundled` 24 ms, no network; 0.8-0.9 MB of JSON | a `debug` command, documented by its own `--help`; the same shape is in `~/.codex/models_cache.json` (`fetched_at`, `client_version`, `etag`), which CX-S2 parses (`static.go:367`). `codex --help` lists none | not probed (needs a TUI start); `-c model_reasoning_effort=bogus` passes config parsing on `features list` |
| opencode | only the running server: `GET /api/model` (per the kind's note, `kind.go:81-83`). `opencode models` lists ids alone (0.92 s with `--standalone`); help lists none; no models file in its dirs | yes | needs a server | not probed: the guard denies `opencode api` | starts the model's default variant, silently (the kind's note) |
| agy | `agy --help`: `--effort … (low\|medium\|high\|xhigh\|max)`; per model `agy models` (`slug<TAB>label`) | help: no; models: yes | help 0.42 s; models 2.8 s (network) | help is public; the kind reads `agy models` today | the kind refuses before agy runs |
| pi | `pi --help`: `--thinking <level>  Set thinking level: off, minimal, low, medium, high, xhigh, max` | no; pi clamps to the model's levels itself (`docs/research/pi-probes.md:107-108`) | 165 ms | public help. `pi --list-models` has only a yes/no `thinking` column; `~/.pi/agent/models-store.json` holds a `thinkingLevelMap` per model (internal) | not probed (the guard denied the form) |

### How obor reads it

- **`efforts` becomes a call, as `mcp-lane` is.** A manifest flag says the kind answers `efforts` (request: the
  model's args; reply: the list, where it came from, a warning; no list means "the CLI states none here, any passes").
  `checkEffort` asks the call where it reads the manifest list today. A plugin kind without the flag keeps its
  manifest list. The Setup page's list (`internal/view/setup.go:180`) reads the same call.
- **One cache helper beside `agents.ModelCache`** (`internal/agents/models.go:10`), in `~/.obor/<kind>/`, where agy's
  model list is. A help-derived list is keyed by the CLI binary's resolved path, size and mtime, as the plugin
  manifest cache keys on the command's mtime (`internal/agents/plugin/plugin.go:8`). A hit costs one stat and a small
  read; a miss runs `--help` once per CLI update. Codex's catalog changes without a binary change, so it runs once
  per obor process.
- **Hooks never run it.** The callers are serve's spec set, dispatch, move and drive, `obor config` edits and
  validate, and the launch (`internal/app/specs.go:59`, `dispatch.go:180,297`, `move.go:69`, `drive.go:198`,
  `internal/config/edit.go:82,166`, `validate.go:770`, `internal/launch/launch.go:1211`). The guard checks no effort.
- **When the list is read:** an effort outside it is refused, and the message names the list and its source ("claude
  2.1.335 --help lists low, medium, high, xhigh, max"). Refusing is right because Claude and OpenCode otherwise run
  the default effort without a visible sign. This corrects the survey's M3 row, which says Claude rejects an unknown
  level at start.
- **When it cannot be read** (no binary on PATH, a timeout, a line that no longer parses): the last cached list with a
  WARN naming it; with no cache, a WARN "could not read the efforts <cli> takes (<why>): <effort> goes to it
  unchecked" and the effort passes, as pi's model check does (`kinds/pi/kind/models.go:98-130`). No built-in list
  stands in. The nightly CC-S1 changes from "equals the code list" to "the line parses to at least one level", so a
  help format change fails the night it ships.

### Per CLI

- **claude**: the `--help` line. Not the catalog cache: it is the better data, but it is an undocumented file whose
  name holds the account's id. Per-model limits stay unchecked, as today.
- **codex**: `codex debug models`, with `--bundled` as the retry when the first run fails or times out (4 s, as agy's
  list). Check the effort against the model's own entry, which ends the survey's M4 ("luna tops out at max" is no
  longer only a comment). A model id the catalog does not hold (a custom provider, `--oss`): WARN and pass.
- **opencode**: the call answers no list, so any variant word passes the early checks. The check belongs in obor's
  plugin, which runs inside the server and switches the session's model (`opencode/obor.js:552-580`): after a probe of
  what the plugin can read of a model's variants, it warns when the start's variant is not one of them.
- **agy**: the words from the `--help` line, replacing the code list that `Base` and `variants` split slugs with
  (`kinds/agy/kind/kind.go:364-370,531-540`); the per-model check at launch stays on `agy models`. A new effort word
  then works the day agy ships it.
- **pi**: the `--help` line, run outside the project and without `--approve`, so no project extension loads. The
  kind's own refusal (`kinds/pi/kind/kind.go:225`) reads the same list.

The survey's other M3 choice, an `agents.kinds.<kind>.efforts` key, would be a third hand-kept copy per project of
something the CLI states, and CLIs update themselves (agy did during these probes). Not recommended.

## Proposed tasks

Order: the survey's T-A and T-B first (they change `internal/config/models.go` and `kinds/claude/kind/start.go`, which
R1, R3 and R4 touch). Design text is the lead's and goes first for R1, R4 and E1.

| task | files | notes |
|---|---|---|
| **R1: a custom role's args** (`agents.roles.<name>.args.<kind>`) | `internal/config/config.go:331-360` (`RoleEntry`), `internal/config/validate.go:478-500` (a kind the config has; WARN when none matches the model's kind; `--` refused as for kinds), `internal/roles/roles.go` (`Role`), `internal/launch/launch.go:1203-1215` (the append), `docs/design.md` §Config and §Roles (lead) | Unit tests: the start argv of a role with args, per validate rule one row. Whether it runs the live tier is the lead's call: the launch path changes, no flag of obor's own does. |
| **R2: agy takes `--settings` from args** (the survey's T-C, D1 option b) | `kinds/agy/kind/settings.go:57-78`, `kinds/agy/kind/kind.go:181-240`, `internal/setup/models.go` (the seed gains `agentMode`), `docs/design.md:220-232` (lead) | Laid over obor's policy keys, obor's wiring entries kept; `toolPermission` refused in `agents.kinds.agy.args`. `make conformance TIER=live TURN=1 KIND=agy`. |
| **R3: Claude's trimmed start merges an args `--settings`** | `kinds/claude/kind/start.go:60-84,245-267` | Probe first whether Claude merges two `--settings` flags; if it does, the task is a test only. Live tier for claude. |
| **R4: Claude kind acts on `no_subagents`** | `kinds/claude/kind/kind.go:36-58`, `kinds/claude/kind/start.go:245-267`, `docs/agents/kind-protocol.md:169-171`, `docs/design.md:181-184` (lead: name the kinds that have a switch) | The deny entries in the start's settings file; tool names from a live turn's tool list. Live tier for claude. OpenCode: a probe, then its own task. |
| **R5 (optional): validate refuses hook-off flags in any args** | `internal/config/validate.go:232-242`, each kind's manifest (a list of such flags, code) | Covers `agents.kinds.<kind>.args` and R1's key: Claude `--bare`, an inline `--settings` naming `disableAllHooks`. |
| **E1: the `efforts` call and the cache** | `internal/agents/agents.go:777-815,892-898`, `internal/agents/models.go`, `internal/agents/plugin/{plugin,calls}.go`, `internal/view/setup.go:180`, `docs/agents/kind-protocol.md` | The help-line parser moves from `tests/conformance/static.go:132` to a shared helper. Unit tests: the refusal, the cached fallback, the unchecked pass. |
| **E2: claude, agy and pi read their `--help` line** | `kinds/claude/kind/kind.go:33`, `kinds/agy/kind/kind.go:48,364-370,531-540`, `kinds/pi/kind/kind.go:53,225`, `tests/conformance/static.go:181-195` (CC-S1 becomes parser health) | After E1. Deletes three lists. |
| **E3: codex reads `codex debug models`** | `kinds/codex/kind/kind.go:33-36`, `kinds/codex/kind/start.go`, `tests/conformance/static.go:367-400` (CX-S2) | After E1. Per-model check. |
| **E4: opencode passes any variant; the plugin warns** | `kinds/opencode/kind/kind.go:81-84`, `opencode/obor.js:552-580` | After E1 and a probe of the plugin API. The first half (no list) can ride with E2. |

## Owner decisions

1. **Role settings**: B (per-role args, role-class rules stay in code), or A (nothing), C, D or E. This also answers
   the survey's D2: the trim and subagent keys stay in code.
2. **B's shape**: args keyed by kind (recommended) or one flat list.
3. **agy** (the survey's D1): option b, `--settings` from args, which B needs for the `gemini_advisor` case; and that
   a role may take `toolPermission` this way while the lead never does.
4. **Claude `no_subagents`**: build it now. It changes behaviour: Claude workers and a Claude integrator lose the
   Agent tool, as the 11-22 rule intends.
5. **Efforts** (the survey's D3): read from the CLI; refuse outside a list obor read, WARN and pass when it could not
   read one.
6. **Codex**: accept a dependency on `codex debug models`, a command under `debug`.
7. Design text (lead-owned): `docs/design.md:158-173` (efforts), `:181-184` (subagents), §Roles (a custom role's args).

## Flagged, not expanded

- The survey's M3 row says Claude rejects an invalid effort at start. Claude 2.1.335 warns and runs the default. The
  survey's "WARN plus pass-through" would therefore turn a typo into a silent default-effort run on Claude.
- `agy models` lists four slugs today, all `gemini-4-hydrogen-*`, live and in `~/.obor/agy/models` (written 02:04).
  obor-kit's `gemini` model is `gemini-4-neon`, which the start's check refuses when it is not listed. Check before the
  next `gemini_advisor` brief.
- agy moved from 1.5.22 to 1.5.23 between two `--version` runs a few minutes apart. Anything obor caches about a CLI
  has to be keyed on the binary, never on a setup step.
- Role agents on Claude, Codex and OpenCode keep the user's MCP servers and subagents by default. That is the owner's
  rule (11-22), and it means a custom role's reach is wider than its `write` list suggests: the write list binds
  files, not what the user's MCP servers can do.
