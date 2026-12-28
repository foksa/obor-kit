# obor-kit design (v2)

Lead-owned. Workers don't change this file; propose changes in `QUESTIONS.md`. The why and the flow are here; the
state, steps and crash classes are `docs/state-model.md`; packages and who imports whom are `docs/module-map.md`.
Hook facts (verified live: PreToolUse deny
works in auto mode; Stop fires with background tasks running and not on `/clear`; `OBOR_ROLE` reaches hooks; stdin
`cwd` follows the session; MultiEdit doesn't exist).

## What obor-kit is
A Claude Code plugin (`obor`) that lets any project run the lead / integrator / workers / reviewers swarm from
axis-alies in herdr panes: the lead skill, role texts, hooks (guards and the worker's `task_done`), commands (`serve`,
`dispatch`, `status`, `spec`, `drop`, `resume`, `send`, `brief`, …), templates (BACKLOG, decisions, task spec, AGENTS.md
section) and the role texts in `templates/agents/`,
read in place from the kit (projects keep only short `docs/agents/<role>.md` stubs with their specifics). Per-project specifics live in
`.obor/config.json` (committed) and `.obor/local.json` (per machine, gitignored).

## Constraints
- **Runtime deps: the obor Go binary (built, or fetched by `bin/obor`), git, jq, a terminal (herdr, hc or rex).**
  The only bash is the shim `bin/obor` and the git hooks (`githooks/`): macOS `/bin/bash` 3.2 and GNU bash 5, no GNU
  coreutils.
- **Hooks:** no-op when the project has no `.obor/config.json`; **no herdr calls, no network**; fast (< 200 ms
  typical; a timed-out PreToolUse hook does *not* block, so speed is part of correctness). They find the project via
  stdin `cwd` → `git rev-parse --git-common-dir`, never `CLAUDE_PROJECT_DIR` (stays at the session-start dir).
- Hooks cover Claude Code panes, OpenCode lanes (through its plugin, "opencode lanes" below), agy panes (through
  the kind's transport, "agy lanes" below), pi panes (through the kind's extension, "pi lanes" below) and Codex panes
  (through the start's own options, item 7 of the hooks below: the guard, the waits on the owner and a lead's lines);
  the integrator's review at accept (placement against
  `docs/module-map.md`) is the real control for every lane. The Edit/Write guard is a backstop, not a sandbox.
- No `git push`, ever, from any obor script (agents: only leads listed in `rules.may_push`).

## Change rules (owner 2026-11-05; docs/research/architecture-advice-fable.md)
1. **Nothing depends on an agent remembering.** Every step of a procedure has one guarantee:
   - **kernel**: exactly once, crash-safe (intent and result, replay, crash cuts): placing a task, submit, gate,
     publish, verdicts, drop and lane free, spec revs, job delivery, needs-you and its first notification, stops whose
     order against the lane's next use matters. A step is kernel when its order against another step is the
     guarantee, or a repeated or late run destroys work or moves main.
   - **rule**: serve recomputes the condition from current state on every pass and acts (a line, a brief, a stop, a
     prompt: one idempotent call); done when the action's effect shows in state; only a line records `did{key}`. No
     intent, crash class, replay case, claim or fold of its own. Its written failure mode: after a crash an action may
     run twice or one pass late. Each rule declares whether its condition needs a connected terminal's observation
     (`needs` in `internal/app/rules.go`): `needsTerminal` when it reads panes, agents or screens, or state that only a
     connected pass brings up to date; `needsNoTerminal` when the log, the store, the clock or the last full check
     decides it. Missing evidence is not evidence of an end, so with no terminal only the `needsNoTerminal` rules run
     ("With no terminal").
   - **refusal**: the verb every path to "done" goes through refuses until the step is done, naming the command;
     always paired with a rule or the kernel, never alone.
   - A step that needs judgment is a **standing obligation** (shown, lined, repeated, escalated) until the verb that
     carries it arrives; never a line sent once.
2. **A replacement deletes what it replaced**, in the same task, or the spec says why both stay and until which
   release.
3. **A spec names what it adds**: each state, step, verb, fact, `Message` field and config key, or none.
4. **No by-hand twin of an automated path**, unless a store shows it used within one release.
5. **A compat fold branch names its release**; at each release a census of every registered store deletes the
   branches with no records. A command that changes state is a serve call; a CLI does no multi-step work.
6. **Reviews** ask "what did this make redundant? name it or confirm it is gone" and "does it add a field or type
   that copies data another type already holds? name the owner type" (owner 11-05: a task had five shapes) and "does a client decide something from a state
   string that serve knows? then serve ships the predicate" (owner 11-05). On rule-tier steps a crash or
   interleaving finding counts only when a kernel guarantee breaks, and its fix goes to the integrator, not a reviewer
   round. No coverage-ratchet findings; a rule's test is one table (condition → action); deleting a mechanism is how
   tests are pruned.
7. **Readers while serve is down read a projection.** A hook or reader that needs serve's state when serve may be
   down reads a column serve projects (as the lanes table: serve rewrites it on every change), never a query that
   re-folds the `events` table (owner 11-05).

