# Console probe Q3: what each kind's transcript gives a chat view

Probe for the agent console's Chat view (`docs/ui/agent-control.md`, plan `docs/research/agent-console-plan.md` Q3,
owner decisions 2026-12-05). Question per kind: where are user text, assistant text, tool calls, tool results and
subagent lines; when is a line written inside a turn; how many bytes a turn costs; can a neutral
`{role, text, at, tool}` message list be built from it.

## Answers first

| Kind | Chat view | Source | User text | Assistant text | Tool call / result | Subagents | Written |
|---|---|---|---|---|---|---|---|
| claude | **yes** | session JSONL (hook's `transcript_path`) | `type:"user"`, `message.content` a string (or `[{type:"text"}]`), not `isMeta`, `origin.kind:"human"` | `type:"assistant"`, one content block per line, `{type:"text", text}` | `tool_use {id, name, input}` on an assistant line; `tool_result {tool_use_id, content}` on a user line | separate files `<session>/subagents/agent-*.jsonl` (`isSidechain:true`); the main file holds none | each block's line within ~2 s of the block's end, before its tool runs |
| codex | **yes** | rollout JSONL | `event_msg` `item_completed` `item.type:"UserMessage"` `content[{type:"text"}]` | `event_msg` `item_completed` `item.type:"AgentMessage"` `content[{type:"Text"}]`, `phase` `commentary` or `final_answer` | `response_item` `custom_tool_call {call_id, name, input}` / `function_call {call_id, name, arguments}` + `…_output {call_id, output}`; `event_msg` `item_completed` `CommandExecution`, `McpToolCall`, `FileChange` | own rollout file (`session_meta.source` `{"subagent":…}`, `parent_thread_id`) | each item when it completes, mid-turn (status already reads this file live) |
| pi | **yes** | session JSONL (format documented by pi) | `type:"message"`, `message.role:"user"`, `content` a string or `[{type:"text"}]` | `message.role:"assistant"`, `content[]` blocks `text`, `thinking`, `toolCall` in one line per message | `toolCall {id, name, arguments}` in the assistant line; `message.role:"toolResult" {toolCallId, toolName, content[], isError}` | none in pi itself | each message at its end (`message_end`) |
| agy | **yes** (tool rows partly) | `transcript.jsonl` in the conversation's brain dir | `USER_INPUT`, `content` wrapped in `<USER_REQUEST>` | `PLANNER_RESPONSE.content` | `PLANNER_RESPONSE.tool_calls[{name, args}]`; result in the next `GENERIC` line(s), **no call id** (paired by order) | own conversation (`invoke_subagent`'s result names it) | one line per step when it is done |
| opencode | **partly: yes from obor's plugin, for what happens while it runs** | no file: the plugin's `ctx.event.subscribe()` events | `session.inbox.enqueued` `item.payload.text` | **`session.text.ended` `{assistantMessageID, ordinal, text}`: whole block** | `session.tool.called {id, input}`, `session.tool.success {id, content}` | own session (`session.created` with `parentID`) | live, ms after the event |

### What a neutral `{role, text, at, tool}` needs per kind

| Kind | user | assistant | tool | at | skip | Phone default? |
|---|---|---|---|---|---|---|
| claude | user line, string/text content, not `isMeta`, not a tool result, not a `<tag>` echo | each `text` block (join by `message.id`) | `tool_use` + `tool_result` by `tool_use_id` | line `timestamp` | thinking, attachments, 20+ bookkeeping `type`s, lines of 100-700 KB | yes |
| codex | `event_msg` `UserMessage` | `event_msg` `AgentMessage` (+ `phase`) | `CommandExecution`, `McpToolCall`, `FileChange` items | line `timestamp` | every `response_item` (twins, injected context), reasoning, token lines | yes |
| pi | `message` `role:"user"` | assistant `text` blocks | `toolCall` + `toolResult` by `toolCallId` | line `timestamp` | thinking, system, `custom_message` with `display:false`, abandoned branches (`parentId` walk) | yes |
| agy | `USER_INPUT` minus the wrapper | `PLANNER_RESPONSE.content` | `tool_calls` + the next `GENERIC` lines by order | `created_at` | `SYSTEM_MESSAGE`, `CHECKPOINT`, thinking | yes |
| opencode | the plugin's line from `session.inbox.enqueued` | the plugin's line from `session.text.ended` | the plugin's lines from `session.tool.called` / `.success` | event `created` | everything else; needs the plugin to write the file first (plan task S8) | yes once S8 ships; Screen until then and for history from before obor's start |

