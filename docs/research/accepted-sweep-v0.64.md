# The sweep of `docs/accepted.md` from the v0.64.0 deep dives

Two reports' sections, kept as written on 2026-12-18 at `a2ce9f60e`. Their line numbers are from that commit: find a line by its
RV or DD name. Not verified, except the lines `docs/research/v0.64.0-fix-plan.md` section 2 names (RV-299 #2, T-2062 and RV-408 #1 are
deleted since). Check each against the code before a fix or a deletion.

## From gemini

Checked `docs/accepted.md` (lines 8–170) against current `staging` (`a2ce9f60e`):

### FIXED (delete)
- **Line 17 (`RV-123 #3`):** `scripts/ship` parsing `obor projects` with `awk` — fixed in `98512d6ef` (T-2250, pure shell suffix match in `scripts/ship:198-206`).
- **Lines 124–126 (`T-2062`):** serve restart ending open `agent.waiting` facts and starting a new `since` — fixed in `d6c162f8f` (T-2278, `heldWaits` in `internal/app/blocked.go:267-270, 362-364`).

### GONE (delete)
- **Line 167 (`RV-426 #3`):** rerunning `make ship` for `v0.63.0` (missing `--names`) — `v0.63.0` is shipped and never re-shipped; every release since has `--names`.
- **Line 168 (`RV-428`):** unreleased `T-2255` build's `asks: …` reason — never released and absent from logs.

### CHEAP (candidates for fix wave, grouped by file)
- **`internal/app/`:**
  - `internal/app/quiet.go` — **Line 169 (`RV-431`):** include replayed wait's recorded start in morning summary when terminal returns after quiet end (~10–25 lines).
  - `internal/app/sessiondelete.go` — **Line 143 (`DD-v0.55.0 M4`):** exclude kinds without delete in `sessionsToDelete` using the same test as `deleteSession` (~5–10 lines).
  - `internal/app/sessiondelete.go` — **Lines 107–112 (`DD-v0.53.0 agy F2`):** settle role `session.delete` for `opt.Gone` before deleting (~15 lines).
  - `internal/app/` — **Line 101 (`v0.50.0 r2 N1`):** raise one needs-you per project at config load when custom kind args lack permission flags (~15 lines).
- **`internal/config/models.go` & `internal/setup/`:**
  - `internal/config/models.go` — **Line 99 (`v0.50.0 r2 O-F3`):** WARN when project `.codex/config.toml` sets `approval_policy` other than `never` (~4 lines).
  - `internal/config/models.go` / `internal/setup/` — **Line 100 (`v0.50.0 r2 S3b/S3d`):** WARN when `local.json` shadows seeded args or agy `--settings` lacks `agentMode` (~11 lines).
- **`kinds/agy/kind/kind.go`:**
  - **Line 97 (`v0.50.0 r2 S4`):** key agy settings file by agent name instead of dir hash (~15 lines + retired list entry).
  - **Line 98 (`v0.50.0 r2 S6`):** refuse an agy model ref that is no slug, label, or slug prefix when `--help` cache is cold (~10 lines).
- **`internal/terminal/terminal.go` & `cmd/obor/service.go`:**
  - **Line 170 (`RV-432`):** carry `HERDR_CONFIG_PATH` into the `herdr` serve job (~10–25 lines).
- **`internal/service/launchd.go`:**
  - **Line 152 (`RV-403`):** unload a lingering loaded `obor.web` job on retry / adjust the recovery hint (~4–8 lines).
- **`internal/launch/launch.go`:**
  - **Line 119 (`DD-v0.53.0 agy F7`):** plain `obor restart` after session delete when pane runs an unrecorded session (~3 lines).
- **`internal/project/worktree.go`, `internal/checks/lane.go`, `internal/app/move.go`:**
  - **Line 73 (`RV-276` / `DD-v0.47.1 B F2.4`):** update lane row base on move, detect hand merge, keep `WithLinks` reconcile error (~5 lines each).
