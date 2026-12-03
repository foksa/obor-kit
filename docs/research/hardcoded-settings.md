# DD-hardcoded: settings in obor's code that belong in configuration

Deep dive, 2026-12-03, at `284930b9` (staging after T-1737). This is not a milestone deep dive, so it has no
`docs/accepted.md` sweep. Read: `kinds/*/kind/*.go`, `internal/config/models.go`, `internal/setup/models.go`,
`internal/agents`, `internal/project/identity.go`, `internal/guard/{guard,prompt}.go`, `opencode/obor.js`,
`pi/obor.js`, `pi/verified-version`, the timers in `internal/app`, `internal/launch`, `internal/checks`, `internal/run`,
`docs/design.md` §agents, `docs/agents/kind-protocol.md`, and `docs/decisions.md` (11-08, 11-10, 11-21, 11-22, 11-24,
11-30). Probes (no git writes): `codex` 0.172.0 and `claude` 2.1.335, each run with a repeated flag and `--version`.

## Headline

1. **Codex's fixed flags have no config override, and `-a never` has no override at all.** Codex rejects a repeated
   flag (probe: `codex -s read-only -s workspace-write --version` → `error: the argument '--sandbox <SANDBOX_MODE>'
   cannot be used multiple times`; the same for `-a`). So `agents.kinds.codex.args` cannot change `-s` or `-a`, because
   obor always passes them first (`kinds/codex/kind/start.go:21,57-63`). The kind drops `-s` only when the project's
   `.codex/config.toml` sets a top-level `sandbox_mode`. Nothing drops `-a never`: the kind reads no `approval_policy`,
   and Codex ranks a CLI flag above its config file. `-c sandbox_mode=…` in the args does not drop `-s` either (only
   the project file counts, `start.go:58`). Which of the two values Codex then applies was not probed.
2. **Claude's `--permission-mode auto` sits in `internal/config` (`models.go:69-71`), outside the kind, and is passed
   unconditionally.** This breaks the 11-08 rule ("a policy flag is passed only when the start dir's committed CLI file
   does not set its key"): `.claude/settings.json`'s `permissions.defaultMode` cannot win, because the CLI flag outranks
   the settings file. Repeating the flag in `agents.kinds.claude.args` happens to work: Claude validates each copy
   (probe: `--permission-mode auto --permission-mode bogus` fails on `bogus`), and commander takes the last one. That
   override is undocumented and nothing tests it.
3. **agy's `agentMode` and lane `toolPermission` have had no override path since 11-30** (`kinds/agy/kind/settings.go:59-62`,
   both unconditional). The 11-24 decision says "a project's override that names the key wins". The override file it
   relied on (`.obor/agy/settings_override.json`) was deleted on 11-30, and agy has no project settings file. Any
   change here today needs an obor release.
4. **A model id in code is already stale.** `StarterModels` (`internal/setup/models.go:23`) and `UpgradeModels`
   (`internal/config/models.go:37`) both have `sol → gpt-6.1-sol`, while obor-kit's own config runs `gpt-6.2-sol`. The
   two lists are identical twins (AGENTS.md: one owner per helper). `UpgradeModels` should be the frozen list of names
   that used to be built in.
5. **Effort names are in code, and config validation refuses any other.** Each kind has an `efforts` list
   (`claude kind.go:33`, `codex kind.go:36`, `opencode kind.go:84`, `agy kind.go:48`, `pi kind.go:53`). A CLI release
   that adds an effort fails nightly CC-S1 (`tests/conformance/static.go`) and needs an obor release before anyone can
   use it.
6. Side finding: `agents.Context.TTL` is parsed by every kind and carried over the protocol (`agents.go:443`,
   `plugin/calls.go:532-539`), but nothing reads it. Codex's hardcoded `"30m"` (`kinds/codex/kind/turn.go:74`) is
   dead data. Delete it, or use it.

Design note for the lead: `docs/design.md:178` says "Per-kind defaults live in the plugin". Moving the start flags to
config changes that sentence (lead-owned). The tasks below need it changed first.

## Rules used for "where it lives"

- **A: `agents.kinds.<kind>.args`** (an existing key) is for a flag that applies to every agent of a kind, the lead
  included. Rules: code holds no runtime value; `obor init` writes it; `obor setup agents` fills it on upgrade.
