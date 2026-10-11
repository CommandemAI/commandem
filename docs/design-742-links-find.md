---
mission_id: m-0084a5c7
---

# Mission 742: local Find for pinned Links

Criteria written before implementation or compiling controls. This preparation
is isolated from the parent's serial native acceptance and integration lane.

Trigger: the user requested Cmd+F across project panes. Links currently has no
accepting endpoint, and renders pinned URL actions as composed scroll rows.
Source evidence: PinnedLinksPaneView reads manifest --json once per project;
its row opens the original URL, while Remove writes the list without that URL.
The draft's Enter and Pin actions append through manifest --write.

The missing endpoint is established by the parent's actual mounted baseline,
not by a helper whose implementation did not exist before the change. Matching
and action preservation receive separate opposite controls.

| ID | Criterion | Rejecting control |
| --- | --- | --- |
| K1 | Actual mounted Links consumes scoped Cmd+F, focuses one local filter, preserves the query on repeat, and clears/closes on Escape. | The original pane has no field and leaves Find unconsumed. |
| K2 | Case-insensitive substring filtering covers complete loaded URL values; no-match differs from an empty list and clearing restores original order. | A case mismatch, missing string or query reset returns the wrong URL set. |
| K3 | One read-only TextKit document renders bounded pages; every matching URL remains reachable. Unicode-safe displayed URL folding keeps worst-case UTF-8 under the shared layout budget. | Removing either fold or page bound fails a long combining/emoji corpus control; a later match becomes unreachable. |
| K4 | Inline Open and Remove bind the original URL's exact UTF-8 identity, never a filtered position. A stale action cannot affect a different current URL. Busy disables Remove; opening remains available. | Reordering/filtering retargets an action, a removed URL resolves to another URL, or forged/case-aliased action tokens are accepted. |
| K5 | Typing/repeat/clear/paging trigger no CLI write or read. The existing Add URL draft/Enter/Pin and removal persistence paths remain. | The pinned fixture journal gains a read/write merely from Find, or the removal payload loses a nonselected URL. |
| K6 | Synthetic off-screen native fixture, focused affected controls, one complete normal Swift hook, and immediate DRYRUN workbench land qualify local acceptance. | Helper results substitute for mounted host/full hook, a real browser/provider is called, or physical/installed performance is claimed. |

Affordance ledger written before conversion: URL Open and Remove move into
TextKit link runs. The original URL value, not a filtered index, is admitted at
activation. Full URL matching is retained even when its visible label is
shortened; Open uses the complete URL. URL text becomes selectable across
entries. Draft, Pin/Enter, duplicate rejection, validation and manifest
persistence keep their existing actions. Pages bound display work and expose
all matching values; no arbitrary prefix is silently dropped. Remove retains
its busy guard. No browser action occurs in native acceptance fixtures.

Mechanism: the generic parent-owned mounted endpoint delivers focus into a
local field. In-memory matching precedes paging. A digest of the exact UTF-8
URL is an ephemeral action capability resolved only against the current
loaded list; tokens contain no URL or filtered index and are never persisted.
Unknown/stale tokens are inert. The document uses the parent's read-only
PaneTextDocument, with no shared Find pasteboard or query telemetry.

Scope: PinnedLinksPane.swift, new PinnedLinksFind.swift and corresponding
focused tests, this causal ledger. Parent supplies the exact pane storage key
in CommandemWindow and records the selected roadmap task in the same final
unit. Common routing/bridge files remain parent-owned. No provider calls,
real private URLs, installation, restart or push are part of this unit.

Verdicts remain pending until actual baseline and final acceptance receipts.

Before exact-byte removal control: expose the existing `links.filter { $0 !=
url }` algorithm as PinnedLinksPaneView.removing, with Remove still calling
that algorithm. This interface-only extraction preserves the original
production behavior so the composed/decomposed negative compiles. Its known
opposite ordinary three-URL control must remain GREEN. Treatment delegates
that same production seam to exact UTF-8 removal only after the RED result.
The original no-Find mounted baseline is separate and needs no new helper.

## Root criteria and actual baseline receipts

