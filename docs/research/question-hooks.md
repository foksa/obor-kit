# Question hooks: the agent's own structured question, per kind (owner 12-06)

Question: can the Answer panel (`web/src/ui/AnswerPanel.svelte`) build its question UI from the agent's own structured
question instead of parsing the screen (`web/src/lib/dialog.ts`)? Per kind: which hook or plugin event sees the question
tool and with what payload, whether the hook can answer it, the keys that answer it when only keys can, and what obor
receives today.

- Date: 2026-12-06, macOS. Installed: Claude Code 2.1.337, codex-cli 0.172.0, OpenCode 2.2.0, pi 1.7.0, agy 1.5.25.
- Method: each CLI's docs and source (cited), obor's own code, and the earlier probes (`docs/research/console-probes-dialogs.md`,
  `docs/research/agy-probes.md`). Sections 1-5 are from docs and source only. The live probes of the payloads and keys
  (Claude, agy, OpenCode) ran later the same day (`make conformance TIER=live KIND=question`,
  `tests/conformance/live_question.go`); their results are in "Addendum 2026-12-06: live probes" below, and the Answer
  table carries them. What is still open is listed at the end.
- Source versions read: Codex `rust-v0.172.0` (the installed tag), OpenCode `v2.2.0` (the installed tag), both from
  GitHub; pi 1.7.0's installed package (`~/.pi/agent/install/releases/1.7.0/node_modules/@earendil-works/pi-coding-agent`);
  Claude Code's public docs (`code.claude.com/docs/en/hooks.md`, `agent-sdk/user-input.md`, fetched today). Claude Code
  and agy are closed source: their facts are from docs and probes.

## Answer

