# macOS background-item banners and the eight "obor" rows (desk research)

Date 2026-12-11 · macOS 27.2.1 on the owner's machine · read-only: no `sfltool`, `sudo`, `launchctl`, `codesign`; nothing
loaded, registered or rewritten. Sources: obor code and docs, `ls`/`cat` of `~/Library/LaunchAgents` and `~/.obor`, Apple
and developer write-ups (fetched this session).

## Answer first

1. **Why the re-announce.** Every obor agent's `ProgramArguments[0]` is a **bash script** (the kit shim `bin/obor`), whose
   file is replaced by each install (a new `~/.obor/kits/<tag>/bin/obor`, the `~/.obor/kit` link moved). A script has no code
   signature and no Team ID; the Go binary it execs is not what the plist names either. macOS Background Task Management
   (BTM) therefore sees an unsigned item with "Developer Name null", re-evaluates it when its program changes, and posts
   the "App Background Activity" banner per item. **Inferred, not proven**: no Apple page found states what exactly
   triggers a banner (new item, changed program, changed signature). The one owner-run step below proves it.
2. **Eight identical rows.** Eight plists, eight rows: 7 `obor.serve.<project>` + `obor.web`. The row name is almost
   certainly the executable's file name (`obor`) because there is no signer name or app to show. **Unproven**; the same
   probe confirms it. One row needs one plist or one parent app/Team ID; per-project names need per-project executable
   names (option D) or a signing identity plus an associated app (option E).
3. **Stale entries.** Today every plist on disk belongs to a live project (all seven `serve.sock` files are fresh, today
   and yesterday). So the stale rows are BTM records whose plist or executable path is gone (old kit paths, the earlier
   probe's items), not plists. obor already removes its own plist (`obor serve uninstall`, `obor uninstall`, the sleep and
   kind-switch paths). It cannot remove the BTM record directly (only `sfltool`, forbidden here). One third-party report
   says BTM prunes records whose backing file is gone when the Login Items pane is opened, or after a reboot. Unverified
   here.
4. **Recommendation: B + D, one change.** A small stable Mach-O launcher, installed once under a per-project name, that
   execs the kit shim. About 250 lines of Go and tests, one plist-argument change, one migration. Not E now (cost and an
   Apple account), not A (a supervisor redesign). Details below.

## Facts

### What obor writes (code)
- `internal/service/service.go:245-247`: serve's args are `[<Kit>/bin/obor, serve]`; `Web` the same with `web`
  (`:388`). The plist (`:201-243`) has Label, ProgramArguments, WorkingDirectory, RunAtLoad, KeepAlive, log paths, PATH
  and terminal variables. **No `AssociatedBundleIdentifiers`, no `Program` key, no signing.** Checked: `grep Associated`
  on all eight plists gives 0.
- Installed plists today: `obor.serve.{axis-alies,book-import-extension,city-defender,foksa-dev,lit-site-manager,litrpg-site,obor-kit}.plist`
  and `obor.web.plist`. Seven name `/Users/djordjeradakovic/.obor/kit/bin/obor`; `obor.serve.obor-kit` names this
  checkout's `bin/obor` (its content changes with every merge here, which is a second re-announce source for this one).
- `~/.obor/kit` is a symlink to `~/.obor/kits/v0.54.0`; `install.sh:126-133` makes and swaps the link per release
  (ten `kits/v*` trees exist). `file ~/.obor/kit/bin/obor` says "Bourne-Again shell script text executable", 19103 bytes.
  The real binaries are `~/.obor/bin/obor-<ver>-darwin-arm64` (Mach-O arm64).
- Build: `Makefile:54,334` `CGO_ENABLED=0 go build -trimpath ... ` with no signing step; `scripts/ship` and `scripts/release`
  have none either (`grep codesign|notar` found nothing). The Go linker ad-hoc-signs darwin/arm64 output itself (Go behaviour from
  memory, **not checked on the file** because `codesign` is off limits; the owner can check a copy, see probes).
  Ad-hoc means no Team ID.
