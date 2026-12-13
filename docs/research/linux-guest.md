# Linux guest on this Mac: `make check` in Apple's container, and the Container Machine questions

Date 2026-12-13 · macOS 27.2.1 arm64, Apple `container` 1.7.1 (build a15b460, service running), Go 1.27.5.
The harness is `scripts/check-linux` with `scripts/Containerfile.linux` and the Makefile targets
`linux-image` and `check-linux`.

## The suite in a container

- `make linux-image` (the network, once per fingerprint) builds
  `obor-check-linux:1.27.5-<fingerprint>` from `golang:1.27.5-bookworm` — the version is go.mod's toolchain
  and the fingerprint is a hash of go.mod, go.sum, the Makefile's pinned deadcode and
  `scripts/Containerfile.linux`, so a change to any of them names a new image — plus git
  2.39.5, jq 1.6, make 4.3, procps 4.0.2 and dbus 1.14.10, a non-root user `obor` (uid 1000), and the module
  cache prefilled from go.mod (`go mod download`, plus the Makefile's pinned deadcode v0.52.0 installed into
  the same cache, which `make check`'s deadcode step reads through its file proxy offline).
  `container build` starts the builder itself when it is not running. Old images are left in place; delete
  them by hand with `container image delete <image>` (`container image list` names them).
- `make check-linux` runs `CGO_ENABLED=0 make check` in a fresh container from that image: `--network none`
  (only the loopback interface is present), as `obor` with the private HOME `/home/obor` (no `.obor` in it),
  no mounts, no published ports, no SSH agent — a copy of the current commit (`git archive HEAD`, copied in
  with `container cp` and unpacked as `obor`), never a mount of the repo. It prints the run and ends in
  `check-linux: <summary>` or `FAIL check-linux: <summary>`, and removes its container either way. With no
  image for the current fingerprint it prints the one
  `SKIP check-linux: no image (run make linux-image once, with the network)` line and exits 0, as
  `scripts/web-deps` does. The suite's own tests stub the container command; no real
  container runs there.

Run here (the image above, arm64): red, in 108 s —

```
FAIL check-linux: go test: 46 pass, 9 fail
```

`make check` inside got through build, gofmt, vet (Linux amd64+arm64 and the Windows list) and deadcode;
the failures are test failures, one package each, left for the fixes task:

| Package | First failure here |
|---|---|
| `obor/cmd/obor` | `TestPreToolUseStaleBinaryDenies`: the `bin/obor` shim under Linux bash: `versions: unbound variable` (the verified-release fallback never runs) |
| `obor/internal/app` | `TestSelfRestartEndsServeAndItsGateGroup`: a pid of the gate's process group outlived the restart |
| `obor/internal/checks` | `TestReviewGitClose`: `git` in a plain fixture commit: author identity unknown (no global gitconfig in the private HOME) |
| `obor/internal/run` | `TestGitEndsWithCtx`: the blocked git's child outlived the cancel |
| `obor/internal/selfexec` | `TestChangedFailingProbe`: a new candidate after a failed one: not changed, want changed |
| `obor/internal/setup` | `TestOborInitRefusesATooLongSocketPath`: precondition — the socket path is 81 bytes, not over 103 (`/tmp` here is short) |
| `obor/internal/sysproc` | `TestGroupSetup`: pid alive after 5 s, want false (the group kill) |
| `obor/kinds/agy/kind` | `TestSendStopsTheGroup`: its process group was not stopped |

The same run also failed `TestWebOf` (cmd/obor: the web agent's launchd label `obor.web` and plist, empty on
Linux) and `TestServeSocketPathTooLong` (cmd/obor: precondition, the socket path is 106 bytes, not over
107). The process-group failures span app, checks, run and sysproc: killing a group there does not leave
nothing behind, which a plain container's init does not reap the way the Mac's does.

## The Container Machine questions

Probe image: `debian:bookworm` (arm64) plus systemd, built like Apple's container-machine example, with
two additions the questions forced: Debian's `systemd` package ships no `/sbin/init`, so the image links
`/sbin/init` to `/lib/systemd/systemd`; and `--no-install-recommends` must still bring `libpam-systemd`
and `dbus-user-session` (below). The machine was created with `home-mount=none` and deleted afterwards
(`container machine list` empty; the probe images deleted too).

1. **Does a machine from a Debian image with systemd boot systemd as PID 1? Yes.** With
   `systemctl set-default multi-user.target`, the Apple example's masks (`dev-hugepages.mount`,
   `sys-fs-fuse-connections.mount`, `systemd-update-utmp.service`, `systemd-tmpfiles-setup.service`,
   `console-getty.service`) and an empty `/etc/machine-id`, `container machine create --home-mount none`
   booted it: `/proc/1/comm` is `systemd`, `/proc/1/cmdline` is `/sbin/init`, and
   `systemctl is-system-running` answers `running` (systemd 252.39-1~deb12u2). Without the `/sbin/init`
   link the boot fails at once: `/sbin.machine/init: exec: /sbin/init: not found` in the machine's logs.
2. **Does `systemctl --user` answer for the machine's user? Only once the user manager runs, and a
   `container machine run` exec session does not start it.** Bare, `systemctl --user is-system-running`
   fails with `Failed to connect to bus: No medium found`: there is no `/run/user/<uid>`, because no PAM
   login session starts one. Two things make it answer: the image needs `libpam-systemd` (started by hand,
   `user@<uid>.service` otherwise fails with `pam_systemd.so: cannot open shared object file` and
   `$XDG_RUNTIME_DIR is not set` in its journal), and the user needs linger
   (`sudo loginctl enable-linger <user>` starts `user@<uid>.service`, `loginctl show-user` reports
   `Linger=yes`, `State=lingering`). An exec session still has no PAM environment, so it must also set
   `XDG_RUNTIME_DIR=/run/user/<uid>` itself — with that, `systemctl --user is-system-running` answers
   `running`. The systemd work (the user-unit tasks) therefore needs linger (or a real login session) and
   must not assume an exec session carries `XDG_RUNTIME_DIR`.
3. **Does an enabled user unit survive `container machine stop` and start? Yes.** A oneshot user unit
   (`WantedBy=default.target`, `ExecStart` running a script file that appends the boot id and time to a
   log in the machine user's home) was enabled with `systemctl --user enable --now` (it ran once,
   `is-enabled` = `enabled`). After `container machine stop` and a fresh `container machine run` boot, the
   log held a second line with a new boot id and `systemctl --user status` showed the unit loaded and
   enabled, exited success on that boot. Linger and the enable symlink both persist on the machine's disk.

So a Container Machine can carry the systemd tier — with `home-mount=none`, `libpam-systemd` and
`dbus-user-session` in the image, linger enabled for its user, and `XDG_RUNTIME_DIR` set by the session
that drives it. A graphical login is still outside it.
