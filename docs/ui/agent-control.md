# Agent control: the owner's console in obor web

Design: https://claude.ai/artifact/GbakVTebp1xTJBcJePRiwW (a private Design canvas with 14 boards: five phone screens
in row 1 (lead working, keyboard open while sending, answering a dialog, a lane worker after an interrupt, switching
agents), then the project page as the way in, the chat view (new data), every state of the control slot, and the
desktop console; row 4 is the styled screen: Claude on herdr with its input box hidden (10), a link tapped on a phone
(11), OpenCode's dialog with the selection read from style (12), the same dialog on hc, text only (13), and the
drawing rules: colours, styles, wrap, links, each kind's input area, the light theme and hc (14)).

Answer panel: https://claude.ai/artifact/LKRFQ4qUBd2BBgNpCbtyZn (a private Design canvas with 5 boards: A the form
answered through the agent's hook on a phone (A1 form, A2 sending, A3 answered); B the keys face (B1 a several-question
dialog handed to the terminal, B2 a permission dialog, B3 Codex's question); C agy's keys path (C1 form, C2 started in
the terminal, C3 partial); D the desktop form with three questions; E the cases where the question ends elsewhere, the
free-text row, a dialog with nothing read, and the height rule). Section "Answer panel" below.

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

1. **Claude and OpenCode take the answer through their hook or plugin**, so no key goes into their dialog. The form
   shows from the moment serve holds the question, whatever the pane's status, and nothing pressed in the terminal can
   take it away. agy keeps serve's key walk; its form is put aside (not dropped) by a press in the terminal and comes
   back when the dialog is at its start again. Codex, permission and trust dialogs take the keys face.
2. **The keys face answers a whole dialog**: Back, Next and **Submit answers** are actions serve turns into each kind's
   keys; the free-text row is a field that never presses its digit; "Chat about this" and the raw keys sit under More
   keys.
3. **Nothing jumps**: the panel keeps its height for the dialog's life, its choices are keyed by step and digit and
   take their words from the hook's question (or serve's first read of the step), a repaint changes only ticks and the
   highlight, and a frame that loses the dialog is ignored for 2 s.
4. **The owner sees the answer land**: one sending line, then an Answered card in the same box listing what went in,
   then the prompt box. A question that ends in the terminal, by timeout or on another page says which in the status
   line.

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
3. **Answer a dialog from the page** (board 3; Answer panel boards A-E): the dialog's lines are marked on the screen. A
   question the agent asked through its own tool is one form: every question at once, its options with their
   descriptions, one Submit. Claude and OpenCode take the answer through their hook, agy through serve's keys. Any other
   dialog shows the keys face: the choices as big buttons, Back, Next and Submit answers, and the raw keys under More
   keys.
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

- **Sidebar**: under the shown project, after Setup / Tasks / Docs, an **Agents** group holding only the **Lead** item:
  a status dot, the word while the lead waits ("dialog", "waits"); it opens the lead's console. The other agents are
  reached from the project page, the console's switcher and the jump box. The project row's badge counts needs-you
  plus waiting agents, amber when only agents wait. On a phone the sidebar is the menu drawer it is today.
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
| any | blocked (waiting at a dialog), or holding a question its hook asked | Answer panel: the form or the keys face; the prompt draft is kept and comes back after |
| worker | working | "Resume T-1795…" button; opens the Resume box |
| worker | waits on the owner (N2, or interrupted from this page) | Resume box open, primary |
| integrator | any | one line: takes its work from serve, `obor resume` its task |
| any | stopped, no pane | "ob-advisor is not running" and its CLI twin (`obor restart ob-advisor`); a Start button needs N9 |
| any | `can.*` all false, web.control off | one line, link to Setup → Web |

**Prompt box** (board 1, 2): one line tall at rest, grows to five lines, then scrolls inside; nothing sits under it.
Send is a 44 px icon button at the thumb on a phone, a labelled button on desktop; ⌘/Ctrl+Enter sends. The byte count
shows only past 80 % of `prompt_max` (and then in the status line). While a send is pending the box is read-only and
keeps its text.

**Answer panel** (Answer panel boards A-E) has two faces, the **form** and the **keys face**, and shows one at a time.
The slot holds it while the row carries a question (`question`, N12) or the status is `blocked`: a Claude or OpenCode
agent whose hook holds the question may read `working` all the while (T-1918 decides), and its question is still the
owner's to answer.
If T-1918 finds that a kind's hook cannot take the answer, that kind takes the keys path (agy's rows below) and
nothing else on the page changes: the face rules are per path, not per kind.

