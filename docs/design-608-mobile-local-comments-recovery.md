---
mission_id: m-bc37d675
status: draft
---

# Mission 608: recover and read mobile Local Comments

This is a bounded implementation design under the existing
[Notes & Comments platform design](design-608-notes-comments-adapter-platform.md).
Original Mission 608 Task 9, `t-11bb0c56`, remains open; the Mission remains
`now`, with 11 of 12 tasks done. This slice does not create another Task or
queue, replace the canonical design, or close broader parity work.

Status: the packaged C1-only correction passed six focused gate controls,
four calibrated UI controls, and the complete unchanged C1 recovery case.
Source `9b04e81f14f582a5041688427234af88b79a450f` and roadmap record
`87ccb9271a0504205bc45408694d56ddd1b82414` are landed after normal gates.
The strengthened C2 positive subsequently failed its keyboard-absence guard;
its interrupted bundle could not be parsed. Opposite and retained-history C2
cases remain **NOT RUN**, and C2 remains unconvicted.

The separate composer Done sample now has one actual simulator PASS (30.028s),
natural native exit 0, separately observed wrapper exit 0, four strict raw
packets, and two independently inspected PNG/metadata pairs. One Done tap
removed the observed software keyboard without changing the exact draft,
GET1/POST0 counters, or initial-503 handler outcome. A runtime layout warning
is retained without a cause or warning-free claim. This is one iOS 27 simulator
at Dynamic Type Large, not physical-device or whole-suite certification.

Bounded source packaging is accepted and landed as
`6b9ff7bfc549af816d0be5b70a28191043a24fba`. It keeps the tested view/DEBUG
witness and exact Done test, preserves all five original HEAD UI methods, and
omits only unlanded, unqualified C2 experiment additions. The first six-UI/six-
Foundation packaged run recorded 12 PASS but failed finalization (native -15,
wrapper 1). The separately granted diagnostics-never candidate recorded 12
PASS, natural native exit 0 and actual wrapper exit 0 at runtime parent
`84426924b4407b32700e01f191b13221dda19d2f`; the internal effective diagnostics
policy and a sole cause for the earlier finalization failure remain unmeasured.
The three tested Swift pins were unchanged when integrated on
`f56d47afa1b22a81be5ea78d1cb230871a1d269f`. Normal source hooks recorded two
passes and five path-based skips; the initial capture wrapper exited 1 while
its commit child exited 0 and the owned group remained live, so land was held.
Later observed closure required no signals; the first, previously unexecuted
DRYRUN land then had child and actual wrapper exits 0. The initial refusal is
retained and the lingering-process origin remains unclassified. No native,
stage, commit or land replay was used to replace the negative result.
Historical pending/NOT RUN statements below retain their original time and
scope. Broader Stage B is unimplemented; the full reducer and its 25 model
tests remain archived and **UNLANDED**. Original Task 9 and the whole Mission
remain open, now 11/12. No installed-product or current-main runtime claim.

## Trigger, evidence, and mechanism

The owner requested continued progress on the original product deliverables.
The previously staged mobile Local Comments work identifies a concrete recovery
and readability gap. Its historical queue record
`1791218258-a55ac74924d3` is killed and never started. It remains untouched and
is not an execution grant.

Static inspection at source baseline
`6e08b794aa89d45d9eaf10848786a373f29bd219` establishes these mechanisms:

- In `ios/Sources/RoadmapView.swift`, the original `LocalCommentsView` shows
  loading only while there is no response. After an initial GET throws,
  `load()` finishes with no response and the Thread section falls through to
  “No local comments yet.” The error appears under the composer, while the
  thread claims an empty result that was never verified.
- The same catch branch records a read failure only when no prior response
  exists. A failed refresh therefore leaves retained history without a visible
  stale or unavailable disclosure. The view offers pull-to-refresh but no
  explicit read-only Retry control.
- `Models.swift` already decodes created/edited timestamps and parent identity.
  The view displays body and author/origin but omits that time and reply context.
  No wire extension is needed to make those fields readable.
- The original post path clears the draft after any response accepted by the
  existing API decoder. It does not distinguish intervening edits, an
  edit-away-and-back revision, or a completion from a retired target/client.
  Those are source-backed risks, not measured field incidence.

The write contract has a separate uncertainty mechanism.
`cmd/commandem/web_comments.go:87-104` calls `AddComment` before `ReadThread`.
If persistence succeeds and the later read fails, the handler can return
HTTP 500 after saving the comment. Every successful real POST returns HTTP 201
with a separate `posted` entry; GET passes `posted: nil`. The returned thread
contains only the newest bounded current entries, without revision bodies.
A failed request or a subsequent GET cannot establish that an issued POST
did not save.

These findings justify an instrument first, followed by a narrowly measured
view correction. Static source inspection alone does not prove that the
fixture reaches the real view, that recovery preserves a rendered draft, or
that controls remain usable at accessibility text size.

## Frozen criteria and source-only authority

The private study root is `commandem-608-mobile-recovery-evidence`. Its retained
files have these exact SHA-256 values:

| Frozen input | SHA-256 |
|---|---|
| `PREREGISTRATION.md` | `3ae03ce488913d8c68b23700869273efbc743c4415885375e1f6d0bf426562cc` |
| `PREREGISTRATION-ADDENDUM-1.md` | `b1fd3a521b74ae0782826ad16eb3046d680bd67a23a6c0a362e4581e7ae6636e` |
| `INTERFACE.md` | `1156343da69b7dcf1d6d7f2ef9436e3f926136b91dc1e8534d8f3a99c006295b` |
| `INTERFACE-ADDENDUM-1.md` | `25de85db57b67714e83b18c7cd615701be0e40f2bfa00209f2308f6a3ae4f522` |
| [Instrument addendum 2](/private/tmp/commandem-608-mobile-recovery-evidence/PREREGISTRATION-INSTRUMENT-ADDENDUM-2.md) | `6df55433dff5e03815404ca847061dfd5da9f3e911ada511aabdf6835d820100` |

The interface clarification distinguishes an invalid current completion, which
retires its operation with fixed failure copy, from an obsolete completion,
which cannot mutate state. Dispatch marking is one-shot. Its observable fixture
ledger publishes completion changes after the mutex-protected record update,
including when the unchanged view's failed-refresh catch changes no view state.

Source-only authorization is retained in coordination records
`1791317205025535000-1` and `1791317259621193000-1`. The latter includes
the pre-dispatch origin qualification. The storage amendment reuses the clean
owned `codex-637-local-starters` workbench at the baseline above rather than
creating another checkout. Reuse does not reopen accepted Mission 637 work.

The exact six source paths are:

1. `ios/Sources/RoadmapView.swift`, only `LocalCommentsView` and its direct
   helpers.
2. New `ios/Sources/LocalCommentsRecovery.swift`, with Foundation state and
   presentation logic followed by a narrowly conditional DEBUG iOS fixture.
3. `ios/Package.swift`, only adding the new Foundation source to its whitelist.
4. New `ios/Tests/LocalCommentsRecoveryTests.swift`.
5. New `ios/UITests/LocalCommentsRecoveryUITests.swift`.
6. This new linked design.

The app and Xcode unit/UI targets already discover their source directories.
The Mac SwiftPM target excludes `RoadmapView.swift`; it must continue to do so.
No `CommandemAPI`, app entry point, `project.yml`, chat/lifecycle/gesture,
Go runtime/store/wire, provider, dependency, or existing test file change is
authorized. The Foundation author freezes its file before the root appends
the separately authored private fixture fragment; there are no simultaneous
writers to that shared new path.

This authorization permits no compiler, test, build, simulator, native hook,
Go gate, roadmap edit, commit, or land. Those actions require later coordinated
authority. Mission 667 remains entirely Claude-owned, Mission 610 remains
frozen HOLD, and root-owned Mission 615 paths remain outside this partition.

## Stage A: instrument the unchanged actual view

This section preserves the requirements and then-current **NOT RUN** statements
written before sampling. Historical invalid samples and the accepted frozen
baseline are recorded separately below; neither qualifies the new product
correction or the full prospective Stage B.

Stage A selects a controlled client only inside `LocalCommentsView`, prepares
its fixture, and emits a synthetic transport/Dynamic Type ledger. The original
Thread rendering, read catch, and post/draft behavior remain unchanged. The
new Foundation reducer may be authored and have tests written, but it is not
wired into the view during this stage.

One metadata-only instrument addition labels the existing `Text(error)` with
`comments.local.read.error`. Its guard, displayed text, style and original
catch behavior stay unchanged. A separate initial-failure positive control
must prove that selector reaches the old error text after a calibrated GET.
Only then can its absence after a delivered failed refresh convict suppressed
read-error disclosure. C1 checks false-empty absence as its first semantic
assertion, so a missing future-state selector cannot substitute for that
specific product failure. This instrument correction was identified before
sampling and remains **NOT RUN**.
The prospective instrument addendum preserves the original criteria and
negative pre-refinement source hashes. If the selector positive control fails,
the affected C1/C2 sample is invalid and cannot justify corrective view wiring.

