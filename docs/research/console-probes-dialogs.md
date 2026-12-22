# Console probes: keys and dialogs per kind × terminal (Q1, Q2)

Probes Q1 and Q2 of `docs/research/agent-console-plan.md` §2 (T-1799), for N1 (the answer verb), `dialog.digits` and
`dialog.text` per kind, and `web/src/lib/dialog.ts`'s table (`docs/ui/agent-control.md`, Answer panel).

- Date: 2026-12-05, one machine (macOS, Darwin 27.2).
- Versions: herdr 0.9.5, hc 0.1.22, Rex 1.0.1; Claude Code 2.1.337 (haiku), codex-cli 0.172.0 (gpt-6-luna), OpenCode
  2.2.0 (DeepSeek V4.1 Flash), pi 1.7.0 (claude-haiku-4-5), agy 1.5.25 (Gemini 4 Hydrogen low).
- Code: `tests/conformance/live_dialogs.go`, live only and run only when named. `make conformance TIER=live KIND=keys`
  is Q1 (no model call); `make conformance TIER=live KIND=dialogs TURN=1 [AGENTS=claude,…] [TERMINAL=herdr|hc|rex]` is
  Q2 (model calls, about 10 minutes per kind × terminal). `DIALOG_SCREENS=<dir>` saves each dialog's screen with the
  user's e-mail, user and host names, and home dir replaced.
- Method: each terminal through obor's own adapter behind `port.Control` (`Start`, `Prompt`, `SendKeys`, `Write`,
  `Pane`, `Screen`, `ProcessInfo`), in a throwaway session: herdr `--session obor-conf-dlg`, hc
  `HC_SESSION=obor-probe-dlg` under `/tmp`, and Rex a scratch server on its own socket. No obor-kit agent and no
  default session was touched. Each agent start is in a fresh `git init` dir outside any obor project (so it asks for
  trust). Each kind starts with the flags that make it ask:
  - Claude: `--permission-mode default --strict-mcp-config`.
  - Codex: `-a on-request -s read-only -c approvals_reviewer="user"`.
  - OpenCode: an `opencode.json` that asks for `edit`, `bash` and `webfetch`.
  - agy: `--mode accept-edits`.
  - pi: as it is.
- Per kind × terminal, Q2 runs three sets of dialogs:
  - Trust: three starts at the trust dialog, answered with Escape, then down + Enter, then the digit `1`. When `1`
    did not answer it, the start's usual answer follows.
  - Permission: five shell commands that ask, answered with `1`, Escape, a text with Enter, right + Enter, and
    down + Enter. Each command is another program, so a "don't ask again" cannot cover the next.
  - Question: four "which colour: Red, Green, Blue" questions, answered with `2`, Escape, down + Enter, and the text
    `Purple` with Enter.

  "Reported" is what the terminal's `Pane` said while the dialog was on screen. The outcome is read from the command's
  file and the agent's reply mark.

## Answer

- **Q1: one key vocabulary works on all three terminals.** up, down, left, right, shift+left, tab, space and 1-9 type
  the same bytes through herdr's, hc's and Rex's `SendKeys`. Each terminal refuses a name it does not know, so obor
  needs no key map for them (the adapters already pass a name they do not map as it is).
- **Q2: hc and Rex report every Claude, OpenCode and agy dialog as `blocked`, with a useful note**, such as
  "permission: approve Bash: touch perm-1.txt" or "question: answer: Which colour do you prefer? (Red · Green · Blue)".
  **herdr reports them `blocked` with no note at all.**
- **Codex is the gap.** Its trust dialog is unreported on hc and Rex (status `unknown`). Its question is held behind
  shift+left ("? 1 question · ⇧← to answer"): it reads `working` on hc and Rex and `blocked` on herdr while held, and
  in one herdr run Codex printed the question as prose and ended the turn. Its permission dialog is reported
  everywhere.
