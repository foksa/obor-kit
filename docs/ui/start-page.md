# The start page

Design (private): https://claude.ai/artifact/CzZVUrzF1Nv3PscfrccW6y

Fourteen boards: nothing done yet, midway, all steps done, each wide and phone, dark and light; then the other step
states, and the steps in Help. `myapp` stands for the reader's project.

## Why

Somebody who has just installed obor and has no project sees one grey sentence in obor web
(`web/src/pages/Fleet.svelte`: "No obor project known on this machine yet"). It names `obor init` and not where to run
it, what must be installed, or what happens next.

The design puts five steps there, from the installs to a first merged task. Each has the command to copy and, where
obor web can tell, whether it is done. With at least one project, obor web opens on the project list, unchanged (owner
12-12): no guide, banner or folded tutorial there.

## Read this first: three facts from the code

1. **On a new machine nothing serves the page.** `install.sh` does not start obor web. The `obor.web` launchd agent is
   installed by `obor init`, `obor serve install` or a serve start (`cmd/obor/setup.go`, `cmd/obor/service.go`), and all
   three need a project. A click on the app before that opens an address nobody answers. The start page needs new data
   item 1 below, or its reader never sees it. The same holds after `obor uninstall` of the last project, which removes
   the agent (`UninstallLast`).
2. **`obor init` starts the lead itself** (`initFlow.run`, `cmd/obor/setup.go`), in the same pane when that pane is alone
   in its tab, else in a tab `lead`. README's "After that: `obor lead`" reads as a required step. The design has one
   command, `obor init`, and shows `obor lead` for when no lead runs.
3. **`/api/projects` leaves out stopped projects** (`project.Projects`). A machine whose only project is stopped answers
   an empty list and would get the tutorial. Those are projects, so the page must tell the two apart (new data item 2).

## Structure

### Address

obor web has one address for this, `/`, and the page decides what it shows (owner 12-12): no project known on this
machine, the start page; at least one, today's project list. The app opens `/`. There is no route for the start page,
and none for the steps in Help: they are a section of `#/h`.

### Regions, top to bottom

1. **Head:** the app's icon at 44 px, "Set up your first project", and one line on where the reader is.
2. **What obor is:** README's opening paragraph, as it is.
3. **First steps:** a count ("3 of 5 done"), one line saying that the commands run in a terminal on the Mac that has
   obor, then the five steps in one card. A step is its number, title, state and text, with its command in a box with a
   Copy button.
4. **Foot:** before the end, "Once a project is set up, this address opens on your projects. The steps stay on this page
   until you leave it, and are always in Help." After the first merge, a green banner with `Open myapp` and
   `All projects`.

The shell stays as it is. Its empty Projects group says "none yet".

### The steps, and what shows each one is done

| Step | Command | Done when | Data obor web has | New data |
| --- | --- | --- | --- | --- |
| 1 Install what obor needs | none, links | herdr, `claude`, git and jq are found | a registered project proves herdr and `claude`: `obor init` refuses without a reachable terminal or without `claude` | item 2, before a project exists |
| 2 Open your project in herdr | `herdr` | herdr runs | the same proof | item 2 |
| 3 Set up the project | `obor init` | the project's `up` is true | `/api/projects`: `name`, `up`, `error` | none |
| 4 Answer the lead's first questions | `obor lead`, only if none runs | the owner confirmed the models | `/api/view`: `lead.status`; `/api/projects`: `waiting` with `role: "lead"` | item 3 |
| 5 Ask for a first change | a sentence to paste | a task is `merged` | `/api/tasks`: `state`, `lane`, `task` | none |

- A step is also done when a later one is. Without item 3, step 4 turns done with the first task.
- The first step not done has the accent number. No step is locked: a reader can read ahead.
- Nothing folds or moves by itself. Only the number, the state and the count change, so the text stays in place while
  somebody reads it.
- `obor init` registers the project early and starts serve last. In between, step 3 says "myapp is registered, obor init
  is still running".

### States

| Where | State shown | Tone |
| --- | --- | --- |
| 1 | `herdr and claude not found` · `herdr is too old, jq not found` · `all found` | wait · wait · ok |
| 1, no machine check | no state; "obor web could not check this Mac. Compare the list above yourself." | none |
| 2 | `herdr is not running` · `herdr runs` | idle · ok |
| 3 | `no project yet` · `myapp is registered, obor init is still running` · `myapp is set up` | idle · info · ok |
| 3, the project has an `error` | `myapp: its config does not load`, the error under the command | bad |
| 4 | `no lead yet` · `the lead is not running` · `the lead waits for your answer` · `the lead runs` · `answered` | idle · wait · wait · info · ok |
| 5 | `no task yet` · `T-1 is being worked on in L-01` · `T-1 needs you` · `T-1 is merged`; the id links to its page | idle · info · bad · ok |

