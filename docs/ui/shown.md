# Shown: what agents show the owner

Design: https://claude.ai/artifact/QoRfm2DqU9yrh5Vc2nnkZt (a private Design canvas, 10 boards: 1–4 one shown page per
kind, 5 the list, 6 the project, task and agent pages, 7–9 the phone, 10 the states. Fit and Full size work on
board 1.)

## Why

An agent that wants to show an image or a draft prints a file path. The Docs page serves only markdown that git tracks,
so an image, a draft or a file in a lane has no page, and a path does not open on the phone at all.

`obor show <file> [--title "<text>"]` gives each such file a page in obor web and prints its link
(`docs/decisions.md`, 2026-12-23). Three facts about today's code shape the design:

- **Nothing may frame obor web, and no agent HTML may run at its address.** Every response carries `X-Frame-Options: DENY`
  (`methods`, `internal/web/web.go`), and obor web has no login: a script running at its own address has full control.
- **The printed address is `127.0.0.1:6267`.** On the phone that is the phone.
- **A full-screen agent program takes the mouse.** `TermView.svelte` then hands it every tap, so a printed link does not
  open on the phone, and on the Mac only with Shift+click. Codex, OpenCode, pi and full-screen Claude run this way.

## Structure

### Routes

- `#/shown/<project>`: the list.
- `#/x/<project>/<id>`: one page, for example `http://127.0.0.1:6267/#/x/obor-kit/k7m2`. The pair follows `tasks` and `t`;
  `s` is Setup's.

The id has a fixed length (4 characters). A terminal can break a link across two rows, and only the first row is then
tapped: a cut id must match no page. With plain numbers, a cut `12` would open page 1.

### One shown page (boards 1–4)

The header is the same for every kind:

- the title: `--title`, else the markdown's first `#` heading or the HTML's `<title>`, else the file name;
- one line: the kind, `shown by <agent>` (to its console), `for <task>` (to its page, when it has one), `shown 12m ago`,
  `updated 2m ago` when it was shown again, the size (an image adds its pixels, a text its lines);
- the file's path;
- the kind's own controls, then `Copy link` and `Delete`. `Copy link` copies the address the browser is using.

| Kind | Body |
| --- | --- |
| Image | **Fit** (default): the whole image, never drawn larger than its own size. **Full size**: one image pixel to one page pixel, scrolling inside its box. The control or a click on the image switches; a click keeps the clicked point in view. An image that fits at full size has no control. |
| Markdown | The Docs reading view: `.prose`, `On this page` from two headings up, task, review and doc links. A heading used as the title is cut from the body. |
| Text and code | Monospace, whole file, so the browser's find works in it. Code: line numbers, long lines scroll in the box. `.txt`, `.log` and files with no extension start wrapped. `Wrap lines` switches (no numbers while wrapped); `Copy text`. No syntax colours. |
| HTML page | A sandboxed frame, below. |

**Following an update.** The page stays mounted and swaps the content when its revision changes. Markdown and text keep
the scroll position. An image keeps Fit or Full size, and the old one stays until the new one is loaded. An HTML page
loads again from its top: obor web cannot read a sandboxed page's scroll position.

**Delete** asks first (board 10): obor's copy goes and the link stops working; the agent's own file stays. It then opens
the list.

**Comments later:** the column at the right (`On this page`) is where they go, and a sheet on the phone. Nothing is drawn
there for them. On an HTML page a comment could only be about the whole page, not a place in it.

### The HTML frame (board 2)

- `<iframe sandbox="allow-scripts" srcdoc=…>` and no other sandbox permission. The HTML arrives as JSON and is never
  served as a page of its own, so no address runs it outside the frame.
- The page puts a policy `<meta>` before the HTML: `default-src 'none'; script-src 'unsafe-inline'; style-src
  'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:`. The file must carry everything it uses.
  Put before the doctype, the `<meta>` does not change how the page is drawn: a `srcdoc` page has no quirks mode.
- obor web's own `Content-Security-Policy` gains `frame-src 'none'`. It stops a page from sending its frame to another
  address, which the `<meta>` cannot stop. `srcdoc` still loads.
- obor web never listens to messages from the frame.

Checked in Chrome with a throwaway server: a script in the frame ran, and could not read the parent page, storage, or
move or open a tab. Its `fetch`, POST, WebSocket and image requests to the server were not sent. A self-navigation
reached the server without `frame-src 'none'` and did not with it. Safari was not checked; the task that builds this
checks it on the phone.

**It looks like a frame.** A 2 px border and a bar that is always there: `Page made by <agent>` and `not part of obor
web · no network`. obor web's sidebar and top bar stay visible, and there is no full-screen button. The frame's
background is white, so a page that sets no colours stays readable in the dark theme. It fills the window's height below
the top bar and scrolls inside: its own height cannot be read from outside.