- **B: the CLI's own project file** (`.claude/settings.json`, `.codex/config.toml`, `opencode.json`, `.pi/settings.json`)
  is for a setting every agent, the lead and humans included, should get. Caveat: Codex loads the project's `.codex/`
  only in a trusted project (`docs/research/agent-project-config.md:79`). So B cannot carry Codex's sandbox or approval
  policy: an untrusted lane would silently fall back to Codex's defaults.
- **C: stays in code.** C1: obor's own wiring (its MCP server, its hooks, the env and cwd its server sees). C2: safety
  that must not be switched off by mistake (the guard's hooks, the lane MCP policy, the headless-run deny, the tool
  tables that fail closed). C3: parsing of a format obor reads (transcripts, screens, errors). C4: obor's policy for a
  class of roles (trim for non-lead agents, no subagents for worker, drive and integrator, strict MCP for lanes). No
  config key can say "non-lead only", and the owner rejected new settings shapes on 11-10 and deleted the override
  files on 11-30. C4's escape hatch today: a key the project's CLI file sets wins over obor's (Claude's `merged`,
  Codex's `left`), at the cost of applying to the lead too.

**Upgrade fill (A).** This follows 11-21 (`UpgradeEntries`/`KindFills` → `config.MigrateModels` in `obor setup agents`,
`internal/setup/models.go:71`; the release's UPGRADE guide runs it and commits `.obor/config.json`). Add a seed list in
code that only `setup` reads, as `UpgradeModels` is today: `config.UpgradeKindArgs`. Fill rule: for each kit kind with a
model in `agents.models`, write `agents.kinds.<kind>.args` = the seed **only when the `args` key is absent**. Do not
key the fill on a flag being missing: a project that deliberately removed a flag would get it back on every
`obor setup agents`, whereas `"args": []` says "none" and survives. `obor init` writes the same seed for each kind
whose CLI is on PATH (as `initModels`). The config has no version-keyed migration (`ShapeVersion` is only validated),
and none is needed with this rule.

**Is it safe when the key is missing (code holds none)?** For every A item below, yes in the security sense: the CLI's
default is stricter. Claude falls back to `manual`; Codex to a read-only sandbox (untrusted) or on-request approvals;
OpenCode without `--auto` prompts; Codex with its update check on shows the update menu. Operationally it is not fine:
an unattended agent sits on a prompt. Claude and Codex show it as blocked (needs-you). agy's and pi's dialogs show as
idle (`agents.go:337`, pi `kind.go:55-56`), which is a silent stall. So pair each move with a `config validate` WARN
"agents.kinds.<kind>.args absent: run obor setup agents" for each kind with a model.

## Per-CLI values

Changed by: CLI = a CLI release, M = a new model, O = the owner's preference.

### Start flags and settings

| # | file:line | value | changed by | lives | why |
|---|---|---|---|---|---|
| S1 | `internal/config/models.go:69-71` (`KindBaseArgs`) | claude `--permission-mode auto` | O, CLI (mode names) | **A** `agents.kinds.claude.args` | Permission policy, the same for every Claude agent (lead too). Missing → `manual` (safe, blocks). Delete `KindBaseArgs`; its comment's "kind's base args" goes too. |
| S2 | `kinds/codex/kind/start.go:21` (`FixedArgs`) | codex `-s workspace-write` | O, CLI | **A** `agents.kinds.codex.args` | Sandbox policy. Must leave the code in the same change, or Codex exits on the repeat (headline 1). Keep the project-file rule: a top-level `sandbox_mode` drops `-s`/`--sandbox` from the args (the kind already edits args, as `withEffort` does). Missing → Codex's default (stricter). |
| S3 | same | codex `-a never` | O, CLI | **A** `agents.kinds.codex.args` | Approval policy. Today there is no override at all. Add the matching project-file rule: a top-level `approval_policy` drops `-a`/`--ask-for-approval`. Missing → on-request (blocks, visible). |
| S4 | same | codex `--no-daemon` | CLI | **C1** | Without it, obor's MCP server takes the daemon's env and cwd, not the lane's: wrong identity for the guard (C2 too). |
| S5 | `kinds/codex/kind/start.go:84-86` | codex `-c check_for_update_on_startup=false` | O, CLI | **A** `agents.kinds.codex.args` | The kind already yields when the args or the project file set the key. Move = delete the code lines and add the seed. Missing → the update menu blocks a fresh start (a stall; observed before, `docs/observations.md`). |
| S6 | `kinds/codex/kind/start.go:87-95` | `-c mcp_servers.obor.*`, `default_tools_approval_mode="approve"` | CLI (key names) | **C1** | obor's MCP registration. Without the approve mode, every obor tool fails under `-a never`. |
| S7 | `kinds/opencode/kind/kind.go:180` (`FixedArgs`) | opencode `--auto` | O, CLI | **A** `agents.kinds.opencode.args` | Permission grant. The kind already drops a FixedArgs flag the args repeat, so the move is trivial. Missing → prompts (blocks). |
| S8 | same | opencode `--standalone` | CLI | **C1** | Same reason as S4: commands and obor's server run in the pane's env and cwd. |
| S9 | `kinds/pi/kind/kind.go:57` (`fixedArgs`) | pi `--approve` | CLI | **C1** | Trust for this run. Without it, pi shows its trust dialog, which herdr shows as idle (a silent stall), and `--list-models` misses the project extensions' providers (`models.go:43`). |
| S10 | `kinds/pi/kind/kind.go:243` | pi `-e <kit>/pi/obor.js` | CLI | **C1 + C2** | The guard's hook transport. |
| S11 | `kinds/claude/kind/start.go:63-64` | `--strict-mcp-config` on lanes | O (11-22) | **C2 + C4** | The lane MCP policy. Switching it off by mistake gives lanes the user's servers. |
| S12 | `kinds/claude/kind/start.go:78-81` | `--setting-sources project,local` + `--settings {file}` | CLI | **C1/C4** | How the trim works. The args already win (`hasFlag`). |
| S13 | `internal/config/models.go:328-330` (`LaunchOf`) | `remoteControlAtStartup:false`, `autoMemoryEnabled:false` (non-lead) | O, CLI (key names) | **C4**; the project's `.claude/settings.json` already wins per key | "Only the lead on the phone, only the lead keeps auto memory" is a role-class rule no config key can express. Note: this Claude-specific map is in `internal/config`, not `kinds/claude`. Move it into the kind with S1's task even though it stays in code. |
| S14 | `kinds/claude/kind/start.go:251-257` | user's `enabledPlugins` → false (non-lead) | O | **C4** | Trim policy (11-10). |
| S15 | `kinds/codex/kind/start.go:104,109,112` | `features.plugins`, `features.apps`, `skills.bundled.enabled`, `agents.enabled`, `skills.config` = false | O, **CLI** (`agents.enabled` replaced `features.multi_agent` with codex 0.172) | **C4**; the project file or `-c` args already win per key | The key names follow Codex. A renamed key's stopgap is `-c <new key>=false` in `agents.kinds.codex.args`, which applies to the lead too. Nightly static conformance should check these keys as it does `static.go:298`'s four. |
| S16 | `kinds/codex/kind/start.go:155-175` | user MCP servers `enabled=false` on lanes | O (11-22) | **C2 + C4** | The lane MCP policy. |
| S17 | `kinds/opencode/kind/kind.go:61,218-224` | `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` (trim), `OPENCODE_CONFIG_CONTENT=""` (lane) | O, CLI | **C4 / C2** | Trim policy and the lane MCP policy. |
| S18 | `kinds/opencode/kind/config.go:54-58,85-97` | generated `mcp.servers.obor`, `plugins`, user servers `disabled` | CLI | **C1 + C2** | Wiring and the lane policy. |
| S19 | `kinds/agy/kind/settings.go:62` | agy `agentMode: "auto"` (every agent) | O, CLI | **owner decision**, see D1 | No home today: agy has no project file, and the override file is gone. |
| S20 | `kinds/agy/kind/settings.go:59-61` | agy `toolPermission: "always-proceed"` (lanes) | O (11-24) | **C4** unless D1 | Lane-only, so `agents.kinds.agy.args` (every start) cannot carry it as it stands. |
| S21 | `kinds/agy/kind/settings.go:18-22,68-76,84-86` | `mcp(obor/*)`, `command(obor)`, `read_file(<kit>/templates)`, `trustedWorkspaces` | CLI (rule syntax) | **C1** | obor's own tools, role texts and the lane's trust. |
| S22 | `internal/project/identity.go:26-27` | scrub `CLAUDECODE`, `CLAUDE_CODE_*` before a pane | CLI | **C2** | "A Claude started in a server that holds them takes its parent's permission mode." Claude-specific knowledge outside the kind. A kind manifest field could carry it later (not config). |

### Models and efforts

| # | file:line | value | changed by | lives | why |
|---|---|---|---|---|---|
| M1 | `internal/setup/models.go:16-25` (`StarterModels`), `:29-33` (`StarterDifficulty`), `:41-43`, `:89` | init's seed models, levels, the pi hint, fallback `opus` | M | **stays (init seed)**; fix `sol` → `gpt-6.2-sol` | Only `obor init` reads it, and a running project reads only `agents.models` (11-21). Any seed must ship with the kit: moving it to `templates/` is still a release. |
| M2 | `internal/config/models.go:30-39` (`UpgradeModels`) | the former built-ins | none (historical) | **stays, frozen** | It should list what the old built-in table held, so it must not follow `StarterModels`. Today it is a byte-identical twin, stale `sol` included. Say "frozen" in its comment, so a starter bump does not change upgrade fills or the refusal's paste text (`UnknownModel`). |
| M3 | efforts: `claude kind.go:33`, `codex kind.go:36`, `opencode kind.go:84`, `agy kind.go:48`, `pi kind.go:53` | the effort names each kind accepts | CLI, M | **code list as a hint; an unknown effort becomes a WARN, not a refusal** (preferred), or `agents.kinds.<kind>.efforts` replacing the list (new key under an existing object) | The CLI is the authority (pi's model check already works this way, `kinds/pi/kind/kind.go:186-190`). Claude and pi reject an invalid level at start (commander choices, pi's list), which is visible. agy is checked live against `agy models`. OpenCode starts the model's default for an unknown variant, as it does today for per-model gaps. Keep nightly CC-S1 as the prompt to update the hint. |
| M4 | `kinds/codex/kind/kind.go:33-36` comment | "luna tops out at max" | M | stays (per-model limits not checked) | Documented, no gate. |

### Version gates

| # | file:line | value | lives | why |
|---|---|---|---|---|
| V1 | `pi/verified-version` (1.7.0), `pi/obor.js:105,186-200` | warns once when the running pi differs | **stays** | It states what the kit was verified on, which changes only with a re-verified kit (a release by definition). Warn only, no gate. |
| V2 | `internal/hc/client.go:39`, `internal/herdrapp/client.go:28` | `MinVersion` 0.1.21 / 0.1.16 | **C1** | Terminal protocols obor speaks, not agent CLIs. |

### CLI subcommands, screens, parsing knobs (all C3, plus C2 where it says)

| file:line | value | note |
|---|---|---|
| `kinds/claude/kind/kind.go:117-120`; `kinds/codex/kind/kind.go:121`; `kinds/opencode/kind/kind.go:165`; `kinds/agy/kind/kind.go:151` | quit `/exit` / `/quit`, `second_enter`, `clear_input`, Claude's `Exit and stop tasks` dialog regex | Drives the terminal. The project stopgap for a broken one is a replacement plugin kind (`agents.kinds.<kind>.plugin` with a non-kit path, `config/models.go:105-115`). |
| `kinds/codex/kind/kind.go:122-125`; `kinds/opencode/kind/kind.go:166-167`; `kinds/agy/kind/kind.go:152-155`; `kinds/pi/kind/kind.go:61-68,166-169`; `kinds/claude/kind/kind.go:120` | headless subcommands, `value_opts`, short opts | **C2**: the guard's headless-run deny parses with these. A config entry that adds a value option could make the guard skip the word that is the subcommand (a bypass). Project stopgap for a new headless form: `rules.deny_commands`. |
| `opencode/obor.js:126,132,137,242`; `pi/obor.js:101`; `kinds/agy/kind/hook.go:91-101` | transport tool tables (pass / map / deny) | **C2**: fail closed. An unknown tool is a named deny, never a pass, and a config "pass" entry would be a guard switch. Cost: a CLI's new tool is denied until a release. |
| `kinds/codex/kind/kind.go:43`; `kinds/agy/kind/kind.go:129`; `internal/agents/agents.go:337` | not-ready and trust screen regexes | Screen text. |
| `kinds/claude/kind/kind.go:220-225`; `kinds/codex/kind/turn.go:182-187`; `kinds/agy/kind/kind.go:618`; `kinds/pi/kind/turn.go:111-118`; `opencode/obor.js:394-409`; `pi/obor.js:112-120`; `internal/agents/agents.go:912-915` | limit error names, reset regexes, Anthropic reset header names | Error and transcript formats. |
| `kinds/*/kind` `TranscriptGlob`s; `kinds/agy/kind/settings.go:12`; `kinds/agy/kind/kind.go:156`; `kinds/codex/kind/start.go:198` | paths in the agent's home | Layout obor reads. Claude, Codex and OpenCode honour the CLI's own relocation env (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `XDG_CONFIG_HOME`), which is the native knob. |
| `kinds/codex/kind/kind.go:40` | `installFiles` for the quarantine check | Warning plus refusal. A new package binary is missed until a release (no false refusal). |
| `internal/guard/prompt.go:228` (`autoContinue`) | Claude's auto-continue sentence | The format of a prompt obor classifies. |

### Timeouts and intervals tied to a CLI (all C1)

`kinds/agy/kind/hook.go:53,56` (25 s / 30 s: agy's own hook cap; obor writes the 30 into the native `.agents/hooks.json`,
the right place). `kinds/agy/kind/kind.go:379`, `kinds/pi/kind/models.go:32` (`modelsLimit` 4 s, under the start call's
5 s). `kinds/agy/kind/deliver.go:42` (2.5 s). `opencode/obor.js:118`, `pi/obor.js:75` (15 s, derived from
`internal/app/wire/client.go:119-125`'s deadlines). `internal/launch/versions.go:17` (3 s). Each is bounded by
another obor bound, so a config value could break that arithmetic.

### Rate-limit and context numbers

`agents.handoff_tokens` is already config (`internal/config/config.go:882-891`: a code default of 500000, key
optional). It is the precedent for "a code default plus an optional key" where a missing key must still work. Codex's
TTL `"30m"`: dead (headline 6). No other context or limit number is hardcoded per CLI.

## obor's own tunables (lower priority)

Several of these are deliberate: their comments say "a constant, no config key" (`disk.go:13`) and "Constants, not
config" (`needs.go:21`), and 11-30 says "what an agent can do itself needs no knob". No config object fits them
(`nightly` is the closest, and none of them is nightly). Recommendation: keep them in code. If the owner wants any as
config, the owner-facing ones are marked ★.

| file:line | value | note |
|---|---|---|
| `internal/app/idle.go:39` ★ | `idlePingAfter` 30 m | ping on an unacknowledged idle |
| `internal/app/idle.go:42` | `idleSettle` 1 m | an empty pipeline before the idle line |
| `internal/app/idle.go:45` ★ | `ownerWaitMax` 12 h | |
| `internal/app/needs.go:17` ★, `:23-24` ★ | `msgWait` 24 h; `needsAgain` 30 m, `needsAgainEvery` 60 m | the needs-you repeat |
| `internal/app/stopwake.go:38-40` ★ | `wakeAfter` 2 m, `wakeEvery` 30 m, `wakeAlarm` 30 m | `stillStopped` (`:42`) hardcodes "30m" in its text and is also matched as a suffix (`:164`). If `wakeAlarm` ever becomes config, the text must be derived, and the suffix match must change with it. |
| `internal/app/serve.go:17,20` (`app.go:42`), `internal/app/brief.go:101` | watchdog `Idle` 10 m, `Gone` 1 m, `goneAfter` 1 m | stall detection |
| `internal/app/workerstart.go:25`, `internal/app/loop.go:574` | 30 s settles | herdr's startup bound |
| `internal/app/disk.go:14,17` ★ | `diskLow` 5 GiB, every 3 m | per machine more than per project |
| `internal/app/versions.go:20`, `jobs.go:16`, `follow.go:46`, `nightly.go:29` | 10 m, 5 m, 30 m, 10 m | |
| `internal/app/port/terminal.go:220-228` | stop 30/20/10 s | `OBOR_RESTART_WAIT` already overrides, capped |
| `internal/checks/checks.go:174`, `internal/run/slots.go:46`, `internal/checks/gitlock.go:28-29` | 900 s, 900 s, 60 s | |
| `internal/app/review.go:52`, `worktext.go:66`, `wire/status.go:175`, `loop.go:673` | caps 100 files, 12 KiB, 300 chars, 32 steps | |

## Owner decisions this needs

- **D1 (agy).** Option a: S19/S20 stay in code (accept a release per agy change). Option b: the agy kind takes a
  `--settings <json or path>` from `agents.kinds.agy.args` and lays it over obor's policy keys (`agentMode`,
  `toolPermission`), keeping obor's wiring entries (S21) appended after. That uses agy's own flag and format, but it
  brings back a project layer for agy, which 11-30 removed with the override file. With b, `agentMode` moves to the
  seed. `toolPermission` is lane-only, so under b it would apply to every start, or a lead and roles would have to
  ignore it (11-22: the lead never takes it).
- **D2 (C4 items: S13, S15, S17, S20).** Confirm that the role-class trim and no-subagent keys stay in code (11-10,
  11-30), with the project's CLI file as the stopgap. The alternative is a role-scoped shape the owner rejected on 11-10.
- **D3 (M3).** Effort check: WARN plus pass-through (preferred), or a new `agents.kinds.<kind>.efforts` key.

## Design concerns

- Claude-specific policy lives in `internal/config` (S1, S13) and `internal/project` (S22). The design says per-kind
  defaults live in the plugin, and Codex and OpenCode already keep theirs in the kind. Whatever D-choices are made, S1
  and S13 belong in `kinds/claude`.
- The Claude kind ignores `no_subagents` (`kinds/claude/kind/kind.go:36-58` has no such field), so a Claude worker keeps
  its subagent tool, while `docs/design.md:180` says "the kind's switch below removes their tools" and lists no Claude
  switch. This is either an intended gap (say so in design) or a missing `--disallowedTools`/settings entry. It is out
  of this survey's scope; flagged as a doc/code gap.

## Candidate → files → proposed task (grouped by files; per-CLI start flags first)

| candidate | files | proposed task |
|---|---|---|
| S1, S2, S3, S5, S7 (+ the seed, fill, init, WARN) | `internal/config/models.go`, `kinds/claude/kind/start.go`, `kinds/codex/kind/start.go`, `kinds/opencode/kind/kind.go`, `internal/setup/models.go`, `internal/config/validate.go`, `docs/design.md:168,178`, `docs/agents/kind-protocol.md:154`, the next UPGRADE guide | **T-A: Per-CLI permission and sandbox flags move to `agents.kinds.<kind>.args`.** Delete `KindBaseArgs`; drop `-s`, `-a` and the update check from Codex's `FixedArgs` and `--auto` from OpenCode's (keep `--no-daemon`, `--standalone`, `--approve`). Add a `config.UpgradeKindArgs` seed read by `obor setup agents` (fill only when `args` is absent) and by `obor init` (kinds on PATH). Add a validate WARN for a kind with a model but no `args`. The Codex kind drops an args `-s`/`-a` when the project's `.codex/config.toml` sets `sandbox_mode`/`approval_policy`. One change, since Codex exits on a repeated flag. Unit tests: the start argv per kind with the config args, the fill on an absent key, no fill on `[]`. Design text first (lead). |
| S13 (relocation only) | `internal/config/models.go:326-331`, `kinds/claude/kind/start.go` | **T-B: Claude's non-lead settings move into the Claude kind** (still code, C4): the kind sets them on `trim_user`, and `LaunchOf` passes none. It can ride with T-A. |
| S19 / S20 | `kinds/agy/kind/settings.go`, `kinds/agy/kind/kind.go:211-215` | **T-C (after D1=b): agy takes `--settings` from its args**, merged over obor's policy keys; `agentMode` joins the seed. |
| S15 keys | `tests/conformance/static.go:298` | **T-D: nightly static conformance checks Codex's trim and subagent keys** (`features.plugins`, `features.apps`, `skills.bundled.enabled`, `agents.enabled`, `skills.config`) as it checks the four keys today, so a rename shows up the night it ships. |
| M3 | `kinds/*/kind` (efforts), `internal/agents` (`CheckEffort*`), `internal/config/models.go:277-300` | **T-E (after D3): an effort outside a kind's list is a WARN, and the start passes it to the CLI.** |
| M1, M2 | `internal/setup/models.go:23`, `internal/config/models.go:30-39` | **T-F (cheap): starter `sol` → `gpt-6.2-sol`; mark `UpgradeModels` frozen** (comment) so the twins stop moving together. |
| headline 6 | `internal/agents/agents.go:439-443`, `internal/agents/plugin/calls.go:532-539`, `kinds/{claude,codex}/kind`, `docs/agents/kind-protocol.md` | **T-G (cheap): delete `Context.TTL`** and the Codex `"30m"`, or name the reader that needs it. |
| stopwake text | `internal/app/stopwake.go:42,164` | No task unless `wakeAlarm` becomes config (then the text is derived from it). |