| The agent waits at | Kinds | The answer goes | Face |
|---|---|---|---|
| a question it asked through its tool, held by its hook | claude, opencode | to the hook, which returns it to the agent: no keys | form (A1, D); **Answer in terminal** hands it over (E1) |
| a question it asked through its tool, its dialog at its start | agy | serve's key walk into the dialog | form (C1); **Keys** turns to the keys face |
| the same, with something answered in the dialog already | agy | keys | keys face, Form held (C2); the form comes back when the dialog is at its start again |
| a question handed to the terminal, or whose hook gave up | claude, opencode | keys | keys face (B1, E1, E2) |
| a question | codex | keys | keys face from the screen (B3) |
| a permission or trust dialog, or anything with no structured question | any | keys | keys face (B2); nothing read: the keypad alone (E6) |
| nothing: pi draws no dialog | pi | | (none) |

The header's status reads "needs you 40s" in every row of this table (a held question counts as blocked in Needs you,
the project badge, the tab title and the attention feed, N12).

#### When the form is offered

- **Hook path** (Claude, OpenCode): from the moment serve holds the question (the hook posted it and waits) until the
  hook returns. The pane's status and the screen do not matter: while the hook waits the terminal has no dialog to press
  in. Esc or an interrupt in the terminal ends the question (E3, if T-1918 P4 shows that is what Esc does).
- **Keys path** (agy): while serve holds the question and the screen shows its dialog **at its start**: its first
  question showing, nothing ticked, no free text, not a review step. Moving the highlight with ↑ ↓ is not a start.
  When the screen shows the dialog past its start, the row still carries the question with `start: false`: the keys
  face shows, Form held in its head and the line "You started this in its terminal. Finish here by keys or there; the
  form comes back if the dialog goes back to its start." (C2). Back at the start, Form turns live, and the panel
  returns to the form by itself unless the owner chose Keys or pressed a key from this page for this question.
- The panel's state (choices, face, sending, reply) is held per question id for the page's life; a question that
  vanishes for a poll and comes back finds its form as it was. Another id is a new form.

#### The form (A1, C1, D)

- **Head**: "ob-lead asks you · 2 questions" (one question: "ob-lead asks you") in `--wait`. Right, a quiet button:
  **Answer in terminal** on the hook path, **Keys** on the keys path.
- **The line under it**, 12 px `--muted`: hook path "Its terminal shows no dialog: it waits for this form until 15:12."
  (the hook's bound, `question.until`; the first clause as T-1918 finds the terminal); keys path "Submit types your
  answers into its dialog."
- **Questions** as the trial defaults have them: one `fieldset` per question in the agent's order; the `header` over
  the legend only with two or more questions; options as whole-row radios or checkboxes with their description;
  nothing preselected; the own-answer row last, typing selects it, absent where `own` is false (a lane worker; a case
  serve cannot type); Enter in its field never submits. A tap only selects; Submit waits for every question, the line
  before it naming the first without an answer.
- **Foot**: Submit (primary); ⌘/Ctrl+Enter on desktop. On the keys path, Keys again at the left.
- **Layout**: a phone's slot grows to the form, at most 70 % of the console (the whole console while a field has focus
  with the keyboard up); sections scroll inside, the foot stays. Desktop: one column per question (CSS grid,
  `auto-fit, minmax(260px, 1fr)`), at most 60 %.

**Answer in terminal** (E1): two taps on a phone ("Tap again to hand over", 3 s, as Interrupt), one click on desktop.
Serve lets the hook go with no answer (N14); the dialog opens in the pane; the panel shows the keys face. The form's
choices are dropped: a released hook cannot be held again.

#### Sending and after (A2, A3, C3)

Submit sends `{question, answers}` (N13). The sections stay as chosen at 55 % in the same box, the head's button goes,
and the foot is one line with a spinner: "Handing your answers to ob-lead…" (hook path, under a second) or "Typing your
answers into its dialog…" (keys path, a few seconds). No cancel.

