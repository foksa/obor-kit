# macOS 27 Background Activity Banners and Duplicate Login Items

**Question:** On macOS 27, obor installs one `launchd` LaunchAgent per project (`~/Library/LaunchAgents/obor.serve.<project>.plist`) plus `obor.web.plist`, each running `~/.obor/kit/bin/obor` (a bash shim behind a symlink replaced on every install, execing an ad-hoc-signed Go binary). After an install, starting obor in one project triggered ~5 `"App Background Activity: 'obor' can run in the background"` banners at once, and **System Settings > Login Items & Extensions** shows 8 identical `"obor"` rows. What is the clean macOS fix (not a per-project launcher workaround), and what does each design cost in obor and the release process?

---

## Recommendation

**Build a single machine-level supervisor (`obor daemon`) behind ONE `launchd` LaunchAgent (`obor.daemon.plist`) whose `ProgramArguments[0]` is a real Mach-O binary at a stable path (not the bash shim behind `~/.obor/kit`), and keep Developer ID signing / `SMAppService` as an explicit Phase 2 decision gated by one empirical check.**

Concretely, split the work into two clean layers that compose (zero throwaway work):

1. **Phase 1 (do now — fixes architecture, kills Symptom 2 completely, eliminates N× banner storms and per-project `launchctl` churn):**
   - Replace the N+1 LaunchAgents (`obor.serve.<project>` + `obor.web`) with **one** user LaunchAgent per machine (`~/Library/LaunchAgents/obor.daemon.plist`) running `obor daemon`.
   - `obor daemon` supervises each enabled project's `obor serve` **and** `obor web` as ordinary child processes — preserving obor's one-process-per-project isolation (`serve.flock`, `serve.sock`, `serve.log`, per-project `WorkingDirectory`, `PATH`, terminal env, independent restarts) and `obor web`'s separate process.
   - `obor init`, `obor start`, `obor stop`, `obor serve install/uninstall/restart`, `obor lead` terminal switches, and `obor uninstall` talk to the supervisor (Unix socket + `~/.obor/services.json`) and **never** touch `~/Library/LaunchAgents` or call `launchctl` per project.
   - Point `obor.daemon.plist`'s `ProgramArguments[0]` at a stable Mach-O path (e.g. `~/.obor/bin/obor`, updated in place by `install.sh`, with `OBOR_PLUGIN_ROOT=~/.obor/kit` in `EnvironmentVariables`) rather than the symlinked bash script `~/.obor/kit/bin/obor`. Child `obor serve` / `obor web` processes follow new releases via the supervisor (zero `launchd` respawns); `obor daemon` itself re-execs in place only when idle (or on reboot / explicit `obor daemon restart`).
   - **Cost:** ~300–450 lines of new supervisor code, minus ~350 lines of deleted per-project/web launchd plumbing (`internal/service`, `cmd/obor/service.go`). **Zero** change to `CGO_ENABLED=0`, static binaries, or `make release` / `make ship`.
   - **Result:** 8 identical `"obor"` rows → **1 row** forever. All per-project lifecycle banners → **0**. Upgrade burst of ~5 banners → **0** during normal upgrades (or at most **1** after a reboot/daemon upgrade on macOS 27 if BTM re-notifies on unsigned binary `cdhash` changes).

