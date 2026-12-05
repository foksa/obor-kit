# Agent console: what to build for one complete release

Advisor (ob-fable), 2026-12-05, for the lead. Turns `docs/ui/agent-control.md` (the design, N1-N10) and the owner's
12-05 decisions into functionality, probes and tasks. Read: the design, `docs/decisions.md` 12-05, the two earlier
advices, DD-v0.51.0, `internal/web/{session,control,web}.go`, `internal/app/{ownerprompt,interrupt}.go`,
`internal/app/port`, the three adapters' key and write calls, the five kind manifests and their transcript readers,
`opencode/obor.js`, `internal/view/{load,view,detail}.go`, `web/src/client/session.ts`, `web/src/pages/Agent.svelte`,
the specs of T-1795 (merged, `5bbcc918`) and T-1796 (running on L-04). Nothing was run: every probe below is open.

## Decisions and why

1. **The release holds the whole design plus N1, N2, N3+N7, N4, N5, N8, N9 (start only), C1, C5 and the B1 guard
   row. N6 and N10 wait.** Each item kept removes a dead end the owner meets on a phone (a dialog, a stopped agent,
   a restored prompt nobody sees in Chat). N6 and N10 only polish the Screen view, which stops being the phone's view.
2. **C5 goes first.** The sidebar, the switcher, the list stream and the waits field all read agent rows; today a row
   costs the full overview (git per lane and `ps`, `internal/web/session.go:244`, `web.go:896`). One narrow reader
   (serve's answer, the config, the store's lane rows) serves all of them.
3. **N1 is one serve request, `answer`: keys from a closed set, refused unless the pane is `blocked` at that read,
   one read then all keys of the call.** A key into an idle pane types into the input box or submits a draft, so
   there is no force. Text into a dialog is the same request's `text`, typed with Enter through `PaneOps.Write`,
   which exists on all three terminals (`port/terminal.go:43-45`). A lane worker takes keys only (decision 12-05).
4. **Choice buttons press a digit, and only where the kind's dialogs take digits.** Where they do not, the panel is
   the keypad alone. No arithmetic over arrow presses: a wrong count answers the wrong choice.
5. **Chat reads the kind's transcript by a new pure kind call, in obor web, by byte offset.** `Messages(chunk)` is a
   function over whole lines, as `LastTurn` and `Context` are; the file's path is already in serve's status
   (`wire/status.go:355`). A reader that knows none of a chunk's lines makes `can.messages` false for that session
   and the page falls back to Screen. No reader ever fails a page.
6. **OpenCode's messages come from obor's own plugin or not at all in this release.** OpenCode keeps sessions in one
   SQLite database (`opencode/obor.js:67-69`); reading another tool's schema is the fragile dependency AGENTS.md
   names. The plugin already writes a per-session file; if its events carry the assistant's text (probe Q3) it
   writes messages there too. If they do not, OpenCode ships with Screen only and the owner is told.
7. **N3 and N7 are one reader and one stream with two events** (`agents`, `attention`). The page needs both on
   every route (sidebar, badge, tab title); two polls per project would bring C5 back.
8. **N2 is one row field, `waits: "owner"` with its since and why**, from three states serve already holds: an
   interrupted worker, a role agent's interrupted brief, the lead's owner-wait.
9. **C1 waits for T-1796's table, then becomes an option of one send** ("replace the input"), never a default: a
   person's draft must survive a remote prompt.
10. **N9 is Start only**: a stopped lead or role agent, its recorded session, nothing stopped (`Launch.NoStop`). Stop,
    fresh and restart stay in the shell.
11. **While blocked, the Answer panel shows the dialog's lines itself**, so answering reads the same in Chat and in
    Screen; the stream sends the screen whenever the status is blocked, whatever view is open.
12. **Two trial points on 127.0.0.1:8788**: an early look at the layout on today's API, and the gate before the tag.

