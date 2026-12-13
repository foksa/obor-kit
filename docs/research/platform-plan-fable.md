# Platform layer plan: Linux first, Windows in view, notifications first

Date 2026-12-13 · advisor (Fable) for the lead · macOS 27.2.1, Go 1.27.5 darwin/arm64. Read-only except this file.
Inputs: `docs/decisions.md:12-16`, `docs/research/platform-inventory.md`, `docs/research/desktop-integration.md`,
`docs/research/macos-responsibility.md` (context), `AGENTS.md`. Marks: **[run]** run here today, **[src]** code read,
**[web]** fetched today, **[unverified]**.

## Recommendation

1. **Cut two seams now, not eight.** Linux is POSIX, so only two of the inventory's eight seams change anything
   for a working Linux obor: the **service manager** (launchd / systemd --user) and **notifications** (obor.app /
   D-Bus / osascript). A third is one function, not a package: **open a URL** (`open` / `xdg-open`). Five of the
   eight (lock split, IPC transport, path helpers, shell dialect, self-exec split) and the `AtShell` change are
   Windows-only work: they go to the Windows backlog with their seam named, and no code moves for them now. The
   `internal/platform` grab-bag is dropped: nine unrelated functions in one package is not "one job each"
   (`AGENTS.md:7`).
2. **No build tags between macOS and Linux.** Every backend that compiles on any unix stays in an untagged file and
   is chosen by an injected `GOOS` value, the pattern the code already uses (`internal/service/service.go:54,74`,
   `internal/osnotify/osnotify.go:17-27`, `internal/agents/agents.go:349`). Then this Mac's lane tests, vet and
   deadcode cover the Linux backends on every merge. Tags are only for the unix / Windows pair, where a file cannot
   compile on the other side (`//go:build unix` and `_windows.go`).
3. **Notifications get one type and one chain.** `osnotify.Note{ID, Group, Title, Body, Page}`; per platform the
   first backend that can show it wins: macOS obor.app → the terminal's own → osascript; Linux D-Bus → the terminal's
   own; elsewhere the terminal's own. A click opens `http://127.0.0.1:6267/#<Page>` through `obor web open <page>`.
   The macOS hand-off is a spool file plus `obor://notify/<id>`, not the text in the URL (see §1.2: a web page can
   open an `obor://` link).
4. **Verify in three tiers.** (a) Gate, every merge, on this Mac: `GOOS=linux` build for both architectures and
   `GOOS=linux go vet -tags integration ./...`; both pass today in under 8 s [run]. (b) Nightly, non-gating at first:
   the whole suite inside one Linux VM (Lima, Ubuntu LTS, arm64), which also has a real `systemd --user` and a
   session bus, which a container does not. (c) Per release, by hand: a desktop session (GNOME, KDE), herdr's Linux
   binary and the agent CLIs. This Mac has no container or VM tool installed today [run], so (b) starts with an
   owner install.
5. **Windows stays "in view" by a compile ratchet**, not by porting: a `WINDOWS_PKGS` list in the Makefile that the
   gate vets with `GOOS=windows`. It starts with the 12 packages that vet today [run] and only grows. The backlog
   document is `docs/plan/windows-backlog.md`, one row per deferred item, added in the same diff that defers it.
6. **Terminals need no new adapter for Linux**: herdr ships Linux binaries (v0.9.5: `herdr-linux-x86_64`,
   `herdr-linux-aarch64`, and `herdr-windows-x86_64.zip`) [web]. The inventory's "add a tmux or wezterm adapter"
   (`platform-inventory.md:128,163`) is not needed first; a verification task replaces it.

What I measured before recommending this [run]:

| Check | Result |
|---|---|
| `CGO_ENABLED=0 GOOS=linux GOARCH={amd64,arm64} go build ./cmd/obor` | both build |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go vet -tags integration ./...` (test files included) | passes, 7.9 s wall, warm cache |
| `CGO_ENABLED=0 GOOS=windows go build ./cmd/obor` | fails at `internal/agents/efforts.go:87,118` (first of several) |
| `GOOS=windows go vet <pkg>`, one package at a time over `internal/…`, `kinds/…`, `cmd/…` | 12 pass, 40 fail (most only because they import `internal/project`) |
| Files with direct POSIX process calls (`Setpgid`, `Setsid`, `Kill`, `Flock`, `Exec`, `Statfs`, `Getpgrp`) | 12 files |
| Container or VM tools on this Mac (`docker podman colima limactl orb nerdctl container tart multipass qemu`, `/Applications`) | none |
| `.github/` | none: no CI outside this Mac |

## 1. Seams

### 1.1 Against the inventory's eight (`platform-inventory.md:152-163`)

| # | Inventory seam | Verdict | Why |
|---|---|---|---|
| 1 | `internal/sysproc` (11 functions) | **Later, and smaller.** A leaf with `Group`, `Alive`, `Detach` and the group kill only. | Not needed for Linux. Its value is one owner for six `Setpgid` copies (`internal/project/project.go:205-219`, `internal/agents/efforts.go:87`, `kinds/agy/kind/deliver.go:140`, `kinds/agy/kind/kind.go:512`, `kinds/codex/kind/efforts.go:158`, `kinds/pi/kind/models.go:47`; `AGENTS.md:54`) and the Windows compile floor. `ReadProcs`, `OpenFiles`, `ProcessCwd` and `DiskFree` stay where they are: each already has an owner and a function seam (`internal/background/background.go:40-48`, `Launcher.Open` at `internal/launch/session.go:224-227`, `Scratch.GitAlive`, `app.Disk.Free`). |
| 2 | `project/lock_{unix,windows}.go` | **Windows backlog.** | `flock(2)` is right on Linux (`internal/project/lock.go:40-68`). |
| 3 | `internal/ipc` | **Windows backlog.** | `AF_UNIX` works on Linux and the limit is already 107 there (`internal/project/socket.go:13-18`). |
| 4 | `internal/service` `Manager` | **Cut now**, but keep `Service` and `Web` as the callers' types and put the backend inside the package (§1.3). | The two structs already are the seam (`GOOS` field, `ExecLaunchctl` var at `service.go:734`); what leaks is `PlistPath()`, `os.Getuid()` and the word "launchd" in seven `cmd/obor` files. |
| 5 | `internal/platform` | **Drop as a package.** Notifications stay in `internal/osnotify` (§1.2). Open-URL is one function in `cmd/obor` (§1.4). `HomeDir`, `UnderDir`, `IsExecutable`, `LookPath`, `LinkPath`, `SQLiteURI`, `BinaryName` are Windows backlog rows, each landing in the package that owns the path today. | One job per package. |
| 6 | Shell `Dialect` | **Windows backlog.** | Panes run a POSIX shell on Linux. `fish` as a login shell is a Linux risk, not a seam (§5). |
| 7 | `selfexec/exec_{unix,windows}.go` | **Windows backlog.** | `syscall.Exec` is right on Linux (`cmd/obor/service.go:244`). |
| 8 | `port.Terminal`, `ProcessInfo.AtShell` | **Windows backlog** for `AtShell`; **no new adapter** for Linux. | herdr runs on Linux [web]; `FgPGID == ShellPID` holds on a POSIX PTY (`internal/app/port/terminal.go:579-587`). |

### 1.2 Notifications (`internal/osnotify`)

```go
// Note is one notification for the owner.
type Note struct {
    ID    string // a later Note with the same ID replaces this one ("": replaces nothing)
    Group string // the project: its notes group together
    Title string
    Body  string
    Page  string // obor web's route a click opens: "/t/<project>/<task>", "/a/<project>/<agent>", "/p/<project>"; "": "/"
}