DEBUG iOS readiness guards precede both GET and POST: calibration failure
cannot reach a runtime request through initial load, pull-to-refresh, or Post.
The fixed 9-point diagnostic footer stays queryable while the main view receives
its actual Dynamic Type value. This footer occupies viewport space. Pixel and
control acceptance therefore describes the controlled fixture screen, not an
unmodified production viewport or full screen-reader acceptance; the main
content's Dynamic Type is not clamped to the footer's font size.

Existing demo roadmap navigation must reach the actual `LocalCommentsView`.
The selected fixture API is a distinct explicit, nonpersistent client with
`demo: false`, a synthetic token, and a unique controlled host. Thus demo
navigation does not turn real-branch receipt tests into demo simulation.
The app-process `URLProtocol` is registered before that client is created.
All fixture-host requests are intercepted; unexpected methods, paths, exact
targets, bodies, or script exhaustion fail closed without network fallback.
The independent expected target is
`mission / commandem / m-43443443`; it is not learned from an incoming request.

The fixture exists only for a recognized comments-fixture mode together with
an explicit demo launch, under `DEBUG && os(iOS)`. UIKit-only imports and code
must not enter the Mac Foundation build or production release. Unrecognized
mode does not redirect a production connection. The selected client avoids
persisted connection loading, but startup still uses the existing demo
navigation path: there is no whole-app no-Keychain or no-side-effect claim.

Before zero-write claims, calibration sends an actual GET through the existing
API and `URLSession`, receiving HTTP 200 with verified empty content. It also
sends an actual POST with the synthetic body `Fixture calibration`, receiving
HTTP 403. Both remain in a separate calibration ledger. Runtime counters never
erase them. A GET-only recorder or unconditional success fixture must fail this
calibration rather than appear safe because its write count is always zero.

The unconditional-success opposite must record one accepted calibration POST
and zero invalid requests. That acceptance counter increments only after the
actual typed API call returns successfully from HTTP 201, before calibration
rejects that unexpected success. A malformed request or failed decode therefore
cannot imitate this control. Healthy calibration requires zero accepted POSTs;
the GET-only recorder remains a distinct rejected control with zero accepted
POSTs. These are authored discriminators, all **NOT RUN**.
Zero runtime POST is required for read-only recovery cases. Dedicated write
fixtures deliberately issue synthetic POSTs and require their own exact ledger.

After a frozen independent Stage A review, a separate timing grant is required
for the baseline sample. The unchanged view must produce the intended
unavailable-versus-empty RED and a valid verified-empty opposite control.
Failed-refresh delivery, complete calibrated ledgers, and actual view identity
must be demonstrated. If calibration or treatment delivery fails, the view
experiment is invalid; correct the instrument and retain that failure before
proceeding. No baseline outcome has yet been measured.

## Stage B: correct recovery after valid baseline evidence

This is the original prospective full-reducer policy, not the currently
authorized C1-only implementation. The unused model has a known contradiction:
a receipt for a later same-scope post B can clear uncertainty about an earlier
post A, although B cannot confirm A. The model and its 25 original tests remain
HELD and UNLANDED; that policy and its encoded test expectation must be resolved
under separate exact authority before any activation or packaging decision.

Only after valid Stage A discrimination will the view use the frozen
`LocalCommentsRecovery` reducer and show loading, unavailable, verified empty,
history, and stale retained-history states. Read failures use read-specific
copy and explicit Retry/Refresh; they do not masquerade as post failures.
A successful refresh replaces the snapshot and clears read failure, while
preserving unresolved write uncertainty and every unchanged draft byte.

The reducer uses exact UTF-8 target identity and an opaque origin containing
effective client identity, a monotonic epoch, demo mode, and readiness. Each
operation ticket additionally captures scope generation, operation identity
and kind. POST captures the submitted trimmed body and draft revision.
One active read or post excludes duplicate and cross-operation starts.
Only the accepted current ticket can complete or change a busy flag.

A view-local Combine observer consumes emitted connection/profile/credential/
demo values synchronously and advances origin epoch on every actual transition,
including A-to-B-to-A. It does not start I/O in `willSet` callbacks. Target,
client, and disappearance changes retire operations and cancel view tasks.
Immediately before dispatch, and after every await before success, failure,
or final busy-state mutation, the view must verify the effective client,
target, epoch, full ephemeral private connection tuple, and accepted ticket.
Credentials and URLs stay private comparison values; they are never logged,
hashed into artifacts, or exposed in accessibility ledgers.

`markDispatched` distinguishes an old queued POST that never issued from one
that may already have saved on a previous Mac. Cancellation and ignoring a
late completion do not roll back an issued write. A stale completion must not
unlock a newer operation or overwrite another scope's history, error, or draft.

Connection changes quarantine a displaced draft and any dispatched-post
uncertainty in the open view. Repeated changes preserve those bytes rather
than replacing them with an empty composer. New typing and posting remain
unavailable until explicit use or discard of the kept draft. Explicit reuse
can move it into the selected scope; it never automatically sends it there.
This is open-view state, not a durable backup, cross-launch recovery store,
or rollback of content already saved elsewhere.

Ordinary in-flight edits remain possible. Each byte change increments the
draft revision, including an edit away and back to the same visible text.
Read completion never consumes a draft. Confirmed POST completion may consume
only the exact submitted revision; newer or ABA edits remain intact.

## Real confirmation, unconfirmed writes, and demo simulation

Real successful completion requires a response with `local_comment` and
`local_store`, an exact target tuple, an existing thread with nonempty identity,
and a nonnil `posted` entry. That entry must have nonempty ID/revision, match
the thread and submitted outgoing body, have local provenance, and not be a
tombstone. The existing mobile POST submits only kind, project, object and body,
so a flat receipt permits only nil or empty parent identity; a nonempty parent
conflicts with that request. Independent positive and negative unit controls
cover this boundary. HTTP 201 is necessary through the existing API, but an
arbitrary decodable response is insufficient to confirm this operation.

The posted entry need not be present unchanged in the current bounded comments
window. Concurrent edits or newer entries can legitimately change or omit it
after persistence. Conversely, a GET with `posted: nil` is a read result and
cannot confirm a write. This slice adds no cryptographic provider identity,
endpoint authenticity, or backend authorization guarantee.

A thrown POST or missing/mismatched receipt preserves the draft and uses fixed
copy without echoing server messages, credentials, URLs, or target detail:

> Could not confirm whether this comment saved. Your draft is kept. Refresh
> to check before posting again.

Never replay POST automatically. Refresh neither proves non-delivery from the
newest-100 window nor silently clears that uncertainty or consumes the draft.
The raw 4096-byte bound, trimmed nonempty submission, local-only explanation,
tombstones, and truncation disclosure remain.

The established demo API returns `posted: nil` and simulates posting without
saving a comment. Its separately reviewed compatibility branch may consume a
demo draft only under the same current-operation and draft-revision guards,
with visible copy: “Demo only; nothing was saved.” It must not fabricate a
real receipt or count as durable-write evidence. The effective client's demo
value controls this branch; the controlled fixture's `demo: false` cannot use
the parent navigation API's demo exception.

## Prospective broader acceptance criteria

The table preserves the complete product criteria. Its **NOT RUN** verdicts
refer to that broader acceptance, including corrected View behavior, rather
than denying the limited Stage A results recorded below. Passing the unused
model's tests does not certify the model's policy or View wiring.

| Criterion | Discriminating evidence required | Present verdict |
|---|---|---|
| C1: truthful first read | Actual unchanged view RED for injected failure; verified-empty opposite; corrected loading/unavailable/Retry states | NOT RUN |
| C2: retained recovery | Delivered failed refresh preserves exact history/draft and shows stale disclosure; successful GET and verified-empty refresh differ | NOT RUN |
| C3: controlled transport | Actual GET and denied-POST calibration; complete separate runtime ledger; read-only cases require zero runtime POST and all cases reject unexpected requests | NOT RUN |
| C4: operation and origin | Duplicate/cross-operation exclusion, old success/failure in inverted order, target/client/individual origin transitions and ABA, pre-dispatch refusal | NOT RUN |
| C5: draft and write uncertainty | Matching real receipt, malformed/missing receipt, failed POST, intervening edits/ABA, retained uncertainty after GET, labeled demo-only policy | NOT RUN |
| C6: readable actual view | Bounded author/time/reply/tombstone/truncation cases; real pixels and reachable controls at normal and delivered accessibility XXXL | NOT RUN |
| C7: gates and preservation | Frozen six paths/unowned bytes, coordinated tests/build, mandatory normal hooks and immediate dry-run land, complete failure/skip/cleanup record | NOT RUN |

Foundation tests must cover the reducer and bounded presentation independently.
Created and edited time, author/provenance and reply labels must distinguish
normal, deleted, unloaded, and unknown parents without leaking deleted parent
bodies or unbounded synthetic IDs. These tests cannot certify the view wiring.

