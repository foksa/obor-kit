# Settings and owner notifications — Astra review

## Recommendation

Keep the full notification feature together. Give the owner one machine page, the five switches, delayed
waits, quiet hours with a per-project summary, timed and indefinite mutes, per-project overrides and a
desktop test. Change the plan before dispatch. The proposed write path conflicts with the router, delayed
notes lose their once-only protection, and a held count cannot identify what belongs in a summary.
Resolve those contracts before drawing the timeline or splitting the work.

I checked the written design at `b6eac58b5`. T-2186 is merged at `51646b727`. I could not open the private
artifact (`docs/ui/settings-page.md:3-7`), so the visual boards, their timeline and the incident logs are
unverified. This is a source review. The owner should see the revised design before release
(`docs/decisions.md:12-22`). The contract changes below are for the lead.

## Seven owner decisions

| # | Recommendation | Why |
| --- | --- | --- |
| 1 | **60 seconds by default for both waits**, with 0 available. Announce it on upgrade. | A quick answer cancels delivery. The incident's 32 s measures time since startup. We don't know how long the dialog stayed open. A long wait still alerts in the active pane (`docs/ui/settings-page.md:15-19,354-359`, `internal/app/panes.go:96-104`). |
| 2 | **JSON** under the user's state home. | One small strict document beside the registry fits the existing installation and needs no parser choice (`internal/project/projects.go:14-23`). |
| 3 | **Keep quiet hours. No automatic exceptions.** | Summarise live, held requests. Explicitly say that idle reminders and detached failures are silenced with no recap. Only the owner's explicit test bypasses policy (`docs/ui/settings-page.md:132-141,193-194`). |
| 4 | **No delivery on unmute.** | Consume suppressed occurrences. A wait still inside its delay when the mute ends can first become due later. Explain that distinction on the timeline (`docs/ui/settings-page.md:105-116,140-141`). |
| 5 | **Include project switches.** | A noisy project's idle ping and a failed restart deserve independent choices. Preserve explicit On or Off even when equal to the current machine value. Only Inherit follows later changes (`docs/ui/settings-page.md:165-171`). |
| 6 | **Deny agent writes**, including the lead. | Cover the observable editor, shell and web paths. Describe this as accident prevention. The owner trusts the OS user (`docs/decisions.md:257-262`). |
| 7 | **Worker dialog is dialog.** | A worker's written `Blocked:` question stays `needs_you`. It has an `asks: ` reason, distinct from the watchdog's exact `blocked` (`internal/app/fetch.go:475-499`, `internal/app/watchdog.go:227-233`). |

## Which occurrences to decide

The inventory at `docs/ui/settings-page.md:27-43` finds the senders. The key controls replacement.
Several kinds share a title, and both worker dialogs and other needs have a
`/needs/` key. Classify at source with one closed set of five kinds. Keep the delivery key, group and click
target separate (`internal/osnotify/osnotify.go:17-44`). Pass kind to policy alongside the note. Test
and summary are explicit delivery operations, never extra switches. There is no need to change the
spool or the platform payload (`internal/osnotify/app.go:114-118`).