| serve's reply | The panel |
|---|---|
| done | the **Answered card** in the form's box (A3): a `--ok` check, "Answered · 14:43", each question's header (or text) and its answer, an own answer marked "(your own)", and "ob-lead has your answers and carries on." It stays until the question is gone from the row (hook) or the row leaves `blocked` (keys), and at least 2 s; then the slot goes to the prompt box with its draft. The status line says "Answered 2 questions · 14:43" ("Answered · 14:43" for one) until the next status; History's "Sent from this page" keeps the answers |
| gone, busy | the question ended before this send: as "Ended elsewhere" below |
| mismatch (keys path) | the keys face, its line "The dialog changed before the first key: answer by keys." |
| partial (keys path) | the keys face on the dialog as it is (C3), its line from the reply: "Question 1 went in; question 2 is still open in its dialog." and the status line "Not all answers went in · 14:51" in `--bad` |
| no answer, serve down | the prompt's rules (re-ask with the same call id; serve never sends twice; Ask again / Discard) |

The hook path has no mismatch or partial: the hook takes the whole answer or none.

#### Ended elsewhere (E1-E4)

| What happened | The panel |
|---|---|
| Answer in terminal (E1) | keys face on the dialog in the pane |
| the hook's bound ran out (E2) | keys face, its line "The form waited until 15:12; the question is in its terminal now." Unsent choices are dropped |
| Esc or an interrupt in the terminal while the hook waits; the dialog answered in the terminal after a hand-over; agy's dialog answered in the terminal (E3) | the panel goes at once, the prompt box comes back with its draft, the status line says "Closed in the terminal · 14:43" (the page cannot tell an answer from Esc) |
| another page answered it (E4) | "Answered from another page · 14:43" (N17; without it "Closed · 14:43") |

#### The keys face (B1-B3, C2, C3, E5, E6)

Top to bottom, each region at a fixed height (E, the height rule):

1. **Head** (24-32 px): "Waiting at a question · 2 of 2" (the step from serve's read; no "of" for one step) or
   "Waiting at a dialog" with the terminal's note ("permission · Bash: make test"). Right: **Form** while the
   question's form can show; disabled while it is held (C2); absent after a hand-over or on a dialog with no question.
2. **Reason line**, only with a reason (C2, C3, E2, mismatch), in `--fg-2`.
3. **Step strip** (28 px, several questions only): a chip per step from serve's read, "✓" on answered ones, the current
   one outlined in `--accent`, the last step as the dialog names it ("Submit", "Review"). It shows, never presses.
4. **Choices**, one column, a 48 px row per numbered choice of the current step:
   - **Words**: the hook's labels and descriptions while serve holds the question and the step is one of its
     questions; otherwise serve's read of the step (N15), taken once per step. A repaint never rewrites them.
   - **Marks**: the tick box on a multi-select row (from the screen); "highlighted" in `--info` on the terminal's
     cursor row, in a slot kept on every row (the glyph, else style, else none, as before; where none can be read, the
     "can't be seen" line as before).
   - A tap presses the choice's digit: a single choice answers, a multi-select toggles.
   - **The free-text row** (E5) is a field with a Send button (↵): a tap puts the caret in it and never presses its
     digit. Send, or Enter in the field, sends the text as its own action (N16); serve picks the keys on the screen it
     reads (OpenCode and agy open the row by its digit first, Claude takes the text as typed, Codex Enter on Other).
     When the terminal's row holds text: "In the terminal: “Ki”. What you send is added after it."
   - Rows under the dialog's rule (Claude's "Chat about this") are not choices: they sit under More keys.
5. **Action bar** (44 px), when the dialog has steps or a submit step: **‹ Back**, **Next ›**, and **Submit answers**
   (primary). Back and Next are disabled at the ends. Submit answers asks serve to finish the dialog (N16): Claude's
   Down to Submit, Enter, then Enter on "Submit answers"; OpenCode's Tab and Enter; agy's Enter; Codex's Enter on the
   last question. A one-step dialog with a single choice has no bar (its digit answers).
6. **More keys** (28 px, a disclosure; open adds the 44 px keypad): ↑ ↓ ← → Tab Enter Esc, one press each, and the
   dialog's named exits ("Chat about this — ends the questions; you write a reply"). Closed while serve reads choices;
   open, and the whole panel, when it reads none (E6). Its state is kept per dialog.
7. **Press line** (18 px): "Pressed 3 · waiting for the screen", "Submitting · waiting for the screen", then the
   screen-event rules as before (cleared by the first screen event after the press; "sent; the screen has not changed"
   after 3 s).