UIKit acceptance uses the actual screen and real `XCUIScreen` pixel attachments.
The app ledger must witness the delivered Dynamic Type value, not merely the
launch argument requesting accessibility XXXL. Tests must reach and exercise
Retry/Refresh, draft and Post controls and inspect their real visible layout.
Mac exclusions or UIKit skips count as skips, not actual-view passes. Screenshots
alone do not prove transport delivery; ledger counts alone do not prove layout.

## Pending gate plan and preservation

Before any permitted sample, freeze all six paths and unowned tracked bytes.
Keep the original Stage A REDs, opposite controls, calibration and any instrument
errors. Grade each criterion against exact raw logs, receipts, file hashes,
toolchain, destination, durations, skips and process cleanup. An invalid fixture
cannot support a view acceptance claim. Any implementation/interface change
requires new frozen bytes and review before dependent execution.

Current repository entry points, to be used only after separate timing authority,
are `make ios-test` for the Mac Foundation suite and `make ios-test-sim` with an
explicit validated installed `IOS_SIM` destination for actual Xcode unit/UI
tests. The latter generates the ignored Xcode project and tests both bundles.
Focused recovery selectors may precede that broader gate. `cd ios &&
./build.sh build` is simulator compile-only evidence, not a rendered acceptance
result. No command or destination is reported as run here.

Normal commit hooks remain mandatory and cannot be bypassed. The current
menubar Swift hook selects only `menubar/*.swift`, so an iOS-only commit does
not automatically establish UIKit or desktop test success. Build/simulator
timing must be separately serialized with root and Claude before execution;
prior Mission 615/637 releases and unsuccessful live-lane announcements do not
prove that a native/iOS slot is free. Use the approved
`COMMANDEM_HOOK_DRYRUN=1` commit/land behavior to preserve installed runtime.
Pin unowned files around Xcode generation and package resolution; generated
projects, signing state, build products and dependency side effects must not
become source changes. Preserve other lanes without stash, reset or cleanup.

After accepted source, a separate serialized window may update only the
selected Mission 608 note and append one causal evidence comment. Original
task states, status, canonical design and prior records remain. No such roadmap
action is authorized by this source-only design.

## Original source-only confidence and unresolved boundaries

The following paragraphs retain the original source-only assessment and hashes.
Later instrument and baseline results are recorded below with their own frozen
sources; the original statements are not current corrected-product verdicts.

Confidence is high in the static first-read and hidden-refresh mechanisms and
the persist-before-read uncertainty because they are visible in the unchanged
source. Runtime operation guards, receipt handling, fixture calibration, actual
pixels and accessibility-size reachability remain unverified until their named
gates run. Authored code is not evidence that those criteria pass.

The source-only independent review verified the frozen Foundation receipt
refinement, its authored unit controls, the fixture calibration controls, the
two view readiness guards, and the Package whitelist boundary. This is static
review only: all runtime criteria, compiler checks, tests, builds, simulator
samples, hooks and landing remain **NOT RUN** for this slice.

Independent byte comparisons also verified the one-identifier view correction
and the test's assertion-order change plus separate selector positive control.
Sequential source assembly is exactly the frozen Foundation model followed by
the frozen DEBUG fixture; its SHA-256 is
`8ecd594e824f588280f4e209f4565592d26524332186e63e9afd26563e035ad9`.
These static comparisons do not prove the selector appears on a running screen.
The actual positive control and calibration must pass before interpreting C1/C2.

This slice cannot establish signed physical-device read/post/read behavior,
live private-repository delivery, migration certification, all-width or full
screen-reader acceptance, human task finding, whole-app network confinement,
or broad CLI/desktop/mobile parity. Mission 608 Task 9 stays open. Mission 637's
human Task 5 and 22 inherited full-freshness failures remain unchanged. No
installation, restart, deployment, publication, provider, research, study,
installed CLI replacement or cleanup is performed by this work.

## Invalid initial sample and instrument-only correction

The first focused model run selected Swiftly 6.1.2 against Xcode 27's macOS
SDK and failed before any test case, with unsupported `-target-arch-variant`
and cascading module errors. That run is retained as invalid infrastructure
evidence. A separately reviewed child-only XcodeDefault selection used Swift
6.4; all 25 named model controls passed without failures or skips. These
model controls do not certify publisher delivery, current rendered input,
request headers, or actual View completion.

The first app-process control sample compiled the app and UI targets, then
failed to find `comments.local.fixture.ledger`. Its result bundle reports
zero passed, four failed and zero skipped: three missing-ledger assertions
and a fourth canceled control after the owned run was stopped. The planned
C1/C2 samples never executed. Raw logs, result bundle, case details, AX
hierarchies and recordings remain retained; this is not product RED evidence.

Three actual AX hierarchies convict the instrument mechanism: the footer
contains the complete expected mode/calibration/runtime ledger, but its
identifier is `comments.local.thread`, duplicating the CollectionView. The
outer thread identifier was applied after `safeAreaInset`, encompassing the
inserted footer. Moving that existing identifier before the inset confines
it to the List and preserves the footer's own identifier. This changes no
Thread rendering, read/post handling, reducer, transport, selectors, or
acceptance criteria. Its runtime effect remains unverified until a fresh
reviewed sample passes all four original controls with actual named PNG and
ledger attachments, before either C1/C2 semantic failure sample is allowed.

Exported files named UI Snapshot are AX archives, not pixel screenshots.
Custom keep-always PNG/ledger attachments were not reached in the invalid
sample. No retrospective hierarchy or recording is substituted for a
qualified planned baseline. The owned simulator is confirmed shut down and
the native window was released; no production installation or restart ran.

A separate source review also found that a later valid real post in the same
scope clears warning state for an earlier uncertain attempt. Its current
receipt confirms only the later operation. The existing design specifies
GET preservation but leaves later-POST treatment unstated. Before accepting
Stage B, define and test the earlier-attempt disclosure policy and require a
View-completion witness for preservation checks; transport counters alone
precede View mutation. This finding does not authorize corrective wiring or
change the frozen Stage A sample criteria.

The C1-only partition leaves this finding unresolved. In the unused reducer,
`completePost(B)` can clear older same-scope A uncertainty, and one of the
25 original tests encodes that behavior. A successful B receipt cannot confirm
A. Retain the historical prospective policy, but do not activate or certify
this model as broader recovery.

## Missed loading observation and held-response correction

This section preserves the historical instrument proposal and its then-current
qualification limits. Its later accepted sample is recorded in the next section.

The corrected four-control sample on 2026-10-06 passed all four selected UI
cases with no failures or skips. Actual PNGs and the strict 13-key app-process
ledgers qualify the two calibration negatives, the existing read-error
selector positive control, and the verified-empty opposite. Only the large
text size was delivered. The 25 Foundation controls also passed. These are
historical results for the preceding source freeze, not results for this
correction or evidence that the recovery reducer is wired into the View.

The first attachment exporter failed with a file-move collision after parallel
result-tool calls against the completed bundle. Concurrency is a plausible
cause, not a convicted one. A separately authorized single serialized export
from a hash-matching private copy recovered the four PNGs and ledgers; original
bundle, logs, failed exporter and all earlier invalid samples remain retained.
Subsequent result-tool inspection must use serialized calls on private copies.

The next C1 sample was invalid before either product assertion. Its first
failure was the pending-read check: the observed ledger had runtime GET 1 and
completed 1 when the test required completed 0. The loading assertion and the
false-empty assertion were never reached; C2 did not run. The owned run was
stopped, its original interrupted bundle retained without extraction or repair,
and the simulator and native window were released.

Source and trace review identify an uncoordinated observation interval. The
fixture scheduled its initial 503 after three seconds, while the runner first
looked up the thread, ledger, case and calibration state. Those lookups reached
the terminal ledger after the interval. Exact request and callback timestamps
were not recorded, and this does not prove that loading never rendered. A
longer guessed delay cannot establish a stable observation boundary.

The correction is an opt-in Stage A instrument. In DEBUG demo mode, and only
for C1's validated first runtime GET in the initial-failure script, it holds
the original 503 response until the runner observes loading and explicitly
releases that exact request. Eligibility comes from the store's validated
script decision, not from a status or request counter alone. Default controls,
calibration, other modes, later reads and posts retain their scripts. The
production reducer prefix, View load/post/catch handlers, API, Models and
Package wiring remain byte-for-byte unchanged.

A Foundation-only DEBUG gate lives outside the iOS fixture fence so the
existing Mac test target can exercise it. It generates an opaque immutable
ticket, retains at most one pending callback, and allows one matching release,
cancellation or expiry to retire that callback. An old or losing action cannot
affect a successor. Effects run outside the gate, store and protocol locks.
Registration and protocol ticket publication are atomic against stopLoading;
the footer action captures the particular ticket that it renders.

