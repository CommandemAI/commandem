---
status: implemented
mission_id: m-23b76060
---

# Explicit literal search in the existing Imported archive browser

## Trigger, evidence, mechanism and change

The owner requested another coordinated multi-agent implementation batch.
Accepted Mission 751 source `864ab1ea` already searches current owned text of
one explicit operation through `import --search-archive`; the existing desktop
Imported archive browser exposes only inspect/read and an index/hash picker.
A person must select and read each item to find stored text. The gap is a
missing consumer of the accepted bounded reader, not another search engine,
mapper, storage format, native History or provider session.

This unit wires explicit literal Search/Clear controls into that existing sheet.
It filters the existing bounded item picker by fully admitted locators and shows
searched/absent/unverified counts. Reading remains a separate explicit action.
It uses the existing private bounded transport without invocation/performance
logging. Roots, operation IDs, query text and responses are not persisted.

Fresh durable `codex-752-archive-search-ui` starts at whole `5839654d`. Scope is
ImportedArchiveBrowserModel/Sheet, a new search test fixture, one additive
Snapshot case, this causal design and the selected bounded Mission 752 task.
Settings, existing archive transport/tests and atomic child PID publication,
Go storage/CLI/Cobra/main, writers, catalog and gallery are excluded. Criteria
are written first. Source preparation only until root releases compiled gates.

## Contract and interaction boundaries

Inspect an exact operation first. An explicit Search sends one fixed direct
argv to the selected CLI executable: `import --search-archive ROOT
--operation-id HEX64 --query TEXT --json`. The query is nonempty, at most
512 UTF-8 bytes and matched literally/case-sensitively by the existing core.
No trimming, folding, provider call, directory enumeration, global history
search, implicit read, rule activation or attachment fetch.
Reject NUL before the native runner because POSIX argv cannot carry it; this
does not change the broader direct-core API's UTF-8 literal query contract.

Require complete versioned read-only search evidence: exact operation ID,
non-null ordered match array, nonnegative bounded counts whose categories sum
to total items, searched/matched counts consistent with matches, at most 256
unique in-range indices, generated archive/creating-operation hashes, supported
record representation and declared source/fidelity. Every locator must agree
with the currently inspected index/archive/creating owner; otherwise refuse the
whole result and require reinspection. Do not manufacture ownership or an
inspection from search output. Historical inspection completion is separate
from current search counts and neither authorizes a later mutation.

Capture root, operation, exact query bytes and generation before the await.
Selection/query changes, a new request, caller cancellation or sheet closure
must not republish stale matches, content or loading. Clear removes a search
filter locally and makes no CLI call. Search/edit/clear does not automatically
choose an item or read it; successful search clears the prior read/selection.
A person then chooses a matching owned item and explicitly reads it through the
unchanged current-ownership read boundary. Inspection reload clears search
results. Unverified/absent counts remain distinct; zero hits is a valid result.

The existing picker remains the item selector. No new scrolling stack of rows
is introduced; external content still renders as the existing single bounded
inert document. Show simple plain language: this searches only the selected
operation, is literal/case-sensitive, returns private matches without snippets,
and may skip absent/unverified items. CLI failure gives an explicit retry action
without displaying raw diagnostics or preserving stale content.

## Criteria written before controls

| ID | Required result and discriminating control |
| --- | --- |
| A1 | Healthy strict typed evidence admits exact locators/counts, zero hits and meaningful skips; malformed counts/indices/identity/representation/fidelity and wrong operation reject the whole result. An omitted identity/locator join must fail a delivered wrong-archive or wrong-owner response assertion after healthy calibration. |
| A2 | Exactly one explicit search invokes the fixed direct argv with literal query bytes; invalid/empty/over-512/NUL query refuses before runner. Clear/query changes invoke nothing. The real pinned temporary receiver must record every argument including delimiter-looking Unicode text; no apply/provider/registry verb is sent. |
| A3 | Captured root/op/query/generation survives async delivery only for its current request. Held completion after query/root/operation change, clear, cancel or closure cannot repopulate matches/content/spinner. Omitting only the final generation/query gate must make the actual held-completion stale-result assertion RED. |
| A4 | Search selects/reads nothing automatically and clears prior read/selection. Empty/skipped results and CLI failure remain honest and content-free. Existing inspect/read controls continue to pass; reading a chosen search hit still requires explicit selection then explicit read. |
| A5 | Mounted off-screen controls deliver query/Search/Clear and show counted evidence without composed scrolling rows; an additive snapshot displays the search state and is inspected. Missing Search action or filter wiring must fail a delivered mounted/filter control, not just a source-string assertion. |
| A6 | Independent frozen review, qualifying omissions followed by restored affected/full normal Swift and applicable CLI/e2e/build gates, exact final source pins, selected roadmap union and normal commit/hooks/immediate land (no DRYRUN). Only the new bounded task closes; broad original tasks stay open. |

