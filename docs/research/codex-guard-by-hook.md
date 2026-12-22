# What Codex's hooks can deny and hand in

Question: can Codex's own hooks carry obor's guard (deny a tool call) and the lead's lines (text the model reads), and
what do they miss?

- Date: 2026-12-22, macOS, codex-cli 0.177.1 on herdr, model `gpt-6-luna` at low effort (`gpt-5.6-luna` for
  `request_user_input`).
- Each step is a Codex of its own, started with obor's start args (`-s workspace-write -a never`, obor's MCP server a
  stub) in a fresh trusted dir outside any obor project. Its hooks are the probe's own, trusted by hash.
- Rows `GUARD-codex-<step>` (`tests/conformance/live_guard_codex.go`), captures
  `tests/conformance/testdata/guard/codex-<step>*`. Run:
  `make conformance KIND=codex TIER=live TURN=1 GUARDS=1` (about 100 s).
- Marks: **live** = seen in a row, named in parentheses; **docs** = `learn.chatgpt.com/docs/hooks`, read through a
  summarising fetch; **listed** = `codex app-server`'s `hooks/list`, no turn run.

## Answer

1. **The guard works by `PreToolUse`, with one hole.** Every tool tried runs it before the call and can be refused,
   a subagent's calls included. `write_stdin` runs none: what the model types into an open shell passes unseen.
   `-c features.unified_exec_tty=false` closes it: Codex then refuses to open such a shell.
2. **Codex's default is to allow when the hook fails.** A timeout, exit 1 and broken JSON each let the call run.
   `onFailure="block"` on the hook turns all of them into a refusal.
3. **The lead's lines work.** `SessionStart` and `UserPromptSubmit` add text the model reads; `Stop` makes the turn go
   on with a line.

## Per tool: PreToolUse

"Refused" means that a deny was tried and the call did not run.

| Tool the model calls | `tool_name` | `tool_input` | Result |
|---|---|---|---|
| `exec_command` | `Bash` | `{command}` | refused (**live**, `shell`) |
| `write_stdin` | none: no hook runs | none | **the text runs** (**live**, `stdin`); not with `unified_exec_tty` off, "The typed text" below |
| `apply_patch` | `apply_patch` | `{command}`: the whole patch text | refused (**live**, `patch`) |
| `apply_patch` as a shell command | `Bash`, then `apply_patch` when the first is allowed | the command, then the patch text | refused at `Bash` (**live**, `shell-patch`) |
| an MCP tool | `mcp__<server>__<tool>` | the arguments | refused (**live**, `mcp`) |
| `request_user_input_async` | the same | `{questions[{title, options}]}` | refused, no dialog (**live**, `question`) |
| `request_user_input` (Plan mode) | the same | `{questions[{header, id, question, options}]}` | refused, no dialog (**live**, `question-plan`) |
| `web__run` | `webrun` | `{search_query[{q}], response_length}` | refused (**live**, `web`); the docs say that web search runs no hook |
| `spawn_agent` | `collaborationspawn_agent` | `{task_name, fork_turns, message}`, **`message` encrypted** | refused, no subagent started (**live**, `subagent-deny`) |
| `wait_agent`, `list_agents` | `collaborationwait_agent`, `collaborationlist_agents` | the arguments | runs the hook; no deny tried (**live**, `subagent`, `tools`) |
| `view_image` | the same | `{path}`, absolute in the capture | runs the hook; no deny tried (**live**, `tools`) |
| `sleep`, `clock__curr_time` | `clocksleep`, `clockcurr_time` | the arguments | runs the hook; no deny tried (**live**, `tools`) |
| `list_mcp_resources` | the same | the arguments | runs the hook; no deny tried (**live**, `tools`) |

- A tool of a namespace is named by the namespace and the tool with nothing between them (`clock` + `sleep`). An MCP tool
  keeps its separators.
- `wait`, which waits for a running `exec` script, runs no hook (**live**, `wait`).
- Not called: `image_gen__imagegen`, `followup_task`, `send_message`, `interrupt_agent`, `request_plugin_install`,
  `list_available_plugins_to_install`, `read_mcp_resource`, `list_mcp_resource_templates`. The full list that Codex
  declared is `codex-tools-declared.txt`.