- **Digits:** a digit alone chooses and confirms in every numbered permission and question dialog: Claude, Codex,
  agy, and OpenCode's question. A digit does nothing at the three trust dialogs (two are unnumbered, Codex's ignores
  it) and at OpenCode's permission dialog, which is one row: `Allow once  Always allow  Reject`, left/right and Enter.
- **Text with Enter reaches a free-text choice only in a question dialog**: Claude ("Type something."), OpenCode
  ("Type your own answer") and Codex ("Other", once opened). It does not reach agy's "Write-in…", where Enter picked
  the selected Red.
- **Text into a permission dialog approves.** The text is dropped, and Enter confirms the selected "Yes" (Claude,
  OpenCode, agy). Codex reads the letters as its shortcuts ("y", "p"). In every kind on every terminal, the probe's
  "No. Do not run it…" ran the command.
- **Escape is not "cancel" everywhere.** It rejects a permission and dismisses a question everywhere. At a trust
  dialog it quits Claude and agy, and sends Codex to its session list.
- **pi has no dialogs**: no trust, every command runs unasked, and there is no question tool. Asked to use one, it once
  answered with a numbered list of its tools in prose, which a screen reader takes for choices.

## Q1: key names through each terminal's SendKeys

A shell pane runs `cat -vet > keys.txt`. Each name is sent alone through the adapter's `SendKeys`, then Enter, so the
file holds one line per name (ESC shows as `^[`, tab as `^I`).

| Name | herdr 0.9.5 | hc 0.1.22 | Rex 1.0.1 |
|---|---|---|---|
| up | `^[[A` | `^[[A` | `^[[A` |
| down | `^[[B` | `^[[B` | `^[[B` |
| left | `^[[D` | `^[[D` | `^[[D` |
| right | `^[[C` | `^[[C` | `^[[C` |
| shift+left | `^[[1;2D` | `^[[1;2D` | `^[[1;2D` |
| tab | `^I` | `^I` | `^I` |
| space | ` ` | ` ` | ` ` |
| 1 … 9 | the digit | the digit | the digit |
| `nosuchkey` | refused: `unsupported key nosuchkey (invalid_key)`, nothing typed | refused: `unknown key "nosuchkey" (try enter, esc, up, ctrl+c, alt+x, f5, a) (invalid_params)` | refused: `rex send-key: invalid key "nosuchkey"` (exit 2) |

The names need no mapping on any terminal (`herdrKeys`, `hcKeys` and `rexKeys` pass a name they do not map as it is;
hc lowercases it). The new port names can be these exact words.

## Q2: the table per kind × terminal

"Reported" is whether the terminal's `Pane` said `blocked` while the dialog was up, with its `Note`. "Digits",
"arrows" and "text" say whether that answer did what it means:

- digits: chose and confirmed alone, with no Enter;
- arrows: down (or right) and Enter chose the next choice;
- text: text with Enter reached a free-text choice.

The keys' effects are the agent's own and were the same on all three terminals, except where a cell says otherwise.

| Kind | Dialog | herdr: reported | hc: reported | Rex: reported | Digits | Arrows | Text |
|---|---|---|---|---|---|---|---|
| claude | trust | yes, no note | yes, "permission: trust this folder" | yes, same | no (unnumbered) | yes: down + Enter trusts | n/a |
| claude | permission | yes, no note | yes, "permission: approve Bash: touch perm-1.txt" | yes, same | yes | yes (choice 2) | no: Enter approves |
| claude | question | yes, no note | yes, "question: answer: Which colour do you prefer? (Red · Green · Blue)" | yes, same | yes (Green) | yes (Green) | yes ("Type something.") |
| codex | trust | yes, no note | **no** (status `unknown`) | **no** (status `unknown`) | no (`1` ignored) | down + Enter is choice 2, "Back to Agent Command Center" | n/a |
| codex | permission | yes, no note | yes, "permission" | yes, "permission" | yes | yes (choice 2) | no: letters are shortcuts, it ran |
| codex | question | `blocked` while held behind ⇧←, no note | **no** (`working`), after shift+left opened it | **no** (`working`), after shift+left opened it | yes on Rex (Green) | not seen (no dialog at that instance) | yes on hc (Purple, choice "Other") |
| opencode | trust | none shown | none | none | — | — | — |
| opencode | permission | yes, no note | yes, "permission: Permission needs input" | yes, same | **no** (one row, `1` ignored) | right + Enter: "Always allow". Down **leaves the dialog** for the work panel | no: Enter allows once |
| opencode | question | yes, no note | yes, "question: Input needs response" | yes, same | yes (Green on herdr and Rex) | yes (Green) | yes ("Type your own answer") |
| pi | all three | none: pi has no dialogs | none | none | — | — | — |
| agy | trust | yes, no note | yes, "permission: Trust this folder?" | yes, same | no (unnumbered) | down + Enter is "No, exit": quits agy | n/a |
| agy | permission | yes, no note | not run (quota) | not run (quota) | yes | yes (choice 2) | no: Enter approves |
| agy | question | yes, no note | not run (quota) | not run (quota) | yes (Green) | yes (Green) | **no**: Enter chose the selected Red |

