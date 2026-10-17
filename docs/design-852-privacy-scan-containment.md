---
mission_id: m-9a41596e
---
# Mission 852: confine local privacy scan file reads

## Trigger and source hypothesis

The synthetic detector instrument deliberately left production predicates
unchanged. Follow-up source inspection found a separate filesystem boundary:
`ScanProject` promises to skip symlinks and not escape the workspace, but its
explicit-path admission only `Lstat`s the final component, and its Git-tracked
route later calls ordinary `os.Open`. An intermediate directory symlink can
therefore evade the final-component check; a Git-tracked symlink is opened as
working-tree content rather than treated as the link blob in the index.

This is a hypothesis until the unchanged current source fails actual synthetic
fixtures. No private file, owner workspace or account is read to test it.
The earlier all-candidate traversal repair and the entire detector policy stay
byte-for-byte unchanged outside a separately reviewed confined-open boundary.

## Criteria fixed before fixture execution

1. The tests use only newly created temporary project/outside directories and a
   fixed, non-secret operator-pattern sentinel. A regular file inside the root
   must deliver its exact bytes to the existing `ScanText` path and produce one
   configured-pattern finding. Files outside the root must contribute zero
   scanned bytes/files and zero findings through the symlink paths below.
2. Explicit leaf symlinks and explicit paths through symlink ancestors must be
   skipped. In-root symlink aliases are also skipped, preserving the documented
   no-symlink policy rather than treating an alias as a second regular source.
   Ordinary nested files and a mixed healthy/link selection remain readable.
3. The default Git route uses a real temporary `git init -b main` and `git add`,
   isolated from global/system config and inherited Git repository pins. Its
   tracked-leaf fixture asserts the index blob is the symlink target spelling,
   while the target file contains the distinct sentinel. The real `ScanProject`
   Git route must not follow that working-tree link and read target content.
   A tracked ordinary directory replaced with a symlink must likewise not read
   an outside replacement under the same tracked relative filename.
4. Non-Git fallback walking continues to skip symlinks. Existing byte/file caps,
   binary exclusion, counts, restricted paths, content-free findings and the
   detector predicates must remain intact. No test assertion or public interface
   is weakened to make the source pass.
5. A runtime invocation on unchanged source is RED only when the real scanner
   reports target sentinel bytes/findings through a forbidden link. Missing Git,
   fixture errors, compile errors and setup refusals are INVALID, not semantic
   discrimination. Healthy opposites must pass in that same run.
6. Only after semantic RED may a confined-open treatment be proposed. Any
   security claim about concurrent retargeting needs a separately delivered
   race/control; static-link tests alone do not prove every filesystem race.
   No production predicate, acknowledgement behavior, provider posture, native
   preview or schema export is changed in this unit.
7. Root grants bounded focused execution, reviews exact source/test pins, owns
   roadmap and integration. No scanner execution, mutation of the main checkout,
   provider/native/OS activation, owner data scan or spend occurs during source
   preparation. This durable workbench retains the prior corpus commit intact.

## Planned mechanism boundary

The intended source scope is only `internal/privacy/scan.go`'s file-open
boundary, plus the new `scan_containment_test.go` and this causal record. The
real tests must first establish which candidate paths are unsafe. Merely
canonicalizing and checking a path before a later unrestricted open would not
justify a race-safe containment claim. A reviewed root-relative handle or an
equivalent confined file descriptor can protect the actual read without changing
which email/card/SSN/credential patterns the scanner detects.

Source readiness, unchanged-source RED, any corrected instruments, proposed
minimal treatment and matching gates will be recorded independently. Nothing is
claimed executed or fixed in this initial criteria record.

## Actual unchanged-source conviction

The 11-case fixture was frozen before execution, SHA256
`677689b1b064753837fe988913ee746a3a0ff9ccff2f4731b21a25247f64ef67`.
Unchanged `scan.go` SHA256
`fe59f63a019999158af1a9bdc841c71d373fefee3546bebf945b9fb2f24d4ace`
returned exit 1 in 2.623s: **four semantic failures, seven healthy passes**, zero
setup errors/skips. Every failing case actually scanned 1 file / 22 bytes and
reported 1 configured-pattern finding, while its frozen expectation was zero:

| Actual failing route | Named mechanism |
|---|---|
| explicit_ancestor_external | Final-component `Lstat` follows an earlier directory link before seeing a regular target |
| explicit_ancestor_internal | Same omission violates the no-alias policy even when the target remains in the project |
| tracked_leaf_external | Git selects a tracked symlink filename; later ordinary `os.Open` reads the working-tree target, not the index link blob |
| tracked_ancestor_replaced | A tracked regular-file path is subsequently resolved through a replaced ancestor directory |

The same run passed ordinary explicit/nested/tracked files, explicit leaf-link
skips, a mixed regular/link selection, and non-Git fallback link exclusion.
The real Git fixtures use index staging only; no Git commit or hook runs.

## Narrow treatment and independent source review

Open one `os.Root` for nonempty selected-file sets. The private `openScanFile`
checks each relative component with root-relative `Lstat`, skips symlinks and
non-directory ancestors, requires a regular final file, and performs the actual
open through that root handle. The opened file must still be regular and have
the pre-open leaf identity. Failed opens retain the existing skip behavior.
An empty selected-file set retains the prior empty-result behavior.

Production source SHA256:
`ba72534f65b571fc342bad5e270ceeca0943d054e91b15361ed6ff4155d7be16`.
The detector predicates, candidate traversal, finding/count semantics, caps,
binary handling, acknowledgement, provider posture and preview contracts are
unchanged. Independent source review accepted this bounded static-link claim.

## Actual matching and affected verification

The exact same 11 cases pass on the treatment, **12 nodes including parent**,
exit 0 in 2.085s. The four previously forbidden routes now contribute zero
files/bytes/findings; healthy opposites preserve their frozen expectations.

| Affected gate | Actual result |
|---|---|
| Complete `internal/privacy`, normal | 55 nodes PASS, 0 FAIL/SKIP; 0.495s |
| Complete `internal/privacy`, race | 55 nodes PASS, 0 FAIL/SKIP; 3.198s |
| Focused CLI `Test(AccountPrivacy\|MeasurePrivacy)` | 3 PASS, 0 FAIL/SKIP; 29.063s |
| Compiled CLI E2E privacy scan/evaluate plus numbered-design identity | 3 PASS, 0 FAIL/SKIP; 28.231s |

The complete privacy runs also retain the prior synthetic precision instrument:
normal and race emitted observations **exactly equal** to its previous 37-row
report, including all 3 scored false positives and 9 separately disclosed
challenges. This containment fix does not tune, hide or relabel those findings.

## Execution, closure and confidence

All commands used pinned cached Go 1.27.2, nice 15, two Go workers, explicit
child umask 022, offline modules, private HOME/support/TMP and the explicitly
shared build cache. Each command had an owned process group and a bounded
controller. No timeout or signal occurred; all direct children were naturally
waited/reaped, and a named-group census found no remaining member of the six
baseline/treatment groups. This is not a whole-machine quiet certificate.

Evidence: `/private/var/tmp/cm-privacy-containment-tr58jz84`, with original and
treatment source pins, baseline JSONL and result, unchanged-test matching logs,
normal/race/CLI/E2E outcomes, `CORPUS_COMPARE.json` and final owned-group closure.
A first post-processing attempt parsed an individual Go JSON output chunk as a
whole report and failed; joining the selected test's chunks corrected analysis
without rerunning a gate or changing the source/observations.

The empirical claim is **Darwin static-link content-read containment** through
the exercised routes. Go's race detector does not simulate filesystem retargets;
no such race claim is made. Discovery may inspect outside metadata before the
content opener rejects a candidate. `os.Root` does not deny mount/bind-mount
crossings or every special-file access; concurrent special-file replacement,
nonblocking-open behavior, other operating systems and adversarial mount layouts
are unqualified here. No speculative changes for those limits are included.

Normal commit hooks and root integration are pending separate steps at this
checkpoint. No full Go suite, owner-data scan, provider call, native activation,
installation, push or restart is claimed.
