# Roadmap as a project homepage

Status: owner-approved phased work. Exact-project aggregation, the bounded v1 API/generated contract and native receiver are qualified prerequisites. The bounded native Roadmap news source, finite synthetic mounted qualification and final unfiltered application suite are accepted below; canonical handbook browser assertions and the focused Go browser group are accepted below; normal integration/install remain pending. Older paging and a universal live-update guarantee remain outside this slice. See docs/design-875-project-activity-scope.md and docs/design-875-project-news-contract.md.

The owner wants a scrollable live project-news area at the top of each Roadmap. Make the page answer what changed, what needs attention, and what is next. Preserve the Roadmap route, mission references, clickable pulse, next action and existing engineering-health information.

## First visible slice

Add a compact Project news card near the top, initially showing three to five meaningful recorded updates. Use the same elevated card surface and theme vocabulary as the rest of Roadmap. Each row carries an event time, source and link to the underlying run, commit, deployment or check transition. Related failure/recovery events may be grouped while preserving their source records; no existing incident-correlation model is assumed. Urgent decisions remain easy to find alongside the feed. Missions and campaigns remain directly below the overview.

New updates must preserve the reader's position: show a new-items indicator instead of moving their scroll. Provide a full Activity destination and explicit older/end/unavailable states. Preserve last-good rows on refresh failure with checked-at and stale/partial information. Refresh only while visible, coalesce requests, bound each request, and fence responses on project changes. Read-only browsing must not mark Board messages read or perform notification/approval actions.

## Existing code to reuse and qualify

The existing internal/activity events and legacy native ActivityFeedView provide recorded commits, runs, check transitions and deployments. That Activity view retains its mount/manual-refresh behavior. The v1 project-news projection has its own exact-project endpoint, generated payload and additive CLI receiver; the private native Roadmap leaf now consumes that projection without replacing the Activity view or its Find contract.

The original source audit identified global run/check/directive reads and source/output limiting before project selection. Synthetic real-CLI controls convicted these mechanisms, and the exact-project GatherProject unit corrected them with bounded reads and whole-result refusal. See docs/design-875-project-activity-scope.md. This is evidence of mixed-project output, not a separately proven privacy incident. The legacy native Activity refresh path still maps failure to an empty list; the new Roadmap news reader instead preserves last-good rows and exposes the refresh failure.

Roadmap has a history of ideal-height/nested-lazy layout wedges. Do not drop a large composed Activity list into its scroll hierarchy. Use a bounded independent leaf, retain the outer scroll allocation and lazy/document boundaries, and measure with the real mounted hierarchy. Keep draft, selected mission and reading anchor stable during updates.

## Reviewable phases and opposing controls

1. Qualify exact-project filtering for every event kind before limits, including a healthy selected-project event after many unrelated newer events. Retain read-only/process/tree controls and bounded local process ownership.
2. Define one versioned Go feed projection and generated TS/Kotlin/C# types for clients, with source fidelity, partial/stale states and an honest older-page contract. Reuse authenticated read scope; do not invent per-project ACLs the server does not implement. This is the intended shared seam; implementing every client consumer does not block the compact native prototype.
3. Prototype the compact native card using synthetic events. Compare short/tall windows, light/dark/authored themes, empty/error/partial/recovery, project-switch races, many updates, scrolling older, reduced motion, editor/selection continuity and request cancellation. New-items delivery must be demonstrated without reader jumps.
4. Review screenshots and the sample controls before broad rollout to desktop/web/mobile. No provider summary is required for the initial recorded-event feed; routine token/tool output does not become project news automatically.

Confidence: exact-project aggregation, the versioned API and native receiver have separate source-bound controls and receipts. The private native leaf has reviewed source, mounted news/mission reading-position observations and root-reviewed synthetic images; its narrowly scoped draft qualification is recorded below with the matching three-case result. The final unfiltered application suite is accepted with its exact scope below. These finite observations do not substitute for normal integration or install verification. Original failed and invalid runs remain retained. No owner-history or provider validation is claimed.

## Native visible slice: source and finite qualification (2026-10-20)

