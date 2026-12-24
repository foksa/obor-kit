# Shown sets: the owner picks one of several images

Design: https://claude.ai/artifact/CeFc3oMNHPsCdzDA9Bpu3m (a private Design canvas, 12 boards: 1–2 desktop, 3–6 and 8 the
phone, 7 the iPad, 9 the pick bar in each state, 10 the lists, 11 mixed shapes and transparent images, 12 HTML mock-ups,
later. Boards 1–7 work: open, next, choose, type, pick, change.)

This page adds to `docs/ui/shown.md`. What is not named here stays as that page says.

## Why

An agent that offers four images sends four links, and the owner compares them from memory. On 2026-12-24 `city-defender`
showed this whole case: its lead waits on the owner for "title screen pick (A/B/C)", its four images are four pages, and
nothing on them takes the answer.

`obor show a.png b.png c.png --title "Logo directions"` makes one page with one link. The page shows all images at once and
carries the pick back.

What was hard:

- **The agent often cannot be told.** `web.control` is off by default, and it is off in `city-defender`. A role agent is
  usually stopped once its brief is done. A lane worker takes no typed prompt. The page needs a useful answer in each case.
- **The pick arrives as the owner's own words.** An owner prompt is typed untagged, as the owner's turn. A title or a file
  name in it was written by an agent, so an agent could put words in the owner's mouth.
- **Letters and file names can disagree.** With `current.png option-a.png`, A is `current.png`. The letter therefore never
  stands without its file, on the page and in the line the agent gets.

## Structure

### The command

- `obor show <file>… [--title "<text>"]`. One file is today's page. Two to 12 images are a set.
- The letters follow the order of the arguments: the first file is A.
- It prints one line, the link.
- With no `--title`, the title is `logo-ring.png and 3 more`.
- All or nothing. Each file passes today's checks (20 MB per image). The first refusal is the one line printed, and no page
  is made.

| Refused | The line |
| --- | --- |
| a file that is no image | `refused: notes.md is markdown: a set holds only images` |
| more than 12 | `refused: 17 images: a set holds at most 12` |
| more than 40 MB together | `refused: 52 MB of images: a set holds at most 40 MB` |
| the same file twice | `refused: logo-ring.png is given twice` |

40 MB because the phone loads every image in full: obor makes no small copies.

### The page: all images (boards 1, 3, 7, 8, 11)

The header is today's: the title, `4 images`, `shown by`, `for`, `shown 2m ago`, the size of all, the folder when the files
share one. `Copy link` and `Delete` stay. Under 860 px they move below the images, so the images start higher.

**A tile** is an image over its label: the letter, the file name, the pixel size (left out where a tile is under 200 px
wide). Two files of one name show their folder too (`v1/logo.png`). A tap on the image opens it large. A tap on the label
chooses it without opening.

**One box size for the whole set.** Every image is whole inside its box and never larger than its own size
(`object-fit: scale-down`). Nothing is cropped: a crop could hide the difference the owner is looking for.

**The grid takes the largest boxes that all fit on the screen.** The box's shape is the set's middle width-to-height ratio,
kept between 1:2 and 4:1. The number of columns is the one that gives the largest box with every row in view. Four logos are
one row on a desktop and 2 × 2 on a phone; two banners stand one above the other. A much wider or taller image than the
rest is a thin strip in its box: its pixel size says so, and it is read large.

**More than 8 images:** when no column count fits, tiles keep their smallest width (104 px on a phone, 200 px on wider
screens) and the page scrolls under the pick bar. The letters wrap to two rows.

**Transparent images** get a switch, `Behind: Dark | Light`, for the whole set. It starts as the page's theme. It shows only
when an image has a transparent pixel (each image drawn once into a 64 px canvas and its alpha read). Dark ink on the dark
theme is invisible without it.

### One image large (boards 2, 4)

- The large image replaces the grid and the header. It has an address of its own, `#/x/<project>/<id>/b`, so the browser's
  Back returns to all images and a link can point at one.
- Above it: `‹ All 4`, `Fit | Full size` as on today's image page, and `Behind`.
- Previous and next go around the set. On the phone they are just under the image, within the thumb's reach.
- The letters in the pick bar also switch the large image. Each image is drawn in the same place, so A and C compare by
  tapping A, C, A.
