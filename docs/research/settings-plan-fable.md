# Settings page design: review (ob-fable)

Reviewed: `docs/ui/settings-page.md` at `b6eac58b5`, against the code at the same commit. Written without reading
`settings-plan-astra.md`.

## Recommendation

Build it, with six changes to the design before tasks are cut:

1. **Derive the quiet-hours summary from state; do not hold a count in serve's memory.** Serve restarts itself on a
   new binary, often at night, and the held count dies with it.
2. **Write the whole document** (`POST /api/settings {base, settings}`), not a list of dotted key paths. A project
   name may hold a dot, and the path form needs `Apply`, `null` and a parser for nothing.
3. **Cut from the first version:** per-project kinds (Customise), quiet-hours `days`, the `held` count and its socket
   request, the size-and-mtime cache, `settings.Due`, `obor settings --json`, region 7.
4. **Readers keep the last good file and ignore an unknown key with a log line**, as config's readers do. "Does not
   load → the defaults" turns a typo at 23:00 into notes all night.
5. **Give `App` a settings seam** (`Options.Settings`), or every rig test reads the developer's real
   `~/.obor/settings.json`.
6. **Re-cut the tasks:** task A alone fails the merge gate's deadcode check; the delay and the summary are two tasks.
   Proposed split at the end.

The notification table, the one-file decision, the delay as the fix for the 12-13 note and the guard item are right.
T-2186 is merged (`51646b727`), so "T-2186 lands before C" already holds.

## What the doc gets right (verified)

| Claim | Code |
| --- | --- |
| Every serve note goes through `App.notify` | `internal/app/toast.go:32`; callers `needs.go:122`, `blocked.go:87`, `idle.go:346`, `idle.go:464`, `stopwake.go:312` |
| The failed scheduled restart uses the same chain | `internal/launch/self.go:206-213`, wired at `cmd/obor/restart.go:83-88` |
| No other owner note exists | the only other `osnotify` use is `Alert` (`cmd/obor/webopen.go:188`), a dialog for a command with no terminal, rightly left out |
| A note has no kind, only `Key`, `Group`, `Target` | `internal/osnotify/osnotify.go:38-44` |
| `blockedRule` notes on the first pass that sees the wait | `blocked.go:44-92`; a lane worker and a trust pane are skipped (`blocked.go:53`) |
| A worker's dialog and a trust hold reach the owner through `needsRule` | `watchdog.go:227-229` (reason `blocked`), `trust.go:48` (task `trust`), toast at `needs.go:120-123` |
| The owner-wait note is sent before `obor idle --owner` replies | `idle.go:462-472` |
| `idle.ack{typed}` ends the wait | `idle.go:517-535` |
| The tick is 30 s | `serve.go:24-26` |
| `notify` logs each title's result once | `toast.go:53-61` (once per title, result and backend, per serve life) |
| `local.json` merges into `config.json` and validates as one | `internal/config/config.go:500-504`, `:611-612` |
| ui-sdk has the parts named | `switch`, `time-input`, `toggle`, `menu`, `drawer`, `segmented-control` are in `web/node_modules/@ui-sdk/svelte/dist` |

## Wrong

- **"The loop's next wake includes the earliest note due" describes a mechanism that does not exist.** The merge
  loop runs only on a kick (`loop.go:260-279`); time reaches it through the 30 s tick (`serve.go:207-209` →
  `watchdog.go:45`) or a one-off `time.AfterFunc(delay, a.wake)` (`laneadd.go:220`, `cutwait.go:45`). Rules with a
  `settle` (`rules.go:59-66`) wait for the tick. Task C must add it: one timer on `App`, reset to the earliest due
  note, firing `a.wake`. Without it a 60 s delay shows at 60 to 90 s and "30 s" at 30 to 60 s.
- **The revision is not "first 12 hex digits, as `config_rev` is".** `config.Rev` is 16 hex characters
  (`internal/config/edit.go:43-46`); 12 is the page build id (`internal/web/web.go:245-251`). Use `config.Rev`'s
  form.
- **"An unknown key fails like `obor config validate` does" is not how config's readers behave.** A reader warns on
  an unknown key and applies the rest; only validate refuses (`config.go:611-612`, decision 2026-11-09). See
  "Fragile" 2.
- **"The key strings stay" (item 2) cannot hold for the owner-wait note.** Its key is the call's clock
  (`idle.go:465`, `now.UnixNano()`); as a rule it must be keyed by the wait's seq.
