---
mission_id: m-bf5eb082
---

# Original delivery review from the recovery inbox

Trigger: the desktop inbox and selected retry preview retain exact original
proofs, but offer no way to open the existing individual delivery review.
Source evidence: `CollaborationRecoveryInboxSheet` mounts only the read-only
preview; `CollaborationRecoveryRetryPreviewContent` offers refresh and close.
The action exists only in `CollaborationRecoveryPanel` (Sync Activity).

Mechanism: a missing navigation seam, not a missing retry engine. Add one
bounded selector and “Review original delivery” to the captured preview,
reusing `CollaborationDeliveryRetryModel` and its explicit approval sheet.
No bulk apply or new Go retry path is introduced.

## Acceptance criteria written before implementation

1. Opening review only reads. One selected `review_available` entry retains its
   exact operation, binding, source revision and preview/review/payload proofs.
   Rebuild the individual plan, revalidate that one selection through the
   existing selected-preview engine, then rebuild the individual plan again.
   Both complete raw plans must agree, including `evidence_digest` (the Go
   engine's full operation/payload/binding proof), attempts and effective
   deadline. The plan must match the frozen selection. Any mismatch refuses
   review before an apply call.
2. The real model fixture must distinguish exact proof from wrong operation,
   binding, revision, preview/review proof, stale payload and changing rebuilt
   evidence. A known-good fixture opens the existing approval sheet; each
   known-bad fixture cannot open it or apply.
3. Closing preview, closing review or replacing a canceled selection invalidates
   in-flight callbacks. Single-flight suppresses duplicate reads/applies.
   A captured approval for an older generation cannot apply a newer plan.
   Mount the production inbox and nested sheets off screen, invoke their real
   Cancel/Close controls. The actual sheets must disappear, clear their
   corresponding captured state and permit reopening. Separately, a supported
   presentation Binding's nil write must invalidate only its captured
   generation. A static content render cannot establish this lifecycle behavior.
4. A future effective deadline remains in review. No review or elapsed label is
   approval. The existing apply engine remains responsible for due/lease and
   locked evidence rechecks; its deadline refusal confirms no delivery.
5. Only a matching accepted original-delivery receipt (exact retry/operation/
   binding/preview/review proof, done, created=false and remote evidence) consumes
   the review and permits one inbox refresh. Wrong receipts and closed/newer
   callbacks permit none. Duplicate approval permits no second apply.
   Closing an in-flight review invalidates its UI generation, not a submitted
   CLI delivery. Working copy must say so, and the preview must not assert that
   no delivery has ever been submitted.
6. Scripted off-screen hosts at (-10000, -10000) render the selector, review
   action and existing approval form. Keep metadata bounded and the preview
   scrolled region as one selectable native document. Full unfiltered Swift
   and normal commit gates must pass before landing.

Confidence boundary: the bracketing reads correlate a retained snapshot with
the existing reviewed plan; the Go apply engine owns atomic locked freshness,
lease/deadline enforcement and delivery. Fixtures prove Swift routing and
refusal behavior, not a live user delivery or provider certification. No real
retry, provider/TCC/data change, install, restart or push is part of this unit.
Mission 615's broad inbox/history/parity tasks and bulk retry remain open.

## Verification receipts

The partial implementation was resumed in its owned workbench. The quiet
recorder inspection window ended before any Swift/native invocation. All
targeted and full standalone Swift invocations used nice 15 / jobs 2, and the
full gate was serialized after the concurrent Go worker released its slot.

- Criteria 1–2: PASS. The actual injected model runner receives plan read,
  exact singleton proof request and plan read, in that order. Eight first-plan
  identity/proof/state controls and ten singleton substitution/disposition/
  attempts/deadline controls refuse before apply. Eight final-plan mutations
  (full evidence, attempts, deadline, destination, text, truncation, effect and
  an unknown future field) refuse on whole raw-plan equality. Removing only
  that guard produced 24 expected assertion failures across those eight cases
  through the real model pipeline. Its exact original file SHA-256 was restored
  before the normal full gate; the restored cases pass.
- Criterion 3: PASS for the supported treatment. The production inbox and
  nested sheets were mounted off screen, with real public accessibility presses
  on Review, Cancel and Close. Sheet removal, corresponding state clearing,
  reopening and recapture were observed. Recorded runner calls show six
  review-only reads, one initial inbox read and zero apply/receipt refreshes.
  Separate model controls hold each of the three reads, close/reopen with the
  same plan digest, exercise old-generation nil writes/approvals, and release
  late receipts without overwriting or consuming a new capture. This does not
  certify every interactive system dismissal path.
- Criteria 4–5: PASS at the Swift boundary. Zero year-0001 and future effective
  deadlines survive unchanged in reviewed plans; an injected due/lease refusal
  retains the original review and shows fixed text without raw private canaries.
  Eight wrong receipt controls permit no consumption or refresh. The accepted
  receipt consumes exactly once and records exactly the reviewed bytes plus the
  approved digest; duplicate approval records no second apply. The unchanged
  Go apply engine remains the authority for actual locked due/lease enforcement.
- Criterion 6: the selector, approval, refusal and submitted states render as
  one selectable, noneditable native document each, with their windows at
  (-10000, -10000). PNGs were eyeballed readable with bounded metadata and
  explicit action/deadline. The initial normal unfiltered Swift gate passed:
  2,689 tests, 32 opt-in/environment skips, zero failures, 328.603 seconds.
  Skips include real CLI/device/cloud and diagnostic probe tests; none is
  claimed exercised. The normal unfiltered commit hook must verify the final
  copy-only delta before this unit can land.

The final focused wrapper passed after the copy and test-reader corrections:
33 tests, zero skips/failures, 11.727 seconds (14 captured-review controls plus
the 19 unchanged legacy retry/inbox/preview checks). The submitted-state check
reads the actually rendered Close label, enabled Close/disabled Apply states
and exact disclosure from bounded public accessibility labels. The whole-plan
guard's restored positive cases and supported mounted lifecycle remain green.
The final four PNGs remain readable after the neutral footer change. Logs and
PNGs are local evidence, not published screenshots or a live delivery claim.

Independent review found one causal copy issue: allowing Close during a
submitted apply cannot stop the already-launched CLI, so the old preview
footer “No retry started” could falsely describe an uncertain delivery.
The working button now says “Close review” and discloses that submitted
delivery continues; the preview footer only describes its read-only role and
separate approval. No delivery cancellation or engine policy was added.

Failed setup receipts retained: one cold compilation detected a source file
modified during that build and was rerun against frozen source. One early
accessibility fixture crashed on a typed navigation-children bridge; switching
to public ordinary children avoided that bridge. The first working-copy label
check assumed full protocol conformance and independent notice nodes, causing
two assertions to fail; the reader was corrected to public dynamic methods and
bounded rendered labels. An ambiguous dynamic value-getter overload was removed
after a compiler refusal, keeping only typed values and dynamic titles/labels.
These are instrument failures, not hidden passes or
product-regression evidence.

Invalid instrument retained: direct AppKit `endSheet` only detaches a retained
sheet; it did not deliver a SwiftUI dismissal or disappearance. The prototype's
two nonnil-state assertions do not convict a product regression. Adding native
order-out/close invalidated a retained test host/control and likewise does not
validate that instrument. The accepted fixture invokes the actual rendered
production Cancel/Close controls, witnesses sheet removal and state clearing,
and tests generation-captured Binding nil writes independently. Its root uses
the public `constrainFrameRect` override to keep AppKit's sheet placement off
screen; the original host was auto-constrained onto the screen. No private
AppKit API or owner-app action is used.
