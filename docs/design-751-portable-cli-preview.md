---
mission_id: m-065a6f45
---

# Mission 751: explicit portable import preview

## Trigger, evidence and mechanism

Private archive storage is accepted in `0f8d05f4`, but the import CLI still
discovers native histories and registers projects. A portable preview needs
actual selected source files and the existing private store's observations.
Normal startup runs Incognito abandoned-session cleanup and dotenv/preferences
loading before command dispatch, so merely branching inside `cmdImport` is not
a zero-effect boundary.

Add `commandem import --preview-portable REQUEST.json --json` (or request stdin
with `-`). Route this exact import mode before startup in both `main` and
`execute`; unrelated verbs containing its text must not be hijacked. Use a
standalone bounded flag parser and fixed content-free refusals. Preserve the
native import `{candidates,applied}` contract and its existing semantics.

The strict versioned request contains `format`, `schema_version`, `source_root`,
`artifact_path`, `archive_root`, `origin`, and complete explicit `mappings`.
Source payload reads are limited to the selected portable artifact and its
distinct declared source paths. The request and selected destination store's
proof/intent state are also read. Originals may be mode 0644 or inside Git; none
are changed. No recursive
scan, credential resolver, native session inventory or subprocess is invoked.

## Criteria, written before implementation and controls

- P1: strict request admission rejects duplicate/unknown/missing/null fields,
  wrong case/version/type, malformed Unicode, trailing JSON and byte/count/depth
  overflow before selected reads. The format is
  `commandem.portable-import-preview-request`, version 1, maximum 512 KiB.
- P2: canonical explicit source root and relative selected paths admit only
  ordinary no-symlink files, with bounded descriptor reads and before/after named
  identity checks. Source file and directory metadata is rechecked after the
  selected batch. Artifact maximum is 8 MiB; sources obey their declared exact
  lengths/hashes, per-kind limits and unique aggregate 8 MiB cap. No URL fetch.
  Directory binding covers device/inode/type/mode, not unselected children or
  directory mtime; selected files additionally bind size/mtime and exact bytes.
- P3: exact mode flag, blank/missing value, forbidden apply and irrelevant flags
  refuse or preview before normal startup effects. Supported flag-prefix order
  remains usable. Unrelated `tell`/other message text retains normal dispatch.
  This means import-first or mode/JSON/help prefix grammar, not arbitrary
  malformed prefixes with unrecognized flag operands or a different verb.
- P4: actual preview consumes selected bytes through Decode, Observe and
  BuildPreview, reports generated destinations/conflicts/losses and a bound
  review digest. It emits no source paths, titles, bodies, owner/project labels
  or raw OS errors. A missing private archive root refuses setup-required with
  no actionable digest, no invented absent-store state and no provisioning.
- P5: unchanged request/files/store produce identical digests. Changed selected
  bytes, artifact bytes, physical selection identity, mappings or destination
  ownership require a new preview. The outer digest additionally binds the
  physical selected-file snapshot; opaque in-process Plans are not serialized.
- P6: actual binary leaves source/store/registry/native histories/legacy support
  and seeded abandoned Incognito state unchanged. A calibrated fake child and
  filesystem write detector must see their deliberate negative controls. Unit
  startup checks calibrate a synthetic dotenv environment canary. Compiled
  omission of early main/execute routing must make the real startup-effect
  assertions RED before exact restoration. No real credentials/providers used.
- P7: native import tests remain green. Run complete affected normal packages,
  focused selected-reader/preview race controls, full unfiltered CLI/e2e,
  repository vet/build, normal hooks and immediate normal workbench land.

## Limits

This previews Commandem-format declarations, not a certified vendor export or
parser derivation. Physical snapshot checks do not promise a global atomic read
against hostile same-UID writers. Filesystem access-time updates are outside the
no-application-write claim. Private store retention/provisioning, CLI apply
consent, interrupted recovery/rollback, native continuation and UI remain open.
No raw exports are persisted; no rules, MCP or Memory/search inputs are activated.
Incognito/provider policies are not changed, no app is installed/restarted, and
no source is pushed by this unit. Original Mission 751 tasks remain open.

## Effect and confidence