### The list (board 5)

`Shown to you`: one card of rows, last shown first, so an update moves its row up. A row has the kind's icon, the title,
agent, task, path and age. The title is the link and covers the row.

**Unseen is a word, not a colour.** A row the owner has not opened has a bold title and `new`, or `updated` when it was
shown again since. Opening the page clears it. It adds nothing to the needs-you badges, the tab title's count, the Fleet
page or the project's dot.

### Where else it shows (board 6)

- **Sidebar:** `Shown`, after `Docs`, with a grey `2 new` when there is something unseen (`new` and `updated` together).
- **Project page:** a `Shown to you` section under `Agents`, only the unseen ones, at most three, with `all 5 →`. The
  section is absent when nothing is unseen.
- **Task page:** a `Shown` card in the right column, under `Last gate`, with everything shown for the task. Absent when
  empty.
- **Agent page:** a `Shown` section first in History. On the row with `Terminal | History`, the agent's newest unseen page
  is a link: `Shown: <title> →`. It works when the agent's program takes the mouse, and when the link has scrolled away.
  A page already opened is in History.

The three pages read `/api/shown` beside their own data and pick their rows from it.

### The link in the Terminal view (board 7)

An address is **obor web's own** when its host and port are the ones obor web listens on (`localhost` and `127.0.0.1` count
as one) and its hash is a page of obor web. The port must match: an agent's dev server on another port also uses
`127.0.0.1` and may use hashes.

| | Own link | Any other link |
| --- | --- | --- |
| Mac, click | A new tab, at the address the browser is using | A new tab, as printed |
| Phone, tap | `LinkSheet` titled `Open in obor web?`: the address it will open, `Open` (same tab, Back returns to the Terminal), `Copy link` (that address), `Cancel` | Today's sheet |

This covers every obor web page an agent prints, not only shown ones. While the page does not know obor web's address
yet, the link counts as any other.

### States (board 10)

| State | What shows |
| --- | --- |
| Loading, failed, stale | `.loading`, `.failed` and the `Stale` mark, as on every page |
| Empty list | `No agent has shown you anything here yet.` and the command an agent runs |
| No such page (404) | `There is no page k7m2 in obor-kit.` It was deleted, or the link was cut. `All shown →` |
| Deleted while open | `This page was deleted.` in place of the content. A 404 after a good read, never the `Stale` mark |
| Image the browser cannot draw | `This browser cannot draw this image.`, the path and `Copy path` |
| Too large, or another kind | No page. `obor show` refuses with one line naming the limit or the kinds, so the agent can fix it. A page that exists keeps its last good content |

The kind comes from the file name, in this order: png, jpg, gif, webp, avif and svg are images; `.md` is markdown; `.html`
and `.htm` are HTML pages; any other file that is valid UTF-8 is text. Limits: an image 20 MB, the rest 2 MB.

### Narrow width (boards 7–9)

- **Under 1280 px** `On this page` becomes the `Sections` button and sheet of the Docs page.
- **Under 860 px** the header stacks, its buttons are 44 px high, and a row drops the path.
- An image starts at Fit; Full size scrolls in its box. The frame keeps its border and bar, 8 px from the screen's edges.
- The page never scrolls sideways.

## Components

| Component | Shows | Reads |
| --- | --- | --- |
| `web/src/pages/Shown.svelte` (new) | the list | `api.shown` |
| `web/src/pages/ShownPage.svelte` (new) | the header, the body per kind, delete, the states | `api.shownItem`, `api.shownText`, `api.docs` (which paths link) |
| `web/src/ui/ShownRow.svelte` (new) | one row, on the list and the project, task and agent pages | a `Shown` |
| `web/src/ui/ShownFrame.svelte` (new) | the frame and its bar | the HTML text, the agent |
| `web/src/ui/DocOutline.svelte`, `Segmented`, `Section`, `Rel`, `Stale`, `AgentLink`, `TaskLink` | as today | |
| ui-sdk's `alert-dialog` | the delete question | |

## Change list

- **`web/src/lib/route.ts`** (+ test): kinds `shown` and `x` (`x` needs an id), `href.shown`, `href.shownPage`, and
  `ownLink(url, local)`: the hash of an own link, else null.
- **`web/src/App.svelte`:** the two pages, the sidebar item with its count, the crumbs `Shown / <title>`. The shown page
  gives App its title, so several open tabs can be told apart; until it loads, the id stands there.
- **`web/src/pages/Shown.svelte`, `ShownPage.svelte`, `web/src/ui/ShownRow.svelte`, `ShownFrame.svelte`:** new.
- **`web/src/client/api.ts`, `types.ts`:** the reads and the two writes below, `Shown`, and a read of `/api/v1/meta` (the page
  has none today).
