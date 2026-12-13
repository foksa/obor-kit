# Obor on Linux, with Windows in view

## Recommendation

Ship one owner notification path across **all terminals**, with a typed destination and one way to open it.
Let the signed app own macOS delivery and let each running serve own its Linux session-bus connection.
Next bring up one complete Linux project under `systemd --user` with a proven terminal. Try headless hc
first. Keep the working Unix socket, lock, shell and exec semantics while isolating their OS calls.
Keep `CGO_ENABLED=0` throughout. Defer the tray, GUI shell and native Windows implementations.

Two changes determine whether this works. Herdr takes precedence over the OS today, so changing
`osnotify` alone misses the default terminal. And `web open` refuses Linux even when the right page is
already running. Fix both in the first deliverable (`internal/app/port/terminal.go:609-621`,
`cmd/obor/terminal.go:42-74`, `cmd/obor/webopen.go:59-88`).

The owner sets the order, shared work and Windows ledger. Opening the relevant page is a trial default
(`docs/decisions.md:12-24`). Apply portable changes to Darwin and Linux together and cover Windows
where the same code works. Record each Windows exception when it is made. Keep the Linux support
claim on hold until runtime evidence exists (`docs/decisions.md:331`, `README.md:12-15`).
Have the lead reconcile both advisors and take contract changes through `QUESTIONS.md`
(`AGENTS.md:3-8`). The additional choices below are recommendations.

## Boundaries