A compile, calibration or setup failure is INVALID and cannot stand in for a
qualifying negative. Source tests and fixture receivers spend no provider quota.
All new windows are off-screen at (-10000,-10000). Heavy gates remain serialized
under fresh root coordination; no inherited process disappearance grants a slot.

## Confidence and limits

This uses accepted local search/reader evidence, not live vendor export
certification. Locator/source/fidelity labels are declarations, hits are private,
and queries are visible in process argv. Cooperative-lock observation, atime,
post-return freshness and same-UID/ABA limits stay those of the accepted core.
An inspection/search mismatch refuses and asks for reload; it does not repair,
reset permissions or infer deletion. No native resume, automatic handoff,
preview/apply UI acceptance, rollback, provider pilot, installation or restart.

## Actual outcomes

Criteria and source partition only. No new tests, compiles, native windows,
snapshots, hooks, commit or land have run. Actual per-criterion verdicts and
source/receipt pins must be appended after their natural terminals.

## Source-ready controls and omission recipes (not executed)

The new consumer uses the unchanged pure `SavedDeliveryJSON` byte scanner to
refuse duplicate keys, malformed strings and fractional/trailing observations,
then exact projected member sets and typed decoding. No saved-delivery business
API, transport behavior or existing inspect/read admission is changed.

Thirteen new named tests cover decoder/model contracts, one real pinned local
receiver, held completions, mounted Search/Clear/filter delivery and a retained
off-screen synthetic bitmap. The real receiver passes a newline, quotes, shell
delimiter-looking text and Unicode as one exact query operand; its NUL negative
must leave the receiving call count unchanged. It uses the production bounded
transport with an exact temporary executable and unchanged before/after bytes.
Nothing in the fixture inspects an owner archive or invokes a provider.

The proposed first short chain runs only `ImportedArchiveSearchTests` after
independent frozen review. If healthy calibration is GREEN, the three omissions
are separate phases with private exact-byte backups and restoration after each:

- A1 removes only `match.archiveID == item.archiveID` and the creating-owner
  equality in the search locator guard. The named
  `testLocatorJoinOmissionControlRefusesDeliveredWrongArchiveAndOwner` first
  admits healthy evidence, delivers each valid-hash wrong identity and must fail
  the whole-result refusal assertion. Schema/hash/ordered-index/state checks stay.
- A3 removes only the captured generation/root/operation/query guard following
  the search await. The named
  `testHeldSearchStaleGuardOmissionControlCannotPublishAfterQueryEdit` waits for
  the actual second receiving call, changes query, releases that exact fake
  continuation and must fail the stale-result assertion. Caller cancellation
  and transport behavior stay intact; a setup or delivery failure is INVALID.
- A5 replaces only the content view's filtered picker return with the inspected
  items. The named
  `testMountedSearchFilterOmissionControlDeliversQuerySearchAndLocalClear`
  calibrates four real picker entries, delivers the query through the production
  binding, presses the mounted Search action and must fail the four-to-one
  native picker assertion. Model filtering/read admission stays intact.

Every restoration rechecks all six scoped pins and three protected existing
browser transport/model-test files before the next phase. The final restored
focused suite, existing browser/transport controls, inspected synthetic pixels,
full normal gates and integration remain PENDING. No negative, mounted render,
receiver delivery or snapshot is claimed from this source-only preparation.

## First calibration: INVALID fixture compile, retained

