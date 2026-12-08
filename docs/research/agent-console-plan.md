# Agent console: what to build for one complete release

Advisor (ob-fable), 2026-12-05, for the lead. Turns `docs/ui/agent-control.md` (the design, N1-N10) and the owner's
12-05 decisions into functionality, probes and tasks. Read: the design, `docs/decisions.md` 12-05, the two earlier
advices, DD-v0.51.0, `internal/web/{session,control,web}.go`, `internal/app/{ownerprompt,interrupt}.go`,
`internal/app/port`, the three adapters' key and write calls, the five kind manifests and their transcript readers,
`opencode/obor.js`, `internal/view/{load,view,detail}.go`, `web/src/client/session.ts`, `web/src/pages/Agent.svelte`,
the specs of T-1795 (merged, `5bbcc918`) and T-1796 (running on L-04). Nothing was run: every probe below is open.

Second pass, 12-05, for the styled Screen (design sections "The screen drawn as the terminal draws it", the Answer
panel's selected choice, N6, N11; decisions 12-05, top three; probe Q8, `docs/research/console-probes-screen.md`):
decisions 13-16, the N6 and N11 rows of §1, tasks S16-S19 and W10-W13, and the order's "Styled Screen" part. Read:
`internal/launch/screen.go`, `internal/web/session.go`, `cmd/obor/web.go`, the three adapters' reads,
`web/src/ui/ScreenView.svelte`, `web/src/client/session.ts`, the specs of T-1822, T-1823, T-1824 and T-1799.

## Decisions and why

1. **The release holds the whole design plus N1, N2, N3+N7, N4, N5, N6, N8, N9 (start only), N11, C1, C5 and the B1
   guard row. N10 waits.** Each item kept removes a dead end the owner meets on a phone (a dialog, a stopped agent,
   a restored prompt nobody sees in Chat). N6 and N11 are in by the owner's decision 12-05 (styled Screen, hidden
   input box).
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
13. **N11 is one read per poll, never two.** The adapter reads the styled form (herdr `visible` ansi, Rex `vt`); one Go
    function removes the escapes, so `text`'s rows are `styled`'s rows by construction. A second text read could show
    another screen, and the dialog mark, the choices and `chrome` all count rows. hc and a failed styled read answer
    `text` alone. `obor read` keeps its own read (`Recent`).
14. **N6 is a pure kind call, `Chrome(rows)`, as `Messages` is**: the frame is the kind's knowledge and changes with
    its CLI. obor web runs it on a screen it is about to send, with the kind from the status read. A kind without the
    call, a rule that finds no frame, a shell: no `chrome`, and the page hides nothing. No rule ever fails a screen.
15. **The page has one drawing path.** A text screen goes through `sgr.ts` as rows of plain runs, so wrap, hold, the
    mark, links and the hidden rows are written once; `dialog.ts` reads those rows, never the text.
