---
mission_id: m-3b5a01df
task_id: t-76382176
---

# Reconcile the preserved local-link changes against current renderers

Status: initial inventory and focused handler qualification complete. Normal
commit-hook outcome is retained in the commit receipt; integration remains
coordinator-owned. Mounted SwiftUI/list
activation remains UNKNOWN.

## Trigger, preserved source and scope

The owner chose to keep all preserved work. The coordinator assigned a read-only
inventory of four unique revisions in the original `codex` workbench before
qualifying any residual. These revisions were absent from main by ancestry;
absence alone does not establish that their behavior remains needed. The
original `agent/codex` head `c4904ee7` and its dirty managed guidance remain
preserved. The initial inventory made no source changes and executed no tests or native UI;
subsequent handler controls and the narrow treatment are reported below.

The inspected accepted base is `fdb72dde`. Bounded task: `t-76382176`. Current source and saved design
records are evidence of implementation and prior reported acceptance; this
review does not convert historical prose into a newly witnessed native result.

## Four revisions and their present disposition

| Preserved revision | Original mechanism/change | Current source evidence | Bounded disposition |
| --- | --- | --- | --- |
| `ed5cfa9a` | Rewrote absolute local Markdown URLs as `commandem-chat://openlocal?path=...`, decoded them through FileLinkOpen, and added an app-level fallback for a reported SwiftUI bypass of inherited OpenURLAction. | `FileLinkOpen.swift` recognizes absolute schemeless/file URLs directly. `MarkdownText.swift` retains ordinary merged selectable Text; it does not encode openlocal. Current app handles other commandem-chat actions but does not implement the old openlocal fallback. | The custom scheme is not present and must not be replayed merely because it was proposed. Current direct AppKit/settled paths are implemented; mounted SwiftUI local-link activation needs its own delivered control before supersession or treatment. |
| `0d2537e5` | Passed a direct local-file callback into MarkdownText at chat call sites and disabled selection only for local-link text segments to avoid application reactivation on local link clicks. | `ChatTranscriptViews.swift` MarkdownText user/assistant calls have no such explicit callback; the surrounding transcript uses inherited OpenURLAction. `ChatListView.swift` documents a separate NSHostingView root for every row and that environments do not cross it. | Callback wiring is not source-equivalent. Whether the actual selected SwiftUI/list route misses requires a mounted real activation witness; no current defect is inferred from static absence alone. |
| `0fdc2dfc` | Added a selectable non-scrolling TextKit leaf only for local-link textual segments, consuming clicks inside the process rather than Launch Services. | `MarkdownText.swift` renders merged textual segments using selectable SwiftUI Text. `TranscriptDocView` and active `AppKitTranscriptView` have direct local URL delegates, with existing FileLinkOpenTests for both. | Settled and active-AppKit local routing is covered by existing implementation/tests. The old leaf's selectable SwiftUI use case remains distinct and UNKNOWN until the production mounted path is tested; do not compose chat rows inside TranscriptDoc or restore broad AppKit structure speculatively. |
| `c4904ee7` | Introduced a global GURL Apple-event receiver, deferred URL queue and router to intercept links before WindowGroup scene creation. | Current `CommandemApp.swift` has WindowGroup onOpenURL, external-event claim/reuse, and first-URL cold-launch reconciliation. `DockMenu.swift` retains its folder-open path rather than the old global receiver. Mission711 records separate native scene-claim omission controls and cold-launch reconciliation `d5cffbaf`. | The old global-handler proposal conflicts with the accepted scene architecture and is excluded from this reconciliation treatment. This is not blanket proof of all deep-link behavior: Mission711's assembled Dock/Shortcuts task remains open. |

Current path references are all under `menubar/Sources/CommandemMenuBar/`:
`FileLinkOpen.swift`, `MarkdownText.swift`, `ChatTranscriptViews.swift`,
`ChatListView.swift`, `ChatTranscriptDoc.swift`, `AppKitTranscript.swift`, `CommandemApp.swift` and
`DockMenu.swift`. Relevant current tests are in
`menubar/Tests/CommandemMenuBarTests/FileLinkOpenTests.swift`.

## Existing accepted records and what they establish

