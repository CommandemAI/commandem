# Commandem app icon brief

Commandem needs a macOS app icon that is a sibling of Pathem's, not a twin:
same family geometry and material language, its own plate hue and glyph story.
Pathem's icon (the sunset waypoint-pin P) is the reference implementation of
everything below.

Commandem is mission control for running coding agents across many repos: one
surface that shows what needs you, dispatches the right agent per project, and
runs them unattended. The icon should read as the calm command center over a
fleet.

## The -em family system (Pathem / Commandem share this)

- The apps are a suite: Path-em, Command-em. Marks are letter-marks: each
  app's initial as the bold primary glyph, with a domain story built into it.
  Pathem's mark is a P with a map-pin waypoint punched through its counter.
  Commandem's mark is the letter C.
- C is nearly an orbit already: draw it as one, agent dots riding the stroke,
  the gap of the C being where the fleet dispatches out (the same "path goes
  on" energy as Pathem's dissolve trail, without copying it). Put the north
  star or the command hub in the C's counter, echoing Pathem's punched-through
  pin but earned from Commandem's world (the project began life as Polaris;
  the north star heritage is fair game).
- Wordmark rule, everywhere the name is set: split at the suffix, "Command"
  in the primary text color and "em" in the accent color. Pathem does exactly
  this (Path + em) in its site nav and footer.
- Suffix discipline in copy: the name is Commandem, never CommandEm or
  Command-Em.

## Family rules (copy these exactly)

Copy Pathem's pipeline files as the starting point:
`/Users/scarcrux/Code/scarcrux-pathem/Packaging/makeicon.swift` (a standalone
Swift AppKit script that draws into an NSBitmapImageRep and writes a 1024 PNG;
it also shows the colorway-variant pattern) and
`/Users/scarcrux/Code/scarcrux-pathem/Packaging/buildicon.sh` (renders,
sips-downscales to an iconset, iconutil to .icns). Keep the icon fully
code-generated, no external assets.

Geometry, non-negotiable:

- 1024x1024 PNG with transparency; rounded-rect plate centered at 824x824
  (100 px margin per side), corner radius 185, NSBezierPath roundedRect.
- Drop shadow under the plate: black at 30 percent, 10 px blur, offset 10
  down.
- Plate material: vertical 4-stop gradient, darkest at top, lightest at the
  bottom edge; a dark vignette rising from the bottom; a soft white gloss
  toward the plate top; rim light (white ~28 percent) on the top rim and a
  dark rim (~20 percent) on the bottom rim, both 5 px strokes clipped to
  their half.
- A faint domain texture on the plate at 7 to 11 percent white. Pathem uses
  topographic contour rings and surveyor crosses (cartography). Commandem
  should use a star chart instead: faint constellation lines between small
  star points, maybe an orbit arc. Same volume level; it must disappear at
  64 px.

Piece coloring (the family signature):

- One bold primary glyph plus 3 to 5 supporting pieces, each piece its own
  color, and one "inner" element that flips to the plate hue so figure and
  ground trade places somewhere.
- Pathem for reference: sunset gold-to-orange P, gradient handoff dashes
  under the stem, route dots fading to white as they enter from the plate
  edge, deep azure pin marker inside the punched-through counter.
- Use one clever negative-space move. Pathem punches a map pin through the
  P's counter; earn yours from Commandem's world.

Palette:

- Do NOT use Pathem's azure plate (#07458F / #0B63C9 / #2F86E8 / #66B1FC).
  Pick your own ground. Suggested: deep indigo-violet night ops (star chart
  territory, the #1A1040 to #4A3B9C family), tuned so it sits next to
  Pathem's azure in a Dock without clashing.
- Keep the family thread: the warm gold/ember accent family (#FFE9A8,
  #FFC554, #FF9A62) appears somewhere meaningful. On Pathem it is the letter
  itself; on Commandem it might be the north star or the agent dots.

## Glyph directions to explore (make 3 or more candidates, one of them wild)

1. C as orbit (the family pick): the C drawn as an orbital stroke with agent
   dots riding it, one dot flaring as the north star, the C's opening as the
   dispatch gap; hub or star in the counter.
2. Hub and fleet: a bright command node with smaller agent nodes fanned
   around it, link lines like a constellation.
3. North star dissolve: a four-point star whose lower ray dissolves into a
   dispatch trail of dots (echoes Pathem's dissolve without copying it).

Avoid: Apple's command symbol (a judge panel scored a knot-based candidate
down for exactly this; it reads as "keyboard shortcut app" and it is Apple's
mark), terminal-window frames, tiny text, and miniature UI screenshots (they
all collapse at Dock size).

## Quality gates (judge before picking)

Render every candidate at 128, 64, and 32 px and actually view the small
renders. Judge on three lenses: does it look like it shipped with macOS, does
the silhouette survive 32 px in the Dock, and does it say Commandem rather
than a generic utility. Detail that collapses at 32 px gets cut, not shrunk.
No em dashes in any copy.
