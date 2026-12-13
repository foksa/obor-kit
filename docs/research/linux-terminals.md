# Linux terminals for platform task 18: hc and Rex headless in the Debian guest

Date 2026-12-13. Guest: Debian bookworm arm64, systemd, non-root `obor` user with linger (`docs/research/linux-guest.md`).
Tags: **[doc]** an official page or repo file read today; **[web]** a release or manifest endpoint fetched today;
**[probe]** something I ran or inspected locally today: downloads into the scratchpad, `shasum`, `tar -t`, and hc
0.1.23 and Rex 1.0.1 run in Container Machine guests (the probe runs and the `make check-linux-terminal
TERMINAL=hc` and `TERMINAL=rex` runs below).

## Answer

Both have official Linux builds for arm64 and amd64, installable as a non-root user with no GUI, no display and no login.

- **hc: yes.** `hc` 0.1.23 (the version on this Mac) is the current release, a static ELF for `linux-aarch64` and
  `linux-x86_64`. It is a Unix-socket daemon with no UI. In the guest it stays alive under a `systemd --user` unit
  (`Type=simple` running the hidden foreground verb `herdr-core serve`, or `Type=oneshot` running `hc server start`,
  which daemonizes into its own transient scope): the socket lands at `/run/user/<uid>/herdr-core/<session>.sock`, a
  kept terminal survives a Container Machine stop/start as a fresh shell, and obor's agent-free tiers pass in the guest
  (`make check-linux-terminal TERMINAL=hc`: 21 pass, 0 fail, 4 skip, 4 warn [probe]).
- **Rex: yes, server and CLI.** Stable 1.0.1 is the version obor's contract was recorded against (API revision 31). Rex
  ships a systemd *user* unit through `rex server install`: in the guest, as `obor` with no root and no sudo to give,
  it wrote `rex.service` and `rex.socket`, enabled the socket and (linger already on) kept the server at boot; terminal
  blocks get their own cgroups under that unit, `rex do` works with no app attached, and obor's agent-free tiers pass
  in the guest (`make check-linux-terminal TERMINAL=rex`: 17 pass, 0 fail, 3 skip, 1 warn [probe]). No account or
  licence check [doc].

## hc (herdr-core)

