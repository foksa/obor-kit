# Platform layer: Linux first, Windows in view, notifications first

Owner's rules: `docs/decisions.md` (2026-12-13). Sources: `docs/research/platform-plan-fable.md` (its "Sync"
section's merged order is this plan's order) and `docs/research/platform-plan-astra.md` (its "Sync" agrees);
`docs/research/platform-inventory.md`, `docs/research/desktop-integration.md`. Windows-only work:
`docs/plan/windows-backlog.md`.

## Decided (lead, from both advisors)
- Seams now: `internal/service` (a private backend behind `Service`/`Web`), `internal/osnotify` (one `Note` with a
  typed `Target`), and one URL opener in `cmd/obor`. No `internal/platform`. `ipc`, paths, home, shell dialect,
  lock and self-exec splits go to the Windows backlog; `sysproc` comes last (one owner for six `Setpgid` copies).
- Build tags by what a file needs to compile: backends that only run a program or write a file (launchctl,
  systemctl, open, xdg-open, osascript, unit and plist text) stay untagged and are chosen by an injected `GOOS`, so
  this Mac's tests cover the Linux code. Tagged: the godbus adapter (`dbus_linux.go` + `dbus_other.go`) and
  `sysproc` (`//go:build unix` written out).
- Notifications: the desktop backend first for every terminal, the terminal's own as the one fallback, osascript
  last on macOS. macOS: obor writes a private one-use spool file (0700 dir, 0600 file, expiry) and opens
  `obor://notify?v=1&id=<nonce>`; a web page can open the link but cannot supply the text or the target. A click
  runs `obor web open --alert --target <t|a|p> <project> <id>` (plain arguments, closed kind set). Linux: D-Bus
  through godbus, the listener owned by serve.
- Linux terminal (owner 12-13): **hc first**, and Rex's server tested too. herdr is not the Linux target (its CLI
  looks abandoned: no release in two months).
- Tests: the gate adds Linux build and vet (amd64, arm64) and a `WINDOWS_PKGS` vet list that only grows. Nightly:
  `make check` in an Apple `container` (copy-in, non-root, private HOME). systemd: a Container Machine if it boots
  systemd (`home-mount=none`), else a VM. A graphical Linux login is a per-release hand check.
- Deferred: the detached scheduled-failure handoff (astra tasks 12-13): that one note stays text-only on Linux.

## Order (one worker each; O = owner)
1. Gate: Linux build and vet, both architectures; `WINDOWS_PKGS` (`Makefile`, `tests/release`).
2. `Note`, `Target`, the key; the rules build them (`internal/osnotify`, `internal/app`).
3. `web open --target`; opener by `GOOS`; opens without a manager when web answers (`cmd/obor`, `internal/help`).
4. The chain in `cmd/obor`: desktop first, the terminal's own as fallback; `port.Toast` loses its OS fallback.
- O. Owner probe of a scratch signed app (fable O-1's six questions).
5. Darwin sender: spool file, `open -g -a`, fallbacks (`internal/osnotify`).
6. The app: `macos/main.m`, URL scheme, delegate, click relay.
7. App packaging (`scripts/sign`, `tests/release`); then the owner signs.
8. godbus, pinned (`go.mod`). Owner approved 12-13, on the condition that it can be phased out easily (if a GUI app,
   e.g. Electrobun, takes notifications over): only the tagged `dbus_linux.go` adapter imports it, nothing else
   sees godbus types, and removing that file plus the go.mod line is the whole exit.
9. Guest harness on `container`; the three Container Machine questions (`scripts/`, `Makefile`).
10. First Linux run: failures and fixes, else follow-ups.
11. Linux sender: bus rules untagged, the adapter tagged; serve starts and closes the listener.
12. Service state ("could not ask" blocks mutations), backend interface, launchd behind it (`internal/service`).
13. Status and view: neutral backend/state/pid fields, `launchd` kept (`cmd/obor`, `internal/view`).
14. The other callers: install, init, start, stop, uninstall, kind switch, followers (`cmd/obor`, `internal/setup`).
15. systemd: unit text and state on captured output (`internal/service`).
16. systemd: driver, activation, Linux integration test (`internal/service`, `cmd/obor`).
17. Linux install: launcher entry, icon, README steps.
18. Terminal and agent probe in the guest: hc (a Linux build, the terminal contract, core lifetime under a unit),
    then Rex's server; live conformance per kind.
19. `sysproc`: the leaf, treescan exception, `project` and `agents` moved.
20. The kinds' copies through the agents runner; `WINDOWS_PKGS` grows.
21. `sha256sum` where `shasum` is absent.

Task 12 has no dependency and fills an idle lane from the start. Acceptance (astra §1, its lines 187-192): after 7
on macOS, after 11 on Linux.