Two calls for the lead (reversible): the integrator takes answer keys too (a blocked integrator stops the merge loop,
and a key is no prompt; the design's table says "any agent", its worker section says "screen only"); an answer to the
lead does not end an owner-wait (a blocked lead is in a turn).

## 1. Functionality

### Server

| Item | Exists | Missing |
|---|---|---|
| C5 narrow read | `view.LoadAgent` reads serve, config, no git (`view/load.go:96-112`), but fills no lanes; the stream and `/api/v1/agents` call the full build | a rows read with lanes from the store (`rowLanes`, `load.go:144`) and agents from serve's answer; the stream, the agents route and the feed on it; a test that it runs no git |
| N1 answer | `SendKeys` and `Write` on every adapter; keys enter, esc, ctrl+c, ctrl+u and bare digits (`port/terminal.go:12-19`); the blocked rule in front of `Prompt` only (`:122-133`); `can.answer` always false (`web/session.go:450-453`) | key names up, down, tab, space on three adapters; request `answer {agent, keys, text, call_id, source}` with `joinCall`, the web rule (`wire/web.go:30`), refusal `not_blocked`, fact `owner.answer` (keys, text length); `obor answer <agent> <key>… [--text]`; the guard's denial beside `prompt` and `interrupt` (`guard/shell.go:724`); the route; row fields `can.answer`, `dialog {digits, text}` |
| N2 waits | `folded.interrupted` per task (`app/interrupt.go:288`), the brief's interrupted mark (`:282-284`), `OwnerWait` in status (`wire/status.go:199`); T-1795's needs-you after the idle interval | none of the three is on an agent's status row: `waits`, `waits_since`, `waits_why` on `AgentRow`; `waitingOf` (`web/web.go:313`) lists only `blocked` panes |
| N3 + N7 feed | `/api/v1/agents?project=` (one project, full build); `/api/projects` (`waiting`, `needs_you`, full build per project) | `/api/v1/agents` without `project`; `/api/v1/attention` (needs-you items and waiting agents, each with its console URL); one stream, events `agents` and `attention`, narrow reads, about 2 s |
| N4 sends | facts `owner.prompt` (`app/ownerprompt.go:100`) and `interrupted` (`app/interrupt.go:114`); the text as a prompts row, kind owner, 3 days (`:106`); resume facts carry their source | `AgentDetail.Sent` (`view/detail.go:92`): time, verb, length, source, call id, reply, and the text while its row lives; the detail reads job and brief rows only (`detail.go:187, 242-244`) |
| N5 messages | per kind below; the transcript path and kind per agent in serve's status | kind call `Messages` and its protocol form; `GET /api/v1/agent/messages?before=`; stream event `message`; `can.messages`; a tool result cut to a fixed size on the server |
| N8 while working | herdr queues a prompt at a working agent (`herdr/socket.go:476-478`); nothing per kind | manifest fact, row field `while_working` (`queued`, `steers`, `unknown`) |
| C1 input after interrupt | Claude's restore is a code comment (`kinds/claude/kind/kind.go:110-111`); `Prompt(…, clear)` on every terminal; the owner prompt never clears (`ownerprompt.go:83`) | manifest fact, row field `after_interrupt`; `clear` on the owner prompt request, with the kind's own clear keys |
| N9 start | serve's `Launcher.Launch` with `NoStop` (`port/launch.go:16-21, 62-64`); `obor restart` runs in the CLI, not in serve | request and route `start` for a stopped lead or role agent; `can.start`; refused for a lane worker and the integrator (serve starts those) |
| B1 guard row | decision 12-05 | deny an agent's shell command that names obor web's address with a write route |
| N10 pane size | no adapter reads a pane's columns or rows | three new reads. **Wait.** |
| N6 screen chrome | nothing | a manifest field per kind. **Wait** (after Chat, decision 12-05). |

### Per kind

| Kind | Status, hooks | Interrupt; input after | Dialogs reported `blocked` | Transcript today | Messages needs |
|---|---|---|---|---|---|
| claude | terminal; native hooks, tells a typed prompt | one Escape; the prompt comes back, window unknown (T-1796) | permission and trust, with a note, on hc and rex (`hc-probes.md:190-195`, `rex-probes.md:172`); its question dialog unprobed | JSONL at the hook's path; obor reads usage only (`kind.go:214-229`) | user and assistant text, tool names, sidechain lines skipped |
| codex | transcript; no hooks, no inbox | one Escape; unknown | permission, no note (`rex-probes.md:173, 193-194`); trust and update dialogs report nothing on hc (`hc-probes.md:204-208`) | rollout JSONL; reads the session line, turn events, token counts (`turn.go:12-62`) | its message and tool lines, unread today |
| opencode | terminal; plugin hooks, tells a typed prompt | Escape twice (`kind.go:167`); unknown | permission, "Permission needs input" (`rex-probes.md:174`) | none: the plugin's token file (`kind.go:77-79`) | a source: the plugin sees the user's text (`obor.js:70-71`); the assistant's text in an event is unknown |
| pi | terminal; plugin hooks, tells a typed prompt | one Escape; unknown | not in any probe | session JSONL, format documented by pi; reads role, stop reason, usage (`turn.go:15-31`) | message content and tool results |
| agy | terminal; plugin hooks, cannot tell a typed prompt | one Escape; unknown | permission, auth, trust on rex (`rex-probes.md:175, 181-183`); hc unprobed | `transcript.jsonl`; reads `PLANNER_RESPONSE` token lines (`kind.go:696-711`) | every other line type, unread today; not in use here, so live rows only |

### Per terminal

| | herdr | hc | rex |
|---|---|---|---|
| Keys | `pane.send_keys`; an unmapped name passes as it is and herdr refuses one it does not know (`socket.go:496-519`) | `terminal.keys`, names without case, 31-36 ms a call (`control.go:65-83`) | `rex send-key`, Rex's binding names (`escape`) (`control.go:222-246`) |
| Text at a dialog | `pane.send_input`, with or without Enter (`socket.go:523`) | `terminal.send` with force, always with Enter (`control.go:57-62`) | paste, then Enter (`control.go:178-200`) |
| `blocked` comes from | herdr's own detection; a selection dialog can read idle (`socket.go:479-480`) | the program's own report, with kind and message | the same report |
| Typed prompt | refuses a blocked agent itself; queues at a working one | refuses a blocked one; holds up to 60 s behind a person's draft, about 5 s when no turn starts | refuses nothing: only obor's read before the paste |
| Longest prompt | 16384 bytes | 16000 | none known |
| Live rows of owner prompt and interrupt | yes (`tests/conformance/live_prompt.go:38-43`) | none | none |

### Client

The design's change list stands as written; grouped by what blocks it:

| Part | Stands on | Missing |
|---|---|---|
| Console shell: viewport grid, header, view switch, control slot with one status line, History view, routes | today's API | all of it (`Agent.svelte` is a document with a session section) |
| Writes store: per project above the page, `sessionStorage`, settle rules, bounded re-ask, the neutral resume-draft label (RV-323 accept) | today's API | `settle`, the re-ask loop, the store; a restored pending send comes back indeterminate (DD advice, C4) |
| Screen: hold while scrolled up, update count, wrap, dialog mark, stale chip; compact prompt box | today's API | all of it |
| Answer panel, `dialog.ts`, desktop keys | N1, probe Q2's screens | all of it |
| Switcher, sidebar Agents, tab title count | N3 + N7 | all of it |
| Project page rows and strip, Fleet label | N2, N3 + N7 | all of it |
| Chat view, phone default when `can.messages` | N5 | all of it |
| History "Sent", desktop rail | N4 | all of it |
| Slot states: Start, the while-working placeholder, "replace the input" | N9, N8, C1 | all of it |

## 2. Probes first

Each runs in a throwaway session and scratch dir; a row that stays becomes a live conformance row.

| # | Probe | Cost | Decides |
|---|---|---|---|
| Q1 | Key names per terminal: up, down, tab, space, 1-9 through `SendKeys` into a shell running `cat -v`, on herdr, hc, rex | no model call | the names in `port` and the three key maps; whether each terminal refuses an unknown name |
| Q2 | Dialogs per kind × terminal: at a permission prompt, a question dialog and a trust dialog, the status, the note and the screen's last 30 lines (saved as test data). Then: does a digit alone choose and confirm; do down and Enter; does Escape dismiss; does text sent with Enter reach the dialog's free-text choice. Claude on the owner's terminal first | one or two turns per pair | N1's key set; `dialog.digits` and `dialog.text` per kind; the dialogs no terminal reports (to the guide: answered in the terminal); `dialog.ts`'s table |
| Q3 | Messages per kind. Claude, Codex, pi: from sessions already on this machine, the line shapes for user text, assistant text, tool call, tool result, subagent lines; when a line is written inside a turn; bytes per turn. agy: one live run. OpenCode: a logging plugin on its event stream with no type filter: is the assistant's text in an event | no model call for three kinds | N5 per kind; OpenCode's source or its absence; whether Chat can be the phone's default on each kind |
| Q4 | Prompt while working per kind × terminal: a marker prompt through serve's path while a sleep turn runs: taken after the turn, inside it, lost or refused; how long the send takes | one turn per pair | N8's values; whether the box stays live while working; the pending line's wording on hc |
| Q5 | T-1796 (running): the input line after an interrupt, per kind, two timings | running | C1: which kinds offer "replace the input", and with which keys |
| Q6 | Start from serve: `Launch{Agent, NoStop}` of a stopped role agent and of a stopped lead, from serve's launcher: is a pane placed, is the recorded session resumed, what `obor lead` does that this does not | code reading and one run | N9's scope: role agents only, or the lead too |
| Q7 | The phone: `100dvh` and `visualViewport` with the keyboard open, `sessionStorage` after a tab discard, on the owner's phone through an SSH tunnel | the owner, at trial 1 | the shell's viewport code; no agent can run it (Chrome stops at 500 px) |

The earlier advice's P6 (Tailscale Serve) stays open and belongs to task I; this release says "SSH tunnel only".

## 3. Tasks

One goal each. "Hard" marks where a second strike is likely.

### Server

| # | Goal | Files | After | Hard |
|---|---|---|---|---|
| S1 | Agent rows from a narrow read; the stream and the agents route use it; row building in its own file | `internal/view/load.go`, new `internal/web/rows.go`, `internal/web/session.go` | — | |
| S2 | Serve says who waits on the owner; the row and the waiting list carry it | `internal/app/status.go`, `internal/app/wire/status.go`, `internal/view`, `internal/web/rows.go`, `web.go` (`waitingOf`) | S1 | |
| S3 | Key names up, down, tab, space on every terminal | `internal/app/port/terminal.go`, `internal/{herdr/socket,hc/control,rex/control}.go`, `internal/testkit` | Q1 | |
| S4 | `answer` in serve, `obor answer`, the guard's denial, live rows per kind | `internal/app/wire/{request,web}.go`, new `internal/app/answer.go`, new `cmd/obor/answer.go`, `internal/guard/shell.go`, `tests/conformance` | S3, Q2 | yes |
| S5 | The v1 answer route and its capabilities | `internal/web/control.go`, `internal/web/rows.go` | S4 | |
| S6 | The `Messages` kind call, its protocol form, the Claude reader | `internal/agents`, `kinds/claude/kind`, `docs/agents/kind-protocol.md` | Q3 | yes |
| S7 | Readers for codex, pi, agy: three tasks, one directory each | `kinds/{codex,pi,agy}/kind` | S6 | |
| S8 | OpenCode: the plugin writes the session's messages, the kind reads them | `opencode/obor.js`, `kinds/opencode/kind` | S6, Q3 says an event carries the text | yes |
| S9 | Messages route, the stream's `message` event, `can.messages`, the stream's `want=` | new `internal/web/messages.go`, `internal/web/session.go` | S6, S1 | yes |
| S10 | Owner sends in the agent's detail | `internal/view/detail.go` | — | |
| S11 | The list feed: agents across projects, attention, one stream | new `internal/web/feed.go`, `web.go` (mux) | S2 | |
| S12 | "Replace the input" on an owner prompt, and the kind's fact | `internal/app/wire/request.go`, `internal/app/ownerprompt.go`, `internal/agents`, kind manifests, `rows.go` | Q5 | |
| S13 | What a prompt does while the agent works, as a kind fact and row field | `internal/agents`, kind manifests, `rows.go` | Q4, S12 (same files) | |
| S14 | Start a stopped lead or role agent from serve | new `internal/app/agentstart.go`, `internal/app/wire/request.go`, `internal/web/control.go` | Q6 | yes |
| S15 | Guard row: an agent's shell command at obor web's write routes | `internal/guard` | — | |

### Web

| # | Goal | Files | After | Hard |
|---|---|---|---|---|
| W1 | The console shell | `pages/Agent.svelte`, `ui/AgentSession.svelte` into new `ui/AgentHeader.svelte` and `ui/ControlSlot.svelte`, `lib/route.ts`, `app.css`, `App.svelte` (top bar) | — | yes |
| W2 | The writes store and its settle rules | `client/session.ts`, new `lib/writes.svelte.ts` | — (its one wiring line in `Agent.svelte` after W1) | |
| W3 | The screen that holds still; the compact box | `ui/ScreenView.svelte`, `ui/PromptBox.svelte` | — | |
| W4 | Answer panel and `dialog.ts` | new `ui/AnswerPanel.svelte`, new `lib/dialog.ts`, `client/api.ts` | Q2; wired after S5, W1 | |
| W5 | Switcher, sidebar Agents, tab title | new `ui/AgentPicker.svelte`, `App.svelte` | S11, W1 | |
| W6 | Project page rows and strip, Fleet label, status words | `pages/Project.svelte`, `pages/Fleet.svelte`, `lib/format.ts` | S2, S11 | |
| W7 | Chat view | new `ui/ChatView.svelte`, `client/{api,types,session}.ts` | S9, W1 | yes |
| W8 | History "Sent" and the desktop rail | `pages/Agent.svelte` (History part) | S10, W1 | |
| W9 | Slot states: Start, while-working placeholder, replace the input | `ui/ControlSlot.svelte` | S12, S13, S14, W1 | |

### Order

- **Now, in parallel:** probes Q1-Q4 and Q6; S1, S10, S15; W1, W2, W3. None waits on a probe.
- **Trial 1** when S1 and W1-W3 are merged.
- **Then:** S2, S3, S6, W4 (against the type); then S4, S7 (three lanes), S8, S11, S12, W5, W6, W8; then S5, S9, S13,
  S14, W7, W9.
- `rows.go` takes a one-line field from S2, S5, S9, S12, S13, S14: dispatch those one after another, not in parallel.
- **Trial 2**, then the release texts, the full check and a deep dive.

## 4. Complete, and what follows

**Complete** means the owner can do each of these from a phone, on every kind in use:

- reach any agent in two taps, and see who waits and why without opening one;
- read what an agent said in Chat, with nothing moving under the eye; Screen where a kind has no reader;
- prompt the lead, a role agent and a drive agent; resume a worker; interrupt;
- answer every dialog a terminal reports, a worker's included, by a choice, the keypad or a typed answer;
- start a stopped lead or role agent;
- keep drafts and unresolved sends across a switch and a reload, and see what was sent on any device;
- never have a prompt land after a restored one unseen (C1).

Also in the release: C5, the B1 guard row, live rows for answer, messages and prompt-while-working per kind, and the
guide's lines (SSH tunnel only; the dialogs that are answered in the terminal).

**Follows:** N6, N10; task I (pairing, named hosts, Tailscale: P6); a line diff of the screen event; a script
policy; stop, fresh and restart from the page; the app.

**Trial points** (the lead's dev web, `dist/obor web --listen 127.0.0.1:8788`; obor-kit's serve runs the same
build; the phone through `ssh -L`):

1. *Early look*, after S1 and W1-W3: the layout on today's API. The owner checks the three complaints (jumping, the
   way to the box, the phone keyboard) and runs Q7. Its findings change W1 before five tasks build on it.
