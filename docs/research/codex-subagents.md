# Codex subagents under obor

Owner 11-30 (BACKLOG Open, "Every read-only role may use subagents"): probe Codex only. agy stays denied and is out
of scope here. Question: can a Codex agent as obor runs it start subagents today? If so, how is a child told apart
from the agent's own session in what obor records, and does obor's guard see the child's tool calls under the same
role? Then: what a per-role switch `agents.roles.<role>.subagents` would need for Codex.

Method: obor source; OpenAI's Codex docs and source (the openai/codex repo); `codex features list` with a scratch
`CODEX_HOME`; read-only reads of existing rollouts in `~/.codex/sessions` and of this project's event log. No Codex
session was started and no model was called. Nothing in `~/.codex` changed (checked with `find ~/.codex -newermt`
after each run). codex-cli 0.172.0 (Homebrew), obor-kit `staging` 7f527858.

## Answers first

- **Yes, today, with nothing to switch on.** `features.multi_agent` is on by default (`codex features list`:
  `multi_agent  deprecated  true`). The docs say "Current Codex releases enable subagent workflows by default". Every
  recent rollout of obor's Codex role agents lists `spawn_agent` among the model's tools: 19 city-defender reviewer
  rollouts, 9 obor-kit reviewer and 2 obor-kit deep_dive, all on 0.172.0. obor does not turn it off
  (`internal/agents/codex/codex.go:41-112` sets no `features.multi_agent` and no `agents.*`). No rollout here shows a
  `spawn_agent` call yet. One Codex child already runs inside obor agents: the approvals **guardian**, a subagent
  thread with its own rollout.