A missing tool is amber, not red: in obor web red means failed or needs-you, and here nothing has failed.

- **Loading:** "loading…", as today. The page waits for the first projects answer, so it never shows the steps and then
  swaps to the list.
- **The projects read fails:** before the first answer, today's error line. Later the page stays with its last states and
  the `Stale` mark. This will happen in normal use: `obor init` can reinstall `obor.web`, which restarts the page's
  server.
- **The steps' text cannot be read** (`/api/help`): the error, then one sentence naming `obor init`.
- **Every project is stopped:** no start page; "Every obor project on this machine is stopped: myapp. `obor start` in its
  directory wakes it."
- **No clipboard:** a browser gives the page none on a plain `http://` tailnet address. The button then selects the
  command's text so the reader can copy it by hand.

### When the first project registers

The lead's suggestion holds: the open page stays until the reader leaves it, and the next opening shows the list.

- The decision is made once, when the page mounts with its first projects answer. A project that registers later changes
  the steps' states, not the page.
- Leaving is any navigation, a reload or a new tab. From then on the list shows, and the steps are in Help. The foot says
  so before it happens.
- The new project appears in the sidebar by itself, so the reader can go there at any time.
- With two projects registered while the page is open, the steps follow the first one seen.
- The cost: a reader who reloads midway gets the list, with nothing there pointing back to the steps. The owner's rule
  asks for exactly that, so the foot is the only place that can say it.

### Help

Help gets "First steps" as its first section: the same component and text, with the numbers and without states. The
reader there may have many projects, and "done" would not say for which. Install, Set up a project and Commands follow
as today. No route and no sidebar entry are added.

### Narrow width

At 860 px and under, the shell's own bar and top bar apply. A step's state wraps under its title when there is no room
beside it, and Copy is 44 px high (`--ui-touch`). Nothing scrolls sideways at 390 px. The line about the Mac that has
obor is there for this reader.

## The text: README owns it

| Text | Owner | Start page | Help |
| --- | --- | --- | --- |
| What obor is | README's opening paragraph | yes | no |
| What must be installed | README, "Requirements" | inside step 1 | inside step 1 |
| The steps | README, "First steps" (new) | yes | yes |
| What init writes, uninstall, `--no-verify` | README, "Set up a project" | no | yes, as today |
| States, the foot, the banner | the web component | yes | no |

`internal/help` reads README's sections at each request already, so the steps need no second copy. A step is a `###`
heading; a fenced block is a command, or a text to paste when it is fenced as `text`. The states attach by position,
steps 1 to 5. A Go test pins the five headings, so a change to one shows up as a failing test.

Draft of the section, between "Install" and "Set up a project":

````markdown
## First steps

### Install what obor needs

