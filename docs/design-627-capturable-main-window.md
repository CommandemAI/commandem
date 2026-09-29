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

Add an app-owned `cacheDisplay` capture at
`commandem://diagnostics/capture-window`. It writes one overwrite-only,
mode-0600 PNG under the private support directory. This route records the
actual view hierarchy without Screen Recording permission and without relying
on the WindowServer sharing state. Relaunch still recreates a damaged surface;
the diagnostic path makes any recurrence observable instead of presenting an
empty screenshot as evidence.

## Verification and boundary

- Proven: the field PNG was nearly all transparent and its matching live
  window reported sharing state zero.
- Proven negative result: the supported AppKit setter did not restore
  `.readOnly` after `.none`; that implementation was discarded.
- Proven: the self-capture route wrote a content-bearing private PNG in a real
  AppKit-window test and the file mode was `0600`.
- Pending: installed-app relaunch and a live self-capture of the real assembled
  window.

This restores diagnostic evidence, not the WindowServer sharing flag. It does
not yet prove the source of the visual artifacts the owner saw; diagnosis
continues once a capture contains the actual rendered panes. The high
cumulative host-constraint invalidation count is a separate lead and is not
convicted by the transparent PNG.