// Notifier shows a Note with the first backend of its platform that can.
type Notifier struct {
    GOOS   string                                  // "": this platform
    Home   string                                  // where the obor app and the spool are
    App    func(ctx context.Context, n Note) error // darwin: the obor app (nil: the real one)
    Bus    func(ctx context.Context, n Note) error // linux: org.freedesktop.Notifications (nil: the real one)
    Script func(ctx context.Context, title, body string) error // darwin: osascript (nil: the real one)
    Open   func(ctx context.Context, url string) error         // what a click runs on linux (cmd/obor wires it)
}

func (n Notifier) Show(ctx context.Context, note Note) error // nil: shown; else why no backend showed it
func (n Notifier) Listen(ctx context.Context) error          // linux: hears clicks until ctx ends; elsewhere returns at once
```

- **Chain.** `port.Toast` (`internal/app/port/terminal.go:611-621`) composes it and returns
  `func(ctx, osnotify.Note) error`: the OS backend first when one exists for the platform, then the terminal's own
  `port.Notifier` (`internal/app/port/port.go:135-137`, herdr's `notification.show` at
  `internal/herdr/panes.go:115`), then on macOS osascript. One shows, never two. `app.notify`
  (`internal/app/toast.go:24-50`) keeps logging the result and what showed it; `notifyVia` (`toast.go:54-59`)
  takes the name from the chain instead of deciding by the panes' type.
- **Pages.** The four call sites pass one each: a needs-you fact its task page, or the project page for a project
  fact (`internal/app/needs.go:119-122,129-136`); a blocked agent its console (`internal/app/blocked.go:79-80`);
  the idle ping and the owner-wait the project page (`internal/app/idle.go:323-325,441`); a stopped role agent its
  console (`internal/app/stopwake.go:300-302`). The route strings have one owner in Go already,
  `internal/web/feed.go:132-147`; they move to a leaf both `web` and `app` import (`app/wire`, which `feed.go:18`
  imports) and return the route without `#`. `ID` is the fact's key (project + task or agent), so a repeat
  replaces its earlier note and does not stack.
- **macOS backend.** Go writes `~/.obor/notify/<id>.json` (mode 0600, `project.WritePrivate`) and runs
  `/usr/bin/open -g -a <~/Applications/obor.app> obor://notify/<id>`. The app reads the file by id (id matched
  against `[a-z0-9-]+`), posts with `UNUserNotificationCenter` (`identifier` = `ID`, `threadIdentifier` = `Group`,
  `userInfo` = `Page`), removes the file, and writes one line to `~/.obor/notify/status` (`authorized`, `denied` or
  `error: …`). On a click it runs what `macos/main.c:37` runs today with the page added:
  `~/.obor/bin/obor from <kit> web open --alert <page>`.
  Why a spool file and not `obor://notify?title=…&url=…` (`desktop-integration.md:36`): a custom URL scheme can be
  opened by any web page, so text and a target in the URL let a site post an obor notification whose click opens a
  URL of its choice. With the spool, the URL carries an id only, the content comes from a file only a local process
  of this user can write, and the click can only reach an obor web route. It also removes the URL length and
  encoding unknowns (`desktop-integration.md:137`).
  The backend is used only when the installed app can do it: `Contents/Info.plist` declares the `obor` scheme (a
  text read, as `service.go:466-469` reads a plist) and the status file does not say `denied`. Otherwise `Show`
  returns the reason and the chain goes on, so an old app, no app and a denied permission all fall back, and
  serve.log says why once (`toast.go:41-48`).
