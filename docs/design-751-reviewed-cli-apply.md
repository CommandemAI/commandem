---
mission_id: m-065a6f45
---

# Mission 751: reviewed create-only CLI apply

## Trigger, evidence and mechanism

Accepted preview `df85483f` emits a digest binding the strict request, physical
selected-source snapshot and core proposal. The private store accepts reviewed
opaque plans, but there is no CLI apply path. Its existing Apply deliberately
trusts supplied in-memory source bytes; it rechecks actual destinations under
its lock without reopening original files. A new CLI must not mistake the outer
review token for the core Plan digest or claim physical freshness it did not
measure.

Add a separate `commandem import --apply-portable REQUEST.json|- --review-digest
SHA256 --privacy standard|strict --json`. Existing preview remains read-only;
its `--apply` refusal stays intact. Require an explicit retention choice, refuse
Incognito and unknown modes before reading requests, and conservatively refuse
an inherited Incognito/unknown mode rather than silently overriding it. No
preferences, dotenv, registry, vendor inventory or provider resolver is loaded.

Use the existing archive writer and lock, not a second store/queue. Add a narrow
selected-source binding that freshly reads the same bounded ordinary files both
before lock admission and under the held lock before intent/publication. Compare
the exact physical binding each time and recheck the core plan against those
bytes plus actual destinations. This is admission-time freshness, not an atomic
snapshot of mutable source and destination files for the whole operation.

## Criteria written before implementation or controls

- A1: exact apply mode routes before startup, with pflag-compatible required
  operands, supported prefix order and fixed no-output invocation refusals.
  Preview/native import semantics and unrelated verb literal dispatch remain.
- A2: missing/invalid/wrong review token, changed source bytes/artifact/mappings,
  equal-byte physical retargeting, changed archive root/destinations or conflicts
  present in the CLI's preflight read refuse before it invokes its writer.
  Preserve all synthetic trees on
  these preflight refusals; missing store never provisions a root.
- A3: explicit privacy is required. Incognito, unknown/blank modes and inherited
  Incognito/unknown state refuse before request reads or storage. Inherited Strict
  requires explicit Strict; Standard and Strict inert local retention work with
  no provider lookup. No app/project/native privacy preference is mutated.
- A4: a delivered equal-byte source retarget after CLI review and during lock
  admission must refuse before intent/install. A compiled selected-refresh
  omission must fail that actual outcome assertion; restore exact guards.
  Source bytes/metadata, request, native history and registry remain unchanged.
- A5: successful apply creates exactly reviewed normalized inert archives under
  the existing root, with validated private permissions/ownership/proofs. A
  stale review retry refuses; a newly observed/reviewed unchanged import no-ops.
  Foreign same-byte occupancy survives; no replacement or raw source copy.
- A6: real writer failures have nonzero exit and content-free structured receipts
  with Complete=false and honest per-item outcomes. Existing injected storage
  stages and unit receipt conversion prove true partial outcomes; a real CLI
  unsafe staging obstruction proves dispatch/error reporting without pretending
  it delivered an after-one-create interruption. No production fault env flag.
- A7: calibrated synthetic dotenv/tree/fake-child controls discriminate startup
  effects. A compiled token-check omission must fail actual wrong-token write
  refusal; a main/execute-route omission must fail startup-effect assertions.
- A8: complete affected normal packages, focused new-boundary race controls,
  full unfiltered CLI/e2e, vet/build, applicable normal hooks and immediate normal
  workbench land pass on frozen source. Only the new bounded task closes.

Controls use isolated synthetic fixtures only. No real user export, provider,
model/quota, native app/phone, signing/TCC, installation, restart or push action.
Before any compiler phase, coordinate current concrete heavy holders; failed
preflight is a refusal, not a printed warning to continue past.

## Scope and limits

CLI apply uses the same version-1 request and outer digest as accepted preview;
privacy is additional explicit retention authorization, not a field already
bound by that preview. A flag/digest is not authenticated human consent. The
CLI persists no raw export, activates no rule/MCP, registers no project, resumes
no native session and joins no Memory/search index. Mapping labels remain
opaque archive attribution, not registry or account identities.

Destination rechecks occur under the importer lock; selected physical bindings
are checked immediately before intent admission, not continuously thereafter.
Hostile same-UID ABA edits and global atomicity are unclaimed. A source refusal
that happens only after lock creation may leave the existing lock file, but no
intent or archive payload; this is not a universal zero-filesystem-effect claim.
Writer errors may leave owned private stages/intents/proofs and truthful partial
receipts. Automatic recovery, destructive rollback, archive setup and UI consent
remain open. Existing original tasks t-df04cf4e and t-99456ff0 stay open.

