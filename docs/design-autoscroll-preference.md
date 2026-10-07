# Design: chat auto-scroll preference

## Trigger
Owner: "automatically scroll chat to the newest message if people want that
too" — implying some people may not want it. Auto-follow-while-at-bottom
already exists in both chat renderers; there is no way to turn it off.

## Current behavior (confirmed by inspection)
- Default renderer (`ChatTranscriptViews.swift`): an `atBottom` sentinel with
  a 0.25s debounce follows new messages only while already at the bottom
  (`:1389-1444`, `:1687-1716`); a "Latest" capsule appears otherwise
  (`:1204`, `:1793-1810`).
- AppKit document renderer (`AppKitTranscript.swift`): a 24pt-slack
  bottom check (`:196-202`), a chevron jump button driven by
  `chatJumpToken` (`CommandemChatPane.swift:843-867`).
- No `autoScroll`/`followBottom` key exists in `ChatAppearancePrefs`
  (`ChatPrefs.swift:236-439`).

## Design
Add one `@AppStorage("commandem.chatAutoScroll")` enum,
`.always | .atBottomOnly (default) | .never`, next to the other
`ChatAppearancePrefs` keys. Both renderers already gate following on a
single boolean-ish check (`atBottom` / the slack check) — thread the pref
through that same check:
- `.always`: always scroll to the new message, ignoring the `atBottom`
  gate (still debounced the same way, to avoid fighting a user who is
  actively scrolling).
- `.atBottomOnly`: current behavior, unchanged (becomes the explicit
  default rather than the only option).
- `.never`: never auto-follow; the "Latest"/chevron jump control becomes
  the only way to catch up, and it must still appear (don't let `.never`
  also hide the affordance to catch up).

Surface as a picker in Settings ▸ Appearance ▸ Conversation appearance,
next to the existing `chatShowTimestamp` etc. toggles
(`SettingsWindow.swift:501-580`).