| Source | What must survive the change |
| --- | --- |
| First needs line, `internal/app/needs.go:70-126,132-168` | A configured lead, active fact, message-task exclusion and closed-task check with the merge exception. Queue the first line immediately. Ordinary `needs_you` is its best-effort after. Preserve task vs project target. The 30/60 minute repeats depend on delivery and only line the lead, including across restart (`internal/app/rules_ext_test.go:49-79`). |
| Worker or trust needs, `internal/app/watchdog.go:227-233,483-494`, `internal/app/trust.go:38-59,77-105` | Use watchdog reason `blocked` or `event.TrustTask` (the trust reason is guidance). Keep the same first line, title and target. Only its owner effect enters the delay. Require that first line's recorded key, even at delay zero. |
| Other blocked panes, `internal/app/blocked.go:33-105,146-169` | Any resolved agent passing the open-lane and trust exclusions qualifies. Keep the agent target and best-effort delivery. The separate waiting and ended facts cover *all* agents immediately. Never delay those or the sidebar. Only that facts rule runs without a merging project (`internal/app/rules.go:49-55,71-89`). |
| Role alarm, `internal/app/stopwake.go:40-45,276-315` | A briefed non-lead still stopped 30 min after its first wake gets a line. Only the after checks `notifyDue`. Classify as `needs_you`. Its live identity is the brief's stop seq, outside `p.needsYou()` (`internal/app/outbox/outbox.go:323-341`). |
| Owner request, `internal/app/idle.go:414-475` | `idle --owner` records its own wait even while busy. Preserve call-id replay, reply and project target. Moving delivery after the reply changes the timing promise in `docs/state-model.md:390`. Use the wait seq for the key. The current suffix is the call's `now.UnixNano()`, unavailable from the fold. Correct the “keys stay” claim at `docs/ui/settings-page.md:234-236`. |
| Idle ping, `internal/app/idle.go:307-348,373-384` | Both the normal ping and 12 h expiry are `idle`. Expiry only gets that reminder if the wait holds the current nonzero idle key. Defer while disconnected. If the configured lead is absent or the deadline stale, still record the line without a note. Preserve the two keys and the **call** semantics below. |
| Detached restart or stop, `internal/launch/launch.go:541-546`, `internal/launch/stop.go:36-41`, `internal/launch/self.go:187-225` | Only scheduled failures with a notifier, excluding trust holds. Apply `restart_failed` before the chain, retaining agent target and failure log. Use the launcher's environment and a proved project name. If missing, diagnose it instead of looking up an empty project. Log suppression there, since this process has no serve memory (`cmd/obor/restart.go:77-99`, `internal/launch/self.go:72-82`). |

**One related gap in the no-catch-up guarantee.** A worker limit alarm takes a different path from the
role alarm. A wake time survives replay. On the first pass after a long outage `stopWakes` can create a
fresh needs fact for an alarm whose actual deadline passed while down. Its first line then toasts
unconditionally (`internal/app/stopwake.go:83-97,148-172`, `internal/app/needs.go:119-124`). Keep the fact
and line. Apply `notifyDue(firstWake + wakeAlarm, a.since)` to that alarm's owner effect, with a restart
row. Distinguish the alarm from the initial worker stop (`internal/app/stopped.go:386-391,543-561`).
Do not screen out all first needs based on record age.

## Delay, delivery and the loop

1. **Separate eligibility from policy.** On a current, due, unconsumed occurrence, use one validated
   snapshot. On load error use all defaults, including the delay, and report the error separately.
   Resolve project override → machine → enabled, then active mute, then quiet hours, then delivery
   (`docs/ui/settings-page.md:103-116`). That order correctly keeps off and muted items out of the
   summary. Apply it at actual decision time. A quiet interval crossed while waiting creates no held
   item until the deadline. A disabled or muted occurrence, or one held for summary, is consumed.
2. **Return success on deliberate suppression.** Idle calls notify *before* recording its line. A
   returned error retries both and can raise a rule failure after three passes. Keep this behavior for
   real idle delivery errors only. All afters stay best effort (`internal/app/rules.go:26-36,102-133,136-153`,
   `internal/app/toast.go:19-62`). Log policy reasons without a fictitious backend. The existing log
   deduplicates title, result and backend for the whole process. It cannot account for individual
   missing notes or establish 41 distinct waits from 41 lines (`docs/ui/settings-page.md:19,113`).
3. **Give line-free actions a memory of completion.** Only a line records `did`. Rule settle tracks
   one key per rule and resets after success. A new after-only rule would fire each pass or keep
   selecting its first item (`internal/app/rules.go:1-5,16-24,91-121`). Keep live per-wait state by
   fact seq for delayed needs (also track the worker observation below) and the current owner seq
   for `lead_asks`. Reuse the agent/since marker
   for ordinary blocked waits. Mark a due occurrence consumed even on a best-effort failure or stale
   skip. Prune when the source ends. Never reuse the lead's `did` key for the new action or write a
   synthetic lead line. Resolve the wording about kernel guarantees at `docs/design.md:29-38` against
   the best-effort owner contract at `docs/state-model.md:300-313`.