## Effect and confidence

Source and controls are qualified on the whole accepted `cba6b617` dependency.
Two independent source reviews found no remaining blocker in the documented
grammar and admission scope. Runtime/source gates passed; normal hooks and
immediate normal land receipts remain the final acceptance boundary.

| Criterion | Measured verdict |
| --- | --- |
| A1 | PASS: calibrated execute/main omission failures, corrected family-operand failures and actual canonical/legacy binary startup preservation. Native/preview regressions stay green. |
| A2 | PASS: wrong token and source/artifact/mapping/root/destination/inode drift refuse with unchanged synthetic trees; missing root is not provisioned; conflicts never replace occupants. |
| A3 | PASS: counting-reader flags/privacy controls, explicit Standard/Strict real retention, ambient Strict/Incognito/unknown controls and sanitized refusals. |
| A4 | PASS: separately measured held lock, actual equal-byte distinct-inode retarget and changed binding delivered; omitted locked refresh admitted it, restored refresh refused before intent/archive. A validated lock alone may remain. |
| A5 | PASS: real CLI exact normalized private payload/proof checks, genuine store ownership observation, stale replay refusal and fresh committed no-ops without replacing old files. |
| A6 | PASS, scoped: existing actual storage fault-stage controls plus unit transport preserve true partial outcomes; real CLI staging obstruction returns incomplete structured receipt/nonzero without claiming an after-one-create CLI interruption. |
| A7 | PASS: calibrated tree/fake-child/dotenv controls discriminate actual omissions; no real histories or vendors called. |
| A8 | PASS for listed runtime/source gates below; applicable normal hooks/immediate land are required for source acceptance. |

Retained actual chronology and negatives:

1. Removing only the locked refresh produced one intended semantic failure.
   A repeated control added an explicit pre-assertion delivery log, confirming
   one retarget, independently unacquirable held lock, different physical inode
   and binding. It again produced one intended admission failure, not a compile
   error. The original Apply trusted-byte calibration still correctly creates
   its supplied reviewed bytes; that is its documented contract, not an old bug.
2. Disabling only outer-token comparison produced one actual binary mutation
   failure with a logged healthy observed preview and intentionally wrong token.
   Omitting only early execute produced the calibrated dotenv assertion failure;
   omitting only early main produced two canonical/legacy protected-tree failure
   leaves. All four production guard files were restored byte-exact.
3. The known-family operand finding below produced two actual dotenv assertion
   failures before correction. Both detectors now consume all four registered
   family string operands; exact binary cases preserve the synthetic tree and
   refuse preview without reading a request or retaining an archive.
4. Restored focused selected controls: 22 PASS; preview+apply CLI: 107 PASS;
   combined real-binary preview/apply: 96 PASS, zero failures/skips. Final full
   affected package: 304 PASS (27.743s wall); selected boundary race: 22 PASS
   (3.093s); CLI race: 107 PASS (15.590s, including compile); complete unfiltered
   CLI: 3050 PASS (63.170s); complete unfiltered e2e: 798 PASS/6 existing SKIP/zero
   FAIL (74.232s). Repository vet/build and Linux/Windows package compilation
   passed. Cross-platform checks are compile-only, not runtime certificates.
5. Existing e2e skips remain TestRouteDeterministic, TestSiteDocsBrowser,
   TestSiteDocs637LocalStarterSearch, TestSiteLaunchBrowser,
   TestSitePolishBrowser and TestSiteReferenceOfflineBrowser. No gate/assertion
   was excluded or weakened for acceptance.

Raw logs, SHA256s, exact source freezes, real argv, natural exits, timings and
before/after pins are in `/private/tmp/commandem-751-apply-evidence.ZePf8N/`.
Current foreign Swift phases were recorded and left untouched; bounded and final
Go-only phases used two low-priority workers with named Go/compile/link guards.
There is no machine-quiet, timing-isolation or interference-cause claim. Whole
incoming memory source/record was preserved via owned backup `bdd1a7cf` and exact
code/document plus raw/semantic outside-751 verification before final freezing.

Only new bounded task `t-dd9ed834` is eligible to close after normal source hooks
and immediate normal land. Original tasks and the Mission remain open; none of
the limits above is promoted. Installation hooks use DRYRUN only, no push.

Before its added control, independent review found an A1 family-operand defect:
`import --review-digest -- --preview-portable - --json` (also `--privacy --`)
selects preview in Cobra, because the registered string flag consumes `--`.
The initial early preview classifier knew only its own string operand and
incorrectly stopped there, permitting normal startup before refusal. Calibrate
the synthetic dotenv effect on these exact import-first forms before extending
the preview classifier to the same registered portable string-flag family.
