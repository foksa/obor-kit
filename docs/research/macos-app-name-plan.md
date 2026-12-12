# macOS shows "obor", not the owner's name: the plan

Date 2026-12-12 · advisor (ob-fable) for the lead · macOS 27.2.1 on the owner's Mac. Read-only work: no `launchctl`,
`sfltool`, `lsregister`, `codesign --sign` or `notarytool` was run; files, `man launchd.plist` and web sources were
read. Each claim is marked **[Apple]** (Apple staff or Apple's man page), **[reported]** (others, not Apple),
**[trial]** (the owner's run of 12-12, `.obor/drafts/nametest/`) or **[inferred]**.

## Recommendation

1. **A thin, empty app at `~/Applications/obor.app`, beside the fixed binary.** The plists keep starting
   `~/.obor/bin/obor from <kit> serve|web` and gain one key, `AssociatedBundleIdentifiers`. This is exactly what the
   trial proved, and nothing else is proven.
2. **The signed app is committed in the kit's tree, signed once by the owner.** `sh scripts/sign app` builds, signs,
   notarizes and staples `macos/obor.app`; the lead commits the result; every tag ships it as it ships `bin/obor`.
   No new release asset, no catalog line, no change to `make ship` or `scripts/publish`; `make release` gains one
   guard, `install.sh` one copy step.
3. **`internal/service` writes the key when the app is installed**, and the plists are rewritten the v0.56 way
   (`obor serve install`, `obor start`, `obor init`).
4. **The existing entry will most likely keep the owner's name after a plain rewrite** (Apple and one field report
   agree). The known way out is: remove the plists, open Login Items once, install again. A ten-minute owner trial
   ("late", below) confirms both points on this macOS. No task waits for it; the UPGRADE guide does.
5. **Nothing removes the app automatically.** It goes by hand with `~/.obor` and `~/.local/bin/obor`.

Four small tasks, about 180 lines of shell and Go plus tests.

## What is known

| Claim | Mark |
|---|---|
| "This optional key indicates which bundles are associated with this job in the System Settings Login Items UI. If an app installs a legacy plist the plist should include this key with a value of the app's bundle identifier." | [Apple] `man launchd.plist` on this Mac |
| The row is meant to show "the name of the item's responsible code"; the short-term fix for a plain plist is `AssociatedBundleIdentifiers` | [Apple] Quinn, thread 721441 |
| A signed, not notarized, empty app in `~/Applications`, registered with `lsregister -f`, plus the key in a new plist whose program is `~/.obor/bin/obor`, gives an entry with the app's name | [trial] `try.sh:19-47` |
| The program need not be inside the app | [trial] |
| The app must carry the same Team ID as the job's program; the key is ignored when the program has no Team ID | [reported] naudio #102; the poster's console log in thread 755904 |
| An existing entry does not change from the developer's name to the app's name without `sfltool resetbtm` and a restart: "There is not." "The system should flush its cache when you make changes like this." | [Apple] Quinn, thread 721902 (macOS 13.3) |
| Adding the key to an installed plist stored it (`Assoc. Bundle IDs`) but left `Parent Identifier` at the developer's name, through a reboot; the item kept its UUID | [reported] naudio #102 (macOS 26 named once) |
| Removing the plist, opening the Login Items pane (the rescan dropped the orphaned item and the empty developer group), then installing again created a new item under the app | [reported] naudio #102 |
| "One trigger for cleaning the database is opening of Login Items Settings"; a reinstall soon after an uninstall keeps the old record | [Apple] Frameworks Engineer, thread 717609 |
| Where the app must live (`/Applications`, `~/Applications`, anywhere registered) | not stated anywhere found |
| Whether notarization matters to this UI | not stated; the trial's app was not notarized |
| Recent macOS registers apps from almost any folder; `lsregister -f <app>` forces one | [reported] Eclectic Light; [Apple] Quinn names the command |

## 1. Where the app lives and what it holds

**Holds:** `Contents/Info.plist` (the trial's, with the real names), `Contents/MacOS/obor-app` (a one-line C program
that returns 0, both architectures), `Contents/_CodeSignature/CodeResources` and, once stapled,
`Contents/CodeResources`. Display name, bundle name and file name all `obor` (a bundle whose names disagreed did not
show its new name in Finder [reported]). Bundle identifier `dev.foksa.obor.app`: not the binaries' identifier
`dev.foksa.obor` (`scripts/release-lib.sh:182`), as in the trial, where the two differed. `LSUIElement` stays.

| Choice | Cost | Verdict |
|---|---|---|
| Thin app beside `~/.obor/bin/obor` | a do-nothing "obor" app visible in `~/Applications` and Spotlight; a double-click starts it and it exits | **yes**: proven |
| The signed binary inside the app | every release signs, notarizes, staples and ships a bundle (the binary changes each release); every plist's program path changes again (one more round of notifications, and the relay rule in `programArgs`, `service.go:249-257`, moves); the shim still needs bare binaries for hooks, so two differently signed copies; the installer unpacks a bundle | no: pays per release for what a file signed once gives |
| Thin app under `~/.obor` | hidden from the user, removed with `~/.obor`; but unproven, and it would rest only on `lsregister`, an undocumented tool path; whether Login Items accepts an app there is not stated anywhere | no, unless the owner rejects a visible app; then it needs its own trial first (the "late" trial with the app copied to `~/.obor/` and a fresh label and bundle id) |

`~/Applications` is created when missing (`mkdir -p`); other tools do the same.

## 2. Build, sign, notarize, staple, publish, checksum, install

**Why committed in the tree.** A signed bundle is plain files: a Mach-O with its signature inside, two property
lists and the ticket; no symlinks, no extended attributes, and git keeps the executable bit. A clone therefore
reproduces a bundle that verifies [inferred from how the seal is stored; the trial's `ditto` copy verified; the sign
verb proves it for the real bundle, below]. The tag is then the app's checksum, exactly as it is for the shim and
for `bin/checksums.txt` itself.

| Step | Today | With the app |
|---|---|---|
| build | `make release`: four Go binaries, `CGO_ENABLED=0` | unchanged. The stub is C, built by `cc -arch arm64 -arch x86_64` inside `scripts/sign app`: no Xcode project, no Go change |
| sign, notarize, staple | `make ship`: the two darwin binaries, each release (`scripts/ship:71-84`) | the app: **once**, `sh scripts/sign app` (owner), and again only when `macos/` changes |
| publish | four assets (`release-lib.sh:6-19`, `scripts/publish:53-63`) | unchanged: the app travels in the tag's tree |
| checksum | `bin/checksums.txt` lines | none for the app: the tag's tree, plus its own seal |
| `make release` | review guard, checks, build, hold | one guard with `SIGN=1`, before the build: the tree's app verifies, else refuse with `the owner runs sh scripts/sign app, the lead commits macos/obor.app` |
| `--finish` (in `make ship`) | `require_signed` (`scripts/release:325-336`) | also: the app's Team ID equals the darwin files' (the one condition the association needs; a fork that signs with its own identity is told to run `scripts/sign app`) |
| `install.sh` | fixed binary by rename (`install.sh:95-124`) | darwin, same block: the app copied to `~/Applications` when missing or different |

**`scripts/sign app`** (new verb, about 60 lines, the script's existing identity, profile and `fail`/`say`):
- done evidence: `macos/obor.app` verifies (`codesign --verify --strict`), its identifier is the app's, and
  `xcrun stapler validate` passes: nothing is signed again.
- else: `cc` the stub into the bundle; `codesign --force --sign "$OBOR_SIGN_IDENTITY" --options runtime --timestamp
  macos/obor.app` (a bundle takes its identifier from `CFBundleIdentifier`); verify; `ditto -c -k --keepParent` to a
  temp zip; `notarytool submit --wait --timeout 2h`, status read from the JSON as `notarize` does
  (`scripts/sign:107-122`); `xcrun stapler staple`; then the proof that git keeps it: copy the bundle's files to a
  temp dir with `cp -R` and verify the copy.
- it ends with `commit macos/obor.app (4 files)`.

Notarization is not needed for the name [trial]. It is included because it costs one submission once, a stapled app
is valid offline [Apple], and it removes the question for users whose copy of the app does get quarantined.

**Why not a release asset** (`obor-app.zip` with a catalog line): `binaries` × `platforms` has no place for a
platform-less file, so `asset_count`, `version_lines`, `scripts/publish`, ship's `read_release`, the Makefile's
catalog and the release tests all change, and the shim or installer learns to unzip. About 150 lines over six files,
and "not signed each release" then needs a second rule (reuse an older tag's asset). The tree gives both for free.
Its cost: a signed binary of roughly 100-170 KB in the public repository, once per re-signing.

**`install.sh`**, in the darwin block, only for a release that knows `from` and whose tree holds a sealed app
(`macos/obor.app/Contents/_CodeSignature/CodeResources` exists):
- `~/Applications/obor.app` exists and `diff -rq` finds no difference: untouched. So across releases the installed
  app never changes; whether replacing it re-announces is unknown, and this avoids finding out each release.
- it exists without the app's bundle identifier in its `Info.plist`: `FAIL … is not obor's: move it away, then
  re-run`, before the link moves (the script's rule for `~/.local/bin/obor`, `install.sh:47`).
- else: `cp -R` to `~/Applications/.obor.app.$$`, the old one removed, `mv` into place (the EXIT trap removes a
  leftover temp), then `lsregister -f` on it, best effort, one line when the tool is missing.
- The tool's path comes from a variable with an override (`OBOR_LSREGISTER`), like `OBOR_KIT_REPO`
  (`install.sh:17`). **This is required, not a nicety:** `tests/release` runs the installer for real on darwin
  (`install_test.go:552-560`), and without a stub every `make check-release` would register a temp app in the
  owner's LaunchServices database.

## 3. The plist key, who rewrites, the fallbacks

- **Key:** `AssociatedBundleIdentifiers`, an array with `dev.foksa.obor.app`, in both `obor.serve.<name>` and
  `obor.web` (`agent.plist()`, `service.go:202-242`).
- **When written:** the program is in the relay form (`programArgs`) **and**
  `<home>/Applications/obor.app/Contents/Info.plist` is a regular file. One `os.Stat`, beside the relay's.
- **Who rewrites:** nobody new. A plist without the key differs from the one install would write, so `current()`
  (`service.go:367-378`) calls it stale and the next `obor serve install`, `obor start` or `obor init` rewrites it;
  `obor.web` at an explicit install (`cmd/obor/service.go:72-77`). The same path as v0.56.
- **App missing** (the installer never ran, or the user deleted it): no key, the plist is today's, the entry reads
  as the certificate's name. `obor serve install` prints one line saying so and naming the installer, because the
  fallback is otherwise silent. A user who deletes the app later makes the plists stale; the next start rewrites
  them without the key.
- **Self-hosted kit** (this checkout): its plist's program is still the installed signed `~/.obor/bin/obor`, so the
  key is written and works as for any project. The app always comes from the installed release, never from the
  checkout's `macos/`.
- **Unsigned (`SIGN=0`) or a fork's binaries:** the tree still holds the owner's signed app, so it is installed and
  the key is written; the program has no matching Team ID, so macOS ignores the key [reported] and the entry reads
  as it does for an unsigned program today. Nothing breaks. `SIGN=0` skips the release guard.
- **Linux:** nothing. The installer's step is in its darwin block, `Supported()` is false, tests assert the path
  is absent off darwin.

## 4. The existing entry after the upgrade

Known: after v0.56.0 all eight agents show as one entry under the certificate's name (owner 12-12). Each is an
existing background item whose parent macOS has already set.

Expected, from Apple (721902) and the field report: **rewriting the plists with the key will not rename it.** The
key is stored, the parent stays. A reboot does not change that [reported].

Expected to work [reported, one source, with Apple's note that opening the pane cleans the database]:
1. `obor serve uninstall` in every project, when idle (`obor.web` goes with the last, `service.go:662-675`).
2. Open System Settings › General › Login Items & Extensions, wait some seconds, quit System Settings. The
   certificate's entry should be gone.
3. `obor serve install` in every project. New items, created with the key: one "obor" entry.

Doing one project first shows the result for one item before all serves are taken down; `obor.web` then stays under
the certificate's name until the full round.

Only an owner trial can tell, on macOS 27.2.1: whether an in-place rewrite renames after all; whether the three
steps work; whether several items share one "obor" entry (the trial had one item).

**The smallest trial ("late"), before the UPGRADE guide is written, not before the tasks.** It needs the first
trial still up; it is (`~/Applications/obor test.app` exists). The lead adds four verbs to `try.sh`, all on a new
label `dev.foksa.obor.nametest.late`, program `~/.obor/bin/obor version`, never obor's own agents:
- `late1`: the plist **without** the key, `launchctl bootstrap`. Look: the item should join the certificate's entry.
- `late2`: the same plist path rewritten **with** the key (`dev.foksa.obor.nametest`), then bootout, then bootstrap:
  `obor serve install`'s order (`service.go:305-314`). Look: which entry holds it.
- `late3a`: bootout and remove the plist; the owner opens Login Items, waits, quits System Settings. `late3b`:
  the plist written with the key, bootstrap. Look.
- `down` also removes the late plist. At most three notifications, no admin prompt.

| Result | The UPGRADE guide says |
|---|---|
| `late2` moves the item to "obor test" | `obor serve install` per project, as in v0.56 |
| only `late3b` does (expected) | the three steps above |
| neither | existing Macs keep the certificate's name; new installs show "obor". Apple's only stated reset is `sfltool resetbtm` and a restart, which resets every app's background items: the owner's call on his own Mac, not a guide step. New labels would be the next idea, and are not planned here |

If the pane does not make clear which entry holds an item, the owner may read `sudo sfltool dumpbtm` himself
(`Parent Identifier` under the label); the plan does not depend on it.

The guide's fenced `sh` block must not hold the pane step: `make upgrade-check` runs those blocks
(`RELEASING.md:36-47`), and an `open` of System Settings there would run on the lead's Mac. The pane step is prose.

## 5. Uninstall

There is no machine-level uninstall today: `obor uninstall` is per project and keeps `~/.obor` and
`~/.local/bin/obor`. The app is the same kind of file and goes the same way: by hand,
`rm -rf ~/Applications/obor.app` (or the Trash), in one README sentence naming the three machine paths (the README
has none for the kit today). macOS
drops the entry when the Login Items pane is next opened [Apple, 717609] or at a restart [reported].

Not `obor uninstall` of the machine's last project (where `obor.web` goes, `cmd/obor/uninstall.go:123-170`): only
the installer can put the app back, so a later `obor init` would silently write plists without the key and the
certificate's name would return.

## Tasks, by files

| | Goal | Files | Tests | After |
|---|---|---|---|---|
| T-a | the app's source and its one-time signing | `macos/obor.app/Contents/Info.plist`, `macos/main.c`, `scripts/sign` (verb `app`), `scripts/release-lib.sh` (`app_dir`, `app_id`, `app_sealed`, a Team ID reader) | added in `tests/release` (stub `cc`, `codesign`, `xcrun`, `ditto`): unsigned → built, signed, submitted, stapled, copy verified; a sealed app → nothing signed; `Invalid` stops and names the log; `Info.plist`'s identifier equals `app_id` | none |
| T-b | the plists name the app | `internal/service/service.go`, `internal/service/testdata/*.plist`, `cmd/obor/service.go` (the missing-app line) | changed: the two goldens (relay and app present); added: one row relay without app → no key; one assertion that the Go constant equals the identifier in `macos/obor.app/Contents/Info.plist`; the missing-app line pinned once | T-a |
| T-c | the installer puts the app in `~/Applications` | `install.sh` | `tests/release/install_test.go` with a stub `OBOR_LSREGISTER`: fresh install copies and registers; same app → untouched (same mtime, stub not called); different → replaced; unsealed tree or no `from` → none; a foreign `obor.app` → exit 1, link unchanged; absent off darwin | T-a |
| T-d | a release cannot ship a broken or foreign app | `scripts/release` (the `SIGN=1` guard before the build; `require_signed`'s Team ID comparison), `RELEASING.md` (step 2's guard, step 3's "once: `sh scripts/sign app`") | added (stub `codesign`): an app that does not verify refuses before the build; `SIGN=0` does not check; `--finish` refuses a Team ID mismatch, nothing tagged | T-a |
| lead | texts and placement | `docs/design.md:613-637` (the key, the app, when it is written), `docs/module-map.md` and `AGENTS.md`'s layout line (`macos/`), `README.md` (removal), `docs/UPGRADE-v<x.y>.md` (per the late trial), release notes; commit the signed `macos/obor.app` after the owner's run | none | T-a; the trial |

T-b, T-c and T-d are independent of each other and need only T-a's files, not the signed bundle: their tests use
fixtures. The release itself needs the signed bundle committed; T-d's guard enforces that.

## The owner does

1. Says yes or no to the names before anything is signed: the app `obor`, the identifier `dev.foksa.obor.app`. The
   identifier is in every plist and in macOS's records afterwards; changing it later is a second migration.
2. Runs the late trial (four commands, three looks) and reports which entry held the item each time.
3. After T-a merges: `sh scripts/sign app`, once; tells the lead to commit `macos/obor.app`.
4. After the release is installed: the steps the guide gives (expected: uninstall everywhere, open Login Items,
   install everywhere), then looks: one "obor" entry, the certificate's entry gone.
5. `sh .obor/drafts/nametest/try.sh down`, once the late trial is read.

## What I would not build

- The binary inside the app, or `SMAppService`: a per-release bundle and a Swift helper for a name a static app gives.
- A release asset for the app, or an install-time `codesign --verify`: the tag already vouches for the tree.
- An automatic migration (obor removing and re-adding its own agents, new labels, or anything calling `sfltool`):
  one documented round by hand, once per Mac that ran v0.56.
- Removal of the app by `obor uninstall`.
- An icon, or an app that opens obor web when double-clicked. Either is a change to the sealed bundle; if the owner
  wants one, it is decided before step 3, not after.
- The app under `~/.obor`, unless the owner rejects a visible app and a trial proves it.

## Flagged

- **Undocumented ground.** What names an entry, when macOS re-reads it and where the app may live are not specified
  by Apple; every rule here is a trial or a report. The plan keeps obor's exposure to one plist key and one copied
  directory, both harmless when macOS ignores them.
- **`lsregister`** is a tool at a private-looking path. It is best effort and stubbed in tests; if it disappears,
  `~/Applications` is still the standard place macOS scans.
- **Tests and real macOS state.** Any harness that runs `install.sh` on darwin (tests/release, and tests/upgrade if
  it does) must set the `lsregister` stub, as it stubs `launchctl`.

## Sources

- `man launchd.plist` on this Mac (`AssociatedBundleIdentifiers`).
- Update Login Item on a cached machine (Quinn, Apple DTS): <https://developer.apple.com/forums/thread/721902>
- Helper tool listed under developer's name (Quinn): <https://developer.apple.com/forums/thread/721441>
- Stale entries, the pane as a cleaning trigger (Apple Frameworks Engineer): <https://developer.apple.com/forums/thread/717609>
- `AssociatedBundleIdentifiers` on macOS 13 beta, cached state (Quinn): <https://developer.apple.com/forums/thread/713493>
- bash as the program, the key ignored without a Team ID (poster's log; Quinn's advice): <https://developer.apple.com/forums/thread/755904>
- Field report, parent set at creation, the remove / open pane / reinstall route (third party): <https://github.com/KJ5HST-LABS/naudio/issues/102>
- LaunchServices registers apps from almost any folder (third party): <https://eclecticlight.co/2025/03/27/controlling-launchservices-in-macos-sequoia/>
- Not read (HTTP 429 this session; quoted in `macos-signing-plan.md`): <https://developer.apple.com/forums/thread/732805>
- The trial kit `.obor/drafts/nametest/` (`try.sh`, `Info.plist`, `main.c`); `docs/research/macos-signing-plan.md`,
  `macos-background-banners.md`, `macos-background-banners-gemini.md`.
