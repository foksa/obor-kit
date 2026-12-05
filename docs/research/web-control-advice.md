# obor web as a control surface: advice

Advisor (ob-fable), 2026-12-05, for the lead; the owner decides. Question: obor web that prompts agents (lead, role,
drive) on every kind and terminal, abstracted so a later app can replace the TUI. Read: `internal/web/web.go`,
`cmd/obor/web.go`, `cmd/obor/read.go`, `internal/app/port/{port,terminal,launch}.go`, `internal/guard/prompt.go`,
`internal/agents/agents.go`, the five kind manifests, `internal/{herdr,hc,rex}` read/write calls, `internal/app/wire/
request.go`, `docs/design.md` 575-960, `docs/research/hc-probes.md` P2, `web/src`. UI SDK: its site only (ui-sdk.dev,
seven pages). Nothing was run against a terminal or an agent: every "probe" below is unverified.

## Recommendation in short

1. **One contract, three layers that exist already.** State is `internal/view`, a screen is `port.PaneOps.Recent`,
   an effect is a request to the project's serve with a CLI verb as its twin. The HTTP API (`/api/v1/…`, JSON + SSE)
   is a translation of those; the page and a later app are two clients of it. Add no fourth layer.
2. **The owner's prompt is typed through the terminal, untagged**, by serve, on every kind and terminal. An inbox post
   is not the owner's prompt on any kind. Serve ends the owner-wait itself when the target is the lead.
3. **Screen first, transcript later.** A phone needs the screen's tail, the status and a prompt box; that works on all
   15 kind × terminal pairs with code that exists. A chat view needs a per-kind message reader: second step, after a probe.
4. **obor keeps listening on loopback only.** Remote is the owner's Tailscale Serve or SSH tunnel in front of it. obor
   adds device pairing with a token for requests under a non-loopback name, and a per-project config key that serve
   enforces. Ship control on loopback first; remote is its own, later, owner-approved step.
5. **No separate UI package now.** Split `web/src` into client / ui / pages; the reuse a shell needs is the HTTP
   contract. UI SDK for form and overlay behaviours once T-1768's pilot passes; it has nothing for a session view.
6. **An app that replaces the TUI is a terminal kind** (`port.Terminal`, as herdr, hc and rex are) plus a client of
   this API. obor's API carries no PTY stream.

## 1. The contract

**Identity:** `(project, agent name)`. No pane id, tab, workspace, kind or terminal name is an input. Each agent row
carries `can: {screen, prompt, interrupt, answer, messages}` so a client never switches on `kind` or `terminal`.

