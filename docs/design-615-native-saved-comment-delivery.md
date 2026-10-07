---
mission_ids:
  - m-bf5eb082
---

# Deliver an existing Comment to a saved Markdown destination

Status: bounded runtime verification passed. Final exact captures, mandatory
normal gates, and integration remain pending.
No installation or broad Mission completion is claimed.

## Trigger and evidence

Saved destination setup, authoritative native Comment preview, and explicit
saved delivery are available in the Go CLI. The desktop Comments document has
Edit and Delete links, but no way to review an existing Comment against those
saved destinations. Its separate new-comment folder flow reconstructs a legacy
Source and generates a new binding ID. That is not a consumer of the accepted
saved-binding/native-source APIs. This missing entry point is source evidence;
the unchanged document controls must discriminate it before integration.

## Mechanism and bounded change

An existing top-level non-tombstone Comment gains a separate review link.
The link captures its exact target, stored ID, and revision, not its displayed
body or reconstructed provenance. A new sheet reads the existing local catalog,
selects an unambiguous saved local Markdown binding for that exact project,
and calls `--preview-native-local-markdown-comment-delivery` with its stored
contract proof and native selector. It does not create or replace a binding.
Catalog reads use the existing CLI surface and are not a promise that its
compatibility loader never migrates or recovers local state.

The returned native capture and delivery plan are reviewed together. A bounded
strict reader refuses duplicate members, invalid Unicode, unsupported envelopes,
and inconsistent selector/binding/privacy evidence. Source metadata, including
Int64 attachment sizes, is preserved; it is never reduced to the desktop thread
summary. IDs are compared as UTF-8 bytes. The original extracted plan bytes are
retained and sent to apply with the outer delivery digest, not a capture,
inspection, or content-review digest. Digests correlate observed values; they
are not signatures or authorization credentials.

Only an explicit approval starts apply. The backend owns mapping, privacy,
current-binding validation, durable delivery, and idempotent replay. Apply sends
the reviewed snapshot and does not recheck native currentness. Preview again to
send later edits. Sheet selection, settings changes, closure, and late responses
retire opaque review generations. Failed or unconfirmed apply preserves the
exact reviewed plan for idempotent retry and discloses uncertainty, not rollback.
The sheet does not clear the local composer draft or mutate native Comments.

The current local composer and its legacy folder flow remain unchanged. Replies,
tombstones, unsupported origins, missing configuration, privacy denials, stale
revisions, and malformed responses never become delivery permission. Rendering
the link is an invitation to inspect, not a claim of outbound eligibility.

## Criteria before implementation and execution

1. The unchanged actual document renderer lacks the saved-review link while
   healthy Edit/Delete controls pass. After integration the exact link captures
   the selected stored ID/revision/target; replies and tombstones have no link.
2. Strict real-contract fixtures preserve raw plan bytes, full Source metadata,
   Unicode identities, and adjacent Int64 values above float precision. Duplicate
   keys, malformed Unicode, oversized input, mismatched capture/plan/selector,
   binding or privacy evidence, and incomplete/mismatched results refuse. A
   complete matching receipt is the healthy opposite, not process exit alone.
3. Model controls record exact CLI verbs/stdin. Catalog, choice, preview, denied
   review, and cancel never apply. Only explicit approval sends the exact plan
   and outer digest. Late responses, selection A/B/A, changed privacy, duplicate
   binding identities, and repeat approval while busy cannot substitute a review.
   Execution failure preserves the plan and visible uncertainty for exact retry.
4. Actual hosted document/sheet controls invoke the native entry and buttons,
   not just methods. A compiled omission of the approval callback must fail the
   delivery assertion; restoring it must pass unchanged controls.
5. A private isolated current-source CLI fixture prepares real native state and
   saved configuration, previews and applies the extracted plan, and proves one
   managed Markdown Comment plus idempotent replay, with native state, binding
   configuration, unrelated bytes and provider tripwires unchanged. This is a
   local fixture, not a live provider or installed CLI test.
