# Notify a worker's dialog at once, unless the owner is looking at it

Owner request 12-16. Research only, 2026-12-16; reads against the live terminals, nothing focused, typed or changed.

## Answer

obor can tell, with no new permission, for herdr and hc on the Mac and for any obor web page. Rex only in a narrow case.

**Recommended rule.** For the watchdog's `blocked` needs-you of a lane agent:

```
looking = webViewing(agent)                       # a visible, focused web terminal view of it, reported ≤15 s ago
       || ( screen not locked                     # ioreg IOConsoleLocked
            && HIDIdleTime < 60 s
            && frontmost app == the terminal's app # lsappinfo
            && the terminal's focused pane == the agent's pane )
delay = looking ? wait_delay : 0
```

Any error, timeout (500 ms for the whole check), missing record or unknown field means **not looking**: notify now.

**Keep `wait_delay` as the backstop when looking.** "Looking" then only postpones: the note still goes after 60 s if the
dialog is still up. A wrong "looking" costs what every dialog costs today; a wrong "not looking" costs one extra banner.
So none of the signals has to be perfect, and an owner who walks away with the pane in front is still told.

## Terminal: which pane is focused

| | Read | Freshness | Event | Verdict |
|---|---|---|---|---|
| herdr | `session.snapshot` → `focused_pane_id`; `pane list` → `focused` per pane | server state at the call, ~5 ms | `pane.focused`, `tab.focused`, `workspace.focused` (`events.subscribe`) | usable, one probe needed (below) |
| hc | `herdr-app status` → `focused_pane`; `herdr-app ls` maps pane ↔ terminal `tN` | window state at the call, ~6 ms each | none found for window focus (`hc` `events.subscribe` is the core's) | usable |
| Rex | `session.view` → `active_window_id`, window `focused_block_id` | ~20 ms per CLI call | `rex events` | partial: the session the app **shows** is not exposed |

- **herdr** (`herdr api schema --json`, protocol 22). The focused ids are one value for the server. Live: `herdr pane
  list` marked exactly one pane (`w5:p1R`, ob-lead). `herdr --skill` says each TUI client tracks its own viewed state
  and "Do not rely on another client's focused pane", and the schema has a client-side `client_shell.surface.set`. So
  **not verified**: that clicking a pane in Sheprd (or a second TUI) moves the server's `focused_pane_id`. The binary has
  `OuterFocusGained`/`OuterFocusLost` strings (it hears the outer terminal's focus), but no schema method or event
  exposes it. `notification.show`'s `no_foreground_client` is not a focus read.
- **hc**. `herdr-app status` returned `focused_pane`, `space`, `tab`, `overlays`. A closed window makes the call fail
  (`port.NotRunning`), which reads as not looking. A terminal viewed by `hc attach` in another terminal app is not seen
  (front app does not match), so it notifies.
- **Rex**. `rex skill show`: "an attachment alone doesn't identify the session currently visible in the app". `client ls`,
  `client inspect` carry no visible session or focus field (`rex api describe`); here the app is attached to two
  sessions. Sound rule: looking only when the one local app client is attached to exactly one session (`session_ids`),
  and the block is `focused_block_id` of that session's `active_window_id`. Otherwise not looking. All calls
  `--autostart=false`.

## macOS: is that app frontmost, is anyone there

| Signal | How | Cost (measured) | Reliability |
|---|---|---|---|
| Front app | `lsappinfo front`, then `lsappinfo info -only bundleID <asn>` | ~3 ms per call | good; followed a live switch (Sheprd → Chrome). Says nothing about a second window or a minimised one of the same app |
| Locked | `ioreg -n Root -d1`: `IOConsoleLocked` | ~12 ms | unlocked value `No` seen; **locked value not verified** |
| Idle | `ioreg -c IOHIDSystem -r -d1`: `HIDIdleTime` (ns) | ~12 ms | good for "no hands on this Mac"; reading without touching counts as idle (notifies: harmless direction) |

- None asks for Accessibility or Automation (all ran with no prompt). No `obor.app` change: `NSWorkspace` through it
  adds a re-sign and nothing `lsappinfo` lacks.
- **launchd.** `obor serve` jobs run in `gui/501` (`launchctl print` lists `obor.serve.*`), the owner's login session.
  `env -i lsappinfo front` and `env -i ioreg` work, so no environment is needed. **Not verified** from inside a launchd
  job. Call them by full path (`/usr/bin/lsappinfo`, `/usr/sbin/ioreg`).
- **Which bundle id.** hc: `herdrapp.BundleID` (`dev.herdr.app`). Rex: `rex.BundleID`. herdr: the recorded
  `.obor/state/terminal-app` (`internal/herdr/focus.go`, `RecordApp`; here it would be `so.pen.herdr-gpui`). **That file
  does not exist in this project today**, so herdr would always read "not looking" until a `lead`/`serve` start from a
  pane records it.
- Display asleep and fast user switching have no separate check: idle covers the first; the second is unverified.

## obor web: a visible terminal view of the agent

- The page does **not** report visibility to the server. `web/src/ui/TermView.svelte` (`visibility`) only reconnects on
  return, and its socket stays open while hidden. `web/src/lib/client.ts` drops the feed streams after a grace, not the
  terminal socket. So an open socket (`internal/web/term.go` `termAPI`) is not evidence.
- Needed: the view sends `{"type":"seen"}` on its socket every ~10 s while `document.visibilityState === "visible" &&
  document.hasFocus()`. `obor web` is its own process (`obor.web`), so it passes it to serve with a new wire request
  (it already calls serve: `internal/web/web.go` `serveCall`). Serve keeps `agent → time` in memory, fresh for 15 s.
- This counts from a phone or iPad too, so it is independent of the Mac's lock and idle state.
- Fails closed on: page hidden, serve restarted, an old page (sends nothing). A visible tab left open unattended reads as
  looking until the 60 s backstop. `hasFocus()` on iPadOS Safari and whether a covered desktop window reads hidden are
  **not verified**.

## The files a task would touch

- `internal/app/needs.go` `needsNoteRule`: for a `blocked` fact of a lane agent, when `waitDue` says `noteWaits`, ask
  "looking?"; not looking → due now. Leave `waitDue`'s stale test on the settings delay: a delay of 0 passed into it
  would consume a replayed fact unshown. Ask outside `a.mu`, bounded.
- `internal/app/loop.go`: a `Looking(ctx, agent) bool` beside `Focus`; nil = not looking.
- `cmd/obor/` (new file beside `clickfocus.go`): the pane (`Launcher.PaneOf`), the adapter read, the app match.
- `internal/app/port/terminal.go` + `internal/herdr`, `internal/hc` (+ `internal/herdrapp`), `internal/rex`,
  `internal/testkit` and test fakes: a read `Focused(ctx, pane) (bool, bundleID, error)`.
- A small macOS probe (front app, locked, idle), stubbed off macOS: no existing package owns it; `internal/osnotify`
  is the nearest.
- Web part: `internal/app/wire/request.go`, `internal/app/socket.go`, `internal/web/term.go`,
  `web/src/ui/TermView.svelte` (+ `make web`).
- Text: `docs/design.md` (delay bullet, ~line 1040; lead-owned), the Settings help for `wait_delay`, release notes.

Possible split: (1) terminal + macOS signals, herdr and hc; (2) web `seen`; Rex later or never.

## To settle before or in the task

1. **herdr focus probe** (lead or owner, 1 minute): in Sheprd click another pane, tab and workspace, run `herdr pane
   list` after each. If `focused` does not follow, herdr has no usable signal and should always read "not looking"
   (every herdr dialog then notifies at once).
2. **Lock probe**: `sleep 15; ioreg -n Root -d1 | grep IOConsoleLocked > <file>`, lock during the sleep.
3. Run the three macOS reads once from the serve job.
4. **False dialogs** (flag): today the 60 s also swallows a `blocked` that clears by itself. With delay 0 those show and
   are then withdrawn. If that is noisy, use a floor of a few seconds instead of 0.
5. **Scope** (owner/lead): a lane agent's *trust* dialog is also kind `dialog`; including it is cheap and seems to match
   the request. Lead-asks, role agents and the pane `blocked` rule (`internal/app/blocked.go`) keep `wait_delay` here.