- **"T-2186 (in flight)"**: it is merged. It delivered `notifyDue(due, start)` (`toast.go:15-17`), used by the idle
  ping (`idle.go:345`) and the stop alarm (`stopwake.go:311`), and the idle ping's "lead running" condition
  (`idle.go:316-321`). It did not touch `needs.go` or `blocked.go`.
- **`muted_until` with `-1` and `0` (item 6) is a second shape for what item 3 already has** as `{muted,
  mute_until}`. Use item 3's two fields on the `/api/projects` row.
- **"This Mac" on every board.** obor runs on Linux (the D-Bus backend, `cmd/obor/terminal.go:99-112`) and the page
  is read from a phone over Tailscale. Say "this machine", or its host name.

## Fragile

1. **A suppressed note must not fail its rule.** The idle ping sends its note as the action's `call`
   (`idle.go:346`), and `notify` returns the chain's error (`toast.go:47-48`, `:62`). A `call` that errs records no
   line and counts a failure; three in a row raise a needs-you (`rules.go:106-110`, `:122-131`). So `notify` must
   return nil for "off in settings", "muted" and "quiet hours", or turning `idle` off produces "rule idle.ping
   failed 3 passes in a row". Put this sentence in task B's spec with a rig row.
2. **"The file does not load → the defaults" drops quiet hours and every mute on a typo.** Config's rule is "a config
   that does not load keeps what was last known" (`idle.go:431`, `idle.go:269-277`). Do the same: a serve keeps the
   last settings it read; the defaults apply only when it never read a good file. An unknown key is a log line and
   the rest applies (obor web and each project's serve can run different binaries for a while: `advance` follows a
   new binary per serve, `loop.go:307`). The page and `obor settings` stay strict: they show the error and the page
   is read only.
3. **Tests would read the real file.** The design calls `settings.Load(env)` inside `App.notify`. Rig tests must
   never touch real state (AGENTS.md "Tests"). Add `Options.Settings func() (settings.Settings, error)` beside
   `Options.Notify` (`internal/app/app.go:97`), set by `cmd/obor`; nil means no delay, every kind on, so today's rig
   rows stay as they are. `launch.Launcher` gets the decision through its `Notify` closure (below), not by reading
   the file.
4. **The owner-wait and dialog needs-you notes as rules have no `did`.** Only a line records `did`
   (`rules.go:3-4`). A note-only rule needs the pattern `blockedRule` uses: a map in `App` set in the action's
   `after` (`blocked.go:86-91`), plus `notifyDue(began+delay, a.since)` so a restart does not show it again. That
   pair is correct across a restart: a state whose due time passed before the start was shown by the last serve; one
   restarted inside the delay still shows. Spell it out, or a worker will reach for a new fact.
5. **A needs-you of reason `blocked` can outlive its dialog.** It ends on a `working` status (`watchdog.go:217-225`);
   a pane that goes from `blocked` to ready stays in force until activity. "Shown if the fact is still in force"
   would then note an answered dialog 60 s later. For reason `blocked` and task `trust`, also require the fact's pane
   to be observed `blocked` now (`a.obs`), as `blockedRule` does (`blocked.go:49`).
6. **`settle` is not the tool for the delay.** It counts from the first pass that saw the rule's current key, and
   `blockedRule`'s key is the first waiting agent (`blocked.go:73`, `rules.go:93-102`): a second agent would wait a
   full delay again after the first one's note. The design's own wording (skip a wait younger than the delay, from
   `o.since`) is right; say "not `settle`" in the spec.
7. **The detached restart cannot hold a note.** `scheduledFailed` runs in a short-lived process. In quiet hours a
   held `restart_failed` is simply lost, and the summary cannot know it: a lead's failed `--handoff` restart at 03:00
   leaves no needs-you. Decide it in the doc. Recommendation: `restart_failed` is not held by quiet hours (it is one
   note per failed restart the owner or lead scheduled); kinds-off and a mute still drop it.
8. **`notify.path` is not one value per machine.** The chain is the desktop backend, then the project's terminal's
   own toast, then osascript only for a terminal with none (`cmd/obor/terminal.go:177-197`). obor web has no
   terminal. Report the machine's part only (the app: capable, and `status.json`'s authorization with its age,
   `internal/osnotify/app.go:67-72`, `:236-240`; D-Bus), and word the test note the same way: it proves the desktop
   backend, not herdr's toast.
