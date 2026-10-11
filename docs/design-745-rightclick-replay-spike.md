---
mission_id: m-5acdfaac
---

# Spike: can a swallowed right-click be replayed into real content safely?

## Trigger, evidence and mechanism

Companion to Mission 744. The owner wants right-click gestures to eventually
reach the full pane and sidebar too, same as middle-click, so trackpad users
(no middle button) are not permanently second-class. Unlike middle-click,
right-click already means something real in this app: sidebar rows carry
`.contextMenu { rowMenu(p) }`, and roughly a dozen panes (Files, Diff, chat
messages, search results, fleet rows, ...) have their own `.contextMenu`
handlers (grepped: 14 files). Widening right-click gesture capture to cover
that content needs a click-vs-drag disambiguation that REPLAYS a plain click
(no drag) so the native menu still opens -- and whether that replay actually
reopens a SwiftUI `.contextMenu`, or disturbs a `List`'s own selection, is
UNVERIFIED. The existing strip-confined pad has never been tested against
real content because nothing else has ever shared its hit region.

This is explicitly a SPIKE, not a feature, per the project's own standing
directive ("Validate an experiment on a sample before the full run" --
CLAUDE.md): the design under test (capture-then-replay over real controls)
could be unsound, and finding that out in an afternoon is the point, not a
full build that discovers it the hard way. No production behavior changes
as a result of this Mission landing. A follow-up Mission (contingent on the
verdict here, not written yet) does the real build.

## What "safe" means, precisely

Three independent things must each survive a middle-click's... no, a
RIGHT-click's full capture-then-release cycle landing on real content,
checked with actual synthesized `NSEvent`s against REAL views (not
assertions about what AppKit "should" do):

1. A plain right-click (down, up, no meaningful drag) on a pane row that owns
   a SwiftUI `.contextMenu` still opens that menu.
2. The same, on a sidebar row (`.contextMenu { rowMenu(p) }` over a real
   `List(selection:)`), AND the `List`'s own left-click-to-select behavior is
   unaffected by a right-click-capturing monitor being active nearby.
3. A right-click-DRAG (an actual gesture) on the SAME row does NOT also open
   that row's context menu -- the two must stay mutually exclusive from the
   user's point of view.

## Validation criteria (per the standing experiment directive)

| ID | Required | Failure that voids the spike |
| --- | --- | --- |
| V1 | Criteria (this table) are written BEFORE any fixture runs, into this document, including what a failing result looks like. | Writing criteria after seeing results. |
| V2 | The test fixture mounts REAL production views -- an actual `.contextMenu`-bearing pane row (reuse an existing one, e.g. a Files row or a sidebar `projectRow`) in a real `NSWindow`/`NSHostingView`, off-screen at `(-10000, -10000)` per this repo's own test convention -- not a hand-rolled stand-in menu. | A synthetic/simplified menu fixture that could pass or fail independent of the real `.contextMenu` machinery. |
| V3 | At least one DISCRIMINATING control per claim: a case where replay is EXPECTED to fail (e.g. replaying into a destroyed/unmounted view) must actually report failure, not a false pass: and a known-good case (today's existing right-click-in-strip replay, which already works) must still pass under the SAME harness, proving the harness itself can tell success from failure. | A harness that reports "pass" regardless of whether the underlying mechanism works -- a check never seen red is not known to work. |
| V4 | The menu-open assertion reads real NSMenu/tracking state (e.g. the row's `.contextMenu` closure was actually invoked, or the resulting `NSMenu` is genuinely presented), not a proxy like "no crash occurred." | Treating "nothing crashed" as "the menu opened." |
| V5 | A verdict is recorded per claim (1/2/3 above): PASS, FAIL, or genuinely INCONCLUSIVE (and why), with the actual evidence (log excerpt, assertion diff) -- not "seems to work." | A verdict with no attached evidence; smoothing an inconclusive result into a claimed pass. |
| V6 | Spend is near-zero: no cloud quota, no app install/restart, no live keypress claimed verified (the agent cannot drive the real window). Source-only, normal hooks, lands as a small commit with this document's Results section filled in -- a spike result is a durable artifact, not a throwaway finding lost in a chat transcript. | Claiming physical-keyboard/mouse verification that didn't happen. |

## What happens next, depending on the verdict

- **All three PASS:** a follow-up Mission (not written here) extends Mission
  744's coverage model to right-click too, reusing the SAME `PaneMarker`
  infrastructure, gated on this evidence.
- **Any FAIL or INCONCLUSIVE:** do not retry the same approach hoping for a
  different result. Report exactly which claim failed and why (the specific
  AppKit/SwiftUI mechanism that didn't cooperate), so the next attempt -- if
  any -- starts from a diagnosed cause, not another guess. Middle-click
  (Mission 744) remains the sole full-pane/sidebar gesture path for
  trackpad users until this is resolved; that is an honest, named limit, not
  a silently dropped promise.

## Results

(Fill in: verdict per claim, evidence, and the recommended next step.)
