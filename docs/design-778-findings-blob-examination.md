---
mission_id: m-ad137ec2
---

# Findings line counts without whole-blob buffering

Mission 778 child `t-09837c4e`. This removes body retention and adds a conservative source-examination policy; it is **not a complete bounded Git reader**.

## Trigger, criteria and actual baseline

After exact location classification, line counting still called `Output` and converted the whole blob to a string. Before repair, criteria froze 16 MiB examined per blob and 32 MiB per invocation, counted across actual uncached path reads. These are new inspection ceilings, not evidence that the old API had promised a size limit.

Private real-Git controls supplied (1) a regular blob with its first newline beyond 16 MiB and a cited second line, (2) three regular 12 MiB blobs whose total is 36 MiB, and (3) a small healthy file. Actual `cat-file -s` recorded producer object sizes independently of the validation verdict. Unchanged validation accepted the late-line and aggregate cases; the two intended new-policy leaves and parent failed while the healthy leaf passed. Baseline exit 1, one PASS/three FAIL. Accepting that second line proves delivery beyond the proposed per-blob examination limit; object size is not a measurement of pipe bytes consumed or peak memory.

## Change and measured effect

A streaming writer counts newlines and the last examined byte without retaining the body. It examines only the prefix allowed by the current blob/report ledger. On overflow it cancels its own command context; the command is waited through `Run`, and no count from an overflow, start failure, cancellation or nonzero exit is admitted. The existing per-command ten-second context remains; a one-second `WaitDelay` concerns direct-command stdio closure only.

The same real-Git table now passes all four nodes. Writer controls distinguish incoming bytes from examined bytes: a crossing chunk may deliver more than the allowed prefix, and only that prefix is examined/debited. Exact-bound, empty, newline chunk-edge and final-non-newline cases pass. Cache remains keyed by exact cited path: repeated citations use one read, but different paths with an equal object ID are charged separately. At exactly exhausted report allowance, an empty next blob is observed and gets the ordinary zero-line verdict; a nonempty next blob refuses. Partial output followed by a failed command debits examined bytes but returns no count. Start failure and pre-cancelled command contexts are also covered; these are not in-flight escaped-descendant tests.

Final frozen findings package: 75 nodes PASS normally and 75 under the race detector, zero failures/skips. Focused vet/build pass. Parser, one-commit anchoring and location-classification controls remain included. All outer runner groups were waited and absent with no timeout or outer signals. The overflow path intentionally cancels its own Git command; absence of outer runner signals does not mean that no inner cancellation occurred. Criteria, semantic baseline, matching, boundary and exact-source receipts are retained under `/private/var/tmp/cm-findings-blob-examination-20261018/`.

## Limits and confidence

Proven: the line counter retains no full body and inspects no more than the declared source prefix/aggregate allowance before refusing incomplete evidence. This is source structure plus counted writer/real-Git behavior, not a heap/RSS benchmark. Incoming copy chunks and kernel/pipe traffic can exceed the examined allowance; metadata `Output` capture, stderr/OS traffic, Git configuration/replacement behavior, process groups/escaped descendants, shared repository mutations and whole-library aggregate work remain separate limits. `WaitDelay` is not a hard bound on `Start` or OS scheduling and does not establish that a surviving descendant was joined. No such child fixture was launched.

Real-Git runtime is Darwin/SHA-1. The inherited POSIX fixtures explicitly skip on Windows, which is not runtime-qualified. A direct caller still must supply structurally valid parsed findings. No detailed public validation CLI, gate approval/provisioning, report collection, flagship launch, provider call, full repository suite, native work or installation is implemented here. Broad T2 remains pending.