16. **The styled Screen is ten tasks beside the running ones, and none waits on a running task** (W4 waits on Q2, as
    before). The parser (W10) and the adapters' read (S16) start now.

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
| N11 styled screen | one text read a second, `launch.Screen` over the terminal's `Recent` (`launch/screen.go:24-43`; herdr `recent_unwrapped` with `strip_ansi: true`, `herdr/socket.go:539-557`; Rex `format` text, `rex/control.go:137-150`); `ScreenText {agent, text}` sent when the text changed (`web/session.go:59-62, 227-231`); no Go code removes escapes | a styled read on the port (herdr `pane.read` `visible`, `format: "ansi"`, `strip_ansi: false`; Rex `format` `vt`, `trim`; hc none); one function that removes the escapes (Rex's `CSI n C` as spaces) and one that cuts Rex's `vt` to the last rows with the open SGR and link carried into the cut; `ScreenText` gains `styled` and `format` (`ansi`, `vt`, `text`); the stream compares the styled form |
| N6 screen chrome | nothing; `agents.TrustDialog` is the one screen rule (`agents/agents.go:371-378`) | kind call `Chrome` and its protocol form, a rule for claude, codex, opencode and pi (the design's table); `chrome {from, to, draft}` on `ScreenText`; SC-L1 asserting it per kind (`tests/conformance/live_screen.go` at release tag `v0.51.0`, deleted since): found idle and working, none at a dialog |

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
| Styled read (probe Q8) | the viewport only, 0-2 ms; OSC 8 links dropped, a printed URL stays | none: text, links dropped | the screen and the whole scrollback, about 40 ms; OSC 8 links kept; a cursor not asked for |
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
| Rows of styled runs: the SGR subset, the 16 and 256 colours, dim, inverse, the 3:1 guard, painted rows, rule rows, printed URLs and OSC 8 links | the probe's samples (`web/src/lib/testdata/screens/`) | all of it (`lib/sgr.ts`) |
| Screen on the terminal surface, dark in both themes: keyed rows, gutter mark, rules, painted rows to the edge; "Screen: styled" or "Screen: text (hc gives no colours)" in ⋯ and the rail | `sgr.ts`, N11 | `ScreenView` draws one `<pre>` of text, split in three around the mark (`ScreenView.svelte:7-14, 85-89`) |
| Links: a new tab on desktop, the sheet on a phone | `sgr.ts` | all of it |
| Hidden input area: the foot bar, the draft quote, Show, the ⋯ switch, copy of the shown rows | N6 | all of it |
| Answer panel's selected choice: glyph, else style, else none; the two "can't be seen" lines | `sgr.ts`, N1, N11 | all of it |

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
| Q8 | The screen with colours and links per terminal, each kind's input area (done: `console-probes-screen.md`) | done | N11's read per terminal, the page's subset, N6's rule per kind |
| Q9 | The input area with a draft: text typed and not sent, one line and three, and Codex's placeholder beside a typed draft; herdr, per kind, saved as `<terminal>-<kind>-draft.*`. A SC-L1 state, the first step of S18 and of each S19 | no model call | `chrome.from` when the box grows; what `draft` leaves out |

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
| S16 | A styled screen read on the port; its text is that read with the escapes removed | `internal/app/port/terminal.go`, `internal/herdr/socket.go`, `internal/rex/control.go`, `internal/hc/client.go`, `internal/testkit/term.go`, new `internal/shellpane/styled.go`, `internal/launch/screen.go` | —; before S3 (same adapter files) | yes |
| S17 | The screen event and route carry `styled` and `format` beside `text`, sent when the styled form changed | `cmd/obor/web.go` (`webScreen`), `internal/web/web.go` (`Server.Screen`), `internal/web/session.go`, `web/src/client/types.ts` | S16 | |
| S18 | The `Chrome` kind call, its protocol form, Claude's rule; `chrome` on the screen event and route | `internal/agents`, `kinds/claude/kind`, `docs/agents/kind-protocol.md`, `internal/web/session.go`, `web/src/client/types.ts`, `tests/conformance/live_screen.go` (at release tag `v0.51.0`, deleted since) | S17, Q9 | yes |
| S19 | Rules for codex, opencode, pi: three tasks, one directory each | `kinds/{codex,opencode,pi}/kind` | S18 | |

S16: the stripped text of every `.ansi` and `.vt` sample equals its `.txt`, row for row (the samples are read from
`web/src/lib/testdata/screens/`, as `internal/web/types_test.go` reads the TS types). S17's route answers the stream's
read; with `lines` over the viewport it answers the text read, `format: "text"`. S18's rule test is a table over the
same samples: idle and working find the area, every `*-dialog` and `*-shell` finds none. agy gets no rule (not probed,
not in use): its screen shows whole.

What each deletes: S16 nothing (`obor read` and every wait keep `Recent`); S17 the string-returning `Server.Screen`
and `webScreen` and the stream's text compare (`lastScreen`), with their test rows; S18 and S19 nothing.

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
| W10 | Rows of styled runs from a screen, styled or text | new `lib/sgr.ts`, its test over `lib/testdata/screens/` | — | yes |
| W11 | The screen drawn from rows on the terminal surface | `ui/ScreenView.svelte`, `app.css` (`.term`, `--term-*`), `client/session.ts` (`Session.screen` holds the event), `pages/Agent.svelte` and `ui/AgentHeader.svelte` (the prop, the "Screen: styled / text" line) | W10, S17 | yes |
| W12 | Links: a new tab on desktop, the sheet on a phone | `ui/ScreenView.svelte`, new `ui/LinkSheet.svelte` | W11 | |
| W13 | The hidden input area: foot bar, draft quote, Show, the ⋯ switch, copy of the shown rows, an update counted on shown rows only | `ui/ScreenView.svelte`, `ui/AgentHeader.svelte`, `pages/Agent.svelte` | W12 (same file), S18 | |

Existing tasks that change:

- **W3 (merged)**: W11 reworks its `ScreenView`. Stays: the scroll area and `stickToEnd`, hold with the update count,
  the "Live ↓" chip, the wrap prop, the stale chip, the mark as a row range. Goes: `parts()` and its test rows, the
  one `<pre>` of text with its `.screen-part` and `.screen-mark` spans, the block's `--sunk` and `--fg-2`.
- **W4 (not started)**: `dialog.ts` takes the rows of `sgr.ts`, not text, and returns the choices, each one's second
  line, the selected one (glyph, else the one row whose style differs, else none) and the mark's range. `AnswerPanel`
  marks the selected button and holds the two "can't be seen" lines (a text screen; a styled one where no rule finds
  it). Its test table: the `*-dialog` samples of `lib/testdata/screens/` (the first choice selected on each, by glyph
  on hc's Claude and Codex too, none on `hc-opencode-dialog.txt`) and T-1799's `lib/testdata/dialogs/`. After: W10, Q2;
  wired after S5, W1. It deletes nothing: no text-only `dialog.ts` is ever built.
- **S3**: after S16 (the adapters' files). **S9** (merged): unchanged; S17 adds to its stream loop (`pollScreen`).

What each deletes: W10 nothing; W11 the list under W3; W12 nothing; W13 the copy of the whole screen text in
`AgentHeader` (it copies the shown rows).

### Order

- **Now, in parallel:** probes Q1-Q4 and Q6; S1, S10, S15; W1, W2, W3. None waits on a probe.
- **Trial 1** when S1 and W1-W3 are merged.
- **Then:** S2, S3, S6, W4 (against the type); then S4, S7 (three lanes), S8, S11, S12, W5, W6, W8; then S5, S9, S13,
  S14, W7, W9.
- `rows.go` takes a one-line field from S2, S5, S9, S12, S13, S14: dispatch those one after another, not in parallel.
  The styled Screen adds no row field.
- **Styled Screen** (S1, S2, S6, S9, S10, S15, W1-W3 and S7's codex and pi are merged; S8, S11 and Q1+Q2 run):
  - now, beside the running tasks: S16 and W10. Neither touches a running task's files;
  - then S17; then S18; then S19 (three lanes);
  - web: W11 after W10 and S17; then W12; then W13 (after S18). W4 after W10 and Q2;
  - one at a time: the stream (`internal/web/session.go`) takes S17, then S18; `ScreenView.svelte` takes
    W11, W12, W13; the adapters take S16, then S3; `types.ts` takes one line each from S17 and S18; `Agent.svelte`
    takes W11 and W13 beside W4's wiring, W7 and W8.
- **Trial 2**, then the release texts, the full check and a deep dive.

## 4. Complete, and what follows

**Complete** means the owner can do each of these from a phone, on every kind in use:

- reach any agent in two taps, and see who waits and why without opening one;
- read what an agent said in Chat, with nothing moving under the eye; Screen where a kind has no reader;
- prompt the lead, a role agent and a drive agent; resume a worker; interrupt;
- answer every dialog a terminal reports, a worker's included, by a choice, the keypad or a typed answer, and see
  which choice is highlighted wherever the screen tells it;
- read the Screen in the terminal's colours on herdr and Rex (text on hc), without the TUI's own input box, and open
  a link an agent printed;
- start a stopped lead or role agent;
- keep drafts and unresolved sends across a switch and a reload, and see what was sent on any device;
- never have a prompt land after a restored one unseen (C1).

Also in the release: C5, the B1 guard row, live rows for answer, messages and prompt-while-working per kind, and the
guide's lines (SSH tunnel only; the dialogs that are answered in the terminal).

**Follows:** N10; a `format` argument on hc's `terminal.read` (asked of its author); task I (pairing, named hosts,
Tailscale: P6); a line diff of the screen event; a script policy; stop, fresh and restart from the page; the app.

**Trial points** (the lead's dev web, `dist/obor web --listen 127.0.0.1:8788`; obor-kit's serve runs the same
build; the phone through `ssh -L`):

1. *Early look*, after S1 and W1-W3: the layout on today's API. The owner checks the three complaints (jumping, the
   way to the box, the phone keyboard) and runs Q7. Its findings change W1 before five tasks build on it.
2. *The gate*, with everything merged: the list above, once per kind in use, on the phone, the Screen in both themes.
   No tag before it passes.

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
| About 37 tasks for one release | the cuts, in order, if it must shrink: S14 with its part of W9, S13, S8 (OpenCode stays on Screen), a kind's task of S19 (its screen shows whole). None of them breaks another task |
| On herdr the web Screen becomes the viewport as the terminal wrapped it (40 rows here), where it is 60 unwrapped lines of recent output | the design's intent (the screen as the terminal draws it); the phone wraps those rows again until N10. S16 tries herdr's `recent` source with `format: "ansi"` once and names the result |
| Rex's `vt` read carries the whole scrollback each second, 2 to 10 times the text's bytes; a reply holds at most 960 KiB | S16 measures a long session; over a byte budget the read answers text (`format: "text"`) |
| Cutting Rex's `vt` to its last rows loses a colour or a link opened above the cut | the cut carries the open SGR and OSC 8 into its first row; the Rex samples cut at every row are its test |
| A kind's CLI release moves its frame, or a draft makes the box taller than the rule expects | the rule finds nothing and the screen shows whole; SC-L1 runs when a CLI's version changes (the nightly's live tier); Q9 before the rules |
| A rule hides rows that are no input box (a `─` rule pair in an answer, a `┃` run in OpenCode's transcript) | every rule anchors at the bottom and takes only the kind's own status rows under the frame; nothing is hidden while blocked; Show is one tap |
| Text from a terminal reaches the page's DOM | `sgr.ts` builds text nodes and styles from parsed numbers only; links are `http` and `https` parsed by `URL`; Rex's `html` form is not used |

**Not to build:** a dialog parser per kind; arrow-count choice buttons; a force flag on `answer`; typed text into a
worker's dialog; reading `opencode.db`; messages stored in serve or the event log (the transcript is the store); token
streaming in Chat (a message appears when its line is written); a PTY stream; a second path for owner prompts; stop
and restart buttons; pane size in this release; a v1 attention route apart from the list feed's reader. For the
styled Screen: a second read for the text; hc's `terminal.attach` or Rex's `data.connect`; Rex's `html` on the page;
the terminal's cursor; colours remapped to the light theme; a link preview or any fetch for a link; `file://` links;
a chrome rule in the page; a `dialog.ts` over text beside the one over rows.

## Concerns

- Chat makes obor web depend on four files it does not own. It is worth it only with the nightly's live rows; without
  them it becomes the next source of field bugs, as the earlier advice said of the typed path.
- The release is large. Trial 1 is the cheap place to find that the layout is wrong; skipping it to save a day risks
  the owner's second "half baked".
- The styled Screen adds four more rules about other tools' drawing (a frame per kind) and a parser of two terminals'
  output. Each has a fallback that keeps the page usable (the screen whole, the text form), and the samples and SC-L1
  are what keep them true; a rule without its live row should not merge.

## Not verified

Every probe above. In particular: that Claude's question dialog reports `blocked` on each terminal; the line shapes of
the Codex, agy and Claude transcripts beyond what obor reads today (the table's "needs" column is from memory of those
formats); whether any OpenCode event carries the assistant's text; pi's dialogs; that a `Launch` from serve can start
the lead; T-1796's result.

For the styled Screen, nothing was run beyond the probe: whether Rex's `vt` carries a colour or a link across rows
(S16's cut assumes it can); herdr's `recent` source with `format: "ansi"`; the size and time of Rex's `vt` read in a
long session; every input area with a draft or a queued prompt (Q9); a rule for agy; wide characters against the
terminal's cell width.
