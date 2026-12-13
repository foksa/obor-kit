# Desktop integration: notifications, menu bar / tray, a GUI app, other platforms

Date 2026-12-13 · desk research, read-only (no launchd, tccutil or sfltool; no code changed; no probe run on this Mac).
Sources: obor code (`macos/main.c`, `macos/obor.app/Contents/Info.plist`, `internal/osnotify`), `man open`, Apple's
documentation (`developer.apple.com/tutorials/data/documentation/usernotifications/…`), freedesktop and Microsoft specs,
Electrobun docs and GitHub (fetched today). **Every "unverified" below is something I could not confirm from a source
or a run; one owner-run probe closes the macOS ones (§A.6).**

## Answer first

| Item | Recommendation | Why, in one line |
|---|---|---|
| 1. Notifications (macOS) | Make `obor.app` post them with `UNUserNotificationCenter`; Go hands it a notification as an `obor://notify?…` URL through `open -g` (no cgo, no daemon needed). Keep `osnotify`'s osascript as the fallback when the app is absent. | The app is already a signed bundle with a bundle id (the one hard requirement), the toast then carries obor's name and icon, and a click can open `obor web`. |
| 2. Menu bar icon | `NSStatusItem` inside `obor.app`, not a Go tray library. | The app is already `LSUIElement` (no Dock icon). A status item is ~30 lines of Objective-C there; every Go route costs cgo or a second process. |
| 3. GUI app | Not Electrobun. If a window is wanted: a thin native shell (WKWebView in `obor.app`, pointed at `127.0.0.1:6267`); if a cross-platform shell is wanted later: Wails v3 or Tauri, as a client of `obor web`. | Electrobun's Go main process needs cgo (`CGO_ENABLED=1`) and a bundle layout of its own; obor already *is* the daemon and the UI. |
| 4a. Linux | D-Bus `org.freedesktop.Notifications` through `godbus/dbus` (pure Go). Tray: StatusNotifierItem, also over godbus. | Both are D-Bus specs; no cgo. GNOME needs an extension to show a tray icon. |
| 4b. Windows | Toast needs an AUMID plus a Start-menu shortcut that carries it. Pure Go is possible (WinRT through COM) but is the costliest port. | Microsoft's rule: no shortcut with an AUMID, no toast. |

## A. macOS notifications from the signed app

### A.1 What `UNUserNotificationCenter` needs

| Need | Finding | Source |
|---|---|---|
| A bundle | `UNUserNotificationCenter.current()` fails or crashes in a plain command-line program: a bare binary has no bundle identifier. `obor.app` has one (`dev.foksa.obor.app`, `Info.plist`). | Apple forum 724249 (search snippet: error on the line that calls `current()`); xctest thread 54187 (crash because no bundle id). Search snippets only; forum pages need JavaScript and were not readable here. |
| An authorization prompt | `requestAuthorization(options:)`; the system prompts **the first time**, records the answer, and later calls do not prompt again. | Apple, "Asking permission to use notifications" (read in full). |
| Entitlements | None found for **local** notifications. Push (`aps-environment`) is for remote notifications and not needed. | Apple's pages name no entitlement for local ones. **Unverified by a run**: the owner's signed build needs no extra entitlement; hardened runtime is no obstacle as far as I know. |
| A running process | To post: yes, the call is made from a process that has the bundle (the app, running). To **receive a click** after the app has quit: the system relaunches the app, and the delegate (`didReceive`) must be set at launch. | Relaunch on click is documented for iOS; **unverified on macOS 27** for an `LSUIElement` app. |
| A usable bundle id from a nested binary | One thread reports a nested binary inside an app bundle running fine from the CLI but `requestAuthorization` sometimes failing and returning "not authorized". Cause not given. | Forum snippet, unverified. So: post from the app's **main** executable, not a helper. |
| Language | The API is Objective-C/Swift. `macos/main.c` is plain C today; posting needs `main.m` (or C through the Objective-C runtime). It is built by `scripts/sign app`, not by Go, so obor's own binary stays `CGO_ENABLED=0`. | `macos/main.c`, `AGENTS.md` runtime constraints. |

