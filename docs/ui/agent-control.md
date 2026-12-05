# Agent control: the owner's console in obor web

Design: https://claude.ai/artifact/GbakVTebp1xTJBcJePRiwW (a private Design canvas with 9 boards: five phone screens
in row 1 (lead working, keyboard open while sending, answering a dialog, a lane worker after an interrupt, switching
agents), then the project page as the way in, the chat view (new data), every state of the control slot, and the
desktop console).

## Why

What is hard today (looked at live on the dev build, http://127.0.0.1:8788, obor-kit, `ob-lead` and `ob-l-03`, desktop
and the narrowest window Chrome allows, 500 px; 375 px is reasoned from that and drawn on the boards):

- **The page is a document with a session in it.** `Agent.svelte` puts a "Session" section (status, a 420 px screen,
  the controls) above Jobs, Briefs, Lines sent and Sessions. On desktop the prompt box sits below the screen, under the
  fold: the owner's "how do I get to the prompt box from the page?". On a phone the controls are `position: sticky` to
  the bottom of the session only: scroll into "Lines sent" and they are gone.
- **Text jumps while the prompt box is open.** Four causes, all in today's layout:
  1. the screen is replaced about once a second (`streamAPI` polls; a TUI repaints its spinner, status line and its own
     input box), and `ScreenView` follows the end, so lines move under the eye even when nothing new was said;
  2. the textarea auto-resizes inside the sticky controls, so each new line of a draft grows the panel over the screen;
  3. outcomes are stacked under the box (`AgentSession`'s `outcome` snippet, plus `others` and `ended`), each one
     adding a row and pushing everything;
  4. on a phone the screen is `52vh` of the layout viewport; the keyboard shrinks the visual viewport, the browser
     scrolls the page to keep the field in view, and the sticky panel covers most of what is left.
- **A dialog cannot be answered.** When the lead waits at a question dialog, the page shows `blocked` and refuses a
  prompt with "Waiting at a dialog: answer it in the terminal." The v1 API has no answer verb (`can.answer` is always
  false), so the owner still needs the terminal or the Claude app.
- **Messages outlive their cause** (owner's addendum). A refusal stays until its small Dismiss is pressed, even after
  the dialog was answered; a done line stays too. Nothing ties an outcome to the agent's state.
- **Getting to an agent and between agents is slow.** No agent is in the sidebar; the project page names the lead only
  inside cards further down; switching means back, find, tap. The page also keeps drafts and sends in page state keyed
  by the route, so a switch loses an unsent draft.
- **Duplicates and noise:** the status pill shows twice (page head and session head), and the header, the global top
  bar (crumbs, jump box, live mark) and the section title take about 230 px of a 667 px phone before the first screen
  line.

What the design changes:

1. **The agent page is a console**: a full-height screen with a fixed header, a view switch and a docked control slot.
   The page itself never scrolls; only the screen (and the box, past five lines) scroll inside. The prompt box is
   always on screen, on every width.
2. **One control slot, one status line.** The slot holds what the agent takes now: the prompt box (lead, role, drive),
   the Resume box (worker), the Answer panel (any agent at a dialog), or a state card (stopped, control off,
   integrator). Above it a single 18 px line shows the latest outcome; it never stacks. Each outcome either clears itself
   when its cause ends or waits for the owner, by a rule per state (board 8).
3. **Answer a dialog from the page** (board 3): the dialog's lines are marked on the screen, the numbered choices read
   from the screen become big buttons, and a keypad (↑ ↓ Enter Esc) covers the rest. Needs the answer verb (new API).
4. **The screen holds still while you read it**: scrolled up, it stops taking repaints and counts them ("Live ↓ · 4
   updates"); at the end it follows. On a phone it wraps lines by default.
5. **Agents are one tap away**: an Agents group in the sidebar, a "Needs you" row and an Agents strip on the project
   page, and a switcher on the agent's name in the console (board 5). Drafts and unresolved sends survive the switch.
6. **History moves to its own view** (Jobs, Briefs, Lines sent, Sessions, Long-running processes, Sent from this page);
   on desktop a right rail shows the short form beside the console.
7. **Chat view** (board 7) from each kind's transcript, as new data: the better phone view once it exists.

Everything except the items in "New data and API" is built from what `/api/v1/agents`, the v1 stream, the v1 writes,
`/api/agent`, `/api/projects` and `/api/view` serve today.

## What reading the screen as text costs

The screen is the pane's last 60 lines as plain text (`launch.Screen` through `PaneOps.Recent`), the TUI's own frame:

- **It repaints.** A spinner, a token counter, a timer and the TUI's own input box change every second. A text diff
  says "changed", the stream sends a new screen, and the whole block re-renders. That is the jumping, and it costs a
  read per second per open page.
- **It is laid out for the pane's width**, often 150-200 columns. At 375 px a 11.5 px mono line holds about 50
  characters: no-wrap means sideways scrolling for every line; wrap breaks the TUI's box drawing and tables but makes
  prose readable. The phone defaults to wrap, desktop to no-wrap, a toggle in the ⋯ menu switches.
- **It carries the TUI's chrome**: its input box, status line and hints duplicate the page's own box and are the
  noisiest lines. Hiding them needs per-kind knowledge (N6).
- **It is only 60 lines.** What the agent said three turns ago is gone; a long answer scrolls off while it is written.
  The screen route takes `lines=` (desktop's "more" asks 200), but it is still a frame, not a history.
- **A dialog is readable, its state is not**: the selection is a `❯` glyph and the keys are the TUI's.

So the screen stays the one view that works on every kind and terminal today, and the one that shows dialogs, drafts
and the CLI's own UI exactly. For a phone a **chat view** serves better: append-only (nothing moves), reflows to any
width, the whole session, tool calls folded. It needs a message reader per kind (N5); the screen stays its fallback and
the place a dialog is answered from.

## Structure

### Routes

`#/a/<project>/<agent>` is the console (Screen view). New: `#/a/<project>/<agent>/history` and
`#/a/<project>/<agent>/chat` select the view, so "full brief on ob-designer →" links land in History. One page
component; the view is a part of the route, never a remount of the console's state.

### Getting there (board 6, sidebar on board 9)

- **Sidebar**: under the shown project, after Setup / Tasks / Docs, an **Agents** group: the running agents with a
  status dot, waiting ones first with the word ("dialog", "waits"), then "+ n stopped" (opens the switcher). The
  project row's badge counts needs-you plus waiting agents, amber when only agents wait. On a phone the sidebar is the
  menu drawer it is today.
- **Project page**: "Needs you" gets a row per waiting agent (the projects list's `waiting`: agent, role, lane, since,
  note) with **Answer** (opens the console, Answer panel up) or **Resume** for an interrupted worker (N2). Under it an
  **Agents** strip: one row of cards, sideways on a phone, waiting first, then working, then idle; "all agents →"
  opens the switcher.
- **Fleet**: the waiting chips (`Fleet.svelte`) stay and open the console.
- **Anywhere else**: every agent link, ⌘K jump with an agent name, and any notification point at the console URL.
  The tab title starts with the count of what waits ("(2) obor-kit · obor") while the page is open, from the projects
  list; a phone push is the app's job (N7).

### The console (boards 1, 2, 9)

Regions, top to bottom, filling the viewport (`100dvh`, following `visualViewport` when the keyboard opens):

1. **Header** (phone 60 px, the global top bar hidden on this route under 700 px): back to the project, the agent's
   name as a button with a status dot (opens the switcher; a badge counts other agents waiting), and one status line
   under it: role class, task chip for a lane agent, the status in words with its age ("working 2m", "waiting for you
   40s", "idle", "not running"). Right: **Interrupt** while it can (`can.interrupt` and the agent works or waits) and
   ⋯ (wrap lines, text size, copy screen, History). Desktop: crumbs and jump box stay; the console head is the name,
   status, view switch and Interrupt.
2. **View switch**: Screen · Chat (only when `can.messages`) · History (count). On a phone it hides while the keyboard
   is open.
3. **The view**: Screen (board 1) fills the rest. Chat (board 7). History: today's sections, unchanged in content.
4. **Strips** that sit between header and view only while true: serve down, screen stale, "You interrupted it 3m ago:
   it waits for your word" (worker, N2).
5. **Control slot**, docked at the bottom: the status line (fixed 18 px) and one control (below).

Desktop (board 9): sidebar · console · a 320 px rail (Agent facts, Sent from this page, Lines posted to it, Long-running
processes, a link to History). Under 1100 px the rail folds into History.

### The control slot: which control

| Agent | State | Control |
|---|---|---|
| lead, role, drive | idle, working | prompt box, placeholder "Prompt ob-lead — typed into its pane as yours" |
| any | blocked (waiting at a dialog) | Answer panel; the prompt draft is kept and comes back after |
| worker | working | "Resume T-1795…" button; opens the Resume box |
| worker | waits on the owner (N2, or interrupted from this page) | Resume box open, primary |
| integrator | any | one line: takes its work from serve, `obor resume` its task |
| any | stopped, no pane | "ob-advisor is not running" and its CLI twin (`obor restart ob-advisor`); a Start button needs N9 |
| any | `can.*` all false, web.control off | one line, link to Setup → Web |

**Prompt box** (board 1, 2): one line tall at rest, grows to five lines, then scrolls inside; nothing sits under it.
Send is a 44 px icon button at the thumb on a phone, a labelled button on desktop; ⌘/Ctrl+Enter sends. The byte count
shows only past 80 % of `prompt_max` (and then in the status line). While a send is pending the box is read-only and
keeps its text.

**Answer panel** (board 3): its head says "Waiting at a dialog" and the terminal's note ("question: Layout",
"permission: approve Bash: ls"). Choices: the numbered lines of the screen's tail (`1. Console (Recommended)`), each a
48 px button that presses that digit; the one under `❯` is marked selected. A "Type something" choice opens a one-line
box (needs text into a dialog, N1). Keypad: ↑ ↓ Enter Esc. A line says the choices are read from the screen and a tap
presses that key, nothing else. Desktop: the same as one row; with focus in the console (not in a box) the keys 1-9,
arrows, Enter and Esc go to the dialog. Until the answer verb exists, the panel is the one line "Answer it in the
terminal", with the note: it still replaces the refused-prompt dead end and clears itself.

**Resume box** (board 4): "Resume T-1795 — your word goes on the task (obor resume)"; the line under it says a worker
takes no typed prompt.

### The screen

- Fills its region; follows the end; a repaint while the reader is at the end replaces the text in place.
- **Scrolled up, it holds**: new screens are counted, not shown; a chip "Live ↓ · 4 updates" returns to the end.
- Phone: wrap on, 11.5 px; desktop: no wrap, 12 px, sideways scroll inside the block only.
- While blocked, the dialog's lines (from the last paragraph before the first numbered choice to the end) get an amber
  rule, so the owner reads what the buttons came from.
- Stale: text at 60 %, a chip "screen not read for 12 s: <why>"; the status line keeps its own staleness.
- Empty: "Nothing read yet"; stopped: the last read, dimmed, under the state card.

### Switching agents (board 5)

The name in the header opens a sheet (phone, a Drawer) or a popover (desktop): a filter ("Filter agents, or any
project"), then groups: Waiting for you, Lead and roles, Lanes (free lanes as plain rows), Other projects (with their
needs-you counts). Stopped agents fold under "+ n more". Picking one replaces the console's agent in place: the
stream changes, the view stays, drafts stay.

## States and outcomes over time (board 8, the owner's addendum)

The rule: **one status line, newest wins; a message tied to the agent's state clears itself when that state ends; only
a send that may have landed waits for the owner.** Settled sends go to "Sent from this page" (History, desktop rail)
for this page's life.

| State | Shown | Goes away when |
|---|---|---|
| pending | "Sending to ob-lead…", box read-only | serve answers |
| done | "Typed into its pane · 14:43" | the status turns to working, or after 10 s; the box empties only if unedited |
| indeterminate | "No answer yet: it may have landed. Asking serve again…" | the page re-asks with the same call id every 5 s for 30 s (serve gives its first answer, never a second send); after that it waits: Ask again / Discard |
| refused `blocked` | the Answer panel takes the slot | the status is no longer blocked: refusal dropped, draft back, Send live |
| refused `stopped`, `not_identified` | the stopped card | a status with a pane comes back |
| refused `disabled` | the control-off line | the row's `can` turns on (the stream reloads config each poll) |
| refused `serve_down` | strip under the header, Send held with the reason | serve answers again |
| `too_long` | live in the status line while typing | the text is under the limit (never sent) |
| refused `worker`, `integrator`, `no_agent` | the status line, with Dismiss | Dismiss (these come only from a race: the page shows the right control by role) |
| interrupt | two taps on a phone ("Tap again to interrupt", 3 s), one click on desktop; "Turn ended · 14:45" | the next status |
| an answer key | "Pressed 1 · waiting for the screen" | the next status or screen |
| stale status / screen | chips (header status line, screen) | that read's next event |

Drafts are kept per target in every state; a resume draft whose task ended shows in History with "not sent" or "may
have been sent", as today's `endedLabel` words it, not in the slot.

## Worker versus lead, role and drive

- **Lead, role, drive**: prompt box, Interrupt, Answer. The drive agent's status line reads "drive · L-02".
- **Lane worker**: screen, Interrupt, Resume, Answer (a worker can wait at a permission dialog too; answering it is a
  key, not a side prompt, so it keeps the decision "no typed side prompt"; open question 6). Header shows the task
  chip and lane; a link to the task's spec sits on the view switch row.
- **Integrator**: screen only; no Interrupt; the line.

## Components and data

| Component | File | Shows | Reads |
|---|---|---|---|
| Console page | `web/src/pages/Agent.svelte` | header, view switch, view, slot, desktop rail | v1 stream (`followAgent`), `/api/agent` (History, rail) |
| AgentHeader (new) | `web/src/ui/AgentHeader.svelte` | name + switcher button, status line, Interrupt (two-tap), ⋯ | stream `status` (`AgentRow`: role, task, status, note, since, can) |
| AgentPicker (new) | `web/src/ui/AgentPicker.svelte` | grouped agents, filter, other projects | `/api/v1/agents?project=` (polled while open; N3 for a stream), `/api/projects` (`waiting`, `needs_you`) |
| ScreenView | `web/src/ui/ScreenView.svelte` | screen, follow/hold, wrap, dialog mark, stale | stream `screen`, `unavailable`; `/api/v1/agent/screen?lines=200` for "more" |
| ControlSlot (new, from AgentSession) | `web/src/ui/ControlSlot.svelte` | status line + the one control | `AgentRow`, the page's Writes |
| PromptBox | `web/src/ui/PromptBox.svelte` | the box | `prompt_max` |
| AnswerPanel (new) | `web/src/ui/AnswerPanel.svelte` | note, choices, keypad | `AgentRow.status/note/can.answer`, the screen text; writes N1 |
| dialogChoices (new) | `web/src/lib/dialog.ts` | numbered choices and the selected one from a screen's tail | screen text (pure function, table-tested) |
| Writes store | `web/src/client/session.ts` + `web/src/lib/writes.svelte.ts` (new) | drafts, sends, settle rules, re-ask | v1 writes |
| History view | `web/src/pages/Agent.svelte` (moved sections) | Jobs, Briefs, Lines sent, Sessions, processes, Sent from this page | `/api/agent`; N4 for sends across reloads |
| Sidebar Agents | `web/src/App.svelte` | agents of the shown project | `/api/v1/agents?project=` |
| Needs you rows, Agents strip | `web/src/pages/Project.svelte` | waiting agents, running agents | `/api/projects` `waiting`, `/api/v1/agents` |

UI SDK parts, styled over `web.css` from `data-slot` and state attributes: Tabs (view switch), Drawer (phone switcher,
⋯ menu), Popover (desktop switcher), Scroll Area (screen, keeps `stickToEnd`), Textarea (box), Button (all buttons),
Segmented Control (wrap toggle in ⋯), Toast not used (the status line is the one place). No new colour: amber is
`--wait`, the selected choice `--accent`; one size token, `--ui-touch: 44px`, in `app.css`'s map.

## Change list by file

- `web/src/pages/Agent.svelte`: the console layout (a viewport-height grid: header, strips, view, slot; the page does
  not scroll); the "Session" section and the page head go; Jobs, Briefs, Lines sent, Sessions and Long-running
  processes move unchanged into the History view; desktop rail. Keeps: `Live` on `/api/agent`, `followAgent`,
  `writeTo`.
- `web/src/ui/AgentSession.svelte`: split into `AgentHeader.svelte` and `ControlSlot.svelte`; the stacked `outcome`
  snippet, `others` and `ended` go (status line + History). Keeps: the role rules (`SWITCHED`, worker → resume), the
  held/pending logic.
- `web/src/ui/ScreenView.svelte`: height from its parent (no `--screen-height`); hold while scrolled up with the update
  count chip; wrap prop; dialog mark prop (line range); stale chip over the block. Keeps: Scroll Area, `stickToEnd`,
  the end button (becomes the "Live ↓" chip).
- `web/src/ui/PromptBox.svelte`: compact variant (one line at rest, max five, icon Send under 700 px), count only near
  the limit, the "why" text moves to the slot's status line. Keeps: bytes check, ⌘/Ctrl+Enter, bindable text, never
  empties itself.
- `web/src/ui/AnswerPanel.svelte` (new), `web/src/lib/dialog.ts` (new, with a test table of real screens from each
  kind's dialogs).
- `web/src/ui/AgentPicker.svelte` (new).
- `web/src/client/session.ts`: `settle(writes, row, stale)`: drops a refusal whose cause ended (by the table above) and
  a done send on working or after 10 s; the re-ask loop for indeterminate (same call id, bounded); a settled-sends list;
  `refusalText("blocked")` points at the Answer panel. Keeps: `Target`, `begin`/`finish`/`dismiss`, call ids.
- `web/src/lib/writes.svelte.ts` (new): the Writes held per project above the page (switching agents keeps drafts and
  unresolved sends), mirrored to `sessionStorage` for a reload (read and write in try/catch; the page works without it).
- `web/src/lib/route.ts`: the agent route's optional view (`history`, `chat`); `href.agent(p, a, view?)`.
- `web/src/App.svelte`: sidebar Agents group under the shown project; the project badge counts waiting agents; the
  global top bar hidden on the agent route under 700 px; the waiting count in `document.title`.
- `web/src/pages/Project.svelte`: waiting agents in "Needs you" (Answer / Resume), the Agents strip.
- `web/src/pages/Fleet.svelte`: waiting chips keep their link; their label says "Answer".
- `web/src/lib/format.ts`: `agentStatusText("blocked")` reads "waiting for you".
- `web/src/app.css`: `--ui-touch`; the console's grid uses `100dvh` (with a `--vvh` set from `visualViewport` while a
  box has focus).

## New data and API (separate items, for the advisor)

- **N1 Answer a dialog.** `POST /api/v1/agent/answer {project, agent, keys, call_id}` through serve with a CLI twin
  (`obor answer <agent> <key>…`), `can.answer` true for the lead, role, drive and (open question 6) worker agents when
  web.control is on; refused unless the agent is blocked. Keys: digits, enter, esc today (`port` key names), plus up,
  down, tab and space (new key names, per terminal adapter). "Type something" needs text typed into a dialog, which
  the blocked-prompt guard refuses now: a separate `text` field on this verb, only while blocked. Probe P3 of the
  advice decides per kind × terminal.
- **N2 Waits on the owner.** `AgentRow` gains why it waits when serve knows: `waits: "owner"` with `since` for an
  interrupted worker (T-1795's state) and for the lead's owner-wait, so the header and the Needs you row say it and the
  worker's Resume box opens.
- **N3 Agents across projects and as a stream.** `GET /api/v1/agents` without `project` (every project's rows) and a
  list stream, so the sidebar, switcher and the app need not poll each project.
- **N4 Owner sends as history.** The owner-prompt facts serve records (`event.OwnerPrompt`: to, pane, length, source,
  call) and the interrupt and resume facts, per agent, on `/api/agent` or `GET /api/v1/agent/sent`: "Sent from this
  page" across reloads and devices. The text is not in the fact (length only): open question 4.
- **N5 Messages.** A kind call `Messages(tail)` → neutral `{role, text, at, tool}`, a stream `message` event, and
  `can.messages`; per kind, OpenCode's source unknown (probe P4). Drives the Chat view.
- **N6 Screen chrome.** Per kind, which bottom lines are the TUI's own input box and status line (a manifest field), so
  the phone can hide them behind "show". Optional; without it the screen shows everything.
- **N7 Attention feed.** `GET /api/v1/attention` (+ stream): needs-you items and waiting agents across projects, with
  the console URL of each; what the app pushes as notifications and the page counts in its title.
- **N8 Prompt while working.** Per kind, what a typed prompt does while the agent works (queued for after the turn,
  typed into the live input, refused), from probe P1, as a row field, so the box's placeholder can say it.
- **N9 Start a stopped agent** from the page: a start/restart verb with the CLI twin `obor restart`.
- **N10 Pane size** on `ScreenText` (`cols`, `rows`), so a client picks wrap or fit per screen. Optional.

## Open questions for the owner

1. **Choices read from the screen**: the Answer panel turns the screen's numbered lines into buttons (a best-effort
   reading of what is shown, no per-kind parser; the keypad always works). Recommended. Or keypad only?
2. **Default phone view once Chat exists**: Chat (recommended: nothing moves, the whole session) or Screen?
3. **Interrupt on a phone**: two taps (recommended) or one?
4. **Should serve keep the text of the owner's prompts** in its facts, so History shows them on every device, or only
   their length (today)?
5. **Hide the TUI's own input box and status line on a phone** (N6): worth a per-kind field?
6. **Answering a lane worker's dialog** (a permission prompt) from the page: a key into its pane, no typed text. The
   design allows it; it touches the decision "a lane worker gets screen, interrupt and resume".
7. **The global top bar hidden on the agent page on a phone** (the console header carries back and the switcher): ok?

## Notes

- Tools: the Design canvas and a browser were available. Chrome's window would not go narrower than 500 px, so the
  375 px layout was not seen live; the boards draw it at 390 × 844.
- Concern: the screen as the phone's main view keeps asking for per-TUI fixes (chrome to hide, choices to read, wrap
  versus box art). The chat view (N5) removes most of them; probing P4 early would tell whether it can be the phone's
  default in the same release.
