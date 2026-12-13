# Linux terminals for platform task 18: hc and Rex headless in the Debian guest

Date 2026-12-13. Guest: Debian bookworm arm64, systemd, non-root `obor` user with linger (`docs/research/linux-guest.md`).
Tags: **[doc]** an official page or repo file read today; **[web]** a release or manifest endpoint fetched today;
**[probe]** something I ran or inspected locally (downloads into the scratchpad, `shasum`, `tar -t`, `file`, `strings`;
nothing was executed, nothing installed, no container machine used).

## Answer

Both have official Linux builds for arm64 and amd64, installable as a non-root user with no GUI, no display and no login.

- **hc: yes.** `hc` 0.1.23 (the version on this Mac) is the current release, a static ELF for `linux-aarch64` and
  `linux-x86_64`. It is a Unix-socket daemon with no UI. Open question: how to keep the core alive under `systemd --user`
  (Herdr ships no unit).
- **Rex: yes, server and CLI.** Stable 1.0.1 is the version obor's contract was recorded against (API revision 31). Rex
  ships a systemd *user* unit through `rex server install`. No account or licence check [doc]. Open questions: terminal
  blocks need a cgroup (below), and whether `rex do` (the Fit owner script) works with no app client attached.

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
| Socket | `$HC_SOCKET`, else `$XDG_RUNTIME_DIR/herdr-core/<session>.sock`, else `/run/user/<uid>/herdr-core/` if it exists, else `~/.local/state/herdr-core/<session>/` [doc: `docs/security.md`]. Dirs are mode 0700. obor's `SocketPath` (`internal/hc/client.go:91-112`) implements the first, second and last of these; it skips the `/run/user/<uid>` fallback, which matters only when `XDG_RUNTIME_DIR` is unset in obor's environment but set for core. |
| What obor calls | CLI: only `hc server start` (`internal/hc/env.go:125`; 30 s bound) and `hc update` (named in an error). All else is JSON-RPC over the socket: `hello`, `server.status`, `machine.exec`, `terminal.{list,get,read,send,keys,label,run,keep,kill,attach}`, `events.subscribe` (`internal/hc/contract.go` `Sent`). The client also needs a herdr-app window on PATH only for Place. |
| Licence / login | Apache-2.0; "Free"; the app promises "No account" [doc]. Nothing to log in to. |
| Non-root under systemd --user | Docs: "Do not run core as root" [doc: security]. A start through systemd keeps settings from the user service manager; login-shell exports take precedence [doc: README]. Saved restart settings expire after 3 minutes and do not cross a boot [doc]. **No unit file ships** [doc: repo `distribution/` holds `install.sh`, `install.ps1`, macOS plist/signing, `notices`, `windows`; docs mention "starts through systemd" but give no unit]. |
| Lifetime | On a reboot or `hc` core stop the programs stop; panes come back as a shell in the same folder, agents are not restarted; `hc run --keep` recovers a lost program as a fresh shell [doc: README, site FAQ]. 0.1.23's note adds resume for programs that speak OSC 7577 [web: `latest.json`]. |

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
| Non-root under systemd --user | `rex server install` (no sudo) sets up the account's server to start at boot "and keep running while logged out"; the unit is a **systemd user unit** named `rex`, log via `journalctl --user -u rex` [doc]. The binary contains `loginctl enable-linger`, `/var/lib/systemd/linger`, `units/rex.service`, "no XDG runtime directory available", "this system has no loginctl" [probe: `strings`], so it probably manages linger itself. If the user manager is not reachable, it "says how" to fix it [doc, script comment]. Expected blockers: `XDG_RUNTIME_DIR` unset in an exec session (see `linux-guest.md` Q2); the install script treats a container without `/run/systemd/system` as "no systemd" [doc]. |
| Lifetime | A reboot or server restart "brings back every session, tab and pane"; programs that support resume (Claude Code) restart where they left off [doc: What's Rex, Session Restore]. A personal server keeps its sessions across package upgrades [doc: upgrading]. |

## Open questions for task 18 (answer in the guest)

1. **hc core under a user unit.** Does `hc server start` daemonize out of the unit (then systemd's `KillMode=control-group`
   kills it when a `Type=oneshot` ExecStart returns), or is there a foreground verb (`hc server --help`, `hc --skill`)
   usable as `Type=simple`? Which env does a core started from a unit get (README says user-manager env plus login exports)?
   Does `hc server start` from an exec session with `XDG_RUNTIME_DIR` set put the socket at `/run/user/<uid>/herdr-core/default.sock`?
2. **hc terminal contract.** Do `terminal.run`, `terminal.send` (with `force`), `terminal.keys`, `terminal.read`, `terminal.attach`
   and `events.subscribe` behave the same on Linux as the macOS-recorded fixtures (`internal/hc/testdata`, the
   `terminal_contract_test.go`)? Is `hc update` needed for the 0.1.21 → 0.1.23 jump (obor's `MinVersion`)?
   Does the Linux core track a `Foreground` pid and name with `/proc` (the Mac uses `libproc`)?
3. **hc lifetime.** After `container machine stop`/start, does the core come back (unit enabled with linger) and what
   happens to a kept terminal (shell restart, `reason` field)? Does obor's `Core.ready` reach `NotRunning` then start it?
4. **Rex install in the guest.** Does `install.sh --user` (or the `--tarball-file` copy plus `rex server install`)
   succeed as `obor` with linger on and `XDG_RUNTIME_DIR` set? What exactly does `rex server install` write
   (`~/.config/systemd/user/rex.service`?), does it enable linger itself, and does it need polkit/sudo for that?
5. **Rex terminal blocks need a cgroup.** The binary has `creating cgroup %s`, `starting terminal without a cgroup`,
   `user.delegate`, `cgroup.subtree_control` [probe: `strings`]. Does a block start under the user manager of an
   Apple container machine (cgroup v2, delegated subtree), or fall back with a warning, or fail?
6. **Rex Fit owner.** `rex do -e <lua>` with `rex.call` is "a client that stays attached to the session"; does it work
   with no app attached? `rex api describe` on Linux vs `testdata/rex-api-19.describe.json` and the 1.0.1 entries.
7. **Rex PAM and glibc.** Personal mode should not touch PAM; confirm `rex server start` runs without `libpam0g` installed
   (the image's `libpam-systemd` brings `libpam0g` anyway).
8. **Program status on Linux.** Does Rex report agent `status` (Program Status Protocol) the same, and does hc's OSC 7501
   status arrive from `claude`, `codex` and `agy` run in a Linux terminal (task 18's live conformance per kind)?
9. **Rex licence.** Find the server's licence/EULA before obor documents it as a Linux option; none was found online.
10. **Which version to pin.** hc 0.1.23 and Rex 1.0.1 are the current stable releases (preview Rex is 1.0.2-preview.3).
    Offline guest builds need their sha256 recorded (hc manifest; Rex `blob.superlogical.com` JSON), not the install
    scripts' `latest`.

## Not verified

- Neither binary was run (an arm64 Linux ELF cannot run on this Mac, and no container machine was used). Everything about
  behaviour is from docs; `strings` only shows what the Rex binary mentions.
- I did not read herdr-core's source (the `crates/` tree) for a foreground/serve verb, so Q1 stays open.
- The Rex install script was read for flow, not exhaustively (133 KB). Rex's CLI reference was read for `server start`'s
  flags, not for `server install`'s own flags (the section is not in the page I parsed).
- Local files (`~/.local/bin/hc`, `rex`) were not run: the session's guard denies the `hc`/`rex` commands.