Release continues through the original URLProtocol response, actual API status
handling and unchanged catch. Cancellation before the protocol claims delivery
invalidates the exact held request, including cancellation after the gate chose
release. Once protocol delivery has been claimed, subsequent cancellation can
still race URLSession consumption; the rendered-error witness is therefore
required. A gate release decision alone is not delivery proof.

The 12-second watchdog is an invalidity ceiling, not a treatment delay. Expiry
retires only its exact ticket, increments the existing invalid counter once,
and terminally fails the actual live protocol/API request outside locks. It
must never emit the authored 503 or increment completed. The API's existing
15-second request timeout remains unchanged. There is no measured three-second
margin: request and gate clocks can start at different times and scheduling
can be delayed. An earlier API timeout or cancellation also invalidates the
sample. No new field is added to the 13-key ledger.

Before a fresh runtime sample, freeze all six source hashes and the new
instrument/semantic assertion locations, and complete independent static
review. Under a separately coordinated window, run the focused Foundation
controls, including release-once, capacity-one, cancellation, expiry, stale
ticket and callback re-entry opposites. The four unchanged UI controls must
then qualify on the new freeze before either semantic sample.

C1 must observe the healthy pending GET 1 / POST 0 / completed 0 / invalid 0
ledger with dynamicType large, assert actual Loading comments… and retain its
PNG plus ledger before
tapping the separate DEBUG footer release control. After release it must
observe completed 1 / invalid 0 and the existing read-error selector with the
actual label `Server returned 503.` before the terminal PNG and unchanged
false-empty assertion. completed increments before URLProtocolDidFinishLoading,
so the counter alone cannot prove that the awaited API call, catch or render
finished. Missing loading, release, actual rendered error, treatment evidence,
or a deadline/cancellation/pin failure is INVALID, never semantic RED. Keep
the original retry and draft assertions after the authentic product assertion.

This correction is source authoring only until its fresh gates run. Held-read
XCTest quiescence, capture/release timing, protocol cancellation behavior and
the resulting C1/C2 product failures remain unqualified. Stage B stays unwired,
the earlier uncertain-write policy finding stays open, and original Mission
608 Task 9 and the whole Mission remain open. No compiler, test, simulator,
hook, commit, land, roadmap, installation, provider or study action is granted
by this authoring approval.

## Accepted Stage A baseline and C1-only source correction

The accepted baseline verdict is
[initial-red-baseline-2-qualified-verdict.json](/private/tmp/commandem-608-mobile-recovery-evidence/initial-red-baseline-2-qualified-verdict.json),
SHA-256 `d69e4710341786b720290c45815066660a83bf6b6364aa961ace516a0e4966e4`.
Peer acceptance is `1791333890938601000-1`. This is evidence for the unchanged
Stage A View at parent `532e25428198199df4a8a505bed0405b80690f71`, not the
new C1 product source or an integrated current-main certificate.

| Sample | Accepted result and limit |
|---|---|
| Focused Foundation | Exactly 31 named methods PASS, 0 FAIL, 0 SKIP; natural exit 0. These comprise the original 25 model/presentation methods and six held-read gate methods; they do not qualify the unused model's known uncertainty policy. |
| Four UI controls | Exactly four PASS, 0 FAIL, 0 SKIP; natural exit 0. Actual PNGs and strict 13-key ledgers distinguish the rejected always-success and GET-only calibration controls, the original 503 selector positive control, and the successful-empty opposite. |
| One C1 baseline | Exactly one FAIL, 0 PASS, 0 SKIP, 0 expected failures; natural exit 65. The first and sole assertion failure is unchanged semantic line 43. Earlier instrument guards passed. |

C1's actual Loading PNG and ledger show healthy calibration, runtime GET 1,
POST 0, completed 0, invalid 0 and dynamicType large. The runner then directly
tapped the exact rendered held-read release control. Before assertion 43, the
original API/catch rendered the selector with exact label `Server returned 503.`;
the terminal PNG shows that error alongside `No local comments yet.`, with
completed 1 and invalid 0. This convicts the nil-response Thread fallthrough.
The later Retry and draft assertions were not reached. C2 remains **NOT RUN**.

The verdict binds the raw log, result, lease, summary, case details, manifest,
both PNG/ledger pairs, controls verdict, Freeze 3 and run plan. The C1 raw log
SHA-256 is `09ce7c252d9e712685ee403f39518bf765f9405029c54550a1cf82cb42553a5b`.
The four-controls verdict SHA-256 is
`8c0d667f1bd5b756873ed0041cdd0238f4f2f78815b07143eb9d86edb375646b`.
Extraction was serialized on hash-matching private copies. The original
controls bundle's 55 files and C1 bundle's 1269 files remain exact by hash and
size; the C1 review copy gained only the result tool's `database.sqlite3` cache.

Exact baseline source copies are retained under
[/private/tmp/commandem-608-mobile-recovery-evidence/BASELINE-SOURCE-FREEZE-3-COPY-1](/private/tmp/commandem-608-mobile-recovery-evidence/BASELINE-SOURCE-FREEZE-3-COPY-1).
The six-path copy receipt
[BASELINE-SOURCE-FREEZE-3-COPY-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/BASELINE-SOURCE-FREEZE-3-COPY-1.json)
has SHA-256 `4d9cbd537d08e8c17bf4847862022f09b28eefd2b98851cd43b13942181119ae`
and binds Freeze 3 SHA-256
`3e5a29b6c3a4f42be7ab1b98d1c3feeae85e5562af3487898714e491a6db2fcc`.
All historical invalid samples, interrupted unextracted bundle, failed exporter
and preparation negatives remain retained; no accepted result replaces them.

Two private preparation failures are also retained. The post-run preservation
checker compared inventory `{sha256, bytes}` values with plain SHA strings;
the corrected comparison confirmed all 1269 files, without a native/test/source
rerun. The later authoring preflight stripped leading porcelain status space,
misparsing `ios/Package.swift` as `os/Package.swift`; the raw-path recheck passed
before mutation. Their receipts are
[C1-ROOT-PRESERVATION-CHECKER-PREPARATION-NEGATIVE-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-ROOT-PRESERVATION-CHECKER-PREPARATION-NEGATIVE-1.json)
and [C1-AUTHORING-PREFLIGHT-PREPARATION-NEGATIVE-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-AUTHORING-PREFLIGHT-PREPARATION-NEGATIVE-1.json).
These are preparation negatives, not product failures or file-mutation verdicts.

The owned native/iOS window was separately released. The release verification
[NATIVE-RESOURCE-RELEASE-VERIFICATION-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/NATIVE-RESOURCE-RELEASE-VERIFICATION-1.json),
SHA-256 `3c7a040a420647c623e7136ad178fd38cb66d068c069e891a2cafa2aa307c6ce`,
records empty owned groups, the exact owned simulator Shutdown, and separate
process/job/marker observations. Release is not inferred from process exit
alone and does not grant another native window.

### Authorized bounded change

The pre-edit proposal
[C1-READ-RECOVERY-PROPOSAL-1.md](/private/tmp/commandem-608-mobile-recovery-evidence/C1-READ-RECOVERY-PROPOSAL-1.md)
has SHA-256 `7f24bd1bb0ad38674f4cf662a4e7fe013cf1884438926774bb1595538e1d32ac`.
Fresh source-only ACK `1791334112444908000-1` authorizes only
`LocalCommentsView` in `ios/Sources/RoadmapView.swift` and this design document.
The reused registered workbench is now at parent
`9c4febd66fe9a351432159e24a83574e8152d2d2`, with all six baseline
source pins preserved before thaw and a new 3140-path unowned snapshot in
[C1-PRODUCT-UNOWNED-PARENT-BASELINE-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-PRODUCT-UNOWNED-PARENT-BASELINE-1.json).
No new file is authorized. The recovery helper, its Foundation tests, UI tests
and Package whitelist remain exactly frozen. Mission 615, Claude's Mission 667
and frozen Mission 610 remain outside this partition.

The C1 correction keeps the existing response, draft, typed GET/POST API and
original 503 catch/selector. Thread empty copy requires a nonnil existing
accepted response. A finished initial read without a response instead shows
fixed `Comments are unavailable. Retry to check this thread.` copy and a
dedicated `comments.local.retry` action. Retry calls only the existing GET
`load()` path; it never posts or writes draft bytes. Draft editing remains
available. Original POST body, response, receipt and draft-consumption behavior
otherwise remain unchanged.

A separate view-local `readInFlight` gate claims entry before the first await
and releases it on every exit from that read path. It must not use
`guard !loading` for startup, because loading initially is true. Read and Post
entry exclude a competing active operation; Post also excludes initial loading
with nil response so it cannot skip the startup GET and strand the View.
Retry/Post are disabled while a read or post is active. This is safety for the
new asynchronous Retry action, not evidence that the baseline convicted
multiple-click incidence. The second GET's 120ms default delay does not deterministically
prove competing-start behavior, and the 31 unwired Foundation methods do not
certify the View's new entry gate. There is no automatic retry, new transport
flag/schema, endpoint change, or partial/full reducer activation.

