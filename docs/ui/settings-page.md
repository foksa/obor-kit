# The Settings page

Design (private): https://claude.ai/artifact/91kgSFi873t7RwzcA28AVZ

What the tasks build is `docs/plan/settings.md`; where this page and the plan differ, the plan's "Decided" section
wins. The owner's answers (12-13) are in `docs/decisions.md`.

Four boards: the page wide and dark with its default state; its states in light (quiet hours now, the desktop denies
obor, the file does not load, a test note, a save conflict, a project customised, the mute menu, settings left behind,
Setup's link line, a time field being typed); the page at 390 px; and a timeline of how the wait delay, quiet hours and
a mute decide a note.

## Why

obor has no setting of its own for the machine. A project has its committed `.obor/config.json` and its per-machine
`.obor/local.json`; `~/.obor` holds `projects.json` and state. The owner gets notifications he cannot tune. Two from
13 December, traced in lit-site-manager's `serve.log`:

- 12:23:17, the first second of serve's start: "obor: lit-site-manager is idle", a reminder that fell due while serve
  was down (T-2186 skips catch-up notes).
- 12:23:49: "obor: lit-site-manager: lits-lead waits on you", 32 s after the owner started the lead himself and while
  he sat at its pane. It is `blockedRule`'s note (`internal/app/blocked.go`): the lead stopped at a dialog, and the note
  goes on the first pass that sees it. obor-kit's `serve.log` has 41 of these for `ob-lead` alone.

The page holds what belongs to this machine rather than to a project. Its first section is notifications: each kind on
or off, a delay before a "waits on you" note, quiet hours, and per project a mute or kinds that differ. Its values live
in `~/.obor/settings.json` (the plan's "The file").

## The kinds

Every note goes through `App.notify` (`internal/app/toast.go`), except the failed background restart, which
`internal/launch/self.go` builds and `cmd/obor/restart.go`'s notifier sends through the same chain (the obor app, D-Bus, the terminal's toast, osascript).

| Kind | Title | Sent by | When |
| --- | --- | --- | --- |
| `needs_you` | `obor: <p> needs you` | `needsRule` (`needs.go`), `stopAlarmRule` (`stopwake.go`) | a needs-you fact (a check RED, `Blocked:`, a held merge, the nightly, stalled, exited); a role agent still stopped 30 min after its usage-limit wake |
| `dialog` | `obor: <p>: <agent> waits on you`, or `obor: <p> needs you` | `blockedRule`; `needsRule` for a needs-you of reason `blocked` or task `trust` | the lead, a role agent or a lane's worker at a dialog, a start held at "Trust this folder?" |
| `lead_asks` | `obor: <p> waits on you` | `obor idle --owner` | the lead stops to wait on the owner's answer |
| `idle` | `obor: <p> is idle` | `idlePingRule` (`idle.go`) | 30 min after an unacknowledged idle line; an owner wait that ran 12 h |
| `restart_failed` | `obor: <p>: <agent> restart failed` | `scheduledFailed` (`launch/self.go`) | a scheduled restart or stop failed; it goes through quiet hours |
| `terminal_gone` | `obor: no terminal` | `App.tellOutage` (`outage.go`), on the desktop path alone | serve has had no terminal for 5 minutes; one note per terminal, naming the projects that wait for it |
| `internet_open` | `obor: open to the internet` | `Server.WatchInternet` (`internal/web/internet.go`), on the desktop path alone | a Tailscale Funnel rule opens obor web to the internet; one note, of no project, withdrawn once the rule is gone; it goes through quiet hours |
| `plugin` | `obor: plugin <name> is failing`, or `obor: plugin <name> changed on disk` | `Supervisor.notes` (`internal/plugins/notes.go`), on the desktop path alone | a plugin ended five times in a row, or its checkout is not the recorded commit; one note per plugin, of no project, withdrawn once a run lasts 30 s or the files are back; quiet hours hold it, and it goes after them if the state is still there |

The page names kinds by what the owner sees: a worker at a dialog is `dialog`, though a needs-you fact carries it.
Settings change what the owner is shown, never what the lead is told.

Defaults (the owner's "notes only when I have to act"): `idle` and `lead_asks` are off; `needs_you` goes to the owner
only while the project's lead is not running (`notifications.lead_handles_needs`, true by default), since a running
lead acts on it.

## Structure

### Address and navigation

- `#/settings`, a page of no project, as Help is. The sidebar's first group becomes Fleet, Help, Settings; the crumbs
  show "Settings". Its icon is three sliders, not Setup's gear.
- `#/settings/<project>` opens the same page at that project's row with Customise open; `route.project` stays empty,
  so the sidebar does not select the project.
- A muted project gets a struck bell beside its count in the sidebar, titled "notifications muted until 18:00".
- A project's Setup page keeps one link line: "Notifications are set for this machine, per project, on Settings ›". It
  reads nothing.

### Regions, top to bottom

1. **Head:** "Settings", "this machine, for every project · saved at once to `~/.obor/settings.json`", and the save
   state on the right ("Saved 12:41", "Saving…", or the error).
2. **Notifications card:** whether notes reach the owner through this machine's desktop backend (the obor app on macOS,
   D-Bus on Linux), and "Send a test note". Its states replace it, except a test's result, which shows as its own card under it so the
   head card's state (a denial, say) stays visible.
3. **What notifies you:** five rows, one per kind: a switch, its name, what raises it, and its title (mono, muted).
   With no file, "The lead asks you" and "A project is idle" show off. "Something needs you" has a checkbox under its
   text, "only when no lead is running · while the lead runs, it acts on these", checked by default
   (`lead_handles_needs`; machine-wide, no per-project value). `dialog` and `lead_asks` carry an amber chip with the
   delay ("after 1 min"; none at 0). The failed restart's row says "shows in quiet hours too".
4. **Wait before "waits on you":** a segmented control, At once · 30 s · 1 min · 2 min · 5 min, and one line ("Answer
   it sooner and no note goes"). A hand-edited value outside those shows as a sixth, selected segment ("90 s").
5. **Quiet hours:** a switch, From and To. Every day; no weekdays. Off keeps the times, disabled. One line: "At 08:00,
   one note per project listing what fell due in these hours and is still open. What you answered or what ended sends
   nothing; idle is never listed."
6. **Projects:** every project in `projects.json`, stopped ones dimmed, then any entry left behind. Columns: Project,
   Notes (a pill: on; amber "muted · until 18:00" or "muted"), Kinds ("as this machine", or what differs, "idle off"),
   and Mute…/Unmute and Customise. A muted row has the amber inset edge; a customised row the accent edge.
   - Mute… opens a menu of the server's `mute_choices` (1 hour, 3 hours, until the end of the next quiet period or
     08:00, until I unmute it), their ends worked out by obor, not the browser.
   - Customise opens the row in place: each kind with "This machine · on|off" · On · Off. The first follows the switch
     above (so "This machine · off" for idle and lead asks by default); On or Off holds for that project.
7. **Footer line:** "You change this file here or by hand. A project's lead may change it too; obor denies every other
   agent."

No unsaved state and no dock: each change saves at once, as Setup's pause does. From and To save on blur or Enter,
never per keystroke; an invalid time, or one equal to the other, stays in the field with its message and saves nothing.

### States

| Where | State | Shown |
| --- | --- | --- |
| page | loading | "loading…", as every page |
| page | no file yet | the defaults, no remark; the first change writes the file |
| head card | on | green bell, "Notifications are on", "through the obor app · macOS allows them" (or "through D-Bus") |
| head card | quiet now | amber moon, "Quiet hours · until 08:00", "Notes wait until 08:00; then one note per project for what fell due and is still open. A failed restart shows at once." No count |
| head card | the desktop denies obor | red, "macOS shows no obor notes", where to turn them on; "this page cannot" |
| head card | file does not load, or has an unknown key | red, the path and the error or key; the page is read only, every control disabled |
| test result card | after a test | its own blue card under the head card, "Test note sent · handed to the obor app at 12:44". It proves this machine's desktop backend only, not a terminal's toast |
| save | conflict | amber line: the file changed since the page read it; "your change was not saved; the page shows the file as it is now" |
| save | error | red line under the head with the server's error |
| projects | none | "No project on this machine yet." The notification sections stay |
| projects | many | the table grows; names ellipsise at 240 px with the full name as title |
| projects | left behind | below the list: name, "not a project on this machine any more", what it held, Remove |

The test note always shows, whatever the kinds, mute or quiet hours say.

### Narrow width

At 700 px and under (board 3): a kind's row puts its switch on the right at 44 × 26 and drops the title example (kept
as the row's title attribute); the segmented control fills the width at 40 px high; From and To sit side by side at
44 px; the needs-you checkbox row is 44 px high; a project is a block with its two buttons side by side at 44 px; Mute… opens a Drawer sheet (as `LinkSheet`
does). Nothing scrolls sideways at 390 px.

## Components

| Region | Component |
| --- | --- |
| page | `web/src/pages/Settings.svelte`, reading `GET /api/settings` through `Live` |
| switches | `web/src/ui/Toggle.svelte`: ui-sdk `Switch` |
| "only when no lead is running" | ui-sdk `Checkbox` |
| delay | `web/src/ui/Segmented.svelte` as is |
| From, To | `web/src/ui/TimeField.svelte`: ui-sdk `TimeInput`, committing on blur or Enter |
| project rows | `Pill`, `Rel` (mute end), ui-sdk `Menu` (Mute…), `Drawer` on a phone |
| head card | in the page, `Dot` |

Go decides every effective value (a kind for a project, a mute's end, whether quiet hours are on now); the page only
presents the answer. No new token in `app.css`: the states use `--wait`, `--ok`, `--bad`, `--info`.

## Data and tasks

The file, the decision, the endpoints and the guard are in `docs/plan/settings.md` ("Decided"); the work is its tasks
S1 to S5, the page itself being S5.

## Other settings the page could hold later

Not designed here; each needs its own brief.

**Belong on Settings (machine-wide by nature):**
- **Check slots:** `checks.heavy_at_once`, `checks.cpus_per_check`, `checks.slot_dir`. The slot directory is one for
  the whole machine, yet each project sets how many slots it holds, so two projects can disagree about the same slots.
- **Notification sound:** obor's notes are silent; a sound per kind fits the notifications section.
- **The default terminal for a new project:** herdr, hc or Rex (each project records its own in
  `.obor/state/terminal-kind`).
- **obor web's address:** `--listen` and the Tailscale name, a flag of the `obor.web` agent today. Read only at first.
- **Nightly times across projects:** a read-only line of each project's `nightly.at`, to spread them.

**Belong on a project's Setup page instead** (`local.json`): `lanes.cpus`, `lanes.env`, `lanes.dir`,
`agents.handoff_tokens`.

**Stay in the browser:** the theme (`localStorage` `obor-theme`).

**Stay hand-edited:** `rules.deny_commands`, `rules.protected_files`, `merge.by_path`, `checks.output`'s patterns,
`commands`: config as code, reviewed in commits.

## Concern

The delay fits what obor knows, but the real signal is "the owner is looking at that pane". obor-kit's log has 41
`ob-lead` dialog notes; how many came while he was looking at it, the log cannot tell. herdr hides its own popups for
the active tab, so it knows; obor's terminal port (`port.Pane`) has no focused field. A research item on reading the
focused pane from herdr, hc and Rex would let serve skip those notes at any delay, with the delay kept as the fallback.
