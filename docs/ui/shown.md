# Shown: what agents show the owner

Design: https://claude.ai/artifact/QoRfm2DqU9yrh5Vc2nnkZt (a private Design canvas, 10 boards: 1–4 one shown page per
kind, 5 the list, 6 the project, task and agent pages, 7–9 the phone, 10 the states. Board 1's Fit and Full size
control is not built: "An image opened large" below has both sizes.)

## Why

An agent that wants to show an image or a draft prints a file path. The Docs page serves only markdown that git tracks,
so an image, a draft or a file in a lane has no page, and a path does not open on the phone at all.

`obor show <file>… [--title "<text>"]` gives such a file, or several images together, a page in obor web and prints its
link (`docs/decisions.md`, 2026-12-23 and 2026-12-24). Three facts about today's code shape the design:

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
| Several images | "Several images" below. |
| Image | The whole image, never drawn larger than its own size. A click opens it large, below. |
| Markdown | The Docs reading view: `.prose`, `On this page` from two headings up, task, review and doc links. A heading used as the title is cut from the body. |
| Text and code | Monospace, whole file, so the browser's find works in it. Code: line numbers, long lines scroll in the box. `.txt`, `.log` and files with no extension start wrapped. `Wrap lines` switches (no numbers while wrapped); `Copy text`. No syntax colours. |
| HTML page | A sandboxed frame, below. |