The root-released canonical `./swiftpm.sh test --jobs 2 --filter
ImportedArchiveSearchTests` ran at nice 15 with an isolated absolute HOME,
support directory and private pixels directory. It ended naturally on
2026-10-13 at 13:25:59Z with exit 1 after 172.638 seconds, before any tests.
The sole new-file compile error was the dynamic `AnyObject.accessibilityValue`
lookup in the test's accessibility-string fallback: the selector was ambiguous.
This is INVALID calibration, not a product failure or qualifying RED control.
All six scoped and three protected source pins were unchanged; no omission ran.
The waited direct child was reaped and its group empty; fresh named native/Swift
metadata showed no owned compiler/test holder at closure.

The narrow test-only correction removes that fallback value lookup, retaining
dynamic label/title and the typed protocol value lookup. Assertions, criteria,
receivers, mounted actions, production bytes and protected fixtures are unchanged.
The log SHA-256 is
`1485da17d6ee57714c07ce2232fe9e5b24b5ca88a9a4a0785f31407ef66c81f5`.
The original source and receipt remain private and preserved. Corrected
calibration and every remaining gate are PENDING; no automatic retry is inferred.

## Second calibration: mounted instruments INVALID, retained

The corrected fixture compiled with the same canonical wrapper. On
2026-10-13 at 13:41:16Z it naturally ended exit 1 after 17.386 seconds. Nine
new controls passed before the mounted picker calibration found zero
`NSPopUpButton` descendants. The next snapshot control then terminated the test
process with an array bridge error: expected `NSAccessibilityElement`, found
`NSAccessibilityScrollerPart`. No omission was applied, and the two final
controls were not executed. This is neither a product diagnosis nor a RED
for the declared search mechanisms. All nine pins were unchanged; waited direct
child/group and all observed owned process identities were absent at closure.
The log SHA-256 is
`e3c13b30bcfdbb6e199d196d4004cd6d88c02258d2cd4b5908e31810dae91db1`.

The narrow fixture change removes the typed navigation-order array traversal
that cannot admit the observed scroller-part subclass. It keeps the bounded
ordinary child/content/view walk. Before native locator checks, it now performs
an owned hosting-view cached render, following the existing accepted
`MenuLazinessProbeTests` calibration for menu-adaptor materialization rather
than assuming layout alone is sufficient. That materialization correction still
requires an actual positive: a missing rendered picker is INVALID/STOP.
Assertions, production behavior, exact receiver and all thirteen methods stay.
No menu is opened, no system input is sent and no existing fixture is changed.
The second attempt and its original source are preserved; retry is PENDING.

## Render-only instrument calibration: INVALID/STOP, retained

Only the two mounted/snapshot methods ran in the next released short slot.
Canonical build completed, then the chain ended naturally exit 1 on
2026-10-13 at 13:54:41Z after 13.237 seconds: two tests, four failures,
including one thrown fixture error. The owned cached render did not establish
the assumed `NSPopUpButton` locator: its count remained zero. The snapshot's
navigation-order bridge crash was eliminated and its single inert selectable
document checks passed, but its accessibility-string count-text assertion did
not qualify. Its export path guard then rejected the supplied private-directory
spelling before writing the PNG. No bitmap was retained for visual review.

These are failed instruments, not a search/filter product diagnosis. No style
change, menu opening, OS input or omission was attempted. Full thirteen-control
calibration and remaining controls were not launched. Exact source pins were
unchanged; waited child/group and observed owned process identities closed.
The log SHA-256 is
`c14a31031afc5736506c989d192d0c72f097917df5b5fdb13d0fdb1edc777392`.
The materialization-only hypothesis did not qualify. Identifying the actual
current adapter requires a bounded passive own-host instrument; correcting
that instrument must not guess a product styling or menu-policy change.
Source, negative receipts and all still-open acceptance criteria are preserved.

## Passive adapter instrument criteria (before its run)

The original AppKit-class locator hypothesis is refuted for the rendered host
at the observed current SDK. It does not establish that the actual picker is
missing. Only the test fixture and this design may change for the next instrument.
All thirteen methods and their existing assertions remain. Production, styles,
menu policy, export guards, receivers and protected files stay frozen.