At the inspected base, Mission521 `m-3b5a01df` and its three original tasks
were done. This bounded continuation moved the Mission to now. The roadmap
writer backfilled stable IDs without changing historical titles or done states.
Its original design is
[the original local-link design](design-520-chat-local-file-links.md).
The saved record reports eleven focused tests, a settled-document click,
full native acceptance and an installed release. The new review does not
reopen that historical result globally or claim that it certified every later
renderer configuration.

Mission653 `m-026f7e35` is done, with `t-471d3eaa` and `t-e80d495f` done.
[Its causal design](design-653-local-report-links.md) identifies the later
active AppKit delegate omission, reports its native delegate RED/GREEN and
actual FileOpenRequest creation, and records an installed artifact. That
same design explicitly leaves the isolated SwiftUI ChatList row-host path
unqualified. Those claims are complementary, not contradictory.

Mission711 `m-b0ab227a` is marked done; its accepted source and native scene
fixture have distinct limits. Task `t-7f57e576` still names unfinished
assembled native URL/Dock/Shortcuts verification. This unit does not change
its acceptance or resurrect the discarded global URL handler.

## Mounted route qualification remains a separate unknown

The coordinator prohibits external-app activation, focus stealing, and passing
file or loopback URLs to LaunchServices. No native press is planned. An
accessory/offscreen production mount without orderFront or activation may
qualify rendered-link readiness, but locator-only evidence is not route
RED/GREEN. Actual SwiftUI activation remains UNKNOWN. A future qualification
must use the separately frozen preregistration and actual production mounted
SwiftUI Markdown/row or separately hosted list-row path. The first requirement
is a known-working rendered action delivered through the SAME locator and
activation pipeline. A missing locator, unsupported action, compile failure,
wrong fixture instance, lost routing context or failed calibration is
INCONCLUSIVE, never the product RED.

Local absolute path with spaces and a local file URL must each dispatch once
to the exact injected pane action. HTTP and remote-host file opposites must
not enter that callback. All external launch intents must be intercepted
before OS effects; an inherited SwiftUI OpenURLAction alone is insufficient
as the only interception guarantee because its possible bypass is the subject
under test. Do not add a handler inside the separate row's fixture if production
does not supply it: that would deliver the proposed treatment in the baseline.

An unexpected baseline PASS refutes that mounted route's proposed residual.
Only a delivered, calibrated local dispatch failure permits a narrow source
change. Preserve the current typed destination, containment, pane/tab routing,
composer flush, external-file policy and AppKit document implementation.
Retain exact frozen activation for matching GREEN and a private omission RED.
Any encoding changes additionally require literal-percent/reserved-character
identity controls. No encoding rewrite is assumed necessary in advance.

The render contract remains merged textual segments with cached pure parsing;
no filesystem/process/preference reads per row or body and no composed chat
rows embedded in the transcript document. A conditional local-segment leaf
requires meaningful mounted layout/selection/copy evidence, not just a helper
callback test. No product change follows from an unqualified fixture.

## Written-first handler hypothesis: later convicted by the baseline below

A newly identified source hypothesis concerns the shipped pure handler in
`FileLinkOpen.localPath(fromMarkdownURL:)`. It reads Foundation `URL.path` and
then applies `removingPercentEncoding`. If Foundation already decoded a path
component, a literal filename containing percent-escape text could be decoded
again and retargeted. At preregistration, static inspection was suggestive
only; no product change was justified before the actual H0/H1 results below.

Criteria H0/H1 were appended to the private preregistration before control
authoring. H0 covers ordinary absolute/schemeless and local file URLs,
rendered Markdown spaces/Unicode and normalization; existing AppKit/settled
delegate routes remain controls. HTTP, custom-scheme, relative and remote-host
inputs must remain outside local routing, without invoking external actions.
H1 uses genuine Foundation URLs and rendered Markdown destinations for names
literally containing `%20`, `%2F`, `%25` and nested percent text. Independently
authored literal expected paths must equal the production handler's result,
and its injected local callback must fire exactly once. A mismatch must come
from the real current function; compile, selector or fixture failure is
INVALID. Percent names are identity controls, not permission to invoke an
external URL or open an actual owner file.

