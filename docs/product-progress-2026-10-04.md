# Visible desktop progress, 2026-10-04

## Trigger and scope

The owner requested visible product progress while another account runs the
SWE-bench treatment study. Four isolated workbenches implemented bounded UI
tasks. No study roots, scorer, processes, models, accounts, or installed CLI
were changed. Automatic commit/land installation was suppressed, not verification.

| Mission / bounded task | Landed change | User-visible result |
| --- | --- | --- |
| 617 / Task 7 | `d94c3daf` | Inspect supplied Planning projection values, exact target identity, coercions, losses and authored-source omissions; import a local preview without sending or applying it. |
| 600 / Task 9 | `69eeb604` | Explain Useful/Distracting/Stale transferred-context ratings, distinguish them from relationship labels, and fit narrow panes. |
| 608 / Task 11 | `d6143423` | Show comment author/time/reply context; refresh read-only while retaining drafts/history and distinguishing unavailable from verified empty. |
| 615 / Task 9 | `25c27c0b`, `3a72ca4d` | Search/filter the adapter catalog and inspect declared capabilities, reasons, unknowns and limitations without mistaking catalog evidence for live certification. |

All four tasks are done. Their umbrella Missions remain open: live provider
delivery, outcome collection, broader collaboration parity, setup and physical
device certification are not inferred from desktop presentation checks.
Matrix feedback guidance is not a claim that a learned GNN is active.

## Evidence and limits

Each source commit passed its mandatory full native/snapshot gate and the
secret, roadmap and workbench guards before landing. Focused checks passed:
Planning's initial 12 plus the ambiguous-source regression in the full gate;
16 Matrix controls; 19 comment controls; and 30 browser/catalog/recovery
controls. These counts overlap existing suites and are not additive coverage.
The normal, blocked, narrow, expanded, unavailable and unmatched-query fixtures
were pixel-inspected at their actual pane sizes. Independent read-only reviews
found no substantive blockers in the Planning inspector and adapter browser.

Integrated `go test ./...` passed, including uncached CLI/agents tests and e2e
(87.951 seconds). Integrated `go vet ./...` passed.

The first integrated native run executed 1,986 tests, with 32 intentional skips
and one failure. The complete snapshot check passed (175.047 seconds), as did
the new functional controls. The unchanged
`SplitPanelWidthProbeTests.testIdealWidthCostScalesWithRowCount` measured
1.758256584 against its required ratio greater than 1.8. Its unchanged isolated
recheck passed at 6.4x; the other test in that class retained its existing skip.
This variability does not establish a cause. No probe, threshold or production
layout was altered. The full source-unchanged retry passed all 1,986 tests with
32 intentional skips and zero failures, including the complete snapshot check
(173.486 seconds). The width probe measured 6.5x in that run. Provider API
credential variables were removed from its subprocess environment; source,
tests and thresholds were unchanged. The failed run is retained at
`/tmp/commandem-visible-integrated-swift.log`; the successful retry is at
`/tmp/commandem-visible-integrated-swift-retry.log`.

The earlier Matrix commit gate also failed an unchanged cached-environment
timing test before its isolated and full unchanged retries passed. Source edits
during early incremental compilation caused separate invalid builds in three
workbenches; those failures and stable-source reruns remain in the linked
designs. No quiet-host latency certification is claimed.

The optimized production build and SwiftPM dependency guard passed. The
downloaded-Metal routing workaround still emits SwiftPM's native-build-engine
deprecation warning; no duplicate/unused dependency or SwiftLint activity was
detected. Future toolchain support is not certified by this local build.

### Concurrent-source integration

Landing the verification record incorporated the other lane's Mission 643
exact-address source (`89740914`). The 1,986-test full run above applies to the
four-slice tree at `3a72ca4d`, not a full post-643 run. Against the merged source
at `6e24f605`, another full Go/e2e run passed (e2e 51.718 seconds), vet passed,
and 82 focused native checks passed across AnnounceWatch and the four visible
slices. Mission 643 retains its separate mandatory native/snapshot source gate.
The updated optimized bundle passed dependency, architecture and persistent
signing checks. No source was removed or rewritten to avoid the concurrent work.

The held installed CLI cannot activate the complete new exact-address workflow.
App-only delivery does not complete Mission 643's installed app-plus-CLI
round-trip or the pending Go item-error runtime fix. Those rollout limits are
deliberate while the study's CLI remains pinned.

## Delivery boundary

One app-only signed update is ready for packaging after integrated verification.
The running app will not be killed or relaunched. Its prior bundle will remain
recoverable. Installation itself is not claimed by this pre-install record.
The installed CLI and embed/generate/Touch ID helpers remain pinned for the
active study. Therefore the whole app-plus-CLI `make verify-install` contract is
not claimed; app identity/signing/architecture must be checked separately.
Backend commits pending installation are not presented as newly delivered fixes.

## Diagnostic credential incident

An XCTest usage query unexpectedly printed its inherited environment, including
a provider credential, into tool output. No credential value was copied into
source, commits or this report. The owner was immediately notified to rotate the
exposed Gemini API key. Subsequent diagnostic subprocesses remove provider API
credential variables. This notice does not claim the exposed key was rotated.