- Next and previous replace the address and add no step to Back.
- `Fit` or `Full size` stays while the owner goes from image to image.

### The pick bar (boards 1–9)

One bar serves both views. On the phone it is fixed to the bottom of the window. On wider screens it follows the images and
sticks to the bottom when they are taller than the window. It is obor web's own markup, outside every image.

1. **The letters and `None`**, one choice. Opening an image chooses it: the bar always speaks about the image last touched.
2. **A few words**, optional, up to 500 characters. The placeholder is `A few words (optional)`, for None `What should change?`.
3. **The button names what happens:** `Pick B`, `Pick none`.
4. **The line, word for word, and who gets it:** `ob-designer gets: I pick B (…)`.

Until a letter is chosen, the bar has only the letters. When it grows, the grid behind it keeps its size.

A pick takes two taps: the letter (or the image), then `Pick B`. One tap would send words to an agent while the owner scrolls.

### What the agent receives

| The owner | The line |
| --- | --- |
| picks | `I pick B (docs/brand/logo/logo-fence.png) from shown page k7m2.` |
| picks, with words | `I pick B (docs/brand/logo/logo-fence.png) from shown page k7m2: but darker` |
| picks none | `I pick none of the 4 images on shown page k7m2: too busy, try plain letters` |
| changes the pick | `I changed my pick on shown page k7m2 to C (docs/brand/logo/logo-word.png), not B.` |
| changes only the words | `I still pick B (docs/brand/logo/logo-fence.png) from shown page k7m2: darker, and square` |

When the lead gets it for another agent, `, shown by ob-l-03 for T-2360` follows the page's id.

- The path is the page's `repoPath`, so an agent with a fresh session or the lead can find the file.
- **The title is not in the line**, because an agent writes it freely. The path is the only text of an agent's in it, and the
  owner reads the whole line above the button before it goes.
- Line breaks and control characters in the path and the words become spaces. The line starts with `I`, so no CLI takes it
  for a command.

### Who gets it

The page sends the line on the existing route, `POST /api/v1/agent/prompt`. It asks these in order:

1. `web.control` is off: nobody. The page gives the line to copy.
2. The agent that showed the set runs and takes a prompt: that agent. At a question or a dialog it is still that agent, and
   the line waits for it: the question may be this very choice.
3. The agent is stopped, gone, a lane worker or the integrator, or the owner's shell showed the set: the lead.
4. The lead cannot take it either, or serve is down: nobody, as in 1.

A lane worker's pick does not use `Resume` on its task. What `obor resume` does depends on the task's state: with a review
out it sends the task back to its worker, and at a failed gate it gates again. A pick must do neither.

### States (board 9)

| State | Before the pick | After it |
| --- | --- | --- |
| Agent idle | `Pick B` | `You picked B · logo-fence.png`, `"but darker" · ob-designer was told 4m ago`, `Change` |
| Agent working | `Pick B`, `It reads this after its current step.` (or `after its turn`, by `while_working`) | the same |
| Stopped, gone, a lane worker | `Pick B`, `ob-designer is not running, so this goes to ob-lead.` | `… ob-lead was told 1m ago` |
| At a question | `Save and copy`, `ob-designer waits at a question and takes no prompt now. Answer it in its Terminal →` | `ob-designer has not been told`, `Copy line`, `Change`; `Send` once it takes a prompt |
| `web.control` off, nobody runs, or serve down | `Save and copy`, the reason, a link to Setup → Web when that is the reason | `obor web did not tell ob-designer`, `Copy line`, `Change`; `Send` once somebody takes a prompt |
| No answer came | | `No answer yet: ob-designer may have it. Ask again never sends it twice.`, `Ask again`, `Copy line` |
| Refused by serve | | not told, with `refusalText`'s words, `Copy line`, `Send`, `Change` |
| The pick could not be saved | the choice and words stay, the error, nothing was sent | |
| An image fails | its tile says `This browser cannot draw this image.` or `trying again`; it can still be picked | |

The page never sends a waiting pick by itself: `Send` is the owner's tap.

A pick is saved before the agent is told, with the call id of its prompt. A page closed between the two, or another device,
shows `not told` and sends again with that id. Serve answers a repeated id with its first reply, so the agent is told once.

