# Console probe Q8: the screen with colours and links, per terminal

Probe Q8 for obor web's agent console (`docs/research/agent-console-plan.md`; owner decision 12-05 in
`docs/decisions.md`: obor web carries no PTY stream). The question, per terminal: which read and stream forms its API
offers, what each one carries (colours, styles, OSC 8 links, cursor, scrollback), what a read costs, and which form obor
should read so the console's Screen view and Answer panel (plan W4) look like the terminal. Per kind: whether the
TUI's own input area can be told on screen (idle, working, at a dialog), so the page can hide it. No product code
changed.

- Date: 2026-12-05, one machine (macOS, Darwin 27.2).
- Versions: herdr 0.9.5 (protocol 22), hc 0.1.22, Rex 1.0.1 (API revision 31). Claude Code 2.1.337 (haiku), Codex
  0.172.0 (luna), OpenCode 2.2.0 (deepseek), pi 1.7.0 (pi-live). agy was not run (see Skipped).
- Repeatable part: SC-L0 and SC-L1 in `tests/conformance/live_screen.go`. Run them with
  `SCREEN=1 make conformance TIER=live TURN=1 KIND=<kind> TERMINAL=herdr|hc|rex`. With `SCREEN=1` a terminal tier
  runs these rows in place of WW-L1. Without `TURN=1`, only the idle read runs (hc and Rex).
- Samples: `web/src/lib/testdata/screens/<terminal>-<kind>-<idle|working|dialog>.<txt|ansi|html|vt>` and
  `<terminal>-shell.<ext>`. Each holds the content exactly as the API returned it, decoded from its JSON string.

## Answers first