The private native prototype adds an independently observed leaf beneath the
existing full Roadmap header and above the existing Glance content. It retains
the fill-only pane host and the Roadmap's document/lazy boundaries. At the
prospective height thresholds, it uses a 180-point reader, a 48-point compact
popover launcher, or no leaf when the available region is below 288 points.
Those are allocation inputs, not measured mission-document viewport sizes;
padding and Glance controls consume additional space.

The reader stages changed snapshots behind an explicit Show latest updates
action. Failed refreshes retain last-good rows and state their cause. A shared
token owner admits at most two active or physically retiring readers; hiding
one placement releases only its own token. The current Reader's single visible
flag reproduced two survivor failures before the token-owner treatment; the
same observers plus the existing reader/transport checks passed 43 tests.
Window visibility is qualified separately: the original observation helper
failed retained-window close/reopen, and the repaired helper passed the same
12 controls. Physical text caps were qualified with a known-bad Character cap
that the same observer rejected, followed by 13 matching checks.

Displayed titles are capped at 1024 UTF-8 bytes, kinds at 64 and times at 96,
before TextKit receives at most five rows. Huge combining sequences cannot
turn a character cap into an unbounded allocation. Native links carry only a
local snapshot row index. Recorded-event details may open a bounded explicit
HTTP(S) source; legacy event labels never become fabricated run identifiers.
The v1 feed remains a recent retained snapshot with no older paging.

The mounted controls found and corrected two concrete integration causes.
A transparent SwiftUI Group distributed the visibility background into its
conditional branches: first reader publication dismantled the old probe and
cancelled the same request. A bounded lifecycle trace observed that sequence
before any response. Giving the background one concrete ZStack owner passed
the unchanged lifecycle observer. Separately, the region accessibility ID was
inherited by its child buttons. Complete accessibility traversals found the
visible Refresh and Show latest buttons under the parent ID; explicit child
containment restored the apply ID without changing the actions.

Mounted primary/full controls now retain nonzero news and mission scroll
positions and selection through repeated unchanged snapshots, staged updates,
errors and recovery. Explicit apply replaces only the news document. Glance
retains its anchors through an error. These are synthetic mounted observations,
not a claim about the earlier owner's hang. A Glance fixture with only one row
could not scroll; giving the same observer five rows supplied the missing
precondition without changing product allocation.

The first two geometry checks measured a 180-point reader with a 426-point
mission viewport, and a 48-point compact launcher with a 224-point mission
viewport. Their first screenshot attempts passed state checks, but visual
review rejected the PNGs: the owned-content cache omitted the window background
and left large transparent regions. This was a capture-instrument failure;
those raw images remain retained. Additional captures were held until the
corrected original two images were independently viewed and graded. The
subsequent capture qualification below resolved that bounded instrument gap
without a product color change.
The corrected capture sample passed both palettes with the original pixel
thresholds after a tiny control exposed two capture-instrument issues: the
bitmap color setter did not deliver the intended opaque fixture pixels, and
calibrated color readback shifted sRGB values. Explicit known sRGB input and
canonical readback qualified the unchanged compositor. Both original images
were then viewed and graded; the raw alpha layers remain separate evidence.
The same ReadingState observers also rejected two deliberately wrong cases:
early application of a delivered staged snapshot failed only news equality;
actual mission-document reinstallation failed only mission equality. Each
control restored the complete source set after natural process closure.
Complete task-action AX discovery was negative even with a physically
contained and ordered synthetic window. The same owned content visibly carried
the task caption, so that negative discovery did not justify changing product
accessibility or layout. A separately admitted OCR image used the exact full
raster, known Refresh/Roadmap positives, the same blank-image negative and
measured pixel/root/window transforms before any local action was attempted.

Three later failures named test-instrument causes, with their original results
retained. First, the application event queue reconstructed NSEvent eventNumber
and Double timestamp fields while retaining the point/window. Queue-only
controls reproduced that normalization. A local UP-event CG metadata nonce and
integer timestamp survived both integral and actual fractional-point controls;
the wrong-tag opposite was rejected. This qualified queue identity only. No
CGEvent was posted globally, and actual field opening and public native editor
selection remained separate observations.

