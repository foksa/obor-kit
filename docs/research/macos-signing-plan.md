# Developer ID signing and notarization: the plan

Date 2026-12-11 · advisor (ob-fable) for the lead · decisions 12-11 (signing first; one supervisor entry only if still
needed). Read-only work: no `launchctl`, no `sfltool`, nothing signed or loaded. Read here: `man codesign`,
`xcrun --find notarytool` (both present: `/Applications/Xcode.app/Contents/Developer/usr/bin/`), the code cited below,
Apple DTS forum posts (linked at the end).

## Recommendation

1. **Signing has to happen before the tag, so in signed mode `make release` stops after the build and `make ship`
   signs, notarizes and then makes the tag.** This is the one place where the brief as written cannot hold: a
   signature changes the file's bytes, and the tag's `bin/checksums.txt` is what every verifier compares against
   (the shim's fetch `bin/obor:98-111`, a hook's fallback `bin/obor:182-191`, `scripts/publish:55-63`,
   `scripts/ship:49-57`, `scripts/release:254-264`, the upgrade check). `codesign --timestamp` embeds a server
   timestamp, so the signed bytes cannot be predicted or rebuilt. A tag never moves. So the sums must be taken after
   signing and before the tag, and only the owner can sign.
   `make release V=x.y.z SIGN=0` stays today's complete unsigned release (tag included); the default holds before
   the tag. The lead's command never needs the identity either way.
2. **Each plist starts `~/.obor/bin/obor` (the signed release binary at one fixed path), which execs the kit's
   shim**: `ProgramArguments = [~/.obor/bin/obor, from, <kit>, serve]`. The shim stays the one place that picks a
   kit's binary, so binary following, self-hosting (this checkout's `dist/obor`) and the fetch are untouched.
3. **Sign with a fixed identifier** (`--identifier dev.foksa.obor`, the owner picks the string). Without it codesign
   takes the file name (`man codesign`, `-i`: "derived from … the filename of the executable"), which is
   `obor-<version>-darwin-arm64`: a new code identity every release, the opposite of what signing is for.
4. **Before any task: the owner runs one throwaway sign + notarize by hand** (commands in "Owner, once"). It needs no
   obor change, touches no launchd, and settles five of the unknowns below, including the first-notarization delay,
   which for a new account can be hours.

Four tasks, about 350 lines of shell/Go plus tests; the release tooling takes most of it.

## Why not the other ways to fit signing in

| Way | Why not |
|---|---|
| Ship signs after the tag, catalog keeps the unsigned sums | every verifier above fails on darwin; "publish uploads exactly what the tag's catalog names" (`RELEASING.md:88-94`) stops being true |
| Ship re-tags a local tag with a new catalog | a second `checksums: v<x>` commit on a branch that has moved on, a deleted tag, main moved twice; `require_fresh_tag` (`scripts/release-lib.sh:160-165`) refuses when a merge landed in between |
| Verify a darwin binary by its signature (Team ID requirement) instead of its sum | three verifiers (shim, hook fallback, upgrade check in Go) get a second rule and a `codesign` stub in tests; the catalog no longer names what ships |
| The lead signs inside `make release` | the identity is the owner's (brief) |

## The release, signed

Who runs what stays as it is: lead `make release V=x.y.z`, owner `make ship`. What moves is the tag.