Only after an actual H1 RED may root implement H2's minimal encoded-path /
exactly-once-decode correction. Freeze the matrix and require matching GREEN
plus all H0 and refusal opposites. Preserve absolute/host/scheme checks,
standardization and current destination/project/pane policy. Do not change
App/Dock/Snapshot/global handlers or transcript-document rendering. The
result would qualify only exact-path handler identity for the tested URL and
Markdown cases; it would not establish real SwiftUI clicks, OS activation or
all-mode renderer equivalence. Unexpected baseline PASS refutes this
hypothesis instead of inviting a guessed fix.

## Bounded roadmap record

The roadmap verb assigned continuation task `t-76382176` through the registered
workbench project. It remains pending coordinator integration; the three
original done tasks retain their titles/states and historical acceptance.
Only this reconciliation and handler-identity task caused the Mission's
current now status. No claim of all-mode renderer equivalence is made.
Mounted SwiftUI/list activation stays explicitly UNKNOWN, and Mission711's
assembled entry-point follow-up stays open. Future qualification must respect
the no external activation/focus-steal boundary and discriminate actual input
delivery before any further product change.

## Criteria frozen before current controls

The following is a historical preregistration, not evidence of mounted
execution. Its initial candidate UI paths were superseded by the separately
approved narrow FileLinkOpen contrast. Actual environment limits below govern
claims; private-cache intent did not make the SwiftPM source cache private.

# Legacy local-link reconciliation: criteria before mounted controls

Trigger: owner kept four unique legacy revisions; coordinator assigned current
source comparison and only real residual qualification. Old source/receipts are
preserved, not replayed as a claimed new result. Current base fdb72dde.

## Inventory and scope

The custom openlocal scheme/direct-handler/inline TextKit proposals are absent
on main. M653 AppKit and settled delegates already route exact paths through
current typed FileLinkOpen. This covers those demonstrated paths, not whole
renderer equivalence. Current SwiftUI fallback inherits OpenURLAction, and
ChatList hosts rows in separate NSHostingViews; activation there is unverified.
Both optional renderer flags default off in source; installed mode is UNKNOWN.
M711 native-qualified scene reuse/cold-launch reconciliation supersedes the old
global GURL workaround. No globalhandler/CommandemApp/Dock/Snapshot replay.

Preserve three dirty guidance files byte-exact/uncommitted and the original
agent/codex branch under backup. Use a fresh branch in SAME existing bench from
whole accepted main. Only approved residual paths MarkdownText.swift and
ChatTranscriptViews.swift, a uniquely named mounted fixture, causal record and
selected roadmap task are candidates. Current file destinations, pane/tab
selection, composer flushing, containment and AppKit document renderer remain
unchanged. No per-row hot reads or composed rows inside transcript document.

## Required mounted discrimination before production treatment

G0: fixtures use private support/HOME/cache and explicit synthetic mode, no
provider, live app or global settings/state. No native action before compile
and fixture selectors/controls are qualified. Freeze source/test/tool/env and
exact path/scheme inputs before execution; record actual selector case count.

L0 positive calibration: mount the actual production SwiftUI Markdown/row or
actual separately hosted list-row path. Locate the rendered link in that owned
fixture and deliver a real rendered-link activation, not a direct helper-only
call. A different known working rendered action must be observed through the
same activation pipeline; otherwise missing local dispatch is INVALID, not RED.
No OS browser launch: fixture traps external intent without external effects.

L1: a rendered synthetic absolute local Markdown link including spaces must
call the pane's injected file action exactly once with the exact decoded path.
Separately test local file URL, HTTP and remote-file host opposites. Explicitly
name tested mounted route; never infer all renderer paths from one helper.

L2: if local dispatch misses on unchanged current code while L0/calibration
passes and no setup/delivery/identity error occurs, preserve that actual RED.
Unexpected baseline PASS refutes this route's proposed residual: record its
supersession evidence instead of forcing a fix. Locator/activation/compile
failures stop that arm as INCONCLUSIVE. No product fix from an inconclusive arm.

L3 conditional minimal treatment: only convicted route gets an in-process
handler, preserving select/copy behavior and current routing policy; never
revive obsolete scheme/deep-link architecture without separate conviction.
Exact same frozen real activation control must turn GREEN; HTTP/remote-file
opposites and currently working AppKit/settled routes remain correct. A private
omission control must restore the dispatch failure, not merely a compile error.
Literal percent names must preserve identity if any encoding layer is touched.

