# Owner notifications: does "an agent waits for you" reach the owner?

Question (owner 11-30): "can herdr or other apps show tiny notifications (toasts) when an agent needs me? I work in
parallel or do other stuff while agents work and sometimes miss that one paused for a question."

- Date: 2026-11-30. macOS (Darwin 27.2), one machine. herdr 0.9.5 with the Sheprd GUI client
  (`/Applications/Sheprd.app`, running) as the foreground client; Claude Code docs as of today.
- Test notifications sent (three in all, all titled "obor research test N"):
  1. **17:48:42**: `herdr notification show "obor research test 1" --body … --sound none`. herdr answered
     `{"reason":"shown","shown":true}`.
  2. **17:50:47**: `osascript display notification` from a throwaway one-shot LaunchAgent
     (`gui/501/obor.research.notifytest`, booted out right after). It exited 0 with no output.
  3. None. **Not verified:** whether 1 and 2 were actually visible on screen, and as what (see Unknowns). The owner
     can answer that in one line.

## Answer first

1. **Today obor toasts the owner on four events:** a needs-you fact (from any source, including a *worker's* blocked
   pane and a worker's `Blocked:` report), the 30-minute idle ping, `obor idle --owner`, and a briefed role agent
   still stopped after its wake. All four go through one call, `Panes.Notify`. On herdr that is herdr's
   `notification.show`. On hc and Rex it is `osascript display notification` (`internal/osnotify`).
2. **The gap: a lead or role agent that waits produces nothing.** If the lead, reviewer, researcher, advisor or
   integrator stops at a Claude permission prompt, an AskUserQuestion, a trust dialog, or a Codex/OpenCode/agy/pi
   approval, obor sends no notification. The watchdog acts on `blocked` only for lanes with an open task. For a role
   agent, `blocked` only shows as `waiting` in the brief status the lead reads. The lead's own pane is not watched.
3. **On herdr, obor's toast may not be OS-level, and may not show at all.** The owner's herdr config has
   `[ui.toast] delivery = "off"`. By herdr's docs that makes `notification.show` answer `disabled`. herdr nevertheless
   answers `shown` (test 1, and no `disabled` line in any project's serve.log), so the Sheprd client applies its own
   policy. Whether that is an in-app toast or a Notification Center banner is unverified. herdr delivers only through
   the foreground client, and it suppresses popups for the active tab.
4. **Recommendation, smallest change:** (a) Add one serve rule: any agent pane obor knows whose terminal status is
   `blocked` gets one toast per blocked episode. It is cleared when the status leaves `blocked`, and a worker whose
   needs-you{blocked} already toasts is skipped. This is kind-neutral because it reads the terminal's status, not the
   agent's hooks. (b) Make the toast OS-level on every terminal: post it through `osnotify` (osascript) on herdr as
   well, or have the owner set herdr's `delivery = "system"`. Details are in §4.

## 1. What obor notifies today

### The one call

`port.Panes.Notify(ctx, title, body)` is the only owner notification path. The `toast` helper wraps it and logs a
not-shown or failed toast once, then drops it (`internal/app/toast.go:15-27`). Nothing retries, plays a sound or sets
a badge. Only a failure is logged, so a toast that was shown leaves no trace in serve.log.

| Terminal | Implementation | Where it appears |
|---|---|---|
| herdr | `notification.show {title, body}`, no `sound` and no `position` (`internal/herdr/socket.go:807-819`, `internal/herdr/panes.go:125`). The not-shown reasons `busy`, `rate_limited`, `disabled` and `no_foreground_client` become `port.NotShown`. | Whatever herdr's `[ui.toast] delivery` says, through the foreground attached client: `herdr` = in-app toast, `system` = macOS notification (terminal-notifier, else osascript), `terminal` = asks the outer terminal, `off` = `disabled` (herdr docs, configuration.mdx and socket-api.mdx at v0.9.5). Under Sheprd: see §1.3. No sound, because obor sends `sound` none (the default). |
| hc | `osnotify.Notifier.Show` → `osascript -e 'display notification (item 2 of argv) with title (item 1 of argv)' -- title body` (`internal/hc/panes.go:147-153`, `internal/osnotify/osnotify.go`). hc has no notifications of its own. | macOS Notification Center, attributed to Script Editor (herdr's docs say the same of its osascript fallback). No sound. It cannot focus the pane on click. On another OS it is not shown. |
| Rex | The same `osnotify` path (`internal/rex/panes.go:338-344`). Rex has no notifications of its own. | The same as hc. |

serve runs as a per-project user LaunchAgent (`~/Library/LaunchAgents/obor.serve.<project>.plist`, `bin/obor serve`,
in the gui/501 domain). Test 2 showed that osascript runs from that context without error. Whether macOS shows the
banner depends on Script Editor's setting under System Settings › Notifications. I could not read that setting:
`com.apple.ncprefs` gave no entry for it. No project here runs on hc or Rex, so no serve.log has an `osascript:` line.

### The events

| Event | Rule / call site | Title | When, how often |
|---|---|---|---|
| needs-you fact in force | `needsRule` → `act.after = a.toast` (`internal/app/needs.go:81-118`, text `needsToast` `:122`) | `obor: <project> needs you` | Once per needs-you, riding its first lead line. The 30- and 60-minute repeat lines do not toast again. Skipped when the project has no lead, for msg-task facts, and for a closed task's watchdog fact. |
| idle ping | `idlePingRule` → `panes.Notify` as the rule's call (`internal/app/idle.go:308-326`) | `obor: <project> is idle` | 30 min after an unacknowledged idle line, once per idle key. Not sent while an owner-wait is in force. |
| owner-wait begins | `obor idle --owner` → `a.toast` (`internal/app/idle.go:439-442`) | `obor: <project> waits on you` | Once per call, before the reply (bounded at 5 s). |
| role agent stopped | `stopAlarmRule` → `a.toast` (`internal/app/stopwake.go:265-290`) | `obor: <project> needs you` | Once per stop, when a briefed role agent is still stopped after its wake (`wakeAlarm`). |

The needs-you facts that therefore toast include: a worker pane `blocked` (`internal/app/watchdog.go:208-214`), a
worker's `task_done` `Blocked:` report (`ask`, `internal/app/fetch.go:455-470`, "the owner is notified"), a
trust-dialog hold of a serve-made start (`trustNeeds`, `internal/app/trust.go:41-50`), stalled, agent or pane exited,
an ambiguous agent, the merge loop's held blocks (for example a full-check RED on a task), the nightly's verdicts
(`internal/app/nightly.go:257`), and a failed review start (`internal/app/review.go`).

### What the owner actually gets on herdr today

- serve.log counts across all eight projects: the only toast failures are `rate_limited` (5 in all: obor-kit 2,
  foksa-dev 2, codex-image-tool 1). There is no `disabled` and no `no_foreground_client`.
- herdr's server log shows `notification.show` requests from obor completing `ok` (for example `obor:6` at
  2026-11-30T13:13:26Z).
- But `~/.config/herdr/config.toml` has `[ui.toast] delivery = "off"` and `[ui.sound] enabled = false`. By the docs,
  every one of these should have answered `disabled`. Sheprd's managed config says "Inherit shared [ui.toast]
  delivery … Only delivery = "herdr" enables in-app toasts; "off", "terminal", and "system" do not", and also
  "'Needs attention' and custom notifications (herdr notification show) still appear"
  (`~/.config/herdr/config-gpui.toml:225-237`). That points to custom notifications bypassing delivery under Sheprd,
  but it does not say where they appear (in-app or Notification Center).
- Sheprd has a `[bell]` table (dock bounce while in the background, optional alert sound) and a `[remote]` table
  whose comment says it can keep "sending notifications" to paired phones ("generic" or "excerpt") after Sheprd quits
  (`config-gpui.toml:256-263, 590-607`). Neither is set here. Neither table is in herdr's own docs, so they are
  Sheprd-only.

## 2. The gaps: an agent paused for you

| Situation | Toast today? | Why (code) |
|---|---|---|
| Worker pane `blocked` (any kind, as the terminal reports it) | **Yes**, once | watchdog `judge` → needs-you{blocked} with the pane's question (`watchdog.go:208-214`) → `needsRule`. It ends when the pane works again (`:203-206`). |
| Worker's `Blocked:` report (task_done) | **Yes**, once | `ask` → needs-you{asks: …} (`fetch.go:455-470`). |
| Serve-started agent held at "Trust this folder?" | **Yes**, once | `trustNeeds` (`trust.go:41-50`). |
| Briefed role agent stopped (API error, limit) and not recovered by its wake | **Yes**, once | `stopAlarmRule`. |
| **Lead** at a Claude permission prompt or AskUserQuestion (or a Codex/OpenCode/agy/pi dialog) | **No** | The watchdog iterates `p.openTasks()` only (`watchdog.go:105`). No rule reads the lead pane's status. The needs rule even requires a lead to line, and a line to a blocked lead is refused by `GuardPrompts` (`internal/app/port/terminal.go:69-79`) and waits. Nothing tells the owner. |
| **Role agent** (reviewer, researcher, advisor, integrator) at a dialog | **No** | `briefStage` reports `waiting` when its pane is `blocked` (`internal/app/brief.go:168-169`). That is visible only to whoever runs the brief status. There is no fact and no toast. |
| Any agent waiting at its prompt with a question in plain text (no dialog), for example a lead asking the owner in prose | **No** (by design the lead runs `obor idle --owner`, which toasts) | herdr reports `idle`/`done`, not `blocked`. Without the owner-wait, the 30-min idle ping is the only toast. |
| A dialog the terminal does not recognize | **No** | herdr's blocked is "deliberately strict": only known approval, question or permission UI. An unknown prompt reads `idle` (herdr agents.mdx). |

So the owner's description ("one paused for a question" while they do other work) is mostly the lead and role-agent
rows. Workers are already covered, although on herdr the "covered" toast is subject to §1.3.

Per kind, what knows about a wait:
- **Claude Code**: `Notification` hook (`permission_prompt` ~6 s after the dialog, deferred by keystrokes;
  `elicitation_dialog` ~6 s; `idle_prompt` ~60 s after a turn; AskUserQuestion is not documented under any type) and
  `PermissionRequest` (before the dialog shows; not documented for AskUserQuestion). No event marks the end of every
  wait: `PostToolUse` fires after an approved tool, and nothing fires on a denied dialog (code.claude.com hooks.md).
  Claude also emits OSC 7501 "waiting", but only when the terminal answers the query (`docs/research/osc7501.md`),
  so not under herdr 0.9.5. obor installs no `Notification` or `PermissionRequest` hook (`hooks/hooks.json`:
  PreToolUse, SessionStart, Stop, StopFailure, UserPromptSubmit).
- **Codex**: hooks include `PermissionRequest`. The legacy `notify` program covers turn-complete only
  (`agent-cli-and-herdr-capabilities.md:227-238`).
- **OpenCode**: `permission.asked/replied`, `form.created/replied/cancelled` events. herdr's own plugin maps them to
  `blocked` (`agent-cli-and-herdr-capabilities.md:436-443, 512`).
- **pi, agy**: report state to herdr through integrations (herdr integrations.mdx). I found no "waiting for user" hook
  of their own in the existing research.

Doing this per kind means four or five different hooks with different timing and no common "answered" event. The
terminal's `blocked` status already merges them (herdr: screen manifests for Claude and Codex, integration reports
for OpenCode and pi; hc and Rex: OSC 7501 `waiting` from the agent itself).

## 3. Options on macOS

| Option | What it needs | Cost | Covers | Notes |
|---|---|---|---|---|
| **A. herdr `delivery = "system"`** (owner config, no code) | One line in `~/.config/herdr/config.toml`. A foreground attached client. terminal-notifier optional (not installed; the osascript fallback shows as Script Editor). | Zero code | herdr only. herdr's own "needs input" notification for **every** background pane it sees blocked, plus obor's toasts. | Kind-neutral via herdr's detection. Suppressed for the active tab (fine). No obor dedupe: a blocked worker gives herdr's banner and obor's needs-you banner. Does not cover hc or Rex. How Sheprd treats `system` is unverified (its comment says only `herdr` enables *in-app* toasts). |
| **B. `delivery = "herdr"`** | Config | Zero | herdr, in-app only | Not seen when the owner is in another app. That is the owner's case. |
| **C. obor posts through `osnotify` on every terminal** | Route `App.toast` (or herdr's `Panes.Notify`) to osascript as well, or instead. | Small: one adapter line plus a test | All terminals, OS-level | Works from serve's LaunchAgent (test 2 exited 0). Needs Script Editor allowed in Notifications (macOS asks once, or it is off). The banner says "Script Editor" and a click opens Script Editor, not the pane. `display notification … sound name "Glass"` adds a sound. terminal-notifier (`-group <key>` replaces and `-remove <key>` clears) would give the "cleared when answered" behaviour, but it is a non-shipped dependency (AGENTS.md runtime deps). |
| **D. Claude Code `Notification` hook** | A hook entry in `hooks/hooks.json` that calls serve or posts directly | Small, but Claude only | Claude agents (lead and roles included) | ~6 s delay. AskUserQuestion type undocumented. No reliable "answered" event for clearing. Codex `PermissionRequest`, OpenCode `permission.asked` and pi each need their own. Not kind-neutral, so not recommended as the main path. |
| **E. Sound only** | herdr `notification.show` `sound: "request"` (obor sends none today), or osascript `sound name` | Trivial | Anyone in earshot | The owner has `[ui.sound] enabled = false`. A sound is easy to miss and gives no "which". Useful only as an add-on to C. |
| **F. Phone** | Claude app on the phone, same claude.ai account, **Remote Control connected** for each local session, `inputNeededNotifEnabled` ("Push when actions required") on. Or `agentPushNotifEnabled`, where the model decides. | Owner setup per session, no obor code | Claude sessions only, permission prompts and questions | Not kind-neutral. Skipped while the owner is focused on that terminal. No documented hook trigger (code.claude.com remote-control.md, mobile.md). Sheprd's `[remote]` phone pairing might push herdr notifications to a phone, but it is undocumented in herdr's docs and was not probed. |

## 4. Recommendation

Two small pieces:

1. **One rule: blocked agent → one toast** (`internal/app`, next to `stopAlarmRule`). It covers every agent obor
   resolves in the project (lead, briefed role agents, lane agents) whose terminal status is `blocked`.
   - Toast `obor: <project>: <agent> waits on you` with the pane's Note or first question line. This reuses the
     watchdog's question read where there is one.
   - Key: the agent plus the moment its status became `blocked`, so there is one toast per wait. A new wait after an
     answer gets a new key.
   - "Cleared" means the episode ends when the status leaves `blocked`. No re-toast while it stays blocked. This
     matches the needs rule's "a repeat does not toast again".
   - Skip lane agents of open tasks. The watchdog's needs-you{blocked} already toasts them, so there are no
     duplicates.
   - Kind-neutral: it reads `port.Pane.Status`, which every terminal adapter fills.
   - What it cannot see: a dialog the terminal does not recognize (herdr's strict detection), and a plain-text
     question (the lead's `obor idle --owner` covers that).
2. **Make obor's toast OS-level everywhere.** Have `App.toast` post through `osnotify` on herdr as well. Either always,
   or when herdr answers anything other than `shown` (the owner's config says `off`). That gives one path, one look
   ("Script Editor" banner), and the same behaviour on herdr, hc and Rex. Add `sound name` if the owner wants a sound.
   Alternative with no code: the owner sets herdr `delivery = "system"`. That also gives herdr's own blocked
   notifications for every pane, but it doubles banners for workers, does nothing on hc or Rex, and its behaviour
   under Sheprd is unverified.

Not recommended as the main path: per-kind hooks (D), because there are five mechanisms, the timing is delayed, and
no kind has a common "answered" event. The phone (F) is Claude-only and needs a Remote Control session each time. It
is a good owner-side add-on, not obor's job.

Real clearing (removing the banner once answered) is possible only with terminal-notifier
(`-group`/`-remove`). osascript banners cannot be withdrawn. One toast per wait, no repeats, is the achievable
"no spam" with what ships.

**Concern (Speak up).** Today a toast that works and a toast that was silently in-app or swallowed look the same:
serve logs only failures, and herdr says `shown` even with `delivery = "off"`. Logging the toast's delivery result
once per serve start (shown/not shown, through what) would make this checkable without asking the owner.

## Unknowns and how to find out

- **Did tests 1 (17:48:42) and 2 (17:50:47) appear on screen, and where?** Ask the owner: in-app Sheprd toast, a
  Notification Center banner (from Sheprd or Script Editor), or nothing. That settles §1.3 and whether Script Editor
  has notification permission.
- How Sheprd delivers `notification.show` with `delivery = "off"`, and what it does with `system`: read Sheprd's docs
  or ask its author. Its config only says custom notifications "still appear".
- Whether herdr's Claude manifest reports AskUserQuestion as `blocked`. Probe: one Claude pane in a scratch herdr
  session, ask a question tool, read `pane.agent_status`. The guard denies driving herdr from here, so the lead or
  owner would run it.
- Whether hc and Rex report `blocked` for each kind's dialog. Their status comes from OSC 7501, which Claude and agy
  emit only when the terminal answers the query (`osc7501.md`).
- herdr's `rate_limited` thresholds are not in the docs pages read.
- Sheprd `[remote]` phone notifications: not probed.

## Sources

- Code: `internal/app/toast.go`, `needs.go`, `idle.go`, `stopwake.go`, `watchdog.go`, `fetch.go`, `trust.go`,
  `brief.go`, `nightly.go`; `internal/app/port/terminal.go`; `internal/herdr/socket.go`, `panes.go`;
  `internal/hc/panes.go`; `internal/rex/panes.go`; `internal/osnotify/osnotify.go`; `hooks/hooks.json`.
- Local: `~/.config/herdr/config.toml`, `config-gpui.toml`, `herdr-server.log`; each project's
  `.obor/state/logs/serve.log`; `~/Library/LaunchAgents/obor.serve.*.plist`; `herdr notification show --help`.
- herdr v0.9.5 docs: `docs/next/website/src/content/docs/{configuration,socket-api,agents,integrations,cli-reference}.mdx`
  at raw.githubusercontent.com/herdrdev/herdr/v0.9.5/…, https://herdr.dev/llms.txt. These were read by a fetch agent,
  and its summary of config-reference.json is marked unverified.
- Claude Code: https://code.claude.com/docs/en/hooks.md (Notification, PermissionRequest, PermissionDenied),
  terminal-config.md, settings-reference.md (`preferredNotifChannel`), remote-control.md and mobile.md (push). These
  were read by a docs agent, so verify exact wording before quoting it.
- Earlier research: `docs/research/agent-cli-and-herdr-capabilities.md` (§5.5, kinds' events), `osc7501.md`,
  `lead-feedback-idle-visual.md`.
