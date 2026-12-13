# Settings: machine-wide settings and the notifications section

Sources: the design `docs/ui/settings-page.md` (its artifact link at the top), the reviews
`docs/research/settings-plan-fable.md` and `docs/research/settings-plan-astra.md` (each with a "Sync" section). This
file is what the tasks build: where it differs from the design, this file wins. Owner answers 2026-12-13 in
`docs/decisions.md`.

## Decided

**Owner (12-13, via axis-alies' lead, confirmed here):** notes only when the owner has to act: `needs_you` goes to
the owner only while no lead runs (the lead handles it otherwise); `idle` and `lead_asks` are off by default. **Owner
(12-13):** the lead may write `~/.obor/settings.json`; every other role is denied (the guard). Trial defaults
(picked as recommended): a 60 s default wait delay, quiet hours in the first version, the per-project kinds editor in
the first version, JSON, a mute ends in silence, a worker at a dialog is `dialog`.

**The file.** `project.StateHome(env)/settings.json` (absolute; an empty HOME with no override is an error), JSON,
version 1 (missing = 1, another version refused), 0600. Keys: `notifications.kinds.<kind>` (bool; absent = on, except `idle` and `lead_asks`, absent = off),
`notifications.lead_handles_needs` (bool, default true: while the project's lead agent runs, its `needs_you` notes
are dropped, the lead acts on them; with no lead running they go),
`notifications.wait_delay` (seconds, 0..3600, default 60), `notifications.quiet` {`enabled` (absent = true when the
object exists), `from`, `to`} (local `HH:MM` through `config.ParseClock`, distinct; every day, no weekdays),
`notifications.projects.<name>` {`mute`: `"on"` or RFC 3339 time, `kinds`: the same map, an explicit value kept even
when equal to the machine's}. Kinds, a closed set: `needs_you`, `dialog`, `lead_asks`, `idle`, `restart_failed`.
Project key: `project.NameAt(root)` (the registry's name) in serve and in the detached restart, never the merged
config's `project.name`.

**Reading.** One `Load`, no cache, read outside `a.mu` at each decision. A file that does not load: each serve keeps
its last good read and logs the error once per changed error; with no good read yet (a first failure, the detached
restart's cold read) the defaults. An unknown v1 key is a warning and the known keys apply (as config's readers do).
Writes are strict: the page refuses to save while the file has an error or an unknown key and shows it read only.
`App` gets the settings through an injected loader (`Options.Settings`), nil meaning the zero policy (no delay, every
kind on), so rig tests never read the real file and today's rows stay; a test that wants a delay sets it.

**The decision** (`settings.Decide(s, project, kind, leadRunning, now)`): kind off (project's explicit value, else the machine's)
→ dropped; a `needs_you` note while the lead runs and `lead_handles_needs` → dropped; project muted now → dropped; quiet hours now → held, except `restart_failed`, which goes through quiet
hours (it has no morning recap); else shown. A test note skips the decision. A suppressed note is a success:
`notify` logs the reason and returns nil (a `call` that errs counts toward a rule failure). Every lead line stays as
it is: settings change what the owner is shown, never what the lead is told.

**The delay** (`dialog`, `lead_asks`): a note goes when its wait has lasted `wait_delay` and still holds, not on the
first pass. `blockedRule`: filter waits younger than the delay before picking the first agent (not `settle`). A
needs-you of reason `blocked` or task `trust`: its first line goes at once as today; the owner's note is a delayed step
gated on that line's recorded key and on the pane being observed at the dialog now (a fact can outlive its dialog).
Ordinary needs-you notes stay the first line's `after`. `obor idle --owner`: `idleCall` stops toasting; a rule keyed
by the wait's seq notes it at its time plus the delay while the wait holds (a typed prompt, ack, replacement or expiry
cancels); a wait's start or end kicks the loop. Note-only steps keep their memory in `App` (as `blockedRule`'s map),
consumed once even on a failed delivery, pruned when the source ends; no new fact. One timer on `App`, reset after each
pass to the earliest pending due time (or the quiet end), fires `a.wake`; `notifyDue(due, a.since)` still drops what
fell due while serve was down; replayed records (whole seconds) are told from live ones by the replay boundary, not by
comparing times with serve's start.

**Quiet hours' summary.** Derived, so a serve restart in the night keeps it: `QuietAt(s, now)` gives (on, start, end);
`App` remembers only the end of the period the last pass was in. At the first pass at or after the end (with
`notifyDue(end, a.since)`), one note per project listing what is in force now **whose due time fell inside the
period**, passing the same eligibility as the note rules (kind on, project not muted now, no message task): needs-you
facts, agents at a dialog, the lead's wait. Idle is not listed. A dialog that began at 07:59:50 is due at 08:00:50 and
goes as its own note. Title `obor: <p> needs you` when a needs-you is among them, else `obor: <p> waits on you`; body
the first three items plus "+n"; target the project page; key `<p>/quiet/<end unix>`. Known edge, accepted: a mute
or a kind changed mid-period can admit an item that was dropped.

**Catch-up gap from T-2186:** a worker's usage-limit alarm created on the first pass after an outage toasts at once
(`stopwake.go:83-97`, `:148-172`); apply `notifyDue(firstWake + wakeAlarm, a.since)` to its owner note.

**Web.** `GET /api/settings`: `path`, `rev` (`config.Rev`'s form), `error`, `warnings`, `settings` (the file's sparse
values), `defaults`, `projects` [{`name`, `stopped`, `muted`, `mute_until`, `kinds` (effective)}] from the registry
(stopped included), `left_behind` (entries for no listed project; never deleted automatically), `quiet` {`now`,
`end`}, `zone`, `mute_choices` (host-resolved ends: 1 h, 3 h, until the end of the next quiet period or 08:00,
indefinite), `notify` (the machine's desktop backend only: the app's capability and last reported authorization with
its age, or D-Bus; never a prediction for a terminal's toast). `POST /api/settings/save`: `{base, settings}` (the whole
sparse document; `base` the read's `rev`, or `absent`); saved under a file lock (`project.NewLock` on a sibling lock
file, fresh read, revision check, `Validate`, `project.WritePrivate`; a final symlink refused); 409 with the current
answer, 400 with the error. `POST /api/settings/test`: a fixed server-made note through the desktop backend, no
terminal, bypassing the decision, allowed while the file is bad; answers what it submitted. Both POST paths in
`writeRoutes` and the guard's `webWriteRoutes`. `/api/projects` rows gain `muted` and `mute_until` (Unix seconds,
0 = no expiry). The page's same-origin and JSON checks apply; no `web.control` gate.

