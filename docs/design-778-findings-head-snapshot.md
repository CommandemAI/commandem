---
mission_id: m-ad137ec2
---

# Findings validation reads one committed revision

Mission 778 child `t-539a06ee`; broad T2 remains pending.

## Trigger and criteria

`ValidateAtHEAD` described one revision but called `git show HEAD:path` separately for each file. The source suggested a mutable-ref race; source review alone did not establish it. Before repair, the criteria in `/private/var/tmp/cm-findings-head-snapshot-20261018/CRITERIA_FROZEN.md` required a real private Git fixture, an impossible mixed-revision pair, and a healthy opposite through the exported validator.

## Observed mechanism

Commit A contains `a.go` with ten lines and `b.go` with one; commit B has the inverse. A delegating Git shim returned the actual first blob from A and then advanced only the fixture's branch to B. Actual old/new commit IDs, both `HEAD:path` reads and the ref-advance marker were recorded independently of the verdict. The old validator accepted both `a.go:10` and `b.go:10`, a pair valid at neither commit. The healthy `a.go:1` / `b.go:1` pair passed.

The baseline exited 1: the bad leaf and its parent failed; the healthy leaf passed. This was a semantic failure, not a compile, selector or setup failure. No owner repository, provider or working-tree content supplied the blobs.

## Change

Resolve `HEAD^{commit}` once before blob reads, require one full 40- or 64-hex object ID, and use that immutable ID for every file. Keep the public signature, per-file cache, line policy and parser unchanged. An unavailable or malformed commit anchor returns an infrastructure error before per-file verdicts. The revision observed at resolution is the report snapshot; this does not lock HEAD or provide a namespace transaction.

## Measured effect

The identical mixed-pair and healthy controls passed after repair, with both actual blob expressions naming the initial full commit even though HEAD advanced. Additional response-fixture negatives cover abbreviated, non-hex, multiple and unavailable anchors, and assert no blob read follows them. These injected anchor responses test refusal; they are not real-Git format compatibility evidence. Existing real-Git committed-versus-dirty-tree and file/line controls remain covered.

Complete findings package: 38 test nodes PASS in normal execution and 38 PASS under the Go race detector, zero failures/skips. Focused vet and build passed. All outer runner groups were waited and absent, with no timeout or signals. Evidence lives under `/private/var/tmp/cm-findings-head-snapshot-20261018/`; the causal semantic baseline is retained alongside matching and package results.

## Limits and confidence

Proven on the Darwin host: one immutable commit is used across this invocation's file reads. The real repository fixture uses SHA-1 objects; 64-hex IDs are admitted syntax, not SHA-256 repository runtime qualification. The POSIX shim fixture skips on Windows; other host runtimes are unqualified. This repair does not bound blob-output memory, harden Git configuration/process-tree behavior, separate every per-file infrastructure failure from a missing path, validate duplicate keys, or wire Bug hunter launch/validation into production. Existing per-file read errors are still reported as missing files. A pinned commit can become unavailable through external repository mutation, in which case existing read-error behavior applies. T2's broader workflow remains open. No paid calls, repository-wide test suite, native build, install or UI action ran.