### A.2 How a no-cgo Go process hands a notification to `obor.app`

| Route | How | Verdict |
|---|---|---|
| **Custom URL scheme** (`CFBundleURLTypes: obor`) | Go runs `/usr/bin/open -g obor://notify?title=…&body=…&id=…&url=…`. LaunchServices starts the app if it is not running (`-g`: do not bring it to the front), or delivers the URL to the running one (`application:openURLs:`). | **Recommended.** No cgo, no new daemon, no socket, no protocol of its own; the app can quit after posting. `man open` confirms `-g`-less `open` takes a URL, and that `--args` are only the argv of a *new launch* ("passed … in the argv parameter to main()"), which is why `--args` is not the route (a second `open --args` to a running app does not reach it; per `man open` text, not run). Cost: URL-encoded text, a length ceiling (not measured), and any local process can post one (also true of osascript today). |
| Launch with arguments | `open -n -a obor.app --args notify …` | Works, but one process per notification (`-n`) and no way to replace/group by id. Fine as the first spike, worse than the URL. |
| Local socket | App listens on a Unix socket (serve already uses `serve.sock`); Go writes a line. | Best for many fast notifications and for the menu bar later (state flows back); needs the app to **stay running** (a login item or `open` at first use). Choose it when item 2 lands. |
| Helper in the bundle / XPC | `Contents/Library/LoginItems/…` helper app or an XPC service. | Overkill for one message; a helper is a second bundle id with its own Notifications row. Not recommended. |

### A.3 Click, grouping, replacing

| Wanted | API | Source |
|---|---|---|
| Click opens obor web at a URL | Put the URL in `content.userInfo`; the delegate's `userNotificationCenter(_:didReceive:withCompletionHandler:)` runs for the click; the app does what `main.c` does today (`obor from <kit> web open …`) with that URL, or hands it to `open`. | Delegate API per Apple's UserNotifications docs (page not fetched; name from memory). |
| Replace | A new request with the **same `identifier`** replaces the earlier one. Use the needs-you key (`<project>:<task>`). | Apple, `UNNotificationRequest.identifier` ("If you use the same identifier when scheduling a new notification, the system removes the previously scheduled notification … and replaces it"). That sentence is about *scheduled* ones; replacing a **delivered** one by identifier is the commonly seen behaviour, **unverified here**. |
| Group | `content.threadIdentifier` groups related notifications; use the project. | Apple, `UNNotificationContent.threadIdentifier`. |
| Buttons | `UNNotificationCategory` with actions registered at launch. Not needed for "open obor web". | Docs not fetched. |
| Clear when resolved | `removeDeliveredNotifications(withIdentifiers:)` when the needs-you ends. | Name from memory; unverified. |

### A.4 What the user sees