### Future verification and packaging limits

This correction is source authoring only. Two independent source reviews and
new exact source/preservation bindings precede any separately granted native
or iOS timing. Under that fresh authority, the four unchanged UI controls must
again fully PASS without skips, with serial private-copy extraction and actual
pixel/strict-ledger/context qualification. The unchanged C1 must then fully
PASS: original pending Loading and released 503 guards; false-empty absent;
unavailable/Retry visible and hittable; a successful second GET; true empty
visible; exact composer draft retained; read error gone; GET 2 / POST 0 /
invalid 0. Passing only assertion 43 does not qualify recovery. Earlier guard,
expiry, cancellation, acquisition, extraction, source, preservation or cleanup
failure remains INVALID and stops dependent work; retain the accepted old RED.

Only one arm64 iOS 27 simulator at large text was sampled. This is not physical
device or larger accessibility-text acceptance, runtime watchdog/cancellation
or XCTest-quiescence certification, or a current-main runtime certificate.
Broader Stage B stays **UNWIRED**; C2, origin/lifetime ownership, stale-refresh
disclosure, POST uncertainty and draft ABA safety remain unresolved. Original
Task 9 and the whole Mission stay open.

The unused full reducer and 25 original tests are explicitly **HELD/UNLANDED**
with the older-A/later-B uncertainty contradiction. Before packaging or land,
obtain a separate exact grant for a minimal fixture/gate-only extraction or a
correction; this C1 authoring grant authorizes neither choice. Normal mandatory
hooks, source acceptance, commit and land also require their own coordinated
authority. No compiler, test, build, Go/TOML, native hook, install, restart,
deployment, provider or study action is granted by this document edit.

## Minimal fixture/gate packaging, source only

The new source-only packaging ACK `1791334963618783000-1` accepts
[C1-MINIMAL-FIXTURE-PACKAGING-PROPOSAL-1.md](/private/tmp/commandem-608-mobile-recovery-evidence/C1-MINIMAL-FIXTURE-PACKAGING-PROPOSAL-1.md),
SHA-256 `cb126ecff6a7a72ce137ec7d48c5b4ebc7a12f6ac3254645a51aecd92079bc20`.
It authorizes only the existing recovery helper, its Foundation test file and
this design. The C1 View, UI tests and Package whitelist remain frozen. The
parent remains `9c4febd66fe9a351432159e24a83574e8152d2d2`; the pre-edit receipt
[C1-PACKAGING-AUTHORING-PREFLIGHT-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-PACKAGING-AUTHORING-PREFLIGHT-1.json)
has SHA-256 `65c562472cbc05a8e29a8e3ad7cba0071619beba6522301844702ababdcc7c69`.

The unshipped broader reducer/presentation prefix and its paired 25 tests are
removed from active source. Their exact original files and the known older-A /
later-B policy flaw remain in the immutable six-path baseline archive. This is
removal of unused future code, not a correction or qualification of that
policy. Historical Foundation acceptance stays **31 PASS**; deleted controls
are not relabeled as newly passed coverage.

The helper keeps its Foundation import and the complete original DEBUG gate
and DEBUG iOS fixture. The test file keeps its imports, existing empty XCTest
case shell and complete six-gate control extension and helpers. The retained
segments are exact:

| Segment | Bytes | SHA-256 |
|---|---:|---|
| Loading-witness gate | 2303 | `45e860639e74eb8603017a730d1e65edd67136630d6d4ea8a8ad2ae01575e7b6` |
| Complete DEBUG iOS fixture | 29388 | `083b71f24cca83132672dcd185247fa9dcc652baf3c4b723f8393e8c7fc7eb7a` |
| Six-gate control extension/helpers | 7206 | `c84e4fe46a737f0494fb276c76e89c53e9f153dc57202cd121673632b6bfbc60` |

No retained segment refers to a removed model or presentation symbol. The
existing API/Models dependency and Package whitelist suffice; no new source
path or dependency is added. Calibration, transport scripts, 120ms default
delay, ledger, held ticket, release, cancellation and watchdog remain unchanged.
There is no broad reducer activation, POST-policy correction, scope migration,
or lifecycle change.

Fresh future Foundation acceptance must name exactly these six controls:

- `testLoadingWitnessGateHoldsUntilExplicitReleaseAndReleasesOnce`
- `testLoadingWitnessGateCancellationNeverDelivers`
- `testLoadingWitnessGateExpiryNeverDelivers`
- `testLoadingWitnessGateRejectsSecondPendingRegistration`
- `testLoadingWitnessGateOldTicketCannotResolveNewPendingRead`
- `testLoadingWitnessGateCallbacksCanReenterGate`

Those results remain **NOT RUN** on the packaged source. New final source and
preservation bindings, independent reviews and a new bounded native/iOS grant
must precede six controls, four freshly qualified unchanged UI controls, then
the whole unchanged C1 recovery test. Passing a driver or merely compiling is
insufficient. Normal source gates, commit/land and roadmap windows remain
separate; no installation or other timing grant carries over.

At this three-path freeze, one further pre-land packaging boundary remained:
the still-frozen UI file contained 12 test methods, of which this slice qualifies only C1 and four
controls. The other seven methods cover prospective stale-refresh, readability,
accessibility/Refresh reachability and POST receipt/uncertainty behavior. They
remain **NOT RUN and unaccepted**. Some expect selectors such as
`comments.local.refresh` or `comments.local.post.warning` absent from this
C1-only View. The ordinary project scheme includes the UI test target, so
selected five-case evidence cannot certify that entire file. This grant does
not permit changing it. Resolve its scope separately before source acceptance;
do not silently treat prospective tests as shipped or passed coverage.

Original Task 9 and whole Mission 608 remain open. C2 and broader Stage B,
origin/lifetime safety, uncertain writes, draft ABA, physical devices, larger
accessibility text and runtime watchdog/cancellation quiescence remain outside
the proven C1 baseline. Mission 615, Claude's Mission 667 and frozen Mission 610
remain untouched.

## Five-case UI packaging, source only

Source-only ACK `1791335839593357000-1` resolves the UI packaging boundary
above. It authorizes only the existing new UI test file and this design. The
seven contiguous prospective UI methods were unlanded and unrun. They expected
broader stale-refresh, readability, accessibility/Refresh reachability and POST
receipt/uncertainty features absent from this C1-only View. Their removal from
active source is not a measured product fix, hidden runtime failure, or PASS.
All seven remain in the exact immutable baseline archive, and their broader
requirements remain prospective and unimplemented.

The current file contains exactly five cases: C1 recovery, the original 503
selector positive control, successful empty content, and the two rejected
calibration controls. All five complete method bodies, assertions, waits,
timeouts, selectors and captures remain byte-for-byte identical to the archived
baseline. Setup, teardown and every shared helper remain exact. C1's first
semantic assertion remains at line 43. The only documentary exception replaces
the original two header comment lines, with the same line count, to distinguish
the accepted baseline RED from future corrected recovery acceptance.

That exception was recorded before editing in
[C1-UI-PACKAGING-HEADER-CRITERIA-ADDENDUM-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-UI-PACKAGING-HEADER-CRITERIA-ADDENDUM-1.json),
SHA-256 `32855c77d360e45262881a9fbf5eed71ff8344a06934043d7c0deeb9850be0ac`.
The fresh parent/ownership/six-pin/3140-unowned-path preflight is
[C1-UI-PACKAGING-AUTHORING-PREFLIGHT-1.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-UI-PACKAGING-AUTHORING-PREFLIGHT-1.json),
SHA-256 `ce83f4343a239b2afb68df2d8fa2aa32545142665b8e6d6346fd63c91772e844`.

| Retained UI boundary | Bytes | SHA-256 |
|---|---:|---|
| Prefix after the exact two-line documentary replacement | 3712 | `afaa9b409a0b0dd33262013327da357470b0fbd6c7e1ca1be64197b415764723` |
| Unchanged suffix, including both calibration controls and all shared helpers | 10977 | `4dc9bf29b954b05c85cfbf05f1aba06afce38f8c510ddf1286ea824805007859` |
| Current five-case file | 14689 | `e24cf6d3b184b69215f9cf196f11467bec4c64271d69c827efe8a8dd50ef79e8` |

The original prefix was 3715 bytes, SHA-256
`3d4670c715082def805487841e490b565a4826e2d1bcf9574dfc4b4b3830050e`.
The new file must equal that prefix with only the authorized two-line comment
replacement, followed by the unchanged suffix. It does not claim equality to
the entire old prefix. View, fixture/gate, Foundation tests and Package pins
remain frozen throughout this two-path edit.