4. **Recheck live evidence.** Filter all blocked candidates for age *before* choosing the first sorted
   agent. Recheck the same pane, resolved agent, blocked status, since and exclusions after the screen
   read (`internal/app/blocked.go:44-91`, `internal/app/blocked_test.go:500-539`). A worker can go
   blocked → ready without a resumed fact. An active fact alone can therefore send a stale dialog.
   Match the current blocked observation to the task and pane as well (`internal/app/watchdog.go:214-239,274-300`).
   End the old occurrence on a status change. A new blocked observation needs its own delay even if
   `p.has` kept the same fact. For trust, run after the trust check and require the matching pane's
   dialog. One pass can clear only one trust fact and a failed screen read leaves it in force
   (`internal/app/trust.go:81-106`). Defer unknown evidence. Avoid two effects for the same trust pane.
5. **Track the request even while busy.** Match `ownerWaitAt(now)` and its exact seq. Replacement, plain
   acknowledgement, recorded typed prompt, `obor prompt` to the lead, or expiry cancels the pending note
   (`internal/app/idle.go:100-134,514-534`, `internal/app/ownerprompt.go:88-96`). A typed prompt is
   observable only on supporting kinds (`docs/design.md:1079-1085`). Kick the loop on successful wait
   changes. The ack append itself does not kick it (`internal/app/loop.go:354-386,406-423`). Keep a
   bounded delivery context when removing the synchronous five-second call (`internal/app/idle.go:462-477`).
6. **Use one deadline and one timer.** Keep `notifyDue(due, a.since)` for stale deadlines, including
   equality and the zero-start case (`internal/app/toast.go:13-17`). Check `now >= due` separately.
   Drop `settings.Due`. Compute the deadline from observation since, fact time or wait time plus the
   delay. Recompute for still-pending waits on settings changes, never reopen a consumed one. On replay
   take the loaded delay once to classify stale vs pending. A still-live persisted wait due after
   startup should fire. Pane observations restart from the new snapshot (`internal/app/panes.go:15-47,96-104`).
   Document the best-effort limit if the delay changed across restart. Without durable delivery state a
   longer delay can make an already sent wait look pending. Don't build a second event log for this.
   **Watch precision** — records store UTC whole seconds, whereas serve start has subsecond precision
   (`internal/app/event/log.go:480-486`, `internal/app/serve.go:62-64`). Apply the startup test to
   replayed waits, distinguishing live appends by the replay boundary (`internal/app/project.go:48-53`).
   Otherwise delay 0 can drop a fresh request in the first second.
7. **Wake the rule owner.** The 30 s default is real (`cmd/obor/serve.go:125-130,175-176`,
   `internal/app/serve.go:24-29,196-216`). It drives checks that kick the loop. The 2 s recheck only
   covers screen-corrected panes (`internal/app/panes.go:171-191`). The merge loop selects on kick
   and cancellation, then advances and runs rules (`internal/app/watchdog.go:22-46`,
   `internal/app/loop.go:259-290,302-312`). Add one optional timer there for the earliest pending
   deadline or quiet end. Recompute after each pass using `a.opt.Now()`, disarm when empty, kick again
   for additional ready work after progress, and never spin on disconnected or unverifiable waits.
   The binary watcher can kick while disconnected (`internal/app/follow.go:22-38`). Never send from
   stale observations. Keep I/O outside `a.mu` (`internal/app/app.go:111-116`). A hand edit is noticed
   on the next pass. A deadline sets the earliest send. A busy loop can deliver later.

## Quiet hours need identities

At 07:59 a held check clears. At 07:59:50 a different dialog starts with a 60 s delay. At 08:00 a
count plus a scan of current problems announces the new dialog 50 seconds early. It could also
resurrect a muted item, a message-task fact or a pre-restart wait (`docs/ui/settings-page.md:132-141,245-246`,
`internal/app/needs.go:95-100,150-168`). **Keep only the identities actually held in this process and
period.** One serve owns one project (`internal/app/app.go:127-134`).

- Keep a set for that period's end, keyed by source and occurrence. Match needs by fact seq, pane waits
  by agent/pane/since, trust by fact and pane, role stops by agent and stop seq, owner requests by wait
  seq. Reuse the delay's liveness tests. A role alarm can still be live after it has been lined.
  Idle pings and detached failures are drops during quiet, with their usual line or log. If losing the
  latter is unacceptable, decide on an explicit exception. A detached process cannot contribute to a
  serve's in-memory recap.