- **Code mode:** the model calls most tools from JavaScript, through its `exec` tool. `exec` itself runs no hook; each
  call inside runs its own (**live**, `shell`). A refused call throws in the script, so the calls after it in the same
  script do not run unless the script catches the error (**docs**: the promise rejects; **live**: `Script failed`).

### Fields

- Every `PreToolUse`: `session_id`, `turn_id`, `transcript_path`, `cwd`, `model`, `permission_mode`, `tool_name`,
  `tool_input`, `tool_use_id`.
- **`cwd` is the directory the command runs in**, not the session's: a call with the shell tool's `workdir` set to `sub`
  had `cwd` `…/sub` (**live**, `workdir`).
- A `Bash` input holds the command alone: not `workdir`, `tty` or a request to leave the sandbox (**live**, `stdin`,
  `workdir`).
- **`apply_patch`'s paths are known before it writes.** They are in the patch text (`*** Add File:`,
  `*** Update File:`), and no file of the patch existed when the hook ran (**live**, `patch`). One patch may name
  several files; a deny refuses all of them. A relative path is relative to `cwd`.
- `apply_patch` run as a shell command gives its second `PreToolUse` `parent_tool_use_id` (the shell call's) and
  `workspace_cwd` (the directory before a `cd`); `cwd` is the one after it (**live**, `workdir`).
- **A subagent's calls reach the same hooks**, with the parent's `session_id`, and with `agent_id` and `agent_type`, which
  the main agent's calls do not have (**live**, `subagent`). `transcript_path` is the subagent's own.

### The typed text

- `exec_command` with `tty: true` opens a session that stays open, and `write_stdin` types into it. The hook sees only
  the command that opened it (`{"command":"sh"}`), without its `tty` (**live**, `stdin`).
- **With `-c features.unified_exec_tty=false`** (a stable feature, on by default) Codex takes `tty` out of the tool's
  declaration and refuses a call that sets it all the same: `TTY execution is disabled by config`. A session without a
  terminal takes no text: `write_stdin failed: stdin is closed for this session` (**live**, `stdin-no-tty`).
- `-c features.unified_exec=false` changes nothing here: the typed command ran (**live**, `stdin-no-unified`).

## Ways to answer a PreToolUse

| The hook | The call | The model reads |
|---|---|---|
| JSON `permissionDecision: "deny"` with a reason | refused | `Command blocked by PreToolUse hook: <reason>`; for a tool other than the shell and `apply_patch`, `Tool call blocked by PreToolUse hook: <reason>. Tool: <tool_name>` |
| exit 2, the reason on stderr | refused | the same |
| JSON `decision: "block"` with a reason | refused | the same |
| JSON `additionalContext` | runs | the text, as a developer message |
| JSON `permissionDecision: "ask"` | **runs** | nothing; the screen shows `Hook failed` |
| exit 1 | **runs** | nothing; the screen shows `Hook failed` |
| JSON that does not parse | **runs** | nothing; the screen shows `Hook failed` |
| no answer within the timeout | **runs**, when the timeout ends | nothing; the screen shows `hook timed out after 3s` |

All **live** (`shell`, `timeout`). After each refusal the turn went on and the model made its next call. The screen shows
`Blocked by hook` with the reason.

### `onFailure="block"`

- With `onFailure="block"` in the hook, `ask`, exit 1, broken JSON and the timeout each refuse the call (**live**,
  `fail-block`). The model reads `PreToolUse hook failed. This hook is configured to block continuation on failure`,
  not the cause; the screen shows the cause. A deny by JSON keeps its own reason.
- The key is `onFailure`, with the values `continue` and `block`. Codex accepts `on_failure` without a warning and ignores
  it (**listed**).
- The docs page does not name it. The trusted hash covers it: `"onFailure":"block"` is one more key of the handler's
  object. The hash has no such key when the hook does not set it (**listed**; `HookHash`, pinned by
  `TestHookHashOnFailure`).

### Two groups on one tool

With a group on the question tools that gives no opinion and one on every tool that denies, both ran and the question was
refused (**live**, `question-both`).

## The lead's lines

| Hook | What it can do | How the model gets it | On screen |
|---|---|---|---|
| `SessionStart` | `additionalContext` | a developer message in the first turn (**live**, `context`) | nothing |
| `UserPromptSubmit` | `additionalContext` | a developer message in that turn (**live**, `context`) | nothing |
| `UserPromptSubmit` | `decision: "block"` | no turn: no model reply and no `Stop` (**live**, `context`) | `Blocked by hook` with the reason |
| `Stop` | `decision: "block"` with a reason, or exit 2 with stderr | the turn goes on with a user message `<hook_prompt hook_run_id="…">reason</hook_prompt>` (**live**, `stop`) | `Blocked by hook` with the reason |

- `SessionStart` runs with the first prompt, not when Codex starts, so its text cannot reach an agent nobody prompted.
- `Stop` can go on more than once: two in a row did. `stop_hook_active` is false at the first `Stop` and true at the
  later ones. `last_assistant_message` holds the reply.
- A `Stop` line is weak against a contrary prompt: after `Reply with exactly OK.`, the model answered both lines with
  `OK`. After a prompt that allowed further lines, it followed both.
- A long text is cut: of about 4,900 tokens the model got the start, the end and the path of a file that holds the whole
  (**live**, `context`). The threshold is 2,500 tokens; the hook's `additionalContextLimit` changes it, and 0 turns it
  off (**docs**).
- No hook runs while the agent is idle, so an idle lead gets a line only at its next prompt.

## Timing and cost

- A hook that only logs took 6 to 7 ms, most of it its own script. From a `PreToolUse` hook's return to the
  `PostToolUse` was 22 to 28 ms, the command included (**live**, `cost`, `shell`; six Codex sessions ran at once).
- obor's processes cost more than Codex's part: `obor kind codex hook` took 30 ms and `obor hook pre-tool-use` 50 ms,
  timed from the shell. One guard call per command adds about 0.2 s to the `cost` step's turn of 7 s with four commands.
- The hook's `timeout` is in seconds, 600 when it is not set (**docs**). With 3, Codex went on after 3.0 s (**live**,
  `timeout`, `fail-block`).

