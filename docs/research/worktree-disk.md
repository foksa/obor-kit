# Worktree disk use: where it goes and what to cut

Question (owner via lead, 2026-12-15): obor's worktrees take ~25 GB (APFS, disk 87% full). Where does it go, and which
options save how much at what complexity. Read-only investigation; nothing in any project was changed. Units: GiB
(`du -sk` / 1048576) unless a column says GB (1e9).

## Answer

1. **The real allocation is ~18.6 GiB, not 22.9 GiB.** `du` counts APFS clones at full size. Only the two bun projects
   (axis-alies, lit-site-manager) have clones; every npm project is fully allocated.
2. **~63% of it is `node_modules`, one full copy per worktree** (npm projects: litrpg-site, tunnel-game, foksa-dev,
   multiply-game, city-defender). The rest is git-tracked checkout (one copy per worktree) and ignored build output/data.
3. **Half the bytes sit in role and scratch worktrees, not lanes**: reviewer, deep_dive, integrator, merge,
   merge-nightly together ≈ 11.2 GiB by du against ≈ 10.6 GiB in L-01..L-04 (≈ 9 GiB vs ≈ 9 GiB real).
4. **litrpg-site, tunnel-game and multiply-game are stopped, not abandoned or crashed**: each has
   `.obor/state/stopped` (`obor stop`), which is why `obor projects` leaves them out (`internal/project/stopped.go:13-16`,
   `projects.go:11`). Their worktrees hold ≈ 10.3 GiB (all fully allocated). Last activity 5-8 days ago.
5. **Ranked options** (details below): (A) trim a stopped project's worktrees, ≈ 10 GiB, obor change small;
   (B) clone `node_modules` from the main checkout in `lanes.setup`, up to ≈ 11 GiB over all npm projects,
   config only, overlaps A; (C) remove `merge-nightly` after each nightly, ≈ 3 GiB; (D) role worktrees on demand,
   ≈ 4 GiB, hardest; (E) link axis-alies `.maps`, ≈ 1.5 GiB, config only. Do not symlink `node_modules`.

## Measuring: what is really allocated

`du` and APFS: a clone shares blocks with its source and `du` still counts each file. I measured both ways.

- **Clone-aware count** (`/private/tmp/claude-501/s/396274076553/scratchpad/alloc.py`): per regular file, the physical
  start of its first extent (`fcntl(F_LOG2PHYS_EXT)`, struct `log2phys` packed to 20 bytes) and its inode. A file whose
  extent or inode was seen before costs 0. The seen set is seeded by walking the main checkouts first, so blocks shared with a
  main checkout count 0 too (none did for npm lanes: git checkout writes new blocks, checked on `package.json` and
  `tsconfig.json`: lane and main extents differ).
- **df check** (Data volume, free KiB): `cp -c -R tunnel-game/node_modules` (635 MiB by du) took **18 MiB** of free
  space; `cp -R` of the same took ≈ 800 MiB.
- **Where the clones come from**: bun on macOS installs by clonefile. In axis-alies-wt 2.31 GB of 5.13 GB logical is
  clone-shared (node_modules 2.64 GB logical, 0.34 GB unique); in lit-site-manager-wt 1.62 of 1.98 GB. npm lanes: 0 clone-shared.

| project (wt dir) | du GiB | real GiB | node_modules (real GB) | other big items (real GB) |
|---|---|---|---|---|
| axis-alies-wt | 4.78 | 2.63 | 0.34 | `.maps` 1.64, tracked 0.48, `.logs` 0.22, `dist` 0.14 |
| litrpg-site-wt | 4.41 | 4.41 | 3.27 | tracked `public` 1.00, `.output` 0.35 |
| tunnel-game-wt | 3.48 | 3.46 | 3.18 | android `build` 0.30 (L-01), tracked 0.2 |
| foksa-dev-wt | 2.49 | 2.49 | 2.57 | small |
| multiply-game-wt | 2.37 | 2.37 | 1.53 | tracked 0.99 |
| city-defender-wt | 1.95 | 1.96 | 1.46 | tracked 0.59 |
| lit-site-manager-wt | 1.84 | 0.34 | 0.31 | small |
| obor-kit-wt | 0.51 | 0.51 | none | tracked 0.33, `dist` 0.22 |
| knight-tour-web-wt | 0.42 | 0.43 | none | tracked 0.40 |
| 7 other `-wt` dirs | ≈ 0.2 | | | not probed |
| **total** | **22.9** | **≈ 18.6** | 12.7 GB | |

(Category by path component; the probe's walk order decides which of two shared copies counts, so per-worktree
splits are approximate, the per-project totals are not.) A `.git` is shared by all worktrees of a project, so the
per-worktree cost is the checkout plus ignored files.

### By worktree kind (du, MiB; the lead's per-dir list)

