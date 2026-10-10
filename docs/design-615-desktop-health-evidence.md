---
mission_id: m-bf5eb082
---

# Desktop saved-health evidence

## Trigger, evidence and mechanism

Mission 615's CLI/core disclosure landed in `d43c3520`. Its health rows now
name local-runtime-record evidence and explicitly unknown provider health.
The desktop `CollaborationSyncHealth` decoder has no corresponding fields:
decoding and encoding a current row discards that evidence. The adapter panel
also has no saved-health scope document. A running folder-watcher badge is
not authentication, availability or ACL evidence.

Preserve the additive fields as optional strings (older CLIs remain readable)
and display a bounded read-only document in the existing adapter panel.
Unknown, missing or future verification vocabulary cannot become a positive
provider-health assertion. No credential, destination, content, watcher,
delivery, review or refresh policy changes belong to this unit.

## Criteria written before controls or treatment

| Criterion | Required result | Broken-design result |
| --- | --- | --- |
| D1 decode | Actual current-envelope decoding/encoding retains all three evidence fields; legacy rows still decode. Wrong present field types fail decoding. | Silent evidence loss or malformed-field acceptance. |
| D2 discriminate | Compiled old-source controls fail missing evidence and document claims; an empty-health opposite preserves the existing catalog semantic output. | Compilation-only RED or a check that always passes. |
| D3 scope | Current local scope says local records/provider unknown; legacy or unrecognized vocabulary says evidence unavailable, never verified. Existing states/counts/watcher presentation remain intact. | Inferring remote health from `healthy`, credentials, watcher state or future vocabulary. |
| D4 bounds and delivery | The actual injected catalog load records only `sync collaboration --json`; the real panel uses the same document. Limit rows and per-field lengths before TextKit; retain a truncation notice. | New provider/write command, unbounded strings or SwiftUI per-row composition. |
| D5 acceptance | Current/legacy/narrow off-screen PNGs and semantic pairs pass scripted checks; affected tests and the full unfiltered normal Swift gate pass, followed by normal immediate land. | Claiming installed/live acceptance, skipping a gate, or weakening an old assertion. |

Owned partition: `CollaborationSyncContract.swift` in its existing contract
target; `CollaborationAdaptersPanel.swift`; new
`CollaborationHealthEvidence.swift` and `CollaborationHealthEvidenceTests.swift`;
additive fixture/expectation changes in `Snapshot.swift` and `SnapshotTests.swift`;
this design; selected Mission 615 record. No Go, search, transcript, provider,
module/dependency, installed app, signing, TCC or recorder action. The dirty
primary roadmap record and every foreign workbench remain outside ownership.

Only synthetic local fixtures are used. Native test windows retain the
existing snapshot harness's `(-10000, -10000)` off-screen placement. Full
gates are serialized with the other lanes; no prior closed gate is reopened.
Original setup/live-certification tasks and the whole Mission stay open.

## Affordance and bound decisions before treatment

This adds a selectable native text document, not a replacement for any
existing action. Destination setup/removal, recovery, Refresh, watcher badges
and adapter navigation stay in their current places. The document uses the
panel's outer scroller, without another nested scrollbar or composed health
rows. It has no links or write actions.

Before rendering: at most 40 health records, 24 KiB total UTF-8 (including a
reserved truncation notice), 160 bytes per identifier/state/time field and
1200 bytes per explanation. Unicode scalars, not arbitrarily large composed
Characters, determine those budgets. Control/format/line-separator characters
are escaped within the budget so metadata cannot manufacture document lines.
The document's native attributed-string runs add no automatic hyperlinks.
Only `local_runtime_records` together with `provider_health=unknown` admits
the local-scope explanation. Other vocabulary remains evidence unavailable;
an unrecognized explanation is not repeated as a verified claim.

## Actual baseline

The compiled five-test old-source run exited 1: twelve intended assertions,
zero unexpected failures. The current fields disappeared on encode (three),
malformed evidence fields were ignored (three), the document disclosure was
absent (four), and legacy/future unknown labels were absent (two). The empty
health opposite passed. Existing state/count checks passed in the same run.
No production treatment preceded this result. Raw log is retained privately
under `/private/tmp/commandem-615-desktop-health.TUhwh5/baseline.log`.

The first treatment build exited 1 before tests: the additive snapshot byte
assertion referenced the new helper without importing its module. Added the
missing test-only import; no production or assertion change. This compile
negative is retained as `treatment.log`, not counted as a semantic control.

The next compiled run delivered the correct three String type-mismatch
refusals, but the fixture helper evaluated decoding inside `XCTUnwrap`, which
recorded them as unexpected failures before `XCTAssertThrowsError` caught
them. All other new and old checks passed. Moved only decoding outside the
unwrap; malformed-field assertions stay required. This instrument negative
is retained as `treatment-2.log`, not attributed to production behavior.