| Question | Answer |
|---|---|
| Source | `herdrdev/herdr-core`, Apache-2.0, pushed 2026-12-12 [web: GitHub API]. Site `https://herdr.dev/core` [doc]. |
| Version | `0.1.23`, generation 1 [web: `https://releases.herdr.dev/core/latest.json`]. Same as `~/.local/share/herdr-core` here; obor's recorded schema is 0.1.21 (`internal/hc/contract.go:1`). |
| Assets | `https://releases.herdr.dev/core/0.1.23/herdr-core-linux-aarch64.tar.gz` (sha256 `7ea2d4a3…483d`, 3.1 MB) and `…-linux-x86_64.tar.gz` (`c2779a18…066d`, 3.4 MB) [web]. Per-version manifest: `…/core/<ver>/manifest.json`. |
| Contents | `herdr-core`, `LICENSE`, `THIRD-PARTY-NOTICES` [probe: `tar -t`]. Static: arm64 `ELF … statically linked`, amd64 `static-pie`, both stripped [probe: `file`]. Both sha256 match the manifest [probe]. README: "Linux builds are static" [doc]. |
| Install | `curl -fsSL https://releases.herdr.dev/core/install.sh \| sh` [doc]. I read the script (5.4 KB, not run). Needs `curl`, `tar`; picks `linux-<arch>` from `uname`; checks the sha256; installs to `~/.local/bin/herdr-core` (`HC_INSTALL_DIR`), symlinks `hc` beside it only if no `hc` exists; `HC_VERSION=` pins a version [probe: script text]. No root, no package. For an offline guest: fetch the tarball on the Mac, `container cp` it in, `tar -xzf`, copy to `~/.local/bin`, `ln -s herdr-core hc` [probe: the layout above]. |
| Package managers | winget `Herdr.HerdrCore` is Windows only (listed 0.1.18 on an aggregator) [web, third party]. No deb/rpm found. |
| Headless | "Core draws nothing" [doc]. `hc server start` starts a stopped core; no display variable is read [doc]. The Herdr *app* (herdr-app) is a separate GUI client and is not needed. obor's `hc.Client.App` (window layout) is nil-able: with no window, terminals are made hidden (`internal/hc/client.go:115`, the `App` field). |
| Socket | `$HC_SOCKET`, else `$XDG_RUNTIME_DIR/herdr-core/<session>.sock`, else `/run/user/<uid>/herdr-core/` if it exists, else `~/.local/state/herdr-core/<session>/` [doc: `docs/security.md`]. Dirs are mode 0700. obor's `SocketPath` (`internal/hc/client.go`) implements all of these: the `/run/user/<uid>` step reads that dir's existence [probe: the guest's `hc` answered with `XDG_RUNTIME_DIR` unset, where the state-dir path holds no socket]. |
| What obor calls | CLI: only `hc server start` (`internal/hc/env.go:125`; 30 s bound) and `hc update` (named in an error). All else is JSON-RPC over the socket: `hello`, `server.status`, `machine.exec`, `terminal.{list,get,read,send,keys,label,run,keep,kill,attach}`, `events.subscribe` (`internal/hc/contract.go` `Sent`). The client also needs a herdr-app window on PATH only for Place. |
| Licence / login | Apache-2.0; "Free"; the app promises "No account" [doc]. Nothing to log in to. |
| Non-root under systemd --user | Docs: "Do not run core as root" [doc: security]. A start through systemd keeps settings from the user service manager; login-shell exports take precedence [doc: README]. Saved restart settings expire after 3 minutes and do not cross a boot [doc]. **No unit file ships** [doc: repo `distribution/` holds `install.sh`, `install.ps1`, macOS plist/signing, `notices`, `windows`; docs mention "starts through systemd" but give no unit]. |
| Lifetime | On a reboot or `hc` core stop the programs stop; panes come back as a shell in the same folder, agents are not restarted; `hc run --keep` recovers a lost program as a fresh shell [doc: README, site FAQ]. 0.1.23's note adds resume for programs that speak OSC 7577 [web: `latest.json`]. |

### hc in the guest (2026-12-13)

`make check-linux-terminal TERMINAL=hc` (`scripts/check-linux terminal`) fetches hc 0.1.23's manifest and tarball on
this Mac, checks the tarball against the manifest's sha256 (pinned in the script; arm64 `7ea2d4a3…483d` [web]),
copies it into a fresh Container Machine from the machine image, installs `herdr-core` to the user's `~/.local/bin`
(`hc` linked beside it) and runs, as that user with `XDG_RUNTIME_DIR` set: `make conformance TIER=live KIND=hc`,
`make conformance TIER=live KIND=keys TERMINAL=hc` and `go test -tags integration ./internal/hc`. Result [probe]:
`check-linux-terminal: hc 21 pass, 0 fail, 4 skip, 4 warn` (wall 97 s; the guest tree is a `git archive HEAD` copy,
as the other check-linux modes). The 4 skips are the expected agent/person/time skips (HC-P1 without TURN, HC-P7,
HC-P10) and the 4 warns are the Mac probes' warns (HC-P11 schema starts a core, HC-P4 env leak, HC-P2 send appends,
HC-P8 `exit` at a kept shell) [probe]. The KEY-hc row's bytes per key name are the recorded ones [probe].

Open questions 1-3, answered [probe] (a throwaway machine, hc installed as above, linger on):

