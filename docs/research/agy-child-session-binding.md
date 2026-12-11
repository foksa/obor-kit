# agy child-session binding: can obor tell a subagent's hooks from its parent's?

Question (RV-383 #1, `docs/reviews/RV-383.md`; `docs/research/agy-probes.md:871`): can obor reliably tell an agy
subagent's (`invoke_subagent` child's) hook events from its parent role agent's, so `internal/guard/session.go:113`,
`:249` and `:312` stop recording the child as the agent's new session and deleting the agent's inbox?

## Version and payload change since agy-probes.md

`agy-probes.md:871` and P13 ran agy 1.5.14/1.5.17 (its note at line 12 names 1.5.14; P13's key list is from 1.5.17): every
PreToolUse had the keys `artifactDirectoryPath, conversationId, cwd, hookEventName, lastUserInput, modelName, stepIdx,
toolCall, transcriptPath, workspacePaths`. On **1.5.29** the same events also have **`rootConversationId`**, and
PostToolUse has `error` and `result`; no key was removed. Nothing else in the payload changed that I saw. agy's changelog
dates the addition to 1.5.22 (hooks "omitting `rootConversationId`") and 1.5.29's own notes have no hook payload change.

## Answer

**Yes. agy 1.5.29 puts `rootConversationId` in every hook payload, and `ANTIGRAVITY_ROOT_CONVERSATION_ID` in the
environment of every command the agent runs.** A root conversation's value is its own id. A child's value is the id of
the root it hangs under, and it stays the original root's id at nesting depth 2. So
`rootConversationId != conversationId` means "a child", for all five hook events obor maps.

- It was present in all 130 hook events of the live runs below (SessionStart, PreInvocation, Stop, PreToolUse,
  PostToolUse; root, child and grandchild), and never differed from the rule above.
- The earlier probe's "no parent field" (`agy-probes.md:871`, agy 1.5.14/1.5.17) is true of that version and no longer
  of the CLI obor runs. agy's own changelog (`agy changelog`, 1.5.22) says: "Fixed custom `hooks.json` command hooks
  omitting `rootConversationId` (including inside subagents) and `PostToolUse result` fields from their JSON input
  payloads." `docs/research/question-hooks.md:286` already lists the field in an agy 1.5.25 payload; obor's code does not
  read it (`kinds/agy/kind/hook.go:134` `agyEvent` has no such field).
- **Weak points:** the field is missing from agy's own hook documentation (the embedded `hooks.md` "Common Input
  Fields" list has no `rootConversationId`), so it is relied on by changelog and observation only; nothing was probed
  below 1.5.25; and the command-environment variable was seen on 1.5.29 only. Both want a fail-closed use (below).

Nothing else tried is both reliable and available at SessionStart. The database parent field is empty at a child's
SessionStart and for workflow children; the process tree, the hook environment and the paths carry no binding; the
"SessionStart that obor did not just start" rule is wrong for `/clear`.

Recommendation and estimate: last two sections.

## What ran

- Date 2026-12-11, macOS, **agy 1.5.29** (the installed one; the brief said 1.5.28: the 1.5.29 changelog has no hook,
  subagent or conversation-id change but a `PreInvocation` terminate fix). Model: the session ran Gemini 4 Neon (High)
  (the `--model` flag was not applied; the payload's `modelName` is `gemini-4-neon-high`, P15's known notice).
- A scratch project in the researcher's scratchpad (`…/scratchpad/kit/proj`, not a git repo, not an obor project: no
  `.obor/config.json`, so obor's hooks do nothing there) with a workspace `.agents/hooks.json`, one named hook with a
  handler for SessionStart, PreInvocation, Stop and a `*` PreToolUse and PostToolUse group. Each handler ran
  `hook.py` (below): it saved stdin, the whole environment, the process chain (`ps` of the hook up to pid 1), and read
  agy's own state at that instant: `conversation_summaries` and `conversation_parents` rows of the event's conversation
  (`sqlite3` read-only), whether the transcript file existed and its first line, whether `conversations/<id>.db` existed.
  PreToolUse answered `{"decision": "ask"}`, the rest `{}`.
- agy ran interactively in a pseudo-terminal that a script drove (`env` reduced to `HOME`, `PATH`, `TERM`, `LANG`: no
  `OBOR_*` variable, no herdr), `--settings` naming only the scratch dir (`trustedWorkspaces`, `toolPermission:
  always-proceed`). Never `-p`, `--print`, `--prompt`, `acp`; never an obor lane or role.
- Footprint: `~/.gemini/antigravity-cli/settings.json` untouched (mtime 02:08 before and after). agy's own run-time data
  grew (about 10 conversations under `brain/`, `conversations/`, `conversation_summaries.db`, `cli.log`). No agy of mine
  was left running; the ten other agy processes on the machine were not touched.
- Eight runs (7: `schedule`; 8: `/swarm` with two tasks; the first six: (1) one subagent; (2) a subagent that invoked a subagent, with `env` and `get-conversation-metadata` of
  each; (3) `agy agentapi new-conversation` from a command, and a `run_workflow` script calling `agent()`; (4) `/clear`
  and `/compact`; (5) `--conversation` resume of a root and of a child; (6) a child's command environment: address,
  token and a `send-message` to the root).

## The candidates

Hook coverage key: SS SessionStart, PI PreInvocation, ST Stop, TU PreToolUse/PostToolUse.

### 1. `rootConversationId` in the hook payload: reliable, covers SS PI ST TU

Evidence. Run 1 (every event of both conversations; ids shortened):

```
SessionStart  dc2578 root dc2578      parent
PreInvocation dc2578 root dc2578
PreToolUse    dc2578 root dc2578   invoke_subagent
PostToolUse   dc2578 root dc2578   invoke_subagent
SessionStart  6cf89d root dc2578      child  (9 ms after the parent's PostToolUse)
PreInvocation 6cf89d root dc2578      child
PreToolUse    6cf89d root dc2578   run_command
…                                     Stop 6cf89d root dc2578
```

Run 2: a grandchild (`cc5a11`, `nesting_depth` 2 in the database) had `rootConversationId` `7deb52`, the root, not its
parent `19fd1c`. The root-to-leaf rule needs no tree walk. Run 3: a `run_workflow` `agent()` child (`2123e3`) had the
workflow's root. Run 4: after `/clear` the new conversation (`db7a17`) has `rootConversationId` equal to its own id; a
child resumed on its own (run 5, `--conversation 19fd1c…`) still shows the old root in PreInvocation and Stop.

A SessionStart payload, whole (the child's, run 1):

```json
{"artifactDirectoryPath":".../brain/6cf89d52-…","conversationId":"6cf89d52-2aba-47ff-89db-f46459d271ae",
 "cwd":".../kit/proj","hookEventName":"SessionStart","lastUserInput":"","modelName":"gemini-4-neon-high",
 "rootConversationId":"dc257883-ecd5-44a2-8511-4daf34c29cf6","transcriptPath":".../brain/6cf89d52-…/.system_generated/logs/transcript_full.jsonl",
 "workspacePaths":[".../kit/proj"]}
```

Reliability: high on 1.5.29 (130 of 130 events). Risks: undocumented in agy's hook reference; a CLI that omits it (before
1.5.22 per the changelog; not probed) looks like a root to any rule of "differs from `conversationId`". So the rule
for the field's absence has to be fail-closed (see the recommendation).

### 2. `ANTIGRAVITY_ROOT_CONVERSATION_ID` in a command's environment: reliable, covers the `obor` commands the agent runs

Evidence. The environment of `run_command` (agy's variables, token redacted):

```
parent: ANTIGRAVITY_CONVERSATION_ID=7deb528e…  ANTIGRAVITY_ROOT_CONVERSATION_ID=7deb528e…
child:  ANTIGRAVITY_CONVERSATION_ID=19fd1cf8…  ANTIGRAVITY_ROOT_CONVERSATION_ID=7deb528e…
```

plus `ANTIGRAVITY_AGENT=1`, `ANTIGRAVITY_TRAJECTORY_ID` (per conversation, no parent), `ANTIGRAVITY_LS_ADDRESS`,
`ANTIGRAVITY_CSRF_TOKEN`, `ANTIGRAVITY_LS_VERSION=cli-1.5.29`, `ANTIGRAVITY_SOURCE_METADATA` (the tool call that ran the
command, with its own `conversationId`), `ANTIGRAVITY_AGENTAPI_EXE`, `ANTIGRAVITY_APP_DATA_DIR`,
`ANTIGRAVITY_PROJECT_ID`. A child's `LS_ADDRESS` and `CSRF_TOKEN` equal the root's (run 6: the same 12 hex of
`shasum` of both, in the root and in its subagent). A child's `agy agentapi send-message $ANTIGRAVITY_ROOT_CONVERSATION_ID
PING-FROM-CHILD` answered `{"response": {"sendMessage": {"recipientId": "<root id>", …}}}` and the root fired a
PreInvocation after it.

This is the path `CommandRecord` (`internal/guard/session.go:312`) reads: `VarConversation`
(`kinds/agy/kind/deliver.go:34`) is `ANTIGRAVITY_CONVERSATION_ID`, so a child's `obor` command writes the child's
conversation into the agent's inbox record (RV-383's third consequence), and `deliver` sends to it
(`deliver.go:98`). **The hook process's environment does not have the variable:** every one of the 130 hook
environments of the six runs had `ANTIGRAVITY_CONVERSATION_ID` and no other `ANTIGRAVITY_*` variable. So this
candidate covers commands, not hooks; candidate 1 covers hooks.

Reliability: high on 1.5.29; not probed on any other version.

### 3. agy's own database: `parent_conversation_id`, `nesting_depth`: not reliable, not at SessionStart

`~/.gemini/antigravity-cli/conversation_summaries.db` has columns `parent_conversation_id`, `nesting_depth`, `source`,
`agent_name`, `group_id`, and a table `conversation_parents` (empty in this database); the binary has the queries
(`SELECT … parent_conversation_id FROM conversation_summaries`). Read from the hook at the instant of each event:

| Conversation | Row at its SessionStart | Row at its next hook |
|---|---|---|
| root | none (`[]`) | `parent ''`, depth 0 |
| `invoke_subagent` child | **none** (both runs) | `parent <root>`, depth 1, `agent_name: self`, from its PreInvocation, 90 ms later |
| grandchild | none | `parent <child>`, depth 2 |
| `run_workflow` `agent()` child | none | **`parent ''`, depth 0**, `agent_name: self` |
| `agentapi new-conversation` | no hook fired | `parent ''`, depth 0 |

So at SessionStart (the hook that deletes the inbox) a database lookup finds nothing, and for a workflow child it never
finds a parent. It also reads an agy-internal file that obor does not own. The two old rows in the database (Nov 2,
`agent_name: research`, `nesting_depth` 1) show the column exists for earlier subagents too. Reject.

### 4. Hook process: parent pid, process tree, environment: no binding

- `ppid` of every hook, root's and child's, is the one agy pid (run 1: 35325 for all 17 events); the chain above it is
  the pty driver. A subagent is a conversation in the same CLI process (as `agy-probes.md:871` said).
- The hook environment of a child equals the root's except `ANTIGRAVITY_CONVERSATION_ID` (diff of the two SessionStart
  environments, ids normalized: empty). `PWD` is the `.agents` dir for both. There is no `OBOR_*` difference to find: the
  child inherits what the agy process had, so a role's `OBOR_ROLE`, `OBOR_LANE` and `OBOR_PANE` are the same in both.
- `cwd`, `workspacePaths` are the same for both. `modelName` differed in some runs (the child picks its model), not a
  binding.

Reliability: none, and not available from the hook anyway.

### 5. Transcript and artifact paths: partial, not at SessionStart

`transcriptPath` and `artifactDirectoryPath` are per conversation (`brain/<id>/…`) and name no parent. The child's
transcript's first step is a system message `sender=<parent id>` for an `invoke_subagent` child (run 1; also the two
Nov 2 children), but the file **does not exist yet** at the child's SessionStart (`transcript_exists=False` for it in
both runs; the parent's did). A workflow child's and an `agentapi` conversation's first step is a plain user input with
no sender. Reject.

### 6. agy settings, flags, other commands

- `agy --help` has no flag about subagent hooks or hook scope; the binary's strings show no setting that disables hooks
  for subagents or marks them (grep over the strings, not an exhaustive reading of the source: the only setting-like
  names found are the tool config types such as `InvokeSubagentToolConfig`).
- `agy agentapi get-conversation-metadata <id>` returns `conversationMetadata.metadata.parentConversationId` and
  `rootConversationId` (run 3, for a root: `parentConversationId ""`, root its own id), plus `subagentSpec` and
  `sourceMetadata` fields. It needs the language server's address and token, which only the agent's commands have (P7:
  not the hooks, not an MCP server), so it can add nothing the command's environment (candidate 2) does not give.
- `PreToolUse` can rewrite the call's arguments (`overwrite`) and `SessionStart` can inject a system message
  (`injectSteps`): neither tells the hook who it is running for; not a binding.

### 7. obor's own rule: a SessionStart that obor did not just start or restart is a child: wrong

What each agy event does, from the runs:

| Event | SessionStart? | Rule says | Right? |
|---|---|---|---|
| first prompt after obor started agy | yes, **at the first prompt**, not at the start (P2, P3) | agent's | the "just started" window has no end: it opens at the process start and the first prompt can come a minute or a day later |
| `/clear` (run 4) | **yes**: a new conversation, `rootConversationId` its own id, same payload shape as a child's | child | **wrong**: the agent's new session is dropped; `obor restart` would resume the pre-clear conversation |
| `--conversation` resume (run 5) | no | n/a | no break |
| `/compact` (run 4) | **no**, same id and root before and after (PreInvocation/Stop continue) | n/a | no break |
| `agy agentapi new-conversation` from a command | **no hook fired at all** | n/a | no break (but see below) |
| `invoke_subagent`, `run_workflow` `agent()` | yes, 9 to 20 ms after the parent's PostToolUse / PreToolUse of the call | child | right |

It would need obor to know when it started or restarted each agy lane, to hold a window open until the first prompt,
and to break on every user `/clear`. It also gives no answer for the child's PreInvocation and Stop, which fire for
the rest of the child's life, so each of them would need a separate rule. Reject: candidate 1 answers it by value, per event.

## Other ways a conversation starts (what the field says)

| Starter | Hooks fire? | `rootConversationId` | Notes |
|---|---|---|---|
| `invoke_subagent` | yes, all five | the parent's root; depth 2 the same | run 1, 2 |
| `run_workflow` script `agent()` | yes, all five (as `agy-probes.md` P13) | the workflow's root | run 3; database `parent` empty |
| `agy agentapi new-conversation` (from `run_command`) | **no hook of it fired**: the conversation ran its `run_command` and wrote its file, and no SessionStart, PreInvocation, PreToolUse or Stop of it reached the workspace hook (0 of 120 logged files name it) | its command environment has the **creator's** root | run 3. Adjacent: its tool calls are unguarded by obor |
| `/clear` | SessionStart at the next prompt | its own id (a new root) | run 4 |
| `/compact`, auto-compaction | no new conversation | unchanged | run 4 (`/compact` only; automatic compaction not triggered) |
| resume `--conversation` | no SessionStart | the conversation's stored root | run 5 |
| `schedule` timer (run 7: one-time, 20 s) | yes, but **no new conversation**: PreToolUse and PostToolUse of `schedule`, then 20 s later the same conversation's PreInvocation and `run_command` | its own (the root; the conversation is the same) | the timer's turn carries the stale original `lastUserInput`; no SessionStart |
| `/swarm` workers (run 8: coordinator + 3 workers) | yes, all five, for the coordinator and each worker | **the coordinator's root for all three** (`776e42`) | each worker fires its own SessionStart (`d5edc8`, `3a1e2d`, `45ffd1`); new tools `post_message`, `read_board`, `swarm_wait` fired PreToolUse (not in obor's table: they reach the guard as unguarded) |
| `--remote-agent` | not probed | not probed | unchecked |

## Flags beyond the question (adjacent, not expanded)

1. **`agy agentapi new-conversation` is an unguarded agent.** A role agent can start a conversation whose hooks never
   fire (run 3: it ran a command and wrote a file). `agentapi` is `ANTIGRAVITY_AGENTAPI_EXE agentapi …`; obor's guard
   sees only the command line that started it (`agy agentapi new-conversation …`, a `run_command`). Same class as the
   `run_workflow` escape (P13), and one deny rule on that command shape closes the visible half. Not investigated further.
2. The conversation `agentapi send-message` creates a turn in the **root** for a child's `send_message`, and a
   subagent's `send_message` to the parent starts a parent turn (P13): that parent turn is a PreInvocation with
   `invocationNum` 0 and the original `lastUserInput` (run 6), so obor's `user-prompt-submit` sees a "prompt" that
   no person typed. Existing behaviour, not caused by the binding.
3. The user can resume a child as the CLI's main conversation (`agy --conversation <child>`, run 5). Its hooks
   then carry `root != id` for a whole CLI session. Under a "child is ignored" rule such a session is invisible to obor
   (no turn, no inbox). Only by hand: obor's `restart` resumes a recorded session id, and a child is never recorded.

## Recommendation

Use the two fields; nothing else.

**Transport (`kinds/agy/kind/hook.go`).** Read `rootConversationId` into `agyEvent`. `child := root != "" && root != conversationId`.

- A child's SessionStart, PreInvocation and Stop (the lifecycle events) are answered no opinion without running `obor hook`:
  the contract already says "a transport that can see child sessions … a child never runs `session-start`, is never
  recorded and never gets an inbox" (`docs/agents/kind-protocol.md:337`). That removes RV-383's session, inbox, turn and
  failure attribution findings at their one entry (`session.go:113`, `:249`, stop/prompt hooks).
- A child's PreToolUse (and PostToolUse) still go to the guard, as the agent's tools, with `session_id` set to the root
  id: the guard's session-keyed records (`guard.go:226`, background calls `stop.go:145`) then belong to the agent's session.
  This keeps the owner's "child's tool calls are guarded as its parent's" acceptance.
- `invoke_subagent` becomes a guarded or passed tool **only when its own PreToolUse event carries a `rootConversationId`**
  (it does on 1.5.29: the invoke_subagent PreToolUse had it). An event without the field keeps today's deny with its
  reason. That is the fail-closed answer for an agy that omits the field (the call is where the child is created, so
  the parent's event is the right place to check). A child event that lacks the field when the parent's had it was never seen.
- Keep `run_workflow` and `swarm` denied: their scripts run with no hook (P13); the `agent()` children it makes are
  covered by the same rule, but the script is not.

**Commands (`kinds/agy/kind/deliver.go`).** Make `VarConversation` `ANTIGRAVITY_ROOT_CONVERSATION_ID`. Every command's
record then names the root conversation: a root's command writes what it wrote before (root equals its id); a child's
`obor` command writes the same record, with the same address and token (run 6), so it refreshes it instead of
redirecting it, and `send-message` goes to the root (run 6). `CommandRecord` and the guard stay as they are. An agy
whose commands lack the variable gets no record at all (`InboxRecord` returns nil for an empty variable, `plugin.go:671`):
the lead's lines use the hooks' fallback, as before a command had recorded one. The manifest's `inbox_record` list and
`docs/agents/kind-protocol.md:284`'s agy example change with the constant.

**Gate.** Add the field to the live agy tier (`tests/conformance/live_agy.go`, where `HasRow` WARNs on a new tool): a
WARN when a hook payload or a command environment lacks the root id, so an agy update that drops it shows before
anyone relies on it. Update `subagentDenied` (`hook.go:108`, its text says the switch "does not apply on agy yet") and the test that asserts
`subagentDenied`.

**Estimate.** About 40 to 60 production lines (hook.go: the field, the predicate, three early returns, the session id
substitution, the `invoke_subagent` gate, the reason text; deliver.go: one constant and its comment) and 100 to 150 test
lines (a table of agy events: root and child for each of the five hooks; an `invoke_subagent` with and without the
field; a child's PreToolUse session id; `deliver` and `InboxRecord` with the root variable), plus the live-tier check
and two doc lines. No guard change, no store change, no new dependency. Under RV-383's 100 to 250 lines. One
task; the live check needs agy 1.5.29 or later on the box (the one here).

Decisions that stay the owner's: which agy version is the minimum (the field is in 1.5.22's changelog; the variable's
first version is unknown), and whether a child's tool calls stay guarded as the parent's (RV-383 records the owner's
acceptance), and whether `agentapi new-conversation` gets a deny rule (flag 1).

## Not verified, and what it would take

- agy below 1.5.25 (field and variable): `agy update` to an older build is not possible here; the changelog's 1.5.22
  line is the only source. A pinned older binary would do.
- `ANTIGRAVITY_ROOT_CONVERSATION_ID`'s first version: not in the changelog (no hit for `ANTIGRAVITY_ROOT`).
- `--remote-agent` conversations: a run with the same hooks (a cloud session; not tried).
- Automatic compaction (only `/compact` was run): a long conversation past the context limit.
- Whether a resumed root after an `obor restart` keeps `rootConversationId` equal to its id across CLI processes:
  seen for `--conversation <root>` (run 5, root `db7a17`: payload root equals id), once.
- Whether a stop-hook `continue` (the lead's block) in a child behaves like the root's: not run.

## Appendix: the probe

`hook.py` (a hooks.json handler; the scratch project's `.agents/hooks.json` named it for SessionStart, PreInvocation,
Stop, and a `*` PreToolUse/PostToolUse group), trimmed to what it recorded:

```python
raw = sys.stdin.read(); d = json.loads(raw); cid = d["conversationId"]
open(base + ".json", "w").write(raw)                                   # the payload
open(base + ".env", "w").write("".join(k + "=" + v + "\n" for k, v in sorted(os.environ.items())))
# process chain: `ps -o pid=,ppid=,lstart=,command= -p <pid>` from the hook up to pid 1
c = sqlite3.connect("file:~/.gemini/antigravity-cli/conversation_summaries.db?mode=ro", uri=True)
c.execute("select conversation_id,parent_conversation_id,nesting_depth,source,agent_name,status "
          "from conversation_summaries where conversation_id=?", (cid,))   # + conversation_parents
# transcript_exists, first transcript line, conversations/<id>.db exists
print('{"decision": "ask"}' if d["hookEventName"] == "PreToolUse" else "{}")
```

The prompts (run 2 as the longest): "Step 1: with run_command run exactly: `env | grep -E 'ANTIGRAVITY|AGY' | sed
's/TOKEN=.*/TOKEN=x/' > parent-env.txt` … Step 2: use invoke_subagent once with this task: '… run the same into
child-env.txt …, then invoke_subagent yourself once with the task: write the word GRAND into grand.txt …' Step 3: wait for
the report, then reply FINISHED." Run 3 added `agy agentapi get-conversation-metadata $ANTIGRAVITY_CONVERSATION_ID`,
`agy agentapi new-conversation '…'` and a `run_workflow` script `r = await agent("Run the shell command echo WF >
wf-ag.txt …", {"type": "string"}, role="Probe")`. Run 4 typed `/clear` and `/compact` between one-word prompts; run 5
passed `--conversation <id>` of a root and of a child; run 6 compared `shasum` of address and token in the root and in the
child and had the child send `PING-FROM-CHILD` to `$ANTIGRAVITY_ROOT_CONVERSATION_ID`.

Where it lives: the researcher's scratchpad (`…/scratchpad/kit/{bin,log*,screen*.log,proj}`; temporary, not kept).
