---
mission_id: m-914cd4b5
---

# Bind the handbook to accepted notice-dismissal source

Trigger: Mission749 changes the already reviewed Chat pane. The current
handbook source notice and digest therefore become stale. This is a metadata
binding repair, not new capability certification or release publication.

Criteria written before the unchanged checker control or rebind:

| ID | Required result |
| --- | --- |
| F1 | The unchanged freshness checker refuses only the expected Pane stale digest against the accepted runtime source. Any additional failure prevents accepting that control. |
| F2 | The exact 40-character runtime source is an accepted ancestor of primary and own bench, and all 185 reviewed files match that immutable tree before changes. |
| F3 | Only existing source metadata changes: exactly 32 HTMLs with two tokens each, coverage source scalar and existing 34 affected digests/source in docs-review. Preserve 185 reviewed keys, 320 declared surfaces, dates, release, CLI JSON, badges and all other bytes. |
| F4 | The restored unchanged freshness checker and complete site-verify pass. |
| F5 | Complete unfiltered CLI and e2e packages, then all applicable normal document hooks pass; no Swift or provider run is replayed for metadata. |
| F6 | Immediate normal DRYRUN land accepts the exact scoped nonmanifest files, preserving all roadmap bytes and semantics outside the selected697 addition. |
| F7 | Pane is automatically guarded; model and new banner are independently source-reviewed ledger-only pins, without new automatic membership or installed-app proof. |

Proposed scope after accepted runtime: 32 existing bound HTML files,
gallery/reference-coverage.json, gallery/docs-review.json, one new causal
ledger and selected697 commandem.toml only (36 paths). No source/checker,
reference-cli syntax, badge/certification or install/restart change.

An additional criterion, written after the first complete e2e failure and
before the corrective document edit:

| ID | Required result |
| --- | --- |
| F8 | Add exact stable Mission ID front matter only to the three documents named by the unchanged e2e guard. The prior 479 and 749 documents must retain all substantive bytes, and their IDs must match the roadmap. The complete unfiltered e2e package must pass afterward; no guard, runtime or experiment change is allowed. |

F8 adds only the two previously accepted, root-owned design documents to
scope: `docs/design-479-native-witness-readiness.md` and
`docs/design-749-chat-notice-dismissal.md`. The new697 ledger was already
in scope. Final scope is 38 paths, including 37 nonmanifest files. The
original 34 website metadata proposals are unchanged. Neither prior design
is an automatic website review member.

The implementation helper is proposal-only and refuses extra drift. Existing
negative source-disagreement/mutation controls need no replay or mirrored tests.

Accepted runtime source: `55690f42151dea6afb259fa609de0136977a8d47`. The functional acceptance record
`d76d241609d7c2b0d7301e03a68dc7e33db6435e` is the new workbench baseline.
The functional source and record are accepted ancestors. This unit binds only
existing website metadata to that source; it does not publish a release.

## Treatment and discriminating control

The unchanged real freshness checker refused exactly one reviewed file,
`menubar/Sources/CommandemMenuBar/CommandemChatPane.swift` (exit 1).
Any second stale path would have invalidated this control. Before proposing
the repair, all 185 reviewed files were compared byte-for-byte with the
immutable accepted source. The existing checker and its inventory were
unchanged between the previous source and this source.

A private proposal replaced exactly two source tokens in each of 32 existing
HTML pages, the source scalar in `reference-coverage.json`, and the source
plus 34 affected existing digests in `docs-review.json`. Reversing the scalar
changes restores the original bytes. Independent read-only review verified
the actual proposed and applied bytes, not merely the helper's output.
The 185 review keys, 320 declared surfaces, review date, release label,
CLI JSON, prose, badges and all other metadata remain exact.

The restored unchanged checker passes with source
`55690f42151dea6afb259fa609de0136977a8d47`. Private control logs are bound by
SHA-256: before `9f39707b1d1a9a8146a0eca6b7966fb6cf5b18e3832878a6a05b1e9faee515e3`;
restored `d477ac0f4e33b5639619c76193c158393c4de7f3843980e38b14ca82556f6e7f`.

## Retained gate failure

The first complete `make site-verify` invocation stopped at the gallery
builder (exit 2, 14.301 seconds), before CLI or e2e tests were launched. Its
unchanged website guard refused an inherited client registry override.
Both client registry environment variables were present and the effective
endpoint differed from the website's required `/api/registry`; their values
were not published. This is an environment refusal, not a qualifying
freshness-control failure or a claim about any foreign process.

