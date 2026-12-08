# Can obor web learn a herdr pane's input modes? (2026-12-08)

Source read: herdr tag `v0.9.5` (the installed version), release tarball of `github.com/herdrdev/herdr`. `H:` paths
below are under its `src/`. `O:` paths are this repo. Nothing was run against a pane: every claim is from source or
docs, none from a live probe.

## Answer

- **Not through the observer, and not through any socket read.** The frames carry no input modes, and no JSON API
  call reports them.
- **Mostly obor does not need them.** herdr encodes for the pane's live modes on `pane.send_keys` (keyboard),
  `pane.send_input` (paste), and on a control session's `terminal.mouse` and `terminal.scroll`.
- **Two things stay out of reach:** focus reporting (1004), and the page *knowing* whether the program takes the mouse.
- The control commands are documented, not hidden: herdr's `cli-reference.mdx:380-394` (tag v0.9.5).
- **A measured per-kind mode table is not worth building** (section 5): it knows less than herdr does, and the only bit
  obor would still take from it is "takes the mouse".

## Recommendation

1. **Do not build mode tracking** (no PTY wrapper, no private protocol, no per-kind table).
2. **Put one modes-carrying port under all three terminals** (section 6), with herdr's modes filled by today's guess,
   kept in one function. hc and Rex already know the modes; the mouse and wheel policy is written once.
3. **Ask herdr to add the input state to `pane.get`.** It already has the struct (`H:pane/terminal.rs:135-148`). It
   then fills the port like the others, the guess is deleted, and obor can see 1004 and 1007.
4. **Keep keys and paste on herdr's socket** (`pane.send_keys`, `pane.send_input`): herdr encodes them for the pane.
5. **Hold the control session in reserve.** Sending `terminal.mouse` and `terminal.scroll` on Fit's session
   (`O:internal/herdr/fit.go:160` writes nothing to it today) makes mouse and wheel exact **while Fit is on**. It is a
   second herdr path and removes nothing, since Fit off still needs the guess. Take it only if the guess bites
   (section 5, "weak case") and upstream does not answer. With `web.control` off it must not be used for the wheel:
   `terminal.scroll` picks program or scrollback itself, so `port.ScrollRule` cannot refuse only the program branch.

## 1. Do observer frames carry mode sequences? No

- A frame is not the pane's byte stream. The server renders the pane into a cell buffer
  (`H:server/render_stream.rs:578-611`), turns that into `FrameData` (`H:server/headless/render.rs:805`) and diffs it
  into ANSI (`H:protocol/render_ansi.rs:673-727`).
- The encoder writes `?2026h/l` (synchronized output), `?25l/h` (cursor), OSC 8, `2J`, cursor position, SGR, cursor
  shape (`CSI n q`) and the cells. It writes no 1000/1002/1003/1006/2004/1004/1007/1, no kitty or modifyOtherKeys
  sequence, and no `?1049`.
- **The full frame on attach is the same encoder** with no previous frame (`render_ansi.rs:683-707`). No libghostty
  formatter is involved, so there are no formatter options that could re-emit modes.
- herdr does write modes into a terminal in one place, `seed_handoff_input_state` (`H:pane/terminal.rs:1595`): it
  restores a pane's emulator after a live server handoff. It is not client output.

## 2. The control session

### What each command does

| Command | Encoded by the pane's modes? | Source |
|---|---|---|
| `terminal.mouse` down/up/drag | **Yes.** Dropped when no mouse mode is on; libghostty's encoder takes tracking mode and format from the terminal | `H:pane.rs:3748-3758`, `H:pane/input.rs:214-221` |
| `terminal.mouse` move | **Yes.** Only with any-motion (1003) | `H:pane/terminal.rs:2128-2142` |
| `terminal.scroll` (wheel) | **Yes.** Mouse mode: one wheel report. Else alternate screen + 1007: one Up/Down key, encoded for the pane. Else: herdr's scrollback moves `lines` rows | `H:server/pane_input.rs:128-185`, `H:pane/terminal.rs:1979-1998` |
| `terminal.scroll` source `page_key` | Yes: scrollback or PageUp/PageDown | `H:server/pane_input.rs:141-153` |
| `terminal.input` | **No, raw bytes.** One exception: a payload that is exactly one bracketed paste is re-framed by the pane's 2004 (markers removed if off) | `H:server/pane_input.rs:187-200`, `H:raw_input.rs:61-70`, `H:pane.rs:3707-3716` |
| a key command | **None exists** (input, resize, scroll, mouse, release only) | `H:client/terminal_sessions.rs:165-205` |
| focus | **None.** Attaching sends no focus event; focus follows herdr's own windows | `H:server/headless.rs:1737-1839`, `H:app/api.rs:876-925` |

