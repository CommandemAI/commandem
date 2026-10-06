---
mission_id: m-bf5eb082
---

# Mobile saved destination inspection

Trigger: Mission 615's saved collaboration destinations are inspectable on the
Mac, but the mobile project screen has no read-only destination surface. The
actual mobile `CommandemAPI` already centralizes authenticated GET transport;
its helper is private. `Project` supplies a registry name, not a new immutable
project identifier. The existing public `CollaborationSyncContract` exposes
body-free binding identities, health and capability disclosures. The parallel
[authenticated endpoint slice](design-615-mobile-saved-destinations.md) supplies
the same schema-1 catalog at `GET /api/collaboration`, globally, with no query
filter or mobile mutation API.

The mechanism is a separate mobile read model/view/API extension consuming the
actual shared DTO through the existing authenticated request helper. The only
existing API edit changes that helper's visibility; it does not introduce a
second bearer path. Project and binding joins use exact UTF-8 bytes, not Swift's
canonical-equivalent String equality, trimming, case folding or guessed IDs.
Full-catalog duplicate evidence prevents a partial identity from hiding an
ambiguous destination. Missing project metadata is unavailable evidence, not
proof that the selected project has no saved destinations.

## Criteria written before implementation

- A real `URLProtocol` fixture observes the existing helper's authenticated
  GET `/api/collaboration`, its timeout and status handling. No new request
  builder, bearer store, mutation endpoint, provider call or dispatch is added.
  Demo uses fixed, explicitly synthetic fixtures and makes zero requests.
- Decode the actual public schema-1 envelope, rejecting incompatible schemas,
  missing snapshots and invalid privacy/capability evidence. Malformed, 401,
  unavailable older-server 404, fixed server 500 and transport failures produce
  truthful, content-free errors, not empty-success or authenticated-provider
  claims.
- Exact selected project UTF-8 bytes select only its stored rows. Case,
  whitespace and composed/decomposed Unicode controls differ. IDs and health
  joins retain byte distinctions. Exact duplicates, partial identities and
  unknown project associations remain read-only/unavailable; no default row or
  account/destination identity is invented.
- Model states distinguish loading, a verified empty result, unavailable,
  first-load error, current data and a stale last-good result after failed
  refresh. Stored provider/account/Profile/path/direction/authority and shared
  limitations/capabilities are displayed as evidence, never live authorization
  or a source-only supported badge. Unknown metadata is labeled explicitly.
- Held real async controls deliver old success and old error after reset,
  profile/credential changes and superseding refresh. A generation plus the
  current exact connection/project context must reject each obsolete result.
  Stale data cannot cross connections. Credential fingerprints are ephemeral
  and private; no bearer values are logged, published or persisted.
- The SwiftUI view has only refresh/retry reads and metadata; no setup, remove,
  retry-delivery, provider, native-content or outbound action. Root owns
  Package/project wiring, ProjectDetail integration and isolated simulator
  captures. No existing booted device is used by this worker.
- Start with discriminating Foundation controls and retain initial RED or
  harness failures. Calibrate a generation guard with an intentionally disabled
  stale-result check, then restore and verify GREEN. No full native/iOS/Go,
  commit/land/install or roadmap gate runs without the parent's fresh grant.

Initial scope: six new inspector source/test/design files plus one approved
helper visibility keyword. The backend endpoint, shared contracts and Mission
615 records have separate owners. Package/navigation/platform acceptance
ownership is expanded explicitly below; no other existing source is in scope.
This is inspection parity only, not mobile setup/removal/recovery or live
provider certification. Full operations state may be read on the Mac to build
the body-free catalog; neither its bodies nor credential values enter this
mobile projection.

## Focused validation and claim boundary

The initial isolated Foundation compilation was RED because the service/context
and model did not exist. It used byte-identical copies of the actual
`CommandemAPI`, its existing supporting Foundation files, and both public
contract modules; it was not a second HTTP implementation. After implementation,
the first eight model controls passed. Seven real-transport controls then passed
with genuine `empty_endpoint` and `populated_endpoint` JSON copied verbatim from
the parallel Go handler's isolated `ServeHTTP` fixture output. The full static
catalog, including its excluded test-only adapter, remains in those vectors.
The request fixture observed GET, the exact path, no query/body, the existing
15-second timeout and synthetic bearer transport. Its held request actually
reached the protocol before reset/cancellation controls ran.