**Guard.** A write to the settings file (editor tools and shell writes the guard can see, final links resolved) is
denied for every role except the lead; the role-less owner is exempt. The check sits before the early returns that
skip `checkWrite` (`internal/guard/guard.go:430-437`, `:635-642`). An accident guard, not a barrier.

**Page.** As the design, with: "this machine" (never "this Mac"); no weekday chips; the quiet switch keeps its times
(`enabled`); no `held` count (the head card says "Quiet hours · until 08:00"); no region 7 (Setup keeps one link
line); the Customise editor per project (This machine / On / Off); `#/settings/<project>` keeps `route.project`
empty; time fields commit on blur or Enter; Go decides every time and effective value, TypeScript only presents.
No `obor settings` CLI.

## Tasks

Chains after T-2186 (merged): **S1 → S2 → S3** and **S1 → S4 → S5**; one release after both.

| Task | Holds |
| --- | --- |
| S1 Read, classify, enforce | `internal/settings` (type, `Path`, `Load`, `Validate`, `Decide`, `QuietAt`); `osnotify.Note.Kind` at every sender; `Options.Settings`; `Decide` in `notify` and in `cmd/obor/restart.go`'s closure (keyed by `NameAt`); the usage-limit alarm's catch-up check; module map, boundary and budget entries |
| S2 Delayed waits and the wake | the three delay paths, their memory, the timer |
| S3 Quiet summary | the derived summary on S2's eligibility and timer |
| S4 Save, routes, guard | `Save` under the lock, the three routes, `muted`/`mute_until` on `/api/projects`, the guard rows |
| S5 Page and sidebar | the page and its components, the sidebar's muted bell, Setup's link line, Go/TS types and the rebuilt page together, README's Settings section; the lead updates `docs/design.md` |