The list in [Requirements](#requirements).

### Open your project in herdr

Start herdr and open a shell in a new workspace. Go to your project's directory there; an empty directory works too.

```sh
herdr
```

### Set up the project

In that shell:

```sh
obor init
```

It writes `.obor/config.json`, makes git worktrees for the workers beside your project, installs the git hooks and the
Claude Code plugin, starts `obor serve` and ends by starting the lead. If it stops with a line that starts with `FAIL`,
that line says what to fix: fix it and run the same command again. `obor uninstall` undoes the setup.

### Answer the lead's first questions

The lead is a Claude Code session in the same pane, or in a tab named lead. In its first session it asks up to two
things: whether to commit files git does not have yet (workers see only committed files), and whether to keep the models
and the number of lanes (worktrees for workers) that obor init chose. The answers it recommends are fine to start with.

No lead running? Start it from the project's directory:

```sh
obor lead
```

### Ask for a first change

Tell the lead what you want, in your own words, and keep the first one small. If nothing comes to mind, paste this:

```text
Look through this project and suggest three small tasks to start with. I will pick one.
```

**What you will see then**

1. The lead writes a spec, the text that says what to do, and dispatches it as a task.
2. A worker starts on it in its own worktree, in a herdr pane you can watch.
3. When the worker is done, the checks run, the integrator reviews the work, and obor merges it into your target branch
   (`main` unless you set another).
4. If something needs you on the way, the lead gets a line and asks you.
````

The start page shows the Requirements list in step 1 in place of the link. The boards show that list without its remark
on pi's live check; README's opening already has the remark, so the list can drop it.

## New data

The page works without 2 and 3. Without 1 nobody sees it.

1. **obor web runs after an install, with no project.** A verb such as `obor web install`, which calls the existing
   `service.Web.Install`, run by `install.sh` as its last step on macOS. `obor init` later refreshes the agent when its
   plist differs. Open question 1.
2. **`GET /api/machine`**, read only and starting no CLI:
   - `stopped`: the names of the stopped projects (`project.Listed` has them). Build this part with the page: without it
     a machine whose only project is stopped gets the tutorial.
   - `tools`: herdr, claude, git, jq, codex and opencode, each `found` or not (`project.LookPath`) and whether it is
     required.
   - `herdr`: `running`, and `version` from the socket's ping. "Too old" needs README's 0.9.5 as a constant in Go; there
     is none today.
   - obor web looks in the PATH its launchd agent was installed with. A CLI installed later in a new directory can be
     there and not be found, so a "not found" never blocks a step, and step 3 done overrides it.
3. **`confirmed` in `/api/setup`:** `config.SetupConfirmed()` as a boolean, for step 4's "answered".

## Components and change list

Three tasks by file, in this order. The first two can run at the same time.

### Task A: obor web runs after an install (if the owner says yes to question 1)

- `cmd/obor/web.go`, `internal/help/help.go`: the install verb and its usage line. With no project there is no terminal
  to take variables from, so the plist has none.
- `install.sh`: run it last, on macOS. A failure prints one line and does not fail the install.
- `README.md` "Install": say that the install starts obor web. `docs/design.md`'s launchd section is the lead's.

### Task B: text and data (Go, README)

- `README.md`: the "First steps" section; "Set up a project" says that init starts the lead, and its "After that:
  `obor lead`" becomes the command to bring a lead back.
- `internal/help/help.go`: `SectionNames` becomes First steps, Requirements, Install, Set up a project; the opening
  paragraph as its own value; a test on the five step headings.
- `internal/web/web.go`: `intro` in the `/api/help` answer; `/api/machine`.
- `internal/view/setup.go`: `confirmed`.
- `web/src/client/types.ts`, `web/src/client/api.ts`: the fields and the read.

### Task C: the page (web)

- `web/src/lib/start.ts` (new, with its unit test): `stepsOf(section)` splits the section into title, text and commands;
  `stepStates(machine, project, view, setup, tasks)` is the two tables above as one pure function.
- `web/src/ui/Command.svelte` (new): the box and its Copy button, with the clipboard fallback. Docs, Project and Agent
  keep their own copy code.
- `web/src/ui/Steps.svelte` (new): the list of steps, with states when it is given them. It uses `Pill`, `Dot` and `md`.
- `web/src/pages/Start.svelte` (new): head, opening paragraph, `Steps`, foot. It reads `api.help` once, and
  `/api/machine` every 5 s until step 3 is done. Once a project is there it reads that project's view, setup and tasks
  through `Live`. The state text is in an `aria-live="polite"` element.
- `web/src/pages/Fleet.svelte`: the `!ps.length` branch renders `Start`, or the stopped line. A flag set by the first
  empty answer keeps `Start` shown until the page unmounts. The project list's markup is untouched.
- `web/src/App.svelte`: "none yet" in the empty Projects group. The Fleet link, the logo and `All projects` call
  `go(href.fleet())`: at `#/` a plain link to `#/` fires no `hashchange`, and the page would stay.
- `web/src/ui/HelpView.svelte`: `Steps` without states for "First steps"; "Requirements" is shown inside step 1, not as a
  section of its own. `web/src/pages/Help.svelte`: its subtitle.
- The icon is `macos/icon.svg` cropped to its tile. T-2138's `web/src/icon.svg` is drawn for 16 to 24 px: right for the
  sidebar, too coarse at 44 px, so the page needs the full drawing as a second file.
- No new token in `app.css`.

Tests: the two pure functions as tables; one e2e row with no project (the steps show, and stay when a project registers)
and one with a project (the list shows).

**Release:** all three together. The app's click (T-2137) without task A opens an address that does not answer on a new
machine.

## Open questions for the owner

1. **May the installer start obor web before there is a project?** It adds a background item on the Mac at install time,
   where today that comes with the first `obor init`, and macOS may show its notice then. Recommendation: yes. Without
   it a click on the app shows a browser error to exactly the person this page is for.
2. **The open page stays on the steps after the first project registers, until the reader leaves it. Does that fit "if
   we have projects it should open as it is now"?** Recommendation: yes. Every new opening shows the list, and the
   reader keeps the last two steps in front of them.
3. **May the steps be a section of the public README?** Recommendation: yes. GitHub readers get the same steps, and the
   start page, Help and README cannot drift apart.