Second, the full companion capture's sparse 456-point grid found zero opaque
colored pixels, although an exact canonical full scan found 1,420 in the same
960,000-pixel raster. The actual composite preserved that foreground. The
observer retains its grid and thresholds, then performs a bounded byte search
for one real off-grid opaque colored pixel when the grid sees none. It checks
preservation and result opacity at that same coordinate. The exact same raw
image passed against its real composite and failed foreground preservation
against a same-size background-only result; the existing 2x2 controls also
remained discriminating. This fixes a sampled-observation blind spot, without
ignoring the foreground predicate or painting substitute UI.

Third, fixed-configuration OCR of the actual full-companion artifact reported
`Add task..` at confidence 1. The original fixed caption set admitted only the
Unicode ellipsis and three ASCII dots, so it refused this visible target. The
instrument adds exactly that observed two-dot literal; it retains confidence
at least 0.5, one eligible target, both Refresh and Roadmap positives, the blank
negative, actual mission-clip containment and fresh installed-state checks.
There is no fuzzy caption matching, guessed coordinate or product label change.

The matching three-case run passed all three methods without skips; its bounded
draft result covers unsent task drafts in primary/full-companion Roadmap and a new-mission
draft in Glance through received same/staged/error/recovery transitions. Native
field/editor identity, selection and first responder are observed separately
from task backing restoration through the installed `mission/1` and `mission/0` links;
Glance uses actual Add-enabled empty/text/whitespace opposites. This result does
not cover comment/title/due drafts, submission, or explicit apply with a live
draft. The final unfiltered application batch is accepted below; the original
normal integration and install
verification remain pending. Scripted closed results do not
establish child/FD ownership; that claim belongs to the separate real transport
controls. M875's visible-layout task remains open until its remaining gates
complete. Preregistration, source pins, raw failed controls and subsequent
results are retained under the local orchestration evidence directory for
`codex-project-news-native-ui-20261020`.

## Final native batch and browser qualification

The normal d1ca source on whole903 completed the unfiltered native suite naturally in 969.083 seconds: exactly 3,867 method identities, 3,809 passes, the 58 expected skips, and zero failures. All 1,183 native source paths and hashes stayed exact. An independent parser checked starts, terminal statuses, the full identity set and every ID-bound skip reason; root reviewed the reasons, including the unchanged disconnected-device category without exporting its identity. The four new skips are explicit lifecycle/capture opt-ins, not passes. The separately admitted sample images and strong three-case draft controls remain independent receipts.

Buffered output paused before the snapshot test footer. A one-second sample identified XCTest waiting for its render subprocess; that unchanged test had previously passed in 271.107 seconds. The helper finished naturally in this batch, with all three observed owned native processes absent afterward. No deadlock, source regression or performance improvement is attributed from that observation.

The source-bound handbook amendment preserves 187 prior review keys, all 327 old surface records and historical citations, adding ten explicit contracts and six controls. Site verification and reference unit/search gates pass. The original local browser accessibility gate twice timed out during its first Page.navigate, after its planted-defect self-test but before handbook assertions; reference richness was not reached. These failures remain evidence. The retry's immediate resource check found a remaining owned process group; a later check recorded its natural disappearance without changing the original receipt.

A separately admitted finite contrast delivered the same 157-byte healthy fixture through a data URL, with a real wrong-marker opposite rejected by the same observer. Its HTTP counterpart passed Node preflight with the exact bytes and emitted the intended CDP Network request, but the owned HTTP server received no browser request and Page.navigate did not reply within the unchanged 30-second bound. Guarded samples of the owned browser and network helper passed their identity opposites; their stacks showed generic waits and stripped offsets, so the specific cause remains unknown. The diagnostic closed its servers and joined its owned browsers after targeted termination; this is scoped cleanup, not natural browser acceptance. It neither changes nor passes the original handbook assertions. The original failures remain retained; subsequent qualification is recorded below.

## Handbook browser qualification follow-through

A controlled fresh-profile HTTP pair adding only the macOS QA flag `--use-mock-keychain` delivered the exact response and rejected the wrong-marker opposite. The test launchers request that storage provider without changing product browser permissions or navigation deadlines; this does not establish an internal keychain call or the cause of every historical timeout. See [the bounded evidence and limits](design-875-handbook-browser-keychain.md).