In every kind a text message is complete when its line is written: none needs a token stream, matching the plan's
"a message appears when its line is written". Tool output dominates the bytes in every kind (Claude 24-48 % of a
session, Codex `CommandExecution` up to 42 %), so cutting results on the server (plan N5) is what keeps a chunk small;
the chat lines alone are under 1 KB to about 25 KB per turn.

## Method

- Claude, Codex, pi: read-only reads of sessions already on this machine (`~/.claude/projects`, `~/.codex/sessions`,
  `~/.pi/agent/sessions`), through scratch scripts that print each line's shape with every string replaced by its
  length (only discriminator fields such as `type`, `role`, `subtype`, `stop_reason` kept). No content of any session
  is in this doc. Versions: Claude Code 2.1.337, codex-cli 0.172.0, pi 1.7.0.
- Claude's write timing: this worker's own live session, read by a watcher started by a tool call right after a text
  block.
- agy, OpenCode: the live conformance lab (`make conformance TIER=live TURN=1 KIND=<kind> KEEP=1`), which starts each
  agent through obor's launch in a throwaway herdr session. See their sections.

## Claude

Sample: 30 recent sessions of this project's lead, lanes and role agents (up to 4.4 MB each); one of the 10 subagent
folders on this machine.

**Line shapes** (every line has `type`; conversation lines also `uuid`, `parentUuid`, `timestamp` ISO 8601,
`isSidechain`, `sessionId`, `cwd`, `version`, `gitBranch`):

| What | Shape |
|---|---|
| user text | `{type:"user", message:{role:"user", content:"…"}, origin:{kind:"human"}, promptSource:"typed"\|"queued", promptId, turnPosition, permissionMode}`; `content` is sometimes `[{type:"text", text}]` |
| not a person's text, same `type:"user"` | `isMeta:true` (skill bodies, caveats; `origin.kind:"peer"` with `promptSource:"system"` for an agent-to-agent message); a string that starts with a tag: `<bash-input>`, `<bash-stdout>`, `<command-name>`, `<command-message>`, `<local-command-stdout>`, `<local-command-caveat>`, `<task-notification>` (`origin.kind:"task-notification"`) |
| a prompt typed while working | `{type:"attachment", attachment:{type:"queued_command", prompt, origin:{kind}, timestamp}}` |
| assistant text | `{type:"assistant", message:{id, model, role:"assistant", content:[{type:"text", text}], stop_reason, usage}, requestId}`. **One content block per line**: a model response of thinking + text + tool_use is 2-6 lines sharing `message.id` (counted: 1-6 lines per id, mostly 1-3) |
| thinking | the same line with `[{type:"thinking", thinking, signature}]`; `thinking` is empty on current models (signature only) |
| tool call | the same line with `[{type:"tool_use", id, name, input, caller}]`; `stop_reason:"tool_use"` |
| tool result | `{type:"user", message:{role:"user", content:[{type:"tool_result", tool_use_id, content}]}, toolUseResult, sourceToolAssistantUUID}`; `content` a string or `[{type:"text"}\|{type:"image", source:{type:"base64"}}\|{type:"tool_reference"}]`; `toolUseResult` repeats the result in the tool's own shape (Edit: `{type:"create"\|"update", …}`) |
| subagent | none in the main file (0 `isSidechain:true` lines in 30 sessions). Each subagent writes `<session>/subagents/agent-<id>.jsonl` (all lines `isSidechain:true`, `agentId`) beside `agent-<id>.meta.json` `{agentType, description, toolUseId, model, finished, …}`; the main file has only the Agent tool's `tool_use` and its `tool_result` |
| turn end | `{type:"system", subtype:"turn_duration", durationMs, messageCount}`, `subtype:"stop_hook_summary"`; also `away_summary`, `local_command`, `compact_boundary`, `informational` |
| compaction | `subtype:"compact_boundary"` then a user line with `isCompactSummary:true` (in 8 of this machine's sessions since 2026-11-01, 13 boundaries) |
| bookkeeping, no message | `api-request`, `api-request-blob`, `api-request-shape`, `api-request-route`, `data-flow-records`, `last-prompt`, `custom-title`, `agent-name`, `mode`, `permission-mode`, `session-owner`, `atis-latch`, `tools-used`, `file-history-*`, `queue-operation`, `cost-state`, and `attachment` lines of 15+ `attachment.type`s (environment, deferred tools, reminders, hook results, skill listing) |

**When written.** Each content block's line lands within about 2 s of the block's end, before its tool runs: a
watcher started by a tool call saw that response's text line (stamped 1.7 s before) and its `tool_use` line (0.3 s
before) at its first read; a tool's `tool_result` line comes when the tool returns. Nothing is written per token. A
chat view shows a text block about when the terminal finishes it.