The extended 17-test focused run was GREEN. The generation calibration changed
only the temporary, otherwise byte-identical model copy: removing
`requestGeneration == generation` while retaining both scope checks made the
same-scope superseding test RED with three assertions. An old success replaced
`new` with `old`; an old error changed `ready` to `stale` and published an error
for an obsolete read. Restoring that one comparison made all 17 tests GREEN
again (0.061 seconds of test execution, 7.28-second incremental build). No
repository source was mutated by that calibration.

Criterion verdicts at this checkpoint:

- Transport, shared decoding, actual Go vectors, fixed status/transport errors
  and zero-network synthetic demo: PASS by seven focused API tests.
- Byte-distinct project/ID joins, full-catalog duplicates before the 80-row
  display bound, partial/missing identity, ambiguous/invalid health, verified
  empty versus unavailable and explicit last-good stale data: PASS by ten model
  tests. Rows with unknown project association prevent verified-empty claims.
- Held reset, profile/credential/project changes, unchanged-scope superseding
  success/error, real GET reset and real GET cancellation: PASS; the unchanged
  scope generation control is calibrated RED/GREEN, not just output inspection.
- No new bearer path or mobile mutation: PASS by the one-keyword helper diff
  and source inspection. The private fingerprint lives only in an ephemeral
  scope proof and its debug description is redacted; tests use explicit fake
  connection values, not saved accounts or credentials.
- SwiftUI integration, actual iOS target compilation and simulator rendering:
  PENDING the parent's separately owned wiring and fresh native gate. The view
  source exposes refresh only, but Foundation tests do not establish rendering
  or complete app integration. No full native/iOS/Go gate, commit, install,
  provider round trip or actual saved destination mutation was performed here.

This bounds the effect to read-only inspection. A stored credential reference,
static operation capability or observed health counter is displayed with its
scope and never upgraded to current provider authorization. Audience/retention
policy is explicitly unestablished by this catalog. The selected project is
the existing registry name's exact bytes, not an invented immutable identity.

## Expanded integration criteria, written before wiring

The parent released exactly `ios/Package.swift`, `ios/project.yml` and
`ios/Sources/ProjectDetailView.swift` to this workbench after its preliminary
source review, plus one new
`ios/UITests/MobileDestinationsInspectionUITests.swift`. The all-worktree
dirty-path audit found no overlap on those four paths and the registered
workbench list confirmed this lane. The complete delivery is eleven paths;
there is no additional shared contract, Go, roadmap or launch-helper edit.

- The logic harness, app and app-hosted unit-test target depend on the actual
  `CollaborationSyncContract` product. The Foundation source whitelist includes
  only the model/API extension, while the SwiftUI inspector is explicitly
  excluded. An actual iOS app build must resolve that same shared product, not
  copied production DTOs or a Foundation-only replacement app.
- The existing ProjectDetail form gains one normal NavigationLink passing
  `project.name` unchanged. A simulator test must launch existing demo/status
  mode, tap the existing `status.project.commandem` row and the ProjectDetail
  link, and reach the real inspector. Stable accessibility identifiers on that
  link and this new inspector expose normal controls; they neither skip
  navigation nor introduce a new production networking/launch bypass.
- The commandem fixture must show its synthetic saved ID and explicit demo
  disclosure, support a Refresh read, and expose the read-only limitation text.
  The beacon fixture must instead show a validated exact-project empty result
  with no saved-ID row. These differing controls can convict wrong navigation,
  a hard-coded project or an always-ready/always-empty rendering instrument.
- A separate Accessibility XXXL route must keep refresh and the disclosure
  reachable by normal scrolling. Attach rendered screenshots of populated,
  verified-empty and enlarged-text states from the owned UI tests. Inspect the
  actual captures and record failures/corrections without weakening assertions
  or introducing a second route. No capture may contain real credentials or
  saved destination metadata.
- Only after a fresh native-slot grant, run the actual logic suite, real iOS
  target build/tests and UI controls on a newly created, isolated SDK/runtime
  simulator. Never select a physical device or any other booted simulator.
  Simulator creation/boot is not started while the parent's desktop slot is
  held. Native hooks and commit/land remain separately granted; no install to
  the Mac, actual destination mutation, provider call or whole-Mission closure
  is implied by these controls.

