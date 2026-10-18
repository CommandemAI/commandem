---
mission_id: m-7aaf3a41
---
# Exact selected swarm observation without quarantine

Bounded prerequisite t-3e039bb9 supports the pending S8 save-from CLI half
(t-dddc04b3). Existing Load/read quarantines malformed records, List applies
that policy across the store, and Resolve can fall through to List. This is
intentional legacy behavior, not evidence of an owner incident. A read-only
preview must select one full ID and conserve all historical store bytes.

Private criteria were frozen before authoring, with the mandatory baseline
regular-file-only amendment. Source preimages and criteria live under
`/private/var/tmp/cm-swarm-readonly-author-20261018/`. An initial compilable
new-feature delegate uses legacy Load solely to discriminate actual quarantine
and missing identity admission. FIFO, other nonregular and byte-budget controls
are matching-only; they must not be run against that unbounded legacy delegate.
Missing-symbol compilation would be INVALID, never the intended negative.

The matching API is additive Store.LoadReadOnly(fullID), with a new
16MiB selected-record inspection bound, exact filename/record identity, static
errors and no directory, lock, quarantine or receipt creation. It observes
legacy/current/future records through the existing JSON model and normalizes
nil workers as legacy read does. Unknown additive bytes remain on disk, not in
an invented round-trip container. Future-schema observation is not template
export admission: the deferred CLI caller must refuse future schema before
FromSwarm/Save and has its own separate criteria. No new CLI behavior is part
of this prerequisite.

Legacy Load/List/Resolve/Update/read/write bodies, mutation policy and schema
write ceiling stay byte-identical. Reversing new declarations and the io import
recovers the old source. The implementation claims neither atomic snapshot,
symlink-race containment, atime conservation, authenticity nor stricter JSON
semantics than the existing model. Matching-only nonregular tests run on the
validation host (Darwin; the fixture file also builds on Linux); no Windows
runtime or unreadable-permission fixture certificate is inferred.

No owner store, provider, native UI, network, spend, install, push, restart or
repository-wide suite was exercised.

## Validation and effect

Frozen amended criteria SHA-256:
`378ce120c4d048e95ce2fffd05a8fbf0f37f030dae4a64c707c3b3ad48fb273d`.
The initial compilable delegate actually renamed four selected regular-file
fixtures (malformed JSON, empty bytes, missing ID and invalid ID) to quarantine,
which failed exact tree conservation; a filename/record-ID mismatch returned a
different record and failed the new refusal assertion. That is six failed test
nodes including the parent, with seven healthy opposite nodes passing. These
are new-feature semantic negative controls, not a newly discovered legacy
production incident. Raw logs retain actual rename destinations and failed
conservation checks; every original run remains immutable.

The bounded implementation passed the same assertions without changing the
tests. The full new API suite passed 21 nodes. Selected unknown future fields,
unrelated corrupt files, existing quarantine, directory metadata and source
bytes/modes/mtimes remained exact. Missing store remained missing. Matching-only
nonregular controls refused before opening the selected FIFO/directory/symlink;
none was executed against the unbounded legacy delegate and none is reported
as a seen negative. Exactly 16MiB padded JSON passed, one byte above refused,
and the production decoder through a counted source read exactly limit+1 bytes
before refusing overflow. Those are byte-bound checks, not wall-clock latency
or race-free filesystem certification. Permission-denied and close-error fault
injections were not performed; their static refusal branches are not runtime
certificates.

The complete affected swarm package passed 42 nodes normally and the same 42
under the race detector, with no skip/failure. This includes the existing
legacy quarantine, Resolve name/prefix, List and future-schema Update ceiling
controls. Scoped vet/build and the numbered-design Mission-ID gate passed.
All owned commands were waited, their groups absent at the final check, and
no timeout or emergency signal was needed. Removing only the new declarations,
separator and io import restores the existing store source byte-for-byte;
all other pinned Swarm/model/caller sources and old tests stayed exact.

The public save-from CLI, full-ID-only argument behavior and future-schema
export refusal remain pending a separate caller unit. Observing a future
record here does not authorize translating it. Broad S8 remains open.