- **`web/src/lib/shown.ts`** (+ test): unseen, `new` or `updated`, which rows a task or an agent has, whether a text
  starts wrapped, the HTML with its policy.
- **`web/src/ui/TermView.svelte`:** `click` and `touchend` ask `ownLink`. Mouse handling stays as it is.
- **`web/src/ui/LinkSheet.svelte`:** the own-link variant. The sheet for other links stays.
- **`web/src/pages/Project.svelte`, `Task.svelte`, `Agent.svelte`:** the section, the card, the History section and the
  link beside the `<task> spec →` link.
- **`web/src/pages/Docs.svelte`:** unchanged. The shown page uses `md`, `docLinks`, `splitTitle` and `DocOutline`
  directly.
- **`internal/web/web.go`:** `frame-src 'none'` in the policy `methods` sets. The routes are in the data item below.
- **Role texts:** one line telling every agent to use `obor show` instead of printing a path.

## Needs new data (a separate item)

**`Shown`**, one shown page:

| Field | What it is |
| --- | --- |
| `id` | fixed length, unique in the project, not used again after a delete |
| `kind` | `image`, `markdown`, `text` or `html` |
| `title` | resolved as above; a later show without `--title` keeps a title given before |
| `path` | the file's path in its checkout, or the full path outside one |
| `agent`, `task` | who showed it last and for which task; each absent when there is none |
| `shown`, `updated` | first and last time, epoch seconds |
| `rev` | goes up with each show |
| `seen_rev` | the last `rev` the owner opened; 0: never |
| `bytes` | the content's size |

**Endpoints:**

| Route | Answer |
| --- | --- |
| `GET /api/shown?project=` | every `Shown`, last shown first |
| `GET /api/shown/item?project=&id=` | one `Shown`; 404 when there is none |
| `GET /api/shown/text?project=&id=&rev=` | `{rev, text}` for markdown, text and HTML, as JSON. The page asks only when `rev` changes: a 2 MB text must not travel with every 5 s refresh |
| `GET /api/shown/image?project=&id=&rev=` | the image's bytes; any other kind is refused |
| `POST /api/shown/seen` | `{project, id, rev}`, sent when the content is on a visible page |
| `POST /api/shown/delete` | `{project, id}` |

**Also:** `shown_new` on each row of `/api/projects` (the sidebar's count), and `local` on `/api/v1/meta`: the address obor
web listens on.

**The command** (`obor show`) is part of this item: it keeps the copy, prints the link at that same address, or refuses.
When obor web is not running it still keeps the copy and prints the link, with a second line saying obor web is down.

**What these must hold to:**

- **The image route sends `Content-Security-Policy: sandbox; default-src 'none'; style-src 'unsafe-inline'` and
  `X-Content-Type-Options: nosniff`.** An SVG can carry a script. In an `<img>` it does not run, but opened at its own
  address without these headers it would run with full control of obor web.
- **The same file** is the same full path and the same task. A lane's folder is used again by the next task, so by path
  alone the next `shot.png` would overwrite an earlier task's page. Without a task, two agents that show the same path in
  the main checkout update one page: it is one file.
- Both POST routes go in `writeRoutes`, so the guard refuses them to agents.
- A show and a delete each leave a record in the project's event log, so an open page follows at once through its cursor.
  `seen` leaves none: another device shows it at its next refresh, within 5 s.

## Left out

- Comments; earlier versions of a page; sharing outside the machine.
- Small pictures in the list: the phone would load every full image, or obor would have to make small copies.
- A filter, folders and deleting several at once. The browser's find covers a short list.
- PDF, video, and an HTML page or markdown with files beside it.
- Own links in a task's spec or report opened on the phone. The task's `Shown` card has the page.
- A link that a terminal broke across two rows: it opens the "no such page" state, and the list has the page.

## Open questions for the owner

1. **Is "seen" one state for all your devices, or one per browser?** Recommended: one for all. Otherwise what you opened
   on the Mac stays `new` on the phone. It costs one write route.
2. **May a shown HTML page load things from the internet (a chart library, a font)?** Recommended: no. With network
   access, a page could send its content out, and you chose local only. Agents must then put everything in the one file.
3. **On the phone, should a tap on an obor web link open it even when the agent's program takes the mouse?** Recommended:
   no. You decided on 2026-12-07 that the Terminal only passes events on; the `Shown: <title> →` link above it, and
   History for older ones, cover this.
4. **Should an own link on the phone skip the sheet and open at once?** Recommended: keep the sheet. A tap by accident
   would leave the Terminal.
5. **How long are pages kept?** Recommended: until you delete them. If they take too much room, a limit by age can follow.
