# Agent control: the owner's console in obor web

Design: https://claude.ai/artifact/GbakVTebp1xTJBcJePRiwW (a private Design canvas with 14 boards: five phone screens
in row 1 (lead working, keyboard open while sending, answering a dialog, a lane worker after an interrupt, switching
agents), then the project page as the way in, the chat view (new data), every state of the control slot, and the
desktop console; row 4 draws the Screen's drawing rules (10-14)). The console has two views: the Terminal ("The
terminal" below), its default, and History. Boards 1-3 and 9 hold for the header, the switcher, the slot and the
layout, with the Terminal where they draw the Screen; board 7 (chat) and boards 10-14 draw nothing the console has.
Where a board differs from the text, the text wins.

## Why the Terminal is the view (owner, after the phone test, 12-07)

A screen the page draws is the pane's text, read once a second: its colours, wraps, hidden input box and dialog marks
are the page's reading of that text, and each CLI release can move them. The Terminal is the pane as the terminal draws it: ghostty's emulator fed by the pane's own byte stream, typed into
directly, with Fit to make the program redraw at a phone's width. The owner tested it on a phone and chose it.

What the design does:

1. **The Terminal is the console's view** on every width, the first tab and the default; History is the other.
2. **The Screen view goes** with everything the page did to a text frame; what still matters comes from the terminal
   itself ("The Screen view's jobs, in the Terminal").
3. **A dialog is answered in the terminal** (owner 12-08: "delete keys-face, it is not worth that complexity"): its
   keys typed, its rows clicked or tapped, as in the terminal app. The page draws no buttons of its own for a dialog
   and reads no screen ("A dialog" under "What the terminal is").
4. **No prompt box on the Terminal view**: the terminal is the input. Under the terminal the slot shows only what the
   terminal cannot do: a stopped agent's Start and a needs-you task's Resume. History keeps the docked slot with the
   prompt box.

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

1. **The agent page is a console**: a full-height terminal with a fixed header, a view switch and a docked control
   slot. The page itself never scrolls; only the terminal (and the box, past five lines) scroll inside. An input is
   always on screen, on every width: the terminal on its view, the prompt box on History.
2. **One control slot, one status line.** The slot holds what the agent takes now: the prompt box (lead, role, drive),
   the Resume box (worker), a line at a dialog ("answer it in the terminal"), or a state card (stopped, control off,
   integrator). Above it a single 18 px line shows the latest outcome; it never stacks. Each outcome either clears itself
   when its cause ends or waits for the owner, by a rule per state (board 8).