| Kind | Structured question before the dialog? | Hook/plugin can answer it? | Key fallback |
|---|---|---|---|
| **claude** | **Yes** (live). `PreToolUse` on `AskUserQuestion`: `questions[]` with `question`, `header`, `options[{label, description}]`, `multiSelect`. Fires before the dialog; carries `tool_use_id`. | **Yes**, documented: `permissionDecision: "allow"` + `updatedInput` = the original `questions` + `answers` (question text → label; free text as the value; multi-select labels joined by `", "` or an array). The hook then runs the tool with no prompt. Hook timeout defaults to 600 s. **Live** (last addendum): no dialog while the hook waits or after it answers; a hook that gives up, or is killed at its timeout, lets the dialog show as without it. | Digits and arrows, tab row, a Review tab (live; multi-select: digits toggle, typed text fills "Type something", the unnumbered Submit row advances; addendum). |
| **codex** | **Yes, by hook.** `PreToolUse` with tool name `request_user_input` (a plain function tool; matcher on its name): `{questions:[{id, header, question, options:[{label, description}]}]}`. No `multiSelect`: single choice plus an always-added free-form "Other". Only in Plan mode (blocking) or, behind an under-development flag, Default mode (non-blocking). Needs a Codex hook: obor's Codex kind has `hooks: none` today. | **No.** A `PreToolUse` hook can only continue, rewrite the arguments or block with a reason the model reads; the answer comes from the TUI through the session's `request_user_input` call, which no hook reaches. | Digits, Enter, `tab`, typed text. |
| **opencode** | **Yes, already in obor's plugin** (live, `--standalone`). `ctx.tool.hook("execute.before")` sees `{tool:"question", input:{questions:[{question, header, options:[{label, description}], multiple?}]}, sessionID, id}` (`multiple` present only when true); the server also publishes a `form.created` event (`Form.Info`, `metadata.kind:"question"`, fields `q0…`). | **Yes, by the plugin** (live, last addendum): `ctx.tool.transform` offers `editor.update("question", …)` and `editor.add`, so the plugin can replace the tool's `execute` and return `{answers:[[…],…]}` itself. **But a replaced `execute` cannot hand back to the TUI's form**: calling the tool's own `execute` from it makes a form the TUI never draws. The server's own `POST /api/session/:sessionID/form/:formID/reply` `{answer:{q0:"Green"}}` exists, but the plugin's context has no form client. | Digits, arrows, tab, Enter, typed text (live; multi-select: digits toggle, the typed-answer row's digit opens its box, `tab` to the Submit page, Enter; addendum). |
| **pi** | **No built-in question tool.** pi 1.7.0 ships none; `ctx.ui.select/input/confirm/custom` are for extensions, and `ui_prompt_start` gives only `kind` and `title`. A question exists only if an extension registers a tool (pi's own `questionnaire.ts` example does). | **Only for a tool obor's extension registers itself**: the extension owns the dialog and can dismiss or resolve it (`ExtensionUIDialogOptions.signal`). Nothing for a user's question extension. | None: pi draws no dialog obor can describe. |
| **agy** | **Yes** (live, 1.5.25). `PreToolUse` on `ask_question`: `toolCall: {name: "ask_question", id: "call_…", args: {questions:[{question, options:["Red","Green","Blue"], is_multi_select}]}}`: the questions sit under `toolCall.args`, and the call has an id. Options are plain strings (no descriptions, no header). Fires before the dialog. The transport already receives it (`*` matcher). | **No answer.** agy's hook answers are `allow`, `deny` (+ `reason` the model reads), `ask`, `{}` (a deny). `allow` still shows the dialog in default mode. | Digits, arrows, Enter (live). "Write-in…"'s digit opens its answer box, then text + Enter. Multi-select: digits toggle, Enter submits all. |

Verdict for the panel: three kinds (Claude, OpenCode, agy) deliver the structured question before the dialog, and
Codex can once it gets a hook. Only **Claude** has a documented answer-by-hook, and only **OpenCode** an answer path
through the plugin (to be probed). For every kind the answer by keys must stay: it is the only path that works whichever
way the question was shown, and for Codex and agy it is the only path at all.

A fallback that needs no probe and exists in Claude, Codex and agy: a `deny` carrying the user's answer as its reason
(`"The user answered: Green"`). The model reads the reason as the tool's error; the dialog never shows. It works but it
records a tool failure, not an answer, so a model may retry or comment on it. Treat it as a last resort, not a design.

## What obor receives today, and the smallest addition per kind

How hooks reach obor: each CLI's hook runs `obor hook <name>` (`cmd/obor/main.go:287-318`, `hookRun`), which dials the
project's serve over the wire (`registerInbox`, `guard.*`); a hook can post a fact and wait for serve's reply.

| Kind | Today | Smallest addition |
|---|---|---|
| **claude** | `hooks/hooks.json:7-10`: `PreToolUse` matcher `Bash\|Edit\|Write\|NotebookEdit` → `obor hook pre-tool-use` → `guard.Run`, which treats every tool other than `Bash`, `mcp`, `unguarded` as an edit (`internal/guard/guard.go:102-111`). `AskUserQuestion` never reaches obor. The dialog is read only from the screen (`kinds/claude/kind/dialog.go`). | A second `PreToolUse` group, matcher `AskUserQuestion`, running a new hook name (not `pre-tool-use`: the guard would run its edit rule on it) that posts `{agent, session_id, tool_use_id, questions}` to serve. For an answer from the web the same hook waits for serve's reply (up to a bound under its `timeout`, set explicitly in `hooks.json`) and prints the `allow` + `updatedInput` JSON; on no answer it exits 0 with no output and the dialog shows as today. Add `PostToolUse` on `AskUserQuestion` (`tool_response`) to know when it was answered, whoever answered. |
| **codex** | `kinds/codex/kind/kind.go:139`: `"hooks": "none"`; nothing from Codex's hooks. The rollout (`~/.codex/sessions/…jsonl`, read by `kinds/codex/kind/messages.go`) would hold the `function_call` `request_user_input` with its arguments, but no rollout I found has one, so that is unverified. | Either a Codex hook file (`.codex/hooks.json`, per-project: loaded only for a trusted project, the hook definition's hash reviewed and trusted, `--dangerously-bypass-hook-trust` skips it; docs: `developers.openai.com/codex/hooks`) with a `PreToolUse` matcher `request_user_input` that only posts the payload (answers nothing), or reading the call from the rollout. Both are large for a one-way feed: the hook adds Codex's hook-trust machinery to every Codex agent. |
| **opencode** | `opencode/obor.js:149`: `question` is in `PASS`, so `toolEvents` makes no event for it; `opencode/obor.js:883` hook `execute.before` already receives the call (tool name, `input`, `sessionID`, `id`) and drops it. | In that hook, when `call.tool === "question"`, post `{session_id, call id, questions}` to serve (a new `obor hook question`). To answer from the web, `ctx.tool.transform(e => e.update("question", t => { …replace t.execute… }))`. |
| **pi** | `pi/obor.js` registers `pi.on(...)` handlers for tool, session and prompt events (`pi/obor.js:682-832`); no question. | Nothing unless obor decides to give pi a question tool: `registerTool` an `ask_question` in `pi/obor.js` whose `execute` posts to serve and shows `ctx.ui.select` with `signal`, resolving on whichever answers first. That is a feature (a new tool the model must be told about), not a hook. |
| **agy** | `kinds/agy/kind/hook.go:95`: `"ask_question": passTool` (the transport answers `ask`, runs no obor hook); `HooksFile` matcher `*` (`hook.go:58-69`) so the event already reaches the transport. | In the transport, map `ask_question` to the same new `obor hook question` (post only: `{"decision":"ask"}` is the answer, so the dialog shows). agy's hook timeout is 30 s (`HookTimeoutSeconds`), so it cannot wait for a person; no answer by hook. |

## 1. Claude Code

**Event.** `PreToolUse` matches `AskUserQuestion` by name (hooks reference, "PreToolUse": "Matches on tool names … `AskUserQuestion`, and
`ExitPlanMode`"; `#### PreToolUse input`: `tool_name`, `tool_input`, `tool_use_id`, plus the common fields `session_id`,
`transcript_path`, `cwd`, `permission_mode`, `hook_event_name`).

**Payload** (`#### PreToolUse` → `##### AskUserQuestion`; `agent-sdk/user-input.md` "Question format"):

```json
{"questions":[{"question":"Which framework?","header":"Framework",
  "options":[{"label":"React","description":"Component library"},{"label":"Vue","description":"Progressive framework"}],
  "multiSelect":false}]}
```

- 1 to 4 questions, 2 to 4 options each; `header` at most 12 characters; `multiSelect` optional.
- `options[].preview` exists only when the session sets `toolConfig.askUserQuestion.previewFormat` (SDK option): absent in
  a TUI session.
- `answers` is not set by Claude. Not available in subagents (`user-input.md`, "Limitations").
- There is no free-text field in the payload: the dialog adds "Type something." and "Chat about this" itself
  (`kinds/claude/kind/dialog.go`, `console-probes-dialogs.md` Q2).

**Answer by hook** (documented): "Tools that require user interaction" in the hooks reference: return
`permissionDecision: "allow"` with `updatedInput` holding the original `questions` and an `answers` object; "Returning
`"allow"` alone is not sufficient". Answer shapes (`user-input.md`, "Response format"):

- key: the question's `question` text; value: the option's `label`;
- multi-select: an array of labels, or the labels joined with `", "`;
- free text: the user's text as the value (not the word "Other");
- `response`: a general reply that is no answer to any question; Claude then reads "The user responded: …".

The hook may take as long as its `timeout` (default 600 s for `command` hooks, hooks reference, "Hook handler fields"):
set it in `hooks.json`, as obor's other hooks set 10 to 15 s. The same page's "Defer a tool call for later" is `-p`
only (not for the TUI).

**What happens to the terminal dialog**: the docs say the tool "runs without prompting". A running PreToolUse hook
holds the tool before the dialog exists, so while it waits **no dialog is up** and the screen shows a working turn; a
hook that returns no opinion (exit 0, empty) lets the dialog come up as today. Neither has been seen live. Two things the
panel must not assume until probed: that the pane's status reads `blocked` during the wait (it likely reads `working`),
and that the screen shows nothing while the hook waits.

**Keys** (probed: `console-probes-dialogs.md` Q2; hint rows and tabs `kinds/claude/kind/dialog.go`):

| Form | Keys |
|---|---|
| Single question, single choice | the choice's digit answers at once (the probe: `2` → Green). Down + Enter also works. |
| Free text | type the text, Enter (the "Type something." row takes typed text; its digit is `free`, which `serve` reads from the screen). |
| Dismiss | Esc: no answer, the turn ends. |
| Several questions | a tab row `←  ☐ Defaults  ☐ Release  ✔ Submit  →`; the bundle's state names (`next-question`, `prev-question`, `shouldAdvance`, `isMultiSelect`, `hideSubmitTab`, `Review your answers`, `Submit answers`) show an answer advances to the next tab, and the last tab is a review with `1. Submit answers` / `2. Cancel` (`kinds/claude/kind/dialog.go` reviewTab). Left/right (the hint says "Tab/Arrow keys to navigate") moves between tabs. |
| Multi-select | the dialog prints "(Select all that apply)" (bundle string); how a choice is toggled (digit, space or Enter) and how it advances is **not probed**. |
| Free text across tabs | typing edits the "Type something." row in place; a question with typed text shows `ctrl+g to edit in Vim` in the hint. |

A form answer for Claude is therefore: per question, its choice digit (single), or its text + Enter; then, at the review
tab, `1`. That is derivable from the structured question (the option's index + 1); the dialog's own order is the payload's
order plus "Type something." and "Chat about this" (`free` finds it by place).

## 2. Codex

**Tool.** `request_user_input` (`codex-rs/core/src/tools/handlers/request_user_input_spec.rs:9`), registered as a plain
function tool whose handler is `RequestUserInputHandler` (`handlers/request_user_input.rs:24-43`). Schema
(`request_user_input_spec.rs:16-89`): `questions[]` of `{id (snake_case), header (≤12 chars), question, options[{label,
description}]}`, "Prefer 1 and do not exceed 3", options "2-3 mutually exclusive choices… the client will add a free-form
'Other' option". `normalize_request_user_input_tool_args` (`:105-121`) refuses a question with no options and sets
`is_other = true`. No `multiSelect`; `isSecret` exists in the protocol struct (`codex-rs/protocol/src/request_user_input.rs:15-29`).

**Availability.** `request_user_input_unavailable_message` (`request_user_input_spec.rs:91-103`): only in the collaboration modes
the handler is built with (Plan mode; Default mode only with the `default_mode_request_user_input` feature, "under
development", default off: `codex-rs/features/src/lib.rs:444`, `:2193-2197`). The event's `isBlocking` is `mode == Plan`
(`handlers/request_user_input.rs:81-85`). Inference, not run: the "held behind ⇧←" Codex question of the probe
(`console-probes-dialogs.md`) is a non-blocking Default-mode question; Plan mode blocks.

**Hook.** `PreToolUse` runs for it: the trait's default `pre_tool_use_payload` returns the tool name and the JSON arguments
for any function tool (`codex-rs/core/src/tools/registry.rs:177-186`), and `apply_pre_tool_use` (`registry.rs:1174-1215`)
is called by the dispatcher for every tool (`registry.rs:901`). Docs: "Other local function tools: Yes … Match the function
tool name, such as `update_plan`" (`developers.openai.com/codex/hooks`, "Tool coverage"). Payload: the common fields
(`session_id`, `transcript_path`, `cwd`, `turn_id`, `permission_mode`, `model`) plus `tool_name: "request_user_input"`,
`tool_input: {questions:[…]}`.

**Answer by hook: no.** The outcomes of `run_pre_tool_use_hooks` are `Blocked(reason)` (an error returned to the model,
`registry.rs:1197-1198`) or `Continue{updated_input}`, which rebuilds the call's arguments
(`registry.rs:1199-1213`, `with_updated_function_input` `:213-`): the handler then still calls
`session.request_user_input(…)` and waits for the TUI's answer (`handlers/request_user_input.rs:87-94`). No input field
carries an answer. Result text to the model is `{"answers":{"<question id>":{"answers":["<label>", "user_note: <text>"]}}}`
(`protocol/src/request_user_input.rs:44-52`, `mod.rs:848-889`).

**Other structured routes.** The app-server protocol has `item/tool/requestUserInput`
(`app-server-protocol/schema/typescript/v2/ToolRequestUserInput*.ts`): the TUI is an app-server client, and a client
that answers is the real answer-by-protocol path, but obor drives the TUI in a terminal, not a client. Not explored.

**Keys** (`codex-rs/tui/src/bottom_pane/request_user_input/mod.rs`, tag `rust-v0.172.0`; the probe's screens agree for the
single question):

| Form | Keys |
|---|---|
| Open a held (Default-mode) question | `shift+left` (probe: "⇧← to answer"); `⇧→` returns to the prompt. |
| Single choice | the choice's digit 1-9 selects, commits and advances/submits (`:354-364`, `:1366-1373`). Up/Down (or `k`/`j`) move, Space or Enter commits. |
| Free text ("Other", digit = options + 1, label in the source "None of the above", drawn "Other" in the probe's 0.172.0 screen) | Enter on the Other row, or `tab` on any selected row, moves to the notes box; type, Enter commits (`:1348-1359`). A digit on the Other row commits "Other" with no note and advances (`:1367-1373`): use Enter, not the digit. Answer: `[label, "user_note: text"]`. |
| Several questions | Left/Right (or `h`/`l`) move between questions (`:1272-1310`); Enter/digit on the last submits, or opens "Submit with unanswered questions?" (`Go back`) when some are unanswered (`:848-860`, `:65-69`). |
| Dismiss | Esc closes notes first, then the interrupt key interrupts the turn (`:1215-1226`). |
| Multi-select | none: Codex has no multi-select. |

## 3. OpenCode

**Tool.** `question` (`packages/core/src/tool/plugin/question.ts`, v2.2.0, `:10`). Input (`:23-25`; item `Question.Prompt`,
`packages/schema/src/question.ts`): `questions[]` of `{question, header (≤30), options[{label, description}], multiple?}`.
"A 'Type your own answer' option is added automatically" (`:19`). Output `{answers: string[][]}`; the model reads
`User has answered your questions: "<q>"="<a, b>" …` (`:38-46`); a dismissal is `CancelledError` ("The user dismissed
this question", `:32-36`, `:97`).

**Form and events.** `execute` calls `Form.ask` with `title: "Questions"`, `metadata.kind: "question"` and one field per
question: key `q<i>`, type `string` (single) or `multiselect`, `options[{value=label, label, description}]`, `custom: true`
(`:62-86`, `:119-132`). `Form.create` publishes `form.created` (`packages/core/src/form.ts:145`; events
`form.created`/`form.replied`/`form.cancelled`, `packages/schema/src/form.ts:173-177`). Answer shape:
`Form.Answer = Record<key, string | number | boolean | string[]>` (`schema/src/form.ts:149-160`), so `{q0:"Green"}`,
`{q1:["A","B"]}`. A free-text answer is the typed string in the same slot.

**Plugin hooks that see it** (opencode 2.2.0 `Context`, `packages/plugin/src/promise/plugin.ts:26-58`):

- `ctx.tool.hook("execute.before", …)` with `{tool, sessionID, agent, messageID, id, input}` (`packages/plugin/src/promise/tool.ts`,
  `ToolHooks`); it may throw to reject the call (the model reads the message). **Obor's plugin already runs this hook**
  (`opencode/obor.js:883`) and drops `question` (`PASS`, `:149`).
- `ctx.event.subscribe({types})` (`obor.js:938`) with `"form.created"` in the types; the event's data holds the whole
  `Form.Info` with `id`. `EVENT_TYPES` (`obor.js:539-551`) has no form type today.
- No form domain in `Context`: the plugin cannot call `Form.reply`.

**Answer by plugin (unprobed).** `ctx.tool.transform(editor => editor.update("question", t => …))` ("Updates an existing tool;
missing IDs are ignored", `packages/plugin/src/promise/tool.ts`, `ToolEditor`) lets the plugin wrap or replace `execute`
(`Info.execute(input, context) => Promise<Result>`). A replacement that asks serve and returns `{output:{answers},
content}` answers the model with no form and no terminal dialog; a wrapper that races the original against serve keeps the
terminal dialog and needs a way to cancel the form (none in the context). Alternatively the server's HTTP API
(`packages/protocol/src/groups/session.ts:768`, `POST /api/session/:sessionID/form/:formID/reply`, payload `{answer}`; the
list/get/cancel routes sit beside it) answers any form, but the lane runs `opencode --auto --standalone` (own server) and
no address reaches the plugin in what I read. Unprobed.

**Keys** (probed for the single question: `2` answers; Esc dismisses; text + Enter answers `console-probes-dialogs.md`;
the form's source: `packages/tui/src/mini/footer.form.tsx:243-300`; **this file is the "mini" footer, not shown to be the
main TUI**, so multi-select behaviour is from it and unprobed):

| Form | Keys |
|---|---|
| Single question, single choice | the digit 1-9 picks and submits (`choose`, `:283-286`; `formSingle` submits at once). Up/Down/`j`/`k` move; Enter chooses. |
| Free text ("Type your own answer", digit = options + 1) | the digit (or Enter on it) opens the edit box; type, Enter commits (`commitInput`, `:164-173`); submits at once for one question. |
| Multi-select | digits or Enter toggle (`choose` returns without submitting when `multiple()`); `tab`/Right moves to the next question, then a confirm page; **Enter on the confirm page submits** (`:271-274`). |
| Several questions | `tab`/`l`/Right next, `shift+tab`/`h`/Left previous; the last step is a confirm page `enter submit   esc dismiss`. |
| Dismiss | Esc cancels the form (`:247-251`). |

## 4. pi

- pi 1.7.0 has **no question tool.** `grep` of the package's docs and examples finds `question.ts` and `questionnaire.ts`
  only as extension examples (`examples/extensions/README.md:36-37`); `docs/extensions.md:3291-3292`.
- `ui_prompt_start` / `ui_prompt_end` (`docs/extensions.md:698-714`) are notifications when an extension opens
  `select/confirm/input/editor/custom`: `event.kind` (`select|confirm|input|editor|custom`) and `event.title`; no options.
  `select()`'s dialog options accept an `AbortSignal` ("programmatically dismiss the dialog",
  `dist/core/extensions/types.d.ts:40-50`), `blockedKind` (`permission|question|auth`), and `timeout`. pi reports
  `select`/`input` to the terminal as program status "question" and `confirm` as "permission"
  (`docs/extensions.md`, "Program Status Kind"), which is the `blocked` obor reads (OSC 7501).
- A tool's input is visible to `pi.on("tool_call", …)` (`docs/extensions.md:973-1010`, can block or mutate `input`), so an
  extension that registers its own question tool is seen there with its own payload. That tool's shape is the extension's.
- The probe found no pi dialog and no question tool (`console-probes-dialogs.md`, "pi has no dialogs").
- Keys for a user's extension dialog: `ctx.ui.select` is a list (up/down, Enter); `questionnaire.ts` is a tab bar. obor
  cannot know either.

Recommendation: pi is `structured no, answer-by-hook no, no key fallback`; the panel offers the keypad only.

## 5. agy

- `ask_question` PreToolUse payload (`docs/research/agy-probes.md:843`, agy 1.5.17): `{"questions":[{"question":"Do you
  want to continue?","options":["(Recommended) yes","no"],"is_multi_select":false}]}`; "the hook ran before the dialog".
  Options are strings only: no descriptions, no header, no free-text field. The dialog adds a "Write-in..." row
  (`console-probes-dialogs.md`, agy question).
- The hook's answers: `{"decision":"allow"|"deny"|"ask", "reason"}`; `{}`, `""`, a non-zero exit or a 30 s timeout deny
  (`agy-probes.md:173-178`). `allow` shows agy's own permission prompt in default mode. Nothing carries an answer.
  `PreInvocation` can `injectSteps` a system message, which is not an answer to a pending tool call.
- Keys (probed, herdr only: `console-probes-dialogs.md`): the digit answers at once; down + Enter and Esc ("Skip");
  typed text + Enter does **not** reach "Write-in…" (Enter picks the selected choice), so a write-in needs the Write-in
  row selected first (its digit, then typing was not probed). Multi-select (`is_multi_select: true`) keys: not probed.

## Design implications for the Answer panel

1. A **pending-question record** in serve, keyed by agent + the CLI's call id (`tool_use_id`, OpenCode's `id`, agy's
   `toolCall.id`, Codex has `call_id`/`turn_id`), holds the structured question. The panel builds its form from it when present
   and otherwise falls back to `dialog.ts`'s screen read. The screen rule stays: it is the only source for Codex (until it
   has a hook), pi and trust/permission dialogs.
2. **Answering by keys is derivable from the structured question** for every kind: the option's index + 1 is its digit
   in Claude, Codex, OpenCode and agy (Claude and agy add their extra rows after the options; Codex and OpenCode add
   theirs after the options too), so serve can turn `{question → label}` into the digit(s) above. The one thing the
   order does not give is the free-text row's digit: `options + 1` for Codex and OpenCode, and Claude's "Type something."
   sits at `options + 1` as well (`dialog.go` finds it by place), agy's "Write-in…" at the same index but needs a
   select first. The panel's existing `free`/`digit` model already holds this.
3. A hook that **blocks to wait for the web** replaces the terminal dialog for the wait, so it is only safe with a bound
   and an exit to the dialog: Claude's 600 s default and the "no output = dialog as today" exit make that possible; agy's
   30 s and Codex's no-answer make a waiting hook unusable there.
4. The status a terminal shows while a PreToolUse hook waits is probably `working`, not `blocked`; serve would carry the
   pending question itself (a needs-you item) instead of reading `blocked` off the pane.
5. Multi-select is Claude, OpenCode and agy only; Codex has none. Option descriptions: Claude, Codex and OpenCode carry
   them; agy does not.

## Addendum 2026-12-06: live probes

`make conformance TIER=live KIND=question [AGENTS=claude,agy,opencode]` (`tests/conformance/live_question.go`, rows
`QST-<kind>-<probe>`, non-gating). Each kind ran on herdr 0.9.5 in the throwaway session `obor-conf-dlg`, in fresh
scratch dirs outside any obor project, through obor's herdr adapter (`dlgRun`, `live_dialogs.go`). The hook or plugin
was the probe's own (never obor's) and only recorded. The dialog was walked one key at a time, with a screen saved
after each key. Captures (each payload, each screen, scrubbed) are in `tests/conformance/testdata/question/`, named
`<kind>-<probe>-<what>`. Versions: Claude Code 2.1.337 (Haiku), agy 1.5.25 (Gemini 4 Hydrogen low, accept-edits),
OpenCode 2.2.0 (`--standalone`, DeepSeek V4.1 Flash).

### Claude: verified

A `PreToolUse` hook from `--settings`, matcher `AskUserQuestion`, that saves the payload and prints nothing (no opinion).
One call with two questions: a single choice (Red, Green, Blue), then a multi-select (Apple, Banana, Cherry).

| Point | Result | Capture |
|---|---|---|
| Payload | `tool_name: "AskUserQuestion"`, `tool_input.questions[{question, header, options[{label, description}], multiSelect}]` (`multiSelect: false` written out), `tool_use_id: "toolu_…"`, plus `session_id`, `transcript_path`, `cwd`, `permission_mode`, `prompt_id`, `effort`. Saved before the dialog was up. | `claude-keys-PreToolUse-0.json` |
| No opinion | The dialog comes up as without the hook; herdr reads `blocked` (no note). | `claude-keys-0-open.txt` |
| Tab row | `←  ☐ Colour  ☐ Fruits  ✔ Submit  →`; an answered question's box turns `☒`. Hint: "Enter to select · Tab/Arrow keys to navigate · Esc to cancel". | `claude-keys-0-open.txt`, `claude-keys-1-2.txt` |
| Single choice among several | its digit answers it and moves to the next tab (2 → Green, then Fruits). | `claude-keys-1-2.txt` |
| Multi-select rows | `1. [ ] Apple` … `3. [ ] Cherry`, `4. [ ] Type something`, an **unnumbered `Submit` row**, the rule, `5. Chat about this`. | `claude-keys-1-2.txt` |
| Multi-select keys | **A digit toggles its row** (`[✔]`) and leaves the cursor where it is. | `claude-keys-2-1.txt`, `claude-keys-3-3.txt` |
| Free text in a multi-select | typing moves the cursor to row 4, which ticks and shows the text (`❯ 4. [✔] Kiwi`); the hint adds "ctrl+g to edit in Vim". While that row holds the text, the arrows edit it: Right moves nothing out of the row. **Down** goes to the `Submit` row. | `claude-keys-4-text.txt`, `claude-keys-5-down.txt` |
| Leaving the question | **Enter on `Submit`** moves to the next tab (here the Review tab). | `claude-keys-6-enter.txt` |
| Review tab | "Review your answers": each question → its answer ("Apple, Cherry, Kiwi"), then `1. Submit answers` / `2. Cancel`. Enter on Submit answers submits; the transcript reads "Answered Claude's questions", the reply GREEN-APPLE+CHERRY+KIWI. | `claude-keys-6-enter.txt`, `claude-keys-7-enter2.txt` |

An earlier walk of the same call (its screens not kept) showed two more things. **Enter on an option row toggles it**
rather than advancing. **Right** moves to the next tab when the cursor is on an option row, not in the text row.

So a form answer by keys is: per single question, its digit. Per multi-select question, each chosen digit, then
typed text if any, then Down to `Submit` (from the text row) and Enter. Then Enter at the Review tab.

### agy: verified

A workspace `.agents/hooks.json` whose `PreToolUse` on `ask_question` saves the payload and answers `{"decision":"ask"}`.

| Point | Result | Capture |
|---|---|---|
| Payload | `toolCall: {name: "ask_question", id: "call_<digits>", args: {questions: [{question, options: ["Red","Green","Blue"], is_multi_select}]}}`, beside `conversationId`, `rootConversationId`, `cwd`, `transcriptPath`, `modelName`, `stepIdx`, `lastUserInput`, `workspacePaths`, `artifactDirectoryPath`. The questions sit under `toolCall.args`, and **the call has an id** (`toolCall.id`). | `agy-multi-PreToolUse-0.json`, `agy-writein-PreToolUse-0.json` |
| Two questions | one dialog, "Question 1/2" then "Question 2/2"; on the single question the hint is "↑/↓ Navigate · → Next · enter Select · esc Skip", and its digit answers it and moves on. | `agy-multi-0-open.txt`, `agy-multi-1-2.txt` |
| Multi-select keys | rows `1. [ ] Apple` … `4. Write-in...`, hint "↑/↓ Navigate · ← Back · space Toggle · enter Submit All · esc Skip". **A digit toggles its row** (`[x]`) and moves the cursor there; **Enter submits all** (reply GREEN-APPLE+CHERRY). | `agy-multi-2-1.txt`, `agy-multi-3-3.txt`, `agy-multi-4-enter.txt` |
| Write-in keys | the Write-in row's digit (options + 1, here 4) selects it and opens "Your answer:" ("enter Submit · esc Back"). Typed text goes there; Enter submits it (reply PURPLE). | `agy-writein-1-4.txt`, `agy-writein-2-text.txt`, `agy-writein-3-enter.txt` |

### OpenCode: verified

A scratch plugin package named by `OPENCODE_CONFIG` (`plugins: ["file://…"]`) whose `ctx.tool.hook("execute.before")`
saves each call and changes nothing. One call with two questions, the second `multiple`.

| Point | Result | Capture |
|---|---|---|
| `execute.before` | receives `{tool: "question", id: "call_…", sessionID, input: {questions: [{question, header, options[{label, description}], multiple?}]}}`; `multiple` is present on the multiple question only. Saved before the form was up. | `opencode-keys-execute-before.jsonl` |
| Form | in the `┃` gutter: "→ Asked 2 questions", "Questions", the tab row `Colour  Fruits  Submit`; the single question's hint is "⇆ tab  ↑↓ select  enter confirm  esc dismiss"; herdr reads `blocked`. | `opencode-keys-0-open.txt` |
| Single choice among several | its digit answers it and moves to the next question. | `opencode-keys-1-2.txt` |
| Multi-select keys | rows `1. [ ] Apple` … `4. [ ] Type your own answer`, hint "⇆ tab  ↑↓ select  enter toggle  esc dismiss"; **a digit toggles its row** (`[✓]`). | `opencode-keys-2-1.txt`, `opencode-keys-3-3.txt` |
| Free text | **the typed-answer row's digit** (options + 1, here 4) ticks it and opens its edit box (hint "⇆ tab  enter done  esc close"). Typed text replaces the row's label (`4. [✓] Kiwi`). **Enter** closes the box and keeps the text, and the hint returns to the toggle one. | `opencode-keys-4-4.txt`, `opencode-keys-5-text.txt`, `opencode-keys-6-enter.txt` |
| Submit page | `tab` moves to it: "Colour: Green", "Fruits: Apple, Cherry, Kiwi", hint "⇆ tab  enter submit  esc dismiss"; **Enter submits** (reply GREEN-APPLE+CHERRY+KIWI). | `opencode-keys-7-tab.txt`, `opencode-keys-8-enter2.txt` |

This matches the mini footer's source read in section 3 (`footer.form.tsx`): the main TUI's form behaves the same.

### Still not verified

Not in this probe (owner 12-06: payloads and keys only):

- **Answer by hook or plugin:** Claude's `updatedInput`, OpenCode's `ctx.tool.transform`; the pane status while a hook
  waits (all probed later: "Addendum 2026-12-06: answering through the hook or the plugin"); whether `PermissionRequest`
  fires.
- **Codex:** its hook, Plan vs Default mode, the free row's label, the rollout.
- **agy:** `ask_question` under other permission modes (auto).
- **OpenCode:** `form.created` through `ctx.event.subscribe`; reaching the server's URL for `form.reply`.
- **pi:** nothing to probe unless obor decides to register a question tool.

## Concerns

- **The question's two sources can disagree.** A hook-fed structured question and the screen-parsed dialog describe the
  same event; serve needs one rule for which wins (the screen is truth for what is on screen, the hook for what the agent
  asked), or the panel shows a form whose digits do not match the dialog. Recommendation: use the hook's question for the
  form's text and options, the screen only to confirm a dialog is up and to find the free row's digit.
- **Codex's hook needs Codex's hook trust.** A per-project `.codex/hooks.json` is skipped until its hash is reviewed
  and trusted in the TUI; for a read-only feed that is a poor trade. Reading the rollout, or leaving Codex on the screen
  rule, avoids it.

## Addendum 2026-12-06: the answer walk's probes (P1-P6)

These are the probes behind the question facts serve's walk of a question's dialog reads (`agents.ActionKey`,
`app.answerAction`). They use the same harness, throwaway sessions, scratch dirs and versions as the addendum above
(OpenCode 2.2.0 as there; the model calls differ per run). The rows are `QST-<kind>-<probe>`:

- Key walks, as above, in `tests/conformance/question.go`.
- Rule walks (`QST-<kind>-rule*`, P2 and P4-P6): each action the answer rule's on the last screen read, as serve's walk
  sent it. Their facts are checked today by the action walks (addendum 2026-12-07: a digit-first own text per kind,
  agy's multi-select asked first), which take `QUESTION_TERM=herdr|hc|rex` and `QUESTION_ROWS=<ids>`.

Captures are in `tests/conformance/testdata/question/`, named `<kind>-<probe>-<what>` on herdr and
`<kind>-<probe>-<terminal>-<what>` on hc and Rex. A rule walk's `<what>` is `<n>-<action>`: a digit, a key,
`text<length>` (bare) or `text<length>-enter`. The screen at the end is saved as `-end` when no reply names an answer.

### P1: Claude's Tab out of a multi-select

| Probe | Result | Capture |
|---|---|---|
| `tabopt`: ticks 1 and 3, cursor on an option row, Tab | goes to the next tab and keeps the ticks | `claude-tabopt-*` |
| `tabtext`: ticks, own text typed (cursor in the text row), Tab | **moves the cursor to `Submit` only**: the tab stays; Enter on `Submit` then moves on | `claude-tabtext-*` |

Tab leaves a multi-select only from an option row. The rule keeps Down to `Submit` and Enter, which leaves from either
row (`multi_leave: submit`).

### P2: an own text that starts with a digit

| Probe | Result | Capture |
|---|---|---|
| Claude `digitone`: `2Tone` typed in a single choice | lands whole (2TONE): typed text goes to the free row, not to the digit's option | `claude-digitone-*` |
| Claude `digitmulti`: ticks, then `3Kiwi` | lands whole beside the ticks (GREEN-APPLE+CHERRY+3KIWI) | `claude-digitmulti-*` |
| OpenCode `digittext`: the free row's digit, then `2Tone` in its box | lands whole (2TONE) | `opencode-digittext-*` |
| `ruledigit` rule walks, each kind on each terminal | 2TONE-APPLE+CHERRY, 9 of 9 | `<kind>-ruledigit[-<terminal>]-*` |

### P3: Claude's last step

| Probe | Result | Capture |
|---|---|---|
| a single question (`digitone`) | no review tab: the digit, or the text with Enter, submits | `claude-digitone-*` |
| `multione`: one multi-select alone | **has a review tab**: Down to `Submit`, Enter, then Enter at `Submit answers` | `claude-multione-*` |
| `textamong`: own text in a single choice among several | the text with Enter answers it and moves to the next tab | `claude-textamong-*` |

So the walk reads the last step off the screen (Review) and never counts it. `last_step` says the kind has one.

### P4: OpenCode

| Probe | Result | Capture |
|---|---|---|
| `textone`: own text in a one-question dialog | the free row's digit opens its box (hint **`enter submit  esc close`**); the text, then Enter, submits (JADE) | `opencode-textone-*` |
| `lastsingle`: a single choice last of several | its digit goes to the Submit page; Enter there submits | `opencode-lastsingle-*` |
| `ruletext`: own text in a single choice among several | the box's hint is **`⇆ tab  enter confirm  esc close`** | `opencode-ruletext-*` |
| `ruletext` on herdr, the text and Enter in one send | **OpenCode carries the text into the next question**: the fruits' free row shows `[✓] Purple`. The walk stops there, partial (no action fits). | `opencode-carry-*` |

The reader read neither box hint as open. Both now count as the box open: every hint that ends `esc close`.

herdr's `pane.send_input` sends the text and its Enter in one request; Rex pastes, then presses Enter as a second
request. Only herdr showed the carry. The rule now types a box's text bare and makes Enter the next action once the
screen shows the text. These are the steps the first key walks took (`opencode-keys-5-text`, `-6-enter`;
`agy-writein-2-text`, `-3-enter`). With it, `ruletext` and `ruledigit` pass on herdr. hc types text only with Enter, so
serve's walk sends a box's text with its Enter there: OpenCode on hc showed no carry (3 of 3).

### P5: agy

| Probe | Result | Capture |
|---|---|---|
| `multifirst`: a multi-select before the last question | hint `↑/↓ Navigate · → Next · space Toggle · enter Submit`: **Right moves on** and keeps the ticks; Enter would submit the whole dialog | `agy-multifirst-*` |
| `multiwritein`: a write-in in the last question, a multi-select | its digit opens the box (hint **`enter Submit All · esc Back`**); Enter there submits the whole dialog | `agy-multiwritein-*` |
| `writeinfirst`: a write-in on a single choice before the last | the text with Enter answers it and moves on (the row's FAIL is the harness: after the close, its dialog check matched agy's `esc to cancel` bar and sent Escape) | `agy-writeinfirst-*`, `agy-rule-*` |

One fact covers these: agy's Enter in a multi-select, its write-in box included, submits the whole dialog.
- A multi-select before the last question is left by Right and takes no own text (`multi_leave: enter`); obor web's
  row offers no own answer there.
- The last multi-select is left by Enter, its write-in's Enter included.

No fourth rule was needed: one rule function serves all three kinds. herdr sometimes reads agy's open dialog as
`working`, not `blocked` ("dialog up, not reported"). The row then carries no question. A status alone never ends the
walk: the screen must stop showing the question.

### P6: the rule walks on herdr, hc and Rex

Each row answers by the rule alone. A pass is the dialog closing after the walk's last action, and the agent's reply
naming the answers. On hc the reply is read off the whole screen: hc's pane is taller than the harness's 30-line view.

| Row | Answers | herdr | hc | Rex |
|---|---|---|---|---|
| `QST-claude-rule` | Green; Apple, Cherry, own Kiwi (bare) | PASS | not offered (SKIP: hc cannot type bare) | PASS |
| `QST-claude-ruletext` | own Purple; Apple, Cherry | PASS | PASS | PASS |
| `QST-claude-ruledigit` | own 2Tone; Apple, Cherry | PASS | PASS | PASS |
| `QST-opencode-rule` | Green; Apple, Cherry, own Kiwi | PASS | PASS | PASS |
| `QST-opencode-ruletext` | own Purple; Apple, Cherry | PASS | PASS | PASS |
| `QST-opencode-ruledigit` | own 2Tone; Apple, Cherry | PASS | PASS | PASS |
| `QST-agy-rule` | own Purple; Apple, Cherry | PASS | PASS | PASS |
| `QST-agy-ruledigit` | own 2Tone; Apple, Cherry | PASS | PASS | PASS |
| `QST-agy-rulefirst` | Apple, Cherry (Right); Green | PASS | PASS | PASS |

- **Timing.** Each action showed on screen within 150-410 ms on herdr, 150-160 ms on hc and 190-360 ms on Rex. Serve's
  2 s wait per action leaves a wide margin.
- **Rex** draws at 80 columns. Once Claude's multi-select hint names `ctrl+g to edit in Vim`, it wraps onto a row of its
  own (`cancel`). The reader now takes a hint wrapped onto one more row (`claude-rule-rex-4-text4`,
  `claude-ruletext-rex-6-down`).
- **hc.** Claude's multi-select own text must go in bare, which hc cannot send. obor web offers no own answer there,
  and serve refuses one (`no_text`). Every other case passed on hc.

Every case the walk takes was probed on each terminal. A case the facts cannot walk is not offered: the read offers
only the actions the kind's facts take (`agents.QuestionRead`, by `agents.ActionKey`; no `next` out of a multi-select
with no way out). Codex and pi are not probed and hold no structured question.

## Addendum 2026-12-06: answering through the hook or the plugin

Question: can Claude's hook and OpenCode's plugin take the web's answer, so that obor never types into the dialog, and
what happens around it? `make conformance TIER=live KIND=question AGENTS=claude,opencode [QUESTION_ROWS=<ids>]
[QUESTION_HOOK_LONG=<s>]` (`tests/conformance/live_qhook.go`, rows `QST-<kind>-hook<probe>`, non-gating). The harness,
throwaway herdr session, scratch dirs and terminal are the first addendum's: herdr 0.9.5; Claude Code 2.1.337 (Haiku 5.5,
permission mode default); OpenCode 2.2.0 (`--standalone`, DeepSeek V4.1 Flash).

The hook or plugin is the probe's own, in the scratch box, never obor's. It holds the question call and waits for a
file the probe writes, the stand-in for serve's reply, up to a bound. With no answer by then it gives up. While it waits,
the probe reads the pane once a second: herdr's status, whether a dialog shows (obor's reader `agents.QuestionOnScreen`),
and screens at 2 s, 10 s and just before the answer. The hook marks how it ended: answered, gave up, or killed (a
signal). Captures are in `tests/conformance/testdata/question/`: `<kind>-<probe>-wait-<s>.txt` (the screen while
waiting), `-hook-out-0.json` (the hook's JSON), `-transcript.jsonl` (Claude's transcript lines of the call),
`-execute-after.jsonl` and `-events.jsonl` (OpenCode's result and form events).

### Claude: the answer by `updatedInput` works

The hook is `PreToolUse`, matcher `AskUserQuestion`, from `--settings`. It answers with the call's own input plus
`answers`:

```json
{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "allow",
  "updatedInput": {"questions": [/* the call's own */],
    "answers": {"Which colour do you prefer?": "Green", "Which fruits do you like?": "Apple, Cherry",
      "Which pet would you like?": "Turtle"}}}}
```

| Probe | Result | Capture |
|---|---|---|
| P1 `hookwait`: three questions (a single choice, a multi-select as `"Apple, Cherry"`, a free text `"Turtle"`), answered at 20 s | **No dialog at any time.** While the hook waits, the terminal shows the turn's spinner with **`(running PreToolUse hook · 12s · …)`**, the prompt box below it (live), and `esc to interrupt`. herdr reads **`working`** for 0-22 s with no note, then `idle`. The model reads the tool_result `The user answered: "Which colour do you prefer?"="Green", "Which fruits do you like?"="Apple, Cherry", "Which pet would you like?"="Turtle". Read the answers carefully — …`. The screen shows "Answered Claude's questions". The transcript's `toolUseResult` is `{questions, answers}`, and its `permissionDecision` is `{decision: "accept", source: "hook"}`. Reply GREEN-APPLE+CHERRY-TURTLE. | `claude-hookwait-*` |
| P2 `hookgiveup`: exits 0 with no output at 20 s | the dialog shows at 21 s **as without the hook** (`❯ 1. Red` … `4. Type something.`, `5. Chat about this`), herdr reads `blocked`; `2` answers it (GREEN). The transcript's `permissionDecision.source` is `user_temporary`. | `claude-hookgiveup-*` |
| P3 `hookjoined`, `hookarray`: two questions, the multi-select as `"Apple, Cherry"` and as `["Apple", "Cherry"]` | both answer (GREEN-APPLE+CHERRY). The transcript stores the list as `"Apple, Cherry"`. | `claude-hookjoined-*`, `claude-hookarray-*` |
| P3 `hookfree`: a free text alone (`"Purple"`, no such option) | answers (PURPLE) | `claude-hookfree-*` |
| P4 `hookesc`: Escape at 5 s | **the hook is signalled at 5 s and the turn ends at 6 s**: the screen reads "Declined to answer Claude's questions". The model reads an error tool_result: `The user doesn't want to proceed with this tool use. The tool use was rejected …`. The answer written at 20 s goes nowhere. | `claude-hookesc-*` |
| P4 `hooktype`: a message typed with Enter at 5 s | **queued**: `Queued · ctrl+enter to send now`, prompt box `Press up to edit queued messages`. The hook keeps waiting, and its answer at 20 s lands (tool_result `…="Green"`). The queued message goes to the model with the tool result, and the model answered only the message (ZEBRA1), not the question's reply mark. | `claude-hooktype-*` |
| P5 `hooklong`: timeout 900, answered at 300 s | answers (GREEN); herdr `working` for 0-301 s | `claude-hooklong-*` |
| P5 `hooktimeout`, `hooktimeout25`, `hooktimeout5`: the hook's own bound above its timeout (15 s answered at 55 s and at 25 s; 5 s at 45 s) | **killed at its timeout to the second** (15 s, 15 s, 5 s). The dialog then shows as on a give-up, and `2` answers it. | `claude-hooktimeout*-*` |

The tool_result has two wordings. When every answer is an option's label, it reads `Your questions have been answered:
"<q>"="<a>", …. You can now continue with these answers in mind.` This is the same text as a person's answer in the
dialog (P2). When an answer is a free text, it reads `The user answered: … Read the answers carefully — they may request
clarification, changes, or that you not proceed — and follow what they actually say.`

The timeout in the settings is a hard bound, and a killed hook counts as no opinion. The longest wait run is 300 s, under
a timeout of 900 (the settings take a value above the documented 600 s default). Longer waits were not run.

### OpenCode: the answer by the plugin works; giving up does not

The plugin's `ctx.tool.transform(e => e.update("question", t => …))` keeps the tool's own `execute` as `own` and sets a
new `t.execute(input, c)`. That function returns `{output: {answers}, content, metadata: {answers}}` (content: the tool's
own wording, `User has answered your questions: …`), or `own(input, c)` when it gives up.

| Probe | Result | Capture |
|---|---|---|
| P6 `hookwait`: answered at 20 s with `[["Green"], ["Apple", "Cherry", "Kiwi"]]` (Kiwi: an own text) | **No form at any time.** The tool row reads `→ Asked 2 questions`, with nothing under it and the working bar `⬝⬝⬝⬝■■■■ esc interrupt`. herdr reads **`working`** for 0-21 s, then `done`. `execute.after`: `status: "completed"`, `result: {output: {answers}, content: [{type: "text", text: "User has answered your questions: …"}], metadata}`. Reply GREEN-APPLE+CHERRY+KIWI. | `opencode-hookwait-*` |
| P7 `hookgiveup` (after 20 s), `hookgiveup0` (at once): `own(input, c)` | **the TUI draws no form.** The tool row stays `→ Asked 1 question` with nothing under it, yet herdr reads `blocked`, and the server made the form: its `form.created` has the session, message and call ids a normal form has. The digit `2` changes nothing, Escape does not dismiss it, and the pane stays `blocked`: the next prompt was refused ("typing would answer its dialog"). `execute.after` never fires. | `opencode-hookgiveup-*`, `opencode-hookgiveup0-*` |

One difference was found between the two forms. A normal form's `form.created` event carries `location: {directory}`
(`opencode-textone-events.jsonl`), and the one made through `own` carries none (`location: null`,
`opencode-hookgiveup0-events.jsonl`). OpenCode's TUI routes form events by location. The likely cause: the tool's own
`execute`, called through the plugin's promise wrapper, runs without the instance's location. The delay plays no part:
a give-up at 0 s behaves the same.

So a plugin that replaces the question's `execute` must answer every call itself, from the web or otherwise. It cannot
hand the question back to the TUI's form.

### The table

| Kind | Answer by hook/plugin | What the terminal shows while it waits | Status obor reads meanwhile | When the hook gives up |
|---|---|---|---|---|
| **claude** | **works**: `allow` + `updatedInput` = the call's input + `answers` (question text → label; a multi-select `", "`-joined or a list; a free text as the value; 1 to 3 questions in one) | no dialog: the spinner `running PreToolUse hook · <n>s`, the prompt box live. Typed text is queued; Escape rejects the call and ends the turn. | `working` (herdr), no note; `blocked` only once a dialog shows | exit 0 with no output, or killed at its `timeout`: **the dialog shows as today and takes keys** |
| **opencode** | **works**: `ctx.tool.transform` replacing `execute`, returning `{output: {answers}, content}` | no form: `→ Asked <n> questions` with the working bar | `working`, then `done` | **does not work**: the tool's own `execute` called from the plugin makes a form the TUI never draws; the pane stays `blocked`, and keys and Escape do nothing |

### What this means for the design

- **Claude.** The hook's own bound must stay below its `timeout`, set explicitly in `hooks.json`; either end gives the
  dialog back. While the hook waits the pane reads `working`, so serve knows a question is pending only from the hook's
  post, never from the status. Escape in the terminal rejects the call and signals the hook: the hook's end (a signal,
  not an answer) is serve's cue to withdraw the question from the web.
- **OpenCode.** The answer path works only if the plugin never gives up: the web would have to be the question's only
  answer path for that start, or the plugin must not take over `execute`.

### Still open

- Claude: `PostToolUse` on `AskUserQuestion` (who answered); `ctrl+enter` on a queued message while the hook waits;
  waits past 300 s.
- OpenCode: a give-up path that keeps the TUI's form: a different call of the tool's own `execute` that keeps the
  location, or a decision taken before the call. A cancel or reply of a form from the plugin (the context has no form
  client).

## Addendum 2026-12-07: the keys face's actions (R4's live rows)

These are the `*` rows of `docs/research/answer-rebuild-advice.md` R4: the keys the keys face sends for its actions
that no probe had checked before. They use the key walks' harness (`tests/conformance/question.go`, the action rows)
with Claude 2.1.337, OpenCode 2.2.0 and agy 1.5.25, on herdr 0.9.5, hc 0.1.23 and Rex 1.0.1. Each walk is built so that
a key that does nothing changes the answer the reply names. Each step that is an action is checked against the rule
before it is sent (`agents.QuestionRead` offers the action on the screen's read, `agents.ActionKey` names the step's
key); a disagreement fails the row. Captures: `<kind>-<probe>[-<terminal>]-<n>-<step>.txt`.

| Row | Walk | Asks | herdr | hc | Rex |
|---|---|---|---|---|---|
| `QST-claude-upfree` | Down ×3 onto `Type something.`, Up, `2` | Up lifts the cursor off the free row, then the digit chooses | PASS | PASS | PASS |
| `QST-claude-rightleft` | Right, `1`, Left, `2`, `3`, Tab, Enter | Right moves a single choice on unanswered; Left goes back and keeps the ticks | PASS | PASS | PASS |
| `QST-opencode-tableft` | Tab, `1`, Left, `2`, `3`, Tab, Enter | Tab moves a single choice on; Left goes back and keeps the ticks | PASS | PASS | PASS |
| `QST-agy-left` | `1`, Left, `2`, `1`, `3`, Enter | Left goes back to a question answered by its digit | PASS | PASS | PASS (third run) |

- **Claude.** With the cursor on `Type something.` the hint reads `Enter to select · ↑/↓ to navigate · ctrl+g to edit
  in Vim · Esc to cancel`; Up moves the cursor to row 3 and the hint loses `ctrl+g`; `2` then answers (GREEN). Right
  from the colour shows the fruits with the colour unanswered (`☐ Colour`); Left returns to the colour, still `☐`, and
  the fruits keep Apple's tick.
- **OpenCode.** Tab from an unanswered single choice shows the fruits; Left returns to the colour; the ticks stay.
- **agy.** Left from question 2 returns to question 1 with the earlier choice marked: **`> 1. ✓ Red`**. Its digit
  chooses again and moves on (GREEN). The reader reads that mark as the row ticked, its label `Red`
  (`agy-left-2-left`). So agy's question 1 after Back is not its start, as Claude's is not once answered.
- **The harness on Rex.** agy draws its `esc to cancel` bar before its dialog, and the opener took the bar for the
  dialog: the first key went out before agy drew it and was lost. The first Rex run passed by chance (Left on
  question 1 did nothing; `2` then chose Green); the rule check failed the second run at that step. An action row now
  waits until the kind's reader reads a question before its first step, and the third run passed with every step
  checked. herdr was run again with the rule check (4 of 4); the hc rows and the first Rex rows of Claude and OpenCode
  ran before the check, and their captures replay against the rule with no disagreement.

What the rule takes from this (`internal/agents/questionactions.go`, the kinds' facts `next` and `back`):

| Action | Claude | OpenCode | agy |
|---|---|---|---|
| `choose` | the digit; Up first with the cursor on the free row | the digit | the digit |
| `next` | Right (`next: right`); a multi-select Down to `Submit` (`Next` before the last question), Enter | Tab (`next: tab`), a multi-select too | Right (`next: right`); not on the last question |
| `back` | Left (`back: left`) | Left | Left |

`back` is offered past the first question and on the last step. Left from the last step (Claude's review, OpenCode's
Submit page) was not probed; the tab rows' arrows say it is a step key there too.

## Addendum 2026-12-07: the action walks (`QST-<kind>-act`)

One walk per kind by the keys face's actions as serve's engine runs them (`actWalk` in
`tests/conformance/live_question.go`): each action from the read as it is, offered by `agents.QuestionRead`, each key
named by `agents.ActionKey` on the read the last key left, a key taken by `agents.ActionTook`, the action ended by
`agents.ActionEnd` or the dialog closing. The walk on the two-question call: **next** past the colour unanswered,
**choose 1** and **choose 3** on the fruits, **back** to the colour, **text** Purple as its own answer (which moves on to
the fruits), **submit** from the last question; the reply must say PURPLE-APPLE+CHERRY. Same versions as above.
Captures: `<kind>-act[-<terminal>]-<n>-<action>-<key>.txt`.

| Row | herdr | hc | Rex |
|---|---|---|---|
| `QST-claude-act` | PASS | PASS | PASS |
| `QST-opencode-act` | PASS | PASS | PASS |
| `QST-agy-act` | PASS | PASS | PASS |

The keys each action took, the same on the three terminals but where a terminal types text only with Enter (hc):

| Action | Claude | OpenCode | agy |
|---|---|---|---|
| next (colour, unanswered) | Right | Tab | Right |
| choose 1, choose 3 (fruits) | the digit, the tick | the digit, the tick | the digit, the tick |
| back (fruits) | Left | Left | Left |
| text Purple (colour) | the text with Enter | `4`, the text, Enter (hc: the text with Enter) | `4`, the text, Enter (hc: the text with Enter) |
| submit (fruits) | Down ×4 to `Submit`, Enter, Enter at the review | Tab to the Submit page, Enter | Enter (Submit All) |

- agy takes Right on an unanswered single choice (its `→ Next`), and keeps the fruits' ticks across Back and the
  colour's own answer.
- Each key took within one poll (150 ms on herdr and hc, about 230 ms on Rex): serve's 2 s wait per key is ample.

### A digit-first own text, and agy's multi-select asked first

Two facts the rule walks checked, as action walks (same harness, Claude Haiku 5.5, OpenCode 2.2.0, agy 1.5.25 on
Gemini 4 Neon low). `actdigit` (Claude, OpenCode): **text** 2Tone as the colour's own answer, **choose 1**, **choose 3**,
**submit**; the reply must say 2TONE-APPLE+CHERRY. `actfirst` (agy, the fruits asked first): **choose 1**, **choose 3**,
**next** out of the multi-select, **text** 2Tone as the last single choice's own answer; the same reply.

| Row | herdr | hc | Rex |
|---|---|---|---|
| `QST-claude-actdigit` | PASS | PASS | PASS |
| `QST-opencode-actdigit` | PASS | PASS | PASS |
| `QST-agy-actfirst` | PASS | PASS | PASS |

| Action | Claude | OpenCode | agy |
|---|---|---|---|
| text 2Tone | the text with Enter: lands whole | `4`, the text, Enter: lands whole | `4`, the text, Enter (hc: the text with Enter): lands whole and submits the dialog |
| next (fruits first) | | | Right; the ticks kept |
| submit (fruits) | Down ×4 to `Submit`, Enter, Enter at the review | Tab to the Submit page, Enter | |

- Each key took within one poll (150 ms on herdr and hc, 280-550 ms on Rex).
- The terminal's dialog showed the right answers in every run. Some runs were repeated for the model, not the walk:
  Claude's and OpenCode's model (its first prompt on a fresh hc pane) sometimes did not open the dialog (WARN), agy's
  once replied with the colour alone, and two replies put a line break or a comma after the mark (`Q1A` / `PURPLE…`,
  `Q1A,2TONE…`), which the reply reader now takes.

### Claude's multi-select before the last question

Claude 2.1.337 on herdr 0.9.5, the fruits asked first (`actnext`): **choose 1**, **choose 3**, **next**, **choose 2**
(Green: on to the review), **submit**; the reply must say GREEN-APPLE+CHERRY. A multi-select that is not the last
question draws the row that leaves it as `Next` where the last one draws `Submit` (`❯    Next`,
`claude-actnext-6-next-down.txt`); the reader reads the cursor there as on `Submit` (`at_submit`).

| Row | herdr |
|---|---|
| `QST-claude-actnext` | PASS |

- next: Down ×4 to `Next`, Enter: the colour shows, the fruits' tab `☒`. Each key took within one poll (150-260 ms).