`Change` brings the letters back with the pick still marked. It tells the agent again. The last pick wins. After a pick that was
not told, the line is a first pick's (`I pick …`): the agent knows of no other.

### After a pick: the lists (board 10)

The picked tile keeps its border and gets the word `picked`. A set is one row and counts once as `new`:

- The icon is a stack of pictures. The line under the title says `4 images`, then `4 images · you picked B` or
  `4 images · you picked none`.
- The Task page's card and the Agent page's History use the same row.
- The link beside `Terminal | History` reads `Shown: Logo directions · 4 images →`.
- The Project page lists only unopened pages, so a picked set is not there. A set opened without a pick is not there
  either: agents also show sets that ask for nothing.

### A new round is a new page

**Each `obor show` of a set makes a new page and a new link. A set never changes after it was shown.**

- The old page keeps its images and its pick: "B, but darker" stays beside the B it was about.
- A pick can never land on images that changed under the owner's thumb.
- The old page says `newer set, 2m ago →` in its header when the same agent showed a later set with the same title.

The other way, updating the page as a single file does, needs a rule for what makes two sets the same (a round usually has
new file names), drops the old images, and must clear or carry over the pick. The cost of a new page is one more row when an
agent corrects a set.

## "And similar": other kinds

The page fits other kinds with no second layout: a tile, a large view and the pick bar, where only the tile's and the large
view's drawing depend on the kind.

| Kind | Tile | Large | Cost | Recommendation |
| --- | --- | --- | --- | --- |
| HTML mock-ups (board 12) | `ShownFrame`'s sandbox drawn at 1280 px and scaled down, with its `Page made by` bar; obor web's button covers it, so a tap opens it | today's `ShownFrame` | one web task and a small one in `internal/shown`; at most 4, because each tile runs its own scripts; a phone check | next, when the owner asks |
| Markdown texts | the first lines, cut | today's reading view; the letters switch texts | about half of that | not planned: cut text compares poorly, so only the large view helps |

A mock-up can draw a fake `Pick` button. It reaches nothing: the frame has no origin and obor web listens to no message.

A set holds one kind. Until HTML sets exist, an agent shows pictures of its mock-ups.

## Components

| Component | Shows | Reads |
| --- | --- | --- |
| `web/src/pages/ShownPage.svelte` | the header; for a set, `ShownSet` in place of the body | `api.shown` |
| `web/src/ui/ShownSet.svelte` (new) | the grid, the large view, `Behind` | a `Shown` with `items`; the letter in the route |
| `web/src/ui/PickBar.svelte` (new) | the bar in every state | the set, its `pick`, `feed.rows` (the shell holds the feed on every project page) |
| `web/src/ui/ShownImage.svelte` | the large image, `Fit` and `Full size` as today | `api.shownImage` with `n` |
| `web/src/ui/ShownRow.svelte`, `ShownIcon.svelte` | the count and the pick; the stack icon | a `Shown` |
| `web/src/ui/Segmented.svelte` | the letters, `Behind`, `Fit \| Full size` | |

`PromptBox` is not used: it never sends an empty text, and on a phone its button is an icon with no word.

## Data (new)

`internal/shown` owns it. `obor web` writes `seen`, `pick` and deletes, as files; serve is not asked.

- **The record** `<id>.json`: `kind` is `set`, `rev` stays 1, and `items` lists `{kind: "image", image_type, path, bytes}` in
  order. `path` is the shared folder or empty, `bytes` the sum. The contents are `<id>.1.<n>`.
- **The pick** `<id>.pick`: `{n, note, call, at, to, told}`. `n` is the image from 1, 0 for none. `call` is the prompt's call id,
  `to` who gets it, `told` when it was told (0: not yet).
- `GET /api/shown` gives `items` and `pick` (absent: none) on a set.

| Route | Does |
| --- | --- |
| `GET /api/shown/image?project=&id=&rev=&n=` | image `n` of a set |
| `POST /api/shown/pick` `{project, id, n, note, to, call_id}` | saves the pick in place of the last one, not told |
| `POST /api/shown/told` `{project, id, call_id}` | marks the pick told; a call id that is not the current pick's changes nothing |

`POST /api/shown/pick` works with `web.control` off, as `seen` and `delete` do: it tells no agent.