- At the first eligible pass after the end, intersect held identities with live, enabled occurrences.
  Discard on mute, even if a held item predates it. Clear held items when a mute or disabling change
  is observed. On quiet schedule changes discard the old period's pending recap. Never flush into
  another quiet period. A new serve starts empty. Sort deterministically, needs first, deduplicate by
  wait, show up to three short descriptions plus overflow and the project target. Keep question text
  private (`internal/app/describe/describe.go:246-264`). Consume the set once even on failure. Send
  directly through the existing delivery/log path without holding a summary recursively.
- Drop the fleet count and socket RPC. A quiet-until line is accurate on a stopped fleet and costs no
  fan-out (`internal/web/web.go:496-508`). State the restart limitation on the page.

## File and ownership

**Keep the machine file.** The unit is one user's state home. A normal field added to the merged
project schema can be set in either file (`internal/config/config.go:613-646`). A separate local-only
schema is possible but buys little. Stopped checkouts can still exist. The stronger reasons are one
owner, no checkout writes, and working before the first project (`internal/project/projects.go:14-23,73-91`).

- Resolve an absolute `project.StateHome(env)` consistently. Missing HOME without an override yields
  relative `.obor` today (`internal/project/project.go:259-265`). Fail that derivation explicitly.
  Inject a loader or resolved path in the command wiring. `Options.Env` is a getter, distinct from
  `project.Env` (`internal/app/app.go:94-101`, `internal/project/project.go:232-242`). Check managed
  process environments before promising a shell export changes every service. The job builders pass
  terminal variables (`cmd/obor/service.go:22-36`, `cmd/obor/terminal.go:290-298`). Show the server's
  actual path. The app notification spool independently uses the user home.
- **Pick one project key.** Registration uses main config or basename. Serve and restart use merged
  config and can disagree with it when local.json overrides `project.name` (`internal/project/projects.go:35-50,105-125`,
  `internal/app/project.go:21-36`, `internal/config/config.go:640-645,916-925`, `internal/launch/self.go:201-211`).
  Use registry identity from `NameAt(root)` for policy in both producers. Keep display and targets
  independent. Surface mismatches. A reused name inherits its settings, including an indefinite mute.
  Label unlisted entries “not currently listed”, never delete automatically. Registry read errors also
  look empty (`internal/project/projects.go:134-145`).
- Use sparse typed values. Preserve false, explicit zero and missing as distinct. Write version 1,
  define missing as v1, reject other versions, unknown fields and map keys, trailing data, invalid
  types and null in the file. A typo or newer key currently means **all mutes fail open** under the
  proposed fallback. Make that trade-off explicit, log once per bad revision or changed read error,
  show the path and offending field, give line numbers for syntax errors where available, and refuse
  saves server-side until valid. Config readers normally warn and drop unknowns, only validation is
  strict (`internal/config/config.go:499-525`). Drop the size/mtime cache. Equal-size edits can share
  a timestamp. Read once per relevant pass/request outside locks. Base packages also have a mutable
  global state check (`internal/checks/treescan/pkgstate_test.go:30-45`).
- The quiet switch cannot retain disabled hours across reload by deleting `quiet`
  (`docs/ui/settings-page.md:79-86,163-164`). Keep an optional schedule with `enabled` (present schedule
  defaults on), seed 22:00–08:00 daily on first enable. Validate complete distinct times with
  `config.ParseClock` (`internal/config/config.go:1399-1406`) and nonempty distinct weekdays. Use
  [from, to), start weekday, yesterday for the overnight tail and server local calendar dates.
  Define DST behavior, e.g. first valid minute after a gap, earliest start and latest end on a fold.
  Test both transitions. Resolve “tomorrow at 08:00” on the server with the actual end displayed,
  even on an unselected day. Show the host time zone for a remote browser.