- **Telling a child apart: yes, by its rollout's first line.** A child has its own rollout file in the same
  `sessions/YYYY/MM/DD/` tree, written by the same Codex process. Its `session_meta` payload has
  `id` ≠ `session_id` (the parent's), `parent_thread_id` = the parent's id, and `source: {"subagent": …}` where the
  parent has `source: "cli"`.
  - Seen on disk (the guardian):
    `{"id":"01a213f2-df73-…","session_id":"01a213f2-a373-…","source":{"subagent":{"other":"guardian"}},
    "thread_source":"guardian_review","parent_thread_id":"01a213f2-a373-…","cwd":"…/obor-kit-wt/reviewer"}`.
  - For a `spawn_agent` child, the protocol's `SubAgentSource::ThreadSpawn{parent_thread_id, depth, agent_path,
    agent_nickname, agent_role}` (serde: `{"subagent":{"thread_spawn":{…}}}`). That form comes from source and was
    not seen on disk.
  - obor's Codex `Session()` (`codex.go:743-763`) reads only `id`, `cwd` and `timestamp`, so today it would not tell
    a child's rollout from a parent's. In practice obor records a Codex session only once, at a fresh start
    (`internal/launch/session.go:107-176`, below), and that has held: the reviewer with the guardian child was recorded
    as its parent `01a213f2-a373-…` (event seq 57146), and the child was not recorded.
- **The guard: no, and it sees none of the parent's calls either.** obor runs no hooks on Codex (`HooksNone`,
  `codex.go:926`; `docs/design.md:23-26`: "Codex lanes have none and rely on their sandbox + the worker prompt").
  A Codex agent is held by its sandbox (`-s workspace-write -a never`, `--add-dir` per write dir, `codex.go:56-112`)
  and by git hooks. The docs say a child "inherit[s] the parent turn's current sandbox and approval settings", and
  `spawn_agent` takes no sandbox or approval parameter. So a child is held exactly as its parent is, no more and no
  less.
- **Switch for Codex:** it can be allowed as safely as Codex itself is allowed: a child gains no rights its parent
  lacks. What it needs is in the last section. In short: map `subagents: false` to the Codex config keys that remove
  the tools, and verify those keys live, because the scratch-home check could not render them. Teach `Session()` to
  refuse a `session_meta` whose `source` is not `"cli"` (or that has `parent_thread_id`).

## Facts

### Codex has subagents, on by default

- `CODEX_HOME=<scratch> codex features list` (0.172.0), the default values:
  `multi_agent deprecated true`, `multi_agent_v2 stable false`, `multi_agent_v2_dynamic_tools under development false`,
  `subagent_default_context_limits` and `subagent_thread_environments` under development and false, `hooks stable true`.
  The owner's `~/.codex/config.toml` `[features]` sets only `hooks = true` and `js_repl = false`. It has no `[agents]`
  table.
- Docs (learn.chatgpt.com/docs/agent-configuration/subagents; developers.openai.com/codex/subagents redirects there):
  "Current Codex releases enable subagent workflows by default."
- Config reference (learn.chatgpt.com/docs/config-file/config-reference), as summarized by the fetch, not quoted:
  - `features.multi_agent` ("Enable multi-agent collaboration tools", on);
  - `agents.enabled` (default true, "Enable or disable multi-agent tools");
  - `agents.max_concurrent_threads_per_session` (`agents.max_threads` is its legacy alias);
  - `agents.default_subagent_model` and `agents.default_subagent_reasoning_effort`;
  - roles as `agents.<name>.config_file` and `.description`, or as TOML files in `~/.codex/agents/` and
    `.codex/agents/`.
  - No `max_depth` key was found. `SubAgentSource` carries `depth`.
- Tool names. The V1 handlers in openai/codex `codex-rs/core/src/tools/handlers/multi_agents_spec.rs` are
  `spawn_agent`, `send_input`, `wait_agent`, `resume_agent` and `close_agent`. V2 has `spawn_agent`, `wait_agent`,
  `list_agents`, `interrupt_agent`, `send_message` and `followup_task`.
- What obor's agents actually get. In a foksa-dev reviewer rollout of 11-24 the tool list holds `spawn_agent`,
  `followup_task`, `interrupt_agent`, `list_agents`, `send_message`, `wait_agent` and `wait`: the V2 names, although
  `multi_agent_v2` is false by default. Which set a session gets seems to depend on more than the feature flag (model
  or account). **Not verified.**

### Child sessions on disk

- 75 rollouts in `~/.codex/sessions`, first-line `payload.source`: 72 `"cli"`, 2 `"vscode"`, and 1
  `{"subagent":{"other":"guardian"}}`.
- The guardian file, `2026/11/25/rollout-2026-11-25T19-23-33-01a213f2-df73-….jsonl`, started 15 s after its parent
  `…19-23-18-01a213f2-a373-….jsonl` (an obor-kit `ob-rev` session). Its fields are quoted above. The guardian is
  Codex's automatic approval reviewer (features `guardian_approval`, stable, on), not a `spawn_agent` child, but it
  shows the shape: same process (`originator: codex-tui`), same cwd, own file, parent linked.
- From the openai/codex `codex-rs/protocol/src/protocol.rs` (fetched; read as a summary, not quoted):
  - `SessionSource` (lowercase) has the variant `SubAgent(SubAgentSource)`.
  - `SubAgentSource` (snake_case) is `ThreadSpawn{parent_thread_id, depth, agent_path, agent_nickname, agent_role}`
    or `Review`, `Compact`, `MemoryConsolidation`, `Other(String)`.
  - `SessionMeta` has separate `id` and `session_id`, plus `parent_thread_id`, `agent_nickname` and `agent_role`.

### What obor records for a Codex agent, and where a child could get in

- Session record: `reportRollout` (`internal/launch/session.go:107-176`) runs once, after a **fresh** start. It
  collects the rollout files that the started process tree holds open (`lsof`/`/proc`, `tree`, `:216-268`), polling
  until one is found or the `Rollout` window (10 s, `:25-30`) ends.
  - One session found: recorded (`Source: "codex transcript"`).
  - More than one: "holds several … transcripts open … not recorded" (`:166-169`).
  - A child spawned **after** the first find is never seen: the search has already returned.
  - A child open **at** the first find is a second session, so nothing is recorded (fail closed, a warning). It is not
    a wrong record.
  - Residual risk: if the parent's rollout is not open yet while a child's is, the child would be recorded as the
    agent's session. This is unlikely, because the parent writes its rollout at its first prompt and children come
    later, but nothing in `Session()` rules it out (`codex.go:743-763` does not read `source`).
- A resumed start records the id obor gave it (`reportResume`, `session.go:281-290`), so a child is not involved.
- Status and context read the recorded rollout path only (`LastTurn`, `Context`; `codex.go:765-860`). A child's work
  does not show there: while the child runs, the parent's turn is the one in progress (waiting in `wait_agent`). That is
  correct for "busy".
- Transcript glob `rollout-*-<sid>.jsonl` (`codex.go:734-741`) matches only the recorded id, never a child's.

### Guard and sandbox

- No obor hook runs in a Codex session. `Caps{Hooks: agents.HooksNone, …}` (`codex.go:926`) and design
  (`docs/design.md:23-26`, `:613`, `:616`).
- obor's Codex start is `-s workspace-write -a never --no-daemon` (`docs/design.md:169`), plus `--add-dir` per write
  dir (`codex.go:72-74`). The reviewer's rollout shows
  `runtime_workspace_roots: [<reviewer worktree>, <main>/docs/reviews]`.
- Docs (verbatim): "Subagents inherit the parent turn's current sandbox and approval settings."
  openai/codex `core/src/agent/child_config.rs` clones the parent turn's config and copies `approval_policy`, `cwd`
  and the permission profile into the child. The spawn schema takes `model`, `reasoning_effort`, `service_tier`,
  `agent_type` and `fork_turns`, with no sandbox and no approval field. Whether `--add-dir` roots travel in that
  profile was not confirmed from source, but the child's writes cannot exceed the parent's either way.
- A role file (`agent_type`) is the user's or the project's `.codex/agents/*.toml`. The docs say it cannot replace
  the sandbox or approval settings (fetch summary). It can set a model and instructions.

## What `agents.roles.<role>.subagents` would need for Codex

It can be allowed. The reasons and the cost:

1. **Safety is unchanged.** obor does not guard a Codex parent's tool calls, so it cannot guard a child's either.
   What holds the parent (sandbox, approval `never`, write roots, git hooks, the integrator's or lead's review of the
   output) holds the child. Allowing children to a read-only role adds parallel reads and model spend, not rights.
2. **`subagents: false` (and the default for roles not listed) must actually remove the tools.** Today nothing does.
   obor sets no multi-agent key anywhere (grep of `internal`, `cmd`, `templates`), so a worker's start has `spawn_agent` too. Candidate start args are `-c features.multi_agent=false`
   and `-c agents.enabled=false` (both documented). Because the observed tool set is V2's, add
   `-c features.multi_agent_v2=false` as well.
   - **Not verified which of these removes the tools on 0.172.0.** `codex debug prompt-input` with a scratch home
     rendered no subagent tools under any setting, so the check needs the owner's auth.
   - The spec's check is one live start per setting: `make conformance TIER=live TURN=1 KIND=codex`, then grep the new
     rollout for `"name":"spawn_agent"`.
   - Put the args in `Start` next to the trim switches (`codex.go:76-92`) and leave a key alone when the project's
     `.codex/config.toml` or the type's args set it, as the trim keys do.
3. **`Session()` must refuse a child's rollout:** return ok false when `payload.source` is not the string `"cli"`, or
   when `parent_thread_id` is set (`codex.go:743-763`). This closes the residual case above. It is also right today,
   since the guardian child exists with subagents off.
4. **Optional: no `obor`-defined role files.** A project could ship `.codex/agents/*.toml`, but that is not needed
   for the switch.
5. **Nothing in the guard.** Unlike agy (T-1505: the child's SessionStart hook rewrote the agent's session), Codex
   has no obor hook to confuse. If obor ever adopts Codex's own hooks, which exist (`features.hooks` stable, events
   `SessionStart`, `SubagentStart`, `SubagentStop`, `PreToolUse` …), the docs say "Subagent hooks use the parent
   session id". The design would then have to tell a child's `SessionStart` and tool calls apart by `agent_id`
   (given to `SubagentStart`/`Stop`, not listed for `PreToolUse`). That is out of scope here.

## Unknowns and how to settle them

- Which config key removes the subagent tools on 0.172.0, and why the V2 names show with `multi_agent_v2` false. To
  settle: the live conformance turn above, once per key, reading the rollout's tool list.
- Whether a `spawn_agent` child's `session_meta` matches the protocol source exactly (`thread_spawn`). Only the
  guardian form was seen. To settle: one live turn asking the model to spawn one subagent that answers "ok"
  (cheapest model), then read the child's first line. Item 3 above does not depend on it: it keys on `!= "cli"`.
- Whether `--add-dir` write roots reach a child. It does not matter for safety: they are the parent's own roots.

## Speak up

Every Codex agent obor starts can spawn subagents today (seen for reviewer and deep dive; a worker's start sets no different key), and the guardian already runs as one. The
BACKLOG line "Codex unchecked" means this is the current state, not a future risk. Because Codex has no obor guard,
it is not a new hole. But the "not workers" half of the owner's rule is not enforced on Codex until item 2 ships.
Recommendation: put item 2 (the off switch with its live check) and item 3 (`Session()` refusing child rollouts) in
one small task ahead of the per-role switch, since both are right whatever the switch's final shape.
