# Agent control: the owner's console in obor web

Design: https://claude.ai/artifact/GbakVTebp1xTJBcJePRiwW (a private Design canvas with 14 boards: five phone screens
in row 1 (lead working, keyboard open while sending, answering a dialog, a lane worker after an interrupt, switching
agents), then the project page as the way in, the chat view (new data), every state of the control slot, and the
desktop console; row 4 is the styled screen: Claude on herdr with its input box hidden (10), a link tapped on a phone
(11), OpenCode's dialog with the selection read from style (12), the same dialog on hc, text only (13), and the
drawing rules: colours, styles, wrap, links, each kind's input area, the light theme and hc (14)).

Answer panel: https://claude.ai/artifact/LKRFQ4qUBd2BBgNpCbtyZn (a private Design canvas with 5 boards). The design is
on B, the keys face (B1 a several-question dialog, B2 a permission dialog, B3 Codex's question), and E3-E6 (the
question closed in the terminal, answered from another page, the free-text row, a dialog with nothing read, the height
rule). Boards A, C, D, E1 and E2 draw an all-at-once form and a hook that holds the question away from the terminal;
the design has neither. Where a board's words differ from the section "Answer panel" below, the section wins.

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

1. **The agent page is a console**: a full-height screen with a fixed header, a view switch and a docked control slot.
   The page itself never scrolls; only the screen (and the box, past five lines) scroll inside. The prompt box is
   always on screen, on every width.
2. **One control slot, one status line.** The slot holds what the agent takes now: the prompt box (lead, role, drive),
   the Resume box (worker), the Answer panel (any agent at a dialog), or a state card (stopped, control off,
   integrator). Above it a single 18 px line shows the latest outcome; it never stacks. Each outcome either clears itself
   when its cause ends or waits for the owner, by a rule per state (board 8).
3. **Answer a dialog from the page** (board 3; Answer panel boards B, E3-E6): the dialog's lines are marked on the
   screen and the slot shows the keys face, for every dialog: the choices as big buttons (with the descriptions of a
   question the agent posted), Back, Next and Submit answers, and the raw keys under More keys. The question stays in
   the terminal; each action goes into its dialog as keys, typed by serve.
4. **The screen holds still while you read it**: scrolled up, it stops taking repaints and counts them ("Live ↓ · 4
   updates"); at the end it follows. On a phone it wraps lines by default.
5. **Agents are one tap away**: an Agents group in the sidebar, a "Needs you" row and an Agents strip on the project
   page, and a switcher on the agent's name in the console (board 5). Drafts and unresolved sends survive the switch.
6. **History moves to its own view** (Jobs, Briefs, Lines sent, Sessions, Long-running processes, Sent from this page);
   the Screen view takes the console's full width on every screen size.
7. **Chat view** (board 7) from each kind's transcript, as new data: the phone's default view.
8. **The screen looks like the terminal** (boards 10-14): colours and styles where the terminal gives them (herdr,
   Rex), links that open, and the TUI's own input box and status rows hidden, the page's box being the input. hc
   stays text with linked URLs.

Everything except the items in "New data and API" is built from what `/api/v1/agents`, the v1 stream, the v1 writes,
`/api/agent`, `/api/projects` and `/api/view` serve today.

## What the screen is

The screen is the pane's last rows (60; on herdr's styled read, its visible viewport), the TUI's own frame, read on the stream's one-second poll and sent only when it
changed (no PTY stream). Where the terminal gives a styled snapshot it carries colours and styles: herdr's
`pane.read` (`visible`, `format: "ansi"`, `strip_ansi: false`) and Rex's `format` (`vt`, `trim`, cut to the last rows
by serve). hc's read is text only. Probe: `docs/research/console-probes-screen.md`; samples:
`web/src/lib/testdata/screens/`.

- **It repaints.** A spinner, a token counter, a timer and the TUI's own input box change every second. The stream
  sends a new screen and the page replaces the rows that changed. The status rows and the input box are hidden, so
  most of that repaint is not drawn.
- **It is laid out for the pane's width**, often 150-200 columns. At 375 px a 11.5 px mono line holds about 50
  characters: no-wrap means sideways scrolling for every line; wrap breaks the TUI's box drawing and tables but makes
  prose readable. The phone defaults to wrap, desktop to no-wrap, a toggle in the ⋯ menu switches.
- **It carries the TUI's chrome**: its input box, status line and hints duplicate the page's own box and are the
  noisiest lines. Each kind's rule finds them from text and the page hides them (below, "The input area").
- **It is only 60 lines.** What the agent said three turns ago is gone; a long answer scrolls off while it is written.
  The screen route takes `lines=` (desktop's "more" asks 200, as text: herdr's styled read is the viewport only), but
  it is still a frame, not a history.
- **A dialog is readable, its state is partly**: Claude and Codex mark the selected choice with a glyph (`❯`, `›`);
  OpenCode marks it by colour alone, so only a styled screen shows it.

So the screen is the one view that works on every kind and terminal, and the one that shows dialogs, drafts and the
CLI's own UI exactly. For a phone the **chat view** serves better: append-only (nothing moves), reflows to any width,
the whole session, tool calls folded. It needs a message reader per kind (N5); the screen is its fallback and the place
a dialog is answered from.

## Structure

### Routes

`#/a/<project>/<agent>` is the console (Screen view). New: `#/a/<project>/<agent>/history` and
`#/a/<project>/<agent>/chat` select the view, so "full brief on ob-designer →" links land in History. One page
component; the view is a part of the route, never a remount of the console's state.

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