9. **`POST /api/settings` is the first write obor web makes itself** besides the Fits release
   (`internal/web/web.go:13-19` says each write is a request to a serve). Two tabs can race between the revision
   check and the rename: `Save` runs under one mutex in the server. Update that package comment.

## Missing

- **Where `Decide` is called for the restart.** Call it in the closure at `cmd/obor/restart.go:85`, with
  `n.Group` as the project; `internal/launch` then only sets `Kind` and imports nothing new.
- **The empty project.** `scheduledFailed` sends `Group: ""` when the launcher has no config (`self.go:201-205`).
  `Decide` with no project uses the machine's kinds only; say so.
- **`obor setup rename` should move the entry.** It already rewrites config (`internal/config/edit.go:465`). One more
  step keeps a renamed project's mute; "settings left behind" then covers only an uninstalled project
  (`internal/project/stopped.go:112`) and a hand move. Without the row, a new project that reuses an old name
  inherits its mute silently, so the row stays.
- **Idle in the quiet summary.** The summary lists needs-you facts, dialogs and the lead's wait. A project that sat
  idle and unacknowledged all night is the fourth thing the owner wants at 08:00, and `idleOpen` already knows it
  (`idle.go:282-285`). Add it as an item when `idle` is on.
- **What the settings do not reach.** herdr shows its own popups for a blocked agent, and the agent CLIs have theirs.
  One line on the page under "What notifies you", or the owner turns `dialog` off and still sees one.
- **Test changes.** A default delay of 60 s changes every rig row that expects an immediate "waits on you" note
  (`blocked`, owner-wait). With the seam's nil meaning no delay they stay; the spec names the rows that set a delay.

## Over-built: cut or merge