The final packaged source is still **NOT RUN** and unaccepted. Fresh six-path
freeze and independent full-source reviews precede a separately coordinated
native/iOS window. Future acceptance is exactly six named Foundation gate
controls, then four freshly qualified UI controls, then the whole unchanged C1
test with one PASS, natural exit 0 and no failures or skips. C1 must get beyond
line 43 and prove the actual second GET succeeds, verified empty renders, the
exact draft remains, the read error clears, and runtime GET 2 / POST 0 /
completed 2 / invalid 0. The original valid baseline RED and every earlier
invalid result remain immutable. A helper's successful exit or a partial C1
assertion is not product acceptance.

This source edit grants no compiler, test, native/iOS/Go/TOML gate, hook,
commit, land, installation, restart or deployment. Original Task 9 and whole
Mission 608 remain open. Broader Stage B, C2, larger accessibility text,
readability, uncertain POST and draft ABA, origin/lifecycle ownership and
physical-device acceptance remain unqualified. Mission 615, Claude's entire
Mission 667 and frozen Mission 610 remain untouched.

## Verified packaged C1 runtime; source acceptance pending

Grant `1791338383922371000-1` authorized one sequential six-gate, four-control,
whole-C1 window at parent `f5b6cc7860ef526b8c9f408c1f39158894cf0d89`.
The final runtime freeze is
[C1-PACKAGED-FINAL-SOURCE-FREEZE-2.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-PACKAGED-FINAL-SOURCE-FREEZE-2.json),
SHA-256 `78777a26aa97166b2295355097caf940878c8ca59a9d30ca1809a709cafd3e46`.
The five implementation/test/Package files stayed exact throughout; this later
documentary update does not change tested product bytes or rebind that run.

| Packaged sample | Measured outcome | Qualified verdict SHA-256 |
|---|---|---|
| Six Foundation gate controls | 6 PASS, 0 FAIL, 0 SKIP; natural child exit 0 and separately observed wrapper exit 0; 7.688 seconds | `1f2cfd99bae00d5f86afad51bb8350e74f0e5bf050c75f9b4fedc96f4b92a518` |
| Four unchanged UI controls | 4 PASS, 0 FAIL, 0 SKIP; natural child and wrapper exit 0; 106.668 seconds | `9d238423ea3602974547d2495906497397759fe6beda830318e81c75cb1fa3ee` |
| One whole unchanged C1 | 1 PASS, 0 FAIL, 0 SKIP, 0 expected failures; natural child and wrapper exit 0; 57.324 seconds, case 31.822 seconds | `68d7d15d4a797e3945dc0fa8fbc54026b597ef675e319d9a616fffd057370d16` |

The verdict files are `foundation-fixture-packaging-1-qualified-verdict.json`,
`controls-c1-recovery-1-qualified-verdict.json` and
`initial-green-c1-recovery-1-qualified-verdict.json` under the private evidence
root. The C1 raw log SHA-256 is
`7402387356dbcd8c2dcf7e8e9ee88188ebb28e6eb5de972763ec8d77210d55aa`.

Both healthy and deliberately faulty transports discriminated on the packaged
source. Four named actual PNGs and paired strict 13-key ledgers establish the
original rendered 503, the successful empty opposite, and the rejected
always-success and GET-only calibration treatments. The 503 control's scrolled
viewport shows the original error, not the Retry section; Retry acceptance
comes from the complete C1 case rather than that control image.

C1 reached all unchanged assertions through line 54, beyond the original
failure at line 43. Three chronological actual PNG/ledger pairs show:

- Held `Loading comments…` with healthy calibration, runtime GET 1 / POST 0 /
  completed 0 / invalid 0, before the exact rendered ticket release.
- The original `Server returned 503.` together with unavailable copy and Retry,
  with no false empty result, GET 1 / completed 1 / invalid 0.
- A real Retry reaching GET 2 / POST 0 / completed 2 / invalid 0, verified empty
  content and the exact `Draft preserved by read retry` composer value.

All ledgers report the delivered `large` text category. The final keyboard
frame obscures lower controls: no Post reachability is claimed. The unchanged
read-error absence assertion at line 52 and whole-case PASS support error
clearance; no claim substitutes counters for catch/render completion.
Two independent raw/context/preservation audits and independent actual pixel
and ledger review found no blocker; the root separately inspected all pixels.

Extraction used complete hash-matching private copies, with seven and four
serial result-tool calls. All 55 control and 45 C1 original files remain exact
by path, SHA and size; copies gained only `database.sqlite3`. Unexecuted private
extraction drafts exposed lease-before-wait and preservation-stop gaps; they
remain retained. The reviewed final helper records known child identity before
guarded lease/wait/IO, stops on failure, and uses private copy/file modes. This
is actual successful extraction plus static failure-path review, not a real
signal, timeout, IO-failure, fsync or automatic-cleanup certificate.

Native resources were separately released at 2026-10-07 02:26:52 UTC.
[C1-PACKAGED-NATIVE-RESOURCE-RELEASE-2.json](/private/tmp/commandem-608-mobile-recovery-evidence/C1-PACKAGED-NATIVE-RESOURCE-RELEASE-2.json),
SHA-256 `afec831d25b42ad7ca2535cc810513071fe69b372f1336d1ee9182f748464446`,
records directly observed empty leased process groups and exact owned simulator
Shutdown/available, with separate quiet job/marker/native observations. The
first release wrapper stopped on a nonzero shutdown command; its per-command
raw output was not retained and is unavailable. That negative remains recorded;
no shutdown, termination, test or extraction was repeated. Fresh read-only
observations establish release instead of inferring it from the failed command.
The initial restricted-PATH coordination lookup failure is likewise retained;
only its invocation was corrected to the existing absolute binary before START.

The sampled scope is one arm64 iOS 27 simulator, large text, and a controlled
DEBUG fixture viewport. Six gate tests do not qualify live competing-entry,
watchdog/cancellation or XCTest quiescence. C2, stale-refresh disclosure,
readability/accessibility XXXL, origin/lifetime ownership, POST uncertainty,
draft ABA and physical-device acceptance remain unqualified. The broader
reducer/25 tests and seven prospective UI cases remain archived and unlanded;
they are not relabeled as passed. The original valid baseline RED and all
invalid/preparation negatives remain immutable. Original Task 9 and whole
Mission 608 remain open; normal source gates and the bounded roadmap record
are still pending. No production installation, restart, provider/study run,
deployment or push was performed by this lane.


## C1 acceptance and C2 terminal-read instrument, source only

The C1 source and record SHAs in the current status above complete only the
initial-read recovery slice. The record preserves Task 9 open, Mission `now`,
11 of 12 tasks done, and every previous task and comment. The original index
lock refusal and the later successful commit's initial nonempty-group wrapper
result remain retained negatives; the lock disappeared and the exact group
ended naturally before acceptance continued. No lock deletion, silent replay,
installation, provider run, or broad Task 9 closure follows from those results.
The earlier runtime section remains a certificate for its exact sampled source
and simulator context, not for arbitrary later main revisions.

C2's new source-only parent is the accepted C1 record
`87ccb9271a0504205bc45408694d56ddd1b82414`. Reuse the existing
`codex-637-local-starters` workbench and previous owned simulator/cache when a
fresh timing window is granted. Coordination record `1791342705099688000-1`
authorizes only these four existing files: `ios/Sources/RoadmapView.swift`,
`ios/Sources/LocalCommentsRecovery.swift`,
`ios/UITests/LocalCommentsRecoveryUITests.swift`, and this design. It grants no
compiler, test, native/iOS, generator, simulator, extraction, source hook,
commit/land, Go, TOML, installation, provider, or research execution.

### Cause and independently observed terminal outcome

The existing catch writes a read error only when `response == nil`. After a
successful history read, a caught failed refresh retains the response and
suppresses that warning. This mechanism is established by source inspection;
the visible missed-warning hypothesis is **UNMEASURED**. The transport fixture's
`completed` count advances before the resumed API/catch/defer. Its GET2 and
completed2 alone cannot prove that the view handled the injected failure.

The bounded DEBUG iOS instrument claims an opaque accepted-read ticket only
after the existing guards and both busy flags are set. Actual success, actual
caught `APIError.status(503)`, or another actual caught failure classifies a
local outcome. The captured fixture finishes that same ticket in the existing
defer after both busy flags clear. Observer refusal never refuses product
work. No task, await, request, retry, arbitrary error string, draft, body, URL,
credential, or target identity is added to the observation path.

The main-actor fixture permanently invalidates evidence on overlap, unready or
unclassified completion, foreign/stale/duplicate ticket, or ordinal overflow.
Its separate accessibility Text has identifier
`comments.local.fixture.read-handler` and identical label/value with exactly
five keys, for example:

`schema=1;acceptedRead=2;terminalRead=2;outcome=status503;invalid=0`

The existing thirteen-key transport ledger, calibration, protocol script,
production catch/POST/API behavior, pure Foundation gate, entire C1 case, both
calibration case bodies, and existing shared test helpers remain unchanged.
Static source review is distinct from Swift compilation or runtime acceptance.

### Written-first three-sample and viewport contract

