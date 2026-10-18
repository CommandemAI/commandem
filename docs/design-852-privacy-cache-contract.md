---
mission_id: m-9a41596e
---
# Mission 852: invalidate superseded workspace scan cache contracts

## Trigger and exact boundary

The scanner's filename, containment and physical-budget fixes change what a
workspace scan observes. `internal/privacygate/workspace.go` currently keys its
memo and disposable disk cache using a fixed `v1` prefix, selected project root,
project HEAD and policy. The key does not distinguish scanner contract changes.
An unchanged other project can therefore reuse a scan produced by an older
binary even after the scanner semantics were corrected. This is a source
hypothesis until genuine old-writer and current-reader controls establish it.

This unit concerns **cross-version derived-cache admission only**. Existing
Mission 545 comments and `TestWorkspaceScanCachesPerProjectState` deliberately
leave uncommitted same-HEAD changes cached. That is an existing disclosed limit,
not a new regression or authority to redesign dirty-worktree policy here.

## Criteria before source execution

1. Use an owned temporary Git project with a stable actual HEAD and fixed
   policy. Its tracked surrounding-space filename contains only a synthetic
   operator-pattern marker. Raw NUL filename/index witnesses and immutable
   source pins must establish exactly which project and scanner were used.
2. Produce the legacy cache through the **real prior scanner and real prior
   WorkspaceScan writer**, using private pinned source overlays/binaries. The
   prior scanner is the filename-failing `d43122c4...` source; the workspace key
   and writer remain the exact existing v1 source. The project contents, HEAD,
   policy and support root are identical when the current consumer runs. Do not
   fabricate an empty scan and present it as observed old output.
3. Independently call the real current uncached `ScanProject` on that same
   project and policy. It must observe one selected marker finding. The current
   pre-treatment cache consumer's reuse of the genuine old zero-finding entry
   must fail that criterion. A missing tool, overlay error, malformed fixture,
   unexpected producer result or compilation failure is INVALID, not RED.
4. After semantic RED, the minimal candidate change is one source-owned semantic
   cache contract revision (`v2`) in the key, with a comment requiring explicit
   revision when scanner semantics change. Do not use application versions,
   build hashes, timestamps or automatic source hashing. Add no new cache field,
   status, schema or persistence policy.
5. The same old cache must then be a cache miss and the current consumer must
   return the fresh marker finding. Existing exact-current cache hits remain
   healthy. Same-HEAD dirty edits must keep their existing deliberately cached
   behavior, with the existing test unchanged.
6. Wrong keys, malformed cache JSON and future/unknown opaque keys must be
   misses, never scan authority. The cache is disposable derived state: an
   unknown key may be overwritten by a fresh scan. There is no claim to preserve
   unknown future cache schemas or add a no-overwrite policy. Preserve the
   original legacy evidence outside the active cache before testing write-back.
7. Focused qualification must use genuine old-writer output. Ordinary subsequent
   regression tests must not require private evidence paths or an old installed
   binary. A fixture derived from the observed content-free old scan may be
   retained with exact provenance, while its project-bound key is rebuilt from
   the frozen v1 key algorithm for each fresh temporary project. That later
   fixture is a regression artifact, never a new historical execution claim.
   Root reviews this distinction before implementation/execution.
8. Real temporary Git setup may commit its synthetic initial fixture with an
   isolated empty template/config and noreply fixture identity to obtain a
   genuine HEAD. This is not an owner/workbench commit and runs no repository
   hook. No hook bypass, network, provider, account, owner file, native API or
   spend is involved. No latency/performance verdict is inferred under load.
9. Source scope is only `internal/privacygate/workspace.go`, the new
   `workspace_cache_contract_test.go` and this document. No `gate.go`, scanner,
   dirty-edit policy, provider posture, receipt, GUI or schema export change.
   Root grants bounded Go slots, owns roadmap/integration and approves any
   production treatment only after actual RED.

## Pending instrument and current claim

Criteria/source preparation is not runtime qualification. Genuine legacy
producer/source/key/cache evidence, direct current scan, pre-treatment consumer
RED, healthy opposites and matching results must be recorded separately. The
known dirty-worktree limit and disposable unknown-key semantics remain visible;
a contract revision is not universal freshness or a full egress certificate.

## Observed mechanism and narrow treatment

The actual producer used the prior `d43122c4...` scanner with the unchanged
v1 WorkspaceScan writer (`747e20c9...`), an owned Git HEAD
`80e3bd7ebccb06be76485cd95ba07d4c90085577`, and one exactly tracked filename
` tracked-cache.txt `. Its real writer persisted a zero-file, zero-byte,
zero-finding scan. The retained raw cache SHA-256 is
`fce81220318542cb0327d7444ff991e2598d04103da3e60c6481f8bffd1f509b`.
No empty ScanResult was fabricated as the historical producer observation.

On the identical project, HEAD, policy and support directory, the current
uncached scanner observed one file and the configured synthetic marker. Before
treatment, the current WorkspaceScan instead consumed the old zero-finding
entry. That exact criterion failed; the regression fixture derived from the
observed old scan independently failed in another fresh process. Current-cache
hits, the intentionally cached same-HEAD dirty edit, wrong-key, malformed JSON
and unknown-key controls all passed before treatment.

The treatment changes only the source-owned semantic key prefix from v1 to v2
and documents when it must be revised. With the original raw cache still
present, a fresh current consumer then returned the real one-file/one-finding
scan. The independently created derived-fixture regression also passed, as did
the same healthy controls. Unknown keys remain disposable derived state; the
schema, dirty-edit policy, TTL and scan predicates are unchanged.

The committed inline old scan is a **derived regression artifact**, with its
observed raw-cache hash and timestamp. Its project-bound v1 key is rebuilt for
each new temporary fixture. It does not claim that later regression runs execute
an old binary. The genuine historical producer/current-consumer comparison has
separate immutable private receipts.

The complete affected normal and race runs each reported 94 passing test IDs
and one failing ID: `TestPrivacyGateSeamCoverage`, which finds the previously
introduced `internal/setupstate/probe.go` status-probe spawn absent from its
registry. The same exact-ID static-reader check failed against clean main. Both
complete runs remain FAILED, with no cache-test exclusion or scanner-wide
success claim. Root owns that separate registry omission and its requalification.
The focused privacy CLI tests and public privacy/design-ID E2E tests each passed
3 IDs, with zero failures or skips. The old-writer compile/producer, genuine and
derived baseline consumers, matching consumers, healthy controls and focused
qualification all terminated naturally; no timeout or process signal was used.