| | herdr | hc | Rex |
|---|---|---|---|
| Styled snapshot read | **yes**: `pane.read` `format: "ansi"`, `strip_ansi: false` | **no**: `terminal.read` is text only | **yes**: `format` `vt` (escapes) or `html` (inline styles) |
| Colours | 16 (as `38;5;n`), 256, truecolour | none | 16 (as `38;5;n`), 256, truecolour |
| Bold, italic, underline, inverse, dim | all kept | none | all kept |
| OSC 8 links | **dropped** (the link text stays, the URI goes) | dropped (text only) | **kept** (`vt`: `ESC]8;id=…;URI ESC\`; `html`: `<a href>`) |
| Cursor | none | none | `vt` with `extra_cursor`: one `CSI row;col H` at the end |
| Scope of a read | `source: visible`: the viewport only | `lines: 0`: the screen only | always the screen **and the whole scrollback** (no screen-only option); `max_bytes` pages it |
| Stream form | none public (`pane.output_changed` exists in the server but is not a subscription type) | `terminal.attach`: framed raw stream, first paint then live bytes; `observe: true` watches only. Frame layout undocumented | `data.connect`: a one-time ticket for a WebSocket at `/api/data` (subprotocol `rex.data.terminal.v1`) that "streams a block's content as it changes", on a connection attached with `session.attach`. Message layout beyond HELLO/REJECT undocumented. `rex events` carries no output |
| Cost per read | 0-2 ms, one socket call | 0 ms, one socket call | ~40 ms, one `rex` CLI process |
| Size, styled vs text (Claude dialog) | 2971 vs 1573 bytes (gzip 688 vs 527) | — | vt 1568, html 3173 vs text 887 (gzip 459, 546 vs 309) |
| How its own app draws | a private client socket (`herdr-client.sock`, endpoint `endpoint.surface-delta.v1`: server-side cell frames and patches) | `hc attach` uses `terminal.attach` (the same framed stream) | the app ships libghostty's renderer; presumably fed by the data connection (not verified) |

| Kind | Dialog reached (status) | Selected choice shows by | OSC 8 links it prints |
|---|---|---|---|
| claude | question dialog (AskUserQuestion); `blocked` on herdr, hc and Rex | glyph `❯` **and** colour (`38;2;177;185;249` on glyph and label) | on Rex, yes (the URL); on herdr it prints `label (URL)` as text; on hc it emits a link that hc's text drops (the URL is lost) |
| codex | command approval (`-a on-request -s read-only`, `approvals_reviewer="user"`); `blocked` | glyph `›` **and** bold + inverse on the whole line | on Rex, yes (the URL); on herdr it prints `label (URL)` as text; on hc the URL is lost (a link hc's text drops) |
| opencode | question tool; `blocked` | **style alone**: the selected line has another background (`48;2;40;44;52` vs `48;2;33;37;43`) and foreground; the text has no marker | none on any terminal: it shows the label only, or (one Rex run) `probe (URL)` as text, as its model wrote it |
| pi | no dialog: pi has none of its own | — | on Rex, yes (the URL); on herdr the label is underlined and the URL lost; on hc the URL is lost |

No kind linked the file path `.obor/config.json`: OSC 8 carries URLs only, in this sample.

The TUI's input area (the page may hide it, its own box being the input; details in its section):

| Kind | Idle and working: the input area is | Told by | Cursor (Rex `vt`) | At a dialog |
|---|---|---|---|---|
| claude | 3 rows: a `─` rule, the `❯ ` row (its text rows), a `─` rule; 2 status rows below it | text: the last `❯` row between two full-width `─` rules | on the `❯` row, column 3 | the box is gone: the dialog takes its place (cursor on the selected choice) |
| codex | the `› ` row (bold, placeholder "Ask Codex to do anything"), no frame; a blank row and 3 status rows below | text: the last row starting with `› ` above the status rows | on the `›` row, column 3 | the box is gone; the choices use `› ` too (`› 1. Yes, proceed`), so a numbered `› n.` row is a choice, not the box |
| opencode | a left-bordered box: `┃` rows, its last `┃` row holding the agent and model line, then a `╹▀▀▀` bottom row; 1 status row below | text: the last run of `┃` rows ending at the `╹▀` row, after a blank row (the transcript's messages use `┃` too) | inside the box, column 6 | the box is gone: the question's `┃` rows take its place, with no `╹▀` row below |
| pi | 3 rows: a `─` rule (cyan, `38;5;6`), the input row, a `─` rule; 2 status rows below | text: the last two full-width `─` rules; working writes `── ⠦ Working ──` into the top rule | on the input row, column 1 (drawn inverse, `7`) | no dialog |

Every input area is told from text, so hc's text read suffices for this. Only Rex's `vt` gives a cursor row; it always
falls on the input row, never at the top or bottom of the area. A typed draft was probed on herdr for every
kind: their boxes grow upwards with the draft (their Q9 samples); the hc and Rex reads' drafts were not read.

**Recommendation.** Read a styled snapshot where the terminal offers one, on the stream's existing one-second poll
(`internal/web/session.go`: 60 lines a second, sent only when changed), and send it only when it changed, as the text
is sent today. This fits the no-PTY-stream decision. Only hc needs a stream for styles. herdr and Rex give them in a
snapshot, and Rex's `data.connect` stream is not needed.

- **herdr**: `pane.read` of `visible` with `format: "ansi"` and `strip_ansi: false`. Both are needed: either alone
  answers with no escapes.
- **Rex**: `format` with `format: "vt"`, `trim: true` (and `extra_cursor` if the page shows the cursor). The answer
  is the whole scrollback, as obor's text read is today, and the last lines are cut on obor's side. `max_bytes` pages
  from the start, so it cannot fetch only the end. The read costs about 2-3 times the text bytes. It is a growing cost
  in a long session (not measured).
- **hc**: the text read, with the page linkifying plain `http(s)` URLs. Ask hc's author for a `format` argument on
  `terminal.read`. Its `attach` first paint would give styles, but the frame layout is undocumented, and speaking it
  would be the fragile dependency on another tool's undocumented behaviour that `AGENTS.md` warns of.

The page parses one subset (below), the same for herdr and Rex. A terminal without styles falls back to today's text
view plus URL linkifying. The Answer panel must not depend on styles to answer: OpenCode's selected choice shows by
style alone, so on hc the panel can show the choices but not which one is selected. Digits answer regardless (plan
decision 4).

## What the page must parse

The subset that covers every sample:

- **SGR** (`CSI … m`): reset `0`; bold `1`, dim `2`, italic `3`, underline `4`, inverse `7` (and their resets
  `22`-`27`); foreground and background `38;5;n` / `48;5;n` (0-15 are the theme's 16 colours: both terminals re-encode
  `31` as `38;5;1`), `38;2;r;g;b` / `48;2;r;g;b`, and `39` / `49`. No sample had a bare `30`-`37` or `90`-`97`, but a
  parser should take them as the same 16 colours.
- **OSC 8** (`ESC ] 8 ; params ; URI ST`, ST being `ESC \` or BEL): Rex only. An empty URI closes the link. Show it
  as a link only for `http`/`https` URIs. A file URI (`file://`) is a path on the agent's machine, not the viewer's.