The private evidence root retains the exact accepted-read API contract
`C2-TERMINAL-READ-WITNESS-API-CONTRACT-1.json`, SHA-256
`dec83baf0629ddcff4b39d6b2530f40dafab1e10ec01284c0508044c038b3eb3`.
The UI contract `C2-UI-TEST-CONTRACT-PROPOSAL-2.json` has SHA-256
`0fff3916355b806365a08dd8c16523cd6031c32bd17c143ca63bae13a6b3fb07`;
written-first `C2-RETAINED-READ-PREREGISTRATION-3.md` has SHA-256
`a9bcf76f692981da626f6ea606cca6d81be1315d5ff30ae3ad8b4d62b6847e42`.
Criteria 3 preserves all criteria 2 bytes as its prefix. Independent planning
review found that the preceding variable viewport threshold lacked transport
between separate one-leaf processes. That unexecuted plan is retained; fixed
128-point reservation replaces it before UI source edits, without new runner
inputs, shared cross-process state, fallback, or a runtime success claim.

Exactly three future one-leaf samples are proposed, serially and only under a
fresh reviewed native/iOS timing grant:

1. The strengthened existing initial-503 positive must show the original exact
   `Server returned 503.` warning, GET1/completed1, and handler1/status503.
2. The strengthened existing verified-empty opposite must show true empty,
   GET1/completed1, handler1/success, and no error or Retry.
3. The focused retained-history baseline must show initial history and
   handler1/success, then one genuine existing pull, GET2/completed2, actual
   handler2/status503, and exact retained history and draft. After all instrument
   guards and bound captures, its sole cause-specific assertion is the archived
   existing `comments.local.read.error` existence assertion. No prospective
   stale-warning, post-warning, Retry, or Refresh tail is restored.

All three use the same exact synthetic draft, healthy calibration, delivered
large type, zero runtime POST, and invalid0 in both independent witnesses.
New C2-only helpers strictly parse both exact keysets, require matching
accessibility label/value, and bracket each gesture and capture with unchanged
full checkpoints. Transport completion cannot substitute for handler outcome.

The keyboard must actually be present first. Exactly one existing upward List
gesture is proposed to dismiss it; a bounded predicate then requires actual
absence within two seconds, unchanged draft, and unchanged full checkpoints.
Its effectiveness is **UNKNOWN / NOT RUN**. Failure stops as an invalid
instrument; no alternate focus, key, tap, dismissal gesture, or product keyboard
behavior is introduced. C2 must meet this prerequisite before its genuine pull.

Independently align each sample using fresh draft/Post frames, the actual
window/List/navigation intersection, and both evidence-footer frames. Reserve
at least **128 screen-coordinate points below Post** with eight-point margins,
keyboard absent, both anchors visible/hittable, and no warning-selector anchor.
The positive's actual full error and guidance extent plus 16 points must fit
within that same fixed budget; otherwise stop **INVALID**, without enlargement.
Longer retained history must independently meet the identical geometry.
Bounded navigation must not issue another request. Geometry alone is not a
pixel certificate: root and an independent reviewer must inspect the named
actual screenshots with both strict witnesses and auxiliary frame evidence.
Separate terminal history/composer captures must retain identical handler2/
status503 and all thirteen transport fields without another request.

Only both qualified differing controls plus those C2 prerequisites and one
failure at the original warning assertion can convict the missed-disclosure
hypothesis. Any earlier keyboard, geometry, schema, outcome, preservation,
request-count, or capture failure is **INVALID_INSTRUMENT / NOT_CONVICTED**.
A C2 PASS refutes the sampled hypothesis. No sample has executed in this phase.
No production disclosure/recovery correction is authorized before qualified
RED. A later separately scoped correction must prove replacement history on
GET3, cleared read failure, distinct GET4 verified-empty, preserved draft, and
zero POST. POST uncertainty, origin/lifetime ownership, draft ABA, broad
accessibility/readability, physical devices, and whole Task 9 remain open.


### Pre-run correction of visibility-budget accounting

Root static review found a concrete defect in the first unexecuted UI draft:
each target reveal could spend a separate eight-up/eight-down budget, alongside
another composer-alignment budget. Its blind direction scans also lacked a
geometric cause. That draft (`de7bdb20`) and its narrower static CLEAR review
are retained as **HELD negatives**, not final source acceptance or runtime
proof. Correct only the instrument before any sample.

Latest written-first `C2-RETAINED-READ-PREREGISTRATION-4.md`, SHA-256
`27ed576b50a8486aae0f59a80aa8d44260bc8858567edf344bfff06c0696a9a2`,
preserves all criteria 3 bytes and appends this correction. Latest UI contract
`C2-UI-TEST-CONTRACT-PROPOSAL-3.json` has SHA-256
`dbf3b2e4ed9f15f39e890ca407d6c63870dac3c140c9dd03e5e474cf5de5b53f`.
Each approved case initializes one shared visibility budget exactly once. All
history, draft and composer visibility calls together may use at most eight
upward and eight downward gestures, counted before action and recorded in the
auxiliary evidence. Only the single witnessed keyboard-dismissal gesture and
the unchanged existing genuine pull helper are separate; no general navigation
escapes the budget.

History or draft reveal uses the actual existing target's frame relative to
the usable rectangle. Composer alignment uses actual draft/Post frames and the
fixed 128-point space requirement. Missing, horizontally clipped, conflicting,
unhittable-contained, or indeterminate geometry stops **INVALID**, with no
blind search, row-order guess, default direction, or warning-selector anchor.
The same three leaves, seven capture bases, strict witnesses, fixed budget,
sole legacy warning assertion, and C1/calibration/shared-helper preservation
remain. Keyboard, geometry feasibility, rendering and C2 still remain **NOT RUN**.


## Composer Done after the invalid keyboard control

The first strengthened initial-503 positive, `c2-initial-status503-positive-1`,
ran once. Its raw log records a prior actual keyboard and one app-target upward
swipe. The keyboard-absence guard at UI392 failed; the actual returned waiter
enum and numerical post-gesture keyboard count were not retained. The sole
leaf failed in 30.092 seconds before composer qualification or the error-selector
assertion. This establishes an invalid dismissal prerequisite, not a gesture
routing, platform, or C2 disclosure defect. The opposite control and C2 baseline
were not started.

Xcode did not exit before the terminal-case deadline. Owned cleanup ended the
child with -15; the separately observed wrapper exited 1, and the bundle was
interrupted. One later diagnostic used a complete private COPY only. Its first
summary child exited 64 because the required top-level `Info.plist` was missing;
the original also lacked that file. The other three extraction steps—tests,
leaf details and attachment export—were **NOT RUN**. All 461 original/COPY file
paths, hashes and sizes matched, with no added COPY files; this does not certify
empty-directory metadata. No pixels were exported or accepted. The original
sample remains ineligible, and every preparation and runtime negative is retained.

The existing composer has no explicit focus-release action. Accepted C1 pixels
also showed keyboard occlusion of lower controls. The next useful source slice
therefore provides an explicit user Done action. One view-owned boolean
`@FocusState` binds only the existing draft TextField. A conditional keyboard
toolbar exposes `Done`, identifier `comments.local.dismiss-keyboard`, only while
that composer is focused. Its synchronous action clears only that focus. Empty
draft must not disable it. It launches no asynchronous work or network request
and does not write the draft, error or busy state. Existing load/post/catch/API,
fixture/calibration, transport and handler witness, pure gate, whole C1 case,
old C2/control methods
and existing test helpers remain byte-exact under the source partition.

Source-only ACK `1791347584972837000-1` and retained START
`1791348133-e7ef2d7632a5` authorize only `ios/Sources/RoadmapView.swift`,
`ios/UITests/LocalCommentsRecoveryUITests.swift` and this design. The before-edit
snapshot is bound to parent `1d4e932bf8b4edf8e52312980a588cea3b209f1e` in
`C2-COMPOSER-DONE-BEFORE-EDIT-MANIFEST-1.json`, SHA-256
`82abc044aa81644ee9c16e165bbb1d7ec9ca11938626c0d8db033c2a8e2d4830`.
Written-first, independently reviewed `C2-COMPOSER-DONE-CRITERIA-3.json` has
SHA-256 `ac8df4a0d0d7b16862e48fff292ddfad760ac2294fc8e07918b9eec4b45d16b1`.
Its earlier criteria remain immutable ambiguity negatives. These records grant
no compiler, runtime, hook, commit/land, TOML or installation action.

The only new leaf is `testComposerDonePreservesDraftWithoutReadOrPost`, proposed
fresh sample `c2-composer-done-preserves-draft-1`. It uses calibrated initial503,
GET1/POST0/completed1 and actual handler1/status503, with unchanged strict 13-key
transport and separate five-key handler evidence. It first observes keyboard
absence and no Done, then focuses an empty composer and requires actual keyboard
plus enabled/hittable Done. It types the existing exact synthetic draft and
taps that exact control once. The two-second wait's actual enum/raw value,
numerical keyboard count/existence, fresh checkpoint, draft and geometry must
be recorded before outcome assertions.

