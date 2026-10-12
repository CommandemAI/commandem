---
mission_id: m-29777014
---

# Mission 479: malformed successor requests before legacy imports

Trigger: continuing Mission479 exposed a Python3.14 fixed-refusal regression in
unchanged successor preparation. In the accepted prior run, the malformed-task
CLI test received a runner compile SyntaxWarning/source path before its fixed
HOLD response; failure formatting then aborted the suite. Saved affected3.13
passed, but that does not certify3.14.

Evidence and mechanism: `materials()` verifies selected source bytes, then
imports `vakra_followup_sample` before parsing task and negative-pair inputs.
That module imports the accepted runner. Python3.14 compiles its return in a
finally clause and emits a SyntaxWarning. A malformed request therefore enters
a dependency it never needs. This is an input/import ordering defect; it is not
evidence that the runner semantics or the warning policy should change.

Proposed scope: validate strict JSON, task/domain/dialogue/query and local
negative-pair membership before importing the legacy builders. Split the local
pair guard from the later accepted catalog guard. Update only the admission
reader's exact preparer helper hash after the narrow source change. Runner,
capture, followup source hashes and previous saved packs stay unchanged. A pack
bound to earlier preparer bytes must still refuse rather than be rewritten.

## Criteria written before controls

| ID | Pass/fail criterion |
| --- | --- |
| R0 | Before treatment, a cold current3.14 real malformed task CLI fails fixed stderr equality and the import witness proves the legacy dependency was requested. This is the qualifying RED, not a compile or reporter failure. |
| R1 | After treatment, malformed/duplicate/nonfinite/deep task JSON, wrong domain/dialogue/empty query and malformed/missing-forbidden negative pair all return2, empty stdout and exactly the fixed HOLD refusal. Legacy import witness absent; no packet files or process sentinel. |
| R2 | Healthy synthetic prepare/verify still delivers the legacy import, produces three cells/HOLD/NOT_ACCEPTED/NO_GO, and preserves packet bytes during verify. Healthy import warnings on3.14 are explicitly outside this fix and remain unqualified. |
| R3 | Changed accepted source bytes still refuse before import; a valid local pair with contradictory admitted catalog refuses after actual builder admission. Source-binding/catalog guards remain discriminating. |
| R4 | No warning filter, stderr redirection, bytecode rewrite, runner/capture/followup change, provider/profile/Docker/registry probe, research-data scan or prior-pack rewrite. Existing source-format hashes unchanged; admission helper hash equals final preparer bytes. |
| R5 | New controls and complete affected VAKRA synthetic suite qualify current3.14 and explicit installed3.13 separately. Any real failure is retained and graded; no timing change merely to make a run green. |
| R6 | Complete CLI/e2e run serially after current751/752 heavy closure, with declared Go1.27.2, mandatory normal hooks and immediate DRYRUN workbench land. Only bounded refusal task may close; broader compatibility/native/scientific tasks remain open. |

Controls use only privately staged synthetic tasks/prior metadata plus exact
accepted local source files. A private import witness observes dependency entry
without intercepting its results. Direct real CLI checks grade the public
boundary. No native or live experiment is authorized.

Confidence: this repair can prove malformed inputs need no runner import. It
cannot eliminate or certify healthy legacy3.14 compile warnings, attest imported
bytecode/native model/rule/full-input delivery, authenticate saved bundles, or
establish a new VAKRA effect. Original task t-7de06040 remains open unless that
broader requirement is separately met; add a bounded refusal task here.

## Results

Pending actual controls, final-byte verification, gates and delivery.

## Bounded results before integration

| Criterion | Verdict | Evidence and limit |
| --- | --- | --- |
| R0 | PASS: qualifying RED delivered | Exact cold actual CLI returned2/empty stdout but extra stderr; immutable import witness recorded legacy requested. Corrected private control exit1 with intended contract failure; exact named new TestCase produced one assertion failure, zero errors/skips. |
| R1 | PASS | Eight focused controls on3.14 passed, including strict malformed JSON/shapes and local negative pairs. Named public/control observations now code2/empty stdout/fixed stderr/no legacy request/no packet/no process sentinel. |
| R2 | PASS within scope | Healthy synthetic prepare and verify requested the delegated legacy import, kept three cells/HOLD/NOT_ACCEPTED/NO_GO, and kept packet bytes exact. Healthy compile-warning silence is not graded or claimed. |
| R3 | PASS | Changed accepted source refused before import. Mocked contradictory loaded catalog refused after actual import request. This is guard discrimination, not loaded-code attestation. |
| R4 | PASS | Only preparer ordering and admission helper hash changed. Runnerb278/capture3eeb/followup810218 unchanged; stale SELF-bound synthetic packet refused without rewriting bytes. No real research record/native/provider/configuration/profile probe. |
| R5 | PASS | Complete affected discovery:161 tests, zero failures/errors/skips, on current3.14.4 and explicit3.13.11. Saved bundle consistency positive, corruption negative and fixed cleanup controls passed on both. |
| R6 | PENDING | Current751/752 heavy Go chain has priority. Complete CLI/e2e, normal hooks and actual source/record lands not yet invoked or inferred. |

