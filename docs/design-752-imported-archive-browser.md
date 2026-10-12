---
status: verified
mission_id: m-23b76060
---

# Imported archive browser

## Purpose and current boundary

Imported conversations and inactive rules can now be read through the exact
operation and item CLI, but have no desktop reader. This unit adds a bounded
read-only browser under Settings Projects. Users explicitly choose an existing
private archive directory and paste an operation ID from an import receipt.
No directory enumeration, hidden application-state scan or account inference.

This is the imported archive reading portion of Mission 752 task 3. Cursor
preview/conflict/apply consent UI, archive setup UI, live export qualification,
fresh-session handoff and rollback remain separate. Imported text stays data;
it is not a native session, provider prompt, tool event or activated rule.

## Implementation contract

New ImportedArchiveBrowserModel uses only standalone import inspection and
exact-item reading arguments. A successful inspection offers its bounded item
indices; only owned_matching entries enable Read. Both responses must match
the requested operation, index, archive identity and declared external format.
Native kinds, active rules, incompatible versions, invalid states and oversized
responses refuse. Local validation precedes process launch. CLI failures use
fixed UI messages, never raw private stdout or stderr.

The model clears stale content at every new selection or failure. A generation
token and captured selection prevent late completion from repopulating a changed
or closed sheet. Inspect and Read are separate explicit actions; presenting the
sheet starts neither. No source lookup, registry write, history merge, memory
mining, provider call, attachment fetch or automatic continuation.

The sheet disables actions while loading. A newer explicit programmatic action
replaces and cancels the earlier generation even with unchanged selectors; this
is not an automatic retry or a single-flight admission guarantee.

The transport launches only the app-selected Commandem executable directly,
with fixed argument arrays and no shell. Bound stdout to 10 MiB for one private
record, stderr to 16 KiB and duration to 15 seconds; drain both pipes, reject
overflow and reap the owned child. No invocation or payload logging. Tests use
only injected results or pinned harmless temporary executables.

ImportedArchiveBrowserSheet shows input controls and provenance/qualification
warnings. A single inert attributed document renders the selected record,
including source/parser declarations, fidelity/losses, document or declared
turns, inactive scope and attachment references as plain text. No clickable
command/URL attributes. Bound displayed content to 64 KiB without cutting a
Unicode scalar; disclose clipping separately from stored fidelity. The stored
archive remains unchanged. Metadata controls and bidi markers are escaped.

Entry is Settings Projects, separate from the existing folder registration
sheet. New mounted tests exercise actual model actions and document painting;
an off-screen snapshot case renders a synthetic imported document with loss
metadata. Do not change the installed owner app or its current windows.

## Criteria before controls

| ID | Pass requirement and discriminating control |
| --- | --- |
| B1 | Exact inspect/read argv, no action on presentation, pure invalid-selection refusal. Injected command recorder plus harmless receiving process proves delivery. |
| B2 | Current external ownership and response context required. Healthy source-labelled document/rule passes; malformed/native/active/foreign and oversized responses clear all private content. A compiled admission omission must make a bad control fail. |
| B3 | Selection change, failure, close and late response cannot retain stale content. Actual held completion delivers the stale condition; omission of generation admission must turn RED. |
| B4 | Plain document preserves declared origin, representation, inactivity and losses within Unicode/display limits; a mounted reader contains expected text and no link attributes. A truncated fixture clearly says display bounded. |
| B5 | Real temporary process demonstrates success, overflow, stderr drain and timeout with no owner process or provider access; failures contain no private diagnostics. |
| B6 | Focused tests, new snapshot inspection, full normal Swift hook/build, roadmap preservation and immediate normal DRYRUN land. Only this bounded reader task closes, not the original task or whole Mission. |

Compile, fixture, quota and orchestration failures are not product REDs. Record
actual outcomes and source pins. Synthetic controls do not certify a real
vendor export, permission grants, hostile executable, live import or handoff.

## Review controls before further changes

The first real Swift controls executed two tests with eight intended assertions
failing, zero unexpected failures. The independently calibrated Go validator
accepted empty URL query/fragment delimiters and rejected nonempty original ID
with missing source-ID fidelity. The Swift reader did the opposite at those
two boundaries. The narrow treatment moves the source-ID consistency check to
both representations and allows only empty URL query/fragment values.

Before changing path admission, require a normal combining-mark path to pass
and ASCII colon/traversal delimiters combined with a mark to refuse. The cause
under review is Swift Character matching versus Go byte matching; do not ban
Unicode filenames wholesale. Before changing reader setup, inject descriptor
configuration failure and require launch refusal, zero content and no second
configuration after first-reader failure. A missing early-return control must
discriminate the faulty continuation. Actual child reaping is required; exact
descriptor closure before return is not claimed from asynchronous cancellation.

The isolated mounted fixture may retain only its synthetic PNG under an
explicit private test-output directory. It does not launch the app entry point
or assume support-directory overrides isolate standard UserDefaults.

