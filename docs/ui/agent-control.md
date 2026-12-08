# Agent control: the owner's console in obor web

Design: https://claude.ai/artifact/GbakVTebp1xTJBcJePRiwW (a private Design canvas with 14 boards: five phone screens
in row 1 (lead working, keyboard open while sending, answering a dialog, a lane worker after an interrupt, switching
agents), then the project page as the way in, the chat view (new data), every state of the control slot, and the
desktop console; row 4 draws the Screen's drawing rules (10-14)). The console has two views: the Terminal ("The
terminal" below), its default, and History. Boards 1-3 and 9 hold for the header, the switcher, the slot and the
layout, with the Terminal where they draw the Screen; board 7 (chat) and boards 10-14 draw nothing the console has.
Where a board differs from the text, the text wins.

Answer panel: https://claude.ai/artifact/LKRFQ4qUBd2BBgNpCbtyZn (a private Design canvas with 5 boards). The design is
on B, the keys face (B1 a several-question dialog, B2 a permission dialog, B3 Codex's question), and E3-E6 (the
question closed in the terminal, answered from another page, the free-text row, a dialog with nothing read, the height
rule). Boards A, C, D, E1 and E2 draw an all-at-once form and a hook that holds the question away from the terminal;
the design has neither. Where a board's words differ from the section "Answer panel" below, the section wins. No board
draws the keys face docked to the Terminal: "The keys face with the terminal" is the text alone.

## Why the Terminal is the view (owner, after the phone test, 12-07)

A screen the page draws is the pane's text, read once a second: its colours, wraps, hidden input box and dialog marks
are the page's reading of that text, and each CLI release can move them. The Terminal is the pane as the terminal draws it: ghostty's emulator fed by the pane's own byte stream, typed into
directly, with Fit to make the program redraw at a phone's width. The owner tested it on a phone and chose it.

What the design does:

1. **The Terminal is the console's view** on every width, the first tab and the default; History is the other.
2. **The Screen view goes** with everything the page did to a text frame; what still matters comes from the terminal
   itself or from the keys face ("The Screen view's jobs, in the Terminal").
3. **The keys face docks to the terminal while an agent waits** (the owner decides it after a phone check: docked, or
   deleted; until then the Terminal shows no keys face and a dialog is answered in the terminal): beside it on a wide
   console, under it on a phone, so the real dialog and the big buttons show together. It collapses to one bar, and
   gives its room to the phone keyboard while the owner types in the terminal.
4. **One dialog, two inputs**: the terminal and the keys face type into the same pane, one writer at a time, and the
   keys face reads the pane after every key from either side.
5. **No prompt box on the Terminal view**: the terminal is the input. Under the terminal the slot shows only what the
   terminal cannot do: a stopped agent's Start and a needs-you task's Resume. History keeps the docked slot with the
   prompt box.

## Why the Answer panel is rebuilt (owner trial 4, 12-06)

What the owner hit on the trial build:

1. **The keypad showed instead of the form**, and the form shows only while the terminal's first question is untouched,
   so any key press in the terminal loses it for good.
2. **A several-question dialog has no Submit on the keypad**: Down to the Submit row, Enter, then Enter on the Review
   tab's "Submit answers". The owner ended on "Chat about this" by accident.
3. **Tapping the free-text choice's digit typed "4444"** into that row: in Claude's dialog a digit on the free row is
   text.
4. **The panel jumps on every ↑ ↓**: the choice list is re-read from the screen each frame, and a frame mid-repaint
   reads fewer rows or none.

What the design changes:

1. **The terminal always shows the question, and every kind answers by keys, on one panel.** The Answer panel is the
   keys face for every agent and every dialog (owner 12-07). Claude, OpenCode and agy post their question to serve and
   draw their dialog; the keys face shows the posted descriptions and headers on its choices and steps.
2. **The keys face answers a whole dialog**: Back, Next and **Submit answers** are actions serve turns into each kind's
   keys; the free-text row is a field that never presses its digit; "Chat about this" and the raw keys sit under More
   keys.