| Where | What | Status |
|---|---|---|
| First post | One system prompt "obor would like to send you notifications" (Allow / Don't Allow). One time only. | Apple, "Asking permission…". |
| System Settings › Notifications | A row **obor** with the app icon (not "Script Editor"). Per-app switches: Allow Notifications, alert style (None / Banners / Alerts), Sounds, Badge, Show on Lock Screen, notification grouping. Row appears after the first authorization request. | Apple's support page (rate-limited today, 429), so from memory: **unverified**. |
| Sound, badge | Off unless asked for in `requestAuthorization` / the content. | Apple, same page. |
| Denied | Nothing shows; the only way back is the user's switch in Settings (a second request never prompts). Go must be told (`getNotificationSettings`), so `osnotify` can fall back or print why. | Apple. |

### A.5 Interaction with what exists

- Today's toast is `osascript` and macOS shows it as **Script Editor** (`docs/research/owner-notifications.md`, `internal/osnotify/osnotify.go`). That row and its alert style stay as the owner set them; they do not carry over to `obor`.
- The `obor` background-item rows and the disclaiming question (`macos-responsibility.md`, BACKLOG 12-13) are a separate mechanism (BTM / responsible process); a notification posted by the app is attributed to the **app's bundle** (the process that calls the API), which is the point. Not run to confirm.

### A.6 One owner-run probe (does not touch launchd, tccutil or sfltool)

A 40-line `main.m` in a scratch copy of the app (same bundle id, signed with the Developer ID): `requestAuthorization`, one post, a click handler that logs. Answer four things: (1) no new entitlement needed; (2) the prompt text and Settings row; (3) a click after the app has quit relaunches it and reaches the delegate; (4) same-identifier replacement of a delivered notification. A running copy that **shares the bundle id** with the shipped app would share its Settings row, so use the real id only after the owner is ready for that prompt.

## B. Linux and Windows

### B.1 Linux: freedesktop notifications from Go

| Item | Finding | Source |
|---|---|---|
| Protocol | `org.freedesktop.Notifications.Notify(app_name, replaces_id, app_icon, summary, body, actions, hints, expire_timeout) → id` on the **session bus**; `replaces_id` replaces; signals `ActionInvoked(id, action_key)` (a click on the notification itself raises it, with key `"default"` by convention) and `NotificationClosed`. `GetCapabilities` says whether `actions` and `body` are honoured ("the server is free to ignore" actions). | freedesktop Desktop Notifications spec §9 (fetched). |
| Go without cgo | `godbus/dbus` (pure Go; 1.2k stars, pushed 2026-10-13). Thin wrappers: `esiqveland/notify` (godbus; 81 stars, last push 2026-07-14, includes the action signals). A direct `Notify` call is ~20 lines on godbus. | pkg.go.dev, GitHub API (today); godbus's own `_examples/notification.go` (search). |
| Dependency policy | AGENTS.md allows a dependency only for a published spec, cgo-free and pinned: godbus implements the D-Bus spec, so it fits but is the owner's approval and its own task. | `AGENTS.md`. |
| Click opens a URL | Handle `ActionInvoked` and run `xdg-open <url>`; needs a **long-lived process** to hear the signal (serve is one). | Spec. |
| Not covered | Notification servers differ (GNOME Shell, KDE, dunst); which honour actions and replacement was not tested. | Unverified. |

### B.2 Windows: toasts

| Item | Finding | Source |
|---|---|---|
| Hard rule | An unpackaged desktop app must have a **Start-menu shortcut with `System.AppUserModel.ID`**; the AUMID must be passed when creating the toast notifier; without both the toast does not appear. The shortcut need not be pinned. Microsoft recommends the installer creates it. | Microsoft Learn, "How to enable desktop toast notifications through an AppUserModelID"; "Activating toast notifications from desktop apps" (search extracts). |
| Click / actions | Activation needs a **COM activator** (a CLSID on the shortcut and a registered server) for actions, inputs and in-process activation; a stub CLSID (any GUID, no server) gives only a plain toast. Use the `ToastGeneric` template. | Same, "Send a local toast notification from other types of unpackaged apps". |
| From Go | `git.sr.ht/~jackmordaunt/go-toast` (used by `beeep`), `gen2brain/beeep` (1.8k stars, pushed 2026-11-13): toast through the Windows Runtime COM API, PowerShell fallback. `go-toast/toast` is unmaintained (last push 2024-07-03). `beeep` also pulls a tray package. | GitHub API and `beeep/notify_windows.go` (fetched). Whether `jackmordaunt/go-toast` is cgo-free: **not checked**. |
| For obor | The installer (obor has `install.sh`; Windows has none) must create a shortcut with an AUMID such as `dev.foksa.obor`. A click would run `obor web open`. A port needs an installer first. | Inference. |

## C. Menu bar / tray

| Platform | Route | cgo? | Notes |
|---|---|---|---|
| macOS | `NSStatusItem` + `NSMenu` in `obor.app` (Objective-C). The app is already `LSUIElement` = true, so a status item is its only visible UI. State (needs-you count, serve up/down) flows from Go over the socket (A.2). | No (separate binary). | Recommended; same process as the notifier. |
| macOS, Go libs | `fyne-io/systray` requires cgo (its README: "this package requires cgo", 372 stars, pushed 2026-12-06). `gogpu/systray` claims pure Go on all three OSes (90 stars, created 2026-04-05: the maintainers' own claim, **not verified**). | fyne: yes; gogpu: claims no | A new, small library under a "dependency only for a published spec" rule: not recommended for macOS, where `obor.app` already exists. |
| Linux | StatusNotifierItem: three parts over D-Bus (item, watcher, host). Pure Go through godbus. KDE shows it natively (I could not source that); **vanilla GNOME has no tray since 3.26** and needs the AppIndicator/KStatusNotifierItem extension (Ubuntu ships it). | No | Plan for "no tray" on GNOME: the tray cannot be the only way to reach the page. |
| Windows | `Shell_NotifyIcon` (Win32), reachable without cgo through `golang.org/x/sys/windows`, or `tadvi/systray` (what `beeep` uses). | Likely no | Not researched further. |

Sources: freedesktop StatusNotifierItem spec (fetched); GNOME StatusIconMigration wiki and OMG Ubuntu (search snippets); `fyne-io/systray` README (search); GitHub API.

## D. Electrobun, Wails, Tauri, a plain shell

### D.1 Electrobun (blackboardsh/electrobun)

| Fact | Value | Source |
|---|---|---|
| What | Desktop app framework: system webview, one tightly integrated build/update workflow. MIT, ~13k stars, created 2024-02-28, v2.0.8 on 2026-12-01, pushed 2026-12-09. Its README marks v1 as launched; 2.x is current. Maintainer: "no expectation that I will review, respond to, or merge" PRs. | GitHub README and API (fetched today). |
| Runtime and native layer | Main process: Bun by default (TypeScript); also Cottontail (experimental), **Zig, Rust, Go, Odin**. Platform layer: Zig + Objective-C + C++. Build tool: Hutch (own CLI, pins toolchains). | README, "Compatibility". |
| Platforms | macOS 14+ (x64, arm64, WKWebView), Windows (x64, arm64, WebView2), Linux (x64, arm64, **WebKitGTK 4.1** plus GTK 3, Ayatana AppIndicator, librsvg packages). CEF (Chromium) bundling optional. | "Compatibility", "Cross-Platform Development". |
| Go | Supported with a pinned Go toolchain, but **"cgo is mandatory. The SDK is a cgo wrapper, so the build runs with `CGO_ENABLED=1`"**; `LoadCore()` `dlopen`s `libElectrobunCore`; the binary only runs inside a Hutch-built bundle (not `go run`); you own the event loop (`RunMainThread`). | "Hello World (Go)". |
| Features obor wants | `Tray` (menu items, click events; on Linux through AppIndicator), `Utils.showNotification` with title/subtitle/body/silent/id and an **on-click event with an action id** (macOS), `Wrap a Hosted Web App` guide exists (page name not found, not read). | Docs "Tray", "Utils" (fetched). |
| Size | README: "small self-extracting app bundles when using the system webview", zstd, kilobyte-scale bsdiff updates. A third-party figure of ~12 MB (older, mostly Bun) and a 50 MB HN comment: **no first-party number found**. | README; search extracts. |
| Maturity | Young (under 3 years), single maintainer, a commercial layer (Dash, hosted updates) beside it, apps list is mostly small tools. Linux and Windows support is documented as supported targets; **no outside evidence of quality** found. | README. |
| Conflict with obor | AGENTS.md: one static binary, `CGO_ENABLED=0`; `obor.app` is already signed, notarized, named, with its own bundle id and one Settings/background-item identity. Electrobun would add a second bundle layout, signing path (its own "Code Signing" page), Node-style toolchain (Hutch) and a Bun or cgo-Go main process. | `AGENTS.md`, `macos-signing-plan.md`. |

### D.2 Alternatives

| Option | Language / native | Platforms | State (GitHub API, today) | Fit for a Go daemon that serves a web UI |
|---|---|---|---|---|
| **Plain native shell** around `obor web` | Objective-C `WKWebView` in `obor.app`; later a tiny GTK/WebView2 shell per OS | per OS you write | n/a | Smallest. The UI stays in the browser or a window pointing at `127.0.0.1:6267`; no second UI stack. macOS first, nothing else to maintain yet. |
| **Wails v3** | Go backend + system webview; **cgo on macOS/Linux** (webview bindings); has `NewSystemTray` and a Notifications service with actions/inputs | macOS, Windows, Linux | v3.0.0 and v3.1.0 tagged; nightlies 3.2.0 daily; 37k stars; its own docs still say "alpha" in places (**sources conflict**) | Closest in language: Go main process, but it wants to *own* the process and the UI, which duplicates `obor web` and breaks `CGO_ENABLED=0`. Usable as a **separate** GUI binary that loads the served URL. |
| **Tauri 2** | Rust core + system webview; notification plugin exists (not fetched) | macOS, Windows, Linux (+ mobile) | 2.13.x, 113k stars; v3 alphas daily | Best-maintained and largest; Rust toolchain is new to the repo. As a thin shell on `127.0.0.1:6267` it works with the daemon unchanged. |
| **Electrobun** | TS/Bun or Zig/Rust/Go(cgo)/Odin | macOS, Windows, Linux | 2.0.8, 13k stars | See D.1: Go needs cgo; young. |

Sources: Wails and Tauri releases and repo metadata (GitHub API, today); Wails v3 docs (search extracts; its site was behind a JS check, not read); Tauri plugin docs: **not read**.

### D.3 Which fits

obor is a Go daemon plus a served web UI. A GUI framework adds value only where the browser cannot go: a window of its own, the tray and notifications. Both of those are small on macOS (`obor.app`) and are D-Bus and shortcut tasks elsewhere. So: **do not adopt a framework for items 1 and 2**. For item 3, when a window is wanted, a shell that loads `http://127.0.0.1:6267` keeps one UI; between Wails v3 and Tauri the deciding factor is the owner's toolchain preference (Go-only shop: Wails, accepting cgo in that one binary; stability: Tauri). Electrobun is the one whose Go story contradicts the repo's cgo rule and whose maturity is the least.

## E. Unknowns and how to close them

| Unknown | What would settle it |
|---|---|
| macOS: entitlements, prompt text, click-after-quit, replacement of a delivered notification | The §A.6 probe (owner-run, scratch app). |
| Whether a Settings row survives the signed app being rebuilt (same Team ID and bundle id) | The same probe, run twice across a re-sign. |
| URL length ceiling and encoding for `obor://notify` | Same probe: send a 2 KB body. |
| Linux servers' support for actions and replacement | A short Go probe against GNOME Shell and KDE (not available here). |
| Windows: is `jackmordaunt/go-toast` cgo-free; COM activator from pure Go | Read its source; a Windows VM. |
| Wails v3 stable status; Tauri notification plugin on macOS (needs bundle id too) | Read the current Wails release notes and the plugin docs. |
| Electrobun in practice (size of a hello-world bundle, Go build on this Mac) | `hutch electrobun init go-app` in a temp dir; not run (installs a toolchain). |

## F. Out of scope, flagged

- Windows and Linux ports need more than notifications: obor's launchd-based `serve` supervision, the `bin/obor` bash shim and `install.sh` are macOS-specific (not researched).
- A new dependency (godbus, a tray library) is an owner decision under AGENTS.md; this doc recommends none for macOS.