The canonical JavaScript gates then passed: docs accessibility/findability in 34.832 seconds (11 task cases, eight ringed keyboard stops and nine semantic pages), and reference richness in 22.251 seconds (62 observations across 11 pages). Root reviewed desktop dark and narrow light screenshots. These are scripted browser observations, not a live screen-reader or human usability study.

The Go Docs leaf passed after the same test-only launcher change. The unchanged Launch guard then failed before browser actions because it expected 39 pages while the current reviewed producer defines 41. Two previously landed authored pages explain the stale guard. Its replacement checks exact filenames, with passing controls for the healthy set and rejection of missing, extra, duplicate and same-count substituted pages. The real 320-pixel Launch case passed that inventory guard and reached the browser, where its horizontal-overflow assertion failed. A reversible same-page DOM contrast measured the cause: this batch expanded the primary notice to a full 40-character source revision, whose unbroken inline code extended beyond the 320-pixel viewport. The page measured 351 pixels wide; adding only `.notice code { overflow-wrap:anywhere; }` reduced it to 320, and removing the rule restored 351 with the same text hashes and exact original code geometry. The scoped rule is now applied, with only that page’s reviewed content digest updated. The ordinary matching Docs case passed; the full focused follow-through is recorded below.

The first complete focused Go browser group is retained as a failure: 151 test identities, 113 passes and 38 failures, including two failed parent aggregates. Thirty-two narrow-page leaves reported overflow; the reference-index narrow case also reported the stale coverage guard. The shared caption contrast measured 341→320→341 pixels with unchanged text after adding and removing only `.review code { overflow-wrap:anywhere; }`. That shared rule and its single reviewed stylesheet digest are now updated. Two original guide/reference narrow cases then passed and their fresh images were reviewed. At that run, the reference guard expected 525 entries although main already had 544 and this slice added one reviewed Project news entry. Subsequent strict source-identity and ordinary reference/offline qualification is recorded below; the original offline negative verdicts did not localize their exact cause. No failed full-group receipt is regraded as a pass.

## Final focused and canonical acceptance

The corrected complete Go prefix `^TestSite(Docs|Launch|Reference)` finished naturally in 192.170 seconds: all 157 exact test identities passed, with zero failures or skips. This preserves all 151 prior identities and adds six strict reference-inventory controls. All 104 per-test screenshots were archived and independently checked against the actual Go log, exact filename, bytes, hash and dimensions. The first artifact grader falsely matched reference settings/preferences images to the shorter reference prefix; its wrapper failure remains retained. An additive exact test-ID/file grader passed, rejected a same-count wrong assignment and rejected missing/duplicate receipts. No Go test or image was rerun or altered to repair that observer.

The reference guard now combines a fixed reviewed digest of 545 authored and served identity tuples with its original synchronous browser count and search actions. The five original reference browser cases, including both offline variants, passed separately before the full group. This composes static source identity with runtime behavior; it does not independently cryptographically attest every runtime tuple. The earlier offline negative receipts did not localize their exact cause.

On the final source, `make docs-a11y` passed its planted defects, 11 task cases, eight focus rings and nine semantic pages in 35.988 seconds. Its private wrapper failed an immediate process-group snapshot; a later scoped read found the group naturally absent, and the original failed snapshot is retained without a cleanup fix or cause claim. Only the missing reference-richness command then ran, passing 62 observations across 11 pages in 23.152 seconds, including four rejected opposites and file/no-JavaScript checks. Its group was immediately absent. Root independently confirmed both final scoped groups absent and reviewed fresh desktop/narrow images. This accepts the canonical command assertions and separately witnessed final cleanup, not the failed wrapper's immediate-timing criterion or a live assistive-technology study.

The full native 1,183-path set and bytes remain identical to the accepted native batch; all Go, site and served-file sets stayed exact during their qualified phases. The historical failed full group, artifact observer failure and immediate closure warning remain preserved. Normal integration and one standard no-kill installation are the remaining distribution steps. Older paging, universal freshness and unrelated browser-request authority remain outside this bounded native feed.