Presses go one at a time (a press with no reply holds the others). On desktop, with focus in the console and not in a
field, 1-9 press the choices (the free row's digit focuses its field), the arrows, Enter and Esc go to the dialog; only
on the keys face.

#### The height rule (E)

1. The panel's height is set when it opens and kept for that question or dialog: it grows when the owner opens More
   keys or a later step has more rows; it never shrinks while the same dialog is up. A repaint never changes it.
2. Choices are keyed by step and digit; a repaint changes only the ticks and the "highlighted" mark.
3. A frame that shows no dialog, or fewer choices, while the agent still waits is ignored for 2 s.
4. Every line that comes and goes (status, reason, press) has its own row; the form's sending and Answered states use
   the form's box.
5. The screen follows its end, so the dialog's rows stay in view above the slot. The slot's height changes only on the
   owner's action (Keys ⇄ Form, More keys, Answer in terminal) or when the question ends.

#### Easy to change after a trial

| Choice | Where it lives |
|---|---|
| The hook's bound (15 min proposed; `until`) | serve's config, one number |
| Answer in terminal: shown, two taps | `QuestionForm.svelte` |
| The Answered card's dwell (until the question leaves, at least 2 s) | `ControlSlot.svelte`, one rule |
| The form returning by itself on the keys path | `question.ts`, `faceOf` |
| Moving the highlight not counting as a start | serve's start rule (`agents`), one condition |
| More keys closed by default; "Chat about this" only there | `AnswerPanel.svelte` |
| The step strip showing, never pressing | `AnswerPanel.svelte` (a tap could ask serve to walk there) |
| Submit always, Submit waits for every question (trial defaults) | `question.ts` |
| Desktop columns | CSS only |
| Every sentence above | the constants in `question.ts` and `AnswerPanel.svelte` |

Not easy to change: the hook path as the way Claude and OpenCode are answered (serve, hooks, plugin), the panel's
state per question id, the height rule, and the keys face reading its words and steps from serve (N15) instead of the
page's per-frame parse.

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
| form sending | the form disabled in its box, "Handing your answers to ob-lead…" or "Typing your answers into its dialog…" in its foot | serve answers (the table under "Sending and after") |
| form answered | the Answered card in the form's box; "Answered 2 questions · 14:43" in the status line | the card: the question leaves the row and 2 s pass; the line: the next status |
| question ended elsewhere | "Closed in the terminal · 14:43", "Answered from another page · 14:43", or the keys face with "The form waited until 15:12…" | the next status (the keys face: the dialog closes) |
| partial | the keys face with the reply's line; "Not all answers went in · 14:51" | the dialog closes |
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
| AnswerPanel | `web/src/ui/AnswerPanel.svelte` | which face; the keys face: head (step, or the dialog's note), Form (live or held), reason line, step strip, choices (words, ticks, highlighted, the free row's field), action bar, More keys, press line; the height rule | `AgentRow.status/note/can.answer`, `AgentRow.question` (N12), `AgentRow.dialog` (N15), the screen's rows for the highlight; writes N1, N16 |
| QuestionForm | `web/src/ui/QuestionForm.svelte` | the form: head (Answer in terminal or Keys), the line under it, a fieldset per question, the foot (Submit, the unanswered line), sending, the Answered card | `AgentRow.question` (N12); writes N13, N14 |
| question | `web/src/lib/question.ts` | the form's answers per question, whether each has one, the N13 body, the panel's state per question id (face, held, sending, reply), the panel's sentences | `AgentRow.question` (pure functions, table-tested) |
| dialogChoices | `web/src/lib/dialog.ts` | the highlighted choice from the screen's rows (glyph, else style, else none) for the rows N15 names; the whole dialog only when the row has no N15 read | the rows from `sgr.ts` (pure function, table-tested) |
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
  `row.dialog.choices` (N15) with the held question's words, ticks and a kept "highlighted" slot, the free row as a
  field that sends its text (N16 `text`) and never its digit, the action bar (Back, Next, Submit answers: N16
  actions), More keys (the keypad plus the named exits, closed unless nothing was read), Form live or held, the reason
  line; the height rule (the panel's min-height grows to the largest seen for the dialog, kept until it ends; a frame
  with fewer choices ignored for 2 s); desktop digits skip the free row (focus its field). Keeps: presses one at a
  time, the press line's screen-event rules, the highlight rules and their "can't be seen" lines. Goes: re-reading the
  choices from each frame, the free row's digit press, "Chat about this" as a choice button.
- `web/src/ui/QuestionForm.svelte`: the head ("<agent> asks you · N questions"), Answer in terminal (hook path, two
  taps under 700 px) or Keys (keys path), the line under the head, the two sending sentences, the Answered card in the
  form's box. Keeps: fieldsets, rows, own answer, Submit's rules, the height rules, ⌘/Ctrl+Enter.
- `web/src/lib/question.ts`: `via`, `until`, `start` from the row; the face rule (form on the hook path while held;
  keys path while `start`, back to the form unless the owner chose Keys or pressed a key here); `held`; the replies
  (no mismatch or partial on the hook path; partial's line from the reply); the ended-elsewhere lines; the Answered
  card's rows. Tests by table: each row of "When the form is offered", each reply, each ended case.
- `web/src/lib/console.ts`: `controlOf` gives the Answer panel when the row carries a question, whatever its status;
  KEYPAD gains Tab.
- `web/src/ui/ControlSlot.svelte`: the Answered card's dwell, then the prompt box; the status line's words for answered,
  closed in the terminal, answered from another page, partial; Answer in terminal's write (N14).
- `web/src/lib/format.ts`: `agentStatusText` reads "needs you" for a row that carries a question, whatever its status.
- `web/src/client/types.ts`: `RowQuestion` gains `via`, `until`, `start`; `RowDialog` gains `steps`, `step`, `choices`,
  `submit`, `exits` (N15); `AgentRow.asked` (N17). `web/src/client/session.ts`: the answer verb's `release`, `action`
  and `text` writes, each re-asked with its call id like a prompt.
- `web/src/lib/dialog.ts`: the highlight read for N15's rows; the whole parse stays only as the fallback when a row
  has no N15 read. Its sample table stays.
- `web/e2e/` (T-1919's harness): each board's flow as a browser test: the hook form submitted and answered, Answer in
  terminal, the hook's bound, agy's form put aside and back, the keys face's Submit answers on a several-question
  dialog, the free row sending text (never a digit), bounding boxes stable across ↑ ↓ and a mid-repaint frame.
- `web/src/ui/AgentPicker.svelte` (new).
- `web/src/client/session.ts`: `settle(writes, row, stale)`: drops a refusal whose cause ended (by the table above) and
  a done send on working or after 10 s; the re-ask loop for indeterminate (same call id, bounded); a settled-sends list;
  `refusalText("blocked")` points at the Answer panel. Keeps: `Target`, `begin`/`finish`/`dismiss`, call ids.
- `web/src/lib/writes.svelte.ts` (new): the Writes held per project above the page (switching agents keeps drafts and
  unresolved sends), mirrored to `sessionStorage` for a reload (read and write in try/catch; the page works without it).
- `web/src/lib/route.ts`: the agent route's optional view (`history`, `chat`); `href.agent(p, a, view?)`.
- `web/src/App.svelte`: the sidebar's Lead item under the shown project (no other agents); the project badge counts
  waiting agents; the global top bar hidden on the agent route under 700 px; the waiting count in `document.title`.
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
  web.control is on; refused unless the agent is blocked or serve holds its question (N12). Keys: digits, enter, esc today (`port` key names), plus up,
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
- **N12 The agent's question.** Serve holds, in memory, the question an agent asked through its own tool, from the
  hooks in `docs/research/question-hooks.md` (Claude `PreToolUse` on `AskUserQuestion`, OpenCode's `execute.before` on
  `question`, agy's `ask_question`), keyed by agent and the CLI's call id. `AgentRow` gains `question: {id, via,
  until, start, questions: [{header, question, options: [{label, description}], multi, own}]}`:
  - `via: "hook"` (Claude, OpenCode): while the hook waits for the web's answer, whatever the pane's status; `until` is
    when the hook gives up (epoch seconds). Cleared when the hook returns (answered, released, timed out) or the
    agent's turn ends.
  - `via: "keys"` (agy): while the screen shows this question's dialog (its labels match one of its questions);
    `start` true when it is at its start (first question, nothing ticked, no text, no review step; the highlight does
    not count). A record whose dialog is not on the screen is not on the row.
  - A row that carries a question counts as blocked for Needs you, the project badge and the attention feed, also while
    the pane reads `working`.
- **N13 Answer the question.** N1's verb takes `{question: <id>, answers: [{options: [0-based indices], text}]}`.
  Hook path: serve hands the answers to the waiting hook, which returns them to the agent (Claude's `allow` with
  `updatedInput.answers`; OpenCode's replaced `execute`), as T-1918 finds them working; replies `done` (the hook took
  it), `gone`, `busy`. Keys path: serve's walk (`agents.NextKey`), as built; replies `done`, `partial` (with the index
  of the question it stopped at), `mismatch`, `gone`, `busy`.
- **N14 Hand a question to the terminal.** `{question: <id>, release: true}` on the same verb: the hook returns no
  answer, so the dialog opens in the pane. Reply `done`, or `gone`.
- **N15 The dialog as serve reads it.** The kinds' screen reader (built for the walk) on the stream poll's screen:
  `AgentRow.dialog` gains `steps: [{label, answered}]`, `step` (0-based), `choices: [{digit, label, second, ticked,
  free, row}]` (`row` the screen row, so the page can read the highlight), `submit` (the dialog has a submit or review
  step) and `exits: [{name, label}]` (Claude's "Chat about this"). For Codex and permission dialogs too, where the
  reader knows the frame; absent when it does not (the page then parses the screen as today, or shows the keypad).
- **N16 Actions on a dialog.** The verb takes `action: "back" | "next" | "submit" | "chat"`, or `text` alone for the
  free row. Serve picks the kind's keys on the screen it reads, one walk at a time (the walk's rules: read, one key,
  wait for the screen; never the same key twice), and replies `done`, `partial` or a refusal. `submit` is the keys of
  "Sending and after"'s Submit answers row; `text` opens the free row first where the kind needs it.
- **N17 How a question ended** (optional). `AgentRow.asked: {id, how: "web" | "terminal" | "released" | "timeout",
  at}` for 30 s after the question leaves the row, so the status line can say "Answered from another page"; without
  it the page says "Closed".
- **N10 Pane size** on `ScreenText` (`cols`, `rows`), so reflow knows the TUI's width instead of taking the widest row
  as *W*. Optional.

## Open questions for the owner

1. **How long does the hook wait for the web before the terminal gets the question?** The design proposes 15 minutes
   (the header's "needs you" and the form's "until 15:12" say it). Longer suits answering from a phone away from the
   desk; meanwhile the terminal shows no dialog and the agent waits. Recommendation: 15 minutes for trial 5.
2. **While the hook waits, is the terminal's only way in Esc (cancels) or the page's Answer in terminal?** If T-1918
   shows no key in the terminal reaches the question while the hook waits, someone at the keyboard must use the page
   or Esc. Recommendation: accept it; the bound in 1 brings the dialog back by itself.
3. **"Chat about this" only under More keys?** It ends the questions and asks the owner to type. Recommendation: yes;
   it is one tap away there and never next to the choices.

## Notes

- Tools: the Design canvas and a browser were available. Chrome's window would not go narrower than 500 px, so the
  375 px layout was not seen live; the boards draw it at 390 × 844. Boards 10-14 are drawn from the probe's samples
  (`web/src/lib/testdata/screens/`), their colours as the reads carry them.
- The Answer panel boards (A-E) were drawn with the Design canvas from `AnswerPanel.svelte`, `QuestionForm.svelte`,
  `question.ts`, the research's captures and the owner's trial-4 report. No agent waited at a question on the live
  page (http://127.0.0.1:8788) while they were drawn. What the terminal shows while a hook waits ("Running
  PreToolUse hook…" on A1) is a placeholder until T-1918 reports.
- Concern: the hook path makes a waiting question invisible in the terminal for up to the hook's bound. An owner at the
  keyboard who does not look at the page sees an agent that seems stuck working. The bound and Answer in terminal are
  the answers; if trial 5 shows it confuses, the hook can wait a short time (say 30 s) only when no page has the agent
  open, at the cost of a second rule.
- Concern: the keys face still depends on each kind's screen reader (now serve's, N15). It is one reader instead of
  two (the page's parse becomes a fallback), but a CLI release can still blind it; More keys and the screen are the
  fallback.
- Concern: the screen keeps asking for per-TUI knowledge (each kind's frame, its selection glyph or colour, its
  placeholder), and every CLI release can move it. The live rows (N6) catch a change; the fallback (show everything,
  no selection marked) keeps the page usable while a rule is out of date. Chat as the phone's default view keeps most
  reading off the screen.
- Not covered by the samples: wide characters (CJK, emoji) against the terminal's cell width, a URL the TUI broke
  across rows (linked in part), herdr's and Rex's 16-colour palettes (the page uses its own), and a long Rex session's
  read size (serve cuts the rows, the read still carries the scrollback).