3. **Answer a dialog from the page**: in the Terminal, as in the terminal app: its keys typed (the key bar has the
   arrows, Enter, Esc and the digits a phone's keyboard lacks), its rows clicked or tapped where the program takes the
   mouse.
4. **The view is the real terminal**: the pane's own stream in ghostty's emulator, typed into directly, Fit to redraw
   it at a phone's width ("What the terminal is").
5. **Agents are one tap away**: an Agents group in the sidebar, a "Needs you" row and an Agents strip on the project
   page, and a switcher on the agent's name in the console (board 5). Drafts and unresolved sends survive the switch.
6. **History moves to its own view** (Jobs, Briefs, Lines sent, Sessions, Long-running processes, Sent from this page);
   the Terminal takes the console's full width on every screen size.
7. **The page draws no screen**: no text frames, reflow, marks or hidden rows ("The Screen view's jobs, in the
   Terminal").

Everything except the items in "New data and API" is built from what `/api/v1/agents`, the v1 stream, the v1 writes,
`/api/agent`, `/api/projects`, `/api/view` and the terminal's WebSocket serve today.

## What the terminal is

`TermView` (`web/src/ui/TermView.svelte`) is a terminal emulator (ghostty compiled to wasm, `ghostty-web`, loaded only
when the view opens) fed by obor web's WebSocket of the pane (`GET /api/v1/agent/term`, `internal/web/term.go`): a first
paint, then the pane's live bytes, at the pane's own size. herdr and hc stream the pane; Rex is read every 250 ms
until it streams (N20). What the owner types goes into the pane as the bytes a terminal sends, a paste as one
bracketed paste (its newlines no Enter), Shift+Enter and the key bar's newline as a new line in the agent's input,
never a submit.

- **Size**: the pane's own (80-200 columns). Off Fit, a narrow box scrolls sideways, never scaled. **Fit** (a trial
  default, 12-07) is off until the owner turns it on; each browser keeps the choice. It holds the pane at the size
  that fits the box at the terminal's 13 px font while it is on, and again
  when the box settles at a new size (a rotation, the keyboard); off, a lost connection or the
  view closing gives the pane its size back. Its line says what else a Fit moves in the terminal's own window, or why
  the terminal cannot.
- **Scrolling**: the view keeps no scrollback of its own: what it shows is the pane's stream. A wheel or a drag on
  the terminal asks obor web to scroll the pane in the terminal: herdr's own scrollback, every viewer's view with it,
  or the wheel into a full-screen program that takes the mouse (PageUp/PageDown where hc or Rex reads that it takes
  none). While the pane is scrolled back, a "↓ Live" chip at the box's foot returns it to the live screen.
- **Key bar** (the Keys toggle, shown by default on a touch screen): ↑ ↓ ← → Tab Enter ⏎ newline Esc 1-9 Space ^C, one
  press each; a key press keeps the focus, so the phone keyboard stays open.
- **Phone keyboard**: while the terminal has focus the console follows the visual viewport; the box shrinks to the room
  above the keyboard and keeps the cursor's row in view; the view switch hides.
- **Bar** (one line over the box): the connection ("Live", "Connecting…", "Reconnecting…" with the reason: web.control
  off, the pane not found, the stream ended), the view-only line, the red line (a refusal), Fit, Keys and Full screen.
  A lost connection connects again after a pause (1 s, doubling to 10 s) with a fresh first paint.
- **Theme**: the page's tokens (`--sunk` ground, `--fg` text, `--accent` cursor); the programs' own colours as they
  send them.
- **A dialog** (a question, a permission or trust dialog) is answered here: its keys typed (digits, arrows, Enter,
  Esc, Tab, Space, a free-text answer where the role takes text), its rows clicked or tapped where the program takes
  the mouse (Claude's options and tabs). Who may type follows the role table (N21): text where the row has
  `can.prompt` (lead, role, drive); a dialog's keys where it has `can.answer` and the agent waits at a dialog (a lane
  worker and the integrator too). A refused key says why in the bar, in the refusal's words: "ob-l-03 is not at a
  dialog as serve reads it: answer in its terminal". Outside the Terminal, `obor answer <agent> <key>…` presses keys
  from a shell.

### Events, native ghostty and the Terminal view

The Terminal passes events, it adds no behaviour of its own: what the program asked for goes to the program, what
ghostty would hand the OS goes to the browser's equivalent. "Native" is ghostty with herdr in it, on the same pane:
herdr takes ghostty's events and hands them to the pane's program by the modes the program set (herdr keeps them per
pane), or acts on them itself (its scrollback, its selection). Where neither herdr's socket nor ghostty-web 0.4 has
the means, the row says so and the Terminal leaves it. herdr's stream (`terminal session observe`) is base64 ANSI
frames: a full frame of the screen with its size, then increments. Its encoder writes no input modes and no OSC 52
write, and obor reads neither from it; the cursor's shape is in the frames.

| Event | Native | Through obor web | Gap |
|---|---|---|---|
| Mouse press, release, drag (1000/1002/1003, SGR 1006) | herdr hands them to a program that asked, motion where it asked for motion, with the Alt and Ctrl bits; elsewhere herdr selects | the page sends press, release and a drag's moves at the pointer's cell with Alt and Ctrl; obor web hands them on as SGR reports. hc and Rex by the modes the program set; herdr by a guess, as its stream carries no input modes: an agent's pane with no scrollback takes the mouse with motion (Claude Code's fullscreen mode sets 1000, 1002, 1003 and 1006) | herdr's guess: a full-screen program that set no mouse mode gets SGR bytes as text, and a mouse-mode program on a pane with scrollback gets none; while Fit is on, herdr's control session is the only way to know |
| A click on a tab of Claude's question dialog (Colour) | not compared yet | press and release at the tab's cell, as for an option (an option's click picks it; the tab's click did nothing); the one difference known: a program in any-event tracking (1003, as Claude Code sets) gets moves with no button held from ghostty, from the page none | open: if the tab works natively, the hover moves are the first suspect; if not, it is Claude's |
| Wheel | over a program that takes the mouse: wheel reports at the pointer's cell, with the modifiers (a selection the program draws grows with its scroll); elsewhere herdr scrolls its scrollback | the same split: over a program that takes the mouse, wheel reports at the pointer's cell with Alt and Ctrl; elsewhere the pane scrolls in herdr's scrollback (pane.scroll), every viewer's view with it | none past the guess above |
| Alternate scroll (1007) | a program on the alternate screen that takes no mouse gets the wheel as arrow keys | herdr: nothing (its stream carries no modes); Rex: PageUp and PageDown; hc: by its modes | herdr's stream carries no 1007: left; while Fit is on, herdr's control session is its only way out |
| Focus reporting (1004) | `CSI I` and `CSI O` to a program that asked, as the pane gains and loses focus | nothing: the browser's focus does not reach the program | herdr names no focus mode, and a report to a program that did not ask is typed text: left |
| Bracketed paste (2004) | a paste framed where the program set 2004 | the page frames every paste; obor web types it as one text with its newlines (pane.send_input) | none for an agent (each sets 2004) |
| Keyboard (kitty, modifyOtherKeys) | ghostty encodes by the flags the program pushed; herdr encodes again for the pane | ghostty-web encodes the legacy way; obor web reads named keys (Enter, Esc, arrows, Home, End, PageUp, PageDown, Delete and F1-F12, each with Shift, Alt and Ctrl, ctrl+ letters, Alt with a key as one alt+ key) and the terminal encodes them for the pane | herdr's key grammar names F1-F12, the arrows, Tab, Enter, Esc, Backspace and single characters, each with Shift, Alt and Ctrl; Home, End, PageUp, PageDown and Delete have no name there, so herdr refuses them and types nothing (hc and Rex pass the same names) |
| Ctrl+V (an image paste) | ghostty sends `^V`; Claude Code reads the image from the Mac's clipboard itself (⌘V is ghostty's text paste) | the page sends `^V` for Ctrl+V (ghostty-web leaves it to the browser, which on a Mac makes no paste of it); Ctrl+Shift+V and ⌘V stay the browser's paste, one bracketed paste | an image copied on a phone is on the phone's clipboard, not the Mac's: nothing passes it |
| OSC 52 clipboard write (Claude's own copy) | herdr hands it to its window, ghostty to the Mac's clipboard | nothing: ghostty-web 0.4 has no OSC 52 handler, and herdr's frames carry no OSC 52 write (herdr hands its own window the clipboard apart from the screen) | left: no browser clipboard from the pane |
| OSC 8 links | ghostty's hit test; ⌘-click opens | printed `http`/`https` URLs are the page's own text hit test: a click opens a new tab, a tap the link sheet; a program's OSC 8 link opens nothing (ghostty-web 0.4's `getHyperlinkUri` returns no URI); while the program takes the mouse a click is the program's | left: OSC 8 links do not open from the pane |
| Cursor shape and visibility | drawn by ghostty | drawn by ghostty-web as the stream sets them (herdr's frames draw the cursor and its shape) | none known |
| Title | herdr sets ghostty's window title (its own, not the pane's) | the page's own title | none: native shows herdr's title, not the program's |
| Bell | herdr marks the pane | none | left: herdr's status reaches the page as the row's status |

