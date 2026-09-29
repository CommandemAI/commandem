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

Keep the private route and make its first capture source the WindowServer's
composed window image, the same source already proven by the opt-in live
snapshot harness to include layer-hosted panes. The route invokes that source
only after an explicit capture request. When Screen Recording permission or a
shareable surface is unavailable, it falls back to `cacheDisplay`; the
view-only result is accepted only when sampled content is at least 80% opaque.
A sparse result fails visibly and is never written as evidence.

The success message now names `native window` or `view-only window` and gives
the measured opaque coverage. The PNG remains overwrite-only and mode `0600`.
This makes the diagnostic self-describing while retaining a permission-free
path for simple AppKit windows.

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
- Proven: a scripted regression gave the route a fully opaque composed image
  while its view-only fallback was empty. The route selected the composed
  pixels, wrote a 160×100 PNG at mode `0600`, reported 100% coverage, and the
  retained artifact was visually inspected as the expected solid-purple
  image. The focused `CommandemAppTests` suite passed all 30 tests; the full
  Swift suite passed 1,847 tests with 32 intentional skips, and the complete
  Go suite, `go vet`, and production CLI build also passed.
- Pending: reproduce any remaining live artifact independently of the rejected
  view-only image.

This provides a faithful in-app capture when the WindowServer returns a
complete image; it does not restore the legacy sharing flag or bypass macOS
Screen Recording controls. The current native screenshot does not reproduce a
live pane artifact. The high cumulative host-constraint invalidation count is
a separate performance lead and is not convicted by either false capture.
