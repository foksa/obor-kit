# `obor show`: advice on the Shown design before it becomes tasks

Advisor answer (ob-advisor, Fable), 2026-12-23, at staging `6f94a5ffb`. Question from the lead: check
`docs/ui/shown.md` against the code, seven points and a task split. The page's look is not reviewed.

Sources: `docs/ui/shown.md`, `docs/decisions.md` (2026-12-23), `docs/design.md` ("State", "obor web's write path"),
`docs/state-model.md` ("The log"), `internal/web`, `internal/guard`, `internal/store`, `internal/project/sweep.go`,
`internal/setup/uninstall.go`, `internal/mcp/tools.go`, `kinds/codex/kind/start.go`, `web/src/lib/md.ts`.

**Measured today:** Codex's sandbox (`codex-cli 0.177.1`, `codex sandbox -P :workspace`, my own socket in a probe
folder outside `/tmp`; section 5). **Not measured:** any browser. Every sentence about Chrome or Safari below is my
reading of the HTML and CSP specifications and of WebKit's behaviour, and is marked "expected". The phone check the
design gives to the building task stays the proof; section 1 lists what it must try.

## Answer

1. **The frame is enough to keep a shown page away from obor web's API and controls**, in Chrome and (expected) in
   Safari, on loopback and behind `tailscale serve`. The protection that matters is already in the server: every
   write and the terminal's WebSocket need the page's own `Origin` (`internal/web/web.go:343`,
   `internal/web/term.go:204`), and a sandboxed frame sends `Origin: null`. The policy `<meta>` and `frame-src 'none'`
   are the second layer. Four small additions, section 1.
2. **The image route's two headers are enough.** Add three details: keep `frame-ancestors 'none'` in the same header,
   allow `data:` images and fonts inside an SVG, and take the route out of the gzip wrapper. Section 2.
3. **Store plain files under `.obor/state/shown/`, written by the command itself, read by obor web. No serve request,
   no event-log record, no table.** Serve stays out: nothing it decides depends on a shown page. obor web writes
   `seen` and does the delete, as it does its own settings files. Section 3.
4. **Every role may run `obor show` on any regular file it can read, inside or outside the project.** The command
   resolves symlinks first and refuses a short list of secret files by name. A tailnet device already has the
   Terminal view, so a shown file gives it nothing it could not get; the list stops the accident. Section 4.
5. **Codex needs one more `--add-dir`.** Measured: a sandboxed command cannot connect to serve's socket, cannot reach
   `127.0.0.1:6267`, and cannot write outside its folder. With files and one writable folder `obor show` needs none
   of the three. The teaching line belongs in the session start's obor context, one place for every role and kind.
   Section 5.
6. **No cleanup is not safe for long: nothing bounds the number of pages.** Recommended rule: the nightly sweep
   removes a page last shown over 30 days ago. Section 6.
7. **Simplify:** drop the event-log records, the "obor web is down" line, `GET /api/shown/item` and the promise that
   an id never returns. Section 7.

## 1. The HTML frame

**Recommendation: build it as designed, with the four additions below.**

What keeps the page away from obor web, in order of weight:

| Attack from the page | What stops it |
| --- | --- |
| Read or change obor web's page | `sandbox` without `allow-same-origin`: the frame has an opaque origin and no access to its parent |
| A write (`POST`) | `originCheck` wants `http://<Host>` or `https://<Tailscale>` (`web.go:343`); the frame sends `Origin: null`. `sameOrigin` also wants a JSON body (`web.go:365`), which a cross-origin page cannot send without a preflight, and obor web answers none |
| Type into an agent's pane | the WebSocket runs the same `originCheck` before the handshake (`term.go:204`) |
| Read the API (`GET`) | obor web sends no `Access-Control-Allow-Origin` (none in `internal/web`), so an answer is unreadable to another origin; the `<meta>` stops the request itself |
| Leave the frame, open a tab, a dialog, a download | no `allow-top-navigation`, `allow-popups`, `allow-modals`, `allow-downloads` |
| Load obor web inside the frame | `X-Frame-Options: DENY` on every response (`web.go:306`) |

