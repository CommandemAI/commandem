---
mission_id: m-ad137ec2
---

# Findings metadata capture limits

Trigger: streamed blob line counting removed retained source bodies, while HEAD
commit resolution and exact `ls-tree` location observations still used
`exec.Cmd.Output`. Both retained complete structured stdout before validating
its grammar. The fixed per-command deadlines did not bound that allocation.

## Evidence and mechanism

The unchanged public `ValidateAtHEAD` baseline used a finite private Git
transport, not the owner's repository or provider. For HEAD resolution it
emitted 4 MiB of whitespace, then delegated to real Git. Its producer markers
confirmed the entire prefix and actual Git response were delivered and waited.
The validator stripped that prefix and accepted a genuine regular finding.
The 64-byte healthy opposite passed. Both original and explicit-full-write
baseline receipts remain under
`/private/var/tmp/cm-findings-metadata-capture-20261018`.

This is a conservative new capture-policy control: ordinary Git has not been
observed emitting megabytes of commit-ID padding. The demonstrated mechanism
is accepting fully retained oversized metadata before grammar validation, not
an observed owner incident or an escaped-process exploit.

## Narrow change

Each invocation shares a 4 MiB metadata examined-prefix allowance. Each HEAD
or location command may examine and retain at most 1 MiB, inclusive; failed
attempts debit examined bytes too. A writer may receive a larger crossing
chunk, but copies and charges only its remaining allowance. It cancels that
command on overflow and returns an infrastructure error. No incomplete prefix
can become a commit ID, absent location, regular location, or finding verdict.
An exhausted ledger still permits an actually empty observation; its first
nonempty byte fails. Commands use their existing timeout and a one-second
`WaitDelay` for direct stdio draining after exit/cancellation. stderr remains
discarded and raw output is never included in errors.

The repository-presence command still discards stdout and is outside this
captured-metadata ledger. Parse, the once-resolved full commit, canonical
regular-path taxonomy, duplicate-path cache and existing per-blob/report source
examination limits stay unchanged. No CLI surface or public API is added.

## Verification and limits

Frozen criteria predate the baseline. Matching validation must include the
same public flood and healthy controls; exact/+1/zero writer and real finite
command boundaries; four real 1 MiB commands sharing a 4 MiB ledger;
received-versus-examined accounting; nil output for start failure, cancellation
and partial nonzero exit; and real Git HEAD/tree calls sharing one allowance.
Existing mixed-HEAD, corrupt/nonregular locations, parser and blob examination
controls must remain present in normal and race package runs. Vet, build and
source-only review accompany the ready packet; final runtime verdicts are not
assumed in this document before those receipts exist.

These are retained/examined-prefix limits, not hard heap, RSS, CPU, total
physical pipe-read, Git-object-database or whole-library resource guarantees.
Start and OS scheduling are not hard wall-clock bounded. Direct commands are
started and waited; process groups, escaped descendants and arbitrary inherited
Git helpers are not newly supervised. Caller-supplied findings must still meet
the existing structural precondition. No provider calls, owner-tree scan,
installation, full repository suite or public merge qualification is claimed.