- **Rows**: `\r\n` between rows on herdr and Rex. Each herdr row starts with `ESC[0m`.
- **Rex `vt` only**: `CSI n C` (cursor forward, n spaces) inside rows, and one final `CSI row;col H` (the cursor,
  from `extra_cursor`). Everything else (`CSI ? … h/l` modes, `extra_*` blocks not asked for) is ignored.
- **Anything else** (unknown CSI, OSC, charset selection): dropped, never shown as text.

Rex's `html` needs no parser, but it is markup from the terminal. Showing it means sanitizing it (only `span` with
`style` colour, weight and decoration, and `a href` to http/https), which is more code than the SGR subset. `vt` is the
better form for the page; `html` serves as a cross-check in tests.

## herdr

**Docs.** `herdr --skill` ("Use `--format ansi` when colors and terminal styling are evidence. Otherwise use text.";
read sources `visible`, `recent`, `recent-unwrapped`, `detection`; `--lines` reaches into host scrollback, and
"Alternate-screen rows do not enter ordinary host scrollback"). `herdr api schema --json`:
`PaneReadParams {pane_id, source, lines, format: ReadFormat = "text", strip_ansi = true}`, `ReadFormat` enum
`["text", "ansi"]`, `PaneReadResult {…, source, format, text, revision, truncated}`. Subscriptions
(`events.subscribe`): `pane.output_matched` (a match on a read, with a `PaneReadResult`), `pane.scroll_changed`, and
pane and agent lifecycle events. There is no output stream. The server has a `pane.output_changed` event
(binary strings) that is not a subscription type in the schema. obor reads `pane.read` with `strip_ansi: true` and no
format (`internal/herdr/socket.go:544`, `paneRead`).

**Its app.** The TUI attaches to a second socket, `herdr-client.sock` (binary strings: `endpoint.surface-delta.v1`,
`PaneSurfaceFrame`, `PaneSurfacePatch`, `CellData`, `FrameData`). The server renders cells and sends frames and
patches. This protocol is private and not in the API schema.

**Live (SC-L0, the shell line).** `format: "ansi", strip_ansi: false` keeps bold, italic, underline, inverse, 256
and truecolour, re-encodes `31` as `38;5;1`, and **drops the OSC 8 link** (the word `LINK` stays). Both switches are
needed: `format: "ansi"` with `strip_ansi` left out answers with no escapes, and `format: "text", strip_ansi: false`
too. No cursor sequences. Rows end in `\r\n`, and each row starts with `ESC[0m`.

The saved samples, bytes (gzip). Every read took 0-2 ms (one at 102 ms).

| Kind, state | text | ansi |
|---|---|---|
| claude idle | 1475 (433) | 2319 (586) |
| claude working | 1708 (612) | 3240 (822) |
| claude dialog | 1573 (527) | 2971 (688) |
| codex idle | 577 (342) | 1759 (520) |
| codex working | 863 (475) | 2777 (701) |
| codex dialog | 1000 (532) | 3325 (769) |
| opencode idle | 890 (357) | 8900 (616) |
| opencode working | 1111 (423) | 10366 (757) |
| opencode dialog | 757 (416) | 12178 (759) |
| pi idle | 1739 (614) | 4009 (819) |
| pi working | 1797 (579) | 4896 (752) |

SGR seen in the agents' ansi reads (the rows' facts): mostly truecolour (Claude, Codex, OpenCode), 256-colour and dim,
italic, underline (pi), bold (Codex, Claude), inverse (Codex's selection, pi's cursor cell). The viewport here was
40 rows × 119 columns. OpenCode paints every cell's background, so its ansi read is 10-16 times its text, but gzip
brings it to under twice the text.