Use plain functions and small values. Select actual OS operations in `*_darwin.go`, `*_linux.go` and
eventually `*_windows.go`. **`_unix.go` alone selects nothing.** Put an explicit `//go:build unix`
on shared Unix implementations, or `//go:build darwin || linux` where those are the only supported
ABIs. Give optional capabilities an explicit unsupported implementation on other targets. Never
fake successful locking, containment or process control. Keep rules, encoders, parsers, injected
runners and their table tests host-independent. See [Go build constraints](https://pkg.go.dev/cmd/go#hdr-Build_constraints).

These numbers refer to the eight proposals in `docs/research/platform-inventory.md:152-163`.

| # | Decision and interface | Boundary to preserve |
|---|---|---|
| 1 | Narrow `internal/sysproc` to child ownership. `Group(cmd, grace) cleanup`, `Detach(cmd) error`, `Alive(pid) bool`, `CallerGroup() (int,error)`, `SignalGroup(id, softOrHard) error`. Keep group IDs positive outside the Unix file. | The caller owns deadlines, WaitDelay and proof before **each** escalation. Preserve immediate kill for probes and grace for commands. Keep `background.ReadProcs(ctx)`, `launch.openFiles`, `checks.processCwd`, CLI stop signals, broken pipes and `Disk.Free` with their consumers. These have different failure policies (`internal/project/project.go:202-219`, `internal/agents/efforts.go:71-94`, `internal/launch/stop.go:596-630`, `cmd/obor/serve.go:304-312`). |
| 2 | Keep `project.Lock` with `Try`, `Wait`, `Holder`, `Held`, `Unlock`. Tag the acquire, probe and release primitives together. | Preserve nonblocking contention, inode recheck, unlink while held and a read-only probe on Unix. File existence alone proves nothing (`internal/project/lock.go:39-68,142-174,188-200`). |
| 3 | Keep a small base `internal/ipc` for obor-owned endpoints. `Check(addr) error`, `Listen(addr) (net.Listener,error)`, `Dial(ctx,addr) (net.Conn,error)`, `Probe(ctx,addr) error`, cleanup and absent, permission, lost-reply classifiers. | `wire` owns retries and deadlines. `inbox` owns framing, half-close and whether a write began. Keep external terminal sockets and their fingerprints in the adapters (`internal/app/wire/client.go:54-86,288-305`, `internal/inbox/inbox.go:73-103`, `docs/research/platform-inventory.md:85-86`). |
| 4 | Keep `internal/service`. Share a job spec built from Service or Web. Manager exposes `Backend()`, `Available(ctx)`, `Inspect(ctx,job) (State,error)`, `Install`, `Restart`, `Uninstall`, `ListServe(ctx)`. Mutations take context and job and return a line and error. | State gives installed path, current definition, managed/active state, PID and ownership. Keep `UninstallLast` and ensure-web policy above the manager. Hide UID, label syntax, file rendering and commands. An unknown owner or failed query blocks mutations (`internal/service/service.go:490-535,627-651,696-716`). |
| 5 | Drop the umbrella platform package. Keep `osnotify` for notices and `Alert`, the injected `webOpener.open(ctx,url)` for browser launch, project helpers for home, executable lookup and links. | Compose them in `cmd/obor`. No service import into a base package. Reuse `project.LookPath`, `agents.UnderDir` where strict descent suffices, and the store's URI escaping (`internal/project/files.go:169-180`, `internal/agents/sessionlist.go:121-146`, `internal/store/store.go:133-142`). |
| 6 | Defer a shell Dialect interface. Keep `ShellQuote`, `EnvLine`, `RunEnvLine` and `run.Execute` together as a POSIX pane and Bash command contract. | An OS does not identify the pane shell. A second dialect must include the guard and hook runners before it can be enabled (`internal/project/shell.go:14-48`, `internal/run/run.go:240-255`, `internal/guard/guard.go:671-677`). |
| 7 | Keep `selfexec.Candidate`, `Watch.Next`, and a tagged `Exec(kit,args) error`. Share the managed-exit decision between serve and web. | A proven supervised process drains and exits 0. A manual Unix process execs the shim with the same PID and listen address. A Windows handoff will need explicit resource release (`internal/selfexec/selfexec.go:25-44,92-100,142-150`, `docs/design.md:786-818`). |
| 8 | Keep `port.Terminal`, descriptors and the sole builder. Keep `ProcessInfo.AtShell()` and `Foreground()`. Extend with explicit known/unknown foreground evidence when a non-POSIX adapter needs it. | A Boolean alone cannot prove which group to stop. Keep pane identity, members and revalidation. No speculative mux or common terminal transport (`internal/app/port/terminal.go:575-606`, `cmd/obor/terminal.go:28-75`, `internal/launch/stop.go:645-668`). |

**Import constraint.** A leaf alone does not make `sysproc` usable by kinds. The bridge can import only
`internal/agents` and kinds can reach the bridge and their own tree. Register new base packages in
`docs/module-map.md` and `internal/checks/treescan/boundary_test.go:25-48,91-125` together. Grant only
`internal/agents → internal/sysproc` as a specific exception, expose group setup through the existing
agents runner family, and keep kinds out of project and other base packages. Require a standard-library-only
sysproc. Run the boundary test on Linux too, where the import graph differs.

**Darwin only.** Keep launchctl, plist XML, GUI PATH handling, Login Items association, the signed
`from` relay's deployment, app registration, AppKit, UserNotifications, osascript including `--alert`,
Gatekeeper xattrs, bundle lookup hints and Apple signing/notarization there. Keep the CLI's PATH search
portable. The app's identity and child-process TCC attribution are separate. Do not add a private
disclaim trampoline to this work (`internal/service/service.go:268-289,394-416`, `install.sh:127-161`,
`internal/agents/plugin/calls.go:396`, `docs/research/macos-responsibility.md:25-32,112-119`).

## Delivery order

Each numbered item is one worker's scope unless it explicitly lists separate assignments. Update the
relevant existing tests in the same task. The lead starts the Windows ledger alongside the first task.
Put the cross-build check described below in place with the first OS split.

### 1. Notifications and clicks

1. **Message and destination — `internal/osnotify`, `internal/app`.** Define
   `Notice{Title, Body, Key, Target}`, `Target{Kind, Project, ID}` and
   `Post(ctx, Notice) (Delivery,error)` with backend and outcome. Use an injected function in app
   options. Adapt the current callback during migration. Construct the destination at the rule while
   it still has the facts. Carry the stop alarm's selected agent out of the loop. Use the project and
   rule subject for the replacement key, keeping distinct waits distinct. Table-test destinations,
   including project pseudo-tasks. Keep keys for delivery separate from replay and reminder keys.

   | Source | Page at the existing root | Evidence |
   |---|---|---|
   | Needs-you for a task | `#/t/<project>/<task>` | `internal/app/needs.go:118-135` |
   | Blocked agent, stopped role alarm, failed scheduled restart or stop | `#/a/<project>/<agent>` | `internal/app/blocked.go:69-83`, `internal/app/stopwake.go:284-302`, `internal/launch/self.go:186-207` |
   | Project fact including nightly, idle ping, owner wait | `#/p/<project>` | `internal/app/project.go:320-326`, `internal/app/idle.go:319-325,436-448` |
   | Ordinary app click or plain `web open` | `/`, including the start page | `docs/decisions.md:20-24`, `macos/main.c:21-44` |

2. **One opener — `cmd/obor`, `internal/help`.** Extend `web open [--alert]` with optional
   `--target <encoded-target>`. Use one versioned, size-bounded encoding of the three fields, e.g.
   base64url JSON. Decode strictly, reject unknown kinds, missing required values, extra IDs, controls
   and path separators. An invalid target fails closed. Encode each fragment segment according to
   `web/src/lib/route.ts:26-41,45-58`. Accept no caller-supplied URL, port, file, command or API route.
   Keep `web.DefaultListen` and the bounded, nonredirecting `/api/v1/meta` check. Test Unicode, spaces,
   percent signs, malformed targets, wrong listener and timeouts with the injected opener
   (`cmd/obor/webopen.go:24-55,91-142`). No UI change.

3. **Browser launch — `cmd/obor`, `internal/osnotify`.** Separate opening from supervision.
   For a managed host ensure web only if down, leave running web intact, wait, then open.
   For manual Linux probe an already running default `obor web` and open it. If absent give the
   command to start it. This makes clicks testable before systemd. Do not start an unmanaged
   background server. Use Darwin `/usr/bin/open` or Linux [xdg-open](https://portland.freedesktop.org/doc/xdg-open.html)
   with an argv, bounded context and a clear failure for missing desktop or opener. Keep failed
   clicks visible in the serve log or app alert. Off Darwin an alert reports unavailable and stderr
   still works. Test both startup policies with fakes (`cmd/obor/service.go:48-75`,
   `internal/osnotify/osnotify.go:38-60`).

4. **App receive and activation — `macos/`.** Build a scratch Objective-C `main.m` with AppKit and
   UserNotifications. Keep the bundle ID and LSUIElement. Register `obor` in CFBundleURLTypes.
   Implement the one-use URL contract in step 6 on the receiving side. Install and retain the
   notification delegate before launch completes. Distinguish ordinary open
   and reopen, incoming [openURLs](https://developer.apple.com/documentation/AppKit/NSApplicationDelegate/application%28_%3Aopen%3A%29?language=objc),
   and [notification response](https://developer.apple.com/documentation/usernotifications/unusernotificationcenter/delegate)
   on cold and warm launch. A post must never open a tab. Queue concurrent arrivals through first
   authorization, request alerts only, present while foregrounded, set request identifier and
   project thread, store the encoded target in userInfo, and drain completions before quitting.
   Only the default click starts the fixed relay with `from ~/.obor/kit web open --alert --target …`
   as separate arguments. Spawn it without replacing a live delegate. Keep the ordinary missing-install
   README path. Probe for duplicate opens, clicks after quit and replacement before deciding that the
   app can exit between posts (`macos/obor.app/Contents/Info.plist:5-26`,
   `docs/research/desktop-integration.md:25-36,45-67`).

5. **App packaging — signing script and `tests/release`.** Teach the universal build about
   `main.m`, both frameworks and the deployment target. Update the fixture, source/flag checks,
   scheme and bundle version assertions. Stage plist edits outside the sealed bundle until the
   owner builds, signs, notarizes, staples and verifies the matching app for commit. A valid
   existing seal can skip a source rebuild. Check the installed copy on upgrade and rollback.
   The owner alone performs the signed probe and forced rebuild (`scripts/sign:150-174`,
   `tests/release/sign_app_test.go:49-65,241,486-508`, `.obor/config.json:176`).

6. **Darwin sender — `internal/osnotify`, `cmd/obor`.** Inject the installed app path from
   `service.AppPath`. Check executable and scheme/version support. `AppInstalled` alone checks
   only a regular plist (`internal/service/service.go:25-39`). Send
   `/usr/bin/open -g -a <installed-app-path> obor://notify?v=1&id=<nonce>` as argv.
   I recommend a random one-use ID because the body can include terminal text. Pass a bounded
   private request via a fixed per-user directory (0700, exclusive 0600 file). Use a 128-bit random
   nonce, a short expiry and a single atomic claim before reading. Accept only an exact
   scheme, host, version and nonce shape. Read once without following links, validate owner, size
   and expiry, consume before posting and reap stale requests on later sends. No paths or message
   text in the URL. Test replay, malformed input and a missing or incompatible bundle.
   Use the existing argument-safe osascript only for definite unavailability before handoff.
   Its banner has no targeted click. A successful launch means **submitted**. Log authorization
   denial and scheduling errors in the app with a Settings remedy. Never bypass denial, double
   post after a timeout, or claim that a banner was seen (`internal/osnotify/osnotify.go:38-61`).

7. **D-Bus dependency — module files only.** Obtain owner approval for
   [github.com/godbus/dbus/v5](https://pkg.go.dev/github.com/godbus/dbus/v5), pin an exact reviewed
   version and sums in a standalone dependency change, warm the offline cache and gate with
   `make check`. Verify Linux builds with cgo disabled. No wrapper, helper daemon or
   `notify-send` requirement (`AGENTS.md:24-38`, `go.mod:3-13`,
   `docs/research/desktop-integration.md:71-79`).

8. **Linux sender — `internal/osnotify`.** In `dbus_linux.go` own a lazy private session-bus
   connection for serve's lifetime. Bound connection and call time independently of the signal
   listener. Subscribe before posting. Ask `org.freedesktop.Notifications.GetCapabilities`, call
   `Notify` with plain text, escape markup when supported, use the returned ID for replacement
   and offer [the default action](https://specifications.freedesktop.org/notification/latest/basic-design.html)
   when supported. Keep key → ID and ID → target scoped to the server's current unique owner.
   Serialize replies and incoming signals so an early click cannot beat registration. Check sender,
   interface, path, ID and action. Consume a default click once and call the injected opener outside
   the bus loop. Clear on `NotificationClosed`, expiry, owner change, disconnect and shutdown.
   Bound retained entries and reconnect on a later post. With no actions show text only. With no
   bus or server report unavailable promptly. Test these transitions with fake calls and signals
   ([notification protocol](https://specifications.freedesktop.org/notification/latest/protocol.html)).

9. **Serve wiring — `cmd/obor`, `internal/app`.** Create the notifier once per serve with its
   lifetime context and close it on shutdown and before exec. Bind the Linux click callback to the
   same opener as the CLI. Pass the desktop function for every terminal, including herdr. Preserve
   optional terminal delivery only as an explicit fallback when desktop delivery is unavailable
   before submission and the adapter has its own notifier. Make the fallback single-shot. Replace
   inferred `notifyVia` with the actual backend and outcome, retaining once-per-title/outcome logging,
   `NotShown`, the idle ping's error contract, the five-second owner bound, first-line ordering
   and replay suppression. No hook or mutex waits for a click. Adapt existing rig assertions
   (`cmd/obor/serve.go:118-131,151-161`, `internal/app/serve.go:50-55`,
   `internal/app/toast.go:11-59`, `internal/app/blocked_test.go:40-52,86-102`).

10. **Detached failure handoff — `internal/app/wire`, `internal/app`.** Add a narrow, single-attempt
    scheduled-failure request over the existing project connection. Validate served root, agent,
    operation and bounded reason, derive project and target in serve and post after unlocking.
    Test wrong project and one accepted report. This is the notification whose Linux sender
    would otherwise exit before receiving an action (`internal/app/socket.go:151-164,316-326`,
    `internal/app/wire/client.go:120-126`).

11. **Detached caller — `internal/launch`, `cmd/obor`.** Give the launcher a structured failure
    callback. Use the handoff on both systems. On definite absence allow direct app delivery on
    Darwin and a text-only Linux post. On ambiguous failure keep the scheduled log and warning,
    with no resend. Preserve the trust-dialog exclusion. Test that the caller returns promptly
    (`cmd/obor/restart.go:76-85`, `internal/launch/self.go:186-207`).
12. **Remove duplicate routing — `internal/app/port`, `cmd/obor`.** Retire the OS fallback in
    `port.Toast`. Return the adapter's own notifier or a function returning `port.NotShown` to
    preserve the non-nil terminal contract. Update the selection test. Keep automated tests off the real desktop
    (`internal/app/port/terminal_test.go:417-433`, `internal/testkit/terminal.go:232`).

**First acceptance.** From two projects send a real task, agent and project notice. Verify one
click opens exactly the matching hash, ordinary open still reaches the root, dismissal opens
nothing, and a repeated event does not duplicate the lead's work. Run the macOS cases signed
and the Linux cases in a graphical login with web running. Rerun Linux from a cold web service
after the next phase. Text-only fallback and clicks after a Linux serve restart have no guaranteed
activation. Report this explicitly.

### 2. Managed serve and web

The hard part is distinguishing an installed definition, a manager supervising it, and a process
that actually answers. `launchctl print` errors currently all mean absent
(`internal/service/service.go:638-651`). Copying that rule to Linux could turn a bus outage into
permission to overwrite a unit. Use an explicit error state on both platforms.

1. **`internal/service`.** Extract job data, stable PATH/fnm normalization, log rotation and the
   manager contract. Put launchd calls in `launchd_darwin.go`, keep pure plist and ownership rules
   testable on both hosts and use a manual backend when unsupported. Keep public wrappers while
   migrating clients. Pin foreign-root, loaded-without-definition, failed-query, current and stale
   cases (`internal/service/service.go:111-148,165-189,490-519`).
2. **`cmd/obor`, `internal/setup`.** Route install, init, rename refusal and serve/web startup
   through the common state. Distinguish a manual host from an installed but unreachable manager.
   Keep manual serve and web usable. On a host without a user manager, init explains the manual
   steps and explicit managed operations diagnose the missing facility. Test rename with a
   definition installed but inactive (`cmd/obor/setup.go:106-143`, `internal/setup/rename.go:75-76`).
3. **`cmd/obor`, `internal/view`.** Report backend, state and PID for serve and web. Preserve the
   Darwin `launchd` JSON field for clients. Add neutral fields and avoid labelling systemd as launchd.
   Move status, web port-holder and app warning decisions to the new data. Test JSON compatibility
   and a manual PID mismatch (`internal/view/view.go:99-110`, `cmd/obor/status.go:113-147,510-555`,
   `cmd/obor/web.go:258-272`).
4. **`cmd/obor`.** Convert start, stop, uninstall, kind switch and both binary followers. Verify
   owner and PID before stopping, wait for socket readiness after replay, preserve a pane serve,
   refuse uncertain ownership and leave a running web alone except for explicit stale refresh.
   Keep the last-project rule. Exercise with a fake manager (`cmd/obor/sleep.go:236-251,518-543`,
   `cmd/obor/kindswitch.go:170-194`, `cmd/obor/uninstall.go:123-174`,
   `cmd/obor/service.go:138-169,248-263`, `cmd/obor/web.go:107-113`).
5. **`internal/service` unit rendering.** Render one `obor-serve-<escaped-name>.service` per project
   and one `obor-web.service` per user under [the user unit directory](https://www.freedesktop.org/software/systemd/man/latest/systemd.unit.html)
   (`$XDG_CONFIG_HOME/systemd/user` or `~/.config/systemd/user`). Validate absolute directories,
   collision-free names and length. Use the absolute kit shim with `serve` or `web`, project root
   or home as working directory, explicit stable PATH and terminal allowlist. Inherit login bus,
   display and runtime state from the user manager. Never bake a transient session bus address
   into a unit. Quote per directive, including spaces, percent, dollars and backslashes, reject
   newlines. Create log directories before [append output](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html).
   Use `WantedBy=default.target`, `Type=exec`, [Restart=always](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html)
   with backoff for clean binary-follow exits too. Test rendered units against hostile values and
   verify them with `systemd-analyze --user verify` in the guest (`bin/obor:70-74`,
   `internal/terminal/terminal.go:65-70,92-97,116-121`).
6. **`internal/service` Linux driver.** In `systemd_linux.go` probe a reachable user manager,
   use bounded [systemctl --user](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html)
   argv and parse `show` properties including FragmentPath, WorkingDirectory, LoadState,
   UnitFileState, ActiveState, SubState and MainPID. Check owned file and effective root before
   mutating. Refuse shadowing, conflicting overrides and unowned units. A loaded inactive unit
   may need starting. An enabled unit need not be running. Test the state table on captured output.
7. **`internal/service`, `cmd/obor` activation.** Wire atomic write, daemon-reload, enable and
   start, explicit restart on changed active definitions, disable and stop before removal, then
   reload. Check results and make partial failure rerunnable. Serialize shared web changes across
   projects, recheck remaining definitions under the lock. Avoid holding it across a wait for a
   serve that itself ensures web. Keep explicit removal distinct from a clean restart. Test two
   projects, concurrent ensure, one removal, final removal, and a failed start. Replace Darwin-only
   skips in common CLI flows with injected state and add Linux command stubs before enabling the
   backend (`cmd/obor/service_integration_test.go:16-28`, `cmd/obor/setup_integration_test.go:50-79`,
   `cmd/obor/sleep_test.go:362-363`, `docs/design.md:634-650`).

### 3. A usable terminal, then shared Unix work

1. **Prove a terminal first — `tests/conformance`.** In the Linux guest check actual hc availability,
   version, attach, labels, guarded send, events, process info, stop and reconnect. Try herdr in
   a throwaway named session if available. An XDG socket implementation proves no vendor binary
   ships. Keep herdr as the default and use explicit `--terminal hc` for this trial
   (`docs/decisions.md:309`, `cmd/obor/terminal.go:180-222`). If neither works, elevate a Linux
   adapter to a release blocker. First probe tmux for reliable agent status, blocked waits,
   identity and safe send. Only after proof split the adapter into transport, observation/control,
   placement and registry tasks. Screen guesses cannot substitute for status.
2. **`internal/hc`, `cmd/obor`.** Select a nil App without a supported window client, offer attach
   guidance and retain refusal of explicit tab placement. Test core-only place, adopt, close, and
   dirty-environment refusal (`internal/hc/client.go:88-123`, `internal/hc/place.go:48-75,96-99`).
3. **`internal/hc`, `internal/service`.** Verify core lifetime on service restart before enabling
   automatic Linux core startup. A core spawned inside serve can die with its
   [systemd control group](https://www.freedesktop.org/software/systemd/man/latest/systemd.kill.html).
   Start it independently in a scrubbed user unit if needed, or require an independently running
   core until proven. Never weaken gate cleanup or stop a shared core. Prove two projects survive
   restarting one (`internal/hc/env.go:105-142`).
4. **`internal/ipc`, `internal/checks/treescan`.** Register the leaf and extract Unix primitives.
   Follow with **one task per pair** in order — ipc/project for 103/107 byte checks, wire/cmd for
   listen and dial, wire/web for probe and error mapping, then inbox/ipc for half-close and stale
   records. Preserve lock before unlink, bind after replay, immediate missing-socket web failure,
   call-ID reuse and no retry after an inbox write begins. Test multibyte limits and reconnect.
   Keep the two JS inboxes' common 103-byte limit explicit (`cmd/obor/serve.go:73-95,133-149`,
   `internal/project/socket.go:8-28`, `internal/app/wire/feed.go:63-78`,
   `internal/web/web.go:878-893`, `opencode/obor.js:381-389`, `pi/obor.js:312-317`).
5. **`internal/config`, `internal/guard`.** Split into one task each. Use native absolute paths,
   volumes, joins and relative containment, preserve slash form for Git/config patterns. Stop both
   ancestor walks at `parent == dir`, reject unresolved physical paths, preserve the final symlink
   check. Test roots, prefix siblings, traversal and missing parents. A lexical or physical match
   accepted by `agents.UnderDir` alone is insufficient for the guard
   (`internal/config/config.go:843-849`, `internal/guard/guard.go:276-303,329-347,408-425,658-669`).
6. **Home and files.** One task in `internal/agents` and `internal/project` for injected home
   resolution and executable lookup. Preserve test environments and fail on missing required paths.
   One in `internal/store` and `internal/agents` to share escaped SQLite file URI construction via
   the bridge. Then one per affected kind for home, URI and session paths, testing spaces, percent,
   question mark and hash. Keep tool-specific overrides. Separately fix temporary/slot paths in
   `internal/run` and `internal/agents` without splitting a shared slot pool by shell
   (`docs/research/platform-inventory.md:94-104,140-147`).
7. **Process ownership.** Register `sysproc` with treescan, then migrate project and agents as a
   pair. Give agy, Codex and pi one task each, preserving their distinct cancellation budgets
   (`kinds/agy/kind/deliver.go:140-146`, `kinds/codex/kind/efforts.go:158-171`,
   `kinds/pi/kind/models.go:47-60`). Next isolate detach and the stop ladder in launch, caller
   group and signal handling in setup/cmd, then lock and exec in project/selfexec. Move existing
   tests with each mechanism. Keep the positive proof for leftovers and PID reuse.
8. **Process observation — `internal/background`, `internal/launch`, then a separate `internal/checks`
   task.** Test procps output, preserve the pinned process tree and split Linux procfs from Darwin
   lsof for open files and cwd. Permission failure proves neither a stale git lock nor a session.
   No discovery by newest transcript (`internal/background/background.go:39-67`,
   `internal/launch/session.go:89-112,222-251`, `internal/checks/gitlock.go:131-146,166-185`).
9. **Build tooling and support text.** One release-tooling task with `tests/release` for
   `sha256sum` when `shasum` is absent, matching the shim. Cover catalog, shared release checks,
   publish and web dependencies (`Makefile:358`, `scripts/release:290-302`, `scripts/publish:60`,
   `scripts/web-deps:39`, `bin/obor:105-106`). Keep signed publication on the Mac. One separate
   help/docs task names the tested terminal, Bash, user manager, desktop prerequisites and manual
   mode. Do not promise all terminals or distributions.

## Verification from the Mac

**Measured here.** On darwin/arm64 with Go 1.27.5 I ran the following offline for each of
`GOARCH=arm64` and `GOARCH=amd64`, with the gate's temporary Go cache. Both Linux builds and
both vet passes succeeded. These checks produced no release artifacts and ran no target code.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -mod=readonly -trimpath -o /dev/null ./cmd/obor
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go vet -mod=readonly -tags integration ./...
```

**First gate task — Makefile and `tests/release`.** Add one reusable Linux check to `GO_GATE` after
native vet. Loop serially over the two release architectures, scope the environment per command,
use `$(GO)`, keep host `dist/obor` intact and emit `FAIL linux/<arch> build` or
`FAIL linux/<arch> vet` on error. Keep the existing native deadcode step and final summary.
Test order, environment, early failure and absence of tests in the compile tier with the fake Go
runner. This covers `check-compile`, `check` and `check-release` without adding tests to the merge
slot (`Makefile:44-48,122-136,203-206,263-267`, `tests/release/makefile_test.go:347-389`).
Measure warm and cold cost against `.obor/config.json:182-189`. A separate gate configuration task
should explicitly include `macos/**` in the release class and check the native source builds
without signing on Darwin. The current class lists scripts and release tests (`.obor/config.json:230-242`).

| Where | Run and evidence |
|---|---|
| Mac, each change | Keep `make check-affected` for Go lanes and `make check-release` for release tooling. Exercise portable destination, unit, service-state, signal-map and error rules on fakes, app flows in the existing bubble, Darwin operations on injected runners. Keep signed, interactive app checks with the owner. |
| Non-root arm64 Linux container in a Mac VM or headless Linux guest | Copy the exact commit to a guest-native filesystem with private HOME and no host sockets, credentials or service bus. Pin the repo toolchain, prewarm modules and tools, provide Git, Bash, jq, make, procps and ordinary Unix tools. Run `CGO_ENABLED=0 make check` serially at nightly and before release. This includes integration tests for Linux sockets, locks, process cleanup, SQLite, CLI/shim and allowed Git fixtures. Use stub terminals, systemctl and opener. Exercise the bus adapter on a private test bus with a fake service. Also test absence of a session. |
| Booted Linux VM, disposable login | Use real user systemd, a graphical session and an isolated terminal. Verify install from the kit, init, login restart, status PIDs, one task through merge, clean binary follow and rollback, stop/start, web recovery, two-project uninstall and log rotation. Check the manager's actual PATH, XDG, bus and display access. Try GNOME and KDE for actions, replacement, close and login changes. Record versions and distinguish a text-only server. A container with fake systemctl cannot certify this. |
| Release evidence | Record commit, guest image, architecture, terminal and kind versions, scenarios and summary lines. Require a passing Linux suite and the managed smoke on a named configuration before advertising it. Add an amd64 guest or runner before claiming amd64 runtime coverage. Report a missing guest as untested. Keep Darwin release verification and owner signing separate. |

**Guest task.** Provide one reproducible guest recipe and a separate nightly invocation after the
host suite. Start with a visible diagnostic run, fix Linux failures at their owning layer, then make
guest failures gate Linux releases. Build target tests inside the guest. Cross-vet cannot execute
them. Run Linux-only adapter tests there even when the Mac's affected-package selection omits them.
Use `//go:build integration && linux` for real Linux I/O, with the corresponding Darwin form only
for true Darwin I/O. Keep portable assertions in the common suite. No extra skip tier, parallel
test commands or real plugin links. Update budgets for new packages. Every identity, MCP or launch
change also needs `make conformance TIER=live TURN=1 KIND=<kind>` per affected kind. Repeat with
`TERMINAL=hc` for the Linux trial, record skips separately and use only isolated sessions
(`AGENTS.md:63-85,91-115`, `Makefile:63-72,99-121`).

## Windows ledger

Proposed path **`docs/plan/windows-backlog.md`**, linked from `BACKLOG.md`. The lead seeds it from
the following rows. Each entry carries an inventory reference and code anchor, shared work already
covered, exact Windows gap, dependency or owner decision, status, next proof and evidence for closure.
Start all rows open. A worker names any new deferral and its test in the report. The lead updates
the ledger with the change and reviewers check coverage. Remove a row only after evidence is
recorded. The Windows column of the inventory supplies the detailed call sites
(`docs/research/platform-inventory.md:19-25,54-71,79-86,94-106,114-120,128-132,140-148`).

| Inventory | Deferred native work and first proof |
|---|---|
| 7, 9 | Build an `.exe` and a native installer, preserve shim selection, checksum, fallback and hook watchdog behavior, decide signing. Verify install, upgrade, rollback and Git hooks without a Unix shell assumption. |
| 6, 9 | Resolve profile/config roots, drives, UNC, case, PATHEXT, reserved names, junctions, ACLs, atomic replacement and SQLite paths. Test guarded writes and link escape refusals on ordinary NTFS without Developer Mode. |
| 4.16–18, 9.9 | Decide enforced Bash or a guarded native dialect before enabling lanes. Prove equivalent command, file and process restrictions, including JS hook timeout cleanup. Refuse unsupported shells. |
| 4.1–15, 6.9 | Job Objects, detached children, console signals, broken pipes, disk space, process tree and cwd. Test orphan cleanup and inability to prove ownership. Require positive evidence for session discovery and stale-lock removal. |
| 4.5–7 | LockFileEx and a persistent lock strategy, handle sharing and explicit exec handoff. Prove one listener and one writer across crash, contention and binary update. |
| 5 | Choose user-restricted named pipes for a Go/Node proof before selecting a dependency. Test Go serve clients and both JS inboxes, peer isolation, framing without Unix half-close, reconnect and lost replies. |
| 8 | Evaluate a Windows mux or ConPTY host for pane identity, status, foreground and safe termination. Require the terminal contract and an agent lifecycle with an unrelated process left intact. |
| 9 | Verify Claude plugin paths and messaging, Codex TOML and rollout identity, OpenCode and pi JS launch and inboxes, agy file URIs, and all five MCP registrations with live conformance. |
| 1, 3 | Start with manual mode. Evaluate per-user Task Scheduler, native URL opener and alert. Prove ownership, clean restart, last-project removal and opening only a validated local page. |
| 2 | Prototype unpackaged toast installation with AUMID, Start-menu shortcut and activation back into the same target decoder. Verify cold click and opt-out on a Windows VM with cgo off. Keep tray and window work for their own later decision (`docs/research/desktop-integration.md:81-96`). |

## Remaining risks and limits

- **Signed app behavior is unverified.** The scratch probe must settle permission, bundle attribution,
  same-ID replacement, response after exit, event ordering, targeted `open -g -a`, and a re-sign
  retaining settings. If cold activation is unreliable, keep the delegate alive for outstanding
  notifications and retest. Do not add a login item on speculation.
- **No Linux runtime was exercised here.** No Docker, Podman, Lima or Multipass CLI was on PATH.
  The proposed godbus pin, real desktop actions, vendor terminal availability, procfs permissions,
  systemd versions, unit escaping and control-group behavior need the guest. Headless hosts must
  still serve without desktop components.
- **Windows cross-build failed here.** With `CGO_ENABLED=0 GOOS=windows GOARCH=amd64`,
  `go build -mod=readonly -o /dev/null ./cmd/obor` stopped in `internal/agents/efforts.go:87,118`
  on `Setpgid` and `syscall.Kill`. This confirms the first blocker. It does not establish a
  complete failure count (`docs/research/platform-inventory.md:7-10,167-174`). Keep this diagnostic
  alongside the ledger and gate individual portable packages as they become buildable. No Windows
  runtime or native activation was tested.

## Sync

Use this order for dispatch. I adopt Fable’s smaller Linux scope and herdr first.

- **Build tags.** Choose injected GOOS and untagged, fakeable backends so Mac lanes exercise both
  (`docs/research/platform-plan-fable.md:17-21`). Tag only incompatible bindings. Check godbus
  on all three targets before tagging its transport. Use `//go:build unix` for Unix syscalls and
  `//go:build linux && integration` for real Linux I/O. The suffix `_linux_integration_test.go`
  alone does not select Linux.
- **Three seams now.** Keep Service/Web over a private backend, osnotify and one URL opener.
  IPC already handles Linux lengths (`internal/project/socket.go:8-18`). Sysproc removes duplication
  but adds an import exception. Home/files and config/guard rewrites solve no demonstrated Linux
  failure. Defer all four to `docs/plan/windows-backlog.md`, fixing shared defects on both hosts
  when reproduced. A failed inspection must block replacement. Keep systemd’s default group
  cleanup so a serve crash cannot leave gates running.
- **Mac handoff.** Adopt `obor://notify/<random-id>` and a private, expiring, single-use spool file.
  A website can invoke the scheme but cannot supply the message or destination. Drop base64 JSON.
  On click pass only a validated project/task/agent fragment to `web open --alert <page>`.
  Reuse `internal/web/feed.go:132-148` for escaping and `internal/app/project.go:320-326` for
  project facts. Fall back on definite unavailability. Respect denial and avoid duplicate delivery.
- **Both blockers covered.** Yes, Fable’s P-2 and P-3 precede backend activation
  (`docs/research/platform-plan-fable.md:205-206`). Desktop first overrides herdr precedence
  (`internal/app/port/terminal.go:609-621`). Probe running web even without a manager
  (`cmd/obor/webopen.go:59-88`). Route D-Bus clicks through that same checked opener.
  Keep my detached failure handoff so its click survives the sender’s exit.
- **Terminal.** [Herdr v0.9.5 ships both Linux binaries](https://github.com/herdrdev/herdr/releases/expanded_assets/v0.9.5).
  Prove the default adapter in a throwaway named session. Try headless hc only if that fails.
- **Linux tier.** Confirmed `container` 1.7.1 locally. No Lima required. Nightly, copy the commit
  into a disposable non-root arm64 container’s Linux filesystem for `CGO_ENABLED=0 make check`
  and private D-Bus tests. [Apple’s Machine guide](https://github.com/apple/container/blob/1.7.1/docs/container-machine.md)
  documents booting systemd and sharing host HOME read-write and the SSH agent. Probe only under
  an isolated Mac account. Require a real login, working `systemctl --user`, user bus and restart
  across reboot. Otherwise use a booted Linux VM. Actual banner, click and browser focus still
  need a graphical Linux login. Neither tier was run here.

### Merged worker order

1. Add cgo-free Linux build and integration vet for both architectures plus verified Windows package vet (Makefile, release tests).
2. Share the feed’s route builders (web, wire).
3. Carry structured notices from rules and preserve replay tests (app, osnotify).
4. Implement checked page opening and manual Linux probing (cmd/obor, help).
5. Implement Mac spool submission and osascript fallback (osnotify).
6. Implement app posting and activation after the owner’s signed launch probe (macos).
7. Wire universal build and scheme checks (sign script, release tests). Owner seals the bundle.
8. Wire desktop-first routing and actual delivery logging (cmd/obor, app).
9. Pin owner-approved godbus separately and gate with `make check`.
10. Add and run the Apple container nightly harness (scripts, Makefile). Split failures by package.
11. Add D-Bus delivery, action listener and private-bus test (osnotify, cmd/obor).
12. Accept scheduled failures once in serve (wire, app).
13. Forward detached failures and keep the absent-serve fallback (launch, cmd/obor).
14. Extract service inspection and launchd backend (service).
15. Migrate lifecycle and rename checks (cmd/obor, setup).
16. Expose neutral status with Darwin JSON compatibility (cmd/obor, view).
17. Implement systemd units and fake command tests (service).
18. Activate and verify managed serve/web across two projects and reboot (service, cmd/obor).
19. Install and test the Linux desktop entry and icon (installer, release tests).
20. Prove herdr, live agent turns and desktop clicks before publishing Linux support (conformance, smoke docs).