Platform verdict remains PENDING until those real gates and screenshots run.
The existing 17 focused Foundation controls remain the initial integration
check; they do not substitute for SwiftUI compilation or rendered navigation.

## Platform cancellation witness control, before its calibration

The first actual hosted run observed an idle, non-loading, empty model after
cancellation, but its immediate global `stopLoading` count was zero. The revised
test captures the single held request before cancellation, records only fixed
lifecycle markers under the fixture lock, and requires that exact instance's
stop callback within two seconds. All original model and stop-count assertions
remain. A task's completion is not used as a callback witness. Callback ordering
must be reported from actual events, not inferred from the earlier failure.

The discriminating control temporarily makes only the private fixture's
`stopLoading` a no-op. The actual hosted cancellation test must become RED for
its bounded stop expectation, same-instance marker and original stop-count
assertion even if the model-state assertions still pass. Restoring the exact
reviewed helper hash must restore GREEN before the final platform run. This
calibration is not committed behavior and never changes production transport.

## Accessibility treatment witness, before its corrected run

The first UI test copied an existing literal,
`UICTContentSizeCategoryAccessibilityExtraExtraExtraLarge`, without establishing
that it was UIKit's actual raw value. Its screenshots were readable, but their
ordinary-looking text does not prove Accessibility XXXL was delivered. That
delivery claim is withdrawn at this checkpoint. The corrected owned test uses
`UIContentSizeCategory.accessibilityExtraExtraExtraLarge.rawValue` from the
actual UIKit framework and logs only that fixed category. The ordinary demo
navigation and reachability assertions are unchanged. The real framework value
and normal-versus-corrected enlarged screenshots must establish the treatment;
a matching test name or requested value alone is insufficient. No production
launch helper or second navigation/network path is added.

## Retained platform negatives and convicted corrections

The first actual `make ios-test` passed 115 tests, but the SDK diagnosed the
private URLProtocol helper's redundant `@unchecked Sendable` conformance as
inheriting an unavailable superclass conformance. Removing only that marker
preserved all locks and behavior; this is a compiler-warning correction, not a
runtime race fix. The corrected actual logic suite passed 115 tests again.

The first real app-hosted/UI result was deliberately retained as FAILED:
115 hosted tests had one cancellation count failure; three owned UI tests had
one exact accessibility-label failure. The model's idle/loading/empty assertions
passed. The populated UI actually exposed `Saved binding ID, demo-destination`
through SwiftUI's `LabeledContent`, not the expected bare ID. Only the two exact
label expectations changed, retaining the field name and complete synthetic
identity; production accessibility and model/API code were unchanged.

The corrected hosted callback control initially passed with stop before task
completion. A bounded three-iteration run then observed both orders: iteration
one stopped before completion; iterations two and three logged task completion
before that exact held request's actual stop callback. This convicts the missing
callback observation barrier, not a production cancellation defect. The
temporary no-op stop fixture made the actual test RED with three assertions:
the explicit two-second expectation timed out, the same-instance stop marker
was absent, and the original global count stayed zero. Restoring the exact
reviewed helper restored three GREEN iterations (0.147 seconds of test
execution). No sleep, removed assertion or model guard weakening supplied this
result. A fresh final actual `make ios-test` passed all 115 tests (5.933 seconds
of test execution, 19.27-second incremental build) without warning/error
diagnostics.

The failed simulator run also exposed a toolchain artifact-collection delay,
not app responsiveness: after both suites ended, its only relevant child was
`simctl diagnose --timeout=600` targeting the newly owned simulator. After five
minutes without log progress, the parent approved SIGTERM of that exact
reverified diagnostic child only. Xcode finalized the authentic FAILED result
with exit 65; neither its parent nor any other device/process was terminated.
Subsequent invocations use the locally documented `-collect-test-diagnostics
never`, retaining ordinary assertions, raw logs and xcresults. This changes
verbose failure diagnostics, not gate outcomes.

The isolated simulator's first boot-status call raced its own in-flight boot
and returned state `Booted` instead of completing the requested boot operation.
Awaiting that same device's boot and retrying its status succeeded. No other
booted or physical device was selected. These initial negatives are not hidden
by the later passes; final rendered acceptance remains separately required.

## Large-text disclosure capture correction, before its rerun