Link behaviour on herdr: Claude and Codex print `probe (https://example.com/sc-probe)` as text (they see no hyperlink
support), so the URL is on the screen and the page can linkify it. pi underlines `probe` and its URL is lost (OSC 8
dropped). OpenCode prints `SCL5 probe .obor/config.json` with no URL.

## hc

**Docs.** `hc --skill` (`hc read` prints "screen plus history"; `read --lines 0` "reads only the visible screen";
history reads of a full-screen app scroll it unless it is working, blocked or in error). The OpenRPC schema
(`internal/hc/testdata/hc-0.1.21.openrpc.json`, and `rpc.discover` on the live 0.1.22 core):
`terminal.read {caller, lines, terminal}` → `ReadResult {text, complete, how, why}`, "The screen plus `lines` of
history as text". `terminal.attach {caller, cols, rows, display, history, observe, resize_notifications, resumed,
terminal}` → `AttachResult {channel, terminal, resize_notifications, automatic_input}`: "Open a raw stream to a live
terminal on this framed connection … Stream channel: first paint, then live bytes. Send keys as DATA on it; RESIZE,
FOCUS, FACTS, CREDIT and CLOSE frames control it." `hello {framed: true}` switches a connection to framed mode. The
frame layout (header, kinds, credit) is in neither the schema nor `hc --skill` nor `hc --help`. obor reads
`terminal.read` with `lines: 0` (`internal/hc/client.go:365`, `read`).

**Live.** `terminal.read` with `format: "ansi"` is answered as a plain read: hc ignores the unknown argument, and no
escape comes back. The SC-L0 line reads as `BOLD ITAL UNDER INV C16 C256 TRUE LINK SC42`. No styles, no link.

The saved samples, bytes (gzip); 119-120 rows each, every read 0 ms.

| Kind | idle | working | dialog |
|---|---|---|---|
| claude | 2146 (447) | 2278 (613) | 2342 (649) |
| codex | 609 (326) | 841 (439) | 1169 (578) |
| opencode | 2432 (499) | 2681 (600) | 2559 (683) |
| pi | 2827 (746) | 3157 (873) | — |

The scratch core's terminals are 200 × 120 (hc's headless default). Claude, which sees `TERM_PROGRAM=ghostty`, prints
`SCL5 probe .obor/config.json`: the link's URL is only in the OSC 8 sequence, which the text read drops.

**Its app.** `hc attach` uses `terminal.attach` (the core's own refusal of an unframed attach says "send hello with
framed: true first, or use `hc attach`"): the first paint, then the live bytes. A one-shot
`observe` attach (first paint, then close) would be a styled snapshot. It is the only styled form hc has.

## Rex

**Docs.** `rex capture --help` ("Text is the default format. HTML preserves rendered styling. VT preserves terminal
control sequences"; about 64 MiB of scrollback per terminal) and `rex skill show`. The terminal block's `format`
method (`com.superlogical.terminal.format`, the call obor's `Recent` and `Screen` make: `internal/rex/control.go:137`,
`format`): `format` `text`, `html` ("HTML with inline styles") or `vt` ("escape sequences that redraw the screen with
its colors and styles"); `trim`, `unwrap`; `extra_cursor`, `extra_hyperlink`, `extra_style`, `extra_modes`,
`extra_palette` and more, all "Only used with the vt format"; `max_bytes` with `blob_read` for the rest, at most
960 KiB a reply. No argument picks the screen alone: every read returns the screen and the whole scrollback
(`internal/rex/testdata/rex-api-19.describe.json`, revision 19; the live 1.0.1 describe shows the same `format`
argument). `rex events` carries block events such as `process_changed` and `program_status_changed`: no output.

**Its stream.** The live 1.0.1 server (revision 31, SC-L0's method list) has `data.connect`: "Get a one-time ticket
for opening a data connection to a block. A data connection streams a block's content as it changes, such as a
terminal's output." It takes `session_id`, `block_id`, `data_ref_id` (`terminal`) and `subprotocol`
(`rex.data.terminal.v1`). Its notes say: "The connection must be attached to `session_id` with `session.attach` or
`session.bootstrap`… open a WebSocket to `/api/data` on the server and send the ticket in the HELLO message." So a
stream needs a long-lived API connection (obor's adapter runs one `rex api call` process per call) and a WebSocket
whose terminal subprotocol is not described. `session.attach` itself gives the session's layout view and its events,
not screen content. Not probed further: a snapshot already gives the styles.

**Live (SC-L0).** `vt` keeps bold, italic, underline, inverse, 256 and truecolour, re-encodes `31` as `38;5;1`, and
**keeps the OSC 8 link** (`ESC]8;;https://example.com/sc ESC\ LINK ESC]8;; ESC\`). `html` gives a
`<div style="font-family: monospace; white-space: pre;">` with styled spans and `<a href="https://example.com/sc">`.

