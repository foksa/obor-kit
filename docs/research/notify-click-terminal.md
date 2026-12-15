# A notification click that focuses the terminal pane (macOS)

Brief: owner feature request via foksa-dev's lead, 12-15. Read-only research; nothing driven, nothing changed but this doc.

## Answer

| Terminal | Verdict | Pick the pane | Bring the app forward |
|---|---|---|---|
| Rex | **feasible** | `rex -C <client> do session.select session_id=…`, then `rex focus <block>` | `open -b com.superlogical.rex` |
| hc (Herdr.app window) | **feasible** | `herdr-app do agent.focus --terminal <tN>` | `open -b dev.herdr.app` |
| herdr | **partial** | `herdr agent focus <name>` / `tab focus` / `workspace focus` (socket `agent.focus`) | host app unknown to obor: Sheprd.app here, a terminal app for the TUI |

All three keep the change in Go behind `obor web open`: `macos/main.m` already passes the note's kind, project and id to it, so
`obor.app` needs no re-signing. The smallest design is one new step in `cmd/obor/webopen.go`, before the browser is opened:
resolve the project's terminal and the agent's pane, focus it, raise the app; any failure falls through to the web page
(today's behaviour). Size: roughly 250-400 lines of Go plus tests (a `Focus` on each adapter, one resolver in `webopen.go`,
one settings key), no `macos/` change. Details and open points follow. **Nothing below was run against a live terminal**: the
guard denies the focus commands to a researcher. Every "focuses" claim is from the tool's own help, skill text or schema, and
each needs one live probe by the lead before a task is written (see Unknown).

## The click path today

- `macos/main.m:16-22,224-241`: a notification click runs `obor from <kit> web open --alert [--target <kind> <project> <id>]`,
  kind `t` (task), `a` (agent), `p` (project); the app then quits. The app validates the target (`targetValid`) and passes
  fields only; it holds no project path.
- `cmd/obor/webopen.go`: `webOpenCmd` parses the arguments (`parseWebOpenArgs`), builds a `webOpener`, `openPage` ensures `obor web`
  answers and runs `/usr/bin/open <url>`. `openNotificationTarget` (same file) does the same in-process for serve's own clicks.
  A failure is one `FAIL obor web open: …` line and an alert.
- The target carries the project **name**, not its root. `internal/project/projects.go:14,57` keeps the name→root map in
  `~/.obor/projects.json`, so Go can resolve the project config (and so its terminal kind) from the name. The app cannot, and
  need not.
- An agent's pane is found by label: `internal/launch/lane.go:19` `Launcher.PaneOf(ctx, agent, dir)` over the adapter's pane
  list. That already exists for every terminal; it needs no new lookup, only a focus call after it.
- Telegram pushes link to web and are untouched.

## Per terminal

### Rex

1. **Host.** Its own app: `/Applications/Rex.app`, bundle id `com.superlogical.rex` (`defaults read …/Info`), running here (pid 699).
   It registers a URL scheme `rex` (`CFBundleURLTypes`), but no documented route to a pane, so use `open -b com.superlogical.rex`
   (`open -a Rex`); no AppleScript. The server is a separate process (`Rex Server.app`, pid 1074); the app is a client of it
   (`rex client ls` here: one `app` client, "Djordje's Mac mini", Rex 1.0.0).
2. **Select.** Two parts, both Rex's own: `rex -C <client> do session.select session_id=<sid>` shows the session in the app
   (`rex skill show` "Control Rex apps", lines ~390-440: "Show or switch to that session on my Mac"; `session_id` must be a session
   id, a block id does not work); `rex focus <block|window>` (`rex focus --help`: "Focus a block or window", `-s SESSION`, `-w WINDOW`)
   moves focus inside the session. `REX_BLOCK` is the agent's block, and obor's Rex adapter already holds block and session ids
   (`internal/rex/contract.go:17`: `session.new_window`, `session.new_split`). Needs: the client (`rex client ls -s <block>`; with
   exactly one app connected Rex picks it, otherwise obor must choose), and **Remote Control on** in the Rex app: the skill says
   client actions are refused with it off ("off by default"; do not change it for the user). Also "client actions need the client
   open: a client in the background or with no open window may not perform them", so raise the app first, then call.
3. **Not running / gone.** Server down: `rex` autostarts a missing local server by default (`--autostart`); obor must pass
   `--autostart=false` or it will start a server for a click. App closed: `rex client ls` lists no app, so `open -b` it first
   (launches the app, then select once a client appears, with a short wait), or fall back to web. Block gone: `rex focus` errors;
   fall back to the session, or to web. Project in another terminal kind: the resolver reads the project's configured kind
   (`config.TerminalKind`) and only that adapter is used, so a Rex pane is never looked up through herdr.
4. **Where.** Go only. The Rex adapter gains `Focus(ctx, pane)` over the existing `rex` client (`internal/rex/client.go`) and
   `open -b` runs from `webopen.go`. The guard (`internal/terminal` `Reads`) denies `rex focus`/`do` for non-lead roles; the click
   runs as the owner's `obor web open`, not as an agent, so it is outside the guard (confirm in the task: the guard is a hook on
   agent tool calls).

### hc (herdr-core, shown in the Herdr.app window)

1. **Host.** `/Applications/Herdr.app`, bundle id `dev.herdr.app`, executable `Herdr` (running here, pid 37822); no URL scheme
   (`CFBundleURLTypes` absent). The terminals run in `herdr-core` and survive the window. Bring forward: `open -b dev.herdr.app`.
   Note `herdr-app --skill`: bare `herdr-app` "opens or raises the window", which is a second way to raise it, but `open -b` is the
   one that does not depend on a CLI.