Details a caller needs:

- Mouse cells are **0-based**. Modifiers are Shift 1, Ctrl 2, Alt 4, not the SGR bits obor builds today
  (`cli-reference.mdx:386-391`). A cell outside the pane's size is dropped (`H:server/pane_input.rs:50-57`).
- In the mouse-report and alternate-scroll branches `lines` is ignored: N notches are N commands
  (`pane_input.rs:155-177`).
- There is **no acknowledgement**. A dropped event looks like a delivered one; bad JSON only prints to stderr
  (`terminal_sessions.rs:63`).
- One input message is at most 1 MiB (`H:server/client_transport.rs:48`).

### One seat per pane, and what holding it costs

- One controller per terminal; a second is refused unless `--takeover`, which ends the first
  (`H:server/headless.rs:1787-1810`). Observers are unlimited. obor web would share one session among its browsers.
- **One session can carry Fit, input, paste, mouse and scroll**: resize is also a stdin command
  (`terminal.resize`), so Fit would not need a takeover per resize. It carries no named keys.
- Attaching **resizes the pty to the controller's size** and **locks it** against herdr's own window
  (`H:server/headless.rs:1830-1837`, `H:ui/panes.rs:331`). A seat held only for input must be opened at the pane's
  current size, and the pane then stops following herdr's window until release.
- While a pane has a controller, herdr skips its collection of history for `recent` reads of an idle full-screen
  agent (`H:server/headless.rs:2755-2759`), and aborts one in progress (`:2800-2808`). Fit has this effect today.
- Socket writes (`pane.send_*`) are not blocked by a controller: the handlers have no owner check
  (`H:app/api/panes.rs:1912-1957`, `2035-2057`).

### The socket calls obor uses now

- `pane.send_keys`: encoded for the pane's keyboard modes, application cursor keys, modifyOtherKeys and kitty included
  (`H:app/api_helpers.rs:34-45`, `H:pane/terminal.rs:2041-2070`). herdr's parser accepts `f1`… and modifier
  combinations (`H:config/keybinds.rs:1281-1365`), so the F-keys and Ctrl/Alt+arrows that `O:docs/ui/agent-control.md`
  lists as dropped look like obor's naming limit, not herdr's.
- `pane.send_input`: `text` is bracketed when 2004 is on (`H:app/api_helpers.rs:25-32`), then `keys` are encoded.
- `pane.send_text`: raw (`H:app/api/panes.rs:1923`).
- `pane.scroll`: moves herdr's scrollback only (`H:app/api/panes.rs:193-210`).

## 3. Other places to read InputState

| Place | Has it? | Usable? |
|---|---|---|
| `pane.get`, `session.snapshot` (`PaneInfo`) | No: only `scroll`, agent, titles, status (`H:api/schema/panes.rs:449-491`) | n/a |
| Rest of the JSON API, `api schema` | No mode field found by grep of `api/` | n/a |
| A debug CLI command | None found | n/a |
| Private client socket, **controller** connection | `MouseCapture{enabled, sgr_pixels}` and `DirectTerminalKeyboardProtocol{flags, modify_other_keys_level}` (`H:server/headless/render.rs:105-280`). Observers get neither. The CLI's JSON output **drops both** (`H:client/terminal_sessions.rs:156`) | Only by writing a bincode client of protocol 22 (`H:protocol/wire.rs:20`), which herdr calls "same-install and internal" (`socket-api.mdx`, "Protocol stability"). Not recommended |
| Client-shell surface protocol | `mouse_reporting`, `sgr_pixel_mouse`, `alternate_screen_active` per pane (`H:protocol/wire.rs:1090-1103`) | Means being a whole herdr UI client. Not recommended |
| Server handoff manifest | The whole `InputState` (`H:pane.rs:2310`) | Server to server only |

None of the private messages carries 2004, 1004, 1007 or application cursor keys; only the handoff does.

## 4. A PTY wrapper between herdr and the agent

Possible, not worth it. It would open a second pty, run the agent in it, copy bytes both ways and parse the output.

What it must get right:

- **Resize:** forward SIGWINCH and the window size, pixel size included.
- **Signals and job control:** raw mode on the outer tty and restore on every exit; HUP/TERM/INT, Ctrl-Z, exit status;
  no orphaned agent when the pane closes.