The next treatment ran 24 data/process tests: 23 passed; the empty-port URL
control still had three intended failures. Foundation's port range omits an
empty delimiter, unlike Go's raw authority. The revised guard reads that
nonempty authority using ASCII boundaries after URL parsing; no fetch occurs.
Before changing caller cancellation, hold a current Inspect/Read, cancel only
its caller and deliver the result. It must clear loading and private content
without clearing a newer generation. Sheet-close cancellation already calls
the explicit model invalidation; that path is not the failing hypothesis.

## Local verdicts before source acceptance

| Criterion | Actual evidence and verdict |
| --- | --- |
| B1 | Exact injected and receiving-process argv, no action on presentation, invalid/disconnected selectors and unavailable items PASS. |
| B2 | Admission omission produced 21 intended assertions across seven parsed bad-record variants. Restored external/schema/context/ownership/inactivity guards PASS. |
| B3 | Generation-only omission produced one intended stale-item assertion after selectors returned to their original values. Caller-only cancellation produced five intended assertions. Both restored epoch and current-caller cleanup PASS. |
| B4 | Actual mounted selectable read-only document, inert links, escaped metadata and Unicode/display bounds PASS. Both initial and natively scrolled synthetic PNGs inspected; the body is below the first fold but actual clip movement and body intersection prove it reachable. |
| B5 | Eight real pinned-process controls PASS: fixed argv/private streams, overflow, exact caps, timeout, cancellation, nonzero/launch refusal, first and second descriptor-setup failure. Owned launched PID absent after reaping; asynchronous descriptor closure is not a stronger certificate. |
| B6 | Final affected suite: 28/28, natural exit 0 in 40.427 seconds after qualified byte-selector RED/treatment. Final-byte complete normal Swift hook and applicable gates PASS in 504.297 seconds; immediate normal DRYRUN source land 0 in 0.781 seconds at 47a798c8, exact eight Swift pins. No install or release-build claim. |

All failed runs remain in `/private/tmp/commandem-752-browser-evidence.TMfHGZ/`:

- PATH Swift 6.1.2 with the current Xcode SDK failed before app compilation.
  Invalid toolchain run, not product RED. The repository's Xcode-pinned wrapper
  then built all test targets successfully with exact frozen source.
- `parity-before`: 2 tests, 8 intended assertions, zero unexpected failures.
- `edge-before`: 4 tests, 19 intended assertions, zero unexpected failures.
- `treatment-data-process`: 23 passing groups, one failing empty-port group
  with 3 intended assertions. The first port-range candidate was not accepted.
- `admission-epoch-caller-before`: 3 tests, 27 intended assertions, zero
  unexpected failures (21 admission, 1 epoch and 5 caller cancellation).
- The first 27-test pixel run had one unexpected export-fixture error because
  NSString canonicalizes `/private/tmp` to `/tmp`. Correcting only the supplied
  directory, without relaxing its guards, produced 27/0. The later final
  27/0 run additionally exercises real viewport scrolling.

Receipts retain argv, actual natural exits, log hashes and before/after source
pins. Independent source, transport, control and roadmap reviews found no
remaining blocker in the final bounded unit. Whole accepted base `622657da`
preserves incoming mouse-button/tab-click work; all eight tested Swift hashes
remain exact after adoption. Prior tasks/comments and raw bytes outside 752
are unchanged; the new bounded task is still pending until actual acceptance.

This does not qualify real vendor exports, fresh-session handoff, installation,
live app behavior, permission grants, concurrent local writers or rollback.
The Cursor preview/conflict/apply UI and original task 3 remain open. No Go
source, importer writer, native history, account, registry or provider changes.

## First full normal gate negative

The normal commit hook ended naturally with exit 1 after 1137.100 seconds,
all ten frozen files exact. Its unfiltered suite executed 3167 tests, skipped
42, and reported 23 assertions (10 unexpected) across six failed cases:
one Notes document lookup and five Pinned Links mounted-load/action cases.
All 19 browser/document tests and eight browser transport tests passed inside
that same full run; the required Snapshot 63 also passed. No commit or land.

A subsequent unchanged, combined isolation executed all 27 browser controls
plus those six Notes/Links cases: 33 tests, zero failures, natural exit 0 in
11.605 seconds including wrapper overhead. This does not establish the full
run's mechanism or absolve every ordering interaction. No production fix,
assertion weakening or test exclusion is justified by that observation.

A one-second sample of the exact owned XCTest process showed generic async
XCTest waiting and 80 blocked AppKit animation workers with dispatch saturation.
It did not identify the active test or prove a hang/cause. The suite then ended
naturally; no owner stop or foreign process signal occurred. Keep the initial
negative and sample beside the isolated pass, then require a complete normal
unfiltered retry before source acceptance or bounded task closure.
### Full normal retry and fallback isolation

