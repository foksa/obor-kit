# Console probe Q10: reflow on a narrow panel, per terminal

Probe Q10 for obor web's agent console (owner decision 12-05 in `docs/decisions.md`: the Screen on a narrow panel
reflows plain paragraph rows, fit-to-width is out). The question, per terminal (hc, Rex; herdr for comparison) and kind
(Claude, Codex, OpenCode, pi): does a read mark or join the terminal's soft wraps, does each TUI's own text arrive
soft-wrapped or hard-broken, and can a client of its own size (a phone's) make the pty and the TUI redraw at that
width: what the owner's desktop view shows meanwhile, whether the size comes back and how fast, and whether a resize by
API exists. And whether a watch-only stream of the pane's screen could replace the 1 s styled poll: what it disturbs,
its latency, its bytes, and what obor would decode. No product code changed.

- Date: 2026-12-05, one machine (macOS, Darwin 27.2).
- Versions: herdr 0.9.5, hc 0.1.22, Rex 1.0.1 (API revision 31). Claude Code 2.1.337 (haiku), Codex 0.172.0 (luna),
  OpenCode 2.2.0 (deepseek), pi 1.7.0 (pi-live). agy was not run.
- Repeatable part: RF-L0 to RF-L4 in `tests/conformance/live_reflow.go`. Run them with
  `REFLOW=1 make conformance TIER=live TURN=1 KIND=<kind> TERMINAL=herdr|hc|rex` (`REFLOW_DUMP=<dir>` also saves each
  terminal's whole API description). Without `TURN=1` only the shell rows (RF-L0 to RF-L2, RF-L4's shell row) run.
- Samples: `web/src/lib/testdata/screens/reflow/<terminal>-shell-wrap-<cols>.txt` (the shell line at each size) and
  `<terminal>-<kind>-<answer|answer-restored>[-unwrapped]-<cols>.txt` (the agent's answer at the desktop's width, at the
  phone's, and at the desktop's again once the phone has gone). Each holds the text read as the API returned it.

## Answers first

| Terminal | Soft-wrap info in a read | A client of its own size | Resize by API | Size back when the narrow client leaves |
|---|---|---|---|---|
| herdr | **yes, exact**: `pane.read` `recent`/`visible` break at the pty width (trailing spaces trimmed), `recent_unwrapped` joins them into the line written | **yes: a control session** (`herdr terminal session control <pane> --cols N --rows N`, documented in the CLI reference) sets the pane's pty to its size while it is held, layout untouched, over an attached herdr client too. A herdr client (`herdr --session`) also sets it, for the whole session: the last client to attach wins | **no socket call**: `pane.resize` and `layout.set_split_ratio` move a split's border. The control session's NDJSON stdin takes `terminal.resize` (documented, not sent here) | with a client attached: yes, to the client's size, at once (under the 200 ms poll). With no client left **the pty keeps the narrow size** until a client attaches |
| hc | **joined, no wrap info**: `terminal.read` gives each soft-wrapped line as one row at every width | **yes**: `terminal.attach` `cols`/`rows` (`hc attach` in a pty of that size); the **last viewer to attach sets the size**; `observe` (`--observe`) never resizes | **only at the start**: `terminal.run` `size` (nobody attached). No resize call | yes, to the remaining viewer's size, else the headless 200×120, at once (under the 200 ms poll) |
| Rex | **yes, exact**: `format` breaks at the width, `unwrap` joins into the line written | **yes**: the block follows its **owner** (`session.own_block` `take`); a long-lived client that takes the block sets its size | **yes**: the block method `resize` (`columns`, `rows`), applied at once **only if the caller owns the block or nobody does**. obor's per-call CLI never owns: while the app owns the block, its resize is dropped | yes: the block passes back to the client in line (the app) and its size applies in 37-120 ms; with nobody in line the size stays |

No terminal reads at another width: `pane.read`, `terminal.read` and `format` take no columns. A narrow screen exists
only as the pty's own size.

| Terminal | Push stream of a pane's screen (RF-L4) |
|---|---|
| herdr | **yes, documented**: `herdr terminal session observe <pane>`, NDJSON `terminal.frame` records of base64 ANSI (a full first frame, then increments); no resize, no input; 5-6 ms latency; nothing while idle; working, about the poll's bytes to 6× them (Codex) |
| hc | **yes, not documented on the wire**: `terminal.attach` `observe: true`; no resize; quiet while idle; the frame layout is not described |
| Rex | **exists, not documented**: `data.connect` (WebSocket `/api/data`, `rex.data.terminal.v1`); its messages are not described anywhere; not tried |

| Kind | Its text at the width (all three terminals) | Unwrap joins it | At a narrow size (44 columns) | Its table, narrow |
|---|---|---|---|---|
| claude | **hard-broken by the TUI**: the paragraph's rows end at a word, at or short of the width, continuation rows indented 2; the code line broken too | no: the unwrapped rows are the wrapped rows, on herdr and Rex | **redraws** its whole screen at the new width within 4 s, and again at the old width when the narrow client leaves | a record per row (`RFTAB: herdr`, `Wraps: Yes`, …, a rule between records) |
| codex | hard-broken, indent 2 | no | redraws, both ways | a two-column record per row (`RFTAB    herdr`) |
| opencode | hard-broken, indent 5 (inside its `┃` border) | no | redraws, both ways | keeps the box; narrow columns wrap and split words (`RFT`/`AB`) |
| pi | hard-broken, indent 1 | no (on herdr the unwrapped rows are one column wider: padded) | redraws, both ways | keeps the box; the Notes column wraps one or two words a row |

Every kind's text is hard-broken by its TUI, so a terminal's unwrap has nothing to join in an agent's answer, and the
terminal's own reflow (herdr's, libghostty's in Rex) does not touch it. A narrow pty would give real reflow (each TUI
redraws at that width), but on every terminal the pty is the pane's one size, so it narrows the owner's desktop view
too. The owner's decision of 12-05 (in the spec's lead note: shrinking one of two Rex windows resized the other)
puts resizing out on every terminal. The resize findings below stay as facts.