**Several images.** All of them one after another in the order given, each whole, never cropped and never larger than
its own size. Over each stands its letter (A, B, C …) and its file's name, so the owner can say "B" in the chat; files
with equal names show their folder too, and as many folders as tell them apart. Two columns when each is at least
about 390 px wide (the page's own width is 800 px or more), else one; under 860 px an image runs to the screen's
edges. The page scrolls. A click on an image opens it large, below. The page takes no choice and tells no agent
anything. The header says `4 images`, their size together and no path; a label's tooltip has its file's path. An image
that fails says so in its own place. The page is seen when the first of its images is drawn, whichever that is. It
never updates: every `obor show` of several images is a new page.

**An image opened large.** On both kinds of page, a click or tap on an image that has more pixels than the page draws opens
the viewer: a modal dialog over the whole window, with a thin bar (the letter and name on a page of several, the title on
a single one, and `Close`) and the image under it. Such an image has the zoom-in cursor, is reached with Tab and opens with
Enter or Space. An image drawn at its own size has none of this.

- **Two sizes.** Fitted: the whole image, as large as the window allows and never larger than its own size. Full size: one
  image pixel to one page pixel. A click on the image, Enter or Space switches; a click keeps the clicked point in view.
- **It opens fitted.** When fitted is under 1.25 times the width drawn on the page (every wide image on a phone), it opens
  at full size, with the clicked point in view.
- **At full size it pans** by scroll, trackpad, touch and dragging with the mouse. A drag is no click. The browser's own
  pinch zoom works.
- **Closing:** `Close`, Escape or a click beside the image. The page is at the same scroll position and the image has the
  focus.
- It draws the bytes the page has loaded, with no second request.

**Following an update.** The page stays mounted and swaps the content when its revision changes. Markdown and text
keep the scroll position. The old image stays until the new one is loaded, in an open viewer too, which keeps its size
(fitted or full). An HTML page loads again from its top: obor web cannot read a sandboxed page's scroll position.

**Delete** asks first (board 10) and says what goes: obor's copy, and the agent's file when it is a temporary one. A file
in a project or outside the temp folders stays, and the question counts it. The rule is `docs/design.md` "Shown". It then
opens the list.

**Comments later:** the column at the right (`On this page`) is where they go, and a sheet on the phone. Nothing is drawn
there for them. On an HTML page a comment could only be about the whole page, not a place in it.

### The HTML frame (board 2)

- `<iframe sandbox="allow-scripts" srcdoc=…>` and no other sandbox permission. The HTML arrives as JSON and is never
  served as a page of its own, so no address runs it outside the frame.
- The page puts a policy `<meta>` before the HTML: `default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; webrtc 'block'; style-src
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
agent, task, path and age; a page of several images has `4 images` in the path's place, at every width. The title is the
link and covers the row.

**Deleting several.** Each row starts with a checkbox, on this page only; it stands above the title's link, so a click on it
never opens the page. A bar over the list, in view while the list scrolls, has `Select all` (mixed when some are ticked),
`12 selected · 84.0 MB` and `Delete`, disabled with nothing ticked. An empty list has no bar. Shift+click gives every row
between a checkbox and the one clicked before it the state it gets.

Only what the owner ticked is ticked: a page that arrives stays unticked, after `Select all` too, and one that goes
leaves the count. Leaving the list forgets the ticks. `Delete` asks once, with the shown page's question in the plural
(`Delete 12 pages?`, `obor deletes its copies and the agents' files. 3 files in a project or outside the temp folders
stay. This cannot be undone.`); the pages and the numbers are fixed when it opens. Then the list is read again and nothing is
ticked. A failure stays in the question, and what is left stays ticked: a page whose temporary file cannot be removed is
left. Under 860 px the checkboxes' touch areas and the button are
44 px.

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

An address is **obor web's own** when its host is a loopback name, its port is the browser's own or 6267, and its hash is a page of
obor web. The port must match: an agent's dev server on another port also uses
`127.0.0.1` and may use hashes.

| | Own link | Any other link |
| --- | --- | --- |
| Mac, click | A new tab, at the address the browser is using | A new tab, as printed |
| Phone, tap | `LinkSheet` titled `Open in obor web?`: the address it will open, `Open` (same tab, Back returns to the Terminal), `Copy link` (that address), `Cancel` | Today's sheet |

This covers every obor web page an agent prints, not only shown ones.

### States (board 10)

| State | What shows |
| --- | --- |
| Loading, failed, stale | `.loading`, `.failed` and the `Stale` mark, as on every page |
| Empty list | `No agent has shown you anything here yet.` and the command an agent runs |
| No such page (404) | `There is no page k7m2 in obor-kit.` It was deleted, or the link was cut. `All shown →` |
| Deleted while open | `This page was deleted.` in place of the content, and that the agent's file went too if it was a temporary one. Gone from the list after a good read, never the `Stale` mark |
| Image the browser cannot draw | `This browser cannot draw this image.`, the path and `Copy path` |
| Too large, or another kind | No page. `obor show` refuses with one line naming the limit or the kinds, so the agent can fix it. A page that exists keeps its last good content |

The kind comes from the file name, in this order: png, jpg, gif, webp, avif and svg are images; `.md` is markdown; `.html`
and `.htm` are HTML pages; any other file that is valid UTF-8 is text. Limits: an image 20 MB, the rest 2 MB.

### Narrow width (boards 7–9)

- **Under 1280 px** `On this page` becomes the `Sections` button and sheet of the Docs page.
- **Under 860 px** the header stacks, its buttons are 44 px high, and a row drops the path.
- A tap opens a wide image at full size, and touch pans it. The viewer's `Close` is 44 px high. The frame keeps its
  border and bar, 8 px from the screen's edges.
- The page never scrolls sideways.

## Components

| Component | Shows | Reads |
| --- | --- | --- |
| `web/src/pages/Shown.svelte` (new) | the list, its bar and what is ticked | `api.shown` |
| `web/src/pages/ShownPage.svelte` (new) | the header, the body per kind, delete, the states | `api.shown`, `api.shownText`, `api.docs` (which paths link) |
| `web/src/ui/ShownRow.svelte` (new) | one row, on the list (there with its checkbox) and the project, task and agent pages | a `Shown` |
| `web/src/ui/ShownDelete.svelte` | the `Delete` button and its question, on the list and the shown page | the pages (their ids and `stays`) |
| `web/src/ui/ShownImage.svelte` | the one image of a page, at its revision | `api.shownImage` |
| `web/src/ui/ShownImages.svelte` | several images, each under its letter and name | a `Shown`'s `images`, `api.shownImage` with the image's number |
| `web/src/ui/ShownZoom.svelte` | an image on either page, and the viewer it opens | the loaded image's address and size, its name and letter |
| `web/src/ui/ShownFrame.svelte` (new) | the frame and its bar | the HTML text, the agent |
| `web/src/ui/DocOutline.svelte`, `Segmented`, `Section`, `Rel`, `Stale`, `AgentLink`, `TaskLink` | as today | |
| ui-sdk's `alert-dialog`, `checkbox`, `dialog` | the delete question, the list's checkboxes, the viewer | |

## Change list

- **`web/src/lib/route.ts`** (+ test): kinds `shown` and `x` (`x` needs an id), `href.shown`, `href.shownPage`.
- **`web/src/lib/ownlink.ts`** (new, + test): the hash of an own link, else null.
- **`web/src/App.svelte`:** the two pages, the sidebar item with its count, the crumbs `Shown / <title>`. The shown page
  gives App its title, so several open tabs can be told apart; until it loads, the id stands there.
- **`web/src/pages/Shown.svelte`, `ShownPage.svelte`, `web/src/ui/ShownRow.svelte`, `ShownFrame.svelte`:** new.
- **`web/src/client/api.ts`, `types.ts`:** the reads and the two writes below, and `Shown`.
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

## Data

The contract is `docs/design.md` "Shown". A `Shown` has `id`, `kind` (`image`, `images`, `markdown`, `text`, `html`), `title`, `path`, `agent`,
`task`, `shown` and `updated` (epoch seconds), `rev`, `seen_rev` (0: never opened), `bytes` and `stays` (how many of its original files a delete leaves, computed for the
list's answer). Kind `images` has an empty
`path` and `images`, each with its `type`, `path` and `bytes`.

| Route | Answer |
| --- | --- |
| `GET /api/shown?project=` | every `Shown`, last shown first. The shown page picks its own from it: an id the list lacks after a good read is "no such page" |
| `GET /api/shown/text?project=&id=&rev=` | `{rev, text}` for markdown, text and HTML; asked only when `rev` changes |
| `GET /api/shown/image?project=&id=&rev=` | the image's bytes; any other kind is refused. With `&n=`, image `n` (from 1) of a page of several; one it lacks is a 404 |
| `POST /api/shown/seen` | `{project, id, rev}`, sent when the content is on a visible page |
| `POST /api/shown/delete` | `{project, ids}`: every page of `ids`, with its temporary originals. No ids or an invalid one is a 400 that deletes nothing; an id with no page is no error; a file that cannot be removed does not stop the rest, and the errors come back together; an original that cannot be removed keeps its page |

`/api/projects` carries `shown_new` on each row, for the sidebar's count.

## Left out

- In the viewer: going from one image to the next, zoom steps or a slider, rotating, downloading, two images side by side.
- Opening an image inside a shown HTML page or markdown.
- Choosing among several images on their page; HTML pages or markdown side by side.
- Comments; earlier versions of a page; sharing outside the machine.
- Small pictures in the list: the phone would load every full image, or obor would have to make small copies.
- A filter and folders. The browser's find covers the list.
- PDF, video, and an HTML page or markdown with files beside it.
- Own links in a task's spec or report opened on the phone. The task's `Shown` card has the page.
- A link that a terminal broke across two rows: it opens the "no such page" state, and the list has the page.

## Decided (2026-12-23)

"Seen" is one state for all devices. A shown page loads nothing from the internet. A tap opens nothing while the agent's program takes the
mouse; the `Shown: <title> →` link covers it. The phone keeps the sheet. A page goes 30 days after it was last shown.