The retry clears `COMMANDEM_RECIPE_REGISTRY` and `POLARIS_RECIPE_REGISTRY`
for the site command, matching the existing package-test environment in
`scripts/test_verify_site_package.py`. No production code, test assertion or
guard changed. The original failed log is retained:
`a5ebdf890c1acb2e3c3da7a3b8afa51f58b878916887f176cc7101a83702138e`.
The corrected complete site gate passes (exit 0, 31.531 seconds): 57 site
controls, 16 freshness controls, 8 packaging controls, 39-page reference
verification, exact tracked-input packaging and restored freshness.
Its log digest is
`235487d2a5c109281ef2a5c6fd4535e80e051f89815d9171707f5f09fcdcaa78`.

The complete CLI package then passed (exit 0, outer 63.807 seconds; package
53.218 seconds). The complete e2e package failed (exit 1, outer 86.353
seconds; package 84.079 seconds). The only named failing test,
`TestNumberedDesignDocsCarryStableMissionID`, reported missing YAML front
matter in the two prior root-authored designs and this new ledger. This
authoring omission is retained as a real gate failure, not an invalid
instrument or a foreign-process cause. The correction uses the existing
stable roadmap IDs; it does not claim a new VAKRA sample or replay the
accepted notice runtime controls. All website and CLI source inputs remain
unchanged by these header-only repairs.

The exact roadmap IDs are `m-29777014` (479), `m-914cd4b5` (697) and
`m-6f436438` (749). Removing the four-line prefix from either prior design
restores its exact parent bytes. The repaired complete unfiltered e2e
package passes (exit 0, outer 87.328 seconds; package 86.176 seconds).
The prior CLI PASS remains valid for its unchanged inputs; the standalone
freshness checker also passes after the headers are added. No earlier
runtime control or full Swift hook was replayed.

| Receipt | SHA-256 |
| --- | --- |
| Complete CLI PASS log | `1e93dc40ac91efea99d703d9c0d242f6306c31c48ae75ef710c46cc743853856` |
| First complete e2e FAIL log | `7cbb73428d9d2791ca93eb601066f2c0d719f1c75af03d98308e10e5a4794c21` |
| Corrected complete e2e PASS log | `f6a811651849e755681e5a1ee3d03ef8f3220c9ea5da3fe8b4f9d29a2de926fa` |
| Header-only 479 design | `af465d79e9402bd312b60317ccb7b392b03ca9d5ca650c3b21fb315613858bc7` |
| Header-only 749 design | `9d81030b69a3c8396e043012fca980c2c67e3ceb2e6d2d8026fe2c23a6f88d5b` |

## Coverage and confidence

The Pane is an existing automatic website review member, now pinned to
`d8e9a3bd80b1b6b471b2c76a1a08dfb513d438595074ff405c7e32996082e61f`.
The reviewed notice model and new banner are ledger-only evidence, not new
automatic review membership:

| File | Accepted SHA-256 |
| --- | --- |
| `menubar/Sources/CommandemMenuBar/CommandemChat.swift` | `873a7ddb5406d199a648c0b6667e10d8269c1ce42ca1658fbf3ed63bcfe4cf10` |
| `menubar/Sources/CommandemMenuBar/ChatNoticeBanner.swift` | `5186ccbc118b5fa5d893e3dad0f6f4664260af79504ac98410f014348bd0d962` |

Their runtime controls and full Swift acceptance belong to
[Mission749](design-749-chat-notice-dismissal.md), not this metadata unit.
No installed-app, screenshot refresh, live assistive-technology, provider
or broader capability acceptance is inferred. Original Mission697
objectives remain open.

## Final verdicts

| Criterion | Verdict and evidence |
| --- | --- |
| F1 | PASS: unchanged checker exit 1, exactly the expected Pane path. |
| F2 | PASS: exact accepted source ancestry and all 185 immutable source-file comparisons; independently corroborated. |
| F3 | PASS: exact 34 metadata proposals applied and independently reviewed; memberships, substantive bytes and scalar limits preserved. |
| F4 | PASS: restored checker and complete corrected site gate exit 0; initial environment refusal retained above. |
| F5 | Complete unfiltered CLI and corrected complete e2e PASS. Normal document hooks remain required at this precommit freeze; their actual terminal is retained on the scoped Commandem board. |
| F6 | PENDING: exact normal commit/DRYRUN land and post-land byte/roadmap verification required; actual receipts will be on the scoped Commandem board. |
| F7 | PASS within stated limit: Pane automatic pin; model/banner accepted-source review only, without membership or installed-app promotion. |
| F8 | PASS: exact roadmap IDs, prefix-only prior-document repairs and unchanged complete e2e guard/package exit 0. |

This is the source freeze before normal commit and land. F5's hook and F6's
integration terminal are deliberately not predicted here. Their receipts,
actual landed SHA, exact 37 nonmanifest hashes and roadmap-union verification
are external closeout evidence; the record is not amended just to copy those
receipts. The selected bounded roadmap task records the verified local
repair, while original Mission697 objectives stay open.
