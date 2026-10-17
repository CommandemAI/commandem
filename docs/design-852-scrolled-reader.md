---
mission_id: m-9a41596e
---

# Mission 852: preserve a scrolled transcript reader

Task `t-ad9b1291` recovers the owner-reported movement while reading above
latest. Archived `decd820a6` supplied an earlier implementation and test ideas;
it was not cherry-picked. Current source also has presentation identity,
generation-checked follow, explicit navigation and pending-option protections.
Qualification starts independently from landed `3ea07927`.

## Criteria before treatment

Use the actual `NSHostingView<AppKitTranscriptView>`, native scroll/text views,
stable message UUIDs and collision-proof body markers. Private preferences
explicitly select the follow policy; each method restores it and clears option
checks. There is no provider, network, installed-app or owner's-pane input.

The append fixture has 220 messages and a 60-message budget. An actual hidden
history margin must remain despite initial automatic paging; otherwise it
cannot expose trailing-window eviction. Move the real clip view outside the
paging and bottom thresholds, record a visible marker's viewport offset and
the exact oldest painted marker, then append three messages. Retain that floor
and the visible offset within three points.

Independently click the rendered fold link of a long message above the reader
through the text-view delegate. The later marker's document coordinate must
move by more than 100 points, proving expansion was delivered, while its
viewport offset stays within three points. Compile, layout or missing-treatment
failures cannot count as functional RED.

Mounted controls cover at-bottom following, Always from above, Never activity
suppression, first-paint latest, pending options, explicit Latest and find,
real paging, shortened/replaced history and native-view reuse across project,
provider, selected conversation, reload and tab identities. Find's target must
start outside the viewport. A matched omitted-find activity arm must leave it
offscreen at latest; the requested arm must navigate to its actual heading
range and make the body marker visible away from latest. This makes a missing
find action fail the requested arm's assertions.

The focused sample must discriminate current-source failures and healthy
opposites before production changes. Exactly the same assertions then run on
the minimal candidate, with no unexpected failures or skips. The complete
native gate follows coordinator review of that sample.

## Current-source evidence and mechanism

The qualified baseline executed ten methods: two failed with three expected
assertions, eight passed, and there were zero unexpected errors or skips.

On append, oldest painted message 120 disappeared. Marker 163 moved from
48.2 points below the viewport top to -290.8 points while clip origin stayed
4,888.8: 339 points of reader drift. `document(_:)` recomputed the live
`suffix(windowCount)`, evicting three already-painted rows above the reader.

The real fold click moved marker 2's document coordinate from 1,484 to 4,716,
proving the above-viewport height change occurred. Clip origin stayed 1,421,
so its viewport offset moved from 63 to 3,295: 3,232 points of drift. Both
content and disclosure rebuilds held a raw origin instead of a message anchor.

Two earlier runs remain separate evidence. The first assumed a body marker
started the find target's heading range and incorrectly expected a 40-point
offset; the observed 72-point offset was correct existing navigation. The next
run corrected visibility but lacked an explicit outside-viewport condition and
omitted-action control. The final unchanged-source baseline includes both:
omitting find leaves marker 195 at offset -2,650 and latest origin 10,864;
requesting it uses measured heading 8,182 and origin 8,142, with the marker
visible at offset 72. Neither earlier instrument grade replaces that control.

## Change and measured effect

The coordinator remembers the exact oldest painted message UUID when the
reader leaves latest. Document assembly retains that floor while allowing
older paging to widen it. Returning to latest releases it; explicit
presentation changes clear it before painting the new ordinary tail. UUID
lookup avoids stale array indices when history shrinks or is replaced.

Before replacing ranges or text storage, content and disclosure rebuilds
capture the existing `ReadingAnchor`. They restore the same message against
fresh TextKit geometry afterward. If the anchor was removed, the existing
bounded raw-origin fallback remains; there is no continuity claim for a missing
anchor. First-paint, follow generation/policy, pending-option and find
precedence retain their existing conditions.

The identical ten methods pass with zero failures, unexpected errors or skips.
Append retains message 120 and marker 163's 48.2-point offset exactly. The
same fold expansion still moves document geometry by 3,232 points; clip origin
now advances to 4,653, preserving the 63-point reader offset exactly.

All fourteen healthy-control geometry receipts match the qualified baseline.
Five explicit presentation changes reuse the same native view, hide the old
floor and open latest even under Never with pending options. Actual paging
widens the floor from 120 to 80 while retaining a four-point marker offset.
Always, Never, bottom following, pending-option hold, Latest, find and
replacement controls retain their distinct outcomes.

The private sample grade pins source, frozen tests, natural terminals and
per-case geometry. This is scripted native UI verification of the reproduced
mechanisms. It does not certify an installed app or every historical trim,
layout or navigation combination.

## Complete gate and adopted-main qualification

The coherent source commit passed its applicable normal hooks, including the
focused Swift gate, without bypass. The required complete Swift package run
then executed the committed candidate directly with two jobs, existing offline
dependencies, child Xcode 27.1 and fresh private preferences/support. It used no
filters or exclusions and terminated naturally in 610.8 seconds within its
900-second driver budget: 3,589 methods, 3,542 passed, 47 skipped, zero failures
and zero unexpected errors.

Mechanical method comparison preserves all 3,579 prior method identities and
adds exactly the ten mounted reader methods. All prior 3,532 passing results
remain passing, the same 47 skip names remain skipped, and the ten new methods
pass. All 4,848 tracked source-file hashes stayed fixed throughout the run.
The private snapshot renderer produced advancing output and exited naturally;
all observed owned process identities were closed afterward. The earlier find
instrument corrections remain separately graded rather than silently replaced.

After that terminal, normal whole-main rebase onto `f26965c3` preserved the
source commit separately. All 1,125 tracked `menubar/` files retain exact
membership and bytes against the complete run, including every source, test,
resource, package manifest and runner. That equality supports explicit reuse
of the accepted native result without another full suite. Main's Mission 756
and 768 records, plus its existing Mission 852 history and task states, were
preserved. Adopted Go bridge/helper changes have their own coordinator gates;
this native run does not certify those changes. Coordinator land and installed
product behavior remain separate from this source qualification.