2. **Phase 2 (optional, choose only if the remaining single row's identity or a 1-per-upgrade/reboot banner still bothers you, or when distributing to external macOS users):**
   - **Phase 2A — Developer ID signing + notarization of the bare macOS Go binary (`obor`):** Adds $99/yr Apple Developer Program + `codesign`/`notarytool` in `make release`. Because Phase 1 already put a real Mach-O binary at a stable `ProgramArguments[0]`, BTM gets a cryptographic **Team ID + Designated Requirement** across upgrades: **0 banners on upgrade/reboot**, and the single System Settings row displays your verified Developer Name instead of an unidentified `"obor"` script. Keeps `CGO_ENABLED=0`, no Swift, no `.app` bundle, same `curl | sh` install.
   - **Phase 2B — Minimal headless `Obor.app` bundle + `SMAppService` (plus Developer ID + stapled notarization):** The textbook Apple macOS 13–27 packaging. Replaces `~/Library/LaunchAgents/obor.daemon.plist` with `Obor.app/Contents/Library/LaunchAgents/io.obor.daemon.plist` registered via `SMAppService`. Gives an `"Obor"` app name + icon in System Settings, offline-stapled notarization, and zero legacy plists. **Only worth the build/packaging complexity** (tiny Swift/Obj-C helper, `.app` distribution into `~/Applications` or `/Applications`, updated `install.sh` + `tests/release`) if obor ships broadly to external macOS users, grows a menu-bar companion, or a future macOS restricts legacy `~/Library/LaunchAgents/`.

**Why Phase 1 comes first regardless of Phase 2:** Apple's `SMAppService` requires static plists sealed inside the signed `.app` bundle at build time — per-project plists cannot be written inside a signed bundle. Even the full Apple-blessed `SMAppService` path **forces a single machine-level supervisor**. Building Phase 1 first solves the root architectural mismatch today and makes Phase 2A or 2B a pure packaging/signing step later.

---

## Root Cause Analysis (Code + macOS BTM)

Two independent problems in obor's current design combine to produce both symptoms:

### 1. N+1 Legacy LaunchAgents + Churn on Project Lifecycle
- `internal/service/service.go:60-65` writes one `~/Library/LaunchAgents/obor.serve.<Name>.plist` per project, and `internal/service/service.go:373-381` writes `~/Library/LaunchAgents/obor.web.plist` per machine — both with `RunAtLoad = true` and `KeepAlive = true` (`internal/service/service.go:220-223`).
- `obor stop` boots out and **deletes** the project's plist (`cmd/obor/sleep.go:522-542`), and `obor start` **re-writes and `bootstrap`s** it (`cmd/obor/sleep.go:236-251`). Terminal kind-switching (`cmd/obor/kindswitch.go:174-215`) also uninstalls and re-installs the plist. Every stop/start looks to macOS Background Task Management (`backgroundtaskmanagementd`, BTM) like a fresh legacy agent registration.
- `obor serve` also installs `obor.web` on startup if unloaded (`cmd/obor/serve.go:110-112`, `cmd/obor/service.go:50-66`).

### 2. Unsigned Bash Shim Behind a Moving Symlink, Execing an Ad-Hoc Versioned Binary
- Every plist's `ProgramArguments[0]` is `<kit>/bin/obor` (`internal/service/service.go:246,389`), where `<kit>` comes from `project.KitRoot(env)` (`cmd/obor/service.go:24,31`, `internal/project/project.go:279-288`) → `OBOR_PLUGIN_ROOT` exported by `bin/obor:9-21`. For every non-self-hosted project, that is `~/.obor/kit/bin/obor`. *(For `obor-kit` itself, self-hosting at `bin/obor:40-48` puts `<obor-kit-checkout>/bin/obor` in its plist.)*
- `bin/obor` is a bash script (`bin/obor:1`) — **no Mach-O code signature, no Bundle ID, no Team ID**.
- On every `install.sh` run, `~/.obor/kit` is atomically swapped from `~/.obor/kits/v<old>` to `~/.obor/kits/v<new>` (`install.sh:124-135`). That changes the resolved realpath and inode of `ProgramArguments[0]` for **every** installed obor LaunchAgent at once.
- The Go binary `bin/obor` execs (`~/.obor/bin/obor-<ver>-darwin-arm64`, `bin/obor:70-75,463-465`) is built with `CGO_ENABLED=0` and `-ldflags "-s -w"` (`Makefile:54,334`): ad-hoc linker-signed, no Team ID, and a new path on every version.
- Within 30 s of `install.sh`, `internal/selfexec` (`cmd/obor/serve.go:122`, `cmd/obor/web.go:84-87`, `internal/selfexec/selfexec.go:95-125`) sees the new binary on every running launchd `obor serve` and `obor web`. Because `launchd` owns their PID, each process **exits 0** (`cmd/obor/service.go:224-228`, `cmd/obor/web.go:106-110`) so `launchd`'s `KeepAlive` respawns it through the newly pointed `~/.obor/kit/bin/obor`.

### How This Causes Both Symptoms on macOS
- **Symptom (2) — 8 identical `"obor"` rows:** BTM groups legacy LaunchAgents in System Settings only when they share a verified **Developer Team ID** (`Developer Name`) or a valid **`AssociatedBundleIdentifiers`** pointing to a signed `.app` bundle with the same Team ID. An unsigned script has `Team Identifier = (null)` and `Parent Identifier = (null)`, so BTM cannot collapse the plists into one row; each plist gets its own top-level row titled with the basename of `ProgramArguments[0]` (`"obor"`), never the plist `Label`. Seven projects + `obor.web` (or stale entries from stopped/renamed projects) = 8 identical `"obor"` rows.
- **Symptom (1) — ~5 banners at once after install + start:** When `install.sh` swaps `~/.obor/kit` and the ~4 running `obor.serve.*` agents + `obor.web` exit and are respawned by `launchd` (combined with `obor start` writing/bootstrapping one project's plist), BTM re-evaluates each legacy agent whose resolved executable/bookmark changed without a Team ID to prove continuity, firing one `"App Background Activity: 'obor' can run in the background"` banner per agent (~5 at once).

### What Could Not Be Verified (Hard-Limit Caveats)
Because `sfltool`, `log show`, `launchctl`, and `codesign` probes were prohibited:
1. Whether macOS 27 fires the ~5 banners strictly on the `~/.obor/kit` symlink swap + `launchd` respawn, on `obor start`'s `bootout`/`bootstrap`, or on both.
2. Whether macOS 27 fires 0 or 1 banner when a **single** LaunchAgent's ad-hoc-signed Mach-O binary at a stable path is replaced in place (and the process uses `syscall.Exec` vs rebooting).
3. Whether any of the 8 `"obor"` rows are already-deleted ghost entries in the BTM database (recoverable only by reboot or `sudo sfltool resetbtm`).

The single read-only probe at the bottom of this document answers (1) and (3) before implementation; testing one upgrade after Phase 1 answers (2).

---

## Comparison of macOS Design Options

| Option | Fixes 8 rows? | Fixes upgrade banner burst? | Fixes per-project `start`/`stop` banners? | Display in System Settings | Cost in obor design | Cost in release process |
|---|---|---|---|---|---|---|
| **1. Single supervisor LaunchAgent (`obor daemon`) + stable Mach-O path** | **Yes** (8 → 1) | **Mostly/Yes** (N+1 → 0 during live upgrade; 0 or 1 on reboot/daemon upgrade) | **Yes** (0 `launchctl` calls per project) | 1 row: `"obor"` (unidentified developer) | Medium, net simplification: replaces per-project/web launchd plumbing with ~350 LoC supervisor | **None** (`CGO_ENABLED=0`, same 4 binaries, offline `make release`) |
| **2A. Phase 1 + Developer ID signing & notarization (bare Go binary)** | **Yes** (1 row) | **Yes** (0 banners: Team ID + DR continuity) | **Yes** | 1 row: `<Developer Name>` (verified) | Low on top of Phase 1 (`install.sh` puts signed binary at `~/.obor/bin/obor`) | **$99/yr Apple Developer**, `codesign` + `notarytool` (network + credentials in `make release`, ~1–2 min/release); bare binaries cannot be stapled (fine for `curl \| sh`) |
| **2B. Phase 1 + Minimal `Obor.app` + `SMAppService` + Developer ID** | **Yes** (1 row) | **Yes** (0 banners; zero legacy plists) | **Yes** | 1 row: `"Obor"` + app icon + `<Developer Name>` | High: breaks pure-Go single binary on macOS (needs tiny Swift/Obj-C helper for `SMAppService`), `.app` layout in `~/Applications` or `/Applications`, dev self-hosting split | High: everything in 2A + `.app` bundle archive/DMG/PKG, stapling, `install.sh` & `tests/release` rework |
| **3. Developer ID signing alone (keep N+1 plists, swap shim for binary)** | **Partially** (groups under Developer Name, but still N+1 legacy agents underneath) | **Mostly** (on upgrades), **NO** on `obor init`/`start`/`stop` (new/removed plists still hit BTM) | **No** (`obor stop` deletes plist, `obor start` re-bootstraps) | 1 grouped developer row hiding N+1 agents | Still keeps all N+1 plist debt (`UninstallLast`, rename blocker, name collisions) | Same $99/yr + `codesign`/`notarytool` cost as 2A, without fixing the architecture |
| **4. `launchd` plist tweaks alone (`Label`, `Program`, `AssociatedBundleIdentifiers`, `BundleProgram`)** | **No** | **No** | **No** | Unchanged (8 `"obor"` rows) | Dead end (details below) | None |

### Why `launchd`-Only Features Don't Work
- **`Label`:** Used only by `launchd`/`launchctl`; BTM ignores it for System Settings row titles.
- **`AssociatedBundleIdentifiers`:** BTM enforces that the referenced bundle exists in LaunchServices **and** that the executable in `ProgramArguments[0]` is signed with the **exact same Developer Team ID** as that bundle. Without a Developer-ID-signed `.app` and Mach-O binary, BTM rejects/ignores the key.
- **`BundleProgram`:** Valid only inside an `.app`'s `Contents/Library/LaunchAgents/` registered via `SMAppService`, not in loose `~/Library/LaunchAgents/*.plist` files.
- **`Program` vs `ProgramArguments[0]`:** BTM inspects the executable path (`Program`, or `ProgramArguments[0]` when `Program` is absent), not `argv[0]`, and even renaming `argv[0]` would be the rejected per-project label hack without fixing cardinality or banners.
- **`Sockets` (on-demand activation):** Good optional enhancement for a single supervisor (socket-activate `obor daemon` on `~/.obor/daemon.sock` instead of or alongside `RunAtLoad`), but does nothing for N+1 plists or BTM banners.

---

## How Other macOS CLI / Per-Project Daemon Tools Handle This

1. **Homebrew services (`brew services`):** Writes one legacy plist per formula (`~/Library/LaunchAgents/homebrew.mxcl.<name>.plist`) pointing at `/opt/homebrew/opt/<name>/bin/<binary>`. It suffers from the **exact same BTM friction** (unidentified-developer rows, banners on install/upgrade, ghost entries after uninstall). It only avoids obor's "8 identical rows" symptom by accident because each formula has a different executable name (`postgres`, `redis-server`, `nginx`). **Takeaway:** Per-instance legacy LaunchAgents do not scale when running N instances of the same tool.
2. **Docker Desktop & OrbStack:** Ship a single Developer-ID-signed, notarized `.app` bundle with **one** machine-level background daemon (`SMAppService` / bundled helper). All per-project Compose stacks, containers, and Linux VMs are managed internally by that single supervisor — never separate LaunchAgents. **1 row** in System Settings, zero per-project banners.
3. **Tailscale:** Ships two tiers: the signed/notarized `Tailscale.app` (Network/System Extension + `SMAppService`, **1 row**), and a headless CLI/Homebrew `tailscaled` (**1** `LaunchDaemon` for the whole machine). Never per-target plists.
4. **Ollama:** Same split: signed/notarized `Ollama.app` (single embedded agent/menu-bar app spawning `ollama serve`, **1 row**), or Homebrew's single `homebrew.mxcl.ollama.plist` pointing directly at the Mach-O Go binary (no bash shim, **1 row**, though unsigned).
5. **Colima / Lima:** Creates **zero** per-project LaunchAgents. `colima start <profile>` / `limactl start <instance>` spawns detached per-profile host processes directly; users who want login auto-start run **one** `brew services start colima` agent for the whole tool.

**Universal pattern:** No well-behaved macOS developer tool registers one LaunchAgent per project. Every tool that supervises multiple per-project daemons puts **at most one** entry in `launchd`/BTM and owns per-project process supervision itself.

---

## Why Phase 1 Fits obor's Rules (`AGENTS.md` / `docs/decisions.md`)

- **Simpler, not more complex (delete with replacement):** `internal/service/service.go` (694 lines) and `cmd/obor/service.go` (238 lines) currently carry significant complexity purely to juggle N+1 plists: `Service.owner()` name-collision checks (`internal/service/service.go:438-454`), `ServePlists` + `Web.UninstallLast` (`internal/service/service.go:640-658`), `webAtServeStart` (`cmd/obor/service.go:50-66`), `installWeb` (`cmd/obor/service.go:72-77`), and `obor setup rename`'s plist refusal (`internal/setup/rename.go:76`). All of that deletes cleanly.
- **Structure debt paid down:**
  - Two projects with the same basename stop colliding (the supervisor keys projects by canonical `Root`, not `obor.serve.<Name>.plist`).
  - `obor setup rename` works even while serve is running.
  - `obor status` stops shelling out to `launchctl print` twice (`cmd/obor/status.go:114-147`).
  - Linux `systemd --user` (`internal/service/service.go:23`) becomes one unit (`obor-daemon.service`) instead of N+1.
- **Core architecture untouched:** Each project still runs its own isolated `obor serve` process (`docs/module-map.md:3`: one app/SQLite writer per project, own `serve.flock`/`serve.sock`/`serve.log`, own `WorkingDirectory` and terminal env), and `obor web` still runs in its own process (`cmd/obor/web.go:3-4`).
- **Stays pure Go (`CGO_ENABLED=0`), static binary, agent-neutral, zero new dependencies.**

---

## Risks and Subtle Traps to Design Around

1. **Supervisor self-upgrade vs active merge gates (`syscall.Exec` trap):**
   - If `obor daemon` naively calls `syscall.Exec` while child `obor serve` processes are running, the new `obor daemon` loses its in-memory child handles and would race with running children on `serve.flock`.
   - **Clean rule:** Child `obor serve` and `obor web` processes keep their existing `selfexec` idle-aware exit-0 behavior (`internal/app/follow.go`, `cmd/obor/web.go:84-110`); when a child exits 0, the **supervisor** respawns it on `<project.kit>`'s current binary (zero `launchd` involvement, zero active gates interrupted). The supervisor itself is intentionally tiny/stable and upgrades only when explicitly requested (`obor daemon restart`), at reboot, or when **zero** children are running (or by gracefully draining idle children once all projects are idle, then `syscall.Exec`ing itself).
2. **`obor-kit` self-hosting (`dist/obor` vs `~/.obor/kit`):**
   - Today `bin/obor:40-48` self-hosts inside `obor-kit`, so `obor-kit`'s serve uses `<obor-kit>/dist/obor` while other projects use `~/.obor/kit` (`~/.obor/bin/obor-<ver>-...`).
   - **Clean rule:** Each project entry in `~/.obor/services.json` records its `kit` path (same `project.KitRoot(env)` as today). The supervisor spawns `<candidate(entry.kit)>` with `OBOR_PLUGIN_ROOT=<entry.kit>` (not the bash shim, or `<entry.kit>/bin/obor` if a project uses a dev build — child processes are invisible to BTM because `launchd` only inspects `obor.daemon.plist`'s `ProgramArguments[0]`). Rebuilding `dist/obor` in `obor-kit` restarts only `obor-kit`'s child `obor serve`, never the supervisor or other projects.
3. **Log rotation (`RotateServeLog`):**
   - `internal/service/service.go:103-131` relies on `launchd` opening `serve.log` with `O_APPEND` so in-place truncate works. The supervisor must open each child's `.obor/state/logs/serve.log` directly with `os.O_CREATE|os.O_WRONLY|os.O_APPEND` and pass the `*os.File` as `cmd.Stdout`/`cmd.Stderr` (no pipes), closing the parent's fd after `cmd.Start()`. That preserves `RotateServeLog` identically and keeps `obor daemon` memory/CPU near zero.
4. **Crash backoff and process groups:**
   - Replace `launchd`'s `ThrottleInterval` with simple exponential backoff (e.g., 1 s → 2 s → 5 s → 10 s, reset after 30 s uptime) per child, and stop children with `SIGTERM` → wait up to 20 s (matching `launchd`'s `ExitTimeOut`, `internal/service/service.go:666`) → `SIGKILL`.
5. **macOS 27 `obor.daemon` binary path & `install.sh`:**
   - Have `install.sh` maintain a stable, non-symlinked (or hardlinked/copied) Mach-O path for the current release binary, e.g. `~/.obor/bin/obor-current` (atomic `cp` + `mv`, replaced in place on `install.sh` — **not** a symlink through `~/.obor/kit`), and point `obor.daemon.plist` at `["~/.obor/bin/obor-current", "daemon"]` with `OBOR_PLUGIN_ROOT=~/.obor/kit` in `EnvironmentVariables`.
   - Why this matters: (a) drops the bash script from `ProgramArguments[0]`, (b) drops the moving `~/.obor/kit` symlink from `ProgramArguments[0]`, and (c) makes Phase 2A (signing the Go binary) drop straight in with zero plist changes.
6. **One-time migration of existing 8 plists:**
   - Legacy `obor.serve.*.plist` and `obor.web.plist` must be imported (reading `WorkingDirectory`, `Kit`, `PATH`, and terminal `Env`), booted out, and deleted once when `obor daemon` installs. Because BTM sometimes retains ghost UI rows for deleted legacy plists until reboot, document that in the upgrade guide (`docs/UPGRADE-v<x.y>.md`).

---

## Single Read-Only Owner Probe (Before Deciding Phase 2)

Run this **once** (read-only; loads, rewrites, and resets **nothing**; one `sudo` prompt only for `dumpbtm`, zero banners):

```sh
sudo sfltool dumpbtm | awk '/obor/ { p=15 } p>0 { print; p-- }'
log show --last 24h --style compact --predicate 'process IN {"backgroundtaskmanagementd","BackgroundTaskManagementAgent"}' | grep -i -E 'obor|legacy|notif|banner' | tail -n 60
```

What to read from the output:
1. **`dumpbtm`:** Count how many `obor` items exist vs `ls ~/Library/LaunchAgents/obor.*.plist` (tells you if any of the 8 rows are already ghosts), and check `Executable Path` / `URL` (confirms whether BTM resolved `~/.obor/kit/bin/obor` to `~/.obor/kits/v<tag>/bin/obor`).
2. **`log show`:** Confirms the exact macOS 27 trigger during the ~5-banner burst (symlink target change on respawn vs `bootstrap`).

After Phase 1 ships, one normal `make ship` + one reboot tells you empirically whether macOS 27 shows 0 banners or 1 banner for the single ad-hoc binary — which decides whether Phase 2A ($99/yr Developer ID signing) is worth adding.

---

## Concrete Plan (Phase 1 — Task Breakdown & Interface Sketch)

### State & Socket Layout (`~/.obor/`)
- **`~/.obor/services.json`** (atomic write under `~/.obor/services.lock`, parallel to `internal/project/projects.go`):
  ```json
  {
    "projects": {
      "/abs/path/to/repo": {
        "name": "obor-kit",
        "kit": "/abs/path/to/kit",
        "path": "/sanitized/PATH",
        "env": [{"name": "HERDR_SOCKET_PATH", "value": "..."}],
        "enabled": true
      }
    },
    "web": {
      "kit": "/Users/me/.obor/kit",
      "path": "/sanitized/PATH",
      "env": [{"name": "HERDR_SOCKET_PATH", "value": "..."}]
    }
  }
  ```
- **`~/.obor/daemon.sock`**: line-delimited JSON RPC (same tiny pattern as `internal/app/wire`):
  - `enable {root, name, kit, path, env}` → persists + starts (or updates env and restarts if changed) + starts `web` if not running.
  - `disable {root}` → marks `enabled: false` + stops child `serve` (SIGTERM → wait → SIGKILL) + stops `web` if no enabled project remains.
  - `restart {root}` → rotates `serve.log`, stops child `serve`, respawns it.
  - `status` → returns supervisor PID, `web` PID/running, and per-root `{pid, running, enabled, restarts}`.
  - `reload` / `stop` → re-reads `services.json` or gracefully shuts down all children and exits (for `obor daemon uninstall` / `launchd` `SIGTERM`).
- **`~/Library/LaunchAgents/obor.daemon.plist`** (the **only** plist obor ever writes on darwin):
  - `Label`: `obor.daemon`
  - `ProgramArguments`: `["~/.obor/bin/obor-current", "daemon"]`
  - `WorkingDirectory`: `$HOME`
  - `RunAtLoad`: `true`, `KeepAlive`: `true`
  - `StandardOutPath` / `StandardErrorPath`: `~/.obor/daemon.log`
  - `EnvironmentVariables`: `OBOR_PLUGIN_ROOT=~/.obor/kit` (minimal; per-project `PATH`/env live in `services.json`)

### Suggested Task Breakdown
1. **T1 — Stable binary copy in `install.sh`:** After `install.sh:75-90` verifies the fetched release binary, atomically install it at `~/.obor/bin/obor-current` (copy + `mv`, no symlink through `~/.obor/kit`), plus `tests/release` coverage.
2. **T2 — `internal/supervisor` (new adapter package, `docs/module-map.md`):** Desired-state store (`services.json`), child process manager (per-project `obor serve` + machine `obor web`, direct `O_APPEND` log files, crash backoff, graceful `SIGTERM`→`SIGKILL`), and Unix socket server/client (`daemon.sock`). Unit-tested with a fake child spawner (no real `launchd`, no real `git`).
3. **T3 — Simplify `internal/service` to one `Daemon` LaunchAgent + legacy migration:** Replace `Service` and `Web` types with a single `Daemon` (`obor.daemon.plist`, `Install`, `Uninstall`, `Restart`, `PID`, `Current`), plus a one-time `MigrateLegacy` helper that reads existing `obor.serve.*.plist` + `obor.web.plist` into `services.json`, boots them out, and removes them. Delete `Service`, `Web`, `ServePlists`, `UninstallLast`, and their old tests.
4. **T4 — Wire `cmd/obor` (`daemon`, `serve`, `sleep`, `kindswitch`, `setup`, `status`, `uninstall`, `rename`):**
   - Add `obor daemon` (hidden/system subcommand + `obor daemon install|uninstall|restart|status`).
   - Route `obor serve install|uninstall|restart`, `obor start`, `obor stop`, `obor init`, `obor uninstall`, and `cmd/obor/kindswitch.go` through `supervisor` (ensuring `obor.daemon` is installed on first `install`/`start`/`init`, running one-time legacy migration if legacy plists exist).
   - Update `cmd/obor/serve.go` (`serveRestarter`) and `cmd/obor/web.go` so supervised processes exit 0 for the supervisor to respawn (detecting supervisor via env var e.g. `OBOR_SUPERVISED=1` instead of calling `launchctl print`!).
   - Delete `webAtServeStart`, `installWeb`, and `internal/setup/rename.go:76`'s LaunchAgent refusal; update `cmd/obor/status.go` to read `daemon.sock` instead of `launchctl print`.
   - Update `docs/design.md` ("launchd (darwin)") and `docs/UPGRADE-v<x.y>.md`.

### Phase 2 (Deferred Until Post-Phase-1 Probe)
- **If Phase 1 still produces 1 banner on release/reboot (or verified Developer Name is wanted):** Add **Phase 2A** — sign + notarize the darwin binaries in `Makefile` / `scripts/release` with Developer ID Application cert; no change to `obor.daemon.plist` or `internal/supervisor` needed.
- **If shipping to wider macOS audience or macOS 28+ restricts legacy `~/Library/LaunchAgents/`:** Add **Phase 2B** — wrap `obor` + a ~30-line Swift `SMAppService` helper in a headless `Obor.app` bundle containing `Contents/Library/LaunchAgents/io.obor.daemon.plist`, signed and stapled. `internal/supervisor` stays completely unchanged.