| project | lanes L-01..L-0N | reviewer + deep_dive + integrator | merge | merge-nightly |
|---|---|---|---|---|
| axis-alies | 2579 | 875 | 372 | 725 (+ stray `nightly` 341) |
| litrpg-site | 1953 | 967 | 795 | 796 |
| tunnel-game | 1950 | 531 | 510 | 575 |
| foksa-dev | 1292 | 615 | 321 | 322 |
| multiply-game | 905 | 613 | 453 | 453 |
| city-defender | 1229 | 278 | 243 | 251 |
| lit-site-manager | 638 | 624 | 312 | 312 |
| obor-kit | 298 | 82 | 85 | 57 |
| **sum (GiB)** | **10.6** | **4.5** | **3.1** | **3.4** |

Reviewer, deep_dive and integrator usually carry their own `node_modules` (a lane's setup runs on them, below): litrpg
reviewer 172 MiB (none), tunnel integrator 25 MiB (none), the others a full copy.

## How obor creates and prepares worktrees

- **Lane** (`internal/setup/lane.go:42-95`, `EnsureLane` `:22`): `git worktree add --detach` through
  `project.AddWorktree` (`internal/project/worktree.go:20`), then `linkWorktree` (symlinks `lanes.links` from the root,
  `worktree.go:102` `LinkInto`), then `lanes.setup` (`lane_setup`) in the lane, marker `.obor/state/lanes/<lane>.setup`.
  Nothing is copied: `lanes.setup` is the only thing that fills the lane beyond git's checkout. Serve adds a lane that
  is missing the same way (`internal/app/laneadd.go`, `laneAddPass`), so a deleted lane comes back by itself, with a retry
  backoff and a needs-you on failure.
- **Setup runs again** when `lanes.ready` fails (`internal/checks/lane.go:481` `LaneSetup`, called from `Lane.Prepare`
  at each dispatch and from `ScratchFF.Detach`, `workflow.go:54`, for role worktrees). It runs with the inherited
  environment (`runIn` passes nil env), so a setup command can find the main checkout with
  `git rev-parse --path-format=absolute --git-common-dir`.
- **Role worktrees** (`<lanes.dir>/<role>`, `config.go:1245`): reviewer, deep_dive and integrator. Serve moves them
  (`port.Review.Detach`, `internal/app/roleworktree.go:14-27`) to the head it hands the role, and `ScratchFF.Detach`
  then runs the lane's ready/setup in them "so a role that runs targeted tests reads a worktree that would pass a lane's
  own". The launcher also adds one when a role agent starts (`internal/launch/launch.go:1216` `addWorktree`). The agent's
  cwd is that directory (`config.go:1163`).
- **merge scratch** (`<lanes.dir>/merge`): added when missing (`checks/scratch.go:827`), `lane_setup` and `check` run
  there for each gate (`runner.go:356`). **merge-nightly**: added when missing and reset to the target each night
  (`checks/nightly.go:48-58`), `lane_setup` is a nightly step (`nightly.go:108`), one run at a time by
  `.obor/state/nightly.flock` (`checks.go:10`). Why the nightly has its own worktree and not `merge` is not written down.
- **Clean**: every clean is `git clean -fd`/`-fdq` without `-x`: lane free on discard (`lane.go:386`), the scratch reset
  (`checks.go:215`), the gitIO clean (`gitio.go:404`). Ignored files are never cleaned, so `node_modules`, `.output`,
  `.maps`, `.logs`, `dist` and android `build/` stay in a lane for good. (`obor drop` frees via `Lane.Free`; nothing else
  removes a lane's files.) Measured in axis-alies-wt: `.maps` 454 MiB (L-01), 449 (L-02), 255 (L-03), 410 (merge-nightly);
  litrpg L-01: `.output` 331 MiB; tunnel L-01: android `app/build` 319 MiB; all gitignored (`git check-ignore -v`).
- **Removal that exists**: `GitPruner.RemoveTree` (`checks/prune.go:134`, `git worktree remove --force`, after the Dirt
  check says clean), used by `obor prune` (only orphans: a lane past `lanes.count`, a role not run; `gitprune.go:256-271`
  says the merge scratch, nightly and anything else "is nobody's to remove") and `obor uninstall`
  (`setup/uninstall.go:327`). Nothing removes a worktree because it is idle.
- **Precedent**: `docs/decisions.md:364` (owner 2026-11-08): the nightly empties the Go build cache, "a slower first compile
  beats gigabytes on disk". The same trade (time for disk) is what A, C and D below ask.

## Stopped projects (report only)

| project | stopped marker | last commit | last state write | worktrees (du) |
|---|---|---|---|---|
| litrpg-site | `.obor/state/stopped` | 2026-12-10 | 2026-12-12 | 4.41 GiB, 6 dirs |
| tunnel-game | `.obor/state/stopped` | 2026-12-08 | 2026-12-09 | 3.48 GiB, 7 dirs |
| multiply-game | `.obor/state/stopped` | 2026-12-09 | 2026-12-09 | 2.37 GiB, 6 dirs |

Total ≈ 10.3 GiB, all really allocated (npm). `obor stop` puts the project to sleep (no serve, no agents, hooks stand
down) and `obor start` wakes it (`stopped.go:13-16`); it frees no disk. I checked only these three; the other `-wt` dirs
(knight-tour-web, druckometer, axis-maps, book-import-extension, usage-window-starter, codex-*, build-profiles) total
≈ 0.6 GiB and I did not check whether they are stopped.
Also in axis-alies-wt: `nightly` (registered worktree, 341 MiB, not a name obor derives, so prune never takes it) and
a few loose logs/dumps (≈ 3 MiB).

## Options, ranked by GiB saved against complexity

### A. Trim the worktrees of a stopped project — ≈ 10 GiB (litrpg, tunnel, multiply); obor change: small-medium

Idea: `obor stop --free` (or `obor prune --stopped`): for each worktree under `lanes.dir` that git finds clean
(`GitPruner.Dirt`), `RemoveTree`; keep branches, config and store. `obor start` already has the way back: serve's
`laneAddPass` re-adds every missing lane and runs `lanes.setup` (`laneadd.go`), and role worktrees and the scratch are
added when missing (`launch.go:1216`, `scratch.go:827`, `nightly.go:48`).
- Change: a flag on the stop command and a loop over `cfg.Lanes()` + `RoleWorktrees()` + `merge` + `merge-nightly` calling the
  existing Dirt/RemoveTree; a line per kept (dirty) worktree. Files: the stop command (`internal/project/stopped.go`'s
  callers) and `internal/checks/prune.go`.
- What breaks: the first `obor start` pays `npm ci` per lane and role (serially per lane add, in the background of serve).
  A dirty worktree stays (uncommitted work). **Ignored data is lost with a clean worktree**: `Dirt` ignores ignored files, so
  tunnel-game's android `build/`, `.gradle`, `dev-runs` (a link: only the symlink goes), litrpg `.data/` and
  `.wrangler/` vanish. Whether any is not regenerable I could not tell; the command should print the ignored size per
  worktree before it removes, and `--dry-run` it.
- Manual equivalent today: `git worktree remove` per dir; the lead said delete nothing, so none was run.

### B. Clone `node_modules` from the main checkout in `lanes.setup` — up to ≈ 11 GiB; no obor code

Native mechanism: APFS clonefile through `cp -c` (measured above: 18 MiB for 635 MiB). bun already does it for
its own installs, which is why axis-alies and lit-site-manager are 5× smaller than their `du`. For npm projects,
`lanes.setup` and `lanes.ready` change in each project's `.obor/config.json` (project text, not obor), for example
`cp -c -R "$ROOT/node_modules" . && npm install --prefer-offline --no-audit`, with `ROOT` from
`git rev-parse --git-common-dir` (obor sets no root variable for `lane_setup`).
- Saves: litrpg 3.27, tunnel 3.18, foksa 2.57, multiply 1.53, city 1.46 GB of `node_modules` (≈ 11.2 GiB) minus clone
  metadata (≈ 3%) and each worktree's divergence after later installs. Overlaps A on the three stopped projects (A
  removes the bytes; B makes the restore cheap).
- What breaks / unknown: `npm ci` deletes `node_modules` first (`npm help ci`: "removed before npm ci begins its
  install"), so a clone is useful only with `npm install`, which reconciles to the lane's lockfile without the clean
  guarantee of `ci` (a lane whose lockfile differs from main's diverges only in the changed packages: a rewritten file
  is a new allocation, untested here). city-defender's `lane_ready` compares `package-lock.json -nt
  node_modules/.package-lock.json`: `cp -c -R` gives the clone a new mtime, so ready passes; fine, but then a lockfile bump
  in main is not noticed by an old clone. Packages that bake absolute paths of the main checkout in postinstall are
  not probed. APFS only: on Linux `cp -c` fails (use `cp --reflink=auto`, which falls back to a full copy where the
  filesystem has no reflinks: no saving, no failure). The main checkout's `node_modules` must exist and be current.
- Obor-side extras, optional: `internal/setup/oborinit.go:550` writes `lane_setup`/`lane_ready` for a new project; it could
  suggest the clone form on macOS.

### C. Remove `merge-nightly` after each nightly — ≈ 3 GiB; obor change: small

`Nightly()` (`checks/nightly.go:30`) already adds the worktree when missing and runs `lane_setup` as a step, so the
removal is a deferred `RemoveTree` at its end (after the result and `full-check.json` are written). No agent has this
directory as its cwd, so nothing is running under it. Cost: one full `lanes.setup` per night (npm ci ≈ the install time of
that project), which B reduces to seconds. Axis-alies' merge-nightly holds a 410 MiB `.maps` that would be fetched again if
the nightly needs it (not checked). Alternative with no removal: run the nightly in `merge` (saves the same; the gate and
the nightly then share one tree, and the reason for the separate one, `checks.go:10`, is undocumented: ask the lead
before choosing this).

### D. Role worktrees on demand — ≈ 4 GiB (reviewer, deep_dive, integrator); obor change: medium-large

Creation on demand already exists (`Detach` adds and sets up a missing role worktree; the launcher adds it at agent
start). What is missing is removal after use. Two things block a plain "remove at review end":
- the agent's cwd is that worktree (`config.go:1163`) and these agents are long-lived panes: removing the directory under
  a live pane breaks its shell and its session lookup; removal fits only when the role agent is stopped
  (`obor restart <role> --stop`), so it ties to agent lifecycle (`internal/launch`, `roleworktree.go`);
- a reviewer or deep dive "may check out any commit there" (`design.md`, Role worktrees): a removal discards that state.
Sharing one checkout between roles is not viable: serve hands each a different head and promises "the code does not move
under its turn" (`roleworktree.go:20-27`); reviewer (reviewed head) and deep_dive (integration head) differ whenever a merge
lands in between.

### E. Link axis-alies' `.maps` through `lanes.links` — ≈ 1.5 GB; no obor code

axis-alies already links `reference` and `public/assets` (`lanes.links`). Adding `.maps` links the 448 MiB fetched
data from the root into each lane (`LinkInto` skips paths HEAD tracks; `.maps` is ignored, so it links, and `Clean` keeps
links with `-e`). Saves ≈ 1.6 GB real (L-01, L-02, L-03, merge-nightly, nightly). Breaks if a lane's tests or a task writes
`.maps` (`fetch-maps`, `survey-maps`, `soak-maps` scripts exist in `package.json:10-13`) or changes `maps.lock.json`: the
lanes then share one mutable directory. Project owner's call.

### F. Clean ignored build output at lane free — ≈ 1 GiB of regrowable output; obor change: medium; not recommended

`Lane.Free`'s `git clean -fd` could add `-x` with keep-paths, but "which ignored paths are disposable" is per project
(`node_modules` and `.maps` are not; `.output`, `dist`, android `build/` are), so obor would need a new config key.
The saving (litrpg `.output` 0.35, tunnel android 0.3, axis `dist`/`.logs` 0.36, all regrowable) is small beside A-C.

### Not recommended

- **Symlink `node_modules` from the main checkout (`lanes.links: ["node_modules"]`)** — same saving as B. Node
  resolves a symlinked directory's packages by real path, so the lane's code is resolved against the main checkout's tree;
  bundlers' root checks and `preserveSymlinks` settings (vite/nuxt) are known to trip on that; a lane's `npm ci` or
  `npm install` writes through the link into the owner's main `node_modules`; concurrent lanes share one `.vite`/`.cache`.
  Not probed here (no bundler run); the write-through alone rules it out.
- **pnpm store (hardlinks/clone) or bun for the npm projects**: native and effective (bun already gives the 5× above) but
  it changes each project's package manager, which is the project's decision, not obor's; `pnpm` is not installed
  here. Hardlinks make an edit inside one `node_modules` visible in every copy.
- **Sparse checkout for role worktrees**: they run tests, so they need the tree.

## Order I would take

1. Ask the owner whether the three stopped projects will restart soon; if not, A (≈ 10 GiB, one flag, reuses
   `RemoveTree`) is the largest single saving; run it with `--dry-run` listing the ignored data per worktree.
2. B in foksa-dev and city-defender (≈ 3.7 GiB) and in the three on their next start; project config only.
3. C (≈ 3 GiB) once B makes the nightly's setup cheap.
4. E if the owner agrees the lanes may share `.maps`. D only if A-C leave too little.

## Not verified / how to find out

- Whether `npm install` over a cloned `node_modules` keeps the savings (blocks written after the clone): clone one lane,
  run `npm install` with a changed lockfile, compare `df` and the probe. Not run: it modifies a project's lane.
- Bundler behaviour under a symlinked `node_modules`: take it from the tool docs or run a dev server in a scratch
  copy; I did not.
- Whether any ignored data in the three stopped projects (android `build/`, `.data/`, `.wrangler/`, `dev-runs`) is not
  regenerable: ask the owner.
- Why `merge-nightly` is separate from `merge`; how long `npm ci` takes per project (the cost of A, C, D).
- The probe's role split is by du; real bytes per kind for the two bun projects are lower (clones) than the du table.
- Probe limits: first-extent identity only (a partly cloned file counts by its first extent); a file under 1 block or
  empty counts as unique.