| Verb | HTTP | Core path | New? |
|---|---|---|---|
| list agents, state | `GET /api/v1/agents?project=` | `view.Project` (lead, roles, lanes' agents: status, note, since; `web.go:276-300` builds the waiting list from it) | route only |
| read the screen | `GET /api/v1/agent/screen?project=&agent=&lines=` | `paneText` (`cmd/obor/read.go:96`): `launch.PaneOf` + `PaneOps.Recent` (`port/terminal.go:38`) | move `paneText` out of `cmd/obor` |
| follow | `GET /api/v1/agent/stream` (SSE: `status`, `screen`, later `message`) | the same reads, polled about 1 s while a client is subscribed | new |
| send the owner's prompt | `POST /api/v1/agent/prompt {project, agent, text, call_id}` | serve request `owner_prompt` → `Prompter.Prompt` (`port/launch.go:95`) behind `port.Control`'s rule (`port/terminal.go:122`) | new request, new CLI verb |
| interrupt | `POST /api/v1/agent/interrupt` | serve request → the kind's interrupt keys (`launch/stop.go:238`) and its `after_escape` | new request, new CLI verb |
| answer a dialog | `POST /api/v1/agent/answer {key}` | `PaneOps.SendKeys` (`port/terminal.go:47`) | later, after probe P3 |
| version | `GET /api/v1/meta` → `{api: 1, obor, build}` | `version.Version`, `X-Obor-Build` (`web.go:128`) | route only |

- **Where it lives.** Writes execute in serve: it is the one writer (`web.go:7-13`), it resolves an agent to its pane
  by the identity registry right before a send (`app/prompt.go:37-39`, never by label alone), and the prompt must be a
  recorded fact (who, from where, to whom). `internal/web` stays a separate process that sends requests
  (`Server.ask`, `web.go:653`), exactly as `/api/config` and `/api/pause` do. Every write has a CLI twin
  (`obor prompt <agent> "<text>"`, `obor interrupt <agent>`; names are the lead's call), denied to agents by the guard
  as the terminal-driving commands are. The twin is what makes it testable without a browser and usable from a shell.
- **Transport.** HTTP + JSON for calls, SSE for streams. SSE is stdlib on both sides, passes proxies and tunnels, and
  the client's input is discrete POSTs, so nothing needs a socket in both directions. WebSocket would mean a dependency
  or a hand-written RFC 6455 for no gain. The existing long poll (`web.go:758`) stays as it is.
- **Versioning.** A `/api/v1/` prefix for the session routes; within v1 only fields are added; a refusal is
  `{error, code}` with a closed `code` set (`blocked`, `no_agent`, `stopped`, `not_identified`, `disabled`,
  `serve_down`, `too_long`) so a client decides without reading prose. The existing unversioned routes stay; move them
  under v1 only when a second client reads them.
- **Per kind:** interrupt keys and what follows them (manifest `stop.interrupt`, `after_escape`), whether its hook
  tells a typed prompt (`caps.typed_prompts`, `agents/agents.go:504-507`), dialog shapes, the transcript format.
  **Per terminal:** `Recent`/`Screen` (all three give plain text, no ANSI: `herdr/socket.go:532-554`,
  `hc/client.go:355-374`, `rex/control.go:117-123`), `Prompt`, `SendKeys`, the status and its note, the refusal of a
  blocked pane. **Reused:** all of those, `view`, `launch.interrupt`, serve's socket. **Added:** two requests, the
  routes, SSE.

## 2. Owner prompt versus obor lines

**Type it, untagged, through `Prompter`.** Why not the inbox:
- Codex has none (`kinds/codex/kind/kind.go:127`), so the inbox is never the one path.
- Where there is one, the post is not the owner's turn: Claude takes it "as a message from another session"
  (`docs/design.md:909`), agy as a system message (`:924`), OpenCode's plugin marks it `obor: "line"` (`:915`), pi's
  arrives as a custom message (`kinds/pi/kind/kind.go:142-143`). An agent gives such a message less authority than its
  user's prompt, which is the opposite of what the owner asked for.
- A typed prompt needs no hook change: `typedByPerson` (`guard/prompt.go:120`) passes it and the lead's hook reports
  it (Claude, OpenCode, pi).

**Owner-wait:** serve ends it when it sends an `owner_prompt` to the lead, with the fold `OwnerTypedReq` has
(`wire/request.go:383`). Serve knows the owner wrote it, so this is certain and covers agy and Codex, whose hooks
cannot tell (`docs/design.md:888-890`). The hook's later report finds no wait: harmless.

**What typing costs (design for it, probe P1):**
- A draft in the input box stays and the prompt lands after it (hc: `docs/research/hc-probes.md:93-95, 101-103`; hc
  also holds a send up to a minute when a viewer typed a second before). Never clear the input for an owner prompt: a
  remote send must not delete a draft. The client shows the screen's tail next to the box, so the draft is visible.
- herdr is said to cut typed text at about 1 KB (`hc-probes.md:106-107`). Unverified for `agent.prompt`; if it holds,
  each terminal states its limit and serve refuses a longer text (`too_long`), never truncates.
- A blocked agent is refused before any key (`port/terminal.go:122-133`). Keep that: the answer is the `answer` verb.
- **This needs an owner line in `docs/decisions.md`:** "nothing is typed into the pane the owner writes in" (owner
  10-28, `docs/design.md:898`) was decided for obor's lines; the owner's own prompt from the web is typed. Without that
  line the task contradicts the design.

**Who can be prompted.** Lead, role agents and drive agents: yes, one verb. A drive agent is the owner's own
interactive agent and has no wrong-tab guard (`docs/design.md:530`). **A lane worker: no direct prompt in this
step.** The web gets a "resume" box on a worker's task that sends `ResumeReq` (`wire/request.go:83`), the path serve
already owns: the text is recorded on the task, delivered as a job, and the integrator can see it. A typed side prompt
would be invisible to the task's record and would trip the wrong-tab guard (`guard/prompt.go:92-110`), which should not
get a bypass tag (a tag makes it an obor line again). Screen, interrupt and resume cover a worker.

## 3. Reading output

- **Both, in this order.** Screen: one neutral call, works today on every pair, shows dialogs, drafts and the CLI's
  own UI. Transcript: the only source of a clean chat history, but per kind. `agents.Kind` reads only a transcript's
  last turn and context size (`agents/agents.go:60-64`); a message reader is a new kind call for five formats, and
  OpenCode's "transcript" is the plugin's token file, not messages (`kinds/opencode/kind/kind.go:149-150`).
- **Phone, first step:** status pill and note, the screen's last 60-200 lines in a monospace block that follows the
  end, a prompt box, an interrupt button. It is not pretty and it is enough to stop depending on the Claude phone app.
- **Phone, second step:** a chat view over a neutral `Message{role, text, at, tool}` from a kind call
  `Messages(tail)`, with the screen kept as the fallback for a kind that has none.
- **TUI replacement:** full screen, colours, every key, resize. That is the terminal's own attach (`hc attach`,
  herdr-app's window over hc), not obor's API. The app that replaces the TUI implements or wraps a `port.Terminal`
  (`port/port.go:106-117`) and uses the session API for everything obor knows. Do not put a PTY byte stream in
  obor web: it would be a fourth terminal implementation with remote keystrokes.
- **Dialogs.** Today: `status: blocked` and the terminal's note (`port/port.go:26, 39-42`; hc's note names the
  permission). First step: show them with the screen and refuse a prompt. Second step: `answer` sends one key from a
  fixed set (a digit, enter, esc; `port/terminal.go:12-19`) after the client showed the screen. No per-kind dialog
  parser: the owner reads the screen and picks. herdr can report a selection dialog as idle
  (`herdr/socket.go:479-480`), so the screen, not the status, is what the owner trusts.

## 4. Remote access and auth

A remote prompt box runs commands as the owner through an agent that may be in auto mode. Treat a device token as a
shell login.

**obor owns:**
- Loopback only, unchanged (`ListenAddr`, `web.go:892-913`). No TLS, no relay, no public bind.
- Named hosts: a flag for `Server.Hosts` (`web.go:80-82`; `webCmd` sets none today), and `sameOrigin`
  (`web.go:183-191`) accepting `https://<host>` for a named host (it compares to `http://` only).
- **Pairing:** `obor web pair` on the Mac prints a one-time code (minutes to live); the client trades it for a random
  device token, stored hashed (0600, machine state), listed and revoked by `obor web devices` / `unpair`. The page
  holds it in an HttpOnly SameSite=Strict cookie; a native client sends the same token as a bearer header.
- **Rule:** a request under a loopback name needs no token (the local browser, an SSH tunnel: as today); a request
  under a named host needs one on every route, reads included. Add a `Content-Security-Policy` (`script-src 'self'`):
  the page will show agent output.
- **Project switch:** a config key (for example `web.control`: `off` | `prompt` | `prompt+answer`, default `off`)
  that serve enforces on requests with source `web`, so the rule holds whatever fronts the socket.
- **Trace:** each owner prompt, interrupt and answer is a fact (device, agent, text) in the events; a toast on the Mac
  for one from a named host (`Terminal.Notify`, `port/port.go:114-116`).

**The owner owns:** the network path. Recommended: Tailscale Serve (tailnet only, HTTPS, no open port) or an SSH
tunnel. Never Funnel or a port forward; the guide says so. obor does not read Tailscale's identity headers: that
would rest on another tool's behaviour.

**Order:** ship control on loopback first. A phone with an SSH tunnel then works with no auth code at all (the Host is
loopback). Build pairing and named hosts only after the owner has used that.

## 5. UI layer

- **UI SDK facts (site only):** behaviours and unstyled parts, "you bring the styles"; beta, "some APIs may still
  change", one changelog entry (2026-11-12); install docs exist for React only (`@ui-sdk/react`, React 19). Svelte is
  named as a framework, but I found no `@ui-sdk/svelte` page, version or licence text. It has no message list, prompt
  input, terminal or table; nearest are Scroll Area's follow-to-end, Timeline, Token Input, Trigger Menu.
- **So T-1768's pilot is the gate:** `@ui-sdk/svelte` installs with Svelte 5.57 under exact pins, `make web` stays
  reproducible (`TestDistFresh`), the bundle's growth is measured, the licence file is in the package. If it fails,
  the session page loses nothing: it is plain markup either way.
- **Reuse:** no workspace package now. Split `web/src`: `client/` (typed API, SSE, types; no Svelte, a base URL and
  token instead of relative paths, `web/src/lib/api.ts:10`), `ui/` (props in, events out, no fetch, no route),
  `pages/` (wiring). A Tauri or Electrobun shell loads the same build against the same API. Extract a package when a
  second consumer exists.
- **Rewrite first:** nothing wholesale. The agent session page is new and is the first page on the split. Then Setup
  (`web/src/pages/Setup.svelte`, 498 lines, most of the form controls) gains most from UI SDK; Docs (632) least.

## 6. Order

**Probes first** (throwaway session, scratch dir; the live conformance tier is the place for the rows that stay):

| # | Probe | Decides |
|---|---|---|
| P1 | Typed owner prompt per kind × terminal: multi-line, 2 KB and 8 KB, a draft in the box, agent working, agent blocked; does the lead's hook report it typed | task A's limits and refusals |
| P2 | Interrupt per kind without quitting: keys, what is left in the input (Claude puts the prompt back: `kinds/claude/kind/kind.go:109-111`), is the session usable after | task B |
| P3 | Dialogs per kind × terminal: status and note at a permission and a trust prompt; does one key answer it | whether `answer` is built, and its key set |
| P4 | Messages per kind: where, what format, readable mid-turn; OpenCode's source | the chat view |
| P5 | T-1768's pilot (above) | UI SDK or not |
| P6 | Tailscale Serve in front of obor web: the Host and Origin that arrive, SSE through it | task H's checks |

**Tasks** (one goal each; A-C touch no file of each other):

| # | Goal | Files | After |
|---|---|---|---|
| A | `owner_prompt`: request, serve's send and fact, owner-wait end for the lead, CLI verb, guard denial for agents | `internal/app/wire/request.go`, new `internal/app/ownerprompt.go`, new `cmd/obor/prompt.go`, `internal/guard` | P1, the owner's decisions line |
| B | `interrupt`: request, the kind's keys without the quit, CLI verb | `internal/launch/stop.go` (extract), new `internal/app/interrupt.go`, new `cmd/obor/interrupt.go` | P2 |
| C | One screen read for the CLI and the web | `cmd/obor/read.go` → `internal/launch` | — |
| D | API v1 reads: meta, agents, screen, SSE stream | new `internal/web/session.go`, the mux in `web.go` | C |
| E | API v1 writes: prompt, interrupt through `ask`; refusal codes | new `internal/web/control.go`, `writeRoutes` in `web.go` | A, B, D |
| F | `web.control` config key, enforced in serve, a row on Setup | `internal/config`, `internal/app/configset.go`, `Setup.svelte` | A |
| G | Frontend split: `client/`, `ui/`, `pages/`; base URL and token in the client | `web/src` (moves only, no behaviour change) | — |
| H | Agent session page: status, screen, prompt box, interrupt, resume box for a worker; phone layout | `web/src/pages/Agent.svelte`, `web/src/ui` | D, E, G |
| I | Remote: named hosts, https origin, pairing and device tokens, CSP, the guide | new `internal/web/auth.go`, `cmd/obor/web.go`, README | H in use, P6, the owner's go |
| J | `answer` verb and its control | as A and E | P3 |
| K | `Messages` kind call and the chat view | `kinds/*/kind`, `internal/agents`, `web/src` | P4 |

**Not to build:** a PTY or terminal-emulator stream in obor web; an inbox path for owner prompts (a second path for
one job); direct prompts to lane workers; a per-kind dialog parser; TLS, a relay or a non-loopback bind; a UI package
or monorepo before a second consumer; WebSocket; start/stop/dispatch buttons in this step (they are serve requests
already and can follow the same pattern later). Nothing existing is removed.

## Concerns

- The typed path adds a 5 × 3 matrix that stubs do not prove; A and B need live conformance rows per kind, or this
  becomes the next source of field bugs.
- UI SDK is a beta whose Svelte package the site does not document. Keep it behind plain wrappers in `ui/` so a
  breaking release touches one directory.
- "Replace the TUI" and "prompt from the phone" are two products. This plan builds the second and keeps the first
  possible; if the owner means the first soon, the question to settle is the app's relation to hc, not obor web.