**Bytes.** 0.4-4.4 MB per session. Per turn (a person's prompt to the next): median 3 KB to 3 MB by session, max
3 MB. Share of the bytes: tool results 24-48 %, `api-request*` 23-26 %, `tool_use` 9-16 %, attachments 8-14 %,
thinking 5-12 %, **assistant text 1-4 %, user text ≤2 %**. A turn's chat lines (user text + text blocks) were 0.6-23 KB
(median per session). A reader by byte offset must step over lines of 100-700 KB (base64 screenshots in a
`tool_result`, `api-request-blob`).

**For `{role, text, at, tool}`:** user rows from `type:"user"` lines with string or text content that are not
`isMeta`, not a tool result and not a tagged command echo (`origin.kind:"human"` marks a typed or obor-sent prompt;
obor's own prompts start `[obor …]`); assistant rows from each `text` block (`at` = the line's `timestamp`; blocks of
one `message.id` can be joined); tool rows from `tool_use` (`name`, an input summary) paired with `tool_result` by id,
the result cut on the server. Skip `isSidechain` lines (none expected in the main file), thinking, attachments and every
non-conversation `type`. The file is the path the hooks report (serve's status already carries it).

## Codex

Sample: 4 rollouts of 0.3-3 MB (codex-cli 0.172.0), plus an item-type count over every rollout since 2026-11-01.

**Line shapes** (every line `{timestamp, ordinal, type, payload}`; the same message appears twice, once as the model's
`response_item` and once as the UI's `event_msg item_completed`):

| What | Shape |
|---|---|
| user text | `event_msg` `{type:"item_completed", thread_id, turn_id, item:{type:"UserMessage", id, client_id, content:[{type:"text", text, text_elements}]}, started_at_ms, completed_at_ms}`. Its twin `response_item {type:"message", role:"user", content:[{type:"input_text"}]}` carries `metadata.retained_source`; `role:"user"` items without it are injected context (environment, AGENTS.md), and `role:"developer"` items are instructions |
| assistant text | `event_msg` `item_completed` `item:{type:"AgentMessage", id, content:[{type:"Text", text}], phase:"commentary"\|"final_answer"}`; twin `response_item {type:"message", role:"assistant", content:[{type:"output_text", text}], phase}` |
| thinking | `response_item {type:"reasoning"}` + `item_completed` `Reasoning` |
| tool call | `response_item {type:"custom_tool_call", call_id, name:"exec", input, status}` or `{type:"function_call", call_id, name, arguments}` |
| tool result | `response_item {type:"custom_tool_call_output", call_id, output}` (`output` a string or `[{type:"input_text", text}]`) or `function_call_output`; richer: `item_completed` `CommandExecution {command[], cwd, parsed_cmd[{type}], status, aggregated_output, exit_code, duration}`, `McpToolCall {server, tool, arguments, status, result{content, isError}, duration}`, `FileChange {changes, status, stdout, stderr}` |
| turn | `event_msg task_started {turn_id, started_at}`; `task_complete {turn_id, last_agent_message, duration_ms}`; `turn_aborted {turn_id, reason}` |
| subagent | not in the parent's file: a child (a `spawn_agent` subagent, the approvals guardian) writes its own rollout whose `session_meta` has `source:{"subagent":…}` and `parent_thread_id` (`docs/research/codex-subagents.md`; the kind's `Session` already skips it) |
| no message | `session_meta`, `turn_context`, `thread_settings_applied`, `token_count`, `token_usage_record`, `world_state`, `additional_tools` |

**When written.** Item by item as each completes, inside the turn: a 151 s turn's `AgentMessage` commentary lines are
stamped 145, 127, 89 and 35 s before its `task_complete`; an 832 s turn's 828 to 113 s before. Obor's Codex status
already reads this file live (`status: transcript`).

**Bytes.** Per turn 13 KB to 2.9 MB; chat lines (UserMessage + AgentMessage events) 1-7 KB per turn. `CommandExecution`
items carry the whole command output (1.25 MB of 3 MB in the largest).

**For `{role, text, at, tool}`:** read the `event_msg item_completed` lines only: `UserMessage` → user, `AgentMessage`
→ assistant (keep `phase`: commentary vs final answer), `CommandExecution`/`McpToolCall`/`FileChange` → tool (command or
server/tool, status, output cut). The `response_item` twins are skipped, so nothing shows twice and injected context
never shows. `at` is the line's `timestamp`.

## pi

Sample: all 7 sessions on this machine (pi 1.7.0, 109 lines, 221 KB), and pi's own `docs/session-format.md` and
`docs/message-types.md` (shipped with pi under `~/.pi/agent/install/releases/<v>/node_modules/@earendil-works/pi-coding-agent/docs/`).

**Line shapes** (every line `{type, id, parentId, timestamp}`; entries form a tree by `parentId`, branches in place):

| What | Shape |
|---|---|
| user text | `{type:"message", message:{role:"user", content:"…"\|[{type:"text", text}\|{type:"image"}], timestamp}}` |
| assistant | `message:{role:"assistant", content:[{type:"text", text}\|{type:"thinking", thinking, thinkingSignature}\|{type:"toolCall", id, name, arguments}], api, provider, model, usage, stopReason:"stop"\|"toolUse"\|"error"\|…, errorMessage?, durationMs}`. **One line per model message**: text and tool calls share it |
| tool result | `message:{role:"toolResult", toolCallId, toolName, content:[{type:"text"}…], details, isError, durationMs}` |
| shell by the person | `message:{role:"bashExecution", …}` (documented; not in the sample) |
| obor's lines | `{type:"custom_message", customType:"obor"\|"obor-wake"\|"obor-line"\|"obor-stop", content, display}` (the extension's injected messages) |
| no message | `session`, `model_change`, `thinking_level_change`, `session_info`, `message` with `role:"system"`, `usage`, `custom`, `label`, `context_edit` |
| compaction, branches | `compaction {summary, firstKeptEntryId}`, `branch_summary {fromId, summary}`: the file holds abandoned branches too; the visible conversation is the path from the last entry back by `parentId` |
| subagent | none: pi has no built-in subagents (an extension's would write its own session) |

**When written.** One line per message at its end: a tool result's line time equals its message time; user lines
within 1-15 ms. An assistant message's line lands when the model's message ends (text and tool calls together), so a
text that precedes a tool call shows when the model hands off to the tool.

**Bytes.** 1-42 KB per turn in the sample; chat lines 0.7-3.3 KB per turn. The first line of a session's system message
is 16 KB.

**For `{role, text, at, tool}`:** `user` → user, `assistant` text blocks → assistant (thinking skipped), `toolCall` →
tool, paired with its `toolResult` by `toolCallId`; `custom_message` with `display:false` skipped (obor's wake lines;
a `display:true` one could show as a system row). `at` is the line's `timestamp`. A branched session needs the
`parentId` walk to hide the abandoned branch; a reader by offset that ignores branches shows both (rare under obor:
`/tree` is a person's action).

## agy

Run: the live lab (`CONF_AGY_MODEL=gemini-4-hydrogen-low make conformance TIER=live TURN=1 KIND=agy KEEP=1`; agy
1.5.25): one conversation of 7 prompts (the lab's first prompt, `job_next`, the role text, the skill, the denied
command, the inbox push, the resume), 40 lines, 24 KB. Shapes cross-checked (key sets only) against the 229 agy
transcripts already on this machine since 2026-11-15 (462 turns).

**Where.** `~/.gemini/antigravity-cli/brain/<conversation>/.system_generated/logs/transcript.jsonl` (the kind's
manifest path), beside `transcript_full.jsonl` (the same lines, nothing cut: a long tool output is cut in
`transcript.jsonl` and named in `truncated_fields:["content"]`), `steps/<n>/output.txt` (a long step's output) and
`messages/*.json` (the agentapi inbox: `{id, recipient, sender, priority, timestamp, hideFromUser, content}`).

**Line shapes**: flat, one line per step `{step_index, source, type, status, created_at, …}`:

| What | Shape |
|---|---|
| user text | `{type:"USER_INPUT", source:"USER_EXPLICIT", content}`; `content` wraps the text in `<USER_REQUEST>…</USER_REQUEST>` (to strip) |
| assistant text | `{type:"PLANNER_RESPONSE", source:"MODEL", content, model, input_tokens, cache_read_tokens, output_tokens}` |
| thinking | `thinking` on a `PLANNER_RESPONSE` |
| tool call | `PLANNER_RESPONSE` with `tool_calls:[{name, args}]` (`run_command {CommandLine, …}`, `read_file`, `edit_file`, `write_file`, `call_mcp_tool {ServerName, ToolName, Arguments}`, `invoke_subagent`, `ask_question`, …); such a line has `content` only when the model also wrote text. **No call id** |
| tool result | the next `{type:"GENERIC", source:"MODEL", content}` line(s): `Created At: …` / `Completed At: …` header lines, then the output; `status:"ERROR"` with `error` on a failure, `RUNNING` or `CANCELED` when the session ended in the step |
| injected | `SYSTEM_MESSAGE` (`source:"SYSTEM"` or `"SYSTEM_SDK"`; "The following is a <SYSTEM_MESSAGE> not actually sent by the user…": obor's hook replies, inbox lines, reminders), `CHECKPOINT`, `ERROR_MESSAGE` |
| subagent | `invoke_subagent {Prompt, Role, TypeName}`; its result names the new subagent's conversation id: the child has its own conversation, not lines in this file |

**When.** One line per step, when the step is done: `created_at` spreads across the turn (tool call, its result 3 s
later, the reply 1 s after that), and the lab reads each reply out of the file while agy runs. A step running when the
session ends keeps a single `RUNNING` line (seen 4 times in the existing transcripts, never followed by a `DONE` line).
Step indexes can skip (34, 36, 38 here). Written per step, not per token.

**Bytes.** Per turn (a `USER_INPUT` to the next) over 462 turns: median 2.9 KB, p90 18.7 KB, max 689 KB; the chat lines
(user + text replies) median 0.9 KB, p90 1.5 KB.

**For `{role, text, at, tool}`:** `USER_INPUT` → user (strip the `<USER_REQUEST>` wrapper); `PLANNER_RESPONSE` with
`content` → assistant; each `tool_calls` entry → tool, its result the following `GENERIC` line(s) by order (no id to
pair on); `SYSTEM_MESSAGE`, `CHECKPOINT` skipped. `at` is `created_at` (RFC 3339, no fraction). Read
`transcript.jsonl` (results already cut); `transcript_full.jsonl` only when the whole output is wanted.

## OpenCode

**Yes: the assistant's text is in an event.** OpenCode 2.2.0 gives a plugin `ctx.event.subscribe()` with no `types`
filter: every event of the server, all locations', `{id, created (ms), type, location?:{directory}, data}`; the
session's persisted ones also carry `durable:{aggregateID, seq, version}`. The plugin reads no file and no database.

Run: the live lab (`make conformance TIER=live TURN=1 KIND=opencode KEEP=1`,
`CONF_OPENCODE_MODEL=opencode-go/deepseek-v4.1-flash`), with a throwaway wrapper on the lab's scratch copy of
`opencode/obor.js` that appended every event of an unfiltered `ctx.event.subscribe()` to a file before obor's own
setup. The OC-L2 turn (a role agent in the main checkout) was prompted to run one shell command, then reply.

| What | Event (`data` fields) |
|---|---|
| user text | `session.inbox.enqueued` `{sessionID, inboxID, item:{type:"user", payload:{text, files, agents}, delivery}}` (a prompt typed into the TUI is one too), then `session.inbox.delivered` |
| assistant text | `session.text.started` `{sessionID, assistantMessageID, ordinal}`, `session.text.delta` `{…, ordinal, delta}` (not durable), **`session.text.ended` `{sessionID, assistantMessageID, ordinal, text}`: the whole block** |
| thinking | `session.reasoning.started` / `.delta` / `.ended {text}` |
| tool call | `session.tool.input.started {id, name}`, `.input.ended {id, text}`, **`session.tool.called {id, input, executed}`**; a shell also `shell.created {info:{id, command, cwd, status}}`, `shell.exited {id, exit}` |
| tool result | **`session.tool.success {id, content:[{type:"text", text}], metadata:{status, truncated, exit}}`**; `session.tool.progress`; failures under another `session.tool.*` name (not seen) |
| turn | `session.execution.started`, `session.step.started {assistantMessageID, agent, model}`, `session.step.ended {finish, tokens, cost}`, `session.execution.succeeded \| failed {error} \| interrupted {reason}` |
| subagent | its own session: `session.created` with `data.parentID` (obor.js already tells a child apart that way); its events carry the child's `sessionID` |
| no message | `session.created`, `.model.selected`, `.instructions.updated`, `.usage.updated`, `.renamed`, `.viewed`, `.step.streamed`, and location events (`mcp.*`, `provider.updated`, `model.updated`, `plugin.updated`, …) |

**When.** In order and live: the turn's events arrived at the plugin 0-12 ms after their `created`. The text block's
`text.ended` came 1 ms after its `text.started`; the shell call's `tool.called` at 2.5 s, its `tool.success` 37 ms later,
`execution.succeeded` 15 ms after the text.

**Bytes.** The one-tool turn's session and shell events were 12.6 KB (18.5 KB with the location events); the four that
carry a message (`inbox.enqueued`, `tool.called`, `tool.success`, `text.ended`) 1.8 KB, mostly envelope.

**For `{role, text, at, tool}`:** obor's plugin, on `session.inbox.enqueued` (user), `session.text.ended` (assistant),
`session.tool.called` + `session.tool.success`/failure (tool), appends one line per message to a per-session file
beside the token file it already writes (`tokensPath`), for the session it already adopts (`adopt`: this location's,
no parent); the kind's `Messages` reads that file. `at` is the event's `created`. Deltas are not needed: the ended
event has the whole block. Caveats: only what happens while the plugin runs is recorded (a session resumed under obor
has no history before its start); the events are OpenCode's runtime API, undocumented, so a live row per release
guards them.

## Lab runs

| Run | Summary | Rows that failed, and why |
|---|---|---|
| opencode, no model (the plugin saw no session event) | 16 pass, 2 fail, 2 skip | H-L14, OP-L3: herdr's named-agent registry (`agent_not_ready`, `agent_not_found` right after a start) |
| opencode, `CONF_OPENCODE_MODEL` (two tries) | 0 pass, 1 fail; 7 pass, 7 fail, 5 skip | another lane's OpenCode lab ran at the same time: both use the herdr session `obor-conf-opencode`, and one's close removed the other's socket |
| opencode, `CONF_OPENCODE_MODEL`, alone | **20 pass, 1 fail, 1 skip** | H-L14 as above; OC-L2 (the turn this probe read) passed |
| agy, `gemini-4-hydrogen-low` | **18 pass, 4 fail** | AG-L9 (the model wrote the command as text, no `run_command`), AG-L10 (no reply to the inbox push in 120 s), P10 (no command run), AG-L16 (the bare model's reply not found) |

The lab's edits (the event logger in `makeKit`'s wrapper, a tool-using prompt for OC-L2) were removed afterwards, and
so were the kept scratch dirs. The agy conversation the lab made stays under `~/.gemini/antigravity-cli/brain/`, as
every live agy run's does.

## Not settled

- Claude's write timing comes from one observation in this worker's own session; that a text block can appear up to
  about 2 s after the terminal shows it is that one sample.
- OpenCode: a failed or denied tool's event name and shape (only `session.tool.success` was seen); a turn's events
  when the plugin starts after the session (resume): obor's plugin already notes that no start event reaches a plugin
  set up later.
- agy: that a step's line is on disk before the turn ends was not watched directly (the lab reads replies, which are
  the turn's last step).
- pi: a session with a `bashExecution`, a compaction or a branch (none on this machine; the shapes are pi's docs').
- Codex: the shape of a `spawn_agent` child's lines (none on this machine; `docs/research/codex-subagents.md`).