**Recommendation.**

- **Reflow: the guessed reflow (the design's section) is the way on every terminal, and every kind.** No terminal
  reads at another width, and any resize path narrows the owner's view (as the owner saw on Rex; per the docs and the
  shared size on hc and herdr). What the reads give the guessed reflow:
  - **Shell output**: herdr `recent_unwrapped` and Rex `format` `unwrap` return each soft-wrapped line whole and exact,
    so the page can lay them out at the phone's width with no guessing. hc's `terminal.read` already returns them
    joined. The wrapped forms (herdr `recent`/`visible`, Rex without `unwrap`) rejoin exactly only when each row is
    padded to the width (herdr trims trailing spaces). The unwrapped reads are the ones to use.
  - **Agent text**: every kind hard-breaks its own paragraphs, code lines and tables, so no read can join them
    exactly. A guessed join of a paragraph has the kind's continuation indent to go on (Claude and Codex 2, OpenCode 5
    inside its `┃` border, pi 1) and rows ending at a word short of the TUI's width. Code lines and tables are broken
    the same way and are best left unjoined (rows kept, scrolled sideways, or shown small). The samples are under
    `web/src/lib/testdata/screens/reflow/` for the design's tests.
  - Rex's text read at a 44-column size held only the screen's 49 rows: the TUIs keep their transcript themselves, and
    a terminal's scrollback holds none of it.
- **Push instead of poll: herdr first, if the "no PTY stream" default is reopened.** Only herdr's stream is documented
  and decodable today (`herdr terminal session observe <pane>`). It does not resize or take input, delivers a change
  in milliseconds instead of up to the poll's second, and sends nothing while the screen is still (the poll reads 60
  times a minute regardless). While an agent works it sends about the poll's bytes (Claude, OpenCode) to 6× them
  (Codex). Cost: one stream (a `herdr` process or a socket stream) per watched pane, and a terminal emulator in obor
  to turn its ANSI into a screen. Its bytes come at the pane's width, so the guessed reflow applies to it the same
  way. hc's watch-only attach does not disturb the pane either, but its frame layout is not documented. Rex's
  `data.connect` exists, but its wire format is described nowhere this probe could read. A push on hc or Rex would be
  the fragile dependency `AGENTS.md` warns of; keep the poll there.


## Soft wraps (RF-L1, RF-L3)

**Shell (RF-L1).** One shell line of 285 characters (`rfw001 … rfw040 RFW42`), read at each size RF-L2 sets:

| Terminal | Wrapped read | Rows at each width | Rejoined | Unwrapped read |
|---|---|---|---|---|
| herdr | `recent` (also `visible`) | 3 at 119, 4 at 73, 7 at 44 | exact once each row is padded to the width: the read trims trailing spaces, and a wrap that falls on a space loses it | `recent_unwrapped`: one row, exact |
| hc | `terminal.read` | 1 at 200 and at 44 (285 characters on one row) | — (always joined) | none |
| Rex | `format` text, `trim` | 4 at 80, 7 at 44 | exact as read | `unwrap`: one row, exact |