So the API is safe even where a browser enforces the `<meta>` or `frame-src` less strictly than Chrome: the `Origin`
check and the sandbox do not depend on either. `tailscale serve` changes nothing here: the frame's origin is opaque
under HTTPS too, and `originCheck` already knows the HTTPS name.

The markdown kind runs at obor web's own address through `{@html md(…)}`. That is safe: `md` escapes everything first
and builds only its own tags (`web/src/lib/md.ts:1`). The shown page must use `md` and nothing else for markdown, and
plain text nodes for the text kind, the title and the path.

**Additions:**

1. **Add `'unsafe-eval'` to `script-src` in the `<meta>`.** Inline script already runs, so it adds no power. Without
   it a chart library that builds functions at run time fails with no visible reason, and the agent cannot see the
   browser's console.
2. **Add `webrtc 'block'` to the `<meta>`.** `default-src` does not cover WebRTC, which can send data to any host.
   Expected: Chrome honours the directive, a browser that does not know it ignores it. It costs nothing.
3. **Send `X-Content-Type-Options: nosniff` on every response, in `methods`** (`web.go:304`), not only on the image
   route. The HTML travels as JSON (`/api/shown/text`); this makes sure no browser reads that answer as a page.
4. **Keep obor web's own policy free of `script-src`.** A `srcdoc` frame inherits its parent's policy (expected, both
   browsers). `frame-ancestors` and `frame-src` are harmless there. A later `script-src 'self'` on obor web would stop
   every inline script in every shown page. Write this beside the policy in `methods`.

**What a page can still do, and whether it matters:**

- **Leak its own content.** WebRTC (where `webrtc 'block'` is not honoured) and DNS lookups (`<link rel=dns-prefetch>`)
  are outside the policy. The page holds only what the agent put into it, and the agent has the network anyway. It
  matters only for the bar's words: `no network` is true for loads, not a guarantee against a page built to leak.
- **Imitate obor web inside its box** (a fake dialog asking for a key). The design's border and bar are the answer.
  Keep the bar outside the frame, as designed.
- **Put text on the clipboard when the owner clicks inside it** (`document.execCommand("copy")`). Accept.
- **Hang the tab with an endless loop.** Expected: Safari runs the frame in the page's process, so the tab freezes and
  `Delete`, which is on that page, cannot be reached. The ways out need no code: any agent shows a fixed file under
  the same path (same page, new content), or the owner removes the page's files (section 3). Accept, and say it in
  the role text line's doc.
- **Learn obor web's address** (`document.referrer`, `location.ancestorOrigins`). The agent knows it. Accept.

**The Safari check on the phone must try, from a shown page:** an inline script runs; `fetch`, `XMLHttpRequest`,
`WebSocket`, `<img src>` and `<form>` to obor web and to another host send nothing (watch obor web's log and a
second listener); `location = "https://…"`, `location = "data:text/html,…"`, a `blob:` address and
`<meta http-equiv=refresh>` do not load; `window.top.location`, `window.open` and `alert` do nothing;
`parent.document` throws. One case can fail loudly instead of silently: if Safari applied `frame-src 'none'` to
`about:srcdoc`, no HTML page would draw at all. Expected: it does not (WebKit exempts `about:` addresses), but it is
the first thing to look at.

## 2. The image route

**Recommendation: the named headers are enough. Add the details below.**

`Content-Security-Policy: sandbox; default-src 'none'; style-src 'unsafe-inline'` with `nosniff` is the header set
GitHub uses for raw files. Opened at its own address, an SVG then has an opaque origin and runs no script. In an
`<img>` an SVG never runs script or loads anything. The shown page must use `<img>` only: never `<object>`, `<embed>`
or inline SVG.

- **One header, with `frame-ancestors 'none'` in it.** `methods` sets `Content-Security-Policy` with `Set`
  (`web.go:307`), so a handler's `Set` replaces it. Send `sandbox; default-src 'none'; style-src 'unsafe-inline';
  img-src data:; font-src data:; frame-ancestors 'none'`.
- **`img-src data:; font-src data:`.** An exported diagram or screenshot often carries a PNG or a font as `data:`
  inside the SVG. A browser that applies the response's policy to an SVG image would leave those parts blank under
  `default-src 'none'`. `data:` reaches nothing.
- **The `Content-Type` comes from a fixed table by the stored kind's extension**, never from the request and never
  detected at read time. With `nosniff`, bytes that are not that type do not draw, and the page shows `This browser
  cannot draw this image.`
- **Wrong file types are refused at `obor show`, for the agent's sake, not for safety.** `http.DetectContentType` knows
  PNG, JPEG, GIF and WebP: refuse `shot.png` whose bytes are another type, with one line naming both. AVIF and SVG are
  not checked; the page's state covers them.
- **`Cross-Origin-Resource-Policy: same-origin`.** Without it a page on any site can load
  `http://127.0.0.1:6267/api/shown/image?…` in an `<img>` and learn that an id exists and the image's size. Four
  characters are guessable.