Before the old picker locator and snapshot count lookup, record a field-only
own-host envelope: capped AppKit class and AX role/known-identifier/value-shape
counts, typed versus legacy count-caption shape witnesses, and any public
`NSView.menu` roster's fixed synthetic index/placeholder counts. Legacy
`accessibilityAttributeValue(.value)` returns `Any?` and avoids the previously
ambiguous dynamic overload. No title, body, query, root, owner data or environment
is emitted. No menu is opened and no AX press, input, style or product change
occurs in this diagnostic. Existing Search/Clear action tests remain separate.

- B1: the envelope must come from the mounted/rendered anonymous fixture before
  the old failing locator or lookup, with field types and caps explicit.
  Missing/erroring evidence is INVALID. The diagnostic's own successful output
  is **data only**, not A5 UI acceptance or a qualifying mechanism control.
- B2: traversal is explicitly partial: at most 512 AppKit views, 1000 AX nodes,
  32 projected kinds, 16 menu envelopes and 257 observed items per menu. These
  channel/frontier bounds cannot prove complete OS AX or product absence.
- B3: keep the strict private PNG guard. Supply the Foundation-canonical `/tmp`
  spelling for the same existing 0700 temporary directory as runner input;
  refusal history stays retained. Do not weaken directory/symlink/no-overwrite
  or 0600 output requirements.
- B4: refine an adapter/count locator only from the resulting actual evidence,
  then retain count/action assertions and omission discrimination. Do not use
  the passive data to certify filter delivery, reading, screenshot readability
  or any broad original Mission 752 objective.

This source-only diagnostic is unexecuted. No new slot is acquired; its compile
and bounded run wait for the explicit coordinator handoff after the currently
queued 753/615 acceptance phases.

File-only readiness review preserves the capped view frontier without popping
an unobserved node at the cap and records each projected kind's observed total,
so truncation is explicit. This changes diagnostic accounting only, with no
assertion, traversal-channel, product or policy change. The planned one-shot
selector is just the existing mounted and snapshot methods; retained locator
failures may still make its test exit nonzero. Qualification B1–B3 requires the
actual field envelopes, natural terminal/owned closure and any private PNG
receipt. That diagnostic does not authorize controls, full-suite replay, locator
refinement, integration or a subsequent automatic attempt.

## Resumption contract — 2026-10-16, current main48e9ce64

Owner: “ok keep going iwth the missions”. Resume in the existing long-lived
Codex workbench, preserving the old dirty search branch and all its failed
instrument receipts byte-for-byte. Existing model/sheet source is identical
to the old parent; migrate only the bounded search hunks and new fixture.
Snapshot adds one case on current source; preserve all other cases and the
three guidance drafts. Current provider/Windows work is disjoint.

First run ONLY the previously written passive instrument plus its existing
mounted/snapshot methods, retaining their known failing assumptions. It must
name actual observed adapter/menu/count channels before any locator repair.
No menu opening, system event, live app, external activation or owner data.
The fixed test then must deliver Search/Clear and discriminate a filter
omission in the real mounted sheet. A1/A3 separate omissions must fail the
actual delivered assertions before restoration. Fixture calibration errors
remain INVALID, never functional RED.

After qualification, run affected browser/search/transport tests and the full
Swift integration suite (this lane now carries integration while coordinator
is offline). Builds use nice10/jobs2 and no more than2 native holders. Normal
commit hooks and normal land, no DRYRUN/install bypass, are the current gates;
older DRYRUN/permission and source-only scheduling text is historical. Update
only a new bounded search task; original752 review/pilot tasks stay open.

### Resumed calibration toolchain failure

The first current-source launch naturally exited1 after27.362s before tests:
selected Xcode.app could not execute Metal because its matching component was
missing. Source unchanged; this is INVALID calibration. Read-only capability
checks found the already-installed Xcode27.1 beta has working Metal32023.921.
The next launch sets DEVELOPER_DIR only in the child environment; no global
selection, component download, product source or assertion is changed. Results
are qualified on that explicitly recorded toolchain, not the broken selection.

### Actual passive calibration and narrowed question

