---
mission_id: m-2fc6d03d
---

# Captured Pull scope and cursor

Trigger: the owner requested another bounded Mission 610 batch. At
`086a846f`, generic `RunCapabilityPullPage` captures the binding and cursor
before adapter I/O, but `ApplyCapabilityPullPage` reloads the binding and
unconditionally replaces the cursor. The typed collaboration Run path also
reloads through `ApplyPullPage`; saved WebDAV uses that path.

Hypothesis: an old page can commit after its destination changes or another
Pull advances the checkpoint. The bounded remedy, only if reproduced, is an
under-lock comparison of the captured binding contract and Pull cursor before
any inbox, tombstone or checkpoint mutation. Public direct Apply semantics
remain unchanged; no schema, epoch or provider contract is added.

## Criteria written before the sample

1. Barrier-controlled real Run calls log the captured binding/cursor and pause
   adapter delivery. Retarget, outer metadata change, direction change or
   binding removal happens through the real store while delivery is paused.
   Releasing the old page must refuse and leave exact operations-file bytes
   unchanged, including existing inbox, tombstones and unrelated records.
2. A second real Pull advances the same binding's Pull cursor while the first
   is paused. Releasing the first page must refuse without replacing the
   winner's inbox, tombstones or cursor. A Push-only checkpoint change is not
   a Pull race and must not cause refusal.
3. An unchanged binding and cursor must accept a healthy page; repeated exact
   events must deduplicate. Timestamp-only binding refresh must remain valid.
   Direct Apply remains available without a captured request.
4. Equal/reused cursors (including two complete pages with an empty cursor)
   do not prove ordering. Test and report that limitation explicitly; do not
   claim universal concurrency or ABA protection from a string comparison.
5. Actual saved WebDAV Pull runs through local HTTPS and the typed runtime.
   Pause a real GET response, change scope or advance with a second real Pull,
   then release. Prove the request happened and the old page was refused with
   exact shared state preserved. Healthy HTTPS delivery/replay must pass.
6. Before a fix, at least the stale-scope and stale-cursor controls must fail
   for the predicted mutation. If the barrier never receives the real request
   or healthy controls fail for unrelated fixture reasons, repair the sample
   design before interpreting it. Retain the actual RED output.
7. After conviction, run focused normal/race controls and full unfiltered CLI,
   e2e and Go suites, vet/build, normal hooks and immediate workbench land.
   Coordinate heavy gates with the root; no install, push or app action.

This certifies only the observed captured-contract/cursor refusal. Review-bound
ETags, live WebDAV/Nextcloud, discovery, private-resource ACLs, provider account
isolation and original Mission 610 Tasks 4/7 remain open.

## Causal result ledger

The generic pre-fix Run sample was already delivered in the preceding lane;
its original `generic-red.log` was preserved and inspected, not rerun for an
acknowledgment. Eleven binding edits caused the predicted stale inbox,
tombstone and cursor writes; a second real Run's winning cursor was also
replaced. Pull-disabled refusal and healthy/dedup/Push/direct-Apply controls
passed. SHA-256:
`76804cdbc6d7e5bb70b3ab42d9dbfd5724acfbdda32d7be44bed39c9bec225de`.

The additional pre-fix saved WebDAV sample paused bytes returned by an actual
local HTTPS GET after PROPFIND, then changed the saved destination or accepted
a second actual HTTPS Pull with a changed artifact revision. Both stale pages
mutated the shared store and replaced the cursor as predicted. Healthy
pagination/replay and invalid canonical JSON/envelope/deletion/provenance
controls passed. `typed-red-control.log` SHA-256:
`759e2dfb341e9ece7778774486dd9c7f07657499eb57e286faa7bea03cb29e4a`.
An earlier fixture compile error used a nonexistent visibility enum; it was
corrected before interpreting the HTTPS sample and remains in `typed-red.log`.

Mechanism: the old Run-to-Apply handoff lost the configuration/cursor captured
before I/O. The private Apply path now compares that snapshot against current
state inside the existing operations-store lock before event, tombstone or
checkpoint mutation. It uses the full binding comparison already used by exact
imports, excluding CreatedAt/UpdatedAt. PullCursor alone guards the checkpoint;
PushCursor, rate-limit and checkpoint timestamps do not order Pull delivery.
The expectation clones RawMessage before adapter I/O, independently of the
adapter's request. Typed collaboration still validates canonical payload,
envelope, deletion and provenance; public direct Apply passes no snapshot.

Focused normal controls passed in 1.276s and race controls passed in 2.632s.
Criteria 1/2/3/5/6 pass for the observed races and opposite controls: exact shared
operations bytes survive refusals, including retained unrelated capability
records. Real reviewed binding removal is also refused after delivery, and an
adapter changing its request's RawMessage cannot change the captured contract.
Criterion 4 passes as a limitation control: two complete pages with equal empty
or reused nonempty cursors are both accepted. This comparison cannot detect
cursor ABA, equal-cursor ordering, or a contract retargeted away and back.

Focused normal/race SHA-256, respectively:
`27260a74d4774e08a2865891bc072b5c58a5446513a4d418ed433a0d4fda7f93`
and `b6311de1d1297c7ac0fc951b226630b42a4b3393c486e97e8f13a536d02ad3fe`.
Raw logs are retained locally under `commandem-610-pull-evidence.3KWyIg`.

Criterion 7 full gates PASS: the unfiltered uncached `go test -json -p 2
-count=1 ./...` exited 0 with 8,747 test/subtest passes, 20 explicit test skips
and no failures. All 135 test-bearing packages passed, including the entire
`cmd/commandem` (48.539s) and `test/e2e` (70.615s) suites; seven packages had no
test files. No tests were excluded. The previously documented priority control
also passed under the requested `nice -n 15`, `GOMAXPROCS=2` launch this run.
Full `go vet -p 2 ./...` and `go build -p 2 ./...` both exited 0 with empty logs.
Full log SHA-256:
`e6f5bb2fa5c558be568ca9fa2bd24362155039f116a0b5790bb06068ba7421c3`.

Independent preliminary production review found no blockers. Final review,
normal commit hooks and immediate workbench land remain the acceptance gates;
their terminal results belong in the final handoff. Post-commit install runs
with `COMMANDEM_HOOK_DRYRUN=1`, and installed/native runtime behavior is not
certified by these source gates. The selected roadmap adds only bounded
Mission 610 Task 15 and its causal comment; the broader Mission remains `now`.