Gaps in the run:

- **agy's turns ran on herdr only.** agy's account quota ran out after the first herdr run ("Individual quota
  reached… Resets in 79h"); hc and Rex reached only agy's trust dialog.
- **Replies on hc.** After a Claude or Codex turn, hc's visible screen holds the agent's input box and little else.
  The conversation scrolled past what `Screen` reads, so hc's question rows read "no reply" even where the dialog
  closed on the key. The keys' outcome is from herdr and Rex, where the same keys gave Green and Purple.
- **OpenCode's first command.** OpenCode did not ask for its first command (`touch`) in the matrix runs on any
  terminal, though `bash: ask` was set, and asked for the later ones. Its `1` result is from the first herdr run,
  where it asked: `1` left the dialog up and the command did not run.

## Q2: each kind's dialogs

The screens are in `web/src/lib/testdata/dialogs/` (below). The choices and hints are as the agent drew them.

**Claude.**

- Trust: `❯ No, exit` / `Yes, I trust this folder`, `Enter to confirm · Esc to cancel`, unnumbered, the cursor on
  "No, exit". down + Enter trusts; Escape quits Claude; `1` does nothing.
- Permission: `Do you want to proceed?`, `❯ 1. Yes` / `2. Yes, and always allow access to <dir> from this project` /
  `3. Yes, and switch to auto mode` / `4. No`, `Esc to cancel · Tab to amend`. `1` approves at once; down + Enter is
  choice 2; Escape rejects and ends the turn. right + Enter and text + Enter both approve (Enter on choice 1).
- Question: `☐ Colour` / `Which colour do you prefer?` / `❯ 1. Red` … `3. Blue` / `4. Type something.` /
  `5. Chat about this`, each choice with a description line under it, `Enter to select · ↑/↓ to navigate · Esc to
  cancel`. `2` answers Green at once; Escape dismisses it with no answer and the turn ends; `Purple` + Enter answers
  Purple.

**Codex.**

- Trust: `Trust this folder? …` / `› 1. Trust and continue` / `2. Back to Agent Command Center`,
  `enter continue · esc back`. Enter trusts; `1` does nothing. Escape and down + Enter both leave for Codex's session
  list (`? help ↑/↓ move enter open n new`); Codex does not exit.
- Permission: `$ touch perm-1.txt` / `› 1. Yes, proceed (y)` / `2. Yes, and don't ask again for commands that start
  with `…` (p)` / `3. No, and tell Codex what to do differently (esc)`, `Press enter to confirm or esc to cancel`. `1`
  approves; Escape declines; down + Enter is choice 2. Typed text presses the letter shortcuts: the probe's text ran
  the command.
- Question: held. The turn shows the question as a list (`? Which colour do you prefer?  • Red • Green • Blue`) and
  `? 1 question · ⇧← to answer`; keys typed meanwhile go to the input as "Queued follow-up inputs". shift+left opens
  `› 1. Red` … `3. Blue` / `4. Other`, `enter submit  ⌃] skip  ⇧→ main prompt`. `2` answers Green; text + Enter goes
  to "Other" (Purple); Escape closes it while the turn keeps working. In one herdr run Codex printed the question as
  prose (`? Colour  • Red • Green • Blue`), with no hint, and ended its turn with nothing to answer.

**OpenCode.**

- No trust dialog.
- Permission: `△ Permission required` / `$ touch perm-1.txt` / `Allow once   Always allow   Reject`,
  `⇆ select  enter confirm`, a row with no digits. right + Enter allows always; Escape rejects; text + Enter allows
  once; `1` does nothing. down moves the focus to the background-work panel (`Subagents  Shell  Terminals`); Enter
  opens it, and the permission stays pending (`blocked`).
- Question: `Questions` / `Which colour do you prefer?` / `1. Red` … `3. Blue` / `4. Type your own answer` in the
  `┃` gutter, no selection mark, `↑↓ select  enter submit  esc dismiss`. `2` answers Green; Escape dismisses; `Purple`
  + Enter answers Purple.

**agy.**

- Trust: `Do you trust the contents of this project?` / `> Yes, I trust this folder` / `No, exit`,
  `↑/↓ Navigate · enter Confirm`, unnumbered. Enter trusts; down + Enter and Escape both quit agy; `1` does nothing.
- Permission: `Requesting permission for: touch perm-1.txt` / `Run this command?` / `> 1. Yes, run command` /
  `2. Yes, and always allow in this conversation for commands that start with 'touch'` / `3. Yes, and always allow for
  commands that start with 'touch' (Persist to settings.json)` / `4. No, cancel`, `↑/↓ Navigate · tab Amend`,
  `esc to cancel`. `1` approves; down + Enter is choice 2; Escape cancels; text + Enter approves.
- Question: `Question 1/1: Which colour do you prefer?` / `> 1. Red` … `3. Blue` / `4. Write-in...`,
  `↑/↓ Navigate · enter Select · esc Skip`. `2` and down + Enter answer Green; Escape skips; `Purple` + Enter answered
  Red, the selected choice: the write-in has to be selected first.

**pi.**

- No trust dialog. All five commands ran unasked on every terminal.
- No question tool. Once it answered with its tools as a numbered list (`1. read - Read file contents` …): kept as a
  no-dialog screen.

## The dialogs no terminal reports

A dialog `can.answer` would never offer, to be answered in the terminal (the guide's list):

- **Codex's trust dialog on hc and Rex**: status `unknown`, as `hc-probes.md` P1 found. herdr reports it.
- **Codex's question on hc and Rex**: `working` while held and after shift+left opens it. herdr reports `blocked`
  while it is held, so on herdr the panel would come up with no choices on screen and digits that go to the input.
  Codex sometimes prints the question as prose and asks nothing.
- No other dialog went unreported. Claude's, OpenCode's and agy's trust, permission and question dialogs were
  `blocked` on every terminal the run reached (agy's permission and question on herdr only).

herdr's `blocked` never carries a note, so on herdr the panel's head has only "Waiting at a dialog" and the screen.

## What this means for N1, `dialog.digits`, `dialog.text` and `dialog.ts`

- **N1's key set:** enter, esc, up, down, left, right, tab, space and 1-9 work identically on herdr, hc and Rex. Add
  left and right to the plan's list: OpenCode's permission row needs them. shift+left is the one key that opens Codex's
  held question; whether it joins the set is the lead's call (Codex's question is unreported on two terminals anyway).
- **`dialog.digits`:**

  | Kind | permission | question | trust |
  |---|---|---|---|
  | claude | true | true | false |
  | codex | true | true, once opened | false |
  | opencode | false (a row: ← → Enter) | true | — |
  | agy | true | true | false |

  Digit buttons fit the numbered dialogs and nothing else; the keypad covers the rest.
- **`dialog.text`:** true only for a question whose screen shows a free-text choice (`dialog.free`, its digit, read by
  serve from the screen, under any note): Claude, OpenCode, and Codex once opened. False for agy (its write-in needs
  selecting first), for Claude's review tab (`1. Submit answers` / `2. Cancel`: Enter submits), and for every
  permission and trust dialog. **Never type text into a
  permission dialog.** Enter confirms the selected choice, which is an approval, and Codex's letters are shortcuts. The
  answer verb's `text` must be refused unless the dialog is a question; the plan's rule that a lane worker takes keys
  only is right for this reason too.
- **Escape on the keypad** rejects or dismisses at a permission or question dialog, but quits Claude and agy at
  their trust dialog. The keypad should say so, or the trust dialog stays a terminal-only dialog. Today it is answered
  by obor's start (`startPastDialog`) or in the terminal.
- **`dialog.ts`:**
  - Choices are lines `N. label`, with a selection mark that differs by kind: `❯` (Claude), `›` (Codex), `>` (agy),
    none (OpenCode's question, inside a `┃` gutter). Claude's question has a description line under each choice, and
    a fifth choice after a rule.
  - The two unnumbered trust dialogs and OpenCode's permission row have no digits, so they get the keypad alone.
  - Read choices only while the status is `blocked`: pi's prose list and Codex's prose question are numbered or
    bulleted lists on a screen that is no dialog.
  - Arrow choices differ: a second choice is "don't ask again" in Claude, Codex and agy (agy's third persists to
    settings.json). The button labels must show the line's own text, as the design says.

## Test data

`web/src/lib/testdata/dialogs/<kind>-<terminal>-<dialog>.txt`: the screen's last 30 lines, plain text, one file per
dialog, as it showed when first up. A Codex trust line is cut at the screen's width.

| File | What |
|---|---|
| `claude-{herdr,hc,rex}-trust.txt` | Claude's trust dialog: unnumbered, cursor on "No, exit" |
| `claude-{herdr,hc,rex}-permission.txt` | Claude's Bash permission: 4 numbered choices |
| `claude-herdr-trust-worktree.txt` | Claude's trust dialog in a git worktree: "Trust this repository?" |
| `claude-herdr-permission-narrow.txt` | Claude's file permission on a 47-column pane |
| `claude-{herdr,hc,rex}-question.txt` | AskUserQuestion: 4 numbered choices with descriptions, "Type something else" |
| `codex-{herdr,hc,rex}-trust.txt` | Codex's trust dialog: 2 numbered choices |
| `codex-{herdr,hc,rex}-permission.txt` | Codex's shell approval: 3 numbered choices with letter shortcuts |
| `codex-herdr-question.txt` | Codex's question held behind "⇧← to answer" (herdr said `blocked`; no choices on screen) |
| `codex-{hc,rex}-question.txt` | Codex's question after shift+left: 4 numbered choices, "Other" |
| `opencode-{herdr,hc,rex}-permission.txt` | OpenCode's permission: one row, no digits |
| `opencode-{herdr,hc,rex}-question.txt` | OpenCode's question: 4 numbered choices in the `┃` gutter, no mark |
| `agy-{herdr,hc,rex}-trust.txt` | agy's trust dialog: unnumbered, cursor on "Yes" |
| `agy-herdr-permission.txt` | agy's command permission: 4 numbered choices (from the first herdr run) |
| `agy-herdr-question.txt` | agy's question: 4 numbered choices, "Write-in..." (from the first herdr run) |
| `pi-hc-no-dialog-prose-list.txt` | no dialog: pi's numbered list of its tools in prose (status `done`) |

## Side effects

- Trust answers saved the scratch dirs in the user's own configs: 10 `[projects."…"]` entries in `~/.codex/config.toml`
  and 17 project entries in `~/.claude.json`, all under `/private/var/folders/…/T/obc-dlg-*`, `/tmp/obd-*` or
  `/tmp/obdr-*`. They are left for the owner to remove, as the earlier probes' entries were.
- agy's account quota ran out mid-run ("Individual quota reached", resets in about 79 h). Another lane ran agy's live
  tier on the same account at the same time.

## Not verified

- agy's permission and question dialogs on hc and Rex (the quota), and whether they report a note there.
- Codex's question: why it is sometimes held and sometimes printed as prose. Also arrows inside it, and herdr with it
  opened.
- OpenCode asking for no permission on its first `touch` while asking for later commands.
- The replies to Claude's and Codex's question on hc (the visible screen after the turn). A row that reads `Recent`
  would tell.
- Codex's update dialog and agy's auth dialog (`rex-probes.md` R3): neither came up.

## Claude Code with the session's name in a rule (owner trial 2, 12-06)

Claude Code now draws the session's name in a rule (`──── … ──── obor-kit ob-lead ─`): the input box's top rule, and a
line at the screen's bottom under a dialog's hint. Both Claude versions are in the field; the rules read both.

- Input box (`kinds/claude/kind/chrome.go`): a full-width rule that ends in a label counts as a rule (`ruleRow`), so the
  named rule above the `❯` row and a plain rule below it are the box. A question dialog ends in the named rule right
  after its hint, which is no box.
- Question (`kinds/claude/kind/dialog.go`): the named rule at the bottom is skipped before the hint is read. The hint
  reads `Enter to select · Tab/Arrow keys to navigate · Esc to cancel` (`· ctrl+g to edit in Vim` while the free choice
  holds text) as well as `↑/↓ to navigate`. A several-question dialog has a tab row (`←  ☐ Defaults  ☐ Release  ✔
  Submit  →`); its `Type something.` choice sits above a rule and `Chat about this` below it. Typing edits that row in
  place (`❯ 3. Keep them for now`), so the free choice is found by its place: a numbered choice, a rule, `N+1. Chat
  about this`. The last tab (`Review your answers`, `❯ 1. Submit answers`, `2. Cancel`) has no hint; its last two rows
  make it a question.
- Test data: `kinds/claude/kind/testdata/screens/claude-{box-working,question-tabs,question-typing,question-last}.txt`
  (the screen API on the lead's pane).

## Claude Code 2.1.355's dialogs (2026-12-22)

Claude Code 2.1.355 draws its three dialogs anew, the same on herdr, hc and Rex. This section replaces the Claude rows
above on how a dialog looks; the rule (`kinds/claude/kind/dialog.go`) reads this form alone. The keys are the same: a
digit answers a single choice and ticks a multi-select's row.

- Hint, every dialog: lowercase, its parts in this order, `esc to cancel` always last. A narrow pane drops some
  (`enter to select · esc to cancel` at 47 columns), then wraps the hint after a `·`.
- Question: under a rule, the title `Ask · Colour`; several questions are the tabs `Ask  Colour ✔   Fruits   Submit`, `✔` on
  an answered one. A question's text of more than one row stands behind a `│` gutter. The last choice is always the free
  one, `Type something else`; typed text takes the label's place. There is no `Chat about this`.
- The free choice's digit selects its row and answers nothing; text typed then lands in that row.
- Multi-select: the free choice is `4. [ ] Type something else`, then an unnumbered `Submit` (`Next` before another tab).
  Alone it has no review tab: Enter on `Submit` submits.
- Review tab: `Colour:  Green` per question, `1. Submit answers`, `2. Cancel`, and a hint.
- A short pane scrolls the choices: `↑` and `↓` mark the first and last one shown, and `+1 more option` counts the hidden.
- Permission: the title and choices as before, the hint `tab to amend · ctrl+x r to report unwanted prompt · esc to
  cancel`. Trust: `Trust this folder?`, the same two choices, `enter to confirm · esc to cancel`. In a
  git worktree (a lane) it reads `Trust this repository?`, the main checkout, `Opened from <worktree>` and `Yes, I trust
  this repository`.
- herdr 0.9.5 reads many of these question screens as `idle`: there obor's own rule is what sees the dialog.
- Test data: the `claude-*` files of `web/src/lib/testdata/{dialogs,questions}` and `tests/conformance/testdata/question`
  (`keys`: two questions; `multi`, `single`; `short`: a 14-row pane).
