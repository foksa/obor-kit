# pi parity: what pi lacks against obor's other kinds

Question (lead, 11-29): what does pi (`kinds/pi`, `pi/obor.js`) still lack compared with claude, codex (compiled)
and opencode, agy (kit kinds), so that pi can run as the lead and as every role agent (advisor, reviewer, researcher,
integrator, deep dive), not only as a worker? Owner 11-29: pi should have every feature the other harnesses have.

## Answer

The core does not care which kind runs the lead or a role. Every lead and role path reads the kind through `Caps` and
the protocol calls, not by name, and pi answers all of them: inbox, hook answers, context for the handoff reminder,
reset for the limit wake, the stop recipe and the skill-file first prompt. Nothing outside T-1656 stops a pi lead or
role from working.

- **The one blocker is resume** (T-1656, in progress). `obor restart` without `--fresh`, a restore after a crash, and
  a role restarted before its first brief all resume.
- **Nothing proves a pi lead or role live yet.** PI-L1..L7 start a worker only (`tests/conformance/live_pi.go:3-12`).
  No kind has a live lead row, but pi is the only kind with no human-run lead history.
- **Small functional gaps:**
  - On an Anthropic usage limit, obor never learns pi's reset time, so serve falls back to its 30-minute wake.
  - The start does not check a model id against pi's own model list (agy's start does).
  - A `provider/id:level` model id is not read.
  - The session gets no display name (Claude's does).
- **Doc gaps:** the lead skill names only Claude's `/clear` (pi's is `/new`). `skills/lead/agent-setup.md`,
  `templates/agents/gotchas.md`, `docs/design.md` and `AGENTS.md` have no pi lines.

The table below has one row per capability. "Source" means verified by reading obor's or the installed pi 1.7.0's
code. No live pi run was needed: every question below was answered from source, and the open ones are listed under
"Not verified".

## The capabilities

Paths without a prefix are in this repo. `pi:` is the installed pi:
`~/.pi/agent/install/releases/1.7.0/node_modules/@earendil-works/<pkg>/dist/…`.

### Manifest (`describe`)

