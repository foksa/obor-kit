# `internal/app`: a package split, measured

*2026-11-30 · advisor (Fable) · for the owner's decision (BACKLOG Concerns, owner 11-30) · analysis only, no code
changed.*

## Recommendation

**Do not split the core into feature packages** (a merge-loop package, reviews/briefs, a watchdog, sessions). I
measured each of those seams on a reference graph of the package; none of them cuts a dependency. Each would turn
today's unexported calls into the exported API of a kernel package, lock included, and leave every dependency in
place. The price is two or more renames of about a thousand sites each, run alone in a package that 127 of the last
164 production commits under `internal/app` touch.

This is not "no bug, so no refactor". Structure debt counts when it costs every later task; I looked for that cost
and for what a boundary would remove from it. What I found:

1. **The number in the concern counts the split that already happened.** 24.4k lines in 99 files is the tree. The
   package itself is 18,559 lines in 75 files; nine leaf packages below it hold the other 5,840. The package grew 1.6%
   between 11-25 and 11-30 (section 1).
2. **One kind of boundary has paid here, and it is nearly used up**: a leaf that owns a state, its fold and its
   queries (`identity`, `outbox`, `review`). Two small moves of that sort are left (section 4); both are optional.
3. **The one gain a larger split would bring can be had as a test.** "Only a fold writes folded state"
   (`docs/state-model.md` "Folded vs live") holds today at every write site I found (section 4). A boundary test pins
   it for about a hundred lines; a package pins it for about three thousand moved and a thousand rewritten.

If the owner wants a split anyway, section 5 gives the one shape that compiles without exporting the lock (the replay
as a leaf), its API, its task order and its price. I do not recommend it now. Section 6 names what would change my
answer.

## 1. What is there

| | lines (non-test) | files |
|---|---|---|
| `internal/app` (the package) | 18,559 | 75 |
| its nine leaves (`port`, `event`, `wire`, `outbox`, `review`, `identity`, `describe`, `layout`, `shellpane`) | 5,840 | 24 |
| the package's tests | 50,915 | 139 (13 rig files: 8,741 lines) |

Growth of the package, from git (non-test lines at the last commit of each day):

| 10-31 | 11-10 | 11-20 | 11-25 | 11-30 |
|---|---|---|---|---|
| 10,018 | 15,674 | 17,479 | 18,266 | 18,559 |

How the package hangs together (a `go/types` reference graph over the 75 files; method in "How I measured"):