## Acceptance and claim limits

Targeted Swift family plus compile check, meaningful mounted/snapshot evidence
for any UI change, applicable normal hooks; full unfiltered Swift belongs to
coordinator integration. Native builds at most2machinewide, own.build, nice10
/jobs2, board start/done, own current-holder checks. Never infer release from
historical PIDs or terminate foreign processes. A mounted in-process fixture
is not proof of physical clicks in every installed mode or OS version.

Retain per-criterion verdict, source/raw hashes, counts and owned closure;
record negative/invalid results honestly. If all four goals demonstrably
superseded, a doc+selected-roadmap reconciliation unit may close bounded review
without runtime changes. Otherwise name remaining unqualified routes; no
false full supersession. No providers, capture, install, push or root land.


## Coordinator boundary and handler-layer contrast, before controls

Coordinator explicitly prohibits external-app activation/focus steal and any
file/loopback URL passed to LaunchServices. Capturing OpenURLAction in a test
target is permitted, but cannot by itself certify containment of the suspected
framework bypass. Therefore actual activation remains UNKNOWN unless a safe
handler-only instrument proves delivery; no native press is currently planned.
Locator-only production mounts may establish rendered link readiness, never
route RED/GREEN. Use accessory activation policy/offscreen owned windows and
no orderFront/activate, no installed app or global preferences.

A separate concrete source hypothesis concerns path identity in the shipped
handler: localPath first reads Foundation URL.path then removes percent
encoding again. Literal percent-escape filenames may therefore retarget an
existing local path. This is only a hypothesis until real current-function
controls fail. It is related to the legacy scheme round-trip risk, but the
legacy scheme is not shipped and will not be restored.

H0 pure positive: current ordinary local absolute/schemeless and local file
URLs, rendered Markdown spaces/Unicode, normalization and existing rendered
AppKit/settled delegate controls pass. HTTP/custom schemes/relative/network
hosts remain refused by local routing; no external action is invoked.

H1 exact filename identity: construct genuine Foundation local URLs and
rendered Markdown destinations whose filenames literally contain percent
escape text (including %20, %2F, %25 and nested percent text). Require the
exact authored decoded-once path and one callback to the injected local
action. Direct construction of the expected literal path independently
anchors the assertion. At least one current-source mismatch must appear
through the actual production function, not a substitute helper. Compile/
setup failures are INVALID. Freeze named tests/source before execution.

H2 conditional minimal routing change only after H1 RED: use an unambiguous
URL encoded-path source and exactly one decode; preserve absolute/remote-host/
scheme guards, standardization, destination choice and current registered
project/pane policy. The same unchanged H1 matrix must turn GREEN, H0 and
external opposites must still pass. Record precise URL/Markdown cases; no
claim about real SwiftUI clicks/OS activation follows from this pure layer.
No source change to App/Dock/Snapshot/global handlers or transcript document.

If no real handler residual is convicted, preserve honest reconciliation and
remaining mounted activation UNKNOWN; do not manufacture a product fix.

The roadmap verb assigned stable IDs to the three historical tasks while
adding this continuation; their titles and done states remain unchanged.


## Actual unchanged-source H0/H1 baseline

The first focused run ended naturally exit 1 after a cold build (1188.872 s).
All seven named tests started and terminated: four H0 methods PASS and three
literal-percent H1 methods FAIL. All 66 identity case/form diagnostics and six
opposite diagnostics arrived, including real production Markdown URL runs.
Exactly 88 failures were the two exact-path assertions for each of 44 literal
case/forms; no constructor, parse-count, handler-admission or callback-count
assertion failed. Thus the current function retargets literal filename identity
rather than refusing input or missing a callback. This qualifies H1 RED.

Raw SHA-256 071014265ccbefcb98d064e2700e01a320c82437c749db0c7ad6b4f9827ad539.
All frozen sources and three preserved guidance files stayed exact. No app,
window, UI input or external opener was invoked by these pure controls.
No production fix has been applied at this baseline boundary.