- **Parser:** DECSET/DECRST with combined parameters, XTSAVE/XTRESTORE, kitty push/pop stacks per screen,
  modifyOtherKeys, RIS and soft reset, sequences split across reads. A second terminal state machine that can drift
  from herdr's.
- **herdr's agent detection** reads the foreground process group of the pane's tty (`H:platform/macos.rs:430-460`). The
  agent would sit on the inner pty, so herdr would see the wrapper: detection and status would likely break. This is
  the largest risk; I did not check for an override.
- **Coverage:** only agents obor starts, and only from their start. Not panes already running, not a shell the owner
  uses, and probably not an agent herdr resumes by itself (unverified).
- **Dependencies:** Go's standard library has no pty helper: hand-written darwin ioctls, or a new dependency the
  current policy would not obviously admit (`O:AGENTS.md`, "Runtime constraints").
- **Latency:** one extra copy each way, expected to be negligible (not measured).
- **Agent kinds:** the wrapper is kind-neutral, but each of claude, codex, opencode, agy and pi would need a live
  conformance run.

## 5. Modes measured at start, as per-kind defaults

**The owner's idea:** agents rarely change modes after start, so read them once and use them as good-enough defaults.

**Verdict: do not build it.** Reading "at start" per pane is not possible without the wrapper, because herdr gives
nobody the agent's bytes. What is possible is measuring offline and shipping a table. That table is more obor logic
than today's guess, and it can be wrong in more ways.

### What each kind sets (from source or docs; nothing was run)