- **Linux backend.** `Notify(app_name "obor", replaces_id, app_icon "obor", summary, body, actions, hints,
  expire_timeout -1)` on the session bus (spec v1.3 §9.1.2 [web]); hints `desktop-entry: "obor"` (Table 4 [web]).
  The `Notifier` keeps `ID → uint32` for the life of the process, for `replaces_id`. `actions` is
  `["default", "Open"]` only while `Listen` runs and `GetCapabilities` lists `actions`. `Listen` handles
  `ActionInvoked(id, "default")` by running `Open("http://127.0.0.1:6267/#" + page)`, passing a preceding
  `ActivationToken(id, token)` (§9.2.3 [web]) as `XDG_ACTIVATION_TOKEN` so a Wayland browser may raise, and forgets
  the id on `NotificationClosed`. serve is the long-lived process that listens (`cmd/obor/serve.go:123` wires
  `Notify`); a short-lived poster (`cmd/obor/restart.go:83`) posts without an action, and its click only dismisses.
- **Dependency.** `github.com/godbus/dbus/v5` (v5.2.4, 2026-10-13; its only requirement is `golang.org/x/sys`
  v0.27.0, and `go.mod` already has v0.48.0 indirect) [web]. It implements a published spec and its README names no
  C library, so it fits `AGENTS.md:25-27`; it is its own task and the owner's approval. Only `osnotify` imports it.
- **`Alert`** (`osnotify.go:45`) stays macOS-only: its one caller is the app's `--alert`
  (`cmd/obor/webopen.go:52-54`). It gets the `GOOS` check `Show` has.

### 1.3 Service manager (`internal/service`)

Keep `Service` and `Web`; add what callers need so nothing outside the package names a plist:

```go
func (s Service) Manager() string                // "launchd", "systemd", "": none on this platform
func (s Service) Supported() bool                // Manager() != ""
func (s Service) Installed() bool                // its unit file is there (today: os.Stat(svc.PlistPath()) in four callers)
func (s Service) File() string                   // the unit file, for a message only
func (s Service) PID(ctx) (pid int, loaded bool) // as today
// Install, Uninstall, Restart, Current: as today. The same set on Web.
func ServeLabels(home, goos string) ([]string, error) // the installed serve units (today ServePlists, service.go:697)
```