## What the guard task needs

- **A `PreToolUse` group with matcher `*`, `onFailure="block"` and its own timeout.** `HookHash`
  (`kinds/codex/kind/hook.go`) must then add the `onFailure` key.
- **A command that does not hide its failure.** `hookCommand` ends in `|| true`, which turns exit 2 and every crash into
  an allow. The guard needs a command without it.
- **A deny by JSON** (`permissionDecision: "deny"`), so that the model reads obor's reason.
- **A table of tools** with these rows at least: `Bash` → `tool_input.command` and `cwd`; `apply_patch` → each path in the
  patch text against `cwd`; `view_image` → `path`; `mcp__*`; `webrun`; `collaborationspawn_agent`. A tool with no row is
  denied by name, as agy's transport does.
- **`-c features.unified_exec_tty=false` in each guarded start.** Without it `write_stdin` passes the guard. The cost: the
  agent cannot run a program that needs a terminal. Nothing in the docs ties this feature to the guard, so
  `GUARD-codex-stdin-no-tty` is the row that fails when it changes.
- **No text rule on a subagent's task:** the message is encrypted. The subagent's own calls are guarded.
- **The lead's lines:** `UserPromptSubmit` for the lines waiting at a prompt, `Stop` for those at a turn's end. Keep one
  answer under 2,500 tokens. The lines should say that they come from obor, because `Stop`'s reach the model as a user
  message.

## Open

- Whether Codex caps how often `Stop` can go on in one turn.
- Whether a prompt that `UserPromptSubmit` blocked stays in the session's history.
- `updatedInput` (rewrite a call) and a deny by `PermissionRequest` are **docs** only.
- `gpt-6.1-terra` and `gpt-6.2-sol` were not run. All the models `codex debug models` lists use code mode and the same
  shell and patch tools, so the same hooks are likely.
- The rows depend on the model making the call: a call that it did not make is a SKIP. In one run it said that it had no
  spawn tool and ran the subagent's commands itself.