All controls use isolated synthetic artifacts/state; no user history or real
platform credentials are read. CLI and selected-reader source are frozen on the
whole accepted `26a44bc3` base. Two independent source reviews found no remaining
blocker within the documented invocation grammar; that is review, not a
substitute for repository acceptance.

| Criterion | Bounded measured verdict |
| --- | --- |
| P1 | PASS: strict request/schema/bounds controls and real-binary malformed request refusals. |
| P2 | PASS: no-follow/type/bounds/hash and delivered root/directory/earlier-file retarget controls. |
| P3 | PASS: two exact prefix defects witnessed real startup effects before correction, then restored GREEN; unrelated verb literal dispatch preserved. |
| P4 | PASS: actual Decode/Observe/BuildPreview, missing setup refusal, foreign-vs-owned destinations and privacy canaries. |
| P5 | PASS: stable repeat previews and changed source/artifact/mapping/held-distinct-inode/destination bindings. |
| P6 | PASS: calibrated filesystem/fake-child and dotenv controls; compiled early-route omissions failed their actual effect assertions, then source guards restored byte-exact. |
| P7 | PASS for complete affected package/focused race/full CLI/e2e/vet/build; normal hook and immediate land receipts are the final acceptance boundary. |

Focused CLI has 19 PASS entries; focused real-binary controls have 54 PASS
entries (including parent subtests), zero failures/skips. The first selected
reader run retained 52 PASS/one invalid-fixture failure: a copied conversation
claimed preserved source IDs but its replacement SourceRef omitted OriginalID.
Decode correctly refused before the intended aggregate test. Only the fixture
was repaired with distinct synthetic IDs; the repeated reader/request suite has
53 PASS, zero failures/skips. This is not a product defect or qualifying RED.

Authentic retained negatives: stdin-prefix routing had two failing unit
assertions and two actual binary mutation leaves; the delimiter-as-filename
prefix likewise had two unit assertions and two mutation leaves. Removing only
the early execute route made the calibrated dotenv test fail; removing only
early main routing made all four canonical/legacy startup mutation leaves fail.
No omitted guard is retained in final source. Raw logs and source-restoration
hash checks are local in `/private/tmp/commandem-751-preview-evidence.3Zh5ge/`.

Final frozen-source gates all exited naturally with exact 13 code/test hashes:
complete affected package 282 PASS, zero failures/skips (21.334s wall);
reader/request race 53 PASS (3.678s), CLI preview race 19 PASS (19.937s wall,
including compilation); complete unfiltered CLI 2957 PASS (46.009s), complete
unfiltered e2e 756 PASS/6 existing SKIP/zero FAIL (75.299s). Repository vet and
build passed. Linux/Windows package compilation passed; those are compile-only,
not file-reader or platform-runtime certificates. Existing e2e skips are
TestRouteDeterministic, TestSiteDocsBrowser, TestSiteDocs637LocalStarterSearch,
TestSiteLaunchBrowser, TestSitePolishBrowser and TestSiteReferenceOfflineBrowser.
Each gate's raw log, SHA256, argv, timing, natural exit and before/after source
pins are recorded in the local evidence directory by `run_gate.py`.

Only bounded task `t-037bce40` is eligible for closure after normal hooks and
immediate normal land. Original tasks `t-df04cf4e` and `t-99456ff0` stay open:
CLI apply/consent, archive setup, recovery/rollback and UI/live vendor acceptance
are not delivered by this read-only slice. Installation and push are not part of
this unit; normal post-commit/land hooks use installation DRYRUN only.

Before any control execution, independent review found a concrete routing
counterexample in the initial source: `--preview-portable - import --json` did
not skip stdin's `-` operand while detecting the command, and fell through to
normal startup. Add actual dotenv/Incognito/legacy-state controls for this
ordering before fixing it. Ordinary import-first controls must remain healthy;
the prefix failure must be witnessed at the real startup-effect boundary.

Independent review next found that the required string flag can consume `--`
as its filename, whereas the initial detector treated it as a delimiter:
`--preview-portable -- --json import`. Before repairing that grammar mismatch,
add a calibrated dotenv control and real-binary unchanged-tree control. A missing
selected filename may refuse; it must not run ordinary startup before refusal.