2. **Select.** `herdr-app do agent.focus --terminal <tN>` (`herdr-app --skill`; `herdr-app commands` lists `agent.focus`,
   `space.select`, `tab.focus`); the terminal address is the hc address (`t18`, `herdr-app ls` / `hc ls` map it to space / tab).
   obor's hc adapter already holds addresses (`HC_TERMINAL_ID`, `internal/hc`). `herdr-app status` reports the shown space and
   focused pane, so a verify step exists. Needs a running window ("`ls` and `status` talk to the running window, not a new app").
3. **Not running.** Window closed, core alive: `open -b dev.herdr.app` opens it; the terminals are still there; then the same call
   (wait for `herdr-app status` to answer). Core down: `hc ls` fails; fall back to web. Terminal gone: `herdr-app do` exits non-zero
   within 2 s with an error toast in the window ("commands invoked by an agent never open a missing-argument dialog … nonzero code
   within two seconds"); fall back to web.
4. **Where.** Go only, same shape as Rex. Calls `herdr-app` (not `hc`): the guard lists `herdr-app` as a CLI whose writes are
   lead-only (`internal/terminal/terminal.go` HC.CLIs); the same outside-the-guard point applies.

### herdr

1. **Host.** Not one app. On this machine the herdr in this pane runs inside **Sheprd.app** (`TERM_PROGRAM=herdr`,
   `__CFBundleIdentifier=so.pen.herdr-gpui` in the pane's environment; `/Applications/Sheprd.app`, executable `sheprd`, no URL
   scheme). The herdr TUI can equally run inside Ghostty (`/Applications/Ghostty.app`, `com.mitchellh.ghostty`, running here; no
   URL scheme) or Terminal. The server (`herdr`, pid 1184, ppid 1) does not tell which client is attached, and no read in the CLI
   or in the 22-protocol schema names the client's app (`client.window_title.set` and `client_shell.surface.set` are client-side
   writes, not queries). So obor can raise a window only if it knows the app: the candidates are `__CFBundleIdentifier` / `TERM_PROGRAM`
   recorded from the lead's environment at `obor lead` / `obor serve` start (a pane's env carries them, as seen here), or a
   Settings choice. Neither is verified for a TUI inside Ghostty or a herdr server started from another app (its panes inherit the
   server's env, not the client's: `internal/terminal` `Inherits` note).
2. **Select.** Yes, through herdr's own API: `herdr agent focus <name|pane>` (socket method `agent.focus`, schema `AgentTarget`),
   `herdr tab focus`, `herdr workspace focus`; the skill notes "explicit focus commands mark the target seen". The agent is found by
   its pane label. A hazard from the skill: focus acts on "the UI-focused pane, which can belong to the user or another client" and
   each client tracks its own view; whether `agent.focus` moves **every** attached client or only the server's notion of focus is
   not stated. Unknown until probed.
3. **Not running.** No server: `herdr agent focus` errors, fall back to web (do not start one: bare `herdr` attaches the TUI).
   App closed: `open -b <bundle id>` only if the id is known; otherwise focus the pane in the server and say nothing. Pane gone:
   the call errors (`pane not found`), fall back to the agent's tab or web.
4. **Where.** Go only (`internal/herdr/socket.go` already speaks the socket and its `contract.go` lists the methods obor may
   call; `agent.focus` would be added there). Herdr is frozen: no upstream ask is needed for this, since the call exists; the only
   missing piece, the client's app, is worked around by recording the bundle id.

## Recommendation

- **Smallest design.** In `webopen.go`, before `openPage` opens the browser, when Settings "a click opens" is `terminal` (default
  stays `web` until proven) and the target is `a` or `p`: resolve the project (`projects.json`) → its terminal kind → the adapter's
  `Focus(pane)` (agent: `Launcher.PaneOf`; project: the lead's pane) → `open -b <bundle id>`. Any error or timeout (a few seconds
  total) falls through to the web page, as today. `t` (task) targets open web (a task has no pane of its own beyond its lane's agent;
  the lead can choose to map it to the lane agent).
- **Per terminal.** Rex: feasible (needs Remote Control on, else web). hc: feasible. herdr: partial (the pane yes, the window only
  with a recorded bundle id).
- **Settings.** The "a click opens: terminal | web" choice is one key in `internal/settings`, read by the Go side; no web build impact
  beyond the Settings row.
- **Rough size.** Rex ~100 lines (client lookup, two calls, tests on the adapter's fake); hc ~80; herdr ~80 plus bundle-id
  recording ~60; the shared resolver, `open -b` and fallback ~100; tests in the adapters' own fakes (no new integration test
  needed except one live conformance row per terminal).
- **Owner rules.** Every step is the tool's own call (no key typing, no AppleScript, no window-geometry imitation); herdr needs
  nothing from upstream.

## Unknown and how to find out

1. Does each focus call also bring the app forward, or select only? (Likely select only: Rex's skill says a background client may
   refuse.) One live probe per terminal in a **throwaway session** (`herdr --session probe`, a scratch hc core, a scratch Rex server):
   run the focus call with the app in the background and watch `herdr-app status` / `rex client ls`.
2. herdr: does `agent.focus` move every attached client, including Sheprd's view? Probe with two clients on a throwaway session.
3. herdr: where the host's bundle id comes from for a TUI in Ghostty / Terminal, and for a server started from another app.
4. Rex: whether Remote Control is on in the owner's app (`rex -C <client> actions` lists client actions either way), and what
   `session.select` does with a window that is minimised.
5. The guard: confirm `obor web open` runs outside the hook deny list (the hook acts on agent tool calls; the app starts the CLI).