## Treatment verdicts

The corrected affected run (`treatment-3.log`) exited 0: eleven new controls
and all five existing contract tests passed, with no skips or failures.

| Criterion | Current verdict and actual evidence |
| --- | --- |
| D1 | PASS: actual envelope decode/encode retains all three strings, legacy/null rows decode, each malformed present Bool produces a String type mismatch. |
| D2 | PASS: original five compiled controls delivered twelve intended failures and the empty opposite passed; the same requirements now pass. |
| D3 | PASS: local/unknown, legacy, unsupported verification prose, watcher state/counters/rate limit and exact empty catalog semantic controls pass. |
| D4 | PASS: the real model's injected runner recorded exactly one `sync collaboration --json` and returned the same health document; 100-record/control/combining-scalar/ligature/emoji inputs pass caps, escaping, no-link and original-record-preservation checks. The panel uses that native document directly. |
| D5 | PASS: the normal unfiltered Swift hook and all applicable hooks passed, including all three new PNG/text-pair assertions. Source subsequently landed normally as `fb58c9dfbd58e124b16e8c188a665a6ca8afc910` after the foreign roadmap owner completed its record. Earlier land refusals remain retained below; no installed/live acceptance is inferred. |

All raw runs are retained in the private evidence directory above. Synthetic
inputs do not verify a live destination, private credentials or ACLs; no
remote write, new provider query, installed app or capture process was used.
Only the bounded desktop task is eligible for completion after acceptance;
the original setup/provider-wave/live/device tasks remain open.

## Actual render and normal-gate evidence

The full normal commit gate exited 0. Its Swift invocation had no filter;
secret/roadmap/workbench gates passed. Go hooks correctly skipped this
Swift-only partition. Post-commit explicitly reported DRYRUN `go_changed=0`
and `swift_changed=1`, so no install or restart ran. Own Swift/XCTest/snapshot
processes 12303/13332/24168 closed naturally. Whole-machine quiet is not
claimed; the next tab-click lane was released from this gate's scheduling.

All three actual PNGs were personally viewed during that run. The current
assembled panel at 760×960 shows the new document above the unchanged saved
destinations/activity/browser controls. The 620×520 legacy component says
evidence unavailable; the 360×560 narrow component wraps the current scope
and explanation without clipping the new health fields. The latter two are
component captures, not narrow whole-panel acceptance. Same-document text
pairs and the existing nonblank-PNG checks passed in the normal suite.

| Actual PNG | SHA256 |
| --- | --- |
| `00aa-health-current.png` | `ecaf08e61e5432069e66b48c5e72921f0d9ed04dda91c4a7406ef1dc5600f5d0` |
| `00aa-health-legacy.png` | `6e6283fc88ff4903d61fa9353dec8543f8eeb2ea7fe40f659f0543f49b82c04e` |
| `00aa-health-narrow.png` | `2c7c9458f8c9315a1400a455342c71b7423d7e214cfbe0547f8a524aa0ac27d3` |

Current/narrow paired text SHA256 is
`b456e95b7c7f01ef7c189f66db28cde2ea4eac91028bd766a7ab4abc9430afe2`;
legacy is `8a63d46a2ef81f6aeac51d1c10fe40d2c6a12a56089d1af830de610588507c31`.
The harness removed its temporary files normally after checking them; the
image-view/tool receipts retain the observed images and hashes. Raw commit
and normal land refusal are retained as `commit.log` and `land.log` alongside
the original negatives. No installed or live-provider acceptance is inferred.

Only causal acceptance metadata and the malformed literal-newline commit
message are corrected after this gate; all six Swift source/test file hashes
remain unchanged. The foreign primary record was not committed, reset,
stashed or absorbed by this lane.

## Source integration and bounded completion

The foreign record owner committed its exact roadmap edit as `e0914d73`.
Normal land then integrated the whole incoming main and this source as
`fb58c9dfbd58e124b16e8c188a665a6ca8afc910`, with primary and workbench clean
and equal. All six tested Swift file hashes remain exact. A full parsed
comparison, excluding only this unit's task/comment, preserves every incoming
Mission, task, comment, Campaign and setting; raw bytes outside Mission 615
also remain exact, including the incoming Mission 694/scriptability record.

The first retry encountered a transient workbench `index.lock` and exited 1
before rebase. A read-only check found the lock already absent; no lock was
deleted and no foreign process was stopped. The next normal land exited 0.
Both receipts (`land-after-record.log` and `land-after-record-2.log`) are
retained with the earlier foreign-edit refusals. No control or native gate
was repeated, and no source changed after verification.

Only bounded task `t-849db815` completes. Mission 615 and its original
setup/provider-wave/live/device tasks remain open. This is saved-record
disclosure, not provider availability, credential, ACL or installed-app
certification. No install, restart, provider probe or push ran.