## Scope boundary
Does not touch the render-doctrine constraint (CLAUDE.md: "a scrolled
region renders as a document, never as a stack of composed rows") — this
changes WHEN the existing scroll-to-bottom call fires, not how the
transcript lays out.

## Tasks
1. Add the `ChatAutoScrollMode` enum + `@AppStorage` key to `ChatPrefs.swift`.
2. Gate the follow logic in `ChatTranscriptViews.swift` on the pref.
3. Gate the follow logic in `AppKitTranscript.swift` on the pref (both
   renderers must agree, per the project's contract-resilience doctrine).
4. Add the Settings picker.
5. Confirm the jump-to-latest control still appears under `.never`.
6. `make live-snapshots` (window-level scroll behavior; off-screen harness
   can't see it) with all 3 modes scripted.

## Implementation and verification contract (2026-10-05)

Inspection confirmed that the document renderer used its render key for
following, so an appearance or permission rebuild could follow despite no new
message. The fallback has independent count, same-message and streaming paths;
its bottom sentinel is already documented as unreliable under forced layout.
The implementation uses one persistent mode and gates automatic activity,
while keeping initial conversation navigation, find and manual Latest separate.
The fallback's existing own-send jump remains part of its default behavior;
Never suppresses that jump too. The document's live streaming leaf already
sits outside the scroll region, so token updates there need no transcript jump.

Opening a populated conversation (or the first replay batch after an empty
mount) still starts at latest in every mode. Changing the preference itself
never jumps. Appearance rebuilds, disclosures and resizing are not automatic
activity; Never preserves the reader's scroll origin, while explicit find and
Latest can move it. Always follows new messages and same-message updates even
when reading earlier content, using the existing bounded streaming throttle.

Before the real-window sample, the pass/fail criteria are:

- The fictional transcript must be scrollable, and initial navigation must
  place both renderers at latest in all three modes.
- An append from the bottom must follow in Always/default and preserve the
  origin in Never; Always and Never are discriminating positive/negative
  controls, with measured native offsets, not a policy-only assertion.
- An append and same-message update while reading must follow in Always and
  preserve origin in default/Never. The treatment is witnessed by the actual
  new document height, persisted mode and offset samples.
- Fallback streaming ticks must obey all three modes. Document streaming is
  outside the scroll region and is reported as such.
- An appearance rebuild must preserve the origin in all modes. A rendered
  Latest control must appear while reading and six real mouse presses must
  reach the bottom, including both Never cases.
- Never must suppress local user-message following too. The fallback default
  must retain its existing own-send jump while reading.
- A missing real window, non-scrollable fixture, unavailable button, unchanged
  activity height, missing capture, unexpected movement or failed control is
  a failure. No provider calls, real transcripts or research state are used.

`scripts/verify-chat-autoscroll.sh` builds with two jobs, wraps the binary in a
throwaway uniquely identified bundle (private UserDefaults), and uses isolated
support. It retains native offset evidence and screenshots in a mode-0700
run directory; every JSON/capture is mode 0600. The probe hosts the production
transcript views in an actual visible NSWindow. It does not claim to exercise
provider delivery, real-session replay or the entire companion/sidebar layout.


### Retained early results

- The first compile attempt was invalidated by adding harness sources during
  compilation; the complete-source focused build subsequently passed all three
  preference tests. The stopped actor-annotation compile error was corrected
  in the instrument, with its log retained.
- The first window sample passed all document-mode controls and three real
  Latest clicks. Its overall verdict is not accepted: the Swift-only support
  override left the Go registry unisolated, producing a home layout stall.
  The script now sets both `COMMANDEM_HOME` and `COMMANDEM_SUPPORT_DIR`.
- The isolated fallback sample visibly showed the last message while its lazy
  document's estimated native height indicated another 192 points. That
  contradicts a bounds-only oracle. A frame witness on the existing
  `chatBottom` target now supplies the semantic live edge, while retaining
  native bounds as an independent diagnostic; the failed sample is retained,
  not reclassified as a product failure.
- Two reviewer concerns remain runtime hypotheses until their controls run:
  queued own-send callbacks after changing to Never, and navigation from a
  populated A to populated B in the same mounted document under Never. The
  controls use the real callback queue and retain the mounted coordinator.


### Additional controls written before execution

Resizing a reader's viewport must preserve its origin within one text line,
subject to necessary native range clamping, in each mode. A
same-conversation restart control clears/restores the runtime session ID and
toggles busy in the same mounted document; its origin must stay fixed under
Never. This is distinct from explicit A-to-B conversation navigation, which
must reach Latest. Runtime IDs are not acceptable presentation identity:
`prepareTranscriptForStart` clears `sessionID` on every restart, including a
restart that deliberately keeps the existing preview.

The queued-hop control uses a scrolled-up own-send in the fallback default
mode. That count handler follows, while the synchronous streaming driver must
be suppressed by the released pin. After both real callbacks are enqueued,
the probe changes its private mode to Never before delivery. The negative arm
must retain origin; the paired own-send without a preference change must reach
Latest. Event ordering, persisted mode at delivery and native offsets are
retained. A treatment that never reaches the real queue is a failure.

An explicit find on unchanged populated content must navigate under Never in
both renderers. The instrument changes only the find target after initial
navigation, and requires a measured move toward the requested earlier message.
Diagnostic `COMMANDEM_AUTOSCROLL_CONTROLS=navigation|queue|busy|find` runs isolate a
control that would otherwise be masked by an earlier failure; they explicitly
report partial coverage and cannot replace the complete three-mode run.

The busy callback pair starts with an existing thinking target and a reader
scrolled up in Always. Only busy changes, avoiding a simultaneous thinking
update and synchronous stream follow. The positive arm must follow; flipping
the private preference to Never after enrollment must preserve origin.

The inherited assembled-window minimum size and lazy estimates invalidated
early fallback reading setup. The fixture now owns a dedicated actual NSWindow
with deterministic viewport dimensions and uses the existing LiveSoak native
pixel-wheel input path. The initial oracle also witnesses the last rendered
row, since the bottom sentinel can be unrealized while that row is fully
visible. Resizing preserves origin subject to the new native scroll range;
an offset beyond the new maximum must clamp, and is not evidence of following.

Queued own-send and busy policy-switch behavior remains **unknown/open**.
The paired own-send positive arm reached Latest with a released pin, but the
negative arm's pin was true and its synchronous driver already followed before
the Never flip. That confounds a deferred-only movement claim. Production
callbacks are unchanged; these arms remain opt-in diagnostics and are excluded
from the core matrix PASS claim. The document retains the previously validated
native clip setup; applying the fallback wheel input to it was another rejected
instrument setup, not a product failure.

The v7 document Always resize moved origin1839.15 to1846 (6.85 points), with
the reader still far from the new bottom3996. That rejects the original
two-point resize threshold, not the product: NSTextView reflow anchors within
line granularity. The calibrated oracle uses the current font's rounded line
metrics and permitted native range clamp. A synthetic bottom-jump position is
passed through that same comparator and must be rejected whenever the old
origin remains more than one line from the resized bottom. Append, message
update, streaming and appearance checks retain their two-point bounds.

### Final bounded verification outcome

The source is a partial delivery; Mission 658 remains **now**. The v8 and v9
real-window runs completed all three document modes, including initial Latest,
positive/negative append and same-message controls, appearance preservation,
calibrated resize, three real mouse Latest presses and Never local-send
suppression. Their full matrix verdicts remain FAIL because fallback coverage
did not complete. The v8 receipt is `commandem-autoscroll.80Nlcs`; its fallback
Always controls passed, but default reading-append changed native origin321 to
2953 while lazy document height changed from750 to3983, without a delivered
automatic follow. That does not establish a follow-policy defect by itself.

The last calibration used real wheel input to materialize the oldest settled
content, then returned to a middle reading position. In the v9 receipt
`commandem-autoscroll.RwMgET`, fallback Always enrolled and delivered follow
callbacks, but append moved origin1848 to1924 while bottom3984 became4355.
Before/after actual-window images still show messages14–17 rather than Latest.
This fails the prepared positive oracle; it is retained as incomplete fallback
acceptance, not smoothed into a PASS or repaired by an unconvicted scroll rewrite.
The precise reason those delivered ScrollViewProxy calls missed the live edge
is open. No fallback origin-restoration change was added.

The same-mounted document navigation control is separately GREEN in
`commandem-autoscroll.vsOyDJ`: clearing/restoring the fictional runtime SID and
busy state retains A's reader origin; explicit A→B presentation selection
opens B at Latest under Never. This reverses the original valid RED receipt
`commandem-autoscroll.zV7kWI`. The identity producer uses project, selected
provider, explicit SessionPick and reload nonce, excluding runtime SID, model,
effort, mode and account. It changes no provider or chat lifecycle code.

Both unchanged-content find controls are GREEN in the two private find-only
receipts `commandem-autoscroll.IgXJUp` and `commandem-autoscroll.MhB4Y8`; the
original document find receipt `commandem-autoscroll.gzxDDn` was RED because
the render-key early return swallowed explicit navigation. Mounted Settings
captures visibly show the auto-scroll picker and assembled style row. External
accessibility permission waits prevented preset clicks, and the one bounded
in-process accessibility helper attempt did not compile against the imported
API; it was removed. Settings preset action acceptance remains unverified.

These private fixture receipts do not certify provider replay, real-session
delivery, long-session performance, installed-app behavior or the unresolved
queued preference-switch/busy cases. The verifier returns nonzero for the
failed full matrices; policy unit tests cannot substitute for their missing
runtime coverage.

The integrated source at trunk baseline `2e8a23ba` passed the full local native
suite: 2,079 tests, 32 intentional skips, zero failures, including the snapshot
test. Compilation took41.46 seconds and the suite254.01 seconds. The three
preference tests prove persistence/default fallback, policy truth table and
reset-key registration only; they do not upgrade the failed window matrices.

## Release-fixture configuration correction (2026-10-05)

The integrated release compile failed at the navigation fixture's three calls
to `setSessionIDForTesting`. The setter is declared only under `#if DEBUG`,
but the diagnostic calling it was compiled in every configuration. The debug
suite and mounted receipts therefore did not validate release compilation.
This is a fixture configuration error, not evidence of a chat lifecycle bug.

Only the runtime-ID simulation is now guarded by the same DEBUG condition;
release fixtures explicitly record that control as skipped. Conversation
selection and all production chat behavior remain unchanged. The original
failure is retained in `/tmp/commandem-ux-oct5-release-build.log`. A successful
release build and installed artifact are required before delivery is reported.

The corrected source passed the normal full native commit gate, successful
release compilation and canonical install as build 3131, source `75d6b07f`.
The installed bundle matches the built artifact, preserves its certificate/TCC
identity and passes the ARM64/helper audit. The Go CLI checksum/version are
unchanged. This proves configuration and artifact delivery, not the unresolved
fallback-follow or queued-callback behavior; those two tasks remain open.

## Fallback delivery timeline (2026-10-05, criteria before execution)

The retained v9 positive arm proves a missed live edge after delivered proxy
calls, but cannot distinguish a stale target from a subsequent layout/anchor
correction. Add opt-in `COMMANDEM_AUTOSCROLL_TRACE_FOLLOW=1` instrumentation in
the private fixture: native viewport, native bottom and separately witnessed
sentinel/last-row frames immediately before/after the existing call and at
20/120/400ms, plus native clip-bounds changes in that interval. Samples only
read geometry, never force layout or move the viewport. Remounted views
invalidate delayed samples. Production follow policy and timing are unchanged.
Row witnesses must match the current last message and belong to the sampled
native document, so cached earlier rows cannot masquerade as the live edge.
Bounds-event delivery numbers name the most recent observed call, not the
cause of that movement. No TextKit measurement generation is recorded, so
geometry alone cannot prove TextKit specifically. Comparator errors are
retained separately and must not replace the original append-failure reason.

The bounded fallback sample must still exercise the original append while
reading. Acceptance of the instrument requires the persisted mode, real
height growth, actual delivered calls and all five time checkpoints for at
least one failing append, plus the existing before/after screenshots. Missing
target frames are retained explicitly, not replaced with a fabricated target.
After a failed Always append, record a real Latest tap on that same fixture,
then a same-count last-row update, without replacing the original FAIL verdict.
The latter avoids settled/live split migration and helps isolate that variable.
A failed default own-send append also receives the same Latest comparator and
before/after captures; its same-count update is omitted because default mode
deliberately preserves a scrolled-up reader on assistant content updates.

If immediate geometry reaches Latest then moves away, investigate layout
correction; if target coordinates grow only later, investigate measurement
timing; if current targets are present but no call reaches them, investigate
the proxy's target resolution. These are discriminating observations, not
preapproved fixes. A sample that happens to pass cannot prove the failed v9
mechanism; keep Mission 658 open until the full matrix is verified.

### Bounded timeline verdicts

The instrument compiled in debug after correcting one actor-isolated default
initializer in its private Codable receipt; that failed build is retained as
`commandem-658-follow-trace-build.log`. Subsequent complete builds passed.
Read-only independent review confirmed unchanged production call order/guards,
private isolation, remount rejection and preservation of the original FAIL.

Three bounded private fallback receipts are retained:

- `commandem-autoscroll.FGRt0k`: Always passed; default stopped at the append
  height oracle. This predates the newest-row identity correction, and is not
  accepted as a reproduction of the original missed Always follow.
- `commandem-autoscroll.AxtFYv`: Always passed; default own-send failed. Both
  real count callbacks have before/after/20/120/400ms samples. No newest-row or
  sentinel frame was present at any checkpoint. Origin was2128 at delivery,
  then2610, while native bottom grew4644→5104. No observed jump reached Latest.
  Earlier manual Latest in that same default fixture passed. This narrows the
  observation to a missing/unrealized target during a missed follow; it does
  not prove whether SwiftUI ID resolution or later layout caused it. This
  predates the own-send comparator/captures, so post-failure click equivalence
  remains unverified.
- `commandem-autoscroll.KLJ0Ft`: Always passed; default again stopped at the
  append height oracle. It exercised neither failed-follow comparator. The
  original Always failure remains intermittent and unreproduced in this batch.

Criteria: persisted mode and real delivered callbacks **PASS**; all five
geometry checkpoints for the default own-send failure **PASS**; original
Always failure reproduction **FAIL**; fresh before/after screenshots of the
own-send failure **NOT RUN**; post-failure same-fixture Latest/same-count
comparison **NOT RUN**. The existing v9 screenshots remain valid retained
evidence, not a substitute for missing new captures. No full matrix PASS, exact
mechanism, callback-cancellation result or product fix is claimed. Observation
overhead, the400ms timeline window and absent TextKit measurement generation
are explicit limits. No provider, real-session or installed-app changes.

The normal full native commit gate passed and source landed as `11249a60`.
The handbook freshness gate correctly rejected updating source hashes alone:
the named source must contain those bytes and match page source labels. The
review compared all83 pinned source contracts against4e727f25; exactly the two
reviewed diagnostic call-site files differed. Update their hashes and32 page
source labels to11249a60, preserving every other page byte and the review date.
Freshness then passed. The initial failed checkpoints are retained in the
`commandem-658-follow-trace-freshness-*` logs; they were not successful gates.

### Queued automatic-follow revocation (2026-10-07)

Source inspection found three deferred fallback delivery sites without a fresh
preference check: the count handler's MainActor Task and main-queue callback,
and the busy handler's main-queue callback. Their enrollment checks do not
revoke already queued work when the user subsequently selects Never. Earlier
real-window queue samples remain confounded by synchronous streaming movement
before the mode switch; they are not evidence of deferred viewport movement.

The bounded correction routes these three actions through
`DeferredChatFollow.deliver`, which rereads the persisted preference at delivery.
Only automatic activity is revoked by Never. The count event captures its
existing `firstContent` flag as the opening/replay-navigation exemption, so
first content still opens at Latest in every mode. The existing enqueue policy,
default own-send behavior, Always eligibility, scheduling, targets and pin
bookkeeping stay unchanged. Delivery telemetry is inside the accepted action;
rejected work must not be reported as a delivered scroll. Streaming already
has its own fresh full-policy recheck and remains unchanged, as do find,
manual Latest, onAppear and the separate first-paint navigation task.

Criteria were written before authoring in the private deferred-follow evidence
root. Focused tests must drive the production helper with actual Task and
main-queue callbacks, isolated persisted preferences and attempt witnesses
outside the guarded action. A callback that never runs cannot pass revocation.
Unchanged default/Always and opening-under-Never are positive opposites. A
compiled guard-omission control must fail the unchanged revocation assertions
ordinarily, with healthy/navigation controls passing; restoring the exact guard
must pass those same tests. Compiler refusal or callback timeout is INVALID,
not the intended negative result.

The compiled controls completed in the coordinated desktop window. The guarded
source passed all six focused methods (102.652s including compilation). Omitting
only the delivery guard produced three ordinary assertion failures and three
positive-control passes (19.450s): count revocation, busy revocation and repeated
fresh reads failed; unchanged modes, opening navigation and stored-value
fallback still passed. Restoring the exact guard passed the same six unchanged
methods (18.957s). Each sample had matching starts/terminals, zero skips or
unexpected failures, unchanged pinned inputs and naturally empty owned groups.
Compiler/linker warnings remain in the retained logs; no warning-free claim.

Evidence is retained in the private `commandem-658-deferred-follow.iOCJ6IAK`
root as `focused-final-1`, `focused-guard-omitted-1` and `focused-restored-1`
logs/configs/receipts. Source acceptance is gated separately by full review and
normal mandatory native hooks with an immediate DRYRUN land. These results
certify delivery revocation only: they do not certify viewport preservation,
resolve the fallback's retained layout/target-resolution failure, or close
either original Mission 658 task.