| What | Used from |
|---|---|
| `App.mu` | 57 files, 226 `Lock()` sites |
| `proj` (the project's state), `proj.folded` | 66 files, 48 files |
| `folded.loop` (the merge tasks) | 38 files |
| a merge task's fields (`mtask`, 78 fields) | 917 reads in 39 files; every write is in a fold |
| `App.logf`, `App.record`, `App.wake`, `Loop` | 37, 28, 27, 36 other files |
| `App.whereIs` (identity) | 14 other files |

73 of the 75 files are one strongly connected component; `activity.go` and `report.go` are the two outside it.

Four ordered lists name every feature, and their order is behaviour: the fold order (`project.go:94-130`, 16 folds:
"before idle: a review request in flight ends the idle epoch", `:122`), the pass (`loop.go:305-355`, 19 steps, each
with its "before"/"after" reason), the rules (`rules.go:50-66`, 15 rules) and the socket's method table
(`socket.go:106`). `status.go` reads all of it (it uses symbols of 32 other files).

## 2. The seams, one by one

For each candidate I grouped its files and counted what crosses the line: symbols the rest of the package calls in the
group ("in"), symbols the group uses from the rest ("out"), and its references to `App.mu`.

| Candidate | Files | Lines | In | Out | `App.mu` refs |
|---|---|---|---|---|---|
| Lines and briefs | `messages deliver brief needs leadlines roledone rolestop toast prompt prompts` | 1,884 | 43 | 70 | 67 |
| Reviews | `review reviewclose reviewonmerge reviewverify roleworktree` | 1,542 | 31 | 42 | 52 |
| Watchdog and panes | `watchdog panes activity lanescan trust registry` | 1,324 | 44 | 33 | 27 |
| Stops | `stopped stopwake stopstep keeplane` | 1,232 | 32 | 70 | 26 |
| Restore | `restore openwork` | 488 | 7 | 6 | 15 |
| Nightly | `nightly nightlygreen` | 371 | 8 | 17 | 12 |
| The rest: the merge loop, the socket and status, the ticks, the lead's and owner's verbs | 46 files | 11,718 | | | |

**The merge loop.** It is not a seam; it is the centre of what is left when everything else is taken out, and what
is left is 63% of the package. Its state table holds `App` methods in its `pick` column (`states.go:20`, `:84-169`),
its picks call the steps of every other group, and every other group reads its task (917 reads of `mtask`'s fields
in 39 files). A package around it would be the kernel of section 3.

**Reviews and briefs.** The state part is a leaf already (`app/review`, 486 lines: `folded.rv`, read through its
queries). What is left in `app` is effects, and those call the lines both ways: a brief's start moves the reviewer's
worktree (`brief.go:229` → `roleworktree.go:64`) and names the finished review (`brief.go:88` →
`reviewverify.go:390`); a review's start records a brief (`review.go:511` → `brief.go:252`) and answers through the
call helper in `messages.go` (`review.go:166`). 8 symbols one way, 3 the other: two packages would be an import
cycle, one package of the two is 3.4k lines that still takes `App.mu` about 60 times; the lines alone use 38
symbols of the rest.

**Watchdog.** My 11-25 reason stands and the count agrees: it writes facts with the kernel's append
(`watchdog.go:372`), reads the fold (`p.has`, `p.asks`, `p.stops`), and the stop report calls back into it
(`stopped.go:255`, `:309`; `stopwake.go:92`) while it calls the stop report (`watchdog.go:133`, `:154`): 11 symbols
one way, 4 the other. `registry.go`'s `whereIs` and `trust.go`'s hold are used by the lines, the reviews and the
merge loop's job start, so they belong to the kernel, not to a watchdog package.

**Sessions.** Cut already. The fold is `store.SessionFold` (`app.go:297`), read in one file; `sessions.go` (149
lines) is the socket verb and the lookups. Nothing to move.

**Restore and nightly** are the two narrow ones. Restore keeps its state in `App.rst` under `App.mu` and reads
`App.opt` 22 times; nightly runs its effect through `App.do` and settles through `settleNeeds`. Both could be
packages only above a kernel that exports those. 859 lines together: not a reason to build the kernel.

## 3. Why a boundary there cuts nothing

Go allows an import in one direction. Every feature is both called by the core (the four ordered lists) and calls
the core (append, effect, wake, identity) under the core's lock. So a feature package needs one of two shapes.

**Features above an exported kernel.** The kernel package exports `App`, its mutex, `proj`, `folded`, the merge task
and its 78 fields, `record`/`do`/`wake` and the rest of the "out" columns above: several hundred identifiers. A top
package keeps the four ordered lists and wires the features. What that changes:

- Nothing is cut. The same calls cross, now through exported names. `App.mu` exported to five packages is weaker than
  `App.mu` unexported in one: today the compiler keeps every other package away from the state.
- No method on `App` or `proj` can live outside the kernel: the 184 in the six candidates (of 460 in the package)
  change their form, and their callers with them.
- 78 in-package test files (30,630 lines) reach unexported state; 53 test files name `mtask` or `folded.` (202 times
  `folded.loop`). The rigs' export bridge (`rig_export_test.go`, 230 lines, 20 peeks) works only inside one package:
  every peek becomes a real exported accessor of the kernel.
- The kernel stays about 12k lines, and it is where the changes land (below).

**Features below the core** is the leaf pattern of section 4. It works for state, not for effects.

**What the history says.** 210 task commits since 11-10 touch `internal/app`; 164 change production code; 127 change
the package's own files. Of those 127:

| | commits |
|---|---|
| one file | 47 |
| at most two files | 66 |
| eight files or more | 11 |
| inside the rest only (section 2's last row) | 42 |
| inside one candidate only | 28 |
| across two or more groups | 57 |

Per candidate, how often a change to it also changed the rest: stops 14 of 15, watchdog 24 of 28, lines 30 of 39,
reviews 15 of 24, restore 7 of 12, nightly 3 of 5. A feature split would have kept 22% of the changes inside one
feature package and sent 45% across package lines.

**What test selection would gain.** Only `cmd/obor` imports `internal/app`, and it imports everything, so its suite
(29.7 s budget, `tests/budget.json`) runs for any change either way. The package's own suite is 7.5 s
(`docs/plan/internal-app.md:32`). A split saves a few seconds on a third of the changes.

**What navigation would gain.** A task reads files, not packages, and most touch one or two. The module map's table
(one concern and one entry function per file, held by `TestModuleMapAppFiles`) already does what a package list
would.

## 4. The boundary that has paid, and what is left of it

`identity`, `outbox` and `review` share one shape: a state with unexported maps, a `Fold(record)` that returns what
it ended, queries, no lock (under `App.mu`), no effect, no import of `app`. That cuts a real dependency: no file in
`app` can name the maps, and the rules over them have one home. `proj.out` is used in 19 files and assigned in none.

What else has that shape today:

1. **`activity.go` is an adapter inside the core** (optional; the 11-25 plan's skipped task 16). `agentFiles` reads
   transcripts and the process table (`activity.go:6-19`); the core only needs the `AgentActivity` interface
   (`activity.go:30`). One task: `agentFiles` and `activity_test.go` (232 lines) move to an adapter package,
   `cmd/obor/serve.go` builds it, `serve.go:50-52`'s default goes, and `Options.Home`, `Options.Procs` and the
   activity use of `Options.Info` go with it (`app.go:84-93`; check `Info`'s other readers first). Files: `activity.go`,
   `activity_test.go`, `serve.go`, `app.go`, `cmd/obor/serve.go`, `boundary_test.go`, `docs/module-map.md`. Buys: the
   core does no file or process I/O for activity; three options fewer. Small.
2. **`report.go`** (119 lines, pure, imports `config` only) could sit beside `internal/spec`. Not worth a task: take
   it when a change touches it.
3. **The fold rule as a test** (recommended, cheap). Every write to `folded`, to a merge task's fields and to the
   lane rows is in a `fold*` function or a helper one calls (about 40 functions; I listed them from the graph). The
   exceptions are the ones the comments name: `setLanes`' clear (`project.go:266-275`), the lane rows' write state
   and the load's drop of unconfigured lanes' rows (`syncLanes`, `dropLaneRows`; `project.go:57-58`), the nightly's
   `running` and `unsettled` (`nightly.go`), a review request's `held` (`review.go`). A test in `internal/checks`
   that type-checks the package and fails on a write to those types outside a fold or the named list keeps the rule
   as the compiler would, for about a hundred lines and no dependency (`go/types` is standard library). Expected test
   change: one added, none deleted.

A rule for new work, at no cost: **a feature with records of its own starts as a leaf** (state, fold, queries), not
as fields on `proj` and `folded` plus a line in `foldRecord`. That is where the growth is steered, and a spec can say
it.

## 5. If a split is wanted anyway: the replay as a leaf

The one cut that follows a line the design already draws ("Folded vs live") is the fold itself. The folds are nearly
closed: of the 16, only `foldDispatch` and `foldWaiting` write a live field (`proj.waitLine`), and `answered` resets
a watch's timers (`resume.go:432-436`).

**Package `internal/app/fold`** (a leaf below `app`):

- Holds: `folded` (`app.go:270-313`); the merge task, its block and halt (`loop.go:173-252`, `block.go`, the folds in
  `stopstep.go`); the states and causes (`loop.go:95-170`); the state table without `pick`, and the step table
  (`states.go:19-31`, `:176-213`); every `fold*` function with the helpers it calls; the read predicates (`closed`,
  `asks`, `watched`, `has`, `onAPerson`, `blocked`, `loopTasks`).
- API: `New() *State`; `(*State).Fold(r event.Record) Change`, where `Change` names the live entries the record ends
  (the task ended, a refused-dispatch line, a watch's timers), as `outbox.Fold` returns `Ended`; `Task(id) (Task,
  bool)` by value, so no caller changes the table; `LanesRead(open)` for `setLanes`' clear; the queries above.
- Imports: `event`, `port`, `wire`, `identity`, `outbox`, `review`, `store` (the session fold, a lane row's type).
- Must not import: `app`, `config`, `agents`, `os`; no clock (a record carries its time), no lock, no effect, no
  store write.
- Stays in `app`: the picks (a `picks` map by state, with a test that it has the state table's keys), `busy` and
  `claim` (live claims and the log's open intents, `states.go:303-345`), `syncLanes`, `appended` and everything that
  takes `App.mu`.

**Order.** No two of these can run in parallel or beside other lanes in the package: they touch the same 39 files.

| # | Task | Files | Keeps tests green by |
|---|---|---|---|
| 1 | The fold rule as a test (section 4, point 3) | `internal/checks` | new test only |
| 2 | A fold returns the live resets instead of writing them; `appended` and `load` apply them | `project.go`, `dispatch.go`, `waiting.go`, `resume.go`, `loop.go` | no behaviour change; the rule test loses its exceptions |
| 3 | `pick` leaves the state table for a map beside it | `states.go` and its row tests | a key-equality test |
| 4 | Files hold either folds or `App` methods, never both (a pure move) | `stopstep.go`, `lanerows.go`, `verdict.go`, `dispatch.go`, `waiting.go`, `specs.go`, `drive.go`, `nightly.go`, `review.go` | alone in the package |
| 5 | The task's fields and the folded state's are exported in place (a rename, `gopls`) | 39 production files, 53 test files | the compiler; alone in the package |
| 6 | The move to `internal/app/fold`; fold tests on a bare `proj` move with it | the fold files, `app.go`, `boundary_test.go`, `docs/module-map.md`, `docs/state-model.md` | alone in the package |

**What gets simpler.** Live code cannot write folded state (the compiler, not a comment). A replay test is a `State`
and a list of records. `app.go` loses `folded` and the task type; `proj` is the live state only.

**Risks.**

- *Replay.* Tasks 5 and 6 are compiler-checked renames and moves; the fold order stays one function. The risk is
  task 2: a live reset that runs after the whole fold instead of inside it. I found no fold that reads `waitLine` or
  a watch's timers, but that is from the graph, not a run.
- *The step table.* `kernelSteps` moves whole (its `busy` column reads the task only). The state table does not: a
  state becomes a row in `fold` and a pick in `app`. "A new state is one row here" (`states.go:17`) becomes two rows
  and the test that ties them. This is the real loss.
- *The rigs.* Their structure does not change (they drive `App`). The cost is the rewrite: 202 mentions of
  `folded.loop` and the bridge's peeks go through exported queries; the tests that fold on a bare `proj` split by
  what they test.
- *The lanes.* Tasks 4, 5 and 6 stop every other lane in the package for their run, and 77% of the app's production
  commits touch it.

**Price against gain.** About 3,000 lines moved and 1,100 sites rewritten, for an invariant that task 1 holds by
itself. Take task 1; decide the rest only if section 6's signals appear.

## 6. What would change the answer

- **The suite's time comes back.** If `internal/app`'s suite passes about 20 s again, test selection starts to pay
  and the fold leaf (whose tests are the cheap ones) is the first cut.
- **A second lock.** State that stops living under `App.mu` has an owner; that owner is a package.
- **The rule test starts failing in reviews.** If workers keep writing folded state from live code, the compiler
  should hold the rule, and section 5 is the way.
- **A feature leaves with its state.** When a change gives a feature its own records and no reader of `mtask`, it
  moves then, as `outbox` did.

## How I measured

A throwaway program (not in the repo) type-checked the package's 75 non-test files with `go/types` against the
build's export data and listed, for every identifier use, the file and function it is in, the file that declares the
object, its kind and whether the use is a write. The tables above are counts over that list: files grouped into
candidates, symbols crossing each group's line in each direction, field reads and writes per struct. The history
counts are `git log --since=2026-11-10 --no-merges -- internal/app`, one commit per task, the same file grouping.

## Not verified

- No code was run beyond the graph: every "no behaviour change" above is from reading.
- The candidate groupings are mine. Moving a file between groups shifts the counts by a few symbols, not the picture;
  I did not search for the grouping with the smallest cut.
- "About 12k lines of kernel" and section 5's "about 3,000 lines moved" are estimates from the group and file
  sizes, not a worked-out file list.
- Field writes are found by assignment, increment, `delete` and `clear` on a field path. A write through a pointer
  taken earlier (`n := &p.night`) is caught only where the assignment names the field; I checked `foldNightly` and
  the task folds by eye, not every function.
- The 7.5 s suite time is the 11-25 figure; I did not rerun it.
- Whether `Options.Info` has readers besides the activity adapter (`cmd/obor/serve.go:122` sets it).
- Section 5's claim that no fold reads the live fields task 2 defers.