herdr and Rex reflow what they wrapped: the same line read after a resize breaks at the new width (herdr 119 → 44 → 73,
Rex 80 → 44 → 80) and rejoins exactly each time. hc's read never shows a wrap, so it says nothing about where the
terminal broke a line.

**Agents (RF-L3).** One turn per kind: a paragraph of about 90 words on one line (marks `RFPARA` … `RFPEND`), a
fenced shell command on one line (`RFCMD` … `RFCEND`) and a four-column table (`RFTAB` … `RFTEND`). Each read is
reported per part: rows, widths, rows exactly the width (a terminal's soft wrap fills the row), continuation indents,
and whether the unwrapped read's rows are the wrapped rows (nothing joined).

- No part of any kind's answer filled rows to the width (at most a row or two whose last word ended there). The
  continuation rows are indented (Claude and Codex 2, OpenCode 5, pi 1), which a terminal's wrap never does.
- `recent_unwrapped` (herdr) and `unwrap` (Rex) return the same rows for every part of every kind. The one
  difference, pi on herdr, is a padding column: its unwrapped rows are one wider, the rows unchanged.
- The shell command in a code block is broken by the TUI as well (Claude, Codex and OpenCode at a word, pi near the
  width with its 1-column indent), so a long command line is not joinable from the terminal on any kind.
- The marks also show in the echo of the prompt (Claude, Codex) and in pi's printed reasoning, which quotes them. The
  row reports how often the start mark shows and spans the last one, the answer.

## A client of its own size (RF-L2, RF-L3)

Each size is read back by the shell's own `stty size`, so it is the pty's size, not the layout's.

### herdr

- **Docs.** `herdr api schema --json`: 102 request methods. None sets a pane's size: `pane.resize {pane_id,
  direction, amount}` and `layout.set_split_ratio {path, ratio}` move a split's border, `pane.split` takes a `ratio`,
  `pane.layout` reports each pane's `rect` and the tab's `area`. Reads (`pane.read`) take no width. herdr's own client
  speaks a private socket (`herdr-client.sock`, `docs/research/console-probes-screen.md`). The CLI has terminal
  streams (`herdr terminal --help`; the CLI reference,
  `docs/next/website/src/content/docs/cli-reference.mdx` at v0.9.5): `herdr terminal session control <target>
  [--takeover] [--cols N] [--rows N]` "opens a writable live terminal stream for a pane, terminal, or agent target",
  prints `terminal.frame` and `terminal.closed` records and "reads newline-delimited JSON commands on stdin:
  `terminal.input`, `terminal.resize`, `terminal.scroll`, `terminal.mouse`, and `terminal.release`"; "One controller
  can own a terminal at a time; use `--takeover` to replace it." `herdr terminal session observe <target> [--cols N]
  [--rows N]` is the read-only one (RF-L4). What `--cols`/`--rows` do is not described.
- **A control session** (`terminal session control <pane> --cols 44 --rows 50`, held open, nothing sent on its stdin):
  with no client attached the pty is 44×50 at once and the layout's rect stays 120×40; when it ends the pty stays
  44×50. With a 100×30 client attached (pane 73×29) the pty is 44×50 while it is held and 73×29 again when it ends.
  `pane.send_text` typed into the pane while it was held (the `stty` reads). It printed about 4.3 KB (its first frame).
- **Headless** (no client): the pty is 119×40 (an unsplit pane's rect is one column wider than its pty).
- **A herdr client** (`herdr --session <name>` in a pty of a size): a 100×30 client gives the pane 73×29 (26 columns
  go to herdr's own chrome), a 44×50 client 43×48 (none). In the agent rows Claude wrote a few 74-character rows at
  the 100×40 client's 73-column size (`stty` was not read there), so the pty-is-rect-minus-one rule is from the shell
  rows only. With both attached, **the last to attach sets the size**, in
  either order (desktop then phone: 43×48; phone then desktop: 73×29). When the last one leaves, the size goes back to
  the remaining client's at once (under the 200 ms poll). With no client left, `pane.layout` reports 120×40 again
  but the pty keeps the last client's size (`stty` 43×48) until a client attaches. All clients draw one layout, so the
  owner's desktop shows a 43-column pane while the phone is attached (inferred from the shared size, not seen).
- **A split**: with no client attached, splitting to the pane's right at a ratio that leaves it 44 columns changes its
  rect (45×40) and **not its pty** (`stty` unchanged). With a 100×30 client attached the pty follows, at 42×27 for a
  45×29 rect (the split's borders take 3 columns and 2 rows). The split is a new pane in the owner's layout.
- **Agents** (RF-L3: a 100×40 herdr client as the desktop, then a control session of 44×50, then the session ended):
  73 → 44 → 73 columns, each kind redraws at each size. (The row's "back in 0 ms" for herdr is the layout's rect,
  which the control session never changed; the pty's return shows in the restored reads, at 73 columns again.) In an
  earlier run (a herdr client as the narrow path) Codex showed its folder-trust dialog again after the desktop client
  attached, before the turn; the row now answers it with Enter, as the start does. It did not show in the final run.
  OpenCode is full-screen: its answer at 73×39 did not fit on the
  screen, and only the prompt's echo was on the read.

### hc

- **Docs.** `rpc.discover` on the live core: 36 methods, no resize. `terminal.run` takes `size {cols, rows}`: "Initial
  size before the program starts. Omitted: the configured headless size (default 200 columns by 120 rows). Later
  viewers resize normally." `terminal.attach` takes `cols`, `rows` ("The viewer's size in cells"), `observe` ("Watch
  only: never type or resize"), `resize_notifications` and `resumed` ("sets the size only once active again"), on a
  framed connection whose frame layout is not documented. `hc attach [--observe] [t]` is the CLI viewer (detach:
  ctrl+\). `events.subscribe` reports a terminal's `size` changes. `terminal.read` takes no width.
- **Live.** Headless 200×120. `hc attach` in a 44×50 pty: the pty is 44×50 at once; detached, 200×120 again at once.
  `hc attach --observe` at 44×50: the size stays 200×120. Two viewers: 44×50 alone gives 44×50; a 100×30 viewer
  joining gives 100×30 (**last wins**); the 100×30 one leaving gives 44×50 again; both gone, 200×120 at once.
  `terminal.run` with `size` 44×50 and nobody attached: 44×50.
- **Agents** (100×40 desktop viewer, then a 44×50 phone viewer, then the phone gone): 100 → 44 → 100, every kind
  redraws at each size, and the desktop's size is back at once.

### Rex

- **Docs.** The API (`rex api list`, 107 methods with the block methods; `rex api describe`): the terminal block's
  `resize {columns, rows, cell_width_px, cell_height_px}`: "Request a terminal size in columns and rows. It applies at
  once if the caller owns the block or no client does, and otherwise when the caller becomes the owner." `size`: "the
  terminal's size, its owner, and the size each client last requested" (`desired`, newest first).
  `session.own_block {block_ids, mode: take|request}`: "When the clients attached to a session want different things
  for a block, such as a terminal's size, the block follows its owner … When the owner gives it up, detaches, or loses
  its connection, the block passes to the connected client in line that claimed it most recently." The caller must be
  attached (`session.attach` or `session.bootstrap`). `session.resize_pane` and `session.resize_layer` move layout
  borders. `format` takes `unwrap` and no width. On the CLI: `rex api call` is a client that leaves when the call
  returns, and `-C <client>` does not make an `api call` act as another client (the owner `own_block` reported was the
  call's own, gone at once). `rex do -s <session> --for <duration> -e <lua>` runs a Lua script that stays connected
  while it listens for an event (`rex.on`): this probe's long-lived client.
- **Live, no client.** The scratch block is 80×24. A per-call `resize` to 44×50 applies at once. The long-lived owner
  (a Lua script: `own_block` take, `resize`) also sets 44×50; when it leaves, nobody is in line and the size stays
  44×50 until another resize.
- **Live, with an owner** (a Lua script standing in for the owner's app, owning the block at 100×30): obor's per-call
  `resize` to 44×50 changes nothing and is not kept in `desired` (its client left). A second long-lived owner taking
  the block at 44×50 applies at once (`desired` lists both); when it leaves, the block passes back to the first owner
  and its 100×30 applies in 78 ms. When the stand-in leaves too, the size stays.
- **Agents** (100×40 owner, then a 44×50 owner, then that one gone): 100 → 44 → 100, every kind redraws at each size,
  the desktop's size back in 37-120 ms.

## Push instead of poll (RF-L4)

A stream watching the pane, started on the agent's idle screen (no desktop client attached), beside today's poll.
The poll is the adapter's styled read of the last 60 lines once a second, counting what obor web would send (a read
that changed). Its first read always counts as changed, so its idle figure is one screen, scaled to a minute. The
stream's first paint is left out of the per-minute figures. The working window is 15 s of a turn that runs `sleep 20`
(the TUI's spinner and timer). Latency at the shell: a line printed 2 s after it was typed, measured in the stream and
in a text read polled every 50 ms.

| Terminal | Watch-only stream | Disturbs the pane | Latency (shell line, minus its 2 s sleep) | Idle a minute: stream / poll sent | Working a minute: stream / poll sent | What obor would decode |
|---|---|---|---|---|---|---|
| herdr | `herdr terminal session observe <pane>` (documented, CLI reference) | no: size unchanged (119×40), no input authority ("without taking input, resize, scroll, or takeover authority") | stream 5-6 ms; 50 ms poll ~50 ms; today's 1 s poll up to 1 s | 0 B / one screen (9-40 KB scaled) | claude 264 KB / 244 KB; codex 1.53 MB / 238 KB; opencode 901 KB / 851 KB; pi 381 KB / 245 KB | NDJSON `terminal.frame` records: `bytes` (base64 ANSI), `encoding "ansi"`, `full`, `width`, `height`, `seq`. The first is a full frame (about 7 KB at 120×40), then increments. obor would run a terminal emulator over the ANSI to get a screen |
| hc | `terminal.attach` with `observe: true` (documented field; framed connection, frame layout not documented). Measured: `hc attach --observe` in a 100×40 pty | no: size unchanged (200×120) | stream ~210 ms after the sleep; 50 ms poll ~250 ms | 0 B / one text screen (0.6-8.5 KB scaled) | claude 66 KB / 92 KB; codex 156 KB / 17 KB; opencode 1.16 MB / 39 KB; pi 582 KB / 190 KB | the framed attach's frames (layout not documented). The measured bytes are the CLI viewer's drawing to its 100×40 pty, not the wire's |
| Rex | `data.connect`: a one-time ticket for a WebSocket at `/api/data`, subprotocol `rex.data.terminal.v1`, on a connection attached to the session | not measured | not measured | — / one screen (6-31 KB scaled) | — / claude 159 KB, codex 168 KB, opencode 434 KB, pi 146 KB | not described: HELLO, REJECT reasons and the message layout of `rex.data.terminal.v1` are not in the API description, the docs site or the Lua API. No event (`terminal.size_changed`, `terminal.bell`, …) carries content, and neither the CLI nor Lua offers a stream |

- **herdr** has the only documented, decodable push: a pane's ANSI byte stream with a full first frame. It sends nothing
  while the screen is still, and its working volume is from about the poll's (Claude, OpenCode) to 6× it (Codex, whose
  frames are repaints). The 1 s styled poll reads the screen 60 times a minute even when nothing changed. The stream
  reads nothing then, and it delivers a change in milliseconds instead of up to a second. Cost: one `herdr` process (or
  socket stream) per watched pane, and an ANSI-to-screen emulator in obor (the page's renderer, or the server's), with
  its own reflow problem: it receives the pane's bytes at the pane's width.
- **hc**'s watch-only attach does not resize and its stream is quiet at rest, but its frames are undocumented (the
  `AGENTS.md` fragile dependency). Its viewer re-draws for its own window, so the measured volumes are the viewer's,
  not hc's wire. The text poll on hc is small (hc has no styled read; `Styled` serves text).
- **Rex**'s stream exists (`data.connect`) and was not tried: its wire format is not documented anywhere this probe
  could read. The poll is the only measured way.
- On every terminal the poll's latency is its interval. A stream's gain is latency and idle cost, not bytes while an
  agent works.

## What a resize does to each kind

Each kind redrew the whole visible transcript at the new width within the 4 s the row waits, on every terminal. No
turn was running. The status stayed idle or done on hc and Rex; on herdr, Codex, OpenCode and pi read `working` after
the narrow client attached, without a turn (herdr's detection of the redraw). Nothing above the screen was redrawn into the terminal's scrollback.
Claude, Codex, OpenCode and pi keep their transcript themselves (Rex's read at 44×50 holds the screen's 49 rows and no
scrollback). On the way back the same screen came back at the old width: the `answer-restored` samples match the
`answer` ones row for row on Rex and hc, and for Claude on herdr. On herdr, Codex, OpenCode and pi's redraws pushed
copies of the transcript into herdr's scrollback, so `recent` (200 lines, scrollback included) holds the answer twice
after the round trip (pi's first read held none of it, being its reasoning).

Layouts change with the width, beyond line breaks:

- **Claude**: tables become records (`RFTAB: herdr` / `Wraps: Yes` / `Reflows: Yes` / `Notes: …`, a full-width rule
  between records); the status row's path is cut with `…`.
- **Codex**: tables become two-column records (`RFTAB    herdr`, `Notes    …` with a hanging indent); the prompt's echo
  row is cut with `…`.
- **OpenCode**: keeps the box table; narrow columns wrap inside words (`RFT`/`AB`, `her`/`dr`).
- **pi**: keeps the box table, its Notes column one or two words a row (29 rows for three table rows at 44 columns).

So at 44 columns a table runs 6-7 rows (Claude, Codex) or 27-29 rows (OpenCode, pi) for three rows of data.

## The rows

With `REFLOW=1` a terminal tier (`liveOnHerdr`, `liveOnHC`, `liveOnRex`) runs, in its scratch session and project
with the kind's worker started through obor's adapter:

1. **RF-L0**, once per terminal, at the pane's shell: the API surface a reflow could use, from the scratch server's
   own description (herdr `api schema`, hc `rpc.discover` and `hc attach --help`, Rex `api list`, `api describe`, and
   the CLI's help for `do`, `events`, `client`).
2. **RF-L1 and RF-L2**, once per terminal, at the shell: the size (the terminal's and `stty`'s), the wrap line read
   in each form; the pane narrowed to 44×50 by the terminal's path (herdr: a control session; hc: a viewer; Rex: a
   long-lived owner), read again; the restore, timed; then the terminal's other paths (herdr: the split without and
   with a client, two clients in each order, a control session without and with a client; hc: a watch-only viewer,
   two viewers, `terminal.run` with a size; Rex: per-call resize and a second owner beside a stand-in owner).
3. **RF-L3** (`TURN=1`): a client standing in for the owner's desktop attached at 100×40, the turn (three parts
   between marks), the answer read at that width, a 44×50 client by the terminal's path, read again after 4 s, that
   client gone (timed), read again. Each read in each form is saved (a sample's first save in a run is kept).
4. **RF-L4**: at the shell, a watch-only stream (herdr `terminal session observe`, hc `attach --observe`), its first
   paint, 10 quiet seconds, the size, and a printed line's latency against a 50 ms text poll. With `TURN=1`, on the
   agent: the stream and the 1 s styled poll side by side, 20 s idle and 15 s working.

Clients of a size run in a pty of that size (`script -q /dev/null sh -c 'stty cols C rows R; exec …'`), their stdin a
pipe held open; each is stopped by its PID. The Rex owner is a Lua script run by `rex do -s <session> --for 10m -e`.

Run on this tree, one line per terminal and kind:

| | claude | codex | opencode | pi |
|---|---|---|---|---|
| herdr | 25 pass | 25 pass | 25 pass | 25 pass |
| hc | 23 pass | 23 pass | 23 pass | 23 pass |
| Rex | 25 pass | 25 pass | 25 pass | 25 pass |

No fail, skip or warn.

## Not verified

- What the owner's real desktop shows: herdr's app and the Rex app were not attached (the probes never address the
  owner's sessions). The desktop stand-ins are a herdr client and an hc viewer in a pty, and a Lua owner on Rex. Whether
  the Rex app takes ownership of the blocks it shows, and how it draws a block another client owns at a smaller size,
  were not seen.
- hc's framed `terminal.attach` was not spoken: the sized viewer and the watch-only stream were `hc attach` in a pty,
  so hc's wire bytes were not measured.
- Rex's API WebSocket and its data connection (`data.connect`) were not spoken: the long-lived client was a Lua
  script, and Rex's stream was not measured.
- herdr's control session's stdin commands (`terminal.resize`, `terminal.release`) were not sent; what its `--cols`
  and `--rows` do beyond what `stty` showed is not documented. Whether it blocks typing in herdr's own client while
  held was not seen (obor's `pane.send_text` worked).
- Stream latency was measured at the shell only, not on an agent's redraw.
- The TUIs' redraw was not timed finer than the row's 4 s wait. A resize during a running turn was not tried.
- How a TUI behaves when the size flips several times a minute (a phone opening and closing the panel).
- herdr's `visible` was not read in RF-L3 (`recent` was); the shell line shows they break alike.
- agy.