## Layout (plugin root)
```
.claude-plugin/plugin.json      manifest (name: obor)
skills/<name>/SKILL.md          lead (+ its side files review-brief.md, commands.md, agent-setup.md), setup → /obor:<name>
hooks/hooks.json                {"hooks": {...}} → `bin/obor hook <name>` per event
bin/obor                        CLI entry (on the Bash PATH of sessions with the plugin): obor <subcommand>; the one
                                bash shim: self-host, find the Go binary, exec it (see "Shipping the binary")
cmd/obor/, internal/            the Go binary (`make build` → dist/obor)
kinds/<kind>/                   kit plugin kinds (claude, codex, opencode, agy, pi), linked into the Go binary
opencode/                       OpenCode plugin (`obor.js`), loaded through `OPENCODE_CONFIG`
pi/                             pi extension (`obor.js`), loaded with `-e`
web/                            obor web Svelte source, built into `internal/web/dist`
macos/, linux/                  signed `obor.app` on macOS; desktop icons on Linux
githooks/                       pre-commit, pre-push (obor setup githooks)
templates/                      BACKLOG.md, decisions.md, task spec, agents/<role>.md (role texts, read in place), AGENTS.md section, config examples
mods/                           optional machine-wide plugins (e.g. `needs-you-telegram`)
tools/, scripts/                repo build, release and check helpers — not shipped
tests/                          Go probes (`go/`), conformance and release tests; unit/integration tests sit in
                                their packages
docs/                           this repo's own process — not shipped
```
Subcommands: `obor help` lists them. The integrator's verdicts (`accept`, `reject`, `resolved`,
`hold`, `sendback`) are MCP tools only, as are the worker's `job_next`, `task_done` and `merge_preview` (the lane's
work, uncommitted changes included, merged onto the target's head now by `git merge-tree`: clean or the conflicted
paths; read-only, the gate still decides); `obor mcp --desktop` serves the owner's desktop app five tools and no role
tools: `projects` (every running project of the machine with what `obor status --short` says of it (`at work` the
agents, `running` obor's own checks), its needs-you and the lead's owner wait, each project read at the same time
under its own bound; an unreadable one is one line saying why), `project_status` (that project's `obor status`),
`task_report` (its title, state and latest `task_done` report, as `obor spec show <task> --report` finds it),
`agent_screen` (`obor read`'s text, 60 lines by default, at most 200) and `tell_lead` (a line to that project's lead
by name, as `obor send` sends it, at most 4000 characters). The tools return what the CLI commands print, from the
same root-taking functions passed into `internal/mcp` as `Options.Desktop`;
`project` is a name of the machine's list, never a path. The four reads carry `readOnlyHint: true`, `tell_lead`
`readOnlyHint: false` and `destructiveHint: false`, all `openWorldHint: false`. `obor mcp --desktop` refuses with one
line and exit 2 when `OBOR_ROLE` is set or the cwd is in a lane's or role's worktree; `obor mcp --desktop --check`
prints the doctor line with the five tools, and `obor help mcp` shows the desktop app's config entry
(`~/.obor/bin/obor` with `mcp --desktop`); obor writes nothing into that config. A project's read from the app's bare
environment takes the variables its installed serve definition names (`service.Service.DefinitionEnv`: the launchd
plist's or systemd unit's `PATH`, the terminal's connection variables, whatever the installer wrote) laid over the
server's own; the app's own terminal variables lose to the definition's, no `OBOR_` variable is taken from the
definition except `OBOR_PLUGIN_ROOT` (which the kit choice reads), and with no definition the server's own environment
stays. The project's terminal CLI is found without a PATH or terminal variables in the app's config. The lead's chat
commands are `dispatch`, `resume`, `drop`, `spec`, `watch`, `pause`, `send` and `brief`; `pause`, `send` and `brief`
are requests to obor serve. Every task command
(`drop`, `resume`, `drive`, `land`, `watch`) takes a task id, never a lane: serve knows the lane. `obor resume
<T-xx> ["<text>"] [--regate|--sendback]` is the one verb that sends the lead's word to a task: serve picks the action
from the task's state (a question's answer, a stalled or stopped worker's line, a drive's line, a sendback of a green
or reviewed task, a merge-loop needs-you's regate, reprompt or retry; a flag only where two fit: red past K
`--regate` or `--sendback`, a Blocked report `--regate`). Which verbs a state takes is the `verbs` column of
`internal/app/states.go`; every verb also needs no live claim on the task (`proj.busy`).

## Paths
- **Project root** = the main checkout = `dirname "$(git rev-parse --path-format=absolute --git-common-dir)"`, from
  any worktree. Scripts always read the **main checkout's** `.obor/config.json` (a lane's copy can be a stale snapshot).
- Lane dir = `<root>/<lanes.dir>/<LANE>` (`lanes.dir` relative to the root). Scratch merge worktree =
  `<lanes.dir>/merge` (derived, not a key).
- State dir = `<root>/.obor/state/` (gitignored).

## Config
`.obor/config.json` (committed) deep-merged with `.obor/local.json` (gitignored; overrides) by the Go loader
(`config.Load`). Defaults live in the loader so most projects omit most fields. The reference for each key is the
field comments of `config.Data` (`internal/config/config.go`); `obor config validate` checks it (`validate.go`) in the
checkout it runs in (the merge guard runs it in the candidate's worktree), and a load warns on every key it does not
know. Serve reads the file at each pass, so a change counts at its next pass with
no restart; it reads `project.name`, `project.agent_prefix`, whether `agents.roles.integrator` is
set, `agents.roles.lead` (the lead's name) and the kind its outbox routes to (`agents.models.<the lead's model>.kind`)
once, at its start, so a change to one needs `obor serve` restarted (`obor config validate`'s OK line says so).
The file is **shape 2**: eleven top-level keys — ten groups by what they are about, and `version` — in this order.
```jsonc
{
  "version": 2,
  "project": {
    "name": "axis-alies",                       // display name
    "agent_prefix": "aa",                       // agent names: aa-l-01, aa-int; tab names
    "task_id_pattern": "T-[0-9]+[a-z]?"         // Go RE2
  },
  "lanes": {
    "count": 3,                                 // L-01 … L-03, every one pooled
    "dir": "../axis-alies-wt",                  // lane worktrees; the merge scratch is <dir>/merge
    "task_branch": "task/{id}",
    "links": ["reference", "public/assets"],    // symlinked from the root into new lanes and the scratch
    "setup": "bun install --frozen-lockfile"    // run in new lanes and the scratch worktree
  },
  "agents": {
    "roles": { "lead": "opus:high", "integrator": "opus", "reviewer": "sol:high" },  // model refs
    "difficulty": { "hard": ["opus:high"], "medium": ["sonnet:medium", "deepseek"], "simple": ["deepseek"] },
    "kinds": {                                  // per kind: args after the model
      "codex": { "args": ["-c", "sandbox_workspace_write.network_access=true"] }
    },
    "models": {                                 // the project's models: a model ref names one of these
      "opus": { "kind": "claude", "id": "opus" }, "sonnet": { "kind": "claude", "id": "sonnet" },
      "opus-4.6": { "kind": "claude", "id": "claude-opus-4-6" }, "sol": { "kind": "codex", "id": "gpt-6.1-sol" },
      "deepseek": { "kind": "opencode", "id": "opencode-go/deepseek-v4.1-flash" }, "muse": { "kind": "opencode", "id": "" }
    },
    "handoff_tokens": 500000                    // the lead's handoff reminder threshold
  },
  "rules": {
    "protected_files": ["src/engine/types.ts"]  // lead-only; globs ("may_push", "deny_commands" sit here too)
  },
  "merge": {
    "target_branch": "main",
    "style": "merge",                           // or "squash": a task lands as one commit (absent: merge)
    "check": { "cmd": "bun run check", "timeout": 900 }  // what every merge must pass
  },
  "nightly": {
    "slow_check": { "cmd": "bun run check:slow", "timeout": 3600 }  // the nightly's long tier; "at" switches it on
  },
  "commands": {                                 // the project's own: `obor run <name>`, named in merge/nightly keys
    "lint": "bun run lint"                      // string = {"cmd": s, "timeout": 600}; null/absent = skipped
  },
  "checks": {
    "output": { "summary": "[0-9]+ pass|[0-9]+ fail",
                "failure": "error|FAIL|Expected|Received" }
  },
  "reviews": { "dir": "docs/reviews" },
  "web": { "control": "off" }                   // "off" (read-only, default) or "on" (prompt, interrupt, resume)
}
```
Other keys: `lanes.ready` (checks a lane is still set up), `lanes.cpus` (default 2) and `lanes.env` ("Where tests
run"), `agents.docs_dir` (role docs dir, default `docs/agents`), `agents.confirmed` (set once the owner confirms models
and lanes with the lead), `agents.kinds.<kind>.job_note` (`obor config validate` warns to move project rules into
`AGENTS.md`), and `merge.workflow` (default `"scratch-ff"`: merge slot, lane test, fast-forward publish).
`.obor/local.json` (per machine, never committed): any key of the config, `lanes.dir` included (an object merges key
by key; a list or scalar replaces). A role row's string form means `{"model": "<string>"}`, so a local object over a
string base keeps the model and a local string over an object base replaces only its model. A tab holds four panes: a
constant, not a key.

**The seven fixed commands** keep the names typed at a prompt and written in logs, steps and role texts
(`obor run check`, `lane_setup`, `after_merge`, `check_milestone`, `<task>-check.log`); each lives in the group that
runs it, and `Config.Command` (`internal/config/config.go`) maps the name to it: `lane_setup` → `lanes.setup`,
`lane_ready` → `lanes.ready`, `compile`, `check`, `retest` and `after_merge` → `merge`, `check_milestone` →
`nightly.slow_check`. Every other name is a `commands.<name>`.

**Models:** the config names models with their effort directly: a model ref is `<model>[:<effort>]`
(`opus:high`), in `agents.difficulty` levels, `agents.roles.<role>`, a spec's `Model:` line, `--model` and
`obor pause --model`. `agents.models.<name>` is the one place a name resolves (`Config.Model`): `kind` required, `id`
the model id the kind takes, verbatim (`""`: the kind's own choice), so a version or a variant is one more entry
(`"opus-4.6": {"kind": "claude", "id": "claude-opus-4-6"}`, `"opus-1m": {"kind": "claude", "id": "opus[1m]"}`). The
name is the project's label: no `:`, `,` or whitespace. A name with no entry is refused, the refusal listing the
names `agents.models` has. `obor init` alone writes model entries, the entries of each kind whose CLI is on PATH from
its starter list (`internal/setup/models.go`; it changes new projects only). `agents.difficulty` names all three levels (init writes them). A start is its
kind's fixed args, only what obor's own wiring needs (codex `--no-daemon`; opencode `--standalone`; pi `--approve`;
agy `--settings <the start's settings file>`), the model, then `agents.kinds.<kind>.args`, then a custom role's `agents.roles.<name>.args.<kind>` (below); the
effort is the kind's own flag, checked against the efforts its CLI states (Claude, agy and pi: their `--help` line;
Codex: per model, `codex debug models`; read once per CLI binary and cached): outside a list obor read it is refused,
and when obor cannot read one it warns and passes the effort to the CLI (OpenCode states variants only inside its
server: any passes). No effort list lives in code (owner 12-03). **A setting an agent CLI's release or the owner may change lives in config, never in code** (owner 12-03):
the permission, approval and sandbox flags (claude `--permission-mode auto`; codex `-s workspace-write -a never`,
`-c check_for_update_on_startup=false` and `-c history.persistence=none`; opencode `--auto`; agy
`--settings '{"agentMode":"auto"}'`) are `agents.kinds.<kind>.args`, which `obor init` writes
and `obor setup agents` fills when the key is absent (`"args": []` means none and stays).
`lanes.count` is a count: L-01 … L-NN, every lane pooled (it runs the model its dispatch picks). Every task starts a
fresh agent in its lane, and its merge stops it; a lane has no settings of its own. There are no caps. Serve adds a
configured lane's missing worktree and runs its setup, as `obor setup lane <LANE>` does, so a raised count needs no
other command; no dispatch takes the lane before that add finishes. A key obor does not know (`lane_types`, `lanes` as
an object of typed lanes) is dropped with a WARN by every command and serve (its setting does not apply);
`obor config validate` alone fails, naming the key: delete it from the file it names.

A kind's code holds its wiring, the parsing of what it reads and the role-class trim below; its policy flags are config (above). A lead keeps the user's own settings untrimmed; every other agent's start
is trimmed (`agents.Start.TrimUser`: the kind's default below switches off the user's plugins and skills), and by
default a worker's, the drive agent's and the integrator's start runs no subagents while every other role's keeps
them (`agents.Start.NoSubagents`: the kind's switch below removes their tools: Codex `agents.enabled=false`, Claude
a deny of its subagent tools in the start's settings file, OpenCode a `subagent` permission deny in its generated
config; pi has no built-in tool that starts a subagent, so the switch has nothing to remove there; on agy the guard
applies it to `invoke_subagent`, which runs only where agy's hook event names its root conversation, below).
`agents.roles.<role>.subagents` (true or false) overrides the default for its role. A project's
settings are its CLI's own committed project files — `.claude/settings.json`,
`.codex/config.toml`, `opencode.json`, `.pi/settings.json` — which each kind's `agents.ProjectConfig` names and the kind
reads itself from the start dir where its CLI does; agy keeps no project settings file, so a setting for its agents is in
the user's saved settings (`~/.gemini/antigravity-cli/settings.json`). `obor config validate` warns on a file left in
the project's `.obor/<kind>/`, naming the CLI's config file its setting belongs in.
Claude: `--setting-sources project,local --settings <file>`, the file `.obor/state/settings/<agent>.json`, written at
each start (a write that fails refuses the start, naming the file). It is built in this order: the user's
`settings.json` (`$CLAUDE_CONFIG_DIR` or `~/.claude`; none: empty); every plugin it enables set `false` (obor's own
stays); every entry the project's `.claude/settings.json` or `.claude/settings.local.json` sets dropped, object by
object (the file ranks above the project's settings, the user's own rank below them; a list both hold stays, Claude
adds lists up); `{"agentPushNotifEnabled":false,"autoMemoryEnabled":false,"remoteControlAtStartup":false}` merged
in, without a key the project's settings set (only the lead keeps Remote Control, push notifications and auto
memory). So env, hooks, the status line and permissions
apply, the user's plugins are off unless the project enables one, and what is not in `settings.json` does not load:
the user's `CLAUDE.md`, rules, skills and the skills Claude syncs from claude.ai. A lane's start is
`--mcp-config <file> --strict-mcp-config`, the file `.obor/state/mcp/<agent>.json`: the servers of the start dir's
`.mcp.json` the project's settings approve and do not reject (`enableAllProjectMcpServers`, or named in
`enabledMcpjsonServers`; a name `disabledMcpjsonServers` lists never joins), then obor's own. Strict means those are
all it loads: other plugins' MCP servers, claude.ai connectors and the user's `~/.claude.json` servers are hidden. A
lead's and a role agent's start passes no `--mcp-config` of obor's: obor's server comes from the plugin, and the
user's `~/.claude.json` servers stay. Codex: `-c features.plugins=false -c features.apps=false
-c skills.bundled.enabled=false` and `-c skills.config=[{name="<skill>",enabled=false},…]` for each skill of the user's
skills dir (`$CODEX_HOME` or `~/.codex`, `skills/`: a dir holding a `SKILL.md`), and, for a start that runs no
subagents, `-c agents.enabled=false` (their multi-agent tools off). Every start, trimmed or not, has
`-c features.unified_exec_tty=false` (why: item 7 of the hooks below). obor's own `-c` options follow
(`mcp_servers.obor` on every start; `check_for_update_on_startup=false` and `history.persistence=none` come from
`agents.kinds.codex.args`). Codex lays each `-c` over the user's config key by key and
has no option that deletes a user key: an entry is switched off the CLI's own way (`enabled = false` under
`[mcp_servers.<name>]`). A key the project's `.codex/config.toml` sets is left to it: a top-level `sandbox_mode` drops
the args' `-s`/`--sandbox`, a top-level `approval_policy` drops `-a`/`--ask-for-approval`, and a trim or subagent key
or `features.unified_exec_tty` the file sets (in any form: dotted, in a `[table]`, or as `[[skills.config]]` entries) is the file's alone; a key the
type's args set with `-c` wins the same way. A file that does not parse is
read as setting nothing (`obor config validate` warns with the file and the error). OpenCode:
`OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` hides `~/.claude/skills` and the project's `.claude/skills`. The start's
generated config (`OPENCODE_CONFIG`, which OpenCode ranks above the user's config and below the project's) holds
obor's own entries (obor's plugin in `plugins`, `mcp.servers.obor` obor's own); a lane's start also writes each server
of the user's `opencode.json` then `opencode.jsonc` that the project's own config does not define as its whole
definition with `"disabled": true` (OpenCode ignores a bare `{"disabled": true}`), and names `OPENCODE_CONFIG_CONTENT`
empty, so no server of the user's inline config reaches a lane. OpenCode still reads the user's own config below it,
so a removal there is by OpenCode's own syntax: `"plugins": ["-<id>"]`. agy: the start's `--settings` file
(`.obor/state/agy-settings-<lead|trimmed>-<dir hash>.json`, one per kind of start and start dir), which agy lays over
the user's saved settings by top-level key: each key it names replaces the user's saved value whole. The project's
`agents.kinds.agy.args` `--settings` object is folded into that file, its keys passing through as agy settings
(`agentMode` among them: the seed sets `"auto"` for every agent, a lead too: agy's sandbox runs its commands with no
prompt, and its reviewer approves the re-run of one the sandbox refused; `"args": []` leaves agy's own mode). obor
keeps `toolPermission: "always-proceed"` as code's on a lane's start only (a worker's or the drive agent's: agy's
allow rules cover no compound command's every part, so its dialog would ask for a lane's checks; obor's hooks guard
every call; a project args' `toolPermission` is refused), `permissions` (the user's list gaining `mcp(obor/*)` and
`command(obor)`; a trimmed start also `read_file(<kit>/templates)`: obor's hook answers an allowed read with no output,
agy's own check then asks for a file outside the workspace, and the session start names the role text there; a start with a probe dir
(`project.ProbeDir`, the reviewer's and the deep dive's) also `read_file(<dir>)` and `write_file(<dir>)`: a probe
creates and reads files outside every checkout, and agy's check asks for them in its default mode; the rule names the
dir resolved, the path agy's check sees; the agent's bookkeeping tools need no rule, which agy's
`permissions.allow` has no spelling for: the hook transport answers every guard-allowed call nothing, which agy runs ("agy lanes" below), and `trustedWorkspaces`
gaining the start dir when it is a worktree obor made (a lane's or a role's: agy loads the workspace's
`.agents/mcp_config.json` and hooks only in a folder trusted when it starts, so a lane answered at the dialog would
run without obor's server); a start in the main checkout leaves trust to the owner's answer to agy's dialog. agy has
no switch for the user's own plugins, skills and hooks: they stay (MCP servers: below). The trim is best effort, not
a project-only view: Codex's `~/.agents/skills`, and OpenCode's user config, plugins, `~/.config/opencode/skills` and
`~/.agents/skills`, stay. The project's own settings and skills stay for Claude and Codex; OpenCode keeps the project's
`.agents/skills` and `.opencode/skills`, not its `.claude/skills`. MCP servers of a lane's agent (a worker, the
owner's drive agent; owner 2026-11-22): the project's declared servers plus obor's, none of the user's, each kind by
its CLI's own switch. Claude starts strict: `--strict-mcp-config` with one `--mcp-config` holding the start dir's
`.mcp.json` servers the project's settings approve and do not reject (`enableAllProjectMcpServers`, or named in
`enabledMcpjsonServers`; a name `disabledMcpjsonServers` lists never joins), then obor's. Codex gets
`-c mcp_servers.<name>.enabled=false` for each server of the user's `config.toml` that the project's `.codex/config.toml`
does not define (obor's is left alone; a name is matched as the config stores it, one with a space or a dot too). A
name that needs quotes goes in one inline table at `mcp_servers`. A lane's Codex start whose args (the type's or
`agents.kinds.codex.args`) set a key under `mcp_servers` (`-c`/`--config`, dotted or the whole table; obor's own
server included: the kit's start passes it) is refused: "a lane's MCP servers come from the project's
.codex/config.toml; move <key> there" (a role agent's or a lead's start takes such args). Every Codex key is compared
as TOML parses it, part by part: a quoted `"a.b"` is one part, not the nested `a` → `b`, in the project's config and
the args alike. OpenCode's generated config makes `{"disabled": true}` each server of the user's `opencode.json(c)`
that the project's does not define (obor's entry is left alone). Claude, Codex and OpenCode read the lane's own copy
of the project file at its start; agy's rule reads the main checkout's. agy has no switch, so the guard denies a lane
agent's `call_mcp_tool`, `list_resources` and `read_resource` on a server its project's `.agents/mcp_config.json` does
not list (a missing file: obor's alone). The lead and the role agents keep every server.
Permission mode and posted lines: a Claude lane's job wakes and a Claude role agent's briefs are posted to its
session's inbox, not typed. A session in `--permission-mode bypassPermissions` holds a posted message for its 5-minute
dialog and drops it while serve records `sent` (phase-5 advice §8); the delivery timers re-wake a worker, a brief is
not retried. Claude starts run in `auto` (its base args); a `bypassPermissions` in `agents.kinds.claude.args` is at its own
risk.
Dispatch launches a fresh process per task.

**Identity:** the role (`OBOR_ROLE`, a lane's `OBOR_LANE`; a lane worktree cwd wins) and
the herdr **pane label** (the launch mark: the agent's name on the pane), both set by the one launch path (`obor
setup` / `obor restart`, which serve's start calls). An agent's **name is derived, never stored in env**: one function
(`project.Self` → `config.Self`: role + lane + the current config → the slot's name) answers "who am I" for the hooks,
the MCP server and every CLI call to serve; no `OBOR_AGENT` is exported, and one a shell still has is ignored (a value
obor derives needs no stored copy). The CLI finds an agent's pane by label (`launch.Launcher.PaneOf`); serve finds it by
proofs ("Finding the pane" below); `obor hook` under opencode has no env and derives the name from the cwd alone (see
"opencode lanes").
After a herdr restart serve restarts its project's labelled panes (with herdr's `resume_agents_on_restore = false`
they come back as shells; with it on, herdr resumes their agents bare, without obor's start, and serve treats such a
lost pane as a shell: `obor restart` for one it restores, herdr's agent stopped for one it skips; the line only
saves the double start)
(`launch.Restorer`): when its terminal connection comes back during its lifetime, and at its first connect
when the terminal restarted while serve was down — told by the adapter's instance (herdr: its socket file's mtime;
herdr exposes no instance id) against the instance serve last restored for (`.obor/state/terminal-instance`). A serve restart or re-exec with
the same herdr restores nothing. A role agent comes back only while serve's state has work open for it — a brief not
finished, the integrator's open job, the reviewer's open review or verify; the lead always, a worker by its lane. So a
role agent stopped on purpose stays stopped, and its next brief starts a fresh session. obor ships no herdr plugin. The
store's `session` facts record each agent's sessions
(`docs/state-model.md` row 51), for resuming after a kill. **Sessions are disposable** (owner 2026-12-09): serve deletes
a session through its kind's `delete-session` call once nothing of obor can resume it — a lane agent's when its task
merged (after-merge steps done) or was dropped, a role agent's when it is stopped with no open work, any session a newer
one replaced; never the lead's, a session a pane runs, or one while a restart holds the agent's lock (rule
`session.delete`, an intent/result pair per session, finished on replay). Readers skip a session from its delete's
intent on: a start whose newest session is deleted starts fresh, never handed the deleted id. A session also takes its
scratch folder with it: the SessionStart hook records `scratchpad_dir` beside the transcript, and the kind removes the
folder after the transcript. Claude's kind accepts only a path resolving to `<temp base>/s/<digits>/scratchpad` under
the user's Claude temp dir (`CLAUDE_CODE_TMPDIR` when set, else `/tmp` on macOS and `TMPDIR` on Linux) with both
folders the user's and neither a symlink; it renames the `<digits>` folder to a free `obor-deleted-<digits>` name in
`s/` and starts one detached `/bin/sh` with the paths as its arguments for it and the `obor-deleted-<digits>` leftovers
in `s/` (this user's plain folders, never a symlink), returning without waiting. The process first gives the owner
`u+rwx` to each directory at or below those paths that lacks it, top down and before descending into it (directories
only, never following symlinks), then removes the paths with `/bin/rm -rf --`; a failure in the walk does not stop the
removal. `said` says the folder is being removed, names how many `obor-deleted-<digits>` leftovers in `s/` are older
than an hour by their change time and one of their paths, and any other path removes nothing and says so. A folder
already gone or renamed is a success, and a failed rename or start is the warning. A session shared by two records,
or a scratch path a session not being deleted also names (a resumed or cleared one), passes no scratch path, so the
folder stays. A failed delete of the transcript or scratch is said once in serve's log and recorded with its warning;
the stop, merge or drop goes on.

## State (`.obor/state/obor.db`)
Task, lane and spec state is `obor serve`'s store, one SQLite database: the `events`, `lanes` and `specs` tables, serve their only
writer and every hook and CLI a read-only reader (the guard, whoami and the worker Stop hook read the `lanes` row and
the task's stored spec). What is recorded, in what
order, and what a restart does with it: `docs/state-model.md` ("The log"). `.obor/state/` also holds serve's own
bookkeeping (logs, backups, receipts) and `shown/`, the files agents showed the owner ("Shown" below; serve never reads them). `obor pause [--for 3h] "<why>"` is a request to serve: fact `paused{why,
until}` (`docs/state-model.md` row 46); while it holds, a dispatch is refused with the reason and waiting tasks wait;
running gates, accepts and merges finish; `obor pause --clear` ends it; `obor status` shows it. `obor pause --model
<name> [--for 3h] "<why>"` pauses one model (fact `paused{model, …}`): dispatch skips it and a level's next
model is used; every model of a request paused, the task waits and its reply names each pause (`--model <name>
--clear` ends it).

## Roles
Resolution (`obor whoami`, `project.DetectRole`):
1. `OBOR_ROLE` if set (`lead | integrator | worker | reviewer | deep_dive | driver` or a custom role's name: every role
   has one, so the derived name, its session and inbox records and the caller identity cover it), set at pane creation with
   `herdr pane split --env OBOR_ROLE=… --env OBOR_LANE=…`.
2. Else cwd-derived: the toplevel is a linked worktree (`git-dir` ≠ `git-common-dir`) under `lanes.dir` → `worker`,
   `OBOR_LANE` = basename.
3. Else `none`.
**Worker restrictions apply if either env or cwd says worker** (most restrictive wins). **Universal guards don't
consult the role.** A `SessionStart` hook prints `obor whoami` (role, lane, task, the protected files the spec unlocks) into the
session context, plus `obor: role text: <kit>/templates/agents/<role>.md[, project: docs/agents/<role>.md] — read it
before acting` (lead: `run /obor:lead`).

**Custom roles** (owner 2026-11-04). The built-in table (`internal/roles`) keeps only the roles serve treats
specially: lead, integrator, worker, reviewer, deep_dive, driver. Any other role is a config row: `agents.roles.<name>`
is a model ref string (the role writes nothing) or `{"model": "<ref>", "write": ["<dir>/", "<file>"]}` (paths relative
to the root, a trailing `/` a directory), and optionally `"args": {"<kind>": [<the CLI's own flags>]}`, appended to a start of the role whose model is of
that kind (a list for another kind is ignored; validate warns when none matches its model's kind; Claude and agy lay an
args `--settings` over obor's generated settings), plus its doc `<agents.docs_dir>/<name>.md` (what it does, what it writes). The name
matches `[a-z][a-z0-9_]{0,23}`, is no table role's name or agent suffix (nor `none`, `leads`); the agent is
`<project.agent_prefix>-<name, _ → ->`, `OBOR_ROLE=<name>`. `obor config validate` refuses a bad name, a collision, a
write path outside the project or into `.obor/`, a missing doc (naming the file to write) and a `rules.may_push` that
lists a custom role; it warns of a role doc (`# Role:` first line) of a custom name whose row is missing (not a kit
default row's: `obor init` stubs those). A custom role works like the advisor:
main checkout, git reads only, never lane-bound or dispatchable, no push; its start is not strict-MCP (as a role
agent's: obor's server from the plugin, the user's `~/.claude.json` servers stay), and a role's own MCP servers go
through its args (`"args": {"claude": ["--mcp-config", "<file>"]}`); the lead places
it with `obor setup role <name>`, briefs it with `obor brief`, stops it with `obor restart --stop`. Its writes are
exactly its `write` list (the guard). `config.Role` is the one lookup of table and custom roles (identity, guard,
SessionStart role text, `obor status`, obor web's role list and Setup page); removing a row leaves a running agent of
it with no role agent name (no derived name, not listed), nothing else.
The kit ships three default rows: **advisor** (`write: ["docs/research/", "docs/plan/"]`), **researcher**
(`["docs/research/"]`) and **triage** (`["docs/BUGS.md"]`; `obor setup role triage` copies `templates/BUGS.md`). Each
counts only when the config names it: a string sets its model, an object replaces its `write`. A default row's doc is
the project's `docs/agents/<name>.md` if present, else the kit's `templates/agents/<name>.md`; the role-text line names
the kit's text and the project's doc as for a table role. Agent names stay
`<project.agent_prefix>-advisor|researcher|triage`.

**Role agents are stopped once done** (owner 2026-11-01: idle role agents hold memory). Nothing of a stopped
role agent is resumed: its next use starts fresh, and serve deletes the stopped session (and each replaced one: every
integrator job, a fresh brief) once the agent has no open work (State, `session.delete`). A stop is `launch.Stop` (`obor restart <agent> --stop`): the agent
quits, its labelled pane stays at a shell, as for a worker after its merge. Serve stops the **integrator** once a job's
verdict is recorded and no other job is open or queued for it (each job starts a fresh session anyway: a stopped
integrator with no open job is the normal state, nothing is raised, `obor status` shows it `stopped`), and the
**reviewer** once its review cycle closes (the `RV-<n> closed` commit), never before: its verify runs in the same
session. The **advisor** and the **deep dive** are the lead's: once the advisor's answer needs no follow-up, or a deep
dive's verify approves, `obor restart <agent> --stop`; neither is kept for a later, unrelated question. A brief to a
stopped role agent but the integrator starts it fresh with the brief as its first prompt. State: `docs/state-model.md`
row 53.

## Setup (`obor init`, `obor setup`; Go `internal/setup`)
`obor init [--name] [--prefix] [--terminal herdr|hc|rex]` sets a project up with no questions and ends by starting
the lead. The terminal: the one the caller is typed in (`REX_BLOCK` → rex, `HC_TERMINAL_ID` → hc, `HERDR_PANE_ID` →
herdr, both → herdr); else, for a project set up before, the kind serve runs, and for a new one the one that answers
(both → herdr, with a line); `--terminal` overrides. The choice is state, `.obor/state/terminal-kind`, never config;
a project set up before that is typed in another terminal moves there first, as `obor lead` does ("The terminal is the
project's"). On hc the core's env check is the first step (a leaked core:
FAIL before any write). Then the terminal reachable (else FAIL first), config with the detected commands, lanes for
the CLIs on PATH, the git hooks layer, the plugin (`claude plugin marketplace add <kit>` + `install obor@<kit
marketplace> --scope project`); in a directory with no commit, one "obor init" commit holding init's own paths (the
config, .gitignore, the docs, the plugin settings, whatever their bytes): every other path the owner has stays
uncommitted and untouched, the summary counts them (untracked and staged alike), and while HEAD's tree holds only
init's own paths and any is left the lanes get their worktrees but no `lanes.setup` (the summary says to commit the
files, then run `obor init` again: that rerun moves a lane that is detached, clean, holds no task and whose HEAD is
an ancestor of the branch head onto that head, so its setup sees the committed files, then runs it; a HEAD that holds
any other file gets lane setup as usual, and the condition is derived on every run); then panes and roles,
`obor serve install`, a short summary (warnings, herdr's
`resume_agents_on_restore = false` hint while its config lacks it) and the lead's start: in the calling pane when it
is the chosen terminal's, carries no `OBOR_ROLE` and is alone in its tab, else a new `lead` tab; a lead already
running is left as it is. `obor lead` with no config runs `obor init`. The lead's first session asks two questions
while `agents.confirmed` is unset, the files one first: commit what git lists as uncommitted (`git status -z`, so a
nested path is listed as itself; likely secrets are flagged and stay out unless the owner includes them; a session
interrupted before the models answer asks again while files remain), then keep or change the models and lanes. Every
step is idempotent: a rerun is
the repair path. Placement: a workspace or tab is the project's when every pane in it with a
known cwd is in the project; none: init creates a workspace. Run init from a shell in the project's own workspace:
a workspace whose only pane is a shell `cd`'d into the project counts as the project's (accepted). `obor setup` keeps
the single steps for changes later: `lane`, `pane`, `role`, `githooks`, `agents`, `mcp`, `show`, `check`, `rename`;
each idempotent, ending in `OK …` / `FAIL …` (the contract is the package doc). Role names, env values and cwd rules
come from `internal/roles` (the reviewer, the deep
dive and the integrator run in a role worktree serve owns, `<lanes.dir>/<role>`; `obor setup role`, serve's starts and
`obor restart` add it when it is missing). Placement by kind (lead, lane, role): the lead's tab holds the lead's
pane alone (never split, `--tab` into it refused); with no `--tab`/`--new-tab`/`--pane` a lane's pane (a drive
agent's too) goes to the project's first tab whose panes are all lane panes and holds fewer than 4, else a new tab
`lanes`, and a role's pane likewise to a tab of role panes, else a new tab `roles`; a full tab, named or not, means a
new tab of the kind, never a refusal. A tab's kind is read from its panes' labels (else agent names); a tab holding
a pane that is no agent of the project (a shell, `obor web`) is no kind's. `obor init` places this way: its lanes in
a `lanes` tab, the integrator and the reviewer in a `roles` tab. `pane --tab`
splits the tab's largest pane (right when it is wider than tall on screen, else down), not the last one. `githooks`
points `core.hooksPath` at `<kit>/githooks`. Every herdr call
goes through `internal/herdr`, and `pane` / `role` start the agent through `launch.Launcher.Start`, the one
start `obor restart` uses too. That start is two parts. launch does the work any terminal needs: it waits for the
pane's shell, types the env and cwd line (its echoed mark read on the pane's screen), labels the pane and, after a
failed start, looks at the screen for a startup dialog. The terminal starts the agent (`port.PaneOps.Start`, part of
the pane operations every terminal implements; `port.Control` builds the `PaneControl` in front of `Prompt`: no text
to a pane with no agent, one at a dialog, or one whose kind says its screen takes no input yet (`no-input`, OpenCode);
`AgentStart` carries the pane, the agent's name, kind, argv, the env and cwd, the first prompt and the bound): it
returns once the agent runs, or an error matching `PaneBusy` (launch waits for the shell and starts
again within the same bound), `NotReady`, `TimedOut`, `NameHeld` (a race lost: Locate's refusal) or `Accepted` (the
terminal took the start: a trust dialog then holds a fresh start's agent). herdr's start (`internal/herdr/start.go`)
is `agent.start`, a name herdr kept with no live agent behind it cleared and retried once, polled until a listing
read after herdr accepted the start is up and past `launch_pending`, or works on its first prompt.

## Lane status (`obor status [--json]`)
Reads the store's `lanes` table read-only (each lane's task and merge evidence) plus the worktree facts git answers
(`missing`, `free`, `dirty-free`, `working`, `done`; `checks.LaneTable`), joined to obor serve's answer (its tasks,
agents, needs-you, pause, the lines not typed yet) when serve is up. The row, how serve projects it from the log and
every reader: `docs/state-model.md` ("The log", the `lanes` bullet). Fields per lane (`type`: the model its open
dispatch runs, "" none; `view.Lane`): `lane, type, dir, branch, task, state, reason, done_age, paths, warning, agent,
op, agent_status, agent_note, free, column, since, background, dirty` (task-level fields such as `state`, `attempt` and
`running` live on `tasks[id]`). Text output: serve's line with
the machine's web agent's line under it, one line per
lane, serve's tasks on no lane, needs-you with the commands that answer them, the full check, the pause.
`obor status --short` prints serve's line, the open review's line, `at work:` (every lane that is not free with its
task, its state column and model, then every role agent and the lead whose pane works; `at work: nobody` when none),
`running:`, `pending:` and needs-you.
A skew line names each agent whose calls come from another obor release than serve's, until it starts a new session
(serve has the caller's version from every request envelope; `wire.Status.Skew`). Agent CLI and terminal versions are
facts: serve reads each kind's `<program> --version` (first line) and herdr's snapshot version every ten minutes,
records a change as fact `version{what, version, was}`, and sends the lead no line; it holds or refuses nothing.
`obor status` prints one line while any agent kind's version differs from its last green live conformance record
(`.obor/state/<kind>-live-version`): `untested: claude 2.1.355 (was 2.1.352), pi 1.11.0 (was 1.10.0)` (`view.Project.
Untested` in `--json`); "was" is the version fact's, and herdr and hc have no live record and stay out. A project with
no live-record file for any agent kind prints no untested line; once one exists, a kind with no record is listed. The
nightly's `scripts/conformance-live` runs `make conformance TIER=live KIND=<kind> TURN=1` for each agent kind (claude, codex,
opencode, agy, pi) whose `--version` differs from that record, records the version only on a green run (a passing row
and no fail or skip), and passes `CONF_OPENCODE_MODEL` as the first opencode model id in the project's `.obor/config.
json` `agents.models` (none: unset, its rows skip).

## obor web's write path
`obor web` reads the read model like `obor status`. It has thirteen write routes, one table (`writeRoutes` in
`internal/web/web.go`: the mux, the POST-only check and the 405's text read it, and the guard's list of web writes
matches it): the four agent-session writes and the Fits' release ("obor web's agent-session API (v1)" below), the Setup
page's two edits, `POST /api/config` (`{changes: [{key, value}], base}`: a list of changes, each
`agents.difficulty.<level>`, `agents.roles.<role>`, `lanes.count`, `agents.kinds.<kind>.args`, `nightly.at` or
`web.control`, and `base`, the `.obor/config.json` revision the page read, `config.Rev`: the setup's `config_rev`) and
`POST /api/pause` (set with a reason and an optional duration, or clear), and the Settings page's
`POST /api/settings/save`, `POST /api/settings/test`, `POST /api/plugins/save` and `POST /api/plugins/enable`
(`internal/web/plugins.go`), and the Shown pages' `POST /api/shown/seen` and `POST /api/shown/delete` ("Shown" below). Each other write is a request on the project's app socket (`config_set`, `pause`), so serve
stays the one writer; serve down is 503. The exceptions are the Fits' release, which ends a hold `obor web` keeps in
memory (the Terminal view's Fit, below), `POST /api/settings/save`, which writes `~/.obor/settings.json` directly under
its file lock and revision check, `POST /api/settings/test`, which submits a test note through the desktop backend
without writing state, and the two plugin routes, which write `~/.obor/plugins/<name>/settings.json` (under its file
lock and revision check; an unchanged file for an enabled plugin bumps the restart counter in `~/.obor/plugins.json`)
and `~/.obor/plugins.json` (under its file lock), with the plugin supervisor acting on the changed files, and the two Shown routes, which write files in
`.obor/state/shown/`. No plugin API
answer holds a stored secret: a value stored as one reports `set` without `value`, whatever type its setting has now, and
a plugin's log holds every stored secret as dots (`•••`, written so: `internal/plugins/logmask.go`). It listens on loopback (`127.0.0.1:6267`; the launchd
agent's listen) or, with `--listen <ip>:<port>`, on the Mac's Tailscale address (100.64.0.0/10, fd7a:115c:a1e0::/48;
owner 12-07, to test: the phone over the tailnet, no SSH tunnel); any other host (a LAN address, every interface) is
refused. There is no login: on a Tailscale address every tailnet device has full control, as its startup line says.
Every request's Host must be a loopback name (`localhost`, `127.0.0.1`, `[::1]`, any port), this Mac's Tailscale DNS
name (`Server.Tailscale`, behind `tailscale serve`; a Host that matches nothing gets one Tailscale read, cached for
5 s, and a second check, so a name Tailscale reports late is answered once that cache has expired), or the listen
address itself (its IP and port), no DNS rebinding of reads either, else 403. A POST is taken only on the write routes, only with the page's own Origin (`http://<Host>`,
or `https://<Tailscale>` behind `tailscale serve`) and a JSON body (403 otherwise); every other route is GET/HEAD
(405). Serve applies the changes in order to `.obor/config.json`, each to the bytes the one before wrote
(`config.Edit`), runs `config.Validate` once on the result (refused for a new FAIL), writes the file in its own layout
and commits that one file on main once (`config: <key> <old> → <new> (owner, web)`; several: the keys as the subject,
one `- <key> <old> → <new>` line each in the body), behind the publish admission (never while a publish moves main).
All or nothing: any change refused refuses them all and nothing is written. Refused: a config revision that is not the
base (another tab, the lead or a hand edit changed it since the page read it: the page never overwrites theirs),
uncommitted changes to the config (a hand edit is never committed under the owner's), a key `.obor/local.json`
overrides (named), a lower lanes count while a lane it drops has a task, a name the config lacks. Fact `config.set` records the changes (one record)
and the lead gets one line listing them (`[obor] config: <key> <old> → <new>; … (owner, web)`); serve reads the config
per call, so they count from the next dispatch or start. `agents.models` and other keys stay `obor setup`'s or a
hand edit's. The page is a Svelte app in `web/`, built by `make web` into
`internal/web/dist` and committed (the gate never builds it: `TestDistFresh` fails on a stale build); it stages the
edits and sends them as one POST.

## Shown: files agents show the owner (`obor show`, `internal/shown`)
`obor show <file>… [--title "<text>"]` keeps a copy of the file, or of several images as one page, and prints one line, its page in `obor web`:
`http://127.0.0.1:6267/#/x/<project>/<id>` (always `web.DefaultListen`). The owner gets that link and the project's list, no note and
no opened browser. The pages' look: `docs/ui/shown.md`; the reasons: `docs/research/obor-show-advice.md`.
- **Files, no serve, no event:** `<root>/.obor/state/shown/` holds `<id>.json` (the record), `<id>.<rev>` (the content) and `<id>.seen`
  (the last rev the owner opened). The command writes the first two under the folder's lock, content first; the record's rename is the
  commit, so a reader never sees a record without its content. `obor web` writes `seen` and deletes. No part asks serve, so a show works
  with serve or `obor web` down. An open page follows an update at its next 5 s read.
- **One page per file:** the same resolved path and the same task update their page (`rev` + 1); a later show without `--title` keeps the
  title given before. Agent and task are derived as for every command. The id is 4 random characters of
  fixed length, so a link cut by a line break matches no page.
- **Several images, one page to look at:** 2 to 12 files in one call, images only, at most 40 MB together, each through the checks below; one
  refusal stores nothing. The record's kind is `images`, with the list of its images (type, path, bytes) in the order given, no path of its
  own and `rev` 1; the contents are `<id>.1.<n>`, `n` from 1. Every such call makes a new page: nothing matches or updates it. The page names
  the images by letter (the first is A), takes no choice and tells no agent anything.
- **Kinds,** by the file's name: png, jpg, jpeg, gif, webp, avif, svg an image (20 MB); `.md` markdown, `.html` and `.htm` an HTML page, any
  other valid UTF-8 text (2 MB). An image whose bytes are another known type is refused.
- **Refused, one line naming the rule:** not a regular file, too large, another kind, and secret files by name or folder, after symlinks are
  resolved (`.env*` and `*.env` but the examples, keys, credential and state files of common tools, `~/.ssh`, `~/.kube`, the CLIs' own config folders; the list: `internal/shown/admit.go`). An accident guard: a renamed copy passes.
  Any other file the process can read may be shown, outside the project too.
- **An agent's page never reaches `obor web`:** HTML travels as JSON and runs only in `<iframe sandbox="allow-scripts" srcdoc>` with a policy
  that loads nothing; it is served at no address of its own. Writes and the terminal's socket want the page's own `Origin`, which such a
  frame cannot send. Every response carries `nosniff` and `frame-src 'none'`. A `srcdoc` frame inherits `obor web`'s policy: a later
  `script-src` there would stop every shown page's scripts. The image route answers a fixed type per extension and its own sandboxing policy.
- **A delete takes the agent's temporary originals too:** the files the page was made from, each decided from its recorded path when it is
  deleted. It goes when the path still resolves to itself, is a regular file under a temp folder (`/tmp`, the process's own, on macOS also the
  user's `/var/folders/…/T`), and no folder above it holds `.git` or `.obor/config.json`. Any other file stays, and so does one in doubt. A
  file changed since the show goes; a missing one is no error; folders stay. The originals go first, then the record and the content: an
  original that cannot be removed keeps its page and is reported, and the other pages go on. The list's answer has `stays`, how many of a
  page's originals would stay, computed and never stored; the delete decides again.
- **Kept 30 days** after the last show, seen or not; the nightly removes older ones as a delete does, and content no record names.
  `obor stop --free` and `obor uninstall` keep them, `--purge` removes them and no original; no backup. A stopped project's links answer again after `obor start`.
- **Agents learn it** from one line of obor's session context, which Codex's own `SessionStart` hook answers with that line alone (it runs
  with the session's first turn, so an idle start and a resumed session get it too). The lead alone may show something unasked, only what the owner has to see or compare (a prototype, design or choice of looks), because results and proof bury it; every other role shows only when its spec, brief, role text or the owner asks. The lead gives the owner the link; every other agent puts it in its report. Codex's sandbox reaches neither serve's socket nor `obor web`.

## obor web's agent-session API (v1)
The routes under `/api/v1` are the contract the page and a later app share (`docs/decisions.md` 2026-12-05: one
agent-session API, every write a serve request with a CLI twin). Identity is (project, agent): no pane, tab, kind or
terminal is an input. `GET /api/v1/meta` answers `{api: 1, obor, build}`, the version a client speaks before it asks
for state; every `/api/` answer names the page's build (`X-Obor-Build`). The Host, Origin and method rules are the
write path's above. Code: `internal/web/session.go` (meta, agents, the agent stream), `feed.go` (the list feed,
attention), `rows.go` (the row), `control.go` (the writes), `term.go` (the Terminal view); the page's design is
`docs/ui/agent-control.md`.
- **Reads** (GET; `project` and `agent` are query values). `/api/v1/agents?project=` is the project's agent rows: the
  lead, the role agents and each lane's agent (`AgentRow`: name, role class, task, status, note, since, `waits` on the
  owner, `can`, `prompt_max`, the kind's `after_interrupt` and `while_working`, and `dialog` while blocked: its type as
  the terminal's note names it); without
  `project` it is every registered project's rows, each naming its project (a project whose serve is down gives its
  rows without status; one whose read fails is left out). `/api/v1/attention` is every project's needs-you facts in
  force and agents waiting on the owner, newest first; a waiting item carries `blocked` when its agent is at a
  dialog (needs you; without it the agent only recorded a wait: "waiting for you", outside every Needs you count).
  A row is read narrow (`view.LoadRows`: serve's answer, the config
  and the store's lane rows; no git, no ps), and a list row (agents, attention, the feed) reads no terminal: its
  dialog's type is the pane's note's alone. An agent's `status` is serve's read of its pane: a terminal's `idle` or `done` is `blocked` while the agent has an open hook wait ("Machine load", Hook waits), else while the pane's screen shows the kind's dialog (the kind's dialog rule on its last 40 lines, read by serve at each such status and every 2 s while it lasts); the port's guard applies both at each pane read. Every row carries that status; a list row still reads no terminal itself.
- **`can` is serve's predicate**: prompt, interrupt, resume, answer and start are the role table behind the project's
  `web.control` (`wire.WebControls`, the rule serve admits the write by), none while it is off. `can` is permission
  (the role and the config), not the agent's state: a client never offers what `can` denies,
  and offers a write only when the row's state also takes it — start while `stopped`, interrupt while working or
  waiting, resume for a lane worker with a current `task`, prompt while not blocked or stopped
  (`web/src/lib/console.ts` `controlOf`, `canInterruptNow`); serve refuses a write whose state does not fit. A client
  never decides from a row's role. The Terminal view reads `answer` as whether it may type at all
  (`internal/web/term.go` `mayTake`): the lead, a role agent and a drive agent take typed input, and a lane worker
  and the integrator take a dialog's keys only while blocked.
- **Streams** (server-sent events). `/api/v1/agent/stream?project=&agent=&want=`
  polls about once a second; `want` is `status` (absent: status). Events: `status` (an `AgentRow`, the first and each
  change) and `unavailable` (`{code, read, error}`, `read` status). `/api/v1/feed/stream` sends a `cursor` event per
  project (`{project, seq}`: its store's newest record's seq) the first time and whenever that seq changes, from a
  store-only read of every project about every 300 ms; beside it, about every 2 s, every project's narrow read sends
  `agents` (every project's rows), `attention` (the items) and `unavailable` (`{code, read: "agents", project,
  error}`) per project, each on change. The two reads never wait on each other: a slow project's status delays no
  cursor. A page holds at most two long requests (the feed, and an agent page's stream) and ends them on `pagehide`, and when it has been hidden for 5 s (they reopen when it is visible again; a write is never ended by it): a browser keeps six HTTP/1.1 connections per host, so open tabs must not hold them all. An `unavailable` is sent once
  per failure spell and invalidates only the read it names; each value is current again at its own next event: the
  first good read after a spell sends status again, even unchanged. A stream's start refuses as a read does (an HTTP
  refusal); a failure after the start is an event.
- **Writes** (POST, JSON; every body names `project` and the client's `call_id`), each a serve request with its CLI
  twin: `/api/v1/agent/prompt` `{agent, text, clear}` (`owner_prompt`, `obor prompt [--clear]`), `/api/v1/agent/interrupt`
  `{agent}` (`interrupt`, `obor interrupt`), `/api/v1/agent/start` `{agent, fresh}` (`agent_start`; for a stopped agent
  `obor restart` is its twin) and `/api/v1/task/resume` `{task, text}` (`resume`, `obor resume`). A write is 200
  `{reply}`. Serve admits
  each by one rule for every source: the role table (`wire.Controls`), with `web.control` in front for a web call; the
  owner's shell is never gated ("Lines to the lead", the owner's own prompt).
- **The Terminal view's Fit** (`internal/web/fit.go`, `fitoff.go`; the WebSocket `/api/v1/agent/term`, `term.go`):
  a view's Fit holds the pane at the view's size while on, and the pane gets its own size back when the view turns
  it off, closes or drops, when obor web stops, or when it is released from elsewhere: **Restore** on another view of
  the pane (which shows "Fitted to another screen (<cols>×<rows>)" while another view's Fit holds it) or **`obor fit
  off [<agent>]`** from a shell (the agent's pane, or every fitted pane of the project). Released from elsewhere,
  the fitting view's toggle turns off with "Fit released from another screen". `obor fit` lists the fitted panes,
  one line each; `obor fit off` prints one line per pane released; with none, "no pane is fitted". The CLI finds
  every running obor web of the project by its record: each obor web writes `.obor/state/web/<pid>.json` (`{pid,
  addr}`, its listen address) in a project's state when it opens a terminal view there, and removes it at exit; a
  record whose process is gone is removed and skipped, and an address that refuses the connection is skipped. The
  CLI asks each one `GET /api/v1/fits?project=` (`{fits: [{agent, pane, cols, rows, own_cols, own_rows}]}`, the size
  held and the pane's own size) or the write route `POST /api/v1/fits/release` `{project, agent}` (`{released:
  [...]}`, each with `error` when the pane's size was not given back; the hold ends all the same). The release takes
  the Host and Origin rules of every write and trusts the owner's OS user; it is no serve request and, an undo,
  `web.control` does not gate it.
- **Refusals** are `{error, code}`: the code is one closed set a client decides on, the prose is for a person. The
  writes pass serve's code through unchanged; a code with no row below is 400. A body obor web cannot read, a write
  with no `call_id` and a resume with no task are 400 with `{error}` alone, and serve is not asked.

  | Code | HTTP | Cause |
  |---|---|---|
  | `bad_request` | 400 | a query value the route cannot take (`want`), or a terminal view's request that is no WebSocket handshake |
  | `no_project` | 400, 404 | the request names no project (400), or one obor does not register (404) |
  | `no_agent` | 400, 404 | a read's query names no agent (400); no agent of that name, a write with none, or one serve cannot classify from the web (404) |
  | `not_identified` | 404 read, 409 write | serve cannot tell which pane runs the agent (none proved, or two panes claim it) |
  | `unreadable` | 503 | a read cannot run now: a config that does not load, a terminal read that fails, a response that cannot stream |
  | `serve_down` | 503 | serve is not running, answers for another project, has not read its terminal yet, or is cut off from its terminal |
  | `disabled` | 403 | web control is off (`web.control`): writes only, never a read's failure |
  | `blocked` | 409 | a prompt to an agent at a dialog (refused before any key) |
  | `stopped` | 409 | the agent is not running (a start: the project is stopped) |
  | `worker`, `integrator` | 403 | a lane worker's prompt (it takes keys); the integrator's prompt, interrupt or start |
  | `too_long` | 413 | a prompt longer than the terminal takes in one typed text (the row's `prompt_max`) |
  | `running`, `no_session` | 409 | a start of a running agent; of the lead with no session to resume and no `fresh` |
  | `lane` | 403 | a start of a lane's agent (its dispatch or `obor drive` starts it) |
  | `no_type` | 422 | a start that needs a pane for a role with no type |
  | `failed` | 502 | a start the launcher failed |
  | `indeterminate` | 504 | no refusal: the call's deadline ended it unanswered |
- **Call ids and `indeterminate`.** The client picks one call id per write it means and keeps it across retries.
  Serve runs a call once per method and call id: a repeat while the first runs waits for its answer, a repeat after a
  reply gets the stored reply (the log), a repeat after a refusal is decided afresh. A call whose deadline ends
  unanswered (12 s; a prompt the terminal's owner-prompt deadline, a start 65 s) is `indeterminate`: serve may still
  complete it, and the client learns the outcome by retrying with the same call id, never a new one. Serve records a
  write's fact after its effect, so a retry reaches the stored answer once the fact is written; a serve that dies
  between the effect and its fact has no answer stored, and a retry runs the write again.
- **"Replace its input line"** is the page's rule, not serve's (`web/src/lib/replace.ts`): serve cannot observe the
  input line. After an interrupt, a kind whose `after_interrupt` is `restores` puts the interrupted prompt back in the
  input line; the prompt box then offers to replace it, and the prompt it sends carries `clear` (serve sends the
  kind's `clear_input` keys before the text). The offer is page state, never saved: it begins when an interrupt sent
  from this page settles done, and ends at any prompt the page sends after it, at any status read but idle or done
  within one status spell (a moved `since` is a new spell; a late working read of the spell the interrupt ended is
  allowed), and it waits while the newest read is stale. What the page cannot see fails closed: an interrupt from the
  CLI or another tab, or a reload, gives no offer, and the owner clears the line in the terminal.

## Hooks (`hooks/hooks.json`; one entry per event; the Go binary branches on role)
Each event's command is `OBOR_NO_SELF_HOST=1 bash "${CLAUDE_PLUGIN_ROOT}/bin/obor" hook <name>` (never
self-hosted into the cwd's checkout); the installed `~/.obor/kit` link to `~/.obor/kits/<tag>` moves by one rename
("Stable channel"), so a hook sees the old or new tree, never neither. `bin/obor` execs `obor hook <name>` on the first binary (dist/obor, then the
installed release; hooks never fetch) whose `obor has hook <name>` exits 0 within 2 s (a stale dist/obor breaks
every hook; a hanging one's pid is killed). **The kit's binary missing or not answering:** `bin/obor` falls back to the
newest release binary already in `~/.obor/bin` that `bin/checksums.txt` verifies (at a version not above the kit's
first), skipping one whose `has` does not answer, says so on stderr, and hands it the hook's event before the repair
hint. **No usable binary** (user decision: fail
visibly; the rule lives in `bin/obor`): in an obor project PreToolUse denies Bash / Edit / Write / MultiEdit /
NotebookEdit with `obor: no usable Go binary in <kit> — run: make -C <kit> build`, except exactly that command (or
`make build` with cwd = the kit); the other hooks allow with that line on stderr; outside an obor project every hook
allows silently.
1. **Stop — lead / integrator: never a block.** Nothing wakes the lead: the owner asks, and each needs-you reaches
   the owner as an owner note (serve's; "Owner notifications"). The handoff reminder rides on each prompt (UserPromptSubmit, see
   "Wrong-tab guard").
2. **PreToolUse guards** (matcher `Bash|Edit|Write|NotebookEdit|Read|Grep`; deny = exit 2 + reason on stderr, or the
   `permissionDecision: deny` JSON):
   - universal (Bash): `git push` and pushing `gh` commands (`gh pr create`, `gh repo create … --push`, `gh repo sync
     <repo>`) — except for a role listed in `rules.may_push` that is not a worker (user 2026-10-10: a lead that cannot
     push cannot advance a milestone; entries are roles, `["lead"]`; an accident guard, not a security boundary);
     `pkill`/`killall` by pattern (`pkill -f`, `pkill <name>`, `killall`); `git commit` with `-a`/`--all`/`-am` when cwd
     is the main checkout; an agent CLI run headless — `codex exec`, `claude -p`/`--print`, `opencode
     run`/`acp`/`serve`/`api` or any `opencode` without `--standalone` (outside `--version`/`--help`/`-v`/`-h`), `agy
     -p`/`--print`/`--prompt`/`acp`, and `pi` (any invocation outside its read-only `except` forms: `--help`, `-h`,
     `--version`, `-v`, `--list-models`, `--export`, `list`) — for every role, the lead included (owner 2026-10-27:
     agents run in herdr panes); a command the project's `rules.deny_commands` matches (regex on the resolved command;
     `alone`: also two matching at once via `&`, `xargs -P`, `parallel`, background units) — for every role (owner
     2026-11-05; obor-kit's config carries the Go load-run rule: `go test -count>1`/`-race`,
     `*.test -test.count>1`/`-test.race`, two test commands at once).
   - plugins, every agent with a role (the lead included; only a role-less session in the main checkout is exempt;
     `internal/guard/plugins.go`, `shell.go`, `guard.go`): denies every `obor plugin` verb except reads (`list`, `logs`,
     `help`, `-h`, `--help`; unknown verbs count as writes); denies writes (Edit/Write/NotebookEdit and shell writes) to
     `~/.obor/plugins.json`, `~/.obor/plugins/`, anything under it, or any parent directory holding it (such as `rm -rf
     ~/.obor`); and denies reads (Read, Grep, and shell reads, including recursive/tree readers over a directory holding
     them) of any file directly in `~/.obor/plugins/<name>/` (its settings and its log), because they hold the owner's
     secrets; `src/` and `data/` below it stay readable. Paths compare without regard to case. Accident guard only: an
     interpreter or script file is not inspected, and a linked plugin's own directory is not covered.
   - worker (Bash): git writes (`commit`, `merge`, `rebase`, `reset --hard`, `checkout`/`switch` to another branch,
     `stash`, `push`); redirections / `sed -i` / `mv` / `cp` / `tee` whose target is a protected file.
   - reviewer, deep dive (Bash): `checkout`/`switch` to a commit only in their own role worktree; no branch, no
     path checkout, no other git write, nothing in another worktree.
   - worker (Edit/Write/MultiEdit/NotebookEdit): target resolved relative to the lane toplevel. Inside the lane ->
     allow, any file (owner 2026-10-28: no "Files you may touch"; placement is checked at accept, only contracts
     are locked), unless a final symlink resolves out of it. Inside another worktree of this repo (main checkout, other
     lanes) or another obor project (a directory with `.obor/config.json`) -> deny. Elsewhere (temp dirs) -> allow.
   - every non-lead role: `rules.protected_files` → deny. Exception (user 2026-10-14): a worker in its own lane may
     write a protected file that its task's stored spec names as an exact path (no glob) under "Protected files this
     task may edit" — the spec is the lead's authorization for that task. The guard reads it from the store's `lanes`
     and `specs` tables (read-only, the current rev; `docs/state-model.md` "The log"); a store it cannot read unlocks
     nothing.
3. **Stop - worker: `task_done` required.** The hook reads the lane's row read-only: while the lane's task awaits its
   `task_done` it blocks once per stop loop with the hint (call `task_done` with the report, the sections being the four
   built-in ones — Summary, Self-check, Skipped, Open questions; or, to ask, a `Blocked:` report naming what you need:
   `docs/state-model.md` row 16a). No done file, no block count. A stop it lets through in the active stop loop while
   the task still awaits its `task_done` goes to serve as unreported, which records the worker's question at once
   (`docs/state-model.md` row 16c).
   The row and the finish: `docs/state-model.md` ("The log", the `lanes` bullet, and its last paragraph, the worker
   Stop hook).
4. **SessionStart** (`guard.SessionStart`): prints the `obor: role …, lane …, task …` line, the protected files the
   stored spec unlocks (or that the lane has no row), the hooks this role runs under and the role-text line. It
   tells serve the agent's session (the store records it; serve down: nothing) and, for an opencode lane, the
   plugin marker. The agent is the derived name, so a restored pane has no "lost identity"; the renames herdr
   needs are serve's.
5. **StopFailure** (`obor hook stop-failure`, Claude Code fires it instead of Stop when a turn ends on an API
   error: `error` `rate_limit`, `overloaded`, `billing_error`, … `unknown`, and `error_details`): appends the raw
   `error`/`error_details` with a timestamp to `.obor/state/stop-failure.log` and sends serve one `stopped` request
   (the agent, its role and lane, the error and details); serve down: exit 0, nothing else. Never a block. Serve's
   fact and lines: `docs/state-model.md` row 50 (a role agent's `[obor] <agent> stopped: <error> (<details>)` instead
   of its brief's finished line; a worker's needs-you, carried in the `stopped` fact itself). A worker's stop
   ends on its next turn: its `UserPromptSubmit` and `Stop` hooks send serve one `turn` request (serve down:
   nothing, the stop ends on a later turn).
6. **Wait hooks** (`hooks/hooks.json`: `PermissionRequest` with no matcher, `PostToolUse` matching
   `AskUserQuestion|ExitPlanMode`, `Interrupt`, `Elicitation` and `ElicitationResult`, each running `obor hook wait`;
   the turn hooks post `event: turn` last; Codex's are its start's `-c hooks` options): the agent's wait on the
   owner, reported to serve as a status and a note ("Machine load", Hook waits).
7. **Codex's hooks** are its start's `-c hooks` options (`kinds/codex/kind/hook.go`; how Codex trusts them: "Machine
   load", Hook waits):
   - The guard: a `PreToolUse` group on every tool runs `obor kind codex hook guard`. It maps the call by its tool table
     (`kinds/codex/kind/guard.go`) to the events of item 2 and answers a deny as `permissionDecision: "deny"` with the
     guard's line. A patch is one write per path it names. A call that names another directory is still checked from the
     session's directory, so it counts as this agent's. A call to an MCP server the project's `.codex/config.toml`
     declares passes. A tool with no row is denied by name.
   - Codex allows a call whose hook fails, so the guard's group sets `onFailure="block"` and its command keeps its exit
     code; the other groups' commands end in `|| true`.
   - The guard cannot see text typed into an open terminal session, because Codex runs no hook for `write_stdin`. Every
     start therefore sets `features.unified_exec_tty=false`, and an agent cannot run a program that needs a terminal; a
     project that needs one sets the key back in its `.codex/config.toml` or `agents.kinds.codex.args`. A subagent's task
     text is encrypted, so no rule reads it; the subagent's own calls are guarded.
   - On a question tool the waits' group and the guard's both run, and a deny wins.
   - A lead's `UserPromptSubmit` and `Stop` hand it its lines ("Lines to the lead").
   - Codex's `SessionStart` gives the role's `obor show` line alone ("Shown"); it runs no wrong-tab guard or worker Stop hook of
     obor's: the worker prompt carries those rules and the session context's.

## Service managers (launchd on macOS, systemd on Linux)
Two user jobs per host (`internal/service`): on macOS, two LaunchAgents in `~/Library/LaunchAgents` (`RunAtLoad` +
`KeepAlive`); on Linux, two systemd user units in `${XDG_CONFIG_HOME:-~/.config}/systemd/user`
(`obor-serve-<escaped name>.service` per project and `obor-web.service` per machine) when a systemd user manager
answers with that directory on its `UnitPath` (`systemctl --user show -p UnitPath`). The same `obor serve
install|uninstall|restart` and `obor web open` commands manage both backends. Each carries the caller's
PATH and the terminal's own variables as the installing caller had them (`internal/service`): a per-shell fnm entry
on that PATH (`fnm_multishells/<id>/bin`) is written as fnm's stable default alias when it exists and dropped
otherwise, and a plist differing only in PATH is current, so a new shell's PATH alone reinstalls neither agent. The
one PATH that is not current is the one macOS gives an app (`/usr/bin:/bin:/usr/sbin:/sbin`, in a plist a click on the
obor app wrote) when the caller has another: the terminal's CLI, which obor web runs for the Terminal view, is not on it.
- **The program** of both is `~/.obor/bin/obor from <kit> serve|web` when that file is executable: the release binary
  the installer copies there (darwin), one file at a fixed path so a Developer ID signature names it
  (`docs/research/macos-signing-plan.md`); `obor from` replaces itself with `<kit>/bin/obor` (the shim), which picks the
  kit's binary as for any command, so serve's self-restart and binary following are unchanged. Without that file
  (a checkout that never ran the installer) the program is `<kit>/bin/obor` directly. A plist in the other form is not
  current, so the next `obor serve install`, `obor start` or `obor init` rewrites it.
- **The name macOS shows** for both (Login Items, notifications) is `obor`, from a small signed app: opening it
  runs `~/.obor/bin/obor from ~/.obor/kit web open --alert` (below), or opens README's install section in the browser
  when obor is not there; no address of obor web is in the app. The installer copies the kit's
  `macos/obor.app` to `~/Applications/obor.app`, and a plist in the relay form names it
  (`AssociatedBundleIdentifiers`, `dev.foksa.obor.app`) while that app is installed. Without the app the plist has no
  such key and macOS shows the name on the signing certificate; the key counts only when the app and the program carry
  the same Team ID (`docs/research/macos-app-name-plan.md`). The owner signs the app once (`sh scripts/sign app`), it
  is committed, and every release ships it unchanged.
- **`obor.serve.<name>`**, one per project: `<kit>/bin/obor serve` in the project's main checkout, its output in
  `.obor/state/logs/serve.log`. `obor serve install` writes and bootstraps it (`obor init` runs that), `obor serve
  uninstall` boots it out and removes it, `obor serve restart` kickstarts it.
- **`obor.web`**, one per machine (the page covers every project): `<kit>/bin/obor web` on its default listen
  `127.0.0.1:6267`, its working directory the user's home, its output in `~/.obor/web.log` (a machine path, not a
  project's). Who starts it: `obor serve install` (and `obor init`, which runs that) installs it or refreshes a stale
  plist; a current plist whose label is loaded is left alone. A serve launchd starts (`obor serve`) and `obor web open`
  install it only when launchd does not have it loaded, and never restart or replace a loaded `obor.web`, whatever its
  plist holds. The installer (`install.sh`) starts nothing. `obor serve uninstall` removes it only when no other
  project's `obor.serve.*` plist is left.
- **`obor web open`** opens the page in the default browser, with or without a project: it starts `obor.web` by the rule
  above, waits up to 10 s until `/api/v1/meta` answers as obor web, then opens `http://127.0.0.1:6267/`. A failed
  install, no answer in time or another program on the port opens nothing: one FAIL line that names the cause and
  `~/.obor/web.log`, exit 1; `--alert` (the obor app) shows the line in a macOS alert too.
  On macOS a `--target` first goes to the target's terminal pane when `notifications.click` says so (Owner
  notifications, the click).
- A web agent whose port is held (a hand-started `obor web`) fails to bind, writes one line naming the port and the
  error and exits non-zero; launchd's throttle starts it again. It hunts no free port.
- `obor status` shows it under serve's: `web: <launchd|systemd> pid <n> · http://127.0.0.1:6267` when the service
  manager runs it, `web: could not ask <backend>` when the manager cannot be queried, or `web: not running (obor serve
  install)` when its job is missing or not loaded; no line on a host without a service manager (`launchd` on macOS,
  `systemd --user` on Linux).
- **Machine-wide plugins (`internal/plugins`, `cmd/obor/plugin.go`, `plugin_update.go`, `webplugins.go`):** `obor web`
  runs the machine's plugin supervisor (`docs/agents/plugins.md` is the author contract).
  - **The list** (`~/.obor/plugins.json`, version 1): records each plugin's `name`, `source`, `linked`, `ref`, `path`,
    `commit`, `enabled`, and `restarts`, written atomically (mode `0600`, final symlink refused) under a file lock with
    a revision check. A linked directory is recorded by absolute path; a git repository (`https://`, `ssh://`,
    `file://`, SCP syntax, or GitHub `owner/repo`) is cloned to `~/.obor/plugins/<name>/src/<commit>` with hooks,
    symlinks, and submodules disabled and pinned to its full commit. `obor plugin add|remove|update|enable|disable|restart|set`
    refuses any caller with `OBOR_ROLE` set (owner in a plain terminal tab only); `add` and `update` confirm before code
    runs (`--yes` does not skip confirmation when an update changes `run.command`, `needs`, or `settings`), and `set`
    stores owner values in `~/.obor/plugins/<name>/settings.json` (mode `0600`), reading `secret` values with no echo or
    from stdin, never from argv.
  - **A plugin's settings** (`settings.json`, `{"version": 1, "values": {…}}`; `internal/plugins/settings.go`): a secret is
    stored as `{"secret": "<text>"}` and any other value as plain JSON, so what the owner typed as a secret is known as
    one without the manifest. Each value is read by itself (`ReadStored`): a key the manifest does not have is left out
    of the start, and a value of another type is refused, never shown, and the plugin is in `needs settings` until it is
    entered again. A file in another form is refused whole. A save holds the list's lock too and refuses a plugin that is
    not listed or is being removed.
  - **The supervisor** (`internal/plugins/supervisor.go`): one per machine, whichever `obor web` holds
    `~/.obor/plugins/supervisor.lock`, with no plugin in the list too, and records its `PATH` in `state.json`, which
    `obor plugin add` checks against (any other `obor web` finds the lock held, runs none, and tries the lock again
    every 30 s; on takeover after a dead `obor web`, it ends recorded process groups still running from
    `~/.obor/plugins/state.json`). It polls the list and
    settings files every 1 s, and polls `OBOR_WEB_URL` (the reachable Tailscale address for other devices, if any) every
    30 s. Before each start it checks enabled, git checkout bytes/mode/kind against the pinned commit (`changed on disk`
    on mismatch), `obor-plugin.json` (`api`, `min_obor`, `platforms`, `name`), `needs.programs` and `run.command[0]` on
    `obor web`'s `PATH`, and required settings (`needs settings`); writes effective settings (owner values plus manifest
    defaults) to `~/.obor/plugins/<name>/settings.effective.json` (mode `0600`) and ensures
    `~/.obor/plugins/<name>/data/` (mode `0700`); and launches `run.command` in its own process group with a built
    environment (no `OBOR_ROLE`, `OBOR_LANE`, `OBOR_PANE`, or terminal variables; `OBOR_NO_SELF_HOST=1`, so `OBOR_BIN` is
    the installed obor, and `PYTHONDONTWRITEBYTECODE=1`, so Python adds no file to a checkout). Stdout, stderr, and supervisor lines
    go to `~/.obor/plugins/<name>/log` (rotated at 5 MiB to `log.1`). Stops send `SIGTERM` to the group, 5 s grace, then
    `SIGKILL` (bounded at 10 s when `obor web` exits or follows a new binary). Unexpected exits restart with 1 s–60 s
    exponential backoff, reset after a 30 s run; 5 consecutive exits without a 30 s run set `failing` (retrying every
    60 s). A start that a check refuses is tried again every 60 s. A plugin that is down posts one owner note (kind
    `plugin`, "Owner notifications").
    `~/.obor/plugins/state.json` is written by that `obor web` only.

## Serve's work: merge and dispatch
Serve dispatches waiting tasks (`obor dispatch … --after`), gates, merges, runs the nightly full check
(`nightly.at`) and sends each needs-you as an owner note ("Owner notifications"); `obor status` shows needs-you, serve up/down, the last
full check and the pause.

**With no terminal** (its stream ended, or serve started with it down) serve stays up, subscribes again at most 5 s
apart and works from the fresh snapshot once the terminal is back. Meanwhile:
- Every step that reads panes or agents waits: no task takes its next step, and no line reaches the lead.
- The nightly runs at its time, because it needs the repository alone. A needs-you that its end raises is recorded.
- The rules that declare `needsNoTerminal` run ("Change rules" 1), with no adapter that reads a pane. A line to the lead
  they record is delivered once the terminal is back.
- Every other rule waits for the first fresh snapshot. What it recorded stays as it is: an open `agent.waiting` stays
  open, also across a restart of serve, and a rule's needs-you stays in force.
- A quiet period that ends meanwhile gets its summary at the first connected pass, because the summary lists the dialogs
  observed then.
- `obor status` names the outage on serve's line: `terminal: herdr not running since Dec 17 05:10 (21h)`, or
  `not connected` in place of `not running` when the terminal runs and refuses the subscription.
- After 5 minutes the owner gets one note (`terminal_gone`, "Owner notifications").

**A project with no agent goes to sleep** (rule `sleep`, `internal/app/sleep.go`): serve stops its own project once no
agent of it was live in any pane for 24 hours and no work is open. A project that does not merge goes to sleep too.
- **Live** is any agent in the project's group, and one in another group whose pane has a project agent's label and
  cwd, whatever its status (idle, waiting on the owner and unknown included). So is a pane with such a label and cwd
  whose foreground program is not its shell while no agent is reported there, such as an agent at its trust dialog
  (`livePanes`, `cmd/obor/kindswitch.go`; read at most once a minute); a labelled pane at its shell is not. An agent
  seen live starts the 24 hours again.
- **Time that no read covers** (no terminal, a failed read of a pane's processes, a restore, a config that does not
  load, serve down) does not count.
  Past 10 minutes of it the 24 hours start again, because an agent may have come and gone unseen. A serve restart goes on
  with the count (`.obor/state/no-agent.json`); `obor start` of a stopped project starts it again.
- **Open work holds the stop, not the count**, because a nightly every night would else start the count again every
  day: an open task, a waiting dispatch, a queued or open review, an open brief, a running or due nightly, an effect
  that runs (a merge, a publish), a pending self-restart. A wait on the owner, a watch, an undelivered line, a needs-you
  about a line or the disk, and a nightly that low disk holds do not hold it.
- **The stop** is `obor stop "no agent for 24h"` (`sleepSelf`, `cmd/obor/sleep.go`) in a process that outlives serve (a
  session of its own; under systemd also a scope of its own, because systemd ends the unit's whole control group). Its
  output is `.obor/state/stop.log`, the last such stop's only. It stops no agent: under its pause, and again just before
  serve goes down, it reads serve's status (`awake`) and the terminal's panes, and refuses on a live agent, open work or
  a failed read. A refusal is one line in serve's log and a try 10 minutes later, never a needs-you.
- **A stop that is cut** leaves `.obor/state/stopping`. Serve's next start undoes the stop, so the project is awake;
  `obor lead` and `obor start` wake the project from that file as from the marker. A stop that still runs finds its file
  gone and refuses.
- **The owner** gets one note (kind `needs_you`): `asleep: no agent for 24h; obor lead wakes it`, which `obor status`
  shows in the project too. The stop waits while quiet hours would hold that note, because no serve is left to send it
  in the morning.

- **merge** (Go `internal/checks`, run by obor serve's gate; `obor nightly` and the after-merge commands share its runner):
  scratch worktree detached at the target; `--no-ff --no-commit`; `lanes.links` symlinked into the scratch;
  `lane_setup`, `merge.compile` each under its timeout (without `merge.compile`, a moved candidate runs `merge.check`
  there; the task's lane runs the tests, "Where tests run"). The outcome is one
  line: `MERGED … | CONFLICT in <scratch>: … | RED … | HOLD … | FAIL …`. Counts (`checks.output.summary`, each alternative
  summed over a chained command's parts) and seconds go in the MERGED line; a RED names the `checks.output.failure` matches and
  the log. Commit messages carry the worker label. Every command's full output is kept in
  `.obor/state/logs/<task|nightly|milestone>-<name>.log`, so a RED can be triaged without a re-run.
  `merge.style` is the commit a task lands as (owner 12-16), read at each gate, so a project may switch it at any
  time: `merge` (the default) a merge commit, `Merge T-xx: <title>`, its parents the target and the submitted lane
  commit; `squash` that merge's tree as one commit on the target, `T-xx: <title>`, its one parent the target, the
  same message body (the spec revision and text, the worker's Summary) and date. The merge, its conflicts, the integrator's
  resolution and every check are the same in both styles: only the candidate's commit differs. Nothing reads the
  style back from git: whether a task merged is serve's own record (its `merged` fact, the lane row's landed head);
  the readers of the target's history take either subject (`Merge T-xx:` or `T-xx:`: the merge evidence of a hand
  merge, the release's review guard and its "predates" check), so history made in either style stays readable.
- **dispatch** (obor serve, `internal/app`): branch from the root's current branch; refuse unless the lane is `free`
  (or `dirty-free` with `--force`) and its agent is not working/blocked; `checkout -B`; the `lanes` row records the
  dispatch; **launch** a fresh worker (`Agents.Launch(Launch{Fresh: true})` with env, label and the dispatch's
  model's args; the one start below) whose
  first prompt is the work job's wake, `[obor job <id>] call the obor job_next tool now (connected; it returns your job)`. The worker's `job_next` is the
  delivery. No screen reading. An undelivered wake is retried after 5 minutes, then becomes needs-you. A spec's optional
  `Priority: high` header puts a waiting dispatch ahead of ordinary waiting dispatches for the next free lane.
- **sendback** (`lane.sync`, `internal/checks/lane.go`): a fix attempt (after a red gate, the integrator's sendback or
  the lead's `obor resume --sendback`) first merges the target into the lane's branch, in the lane, at the target sha
  read then; the fix job goes out after it and says which: `merged` (serve committed `Merge <target> into task/T-xx
  (obor: fix attempt <n>)`, its sha), `current` (the branch holds the target already), `conflict` (the merge aborted,
  the lane as it was, the files named; the worker fixes the branch as it is and the integrator resolves
  the conflict at the gate) or `dirty` (uncommitted changes, nothing touched).
  obor's links come out of the merge's way and are put back once it is committed or aborted. A first dispatch, a
  drive and a move run no sync. Rows 24a and 24 of `docs/state-model.md`.
- **drive** (owner 2026-11-03): the owner iterates by hand on a task's branch in a plain interactive agent (role
  `driver`: a lane's write limits and push denial, commits on its branch, no job pull, Stop-hook demand or wrong-tab
  guard), then lands it through the same gate, integrator and merge. A drive is a task on a lane, so the dispatch's
  machinery does the work. `obor drive <name>` is a new task (spec `Owner drive: <name>`) dispatched as a drive onto
  the first free lane (owner 2026-11-05: a drive is for new work; no take-over of a worker's task). After lane.prepare the task is **driving**: serve sends it no
  jobs, no watchdog watches it (no idle or stall needs-you), a merge watch has no line for it; the CLI starts the drive
  agent in a pane placed as a lane's (a lanes tab). `obor land` (a clean worktree; it commits nothing) records the submission
  on the owner's behalf, the summary as its report; from there it is an ordinary submitted task, and after the merge
  agent.stop stops the drive agent. A red gate, the integrator's sendback or hold go back to driving with one line to
  the lead, never to a worker; `obor drop` works on it unchanged. The drive and the lead message each other:
  the drive agent's `obor tell-lead "<text>"` (role driver only; its lane from its cwd) is fact message{driver} to the
  lead, the line `[obor T-xx drive] <text> (reply: obor resume T-xx "…")`, delivered as every lead line; the lead's
  `obor resume T-xx "<text>"` on a driving task needs no question in force: fact answered{driver} to the drive agent,
  the line `[obor answer] <text>` delivered as an answer to a worker is (when its pane is idle). Each such answer is its
  own line (a newer one ends no older); a land or a drop closes an undelivered one unsent. The drive agent's first
  prompt names both.
- **Role worktrees** (owner 2026-11-05): the reviewer and the deep dive run in their
  own worktree `<lanes.dir>/<role>`, detached at the head serve marks reviewed (`refs/obor/reviewed`); serve moves it
  there at a review's start, at each verify and at a brief to an idle deep dive, so it is never stale, and merges go on
  while they work (no merge hold). They may check out any commit there; their review files are written to the main checkout's
  `docs/reviews/`. The integrator has its own worktree `<lanes.dir>/integrator` for its review jobs; its resolve jobs
  work in the scratch (`<lanes.dir>/merge`). Only the lead works in the main checkout among the merge-loop roles.
  A review's close commit names its reviewed sha, its covered tasks (`Covered:`) and its start sha (`Start:`);
  the scope, `review due` and the release check read those. A fix task's spec line `Fixes: RV-<n>` (rule
  tier) links it to that review: the link is read from the dispatched tasks' stored
  specs, not recorded. The verify is a rule: while the review is open, its linked tasks that were not dropped have all
  merged, a finished verify does not cover them, and the reviewer has no open brief and is idle, serve moves the
  reviewer's worktree to the integration head and briefs the verify in the same session. A verify that fails (the
  reviewer stopped, a newer brief replaced it, its git failed) leaves the condition true and the next pass briefs again
  (one line to the lead per failure). Only the reviewer's finished line ends a verify and covers its tasks. `obor
  review close` is refused while a linked task is open or merged and not covered (`--force`: the owner's word). A spec line `Review: on merge` (rule tier), or the spec's `Difficulty: hard` while `reviews.hard_tasks` is not false (default true), makes serve
  record a review request once that task merged (never for a spec with `Fixes:`: its verify is its review) and no request is open or review started since; it waits for an open cycle's
  close like any request. `reviews.due_after` (default 3; 0: never) sets how many unreviewed merges make `obor status` say `review due`; the release check and other review rules stay as they are.

## Machine load
Many lanes on one machine (load 20–50 on 10 cores; obor-kit and axis-alies share it) turn timing-based tests RED.
- **Merge window:** serve's gate runs the checks (`docs/state-model.md`, rows 18–33). Worker prompts/skills say: focused
  tests while iterating; before `task_done` the tests the project's worker doc names (obor-kit: its packages only,
  2026-11-05); the gate runs the class check. A moved target is merged and compiled again in the gate, never
  tested again: the accept binds to the task's own patch, which a move keeps. A project without `merge.compile` runs
  `merge.check` on the moved merge instead, as a lane test runs it (the lane env, one retest of a red's failing tests):
  a moved candidate never lands with nothing run.
- **Hook waits** (`internal/app/hookwait.go`): an agent's own hook reports its wait on the owner, and serve keeps one open
  wait per agent. The event log owns it (next point). `obor hook wait` reads `{cwd, session_id, event, id, type, text}` on
  stdin and posts the `wait` request `{agent, session, event, id, type, text}` (with `background: true` for Codex's background question):
  `event` is `start`, `end` or `turn`, `session` the one that asks (a subagent's own), `type` `question` or `permission`, `text` the question, or a permission's tool and command. It prints
  nothing and exits 0 whatever happens; its one attempt ends after 500 ms. A post that fails leaves no record: the
  terminal's own `blocked` and the kind's dialog rule on the screen stand.
  - Serve records each change as it happens, whatever the pane's status: a start as fact `hook.wait{agent, pane, session,
    id, dialog, text, background}`, an end of any cause as `hook.wait.ended{agent, session, id}` (task key `msg`). The open
    waits are the fold of these facts alone, live and after a restart. A change the log refuses is an error to the hook,
    and the wait stays as it was.
  - A start opens the agent's wait in place of an open one, with no end fact for that one. Serve refuses a start whose
    agent's pane it cannot tell.
  - An end with an id closes the wait of that id. An end with none closes its session's wait. Codex's async question ends
    by the prompt that carries the ask's id: its hook posts the end with that id.
  - A turn event of the session the wait names closes it: the Stop, StopFailure, UserPromptSubmit and SessionStart hooks
    each post `event: turn` last, and agy's PreInvocation posts it (a cancelled turn has no Stop). A subagent's wait
    outlives its parent's turn.
  - Claude Code's hooks report its waits: `PermissionRequest` starts a `question` for `AskUserQuestion` with its
    questions as text, any other tool (including `ExitPlanMode`) a `permission` with the tool and its command;
    `PostToolUse` on `AskUserQuestion` or `ExitPlanMode`, and `Interrupt`, end the session's wait with no id;
    `Elicitation` starts a `question` with its message and `ElicitationResult` ends it (its `elicitation_id` as the id
    when it carries one). `kinds/claude/kind.WaitEvent` maps each hook event to `obor hook wait`'s input. An approved
    permission has no hook event: the terminal's word ends its wait (below).
  - Codex's hooks report its waits (`kinds/codex/kind/hook.go`): each start with a kit registers seven groups as
    `-c hooks.<Event>` beside the guard's, each running `obor kind codex hook`, which posts what `WaitEvents` reads from the
    event and answers only a lead's lines and `SessionStart` (the role's `obor show` line, "Shown"). `PreToolUse` on `request_user_input_async|request_user_input` starts a `question` (its `tool_use_id` as the
    id), `PermissionRequest` a `permission` with the command and its description, `PostToolUse` on `request_user_input`
    ends that id, `Interrupt` ends the session's wait, and `Stop` and `UserPromptSubmit` are turn events. A
    `UserPromptSubmit` that carries the answers to background questions ends each by its id instead.
  - Codex runs a hook only when it is trusted: the start's `-c hooks.state` gives each group's `trusted_hash`, computed
    as Codex computes it (`HookHash`; undocumented), so Codex asks nothing and the user's `config.toml` is not written. A
    hash Codex refuses stops the start at "Hooks need review", which herdr reads `idle`: the kind's dialog rule reads it
    as a `trust` dialog, so the pane is `blocked`. The fallback is the owner's switch, off by default:
    `--dangerously-bypass-hook-trust` in `agents.kinds.codex.args`; it also runs the user's and the project's
    unreviewed hooks. A `hooks` key the args set is left to them: args that set `hooks.PreToolUse` start an agent with no
    guard.
  - The wait closes when its pane closes, leaves the terminal's snapshot or runs no agent, and by the terminal's own word that
    the pane moved on (`hookWait.endedBy`), live and after a restart: the terminal begins `working` (it read otherwise before, or
    serve sees the pane for the first time), for every wait but a background question; or it leaves its own `blocked` for `idle`
    or `done`, for a permission with no id. A question stays through that second one: a terminal can read `idle` while text
    stands in the question's free row.
  - While a wait is open, the pane its terminal reads `idle` or `done` is `blocked`; `working` stays `working`.
  - **A subagent's permission** (`subagent` on the wait: Claude's `PermissionRequest` with an `agent_id`, whose session is its
    parent's) follows the screen alone, the one exception to "`working` stays `working`": herdr reads a named Claude session
    `working` through that dialog. Serve reads the pane's screen every 2 s while the wait is open; with the kind's dialog on it
    the pane is `blocked`, whatever the terminal says, else the terminal's word stands. The wait ends when its dialog was seen
    and is gone, when 10 s of good reads never showed it, when its pane goes or when another wait replaces it; no turn event,
    end or word of the terminal ends it. A failed read counts for nothing.
  - A restarted serve has the wait each agent had last: the newest start, or none after its end.
  - The agent's `agent.waiting` fact (Watchdogs, below) follows its hook wait: when the wait opens, is replaced or ends
    while the pane stays `blocked`, serve records the fact again under the same `since`, with the hook's source, id,
    session and text, or without them after an end. The toast and the Telegram push stay timed from the first one.
  - The wait is a status and a note: obor builds no form from it, answers nothing through it and checks only a
    subagent's permission against the screen.
- **Watchdogs:** a stalled or blocked worker and a pane that exits are serve's facts (`needs-you`), recorded and
  notified by the merge loop (`docs/state-model.md` "Timers"). A blocked agent's needs-you and the owner's toast are
  worded from the text of the agent's open hook wait, else from the dialog's type (the pane's note's, else the kind's
  dialog rule on its screen): at a question "waiting at a question: answer it in its terminal" (obor reads no question from the screen; a terminal whose note names the
  question, hc and Rex, shows it in the parenthesis as it shows any note), at any other the pane's note and its
  screen's last lines.
  Every agent the observation finds blocked (lead, workers, role agents) also gets one fact `agent.waiting{agent,
  task, pane, dialog, note, since}` per wait (task key `msg`; with an open hook wait also `source: hook`, the ask's `id`,
  its `session` and `hook_wait`, the seq of its `hook.wait` fact; recorded again when that wait changes) and
  `agent.waiting.ended` when the wait ends: the feed's record of a
  wait on the owner's input, for consumers such as the Telegram plugin (`mods/needs-you-telegram`, which pushes a wait still
  open after `push_after_min` minutes); status and the web ignore them.
  A role agent's wait also reaches the lead, once per wait, at the moment its note is due ("Owner notifications", the
  delay): the line `[obor] <agent> waits on the owner: <what it waits on> → obor read <agent>`. The lead cannot answer
  it; it knows why the agent stands still, and that Claude Code refuses an unanswered permission by itself after about
  2 minutes. Settings do not hold the line back; a wait that ended before it is due sends none. A role agent's trust
  dialog is a needs-you, so its line goes at once.
- **Dispatch:** refuses a lane with uncommitted leftovers (`dirty-free` → FAIL unless `--force`).
- **Low disk** (`internal/app/disk.go`): free space on the project volume below 5 GiB (`diskLow`, checked every 3
  minutes and before starting a gate or nightly) raises `needs-you{disk low: <N> GiB free on <root>}` (task key `disk`)
  and holds gates and nightly until space recovers.

## Wrong-tab guard (2026-10-08 — user request via the axis-alies lead)
When the user types into a worker's pane by mistake, the worker must not act on it: it first replies
`I am worker <agent> on <task>. Did you mean to type here?` and continues only on confirmation.
- Every line obor delivers (typed, or posted to a session's inbox) starts with `[obor ` or, for serve's own lines,
  `[obor] `: a job's wake `[obor job <id>]` (the only thing sent to a worker), another agent's or project's line
  `[obor <sender>]`, and serve's lines to the lead ("Lines to the lead"). Nobody messages a worker; its question is
  answered by `obor resume`.
- `obor hook user-prompt-submit` (UserPromptSubmit): role worker only; prompt starts with `[obor `, `[obor] ` or `/`
  (slash command), or is one of Claude Code's machine envelopes (opening tag at the start, closing tag at the very end: e.g.
  `<task-notification>`, and `<agent-message from=…>` (a subagent's hand-back) and `<cross-session-message
  from=…>` (another Claude session's SendMessage); Claude Code 2.1.312 gives the hook no origin field for these, only
  the prompt; the captured payloads in `internal/guard/testdata` are the contract, captured again when the pinned
  Claude Code version changes) → nothing. A raw post to the inbox socket arrives bare: obor's pass by their tag; an
  untagged one cannot be told from typing and is guarded. Otherwise inject context instructing the agent to reply exactly with the question above (agent
  name from the store's `lanes` row or `OBOR_LANE`, task from that row) and not to run any tool until the user
  confirms in the next message. Accident guard, not a security boundary (the tag is not secret).
- Handoff reminder: the same hook, for the lead whose session context is above
  `agents.handoff_tokens` (`0` = off), adds a reminder to every prompt: hand off at the next logical break, not
  mid-work. It is a reminder, not a block: the agent picks the break, writes the Handoff section of `BACKLOG.md` and
  commits it (the lead; the integrator hands off after the merge in hand, with a plain `obor restart <you> --fresh`),
  then runs the handoff restart `obor restart <you> --handoff`, which from its own pane is scheduled: the start's
  argv is built first, so a start the build would refuse fails in the foreground and nothing is scheduled; else a
  detached run waits until the agent is idle and restarts it fresh, and its failure notifies the owner (the agent, the
  FAIL line and the run's log). That restart's first prompt is the role's handoff form
  (`/obor:lead handoff`): the session runs its start checks and continues from the Handoff's next steps. `--handoff`
  implies `--fresh`, and only the lead takes it: a non-lead agent refuses it in one line. A session the owner starts
  (`obor lead`, a `/clear`, a typed `/obor:lead`) gets the role's plain prompt and presents the state and the options
  instead, and starts no work until the owner picks one.
- Worker skill/template/prompt: the same rule in words, the fallback for a Codex lane, whose prompt hook hands a lead its lines alone.

## Git hooks layer
A second layer that doesn't depend on agent hooks (also covers Codex/opencode lanes and humans).
- Shipped in the kit as `githooks/` (`pre-commit`, `pre-push`, the runner `_hook`) and `githooks/chain/` (a file per
  client-side hook git runs, each sourcing `../_hook`). `obor setup githooks` (and `obor init`) sets `core.hooksPath`
  in the project's repo config (shared by all worktrees) to `chain/` only when there is something to chain (a recorded
  `obor.hooksChain`, or an executable `.git/hooks/<name>` other than those two), else to `githooks/`: a commit then
  runs two cheap hooks, not twelve. A project that already has its own `core.hooksPath` keeps
  its hooks: setup records it as `obor.hooksChain` (git config) and `--remove` puts it back.
- Every hook first runs the project's own `<name>`: `<obor.hooksChain>/<name>` when a chain is recorded (nothing when
  it lacks that hook), else `.git/hooks/<name>`; args and stdin pass through; its failure is the hook's result where
  git uses one (not for the post-* hooks). Then obor's rule, for `pre-commit` and `pre-push` only. Without
  `.obor/config.json` a hook only chains.
- serve's own commits (submit, the gate's merge commit, the amend) pass `--no-verify`: the project's checking step is
  `merge.check`, not its commit hooks; git still runs `prepare-commit-msg`.
- `pre-push`: a shell with no `OBOR_ROLE` (a person) pushes; the block is for agents (every supported agent
  start sets `OBOR_ROLE`). A caller with a role asks the binary (`obor whoami --can-push`, hidden, exit 0/1:
  `config.MayPush`, a role that is not lane-bound and is in `rules.may_push`, the rule the agent guard's
  `checkPush` uses). For a role it fails closed: no binary, a stale one or a hang past the watchdog refuses,
  naming `rules.may_push`.
- `pre-commit`: refuses in a lane worktree unless `OBOR_MERGE=1` (set by serve's gate for its commands and scratch
  commits) or role `driver` (`OBOR_ROLE=driver`, `obor drive`); in the main checkout git can't tell a `commit -a` from
  a normal commit, so nothing is checked there (the agent guard covers `commit -a`).
- obor has no rule of its own in `post-merge` / `post-commit` (serve dispatches the waiting tasks, `--after`, and runs
  `merge.after` in the main checkout after a merge); a project's own still run through the chain.
- Self-restart (a graceful exit): `after_merge` restarts nothing itself, a build in `after_merge` reaches serve through binary following: serve ends itself the way a signal does — it cancels its context, running gates end their process groups as at any
  shutdown, and it exits 0 — and launchd's `KeepAlive` starts the new build, which replays a done step (no second merge
  or command; work in flight folds as at any restart). No `launchctl kickstart -k` on itself: that signal is not known
  to be a TERM, and a SIGKILL would orphan a gate's process groups; `obor serve restart` keeps kickstart for a restart
  by hand. launchd's serve exits for launchd to start it again; any other serve (in a pane, on Linux, launchd's agent
  not installed) execs the kit's shim itself once it has ended (below). Calls during a restart: serve
  binds its socket only once its log is replayed (it logs `replayed N records in X s`), so no call is
  admitted to wait; a caller retries a refused/missing socket or a lost reply every 500 ms with the same call id until
  its own deadline (`wire.Verdict`'s table: a CLI verdict or MCP tool 15 s, a hook's turn/SessionStart 8 s,
  stop-failure 5 s; the last try starts 200 ms before it): a restart that ends before that last try lands the call
  once, a longer one fails it at its deadline with nothing left waiting to be applied. A call already admitted (a
  verdict waiting for the scratch or the verdict lock) runs under serve's 60 s context, not the caller's: its timeout
  is an ambiguous outcome; check `obor status` before retrying by hand (accepted). `obor status` does not retry (`serve is not
  running` during a restart). 
- Following a new obor binary (`internal/selfexec`): serve and `obor web` each watch the binary
  the kit's shim would run (`<kit>/dist/obor` when executable, else `~/.obor/bin/obor-<VERSION>-<os>-<arch>`; kit
  root `project.KitRoot`). It counts as new when it is another file (dev/inode) than the running one, executable, at
  least 5 s old, and its `version` exits 0 within 2 s; a process not started on the kit's candidate (a test binary, a
  lane's own build) never follows, and after the exec the running binary is the candidate, so there is no loop. A
  rollback counts as much as an upgrade (no version order); a kit checked out at a new tag before its binary is fetched
  names a missing file: no trigger until it is there. Serve asks on its own 30 s timer, herdr connected or not (the
  watchdogs' tick counts only while it is), and takes the self-restart above: at
  once when idle (no effect running, no nightly, no verdict call admitted), else at the first pass after the work
  ends, and at the latest 30 minutes after the binary was seen (`followWait`: the work still running is cut and
  replays); work of a task waiting on a person holds nothing back, and a pending restart holds nothing back; never while a main-checkout writer (`config_set`, `review close`) is admitted, and none is admitted
  once the restart is decided; serve logs the candidate binary (path, version) once, and what holds a pending
  restart at each change; `obor status` shows `restarting serve` meanwhile with the same holds, and a failed restart is a needs-you
  `serve restart on the new obor binary failed: <err>` (key `serve`), not tried again by that serve. A serve launchd
  does not run execs `<kit>/bin/obor serve` after it has ended: same pid, same pane; Go's files are close-on-exec, so
  the flock goes with the exec, and the new serve takes it and removes a leftover socket. Web asks every 30 s: before
  exiting or execing, it stops its plugins (in at most 10 s; `cmd/obor/webplugins.go`); a web its service manager runs
  exits 0 for the manager to start the new build, as serve does there; any other web execs `obor web --listen
  <the address it bound>`, so its URL stays and the page's streams reconnect. `scripts/ship` restarts nothing: its last line says they follow within 30 s when idle, else when their work ends (30
minutes at most). A
  candidate speaking another herdr protocol restarts into today's warning.

## Machine-wide check slots
Both workspaces share one machine, so heavy test runs take a slot from one **machine-wide** slot dir shared with
axis-alies: `checks.slot_dir` (kit default `/tmp/obor-check-slots`; env `CHECK_SLOT_DIR` overrides; machines shared with
axis-alies set `/tmp/axis-check-slots` in `.obor/local.json`), `checks.heavy_at_once` (default 2,
env `CHECK_SLOTS`). `obor run <heavy command>` acquires a slot before running (waits with a line every 30 s; stale
slots with a dead PID are reclaimed; released on exit incl. signals) and also waits while the `merge-running` marker
exists; serve's gate runs its checks with `CHECK_PRIORITY=merge` (reserved slot, never waits on worker slots,
creates/removes the `merge-running` marker). The slot file format must match axis-alies `scripts/checkSlots.ts`
(merged 2026-10-08) exactly: files `slot-0`…`slot-<N-1>` and `merge-running` in the dir, created exclusively
(O_EXCL — bash `set -C`), content `<pid> <epoch ms>\n`, a file whose PID is dead is reclaimed once (unlink + retry),
release only if the file still holds our PID. Workers don't start while a live `merge-running` exists; a merge claims
`merge-running` (waits only for another live merge marker, never on worker slots).
**Stale reclaim (agreed with axis-alies 2026-10-08):** reclaiming a slot or marker whose holder PID is dead
is serialised per path by an atomic `mkdir <path>.reclaim` guard: inside the guard re-read the holder, unlink only if
it is still the same dead PID, create the file, then `rmdir` the guard. A guard older than 10 s is stale and may be
removed. Normal acquisition (no stale file) is unchanged. axis-alies ports the identical rule to checkSlots.ts.
**Per-project merge marker + block cap (agreed with axis-alies lead-mp 2026-10-08):** the marker is per project, `merge-running-<project>` (`<project>` = the project's name: `project.name`, else the main checkout's base name; env `CHECK_PROJECT` overrides;
content unchanged). A worker check waits only for its **own** project's live marker; **every** live marker of any
project counts as one occupied slot toward `checks.heavy_at_once` for everyone (load stays machine-wide). A merge waits only for
its own project's live marker. Cap: a marker older than 900 s (its epoch ms field)
stops blocking its project's workers (it still counts as a slot). A legacy `merge-running` (no suffix) is read as a
marker of an unknown project. axis-alies has the same rule in checkSlots.ts with project `axis-alies`.
**Slot handed to the command (2026-10-10 lead-mp report):** `obor run` for a heavy command exports
`CHECK_SLOT_HELD=<the slot it claimed>` (and keeps `CHECK_PRIORITY`) to the command, so a slot-aware runner inside
(checkSlots.ts) reuses that slot instead of claiming a second one, and the check's timeout never includes a slot wait.
obor-kit uses its own slot dir.

## Skills: only the lead's is model-invoked (2026-10-13)
`lead` is the one self-chosen skill: a lead must find its way back after `/clear` and a handoff. Workers, the
integrator and reviewers are always started by obor, so their text comes from the kit (`templates/agents/<role>.md`)
through the dispatch prompt and the SessionStart role-text line — one source per role, and Codex lanes (which read no
Claude skills) get the same text. Rarely needed lead procedures are side files of the lead skill. `setup`
carries `disable-model-invocation: true`: only a person starts it (`/obor:setup`); a lead uses the CLI
(`obor setup …`) instead. A role runs only under obor (`obor setup role <name>`, or `obor restart <agent>`, then
`obor brief`): no skill puts a running session into one. User decision 2026-10-13.

## Change-based merge checks
A UI-only task shouldn't fail its merge on an engine/AI soak test. Skipping is allowed only when a project guard
proves the skipped code can't depend on the changed code (e.g. an import-direction test: engine/AI never import UI).
- Config `merge.by_path.rules`: ordered list `[{ "name": "ui", "paths": ["src/ui/**", "e2e/**", "*.md"], "run":
  ["check_ui", "e2e_touched"] }, { "name": "core", "paths": ["src/engine/**", "src/ai/**"], "full": true }]`;
  `merge.by_path.guard`: a command name (e.g. `check_imports`). Each changed file of the candidate (the slot's merge of the task
  onto the target: `git diff --no-renames --name-only <target>..<candidate>`, listed by the lane's test) gets the first class whose glob matches. **Neutral** files (`merge.by_path.no_check` globs, default `["docs/**"]` (`*.md` would match nested product files; list root .md files explicitly);
  2026-10-09 user) never decide the class: they only need the guard. **Partial** = every non-neutral file matches a class
  that has `run` and is not `full`, whether one class or several (all files neutral → partial `neutral`, guard
  only) → run `guard` once, then the `run` of the distinct matched classes in config order, a command two classes
  name once (each a `commands.<name>`, with `OBOR_CHANGED_FILES` = path to a file listing the changed paths);
  Otherwise (any unmatched file, a matched `full` class or one without `run`, no
  `merge.by_path.guard` configured, or `OBOR_FULL=1`) → the full path: `check`, then the run of each matched class marked
  `also_on_full`. The result says `partial:<class>` or `full:<reason>` (the file that decided
  it). A failing guard → RED (never falls back). These checks run in the task's lane (see "Where tests run").
- `obor nightly`: `check` + `check_milestone`, each skipped when unset, in its own nightly worktree
  (`<lanes.dir>/merge-nightly`, not the merge scratch) at `merge.target_branch`'s head (whatever the main checkout has
  checked out), under the merge window; its scrub between the gating checks and the rest resets the worktree to that
  head and links the lane links again (the reset's `clean -fdq` takes them), so `nightly.also_run` runs with them; it then
  backs the store up, asks serve to prune the branches of tasks merged over 7 days ago (a non-gating line,
  `prune: N branches (oldest merge <date>)`; never `--unmerged`, never worktrees) and runs `nightly.also_run` in order, after the gates (each a `commands.<name>` that is no
  gating command; non-gating, one report line — its last output line — never RED, a nonzero exit a `WARN` line,
  and every `WARN`/`SKIP`/`FAIL` line it printed below it); writes `state/last-full-check`
  (`<sha> <epoch> GREEN|RED <summary>`); removes the nightly worktree once `full-check.json` and `last-full-check` are
  written, still under the nightly lock (`git worktree remove --force`; a removal failure is one `WARN` detail line,
  never RED; an interrupted run leaves the worktree for the next run to reset, and the next run adds it when missing);
  prints `NIGHTLY GREEN …` / `NIGHTLY RED …` last. `nightly.at` is its
  switch: set (`"HH:MM"`), serve runs it every night at that time, whatever merged since (it runs more than
  the merge gate) and with or without a terminal; unset, never. The lead or the owner switches it with `obor nightly on HH:MM` / `obor nightly off`
  (serve's `config_set`: one commit on main; counts from serve's next pass, no restart; a run in progress is not
  stopped). Serve records the outcome (`docs/state-model.md` row 45); `obor status` prints the next run (`nightly
  check at HH:MM (in …)`, or `nightly: off (obor nightly on HH:MM)`) and the last full check and its age.

## Pruning task branches and worktrees (`obor prune [--dry-run] [--unmerged]`)
A call to serve, which owns the fold and the main repo's git writes. A branch goes only when serve's fold records its
task as merged (or landed outside the app), never by ancestry: the gate merges a candidate commit, so a merged task's
branch is not an ancestor of the target. `--unmerged` adds the branches of tasks dropped over 14 days ago. Never:
a branch outside `task/`, a task still open or waiting, a task the fold does not know, a branch checked out in any
worktree. A worktree goes only when it sits directly under `lanes.dir`, is a lane beyond `lanes.count` or the worktree
of a role not in `agents.roles`, holds no task and is clean (dirty, or holding commits no branch or tag has: listed and
kept); a registered worktree whose dir is gone is `git worktree prune`'s. Every deletion prints and logs its tip sha
(`deleted task/T-xx (was 1a2b3c4)`; `git branch task/T-xx 1a2b3c4` brings it back while git has the commit); a run
that deleted something records one fact `pruned` listing them. `--dry-run` prints the same list and deletes nothing.

**Pruning unrecorded sessions (`obor sessions prune [--dry-run] [--yes]`, `internal/sessions`):** machine-wide cleanup
of agent CLI sessions that no project's store records (recorded sessions belong to serve's `session.delete`), in two
classes — probe leftovers and unrecorded worktree sessions under any listed project's `lanes.dir` (stopped projects
included) with no live pane in that worktree. Default is a dry run counting sessions by class, project and kind; `--yes`
deletes through each kind's `delete-session` handler, skipping any project whose store or terminal cannot be read.

## Check tiers
Long property gates and soak runs stay out of per-task merge checks: fixing what they find later is cheaper than
waiting on every merge.
- `merge.check` is the merge check: what every merge must pass, kept to a few minutes at a lane's CPU budget
  (an adopter without classes runs it in every lane; what is slower goes in `check_milestone`). A project with classes
  (obor-kit) runs it only on a full lane and at night; a class's `run` commands ("Change-based merge checks") are its
  per-merge tier. `nightly.slow_check` is the long tier (property gates, soak; obor-kit: `make vulncheck`); a slow
  test that must run per merge is a class's `run` command.
- A task's lane test runs only per-merge commands, as "Change-based merge checks" lists them. `check_milestone` never
  runs there.
- `obor nightly` runs the milestone tier, as "Change-based merge checks" lists it; **non-blocking** (reports, never
  holds merges; serve's nightly run records `needs-you{full-check RED <sha7>}`).

## Where tests run: the lane, the slot, the nightly
A task's tests run in its own lane, not in serve's merge slot; nothing is reused from an earlier run,
and tests have one split, not tiers.
- **The slot compiles.** Serve's merge slot merges the task onto the target in its scratch worktree and runs
  `merge.compile` only (obor-kit: `make check-compile`: build, gofmt, vet, deadcode; no `go test`), after
  `lane_setup`. A red compile holds the merge; no check of the classes runs there. Without `merge.compile` a lane
  input runs nothing in the slot, and a moved input (its target moved after its lane test) runs `merge.check` there
  with the lane env and the lane test's retest: red holds the merge. `obor init` suggests `merge.compile` from a
  `typecheck` script, never a `build` (a script name is no proof the command type-checks what the check covers);
  `obor init` warns when it is empty and `merge.target_branch` is the repository's default branch.
- **The lane tests.** Serve then checks the candidate out, detached, in the task's lane worktree (the lane must be
  clean; its branch is checked out again afterwards, what the checks changed discarded). It lists the changed files
  (`<target>..<candidate>`) into `.obor/state/lane-changed-files-<lane>` as `OBOR_CHANGED_FILES`, classifies them,
  runs `lane_setup`, then the checks "Change-based merge checks" names for the result. `lane_setup` runs first and
  holds no slot: the sequence's first check command acquires a worker-priority pool slot (never the merge marker),
  kept through the guard, the class checks and the retest and released after them, so `checks.heavy_at_once` bounds how many lanes
  are in their check sequence at once, not setup.
  Compile and the nightly run at merge priority (they claim the merge marker); each keeps its slot from its first check
  to its explicit release, its setup exempt.
  A red that names its failing tests and packages is rerun once at the same commit by `merge.retest`
  (`{tests}` joined by `merge.retest.join`, default `|`; the packages in `OBOR_FAILED_PKGS`); green then is the
  step's green and the flake is logged as retried. The nightly's `check` and `check_milestone` retest the same way:
  a retest that saves a red leaves the nightly GREEN, its line naming the rerun. The names come from `checks.output.failure` lines read by
  `checks.output.failed_test`/`failed_package` (unset: no flake parsing). Retried failures are appended to
  `.obor/state/flakes.jsonl` (nightly `race` runs excluded); `obor flakes` (`cmd/obor/flakes.go`,
  `internal/checks/flakes.go`) prints a read-only summary of tests that failed and passed on retry over the last 7
  days.
- **Lane env.** Every process in a lane gets `OBOR_LANE_CPUS` (`lanes.cpus`, default 2) and the project's
  `lanes.env` (values with `{cpus}` replaced by that budget). The lane test also exports
  `CHECK_CPUS` = the lane's budget. obor-kit's `lanes.env` sets `GOMAXPROCS` and `GOFLAGS=-p={cpus} -trimpath`.
- **`obor run <heavy command>`** takes a check slot, exports `CHECK_SLOT_HELD`, `CHECK_CPUS` (`checks.cpus_per_check`, else
  `max(1, cores / checks.heavy_at_once)`) and, in a lane, `OBOR_CHANGED_FILES` (state file `.obor/state/run-changed-<lane>`): the
  lane's files against its merge base with `merge.target_branch`, committed and uncommitted (untracked too), the run marker not,
  computed from the lane's content tree built with a temporary index (`GIT_INDEX_FILE`, `add -A`): no write to the
  lane's index or history. It writes no receipt.
- **A lane tests with importers**: the lane's class check covers the changed packages and the packages that import
  them; the slot's compile catches an importer's build break.
- **The nightly** runs what "Change-based merge checks" lists, on the target's head: it covers what a moved candidate
  publishes untested when `compile` alone ran (owner 11-09: `main` moves at release); without `compile` the moved
  candidate runs `merge.check` in the slot.
- **A worker runs unit tests; the lane test and the nightly run the rest** (owner 2026-11-08).
  A worker's `go test ./<pkg>/...` is plain: it runs the unit tests of its package. A test that needs real git,
  a real socket or a built binary sits in a file with `//go:build integration`; every check that gates or measures
  (the lane test, the nightly, `vet`, `deadcode`, the budget) passes `-tags integration`. The live
  conformance tier (`make conformance TIER=live`, one throwaway session per kind) runs for each agent kind when its
  version differs from its last green run (`make conformance-live`, `scripts/conformance-live`, in `nightly.also_run`),
  and by hand; the nightly runs the static tier, the budget (`make check-budget`, tests/budget: the size ratchet on
  wall time, git processes and slow tests) and one race-detector run (`make check-race`: the data race count,
  non-gating) from `nightly.also_run`: nothing skips a test in a lane.
- **The generic mechanism, and obor-kit's mapping.** A class's `run` names commands; a Go project narrows its test
  to the affected packages. obor-kit's `check_affected` is `make check-affected`, which runs the kit tool
  `tools/affected` (`go run ./tools/affected`) and then `go test`
  on that list with `$CHECK_CPUS` as `-p`. The tool reads `$OBOR_CHANGED_FILES` and prints the affected package import
  paths one per line (a changed file maps to the package of its nearest directory that holds one, and with the
  packages that import it, except a `_test.go` file, which selects its own package only), none when no package is affected, or one
  `full: <why>` line: a changed `go.mod`/`go.sum`, a file matching a `-full` glob the Makefile passes (build files
  and shared test support: obor-kit lists `Makefile`, `internal/testkit/**`, …), a removed package, or an unset or
  unreadable list.
  When it cannot make a list, the Makefile runs the full suite. The `go` class (`cmd/**`, `internal/**`, `kinds/**`,
  `tools/**`) has `run: ["check_affected"]`; the other classes map the non-Go files to the checks that read them
  (`check_web`, `check_release`, and `check_affected` for the `readers` class), and `merge.by_path.guard` covers the
  rest. The Go-specific residue is the project's: `lanes.env`, `checks.output.failed_test`/`failed_package`,
  `merge.retest`, the Makefile.
- **The page's own suites run in the gate** (obor-kit). `check_web` runs the page's Go tests and then `make web-test`
  (svelte-check and Vitest) against `web/node_modules` linked from one machine-level copy per
  `web/package-lock.json` (`scripts/web-deps`): `make web-deps` builds the copy with `npm ci --ignore-scripts` once per
  lockfile (the network, outside the check), so a gate worktree links it instead of running npm ci. A lockfile with no
  prepared copy is the script's SKIP line and runs no page suite: never a red. The nightly's non-gating `web_e2e`
  command runs the page's browser suite (`make web-e2e`), from the same copy.

## Stable channel (owner 2026-10-30)
Other projects never run obor from this repo's main checkout (every merge here would change their live tooling).
They use one kit per machine, `~/.obor/kit`: a link to the newest release tag's installed tree (`~/.obor/kits/<tag>`,
moved by one rename), made by `install.sh` (RELEASING.md), with `obor` linked into `~/.local/bin`. When the kit's
binary is missing or stale, the no-binary rule runs the newest release binary already in `~/.obor/bin` that
`bin/checksums.txt` verifies, saying so on stderr before the repair hint ("Hooks"). A release is tagged only after
its merges are reviewed and verified; adopting leads hear of it by `obor send`. Each project's serve and `obor web`
follow the new binary automatically ("Following a new obor binary"); `obor serve restart` forces an immediate restart.

## Shipping the binary (bin/obor the only bash)
`bin/obor` is a small self-contained bash shim (no other kit file sourced):
- **Self-host**: inside an obor checkout (main or lane worktree: `bin/obor` plus a plugin.json named `obor`) it
  re-execs the main checkout's `bin/obor`, so a lane never runs its own stale build; `OBOR_NO_SELF_HOST=1 ./bin/obor`
  runs a lane's own; kit-owned callers (hooks, MCP servers) pin `OBOR_NO_SELF_HOST=1`.
- **Binary:** the kit's dev build `dist/obor` when present (run as is: a stale one says `unknown subcommand`, `make
  build` fixes it), else `~/.obor/bin/obor-<version>-<os>-<arch>`, version = the kit's `VERSION`;
  missing → fetched from `bin/release-url` with curl and checked against `bin/checksums.txt` (`make
  release` keeps that catalog cumulative). It exports `OBOR_PLUGIN_ROOT` and `OBOR_VERSION_SOURCE` (dev build /
  kit default) and execs `<binary> <subcommand> …` for every other subcommand (a hook runs on it as a child); an
  empty or malformed one gets usage, exit 2.
- Hooks: the `has` check and the no-binary rule ("Hooks").

## Terminal integration (2026-10-09 — user direction)
obor should be as simple and as integrated as possible: the terminal's own status is the source of agent state
(herdr's agent detection; on hc and Rex, the status each agent reports itself, OSC 7501, which the terminal relays and
`internal/progstatus` alone interprets for every adapter: its word decides, `error` as idle, and its blocked kind and msg or an error's msg are the pane's note, sanitized and shown on the agent's
`obor status` line, a blocked pane's needs-you and the web, never decided on); obor does no
Claude/Codex screen parsing of its own beyond what exists, and removes it as the terminal grows the API. obor ships no
herdr plugin: serve restores its panes itself ("After a herdr restart" above).
- **The terminal is the project's**: the one `obor lead` (or `obor init`) is called from, kept in
  `.obor/state/terminal-kind` (the one source of the kind, read at serve's start): herdr, the default, hc
  (herdr-core, experimental: hc ≥ 0.1.21, its live tier does not gate) or rex (Rex, experimental: the `rex` CLI on
  `PATH`, never guessed in the app bundle; a status counts only while its reporting process holds the block's
  foreground; its live tier does not gate). The pane variable is the kind's own (`HERDR_PANE_ID`, `HC_TERMINAL_ID`,
  `REX_BLOCK`), never another kind's; a block inherits the Rex server's environment, so `REX_BLOCK` wins over any
  inherited name; an empty `OBOR_`/`HERDR_` name reads as unset. Called from another terminal than serve's (no
  terminal: serve's stays), obor lead moves the project there: while an agent of the project (lead, lane worker, role
  agent) is live in the old terminal it refuses, naming each and its pane ("<name> runs in herdr: <agent> at <pane>.
  Use it there, or `obor restart <agent> --stop` and run obor lead here again"), and nothing changes; else serve goes
  down (launchd's agent uninstalled; a serve launchd does not run refuses the move), the kind is recorded and serve's
  records of the old terminal are dropped (`terminal-instance`, `terminal-runs`), serve is installed again on the new
  terminal, its panes are identified afresh, and the lead starts in the caller's pane.
- **herdr's server** (macOS): before each subscribe serve starts `herdr server` when nothing listens on the socket, and
  never stops or restarts one that runs (`internal/herdr/server.go`). No other obor command starts one.
  - The server outlives serve: it has its own session and process group, the home directory as its working directory
    and `herdr-server.log` as its output. Its environment is serve's without any terminal's, obor's or a Claude
    session's identity names.
  - One serve of the machine starts at a time (a lock beside the socket). The next one finds that server.
  - A server this serve has seen running is started only once it is gone for 30 s: whoever stopped it, an update
    included, may start it themselves.
  - A start that fails is logged once per reason and tried again after 30 s, doubling up to 5 minutes. The
    `terminal_gone` note names the reason.
  - Only the default session's socket and a named session's are started. Any other `HERDR_SOCKET_PATH` is a failed
    start, because it does not say which session's state the server would load and save.
  - On Linux serve starts none: systemd ends every process of serve's unit with it.
- **hc's core** gives every terminal its own environment, and any `hc` call starts a core with its caller's: serve
  starts a core that is down from a scrubbed environment (no other terminal's identity name) and never restarts
  or stops one that runs; serve's connect and `obor setup check` refuse a core whose environment holds another
  terminal's identity ("run `hc server restart --fresh` from a shell outside any pane"). Codex's `--no-daemon` and
  OpenCode's `--standalone` are each kind's fixed start args on every terminal. In any agent's pane but the lead's the
  guard denies the `hc` and `herdr-app` commands that create, end, type into or relabel terminals; reads stay allowed.

## Owner notifications (2026-12-13 — owner; plan `docs/plan/settings.md`)
Serve, `obor web`, and the detached `obor restart` tell the owner what needs a person through **owner notes**: the platform's
desktop backend (macOS: the signed obor.app's spool; Linux: D-Bus), else the terminal's own toast, else the script
fallback (macOS osascript). The chain is chosen once per owner; a click opens obor web on the note's page, or on
macOS the note's terminal pane (the click, below).
- **Kinds:** `needs_you`, `dialog` (an agent at a permission prompt, question or trust dialog), `lead_asks`
  (`obor idle --owner`), `idle`, `restart_failed`, `terminal_gone`, `internet_open` (Tailscale Funnel), `plugin`
  (a plugin that is down, below). Off by default: `idle`, `lead_asks`.
- **`terminal_gone`:** once a serve has found its terminal not running for 5 minutes: "<terminal> isn't running:
  <projects> are waiting for it", and why serve could not start it when its start failed.
  - The delay counts from that serve's own first failed subscribe, so a Mac that boots during an outage gives the
    owner 5 minutes to start the terminal.
  - It takes the desktop path alone (obor.app or osascript on macOS, D-Bus on Linux), never the terminal's toast.
  - Each project's serve is its own process, so the note belongs to the terminal: its key is `terminal/<kind>`, and the
    serves share one record of the outage, `${OBOR_STATE_HOME:-~/.obor}/terminal-gone-<kind>.json`. The first serve to
    find the note due claims it in the record and posts it. A serve that restarts reads the claim and posts nothing.
  - It names the projects on that terminal kind whose serve runs, less those whose settings turn the kind off or mute
    the project. While no project may show it (quiet hours included), no serve claims it: it goes once one may, if the
    terminal is still gone.
  - The first serve to find the terminal back removes the record and withdraws the note, and so does the serve that
    posted it: a D-Bus note can be closed only by the process that posted it. On Linux a note whose serve restarted
    meanwhile stays until it expires (10 minutes). An osascript note cannot be withdrawn.
- **`internet_open`:** while a Tailscale Funnel rule opens `obor web` to the internet (`internal/web/internet.go`), one
  note from `obor web` on the desktop path alone. It is the machine's, of no project, and quiet hours do not hold it.
  Each listen address has its own note: its key, its record and their spelling are in `docs/state-model.md`, "The
  internet note". `obor web` takes every answer of its one Tailscale read (`Server.reach`: the Settings page, the
  plugins' address and the Host check ask it), and asks itself at start and after 5 minutes without an answer. It
  records the note (so a restart sends no second one), and removes the record and withdraws the note once a read of the
  rules says no Funnel rule remains. On Linux a note whose `obor web` restarted meanwhile stays until it expires (10
  minutes).
- **`plugin`:** while a plugin is `failing`, `changed on disk`, `cannot start` or `needs settings`
  (`internal/plugins/notes.go`), one note per plugin (key `plugin/<name>`) from the `obor web` that runs the plugins, on
  the desktop path alone. The last two go once the state has lasted a minute, so an `add` that is still being finished
  sends none. It is the machine's, of no project. Quiet hours hold it (outside the per-project morning summary); the supervisor retries every minute and sends
  it after quiet hours end if the state still holds. `noted` in `~/.obor/plugins/state.json` records it, so a restart of
  `obor web` sends no second one. It is withdrawn once a run lasts 30 s (for `failing`), once the plugin runs or is in
  another state (for the other three), or once the plugin is disabled or removed. On Linux a note whose `obor web` restarted
  meanwhile stays until it expires (10 minutes).
- **The decision** (`settings.Decide`, one function every path calls, the quiet summary included): kind off → dropped;
  a `needs_you` while the project's lead runs and `lead_handles_needs` (default true) → dropped, the lead acts on it;
  project muted → dropped; quiet hours → held (not `restart_failed` or `internet_open`); else shown. Settings change what the owner is
  shown, never what the lead is told.
- **The delay:** a `dialog` or `lead_asks` note goes only once its wait has lasted its delay and still holds; answering
  sooner means no note. A worker's or a role agent's dialog (a lane agent's: the watchdog's `blocked`, a trust dialog)
  uses the shorter of 5 s and `wait_delay`; the lead's own dialogs and lead asks use `wait_delay` (default 60 s). No dialog note goes
  while you are looking at the agent's pane, for every agent (the terminal's focused pane in front, or its obor web
  view seen within 15 s): serve asks once the note is due, and again at each rule pass while you look (the watchdog's
  30 s tick, or the web view's expiry); once you look away with the dialog still open, the note goes at that pass.
  For the terminal, serve asks outside its lock and bounded at 500 ms, whether the Mac is unlocked, in use (input
  within 60 s), the terminal's app is in front and the terminal holds that pane focused (`port.PaneOps.Focused`:
  herdr's `focused_pane_id`, hc's `herdr-app status` focused pane; Rex never). Any error, timeout, unknown answer or
  missing app record is not looking. A dialog note goes away once answered: serve withdraws it (where the notification
  path can) when the needs-you ends or the agent's pane leaves the dialog, also for a wait a restart found open. Each
  needs-you dialog note's outcome is recorded per occurrence: an occurrence with an outcome is not shown again, and a
  pending one follows the rule above after a restart.
- **The click** (macOS; `click`, default `terminal`): `obor web open --target` (the obor app's click, and serve's own)
  resolves the note's project by its name (`~/.obor/projects.json`) and asks that project's running serve to focus the
  target: one socket call, `click_focus` (`wire.ClickFocusReq`: the target's kind and id), sent once. The click runs in
  a bare process (obor.app starts it with no shell `PATH` and none of the terminal's variables) and builds no terminal
  and reads no `PATH` or terminal variable; serve holds the project's terminal environment. Serve resolves the agent (an
  agent target's own name, the project's lead, a task's lane agent while the task holds a lane that has not landed),
  finds its pane by its label and asks the terminal's adapter to focus it (`port.PaneOps.Focus`: the terminal's own
  API), and answers the bundle id of the app to raise (`""` when no app is recorded for the terminal's panes); the
  click then runs `open -b <bundle id>`. Serve builds the terminal for this step so that it starts no terminal server:
  Rex's client passes `--autostart=false` on every call of the step, the pane list included. Any failure (no serve
  running for the project, the terminal not running, the pane gone, Rex's Remote Control off, no app recorded for the
  terminal's panes) or no answer within 3 s (the bound of the call, serve's own work, and the click's wait,
  `settings.Load` aside) opens obor web's page as with `web`, after one log line naming why (never an alert). `web` opens
  the page at once and asks no serve; Linux ignores the key.
- **Quiet hours:** every day; at their end one note per project lists what fell due inside them and is still open.
- **The file:** `~/.obor/settings.json` (machine-wide, `internal/settings/settings.go`, version 1; per-project mute and
  kinds keyed by the registry's name), edited on obor web's Settings page or by hand; the lead may write it, the guard
  denies every other role. Keys: `version` (`1`), `notifications.kinds` (`needs_you`, `dialog`, `lead_asks`, `idle`,
  `restart_failed`, `terminal_gone`, `internet_open`, `plugin`), `notifications.lead_handles_needs` (default `true`), `notifications.wait_delay` (`0..3600`, default
  `60`), `notifications.click` (`"terminal"` default, or `"web"`), `notifications.quiet.{enabled,from,to}` (`"HH:MM"`
  local), and `notifications.projects.<name>.{mute,kinds}` (`mute`: `"on"` or RFC 3339 timestamp). A file that
  does not load: each reader (serve, `obor web`) keeps its last good read; one with none uses the defaults.

## Lines to the lead (2026-10-27 — owner decision)
Serve posts two kinds of lines to the lead (`<project.agent_prefix>-lead`) into its session's inbox (Claude,
OpenCode, agy, pi; a lead with no live inbox takes them through its hooks when they act on the answers), and delivers a
brief to a role agent (posted to a Claude, OpenCode, agy or pi session, typed into another kind's pane); nothing is typed into the pane the owner
writes in, and nothing else goes to a chat agent but a job's wake. State in `docs/state-model.md` row 47.
- **`obor send <project> "<text>"`** (a lead or the owner): `<project>` is a registered project name (`obor projects`,
  or `lead@<name>`), or a path into an obor project. One `obor serve`
  per project (owner decision 2026-10-28): it runs in the project and listens on
  `<root>/.obor/state/serve.sock`, so the request goes to `<target root>/.obor/state/serve.sock`. That serve records
  fact `message` (task key `msg`) and posts `[obor <sender project>] <text>` to its lead's session.
  The own project is refused. A repeated call id gets the stored reply.
- **`tell_lead`** (`obor mcp --desktop`, the owner's desktop app): `<project>` is a running project's name in the
  machine's list only (`project.Projects`; never a path). Serve records the same `message` fact with `From`
  `Claude desktop` and posts `[obor Claude desktop] <text> (sent from the owner's Claude desktop app; it takes no
  reply: answer the owner in your chat)` to its lead; the reply is the `SENT …` line. The text is required and at most
  4000 characters. The line is not the owner's typed prompt: it ends no owner wait and is no approval. The desktop
  server refuses with one line and exit 2 when `OBOR_ROLE` is set or the cwd is in a lane's or role's worktree, so an
  agent never sends as the owner's app. A serve too old for the desktop field refuses with `send: the sender project
  is required`; `tell_lead` reports `FAIL <project>'s obor serve is an older version that takes no message from the
  desktop app: it follows the installed obor when its work ends (30 minutes at most), or restart it` and sends
  nothing else.
- **The machine's project list** (`${OBOR_STATE_HOME:-~/.obor}/projects.json`, `{"<name>": "<root>"}`, `internal/project`
  `projects.go`): obor init, obor serve's start and obor start register a project; obor uninstall removes its entry.
  A stopped project (`obor stop`, its `.obor/state/stopped` marker) keeps its entry: `obor projects`, `obor send
  <name>`, `obor events --all` and obor web leave it out (`project.Projects`; obor start's `starting` marker counts as
  running), and `obor sessions prune` reads it with the running ones (`project.Listed`), so a stopped project's
  unrecorded worktree sessions are pruned too. Before it takes serve down, `obor stop` waits (2 min at most) while serve's
  `session.delete` rule still has sessions to delete (its status' `sessions_to_delete`: the stopped role agents'
  sessions among them, as the rule alone decides; the rule pass runs under stop's pause) and says `sessions: N
  handled (a failed delete is a line in serve's log)`, or past the bound `sessions: N handled, M left: the next obor
  start deletes them`. N is what left the rule's list, deleted or failed. Serve runs the same stop on its own project
  after 24 hours with no agent ("Serve's work: merge and dispatch").
- **`obor stop --free [--dry-run]`** (`cmd/obor/sleep.go`): after the stop, on an already-stopped project too, it
  removes the project's clean worktrees under `lanes.dir` — every configured lane, every role worktree, `merge`,
  `merge-nightly` and any other registered worktree of the repo there, never the main checkout or a path outside —
  through `GitPruner.Dirt` and `GitPruner.RemoveTree`; while any task is open in the event log, every lane worktree
  (`L-*`) is kept (clean or not) and one line names the open tasks (an unreadable event log removes nothing). A dirty
  worktree is kept with one line naming it and why; each removed (or would-remove) line carries the size of its ignored
  files (what `git clean -X` would take), `--dry-run` prints the same lines and removes nothing, and the last line is
  the total freed (or would free). Branches, config
  and the store stay; a live serve or a live agent of the project refuses it (stop's own steps ended both, so this
  guards a race). `obor start` brings missing lanes, role worktrees and scratch back by the paths that exist already.
- **Briefs:** `obor brief <role-agent> "<text>"` records fact `briefed` with a line `[obor <caller>] <text>`
  delivered to the role agent once its pane is idle (a verify into the running session); a stopped one (its labelled
  pane at a shell) is started fresh in that pane with the line as its first prompt. A brief to the reviewer or
  the deep dive moves an idle deep dive's role worktree to the integration branch's head before the brief is
  recorded; nothing waits for a publish in flight. A role agent takes its first prompt this way only (`obor restart`
  takes no prompt): `obor brief <role-agent> --fresh "<text>"` is the same brief, admitted and recorded as any, and
  only then a running agent is stopped and started fresh with the line as its first prompt (a refused brief stops
  nothing; refused for the lead, the integrator and a worker, and with no text). A stopped one starts fresh with a plain
  `obor brief`.
  A role agent is any agent of the config but the lead, the integrator and lane-bound agents (workers and drive
  agents). Once that pane has worked after the brief (after its line was delivered) and is idle again, serve records
  and posts `[obor] <agent> finished (briefed <age> ago)` to the lead's session — or, for a reviewer's review or
  verify brief, `[obor] <agent> finished <RV-n>: <reviews>/<file>.md — <result>` (or `(no Result line)`): one line per
  brief, nothing for task or merge flow. An idle pane is no finish while the agent's last Stop hook reported
  background work still running (a running
  entry of the event's `background_tasks`: a Claude background task, agy's subagent or daemon behind `fullyIdle:
  false`, OpenCode's running subagent; the hook's `turn` request carries it). Claude's own watch on an artifact in its
  session — a running `monitor` entry described `live updates for artifact <url> …` or `presence on artifact <url>` — is no such
  work and holds nothing; every other running entry counts. That hold ends at a later stop that reports none; at
  a new turn (its start, a prompt or a subagent's report, makes the brief follow that turn: it finishes when that turn ends,
  and that turn's stop holds it again if work still runs); at a start of the agent (fresh or resumed: a restore,
  `obor restart`; background work does not outlive its process); or with the agent gone, which ends the brief all
  the same. `obor status` shows a held brief whose pane is idle as `background work`. A held brief whose pane has
  sat identified and ready for 5 minutes with no new turn lines the lead once per hold, `[obor] <agent> is idle,
  its brief still open: it reported background work running (obor read <agent>)`, recorded with the hold fact's seq
  as its key, so a restart repeats none; the brief stays open and finishes as above when the hold ends. A turn that ends on an API
  error (the StopFailure hook) ends the brief with
  `[obor] <agent> stopped: <error> (<details>)` instead.
- **Delivery** is one function in serve (`deliver`, each merge-loop pass): the oldest line per agent, the lead's queued lines as one post per target, one per row; a post's result settles exactly the lines its intent names. The lines
  survive a restart (the log) and a crash may deliver one twice, never not at all; `obor status` lists the ones
  not delivered yet, and one waiting over 24 h is the project's needs-you. Mechanics: `docs/state-model.md` row 47.
- **The idle line** (`skills/lead/commands.md` § obor idle): once the pipeline has stayed empty for a minute,
  `[obor] idle: nothing in flight (last: …) — dispatch next, or obor idle "<why nothing>"`, once per record that ended
  work; still unacknowledged 30 min later, the line again and an owner note (kind `idle`, off by default). An owner-wait
  (`obor idle --owner "<why>"`, idle or not) notifies the owner once (`obor: <project> waits on you`), and while it is
  in force a new state's line is `[obor] idle: nothing in flight (last: …); waiting on owner: <why> — dispatch what
  does not need them`, which needs no acknowledgement: no second line, no idle notification. The lead's own
  dispatch, brief or review request keeps the wait in force. It ends at the owner's typed prompt (the lead's prompt
  hook reports it on a kind with `caps.typed_prompts`: Claude, OpenCode, pi; not agy, whose line turns carry the last
  typed prompt, nor Codex, whose prompt hook does not report it; a Claude prompt whose `source` is not `user`, or that carries
`agent_id`, is not typed). Telling a typed prompt from the CLI's own turns is a guess, so the prompt that ends a wait
says so in the lead's context (`obor (lead): this prompt ended your wait on the owner (<why>)…`) and the lead puts the
wait back when the owner did not type it; it has no time limit; a plain `obor idle "<why>"` ends it; when the owner
  answers the lead some other way, the lead's plain `obor idle "<why>"` ends the wait. State: `docs/state-model.md`
  row 56.
- **A needs-you reaches the lead** (the lead is the one who acts; the owner gets a note only while no lead runs, "Owner notifications"):
  each needs-you fact in force, once, queues the line `[obor] needs-you <task> (<lane>): <cause, one line> → <the
  commands that answer it>` to the lead (row 47).
- **The owner's own prompt is the one text obor types untagged:** `obor prompt <agent> "<text>"` (serve request
  `owner_prompt`, source `cli` or `web`) types it into the lead's, a role agent's or a drive agent's pane as the owner
  wrote it, a draft kept, refused before any key at a dialog or while the agent's CLI takes no input yet, never cut
  (longer than the terminal's `PromptMax`: `too_long`); recorded as fact `owner.prompt`; to the lead it ends the owner-wait; a lane worker or the integrator
  gets `obor resume`; agents are denied it. **`obor interrupt <agent>`** (request `interrupt`) sends the kind's
  interrupt keys without the quit; an interrupted lane worker waits on the owner (no stall) until its next turn start,
  `obor resume` or the task's end; the integrator is refused.
- **Lines to the lead are posted, never typed** (owner 2026-10-28: nothing types into the pane the owner writes
  in, and an idle lead must still be woken; the one exception is the owner's own prompt sent from obor web or
  `obor prompt`, typed untagged as the owner's turn, decisions 2026-12-05). Claude Code binds an inbox socket per session
  (`CLAUDE_CODE_MESSAGING_SOCKET`, with `CLAUDE_CODE_MESSAGING_TOKEN`; needs Claude Code ≥ 2.1.224); every agent's
  SessionStart hook records it as `<root>/.obor/state/inbox/<slot>` in its project's main checkout (0600; a session
  without one removes it): keyed by the project and the slot (`lead`, `reviewer`, `L-03`, the
  drive agent's `L-03/drive` as `L-03.drive`), never by an agent name, so two projects with one prefix keep apart and
  a rename moves nothing. Serve and `obor send`/`brief` read their own project's records, the slot of an agent being
  the one whose derived name it is under the current config (`project.AgentSlot`); there is no global record
  (no record outside the project: a live agent records again at its next SessionStart). Serve posts the line to the socket
  that record names (the auth line, then a
  `user` message; `cmd/obor`'s `poster`): no pane lookup, no idle rule. An idle lead starts a new turn with it, a busy
  one reads it between tool calls; it arrives as a message from another session, and the owner's half-typed draft
  stays in the box. **OpenCode's inbox** is its plugin's: `opencode/obor.js` binds a unix socket per session
  (`${HOME}/.obor/opencode/<session>.sock`, beside its token file; none over a unix socket's 103 bytes) before the
  session's `session-start` hook and puts its path in that hook's env (`OBOR_OPENCODE_INBOX`, the kind's
  `inbox_record`), so the hook records it as the session's inbox: the socket the kind's `deliver` names, the kind's own
  record kept beside it and handed back to `deliver`. `deliver` writes one JSON line `{"type":"user","text"}`; the
  plugin turns each line into `ctx.session.prompt({sessionID, text, metadata: {obor: "line"}})`, delivery `steer`
  (OpenCode's default): idle → a turn starts; busy → the line waits for the running model step or tool, nothing is
  interrupted; the owner's draft stays. The socket is removed when it closes and when the process exits. No record, or
  its socket gone → the lead's hooks take its lines when they act on the answers (next bullet), else the line waits,
  untried; a refused dial (a socket file nobody listens on) → fact `failed` with its reason, shown in `obor status`
  and the needs-you, and the record marked refused: the lead's hooks take its lines until the session records an inbox
  again (a lead line is never typed).
  There is no ack: `sent` means handed to the socket, as a typed line's means handed to herdr. **agy's inbox** is its
  language server's: `agentapi send-message <conversationId> <text>` (agy's own `agentapi`) starts a turn in an idle
  session and reaches a busy one at its next model call, the owner's draft kept; it arrives as a system message. Its
  address and token (`ANTIGRAVITY_LS_ADDRESS`, `ANTIGRAVITY_CSRF_TOKEN`) are only in the environment of the commands
  the agent runs, never its hooks', so **any `obor` command** (every one but `obor hook`, `obor kind`, `obor mcp` and
  `obor from`)
  run with a role and the kind's `inbox_record` variables in its env (the address, the token,
  `ANTIGRAVITY_ROOT_CONVERSATION_ID`, the root of the conversation the command runs in, so a subagent's command
  records its agent's conversation; never agy's `ANTIGRAVITY_AGENTAPI_EXE`: the record is the agent's to write, so it
  names no program) writes the session's inbox record from that env (`guard.CommandRecord`; the same file, 0600; the
  kind's own record kept whole, marked as one the kind sends with): a lead's start checks (`obor whoami`, `obor
  status`) create it in its first turn, with no instruction to the model, and every later command refreshes it (a new
  token after an agy restart, a refused mark cleared). A record that names its socket itself (Claude's) is its
  SessionStart hook's alone; a SessionStart removes a record its env does not carry (a new agy conversation's, until
  its next `obor` command). The kind's `deliver` sends the line itself (`agy agentapi send-message`, agy from serve's
  PATH, with the record's address and token, only to `localhost:<port>` or `127.0.0.1:<port>`: another address is no
  inbox): the kind delivered it, no socket, no ack. A refused send
  (agentapi's non-zero exit: a stale token, one per agy start; the token's lifetime is unprobed) delivers nothing:
  fact `failed` with its reason, and the record is marked refused, so it is not live and the lead's lines go through
  its hooks until a command of the session records it again; a line goes once across the two paths (next bullet). A
  lead of a kind with no inbox (Codex) takes its lines through its hooks when its transport acts on their answers (next
  bullet), else they wait.
- **A lead with no live inbox takes its lines through its hooks** (owner 2026-11-22: the lesser mode), when its
  kind's hook transport acts on the hooks' answers (`agents.Caps.HookAnswers`, the manifest's `caps.hook_answers`).
  One rule decides how a lead's lines go (`agents.LeadLines`): posted when its kind has an inbox (`agents.Caps.Inbox`)
  and its inbox record is live (`project.InboxLive`: it names a socket that is there, or the kind sends with it and no
  send with it was refused); else through its hooks when its kind has that cap; else they wait. Serve reads it with
  the lead's identified pane's kind (else its configured one), the lead's hooks and `obor whoami`'s `lines:` with the
  kind the session runs as; each reads the record. When it says hooks, the delivery pass
  holds the lead's lines (`<lead>'s kind has no inbox: its hooks hand it its lines at its next prompt or turn end`, or
  `no inbox recorded for <lead>: …` for a kind with an inbox, in `obor status` and the 24 h needs-you; `obor send`'s
  reply says it queued them so, with the `obor restart` hint when no session is recorded), and its hooks ask serve for
  them (`lead_lines`):
  `user-prompt-submit` adds them as the prompt's context, before the handoff reminder; `stop` blocks the stop with them,
  so a lead that just finished goes on with its lines. Within an active stop loop (`stop_hook_active`) the stop hook
  asks nothing and the stop goes through, and a background run of the lead's own blocks first (its lines wait). Serve
  hands the lines queued for the lead, one per row, as one post (an open post's members first, as a post goes again)
  of at most 8,000 bytes (`hookBytes`: Codex cuts a hook's text above 2,500 tokens, and a line cut away would count as
  delivered): the oldest lines that fit, at least one, and the rest at the next ask. Serve records it as a post's delivery (intent `deliver.<first seq>{to, lines, via: hook}`, result `sent`, each other
  member's own result): a line handed out is delivered, never handed out or posted again, and `obor status`, the 24 h
  needs-you and a needs-you line's repeat read that delivery. A repeated call id gets the same lines; there is no ack:
  `sent` means handed to the hook. Any other lead is refused (a live inbox's lines are posted there). Once per line
  across the two paths: a line posted through the inbox is delivered and never handed out by the hooks, and a line is
  claimed by one path at a time (the pass posts no line a hook call is handing, a hook call hands no line a post is
  sending). An idle lead whose lines go through its hooks asks nothing: it is reached by `obor status` and the
  needs-you notice (an owner note while no lead runs), its lines waiting for its next prompt or turn end. A lead with
  neither a live inbox nor the cap gets nothing through its hooks: its lines wait, untried and never
  recorded as delivered (`no inbox recorded for <lead>: …` in `obor status`), and the 24 h needs-you reaches the owner.
- **Role agents' lines go as the pane's kind takes them** (`agents.Kind.Deliver`), only while that agent's pane
  is idle or done (the rule of job delivery): a kind with an inbox (Claude, OpenCode, agy, pi) gets the line posted to its
  session when its inbox record is the live session's in that pane, else typed into the pane as its job wakes are (a line
  to an idle identified agent never waits on a missing or mismatched record); a post refused before a byte went out
  (a dead socket: `os.Stat` passes, the dial refuses; agy's refused send) makes the next attempt typed, the pane
  re-checked idle first. Any other kind (Codex) is typed into its pane (`agent.prompt`, `herdr.Panes.Type`), no Escape,
  no screen read, no clear. A typed line herdr refuses because the pane is blocked (`blocked`, `agent_blocked`) is a
  refusal before typing: fact `failed`, retried at a later pass. For Claude the inbox ends the dialog class (a typed
  line landing in a Claude Code dialog): a post cannot reach a dialog; a session behind an open permission dialog
  reads it when its turn continues, and it cannot answer the dialog.
- **A queued line is in one state** (`queued.state`, its moves in one function): *waiting* (nothing
  went out; why: the pass's hold — busy, not identified, no record — else its last refusal's reason, both in `obor
  status` and the 24 h needs-you), *sending* (its delivery claimed or its intent in the log: a byte may have gone
  out), *sent* (a result, also `sent: <error>` after a byte) and *retired* (it ends undelivered). A refusal before a
  byte (fact `failed`) puts it back to waiting with its reason; replay folds the same records to the same state. An
  answer's line retires once its question is settled another way — the worker submits or asks again, takes its job again (`job_next`), the task is
  unblocked, dropped or rejected, a newer answer or resume comes: waiting, at once; sending, it is marked and
  stays until its outcome (it may have landed, as a brief's does): sent, or retired by a refusal before a byte,
  or by the next pass closing its open delivery unsent (result `retired: …`, a crash's cut delivery).
- **Job wakes go the same way** (owner 2026-10-28): a worker's or the integrator's wake to a Claude, OpenCode, agy or
  pi session with an inbox record is posted, `[obor job <id>] call the obor job_next tool now (connected; it returns your job)` as typed (no `ctrl+u`, the same intent and
  result, `docs/state-model.md` "Prompts": a wake is harmless twice). Another kind, a pane serve does not see, or a
  session with no inbox record (a session its SessionStart hook did not register) is typed as before: a refused wake
  would strand the worker until a restart, a typed one reaches it as it always did.
- **Finding the pane**: one identity table per project, derived each pass
  from proofs (session record > serve's own start > label; herdr's agent name is never read by the table), answers
  which pane an agent runs in (Identified, Ambiguous: two panes with equal proof, or Unavailable) and which agent a
  pane runs; every configured agent is a candidate. Every line, brief and job wake is addressed to the identified
  pane's id right before it goes; ambiguous or unavailable, it waits (lead lines are posted by inbox record,
  pane-independent). **Every start asks it first** (owner 2026-11-11, `docs/research/start-identity-advice.md`):
  launch's `Locate` sends serve's `where` request, adds the terminal's live holder of the agent's name (read once,
  the weakest claim) and decides runs / ambiguous / free / cannot tell before any stop, label, env line or session
  record; restart, stop, serve's starts, setup, `obor lead` and `obor drive` all go through it. Serve down: a start
  that would add an agent is refused while a live agent pane of the project is not labelled for another configured
  agent. Only a label naming another configured agent reserves a pane. Mechanics: `docs/state-model.md` row 48.
- Only for projects with a merge loop (an integrator role): the loop's pass is the delivery's clock. `obor send` and
  `obor brief` to a project without one are refused (`merge loop off …`), as `obor dispatch` is.

## opencode lanes (2026-10-17 — user direction)
opencode runs no Claude Code hooks. The kit ships `opencode/obor.js`, an opencode **2.x** plugin (default export
`setup`; opencode 2.x's plugin runtime API is undocumented, found in the binary: a dispatch warning shows when it
stops loading). It holds no obor rules: each hook maps opencode's event to the Claude Code hook event JSON and runs
`obor hook <name>`, so the guard and the session context stay in the Go binary. `tool execute.before` →
`pre-tool-use` (a deny throws, which aborts the tool with obor's line; an unreadable patch is denied). An OpenCode
tool the plugin does not map goes to the guard as `unguarded` (`tool_input.tool` its name, `tool_input.why` "obor has
no rule for OpenCode tool <X>: update obor"), so an opencode update that adds a tool shows as a named deny for obor's
agents, never a silent bypass. `execute` (Code Mode, the carrier of every MCP tool) and the tools with no guard rule
(`read`, `glob`, `grep`, `list`, `skill`, `question`, `webfetch`, `websearch`, `subagent`; a child's calls reach the hook
under its own session) pass as they are; `execute`'s inner calls reach the hook as `<namespace>_<tool>`, and one passes
only when `ctx.tool.list()` gives it a namespace and the runtime reports that MCP server connected (`ctx.mcp.list()`;
obor's own always), never by prefix: a plugin's namespace is no
server's and goes to the guard as unguarded. OpenCode's own tools (`opencode_*`) are classified one by one:
`worktree_create` and `worktree_remove` go as the guard's `Bash` event for the git command they run (`git worktree
add`, `git worktree remove [--force]`), `session_move` goes as unguarded with the transport's own reason (an obor
agent stays where obor started it), `session_rename` and its read tools (`worktree_list`, `models`, the MCP resource
readers) pass, and any other is unguarded. OpenCode's tool catalog is re-probed on an upgrade
(`docs/research/opencode-tool-names.md`). The session context
→ `session-start` (with the session id the plugin's events name, so the session is recorded and a restart resumes it
with `--session <id>`; a resumed start runs it at plugin start, the id read from `OBOR_OPENCODE_RESUME` (the kind's start sets it on a resume and unsets it on a fresh start; the plugin's server process inherits the TUI's env, not its argv), so the session's
inbox exists before its first turn). Only the agent's own session runs it: the plugin asks `ctx.session.get` once
per session, and a session with a `parentID` (a subagent's) is a child, never started, recorded or bound.
**Subagents.** OpenCode's `subagent` tool returns at once: an agent that waits for its subagents ends its turn, and
OpenCode wakes it with each result (a message that passes no `prompt` hook, so no `user-prompt-submit` runs for it).
Each subagent that runs under a session as its turn ends, nested ones included, is a running entry of its stop's
`background_tasks`, dated by its own last turn start, step or tool call (`active_at`), so a waiting worker is neither
nudged nor an unreported stop, and a role agent's brief stays open. The
plugin's record is OpenCode's `session.execution.*` events, because its plugin API has no call that lists what runs. A
running subagent's turn start, steps, tool calls and turn end date the root session's token file, so the stall timer
runs only while the agent and its subagents are all quiet; a subagent whose end never came holds a worker no longer
than `staleBg` (`internal/guard/stop.go`: running work is stale when neither the lane nor any `active_at` is newer) and
the stall rule allow. A subagent's `job_next` or `task_done` is refused in
the plugin: the agent itself reports. A worker's `task_done` while subagents run is refused once, naming their count
and how to wait for their results; the next call goes through, and a turn with none running or a new subagent resets
the refusal. A worker's generated config denies the tool; the project's own `opencode.json`
ranks above it, so an `allow` there lets the project's OpenCode workers, and no other kind's, use subagents. Every event
carries `agent_kind: "opencode"`. The plugin acts on the hooks' answers (`caps.hook_answers`): `user-prompt-submit` runs in the
session `prompt` hook, before admission, and its `additionalContext` is appended to the prompt's text (the model and
the owner see it, and the session keeps it); a stop's `{"decision":"block","reason"}` becomes
`ctx.session.prompt({sessionID, text: reason, metadata: {obor: …}})`, which starts the session's next turn, and the
stop ending that turn carries `stop_hook_active: true`. A prompt that carries `metadata.obor` `stop` is that reason:
the prompt hook runs no second `user-prompt-submit` for it (an inbox line, `metadata.obor` `line`, runs it as a typed
prompt does). The plugin is also the session's inbox ("Lines to the lead": a socket per session, recorded through
`session-start`'s env). A failing hook leaves the prompt as typed, except the guard: it allows a call only on exit 0,
and denies on exit 2 with obor's line and on every other outcome (another exit, a kill by a signal, a timeout, no
binary) with a repair hint. opencode lanes run `opencode --auto --standalone` (own server with the pane's env), so
`obor hook` gets the agent's whole env, `OBOR_ROLE`, `OBOR_LANE` and `HERDR_PANE_ID` included, as Claude's and Codex's
hooks do. Each start's generated config (`OPENCODE_CONFIG`) names the launching kit's plugin package dir
(`<kit>/opencode`), so the kit that started the agent runs its hooks, through that kit's `bin/obor` with
`OBOR_NO_SELF_HOST=1`; the plugin is a no-op outside an obor project. The guard fails closed on a store it cannot read: a store that exists but cannot be
opened or read (a newer schema, any open error) denies a non-lead role's writes inside the repo, naming the store and
"run this kit's binary"; no store yet, or no lane row, stays as before.
The session-start hook writes `.obor/state/lanes/<LANE>.plugin` in the main checkout (never in the lane worktree), a marker holding the time the hook ran. `obor status` shows `no-plugin` for a working opencode lane whose marker is missing or older than the lane row's dispatch, once 2 min (`view.pluginSettle`) have passed since the lane's last `agent.start` (the plugin checks in on the session's first event, so a restart's or a resume's start comes after the dispatch; `internal/view` `pluginMissing`), so a lane whose plugin never loaded for the current dispatch is flagged.
The model and effort of an opencode start: the type's `--model provider/model[#variant]`, the effort as its
variant, reach the plugin as `OBOR_OPENCODE_MODEL` on the env line (unset for a type without `--model`: opencode's own
choice stands; an effort then is an error). The plugin's session `prompt` hook switches each new root session of
its location to it, once (`ctx.session.switchModel`), before the first turn; a child session is never switched (it
inherits its parent's model), and without the variable no switch is made, so the owner's own opencode windows keep
their model. Gated on opencode 2 with `switchModel` (else one line, nothing). The TUI has no `--model` and, for a new
session, prefers the variant it remembers in its `model.json`; it switches the session to its pick just before it
submits, and the prompt hook runs after that switch, so the start's model wins from the first turn (a
switch on `session.created` loses). opencode runs on the owner's own state and config, which obor never writes.
The start's prompt: a fresh start runs it as `--prompt <p>`; a start with a session id runs `--session <id>` alone, for
opencode leaves a `--prompt` beside it unsent in the input box: launch types the wake once opencode takes input, for at
most 30 s, then prints it to be typed by hand. herdr reads opencode idle before its input box is drawn, and again at its
"What's new" dialog; the kind's rule (`kinds/opencode/kind/input.go`) knows those screens and a text typed there is
refused. A screen it does not know takes the text, and so does a working agent.
The context size of an opencode session: the plugin appends one line per root session's step (`session.step.ended`) to
`${HOME}/.obor/opencode/<session>.jsonl` — the step's `input + cache.read + cache.write`, and its time — and reports
that file as the session's `transcript_path`; the kind's manifest names the same glob as its `transcript`, and `turn
what: context` reads the file's last line, so the handoff reminder has the session's number. A child session's steps write no
line (they only date its root's file), and another directory's sessions write nothing.

## agy lanes
agy (Antigravity CLI) is a kit kind, `kinds/agy`, linked into obor (answered in process), wired by files the project
commits, never by anything user-level: `.agents/mcp_config.json` holds `mcpServers.obor` = `obor mcp`, the `obor` on
the agent's `PATH` (the server inherits the agent's role, lane and pane), and `.agents/hooks.json` the named hook
`obor`, whose handlers (SessionStart, PreInvocation, Stop, PreToolUse matching every tool and PostToolUse matching
`ask_question`) run `obor kind agy hook`:
that obor runs agy's hook transport in process, which rewrites agy's event as Claude Code's, runs obor's hook in
process on the same obor (no second obor start) and rewrites the answer (`kinds/agy/kind/hook.go`; no rule lives there).
The transport asks `internal/project` whether the event is in a running project, the guard's rule, so a repository
nested in an obor project is its own. `ask_question`'s PreToolUse answers nothing (in a running project it reports the
wait's start to serve through `obor hook wait` (type `question`, the questions' text as its text), its PostToolUse ends
that wait by the same `toolCall.id` (after Skip too), and each PreInvocation reports a turn event to close an open wait
(a cancelled turn has no end event)); `ask` is never its answer, because on agy 1.6.2 it shows its dialog over
`Waiting...` with no choices (`docs/research/dialog-waits-by-hook.md` P3). Its tool table maps `run_command`,
`write_file`, `edit_file` to the guard's shell and write events and `call_mcp_tool`/`list_resources`/`read_resource` to
`mcp`; the tools obor cannot guard (`run_workflow`: a script with no hook; `swarm`) and any tool it does not know go
to the guard as `unguarded` with agy's reason, and the guard denies them for an agent with a role (a role-less session
in the main checkout: no opinion). The guard's shell rule likewise denies a command running
`agy agentapi new-conversation` (the agy binary or `$ANTIGRAVITY_AGENTAPI_EXE`, at any path, flags before it allowed)
to every agent with a role, beside `run_workflow`: its conversation's hooks never fire; `agentapi send-message` passes.
A subagent's conversation fires the same hooks in the agent's agy process; agy's
`rootConversationId` in each event binds it: the agent's own id in the agent's conversation, the root's in a child
(a child's child too). A child's SessionStart, PreInvocation and Stop run nothing (a child is never recorded, never
ends a turn and never takes the agent's inbox), and its tool calls go to the guard as the agent's, under the root's
session id. `invoke_subagent` whose event names its root conversation and whose `Workspace` is absent or `inherit`
goes to the guard as a `subagent` call; any other `Workspace` (`branch`, `share`: a child outside the agent's
workspace, whose calls obor would not guard as the agent's) goes as `unguarded` and is denied for every agent with a
role, whatever the switch says. A `subagent` call
follows the agent role's subagents switch (`agents.roles.<role>.subagents`, else the default rule: off for a worker,
the drive agent and the integrator, on for the rest): no opinion where it is on, agy's reason as a deny where it is
off. Without the field (an agy that does not set it) a child cannot be told from the agent, so `invoke_subagent`
goes as `unguarded` and is denied whatever the switch says (fail-closed: no minimum agy version is checked); the
rest only read or talk and get no opinion. A call the guard allows gets no output (exit 0): agy's own permission check
runs with agy's grants in force, and a tool with no native rule runs with no confirmation — the transport's
`quietTool` rows (agy's step checklist `update_steps`, `manage_task`, `schedule`, `send_message` to its own subagents,
`finish`, `define_subagent`, `manage_subagents`, `search_web`, `ask_question`) and `invoke_subagent`; where a tool has
a native rule, agy's own check still asks (`run_command`, a file outside the workspace, a destructive command outside
the sandbox, an MCP server with no allow rule; `docs/research/agy-probes.md` P19). The answer `ask` would make agy
prompt for a tool with no native rule on every call (neither a `permissions.allow` rule nor the dialog's "always"
answer stops that prompt), `{}` denies, and another PreToolUse hook that answers `ask` (the user's own) brings a prompt
back. A stopped project and a folder with no project run none of it: every PreToolUse answers nothing (agy's own check
decides; `ask_question` too, with no wait recorded). `obor kind agy hook` runs the first obor that has `kind` (no kind
binary beside it is needed) and never fetches; with none it answers by event: PreToolUse in a running project is the
deny naming the repair, any other PreToolUse nothing (agy's own check decides), and SessionStart, PreInvocation and
Stop nothing (agy ignores their answers). A start refuses (a lead: warns) a workspace whose
`.agents/hooks.json` obor entry is not this kit's, after launch has prepared that workspace. obor's allow is no output
(agy's own check decides: in auto mode, none), a deny is final; agy denies a tool call whose hook fails, so the
transport always answers (an allow: with no output), and a failing `obor hook pre-tool-use` is a deny naming the failure.
`obor setup agents` writes both entries when the config has an agy model (each file's other entries kept) and adds
both files to `rules.protected_files`; the lead commits them; `obor setup mcp` checks the MCP entry and warns when
the `obor` on `PATH` is not the running kit's. A lane worktree has the files through git. Every agy agent, a lead
too, runs in auto mode: a command runs in agy's sandbox (no writes outside the workspace, temp dirs and caches, no
unix socket, no network), and one the sandbox refuses is re-run outside it once agy's reviewer approves (a socket, the
network, a write outside the workspace: no prompt; a destructive one asks); obor's guard checks each attempt. obor
allows its own MCP tools (`mcp(obor/*)`) and commands (`command(obor)`) through agy's `permissions.allow` rules on
every start (turning a reviewer ask on an unsandboxed re-run into a run; deny rules stay final). A project's own
command rules go in the user's saved settings (`~/.gemini/antigravity-cli/settings.json`), in `permissions.allow`:
the user's saved list is each start's base, and every project of that user shares the file. Allow rules
do not lift the
sandboxed first attempt or skip the review: git in a linked worktree (whose git dir sits outside the workspace) and
tests that dial a unix socket still fail sandboxed, and a rule covers no compound command's every part, so agy's own
dialog would ask for a lane's checks and read-only shell. A lane's start (a worker's or the drive agent's, told
by `strict_mcp`) names `toolPermission: "always-proceed"`, obor's hooks its guard. A lead's or a role's start names
no `toolPermission` of obor's: the user's saved value applies (the lead stays in plain auto mode, where each `obor`
call runs sandboxed first and then goes through the reviewer's check, 11–36 s). The
session record is the SessionStart hook's (a new conversation, again after `/clear`; a resume fires none and needs
none): a restart without `--fresh` resumes it after the agent exited or its pane is gone, and a recorded session of
another kind (the agent ran one before) is never resumed: herdr's live agy session of the pane, else a new one. A start: `agy --settings <file> [args] --model <id>`, with an effort `--model <the id
without its effort word> --effort <effort>`; the first prompt as `-i`, a resume as `--conversation <id>` (the
recorded session id). Every start (a resume too, since its argv carries `--model`) checks its model and effort against
`agy models` (agy's own list, live, up to 4 s, in its own process group; the last good list is kept in
`~/.obor/agy/models` and used when the live call fails) and fails for an unknown model or an effort the model lacks
before agy runs; the effort check (`obor config validate`, a dispatch) calls the kind's `efforts` handler (`agy --help`,
cached per binary in `~/.obor/agy/efforts`) like Claude and pi, without running `agy models`. One limit: a
custom model from agy's settings (`customModels`) that `agy models` leaves out is refused at the start. The manifest's
`not_ready` matches the notice agy shows when it still runs another model. Stop: `/exit`. The context size is the conversation's `transcript.jsonl`
(`~/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/`).

## pi lanes
pi is a kit kind, `kinds/pi`, answered in process like OpenCode and agy; its hook transport is `pi/obor.js`, an
extension a start loads with `-e <kit>/pi/obor.js` (plain JS in pi's own Node, no build step). It holds no obor rule:
each pi event becomes the Claude Code hook event JSON and runs `<kit>/bin/obor hook <name>`, the pane's env included.
`tool_call` → `pre-tool-use` (`bash`, `write` and `edit` as the guard's shell and write events, an
`mcp__<server>__<tool>` call as `mcp`; `read`, `ls`, `codemode` and `tool_search` pass; `grep`, `find` and any other
tool go as `unguarded` with obor's reason); exit 2 is `{block: true, reason}` and every other outcome blocks, and the
checked absolute path is written back as pi's `path` (a path pi would normalize differently is denied). `session_start`
→ `session-start` (once per session, its output the session's context on the first run; the session's inbox binds
first and the hook's env names it). `input` and `before_agent_start` → `user-prompt-submit`, its context in one hidden
message (a line typed into a busy session gets it appended to its text). `agent_before_settle` → `stop`: a block
appends the reason as a custom message and asks for one more run, whose own settle carries `stop_hook_active` (an
aborted run skips the hook). `agent_settled` whose last assistant message ended on an error → `stop-failure` with the
errorMessage. Every handler catches, because an uncaught throw ends pi's TUI: a failure warns and answers nothing,
except `tool_call`'s, which blocks.
The extension registers MCP servers at every start: obor's (`<kit>/bin/obor mcp` with `OBOR_NO_SELF_HOST=1`, exposure
direct) and the project's `.agents/mcp_config.json` servers, which pi does not read itself; no file is written (the
manifest's `install` is `mcp: {where: "start"}`). The user's own `~/.pi/agent/mcp.json` and a trusted `.pi/mcp.json` still
load, so the guard denies a lane's call on a server the project does not list; a server name's `-` comes back `_` in a
tool's name, so the transport matches the registered names, not the prefix. The extension is also the session's inbox:
a socket `${HOME}/.obor/pi/<session>.sock` (none over 103 bytes) bound before the hook, its path recorded through
`OBOR_PI_INBOX` (the manifest's `inbox_record`), one JSON line per post (`deliver`); each line is a shown custom
message, and one hidden wake starts a turn at once when pi is idle, or at its settle when busy (a failed bind leaves
the lines typed).
A start: `pi --approve -e <kit>/pi/obor.js`, then `agents.kinds.pi.args`, the model (`--model <provider/id>`), its
effort (`--thinking <level>`) when one is set, `--name "<project> <agent>"`, `--session-id <id>` (obor's on a fresh
start, the resumed one on a resume; pi opens that session, or creates it under that id), and `--` with the first prompt.
`--approve` trusts the project for the run only: a lane's worktree is a new path every start, and herdr reports the
trust dialog as idle, not blocked. A model that names no provider, or an effort outside pi's `off minimal low medium
high xhigh max`, refuses the start; pi clamps a level the model lacks. A model id that ends in `:<level>` (pi's own
form, a suffix that is one of those levels) gives the level as the effort; any other `:` stays part of the id
(Bedrock's `…-v1:0`). A model missing from `pi --list-models`, run in the launch's args and dir, is a warning only. A resume's id reaches the extension as
`OBOR_PI_RESUME` (a fresh start leaves it unset), since pi's `session_start` says `startup` either way. `trim_user`
and `write_dirs` are ignored: the user's own extensions, packages and skills stay (owner 2026-11-28,
the documented exception; a project turns one off in its `.pi/settings.json`, which pi ranks above the user's), pi has
no write sandbox so the guard is the only write control, and a per-start config has no file: `--agent-dir` would also
move `auth.json`. `turn` reads the session JSONL
(`${HOME}/.pi/agent/sessions/*/<timestamp>_<session id>.jsonl`; the session-start event carries the real file):
`context` is the last assistant usage (`input + cacheRead + cacheWrite`), `last` the last assistant message's end
and, on an error, its reason and text, `session` the header line, and `reset` the later of the error response's reset headers (the extension appends them; `retry-after` included)
and the text's own reset; a 429 is a limit whatever its text. Stop: `/quit` with one Enter; `ctrl+u` clears
the input (never `ctrl+c`, whose second press exits). Status is the terminal, which herdr detects with no integration.
pi picks print mode whenever stdin or stdout is no TTY, so the guard denies every pi a tool starts, whatever its
arguments, unless its first argument runs no agent (`--help`, `-h`, `--version`, `-v`, `--list-models`, `--export`,
`list`); `-p`/`--print`, `--mode`'s `json` and `rpc`, the subcommands that write the user's config and the multi-letter
short options (`-np`, `-ne`) deny after such an argument too.
