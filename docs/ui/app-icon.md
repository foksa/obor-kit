# The obor app icon

Design (private): https://claude.ai/artifact/7M64mUh7eM9U859XGhMP3e

It shows A, B, C, D and D2 at 16, 32, 64, 128 and 512 px on light and on dark, in a mock Login Items row, and in the
looks macOS makes from them (clear, tinted). Files: `docs/ui/app-icon/a.svg`, `b.svg`, `c.svg`, `d.svg`, `d2.svg`.
The owner asked for D after seeing A, B and C; the choice left is D or D2.

**Recommendation: D, with the rail across the whole tile** (its section is below). It keeps the o as the name's first
letter, says "pen" with the fence, and uses obor web's own colours. Of the first three the recommendation was A, the
fence: it is still the clearest at 16 px.

## The directions

**A, the fence.** Three cream pickets held by one coral rail that runs off both sides of a slate tile. The pickets are
the lanes and the rail is the merge that holds them together; without that reading it is still simply a pen. Slate is
obor web's dark surface made lighter, because a tile as dark as the page itself vanishes in a dark Settings list; the
rail is obor web's accent (`#f0895a`). The edges sit on multiples of 64, so they are whole pixels at 16 px. Clear and
tinted: pickets, rail and ground stay three separate tones in all of them. Weak point: a fence is a plain idea, less
personal than C.

**B, the o.** A round pen seen from above, which is also the letter o, with a dark two-rail gate across its opening, on
a coral tile. It is drawn as paths, no font. It is the loudest tile in a list and the closest to a logo. At 32 px the
gate still reads; at 16 px it is a ring with a dark block at the bottom. Clear and tinted: the ring stays bright and the
gate goes quiet, so the o survives. (The ring is cream for that reason: a dark ring disappeared when recoloured.) Weak
points: the gate needs 32 px or more to be understood, and a coral tile with a pale mark can be taken for Claude's icon
in a notification, beside which obor will often appear.

**C, the sheep.** One of the flock with its chin over the coral rail of its pen, on a blue tile (foksa.dev's blue,
`#7fb3c8`, made deeper). The sheep is the agent, the rail is obor. It is the friendliest and the easiest to remember
from 32 px up. Clear and tinted: wool, eyes and rail stay; the dark face drops back. Weak points: at 16 px the face is a
few pixels, and blue is not a colour obor web uses for itself.

## D, the owner's combination

"O like on second icon, but behind small fence like on first icon. Dark bg like on first icon": B's cream ring stands
behind a small version of A's fence, on A's slate tile, with the same margins and corner. Four small pickets, none in
the middle, so the ring's lower edge shows between them and it stays an o; its hole is never covered. Ring and pickets
are the same cream, so the ring is cut back 32 units around each picket and the slate shows between them.

- **D (`d.svg`)**: the rail runs off both sides of the tile, as in A.
- **D2 (`d2.svg`)**: a short fence a little wider than the ring, standing free on the slate.

**Recommendation: D.** Its rail is the longest coral line the tile can hold, which is what still shows at 16 px, and
the outer pickets stand clear of the ring, so fence and o separate better at 32 px. It also reads as the o being inside
a pen, where D2's short fence reads as an object placed in front of it. D2 is calmer at 128 px and up.

At 32 px both read as an o behind a fence. At 16 px both are an o with a coral bar in front; the pickets are no more
than light specks there, so A is still the clearest of all at that size. In the clear and tinted looks the ring, the
pickets and the rail stay apart in both. The grey-tile rule below (no 16 and 32 px images in the `.icns`) holds for
them too: they were rendered that way.

The slate around the pickets is painted in the tile's gradient. That is right for an `.icns`; a layered `.icon` file,
where the system recolours the ground, would need those gaps cut out of the ring instead.

## What Apple asks for, and what was followed

From the Human Interface Guidelines, [App icons](https://developer.apple.com/design/human-interface-guidelines/app-icons)
(change log: 28 October 2026):

| Guidance | Here |
|---|---|
| One idea, few shapes, a plain or gradient background | one idea each, in a handful of flat shapes on a two-stop gradient |
| Filled shapes; no very thin lines or sharp corners | the thinnest part is 56 of 1024 units (B's gate rails) |
| No baked shadows, highlights or blurs; the system adds them | none |
| Text only when essential | none; B's o is a drawing |
| Main content centred, away from the corners | yes; only the rails of A, C and D run to the edge |
| The same features in every appearance | one drawing for all of them |
| A 1024 x 1024 layout; the system masks a square to the rounded shape | see below |

**Shape and margins.** Apple's 1024 square is for layered Icon Composer files. An `.icns` carries its own shape, so
the SVGs have the tile drawn in: 824 x 824 with 100 units clear on every side, and the continuous corner Apple's
renderer uses. That page does not give these numbers. The margin is measured from the `.icns` files of Calculator,
Notes, Calendar and Reminders, the corner (radius 213.6 on the 824 tile) from an icon exported by Icon Composer's
`ictool`, which gives the same outline for design generations 26 and 27.

## For the task that makes the .icns

Measured on this Mac (macOS 27.2.1) with scratch apps that hold only an `.icns`, asking the system for each icon
(`NSWorkspace`). Not checked: macOS 26, and System Settings itself.

- **Leave the 16 and 32 px images out of the `.icns`.** With them in, macOS shrinks those two sizes onto a grey tile;
  without them it scales the larger images down and shows the icon correctly at every size. Use 128, 256, 512 and 1024
  (`icon_128x128.png`, `icon_256x256.png`, `icon_512x512.png`, `icon_512x512@2x.png`).
- A shape that does not fill the tile (a bare circle was tried) gets the grey tile at every size.
- macOS adds its own edge highlight and shadow to the tile, and makes the clear and tinted looks itself. With the Dark
  look the `.icns` keeps its colours.
- No `.icon` file or Xcode project is needed. If one is wanted later, use the 1024 square as the ground and scale the
  other groups up by 1024/824; in the Dark look Apple's renderer then recolours A's pickets to dark slate, so set that
  look by hand.
- `macos/obor.app/Contents/Info.plist` has no `CFBundleIconFile` yet. Adding the icon changes the bundle, so it has to
  be signed again (`sh scripts/sign app`, the owner).

## In obor web

The browser tab and the sidebar show D from `web/src/icon.svg`: cropped to the tile (no margin) and drawn for
16-24 px, where D's four pickets blur into the ring. Its rail is 3 of 16 px and it has two pickets, with their edges on
whole pixels at 16 px; the colours, the tile and the o behind the fence are D's.

## Open questions for the owner

1. D or D2?
