# Roadmap as a project homepage

Status: owner-approved phased work. Exact-project aggregation, the bounded v1 API/generated contract and native receiver are qualified prerequisites. The bounded native Roadmap news source and its finite synthetic mounted qualification are recorded below; final full-application, handbook and integration/install acceptance remain pending. Older paging and a universal live-update guarantee remain outside this slice. See docs/design-875-project-activity-scope.md and docs/design-875-project-news-contract.md.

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

Confidence: exact-project aggregation, the versioned API and native receiver have separate source-bound controls and receipts. The private native leaf has reviewed source, mounted news/mission reading-position observations and root-reviewed synthetic images; its narrowly scoped draft qualification is recorded below with the matching three-case result. Those observations do not substitute for the pending final unfiltered application suite, handbook verification, normal integration or install verification. Original failed and invalid runs remain retained. No owner-history or provider validation is claimed.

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
draft. The final unfiltered application batch, handbook gates, normal integration
and install verification remain pending. Scripted closed results do not
establish child/FD ownership; that claim belongs to the separate real transport
controls. M875's visible-layout task remains open until its remaining gates
complete. Preregistration, source pins, raw failed controls and subsequent
results are retained under the local orchestration evidence directory for
`codex-project-news-native-ui-20261020`.