- Plists are rewritten only when they differ other than in PATH (`design.md:612-616`), so an install does not rewrite
  them; the **target** of the path changes instead.

### What Apple and others say
- Apple (Quinn, DTS), forum thread 755904, bash in a LaunchDaemon shown as "unidentified developer": "This facility
  relies on the concept of *responsible code*, and the system has a very hard time tracking that when you use a script",
  advice "switch to using a Mach-O executable", which "should get AssociatedBundleIdentifiers working". The poster's log:
  the key was ignored because bash has no Team Identifier.
  <https://developer.apple.com/forums/thread/755904>
- `AssociatedBundleIdentifiers` (launchd.plist man page, quoted in thread 713493): "indicates which bundles are associated
  with this job in the System Settings Login Items UI". DTS in 2022: it did not work as documented on macOS 13 beta 7;
  macOS caches this state and it is hard to clear. <https://developer.apple.com/forums/thread/713493>
- Grouping: items with no association group under the developer (organization) name; adding the key moved them under the
  app. Stale developer rows linger after uninstall; BTM cleans up when Login Items is opened.
  <https://developer.apple.com/forums/thread/717609>
- An Apple engineer there: the system does not notice an uninstall immediately; a reinstall soon after keeps the old
  record. Same thread: `sfltool dumpbtm` inspects, `sfltool resetbtm` plus reboot resets.
- Third-party field report (author's own measurements, 2026): the association needs a signed bundle with the same Team ID
  as the agent; BTM computes a legacy agent's parent **once, at first creation**, and an upgrade keeps it; removing the
  plist alone changes nothing until the Login Items pane rescans or the machine reboots; the rescan dropped orphaned
  agent items. <https://github.com/KJ5HST-LABS/naudio/issues/102>
- Apple's MDM guide (depdca572563): service-management rules match by bundle ID, prefix, Team ID or launchd label, which
  silences the prompt on macOS 26+; needs an MDM profile, so no use for one owner's machine. Per the fetch, the page says
  nothing on triggers, unsigned display, stale entries.
  <https://support.apple.com/guide/deployment/manage-login-items-background-tasks-mac-depdca572563/web>
- Not found in any source: what makes a banner fire (new item vs changed executable vs changed signature). A user
  reports banners appear "when starting the app, not when loading the LaunchDaemons" (thread 718720, user comment, not
  Apple).

## Options and cost (the obor change's size for each)

| | Rows | Re-announce per release | Change in obor | Outside cost |
|---|---|---|---|---|
| A. One launchd entry for all projects | 1 (web folded in) | at most once | Large: a supervisor agent spawns/restarts the per-project serves (today one launchd KeepAlive each, serve.sock per project, restart/kickstart verbs, `Service.Restart/PID/owner`, status, nightly, log rotation all assume per-project labels). Roughly 1k lines plus design and migration | none |
| B. Stable wrapper executable | still 8 (same name) | none, if the hypothesis holds: plist names a file that never changes | New tiny `obor-launch` Mach-O (Go, `execve` of `<kit>/bin/obor <args>`, ~40 lines), built in `make release` and shipped as a fourth/fifth asset, copied by install to `~/.obor/launch/`; `service.agent()` args change; migration rewrite once | none |
| C. Stable self-signed identity | 8 | uncertain | cert creation in the user's keychain, `codesign` in ship; a self-signed cert gives no Apple Team ID and no Developer ID name, so "unidentified" most likely stays | none, low value |
| D. Per-project named executable | 7 + web, **named per project** (if name = file name) | none (with B) | Same file as B, installed as `~/.obor/launch/obor-<project>` (a copy, not a symlink; a symlink would resolve to one path and one name, unverified) | none |
| E. Developer ID + notarization in `make ship` | 1 row under the developer's name (grouped), or per-app with associated bundle | yes, once per new item; signed identity stays stable | `codesign` of the Mach-O launcher (the shim script cannot carry a signature), `notarytool` + stapling in scripts/ship or release, keys handling; plist gets an associated bundle id only if there is an app bundle (there is none, so the rows would read as the owner's name) | Apple Developer Program (USD 99/year), secrets in ship, a notarization wait per release |