Xcode27.1/Swift6.4 build succeeded; two tests naturally ended1 after466.925s
(build included),3 assertion failures/0 unexpected, execution2.116s. The
actual host has one virtual AXPopUpButton and imported-archive.item, no
NSPopUpButton and no synthetic item roster in public NSView menus. The snapshot
has imported-archive.search-summary; neither full-protocol nor legacy value
lookup witnessed its text. The private PNG was retained and inspected: search
controls/counts/picker are visible; one inert document is retained. This
convicts old fixture assumptions, not absent product controls.

Before correcting locators, add a passive SAME-NODE projection for exactly the
item and summary identifiers: public getter shapes and synthetic-known-prefix
witnesses, public attribute/action names, value-settable bit, array counts and
known option indices. NSObject dispatch avoids the compiler's ambiguous
accessibilityValue overload; it invokes only public zero-argument object
getters. No press, menu opening, setter, production or assertion change. Missing
option roster remains UNKNOWN; do not substitute model filtering for UI proof.

The second passive sample naturally ended1/29.810s, same3 locator/count
failures. Same-node modern object getter confirms item=AXPopUpButton with
placeholder/value but no children/visibleChildren/allowedValues. The summary's
modern value DOES contain the count caption; its nonconformance to the full
protocol and unsupported legacy channel explain the old text lookup. The
remaining popup question is limited to public selected/linked/title/content
relations and untyped navigation-order return, each capped257 known synthetic
items, plus modern selector-availability facts. No menu/action/setter is
invoked; production and existing assertions remain unchanged. Future captured
stdout/stderr are separate so wrapper warnings cannot split JSON envelopes.

### Prospective actual-popup instrument (after passive stop)

The final passive public relations sample ended1/29.776s, same3 expected
locator/count failures. Exact virtual popup has no option roster in children,
visible/allowed/selected/linked/content/navigation relations; only modern Press
is allowed. Thus the original closed-popup/no-menu constraint cannot establish
A5. It stays unqualified, not replaced with selected caption or model state.

Amend ONLY the test observation boundary prospectively: use the observed exact
virtual popup's public Press inside an NSApplication activation policy
PROHIBITED, nonkey/offscreen window. Observe the actual in-process NSMenu
didBeginTracking object, capture its bounded titles, immediately cancel it
without animation, and require its natural end/closure. No CGEvent/HID, external
application, live owner app or model/style change. Require the owner foreground
PID to remain unchanged and no test-process activation/key window. A bounded
own-process timeout is INVALID, not a missing-choice/product result.

Calibrate the real4-choice roster before delivering query/Search, require actual
1-choice result containing only index0, then Clear restores4 with no CLI call.
The separate A5 view-filter omission must fail this real roster assertion.
The summary lookup uses the observed modern public value getter and retains
its full count assertions. This observer change does not alter the scientific
VAKRA protocol, production UI, search semantics or historical failure verdicts.

Actual first menu calibration ended1/34.495s BEFORE any popup press: policy
setter returned false, so the safety guard refused. Summary snapshot and fixed
cleanup latch both passed;2 failures (1 thrown fixture error) remain INVALID
menu calibration. A setter refusal does not establish the current policy;
next instrument records before/after and accepts an ALREADY prohibited process
without requesting a redundant transition. It still refuses any other policy
unless setActivationPolicy succeeds and a fresh read confirms prohibited. No
safety condition, product or filter assertion is relaxed.

The redundant-policy guard probe hit its90s own-child deadline and was stopped
with SIGINT ONLY its owned process group (actual child-2/reaped); subsequent
named test/build census found no own holder. Buffered test output did not
locate the hang, so this is INVALID, not a filter negative. The next bounded
probe requires ALREADY prohibited/inactive/keyless state and never changes
policy. Lifecycle facts use unbuffered writes. Menu begin/end observers now
run synchronously on the posting UI thread rather than OperationQueue.main,
so cancellation is not queued behind the nested tracking loop. This is a
recipe hypothesis until actual begin/cancel/end evidence; safety guards and
full roster assertions remain. No claim of policy/focus preservation is made
for the incomplete previous attempt.

