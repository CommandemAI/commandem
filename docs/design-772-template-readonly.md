---
mission_id: m-7aaf3a41
---

# Read-only swarm-template store prerequisite

The pending S8 CLI's default show and preview paths must not write. Existing
`Load`, `History`, and `List` intentionally quarantine malformed or empty active
versions by rename. Their corruption behavior is tested and remains supported;
this unit does not classify that legacy policy as a defect.

Criteria were frozen before authoring or execution in the private study's
`CRITERIA.md` (2026-10-18). The discriminator adds the real new APIs initially
as delegations to the legacy APIs, then runs the same read-only assertions on
synthetic owned stores. A missing-symbol build failure is invalid evidence.
Malformed and empty direct/history/list cases must fail tree preservation in
that deliberately unsound new-feature implementation. Valid, future-schema,
missing-store and explicit legacy-quarantine cases are healthy opposites.

The implementation shares the existing parser, selected-version
logic, revision/source binding, read bound and directory lock. An explicit
internal quarantine flag separates the new `LoadReadOnly`, `HistoryReadOnly`,
and `ListReadOnly` APIs from the unchanged legacy exported methods. Only the
legacy mode may test write permission, inspect the quarantine destination or
rename corrupt data. Save and Remove are unchanged.

Version zero selects the highest active version and refuses it if unusable.
It never falls back to older executable content. List's latest-usable summary
and named version problems remain a discovery surface, not execution admission.
A future caller must load version zero or an explicitly selected pinned version.
Read-only here means no persistent store mutation; advisory directory locks
still wait, and no atime, concurrent snapshot, filesystem-race or global
containment claim is made.

## Evidence and limits

The deliberate legacy-delegating new APIs produced six intended semantic
failures: malformed and empty versions each mutated the store through load,
history and list. Their parent also failed; 11 healthy/opposite test nodes
passed, with no skips or compilation failure (2.355 seconds). This is a
new-feature discrimination result, not an incident in legacy quarantine.

With quarantine disabled in the shared implementation, the identical focused
suite passed all 18 nodes (1.574 seconds). The complete affected package passed
53 nodes normally and the same 53 under race, with no skips (2.057 and 5.236
seconds); scoped vet and build both exited zero. Every bounded controller was
joined and its owned process group absent at the recorded check. Removing only
the wrappers, mode forwarding and quarantine conditional recovers the entire
old store.go byte-for-byte; all nine other existing swarmtemplate files are
unchanged. Normal commit hooks remain a separate final gate, recorded in the
private READY receipt.

Fixtures compare relative paths, exact bytes, FileMode and mtimes, including
the store directories, an unrelated file and a preexisting quarantine. The
legacy opposite still renames malformed bytes and reserves their version
number on Save. Future versions refuse direct latest load while List discloses
a latest-usable older summary with the named problem. No silent execution
fallback is introduced.

This unit neither completes S8's CLI nor launches agents, providers, native
apps or owner-data scans. Real concurrent writer interference and access-time
changes are not tested or certified.
