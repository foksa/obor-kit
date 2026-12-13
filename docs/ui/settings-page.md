# The Settings page

Design (private): https://claude.ai/artifact/91kgSFi873t7RwzcA28AVZ

Four boards: the page wide and dark with its default state; its states in light (quiet hours now, macOS off, the file
does not load, a test note, a save conflict, a project customised, the mute menu, settings left behind, the row on a
project's Setup page); the page at 390 px; and a timeline of how the wait delay, quiet hours and a mute decide a note.

## Why

obor has no setting of its own for the machine. A project has its committed `.obor/config.json` and its per-machine
`.obor/local.json`; `~/.obor` holds `projects.json` and state. The owner gets notifications he cannot tune. Two from
13 December, traced in lit-site-manager's `serve.log`:

- 12:23:17, the first second of serve's start: "obor: lit-site-manager is idle", a reminder that fell due while serve
  was down. T-2186 fixes it (no catch-up notes, and no idle note without a lead running).
- 12:23:49: "obor: lit-site-manager: lits-lead waits on you", 32 s after the owner started the lead himself and while
  he sat at its pane. It is `blockedRule`'s note (`internal/app/blocked.go`): the lead stopped at a dialog, and the note
  goes on the first pass that sees it. obor-kit's `serve.log` has 41 of these for `ob-lead` alone.

The design adds one page, Settings, for what belongs to this Mac rather than to a project. Its first and only full
section is notifications: each kind on or off, a delay before a "waits on you" note, quiet hours, and per project a
mute or kinds that differ. Its values live in one new file, `~/.obor/settings.json`.

## Read this first: every owner notification today

Every note goes through `App.notify` (`internal/app/toast.go`), except the failed background restart, which
`internal/launch/self.go` sends through the same notification chain (`cmd/obor/terminal.go`: the obor app, D-Bus,
the terminal's toast, osascript). A note carries its project (`Group`) and the page a click opens (`Target`), never
its kind; the kind is only inside its `Key` string.

| Kind (new key) | Title today | Sent by | When |
| --- | --- | --- | --- |
| `needs_you` | `obor: <p> needs you` | `needsRule` (`needs.go`), as the first lead line's `after` | once per needs-you fact: a check RED, a worker's `Blocked:` report, a held merge, the nightly's verdict, stalled, exited, a failed review start; the 30/60-min repeats line the lead only |
| `needs_you` | `obor: <p> needs you` | `stopAlarmRule` (`stopwake.go`) | a briefed role agent still stopped 30 min after its usage-limit wake |
| `dialog` | `obor: <p>: <agent> waits on you` | `blockedRule` (`blocked.go`) | the lead or a role agent at a dialog (pane status `blocked`), once per wait, on the first pass that sees it |
| `dialog` | `obor: <p> needs you` | `needsRule`, for a needs-you of reason `blocked` (the watchdog) or task `trust` (`trust.go`) | a lane's worker at a dialog, or a serve-made start held at "Trust this folder?" |
| `lead_asks` | `obor: <p> waits on you` | `idleCall` (`idle.go`), synchronously, before `obor idle --owner` replies | the lead stops to wait on the owner's answer |
| `idle` | `obor: <p> is idle` | `idlePingRule` (`idle.go`) | 30 min after an unacknowledged idle line; or an owner-wait that ran out after 12 h |
| `restart_failed` | `obor: <p>: <agent> restart failed` (or `stop`) | `scheduledFailed` (`launch/self.go`) | a detached `obor restart`/stop failed |

The page names the kinds by what the owner sees, not by the code: a worker at a dialog is `dialog`, though a needs-you
fact carries it. Every lead line stays as it is: settings change what the owner is shown, never what the lead is told.

## Where a setting lives

### One machine file: `~/.obor/settings.json`

- Path: `project.StateHome(env)/settings.json`, so `OBOR_STATE_HOME` moves it as it moves `projects.json`.
- Format: JSON, as `config.json` and `projects.json` are; read with the standard library. Mode 0600. A file absent
  means every default; the page's first change writes it.
- Writers: obor web (the page) and a hand edit. Readers: each project's serve, `obor restart`'s detached run, obor web.
  The file is read at each decision, cached on its size and modification time, so a change acts on the next note with
  no restart.
- A file that does not load (bad JSON, a value out of range, an unknown key) is an error, never half-applied: serve logs
  it once per change of the file ("settings: ~/.obor/settings.json line 7: …; notifications follow the defaults") and
  the page shows it and turns read only. An unknown key fails like `obor config validate` does, so a typo in a hand
  edit never silently does nothing.

Shape (version 1). Every key is optional; the defaults are in the comments here and in the Go type's field comments,
which are its reference as `config.Data`'s are:

```json
{
  "version": 1,
  "notifications": {
    "kinds": { "idle": false },
    "wait_delay": 60,
    "quiet": { "from": "22:00", "to": "08:00", "days": ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] },
    "projects": {
      "foksa-dev": { "mute": "2026-12-13T18:00:00+01:00" },
      "old-site": { "mute": "on" },
      "city-defender": { "kinds": { "idle": false, "restart_failed": false } }
    }
  }
}
```

- `kinds.<kind>`: `true` or `false`; absent is `true`. Five keys, the table above.
- `wait_delay`: seconds a `dialog` or `lead_asks` state must last before its note goes, 0 to 3600. Default 60
  (open question 1). Seconds as an integer, as `commands.<name>.timeout` is.
- `quiet`: absent, no quiet hours. `from` and `to` are local `HH:MM`; `to` before `from` crosses midnight; `days` names
  the day a quiet period starts on (Friday 22:00 to Saturday 08:00 is Friday's).
- `projects.<name>`: keyed by the name `projects.json` uses. `mute` is `"on"` (until unmuted) or an RFC 3339 time (until
  then; a time passed is no mute, and the page's next save drops it). `kinds` is the same map as above and wins over
  it for that project. No other key: the delay and quiet hours are the owner's, not a project's.

### Why the project override is in this file and not in `local.json`

`local.json` merges into `config.json` key by key and validates against `config.Data`. A `notifications` key there would
be legal in the committed `config.json` too, so one person's mutes could land in a shared repo. The page would also
write a file in every project's checkout, and a stopped or renamed project's file would be out of its reach. One file,
keyed by project name, has one writer and one reader path. The cost: a renamed project loses its entry, which the page
shows as "settings left behind" with Remove (board 2).

### What stays per project in `config.json`

Everything `config.Data` has today: it is about the project's work and is shared by everyone who clones it. Roles,
difficulty, models, kinds, `lanes.count`, `web.control`, `merge.*`, `rules.*`, `nightly.*`, `commands`, `checks.output`,
`reviews.dir`, `project.*`, `agents.handoff_tokens`, `agents.docs_dir`. `local.json` keeps overriding them per machine.
`settings.json` never holds a key of `config.Data`, and a project's config never holds a notification setting.

## How serve decides a note

At the moment a note would go, one pure function decides (`settings.Decide(s, project, kind, now)`):

1. The file does not load: the defaults.
2. The kind is off for this project (its `kinds` entry, else the machine's): not shown, "off in settings".
3. The project is muted now: not shown, "muted".
4. Quiet hours now: held, "quiet hours".
5. Else shown.

`App.notify` already logs each title's result once ("not shown: …" in `serve.log`), so a missing note says why.

**The wait delay** is earlier, in the rule: a `dialog` or `lead_asks` note is not due until its state has lasted
`wait_delay`, and goes only if the state still holds then (board 4, first two rows). Each rule has the moment its state
began already:

- `blockedRule`: the wait's `since`. A wait younger than the delay is skipped this pass; a pane that leaves `blocked`
  ends the wait, so it never gets a note.
- A needs-you of reason `blocked` or task `trust`: the fact's time. The lead's line still goes at once; the owner's note
  leaves the line's `after` and becomes its own step, due at the fact's time plus the delay, shown if the fact is
  still in force.
- `obor idle --owner`: the wait's record time. The note leaves `idleCall` and becomes a rule keyed by the wait's seq,
  due at its time plus the delay, shown if the wait is still in force. The owner's typed prompt to the lead
  (`idle.ack{typed}`) ends the wait, so answering in time sends nothing. The call's reply is unchanged.

serve's tick is 30 s (`opt.Tick`), too coarse for a 30 s delay: the loop's next wake includes the earliest note due.
T-2186 puts "due before this serve's start → skip" in one pure function; the delay's "due yet, still holds" sits beside
it.

**Quiet hours** hold notes, then summarise (board 4, third row). At the first pass at or after the period's end, each
serve that held at least one note in it sends one note for its project if something is still in force then: needs-you
facts, agents at a dialog, the lead's wait on the owner, counting only kinds that are on and not when the project is
muted. Title `obor: <p> needs you` when a needs-you is among them, else `obor: <p> waits on you`; body the first
three items ("T-41: check RED · ob-rev waits at a dialog"); target the project page; key `<p>/quiet/<the end, Unix
seconds>`. What ended in the night sends nothing. The held count is serve's memory: a serve restarted inside the
period sends no summary for notes held before it, and one started after the end sends none (T-2186's rule).

**A mute** drops notes and sends nothing when it ends (board 4, last row); the project's needs-you stays in the sidebar
and on its page. A mute is the owner saying "not this project now".

## Structure

### Address and navigation

- `#/settings`, a page of no project, as Help is. The sidebar's first group becomes Fleet, Help, Settings; the crumbs
  show "Settings". Its icon is three sliders, not Setup's gear, so the two are told apart.
- `#/settings/<project>` opens the same page scrolled to that project's row with its Customise open. A project's Setup
  page links there.
- A muted project gets a struck bell beside its count in the sidebar, titled "notifications muted until 18:00".

### Regions, top to bottom

1. **Head:** "Settings", "this Mac, for every project · saved at once to `~/.obor/settings.json`", and the save state
   on the right ("Saved 12:41", "Saving…", or the error).
2. **Notifications card:** whether notes reach the owner, by which path, and "Send a test note". Its states replace it
   (board 2).
3. **What notifies you:** five rows, one per kind: a switch, its name, what raises it, and the title it shows (mono,
   muted). `dialog` and `lead_asks` carry an amber chip with the delay ("after 1 min"; none at 0).
4. **Wait before "waits on you":** a segmented control, At once · 30 s · 1 min · 2 min · 5 min, and one line. A
   hand-edited value outside those shows as a sixth, selected segment ("90 s").
5. **Quiet hours:** a switch, From and To (time fields), the days (seven toggle chips), and one line on the summary.
   Off: the fields stay, disabled, with their last values.
6. **Projects:** every project in `projects.json`, stopped ones dimmed, then any entry left behind. Columns: Project,
   Notes (a pill: on; amber "muted · until 18:00" or "muted"), Kinds ("as this Mac", or the kinds that differ, e.g.
   "idle off"), and Mute…/Unmute and Customise. A muted row has the amber inset edge Setup uses for a paused model.
   - Mute… opens a menu: for 1 hour, for 3 hours, until tomorrow at the end of quiet hours (08:00 without them), until
     I unmute it.
   - Customise opens the row in place: each kind with a three-way control, "This Mac · on|off" · On · Off. The first
     follows the switch above; On or Off holds for that project. A row that differs has the accent inset edge.
7. **Each project's own setup:** one card naming what is set per project and linking each project's Setup page.

No unsaved state and no dock: each change saves at once, as Setup's pause does. Nothing here is a commit.

### States

| Where | State | Shown |
| --- | --- | --- |
| page | loading | "loading…", as every page |
| page | no file yet | the defaults, no remark; the first change writes the file |
| head card | on | green bell, "Notifications are on", "through the obor app · macOS allows them" (or "through herdr's toast", "through the desktop's notifications", "through osascript (Script Editor)") |
| head card | quiet now | amber moon, "Quiet hours · until 08:00", "3 notes held in 2 projects. At 08:00 one note per project for what still needs you." |
| head card | macOS denies obor | red, "macOS shows no obor notes", where to turn them on; "this page cannot" |
| head card | file does not load | red, the path and the error, "notes follow the defaults until it is fixed by hand; the page is read only"; every control disabled |
| head card | after a test | blue, "Test note sent · shown through the obor app at 12:44", or the reason it was not shown |
| save | conflict | amber line: the file changed since the page read it (a hand edit, another tab); "your change was not saved; the page shows the file as it is now" |
| save | error | red line under the head with the server's error (disk full, permission) |
| projects | none | "No project on this Mac yet." The notification sections stay: they apply to the first one |
| projects | many | the table grows; names ellipsise at 240 px with the full name as title |
| projects | left behind | below the list: name, "not a project on this Mac any more", what it held, Remove |

The test note always shows, whatever the kinds, mute or quiet hours say; it names that state if one would hold a real
note ("quiet hours now: real notes are held").

### Narrow width

At 860 px and under, the shell's bar and top bar apply. At 700 px and under (board 3): a kind's row puts the switch on
the right at 44 × 26 and drops the title example (it stays as the row's title attribute); the segmented controls fill
the width at 40 px high; From and To sit side by side at 44 px; the days are one letter each with full names as labels;
a project is a block with its two buttons side by side at 44 px; Mute… opens a Drawer sheet (as `LinkSheet` does)
instead of a menu. Nothing scrolls sideways at 390 px.

## Components and data

| Region | Component | Reads |
| --- | --- | --- |
| page | `web/src/pages/Settings.svelte` (new) | `GET /api/settings` through `Live`, every 5 s and after each save |
| switches | `web/src/ui/Toggle.svelte` (new): ui-sdk `Switch` | `settings.notifications.kinds` |
| delay | `web/src/ui/Segmented.svelte` (as is) | `wait_delay` |
| From, To | `web/src/ui/TimeField.svelte` (new): ui-sdk `TimeInput` | `quiet.from`, `quiet.to` |
| days | `web/src/ui/Days.svelte` (new): seven ui-sdk `Toggle`s in a group | `quiet.days` |
| project rows | in the page; `Pill`, `Rel` (mute end), ui-sdk `Menu` (Mute…), `Drawer` on a phone | `projects[]`, `settings.notifications.projects` |
| head card | in the page, `Dot` | `notify`, `quiet`, `error` |
| sidebar glyph | `web/src/App.svelte` | `/api/projects` rows' `muted_until` |
| Setup row | `web/src/pages/Setup.svelte`, a card under Web | `GET /api/settings` once |

The rules the page shows (the effective value of a kind for a project, "as this Mac" or what differs, "muted · until
18:00", the end of "until tomorrow", whether quiet hours are on now) are pure functions in `web/src/lib/settings.ts`,
with their table tests. They mirror `internal/settings`; the server's answer carries `quiet.now` and each project's
effective kinds, so the page never decides a note on its own.

No new token in `app.css`: the amber, green, red and blue states are `--wait`, `--ok`, `--bad`, `--info`.

## New data and endpoints

Each is its own item.

1. **`internal/settings` (new package): the file and the decision.** `Path(env)`, `Load(env)` (cached on size and
   mtime; an error never half-applies), `Validate`, `Apply(changes)`, `Save(env, base, s)` (temp file and rename,
   0600; refused when the file's revision is not `base`), and the pure `Decide(s, project, kind, now)`,
   `QuietAt(s, now) (on bool, end time.Time)` and `Due(start, delay, now)`. The revision is the file's sha256, first 12
   hex digits, as `config_rev` is for config.
2. **A note's kind.** `osnotify.Note` gets `Kind`, a closed set (the five keys; a test note and a summary have their own
   two). Every call site in the table above sets it; `App.notify` and `scheduledFailed` call `Decide` with it. The key
   strings stay.
3. **`GET /api/settings`** (read only):
   - `path`, `rev`, `error` (the load error, "" when none);
   - `settings`: the file's values with the defaults filled in;
   - `projects`: `[{name, stopped, mute_until, muted, kinds}]`, every name in `projects.json` with its effective kinds,
     then `left_behind`: entries whose name is no project;
   - `quiet`: `{now, end}`;
   - `notify`: `{path: "app"|"dbus"|"terminal"|"osascript"|"none", authorization: "allowed"|"denied"|"unknown"}`, from
     the same checks the chain makes (`appNotifyCapable`, the app's status file in `~/.obor/notify`, D-Bus on Linux).
   - `held`: `{notes, projects}`, the notes held in the quiet period now. serve holds that count; obor web asks each
     running serve on its socket, or the item drops it and the head card says only "Quiet hours · until 08:00".
4. **`POST /api/settings`** (a write route, so the page's same-origin check and the guard's list of web writes cover
   it): `{base, changes: [{key, value}]}` with keys as paths (`notifications.kinds.idle`,
   `notifications.projects.foksa-dev.mute`), a `null` value removing a key. obor web writes the file itself: the file is
   the machine's, not a project's, and no serve owns it. 409 with the current answer when `base` is old; 400 with
   `Validate`'s message.
5. **`POST /api/settings/test`**: shows a test note through the machine's chain (the app, D-Bus, osascript; no terminal
   is needed), bypassing `Decide`, and answers its result as `App.notify` logs it ("shown through app", "not shown:
   notifications are off for obor in System Settings").
6. **`muted_until` on each `/api/projects` row** (Unix seconds; -1 until unmuted; 0 not muted), for the sidebar.
7. **The delay in the rules** (`internal/app`): `blockedRule`'s skip, the needs-you note of a dialog as its own step, the
   owner-wait note as a rule, and the loop's wake at the earliest note due.
8. **The quiet summary** (`internal/app/quiet.go`, new): the held count per project and the rule that sends the summary.
9. **`obor settings`**: prints the path, the revision, the load error if any, and the effective values one per line
   (`--json`: the `/api/settings` answer without `held`). Read only: the page and a hand edit change it. It lets an
   agent answer "why did no note come?" without the page.
10. **The guard keeps agents out of the file.** An agent could mute the owner by editing `~/.obor/settings.json`. The
    guard denies a Write or Edit to that path for every role, and a shell write to it where it can see one; the web
    route is covered by item 4. Open question 6.

## Other settings the page could hold later

Not designed here; each needs its own brief.

**Belong on Settings (machine-wide by nature):**
- **Check slots:** `checks.heavy_at_once`, `checks.cpus_per_check`, `checks.slot_dir`. The slot directory
  (`/tmp/obor-check-slots` by default) is one for the whole machine, yet each project sets how many slots it holds, in
  its `config.json` or `local.json`, so two projects can disagree about the same slots. The machine value would move
  here, a project's value staying as an override.
- **Notification sound:** obor's notes are silent (`osnotify` passes none). A sound per kind fits the notifications
  section.
- **The default terminal for a new project:** herdr, hc or Rex (`terminal.Default`; each project records its own in
  `.obor/state/terminal-kind`).
- **obor web's address:** `--listen` and the Tailscale name, today a flag of the `obor.web` launchd agent. Read only at
  first.
- **Nightly times across projects:** a read-only line of each project's `nightly.at`, to spread them; the value stays
  per project.

**Belong on a project's Setup page instead** (one project, one machine: `local.json`): `lanes.cpus`, `lanes.env`,
`lanes.dir`, `agents.handoff_tokens`.

**Stay in the browser:** the theme (`localStorage` `obor-theme`).

**Stay hand-edited, on no page:** `rules.deny_commands`, `rules.protected_files`, `merge.by_path`, `checks.output`'s
patterns, `commands`. They are config as code and are reviewed in commits.

## Change list

Five tasks by file. A and B first (B needs A's package); C, D and E after B, at the same time. T-2186 lands before C,
which builds on its catch-up function in the same rules.

### Task A: the settings file (Go)

- `internal/settings/settings.go` (new) and its table tests: the type with its field comments, `Path`, `Load`,
  `Validate`, `Apply`, `Save`, `Decide`, `QuietAt`, `Due` (item 1).
- `internal/osnotify/osnotify.go`: `Note.Kind` and its closed set (item 2). `app.go`'s spool note carries it only if the
  app wants it; it does not today.
- `docs/module-map.md`: the new package's line (the lead's file).

### Task B: notes obey the settings (Go, `internal/app`, `internal/launch`)

- `internal/app/toast.go`: `notify` calls `Decide`; a held note counts toward the project's quiet summary.
- `internal/app/needs.go`, `stopwake.go`, `blocked.go`, `idle.go`: each note sets its kind; a needs-you of reason
  `blocked` or task `trust` is `dialog`.
- `internal/launch/self.go`: `scheduledFailed` sets `restart_failed` and calls `Decide` with the project's name.
- Tests: `Decide`'s table is task A's; here one rig row per kind that a kind turned off sends nothing, and one that a
  mute does.

### Task C: the delay and the summary (Go, `internal/app`)

- `blocked.go`: skip a wait younger than the delay.
- `needs.go`: the owner's note of a dialog needs-you as its own step, due at the fact's time plus the delay.
- `idle.go`: `idleCall` no longer toasts; a rule sends the owner-wait note at the wait's time plus the delay if the wait
  is still in force.
- `quiet.go` (new): the summary (item 8). `serve.go` or the loop: the wake at the earliest note due.
- Tests (rig, bubble): the 12-13 case (a lead at a dialog answered in 23 s sends nothing; still blocked after the delay
  sends one); `obor idle --owner` answered by a typed prompt within the delay sends nothing; a quiet night with one
  state still in force and one ended sends one summary naming the first.

### Task D: endpoints and CLI (Go)

- `internal/web/web.go`: `GET /api/settings`, the two write routes in `writeRoutes`, `muted_until` in `/api/projects`
  (items 3 to 6). `held` asks each running serve (a new socket request in `internal/app/wire`), or is left out; say
  which in the report.
- `cmd/obor/settings.go` (new) and `internal/help/help.go`: `obor settings` (item 9).
- `internal/guard`: the deny of agent writes to the file (item 10, if the owner says yes).
- `README.md`: a short "Settings" section (where the file is, what it holds). `docs/design.md`'s notification and
  state-home sections are the lead's.

### Task E: the page (web)

- `web/src/lib/route.ts`: the `settings` route, with an optional project; `href.settings(project?)`.
- `web/src/lib/settings.ts` (new) and its test: the page's pure rules.
- `web/src/client/types.ts`, `web/src/client/api.ts`: `Settings`, `api.settings`, `api.saveSettings`, `api.testNote`,
  `muted_until` on a project row.
- `web/src/ui/Toggle.svelte`, `TimeField.svelte`, `Days.svelte` (new), each a thin ui-sdk wrapper styled from
  `data-slot` and state attributes over `web.css`, with a test like `Segmented.test.ts`.
- `web/src/pages/Settings.svelte` (new): the regions and states above. Each change posts at once with the page's last
  `rev`; a 409 reloads and shows the conflict line. The state lines are in an `aria-live="polite"` element.
- `web/src/App.svelte`: the sidebar item, the route, the crumb, the struck bell on a muted project.
- `web/src/pages/Setup.svelte`: the Notifications card under Web, read only, linking `#/settings/<project>`.
- Tests: the pure rules as tables; one e2e row that a switch saves and survives a reload, one that a stale `rev` shows
  the conflict line.

**Release:** A to E together. The page without B changes nothing the owner gets.

## Concern

The delay is the fix that fits what obor knows, but the real signal is "the owner is looking at that pane". The owner
works in the lead's pane much of the day, and obor-kit's log has 41 `ob-lead` dialog notes; how many came while he was
looking at it, the log cannot tell. herdr hides its own popups for the
active tab, so it knows; obor's terminal port (`port.Pane`) has no focused field. A research item on reading the focused
pane from herdr, hc and Rex would let serve skip those notes at any delay. Recommendation: ask for it after this ships,
with the delay kept as the fallback.

## Open questions for the owner

1. **The delay's default is 1 minute, with no file.** That changes today's behaviour for everyone on upgrade: a dialog
   answered within a minute sends nothing. Recommendation: yes; the 12-13 note came at 32 s.
2. **The file is JSON** (`~/.obor/settings.json`), as `config.json` and `projects.json` are. TOML allows comments but
   is a second format for one file. Recommendation: JSON.
3. **Quiet hours, or macOS Focus alone?** Focus already silences banners, but piles them up in Notification Center,
   including what ended in the night. obor's quiet hours send one summary of what still holds. Should any kind break
   through them? Recommendation: keep them, and none breaks through.
4. **When a mute ends, nothing is sent.** Quiet hours end with a summary; a mute does not. Recommendation: yes, as
   designed.
5. **Per-project kinds in the first version, or only the mute?** They cost one map in the file and the Customise row.
   Recommendation: include them.
6. **May agents write `~/.obor/settings.json`?** Recommendation: no; the guard denies it (item 10).
7. **A worker at a dialog counts as "An agent waits at a dialog"** (with the delay), not "Something needs you", though a
   needs-you fact carries it. Recommendation: yes; the owner sees the same thing either way.