| Capability | claude / codex / opencode / agy | pi today | Gap | Fix (size, files) |
|---|---|---|---|---|
| `status` | terminal / transcript / terminal / terminal | terminal (`kinds/pi/kind/kind.go:143`); herdr detects pi panes (pi-probes P8) | no | — |
| `caps.hooks` | native / none / plugin / plugin | plugin: the extension (`kind.go:144`, `pi/obor.js:1-21`) | no | — |
| `caps.inbox` | yes / no / yes / yes (`sent`) | yes: per-session socket (`kind.go:144,155`, `pi/obor.js:197-289`) | no | — |
| `caps.hook_answers` | yes / no / yes / yes | yes (`kind.go:144`; prompt context `pi/obor.js:583-604`, stop block `608-620`) | no | — |
| `caps.resume` | yes (all four) | yes, but `--session <id>` exits when the session has no file yet, or asks to fork one made under another cwd (`kind.go:211-213`) | **yes** | T-1656 (in progress; do not reopen) |
| `caps.skills` (first prompt is a slash command) | claude only (`/obor:lead`) | skill-file prompt `read <kit>/skills/lead/SKILL.md and follow it` (`internal/roles/roles.go:222-232`), the same as codex, opencode and agy; session-start names the file (`internal/guard/session.go:155-161`) | no (only claude has it) | — (pi's `/skill:<name>` would need `--skill <kit>/skills/lead` and a non-`/obor:` prefix in `Caps.Skills`; no gain) |
| `caps.sessions`, `named_session` | claude NamedSession; codex Sessions; opencode, agy neither | neither | no | (whether `--session-id` makes pi NamedSession is T-1656's scope) |
| `caps.project_plugin` | claude only | — | n/a | — |
| `caps.model_arg` | opencode, agy | yes (`kind.go:144`) | no | — |
| `caps.version_var` | opencode only (version in a lane's plugin marker, `internal/guard/session.go:104-110`) | none: pi exports no version variable to the extension's env (source: only `PI_MODEL`, `PI_PROVIDER`, `PI_SESSION_*` in its bash env) | minor (cosmetic, lanes only) | the extension could pass its own variable to session-start (S: `pi/obor.js`, `kind.go`); not worth a task |
| `caps.app` | `claude-code` / — / — / `antigravity` | `pi`: pi 1.7.0 reports OSC 7501 status (`pi-tui/dist/terminal.js`; corrected after the v0.48.1 deep dives), and `agents.ByApp` maps `pi` by name | no | — |
| `efforts` | per kind | `off minimal low medium high xhigh max` (`kind.go:41`) | partly | a model id written `provider/id:level` (pi's own form, `pi --help`) keeps the suffix in `--model` and is not read as the effort (`kind.go:222-245`): S, `kinds/pi/kind/kind.go` |
| `vars`, `env` | per kind | `OBOR_PI_RESUME`; `HOME` (`kind.go:146-147`) | no | — |
| `stop` | per kind | `/quit`, `ctrl+u` (`kind.go:148`) | no | — |
| `headless` | per kind | `always` + `except`, `-p`, `--mode`, config subcommands, multi-letter short opts (`kind.go:149-153`) | no | — |
| `transcript` | per kind | `${HOME}/.pi/agent/sessions/*/*_{sid}.jsonl` (`kind.go:175`); the session-start event carries the real file (`pi/obor.js:422`) | no (see "Not verified": a user `sessionDir`) | — |
| `not_ready` | codex, agy have one | none: `--approve` skips pi's only startup dialog (`kind.go:43-45`) | no | — |
| `typed` | — | false (inbox) | no | — |
| `mcp_lane` | per kind | `-e {kit}/pi/obor.js` registers `obor mcp` (`kind.go:156-157`, `pi/obor.js:412`) | no | — |
| `project_warnings` | claude, codex, opencode (`ProjectWarnings`) | none | minor | could warn about a project `.pi/mcp.json` server, which pi loads but the guard denies to a lane (not in `.agents/mcp_config.json`). S, `kinds/pi/kind/`; optional |
| `override_files` | all four | none | no | decided 2026-11-28 (keep the user's extensions); BACKLOG "pi override, only if wanted" |

### Calls

| Capability | claude / codex / opencode / agy | pi today | Gap | Fix (size, files) |
|---|---|---|---|---|
| `start` argv/env | per kind | `--approve -e <ext> [rest] --model --thinking [--session] -- <prompt>`, `OBOR_PI_RESUME` (`kind.go:182-218`) | resume only | T-1656 |
| `start` `trim_user` | claude, codex, opencode trim; agy partly | ignored | no | decided 2026-11-28 |
| `start` `strict_mcp` | claude, opencode hide the user's MCP servers | ignored; the guard denies undeclared servers per call (`docs/agents/kind-protocol.md:239-244`) | no | as decided in pi-probes "What does not fit" |
| `start` `overrides` | all four | ignored | no | decided |
| `start` `write_dirs` | codex, agy (`--add-dir`) | ignored: pi has no write sandbox, and the guard enforces the role's writes | no | — |
| `start` session name (`Start.Name`) | claude `--name "<project> <agent>"` | not sent: the plugin bridge's start request has no `name` (`internal/agents/plugin/calls.go:162-165`); pi has `--name` | minor (cosmetic) | S: `internal/agents/plugin/calls.go`, `docs/agents/kind-protocol.md`, `kinds/pi/kind/kind.go` |
| effort check (`check: true` + args, effort) | all answer it | answered: effort against the 7 levels, `provider/id` required (`kind.go:188-195`) | no | — |
| start check against the CLI's live data | agy: model + effort against `agy models`, last good list cached (`kinds/agy/kind/kind.go:183-230`) | none: a mistyped model id fails only when pi starts | **yes** | M: `pi --list-models [search]` (an `except` form, no agent runs), cached as agy's is; `kinds/pi/kind/kind.go` + a new file beside it |
| `install` | per kind | `mcp: {where: start}` (`kind.go:115`) | no | — |
| `turn last` | codex, opencode, agy, pi | `turn.go:53-80` | no | — |
| `turn session` | codex, pi | `turn.go:42-48` | no | — |
| `turn context` | all | last assistant usage, input + cacheRead + cacheWrite (`turn.go:86-106`); `ttl` "" (only claude sets one, and no core code reads it) | no | — |
| `turn reset` | all | the provider's error text: limit words, a clock or epoch, or "Try again in ~N min" (`turn.go:111-141`) | partly, see stop-failure | — |
| `deliver` | claude, opencode, agy | one JSON line to the socket (`kind.go:164-171`) | no | — |
| `not-ready` call | — | — | n/a | — |

### Hooks (`pi/obor.js`)

| Capability | claude / codex / opencode / agy | pi today | Gap | Fix (size, files) |
|---|---|---|---|---|
| pre-tool-use | claude, opencode, agy | `tool_call` (`pi/obor.js:530-555`): bash, write, edit, `mcp__*` mapped; read, ls, codemode, tool_search pass; grep, find and any unknown tool go as `unguarded` (`85-89`, `148-163`), so a lead or role uses `grep` through bash | no (design choice) | — |
| session-start | all hook kinds | once per session id, inbox bound first (`pi/obor.js:489-502`, `557-563`); after pi's `/new` the runtime reloads the extensions (pi: `pi-coding-agent/dist/main.js:663-700`, `core/agent-session-runtime.js:166-190`), so the new session runs it too: the lead's `/clear` equivalent. The `source` field is "resume" only for `OBOR_PI_RESUME`, but `internal/guard/session.go` never reads it | no | — |
| user-prompt-submit, the handoff reminder past `agents.handoff_tokens` | claude, opencode, agy | `before_agent_start` and busy `input` (`pi/obor.js:567-604`) → `internal/guard/prompt.go:138-157`, which reads the context through pi's `turn context` | no (not run live for a lead) | proof: the live row below |
| stop (block → continuation, `stop_hook_active`) | claude, opencode, agy | `agent_before_settle` (`pi/obor.js:608-620`) | no | — |
| Escape (abort) | claude: Stop not fired on an interrupt | `agent_before_settle` skipped on abort (pi: `core/agent-session.js:1530`); a brief's done comes from the pane's status (`internal/app/brief.go:138-143`) | no | — |
| stop-failure | claude (native), opencode, agy | `agent_settled` with `stopReason: "error"` → `error: "unknown"`, `error_details` the errorMessage (`pi/obor.js:634-643`) | **yes (reset)** | see next row |
| rate-limit wake (serve wakes a stopped worker or role 2 min after the reset, `skills/lead/commands.md:225-237`) | claude: the reset is in its error text; codex: "Try again in ~N min" | limit found by `limitRE` (`turn.go:111`). An Anthropic 429's errorMessage is the SDK's `429 {json}`, which names no reset (pi: `pi-ai/dist/api/anthropic-messages.js:811`), so the reset is unknown and serve wakes every 30 min. pi gives an extension the 429's headers: `after_provider_response` fires on error responses too (pi: `anthropic-messages.js:526`, `pi-coding-agent/dist/core/sdk.js:232`) | **yes** | S–M: the extension keeps the last error response's reset header and puts it in `error_details` (plus the error's `type` in place of `"unknown"`); `turn.go` reads it. Files: `pi/obor.js`, `pi/obor.test.js`, `kinds/pi/kind/turn.go`, `kinds/pi/kind/kind_test.go`. Before writing it, check the header names and format (see "Not verified") |
| compaction | claude: last usage line; the others likewise | the context is the last assistant usage, as Claude's is; a compaction's end sends any wake it owes (`pi/obor.js:622-629`) | no | — |

### What the lead and roles need (`skills/lead/*.md`, `internal/launch`, `internal/app`, `cmd/obor`)

| Capability | claude / codex / opencode / agy | pi today | Gap | Fix (size, files) |
|---|---|---|---|---|
| `obor lead` (start, here or new tab) | generic (`cmd/obor/lead.go:145-152`) | same path | no | — |
| lead role text and first prompt | claude: `/obor:lead`; others: the skill file | skill file (above) | no | — |
| lines to the lead (`agents.LeadLines`) | inbox when live, else hook answers | both (`internal/agents/agents.go:527-535`) | no | — |
| handoff (`obor restart <you> --handoff`, fresh start with the handoff prompt) | generic; `HandoffPrompt` (`roles.go:238-248`) | fresh start + `/quit`: no resume needed | no | — |
| `obor restart` (resume), restore after a crash | resume | resume | **yes** | T-1656 |
| `obor brief` to a role, its "finished" line | inbox or typed; done when the pane is ready (`brief.go:138-143`) | inbox + wake (`pi/obor.js:448-472`) | no | — |
| role worktrees (reviewer, deep dive, integrator: `internal/roles/roles.go:66-72`) | — | the extension needs `.obor/config.json` at or above the cwd (`pi/obor.js:99-104`); it is committed here, so role worktrees have it | known | BACKLOG DD row 10 |
| role write limits | guard; codex/agy also sandbox | guard only (tool_call) | no | — |
| integrator's `job_next` | `mcp__obor__job_next` | the same name: the extension registers `obor`, exposure direct (`pi/obor.js:412`) | no | — |
| Claude-only lead features (Remote Control, auto memory, statusLine) | claude only | — | n/a (the CLI's, not obor's) | — |
| live proof of a lead / role | no kind has a lead row; PI-L1..L7 and the others are worker rows | worker only (`tests/conformance/live_pi.go:3-12`) | **yes (for the owner's goal)** | M: rows in `tests/conformance/live_pi.go` |
| docs | design.md has opencode and agy sections (`docs/design.md:23-24,170-192`); agent-setup.md has Claude, Codex and OpenCode rows | the word pi appears in none of `docs/design.md`, `skills/lead/SKILL.md`, `skills/lead/agent-setup.md`, `skills/lead/commands.md`, `templates/agents/gotchas.md`; `AGENTS.md:100,110` list kinds without pi; `SKILL.md:3,25` name only "Claude's `/clear`" | **yes** | S: docs task (design.md and AGENTS.md are lead-owned) |

## Not verified

- **The Anthropic 429 reset headers in pi.** Not verified: which header pi's error response carries (API key:
  `anthropic-ratelimit-*-reset` as RFC 3339, `retry-after` in seconds; a subscription's `unified-reset` as epoch) and
  whether `after_provider_response` runs before the `agent_settled` that reports the stop. Source shows the hook fires
  on error responses. A real 429 is not cheap to trigger: probe with a stub provider, or a fake `onResponse` in the
  extension's tests, plus one real header read from a normal response (`after_provider_response` on a 200 gives the
  same names).
- **pi retries a 429 by itself** (`retry.maxRetries`, `baseDelayMs`; pi: `core/settings-manager.js:718-725`,
  `core/agent-session.js:1613`). So stop-failure comes only after pi's own retries; the defaults were not read.
- **A user `sessionDir` setting or `PI_CODING_AGENT_SESSION_DIR`** moves sessions off the manifest's glob. The
  session-start event's `transcript_path` is still right; only a lookup by glob (`project.TranscriptOf`, when a record
  has no path) would miss. Not probed.
- **A pi lead end to end**, not run: `/new` rerunning session-start (known from source only), the handoff reminder, and
  the hook-answer path with the inbox socket gone. The live row below would run all three.

## Tasks, one per disjoint file set, in the order they unlock a pi lead or role

0. **T-1656** (in progress): resume. Files: `kinds/pi/kind/kind.go`, `docs/agents/kind-protocol.md`. Gate for
   restart, restore and a role restarted before its first brief.
1. **Live proof of a pi lead and role.** File: `tests/conformance/live_pi.go`. Size: M. After T-1656.
   - A lead start (`OBOR_ROLE=lead`, the skill-file prompt): session-start's role-text line; with a tiny
     `agents.handoff_tokens`, the handoff reminder in the prompt context; with the inbox socket removed, a line through
     the hook answers; `/new` runs session-start again.
   - A reviewer start: its write outside the reviews dir denied.
2. **Docs for pi as lead and role.** Files: `skills/lead/SKILL.md` (`/new` beside `/clear`),
   `skills/lead/agent-setup.md` (pi rows: `.agents/skills`, `.agents/mcp_config.json` through the extension,
   `.pi/settings.json`), `templates/agents/gotchas.md` (a pi section). Size: S. Independent; can run beside 1. The
   lead's own edits go alongside: `docs/design.md` (a "pi lanes" section like agy's) and `AGENTS.md:100,110` (pi in
   the conformance and setup-mcp lists).
3. **Limit reset from pi's response headers.** Files: `pi/obor.js`, `pi/obor.test.js`, `kinds/pi/kind/turn.go`,
   `kinds/pi/kind/kind_test.go`. Size: S–M. Gives a pi agent stopped on a usage limit the same reset wake as Claude
   (the extension also passes the error's type for `error`). Starts with the header check under "Not verified".
   `pi/obor.js` is also the file of BACKLOG DD rows 10 and 14, so fold this into either one, or run them in sequence.
4. **Start parity.** Files: `kinds/pi/kind/kind.go` and a new file beside it, `internal/agents/plugin/calls.go`,
   `docs/agents/kind-protocol.md`. Size: M. After T-1656, which edits the same files. Last, because none of it blocks a
   lead or role.
   - Check the model id against `pi --list-models`, cached as agy's list is.
   - Read a `provider/id:level` id's effort.
   - Send `name` to plugin kinds and pass it as pi's `--name`.
   - Optionally, `project-warnings` for project `.pi/mcp.json` servers a lane would be denied.

Not worth a task: `version_var` (pi exports none; cosmetic, lanes only).