1. **Core under a user unit.** There is a foreground verb, hidden from `hc --help`: `hc serve` [probe: `hc serve
   --help` prints a usage line; the daemonized core's argv is `herdr-core serve`]. `hc server start` returns at once
   and daemonizes into a transient scope: the core's parent is the user manager and its cgroup is
   `app.slice/hc-serve-<hash>.service` [probe: `ps`, `/proc/<pid>/cgroup`]. Both unit shapes keep it alive:
   - `Type=simple`, `ExecStart=/home/obor/.local/bin/herdr-core serve`: active (running), Main PID is the core, the
     socket is at `/run/user/1000/herdr-core/<session>.sock` (dir mode 0700) within 2 s, and `hc server status`
     answers it without starting another core [probe]. This is the shape a shipped unit would take if obor ever ships
     one (recorded here only; whether obor ships one is a later decision).
   - `Type=oneshot` (+ `RemainAfterExit=yes`), `ExecStart=.../hc server start`: active (exited), and stopping the
     unit does not kill the core — it lives in its own transient scope, outside the unit's cgroup, so the default
     `KillMode=control-group` never reaches it [probe]. Killing the simple unit does stop the core (SIGTERM to its
     main), but a holder survives (`herdr-core hold --socket …/<session>.holder.<hash>.sock`, parented to the user
     manager), so kept terminals resume at the next core start [probe].
   With `XDG_RUNTIME_DIR=/run/user/1000` (what the user manager sets for services) the socket is at
   `/run/user/<uid>/herdr-core/<session>.sock` [probe]; with it unset in the caller's environment the `hc` CLI still
   finds the core there [probe], and obor's `SocketPath` now takes the same fallback (Socket row above).
   A core started through systemd keeps the user manager's settings, with login-shell exports taking precedence
   [doc: `hc --skill` in the guest].
2. **Terminal contract.** `terminal.run/send/keys/read/attach` and `events.subscribe` pass their conformance rows on
   Linux as recorded on the Mac (the run above) [probe]. The 0.1.23 core is accepted as is (generation 1, version
   ≥ obor's `MinVersion` 0.1.21): no `hc update` step [probe]. Foreground tracking uses `/proc`: a shell terminal
   reports `foreground {pid: <shell pid>, name: sh, argv, cwd}` and a `sleep 300` terminal reports name `sleep` with
   its argv and cwd [probe]; the probes' HC-P9 rows pass too. The rows that depend on the terminal's shell behaved
   shell-dependently [probe]: under the guest's `/bin/sh` (dash) a 16000-byte command line did not arrive whole (the
   4000-byte one did) and a two-line send was reported false; under a cold zsh the first send to a fresh terminal
   was lost (twice: the probes' first-send row and a `cd` the recovery row relied on); under bash every row passes.
   That is the shell's line discipline and startup, not `terminal.send` (each send returned ok). The machine image's
   user shell is therefore bash (`scripts/Containerfile.linux-machine`). One obor test fix came out of the run: the
   `internal/hc` integration test hardcoded `SHELL=/bin/zsh`, which a stock Linux guest cannot spawn; it now starts
   `/bin/sh` off macOS [probe: the guest run].
3. **Lifetime.** With linger on and the simple unit enabled (wanted by `default.target`): `container machine stop`
   then a boot again brings the user manager and the unit's core back by itself (same core id, new pid, socket back)
   [probe]. The kept terminal (`--keep` shell, labelled) is live again at the same address with the same labels and
   cwd, as a fresh shell (new pid, no `reason`); a non-kept `sleep` terminal is `finished` with
   `reason: stopped_by_restart` [probe]. Same-boot, a stopped core's kept terminal likewise resumes as a shell when
   a core next starts (HC-P5) [probe]. Without an enabled unit, obor's `Core.ready` is the path back: a failed dial
   is `port.NotRunning`, so it runs a scrubbed `hc server start` (`internal/hc/env.go`) [doc: code].

## Rex (Superlogical)

| Question | Answer |
|---|---|
| Source | Proprietary vendor site `https://superlogical.com/rex` [doc]; no source repo found. Licence terms page: none found (`/rex/terms`, `/rex/license` 404) [web]. |
| Version | Stable `1.0.1` (commit `fd6318a2…`, 2026-12-03); preview `1.0.2-preview.3` (2026-12-10) [web: `https://blob.superlogical.com/api/releases/rex/{stable,preview}`]. obor's `contract.go:3-6` says modes and write methods were checked against 1.0.1, API revision 31. |
| Assets (stable) | `rex-linux-arm64.tar.gz` (sha256 `8668f9a8…5cea`, 17.7 MB) and `rex-linux-amd64.tar.gz` (`5edbd023…19ac`, 19.5 MB), plus `.zip` of each, at `https://blob.superlogical.com/download/rex/stable/<commit>/<file>` [web]. Tar holds one file, `rex`: Go, **dynamically linked** (`/lib/ld-linux-aarch64.so.1`), stripped [probe]. Both sha256 match the manifest [probe]. Needs glibc 2.26+ (bookworm has 2.36); x86-64 needs SSE4.2 [doc]. "Rex loads PAM at run time" [doc]. |
| Install | `curl -fsSL https://pkgs.superlogical.com/rex/install.sh \| sh -s -- --user` installs only the binary to `~/.local/bin` with no sudo, then runs `rex server install` if systemd runs [doc, script read, not run]. Also `--tarball` (to `/usr/local/bin`) and `--tarball-file rex-linux-arm64.tar.gz` for an offline copy (sha256 from the manifest). Without `--user`/`--tarball`: apt/dnf/pacman/apk repo, `.deb` (Debian 10+), which adds system units and a `rex` account; none enabled [doc]. For the guest use `--user`, so no repo and no root. Debian has an unrelated `(R)?ex` package named `rex`; the repo install pins over it [doc]. |
| Headless | The server is the headless part: runs shells, keeps screens and history, "keeps running when no app is connected" [doc]. The `rex` CLI is one binary for server and client [doc]. The Mac and iOS apps are the GUI clients; Linux has no app, which is fine here. |
| Server modes | Personal (own account, no root, started by any `rex` command or `rex server start`), Shared (system account `rex`, group access, `rex.service`), Login (root plus one server per account, PAM) [doc: server-modes]. **Personal is the one task 18 needs.** An auto-started personal server stops ~10 s after its last session and connection close; `rex server start` stays up [doc]. `REX_AUTOSTART=0` / `--autostart=false` stops CLI calls starting one [doc]; obor passes `--autostart=false` and `-S` (`internal/rex/contract.go` `CLI`). |
| Socket | `$XDG_RUNTIME_DIR/rex` (usually `/run/user/<uid>/rex`); with no `/run/user`, "many containers", `~/.local/state/rex/run`; `REX_RUNTIME_DIR` overrides [doc]. State/logs `~/.local/state/rex` (`$XDG_STATE_HOME/rex`). Remote access only by listener or SSH; default is Unix socket only [doc]. |
| What obor calls | `rex api call <method> '<json>'` for `server.{version,status}`, `session.*`, `block.*`, `target.resolve`, `com…terminal.{process,program_status,format,size,modes,write}`; CLI `events --all --json`, `send-key -s -b <key>…`, `do -s <s> --for <d> -e <lua> --args <json>` (`internal/rex/contract.go` `Sent`/`Lua`/`CLI`). All are in the doc's CLI list [doc: reference/cli]; none needs a display. |
| Licence / login | "no account or license checks", no telemetry [doc: security/privacy]. The login (`rex` site login, PAM login server) is for the Login mode and docs site only. Server licence terms: **unverified** (none found). Clients are free on Mac, iOS, Windows [doc: site]. |
| Non-root under systemd --user | `rex server install` (no sudo) sets up the account's server to start at boot "and keep running while logged out"; the units are **systemd user units** `rex.service` and `rex.socket`, log via `journalctl --user -u rex` [doc]. Its help says it enables the socket and account lingering (if possible) and that root is not required [doc: `rex server install --help` in the guest]. The binary contains `loginctl enable-linger`, `/var/lib/systemd/linger`, `units/rex.service`, "no XDG runtime directory available", "this system has no loginctl" [probe: `strings`]. If the user manager is not reachable, it says to run `rex server start` instead [probe: the guest run below]. `XDG_RUNTIME_DIR` unset in an exec session (see `linux-guest.md` Q2) also makes the manager unreachable to it [probe]. |
| Lifetime | A reboot or server restart "brings back every session, tab and pane"; programs that support resume (Claude Code) restart where they left off [doc: What's Rex, Session Restore]. A personal server keeps its sessions across package upgrades [doc: upgrading]. |

### Rex in the guest (2026-12-13)

`make check-linux-terminal TERMINAL=rex` (`scripts/check-linux terminal`) fetches Rex 1.0.1's stable manifest on
this Mac, checks its version, commit (`fd6318a2…`) and the tarball against the pinned sha256 (arm64
`8668f9a8…5cea` [web]), copies the tarball into a fresh Container Machine from the machine image, installs the one
`rex` binary it holds to the user's `~/.local/bin` and runs, as that user with `XDG_RUNTIME_DIR` set:
`make conformance TIER=live KIND=rex` and `make conformance TIER=live KIND=keys TERMINAL=rex` (the guest tree is a
`git archive HEAD` copy, as the other check-linux modes). Result [probe]:
`check-linux-terminal: rex 17 pass, 0 fail, 3 skip, 1 warn`. The 3 skips are the contract rows KIND=rex cannot run
(start, pane busy, named: each kind's live tier on Rex runs them) and the warn is API revision 31 against obor's
checked 19. The KEY-rex row's bytes per key name are the recorded ones [probe].

One obor fix came out of the tiers run [probe]: a short-lived reporter's record (the R4 burst, printed by `cat`)
arrived on Linux with the block's shell as its owner — Rex attributes a report to the foreground it sees when it
processes the output, by when `cat` has exited — so the pane read as claude at its shell and the status and
guarded-prompt contract rows failed. `internal/rex` now counts a record only while a program other than the block's
shell holds the foreground (`ownerRuns` in `internal/rex/panes.go`), with a unit row for a record whose owner is
the shell itself (the row fails without the fix).

Open questions 4-7 and 10, answered [probe] (throwaway machines, rex 1.0.1 installed to `~/.local/bin` as above;
the machine image is unchanged — its bash, zsh, glibc and libpam-systemd are all the tiers and the personal server
need):

4. **Install.** As `obor` (uid 1000; the guest has no sudo or polkit to prompt through) with linger on and
   `XDG_RUNTIME_DIR=/run/user/1000`: `rex server install` writes `~/.config/systemd/user/rex.service` and
   `rex.socket`, runs `systemctl --user daemon-reload` and `enable --now rex.socket`, and prints that the socket
   listens at `/run/user/1000/rex/server.sock` and lingering is on. The service is `Type=notify`, `KillMode=mixed`,
   `ExecStart=<user's rex> server run --log-format text`, `Delegate=yes`, `DelegateSubgroup=server` and
   `Environment=REX_CGROUP_DELEGATED=1`; the socket is `ListenStream=%t/rex/server.sock`, `SocketMode=0600`. Bookworm's
   systemd warns that `DelegateSubgroup` is unknown and ignores it; the server still creates its `server` subgroup
   (question 5). The first `rex` command then starts the service through the socket (`rex server status`: the
   service's pid, `exit-empty: false`, revision 31) [probe]. Without `XDG_RUNTIME_DIR` the install fails — "needs
   systemd's user manager for your account, but it could not be reached (Failed to connect to bus: No medium
   found)", exit 1 — even with the manager running; with no manager at all (linger off and no login session) it
   fails the same way, writes nothing and leaves linger off. So in an exec session install does not bootstrap the
   manager or linger itself: check-linux's root `loginctl enable-linger` (with `XDG_RUNTIME_DIR` passed to each
   run) is what makes the manager reachable, as in every machine mode. Whether install turns lingering on itself
   from a state where the manager answers but linger is off is not reachable without a login session [probe].
5. **Cgroups.** Under the installed unit a terminal block gets its own cgroup:
   `…/user@1000.service/app.slice/rex.service/terminal-<block id suffix>` beside the server's own
   `rex.service/server`, controllers `cpu memory pids` delegated; the journal says "managing the server's delegated
   cgroup" [probe]. Under a direct `rex server run` (the conformance lab's scratch server) there is no delegation:
   the server and a block's shell share the session's cgroup (`/init.scope` in the probe), with no warning and no
   failure in the server log, and blocks work the same [probe].
6. **Fit owner and describe.** `rex do` running obor's owner script (`session.own_block` take, then the terminal
   resize, listening) with no app client attached: it prints its listening line, exits 0 after its `--for`, and the
   block's size is the script's (90×25 in the probe) [probe]. `rex api describe <method> --json` against the Linux
   server (revision 31) for every method obor calls: the schema property sets match
   `internal/rex/testdata/rex-api-19.describe.json` at every level except additions obor does not send or read —
   `undoable` on `block.close` and `session.destroy`, `idempotency_key` on `session.create`, `session.new_window`,
   `session.new_split` and `session.new_block`, `pairing` in `server.status`'s output, `tiled_zoomed_block_id` in
   `session.view`'s windows; the shell flavor's options are the same set. Live `server.version` answers platform
   `linux_arm64`, the pinned commit and `api_revision: 31` [probe].
7. **PAM.** `ldd` on the guest binary: libc, libresolv, libpthread, libdl, librt — no libpam. With
   `libpam.so.0`'s target moved off disk, stopping both units and starting the socket brought the personal server
   back (new pid and instance), and `rex server status`, `rex new` and an api call all succeeded (`journalctl`
   could not start in that state; rex could) [probe]. Personal mode needs no PAM; PAM is the login mode's [doc].
   `libpam0g` is in the image through `libpam-systemd` regardless.
10. **Pin.** Rex 1.0.1, commit `fd6318a2a8b1aeb29f554dc25d55aaaa8febbdb0`; tarball sha256 `8668f9a8…5cea` (arm64)
    and `5edbd023…19ac` (amd64) [web: the stable manifest]. The script checks the manifest's version, commit and
    sha256 against these pins and the downloaded tarball against the sha256, all before the machine is created;
    the preview channel is not pinned [probe: the run above].

## Open questions for task 18 (answer in the guest)

8. **Program status on Linux.** Does Rex report agent `status` (Program Status Protocol) the same, and does hc's OSC 7501
   status arrive from `claude`, `codex` and `agy` run in a Linux terminal (task 18's live conformance per kind)?
9. **Rex licence.** Find the server's licence/EULA before obor documents it as a Linux option; none was found online.

## Not verified

- Agent CLIs and the Rex app (GUI client) were not run in a guest (question 8 below); hc 0.1.23 and Rex 1.0.1's
  server and CLI were (the guest sections above). The installed rex unit's behaviour across a Container Machine
  stop/start was not probed; linger on with the socket enabled is the state the unit comments describe for that
  [doc].
- herdr-core's source (the `crates/` tree) was not read: the `serve` verb, the daemonized core's transient scope and
  the holder are from `hc serve --help`, `ps` and the unit cgroup in the guest [probe].
- The Rex install script was read for flow, not exhaustively (133 KB); `rex server install`'s flags and writes are
  from its `--help` and the guest run [probe].
- Local files (`~/.local/bin/hc`, `rex`) were not run: the session's guard denies the `hc`/`rex` commands.