2. *The gate*, with everything merged: the list above, once per kind in use, on the phone. No tag before it passes.

## 5. Risks, and what not to build

| Risk | Answer |
|---|---|
| A key lands outside a dialog: the dialog closed between serve's read and the key, or the terminal never said `blocked` (herdr's idle selection dialog, Codex's trust and update dialogs) | refuse unless blocked; one read per call; no force; Q2's list of unreported dialogs goes in the guide |
| Choices read wrong from the screen (wrapped lines, a numbered list in prose above the dialog) | a button shows the line it came from and presses that line's digit; the dialog's lines are shown; no choices found means the keypad alone; real screens from Q2 are the test table |
| Five transcript formats owned by other tools, undocumented and changing | a reader skips what it does not know and reports none rather than failing; a live row per kind in the nightly (one turn gives one user and one assistant message), so a CLI release shows up there |
| Transcripts are large, tool output is larger | read by offset with a byte budget, never the whole file; tool results cut on the server |
| The phone layout cannot be tested by an agent | trial 1 exists for it; W1 is not "done" before it |
| The typed and key paths are live-proven on herdr only | S4's rows run on hc and rex too; the owner prompt's rows for hc and rex are a gap to close in the same task or name in the release notes |
| `rows.go` and `Agent.svelte` are touched by many tasks | S1 and W1 first; the order above |
| About 27 tasks for one release | the cuts, in order, if it must shrink: S14 with its part of W9, S13, S8 (OpenCode stays on Screen). None of the three breaks another task |

**Not to build:** a dialog parser per kind; arrow-count choice buttons; a force flag on `answer`; typed text into a
worker's dialog; reading `opencode.db`; messages stored in serve or the event log (the transcript is the store); token
streaming in Chat (a message appears when its line is written); a PTY stream; a second path for owner prompts; stop
and restart buttons; pane size and screen chrome in this release; a v1 attention route apart from the list feed's
reader.

## Concerns

- Chat makes obor web depend on four files it does not own. It is worth it only with the nightly's live rows; without
  them it becomes the next source of field bugs, as the earlier advice said of the typed path.
- The release is large. Trial 1 is the cheap place to find that the layout is wrong; skipping it to save a day risks
  the owner's second "half baked".

## Not verified

Every probe above. In particular: that Claude's question dialog reports `blocked` on each terminal; the line shapes of
the Codex, agy and Claude transcripts beyond what obor reads today (the table's "needs" column is from memory of those
formats); whether any OpenCode event carries the assistant's text; pi's dialogs; that a `Launch` from serve can start
the lead; T-1796's result.