6. Retained selection, allowed/denied review, unconfirmed and confirmed captures
   exercise the actual sheet content. Inspect pixels and clipping/scroll limits.
   Run focused controls, independent reviews, then mandatory normal full native
   and snapshot hooks before immediate dry-run land. Count actual failures and
   skips. Runtime and integration parents are reported separately if they differ.

## Confidence boundary

Runtime evidence is graded below, not a completed integration gate.
This desktop local-Markdown consumer advances original Mission 615 Tasks 2 and
4 but does not close them. Other
providers, background mirroring, mobile/web parity, physical input certification,
general lifecycle/quit guarantees, current native apply-freshness, and installed
runtime refresh remain outside this unit. The separate mobile 608 and Claude 667
lanes and frozen 610 watcher work are excluded.

## Graded partial verification

The source base is `87ccb9271a0504205bc45408694d56ddd1b82414` in the registered
615 saved-delivery workbench. Retained private evidence is under
`/private/tmp/commandem-615-desktop-saved-delivery.cyorp3`. The criteria above
remain the preregistered acceptance criteria; results do not replace
them or authorize a broader test, installation, live provider, or Mission claim.

### Real CLI snapshot and replay fixture

The isolated current-source Go CLI fixture recorded three PASS results in
`native-cli-snapshot-proof.jsonl`. It used real native Comment state and saved
configuration, captured a preview, then deliberately edited the native Comment
before approving the captured plan. Apply delivered the approved snapshot,
not the later native edit. It produced one managed Markdown Comment, and an
idempotent replay did not produce a second write. The native state as edited
before apply, saved configuration, unrelated bytes, and provider tripwires were
preserved across delivery and replay.

This proves the sampled local CLI snapshot/replay path. It does not prove
native-currentness revalidation at apply, a live provider, installed runtime,
all policy cases, or desktop button invocation.

A separate public-command wire producer built the current local CLI and ran
eight commands once: isolated project registration, native Comment creation,
saved destination setup, catalog read, native preview, approval, and replay.
Every command exited naturally with status zero and no provider sentinel. Its
62 declared artifact hashes were checked. The preview retained its original
bytes and independently extracted plan token; approval produced one Markdown
Comment, and replay preserved its identities and destination inventory. Native
state, saved binding configuration, and an unrelated note were preserved.

This second fixture contains a basic Source, not full metadata or Int64
attachments. Its real response bytes are supplied only through an explicit
private test seam. The synthetic metadata assertions always run; malformed
supplied evidence refuses instead of silently falling back. The explicit
real-wire branch and its whole healthy test passed in the final 64-case run.
It checked the actual catalog/selector, exact plan bytes, approval and replay
receipts, plus mismatched-body and inner-versus-outer proof negatives.
The real Go full-metadata fixture and synthetic Swift metadata coverage
remain distinct results.

### Baselines and minimal fixes

Baseline 1 was INVALID because the launchctl invocation was wrong. Baseline 2
was INVALID with two compile errors and no executed cases. Neither can supply
a product verdict.

Baseline 3 compiled and executed 15 cases: 13 PASS and two intended FAIL. The
unchanged document renderer lacked the saved-delivery link while its healthy
controls passed. Separately, a review marked allowed with empty denials accepted
matching blocking decision/audit values; healthy allowed and genuine denied
opposites reached the intended mutation assertion. The fixes were the bounded
document link/selector route and the narrow reader guard refusing an allowed
review whose decision is block. The mutation test was retained unchanged.

The original raw baseline output and the warning-interleave parser negative
were retained. A separate qualified check accounted for the exact 15 case
identities. That qualification is not a rewrite of the raw run or permission to
hide the parser failure.

### Hosted controls and discovery probe