## Change list

Three tasks, in this order. 2 and 3 both rebuild `internal/web/dist`, so they do not run side by side.

**1. The command, the store and the routes (Go)**

- **`cmd/obor/show.go`:** several files. The one-file path is unchanged.
- **`internal/shown/admit.go`:** the set's four refusals, on top of `admit` per file.
- **`internal/shown/shown.go`:** kind `set`, `items`, a `PutSet` that always makes a new id, `Open` with `n`, `Pick`, `Told`;
  `Delete` removes the pick and the items' contents. `Put` skips sets when it looks for a file's page.
- **`internal/shown/sweep.go`:** the pick and the items' contents go with their record; they stay while it stays.
- **`internal/web/shown.go`, `web.go`:** `n` on the image route, the two write routes, `forgetShown` after each.
- **`internal/help/help.go`, `internal/agents/text.go` (`ShowLine`):** several images make one page to pick from; the first is A.
- **`docs/design.md` "Shown"** and the two lists of write routes in "obor web's write path": the lead's.

**2. The set's page (web)**

- **`web/src/client/types.ts`, `api.ts`:** `items`, `pick`, `n`, the two writes.
- **`web/src/lib/route.ts`** (+ test): `#/x/<project>/<id>/<letter>`. The letter must not remount the page (`pageKey`), and a
  letter the set lacks shows all images.
- **`web/src/lib/shown.ts`** (+ test): the grid's columns (`gridOf`: count, ratio, width, height), letters, labels that tell two
  equal names apart, the newer set.
- **`web/src/ui/ShownSet.svelte`:** new. **`ShownImage.svelte`:** `n`, and the room the bar takes.
- **`web/src/pages/ShownPage.svelte`:** the set's header and body; seen when its first image is drawn.
- **`web/src/ui/ShownRow.svelte`, `ShownIcon.svelte`, `web/src/pages/Agent.svelte`:** the count, the pick, the icon.
- **`web/src/app.css`:** one token, the dark side of `Behind`. The light side is `--ui-page`.
- `Project.svelte`, `Task.svelte`, `Shown.svelte`: unchanged.

**3. The pick (web)**

- **`web/src/lib/pick.ts`** (new, + test): the line, who gets it, the bar's state. Pure functions.
- **`web/src/ui/PickBar.svelte`** (new, + test): saves, sends with `api.prompt` and `answerOf`, marks told.
- **`web/src/pages/ShownPage.svelte`:** the bar under the set.
- `writes.svelte.ts` and `ControlSlot.svelte`: unchanged. The pick keeps its own call id, and the agent's History lists the
  prompt from serve's record as it lists every owner prompt.
- Check on the phone: the bar with the keyboard open, and 12 images over Tailscale.

## Left out

- Swiping between large images: at Full size it would fight the scrolling, and the letters do the same work.
- Picking two, a ranking, a vote.
- Small pictures in the lists.
- A command that reads the pick back. A pick that was not told waits on the page for the owner.
- Joining single pages that were shown one by one into a set.

One effect to know: any owner prompt to the lead ends its wait on the owner. A lead that waits for three things and gets one
pick must put its wait back, as after any other owner prompt.

## Open questions for the owner

1. **Letters or numbers?** Recommended: letters. You and the agents already say "A/B/C", and "2, but darker" could mean a size or
   a round. The risk is `current.png` becoming A beside `option-a.png`; the file name beside the letter covers it.
2. **When the agent is stopped or is a lane worker, does the lead get the pick?** Recommended: yes. The lead can brief or resume it.
   Starting a stopped agent for one line costs a whole session start.
3. **A new round is a new page?** Recommended: yes, with `newer set →` on the old one.
4. **At most 12 images and 40 MB per set?** Recommended: yes. Beyond that an agent should choose first.
5. **`web.control` is off in six of the eight projects** (on in `obor-kit` and `sony video converter`), `city-defender` among them. There a pick is saved, and you paste the line yourself.
   Recommended: turn it on, under Setup → Web, in projects where you pick from the phone. A special permission for picks
   alone would be a second rule for who may type to an agent.
6. **HTML mock-ups as a set next?** Recommended: after you have used image sets for a while. Markdown sets: no.