### The console (boards 1, 2, 9)

The page never scrolls: on the Screen tab the Screen's viewport is the one scroll area, on History the History pane
(plus the sidebar's and the prompt box's own scroll when their content overflows).

Regions, top to bottom, filling the viewport (`100dvh`, following `visualViewport` when the keyboard opens):

1. **Header** (phone 60 px, the global top bar hidden on this route under 700 px): back to the project, the agent's
   name as a button with a status dot (opens the switcher; a badge counts other agents waiting), and one status line
   under it: role class, task chip for a lane agent, the status in words with its age ("working 2m", "waiting for you
   40s", "idle", "not running"). Right: **Interrupt** while it can (`can.interrupt` and the agent works or waits) and
   ⋯ (wrap lines, text size, copy screen, History). Desktop: crumbs and jump box stay; the console head is the name,
   status, view switch and Interrupt.
2. **View switch**: Screen · Chat (only when `can.messages`) · History (count). On a phone Chat is the default view
   when it exists, and the switch hides while the keyboard is open. A dialog brings the Screen up with the Answer
   panel.
3. **The view**: Screen (board 1) fills the rest. Chat (board 7). History: today's sections, unchanged in content.
4. **Strips** that sit between header and view only while true: serve down, screen stale, "You interrupted it 3m ago:
   it waits for your word" (worker, N2).
5. **Control slot**, docked at the bottom: the status line (fixed 18 px) and one control (below).

Desktop (board 9): sidebar · console; the Screen view spans the console's full width on every screen size. The
agent's facts are in the header, the rest in History.

### The control slot: which control

| Agent | State | Control |
|---|---|---|
| lead, role, drive | idle, working | prompt box, placeholder "Prompt ob-lead — typed into its pane as yours" |
| any | blocked (waiting at a dialog) | Answer panel (the keys face); the prompt draft is kept and comes back after |
| worker | working | "Resume T-1795…" button; opens the Resume box |
| worker | waits on the owner (N2, or interrupted from this page) | Resume box open, primary |
| integrator | any | one line: takes its work from serve, `obor resume` its task |
| any | stopped, no pane | "ob-advisor is not running" and its CLI twin (`obor restart ob-advisor`); a Start button needs N9 |
| any | `can.*` all false, web.control off | one line, link to Setup → Web |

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
| a question | codex | the page's read of the screen, no action bar (B3) |
| a permission or trust dialog, or anything with no structured question | any | the page's read (B2); nothing read: the keypad alone (E6) |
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
     read, taken once per step, its second line where the screen has one. A repaint never rewrites them.
   - **Marks**: the tick box on a multi-select row (from the screen); "highlighted" in `--info` on the terminal's
     cursor row, in a slot kept on every row (the glyph, else style, else none; where none can be read, the
     "can't be seen" line).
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
   screen-event rules (cleared by the first screen event after the press; "sent; the screen has not changed" after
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
  Enter send nothing until the first screen event after that press (the press line's rule); they act only when the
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
5. The screen follows its end, so the dialog's rows stay in view above the slot. The slot's height changes only on the
   owner's action (More keys) or when the dialog ends.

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

### The screen

- Fills its region; follows the end; a repaint while the reader is at the end replaces the rows that changed in place
  (rows keep their DOM while their content is the same).
- **Scrolled up, it holds**: new screens are counted, not shown; a chip "Live ↓ · 4 updates" returns to the end. A
  screen that differs only in hidden rows is no update.
- Phone: wrap on, 11.5 px; desktop: no wrap, 12 px, sideways scroll inside the block only. On a block narrower than
  the screen, paragraphs reflow ("Reflow on a narrow panel").
- While blocked, the dialog's lines (from the last paragraph before the first numbered choice to the end) get an amber
  rule, so the owner reads what the buttons came from.
- Stale: text at 60 %, a chip "screen not read for 12 s: <why>"; the status line keeps its own staleness.
- Empty: "Nothing read yet"; stopped: the last read, dimmed, under the state card.
- Styles, links and the hidden input area: the next section.

### The screen drawn as the terminal draws it (boards 10-14)

#### What renders

The page parses one subset of what herdr's `ansi` and Rex's `vt` reads carry (the probe's "What the page must parse"),
in `web/src/lib/sgr.ts`, a pure function from the styled string to rows of runs `{text, fg, bg, bold, dim, italic,
underline, inverse, link}`:

| Sequence | Drawn as |
|---|---|
| `0` reset; `39` / `49` default fg / bg | `--term-fg` / `--term-bg` |
| `1` bold, `22` off | font weight 600; the colour stays (no bright-on-bold) |
| `2` dim, `22` off | the foreground mixed 60 % with the run's background |
| `3` italic, `23` off | italic |
| `4` underline, `24` off | underline, 1 px, offset 2 px, in the text's colour |
| `7` inverse, `27` off | foreground and background swapped after defaults resolve: inverse with default colours is a `--term-fg` bar with `--term-bg` text (Codex's selected choice) |
| `30`-`37`, `90`-`97`, `40`-`47`, `100`-`107`, `38;5;n` / `48;5;n` with n 0-15 | the 16 terminal colours below |
| `38;5;n` / `48;5;n` with n 16-255 | the xterm 256-colour values (6×6×6 cube and 24 greys), computed |
| `38;2;r;g;b` / `48;2;r;g;b` | the colour as sent |
| OSC 8 (`ESC ] 8 ; params ; URI ST`, ST `ESC \` or BEL) | a link for `http`/`https` URIs; an empty URI ends it; same `id=` across rows is one link |
| Rex `CSI n C` | n spaces with no background |
| Rex's final `CSI row;col H` (cursor) | ignored: the cursor sits in the input area, which is hidden |
| anything else (other CSI, OSC, charset, blink `5`, conceal `8`, strike `9`) | dropped, never shown as text |

Rows end at `\r\n` (or `\n`). The page builds runs as text nodes and spans whose style comes only from parsed numbers:
nothing from the terminal becomes markup. Rex's `html` form is not used.

#### Colours: a terminal surface, dark in both themes

The TUIs choose their colours against the terminal they run in, and herdr and Rex answer dark: Claude writes white
(`38;2;255;255;255`) and paints the owner's prompt rows `48;2;55;55;55`; Codex's prompt rows are `238` on `68`;
OpenCode paints every cell (`48;2;40;44;52` and `33;37;43`). So the screen **keeps the colours as sent** and draws
them on a surface that is **dark in the light theme too** (board 14): remapping would show colours the owner never sees
in the terminal, and OpenCode's painted cells would stay dark bands on a light block anyway.

- `--term-bg` `#121416` (the dark `--sunk`), `--term-fg` `#c9ced6` (the dark `--fg-2`), the block's border `--line`
  of the page's theme.
- The 16 colours, from obor's dark tokens: 0 `#1f2226`, 1 `#f26d6d` (`--bad`), 2 `#4cc38a` (`--ok`), 3 `#f2b441`
  (`--wait`), 4 `#6aa6f8` (`--info`), 5 `#b39dfa` (`--done`), 6 `#4fc1d0`, 7 `#c9ced6` (`--fg-2`), 8 `#6b727c`
  (`--faint`), 9 `#ff8a8a`, 10 `#6fdca6`, 11 `#ffcf6b`, 12 `#8fbcff`, 13 `#cdb9ff`, 14 `#7fd8e3`, 15 `#e6e8eb`
  (`--fg`). One table in `sgr.ts`; `ScreenView` sets `--term-bg` and `--term-fg` on its root from it.
- **Contrast guard**: a run that holds a letter or digit and whose foreground is under 3:1 against its cell's
  background (WCAG contrast, after dim and inverse) is lifted to 3:1, lightness only (OKLCH), hue kept. Runs of box
  drawing and block glyphs (U+2500-U+259F) stay as drawn: OpenCode's `╹▀▀▀` edge is low contrast on purpose. The
  guard rescues near-invisible text; deliberate grey (Claude's `153`, about 7:1) is untouched.
- Inside the block the page's own marks use the dark tokens in both themes (the dialog mark's `--wait`, the chips, the
  link colour, text selection): `app.css` gets a `.term` scope holding the dark values, set on the screen block.
- The text-only screen (hc, or a styled read that failed) uses the same surface: `--term-fg` on `--term-bg`.

#### Wrap, rules and painted rows

- A row's trailing spaces are dropped. If they carried a background, the row takes that background to the block's
  right edge, on every wrapped line (Claude's prompt band, OpenCode's panel), so wrapping leaves no coloured scraps.
- A row of only horizontal line glyphs (`─ ━ ═ ▀ ▄ ╌`) and spaces is drawn as a 1 px rule in its colour across the
  block: on a phone a 119-column rule is one line, not three.
- Wrap is per row, `pre-wrap` with `overflow-wrap: anywhere`, as the text view does. The block has one horizontal
  scroll, its viewport: without wrap a row wider than the block scrolls sideways there, never in a scroller of its own.
  A block narrower than the screen wraps by row kind (below, "Reflow on a narrow panel"): text rows wrap, grid rows
  keep their columns.
- **The dialog mark on styled rows**: the 2 px `--wait` rule in the block's left gutter (8 px kept free for it); the
  tint shows only on rows without a painted background. Row indices are the same as the text's, since hiding only
  ever removes rows at the bottom and never at a dialog.

#### Links

- **Printed URLs, on every terminal**: in each row's text, `http://` or `https://` up to whitespace; trailing
  `. , ; : ! ?` and an unmatched `)` `]` `>` `'` `"` are left out (`probe (https://example.com/sc-probe)` links the
  URL alone). A run already inside an OSC 8 link is not scanned. Linked within one row: a URL the TUI broke across two
  rows links its first row's part, and the phone sheet and desktop title show that URL before it opens.
- **OSC 8 links, where kept** (Rex): the link's text keeps its colour (Claude's `38;5;12`) and gets the underline;
  the target is the sequence's URI. Rows that share the link's `id=` are one link.
- Only `http` and `https` become links, parsed with `URL`. A `file://` URI or any other scheme stays plain text and its
  URI is dropped: it names a path on the agent's machine, not the viewer's.
- **Look**: the underline (1 px, offset 2 px) in the run's own colour; a printed URL with no colour of its own is
  `#6aa6f8` (`--term-link`, the dark `--info`). Hover thickens the underline; focus shows the `--accent` ring; visited
  links look the same.
- **Desktop**: a click opens a new tab (`target="_blank"`, `rel="noopener noreferrer"`); the hover title shows the URL,
  so an OSC 8 link whose text differs from its target can be checked.
- **Phone** (board 11): a tap opens a bottom sheet (Drawer) with "Open this link?", the text it had on the screen and
  whether it was a terminal link, the full URL in mono (scheme and path in `--muted`, the host in `--fg`), "An agent
  printed it. It opens in a new tab; nothing is fetched until you open it.", then Open in a new tab (primary), Copy
  link and Cancel, each 48 px. The sheet is there because a line of 11.5 px mono is no touch target, an OSC 8 link's
  text hides its target, and a cut link should be seen before it is followed. The tapped run is outlined while the
  sheet is open. A tap that scrolls is no tap.
- Nothing is fetched for a link: no preview, no unfurl.

#### The input area

Each kind's rule (Go, kept with the kind like `agents.TrustDialog`, checked by a live row) finds the TUI's input area
from text and from the bottom up, and serve sends it with the screen as `chrome: {from, to, draft}` (N6): the rows from
the area's top to the screen's end, its status rows included, and the text typed in the box if any. Per kind (board
14):

| Kind | Hidden rows | Found by |
|---|---|---|
| claude | the `─` rule, the `❯` row(s), the `─` rule, the two status rows below | the last `❯` row directly under a full-width `─` rule, the rule pair closing it, and no more than the status rows after it |
| codex | the `› ` input row, the blank row and the three status rows | the last row starting `› ` that is no numbered choice (`› 1.` is a choice) |
| opencode | the `┃` run of the box, its agent and model row, the `╹▀▀▀` edge, the status row | the run of `┃` rows ending at the `╹▀` row, after a blank row (transcript messages use `┃` too) |
| pi | the top rule (`── ⠦ Working ──` while working), the input row, the bottom rule, the two status rows | the last two full-width `─` rules |

- **In its place** (board 10): a 28 px bar at the block's foot, under a dashed hairline: "its input box and status rows
  · hidden" in `--faint` and a Show button. When the box holds text (a draft typed in the terminal, which a web prompt
  does not replace), the bar quotes it, one line with an ellipsis, in `--fg-2`: "its input box: “Run the tests and…” ·
  Show". Show draws the rows for this page's life; the ⋯ menu holds the same switch ("Show its input box").
- **When the area cannot be told** (no rule for the kind, a shell, the rule finds no frame, or `chrome` is absent):
  nothing is hidden and there is no bar. The screen is simply whole; nothing says so.
- **At a dialog**: nothing is hidden, whatever `chrome` says, while the status is blocked or the Answer panel is up.
  Every kind's box is gone at its dialog and the dialog runs to the bottom row, inside the amber mark. Claude's
  question dialog has two full-width rules with `❯ 1. Red` between them; the "directly under the rule" condition and
  the blocked check both keep it shown (the hc, herdr and Rex `claude-dialog` samples are the test's negative rows).
- "Copy screen" copies the shown rows as text: hidden rows only when shown.
- The live check: a CLI release that changes its frame makes the rule find nothing, and the screen shows whole.

#### hc: text only

hc's read has no styles and drops OSC 8 links, so the screen is `--term-fg` text on the terminal surface, printed URLs
linked, the input area hidden from text as on the other terminals. The screen itself says nothing about it. The ⋯ menu
carries one muted line: "Screen: text (hc gives no colours)"; on herdr and Rex "Screen: styled". The one place it is
said aloud is the Answer panel's line when OpenCode's selection cannot be read (board 13). A link Claude or Codex
prints as OSC 8 on hc is lost (the text has its label only); the page cannot show it.

#### Reflow on a narrow panel

A TUI wraps its prose at the pane's width (80 columns on Rex, 119 on herdr, 200 on hc in the samples). On a narrower
panel each row is drawn by its kind: text rows wrap at the panel's width under their text column, grid rows (boxes,
tables, painted rows) keep their columns. Whether a row wraps is told from the row alone; on top of that the page
guesses which text rows the TUI broke from one paragraph and joins them again, so a missed join costs a short line,
never a row off the edge. The screen is never scaled to fit. The rule is the page's own, in `web/src/lib/reflow.ts`,
and needs no table per kind: it reads only the rows of runs `sgr.ts` gives, `chrome` and the dialog's rows.

**When it reflows.** *W* is the screen's widest row in cells: up to its last non-space cell, painted trailing cells
counted (a band or OpenCode's ground running to the edge counts its whole width); wide characters count 2. The block
reflows when it holds fewer cells than *W* (its viewport's width without the scrollbar, less the gutters, over one
cell's advance in the screen's font). At
11.5 px a phone holds about 50, so every sample reflows there; at 12 px a desktop holds Rex's 80 columns and reflows
herdr's 119 below about 870 px of block. The kinds and the joins depend on the screen alone; the panel's width only
says whether they are drawn, so a rotate or resize lays out again without deciding again.

- **Off**: "Reflow paragraphs" in the ⋯ menu, a switch beside "Wrap lines", on by default, remembered in this browser
  (`localStorage` in try/catch; without it, on). Off, every row is drawn as the TUI drew it, under the wrap toggle,
  with the same single scroller.
- Nothing on the screen says it reflowed: the words are the TUI's, only the line breaks move.

**Each row's kind**, told from the row alone:

| Kind | Told by | Drawn |
|---|---|---|
| blank | only spaces or a gutter glyph | an empty line at the panel's width; adds no width |
| rule | line glyphs only | a 1 px line at the panel's width; adds no width |
| grid | box drawing (`│ ┌ ┐ └ ┘ ├ ┤ ╭ ╮ ╰ ╯`), block glyphs (U+2580-U+259F: logos, OpenCode's `╹▀▀▀` edge), three or more spaces between two words of its text (a table or aligned row), painted (below) | keeps its columns |
| text | anything else | wraps at the panel's width under its text column (the hanging indent) |

A text row wraps whether or not it joins: a row cut with `…`, a row that fills the last column (a shell's line), a row
of the input area or the dialog.

**Which rows join.** Row A joins the next row B (and B the row after, and so on, one paragraph) when all of these hold:

1. **Both are joinable text rows**: text rows, not cut by the TUI (ends in `…`), and their text does not reach the
   screen's last column (the TUIs keep 2-4 columns free at the right; a row that fills the last column was wrapped by
   the terminal, mid-word: a shell's command line).
2. **B starts nothing**: a **mark** is one non-ASCII symbol followed by spaces at the start of a row's text (Claude's
   `❯ ⏺ ⎿ ✻ ✢`, Codex's `› •`); a **list marker** is `1.` `1)` `a.` `-` `*` `+` followed by a space, or a checkbox
   `☐ ☑ ☒ ✓ ✗`, at the start of a row's text (after a mark, if any). Both are prefixes: A may carry one, and its
   paragraph starts there; B never. A list item is a paragraph like any other: it wraps under its own text and joins
   its continuation rows. (Codex's `└` is box drawing: its rows are grid rows.)
3. **Same indent**: B's text starts at A's text column, the column after leading spaces (a no-break space counts as a
   space), the gutter glyph (`┃ │ ▌`) and A's mark and list marker with their spaces. With a gutter, B has the same
   glyph at the same column in the same style.
4. **A reaches the edge**: B's first word would not have fitted after A: A's last text cell + 1 + the word's width is
   more than *W* − 4 (4 the widest right margin in the samples, Codex's); and A's text passes three quarters of *W*,
   so a short row followed by a long word (a shell's prompt after its output) is no wrap.
5. **Same style at the join**: the same background on both sides of the join, and the same body style (the style that
   holds most of each row's letters). A link, a code span or a bold word at either end does not count. On hc there are
   no styles; the other tests decide.
6. **Neither is in the input area** (`chrome`'s rows, hidden or shown) **or in the dialog** (the amber-marked rows, while
   blocked or the Answer panel is up).

**Painted** means the row's paint is the drawing: its background changes within its text (from the text column to its
last text cell), or a run is inverse (`7`): a selection bar (Codex's selected choice), a segmented status bar, logo
art. A row whose text sits on one background is plain text on it: the screen's ground, OpenCode's panel
(`33;37;43`), Claude's prompt band (`55;55;55`), Codex's (`68;68;68`). It joins only a row on the same background (test
5), and its paragraph carries the band to the block's edge on every line.

**Never joined**: blank rows, rules, grid rows, rows cut with `…`, rows that fill the last column, a row with a mark or
a list marker as B, the input area, the dialog. A text row that never joins still wraps, on its own.

**How a paragraph rewraps.**

- A paragraph is A's prefix (indent, gutter, mark, each in its own style) and one text: each row's runs from its text
  column, joined by one plain space on A's background (never inside a link). No space is added after an unfinished URL (A's last word
  starts `http://` or `https://` and ends in `/ . - ? = & #`), so a URL the TUI broke is whole again.
- It is drawn with a hanging indent: the prefix, then lines that start at the text column (`padding-left` of the text
  column in `ch`, a negative `text-indent` of the same). `white-space: pre-wrap`, breaking at spaces;
  `overflow-wrap: break-word` only for a word longer than the line (a path).
- Runs keep their styles across the join. An OSC 8 link with the same `id=` on both rows is one link (one URL in the
  sheet and the title). Printed URLs are found on the joined text, so a broken URL links whole.
- A text row that joins nothing gets the same hanging indent (a paragraph of one row): hc's 200-column prompt wraps
  under its text, not under the `❯`.
- **By row, still**: a paragraph knows its rows (from, to). The dialog mark, `chrome`'s hidden rows and its bar, the
  update count and the keyed DOM work on rows as before, and no paragraph reaches into the input area or the dialog,
  since their rows never join. A repaint that changes one row of a paragraph redraws that paragraph. The Answer panel
  reads `sgr.ts`'s rows, not the drawing. "Copy screen" copies a paragraph as one line and every other row as its row.

**One scroller.** The block's viewport is the only thing that scrolls sideways. While the block reflows, text, rule and
blank rows are pinned to the viewport's width (`position: sticky; left: 0` at the measured width), so they neither move
nor widen the scroll. Wrap off (the desktop's default): a grid row keeps its columns, and only a grid row wider than the
panel (a table or box) makes the viewport scroll sideways. Wrap on (the phone's default): grid rows wrap too, their band
to the edge, so a phone never scrolls sideways.

**Cases the samples show, and the rule's answer:**

| Sample, rows | What goes wrong | The rule |
|---|---|---|
| Claude, Codex, OpenCode prompts (herdr-claude-working 7-8, herdr-codex-working 6-7, herdr-opencode-working 5-6) | the only wrapped paragraphs of three kinds sit on a painted band; "painted rows stay rows" would leave them all as rows | one background under the text is a band, not paint: they join and keep the band |
| herdr-codex-working 6-7: `…the link probe` · `(https://…` | the run at the join is a link on one side, plain on the other | test 5 compares the background and the body style, not the edge runs: joins |
| herdr-opencode-working 5-6: `[probe](https://` · `example.com/sc-probe),` | OpenCode breaks a URL after `//`; a joining space splits it | unfinished URL: no space; the URL links whole |
| herdr-opencode-working 13-22 | the prompt's `┃` is purple, a tool block's `┃` is ground-coloured, and gutter-only rows sit between | gutter glyph and style must match; a gutter-only row is blank and ends the paragraph |
| herdr-claude-working 22-23: `⎿  $ sleep 20 (4s)` · `(ctrl+b to run in background)` | same text column | A ends at column 20: test 4 fails, no join |
| rex-claude-working 17-18: `⎿ Tip: … making changes.` · `Press shift+tab twice to enable.` | the space after `⎿` is a no-break space, so a count of plain spaces puts the texts at 4 and 5 | a no-break space counts: joins (a wrapped tip) |
| herdr-codex-working 38-39, rex-codex-working 22-23 (Codex's status row: `…the letters SCL` · `followed…`) | passes the width test | the input area never joins; `…` ends a row too |
| herdr-codex-dialog 1: `… [probe](https://exa…` | an earlier prompt, cut at the top | ends in `…`: joins nothing, wraps on its own |
| herdr-claude-dialog 23-40, rex-codex-dialog 19-22 (`2. Yes, and don't ask … sc-probe-file\`` · `(p)`) | dialog text and a wrapped choice | the prompt above the dialog joins; the dialog's rows never join, its text rows wrap on their own; the Answer panel reads choices by row |
| herdr-claude-answer-list 15-20: `- Links: on desktop … and Cancel` · `closes it.` | Claude's list items on herdr's 119 columns, each wider than the panel, with a continuation row at the item's text column | each item is a paragraph, its marker the prefix: it wraps under its text and joins its continuation |
| herdr-pi-working 9-11, 25-26: `1. The letters…` `2. Then…` | pi's thinking is a list | each list item is a paragraph with its marker as prefix, wrapping under its text; pi's prompt (no band, indent 1: rows 4-5, 20-21) joins |
| herdr-claude-draft-3 35-37: `SCD draft one` · `SCD row two` | the owner's own line breaks in the box | the input area; short rows fail test 4 anyway |
| herdr-shell 4-7, rex-shell 2-10 | the terminal wraps a command at the last column, mid-word (`…308211004` · `2/proj-wt…`); a space would split the path | a row that fills the last column never joins: each shell row wraps on its own |
| rex-shell 11-12: `BOLD … SC42` · `djordjeradakovic@Djordjes-Mac-mini L-01 %` | output ends at column 43 and the prompt's first word is 34 wide, so it "would not have fitted" | A must pass three quarters of *W* (60 of 80): no join |
| hc-shell 2 | hc's shell row is 278 columns and wraps nothing, so it is the widest row, followed by output | same rule: it fills the last column, no join |
| hc-claude-working 13, 19 | hc's 200-column pane wrapped nothing | nothing joins; each prose row is a paragraph of one row with its hanging indent |
| Claude's logo rows (every terminal: `▐▛███▛█` on a black background) | prose-looking text beside the logo | block glyphs and a background change: grid rows |
| OpenCode on herdr and Rex | every cell painted with its ground (`40;44;52`), rows padded to the edge | *W* counts painted cells (119) while the text ends at 115-117: test 4's margin covers it; the ground is one background, not paint |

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
| an answer key or action | "Pressed 1 · waiting for the screen" when no screen event came since the press; after 3 s from the reply with none "Pressed 1 · sent; the screen has not changed" | the first screen event after the press |
| stale status / screen | chips (header status line, screen) | that read's next event |

Drafts are kept per target in every state; a resume draft whose task ended shows in History with "not sent" or "may
have been sent", as today's `endedLabel` words it, not in the slot.

## Worker versus lead, role and drive

- **Lead, role, drive**: prompt box, Interrupt, Answer. The drive agent's status line reads "drive · L-02".
- **Lane worker**: screen, Interrupt, Resume, Answer (a worker can wait at a permission dialog too; answering it is a
  key into its pane, never typed text). Header shows the task
  chip and lane; a link to the task's spec sits on the view switch row.
- **Integrator**: screen only; no Interrupt; the line.

## Components and data

| Component | File | Shows | Reads |
|---|---|---|---|
| Console page | `web/src/pages/Agent.svelte` | header, view switch, view, slot | v1 stream (`followAgent`), `/api/agent` (History) |
| AgentHeader (new) | `web/src/ui/AgentHeader.svelte` | name + switcher button, status line, Interrupt (two-tap), ⋯ | stream `status` (`AgentRow`: role, task, status, note, since, can) |
| AgentPicker (new) | `web/src/ui/AgentPicker.svelte` | grouped agents, filter, other projects | `/api/v1/agents?project=` (polled while open; N3 for a stream), `/api/projects` (`waiting`, `needs_you`) |
| ScreenView | `web/src/ui/ScreenView.svelte` | styled or text screen on the terminal surface, follow/hold, wrap, dialog mark, stale, links, the hidden input area and its bar | stream `screen` (`text`, `styled`, `chrome`), `unavailable`; `/api/v1/agent/screen?lines=200` for "more" |
| sgr (new) | `web/src/lib/sgr.ts` | rows of styled runs from a styled screen; the 16-colour table, 256 values, contrast guard, printed-URL and OSC 8 links | `screen.styled` or `screen.text` (pure functions, table-tested on `web/src/lib/testdata/screens/`) |
| reflow (new) | `web/src/lib/reflow.ts` | each row's kind (blank, rule, grid, text), the screen's paragraphs of text rows (rows joined, prefix, text column) and its other rows; *W* | `sgr.ts`'s rows, `chrome`, the dialog's rows (pure function, table-tested on the samples) |
| LinkSheet (new) | `web/src/ui/LinkSheet.svelte` | the phone's link sheet: its text, the URL, Open, Copy, Cancel | the tapped run's link |
| ControlSlot (new, from AgentSession) | `web/src/ui/ControlSlot.svelte` | status line + the one control | `AgentRow`, the page's Writes |
| PromptBox | `web/src/ui/PromptBox.svelte` | the box | `prompt_max` |
| AnswerPanel | `web/src/ui/AnswerPanel.svelte` | the keys face: head (step, or the dialog's note), reason line, step strip, choices (words, descriptions, ticks, highlighted, the free row's field), action bar, More keys, press line; the height rule | `AgentRow.status/note/can.answer`, `AgentRow.dialog.read` (N15), `AgentRow.question` (N12, its words only), the screen's rows for the highlight; writes N1, N16 |
| question | `web/src/lib/question.ts` | the posted question as words for the keys face (headers, descriptions), the dialog's key, the end rule, the status line's and reason line's sentences | `AgentRow.question`, `AgentRow.asked` (pure functions, table-tested) |
| dialogChoices | `web/src/lib/dialog.ts` | the keys face's view (`keysViewOf`: serve's read with the posted descriptions where the labels match); the highlighted choice from the screen's rows (glyph, else style, else none) for the rows N15 names; the whole dialog only when the row has no N15 read | N15, N12, the rows from `sgr.ts` (pure functions, table-tested) |
| Writes store | `web/src/lib/writes.ts` (the rules) + `web/src/lib/writes.svelte.ts` (the store) | drafts, sends, settle rules, re-ask | v1 writes |
| History view | `web/src/pages/Agent.svelte` (moved sections) | Jobs, Briefs, Lines sent, Sessions, processes, Sent from this page | `/api/agent`; N4 for sends across reloads |
| Sidebar Lead item | `web/src/App.svelte` | the shown project's lead | `/api/v1/agents?project=` |
| Needs you rows, Agents strip | `web/src/pages/Project.svelte` | waiting agents, running agents | `/api/projects` `waiting`, `/api/v1/agents` |

UI SDK parts, styled over `web.css` from `data-slot` and state attributes: Tabs (view switch), Drawer (phone switcher,
⋯ menu), Popover (desktop switcher), Scroll Area (screen, keeps `stickToEnd`), Textarea (box), Button (all buttons),
Drawer (phone link sheet), Segmented Control (wrap toggle in ⋯), Toast not used (the status line is the one place).
No new page colour: amber is `--wait`, the selected choice `--accent`; one size token, `--ui-touch: 44px`, in
`app.css`'s map. The screen's own colours are the terminal palette (`--term-bg`, `--term-fg`, `--term-link`, the 16 in
`sgr.ts`), used only inside the screen block.

## Change list by file

- `web/src/pages/Agent.svelte`: the console layout (a viewport-height grid: header, strips, view, slot; the page does
  not scroll); the "Session" section and the page head go; Jobs, Briefs, Lines sent, Sessions and Long-running
  processes move unchanged into the History view; the Screen view spans the console's full width. Keeps: `Live` on
  `/api/agent`, `followAgent`, `writeTo`.
- `web/src/ui/AgentSession.svelte`: split into `AgentHeader.svelte` and `ControlSlot.svelte`; the stacked `outcome`
  snippet, `others` and `ended` go (status line + History). Keeps: the role rules (`SWITCHED`, worker → resume), the
  held/pending logic.
- `web/src/ui/ScreenView.svelte`: height from its parent (no `--screen-height`); hold while scrolled up with the update
  count chip; wrap prop; dialog mark prop (line range); stale chip over the block. Draws rows of runs from `sgr.ts`
  (keyed rows; unchanged rows keep their DOM) on the `.term` surface; rules for line-only rows, painted rows filled to
  the edge; the mark as a gutter rule; links (desktop: new tab with the URL as title; phone: `LinkSheet`); hides
  `chrome`'s rows unless shown or blocked, with the foot bar and the draft quote; counts an update only when the shown
  rows change. Keeps: Scroll Area, `stickToEnd`, the end button (becomes the "Live ↓" chip).
- `web/src/lib/sgr.ts` (new): the parser of the subset in "What renders", the colour table, the 256 values, dim mix,
  inverse, contrast guard (3:1, text runs only), trailing-space and rule-row handling, printed-URL linkifying, OSC 8
  links (http/https only). Tests: every sample in `web/src/lib/testdata/screens/` parses with no escape left in the
  text, its text equals the matching `.txt` row for row (herdr, Rex), and Rex's links come out with their URIs.
- `web/src/lib/reflow.ts` (new): the join tests, the paragraph's text (one space, none after an unfinished URL), *W*.
  Tests: each sample's joins are exactly these (rows 1-based, A-B), and every other sample has none:
  herdr-claude-dialog 3-4, 14-15, 23-24; herdr-claude-idle 7-8; herdr-claude-working 7-8, 18-19; herdr-codex-dialog
  7-8; herdr-codex-idle 6-7; herdr-codex-working 6-7, 15-16; herdr-opencode-dialog 2-3, 19-20; herdr-opencode-idle
  5-6; herdr-opencode-working 5-6, 14-15; herdr-pi-idle 12-13; herdr-pi-working 4-5, 20-21; rex-claude-dialog 7-8;
  rex-claude-idle 12-14; rex-claude-working 1-3, 9-10, 17-18; rex-codex-dialog 3-4; rex-codex-idle 11-12;
  rex-codex-working 2-3, 11-12; rex-opencode-dialog 3-4; rex-opencode-idle 7-9; rex-opencode-working 6-7; rex-pi-idle
  3-4; rex-pi-working 2-3; hc-pi-idle and hc-pi-working 34-35. Codex's status rows (rex-codex-idle and -working
  22-23) pass every test but `chrome`'s and never join; OpenCode's URL joins with no space; the shells join nothing;
  herdr-claude-answer-list joins 10-12 and each list item with its continuation (15-16, 17-18, 19-20), and 26-27.
- `web/src/ui/ScreenView.svelte` (also): measures cells per line from the viewport's width (ResizeObserver, one cell's
  advance in the screen's font); when narrower than *W* and reflow is on, draws each row by `reflow.ts`'s kind:
  paragraphs with their hanging indent and band, rules and blank rows pinned at the viewport's width, grid rows with
  their columns; the viewport is the one scroller.
- `web/src/ui/LinkSheet.svelte` (new): the phone's link sheet (Drawer).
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
- `web/src/lib/dialog.ts`: the highlight read for N15's rows; the whole parse stays as the reader of Codex and
  permission dialogs and the fallback when a row has no N15 read. Its sample table stays.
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
- `web/src/lib/route.ts`: the agent route's optional view (`history`, `chat`); `href.agent(p, a, view?)`.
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
  box has focus); a `.term` scope that holds the dark token values (`--wait`, `--accent`, `--fg`, `--fg-2`, `--muted`,
  `--faint`, `--line`, `--surface`, `--sunk`) and `--term-link`, so the marks, chips and links inside the screen look
  the same in both themes; `.term ::selection` from `--accent`.
- `web/src/pages/Agent.svelte` (also): the ⋯ menu's "Show its input box" switch and the "Screen: styled" / "Screen:
  text (hc gives no colours)" line; the ⋯ menu's "Reflow paragraphs" switch
  (on by default, kept in `localStorage`, read and written in try/catch).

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
  `can.messages`; per kind, OpenCode's source unknown (probe P4). Drives the Chat view.
- **N6 Screen chrome.** A rule per kind (Go, with the kind, as `agents.TrustDialog`; the table in "The input area"),
  run by serve on each screen it sends: the stream's `screen` event and `/api/v1/agent/screen` gain
  `chrome: {from, to, draft}` (rows from the input area's top to the screen's end, 0-based, end exclusive; `draft` the
  text typed in the box with the frame and the kind's placeholder left out, empty when none), absent when the rule
  finds nothing or the kind has none. A live conformance row per kind (the probe's SC-L1 states) checks idle and
  working find it and the dialog finds none. Not probed: a typed draft of several lines, a queued prompt, Codex's
  placeholder against a typed draft.
- **N11 Styled screen.** serve reads a styled snapshot where the terminal has one (herdr `pane.read` with `visible`,
  `format: "ansi"`, `strip_ansi: false`; Rex `format` with `vt`, `trim: true`, cut to the last rows by serve) on the
  same one-second poll, and sends the screen when the styled form changed (OpenCode's selection moves by colour alone,
  so a text compare would miss it). `ScreenText` gains `styled` (the read as the terminal gave it, last rows only) next
  to `text` (the same read with the escapes removed, so its rows are the styled rows), and `format: "ansi" | "vt" |
  "text"`. hc, or a styled read that fails, sends `text` alone and `format: "text"`. Ask hc's author for a `format`
  argument on `terminal.read`.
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
  `exits` are rows that are no choice (Claude's "Chat about this"). Codex and permission dialogs have no reader: the
  page parses the screen as today, or shows the keypad.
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
- **N10 Pane size** on `ScreenText` (`cols`, `rows`), so reflow knows the TUI's width instead of taking the widest row
  as *W*. Optional.

## Open questions for the owner

None.

Answered (trial defaults): the live probes are step 0 of serve's task ("The cursor on a free row"); Enter on an
unanswered single choice keeps the terminal's meaning and is `next` on an answered one; needs-you agents of projects
that are not shown are listed under their own project row.

## Notes

- Tools: the Design canvas and a browser were available. Chrome's window would not go narrower than 500 px, so the
  375 px layout was not seen live; the boards draw it at 390 × 844. Boards 10-14 are drawn from the probe's samples
  (`web/src/lib/testdata/screens/`), their colours as the reads carry them.
- The Answer panel boards (A-E) were drawn with the Design canvas from `AnswerPanel.svelte`, `question.ts`, the
  research's captures and the owner's trial-4 report. No agent waited at a question on the live
  page (http://127.0.0.1:8788) while they were drawn.
- Concern: the keys face reads each kind's dialog from the screen (serve's reader, N15). A CLI release that redraws
  the dialog blinds it; More keys and the terminal are the fallback, and the `QST` live rows
  are the alarm: they should run on each CLI release.
- Concern: the screen keeps asking for per-TUI knowledge (each kind's frame, its selection glyph or colour, its
  placeholder), and every CLI release can move it. The live rows (N6) catch a change; the fallback (show everything,
  no selection marked) keeps the page usable while a rule is out of date. Chat as the phone's default view keeps most
  reading off the screen.
- Not covered by the samples: wide characters (CJK, emoji) against the terminal's cell width, a URL the TUI broke
  across rows (linked in part), herdr's and Rex's 16-colour palettes (the page uses its own), and a long Rex session's
  read size (serve cuts the rows, the read still carries the scrollback).