The unchanged full normal retry naturally returned 1 after 540.615 seconds at
exact ten-file pins: 3,167 tests, 42 existing skips, one assertion failure and
zero unexpected failures. The sole failed method was
`ChatTabRootTransferTests.testMountedPaneFallsToRoadmapOnTheSecondDepartureButNotOnMount`
at line 267 (Chat instead of Roadmap on the later last-sibling departure).
All 27 browser controls, Notes and all five Pinned Links methods passed in
that same run. The failing case preceded the browser suite; this chronology
does not establish a cause or certify that no indirect regression exists.

Unchanged entire RootTransfer-class isolation then passed 23/23 naturally in
7.728 seconds at the same source pins, including mounted Roadmap and opt-out
Chat contrasts. The fixture already polls the requested semantic pane state;
no deadline/assertion or production change is justified by this observation.
The failure mechanism remains UNKNOWN. A foreign tabreorderfix full suite
started after the retry's clean launch; overlap is retained but not attributed
causally. One next full normal attempt requires a fresh serial holder check;
filtered isolation never substitutes for the mandatory shipping gate. Neither
failed full run produced a commit or land, and bounded shipping remains pending.

### Byte-exact root review control, before treatment

The subsequent normal full gate passed naturally in 539.583 seconds at exact
ten-file pins and committed candidate `c531d939`; it has not landed. A new
source review found that the selector setter uses Swift canonical String
equality, while the explicit Go root request is byte-bound. Canonically
equivalent but byte-distinct roots can therefore leave the old selector and
its cached inspection/content in place. Whether two such paths resolve to
distinct files on a particular volume is not asserted.

Before any correction, B1/B3 gain a synthetic injected control: calibrate two
roots as canonically equal but UTF-8-distinct, load the first inspection/item,
then select the second. Pass requires storing the second exact root bytes,
clearing inspection/item/index without implicit dispatch, and delivering those
new bytes on the next explicit Inspect. The old model is frozen for this
control; production assertions, contexts and deadlines are not weakened.
Current source review is a candidate finding, not a measured RED. Hold land
until the actual control and any required narrow treatment are qualified.

Actual unchanged-model control: one executed method, five intended assertions
failed, zero unexpected failures; natural exit 1 in 42.931 seconds including
the debug rebuild, exact ten-file pins. Healthy inspection/read and three
recorded fixed-argument invocations calibrated correctly. The setter retained
the first root's 19 bytes instead of the second's 20, retained the old
inspection/item/index, and sent those old bytes on explicit re-inspection.
This convicts selector/cache identity, not a filesystem alias or data-loss claim.

The narrow treatment changes only three root comparisons to UTF-8-exact
equality: the setter and both completion guards. Existing generation,
operation, item and protocol admission remain unchanged. Restored affected
suite: 28/28, zero failures, natural exit 0 in 40.427 seconds with exact pins,
including the new byte control, existing stale/caller cancellation and actual
bounded process controls plus mounted bitmap/scroll checks. Independent source
review of the three-comparison delta is clear. The final-byte full normal hook
and source land passed as recorded below; the earlier c531 pass was not reused.

## Final bounded source acceptance

Source accepted as `47a798c8ca7119aad7366461b7a8ba5d1781e738`, rebased normally
from tested amend `a50bbd07`. Complete unfiltered normal Swift hook plus all
applicable hooks naturally passed in 504.297 seconds with exact ten-file pins.
Normal immediate DRYRUN land naturally returned 0 in 0.781 seconds; eight
Swift files and this pre-closeout ledger were byte-exact after integration.
The actual incoming parent was `69cfb57a`. Strict comparison preserved raw and
semantic outside-752 data, all eight prior tasks and four prior comments;
the bounded task was still pending during source land.

Close only `t-b5737240` for the explicit desktop archive reader through the
normal selected roadmap/doc record. Original task `t-6107f286` remains pending:
Cursor preview/conflicts/Apply consent UI, actual export grammar/pilot, setup,
handoff and rollback are not qualified by this reader. Mission 752 stays open.
The prepared next Cursor preview is a different untested unit.

All initial negatives remain private and graded, including wrong-toolchain
compilation, setup/admission/caller/epoch controls, invalid pixel export path,
the six Notes/Links-method full negative, subsequent one-method pane-fallback
full negative, and their unchanged 33/23 isolation passes. Those full failures'
mechanisms remain UNKNOWN. A shared XCTest preferences namespace is a known
collision channel, not established incident causality. No assertions, skips,
deadlines or source policies were weakened to obtain final acceptance.

Receipts and logs are in the private browser evidence directory:
`normal-commit-byte-final-receipt.json`, `normal-land-byte-final-receipt.json`,
`source-land-roadmap-verification.json`, and the named before/restored records.
The land tool completed successfully; a subsequent wrapper store of an absent
session identifier failed separately and did not change the saved exit-0 land
receipt or exact source verification. No source replay was needed for that.

No provider call, owner archive access, account/history merge, permission,
phone action, installed app restart, install or push was performed. Debug
build/test and synthetic off-screen initial/scrolled rendering are qualified;
release build and live owner-app behavior are not claimed.