- **Atomic rename alone loses updates.** Require a nonempty base, including an explicit absent-file
  token. Use `config.Rev` on exact bytes (16 hex characters, the page build uses 12,
  `internal/config/edit.go:40-46`, `internal/view/setup.go:149`, `internal/web/web.go:243-245`).
  Hold a bounded `project.NewLock` on a sibling settings lock across fresh read, revision comparison,
  full validation and `project.WritePrivate` (0600 temp and rename, `internal/project/lock.go:39-68,94-123`,
  `internal/project/files.go:138-167`). Two web processes can then race and only one wins. A hand
  editor ignores the lock. Promise detection of changes visible at comparison, never atomic exclusion
  of a concurrent hand edit. Refuse a final symlink to preserve the link.

## Web contract and guard

**Use three paths.** The mux registers each write path and middleware rejects GET/HEAD there. Registering
the same path twice would also collide. The shell guard matches paths without a method
(`internal/web/web.go:175-199,211-229,276-293`, `internal/guard/shell.go:744-805`).

| Request | Recommendation |
| --- | --- |
| `GET /api/settings` | Return path, revision, load error, effective machine values, sparse local choices and effective kinds by project, quiet now/end, time zone, mute expiry and unlisted entries. Use `s.listed()` for stopped projects. `/api/projects` uses running projects only. Read policy once outside its build loop for the sidebar, including rows with a view error (`internal/web/web.go:496-508,1028-1041`). Standardise on `muted_until` with 0, -1 or Unix seconds throughout. |
| `POST /api/settings/save` | One typed edit plus `base` per gesture, e.g. `{"base":"absent","op":"kind","project":"a.b","kind":"idle","value":false}`. Omit project for machine. Null resets the override. Save a complete quiet schedule together. Mute takes a preset resolved on the host. Allow explicit removal of unlisted entries. Avoid a dotted-path interpreter — the project-name check rejects commas, permits dots (`internal/config/validate.go:183-185`). Return the fresh read on success, 400 invalid edit, 409 stale base with an error and client refetch, explicit I/O failure otherwise. |
| `POST /api/settings/test` | Fixed server-created note, no caller text or destination. Bound the request, bypass notification policy only and report submitted backend or failure. `TargetNone` opens the root where supported (`cmd/obor/webopen.go:146-161`). Allow it independently of a bad settings file or explicitly disable it there. Prefer allowing it and labelling it a desktop test. |

Both writes belong in `writeRoutes`, under Host, Origin and JSON checks, with bounded strict bodies
(`internal/web/web.go:262-293,318-327,852-862` — `readBody` decodes once, add an EOF check). Neither
needs `s.project`, `s.ask`, a live serve nor project `web.control`. Direct web persistence is a new
contract exception. The lead should record its scope and the existing tailnet trust implications
(`docs/design.md:426-441`). Add both paths to `webWriteRoutes` in the same change regardless of the
file-guard decision. Update the seven-route assertion and retain table parity
(`internal/web/control_test.go:234-250`, `internal/guard/web_test.go:10-37`).

**File guard.** A protected-files glob misses the state home and exempts the lead. Both `edit` and
`checkWriteArg` can return before `checkWrite` (`internal/guard/guard.go:272-303,349-377,430-437,474-507,622-643`).
Put one agent-only settings-path comparison ahead of those exemptions on physical targets, including
resolved final links, using the hook's environment. Reuse the shell's known targets
(`internal/guard/shell.go:176-186,711-729`). Test lead, worker, custom role, owner, redirected state home,
links, first creation, and allowed reads. Keep the role-less owner exempt. Hooks cannot enforce a
machine-wide guarantee, especially outside projects or for Codex (`docs/design.md:20-26`).

**Delivery status.** Drop the prediction “Notifications are on”. The chain chooses app on Darwin or
D-Bus on Linux, then the project's own toast. Only terminals without their own toast get osascript.
Denial still permits terminal fallback and skips osascript. An uncertain submission stops fallback
(`cmd/obor/terminal.go:95-126,165-233`, `internal/app/port/terminal.go:609-619`). Inject a desktop-only
test from `cmd/obor/web.go:70-77` using the shared chain and lifecycle, with no terminal and a
non-clicking D-Bus notifier closed on shutdown (`cmd/obor/terminal.go:129-163`). Keep GET passive.
D-Bus checks capabilities during Show (`internal/osnotify/dbus.go:143-166`). The app checks its plist
and a denial under ten minutes old, then spools and opens a URL. Success proves handoff only
(`internal/osnotify/app.go:88-98,114-132,231-263`). Expose last reported app authorization and age
where known, including provisional or unknown (`macos/main.m:137-146,177-181`). A test cannot certify
all projects or screen visibility. Use “this machine” and platform-specific guidance.

