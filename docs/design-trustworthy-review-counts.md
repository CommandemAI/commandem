---
mission_id: m-ac920c5c
---

# Distinct project, review and notification counts

The owner reported inconsistent counts across the desktop. Go already emits
`review_total` on status snapshots: its review queue excludes pull-request
lookup. Swift ignored that additive field. Its attention number counted projects,
while its notification badge counted a broader, locally filtered union. Those
quantities are deliberately different and must retain different labels.

A current-code fixture delivered a real snapshot through the existing stream
handler. Both projects decoded, one belonged to the attention bucket, and the
healthy control passed. The independent assertion that the supplied review
count of seven reached model state failed because no such projection existed.
Only the handler's access level was changed for test delivery; its original
body stayed byte-identical. A prior cold compile exhausted its bound before
tests and is retained as invalid, separate from the delivered semantic failure.

The desktop now decodes an optional nonnegative review count. Missing,
malformed, negative or out-of-range fields become unavailable, not zero, while
healthy projects remain usable. Explicit zero stays meaningful. Assignment is
guarded so an unchanged snapshot does not publish or restamp the window. The
count does not participate in local notification aggregation or preferences.

Home displays a separate Review queue row, explicitly excluding pull requests.
Its Open inbox action uses the existing full inbox, which additionally checks
pull requests and can have a different total. Unavailable is an em dash with
accessible unavailable text. The existing attention metric says Projects
needing attention; its four-card grid adapts to narrow widths without adding a
fifth crowded metric. Palette and metric semantics remain unchanged.

Synthetic fixtures pass snapshots through the production stream decoder and
approval items through their production decoder and notification reducer,
producing seven review items, one attention
project and three notifications. The visual fixture combines the actual Home
view with the existing notification badge; it is explicitly a synthetic
composition, not a capture of a full running application window. Normal/narrow
and unavailable/zero evidence must be graded separately. At that initial record, matching tests, screenshots and integration were
still pending. Subsequent bounded qualification is recorded below; installed-
app behavior remains outside it. This unit changes no Go aggregation, wire contract,
notification policy, polling cadence or provider behavior.


## Responsive inlet mechanism and retained negatives

The original count semantic baseline lost supplied review7 while healthy
projects decoded. Matching count checks and the later expanded count methods
passed; those observations do not complete the full interface Mission.
A normal760 fixture was readable, but narrow390 clipped. Old/current paired
layout and style-aware omission controls found that whole-page width problem
was inherited, and removing the inlet was sufficient for fit in that fixture,
not proof that it is universally the sole cause.

The first responsive treatment (V1) retained narrow fit but changed normal760
to a compact menu, violating the retained five-segment criterion: thirteen
methods passed and two failed. Its compact provider was not observable as an
NSPopUpButton; that absence did not establish selection loss. A typed-array
provider diagnostic trapped and remains INVALID. The bounded raw-array retry
observed native segment ideal690 versus Overview available679, supporting
ideal-fit exclusion, without qualifying the compact provider's unknown state.
V2 uses a measured-minimum one-child Layout and the existing DeferredMenu,
with the SAME selection binding, rather than a hard-coded width breakpoint.

The owner-pause V2 attempt ended from externally requested SIGTERM before any
actual test identity or image. Its old wrapper's signals[] did not observe
that external stop. It remains INTERRUPTED/NO VERDICT and is not repurposed as
an acceptance or product-failure result.

## Bounded resumed sample and four original images

Study: `/private/var/tmp/cm-m801-v2-resume-20261018/`.
`v2-sample-owner-handoff-r1/RESULT.json` records natural Swift0 in318.088s,
exact fifteen frozen methods each started and ended once PASS, all ten source
pins and source/head guards exact, direct wait and original group absent,
no owned signal or timeout. The sample includes the matrix-named method, but
its matrix environment was absent: it performed no expansion/assertions in
that phase. This is fifteen passing method identities, not fifteen equal
units of assertion coverage. The actual matrix runs separately below.

Root and an independent reviewer viewed the ORIGINAL sample PNGs:
`sample-images/known-normal.png` at760x760 and
`sample-images/unknown-narrow.png` at390x760. Normal retains readable five
mode segments, Review7, Projects needing attention1 and Notifications3.
Narrow retains the Action menu, scope, Workers/stepper and draft within the
horizontal viewport; unavailable review count is an em dash rather than zero.
Mounted760→390→760 binding continuity and wrong-mode/dropped-draft opposite
controls passed. `ROOT_SAMPLE_GRADE.json` and
`INDEPENDENT_SAMPLE_VISUAL_REVIEW.json/md` grade this bounded sample, unlocking
only the specifically named two-image matrix.

`v2-matrix-owner-handoff-r1/RESULT.json` records Swift0 in18.326s and exactly
`testOwnerEyeSnapshotMatrix` once PASS. Root and independent reviewer viewed
both ORIGINAL matrix PNGs: `matrix-images/zero-normal.png` shows literal
review0 alongside attention1/notifications3 and normal five segments;
`matrix-images/known-narrow.png` shows review7 and the narrow controls without
horizontal clipping. Together the four original PNGs distinguish unknown
from actual zero. `ROOT_MATRIX_GRADE.json` and
`INDEPENDENT_MATRIX_VISUAL_REVIEW.json/md` hold their source/artifact evidence.
This is fifteen sample identities plus one repeated matrix method invocation,
not sixteen distinct methods or a full native suite.

All captures are owned synthetic cacheDisplay compositions with nil CLI, not
the installed/live full application. The narrow760-high viewport leaves lower
inlet content/footer below its bottom; complete-page/footer and all-copy
readability are unqualified. PR exclusion is visible, but the narrow full-
inbox difference clause is ellipsized; the full difference exists in help
source, not a performed hover. No native Stepper edit, user SceneStorage
lifetime, global AX/HID, OS/provider behavior or all-descendant conclusion
follows. Old V1 failures, provider/typed-array INVALID attempts and interrupted
V2 evidence remain retained.

## Pending current-main union and integration

The protected author branch is older than accepted tooltip and notification
changes. Its only owned CommandemWindow delta is the onReviewQueue callback
opening the existing inbox; root must preserve main's sidebarProjectTooltip
hunks, both sidebar tooltip files and NotificationAuthorizationState changes.
Do not whole-land old branch ancestry or copy its Window wholesale.

The proposed source projection into the clean current-main experience bench
keeps frozen code/tests, applies that callback alone to accepted main Window,
and uses this qualification update as the one intentional causal-doc change.
No source projection, normal source commit, current-main focused/full native
gate, integration or installed-app verification is claimed by this draft.
Root must perform actual current-source union and full unfiltered baseline/
new-identity qualification before marking the bounded delivery complete.
M801 `m-ac920c5c` / `t-3c348eb0` remains pending at this draft. No other backlog
item is closed, and no count is folded into notification aggregation.

Normal commit must retain its real build/test hooks with the separately
qualified explicit jobs2 prerequisite; no dry-run/skip can substitute. This
unit has no Go aggregation, wire schema, notification policy, polling,
provider/spend, push or restart scope.