3. **Nothing jumps**: the panel keeps its height for the dialog's life, its choices are keyed by step and digit and
   take their words from the posted question (or serve's first read of the step), a repaint changes only ticks and the
   highlight, and a frame that loses the dialog is ignored for 2 s.
4. **The owner sees the answer land**: the press line while the keys go in, the dialog moving on the screen, then the
   prompt box and a status line that says how the dialog ended ("Submitted", "Closed in the terminal", "Answered from
   another page").

## Why the keys face moves on by Enter (owner trial 5, 12-07)

What the owner hit on the keys face:

1. **A multi-select moves on differently from a single choice**: a single choice moves on by its choice or Enter, a
   multi-select needs Next.
2. **After an own answer it was unclear how to go on**: Send was needed, and after Send the page's Right typed into
   the terminal's text row instead of moving on.
3. **Right skipped a question and Submit sent the dialog without it** (4 questions, Right on the first).
4. **The panel outlived its dialog**: the agent had finished and the keys face still said "Waiting at a question ·
   2 of 5" with old ticks.

What the design changes (the keys face below):

1. **Enter moves on everywhere**: on an unanswered single choice it picks the highlighted row (which moves on, as in
   the terminal); on an answered one, and on a multi-select, it is Next, and Space or a tap toggles a row. The page's
   ← → Enter are the back, next and submit actions, never raw keys.
2. **An own answer is an answer**: Enter or Send takes the text and moves to the next question, single or
   multi-select; More keys is live in every state, so no state leaves the owner without a key.
3. **Every action that would close the dialog checks every question first**: "Season has no answer yet" with Go to
   Season, nothing sent.
4. **The keys face goes when the agent stops waiting**, its ticks and step with it.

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
   the Resume box (worker), the Answer panel (any agent at a dialog), or a state card (stopped, control off,
   integrator). Above it a single 18 px line shows the latest outcome; it never stacks. Each outcome either clears itself
   when its cause ends or waits for the owner, by a rule per state (board 8).
3. **Answer a dialog from the page** (board 3; Answer panel boards B, E3-E6): the terminal shows the dialog and the
   keys face docks beside or under it, for every dialog: the choices as big buttons (with the descriptions of a
   question the agent posted), Back, Next and Submit answers, and the raw keys under More keys. The question stays in
   the terminal; each action goes into its dialog as keys, typed by serve.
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
  when the box settles at a new size (a rotation, the keyboard, the keys face docking); off, a lost connection or the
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

### Events, native ghostty and the Terminal view

The Terminal passes events, it adds no behaviour of its own: what the program asked for goes to the program, what
ghostty would hand the OS goes to the browser's equivalent. "Native" is ghostty with herdr in it, on the same pane:
herdr takes ghostty's events and hands them to the pane's program by the modes the program set (herdr keeps them per
pane), or acts on them itself (its scrollback, its selection). Where neither herdr's socket nor ghostty-web 0.4 has
the means, the row says so and the Terminal leaves it. herdr's stream (`terminal session observe`) is documented as
base64 ANSI frames, a full frame of the screen with its size, then increments; whether a frame sets the pane's modes
or carries an OSC 52 write is not documented and obor reads neither from it: "unknown" below.

| Event | Native | Through obor web | Gap |
|---|---|---|---|
| Mouse press, release, drag (1000/1002/1003, SGR 1006) | herdr hands them to a program that asked, motion where it asked for motion, with the Alt and Ctrl bits; elsewhere herdr selects | the page sends press, release and a drag's moves at the pointer's cell with Alt and Ctrl; obor web hands them on as SGR reports. hc and Rex by the modes the program set; herdr by a guess, as its socket names no mouse mode (its stream's modes: unknown): an agent's pane with no scrollback takes the mouse with motion (Claude Code's fullscreen mode sets 1000, 1002, 1003 and 1006) | herdr's guess: a full-screen program that set no mouse mode gets SGR bytes as text, and a mouse-mode program on a pane with scrollback gets none |
| A click on a tab of Claude's question dialog (Colour) | not compared yet | press and release at the tab's cell, as for an option (an option's click picks it; the tab's click did nothing); the one difference known: a program in any-event tracking (1003, as Claude Code sets) gets moves with no button held from ghostty, from the page none | open: if the tab works natively, the hover moves are the first suspect; if not, it is Claude's |
| Wheel | over a program that takes the mouse: wheel reports at the pointer's cell, with the modifiers (a selection the program draws grows with its scroll); elsewhere herdr scrolls its scrollback | the same split: over a program that takes the mouse, wheel reports at the pointer's cell with Alt and Ctrl; elsewhere the pane scrolls in herdr's scrollback (pane.scroll), every viewer's view with it | none past the guess above |
| Alternate scroll (1007) | a program on the alternate screen that takes no mouse gets the wheel as arrow keys | herdr: nothing (no mode to tell; its stream's: unknown); Rex: PageUp and PageDown; hc: by its modes | herdr names no 1007: left |
| Focus reporting (1004) | `CSI I` and `CSI O` to a program that asked, as the pane gains and loses focus | nothing: the browser's focus does not reach the program | herdr names no focus mode, and a report to a program that did not ask is typed text: left |
| Bracketed paste (2004) | a paste framed where the program set 2004 | the page frames every paste; obor web types it as one text with its newlines (pane.send_input) | none for an agent (each sets 2004) |
| Keyboard (kitty, modifyOtherKeys) | ghostty encodes by the flags the program pushed; herdr encodes again for the pane | ghostty-web encodes the legacy way; obor web reads named keys (Enter, Esc, arrows, ctrl+ letters, Alt with a key as one alt+ key) and the terminal encodes them for the pane | keys obor has no name for (F-keys, Ctrl or Alt with an arrow) are dropped |
| Ctrl+V (an image paste) | ghostty sends `^V`; Claude Code reads the image from the Mac's clipboard itself (⌘V is ghostty's text paste) | the page sends `^V` for Ctrl+V (ghostty-web leaves it to the browser, which on a Mac makes no paste of it); Ctrl+Shift+V and ⌘V stay the browser's paste, one bracketed paste | an image copied on a phone is on the phone's clipboard, not the Mac's: nothing passes it |
| OSC 52 clipboard write (Claude's own copy) | herdr hands it to its window, ghostty to the Mac's clipboard | nothing: ghostty-web 0.4 has no OSC 52 handler, and whether herdr's stream carries the write is unknown (herdr hands its own window the clipboard apart from the screen) | left: no browser clipboard from the pane |
| OSC 8 links | ghostty's hit test; ⌘-click opens | printed `http`/`https` URLs are the page's own text hit test: a click opens a new tab, a tap the link sheet; a program's OSC 8 link opens nothing (ghostty-web 0.4's `getHyperlinkUri` returns no URI); while the program takes the mouse a click is the program's | left: OSC 8 links do not open from the pane |
| Cursor shape and visibility | drawn by ghostty | drawn by ghostty-web as the stream sets them (herdr's frames draw the cursor; a shape: unknown) | none known |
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
  - **Click**: the agent's console (`href.agent`), where the control slot shows its Answer panel because it is
    blocked (the keys face). The item is `on` while that console shows; on a phone the drawer
    closes as for any item.
  - **Several projects**: each project lists its own under its own row, in the sidebar's project order. The shown
    project lists them in its Agents group as above. A project that is not shown lists only its needs-you agents,
    straight under its row (no Setup / Tasks / Docs, no group label), its lead among them when the lead is blocked
    ("Lead · question"); a click opens that project's agent console and so shows that project. More than 5 in one
    project: the first 5, then "+3 more", which opens the project page's Needs you.
  - **Data**: `/api/projects`' `waiting` (already read for every project on every page), so no feed is held for
    projects that are not shown; the shown project's Lead item keeps reading the list feed.
- **Project page**: "Needs you" gets a row per waiting agent (the projects list's `waiting`: agent, role, lane, since,
  note) with **Answer** (opens the console, Answer panel up) or **Resume** for an interrupted worker (N2). Under it an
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
   phone keyboard is open. A dialog changes no view: on the Terminal it is answered in the terminal, on History the
   slot shows the keys face.
3. **The view**: the Terminal (its bar, the box, the key bar) fills the rest. History: the agent's sections.
4. **Strips** that sit between header and view only while true: serve down, "You interrupted it 3m ago: it waits for
   your word" (worker, N2).
5. **Control slot**: on History, docked at the bottom: the status line (fixed 18 px) and one control (below). On the
   Terminal view the slot is hidden except for a stopped agent's Start and a needs-you task's Resume, which show under
   the terminal with their status line (the table below).

Desktop (board 9): sidebar · console; the Terminal spans the console's full width, the keys face a column at its right
while the agent waits. The agent's facts are in the header, the rest in History.

### The control slot: which control

| Agent | State | Control (History) | On the Terminal view |
|---|---|---|---|
| lead, role, drive | idle, working | prompt box, placeholder "Prompt ob-lead — typed into its pane as yours" | none: the terminal is the input |
| any | blocked (waiting at a dialog) | Answer panel (the keys face); the prompt draft is kept and comes back after | none: answered in the terminal (the keys face's dock waits on the owner's decision) |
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

**Answer panel** (the Answer panel boards B, E3-E6) is the **keys face**, the one way to answer on the web, for every
agent and every dialog. The slot holds it while the status is `blocked`. The terminal always shows the agent's
question: Claude, OpenCode and agy post their question to serve and draw their dialog in the pane, so the pane reads
`blocked` on every terminal, and each action of the page goes into that dialog as keys, typed by serve.

| The agent waits at | Kinds | The keys face reads |
|---|---|---|
| a question it posted, serve holds the post | claude, opencode, agy | serve's read of each step (N15), the posted options' descriptions under its choices and the posted headers on its steps (N12) (B1) |
| a question whose post serve does not hold (a session started before the hook, a post lost) | claude, opencode, agy | serve's read alone: labels, no descriptions (B1) |
| a question | codex | serve's read of its choices (N19), no action bar (B3) |
| a permission or trust dialog, or anything with no structured question | any | serve's read of its choices (N19) (B2); nothing read: the keypad alone (E6) |
| nothing: pi draws no dialog | pi | (none) |

Every answer goes in as keys: the keys face's actions (N16), single keys under More keys (N1). The header's status is
the blocked one ("waiting for you 40s") in every row, and Needs you, the project badge, the tab title and the attention
feed count it as they count any blocked agent.

#### The keys face (B1-B3, E5, E6)

Top to bottom, each region at a fixed height (E, the height rule):

1. **Head** (24-32 px): "Waiting at a question · 2 of 2" (the step from serve's read; no "of" for one step) or
   "Waiting at a dialog" with the terminal's note ("permission · Bash: make test"). No other control.
2. **Reason line**, only with a reason (a refusal such as `unanswered`, a `partial` or `mismatch` reply, a box open in
   the terminal), in `--fg-2`.
3. **Step strip** (28 px, several questions only): a chip per step from serve's read, its label the dialog's tab label,
   else the posted question's `header` where serve holds the post, else "Question 2"; "✓" on answered ones, "–" in
   `--wait` on a step known to have no answer (N15 `answered: false`) only when it lies before the step shown or an
   `unanswered` refusal named it (a fresh dialog's steps ahead stay plain), plain where serve cannot tell, the current
   one outlined in `--accent`, the last step as the dialog names it ("Submit", "Review"). It shows, never presses.
4. **Choices**, one column, a 48 px row per numbered choice of the current step:
   - **Words**: the label from serve's read of the step (`dialog.read`, N15), taken once per step; under it, in
     `--muted`, the posted option's `description` while serve holds the post and the step's labels are that question's
     options (none when they differ, none for agy's empty descriptions). For Codex and permission dialogs the page's
     read (N19), taken once per step, its second line where the dialog has one. A repaint never rewrites them.
   - **Marks**: the tick box on a multi-select row (from the screen); "highlighted" in `--info` on the terminal's
     cursor row, in a slot kept on every row (from serve's read, N19; where it reads none, the "can't be seen"
     line).
   - A tap sends `choose` with the choice's digit (N16): a single choice answers and moves on, a multi-select toggles
     the row and stays. Serve picks the keys by the cursor rule ("The cursor on a free row" below).
   - **The free-text row** (E5) is a field with a Send button (↵): a tap puts the caret in it and never presses its
     digit. Send, or Enter in the field, sends the text as its own action (`text`, N16): it becomes that question's
     answer and the dialog moves to the next question ("An own answer, then on" below). Its label is "Send and submit"
     when serve's read lists `text` in `closing`. When the terminal's row holds text: "In the terminal: “Ki”. What you
     send is added after it."
   - Rows under the dialog's rule (Claude's "Chat about this") are not choices: they sit under More keys.
5. **Action bar** (44 px): **‹ Back**, **Next ›** and **Submit answers** (primary), each drawn only when the row's
   read offers it (`dialog.read.actions`, N15): the page never decides per kind. Back and Next are disabled only at
   the ends; an own text in the terminal's row does not disable them (the cursor rule). Next moves on whether or not
   the question has an answer (to look ahead); its chip then shows "no answer". Submit answers asks serve to finish
   the dialog (N16), offered from the last question or step: forward, then the confirm (Claude's Enter on "Submit
   answers" in Review, OpenCode's Enter on its Submit page, agy's Enter on a last multi-select), after the check in
   "A closing action with a question unanswered". It never walks past a question it
   cannot see answered: `partial`, "Question 2 is still open". Codex, permission dialogs and a one-step dialog with a
   single choice (its digit answers) have no bar.
6. **More keys** (28 px, a disclosure; open adds the 44 px keypad): ↑ ↓ ← → Tab Enter Esc, one press each, and the
   dialog's exits, each pressed as its digit (`dialog.read.exits`: "Chat about this — ends the questions; you write a
   reply"). Closed while serve reads choices; open, and the whole panel, when it reads none (E6). Live in every state
   of every dialog: it is the floor when no action is offered. Its state is kept per dialog.
7. **Press line** (18 px): "Pressed 3 · waiting for the screen", "Submitting · waiting for the screen", then the
   read rules (cleared by the first read of the row after the press, N19; "sent; the screen has not changed" after
   3 s).

Presses go one at a time (a press with no reply holds the others; serve refuses a key `busy` while a walk runs).

**At a fresh question** (a posted question of three, its first question showing, nothing touched), the panel shows:

- the head "Waiting at a question · 1 of 3"; no reason line;
- the step strip: "Season", "Toppings", "Submit" (the headers, then the dialog's last step), the first outlined, all
  plain (nothing known yet);
- the first question's choices, each a 48 px row with its label and its description under it, nothing ticked,
  "highlighted" on row 1 (the terminal's cursor), the free row last as an empty field with its Send;
- the action bar: Back disabled (the first question), Next live, Submit answers not drawn (not the last question);
- More keys closed; the press line empty.

These rules hold for every kind with a question reader (N15): Claude, OpenCode and agy today. pi draws no dialog and
has no reader; if its kind gains one, it takes these rules as they are. Codex and permission dialogs keep the keys
they have (no action bar).

##### Keys on the page

On desktop, with focus in the console and not in a field, only on the keys face, a key is an action where the read
offers one (decision-aware: serve picks the kind's keys), never the same key typed raw into the terminal:

| Page key | Single choice | Multi-select | Last step (Review, Submit page) |
|---|---|---|---|
| 1-9 | `choose`: answers, moves on | `choose`: toggles | nothing: the confirm is `submit`, the exits sit under More keys |
| Space | nothing | `choose` on the highlighted row: toggles it | nothing |
| Enter | no answer yet: `choose` on the highlighted row, answers, moves on; `answered: true`: `next` (a tap or digit changes the answer) | `next`; on the last question, to the last step (`submit` where the dialog has none) | `submit` |
| → | `next` | `next` | nothing |
| ← | `back` | `back` | `back` |
| ↑ ↓ Esc | to the terminal, as today (↑ ↓ move the highlight) | the same | the same |

- The highlighted row is the one the panel marks "highlighted". After an ↑ or ↓ pressed from this page, Space and
  Enter send nothing until the first read of the row after that press (the press line's rule); they act only when the
  highlighted row is one of the step's choices. With the highlight on the free row they put the caret in its field
  and press nothing. Where the highlight cannot be read, they send nothing and the press line says "Press a choice's
  number: the highlight can't be seen."
- A key whose action is in the read's `closing` (a digit on agy's last single choice, Enter to `submit`) runs the
  check in "A closing action with a question unanswered" first.
- A tap on a row is the same as its digit: a multi-select row toggles and the dialog stays on the question.
- Enter in a field (the free row's) is that field's Send, never the dialog's Enter.
- The raw ← → Enter Tab stay under More keys, one press each, for a dialog serve does not read.

##### The cursor on a free row

On a kind whose free row takes typed text (Claude), a key that would be typed there (a digit, ←, →) goes after Up
while the terminal's cursor is on the free row, whether or not the row holds text. One rule for `choose`, `back` and a
single choice's `next`; Claude's multi-select `next` needs nothing more (Down from the free row reaches `Submit`). An
action is refused only where the cursor's row is not read. `text` into a row that holds text types after it. The text
stays in the row; on a single choice it is not an answer until sent.

Each walk is offered (listed in `actions`) only after its live row passes, step 0 of task A: a single choice with
text typed in the terminal's row, Up then → (the step moves, the text stays, the tab reads `☐`); a multi-select with
the cursor on the text row, Up then ←; a text sent into a row that holds text (a single choice; a multi-select, then
Down, Enter). Until then More keys is the way on.

##### An own answer, then on

Send (or Enter in the field) is one `text` action that ends only when the dialog shows the next question, or the last
step after the last question. Serve walks it as the kind takes it:

| Kind | Single choice | Multi-select |
|---|---|---|
| Claude | the text, Enter: answers and moves to the next tab (live) | the text typed into "Type something" (it ticks the row, live), then Down to the `Submit` row and Enter (live, P1) |
| OpenCode | the free row's digit opens its box, the text, Enter: answers and moves on; a walk that does not move ends `partial` with its sentence, and Next is live | the digit, the text, Enter (the box closes, the row ticked), then Tab |
| agy | the Write-in digit opens its box, the text, Enter: answers and moves on (live); on the last question this closes the dialog (`closing`) | the last question: the digit, the text, Enter, which is agy's Submit All, so Send reads "Send and submit" and runs the check first. Before the last question not offered (agy's Enter there sends the whole dialog); the field's line says "agy sends the whole dialog with an own answer here: write it in the terminal once the others are answered." Next, Back, the ticks and the terminal stay |

After an own text:

- **Sent from this page**: the dialog is on the next question, so Back and Next work as on any question. Back to that
  question works by the cursor rule.
- **Typed in the terminal** (the row holds text, the field's line quotes it): Send adds after it and moves on as
  above; Next and Back by the cursor rule.
- **A box open in the terminal** (OpenCode, agy): Send types into the open box; Next and Back are not offered, and the
  reason line says "Its answer box is open in the terminal: Send, or close it there." Esc can end a whole dialog, so
  it stays the owner's press under More keys.

##### A closing action with a question unanswered

Serve's read lists in `closing` the actions that end the dialog now (one pure rule, `ActionCloses`): `submit`, a digit
or own answer on agy's last single choice, agy's own answer on its last multi-select. Every closing action is checked
first: while a step reads `answered: false`, nothing is sent and the reply is `refused`, code `unanswered` (the code
only). The step the read shows is judged by its own rows (a tick, an own text); the other steps by their marks or
serve's record.

The page words the refusal from `read.steps` (the first `answered: false`), the chips' own source:

- the reason line: "Season has no answer yet: answer it, or press Enter under More keys to send it as it is." (the
  step's header, else its question; "Question 2" with no label), and for more than one, "Season and 1 more have no
  answer yet: …";
- a quiet button in that line: **Go to Season**, the `go` action (N16): serve walks back or next to that step;
- its chip "–" in `--wait`; the press line clears. The status line says nothing (no send happened).

What `answered` reads:

- **Claude**: the tab marks alone (`☒` true, `☐` false).
- **OpenCode, agy**: a record on the held question (memory only, the held question's proof gate and end): `true` when
  serve's `choose` or `text` ended on that question; `false` when serve's `next`, `back` or `go` left it with no tick,
  no own text and no `true`. A walk whose first read shows another step than serve's last walk ended on clears the
  record (the terminal moved the dialog).
- No held question, or a step serve cannot tell: absent, and it does not block.

##### When the dialog ends

The keys face lives only while the row is `blocked` at that dialog. The slot keys the panel by its dialog (`{#key}`:
the question's id, else the dialog's type and the blocked spell's `since`), so its per-dialog state (step, ticks,
highlight, press and reason lines, More keys, min height) ends with it; a later dialog starts clean.

- **At once only on a word**: `asked` for this question, a `done` reply to a closing action from this page, or the
  status idle or stopped. The prompt box comes back with its draft, and the status line says how it ended (below).
- **`working` with no word** (herdr reads agy's open dialog as `working` for a moment), a frame with no dialog, a
  question that leaves with no `asked`: the bounded hold (2 s; 3 s for a question), then the panel goes unless the
  dialog is back.
- A send of this page with no reply yet (pending, or indeterminate) does not keep the keys face up; it stays in the
  status line ("No answer yet: it may have landed.").
- The stale "2 of 5" of trial 5 has no known cause: its task reproduces it first and records whether the row stayed
  `blocked` with a `dialog.read` (then the fix is serve's) or the page held a frozen row.

How it ended is said only in the status line, until the next status; no card stays in the slot, and History's "Sent
from this page" keeps the actions sent:

| What happened | The status line |
|---|---|
| a closing action from this page answered `done` (Submit answers, agy's closing digit or own answer) | "Submitted · 14:52" |
| the dialog answered or closed in the terminal (`asked.how` is `terminal`, E3) | "Closed in the terminal · 14:52" (the page cannot tell an answer from Esc) |
| another page answered it (`asked.how` is `web` and this page sent nothing, E4) | "Answered from another page · 14:52" |
| the question left with no `asked` and did not come back in 3 s, or the status went idle or stopped with no word | "Closed · 14:52" |

#### The height rule (E)

1. The panel's height is set when it opens and kept for that question or dialog: it grows when the owner opens More
   keys or a later step has more rows; it never shrinks while the same dialog is up. A repaint never changes it.
2. Choices are keyed by step and digit; a repaint changes only the ticks and the "highlighted" mark.
3. A frame that shows no dialog, or fewer choices, while the agent still waits is ignored for 2 s.
4. Every line that comes and goes (status, reason, press) has its own row.
5. The terminal keeps its last rows in view, so the dialog's rows stay in view beside or above the dock. The dock's
   size changes only on the owner's action (More keys, collapse, focus in the terminal) or when the dialog ends, and
   Fit refits once after it settles.

#### Easy to change after a trial

| Choice | Where it lives |
|---|---|
| More keys closed by default; "Chat about this" only there | `AnswerPanel.svelte` |
| The step strip showing, never pressing | `AnswerPanel.svelte` (a tap could ask serve to walk there) |
| Enter on an unanswered single choice picking the highlighted row (else: `next`, moving on unanswered) | `AnswerPanel.svelte`, the key table |
| Next moving on from a question with no answer (else: refused, "Season has no answer yet") | serve's `next` (`agents.ActionKey`), one condition |
| A closing action refused while a question is known unanswered (else: `partial` after the dialog's own submit) | serve's check on `ActionCloses`, one condition |
| The keys face going at once only on a word, a `working` blink held | `ControlSlot.svelte`, one rule |
| agy's own answer before the last question not offered | serve's `actions` rule (`agents`), one condition, after a live probe |
| The descriptions shown only when the step's labels match the posted options | `dialog.ts`, `keysViewOf` |
| Every sentence above | the constants in `question.ts` and `AnswerPanel.svelte` |

Not easy to change: the keys face as the one way every kind and dialog is answered (the terminal always shows the
question), the panel's state per dialog, the height rule, and the keys face reading its words, steps and actions from serve
(N15) instead of the page's per-frame parse.

**Resume box** (board 4): "Resume T-1795 — your word goes on the task (obor resume)"; the line under it says a worker
takes no typed prompt.

### The keys face with the terminal

While the row is `blocked` the keys face docks to the terminal, so the dialog the agent drew and the buttons that
answer it are on screen together. It is the keys face above, with the same per-dialog state; only its place differs.

- **Wide** (the console 1000 px or wider): beside the terminal, a 380 px column at its right, the view's full height.
  The terminal keeps the rest and the dialog's rows stay whole.
- **Narrow** (under 1000 px, every phone): under the terminal, above the key bar. Its height follows the height rule,
  capped at 55 % of the view: past that the choices scroll inside it, and its head, action bar and More keys stay. The
  terminal shows its last rows above it, where every kind draws its dialog.
- **Fit and the dock**: the dock takes its room first, Fit sizes the pane to what is left, once, after the dock's size
  settles (it opens, collapses, grows for More keys, closes). The program redraws its dialog at the new size; the
  height rule's 2 s hold covers the redraw. Wide, the column stays for the dialog's whole life, so the pane is sized
  once per dialog.
- **Collapse**: the head is the toggle ("Waiting at a question · 2 of 3 ▾"). Collapsed, the dock is one 44 px bar
  under the terminal on every width: the needs-you dot, the head's words, the step's label ("Season"), and **Buttons
  ▴**; wide, the terminal takes the column back. Open or collapsed is kept per dialog; a new dialog docks open.
- **The phone keyboard**: while the terminal has focus (the owner types into the dialog, an own answer in its row),
  the dock collapses to its bar, the key bar shows above the keyboard and the terminal takes what is left. When the
  terminal loses focus (the keyboard closes, a tap on the bar), the dock opens again unless the owner collapsed it.
- **The key bar and More keys**: one row of raw keys at a time. While the dock is open the key bar hides (More keys
  holds the raw keys and the dialog's exits); while it is collapsed, the Keys toggle shows the key bar.
- **Nothing is drawn on the terminal**: the dialog is the agent's drawing, its highlight the terminal's own cursor
  row. The keys face's head names the step, and its "highlighted" row is that row (N19).
- **When the dialog ends** ("When the dialog ends"): the dock goes, the terminal takes its room back (Fit refits
  once), and the outcome ("Submitted · 14:52") is the bar's status line until the next status.

### One dialog, two inputs

The terminal and the keys face write into the same pane. What keeps them one dialog:

- **One reader**: the keys face draws from serve's read of the pane (N15, N19), taken on every poll, whoever pressed
  the key. A digit, an arrow or an own text typed in the terminal shows in the keys face at the next read: the
  highlight moves, the tick lands, the step changes, the free row's line quotes the text ("In the terminal: “Ki”. What
  you send is added after it.").
- **One writer at a time**: a keys face action is serve's walk (read, one key, wait for the screen). While it runs the
  terminal's typing is refused, nothing typed, and the bar says "the page is answering"; the keys face's
  press line says what runs. With no walk running, typing in the terminal is never held (N21).
- **Where a key goes**: with focus in the terminal every key is the pane's, as in the terminal app; with focus on the
  page outside a field, the keys face's page keys are actions ("Keys on the page"). The side that takes the keys is
  outlined in `--accent`. A tap on the terminal focuses it; a tap on the keys face gives the page its keys back.
- **Who may type** (the role table, N21): text where the row has `can.prompt` (lead, role, drive); a dialog's keys
  where it has `can.answer` and the agent waits at a dialog (a lane worker and the integrator too). A refused key
  says why in the bar, in the refusal's words: "ob-l-03 is not at a dialog as serve reads it: answer in its
  terminal".

### The prompt box and the Terminal

The Terminal view has no prompt box: the terminal is the input (typed text, a bracketed paste, Shift+Enter for a new
line, Enter to send), and a box under a terminal you can type into would be a second input for the same prompt line.
On History the slot keeps the prompt box as "The control slot" has it, with its draft, call ids and
outcomes; its draft stays in the store while the owner is on the Terminal. History's "Sent from this page" lists what
the prompt box, Interrupt, Resume and the keys face sent; what is typed in the terminal is keys, as in the terminal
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
| the keys face's highlight and the Codex and permission choices read from the screen's rows (`dialog.ts`) | serve's read (N19); until it lands the page reads the stream's screen text for the keys face, never drawn |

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
| refused `blocked` | the Answer panel takes the slot | the status is no longer blocked: refusal dropped, draft back, Send live |
| refused `stopped`, `not_identified` | the stopped card | a status with a pane comes back |
| refused `disabled` | the control-off line | the row's `can` turns on (the stream reloads config each poll) |
| refused `serve_down` | strip under the header, Send held with the reason | serve answers again |
| `too_long` | live in the status line while typing | the text is under the limit (never sent) |
| refused `worker`, `integrator`, `no_agent` | the status line, with Dismiss | Dismiss (these come only from a race: the page shows the right control by role) |
| interrupt | two taps on a phone ("Tap again to interrupt", 3 s), one click on desktop; "Turn ended · 14:45" | the next status |
| dialog ended | "Submitted · 14:43", "Closed in the terminal · 14:43", "Answered from another page · 14:43" or "Closed · 14:43" ("When the dialog ends") | the next status |
| partial, mismatch (an action) | the keys face's reason line from the reply ("Question 2 is still open") | the next action, or the dialog ends |
| an answer key or action | "Pressed 1 · waiting for the screen" when no read of the row came since the press; after 3 s from the reply with none "Pressed 1 · sent; the screen has not changed" | the first read of the row after the press |
| stale status | the header's status chip | that read's next event |
| terminal connection | the terminal bar's line ("Reconnecting…" and why) | the stream is live again |
| typing refused (a walk runs, the role takes no text) | the terminal bar's red line, in the refusal's words ("the page is answering") | the next key typed, or 5 s |

Drafts are kept per target in every state; a resume draft whose task ended shows in History with "not sent" or "may
have been sent", as today's `endedLabel` words it, not in the slot.

## Worker versus lead, role and drive

- **Lead, role, drive**: the terminal (text and keys), the prompt box on History, Interrupt, Answer. The drive agent's status line reads "drive · L-02".
- **Lane worker**: the terminal (keys only, while it waits at a dialog), Interrupt, Resume, Answer (a worker can wait
  at a permission dialog too; answering it is a key into its pane, never typed text). Header shows the task
  chip and lane; a link to the task's spec sits on the view switch row.
- **Integrator**: the terminal, a dialog's keys while it waits at one and view only elsewhere; no Interrupt; the line.

## Components and data

| Component | File | Shows | Reads |
|---|---|---|---|
| Console page | `web/src/pages/Agent.svelte` | header, view switch, view, slot | v1 stream (`followAgent`), `/api/agent` (History) |
| AgentHeader (new) | `web/src/ui/AgentHeader.svelte` | name + switcher button, status line, Interrupt (two-tap) | stream `status` (`AgentRow`: role, task, status, note, since, can) |
| AgentPicker (new) | `web/src/ui/AgentPicker.svelte` | grouped agents, filter, other projects | `/api/v1/agents?project=` (polled while open; N3 for a stream), `/api/projects` (`waiting`, `needs_you`) |
| TermView | `web/src/ui/TermView.svelte` | the terminal: bar (connection, the view-only line, the red line, Fit, Keys, Full screen), the box (ghostty-web, the pane's stream, "↓ Live"), the key bar; the keys face's dock beside or under it | the terminal's WebSocket (`/api/v1/agent/term`: paint, bytes, fit, end, error) |
| term | `web/src/lib/term.ts` | the WebSocket's messages, Fit's size and refit, the key bar, a paste's frame, the cursor's scroll | (pure functions, table-tested) |
| LinkSheet | `web/src/ui/LinkSheet.svelte` | the phone's link sheet: its text, the URL, Open, Copy, Cancel | the tapped link, from ghostty-web's link hit test |
| ControlSlot (new, from AgentSession) | `web/src/ui/ControlSlot.svelte` | status line + the one control (History); on the Terminal view only Start and a needs-you task's Resume, under the terminal | `AgentRow`, the page's Writes |
| PromptBox | `web/src/ui/PromptBox.svelte` | the box | `prompt_max` |
| AnswerPanel | `web/src/ui/AnswerPanel.svelte` | the keys face: head (step, or the dialog's note), reason line, step strip, choices (words, descriptions, ticks, highlighted, the free row's field), action bar, More keys, press line; the height rule | `AgentRow.status/note/can.answer`, `AgentRow.dialog.read` (N15), `AgentRow.question` (N12, its words only), the read's highlighted row (N19); writes N1, N16 |
| question | `web/src/lib/question.ts` | the posted question as words for the keys face (headers, descriptions), the dialog's key, the end rule, the status line's and reason line's sentences | `AgentRow.question`, `AgentRow.asked` (pure functions, table-tested) |
| dialogChoices | `web/src/lib/dialog.ts` | the keys face's view (`keysViewOf`: serve's read with the posted descriptions where the labels match) | N15, N19, N12 (pure functions, table-tested) |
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
  Resume, under the terminal; the keys face's dock (the slot's control docked to `TermView`, beside from 1000 px of
  console, else under, with no prompt box) waits on the owner's decision. History keeps the slot at the bottom. The
  page's `dialogRows` from `screenRows` feed the keys face until N19 lands.
- `web/src/ui/TermView.svelte`: a dock region (beside or under the box) the page fills with the slot's control; the
  status line in the bar; the key bar hidden while an open keys face is docked; the refit once after the dock's size
  settles (the ResizeObserver's 150 ms already does it); the "↓ Live" chip while scrolled up in the scrollback; the
  `--accent` outline on the side that takes the keys; the bar's red line for N21's refusals; links through
  ghostty-web's link hit test (desktop: a new tab, the URL as title; phone: `LinkSheet`), after a live check that it
  has one; the stopped card and the control-off line in the box's place. Keeps: the WebSocket, Fit, the key bar,
  the paste and Shift+Enter frames, the phone keyboard handling, ghostty loaded only when the view opens.
- `web/src/ui/ControlSlot.svelte`: a `docked` mode for the Terminal view: no prompt box, no status line of its own
  (it hands the line to the bar), the keys face with its collapse (the head as the toggle, the 44 px bar, kept per
  dialog), collapsed while the terminal has focus on a touch screen and opened again on blur unless the owner
  collapsed it. The press line ends on the first read of the row after the press (no `screens` count).
- `web/src/ui/AgentHeader.svelte`: no ⋯ menu; copying is the terminal's own selection.
- `web/vite.config.ts`: ghostty-web as its own chunk, fetched only by the Terminal view (BACKLOG: the inlined bundle
  grows every page load from 231 KB to 418 KB gzip).
- Goes, with their tests, once the keys face no longer reads the screen: `web/src/lib/sgr.ts`,
  `web/src/lib/screen.ts`, the `.term` scope and `--term-*` tokens in `app.css`, and `web/src/lib/testdata/screens/`
  once no test reads it. `web/src/lib/dialog.ts`'s screen parse (the highlight, Codex and permission dialogs) goes
  when N19 lands; until then it reads the stream's screen text, never drawn. The e2e cases of the Screen (marks,
  hidden input box, reflow, links on the screen) go; the Terminal's e2e: the dock beside and under, collapse, the
  phone keyboard collapsing it, a walk refusing terminal typing, a key typed in the terminal moving the keys face.
- `web/src/ui/PromptBox.svelte`: compact variant (one line at rest, max five, icon Send under 700 px), count only near
  the limit, the "why" text moves to the slot's status line. Keeps: bytes check, ⌘/Ctrl+Enter, bindable text, never
  empties itself.
- `web/src/ui/AnswerPanel.svelte`: the keys face as "The keys face" has it: the step strip, choices from
  `row.dialog.read.choices` (N15) with the posted question's words, ticks and a kept "highlighted" slot, the free row
  as a field that sends its text (N16 `text`) and never its digit, a tap as N16 `choose`, the action bar drawn from
  `row.dialog.read.actions` (Back, Next, Submit answers: N16 actions), More keys (the keypad plus the exits from
  `row.dialog.read.exits`, each a digit, closed unless nothing was read), the reason line; the
  height rule (the panel's min-height grows to the largest seen for the dialog, kept until it ends; a frame with fewer
  choices ignored for 2 s); desktop digits skip the free row (focus its field). Keeps: presses one at a time, the
  press line's screen-event rules, the highlight rules and their "can't be seen" lines. Goes: re-reading the choices
  from each frame, the free row's digit press, "Chat about this" as a choice button.
- `web/src/ui/AnswerPanel.svelte`, `web/src/lib/{dialog,console}.ts` (owner trial 5): the page keys as "Keys on the
  page" has them (← → as `back` and `next`; Enter by the step's kind and `answered`; Space and Enter only after the
  screen event that follows an ↑ ↓ press, and only on a choice row; digits nothing on the last step; never raw; raw
  keys only under More keys, live in every state); Back and Next disabled only at the ends; the strip's "–" chip only
  before the step shown or on a refused step; Send labelled "Send and submit" when `closing` holds `text`, agy's
  field line where it is not offered; the `unanswered` reply's reason line and Go to <step> worded from `read.steps`;
  the "row holds text" and open-box lines. Keeps: the regions, heights and presses one at a time.
- `web/src/ui/ControlSlot.svelte` and `web/src/lib/question.ts` (owner trial 5): first reproduce the stale "2 of 5"
  and record its cause; then the panel keyed by its dialog (`{#key}`), and the end rule of "When the dialog ends" (at
  once on a word, the bounded hold on `working` with no word); a pending or indeterminate send no longer keeps the
  keys face; the status line's "Submitted" / "Closed" words as today. Tests: a row going idle mid-dialog drops the
  panel and its ticks; a `working` blink keeps it; a pending submit with the row idle shows the status line only.
- `internal/agents/{questionactions,questionkeys}.go` (serve, owner trial 5): step 0, the three live rows of "The
  cursor on a free row"; `text` ends at the next question (Claude's multi-select: Down to `Submit`, Enter after the
  text); the cursor rule for `choose`, `back` and a single choice's `next` (`typedRow` goes); `go`'s key;
  `ActionCloses`; the read's `answered`, `closing` and `go`. Tests: rows in the `ActionKey`, `ActionEnd` and
  `QuestionRead` tables.
- `internal/app/{answerquestion,question,answer}.go`, `internal/app/wire`, `cmd/obor`, `internal/web/rows.go` (serve,
  after the above): the `go` goal; the `unanswered` check before the first key of every closing action; the
  OpenCode and agy answered record on the held question; the wire's action and code; the CLI twin. Tests: one rig row
  per new reply and the record's rows; live, the act rows for claude, opencode and agy with an own answer on the
  multi-select, a `go` and one `unanswered` refusal.
- One way to answer (owner 12-07), what goes:
  - `web/src/ui/QuestionForm.svelte` and its test: gone.
  - `web/src/lib/question.ts`: the form's state goes (`faceOf`, `newForm`, `toForm`, the held and start rules, the
    `{question, answers}` body, `answeredRows`, `answeredLine`, `PARTIAL`, the form's sentences); it keeps the posted
    question as words, the dialog's key, the end rule and the status line's words of "When the dialog ends". Tests by table: each row of
    that table.
  - `web/src/ui/AnswerPanel.svelte`: the face switch and the Form button go; the keys face is the whole panel.
    Keeps: `keysViewOf`'s descriptions, now also the posted `header` on a step chip with no label.
  - `web/src/ui/ControlSlot.svelte`: the form's state per question id, its sending state and the Answered card's
    dwell go; a blocked row gets the keys face, its end gives the prompt box and the status line.
  - `web/src/client/types.ts`: `RowQuestion` loses `start`.
  - serve: `internal/app/answerquestion.go` loses the `{question, answers}` request and its walk (`agents.NextKey` in
    `internal/agents/questionkeys.go` and what only it uses), keeping the action walks;
    `internal/web/rows.go` loses `start` and the walkable check, and the start rule (`agents.QuestionAgrees`) goes;
    the wire loses the answers form (`obor answer` takes keys and actions only). Tests: the form's rig and walk rows
    go, and the live rule rows; the action rows stay, with a digit-first own text per kind and agy's multi-select
    asked first.
  - `web/e2e/form.spec.ts`, `partial.spec.ts` and `question.spec.ts`: gone (every case a form case).
- `web/src/lib/console.ts`: `controlOf` gives the Answer panel on `blocked`, as for any dialog; the free row as a
  button that opens a box and presses its digit goes; KEYPAD gains Tab.
- `web/src/client/types.ts`: `RowDialog` gains `read: {steps, step, choices, actions,
  exits}` (N15); `AgentRow.asked` (N17). `web/src/client/session.ts`: the answer verb's `action` writes (`choose`,
  `text`, `back`, `next`, `submit`), each re-asked with its call id like a prompt.
- `web/src/lib/dialog.ts`: `keysViewOf` stays; the screen parse (the highlight for N15's rows, Codex and permission
  dialogs, the fallback when a row has no N15 read) goes when N19 lands.
- `web/e2e/`: each board's flow as a browser test on frames of Claude, OpenCode and agy. The keys face: a fresh
  posted question with its descriptions and headers, the status line's four endings, a question that blinks for one
  poll, Back, Next and Submit answers as action writes on a
  several-question dialog, the free row sending text (never a digit), a choice tapped with the highlight on Claude's
  free row, More keys and "Chat about this", only the row's actions drawn, permission and Codex dialogs, bounding
  boxes stable across ↑ ↓, a tick and a mid-repaint frame.
- `web/src/ui/AgentPicker.svelte` (new).
- `web/src/client/session.ts`: `settle(writes, row, stale)`: drops a refusal whose cause ended (by the table above) and
  a done send on working or after 10 s; the re-ask loop for indeterminate (same call id, bounded); a settled-sends list;
  `refusalText("blocked")` points at the Answer panel. Keeps: `Target`, `begin`/`finish`/`dismiss`, call ids.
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

- **N1 Answer a dialog.** `POST /api/v1/agent/answer {project, agent, keys, call_id}` through serve with a CLI twin
  (`obor answer <agent> <key>…`), `can.answer` true for the lead, role, drive and worker agents when
  web.control is on; refused unless the agent is blocked, and `busy` while a walk of serve's runs. Keys: digits,
  enter, esc today (`port` key names), plus up, down, tab and space (new key names, per terminal adapter). "Type something" needs text typed into a dialog, which
  the blocked-prompt guard refuses now: a separate `text` field on this verb, only while blocked. Probe P3 of the
  advice decides per kind × terminal.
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
- **N11 Styled screen.** serve's styled read (herdr `pane.read` with `format: "ansi"`, Rex `vt`) is serve's own input
  from here on: OpenCode's highlighted row is told by colour alone (N19). The page draws no screen.
- **N7 Attention feed.** `GET /api/v1/attention` (+ stream): needs-you items and waiting agents across projects, with
  the console URL of each; what the app pushes as notifications and the page counts in its title.
- **N8 Prompt while working.** Per kind, what a typed prompt does while the agent works (queued for after the turn,
  typed into the live input, refused), from probe P1, as a row field, so the box's placeholder can say it.
- **N9 Start a stopped agent** from the page: a start/restart verb with the CLI twin `obor restart`.
- **N12 The agent's question, as words for the keys face.** Serve holds the question an agent asked through its own
  tool, as its hook or plugin posts it (`docs/research/question-hooks.md`: Claude `PreToolUse` on `AskUserQuestion`,
  OpenCode's `execute.before` on `question`, agy's `ask_question`), keyed by agent and the CLI's call id. The hook
  posts and exits; the dialog draws in the terminal. Serve keeps its held questions in memory only (no state file): a
  restarted serve holds none, and the keys face still answers a question that is up from the screen's read.
  `AgentRow` gains `question: {id, questions: [{header, question, options: [{label, description}], multi}]}`, on
  the row while serve holds the record, the pane is `blocked`, and the screen shows one of its questions or its last
  step (a screen that shows another dialog carries none). The page reads it only for words: the descriptions under
  the keys face's choices, the headers on its steps, and its id as the dialog's key. Nothing is sent from it.
- **N15 The dialog as serve reads it.** The kinds' screen reader (the actions' reader) on the stream poll's screen:
  `AgentRow.dialog` gains `read: {steps: [{label, answered}], step (1-based), choices: [{digit, label, ticked, free,
  row}], actions, exits: [{digit, label}]}`, where the kind has a reader (Claude, OpenCode, agy). `row` is the screen
  row, so the page can read the highlight; `actions` is the set this read takes (`choose`, `text`, `back`, `next`,
  `submit`, `go`), and `closing` the ones of them that end the dialog now (`ActionCloses`), from one pure rule in `internal/agents` per kind's facts, each only for a kind whose live row passed;
  `exits` are rows that are no choice (Claude's "Chat about this"). Codex and permission dialogs have no question reader:
  N19 gives their choices.
- **N16 Actions on a dialog.** The verb takes `{action: "choose", digit}`, `{action: "text", text}` or `{action:
  "back" | "next" | "submit"}`. Serve picks the kind's keys on the screen it reads, one walk at a time (the walk's
  rules: read, one key, wait for the screen; never the same key twice), from the read as it is, until the action's own
  end (the step changed, the tick changed, the text went in, the dialog closed), with or without a held record (N12); it
  replies `done`, `partial`, `gone`, `busy`, `no_text`, or `mismatch` when the read does not take the action now or the kind has no question reader (the page shows the dialog as serve reads it). `choose` on Claude with the cursor on the free row presses
  Up first; `text` opens the free row first where the kind needs it; `submit` goes forward from the last question or
  step and confirms, and stops `partial` at a question it cannot see answered. A CLI twin per action.
  `text` ends at the next question (or the last step), as "An own answer, then on" walks it; the
  cursor rule ("The cursor on a free row") for `choose`, `back` and a single choice's `next`; `{action: "go", step}`
  walks back or next until that step shows (CLI `obor answer <agent> go <n>`); every closing action is refused
  `unanswered` (the code only) before any key while a step reads `answered: false`. N15's `steps[].answered` is
  three-valued: `true`, `false`, absent, as "A closing action with a question unanswered" reads it.
- **N17 How a question ended.** `AgentRow.asked: {id, how: "web" | "terminal", at}` for 30 s after a posted question's
  record clears. `how` is `web` when serve sent an answer into that pane (an action or keys) in the 10 s before
  the pane left `blocked`, else `terminal`. The status line says "Closed in the terminal" or "Answered from another
  page" from it.
- **N18 What a blocked agent waits at.** `/api/projects`' `waiting` entries gain `at: "question" | "permission" |
  "trust" | "dialog"` for a blocked agent, from what serve already holds (no screen read per agent): `question` for
  a proven held question (N12), else the note's type (`agents.DialogOf`: `permission`, `trust`), else `dialog`. The
  sidebar's why word and the Fleet chip's title read it.
- **N19 The whole dialog in serve's read, so the page reads no screen.** `AgentRow.dialog.read` gains the highlighted
  row (the cursor's choice: Claude's and Codex's glyph, OpenCode's colour from the styled read, none where it cannot be
  told) and, for Codex and permission or trust dialogs, their numbered choices (digit, label, second line) as
  `dialog.ts` parses them in the page today; the row is sent when the read changes (a highlight move is a change), and
  the keys face's press line ends on it. Then the stream's `screen` event stops going to the page. This is the
  verdict's task C with the highlight in the read (`docs/research/answer-deep-dive-verdict.md` (c)).
- **N20 Rex streamed.** The terminal's WebSocket on Rex streams the pane instead of reading it every 250 ms; needs
  `rex.data.terminal.v1`'s format or `rex block stream`, missing in rex 1.0.1 (BACKLOG).
- **N21 Typing by the role table, one writer at a time.** The terminal's WebSocket (`internal/web/term.go`) takes
  typed text only where the row has `can.prompt`, keys (the keys face's set, Enter, Esc, arrows, Tab, digits, Space) only
  where it has `can.answer` and the agent waits at a dialog; a refusal is the
  existing `{"type":"error"}` message with the words the bar shows. While a walk of serve's runs on that pane (an
  answer action), typed bytes are refused, not queued: `{"type":"error","error":"the page is answering"}`.

## Open questions for the owner

1. **A prompt box on the Terminal view**: none, the terminal being the input (as designed), or a one-line box under
   the terminal for long prompts and the phone's dictation? Two inputs for one prompt line is the cost.

Answered (trial defaults): the live probes are step 0 of serve's task ("The cursor on a free row"); Enter on an
unanswered single choice keeps the terminal's meaning and is `next` on an answered one; needs-you agents of projects
that are not shown are listed under their own project row.

## Notes

- The Terminal was looked at live on http://100.67.51.2:8788 (obor-kit, `ob-lead`, idle) on desktop: the Terminal tab
  with its bar (Live, Fit, Keys) and the slot hidden, the Screen tab with its hidden-input bar and the prompt box. The
  narrow window could not be seen: the browser window would not resize, and the page refuses to load in a frame; the
  phone layout is from `TermView.svelte`, `Agent.svelte` and the owner's phone test. No agent waited at a dialog, so
  the dock is not drawn; no Design board was made for it (the brief asked for the doc).
- Not checked: whether ghostty-web has a link hit test (the TermView task checks it live first), how its scrollback
  behaves while output streams in (follow at the bottom, hold when scrolled up), and how Fit's refit reads to the owner
  when the dock opens on a phone (the program redraws the dialog once).
- Concern: Fit resizes the real pane, so the keys face docking on a phone redraws the agent's dialog in the terminal
  app too. If the redraw confuses the owner, the dock can overlay the terminal's top rows instead of resizing it (the
  dialog sits at the bottom); that is one rule in `TermView.svelte`.
- The Answer panel boards (A-E) were drawn with the Design canvas from `AnswerPanel.svelte`, `question.ts`, the
  research's captures and the owner's trial-4 report. No agent waited at a question on the live
  page (http://127.0.0.1:8788) while they were drawn.
- Concern: the keys face reads each kind's dialog from the screen (serve's reader, N15). A CLI release that redraws
  the dialog blinds it; More keys and the terminal are the fallback, and the `QST` live rows
  are the alarm: they should run on each CLI release.