Before treatment, a separately frozen eighth method checks existing encoded
separator/local-host/query/fragment/semicolon/trailing-directory/file-base
behavior with independent literal expected paths, on the unchanged production
function. Invalid UTF-8 fallback is not certified by this arm because no
independent precise expected string was established. The first seven methods
remain byte-identical. Only after that compatibility calibration passes will
the encoded-path accessor change; matching must rerun all eight methods.


## Compatibility calibration before treatment

The separately frozen eighth method passed on unchanged production: exit 0,
17.804 s, one unique method PASS, eight exact identity diagnostics, no errors.
Raw SHA-256 2b6958e0e77e6810eab39ad4a4434253940f7d76a08325f94b1dee93c1297e9c.
The original seven-method source prefix stayed exact. Encoded slash, localhost,
query/fragment, semicolon, trailing directory and original based URL behavior
therefore have independent pre-treatment calibration.

Only after the qualified H1 RED and this calibration, the treatment switches
from already-decoded URL.path to URL.path(percentEncoded: true), followed by
one decoding step. Scheme/host/absolute-path guards and standardization stay
unchanged. Matching must now pass all eight methods without oracle changes.


## Actual matching and affected verdicts

H2 PASS: matching ended naturally exit0/64.775s, all eight methods PASS,
80 identity/opposite diagnostics, zero errors. Raw SHA-256
0f781dd55ca2c85539b5473fbd32ef0bf35d68c3737c0a07e06c9738324457ef.
The three baseline-failing methods now pass with unchanged assertions and
independently authored expected filenames. The compatibility method also
passes; no oracle or guard was relaxed to fit the treatment.

Affected PASS: all 18 existing FileLinkOpenTests plus eight new methods ended
naturally exit0/6.570s, 26 PASS/0FAIL/0SKIP. Raw SHA-256
51361c5fba5e12becd5f8c72f9e19cbe761759d2c9b645a4cbe9e47c1b5c712c.
These include actual AppKit/settled delegate callbacks and a temporary pane
preview request. They do not establish physical/native activation.

| Criterion | Actual verdict |
| --- | --- |
| H0 ordinary identities, real Markdown parsing and refusal opposites | PASS before and after treatment |
| H1 literal-percent identity | Qualified RED: 88 exact-path failures; each of 44 literal case/forms dispatched once |
| Pre-treatment finite compatibility arm | PASS: one method/eight independently expected paths |
| H2 same matrix after one-line accessor change | PASS: eight methods/80 diagnostics/zero errors |
| Existing affected delegate/destination controls | PASS: 18 methods |
| Mounted SwiftUI/list activation and installed all-mode behavior | UNKNOWN: no activation attempted |
| Full unfiltered Swift/integration | NOT RUN by this lane; coordinator merge batch owns it |

All phase source inventories remained exact. Process leaders were joined;
this is not a complete descendant census or whole-machine quiet certificate.
The new eight methods are pure, with no app/window/preferences/filesystem
fixture. The existing affected class contains two preference writers and
process-static changes; it ran under private HOME, CFFIXED_USER_HOME and
support paths. Do not call that whole class preference-free. Its handlers use
injected callbacks and a synthetic Markdown pane request, not external launch.

Runs used nice10/jobs2, own .build, private home/support/module-cache paths;
SwiftPM source cache was shared. Saved argv pins /usr/bin/swift, not the
compiler binary/hash, so complete toolchain pinning is not claimed. Invalid
UTF-8 fallback remains outside certified cases. No external app, installed
process, LaunchServices action, provider, capture, installation or push was
part of this qualification. No Markdown/view/scene/Dock/global-handler or
routing-policy source changed. Original source/guidance/receipts are retained.

Treatment source SHA-256 db7a8a0c71c159f9a0a1e6d50aa1f701d513c479111b13d2f1da10b3a4d8a4cc.

New fixture SHA-256 50e2124a362f8e522eb31cbb89ee69ac20a4b9a0c35715aa6b116b87d5654fb0.



Focused design-ID gate PASS: TestNumberedDesignDocsCarryStableMissionID ended
exit0/16.494s, one PASS, no FAIL/SKIP. Raw SHA-256
3e3aecdf5e8e9833c8ed4059effe7ad074f16ebaff60d11589f8862ff088e5cd.
This is a focused metadata check, not a full CLI/e2e acceptance run.
Normal hooks must run at commit without bypass; their actual receipt and
ready commit head are retained privately and posted to the project board.