**Page.** Keep `route.project` empty for both hashes. Use an encoded row id for the optional focus,
or the shell activates the project's feed and crumbs (`web/src/lib/route.ts:23-50`,
`web/src/App.svelte:52-78,160-173`). Only link running projects to Setup (`internal/web/web.go:1011-1024`).
Merge the duplicate Setup list into project rows and keep the back-link under Web
(`web/src/pages/Setup.svelte:353-358`). Retain accessible mute and override labels even on touch.
Use the existing Segmented control with narrow sizing, a labelled Switch, multiple ToggleGroup and
Menu's sheet presentation. No second drawer implementation (`web/src/ui/Segmented.svelte:10-28,39-42`,
installed `web/node_modules/@ui-sdk/svelte/docs/components/menu.md:605`, `toggle.md:404-406`).

Keep only presentation in TypeScript. Go decides times, deadlines and effective values
(`docs/design.md:49-52`). Serialize autosaves, protect edits from polls and hold the base seen at
edit start. TimeInput can emit null during typing. Commit complete valid times on blur or Enter,
never send partial edits as reset (installed `web/node_modules/@ui-sdk/svelte/docs/components/time-input.md:130-132`).
Refetch after conflict or an uncertain response before enabling another save. `Live` orders reads
only and the client discards rich error bodies (`web/src/lib/live.svelte.ts:43-58,98-104`,
`web/src/client/api.ts:72-84`). Keep errors visible until resolved.

## Five independently checkable tasks

Replace the file split at `docs/ui/settings-page.md:292-350`. Base the first app edit on the merged
T-2186 code. Run **1 → 2 → 3** and **1 → 4 → 5** in parallel after 1, with one release after both.

1. **Read, classify, enforce.** Merge A's reader and B. Wire every producer including detached failures.
   Include the worker-alarm check. Add the base layer entry, package budget and module map with the
   package (`internal/checks/treescan/boundary_test.go:39-44,217-234`, `Makefile:196-199`). Test strict
   decode, precedence and quiet boundaries once. Extend the target/key table to check policy via
   selective suppression and exercise the scheduled
   tests (`internal/app/toast_test.go:45-121`, `internal/launch/self_test.go:221-263`). Check suppressed
   idle still lines. Skip five duplicate rig tests.
2. **Delayed waits and loop wake.** Own the three rule paths and their live identities. Adjust immediate
   assumptions at `internal/app/blocked_test.go:40-83`, `internal/app/watchdog_test.go:510-566`,
   `internal/app/rules_test.go:191-205,680-710`, `internal/app/idleowner_ext_test.go:183-194,395-425`
   and the key table. Exercise simultaneous waits, cancellation,
   replacement, disconnect, zero delay and restart on either side of due. Prove the wake with a long
   tick and no unrelated kick. The rig clock moves separately from bubble timers
   (`internal/app/rig_loop_ext_test.go:457-468`, `internal/app/rig_bubble_ext_test.go:214-232`).
3. **Quiet summary.** Reuse 2's identities and timer. Test the 07:59 counterexample, still-stopped
   role, mute and schedule changes, empty set, restart, exactly one attempt. Include any new core file
   in the module table with its change (`internal/checks/treescan/modulemap_test.go:12-40`).
4. **Save, guard and routes.** Move A's writer here with its first caller. Avoid unused production
   helpers at the merge gate (`Makefile:217-220,348-352`). Test conflicting writers, absent/invalid
   file, permissions, dotted names, no projects, stopped rows, origin and method refusals, guard parity
   and a fake desktop. Inject a temp home, listed projects and fake notifier in browser tests.
   Settings writes bypass the existing serve stub (`internal/web/e2e_test.go:116-128`, `web/e2e/setup.ts:19-22`).