`make release V=x.y.z` (lead, no identity, no network beyond today's):
- review guard, bump, check, upgrade check, release check: unchanged (`scripts/release:330-430`).
- **build**: the scratch worktree, the marketplace name, the four binaries and the catalog, as the tag step does
  today up to `scripts/release:463`.
- **hold**: stops there, exit 0: `built v<x> in <scratch>; next (owner): make ship (signs, notarizes, tags, publishes)`.
  A re-run with a fresh build (the scratch's commit differs from HEAD in docs and `bin/checksums.txt` only) skips
  the checks and the build and prints the same line. A stale build is removed and built again.
- With `SIGN=0`: no hold, straight on to commit, tag, copy-back, main, as today.

`make ship` (owner), one new first step, taken only when there is no tag and the scratch holds a fresh build:
- **sign** each darwin binary in the scratch's `dist/` (both arches):
  `codesign --force --sign "$OBOR_SIGN_IDENTITY" --identifier dev.foksa.obor --options runtime --timestamp <file>`,
  then `codesign --verify --strict <file>`. `OBOR_SIGN_IDENTITY` defaults to `Developer ID Application`: codesign
  matches an identity by a part of its name, so no name or Team ID is committed; two matching certificates make
  codesign refuse, and the variable then takes the full name.
- **notarize**: `zip -j` the two files, `xcrun notarytool submit <zip> --keychain-profile obor-notary --wait
  --timeout 30m --output-format json`; the status must be `Accepted`. The exit code is not documented, so the
  script reads the status; on anything else it prints `notarytool log <id>` and stops.
- **finish**: `scripts/release <v> --finish`: the catalog taken again from the files as they now are, the commit,
  the tag, copy-back, main (`scripts/release:470-548`, unchanged code). Only ship passes `--finish`, and it refuses
  unless both darwin files verify as signed.
- then push, publish, install, tell the leads: unchanged. The four assets keep their names.

Each new step has done evidence, like the others: a file that already verifies with the identifier is not signed
again (signing again changes the bytes and would need a new submission); the submission id is kept beside the
binaries, so a re-run after a timeout waits on that id (`notarytool wait`) and does not submit twice.

Two consequences to accept:
- **Nothing but docs may merge between `make release` and `make ship`.** Today that window is the minutes the
  release runs; now it lasts until the owner ships. Ship checks it before it signs and refuses with
  `make release V=<x>` as the repair (a rebuild; nothing is tagged, so no patch version is burnt).
- In signed mode `make ship` makes two commits and the tag and moves main; today it only pushes
  (`scripts/ship:39`). Its header and `RELEASING.md` say so.

## The plists: the signed binary first

- **install.sh**, darwin only, right after the link moves (`install.sh:124-135`): copy the release binary it just
  checked (`~/.obor/bin/obor-<v>-darwin-<arch>`) to a temp name in `~/.obor/bin` and `mv -f` it to
  `~/.obor/bin/obor`. Always a rename, never a write in place: launchd may be running the old file, and macOS kills
  a process whose signed file is rewritten under it. The platform mapping is already there (`install.sh:83-88`).
- **`obor from <kit> <args…>`**: replaces the process with `<kit>/bin/obor <args…>`. That is
  `selfexec.Exec` (`internal/selfexec/selfexec.go:147-150`) behind one `case` in `cmd/obor/main.go`.
- **internal/service**: `agent()` (`service.go:245-248`, `388-391`) writes `[<home>/.obor/bin/obor, from, <Kit>,
  serve|web]` when that file is executable, and today's `[<Kit>/bin/obor, serve|web]` when it is not (a checkout
  that never ran the installer). No new plist key.
- **Upgrade**: the install adds the file and touches no plist. A plist switches when its project next runs
  `obor start`, `obor init` (`cmd/obor/setup.go:127`: a plist that differs is reinstalled) or `obor serve install`,
  which also refreshes `obor.web` (`cmd/obor/service.go:72-77`). The UPGRADE guide's block is `obor serve install`;
  it restarts that project's serve, so each lead runs it when idle. Expect one last round of banners here: every
  item's program changes.
- **Later upgrades**: no plist changes. A running serve sees the kit's new binary, exits 0, launchd starts
  `~/.obor/bin/obor`, which execs the shim, which runs the new binary (`cmd/obor/service.go:215-238`, unchanged
  logic; the pid survives the execs, so `launched` and `serveRestarter` still match).
- **The shim: no change.** `~/.obor/bin/obor` has no dash, so `versions_in` (`bin/obor:121`), `prune_old`
  (`bin/obor:170-176`) and `fallback_binaries` (`bin/obor:216`) never see it. `~/.local/bin/obor` stays the shim
  link (`install.sh:147`): hooks and typed commands are no background items.

Why a relay and not "the plist runs the release binary directly": that binary would be a different file than the
one the kit's VERSION names, so `selfexec` would switch itself off (`selfexec.go:65-84`); this checkout's serve
would stop running `dist/obor`; and the binary and the kit tree could differ for a moment during an install. The
relay costs about 15 lines and none of those.

## What Gatekeeper and BTM do with a bare signed Mach-O

A bare Mach-O cannot carry a stapled ticket (stapling is for apps, packages and disk images; "Zip archives don't
support stapling", Quinn, thread 706379). The ticket exists only on Apple's servers.

| | curl-installed (install.sh, the shim's fetch) | downloaded in a browser from the GitHub release |
|---|---|---|
| quarantine flag | none: "curl and scp don't quarantine the files they download" (Quinn, 706442) | set |
| Gatekeeper, unsigned today | not invoked; runs | blocked; the user must allow it in Privacy & Security |
| Gatekeeper, signed + notarized | not invoked; runs, offline too | checked on first run; with no stapled ticket it must look the ticket up online (inferred: Apple states neither the lookup nor the offline result for a bare tool) |
| double-click in Finder | n/a | blocked even when notarized: a known bug, "Tool Blocked by Gatekeeper" (706379); from Terminal it works |

So for obor's own install path notarization changes nothing at run time; it matters for someone who downloads the
asset by hand, and possibly for BTM (unknown, below). Apple adds that Gatekeeper "may run at other times as well",
undocumented.

BTM (the Login Items rows and the banner), for an item whose program is a Developer ID-signed Mach-O outside an app:
- Stated by Apple: the row's name "should be the name of the app responsible for the background item"; "if your
  product doesn't include an app then there's a limit to how well the system can do here" (Quinn, 732805). A script
  as the program is what breaks attribution (755904, in `macos-background-banners.md`).
- Reported by others, not Apple: with no app, the name shown comes from the signing certificate. For an individual
  account that is the owner's own name, on every user's Mac.
- Not stated anywhere found: whether items of one Team ID share a row, what makes BTM treat a replaced executable as
  the same item, when a banner fires, whether notarization plays any part.

## Tasks, by files

| | Goal | Files | Tests | After |
|---|---|---|---|---|
| T-a | a launchd plist starts `~/.obor/bin/obor` | `cmd/obor/main.go` + one new file for `from`, help text, `internal/service/service.go`, `cmd/obor/service.go` (comment at 215-221) | changed: the two golden plists (`internal/service/testdata`); added: one row for the fallback form, one CLI row for `obor from` | none |
| T-b | the installer puts the release binary at `~/.obor/bin/obor` (darwin) | `install.sh` | `tests/release/install_test.go`: fresh and upgrade assert the file on darwin and its absence elsewhere | none |
| T-c | `make release` holds before the tag unless `SIGN=0`; `--finish` completes it | `scripts/release`, `Makefile` (`SIGN`, a `catalog` target split out of the recipe at 330-344), `RELEASING.md` step 2 | existing release tests run with `SIGN=0` (their runner sets it); added: hold, fresh re-run, stale rebuild, `--finish` refusing unsigned files (a stub `codesign` on PATH) | none |
| T-d | `make ship` signs, notarizes and finishes a held release | new `scripts/sign`, `scripts/ship`, `RELEASING.md` step 3 | added: sign → finish with stub `codesign`/`xcrun`; a re-run signs nothing twice; `Invalid` stops before the tag; a merge since the build refuses before signing | T-c |
| lead | texts | `docs/design.md:613-632` (the plist's program), `docs/UPGRADE-v<x.y>.md` (block: `obor serve install`), the release notes | none | T-a |

T-a and T-b are independent of each other and of T-c; all four must be in before the next release, since a default
hold with no T-d cannot be shipped (until then `SIGN=0`). `scripts/sign --check` (in T-d) proves the setup without
signing: one matching identity, `xcrun notarytool history --keychain-profile obor-notary` answers.

## Owner, once (before the tasks)

1. A **Developer ID Application** certificate in the login keychain (Xcode › Settings › Accounts › Manage
   Certificates). `security find-identity -v -p codesigning` lists it.
2. `xcrun notarytool store-credentials obor-notary` (Apple ID + app-specific password + Team ID, or an API key).
3. The throwaway run, in an empty directory:
   ```sh
   cp ~/.obor/bin/obor-0.55.0-darwin-arm64 obor-try
   codesign --force --sign "Developer ID Application" --identifier dev.foksa.obor --options runtime --timestamp obor-try
   ./obor-try version
   zip -j try.zip obor-try
   xcrun notarytool submit try.zip --keychain-profile obor-notary --wait --output-format json; echo "exit $?"
   codesign --verify --strict --check-notarization -R=notarized obor-try; echo "exit $?"
   ```
   Report back: the keychain dialog (answer **Always Allow**, else every ship asks), how long the submission took,
   the JSON and exit code, whether the last line passes for a bare Mach-O. T-d's spec uses those answers.

## After the first signed ship (the owner looks; nothing is probed)

1. `codesign -dv --verbose=2 ~/.obor/bin/obor`: `Identifier=dev.foksa.obor`, the Team ID, `flags=…(runtime)`, a
   timestamp, the Developer ID authority chain.
2. In each project, when idle: `obor serve install`. Count the banners (expected: at most one round, the last).
3. Login Items & Extensions: how many obor rows, under what name, grouped or not; whether the old `obor` rows go
   once the pane has been opened, or after a reboot.
4. One `obor stop` then `obor start` in one project: a banner or not.
5. At the **second** signed ship: banners at install. This is the measurement the decision waits for: none means
   signing did its job and the supervisor is only about the row count; any means the file's replacement still
   re-announces, and the cheap next step is the installer writing `~/.obor/bin/obor` only when it is missing (one
   line; the file then never changes).

## Unknown until then

- The row's name and grouping for a bare signed binary, and whether the old rows clear (3 above).
- Whether replacing the launcher re-announces despite the same identifier and Team ID (5).
- Whether a stop/start, which removes and re-adds a plist, re-announces for a signed item (4). If it does, signing
  alone will not quiet per-project lifecycle; that is the supervisor's part, or a stop that keeps its plist.
- Whether BTM cares that the launched program execs bash and then another binary (believed not: it evaluates the
  plist's program).
- Whether notarization matters to BTM at all, or the signature alone would do.
- notarytool's JSON shape and exit code, the first-submission delay, `-R=notarized` on a bare Mach-O (all from the
  throwaway run).
- macOS 27: every cited statement is about macOS 13 to 15.

## Flagged, not planned

- Agents can run `codesign --sign` and `notarytool` as the owner's user once the keychain dialog was answered
  "Always Allow". Two `rules.deny_commands` lines would hold "secrets stay the owner's" in the guard, not only in
  the process.
- `obor stop` deletes the plist and `obor start` writes it again; if check 4 shows a banner, that churn is the next
  thing to look at, before the supervisor.

## Sources

- `man codesign` on this Mac (`-i`, `--timestamp`, `--options runtime`, `--check-notarization`).
- Resolving Gatekeeper Problems (Quinn, Apple DTS): <https://developer.apple.com/forums/thread/706379>
- Resolving Trusted Execution Problems (Quinn): <https://developer.apple.com/forums/thread/706442>
- Background items showing up with the wrong name (Quinn): <https://developer.apple.com/forums/thread/732805>
- Notarize single binary executable: <https://developer.apple.com/forums/thread/721117>
- Gatekeeper blocks command line tool after signing and notarization: <https://developer.apple.com/forums/thread/757647>
- The name in Login Items comes from the signing certificate (third party, not Apple):
  <https://eclecticlight.co/2023/02/15/controlling-login-and-background-items-in-ventura/>
- notarytool man page: <https://keith.github.io/xcode-man-pages/notarytool.1.html>
- First notarizations stuck "In Progress": <https://developer.apple.com/forums/thread/814937>
- Notarizing macOS software before distribution (hardened runtime, secure timestamp, Developer ID):
  <https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution>
- `docs/research/macos-background-banners.md`, `docs/research/macos-background-banners-gemini.md` (Phase 2A).
