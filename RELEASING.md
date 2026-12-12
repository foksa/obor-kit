# Releasing obor

Install (a new machine; re-running is the upgrade) puts the newest release's tree under `~/.obor/kits/`, behind the
`~/.obor/kit` link, and links `~/.local/bin/obor`:

```sh
curl -fsSL https://raw.githubusercontent.com/foksa/obor-kit/main/install.sh | sh
```

The lead, in the main checkout (on the branch the loop merges to: `staging` — no checkout
of `main`, no separate worktree):

1. Write `docs/UPGRADE-v<x.y>.md` with a `## v<x.y.z>` heading — the release's guide, at tag time from
   `git log v<prev>..` (every merge's spec is in its message), not task by task: a guide written mid-milestone misses
   the last merges. A project's upgrade steps go in a fenced `sh` block under their version's heading
   (what the lead's project runs in its main checkout after the installer; a step that needs serve on the new
   binary first starts with `obor serve restart` in the block; the upgrade check below runs it): a release that changes the minor (`x.y.0`) must have one, `# nothing to do` when there is
   nothing; a patch may. Also write `docs/releases/v<x.y.z>.md`, the release's GitHub notes: plain
   user-facing Markdown, a summary line, then `- **Name:** what changed` bullets, then an optional `Upgrading:` line,
   no task ids. `scripts/publish` titles the release `obor <x.y.z>`, publishes this file (as tagged) and appends the
   Full Changelog link. Commit both on the loop's branch.
   Before writing it, `git grep -n 'v0\.<y>' -- internal cmd docs/UPGRADE-*` lists every promise that falls due at
   this release (a default dropped, a removed key's WARN ending, a schema change): keep or move each.
2. `make release V=x.y.z` (`DRY=1` prints the steps and changes nothing). It refuses on a detached HEAD, on a dirty tree,
   when `V` is not above `VERSION`, when the guide has no `v<x.y.z>` heading, when `docs/releases/v<x.y.z>.md` is missing
   or empty, or when a merge after the last `RV-<n> closed` commit changes anything but docs (`docs/` or a `.md`
   file outside `skills/` and `templates/`):
   run `obor review start` and close it first. `UNREVIEWED="<why>"` overrides the last refusal (the owner's call only) and
   puts the reason in the tag message. Then it sets `VERSION` and
   the plugin `version`, runs the full `make check` (a failure commits nothing), and commits them on that branch. The
   whole run is also written to
   `.obor/state/logs/release-<x.y.z>.log` (a re-run appends; `--dry-run` writes none), and every `FAIL` line names that log.
   When `make check` fails only in `go test` packages, those packages run once more in one `go test <pkgs>`: if all
   pass, the release goes on, prints `FLAKY: <pkg> <test> (failed, passed on rerun)` and records it in the flake log
   (`obor flakes`); if any fails again it is refused, naming the tests. A failure outside `go test` (build, vet, gofmt,
   deadcode) refuses at once, with no rerun. Then `make upgrade-check` (runnable alone; `PREV=x.y.z` another
   previous release, `0.23.0` or later: an older `PREV` is refused before anything runs, as the check's fixture names
   its spec's `Model:`): the shipped catalog's newest release below the new version (origin/main's `bin/checksums.txt`,
   the catalog users have; HEAD's `bin/checksums.txt` when there is no `origin/main`; its binary from `~/.obor/bin`,
   fetched and checked against `bin/checksums.txt` when missing; its kit the tag's tree) runs `obor init` for two
   projects in a temp `HOME` and `OBOR_STATE_HOME` (herdr, claude and launchctl stubbed: no agents, no launchd) and serve
   for both as child processes, with a line to each lead held (no session yet) and a dispatch waiting (`--after`, its
   spec's `Model:`); then the guide's `sh` blocks of the versions above it run in each project with the new `obor`, and
   both serves start again on the new build (`dist/obor`); then both must answer, `obor projects` list both, `obor status`
   and `obor setup show` load, each lead (its SessionStart hook under its current name) get its held line, the dispatch
   still wait with its model first, and `obor send` work both ways. A failure prints the step and its output and tags
   nothing (the version commit stays: the re-run starts at the upgrade check). `SKIP_UPGRADE_CHECK="<why>"` skips it,
   the owner's call only, like `UNREVIEWED`, and puts the reason in the tag message. Then `make check-release`
   (`tests/release`: the Makefile's check, release and publish targets, `scripts/release`, `scripts/ship`,
   `scripts/publish` and `install.sh`, against fixture repos in a temp dir; behind `//go:build release`, so `make
   check` leaves them out and this step and the nightly's `check_release` run them) — a red one tags nothing and
   the re-run starts here. In a scratch
   worktree at that commit (under this repo's git dir) it sets the marketplace `name` to `obor-kit`, builds the four
   binaries (`obor-<v>-<os>-<arch>`; the kit's agent kinds are linked into obor) and `bin/checksums.txt` (the shipped
   catalog's lines plus these four, `make catalog`). With `SIGN=1` (the default) the tree's app must verify as signed
   with `dev.foksa.obor.app` (`codesign --verify --strict`, `codesign -dv`) before the build and the checks.
   The last commit changing `macos/main.c` must be the same as or an ancestor of the last commit changing
   `macos/obor.app/Contents/MacOS/obor-app`. Otherwise the owner runs `sh scripts/sign app --force` and the
   lead commits `macos/obor.app`. `SIGN=0` skips both checks.

   **The hold** (signed release, the default): here it stops, exit 0, with `built v<x.y.z> in <scratch>; next
   (owner): make ship (signs, notarizes, tags, publishes)`. A signature changes a binary's bytes and the tag's
   `bin/checksums.txt` is what every verifier compares, so the tag comes after signing, which only the owner can do.
   A re-run while the build is fresh (the scratch's commit differs from HEAD in only docs other than this release's
   notes and guide, and no shipped instructions, apart from `bin/checksums.txt`) skips the review guard, the checks
   and the build and prints the same line; a stale build is removed and built again (nothing is tagged, so no
   version is burnt). **The window:** only docs other than this release's notes and guide, and no shipped
   instructions, merge between `make release` and the owner's `make ship`; a code merge, a shipped-instruction
   change, or a change to those notes or guide in between makes the build stale and the next `make release V=x.y.z`
   builds it again. A build made again after a code merge or a shipped-instruction change runs the full
   `make check` first. `make ship` signs the two darwin binaries in the scratch, notarizes them, then runs
   `scripts/release <x.y.z> --finish`: it refuses unless both darwin files verify as signed with the identifier
   `dev.foksa.obor` (`codesign --verify --strict`, `codesign -dv`), naming the file that fails, and unless the app's
   Team ID (`macos/obor.app`'s, in the held build) equals theirs — a fork that signs with its own identity runs
   `sh scripts/sign app --force` first — takes the catalog again from the files as they now are, and goes on below (commit,
   tag, copy-back, main).

   **`SIGN=0`** (`make release V=x.y.z SIGN=0`) is the unsigned release: no hold, straight on in the same run.

   Then (`SIGN=0`, or `--finish` for a signed build) it commits and tags `v<x.y.z>` in the scratch. It copies the four
   files into this checkout's `dist/`
   (where `make ship` reads them), commits the catalog on the branch, fast-forwards `refs/heads/main` to that commit by
   `git update-ref` (the checkout keeps its branch and working tree, so `main` is never
   checked out), and removes the worktree. Each step has its done evidence and its undo (`scripts/release`'s header
   lists them): a re-run skips a step whose evidence holds (the `obor v<x.y.z>: …` version commit, the fresh build
   with its marker in the scratch, the tag, the branch's
   catalog with the four files
   matching it, `main` at the release commit or past it)
   and a failed step is undone (the bump's or the catalog's index and tree back to `HEAD`, the scratch worktree removed),
   so the re-run starts from a clean tree. An existing tag is never touched: one whose bytes differ, whose tree has no
   non-blank `docs/releases/v<x.y.z>.md` (notes committed on the branch after the tag do not repair it), or that predates
   code merged on the branch after it (anything but docs and `bin/checksums.txt`), is refused — release a new patch
   version.

The owner:

3. `make ship`, in the same main checkout (no checkout of `main` is needed: release already moved `refs/heads/main`).

   **A held build first** (a signed release: no tag `v<x.y.z>` yet, and the scratch holds `make release`'s build).
   Before the first signed ship, `sh scripts/sign --check` proves the setup and signs nothing: exactly one codesigning
   identity matches `OBOR_SIGN_IDENTITY` (default `Developer ID Application`, a part of the name, so no name or Team ID
   is committed; with two matching identities set it to the full name) and the notary profile `obor-notary` answers
   (`xcrun notarytool history`); it prints what it found or the one thing missing. **The app, once:**
   `sh scripts/sign app` builds, signs, notarizes and staples `macos/obor.app` (the same identity and profile), and
   the lead commits it; a change under `macos/` is signed again with `sh scripts/sign app --force`. Then ship,
   in signed mode, makes the tag and moves main itself (two commits and the tag, the `--finish` of step 2), in
   these steps, each with its done evidence:
   - a stale build (step 2's window: anything merged since the build but docs other than this release's notes and
     guide, with no shipped instructions, apart from `bin/checksums.txt`) refuses before anything is signed or
     submitted, naming the merges: `make release V=x.y.z` (the lead) builds it again.
   - **sign** (`scripts/sign sign`): each darwin binary in the scratch's `dist/`, `codesign --force --sign
     "$OBOR_SIGN_IDENTITY" --identifier dev.foksa.obor --options runtime --timestamp`, then `codesign --verify
     --strict`. A file that already verifies with `dev.foksa.obor` is not signed again (that would change its bytes
     after a submission).
   - **notarize** (`scripts/sign notarize`): the two files zipped (`zip -j`) and submitted (`notarytool submit`, no
     `--wait`); the submission id and the files' sums are kept in `notary-submission` beside them; then `notarytool
     wait <id> --timeout 2h`, its status read from the JSON. `Accepted` goes on; `Invalid` or any other end state
     stops before the tag, prints `xcrun notarytool log <id> --keychain-profile obor-notary`, and removes the kept
     submission and both files' signatures: fix the cause (`sh scripts/sign --check` shows the identity), then
     re-run `make ship`: it signs and submits again. The wait can be long
     (a first submission was still `In Progress` after 25 minutes): at the timeout ship stops with `re-run make ship:
     it waits on <id>`, and the re-run signs nothing again and waits on that id, never submitting twice; a kept id
     whose files changed since is discarded and the files are submitted again. Whether `codesign --check-notarization
     -R=notarized` passes for a bare Mach-O is printed as information, not checked (stapling does not apply: a bare
     Mach-O cannot carry a ticket).
   - **finish**: `scripts/release <x.y.z> --finish` (step 2: the catalog taken again from the signed files, commit,
     tag, copy-back, main), then the steps below.

   Then (straight away for a release already tagged, e.g. one made with `SIGN=0`) the tag's own checks
   (`scripts/publish --check`) and the same stale-tag check as `make release`, against the release's
   `checksums: v<x.y.z>` commit on main instead of HEAD; then
   pushes main up to that commit and the tag, runs `scripts/publish` (the GitHub release), then `install.sh` on this
   machine. Each step is skipped when it is already done and checked after it runs: origin has the tag (the same
   object) and a main containing that commit; the GitHub release is not a draft and has the four assets (a release
   missing some gets only those, via `scripts/publish --upload`; a draft stops with the `gh release edit` command); the
   installed `obor` is this version. Ship publishes main up to the release; later merges wait for the next release.
   Its last step tells the leads, one `obor send <project> "obor v<x.y.z> is installed. <docs/releases/v<x.y.z>.md at
   the tag>"` per project of `obor projects` but the kit's own; a send that fails is reported, the rest go out, and ship
   then fails with the repair command. No config advice is generated: a release whose projects need a config change
   says so in its notes and its guide, in the order its guide gives (a change a running older serve must not read goes
   after the install and the serve's restart, never before shipping). A guide step that must happen **before** the
   install (a pause) cannot wait for ship's notice, which goes out after it: before `make ship` the lead sends that step
   to each affected project's lead (`obor send <project> "…"`) and the owner ships once each has confirmed.
4. A project's serve follows the new binary by itself (within 30 s when idle, when its work ends otherwise, 30 minutes
   at most); `obor serve restart` (`make ship` names the ones launchd knows) makes it now, and a guide's block may run it.

Guarantees: main keeps marketplace `obor-kit-dev` (only the tag ships `obor-kit`); `scripts/publish` titles each GitHub
release `obor <x.y.z>` with the notes of `docs/releases/v<x.y.z>.md` at the tag and a Full Changelog link to the newest
earlier numbered release — a failed `gh release list` stops it before it creates anything, and a prerelease or
non-`x.y.z` tag is never that baseline; it uploads exactly the four binaries the tag's `bin/checksums.txt` names (the list is `scripts/release-lib.sh`'s
`binaries` × `platforms`, the Makefile's `RELEASE_BINARIES`), and the
catalog stays cumulative. A pushed tag never moves: a release that needs other bytes or another catalog is a new
(patch) version.