| Cut | Why |
| --- | --- |
| Per-project `kinds`, Customise, the three-way control, effective kinds in the API, the accent edge | The one case that needed it (a parked project's idle notes) is gone: T-2186 sends no idle note without a running lead. Mute covers "not this project now". It is about a quarter of the page's states. `projects.<name>` stays an object, so `kinds` can be added without a new shape. |
| `quiet.days`, `Days.svelte` | Day-of-start logic across midnight and a new component, for a solo owner whose nights are every night. Absent later means every day. |
| `held` and the socket request behind it | The doc already offers to drop it. The head card says "Quiet hours · until 08:00". |
| The size-and-mtime cache | `config.Load` reads two files uncached at every entry (`internal/app/cfg.go:11`). A 1 KB file read when a note or a young wait is decided needs none. "Log once per change" needs only the last error logged. |
| `Apply(changes)`, key paths, `null` | Replaced by the whole-document write. |
| `settings.Due` | `!now.Before(began.Add(delay))` belongs beside `notifyDue` in `toast.go`, not in a file-format package. |
| `obor settings --json` | Nothing reads it. |
| Region 7 ("Each project's own setup") and Setup's Notifications card | Navigation the sidebar already gives. Setup keeps one link line. |
| "the page's next save drops a passed mute" | A passed mute in the file harms nothing; with the whole-document write the page simply leaves it out. |

Merge: `obor settings` (the reader) into task A; the two delay paths for a needs-you note into one rule (below).

## The parts the lead named

### `~/.obor/settings.json`, not `local.json`

Right, for the doc's reasons, and a third: `local.json` is read per project by each serve, so a machine-wide delay
there would be eight copies. One file under `project.StateHome` (`internal/project/project.go:260-265`) beside
`projects.json`, keyed by the name `project.NameAt` gives (`projects.go:38-52`), which is serve's `p.name` and
`Cfg.ProjectName()` (`config.go:917-925`). Keep `version`; a reader refuses a version above its own.

### The decision order

Off, muted, quiet, shown is right, with mute before quiet so a muted project never enters a summary. Change step 1
to "the last settings read" (Fragile 2). Add: a test note and the summary skip the decision; `restart_failed` skips
step 4 (Fragile 7). `Decide` returns the outcome and the log reason; `notify` logs it and returns nil (Fragile 1).

### The wait delay, rule by rule

- **`blockedRule`:** as designed. Filter on `now.Sub(o.since) < delay` at `blocked.go:57`; the rule already receives
  `now` and ignores it (`blocked.go:44`). `o.since` survives a stream resubscribe (`panes.go:99-103`) and restarts
  with serve, which today also means a second note after a restart; unchanged.
- **Needs-you of a dialog:** make the owner's note for **every** needs-you fact one rule, not an `after` for some and
  a separate step for others. `needsNoteRule`: for each fact `needsRule` lines (same skips, `needs.go:92`, `:98`),
  whose first line is recorded, not yet noted (the map), due at the fact's time plus `delay(kind)`, where the delay
  is `wait_delay` for reason `blocked` or task `trust` and zero otherwise. `needsRule` loses `needs.go:120-123`. One
  place then answers "which needs-you facts notify", and the quiet summary reads the same list.
- **`obor idle --owner`:** as designed; `idleCall` loses `idle.go:462-472` and `ownerToastWait`. The rule keys on
  `ownerWait.seq`, due at `w.at` plus the delay, while `ownerWaitAt(now)` holds (`idle.go:131-134`). Note for the
  owner: the wait ends when a prompt is submitted, not when typing starts, so a reply that takes longer than the
  delay to write still gets the note.
- **The wake:** one timer (Wrong 1).

### The quiet-hours summary

The held count in memory is the weakest part of the design. Replace it:

- `QuietAt(s, now)` returns `(on, start, end)`.
- `App` remembers one value: the end of the quiet period the last pass was in.
- At the first pass at or after that end, with `notifyDue(end, a.since)`: list what is in force **and began inside
  the period** (a needs-you fact's time, a wait's `since`, the owner-wait's `at`, the idle state's time), kinds on,
  project not muted. One note if the list is not empty.

Every start time but a dialog's is folded from the log, so a serve restarted at 02:00 still summarises a needs-you
from 01:00. A serve started after the end sends none, by the same `notifyDue` T-2186 added. The tick is fine for the
end; no timer. This is one pure function with a table and one rule.

### The API and the write route

- `GET /api/settings`: `path`, `rev`, `error`, `settings` (the file's own values), `defaults`, `projects`
  (`name, stopped, muted, mute_until`), `left_behind` as its own key, `quiet {now, end}`, `notify` (Fragile 8).
- `POST /api/settings`: `{base, settings}`; 409 with the current answer, 400 with `Validate`'s message. The page
  sends back the document it read with one value changed.
- `POST /api/settings/test`: keep.
- Both POST paths go into `writeRoutes` (`web.go:213-221`) and the guard's `webWriteRoutes`
  (`internal/guard/shell.go:748-756`); a test holds the two lists equal.
- No `web.control` gate: it is a project's switch for agent control (`internal/web/rows.go:58-64`), and Setup's own
  writes are not behind it either.

### The guard item

Keep it; it is small. Shell writers and the editor tools share `checkWrite` (`internal/guard/guard.go:479`), so one
path check there covers both. It is the guard's first rule for a path outside the repo (`guard.go:503`: "Outside the
repo is not limited"), so write it as its own check before the profile, for every role, the lead included. The
guard's own stance holds: an accident guard, not a barrier (`shell.go:50-57`).

### The split and its order

- Task A alone cannot merge: the merge slot runs deadcode without tests (`Makefile:115`, `:348-351`) and nothing
  reachable from `main` would call `internal/settings`. Put `obor settings` in A as its caller.
- C holds two unrelated mechanisms. The delay is the owner's complaint; the summary is the part with open design.
  Split them.
- D and E are not parallel for E's e2e rows; E follows D.

Proposed:

| Task | Holds | After |
| --- | --- | --- |
| A | `internal/settings` (type, `Path`, `Load`, `Validate`, `Save`, `Decide`, `QuietAt`), `osnotify.Note.Kind`, `obor settings`, help | none |
| B | `Kind` at the six call sites; `Options.Settings`; `Decide` in `notify` (nil on a suppressed note) and in `restart.go`'s closure | A |
| C | The delay: `blockedRule`'s filter, `needsNoteRule`, the owner-wait note rule, the wake timer | B |
| F | The quiet summary, derived | C |
| D | The three web routes, `muted` on `/api/projects`, the guard rows, `obor setup rename`'s step, README | A |
| E | The page | D |

Two chains, `A → B → C → F` and `A → D → E`, run side by side. B, C and F touch the same files in `internal/app`,
so they are in sequence.

## The owner's seven questions

1. **Default delay of 1 minute with no file: yes.** The 12-13 note came at 32 s. Tell him the note arrives exactly
   at the delay only with the wake timer, and that the delay also covers `obor idle --owner`.
2. **JSON: yes.** One format, the standard library, and the page is the main writer, so comments matter little.
3. **Quiet hours: keep, in the derived form, as the last task.** Be plain about what they buy: obor's notes are
   silent banners on this machine, so quiet hours do not protect sleep, and Focus already hides banners. What they
   add is one morning note per project of what still holds, in place of a pile that includes what ended. None breaks
   through, except `restart_failed` (Fragile 7). If he already runs a night Focus and does not mind the pile, cut
   them: nothing else depends on them.
4. **A mute ends in silence: yes.** The sidebar keeps the needs-you; a struck bell shows the mute.
5. **Only the mute in the first version.** See the cut table; T-2186 removed the main reason for per-project kinds.
6. **Agents may not write the file: yes, every role, the lead too.** A lead that can mute the notes about its own
   stops is the wrong default. The cost: the owner cannot ask the lead to mute a project; he uses the page.
7. **A worker at a dialog is `dialog`: yes.** Optional, and cheap: give it the same title as the lead's
   (`obor: <p>: <agent> waits on you`; the fact carries the pane and, for trust, the agent), so one kind shows one
   title on the page.

## Design concerns

- The doc's own concern is right: the true signal is "the owner is looking at that pane". The delay is a proxy that
  also delays the notes he wants when he is away. Research the focused pane after this ships, as the doc says.
- The settings page is the first machine-level writer in obor web. Each later section ("Other settings the page
  could hold later") will want the same file, write route and guard row; check slots is the one with a real defect
  behind it (projects can disagree about one machine-wide limit). Keep the section list short until one is asked
  for.

## Sync (after reading `settings-plan-astra.md`)

I spot-checked the claims I concede to: a write path refuses GET (`internal/web/web.go:276-293`), the guard's shell
path returns before `checkWrite` for an unrestricted role (`internal/guard/guard.go:430-437`), record times are whole
seconds (`internal/app/event/log.go:486`), a project name may hold a dot (`internal/config/validate.go:183-185`).

### The lead's nine

1. **Quiet summary: merged form.** Astra's 07:59:50 case breaks my rule as I wrote it ("began inside the period").
   Keep it derived, but test membership by the note's **due** time: an occurrence is in the summary when its due time
   (start plus its delay) fell in `[start, end)`, it is still in force, and it passes the same eligibility the note
   rules use (so no message-task fact, no muted project). The 07:59:50 dialog is due at 08:00:50 and goes as a normal
   note. I hold against identities in memory: serve restarts on every new binary, and a summary that a night install
   silently cancels is worse than the edge the derived form leaves (a mute or a kind changed mid-period can admit an
   item that was dropped, not held). The only memory is the period's end.
2. **A file that does not load: concede.** The defaults, strict, in every process. Last-good makes a long-running
   serve, a restarted serve and the detached restart disagree about one file, and failing open is the right direction
   for the channel that tells the owner an agent is stuck. One strict `Load`; log once per changed error; the page is
   read only. Unknown keys are errors too; I drop the reader-warns exception.
3. **Per-project kinds: merged form.** The file key and the two lines in `Decide` go in from the first task, and the
   Projects table shows what differs, read only. The Customise editor (On, Off, Inherit) is built only if the owner
   says yes at question 5. My reason stands: T-2186 already stops idle notes for a project with no running lead, and
   a mute covers the rest. If it is built, astra's rule is right: an explicit On or Off is kept even when equal to
   the machine's value.
4. **`quiet.days`: hold the cut; concede `enabled`.** Astra is right that deleting `quiet` cannot keep the hours of a
   switched-off schedule, so the schedule gets `enabled`. Days stay out: weekday-of-start logic, its DST rows and a
   component, for nights that are every night. Absent later means every day.
5. **Write route: concede.** `POST /api/settings/save`, one typed edit plus `base` per gesture. Two reasons I missed:
   `GET` and `POST` cannot share `/api/settings`, and a mute preset ("until tomorrow at 08:00") must be resolved on
   the host, not in a phone's browser (`docs/design.md:51`: serve ships the predicate). Both reviews agree on no
   dotted paths.
6. **`obor settings`: concede the cut.** Astra's split gives the reader its first caller in serve and moves the
   writer to the routes task, so deadcode needs no CLI. An agent can read `GET /api/settings`; effective values do
   not explain a past note anyway.
7. **`restart_failed` in quiet hours: hold, as an owner sub-question of 3.** Dropped means a lead whose handoff
   restart failed at 03:00 is found dead with no trace on screen: no needs-you exists for it and the detached run
   cannot join a summary. Notes are silent, so breaking through costs a banner in the morning's list. If the owner
   wants "none breaks through" kept pure, the alternative is astra's: dropped, and the page says so.
8. **`muted_until`: concede.** One field everywhere (0, -1, Unix seconds). What mattered was one shape; the design's
   existing field is the smaller change.
9. **The split: concede to astra's five**, below.

### Others

10. **The needs-you note path: concede.** I proposed one note rule for every needs-you fact. Astra's form (the
    ordinary note stays the first line's `after`; only a dialog's owner effect is the delayed step, gated on that
    line's recorded key) is safer: my rule with `notifyDue(fact time, start)` would drop the note of a needs-you whose
    line was not yet recorded when serve restarted, and whole-second record times against a subsecond start can drop
    a fresh one at delay 0. Use the replay boundary to tell a replayed wait from a live one, as astra says.
11. **The project key: concede.** I wrote that serve's name and the registry's are the same; `local.json` can
    override `project.name`, so they can differ. Policy is keyed by `project.NameAt(root)` in serve and in the
    detached restart.
12. **The save lock: concede.** A file lock (`project.NewLock`, `project.WritePrivate`), not a mutex in one server.
13. **The guard check's place: concede.** Ahead of the exemptions in both the editor and the shell path, role-less
    owner exempt; `checkWrite` alone misses the lead's shell writes.
14. **The worker dialog's title: concede.** It keeps its line, title and target; I drop my optional retitle.
15. **Idle in the summary: hold lightly, with 7.** One more owner sub-question of 3: an unacknowledged idle state
    whose ping fell due in the night is cheap to list in the derived form. Astra drops it with no recap.
16. **`obor setup rename` moves the entry: hold, as optional.** Compatible with astra's "never delete
    automatically". A line in task 4, or a later task.
17. **Accepted from astra, not in my review:** the worker usage-limit alarm's catch-up gap
    (`internal/app/stopwake.go:83-97`, `:148-172`); a kick of the loop when an owner-wait begins or ends; the absent-file
    base token; the test note allowed while the file is bad; `route.project` left empty for `#/settings/<project>`;
    time fields committed on blur or Enter.

Agreed by both with no change: the machine file, JSON, the decision order, suppression returns nil, the injected
settings loader, one wake timer, no size-and-mtime cache, no `settings.Due`, no `held` count, both POST paths in
`writeRoutes` and `webWriteRoutes`, the head card reports the machine's desktop backend only, "this machine".

### One merged split

| Task | Holds | After |
| --- | --- | --- |
| 1. Read, classify, enforce | `internal/settings`: the type (with `projects.<name>.kinds` and `quiet.enabled`), strict `Load`, `Validate`, `Decide`, `QuietAt`. `Note.Kind` at every sender. The injected loader. `Decide` in `notify` (nil on suppression) and in `cmd/obor/restart.go`'s closure, keyed by `NameAt`. The worker-alarm catch-up check. Module map, boundary and budget entries. | none |
| 2. Delayed waits and the wake | `blockedRule`'s age filter before the pick; the delayed owner effect of a dialog needs-you (pane still blocked); the owner-wait note as a rule keyed by the wait's seq; live per-wait memory; the one timer. | 1 |
| 3. Quiet summary | Derived by due time in the period, on task 2's eligibility and timer. `restart_failed` and idle per the owner's answer. | 2 |
| 4. Save, routes, guard | `Save` under the file lock; `GET /api/settings`, `POST /api/settings/save` (typed edits, host-resolved mute presets), `POST /api/settings/test`; the guard's path check and web rows; optionally rename's step. | 1 |
| 5. Page and sidebar | The page; `muted_until` on `/api/projects` with its TypeScript types and the rebuilt embedded page in one change; the Projects table's read-only "differs" column, and Customise only on the owner's yes; README and the lead's contract docs. | 4 |

Chains `1 → 2 → 3` and `1 → 4 → 5` side by side; one release after both.

### For the owner's list

Beyond the seven: (a) question 3 gains two sub-questions, a failed restart in quiet hours (shown or dropped) and idle
in the morning summary (listed or not); (b) question 5 becomes "the editor for per-project kinds now or later", the
file supporting it either way; (c) quiet hours every day, no weekday chips, in the first version.