- **Take the route out of `gzipHandler`** (`internal/web/gzip.go:15` lists the paths that pass through). It would
  compress a 20 MB PNG again on every read, for nothing.
- **Serve with `http.ServeContent` from the stored file**, after setting the type: it answers `Range` and
  `If-Modified-Since`. With the revision in the file's name (section 3) the answer for one `id` and `rev` never
  changes, so `Cache-Control: private, max-age=31536000, immutable` is correct and a phone does not load a large
  image twice.

## 3. Storage

**Recommendation: plain files in `<root>/.obor/state/shown/`. The command writes them. obor web reads them, writes
`seen` and deletes. Serve, the event log and the database are not involved.**

| File | Holds | Writer |
| --- | --- | --- |
| `<id>.json` | the `Shown` record without `seen_rev` | `obor show` |
| `<id>.<rev>` | the content of that revision | `obor show` |
| `<id>.seen` | the last revision the owner opened | obor web |

**Why not serve and the event log:**

- The log is a replayed state machine for tasks (`docs/state-model.md` "The log"). A shown page is a payload nothing
  folds, like a prompt's text (`internal/store/prompts.go:15`), and no decision of serve reads it.
- A record keyed by its task is deleted 30 days after the task ends (the same section), while its copy would stay.
  A record without a task stays for good. Either way two stores must be kept in step.
- The design already needs a second store, since `seen` leaves no record.
- Codex's sandbox cannot reach serve's socket (section 5). Serve as the writer means a second way in for Codex.
- The only thing the log buys is that an open page follows an update at once. Every page reads again every 5 s
  (`web/src/lib/live.svelte.ts:9`). The owner opens a link after the command has returned, so the wait shows only
  while an agent updates a page the owner is looking at.

**Why not the database:** serve is its only writer (`internal/store/store.go:1`), and the nightly backup copies the
whole file seven times (`store.BackupDaily`, `internal/project/sweep.go:21`): seven copies of every 20 MB image.

**Why not obor web as the writer of the copy:** a sandboxed Codex command cannot reach its port (section 5), and
`obor show` would fail while obor web restarts.