- **`scripts/release-lib.sh`:**
  - **Line 145 (`RV-393 #2`):** move `build_done`'s notes/guide check into `main_neutral` (~10–20 lines; simplifies by removing duplicate).
- **`scripts/check-linux`:**
  - **Line 157 (`RV-408 #1`):** fingerprint from `HEAD` (or refuse dirty mismatch) so image matches archived code (~10–25 lines).
- **`scripts/web-deps`:**
  - **Line 153 (`RV-404 #1`):** normalize relative `PLAYWRIGHT_BROWSERS_PATH` to absolute once (~15–30 lines).
- **`web/src/manifest.json`:**
  - **Line 151 (`RV-400 #3`):** let Vite resolve the 512 px manifest icon (~10–25 lines).
- **`tests/conformance/live_agy.go`:**
  - **Line 105 (`RV-371`):** assert `edit_file` transcript call and order in `AG-L20` (~10 lines).
- **`internal/herdr/`:**
  - **Line 10 (`RV-151`):** version check for `launch_pending` omission (~10 lines).
- **`kinds/pi/kind/kind.go`:**
  - **Line 85 (`RV-291`):** skip value-taking options in `sessionFlag` (~15 lines).
- **`internal/app/quiet.go` / `internal/settings/`:**
  - **Line 161 (`RV-417 #1`):** log dropped quiet summary when `.obor/config.json` is unreadable (~15–30 lines).

### KEEP
All remaining lines in `docs/accepted.md` remain true, by design, or carry low likelihood with 25–150+ line fix costs (including `RV-162`, `RV-161`, `RV-149`, `RV-141`, `RV-139`, `RV-131`, `RV-126`, `RV-119`, `RV-118`, `RV-108`, `RV-106`, `RV-104`, `RV-103`, `RV-102`, `RV-101`, `RV-100`, `RV-98`, `RV-93`, `RV-92`, `RV-89`, `RV-87`, `RV-86`, `RV-84`, `RV-68`, `RV-67`, `RV-66`, `RV-65`, `RV-64`, `RV-56`, `RV-77`, `RV-187`, `RV-195`, `RV-210`, `RV-214`, `RV-236`, `RV-239`, `RV-240`, `RV-244`, `RV-250`, `DD-v0.44.1 B1`, `RV-254`, `RV-257`, `RV-260`, `RV-276 F3`, `RV-280`, `RV-286`, `DD-v0.48.0`, `RV-289`, `DD-v0.48.1`, `backlog sweep 11-30`, `RV-293`, `RV-296`, `RV-297`, `RV-299`, `RV-335`, `RV-359`, `RV-366`, `RV-376`, `DD-v0.53.0 F3/F5/F8`, `RV-377`, `RV-379`, `DD-v0.54.0`, `RV-381`, `DD-v0.55.0 M7`, `DD-v0.56.0 M8`, `RV-398`, `RV-406`, `RV-407`, `RV-412`, `RV-413`, `RV-423`, `RV-424`, `RV-426 #1`).

## From opus

**Partial.** I checked that every file the list names still exists, and read in full only the lines about files this release
changed. The other lines were not checked against the code; they need a sweep of their own.

- **FIXED**, line 96 (RV-299 #2, a second toast after a serve restart): `9d207114b` (T-2252) matches a replayed wait, and
  `internal/app/blocked_test.go:354` pins one toast. Its `restartRig` is gone as well.
- **FIXED**, line 157 (RV-408 #1, check-linux archives HEAD): `1de3a55e1` (T-2193) copies the working tree.
- **CHEAP**, with the notifier's files (F3): line 127 (RV-377 #1), the timeout half only, `mods/needs-you-telegram/telegram.ts:57`,
  1 to 2 lines. The loop itself: KEEP, 40 to 90 lines.
- **Decide with API 1:** lines 138-141 (DD-v0.54.0 F3), the store id on `joined`.
- **KEEP:** lines 29, 70, 152, 156, 169, 170. The release did not touch their causes, and their costs stand.