The synchronous-observer attempt also hit its90s owned deadline, exit-2 and
reaped; exact parent/test PIDs were absent afterward. A bounded1s stack sample
convicts a wait in SwiftUI MenuPresentationBridge -> AppKit menu-tracking loop
inside settle AFTER Press returned. It does not prove the begin observer or
first cancel fired because SwiftPM retained buffered output. Before the next
bounded attempt, retain direct private0600 event facts and schedule cancellation
in the PUBLIC eventTracking runloop mode (with an owned timer backstop). This
checks the early-cancel hypothesis rather than claiming it. Scope and fail-fast
policy remain exact; any timeout/missing menu lifecycle stays INVALID.

Direct event facts in the60s INVALID attempt now establish baseline policy2
(prohibited), inactive/keyless; Press returned true; begin -> end -> immediate
cancel returned -> tracking-mode cancel, yet the process remained in tracking.
The immediate begin-observer cancellation ended the recorded session before
its later tracking loop. The next discriminator removes ONLY that premature
cancel: the sole cancel is queued in eventTracking, with the owned timer
backstop. Full roster, real lifecycle, noactivation and closure assertions stay.
Parent/test census was empty after exact owned deadline stop; no foreign signal.

### Actual mounted calibration qualified

Removing ONLY the premature cancellation restored natural completion0 in
34.409s including build. The real menu lifecycle is begin -> eventTracking
cancel (timer backstop where needed) -> end. Mounted production binding/action
search and local Clear produce actual4 ->1 ->4 menu choices; exact index0 only
after search, counted/skipped summary, no automatic read/selection and exactly
inspect+search receiving calls pass. All3 menus close; baseline/final prohibited
inactive/keyless state and foreground-PID/noactivation assertions pass. This
qualifies the observer, not yet A5's separate filter-omission discriminator.

Retain the passive instrument and prior timeout sources/logs privately; remove
its verbose diagnostics from the lasting regression fixture. Keep the public
modern getter and actual menu observation. Current UI caption also uses correct
singular/plural forms. All14 named tests and all original assertions remain;
fixture markers now report actual values. A1/A3/A5 omissions and restoration,
affected suite, inspected final pixels and full integration are next.


## Qualified restored controls — 2026-10-16

The resumed bounded unit uses the durable current `codex` workbench on whole
`48e9ce64`, preserving the old draft and all three dirty guidance preimages.
The earlier source-ready and INVALID sections above are historical records;
the measured results below supersede their pending stage descriptions.
The default Xcode remains unqualified; actual passing native runs use the
child-only Xcode27.1/Swift6.4 selection described above, nice10/jobs2 and
private HOME/support/output roots. No toolchain installation or global
selection change was made.

| Criterion | Actual verdict and evidence |
| --- | --- |
| A1 | PASS. Exact healthy search evidence, zero hits, current ownership/skips and malformed projections are exercised. Removing only both inspection identity joins produces six intended refusal/error assertion failures, zero unexpected failures; restored calibration passes. |
| A2 | PASS. The production bounded transport delivers the exact explicit search operands to the real pinned private receiver, including42 UTF-8 query bytes. Invalid/NUL queries make no additional receiver call. No apply/provider verb or raw diagnostic is displayed. |
| A3 | PASS. The receiving probe actually holds the second search until after query editing. Removing only the post-await generation/root/op/query guard publishes stale evidence and produces one intended failure. Restoration rejects the late result. |
| A4 | PASS. The new14-control class and unchanged20 browser/eight transport controls pass together. Search/edit/Clear never implicitly selects or reads an item; explicit selection then Read remains required. |
| A5 | PASS. The mounted production binding/actions yield actual menu rosters4→1→4; all three menus end and the same-foreground/prohibited/inactive/keyless assertions pass. Removing only the view filter yields4→4→4 and two intended failures. The restored synthetic initial PNG was inspected: query, Search/Clear, summary, picker and one bounded inert document are visible. |
| A6 | PASS. Final unfiltered Swift3534 executed/43 explicit skips/0 failures; normal source commit hooks and immediate land exit0. The expected search-PNG guard, independent reviews, protected source hashes and focused Go gates qualify this bounded task only. |

All three production omission runs compiled, ended naturally with exit1,
had zero unexpected failures, and restored exact production source before
the next phase. They took39.887s (A1),39.130s (A3) and47.319s (A5), build
included. The restored affected suite naturally exited0 in44.400s including
build:42 tests, zero failures/unexpected failures. The retained image is
`affected-restored/pixels/63-imported-archive-search.png` in the private
`cm-752-archive-resume-20261016` evidence packet; it contains synthetic data.