Versions are the installed ones. Sources: Codex tag `rust-v0.172.0`; OpenCode tag `v2.2.0` with `@opentui/core`
`v0.7.0`; pi 1.7.0 as installed (`~/.pi/agent/install/releases/1.7.0`); Claude Code 2.1.339 and its
[fullscreen docs](https://code.claude.com/docs/en/fullscreen); agy 1.5.26 and its
[changelog](https://raw.githubusercontent.com/google-antigravity/antigravity-cli/main/CHANGELOG.md).

| Kind, screen | Mouse | 2004 / 1004 | Keyboard | Changes later | Confidence |
|---|---|---|---|---|---|
| claude, fullscreen (alt screen) | on, with motion. obor records 1000, 1002, 1003, 1006 (`O:internal/herdr/socket.go:658-662`) | not documented | not documented | `/tui` relaunches into the other renderer; Ctrl+O then `[` writes to the primary screen until Esc; env `CLAUDE_CODE_DISABLE_MOUSE` turns the mouse off | docs for behaviour, **exact sequences need a probe** |
| claude, classic | none expected (docs: fullscreen is what adds mouse support) | not documented | not documented | `/tui fullscreen` | **probe** |
| codex, default (fullscreen transcript on the alt screen) | 1000, 1002, 1003, 1006; 1007 off | 2004, 1004 | kitty push; modifyOtherKeys only under tmux | static overlays turn the mouse off and back; external programs and suspend restore the shell's modes | source |
| codex, `--no-alt-screen`, `alternate_screen = "never"` or `fullscreen_transcript = false` | none | 2004, 1004 | same | overlays turn the mouse on, or 1007 | source |
| opencode, default (alt screen) | 1000, 1002, 1003, 1006 | 2004 and 1004, each only if detected from the terminal's replies | modifyOtherKeys level 1, then kitty if detected | the `mouse` config applies live | source |
| opencode `mini` (split footer, primary screen) | none | by detection | kitty | not traced | source |
| pi, `fullscreen` (default) | 1000, 1002, 1003, 1006; no 1003 under tmux, screen or zellij | 2004, 1004 | kitty flags 7, else modifyOtherKeys 2 | `/` settings switch fullscreen and regular at run time | source |
| pi, `regular` | none | 2004; no 1004 | same | the same switch | source |
| agy | the changelog names mouse support in its alt-screen mode | unknown | the changelog names the kitty protocol | `altScreenMode` is `default` (adaptive), `always` or `never`, so the screen may change by itself | **closed source: probe** |

Citations:

- Codex, under `codex-rs/tui/src/`: `tui.rs:258-278` (2004, keyboard, 1004), `tui/alternate_screen.rs:56-66` and
  `:111-136` (mouse or 1007), `tui/keyboard_modes.rs:225-244`, `lib.rs:2385-2400` (alt screen default),
  `pager_overlay.rs:95-107`; `codex-rs/config/src/types.rs:981-984` (`fullscreen_transcript` defaults true).
- OpenCode: `packages/tui/src/app.tsx:250-263`, `packages/tui/src/config/index.tsx:317` (`mouse` default true),
  `packages/tui/src/mini/runtime.lifecycle.ts:161-174`; opentui `packages/core/src/renderer.ts:391`, `:1381-1382`;
  `packages/native/src/terminal.zig:417-448`, `:1004-1032`.
- pi: `pi-tui/dist/terminal.js:134`, `:216`, `:311`; `pi-tui/dist/tui-alt-screen.js:16-17`, `:192-202`;
  `pi-coding-agent/dist/core/settings-defaults.js:65`; `dist/modes/interactive/interactive-mode.js:706`, `:4435`.
- Claude: the binary contains the strings for 1000, 1002, 1003, 1004, 1006, 1016, 1049, 2004, 2031, kitty and
  modifyOtherKeys. That is a vocabulary, not evidence of which renderer sets what.

Two things the table cannot express:

- **The screen mode is per user and per launch**, not per kind: settings files, flags, environment, a run-time toggle.
  This machine's Claude settings say `"tui": "fullscreen"`; the docs' start table gives other users classic.
- **The pane stops being the agent** (exit to a shell, `$EDITOR`), and the defaults must stop applying then.

### If it were measured anyway

- **A plain PTY is not enough.** What an agent sets depends on the terminal's answers to its queries: OpenCode enables
  2004, 1004 and kitty only when detected, pi falls back to modifyOtherKeys when no kitty reply comes, Codex queries
  1007 first. A silent PTY records the wrong set.
- **Measure inside herdr:** in a throwaway session (`herdr --session <probe-name>`, scratch dir), run
  `script -q <log> <agent>` in the pane for 60 s, then read DECSET/DECRST (`CSI ? … h/l`), kitty (`CSI > … u`,
  `CSI < u`) and `CSI > 4 ; n m` out of the log. herdr answers the queries. (Not tried.)
- **As a conformance live row**, one per kind and screen mode, re-run on each CLI version bump. 60 s of an idle start
  would not see the later changes in the table above: overlays, run-time toggles and editors need scripted steps.
- agy and claude updated this week on this machine (file dates), so "on each bump" is frequent.

### Comparison

| Approach | obor logic | Fragility | Right when the mode changes |
|---|---|---|---|
| Table per kind and version | the table, version detection, screen-mode detection (five config formats, flags, env), a fallback for unknown versions, probe rows | high: every CLI release and user setting; silent when wrong, and a wrong "mouse on" types SGR bytes into the program | no |
| Frames (1) | n/a: the modes are not there | n/a | n/a |
| Control session (2) | small: send the event, herdr decides; but a second herdr path beside the guess while Fit off exists | low: documented commands; costs are the single seat and the size lock | yes |
| Wrapper (4) | largest: pty, signals, a mode parser | high: herdr's agent detection, drift from herdr's own state | yes, for wrapped agents |
| Today's guess (`Max == 0 && agent`) | a few lines, already written | medium: no version churn | partly |

**Least fragile where it applies: the control session**, because herdr decides. **Least obor logic overall: today's
guess**, because the control session cannot replace it while Fit can be off.

**Keep today's guess.** It is already a one-rule table, "an agent on the alternate screen
takes the mouse", and it agrees with the default fullscreen mode of codex, opencode, pi and fullscreen claude above.
Its weak case: `Max == 0` also describes a primary-screen agent that has not scrolled yet (classic claude, regular pi,
codex without alt screen, just started), which then gets SGR bytes as text. A table does not fix that without knowing
the screen mode. If this bites, the cheapest fix is in the launch, not in a table: start agents with a known screen
mode (not checked for each kind).

The one gain a table could give that herdr cannot: sending focus reports (`CSI I`/`CSI O`) to kinds known to set 1004.
A wrong entry types those bytes into the program; I would not trade that for focus reporting.

## 6. A port that carries modes from every terminal

### Today

| Terminal | Where modes come from | Mouse and wheel code | Paste |
|---|---|---|---|
| hc | the attach's first paint (`O:internal/hc/control.go:101-170`) | its own `Scroll` and `Mouse` | `typeBare` checks 2004 and frames (`:70-95`) |
| Rex | the `modes` method (`O:internal/rex/control.go:366-388`) | its own `scroll` and `Mouse`, the same decisions as hc's (`:291-363`) | Rex encodes it (`block.event` paste, `:223-244`) |
| herdr | none: a guess from `pane.get` (`O:internal/herdr/socket.go:612-675`) | its own `Scroll`, `wheel` and `Mouse` | herdr encodes it (`pane.send_input`) |

### Shape

One method per adapter, "read the modes, type what the caller makes of them":

```go
// PaneModes is what a pane's program has set that obor's input depends on.
type PaneModes struct {
	Alternate bool      // alternate screen
	Mouse     MouseMode // SGR mouse reports, with or without motion
	Rows      int
}

// ModalTyper types into a pane by its modes: pick sees them and returns the bytes (none: nothing is sent), or a
// refusal made before anything is sent.
type ModalTyper interface {
	TypeByModes(ctx context.Context, pane string, pick func(PaneModes) ([]byte, error)) error
}
```

A callback, not separate `Modes()` and `Type()` calls: hc reads the paint and types on **one** attach
(`typeData`, `O:internal/hc/control.go:173-240`), and two calls would attach twice and let the modes change between.

| Terminal | Implements it with |
|---|---|
| hc | `typeData`, parsing the paint into `PaneModes` (`modeOn` stays) |
| Rex | `modes` and `size`, then `write` |
| herdr, now | `pane.get`; `Alternate` and `Mouse` all true when `Max == 0 && agent != ""`, else all false; then `pane.send_text` |
| herdr, with upstream input state | the same, reading the fields: only the filling changes |

The policy is then written once, beside `shellpane.Wheel` and `MouseReports`:

- **Mouse:** `MouseReports(evs, m.Mouse)`; the answer is `m.Mouse`.
- **Wheel:** mouse on: `rule.Wheel()`, then `Wheel(lines, m.Rows)`. Else alternate screen: `rule.Keys()`, then
  `CSI 5~`/`CSI 6~`. Else refused, nothing sent.
- **herdr's scrollback stays in herdr's `Scroll`**, in front of the shared policy: when the pane is not in the
  guessed full-screen case it calls `pane.scroll` as today. `ScrollWatcher` is unchanged.

`herdr` stays a guess behind the same type. The port does not make herdr know more, and a reader should not mistake it
for that: say so in the herdr function's comment. Neither the control session nor the frames can fill `PaneModes`.

### What it deletes

| File | Goes |
|---|---|
| `internal/hc/control.go` | the decision body of `Scroll`, all of `Mouse`'s body, `errNoReports` |
| `internal/rex/control.go` | the decision body of `scroll`, all of `Mouse`'s body |
| `internal/herdr/socket.go` | `Mouse`'s body and `wheel` |
| tests | the per-adapter rows of `TestScroll`, `TestScrollRule` and `TestMouse` in hc and Rex (and herdr's mouse and wheel rows) become one table of the shared policy, plus a row per adapter for how it fills the modes and types |

Roughly 120 lines of adapter code replaced by about 50 shared plus 10 to 20 per adapter (an estimate from reading, not
a diff). The gain is one policy and one place for a new rule (1007, say), more than line count.

**Stays:** `shellpane.Wheel`, `MouseReports`, `MouseModeOf`; hc's `modeOn`; the web page's paste framing.
**Paste deletes nothing:** only hc builds a paste from the modes; herdr and Rex encode their own, which is better than
obor doing it. So `PaneModes` needs no paste field unless hc's `typeBare` is moved onto `TypeByModes` (optional, a
`Paste bool`, no code saved).

**Behaviour:** intended to be none. Two things to check at implementation: Rex sends its page keys by `send-key` today,
and the shared policy would write the `CSI 5~`/`CSI 6~` bytes as hc does; and each adapter keeps its own refusal text
(why a primary screen cannot scroll differs).

## Corrections this suggests to `docs/ui/agent-control.md` (lead's call)

- Its "unknown" for modes in herdr's stream is now **no**.
- Its "unknown" for an OSC 52 write in the stream: the frame encoder emits none (section 1).
- Cursor shape **is** in the frames (`render_ansi.rs:838-843`).
- "herdr names no 1007: left" and the mouse guess have a way out through the control session while Fit is on
  (recommendation 5).

## Not verified, and how to find out

All of these need a live probe in a throwaway named session (`herdr --session <probe>`), run by a role the guard
allows to drive terminals:

1. `terminal.mouse` and `terminal.scroll` against a program with modes off, 1000 only, 1003+1006, and 1007: record
   the bytes it receives.
2. Drag under 1000-only tracking (left to libghostty's encoder; I did not read it).
3. What the owner's herdr window shows and accepts while obor holds a controller at the pane's own size.
4. Latency of a per-gesture control session.
5. Which modes each agent kind actually sets: section 5 reads codex, opencode and pi from source; claude and agy
   need the probe described there, and none of the five was run.