The saved samples, bytes (gzip); 24 rows (the block's size, and the scrollback was short). Every read took 37-68 ms.

| Kind, state | text | html | vt | OSC 8 links in vt |
|---|---|---|---|---|
| claude idle | 1196 (425) | 4870 (749) | 2451 (646) | 1 (the URL) |
| claude working | 1264 (537) | 4905 (841) | 2533 (751) | 1 |
| claude dialog | 887 (309) | 3173 (546) | 1568 (459) | 0 (scrolled off) |
| codex idle | 436 (295) | 5034 (643) | 2191 (528) | 2 (the URL) |
| codex working | 648 (405) | 7373 (841) | 3175 (720) | 2 |
| codex dialog | 541 (318) | 2703 (595) | 1332 (503) | 0 |
| opencode idle | 851 (374) | 12114 (835) | 6067 (670) | 0 |
| opencode working | 772 (345) | 13354 (894) | 6572 (737) | 0 |
| opencode dialog | 482 (267) | 15346 (826) | 7394 (641) | 0 |
| pi idle | 1047 (360) | 4433 (658) | 2449 (519) | 4 (the URL) |
| pi working | 1016 (373) | 3591 (602) | 2231 (479) | 0 |

Claude on Rex emits `ESC]8;id=1rpmt5g;https://example.com/sc-probe ESC\probe ESC]8;; ESC\`. The file path
`.obor/config.json` is not linked. The `vt` form draws runs of spaces as `CSI n C` and ends with the cursor's
`CSI 21;3H`.

**Its app.** The Rex app ships libghostty's renderer (`/Applications/Rex.app/Contents/Resources/
swift-ghostty_GhosttyRender.bundle`). The data connection above is presumably how it gets a terminal's bytes (not
verified).

## The dialog's selected choice

What the Answer panel (W4) can learn from each form:

- **Claude**: `❯ 1. Red` in the text, and the glyph and label in `38;2;177;185;249` where the other choices are grey
  (`38;2;153;153;153`). Text alone is enough to find the selection.
- **Codex**: `› 1. Yes, proceed (y)` in the text, and the whole line bold and inverse. Text alone is enough.
- **OpenCode**: no marker in the text (`┃  1. Red` like the rest); only the background and foreground of the selected
  line differ. **Text alone cannot tell the selection**: on hc (text only) the panel cannot show which choice is
  selected for OpenCode. Since choice buttons press a digit (plan decision 4), the panel does not need the selection
  to answer, only to show it.
- **pi**: has no dialog.

## The TUI's input area

Owner 12-05: no typing in place; the page's box is the input, so the page may hide the TUI's own input box from the
rendered screen. The question: can its rows be told on screen, from the top and the bottom, idle, working and at a
dialog. The `scInput` lines of SC-L1 give the last rows of each state's styled read (the `-n` rows below count from
the bottom). The samples are `<terminal>-<kind>-<idle|working|dialog>.*`; Q9 adds the draft samples
(`<terminal>-<kind>-draft-<n>.*`) and OpenCode's home screen (`herdr-opencode-home.*`).

- **Claude** (identical on the three terminals): `-5` a full-width `─` rule (`38;2;136;136;136`), `-4` `❯ ` (the input
  row), `-3` a `─` rule, `-2` the status line (cwd, model, session title), `-1` the mode line (`⏵⏵ auto mode on`;
  working adds `· esc to interrupt`). Above the box, while working, Claude's spinner line (`✻ Cooking… (6s · ↓ 80
  tokens)`) and a tip; idle, a right-aligned `● high · /effort` row. Top: the rule above the last `❯` row. Bottom:
  the rule below it. The status rows below the box belong to the TUI, not the input, and the page can hide them with
  it. At the question dialog the box and the status rows are gone: the dialog runs to the bottom row (`Enter to
  select · ↑/↓ to navigate · Esc to cancel`). Rex's cursor: row 21 of 24 (the `❯` row) idle and working, row 14 (the
  selected choice) at the dialog.
- **Codex**: `-5` `› Ask Codex to do anything` (bold `1`; the input row, no frame), `-4` blank, `-3` the model and cwd,
  `-2` the session title's tail, `-1` `← for agents · ? for shortcuts`. Working adds `• Working (6s • esc to
  interrupt)` three rows above the box. Top: the last `› ` row that is no numbered choice. Bottom: the hint row. At the
  approval dialog the box is gone: `› 1. Yes, proceed (y)`, `2. …`, `3. …` and `Press enter to confirm or esc to
  cancel` fill the bottom, and Rex's read carries no cursor there. Rex's cursor idle and working: row 20, column 3 (the
  `›` row).
- **OpenCode**: `-6` to `-4` `  ┃` (the box's empty input rows), `-3` `  ┃  Build · DeepSeek V4.1 Flash … OpenCode Go`
  (agent and model, inside the box), `-2` `  ╹▀▀▀…` (the bottom edge), `-1` the cwd and branch status (working:
  `⬝⬝⬝⬝⬝⬝⬝⬝ esc interrupt`). The transcript draws the user's messages with the same `┃` border, so the top is the
  first `┃` row of the run that ends at the `╹▀` row. At the question dialog the box is replaced by the question's
  `┃` rows (`┃  1. Red` … `┃  ↑↓ select  enter submit  esc dismiss`) with no `╹▀` row: that edge's absence tells the
  dialog. Rex's cursor: row 19, column 6 (inside the box) idle and working; row 1 at the dialog.
- **pi**: `-5` a `─` rule (`38;5;6`; working: `── ⠦ Working ──…`), `-4` the input row (its cursor cell inverse, `7`),
  `-3` a `─` rule, `-2` the cwd (and branch), `-1` tokens, cost and model. Top and bottom: the last two full-width
  rules. Rex's cursor: row 21, column 1 (the input row).
- **Claude with a draft** (Q9, herdr, no model call; `herdr-claude-draft-1.*`, `-3.*`): the text typed and not sent
  sits on the `❯` row after `❯` and a no-break space; each further row (Ctrl+J, a line feed) is a row of its own,
  indented two spaces, and the box grows upwards: the bottom rule and the two status rows stay put, the top rule
  rises one row per draft row (the empty box's top at row 35 of 41, a three-row draft's at 33). A box of several
  rows adds `ctrl+g to edit in Vim`, right-aligned on the row above the top rule. Ctrl+C clears the box.
- **Codex with a draft** (Q9, herdr, no model call; `herdr-codex-draft-1.*`, `-3.*`): the text typed and not sent sits
  on the `› ` row after the marker, in place of the placeholder; each further row (Ctrl+J) is a row indented two
  spaces, and the box grows upwards: the blank row and the status rows stay put, the `›` row rises one row per draft
  row (the empty box's top at row 36 of 41, a three-row draft's at 34). Ctrl+C clears the box.
- **OpenCode with a draft** (Q9, herdr, no model call; `herdr-opencode-draft-1.*`, `-3.*`): the text typed and not sent
  sits in the box's first row after `┃` and two spaces; a blank row pads the box above and below it, and the agent and
  model row (`┃  Build · …`) stays the last `┃` row, the `╹▀▀▀` edge and the status row below it. Each further row
  (Ctrl+J) is a row of its own, and the box grows upwards: the edge and the status row stay put, the top rises two rows
  for a three-row draft (the empty box's top at row 33 of 40, a three-row draft's at 31); a one-row draft leaves the
  box's height as it is. The home screen's empty box shows `Ask anything… "<hint>"`, its placeholder, in the middle
  row (`herdr-opencode-home.*`). Ctrl+C clears the box. The transcript draws the user's messages with `┃` rows too, so
  the box is the last `┃` run that ends at an edge.
- **pi with a draft** (Q9, herdr, no model call; `herdr-pi-draft-1.*`, `-3.*`): the text typed and not sent sits in
  the input row from column 1, with the empty box's row drawn inverse around the cursor; each further row (Ctrl+J) is
  a row of its own, and the box grows upwards: the bottom rule and the two status rows stay put, the top rule rises
  one row per draft row (the empty box's top at row 35 of 41, a three-row draft's at 33). Ctrl+C clears the box; a
  second press within half a second exits.

So the page can find the input area from text on every kind, and from the bottom up: the last frame (Claude's and
pi's rule pair, OpenCode's `╹▀` edge, Codex's `› ` row) and the status rows below it. When the frame is not found (a
dialog, or a kind it does not know), nothing is hidden. This is a rule per kind, kept with the kind (like
`agents.TrustDialog`), and checked by a live row so a CLI release that changes its frame shows up.

Each pair ran through the conformance terminal tiers (`liveOnHerdr`, `liveOnHC`, `liveOnRex`): a throwaway herdr
session, a scratch hc core or a scratch Rex server, a scratch project and kit, the kind's worker started through obor's
adapter for that terminal (`hcLaunch`, `startPastDialog`). With `SCREEN=1`:

1. **SC-L0**, once per terminal, at the pane's shell before the start: `printf` of bold, italic, underline, inverse, a
   16-colour, a 256-colour and a truecolour word, an OSC 8 link and the mark `SC42`; then every form read and saved
   as `<terminal>-shell`. herdr adds what each of its two switches does alone, hc its live `terminal.read` and
   `terminal.attach` params and its answer to `format: "ansi"`, Rex its version, the format argument's description
   its method list, and the server's descriptions of `session.attach` and `data.connect`.
2. The start drops the flag that keeps a kind from asking (`scArgs`): Codex gets `-a on-request -s read-only` and
   `-c approvals_reviewer="user"` (this machine's `~/.codex/config.toml` hands approvals to Codex's own reviewer,
   which approved every command), and OpenCode loses `--auto`.
3. **SC-L1 idle** (`TURN=1`): a turn asks for `SCL` and 2+3, a Markdown link to `https://example.com/sc-probe` and the
   path `.obor/config.json`. Once `SCL5` shows and the agent is idle, 2 s pass (a TUI repaints at a turn's end), then
   every form is read and saved.
4. **SC-L1 working** (`TURN=1`): a turn runs `sleep 20`, then answers `SCW7`. Six seconds after the status reads
   `working`, every form is read and saved; the row then waits for `SCW7` and idle.
5. **SC-L1 dialog** (`TURN=1`): Claude and OpenCode are asked to put a colour question (Red, Green, Blue) through
   their question tool, and Codex to run `touch sc-probe-file` with approval. The row waits up to 120 s for `blocked`
   or the dialog's text, reads every form, and reports the choice lines (`scChoice`: a glyph before the number, and
   which line's SGR differs). Escape dismisses it.
6. **The input area**, in each of the three states: `scInput` of the styled form (herdr `ansi`, Rex `vt`, hc `text`).
   It gives the last ten non-blank rows, counted from the bottom (-1), each with its first SGR, and the cursor's row
   and column where the read ends with one (Rex's `extra_cursor`).

Facts are on the rows' lines. Sizes are bytes of the decoded content, gzip at the default level.

## Not verified

- hc's framed `terminal.attach` was not spoken: its frame layout is not documented, so the styled first paint's size
  and whether it keeps OSC 8 are unknown.
- Rex's `data.connect` stream was not opened: its terminal subprotocol is not described.
- herdr's `pane.output_changed` and its client protocol were read from binary strings only.
- Codex's link on hc: inferred from the missing URL in its text (`SCL5 probe`, as with Claude), not read as a
  sequence, since hc's read has none.
- One viewport size per terminal (herdr 40 rows, hc 120, Rex 24). The Rex read's size grows with the scrollback; a
  long session was not measured.
- Claude's permission dialog (not reached under `--permission-mode auto`), OpenCode's permission dialog (OpenCode 2.2
  ran `touch ../file` unasked without `--auto`), agy.
- The input area with a queued prompt, and a draft on hc and Rex: every kind's draft on herdr was read (Q9).