K0 was written before compiled controls: admit only the UUID synthetic project
and exact three-argument manifest read/write, and require exactly one initial
read. Root retains identical strengthened fixture bytes across baseline and
treatment; no other UI/payload/query assertions changed.

The original mounted pane completed five tests with ten intended missing-target/
field failures, zero unexpected. The separate production-called removal seam
retained canonical String equality: exact-byte control RED2 while ordinary removal
PASS (two tests, zero unexpected). This convicts the removal identity change
independently of the Find endpoint. The initial full treatment is next.

The native write fixture observes exact requested JSON payload and reload argv;
it does not certify real manifest storage, a browser launch or physical owner
interaction. Private original packet and actual before receipts remain intact.

## Native fixture compatibility correction

Initial treatment passed all eight pure Links controls, routing/endpoint controls,
and the real TextKit Remove and native Enter write-payload samples. The pagination
sample then trapped in the shared fixture's navigation-order bridge: AppKit
returned NSAccessibilityTextLink where the imported array required
NSAccessibilityElement. The actual crash frame identifies
ProjectPaneFindFixture.press, not a product filtering/action failure. This partial
native run is INVALID as complete acceptance and remains retained.

K7, before rerun: traverse normal AX children/contents, legacy children and native
subviews while retaining the unique/enabled public-button assertion and exact
rendered page checks. Remove only the unsupported navigation-order bridge from
the owned test helper, with every product byte and test assertion unchanged.
No hierarchy/test failure is regraded as a passing product control; the restored
full affected suite and normal complete Swift hook must qualify this fixture.

## Final bounded verdicts

The corrected native fixture completed 27 affected tests, all PASS, including
five real mounted controls. Label-fold omission then completed two tests with
ten intended label/layout-bound failures; page-prefix omission completed one
test with eleven intended count/budget/reachability failures, zero unexpected.
The latter shell summary formatter rejected a long Unicode failure line; its
complete XCTest receipt remains retained and final summaries use Python3.13.
Exact helper source restored to SHA-256
`85af5545e0478000d273319cd41304989bff2cc2a97162b04ee6afcd1f6110a8`.
The final affected run includes the actual PaneDocumentFindTests and mounted
Notes control (rather than the initially nonexistent PaneTextDocumentTests
selector), and passes all 33 tests, zero failures.

| Criterion | Verdict | Evidence / limitation |
| --- | --- | --- |
| K0 | PASS | Exact UUID project/three-argument CLI admission and initial single-read witnesses in all five native cases. |
| K1 | PASS | Mounted primary/secondary focus, repeat preserves query/refocus, Escape clears and restores; old endpoint RED10. |
| K2 | PASS | Full URL case-insensitive matching including beyond displayed fold, order/no-match/clear opposites. |
| K3 | PASS bounded display | All 200 original values reachable across 32-item pages; label omission RED10, page omission RED11; mounted first/middle/last/back pages. UTF-16 label bound is scalar-safe, not grapheme-preserving or a full-source memory guarantee. |
| K4 | PASS within scope | Exact tokens/current loaded admission/reorder/stale/modified/canonical controls; production-called removal RED2 then exact-byte restoration. Actual TextKit Remove writes the selected original URL payload. Browser Open is source/value reviewed only and never invoked. |
| K5 | PASS within fixture | Query/repeat/clear/paging retain one read/no write; actual native draft Enter and Remove request exact JSON payload and reload. Real manifest storage and installed physical actions are not certified. |
| K6 | PASS focused; full gate required | Final affected33 PASS; normal complete Swift commit hook and immediate DRYRUN land govern accepted unit. |
| K7 | PASS fixture | Corrected public AX button traversal passes pagination and the existing Notes interaction without changing assertions or product bytes. Original bridge trap is retained as INVALID complete acceptance. |

No provider, private URLs, browser, installation, restart or push was used.
Original CLI task/write/reload paths and URL validation/duplicate policy remain;
query and digest tokens are ephemeral UI values, not a new authorization boundary.
Actual normal-hook/commit/land receipts are bound on the scoped board; no amendment
merely to copy a gate receipt is needed. Diff and final handbook rebind remain open.