5. **Page and sidebar.** Land Go `ProjectsEntry.muted_until`, the TypeScript interfaces, their Go
   mappings and the rebuilt embedded page together. D and E as proposed can each fail independently
   (`internal/web/types_test.go:68,119-158`, `internal/web/dist_test.go:59-73`, `Makefile:251-268`).
   Test reload, stale tab, rapid changes during polling, partial time, server zone, keyboard, 390 px
   and deep links. Include owner docs and the lead's web, state-home and timing contract updates.

Cut the separate CLI unless a concrete consumer needs it. Effective settings cannot explain a past
delivery. If retained, share the read model and include command dispatch and `obor has`
(`cmd/obor/main.go:82-109,235-257`). Defer focus detection as proposed. The terminal port exposes
status and identity but no attention signal (`internal/app/port/port.go:22-46`).

## Sync

| Decision | Final position after reading Fable |
| --- | --- |
| 1. Quiet recap | **Hold.** Recheck held identities at quiet end. Restart clears them. A 07:59:50 wait is due at 08:00:50. Even due times cannot reconstruct a mute that expired at 07:59. |
| 2. Bad file | **Merge.** Keep each serve's last good read on errors. Defaults on first failure, detached cold read or deliberate deletion. Warn and use known fields for unknown v1 keys. Keep writes strict and the page read-only on errors or unknowns (`internal/config/config.go:499-515`). |
| 3. Project kinds | **Hold.** Keep Inherit, On and Off. An active project can need dialog alerts while its idle pings are unwanted. Muting loses both (`internal/app/idle.go:311-348`). |
| 4. Weekdays | **Concede.** Daily for v1. Keep `enabled` to retain times when off (`docs/ui/settings-page.md:163-164`). |
| 5. Save | **Merge.** POST the whole sparse `{base, settings}` to `/api/settings/save`. GET keeps `/api/settings` (`internal/web/web.go:276-286`). Return defaults and host-calculated mute choices separately. Lock across processes, refetch on 409. |
| 6. CLI | **Hold.** Cut both forms. Serve calls the reader and web calls Save. A read-only CLI cannot make Save reachable (`Makefile:348-352`). |
| 7. Detached failures | **Concede.** Let scheduled restart and stop failures through quiet only. Keep off and mute binding. Label the exception because a failed handoff has no morning recap (`internal/launch/self.go:187-225`). |
| 8. Mute shape | **Concede.** Both APIs use `muted` and `mute_until` (Unix seconds, zero for no expiry). The boolean distinguishes indefinite from inactive. |
| 9. Split | **Hold at five.** Merge reader and enforcement, move Save to its first caller. Separate delay and summary. |

### Other differences

- **Idle recap — hold.** Omit idle. An open key alone proves neither a due ping nor an identified lead (`internal/app/idle.go:282-285,316-346,373-384`).
- **Needs — hold.** Preserve first-line delivery for ordinary needs. Delay only dialogs. Keep existing titles and targets. Trust needs matching screen evidence, even without blocked status (`internal/app/needs.go:119-146`, `internal/app/trust.go:88-101`).
- **Wiring — merge.** Inject settings. Pass policy kind beside the note, use the restart closure and require registry identity in both paths (`cmd/obor/restart.go:82-88`, `internal/project/projects.go:35-50`). Set zero delay explicitly in immediate tests.
- **Rename — hold.** Keep manual cleanup. Automatic migration adds another writer and can lose the source name on retry after config changes (`internal/setup/rename.go:84-98`).
- **Guard — correction.** Cover both lead early returns before the shared check (`internal/guard/guard.go:430-435,635-642`).

### Merged task split

After merged T-2186, run **A → B → C** and **A → D → E**. Release together.

1. **A** — Read, validate, classify and enforce across serve and restart. Cover stale worker alarms.
2. **B** — Delay all three wait paths, recheck identities and schedule one wake.
3. **C** — Summarise held identities once, using B's timer and live checks.
4. **D** — Locked save, three routes, desktop test, file and route guards.
5. **E** — Page, Setup link, sidebar, both mute fields and matching Go/TS types, rebuilt page, browser tests and docs (`internal/web/types_test.go:119-158`).