A separate fixture-cleanup control first released a delayed continuation
before its runner started. The old fixture produced one intended assertion
failure; a test-only release latch restores GREEN without dropping assertions
or changing production. The14th regression retains this cleanup guarantee.

Focused actual Go checks ran at nice15/GOMAXPROCS2/-p2 with explicit child
umask022 and separate private homes/support/temp roots. The CLI archive
search/read/inspection set passed199 test nodes; the matching e2e set plus
the stable numbered-design Mission-ID gate passed72 nodes. Both natural
exits were0, no skips/failures/timeouts, all direct children reaped. These
are focused archive contract gates, not a new full Go acceptance claim.

The unchanged transport, atomic PID-receipt fixture and existing browser
model tests retain their start hashes. Source/receipt pins are saved in
`source-pins.json`, `omission-results.json` and each phase's waited-child
`result.json`. Independent frozen wire/state/UI reviews found no concrete
correctness or compatibility blocker.

### First full integration terminal: isolated-path fixture failure

The unfiltered canonical wrapper naturally exited1 after562.996s, source
unchanged:3534 tests,43 explicit skips, one failure/zero unexpected. Every
new search test passed; the existing full Snapshot renderer also passed in
260.518s. The sole failing assertion was
`CommandemChatTests.testKillSentinelPathContract`, which requires the resolved
path to end in `commandem/agents.runner.stop`. The private runner supplied
`COMMANDEM_SUPPORT_DIR=.../support`, so this unrelated fixed-basename assertion
failed. The full run remains FAILED; passing search tests do not relabel it.

An exact clean48e9 source control compiled unmodified `EnvCompat.swift` and
`KillSentinel.swift` plus the same suffix assertion. One binary reproduces
exit1 for the original private `support` root and exit0 for a private
`commandem` root. Both working-tree files equal that immutable clean source.
This convicts the runner's basename/old-test assumption, not a product path
regression. No product or existing assertion was changed. A bounded stack
sample had located the apparent quiet interval in the ordinary Snapshot child;
that child finished naturally, and all owned suite/test/snapshot PIDs closed.

The corrected private runner uses `commandem` as its support basename. Before
one final full run, the additive expected-PNG list now also names
`63-imported-archive-search.png`; the actual synthetic search bitmap had
already passed its own test and visual inspection. The final run includes
this guard. Its outcome is still PENDING here.

### Corrected full integration: PASS

The final unfiltered canonical `./swiftpm.sh test --jobs 2` naturally exited0
in638.439s (build included):3534 tests executed,43 explicit skips, zero
failures/unexpected failures. It includes the additive expected search PNG,
all14 search controls, the unchanged browser/transport tests and the old
kill-sentinel test. All five frozen Swift source/test pins are unchanged.
The first full failed run and clean-source path control remain retained;
this PASS does not erase or relabel them. Both suite parents were waited and
reaped without a timeout or foreign signal. Normal commit/hooks and immediate
integration are the only remaining A6 steps; their actual receipts will be
recorded after landing. No full Go, installed-app interaction, real vendor
export, Cursor preview/Apply or pilot acceptance is claimed.


### Normal source integration and bounded task closure

Source `e6d2566f309c0cae06b0ff9044964bd3e2e323a7` passed normal commit hooks (including focused Swift and
Snapshot tests), then normal workbench land exited0 with main and the durable
bench equal. No DRYRUN, skip-hooks, push or app restart was used. Canonical
post-merge install/queue behavior remains the ordinary integration path;
installed-app interaction is not an acceptance claim. Only task
`t-b4b25250` is closed in this record. Mission752 and its original preview/
Apply consent, actual export qualification, pilot and handoff tasks stay open.

The three pre-existing guidance drafts and all three protected browser
transport/test files retain their exact start hashes; the old search draft
remains unchanged. Private raw logs, captured source revisions, actual menu
closure facts, criterion omissions, restored/final tests and normal receipts
are retained under the orchestration packet
`codex-752-archive-search-20261016`. The earlier failed instruments and first
full failed run remain visible alongside the successful results.