**How a show is written** (`obor show`, in this order, under the folder's lock, `internal/project/lock.go`):

1. Read every `<id>.json`. The page of the same full path and task is updated; else a new id is drawn, 4 characters
   from a 32-character alphabet without look-alikes, until no `<id>.json` has it.
2. Write the content to a temporary name in the folder, then rename it to `<id>.<rev>`.
3. Write the record to a temporary name, then rename it to `<id>.json`. **This rename is the commit.**
4. Remove `<id>.<rev-1>`.

**What a crash leaves:** before step 3, a content file no record names; the page is unchanged. After step 3, the old
revision's file. The nightly sweep removes both kinds: a content file whose record names another revision or does not
exist, and a temporary file older than a day. A reader never sees a record without its content.

**How obor web reads:** every rename changes the folder's modification time, so obor web keeps the parsed list per
project and reads the folder again only when that time changes, or is under two seconds old (a file system with
one-second times). `/api/shown` and `shown_new` on `/api/projects` then cost one `stat` per poll. obor web treats a
record as untrusted: the id is the file's name, the kind must be one of the four, the size is the content file's.

**Who the agent and the task are:** the command derives them as every command does (`caller`, `cmd/obor/verdict.go:42`;
the lane's task from the `lanes` row, read-only). An agent could write a false record by hand. obor web's writes trust
the OS user in the same way (`internal/guard/shell.go:779`).

| Event | What happens |
| --- | --- |
| Serve is down | Nothing changes: no part of this asks serve |
| obor web is down | The command writes the files and prints the link. The page is there when obor web answers |
| The project is stopped (`obor stop`) | obor web leaves a stopped project out (`internal/project/projects.go:57`), so its links answer `no such project` until `obor start`. The files stay |
| `obor uninstall` | Kept with the rest of the state. `--purge` removes `.obor/state` and so the pages (`internal/setup/uninstall.go:546`). Add "shown pages" to the kept line's words |
| `obor stop --free` | Removes worktrees only (`docs/design.md` "obor stop --free"). The pages stay, which is the point of the copy: a lane's own file goes with its worktree |
| Backup | None. The nightly backup is the database's. A shown page is a copy of a file an agent made, and nothing in obor reads it back |

## 4. The guard

**Recommendation: every role, and the owner's own shell, may show any regular file the process can read, inside or
outside the project. The command itself refuses secret files by name, after resolving symlinks. No new guard rule.**

**The tailnet.** obor web has no login, and on a Tailscale address every tailnet device has full control
(`docs/design.md` "obor web's write path"). Full control includes the Terminal view, which reads an agent's pane and
types into it. A tailnet device can already have an agent print any file. An agent can already print a secret into
its pane or write it into a tracked `.md`, which the Docs page serves. `obor show` therefore adds no new reader and no
new power. It adds a **lasting copy**: the secret stays in `.obor/state/shown/` after the source is rotated, readable
with one `GET`. That is the accident to stop.

**In the command (`obor show`), in this order:**

1. `filepath.EvalSymlinks` on the path. Every later check uses the resolved path; the kind and the title use the
   name the agent gave. A link to a secret is then refused like the secret.
2. `os.Stat`: refuse anything that is not a regular file (a folder, a FIFO, a device: `obor show /dev/zero` must not
   hang). Refuse by the size limit before reading, and read at most the limit plus one byte.
3. Refuse by name, with one line saying which rule: `.env` and `.env.*` (not `.env.example`, `.env.sample`,
   `.env.template`), `*.pem`, `*.key`, `.netrc`, `id_rsa*`, `id_ed25519*`, `auth.json`, `credentials*`; and any file
   under `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.config`, `~/.codex`, `~/.claude` or `~/.obor/plugins`, and
   `~/.obor/settings.json`.

This is an accident guard, as the guard's own rule for plugin settings calls itself (`internal/guard/plugins.go:15`):
a renamed copy passes. It is in the command and not in the guard because the guard sees words, not resolved paths,
and because it then holds for every kind and for the owner.

**Files outside the project stay allowed.** Screenshots and scratch files are in `/tmp` and in an agent's scratch
folder; refusing them would refuse the main use.

**The guard needs one change only:** its list of web write routes must gain the two new POST routes
(`internal/guard/shell.go:765`; a test holds it equal to `web.WritePaths`). `obor show` itself passes `oborCLI`
(`shell.go:888`), which denies four other verbs. The guard's existing rule already denies a command line that names a
plugin's settings or log file (`internal/guard/plugins.go:121`).

**Also strip control characters from `--title` and from a derived title, and cap it (200 characters).** The title
reaches the browser tab's title and the command's own output.

## 5. What each agent kind needs

**Measured, Codex's sandbox** (`codex sandbox -P :workspace`, which stands in for the agents' `-s workspace-write`):

| A sandboxed command | Result |
| --- | --- |
| connects to a unix socket, inside or outside its folder | refused (exit 1); allowed only with `--allow-unix-socket <path>` |
| `GET http://127.0.0.1:6267/api/v1/meta` | not sent (curl exit 7); 200 outside the sandbox |
| writes a file in its own folder | allowed |
| writes a file in another checkout's `.obor/state/` | `Operation not permitted` |
| reads a file in another checkout | allowed |

A lane's worker and a role agent in a role worktree run outside the main checkout, so `.obor/state/` is not theirs to
write. `obor mcp` is not sandboxed (a Codex worker's `task_done` reaches the socket through it), but its tools exist
for the worker and the integrator only (`internal/mcp/tools.go:51`).

**Recommendation for Codex: add `<root>/.obor/state/shown` to every start's write dirs.** `config.RoleWriteDirs`
(`internal/config/config.go:1305`) gives the reviewer its reviews folder that way, `internal/launch/launch.go:1309`
passes it on, and Codex gets `--add-dir` per entry (`kinds/codex/kind/start.go:75`). The start creates the folder
first. `obor show` then needs only a read (allowed), a write to that folder (allowed) and the `lanes` row, which
`obor whoami` reads from the same sandbox. A `show` tool in `obor mcp` is the alternative; it makes two ways to do
one thing and needs tools for roles that have none.

**Check live, per `AGENTS.md`:** `make conformance TIER=live TURN=1 KIND=codex`, and one `obor show` typed by a Codex
lane worker and by a Codex role agent in a role worktree. My probe used the sandbox subcommand, not an agent's start.

**Claude, OpenCode, pi, agy:** the kit starts none of them in an OS sandbox (`docs/design.md` names one for Codex
only). The command runs as it is. Not checked live: one `obor show` per kind belongs in the task's report.

**The command's output is one line, the link alone**, so an agent copies it into its reply without editing. A refusal
is one line that names the limit, the kinds or the rule.

**The teaching line belongs in the session start's obor context** (`guard.SessionStart`,
`internal/guard/session.go:27`), beside the `obor: role text: …` line. Reasons: it is one place; it reaches every
role, also a project's custom roles, which have no kit role text; it reaches every project at its next upgrade, while
`templates/AGENTS-section.md` is pasted into a project once; and it costs no role text edit in ten files. Proposed
words: `obor: to show the owner a file (an image, markdown, text, one self-contained HTML page), run obor show <file>
[--title "<text>"] and give them the link it prints, not the path`. "Self-contained" matters: a page that loads a
script from a CDN draws blank, and the agent cannot see why.

## 6. Cleanup

**Recommendation: the nightly sweep removes a page last shown over 30 days ago, seen or not.** This goes against the
trial default "until deleted"; the decision line leaves room for it.

**Why "until deleted" is not safe:** a page is bounded (20 MB), a file shown again replaces its page, but nothing
bounds the number of pages, and the teaching line tells every agent to show instead of printing a path. Agents name
screenshots by time or step, so each is a new page. Ten 1 MB pages a day are 3.6 GB a year in a folder the owner
never looks at. This project's whole `.obor/state` is 103 MB today.

**Why this rule:**

- It is the existing pattern: `project.Sweep` removes drafts unmodified for 14 days (`internal/project/sweep.go:22`,
  `sweepDrafts`). One more step, one constant, one test.
- 30 days is the horizon after which the log forgets an ended task (`docs/state-model.md` "The log").
- The disk then holds at most 30 days of pages, whatever the habit.
- A page that matters is a file an agent can show again, and showing it again restarts its 30 days.

**Not recommended:** a size cap at which `obor show` refuses (the agent cannot fix it, and the owner is not told), and
a rule that spares unseen pages (the pages nobody opens are the ones that pile up).

## 7. What to simplify

Parts that cost much code for little use, largest first:

1. **The event-log records of a show and a delete, with serve as their writer.** A new socket request, a handler, two
   fact kinds with their wording, a rule for the nightly prune, and a fold to build the list. The gain is up to 5 s on
   a page that is already open. Drop them (section 3).
2. **The second line "obor web is down".** A sandboxed Codex command cannot reach obor web's port, so it would print
   the line while obor web runs. obor web is a service that the service manager keeps up. Drop the line; the link is
   correct either way.
3. **`GET /api/shown/item`.** The project, task and agent pages already pick their rows from `/api/shown`. The shown
   page can do the same: "no such page" is an id that the list does not hold after a good read. One route, one type
   and one test fewer.
4. **"An id is not used again after a delete."** Holding it needs a kept marker per deleted page. A random id returns
   with a chance of one in a million per show. Say "random" in the contract.
5. **`local` on `/api/v1/meta` for own links.** The command always prints the link at `web.DefaultListen`
   (`http://127.0.0.1:6267/#/x/…`): from Codex's sandbox it cannot ask obor web for another address. An own link is
   then: a loopback host, and the port of the address the browser is using or 6267. This needs no read of meta
   and no "does not know the address yet" state. If obor web listens on another port behind a proxy with a third
   port, the link counts as any other; that is the case meta would cover.
6. **Full size keeping the clicked point in view.** The toggle is cheap; the scroll arithmetic for the clicked point is
   the fiddly part of the image body. It can follow the first version. This is the designer's and the owner's call.

Keep, though they look optional: one `seen` state for all devices (one small file), `new` against `updated` (a
comparison of two numbers), and the `Shown: <title> →` link on the agent page (the only link that works while the
agent's program takes the mouse).

## Task split

Difficulty is `agents.difficulty`'s levels. Tasks in one row of "Runs with" share no file.

| # | Task | Files | After | Runs with | Difficulty |
| --- | --- | --- | --- | --- | --- |
| 1 | The shown store and `obor show`: the folder's files, put, list, read, seen, delete, the kinds and limits, the title, the checks of section 4, the command, its help row | `internal/shown/` (new), `cmd/obor/show.go` (new), `cmd/obor/main.go`, `internal/help/help.go` | | 2 | medium |
| 2 | Own links in the Terminal view (board 7); `nosniff` and `frame-src 'none'` in `methods` | `web/src/lib/ownlink.ts` (new, + test), `web/src/ui/TermView.svelte`, `web/src/ui/LinkSheet.svelte`, `internal/web/web.go` (`methods` only), `internal/web/dist` | | 1 | medium |
| 3 | obor web's routes: the list, text, image, seen, delete, `shown_new`; the two write routes in the guard's list | `internal/web/shown.go` (new), `internal/web/web.go` (the mux, `writeRoutes`, `ProjectsEntry`), `internal/web/gzip.go`, `internal/guard/shell.go` | 1, 2 | 4, 5 | medium |
| 4 | Codex's write dir, the session start's line, one live `obor show` per kind | `internal/config/config.go`, `internal/launch/launch.go`, `internal/guard/session.go`, `kinds/codex/kind/` tests | 1 | 3, 5 | medium |
| 5 | The nightly sweep's step: pages over 30 days, content files no record names | `internal/project/sweep.go` (+ test), or a function of `internal/shown` that `obor nightly` calls beside `Sweep` | 1 | 3, 4 | simple |
| 6 | The list and the shown page: routes, the four bodies, the frame with its policy, the states, the sidebar item, the Safari check of section 1 | `web/src/lib/route.ts` (+ test), `web/src/lib/shown.ts` (new, + test), `web/src/client/api.ts`, `types.ts`, `web/src/App.svelte`, `web/src/pages/Shown.svelte`, `ShownPage.svelte`, `web/src/ui/ShownRow.svelte`, `ShownFrame.svelte` (new), `internal/web/dist` | 3 | 4, 5 | hard |
| 7 | Where else it shows: the project's section, the task's card, the agent's History section and link | `web/src/pages/Project.svelte`, `Task.svelte`, `Agent.svelte` (+ tests), `internal/web/dist` | 6 | | simple |

Notes for the specs:

- **Tasks 2, 6 and 7 each rebuild `internal/web/dist`**, so they run one after another. Task 2 does not depend on the
  Shown feature and goes first, beside task 1.
- **`ownLink` is in its own file in task 2**, not in `route.ts`, so tasks 2 and 6 share no source file.
- **Task 3 can start on task 1's exported functions** once the lead fixes them in both specs: `Put`, `List`, `Open`
  (content of one id and rev), `Seen`, `Delete`.
- **Task 6 can be split** if it is too large for one worker: the list with the markdown, text and image bodies first,
  the HTML frame with the Safari check second. Both touch `ShownPage.svelte`, so they run in that order.
- **`docs/design.md` is the lead's:** the write routes become thirteen ("obor web's write path"), and the state
  folder's files gain `shown/` ("State").
- **Task 4 touches how agents are launched:** its report carries `make conformance TIER=live TURN=1 KIND=<kind>` for
  each kind (`AGENTS.md`).

## Flagged, outside the question

- **The guard's web-write rule matches loopback names only** (`webWriteURL`, `internal/guard/shell.go:799`). A command
  that names obor web's Tailscale name or address with a write route is not denied. The rule calls itself a best
  effort; with obor web on the tailnet the gap is wider than its comment says.
- **obor web's own page has no script policy** (`web.go:307` sends `frame-ancestors` alone). Section 1, addition 4,
  is the reason a later one needs care: a `srcdoc` frame inherits it.