Two early harness attempts remain separate from the qualifying RED. The first
private observer used mutable argv for its marker path; it saw the public
stderr failure but did not deliver a trustworthy import witness. The witness
was corrected without changing product bytes. A dotted unittest selector then
failed in the current runtime's loader/traceback reporter before running the
case. Neither is a test acceptance or a source-effect result. The subsequent
private fixed-category TestCase result avoids that reporter and records the
actual named case with one intended assertion failure and zero errors. The
production child still uses its ordinary unfiltered stderr.

| Actual invocation | Ended UTC | Exit / elapsed | Full log SHA256 |
| --- | --- | --- | --- |
| Initial invalid observer; INCONCLUSIVE | 2026-10-12T08:26:54.018583+00:00 | 1 / 0.402s | `06abed0a62cfa11cd86c0365aed822c697854a9e5a19d3e84d3e7470413d7963` |
| Corrected actual CLI/import witness; qualifying RED | 2026-10-12T08:27:22.522659+00:00 | 1 / 0.240s | `a8d5cdfeac3e4272be81ee9b02701b49a3a2d62f9a307cbbf2c52084a4fa2486` |
| Dotted-selector loader/reporter refusal; INCONCLUSIVE | 2026-10-12T08:28:25.773875+00:00 | 1 / 0.180s | `fa73d1ebf7b6ba6570c35a8d26278eba2bd2045cbdddcd38df6b80ced7b64d4e` |
| Exact named TestCase/fixed-category result; qualifying RED1/0errors | 2026-10-12T08:29:41.230643+00:00 | 1 / 0.285s | `b5523681c500039bf1548d97bb66f4c37d00cef7bbff25636806a1be421e3355` |
| New8 controls; current3.14 PASS | 2026-10-12T08:30:20.417608+00:00 | 0 / 2.793s | `7ba51a9999a236e0fcdd39f22ac85ea919b01138aa711f508847bd72e9390852` |
| Complete161 affected; current3.14 PASS | 2026-10-12T08:31:21.357540+00:00 | 0 / 15.605s | `570e49dbff3bde41606cd17fb042754cee1daf51ecae09103a9ea1773e2f2b5f` |
| Complete161 affected; explicit3.13 PASS | 2026-10-12T08:32:07.143055+00:00 | 0 / 15.241s | `b6e53f94cc4524c6f91738621171f4db24a1b858927d86cc9c3f2351dc0018da` |

Final reviewed source pins: preparer
`87c2814c68d55741a1e0e2962abe0ece47edc67470e4dd1c8866746ec0833b86`,
admission `e8c50decf159a6a4a4c9ea1488fe06198f90fd80669b4565df1190c5edd264e3`
(helper hash only), new tests
`6f1b51551a228b47aedf6f68ad793b1155b58dc90d031ee3a5b1c11e7194a50d`.
The original criteria above are unchanged. Independent static review found no
concrete source/test blocker; it did not run tests or grant runtime acceptance.

The broader3.14 diagnostic task remains pending: valid imports and later
binding/build failures can still compile the warning-producing legacy runner.
This unit repairs malformed-content refusals only. No saved pack was restamped;
prospective packets bind the new preparer bytes and previously bound packets
remain preserved evidence. Native/model/effort/rules/full-input/authenticity/
freshness scientific claims remain UNKNOWN/HOLD; real sample NOT_ACCEPTED,
full run NO_GO.

## Applicable-gate correction before acceptance

R6's proposed Go CLI/e2e replay was carried forward from the prior broader
batch. This exact unit changes Python only (two helpers, one Python test) plus
design/selected roadmap; no Go, Swift, modules, CLI runtime or transport source
changes. Both complete161 Python suites already passed. The project's actual
pre-commit selectors apply Go hooks to Go files and Swift hooks to Swift files;
normal no-source skips are expected here. Repeating unrelated Go tests would
add load without exercising this fix.

Original R6 is NOTRUN and is retired before any acceptance or Go launch; no
result is inferred. The initial criteria and causal controls remain preserved,
not changed to claim an unrun gate passed. Revised R6A, written before its gate:
normal secret/roadmap/workbench hooks must pass, compiler hooks must report their
ordinary no-source skips, DRYRUN must report0/0, and immediate normal workbench
source land plus selected task record land must actually succeed. Any source
inventory or hook failure stops acceptance. All other criteria and scope limits
remain. The portability owner's751/752 compiler ordering remains untouched;
this unit has no future Go-slot reservation.