Why the recommendation is B + D and not the rest:
- It attacks the cause shown by the facts: an unsigned, **changing**, **script** program. A fixed Mach-O never changes, so
  there is nothing for BTM to re-evaluate, and Apple's own advice is to use a Mach-O.
- D comes free with B (a copy per project) and gives per-project rows if the name hypothesis holds.
- A removes rows more thoroughly but rewrites the process model; do it only if one row matters more than the effort.
- E fixes names and Team grouping but costs money and a release step, and still needs the launcher from B.

### Size of the recommended change (B + D, plus stale cleanup)
- `cmd/obor-launch/main.go` ~40 lines, plus a test; a `make` target and release/publish/checksums plumbing for one more
  asset (the part most likely to sprawl: `scripts/release`, `publish`, `checksums.txt`, `check-release` count assets,
  `asset_count`). ~100 lines of shell and Make.
- `internal/service/service.go`: `Kit` becomes a launcher path in `agent()` and `Web.agent()`; `current()` already
  rewrites a plist that differs, so the migration is automatic at the next serve start (one last round of banners).
  ~40 lines plus test updates (golden files in `internal/service/testdata`).
- Install: `install.sh` and `obor serve install` put the launcher under `~/.obor/launch/` only if missing or different.
  ~30 lines.
- Stale cleanup (question 3): a `service.Prune` that removes `obor.serve.*.plist` whose WorkingDirectory is gone or has
  no obor project, called from `obor status`/`serve install` and when a project is stopped for good (the existing
  `Uninstall` already boots out and deletes; what is missing is a trigger for "for good" and a sweep of plists whose
  project directory vanished). ~60 lines. This does not touch BTM records directly.
- Total: about 300 lines of Go/shell with tests, one release asset. Roughly a medium task.

## What is still unknown (and what it would take)

1. What triggers the banner, and what names the row. Probe, owner runs it **once**, on a scratch label, never the real
   ones:
   - Create `~/obor-btm-probe/` with a copy of any small Mach-O (e.g. `cp /bin/echo`) named `probe-a`, and a plist
     `obor.probe.a.plist` in `~/Library/LaunchAgents` pointing at it (this is the one load step; do it by hand, once, with `launchctl bootstrap`).
     Expected: one banner, one Login Items row named `probe-a` (name = file name) with "unidentified developer".
   - Touch the executable's bytes (copy another Mach-O over it) and bootout/bootstrap again. Banner again means a changed
     program re-announces; no banner means B fixes the main complaint.
   - Rename the copy to `probe-b` with a second plist: a second row named `probe-b` confirms D.
   - Remove both plists and the files, open Login Items, then look for the rows: this shows whether the pane rescan
     removes them. Optionally `sfltool dumpbtm` afterwards only once to read what BTM stored.
   This costs 2-3 banners and one admin password if `sfltool` is run once; no loop.
2. Whether the Go linker's ad-hoc signature is what BTM reads. A one-time read: `codesign -dv ~/.obor/bin/obor-0.54.0-darwin-arm64`
   (a copy in the scratch dir, not the loaded file). Expected `flags=0x20002(adhoc,linker-signed)` and `TeamIdentifier=not set`.
3. Whether obor can drop a stale BTM record itself. The only API found for apps is `SMAppService.unregister` (needs a
   registered service, not a hand-written plist); for hand-written plists no removal call exists apart from `sfltool`.
   The pane rescan or a reboot is the only known pruner (single third-party source).
4. macOS 27 may behave differently from 13-15 on which all the cited threads are written; nothing found for 26/27 beyond
   Apple's MDM note.
5. Whether a launchd label-only change (no program change) re-announces. Not tested; the probe above can include it.

The lead decides; nothing was changed outside `docs/research/`.