The focused run executed 62 cases: 53 PASS and nine failed hosted-instrument
cases. Its retained failure report records 35 assertions and nine unwraps.
NSButton discovery did not qualify the intended hosted actions, so these
failures do not establish product failures or satisfy the actual-action gate.

A subsequent single discovery probe recorded one PASS. Known NSButton controls
in both enabled states and unknown-identifier opposites discriminated the probe.
The actual TextView mounted; the observed host contained 20 views and one
accessibility host. All four requested actions remained unresolved. This is
limited discovery evidence, not proof that the real buttons or document link
invoke the delivery flow.

The next calibration delivered the public accessibility environment false and
true to the actual test root. True produced a `SwiftUI.AccessibilityNode`, but
the full-protocol cast rejected it. An initial attribution to an NSObject cast
was incorrect and was corrected after rereading the raw output. A legacy public
attribute adapter first failed compilation on an unavailable attribute, then
compiled but could not inspect the node's role. Those samples are insufficient;
neither establishes an app button defect.

Calibration 5 used safe typed optional lookup of the public AppKit Objective-C
methods, without a formal-protocol assumption, private calls, unsafe casts, or
global accessibility changes. Its one case passed in 0.299 seconds. False and
true environment delivery, one exact fixture identifier, button role, known
label, enabled/disabled opposite, and unknown-identifier control all reached.
Public press returned true and invoked the ordinary SwiftUI fixture once. The
unchanged delivery content exposed all four exact button identifiers and labels
with no delivery callbacks. The observed nodes report accessibility labels, not
NSButton visual titles. The corrected test-only locator retained callback,
disabled, and absence assertions and used those actual labels; visual button
titles are qualified separately by pixels.

The first combined correction failed compilation because nested hosts did not
inherit MainActor isolation. Only their two annotations changed. The next
64-case run had 63 PASS and one private fixture pre-read refusal: Foundation URL
normalization rewrote a canonical literal path. A separate actual Foundation
probe and POSIX realpath/lstat opposite discriminated that mechanism. Literal
path/type checks replaced the refuted textual-alias assumption without changing
wire hashes, budgets, permissions, test data, or product code.

The final focused run compiled in 5.91 seconds and executed exactly 64 cases:
64 PASS, zero FAIL, zero SKIP, in 2.528 seconds. It reached the explicit real-wire
marker, all hosted action/disabled/retry controls, and the actual thread document
delegate to attached-sheet route. The marker flushed after the suite summary;
one calibration PASS token interleaved with a diagnostic line. Exact case-token
identities and outcomes were checked without rewriting the raw logs or claiming
that buffered stream order proves callback chronology.

The compiled callback-omission control used a controlled temporary omission in
the isolated owned workbench, not a private full-checkout copy. Removing only
the approval's `apply()` call after its unchanged guard caused exactly one
ordinary failure at the unchanged sent assertion, with zero unexpected failures,
in 1.991 seconds after 19.85 seconds of compilation. Mount, review, label,
enabled-state, and prior counters remained healthy. Restoring the sheet
byte-exactly to its retained before-source made that same case PASS in 0.267
seconds after 18.38 seconds of compilation. No test assertion changed between
the omission and restoration samples.

### Captures and remaining gates

Canonical snapshot generation completed naturally and produced 271 PNGs. Root
and independent inspection covered five retained sheet states: selection,
allowed, denied, unconfirmed, and confirmed. Those inspected frames had clear
state presentation and no outer clipping. Lower review rows require scrolling;
their rendered accessibility and visibility have not been certified.

An inconsistency in synthetic proof labels was corrected only in the Snapshot
presentation row. Final exact captures of the corrected row and their inspection
are PENDING; the earlier captures do not certify that adjustment.

Final exact captures, mandatory normal full native and snapshot hooks, and
dry-run land remain pending. Source work is not yet integrated. No installed
app or CLI refresh, live provider
effect, broad Mission or Task closure, or integration completion is claimed.
