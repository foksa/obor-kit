# The obor app icon: three directions

Design (private): https://claude.ai/artifact/7M64mUh7eM9U859XGhMP3e

It shows all three at 16, 32, 64, 128 and 512 px on light and on dark, in a mock Login Items row, and in the looks
macOS makes from them (clear, tinted). Files: `docs/ui/app-icon/a.svg`, `b.svg`, `c.svg`. The owner picks one.

**Recommendation: A, the fence.** It is the only one that is as clear at 16 px as at 512, it says what the word *obor*
means without a letter or a mascot, and it uses obor web's own colours. C has the most character; pick it if you want
obor to have a face, and accept that at 16 px it is a pale shape with two eyes.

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

## What Apple asks for, and what was followed

From the Human Interface Guidelines, [App icons](https://developer.apple.com/design/human-interface-guidelines/app-icons)
(change log: 28 October 2026):

| Guidance | Here |
|---|---|
| One idea, few shapes, a plain or gradient background | one idea each, in a handful of flat shapes on a two-stop gradient |
| Filled shapes; no very thin lines or sharp corners | the thinnest part is 56 of 1024 units (B's gate rails) |
| No baked shadows, highlights or blurs; the system adds them | none |
| Text only when essential | none; B's o is a drawing |
| Main content centred, away from the corners | yes; only the rails of A and C run to the edge |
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

## Open questions for the owner

1. A, B or C?
2. obor web's mark is a small coral diamond (the browser tab and the sidebar). Should it become the picked icon, so obor
   has one mark? That would be its own small task.
