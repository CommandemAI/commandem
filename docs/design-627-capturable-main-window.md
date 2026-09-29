---
mission_id: m-b4c57825
status: draft
---

# Mission 627 — Reliable visual diagnostics

## Trigger and evidence

The owner reported major visual artifacts and captured the Commandem window at
20:55 on 2026-09-28. The PNG was 1740×1352 but had mean alpha `0.00076563`:
only the separately composited profile pencil survived. Core Graphics reported
the live Commandem window at the same bounds with
`kCGWindowSharingState = 0`, so the screenshot was transparent by contract and
could not show the artifact the owner was reporting. Older Commandem window
captures had normal opaque content.

## Mechanism and change

SwiftUI owns and restores Commandem's `NSWindow`. Commandem does not set a
nonshareable mode, but the live WindowServer surface nevertheless reported
state `0`. A focused AppKit probe disproved the first proposed repair: after a
window enters `.none`, assigning `.readOnly` does not restore it on the current
OS. Apple also documents `.none` as a legacy constant that should not be used
to hide captured content. A sharing-property assignment would therefore be a
false fix.

The first app-owned `cacheDisplay` capture at
`commandem://diagnostics/capture-window` produced a second false signal: the
API omitted Core Animation-hosted SwiftUI surfaces, leaving 21% opaque sample
coverage and large black/white blocks even though a native window screenshot
one minute earlier showed the assembled app normally. The mechanism is the
documented limitation of this repository's view-only capture floor, not a live
rendering failure.

Keep the private route, but accept a view-only image only when its sampled
content is at least 80% opaque. A sparse render now fails visibly and directs
the operator to macOS Window Capture; it is never written as evidence. A valid
PNG remains overwrite-only and mode `0600`. This preserves a permission-free
diagnostic for simple AppKit windows without calling partial SwiftUI output a
faithful screenshot.

## Verification and boundary

- Proven: the field PNG was nearly all transparent and its matching live
  window reported sharing state zero.
- Proven negative result: the supported AppKit setter did not restore
  `.readOnly` after `.none`; that implementation was discarded.
- Proven negative result: the assembled-window self-capture was only 21%
  opaque and visibly omitted composited surfaces. A native window capture at
  00:07:53 was 86.7% opaque including its transparent shadow and showed no
  matching blocks.
- Proven: the route writes a complete AppKit bitmap with mode `0600`, rejects
  an incomplete hierarchy before writing, and reports the measured coverage.
- Pending: reproduce any remaining live artifact independently of the rejected
  view-only image.

This prevents misleading diagnostic evidence; it does not restore the legacy
WindowServer sharing flag. The current native screenshot does not reproduce a
live pane artifact. The high cumulative host-constraint invalidation count is
a separate performance lead and is not convicted by either false capture.