## Structure

### Routes

`#/a/<project>/<agent>` is the console on its default view, the Terminal. `#/a/<project>/<agent>/history` selects
History, so "full brief on ob-designer →" links land there; any other view word (`…/term`, `…/screen`, `…/chat`)
opens the Terminal. One page component; the view is a part of the route, never a remount of the console's state.

### Getting there (board 6, sidebar on board 9)

- **Sidebar**: under the shown project, after Setup / Tasks / Docs, an **Agents** group: the **Lead** item, then
  every other agent of the project that needs the owner now. The lead item is always there: a status dot, the word
  while the lead waits ("dialog", "waits"); it opens the lead's console. Agents that need nothing are reached from the
  project page, the console's switcher and the jump box. The project row's badge counts needs-you plus waiting
  agents, amber when only agents wait. On a phone the sidebar is the menu drawer it is today.
- **Needs-you agents in the sidebar** (owner, 12-07):
  - **Who**: each agent of the project other than the lead (a role agent or a lane worker) while its pane is
    `blocked` at a dialog: the projects list's `waiting` entries with `blocked` (`blockedOf`), the same state
    Fleet's needs-you pill and the badge count. A recorded wait with no dialog ("waiting for you") is not listed.
    It drops out at the first projects read that no longer lists it (the dialog answered or closed, here or in its
    terminal); the page you are on stays open.
  - **Label**: the needs-you dot, the agent's name in mono, then a short why in `--muted`: "question" (a question
    it asked, N12), "permission", "trust", else "dialog" (N18's `at`). Long names truncate,
    the why stays. Its title is the Fleet chip's (`waitingTitle`): role and lane, the pane's note, how long it waits.
    Example: `● ob-l-03 · question`, `● ob-reviewer · permission`.
  - **Order**: under Lead, longest waiting first (`since`), then by name, so a new one joins at the end and the
    others never move.
  - **Click**: the agent's console (`href.agent`), on its Terminal, where the dialog is answered. The item is `on`
    while that console shows; on a phone the drawer closes as for any item.
  - **Several projects**: each project lists its own under its own row, in the sidebar's project order. The shown
    project lists them in its Agents group as above. A project that is not shown lists only its needs-you agents,
    straight under its row (no Setup / Tasks / Docs, no group label), its lead among them when the lead is blocked
    ("Lead · question"); a click opens that project's agent console and so shows that project. More than 5 in one
    project: the first 5, then "+3 more", which opens the project page's Needs you.
  - **Data**: `/api/projects`' `waiting` (already read for every project on every page), so no feed is held for
    projects that are not shown; the shown project's Lead item keeps reading the list feed.
- **Project page**: "Needs you" gets a row per waiting agent (the projects list's `waiting`: agent, role, lane, since,
  note) with **Answer** (opens the console on its Terminal) or **Resume** for an interrupted worker (N2). Under it an
  **Agents** strip: one row of cards, sideways on a phone, waiting first, then working, then idle; "all agents →"
  opens the switcher.
- **Fleet**: the waiting chips (`Fleet.svelte`) stay and open the console.
- **Anywhere else**: every agent link, ⌘K jump with an agent name, and any notification point at the console URL.
  The tab title starts with the count of what waits ("(2) obor-kit · obor") while the page is open, from the projects
  list; a phone push is the app's job (N7).

### The console (boards 1, 2, 9, with the Terminal where they draw the Screen)

The page never scrolls: on the Terminal view the terminal's box is the scroll area (both ways while Fit is off), on
History the History pane (plus the sidebar's and the prompt box's own scroll when their content
overflows).

Regions, top to bottom, filling the viewport (`100dvh`, following `visualViewport` when the keyboard opens):

1. **Header** (phone 60 px, the global top bar hidden on this route under 700 px): back to the project, the agent's
   name as a button with a status dot (opens the switcher; a badge counts other agents waiting), and one status line
   under it: role class, task chip for a lane agent, the status in words with its age ("working 2m", "waiting for you
   40s", "idle", "not running"). Right: **Interrupt** while it can (`can.interrupt` and the agent works or waits); no
   ⋯ menu. Desktop: crumbs and jump box stay; the console head is the name, status, view switch and Interrupt.
2. **View switch**: **Terminal** · History (count). Terminal is the default on every width. The switch hides while the
   phone keyboard is open. A dialog changes no view: it is answered in the Terminal; on History the slot says so.
3. **The view**: the Terminal (its bar, the box, the key bar) fills the rest. History: the agent's sections.
4. **Strips** that sit between header and view only while true: serve down, "You interrupted it 3m ago: it waits for
   your word" (worker, N2).
5. **Control slot**: on History, docked at the bottom: the status line (fixed 18 px) and one control (below). On the
   Terminal view the slot is hidden except for a stopped agent's Start and a needs-you task's Resume, which show under
   the terminal with their status line (the table below).

Desktop (board 9): sidebar · console; the Terminal spans the console's full width. The agent's facts are in the header, the rest in History.

### The control slot: which control

| Agent | State | Control (History) | On the Terminal view |
|---|---|---|---|
| lead, role, drive | idle, working | prompt box, placeholder "Prompt ob-lead — typed into its pane as yours" | none: the terminal is the input |
| any | blocked (waiting at a dialog) | one line: "Waiting at a dialog (its note): answer it in the terminal." (with the Setup link while web control is off); the prompt draft is kept and comes back after | none: answered in the terminal |
| worker | working | "Resume T-1795…" button; opens the Resume box | none |
| worker | waits on the owner (N2, or interrupted from this page: the row's `waits`) | "Resume T-1795…" button; opens the Resume box | the same, under the terminal |
| integrator | any | one line: takes its work from serve, `obor resume` its task | none |
| lead, role | stopped, no pane | "ob-advisor is not running" and its CLI twin (`obor restart ob-advisor`), Start (Start fresh after a `no_session` refusal) | the same card with Start, under the terminal; the terminal's own line in its box |
| worker, integrator | stopped, no pane | one line: serve starts it (a worker's `obor resume` its task) | none: the terminal's own line in its box |
| any | `can.*` all false, web.control off | one line, link to Setup → Web | none: the terminal's own line in its box (the WebSocket refuses) |

**Prompt box** (board 1, 2): one line tall at rest, grows to five lines, then scrolls inside; nothing sits under it.
Send is a 44 px icon button at the thumb on a phone, a labelled button on desktop; ⌘/Ctrl+Enter sends. The byte count
shows only past 80 % of `prompt_max` (and then in the status line). While a send is pending the box is read-only and
keeps its text.

**Resume box** (board 4): "Resume T-1795 — your word goes on the task (obor resume)"; the line under it says a worker
takes no typed prompt.

### The prompt box and the Terminal

The Terminal view has no prompt box: the terminal is the input (typed text, a bracketed paste, Shift+Enter for a new
line, Enter to send), and a box under a terminal you can type into would be a second input for the same prompt line.
On History the slot keeps the prompt box as "The control slot" has it, with its draft, call ids and
outcomes; its draft stays in the store while the owner is on the Terminal. History's "Sent from this page" lists what
the prompt box, Interrupt, Resume and Start sent; what is typed in the terminal is keys, as in the terminal
app, and is not listed.

### The Screen view's jobs, in the Terminal

| The Screen view | In the Terminal |
|---|---|
| text frames: the stream's `screen`, one a second, drawn from its rows | the pane's byte stream drawn by ghostty: the colours, styles and cursor the terminal app shows |
| reflow and wrap | Fit: the program redraws at the box's width; off, the box scrolls sideways |
| the dialog's amber line mark | the dialog as the agent drew it |
| the input box and status rows hidden (`chrome`), the foot bar and its draft quote | nothing hidden: the TUI's input box is where the owner types |
| links: the phone's link sheet, the desktop's new tab | printed `http`/`https` URLs are links, from the page's own text hit test: a click opens a new tab, a tap on a phone opens `LinkSheet` first; a program's OSC 8 link opens nothing; without a link, text is copied by selecting |
| "Live ↓ · 4 updates": hold while scrolled up | the pane's view in the terminal holds where it was scrolled to; "↓ Live" goes back |
| "more" (200 lines as text) | the pane's scrollback in the terminal (herdr's) |
| copying the screen | selecting in the terminal (the screen route's `?lines=` text read stays for the CLI) |
| the stale chip, "Nothing read yet" | the bar's connection line |
| stopped: the last read, dimmed, under the card | the stopped card in the terminal's place (no pane, no stream) |
| the dialog's choices read from the screen's rows | the dialog as the agent drew it, answered in the terminal; the page reads no screen (its stream sends the status alone, `want=status`) |

### Switching agents (board 5)

The name in the header opens a sheet (phone, a Drawer) or a popover (desktop): a filter ("Filter agents, or any
project"), then groups: Waiting for you, Lead and roles, Lanes (free lanes as plain rows), Other projects (with their
needs-you counts). Stopped agents fold under "+ n more". Picking one replaces the console's agent in place: the
stream changes, the view stays, drafts stay.

## States and outcomes over time (board 8, the owner's addendum)

The rule: **one status line, newest wins; a message tied to the agent's state clears itself when that state ends; only
a send that may have landed waits for the owner.** Settled sends go to "Sent from this page" (History) for
this page's life.

| State | Shown | Goes away when |
|---|---|---|
| pending | "Sending to ob-lead…", box read-only | serve answers |
| done | "Typed into its pane · 14:43" | the status turns to working, or after 10 s; the box empties only if unedited |
| indeterminate | "No answer yet: it may have landed. Asking serve again…" | the page re-asks with the same call id every 5 s for 30 s (serve gives its first answer, never a second send); after that it waits: Ask again / Discard |
| refused `blocked` | the slot's dialog line takes its place | the status is no longer blocked: refusal dropped, draft back, Send live |
| refused `stopped`, `not_identified` | the stopped card | a status with a pane comes back |
| refused `disabled` | the control-off line | the row's `can` turns on (the stream reloads config each poll) |
| refused `serve_down` | strip under the header, Send held with the reason | serve answers again |
| `too_long` | live in the status line while typing | the text is under the limit (never sent) |
| refused `worker`, `integrator`, `no_agent` | the status line, with Dismiss | Dismiss (these come only from a race: the page shows the right control by role) |
| interrupt | two taps on a phone ("Tap again to interrupt", 3 s), one click on desktop; "Turn ended · 14:45" | the next status |
| stale status | the header's status chip | that read's next event |
| terminal connection | the terminal bar's line ("Reconnecting…" and why) | the stream is live again |
| typing refused (the role table, a walk of serve's runs) | the terminal bar's red line, in the refusal's words | the next key typed, or 5 s |

Drafts are kept per target in every state; a resume draft whose task ended shows in History with "not sent" or "may
have been sent", as today's `endedLabel` words it, not in the slot.

## Worker versus lead, role and drive

- **Lead, role, drive**: the terminal (text and keys, a dialog's too), the prompt box on History, Interrupt. The drive agent's status line reads "drive · L-02".
- **Lane worker**: the terminal (keys only, while it waits at a dialog: a worker can wait at a permission dialog too;
  answering it is a key into its pane, never typed text), Interrupt, Resume. Header shows the task
  chip and lane; a link to the task's spec sits on the view switch row.
- **Integrator**: the terminal, a dialog's keys while it waits at one and view only elsewhere; no Interrupt; the line.

## Components and data

| Component | File | Shows | Reads |
|---|---|---|---|
| Console page | `web/src/pages/Agent.svelte` | header, view switch, view, slot | v1 stream (`followAgent`), `/api/agent` (History) |
| AgentHeader (new) | `web/src/ui/AgentHeader.svelte` | name + switcher button, status line, Interrupt (two-tap) | stream `status` (`AgentRow`: role, task, status, note, since, can) |
| AgentPicker (new) | `web/src/ui/AgentPicker.svelte` | grouped agents, filter, other projects | `/api/v1/agents?project=` (polled while open; N3 for a stream), `/api/projects` (`waiting`, `needs_you`) |
| TermView | `web/src/ui/TermView.svelte` | the terminal: bar (connection, the view-only line, the red line, Fit, Keys, Full screen), the box (ghostty-web, the pane's stream, "↓ Live"), the key bar | the terminal's WebSocket (`/api/v1/agent/term`: paint, bytes, fit, end, error) |
| term | `web/src/lib/term.ts` | the WebSocket's messages, Fit's size and refit, the key bar, a paste's frame, the cursor's scroll | (pure functions, table-tested) |
| LinkSheet | `web/src/ui/LinkSheet.svelte` | the phone's link sheet: its text, the URL, Open, Copy, Cancel | the tapped link, from ghostty-web's link hit test |
| ControlSlot (new, from AgentSession) | `web/src/ui/ControlSlot.svelte` | status line + the one control (History); on the Terminal view only Start and a needs-you task's Resume, under the terminal | `AgentRow`, the page's Writes |
| PromptBox | `web/src/ui/PromptBox.svelte` | the box | `prompt_max` |
| Writes store | `web/src/lib/writes.ts` (the rules) + `web/src/lib/writes.svelte.ts` (the store) | drafts, sends, settle rules, re-ask | v1 writes |
| History view | `web/src/pages/Agent.svelte` (moved sections) | Jobs, Briefs, Lines sent, Sessions, processes, Sent from this page | `/api/agent`; N4 for sends across reloads |
| Sidebar Lead item | `web/src/App.svelte` | the shown project's lead | `/api/v1/agents?project=` |
| Needs you rows, Agents strip | `web/src/pages/Project.svelte` | waiting agents, running agents | `/api/projects` `waiting`, `/api/v1/agents` |

UI SDK parts, styled over `web.css` from `data-slot` and state attributes: Tabs (view switch), Drawer (phone switcher),
Popover (desktop switcher), Textarea (box), Button (all buttons, the Fit and Keys toggles, the key bar),
Drawer (phone link sheet), Toast not used (the status line is the one place).
No new page colour: amber is `--wait`, the selected choice `--accent`; one size token, `--ui-touch: 44px`, in
`app.css`'s map. The terminal's theme comes from the page's tokens (`--sunk`, `--fg`, `--accent`); the programs'
colours are their own.

## Change list by file

- `web/src/pages/Agent.svelte`: the console layout (a viewport-height grid: header, strips, view, slot; the page does
  not scroll); the "Session" section and the page head go; Jobs, Briefs, Lines sent, Sessions and Long-running
  processes move unchanged into the History view; the Terminal spans the console's full width. Keeps: `Live` on
  `/api/agent`, `followAgent`, `writeTo`.
- `web/src/ui/AgentSession.svelte`: split into `AgentHeader.svelte` and `ControlSlot.svelte`; the stacked `outcome`
  snippet, `others` and `ended` go (status line + History). Keeps: the role rules (`SWITCHED`, worker → resume), the
  held/pending logic.
- `web/src/pages/Agent.svelte` (the Terminal): the view switch is Terminal · History, Terminal the default on every
  width (any other view word in the route opens it). On the Terminal view the slot shows only Start and a needs-you
  Resume, under the terminal. History keeps the slot at the bottom. The stream is asked for the status alone
  (`want=status`).
- `web/src/ui/TermView.svelte`: the "↓ Live" chip while scrolled up in the scrollback; the
  `--accent` outline on the side that takes the keys; the bar's red line for N21's refusals; links through
  ghostty-web's link hit test (desktop: a new tab, the URL as title; phone: `LinkSheet`), after a live check that it
  has one; the stopped card and the control-off line in the box's place. Keeps: the WebSocket, Fit, the key bar,
  the paste and Shift+Enter frames, the phone keyboard handling, ghostty loaded only when the view opens.
- `web/src/ui/AgentHeader.svelte`: no ⋯ menu; copying is the terminal's own selection.
- `web/vite.config.ts`: ghostty-web as its own chunk, fetched only by the Terminal view (BACKLOG: the inlined bundle
  grows every page load from 231 KB to 418 KB gzip).
- `web/src/ui/PromptBox.svelte`: compact variant (one line at rest, max five, icon Send under 700 px), count only near
  the limit, the "why" text moves to the slot's status line. Keeps: bytes check, ⌘/Ctrl+Enter, bindable text, never
  empties itself.
- `web/src/ui/AgentPicker.svelte` (new).
- `web/src/client/session.ts`: `settle(writes, row, stale)`: drops a refusal whose cause ended (by the table above) and
  a done send on working or after 10 s; the re-ask loop for indeterminate (same call id, bounded); a settled-sends list;
  `refusalText("blocked")` says to answer in the terminal. Keeps: `Target`, `begin`/`finish`/`dismiss`, call ids.
- `web/src/lib/writes.svelte.ts` (new): the Writes held per project above the page (switching agents keeps drafts and
  unresolved sends), mirrored to `sessionStorage` for a reload (read and write in try/catch; the page works without it).
- `web/src/lib/route.ts`: the agent route's optional view (`history`; any other word is the Terminal); `href.agent(p, a, view?)`.
- `web/src/App.svelte`: the sidebar's Lead item under the shown project, then its needs-you agents (from the projects
  list's `blockedOf`, the lead left out), and under any other project row its needs-you agents alone, lead included,
  as "Needs-you agents in the sidebar" has them (order by `since`, at most 5 and "+N more", the why word, the title
  from `waitingTitle`); the project badge counts waiting agents; the global top bar hidden on the agent route under
  700 px; the waiting count in `document.title`.
- `web/src/lib/fleet.ts`: a pure helper for the sidebar's needs-you list of a project (blocked, ordered, capped, the
  lead kept or left out) and the why word (N18's `at`, else "dialog"); tests by table.
- `internal/web/web.go`: N18's `at` on each `waiting` entry; `web/src/client/types.ts` gains `Waiting.at`.
- `web/src/pages/Project.svelte`: waiting agents in "Needs you" (Answer / Resume), the Agents strip.
- `web/src/pages/Fleet.svelte`: waiting chips keep their link; their label says "Answer".
- `web/src/lib/format.ts`: `agentStatusText("blocked")` reads "waiting for you".
- `web/src/app.css`: `--ui-touch`; the console's grid uses `100dvh` (with a `--vvh` set from `visualViewport` while a
  box or the terminal has focus).


## New data and API (separate items, for the advisor)

- **N1 Answer a dialog.** In the Terminal, by the role table (N21); in a shell, `obor answer <agent> <key>…`.
  `can.answer` is true for the lead, role, drive and worker agents and the integrator when web.control is on: the
  Terminal takes a dialog's keys from it while it waits at one.
- **N2 Waits on the owner.** `AgentRow` gains why it waits when serve knows: `waits: "owner"` with `since` for an
  interrupted worker (T-1795's state) and for the lead's owner-wait, so the header and the Needs you row say it and the
  worker's Resume box opens.
- **N3 Agents across projects and as a stream.** `GET /api/v1/agents` without `project` (every project's rows) and a
  list stream, so the sidebar, switcher and the app need not poll each project.
- **N4 Owner sends as history.** The owner-prompt facts serve records (`event.OwnerPrompt`: to, pane, length, source,
  call) and the interrupt and resume facts, per agent, on `/api/agent` or `GET /api/v1/agent/sent`: "Sent from this
  page" across reloads and devices. The text is not in the fact (length only), so History shows a send's length and
  time on other devices.
- **N5 Messages.** A kind call `Messages(tail)` → neutral `{role, text, at, tool}`, a stream `message` event, and
  `can.messages`; per kind, OpenCode's source unknown (probe P4). No view of the page reads it.
- **N7 Attention feed.** `GET /api/v1/attention` (+ stream): needs-you items and waiting agents across projects, with
  the console URL of each; what the app pushes as notifications and the page counts in its title.
- **N8 Prompt while working.** Per kind, what a typed prompt does while the agent works (queued for after the turn,
  typed into the live input, refused), from probe P1, as a row field, so the box's placeholder can say it.
- **N9 Start a stopped agent** from the page: a start/restart verb with the CLI twin `obor restart`.
- **N12 The agent's question.** Serve holds the question an agent asked through its own
  tool, as its hook or plugin posts it (`docs/research/question-hooks.md`: Claude `PreToolUse` on `AskUserQuestion`,
  OpenCode's `execute.before` on `question`, agy's `ask_question`), keyed by agent and the CLI's call id. The hook
  posts and exits; the dialog draws in the terminal. Serve keeps its held questions in memory only (no state file): a
  restarted serve holds none. The sidebar's why word (N18) and the owner's notices read it; the console does not.
- **N18 What a blocked agent waits at.** `/api/projects`' `waiting` entries gain `at: "question" | "permission" |
  "trust" | "dialog"` for a blocked agent, from what serve already holds (no screen read per agent): `question` for
  a proven held question (N12), else the note's type (`agents.DialogOf`: `permission`, `trust`), else `dialog`. The
  sidebar's why word and the Fleet chip's title read it.
- **N20 Rex streamed.** The terminal's WebSocket on Rex streams the pane instead of reading it every 250 ms; needs
  `rex.data.terminal.v1`'s format or `rex block stream`, missing in rex 1.0.1 (BACKLOG).
- **N21 Typing by the role table, one writer at a time.** The terminal's WebSocket (`internal/web/term.go`) takes
  typed text only where the row has `can.prompt`, keys (Enter, Esc, arrows, Tab, digits, Space) only where it has
  `can.answer` and the agent waits at a dialog; a refusal is the existing `{"type":"error"}` message with the words the
  bar shows. While a walk of serve's runs on that pane (an `obor answer` action), typed bytes are refused, not queued.

## Open questions for the owner

1. **A prompt box on the Terminal view**: none, the terminal being the input (as designed), or a one-line box under
   the terminal for long prompts and the phone's dictation? Two inputs for one prompt line is the cost.

Answered (trial default): needs-you agents of projects that are not shown are listed under their own project row.

## Notes

- The Terminal was looked at live on http://100.67.51.2:8788 (obor-kit, `ob-lead`, idle) on desktop: the Terminal tab
  with its bar (Live, Fit, Keys) and the slot hidden, the Screen tab with its hidden-input bar and the prompt box. The
  narrow window could not be seen: the browser window would not resize, and the page refuses to load in a frame; the
  phone layout is from `TermView.svelte`, `Agent.svelte` and the owner's phone test.
- Not checked: how the terminal's scrollback behaves while output streams in (follow at the bottom, hold when
  scrolled up).