The typed-category actual run passed 115 hosted and three owned UI tests. Its
five captures prove visibly enlarged text and reachable Refresh, but the
XXXL disclosure capture stops when the long footer first becomes hittable;
the authorization and cannot-setup/remove/recover clauses remain below that
viewport. A full accessibility label is not proof of those clauses' pixels.
The parent approved only a bounded test-instrument correction: retain that
beginning capture, take overlapping ordinary-scroll middle/lower captures,
and require the footer bottom above the actual floating navigation control's
frame, within the app viewport. The full footer can exceed one viewport, so
top and bottom need not be simultaneously visible. All route, text and read-only
assertions remain, with no production font cap or new source helper. The single
changed UI case must actually pass and its complete overlapping pixels must
be reviewed before accepting this last visual criterion.

## Final platform evidence and bounded verdict

With the parent's exclusive native/iOS grant, generation-only Xcode project
creation and an actual app build resolved the same public contract product for
the app, hosted tests and logic target. The newly created `CM615 Inspector
Acceptance` iPhone 17 simulator used installed iOS 27.0 with Xcode's iOS 27.0
SDK; every invocation selected its exact device ID, disabled parallel testing
and limited build jobs to two. No physical or pre-existing booted device was
selected and no Mac application or CLI was installed.

The full corrected platform result passed all 118 tests with zero failures or
skips: 115 actual app-hosted tests (2.518 seconds of test execution) and all
three owned UI controls (124.556 seconds). The real UIKit raw value was
`UICTContentSizeCategoryAccessibilityXXXL`, conclusively different from the
initial copied literal. The typed treatment produced visibly enlarged text
relative to the normal capture, and Refresh was readable and hittable. The
normal commandem fixture showed its exact synthetic binding; beacon instead
showed verified empty. Both reached this screen through ordinary Status and
ProjectDetail navigation, and both Refresh checks retained the correct state.
The normal read-only disclosure was fully readable. These five genuine named
captures are in the full result's attachment manifest.

That full result tested the UI file at `f9fdd729...`. The subsequent bounded
capture-only delta at `d7ff9a8c...` changed only the accessibility case and its
private geometry helper, retaining every earlier assertion. The affected case
was actually rerun and passed (42.269 seconds, zero failures). Its two slow,
overlapping ordinary drags moved the footer bottom first to 1058 points and
then to 771 points, above the guarded 779-point visible bottom. The original
beginning, overlapping middle/lower and bottom captures together show the
complete large-text disclosure, including that stored references do not
establish current provider authorization and this screen cannot set up,
remove or recover destinations. The footer exceeds one viewport; ordinary
scrolling, rather than a production font cap, makes the complete text available.
The lower and explicitly named bottom captures have identical pixel hashes,
honestly reflecting the same final position rather than separate layout proof.

Retained real artifacts are under
`/private/tmp/commandem-615-mobile-ios.6glMMQHZ/`: the original failed
`mobile-inspector.xcresult` and raw log, focused callback witness and never-stop
calibration results, `cancellation-restored.xcresult`, the 118-test
`mobile-inspector-final.xcresult` with `final-captures/manifest.json`, and the
affected-case `mobile-disclosure-bottom.xcresult` with
`disclosure-bottom-captures/manifest.json`. The final actual logic log is
`/private/tmp/commandem-615-mobile-inspector-ios-test-final.log`. Compiler and
simulator framework/toolchain warnings in the Xcode logs are not suppressed or
misreported as app errors; the final logic run had no warning/error diagnostics.

Final criterion verdicts: authenticated helper/shared DTO, exact-byte and
ambiguity joins, reset/profile/credential/superseding generation controls,
same-instance actual cancellation, zero-network synthetic demo, actual iOS
compilation, normal project navigation, Refresh, verified-empty differentiation
and the normal/enlarged scrolling disclosure all PASS by the qualified tests
and opened captures above. The initial REDs, asynchronous callback ordering,
ineffective size literal and incomplete first enlarged capture remain part of
the causal evidence, not erased by the final passes.

Confidence is bounded to this read-only fixture-verified mobile inspector on
the tested SDK/runtime/device. It does not establish live provider/account
authorization, an actual saved destination round trip, all iOS versions or
device sizes, VoiceOver certification, performance, setup/removal/recovery,
whole-Mission completion or shipping/install acceptance. The earlier full
115-plus-three result and the later single affected-case result are explicitly
different tested revisions; no full rerun after that capture-only delta is
claimed. Normal commit hooks and source/roadmap landing remain parent-gated.