The unchanged allowlisted 22-field raw schema has four ordered phases:
`baseline_unfocused`, `focused_empty_draft_control`, `before_done_tap` and
`after_done_wait`. Actual packet delivery in the retained raw log is required;
attachment creation alone does not prove it. The named before capture is
`composer-done-keyboard-present-before-tap`; the neutral post capture is
`composer-done-post-tap-observation`. Each pairs an actual PNG with transport,
handler and geometry evidence. Known absence uses qualified, unqueried null
properties rather than invented zero frames. Already-emitted raw observations
may survive interrupted bundle finalization, but cannot replace qualified pixels.

A completed wait with actual keyboard absence, exact draft and unchanged
checkpoints can qualify PASS after independent raw and pixel review. A qualified
prior keyboard, delivered Done tap, fresh unchanged draft/checkpoints and actual
retained post keyboard instead establish bounded **BEHAVIOR_NONPASS**. Raw and
XCTest labels distinguish that behavior from **INVALID_INSTRUMENT**; missing,
drifted, unknown or incomplete evidence remains INVALID/HOLD. Only completed or
timedOut waiter results support the complete bounded observation; other results
remain INVALID/HOLD. Neither branch names a product mechanism or authorizes an
automatic correction. Current Done build/runtime are **NOT RUN**. Done success
would not qualify C2's fixed viewport, retained-history warning or recovery.
Broader Stage B and original Task 9 remain open at 11/12, with no focus-physics,
physical/AX breadth, installed-product or resource-release claim.


## Qualified Done sample and bounded source packaging

The first Done sample used native grant `1791349824949892000-1` and frozen
source parent `1dd24101b74b21dcf2682c891f04554266fa56c8`. It ran exactly
`testComposerDonePreservesDraftWithoutReadOrPost`: one PASS, zero failures,
zero skips, 30.028 seconds. Native child and separately observed wrapper both
exited naturally with 0. The four ordered 22-field raw packets recorded an
empty-draft enabled/hittable Done control, one delivered tap, actual waiter
`completed`/raw 1, actual post keyboard count 0, exact draft preservation, and
unchanged 13-key transport plus five-key accepted-read evidence.

Root and an independent reviewer personally inspected both actual PNGs.
Before the tap, the keyboard, Done and `Draft preserved by read retry` are
visible. Afterward the keyboard and Done are absent, the exact draft remains
with 29 bytes, and the initial-503 error and draft-retention text remain.
Post is visible afterward; no Post tap, hittability or successful-delivery
claim follows. Each 1206 by 2622 PNG matches its three hash-bound text carriers,
402 by 874 window/scale 3, and the actual raw packet. Qualification receipt
`C2-COMPOSER-DONE-QUALIFIED-1.json` has SHA-256
`8fd8dfe76c623bba1601649453bfb9a68bd7d4a8a705ddcef94b494c55a4e874`.

The warning `Invalid frame dimension (negative or non-finite).` remains in
raw line 349 and summary/tests/details metadata. Later measured phase frames
are finite; its underlying cause is not convicted. The first private artifact
reader refused the passing case's warning child and exited 1. That refusal,
helper and receipt remain immutable. A separately authorized, reviewed reader
continuation retained only the exact observed warning, rejected malformed
warning/metadata and coordinated lease/hash drift in static controls, and
completed the remaining two carrier calls. There was one complete COPY and
four serial COPY-only tool calls overall, without recopy, metadata replay or
native replay. All 1,409 original files remained path/hash/size exact; the
current COPY has 1,410 files including reader-added `database.sqlite3`.
Both artifact groups closed, exact simulator was already shut down, and
installed CLI identity remained unchanged. These are bounded observations,
not future machine-wide silence or permanent resource guarantees.

Packaging ACK `1791352207964450000-1` authorizes only UI/design composition
inside the four existing owned paths. The View and DEBUG accepted-read witness
remain byte-exact to the sampled source. All five original HEAD UI methods
and helpers are reconstructed unchanged. Only the exact Done block and its
strict parser/checkpoint/frame dependencies are additive. The failed C2
positive, unrun opposite/history variants and their gesture/128-point helpers
are omitted from shipping source, while the complete sampled source copy and
historical negatives remain retained privately. This is source packaging,
not relabeling those experiments as PASS. New hashes require fresh full-file
review and separately coordinated packaged gates before normal hooks/land.
C2 viewport, refresh/history disclosure, broader write recovery and original
Task 9 remain open. There is no provider run, install, restart or deployment.


## Packaged native finalization and diagnostics-policy candidate

The first packaged run, `composer-done-packaged-acceptance-1`, recorded all
12 expected PASS terminals but failed the unchanged 60-second finalization
deadline. Owned cleanup ended Xcode with -15; the separately observed wrapper
exited 1. A detached, sample-owned `simctl diagnose` process remained after that
group closed. Its exact PID/start/argv ownership was checked before scoped
cleanup, and a separate release then confirmed resource closure. These are
retained negatives, not an accepted native batch. The blocked phase was Xcode
test-session cleanup and test-log finalization; diagnostics as its exclusive
cause remain unproven.

Installed Xcode documentation supports `-collect-test-diagnostics never` for
verbose diagnostics such as sysdiagnoses and log archives. Omitting the option
uses the test-plan setting; no universal default is assumed. The candidate
requests disabled collection and reduces potential failure forensics. Its
effective internal-policy field was unmeasured. It changes no application
source, assertions, selectors, parser, or deadline.

Under fresh grant `1791360752899673000-1`, the single
`composer-done-diagnostics-never-1` sample used the same frozen parent
`84426924b4407b32700e01f191b13221dda19d2f`, three Swift hashes, owned simulator
and existing dependency caches. All six Foundation controls and six UI cases
passed, with 12 unique starts, 12 PASS, zero FAIL and zero SKIP. Xcode exited
naturally with 0; the runner reported a bounded run interval of 162.732 seconds.
The actual external wrapper also exited 0
(session 82774, terminal chunk `c21fd9`). No stop, signal or cleanup was needed.
The closed raw log records the delivered option and `TEST SUCCEEDED`.
This proves completion of that bounded candidate configuration, not sole
diagnostic causality or universal cleanup.

Fresh Done packets at raw lines 245, 283, 330 and 379 preserved the strict
22-field schema, identical 13-field transport and five-field accepted-read
witnesses: GET1, POST0, completed1, read1/status503. One identified Done tap at
331 led to a completed waiter/raw 1, keyboard count 0 and the exact synthetic
draft. `COMPOSER_DONE_PASS` appears at 380; the leaf passed at 383 in 31.193
seconds. Prior personally inspected, hash-bound Done PNGs remain prior evidence
for the same production view/helper and Done leaf. Fresh attachment callbacks
were recorded, but no new pixel export or view is claimed.

Two nonfatal SwiftUI frame warnings remain at raw lines 253 and 508; their
cause is unproven. A root read-only spot-check initially requested the wrong
JSON field, `waiter_result_raw_value`, and refused with KeyError/exit 1. That
reader negative is retained; reading the actual `waiter_result_raw` field
passed without changing source, test assertions, helper or native results.
Independent reviewers verified the complete raw cases, Done evidence and
resource bindings.

A separate release captured two full process metadata tables, independently
reapplied the declared native/runner filters, and found no matching native
process or known run-group descendant. Both exact owned-device records were
Shutdown; the canonical build worker was explicitly absent, all three hook
markers were absent, and the installed main app PID remained alive. No device
action or signal occurred. Source paths, sizes, hashes and inventory remained
unchanged. These are bounded observations, not process-lifetime ownership or
permanent machine-wide silence.

Private qualification `C2-COMPOSER-DONE-DIAGNOSTICS-NEVER-QUALIFIED-1.json`
has SHA-256
`32a6a8c1190ab29bb6c83f382797433eebb86e96c9293f4214bc007179ffcc37`.
It binds raw `95f3434a00b98486e59602da56a7782ca017f2f922bace767dfed31490b97c32`,
native result
`47fc1f1d29c1e4f90f7227b68c34a191d54bade1077b406026e73becf325bd71`,
actual wrapper
`61aabdb5fe7990914f3ac36bd2d0528e5e6d6279d21b48dc09542e0ec4c8404b`,
and resource release
`e55d689281fee0afbbfde0370be0200bd2c9cbe2a1dfdb8cbbe49795af8cf0d4`.

The proven behavior is an explicit composer Done action that dismisses the
keyboard while preserving the draft and read/error state. Debug-only
accepted-read evidence supports its request-neutral verification. C2 viewport,
retained-history disclosure, broader write recovery and original Task 9 remain
open at 11/12. This was a Debug iOS simulator run, without physical-input,
Release-build, POST delivery, installation, restart, deployment or provider
claims. Source acceptance and roadmap recording remain separate gates.