Inside, one unexported interface with two untagged implementations, `launchd.go` (today's code) and `systemd.go`:

```go
type backend interface {
    file(label string) string
    install(ctx context.Context, u unit, loaded bool) (string, error)
    remove(ctx context.Context, label string) error
    restart(ctx context.Context, label string) error
    state(ctx context.Context, label string) (pid int, loaded bool)
    root(label string) (string, error) // the WorkingDirectory the installed file names (owner check, service.go:494-513)
}
```

- Callers to change: `os.Stat(svc.PlistPath())` at `cmd/obor/kindswitch.go:182`, `cmd/obor/uninstall.go:136`,
  `cmd/obor/sleep.go:531`, `cmd/obor/setup.go:109,128`; `os.Getuid()` and `runtime.GOOS` at
  `cmd/obor/service.go:26,33` (the uid moves inside the launchd backend); "launchd" in messages
  (`cmd/obor/webopen.go:61`, `cmd/obor/kindswitch.go:186`, `cmd/obor/service.go:164,183`) becomes `Manager()`.
  `service.Elsewhere` (`service.go:23`) loses "(systemd --user later)".
- systemd backend: `~/.config/systemd/user/obor-serve-<name>.service` and `obor-web.service` (`$XDG_CONFIG_HOME`
  when set); `ExecStart=<kit>/bin/obor serve`, `WorkingDirectory=<root>`, `Restart=always` (serve's self-restart
  exits 0 and expects to be started again, `cmd/obor/service.go:239-246`), `Environment=PATH=…` plus the
  terminal's variables, `StandardOutput=append:<log>` and the same for stderr (so `RotateServeLog`'s
  copy-and-truncate holds, `service.go:111-148`), `WantedBy=default.target`. Calls through one `ExecSystemctl` var:
  `daemon-reload`, `enable --now`, `disable --now`, `restart`, `show -p MainPID -p LoadState --value`.
  `KillMode=process` matches launchd (serve ends its own gates' process groups on TERM); to be confirmed in the VM.
- **macOS-only, stays in the launchd backend:** the signed relay and `AssociatedBundleIdentifiers`
  (`service.go:25-39,274-290`), `systemPATH` staleness (`service.go:394`), the Login Items warning
  (`cmd/obor/service.go:79-88`). The fnm PATH rewrite (`service.go:169-215`) is shared by both backends.

### 1.4 Open a URL

`openURL` (`cmd/obor/webopen.go:138-143`) gets a `goos` switch: `/usr/bin/open` on darwin, `xdg-open` on linux,
else an error naming the URL to open by hand. `cmd/obor` wires it into `osnotify.Notifier.Open`. No package.

### 1.5 Build tags and what stays macOS-only

| Where | Tag | Why |
|---|---|---|
| launchd and systemd backends, the D-Bus backend, the osascript backend, `openURL` | none; `GOOS` value | all compile on every unix; tested on the Mac |
| `internal/sysproc` (when it is cut) | `//go:build unix` + `_windows.go` | `Setpgid` and `Kill` do not compile on Windows |
| A Linux-only integration test (real `dbus-daemon`, real `systemctl --user`) | file name `…_linux_integration_test.go` with `//go:build integration` | the Mac cannot run it; a skip is not allowed (`AGENTS.md:72`). `AGENTS.md` needs one sentence for it (lead-owned). |
| The disclaim trampolines, if that work is done (`macos-responsibility.md:94-99`) | `_darwin_*.s` | a libSystem symbol |

Stays macOS-only, behind what already guards it: `macos/` and `scripts/sign`; `obor from` as launchd's entry
(`cmd/obor/from.go:10-30`); osascript and `Alert`; the quarantine check (`internal/agents/plugin/calls.go:396`);
`/Applications/Tailscale.app` (`internal/web/web.go:1132-1139`); the `Rex.app` hint (`internal/rex/client.go:90`);
`lsregister` and `~/Applications/obor.app` in `install.sh:105-162`; hc, herdr-app and Rex as terminals until their
Linux state is known (§5).

## 2. Order

Each row is one worker task. "Test change" is what the spec names (`AGENTS.md:89-90`).

| # | Task | Packages | Test change | Needs |
|---|---|---|---|---|
| P-1 | **Gate: Linux compiles.** `GO_GATE` (`Makefile:126-128`) adds `GOOS=linux` build for amd64 and arm64 (to a temp dir) and `GOOS=linux go vet -tags integration ./...`, each with a `FAIL linux …` line. Add `WINDOWS_PKGS` (the 12 that vet today) with `GOOS=windows go vet`. | `Makefile`, `tests/release` (the Makefile's test) | 1 changed | none |
| P-2 | **`osnotify.Note` and the chain.** The type, `Show` over backends, `port.Toast`'s new signature, `Options.Notify`, `testkit/terminal.go:30,228-232`; the four call sites pass `ID`, `Group`, `Page`; route builders move to the shared leaf. What shows is unchanged (herdr's or osascript). | `internal/osnotify`, `internal/app` (+ `port`, `wire`), `internal/web` (the move), wiring in `cmd/obor/terminal.go:48,57,73` | chain order as one table (rule level); one row per call site for its page; `feed.go`'s route rows move with the functions | none |
| P-3 | **`obor web open [--alert] [<page>]`.** A page is accepted only when it is one of the routes; URL `http://<DefaultListen>/#<page>`; `openURL` by `goos`; where there is no service manager it opens when obor web answers, else says to run `obor web`. | `cmd/obor` | rows for a page, a refused page, linux's opener | P-2 (routes) |
| O-1 | **Owner probe** (not a worker task; `desktop-integration.md:65-67`, extended). A scratch app with its own bundle id, signed by the owner: (1) no extra entitlement; (2) prompt and Settings row; (3) a click after the app quit relaunches it and reaches the delegate; (4) same-identifier replacement of a delivered note; (5) `open -g -a <app> obor://x` reaches the app both running and not; (6) the app can tell three launches apart: a click on its icon, a URL, a notification click. | none | none | owner |
| P-4 | **macOS backend in Go.** The spool file, `open -g -a`, the capability and status reads, the fallbacks. Off until an app with the scheme is installed. | `internal/osnotify` | backend rows on a fake `open` and a temp home | P-2; O-1's answers (5) |
| P-5 | **The app posts.** `macos/main.m` in place of `main.c` (AppKit, UserNotifications, no storyboard; icon click with no URL does what `main.c:23-38` does), `Info.plist` gets `CFBundleURLTypes` and a version bump, `scripts/sign:161` builds it. Then the owner runs `sh scripts/sign app --force`; `make release` refuses the tree until then (BACKLOG, T-2150), so this merges right before a signing session. | `macos/`, `scripts/sign`, `tests/release` | the sign test's build line; no Go behaviour | O-1 (1-4, 6), P-4 |
| P-6 | **Dependency: godbus.** `go.mod`, `make deps`; the report shows `go build` for darwin, linux and windows with one file importing it, and `make check`. | `go.mod` | none | owner's approval |
| P-7 | **Linux VM harness.** `scripts/linux-vm` + `make check-linux`: a Lima VM (Ubuntu LTS, `vz`, arm64) with Go at the repo's toolchain version, git, jq, bash, procps, `dbus-user-session`; the tree copied in (not mounted: unix sockets and flock on a shared mount are not the thing under test), the module cache mounted read-only; it runs `make check` and prints its summary line. Nightly `also_run`, non-gating, `WARN` when no VM tool is installed. | `scripts/`, `Makefile`, `.obor/config.json` (lead) | none | owner installs Lima |
| P-8 | **First Linux run: triage.** Run P-7; one report with each failing test and its cause; fixes for test-only assumptions in the same task when they stay in one or two packages, else one follow-up task per package. Expected suspects: `ps -o stat=,command=` on procps-ng (`background.go:40`), `/proc/<pid>/fd` and `/proc/<pid>/cwd` paths never run (`launch/session.go:229-240`, `checks/gitlock.go:110-113`), `lsof` absent, `/Users/Shared` (`agents/probe.go:21`). | as found | as found | P-7 |
| P-9 | **Linux backend: D-Bus.** `Bus`, `Listen`, replace ids, the capability read; serve starts `Listen`. | `internal/osnotify`, `cmd/obor/serve.go` (one line) | unit rows on a fake bus (runs on the Mac); one `_linux_integration_test.go` that owns `org.freedesktop.Notifications` on a private `dbus-daemon`, receives `Notify` and emits `ActionInvoked` | P-2, P-3, P-6, P-7 |
| P-10 | **Service API without plists.** §1.3's methods, the seven callers, messages by `Manager()`. No behaviour change on macOS. | `internal/service`, `cmd/obor` | caller rows keep passing; `PlistPath` rows become `Installed`/`File` rows | none (can run beside P-2..P-9) |
| P-11 | **systemd --user backend.** `systemd.go`, both units, `ExecSystemctl`. | `internal/service` | unit text and call order as tables on a stub (Mac); one Linux integration test: install, PID, restart, uninstall of a unit that runs `sleep` | P-10, P-7 |
| P-12 | **Linux install and launcher.** `install.sh` gets a linux branch beside darwin's (`install.sh:105,213`): `~/.local/share/applications/obor.desktop` (`Exec=<shim> web open`) and an icon from `web/src/icon-512.png`, so a note carries obor's name and icon (`desktop-entry`) and a click on the launcher opens obor web as the app does on macOS (`decisions.md:20`). README's Linux steps; `README.md:14` updated. | `install.sh`, `tests/release` (install test), README | install rows for linux | P-3, P-11 |
| P-13 | **Terminals and agents on Linux: a probe, in the VM.** herdr's Linux binary against the terminal contract rows (`internal/testkit/terminal.go`) and one live project: socket path (`internal/herdr/socket.go:155-164` assumes `~/.config/herdr/herdr.sock`), protocol, `notification.show`, process info. `make conformance TIER=live TURN=1 KIND=<kind>` for each agent CLI the owner logs in there. Output: a research file and follow-up tasks. | none (research) | none | P-7, P-11; owner logins |
| P-14 | **`internal/sysproc`, part 1.** The leaf (`Group`, `Alive`, `Detach`, the group kill) with `_windows.go` stubs that return "not supported on Windows"; `internal/project`'s `Group` and `PIDAlive` become calls to it. | `internal/sysproc`, `internal/project` | `Group`'s rows move to the leaf | none |
| P-15 | **`internal/sysproc`, part 2.** The five copies in `internal/agents` and `kinds/{agy,codex,pi}` use it; `WINDOWS_PKGS` grows by what now vets. | `internal/agents`, `kinds/*/kind` | the copies' rows deleted, one wiring row each | P-14 |

Order of work: P-1; then P-2, P-3 and O-1 (the owner's, in parallel); P-4, P-5 (macOS notifications done); P-6, P-7,
P-8, P-9 (Linux notifications done); P-10, P-11, P-12 (a Linux obor that survives its pane); P-13; P-14, P-15.
P-10 has no dependency and can fill an idle lane at any point.

Nothing is planned for IPC and paths on Linux because nothing there differs (`platform-inventory.md:186-187`:
"Low"); what the first run finds is P-8's.

## 3. Verifying a Linux port from this Mac

| Tier | Runs | Where | Catches | Does not catch |
|---|---|---|---|---|
| Gate (P-1) | every merge, `check-compile` (`Makefile:203-206`) | this Mac | a Linux build or vet break in code or tests, both architectures built | behaviour |
| Lane tests | every task | this Mac | the Linux backends' decisions, because they are untagged and take `GOOS` and an exec seam: unit text, call order, chain order, the D-Bus call's arguments | the real `systemctl`, bus and `xdg-open` |
| VM suite (P-7) | nightly, non-gating until it has been green for a week, then a release gate | Lima VM on this Mac | the whole suite on Linux arm64: real git, unix sockets, flock, `ps`, `/proc`, plus the Linux-only integration tests (private `dbus-daemon`, `systemctl --user`) | amd64 at run time; a desktop; real terminals and agents |
| Release smoke | per release, by hand (`docs/smoke.md` gets a Linux section) | the VM with a desktop, or any Linux machine | GNOME and KDE show, replace and click a note; `xdg-open` from a systemd unit; herdr; one agent turn per kind | whatever the smoke does not list |

Which tests run where:
- **Mac only:** `internal/service`'s launchd rows on the stub, osascript rows, `tests/release` signing rows.
- **Both:** everything untagged, which stays nearly all of the suite.
- **Linux only:** files named `_linux_integration_test.go`. Keep them few: one per real facility (bus, systemd).

Why a VM and not a container: the second deliverable is `systemd --user`, which needs a user session with systemd
as init; a container has none without privileged setup. One VM covers the container's job too. Lima is my pick
because it is a CLI, runs Apple's virtualization natively on arm64 and needs no daemon or licence; that it runs on
macOS 27 is **[unverified]** (not installed here). A hosted Linux runner (the repo's GitHub remote) would also give
amd64 and Windows machines, but it puts the gate outside this Mac and needs the repo's CI set up; I flag it as the
alternative, not the recommendation.

What the gate should add, in full: the two Linux build lines and the Linux vet (P-1); `GOOS=windows go vet
$(WINDOWS_PKGS)` (P-1); nothing else. `make check-linux` is the nightly's, like `check-race`. `deadcode` needs no
change because no backend is tagged out of its view.

## 4. The Windows backlog document

- **Path:** `docs/plan/windows-backlog.md` (plans live in `docs/plan/`, `decisions.md:4`; `BACKLOG.md` is the
  lead's handoff file and already long).
- **Rule, as its first lines:** a task that leaves Windows work out adds a row in the same diff; its spec names the
  row; a reviewer treats a missing row as a finding. A row is deleted when its work merges.
- **Shape:** one table per stage of a port, in the order a port would take them, so the document is also the plan:
  0 compile, 1 processes, 2 IPC, 3 paths, 4 shells and the guard, 5 shim and install, 6 service, 7 notifications
  and desktop, 8 terminals, 9 agent CLIs. Columns:

| Id | What is missing on Windows | Where (file:line) | Lands behind | Left out by | Blocks |
|---|---|---|---|---|---|

- **First entries** (the rest are seeded from the inventory's Windows column, one row per row there that is not
  "feature off"):

| Id | What | Where | Lands behind | Left out by |
|---|---|---|---|---|
| W-01 | `cmd/obor` does not compile: 12 files call POSIX process functions | list in P-14's spec | `internal/sysproc` and per-file `_unix`/`_windows` pairs | this plan |
| W-02 | Process groups and their kill as Job Objects | `internal/project/project.go:205-219` | `sysproc.Group` (`_windows.go` is a stub after P-14) | P-14 |
| W-03 | File lock: `LockFileEx`, no unlink while held | `internal/project/lock.go:40-68,141-157` | `lock_{unix,windows}.go` | this plan |
| W-04 | Self-restart without `execve` | `internal/selfexec/selfexec.go:147-150`, `cmd/obor/service.go:249-262` | `selfexec/exec_{unix,windows}.go` | this plan |
| W-05 | Serve, inbox and kind sockets: transport and error classes | `cmd/obor/serve.go:73-77`, `internal/app/wire/client.go:54-63`, `internal/inbox/inbox.go:75-103`, `opencode/obor.js:382-390`, `pi/obor.js:314-318` | an IPC transport package | this plan |
| W-06 | Home directory from `USERPROFILE`; `/` as separator and root | `platform-inventory.md` rows 6.1-6.4 | the owning packages (`project`, `config`, `guard`) | this plan |
| W-07 | Service manager backend (Task Scheduler or none) | `internal/service` | `backend` (§1.3) | P-11 |
| W-08 | Notifications: toast needs an AUMID shortcut made by an installer; click needs a COM activator | `internal/osnotify` | `Notifier` chain (Windows: the terminal's own only) | P-2 |
| W-09 | `openURL` for Windows | `cmd/obor/webopen.go:138` | the `goos` switch | P-3 |
| W-10 | The `bin/obor` bash shim, `install.sh`, git hooks in bash | `bin/obor`, `install.sh`, `githooks/_hook` | to be designed | this plan |
| W-11 | The guard parses POSIX shell only | `internal/guard/shell.go` | to be designed (or Git Bash only) | this plan |
| W-12 | herdr on Windows: a build exists (`herdr-windows-x86_64.zip`, "Windows beta"); its socket transport and process info are unknown | `internal/herdr/socket.go:155-164`, `internal/app/port/terminal.go:579-587` | `port.Terminal`; `AtShell` as an adapter field | P-13 |
| W-13 | A launcher and icon (Start menu shortcut) | `install.sh` | with W-08 and W-10 | P-12 |

## 5. Risks and what I could not verify

| # | Risk or unknown | Effect | Closes it |
|---|---|---|---|
| 1 | No Linux run of any test has happened; only build and vet [run]. Linux binaries have shipped untested (`Makefile:44`, `README.md:14`). | P-8's size is unknown. | P-7, P-8 |
| 2 | No VM or container tool on this Mac; Lima on macOS 27 [unverified]. | P-7 waits on an owner install; if Lima fails, another VM tool, same script. | owner |
| 3 | The macOS app: entitlement, click after quit, replacement of a delivered note, `open -g -a` with a URL, telling the three launches apart. All from documentation or memory (`desktop-integration.md:27-29,46,49`). | P-5's design; worst case the app stays running after its first note. | O-1 before P-5 |
| 4 | The app changes from a C stub that execs and exits (`macos/main.c:40-44`) to an AppKit program with a run loop. A bug there breaks "a click opens obor web", which works today. | A regression in a shipped feature. | P-5's review; the owner's click test after signing |
| 5 | With the app first, a herdr user no longer gets herdr's own toast (`internal/herdr/panes.go:115`). The decision asks for the app's (`decisions.md:14`), so I treat it as wanted; it is a trial default to name. | One visible change on the owner's setup. | owner |
| 6 | The first note makes macOS ask "obor would like to send you notifications"; denied means osascript again. | One prompt per machine. | README line |
| 7 | godbus compiling on darwin and windows: per-OS files exist, no statement found [web, unverified]. If it does not, the D-Bus backend alone gets `_linux.go`, and its unit rows run only in the VM. | Weakens recommendation 2 for one file. | P-6 |
| 8 | Notification servers differ (GNOME Shell, KDE, dunst, mako): actions, replacement, `desktop-entry`. | A click may do nothing on some desktops; the page is still reachable. | release smoke |
| 9 | systemd user units: `PATH` and the terminal's variables come from the installer's shell as on macOS; `DISPLAY`/`WAYLAND_DISPLAY` reach a user unit only when the session imports them, so `xdg-open` from serve may fail on a bare window manager. `KillMode`, `StandardOutput=append:` (systemd 240 or later) and behaviour without a login session (no linger, as launchd's gui domain) are from memory. | P-11's details. | P-11's VM test |
| 10 | herdr on Linux: assets exist [web]; socket path, protocol parity and toasts not read. hc and Rex on Linux: unknown (here both live inside macOS app bundles). | P-13 may open a terminal task after all. | P-13 |
| 11 | Agent CLIs on Linux: the kinds read fixed paths under `HOME` and one reads open files through `/proc` (`launch/session.go:229`); none of it has run there. agy's Linux state is unknown to me. | P-13's follow-ups. | P-13 |
| 12 | The VM is arm64; amd64 is checked by build only. | A pure-Go binary rarely differs; accepted. | a hosted runner, if ever |
| 13 | A project name as a systemd unit name: I did not check which characters a config name allows. | P-11 escapes or refuses. | P-11 |
| 14 | A login shell that is not POSIX (fish) in a Linux pane breaks `EnvLine` (`internal/project/shell.go:14-108`), as it would on macOS. | A Linux user is likelier to have one. | flagged only |

Not verified at all: Windows beyond compile counts; the inventory's line numbers outside the files I cite here.

## Flags (not part of the plan)

- `view.Serve.Launchd` and `view.Web.Launchd` (`cmd/obor/status.go:79,140-146`) carry a backend's name in a
  status contract. P-10 leaves them; renaming them is a `docs/design.md` change for the lead.
- `docs/module-map.md:68-70,419-422` describe `osnotify` and `service` as macOS-only; P-2 and P-11 update them.
- The inventory lists per-call `osnotify` use in `hc` and `rex` (`platform-inventory.md:34`); in the code the one
  caller is `port.Toast` (`internal/app/port/terminal.go:616`). Its counts are a guide, not a checklist.

## Sync

After reading `docs/research/platform-plan-astra.md` (2026-12-13). Its line references are cited as `astra:<line>`.

### Where we agree

- Notifications first, one path for every terminal, a typed destination, one opener, serve owns the Linux bus
  connection, godbus as its own owner-approved task, the app in Objective-C built by `scripts/sign`.
- `internal/service` keeps its place and hides plists, uid and commands; `systemd --user` units with
  `Restart=always`, `WantedBy=default.target`, append logs.
- No `internal/platform`; no shell dialect, no new terminal adapter, no tray or GUI now.
- The gate adds Linux build and vet for both architectures; the suite runs in a Linux guest nightly; a desktop
  login is checked by hand; the ledger is `docs/plan/windows-backlog.md`.
- The same measurements: Linux builds and vets, Windows stops at `internal/agents/efforts.go:87,118`.

### What I take from astra

| From astra | Change in my plan |
|---|---|
| A typed `Target{Kind, Project, ID}` built at the rule (astra:67-80) | `Note.Page string` becomes `Note.Target`. `web open` builds the route with `internal/web/feed.go:132-147`, so my move of the route builders to a shared leaf (P-2) is dropped. |
| The chain is composed in `cmd/obor`; `port.Toast` returns the adapter's own notifier or `NotShown` (astra:159-168,182-185) | Replaces my "`port.Toast` composes it" (§1.2). `osnotify` stays ignorant of terminals. |
| A random one-use nonce, a 0700 directory, an exclusive 0600 file, expiry, no link following, stale files reaped (astra:124-133) | Replaces my `<id>` taken from the note in §1.2. The note's own key travels inside the file. |
| A failed manager query is its own state, never "absent" (astra:196-199; `internal/service/service.go:638-651`) | Added to P-10: installed, loaded, pid, and "could not ask", which blocks every mutation. |
| The import boundary: a kind may import only the bridge (astra:45-50; `internal/checks/treescan/boundary_test.go:25-48`) | My P-15 was wrong as written. `sysproc` is registered in treescan with one exception, `internal/agents → internal/sysproc`, and the kinds reach it through the agents runner. |
| Status keeps the `launchd` JSON field and adds neutral ones (astra:211-215) | Settles my flag on `view.Serve.Launchd`. |
| A serve-started terminal core can die with serve's control group (astra:263-268) | Added to the terminal probe's questions. |

### The seven points

**(1) Build tags between darwin and linux.** Tag by what a file needs to compile or link, not by which platform
uses it.
- Untagged, chosen by a `GOOS` value: everything that only starts a program or writes a file. That is launchd
  (`launchctl`), systemd (`systemctl`), `open`, `xdg-open`, osascript, the spool file, unit and plist text.
  These compile everywhere, and on this Mac the lane tests and deadcode then cover the Linux code.
- Tagged: a file that imports an OS-only package or calls an OS-only syscall. That is the godbus adapter
  (`dbus_linux.go` beside a `dbus_other.go` that reports "no session bus"), which I concede to astra: it keeps
  godbus out of the macOS binary and removes my risk 7. And `sysproc`, with `//go:build unix` written out, since
  a `_unix.go` name selects nothing (astra:26).
- The D-Bus rules (key to id, signal checks, the capability read) stay untagged on a small bus interface and
  are reached through the constructor both tagged files define, so they are tested on the Mac and not dead.

Astra's own rule that parsers, renderers and injected runners stay host-independent (astra:29-30) leaves little
between us: only whether the forty lines around `exec.Command("systemctl", …)` carry a tag. They should not.

**(2) How many seams now.** Still two and a function. Of astra's shared Unix work:

| Astra's item | Buys for Linux now | Verdict |
|---|---|---|
| `internal/ipc` extraction, five tasks (astra:269-276) | Nothing: `AF_UNIX` is the same and 107 bytes is handled. It moves serve's socket code with no second implementation to shape the interface. | Windows backlog |
| config and guard paths (astra:277-282) | Nothing: `/` is right on Linux. | Windows backlog |
| Home and files, SQLite URIs (astra:283-289) | Nothing for the port. A path with `%`, `?` or `#` breaking a SQLite URI is a bug on macOS too; if it reproduces it is its own bug task. | Windows backlog; bug flagged |
| `sysproc` (astra:290-295) | One owner for six copies; the Windows compile ratchet. | Keep, last, two tasks |
| Process observation: procps, procfs (astra:296-300) | Yes, this is real Linux risk. | Keep, but driven by what the first guest run fails on (my P-8), not rewritten up front |
| `sha256sum` fallback (astra:301-304) | Only when release tooling runs in the guest. | One small late task |
| Explicit service state, hc core lifetime | Yes. | Taken, see above |
| Detached failure handoff through serve (astra:170-181) | One rare note gains a click on Linux, for two tasks and a new wire request. | Deferred: that note is text-only on Linux for now |

**(3) The macOS hand-off.** The two plans already agree on the hand-off itself: astra's sender also passes an
id-only URL and a private file (astra:127-133), for the reason I gave. So: **spool file plus
`obor://notify?v=1&id=<nonce>`**, with astra's hardening. The open point is the click's argument. I take astra's
typed target and drop its base64url JSON (astra:82-86): the app passes three plain arguments,
`web open --alert --target <kind> <project> <id>`. Both ends are obor's, `execv` arguments need no encoding, and a
closed kind set (`t`, `a`, `p`) with the two strings escaped by `web`'s route builders is the whole validation. No
decoder, no version field.

**(4) Herdr's precedence and `web open` on Linux.** Both were in my order, and astra's wiring is the better
form. Precedence: the desktop backend is tried first for every terminal and the terminal's own notifier is the
one fallback (merged task 4). `web open`: opening is separated from supervision, so on a host with no manager
it opens when obor web answers and otherwise names the command (merged task 3; my P-3 said the same in one
line).

**(5) The Linux terminal.** herdr first. It is the default terminal (`cmd/obor/terminal.go:211-216`) and a Linux
binary is known to exist (v0.9.5 assets, fetched today). For hc nobody has shown a Linux build: on this Mac it
lives inside a macOS bundle path, and astra says itself that an XDG socket path proves no binary ships
(astra:254-255). One probe task tries herdr, then hc if a Linux build is found; the first to pass the terminal
contract is the terminal the Linux docs name.

**(6) The test tier with Apple's `container` 1.7.1.** It replaces Lima in my plan. Read here from its help only;
`container system status` says the service is not started, and I did not start it.
- **Suite tier: a plain `container run`.** Each container is its own small VM, so the kernel is real Linux:
  unix sockets, flock, `/proc`, process groups, real git. Image: Debian-based Go at the repo's toolchain version
  plus git, jq, make, procps, dbus. The commit is copied in (`container cp`), not mounted; a non-root user; a
  private HOME; the module cache mounted read-only. `make check` runs inside. A private `dbus-daemon` for the
  D-Bus integration test needs no systemd, so it runs here too. `--arch amd64 --rosetta` may give an amd64 run
  (unverified), which would close my risk 12.
- **systemd tier: try a Container Machine, then decide.** The harness task answers three things first: does a
  machine made from an image with systemd installed boot it as PID 1; does `systemctl --user` answer for the
  machine's user; does a unit survive `container machine stop` and start. If yes, `internal/service`'s Linux
  integration test and astra's `systemd-analyze --user verify` (astra:232) run there. **Set `home-mount=none`**:
  the default mounts the host home read-write into the machine (`container machine create --help`), which would
  hand the tests the owner's `~/.obor` and terminal sockets.
- **What still needs a booted VM or a real machine:** a graphical login. That is GNOME Shell and KDE showing,
  replacing and reporting a click; `xdg-open` reaching a browser from a user unit (display variables in the
  manager's environment); units starting at login. And the systemd tier too, if Container Machines do not boot
  systemd. That VM is a per-release hand check, not a nightly.

**(7) One merged order.** One worker each; O is the owner's.

| # | Task | Packages |
|---|---|---|
| 1 | Gate: Linux build and vet, both architectures, `FAIL linux/<arch> …`; `WINDOWS_PKGS` vet list | `Makefile`, `tests/release` |
| 2 | `Note`, `Target`, the key; the four rules build them; today's callback adapted | `internal/osnotify`, `internal/app` |
| 3 | `web open [--alert] [--target <kind> <project> <id>]`; opener by `GOOS`; open without a manager when web answers | `cmd/obor`, `internal/help` |
| 4 | The chain in `cmd/obor`: desktop first for every terminal, the terminal's own as the one fallback, osascript last on macOS; `port.Toast` loses its OS fallback; the log names the real backend | `cmd/obor`, `internal/app/port` |
| O | Owner probe of a scratch signed app: the six questions of my O-1 plus a re-sign keeping its Settings row | none |
| 5 | Darwin sender: nonce file, `open -g -a`, the app's capability and status read, osascript only when the app cannot take it | `internal/osnotify` |
| 6 | The app: `main.m`, URL scheme, delegate, the three launches, the click's relay | `macos/` |
| 7 | App packaging: the build line, fixtures, version assertions; then the owner signs | `scripts/sign`, `tests/release` |
| 8 | Dependency: godbus, pinned | `go.mod` |
| 9 | Guest harness on `container`: image, copy-in, `make check-linux`, nightly line; the three machine questions of (6) | `scripts/`, `Makefile` |
| 10 | First Linux run: the failures and their causes; fixes that stay in one or two packages, else follow-ups (procps output, procfs paths, `lsof` absent) | as found |
| 11 | Linux sender: the bus rules untagged, the godbus adapter in `dbus_linux.go`, serve starts the listener and closes it before exec | `internal/osnotify`, `cmd/obor` |
| 12 | Service: the state with "could not ask", the backend interface, launchd behind it | `internal/service` |
| 13 | Status and view: backend, state and pid as neutral fields; `launchd` field kept | `cmd/obor`, `internal/view` |
| 14 | The other callers: install, init, start, stop, uninstall, kind switch, the followers | `cmd/obor`, `internal/setup` |
| 15 | systemd: unit text and the `show` state table, on captured output | `internal/service` |
| 16 | systemd: the driver and activation, serialized web changes, the Linux integration test | `internal/service`, `cmd/obor` |
| 17 | Linux install: the launcher entry and icon, README's Linux steps | `install.sh`, `tests/release` |
| 18 | Terminal and agent probe in the guest: herdr, then hc; core lifetime under a unit; live conformance per kind the owner logs in | research file |
| 19 | `sysproc`: the leaf, the treescan row and exception, `project` and `agents` moved | `internal/sysproc`, `internal/project`, `internal/agents` |
| 20 | The kinds' copies through the agents runner; `WINDOWS_PKGS` grows | `kinds/{agy,codex,pi}/kind` |
| 21 | `sha256sum` where `shasum` is absent | `scripts/`, `tests/release` |

First acceptance is astra's (astra:187-192), run after 7 on macOS and after 11 on Linux. Task 12 has no
dependency and can fill an idle lane from the start.

### Where we still differ

- **Tags on exec-only backends** (point 1): astra tags `launchd_darwin.go` and `systemd_linux.go`; I leave them
  untagged so the Mac tests them.
- **Shared Unix refactors now** (point 2): astra does ipc, paths and home as shared work; I put them in the
  ledger, because none changes Linux behaviour and each moves working code without its second implementation.
- **The target's encoding** (point 3): plain arguments against base64url JSON.
- **Terminal order** (point 5): herdr before hc.
- **The scheduled-failure handoff**: astra builds it in the first deliverable; I defer it.
